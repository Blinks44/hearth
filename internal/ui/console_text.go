package ui

import (
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/kube"
	"github.com/Blinks44/hearth/internal/termbuf"
)

var (
	consoleURLRe       = regexp.MustCompile(`https?://[^\s<>"'` + "`" + `\x00-\x1f]+`)
	logLinkColor       = s.Hex("#7DD3FC")
	logSearchMatchBg   = s.Hex("#FBBF24").Alpha(0.28)
	logSearchActiveBg  = Accent.Alpha(0.48)
	termSearchMatchBg  = s.Hex("#FBBF24").Alpha(0.30)
	termSearchActiveBg = Accent.Alpha(0.52)
	termSelectionBg    = s.Hex("#60A5FA").Alpha(0.32)
)

type urlRange struct {
	start int
	end   int
	url   string
}

// findURLRanges locates safe http/https URL byte ranges inside text, trimming
// trailing sentence punctuation and unmatched closing brackets.
func findURLRanges(text string) []urlRange {
	if !strings.Contains(text, "://") {
		return nil
	}
	locs := consoleURLRe.FindAllStringIndex(text, -1)
	if len(locs) == 0 {
		return nil
	}
	out := make([]urlRange, 0, len(locs))
	for _, loc := range locs {
		start, end := loc[0], loc[1]
		for end > start {
			last := text[end-1]
			switch last {
			case '.', ',', ';', ':', '!', '?', '\'', '"':
				end--
				continue
			case ')':
				if strings.Count(text[start:end], ")") > strings.Count(text[start:end], "(") {
					end--
					continue
				}
			case ']':
				if strings.Count(text[start:end], "]") > strings.Count(text[start:end], "[") {
					end--
					continue
				}
			case '}':
				if strings.Count(text[start:end], "}") > strings.Count(text[start:end], "{") {
					end--
					continue
				}
			}
			break
		}
		if clean := termbuf.SanitizeLinkURL(text[start:end]); clean != "" {
			out = append(out, urlRange{start: start, end: end, url: clean})
		}
	}
	return out
}

// compileHighlightRegexp compiles a case-insensitive regexp for inline search
// highlighting. For plain (non-regex) queries, metacharacters are quoted so
// byte offsets always match the original UTF-8 text safely.
func compileHighlightRegexp(query string, regexMode bool) (*regexp.Regexp, error) {
	q := strings.TrimSpace(query)
	if q == "" {
		return nil, nil
	}
	if regexMode {
		return regexp.Compile("(?i)" + q)
	}
	return regexp.Compile("(?i)" + regexp.QuoteMeta(q))
}

func findHighlightByteRanges(text string, re *regexp.Regexp) [][2]int {
	if re == nil || text == "" {
		return nil
	}
	locs := re.FindAllStringIndex(text, -1)
	if len(locs) == 0 {
		return nil
	}
	out := make([][2]int, 0, len(locs))
	for _, loc := range locs {
		if loc[1] > loc[0] {
			out = append(out, [2]int{loc[0], loc[1]})
		}
	}
	return out
}

func findHighlightRuneRanges(text string, re *regexp.Regexp) [][2]int {
	byteRanges := findHighlightByteRanges(text, re)
	if len(byteRanges) == 0 {
		return nil
	}
	out := make([][2]int, 0, len(byteRanges))
	runeIdx := 0
	byteIdx := 0
	for _, br := range byteRanges {
		for byteIdx < br[0] {
			_, sz := utf8.DecodeRuneInString(text[byteIdx:])
			byteIdx += sz
			runeIdx++
		}
		rStart := runeIdx
		for byteIdx < br[1] {
			_, sz := utf8.DecodeRuneInString(text[byteIdx:])
			byteIdx += sz
			runeIdx++
		}
		out = append(out, [2]int{rStart, runeIdx})
	}
	return out
}

func termBasicColorValue(c termbuf.Color, rgb [3]uint8, hasRGB bool, fallback s.Color) s.Color {
	if hasRGB {
		return s.RGB(rgb[0], rgb[1], rgb[2])
	}
	switch c {
	case termbuf.ColorBlack:
		return s.Hex("#6B645C")
	case termbuf.ColorRed:
		return s.Hex("#F87171")
	case termbuf.ColorGreen:
		return s.Hex("#4ADE80")
	case termbuf.ColorYellow:
		return s.Hex("#FBBF24")
	case termbuf.ColorBlue:
		return s.Hex("#60A5FA")
	case termbuf.ColorMagenta:
		return s.Hex("#C084FC")
	case termbuf.ColorCyan:
		return s.Hex("#22D3EE")
	case termbuf.ColorWhite:
		return s.Hex("#E7E2DC")
	case termbuf.ColorBrightBlack:
		return s.Hex("#8E867D")
	case termbuf.ColorBrightRed:
		return s.Hex("#FCA5A5")
	case termbuf.ColorBrightGreen:
		return s.Hex("#86EFAC")
	case termbuf.ColorBrightYellow:
		return s.Hex("#FDE68A")
	case termbuf.ColorBrightBlue:
		return s.Hex("#93C5FD")
	case termbuf.ColorBrightMagenta:
		return s.Hex("#D8B4FE")
	case termbuf.ColorBrightCyan:
		return s.Hex("#67E8F9")
	case termbuf.ColorBrightWhite:
		return s.Hex("#FFFFFF")
	default:
		return fallback
	}
}

func termSpanStyle(sp termbuf.Span, defaultFg, defaultBg s.Color) (s.Color, s.Attr) {
	fg := termBasicColorValue(sp.Color, sp.RGB, sp.HasRGB, defaultFg)
	bg := termBasicColorValue(sp.BgColor, sp.BgRGB, sp.HasBgRGB, s.Transparent)
	if sp.Reverse {
		revFg := bg
		if revFg == s.Transparent {
			revFg = defaultBg
		}
		revBg := fg
		fg, bg = revFg, revBg
	}
	if sp.Faint {
		fg = fg.Alpha(0.62)
	}
	w := s.Weight(400)
	if sp.Bold {
		w = 600
	}
	attrs := []s.Attr{s.TextColor(fg), s.FontWeight(w)}
	if bg != s.Transparent {
		attrs = append(attrs, s.Background(bg))
	}
	if sp.Italic {
		attrs = append(attrs, s.Italic(true))
	}
	if sp.Underline {
		attrs = append(attrs, s.Underline(true))
	}
	if sp.Strikethrough {
		attrs = append(attrs, s.Strikethrough(true))
	}
	return fg, s.Of(attrs...)
}

func termSpanToUI(sp termbuf.Span, defaultFg, defaultBg s.Color) ui.Span {
	_, st := termSpanStyle(sp, defaultFg, defaultBg)
	return ui.Span{Text: sp.Text, Style: st}
}

type styledChunk struct {
	span ui.Span
	link string
	fg   s.Color
}

type logSegment struct {
	spans []ui.Span
	link  string
	color s.Color
}

func buildLogSegments(ln kube.LogLine, msgColor s.Color, matchRe *regexp.Regexp, activeRow bool) ([]logSegment, bool) {
	baseSpans := ln.Spans
	if len(baseSpans) == 0 {
		baseSpans = []termbuf.Span{{Text: ln.Text}}
	}

	// Build flat text offsets for baseSpans so URL and search overlays line up cleanly.
	var textBuf strings.Builder
	textBuf.Grow(len(ln.Text))
	for _, sp := range baseSpans {
		textBuf.WriteString(sp.Text)
	}
	fullText := textBuf.String()

	urls := findURLRanges(fullText)
	highlights := findHighlightByteRanges(fullText, matchRe)
	matchBg := logSearchMatchBg
	if activeRow {
		matchBg = logSearchActiveBg
	}

	// Collect all boundary cut points in byte coordinates.
	cuts := make([]int, 0, len(baseSpans)*2+len(urls)*2+len(highlights)*2+2)
	cuts = append(cuts, 0, len(fullText))
	pos := 0
	for _, sp := range baseSpans {
		pos += len(sp.Text)
		cuts = append(cuts, pos)
	}
	for _, u := range urls {
		cuts = append(cuts, u.start, u.end)
	}
	for _, h := range highlights {
		cuts = append(cuts, h[0], h[1])
	}
	cuts = uniqueSortedInts(cuts, len(fullText))

	// Walk intervals between cuts and assemble styled chunks.
	chunks := make([]styledChunk, 0, len(cuts))
	spanIdx := 0
	spanStart := 0
	urlIdx := 0
	hlIdx := 0
	hasLinks := false

	for i := 0; i+1 < len(cuts); i++ {
		a, b := cuts[i], cuts[i+1]
		if b <= a {
			continue
		}
		for spanIdx < len(baseSpans) && spanStart+len(baseSpans[spanIdx].Text) <= a {
			spanStart += len(baseSpans[spanIdx].Text)
			spanIdx++
		}
		if spanIdx >= len(baseSpans) {
			break
		}
		sp := baseSpans[spanIdx]
		sub := fullText[a:b]

		for urlIdx < len(urls) && urls[urlIdx].end <= a {
			urlIdx++
		}
		link := sp.Link
		if link == "" && urlIdx < len(urls) && urls[urlIdx].start <= a && urls[urlIdx].end >= b {
			link = urls[urlIdx].url
		}

		for hlIdx < len(highlights) && highlights[hlIdx][1] <= a {
			hlIdx++
		}
		matched := hlIdx < len(highlights) && highlights[hlIdx][0] <= a && highlights[hlIdx][1] >= b

		subSpan := sp
		subSpan.Text = sub
		defaultFg := msgColor
		if link != "" {
			hasLinks = true
			if sp.Color == termbuf.ColorDefault && !sp.HasRGB && !sp.Reverse {
				defaultFg = logLinkColor
			}
		}
		fg, st := termSpanStyle(subSpan, defaultFg, logSurfaceBg)
		if matched {
			st = s.Of(st, s.Background(matchBg), s.Radius(2))
		}
		chunks = append(chunks, styledChunk{span: ui.Span{Text: sub, Style: st}, link: link, fg: fg})
	}

	// Merge adjacent chunks sharing the same link into logSegments.
	segs := make([]logSegment, 0, len(chunks))
	for _, ch := range chunks {
		if len(segs) > 0 && segs[len(segs)-1].link == ch.link {
			segs[len(segs)-1].spans = append(segs[len(segs)-1].spans, ch.span)
			continue
		}
		segs = append(segs, logSegment{spans: []ui.Span{ch.span}, link: ch.link, color: ch.fg})
	}
	return segs, hasLinks
}

func uniqueSortedInts(vals []int, maxVal int) []int {
	out := vals[:0]
	for _, v := range vals {
		if v >= 0 && v <= maxVal {
			out = append(out, v)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func renderLogLineText(ln kube.LogLine, msgColor s.Color, matchRe *regexp.Regexp, activeRow, wrap bool) {
	wrapAttr := s.SingleLine(true)
	if wrap {
		wrapAttr = s.Wrap(true)
	}
	lineStyle := s.Of(
		s.Font(FontMono),
		s.FontSize(11.5),
		s.TextColor(msgColor),
		s.Grow(1),
		s.MinWidth(0),
		s.SelectionColor(Accent.Alpha(0.35)),
		wrapAttr,
	)

	// Fast path: plain line without pod prefix, ANSI styles, search query, or URLs.
	if ln.Pod == "" && len(ln.Spans) == 0 && matchRe == nil && !strings.Contains(ln.Text, "://") {
		ui.Text(ln.Text).Style(lineStyle).Selectable()
		return
	}

	segs, hasLinks := buildLogSegments(ln, msgColor, matchRe, activeRow)
	if !hasLinks {
		spans := make([]ui.Span, 0, len(segs)+1)
		if ln.Pod != "" {
			spans = append(spans, ui.Span{Text: "[" + ln.Pod + "] ", Style: s.Of(s.TextColor(logPrefixColor(ln.Pod)), s.FontWeight(600))})
		}
		for _, seg := range segs {
			spans = append(spans, seg.spans...)
		}
		ui.Spans(spans).Style(lineStyle).Selectable()
		return
	}

	c := ui.Current()
	ui.RichText(func() {
		if ln.Pod != "" {
			ui.Text("["+ln.Pod+"] ").Style(s.TextColor(logPrefixColor(ln.Pod)), s.FontWeight(600))
		}
		for _, seg := range segs {
			if seg.link == "" {
				ui.Spans(seg.spans)
				continue
			}
			linkColor := seg.color
			if !linkColor.IsSet() {
				linkColor = logLinkColor
			}
			var link ui.Element
			if len(seg.spans) == 1 {
				link = ui.Link(seg.spans[0].Text, seg.link).Style(seg.spans[0].Style, s.TextColor(linkColor))
			} else {
				u := seg.link
				link = ui.Spans(seg.spans).Style(
					s.TextColor(linkColor),
					s.Hover(s.Underline(true)),
					s.Cursor(s.CursorPointer),
				).Focusable().Role(ui.RoleLink).OnClick(func() {
					c.OpenURL(u)
				})
			}
			if logSegmentText(seg.spans) != seg.link {
				consoleTooltip(link, seg.link)
			}
		}
	}).Style(lineStyle).Selectable()
}

func logSegmentText(spans []ui.Span) string {
	if len(spans) == 1 {
		return spans[0].Text
	}
	var b strings.Builder
	for _, sp := range spans {
		b.WriteString(sp.Text)
	}
	return b.String()
}

type termLinkSpan struct {
	startCol int
	endCol   int
	url      string
}

// termLineLinks collects all hyperlink rune-column ranges on a terminal line,
// combining OSC 8 hyperlinks with auto-detected http(s):// URLs.
func termLineLinks(line termbuf.Line) []termLinkSpan {
	var out []termLinkSpan
	col := 0
	for _, sp := range line.Spans {
		n := utf8.RuneCountInString(sp.Text)
		if sp.Link != "" {
			if len(out) > 0 && out[len(out)-1].url == sp.Link && out[len(out)-1].endCol == col {
				out[len(out)-1].endCol = col + n
			} else {
				out = append(out, termLinkSpan{startCol: col, endCol: col + n, url: sp.Link})
			}
		}
		col += n
	}
	plain := line.Plain()
	if !strings.Contains(plain, "://") {
		return out
	}
	urls := findURLRanges(plain)
	if len(urls) == 0 {
		return out
	}
	runeIdx := 0
	byteIdx := 0
	for _, u := range urls {
		for byteIdx < u.start {
			_, sz := utf8.DecodeRuneInString(plain[byteIdx:])
			byteIdx += sz
			runeIdx++
		}
		rStart := runeIdx
		for byteIdx < u.end {
			_, sz := utf8.DecodeRuneInString(plain[byteIdx:])
			byteIdx += sz
			runeIdx++
		}
		rEnd := runeIdx
		overlaps := false
		for _, existing := range out {
			if rStart < existing.endCol && rEnd > existing.startCol {
				overlaps = true
				break
			}
		}
		if !overlaps {
			out = append(out, termLinkSpan{startCol: rStart, endCol: rEnd, url: u.url})
		}
	}
	return out
}

func termLinkAt(line termbuf.Line, col int) (termLinkSpan, bool) {
	if col < 0 {
		return termLinkSpan{}, false
	}
	for _, l := range termLineLinks(line) {
		if col >= l.startCol && col < l.endCol {
			return l, true
		}
	}
	return termLinkSpan{}, false
}
