package ui

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/locales"
)

const (
	commandWrapThreshold   = 70
	commandGroupLineTarget = 48
)

type cmdTokenKind uint8

const (
	tokProgram cmdTokenKind = iota
	tokSubcmd
	tokFlag
	tokArg
	tokOp
)

type cmdToken struct {
	text string
	kind cmdTokenKind
}

// shortenHomeInArg replaces home prefixes with ~ for visual display inside
// paths, unix:///file:// endpoints, and --flag=/path assignments.
// Clipboard copy always uses the exact unshortened ops.Command(argv).
func shortenHomeInArg(arg, home string) string {
	if home == "" || arg == "" {
		return arg
	}
	if s := tilde(arg, home); s != arg {
		return s
	}
	for _, scheme := range []string{"unix://", "file://"} {
		if rest, ok := strings.CutPrefix(arg, scheme); ok {
			if s := tilde(rest, home); s != rest {
				return scheme + s
			}
		}
	}
	if k, v, ok := strings.Cut(arg, "="); ok && v != "" {
		if s := shortenHomeInArg(v, home); s != v {
			return k + "=" + s
		}
	}
	return arg
}

// displayCommandText returns a compact single-line command string with $HOME
// shortened to ~ for captions, step summaries, and log headers.
func displayCommandText(argv []string, home string) string {
	if len(argv) == 0 {
		return ""
	}
	parts := make([]string, len(argv))
	for i, a := range argv {
		parts[i] = quoteDisplayArg(a, home)
	}
	return strings.Join(parts, " ")
}

func displayArgNeedsQuotes(s string) bool {
	if s == "" {
		return true
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') {
			continue
		}
		switch c {
		case '-', '_', '.', '/', ':', '=', '@', '+', ',', '~':
			continue
		}
		return true
	}
	return false
}

func quoteDisplayArg(raw, home string) string {
	if isShellOp(raw) {
		return raw
	}
	short := shortenHomeInArg(raw, home)
	if !displayArgNeedsQuotes(short) {
		return short
	}
	return ops.Command([]string{short})
}

func isShellOp(arg string) bool {
	return arg == "&&" || arg == "|"
}

func isFlagArg(arg string) bool {
	return len(arg) > 1 && arg[0] == '-' && arg != "--"
}

func isStandaloneFlag(flag string) bool {
	switch flag {
	case "-d", "-v", "-q", "-y", "-g", "-s", "-sf", "-sfn", "-f-",
		"--build", "--no-cache", "--force-recreate", "--remove-orphans",
		"--cask", "--all", "--force", "--prune", "--ff-only", "--yes",
		"--quiet", "--global", "--zap", "--purge", "--delete-data",
		"--no-trunc", "--json", "--detach", "--rm", "--no-deps",
		"--upgrade", "--update", "--dry-run", "--check":
		return true
	}
	return strings.Contains(flag, "=")
}

func isSimpleSubcommand(raw string) bool {
	if raw == "" || isFlagArg(raw) || raw == "--" {
		return false
	}
	for _, r := range raw {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			continue
		}
		return false
	}
	return true
}

func appendFlagTokens(dst []cmdToken, quoted string) []cmdToken {
	if k, v, ok := strings.Cut(quoted, "="); ok && strings.HasPrefix(k, "-") {
		return append(dst,
			cmdToken{text: k, kind: tokFlag},
			cmdToken{text: "=", kind: tokOp},
			cmdToken{text: v, kind: tokArg},
		)
	}
	return append(dst, cmdToken{text: quoted, kind: tokFlag})
}

func commandLineLen(line []cmdToken) int {
	n := 0
	for i, tok := range line {
		if i > 0 && tok.text != "=" && line[i-1].text != "=" {
			n++
		}
		n += len(tok.text)
	}
	return n
}

type cmdSegment struct {
	args  []string
	after string // "&&", "|", or ""
}

func splitCommandSegments(argv []string) []cmdSegment {
	var segs []cmdSegment
	start := 0
	for i, a := range argv {
		if isShellOp(a) {
			if i > start {
				segs = append(segs, cmdSegment{args: argv[start:i], after: a})
			}
			start = i + 1
		}
	}
	if start < len(argv) {
		segs = append(segs, cmdSegment{args: argv[start:]})
	}
	return segs
}

type formattedCmdLine struct {
	indent bool
	tokens []cmdToken
}

func formatCommandSegment(seg cmdSegment, home string, singleLine bool) []formattedCmdLine {
	if len(seg.args) == 0 {
		return nil
	}
	if singleLine {
		var toks []cmdToken
		prevTakesVal := false
		for i, raw := range seg.args {
			quoted := quoteDisplayArg(raw, home)
			switch {
			case i == 0:
				toks = append(toks, cmdToken{text: quoted, kind: tokProgram})
				prevTakesVal = false
			case isFlagArg(raw):
				toks = appendFlagTokens(toks, quoted)
				prevTakesVal = !isStandaloneFlag(raw)
			case !prevTakesVal && isSimpleSubcommand(raw):
				toks = append(toks, cmdToken{text: quoted, kind: tokSubcmd})
				prevTakesVal = false
			default:
				toks = append(toks, cmdToken{text: quoted, kind: tokArg})
				prevTakesVal = false
			}
		}
		if seg.after != "" {
			toks = append(toks, cmdToken{text: seg.after, kind: tokOp})
		}
		return []formattedCmdLine{{tokens: toks}}
	}

	var lines []formattedCmdLine
	first := []cmdToken{{text: quoteDisplayArg(seg.args[0], home), kind: tokProgram}}
	idx := 1
	// Keep short leading subcommands on the first line (e.g. "brew install").
	for idx < len(seg.args) && isSimpleSubcommand(seg.args[idx]) {
		cand := quoteDisplayArg(seg.args[idx], home)
		if commandLineLen(first)+1+len(cand) > commandGroupLineTarget {
			break
		}
		first = append(first, cmdToken{text: cand, kind: tokSubcmd})
		idx++
	}
	lines = append(lines, formattedCmdLine{tokens: first})

	for idx < len(seg.args) {
		raw := seg.args[idx]
		quoted := quoteDisplayArg(raw, home)
		if isFlagArg(raw) {
			if !isStandaloneFlag(raw) && idx+1 < len(seg.args) && !isFlagArg(seg.args[idx+1]) && seg.args[idx+1] != "--" {
				// Pair flag with its value on one indented line.
				val := quoteDisplayArg(seg.args[idx+1], home)
				line := appendFlagTokens(nil, quoted)
				line = append(line, cmdToken{text: val, kind: tokArg})
				lines = append(lines, formattedCmdLine{indent: true, tokens: line})
				idx += 2
				continue
			}
			// Short boolean flag after a short subcommand line (e.g. "up -d --build").
			last := &lines[len(lines)-1]
			if last.indent && len(last.tokens) > 0 && last.tokens[0].kind == tokSubcmd &&
				!strings.Contains(raw, "=") && commandLineLen(last.tokens)+1+len(quoted) <= commandGroupLineTarget {
				last.tokens = appendFlagTokens(last.tokens, quoted)
			} else {
				lines = append(lines, formattedCmdLine{indent: true, tokens: appendFlagTokens(nil, quoted)})
			}
			idx++
			continue
		}

		kind := tokArg
		if isSimpleSubcommand(raw) {
			kind = tokSubcmd
		}
		// Keep short trailing positional words together on one subcommand or "--" line.
		last := &lines[len(lines)-1]
		canAppend := last.indent && len(last.tokens) > 0 &&
			(last.tokens[0].kind == tokSubcmd || last.tokens[0].text == "--")
		if canAppend && raw != "--" && !strings.ContainsAny(raw, `/\`) &&
			commandLineLen(last.tokens)+1+len(quoted) <= commandGroupLineTarget {
			last.tokens = append(last.tokens, cmdToken{text: quoted, kind: kind})
		} else {
			lines = append(lines, formattedCmdLine{indent: true, tokens: []cmdToken{{text: quoted, kind: kind}}})
		}
		idx++
	}

	for i := range lines {
		if i < len(lines)-1 {
			lines[i].tokens = append(lines[i].tokens, cmdToken{text: `\`, kind: tokOp})
		} else if seg.after != "" {
			lines[i].tokens = append(lines[i].tokens, cmdToken{text: seg.after, kind: tokOp})
		}
	}
	return lines
}

// formatCommandLines breaks long or chained commands into shell-style lines
// while keeping short single commands on one line.
func formatCommandLines(argv []string, home string) []formattedCmdLine {
	segs := splitCommandSegments(argv)
	if len(segs) == 0 {
		return nil
	}
	var out []formattedCmdLine
	for _, seg := range segs {
		single := len(displayCommandText(seg.args, home)) <= commandWrapThreshold
		out = append(out, formatCommandSegment(seg, home, single)...)
	}
	return out
}

func commandSpans(argv []string, home string, pal Palette, baseColor ui.Color, muted bool) []ui.Span {
	lines := formatCommandLines(argv, home)
	if len(lines) == 0 {
		return nil
	}
	spans := make([]ui.Span, 0, len(lines)*4)
	for li, line := range lines {
		if li > 0 {
			spans = append(spans, ui.Span{Text: "\n", Color: baseColor})
		}
		if line.indent {
			spans = append(spans, ui.Span{Text: "  ", Color: baseColor})
		}
		for ti, tok := range line.tokens {
			if ti > 0 && tok.text != "=" && line.tokens[ti-1].text != "=" {
				spans = append(spans, ui.Span{Text: " ", Color: baseColor})
			}
			sp := ui.Span{Text: tok.text, Color: baseColor}
			switch tok.kind {
			case tokProgram:
				sp.Weight = 600
			case tokSubcmd:
				sp.Weight = 500
			case tokFlag:
				if !muted {
					sp.Color = pal.InfoText
				}
			case tokArg:
				if !muted {
					sp.Color = pal.MonoText
				}
			case tokOp:
				sp.Color = pal.TextFaint
			}
			spans = append(spans, sp)
		}
	}
	return spans
}

// commandRichText renders argv with ~ shortening, multiline wrapping for long
// commands, syntax highlighting, and selectable text.
func commandRichText(c *ui.Context, argv []string, home string, baseColor ui.Color, muted bool, fontSize float32) ui.Element {
	pal := Colors(c.Theme())
	spans := commandSpans(argv, home, pal, baseColor, muted)
	return ui.RichText(c, spans...).Font(FontMono).FontSize(fontSize).FixedLineHeight(fontSize + 6).
		TextColor(baseColor).Wrap().PreserveSpaces().Selectable()
}

// commandCopyButton renders a quiet ghost icon button that copies the exact
// unshortened command to the clipboard.
func commandCopyButton(c *ui.Context, key string, argv []string) {
	if len(argv) == 0 {
		return
	}
	exact := ops.Command(argv)
	iconButton(c.Key(key), "copy", locales.KubeShellCopy()).OnClick(func() {
		c.WriteClipboard(exact)
		c.Toast(locales.McpCommandCopied())
	})
}

// commonStepDir returns the working directory shared by all command steps in
// steps, or "" if none is set or steps run in different directories.
func commonStepDir(steps []ops.Step) string {
	dir := ""
	for _, s := range steps {
		if s.Dir == "" {
			continue
		}
		if dir == "" {
			dir = s.Dir
			continue
		}
		if dir != s.Dir {
			return ""
		}
	}
	return dir
}
