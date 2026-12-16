package apiclient

import (
	"context"
	"encoding/pem"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/Blinks44/hearth/internal/store"
)

func TestRunnerHTTPAndCustomCAAndLimits(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ok":
			if r.Header.Get("Authorization") != "Bearer top-secret" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			http.SetCookie(w, &http.Cookie{Name: "sid", Value: "abc", HttpOnly: true})
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"ok":true,"data":{"token":"next_tok_123"},"items":[{"id":"ord_1"}]}`))
		case "/large":
			w.Header().Set("Content-Type", "text/plain")
			_, _ = w.Write([]byte(strings.Repeat("x", 4096)))
		case "/slow":
			select {
			case <-time.After(5 * time.Second):
				w.WriteHeader(http.StatusOK)
			case <-r.Context().Done():
			}
		}
	}))
	defer srv.Close()

	// Write the test server's certificate to a temporary PEM file to test CustomCAPath.
	caPath := filepath.Join(t.TempDir(), "custom-ca.pem")
	caPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})
	if err := os.WriteFile(caPath, caPEM, 0o600); err != nil {
		t.Fatalf("write ca pem: %v", err)
	}

	runner := NewRunner()
	vars := map[string]string{"baseUrl": srv.URL, "tok": "top-secret"}
	req := Request{
		Method:       http.MethodGet,
		URL:          "{{baseUrl}}/ok",
		Auth:         store.APIAuth{Type: AuthBearer, Token: "{{tok}}"},
		CustomCAPath: caPath,
	}
	resp, err := runner.Execute(context.Background(), req, RunOptions{
		Vars:         vars,
		SecretValues: []string{"top-secret"},
		EnvID:        "local",
		EnvName:      "Local",
		UseCookieJar: true,
	})
	if err != nil {
		t.Fatalf("Execute with custom CA failed: %v", err)
	}
	if resp.StatusCode != http.StatusOK || resp.Timings.Total <= 0 || len(resp.Cookies) != 1 {
		t.Fatalf("unexpected response: status=%d timings=%+v cookies=%+v", resp.StatusCode, resp.Timings, resp.Cookies)
	}

	// JSONPath extraction.
	gotTok, err := ExtractJSONPath(resp.Body, "$.data.token")
	if err != nil || gotTok != "next_tok_123" {
		t.Fatalf("ExtractJSONPath $.data.token: got %q err=%v", gotTok, err)
	}
	gotID, err := ExtractJSONPath(resp.Body, "$.items[0].id")
	if err != nil || gotID != "ord_1" {
		t.Fatalf("ExtractJSONPath $.items[0].id: got %q err=%v", gotID, err)
	}

	// History must not retain raw secret values.
	hist := runner.History()
	if len(hist) != 1 || hist[0].Request.Auth.Token == "top-secret" {
		t.Fatalf("history leaked auth token: %+v", hist)
	}

	// Response size cap.
	largeResp, err := runner.Execute(context.Background(), Request{
		Method:       http.MethodGet,
		URL:          srv.URL + "/large",
		CustomCAPath: caPath,
	}, RunOptions{MaxResponseBytes: 512})
	if err != nil {
		t.Fatalf("large request failed: %v", err)
	}
	if !largeResp.Truncated || len(largeResp.Body) != 512 {
		t.Fatalf("expected truncated 512-byte body, got truncated=%v len=%d", largeResp.Truncated, len(largeResp.Body))
	}

	// Context cancellation.
	cancelCtx, cancel := context.WithTimeout(context.Background(), 80*time.Millisecond)
	defer cancel()
	if _, err := runner.Execute(cancelCtx, Request{
		Method:       http.MethodGet,
		URL:          srv.URL + "/slow",
		CustomCAPath: caPath,
	}, RunOptions{}); err == nil {
		t.Fatalf("expected cancellation error for /slow")
	}
}

func TestStreamSSE(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		flusher, _ := w.(http.Flusher)
		_, _ = fmt.Fprint(w, "event: token\nid: 1\ndata: hello\n\n")
		_, _ = fmt.Fprint(w, "event: done\ndata: world\n\n")
		if flusher != nil {
			flusher.Flush()
		}
	}))
	defer srv.Close()

	var msgs []StreamMessage
	err := StreamSSE(context.Background(), Request{
		Protocol: ProtocolSSE,
		Method:   http.MethodGet,
		URL:      srv.URL,
	}, RunOptions{}, func(m StreamMessage) {
		msgs = append(msgs, m)
	})
	if err != nil {
		t.Fatalf("StreamSSE failed: %v", err)
	}
	if len(msgs) != 2 || msgs[0].Event != "token" || msgs[0].Data != "hello" || msgs[1].Data != "world" {
		t.Fatalf("unexpected SSE messages: %+v", msgs)
	}
}

func TestConnectWebSocket(t *testing.T) {
	upgrader := websocket.Upgrader{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		for {
			mt, msg, err := conn.ReadMessage()
			if err != nil {
				return
			}
			_ = conn.WriteMessage(mt, append([]byte("echo:"), msg...))
		}
	}))
	defer srv.Close()

	var (
		mu   sync.Mutex
		got  []StreamMessage
		done = make(chan struct{}, 1)
	)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	client, err := ConnectWebSocket(ctx, Request{
		Protocol: ProtocolWS,
		URL:      srv.URL,
	}, RunOptions{}, func(m StreamMessage) {
		mu.Lock()
		got = append(got, m)
		mu.Unlock()
		select {
		case done <- struct{}{}:
		default:
		}
	}, nil)
	if err != nil {
		t.Fatalf("ConnectWebSocket failed: %v", err)
	}
	defer func() { _ = client.Close() }()

	if err := client.Send("ping"); err != nil {
		t.Fatalf("WS send failed: %v", err)
	}
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for WebSocket echo")
	}

	mu.Lock()
	defer mu.Unlock()
	if len(got) != 1 || got[0].Data != "echo:ping" {
		t.Fatalf("unexpected WS echo: %+v", got)
	}
}

func TestDiffResponses(t *testing.T) {
	left := &Response{
		Status:  "200 OK",
		Headers: http.Header{"X-Env": {"local"}, "Set-Cookie": {"s=secret1"}},
		Body:    []byte(`{"env":"local","tax":0,"total":100}`),
	}
	right := &Response{
		Status:  "200 OK",
		Headers: http.Header{"X-Env": {"prod"}, "X-Extra": {"1"}, "Set-Cookie": {"s=secret2"}},
		Body:    []byte(`{"env":"prod","tax":0.19,"total":119}`),
	}
	diff := DiffResponses(left, right)
	if !diff.StatusSame {
		t.Fatalf("expected same status")
	}
	if diff.AddedCount == 0 || diff.RemovedCnt == 0 {
		t.Fatalf("expected body diff lines, got +%d -%d", diff.AddedCount, diff.RemovedCnt)
	}
	// Sensitive Set-Cookie must be redacted identically on both sides so no secret leaks.
	for _, hd := range diff.HeaderDiffs {
		if strings.EqualFold(hd.Key, "Set-Cookie") {
			t.Fatalf("Set-Cookie secret should have been redacted before diff: %+v", hd)
		}
	}
}
