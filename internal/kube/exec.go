package kube

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"

	"k8s.io/client-go/tools/remotecommand"
	"k8s.io/streaming/pkg/httpstream"

	"github.com/Blinks44/hearth/internal/detect"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/internal/termbuf"
)

// MaxTermLines bounds the scrollback kept by TermBuffer.
const MaxTermLines = termbuf.MaxLines

// ExecSpec identifies an interactive container exec session.
type ExecSpec struct {
	Context    string
	Namespace  string
	Pod        string
	Container  string
	Shell      string
	Command    []string
	Cols, Rows uint16
}

// ExecHandle is the control surface for an active interactive session.
type ExecHandle = termbuf.ExecHandle

// ExecFunc starts an interactive container exec session and returns its handle.
type ExecFunc func(spec ExecSpec, onData func([]byte), onExit func(error)) (ExecHandle, error)

// ExecSession runs an interactive PTY session against a pod container through
// the Kubernetes API (WebSocket with SPDY fallback).
type ExecSession struct {
	cancel      context.CancelFunc
	stdinMu     sync.Mutex
	stdinCh     chan []byte
	stdinClosed bool
	sizes       *termSizeQueue
	closeOnce   sync.Once
	done        chan struct{}
}

// Write enqueues raw input bytes for the remote container stdin without
// blocking the caller (safe to call from the UI thread or VT reply goroutine).
func (s *ExecSession) Write(p []byte) (int, error) {
	if s == nil || len(p) == 0 {
		return 0, nil
	}
	cp := make([]byte, len(p))
	copy(cp, p)
	s.stdinMu.Lock()
	defer s.stdinMu.Unlock()
	if s.stdinClosed || s.stdinCh == nil {
		return 0, io.ErrClosedPipe
	}
	select {
	case s.stdinCh <- cp:
		return len(p), nil
	default:
		return 0, errors.New("terminal input buffer full")
	}
}

// Resize updates the remote container PTY dimensions.
func (s *ExecSession) Resize(cols, rows uint16) {
	if s == nil || s.sizes == nil || cols == 0 || rows == 0 {
		return
	}
	s.sizes.push(remotecommand.TerminalSize{Width: cols, Height: rows})
}

func (s *ExecSession) closeStdin() {
	s.stdinMu.Lock()
	if !s.stdinClosed && s.stdinCh != nil {
		s.stdinClosed = true
		close(s.stdinCh)
	}
	s.stdinMu.Unlock()
}

// Close terminates the exec session and releases all goroutines.
func (s *ExecSession) Close() error {
	if s == nil {
		return nil
	}
	s.closeOnce.Do(func() {
		s.cancel()
		s.closeStdin()
		s.sizes.close()
	})
	return nil
}

// Wait blocks until the underlying exec stream exits.
func (s *ExecSession) Wait() {
	if s == nil || s.done == nil {
		return
	}
	<-s.done
}

type termSizeQueue struct {
	mu     sync.Mutex
	closed bool
	ch     chan remotecommand.TerminalSize
}

func newTermSizeQueue(cols, rows uint16) *termSizeQueue {
	q := &termSizeQueue{ch: make(chan remotecommand.TerminalSize, 1)}
	if cols > 0 && rows > 0 {
		q.ch <- remotecommand.TerminalSize{Width: cols, Height: rows}
	}
	return q
}

func (q *termSizeQueue) Next() *remotecommand.TerminalSize {
	sz, ok := <-q.ch
	if !ok {
		return nil
	}
	return &sz
}

func (q *termSizeQueue) push(sz remotecommand.TerminalSize) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.closed {
		return
	}
	select {
	case <-q.ch:
	default:
	}
	select {
	case q.ch <- sz:
	default:
	}
}

func (q *termSizeQueue) close() {
	q.mu.Lock()
	defer q.mu.Unlock()
	if !q.closed {
		q.closed = true
		close(q.ch)
	}
}

type callbackWriter struct {
	fn func([]byte)
}

func (w callbackWriter) Write(p []byte) (int, error) {
	if len(p) > 0 && w.fn != nil {
		cp := make([]byte, len(p))
		copy(cp, p)
		w.fn(cp)
	}
	return len(p), nil
}

// ExecURL constructs the Kubernetes pod exec endpoint URL for spec.
func ExecURL(base *url.URL, spec ExecSpec) (*url.URL, error) {
	if base == nil || spec.Namespace == "" || spec.Pod == "" {
		return nil, errors.New("pod exec requires namespace and pod name")
	}
	cmd := spec.Command
	if len(cmd) == 0 {
		sh := cmp.Or(spec.Shell, "sh")
		cmd = []string{sh}
	}
	u := *base
	u.Path = strings.TrimSuffix(u.Path, "/") +
		"/api/v1/namespaces/" + url.PathEscape(spec.Namespace) +
		"/pods/" + url.PathEscape(spec.Pod) + "/exec"
	q := url.Values{
		"stdin":  {"true"},
		"stdout": {"true"},
		"stderr": {"false"},
		"tty":    {"true"},
	}
	if spec.Container != "" {
		q.Set("container", spec.Container)
	}
	for _, arg := range cmd {
		q.Add("command", arg)
	}
	u.RawQuery = q.Encode()
	return &u, nil
}

// StartExec opens an interactive TTY exec session into spec.Pod using api's
// cached kubeconfig authentication. Config loading, transport setup, and
// streaming run off the caller goroutine; onData receives raw output chunks
// and onExit is invoked once when the session ends.
func StartExec(ctx context.Context, api *API, env sysenv.Env, spec ExecSpec, onData func([]byte), onExit func(error)) (*ExecSession, error) {
	if api == nil {
		return nil, errors.New("kubernetes API client is unavailable")
	}
	if spec.Namespace == "" || spec.Pod == "" {
		return nil, errors.New("pod exec requires namespace and pod name")
	}

	cols, rows := spec.Cols, spec.Rows
	if cols == 0 {
		cols = 100
	}
	if rows == 0 {
		rows = 24
	}
	sessCtx, cancel := context.WithCancel(ctx)
	sizes := newTermSizeQueue(cols, rows)
	session := &ExecSession{
		cancel:  cancel,
		stdinCh: make(chan []byte, 256),
		sizes:   sizes,
		done:    make(chan struct{}),
	}

	go func() {
		defer close(session.done)
		defer func() {
			session.closeStdin()
			sizes.close()
		}()

		reportExit := func(err error) {
			if sessCtx.Err() != nil {
				err = nil
			}
			if onExit != nil {
				onExit(err)
			}
		}

		restCfg, base, err := api.execConfig(env, spec.Context)
		if err != nil {
			reportExit(&Error{Access: detect.KubeFailure(err.Error()), command: "kubernetes"})
			return
		}
		execURL, err := ExecURL(base, spec)
		if err != nil {
			reportExit(err)
			return
		}

		wsExec, wsErr := remotecommand.NewWebSocketExecutor(restCfg, http.MethodGet, execURL.String())
		spdyExec, spdyErr := remotecommand.NewSPDYExecutor(restCfg, http.MethodPost, execURL)
		var executor remotecommand.Executor
		switch {
		case wsErr == nil && spdyErr == nil:
			executor, err = remotecommand.NewFallbackExecutor(wsExec, spdyExec, func(err error) bool {
				return httpstream.IsUpgradeFailure(err) || httpstream.IsHTTPSProxyError(err)
			})
			if err != nil {
				reportExit(fmt.Errorf("create exec executor: %w", err))
				return
			}
		case wsErr == nil:
			executor = wsExec
		case spdyErr == nil:
			executor = spdyExec
		default:
			reportExit(fmt.Errorf("create exec executor: %w", wsErr))
			return
		}

		stdinR, stdinW := io.Pipe()
		writerDone := make(chan struct{})
		go func() {
			defer close(writerDone)
			defer func() { _ = stdinW.Close() }()
			for {
				select {
				case <-sessCtx.Done():
					return
				case chunk, ok := <-session.stdinCh:
					if !ok {
						return
					}
					if _, wErr := stdinW.Write(chunk); wErr != nil {
						return
					}
				}
			}
		}()

		streamErr := executor.StreamWithContext(sessCtx, remotecommand.StreamOptions{
			Stdin:             stdinR,
			Stdout:            callbackWriter{fn: onData},
			Tty:               true,
			TerminalSizeQueue: sizes,
		})
		canceled := sessCtx.Err() != nil
		_ = stdinR.Close()
		cancel()
		session.closeStdin()
		<-writerDone

		if canceled {
			streamErr = nil
		} else if streamErr != nil {
			streamErr = &Error{Access: detect.KubeFailure(streamErr.Error()), command: "kubernetes"}
		}
		if onExit != nil {
			onExit(streamErr)
		}
	}()

	return session, nil
}

// TermColor represents a basic ANSI SGR foreground color for terminal rendering.
type TermColor = termbuf.Color

const (
	TermColorDefault       = termbuf.ColorDefault
	TermColorBlack         = termbuf.ColorBlack
	TermColorRed           = termbuf.ColorRed
	TermColorGreen         = termbuf.ColorGreen
	TermColorYellow        = termbuf.ColorYellow
	TermColorBlue          = termbuf.ColorBlue
	TermColorMagenta       = termbuf.ColorMagenta
	TermColorCyan          = termbuf.ColorCyan
	TermColorWhite         = termbuf.ColorWhite
	TermColorBrightBlack   = termbuf.ColorBrightBlack
	TermColorBrightRed     = termbuf.ColorBrightRed
	TermColorBrightGreen   = termbuf.ColorBrightGreen
	TermColorBrightYellow  = termbuf.ColorBrightYellow
	TermColorBrightBlue    = termbuf.ColorBrightBlue
	TermColorBrightMagenta = termbuf.ColorBrightMagenta
	TermColorBrightCyan    = termbuf.ColorBrightCyan
	TermColorBrightWhite   = termbuf.ColorBrightWhite
)

// TermSpan is a styled run of text inside a terminal line.
type TermSpan = termbuf.Span

// TermLine is one rendered line in the embedded terminal scrollback.
type TermLine = termbuf.Line

// TermBuffer wraps a VT100/xterm emulator with bounded scrollback for the embedded terminal.
type TermBuffer = termbuf.Buffer

// NewTermBuffer returns an empty TermBuffer capped at maxLines scrollback lines.
func NewTermBuffer(maxLines int) *TermBuffer {
	return termbuf.New(maxLines)
}
