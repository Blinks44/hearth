package ui

import (
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/docker"
	"github.com/Blinks44/hearth/internal/kube"
	"github.com/Blinks44/hearth/internal/termbuf"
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

type termPos struct {
	line int
	col  int
}

type termSearchHit struct {
	line     int
	startCol int
	endCol   int
}

type terminalTab struct {
	id              string
	key             string
	title           string
	shell           string
	kubeSpec        *kube.ExecSpec
	dockerSpec      *docker.ExecSpec
	buf             *termbuf.Buffer
	handle          termbuf.ExecHandle
	connecting      bool
	exited          bool
	err             error
	scroll          ui.ScrollState
	followEnd       bool
	lastMaxY        float32
	wantFocus       bool
	gen             uint64
	selAnchor       termPos
	selHead         termPos
	selecting       bool
	hasSel          bool
	hoverLine       int
	hoverLink       termLinkSpan
	searchOpen      bool
	searchQuery     string
	searchMatch     int
	searchField     ui.Handle
	wantSearchFocus bool
	searchCache     struct {
		query  string
		bufRev uint64
		hits   []termSearchHit
		valid  bool
	}
}

func (tab *terminalTab) cachedSearch(lines []termbuf.Line) []termSearchHit {
	q := strings.TrimSpace(tab.searchQuery)
	if q == "" {
		tab.searchCache.valid = false
		tab.searchCache.hits = nil
		return nil
	}
	rev := tab.buf.Revision()
	if tab.searchCache.valid && tab.searchCache.query == q && tab.searchCache.bufRev == rev {
		return tab.searchCache.hits
	}
	var hits []termSearchHit
	if compiled, err := compileHighlightRegexp(tab.searchQuery, false); err == nil && compiled != nil {
		hits = collectTermSearchHits(lines, compiled)
	}
	tab.searchCache.query = q
	tab.searchCache.bufRev = rev
	tab.searchCache.hits = hits
	tab.searchCache.valid = true
	return hits
}

func (tab *terminalTab) clearSelection() {
	tab.selecting = false
	tab.hasSel = false
	tab.selAnchor = termPos{}
	tab.selHead = termPos{}
}

func (tab *terminalTab) hasSelection() bool {
	return (tab.hasSel || tab.selecting) && tab.selAnchor != tab.selHead
}

func (tab *terminalTab) selectionBounds() (termPos, termPos, bool) {
	if !tab.hasSelection() {
		return termPos{}, termPos{}, false
	}
	a, b := tab.selAnchor, tab.selHead
	if a.line > b.line || (a.line == b.line && a.col > b.col) {
		a, b = b, a
	}
	return a, b, true
}

func (tab *terminalTab) lineSelectionRange(lineIdx int) (int, int, bool) {
	a, b, ok := tab.selectionBounds()
	if !ok || lineIdx < a.line || lineIdx > b.line {
		return 0, 0, false
	}
	if a.line == b.line {
		return a.col, b.col, true
	}
	switch lineIdx {
	case a.line:
		return a.col, math.MaxInt, true
	case b.line:
		return 0, b.col, true
	default:
		return 0, math.MaxInt, true
	}
}

func (tab *terminalTab) selectedText(lines []termbuf.Line) string {
	a, b, ok := tab.selectionBounds()
	if !ok || len(lines) == 0 {
		return ""
	}
	startLine := clampInt(a.line, 0, len(lines)-1)
	endLine := clampInt(b.line, 0, len(lines)-1)
	var sb strings.Builder
	for lineIdx := startLine; lineIdx <= endLine; lineIdx++ {
		if lineIdx > startLine {
			sb.WriteByte('\n')
		}
		runes := []rune(lines[lineIdx].Plain())
		c0, c1 := 0, len(runes)
		if lineIdx == startLine {
			c0 = clampInt(a.col, 0, len(runes))
		}
		if lineIdx == endLine {
			c1 = clampInt(b.col, 0, len(runes))
		}
		if c1 > c0 {
			sb.WriteString(string(runes[c0:c1]))
		}
	}
	return sb.String()
}

type terminalDrawerState struct {
	scope      string
	tabs       []*terminalTab
	active     int
	height     float32
	collapsed  bool
	focused    bool
	nextID     int
	blinkStart time.Time
	lastCurCol int
	lastCurRow int
}

type terminalDrawerConfig struct {
	drawerKey    string
	start        func(tab *terminalTab)
	formatErr    func(err error) string
	openExternal func(tab *terminalTab)
	onExpand     func()
}

func (t *terminalDrawerState) closeAll() {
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

func (t *terminalDrawerState) closeTab(index int) {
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
	t.tabs = slices.Delete(slices.Clone(t.tabs), index, index+1)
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

func (t *terminalDrawerState) writeBytes(tab *terminalTab, data []byte) {
	if tab == nil || tab.handle == nil || len(data) == 0 {
		return
	}
	_, _ = tab.handle.Write(data)
	tab.clearSelection()
	tab.followEnd = true
	t.blinkStart = time.Time{}
}

func (t *terminalDrawerState) hasOpenKey(key string) bool {
	if key == "" || len(t.tabs) == 0 {
		return false
	}
	return slices.ContainsFunc(t.tabs, func(tab *terminalTab) bool { return tab.key == key })
}

func (t *terminalDrawerState) openTab(scope, key, title, shell string, configure func(*terminalTab), start func(*terminalTab)) {
	t.scope = scope
	t.collapsed = false
	if t.height <= 0 {
		t.height = termDefaultHeight
	}
	for i, existing := range t.tabs {
		if existing.key == key {
			t.active = i
			existing.wantFocus = true
			if existing.exited || existing.err != nil {
				start(existing)
			}
			return
		}
	}
	t.nextID++
	if shell == "" {
		shell = "sh"
	}
	tab := &terminalTab{
		id:        "term-" + strconv.Itoa(t.nextID),
		key:       key,
		title:     title,
		shell:     shell,
		buf:       termbuf.New(termbuf.MaxLines),
		followEnd: true,
		wantFocus: true,
		hoverLine: -1,
	}
	if configure != nil {
		configure(tab)
	}
	t.tabs = append(t.tabs, tab)
	t.active = len(t.tabs) - 1
	start(tab)
}

func (a *App) beginTerminalTabSession(tab *terminalTab, start func(cols, rows uint16, onData func([]byte), onExit func(error)) (termbuf.ExecHandle, error)) {
	if tab == nil {
		return
	}
	var cols, rows uint16
	if tab.buf != nil {
		tab.buf.SetReplyHandler(nil)
		c, r := tab.buf.Size()
		if c > 0 && r > 0 {
			cols, rows = uint16(c), uint16(r)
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
	if tab.shell == "" {
		tab.shell = "sh"
	}
	handle, err := start(cols, rows, func(chunk []byte) {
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

func (a *App) copyTerminalOutput(write func(string), tab *terminalTab, lines []termbuf.Line) {
	if tab.hasSelection() {
		if sel := tab.selectedText(lines); sel != "" {
			write(sel)
			a.notice = locales.KubeTermSelectionCopied()
			return
		}
	}
	write(tab.buf.PlainText())
	a.notice = locales.KubeTermCopied()
}

func (a *App) renderTerminalDrawer(c *ui.Context, t *terminalDrawerState, cfg terminalDrawerConfig) {
	if len(t.tabs) == 0 {
		t.focused = false
		return
	}
	if t.active < 0 || t.active >= len(t.tabs) {
		t.active = 0
	}
	active := t.tabs[t.active]

	// Warm charcoal terminal surface matching Hearth design tokens.
	bg := logSurfaceBg
	barBg := logBarBg
	border := logBorderColor
	fg := logTextFg
	muted := logTextMuted
	inputBg := logInputBg

	_, winH := c.Size()
	maxH := max(float32(260), winH*0.80)
	if t.height <= 0 {
		t.height = termDefaultHeight
	}
	drawerH := clampFloat32(t.height, termMinHeight, maxH)
	if t.collapsed {
		drawerH = termBarHeight + termGripHeight
	}

	drawer := ui.Column(c.Key(cfg.drawerKey)).Shrink(0).Background(bg)
	drawer.Children(func() {
		// Top drag-to-resize edge with a centered visual handle.
		grip := ui.Row(c.Key("term-resize-grip")).Height(termGripHeight).Shrink(0).
			AlignItems(ui.Center).Justify(ui.Center).Background(barBg).
			Cursor(ui.CursorResizeNS).KeepFocus().Label(locales.KubeTermResize())
		_, dy, dragging := grip.Dragged()
		if dragging && dy != 0 {
			if t.collapsed && dy < 0 {
				t.collapsed = false
				if cfg.onExpand != nil {
					cfg.onExpand()
				}
				t.height = clampFloat32(termMinHeight-dy, termMinHeight, maxH)
			} else if !t.collapsed {
				t.height = clampFloat32(t.height-dy, termMinHeight, maxH)
			}
		}
		if grip.DoubleClicked() {
			t.collapsed = false
			if cfg.onExpand != nil {
				cfg.onExpand()
			}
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
			ui.Row(c).Gap(4).AlignItems(ui.Center).Grow(1).MinWidth(0).Clip().Children(func() {
				for i, tab := range t.tabs {
					idx := i
					isSel := idx == t.active
					dot := logStatusGreen
					if tab.connecting {
						dot = logStatusAmber
					} else if tab.err != nil {
						dot = logStatusRed
					} else if tab.exited {
						dot = muted
					}
					pill := ui.Row(c.Key("tab-"+tab.id)).Height(26).Padding(0, 8).Gap(6).AlignItems(ui.Center).Radius(6).
						BorderWidth(1).MinWidth(0).MaxWidth(200)
					if isSel {
						pill.Background(bg).BorderColor(border)
					} else {
						pill.Background(ui.Transparent).BorderColor(ui.Transparent)
					}
					pill.Children(func() {
						ui.Box(c).Size(6, 6).Radius(3).Background(dot).Shrink(0)
						labelBtn := ui.ButtonBase(c.Key("sel-" + tab.id)).MinWidth(0).Label(tab.title).OnClick(func() {
							t.active = idx
							t.collapsed = false
							if cfg.onExpand != nil {
								cfg.onExpand()
							}
							tab.wantFocus = true
						})
						labelBtn.Children(func() {
							clipped(c, tab.title).Font(FontMono).FontSize(11.5).TextColor(fg)
						})
						closeBtn := ui.ButtonBase(c.Key("close-"+tab.id)).Size(16, 16).Radius(4).Center().Shrink(0).
							Label(locales.KubeCloseDetails()).OnClick(func() { t.closeTab(idx) })
						closeBtn.Children(func() {
							ui.Icon(c, Icon("x")).Size(11, 11).TextColor(muted)
						})
					})
				}
			})

			// Shell switcher (sh / bash / zsh).
			shellBtn := active.shell
			if shellBtn == "" {
				shellBtn = "sh"
			}
			ui.Row(c).Gap(2).Padding(2).Radius(6).Background(inputBg).BorderWidth(1).BorderColor(border).Shrink(0).Children(func() {
				for _, sh := range termShellChoices {
					cur := shellBtn == sh
					b := ui.ButtonBase(c.Key("sh-"+sh)).Height(20).Padding(0, 6).Radius(4).Center().Label(sh).OnClick(func() {
						if active.shell != sh {
							active.shell = sh
							active.buf.Clear()
							cfg.start(active)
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
				t.writeBytes(active, []byte{0x03})
				active.wantFocus = true
			}).Disabled(active.handle == nil)
			termToolButton(c, "term-ctrl-d", "", "^D", muted, border, func() {
				t.writeBytes(active, []byte{0x04})
				active.wantFocus = true
			}).Disabled(active.handle == nil)

			// External terminal pop-out.
			if cfg.openExternal != nil {
				consoleTooltip(c, termToolButton(c, "term-ext", "arrow-up-right", locales.KubeTermExternal(), fg, border, func() {
					cfg.openExternal(active)
				}), locales.KubeTermExternalTip())
			}

			searchBtnFg := muted
			if active.searchOpen {
				searchBtnFg = Accent
			}
			termIconBtn(c, "term-search-toggle", "search", locales.KubeTermFindToggle(), searchBtnFg, func() {
				if active.searchOpen {
					active.searchOpen = false
					active.wantFocus = true
				} else {
					active.searchOpen = true
					active.wantSearchFocus = true
				}
			})
			termIconBtn(c, "term-copy", "copy", locales.KubeTermCopyOutput(), muted, func() {
				a.copyTerminalOutput(c.WriteClipboard, active, active.buf.Lines())
			})
			termIconBtn(c, "term-clear", "trash-2", locales.KubeTermClear(), muted, func() {
				active.buf.Clear()
				active.clearSelection()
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
					if cfg.onExpand != nil {
						cfg.onExpand()
					}
					active.wantFocus = true
				} else if isTall {
					t.height = termDefaultHeight
				} else {
					t.height = min(maxH, termExpandedHeight)
				}
			}).KeepFocus()
			termIconBtn(c, "term-close-all", "x", locales.KubeTermCloseAll(), muted, func() {
				t.closeAll()
			})
		})

		if t.collapsed {
			t.focused = false
			return
		}

		// Shortcuts to open/focus terminal search (Cmd+F on macOS, Ctrl+Shift+F everywhere).
		openSearch := func() {
			active.searchOpen = true
			active.wantSearchFocus = true
		}
		c.OnShortcut(ui.Super, ui.KeyF, openSearch)
		c.OnShortcut(ui.Ctrl|ui.Shift, ui.KeyF, openSearch)

		lines := active.buf.Lines()

		// Compute terminal search matches when search bar is open (cached by query + buffer revision).
		var searchHits []termSearchHit
		if active.searchOpen {
			searchHits = active.cachedSearch(lines)
		}
		if len(searchHits) == 0 {
			active.searchMatch = 0
		} else if active.searchMatch >= len(searchHits) {
			active.searchMatch = 0
		} else if active.searchMatch < 0 {
			active.searchMatch = len(searchHits) - 1
		}

		jumpToSearchHit := func(idx int, viewH float32) {
			if len(searchHits) == 0 {
				return
			}
			active.searchMatch = (idx%len(searchHits) + len(searchHits)) % len(searchHits)
			hit := searchHits[active.searchMatch]
			if viewH <= 0 {
				viewH = drawerH
			}
			targetY := float32(hit.line)*termLineHeight - viewH/2 + termLineHeight/2
			active.followEnd = false
			active.scroll.Y = max(float32(0), targetY)
		}

		if active.searchOpen {
			ui.Row(c.Key("term-search-bar-"+active.id)).Height(32).Padding(0, 12).Gap(6).AlignItems(ui.Center).
				Background(barBg).BorderWidth(0, 0, 1, 0).BorderColor(border).Shrink(0).Children(func() {
				box := ui.Row(c.Key("term-search-box-"+active.id)).Height(24).Width(220).Padding(0, 7).Gap(5).Radius(6).
					AlignItems(ui.Center).Background(inputBg).BorderWidth(1).BorderColor(border).Shrink(0)
				box.Children(func() {
					ui.Icon(c, Icon("search")).Size(12, 12).TextColor(logTextFaint).Shrink(0)
					in := ui.TextInputBase(c.Key("term-search-input-"+active.id), &active.searchQuery).Bind(&active.searchField).
						Grow(1).MinWidth(0).FontSize(11.5).TextColor(fg).
						Placeholder(locales.KubeTermFind()).PlaceholderColor(logTextFaint).
						CaretColor(fg).SelectionColor(Accent.Alpha(0.35)).
						OnChange(func() {
							active.searchMatch = 0
							if hits := active.cachedSearch(lines); len(hits) > 0 {
								active.followEnd = false
								active.scroll.Y = max(float32(0), float32(hits[0].line)*termLineHeight-drawerH/3)
							}
						}).OnSubmit(func() {
						jumpToSearchHit(active.searchMatch+1, drawerH)
					})
					if active.wantSearchFocus {
						active.searchField.Focus(c)
						if in.Focused() {
							active.wantSearchFocus = false
						}
					}
					if in.Focused() {
						box.BorderColor(Accent)
						c.OnShortcut(0, ui.KeyEscape, func() {
							active.searchOpen = false
							active.wantFocus = true
						})
					}
					if active.searchQuery != "" {
						clr := ui.ButtonBase(c.Key("term-search-clear")).Size(15, 15).Radius(8).Center().
							Label(locales.OpClose()).KeepFocus().OnClick(func() {
							active.searchQuery = ""
							active.searchMatch = 0
						})
						if clr.Hovered() {
							clr.Background(logHoverBg)
						}
						clr.Children(func() {
							ui.Icon(c, Icon("x")).Size(10, 10).TextColor(muted)
						})
					}
				})
				if strings.TrimSpace(active.searchQuery) != "" {
					count := locales.KubeLogsNoMatches()
					if len(searchHits) > 0 {
						count = locales.KubeLogsMatches(active.searchMatch+1, len(searchHits))
					}
					ui.Text(c, count).Font(FontMono).FontSize(11).TextColor(muted).Shrink(0).SingleLine()
					termIconBtn(c, "term-prev-match", "chevron-up", locales.KubeLogsPreviousMatch(), muted, func() {
						jumpToSearchHit(active.searchMatch-1, drawerH)
					}).Disabled(len(searchHits) == 0)
					termIconBtn(c, "term-next-match", "chevron-down", locales.KubeLogsNextMatch(), muted, func() {
						jumpToSearchHit(active.searchMatch+1, drawerH)
					}).Disabled(len(searchHits) == 0)
				}
				ui.Box(c).Grow(1).MinWidth(0).Height(1)
				termIconBtn(c, "term-search-close", "x", locales.OpClose(), muted, func() {
					active.searchOpen = false
					active.wantFocus = true
				})
			})
		}

		// Interactive terminal output viewport + floating Jump to bottom overlay.
		ui.Column(c).Grow(1).MinHeight(0).Children(func() {
			vp := ui.Column(c.Key("term-viewport-" + active.id)).Grow(1).MinHeight(0).
				Focusable().AutoFocus().Label(locales.KubeTermOpen() + ": " + active.title)
			if !vp.Hovered() {
				active.hoverLine = -1
				active.hoverLink = termLinkSpan{}
			}
			cmdHeld := c.Modifiers()&ui.Cmd != 0
			vpCursor := ui.CursorText
			if cmdHeld && active.hoverLine >= 0 && active.hoverLink.url != "" {
				vpCursor = ui.CursorPointer
			}
			vp.Cursor(vpCursor)
			if active.hoverLine >= 0 && active.hoverLink.url != "" {
				consoleTooltip(c, vp, termOpenLinkHint(active.hoverLink.url))
			}
			if active.wantFocus {
				vp.Focus(ui.FocusOptions{PreventScroll: true})
				if vp.Focused() {
					active.wantFocus = false
				}
			}
			wasFocused := t.focused
			focused := vp.Focused()
			t.focused = focused || active.searchField.Focused(c)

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

			renderLines := lines
			if showCursor && curLine >= len(renderLines) {
				padded := make([]termbuf.Line, curLine+1)
				copy(padded, renderLines)
				renderLines = padded
			}
			totalH := float32(len(renderLines)) * termLineHeight
			viewH := bounds.H
			if viewH <= 0 {
				viewH = drawerH
			}
			effScrollY := active.scroll.Y
			if active.followEnd {
				if active.scroll.MaxY > 0 {
					effScrollY = active.scroll.MaxY
				} else {
					effScrollY = max(0, totalH+16-viewH)
				}
			} else if active.scroll.MaxY > 0 && effScrollY > active.scroll.MaxY {
				effScrollY = active.scroll.MaxY
			}

			caretX := float32(12) + float32(curCol)*termCharWidth
			caretY := float32(8) + float32(curLine)*termLineHeight - effScrollY
			vp.TextCaret(ui.Rect{X: caretX, Y: max(float32(0), caretY), W: 2, H: termLineHeight})

			svc := c.Services()
			pointerCell := func(x, y float32) (row, col int, inside bool) {
				if len(lines) == 0 {
					return 0, 0, false
				}
				rawRow := int(math.Floor(float64(y+effScrollY-8) / float64(termLineHeight)))
				rawCol := int(math.Floor(float64(x-12) / float64(termCharWidth)))
				inBounds := rawRow >= 0 && rawRow < len(lines) && rawCol >= 0
				return clampInt(rawRow, 0, len(lines)-1), max(0, rawCol), inBounds
			}

			copyTerm := func() {
				a.copyTerminalOutput(svc.WriteClipboard, active, lines)
			}

			vp.HandleInput(func(ev ui.InputEvent) bool {
				switch ev.Kind {
				case ui.InputPointerDown:
					if ev.Button != 0 {
						return false
					}
					row, col, inside := pointerCell(ev.X, ev.Y)
					if ev.Mods&ui.Cmd != 0 && inside {
						if link, ok := termLinkAt(lines[row], col); ok {
							svc.OpenURL(link.url)
							return true
						}
					}
					active.wantFocus = true
					if !inside {
						active.clearSelection()
						return true
					}
					switch {
					case ev.Clicks >= 3:
						n := utf8.RuneCountInString(lines[row].Plain())
						active.selAnchor = termPos{line: row, col: 0}
						active.selHead = termPos{line: row, col: n}
						active.selecting = false
						active.hasSel = n > 0
					case ev.Clicks == 2:
						s0, s1 := termWordRange(lines[row].Plain(), col)
						active.selAnchor = termPos{line: row, col: s0}
						active.selHead = termPos{line: row, col: s1}
						active.selecting = false
						active.hasSel = s1 > s0
					default:
						active.selAnchor = termPos{line: row, col: col}
						active.selHead = termPos{line: row, col: col}
						active.selecting = true
						active.hasSel = false
					}
					return true
				case ui.InputPointerMove:
					row, col, inside := pointerCell(ev.X, ev.Y)
					if active.selecting {
						active.selHead = termPos{line: row, col: col}
						return true
					}
					newLine := -1
					var newLink termLinkSpan
					if inside {
						if link, ok := termLinkAt(lines[row], col); ok {
							newLine = row
							newLink = link
						}
					}
					if newLine != active.hoverLine || newLink != active.hoverLink {
						active.hoverLine = newLine
						active.hoverLink = newLink
						return true
					}
					return false
				case ui.InputPointerUp:
					if ev.Button != 0 || !active.selecting {
						return false
					}
					active.selecting = false
					active.hasSel = !ev.Canceled && active.selAnchor != active.selHead
					return true
				case ui.InputText:
					if ev.Text == "" {
						return false
					}
					t.writeBytes(active, []byte(ev.Text))
					return true
				case ui.InputCommand:
					switch ev.Text {
					case "paste":
						pasteIntoTerminal(svc, t, active)
						return true
					case "copy":
						copyTerm()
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
						pasteIntoTerminal(svc, t, active)
					case "copy":
						copyTerm()
					default:
						t.writeBytes(active, []byte(seq))
					}
					return true
				}
				return false
			})

			// Index search hits by line for O(1) lookup while rendering visible rows.
			var hitsByLine map[int][]termSearchHit
			activeHit := termSearchHit{line: -1}
			if len(searchHits) > 0 {
				hitsByLine = make(map[int][]termSearchHit)
				for _, h := range searchHits {
					hitsByLine[h.line] = append(hitsByLine[h.line], h)
				}
				activeHit = searchHits[active.searchMatch]
			}

			vp.Children(func() {
				if active.connecting && len(lines) == 0 {
					ui.Column(c).Grow(1).Padding(8, 12).Children(func() {
						ui.Text(c, locales.KubeTermConnecting(active.title)).Font(FontMono).FontSize(12).TextColor(muted)
					})
					return
				}
				ui.Scroll(c.Key("term-scroll-" + active.id)).TrackScroll(&active.scroll).Grow(1).MinHeight(0).Children(func() {
					ui.Column(c).Padding(8, 12, 8, 12).Children(func() {
						visStart := max(0, int(effScrollY/termLineHeight)-4)
						visEnd := min(len(renderLines), visStart+int(viewH/termLineHeight)+10)
						if visStart > 0 {
							ui.Box(c).Height(float32(visStart) * termLineHeight).Shrink(0)
						}
						for i := visStart; i < visEnd; i++ {
							selStart, selEnd, hasSel := active.lineSelectionRange(i)
							var hoverLink termLinkSpan
							if cmdHeld && active.hoverLine == i {
								hoverLink = active.hoverLink
							}
							ov := termLineOverlay{
								showCursor: drawCursor && i == curLine,
								curCol:     curCol,
								focused:    focused,
								hasSel:     hasSel,
								selStart:   selStart,
								selEnd:     selEnd,
								hits:       hitsByLine[i],
								activeHit:  activeHit,
								lineIdx:    i,
								hoverLink:  hoverLink,
							}
							spans := termLineSpansEx(renderLines[i], fg, bg, ov)
							ui.Row(c).Height(termLineHeight).AlignItems(ui.Center).Clip().Shrink(0).Children(func() {
								ui.RichText(c, spans...).Font(FontMono).FontSize(12).FixedLineHeight(termLineHeight).TextColor(fg).NoWrap().PreserveSpaces()
							})
						}
						if visEnd < len(renderLines) {
							ui.Box(c).Height(float32(len(renderLines)-visEnd) * termLineHeight).Shrink(0)
						}
					})
				})
			})
			if !active.followEnd && active.scroll.MaxY > 0 {
				floatingJumpBottomBtn(c, "term-jump-bottom", func() {
					active.followEnd = true
					active.scroll.Y = math.MaxFloat32
					active.wantFocus = true
				})
			}
		})

		if active.err != nil {
			errMsg := active.err.Error()
			if cfg.formatErr != nil {
				errMsg = cfg.formatErr(active.err)
			}
			ui.Row(c).Gap(8).Padding(6, 12).AlignItems(ui.Center).Background(inputBg).
				BorderWidth(1, 0, 0, 0).BorderColor(border).Shrink(0).Children(func() {
				ui.Text(c, errMsg).Font(FontMono).FontSize(11.5).TextColor(ui.Hex("#F87171")).Wrap().Grow(1).MinWidth(0)
				termToolButton(c, "term-reconnect", "refresh-cw", locales.KubeTermReconnect(), fg, border, func() {
					cfg.start(active)
				})
			})
		} else if active.exited {
			ui.Row(c).Gap(8).Padding(6, 12).AlignItems(ui.Center).Background(inputBg).
				BorderWidth(1, 0, 0, 0).BorderColor(border).Shrink(0).Children(func() {
				ui.Text(c, locales.KubeTermExited()).Font(FontMono).FontSize(11.5).TextColor(muted).Grow(1)
				termToolButton(c, "term-reconnect", "refresh-cw", locales.KubeTermReconnect(), fg, border, func() {
					cfg.start(active)
				})
			})
		}
	})
}

func pasteIntoTerminal(svc ui.Services, t *terminalDrawerState, tab *terminalTab) {
	clip := svc.ReadClipboard()
	if clip == "" {
		return
	}
	norm := strings.ReplaceAll(clip, "\r\n", "\r")
	norm = strings.ReplaceAll(norm, "\n", "\r")
	t.writeBytes(tab, []byte(norm))
}

func collectTermSearchHits(lines []termbuf.Line, re *regexp.Regexp) []termSearchHit {
	if re == nil {
		return nil
	}
	var out []termSearchHit
	for i, l := range lines {
		for _, r := range findHighlightRuneRanges(l.Plain(), re) {
			out = append(out, termSearchHit{line: i, startCol: r[0], endCol: r[1]})
		}
	}
	return out
}

func termWordRange(plain string, col int) (int, int) {
	runes := []rune(plain)
	if len(runes) == 0 {
		return 0, 0
	}
	col = clampInt(col, 0, len(runes)-1)
	isWord := func(r rune) bool {
		return !unicode.IsSpace(r) && !strings.ContainsRune(`"'()[]{}<>,;`, r)
	}
	if !isWord(runes[col]) {
		return col, col + 1
	}
	start, end := col, col+1
	for start > 0 && isWord(runes[start-1]) {
		start--
	}
	for end < len(runes) && isWord(runes[end]) {
		end++
	}
	return start, end
}

func termKeySequence(ev ui.InputEvent) (seq, action string, ok bool) {
	// Never intercept macOS Command shortcuts so Cmd+C/V/F/K/Q behave natively.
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

type termLineOverlay struct {
	showCursor bool
	curCol     int
	focused    bool
	hasSel     bool
	selStart   int
	selEnd     int
	hits       []termSearchHit
	activeHit  termSearchHit
	lineIdx    int
	hoverLink  termLinkSpan
}

func termLineSpans(line termbuf.Line, fg ui.Color, showCursor bool, curCol int, focused bool) []ui.Span {
	return termLineSpansEx(line, fg, ui.Hex("#1C1A18"), termLineOverlay{
		showCursor: showCursor,
		curCol:     curCol,
		focused:    focused,
	})
}

func termLineSpansEx(line termbuf.Line, fg, bg ui.Color, ov termLineOverlay) []ui.Span {
	links := termLineLinks(line)
	hasOverlay := ov.showCursor || ov.hasSel || len(ov.hits) > 0 || len(links) > 0

	if !hasOverlay {
		if len(line.Spans) == 0 {
			return []ui.Span{{Text: " ", Color: fg}}
		}
		out := make([]ui.Span, 0, len(line.Spans))
		for _, sp := range line.Spans {
			out = append(out, termSpanToUI(sp, fg, bg))
		}
		return out
	}

	// Flatten spans into rune slices and collect all rune-column cut points.
	type runeSpan struct {
		start int
		end   int
		runes []rune
		base  termbuf.Span
	}
	rSpans := make([]runeSpan, 0, len(line.Spans))
	totalRunes := 0
	for _, sp := range line.Spans {
		r := []rune(sp.Text)
		if len(r) == 0 {
			continue
		}
		rSpans = append(rSpans, runeSpan{start: totalRunes, end: totalRunes + len(r), runes: r, base: sp})
		totalRunes += len(r)
	}

	cuts := make([]int, 0, len(rSpans)*2+len(links)*2+len(ov.hits)*2+6)
	cuts = append(cuts, 0, totalRunes)
	for _, rs := range rSpans {
		cuts = append(cuts, rs.start, rs.end)
	}
	for _, l := range links {
		cuts = append(cuts, l.startCol, l.endCol)
	}
	for _, h := range ov.hits {
		cuts = append(cuts, h.startCol, h.endCol)
	}
	if ov.hasSel {
		s0 := clampInt(ov.selStart, 0, totalRunes)
		s1 := clampInt(ov.selEnd, 0, totalRunes)
		cuts = append(cuts, s0, s1)
	}
	if ov.showCursor && ov.curCol >= 0 && ov.curCol < totalRunes {
		cuts = append(cuts, ov.curCol, ov.curCol+1)
	}
	cuts = uniqueSortedInts(cuts, totalRunes)

	cursorBg := ui.Hex("#4A443E")
	cursorFg := fg
	if ov.focused {
		cursorBg = Accent
		cursorFg = bg
	}

	out := make([]ui.Span, 0, len(cuts)+2)
	spanIdx := 0
	for i := 0; i+1 < len(cuts); i++ {
		a, b := cuts[i], cuts[i+1]
		if b <= a {
			continue
		}
		for spanIdx < len(rSpans) && rSpans[spanIdx].end <= a {
			spanIdx++
		}
		if spanIdx >= len(rSpans) {
			break
		}
		rs := rSpans[spanIdx]
		sub := rs.base
		sub.Text = string(rs.runes[a-rs.start : b-rs.start])
		uiSp := termSpanToUI(sub, fg, bg)

		// Apply link styling (subtle dotted underline, solid underline when Cmd-hovered).
		for _, l := range links {
			if a >= l.startCol && b <= l.endCol {
				if rs.base.Color == termbuf.ColorDefault && !rs.base.HasRGB && !rs.base.Reverse {
					uiSp.Color = logLinkColor
				}
				if ov.hoverLink.url != "" && a >= ov.hoverLink.startCol && b <= ov.hoverLink.endCol {
					uiSp.Underline = true
					uiSp.DottedUnderline = false
				} else if !uiSp.Underline {
					uiSp.DottedUnderline = true
				}
				break
			}
		}

		// Apply search match background.
		for _, h := range ov.hits {
			if a >= h.startCol && b <= h.endCol {
				if ov.activeHit.line == ov.lineIdx && ov.activeHit.startCol == h.startCol && ov.activeHit.endCol == h.endCol {
					uiSp.Background = termSearchActiveBg
				} else {
					uiSp.Background = termSearchMatchBg
				}
				break
			}
		}

		// Apply mouse selection background.
		if ov.hasSel && a >= ov.selStart && b <= ov.selEnd {
			uiSp.Background = termSelectionBg
		}

		// Apply cursor block (highest visual priority).
		if ov.showCursor && a == ov.curCol && b == ov.curCol+1 {
			uiSp.Color = cursorFg
			uiSp.Background = cursorBg
		}

		out = append(out, uiSp)
	}

	if ov.showCursor && ov.curCol >= totalRunes {
		if ov.curCol > totalRunes {
			out = append(out, ui.Span{Text: strings.Repeat(" ", ov.curCol-totalRunes), Color: fg})
		}
		out = append(out, ui.Span{Text: " ", Color: cursorFg, Background: cursorBg})
	}
	if len(out) == 0 {
		return []ui.Span{{Text: " ", Color: fg}}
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
	b := ui.ButtonBase(c.Key(key)).Size(24, 24).Radius(6).Center().Label(label).OnClick(onClick).Shrink(0)
	consoleTooltip(c, b, label)
	if b.Hovered() {
		b.Background(ui.Hex("#2F2B27"))
	}
	b.Children(func() {
		ui.Icon(c, Icon(icon)).Size(13, 13).TextColor(fg)
	})
	return b
}
