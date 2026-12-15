package ui

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/apiclient"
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

func (a *App) apiHubView(p page) {
	s := &a.apiState
	isNarrow := narrowReader()

	secSig := boundSignal(func() int {
		a.readAPI()
		if p.path == apiInspectorPage {
			return 1
		}
		return s.hubSection
	}, func(next int) {
		s.hubSection = next
		a.NotifyAPI()
		if p.path == apiInspectorPage && next == 0 {
			a.router.Push(apiPage)
		}
	})
	isInsp := func() bool { return secSig.Get() == 1 }

	inspSearchSig := boundSignal(func() string {
		a.readAPI()
		return s.inspector.search
	}, func(v string) {
		s.inspector.search = v
		a.NotifyAPI()
	})
	hubSearchSig := boundSignal(func() string {
		a.readAPI()
		return s.hubSearch
	}, func(v string) {
		s.hubSearch = v
		a.NotifyAPI()
	})

	searchWidthStyle := style.Dynamic(func() style.Attr {
		if isNarrow() {
			return style.Of(style.Grow(1), style.MinWidth(150), style.MaxWidth(240))
		}
		return style.Width(240)
	})

	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
		a.headerWith(p.title(), locales.ApiSubtitle(), headerExtras{
			before: func() {
				ui.Show(isInsp, func() {
					a.apiInspectorStatusPill()
				})
			},
			after: func() {
				ui.Show(isInsp, func() {
					a.apiInspectorHeaderActions()
				}, func() {
					a.refreshScanButton("api-refresh")
					plusActionButton(locales.ApiNewCollection(), controlHeight).Key("api-new-col-btn").Style(style.NoShrink(true)).OnClick(func() {
						s.newColDlg = apiNewColDlgState{open: true}
						a.NotifyAPI()
					})
					ui.PrimaryButton(locales.ApiImport()).Key("api-import-btn").Style(style.Height(controlHeight), style.NoShrink(true)).OnClick(func() {
						s.importDlg = apiImportDlgState{open: true, tab: 0}
						a.NotifyAPI()
					})
				})
			},
			help: func() {
				helpSection(p.title(), "", true, func() {
					helpRow(locales.ApiTitle(), locales.ApiEnvFooterNote(), true)
					helpRow(locales.ApiInspectorTitle(), locales.ApiInspFooterNote(), false)
				})
			},
		})

		a.canvasScroll("api-hub-scroll:"+p.path, func() {
			ui.Column().Style(style.Gap(18), style.Padding(22, 28, 24, 28)).Children(func() {
				// Single top toolbar matching Docker / Kubernetes: sliding segments left, search right.
				ui.Row().Style(style.Gap(12), style.Align(style.Center), style.Wrap(isNarrow)).Children(func() {
					type segKey struct {
						srcCount  int
						inspCount string
					}
					ui.DynamicOn(func() segKey {
						a.readAPI()
						a.readSnap()
						inspCount := ""
						if n := len(a.APITrafficRecords); n > 0 {
							inspCount = strconv.Itoa(n)
						} else if a.APIForwardProxyStatus.Running {
							inspCount = "ON"
						}
						return segKey{srcCount: len(a.apiSources()), inspCount: inspCount}
					}, func(k segKey) {
						segments("api-top-section:"+p.path, secSig, []segment{
							{locales.ApiTabRequests(), positiveCount(k.srcCount)},
							{locales.ApiTabInspector(), k.inspCount},
						})
					})
					ui.Spacer()
					ui.Show(isInsp, func() {
						ui.TextInput(inspSearchSig).
							Placeholder(locales.ApiInspSearch()).
							Key("api-insp-search:"+p.path).
							Style(style.Height(controlHeight), searchWidthStyle)
					}, func() {
						ui.TextInput(hubSearchSig).
							Placeholder(locales.ApiSearchPlaceholder()).
							Key("api-hub-search:"+p.path).
							Style(style.Height(controlHeight), searchWidthStyle)
					})
				})

				ui.Show(isInsp, func() {
					a.apiInspectorBody()
				}, func() {
					a.apiHubRequestsBody(isNarrow)
				})
			})
		})
	})
}

func (a *App) apiHubRequestsBody(isNarrow func() bool) {
	s := &a.apiState

	sourceCounts := func() (total, httpCnt, openAPICnt, colCnt int) {
		a.readAPI()
		a.readSnap()
		sources := a.apiSources()
		total = len(sources)
		for _, src := range sources {
			switch src.kind {
			case apiSourceHTTPFile:
				httpCnt++
			case apiSourceOpenAPI:
				openAPICnt++
			case apiSourceCollection:
				colCnt++
			}
		}
		return
	}

	// Show source type filter chips only when there is at least one source.
	ui.Show(func() bool {
		total, _, _, _ := sourceCounts()
		return total > 0
	}, func() {
		ui.Row().Style(style.Gap(6), style.Align(style.Center), style.Wrap(true)).Children(func() {
			apiFilterChip("api-hub-tab-0", locales.ApiFilterAll(),
				func() int { total, _, _, _ := sourceCounts(); return total },
				func() bool { return true },
				func() bool { a.readAPI(); return s.hubTab == 0 },
				false, func() { s.hubTab = 0; a.NotifyAPI() })
			apiFilterChip("api-hub-tab-1", locales.ApiFilterProjects(),
				func() int { _, n, _, _ := sourceCounts(); return n },
				func() bool { _, n, _, _ := sourceCounts(); return n > 0 },
				func() bool { a.readAPI(); return s.hubTab == 1 },
				false, func() { s.hubTab = 1; a.NotifyAPI() })
			apiFilterChip("api-hub-tab-2", locales.ApiFilterOpenAPI(),
				func() int { _, _, n, _ := sourceCounts(); return n },
				func() bool { _, _, n, _ := sourceCounts(); return n > 0 },
				func() bool { a.readAPI(); return s.hubTab == 2 },
				false, func() { s.hubTab = 2; a.NotifyAPI() })
			apiFilterChip("api-hub-tab-3", locales.ApiFilterCollections(),
				func() int { _, _, _, n := sourceCounts(); return n },
				func() bool { _, _, _, n := sourceCounts(); return n > 0 },
				func() bool { a.readAPI(); return s.hubTab == 3 },
				false, func() { s.hubTab = 3; a.NotifyAPI() })
		})
	})

	leftCol := func() {
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(12)).Children(func() {
			// Sources table island (Projects .http, OpenAPI, Collections).
			groupIsland("api-sources-island", func() {
				ui.Row().Style(style.Padding(9, 16), style.Gap(10), style.Align(style.Center), style.BorderColor(pal.Line), style.BorderWidth(0, 0, 1, 0)).Children(func() {
					ui.Text(locales.ApiSourcesHeader()).Style(style.FontSize(11.5), style.FontWeight(600), style.TextColor(pal.TextFaint), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
					ui.Text(locales.ApiColEnv()).Style(style.FontSize(11.5), style.FontWeight(600), style.TextColor(pal.TextFaint), style.Width(92), style.SingleLine(true))
					ui.Text(locales.ApiColRequests()).Style(style.FontSize(11.5), style.FontWeight(600), style.TextColor(pal.TextFaint), style.Width(86), style.SingleLine(true))
					ui.Box().Style(style.Width(46))
				})
				ui.Dynamic(func() {
					a.readAPI()
					a.readSnap()
					sources := a.apiSources()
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
					if len(visible) == 0 {
						ui.Column().Style(style.Padding(24, 18), style.Gap(10), style.Align(style.Center)).Children(func() {
							ui.Text(locales.ApiEmptyCollections()).Style(style.FontSize(12.5), style.TextColor(style.Palette.TextMuted))
							ui.Row().Style(style.Gap(8)).Children(func() {
								ui.Button(locales.ApiNewRequest()).Key("api-empty-new-req").Style(style.Height(controlHeight)).OnClick(func() {
									a.openBlankAPITab()
									a.router.Push(apiWorkspacePage)
								})
								ui.PrimaryButton(locales.ApiImport()).Key("api-empty-import").Style(style.Height(controlHeight)).OnClick(func() {
									s.importDlg = apiImportDlgState{open: true, tab: 0}
									a.NotifyAPI()
								})
							})
						})
						return
					}
					for i, item := range visible {
						a.apiHubSourceRow(item, i < len(visible)-1)
					}
				})
			})

			// Recent session requests island.
			titledGroupIsland("api-recent-island", nil, locales.ApiRecentRequests(), func() {
				ui.Text(locales.ApiRecentSubtitle()).Style(style.FontSize(11), style.TextColor(pal.TextFaint))
			}, func() {
				ui.Dynamic(func() {
					a.readAPI()
					if len(s.history) == 0 {
						ui.Box().Style(style.Padding(16, 16)).Children(func() {
							ui.Text(locales.ApiRecentEmpty()).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
						})
						return
					}
					limit := min(len(s.history), 6)
					for i := range limit {
						h := s.history[i]
						a.apiHubHistoryRow(h, i < limit-1)
					}
				})
			})
		})
	}

	rightCol := func() {
		ui.Column().Style(
			style.Gap(12),
			style.Dynamic(func() style.Attr {
				if isNarrow() {
					return style.Width(style.Fill)
				}
				return style.Of(style.Width(332), style.NoShrink(true))
			}),
		).Children(func() {
			// Environments & Secrets card.
			a.apiHubEnvironmentsCard()

			// Quick start card.
			a.apiHubQuickStartCard()
		})
	}

	ui.Show(isNarrow, func() {
		ui.Column().Style(style.Gap(12), style.Width(style.Fill)).Children(func() {
			leftCol()
			rightCol()
		})
	}, func() {
		ui.Row().Style(style.Gap(14), style.Align(style.Start), style.Width(style.Fill)).Children(func() {
			leftCol()
			rightCol()
		})
	})
}

func apiFilterChip(key, label string, count func() int, showCount, active func() bool, danger bool, onClick func()) {
	restText := style.Palette.Text
	if danger {
		restText = pal.DangerText
	}
	b := ui.ButtonBase().Key(key).Label(label).OnClick(onClick).Style(
		style.Gap(6),
		style.Padding(5, 10, 5, 10),
		style.Radius(13),
		style.Align(style.Center),
		style.NoShrink(true),
		style.BorderWidth(1),
		style.Background(style.Palette.Background),
		style.BorderColor(pal.ControlBorder),
		style.Hover(style.Background(pal.Subtle), style.BorderColor(pal.ControlBorder)),
		style.When(active, style.Background(style.Palette.Text), style.BorderColor(style.Palette.Text)),
		colorFade,
	)
	b.Children(func() {
		ui.Text(label).Style(
			style.FontSize(12.5),
			style.SingleLine(true),
			style.TextColor(func() style.Color {
				if active() {
					return style.Palette.Background
				}
				return restText
			}),
		)
		ui.Show(showCount, func() {
			ui.Text(func() string { return strconv.Itoa(count()) }).
				ContentTransition(numericTransition).
				Style(
					style.FontSize(11),
					style.SingleLine(true),
					style.TextColor(func() style.Color {
						if active() {
							return style.Palette.Background.Alpha(0.65)
						}
						return pal.TextFaint
					}),
				)
		})
	})
}

func (a *App) apiHubSourceRow(item apiSourceItem, divider bool) {
	childClicked := false
	row := ui.ButtonBase().Key("api-src:"+item.id).Group().Label(item.name).Style(
		style.Direction(style.Horizontal),
		style.Width(style.Fill),
		style.Padding(10, 16),
		style.Gap(10),
		style.MinHeight(52),
		style.Align(style.Center),
		style.Hover(style.Background(pal.RowHover)),
		style.When(divider, style.BorderWidth(0, 0, 1, 0), style.BorderColor(pal.Line)),
		colorFade,
	).OnClick(func() {
		if childClicked {
			childClicked = false
			return
		}
		a.openAPISource(item)
	})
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
			tileFg = style.Palette.TextMuted
		}
		ui.Box().Style(style.Width(28), style.Height(28), style.Radius(7), style.Background(tileBg), style.BorderWidth(1), style.BorderColor(pal.Line), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true)).Children(func() {
			ui.Icon(Icon(iconName)).Style(style.Width(14), style.Height(14), style.TextColor(tileFg))
		})
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(1)).Children(func() {
			tipIfTruncated(ui.Text(item.name).Style(style.FontSize(13), style.FontWeight(600), style.TextColor(style.Palette.Text), style.SingleLine(true)), item.name)
			sub := item.subtitle
			if sub == "" && item.kind == apiSourceCollection {
				sub = locales.ApiPersonalCollection()
			}
			if sub != "" {
				tipIfTruncated(ui.Text(sub).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(style.Palette.TextMuted), style.SingleLine(true)), sub)
			}
		})

		env := apiclient.FindEnvironment(a.ensureAPIEnvironments(), item.envID)
		ebg, efg := apiEnvColors(env.Kind)
		envLabel := env.Name
		if item.kind == apiSourceOpenAPI {
			ebg, efg = pal.InfoSoft, pal.InfoText
			envLabel = "OpenAPI"
		}
		ui.Row().Style(style.Width(92), style.NoShrink(true), style.Align(style.Center)).Children(func() {
			aiTag(envLabel, ebg, efg)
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
		ui.Text(countLabel).Style(style.Font(FontMono), style.FontSize(11.5), style.TextColor(style.Palette.TextMuted), style.Width(86), style.NoShrink(true), style.SingleLine(true))

		ui.Row().Style(style.Width(46), style.NoShrink(true), style.Gap(4), style.Align(style.Center)).Children(func() {
			ui.Spacer()
			if item.kind == apiSourceCollection {
				hoverDangerIconButton("trash-2", locales.ApiDeleteColAction(), func() {
					childClicked = true
					a.apiState.deleteColDlg = apiDeleteColDlgState{
						open:  true,
						colID: item.collectionID,
						name:  item.name,
					}
					a.NotifyAPI()
				}).Key("api-src-del:" + item.collectionID)
			}
			ui.Icon(Icon("chevron-right")).Style(
				style.Width(14), style.Height(14),
				style.TextColor(pal.TextFaint),
				style.GroupHover(style.TextColor(style.Palette.Text)),
				style.NoShrink(true),
			)
		})
	})
}

func (a *App) apiHubHistoryRow(h apiclient.HistoryEntry, divider bool) {
	row := ui.ButtonBase().Key("api-hist:"+h.ID).Label(h.Method+" "+h.URL).Style(
		style.Direction(style.Horizontal),
		style.Width(style.Fill),
		style.Padding(9, 16),
		style.Gap(10),
		style.Align(style.Center),
		style.Hover(style.Background(pal.RowHover)),
		style.When(divider, style.BorderWidth(0, 0, 1, 0), style.BorderColor(pal.Line)),
		colorFade,
	).OnClick(func() {
		tab := a.openAPIRequestTab(h.Request, "history")
		tab.lastResp = h.Response
		a.NotifyAPI()
		a.router.Push(apiWorkspacePage)
	})
	row.Children(func() {
		_, mfg := apiMethodBadgeColors(h.Method)
		ui.Text(h.Method).Style(style.Font(FontMono), style.FontSize(11), style.FontWeight(700), style.TextColor(mfg), style.Width(48), style.NoShrink(true), style.SingleLine(true))
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(1)).Children(func() {
			tipIfTruncated(ui.Text(h.URL).Style(style.Font(FontMono), style.FontSize(12), style.FontWeight(500), style.TextColor(style.Palette.Text), style.SingleLine(true)), h.URL)
			if h.EnvName != "" {
				ui.Text(h.EnvName).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
			}
		})
		sbg, sfg := apiStatusColors(h.StatusCode)
		aiTag(fmt.Sprintf("%d", h.StatusCode), sbg, sfg)
		ui.Textf("%d ms", h.Duration.Milliseconds()).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint), style.Width(56), style.NoShrink(true), style.SingleLine(true))
		ui.Icon(Icon("chevron-right")).Style(style.Width(14), style.Height(14), style.TextColor(pal.TextFaint), style.NoShrink(true))
	})
}

func (a *App) apiHubEnvironmentsCard() {
	listCard(locales.ApiEnvironmentsTitle(), locales.ApiEnvSecretBadge(), func() {
		ui.Dynamic(func() {
			a.readAPI()
			envs := a.ensureAPIEnvironments()
			for _, env := range envs {
				envID := env.ID
				_, fg := apiEnvColors(env.Kind)
				ui.ButtonBase().Key("api-hub-env:"+envID).Label(env.Name).Style(
					style.Direction(style.Horizontal),
					style.Width(style.Fill),
					style.Padding(9, 14),
					style.Gap(8),
					style.Align(style.Center),
					style.BorderColor(pal.Line),
					style.BorderWidth(1, 0, 0, 0),
					style.Hover(style.Background(pal.RowHover)),
					colorFade,
				).OnClick(func() {
					a.openAPIEnvDialog(envID)
				}).Children(func() {
					ui.Box().Style(style.Width(7), style.Height(7), style.Radius(4), style.Background(fg), style.NoShrink(true))
					ui.Text(env.Name).Style(style.FontSize(12.5), style.FontWeight(500), style.TextColor(style.Palette.Text), style.Grow(1), style.MinWidth(0))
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
					ui.Text(meta).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint), style.NoShrink(true))
				})
			}
		})
		navListRow("api-hub-cfg-envs", locales.ApiConfigureEnvs(), "", "", func() {
			a.openAPIEnvDialog(a.activeAPIEnv().ID)
		})
	})
}

func (a *App) apiHubQuickStartCard() {
	s := &a.apiState
	listCard(locales.ApiQuickStartTitle(), "", func() {
		navListRow("api-qs-curl", locales.ApiPasteCurl(), "", "", func() {
			s.importDlg = apiImportDlgState{open: true, tab: 0}
			a.NotifyAPI()
		})
		navListRow("api-qs-openapi", locales.ApiImportOpenAPI(), "", "", func() {
			s.importDlg = apiImportDlgState{open: true, tab: 1}
			a.NotifyAPI()
		})
		navListRow("api-qs-postman", locales.ApiImportPostman(), "", "", func() {
			s.importDlg = apiImportDlgState{open: true, tab: 2}
			a.NotifyAPI()
		})
	})
}
