package ui

import (
	"bytes"
	"math"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/kube"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/internal/termbuf"
	"github.com/Blinks44/hearth/locales"
)

type fakeExecHandle struct {
	written bytes.Buffer
	cols    uint16
	rows    uint16
	closed  bool
}

func (f *fakeExecHandle) Write(p []byte) (int, error) { return f.written.Write(p) }
func (f *fakeExecHandle) Resize(cols, rows uint16)    { f.cols, f.rows = cols, rows }
func (f *fakeExecHandle) Close() error {
	f.closed = true
	return nil
}

func TestKubeEmbeddedTerminal(t *testing.T) {
	a, tt, _ := openShop(t)
	var specs []kube.ExecSpec
	var handles []*fakeExecHandle
	var emit func([]byte)
	var extOpened kube.Shell

	a.StartKubeExec = func(spec kube.ExecSpec, onData func([]byte), _ func(error)) (kube.ExecHandle, error) {
		h := &fakeExecHandle{}
		specs = append(specs, spec)
		handles = append(handles, h)
		emit = onData
		return h, nil
	}
	a.OpenKubeShell = func(s kube.Shell, done func(error)) {
		extOpened = s
		done(nil)
	}

	tt.Frame()
	if err := tt.Click("checkout-api-7d9f8c5b-x2k4p"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)

	if err := tt.Click(locales.KubeTermOpen()); err != nil {
		t.Fatalf("open terminal: %v", err)
	}
	tt.Advance(time.Second)
	if len(specs) != 1 || specs[0].Pod != "checkout-api-7d9f8c5b-x2k4p" || specs[0].Shell != "sh" {
		t.Fatalf("specs = %+v", specs)
	}

	emit([]byte("\x1b[32m/app$\x1b[0m ready\r\n"))
	tt.Advance(time.Second)
	hasTexts(t, tt, "/app$ ready")

	vpLabel := locales.KubeTermOpen() + ": " + a.cluster.term.tabs[0].title
	if !tt.Focused(vpLabel) {
		t.Fatalf("expected terminal viewport %q to be focused after open", vpLabel)
	}

	// Interactive typing + Tab autocomplete + Enter + Up arrow + slash stay in terminal.
	tt.Type("cd ass")
	tt.Key(0, ui.KeyTab)
	if !tt.Focused(vpLabel) {
		t.Fatalf("Tab moved focus out of terminal viewport %q", vpLabel)
	}
	tt.Key(0, ui.KeyEnter)
	tt.Key(0, ui.KeyUp)
	tt.Key(0, ui.KeySlash)
	tt.Type("/")
	tt.Advance(time.Second)
	if !tt.Focused(vpLabel) {
		t.Fatalf("Slash shortcut stole focus from terminal viewport %q", vpLabel)
	}
	wantInput := "cd ass\t\r\x1b[A/"
	if got := handles[0].written.String(); got != wantInput {
		t.Fatalf("written = %q, want %q", got, wantInput)
	}
	if handles[0].cols < 40 || handles[0].rows < 6 {
		t.Fatalf("expected PTY resize to viewport dimensions, got (%d, %d)", handles[0].cols, handles[0].rows)
	}

	// Switch shell to bash -> clears old buffer, reconnects cleanly, closes old handle.
	if err := tt.Click("bash"); err != nil {
		t.Fatalf("switch to bash: %v", err)
	}
	tt.Advance(time.Second)
	if len(specs) != 2 || specs[1].Shell != "bash" || !handles[0].closed {
		t.Fatalf("after shell switch: specs=%+v, oldClosed=%v", specs, handles[0].closed)
	}
	if got := a.cluster.term.tabs[0].buf.PlainText(); got != "" {
		t.Fatalf("expected buffer cleared on shell switch, got %q", got)
	}

	// Quick ^C toolbar button writes ETX and returns focus to terminal.
	if err := tt.Click("^C"); err != nil {
		t.Fatalf("click ^C: %v", err)
	}
	tt.Advance(time.Second)
	if got := handles[1].written.String(); got != "\x03" {
		t.Fatalf("after ^C: written = %q, want %q", got, "\x03")
	}

	// External terminal pop-out preserves chosen shell.
	if err := tt.Click(locales.KubeTermExternal()); err != nil {
		t.Fatalf("external terminal: %v", err)
	}
	tt.Advance(time.Second)
	if extOpened.Pod != "checkout-api-7d9f8c5b-x2k4p" || extOpened.Shell != "bash" {
		t.Fatalf("extOpened = %+v", extOpened)
	}

	// Close all closes active handle and hides drawer.
	if err := tt.Click(locales.KubeTermCloseAll()); err != nil {
		t.Fatalf("close all: %v", err)
	}
	tt.Advance(time.Second)
	if !handles[1].closed || len(a.cluster.term.tabs) != 0 || a.cluster.term.focused {
		t.Fatalf("expected closed handle and empty tabs, closed=%v tabs=%d focused=%v",
			handles[1].closed, len(a.cluster.term.tabs), a.cluster.term.focused)
	}
}

func TestPodDetailSingleRowHeader(t *testing.T) {
	if err := RegisterFonts(); err != nil {
		t.Fatal(err)
	}
	for _, size := range [][2]int{{1280, 820}, {1000, 680}} {
		a, tt, _ := openShop(t)
		tt.Resize(float32(size[0]), float32(size[1]))
		a.StartKubeExec = func(_ kube.ExecSpec, _ func([]byte), _ func(error)) (kube.ExecHandle, error) {
			return &fakeExecHandle{}, nil
		}
		a.OpenKubeShell = func(_ kube.Shell, done func(error)) { done(nil) }
		a.CheckForwardPort = func(port int, done func(int, error)) { done(port, nil) }
		a.RunForward = func(_ ops.Forward, _ func(kube.ForwardPod), _ func(error)) func() { return func() {} }
		a.BuildPlan = func(_ func(sysenv.Env, ops.Terminal) (ops.Plan, error), _ func(ops.Plan, error)) {}
		a.NotifyAll()
		tt.Advance(time.Second)
		if err := tt.Click("checkout-api-7d9f8c5b-x2k4p"); err != nil {
			t.Fatal(err)
		}
		tt.Advance(time.Second)

		events, ok := tt.Find(locales.KubeTabEvents())
		if !ok {
			t.Fatalf("%dx%d: Events tab not found", size[0], size[1])
		}
		actions := []string{
			locales.KubeLogsOpen(),
			locales.KubeForwardOpen(),
			locales.KubeTermOpen(),
			locales.KubeShellAction(),
			locales.KubeResourceEdit(),
			locales.KubeResourceDelete(),
		}
		for _, label := range actions {
			r, ok := tt.Find(label)
			if !ok {
				t.Fatalf("%dx%d: action %q not found", size[0], size[1], label)
			}
			// Tabs and icon actions must sit on the same horizontal row.
			if math.Abs(float64((r.Y+r.H/2)-(events.Y+events.H/2))) > 3 {
				t.Fatalf("%dx%d: action %q wrapped onto another row: action=%+v events=%+v", size[0], size[1], label, r, events)
			}
			// Icon actions sit to the right of the tabs.
			if r.X < events.X+events.W {
				t.Fatalf("%dx%d: action %q overlaps tabs: action=%+v events=%+v", size[0], size[1], label, r, events)
			}
		}
	}
}

func TestKubeTerminalDragResize(t *testing.T) {
	a, tt, _ := openShop(t)
	h := &fakeExecHandle{}
	a.StartKubeExec = func(_ kube.ExecSpec, _ func([]byte), _ func(error)) (kube.ExecHandle, error) {
		return h, nil
	}

	tt.Frame()
	if err := tt.Click("checkout-api-7d9f8c5b-x2k4p"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if err := tt.Click(locales.KubeTermOpen()); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)

	vpLabel := locales.KubeTermOpen() + ": " + a.cluster.term.tabs[0].title
	if !tt.Focused(vpLabel) {
		t.Fatalf("expected terminal viewport %q focused before resize", vpLabel)
	}
	startH := a.cluster.term.height
	startRows := h.rows

	grip, ok := tt.Find(locales.KubeTermResize())
	if !ok {
		t.Fatalf("resize grip %q not found", locales.KubeTermResize())
	}
	cx := grip.X + grip.W/2
	cy := grip.Y + grip.H/2
	tt.Press(ui.Point{X: cx, Y: cy}, 0)
	tt.MoveTo(ui.Point{X: cx, Y: cy - 120})
	tt.Release(ui.Point{X: cx, Y: cy - 120})
	tt.Advance(time.Second)

	if a.cluster.term.height < startH+100 {
		t.Fatalf("expected drawer height to grow by ~120 from %v, got %v", startH, a.cluster.term.height)
	}
	if h.rows <= startRows {
		t.Fatalf("expected PTY rows to increase after dragging upward: before=%d after=%d", startRows, h.rows)
	}
	if !tt.Focused(vpLabel) {
		t.Fatalf("dragging resize grip stole focus from terminal viewport %q", vpLabel)
	}
}

func TestTermLineSpansCursor(t *testing.T) {
	fg := style.Hex("#F3EFEA")
	line := termbuf.Line{
		Spans: []termbuf.Span{{Text: "/etc # "}},
	}
	spans := termLineSpans(line, fg, true, 7, true)
	if len(spans) != 2 {
		t.Fatalf("expected 2 spans (prompt + cursor), got %d: %+v", len(spans), spans)
	}
	if spans[0].Text != "/etc # " {
		t.Fatalf("prompt span = %q, want %q", spans[0].Text, "/etc # ")
	}
	if spans[1].Text != " " || style.Resolve(spans[1].Style).Background() != Accent {
		t.Fatalf("cursor span = %+v, want space with Accent background", spans[1])
	}
}

func TestKubeTerminalCursorBlinkAndHeight(t *testing.T) {
	a, tt, _ := openShop(t)
	var emit func([]byte)
	a.StartKubeExec = func(_ kube.ExecSpec, onData func([]byte), _ func(error)) (kube.ExecHandle, error) {
		emit = onData
		return &fakeExecHandle{}, nil
	}

	tt.Frame()
	if err := tt.Click("checkout-api-7d9f8c5b-x2k4p"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if err := tt.Click(locales.KubeTermOpen()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	vpLabel := locales.KubeTermOpen() + ": " + a.cluster.term.tabs[0].title
	vp, ok := tt.Find(vpLabel)
	if !ok {
		t.Fatalf("terminal viewport %q not found", vpLabel)
	}

	countAccent := func() (total, minY, maxY int) {
		img := tt.Image()
		minY = 1 << 30
		x0, x1 := int(vp.X), int(vp.X+vp.W)
		y0, y1 := int(vp.Y), int(vp.Y+vp.H)
		for y := y0; y < y1; y++ {
			for x := x0; x < x1; x++ {
				p := img.RGBAAt(x, y)
				// Accent is #D84A26 (high R, low B).
				if p.R > 180 && p.G < 110 && p.B < 70 {
					total++
					if y < minY {
						minY = y
					}
					if y > maxY {
						maxY = y
					}
				}
			}
		}
		return total, minY, maxY
	}

	// Clear-screen leaves an empty buffer with cursor at (0, 0) on a blank line.
	emit([]byte("\x1b[2J\x1b[H"))
	tt.Frame()
	onPixels, minY, maxY := countAccent()
	if onPixels == 0 {
		t.Fatalf("expected visible cursor block on blank line")
	}
	if maxY-minY > int(termLineHeight)+2 {
		t.Fatalf("cursor bled vertically on blank line: span=%d px (minY=%d maxY=%d)", maxY-minY, minY, maxY)
	}

	// Halfway through blink cycle (off phase): cursor hides.
	tt.Advance(termBlinkPeriod + 50*time.Millisecond)
	offPixels, _, _ := countAccent()
	if offPixels != 0 {
		t.Fatalf("expected cursor hidden during blink off phase, got %d accent pixels", offPixels)
	}

	// Move cursor onto a character on a lower line (like pressing Left arrow on "/ # sdfa").
	emit([]byte("line-one\r\nline-two\r\n/ # sdfa\x1b[2D"))
	tt.Frame()
	charPixels, minY, maxY := countAccent()
	if charPixels == 0 {
		t.Fatalf("expected cursor visible immediately after cursor move")
	}
	if maxY-minY > int(termLineHeight)+2 {
		t.Fatalf("cursor on character bled vertically across rows: span=%d px (minY=%d maxY=%d)", maxY-minY, minY, maxY)
	}
}
