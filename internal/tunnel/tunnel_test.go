package tunnel

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Blinks44/hearth/internal/run"
)

func TestParsePublicURL(t *testing.T) {
	t.Parallel()
	cases := []struct {
		provider Provider
		line     string
		want     string
	}{
		{
			ProviderCloudflared,
			"2026-12-07T18:00:00Z INF |  https://gentle-river-42.trycloudflare.com  |",
			"https://gentle-river-42.trycloudflare.com",
		},
		{
			ProviderNgrok,
			`t=2026-12-07T18:00:00Z lvl=info msg="started tunnel" obj=tunnels name=command_line addr=http://127.0.0.1:3000 url=https://abcd-1234.ngrok-free.app`,
			"https://abcd-1234.ngrok-free.app",
		},
		{
			ProviderTailscale,
			"Available on the internet:\nhttps://dev-mac.tail1234.ts.net/",
			"https://dev-mac.tail1234.ts.net/",
		},
		{
			ProviderCloudflared,
			"unrelated log line",
			"",
		},
	}
	for _, tc := range cases {
		if got := parsePublicURL(tc.provider, tc.line); got != tc.want {
			t.Errorf("parsePublicURL(%s, %q) = %q, want %q", tc.provider, tc.line, got, tc.want)
		}
	}
}

func TestManagerLifecycleCloudflaredAndStopForProject(t *testing.T) {
	t.Parallel()

	var changes atomic.Int32
	mgr := NewManager(func() { changes.Add(1) })
	started := make(chan run.Cmd, 1)
	mgr.linesFn = func(ctx context.Context, c run.Cmd, line func(string)) error {
		started <- c
		line("INF +------------------------------------------------------------------+")
		line("INF |  https://demo-preview.trycloudflare.com                          |")
		<-ctx.Done()
		return ctx.Err()
	}

	err := mgr.Start(StartRequest{
		Provider:    ProviderCloudflared,
		Binary:      "/usr/local/bin/cloudflared",
		LocalPort:   3000,
		ProjectPath: "/work/portal-app",
		ProjectName: "portal-app",
		TargetLabel: "dev (:3000)",
	})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}

	cmd := <-started
	if !cmd.KillGroup || !cmd.Interrupt || cmd.StopGrace <= 0 {
		t.Fatalf("expected KillGroup+Interrupt+StopGrace, got %+v", cmd)
	}

	// Wait until URL parsed.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		snap := mgr.Snapshot()
		if len(snap) == 1 && snap[0].State == StateRunning && snap[0].PublicURL == "https://demo-preview.trycloudflare.com" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	snap := mgr.Snapshot()
	if len(snap) != 1 || snap[0].State != StateRunning {
		t.Fatalf("snapshot = %+v, want running tunnel", snap)
	}

	mgr.StopForProject("/work/portal-app")
	if got := mgr.Snapshot(); len(got) != 0 {
		t.Fatalf("after StopForProject, snapshot = %+v, want empty", got)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	mgr.StopAll(ctx)
	if changes.Load() < 2 {
		t.Fatalf("expected onChange notifications, got %d", changes.Load())
	}
}

func TestManagerNgrokAPIPollAndUnexpectedExit(t *testing.T) {
	t.Parallel()

	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"tunnels": []map[string]string{
				{"public_url": "https://api-polled.ngrok-free.app"},
			},
		})
	}))
	defer api.Close()

	mgr := NewManager(nil)
	mgr.ngrokAPIURL = api.URL
	mgr.linesFn = func(ctx context.Context, _ run.Cmd, _ func(string)) error {
		<-ctx.Done()
		return ctx.Err()
	}

	if err := mgr.Start(StartRequest{
		Provider:  ProviderNgrok,
		Binary:    "/usr/local/bin/ngrok",
		LocalPort: 8080,
	}); err != nil {
		t.Fatalf("Start ngrok: %v", err)
	}

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		snap := mgr.Snapshot()
		if len(snap) == 1 && snap[0].PublicURL == "https://api-polled.ngrok-free.app" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	snap := mgr.Snapshot()
	if len(snap) != 1 || snap[0].PublicURL != "https://api-polled.ngrok-free.app" {
		t.Fatalf("ngrok snapshot = %+v", snap)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	mgr.StopAll(ctx)

	// Unexpected exit sets StateError with diagnostic line.
	errMgr := NewManager(nil)
	errMgr.linesFn = func(_ context.Context, _ run.Cmd, line func(string)) error {
		line("ERR authtoken required")
		return errors.New("exit status 1")
	}
	if err := errMgr.Start(StartRequest{
		Provider:  ProviderNgrok,
		Binary:    "/usr/local/bin/ngrok",
		LocalPort: 8081,
	}); err != nil {
		t.Fatalf("Start failing ngrok: %v", err)
	}

	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		snap := errMgr.Snapshot()
		if len(snap) == 1 && snap[0].State == StateError {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	snap = errMgr.Snapshot()
	if len(snap) != 1 || snap[0].State != StateError || snap[0].Error != "ERR authtoken required" {
		t.Fatalf("error snapshot = %+v", snap)
	}

	errMgr.StopAll(ctx)
}
