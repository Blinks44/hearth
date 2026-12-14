package ui

import (
	"fmt"
	"net/http"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/Blinks44/hearth/internal/apiclient"
	"github.com/Blinks44/hearth/internal/store"
	"github.com/Blinks44/hearth/locales"
)

func (a *App) apiWorkspaceView(c *ui.Context) {
	t := c.Theme()
	s := &a.apiState
	env := a.activeAPIEnv()
	isProd := strings.EqualFold(env.Kind, store.APIEnvProd)

	tab := a.activeAPITab()
	if tab == nil {
		tab = a.openBlankAPITab()
	}

	// Register workspace keyboard shortcuts.
	if !s.envDlg.open && !s.importDlg.open && !s.newColDlg.open && !s.extractDlg.open && !s.prodConfirm.open && (a.op == nil || !a.op.open) {
		c.OnShortcut(ui.Cmd, ui.KeyJ, func() {
			s.reqPickerOpen = !s.reqPickerOpen
			s.reqPickerSearch = ""
		})
		c.OnShortcut(ui.Cmd, ui.KeyT, func() {
			a.openBlankAPITab()
		})
		c.OnShortcut(ui.Cmd, ui.KeyEnter, func() {
			a.triggerAPISend(tab)
		})
		c.OnShortcut(0, ui.KeyEscape, func() {
			switch {
			case s.reqPickerOpen:
				s.reqPickerOpen = false
			case s.sourcePickerOpen:
				s.sourcePickerOpen = false
			case s.envPickerOpen:
				s.envPickerOpen = false
			case tab.running && a.CancelAPIRequest != nil:
				a.CancelAPIRequest(tab.id)
			}
		})
	}

	ui.Column(c).Fill().Children(func() {
		// Red top stripe for Prod environment (matches Databases 2.0 Read-Only Prod).
		if isProd {
			ui.Box(c).Height(3).FillWidth().Background(t.Danger).Shrink(0)
		}

		// Floating 56px header with breadcrumbs and environment selector.
		a.apiWorkspaceHeader(c, env)

		// Tab strip directly on warm Canvas (#F5F3EF), identical to Databases 2.0.
		a.apiWorkspaceTabStrip(c, tab)

		// Prod mutation guard banner when in Prod.
		if isProd {
			a.apiWorkspaceProdBanner(c)
		}

		if s.sourceLoadErr != "" {
			ui.Box(c).Padding(0, 28, 8, 28).Shrink(0).Children(func() {
				warningWith(c, s.sourceLoadErr, nil)
			})
		}

		// Working area: compact pinned Request island + full-height Response/Stream island.
		ui.Column(c).Grow(1).MinHeight(0).Gap(12).Padding(4, 28, 24, 28).FillWidth().Children(func() {
			a.apiRequestIsland(c, tab, env)
			if apiclient.NormalizeProtocol(tab.req.Protocol) == apiclient.ProtocolHTTP {
				a.apiResponseIsland(c, tab, env)
			} else {
				a.apiStreamIsland(c, tab)
			}
		})
	})
}

func (a *App) apiWorkspaceHeader(c *ui.Context, env store.APIEnvironment) {
	t := c.Theme()
	pal := Colors(t)
	s := &a.apiState
	isNarrow := narrow(c)

	right := float32(28)
	if bar := c.TitleBar(); bar.Right > 0 {
		right = bar.Right + 12
	}
	ui.Row(c).Height(56).Padding(0, right, 0, 20).Gap(8).AlignItems(ui.Center).Shrink(0).DragWindow().Children(func() {
		a.historyNav(c)
		breadcrumbRoot(c, "api-ws-root", "lucide/globe", locales.ApiTitle(), locales.ApiTitle(), func() {
			a.router.Push(apiPage)
		})
		ui.Icon(c, Icon("chevron-right")).Size(12, 12).TextColor(pal.TextFaint).Shrink(0)

		// Source / collection picker popover.
		srcLabel := s.activeSourceName
		if srcLabel == "" {
			srcLabel = locales.ApiNewRequest()
		}
		srcTrigger := ui.ButtonBase(c.Key("api-src-picker-btn")).Height(controlHeight).Padding(0, 10).Radius(8).
			Gap(6).AlignItems(ui.Center).Background(t.Background).BorderWidth(1).BorderColor(pal.Divider).
			Label(srcLabel).Transition(colorFade).OnClick(func() {
			s.sourcePickerOpen = !s.sourcePickerOpen
			s.envPickerOpen = false
			s.reqPickerOpen = false
		})
		if srcTrigger.Hovered() {
			srcTrigger.Background(pal.Subtle)
		}
		srcTrigger.Children(func() {
			ui.Icon(c, Icon("file-text")).Size(13, 13).TextColor(t.TextMuted).Shrink(0)
			ui.Text(c, srcLabel).FontSize(12).FontWeight(600).TextColor(t.Text).SingleLine()
			ui.Icon(c, Icon("chevron-down")).Size(12, 12).TextColor(pal.TextFaint).Shrink(0)
		})
		a.apiSourcePickerPopover(c, srcTrigger)

		ui.Icon(c, Icon("chevron-right")).Size(12, 12).TextColor(pal.TextFaint).Shrink(0)

		// Environment picker popover.
		ebg, efg := apiEnvColors(t, env.Kind)
		envText := env.Name
		if !isNarrow {
			if vars, _ := a.apiResolvedVarsForEnv(env); vars["baseUrl"] != "" {
				host := strings.TrimPrefix(strings.TrimPrefix(vars["baseUrl"], "https://"), "http://")
				envText = env.Name + " · " + host
			}
		}
		envTrigger := ui.ButtonBase(c.Key("api-env-picker-btn")).Height(controlHeight).Padding(0, 10).Radius(8).
			Gap(6).AlignItems(ui.Center).Background(ebg).Label(env.Name).OnClick(func() {
			s.envPickerOpen = !s.envPickerOpen
			s.sourcePickerOpen = false
			s.reqPickerOpen = false
		})
		envTrigger.Children(func() {
			if strings.EqualFold(env.Kind, store.APIEnvProd) {
				ui.Icon(c, Icon("shield")).Size(13, 13).TextColor(efg).Shrink(0)
			} else {
				ui.Box(c).Size(7, 7).Radius(4).Background(efg).Shrink(0)
			}
			tipIfTruncated(ui.Text(c, envText).FontSize(12).FontWeight(600).TextColor(efg).SingleLine().MaxWidth(210), envText)
			ui.Icon(c, Icon("chevron-down")).Size(12, 12).TextColor(efg).Shrink(0)
		})
		a.apiEnvPickerPopover(c, envTrigger)

		ui.Spacer(c)

		inspBtn := ui.ButtonBase(c.Key("api-ws-insp-btn")).Row().Height(controlHeight).Padding(0, 10).Radius(8).Gap(6).
			AlignItems(ui.Center).Shrink(0).Background(t.Background).BorderWidth(1).BorderColor(pal.ControlBorder).
			Label(locales.ApiTabInspector()).Tooltip(locales.ApiInspectorTitle()).Transition(colorFade).OnClick(func() {
			a.apiState.hubSection = 1
			a.router.Push(apiPage)
		})
		if inspBtn.Hovered() {
			inspBtn.Background(pal.Subtle)
		}
		inspBtn.Children(func() {
			iconCol := t.TextMuted
			if a.APIForwardProxyStatus.Running {
				iconCol = t.Success
			}
			ui.Icon(c, Icon("activity")).Size(13, 13).TextColor(iconCol).Shrink(0)
			if !isNarrow {
				ui.Text(c, locales.ApiTabInspector()).FontSize(12).FontWeight(500).TextColor(t.Text).SingleLine()
			}
		})

		if !isNarrow {
			ui.Button(c.Key("api-ws-env-btn"), locales.ApiEnvironmentsTitle()).Height(controlHeight).Shrink(0).OnClick(func() {
				a.openAPIEnvDialog(env.ID)
			})
		}
		ui.Button(c.Key("api-ws-import-btn"), locales.ApiImport()).Height(controlHeight).Shrink(0).OnClick(func() {
			s.importDlg = apiImportDlgState{open: true, tab: 0}
		})
		a.helpInfoButton(c, apiWorkspacePage, func() {
			helpSection(c, locales.ApiWorkspaceTitle(), "", true, func() {
				helpRow(c, "Cmd/Ctrl+Enter", locales.ApiSend(), true)
				helpRow(c, "Cmd/Ctrl+J", locales.ApiRequestsPicker(len(s.activeRequests)), false)
				helpRow(c, "Esc", locales.ApiCancel(), false)
			})
		})
	})
}

func (a *App) apiSourcePickerPopover(c *ui.Context, anchor ui.Element) {
	s := &a.apiState
	t := c.Theme()
	styledPopover(c.Key("api-src-popover"), anchor, &s.sourcePickerOpen, func() {
		ui.Column(c).Width(228).Gap(2).Children(func() {
			sources := a.apiSources()
			if len(sources) == 0 {
				newRow := ui.ButtonBase(c.Key("api-src-opt:new-col")).Row().FillWidth().Padding(7, 10).Radius(8).Gap(8).
					AlignItems(ui.Center).Label(locales.ApiNewCollection()).OnClick(func() {
					s.sourcePickerOpen = false
					s.newColDlg = apiNewColDlgState{open: true}
				})
				if newRow.Hovered() {
					newRow.Background(menuHoverBg(t))
				}
				newRow.Children(func() {
					ui.Icon(c, Icon("plus")).Size(13, 13).TextColor(t.TextMuted)
					ui.Text(c, locales.ApiNewCollection()).FontSize(12.5).TextColor(t.Text).Grow(1).MinWidth(0).SingleLine()
				})

				impRow := ui.ButtonBase(c.Key("api-src-opt:import")).Row().FillWidth().Padding(7, 10).Radius(8).Gap(8).
					AlignItems(ui.Center).Label(locales.ApiImport()).OnClick(func() {
					s.sourcePickerOpen = false
					s.importDlg = apiImportDlgState{open: true, tab: 0}
				})
				if impRow.Hovered() {
					impRow.Background(menuHoverBg(t))
				}
				impRow.Children(func() {
					ui.Icon(c, Icon("file-text")).Size(13, 13).TextColor(t.TextMuted)
					ui.Text(c, locales.ApiImport()).FontSize(12.5).TextColor(t.Text).Grow(1).MinWidth(0).SingleLine()
				})
			} else {
				for _, src := range sources {
					active := src.id == s.activeSourceID
					row := ui.ButtonBase(c.Key("api-src-opt:"+src.id)).Row().FillWidth().Padding(7, 10).Radius(8).Gap(8).
						AlignItems(ui.Center).Label(src.name).OnClick(func() {
						s.sourcePickerOpen = false
						a.openAPISource(src)
					})
					if active || row.Hovered() {
						row.Background(menuHoverBg(t))
					}
					row.Children(func() {
						ui.Icon(c, Icon("file-text")).Size(13, 13).TextColor(t.TextMuted)
						ui.Text(c, src.name).FontSize(12.5).TextColor(t.Text).Grow(1).MinWidth(0).SingleLine()
						if active {
							ui.Icon(c, Icon("check")).Size(13, 13).TextColor(t.Accent)
						}
					})
				}
			}
		})
	})
}

func (a *App) apiEnvPickerPopover(c *ui.Context, anchor ui.Element) {
	s := &a.apiState
	t := c.Theme()
	pal := Colors(t)
	styledPopover(c.Key("api-env-popover"), anchor, &s.envPickerOpen, func() {
		ui.Column(c).Width(272).Gap(2).Children(func() {
			cur := a.activeAPIEnv().ID
			for _, env := range a.ensureAPIEnvironments() {
				active := env.ID == cur
				_, efg := apiEnvColors(t, env.Kind)
				row := ui.ButtonBase(c.Key("api-env-opt:"+env.ID)).FillWidth().Padding(7, 10).Radius(8).Gap(8).
					AlignItems(ui.Center).Label(env.Name).OnClick(func() {
					a.APIActiveEnvID = env.ID
					a.savePreferences()
					s.envPickerOpen = false
				})
				if active || row.Hovered() {
					row.Background(menuHoverBg(t))
				}
				row.Children(func() {
					ui.Box(c).Size(7, 7).Radius(4).Background(efg).Shrink(0)
					ui.Text(c, env.Name).FontSize(12.5).FontWeight(500).TextColor(t.Text).Grow(1).SingleLine()
					if active {
						ui.Icon(c, Icon("check")).Size(13, 13).TextColor(t.Accent)
					}
				})
			}
			ui.Box(c).Height(1).FillWidth().Background(pal.Line).Margin(4, 0)
			cfgRow := ui.ButtonBase(c.Key("api-env-opt:manage")).FillWidth().Padding(7, 10).Radius(8).Gap(8).
				AlignItems(ui.Center).Label(locales.ApiConfigureEnvs()).OnClick(func() {
				s.envPickerOpen = false
				a.openAPIEnvDialog(a.activeAPIEnv().ID)
			})
			if cfgRow.Hovered() {
				cfgRow.Background(menuHoverBg(t))
			}
			cfgRow.Children(func() {
				ui.Icon(c, Icon("sliders-horizontal")).Size(13, 13).TextColor(t.TextMuted)
				ui.Text(c, locales.ApiConfigureEnvs()).FontSize(12.5).TextColor(t.Text).Grow(1).SingleLine()
			})
		})
	})
}

func (a *App) apiWorkspaceTabStrip(c *ui.Context, active *apiOpenTab) {
	t := c.Theme()
	pal := Colors(t)
	s := &a.apiState

	ui.Row(c).Shrink(0).Padding(0, 28, 10, 28).Gap(6).AlignItems(ui.Center).Children(func() {
		// Requests picker button ("Requests (12) ▾") — replaces heavy permanent 3rd-column tree.
		reqLabel := locales.ApiRequestsPicker(len(s.activeRequests))
		pickerBtn := ui.ButtonBase(c.Key("api-req-picker-btn")).Height(30).Padding(0, 10).Radius(9).Gap(6).
			AlignItems(ui.Center).Background(t.Background).BorderWidth(1).BorderColor(pal.Divider).
			Shrink(0).Label(reqLabel).Tooltip("Cmd/Ctrl+J").Transition(colorFade).OnClick(func() {
			s.reqPickerOpen = !s.reqPickerOpen
			s.sourcePickerOpen = false
			s.envPickerOpen = false
		})
		if pickerBtn.Hovered() {
			pickerBtn.Background(pal.Subtle)
		}
		pickerBtn.Children(func() {
			ui.Icon(c, Icon("layers")).Size(13, 13).TextColor(t.TextMuted)
			ui.Text(c, reqLabel).FontSize(12).FontWeight(500).TextColor(t.Text).SingleLine()
			ui.Icon(c, Icon("chevron-down")).Size(12, 12).TextColor(pal.TextFaint)
		})
		a.apiRequestPickerPopover(c, pickerBtn)

		ui.Box(c).Width(1).Height(18).Background(pal.Divider).Margin(0, 2).Shrink(0)

		// Open request tabs.
		maxTabs := 4
		if narrow(c) {
			maxTabs = 2
		}
		shown := s.tabs
		if len(shown) > maxTabs {
			// Ensure active tab is visible.
			idx := 0
			for i, tb := range s.tabs {
				if tb.id == active.id {
					idx = i
					break
				}
			}
			start := max(0, idx-maxTabs+1)
			end := min(len(s.tabs), start+maxTabs)
			shown = s.tabs[start:end]
		}

		for _, tb := range shown {
			isAct := tb.id == active.id
			mLabel := apiMethodLabel(tb.req)
			_, mfg := apiMethodBadgeColors(t, mLabel)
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
			tabBox := ui.Row(c.Key("api-tab-wrap:" + tb.id)).Height(30).Radius(9).AlignItems(ui.Center).Shrink(0)
			if isAct {
				tabBox.Background(t.Text)
			} else {
				tabBox.Background(t.Background).BorderWidth(1).BorderColor(pal.Divider)
			}
			tabBox.Children(func() {
				selBtn := ui.ButtonBase(c.Key("api-tab-sel:"+tb.id)).Height(30).Padding(0, 6, 0, 10).Gap(6).
					AlignItems(ui.Center).Label(mLabel + " " + title).OnClick(func() {
					s.activeTabID = tb.id
				})
				selBtn.Children(func() {
					if tb.streamConnected {
						ui.Box(c).Size(6, 6).Radius(3).Background(t.Success).Shrink(0)
					}
					mc := mfg
					if isAct && mLabel == http.MethodGet {
						mc = t.Success
					}
					ui.Text(c, mLabel).Font(FontMono).FontSize(10.5).FontWeight(700).TextColor(mc).SingleLine()
					tc := t.Text
					if isAct {
						tc = t.Background
					}
					tipIfTruncated(ui.Text(c, title).Font(FontMono).FontSize(11.5).FontWeight(500).TextColor(tc).SingleLine().MaxWidth(135), title)
				})

				closeFg := pal.TextFaint
				if isAct {
					closeFg = t.Background.Alpha(0.65)
				}
				closeBtn := ui.ButtonBase(c.Key("api-tab-close:"+tb.id)).Size(22, 22).Radius(6).Center().Margin(0, 4, 0, 0).
					Label(locales.OpClose()).Tooltip(locales.OpClose()).Transition(colorFade).OnClick(func() {
					a.closeAPITab(tb.id)
				})
				if closeBtn.Hovered() {
					if isAct {
						closeBtn.Background(t.Background.Alpha(0.16))
						closeFg = t.Background
					} else {
						closeBtn.Background(pal.Muted)
						closeFg = t.Text
					}
				}
				closeBtn.Children(func() {
					ui.Icon(c, Icon("x")).Size(11, 11).TextColor(closeFg)
				})
			})
		}

		// "+" new request tab button.
		addTabBtn := ui.ButtonBase(c.Key("api-tab-add")).Size(30, 30).Radius(9).Center().Shrink(0).
			Background(t.Background).BorderWidth(1).BorderColor(pal.Divider).
			Label(locales.ApiNewRequest()).Tooltip(locales.ApiNewRequest() + " (Cmd/Ctrl+T)").
			Transition(colorFade).OnClick(func() { a.openBlankAPITab() })
		if addTabBtn.Hovered() {
			addTabBtn.Background(pal.Subtle)
		}
		addTabBtn.Children(func() {
			ui.Icon(c, Icon("plus")).Size(14, 14).TextColor(t.TextMuted)
		})
	})
}

func (a *App) apiRequestPickerPopover(c *ui.Context, anchor ui.Element) {
	s := &a.apiState
	t := c.Theme()
	pal := Colors(t)
	styledPopover(c.Key("api-req-popover"), anchor, &s.reqPickerOpen, func() {
		if len(s.activeRequests) == 0 {
			ui.Column(c).Width(220).Gap(2).Children(func() {
				addRow := ui.ButtonBase(c.Key("api-req-opt:new")).Row().FillWidth().Padding(7, 10).Radius(8).Gap(8).
					AlignItems(ui.Center).Label(locales.ApiNewRequest()).OnClick(func() {
					s.reqPickerOpen = false
					a.openBlankAPITab()
				})
				if addRow.Hovered() {
					addRow.Background(menuHoverBg(t))
				}
				addRow.Children(func() {
					ui.Icon(c, Icon("plus")).Size(13, 13).TextColor(t.TextMuted)
					ui.Text(c, locales.ApiNewRequest()).FontSize(12.5).TextColor(t.Text).Grow(1).MinWidth(0).SingleLine()
				})

				impRow := ui.ButtonBase(c.Key("api-req-opt:import")).Row().FillWidth().Padding(7, 10).Radius(8).Gap(8).
					AlignItems(ui.Center).Label(locales.ApiImport()).OnClick(func() {
					s.reqPickerOpen = false
					s.importDlg = apiImportDlgState{open: true, tab: 0}
				})
				if impRow.Hovered() {
					impRow.Background(menuHoverBg(t))
				}
				impRow.Children(func() {
					ui.Icon(c, Icon("file-text")).Size(13, 13).TextColor(t.TextMuted)
					ui.Text(c, locales.ApiImport()).FontSize(12.5).TextColor(t.Text).Grow(1).MinWidth(0).SingleLine()
				})
			})
			return
		}
		ui.Column(c).Width(300).Gap(6).Children(func() {
			ui.TextInput(c.Key("api-req-picker-search"), &s.reqPickerSearch).
				Placeholder(locales.ApiSearchPlaceholder()).FillWidth().Height(controlHeight)
			q := strings.ToLower(strings.TrimSpace(s.reqPickerSearch))
			ui.Scroll(c.Key("api-req-picker-list")).MaxHeight(320).FillWidth().Children(func() {
				ui.Column(c).Gap(2).FillWidth().Children(func() {
					for _, r := range s.activeRequests {
						if q != "" && !strings.Contains(strings.ToLower(r.Method+" "+r.Name+" "+r.URL), q) {
							continue
						}
						mLabel := apiMethodLabel(r)
						_, mfg := apiMethodBadgeColors(t, mLabel)
						row := ui.ButtonBase(c.Key("api-req-opt:"+r.ID)).Row().FillWidth().Padding(7, 8).Radius(7).Gap(8).
							AlignItems(ui.Center).Label(r.Name).OnClick(func() {
							s.reqPickerOpen = false
							a.openAPIRequestTab(r, s.activeSourceID)
						})
						if row.Hovered() {
							row.Background(menuHoverBg(t))
						}
						row.Children(func() {
							ui.Text(c, mLabel).Font(FontMono).FontSize(10.5).FontWeight(700).TextColor(mfg).Width(42).Shrink(0)
							ui.Column(c).Grow(1).MinWidth(0).Children(func() {
								tipIfTruncated(ui.Text(c, r.Name).FontSize(12).FontWeight(500).TextColor(t.Text).SingleLine(), r.Name)
								tipIfTruncated(ui.Text(c, r.URL).Font(FontMono).FontSize(10.5).TextColor(pal.TextFaint).SingleLine(), r.URL)
							})
						})
					}
				})
			})
		})
	})
}

func (a *App) apiWorkspaceProdBanner(c *ui.Context) {
	t := c.Theme()
	pal := Colors(t)
	s := &a.apiState
	ui.Box(c).Padding(0, 28, 10, 28).Shrink(0).Children(func() {
		bg := pal.DangerSoft
		fg := pal.DangerText
		msg := locales.ApiProdBanner()
		btnLabel := locales.ApiProdUnlockSession()
		if s.prodUnlocked {
			bg = pal.WarningSoft
			fg = pal.WarningText
			msg = locales.ApiProdUnlockedBanner()
			btnLabel = locales.ApiProdRelock()
		}
		ui.Row(c).FillWidth().Padding(8, 12).Radius(9).Background(bg).
			BorderWidth(1).BorderColor(fg.Alpha(0.25)).Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, Icon("shield")).Size(14, 14).TextColor(fg).Shrink(0)
			ui.Text(c, msg).FontSize(12).FontWeight(500).TextColor(fg).Grow(1).MinWidth(0).Wrap()
			ui.Button(c.Key("api-prod-toggle-unlock"), btnLabel).Height(24).Shrink(0).OnClick(func() {
				s.prodUnlocked = !s.prodUnlocked
			})
		})
	})
}

func (a *App) apiRequestIsland(c *ui.Context, tab *apiOpenTab, env store.APIEnvironment) {
	t := c.Theme()
	pal := Colors(t)
	s := &a.apiState
	isProd := strings.EqualFold(env.Kind, store.APIEnvProd)
	proto := apiclient.NormalizeProtocol(tab.req.Protocol)

	ui.Column(c.Key("api-req-island:" + tab.id)).Shrink(0).Radius(12).Clip().Background(t.Background).
		BorderWidth(1).BorderColor(pal.Divider).Children(func() {
		// URL & method bar.
		ui.Row(c).Padding(12, 14).Gap(8).AlignItems(ui.Center).FillWidth().Children(func() {
			methods := []string{"GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS", "WS", "SSE"}
			styledSelect(c.Key("api-method-sel:"+tab.id), &tab.methodSel, methods).Width(94).Height(32).Shrink(0).
				OnChange(func() {
					switch tab.methodSel {
					case "WS":
						tab.req.Protocol = apiclient.ProtocolWS
						tab.req.Method = http.MethodGet
					case "SSE":
						tab.req.Protocol = apiclient.ProtocolSSE
						tab.req.Method = http.MethodGet
					default:
						tab.req.Protocol = apiclient.ProtocolHTTP
						tab.req.Method = tab.methodSel
					}
					tab.dirty = true
				})

			ui.TextInput(c.Key("api-url-in:"+tab.id), &tab.req.URL).
				Placeholder(locales.ApiURLPlaceholder()).
				Font(FontMono).Height(32).Grow(1).MinWidth(0).
				OnChange(func() {
					// Smart paste: pasting a curl command directly into the URL bar parses it in place.
					if trimmed := strings.TrimSpace(tab.req.URL); strings.HasPrefix(trimmed, "curl ") {
						if parsed, err := apiclient.ParseCurl(trimmed); err == nil {
							parsed.ID = tab.req.ID
							tab.req = parsed
							tab.syncDraftFromRequest()
							tab.bodyEditor = nil
							c.Toast(locales.ApiImportTabCurl())
						}
					}
					tab.dirty = true
				}).
				OnSubmit(func() { a.triggerAPISend(tab) })

			switch {
			case proto != apiclient.ProtocolHTTP && tab.streamConnected:
				ui.Button(c.Key("api-stream-disc:"+tab.id), locales.ApiDisconnect()).Height(32).Shrink(0).OnClick(func() {
					a.disconnectAPIStream(tab)
				})
			case proto != apiclient.ProtocolHTTP:
				ui.PrimaryButton(c.Key("api-stream-conn:"+tab.id), locales.ApiConnect()).Height(32).Shrink(0).OnClick(func() {
					a.triggerAPISend(tab)
				})
			case tab.running:
				ui.Button(c.Key("api-cancel-btn:"+tab.id), locales.ApiCancel()+" (Esc)").Height(32).Shrink(0).OnClick(func() {
					if a.CancelAPIRequest != nil {
						a.CancelAPIRequest(tab.id)
					}
				})
			case apiclient.RequiresProdConfirm(env, tab.req.Method, s.prodUnlocked):
				btn := ui.ButtonBase(c.Key("api-send-prod:"+tab.id)).Height(32).Padding(0, 14).Radius(8).Center().Shrink(0).
					Background(t.Danger).Label(locales.ApiSendProd()).OnClick(func() {
					a.triggerAPISend(tab)
				})
				btn.Children(func() {
					ui.Text(c, locales.ApiSendProd()).FontSize(12).FontWeight(600).TextColor(ui.Hex("#FFFFFF")).SingleLine()
				})
			default:
				ui.PrimaryButton(c.Key("api-send-btn:"+tab.id), locales.ApiSend()).Height(32).Shrink(0).
					Tooltip("Cmd/Ctrl+Enter").OnClick(func() {
					a.triggerAPISend(tab)
				})
			}

			// Overflow menu: Copy as curl, Copy as curl (with secrets), Save .http.
			moreBtn := ui.ButtonBase(c.Key("api-req-more:"+tab.id)).Size(32, 32).Radius(8).Center().Shrink(0).
				Background(t.Background).BorderWidth(1).BorderColor(pal.Divider).
				Label("Actions").Tooltip(locales.ApiCopyCurl()).Transition(colorFade).OnClick(func() {
				s.moreMenuOpen = !s.moreMenuOpen
			})
			if moreBtn.Hovered() {
				moreBtn.Background(pal.Subtle)
			}
			moreBtn.Children(func() {
				ui.Icon(c, Icon("ellipsis")).Size(14, 14).TextColor(t.TextMuted)
			})
			a.apiRequestMorePopover(c, moreBtn, tab, env)
		})

		// Template variable chips preview (shows resolved values for {{vars}} in URL).
		if varsInURL := apiclient.ExtractTemplateVars(tab.req.URL); len(varsInURL) > 0 {
			resolved, secrets := a.apiResolvedVarsForEnv(env)
			ui.Row(c).Padding(0, 14, 8, 14).Gap(6).AlignItems(ui.Center).Children(func() {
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
					ui.Box(c).Padding(2, 7).Radius(5).Background(chipBg).Tooltip(tip).Children(func() {
						ui.Text(c, disp).Font(FontMono).FontSize(10.5).FontWeight(600).TextColor(chipFg)
					})
				}
				if tab.copiedNote != "" && time.Since(tab.copiedAt) < 3*time.Second {
					ui.Spacer(c)
					ui.Text(c, tab.copiedNote).FontSize(11).TextColor(pal.SuccessText)
				}
			})
		}

		// Sliding segmented sub-tabs (standard Hearth segments widget — smooth indicator, zero shift).
		ui.Row(c).Padding(0, 14, 10, 14).Gap(8).AlignItems(ui.Center).
			BorderWidth(0, 0, 1, 0).BorderColor(pal.Line).Children(func() {
			segs := []segment{
				{locales.ApiTabParams(), positiveCount(len(tab.req.Params))},
				{locales.ApiTabHeaders(), positiveCount(len(tab.req.Headers))},
				{locales.ApiTabAuth(), ""},
				{locales.ApiTabBody(), ""},
				{locales.ApiTabSettings(), ""},
			}
			segments(c, "api-req-sub:"+tab.id, &tab.reqSubTab, segs)
			ui.Spacer(c)
			if s.activeSourceKind == apiSourceHTTPFile && s.activeFilePath != "" {
				ui.Button(c.Key("api-save-http:"+tab.id), locales.ApiSaveHttpFile()).Height(controlHeight).Shrink(0).OnClick(func() {
					a.saveActiveHTTPFile(tab)
				})
			} else if s.activeSourceKind == apiSourceCollection && s.activeColID != "" && tab.dirty {
				ui.Button(c.Key("api-save-col:"+tab.id), locales.SettingsSave()).Height(controlHeight).Shrink(0).OnClick(func() {
					a.saveTabToCollection(tab)
				})
			} else if s.activeColID == "" && s.activeFilePath == "" {
				saveBtn := ui.Button(c.Key("api-save-to-col:"+tab.id), locales.ApiSaveToCollection()).Height(controlHeight).Shrink(0).OnClick(func() {
					if len(a.APICollections) == 0 {
						s.newColDlg = apiNewColDlgState{open: true}
						return
					}
					s.saveColOpen = !s.saveColOpen
				})
				a.apiSaveToColPopover(c, saveBtn, tab)
			}
		})

		// Sub-tab body content.
		ui.Box(c).Padding(12, 14).FillWidth().Children(func() {
			switch tab.reqSubTab {
			case 0:
				a.apiKVEditor(c, tab.id+":params", &tab.req.Params, locales.ApiAddParam(), func() { tab.dirty = true })
			case 1:
				a.apiKVEditor(c, tab.id+":headers", &tab.req.Headers, locales.ApiAddHeader(), func() { tab.dirty = true })
			case 2:
				a.apiAuthEditor(c, tab, env)
			case 3:
				a.apiBodyEditor(c, tab)
			case 4:
				a.apiSettingsEditor(c, tab)
			}
		})

		// Footer: file path / resolved URL preview.
		if s.activeFilePath != "" {
			ui.Row(c).Padding(8, 14).BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).AlignItems(ui.Center).Children(func() {
				short := tilde(s.activeFilePath, a.Home)
				tipIfTruncated(ui.Text(c, short).Font(FontMono).FontSize(11).TextColor(pal.TextFaint).Grow(1).MinWidth(0).SingleLine(), s.activeFilePath)
			})
		}
	})
}

func positiveCount(n int) string {
	if n <= 0 {
		return ""
	}
	return strconv.Itoa(n)
}

func (a *App) apiSaveToColPopover(c *ui.Context, anchor ui.Element, tab *apiOpenTab) {
	s := &a.apiState
	t := c.Theme()
	pal := Colors(t)
	styledPopover(c.Key("api-save-col-pop"), anchor, &s.saveColOpen, func() {
		ui.Column(c).Width(220).Gap(2).Children(func() {
			for _, col := range a.APICollections {
				row := ui.ButtonBase(c.Key("api-save-col-opt:"+col.ID)).Row().FillWidth().Padding(7, 10).Radius(8).Gap(8).
					AlignItems(ui.Center).Label(col.Name).OnClick(func() {
					s.saveColOpen = false
					s.activeSourceKind = apiSourceCollection
					s.activeSourceID = "col:" + col.ID
					s.activeSourceName = col.Name
					s.activeColID = col.ID
					a.saveTabToCollection(tab)
					c.Toast(col.Name)
				})
				if row.Hovered() {
					row.Background(menuHoverBg(t))
				}
				row.Children(func() {
					ui.Icon(c, Icon("layers")).Size(13, 13).TextColor(t.TextMuted)
					ui.Text(c, col.Name).FontSize(12.5).TextColor(t.Text).Grow(1).MinWidth(0).SingleLine()
				})
			}
			ui.Box(c).Height(1).FillWidth().Background(pal.Line).Margin(4, 0)
			newRow := ui.ButtonBase(c.Key("api-save-col-new")).Row().FillWidth().Padding(7, 10).Radius(8).Gap(8).
				AlignItems(ui.Center).Label(locales.ApiNewCollection()).OnClick(func() {
				s.saveColOpen = false
				s.newColDlg = apiNewColDlgState{open: true}
			})
			if newRow.Hovered() {
				newRow.Background(menuHoverBg(t))
			}
			newRow.Children(func() {
				ui.Icon(c, Icon("plus")).Size(13, 13).TextColor(t.TextMuted)
				ui.Text(c, locales.ApiNewCollection()).FontSize(12.5).TextColor(t.Text).Grow(1).MinWidth(0).SingleLine()
			})
		})
	})
}

func (a *App) apiRequestMorePopover(c *ui.Context, anchor ui.Element, tab *apiOpenTab, env store.APIEnvironment) {
	s := &a.apiState
	t := c.Theme()
	styledPopover(c.Key("api-req-more-pop"), anchor, &s.moreMenuOpen, func() {
		ui.Column(c).Width(230).Gap(2).Children(func() {
			menuBtn := func(key, iconName, label string, onClick func()) {
				b := ui.ButtonBase(c.Key(key)).FillWidth().Padding(7, 10).Radius(8).Gap(8).
					AlignItems(ui.Center).Label(label).OnClick(func() {
					s.moreMenuOpen = false
					onClick()
				})
				if b.Hovered() {
					b.Background(menuHoverBg(t))
				}
				b.Children(func() {
					ui.Icon(c, Icon(iconName)).Size(13, 13).TextColor(t.TextMuted)
					ui.Text(c, label).FontSize(12.5).TextColor(t.Text).Grow(1).SingleLine()
				})
			}

			menuBtn("api-copy-curl", "copy", locales.ApiCopyCurl(), func() {
				vars, secrets := a.apiResolvedVarsForEnv(env)
				cmd := apiclient.ToCurl(tab.req, vars, secrets, false)
				c.WriteClipboard(cmd)
				c.Toast(locales.ApiCopiedCurl())
			})
			menuBtn("api-copy-curl-sec", "key-round", locales.ApiCopyCurlSecrets(), func() {
				vars, secrets := a.apiResolvedVarsForEnv(env)
				cmd := apiclient.ToCurl(tab.req, vars, secrets, true)
				c.WriteClipboard(cmd)
				c.Toast(locales.PrepareCopied())
			})
			if s.activeSourceKind == apiSourceHTTPFile && s.activeFilePath != "" {
				menuBtn("api-menu-save-http", "file-text", locales.ApiSaveHttpFile(), func() {
					a.saveActiveHTTPFile(tab)
				})
			}
		})
	})
}

func (a *App) apiKVEditor(c *ui.Context, keyPrefix string, list *[]store.APIKeyValue, addLabel string, onDirty func()) {
	t := c.Theme()
	pal := Colors(t)
	ui.Column(c).Gap(6).FillWidth().Children(func() {
		if len(*list) > 0 {
			ui.Scroll(c.Key(keyPrefix + ":scroll")).MaxHeight(136).FillWidth().Children(func() {
				ui.Column(c).Gap(6).Padding(0, 14, 0, 0).FillWidth().Children(func() {
					for i := range *list {
						idx := i
						rowKey := fmt.Sprintf("%s-%d", keyPrefix, i)
						ui.Row(c).Gap(8).AlignItems(ui.Center).FillWidth().Children(func() {
							ui.Checkbox(c.Key(rowKey+":en"), &(*list)[i].Enabled, "").OnChange(onDirty)
							ui.TextInput(c.Key(rowKey+":k"), &(*list)[i].Key).Placeholder(locales.ApiKeyPlaceholder()).
								Font(FontMono).Height(controlHeight).Width(180).OnChange(onDirty)
							ui.TextInput(c.Key(rowKey+":v"), &(*list)[i].Value).Placeholder(locales.ApiValuePlaceholder()).
								Font(FontMono).Height(controlHeight).Grow(1).MinWidth(0).OnChange(onDirty)
							delBtn := ui.ButtonBase(c.Key(rowKey+":del")).Size(controlHeight, controlHeight).Radius(6).Center().Shrink(0).
								Label(locales.KubeBulkDelete()).Tooltip(locales.KubeBulkDelete()).Transition(colorFade).OnClick(func() {
								if idx >= 0 && idx < len(*list) {
									*list = slices.Delete(*list, idx, idx+1)
									onDirty()
								}
							})
							delFg := t.TextMuted
							if delBtn.Hovered() {
								delBtn.Background(pal.DangerSoft)
								delFg = t.Danger
							}
							delBtn.Children(func() {
								ui.Icon(c, Icon("trash-2")).Size(14, 14).TextColor(delFg)
							})
						})
					}
				})
			})
		}
		ui.Row(c).Children(func() {
			ui.Button(c.Key(keyPrefix+":add"), "+ "+addLabel).Height(controlHeight).OnClick(func() {
				*list = append(*list, store.APIKeyValue{Enabled: true})
				onDirty()
			})
		})
		_ = t
	})
}

func (a *App) apiAuthEditor(c *ui.Context, tab *apiOpenTab, env store.APIEnvironment) {
	t := c.Theme()
	pal := Colors(t)
	authOpts := []string{apiclient.AuthNone, apiclient.AuthBearer, apiclient.AuthBasic, apiclient.AuthAPIKey, apiclient.AuthOAuth2}

	ui.Column(c).Gap(10).FillWidth().Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			styledSelectWith(c.Key("api-auth-type:"+tab.id), "", &tab.authTypeSel, authOpts, func(opt string) (string, string) {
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
			}).Width(240).Height(controlHeight).OnChange(func() {
				tab.req.Auth.Type = tab.authTypeSel
				tab.dirty = true
			})
		})

		switch tab.req.Auth.Type {
		case apiclient.AuthBearer:
			ui.TextInput(c.Key("api-auth-bearer:"+tab.id), &tab.req.Auth.Token).
				Placeholder("{{token}}").Font(FontMono).FillWidth().Height(controlHeight).
				OnChange(func() { tab.dirty = true })
		case apiclient.AuthBasic:
			ui.Row(c).Gap(8).FillWidth().Children(func() {
				ui.TextInput(c.Key("api-auth-user:"+tab.id), &tab.req.Auth.Username).
					Placeholder("username").Font(FontMono).Grow(1).Height(controlHeight).
					OnChange(func() { tab.dirty = true })
				ui.TextInput(c.Key("api-auth-pass:"+tab.id), &tab.req.Auth.Password).
					Placeholder("{{password}}").Font(FontMono).Grow(1).Height(controlHeight).
					OnChange(func() { tab.dirty = true })
			})
		case apiclient.AuthAPIKey:
			ui.Row(c).Gap(8).FillWidth().Children(func() {
				ui.TextInput(c.Key("api-auth-akn:"+tab.id), &tab.req.Auth.APIKeyName).
					Placeholder("X-API-Key").Font(FontMono).Width(180).Height(controlHeight).
					OnChange(func() { tab.dirty = true })
				ui.TextInput(c.Key("api-auth-akv:"+tab.id), &tab.req.Auth.APIKeyValue).
					Placeholder("{{apiKey}}").Font(FontMono).Grow(1).Height(controlHeight).
					OnChange(func() { tab.dirty = true })
				styledSelect(c.Key("api-auth-akin:"+tab.id), &tab.apiKeyInSel, []string{"header", "query"}).
					Width(100).Height(controlHeight).OnChange(func() {
					tab.req.Auth.APIKeyIn = tab.apiKeyInSel
					tab.dirty = true
				})
			})
		case apiclient.AuthOAuth2:
			ui.Column(c).Gap(8).FillWidth().Children(func() {
				ui.TextInput(c.Key("api-oauth-url:"+tab.id), &tab.req.Auth.OAuthTokenURL).
					Placeholder(locales.ApiOAuthTokenURL()).Font(FontMono).FillWidth().Height(controlHeight).
					OnChange(func() { tab.dirty = true })
				ui.Row(c).Gap(8).FillWidth().Children(func() {
					ui.TextInput(c.Key("api-oauth-cid:"+tab.id), &tab.req.Auth.OAuthClientID).
						Placeholder(locales.ApiOAuthClientID()).Font(FontMono).Grow(1).Height(controlHeight).
						OnChange(func() { tab.dirty = true })
					ui.TextInput(c.Key("api-oauth-sec:"+tab.id), &tab.req.Auth.OAuthSecretRef).
						Placeholder(locales.ApiOAuthClientSecret()).Font(FontMono).Grow(1).Height(controlHeight).
						OnChange(func() { tab.dirty = true })
				})
				ui.Row(c).Gap(8).AlignItems(ui.Center).FillWidth().Children(func() {
					ui.TextInput(c.Key("api-oauth-scope:"+tab.id), &tab.req.Auth.OAuthScope).
						Placeholder(locales.ApiOAuthScope()).Font(FontMono).Grow(1).Height(controlHeight).
						OnChange(func() { tab.dirty = true })
					ui.Button(c.Key("api-oauth-fetch:"+tab.id), locales.ApiOAuthFetchToken()).Height(controlHeight).
						Disabled(tab.oauthFetching).OnClick(func() {
						a.fetchOAuth2ForTab(tab, env)
					})
				})
				if tab.oauthNotice != "" {
					ui.Text(c, tab.oauthNotice).FontSize(11.5).TextColor(pal.InfoText)
				}
			})
		default:
			ui.Text(c, locales.ApiAuthNone()).FontSize(12).TextColor(t.TextMuted)
		}
	})
}

func (a *App) apiBodyEditor(c *ui.Context, tab *apiOpenTab) {
	t := c.Theme()
	pal := Colors(t)
	bodyTypes := []string{apiclient.BodyNone, apiclient.BodyJSON, apiclient.BodyGraphQL, apiclient.BodyText, apiclient.BodyForm}

	ui.Column(c).Gap(8).FillWidth().Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			styledSelectWith(c.Key("api-body-type:"+tab.id), "", &tab.bodyTypeSel, bodyTypes, func(opt string) (string, string) {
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
			}).Width(180).Height(controlHeight).OnChange(func() {
				tab.req.BodyType = tab.bodyTypeSel
				if tab.bodyEditor != nil && tab.bodyEditor.Buffer != nil {
					tab.bodyEditor.Buffer.SetLanguage(editor.LanguageFor(bodyLangFile(tab.bodyTypeSel)))
				}
				tab.dirty = true
			})
		})

		if apiclient.NormalizeBodyType(tab.req.BodyType) != apiclient.BodyNone {
			ed := tab.ensureBodyEditor()
			ui.Box(c).Height(150).FillWidth().Radius(8).Clip().BorderWidth(1).BorderColor(pal.Divider).Children(func() {
				editor.View(c.Key("api-body-ed:"+tab.id), ed).Fill()
			})
			if ed.Buffer != nil {
				cur := ed.Buffer.String()
				if cur != tab.req.Body {
					tab.req.Body = cur
					tab.dirty = true
				}
			}
			if apiclient.NormalizeBodyType(tab.req.BodyType) == apiclient.BodyGraphQL {
				ui.Text(c, locales.ApiGraphQLVars()).FontSize(11).TextColor(t.TextMuted)
				ui.TextInput(c.Key("api-gql-vars:"+tab.id), &tab.req.GraphQLVars).
					Placeholder(`{"id": "1"}`).Font(FontMono).FillWidth().Height(controlHeight).
					OnChange(func() { tab.dirty = true })
			}
		}
	})
}

func (a *App) apiSettingsEditor(c *ui.Context, tab *apiOpenTab) {
	t := c.Theme()
	follow := tab.req.FollowRedirects == nil || *tab.req.FollowRedirects

	ui.Column(c).Gap(10).FillWidth().Children(func() {
		ui.Row(c).Gap(12).AlignItems(ui.Center).FillWidth().Children(func() {
			ui.Text(c, locales.ApiTimeoutSec()).FontSize(12).TextColor(t.Text).Width(180)
			ui.TextInput(c.Key("api-set-timeout:"+tab.id), &tab.timeoutStr).
				Font(FontMono).Width(90).Height(controlHeight).OnChange(func() {
				if v, err := strconv.Atoi(strings.TrimSpace(tab.timeoutStr)); err == nil && v > 0 {
					tab.req.TimeoutSec = v
					tab.dirty = true
				}
			})
			ui.Spacer(c)
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, locales.ApiFollowRedirects()).FontSize(12).TextColor(t.Text)
				toggle(c, "api-set-redir:"+tab.id, &follow).
					Label(locales.ApiFollowRedirects()).
					OnChange(func() {
						next := follow
						tab.req.FollowRedirects = &next
						tab.dirty = true
					})
			})
		})
		ui.Row(c).Gap(12).AlignItems(ui.Center).FillWidth().Children(func() {
			ui.Text(c, locales.ApiCustomCA()).FontSize(12).TextColor(t.Text).Width(180)
			ui.TextInput(c.Key("api-set-ca:"+tab.id), &tab.req.CustomCAPath).
				Placeholder("/path/to/corporate-ca.pem").Font(FontMono).Grow(1).Height(controlHeight).
				OnChange(func() { tab.dirty = true })
		})
		ui.Row(c).Gap(12).AlignItems(ui.Center).FillWidth().Children(func() {
			ui.Text(c, locales.ApiProxyURL()).FontSize(12).TextColor(t.Text).Width(180)
			ui.TextInput(c.Key("api-set-proxy:"+tab.id), &tab.req.ProxyURL).
				Placeholder("http://127.0.0.1:8888").Font(FontMono).Grow(1).Height(controlHeight).
				OnChange(func() { tab.dirty = true })
		})
	})
}

func (a *App) apiResponseIsland(c *ui.Context, tab *apiOpenTab, env store.APIEnvironment) {
	t := c.Theme()
	pal := Colors(t)

	ui.Column(c.Key("api-resp-island:" + tab.id)).Grow(1).MinHeight(0).FillWidth().Radius(12).Clip().
		Background(t.Background).BorderWidth(1).BorderColor(pal.Divider).Children(func() {
		if tab.lastErr != "" {
			ui.Box(c).Padding(14, 14).Shrink(0).Children(func() {
				warningWith(c, tab.lastErr, nil)
			})
			return
		}
		if tab.lastResp == nil {
			ui.Column(c).Grow(1).MinHeight(0).Center().Padding(28, 18).Gap(6).FillWidth().Children(func() {
				ui.Text(c, locales.ApiRespEmpty()).FontSize(12.5).TextColor(t.TextMuted).Wrap()
				ui.Text(c, "Cmd/Ctrl+Enter · "+locales.ApiSend()).Font(FontMono).FontSize(11).TextColor(pal.TextFaint)
			})
			return
		}

		resp := tab.lastResp
		sbg, sfg := apiStatusColors(t, resp.StatusCode)

		// Header strip: status badge + timings + size + response view segment.
		ui.Row(c).Shrink(0).Padding(10, 14).Gap(8).AlignItems(ui.Center).
			BorderWidth(0, 0, 1, 0).BorderColor(pal.Line).Children(func() {
			ui.Box(c).Padding(3, 8).Radius(6).Background(sbg).Shrink(0).Children(func() {
				ui.Text(c, resp.Status).Font(FontMono).FontSize(11.5).FontWeight(700).TextColor(sfg)
			})
			timingsTip := locales.ApiTimingsDetail(
				fmt.Sprintf("%d ms", resp.Timings.DNS.Milliseconds()),
				fmt.Sprintf("%d ms", resp.Timings.TLS.Milliseconds()),
				fmt.Sprintf("%d ms", resp.Timings.TTFB.Milliseconds()),
				fmt.Sprintf("%d ms", resp.Timings.Total.Milliseconds()),
			)
			meta := fmt.Sprintf("%d ms · %s", resp.Timings.Total.Milliseconds(), formatBytes(resp.SizeBytes))
			ui.Text(c, meta).Font(FontMono).FontSize(11.5).TextColor(t.TextMuted).Tooltip(timingsTip).SingleLine()

			ui.Spacer(c)

			respSegs := []segment{
				{locales.ApiRespPretty(), ""},
				{locales.ApiRespRaw(), ""},
				{locales.ApiRespHeaders(), positiveCount(len(resp.Headers))},
				{locales.ApiRespCookies(), positiveCount(len(resp.Cookies))},
				{locales.ApiRespDiff(), ""},
			}
			segments(c, "api-resp-sub:"+tab.id, &tab.respSubTab, respSegs)
		})

		if resp.Truncated {
			ui.Box(c).Shrink(0).Padding(10, 14, 0, 14).Children(func() {
				warningWith(c, locales.ApiRespTruncated(formatBytes(resp.SizeBytes)), func() {
					if a.SaveAPIResponseToFile != nil {
						ui.Button(c.Key("api-resp-save:"+tab.id), locales.ApiRespSaveFile()).Height(24).OnClick(func() {
							a.SaveAPIResponseToFile(resp.Body, tab.req.Name)
						})
					}
				})
			})
		}

		// Body content by sub-tab.
		switch tab.respSubTab {
		case 0, 1: // Pretty / Raw
			prettyText, isJSON := apiclient.PrettyJSON(resp.Body)
			displayText := prettyText
			if tab.respSubTab == 1 || !isJSON {
				displayText = string(resp.Body)
			}

			ui.Row(c).Shrink(0).Padding(12, 14, 10, 14).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.TextInput(c.Key("api-resp-search:"+tab.id), &tab.respSearch).
					Placeholder(locales.ApiRespSearch()).Width(220).Height(controlHeight)
				ui.Spacer(c)
				if isJSON {
					ui.Button(c.Key("api-extract-btn:"+tab.id), locales.ApiExtractVar()).Height(controlHeight).Shrink(0).OnClick(func() {
						a.openAPIExtractDialog(tab)
					})
				}
				ui.Button(c.Key("api-copy-resp:"+tab.id), locales.KubeLogsCopy()).Height(controlHeight).Shrink(0).OnClick(func() {
					c.WriteClipboard(displayText)
					c.Toast(locales.PrepareCopied())
				})
			})

			shownText := displayText
			if q := strings.ToLower(strings.TrimSpace(tab.respSearch)); q != "" {
				var matched []string
				for line := range strings.SplitSeq(displayText, "\n") {
					if strings.Contains(strings.ToLower(line), q) {
						matched = append(matched, line)
					}
				}
				shownText = strings.Join(matched, "\n")
			}

			langFile := ""
			if tab.respSubTab == 0 {
				langFile = responseLangFile(resp.ContentType, isJSON)
			}
			ed := tab.ensureRespEditor(shownText, langFile)
			ui.Box(c).Grow(1).MinHeight(0).FillWidth().Padding(0, 14, 12, 14).Children(func() {
				ui.Box(c).Fill().Radius(8).Clip().Background(t.Background).BorderWidth(1).BorderColor(pal.Line).Padding(4, 2).Children(func() {
					editor.View(c.Key("api-resp-ed:"+tab.id), ed).Fill()
				})
			})

		case 2: // Headers
			ui.Scroll(c.Key("api-resp-headers-scroll:" + tab.id)).Grow(1).MinHeight(0).FillWidth().Children(func() {
				a.apiHeadersTable(c, resp.Headers)
			})

		case 3: // Cookies
			ui.Scroll(c.Key("api-resp-cookies-scroll:" + tab.id)).Grow(1).MinHeight(0).FillWidth().Children(func() {
				a.apiCookiesTable(c, resp.Cookies)
			})

		case 4: // Diff
			a.apiResponseDiffView(c, tab)
		}

		// Pinned footer line with content type & TLS version.
		ui.Row(c).Shrink(0).Padding(8, 14).BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).Gap(10).Children(func() {
			info := resp.ContentType
			if resp.TLSVersion != "" {
				if info != "" {
					info += " · "
				}
				info += resp.TLSVersion
			}
			ui.Text(c, info).Font(FontMono).FontSize(11).TextColor(pal.TextFaint).Grow(1).MinWidth(0).SingleLine()
			ui.Text(c, env.Name).Font(FontMono).FontSize(11).TextColor(pal.TextFaint).Shrink(0)
		})
	})
}

func (a *App) apiHeadersTable(c *ui.Context, hdrs http.Header) {
	t := c.Theme()
	pal := Colors(t)
	keys := make([]string, 0, len(hdrs))
	for k := range hdrs {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	ui.Column(c).Padding(8, 14, 12, 14).Gap(4).FillWidth().Children(func() {
		for _, k := range keys {
			v := strings.Join(hdrs.Values(k), ", ")
			ui.Row(c).Padding(5, 0).Gap(12).BorderWidth(0, 0, 1, 0).BorderColor(pal.Line).Children(func() {
				ui.Text(c, k).Font(FontMono).FontSize(11.5).FontWeight(600).TextColor(t.TextMuted).Width(200).Shrink(0)
				ui.Text(c, v).Font(FontMono).FontSize(11.5).TextColor(t.Text).Grow(1).MinWidth(0).Wrap()
			})
		}
	})
}

func (a *App) apiCookiesTable(c *ui.Context, cookies []apiclient.CookieInfo) {
	t := c.Theme()
	pal := Colors(t)
	if len(cookies) == 0 {
		ui.Box(c).Padding(16, 14).Children(func() {
			ui.Text(c, "No cookies").FontSize(12).TextColor(t.TextMuted)
		})
		return
	}
	ui.Column(c).Padding(8, 14, 12, 14).Gap(4).FillWidth().Children(func() {
		for _, ck := range cookies {
			flags := ""
			if ck.HTTPOnly {
				flags += "HttpOnly "
			}
			if ck.Secure {
				flags += "Secure"
			}
			ui.Row(c).Padding(5, 0).Gap(12).BorderWidth(0, 0, 1, 0).BorderColor(pal.Line).Children(func() {
				ui.Text(c, ck.Name).Font(FontMono).FontSize(11.5).FontWeight(600).TextColor(t.Text).Width(160).Shrink(0)
				ui.Text(c, ck.Value).Font(FontMono).FontSize(11.5).TextColor(t.TextMuted).Grow(1).MinWidth(0).Wrap()
				if flags != "" {
					ui.Text(c, strings.TrimSpace(flags)).Font(FontMono).FontSize(10.5).TextColor(pal.TextFaint).Shrink(0)
				}
			})
		}
	})
}

func (a *App) apiResponseDiffView(c *ui.Context, tab *apiOpenTab) {
	t := c.Theme()
	pal := Colors(t)
	s := &a.apiState

	var base *apiclient.Response
	if tab.diffBaseIdx >= 0 && tab.diffBaseIdx < len(s.history) {
		base = s.history[tab.diffBaseIdx].Response
	} else {
		base = tab.prevResp
	}

	if base == nil {
		ui.Box(c).Grow(1).MinHeight(0).Padding(18, 14).Children(func() {
			ui.Text(c, locales.ApiDiffNoBaseline()).FontSize(12).TextColor(t.TextMuted).Wrap()
		})
		return
	}

	diff := apiclient.DiffResponses(base, tab.lastResp)

	ui.Column(c).Grow(1).MinHeight(0).Padding(10, 14, 12, 14).Gap(8).FillWidth().Children(func() {
		ui.Row(c).Shrink(0).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Box(c).Padding(4, 10).Radius(6).Background(pal.Subtle).BorderWidth(1).BorderColor(pal.Line).Children(func() {
				ui.Text(c, fmt.Sprintf("%s: %s · %s", locales.ApiDiffBase(), base.EnvName, base.Status)).
					Font(FontMono).FontSize(11).TextColor(t.TextMuted)
			})
			ui.Box(c).Padding(4, 10).Radius(6).Background(pal.AccentSoft).Children(func() {
				ui.Text(c, fmt.Sprintf("%s: %s · %s", locales.ApiDiffCurrent(), tab.lastResp.EnvName, tab.lastResp.Status)).
					Font(FontMono).FontSize(11).TextColor(pal.AccentInk)
			})
			ui.Spacer(c)
			ui.Text(c, locales.ApiDiffSummary(diff.AddedCount, diff.RemovedCnt, len(diff.HeaderDiffs))).
				Font(FontMono).FontSize(11).TextColor(pal.TextFaint)
		})

		ui.Scroll(c.Key("api-diff-scroll:" + tab.id)).Grow(1).MinHeight(0).FillWidth().Children(func() {
			ui.Column(c).Gap(1).FillWidth().Children(func() {
				for _, line := range diff.BodyLines {
					row := ui.Row(c).Padding(2, 8).Radius(3).FillWidth().Gap(8)
					prefix := " "
					fg := t.Text
					switch line.Kind {
					case apiclient.DiffAdded:
						row.Background(pal.SuccessSoft)
						prefix = "+"
						fg = pal.SuccessText
					case apiclient.DiffRemoved:
						row.Background(pal.DangerSoft)
						prefix = "-"
						fg = pal.DangerText
					}
					row.Children(func() {
						ui.Text(c, prefix).Font(FontMono).FontSize(11.5).FontWeight(700).TextColor(fg).Width(12).Shrink(0)
						ui.Text(c, line.Text).Font(FontMono).FontSize(11.5).TextColor(fg).Grow(1).MinWidth(0)
					})
				}
			})
		})
	})
}

func (a *App) apiStreamIsland(c *ui.Context, tab *apiOpenTab) {
	t := c.Theme()
	pal := Colors(t)
	proto := apiclient.NormalizeProtocol(tab.req.Protocol)

	ui.Column(c.Key("api-stream-island:" + tab.id)).Grow(1).MinHeight(0).FillWidth().Radius(12).Clip().
		Background(t.Background).BorderWidth(1).BorderColor(pal.Divider).Children(func() {
		ui.Row(c).Shrink(0).Padding(10, 14).Gap(8).AlignItems(ui.Center).
			BorderWidth(0, 0, 1, 0).BorderColor(pal.Line).Children(func() {
			statusText := "Disconnected"
			bg, fg := pal.Muted, t.TextMuted
			if tab.streamConnected {
				statusText = "Connected · " + strings.ToUpper(proto)
				bg, fg = pal.SuccessSoft, pal.SuccessText
			}
			ui.Box(c).Padding(3, 8).Radius(6).Background(bg).Children(func() {
				ui.Text(c, statusText).Font(FontMono).FontSize(11).FontWeight(600).TextColor(fg)
			})
			ui.TextInput(c.Key("api-stream-flt:"+tab.id), &tab.streamFilter).
				Placeholder(locales.ApiRespSearch()).Width(200).Height(26)
			ui.Spacer(c)
			pauseLabel := locales.ApiStreamPause()
			if tab.streamPaused {
				pauseLabel = locales.ApiStreamResume()
			}
			ui.Button(c.Key("api-stream-pause:"+tab.id), pauseLabel).Height(26).OnClick(func() {
				tab.streamPaused = !tab.streamPaused
			})
			ui.Button(c.Key("api-stream-clear:"+tab.id), locales.ApiInspClear()).Height(26).OnClick(func() {
				tab.streamMessages = nil
			})
		})

		if tab.lastErr != "" {
			ui.Box(c).Shrink(0).Padding(10, 14, 0, 14).Children(func() {
				warningWith(c, tab.lastErr, nil)
			})
		}

		// WebSocket send bar.
		if proto == apiclient.ProtocolWS {
			ui.Row(c).Shrink(0).Padding(10, 14, 6, 14).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.TextInput(c.Key("api-ws-send-in:"+tab.id), &tab.streamInput).
					Placeholder(locales.ApiStreamSendPlaceholder()).Font(FontMono).Grow(1).Height(28).
					OnSubmit(func() { a.sendAPIWSFrame(tab) })
				ui.PrimaryButton(c.Key("api-ws-send-btn:"+tab.id), locales.ApiStreamSend()).Height(28).
					Disabled(!tab.streamConnected || strings.TrimSpace(tab.streamInput) == "").
					OnClick(func() { a.sendAPIWSFrame(tab) })
			})
		}

		// Live messages feed.
		flt := strings.ToLower(strings.TrimSpace(tab.streamFilter))
		ui.Scroll(c.Key("api-stream-scroll:"+tab.id)).Grow(1).MinHeight(0).FillWidth().Padding(8, 14, 12, 14).Children(func() {
			ui.Column(c).Gap(4).FillWidth().Children(func() {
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
					ui.Row(c).Padding(5, 8).Radius(6).Background(pal.Subtle).Gap(8).AlignItems(ui.Start).FillWidth().Children(func() {
						ui.Text(c, m.Timestamp.Format("15:04:05")).Font(FontMono).FontSize(10.5).TextColor(pal.TextFaint).Shrink(0)
						ui.Text(c, dirTag).Font(FontMono).FontSize(11).FontWeight(700).TextColor(dirColor).Shrink(0)
						if m.Event != "" {
							ui.Text(c, m.Event).Font(FontMono).FontSize(10.5).FontWeight(600).TextColor(pal.AccentInk).Shrink(0)
						}
						ui.Text(c, m.Data).Font(FontMono).FontSize(11.5).TextColor(t.Text).Grow(1).MinWidth(0).Wrap()
					})
				}
			})
		})
	})
}

func (a *App) triggerAPISend(tab *apiOpenTab) {
	if tab == nil {
		return
	}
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
		return
	}
	a.executeAPITab(tab, env)
}

func (a *App) executeAPITab(tab *apiOpenTab, env store.APIEnvironment) {
	if tab == nil {
		return
	}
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
		a.ConnectAPIWebSocket(tab.id, tab.req, opts, func(msg apiclient.StreamMessage) {
			if !tab.streamPaused {
				tab.streamMessages = append(tab.streamMessages, msg)
				if len(tab.streamMessages) > 500 {
					tab.streamMessages = tab.streamMessages[len(tab.streamMessages)-500:]
				}
			}
		}, func(err error) {
			tab.streamConnected = false
			if err != nil {
				tab.lastErr = err.Error()
			}
		})

	case apiclient.ProtocolSSE:
		if a.StartAPISSE == nil {
			return
		}
		tab.streamConnected = true
		a.StartAPISSE(tab.id, tab.req, opts, func(msg apiclient.StreamMessage) {
			if !tab.streamPaused {
				tab.streamMessages = append(tab.streamMessages, msg)
				if len(tab.streamMessages) > 500 {
					tab.streamMessages = tab.streamMessages[len(tab.streamMessages)-500:]
				}
			}
		}, func(err error) {
			tab.streamConnected = false
			if err != nil {
				tab.lastErr = err.Error()
			}
		})

	default:
		if a.RunAPIRequest == nil {
			return
		}
		tab.running = true
		tab.startedAt = time.Now()
		a.RunAPIRequest(tab.id, tab.req, opts, func(resp *apiclient.Response, hist []apiclient.HistoryEntry, err error) {
			tab.running = false
			if err != nil {
				tab.lastErr = err.Error()
				return
			}
			if tab.lastResp != nil {
				tab.prevResp = tab.lastResp
			}
			tab.lastResp = resp
			tab.respEditor = nil
			a.apiState.history = hist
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
}

func (a *App) sendAPIWSFrame(tab *apiOpenTab) {
	payload := tab.streamInput
	if strings.TrimSpace(payload) == "" || a.SendAPIWebSocket == nil {
		return
	}
	if err := a.SendAPIWebSocket(tab.id, payload); err != nil {
		tab.lastErr = err.Error()
		return
	}
	tab.streamMessages = append(tab.streamMessages, apiclient.StreamMessage{
		Timestamp: time.Now(),
		Direction: "out",
		Data:      payload,
	})
	tab.streamInput = ""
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
	a.FetchAPIOAuth2Token(tokenURL, clientID, clientSecret, scope, func(accessToken string, err error) {
		tab.oauthFetching = false
		if err != nil {
			tab.oauthNotice = err.Error()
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
	})
}

func (a *App) saveActiveHTTPFile(tab *apiOpenTab) {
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
	})
}

func (a *App) saveTabToCollection(tab *apiOpenTab) {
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
		return
	}
}
