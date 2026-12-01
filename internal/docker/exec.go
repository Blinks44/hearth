package docker

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Blinks44/hearth/internal/termbuf"
)

// ExecSpec identifies an interactive Docker container exec session.
type ExecSpec struct {
	Target     Target
	Container  string
	Name       string
	Shell      string
	Command    []string
	Cols, Rows uint16
}

// ExecFunc starts an interactive container exec session and returns its handle.
type ExecFunc func(spec ExecSpec, onData func([]byte), onExit func(error)) (termbuf.ExecHandle, error)

type termSize struct {
	cols, rows uint16
}

// ExecSession runs an interactive TTY session against a Docker container via
// the Docker Engine HTTP API (/containers/{id}/exec + upgraded /exec/{id}/start).
type ExecSession struct {
	cancel       context.CancelFunc
	stdinMu      sync.Mutex
	stdinCh      chan []byte
	stdinClosed  bool
	resizeMu     sync.Mutex
	resizeCh     chan termSize
	resizeClosed bool
	connMu       sync.Mutex
	conn         net.Conn
	closeOnce    sync.Once
	done         chan struct{}
}

// Write enqueues raw input bytes for container stdin without blocking the UI thread.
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

// Resize schedules an asynchronous TTY resize request for the exec session.
func (s *ExecSession) Resize(cols, rows uint16) {
	if s == nil || cols == 0 || rows == 0 {
		return
	}
	s.resizeMu.Lock()
	defer s.resizeMu.Unlock()
	if s.resizeClosed || s.resizeCh == nil {
		return
	}
	select {
	case <-s.resizeCh:
	default:
	}
	select {
	case s.resizeCh <- termSize{cols: cols, rows: rows}:
	default:
	}
}

func (s *ExecSession) setConn(conn net.Conn) {
	s.connMu.Lock()
	s.conn = conn
	s.connMu.Unlock()
}

func (s *ExecSession) closeConn() {
	s.connMu.Lock()
	c := s.conn
	s.conn = nil
	s.connMu.Unlock()
	if c != nil {
		_ = c.Close()
	}
}

func (s *ExecSession) closeStdin() {
	s.stdinMu.Lock()
	if !s.stdinClosed && s.stdinCh != nil {
		s.stdinClosed = true
		close(s.stdinCh)
	}
	s.stdinMu.Unlock()
}

func (s *ExecSession) closeResize() {
	s.resizeMu.Lock()
	if !s.resizeClosed && s.resizeCh != nil {
		s.resizeClosed = true
		close(s.resizeCh)
	}
	s.resizeMu.Unlock()
}

// Close terminates the exec session and releases all goroutines and sockets.
func (s *ExecSession) Close() error {
	if s == nil {
		return nil
	}
	s.closeOnce.Do(func() {
		s.cancel()
		s.closeStdin()
		s.closeResize()
		s.closeConn()
	})
	return nil
}

// Wait blocks until the exec session finishes cleanup.
func (s *ExecSession) Wait() {
	if s == nil || s.done == nil {
		return
	}
	<-s.done
}

// StartExec opens an interactive TTY exec session into spec.Container through
// the Docker Engine API. Connection setup, streaming, and resizes run off the
// caller goroutine; onData receives raw TTY bytes and onExit runs once at exit.
func StartExec(ctx context.Context, spec ExecSpec, onData func([]byte), onExit func(error)) (*ExecSession, error) {
	if spec.Target.Endpoint == "" {
		return nil, errors.New("docker exec requires an engine endpoint")
	}
	if !ContainerID(spec.Container) {
		return nil, fmt.Errorf("docker exec: invalid container ID %q", spec.Container)
	}

	cols, rows := spec.Cols, spec.Rows
	if cols == 0 {
		cols = 100
	}
	if rows == 0 {
		rows = 24
	}
	sessCtx, cancel := context.WithCancel(ctx)
	session := &ExecSession{
		cancel:   cancel,
		stdinCh:  make(chan []byte, 256),
		resizeCh: make(chan termSize, 1),
		done:     make(chan struct{}),
	}
	session.resizeCh <- termSize{cols: cols, rows: rows}

	go func() {
		defer close(session.done)
		defer func() {
			cancel()
			session.closeStdin()
			session.closeResize()
			session.closeConn()
		}()

		reportExit := func(err error) {
			if sessCtx.Err() != nil {
				err = nil
			}
			if onExit != nil {
				onExit(err)
			}
		}

		tr := &http.Transport{
			DialContext: func(dctx context.Context, _, _ string) (net.Conn, error) {
				return dialDockerEndpoint(dctx, spec.Target.Endpoint)
			},
			DisableCompression: true,
		}
		defer tr.CloseIdleConnections()
		client := &http.Client{Transport: tr}

		cmd := spec.Command
		if len(cmd) == 0 {
			cmd = []string{cmp.Or(spec.Shell, "sh")}
		}
		execID, err := createDockerExec(sessCtx, client, spec.Container, cmd)
		if err != nil {
			reportExit(err)
			return
		}

		conn, br, err := startDockerExecStream(sessCtx, spec.Target.Endpoint, execID)
		if err != nil {
			reportExit(err)
			return
		}
		session.setConn(conn)
		if sessCtx.Err() != nil {
			reportExit(nil)
			return
		}

		var auxWG sync.WaitGroup
		auxWG.Go(func() {
			for {
				select {
				case <-sessCtx.Done():
					return
				case sz, ok := <-session.resizeCh:
					if !ok {
						return
					}
					resizeCtx, rCancel := context.WithTimeout(sessCtx, 3*time.Second)
					_ = resizeDockerExec(resizeCtx, client, execID, sz.cols, sz.rows)
					rCancel()
				}
			}
		})
		auxWG.Go(func() {
			for {
				select {
				case <-sessCtx.Done():
					return
				case chunk, ok := <-session.stdinCh:
					if !ok {
						return
					}
					if _, wErr := conn.Write(chunk); wErr != nil {
						return
					}
				}
			}
		})

		var readErr error
		buf := make([]byte, 4096)
		for {
			n, rErr := br.Read(buf)
			if n > 0 && onData != nil {
				cp := make([]byte, n)
				copy(cp, buf[:n])
				onData(cp)
			}
			if rErr != nil {
				if !errors.Is(rErr, io.EOF) && sessCtx.Err() == nil {
					readErr = rErr
				}
				break
			}
		}

		canceled := sessCtx.Err() != nil
		cancel()
		session.closeStdin()
		session.closeResize()
		session.closeConn()
		auxWG.Wait()

		if canceled {
			readErr = nil
		}
		if onExit != nil {
			onExit(readErr)
		}
	}()

	return session, nil
}

func createDockerExec(ctx context.Context, client *http.Client, containerID string, cmd []string) (string, error) {
	reqCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	payload := struct {
		AttachStdin  bool     `json:"AttachStdin"`
		AttachStdout bool     `json:"AttachStdout"`
		AttachStderr bool     `json:"AttachStderr"`
		Tty          bool     `json:"Tty"`
		Cmd          []string `json:"Cmd"`
		Env          []string `json:"Env"`
	}{
		AttachStdin:  true,
		AttachStdout: true,
		AttachStderr: true,
		Tty:          true,
		Cmd:          cmd,
		Env:          []string{"TERM=xterm-256color"},
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("docker exec create: %w", err)
	}
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost,
		"http://docker/containers/"+url.PathEscape(containerID)+"/exec", bytes.NewReader(body))
	if err != nil {
		return "", fmt.Errorf("docker exec create: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("docker exec create: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", fmt.Errorf("docker exec create: %w", err)
	}
	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("docker exec create: %s", dockerAPIErrorMessage(resp.StatusCode, respBody))
	}
	var created struct {
		ID string `json:"Id"`
	}
	if err := json.Unmarshal(respBody, &created); err != nil || created.ID == "" {
		return "", errors.New("docker exec create: empty exec ID")
	}
	return created.ID, nil
}

func startDockerExecStream(ctx context.Context, endpoint, execID string) (net.Conn, *bufio.Reader, error) {
	conn, err := dialDockerEndpoint(ctx, endpoint)
	if err != nil {
		return nil, nil, fmt.Errorf("docker exec connect: %w", err)
	}
	startBody := []byte(`{"Detach":false,"Tty":true}`)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		"http://docker/exec/"+url.PathEscape(execID)+"/start", bytes.NewReader(startBody))
	if err != nil {
		_ = conn.Close()
		return nil, nil, fmt.Errorf("docker exec start: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Connection", "Upgrade")
	req.Header.Set("Upgrade", "tcp")
	req.ContentLength = int64(len(startBody))

	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
	if err := req.Write(conn); err != nil {
		_ = conn.Close()
		return nil, nil, fmt.Errorf("docker exec start: %w", err)
	}
	br := bufio.NewReader(conn)
	resp, err := http.ReadResponse(br, req)
	if err != nil {
		_ = conn.Close()
		return nil, nil, fmt.Errorf("docker exec start: %w", err)
	}
	_ = conn.SetDeadline(time.Time{})
	if resp.StatusCode != http.StatusSwitchingProtocols && resp.StatusCode != http.StatusOK {
		errBody, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		_ = resp.Body.Close()
		_ = conn.Close()
		return nil, nil, fmt.Errorf("docker exec start: %s", dockerAPIErrorMessage(resp.StatusCode, errBody))
	}
	return conn, br, nil
}

func resizeDockerExec(ctx context.Context, client *http.Client, execID string, cols, rows uint16) error {
	u := "http://docker/exec/" + url.PathEscape(execID) + "/resize?h=" +
		strconv.Itoa(int(rows)) + "&w=" + strconv.Itoa(int(cols))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, nil)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	_ = resp.Body.Close()
	return nil
}

func dockerAPIErrorMessage(status int, body []byte) string {
	var apiErr struct {
		Message string `json:"message"`
	}
	if json.Unmarshal(body, &apiErr) == nil && strings.TrimSpace(apiErr.Message) != "" {
		return strings.TrimSpace(apiErr.Message)
	}
	msg := strings.TrimSpace(string(body))
	if msg != "" {
		return msg
	}
	return http.StatusText(status)
}
