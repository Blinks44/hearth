// Package termbuf wraps a VT100/xterm emulator with bounded scrollback for
// Hearth's embedded interactive terminals (Kubernetes pods and Docker containers).
package termbuf

import (
	"image/color"
	"io"
	"strings"
	"sync"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/vt"
)

// MaxLines bounds the scrollback kept by Buffer.
const MaxLines = 2000

const (
	defaultCols = 120
	defaultRows = 24
)

// ExecHandle is the control surface for an active interactive PTY session.
type ExecHandle interface {
	Write(p []byte) (int, error)
	Resize(cols, rows uint16)
	Close() error
}

// Color represents a basic ANSI SGR foreground color for terminal rendering.
type Color uint8

const (
	ColorDefault Color = iota
	ColorBlack
	ColorRed
	ColorGreen
	ColorYellow
	ColorBlue
	ColorMagenta
	ColorCyan
	ColorWhite
	ColorBrightBlack
	ColorBrightRed
	ColorBrightGreen
	ColorBrightYellow
	ColorBrightBlue
	ColorBrightMagenta
	ColorBrightCyan
	ColorBrightWhite
)

// Span is a styled run of text inside a terminal or log line.
type Span struct {
	Text          string
	Color         Color
	RGB           [3]uint8
	HasRGB        bool
	BgColor       Color
	BgRGB         [3]uint8
	HasBgRGB      bool
	Bold          bool
	Faint         bool
	Italic        bool
	Underline     bool
	Strikethrough bool
	Reverse       bool
	Link          string
}

type spanStyle struct {
	color         Color
	rgb           [3]uint8
	hasRGB        bool
	bgColor       Color
	bgRGB         [3]uint8
	hasBgRGB      bool
	bold          bool
	faint         bool
	italic        bool
	underline     bool
	strikethrough bool
	reverse       bool
	link          string
}

func (s spanStyle) isDefault() bool {
	return s == (spanStyle{})
}

func (s spanStyle) makeSpan(text string) Span {
	return Span{
		Text:          text,
		Color:         s.color,
		RGB:           s.rgb,
		HasRGB:        s.hasRGB,
		BgColor:       s.bgColor,
		BgRGB:         s.bgRGB,
		HasBgRGB:      s.hasBgRGB,
		Bold:          s.bold,
		Faint:         s.faint,
		Italic:        s.italic,
		Underline:     s.underline,
		Strikethrough: s.strikethrough,
		Reverse:       s.reverse,
		Link:          s.link,
	}
}

// Line is one rendered line in the embedded terminal scrollback.
type Line struct {
	Spans []Span
}

// Plain returns the unstyled text of the line.
func (l Line) Plain() string {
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

// Buffer wraps a VT100/xterm emulator with bounded scrollback for the embedded terminal.
type Buffer struct {
	emu         *vt.Emulator
	drainDone   chan struct{}
	replyMu     sync.RWMutex
	replyFn     func([]byte)
	maxLines    int
	cols        int
	rows        int
	rev         uint64
	cachedLines []Line
	cachedRev   uint64
}

// New returns an empty Buffer capped at maxLines scrollback lines.
func New(maxLines int) *Buffer {
	if maxLines <= 0 {
		maxLines = MaxLines
	}
	b := &Buffer{
		maxLines: maxLines,
		cols:     defaultCols,
		rows:     defaultRows,
	}
	b.startEmulator()
	return b
}

// SetReplyHandler registers a non-blocking callback invoked whenever the VT
// emulator emits a terminal query response (such as DSR/CPR or DA1).
func (b *Buffer) SetReplyHandler(fn func([]byte)) {
	if b == nil {
		return
	}
	b.replyMu.Lock()
	b.replyFn = fn
	b.replyMu.Unlock()
}

func (b *Buffer) replyHandler() func([]byte) {
	b.replyMu.RLock()
	fn := b.replyFn
	b.replyMu.RUnlock()
	return fn
}

func (b *Buffer) startEmulator() {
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

func (b *Buffer) stopEmulator() {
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

// Close shuts down the underlying VT emulator and its response-draining goroutine.
func (b *Buffer) Close() {
	if b == nil {
		return
	}
	b.SetReplyHandler(nil)
	b.stopEmulator()
	b.cachedLines = nil
}

// Size returns the current virtual terminal dimensions in columns and rows.
func (b *Buffer) Size() (cols, rows int) {
	if b == nil {
		return 0, 0
	}
	return b.cols, b.rows
}

// Cursor returns the cursor column and line index relative to Lines().
// The returned line may equal len(Lines()) when the cursor sits on a blank
// row below the last non-empty output line.
func (b *Buffer) Cursor() (col, line int) {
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

func (b *Buffer) nonEmptyScreenRows() int {
	w, h := b.emu.Width(), b.emu.Height()
	for y := h - 1; y >= 0; y-- {
		for x := w - 1; x >= 0; x-- {
			if !isBlankCell(b.emu.CellAt(x, y)) {
				return y + 1
			}
		}
	}
	return 0
}

// Revision returns a monotonic counter incremented on each Write, Clear, or Resize.
func (b *Buffer) Revision() uint64 {
	if b == nil {
		return 0
	}
	return b.rev
}

// Resize updates the virtual terminal dimensions.
func (b *Buffer) Resize(cols, rows int) {
	if b == nil || b.emu == nil || cols <= 0 || rows <= 0 {
		return
	}
	if b.cols == cols && b.rows == rows {
		return
	}
	b.cols, b.rows = cols, rows
	b.emu.Resize(cols, rows)
	b.cachedLines = nil
	b.rev++
}

// Clear resets the terminal screen, scrollback, and cursor state.
func (b *Buffer) Clear() {
	if b == nil {
		return
	}
	b.stopEmulator()
	b.startEmulator()
	b.cachedLines = nil
	b.rev++
}

// Write feeds raw UTF-8 / ANSI bytes into the VT emulator.
func (b *Buffer) Write(data []byte) {
	if b == nil || len(data) == 0 || b.emu == nil {
		return
	}
	_, _ = b.emu.Write(data)
	b.cachedLines = nil
	b.rev++
}

// Lines returns the scrollback lines followed by active screen lines up to the
// last non-empty row, capped at maxLines. Callers must treat the returned slice
// as read-only.
func (b *Buffer) Lines() []Line {
	if b.emu == nil {
		return nil
	}
	if b.cachedLines != nil && b.cachedRev == b.rev {
		return b.cachedLines
	}
	sbLines := b.emu.Scrollback().Lines()
	w, h := b.emu.Width(), b.emu.Height()
	screen := make([]Line, h)
	lastNonEmpty := -1
	for y := range h {
		line := rowToLine(w, func(x int) *uv.Cell { return b.emu.CellAt(x, y) })
		screen[y] = line
		if len(line.Spans) > 0 {
			lastNonEmpty = y
		}
	}
	activeCount := lastNonEmpty + 1
	total := len(sbLines) + activeCount
	if total == 0 {
		b.cachedLines = nil
		b.cachedRev = b.rev
		return nil
	}
	out := make([]Line, 0, total)
	for _, row := range sbLines {
		out = append(out, rowToLine(len(row), func(x int) *uv.Cell { return row.At(x) }))
	}
	out = append(out, screen[:activeCount]...)
	if len(out) > b.maxLines {
		out = out[len(out)-b.maxLines:]
	}
	b.cachedLines = out
	b.cachedRev = b.rev
	return out
}

// PlainText joins all buffer lines with newlines for clipboard copy.
func (b *Buffer) PlainText() string {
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

func isBlankCell(c *uv.Cell) bool {
	if c == nil || c.IsZero() || c.Content == "" {
		return true
	}
	return c.Content == " " && c.Style.Fg == nil && c.Style.Bg == nil &&
		c.Style.Attrs == 0 && c.Style.Underline == ansi.UnderlineNone && c.Link.URL == ""
}

func mapColor(c color.Color) (Color, [3]uint8, bool) {
	if c == nil {
		return ColorDefault, [3]uint8{}, false
	}
	switch v := c.(type) {
	case ansi.BasicColor:
		if v < 16 {
			return Color(int(ColorBlack) + int(v)), [3]uint8{}, false
		}
	case ansi.IndexedColor:
		if v < 16 {
			return Color(int(ColorBlack) + int(v)), [3]uint8{}, false
		}
	}
	r, g, b, _ := c.RGBA()
	return ColorDefault, [3]uint8{uint8(r >> 8), uint8(g >> 8), uint8(b >> 8)}, true
}

func styleFromUV(s uv.Style, link uv.Link) spanStyle {
	fgCol, fgRGB, hasFgRGB := mapColor(s.Fg)
	bgCol, bgRGB, hasBgRGB := mapColor(s.Bg)
	return spanStyle{
		color:         fgCol,
		rgb:           fgRGB,
		hasRGB:        hasFgRGB,
		bgColor:       bgCol,
		bgRGB:         bgRGB,
		hasBgRGB:      hasBgRGB,
		bold:          (s.Attrs & uv.AttrBold) != 0,
		faint:         (s.Attrs & uv.AttrFaint) != 0,
		italic:        (s.Attrs & uv.AttrItalic) != 0,
		underline:     s.Underline != ansi.UnderlineNone,
		strikethrough: (s.Attrs & uv.AttrStrikethrough) != 0,
		reverse:       (s.Attrs & uv.AttrReverse) != 0,
		link:          SanitizeLinkURL(link.URL),
	}
}

func rowToLine(width int, at func(x int) *uv.Cell) Line {
	end := width
	for end > 0 && isBlankCell(at(end-1)) {
		end--
	}
	if end == 0 {
		return Line{}
	}
	var (
		spans  []Span
		cur    strings.Builder
		curSty spanStyle
		hasRun bool
	)
	for x := 0; x < end; {
		cell := at(x)
		text := " "
		var (
			sty  spanStyle
			step = 1
		)
		if cell != nil && cell.Content != "" {
			text = cell.Content
			sty = styleFromUV(cell.Style, cell.Link)
			if cell.Width > 1 {
				step = cell.Width
			}
		}
		if hasRun && sty != curSty {
			spans = append(spans, curSty.makeSpan(cur.String()))
			cur.Reset()
		}
		curSty, hasRun = sty, true
		cur.WriteString(text)
		x += step
	}
	if cur.Len() > 0 {
		spans = append(spans, curSty.makeSpan(cur.String()))
	}
	return Line{Spans: spans}
}
