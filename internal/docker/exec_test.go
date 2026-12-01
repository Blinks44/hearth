package docker

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestStartExecStreamAndResize(t *testing.T) {
	t.Parallel()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer func() { _ = ln.Close() }()

	var (
		mu          sync.Mutex
		gotCreate   []string
		gotResizes  []string
		gotInput    string
		resizeReady = make(chan struct{}, 2)
		inputReady  = make(chan struct{}, 1)
	)

	srv := &http.Server{
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch {
			case strings.HasSuffix(r.URL.Path, "/exec") && r.Method == http.MethodPost:
				var body struct {
					Tty bool     `json:"Tty"`
					Cmd []string `json:"Cmd"`
				}
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					http.Error(w, err.Error(), http.StatusBadRequest)
					return
				}
				if !body.Tty {
					http.Error(w, "expected Tty=true", http.StatusBadRequest)
					return
				}
				mu.Lock()
				gotCreate = body.Cmd
				mu.Unlock()
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusCreated)
				_, _ = w.Write([]byte(`{"Id":"exec-123"}`))

			case r.URL.Path == "/exec/exec-123/start" && r.Method == http.MethodPost:
				var startReq struct {
					Detach bool `json:"Detach"`
					Tty    bool `json:"Tty"`
				}
				if err := json.NewDecoder(r.Body).Decode(&startReq); err != nil {
					http.Error(w, err.Error(), http.StatusBadRequest)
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
				_, _ = rw.WriteString("HTTP/1.1 101 UPGRADED\r\nContent-Type: application/vnd.docker.raw-stream\r\nConnection: Upgrade\r\nUpgrade: tcp\r\n\r\n")
				_, _ = rw.WriteString("welcome$ ")
				_ = rw.Flush()

				line, err := bufio.NewReader(rw).ReadString('\r')
				if err == nil {
					mu.Lock()
					gotInput = line
					mu.Unlock()
					select {
					case inputReady <- struct{}{}:
					default:
					}
					_, _ = rw.WriteString("echo:" + line)
					_ = rw.Flush()
				}
				// Wait briefly before closing so client reads echoed output cleanly.
				time.Sleep(40 * time.Millisecond)

			case r.URL.Path == "/exec/exec-123/resize" && r.Method == http.MethodPost:
				mu.Lock()
				gotResizes = append(gotResizes, r.URL.Query().Get("w")+"x"+r.URL.Query().Get("h"))
				mu.Unlock()
				select {
				case resizeReady <- struct{}{}:
				default:
				}
				w.WriteHeader(http.StatusOK)

			default:
				http.NotFound(w, r)
			}
		}),
	}
	go func() { _ = srv.Serve(ln) }()
	defer func() { _ = srv.Close() }()

	cid := strings.Repeat("a", 64)
	var (
		outMu     sync.Mutex
		outBuf    strings.Builder
		gotPrompt = make(chan struct{}, 1)
		exited    = make(chan error, 1)
	)

	sess, err := StartExec(context.Background(), ExecSpec{
		Target:    Target{Endpoint: "tcp://" + ln.Addr().String()},
		Container: cid,
		Shell:     "bash",
		Cols:      90,
		Rows:      30,
	}, func(chunk []byte) {
		outMu.Lock()
		outBuf.Write(chunk)
		cur := outBuf.String()
		outMu.Unlock()
		if strings.Contains(cur, "welcome$ ") {
			select {
			case gotPrompt <- struct{}{}:
			default:
			}
		}
	}, func(err error) {
		exited <- err
	})
	if err != nil {
		t.Fatalf("StartExec: %v", err)
	}
	defer func() { _ = sess.Close() }()

	select {
	case <-gotPrompt:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for initial prompt")
	}

	sess.Resize(120, 40)
	if _, err := sess.Write([]byte("ls\r")); err != nil {
		t.Fatalf("Write: %v", err)
	}

	select {
	case <-inputReady:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for stdin echo")
	}

	select {
	case err := <-exited:
		if err != nil {
			t.Fatalf("unexpected exit error: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for session exit")
	}
	sess.Wait()

	mu.Lock()
	defer mu.Unlock()
	if len(gotCreate) != 1 || gotCreate[0] != "bash" {
		t.Fatalf("gotCreate = %v, want [bash]", gotCreate)
	}
	if gotInput != "ls\r" {
		t.Fatalf("gotInput = %q, want %q", gotInput, "ls\r")
	}
	if len(gotResizes) == 0 {
		t.Fatal("expected at least one resize call")
	}
	outMu.Lock()
	gotOut := outBuf.String()
	outMu.Unlock()
	if !strings.Contains(gotOut, "echo:ls\r") {
		t.Fatalf("output %q missing echoed command", gotOut)
	}
}

func TestStartExecRejectsInvalidID(t *testing.T) {
	t.Parallel()
	_, err := StartExec(context.Background(), ExecSpec{
		Target:    Target{Endpoint: "tcp://127.0.0.1:2375"},
		Container: "not-a-valid-id",
	}, nil, nil)
	if err == nil {
		t.Fatal("expected error for invalid container ID")
	}
	var s *ExecSession
	if n, err := s.Write([]byte("x")); n != 0 || err != nil {
		t.Fatalf("nil session Write = (%d, %v), want (0, nil)", n, err)
	}
	_ = io.EOF
}
