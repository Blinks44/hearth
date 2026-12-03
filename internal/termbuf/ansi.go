package termbuf

import (
	"net/url"
	"strings"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
)

// SanitizeLinkURL returns raw trimmed if it is a safe http/https URL, or "" otherwise.
func SanitizeLinkURL(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	for i := range len(s) {
		if s[i] < 0x20 || s[i] == 0x7f {
			return ""
		}
	}
	u, err := url.Parse(s)
	if err != nil || u.Host == "" {
		return ""
	}
	if !strings.EqualFold(u.Scheme, "http") && !strings.EqualFold(u.Scheme, "https") {
		return ""
	}
	return s
}

// HasStyle reports whether sp carries any non-default ANSI style or hyperlink.
func (sp Span) HasStyle() bool {
	return sp.Color != ColorDefault || sp.HasRGB ||
		sp.BgColor != ColorDefault || sp.HasBgRGB ||
		sp.Bold || sp.Faint || sp.Italic || sp.Underline || sp.Strikethrough || sp.Reverse ||
		sp.Link != ""
}

// ParseANSI strips ANSI escape sequences from raw and returns the plain text
// alongside styled spans when any SGR attributes or OSC 8 hyperlinks were present.
// For unstyled input, spans is nil.
func ParseANSI(raw string) (string, []Span) {
	if !strings.ContainsRune(raw, '\x1b') {
		return raw, nil
	}
	p := ansi.GetParser()
	defer ansi.PutParser(p)

	var (
		plain    strings.Builder
		cur      strings.Builder
		spans    []Span
		pen      uv.Style
		link     uv.Link
		curSty   spanStyle
		hasRun   bool
		anyStyle bool
		state    byte
	)
	plain.Grow(len(raw))

	s := raw
	for len(s) > 0 {
		seq, width, n, newState := ansi.DecodeSequence(s, state, p)
		state = newState
		s = s[n:]

		if width > 0 || seq == "\t" {
			sty := styleFromUV(pen, link)
			if !sty.isDefault() {
				anyStyle = true
			}
			if hasRun && sty != curSty {
				spans = append(spans, curSty.makeSpan(cur.String()))
				cur.Reset()
			}
			curSty, hasRun = sty, true
			cur.WriteString(seq)
			plain.WriteString(seq)
			continue
		}

		switch {
		case ansi.HasCsiPrefix(seq) && p.Command() == 'm':
			uv.ReadStyle(p.Params(), &pen)
		case ansi.HasOscPrefix(seq) && p.Command() == 8:
			uv.ReadLink(p.Data(), &link)
		}
	}

	if cur.Len() > 0 {
		spans = append(spans, curSty.makeSpan(cur.String()))
	}
	if !anyStyle {
		return plain.String(), nil
	}
	return plain.String(), spans
}

// TrimSpansPrefix drops the first byteLen bytes from spans, preserving remaining
// styles. Returns nil if no styled spans remain.
func TrimSpansPrefix(spans []Span, byteLen int) []Span {
	if len(spans) == 0 || byteLen <= 0 {
		return spans
	}
	rem := byteLen
	out := make([]Span, 0, len(spans))
	anyStyle := false
	for _, sp := range spans {
		if rem >= len(sp.Text) {
			rem -= len(sp.Text)
			continue
		}
		if rem > 0 {
			sp.Text = sp.Text[rem:]
			rem = 0
		}
		if sp.Text == "" {
			continue
		}
		if sp.HasStyle() {
			anyStyle = true
		}
		out = append(out, sp)
	}
	if !anyStyle {
		return nil
	}
	return out
}
