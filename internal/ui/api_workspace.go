package ui

import (
	"fmt"
	"net/http"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/Blinks44/hearth/internal/apiclient"
	"github.com/Blinks44/hearth/internal/store"
	"github.com/Blinks44/hearth/locales"
)

func (a *App) apiWorkspaceView() {
	s := &a.apiState
	if a.activeAPITab() == nil {
		a.openBlankAPITab()
	}

	noModalOpen := func() bool {
		return !s.envDlg.open && !s.importDlg.open && !s.newColDlg.open && !s.extractDlg.open && !s.prodConfirm.open && (a.op == nil || !a.op.open)
	}

	// Register workspace keyboard shortcuts.
	ui.Shortcut(ui.Cmd, ui.KeyJ, func() {
		if !noModalOpen() {
			return
		}
		sig := initSig(&s.reqPickerOpen, false)
		sig.Set(!sig.Peek())
	})
	ui.Shortcut(ui.Cmd, ui.KeyT, func() {
		if !noModalOpen() {
			return
		}
		a.openBlankAPITab()
		a.NotifyAPI()
	})
	ui.Shortcut(ui.Cmd, ui.KeyEnter, func() {
		if !noModalOpen() {
			return
		}
		if tab := a.activeAPITab(); tab != nil {
			a.triggerAPISend(tab)
		}
	})
	ui.Shortcut(0, ui.KeyEscape, func() {
		if !noModalOpen() {
			return
		}
		tab := a.activeAPITab()
		switch {
		case s.reqPickerOpen != nil && s.reqPickerOpen.Peek():
			s.reqPickerOpen.Set(false)
		case s.sourcePickerOpen != nil && s.sourcePickerOpen.Peek():
			s.sourcePickerOpen.Set(false)
		case s.envPickerOpen != nil && s.envPickerOpen.Peek():
			s.envPickerOpen.Set(false)
		case tab != nil && tab.running && a.CancelAPIRequest != nil:
			a.CancelAPIRequest(tab.id)
		}
	})

	isProd := func() bool {
		a.readAPI()
		return strings.EqualFold(a.activeAPIEnv().Kind, store.APIEnvProd)
	}

	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
		// Red top stripe for Prod environment (matches Databases 2.0 Read-Only Prod).
		ui.Show(isProd, func() {
			ui.Box().Style(style.Height(3), style.Width(style.Fill), style.Background(style.Palette.Danger), style.NoShrink(true))
		})

		// Floating 56px header with breadcrumbs and environment selector.
		a.apiWorkspaceHeader()

		// Tab strip directly on warm Canvas (#F5F3EF), identical to Databases 2.0.
		a.apiWorkspaceTabStrip()

		// Prod mutation guard banner when in Prod.
		ui.Show(isProd, func() {
			a.apiWorkspaceProdBanner()
		})

		ui.DynamicOn(func() string {
			a.readAPI()
			return s.sourceLoadErr
		}, func(errMsg string) {
			if errMsg != "" {
				ui.Box().Style(style.Padding(0, 28, 8, 28), style.NoShrink(true)).Children(func() {
					warningWith(errMsg, nil)
				})
			}
		})

		// Working area: compact pinned Request island + full-height Response/Stream island.
		ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Gap(12), style.Padding(4, 28, 24, 28), style.Width(style.Fill)).Children(func() {
			ui.DynamicOn(func() string {
				a.readAPI()
				tab := a.activeAPITab()
				if tab == nil {
					tab = a.openBlankAPITab()
				}
				return tab.id
			}, func(tabID string) {
				tab := a.findAPITab(tabID)
				if tab == nil {
					return
				}
				a.apiRequestIsland(tab)
				ui.DynamicOn(func() bool {
					a.readAPI()
					return apiclient.NormalizeProtocol(tab.req.Protocol) == apiclient.ProtocolHTTP
				}, func(isHTTP bool) {
					if isHTTP {
						a.apiResponseIsland(tab)
					} else {
						a.apiStreamIsland(tab)
					}
				})
			})
		})
	})
}

func (a *App) apiWorkspaceHeader() {
	c := ui.Current()
	s := &a.apiState
	isNarrow := narrowReader()
	titleBar := c.TitleBar()

	ui.Row().Style(
		style.Height(56),
		style.Gap(8),
		style.Align(style.Center),
		style.NoShrink(true),
		style.Dynamic(func() style.Attr {
			right := float32(28)
			if bar := titleBar.Get(); bar.Right > 0 {
				right = bar.Right + 12
			}
			return style.Padding(0, right, 0, 20)
		}),
	).DragWindow().Children(func() {
		a.historyNav()
		breadcrumbRoot("api-ws-root", "lucide/globe", locales.ApiTitle(), locales.ApiTitle(), func() {
			a.router.Push(apiPage)
		})
		ui.Icon(Icon("chevron-right")).Style(style.Width(12), style.Height(12), style.TextColor(pal.TextFaint), style.NoShrink(true))

		// Source / collection picker popover.
		srcLabel := func() string {
			a.readAPI()
			if s.activeSourceName != "" {
				return s.activeSourceName
			}
			return locales.ApiNewRequest()
		}
		srcTrigger := ui.ButtonBase().Key("api-src-picker-btn").
			Label(srcLabel).
			Style(
				style.Height(controlHeight), style.Padding(0, 10), style.Radius(8), style.Gap(6),
				style.Align(style.Center), style.Background(style.Palette.Background),
				style.BorderWidth(1), style.BorderColor(pal.Divider),
				style.Hover(style.Background(pal.Subtle)), colorFade,
			).
			OnClick(func() {
				src := initSig(&s.sourcePickerOpen, false)
				src.Set(!src.Peek())
				initSig(&s.envPickerOpen, false).Set(false)
				initSig(&s.reqPickerOpen, false).Set(false)
			})
		srcTrigger.Children(func() {
			ui.Icon(Icon("file-text")).Style(style.Width(13), style.Height(13), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
			ui.Text(srcLabel).Style(style.FontSize(12), style.FontWeight(600), style.TextColor(style.Palette.Text), style.SingleLine(true))
			ui.Icon(Icon("chevron-down")).Style(style.Width(12), style.Height(12), style.TextColor(pal.TextFaint), style.NoShrink(true))
		})
		a.apiSourcePickerPopover(srcTrigger)

		ui.Icon(Icon("chevron-right")).Style(style.Width(12), style.Height(12), style.TextColor(pal.TextFaint), style.NoShrink(true))

		// Environment picker popover.
		envText := func() string {
			a.readAPI()
			env := a.activeAPIEnv()
			txt := env.Name
			if !isNarrow() {
				if vars, _ := a.apiResolvedVarsForEnv(env); vars["baseUrl"] != "" {
					host := strings.TrimPrefix(strings.TrimPrefix(vars["baseUrl"], "https://"), "http://")
					txt = env.Name + " · " + host
				}
			}
			return txt
		}
		envFg := func() style.Color {
			a.readAPI()
			_, fg := apiEnvColors(a.activeAPIEnv().Kind)
			return fg
		}
		envTrigger := ui.ButtonBase().Key("api-env-picker-btn").
			Label(func() string { a.readAPI(); return a.activeAPIEnv().Name }).
			Style(
				style.Height(controlHeight), style.Padding(0, 10), style.Radius(8), style.Gap(6),
				style.Align(style.Center),
				style.Background(func() style.Color {
					a.readAPI()
					bg, _ := apiEnvColors(a.activeAPIEnv().Kind)
					return bg
				}),
			).
			OnClick(func() {
				env := initSig(&s.envPickerOpen, false)
				env.Set(!env.Peek())
				initSig(&s.sourcePickerOpen, false).Set(false)
				initSig(&s.reqPickerOpen, false).Set(false)
			})
		envTrigger.Children(func() {
			ui.Show(func() bool {
				a.readAPI()
				return strings.EqualFold(a.activeAPIEnv().Kind, store.APIEnvProd)
			}, func() {
				ui.Icon(Icon("shield")).Style(style.Width(13), style.Height(13), style.TextColor(envFg), style.NoShrink(true))
			}, func() {
				ui.Box().Style(style.Width(7), style.Height(7), style.Radius(4), style.Background(envFg), style.NoShrink(true))
			})
			tipIfTruncated(
				ui.Text(envText).Style(style.FontSize(12), style.FontWeight(600), style.TextColor(envFg), style.SingleLine(true), style.MaxWidth(210)),
				envText,
			)
			ui.Icon(Icon("chevron-down")).Style(style.Width(12), style.Height(12), style.TextColor(envFg), style.NoShrink(true))
		})
		a.apiEnvPickerPopover(envTrigger)

		ui.Spacer()

		inspBtn := ui.ButtonBase().Key("api-ws-insp-btn").
			Label(locales.ApiTabInspector()).Tooltip(locales.ApiInspectorTitle()).
			Style(
				style.Direction(style.Horizontal), style.Height(controlHeight), style.Padding(0, 10),
				style.Radius(8), style.Gap(6), style.Align(style.Center), style.NoShrink(true),
				style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(pal.ControlBorder),
				style.Hover(style.Background(pal.Subtle)), colorFade,
			).
			OnClick(func() {
				a.apiState.hubSection = 1
				a.NotifyAPI()
				a.router.Push(apiPage)
			})
		inspBtn.Children(func() {
			ui.Icon(Icon("activity")).Style(
				style.Width(13), style.Height(13), style.NoShrink(true),
				style.TextColor(func() style.Color {
					a.readAPI()
					if a.APIForwardProxyStatus.Running {
						return style.Palette.Success
					}
					return style.Palette.TextMuted
				}),
			)
			ui.Show(func() bool { return !isNarrow() }, func() {
				ui.Text(locales.ApiTabInspector()).Style(style.FontSize(12), style.FontWeight(500), style.TextColor(style.Palette.Text), style.SingleLine(true))
			})
		})

		ui.Show(func() bool { return !isNarrow() }, func() {
			ui.Button(locales.ApiEnvironmentsTitle()).Key("api-ws-env-btn").Style(style.Height(controlHeight), style.NoShrink(true)).OnClick(func() {
				a.openAPIEnvDialog(a.activeAPIEnv().ID)
			})
		})
		ui.Button(locales.ApiImport()).Key("api-ws-import-btn").Style(style.Height(controlHeight), style.NoShrink(true)).OnClick(func() {
			s.importDlg = apiImportDlgState{open: true, tab: 0}
			a.NotifyAPI()
		})
		a.helpInfoButton(apiWorkspacePage, func() {
			helpSection(locales.ApiWorkspaceTitle(), "", true, func() {
				helpRow("Cmd/Ctrl+Enter", locales.ApiSend(), true)
				helpRow("Cmd/Ctrl+J", locales.ApiRequestsPicker(len(s.activeRequests)), false)
				helpRow("Esc", locales.ApiCancel(), false)
			})
		})
	})
}

func (a *App) apiSourcePickerPopover(anchor ui.Element) {
	s := &a.apiState
	openSig := initSig(&s.sourcePickerOpen, false)
	styledPopover(anchor, openSig, func() {
		ui.Column().Style(style.Width(228), style.Gap(2)).Children(func() {
			ui.Show(func() bool {
				a.readAPI()
				a.readSnap()
				return len(a.apiSources()) == 0
			}, func() {
				newRow := ui.ButtonBase().Key("api-src-opt:new-col").
					Label(locales.ApiNewCollection()).
					Style(
						style.Direction(style.Horizontal), style.Width(style.Fill), style.Padding(7, 10),
						style.Radius(8), style.Gap(8), style.Align(style.Center),
						style.Hover(style.Background(colorMenuHoverBg)),
					).
					OnClick(func() {
						openSig.Set(false)
						s.newColDlg = apiNewColDlgState{open: true}
						a.NotifyAPI()
					})
				newRow.Children(func() {
					ui.Icon(Icon("plus")).Style(style.Width(13), style.Height(13), style.TextColor(style.Palette.TextMuted))
					ui.Text(locales.ApiNewCollection()).Style(style.FontSize(12.5), style.TextColor(style.Palette.Text), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
				})

				impRow := ui.ButtonBase().Key("api-src-opt:import").
					Label(locales.ApiImport()).
					Style(
						style.Direction(style.Horizontal), style.Width(style.Fill), style.Padding(7, 10),
						style.Radius(8), style.Gap(8), style.Align(style.Center),
						style.Hover(style.Background(colorMenuHoverBg)),
					).
					OnClick(func() {
						openSig.Set(false)
						s.importDlg = apiImportDlgState{open: true, tab: 0}
						a.NotifyAPI()
					})
				impRow.Children(func() {
					ui.Icon(Icon("file-text")).Style(style.Width(13), style.Height(13), style.TextColor(style.Palette.TextMuted))
					ui.Text(locales.ApiImport()).Style(style.FontSize(12.5), style.TextColor(style.Palette.Text), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
				})
			})
			ui.For(func() []apiSourceItem {
				a.readAPI()
				a.readSnap()
				return a.apiSources()
			}, func(src apiSourceItem) string {
				return src.id
			}, func(src apiSourceItem) {
				isActive := func() bool {
					a.readAPI()
					return src.id == s.activeSourceID
				}
				row := ui.ButtonBase().Key("api-src-opt:"+src.id).
					Label(src.name).
					Style(
						style.Direction(style.Horizontal), style.Width(style.Fill), style.Padding(7, 10),
						style.Radius(8), style.Gap(8), style.Align(style.Center),
						style.Hover(style.Background(colorMenuHoverBg)),
						style.When(isActive, style.Background(colorMenuHoverBg)),
					).
					OnClick(func() {
						openSig.Set(false)
						a.openAPISource(src)
						a.NotifyAPI()
					})
				row.Children(func() {
					ui.Icon(Icon("file-text")).Style(style.Width(13), style.Height(13), style.TextColor(style.Palette.TextMuted))
					ui.Text(src.name).Style(style.FontSize(12.5), style.TextColor(style.Palette.Text), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
					ui.Show(isActive, func() {
						ui.Icon(Icon("check")).Style(style.Width(13), style.Height(13), style.TextColor(style.Palette.Accent))
					})
				})
			})
		})
	})
}

func (a *App) apiEnvPickerPopover(anchor ui.Element) {
	s := &a.apiState
	openSig := initSig(&s.envPickerOpen, false)
	styledPopover(anchor, openSig, func() {
		ui.Column().Style(style.Width(272), style.Gap(2)).Children(func() {
			ui.For(func() []store.APIEnvironment {
				a.readAPI()
				return a.ensureAPIEnvironments()
			}, func(env store.APIEnvironment) string {
				return env.ID
			}, func(env store.APIEnvironment) {
				isActive := func() bool {
					a.readAPI()
					return env.ID == a.activeAPIEnv().ID
				}
				_, efg := apiEnvColors(env.Kind)
				row := ui.ButtonBase().Key("api-env-opt:"+env.ID).
					Label(env.Name).
					Style(
						style.Width(style.Fill), style.Padding(7, 10), style.Radius(8),
						style.Gap(8), style.Align(style.Center),
						style.Hover(style.Background(colorMenuHoverBg)),
						style.When(isActive, style.Background(colorMenuHoverBg)),
					).
					OnClick(func() {
						a.APIActiveEnvID = env.ID
						a.savePreferences()
						openSig.Set(false)
						a.NotifyAPI()
					})
				row.Children(func() {
					ui.Box().Style(style.Width(7), style.Height(7), style.Radius(4), style.Background(efg), style.NoShrink(true))
					ui.Text(env.Name).Style(style.FontSize(12.5), style.FontWeight(500), style.TextColor(style.Palette.Text), style.Grow(1), style.SingleLine(true))
					ui.Show(isActive, func() {
						ui.Icon(Icon("check")).Style(style.Width(13), style.Height(13), style.TextColor(style.Palette.Accent))
					})
				})
			})
			ui.Box().Style(style.Height(1), style.Width(style.Fill), style.Background(pal.Line), style.Margin(4, 0))
			cfgRow := ui.ButtonBase().Key("api-env-opt:manage").
				Label(locales.ApiConfigureEnvs()).
				Style(
					style.Width(style.Fill), style.Padding(7, 10), style.Radius(8),
					style.Gap(8), style.Align(style.Center),
					style.Hover(style.Background(colorMenuHoverBg)),
				).
				OnClick(func() {
					openSig.Set(false)
					a.openAPIEnvDialog(a.activeAPIEnv().ID)
				})
			cfgRow.Children(func() {
				ui.Icon(Icon("sliders-horizontal")).Style(style.Width(13), style.Height(13), style.TextColor(style.Palette.TextMuted))
				ui.Text(locales.ApiConfigureEnvs()).Style(style.FontSize(12.5), style.TextColor(style.Palette.Text), style.Grow(1), style.SingleLine(true))
			})
		})
	})
}

func (a *App) apiWorkspaceTabStrip() {
	s := &a.apiState
	isNarrow := narrowReader()

	ui.Row().Style(style.NoShrink(true), style.Padding(0, 28, 10, 28), style.Gap(6), style.Align(style.Center)).Children(func() {
		// Requests picker button ("Requests (12) ▾") — replaces heavy permanent 3rd-column tree.
		reqLabel := func() string {
			a.readAPI()
			return locales.ApiRequestsPicker(len(s.activeRequests))
		}
		pickerBtn := ui.ButtonBase().Key("api-req-picker-btn").
			Label(reqLabel).Tooltip("Cmd/Ctrl+J").
			Style(
				style.Height(30), style.Padding(0, 10), style.Radius(9), style.Gap(6),
				style.Align(style.Center), style.Background(style.Palette.Background),
				style.BorderWidth(1), style.BorderColor(pal.Divider), style.NoShrink(true),
				style.Hover(style.Background(pal.Subtle)), colorFade,
			).
			OnClick(func() {
				req := initSig(&s.reqPickerOpen, false)
				req.Set(!req.Peek())
				initSig(&s.sourcePickerOpen, false).Set(false)
				initSig(&s.envPickerOpen, false).Set(false)
			})
		pickerBtn.Children(func() {
			ui.Icon(Icon("layers")).Style(style.Width(13), style.Height(13), style.TextColor(style.Palette.TextMuted))
			ui.Text(reqLabel).Style(style.FontSize(12), style.FontWeight(500), style.TextColor(style.Palette.Text), style.SingleLine(true))
			ui.Icon(Icon("chevron-down")).Style(style.Width(12), style.Height(12), style.TextColor(pal.TextFaint))
		})
		a.apiRequestPickerPopover(pickerBtn)

		ui.Box().Style(style.Width(1), style.Height(18), style.Background(pal.Divider), style.Margin(0, 2), style.NoShrink(true))

		// Open request tabs.
		ui.DynamicOn(func() string {
			a.readAPI()
			active := a.activeAPITab()
			activeID := ""
			if active != nil {
				activeID = active.id
			}
			maxTabs := 4
			if isNarrow() {
				maxTabs = 2
			}
			shown := s.tabs
			if len(shown) > maxTabs {
				idx := 0
				for i, tb := range s.tabs {
					if tb.id == activeID {
						idx = i
						break
					}
				}
				start := max(0, idx-maxTabs+1)
				end := min(len(s.tabs), start+maxTabs)
				shown = s.tabs[start:end]
			}
			var b strings.Builder
			b.WriteString(activeID)
			b.WriteByte('|')
			b.WriteString(strconv.Itoa(maxTabs))
			for _, tb := range shown {
				b.WriteByte('\n')
				b.WriteString(tb.id)
				b.WriteByte('|')
				b.WriteString(apiMethodLabel(tb.req))
				b.WriteByte('|')
				b.WriteString(tb.req.Name)
				b.WriteByte('|')
				b.WriteString(tb.req.URL)
				if tb.streamConnected {
					b.WriteString("|1")
				}
			}
			return b.String()
		}, func(_ string) {
			active := a.activeAPITab()
			activeID := ""
			if active != nil {
				activeID = active.id
			}
			maxTabs := 4
			if isNarrow() {
				maxTabs = 2
			}
			shown := s.tabs
			if len(shown) > maxTabs {
				idx := 0
				for i, tb := range s.tabs {
					if tb.id == activeID {
						idx = i
						break
					}
				}
				start := max(0, idx-maxTabs+1)
				end := min(len(s.tabs), start+maxTabs)
				shown = s.tabs[start:end]
			}

			for _, tb := range shown {
				isAct := tb.id == activeID
				mLabel := apiMethodLabel(tb.req)
				_, mfg := apiMethodBadgeColors(mLabel)
				title := strings.TrimSpace(tb.req.Name)
				if title == "" {
					title = tb.req.URL
				}
				// Avoid duplicating the HTTP method badge inside the tab title (e.g. "GET GET /").
				for _, m := range []string{"GET ", "POST ", "PUT ", "PATCH ", "DELETE ", "HEAD ", "OPTIONS ", "WS ", "SSE "} {
					if rest, ok := strings.CutPrefix(title, m); ok && strings.TrimSpace(rest) != "" {
						title = strings.TrimSpace(rest)
						break
					}
				}
				tabStyle := style.Of(style.Height(30), style.Radius(9), style.Align(style.Center), style.NoShrink(true))
				if isAct {
					tabStyle = style.Of(tabStyle, style.Background(style.Palette.Text))
				} else {
					tabStyle = style.Of(tabStyle, style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(pal.Divider))
				}
				ui.Row().Key("api-tab-wrap:" + tb.id).Style(tabStyle).Children(func() {
					selBtn := ui.ButtonBase().Key("api-tab-sel:"+tb.id).
						Label(mLabel+" "+title).
						Style(style.Height(30), style.Padding(0, 6, 0, 10), style.Gap(6), style.Align(style.Center)).
						OnClick(func() {
							s.activeTabID = tb.id
							a.NotifyAPI()
						})
					selBtn.Children(func() {
						if tb.streamConnected {
							ui.Box().Style(style.Width(6), style.Height(6), style.Radius(3), style.Background(style.Palette.Success), style.NoShrink(true))
						}
						mc := mfg
						if isAct && mLabel == http.MethodGet {
							mc = style.Palette.Success
						}
						ui.Text(mLabel).Style(style.Font(FontMono), style.FontSize(10.5), style.FontWeight(700), style.TextColor(mc), style.SingleLine(true))
						tc := style.Palette.Text
						if isAct {
							tc = style.Palette.Background
						}
						tipIfTruncated(ui.Text(title).Style(style.Font(FontMono), style.FontSize(11.5), style.FontWeight(500), style.TextColor(tc), style.SingleLine(true), style.MaxWidth(135)), title)
					})

					closeStyle := style.Of(
						style.Width(22), style.Height(22), style.Radius(6),
						style.Align(style.Center), style.Justify(style.Center),
						style.Margin(0, 4, 0, 0), colorFade,
					)
					if isAct {
						closeStyle = style.Of(
							closeStyle,
							style.TextColor(style.Palette.Background.Alpha(0.65)),
							style.Hover(style.Background(style.Palette.Background.Alpha(0.16)), style.TextColor(style.Palette.Background)),
						)
					} else {
						closeStyle = style.Of(
							closeStyle,
							style.TextColor(pal.TextFaint),
							style.Hover(style.Background(pal.Muted), style.TextColor(style.Palette.Text)),
						)
					}
					closeBtn := ui.ButtonBase().Key("api-tab-close:" + tb.id).
						Label(locales.OpClose()).Tooltip(locales.OpClose()).
						Style(closeStyle).
						OnClick(func() {
							a.closeAPITab(tb.id)
							a.NotifyAPI()
						})
					closeBtn.Children(func() {
						ui.Icon(Icon("x")).Style(style.Width(11), style.Height(11))
					})
				})
			}
		})

		// "+" new request tab button.
		addTabBtn := ui.ButtonBase().Key("api-tab-add").
			Label(locales.ApiNewRequest()).Tooltip(locales.ApiNewRequest()+" (Cmd/Ctrl+T)").
			Style(
				style.Width(30), style.Height(30), style.Radius(9),
				style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true),
				style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(pal.Divider),
				style.Hover(style.Background(pal.Subtle)), colorFade,
			).
			OnClick(func() {
				a.openBlankAPITab()
				a.NotifyAPI()
			})
		addTabBtn.Children(func() {
			ui.Icon(Icon("plus")).Style(style.Width(14), style.Height(14), style.TextColor(style.Palette.TextMuted))
		})
	})
}

func (a *App) apiRequestPickerPopover(anchor ui.Element) {
	s := &a.apiState
	openSig := initSig(&s.reqPickerOpen, false)
	styledPopover(anchor, openSig, func() {
		searchSig := ui.NewSignal("")
		ui.Show(func() bool { a.readAPI(); return len(s.activeRequests) == 0 }, func() {
			ui.Column().Style(style.Width(220), style.Gap(2)).Children(func() {
				addRow := ui.ButtonBase().Key("api-req-opt:new").
					Label(locales.ApiNewRequest()).
					Style(
						style.Direction(style.Horizontal), style.Width(style.Fill), style.Padding(7, 10),
						style.Radius(8), style.Gap(8), style.Align(style.Center),
						style.Hover(style.Background(colorMenuHoverBg)),
					).
					OnClick(func() {
						openSig.Set(false)
						a.openBlankAPITab()
						a.NotifyAPI()
					})
				addRow.Children(func() {
					ui.Icon(Icon("plus")).Style(style.Width(13), style.Height(13), style.TextColor(style.Palette.TextMuted))
					ui.Text(locales.ApiNewRequest()).Style(style.FontSize(12.5), style.TextColor(style.Palette.Text), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
				})

				impRow := ui.ButtonBase().Key("api-req-opt:import").
					Label(locales.ApiImport()).
					Style(
						style.Direction(style.Horizontal), style.Width(style.Fill), style.Padding(7, 10),
						style.Radius(8), style.Gap(8), style.Align(style.Center),
						style.Hover(style.Background(colorMenuHoverBg)),
					).
					OnClick(func() {
						openSig.Set(false)
						s.importDlg = apiImportDlgState{open: true, tab: 0}
						a.NotifyAPI()
					})
				impRow.Children(func() {
					ui.Icon(Icon("file-text")).Style(style.Width(13), style.Height(13), style.TextColor(style.Palette.TextMuted))
					ui.Text(locales.ApiImport()).Style(style.FontSize(12.5), style.TextColor(style.Palette.Text), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
				})
			})
		}, func() {
			ui.Column().Style(style.Width(300), style.Gap(6)).Children(func() {
				ui.TextInput(searchSig).
					Placeholder(locales.ApiSearchPlaceholder()).
					Key("api-req-picker-search").
					Style(style.Width(style.Fill), style.Height(controlHeight))
				ui.ScrollView().Key("api-req-picker-list").Style(style.MaxHeight(320), style.Width(style.Fill)).Children(func() {
					ui.Column().Style(style.Gap(2), style.Width(style.Fill)).Children(func() {
						ui.For(func() []apiclient.Request {
							a.readAPI()
							q := strings.ToLower(strings.TrimSpace(searchSig.Get()))
							if q == "" {
								return s.activeRequests
							}
							var out []apiclient.Request
							for _, r := range s.activeRequests {
								if strings.Contains(strings.ToLower(r.Method+" "+r.Name+" "+r.URL), q) {
									out = append(out, r)
								}
							}
							return out
						}, func(r apiclient.Request) string {
							return r.ID
						}, func(r apiclient.Request) {
							mLabel := apiMethodLabel(r)
							_, mfg := apiMethodBadgeColors(mLabel)
							row := ui.ButtonBase().Key("api-req-opt:"+r.ID).
								Label(r.Name).
								Style(
									style.Direction(style.Horizontal), style.Width(style.Fill), style.Padding(7, 8),
									style.Radius(7), style.Gap(8), style.Align(style.Center),
									style.Hover(style.Background(colorMenuHoverBg)),
								).
								OnClick(func() {
									openSig.Set(false)
									a.openAPIRequestTab(r, s.activeSourceID)
									a.NotifyAPI()
								})
							row.Children(func() {
								ui.Text(mLabel).Style(style.Font(FontMono), style.FontSize(10.5), style.FontWeight(700), style.TextColor(mfg), style.Width(42), style.NoShrink(true))
								ui.Column().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
									tipIfTruncated(ui.Text(r.Name).Style(style.FontSize(12), style.FontWeight(500), style.TextColor(style.Palette.Text), style.SingleLine(true)), r.Name)
									tipIfTruncated(ui.Text(r.URL).Style(style.Font(FontMono), style.FontSize(10.5), style.TextColor(pal.TextFaint), style.SingleLine(true)), r.URL)
								})
							})
						})
					})
				})
			})
		})
	})
}

func (a *App) apiWorkspaceProdBanner() {
	s := &a.apiState
	isUnlocked := func() bool { a.readAPI(); return s.prodUnlocked }
	fgCol := func() style.Color {
		if isUnlocked() {
			return pal.WarningText
		}
		return pal.DangerText
	}
	ui.Box().Style(style.Padding(0, 28, 10, 28), style.NoShrink(true)).Children(func() {
		ui.Row().Style(
			style.Width(style.Fill), style.Padding(8, 12), style.Radius(9),
			style.BorderWidth(1), style.Gap(10), style.Align(style.Center),
			style.Background(func() style.Color {
				if isUnlocked() {
					return pal.WarningSoft
				}
				return pal.DangerSoft
			}),
			style.BorderColor(func() style.Color {
				return fgCol().Alpha(0.25)
			}),
		).Children(func() {
			ui.Icon(Icon("shield")).Style(style.Width(14), style.Height(14), style.TextColor(fgCol), style.NoShrink(true))
			ui.Text(func() string {
				if isUnlocked() {
					return locales.ApiProdUnlockedBanner()
				}
				return locales.ApiProdBanner()
			}).Style(style.FontSize(12), style.FontWeight(500), style.TextColor(fgCol), style.Grow(1), style.MinWidth(0))
			ui.Button(func() string {
				if isUnlocked() {
					return locales.ApiProdRelock()
				}
				return locales.ApiProdUnlockSession()
			}).Key("api-prod-toggle-unlock").Style(style.Height(24), style.NoShrink(true)).OnClick(func() {
				s.prodUnlocked = !s.prodUnlocked
				a.NotifyAPI()
			})
		})
	})
}

func (a *App) apiRequestIsland(tab *apiOpenTab) {
	c := ui.Current()
	s := &a.apiState

	methodSig := ui.NewSignal(tab.methodSel)
	urlSig := ui.NewSignal(tab.req.URL)
	reqSubTabSig := ui.NewSignal(tab.reqSubTab)
	ui.Watch(a.readAPI, func(_, _ uint64) {
		methodSig.Set(tab.methodSel)
		urlSig.Set(tab.req.URL)
		reqSubTabSig.Set(tab.reqSubTab)
	})

	ui.Column().Key("api-req-island:"+tab.id).Style(style.NoShrink(true), style.Radius(12), style.Overflow(style.Clip), style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(pal.Divider)).Children(func() {
		// URL & method bar.
		ui.Row().Style(style.Padding(12, 14), style.Gap(8), style.Align(style.Center), style.Width(style.Fill)).Children(func() {
			methods := []string{"GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS", "WS", "SSE"}
			styledSelect(methodSig, methods).Style(style.Width(94), style.Height(32), style.NoShrink(true)).OnChange(func() {
				v := methodSig.Peek()
				tab.methodSel = v
				switch v {
				case "WS":
					tab.req.Protocol = apiclient.ProtocolWS
					tab.req.Method = http.MethodGet
				case "SSE":
					tab.req.Protocol = apiclient.ProtocolSSE
					tab.req.Method = http.MethodGet
				default:
					tab.req.Protocol = apiclient.ProtocolHTTP
					tab.req.Method = v
				}
				tab.dirty = true
				a.NotifyAPI()
			})

			ui.TextInput(urlSig).
				Placeholder(locales.ApiURLPlaceholder()).
				OnSubmit(func() { a.triggerAPISend(tab) }).
				Key("api-url-in:"+tab.id).
				Style(style.Font(FontMono), style.Height(32), style.Grow(1), style.MinWidth(0)).
				OnChange(func() {
					v := urlSig.Peek()
					tab.req.URL = v
					// Smart paste: pasting a curl command directly into the URL bar parses it in place.
					if trimmed := strings.TrimSpace(v); strings.HasPrefix(trimmed, "curl ") {
						if parsed, err := apiclient.ParseCurl(trimmed); err == nil {
							parsed.ID = tab.req.ID
							tab.req = parsed
							tab.syncDraftFromRequest()
							tab.bodyEditor = nil
							c.Toast(locales.ApiImportTabCurl())
						}
					}
					tab.dirty = true
					a.NotifyAPI()
				})

			type sendBtnKey struct {
				proto     string
				connected bool
				running   bool
				prodGuard bool
			}
			ui.DynamicOn(func() sendBtnKey {
				a.readAPI()
				env := a.activeAPIEnv()
				return sendBtnKey{
					proto:     apiclient.NormalizeProtocol(tab.req.Protocol),
					connected: tab.streamConnected,
					running:   tab.running,
					prodGuard: apiclient.RequiresProdConfirm(env, tab.req.Method, s.prodUnlocked),
				}
			}, func(k sendBtnKey) {
				switch {
				case k.proto != apiclient.ProtocolHTTP && k.connected:
					ui.Button(locales.ApiDisconnect()).Key("api-stream-disc:"+tab.id).Style(style.Height(32), style.NoShrink(true)).OnClick(func() {
						a.disconnectAPIStream(tab)
					})
				case k.proto != apiclient.ProtocolHTTP:
					ui.PrimaryButton(locales.ApiConnect()).Key("api-stream-conn:"+tab.id).Style(style.Height(32), style.NoShrink(true)).OnClick(func() {
						a.triggerAPISend(tab)
					})
				case k.running:
					ui.Button(locales.ApiCancel()+" (Esc)").Key("api-cancel-btn:"+tab.id).Style(style.Height(32), style.NoShrink(true)).OnClick(func() {
						if a.CancelAPIRequest != nil {
							a.CancelAPIRequest(tab.id)
						}
					})
				case k.prodGuard:
					btn := ui.ButtonBase().Key("api-send-prod:"+tab.id).
						Label(locales.ApiSendProd()).
						Style(style.Height(32), style.Padding(0, 14), style.Radius(8), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true), style.Background(style.Palette.Danger)).
						OnClick(func() {
							a.triggerAPISend(tab)
						})
					btn.Children(func() {
						ui.Text(locales.ApiSendProd()).Style(style.FontSize(12), style.FontWeight(600), style.TextColor(style.Hex("#FFFFFF")), style.SingleLine(true))
					})
				default:
					ui.PrimaryButton(locales.ApiSend()).Key("api-send-btn:"+tab.id).Style(style.Height(32), style.NoShrink(true)).
						Tooltip("Cmd/Ctrl+Enter").OnClick(func() {
						a.triggerAPISend(tab)
					})
				}
			})

			// Overflow menu: Copy as curl, Copy as curl (with secrets), Save .http.
			moreBtn := ui.ButtonBase().Key("api-req-more:"+tab.id).
				Label("Actions").Tooltip(locales.ApiCopyCurl()).
				Style(
					style.Width(32), style.Height(32), style.Radius(8),
					style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true),
					style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(pal.Divider),
					style.Hover(style.Background(pal.Subtle)), colorFade,
				).
				OnClick(func() {
					more := initSig(&s.moreMenuOpen, false)
					more.Set(!more.Peek())
				})
			moreBtn.Children(func() {
				ui.Icon(Icon("ellipsis")).Style(style.Width(14), style.Height(14), style.TextColor(style.Palette.TextMuted))
			})
			a.apiRequestMorePopover(moreBtn, tab)
		})

		// Template variable chips preview (shows resolved values for {{vars}} in URL).
		ui.DynamicOn(func() string {
			a.readAPI()
			url := urlSig.Get()
			varsInURL := apiclient.ExtractTemplateVars(url)
			if len(varsInURL) == 0 {
				return ""
			}
			env := a.activeAPIEnv()
			isProd := strings.EqualFold(env.Kind, store.APIEnvProd)
			resolved, secrets := a.apiResolvedVarsForEnv(env)
			var b strings.Builder
			if isProd {
				b.WriteString("P|")
			} else {
				b.WriteString("N|")
			}
			for _, name := range varsInURL {
				b.WriteString(name)
				if val, ok := resolved[name]; ok {
					b.WriteByte('=')
					b.WriteString(apiclient.MaskSecrets(val, secrets))
				} else {
					b.WriteString("=?")
				}
				b.WriteByte('\n')
			}
			if tab.copiedNote != "" && time.Since(tab.copiedAt) < 3*time.Second {
				b.WriteString("\x1f")
				b.WriteString(tab.copiedNote)
			}
			return b.String()
		}, func(chipKey string) {
			if chipKey == "" {
				return
			}
			varsInURL := apiclient.ExtractTemplateVars(urlSig.Peek())
			if len(varsInURL) == 0 {
				return
			}
			env := a.activeAPIEnv()
			isProd := strings.EqualFold(env.Kind, store.APIEnvProd)
			resolved, secrets := a.apiResolvedVarsForEnv(env)
			ui.Row().Style(style.Padding(0, 14, 8, 14), style.Gap(6), style.Align(style.Center)).Children(func() {
				for _, name := range varsInURL {
					val, ok := resolved[name]
					disp := "{{" + name + "}}"
					tip := disp + " (unset)"
					if ok {
						tip = disp + " = " + apiclient.MaskSecrets(val, secrets)
					}
					chipBg := pal.AccentSoft
					chipFg := pal.AccentInk
					if isProd {
						chipBg = pal.DangerSoft
						chipFg = pal.DangerText
					} else if !ok {
						chipBg = pal.WarningSoft
						chipFg = pal.WarningText
					}
					ui.Box().Style(style.Padding(2, 7), style.Radius(5), style.Background(chipBg)).Tooltip(tip).Children(func() {
						ui.Text(disp).Style(style.Font(FontMono), style.FontSize(10.5), style.FontWeight(600), style.TextColor(chipFg))
					})
				}
				if tab.copiedNote != "" && time.Since(tab.copiedAt) < 3*time.Second {
					ui.Spacer()
					ui.Text(tab.copiedNote).Style(style.FontSize(11), style.TextColor(pal.SuccessText))
				}
			})
		})

		// Sliding segmented sub-tabs (standard Hearth segments widget — smooth indicator, zero shift).
		ui.Row().Style(style.Padding(0, 14, 10, 14), style.Gap(8), style.Align(style.Center), style.BorderColor(pal.Line), style.BorderWidth(0, 0, 1, 0)).Children(func() {
			type subSegKey struct {
				params  int
				headers int
			}
			ui.DynamicOn(func() subSegKey {
				a.readAPI()
				return subSegKey{params: len(tab.req.Params), headers: len(tab.req.Headers)}
			}, func(k subSegKey) {
				segs := []segment{
					{locales.ApiTabParams(), positiveCount(k.params)},
					{locales.ApiTabHeaders(), positiveCount(k.headers)},
					{locales.ApiTabAuth(), ""},
					{locales.ApiTabBody(), ""},
					{locales.ApiTabSettings(), ""},
				}
				segments("api-req-sub:"+tab.id, reqSubTabSig, segs).OnChange(func() {
					tab.reqSubTab = reqSubTabSig.Peek()
					a.NotifyAPI()
				})
			})
			ui.Spacer()
			type saveActionKey struct {
				kind     apiSourceKind
				filePath string
				colID    string
				dirty    bool
			}
			ui.DynamicOn(func() saveActionKey {
				a.readAPI()
				return saveActionKey{
					kind:     s.activeSourceKind,
					filePath: s.activeFilePath,
					colID:    s.activeColID,
					dirty:    tab.dirty,
				}
			}, func(k saveActionKey) {
				if k.kind == apiSourceHTTPFile && k.filePath != "" {
					ui.Button(locales.ApiSaveHttpFile()).Key("api-save-http:"+tab.id).Style(style.Height(controlHeight), style.NoShrink(true)).OnClick(func() {
						a.saveActiveHTTPFile(tab)
					})
				} else if k.kind == apiSourceCollection && k.colID != "" && k.dirty {
					ui.Button(locales.SettingsSave()).Key("api-save-col:"+tab.id).Style(style.Height(controlHeight), style.NoShrink(true)).OnClick(func() {
						a.saveTabToCollection(tab)
					})
				} else if k.colID == "" && k.filePath == "" {
					saveBtn := ui.Button(locales.ApiSaveToCollection()).Key("api-save-to-col:"+tab.id).Style(style.Height(controlHeight), style.NoShrink(true)).OnClick(func() {
						if len(a.APICollections) == 0 {
							s.newColDlg = apiNewColDlgState{open: true}
							a.NotifyAPI()
							return
						}
						save := initSig(&s.saveColOpen, false)
						save.Set(!save.Peek())
					})
					a.apiSaveToColPopover(saveBtn, tab)
				}
			})
		})

		// Sub-tab body content.
		ui.Box().Style(style.Padding(12, 14), style.Width(style.Fill)).Children(func() {
			ui.DynamicOn(reqSubTabSig.Get, func(sub int) {
				switch sub {
				case 0:
					a.apiKVEditor(tab, tab.id+":params", &tab.req.Params, locales.ApiAddParam())
				case 1:
					a.apiKVEditor(tab, tab.id+":headers", &tab.req.Headers, locales.ApiAddHeader())
				case 2:
					a.apiAuthEditor(tab)
				case 3:
					a.apiBodyEditor(tab)
				case 4:
					a.apiSettingsEditor(tab)
				}
			})
		})

		// Footer: file path / resolved URL preview.
		ui.Show(func() bool { a.readAPI(); return s.activeFilePath != "" }, func() {
			ui.Row().Style(style.Padding(8, 14), style.BorderColor(pal.Line), style.Align(style.Center), style.BorderWidth(1, 0, 0, 0)).Children(func() {
				short := func() string { a.readAPI(); return tilde(s.activeFilePath, a.Home) }
				full := func() string { a.readAPI(); return s.activeFilePath }
				tipIfTruncated(ui.Text(short).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint), style.Grow(1), style.MinWidth(0), style.SingleLine(true)), full)
			})
		})
	})
}

func positiveCount(n int) string {
	if n <= 0 {
		return ""
	}
	return strconv.Itoa(n)
}

func (a *App) apiSaveToColPopover(anchor ui.Element, tab *apiOpenTab) {
	c := ui.Current()
	s := &a.apiState
	openSig := initSig(&s.saveColOpen, false)
	styledPopover(anchor, openSig, func() {
		ui.Column().Style(style.Width(220), style.Gap(2)).Children(func() {
			ui.For(func() []store.APICollection {
				a.readAPI()
				return a.APICollections
			}, func(col store.APICollection) string {
				return col.ID
			}, func(col store.APICollection) {
				row := ui.ButtonBase().Key("api-save-col-opt:"+col.ID).
					Label(col.Name).
					Style(
						style.Direction(style.Horizontal), style.Width(style.Fill), style.Padding(7, 10),
						style.Radius(8), style.Gap(8), style.Align(style.Center),
						style.Hover(style.Background(colorMenuHoverBg)),
					).
					OnClick(func() {
						openSig.Set(false)
						s.activeSourceKind = apiSourceCollection
						s.activeSourceID = "col:" + col.ID
						s.activeSourceName = col.Name
						s.activeColID = col.ID
						a.saveTabToCollection(tab)
						c.Toast(col.Name)
					})
				row.Children(func() {
					ui.Icon(Icon("layers")).Style(style.Width(13), style.Height(13), style.TextColor(style.Palette.TextMuted))
					ui.Text(col.Name).Style(style.FontSize(12.5), style.TextColor(style.Palette.Text), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
				})
			})
			ui.Box().Style(style.Height(1), style.Width(style.Fill), style.Background(pal.Line), style.Margin(4, 0))
			newRow := ui.ButtonBase().Key("api-save-col-new").
				Label(locales.ApiNewCollection()).
				Style(
					style.Direction(style.Horizontal), style.Width(style.Fill), style.Padding(7, 10),
					style.Radius(8), style.Gap(8), style.Align(style.Center),
					style.Hover(style.Background(colorMenuHoverBg)),
				).
				OnClick(func() {
					openSig.Set(false)
					s.newColDlg = apiNewColDlgState{open: true}
					a.NotifyAPI()
				})
			newRow.Children(func() {
				ui.Icon(Icon("plus")).Style(style.Width(13), style.Height(13), style.TextColor(style.Palette.TextMuted))
				ui.Text(locales.ApiNewCollection()).Style(style.FontSize(12.5), style.TextColor(style.Palette.Text), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
			})
		})
	})
}

func (a *App) apiRequestMorePopover(anchor ui.Element, tab *apiOpenTab) {
	c := ui.Current()
	s := &a.apiState
	openSig := initSig(&s.moreMenuOpen, false)
	styledPopover(anchor, openSig, func() {
		ui.Column().Style(style.Width(230), style.Gap(2)).Children(func() {
			menuBtn := func(key, iconName, label string, onClick func()) {
				b := ui.ButtonBase().Key(key).
					Label(label).
					Style(
						style.Width(style.Fill), style.Padding(7, 10), style.Radius(8),
						style.Gap(8), style.Align(style.Center),
						style.Hover(style.Background(colorMenuHoverBg)),
					).
					OnClick(func() {
						openSig.Set(false)
						onClick()
					})
				b.Children(func() {
					ui.Icon(Icon(iconName)).Style(style.Width(13), style.Height(13), style.TextColor(style.Palette.TextMuted))
					ui.Text(label).Style(style.FontSize(12.5), style.TextColor(style.Palette.Text), style.Grow(1), style.SingleLine(true))
				})
			}

			menuBtn("api-copy-curl", "copy", locales.ApiCopyCurl(), func() {
				tab.syncBodyFromEditor()
				vars, secrets := a.apiResolvedVarsForEnv(a.activeAPIEnv())
				cmd := apiclient.ToCurl(tab.req, vars, secrets, false)
				c.WriteClipboard(cmd)
				c.Toast(locales.ApiCopiedCurl())
			})
			menuBtn("api-copy-curl-sec", "key-round", locales.ApiCopyCurlSecrets(), func() {
				tab.syncBodyFromEditor()
				vars, secrets := a.apiResolvedVarsForEnv(a.activeAPIEnv())
				cmd := apiclient.ToCurl(tab.req, vars, secrets, true)
				c.WriteClipboard(cmd)
				c.Toast(locales.PrepareCopied())
			})
			ui.Show(func() bool { a.readAPI(); return s.activeSourceKind == apiSourceHTTPFile && s.activeFilePath != "" }, func() {
				menuBtn("api-menu-save-http", "file-text", locales.ApiSaveHttpFile(), func() {
					a.saveActiveHTTPFile(tab)
				})
			})
		})
	})
}

func (a *App) apiKVEditor(tab *apiOpenTab, keyPrefix string, list *[]store.APIKeyValue, addLabel string) {
	markDirty := func() {
		if !tab.dirty {
			tab.dirty = true
			a.NotifyAPI()
		}
	}

	ui.Column().Style(style.Gap(6), style.Width(style.Fill)).Children(func() {
		type kvKey struct {
			count int
			rev   uint64
		}
		ui.DynamicOn(func() kvKey {
			a.readAPI()
			return kvKey{count: len(*list), rev: tab.kvRev}
		}, func(k kvKey) {
			if k.count == 0 {
				return
			}
			ui.ScrollView().Key(keyPrefix+":scroll").Style(style.MaxHeight(136), style.Width(style.Fill)).Children(func() {
				ui.Column().Style(style.Gap(6), style.Padding(0, 14, 0, 0), style.Width(style.Fill)).Children(func() {
					for i := 0; i < k.count; i++ {
						idx := i
						rowKey := fmt.Sprintf("%s-%d", keyPrefix, idx)
						var initEn bool
						var initKey, initVal string
						if idx < len(*list) {
							initEn = (*list)[idx].Enabled
							initKey = (*list)[idx].Key
							initVal = (*list)[idx].Value
						}
						enSig := ui.NewSignal(initEn)
						keySig := ui.NewSignal(initKey)
						valSig := ui.NewSignal(initVal)

						ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Width(style.Fill)).Children(func() {
							ui.Checkbox(enSig, "").Key(rowKey + ":en").OnChange(func() {
								if idx < len(*list) {
									(*list)[idx].Enabled = enSig.Peek()
									markDirty()
								}
							})
							ui.TextInput(keySig).
								Placeholder(locales.ApiKeyPlaceholder()).
								Key(rowKey+":k").
								Style(style.Font(FontMono), style.Height(controlHeight), style.Width(180)).
								OnChange(func() {
									if idx < len(*list) {
										(*list)[idx].Key = keySig.Peek()
										markDirty()
									}
								})
							ui.TextInput(valSig).
								Placeholder(locales.ApiValuePlaceholder()).
								Key(rowKey+":v").
								Style(style.Font(FontMono), style.Height(controlHeight), style.Grow(1), style.MinWidth(0)).
								OnChange(func() {
									if idx < len(*list) {
										(*list)[idx].Value = valSig.Peek()
										markDirty()
									}
								})
							delBtn := ui.ButtonBase().Key(rowKey+":del").
								Label(locales.KubeBulkDelete()).Tooltip(locales.KubeBulkDelete()).
								Style(
									style.Width(controlHeight), style.Height(controlHeight), style.Radius(6),
									style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true),
									style.TextColor(style.Palette.TextMuted),
									style.Hover(style.Background(pal.DangerSoft), style.TextColor(style.Palette.Danger)),
									colorFade,
								).
								OnClick(func() {
									if idx >= 0 && idx < len(*list) {
										*list = slices.Delete(*list, idx, idx+1)
										tab.kvRev++
										tab.dirty = true
										a.NotifyAPI()
									}
								})
							delBtn.Children(func() {
								ui.Icon(Icon("trash-2")).Style(style.Width(14), style.Height(14))
							})
						})
					}
				})
			})
		})
		ui.Row().Children(func() {
			ui.Button("+ " + addLabel).Key(keyPrefix + ":add").Style(style.Height(controlHeight)).OnClick(func() {
				*list = append(*list, store.APIKeyValue{Enabled: true})
				tab.kvRev++
				tab.dirty = true
				a.NotifyAPI()
			})
		})
	})
}

func (a *App) apiAuthEditor(tab *apiOpenTab) {
	authOpts := []string{apiclient.AuthNone, apiclient.AuthBearer, apiclient.AuthBasic, apiclient.AuthAPIKey, apiclient.AuthOAuth2}

	markDirty := func() {
		if !tab.dirty {
			tab.dirty = true
			a.NotifyAPI()
		}
	}

	authTypeSig := ui.NewSignal(tab.authTypeSel)
	ui.Watch(a.readAPI, func(_, _ uint64) { authTypeSig.Set(tab.authTypeSel) })

	ui.Column().Style(style.Gap(10), style.Width(style.Fill)).Children(func() {
		ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
			styledSelectWith("", authTypeSig, authOpts, func(opt string) (string, string) {
				switch opt {
				case apiclient.AuthBearer:
					return "lucide/key-round", locales.ApiAuthBearer()
				case apiclient.AuthBasic:
					return "lucide/user", locales.ApiAuthBasic()
				case apiclient.AuthAPIKey:
					return "lucide/key-round", locales.ApiAuthAPIKey()
				case apiclient.AuthOAuth2:
					return "lucide/shield", locales.ApiAuthOAuth2()
				default:
					return "lucide/minus", locales.ApiAuthNone()
				}
			}).Style(style.Width(240), style.Height(controlHeight)).OnChange(func() {
				v := authTypeSig.Peek()
				tab.authTypeSel = v
				tab.req.Auth.Type = v
				tab.dirty = true
				a.NotifyAPI()
			})
		})

		ui.DynamicOn(func() string { a.readAPI(); return tab.req.Auth.Type }, func(authType string) {
			switch authType {
			case apiclient.AuthBearer:
				tokenSig := ui.NewSignal(tab.req.Auth.Token)
				ui.TextInput(tokenSig).
					Placeholder("{{token}}").
					Key("api-auth-bearer:"+tab.id).
					Style(style.Font(FontMono), style.Width(style.Fill), style.Height(controlHeight)).
					OnChange(func() { tab.req.Auth.Token = tokenSig.Peek(); markDirty() })
			case apiclient.AuthBasic:
				userSig := ui.NewSignal(tab.req.Auth.Username)
				passSig := ui.NewSignal(tab.req.Auth.Password)
				ui.Row().Style(style.Gap(8), style.Width(style.Fill)).Children(func() {
					ui.TextInput(userSig).
						Placeholder("username").
						Key("api-auth-user:"+tab.id).
						Style(style.Font(FontMono), style.Grow(1), style.Height(controlHeight)).
						OnChange(func() { tab.req.Auth.Username = userSig.Peek(); markDirty() })
					ui.TextInput(passSig).
						Placeholder("{{password}}").
						Key("api-auth-pass:"+tab.id).
						Style(style.Font(FontMono), style.Grow(1), style.Height(controlHeight)).
						OnChange(func() { tab.req.Auth.Password = passSig.Peek(); markDirty() })
				})
			case apiclient.AuthAPIKey:
				akNameSig := ui.NewSignal(tab.req.Auth.APIKeyName)
				akValSig := ui.NewSignal(tab.req.Auth.APIKeyValue)
				akInSig := ui.NewSignal(tab.apiKeyInSel)
				ui.Row().Style(style.Gap(8), style.Width(style.Fill)).Children(func() {
					ui.TextInput(akNameSig).
						Placeholder("X-API-Key").
						Key("api-auth-akn:"+tab.id).
						Style(style.Font(FontMono), style.Width(180), style.Height(controlHeight)).
						OnChange(func() { tab.req.Auth.APIKeyName = akNameSig.Peek(); markDirty() })
					ui.TextInput(akValSig).
						Placeholder("{{apiKey}}").
						Key("api-auth-akv:"+tab.id).
						Style(style.Font(FontMono), style.Grow(1), style.Height(controlHeight)).
						OnChange(func() { tab.req.Auth.APIKeyValue = akValSig.Peek(); markDirty() })
					styledSelect(akInSig, []string{"header", "query"}).
						Style(style.Width(100), style.Height(controlHeight)).
						OnChange(func() {
							v := akInSig.Peek()
							tab.apiKeyInSel = v
							tab.req.Auth.APIKeyIn = v
							markDirty()
						})
				})
			case apiclient.AuthOAuth2:
				oauthURLSig := ui.NewSignal(tab.req.Auth.OAuthTokenURL)
				oauthCIDSig := ui.NewSignal(tab.req.Auth.OAuthClientID)
				oauthSecSig := ui.NewSignal(tab.req.Auth.OAuthSecretRef)
				oauthScopeSig := ui.NewSignal(tab.req.Auth.OAuthScope)
				ui.Column().Style(style.Gap(8), style.Width(style.Fill)).Children(func() {
					ui.TextInput(oauthURLSig).
						Placeholder(locales.ApiOAuthTokenURL()).
						Key("api-oauth-url:"+tab.id).
						Style(style.Font(FontMono), style.Width(style.Fill), style.Height(controlHeight)).
						OnChange(func() { tab.req.Auth.OAuthTokenURL = oauthURLSig.Peek(); markDirty() })
					ui.Row().Style(style.Gap(8), style.Width(style.Fill)).Children(func() {
						ui.TextInput(oauthCIDSig).
							Placeholder(locales.ApiOAuthClientID()).
							Key("api-oauth-cid:"+tab.id).
							Style(style.Font(FontMono), style.Grow(1), style.Height(controlHeight)).
							OnChange(func() { tab.req.Auth.OAuthClientID = oauthCIDSig.Peek(); markDirty() })
						ui.TextInput(oauthSecSig).
							Placeholder(locales.ApiOAuthClientSecret()).
							Key("api-oauth-sec:"+tab.id).
							Style(style.Font(FontMono), style.Grow(1), style.Height(controlHeight)).
							OnChange(func() { tab.req.Auth.OAuthSecretRef = oauthSecSig.Peek(); markDirty() })
					})
					ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Width(style.Fill)).Children(func() {
						ui.TextInput(oauthScopeSig).
							Placeholder(locales.ApiOAuthScope()).
							Key("api-oauth-scope:"+tab.id).
							Style(style.Font(FontMono), style.Grow(1), style.Height(controlHeight)).
							OnChange(func() { tab.req.Auth.OAuthScope = oauthScopeSig.Peek(); markDirty() })
						ui.Button(locales.ApiOAuthFetchToken()).Key("api-oauth-fetch:" + tab.id).Style(style.Height(controlHeight)).
							Disabled(func() bool { a.readAPI(); return tab.oauthFetching }).
							OnClick(func() {
								a.fetchOAuth2ForTab(tab, a.activeAPIEnv())
							})
					})
					ui.Show(func() bool { a.readAPI(); return tab.oauthNotice != "" }, func() {
						ui.Text(func() string { a.readAPI(); return tab.oauthNotice }).Style(style.FontSize(11.5), style.TextColor(pal.InfoText))
					})
				})
			default:
				ui.Text(locales.ApiAuthNone()).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
			}
		})
	})
}

func (a *App) apiBodyEditor(tab *apiOpenTab) {
	bodyTypes := []string{apiclient.BodyNone, apiclient.BodyJSON, apiclient.BodyGraphQL, apiclient.BodyText, apiclient.BodyForm}

	bodyTypeSig := ui.NewSignal(tab.bodyTypeSel)
	ui.Watch(a.readAPI, func(_, _ uint64) { bodyTypeSig.Set(tab.bodyTypeSel) })

	ui.Column().Style(style.Gap(8), style.Width(style.Fill)).Children(func() {
		ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
			styledSelectWith("", bodyTypeSig, bodyTypes, func(opt string) (string, string) {
				switch opt {
				case apiclient.BodyJSON:
					return "lucide/code-xml", locales.ApiBodyJSON()
				case apiclient.BodyGraphQL:
					return "lucide/code-xml", locales.ApiBodyGraphQL()
				case apiclient.BodyText:
					return "lucide/file-text", locales.ApiBodyText()
				case apiclient.BodyForm:
					return "lucide/layers", locales.ApiBodyForm()
				default:
					return "lucide/minus", locales.ApiBodyNone()
				}
			}).Style(style.Width(180), style.Height(controlHeight)).OnChange(func() {
				v := bodyTypeSig.Peek()
				tab.syncBodyFromEditor()
				tab.bodyTypeSel = v
				tab.req.BodyType = v
				if tab.bodyEditor != nil && tab.bodyEditor.Buffer != nil {
					tab.bodyEditor.Buffer.SetLanguage(editor.LanguageFor(bodyLangFile(v)))
					tab.bodyEditor.Refresh()
				}
				tab.dirty = true
				a.NotifyAPI()
			})
		})

		ui.DynamicOn(func() string {
			a.readAPI()
			return apiclient.NormalizeBodyType(tab.req.BodyType)
		}, func(bt string) {
			if bt == apiclient.BodyNone {
				return
			}
			ed := tab.ensureBodyEditor()
			ui.Box().Style(style.Height(150), style.Width(style.Fill), style.Radius(8), style.Overflow(style.Clip), style.BorderWidth(1), style.BorderColor(pal.Divider)).Children(func() {
				editor.View(ed).Key("api-body-ed:"+tab.id).Style(style.Width(style.Fill), style.Height(style.Fill))
			})
			if bt == apiclient.BodyGraphQL {
				gqlVarsSig := ui.NewSignal(tab.req.GraphQLVars)
				ui.Text(locales.ApiGraphQLVars()).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
				ui.TextInput(gqlVarsSig).
					Placeholder(`{"id": "1"}`).
					Key("api-gql-vars:"+tab.id).
					Style(style.Font(FontMono), style.Width(style.Fill), style.Height(controlHeight)).
					OnChange(func() {
						tab.req.GraphQLVars = gqlVarsSig.Peek()
						if !tab.dirty {
							tab.dirty = true
							a.NotifyAPI()
						}
					})
			}
		})
	})
}

func (a *App) apiSettingsEditor(tab *apiOpenTab) {
	markDirty := func() {
		if !tab.dirty {
			tab.dirty = true
			a.NotifyAPI()
		}
	}

	timeoutSig := ui.NewSignal(tab.timeoutStr)
	caSig := ui.NewSignal(tab.req.CustomCAPath)
	proxySig := ui.NewSignal(tab.req.ProxyURL)

	ui.Column().Style(style.Gap(10), style.Width(style.Fill)).Children(func() {
		ui.Row().Style(style.Gap(12), style.Align(style.Center), style.Width(style.Fill)).Children(func() {
			ui.Text(locales.ApiTimeoutSec()).Style(style.FontSize(12), style.TextColor(style.Palette.Text), style.Width(180))
			ui.TextInput(timeoutSig).
				Key("api-set-timeout:"+tab.id).
				Style(style.Font(FontMono), style.Width(90), style.Height(controlHeight)).
				OnChange(func() {
					v := timeoutSig.Peek()
					tab.timeoutStr = v
					if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && n > 0 {
						tab.req.TimeoutSec = n
						markDirty()
					}
				})
			ui.Spacer()
			ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				ui.Text(locales.ApiFollowRedirects()).Style(style.FontSize(12), style.TextColor(style.Palette.Text))
				toggleAction("api-set-redir:"+tab.id, func() bool {
					a.readAPI()
					return tab.req.FollowRedirects == nil || *tab.req.FollowRedirects
				}, func(v bool) {
					next := v
					tab.req.FollowRedirects = &next
					tab.dirty = true
					a.NotifyAPI()
				}).Label(locales.ApiFollowRedirects())
			})
		})
		ui.Row().Style(style.Gap(12), style.Align(style.Center), style.Width(style.Fill)).Children(func() {
			ui.Text(locales.ApiCustomCA()).Style(style.FontSize(12), style.TextColor(style.Palette.Text), style.Width(180))
			ui.TextInput(caSig).
				Placeholder("/path/to/corporate-ca.pem").
				Key("api-set-ca:"+tab.id).
				Style(style.Font(FontMono), style.Grow(1), style.Height(controlHeight)).
				OnChange(func() { tab.req.CustomCAPath = caSig.Peek(); markDirty() })
		})
		ui.Row().Style(style.Gap(12), style.Align(style.Center), style.Width(style.Fill)).Children(func() {
			ui.Text(locales.ApiProxyURL()).Style(style.FontSize(12), style.TextColor(style.Palette.Text), style.Width(180))
			ui.TextInput(proxySig).
				Placeholder("http://127.0.0.1:8888").
				Key("api-set-proxy:"+tab.id).
				Style(style.Font(FontMono), style.Grow(1), style.Height(controlHeight)).
				OnChange(func() { tab.req.ProxyURL = proxySig.Peek(); markDirty() })
		})
	})
}

func (a *App) apiResponseIsland(tab *apiOpenTab) {
	c := ui.Current()
	respSubTabSig := ui.NewSignal(tab.respSubTab)
	ui.Watch(a.readAPI, func(_, _ uint64) { respSubTabSig.Set(tab.respSubTab) })
	respSearchSig := ui.NewSignal(tab.respSearch)

	ui.Column().Key("api-resp-island:"+tab.id).Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill), style.Radius(12), style.Overflow(style.Clip), style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(pal.Divider)).Children(func() {
		type respKey struct {
			err  string
			resp *apiclient.Response
		}
		ui.DynamicOn(func() respKey {
			a.readAPI()
			return respKey{err: tab.lastErr, resp: tab.lastResp}
		}, func(k respKey) {
			if k.err != "" {
				ui.Box().Style(style.Padding(14, 14), style.NoShrink(true)).Children(func() {
					warningWith(k.err, nil)
				})
				return
			}
			if k.resp == nil {
				ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Align(style.Center), style.Justify(style.Center), style.Padding(28, 18), style.Gap(6), style.Width(style.Fill)).Children(func() {
					ui.Text(locales.ApiRespEmpty()).Style(style.FontSize(12.5), style.TextColor(style.Palette.TextMuted))
					ui.Text("Cmd/Ctrl+Enter · "+locales.ApiSend()).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint))
				})
				return
			}

			resp := k.resp
			sbg, sfg := apiStatusColors(resp.StatusCode)

			// Header strip: status badge + timings + size + response view segment.
			ui.Row().Style(style.NoShrink(true), style.Padding(10, 14), style.Gap(8), style.Align(style.Center), style.BorderColor(pal.Line), style.BorderWidth(0, 0, 1, 0)).Children(func() {
				ui.Box().Style(style.Padding(3, 8), style.Radius(6), style.Background(sbg), style.NoShrink(true)).Children(func() {
					ui.Text(resp.Status).Style(style.Font(FontMono), style.FontSize(11.5), style.FontWeight(700), style.TextColor(sfg))
				})
				timingsTip := locales.ApiTimingsDetail(
					fmt.Sprintf("%d ms", resp.Timings.DNS.Milliseconds()),
					fmt.Sprintf("%d ms", resp.Timings.TLS.Milliseconds()),
					fmt.Sprintf("%d ms", resp.Timings.TTFB.Milliseconds()),
					fmt.Sprintf("%d ms", resp.Timings.Total.Milliseconds()),
				)
				meta := fmt.Sprintf("%d ms · %s", resp.Timings.Total.Milliseconds(), formatBytes(resp.SizeBytes))
				ui.Text(meta).Style(style.Font(FontMono), style.FontSize(11.5), style.TextColor(style.Palette.TextMuted), style.SingleLine(true)).Tooltip(timingsTip)

				ui.Spacer()

				respSegs := []segment{
					{locales.ApiRespPretty(), ""},
					{locales.ApiRespRaw(), ""},
					{locales.ApiRespHeaders(), positiveCount(len(resp.Headers))},
					{locales.ApiRespCookies(), positiveCount(len(resp.Cookies))},
					{locales.ApiRespDiff(), ""},
				}
				segments("api-resp-sub:"+tab.id, respSubTabSig, respSegs).OnChange(func() {
					tab.respSubTab = respSubTabSig.Peek()
					a.NotifyAPI()
				})
			})

			if resp.Truncated {
				ui.Box().Style(style.NoShrink(true), style.Padding(10, 14, 0, 14)).Children(func() {
					warningWith(locales.ApiRespTruncated(formatBytes(resp.SizeBytes)), func() {
						if a.SaveAPIResponseToFile != nil {
							ui.Button(locales.ApiRespSaveFile()).Key("api-resp-save:" + tab.id).Style(style.Height(24)).OnClick(func() {
								a.SaveAPIResponseToFile(resp.Body, tab.req.Name)
							})
						}
					})
				})
			}

			// Body content by sub-tab.
			ui.DynamicOn(respSubTabSig.Get, func(sub int) {
				switch sub {
				case 0, 1: // Pretty / Raw
					prettyText, isJSON := apiclient.PrettyJSON(resp.Body)
					displayText := prettyText
					if sub == 1 || !isJSON {
						displayText = string(resp.Body)
					}
					langFile := ""
					if sub == 0 {
						langFile = responseLangFile(resp.ContentType, isJSON)
					}
					filterText := func(q string) string {
						q = strings.ToLower(strings.TrimSpace(q))
						if q == "" {
							return displayText
						}
						var matched []string
						for line := range strings.SplitSeq(displayText, "\n") {
							if strings.Contains(strings.ToLower(line), q) {
								matched = append(matched, line)
							}
						}
						return strings.Join(matched, "\n")
					}

					ui.Row().Style(style.NoShrink(true), style.Padding(12, 14, 10, 14), style.Gap(8), style.Align(style.Center)).Children(func() {
						ui.TextInput(respSearchSig).
							Placeholder(locales.ApiRespSearch()).
							Key("api-resp-search:"+tab.id).
							Style(style.Width(220), style.Height(controlHeight)).
							OnChange(func() { tab.respSearch = respSearchSig.Peek() })
						ui.Spacer()
						if isJSON {
							ui.Button(locales.ApiExtractVar()).Key("api-extract-btn:"+tab.id).Style(style.Height(controlHeight), style.NoShrink(true)).OnClick(func() {
								a.openAPIExtractDialog(tab)
							})
						}
						ui.Button(locales.KubeLogsCopy()).Key("api-copy-resp:"+tab.id).Style(style.Height(controlHeight), style.NoShrink(true)).OnClick(func() {
							c.WriteClipboard(displayText)
							c.Toast(locales.PrepareCopied())
						})
					})

					ed := tab.ensureRespEditor(filterText(respSearchSig.Peek()), langFile)
					ui.Watch(respSearchSig.Get, func(q, _ string) {
						tab.ensureRespEditor(filterText(q), langFile)
					})
					ui.Box().Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill), style.Padding(0, 14, 12, 14)).Children(func() {
						ui.Box().Style(style.Width(style.Fill), style.Height(style.Fill), style.Radius(8), style.Overflow(style.Clip), style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(pal.Line), style.Padding(4, 2)).Children(func() {
							editor.View(ed).Key("api-resp-ed:"+tab.id).Style(style.Width(style.Fill), style.Height(style.Fill))
						})
					})

				case 2: // Headers
					ui.ScrollView().Key("api-resp-headers-scroll:"+tab.id).Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill)).Children(func() {
						a.apiHeadersTable(resp.Headers)
					})

				case 3: // Cookies
					ui.ScrollView().Key("api-resp-cookies-scroll:"+tab.id).Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill)).Children(func() {
						a.apiCookiesTable(resp.Cookies)
					})

				case 4: // Diff
					a.apiResponseDiffView(tab)
				}
			})

			// Pinned footer line with content type & TLS version.
			ui.Row().Style(style.NoShrink(true), style.Padding(8, 14), style.BorderColor(pal.Line), style.Gap(10), style.BorderWidth(1, 0, 0, 0)).Children(func() {
				info := resp.ContentType
				if resp.TLSVersion != "" {
					if info != "" {
						info += " · "
					}
					info += resp.TLSVersion
				}
				ui.Text(info).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
				ui.Text(func() string { a.readAPI(); return a.activeAPIEnv().Name }).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint), style.NoShrink(true))
			})
		})
	})
}

func (a *App) apiHeadersTable(hdrs http.Header) {
	keys := make([]string, 0, len(hdrs))
	for k := range hdrs {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	ui.Column().Style(style.Padding(8, 14, 12, 14), style.Gap(4), style.Width(style.Fill)).Children(func() {
		for _, k := range keys {
			v := strings.Join(hdrs.Values(k), ", ")
			ui.Row().Style(style.Padding(5, 0), style.Gap(12), style.BorderColor(pal.Line), style.BorderWidth(0, 0, 1, 0)).Children(func() {
				ui.Text(k).Style(style.Font(FontMono), style.FontSize(11.5), style.FontWeight(600), style.TextColor(style.Palette.TextMuted), style.Width(200), style.NoShrink(true))
				ui.Text(v).Style(style.Font(FontMono), style.FontSize(11.5), style.TextColor(style.Palette.Text), style.Grow(1), style.MinWidth(0))
			})
		}
	})
}

func (a *App) apiCookiesTable(cookies []apiclient.CookieInfo) {
	if len(cookies) == 0 {
		ui.Box().Style(style.Padding(16, 14)).Children(func() {
			ui.Text("No cookies").Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
		})
		return
	}
	ui.Column().Style(style.Padding(8, 14, 12, 14), style.Gap(4), style.Width(style.Fill)).Children(func() {
		for _, ck := range cookies {
			flags := ""
			if ck.HTTPOnly {
				flags += "HttpOnly "
			}
			if ck.Secure {
				flags += "Secure"
			}
			ui.Row().Style(style.Padding(5, 0), style.Gap(12), style.BorderColor(pal.Line), style.BorderWidth(0, 0, 1, 0)).Children(func() {
				ui.Text(ck.Name).Style(style.Font(FontMono), style.FontSize(11.5), style.FontWeight(600), style.TextColor(style.Palette.Text), style.Width(160), style.NoShrink(true))
				ui.Text(ck.Value).Style(style.Font(FontMono), style.FontSize(11.5), style.TextColor(style.Palette.TextMuted), style.Grow(1), style.MinWidth(0))
				if flags != "" {
					ui.Text(strings.TrimSpace(flags)).Style(style.Font(FontMono), style.FontSize(10.5), style.TextColor(pal.TextFaint), style.NoShrink(true))
				}
			})
		}
	})
}

func (a *App) apiResponseDiffView(tab *apiOpenTab) {
	s := &a.apiState
	isNarrow := narrowReader()
	type diffKey struct {
		base   *apiclient.Response
		cur    *apiclient.Response
		narrow bool
	}
	ui.DynamicOn(func() diffKey {
		a.readAPI()
		var base *apiclient.Response
		if tab.diffBaseIdx >= 0 && tab.diffBaseIdx < len(s.history) {
			base = s.history[tab.diffBaseIdx].Response
		} else {
			base = tab.prevResp
		}
		return diffKey{base: base, cur: tab.lastResp, narrow: isNarrow()}
	}, func(k diffKey) {
		base := k.base
		if base == nil || k.cur == nil {
			ui.Box().Style(style.Grow(1), style.MinHeight(0), style.Padding(18, 14)).Children(func() {
				ui.Text(locales.ApiDiffNoBaseline()).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
			})
			return
		}

		diff := apiclient.DiffResponses(base, k.cur)
		oldText, oldJSON := apiclient.PrettyJSON(base.Body)
		if !oldJSON {
			oldText = string(base.Body)
		}
		newText, newJSON := apiclient.PrettyJSON(k.cur.Body)
		if !newJSON {
			newText = string(k.cur.Body)
		}
		langFile := responseLangFile(k.cur.ContentType, newJSON || oldJSON)
		oldBuf := editor.NewBuffer(oldText)
		newBuf := editor.NewBuffer(newText)
		if langFile != "" {
			if lang := editor.LanguageFor(langFile); lang != nil {
				oldBuf.SetLanguage(lang)
				newBuf.SetLanguage(lang)
			}
		}
		layout := editor.DiffSplit
		if k.narrow {
			layout = editor.DiffUnified
		}
		diffState := &editor.DiffState{
			Old:          oldBuf,
			New:          newBuf,
			Layout:       layout,
			Connectors:   layout == editor.DiffSplit,
			Inline:       editor.DiffInlineWordAlt,
			Indicators:   editor.DiffBars,
			ContextLines: 3,
			Wrap:         true,
			Font:         editor.Font{Family: FontMono, Size: 11.5},
			LineHeight:   1.5,
		}

		ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Padding(10, 14, 12, 14), style.Gap(8), style.Width(style.Fill)).Children(func() {
			ui.Row().Style(style.NoShrink(true), style.Gap(8), style.Align(style.Center)).Children(func() {
				ui.Box().Style(style.Padding(4, 10), style.Radius(6), style.Background(pal.Subtle), style.BorderWidth(1), style.BorderColor(pal.Line)).Children(func() {
					ui.Textf("%s: %s · %s", locales.ApiDiffBase(), base.EnvName, base.Status).
						Style(style.Font(FontMono), style.FontSize(11), style.TextColor(style.Palette.TextMuted))
				})
				ui.Box().Style(style.Padding(4, 10), style.Radius(6), style.Background(pal.AccentSoft)).Children(func() {
					ui.Textf("%s: %s · %s", locales.ApiDiffCurrent(), k.cur.EnvName, k.cur.Status).
						Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.AccentInk))
				})
				ui.Spacer()
				ui.Text(locales.ApiDiffSummary(diff.AddedCount, diff.RemovedCnt, len(diff.HeaderDiffs))).
					Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint))
			})

			ui.Box().Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill), style.Radius(8), style.Overflow(style.Clip), style.BorderWidth(1), style.BorderColor(pal.Line)).Children(func() {
				editor.DiffView(diffState).Key("api-diff-view:"+tab.id).Style(style.Width(style.Fill), style.Height(style.Fill))
			})
		})
	})
}

func (a *App) apiStreamIsland(tab *apiOpenTab) {
	filterSig := ui.NewSignal(tab.streamFilter)
	inputSig := ui.NewSignal(tab.streamInput)
	sendFrame := func() {
		tab.streamInput = inputSig.Peek()
		a.sendAPIWSFrame(tab)
		inputSig.Set(tab.streamInput)
	}

	ui.Column().Key("api-stream-island:"+tab.id).Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill), style.Radius(12), style.Overflow(style.Clip), style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(pal.Divider)).Children(func() {
		ui.Row().Style(style.NoShrink(true), style.Padding(10, 14), style.Gap(8), style.Align(style.Center), style.BorderColor(pal.Line), style.BorderWidth(0, 0, 1, 0)).Children(func() {
			ui.Box().Style(
				style.Padding(3, 8), style.Radius(6),
				style.Background(func() style.Color {
					a.readAPI()
					if tab.streamConnected {
						return pal.SuccessSoft
					}
					return pal.Muted
				}),
			).Children(func() {
				ui.Text(func() string {
					a.readAPI()
					if tab.streamConnected {
						return "Connected · " + strings.ToUpper(apiclient.NormalizeProtocol(tab.req.Protocol))
					}
					return "Disconnected"
				}).Style(
					style.Font(FontMono), style.FontSize(11), style.FontWeight(600),
					style.TextColor(func() style.Color {
						a.readAPI()
						if tab.streamConnected {
							return pal.SuccessText
						}
						return style.Palette.TextMuted
					}),
				)
			})
			ui.TextInput(filterSig).
				Placeholder(locales.ApiRespSearch()).
				Key("api-stream-flt:"+tab.id).
				Style(style.Width(200), style.Height(26)).
				OnChange(func() { tab.streamFilter = filterSig.Peek() })
			ui.Spacer()
			ui.Button(func() string {
				a.readAPI()
				if tab.streamPaused {
					return locales.ApiStreamResume()
				}
				return locales.ApiStreamPause()
			}).Key("api-stream-pause:" + tab.id).Style(style.Height(26)).OnClick(func() {
				tab.streamPaused = !tab.streamPaused
				a.NotifyAPI()
			})
			ui.Button(locales.ApiInspClear()).Key("api-stream-clear:" + tab.id).Style(style.Height(26)).OnClick(func() {
				tab.streamMessages = nil
				a.NotifyAPI()
			})
		})

		ui.DynamicOn(func() string {
			a.readAPI()
			return tab.lastErr
		}, func(errMsg string) {
			if errMsg != "" {
				ui.Box().Style(style.NoShrink(true), style.Padding(10, 14, 0, 14)).Children(func() {
					warningWith(errMsg, nil)
				})
			}
		})

		// WebSocket send bar.
		ui.Show(func() bool { a.readAPI(); return apiclient.NormalizeProtocol(tab.req.Protocol) == apiclient.ProtocolWS }, func() {
			ui.Row().Style(style.NoShrink(true), style.Padding(10, 14, 6, 14), style.Gap(8), style.Align(style.Center)).Children(func() {
				ui.TextInput(inputSig).
					Placeholder(locales.ApiStreamSendPlaceholder()).
					OnSubmit(sendFrame).
					Key("api-ws-send-in:"+tab.id).
					Style(style.Font(FontMono), style.Grow(1), style.Height(28)).
					OnChange(func() { tab.streamInput = inputSig.Peek() })

				ui.PrimaryButton(locales.ApiStreamSend()).Key("api-ws-send-btn:" + tab.id).Style(style.Height(28)).
					Disabled(func() bool {
						a.readAPI()
						return !tab.streamConnected || strings.TrimSpace(inputSig.Get()) == ""
					}).
					OnClick(sendFrame)
			})
		})

		// Live messages feed.
		ui.ScrollView().Key("api-stream-scroll:"+tab.id).Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill), style.Padding(8, 14, 12, 14)).Children(func() {
			ui.Column().Style(style.Gap(4), style.Width(style.Fill)).Children(func() {
				type streamFeedKey struct {
					count   int
					lastTS  int64
					lastLen int
					flt     string
				}
				ui.DynamicOn(func() streamFeedKey {
					a.readAPI()
					k := streamFeedKey{
						count: len(tab.streamMessages),
						flt:   strings.ToLower(strings.TrimSpace(filterSig.Get())),
					}
					if n := len(tab.streamMessages); n > 0 {
						last := tab.streamMessages[n-1]
						k.lastTS = last.Timestamp.UnixNano()
						k.lastLen = len(last.Data)
					}
					return k
				}, func(k streamFeedKey) {
					flt := k.flt
					for _, m := range slices.Backward(tab.streamMessages) {
						if flt != "" && !strings.Contains(strings.ToLower(m.Event+" "+m.Data), flt) {
							continue
						}
						dirColor := pal.SuccessText
						dirTag := "←"
						switch m.Direction {
						case "out":
							dirColor = pal.InfoText
							dirTag = "→"
						case "system":
							dirColor = pal.TextFaint
							dirTag = "•"
						}
						ui.Row().Style(style.Padding(5, 8), style.Radius(6), style.Background(pal.Subtle), style.Gap(8), style.Align(style.Start), style.Width(style.Fill)).Children(func() {
							ui.Text(m.Timestamp.Format("15:04:05")).Style(style.Font(FontMono), style.FontSize(10.5), style.TextColor(pal.TextFaint), style.NoShrink(true))
							ui.Text(dirTag).Style(style.Font(FontMono), style.FontSize(11), style.FontWeight(700), style.TextColor(dirColor), style.NoShrink(true))
							if m.Event != "" {
								ui.Text(m.Event).Style(style.Font(FontMono), style.FontSize(10.5), style.FontWeight(600), style.TextColor(pal.AccentInk), style.NoShrink(true))
							}
							ui.Text(m.Data).Style(style.Font(FontMono), style.FontSize(11.5), style.TextColor(style.Palette.Text), style.Grow(1), style.MinWidth(0))
						})
					}
				})
			})
		})
	})
}

func (a *App) triggerAPISend(tab *apiOpenTab) {
	if tab == nil {
		return
	}
	tab.syncBodyFromEditor()
	s := &a.apiState
	env := a.activeAPIEnv()
	proto := apiclient.NormalizeProtocol(tab.req.Protocol)

	if proto == apiclient.ProtocolHTTP && apiclient.RequiresProdConfirm(env, tab.req.Method, s.prodUnlocked) {
		vars, secrets := a.apiResolvedVarsForEnv(env)
		resolvedURL := apiclient.MaskSecrets(apiclient.ResolveTemplate(apiclient.BuildURLWithParams(tab.req.URL, tab.req.Params), vars), secrets)
		s.prodConfirm = apiProdConfirmState{
			open:   true,
			tabID:  tab.id,
			method: strings.ToUpper(tab.req.Method),
			url:    resolvedURL,
		}
		a.NotifyAPI()
		return
	}
	a.executeAPITab(tab, env)
}

func (a *App) executeAPITab(tab *apiOpenTab, env store.APIEnvironment) {
	if tab == nil {
		return
	}
	tab.syncBodyFromEditor()
	vars, secretValues := a.apiResolvedVarsForEnv(env)
	opts := apiclient.RunOptions{
		Vars:         vars,
		SecretValues: secretValues,
		EnvID:        env.ID,
		EnvName:      env.Name,
		UseCookieJar: true,
	}
	proto := apiclient.NormalizeProtocol(tab.req.Protocol)
	tab.lastErr = ""

	switch proto {
	case apiclient.ProtocolWS:
		if a.ConnectAPIWebSocket == nil {
			return
		}
		tab.streamConnected = true
		tab.streamMessages = append(tab.streamMessages, apiclient.StreamMessage{
			Timestamp: time.Now(),
			Direction: "system",
			Data:      "Connecting to " + apiclient.ResolveTemplate(tab.req.URL, vars),
		})
		a.NotifyAPI()
		a.ConnectAPIWebSocket(tab.id, tab.req, opts, func(msg apiclient.StreamMessage) {
			if !tab.streamPaused {
				tab.streamMessages = append(tab.streamMessages, msg)
				if len(tab.streamMessages) > 500 {
					tab.streamMessages = tab.streamMessages[len(tab.streamMessages)-500:]
				}
				a.NotifyAPI()
			}
		}, func(err error) {
			tab.streamConnected = false
			if err != nil {
				tab.lastErr = err.Error()
			}
			a.NotifyAPI()
		})

	case apiclient.ProtocolSSE:
		if a.StartAPISSE == nil {
			return
		}
		tab.streamConnected = true
		a.NotifyAPI()
		a.StartAPISSE(tab.id, tab.req, opts, func(msg apiclient.StreamMessage) {
			if !tab.streamPaused {
				tab.streamMessages = append(tab.streamMessages, msg)
				if len(tab.streamMessages) > 500 {
					tab.streamMessages = tab.streamMessages[len(tab.streamMessages)-500:]
				}
				a.NotifyAPI()
			}
		}, func(err error) {
			tab.streamConnected = false
			if err != nil {
				tab.lastErr = err.Error()
			}
			a.NotifyAPI()
		})

	default:
		if a.RunAPIRequest == nil {
			return
		}
		tab.running = true
		tab.startedAt = time.Now()
		a.NotifyAPI()
		a.RunAPIRequest(tab.id, tab.req, opts, func(resp *apiclient.Response, hist []apiclient.HistoryEntry, err error) {
			tab.running = false
			if err != nil {
				tab.lastErr = err.Error()
				a.NotifyAPI()
				return
			}
			if tab.lastResp != nil {
				tab.prevResp = tab.lastResp
			}
			tab.lastResp = resp
			tab.respEditor = nil
			a.apiState.history = hist
			a.NotifyAPI()
		})
	}
}

func (a *App) disconnectAPIStream(tab *apiOpenTab) {
	if tab == nil {
		return
	}
	if a.CloseAPIWebSocket != nil {
		a.CloseAPIWebSocket(tab.id)
	}
	if a.CancelAPIRequest != nil {
		a.CancelAPIRequest(tab.id)
	}
	tab.streamConnected = false
	a.NotifyAPI()
}

func (a *App) sendAPIWSFrame(tab *apiOpenTab) {
	payload := tab.streamInput
	if strings.TrimSpace(payload) == "" || a.SendAPIWebSocket == nil {
		return
	}
	if err := a.SendAPIWebSocket(tab.id, payload); err != nil {
		tab.lastErr = err.Error()
		a.NotifyAPI()
		return
	}
	tab.streamMessages = append(tab.streamMessages, apiclient.StreamMessage{
		Timestamp: time.Now(),
		Direction: "out",
		Data:      payload,
	})
	tab.streamInput = ""
	a.NotifyAPI()
}

func (a *App) fetchOAuth2ForTab(tab *apiOpenTab, env store.APIEnvironment) {
	if a.FetchAPIOAuth2Token == nil {
		return
	}
	vars, _ := a.apiResolvedVarsForEnv(env)
	tokenURL := apiclient.ResolveTemplate(tab.req.Auth.OAuthTokenURL, vars)
	clientID := apiclient.ResolveTemplate(tab.req.Auth.OAuthClientID, vars)
	clientSecret := apiclient.ResolveTemplate(tab.req.Auth.OAuthSecretRef, vars)
	scope := apiclient.ResolveTemplate(tab.req.Auth.OAuthScope, vars)
	tab.oauthFetching = true
	tab.oauthNotice = ""
	a.NotifyAPI()
	a.FetchAPIOAuth2Token(tokenURL, clientID, clientSecret, scope, func(accessToken string, err error) {
		tab.oauthFetching = false
		if err != nil {
			tab.oauthNotice = err.Error()
			a.NotifyAPI()
			return
		}
		// Keep the fetched token in session memory variable {{oauth_token}} rather than plaintext in store.
		if a.apiState.sessionVars == nil {
			a.apiState.sessionVars = map[string]map[string]string{}
		}
		if a.apiState.sessionVars[env.ID] == nil {
			a.apiState.sessionVars[env.ID] = map[string]string{}
		}
		a.apiState.sessionVars[env.ID]["oauth_token"] = accessToken
		tab.req.Auth.Token = "{{oauth_token}}"
		tab.oauthNotice = "Token stored in session variable {{oauth_token}}"
		a.NotifyAPI()
	})
}

func (a *App) saveActiveHTTPFile(tab *apiOpenTab) {
	tab.syncBodyFromEditor()
	s := &a.apiState
	if s.activeFilePath == "" || a.SaveAPIHTTPFile == nil {
		return
	}
	f := s.activeHTTPFile
	updated := false
	for i := range f.Requests {
		if f.Requests[i].ID == tab.requestID {
			f.Requests[i] = tab.req
			updated = true
			break
		}
	}
	if !updated {
		f.Requests = append(f.Requests, tab.req)
	}
	after := apiclient.FormatHTTPFile(f)
	title := locales.ApiSaveHttpFile() + " · " + filepath.Base(s.activeFilePath)
	a.SaveAPIHTTPFile(title, s.activeFilePath, after, func() {
		s.activeHTTPFile = f
		s.activeRequests = f.Requests
		tab.dirty = false
		a.NotifyAPI()
	})
}

func (a *App) saveTabToCollection(tab *apiOpenTab) {
	tab.syncBodyFromEditor()
	s := &a.apiState
	if s.activeColID == "" {
		return
	}
	for i := range a.APICollections {
		if a.APICollections[i].ID != s.activeColID {
			continue
		}
		col := a.APICollections[i].Clone()
		saved := tab.req.ToSaved()
		replaced := false
		for j := range col.Requests {
			if col.Requests[j].ID == saved.ID {
				col.Requests[j] = saved
				replaced = true
				break
			}
		}
		if !replaced {
			col.Requests = append(col.Requests, saved)
		}
		a.APICollections = store.UpsertAPICollection(a.APICollections, col)
		a.savePreferences()
		tab.dirty = false
		a.NotifyAPI()
		return
	}
}
