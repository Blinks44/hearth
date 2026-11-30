package ui

import (
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/kube"
	"github.com/Blinks44/hearth/locales"
)

var termShellChoices = []string{"sh", "bash", "zsh"}

const (
	termDefaultHeight  float32 = 260
	termExpandedHeight float32 = 440
	termMinHeight      float32 = 140
	termBarHeight      float32 = 38
	termGripHeight     float32 = 10
	termLineHeight     float32 = 18
	termCharWidth      float32 = 7.3
	termBlinkPeriod            = 530 * time.Millisecond
	termBlinkTimeout           = 30 * time.Second
)

type kubeTerminalTab struct {
	id         string
	spec       kube.ExecSpec
	title      string
	buf        *kube.TermBuffer
	handle     kube.ExecHandle
	connecting bool
	exited     bool
	err        error
	scroll     ui.ScrollState
	followEnd  bool
	lastMaxY   float32
	wantFocus  bool
	gen        uint64
}

type kubeTerminalState struct {
	context    string
	tabs       []*kubeTerminalTab
	active     int
	height     float32
	collapsed  bool
	focused    bool
	nextID     int
	blinkStart time.Time
	lastCurCol int
	lastCurRow int
}

func (a *App) closeAllTerminals() {
	t := &a.cluster.term
	for _, tab := range t.tabs {
		if tab.buf != nil {
			tab.buf.Close()
		}
		if tab.handle != nil {
			_ = tab.handle.Close()
			tab.handle = nil
		}
	}
	t.tabs = nil
	t.active = 0
	t.collapsed = false
	t.focused = false
}

func (a *App) syncTerminals() {
	curCtx := a.router.Query("context")
	if a.router.Path() != kubeClusterPage || (a.cluster.term.context != "" && a.cluster.term.context != curCtx) {
		if len(a.cluster.term.tabs) > 0 {
			a.closeAllTerminals()
		}
		a.cluster.term.context = ""
		a.cluster.term.focused = false
	}
}

func (a *App) openPodTerminal(p kube.Pod, container string) {
	if a.StartKubeExec == nil {
		return
	}
	if container == "" && len(p.Containers) > 0 {
		container = p.Containers[0].Name
	}
	spec := kube.ExecSpec{
		Context:   a.router.Query("context"),
		Namespace: p.Namespace,
		Pod:       p.Name,
		Container: container,
		Shell:     "sh",
	}
	title := p.Name
	if container != "" && len(p.Containers) > 1 {
		title = p.Name + " · " + container
	}
	a.openTerminalTab(spec, title)
}

func (a *App) openTerminalTab(spec kube.ExecSpec, title string) {
	t := &a.cluster.term
	t.context = spec.Context
	t.collapsed = false
	if t.height <= 0 {
		t.height = termDefaultHeight
	}
	for i, existing := range t.tabs {
		if existing.spec.Context == spec.Context && existing.spec.Namespace == spec.Namespace &&
			existing.spec.Pod == spec.Pod && existing.spec.Container == spec.Container {
			t.active = i
			existing.wantFocus = true
			if existing.exited || existing.err != nil {
				a.startTerminalSession(existing)
			}
			return
		}
	}
	t.nextID++
	tab := &kubeTerminalTab{
		id:        "term-" + strconv.Itoa(t.nextID),
		spec:      spec,
		title:     title,
		buf:       kube.NewTermBuffer(kube.MaxTermLines),
		followEnd: true,
		wantFocus: true,
	}
	t.tabs = append(t.tabs, tab)
	t.active = len(t.tabs) - 1
	a.startTerminalSession(tab)
}

func (a *App) startTerminalSession(tab *kubeTerminalTab) {
	if a.StartKubeExec == nil || tab == nil {
		return
	}
	if tab.buf != nil {
		tab.buf.SetReplyHandler(nil)
		cols, rows := tab.buf.Size()
		if cols > 0 && rows > 0 {
			tab.spec.Cols = uint16(cols)
			tab.spec.Rows = uint16(rows)
		}
	}
	if tab.handle != nil {
		_ = tab.handle.Close()
		tab.handle = nil
	}
	tab.gen++
	gen := tab.gen
	tab.connecting = true
	tab.exited = false
	tab.err = nil
	tab.followEnd = true
	tab.wantFocus = true
	if tab.spec.Shell == "" {
		tab.spec.Shell = "sh"
	}
	handle, err := a.StartKubeExec(tab.spec, func(chunk []byte) {
		if tab.gen != gen {
			return
		}
		tab.connecting = false
		tab.buf.Write(chunk)
	}, func(exitErr error) {
		if tab.gen != gen {
			return
		}
		tab.connecting = false
		tab.exited = true
		tab.handle = nil
		if tab.buf != nil {
			tab.buf.SetReplyHandler(nil)
		}
		if exitErr != nil {
			tab.err = exitErr
		}
	})
	if err != nil {
		tab.connecting = false
		tab.exited = true
		tab.err = err
		return
	}
	tab.handle = handle
	if tab.buf != nil {
		tab.buf.SetReplyHandler(func(reply []byte) {
			_, _ = handle.Write(reply)
		})
	}
}

func (a *App) closeTerminalTab(index int) {
	t := &a.cluster.term
	if index < 0 || index >= len(t.tabs) {
		return
	}
	tab := t.tabs[index]
	if tab.buf != nil {
		tab.buf.Close()
	}
	if tab.handle != nil {
		_ = tab.handle.Close()
		tab.handle = nil
	}
	t.tabs = slices.Delete(t.tabs, index, index+1)
	if len(t.tabs) == 0 {
		t.active = 0
		t.collapsed = false
		t.focused = false
		return
	}
	if t.active >= len(t.tabs) {
		t.active = len(t.tabs) - 1
	}
	t.tabs[t.active].wantFocus = true
}

func (a *App) writeTerminalBytes(tab *kubeTerminalTab, data []byte) {
	if tab == nil || tab.handle == nil || len(data) == 0 {
		return
	}
	_, _ = tab.handle.Write(data)
	tab.followEnd = true
	a.cluster.term.blinkStart = time.Time{}
}

// clusterTerminalDrawer renders the resizable warm-charcoal interactive terminal
// drawer docked at the bottom of the cluster view.
func (a *App) clusterTerminalDrawer(c *ui.Context) {
	t := &a.cluster.term
	if len(t.tabs) == 0 {
		t.focused = false
		return
	}
	if t.active < 0 || t.active >= len(t.tabs) {
		t.active = 0
	}
	active := t.tabs[t.active]

	// Warm charcoal terminal surface matching Hearth design tokens.
	bg := ui.Hex("#1C1A18")
	barBg := ui.Hex("#24211E")
	border := ui.Hex("#34302C")
	fg := ui.Hex("#F3EFEA")
	muted := ui.Hex("#A59E96")
	inputBg := ui.Hex("#151311")

	_, winH := c.Size()
	maxH := max(float32(260), winH*0.72)
	if t.height <= 0 {
		t.height = termDefaultHeight
	}
	drawerH := clampFloat32(t.height, termMinHeight, maxH)
	if t.collapsed {
		drawerH = termBarHeight + termGripHeight
	}

	drawer := ui.Column(c.Key("kube-terminal-drawer")).Shrink(0).Background(bg)
	drawer.Children(func() {
		// Top drag-to-resize edge with a centered visual handle.
		grip := ui.Row(c.Key("term-resize-grip")).Height(termGripHeight).Shrink(0).
			AlignItems(ui.Center).Justify(ui.Center).Background(barBg).
			Cursor(ui.CursorResizeNS).KeepFocus().Label(locales.KubeTermResize())
		_, dy, dragging := grip.Dragged()
		if dragging && dy != 0 {
			if t.collapsed && dy < 0 {
				t.collapsed = false
				t.height = clampFloat32(termMinHeight-dy, termMinHeight, maxH)
			} else if !t.collapsed {
				t.height = clampFloat32(t.height-dy, termMinHeight, maxH)
			}
		}
		if grip.DoubleClicked() {
			t.collapsed = false
			t.height = termDefaultHeight
		}
		drawerH = clampFloat32(t.height, termMinHeight, maxH)
		if t.collapsed {
			drawerH = termBarHeight + termGripHeight
		}
		drawer.Height(drawerH)

		lineColor := border
		pillColor := ui.Hex("#4A443E")
		if grip.Hovered() || dragging {
			lineColor = Accent
			pillColor = Accent
		}
		grip.BorderWidth(1, 0, 0, 0).BorderColor(lineColor).Children(func() {
			ui.Box(c).Size(36, 3).Radius(2).Background(pillColor)
		})

		// Top tab bar + toolbar.
		ui.Row(c).Height(termBarHeight).Padding(0, 12).Gap(6).AlignItems(ui.Center).Background(barBg).
			BorderWidth(0, 0, 1, 0).BorderColor(border).Shrink(0).Children(func() {
			// Session tabs.
			ui.Row(c).Gap(4).AlignItems(ui.Center).Grow(1).MinWidth(0).Children(func() {
				for i, tab := range t.tabs {
					idx := i
					isSel := idx == t.active
					dot := ui.Hex("#4ADE80")
					if tab.connecting {
						dot = ui.Hex("#FBBF24")
					} else if tab.err != nil {
						dot = ui.Hex("#F87171")
					} else if tab.exited {
						dot = muted
					}
					pill := ui.Row(c.Key("tab-"+tab.id)).Height(26).Padding(0, 8).Gap(6).AlignItems(ui.Center).Radius(6).
						BorderWidth(1).Shrink(0)
					if isSel {
						pill.Background(bg).BorderColor(border)
					} else {
						pill.Background(ui.Transparent).BorderColor(ui.Transparent)
					}
					pill.Children(func() {
						ui.Box(c).Size(6, 6).Radius(3).Background(dot).Shrink(0)
						labelBtn := ui.ButtonBase(c.Key("sel-" + tab.id)).Label(tab.title).OnClick(func() {
							t.active = idx
							t.collapsed = false
							tab.wantFocus = true
						})
						labelBtn.Children(func() {
							ui.Text(c, tab.title).Font(FontMono).FontSize(11.5).TextColor(fg).SingleLine()
						})
						closeBtn := ui.ButtonBase(c.Key("close-"+tab.id)).Size(16, 16).Radius(4).Center().
							Label(locales.KubeCloseDetails()).OnClick(func() { a.closeTerminalTab(idx) })
						closeBtn.Children(func() {
							ui.Icon(c, Icon("x")).Size(11, 11).TextColor(muted)
						})
					})
				}
			})

			// Shell switcher (sh / bash / zsh).
			shellBtn := active.spec.Shell
			if shellBtn == "" {
				shellBtn = "sh"
			}
			ui.Row(c).Gap(2).Padding(2).Radius(6).Background(inputBg).BorderWidth(1).BorderColor(border).Shrink(0).Children(func() {
				for _, sh := range termShellChoices {
					cur := shellBtn == sh
					b := ui.ButtonBase(c.Key("sh-"+sh)).Height(20).Padding(0, 6).Radius(4).Center().Label(sh).OnClick(func() {
						if active.spec.Shell != sh {
							active.spec.Shell = sh
							active.buf.Clear()
							a.startTerminalSession(active)
						}
					})
					textColor := muted
					if cur {
						b.Background(barBg)
						textColor = fg
					}
					b.Children(func() {
						ui.Text(c, sh).Font(FontMono).FontSize(10.5).TextColor(textColor).SingleLine()
					})
				}
			})

			// Quick signal buttons for mouse users.
			termToolButton(c, "term-ctrl-c", "", "^C", muted, border, func() {
				a.writeTerminalBytes(active, []byte{0x03})
				active.wantFocus = true
			}).Disabled(active.handle == nil)
			termToolButton(c, "term-ctrl-d", "", "^D", muted, border, func() {
				a.writeTerminalBytes(active, []byte{0x04})
				active.wantFocus = true
			}).Disabled(active.handle == nil)

			// External terminal pop-out.
			if a.OpenKubeShell != nil {
				if in, ok := cliCopy(a.cliState(), "kubectl"); ok {
					termToolButton(c, "term-ext", "arrow-up-right", locales.KubeTermExternal(), fg, border, func() {
						a.OpenKubeShell(kube.Shell{
							Kubectl:   in.Path,
							Context:   active.spec.Context,
							Namespace: active.spec.Namespace,
							Pod:       active.spec.Pod,
							Container: active.spec.Container,
							Shell:     active.spec.Shell,
						}, func(err error) {
							if err != nil {
								a.notice = locales.KubeShellLaunchFailed(err.Error())
							}
						})
					}).Tooltip(locales.KubeTermExternalTip())
				}
			}

			termIconBtn(c, "term-copy", "copy", locales.KubeTermCopyOutput(), muted, func() {
				c.WriteClipboard(active.buf.PlainText())
				a.notice = locales.KubeTermCopied()
			})
			termIconBtn(c, "term-clear", "trash-2", locales.KubeTermClear(), muted, func() {
				active.buf.Clear()
				active.wantFocus = true
			})
			isTall := !t.collapsed && t.height >= termExpandedHeight-20
			expIcon := "chevron-up"
			expLabel := locales.KubeTermExpand()
			if isTall {
				expIcon = "chevron-down"
				expLabel = locales.KubeTermCollapse()
			}
			termIconBtn(c, "term-expand", expIcon, expLabel, muted, func() {
				if t.collapsed {
					t.collapsed = false
					active.wantFocus = true
				} else if isTall {
					t.height = termDefaultHeight
				} else {
					t.height = min(maxH, termExpandedHeight)
				}
			}).KeepFocus()
			termIconBtn(c, "term-close-all", "x", locales.KubeTermCloseAll(), muted, func() {
				a.closeAllTerminals()
			})
		})

		if t.collapsed {
			t.focused = false
			return
		}

		// Interactive terminal output viewport.
		vp := ui.Column(c.Key("term-viewport-" + active.id)).Grow(1).MinHeight(0).
			Focusable().AutoFocus().Label(locales.KubeTermOpen() + ": " + active.title).Cursor(ui.CursorText)
		if active.wantFocus {
			vp.Focus(ui.FocusOptions{PreventScroll: true})
			if vp.Focused() {
				active.wantFocus = false
			}
		}
		wasFocused := t.focused
		focused := vp.Focused()
		t.focused = focused

		bounds := vp.Bounds()
		if bounds.W > 40 && bounds.H > 30 {
			cols := clampInt(int((bounds.W-24)/termCharWidth), 40, 240)
			rows := clampInt(int((bounds.H-12)/termLineHeight), 6, 80)
			curCols, curRows := active.buf.Size()
			if cols != curCols || rows != curRows {
				active.buf.Resize(cols, rows)
				if active.handle != nil {
					active.handle.Resize(uint16(cols), uint16(rows))
				}
			}
		}

		curCol, curLine := active.buf.Cursor()
		caretX := float32(12) + float32(curCol)*termCharWidth
		caretY := float32(8) + float32(curLine)*termLineHeight - active.scroll.Y
		vp.TextCaret(ui.Rect{X: caretX, Y: max(float32(0), caretY), W: 2, H: termLineHeight})

		vp.HandleInput(func(ev ui.InputEvent) bool {
			switch ev.Kind {
			case ui.InputText:
				if ev.Text == "" {
					return false
				}
				a.writeTerminalBytes(active, []byte(ev.Text))
				return true
			case ui.InputCommand:
				switch ev.Text {
				case "paste":
					a.pasteIntoTerminal(c, active)
					return true
				case "copy":
					c.WriteClipboard(active.buf.PlainText())
					a.notice = locales.KubeTermCopied()
					return true
				}
				return false
			case ui.InputKeyDown:
				seq, action, ok := termKeySequence(ev)
				if !ok {
					return false
				}
				switch action {
				case "paste":
					a.pasteIntoTerminal(c, active)
				case "copy":
					c.WriteClipboard(active.buf.PlainText())
					a.notice = locales.KubeTermCopied()
				default:
					a.writeTerminalBytes(active, []byte(seq))
				}
				return true
			}
			return false
		})

		lines := active.buf.Lines()
		showCursor := active.handle != nil && !active.exited && !active.connecting
		if (!wasFocused && focused) || curCol != t.lastCurCol || curLine != t.lastCurRow || t.blinkStart.IsZero() {
			t.blinkStart = c.Now()
			t.lastCurCol = curCol
			t.lastCurRow = curLine
		}
		drawCursor := showCursor
		if showCursor && focused && !c.Preferences().ReduceMotion {
			phase := max(time.Duration(0), c.Now().Sub(t.blinkStart))
			if phase < termBlinkTimeout {
				drawCursor = (phase/termBlinkPeriod)%2 == 0
				c.After(termBlinkPeriod - phase%termBlinkPeriod)
			}
		}

		// Keep viewport pinned to bottom unless the user scrolled up.
		if active.scroll.MaxY > 0 {
			if active.scroll.Y < active.lastMaxY-6 {
				active.followEnd = false
			} else if active.scroll.Y >= active.scroll.MaxY-6 {
				active.followEnd = true
			}
		}
		if active.followEnd {
			active.scroll.Y = math.MaxFloat32
		}
		active.lastMaxY = active.scroll.MaxY

		vp.Children(func() {
			if active.connecting && len(lines) == 0 {
				ui.Column(c).Grow(1).Padding(8, 12).Children(func() {
					ui.Text(c, locales.KubeTermConnecting(active.title)).Font(FontMono).FontSize(12).TextColor(muted)
				})
			} else {
				renderLines := lines
				if showCursor && curLine >= len(renderLines) {
					padded := make([]kube.TermLine, curLine+1)
					copy(padded, renderLines)
					renderLines = padded
				}
				ui.Scroll(c.Key("term-scroll-" + active.id)).TrackScroll(&active.scroll).Grow(1).MinHeight(0).Children(func() {
					ui.Column(c).Padding(8, 12, 8, 12).Children(func() {
						totalH := float32(len(renderLines)) * termLineHeight
						viewH := bounds.H
						if viewH <= 0 {
							viewH = drawerH
						}
						effScrollY := active.scroll.Y
						if active.followEnd || effScrollY > totalH {
							effScrollY = max(0, totalH-viewH)
						}
						visStart := max(0, int(effScrollY/termLineHeight)-4)
						visEnd := min(len(renderLines), visStart+int(viewH/termLineHeight)+10)
						if visStart > 0 {
							ui.Box(c).Height(float32(visStart) * termLineHeight).Shrink(0)
						}
						for i := visStart; i < visEnd; i++ {
							spans := termLineSpans(renderLines[i], fg, drawCursor && i == curLine, curCol, focused)
							ui.Row(c).Height(termLineHeight).AlignItems(ui.Center).Clip().Shrink(0).Children(func() {
								ui.RichText(c, spans...).Font(FontMono).FontSize(12).FixedLineHeight(termLineHeight).TextColor(fg).NoWrap().PreserveSpaces()
							})
						}
						if visEnd < len(renderLines) {
							ui.Box(c).Height(float32(len(renderLines)-visEnd) * termLineHeight).Shrink(0)
						}
					})
				})
			}

			if active.err != nil {
				ui.Row(c).Gap(8).Padding(6, 12).AlignItems(ui.Center).Background(inputBg).
					BorderWidth(1, 0, 0, 0).BorderColor(border).Shrink(0).Children(func() {
					ui.Text(c, a.accessWords(active.err)).Font(FontMono).FontSize(11.5).TextColor(ui.Hex("#F87171")).Wrap().Grow(1).MinWidth(0)
					termToolButton(c, "term-reconnect", "refresh-cw", locales.KubeTermReconnect(), fg, border, func() {
						a.startTerminalSession(active)
					})
				})
			} else if active.exited {
				ui.Row(c).Gap(8).Padding(6, 12).AlignItems(ui.Center).Background(inputBg).
					BorderWidth(1, 0, 0, 0).BorderColor(border).Shrink(0).Children(func() {
					ui.Text(c, locales.KubeTermExited()).Font(FontMono).FontSize(11.5).TextColor(muted).Grow(1)
					termToolButton(c, "term-reconnect", "refresh-cw", locales.KubeTermReconnect(), fg, border, func() {
						a.startTerminalSession(active)
					})
				})
			}
		})
	})
}

func (a *App) pasteIntoTerminal(c *ui.Context, tab *kubeTerminalTab) {
	clip := c.ReadClipboard()
	if clip == "" {
		return
	}
	norm := strings.ReplaceAll(clip, "\r\n", "\r")
	norm = strings.ReplaceAll(norm, "\n", "\r")
	a.writeTerminalBytes(tab, []byte(norm))
}

func termKeySequence(ev ui.InputEvent) (seq, action string, ok bool) {
	// Never intercept macOS Command shortcuts so Cmd+C/V/K/Q behave natively.
	if ev.Mods&ui.Super != 0 {
		return "", "", false
	}
	// Ctrl+Shift+C / Ctrl+Shift+V for Linux/Windows terminal clipboard.
	if ev.Mods&(ui.Ctrl|ui.Shift) == ui.Ctrl|ui.Shift && ev.Mods&ui.Alt == 0 {
		switch ev.Key {
		case ui.KeyV:
			return "", "paste", true
		case ui.KeyC:
			return "", "copy", true
		}
	}
	// Standard Ctrl+<key> control bytes.
	if ev.Mods&ui.Ctrl != 0 && ev.Mods&(ui.Alt|ui.Shift) == 0 {
		if ev.Key >= ui.KeyA && ev.Key <= ui.KeyZ {
			return string([]byte{byte(ev.Key - ui.KeyA + 1)}), "", true
		}
		switch ev.Key {
		case ui.KeyBracketLeft:
			return "\x1b", "", true
		case ui.KeyBackslash:
			return "\x1c", "", true
		case ui.KeyBracketRight:
			return "\x1d", "", true
		case ui.KeySpace:
			return "\x00", "", true
		}
	}
	// Alt word-navigation chords.
	if ev.Mods&ui.Alt != 0 && ev.Mods&ui.Ctrl == 0 {
		switch ev.Key {
		case ui.KeyB, ui.KeyLeft:
			return "\x1bb", "", true
		case ui.KeyF, ui.KeyRight:
			return "\x1bf", "", true
		case ui.KeyD:
			return "\x1bd", "", true
		case ui.KeyBackspace:
			return "\x1b\x7f", "", true
		}
	}
	if ev.Mods&ui.Ctrl != 0 {
		return "", "", false
	}
	switch ev.Key {
	case ui.KeyTab:
		if ev.Mods&ui.Shift != 0 {
			return "\x1b[Z", "", true
		}
		return "\t", "", true
	case ui.KeyEnter:
		return "\r", "", true
	case ui.KeyBackspace:
		return "\x7f", "", true
	case ui.KeyDelete:
		return "\x1b[3~", "", true
	case ui.KeyEscape:
		return "\x1b", "", true
	case ui.KeyUp:
		return "\x1b[A", "", true
	case ui.KeyDown:
		return "\x1b[B", "", true
	case ui.KeyRight:
		return "\x1b[C", "", true
	case ui.KeyLeft:
		return "\x1b[D", "", true
	case ui.KeyHome:
		return "\x1b[H", "", true
	case ui.KeyEnd:
		return "\x1b[F", "", true
	case ui.KeyPageUp:
		return "\x1b[5~", "", true
	case ui.KeyPageDown:
		return "\x1b[6~", "", true
	case ui.KeyInsert:
		return "\x1b[2~", "", true
	}
	return "", "", false
}

func termLineSpans(line kube.TermLine, fg ui.Color, showCursor bool, curCol int, focused bool) []ui.Span {
	if !showCursor {
		if len(line.Spans) == 0 {
			return []ui.Span{{Text: " ", Color: fg}}
		}
		out := make([]ui.Span, 0, len(line.Spans))
		for _, sp := range line.Spans {
			w := 400
			if sp.Bold {
				w = 600
			}
			out = append(out, ui.Span{Text: sp.Text, Color: termColorValue(sp, fg), Weight: w})
		}
		return out
	}

	cursorBg := ui.Hex("#4A443E")
	cursorFg := fg
	if focused {
		cursorBg = Accent
		cursorFg = ui.Hex("#1C1A18")
	}

	out := make([]ui.Span, 0, len(line.Spans)+2)
	col := 0
	placed := false
	for _, sp := range line.Spans {
		runes := []rune(sp.Text)
		w := 400
		if sp.Bold {
			w = 600
		}
		colVal := termColorValue(sp, fg)
		if !placed && curCol >= col && curCol < col+len(runes) {
			off := curCol - col
			if off > 0 {
				out = append(out, ui.Span{Text: string(runes[:off]), Color: colVal, Weight: w})
			}
			out = append(out, ui.Span{Text: string(runes[off : off+1]), Color: cursorFg, Background: cursorBg, Weight: w})
			if off+1 < len(runes) {
				out = append(out, ui.Span{Text: string(runes[off+1:]), Color: colVal, Weight: w})
			}
			placed = true
		} else {
			out = append(out, ui.Span{Text: sp.Text, Color: colVal, Weight: w})
		}
		col += len(runes)
	}
	if !placed {
		if curCol > col {
			out = append(out, ui.Span{Text: strings.Repeat(" ", curCol-col), Color: fg})
		}
		out = append(out, ui.Span{Text: " ", Color: cursorFg, Background: cursorBg})
	}
	return out
}

func clampFloat32(v, lo, hi float32) float32 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func termToolButton(c *ui.Context, key, icon, label string, fg, border ui.Color, onClick func()) ui.Element {
	b := ui.ButtonBase(c.Key(key)).Height(24).Padding(0, 8).Radius(6).Gap(5).Center().
		BorderWidth(1).BorderColor(border).Label(label).OnClick(onClick).Shrink(0)
	if b.Hovered() {
		b.Background(ui.Hex("#2F2B27"))
	}
	b.Children(func() {
		if icon != "" {
			ui.Icon(c, Icon(icon)).Size(12, 12).TextColor(fg).Shrink(0)
		}
		if label != "" {
			ui.Text(c, label).FontSize(11.5).TextColor(fg).SingleLine()
		}
	})
	return b
}

func termIconBtn(c *ui.Context, key, icon, label string, fg ui.Color, onClick func()) ui.Element {
	b := ui.ButtonBase(c.Key(key)).Size(24, 24).Radius(6).Center().Label(label).Tooltip(label).OnClick(onClick).Shrink(0)
	if b.Hovered() {
		b.Background(ui.Hex("#2F2B27"))
	}
	b.Children(func() {
		ui.Icon(c, Icon(icon)).Size(13, 13).TextColor(fg)
	})
	return b
}

func termColorValue(sp kube.TermSpan, fallback ui.Color) ui.Color {
	if sp.HasRGB {
		return ui.RGB(sp.RGB[0], sp.RGB[1], sp.RGB[2])
	}
	switch sp.Color {
	case kube.TermColorBlack:
		return ui.Hex("#6B645C")
	case kube.TermColorRed:
		return ui.Hex("#F87171")
	case kube.TermColorGreen:
		return ui.Hex("#4ADE80")
	case kube.TermColorYellow:
		return ui.Hex("#FBBF24")
	case kube.TermColorBlue:
		return ui.Hex("#60A5FA")
	case kube.TermColorMagenta:
		return ui.Hex("#C084FC")
	case kube.TermColorCyan:
		return ui.Hex("#22D3EE")
	case kube.TermColorWhite:
		return ui.Hex("#E7E2DC")
	case kube.TermColorBrightBlack:
		return ui.Hex("#8E867D")
	case kube.TermColorBrightRed:
		return ui.Hex("#FCA5A5")
	case kube.TermColorBrightGreen:
		return ui.Hex("#86EFAC")
	case kube.TermColorBrightYellow:
		return ui.Hex("#FDE68A")
	case kube.TermColorBrightBlue:
		return ui.Hex("#93C5FD")
	case kube.TermColorBrightMagenta:
		return ui.Hex("#D8B4FE")
	case kube.TermColorBrightCyan:
		return ui.Hex("#67E8F9")
	case kube.TermColorBrightWhite:
		return ui.Hex("#FFFFFF")
	default:
		return fallback
	}
}
