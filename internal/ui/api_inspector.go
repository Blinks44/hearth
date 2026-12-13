package ui

import (
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/apiclient"
	"github.com/Blinks44/hearth/internal/localproxy"
	"github.com/Blinks44/hearth/internal/store"
	"github.com/Blinks44/hearth/locales"
)

func (a *App) apiInspectorView(c *ui.Context) {
	a.apiHubView(c, page{
		path:     apiInspectorPage,
		title:    locales.ApiTitle,
		subtitle: locales.ApiSubtitle,
	})
}

func (a *App) apiInspectorStatusPill(c *ui.Context) {
	pal := Colors(c.Theme())
	st := &a.apiState.inspector
	records := a.APITrafficRecords
	capMax := localproxy.DefaultTrafficCapacity

	recBg, recFg := pal.SuccessSoft, pal.SuccessText
	recLabel := locales.ApiInspRecording(len(records), capMax)
	if st.paused {
		recBg, recFg = pal.WarningSoft, pal.WarningText
		recLabel = locales.ApiInspPaused(len(records), capMax)
	}
	ui.Box(c).Height(controlHeight).Padding(0, 10).Radius(8).Background(recBg).Center().Shrink(0).Children(func() {
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Box(c).Size(7, 7).Radius(4).Background(recFg)
			ui.Text(c, recLabel).FontSize(12).FontWeight(600).TextColor(recFg).SingleLine()
		})
	})
}

func (a *App) apiInspectorHeaderActions(c *ui.Context) {
	t := c.Theme()
	pal := Colors(t)
	st := &a.apiState.inspector

	pauseIcon := "pause"
	pauseTip := locales.ApiStreamPause()
	if st.paused {
		pauseIcon = "play"
		pauseTip = locales.ApiStreamResume()
	}
	pauseBtn := ui.ButtonBase(c.Key("api-insp-pause")).Size(controlHeight, controlHeight).Radius(8).Center().Shrink(0).
		Background(t.Background).BorderWidth(1).BorderColor(pal.ControlBorder).
		Label(pauseTip).Tooltip(pauseTip).Transition(colorFade).OnClick(func() {
		st.paused = !st.paused
		a.syncAPITrafficRecording(a.router.Path())
	})
	if pauseBtn.Hovered() {
		pauseBtn.Background(pal.Subtle)
	}
	pauseBtn.Children(func() {
		ui.Icon(c, Icon(pauseIcon)).Size(14, 14).TextColor(t.TextMuted)
	})

	ui.Button(c.Key("api-insp-clear"), locales.ApiInspClear()).Height(controlHeight).Shrink(0).OnClick(func() {
		if a.ClearAPITraffic != nil {
			a.ClearAPITraffic()
		}
		st.selectedID = ""
	})
}

func (a *App) apiInspectorBody(c *ui.Context) {
	t := c.Theme()
	pal := Colors(t)
	st := &a.apiState.inspector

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

	records := a.APITrafficRecords

	// Opt-in local HTTP(S) forward proxy control island (clean 2-row layout).
	proxyOn := a.APIForwardProxyStatus.Running
	port := parsePortOrDefault(st.portText, localproxy.DefaultForwardProxyPort)
	portStr := strconv.Itoa(port)
	groupIsland(c, "api-insp-proxy-bar", func() {
		// Row 1: switch + title + status/error + copy HTTP_PROXY action.
		ui.Row(c).Padding(10, 14).Gap(10).AlignItems(ui.Center).FillWidth().Children(func() {
			toggle(c, "api-insp-proxy-sw", &proxyOn).
				Label(locales.ApiForwardProxyLabel(portStr)).
				Tooltip(locales.ApiForwardProxyHint()).
				OnChange(func() {
					allow := parseAllowlistCSV(st.allowlistText)
					a.APIProxySettings.Port = port
					a.APIProxySettings.Allowlist = allow
					a.savePreferences()
					if a.ToggleAPIForwardProxy != nil {
						a.ToggleAPIForwardProxy(proxyOn, port, allow)
					}
				})

			ui.Text(c, locales.ApiForwardProxyLabel(portStr)).FontSize(13).FontWeight(600).TextColor(t.Text).SingleLine()
			if a.APIForwardProxyStatus.Running {
				aiTag(c, a.APIForwardProxyStatus.Addr, pal.SuccessSoft, pal.SuccessText)
			} else if a.APIForwardProxyStatus.Error != "" {
				ui.Text(c, a.APIForwardProxyStatus.Error).FontSize(11.5).TextColor(pal.DangerText).SingleLine()
			}
			ui.Spacer(c)

			copyLabel := locales.ApiInspCopyProxyEnv()
			if st.copiedNote != "" && time.Since(st.copiedAt) < 2*time.Second {
				copyLabel = st.copiedNote
			}
			ui.Button(c.Key("api-insp-copy-env"), copyLabel).Height(controlHeight).Shrink(0).OnClick(func() {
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
			})
		})

		// Row 2: TLS decryption allowlist hosts input at standard controlHeight.
		ui.Row(c).Padding(9, 14).Gap(10).AlignItems(ui.Center).FillWidth().
			BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).Children(func() {
			ui.Text(c, locales.ApiInspAllowlistLabel()).FontSize(12).TextColor(t.TextMuted).Shrink(0)
			ui.TextInput(c.Key("api-insp-allowlist"), &st.allowlistText).
				Placeholder("*.localhost, api.stripe.com").Font(FontMono).Height(controlHeight).Grow(1).MinWidth(140)
		})
	})

	// Filter pills above traffic split.
	cntLocal, cntTun, cntProxy, cntErr := 0, 0, 0, 0
	for _, r := range records {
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

	ui.Row(c).Gap(6).AlignItems(ui.Center).Wrap().Children(func() {
		apiFilterChip(c, "api-insp-flt-0", locales.ApiFilterAll(), len(records), true, st.filterTab == 0, false, func() { st.filterTab = 0 })
		apiFilterChip(c, "api-insp-flt-1", locales.ApiInspFilterLocal(), cntLocal, true, st.filterTab == 1, false, func() { st.filterTab = 1 })
		apiFilterChip(c, "api-insp-flt-2", locales.ApiInspFilterTunnels(), cntTun, true, st.filterTab == 2, false, func() { st.filterTab = 2 })
		apiFilterChip(c, "api-insp-flt-3", locales.ApiInspFilterProxy(), cntProxy, true, st.filterTab == 3, false, func() { st.filterTab = 3 })
		apiFilterChip(c, "api-insp-flt-4", locales.ApiInspFilterErrors(), cntErr, true, st.filterTab == 4, true, func() { st.filterTab = 4 })
	})

	// Filter visible records.
	q := strings.ToLower(strings.TrimSpace(st.search))
	var visible []localproxy.TrafficRecord
	for _, r := range records {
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
	}

	// Select first visible record if none selected.
	var selected *localproxy.TrafficRecord
	for i := range visible {
		if visible[i].ID == st.selectedID {
			selected = &visible[i]
			break
		}
	}
	if selected == nil && len(visible) > 0 {
		st.selectedID = visible[0].ID
		selected = &visible[0]
	}

	isNarrow := narrow(c)

	listPane := func() {
		groupIsland(c, "api-insp-list", func() {
			ui.Row(c).Padding(9, 14).Gap(8).AlignItems(ui.Center).
				BorderWidth(0, 0, 1, 0).BorderColor(pal.Line).Children(func() {
				ui.Text(c, "METHOD").FontSize(10).FontWeight(600).TextColor(pal.TextFaint).Width(48)
				ui.Text(c, "STATUS").FontSize(10).FontWeight(600).TextColor(pal.TextFaint).Width(46)
				ui.Text(c, "URL").FontSize(10).FontWeight(600).TextColor(pal.TextFaint).Grow(1).MinWidth(0)
				ui.Text(c, "TIME").FontSize(10).FontWeight(600).TextColor(pal.TextFaint).Width(50)
			})
			if len(visible) == 0 {
				ui.Box(c).Padding(24, 18).Children(func() {
					ui.Text(c, locales.ApiInspEmpty()).FontSize(12.5).TextColor(t.TextMuted).Wrap()
				})
				return
			}
			ui.Scroll(c.Key("api-insp-list-scroll")).MaxHeight(520).FillWidth().Children(func() {
				ui.Column(c).FillWidth().Children(func() {
					for i, rec := range visible {
						a.apiInspectorRow(c, rec, selected != nil && rec.ID == selected.ID, i < len(visible)-1)
					}
				})
			})
		})
	}

	detailPane := func() {
		groupIsland(c, "api-insp-detail", func() {
			if selected == nil {
				ui.Box(c).Padding(24, 18).Children(func() {
					ui.Text(c, locales.ApiInspEmptyDetail()).FontSize(12.5).TextColor(t.TextMuted).Wrap()
				})
				return
			}
			a.apiInspectorDetail(c, *selected)
		})
	}

	if isNarrow {
		ui.Column(c).Gap(12).FillWidth().Children(func() {
			listPane()
			detailPane()
		})
	} else {
		ui.Row(c).Gap(12).AlignItems(ui.Start).FillWidth().Children(func() {
			ui.Box(c).Grow(1).MinWidth(0).Children(listPane)
			ui.Box(c).Grow(1).MinWidth(0).Children(detailPane)
		})
	}
}

func (a *App) apiInspectorRow(c *ui.Context, rec localproxy.TrafficRecord, selected, divider bool) {
	t := c.Theme()
	pal := Colors(t)
	st := &a.apiState.inspector

	row := ui.ButtonBase(c.Key("api-insp-row:"+rec.ID)).Row().FillWidth().Padding(8, 14).Gap(8).AlignItems(ui.Center).
		Label(rec.Method + " " + rec.Path).Transition(colorFade).OnClick(func() {
		st.selectedID = rec.ID
	})
	switch {
	case selected:
		row.Background(pal.AccentSoft)
	case row.Hovered():
		row.Background(pal.RowHover)
	}
	if divider && !selected {
		row.BorderWidth(0, 0, 1, 0).BorderColor(pal.Line)
	}
	row.Children(func() {
		_, mfg := apiMethodBadgeColors(t, rec.Method)
		ui.Text(c, rec.Method).Font(FontMono).FontSize(11).FontWeight(700).TextColor(mfg).Width(48).Shrink(0)
		sbg, sfg := apiStatusColors(t, rec.StatusCode)
		ui.Box(c).Width(46).Shrink(0).Children(func() {
			ui.Box(c).Padding(2, 6).Radius(5).Background(sbg).Children(func() {
				ui.Text(c, fmt.Sprintf("%d", rec.StatusCode)).Font(FontMono).FontSize(10.5).FontWeight(700).TextColor(sfg)
			})
		})
		ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
			pathText := rec.Path
			if rec.Query != "" {
				pathText += "?" + rec.Query
			}
			tipIfTruncated(ui.Text(c, pathText).Font(FontMono).FontSize(12).FontWeight(500).TextColor(t.Text).SingleLine(), pathText)
			sub := fmt.Sprintf("%s · %s · %s", rec.Host, rec.Source, rec.Timestamp.Format("15:04:05"))
			tipIfTruncated(ui.Text(c, sub).FontSize(11).TextColor(t.TextMuted).SingleLine(), sub)
		})
		ui.Text(c, fmt.Sprintf("%d ms", rec.DurationMs)).Font(FontMono).FontSize(11).TextColor(pal.TextFaint).Width(50).Shrink(0)
	})
}

func (a *App) apiInspectorDetail(c *ui.Context, rec localproxy.TrafficRecord) {
	t := c.Theme()
	pal := Colors(t)
	st := &a.apiState.inspector

	display := rec
	if !st.revealSecrets {
		display = rec.Redacted()
	}

	ui.Column(c).FillWidth().Children(func() {
		// Top summary + 1-click Replay & Open in API Client.
		ui.Column(c).Padding(12, 16).Gap(8).BorderWidth(0, 0, 1, 0).BorderColor(pal.Line).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).FillWidth().Children(func() {
				mbg, mfg := apiMethodBadgeColors(t, rec.Method)
				ui.Box(c).Padding(2, 7).Radius(5).Background(mbg).Shrink(0).Children(func() {
					ui.Text(c, rec.Method).Font(FontMono).FontSize(11).FontWeight(700).TextColor(mfg)
				})
				tipIfTruncated(ui.Text(c, rec.Path).Font(FontMono).FontSize(13).FontWeight(600).TextColor(t.Text).Grow(1).MinWidth(0).SingleLine(), rec.URL())
				sbg, sfg := apiStatusColors(t, rec.StatusCode)
				ui.Box(c).Padding(2, 7).Radius(5).Background(sbg).Shrink(0).Children(func() {
					ui.Text(c, fmt.Sprintf("%d", rec.StatusCode)).Font(FontMono).FontSize(11).FontWeight(700).TextColor(sfg)
				})
			})
			meta := fmt.Sprintf("%s · %s · %d ms", rec.Source, rec.Host, rec.DurationMs)
			if rec.TargetAddr != "" {
				meta += " -> " + rec.TargetAddr
			}
			ui.Text(c, meta).Font(FontMono).FontSize(11).TextColor(t.TextMuted).SingleLine()

			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.PrimaryButton(c.Key("api-insp-replay:"+rec.ID), locales.ApiInspReplay()).Height(controlHeight).OnClick(func() {
					if a.ReplayAPITraffic != nil {
						a.ReplayAPITraffic(rec)
					}
				})
				ui.Button(c.Key("api-insp-open:"+rec.ID), locales.ApiInspOpenInClient()).Height(controlHeight).OnClick(func() {
					a.openTrafficRecordInAPI(rec)
				})
				ui.Button(c.Key("api-insp-curl:"+rec.ID), "curl").Height(controlHeight).Tooltip(locales.ApiCopyCurl()).OnClick(func() {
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
		ui.Row(c).Padding(8, 16).Gap(8).AlignItems(ui.Center).BorderWidth(0, 0, 1, 0).BorderColor(pal.Line).Children(func() {
			statusCount := ""
			if rec.StatusCode > 0 {
				statusCount = strconv.Itoa(rec.StatusCode)
			}
			segments(c, "api-insp-dtab", &st.detailTab, []segment{
				{locales.ApiInspTabRequest(), ""},
				{locales.ApiInspTabResponse(), statusCount},
			})
			ui.Spacer(c)
			revLabel := locales.ApiInspRevealSecrets()
			if st.revealSecrets {
				revLabel = locales.ApiInspHideSecrets()
			}
			ui.Button(c.Key("api-insp-reveal"), revLabel).Height(24).OnClick(func() {
				st.revealSecrets = !st.revealSecrets
			})
		})

		// Headers + body.
		var hdrs http.Header
		var body []byte
		if st.detailTab == 0 {
			hdrs = display.RequestHeaders
			body = display.RequestBody
		} else {
			hdrs = display.ResponseHeaders
			body = display.ResponseBody
		}

		ui.Scroll(c.Key("api-insp-detail-scroll")).MaxHeight(390).FillWidth().Padding(10, 16).Children(func() {
			ui.Column(c).Gap(10).FillWidth().Children(func() {
				if len(hdrs) > 0 {
					ui.Text(c, strings.ToUpper(locales.ApiTabHeaders())).FontSize(10).FontWeight(600).TextColor(pal.TextFaint)
					keys := make([]string, 0, len(hdrs))
					for k := range hdrs {
						keys = append(keys, k)
					}
					slices.Sort(keys)
					for _, k := range keys {
						v := strings.Join(hdrs.Values(k), ", ")
						vc := t.Text
						if localproxy.IsSensitiveHeader(k) && !st.revealSecrets {
							vc = pal.AccentInk
						}
						ui.Row(c).Gap(10).FillWidth().Children(func() {
							ui.Text(c, k).Font(FontMono).FontSize(11).FontWeight(600).TextColor(t.TextMuted).Width(145).Shrink(0)
							ui.Text(c, v).Font(FontMono).FontSize(11).TextColor(vc).Grow(1).MinWidth(0).Wrap()
						})
					}
				}
				if len(body) > 0 {
					ui.Box(c).Height(1).FillWidth().Background(pal.Line)
					ui.Text(c, strings.ToUpper(locales.ApiTabBody())).FontSize(10).FontWeight(600).TextColor(pal.TextFaint)
					text, _ := apiclient.PrettyJSON(body)
					ui.Box(c).Padding(10, 12).Radius(8).Background(pal.Subtle).FillWidth().Children(func() {
						ui.Text(c, text).Font(FontMono).FontSize(11.5).TextColor(t.Text).Wrap()
					})
				}
			})
		})

		ui.Row(c).Padding(8, 16).BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).Children(func() {
			ui.Text(c, locales.ApiInspFooterNote()).FontSize(10.5).TextColor(pal.TextFaint).Wrap()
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
