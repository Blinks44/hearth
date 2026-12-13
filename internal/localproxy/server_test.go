package localproxy

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Blinks44/hearth/internal/localtls"
)

func TestSlugifyAndFormatURL(t *testing.T) {
	t.Parallel()
	cases := []struct {
		in   string
		want string
	}{
		{"portal-app", "portal-app"},
		{"My Cool_App!", "my-cool-app"},
		{"  ---API  v2--- ", "api-v2"},
		{"Привет", "app"},
		{"", "app"},
	}
	for _, tc := range cases {
		if got := Slugify(tc.in); got != tc.want {
			t.Errorf("Slugify(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	if got := FormatURL("portal-app", "localhost", 18443, false); got != "https://portal-app.localhost:18443" {
		t.Fatalf("FormatURL high = %q", got)
	}
	if got := FormatURL("portal-app", "localhost", 18443, true); got != "https://portal-app.localhost" {
		t.Fatalf("FormatURL displayStandard = %q", got)
	}
	if got := FormatURL("portal-app", "test", 443, false); got != "https://portal-app.test" {
		t.Fatalf("FormatURL 443 = %q", got)
	}
}

func TestProxyHTTPSHeadersSSEWebSocketAndLifecycle(t *testing.T) {
	t.Parallel()

	ca, err := localtls.LoadOrCreate(t.TempDir())
	if err != nil {
		t.Fatalf("LoadOrCreate: %v", err)
	}

	// Upstream test server supporting normal requests, SSE, and raw HTTP/1.1 Upgrade (WebSocket).
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/headers":
			w.Header().Set("X-Seen-Proto", r.Header.Get("X-Forwarded-Proto"))
			w.Header().Set("X-Seen-Host", r.Header.Get("X-Forwarded-Host"))
			w.Header().Set("X-Seen-For", r.Header.Get("X-Forwarded-For"))
			_, _ = io.WriteString(w, "ok")
		case "/sse":
			w.Header().Set("Content-Type", "text/event-stream")
			flusher := w.(http.Flusher)
			_, _ = io.WriteString(w, "data: chunk1\n\n")
			flusher.Flush()
			_, _ = io.WriteString(w, "data: chunk2\n\n")
			flusher.Flush()
		case "/ws":
			if !strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
				http.Error(w, "not websocket", http.StatusBadRequest)
				return
			}
			hj, ok := w.(http.Hijacker)
			if !ok {
				http.Error(w, "no hijack", http.StatusInternalServerError)
				return
			}
			conn, rw, err := hj.Hijack()
			if err != nil {
				return
			}
			defer func() { _ = conn.Close() }()
			_, _ = rw.WriteString("HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n\r\n")
			_ = rw.Flush()
			line, err := rw.ReadString('\n')
			if err == nil {
				_, _ = rw.WriteString("echo:" + line)
				_ = rw.Flush()
			}
		default:
			w.WriteHeader(http.StatusOK)
		}
	}))
	defer upstream.Close()

	u, _ := url.Parse(upstream.URL)
	upstreamPort, _ := strconv.Atoi(u.Port())

	srv := NewServer()
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.Close(ctx)
	}()

	// Idle before any routes.
	if st := srv.Status(); st.Running {
		t.Fatalf("expected server idle before routes, got %+v", st)
	}

	cfg := Config{
		EphemeralPorts: true,
		TLSConfig:      ca.TLSConfig(),
	}
	routes := []Route{
		{Slug: "portal-app", Zone: ZoneLocalhost, ProjectName: "portal-app", TargetPort: upstreamPort},
		{Slug: "stopped-app", Zone: ZoneLocalhost, ProjectName: "stopped-app", TargetPort: 0},
	}
	st := srv.Reconcile(cfg, routes)
	if !st.Running || st.Error != "" || st.HTTPSPort == 0 || st.HTTPPort == 0 {
		t.Fatalf("Reconcile start failed: %+v", st)
	}

	pool := x509.NewCertPool()
	pool.AppendCertsFromPEM(ca.CertPEM)

	client := &http.Client{
		Timeout: 5 * time.Second,
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{
				RootCAs:    pool,
				ServerName: "portal-app.localhost",
			},
			DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, "tcp", st.HTTPSAddr)
			},
		},
	}

	// 1. HTTPS proxy + X-Forwarded headers.
	resp, err := client.Get("https://portal-app.localhost/headers")
	if err != nil {
		t.Fatalf("HTTPS GET /headers: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || string(body) != "ok" {
		t.Fatalf("GET /headers = %d %q", resp.StatusCode, string(body))
	}
	if got := resp.Header.Get("X-Seen-Proto"); got != "https" {
		t.Errorf("X-Forwarded-Proto = %q, want https", got)
	}
	if got := resp.Header.Get("X-Seen-Host"); got != "portal-app.localhost" {
		t.Errorf("X-Forwarded-Host = %q, want portal-app.localhost", got)
	}
	if got := resp.Header.Get("X-Seen-For"); got == "" {
		t.Errorf("X-Forwarded-For empty")
	}

	// 2. SSE streaming.
	resp, err = client.Get("https://portal-app.localhost/sse")
	if err != nil {
		t.Fatalf("HTTPS GET /sse: %v", err)
	}
	sseBody, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if !strings.Contains(string(sseBody), "data: chunk1") || !strings.Contains(string(sseBody), "data: chunk2") {
		t.Fatalf("SSE body = %q", string(sseBody))
	}

	// 3. WebSocket upgrade over HTTPS (HTTP/1.1 TLS).
	rawTLS, err := tls.Dial("tcp", st.HTTPSAddr, &tls.Config{
		RootCAs:    pool,
		ServerName: "portal-app.localhost",
		NextProtos: []string{"http/1.1"},
	})
	if err != nil {
		t.Fatalf("tls.Dial for ws: %v", err)
	}
	_, _ = io.WriteString(rawTLS, "GET /ws HTTP/1.1\r\nHost: portal-app.localhost\r\nConnection: Upgrade\r\nUpgrade: websocket\r\n\r\n")
	br := bufio.NewReader(rawTLS)
	statusLine, err := br.ReadString('\n')
	if err != nil || !strings.Contains(statusLine, "101") {
		_ = rawTLS.Close()
		t.Fatalf("WS upgrade status = %q err=%v", statusLine, err)
	}
	// Drain response headers.
	for {
		line, err := br.ReadString('\n')
		if err != nil || line == "\r\n" {
			break
		}
	}
	_, _ = io.WriteString(rawTLS, "hello-hmr\n")
	echo, err := br.ReadString('\n')
	_ = rawTLS.Close()
	if err != nil || echo != "echo:hello-hmr\n" {
		t.Fatalf("WS echo = %q err=%v", echo, err)
	}

	// 4. Stopped target renders friendly 502 HTML page.
	stoppedClient := &http.Client{
		Timeout: 5 * time.Second,
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{
				RootCAs:    pool,
				ServerName: "stopped-app.localhost",
			},
			DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, "tcp", st.HTTPSAddr)
			},
		},
	}
	resp, err = stoppedClient.Get("https://stopped-app.localhost/")
	if err != nil {
		t.Fatalf("GET stopped: %v", err)
	}
	errPage, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusBadGateway || !strings.Contains(string(errPage), "stopped-app") {
		t.Fatalf("stopped response = %d %q", resp.StatusCode, string(errPage))
	}

	// 5. Unknown host returns 404.
	req, _ := http.NewRequest(http.MethodGet, "http://"+st.HTTPAddr+"/", nil)
	req.Host = "unknown.localhost"
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET unknown: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown host status = %d, want 404", resp.StatusCode)
	}

	// 6. Empty route list stops listeners cleanly.
	st = srv.Reconcile(cfg, nil)
	if st.Running {
		t.Fatalf("expected server stopped when routes empty, got %+v", st)
	}
}
