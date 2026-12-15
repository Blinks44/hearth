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

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/docker"
	"github.com/Blinks44/hearth/internal/kube"
	"github.com/Blinks44/hearth/internal/sshhost"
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
	sshSpec         *sshhost.ExecSpec
	buf             *termbuf.Buffer
	handle          termbuf.ExecHandle
	connecting      bool
	exited          bool
	err             error
	scroll          *ui.ScrollState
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
	searchField     ui.Element
	wantSearchFocus bool
	searchCache     struct {
		query  string
		bufRev uint64
		hits   []termSearchHit
		valid  bool
	}
}

func (tab *terminalTab) scrollState() *ui.ScrollState {
	if tab.scroll == nil {
		tab.scroll = ui.NewScrollState()
	}
	return tab.scroll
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
	drawerKey       string
	start           func(tab *terminalTab)
	formatErr       func(err error) string
	openExternal    func(tab *terminalTab)
	canOpenExternal func() bool
	onExpand        func()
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
		scroll:    ui.NewScrollState(),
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
		a.NotifyDrawers()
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
		a.NotifyDrawers()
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

type terminalTextClient struct {
	c          *ui.Context
	app        *App
	drawer     *terminalDrawerState
	tab        *terminalTab
	vp         *ui.Element
	caretRect  func() ui.Rect
	cellAt     func(x, y float32) (row, col int, inside bool)
	copyOutput func()
}

func (tc *terminalTextClient) InsertText(str string, _ bool, _, _ int) {
	if str == "" {
		return
	}
	tc.drawer.writeBytes(tc.tab, []byte(str))
	tc.app.NotifyDrawers()
}

func (tc *terminalTextClient) Compose(string, int, bool, int, int) {}
func (tc *terminalTextClient) EndComposition()                     {}

func (tc *terminalTextClient) TextInputState() ui.TextInputState {
	caret := tc.caretRect()
	if tc.vp != nil {
		box := tc.vp.Bounds()
		caret.X += box.X
		caret.Y += box.Y
	}
	return ui.TextInputState{Caret: caret, Multiline: true}
}

func (tc *terminalTextClient) Command(name string, run bool) bool {
	switch name {
	case "paste":
		if tc.tab.handle == nil {
			return false
		}
		if run {
			pasteIntoTerminal(tc.c, tc.drawer, tc.tab)
			tc.app.NotifyDrawers()
		}
		return true
	case "copy":
		if run {
			tc.copyOutput()
			tc.app.Notify()
		}
		return true
	}
	return false
}

func (tc *terminalTextClient) PointerCursor(x, y float32) s.CursorShape {
	if tc.c.Modifiers()&ui.Cmd != 0 {
		row, col, inside := tc.cellAt(x, y)
		if inside {
			lines := tc.tab.buf.Lines()
			if row >= 0 && row < len(lines) {
				if _, ok := termLinkAt(lines[row], col); ok {
					return s.CursorPointer
				}
			}
		}
	}
	return s.CursorText
}

func (tc *terminalTextClient) PrimarySelectionText() string {
	if !tc.tab.hasSelection() {
		return ""
	}
	return tc.tab.selectedText(tc.tab.buf.Lines())
}

func (a *App) renderTerminalDrawer(t *terminalDrawerState, cfg terminalDrawerConfig) {
	ui.Show(func() bool {
		a.readDrawers()
		if len(t.tabs) == 0 {
			t.focused = false
			return false
		}
		return true
	}, func() {
		a.renderTerminalDrawerOpen(t, cfg)
	})
}

func (a *App) renderTerminalDrawerOpen(t *terminalDrawerState, cfg terminalDrawerConfig) {
	c := ui.Current()
	sizeReader := c.Size()

	// Warm charcoal terminal surface matching Hearth design tokens.
	bg := logSurfaceBg
	barBg := logBarBg
	border := logBorderColor
	fg := logTextFg
	muted := logTextMuted

	if t.height <= 0 {
		t.height = termDefaultHeight
	}

	activeTab := func() *terminalTab {
		if len(t.tabs) == 0 {
			return nil
		}
		if t.active < 0 || t.active >= len(t.tabs) {
			t.active = 0
		}
		return t.tabs[t.active]
	}

	maxHeight := func() float32 {
		return max(float32(260), sizeReader.Get().Height*0.80)
	}
	drawerHeight := func() float32 {
		a.readDrawers()
		maxH := maxHeight()
		if t.collapsed {
			return termBarHeight + termGripHeight
		}
		h := t.height
		if h <= 0 {
			h = termDefaultHeight
		}
		return clampFloat32(h, termMinHeight, maxH)
	}

	dragging := ui.NewSignal(false)
	var dragStartY, dragStartH float32

	drawer := ui.Column().Key(cfg.drawerKey).Style(
		s.NoShrink(true),
		s.Background(bg),
		s.Height(drawerHeight),
	)
	drawer.Children(func() {
		// Top drag-to-resize edge with a centered visual handle.
		grip := ui.Row().Key("term-resize-grip").Group().Style(
			s.Height(termGripHeight),
			s.NoShrink(true),
			s.Align(s.Center),
			s.Justify(s.Center),
			s.Background(barBg),
			s.Cursor(s.CursorResizeNS),
			s.BorderWidth(1, 0, 0, 0),
			s.BorderColor(func() s.Color {
				if dragging.Get() {
					return Accent
				}
				return border
			}),
			s.Hover(s.BorderColor(Accent)),
		).KeepFocus().Label(locales.KubeTermResize()).OnPointer(func(ev ui.PointerEvent) {
			switch ev.Kind {
			case ui.PointerPress:
				if ev.Button != 0 {
					return
				}
				if ev.Clicks == 2 {
					dragging.Set(false)
					t.collapsed = false
					if cfg.onExpand != nil {
						cfg.onExpand()
					}
					t.height = termDefaultHeight
					a.NotifyDrawers()
					return
				}
				dragging.Set(true)
				dragStartY = ev.Window.Y
				if t.collapsed {
					dragStartH = termMinHeight
				} else {
					if t.height <= 0 {
						t.height = termDefaultHeight
					}
					dragStartH = t.height
				}
			case ui.PointerMove:
				if !dragging.Peek() {
					return
				}
				dy := ev.Window.Y - dragStartY
				if dy == 0 {
					return
				}
				maxH := max(float32(260), sizeReader.Get().Height*0.80)
				if t.collapsed {
					if dy < 0 {
						t.collapsed = false
						if cfg.onExpand != nil {
							cfg.onExpand()
						}
						t.height = clampFloat32(termMinHeight-dy, termMinHeight, maxH)
						dragStartY = ev.Window.Y
						dragStartH = t.height
						a.NotifyDrawers()
					}
				} else {
					t.height = clampFloat32(dragStartH-dy, termMinHeight, maxH)
					a.NotifyDrawers()
				}
			case ui.PointerRelease, ui.PointerCancel:
				dragging.Set(false)
			}
		})
		grip.Children(func() {
			ui.Box().Style(
				s.Width(36), s.Height(3), s.Radius(2),
				s.Background(func() s.Color {
					if dragging.Get() {
						return Accent
					}
					return s.Hex("#4A443E")
				}),
				s.GroupHover(s.Background(Accent)),
			)
		})

		// Top tab bar + toolbar.
		ui.Row().Style(s.Height(termBarHeight), s.Padding(0, 12), s.Gap(6), s.Align(s.Center), s.Background(barBg), s.BorderColor(border), s.NoShrink(true), s.BorderWidth(0, 0, 1, 0)).Children(func() {
			// Session tabs.
			ui.Row().Style(s.Gap(4), s.Align(s.Center), s.Grow(1), s.MinWidth(0), s.Overflow(s.Clip)).Children(func() {
				ui.Dynamic(func() {
					a.readDrawers()
					for i, tab := range t.tabs {
						idx := i
						curTab := tab
						isSel := idx == t.active
						dot := logStatusGreen
						if curTab.connecting {
							dot = logStatusAmber
						} else if curTab.err != nil {
							dot = logStatusRed
						} else if curTab.exited {
							dot = muted
						}
						pillBg := s.Transparent
						pillBorder := s.Transparent
						if isSel {
							pillBg = bg
							pillBorder = border
						}
						pill := ui.Row().Key("tab-"+curTab.id).Style(
							s.Height(26), s.Padding(0, 8), s.Gap(6), s.Align(s.Center),
							s.Radius(6), s.BorderWidth(1), s.MinWidth(0), s.MaxWidth(200),
							s.Background(pillBg), s.BorderColor(pillBorder),
						)
						pill.Children(func() {
							ui.Box().Style(s.Width(6), s.Height(6), s.Radius(3), s.Background(dot), s.NoShrink(true))
							labelBtn := ui.ButtonBase().Key("sel-" + curTab.id).Style(s.MinWidth(0)).Label(curTab.title).OnClick(func() {
								t.active = idx
								t.collapsed = false
								if cfg.onExpand != nil {
									cfg.onExpand()
								}
								curTab.wantFocus = true
								a.NotifyDrawers()
							})
							labelBtn.Children(func() {
								clipped(curTab.title).Style(s.Font(FontMono), s.FontSize(11.5), s.TextColor(fg))
							})
							closeBtn := ui.ButtonBase().Key("close-"+curTab.id).Style(
								s.Width(16), s.Height(16), s.Radius(4),
								s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
								s.Hover(s.Background(logHoverBg)),
							).Label(locales.KubeCloseDetails()).OnClick(func() {
								t.closeTab(idx)
								a.NotifyDrawers()
							})
							closeBtn.Children(func() {
								ui.Icon(Icon("x")).Style(s.Width(11), s.Height(11), s.TextColor(muted))
							})
						})
					}
				})
			})

			// Shell switcher (sh / bash / zsh).
			shellIdx := boundSignal(
				func() int {
					a.readDrawers()
					act := activeTab()
					if act == nil {
						return 0
					}
					sh := act.shell
					if sh == "" {
						sh = "sh"
					}
					if i := slices.Index(termShellChoices, sh); i >= 0 {
						return i
					}
					return 0
				},
				func(idx int) {
					act := activeTab()
					if act == nil || idx < 0 || idx >= len(termShellChoices) {
						return
					}
					sh := termShellChoices[idx]
					if act.shell != sh {
						act.shell = sh
						act.buf.Clear()
						cfg.start(act)
						a.NotifyDrawers()
					}
				},
			)
			shellSegs := make([]segment, len(termShellChoices))
			for i, sh := range termShellChoices {
				shellSegs[i] = segment{label: sh}
			}
			logDarkSegments("term-shell", shellIdx, shellSegs)

			// Quick signal buttons for mouse users.
			termToolButton("term-ctrl-c", "", "^C", muted, border, func() {
				if act := activeTab(); act != nil {
					t.writeBytes(act, []byte{0x03})
					act.wantFocus = true
					a.NotifyDrawers()
				}
			}).Disabled(func() bool {
				a.readDrawers()
				act := activeTab()
				return act == nil || act.handle == nil
			})
			termToolButton("term-ctrl-d", "", "^D", muted, border, func() {
				if act := activeTab(); act != nil {
					t.writeBytes(act, []byte{0x04})
					act.wantFocus = true
					a.NotifyDrawers()
				}
			}).Disabled(func() bool {
				a.readDrawers()
				act := activeTab()
				return act == nil || act.handle == nil
			})

			// External terminal pop-out.
			ui.Show(func() bool {
				a.readDrawers()
				a.readSnap()
				if cfg.canOpenExternal != nil {
					return cfg.canOpenExternal()
				}
				return cfg.openExternal != nil
			}, func() {
				consoleTooltip(termToolButton("term-ext", "arrow-up-right", locales.KubeTermExternal(), fg, border, func() {
					if act := activeTab(); act != nil && cfg.openExternal != nil {
						cfg.openExternal(act)
					}
				}), locales.KubeTermExternalTip())
			})

			ui.DynamicOn(func() bool {
				a.readDrawers()
				act := activeTab()
				return act != nil && act.searchOpen
			}, func(open bool) {
				searchBtnFg := muted
				if open {
					searchBtnFg = Accent
				}
				termIconBtn("term-search-toggle", "search", locales.KubeTermFindToggle(), searchBtnFg, func() {
					act := activeTab()
					if act == nil {
						return
					}
					if act.searchOpen {
						act.searchOpen = false
						act.wantFocus = true
					} else {
						act.searchOpen = true
						act.wantSearchFocus = true
					}
					a.NotifyDrawers()
				})
			})
			termIconBtn("term-copy", "copy", locales.KubeTermCopyOutput(), muted, func() {
				if act := activeTab(); act != nil {
					a.copyTerminalOutput(c.WriteClipboard, act, act.buf.Lines())
					a.Notify()
				}
			})
			termIconBtn("term-clear", "trash-2", locales.KubeTermClear(), muted, func() {
				if act := activeTab(); act != nil {
					act.buf.Clear()
					act.clearSelection()
					act.wantFocus = true
					a.NotifyDrawers()
				}
			})
			isTall := func() bool {
				a.readDrawers()
				return !t.collapsed && t.height >= termExpandedHeight-20
			}
			ui.DynamicOn(isTall, func(tall bool) {
				expIcon := "chevron-up"
				expLabel := locales.KubeTermExpand()
				if tall {
					expIcon = "chevron-down"
					expLabel = locales.KubeTermCollapse()
				}
				termIconBtn("term-expand", expIcon, expLabel, muted, func() {
					maxH := max(float32(260), sizeReader.Get().Height*0.80)
					if t.collapsed {
						t.collapsed = false
						if cfg.onExpand != nil {
							cfg.onExpand()
						}
						if act := activeTab(); act != nil {
							act.wantFocus = true
						}
					} else if t.height >= termExpandedHeight-20 {
						t.height = termDefaultHeight
					} else {
						t.height = min(maxH, termExpandedHeight)
					}
					a.NotifyDrawers()
				}).KeepFocus()
			})
			termIconBtn("term-close-all", "x", locales.KubeTermCloseAll(), muted, func() {
				t.closeAll()
				a.NotifyDrawers()
			})
		})

		ui.Show(func() bool {
			a.readDrawers()
			if t.collapsed {
				t.focused = false
				return false
			}
			return true
		}, func() {
			// Shortcuts to open/focus terminal search (Cmd+F on macOS, Ctrl+Shift+F everywhere).
			openSearch := func() {
				if act := activeTab(); act != nil {
					act.searchOpen = true
					act.wantSearchFocus = true
					a.NotifyDrawers()
				}
			}
			ui.Shortcut(ui.Super, ui.KeyF, openSearch)
			ui.Shortcut(ui.Ctrl|ui.Shift, ui.KeyF, openSearch)

			activeID := func() string {
				a.readDrawers()
				if act := activeTab(); act != nil {
					return act.id
				}
				return ""
			}
			ui.DynamicOn(activeID, func(_ string) {
				active := activeTab()
				if active == nil {
					return
				}
				a.renderTerminalActiveTab(t, active, cfg, drawerHeight)
			})
		})
	})
}

func (a *App) renderTerminalActiveTab(t *terminalDrawerState, active *terminalTab, cfg terminalDrawerConfig, drawerHeight func() float32) {
	c := ui.Current()
	sizeReader := c.Size()
	st := active.scrollState()

	bg := logSurfaceBg
	barBg := logBarBg
	border := logBorderColor
	fg := logTextFg
	muted := logTextMuted
	inputBg := logInputBg

	vpFocused := ui.NewSignal(false)
	searchFocused := ui.NewSignal(false)
	hoverLinkTip := ui.NewSignal("")
	blinkPhase := ui.NewSignal(0)
	var vpEl ui.Element

	effScrollYNow := func(renderLinesLen int) (effY, viewH float32) {
		bounds := vpEl.Bounds()
		viewH = bounds.H
		if viewH <= 0 {
			viewH = drawerHeight()
		}
		totalH := float32(renderLinesLen) * termLineHeight
		maxY := st.MaxY()
		effY = st.Y()
		if active.followEnd {
			if maxY > 0 {
				effY = maxY
			} else {
				effY = max(float32(0), totalH+16-viewH)
			}
		} else if maxY > 0 && effY > maxY {
			effY = maxY
		}
		return effY, viewH
	}

	jumpToSearchHit := func(idx int) {
		lines := active.buf.Lines()
		hits := active.cachedSearch(lines)
		if len(hits) == 0 {
			return
		}
		active.searchMatch = (idx%len(hits) + len(hits)) % len(hits)
		hit := hits[active.searchMatch]
		viewH := vpEl.Bounds().H
		if viewH <= 0 {
			viewH = drawerHeight()
		}
		targetY := float32(hit.line)*termLineHeight - viewH/2 + termLineHeight/2
		active.followEnd = false
		st.ScrollTo(0, max(float32(0), targetY))
		a.NotifyDrawers()
	}

	// Search bar (kept mounted while searchOpen is true; input bound to persistent signal).
	ui.Show(func() bool { a.readDrawers(); return active.searchOpen }, func() {
		querySig := boundSignal(
			func() string { a.readDrawers(); return active.searchQuery },
			func(v string) {
				active.searchQuery = v
				active.searchMatch = 0
				lines := active.buf.Lines()
				if hits := active.cachedSearch(lines); len(hits) > 0 {
					active.followEnd = false
					viewH := vpEl.Bounds().H
					if viewH <= 0 {
						viewH = drawerHeight()
					}
					st.ScrollTo(0, max(float32(0), float32(hits[0].line)*termLineHeight-viewH/3))
				}
				a.NotifyDrawers()
			},
		)

		ui.Effect(func() {
			a.readDrawers()
			if active.wantSearchFocus {
				active.wantSearchFocus = false
				active.searchField.Focus(ui.FocusOptions{PreventScroll: true})
			}
		})

		ui.Row().Key("term-search-bar-"+active.id).Style(
			s.Height(32), s.Padding(0, 12), s.Gap(6), s.Align(s.Center),
			s.Background(barBg), s.BorderColor(border), s.NoShrink(true), s.BorderWidth(0, 0, 1, 0),
		).Children(func() {
			box := ui.Row().Key("term-search-box-"+active.id).Style(
				s.Height(24), s.Width(220), s.Padding(0, 7), s.Gap(5), s.Radius(6),
				s.Align(s.Center), s.Background(inputBg), s.BorderWidth(1),
				s.BorderColor(func() s.Color {
					if searchFocused.Get() {
						return Accent
					}
					return border
				}),
				s.NoShrink(true),
			)
			box.Children(func() {
				ui.Icon(Icon("search")).Style(s.Width(12), s.Height(12), s.TextColor(logTextFaint), s.NoShrink(true))
				ui.TextInputBase(querySig).
					Placeholder(locales.KubeTermFind()).
					OnSubmit(func() { jumpToSearchHit(active.searchMatch + 1) }).
					Key("term-search-input-"+active.id).
					Ref(&active.searchField).
					AutoFocus().
					Style(
						s.Grow(1), s.MinWidth(0), s.FontSize(11.5),
						s.TextColor(fg), s.PlaceholderColor(logTextFaint),
						s.CaretColor(fg), s.SelectionColor(Accent.Alpha(0.35)),
					).
					OnFocus(func(in bool) {
						searchFocused.Set(in)
						t.focused = vpFocused.Peek() || in
					}).
					OnKey(func(k ui.KeyEvent) bool {
						if k.Key == ui.KeyEscape && k.Mods == 0 {
							active.searchOpen = false
							active.wantFocus = true
							a.NotifyDrawers()
							return true
						}
						return false
					})
				ui.Show(func() bool { return querySig.Get() != "" }, func() {
					clr := ui.ButtonBase().Key("term-search-clear").Style(
						s.Width(15), s.Height(15), s.Radius(8),
						s.Align(s.Center), s.Justify(s.Center),
						s.Hover(s.Background(logHoverBg)),
					).Label(locales.OpClose()).KeepFocus().OnClick(func() {
						querySig.Set("")
					})
					clr.Children(func() {
						ui.Icon(Icon("x")).Style(s.Width(10), s.Height(10), s.TextColor(muted))
					})
				})
			})
			ui.Show(func() bool { return strings.TrimSpace(querySig.Get()) != "" }, func() {
				matchCountText := func() string {
					a.readDrawers()
					hits := active.cachedSearch(active.buf.Lines())
					if len(hits) == 0 {
						return locales.KubeLogsNoMatches()
					}
					m := active.searchMatch
					if m < 0 || m >= len(hits) {
						m = 0
					}
					return locales.KubeLogsMatches(m+1, len(hits))
				}
				noHits := func() bool {
					a.readDrawers()
					return len(active.cachedSearch(active.buf.Lines())) == 0
				}
				ui.Text(matchCountText).Style(s.Font(FontMono), s.FontSize(11), s.TextColor(muted), s.NoShrink(true), s.SingleLine(true))
				termIconBtn("term-prev-match", "chevron-up", locales.KubeLogsPreviousMatch(), muted, func() {
					jumpToSearchHit(active.searchMatch - 1)
				}).Disabled(noHits)
				termIconBtn("term-next-match", "chevron-down", locales.KubeLogsNextMatch(), muted, func() {
					jumpToSearchHit(active.searchMatch + 1)
				}).Disabled(noHits)
			})
			ui.Box().Style(s.Grow(1), s.MinWidth(0), s.Height(1))
			termIconBtn("term-search-close", "x", locales.OpClose(), muted, func() {
				active.searchOpen = false
				active.wantFocus = true
				a.NotifyDrawers()
			})
		})
	})

	// Resize PTY whenever window size or drawer height changes.
	syncPTYSize := func() {
		bounds := vpEl.Bounds()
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
	}

	// Track scroll position to maintain followEnd and auto-scroll on output.
	ui.Effect(func() {
		a.readDrawers()
		_ = sizeReader.Get()
		syncPTYSize()
		if active.wantFocus {
			active.wantFocus = false
			vpEl.Focus(ui.FocusOptions{PreventScroll: true})
		}
		maxY := st.MaxY()
		curY := st.Y()
		if maxY > 0 {
			if curY < active.lastMaxY-6 {
				active.followEnd = false
			} else if curY >= maxY-6 {
				active.followEnd = true
			}
		}
		if active.followEnd {
			st.ScrollTo(0, math.MaxFloat32)
		}
		active.lastMaxY = maxY
	})

	// Cursor blink timer via c.After + ui.OnCleanup.
	ui.Effect(func() {
		a.readDrawers()
		focused := vpFocused.Get()
		showCursor := active.handle != nil && !active.exited && !active.connecting
		curCol, curLine := active.buf.Cursor()
		if curCol != t.lastCurCol || curLine != t.lastCurRow || t.blinkStart.IsZero() {
			t.blinkStart = c.Now()
			t.lastCurCol = curCol
			t.lastCurRow = curLine
		}
		if !showCursor || !focused || c.Preferences().ReduceMotion {
			return
		}
		_ = blinkPhase.Get()
		phase := max(time.Duration(0), c.Now().Sub(t.blinkStart))
		if phase >= termBlinkTimeout {
			return
		}
		delay := termBlinkPeriod - phase%termBlinkPeriod
		cancel := c.After(delay, func() {
			blinkPhase.Update(func(v int) int { return v + 1 })
		})
		ui.OnCleanup(cancel)
	})

	pointerCell := func(x, y float32) (row, col int, inside bool) {
		lines := active.buf.Lines()
		if len(lines) == 0 {
			return 0, 0, false
		}
		effY, _ := effScrollYNow(len(lines))
		rawRow := int(math.Floor(float64(y+effY-8) / float64(termLineHeight)))
		rawCol := int(math.Floor(float64(x-12) / float64(termCharWidth)))
		inBounds := rawRow >= 0 && rawRow < len(lines) && rawCol >= 0
		return clampInt(rawRow, 0, len(lines)-1), max(0, rawCol), inBounds
	}

	copyTerm := func() {
		a.copyTerminalOutput(c.WriteClipboard, active, active.buf.Lines())
	}

	client := &terminalTextClient{
		c:      c,
		app:    a,
		drawer: t,
		tab:    active,
		vp:     &vpEl,
		caretRect: func() ui.Rect {
			curCol, curLine := active.buf.Cursor()
			linesLen := len(active.buf.Lines())
			if curLine >= linesLen {
				linesLen = curLine + 1
			}
			effY, _ := effScrollYNow(linesLen)
			caretX := float32(12) + float32(curCol)*termCharWidth
			caretY := float32(8) + float32(curLine)*termLineHeight - effY
			return ui.Rect{X: caretX, Y: max(float32(0), caretY), W: 2, H: termLineHeight}
		},
		cellAt:     pointerCell,
		copyOutput: copyTerm,
	}

	// Interactive terminal output viewport + floating Jump to bottom overlay.
	ui.Column().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
		vp := ui.Column().Key("term-viewport-"+active.id).Ref(&vpEl).Style(
			s.Grow(1), s.MinHeight(0),
			s.Cursor(s.CursorText),
		).Focusable().AutoFocus().Label(locales.KubeTermOpen() + ": " + active.title).
			TextClient(client).
			OnFocus(func(in bool) {
				if in && !vpFocused.Peek() {
					t.blinkStart = c.Now()
				}
				vpFocused.Set(in)
				t.focused = in || searchFocused.Peek()
			}).
			OnHover(func(in bool) {
				if !in {
					if active.hoverLine != -1 || active.hoverLink.url != "" {
						active.hoverLine = -1
						active.hoverLink = termLinkSpan{}
						hoverLinkTip.Set("")
						a.NotifyDrawers()
					}
				}
			}).
			OnPointerMove(func(x, y float32) {
				if active.selecting {
					return
				}
				lines := active.buf.Lines()
				row, col, inside := pointerCell(x, y)
				newLine := -1
				var newLink termLinkSpan
				if inside && row < len(lines) {
					if link, ok := termLinkAt(lines[row], col); ok {
						newLine = row
						newLink = link
					}
				}
				if newLine != active.hoverLine || newLink != active.hoverLink {
					active.hoverLine = newLine
					active.hoverLink = newLink
					if newLink.url != "" {
						hoverLinkTip.Set(termOpenLinkHint(newLink.url))
					} else {
						hoverLinkTip.Set("")
					}
					a.NotifyDrawers()
				}
			}).
			OnPointer(func(ev ui.PointerEvent) {
				lines := active.buf.Lines()
				switch ev.Kind {
				case ui.PointerPress:
					if ev.Button != 0 {
						return
					}
					row, col, inside := pointerCell(ev.X, ev.Y)
					if ev.Mods&ui.Cmd != 0 && inside && row < len(lines) {
						if link, ok := termLinkAt(lines[row], col); ok {
							c.OpenURL(link.url)
							return
						}
					}
					vpEl.Focus(ui.FocusOptions{PreventScroll: true})
					if !inside || row >= len(lines) {
						active.clearSelection()
						a.NotifyDrawers()
						return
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
					a.NotifyDrawers()
				case ui.PointerMove:
					if !active.selecting {
						return
					}
					row, col, _ := pointerCell(ev.X, ev.Y)
					active.selHead = termPos{line: row, col: col}
					a.NotifyDrawers()
				case ui.PointerRelease:
					if ev.Button != 0 || !active.selecting {
						return
					}
					active.selecting = false
					active.hasSel = active.selAnchor != active.selHead
					a.NotifyDrawers()
				case ui.PointerCancel:
					if !active.selecting {
						return
					}
					active.selecting = false
					active.hasSel = false
					a.NotifyDrawers()
				}
			}).
			OnKey(func(ev ui.KeyEvent) bool {
				seq, action, ok := termKeySequence(ev)
				if !ok {
					return false
				}
				switch action {
				case "paste":
					pasteIntoTerminal(c, t, active)
					a.NotifyDrawers()
				case "copy":
					copyTerm()
					a.Notify()
				default:
					t.writeBytes(active, []byte(seq))
					a.NotifyDrawers()
				}
				return true
			})

		consoleTooltip(vp, hoverLinkTip)

		vp.Children(func() {
			ui.Show(func() bool {
				a.readDrawers()
				return active.connecting && len(active.buf.Lines()) == 0
			}, func() {
				ui.Column().Style(s.Grow(1), s.Padding(8, 12)).Children(func() {
					ui.Text(locales.KubeTermConnecting(active.title)).Style(s.Font(FontMono), s.FontSize(12), s.TextColor(muted))
				})
			}, func() {
				ui.ScrollView().Key("term-scroll-"+active.id).TrackScroll(st).Style(s.Grow(1), s.MinHeight(0)).Children(func() {
					ui.Column().Style(s.Padding(8, 12, 8, 12)).Children(func() {
						ui.Dynamic(func() {
							a.readDrawers()
							_ = blinkPhase.Get()
							focused := vpFocused.Get()
							_ = st.Y()
							_ = st.MaxY()
							_ = sizeReader.Get()
							syncPTYSize()

							lines := active.buf.Lines()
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

							var hitsByLine map[int][]termSearchHit
							activeHit := termSearchHit{line: -1}
							if len(searchHits) > 0 {
								hitsByLine = make(map[int][]termSearchHit)
								for _, h := range searchHits {
									hitsByLine[h.line] = append(hitsByLine[h.line], h)
								}
								activeHit = searchHits[active.searchMatch]
							}

							curCol, curLine := active.buf.Cursor()
							showCursor := active.handle != nil && !active.exited && !active.connecting
							drawCursor := showCursor
							if showCursor && focused && !c.Preferences().ReduceMotion {
								phase := max(time.Duration(0), c.Now().Sub(t.blinkStart))
								if phase < termBlinkTimeout {
									drawCursor = (phase/termBlinkPeriod)%2 == 0
								}
							}

							renderLines := lines
							if showCursor && curLine >= len(renderLines) {
								padded := make([]termbuf.Line, curLine+1)
								copy(padded, renderLines)
								renderLines = padded
							}

							effScrollY, viewH := effScrollYNow(len(renderLines))
							visStart := max(0, int(effScrollY/termLineHeight)-4)
							visEnd := min(len(renderLines), visStart+int(viewH/termLineHeight)+10)
							cmdHeld := c.Modifiers()&ui.Cmd != 0

							if visStart > 0 {
								ui.Box().Style(s.Height(float32(visStart)*termLineHeight), s.NoShrink(true))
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
								ui.Row().Style(s.Height(termLineHeight), s.Align(s.Center), s.Overflow(s.Clip), s.NoShrink(true)).Children(func() {
									ui.Spans(spans).Style(s.Font(FontMono), s.FontSize(12), s.FixedLineHeight(termLineHeight), s.TextColor(fg), s.NoWrap(true)).PreserveSpaces()
								})
							}
							if visEnd < len(renderLines) {
								ui.Box().Style(s.Height(float32(len(renderLines)-visEnd)*termLineHeight), s.NoShrink(true))
							}
						})
					})
				})
			})
		})

		ui.Show(func() bool {
			a.readDrawers()
			return !active.followEnd && st.MaxY() > 0
		}, func() {
			floatingJumpBottomBtn("term-jump-bottom", func() {
				active.followEnd = true
				st.ScrollTo(0, math.MaxFloat32)
				active.wantFocus = true
				a.NotifyDrawers()
			})
		})
	})

	ui.Dynamic(func() {
		a.readDrawers()
		if active.err != nil {
			errMsg := active.err.Error()
			if cfg.formatErr != nil {
				errMsg = cfg.formatErr(active.err)
			}
			ui.Row().Style(s.Gap(8), s.Padding(6, 12), s.Align(s.Center), s.Background(inputBg), s.BorderColor(border), s.NoShrink(true), s.BorderWidth(1, 0, 0, 0)).Children(func() {
				ui.Text(errMsg).Style(s.Font(FontMono), s.FontSize(11.5), s.TextColor(s.Hex("#F87171")), s.Grow(1), s.MinWidth(0))
				termToolButton("term-reconnect", "refresh-cw", locales.KubeTermReconnect(), fg, border, func() {
					cfg.start(active)
					a.NotifyDrawers()
				})
			})
		} else if active.exited {
			ui.Row().Style(s.Gap(8), s.Padding(6, 12), s.Align(s.Center), s.Background(inputBg), s.BorderColor(border), s.NoShrink(true), s.BorderWidth(1, 0, 0, 0)).Children(func() {
				ui.Text(locales.KubeTermExited()).Style(s.Font(FontMono), s.FontSize(11.5), s.TextColor(muted), s.Grow(1))
				termToolButton("term-reconnect", "refresh-cw", locales.KubeTermReconnect(), fg, border, func() {
					cfg.start(active)
					a.NotifyDrawers()
				})
			})
		}
	})
}

func pasteIntoTerminal(c *ui.Context, t *terminalDrawerState, tab *terminalTab) {
	clip := c.Clipboard().Text()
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

func termKeySequence(ev ui.KeyEvent) (seq, action string, ok bool) {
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

func termLineSpans(line termbuf.Line, fg s.Color, showCursor bool, curCol int, focused bool) []ui.Span {
	return termLineSpansEx(line, fg, s.Hex("#1C1A18"), termLineOverlay{
		showCursor: showCursor,
		curCol:     curCol,
		focused:    focused,
	})
}

func termLineSpansEx(line termbuf.Line, fg, bg s.Color, ov termLineOverlay) []ui.Span {
	links := termLineLinks(line)
	hasOverlay := ov.showCursor || ov.hasSel || len(ov.hits) > 0 || len(links) > 0

	if !hasOverlay {
		if len(line.Spans) == 0 {
			return []ui.Span{{Text: " ", Style: s.TextColor(fg)}}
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

	cursorBg := s.Hex("#4A443E")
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
		defaultFg := fg
		var extra []s.Attr

		// Apply link styling (subtle dotted underline, solid underline when Cmd-hovered).
		for _, l := range links {
			if a >= l.startCol && b <= l.endCol {
				if rs.base.Color == termbuf.ColorDefault && !rs.base.HasRGB && !rs.base.Reverse {
					defaultFg = logLinkColor
				}
				if ov.hoverLink.url != "" && a >= ov.hoverLink.startCol && b <= ov.hoverLink.endCol {
					extra = append(extra, s.Underline(true), s.DottedUnderline(false))
				} else if !sub.Underline {
					extra = append(extra, s.DottedUnderline(true))
				}
				break
			}
		}

		// Apply search match background.
		for _, h := range ov.hits {
			if a >= h.startCol && b <= h.endCol {
				if ov.activeHit.line == ov.lineIdx && ov.activeHit.startCol == h.startCol && ov.activeHit.endCol == h.endCol {
					extra = append(extra, s.Background(termSearchActiveBg))
				} else {
					extra = append(extra, s.Background(termSearchMatchBg))
				}
				break
			}
		}

		// Apply mouse selection background.
		if ov.hasSel && a >= ov.selStart && b <= ov.selEnd {
			extra = append(extra, s.Background(termSelectionBg))
		}

		// Apply cursor block (highest visual priority).
		if ov.showCursor && a == ov.curCol && b == ov.curCol+1 {
			extra = append(extra, s.TextColor(cursorFg), s.Background(cursorBg))
		}

		_, st := termSpanStyle(sub, defaultFg, bg)
		if len(extra) > 0 {
			st = s.Of(append([]s.Attr{st}, extra...)...)
		}
		out = append(out, ui.Span{Text: sub.Text, Style: st})
	}

	if ov.showCursor && ov.curCol >= totalRunes {
		if ov.curCol > totalRunes {
			out = append(out, ui.Span{Text: strings.Repeat(" ", ov.curCol-totalRunes), Style: s.TextColor(fg)})
		}
		out = append(out, ui.Span{Text: " ", Style: s.Of(s.TextColor(cursorFg), s.Background(cursorBg))})
	}
	if len(out) == 0 {
		return []ui.Span{{Text: " ", Style: s.TextColor(fg)}}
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

func termToolButton(key, icon, label string, fg, border s.Color, onClick func()) ui.Element {
	b := ui.ButtonBase().Key(key).Style(
		s.Height(24), s.Padding(0, 8), s.Radius(6), s.Gap(5),
		s.Align(s.Center), s.Justify(s.Center),
		s.BorderWidth(1), s.BorderColor(border), s.NoShrink(true),
		s.Hover(s.Background(s.Hex("#2F2B27"))),
		colorFade,
	).Label(label).OnClick(onClick)
	b.Children(func() {
		if icon != "" {
			ui.Icon(Icon(icon)).Style(s.Width(12), s.Height(12), s.TextColor(fg), s.NoShrink(true))
		}
		if label != "" {
			ui.Text(label).Style(s.FontSize(11.5), s.TextColor(fg), s.SingleLine(true))
		}
	})
	return b
}

func termIconBtn(key, icon, label string, fg s.Color, onClick func()) ui.Element {
	b := ui.ButtonBase().Key(key).Style(
		s.Width(24), s.Height(24), s.Radius(6),
		s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
		s.Hover(s.Background(s.Hex("#2F2B27"))),
		colorFade,
	).Label(label).OnClick(onClick)
	consoleTooltip(b, label)
	b.Children(func() {
		ui.Icon(Icon(icon)).Style(s.Width(13), s.Height(13), s.TextColor(fg))
	})
	return b
}
