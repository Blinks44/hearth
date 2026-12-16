package ui

import (
	"fmt"
	"hash/fnv"
	"strings"

	"github.com/egoist/mygo/style"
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
	logSurfaceBg     = style.Hex("#1C1A18")
	logBarBg         = style.Hex("#24211E")
	logBorderColor   = style.Hex("#34302C")
	logGripColor     = style.Hex("#4A443E")
	logInputBg       = style.Hex("#151311")
	logHoverBg       = style.Hex("#2F2B27")
	logTextFg        = style.Hex("#F3EFEA")
	logTextMuted     = style.Hex("#A59E96")
	logTextFaint     = style.Hex("#756F68")
	logStatusGreen   = style.Hex("#4ADE80")
	logStatusAmber   = style.Hex("#FBBF24")
	logStatusRed     = style.Hex("#F87171")
	logStatusRedSoft = style.Hex("#FCA5A5")
	logStatusBlue    = style.Hex("#60A5FA")
	logStatusGray    = style.Hex("#9CA3AF")
	logWarnRowBg     = style.Hex("#FBBF24").Alpha(0.11)
	logErrorRowBg    = style.Hex("#F87171").Alpha(0.13)
	logGreenChipBg   = style.Hex("#4ADE80").Alpha(0.16)
	logWarnChipBg    = style.Hex("#FBBF24").Alpha(0.16)
	logErrorChipBg   = style.Hex("#F87171").Alpha(0.18)
	logInfoChipBg    = style.Hex("#60A5FA").Alpha(0.16)
	logDebugChipBg   = style.Hex("#9CA3AF").Alpha(0.16)
	logAccentChipBg  = Accent.Alpha(0.20)
	logTooltipBg     = style.Hex("#302C28")
	logTooltipBorder = style.Hex("#524B44")
	logPrefixColors  = []style.Color{
		style.Hex("#60A5FA"),
		style.Hex("#4ADE80"),
		style.Hex("#C084FC"),
		style.Hex("#22D3EE"),
		style.Hex("#FBBF24"),
		style.Hex("#FB923C"),
	}
)

// consoleTooltip attaches a tooltip styled for the dark charcoal console and
// terminal drawers. Standard Element.Tooltip uses Theme.Inverse (#1D1B18 in
// Light mode), which nearly matches logSurfaceBg (#1C1A18) with no border.
func consoleTooltip[V ui.StringValue](anchor ui.Element, text V) ui.Element {
	if str, ok := any(text).(string); ok && str == "" {
		return anchor
	}
	ui.TooltipBase(anchor, text, func(tip ui.Element) {
		tip.Style(
			style.MaxWidth(320),
			style.Padding(5, 8),
			style.Radius(5),
			style.Background(logTooltipBg),
			style.BorderWidth(1),
			style.BorderColor(logTooltipBorder),
			style.TextColor(logTextFg),
			style.FontSize(11),
			style.Shadow(style.BoxShadow{X: 0, Y: 4, Blur: 14, Color: style.RGBA(0, 0, 0, 0.45)}),
		)
		ui.Text(text).Style(style.TextColor(logTextFg), style.FontSize(11))
	})
	return anchor
}

// activeLogDrawerApp binds the active *App while renderLogDrawer builds its
// controls on the main thread so *logView helper methods can subscribe to and
// notify drawer updates without changing caller signatures.
var activeLogDrawerApp *App

func (l *logView) drawerSignals() (read func() uint64, notify func()) {
	if l != nil && l.app != nil {
		return l.app.readDrawers, l.app.NotifyDrawers
	}
	return currentDrawerSignals()
}

func currentDrawerSignals() (read func() uint64, notify func()) {
	app := activeLogDrawerApp
	if app != nil {
		return app.readDrawers, app.NotifyDrawers
	}
	rev := ui.NewSignal[uint64](0)
	return rev.Get, func() { bumpSignal(rev) }
}

type logDrawerState struct {
	height    float32
	collapsed bool
}

type logDrawerConfig struct {
	drawerKey    string
	title        string
	subtitle     string
	statusDot    style.Color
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

func logPrefixColor(name string) style.Color {
	h := fnv.New32a()
	_, _ = h.Write([]byte(name))
	return logPrefixColors[int(h.Sum32())%len(logPrefixColors)]
}

// drawerResizeGrip renders the shared 10px top resize edge and centered 36x3
// handle pill for both log_drawer.go and terminal_drawer.go.
func (a *App) drawerResizeGrip(key, label string, height *float32, collapsed *bool, defaultH, minH float32, maxHeight func() float32, onExpand func()) {
	dragging := ui.NewSignal(false)
	var dragStartY, dragStartH float32
	grip := ui.Row().Key(key).Group().Style(
		style.Height(logDrawerGripHeight),
		style.NoShrink(true),
		style.Align(style.Center),
		style.Justify(style.Center),
		style.Background(logBarBg),
		style.Cursor(style.CursorResizeNS),
		style.BorderWidth(1, 0, 0, 0),
		style.BorderColor(func() style.Color {
			if dragging.Get() {
				return Accent
			}
			return logBorderColor
		}),
		style.Hover(style.BorderColor(Accent)),
	).KeepFocus().Label(label).OnPointer(func(ev ui.PointerEvent) {
		switch ev.Kind {
		case ui.PointerPress:
			if ev.Button != 0 {
				return
			}
			if ev.Clicks == 2 {
				dragging.Set(false)
				*collapsed = false
				if onExpand != nil {
					onExpand()
				}
				*height = defaultH
				a.NotifyDrawers()
				return
			}
			dragging.Set(true)
			dragStartY = ev.Window.Y
			if *collapsed {
				dragStartH = minH
			} else {
				if *height <= 0 {
					*height = defaultH
				}
				dragStartH = *height
			}
		case ui.PointerMove:
			if !dragging.Peek() {
				return
			}
			dy := ev.Window.Y - dragStartY
			if dy == 0 {
				return
			}
			maxH := maxHeight()
			if *collapsed {
				if dy < 0 {
					*collapsed = false
					if onExpand != nil {
						onExpand()
					}
					*height = clampFloat32(minH-dy, minH, maxH)
					dragStartY = ev.Window.Y
					dragStartH = *height
					a.NotifyDrawers()
				}
			} else {
				*height = clampFloat32(dragStartH-dy, minH, maxH)
				a.NotifyDrawers()
			}
		case ui.PointerRelease, ui.PointerCancel:
			dragging.Set(false)
		}
	})
	grip.Children(func() {
		ui.Box().Style(
			style.Width(36), style.Height(3), style.Radius(2),
			style.Background(func() style.Color {
				if dragging.Get() {
					return Accent
				}
				return logGripColor
			}),
			style.GroupHover(style.Background(Accent)),
		)
	})
}

func (a *App) renderLogDrawer(st *logDrawerState, cfg logDrawerConfig) {
	c := ui.Current()
	sizeReader := c.Size()
	isNarrow := narrowReader()
	if st.height <= 0 {
		st.height = logDrawerDefaultHeight
	}

	maxHeight := func() float32 {
		return max(float32(300), sizeReader.Get().Height*0.80)
	}
	drawerHeight := func() float32 {
		a.readDrawers()
		maxH := maxHeight()
		if st.collapsed {
			return logDrawerBarHeight + logDrawerGripHeight
		}
		h := st.height
		if h <= 0 {
			h = logDrawerDefaultHeight
		}
		return clampFloat32(h, logDrawerMinHeight, maxH)
	}

	if cfg.log != nil {
		cfg.log.app = a
	}
	prevApp := activeLogDrawerApp
	activeLogDrawerApp = a
	defer func() { activeLogDrawerApp = prevApp }()

	drawer := ui.Column().Key(cfg.drawerKey).Style(
		style.NoShrink(true),
		style.Background(logSurfaceBg),
		style.Height(drawerHeight),
	)
	drawer.Children(func() {
		// Top drag-to-resize edge shared with terminal_drawer.go.
		a.drawerResizeGrip("log-resize-grip", locales.LogDrawerResize(), &st.height, &st.collapsed, logDrawerDefaultHeight, logDrawerMinHeight, maxHeight, cfg.onExpand)

		// Top header bar: status dot, title, logs tag, optional status/actions, copy/save, expand, close.
		ui.Row().Style(style.Height(logDrawerBarHeight), style.Padding(0, 12), style.Gap(8), style.Align(style.Center), style.Background(logBarBg), style.BorderColor(logBorderColor), style.NoShrink(true), style.BorderWidth(0, 0, 1, 0)).Children(func() {
			titleBtn := ui.ButtonBase().Key("log-drawer-title").Style(
				style.Height(26), style.Padding(0, 6), style.Radius(6),
				style.Align(style.Center), style.Gap(7), style.MinWidth(0), style.Shrink(1),
				style.When(func() bool { a.readDrawers(); return st.collapsed }, style.Hover(style.Background(logHoverBg))),
			).Label(cfg.title).OnClick(func() {
				if st.collapsed {
					st.collapsed = false
					if cfg.onExpand != nil {
						cfg.onExpand()
					}
					a.NotifyDrawers()
				}
			})
			titleBtn.Children(func() {
				dot := cfg.statusDot
				if !dot.IsSet() {
					dot = logStatusGreen
				}
				ui.Box().Style(style.Width(6), style.Height(6), style.Radius(3), style.Background(dot), style.NoShrink(true))
				ui.Icon(Icon("scroll-text")).Style(style.Width(13), style.Height(13), style.TextColor(logTextMuted), style.NoShrink(true))
				clipped(cfg.title).Style(style.Font(FontMono), style.FontSize(12), style.FontWeight(600), style.TextColor(logTextFg), style.MinWidth(0), style.Shrink(1))
			})
			logDarkTag(locales.KubeLogsTag(), logInputBg, logTextMuted)
			if cfg.subtitle != "" {
				ui.Show(func() bool { return !isNarrow() }, func() {
					clipped(cfg.subtitle).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(logTextFaint), style.MaxWidth(280), style.MinWidth(0), style.Shrink(1))
				})
			}
			if cfg.statusChip != nil {
				cfg.statusChip()
			}
			ui.Box().Style(style.Grow(1), style.MinWidth(0), style.Height(1))
			if cfg.extraActions != nil {
				cfg.extraActions()
			}
			if cfg.log != nil {
				a.logDarkActions(cfg.log, cfg.exportName)
			}
			isTall := func() bool {
				a.readDrawers()
				return !st.collapsed && st.height >= maxHeight()-24
			}
			ui.DynamicOn(isTall, func(tall bool) {
				expIcon := "chevron-up"
				expLabel := locales.LogDrawerExpand()
				if tall {
					expIcon = "chevron-down"
					expLabel = locales.LogDrawerCollapse()
				}
				termIconBtn("log-expand", expIcon, expLabel, logTextMuted, func() {
					tallTarget := max(float32(300), sizeReader.Get().Height*0.80)
					if st.collapsed {
						st.collapsed = false
						if cfg.onExpand != nil {
							cfg.onExpand()
						}
					} else if st.height >= tallTarget-24 {
						st.height = logDrawerDefaultHeight
					} else {
						st.height = tallTarget
					}
					a.NotifyDrawers()
				}).KeepFocus()
			})
			closeLabel := cfg.closeLabel
			if closeLabel == "" {
				closeLabel = locales.OpClose()
			}
			termIconBtn("log-close", "x", closeLabel, logTextMuted, cfg.onClose)
		})

		ui.Show(func() bool { a.readDrawers(); return !st.collapsed }, func() {
			// Controls toolbar (selectors, period, search, toggles, level filters).
			if cfg.controls != nil {
				ui.Column().Style(style.Padding(5, 12), style.Gap(5), style.Background(logBarBg), style.BorderColor(logBorderColor), style.NoShrink(true), style.BorderWidth(0, 0, 1, 0)).Children(func() {
					prev := activeLogDrawerApp
					activeLogDrawerApp = a
					defer func() { activeLogDrawerApp = prev }()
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
	})
}

func logDarkTag(text string, bg, fg style.Color) ui.Element {
	return ui.Box().Style(style.Padding(2, 7), style.Radius(5), style.Background(bg), style.BorderWidth(1), style.BorderColor(logBorderColor), style.NoShrink(true)).Children(func() {
		ui.Text(text).Style(style.Font(FontMono), style.FontSize(10.5), style.FontWeight(500), style.TextColor(fg), style.SingleLine(true))
	})
}

func logDarkChip(dot, bg, fg style.Color, text string) ui.Element {
	return ui.Row().Style(style.Height(22), style.Padding(0, 8), style.Radius(11), style.Gap(5), style.Align(style.Center), style.Background(bg), style.NoShrink(true)).Children(func() {
		ui.Box().Style(style.Width(6), style.Height(6), style.Radius(3), style.Background(dot), style.NoShrink(true))
		ui.Text(text).Style(style.FontSize(11), style.FontWeight(500), style.TextColor(fg), style.SingleLine(true))
	})
}

func logDarkSelect[V ui.StringValue](key, label string, value V) ui.Element {
	b := ui.ButtonBase().Key(key).Style(
		style.Height(24), style.Padding(0, 8), style.Radius(6),
		style.Align(style.Center), style.Gap(5),
		style.Background(logInputBg), style.BorderWidth(1), style.BorderColor(logBorderColor),
		style.NoShrink(true),
		style.Hover(style.Background(logHoverBg)),
		colorFade,
	).Label(func() string {
		return strings.TrimSpace(label + " " + readStr(value))
	})
	return b.Children(func() {
		if label != "" {
			ui.Text(label).Style(style.FontSize(11.5), style.TextColor(logTextFaint), style.SingleLine(true))
		}
		clipped(value).Style(style.FontSize(11.5), style.FontWeight(500), style.TextColor(logTextFg), style.MaxWidth(170))
		ui.Icon(Icon("chevron-down")).Style(style.Width(11), style.Height(11), style.TextColor(logTextMuted))
	})
}

func logDarkToggle(on *ui.Signal[bool], key, icon, label string) ui.Element {
	b := ui.ToggleBase(on).Key(key).Style(
		style.Height(24), style.Padding(0, 8), style.Radius(6),
		style.Align(style.Center), style.Gap(5),
		style.BorderWidth(1), style.BorderColor(logBorderColor),
		style.Background(logInputBg), style.TextColor(logTextMuted),
		style.NoShrink(true),
		style.Hover(style.Background(logHoverBg), style.TextColor(logTextFg)),
		style.Checked(style.Background(logAccentChipBg), style.BorderColor(Accent), style.TextColor(logTextFg)),
		colorFade,
	).Label(label)
	return b.Children(func() {
		if icon != "" {
			ui.Icon(Icon(icon)).Style(style.Width(12), style.Height(12))
		}
		ui.Text(label).Style(style.FontSize(11.5), style.FontWeight(500), style.SingleLine(true))
	})
}

func logDarkSegments(key string, selected *ui.Signal[int], items []segment) {
	sg := ui.SegmentedBase(selected)
	sg.Group.Key(key).Style(
		style.Gap(2), style.Padding(2), style.Radius(6),
		style.Background(logInputBg), style.BorderWidth(1), style.BorderColor(logBorderColor),
		style.NoShrink(true),
	).Children(func() {
		for i, item := range items {
			idx := i
			it := item
			active := func() bool { return selected.Get() == idx }
			b := sg.Segment().Key(fmt.Sprintf("%s-%d", key, idx)).Style(
				style.Height(20), style.Padding(0, 7), style.Radius(4),
				style.Align(style.Center), style.Gap(4),
				style.TextColor(logTextMuted),
				style.Hover(style.Background(logHoverBg), style.TextColor(logTextFg)),
				style.When(active, style.Background(logBarBg), style.TextColor(logTextFg), style.Hover(style.Background(logBarBg))),
				colorFade,
			).Label(it.label)
			b.Children(func() {
				ui.Text(it.label).Style(style.FontSize(11), style.FontWeight(500), style.SingleLine(true))
				if it.count != "" {
					ui.Text(it.count).Style(style.Font(FontMono), style.FontSize(10.5), style.TextColor(logTextFaint), style.SingleLine(true))
				}
			})
		}
	})
}

func floatingJumpBottomBtn(key string, onClick func()) ui.Element {
	b := ui.ButtonBase().Key(key).Style(
		style.Position(style.Absolute), style.Bottom(12), style.Right(18), style.ZIndex(10),
		style.Height(26), style.Padding(0, 10), style.Radius(13), style.Gap(5),
		style.Align(style.Center), style.Justify(style.Center),
		style.Background(logBarBg), style.BorderWidth(1), style.BorderColor(logGripColor),
		style.Shadow(style.BoxShadow{X: 0, Y: 4, Blur: 12, Color: style.RGBA(0, 0, 0, 0.43)}),
		style.Hover(style.Background(logHoverBg), style.BorderColor(Accent)),
		colorFade,
	).Label(locales.KubeLogsJumpBottom()).KeepFocus().OnClick(onClick)
	b.Children(func() {
		ui.Icon(Icon("chevron-down")).Style(style.Width(12), style.Height(12), style.TextColor(logTextFg), style.NoShrink(true))
		ui.Text(locales.KubeLogsJumpBottom()).Style(style.FontSize(11.5), style.FontWeight(500), style.TextColor(logTextFg), style.SingleLine(true))
	})
	return b
}

func (a *App) logDarkActions(l *logView, name string) {
	c := ui.Current()
	visCount := func() int {
		a.readDrawers()
		if l.hasActiveFilters() {
			return len(l.visibleLines())
		}
		return len(l.lines)
	}
	termIconBtn("logs-clear", "trash-2", locales.KubeLogsClear(), logTextMuted, func() {
		l.clear()
		a.NotifyDrawers()
	}).Disabled(func() bool {
		a.readDrawers()
		return len(l.lines) == 0
	})
	termIconBtn("logs-copy", "copy", locales.KubeLogsCopy(), logTextMuted, func() {
		n := len(l.lines)
		if l.hasActiveFilters() {
			n = len(l.visibleLines())
		}
		c.WriteClipboard(l.text())
		c.Toast(locales.KubeLogsCopied(n))
	}).Disabled(func() bool { return visCount() == 0 })
	if a.SaveLogs != nil {
		termIconBtn("logs-save", "download", locales.KubeLogsSave(), logTextMuted, func() {
			l.saving = true
			a.NotifyDrawers()
			a.SaveLogs(name+".log", l.text(), func(path string, err error) {
				l.saving = false
				switch {
				case err != nil:
					a.planErr = locales.KubeLogsSaveFailed(err.Error())
				case path != "":
					a.notice = locales.KubeLogsSaved(tilde(path, a.Home))
				}
				a.NotifyDrawers()
				a.Notify()
			})
		}).Disabled(func() bool {
			return l.saving || visCount() == 0
		})
	}
}

func (l *logView) darkPeriodControl() {
	read, notify := l.drawerSignals()
	periodText := func() string {
		read()
		if l.since > 0 && l.since < len(logPeriods) {
			return locales.KubeLogsLast(span(logPeriods[l.since]))
		}
		return locales.KubeLogsWholeRun()
	}
	dropdownMenu(logDarkSelect("logs-since", "", periodText), func(m *ui.Menu) {
		for i, d := range logPeriods {
			idx := i
			label := locales.KubeLogsWholeRun()
			if d > 0 {
				label = locales.KubeLogsLast(span(d))
			}
			m.Item(label).Radio(l.since == idx).OnClick(func() {
				l.since = idx
				notify()
			})
		}
	})
}

func (l *logView) darkSearchControls(_ []int) {
	read, notify := l.drawerSignals()
	querySig := boundSignal(
		func() string { read(); return l.query },
		func(v string) {
			l.query = v
			l.match = 0
			l.step(0)
			notify()
		},
	)
	regexSig := boundSignal(
		func() bool { read(); return l.regexMode },
		func(v bool) { l.regexMode = v; l.match = 0; notify() },
	)
	jsonSig := boundSignal(
		func() bool { read(); return l.jsonMode },
		func(v bool) { l.jsonMode = v; notify() },
	)
	timesSig := boundSignal(
		func() bool { read(); return l.times },
		func(v bool) { l.times = v; notify() },
	)
	wrapSig := boundSignal(
		func() bool { read(); return l.wrap },
		func(v bool) { l.wrap = v; notify() },
	)
	focused := ui.NewSignal(false)

	ui.Box().Style(style.Grow(1), style.MinWidth(0))
	ui.Row().Style(style.Gap(6), style.Align(style.Center), style.Wrap(true)).Children(func() {
		box := ui.Row().Key("logs-query-box").Style(
			style.Height(24), style.Width(160), style.Padding(0, 7), style.Gap(5),
			style.Radius(6), style.Align(style.Center), style.Background(logInputBg),
			style.BorderWidth(1),
			style.BorderColor(func() style.Color {
				if focused.Get() {
					return Accent
				}
				return logBorderColor
			}),
			style.NoShrink(true),
		)
		box.Children(func() {
			ui.Icon(Icon("search")).Style(style.Width(12), style.Height(12), style.TextColor(logTextFaint), style.NoShrink(true))
			ui.TextInputBase(querySig).
				Placeholder(locales.KubeLogsFind()).
				OnSubmit(func() { l.step(1); notify() }).
				Key("logs-query").
				Ref(&l.queryField).
				Style(
					style.Grow(1), style.MinWidth(0), style.FontSize(11.5),
					style.TextColor(logTextFg), style.PlaceholderColor(logTextFaint),
					style.CaretColor(logTextFg), style.SelectionColor(Accent.Alpha(0.35)),
				).
				OnFocus(func(in bool) { focused.Set(in) })
			ui.Show(func() bool { return querySig.Get() != "" }, func() {
				clr := ui.ButtonBase().Key("logs-query-clear").Style(
					style.Width(15), style.Height(15), style.Radius(8),
					style.Align(style.Center), style.Justify(style.Center),
					style.Hover(style.Background(logHoverBg)),
				).Label(locales.OpClose()).KeepFocus().OnClick(func() {
					querySig.Set("")
				})
				clr.Children(func() {
					ui.Icon(Icon("x")).Style(style.Width(10), style.Height(10), style.TextColor(logTextMuted))
				})
			})
		})
		ui.Show(func() bool {
			read()
			l.computeFilter()
			return strings.TrimSpace(l.query) != "" && l.regexErr == ""
		}, func() {
			countText := func() string {
				read()
				curRows := l.matches()
				if len(curRows) == 0 {
					return locales.KubeLogsNoMatches()
				}
				m := l.match
				if m >= len(curRows) {
					m = 0
				}
				return locales.KubeLogsMatches(m+1, len(curRows))
			}
			ui.Text(countText).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(logTextMuted), style.NoShrink(true), style.SingleLine(true))
			termIconBtn("logs-prev-match", "chevron-up", locales.KubeLogsPreviousMatch(), logTextMuted, func() { l.step(-1); notify() })
			termIconBtn("logs-next-match", "chevron-down", locales.KubeLogsNextMatch(), logTextMuted, func() { l.step(1); notify() })
		})
		consoleTooltip(logDarkToggle(regexSig, "logs-regex", "", ".*"), locales.KubeLogsRegex())
		logDarkToggle(jsonSig, "logs-json", "", "{ } "+locales.KubeLogsJSON())
		logDarkToggle(timesSig, "logs-times", "", locales.KubeLogsTime())
		logDarkToggle(wrapSig, "logs-wrap", "wrap-text", locales.KubeLogsWrap())
	})
}

func (l *logView) darkFilterBar() {
	read, notify := l.drawerSignals()
	levels := []struct {
		level kube.Level
		label string
		fg    style.Color
		bg    style.Color
	}{
		{kube.LevelError, "ERROR", logStatusRed, logErrorChipBg},
		{kube.LevelWarn, "WARN", logStatusAmber, logWarnChipBg},
		{kube.LevelInfo, "INFO", logStatusBlue, logInfoChipBg},
		{kube.LevelDebug, "DEBUG", logStatusGray, logDebugChipBg},
	}
	ui.Row().Style(style.Gap(6), style.Align(style.Center), style.Wrap(true)).Children(func() {
		for _, item := range levels {
			it := item
			isActive := func() bool {
				read()
				return (l.levelMask & (1 << uint(it.level))) != 0
			}
			chipLabel := func() string {
				read()
				counts := l.levelCounts()
				if counts[it.level] > 0 {
					return fmt.Sprintf("%s %d", it.label, counts[it.level])
				}
				return it.label
			}
			b := ui.ButtonBase().Key(fmt.Sprintf("logs-level-%d", it.level)).Style(
				style.Height(22), style.Padding(0, 8), style.Radius(11),
				style.Align(style.Center), style.Gap(4), style.BorderWidth(1),
				style.Background(func() style.Color {
					if isActive() {
						return it.bg
					}
					return logInputBg
				}),
				style.BorderColor(func() style.Color {
					if isActive() {
						return it.fg
					}
					return logBorderColor
				}),
				style.TextColor(func() style.Color {
					if isActive() {
						return it.fg
					}
					counts := l.levelCounts()
					if counts[it.level] == 0 {
						return logTextFaint
					}
					return logTextMuted
				}),
				style.When(func() bool { return !isActive() }, style.Hover(style.Background(logHoverBg), style.BorderColor(logBorderColor), style.TextColor(it.fg))),
				colorFade,
			).Label(it.label).OnClick(func() {
				l.toggleLevel(it.level)
				notify()
			})
			b.Children(func() {
				ui.Text(chipLabel).Style(style.Font(FontMono), style.FontSize(10.5), style.FontWeight(500), style.SingleLine(true))
			})
		}
		ui.Show(func() bool { read(); return l.fieldKey != "" }, func() {
			chipText := func() string {
				read()
				return locales.KubeLogsFieldFilter(l.fieldKey, l.fieldVal)
			}
			b := ui.ButtonBase().Key("logs-field-active").Style(
				style.Height(22), style.Padding(0, 8), style.Radius(11),
				style.Align(style.Center), style.Gap(5),
				style.Background(logAccentChipBg), style.BorderWidth(1), style.BorderColor(Accent),
			).Label(chipText).OnClick(func() {
				l.fieldKey, l.fieldVal = "", ""
				l.match = 0
				notify()
			})
			b.Children(func() {
				ui.Text(chipText).Style(style.Font(FontMono), style.FontSize(10.5), style.FontWeight(500), style.TextColor(logTextFg), style.SingleLine(true))
				ui.Icon(Icon("x")).Style(style.Width(10), style.Height(10), style.TextColor(logTextFg))
			})
		})
		ui.Show(func() bool { read(); return l.hasActiveFilters() }, func() {
			b := ui.ButtonBase().Key("logs-clear-filters").Style(
				style.Height(22), style.Padding(0, 8), style.Radius(11),
				style.Align(style.Center), style.Hover(style.Background(logHoverBg)),
			).Label(locales.KubeLogsClearFilters()).OnClick(func() {
				l.clearFilters()
				notify()
			})
			b.Children(func() {
				ui.Text(locales.KubeLogsClearFilters()).Style(style.FontSize(11), style.TextColor(logTextMuted), style.SingleLine(true))
			})
		})
		ui.Show(func() bool { read(); l.computeFilter(); return l.regexErr != "" }, func() {
			ui.Text(locales.KubeLogsRegexInvalid()).Style(style.FontSize(11), style.TextColor(logStatusRed), style.SingleLine(true))
		})
	})
}

func (l *logView) darkOwnerLogControls() {
	read, notify := l.drawerSignals()
	scopeSig := boundSignal(
		func() int { read(); return l.scope },
		func(v int) { l.scope = v; notify() },
	)
	ui.DynamicOn(func() int { read(); return len(l.pods) }, func(n int) {
		logDarkSegments("logs-scope", scopeSig, []segment{
			{locales.KubeLogsOnePod(), ""}, {locales.KubeLogsAllPods(), fmt.Sprintf("%d", n)},
		})
	})
	ui.Show(func() bool { read(); return l.scope != allLogPods }, func() {
		podName := func() string {
			read()
			for _, p := range l.pods {
				if p.UID == l.pod {
					return p.Name
				}
			}
			return ""
		}
		ui.Show(func() bool { return podName() != "" }, func() {
			dropdownMenu(logDarkSelect("logs-source-pod", "", podName), func(m *ui.Menu) {
				for _, other := range l.pods {
					uid := other.UID
					m.Item(other.Name).Radio(uid == l.pod).OnClick(func() {
						l.pod = uid
						notify()
					})
				}
			})
		})
	})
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
		st = ui.NewScrollState()
		a.nestedScrolls[key] = st
	}
	return el.TrackScroll(st).OnScroll(func(ev ui.ScrollEvent) bool {
		maxY := st.MaxY()
		if ev.DY == 0 || maxY <= 0 {
			return false
		}
		if ev.Mods&ui.Shift != 0 && ev.DX == 0 {
			return false
		}
		y := st.Y()
		atTop := y <= 0.5 && ev.DY < 0
		atBottom := y >= maxY-0.5 && ev.DY > 0
		return atTop || atBottom
	})
}
