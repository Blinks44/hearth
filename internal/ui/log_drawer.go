package ui

import (
	"fmt"
	"hash/fnv"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/kube"
	"github.com/Blinks44/hearth/locales"
)

const (
	logDrawerDefaultHeight float32 = 340
	logDrawerMinHeight     float32 = 160
	logDrawerBarHeight     float32 = 34
	logDrawerGripHeight    float32 = 10
)

// Warm charcoal console palette matching terminal_drawer.go.
var (
	logSurfaceBg     = ui.Hex("#1C1A18")
	logBarBg         = ui.Hex("#24211E")
	logBorderColor   = ui.Hex("#34302C")
	logInputBg       = ui.Hex("#151311")
	logHoverBg       = ui.Hex("#2F2B27")
	logTextFg        = ui.Hex("#F3EFEA")
	logTextMuted     = ui.Hex("#A59E96")
	logTextFaint     = ui.Hex("#756F68")
	logStatusGreen   = ui.Hex("#4ADE80")
	logStatusAmber   = ui.Hex("#FBBF24")
	logStatusRed     = ui.Hex("#F87171")
	logStatusBlue    = ui.Hex("#60A5FA")
	logStatusGray    = ui.Hex("#9CA3AF")
	logWarnRowBg     = ui.Hex("#FBBF24").Alpha(0.11)
	logErrorRowBg    = ui.Hex("#F87171").Alpha(0.13)
	logWarnChipBg    = ui.Hex("#FBBF24").Alpha(0.16)
	logErrorChipBg   = ui.Hex("#F87171").Alpha(0.18)
	logInfoChipBg    = ui.Hex("#60A5FA").Alpha(0.16)
	logDebugChipBg   = ui.Hex("#9CA3AF").Alpha(0.16)
	logAccentChipBg  = Accent.Alpha(0.20)
	logTooltipBg     = ui.Hex("#302C28")
	logTooltipBorder = ui.Hex("#524B44")
	logPrefixColors  = []ui.Color{
		ui.Hex("#60A5FA"),
		ui.Hex("#4ADE80"),
		ui.Hex("#C084FC"),
		ui.Hex("#22D3EE"),
		ui.Hex("#FBBF24"),
		ui.Hex("#FB923C"),
	}
)

// consoleTooltip attaches a tooltip styled for the dark charcoal console and
// terminal drawers. Standard Element.Tooltip uses Theme.Inverse (#1D1B18 in
// Light mode), which nearly matches logSurfaceBg (#1C1A18) with no border.
func consoleTooltip(c *ui.Context, anchor ui.Element, s string) ui.Element {
	if s == "" {
		return anchor
	}
	anchor.Description(s)
	t := c.Theme()
	ui.TooltipBase(c, anchor, func(tip ui.Element) {
		tip.MaxWidth(t.Space(80)).Padding(t.Space(1.25), t.Space(2)).Radius(t.Space(1.25)).
			Background(logTooltipBg).BorderWidth(1).BorderColor(logTooltipBorder).
			TextColor(logTextFg).FontSize(t.FontSize-1).
			Shadow(0, 4, 14, 0, ui.RGBA(0, 0, 0, 0.45))
		tip.Children(func() { ui.Text(c, s).TextColor(logTextFg).FontSize(t.FontSize - 1) })
		tip.AttachTo(anchor, ui.AnchorTop, ui.AnchorBottom).Margin(0, 0, t.Space(1.5), 0)
	})
	return anchor
}

type logDrawerState struct {
	height    float32
	collapsed bool
}

type logDrawerConfig struct {
	drawerKey    string
	title        string
	subtitle     string
	statusDot    ui.Color
	statusChip   func()
	extraActions func()
	controls     func()
	headStrip    func()
	body         func()
	closeLabel   string
	onExpand     func()
	onClose      func()
	log          *logView
	exportName   string
}

func logPrefixColor(name string) ui.Color {
	h := fnv.New32a()
	_, _ = h.Write([]byte(name))
	return logPrefixColors[int(h.Sum32())%len(logPrefixColors)]
}

func (a *App) renderLogDrawer(c *ui.Context, st *logDrawerState, cfg logDrawerConfig) {
	_, winH := c.Size()
	maxH := max(float32(300), winH*0.80)
	if st.height <= 0 {
		st.height = logDrawerDefaultHeight
	}
	drawerH := clampFloat32(st.height, logDrawerMinHeight, maxH)
	if st.collapsed {
		drawerH = logDrawerBarHeight + logDrawerGripHeight
	}

	drawer := ui.Column(c.Key(cfg.drawerKey)).Shrink(0).Background(logSurfaceBg)
	drawer.Children(func() {
		// Top drag-to-resize edge matching terminal_drawer.go.
		grip := ui.Row(c.Key("log-resize-grip")).Height(logDrawerGripHeight).Shrink(0).
			AlignItems(ui.Center).Justify(ui.Center).Background(logBarBg).
			Cursor(ui.CursorResizeNS).KeepFocus().Label(locales.LogDrawerResize())
		_, dy, dragging := grip.Dragged()
		if dragging && dy != 0 {
			if st.collapsed && dy < 0 {
				st.collapsed = false
				if cfg.onExpand != nil {
					cfg.onExpand()
				}
				st.height = clampFloat32(logDrawerMinHeight-dy, logDrawerMinHeight, maxH)
			} else if !st.collapsed {
				st.height = clampFloat32(st.height-dy, logDrawerMinHeight, maxH)
			}
		}
		if grip.DoubleClicked() {
			st.collapsed = false
			if cfg.onExpand != nil {
				cfg.onExpand()
			}
			st.height = logDrawerDefaultHeight
		}
		drawerH = clampFloat32(st.height, logDrawerMinHeight, maxH)
		if st.collapsed {
			drawerH = logDrawerBarHeight + logDrawerGripHeight
		}
		drawer.Height(drawerH)

		lineColor := logBorderColor
		pillColor := ui.Hex("#4A443E")
		if grip.Hovered() || dragging {
			lineColor = Accent
			pillColor = Accent
		}
		grip.BorderWidth(1, 0, 0, 0).BorderColor(lineColor).Children(func() {
			ui.Box(c).Size(36, 3).Radius(2).Background(pillColor)
		})

		// Top header bar: status dot, title, logs tag, optional status/actions, copy/save, expand, close.
		ui.Row(c).Height(logDrawerBarHeight).Padding(0, 12).Gap(8).AlignItems(ui.Center).Background(logBarBg).
			BorderWidth(0, 0, 1, 0).BorderColor(logBorderColor).Shrink(0).Children(func() {
			titleBtn := ui.ButtonBase(c.Key("log-drawer-title")).Height(26).Padding(0, 6).Radius(6).
				AlignItems(ui.Center).Gap(7).MinWidth(0).Shrink(1).Label(cfg.title).OnClick(func() {
				if st.collapsed {
					st.collapsed = false
					if cfg.onExpand != nil {
						cfg.onExpand()
					}
				}
			})
			if st.collapsed && titleBtn.Hovered() {
				titleBtn.Background(logHoverBg)
			}
			titleBtn.Children(func() {
				dot := cfg.statusDot
				if dot == (ui.Color{}) {
					dot = logStatusGreen
				}
				ui.Box(c).Size(6, 6).Radius(3).Background(dot).Shrink(0)
				ui.Icon(c, Icon("scroll-text")).Size(13, 13).TextColor(logTextMuted).Shrink(0)
				clipped(c, cfg.title).Font(FontMono).FontSize(12).FontWeight(600).TextColor(logTextFg).MinWidth(0).Shrink(1)
			})
			logDarkTag(c, locales.KubeLogsTag(), logInputBg, logTextMuted)
			if cfg.subtitle != "" && !narrow(c) {
				clipped(c, cfg.subtitle).Font(FontMono).FontSize(11).TextColor(logTextFaint).MaxWidth(280).MinWidth(0).Shrink(1)
			}
			if cfg.statusChip != nil {
				cfg.statusChip()
			}
			ui.Box(c).Grow(1).MinWidth(0).Height(1)
			if cfg.extraActions != nil {
				cfg.extraActions()
			}
			if cfg.log != nil {
				a.logDarkActions(c, cfg.log, cfg.exportName)
			}
			tallTarget := maxH
			isTall := !st.collapsed && st.height >= tallTarget-24
			expIcon := "chevron-up"
			expLabel := locales.LogDrawerExpand()
			if isTall {
				expIcon = "chevron-down"
				expLabel = locales.LogDrawerCollapse()
			}
			termIconBtn(c, "log-expand", expIcon, expLabel, logTextMuted, func() {
				if st.collapsed {
					st.collapsed = false
					if cfg.onExpand != nil {
						cfg.onExpand()
					}
				} else if isTall {
					st.height = logDrawerDefaultHeight
				} else {
					st.height = tallTarget
				}
			}).KeepFocus()
			closeLabel := cfg.closeLabel
			if closeLabel == "" {
				closeLabel = locales.OpClose()
			}
			termIconBtn(c, "log-close", "x", closeLabel, logTextMuted, cfg.onClose)
		})

		if st.collapsed {
			return
		}

		// Controls toolbar (selectors, period, search, toggles, level filters).
		if cfg.controls != nil {
			ui.Column(c).Padding(5, 12).Gap(5).Background(logBarBg).
				BorderWidth(0, 0, 1, 0).BorderColor(logBorderColor).Shrink(0).Children(func() {
				cfg.controls()
			})
		}

		if cfg.headStrip != nil {
			cfg.headStrip()
		}

		if cfg.body != nil {
			cfg.body()
		}
	})
}

func logDarkTag(c *ui.Context, text string, bg, fg ui.Color) ui.Element {
	return ui.Box(c).Padding(2, 7).Radius(5).Background(bg).BorderWidth(1).BorderColor(logBorderColor).Shrink(0).Children(func() {
		ui.Text(c, text).Font(FontMono).FontSize(10.5).FontWeight(500).TextColor(fg).SingleLine()
	})
}

func logDarkChip(c *ui.Context, dot, bg, fg ui.Color, text string) ui.Element {
	return ui.Row(c).Height(22).Padding(0, 8).Radius(11).Gap(5).AlignItems(ui.Center).Background(bg).Shrink(0).Children(func() {
		ui.Box(c).Size(6, 6).Radius(3).Background(dot).Shrink(0)
		ui.Text(c, text).FontSize(11).FontWeight(500).TextColor(fg).SingleLine()
	})
}

func logDarkSelect(c *ui.Context, key, label, value string) ui.Element {
	b := ui.ButtonBase(c.Key(key)).Height(24).Padding(0, 8).Radius(6).AlignItems(ui.Center).Gap(5).
		Background(logInputBg).BorderWidth(1).BorderColor(logBorderColor).
		Label(strings.TrimSpace(label + " " + value)).Shrink(0)
	if b.Hovered() {
		b.Background(logHoverBg)
	}
	return b.Children(func() {
		if label != "" {
			ui.Text(c, label).FontSize(11.5).TextColor(logTextFaint).SingleLine()
		}
		clipped(c, value).FontSize(11.5).FontWeight(500).TextColor(logTextFg).MaxWidth(170)
		ui.Icon(c, Icon("chevron-down")).Size(11, 11).TextColor(logTextMuted)
	})
}

func logDarkToggle(c *ui.Context, on *bool, key, icon, label string) ui.Element {
	b := ui.ToggleBase(c.Key(key), on).Height(24).Padding(0, 8).Radius(6).AlignItems(ui.Center).Gap(5).
		BorderWidth(1).BorderColor(logBorderColor).Label(label).Shrink(0)
	fg := logTextMuted
	switch {
	case *on:
		b.Background(logAccentChipBg).BorderColor(Accent)
		fg = logTextFg
	case b.Hovered():
		b.Background(logHoverBg)
		fg = logTextFg
	default:
		b.Background(logInputBg)
	}
	return b.Children(func() {
		if icon != "" {
			ui.Icon(c, Icon(icon)).Size(12, 12).TextColor(fg)
		}
		ui.Text(c, label).FontSize(11.5).FontWeight(500).TextColor(fg).SingleLine()
	})
}

func logDarkSegments(c *ui.Context, key string, selected *int, items []segment) {
	ui.Row(c.Key(key)).Gap(2).Padding(2).Radius(6).Background(logInputBg).
		BorderWidth(1).BorderColor(logBorderColor).Shrink(0).Children(func() {
		for i, item := range items {
			idx := i
			cur := *selected == idx
			b := ui.ButtonBase(c.Key(fmt.Sprintf("%s-%d", key, idx))).Height(20).Padding(0, 7).Radius(4).
				AlignItems(ui.Center).Gap(4).Label(item.label)
			if b.Clicked() {
				*selected = idx
				cur = true
			}
			fg := logTextMuted
			if cur {
				b.Background(logBarBg)
				fg = logTextFg
			} else if b.Hovered() {
				b.Background(logHoverBg)
				fg = logTextFg
			}
			b.Children(func() {
				ui.Text(c, item.label).FontSize(11).FontWeight(500).TextColor(fg).SingleLine()
				if item.count != "" {
					ui.Text(c, item.count).Font(FontMono).FontSize(10.5).TextColor(logTextFaint).SingleLine()
				}
			})
		}
	})
}

func floatingJumpBottomBtn(c *ui.Context, key string, onClick func()) ui.Element {
	b := ui.ButtonBase(c.Key(key)).Absolute().Bottom(12).Right(18).ZIndex(10).
		Height(26).Padding(0, 10).Radius(13).Gap(5).Center().
		Background(logBarBg).BorderWidth(1).BorderColor(ui.Hex("#4A443E")).
		Shadow(0, 4, 12, 0, ui.RGBA(0, 0, 0, 110)).
		Label(locales.KubeLogsJumpBottom()).KeepFocus().OnClick(onClick)
	if b.Hovered() {
		b.Background(logHoverBg).BorderColor(Accent)
	}
	b.Children(func() {
		ui.Icon(c, Icon("chevron-down")).Size(12, 12).TextColor(logTextFg).Shrink(0)
		ui.Text(c, locales.KubeLogsJumpBottom()).FontSize(11.5).FontWeight(500).TextColor(logTextFg).SingleLine()
	})
	return b
}

func (a *App) logDarkActions(c *ui.Context, l *logView, name string) {
	visCount := len(l.lines)
	if l.hasActiveFilters() {
		visCount = len(l.visibleLines())
	}
	termIconBtn(c, "logs-clear", "trash-2", locales.KubeLogsClear(), logTextMuted, func() {
		l.clear()
	}).Disabled(len(l.lines) == 0)
	termIconBtn(c, "logs-copy", "copy", locales.KubeLogsCopy(), logTextMuted, func() {
		c.WriteClipboard(l.text())
		c.Toast(locales.KubeLogsCopied(visCount))
	}).Disabled(visCount == 0)
	if a.SaveLogs != nil {
		termIconBtn(c, "logs-save", "download", locales.KubeLogsSave(), logTextMuted, func() {
			l.saving = true
			a.SaveLogs(name+".log", l.text(), func(path string, err error) {
				l.saving = false
				switch {
				case err != nil:
					a.planErr = locales.KubeLogsSaveFailed(err.Error())
				case path != "":
					a.notice = locales.KubeLogsSaved(tilde(path, a.Home))
				}
			})
		}).Disabled(l.saving || visCount == 0)
	}
}

func (l *logView) darkPeriodControl(c *ui.Context) {
	period := locales.KubeLogsWholeRun()
	if l.since > 0 {
		period = locales.KubeLogsLast(span(logPeriods[l.since]))
	}
	dropdownMenu(c, logDarkSelect(c, "logs-since", "", period), func(m *ui.Menu) {
		for i, d := range logPeriods {
			label := locales.KubeLogsWholeRun()
			if d > 0 {
				label = locales.KubeLogsLast(span(d))
			}
			if m.Item(label).Radio(l.since == i).Chosen() {
				l.since = i
			}
		}
	})
}

func (l *logView) darkSearchControls(c *ui.Context, rows []int) {
	ui.Box(c).Grow(1).MinWidth(0)
	ui.Row(c).Gap(6).AlignItems(ui.Center).Wrap().Children(func() {
		// Dark-styled search field keeping l.queryField binding intact.
		box := ui.Row(c.Key("logs-query-box")).Height(24).Width(160).Padding(0, 7).Gap(5).Radius(6).
			AlignItems(ui.Center).Background(logInputBg).BorderWidth(1).BorderColor(logBorderColor).Shrink(0)
		box.Children(func() {
			ui.Icon(c, Icon("search")).Size(12, 12).TextColor(logTextFaint).Shrink(0)
			in := ui.TextInputBase(c.Key("logs-query"), &l.query).Bind(&l.queryField).
				Grow(1).MinWidth(0).FontSize(11.5).TextColor(logTextFg).
				Placeholder(locales.KubeLogsFind()).PlaceholderColor(logTextFaint).
				CaretColor(logTextFg).SelectionColor(Accent.Alpha(0.35)).
				OnChange(func() {
					l.match = 0
					if m := l.matches(); len(m) > 0 {
						l.list.ScrollTo(m[0], ui.Center)
					}
				}).OnSubmit(func() { l.step(1) })
			if in.Focused() {
				box.BorderColor(Accent)
			}
			if l.query != "" {
				clr := ui.ButtonBase(c.Key("logs-query-clear")).Size(15, 15).Radius(8).Center().
					Label(locales.OpClose()).KeepFocus().OnClick(func() {
					l.query = ""
					l.match = 0
				})
				if clr.Hovered() {
					clr.Background(logHoverBg)
				}
				clr.Children(func() {
					ui.Icon(c, Icon("x")).Size(10, 10).TextColor(logTextMuted)
				})
			}
		})
		if strings.TrimSpace(l.query) != "" && l.regexErr == "" {
			count := locales.KubeLogsNoMatches()
			if len(rows) > 0 {
				count = locales.KubeLogsMatches(l.match+1, len(rows))
			}
			ui.Text(c, count).Font(FontMono).FontSize(11).TextColor(logTextMuted).Shrink(0).SingleLine()
			termIconBtn(c, "logs-prev-match", "chevron-up", locales.KubeLogsPreviousMatch(), logTextMuted, func() { l.step(-1) })
			termIconBtn(c, "logs-next-match", "chevron-down", locales.KubeLogsNextMatch(), logTextMuted, func() { l.step(1) })
		}
		consoleTooltip(c, logDarkToggle(c, &l.regexMode, "logs-regex", "", ".*"), locales.KubeLogsRegex())
		logDarkToggle(c, &l.jsonMode, "logs-json", "", "{ } "+locales.KubeLogsJSON())
		logDarkToggle(c, &l.times, "logs-times", "", locales.KubeLogsTime())
		logDarkToggle(c, &l.wrap, "logs-wrap", "wrap-text", locales.KubeLogsWrap())
	})
}

func (l *logView) darkFilterBar(c *ui.Context) {
	counts := l.levelCounts()
	levels := []struct {
		level kube.Level
		label string
		fg    ui.Color
		bg    ui.Color
	}{
		{kube.LevelError, "ERROR", logStatusRed, logErrorChipBg},
		{kube.LevelWarn, "WARN", logStatusAmber, logWarnChipBg},
		{kube.LevelInfo, "INFO", logStatusBlue, logInfoChipBg},
		{kube.LevelDebug, "DEBUG", logStatusGray, logDebugChipBg},
	}
	ui.Row(c).Gap(6).AlignItems(ui.Center).Wrap().Children(func() {
		for _, item := range levels {
			active := (l.levelMask & (1 << uint(item.level))) != 0
			label := item.label
			if counts[item.level] > 0 {
				label = fmt.Sprintf("%s %d", item.label, counts[item.level])
			}
			b := ui.ButtonBase(c.Key(fmt.Sprintf("logs-level-%d", item.level))).Height(22).Padding(0, 8).Radius(11).
				AlignItems(ui.Center).Gap(4).BorderWidth(1).Label(item.label).OnClick(func() {
				l.toggleLevel(item.level)
			})
			fg := item.fg
			switch {
			case active:
				b.Background(item.bg).BorderColor(item.fg)
			case b.Hovered():
				b.Background(logHoverBg).BorderColor(logBorderColor)
			default:
				b.Background(logInputBg).BorderColor(logBorderColor)
				if counts[item.level] == 0 {
					fg = logTextFaint
				} else {
					fg = logTextMuted
				}
			}
			b.Children(func() {
				ui.Text(c, label).Font(FontMono).FontSize(10.5).FontWeight(500).TextColor(fg).SingleLine()
			})
		}
		if l.fieldKey != "" {
			chipText := locales.KubeLogsFieldFilter(l.fieldKey, l.fieldVal)
			b := ui.ButtonBase(c.Key("logs-field-active")).Height(22).Padding(0, 8).Radius(11).
				AlignItems(ui.Center).Gap(5).Background(logAccentChipBg).BorderWidth(1).BorderColor(Accent).
				Label(chipText).OnClick(func() {
				l.fieldKey, l.fieldVal = "", ""
				l.match = 0
			})
			b.Children(func() {
				ui.Text(c, chipText).Font(FontMono).FontSize(10.5).FontWeight(500).TextColor(logTextFg).SingleLine()
				ui.Icon(c, Icon("x")).Size(10, 10).TextColor(logTextFg)
			})
		}
		if l.hasActiveFilters() {
			b := ui.ButtonBase(c.Key("logs-clear-filters")).Height(22).Padding(0, 8).Radius(11).
				AlignItems(ui.Center).Label(locales.KubeLogsClearFilters()).OnClick(l.clearFilters)
			if b.Hovered() {
				b.Background(logHoverBg)
			}
			b.Children(func() {
				ui.Text(c, locales.KubeLogsClearFilters()).FontSize(11).TextColor(logTextMuted).SingleLine()
			})
		}
		if l.regexErr != "" {
			ui.Text(c, locales.KubeLogsRegexInvalid()).FontSize(11).TextColor(logStatusRed).SingleLine()
		}
	})
}

func (l *logView) darkOwnerLogControls(c *ui.Context) {
	logDarkSegments(c, "logs-scope", &l.scope, []segment{
		{locales.KubeLogsOnePod(), ""}, {locales.KubeLogsAllPods(), fmt.Sprintf("%d", len(l.pods))},
	})
	if l.scope != allLogPods {
		for _, p := range l.pods {
			if p.UID != l.pod {
				continue
			}
			dropdownMenu(c, logDarkSelect(c, "logs-source-pod", "", p.Name), func(m *ui.Menu) {
				for _, other := range l.pods {
					if m.Item(other.Name).Radio(other.UID == l.pod).Chosen() {
						l.pod = other.UID
					}
				}
			})
			break
		}
	}
}

// containScroll prevents vertical scroll events (including trackpad momentum)
// from leaking out of a nested scrollable container to an enclosing page Scroll
// once the nested container reaches its top or bottom boundary. When the nested
// container has no overflow (MaxY <= 0), scroll passes through to the page.
func (a *App) containScroll(key string, el ui.Element) ui.Element {
	if a.nestedScrolls == nil {
		a.nestedScrolls = make(map[string]*ui.ScrollState)
	}
	st, ok := a.nestedScrolls[key]
	if !ok {
		st = &ui.ScrollState{}
		a.nestedScrolls[key] = st
	}
	return el.TrackScroll(st).HandleInput(func(ev ui.InputEvent) bool {
		if ev.Kind != ui.InputScroll || ev.DY == 0 || st.MaxY <= 0 {
			return false
		}
		if ev.Mods&ui.Shift != 0 && ev.DX == 0 {
			return false
		}
		atTop := st.Y <= 0.5 && ev.DY < 0
		atBottom := st.Y >= st.MaxY-0.5 && ev.DY > 0
		return atTop || atBottom
	})
}
