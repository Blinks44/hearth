package localproxy

import (
	"crypto/tls"
	"crypto/x509"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/Blinks44/hearth/internal/localtls"
)

func TestTrafficBufferAndRedaction(t *testing.T) {
	buf := NewTrafficBuffer(2, 16)
	if buf.Enabled() {
		t.Fatal("TrafficBuffer must be disabled by default")
	}
	// Recording while disabled is a no-op.
	buf.Record(TrafficRecord{Method: "GET", Host: "a.localhost", Path: "/1"})
	if buf.Count() != 0 {
		t.Fatalf("expected 0 records while disabled, got %d", buf.Count())
	}

	buf.SetEnabled(true)
	buf.Record(TrafficRecord{
		Method: "POST",
		Host:   "shop.localhost",
		Path:   "/webhooks",
		RequestHeaders: http.Header{
			"Authorization":    {"Bearer real-secret"},
			"Stripe-Signature": {"t=1,v1=sig"},
			"Content-Type":     {"application/json"},
		},
		ResponseHeaders: http.Header{
			"Set-Cookie": {"sid=secretcookie"},
		},
		RequestBody: []byte("0123456789abcdefghijklmnopqrstuvwxyz"),
	})
	buf.Record(TrafficRecord{Method: "GET", Host: "shop.localhost", Path: "/2"})
	buf.Record(TrafficRecord{Method: "GET", Host: "shop.localhost", Path: "/3"})

	// Capacity = 2 keeps newest 2 records.
	if buf.Count() != 2 {
		t.Fatalf("expected ring capacity 2, got %d", buf.Count())
	}

	// Test redaction on a fresh record.
	buf.Clear()
	buf.Record(TrafficRecord{
		Method: "POST",
		Host:   "shop.localhost",
		Path:   "/webhooks",
		RequestHeaders: http.Header{
			"Authorization":    {"Bearer real-secret"},
			"Stripe-Signature": {"t=1,v1=sig"},
			"Content-Type":     {"application/json"},
		},
		ResponseHeaders: http.Header{
			"Set-Cookie": {"sid=secretcookie"},
		},
		RequestBody: []byte("0123456789abcdefghijklmnopqrstuvwxyz"),
	})

	redacted := buf.Snapshot(true)
	if len(redacted) != 1 {
		t.Fatalf("expected 1 record, got %d", len(redacted))
	}
	r := redacted[0]
	if r.RequestHeaders.Get("Authorization") != RedactedValue {
		t.Fatalf("Authorization not redacted: %q", r.RequestHeaders.Get("Authorization"))
	}
	if r.RequestHeaders.Get("Stripe-Signature") != RedactedValue {
		t.Fatalf("Stripe-Signature not redacted: %q", r.RequestHeaders.Get("Stripe-Signature"))
	}
	if r.ResponseHeaders.Get("Set-Cookie") != RedactedValue {
		t.Fatalf("Set-Cookie not redacted: %q", r.ResponseHeaders.Get("Set-Cookie"))
	}
	if r.RequestHeaders.Get("Content-Type") != "application/json" {
		t.Fatalf("non-sensitive header altered: %q", r.RequestHeaders.Get("Content-Type"))
	}
	if !r.ReqTruncated || len(r.RequestBody) != 16 {
		t.Fatalf("expected 16-byte truncation, got truncated=%v len=%d", r.ReqTruncated, len(r.RequestBody))
	}
}

func TestForwardProxyHTTPAndHTTPSMITM(t *testing.T) {
	upstreamHTTP := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"from":"upstream-http"}`))
	}))
	defer upstreamHTTP.Close()

	upstreamHTTPS := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"from":"upstream-https"}`))
	}))
	defer upstreamHTTPS.Close()

	ca, err := localtls.LoadOrCreate(t.TempDir())
	if err != nil {
		t.Fatalf("LoadOrCreate CA: %v", err)
	}

	tap := NewTrafficBuffer(50, 4096)
	tap.SetEnabled(true)

	fp := NewForwardProxy()
	st := fp.Start(ForwardProxyConfig{
		Ephemeral:         true,
		Allowlist:         []string{"127.0.0.1"},
		CA:                ca,
		Tap:               tap,
		UpstreamTLSConfig: &tls.Config{InsecureSkipVerify: true}, //nolint:gosec // httptest self-signed upstream
	})
	if !st.Running || st.Addr == "" {
		t.Fatalf("ForwardProxy failed to start: %+v", st)
	}
	defer fp.Stop()

	proxyURL, _ := url.Parse("http://" + st.Addr)
	caPool := x509.NewCertPool()
	caPool.AppendCertsFromPEM(ca.CertPEM)
	client := &http.Client{
		Transport: &http.Transport{
			Proxy:           http.ProxyURL(proxyURL),
			TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: caPool},
		},
	}

	// Plain HTTP through forward proxy.
	resp, err := client.Get(upstreamHTTP.URL + "/hello?x=1")
	if err != nil {
		t.Fatalf("proxied HTTP GET failed: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if !strings.Contains(string(body), "upstream-http") {
		t.Fatalf("unexpected HTTP body: %s", body)
	}

	// HTTPS MITM through forward proxy using Hearth Local CA.
	respTLS, err := client.Get(upstreamHTTPS.URL + "/secure")
	if err != nil {
		t.Fatalf("proxied HTTPS MITM GET failed: %v", err)
	}
	bodyTLS, _ := io.ReadAll(respTLS.Body)
	_ = respTLS.Body.Close()
	if !strings.Contains(string(bodyTLS), "upstream-https") {
		t.Fatalf("unexpected HTTPS MITM body: %s", bodyTLS)
	}

	recs := tap.Snapshot(true)
	if len(recs) != 2 {
		t.Fatalf("expected 2 captured proxy records, got %d", len(recs))
	}
	if recs[0].Scheme != "https" || recs[0].Path != "/secure" || recs[0].Source != TrafficSourceForward {
		t.Fatalf("unexpected MITM captured record: %+v", recs[0])
	}
	if recs[1].Scheme != "http" || recs[1].Path != "/hello" {
		t.Fatalf("unexpected HTTP captured record: %+v", recs[1])
	}

	// Stop must return to idle.
	stopped := fp.Stop()
	if stopped.Running {
		t.Fatalf("expected proxy stopped")
	}
}
