package ui

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/chart"

	"github.com/Blinks44/hearth/internal/sshhost"
	"github.com/Blinks44/hearth/internal/store"
	"github.com/Blinks44/hearth/locales"
)

func (a *App) serverLiveView() {
	st := &a.servers
	isNarrow := narrowReader()

	tabSig := boundSignal(func() int {
		a.readServers()
		return st.liveTab
	}, func(next int) {
		st.liveTab = next
		a.NotifyServers()
	})

	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
		// Top red stripe when viewing a Prod server.
		ui.Show(func() bool {
			a.readServers()
			return st.activeProfile.IsProd()
		}, func() {
			ui.Box().Key("srv-prod-stripe").Style(style.Height(3), style.NoShrink(true), style.Background(style.Palette.Danger))
		})

		// Page header with breadcrumbs and right-aligned status + actions.
		a.serverLiveHeader(isNarrow)

		// Main scrollable body (above drawers).
		a.canvasScroll("server-live-scroll", func() {
			ui.Column().Style(style.Gap(16), style.Padding(12, 28, 24, 28)).Children(func() {
				// Tab bar (Overview | Services & Ports | Files & Configs | Command log)
				ui.Row().Style(style.Gap(12), style.Align(style.Center), style.Wrap(true)).Children(func() {
					ui.Dynamic(func() {
						a.readServers()
						segments("srv-live-tabs", tabSig, []segment{
							{locales.ServersTabOverview(), ""},
							{locales.ServersTabServices(), positiveCount(len(st.services.Units))},
							{locales.ServersTabFiles(), ""},
							{locales.ServersTabLog(), positiveCount(len(st.cmdLog))},
						})
					})
				})

				ui.Dynamic(func() {
					a.readServers()
					if st.copyNotice != "" {
						infoBanner(st.copyNotice, nil)
					}
					if st.activeProfile.IsProd() && st.prodUnlocked {
						warningRow(locales.ServersProdUnlockedNote())
					}
					if st.bridgeErr != "" {
						warningRow(st.bridgeErr)
					}
					if st.connecting {
						groupIsland("srv-connecting", func() {
							ui.Row().Style(style.Padding(20, 20), style.Gap(10), style.Align(style.Center)).Children(func() {
								ui.Icon(Icon("refresh-cw")).Style(style.Width(16), style.Height(16), style.TextColor(Accent))
								ui.Text(locales.ServersConnecting(st.activeProfile.DisplayName())).Style(style.FontSize(13), style.FontWeight(500))
							})
						})
						return
					}
					if st.mismatchErr != nil {
						groupIsland("srv-mismatch", func() {
							ui.Column().Style(style.Padding(20, 20), style.Gap(8)).Children(func() {
								ui.Text(locales.ServersMismatchTitle()).Style(style.FontSize(14), style.FontWeight(600), style.TextColor(pal.DangerText))
								ui.Text(locales.ServersMismatchBody(st.mismatchErr.Hostname)).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
								ui.Text(st.mismatchErr.KeyType+"  "+st.mismatchErr.Fingerprint).Style(style.Font(FontMono), style.FontSize(12))
							})
						})
						return
					}
					if st.connectErr != "" && !st.connected {
						groupIsland("srv-conn-err", func() {
							ui.Column().Style(style.Padding(20, 20), style.Gap(10)).Children(func() {
								warningRow(st.connectErr)
								ui.Row().Style(style.Gap(8)).Children(func() {
									ui.PrimaryButton(locales.ServersReconnect()).Key("srv-retry-btn").Style(style.Height(controlHeight)).OnClick(func() {
										a.openServerLive(st.activeProfile, st.ephemeralPass, st.ephemeralKey, false)
									})
								})
							})
						})
						return
					}

					narrow := isNarrow()
					switch st.liveTab {
					case 1:
						a.serverServicesTab(narrow)
					case 2:
						a.serverFilesTab()
					case 3:
						a.serverCommandLogTab()
					default:
						a.serverOverviewTab(narrow)
					}
				})
			})
		})

		// Shared bottom drawers (mounted directly inside Column so flex height
		// and resize drag state persist across NotifyDrawers updates).
		a.serverLogDrawer()
		a.serverTerminalDrawer()
	})
}

func (a *App) serverLiveHeader(isNarrow func() bool) {
	c := ui.Current()
	st := &a.servers
	switchOpen := boundSignal(func() bool {
		a.readServers()
		return st.switchOpen
	}, func(v bool) {
		st.switchOpen = v
		a.NotifyServers()
	})

	ui.Row().Style(
		style.Height(56),
		style.NoShrink(true),
		style.Align(style.Center),
		style.Gap(6),
		style.Dynamic(func() style.Attr {
			right := float32(28)
			if bar := c.TitleBar().Get(); bar.Right > 0 {
				right = bar.Right + 12
			}
			return style.Padding(0, right, 0, 20)
		}),
	).DragWindow().Children(func() {
		a.historyNav()
		breadcrumbRoot("srv-crumb-root", "lucide/server", locales.ServersTitle(), locales.ServersBackToServers(), func() {
			a.router.Push(serversPage)
		})
		pathSlash()

		// Host switcher breadcrumb button matching Kubernetes / Databases headers.
		ui.Dynamic(func() {
			a.readServers()
			p := st.activeProfile
			lbl := p.DisplayName()
			dotCol := style.Palette.Success
			if !st.connected {
				dotCol = pal.TextFaint
			} else if p.IsProd() {
				dotCol = style.Palette.Danger
			}
			anchor := ui.ButtonBase().Key("srv-host-switch").
				Label(lbl).
				Tooltip(p.TargetAddress()).
				Style(
					style.Height(controlHeight), style.Padding(0, 8), style.Radius(8),
					style.Align(style.Center), style.Gap(7), style.NoShrink(true),
					style.Hover(style.Background(pal.Muted)),
				).
				OnClick(func() {
					st.switchOpen = !st.switchOpen
					a.NotifyServers()
				}).
				Children(func() {
					ui.Box().Style(style.Width(7), style.Height(7), style.Radius(4), style.Background(dotCol), style.NoShrink(true))
					clipped(lbl).Style(style.FontSize(14), style.FontWeight(600), style.MaxWidth(220))
					ui.Icon(Icon("chevron-down")).Style(style.Width(12), style.Height(12), style.TextColor(pal.TextFaint), style.NoShrink(true))
				})
			styledPopover(anchor, switchOpen, func() {
				a.serverSwitchPopover()
			})
		})

		ui.Box().Style(style.Grow(1), style.Height(1))

		// Right side: env pill + single primary Terminal button + uniform icon buttons.
		ui.Dynamic(func() {
			a.readServers()
			p := st.activeProfile
			narrow := isNarrow()
			readOnly := p.EffectiveReadOnly() && !st.prodUnlocked
			envLbl, envBg, envFg := serverEnvVisual(p.NormalizedEnv(), readOnly)

			ui.Row().Style(style.Gap(actionButtonGap), style.Align(style.Center), style.NoShrink(true)).Children(func() {
				if p.IsProd() {
					tip := locales.ServersUnlockProd()
					if st.prodUnlocked {
						tip = locales.ServersLockProd()
					}
					pill := ui.ButtonBase().Key("srv-prod-toggle").Label(envLbl).Tooltip(tip).
						Style(
							style.Height(controlHeight), style.Padding(0, 10), style.Radius(8),
							style.Background(envBg), style.Align(style.Center), style.Justify(style.Center),
							style.NoShrink(true),
						).OnClick(func() {
						st.prodUnlocked = !st.prodUnlocked
						a.NotifyServers()
					})
					pill.Children(func() {
						ui.Text(envLbl).Style(style.FontSize(12), style.FontWeight(600), style.TextColor(envFg), style.SingleLine(true))
					})
				} else {
					aiTag(envLbl, envBg, envFg)
				}

				if a.StartServerTerminal != nil && st.connected {
					if narrow {
						serverHeaderIconButton("srv-in-term", "terminal", locales.ServersEmbeddedTerminal(), false, func() {
							a.openServerEmbeddedTerminal(p)
						})
					} else {
						ui.PrimaryButton("").Key("srv-in-term").
							Label(locales.ServersEmbeddedTerminal()).
							Tooltip(locales.ServersEmbeddedTerminal()).
							Style(style.Height(controlHeight), style.Padding(0, 12), style.Gap(6), style.NoShrink(true)).
							OnClick(func() { a.openServerEmbeddedTerminal(p) }).
							Children(func() {
								ui.Icon(Icon("terminal")).Style(style.Width(13), style.Height(13), style.TextColor(style.Palette.Background))
								ui.Text(locales.ServersTerminalShort()).Style(style.FontSize(12.5), style.FontWeight(600), style.TextColor(style.Palette.Background), style.SingleLine(true))
							})
					}
				}

				if a.OpenServerExternalTerm != nil {
					serverHeaderIconButton("srv-ext-term", "external-link", locales.ServersExternalTerminal(), false, func() {
						a.OpenServerExternalTerm(p, func(err error) {
							if err != nil {
								st.connectErr = err.Error()
								a.NotifyServers()
							}
						})
					})
				}

				if p.NormalizedAuthMode() == store.ServerAuthPassword && a.HasServerSecret != nil && a.HasServerSecret(p.ID) {
					serverHeaderIconButton("srv-live-copypw", "key-round", locales.ServersCopyPassword(), false, func() {
						a.copyServerPasswordToClipboard(p.ID)
					})
				}

				headerRefreshButton("srv-live-refresh", locales.PortsRefresh(), st.svcBusy, false, func() {
					a.pollActiveServer()
					a.refreshActiveServerServices()
				})

				if st.connected {
					serverHeaderIconButton("srv-disconnect", "circle-x", locales.ServersDisconnect(), true, func() {
						a.disconnectActiveServer(false)
						a.router.Push(serversPage)
					})
				}
			})
		})
	})
}

func serverHeaderIconButton(key, iconName, tooltip string, danger bool, onClick func()) {
	hoverCol := style.Palette.Text
	if danger {
		hoverCol = pal.DangerText
	}
	ui.Button("").Key(key).Label(tooltip).Tooltip(tooltip).
		Group().
		Style(style.Width(controlHeight), style.Height(controlHeight), style.NoShrink(true), style.Padding(0)).
		OnClick(onClick).
		Children(func() {
			ui.Icon(Icon(iconName)).Style(
				style.Width(14), style.Height(14),
				style.TextColor(style.Palette.TextMuted),
				style.GroupHover(style.TextColor(hoverCol)),
			)
		})
}

func (a *App) serverSwitchPopover() {
	st := &a.servers
	ui.Column().Style(style.MinWidth(240), style.MaxWidth(320), style.Padding(6), style.Gap(2)).Children(func() {
		for _, sp := range a.ServerProfiles {
			prof := sp
			active := prof.ID == st.activeID
			bg := style.Transparent
			if active {
				bg = pal.AccentSoft
			}
			ui.ButtonBase().Key("srv-sw:"+prof.ID).
				Label(prof.DisplayName()).
				Style(
					style.Width(style.Fill), style.Padding(7, 10), style.Radius(7),
					style.Direction(style.Horizontal), style.Gap(8), style.Align(style.Center), style.Justify(style.Start),
					style.Background(bg), style.Hover(style.Background(pal.RowHover)),
				).
				OnClick(func() {
					st.switchOpen = false
					a.NotifyServers()
					if prof.ID != st.activeID {
						a.openServerLive(prof, "", "", false)
					}
				}).
				Children(func() {
					ui.Icon(Icon("server")).Style(style.Width(13), style.Height(13), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
					ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(1)).Children(func() {
						clipped(prof.DisplayName()).Style(style.FontSize(12.5), style.FontWeight(600))
						clipped(prof.TargetAddress()).Style(style.Font(FontMono), style.FontSize(10.5), style.TextColor(pal.TextFaint))
					})
					if active {
						ui.Icon(Icon("check")).Style(style.Width(13), style.Height(13), style.TextColor(Accent), style.NoShrink(true))
					}
				})
		}
		if len(a.ServerProfiles) > 0 {
			ui.Box().Style(style.Height(1), style.Margin(4, 6), style.Background(pal.Line))
		}
		ui.ButtonBase().Key("srv-sw-all").
			Label(locales.ServersBackToServers()).
			Style(
				style.Width(style.Fill), style.Padding(7, 10), style.Radius(7),
				style.Direction(style.Horizontal), style.Gap(8), style.Align(style.Center), style.Justify(style.Start),
				style.Hover(style.Background(pal.RowHover)),
			).
			OnClick(func() {
				st.switchOpen = false
				a.NotifyServers()
				a.router.Push(serversPage)
			}).
			Children(func() {
				ui.Icon(Icon("chevron-left")).Style(style.Width(13), style.Height(13), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
				ui.Text(locales.ServersBackToServers()).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
			})
	})
}

func (a *App) serverOverviewTab(narrow bool) {
	c := ui.Current()
	st := &a.servers
	ov := st.overview

	// Compute KPI metrics
	cpuVal := fmt.Sprintf("%.0f%%", math.Round(ov.CPUPercent))
	cpuSub := fmt.Sprintf("%d vCPU · %s", max(ov.CPUs, 1), locales.ServersLoadLabel(fmt.Sprintf("%.2f", ov.Load1)))
	cpuDot := Accent
	if ov.CPUPercent >= 85 {
		cpuDot = style.Palette.Danger
	} else if ov.CPUPercent >= 60 {
		cpuDot = style.Palette.Warning
	}

	memPct := 0.0
	if ov.MemTotalBytes > 0 {
		memPct = float64(ov.MemUsedBytes) / float64(ov.MemTotalBytes) * 100
	}
	memVal := "—"
	memSub := ""
	if ov.MemTotalBytes > 0 {
		memVal = formatBytes(int64(ov.MemUsedBytes)) + " / " + formatBytes(int64(ov.MemTotalBytes))
		memSub = fmt.Sprintf("%.0f%%", math.Round(memPct))
		if ov.SwapTotalBytes > 0 {
			memSub += " · " + locales.ServersSwapLabel(formatBytes(int64(ov.SwapUsedBytes)), formatBytes(int64(ov.SwapTotalBytes)))
		}
	}
	memDot := pal.Info
	if memPct >= 88 {
		memDot = style.Palette.Danger
	} else if memPct >= 75 {
		memDot = style.Palette.Warning
	}

	rootDiskVal := "—"
	rootDiskSub := ""
	rootDiskWarn := false
	for _, d := range ov.Disks {
		if d.Mount == "/" || rootDiskVal == "—" {
			rootDiskVal = fmt.Sprintf("%.0f%%", math.Round(d.UsedPct))
			rootDiskSub = formatBytes(int64(d.UsedBytes)) + " / " + formatBytes(int64(d.TotalBytes))
			rootDiskWarn = d.UsedPct >= 85
			if d.Mount == "/" {
				break
			}
		}
	}
	diskDot := style.Palette.Success
	if rootDiskWarn {
		diskDot = style.Palette.Warning
	}

	uptimeVal := formatServerUptime(ov.UptimeSeconds)
	uptimeSub := ov.OSName
	if ov.Kernel != "" {
		uptimeSub = strings.TrimSpace(ov.OSName + " · " + ov.Kernel)
	}

	kpiStrip(func() {
		kpiCard(cpuDot, locales.ServersKpiCPU(), cpuVal, cpuSub)
		kpiCard(memDot, locales.ServersKpiRAM(), memVal, memSub)
		kpiCard(diskDot, locales.ServersKpiDisk(), rootDiskVal, rootDiskSub)
		kpiCard(style.Palette.TextMuted, locales.ServersKpiUptime(), uptimeVal, uptimeSub)
	})

	// Left column: Live CPU area chart + Top processes + Disks
	leftCol := func() {
		a.serverCPUChartCard()
		a.serverTopProcessesCard()
		a.serverDisksCard()
	}

	// Right column: Memory & Swap breakdown + Hearth Bridges + System & SSH info
	rightCol := func() {
		a.serverMemoryCard(memVal, memPct)
		a.serverBridgesCard()
		a.serverSystemInfoCard(c)
	}

	if narrow {
		leftCol()
		rightCol()
	} else {
		columns(14, leftCol, rightCol)
	}
}

func (a *App) serverCPUChartCard() {
	st := &a.servers
	ov := st.overview

	ui.Column().Key("srv-cpu-card").Style(
		style.Radius(12), style.Overflow(style.Clip),
		style.Background(style.Palette.Background),
		style.BorderWidth(1), style.BorderColor(pal.Divider),
	).Children(func() {
		// Card header: title + live % + load avg
		ui.Row().Style(style.Padding(14, 16, 4, 16), style.Gap(8), style.Align(style.Center)).Children(func() {
			ui.Text(locales.ServersChartCPU()).Style(style.FontSize(14), style.FontWeight(600), style.SingleLine(true))
			ui.Text(fmt.Sprintf("%.0f%%", math.Round(ov.CPUPercent))).
				Style(style.Font(FontMono), style.FontSize(14), style.FontWeight(600), style.TextColor(Accent), style.SingleLine(true))
			ui.Spacer()
			ui.Text(fmt.Sprintf("load %.2f · %.2f · %.2f", ov.Load1, ov.Load5, ov.Load15)).
				Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint), style.SingleLine(true))
		})

		// Legend row: User / Sys / IOWait
		ui.Row().Style(style.Padding(0, 16, 8, 16), style.Gap(12), style.Align(style.Center), style.Wrap(true)).Children(func() {
			serverLegendDot(Accent, locales.ResourcesCpuUser(int(math.Round(ov.CPUUserPercent))))
			serverLegendDot(style.Palette.Warning, locales.ResourcesCpuSys(int(math.Round(ov.CPUSysPercent))))
			serverLegendDot(pal.Info, fmt.Sprintf("iowait %.1f%%", ov.IOWaitPercent))
		})

		// Live area + line chart matching Hearth Resources
		pts := st.cpuHistory
		if len(pts) == 0 {
			pts = []serverCPUPoint{{Total: ov.CPUPercent, Sys: ov.CPUSysPercent}}
		}
		if len(pts) == 1 {
			pts = []serverCPUPoint{pts[0], pts[0]}
		}
		n := len(pts)
		xs := make([]float32, n)
		ysTotal := make([]float32, n)
		ysSys := make([]float32, n)
		slots := float32(max(n-1, 1))
		for i, pt := range pts {
			xs[i] = float32(i) / slots
			ysTotal[i] = float32(math.Max(0, math.Min(100, pt.Total)) / 100.0)
			ysSys[i] = float32(math.Max(0, math.Min(100, pt.Sys)) / 100.0)
		}
		leftTicks := []chart.Tick{
			{At: 0, Value: 0, Label: "0%"},
			{At: 0.5, Value: 50, Label: "50%"},
			{At: 1, Value: 100, Label: "100%"},
		}
		axes := chart.Axes{
			Gap: 6,
			Ticks: func(side chart.Side) []chart.Tick {
				if side == chart.Left {
					return leftTicks
				}
				return nil
			},
			Label: func(_ chart.Side, tk chart.Tick) {
				ui.Text(tk.Label).Style(style.NoWrap(true), style.Font(FontMono), style.FontSize(10), style.TextColor(pal.TextFaint))
			},
		}
		ui.Box().Key("srv-cpu-plot-box").Style(style.Padding(4, 16, 12, 10)).Children(func() {
			chart.Plot(axes, func(area ui.Element) {
				for _, y := range []float32{0, 0.5, 1} {
					chart.RuleY(y, 1).Style(style.Background(pal.Line))
				}
				area.Draw(func(p *ui.Painter, r ui.Rect) {
					if r.W <= 2 || r.H <= 2 {
						return
					}
					if totalArea := chart.Area(r, xs, nil, ysTotal, chart.CurveMonotone); totalArea != nil {
						p.FillPathGradient(totalArea, ui.LinearGradient{
							From:  Accent.Alpha(0.24),
							To:    Accent.Alpha(0.02),
							Angle: 180,
						})
					}
					if sysArea := chart.Area(r, xs, nil, ysSys, chart.CurveMonotone); sysArea != nil {
						p.FillPath(sysArea, style.Palette.Warning.Alpha(0.20))
					}
					if totalLine := chart.Line(r, xs, ysTotal, chart.CurveMonotone); totalLine != nil {
						p.StrokePath(totalLine, 2, Accent)
					}
				})
			}).Key("srv-cpu-plot").Style(style.Height(120))
		})
	})
}

func serverLegendDot(col style.Color, text string) {
	ui.Row().Style(style.Gap(5), style.Align(style.Center), style.NoShrink(true)).Children(func() {
		ui.Box().Style(style.Width(6), style.Height(6), style.Radius(3), style.Background(col), style.NoShrink(true))
		ui.Text(text).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
	})
}

func (a *App) serverTopProcessesCard() {
	procs := a.servers.overview.TopProcesses
	ui.Column().Key("srv-procs-card").Style(
		style.Radius(12), style.Overflow(style.Clip),
		style.Background(style.Palette.Background),
		style.BorderWidth(1), style.BorderColor(pal.Divider),
	).Children(func() {
		ui.Row().Style(style.Padding(12, 16), style.Align(style.Center), style.BorderWidth(0, 0, 1, 0), style.BorderColor(pal.Line)).Children(func() {
			ui.Text(locales.ServersTopProcesses()).Style(style.FontSize(13.5), style.FontWeight(600), style.Grow(1))
			ui.Text("CPU").Style(style.Width(52), style.TextAlign(style.End), style.FontSize(11), style.FontWeight(600), style.TextColor(pal.TextFaint))
			ui.Text("RAM").Style(style.Width(64), style.TextAlign(style.End), style.FontSize(11), style.FontWeight(600), style.TextColor(pal.TextFaint))
		})
		if len(procs) == 0 {
			ui.Box().Style(style.Padding(14, 16)).Children(func() {
				ui.Text(locales.ServersNoProcesses()).Style(style.FontSize(12), style.TextColor(pal.TextFaint))
			})
			return
		}
		for i, pr := range procs {
			rs := style.Of(style.Padding(8, 16), style.Gap(8), style.Align(style.Center))
			if i > 0 {
				rs = style.Of(rs, style.BorderWidth(1, 0, 0, 0), style.BorderColor(pal.Line))
			}
			cpuCol := style.Palette.Text
			if pr.CPUPercent >= 70 {
				cpuCol = pal.DangerText
			} else if pr.CPUPercent >= 30 {
				cpuCol = pal.WarningText
			}
			ui.Row().Key("srv-proc-" + strconv.Itoa(pr.PID)).Style(rs).Children(func() {
				clipped(pr.Command).Style(style.Grow(1), style.MinWidth(0), style.Font(FontMono), style.FontSize(12), style.FontWeight(500))
				ui.Text(strconv.Itoa(pr.PID)).Style(style.Font(FontMono), style.FontSize(10.5), style.TextColor(pal.TextFaint), style.NoShrink(true))
				ui.Text(fmt.Sprintf("%.1f%%", pr.CPUPercent)).Style(style.Width(52), style.TextAlign(style.End), style.Font(FontMono), style.FontSize(11.5), style.FontWeight(600), style.TextColor(cpuCol), style.NoShrink(true))
				ui.Text(formatBytes(int64(pr.RSSBytes))).Style(style.Width(64), style.TextAlign(style.End), style.Font(FontMono), style.FontSize(11.5), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
			})
		}
	})
}

func (a *App) serverMemoryCard(memVal string, memPct float64) {
	ov := a.servers.overview
	ui.Column().Key("srv-mem-card").Style(
		style.Radius(12), style.Overflow(style.Clip),
		style.Background(style.Palette.Background),
		style.BorderWidth(1), style.BorderColor(pal.Divider),
	).Children(func() {
		ui.Row().Style(style.Padding(14, 16, 8, 16), style.Gap(8), style.Align(style.Center)).Children(func() {
			ui.Text(locales.ServersChartMem()).Style(style.FontSize(14), style.FontWeight(600), style.SingleLine(true))
			ui.Text(fmt.Sprintf("%.0f%%", math.Round(memPct))).
				Style(style.Font(FontMono), style.FontSize(14), style.FontWeight(600), style.TextColor(pal.Info), style.SingleLine(true))
			ui.Spacer()
			ui.Text(memVal).Style(style.Font(FontMono), style.FontSize(11.5), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
		})
		ui.Column().Style(style.Padding(0, 16, 14, 16), style.Gap(10)).Children(func() {
			// Segmented memory bar: Active | Cached | Free
			total := float64(max(ov.MemTotalBytes, 1))
			usedRatio := float32(math.Max(0, math.Min(1, float64(ov.MemUsedBytes)/total)))
			cachedRatio := float32(math.Max(0, math.Min(1-float64(usedRatio), float64(ov.MemCachedBytes)/total)))
			freeRatio := max(float32(0), 1-usedRatio-cachedRatio)
			ui.Row().Style(style.Width(style.Fill), style.Height(9), style.Radius(5), style.Background(pal.Muted), style.Overflow(style.Clip), style.Gap(1)).Children(func() {
				if usedRatio > 0 {
					ui.Box().Style(style.Grow(usedRatio), style.Height(9), style.Background(pal.Info))
				}
				if cachedRatio > 0 {
					ui.Box().Style(style.Grow(cachedRatio), style.Height(9), style.Background(style.Palette.Success.Alpha(0.55)))
				}
				if freeRatio > 0 {
					ui.Box().Style(style.Grow(freeRatio), style.Height(9))
				}
			})
			ui.Row().Style(style.Gap(12), style.Align(style.Center), style.Wrap(true)).Children(func() {
				serverLegendDot(pal.Info, locales.ServersMemActive()+" "+formatBytes(int64(ov.MemUsedBytes)))
				serverLegendDot(style.Palette.Success.Alpha(0.75), locales.ServersMemCached()+" "+formatBytes(int64(ov.MemCachedBytes)))
				serverLegendDot(pal.TextFaint, locales.ServersMemFree()+" "+formatBytes(int64(ov.MemAvailBytes)))
			})
			if ov.SwapTotalBytes > 0 {
				swapPct := float64(ov.SwapUsedBytes) / float64(ov.SwapTotalBytes) * 100
				ui.Box().Style(style.Height(1), style.Background(pal.Line))
				ui.Row().Style(style.Align(style.Center)).Children(func() {
					ui.Text(locales.ServersSwapLabel(formatBytes(int64(ov.SwapUsedBytes)), formatBytes(int64(ov.SwapTotalBytes)))).
						Style(style.FontSize(11.5), style.TextColor(style.Palette.TextMuted), style.Grow(1))
					ui.Text(fmt.Sprintf("%.0f%%", math.Round(swapPct))).
						Style(style.Font(FontMono), style.FontSize(11.5), style.FontWeight(600), style.TextColor(style.Palette.TextMuted))
				})
				serverProgressBar(swapPct, style.Palette.Warning)
			}
		})
	})
}

func (a *App) serverDisksCard() {
	ov := a.servers.overview
	ui.Column().Key("srv-disks-card").Style(
		style.Radius(12), style.Overflow(style.Clip),
		style.Background(style.Palette.Background),
		style.BorderWidth(1), style.BorderColor(pal.Divider),
	).Children(func() {
		ui.Row().Style(style.Padding(12, 16), style.Align(style.Center), style.BorderWidth(0, 0, 1, 0), style.BorderColor(pal.Line)).Children(func() {
			ui.Text(locales.ServersDisksTitle()).Style(style.FontSize(13.5), style.FontWeight(600))
		})
		if len(ov.Disks) == 0 {
			ui.Box().Style(style.Padding(14, 16)).Children(func() {
				ui.Text("—").Style(style.FontSize(12), style.TextColor(pal.TextFaint))
			})
			return
		}
		for i, dk := range ov.Disks {
			rs := style.Of(style.Padding(11, 16), style.Gap(6))
			if i > 0 {
				rs = style.Of(rs, style.BorderWidth(1, 0, 0, 0), style.BorderColor(pal.Line))
			}
			barCol := style.Palette.Success
			pctCol := style.Palette.TextMuted
			if dk.UsedPct >= 85 {
				barCol = style.Palette.Warning
				pctCol = pal.WarningText
			}
			if dk.UsedPct >= 95 {
				barCol = style.Palette.Danger
				pctCol = pal.DangerText
			}
			ui.Column().Style(rs).Children(func() {
				ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
					clipped(dk.Mount).Style(style.Grow(1), style.MinWidth(0), style.Font(FontMono), style.FontSize(12), style.FontWeight(600))
					ui.Text(fmt.Sprintf("%s / %s · %.0f%%", formatBytes(int64(dk.UsedBytes)), formatBytes(int64(dk.TotalBytes)), dk.UsedPct)).
						Style(style.Font(FontMono), style.FontSize(11.5), style.FontWeight(600), style.TextColor(pctCol), style.NoShrink(true))
				})
				serverProgressBar(dk.UsedPct, barCol)
			})
		}
	})
}

func (a *App) serverBridgesCard() {
	st := &a.servers
	ui.Column().Key("srv-bridges-card").Style(
		style.Radius(12), style.Overflow(style.Clip),
		style.Background(style.Palette.Background),
		style.BorderWidth(1), style.BorderColor(pal.Divider),
	).Children(func() {
		ui.Row().Style(style.Padding(12, 16), style.Align(style.Center), style.BorderWidth(0, 0, 1, 0), style.BorderColor(pal.Line)).Children(func() {
			ui.Text(locales.ServersBridgesTitle()).Style(style.FontSize(13.5), style.FontWeight(600))
		})
		if len(st.services.Bridges) == 0 {
			ui.Box().Style(style.Padding(14, 16)).Children(func() {
				ui.Text(locales.ServersBridgesEmpty()).Style(style.FontSize(12), style.TextColor(pal.TextFaint))
			})
			return
		}
		for i, br := range st.services.Bridges {
			b := br
			rs := style.Of(style.Padding(12, 16), style.Gap(10), style.Align(style.Center))
			if i > 0 {
				rs = style.Of(rs, style.BorderWidth(1, 0, 0, 0), style.BorderColor(pal.Line))
			}
			ui.Row().Key("srv-bridge:" + string(b.Kind)).Style(rs).Children(func() {
				ic := "database"
				btnLbl := locales.ServersOpenInDB()
				if b.Kind == sshhost.BridgeDocker {
					ic = "container"
					btnLbl = locales.ServersOpenInDocker()
				}
				ui.Icon(Icon(ic)).Style(style.Width(16), style.Height(16), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
				ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
					ui.Text(b.Title).Style(style.FontSize(12.5), style.FontWeight(600))
					clipped(b.Subtitle).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint))
				})
				if b.Available {
					ui.Button(btnLbl).Key("srv-bridge-btn:"+string(b.Kind)).
						Disabled(st.bridgeBusy == string(b.Kind)).
						Style(style.Height(rowControlHeight), style.NoShrink(true)).
						OnClick(func() {
							if b.Kind == sshhost.BridgeDocker {
								a.openBridgeInDocker(st.activeProfile, b)
							} else {
								a.openBridgeInDatabase(st.activeProfile, b)
							}
						})
				}
			})
		}
	})
}

func (a *App) serverSystemInfoCard(c *ui.Context) {
	ov := a.servers.overview
	type kvRow struct {
		label string
		val   string
		mono  bool
		copy  bool
	}
	var rows []kvRow
	if ov.OSName != "" {
		rows = append(rows, kvRow{label: locales.ServersSysOs(), val: ov.OSName})
	}
	if ov.Kernel != "" || ov.Arch != "" {
		k := strings.TrimSpace(ov.Kernel + " · " + ov.Arch)
		k = strings.Trim(k, " ·")
		rows = append(rows, kvRow{label: locales.ServersSysKernel(), val: k, mono: true})
	}
	if ov.Hostname != "" {
		rows = append(rows, kvRow{label: locales.ServersSysHost(), val: ov.Hostname, mono: true})
	}
	if ov.RemoteAddr != "" {
		addr := ov.RemoteAddr
		if ov.ProxyInfo != "" {
			addr += " (" + ov.ProxyInfo + ")"
		}
		rows = append(rows, kvRow{label: locales.ServersSysAddr(), val: addr, mono: true})
	}
	if ov.HostFingerprint != "" {
		rows = append(rows, kvRow{label: locales.ServersSysFp(), val: ov.HostFingerprint, mono: true, copy: true})
	}
	if len(rows) == 0 {
		return
	}
	ui.Column().Key("srv-sysinfo-card").Style(
		style.Radius(12), style.Overflow(style.Clip),
		style.Background(style.Palette.Background),
		style.BorderWidth(1), style.BorderColor(pal.Divider),
	).Children(func() {
		ui.Row().Style(style.Padding(12, 16), style.Align(style.Center), style.BorderWidth(0, 0, 1, 0), style.BorderColor(pal.Line)).Children(func() {
			ui.Text(locales.ServersSystemInfo()).Style(style.FontSize(13.5), style.FontWeight(600))
		})
		for i, r := range rows {
			row := r
			rs := style.Of(style.Padding(8, 16), style.Gap(10), style.Align(style.Center))
			if i > 0 {
				rs = style.Of(rs, style.BorderWidth(1, 0, 0, 0), style.BorderColor(pal.Line))
			}
			ui.Row().Style(rs).Children(func() {
				ui.Text(row.label).Style(style.Width(96), style.NoShrink(true), style.FontSize(11.5), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
				el := clippedTip(row.val, "", 11.5, 500).Style(style.Grow(1), style.MinWidth(0))
				if row.mono {
					el.Style(style.Font(FontMono))
				}
				if row.copy {
					subtleSquareIconButton("srv-copy-fp", "copy", locales.PrepareCopy(), 22, func() {
						c.WriteClipboard(row.val)
					})
				}
			})
		}
	})
}

func serverProgressBar(pct float64, fillColor style.Color) {
	ratio := float32(math.Max(0, math.Min(1, pct/100)))
	ui.Row().Style(style.Width(style.Fill), style.Height(7), style.Radius(4), style.Background(pal.Muted), style.Overflow(style.Clip)).Children(func() {
		if ratio > 0 {
			ui.Box().Style(style.Grow(ratio), style.Height(7), style.Background(fillColor))
		}
		if ratio < 1 {
			ui.Box().Style(style.Grow(1-ratio), style.Height(7))
		}
	})
}

func (a *App) serverServicesTab(narrow bool) {
	st := &a.servers
	svcs := st.services
	if svcs.NoSudoNotice {
		infoBanner(locales.ServersNoSudoNote(), nil)
	}

	svcFilterSig := boundSignal(func() int {
		a.readServers()
		return st.svcFilter
	}, func(next int) {
		st.svcFilter = next
		a.NotifyServers()
	})

	readOnly := st.activeProfile.EffectiveReadOnly() && !st.prodUnlocked

	unitsPanel := func() {
		ui.Column().Style(style.Gap(6)).Children(func() {
			groupSectionHeader(nil, locales.ServersServicesTitle(), func() {
				if svcs.SystemdAvailable {
					segments("srv-svc-filter", svcFilterSig, []segment{
						{locales.ServersServicesAll(), ""},
						{locales.ServersServicesActive(), ""},
						{locales.ServersServicesFailed(), ""},
					})
				}
			})
			groupIsland("srv-systemd-island", func() {
				if !svcs.SystemdAvailable {
					ui.Box().Style(style.Padding(16, 16)).Children(func() {
						ui.Text(locales.ServersServicesUnavailable()).Style(style.FontSize(12), style.TextColor(pal.TextFaint))
					})
					return
				}
				var filtered []sshhost.SystemdUnit
				for _, u := range svcs.Units {
					switch st.svcFilter {
					case 1:
						if u.ActiveState != "active" {
							continue
						}
					case 2:
						if u.ActiveState != "failed" {
							continue
						}
					}
					filtered = append(filtered, u)
				}
				if len(filtered) == 0 {
					ui.Box().Style(style.Padding(16, 16)).Children(func() {
						ui.Text("—").Style(style.FontSize(12), style.TextColor(pal.TextFaint))
					})
					return
				}
				ui.Row().Style(style.Padding(9, 16), style.Gap(10), style.BorderWidth(0, 0, 1, 0), style.BorderColor(pal.Line)).Children(func() {
					ui.Text(locales.ServersUnitCol()).Style(style.Grow(1), style.MinWidth(0), style.FontSize(11.5), style.FontWeight(600), style.TextColor(pal.TextFaint))
					ui.Text(locales.ServersStateCol()).Style(style.Width(76), style.NoShrink(true), style.FontSize(11.5), style.FontWeight(600), style.TextColor(pal.TextFaint))
					ui.Text(locales.ServersColActions()).Style(style.Width(114), style.NoShrink(true), style.TextAlign(style.End), style.FontSize(11.5), style.FontWeight(600), style.TextColor(pal.TextFaint))
				})
				for i, unit := range filtered {
					u := unit
					rs := style.Of(style.Padding(9, 16), style.Gap(10), style.Align(style.Center))
					if i > 0 {
						rs = style.Of(rs, style.BorderWidth(1, 0, 0, 0), style.BorderColor(pal.Line))
					}
					if u.ActiveState == "failed" {
						rs = style.Of(rs, style.Background(pal.DangerSoft.Alpha(0.35)))
					}
					ui.Row().Key("srv-unit:" + u.Name).Style(rs).Children(func() {
						ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(1)).Children(func() {
							clipped(u.Name).Style(style.Font(FontMono), style.FontSize(12), style.FontWeight(600))
							if u.Description != "" {
								clipped(u.Description).Style(style.FontSize(11), style.TextColor(pal.TextFaint))
							}
						})
						stBg, stFg := pal.Subtle, style.Palette.TextMuted
						switch u.ActiveState {
						case "active":
							stBg, stFg = pal.SuccessSoft, pal.SuccessText
						case "failed":
							stBg, stFg = pal.DangerSoft, pal.DangerText
						}
						ui.Row().Style(style.Width(76), style.NoShrink(true)).Children(func() {
							aiTag(u.ActiveState, stBg, stFg)
						})
						ui.Row().Style(style.Width(114), style.NoShrink(true), style.Gap(4), style.Align(style.Center), style.Justify(style.End)).Children(func() {
							ui.Button(locales.ServersLogsBtn()).Key("srv-unit-logs:" + u.Name).
								Style(style.Height(rowControlHeight)).
								OnClick(func() { a.openServerJournalLogs(st.activeID, u.Name) })
							if !readOnly && a.RunServerSystemdAction != nil {
								subtleSquareIconButton("srv-unit-restart:"+u.Name, "refresh-cw", "systemctl restart "+u.Name, 24, func() {
									a.RunServerSystemdAction(st.activeProfile, u.Name, "restart", a.refreshActiveServerServices)
								})
								act := "stop"
								ic := "square"
								if u.ActiveState != "active" {
									act = "start"
									ic = "play"
								}
								subtleSquareIconButton("srv-unit-power:"+u.Name, ic, "systemctl "+act+" "+u.Name, 24, func() {
									a.RunServerSystemdAction(st.activeProfile, u.Name, act, a.refreshActiveServerServices)
								})
							}
						})
					})
				}
			})
		})
	}

	portsPanel := func() {
		ui.Column().Style(style.Gap(6)).Children(func() {
			groupSectionHeader(nil, locales.ServersPortsTitle(), nil)
			groupIsland("srv-ports-island", func() {
				if len(svcs.Ports) == 0 {
					ui.Box().Style(style.Padding(16, 16)).Children(func() {
						ui.Text(locales.ServersPortsEmpty()).Style(style.FontSize(12), style.TextColor(pal.TextFaint))
					})
					return
				}
				for i, lp := range svcs.Ports {
					portItem := lp
					rs := style.Of(style.Padding(10, 14), style.Gap(8), style.Align(style.Center))
					if i > 0 {
						rs = style.Of(rs, style.BorderWidth(1, 0, 0, 0), style.BorderColor(pal.Line))
					}
					existingTun, hasTun := a.findServerTunnelForPort(st.activeID, portItem.Port)
					ui.Row().Key(fmt.Sprintf("srv-port:%s:%d", portItem.BindAddr, portItem.Port)).Style(rs).Children(func() {
						ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
							ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
								ui.Text(":"+strconv.Itoa(portItem.Port)).Style(style.Font(FontMono), style.FontSize(12.5), style.FontWeight(600))
								if portItem.Public {
									aiTag(locales.ServersPublicPort(), pal.WarningSoft, pal.WarningText)
								} else {
									aiTag(locales.ServersLocalPort(), pal.Subtle, style.Palette.TextMuted)
								}
							})
							sub := portItem.BindAddr
							if portItem.Process != "" {
								sub += " · " + portItem.Process
							}
							clipped(sub).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint))
						})
						if hasTun {
							btn := ui.ButtonBase().Key("srv-stop-fwd:"+existingTun.ID).
								Label(locales.ServersForwardedTag(existingTun.LocalPort)).
								Style(
									style.Height(rowControlHeight), style.Padding(0, 8), style.Radius(6),
									style.Background(pal.SuccessSoft), style.Align(style.Center), style.Justify(style.Center),
									style.NoShrink(true),
								).OnClick(func() {
								if a.StopServerTunnel != nil {
									a.StopServerTunnel(existingTun.ID)
								}
							})
							btn.Children(func() {
								ui.Text(locales.ServersForwardedTag(existingTun.LocalPort)).Style(style.Font(FontMono), style.FontSize(11), style.FontWeight(600), style.TextColor(pal.SuccessText), style.SingleLine(true))
							})
						} else if a.StartServerForward != nil {
							ui.Button(locales.ServersForwardBtn()).Key("srv-fwd:"+strconv.Itoa(portItem.Port)).
								Style(style.Height(rowControlHeight), style.NoShrink(true)).
								OnClick(func() {
									remoteHost := portItem.BindAddr
									if remoteHost == "0.0.0.0" || remoteHost == "::" || remoteHost == "" {
										remoteHost = "127.0.0.1"
									}
									a.StartServerForward(st.activeProfile, 0, remoteHost, portItem.Port, portItem.Process, func(_ sshhost.TunnelInfo, err error) {
										if err != nil {
											st.bridgeErr = err.Error()
											a.NotifyServers()
										}
									})
								})
						}
					})
				}
			})
		})
	}

	if narrow {
		unitsPanel()
		portsPanel()
	} else {
		ui.Row().Style(style.Gap(18), style.Align(style.Start)).Children(func() {
			ui.Column().Style(style.Grow(1), style.MinWidth(0)).Children(unitsPanel)
			ui.Column().Style(style.Width(350), style.NoShrink(true)).Children(portsPanel)
		})
	}
}

func (a *App) serverFilesTab() {
	c := ui.Current()
	st := &a.servers
	readOnly := st.activeProfile.EffectiveReadOnly() && !st.prodUnlocked
	pathSig := boundSignal(func() string {
		a.readServers()
		return st.filePath
	}, func(v string) {
		st.filePath = v
		a.NotifyServers()
	})

	infoBanner(locales.ServersFilesHint(), nil)

	ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
		ui.TextInput(pathSig).
			Placeholder(locales.ServersFilePathPlaceholder()).
			Key("srv-file-path").
			Style(style.Grow(1), style.MinWidth(0), style.Height(controlHeight), style.Font(FontMono))
		ui.PrimaryButton(locales.ServersFileReadBtn()).Key("srv-file-read").
			Disabled(st.fileLoading || a.ReadServerFile == nil).
			Style(style.Height(controlHeight), style.NoShrink(true)).
			OnClick(func() {
				p := strings.TrimSpace(pathSig.Peek())
				if p == "" {
					return
				}
				st.fileLoading = true
				st.fileErr = ""
				st.fileSavedNote = ""
				a.NotifyServers()
				a.ReadServerFile(st.activeID, p, func(prev sshhost.FilePreview, cmds []sshhost.CommandRecord, err error) {
					st.fileLoading = false
					if len(cmds) > 0 {
						st.cmdLog = cmds
					}
					if err != nil {
						st.fileErr = err.Error()
						st.filePreview = nil
					} else {
						cp := prev
						st.filePreview = &cp
					}
					a.NotifyServers()
				})
			})
		ui.Button(locales.ServersFileDownloadBtn()).Key("srv-file-dl").
			Disabled(st.fileLoading || a.DownloadServerFile == nil).
			Style(style.Height(controlHeight), style.NoShrink(true)).
			OnClick(func() {
				p := strings.TrimSpace(pathSig.Peek())
				if p == "" {
					return
				}
				st.fileErr = ""
				st.fileSavedNote = ""
				a.DownloadServerFile(st.activeID, p, func(localPath string, _ int64, cmds []sshhost.CommandRecord, err error) {
					if len(cmds) > 0 {
						st.cmdLog = cmds
					}
					if err != nil {
						st.fileErr = err.Error()
					} else if localPath != "" {
						st.fileSavedNote = locales.ServersFileDownloaded(localPath)
						c.Toast(st.fileSavedNote)
					}
					a.NotifyServers()
				})
			})
		uploadBtn := ui.Button(locales.ServersFileUploadBtn()).Key("srv-file-ul").
			Disabled(st.fileLoading || readOnly || a.UploadServerFile == nil).
			Style(style.Height(controlHeight), style.NoShrink(true)).
			OnClick(func() {
				p := strings.TrimSpace(pathSig.Peek())
				st.fileLoading = true
				st.fileErr = ""
				st.fileSavedNote = ""
				a.NotifyServers()
				a.UploadServerFile(st.activeID, p, func(remoteDest string, _ int64, cmds []sshhost.CommandRecord, err error) {
					st.fileLoading = false
					if len(cmds) > 0 {
						st.cmdLog = cmds
					}
					if err != nil {
						st.fileErr = err.Error()
					} else if remoteDest != "" {
						st.filePath = remoteDest
						st.fileSavedNote = locales.ServersFileUploaded(remoteDest)
						c.Toast(st.fileSavedNote)
					}
					a.NotifyServers()
				})
			})
		if readOnly {
			uploadBtn.Tooltip(locales.ServersUnlockProd())
		}
	})

	if st.fileErr != "" {
		warningRow(st.fileErr)
	}
	if st.fileSavedNote != "" {
		infoBanner(st.fileSavedNote, nil)
	}
	if st.filePreview != nil {
		prev := st.filePreview
		groupIsland("srv-file-preview", func() {
			ui.Row().Style(style.Padding(10, 14), style.Gap(8), style.Align(style.Center), style.BorderWidth(0, 0, 1, 0), style.BorderColor(pal.Line)).Children(func() {
				clipped(prev.Path).Style(style.Grow(1), style.MinWidth(0), style.Font(FontMono), style.FontSize(12), style.FontWeight(600))
				if prev.MaskedEnv {
					aiTag(locales.ServersFileMaskedBadge(), pal.WarningSoft, pal.WarningText)
				}
				if prev.Truncated {
					ui.Text(locales.ServersFileTruncated(formatBytes(prev.SizeBytes))).Style(style.FontSize(11), style.TextColor(pal.TextFaint))
				}
			})
			ui.ScrollView().Style(style.MaxHeight(380)).Children(func() {
				ui.Box().Style(style.Padding(12, 14)).Children(func() {
					ui.Text(prev.Content).Style(style.Font(FontMono), style.FontSize(11.5), style.TextColor(pal.MonoText))
				})
			})
		})
	}
}

func (a *App) serverCommandLogTab() {
	st := &a.servers
	infoBanner(locales.ServersCmdLogHint(), nil)

	groupIsland("srv-cmd-log-island", func() {
		if len(st.cmdLog) == 0 {
			ui.Box().Style(style.Padding(16, 16)).Children(func() {
				ui.Text(locales.ServersCmdLogEmpty()).Style(style.FontSize(12), style.TextColor(pal.TextFaint))
			})
			return
		}
		// Render newest first
		for i, rec := range slices.Backward(st.cmdLog) {
			rs := style.Of(style.Padding(9, 14), style.Gap(10), style.Align(style.Center))
			if i < len(st.cmdLog)-1 {
				rs = style.Of(rs, style.BorderWidth(1, 0, 0, 0), style.BorderColor(pal.Line))
			}
			ui.Row().Style(rs).Children(func() {
				ui.Text(formatServerTimestamp(rec.At)).Style(style.Width(64), style.NoShrink(true), style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint))
				if rec.ReadOnly {
					aiTag("RO", pal.Subtle, style.Palette.TextMuted)
				} else {
					aiTag("PLAN", pal.WarningSoft, pal.WarningText)
				}
				clipped(rec.Command).Style(style.Grow(1), style.MinWidth(0), style.Font(FontMono), style.FontSize(11.5))
				durStr := fmt.Sprintf("%d ms", rec.Duration.Milliseconds())
				col := pal.SuccessText
				if rec.ExitCode != 0 || rec.Err != "" {
					col = pal.DangerText
				}
				ui.Text(durStr).Style(style.NoShrink(true), style.Font(FontMono), style.FontSize(11), style.TextColor(col))
			})
		}
	})
}
