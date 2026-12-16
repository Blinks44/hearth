package ui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/containerlog"
	"github.com/Blinks44/hearth/internal/kube"
	"github.com/Blinks44/hearth/internal/termbuf"
	"github.com/Blinks44/hearth/locales"
)

func TestFindURLRanges(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want []string
	}{
		{
			name: "plain_url_with_trailing_punctuation",
			in:   "listening on http://localhost:3000/api?a=1.",
			want: []string{"http://localhost:3000/api?a=1"},
		},
		{
			name: "balanced_parentheses",
			in:   "see (https://en.wikipedia.org/wiki/Go_(programming_language)), ok",
			want: []string{"https://en.wikipedia.org/wiki/Go_(programming_language)"},
		},
		{
			name: "json_quoted_and_multiple",
			in:   `{"docs":"https://example.com/a","health":"http://127.0.0.1:8080/healthz"}`,
			want: []string{"https://example.com/a", "http://127.0.0.1:8080/healthz"},
		},
		{
			name: "reject_unsafe_schemes",
			in:   "javascript:alert(1) file:///etc/passwd ftp://example.com",
			want: nil,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := findURLRanges(tc.in)
			if len(got) != len(tc.want) {
				t.Fatalf("findURLRanges(%q) = %+v, want %v", tc.in, got, tc.want)
			}
			for i, w := range tc.want {
				if got[i].url != w {
					t.Errorf("url[%d] = %q, want %q", i, got[i].url, w)
				}
				if tc.in[got[i].start:got[i].end] != w {
					t.Errorf("slice[%d] = %q, want %q", i, tc.in[got[i].start:got[i].end], w)
				}
			}
		})
	}
}

func TestBuildLogSegmentsHighlightsAndLinks(t *testing.T) {
	ln := containerlog.ParseLine(
		"2026-04-12T10:00:00Z \x1b[31mERROR\x1b[0m upstream \x1b[1mtimeout\x1b[0m at https://api.example.com/timeout",
		containerlog.LevelNone,
	)
	if ln.Level != containerlog.LevelError {
		t.Fatalf("level = %v, want LevelError", ln.Level)
	}
	if strings.Contains(ln.Text, "\x1b") {
		t.Fatalf("ANSI escape leaked into plain text: %q", ln.Text)
	}

	re, err := compileHighlightRegexp("timeout", false)
	if err != nil {
		t.Fatal(err)
	}
	segs, hasLinks := buildLogSegments(ln, logTextFg, re, true)
	if !hasLinks {
		t.Fatalf("expected URL link segment, got %+v", segs)
	}

	var matchedTexts []string
	var linkURL string
	for _, seg := range segs {
		if seg.link != "" {
			linkURL = seg.link
		}
		for _, sp := range seg.spans {
			if s.Resolve(sp.Style).Background() == logSearchActiveBg {
				matchedTexts = append(matchedTexts, sp.Text)
			}
		}
	}
	if linkURL != "https://api.example.com/timeout" {
		t.Fatalf("linkURL = %q, want https://api.example.com/timeout", linkURL)
	}
	if len(matchedTexts) != 2 || matchedTexts[0] != "timeout" || matchedTexts[1] != "timeout" {
		t.Fatalf("highlighted matches = %v, want two active highlights for 'timeout'", matchedTexts)
	}

	// Inactive match row uses softer highlight background.
	segsInactive, _ := buildLogSegments(ln, logTextFg, re, false)
	foundInactive := false
	for _, seg := range segsInactive {
		for _, sp := range seg.spans {
			if s.Resolve(sp.Style).Background() == logSearchMatchBg && sp.Text == "timeout" {
				foundInactive = true
			}
		}
	}
	if !foundInactive {
		t.Fatalf("expected logSearchMatchBg on inactive match row")
	}
}

func TestLogDrawerLinksClearJumpAndHoverCopy(t *testing.T) {
	a, tt, _ := openShop(t)
	var emit func([]kube.LogLine)
	a.StreamLogs = func(_ kube.Logs, onLines func([]kube.LogLine), _ func(error)) func() {
		emit = onLines
		return func() {}
	}

	tt.Frame()
	if err := tt.Click("checkout-api-7d9f8c5b-x2k4p"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if err := tt.Click(locales.KubeLogsOpen()); err != nil {
		t.Fatalf("open logs: %v", err)
	}
	tt.Advance(time.Second)
	if emit == nil {
		t.Fatal("StreamLogs was not called")
	}

	// Emit ANSI-colored lines with a clickable URL and enough rows to overflow.
	lines := make([]kube.LogLine, 0, 50)
	lines = append(lines, containerlog.ParseLine(
		"2026-04-12T10:00:00Z \x1b[31mERROR\x1b[0m ready at https://app.example.test/status",
		containerlog.LevelNone,
	))
	for i := 1; i < 45; i++ {
		lines = append(lines, containerlog.ParseLine(
			fmt.Sprintf("2026-04-12T10:00:%02dZ INFO worker tick %d", i%60, i),
			containerlog.LevelNone,
		))
	}
	lines = append(lines, containerlog.ParseLine(
		"2026-04-12T10:00:59Z INFO inspect http://localhost:5173/dashboard now",
		containerlog.LevelNone,
	))
	emit(lines)
	tt.Frame()
	tt.Frame()

	// Last line with URL should be visible at bottom and clickable.
	if err := tt.Click("http://localhost:5173/dashboard"); err != nil {
		t.Fatalf("click log URL: %v", err)
	}
	tt.Frame()
	urls := tt.OpenedURLs()
	if len(urls) != 1 || urls[0] != "http://localhost:5173/dashboard" {
		t.Fatalf("OpenedURLs = %v, want [http://localhost:5173/dashboard]", urls)
	}

	// Hover the last row to reveal its single-line Copy button and copy that line.
	rowRect, ok := tt.Find("http://localhost:5173/dashboard")
	if !ok {
		t.Fatal("expected last log line visible")
	}
	tt.MoveTo(ui.Point{X: rowRect.X + 10, Y: rowRect.Y + rowRect.H/2})
	tt.Frame()
	if err := tt.Click(locales.KubeLogsCopyLine()); err != nil {
		t.Fatalf("click hover copy line button: %v", err)
	}
	tt.Frame()
	if got := tt.Clipboard(); !strings.Contains(got, "http://localhost:5173/dashboard") || strings.Contains(got, "worker tick 10") {
		t.Fatalf("single-line clipboard = %q, want only hovered line", got)
	}

	// Scroll upward away from bottom: floating Jump to bottom overlays viewport without shifting header icons.
	clearBefore, ok := tt.Find(locales.KubeLogsClear())
	if !ok {
		t.Fatal("expected Clear button in log header")
	}
	for range 8 {
		tt.Scroll(ui.Point{X: rowRect.X + 40, Y: rowRect.Y - 40}, 0, -240)
		tt.Frame()
	}
	if a.cluster.logs.list.AtEnd() {
		t.Fatal("expected log list to be scrolled away from bottom")
	}
	clearAfter, ok := tt.Find(locales.KubeLogsClear())
	if !ok || clearAfter.X != clearBefore.X {
		t.Fatalf("log header shifted when Jump to bottom appeared: before=%+v after=%+v", clearBefore, clearAfter)
	}
	jumpRect, ok := tt.Find(locales.KubeLogsJumpBottom())
	if !ok {
		t.Fatal("expected floating Jump to bottom button")
	}
	if jumpRect.Y <= clearAfter.Y+clearAfter.H {
		t.Fatalf("expected Jump to bottom floating inside log viewport below header: jump=%+v header=%+v", jumpRect, clearAfter)
	}
	if err := tt.Click(locales.KubeLogsJumpBottom()); err != nil {
		t.Fatalf("click jump to bottom: %v", err)
	}
	tt.Frame()
	tt.Frame()
	if !a.cluster.logs.list.AtEnd() {
		t.Fatal("expected Jump to bottom to return list to end")
	}

	// Clear empties the visible buffer without stopping the stream, and new lines still append.
	if err := tt.Click(locales.KubeLogsClear()); err != nil {
		t.Fatalf("click clear logs: %v", err)
	}
	tt.Frame()
	if len(a.cluster.logs.lines) != 0 {
		t.Fatalf("expected 0 lines after clear, got %d", len(a.cluster.logs.lines))
	}
	emit([]kube.LogLine{containerlog.ParseLine("2026-04-12T10:01:05Z WARN after clear still streaming", containerlog.LevelNone)})
	tt.Frame()
	hasTexts(t, tt, "after clear still streaming")
}

func TestTermLineSpansExRichStylesAndOverlays(t *testing.T) {
	fg := s.Hex("#F3EFEA")
	bg := s.Hex("#1C1A18")
	line := termbuf.Line{
		Spans: []termbuf.Span{
			{
				Text:          "rev ",
				Color:         termbuf.ColorGreen,
				BgColor:       termbuf.ColorBlue,
				Reverse:       true,
				Faint:         true,
				Italic:        true,
				Underline:     true,
				Strikethrough: true,
			},
			{
				Text: "docs",
				Link: "https://example.com/docs",
			},
			{
				Text: " hit sel",
			},
		},
	}

	spans := termLineSpansEx(line, fg, bg, termLineOverlay{
		showCursor: true,
		curCol:     9,
		focused:    true,
		hasSel:     true,
		selStart:   13,
		selEnd:     16,
		hits:       []termSearchHit{{line: 0, startCol: 9, endCol: 12}},
		activeHit:  termSearchHit{line: 0, startCol: 9, endCol: 12},
		lineIdx:    0,
		hoverLink:  termLinkSpan{startCol: 4, endCol: 8, url: "https://example.com/docs"},
	})

	var sawReverse, sawHoverLink, sawActiveHit, sawSelection, sawCursor bool
	for _, sp := range spans {
		r := s.Resolve(sp.Style)
		switch sp.Text {
		case "rev ":
			if r.Italic() && r.Underline() && r.Strikethrough() && r.Background() == s.Hex("#4ADE80") {
				sawReverse = true
			}
		case "docs":
			if r.Underline() && r.TextColor() == logLinkColor {
				sawHoverLink = true
			}
		case "h":
			// Cursor sits on column 9 ('h' of "hit") and overrides search highlight.
			if r.Background() == Accent && r.TextColor() == bg {
				sawCursor = true
			}
		case "it":
			if r.Background() == termSearchActiveBg {
				sawActiveHit = true
			}
		case "sel":
			if r.Background() == termSelectionBg {
				sawSelection = true
			}
		}
	}
	if !sawReverse || !sawHoverLink || !sawCursor || !sawActiveHit || !sawSelection {
		t.Fatalf("missing expected span overlays: rev=%v link=%v cursor=%v hit=%v sel=%v spans=%+v",
			sawReverse, sawHoverLink, sawCursor, sawActiveHit, sawSelection, spans)
	}
}

func TestTerminalLinksSelectionSearchAndJumpBottom(t *testing.T) {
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
		t.Fatalf("open terminal: %v", err)
	}
	tt.Advance(time.Second)

	emit([]byte(
		"open https://example.com/app now\r\n" +
			"osc \x1b]8;;https://docs.example.com/guide\x1b\\Guide\x1b]8;;\x1b\\ ok\r\n" +
			"alpha beta gamma\r\n" +
			"alpha delta\r\n",
	))
	tt.Frame()

	vpLabel := locales.KubeTermOpen() + ": " + a.cluster.term.tabs[0].title
	vp, ok := tt.Find(vpLabel)
	if !ok {
		t.Fatalf("terminal viewport %q not found", vpLabel)
	}

	cellPoint := func(row, col int) (float32, float32) {
		x := vp.X + 12 + (float32(col)+0.5)*termCharWidth
		y := vp.Y + 8 + (float32(row)+0.5)*termLineHeight
		return x, y
	}

	// Plain click on URL does NOT open it.
	urlX, urlY := cellPoint(0, 10)
	tt.ClickAt(ui.Point{X: urlX, Y: urlY})
	tt.Frame()
	if len(tt.OpenedURLs()) != 0 {
		t.Fatalf("plain click should not open terminal URL, got %v", tt.OpenedURLs())
	}

	// Hover over link + hold Cmd shows pointer cursor, and Cmd+Click opens plain URL and OSC 8 link.
	tt.MoveTo(ui.Point{X: urlX + 2, Y: urlY})
	tt.HoldModifiers(ui.Cmd)
	tt.Frame()
	if tt.Cursor() != s.CursorPointer {
		t.Fatalf("expected pointer cursor on Cmd+hover over link, got %v", tt.Cursor())
	}
	tt.Press(ui.Point{X: urlX, Y: urlY}, ui.Cmd)
	tt.Release(ui.Point{X: urlX, Y: urlY})
	tt.Frame()

	oscX, oscY := cellPoint(1, 5)
	tt.Press(ui.Point{X: oscX, Y: oscY}, ui.Cmd)
	tt.Release(ui.Point{X: oscX, Y: oscY})
	tt.Frame()
	tt.HoldModifiers(0)
	urls := tt.OpenedURLs()
	if len(urls) != 2 || urls[0] != "https://example.com/app" || urls[1] != "https://docs.example.com/guide" {
		t.Fatalf("OpenedURLs = %v, want both plain and OSC 8 URLs", urls)
	}

	// Mouse drag selection copies ONLY the selected substring via Copy button.
	startX, startY := cellPoint(2, 6) // "beta" in "alpha beta gamma"
	endX, endY := cellPoint(2, 10)
	tt.Press(ui.Point{X: startX, Y: startY}, 0)
	tt.MoveTo(ui.Point{X: endX, Y: endY})
	tt.Release(ui.Point{X: endX, Y: endY})
	tt.Frame()
	if !a.cluster.term.tabs[0].hasSelection() {
		t.Fatal("expected active selection after drag")
	}
	if err := tt.Click(locales.KubeTermCopyOutput()); err != nil {
		t.Fatalf("click copy output: %v", err)
	}
	tt.Frame()
	if got := tt.Clipboard(); got != "beta" {
		t.Fatalf("clipboard after selection copy = %q, want %q", got, "beta")
	}

	// Clear selection by clicking once, then Copy falls back to full terminal output.
	tt.ClickAt(ui.Point{X: startX, Y: startY})
	tt.Frame()
	if err := tt.Click(locales.KubeTermCopyOutput()); err != nil {
		t.Fatalf("click copy full output: %v", err)
	}
	tt.Frame()
	if got := tt.Clipboard(); !strings.Contains(got, "alpha beta gamma") || !strings.Contains(got, "alpha delta") {
		t.Fatalf("clipboard without selection = %q, want full buffer", got)
	}

	// Terminal search bar: open via toggle, type query, verify match counter, step, and Escape closes.
	if err := tt.Click(locales.KubeTermFindToggle()); err != nil {
		t.Fatalf("click search toggle: %v", err)
	}
	tt.Frame()
	tt.Frame()
	tt.Type("alpha")
	tt.Frame()
	hasTexts(t, tt, locales.KubeLogsMatches(1, 2))
	if err := tt.Click(locales.KubeLogsNextMatch()); err != nil {
		t.Fatalf("click next match: %v", err)
	}
	tt.Frame()
	hasTexts(t, tt, locales.KubeLogsMatches(2, 2))

	// Narrow window (1000x680) smoke check with terminal search bar open.
	tt.Resize(1000, 680)
	tt.Frame()
	hasTexts(t, tt, locales.KubeLogsMatches(2, 2))
	tt.Resize(1280, 820)
	tt.Frame()

	// Escape closes terminal search bar and returns focus to viewport.
	a.cluster.term.tabs[0].wantSearchFocus = true
	a.NotifyDrawers()
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	tt.Frame()
	if a.cluster.term.tabs[0].searchOpen {
		t.Fatal("Escape did not close terminal search bar")
	}
	if !tt.Focused(vpLabel) {
		t.Fatalf("expected terminal viewport %q refocused after closing search", vpLabel)
	}

	// Emit long output, scroll up in terminal history, and click floating Jump to bottom.
	ctrlCBefore, ok := tt.Find("^C")
	if !ok {
		t.Fatal("expected ^C button in terminal toolbar")
	}
	var bulk strings.Builder
	for i := range 60 {
		fmt.Fprintf(&bulk, "history line %02d\r\n", i)
	}
	emit([]byte(bulk.String()))
	tt.Frame()
	tt.Frame()
	for range 6 {
		tt.Scroll(ui.Point{X: vp.X + 60, Y: vp.Y + 60}, 0, -240)
		tt.Frame()
	}
	if a.cluster.term.tabs[0].followEnd {
		t.Fatal("expected followEnd=false after scrolling up in terminal")
	}
	ctrlCAfter, ok := tt.Find("^C")
	if !ok || ctrlCAfter.X != ctrlCBefore.X {
		t.Fatalf("terminal toolbar shifted when Jump to bottom appeared: before=%+v after=%+v", ctrlCBefore, ctrlCAfter)
	}
	termJump, ok := tt.Find(locales.KubeLogsJumpBottom())
	if !ok {
		t.Fatal("expected floating Jump to bottom button in terminal")
	}
	if termJump.Y < vp.Y || termJump.Y+termJump.H > vp.Y+vp.H {
		t.Fatalf("expected Jump to bottom inside terminal viewport: jump=%+v vp=%+v", termJump, vp)
	}
	if err := tt.Click(locales.KubeLogsJumpBottom()); err != nil {
		t.Fatalf("click terminal jump to bottom: %v", err)
	}
	tt.Frame()
	if !a.cluster.term.tabs[0].followEnd {
		t.Fatal("expected followEnd=true after clicking Jump to bottom")
	}
}
