package ui

import (
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/apiclient"
	"github.com/Blinks44/hearth/internal/localproxy"
	"github.com/Blinks44/hearth/internal/store"
	"github.com/Blinks44/hearth/locales"
)

func (a *App) apiInspectorView() {
	a.apiHubView(page{
		path:     apiInspectorPage,
		title:    locales.ApiTitle,
		subtitle: locales.ApiSubtitle,
	})
}

func (a *App) apiInspectorStatusPill() {
	st := &a.apiState.inspector
	capMax := localproxy.DefaultTrafficCapacity

	paused := func() bool {
		a.readAPI()
		return st.paused
	}
	recBg := func() s.Color {
		if paused() {
			return pal.WarningSoft
		}
		return pal.SuccessSoft
	}
	recFg := func() s.Color {
		if paused() {
			return pal.WarningText
		}
		return pal.SuccessText
	}
	recLabel := func() string {
		a.readAPI()
		n := len(a.APITrafficRecords)
		if st.paused {
			return locales.ApiInspPaused(n, capMax)
		}
		return locales.ApiInspRecording(n, capMax)
	}

	ui.Box().Style(
		s.Height(controlHeight), s.Padding(0, 10), s.Radius(8),
		s.Background(recBg),
		s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
		stateCardMotion,
	).Children(func() {
		ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
			ui.Box().Style(s.Width(7), s.Height(7), s.Radius(4), s.Background(recFg), colorFade)
			ui.Text(recLabel).
				ContentTransition(numericTransition).
				Style(s.FontSize(12), s.FontWeight(600), s.TextColor(recFg), s.SingleLine(true))
		})
	})
}

func (a *App) apiInspectorHeaderActions() {
	st := &a.apiState.inspector

	pauseTip := func() string {
		a.readAPI()
		if st.paused {
			return locales.ApiStreamResume()
		}
		return locales.ApiStreamPause()
	}

	ui.ButtonBase().Key("api-insp-pause").
		Label(pauseTip).Tooltip(pauseTip).
		Style(
			s.Width(controlHeight), s.Height(controlHeight), s.Radius(8),
			s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
			s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(pal.ControlBorder),
			s.Hover(s.Background(pal.Subtle)),
			colorFade,
		).
		OnClick(func() {
			st.paused = !st.paused
			a.syncAPITrafficRecording(a.router.Path())
			a.NotifyAPI()
		}).
		Children(func() {
			ui.Icon(func() *ui.SVG {
				a.readAPI()
				if st.paused {
					return Icon("play")
				}
				return Icon("pause")
			}).ContentTransition(iconSwapTransition).Style(s.Width(14), s.Height(14), s.TextColor(s.Palette.TextMuted))
		})

	ui.Button(locales.ApiInspClear()).Key("api-insp-clear").Style(s.Height(controlHeight), s.NoShrink(true)).OnClick(func() {
		if a.ClearAPITraffic != nil {
			a.ClearAPITraffic()
		}
		st.selectedID = ""
		a.NotifyAPI()
	})
}

func (a *App) apiInspectorBody() {
	c := ui.Current()
	st := &a.apiState.inspector
	isNarrow := narrowReader()

	// Lazily initialize editable proxy port / allowlist text from persisted settings.
	if st.portText == "" {
		port := a.APIProxySettings.Port
		if port <= 0 {
			port = localproxy.DefaultForwardProxyPort
		}
		st.portText = strconv.Itoa(port)
	}
	if st.allowlistText == "" {
		if len(a.APIProxySettings.Allowlist) > 0 {
			st.allowlistText = strings.Join(a.APIProxySettings.Allowlist, ", ")
		} else {
			st.allowlistText = "*.localhost, localhost"
		}
	}

	allowlistSig := boundSignal(func() string {
		a.readAPI()
		return st.allowlistText
	}, func(v string) {
		st.allowlistText = v
		a.NotifyAPI()
	})

	curPort := func() int {
		a.readAPI()
		return parsePortOrDefault(st.portText, localproxy.DefaultForwardProxyPort)
	}

	// Opt-in local HTTP(S) forward proxy control island (clean 2-row layout).
	groupIsland("api-insp-proxy-bar", func() {
		// Row 1: switch + title + status/error + copy HTTP_PROXY action.
		ui.Row().Style(s.Padding(10, 14), s.Gap(10), s.Align(s.Center), s.Width(s.Fill)).Children(func() {
			toggleAction("api-insp-proxy-sw", func() bool {
				a.readAPI()
				return a.APIForwardProxyStatus.Running
			}, func(next bool) {
				port := curPort()
				allow := parseAllowlistCSV(st.allowlistText)
				a.APIProxySettings.Port = port
				a.APIProxySettings.Allowlist = allow
				a.savePreferences()
				if a.ToggleAPIForwardProxy != nil {
					a.ToggleAPIForwardProxy(next, port, allow)
				}
				a.NotifyAPI()
			}).
				Label(func() string { return locales.ApiForwardProxyLabel(strconv.Itoa(curPort())) }).
				Tooltip(locales.ApiForwardProxyHint())

			ui.Text(func() string { return locales.ApiForwardProxyLabel(strconv.Itoa(curPort())) }).
				Style(s.FontSize(13), s.FontWeight(600), s.TextColor(s.Palette.Text), s.SingleLine(true))

			type apiProxyBadgeKey struct {
				running bool
				addr    string
				errText string
			}
			ui.DynamicOn(func() apiProxyBadgeKey {
				a.readAPI()
				return apiProxyBadgeKey{
					running: a.APIForwardProxyStatus.Running,
					addr:    a.APIForwardProxyStatus.Addr,
					errText: a.APIForwardProxyStatus.Error,
				}
			}, func(k apiProxyBadgeKey) {
				if k.running {
					aiTag(k.addr, pal.SuccessSoft, pal.SuccessText)
				} else if k.errText != "" {
					ui.Text(k.errText).Style(s.FontSize(11.5), s.TextColor(pal.DangerText), s.SingleLine(true))
				}
			})
			ui.Spacer()

			ui.Button(func() string {
				a.readAPI()
				if st.copiedNote != "" && time.Since(st.copiedAt) < 2*time.Second {
					return st.copiedNote
				}
				return locales.ApiInspCopyProxyEnv()
			}).Key("api-insp-copy-env").Style(s.Height(controlHeight), s.NoShrink(true)).OnClick(func() {
				port := curPort()
				snippet := ""
				if a.APIForwardProxyEnvSnippet != nil {
					snippet = a.APIForwardProxyEnvSnippet()
				} else {
					snippet = fmt.Sprintf("HTTP_PROXY=http://127.0.0.1:%d HTTPS_PROXY=http://127.0.0.1:%d", port, port)
				}
				c.WriteClipboard(snippet)
				c.Toast(locales.PrepareCopied())
				st.copiedNote = locales.PrepareCopied()
				st.copiedAt = time.Now()
				a.NotifyAPI()
			})
		})

		// Row 2: TLS decryption allowlist hosts input at standard controlHeight.
		ui.Row().Style(s.Padding(9, 14), s.Gap(10), s.Align(s.Center), s.Width(s.Fill), s.BorderColor(pal.Line), s.BorderWidth(1, 0, 0, 0)).Children(func() {
			ui.Text(locales.ApiInspAllowlistLabel()).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
			ui.TextInput(allowlistSig).
				Placeholder("*.localhost, api.stripe.com").
				Key("api-insp-allowlist").
				Style(s.Font(FontMono), s.Height(controlHeight), s.Grow(1), s.MinWidth(140))
		})
	})

	recordCounts := func() (total, cntLocal, cntTun, cntProxy, cntErr int) {
		a.readAPI()
		total = len(a.APITrafficRecords)
		for _, r := range a.APITrafficRecords {
			switch r.Source {
			case localproxy.TrafficSourceLocalProxy:
				cntLocal++
			case localproxy.TrafficSourceTunnel:
				cntTun++
			case localproxy.TrafficSourceForward:
				cntProxy++
			}
			if r.StatusCode >= 400 || r.Error != "" {
				cntErr++
			}
		}
		return
	}

	// Filter pills above traffic split.
	ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Wrap(true)).Children(func() {
		apiFilterChip("api-insp-flt-0", locales.ApiFilterAll(),
			func() int { n, _, _, _, _ := recordCounts(); return n },
			func() bool { return true },
			func() bool { a.readAPI(); return st.filterTab == 0 },
			false, func() { st.filterTab = 0; a.NotifyAPI() })
		apiFilterChip("api-insp-flt-1", locales.ApiInspFilterLocal(),
			func() int { _, n, _, _, _ := recordCounts(); return n },
			func() bool { return true },
			func() bool { a.readAPI(); return st.filterTab == 1 },
			false, func() { st.filterTab = 1; a.NotifyAPI() })
		apiFilterChip("api-insp-flt-2", locales.ApiInspFilterTunnels(),
			func() int { _, _, n, _, _ := recordCounts(); return n },
			func() bool { return true },
			func() bool { a.readAPI(); return st.filterTab == 2 },
			false, func() { st.filterTab = 2; a.NotifyAPI() })
		apiFilterChip("api-insp-flt-3", locales.ApiInspFilterProxy(),
			func() int { _, _, _, n, _ := recordCounts(); return n },
			func() bool { return true },
			func() bool { a.readAPI(); return st.filterTab == 3 },
			false, func() { st.filterTab = 3; a.NotifyAPI() })
		apiFilterChip("api-insp-flt-4", locales.ApiInspFilterErrors(),
			func() int { _, _, _, _, n := recordCounts(); return n },
			func() bool { return true },
			func() bool { a.readAPI(); return st.filterTab == 4 },
			true, func() { st.filterTab = 4; a.NotifyAPI() })
	})

	type apiInspectorVisible struct {
		records    []localproxy.TrafficRecord
		byID       map[string]localproxy.TrafficRecord
		selectedID string
		lastID     string
	}
	visMemo := ui.NewMemo(func() *apiInspectorVisible {
		a.readAPI()
		q := strings.ToLower(strings.TrimSpace(st.search))
		var visible []localproxy.TrafficRecord
		byID := make(map[string]localproxy.TrafficRecord, len(a.APITrafficRecords))
		for _, r := range a.APITrafficRecords {
			switch st.filterTab {
			case 1:
				if r.Source != localproxy.TrafficSourceLocalProxy {
					continue
				}
			case 2:
				if r.Source != localproxy.TrafficSourceTunnel {
					continue
				}
			case 3:
				if r.Source != localproxy.TrafficSourceForward {
					continue
				}
			case 4:
				if r.StatusCode < 400 && r.Error == "" {
					continue
				}
			}
			if q != "" && !strings.Contains(strings.ToLower(r.Method+" "+r.Host+" "+r.Path+" "+r.Query), q) {
				continue
			}
			visible = append(visible, r)
			byID[r.ID] = r
		}
		selID := ""
		if _, ok := byID[st.selectedID]; ok {
			selID = st.selectedID
		} else if len(visible) > 0 {
			selID = visible[0].ID
		}
		lastID := ""
		if len(visible) > 0 {
			lastID = visible[len(visible)-1].ID
		}
		return &apiInspectorVisible{
			records:    visible,
			byID:       byID,
			selectedID: selID,
			lastID:     lastID,
		}
	})

	listPane := func() {
		groupIsland("api-insp-list", func() {
			ui.Row().Style(s.Padding(9, 16), s.Gap(8), s.Align(s.Center), s.BorderColor(pal.Line), s.BorderWidth(0, 0, 1, 0)).Children(func() {
				ui.Text("Method").Style(s.FontSize(11.5), s.FontWeight(600), s.TextColor(pal.TextFaint), s.Width(48))
				ui.Text("Status").Style(s.FontSize(11.5), s.FontWeight(600), s.TextColor(pal.TextFaint), s.Width(46))
				ui.Text("URL").Style(s.FontSize(11.5), s.FontWeight(600), s.TextColor(pal.TextFaint), s.Grow(1), s.MinWidth(0))
				ui.Text("Time").Style(s.FontSize(11.5), s.FontWeight(600), s.TextColor(pal.TextFaint), s.Width(50))
			})
			ui.ScrollView().Key("api-insp-list-scroll").Style(s.MaxHeight(520), s.Width(s.Fill)).Children(func() {
				ui.Column().Style(s.Width(s.Fill)).Children(func() {
					ui.Show(func() bool { return len(visMemo.Get().records) > 0 }, func() {
						ui.For(func() []localproxy.TrafficRecord { return visMemo.Get().records },
							func(r localproxy.TrafficRecord) string { return r.ID },
							func(rec localproxy.TrafficRecord) {
								id := rec.ID
								a.apiInspectorRow(rec,
									func() bool { return visMemo.Get().selectedID == id },
									func() bool { return visMemo.Get().lastID != id },
								)
							})
					}, func() {
						ui.Box().Style(s.Padding(24, 18)).Children(func() {
							ui.Text(locales.ApiInspEmpty()).Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted))
						})
					})
				})
			})
		})
	}

	detailPane := func() {
		ui.DynamicOn(func() string {
			return visMemo.Get().selectedID
		}, func(selID string) {
			if selID == "" {
				groupIsland("api-insp-detail-empty", func() {
					ui.Box().Style(s.Padding(24, 18)).Children(func() {
						ui.Text(locales.ApiInspEmptyDetail()).Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted))
					})
				})
				return
			}
			selected, ok := visMemo.Peek().byID[selID]
			if !ok {
				return
			}
			ui.Box().Style(s.Width(s.Fill), drawerEnter).Children(func() {
				groupIsland("api-insp-detail:"+selID, func() {
					a.apiInspectorDetail(selected)
				})
			})
		})
	}

	ui.Show(isNarrow, func() {
		ui.Column().Style(s.Gap(12), s.Width(s.Fill)).Children(func() {
			listPane()
			detailPane()
		})
	}, func() {
		ui.Row().Style(s.Gap(12), s.Align(s.Start), s.Width(s.Fill)).Children(func() {
			ui.Box().Style(s.Grow(1), s.MinWidth(0)).Children(listPane)
			ui.Box().Style(s.Grow(1), s.MinWidth(0)).Children(detailPane)
		})
	})
}

func (a *App) apiInspectorRow(rec localproxy.TrafficRecord, selected, divider func() bool) {
	st := &a.apiState.inspector

	notSelected := func() bool { return !selected() }
	showDivider := func() bool { return divider() && !selected() }

	row := ui.ButtonBase().Key("api-insp-row:"+rec.ID).Label(rec.Method+" "+rec.Path).Style(
		s.Direction(s.Horizontal),
		s.Width(s.Fill),
		s.Padding(8, 14),
		s.Gap(8),
		s.Align(s.Center),
		s.When(selected, s.Background(pal.AccentSoft)),
		s.When(notSelected, s.Hover(s.Background(pal.RowHover))),
		s.When(showDivider, s.BorderWidth(0, 0, 1, 0), s.BorderColor(pal.Line)),
		colorFade,
	).OnClick(func() {
		st.selectedID = rec.ID
		a.NotifyAPI()
	})
	row.Children(func() {
		_, mfg := apiMethodBadgeColors(rec.Method)
		ui.Text(rec.Method).Style(s.Font(FontMono), s.FontSize(11), s.FontWeight(700), s.TextColor(mfg), s.Width(48), s.NoShrink(true))
		sbg, sfg := apiStatusColors(rec.StatusCode)
		ui.Box().Style(s.Width(46), s.NoShrink(true)).Children(func() {
			ui.Box().Style(s.Padding(2, 6), s.Radius(5), s.Background(sbg)).Children(func() {
				ui.Textf("%d", rec.StatusCode).Style(s.Font(FontMono), s.FontSize(10.5), s.FontWeight(700), s.TextColor(sfg))
			})
		})
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
			pathText := rec.Path
			if rec.Query != "" {
				pathText += "?" + rec.Query
			}
			tipIfTruncated(ui.Text(pathText).Style(s.Font(FontMono), s.FontSize(12), s.FontWeight(500), s.TextColor(s.Palette.Text), s.SingleLine(true)), pathText)
			sub := fmt.Sprintf("%s · %s · %s", rec.Host, rec.Source, rec.Timestamp.Format("15:04:05"))
			tipIfTruncated(ui.Text(sub).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true)), sub)
		})
		ui.Textf("%d ms", rec.DurationMs).Style(s.Font(FontMono), s.FontSize(11), s.TextColor(pal.TextFaint), s.Width(50), s.NoShrink(true))
	})
}

func (a *App) apiInspectorDetail(rec localproxy.TrafficRecord) {
	c := ui.Current()
	st := &a.apiState.inspector

	dtabSig := boundSignal(func() int {
		a.readAPI()
		return st.detailTab
	}, func(v int) {
		st.detailTab = v
		a.NotifyAPI()
	})

	ui.Column().Style(s.Width(s.Fill)).Children(func() {
		// Top summary + 1-click Replay & Open in API Client.
		ui.Column().Style(s.Padding(12, 16), s.Gap(8), s.BorderColor(pal.Line), s.BorderWidth(0, 0, 1, 0)).Children(func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Width(s.Fill)).Children(func() {
				mbg, mfg := apiMethodBadgeColors(rec.Method)
				ui.Box().Style(s.Padding(2, 7), s.Radius(5), s.Background(mbg), s.NoShrink(true)).Children(func() {
					ui.Text(rec.Method).Style(s.Font(FontMono), s.FontSize(11), s.FontWeight(700), s.TextColor(mfg))
				})
				tipIfTruncated(ui.Text(rec.Path).Style(s.Font(FontMono), s.FontSize(13), s.FontWeight(600), s.TextColor(s.Palette.Text), s.Grow(1), s.MinWidth(0), s.SingleLine(true)), rec.URL())
				sbg, sfg := apiStatusColors(rec.StatusCode)
				ui.Box().Style(s.Padding(2, 7), s.Radius(5), s.Background(sbg), s.NoShrink(true)).Children(func() {
					ui.Textf("%d", rec.StatusCode).Style(s.Font(FontMono), s.FontSize(11), s.FontWeight(700), s.TextColor(sfg))
				})
			})
			meta := fmt.Sprintf("%s · %s · %d ms", rec.Source, rec.Host, rec.DurationMs)
			if rec.TargetAddr != "" {
				meta += " -> " + rec.TargetAddr
			}
			ui.Text(meta).Style(s.Font(FontMono), s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))

			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.PrimaryButton(locales.ApiInspReplay()).Key("api-insp-replay:" + rec.ID).Style(s.Height(controlHeight)).OnClick(func() {
					if a.ReplayAPITraffic != nil {
						a.ReplayAPITraffic(rec)
					}
				})
				ui.Button(locales.ApiInspOpenInClient()).Key("api-insp-open:" + rec.ID).Style(s.Height(controlHeight)).OnClick(func() {
					a.openTrafficRecordInAPI(rec)
				})
				ui.Button("curl").Key("api-insp-curl:" + rec.ID).Style(s.Height(controlHeight)).Tooltip(locales.ApiCopyCurl()).OnClick(func() {
					headers := make([]store.APIKeyValue, 0, len(rec.RequestHeaders))
					for k, vals := range rec.RequestHeaders {
						headers = append(headers, store.APIKeyValue{Key: k, Value: strings.Join(vals, ", "), Enabled: true})
					}
					cmd := apiclient.ToCurl(apiclient.Request{
						Method:  rec.Method,
						URL:     rec.URL(),
						Headers: headers,
						Body:    string(rec.RequestBody),
					}, nil, nil, false)
					c.WriteClipboard(cmd)
					c.Toast(locales.ApiCopiedCurl())
				})
			})
		})

		// Request / Response sliding tabs + Reveal secrets toggle.
		ui.Row().Style(s.Padding(8, 16), s.Gap(8), s.Align(s.Center), s.BorderColor(pal.Line), s.BorderWidth(0, 0, 1, 0)).Children(func() {
			statusCount := ""
			if rec.StatusCode > 0 {
				statusCount = strconv.Itoa(rec.StatusCode)
			}
			segments("api-insp-dtab", dtabSig, []segment{
				{locales.ApiInspTabRequest(), ""},
				{locales.ApiInspTabResponse(), statusCount},
			})
			ui.Spacer()
			ui.Button(func() string {
				a.readAPI()
				if st.revealSecrets {
					return locales.ApiInspHideSecrets()
				}
				return locales.ApiInspRevealSecrets()
			}).Key("api-insp-reveal").Style(s.Height(24)).OnClick(func() {
				st.revealSecrets = !st.revealSecrets
				a.NotifyAPI()
			})
		})

		// Headers + body.
		ui.ScrollView().Key("api-insp-detail-scroll").Style(s.MaxHeight(390), s.Width(s.Fill), s.Padding(10, 16)).Children(func() {
			ui.Column().Style(s.Gap(10), s.Width(s.Fill)).Children(func() {
				type apiDetailBodyKey struct {
					tab    int
					reveal bool
				}
				ui.DynamicOn(func() apiDetailBodyKey {
					a.readAPI()
					return apiDetailBodyKey{tab: st.detailTab, reveal: st.revealSecrets}
				}, func(k apiDetailBodyKey) {
					display := rec
					if !k.reveal {
						display = rec.Redacted()
					}
					var hdrs http.Header
					var body []byte
					if k.tab == 0 {
						hdrs = display.RequestHeaders
						body = display.RequestBody
					} else {
						hdrs = display.ResponseHeaders
						body = display.ResponseBody
					}

					if len(hdrs) > 0 {
						ui.Text(strings.ToUpper(locales.ApiTabHeaders())).Style(s.FontSize(10), s.FontWeight(600), s.TextColor(pal.TextFaint))
						keys := make([]string, 0, len(hdrs))
						for hk := range hdrs {
							keys = append(keys, hk)
						}
						slices.Sort(keys)
						for _, hk := range keys {
							v := strings.Join(hdrs.Values(hk), ", ")
							vc := s.Palette.Text
							if localproxy.IsSensitiveHeader(hk) && !k.reveal {
								vc = pal.AccentInk
							}
							ui.Row().Style(s.Gap(10), s.Width(s.Fill)).Children(func() {
								ui.Text(hk).Style(s.Font(FontMono), s.FontSize(11), s.FontWeight(600), s.TextColor(s.Palette.TextMuted), s.Width(145), s.NoShrink(true))
								ui.Text(v).Style(s.Font(FontMono), s.FontSize(11), s.TextColor(vc), s.Grow(1), s.MinWidth(0))
							})
						}
					}
					if len(body) > 0 {
						ui.Box().Style(s.Height(1), s.Width(s.Fill), s.Background(pal.Line))
						ui.Text(strings.ToUpper(locales.ApiTabBody())).Style(s.FontSize(10), s.FontWeight(600), s.TextColor(pal.TextFaint))
						text, _ := apiclient.PrettyJSON(body)
						ui.Box().Style(s.Padding(10, 12), s.Radius(8), s.Background(pal.Subtle), s.Width(s.Fill)).Children(func() {
							ui.Text(text).Style(s.Font(FontMono), s.FontSize(11.5), s.TextColor(s.Palette.Text))
						})
					}
				})
			})
		})

		ui.Row().Style(s.Padding(8, 16), s.BorderColor(pal.Line), s.BorderWidth(1, 0, 0, 0)).Children(func() {
			ui.Text(locales.ApiInspFooterNote()).Style(s.FontSize(10.5), s.TextColor(pal.TextFaint))
		})
	})
}

func parsePortOrDefault(raw string, def int) int {
	if v, err := strconv.Atoi(strings.TrimSpace(raw)); err == nil && v > 0 && v <= 65535 {
		return v
	}
	return def
}

func parseAllowlistCSV(raw string) []string {
	var out []string
	for part := range strings.SplitSeq(raw, ",") {
		p := strings.TrimSpace(part)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}
