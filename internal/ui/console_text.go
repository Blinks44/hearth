package ui

import (
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/kube"
	"github.com/Blinks44/hearth/internal/termbuf"
)

var (
	consoleURLRe       = regexp.MustCompile(`https?://[^\s<>"'` + "`" + `\x00-\x1f]+`)
	logLinkColor       = ui.Hex("#7DD3FC")
	logSearchMatchBg   = ui.Hex("#FBBF24").Alpha(0.28)
	logSearchActiveBg  = Accent.Alpha(0.48)
	termSearchMatchBg  = ui.Hex("#FBBF24").Alpha(0.30)
	termSearchActiveBg = Accent.Alpha(0.52)
	termSelectionBg    = ui.Hex("#60A5FA").Alpha(0.32)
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

func termBasicColorValue(c termbuf.Color, rgb [3]uint8, hasRGB bool, fallback ui.Color) ui.Color {
	if hasRGB {
		return ui.RGB(rgb[0], rgb[1], rgb[2])
	}
	switch c {
	case termbuf.ColorBlack:
		return ui.Hex("#6B645C")
	case termbuf.ColorRed:
		return ui.Hex("#F87171")
	case termbuf.ColorGreen:
		return ui.Hex("#4ADE80")
	case termbuf.ColorYellow:
		return ui.Hex("#FBBF24")
	case termbuf.ColorBlue:
		return ui.Hex("#60A5FA")
	case termbuf.ColorMagenta:
		return ui.Hex("#C084FC")
	case termbuf.ColorCyan:
		return ui.Hex("#22D3EE")
	case termbuf.ColorWhite:
		return ui.Hex("#E7E2DC")
	case termbuf.ColorBrightBlack:
		return ui.Hex("#8E867D")
	case termbuf.ColorBrightRed:
		return ui.Hex("#FCA5A5")
	case termbuf.ColorBrightGreen:
		return ui.Hex("#86EFAC")
	case termbuf.ColorBrightYellow:
		return ui.Hex("#FDE68A")
	case termbuf.ColorBrightBlue:
		return ui.Hex("#93C5FD")
	case termbuf.ColorBrightMagenta:
		return ui.Hex("#D8B4FE")
	case termbuf.ColorBrightCyan:
		return ui.Hex("#67E8F9")
	case termbuf.ColorBrightWhite:
		return ui.Hex("#FFFFFF")
	default:
		return fallback
	}
}

func termSpanToUI(sp termbuf.Span, defaultFg, defaultBg ui.Color) ui.Span {
	fg := termBasicColorValue(sp.Color, sp.RGB, sp.HasRGB, defaultFg)
	bg := termBasicColorValue(sp.BgColor, sp.BgRGB, sp.HasBgRGB, ui.Transparent)
	if sp.Reverse {
		revFg := bg
		if revFg == ui.Transparent {
			revFg = defaultBg
		}
		revBg := fg
		fg, bg = revFg, revBg
	}
	if sp.Faint {
		fg = fg.Alpha(0.62)
	}
	w := 400
	if sp.Bold {
		w = 600
	}
	return ui.Span{
		Text:          sp.Text,
		Color:         fg,
		Background:    bg,
		Weight:        w,
		Italic:        sp.Italic,
		Underline:     sp.Underline,
		Strikethrough: sp.Strikethrough,
	}
}

type styledChunk struct {
	span ui.Span
	link string
}

type logSegment struct {
	spans []ui.Span
	link  string
}

func buildLogSegments(ln kube.LogLine, msgColor ui.Color, matchRe *regexp.Regexp, activeRow bool) ([]logSegment, bool) {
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
		uiSp := termSpanToUI(subSpan, msgColor, logSurfaceBg)
		if link != "" {
			hasLinks = true
			if sp.Color == termbuf.ColorDefault && !sp.HasRGB && !sp.Reverse {
				uiSp.Color = logLinkColor
			}
		}
		if matched {
			uiSp.Background = matchBg
			uiSp.Radius = 2
		}
		chunks = append(chunks, styledChunk{span: uiSp, link: link})
	}

	// Merge adjacent chunks sharing the same link into logSegments.
	segs := make([]logSegment, 0, len(chunks))
	for _, ch := range chunks {
		if len(segs) > 0 && segs[len(segs)-1].link == ch.link {
			segs[len(segs)-1].spans = append(segs[len(segs)-1].spans, ch.span)
			continue
		}
		segs = append(segs, logSegment{spans: []ui.Span{ch.span}, link: ch.link})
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

func renderLogLineText(c *ui.Context, ln kube.LogLine, msgColor ui.Color, matchRe *regexp.Regexp, activeRow, wrap bool) {
	// Fast path: plain line without pod prefix, ANSI styles, search query, or URLs.
	if ln.Pod == "" && len(ln.Spans) == 0 && matchRe == nil && !strings.Contains(ln.Text, "://") {
		text := ui.Text(c, ln.Text).Font(FontMono).FontSize(11.5).TextColor(msgColor).
			Grow(1).MinWidth(0).Selectable().SelectionColor(Accent.Alpha(0.35))
		if wrap {
			text.Wrap()
		} else {
			text.SingleLine()
		}
		return
	}

	segs, hasLinks := buildLogSegments(ln, msgColor, matchRe, activeRow)
	if !hasLinks {
		spans := make([]ui.Span, 0, len(segs)+1)
		if ln.Pod != "" {
			spans = append(spans, ui.Span{Text: "[" + ln.Pod + "] ", Color: logPrefixColor(ln.Pod), Weight: 600})
		}
		for _, seg := range segs {
			spans = append(spans, seg.spans...)
		}
		text := ui.RichText(c, spans...).Font(FontMono).FontSize(11.5).TextColor(msgColor).
			Grow(1).MinWidth(0).Selectable().SelectionColor(Accent.Alpha(0.35))
		if wrap {
			text.Wrap()
		} else {
			text.SingleLine()
		}
		return
	}

	rt := ui.RichText(c).Font(FontMono).FontSize(11.5).TextColor(msgColor).
		Grow(1).MinWidth(0).Selectable().SelectionColor(Accent.Alpha(0.35))
	if wrap {
		rt.Wrap()
	} else {
		rt.SingleLine()
	}
	rt.Children(func() {
		if ln.Pod != "" {
			ui.RichText(c, ui.Span{Text: "[" + ln.Pod + "] ", Color: logPrefixColor(ln.Pod), Weight: 600})
		}
		for _, seg := range segs {
			if seg.link == "" {
				ui.RichText(c, seg.spans...)
				continue
			}
			linkColor := logLinkColor
			if len(seg.spans) > 0 && seg.spans[0].Color != (ui.Color{}) {
				linkColor = seg.spans[0].Color
			}
			link := ui.Link(c, "", seg.link).TextColor(linkColor)
			if logSegmentText(seg.spans) != seg.link {
				consoleTooltip(c, link, seg.link)
			}
			link.Children(func() {
				ui.RichText(c, seg.spans...)
			})
		}
	})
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
