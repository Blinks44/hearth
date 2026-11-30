package kube

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"image/color"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/vt"
	"k8s.io/client-go/tools/remotecommand"
	"k8s.io/streaming/pkg/httpstream"

	"github.com/Blinks44/hearth/internal/detect"
	"github.com/Blinks44/hearth/internal/sysenv"
)

// MaxTermLines bounds the scrollback kept by TermBuffer.
const MaxTermLines = 2000

const (
	defaultTermCols = 120
	defaultTermRows = 24
)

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
type ExecHandle interface {
	Write(p []byte) (int, error)
	Resize(cols, rows uint16)
	Close() error
}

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
type TermColor uint8

const (
	TermColorDefault TermColor = iota
	TermColorBlack
	TermColorRed
	TermColorGreen
	TermColorYellow
	TermColorBlue
	TermColorMagenta
	TermColorCyan
	TermColorWhite
	TermColorBrightBlack
	TermColorBrightRed
	TermColorBrightGreen
	TermColorBrightYellow
	TermColorBrightBlue
	TermColorBrightMagenta
	TermColorBrightCyan
	TermColorBrightWhite
)

// TermSpan is a styled run of text inside a terminal line.
type TermSpan struct {
	Text   string
	Color  TermColor
	RGB    [3]uint8
	HasRGB bool
	Bold   bool
}

// TermLine is one rendered line in the embedded terminal scrollback.
type TermLine struct {
	Spans []TermSpan
}

// Plain returns the unstyled text of the line.
func (l TermLine) Plain() string {
	if len(l.Spans) == 0 {
		return ""
	}
	if len(l.Spans) == 1 {
		return l.Spans[0].Text
	}
	var b strings.Builder
	for _, sp := range l.Spans {
		b.WriteString(sp.Text)
	}
	return b.String()
}

// TermBuffer wraps a VT100/xterm emulator with bounded scrollback for the embedded terminal.
type TermBuffer struct {
	emu       *vt.Emulator
	drainDone chan struct{}
	replyMu   sync.RWMutex
	replyFn   func([]byte)
	maxLines  int
	cols      int
	rows      int
}

// SetReplyHandler registers a non-blocking callback invoked whenever the VT
// emulator emits a terminal query response (such as DSR/CPR or DA1).
func (b *TermBuffer) SetReplyHandler(fn func([]byte)) {
	if b == nil {
		return
	}
	b.replyMu.Lock()
	b.replyFn = fn
	b.replyMu.Unlock()
}

func (b *TermBuffer) replyHandler() func([]byte) {
	b.replyMu.RLock()
	fn := b.replyFn
	b.replyMu.RUnlock()
	return fn
}

func (b *TermBuffer) startEmulator() {
	emu := vt.NewEmulator(b.cols, b.rows)
	emu.SetScrollbackSize(b.maxLines)
	// vt.Emulator writes terminal query responses (e.g. CPR '\x1b[6n', DA1 '\x1b[c')
	// to an unbuffered io.Pipe synchronously during Write(). Drain it continuously
	// so Write() can never deadlock the UI thread.
	done := make(chan struct{})
	go func() {
		defer close(done)
		var tmp [256]byte
		for {
			n, err := emu.Read(tmp[:])
			if n > 0 {
				if fn := b.replyHandler(); fn != nil {
					cp := make([]byte, n)
					copy(cp, tmp[:n])
					fn(cp)
				}
			}
			if err != nil {
				return
			}
		}
	}()
	// Enable LNM (Line Feed / New Line mode) so bare '\n' returns carriage to column 0
	// while standard PTY '\r\n' continues to work identically.
	_, _ = emu.Write([]byte("\x1b[20h"))
	b.emu = emu
	b.drainDone = done
}

func (b *TermBuffer) stopEmulator() {
	if b.emu == nil {
		return
	}
	// Close the underlying PipeWriter first so emu.Read returns io.EOF without
	// racing against emu.Close writing the non-atomic emu.closed flag.
	if c, ok := b.emu.InputPipe().(io.Closer); ok {
		_ = c.Close()
	}
	if b.drainDone != nil {
		<-b.drainDone
		b.drainDone = nil
	}
	_ = b.emu.Close()
	b.emu = nil
}

// NewTermBuffer returns an empty TermBuffer capped at maxLines scrollback lines.
func NewTermBuffer(maxLines int) *TermBuffer {
	if maxLines <= 0 {
		maxLines = MaxTermLines
	}
	b := &TermBuffer{
		maxLines: maxLines,
		cols:     defaultTermCols,
		rows:     defaultTermRows,
	}
	b.startEmulator()
	return b
}

// Close shuts down the underlying VT emulator and its response-draining goroutine.
func (b *TermBuffer) Close() {
	if b == nil {
		return
	}
	b.SetReplyHandler(nil)
	b.stopEmulator()
}

// Size returns the current virtual terminal dimensions in columns and rows.
func (b *TermBuffer) Size() (cols, rows int) {
	if b == nil {
		return 0, 0
	}
	return b.cols, b.rows
}

// Cursor returns the cursor column and line index relative to Lines().
// The returned line may equal len(Lines()) when the cursor sits on a blank
// row below the last non-empty output line.
func (b *TermBuffer) Cursor() (col, line int) {
	if b == nil || b.emu == nil {
		return 0, 0
	}
	pos := b.emu.CursorPosition()
	sbLen := b.emu.Scrollback().Len()
	line = sbLen + pos.Y
	total := sbLen + b.nonEmptyScreenRows()
	if total > b.maxLines {
		line -= total - b.maxLines
	}
	return max(pos.X, 0), max(line, 0)
}

func (b *TermBuffer) nonEmptyScreenRows() int {
	w, h := b.emu.Width(), b.emu.Height()
	for y := h - 1; y >= 0; y-- {
		for x := w - 1; x >= 0; x-- {
			if !isBlankTermCell(b.emu.CellAt(x, y)) {
				return y + 1
			}
		}
	}
	return 0
}

// Resize updates the virtual terminal dimensions.
func (b *TermBuffer) Resize(cols, rows int) {
	if b == nil || b.emu == nil || cols <= 0 || rows <= 0 {
		return
	}
	if b.cols == cols && b.rows == rows {
		return
	}
	b.cols, b.rows = cols, rows
	b.emu.Resize(cols, rows)
}

// Clear resets the terminal screen, scrollback, and cursor state.
func (b *TermBuffer) Clear() {
	if b == nil {
		return
	}
	b.stopEmulator()
	b.startEmulator()
}

// Write feeds raw UTF-8 / ANSI bytes into the VT emulator.
func (b *TermBuffer) Write(data []byte) {
	if b == nil || len(data) == 0 || b.emu == nil {
		return
	}
	_, _ = b.emu.Write(data)
}

// Lines returns the scrollback lines followed by active screen lines up to the
// last non-empty row, capped at maxLines.
func (b *TermBuffer) Lines() []TermLine {
	if b.emu == nil {
		return nil
	}
	sbLines := b.emu.Scrollback().Lines()
	w, h := b.emu.Width(), b.emu.Height()
	screen := make([]TermLine, h)
	lastNonEmpty := -1
	for y := range h {
		line := rowToTermLine(w, func(x int) *uv.Cell { return b.emu.CellAt(x, y) })
		screen[y] = line
		if len(line.Spans) > 0 {
			lastNonEmpty = y
		}
	}
	activeCount := lastNonEmpty + 1
	total := len(sbLines) + activeCount
	if total == 0 {
		return nil
	}
	out := make([]TermLine, 0, total)
	for _, row := range sbLines {
		out = append(out, rowToTermLine(len(row), func(x int) *uv.Cell { return row.At(x) }))
	}
	out = append(out, screen[:activeCount]...)
	if len(out) > b.maxLines {
		out = out[len(out)-b.maxLines:]
	}
	return out
}

// PlainText joins all buffer lines with newlines for clipboard copy.
func (b *TermBuffer) PlainText() string {
	lines := b.Lines()
	if len(lines) == 0 {
		return ""
	}
	var sb strings.Builder
	for i, l := range lines {
		if i > 0 {
			sb.WriteByte('\n')
		}
		sb.WriteString(l.Plain())
	}
	return sb.String()
}

func isBlankTermCell(c *uv.Cell) bool {
	if c == nil || c.IsZero() || c.Content == "" {
		return true
	}
	return c.Content == " " && c.Style.Fg == nil && (c.Style.Attrs&uv.AttrBold) == 0
}

func mapTermColor(c color.Color) (TermColor, [3]uint8, bool) {
	if c == nil {
		return TermColorDefault, [3]uint8{}, false
	}
	switch v := c.(type) {
	case ansi.BasicColor:
		if v < 16 {
			return TermColor(int(TermColorBlack) + int(v)), [3]uint8{}, false
		}
	case ansi.IndexedColor:
		if v < 16 {
			return TermColor(int(TermColorBlack) + int(v)), [3]uint8{}, false
		}
	}
	r, g, b, _ := c.RGBA()
	return TermColorDefault, [3]uint8{uint8(r >> 8), uint8(g >> 8), uint8(b >> 8)}, true
}

func rowToTermLine(width int, at func(x int) *uv.Cell) TermLine {
	end := width
	for end > 0 && isBlankTermCell(at(end-1)) {
		end--
	}
	if end == 0 {
		return TermLine{}
	}
	var (
		spans  []TermSpan
		cur    strings.Builder
		curCol TermColor
		curRGB [3]uint8
		curHas bool
		curBld bool
		hasRun bool
	)
	for x := 0; x < end; {
		cell := at(x)
		text := " "
		var (
			col    TermColor
			rgb    [3]uint8
			hasRGB bool
			bold   bool
			step   = 1
		)
		if cell != nil && cell.Content != "" {
			text = cell.Content
			col, rgb, hasRGB = mapTermColor(cell.Style.Fg)
			bold = (cell.Style.Attrs & uv.AttrBold) != 0
			if cell.Width > 1 {
				step = cell.Width
			}
		}
		if hasRun && (col != curCol || rgb != curRGB || hasRGB != curHas || bold != curBld) {
			spans = append(spans, TermSpan{Text: cur.String(), Color: curCol, RGB: curRGB, HasRGB: curHas, Bold: curBld})
			cur.Reset()
		}
		curCol, curRGB, curHas, curBld, hasRun = col, rgb, hasRGB, bold, true
		cur.WriteString(text)
		x += step
	}
	if cur.Len() > 0 {
		spans = append(spans, TermSpan{Text: cur.String(), Color: curCol, RGB: curRGB, HasRGB: curHas, Bold: curBld})
	}
	return TermLine{Spans: spans}
}
