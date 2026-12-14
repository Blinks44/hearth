package ui

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/apiclient"
	"github.com/Blinks44/hearth/internal/store"
	"github.com/Blinks44/hearth/locales"
)

func (a *App) syncAPITrafficRecording(curRoute string) {
	if a.SetAPITrafficRecording == nil {
		return
	}
	onInspector := curRoute == apiInspectorPage || (curRoute == apiPage && a.apiState.hubSection == 1)
	want := (onInspector && !a.apiState.inspector.paused) || a.APIForwardProxyStatus.Running
	if want != a.apiState.trafficTapActive {
		a.apiState.trafficTapActive = want
		a.SetAPITrafficRecording(want)
	}
}

func (a *App) apiHubView(c *ui.Context, p page) {
	t := c.Theme()
	pal := Colors(t)
	s := &a.apiState
	envs := a.ensureAPIEnvironments()
	sources := a.apiSources()
	section := s.hubSection
	if p.path == apiInspectorPage {
		section = 1
	}

	ui.Column(c).Fill().Children(func() {
		a.headerWith(c, p.title(), locales.ApiSubtitle(), headerExtras{
			before: func() {
				if section == 1 {
					a.apiInspectorStatusPill(c)
				}
			},
			after: func() {
				if section == 1 {
					a.apiInspectorHeaderActions(c)
					return
				}
				a.refreshScanButton(c, "api-refresh")
				plusActionButton(c.Key("api-new-col"), locales.ApiNewCollection(), controlHeight).Shrink(0).OnClick(func() {
					s.newColDlg = apiNewColDlgState{open: true}
				})
				ui.PrimaryButton(c.Key("api-import-btn"), locales.ApiImport()).Height(controlHeight).Shrink(0).OnClick(func() {
					s.importDlg = apiImportDlgState{open: true, tab: 0}
				})
			},
			help: func() {
				helpSection(c, p.title(), "", true, func() {
					helpRow(c, locales.ApiTitle(), locales.ApiEnvFooterNote(), true)
					helpRow(c, locales.ApiInspectorTitle(), locales.ApiInspFooterNote(), false)
				})
			},
		})

		isNarrow := narrow(c)

		a.canvasScroll(c, "api-hub-scroll:"+p.path, func() {
			ui.Column(c).Gap(18).Padding(22, 28, 24, 28).Children(func() {
				// Single top toolbar matching Docker / Kubernetes: sliding segments left, search right.
				toolbar := ui.Row(c).Gap(12).AlignItems(ui.Center)
				if isNarrow {
					toolbar.Wrap()
				}
				toolbar.Children(func() {
					inspCount := ""
					if n := len(a.APITrafficRecords); n > 0 {
						inspCount = strconv.Itoa(n)
					} else if a.APIForwardProxyStatus.Running {
						inspCount = "ON"
					}
					nextSec := section
					segments(c, "api-top-section:"+p.path, &nextSec, []segment{
						{locales.ApiTabRequests(), positiveCount(len(sources))},
						{locales.ApiTabInspector(), inspCount},
					})
					if nextSec != section {
						s.hubSection = nextSec
						if p.path == apiInspectorPage && nextSec == 0 {
							a.router.Push(apiPage)
						}
					}
					ui.Spacer(c)
					if section == 1 {
						searchIn := ui.TextInput(c.Key("api-insp-search:"+p.path), &s.inspector.search).
							Placeholder(locales.ApiInspSearch()).Height(controlHeight)
						if isNarrow {
							searchIn.Grow(1).MinWidth(150).MaxWidth(240)
						} else {
							searchIn.Width(240)
						}
					} else {
						searchIn := ui.TextInput(c.Key("api-hub-search:"+p.path), &s.hubSearch).
							Placeholder(locales.ApiSearchPlaceholder()).Height(controlHeight)
						if isNarrow {
							searchIn.Grow(1).MinWidth(150).MaxWidth(240)
						} else {
							searchIn.Width(240)
						}
					}
				})

				if section == 1 {
					a.apiInspectorBody(c)
					return
				}

				// Show source type filter chips only when there is at least one source.
				if len(sources) > 0 {
					cntHTTP, cntOpenAPI, cntCol := 0, 0, 0
					for _, src := range sources {
						switch src.kind {
						case apiSourceHTTPFile:
							cntHTTP++
						case apiSourceOpenAPI:
							cntOpenAPI++
						case apiSourceCollection:
							cntCol++
						}
					}
					ui.Row(c).Gap(6).AlignItems(ui.Center).Wrap().Children(func() {
						apiFilterChip(c, "api-hub-tab-0", locales.ApiFilterAll(), len(sources), true, s.hubTab == 0, false, func() { s.hubTab = 0 })
						apiFilterChip(c, "api-hub-tab-1", locales.ApiFilterProjects(), cntHTTP, cntHTTP > 0, s.hubTab == 1, false, func() { s.hubTab = 1 })
						apiFilterChip(c, "api-hub-tab-2", locales.ApiFilterOpenAPI(), cntOpenAPI, cntOpenAPI > 0, s.hubTab == 2, false, func() { s.hubTab = 2 })
						apiFilterChip(c, "api-hub-tab-3", locales.ApiFilterCollections(), cntCol, cntCol > 0, s.hubTab == 3, false, func() { s.hubTab = 3 })
					})
				}

				// Filtered list of sources.
				q := strings.ToLower(strings.TrimSpace(s.hubSearch))
				var visible []apiSourceItem
				for _, src := range sources {
					switch s.hubTab {
					case 1:
						if src.kind != apiSourceHTTPFile {
							continue
						}
					case 2:
						if src.kind != apiSourceOpenAPI {
							continue
						}
					case 3:
						if src.kind != apiSourceCollection {
							continue
						}
					}
					if q != "" && !strings.Contains(strings.ToLower(src.name+" "+src.subtitle), q) {
						continue
					}
					visible = append(visible, src)
				}

				leftCol := func() {
					ui.Column(c).Grow(1).MinWidth(0).Gap(12).Children(func() {
						// Sources table island (Projects .http, OpenAPI, Collections).
						groupIsland(c, "api-sources-island", func() {
							ui.Row(c).Padding(9, 16).Gap(10).AlignItems(ui.Center).
								BorderWidth(0, 0, 1, 0).BorderColor(pal.Line).Children(func() {
								ui.Text(c, locales.ApiSourcesHeader()).FontSize(11.5).FontWeight(600).TextColor(pal.TextFaint).Grow(1).MinWidth(0).SingleLine()
								ui.Text(c, locales.ApiColEnv()).FontSize(11.5).FontWeight(600).TextColor(pal.TextFaint).Width(92).SingleLine()
								ui.Text(c, locales.ApiColRequests()).FontSize(11.5).FontWeight(600).TextColor(pal.TextFaint).Width(86).SingleLine()
								ui.Box(c).Width(46)
							})
							if len(visible) == 0 {
								ui.Column(c).Padding(24, 18).Gap(10).AlignItems(ui.Center).Children(func() {
									ui.Text(c, locales.ApiEmptyCollections()).FontSize(12.5).TextColor(t.TextMuted).Wrap()
									ui.Row(c).Gap(8).Children(func() {
										ui.Button(c.Key("api-empty-new-req"), locales.ApiNewRequest()).Height(controlHeight).OnClick(func() {
											a.openBlankAPITab()
											a.router.Push(apiWorkspacePage)
										})
										ui.PrimaryButton(c.Key("api-empty-import"), locales.ApiImport()).Height(controlHeight).OnClick(func() {
											s.importDlg = apiImportDlgState{open: true, tab: 0}
										})
									})
								})
							} else {
								for i, item := range visible {
									a.apiHubSourceRow(c, item, i < len(visible)-1)
								}
							}
						})

						// Recent session requests island.
						titledGroupIsland(c, "api-recent-island", nil, locales.ApiRecentRequests(), func() {
							ui.Text(c, locales.ApiRecentSubtitle()).FontSize(11).TextColor(pal.TextFaint)
						}, func() {
							if len(s.history) == 0 {
								ui.Box(c).Padding(16, 16).Children(func() {
									ui.Text(c, locales.ApiRecentEmpty()).FontSize(12).TextColor(t.TextMuted)
								})
							} else {
								limit := min(len(s.history), 6)
								for i := range limit {
									h := s.history[i]
									a.apiHubHistoryRow(c, h, i < limit-1)
								}
							}
						})
					})
				}

				rightCol := func() {
					col := ui.Column(c).Gap(12)
					if isNarrow {
						col.FillWidth()
					} else {
						col.Width(332).Shrink(0)
					}
					col.Children(func() {
						// Environments & Secrets card.
						a.apiHubEnvironmentsCard(c, envs)

						// Quick start card.
						a.apiHubQuickStartCard(c)
					})
				}

				if isNarrow {
					ui.Column(c).Gap(12).FillWidth().Children(func() {
						leftCol()
						rightCol()
					})
				} else {
					ui.Row(c).Gap(14).AlignItems(ui.Start).FillWidth().Children(func() {
						leftCol()
						rightCol()
					})
				}
			})
		})
	})
}

func apiFilterChip(c *ui.Context, key, label string, count int, showCount, active, danger bool, onClick func()) {
	t := c.Theme()
	pal := Colors(t)
	b := ui.ButtonBase(c.Key(key)).Gap(6).Padding(5, 10, 5, 10).Radius(13).AlignItems(ui.Center).Shrink(0).
		Label(label).BorderWidth(1).Transition(colorFade).OnClick(onClick)
	text, faint := t.Text, pal.TextFaint
	if danger && !active {
		text = pal.DangerText
	}
	switch {
	case active:
		b.Background(t.Text).BorderColor(t.Text)
		text, faint = t.Background, t.Background.Alpha(0.65)
	case b.Hovered():
		b.Background(pal.Subtle).BorderColor(pal.ControlBorder)
	default:
		b.Background(t.Background).BorderColor(pal.ControlBorder)
	}
	b.Children(func() {
		ui.Text(c, label).FontSize(12.5).TextColor(text).SingleLine()
		if showCount {
			ui.Text(c, strconv.Itoa(count)).FontSize(11).TextColor(faint).SingleLine()
		}
	})
}

func (a *App) apiHubSourceRow(c *ui.Context, item apiSourceItem, divider bool) {
	t := c.Theme()
	pal := Colors(t)
	childClicked := false
	row := ui.ButtonBase(c.Key("api-src:"+item.id)).Row().FillWidth().Padding(10, 16).Gap(10).MinHeight(52).
		AlignItems(ui.Center).Label(item.name).Transition(colorFade)
	if row.Hovered() {
		row.Background(pal.RowHover)
	}
	if divider {
		row.BorderWidth(0, 0, 1, 0).BorderColor(pal.Line)
	}
	row.Children(func() {
		iconName := "file-text"
		tileBg := pal.AccentSoft
		tileFg := pal.AccentInk
		switch item.kind {
		case apiSourceOpenAPI:
			iconName = "book-open"
			tileBg = pal.InfoSoft
			tileFg = pal.InfoText
		case apiSourceCollection:
			iconName = "layers"
			tileBg = pal.Subtle
			tileFg = t.TextMuted
		}
		ui.Box(c).Size(28, 28).Radius(7).Background(tileBg).BorderWidth(1).BorderColor(pal.Line).Center().Shrink(0).Children(func() {
			ui.Icon(c, Icon(iconName)).Size(14, 14).TextColor(tileFg)
		})
		ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
			tipIfTruncated(ui.Text(c, item.name).FontSize(13).FontWeight(600).TextColor(t.Text).SingleLine(), item.name)
			sub := item.subtitle
			if sub == "" && item.kind == apiSourceCollection {
				sub = locales.ApiPersonalCollection()
			}
			if sub != "" {
				tipIfTruncated(ui.Text(c, sub).Font(FontMono).FontSize(11).TextColor(t.TextMuted).SingleLine(), sub)
			}
		})

		env := apiclient.FindEnvironment(a.ensureAPIEnvironments(), item.envID)
		ebg, efg := apiEnvColors(t, env.Kind)
		envLabel := env.Name
		if item.kind == apiSourceOpenAPI {
			ebg, efg = pal.InfoSoft, pal.InfoText
			envLabel = "OpenAPI"
		}
		ui.Row(c).Width(92).Shrink(0).AlignItems(ui.Center).Children(func() {
			aiTag(c, envLabel, ebg, efg)
		})

		var countLabel string
		switch item.kind {
		case apiSourceCollection:
			countLabel = locales.ApiRequestCount(item.requestCount)
		case apiSourceOpenAPI:
			countLabel = filepath.Ext(item.filePath)
		default:
			countLabel = ".http"
		}
		ui.Text(c, countLabel).Font(FontMono).FontSize(11.5).TextColor(t.TextMuted).Width(86).Shrink(0).SingleLine()

		ui.Row(c).Width(46).Shrink(0).Gap(4).AlignItems(ui.Center).Children(func() {
			ui.Spacer(c)
			if item.kind == apiSourceCollection {
				del := ui.ButtonBase(c.Key("api-src-del:"+item.collectionID)).Size(24, 24).Radius(6).Center().
					Label(locales.ApiDeleteColAction()).Tooltip(locales.ApiDeleteColAction()).Transition(colorFade).
					OnClick(func() {
						childClicked = true
						a.apiState.deleteColDlg = apiDeleteColDlgState{
							open:  true,
							colID: item.collectionID,
							name:  item.name,
						}
					})
				delFg := t.TextMuted
				if del.Hovered() {
					del.Background(pal.DangerSoft)
					delFg = t.Danger
				}
				del.Children(func() {
					ui.Icon(c, Icon("trash-2")).Size(14, 14).TextColor(delFg)
				})
			}
			chevFg := pal.TextFaint
			if row.Hovered() {
				chevFg = t.Text
			}
			ui.Icon(c, Icon("chevron-right")).Size(14, 14).TextColor(chevFg).Shrink(0)
		})
	})
	if row.Clicked() && !childClicked {
		a.openAPISource(item)
	}
}

func (a *App) apiHubHistoryRow(c *ui.Context, h apiclient.HistoryEntry, divider bool) {
	t := c.Theme()
	pal := Colors(t)
	row := ui.ButtonBase(c.Key("api-hist:"+h.ID)).Row().FillWidth().Padding(9, 16).Gap(10).AlignItems(ui.Center).
		Label(h.Method + " " + h.URL).Transition(colorFade).OnClick(func() {
		tab := a.openAPIRequestTab(h.Request, "history")
		tab.lastResp = h.Response
		a.router.Push(apiWorkspacePage)
	})
	if row.Hovered() {
		row.Background(pal.RowHover)
	}
	if divider {
		row.BorderWidth(0, 0, 1, 0).BorderColor(pal.Line)
	}
	row.Children(func() {
		_, mfg := apiMethodBadgeColors(t, h.Method)
		ui.Text(c, h.Method).Font(FontMono).FontSize(11).FontWeight(700).TextColor(mfg).Width(48).Shrink(0).SingleLine()
		ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
			tipIfTruncated(ui.Text(c, h.URL).Font(FontMono).FontSize(12).FontWeight(500).TextColor(t.Text).SingleLine(), h.URL)
			if h.EnvName != "" {
				ui.Text(c, h.EnvName).FontSize(11).TextColor(t.TextMuted).SingleLine()
			}
		})
		sbg, sfg := apiStatusColors(t, h.StatusCode)
		aiTag(c, fmt.Sprintf("%d", h.StatusCode), sbg, sfg)
		ui.Text(c, fmt.Sprintf("%d ms", h.Duration.Milliseconds())).Font(FontMono).FontSize(11).TextColor(pal.TextFaint).Width(56).Shrink(0).SingleLine()
		ui.Icon(c, Icon("chevron-right")).Size(14, 14).TextColor(pal.TextFaint).Shrink(0)
	})
}

func (a *App) apiHubEnvironmentsCard(c *ui.Context, envs []store.APIEnvironment) {
	t := c.Theme()
	pal := Colors(t)
	listCard(c, locales.ApiEnvironmentsTitle(), locales.ApiEnvSecretBadge(), func() {
		for _, env := range envs {
			_, fg := apiEnvColors(t, env.Kind)
			row := ui.ButtonBase(c.Key("api-hub-env:"+env.ID)).Row().FillWidth().Padding(9, 14).Gap(8).
				AlignItems(ui.Center).BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).
				Label(env.Name).Transition(colorFade).OnClick(func() {
				a.openAPIEnvDialog(env.ID)
			})
			if row.Hovered() {
				row.Background(pal.RowHover)
			}
			row.Children(func() {
				ui.Box(c).Size(7, 7).Radius(4).Background(fg).Shrink(0)
				ui.Text(c, env.Name).FontSize(12.5).FontWeight(500).TextColor(t.Text).Grow(1).MinWidth(0)
				secretCnt := 0
				for _, v := range env.Variables {
					if v.Secret {
						secretCnt++
					}
				}
				meta := locales.ApiVarCount(len(env.Variables))
				if secretCnt > 0 {
					meta = fmt.Sprintf("%s · %d %s", meta, secretCnt, locales.ApiEnvSecretBadge())
				}
				ui.Text(c, meta).Font(FontMono).FontSize(11).TextColor(pal.TextFaint).Shrink(0)
			})
		}
		navListRow(c, "api-hub-cfg-envs", locales.ApiConfigureEnvs(), "", "", func() {
			a.openAPIEnvDialog(a.activeAPIEnv().ID)
		})
	})
}

func (a *App) apiHubQuickStartCard(c *ui.Context) {
	s := &a.apiState
	listCard(c, locales.ApiQuickStartTitle(), "", func() {
		navListRow(c, "api-qs-curl", locales.ApiPasteCurl(), "", "", func() {
			s.importDlg = apiImportDlgState{open: true, tab: 0}
		})
		navListRow(c, "api-qs-openapi", locales.ApiImportOpenAPI(), "", "", func() {
			s.importDlg = apiImportDlgState{open: true, tab: 1}
		})
		navListRow(c, "api-qs-postman", locales.ApiImportPostman(), "", "", func() {
			s.importDlg = apiImportDlgState{open: true, tab: 2}
		})
	})
}
