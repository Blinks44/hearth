package ui

import (
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/inventory"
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
		case '-', '_', '.', '/', ':', '=', '@', '+', ',', '~', '[', ']':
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
		toks := positionalArgTokens(raw, quoted, kind)
		// Keep short trailing positional words together on one subcommand or "--" line.
		last := &lines[len(lines)-1]
		canAppend := last.indent && len(last.tokens) > 0 &&
			(last.tokens[0].kind == tokSubcmd || last.tokens[0].text == "--")
		if canAppend && len(toks) == 1 && raw != "--" && !strings.ContainsAny(raw, `/\`) &&
			commandLineLen(last.tokens)+1+len(quoted) <= commandGroupLineTarget {
			last.tokens = append(last.tokens, toks...)
		} else {
			lines = append(lines, formattedCmdLine{indent: true, tokens: toks})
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

// positionalArgTokens splits key=value and prefixed-flag arguments (such as
// cs:log_file=~/app.log or arg:--disable-gpu) into highlighted tokens while
// preserving the exact rendered text.
func positionalArgTokens(raw, quoted string, fallback cmdTokenKind) []cmdToken {
	if !strings.HasPrefix(quoted, "'") && !strings.HasPrefix(quoted, `"`) {
		if k, v, ok := strings.Cut(quoted, "="); ok && k != "" && !strings.ContainsAny(k, `/\ `) {
			return []cmdToken{
				{text: k, kind: tokFlag},
				{text: "=", kind: tokOp},
				{text: v, kind: tokArg},
			}
		}
		if strings.Contains(raw, ":--") {
			return []cmdToken{{text: quoted, kind: tokFlag}}
		}
	}
	return []cmdToken{{text: quoted, kind: fallback}}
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

func commandSpans(argv []string, home string, p Palette, baseColor style.Color, muted bool) []ui.Span {
	return commandSpansForLines(formatCommandLines(argv, home), p, baseColor, muted)
}

func commandSpansForLines(lines []formattedCmdLine, p Palette, baseColor style.Color, muted bool) []ui.Span {
	if len(lines) == 0 {
		return nil
	}
	baseStyle := style.TextColor(baseColor)
	progStyle := style.Of(style.TextColor(baseColor), style.FontWeight(600))
	subStyle := style.Of(style.TextColor(baseColor), style.FontWeight(500))
	flagStyle := baseStyle
	argStyle := baseStyle
	if !muted {
		flagStyle = style.TextColor(p.InfoText)
		argStyle = style.TextColor(p.MonoText)
	}
	opStyle := style.TextColor(p.TextFaint)

	spans := make([]ui.Span, 0, len(lines)*4)
	for li, line := range lines {
		if li > 0 {
			spans = append(spans, ui.Span{Text: "\n", Style: baseStyle})
		}
		if line.indent {
			spans = append(spans, ui.Span{Text: "  ", Style: baseStyle})
		}
		for ti, tok := range line.tokens {
			if ti > 0 && tok.text != "=" && line.tokens[ti-1].text != "=" {
				spans = append(spans, ui.Span{Text: " ", Style: baseStyle})
			}
			st := baseStyle
			switch tok.kind {
			case tokProgram:
				st = progStyle
			case tokSubcmd:
				st = subStyle
			case tokFlag:
				st = flagStyle
			case tokArg:
				st = argStyle
			case tokOp:
				st = opStyle
			}
			spans = append(spans, ui.Span{Text: tok.text, Style: st})
		}
	}
	return spans
}

// commandRichText renders argv with ~ shortening, multiline wrapping for long
// commands, syntax highlighting, and selectable text.
func commandRichText(argv []string, home string, baseColor style.Color, muted bool, fontSize float32) ui.Element {
	spans := commandSpans(argv, home, pal, baseColor, muted)
	return ui.Spans(spans).Style(
		style.Font(FontMono),
		style.FontSize(fontSize),
		style.FixedLineHeight(fontSize+6),
		style.TextColor(baseColor),
	).PreserveSpaces().Selectable()
}

// commandCopyButton renders a quiet ghost icon button that copies the exact
// unshortened command to the clipboard with a brief copy->check morph.
func commandCopyButton(key string, argv []string) {
	if len(argv) == 0 {
		return
	}
	c := ui.Current()
	exact := ops.Command(argv)
	copied := ui.NewSignal(false)
	var resetCancel func()
	ui.OnCleanup(func() {
		if resetCancel != nil {
			resetCancel()
		}
	})
	label := locales.KubeShellCopy()
	ui.ButtonBase().Key(key).
		Style(
			style.Width(24), style.Height(24), style.NoShrink(true), style.Radius(6),
			style.Align(style.Center), style.Justify(style.Center),
			style.Hover(style.Background(pal.Muted)),
			colorFade,
		).
		Label(label).Tooltip(label).
		OnClick(func() {
			c.Clipboard().SetText(exact)
			c.Toast(locales.McpCommandCopied())
			copied.Set(true)
			if resetCancel != nil {
				resetCancel()
			}
			resetCancel = c.After(1500*time.Millisecond, func() {
				copied.Set(false)
			})
		}).
		Children(func() {
			ui.Icon(func() *ui.SVG {
				if copied.Get() {
					return Icon("check")
				}
				return Icon("copy")
			}).ContentTransition(iconSwapTransition).Style(
				style.Width(14), style.Height(14),
				style.TextColor(func() style.Color {
					if copied.Get() {
						return pal.SuccessText
					}
					return style.Palette.TextMuted
				}),
				colorFade,
			)
		})
}

func isSecretFlagName(arg string) bool {
	if !strings.HasPrefix(arg, "-") || strings.Contains(arg, "=") {
		return false
	}
	low := strings.ToLower(strings.TrimLeft(arg, "-"))
	for _, kw := range []string{"secret", "token", "password", "passwd", "api-key", "api_key", "apikey", "access-key", "private-key", "auth"} {
		if strings.Contains(low, kw) {
			return true
		}
	}
	return false
}

// redactArgv applies secret redaction to each argument and masks values passed
// immediately after secret-bearing flags (e.g. "--token <value>").
func redactArgv(argv []string) []string {
	if len(argv) == 0 {
		return nil
	}
	out := make([]string, len(argv))
	maskNext := false
	for i, arg := range argv {
		if maskNext && !strings.HasPrefix(arg, "-") {
			out[i] = "[redacted]"
			maskNext = false
			continue
		}
		if strings.Contains(arg, "[REDACTED]") || strings.Contains(arg, "[redacted]") {
			out[i] = arg
		} else {
			out[i] = inventory.RedactLogLine(arg)
		}
		maskNext = isSecretFlagName(arg)
	}
	return out
}

const (
	inspectorCmdPreviewLines = 6
	inspectorCmdScrollLines  = 14
)

// inspectorCommandBox renders a redacted process command using command_view's
// shell-style multiline formatter, collapsing very long argv lists with an
// inline expand/collapse toggle and optional copy action.
func (a *App) inspectorCommandBox(key string, redactedArgv []string, bg style.Color, fontSize float32, showCopy bool) {
	lines := formatCommandLines(redactedArgv, a.Home)
	if len(lines) == 0 {
		return
	}
	isLong := len(lines) > inspectorCmdPreviewLines
	needsScroll := len(lines) > inspectorCmdScrollLines
	expanded := ui.NewSignal(isLong && a.expandedCmds[key])

	fullSpans := commandSpansForLines(lines, pal, style.Palette.Text, false)
	previewSpans := fullSpans
	if isLong {
		previewSpans = commandSpansForLines(lines[:inspectorCmdPreviewLines], pal, style.Palette.Text, false)
	}

	textStyle := style.Of(
		style.Font(FontMono),
		style.FontSize(fontSize),
		style.FixedLineHeight(fontSize+5),
		style.TextColor(style.Palette.Text),
		style.Grow(1),
		style.MinWidth(0),
	)

	ui.Column().Key("cmd-box:"+key).Style(
		style.Radius(8), style.Overflow(style.Clip),
		style.Background(bg), style.BorderWidth(1), style.BorderColor(pal.Line),
	).Children(func() {
		if !isLong {
			ui.Row().Style(style.Padding(8, 10), style.Gap(6), style.Align(style.Start)).Children(func() {
				ui.Spans(fullSpans).Style(textStyle).PreserveSpaces().Selectable()
				if showCopy {
					commandCopyButton("cmd-copy:"+key, redactedArgv)
				}
			})
			return
		}

		if needsScroll {
			ui.Show(expanded.Get, func() {
				a.containScroll("cmd-scroll:"+key, ui.ScrollView().Key("cmd-scroll:"+key)).Style(style.MaxHeight(260)).Children(func() {
					ui.Box().Style(style.Padding(8, 10)).Children(func() {
						ui.Spans(fullSpans).Style(textStyle).PreserveSpaces().Selectable()
					})
				})
			}, func() {
				ui.Row().Style(style.Padding(8, 10), style.Gap(6), style.Align(style.Start)).Children(func() {
					ui.Spans(previewSpans).Style(textStyle).PreserveSpaces().Selectable()
				})
			})
		} else {
			ui.Row().Style(style.Padding(8, 10), style.Gap(6), style.Align(style.Start)).Children(func() {
				ui.Spans(func() []ui.Span {
					if expanded.Get() {
						return fullSpans
					}
					return previewSpans
				}).Style(textStyle).PreserveSpaces().Selectable()
			})
		}

		ui.Row().Style(
			style.Padding(5, 10), style.Gap(8), style.Align(style.Center),
			style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0),
		).Children(func() {
			toggleLabel := func() string {
				if expanded.Get() {
					return locales.ProjectScriptsShowLess()
				}
				return locales.ProjectScriptsShowMore(len(lines) - inspectorCmdPreviewLines)
			}
			ui.ButtonBase().Key("cmd-toggle:"+key).
				Style(
					style.Direction(style.Horizontal), style.Gap(4),
					style.Padding(2, 6), style.Radius(6), style.Align(style.Center),
					style.Hover(style.Background(pal.AccentSoft)),
					colorFade,
				).
				Label(toggleLabel).
				OnClick(func() {
					next := !expanded.Get()
					expanded.Set(next)
					if a.expandedCmds == nil {
						a.expandedCmds = map[string]bool{}
					}
					a.expandedCmds[key] = next
				}).
				Children(func() {
					ui.Icon(func() *ui.SVG {
						if expanded.Get() {
							return Icon("chevron-up")
						}
						return Icon("chevron-down")
					}).ContentTransition(iconSwapTransition).Style(
						style.Width(12), style.Height(12),
						style.TextColor(pal.AccentInk), style.NoShrink(true),
					)
					ui.Text(toggleLabel).Style(
						style.FontSize(11.5), style.FontWeight(500),
						style.TextColor(pal.AccentInk), style.SingleLine(true),
					)
				})
			ui.Box().Style(style.Grow(1), style.MinWidth(0), style.Height(1))
			if showCopy {
				commandCopyButton("cmd-copy:"+key, redactedArgv)
			}
		})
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
