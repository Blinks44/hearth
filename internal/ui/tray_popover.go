package ui

import (
	"cmp"
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/aiquota"
	"github.com/Blinks44/hearth/internal/docker"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/projects"
	"github.com/Blinks44/hearth/internal/store"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/internal/sysmon"
	"github.com/Blinks44/hearth/internal/tunnel"
	"github.com/Blinks44/hearth/locales"
	"github.com/Blinks44/hearth/resources"
)

const (
	trayPopoverWidth     = 444
	trayPopoverMaxHeight = 680
	// trayPopoverBodyMaxH caps the scrollable sections container so the pinned
	// top header (~53px) and bottom footer (~41px) always stay visible inside
	// tray.go's 680px flyout MaxHeight.
	trayPopoverBodyMaxH = 576
)

// TrayPopoverActions carries live external data and callbacks from the host
// tray controller into the pure TrayPopoverView.
type TrayPopoverActions struct {
	Containers            []docker.Container
	Quotas                *aiquota.Snapshot
	Resources             *sysmon.Snapshot
	HasColima             bool
	ColimaRunning         bool
	DockerContext         string
	DockerContexts        []string
	DockerOverride        string
	KubeContext           string
	KubeContexts          []string
	Switching             bool
	AppUpdateAvailable    string
	Refreshing            bool
	OnRefresh             func()
	OnOpenHearth          func()
	OnOpenSettings        func()
	OnOpenResources       func()
	OnOpenQuotas          func()
	OnCheckAppUpdate      func()
	OnOpenPorts           func()
	OnOpenDocker          func()
	OnOpenContainer       func(id, name string)
	OnOpenContainers      func()
	OnOpenKube            func()
	OnOpenLogs            func(dir, source, name string)
	OnStopContainer       func(docker.Container)
	OnRestartContainer    func(docker.Container)
	OnStopContainers      func([]docker.Container)
	OnRestartContainers   func([]docker.Container)
	OnStopDatabase        func(inventory.Database)
	OnStopProcess         func(inventory.DatabaseListener)
	OnRestartProcess      func(inventory.DatabaseListener, string, projects.Script)
	OnToggleColima        func(start bool)
	OnSwitchDockerContext func(name string)
	OnSwitchKubeContext   func(name string)
	OnStartWorkspace      func(dir string)
	OnStopWorkspace       func(dir string)
	MCPProfiles           []store.MCPProfile
	ActiveMCPProfile      string
	OnSwitchMCPProfile    func(id string)
	OnOpenMCP             func()
	OnOpenMCPProposal     func()
	OnOpenAgents          func()
	OnOpenAgentTerminal   func(dir string)
	OpenContextPickerKey  string
	OnOpenContextPicker   func(key string, anchor ui.Rect, current string, items []string, onSelect func(string))
}

type popoverServiceItem struct {
	key        string
	port       string
	extraPorts []string
	tag        string
	tagBg      style.Color
	tagFg      style.Color
	title      string
	subtitle   string
	count      int
	openURL    string
	onLogs     func()
	onRestart  func()
	onStop     func()
	stopLabel  string
	logsLabel  string
	children   []popoverServiceItem
}

// TrayPopoverView renders the native menu-bar / system-tray live control center
// matching Sketch frames 158 & 239 (444px crisp floating panel, no top arrow).
// It is pure UI (zero I/O) and testable via ui.NewTester.
func (a *App) TrayPopoverView(getActions func() TrayPopoverActions) {
	c := ui.Current()
	c.SetMenuPresentation(ui.PopoverMenus)
	type trayThemeKey struct {
		mode  string
		prefs ui.Preferences
	}
	applyTrayTheme := func(k trayThemeKey) {
		light := Theme(ui.LightTheme().WithPreferences(k.prefs))
		dark := Theme(ui.DarkTheme().WithPreferences(k.prefs))
		switch k.mode {
		case "light":
			c.SetTheme(light)
		case "dark":
			c.SetTheme(dark)
		default:
			c.SetThemes(light, dark)
		}
	}
	readTrayTheme := func() trayThemeKey {
		a.readGeneral()
		mode := a.ThemeMode
		if a.themeModeSig != nil {
			sigMode := a.themeModeSig.Get()
			if mode == "" {
				mode = sigMode
			}
		}
		return trayThemeKey{mode: mode, prefs: c.Preferences()}
	}
	applyTrayTheme(ui.Untrack(readTrayTheme))
	ui.Watch(readTrayTheme, func(k, _ trayThemeKey) { applyTrayTheme(k) })
	c.Root().Style(style.Background(style.Transparent))

	latestActions := func() TrayPopoverActions {
		if getActions != nil {
			return getActions()
		}
		return TrayPopoverActions{}
	}
	readActions := func() TrayPopoverActions {
		a.readTray()
		a.readSnap()
		a.readOps()
		a.readDocker()
		a.readKube()
		a.readAI()
		a.readResources()
		a.readGeneral()
		return latestActions()
	}

	ui.Shortcut(ui.Cmd, ui.KeyO, func() {
		if fn := latestActions().OnOpenHearth; fn != nil {
			fn()
		}
	})

	headerBadgeText := ui.NewMemo(func() string {
		act := readActions()
		services := a.collectPopoverServices(pal, act)
		activeMCPCount := a.activeMCPServerCount()
		var badges []string
		if len(services) > 0 {
			badges = append(badges, locales.TrayPopoverServicesCount(len(services)))
		}
		if len(a.RadarSessions) > 0 {
			badges = append(badges, locales.TrayAgentsHeaderBadge(len(a.RadarSessions)))
		}
		if activeMCPCount > 0 && len(badges) < 2 {
			badges = append(badges, locales.TrayMcpHeaderBadge(activeMCPCount))
		}
		return strings.Join(badges, " · ")
	})
	hasOpenHearth := ui.NewMemo(func() bool { return readActions().OnOpenHearth != nil })
	hasRefresh := ui.NewMemo(func() bool { return readActions().OnRefresh != nil })
	refreshing := ui.NewMemo(func() bool { return readActions().Refreshing })
	hasSettings := ui.NewMemo(func() bool { return readActions().OnOpenSettings != nil })
	hasOpenPorts := ui.NewMemo(func() bool { return readActions().OnOpenPorts != nil })
	updateVer := ui.NewMemo(func() string {
		act := readActions()
		if act.AppUpdateAvailable != "" && act.OnCheckAppUpdate != nil {
			return act.AppUpdateAvailable
		}
		return ""
	})

	type traySectionsKey struct {
		order     string
		agents    bool
		resources bool
		services  bool
		quotas    bool
		contexts  bool
	}
	sectionsKey := ui.NewMemo(func() traySectionsKey {
		act := readActions()
		quotaSnap := act.Quotas
		if quotaSnap == nil {
			quotaSnap = a.Quotas
		}
		resSnap := act.Resources
		if resSnap == nil {
			resSnap = a.Resources
		}
		quotas := a.trayVisibleQuotas(quotaSnap)
		mcpProfiles := act.MCPProfiles
		if len(mcpProfiles) == 0 {
			mcpProfiles = a.MCPProfiles
		}
		hasDockerCtx := act.DockerContext != "" || len(act.DockerContexts) > 0
		hasKubeCtx := act.KubeContext != "" || len(act.KubeContexts) > 0
		hasMCPCtx := len(mcpProfiles) > 0
		hasContexts := hasDockerCtx || hasKubeCtx || hasMCPCtx

		return traySectionsKey{
			order:     strings.Join(a.traySectionOrder(), ","),
			agents:    !a.isTraySectionHidden(traySectionAgents) && len(a.RadarSessions) > 0,
			resources: !a.isTraySectionHidden(traySectionResources) && (resSnap != nil || a.ResourcesRefreshing),
			services:  !a.isTraySectionHidden(traySectionServices),
			quotas:    !a.isTraySectionHidden(traySectionQuotas) && len(quotas) > 0,
			contexts:  !a.isTraySectionHidden(traySectionContexts) && (hasContexts || act.HasColima),
		}
	})

	popoverFrame := style.Of(
		style.Width(trayPopoverWidth),
		style.MaxHeight(trayPopoverMaxHeight),
		style.Background(pal.Canvas),
		style.Overflow(style.Clip),
	)
	if goos != "darwin" {
		popoverFrame = style.Of(popoverFrame, style.BorderWidth(1), style.BorderColor(pal.Divider), style.Radius(14))
	}

	ui.Column().Key("tray-popover").Style(popoverFrame).Children(func() {
		// Pinned header: Hearth logo + live badges + [Open ⌘O] + refresh + settings.
		logoOnce.Do(func() { logo, _ = ui.DecodeImage(resources.Logo) })
		ui.Row().Style(style.NoShrink(true), style.Gap(6), style.Padding(10, 10), style.Align(style.Center)).Children(func() {
			ui.Box().Style(style.Width(22), style.Height(22), style.Radius(6), style.Overflow(style.Clip), style.NoShrink(true)).Children(func() {
				if bmp, ok := logo.(*ui.Bitmap); ok {
					ui.Image(bmp).Style(style.Width(22), style.Height(22))
				} else if svg, ok := logo.(*ui.SVG); ok {
					ui.Image(svg).Style(style.Width(22), style.Height(22))
				}
			})
			ui.Row().Style(style.Gap(6), style.Align(style.Baseline), style.Grow(1), style.MinWidth(0)).Children(func() {
				ui.Text("Hearth").Style(style.FontSize(14), style.FontWeight(600), style.NoShrink(true), style.SingleLine(true))
				ui.Show(func() bool { return headerBadgeText.Get() != "" }, func() {
					ui.Text("·").Style(style.FontSize(11.5), style.TextColor(pal.TextFaint), style.NoShrink(true), style.SingleLine(true))
					clipped(headerBadgeText).Style(style.FontSize(11.5), style.TextColor(style.Palette.TextMuted), style.Grow(1), style.MinWidth(0)).ContentTransition(numericTransition)
				})
			})
			ui.Show(hasOpenHearth, func() {
				ui.ButtonBase().Key("popover-open").Group().Style(
					style.Direction(style.Horizontal), style.Height(controlHeight), style.Padding(0, 10), style.Radius(8), style.Align(style.Center),
					style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(pal.ControlBorder),
					style.Hover(style.Background(pal.RowHover)),
					colorFade,
				).Label(locales.TrayOpenHearth()).OnClick(func() {
					if fn := latestActions().OnOpenHearth; fn != nil {
						fn()
					}
				}).Children(func() {
					ui.Row().Style(style.Gap(6), style.Align(style.Baseline)).Children(func() {
						ui.Text(locales.TrayPopoverOpenShort()).Style(style.FontSize(12.5), style.FontWeight(500), style.TextColor(style.Palette.Text), style.SingleLine(true))
						ui.Text(ui.ShortcutText(ui.Cmd, ui.KeyO)).Style(
							style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint),
							style.GroupHover(style.TextColor(style.Palette.TextMuted)),
							style.SingleLine(true),
						)
					})
				})
			})
			ui.Show(hasRefresh, func() {
				popoverToolbarIcon("popover-refresh", "refresh-cw", locales.PortsRefresh(), refreshing, refreshing, func() {
					if fn := latestActions().OnRefresh; fn != nil {
						fn()
					}
				})
			})
			ui.Show(hasSettings, func() {
				popoverToolbarIcon("popover-settings", "settings", locales.TraySettings(), false, false, func() {
					if fn := latestActions().OnOpenSettings; fn != nil {
						fn()
					}
				})
			})
		})

		// Unified scrollable body so all enabled sections stay reachable without
		// nested scroll traps or clipping the pinned bottom footer.
		ui.ScrollView().Key("popover-body-scroll").Style(style.MaxHeight(trayPopoverBodyMaxH), style.Shrink(1)).Children(func() {
			ui.Column().Style(style.Padding(0, 10, 8, 10), style.Gap(8)).Children(func() {
				a.popoverMCPProposalBanner(readActions, latestActions)
				ui.DynamicOn(sectionsKey.Get, func(k traySectionsKey) {
					for sec := range strings.SplitSeq(k.order, ",") {
						switch sec {
						case traySectionAgents:
							if !k.agents {
								continue
							}
							a.popoverAgentsSection(readActions, latestActions)
						case traySectionResources:
							if !k.resources {
								continue
							}
							a.popoverResourcesSection(readActions, latestActions)
						case traySectionServices:
							if !k.services {
								continue
							}
							a.popoverServicesSection(readActions, latestActions, k.quotas || k.resources || k.agents)
						case traySectionQuotas:
							if !k.quotas {
								continue
							}
							a.popoverQuotasSection(readActions, latestActions)
						case traySectionContexts:
							if !k.contexts {
								continue
							}
							a.popoverContextsSection(readActions, latestActions)
						}
					}
				})
			})
		})

		// Pinned bottom navigation & status bar.
		ui.Row().Key("popover-footer-links").Style(style.NoShrink(true), style.Padding(6, 14, 10, 14), style.Gap(10), style.Align(style.Center)).Children(func() {
			ui.Show(hasOpenPorts, func() {
				popoverAccentLink("popover-all-services", locales.TrayPopoverAllServices(), func() {
					if fn := latestActions().OnOpenPorts; fn != nil {
						fn()
					}
				})
			})
			ui.Box().Style(style.Grow(1), style.MinWidth(0), style.Height(1))
			ui.Show(func() bool { return updateVer.Get() != "" }, func() {
				popoverAccentLink("popover-update", func() string { return locales.AppUpdateAvailable(updateVer.Get()) }, func() {
					if fn := latestActions().OnCheckAppUpdate; fn != nil {
						fn()
					}
				})
			}, func() {
				clipped(locales.TrayPopoverRightClickHint()).Style(style.FontSize(11), style.TextColor(pal.TextFaint), style.MinWidth(0))
			})
		})
	})
}

func (a *App) popoverMCPProposalBanner(readActions, latestActions func() TrayPopoverActions) {
	hasProposal := ui.NewMemo(func() bool {
		a.readOps()
		a.readTray()
		return a.PendingMCPProposal != nil
	})
	hasOpen := ui.NewMemo(func() bool {
		act := readActions()
		return act.OnOpenMCPProposal != nil || act.OnOpenHearth != nil
	})
	ui.Show(hasProposal, func() {
		ui.Row().Key("popover-mcp-proposal").Style(
			style.Gap(8), style.Padding(9, 12), style.Radius(10), style.Align(style.Center),
			style.Background(pal.AccentSoft), style.BorderWidth(1), style.BorderColor(style.Palette.Accent.Alpha(0.3)),
		).Children(func() {
			ui.Box().Style(
				style.Width(26), style.Height(26), style.Radius(7), style.Align(style.Center), style.Justify(style.Center),
				style.NoShrink(true), style.Background(style.Palette.Background), style.BorderWidth(1),
				style.BorderColor(style.Palette.Accent.Alpha(0.25)),
			).Children(func() {
				ui.Icon(Icon("sparkles")).Style(style.Width(13), style.Height(13), style.TextColor(style.Palette.Accent))
			})
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(1)).Children(func() {
				clipped(func() string {
					a.readOps()
					a.readTray()
					if a.PendingMCPProposal == nil {
						return ""
					}
					return locales.TrayMcpProposalTitle(cmp.Or(a.PendingMCPProposal.Client, "AI"))
				}).Style(style.FontSize(12), style.FontWeight(600), style.TextColor(pal.AccentInk))
				clipped(func() string {
					a.readOps()
					a.readTray()
					p := a.PendingMCPProposal
					if p == nil {
						return ""
					}
					sub := p.Tool
					if p.Target != "" {
						sub += " · " + p.Target
					}
					return sub
				}).Style(style.Font(FontMono), style.FontSize(10.5), style.TextColor(style.Palette.TextMuted))
			})
			ui.Show(hasOpen, func() {
				ui.PrimaryButton(locales.TrayMcpProposalOpen()).Key("popover-mcp-open").Style(style.Height(26), style.NoShrink(true)).OnClick(func() {
					act := latestActions()
					if act.OnOpenMCPProposal != nil {
						act.OnOpenMCPProposal()
					} else if act.OnOpenHearth != nil {
						act.OnOpenHearth()
					}
				})
			})
		})
	})
}

func (a *App) popoverAgentsSection(readActions, latestActions func() TrayPopoverActions) {
	sessionCount := ui.NewMemo(func() int {
		a.readAI()
		a.readTray()
		return len(a.RadarSessions)
	})
	waitingCount := ui.NewMemo(func() int {
		a.readAI()
		a.readTray()
		return a.WaitingAgentsCount()
	})
	hasOpenAgents := ui.NewMemo(func() bool { return readActions().OnOpenAgents != nil })

	ui.Column().Key("popover-sec-agents").
		Style(style.Radius(10), style.Overflow(style.Clip), style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(pal.Divider)).
		Children(func() {
			ui.Row().Style(style.Gap(6), style.Padding(9, 12, 6, 12), style.Align(style.Center)).Children(func() {
				ui.Text(func() string {
					return strings.ToUpper(locales.TrayAgentsSection()) + " · " + strconv.Itoa(sessionCount.Get())
				}).Style(style.FontSize(10.5), style.FontWeight(600), style.TextColor(pal.TextFaint), style.SingleLine(true)).ContentTransition(numericTransition)
				ui.Show(func() bool { return waitingCount.Get() > 0 }, func() {
					ui.Row().Style(style.Gap(5), style.Padding(2, 6), style.Radius(6), style.Align(style.Center), style.Background(pal.WarningSoft), style.NoShrink(true)).Children(func() {
						ui.Box().Style(style.Width(5), style.Height(5), style.Radius(2.5), style.Background(style.Palette.Warning))
						ui.Text(func() string { return locales.TrayAgentsWaiting(waitingCount.Get()) }).
							Style(style.FontSize(11), style.TextColor(pal.WarningText), style.SingleLine(true)).ContentTransition(numericTransition)
					})
				})
				ui.Box().Style(style.Grow(1), style.MinWidth(0), style.Height(1))
				ui.Show(hasOpenAgents, func() {
					popoverAccentLink("popover-open-agents", locales.TrayAgentsLink(), func() {
						if fn := latestActions().OnOpenAgents; fn != nil {
							fn()
						}
					})
				})
			})

			ui.Dynamic(func() {
				act := readActions()
				limit := min(len(a.RadarSessions), 6)
				seenKeys := map[string]int{}
				for i := range limit {
					s := a.RadarSessions[i]
					baseKey := radarSessionKey(s)
					seenKeys[baseKey]++
					key := baseKey
					if seenKeys[baseKey] > 1 {
						key += "#" + strconv.Itoa(seenKeys[baseKey])
					}
					projLabel, _ := a.radarSessionProject(s)
					title := agentTitle(s.Agent)
					if projLabel != "" {
						title += " · " + projLabel
					}
					var meta []string
					if s.Branch != "" {
						meta = append(meta, s.Branch)
					}
					if !s.UpdatedAt.IsZero() {
						meta = append(meta, ago(s.UpdatedAt))
					}
					if s.CostUSD > 0 {
						meta = append(meta, usageAxisCost(s.CostUSD))
					}

					row := ui.Row().Key("pop-agent:"+key).Style(
						style.Gap(8), style.Padding(8, 12), style.Align(style.Center),
						style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0),
						colorFade,
					)
					if s.Status == inventory.AgentStatusWaiting {
						row.Style(style.Background(pal.WarningSoft.Alpha(0.45)))
					}
					row.Children(func() {
						agentTile(s.Agent, 24)
						ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(1)).Children(func() {
							clipped(title).Style(style.FontSize(12.5), style.FontWeight(500), style.TextColor(style.Palette.Text))
							if len(meta) > 0 {
								clipped(strings.Join(meta, " · ")).Style(style.Font(FontMono), style.FontSize(10.5), style.TextColor(style.Palette.TextMuted))
							}
						})
						radarStatusChip(s.Status)
						if s.Cwd != "" && (act.OnOpenAgentTerminal != nil || a.OpenTerminalInDir != nil) {
							dir := s.Cwd
							subtleSquareIconButton("pop-agent-term:"+key, "terminal", locales.ProjectOpenTerminal(), 26, func() {
								cur := latestActions()
								if cur.OnOpenAgentTerminal != nil {
									cur.OnOpenAgentTerminal(dir)
								} else if a.OpenTerminalInDir != nil {
									a.OpenTerminalInDir(dir, nil)
								}
							})
						}
					})
				}
			})
		})
}

func popoverPressureColor(p sysmon.MemoryPressure) style.Color {
	switch p {
	case sysmon.PressureWarning:
		return style.Palette.Warning
	case sysmon.PressureCritical:
		return style.Palette.Danger
	default:
		return style.Palette.Success
	}
}

func popoverCoreCapsuleColor(core sysmon.CoreUsage) style.Color {
	if core.Percent >= 90 {
		return style.Palette.Danger
	}
	if core.Kind == sysmon.CoreEfficiency {
		return Accent.Alpha(0.52)
	}
	return Accent
}

func popoverMiniBar(pct func() float64, color func() style.Color, h float32) {
	r := h / 2
	hasFill := ui.NewMemo(func() bool { return clampPct(pct()) > 0.1 })
	ui.Row().Style(style.Height(h), style.Radius(r), style.Overflow(style.Clip), style.Background(pal.Muted)).Children(func() {
		ui.Show(hasFill, func() {
			ui.Box().Style(
				style.Width(func() style.Length {
					return style.Percent(float32(clampPct(pct())))
				}),
				style.MinWidth(h),
				style.Height(h),
				style.Radius(r),
				style.Background(color),
				barMotion,
			)
		})
	})
}

func (a *App) popoverResourcesSection(readActions, latestActions func() TrayPopoverActions) {
	readRes := func() *sysmon.Snapshot {
		act := readActions()
		if act.Resources != nil {
			return act.Resources
		}
		return a.Resources
	}
	headerText := ui.NewMemo(func() string {
		snap := readRes()
		text := strings.ToUpper(locales.TrayPopoverResourcesHeader())
		if snap != nil && len(snap.CPU.Cores) > 0 {
			text += " · " + strings.ToUpper(locales.ResourcesCoresCount(len(snap.CPU.Cores)))
		}
		return text
	})
	hasOpenRes := ui.NewMemo(func() bool { return readActions().OnOpenResources != nil })
	hasSnap := ui.NewMemo(func() bool { return readRes() != nil })

	ui.Column().Key("popover-sec-resources").
		Style(style.Radius(10), style.Overflow(style.Clip), style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(pal.Divider), style.Padding(10, 12, 12, 12), style.Gap(8)).
		Children(func() {
			ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				ui.Text(headerText).Style(style.FontSize(10.5), style.FontWeight(600), style.TextColor(pal.TextFaint), style.SingleLine(true))
				ui.Box().Style(style.Grow(1), style.MinWidth(0), style.Height(1))
				ui.Show(hasOpenRes, func() {
					popoverAccentLink("popover-open-resources", locales.TrayPopoverResourcesLink(), func() {
						if fn := latestActions().OnOpenResources; fn != nil {
							fn()
						}
					})
				})
			})

			ui.Show(hasSnap, func() {
				cpuTotal := ui.NewMemo(func() string {
					snap := readRes()
					if snap == nil {
						return "0%"
					}
					return fmt.Sprintf("%.0f%%", math.Round(snap.CPU.Total))
				})
				cpuMeta := ui.NewMemo(func() string {
					snap := readRes()
					if snap == nil {
						return ""
					}
					if snap.CPU.HasHybrid {
						return fmt.Sprintf("P %.0f%% · E %.0f%%", math.Round(snap.CPU.PerfPercent), math.Round(snap.CPU.EffPercent))
					}
					return locales.TrayPopoverCpuUser(strconv.Itoa(int(math.Round(snap.CPU.User)))) + " · " + locales.TrayPopoverCpuSys(strconv.Itoa(int(math.Round(snap.CPU.System))))
				})
				memPressure := ui.NewMemo(func() sysmon.MemoryPressure {
					if snap := readRes(); snap != nil {
						return snap.Memory.Pressure
					}
					return sysmon.PressureNormal
				})
				memVal := ui.NewMemo(func() string {
					snap := readRes()
					if snap == nil {
						return "—"
					}
					return fmt.Sprintf("%s/%s", compactMemNum(snap.Memory.Used), formatResourcesMem(snap.Memory.Total))
				})
				diskRight := ui.NewMemo(func() string {
					snap := readRes()
					if snap == nil || snap.Disk.Total == 0 {
						return "—"
					}
					return locales.TrayPopoverDiskFree(formatResourcesDisk(snap.Disk.Free))
				})

				// Two side-by-side rounded 10px cards: [CPU + adaptive core capsules] | [Memory + Disk].
				ui.Row().Style(style.Gap(8), style.Align(style.Stretch)).Children(func() {
					// Left card: CPU + adaptive cores.
					ui.Column().Key("popover-res-cpu").Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Padding(8, 10), style.Gap(5), style.Radius(10), style.Background(pal.RowHover), style.BorderWidth(1), style.BorderColor(pal.Line)).Children(func() {
						ui.Column().Style(style.Gap(2)).Children(func() {
							ui.Row().Style(style.Gap(5), style.Align(style.Center)).Children(func() {
								ui.Box().Style(
									style.Width(6), style.Height(6), style.Radius(3), style.NoShrink(true),
									style.Background(func() style.Color {
										if snap := readRes(); snap != nil && snap.CPU.Total >= 90 {
											return style.Palette.Danger
										}
										return Accent
									}),
									colorFade,
								)
								ui.Text(locales.ResourcesKpiCpu()).Style(style.FontSize(11.5), style.FontWeight(500), style.TextColor(style.Palette.Text), style.NoShrink(true), style.SingleLine(true))
								ui.Box().Style(style.Grow(1), style.MinWidth(0), style.Height(1))
								ui.Text(cpuTotal).
									Style(style.Font(FontMono), style.FontSize(12.5), style.FontWeight(600), style.TextColor(style.Palette.Text), style.MinWidth(32), style.TextAlign(style.End), style.NoShrink(true), style.SingleLine(true)).
									ContentTransition(numericTransition)
							})
							clipped(cpuMeta).Style(style.Font(FontMono), style.FontSize(9.5), style.TextColor(pal.TextFaint)).ContentTransition(numericTransition)
						})
						popoverCoreCapsules(readRes)
					})

					// Right card: Memory + Disk stacked with subtle divider.
					ui.Column().Key("popover-res-mem-disk").Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Padding(8, 10), style.Gap(7), style.Radius(10), style.Background(pal.RowHover), style.BorderWidth(1), style.BorderColor(pal.Line)).Children(func() {
						// Memory row + bar.
						ui.Column().Style(style.Gap(4)).Children(func() {
							ui.Row().Style(style.Gap(5), style.Align(style.Center)).Children(func() {
								ui.Text(locales.ResourcesKpiMemory()).Style(style.FontSize(11.5), style.FontWeight(500), style.TextColor(style.Palette.Text), style.NoShrink(true), style.SingleLine(true))
								ui.Box().Style(
									style.Padding(1, 5), style.Radius(5), style.NoShrink(true),
									style.Background(func() style.Color {
										bg, _ := resourcesPressurePillColors(pal, memPressure.Get())
										return bg
									}),
									colorFade,
								).Children(func() {
									ui.Text(func() string {
										return resourcesPressureLabel(memPressure.Get())
									}).Style(
										style.FontSize(9.5), style.FontWeight(500), style.SingleLine(true),
										style.TextColor(func() style.Color {
											_, fg := resourcesPressurePillColors(pal, memPressure.Get())
											return fg
										}),
									)
								})
								ui.Box().Style(style.Grow(1), style.MinWidth(0), style.Height(1))
								ui.Text(memVal).Style(style.Font(FontMono), style.FontSize(10.5), style.FontWeight(500), style.TextColor(style.Palette.Text), style.NoShrink(true), style.SingleLine(true)).
									ContentTransition(numericTransition)
							})
							popoverMiniBar(
								func() float64 {
									if snap := readRes(); snap != nil {
										return snap.Memory.UsedPercent
									}
									return 0
								},
								func() style.Color { return popoverPressureColor(memPressure.Get()) },
								5,
							)
						})

						ui.Box().Style(style.Height(1), style.Background(pal.Line))

						// Disk row + bar.
						ui.Column().Style(style.Gap(4)).Children(func() {
							ui.Row().Style(style.Gap(5), style.Align(style.Center)).Children(func() {
								ui.Text(locales.ResourcesKpiDisk()).Style(style.FontSize(11.5), style.FontWeight(500), style.TextColor(style.Palette.Text), style.NoShrink(true), style.SingleLine(true))
								ui.Box().Style(style.Grow(1), style.MinWidth(0), style.Height(1))
								clipped(diskRight).Style(style.Font(FontMono), style.FontSize(10.5), style.FontWeight(500), style.TextColor(style.Palette.Text)).
									ContentTransition(numericTransition)
							})
							popoverMiniBar(
								func() float64 {
									if snap := readRes(); snap != nil {
										return snap.Disk.UsedPercent
									}
									return 0
								},
								func() style.Color {
									if snap := readRes(); snap != nil {
										return popoverPressureColor(resourcesDiskPressure(snap.Disk.UsedPercent))
									}
									return style.Palette.Success
								},
								5,
							)
						})
					})
				})
			}, func() {
				ui.Row().Key("popover-res-loading").Style(style.Padding(6, 10), style.Radius(8), style.Background(pal.RowHover), style.BorderWidth(1), style.BorderColor(pal.Line), style.Gap(8), style.Align(style.Center)).Children(func() {
					ui.Icon(Icon("activity")).Style(style.Width(13), style.Height(13), style.TextColor(pal.TextFaint))
					ui.Text(locales.ResourcesLoading()).Style(style.FontSize(11.5), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
				})
			})
		})
}

// popoverCoreCapsules renders adaptive compact per-core capsules inside the tray
// popover CPU card. Machines with >16 logical cores are aggregated into 16
// equal buckets so capsules remain legible and never overflow the card width.
func popoverCoreCapsules(readRes func() *sysmon.Snapshot) {
	bucketCount := ui.NewMemo(func() int {
		snap := readRes()
		if snap == nil {
			return 0
		}
		return len(bucketPopoverCores(snap.CPU.Cores, 16))
	})
	ui.DynamicOn(bucketCount.Get, func(n int) {
		if n == 0 {
			ui.Box().Style(style.Height(26), style.Radius(4), style.Background(pal.Muted))
			return
		}
		gap := float32(3)
		radius := float32(4)
		if n > 12 {
			gap = 2
			radius = 3
		}
		ui.Row().Key("popover-cores-row").Style(style.Gap(gap), style.Height(26), style.Align(style.Stretch)).Children(func() {
			for i := range n {
				idx := i
				var box ui.Element
				ui.Box().Key("pop-core-"+strconv.Itoa(idx)).Ref(&box).Style(
					style.Grow(1), style.Basis(0), style.MinWidth(0), style.Height(26),
					style.Radius(radius), style.Overflow(style.Clip), style.Background(pal.Muted),
				).Tooltip(func() string {
					snap := readRes()
					if snap == nil {
						return ""
					}
					buckets := bucketPopoverCores(snap.CPU.Cores, 16)
					if idx >= len(buckets) {
						return ""
					}
					b := buckets[idx]
					return fmt.Sprintf("%s: %.0f%%", b.Label, math.Round(clampPct(b.Percent)))
				}).Draw(func(p *ui.Painter, r ui.Rect) {
					snap := ui.Untrack(readRes)
					if snap == nil || r.W <= 0 || r.H <= 0 {
						return
					}
					buckets := bucketPopoverCores(snap.CPU.Cores, 16)
					if idx >= len(buckets) {
						return
					}
					b := buckets[idx]
					pct := clampPct(b.Percent)
					if pct <= 0.1 {
						return
					}
					h := float32(pct/100.0) * r.H
					if h < 3 {
						h = 3
					}
					if h > r.H {
						h = r.H
					}
					p.Fill(ui.Rect{X: r.X, Y: r.Y + r.H - h, W: r.W, H: h}, popoverCoreCapsuleColor(b), min(radius, h/2))
				})
				ui.Effect(func() {
					_ = readRes()
					if box.Valid() {
						box.Repaint()
					}
				})
			}
		})
	})
}

func bucketPopoverCores(cores []sysmon.CoreUsage, maxBuckets int) []sysmon.CoreUsage {
	if len(cores) <= maxBuckets || maxBuckets <= 0 {
		return cores
	}
	out := make([]sysmon.CoreUsage, 0, maxBuckets)
	for i := range maxBuckets {
		start := i * len(cores) / maxBuckets
		end := (i + 1) * len(cores) / maxBuckets
		if end <= start {
			end = start + 1
		}
		if end > len(cores) {
			end = len(cores)
		}
		var sum float64
		allEff := true
		for _, c := range cores[start:end] {
			sum += c.Percent
			if c.Kind != sysmon.CoreEfficiency {
				allEff = false
			}
		}
		kind := sysmon.CorePerformance
		if allEff {
			kind = sysmon.CoreEfficiency
		}
		label := cores[start].Label
		if end-1 > start {
			label = cores[start].Label + "-" + cores[end-1].Label
		}
		out = append(out, sysmon.CoreUsage{
			Index:   i,
			Label:   label,
			Kind:    kind,
			Percent: sum / float64(end-start),
		})
	}
	return out
}

func compactMemNum(b uint64) string {
	const gib = 1024 * 1024 * 1024
	if b >= gib {
		v := float64(b) / float64(gib)
		if v >= 100 || math.Abs(v-math.Round(v)) < 0.05 {
			return fmt.Sprintf("%.0f", v)
		}
		return formatDecimal(v, 1)
	}
	return formatResourcesMem(b)
}

func (a *App) popoverServicesSection(readActions, latestActions func() TrayPopoverActions, compactEmpty bool) {
	ui.Column().Key("popover-sec-services").
		Style(style.Radius(10), style.Overflow(style.Clip), style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(pal.Divider)).
		Children(func() {
			ui.Dynamic(func() {
				act := readActions()
				services := a.collectPopoverServices(pal, act)
				if len(a.ActiveTunnels) > 0 {
					for _, tun := range a.ActiveTunnels {
						a.popoverTunnelStrip(tun)
					}
				}
				wsRendered := a.popoverWorkspacesBlock(latestActions)
				if len(services) > 0 {
					header := ui.Row().Style(style.Gap(8), style.Padding(10, 12, 6, 12), style.Align(style.Center))
					if wsRendered > 0 {
						header.Style(style.BorderWidth(1, 0, 0, 0), style.BorderColor(pal.Line))
					}
					header.Children(func() {
						ui.Text(strings.ToUpper(locales.TrayPopoverRunningNow())+" · "+strconv.Itoa(len(services))).
							Style(style.FontSize(10.5), style.FontWeight(600), style.TextColor(pal.TextFaint), style.SingleLine(true))
						ui.Box().Style(style.Grow(1), style.MinWidth(0), style.Height(1))
						ui.Text(locales.TrayPopoverRunningHint()).Style(style.FontSize(11), style.TextColor(pal.TextFaint), style.SingleLine(true))
					})

					for _, item := range services {
						a.popoverServiceRow(item)
					}
					return
				}
				if wsRendered > 0 {
					return
				}
				if compactEmpty {
					ui.Row().Key("popover-empty-compact").Style(style.Padding(10, 12), style.Gap(8), style.Align(style.Center)).Children(func() {
						ui.Icon(Icon("layers")).Style(style.Width(14), style.Height(14), style.TextColor(pal.TextFaint))
						ui.Text(locales.TrayPopoverEmpty()).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
					})
					return
				}
				ui.Column().Key("popover-empty").Style(style.Padding(28, 24), style.Align(style.Center), style.Justify(style.Center), style.Gap(6)).Children(func() {
					ui.Icon(Icon("layers")).Style(style.Width(22), style.Height(22), style.TextColor(pal.TextFaint))
					ui.Text(locales.TrayPopoverEmpty()).Style(style.FontSize(13), style.FontWeight(500), style.TextAlign(style.Center))
					ui.Text(locales.TrayPopoverEmptyBody()).Style(style.FontSize(11.5), style.TextColor(style.Palette.TextMuted), style.TextAlign(style.Center))
				})
			})
		})
}

func (a *App) popoverWorkspacesBlock(latestActions func() TrayPopoverActions) int {
	c := ui.Current()
	type wsEntry struct {
		ws     store.ProjectWorkspace
		proj   projects.Project
		hasP   bool
		active bool
	}
	var activeEntries, stoppedEntries []wsEntry
	for _, ws := range a.ProjectWorkspaces {
		if ws.Empty() {
			continue
		}
		proj, hasP := a.projectByDir(ws.ProjectPath)
		active := false
		if hasP {
			active = a.workspaceActive(proj)
		} else {
			st := a.workspaceRunState(ws.ProjectPath)
			active = st.Phase == ops.WorkspaceRunning || st.Phase == ops.WorkspaceStarting
		}
		e := wsEntry{ws: ws, proj: proj, hasP: hasP, active: active}
		if active {
			activeEntries = append(activeEntries, e)
		} else {
			stoppedEntries = append(stoppedEntries, e)
		}
	}
	entries := append(activeEntries, stoppedEntries...)
	if len(entries) == 0 {
		return 0
	}

	ui.Column().Key("popover-workspaces").Style(style.Padding(10, 16, 10, 16), style.Gap(6)).Children(func() {
		ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
			ui.Text(strings.ToUpper(locales.WorkspaceTraySection())+" · "+strconv.Itoa(len(entries))).
				Style(style.FontSize(10.5), style.FontWeight(600), style.TextColor(pal.TextFaint), style.SingleLine(true))
			ui.Box().Style(style.Grow(1), style.MinWidth(0), style.Height(1))
		})
		for _, e := range entries {
			ws := e.ws
			dir := ws.ProjectPath
			name := filepath.Base(dir)
			st := a.workspaceRunState(dir)
			busy := st.Phase == ops.WorkspaceStarting || st.Phase == ops.WorkspaceStopping
			rowKey := "pop-ws:" + store.ProjectPathKey(dir)

			var openURL string
			if e.active && a.LocalProxyStatus.Running {
				if route, ok := a.ProjectDomainRoute(dir); ok && route.Enabled {
					openURL = a.LocalDomainURLForRoute(route)
				}
			}

			var sub string
			switch st.Phase {
			case ops.WorkspaceStarting:
				sub = locales.WorkspaceStarting()
			case ops.WorkspaceStopping:
				sub = locales.WorkspaceStopping()
			default:
				if e.active {
					done := ws.StepCount()
					if e.hasP {
						if d, _ := a.workspaceProgress(e.proj, ws); d > 0 {
							done = d
						}
					}
					sub = locales.WorkspaceTrayRunning(done)
				} else {
					sub = locales.WorkspaceTrayStopped(ws.StepCount())
				}
			}

			rowBg := pal.RowHover
			dot := pal.TextFaint
			if e.active {
				rowBg = pal.SuccessSoft
				dot = style.Palette.Success
			}
			ui.Row().Key(rowKey).Style(
				style.Gap(8), style.Padding(7, 10), style.Radius(9), style.Align(style.Center),
				style.BorderWidth(1), style.BorderColor(pal.Line), style.Background(rowBg),
				colorFade,
			).Children(func() {
				ui.Box().Style(style.Width(7), style.Height(7), style.Radius(4), style.Background(dot), style.NoShrink(true))
				ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(1)).Children(func() {
					clipped(name).Style(style.FontSize(12.5), style.FontWeight(500), style.TextColor(style.Palette.Text))
					clipped(sub).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
				})
				ui.Row().Style(style.Gap(4), style.Align(style.Center), style.NoShrink(true)).Children(func() {
					if openURL != "" {
						u := openURL
						subtleSquareIconButton(rowKey+":open", "external-link", locales.PortsOpenBrowser(), 26, func() {
							c.OpenURL(u)
						})
					}
					if e.active {
						stopLabel := locales.WorkspaceStop()
						stopFn := func() {
							if busy {
								return
							}
							act := latestActions()
							if act.OnStopWorkspace != nil {
								act.OnStopWorkspace(dir)
							} else if a.StopWorkspace != nil {
								a.StopWorkspace(dir)
							}
						}
						dangerIconButton(rowKey+":stop", "square", stopLabel, 26, stopFn)
					} else {
						startLabel := locales.WorkspaceStart()
						startFn := func() {
							if busy {
								return
							}
							act := latestActions()
							if act.OnStartWorkspace != nil {
								act.OnStartWorkspace(dir)
							} else if a.StartWorkspace != nil {
								a.StartWorkspace(dir)
							}
						}
						subtleSquareIconButton(rowKey+":start", "play", startLabel, 26, startFn)
					}
				})
			})
		}
	})
	return len(entries)
}

// popoverTunnelStrip renders a single slim amber strip for an active public
// tunnel in the tray popover so internet exposure stays visible without adding
// clutter when no tunnel is running.
func (a *App) popoverTunnelStrip(tun tunnel.Tunnel) {
	c := ui.Current()
	ui.Row().Key("pop-tun:"+tun.ID).Style(style.Gap(6), style.Padding(7, 16), style.Align(style.Center), style.Background(pal.WarningSoft), style.BorderColor(pal.Line), style.BorderWidth(0, 0, 1, 0)).Children(func() {
		chip(style.Palette.Warning, style.Palette.Background, pal.WarningText, locales.TunnelPublicBadge()).Style(style.NoShrink(true))
		label := locales.TunnelStarting()
		if tun.PublicURL != "" {
			label = strings.TrimPrefix(tun.PublicURL, "https://")
		} else if tun.Error != "" {
			label = tun.Error
		}
		clippedTip(label, FontMono, 11, 0).Style(style.Grow(1), style.MinWidth(0), style.TextColor(style.Palette.Text))
		if tun.PublicURL != "" {
			u := tun.PublicURL
			subtleSquareIconButton("pop-tun-copy:"+tun.ID, "copy", locales.LocalDomainCopy(), 24, func() {
				c.WriteClipboard(u)
				c.Toast(locales.LocalDomainCopied())
			})
		}
		if a.StopTunnel != nil {
			id := tun.ID
			dangerIconButton("pop-tun-stop:"+tun.ID, "square", locales.TunnelStopBtn(), 24, func() {
				a.StopTunnel(id)
			})
		}
	})
}

type popoverQuotaWinGroup struct {
	name    string
	windows []aiquota.QuotaWindow
}

func popoverQuotaGroups(windows []aiquota.QuotaWindow) []popoverQuotaWinGroup {
	if len(windows) < 3 {
		return nil
	}
	var groups []popoverQuotaWinGroup
	byName := map[string]int{}
	for _, w := range windows {
		gn := w.Group
		if gn == "" {
			gn = w.Model
		}
		if idx, ok := byName[gn]; ok {
			groups[idx].windows = append(groups[idx].windows, w)
		} else {
			byName[gn] = len(groups)
			groups = append(groups, popoverQuotaWinGroup{name: gn, windows: []aiquota.QuotaWindow{w}})
		}
	}
	// If everything landed in 1 group with >2 windows, split in chunks of 2.
	if len(groups) == 1 && len(groups[0].windows) > 2 {
		ws := groups[0].windows
		groups = nil
		for i := 0; i < len(ws); i += 2 {
			end := min(i+2, len(ws))
			groups = append(groups, popoverQuotaWinGroup{windows: ws[i:end]})
		}
	}
	return groups
}

func popoverQuotaBarColors(w aiquota.QuotaWindow, now time.Time) (bar, text style.Color) {
	pace := w.PaceStatus(now)
	switch {
	case w.IsRunningLow(now) || w.IsExhausted(now):
		return style.Palette.Danger, pal.DangerText
	case w.IsWarning(now) || pace == aiquota.PaceFast:
		return style.Palette.Warning, pal.WarningText
	default:
		return style.Palette.Success, style.Palette.Text
	}
}

func popoverQuotaProgressBar(left, expectedLeft func() float64, showTick func() bool, fillColor func() style.Color, height float32) {
	radius := height / 2
	hasFill := ui.NewMemo(func() bool { return left() > 0 })
	hasTick := ui.NewMemo(func() bool {
		if !showTick() {
			return false
		}
		e := expectedLeft()
		return e > 2 && e < 98
	})
	ui.Row().Style(style.Height(height), style.Radius(radius), style.Background(pal.Line)).Children(func() {
		ui.Show(hasFill, func() {
			ui.Box().Style(
				style.Width(func() style.Length {
					return style.Percent(float32(clampPct(left())))
				}),
				style.Height(height),
				style.Radius(radius),
				style.Background(fillColor),
				barMotion,
			)
		})
		ui.Show(hasTick, func() {
			ui.Box().Style(
				style.Position(style.Absolute),
				style.Left(func() style.Length {
					return style.Percent(float32(clampPct(expectedLeft())))
				}),
				style.Top(-2),
				style.Width(2),
				style.Height(height+4),
				style.Radius(1),
				style.Background(style.Palette.TextMuted),
			)
		})
	})
}

func (a *App) popoverQuotasSection(readActions, latestActions func() TrayPopoverActions) {
	c := ui.Current()
	readQuotas := func() []aiquota.ProviderQuota {
		act := readActions()
		quotaSnap := act.Quotas
		if quotaSnap == nil {
			quotaSnap = a.Quotas
		}
		return a.trayVisibleQuotas(quotaSnap)
	}
	quotaCount := ui.NewMemo(func() int { return len(readQuotas()) })
	hasOpenQuotas := ui.NewMemo(func() bool { return readActions().OnOpenQuotas != nil })
	layoutKey := ui.NewMemo(func() string {
		now := c.Now()
		quotas := readQuotas()
		var sb strings.Builder
		for _, pq := range quotas {
			windows := aiquota.NormalizeWindows(pq.Windows)
			groups := popoverQuotaGroups(windows)
			sb.WriteString(string(pq.Provider))
			sb.WriteByte(':')
			if pq.IsStale(now) {
				sb.WriteByte('s')
			}
			if pq.TokenExpired {
				sb.WriteByte('e')
			}
			sb.WriteString(strconv.Itoa(len(windows)))
			if len(groups) >= 2 {
				sb.WriteByte('g')
				limit := min(len(groups), 2)
				for gi := range limit {
					sb.WriteByte('/')
					sb.WriteString(groups[gi].name)
					sb.WriteByte('#')
					sb.WriteString(strconv.Itoa(min(len(groups[gi].windows), 2)))
				}
			}
			sb.WriteByte(';')
		}
		return sb.String()
	})

	ui.Column().Key("popover-sec-quotas").
		Style(style.Radius(10), style.Overflow(style.Clip), style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(pal.Divider)).
		Children(func() {
			ui.Row().Style(style.Gap(8), style.Padding(9, 12, 6, 12), style.Align(style.Center)).Children(func() {
				ui.Text(func() string {
					return strings.ToUpper(locales.TrayPopoverQuotasHeader()) + " · " + strconv.Itoa(quotaCount.Get())
				}).Style(style.FontSize(10.5), style.FontWeight(600), style.TextColor(pal.TextFaint), style.SingleLine(true)).ContentTransition(numericTransition)
				ui.Box().Style(style.Grow(1), style.MinWidth(0), style.Height(1))
				ui.Show(hasOpenQuotas, func() {
					popoverAccentLink("popover-all-quotas", locales.TrayPopoverAllQuotas(), func() {
						if fn := latestActions().OnOpenQuotas; fn != nil {
							fn()
						}
					})
				})
			})

			ui.DynamicOn(layoutKey.Get, func(_ string) {
				now := c.Now()
				quotas := ui.Untrack(readQuotas)
				for _, pq := range quotas {
					provID := pq.Provider
					readProvider := func() (aiquota.ProviderQuota, bool) {
						for _, cur := range readQuotas() {
							if cur.Provider == provID {
								return cur, true
							}
						}
						return aiquota.ProviderQuota{}, false
					}
					popoverQuotaRow(pq, readProvider, func() {
						if fn := latestActions().OnOpenQuotas; fn != nil {
							fn()
						}
					}, now)
				}
			})
		})
}

func popoverQuotaRow(pq aiquota.ProviderQuota, readProvider func() (aiquota.ProviderQuota, bool), onOpen func(), now time.Time) {
	c := ui.Current()
	info := aiquota.LookupProvider(pq.Provider)
	windows := aiquota.NormalizeWindows(pq.Windows)
	stale := pq.IsStale(now)
	groups := popoverQuotaGroups(windows)

	row := ui.ButtonBase().Key("pop-quota-"+string(pq.Provider)).Group().Style(
		style.Direction(style.Horizontal), style.Padding(9, 12), style.Gap(10), style.Align(style.Center),
		style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0),
		style.Hover(style.Background(pal.RowHover)),
		colorFade,
	).Label(pq.Name)
	if stale {
		if pq.TokenExpired {
			row.Tooltip(locales.QuotasStatusExpired())
		} else {
			row.Tooltip(locales.QuotasStaleBadge())
		}
	}
	if onOpen != nil {
		row.OnClick(onOpen)
	}

	row.Children(func() {
		if len(groups) >= 2 {
			// Compact 2-line layout matching Sketch 158 (Antigravity row).
			ui.Column().Style(style.Width(104), style.NoShrink(true), style.Gap(3)).Children(func() {
				ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
					quotaProviderLogo(pq.Provider, 15)
					ui.Text(info.ShortName).Style(style.FontSize(12.5), style.FontWeight(500), style.SingleLine(true))
				})
				if stale {
					ui.Text(locales.QuotasStaleBadge()).
						Style(style.FontSize(10.5), style.FontWeight(500), style.TextColor(pal.WarningText), style.SingleLine(true))
				} else {
					ui.Text(locales.QuotasGroupWindowsMeta(len(windows), len(groups))).
						Style(style.FontSize(10.5), style.TextColor(pal.TextFaint), style.SingleLine(true))
				}
			})
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(9)).Children(func() {
				limit := min(len(groups), 2)
				for gi := range limit {
					groupIdx := gi
					g := groups[groupIdx]
					ui.Row().Key("g-"+strconv.Itoa(groupIdx)).Style(style.Gap(12), style.Align(style.Center)).Children(func() {
						for wi := 0; wi < min(len(g.windows), 2); wi++ {
							winIdx := wi
							fallbackWin := g.windows[winIdx]
							groupName := g.name
							readWin := func() (aiquota.QuotaWindow, time.Time) {
								tNow := c.Now()
								cur, ok := readProvider()
								if !ok {
									return fallbackWin, tNow
								}
								curGroups := popoverQuotaGroups(aiquota.NormalizeWindows(cur.Windows))
								if groupIdx < len(curGroups) && winIdx < len(curGroups[groupIdx].windows) {
									return curGroups[groupIdx].windows[winIdx], tNow
								}
								return fallbackWin, tNow
							}
							readLabel := func() string {
								w, _ := readWin()
								lbl := quotaShortWindowLabel(w)
								if winIdx == 0 && groupName != "" {
									lbl = groupName + " " + lbl
								}
								return lbl
							}
							popoverQuotaMiniBar("bar-"+strconv.Itoa(groupIdx)+"-"+strconv.Itoa(winIdx), readLabel, readWin)
						}
					})
				}
			})
			return
		}

		// Standard 1-line compact row (1-2 windows).
		if stale {
			ui.Column().Style(style.Width(104), style.NoShrink(true), style.Gap(2)).Children(func() {
				ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
					quotaProviderLogo(pq.Provider, 15)
					ui.Text(info.ShortName).Style(style.FontSize(12.5), style.FontWeight(500), style.SingleLine(true))
				})
				ui.Text(locales.QuotasStaleBadge()).
					Style(style.FontSize(10), style.FontWeight(500), style.TextColor(pal.WarningText), style.SingleLine(true))
			})
		} else {
			ui.Row().Style(style.Width(104), style.NoShrink(true), style.Gap(6), style.Align(style.Center)).Children(func() {
				quotaProviderLogo(pq.Provider, 15)
				ui.Text(info.ShortName).Style(style.FontSize(12.5), style.FontWeight(500), style.SingleLine(true))
			})
		}
		ui.Row().Style(style.Grow(1), style.MinWidth(0), style.Gap(12), style.Align(style.Center)).Children(func() {
			limit := min(len(windows), 2)
			for wi := range limit {
				winIdx := wi
				fallbackWin := windows[winIdx]
				readWin := func() (aiquota.QuotaWindow, time.Time) {
					tNow := c.Now()
					cur, ok := readProvider()
					if !ok {
						return fallbackWin, tNow
					}
					curWins := aiquota.NormalizeWindows(cur.Windows)
					if winIdx < len(curWins) {
						return curWins[winIdx], tNow
					}
					return fallbackWin, tNow
				}
				readLabel := func() string {
					w, _ := readWin()
					return quotaShortWindowLabel(w)
				}
				popoverQuotaMiniBar("bar-"+strconv.Itoa(winIdx), readLabel, readWin)
			}
		})
	})
}

func popoverQuotaMiniBar(key string, readLabel func() string, readWin func() (aiquota.QuotaWindow, time.Time)) {
	valText := ui.NewMemo(func() string {
		w, now := readWin()
		if w.DollarsUsed != nil && w.DollarsLimit != nil && *w.DollarsLimit > 0 {
			return fmt.Sprintf("$%.0f/$%.0f", *w.DollarsUsed, *w.DollarsLimit)
		}
		return fmt.Sprintf("%.0f%%", math.Round(w.EffectiveLeft(now)))
	})
	resetAt := ui.NewMemo(func() string {
		w, now := readWin()
		return formatQuotaResetAt(w.ResetsAt, now)
	})

	ui.Column().Key(key).Style(style.Grow(1), style.MinWidth(0), style.Gap(4)).Children(func() {
		ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
			ui.Row().Style(style.Grow(1), style.MinWidth(0), style.Gap(3), style.Align(style.Center)).Children(func() {
				ui.Text(readLabel).Style(style.FontSize(10.5), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
				ui.Show(func() bool { return resetAt.Get() != "" }, func() {
					ui.Text(func() string { return "· " + resetAt.Get() }).Style(style.FontSize(10), style.TextColor(pal.TextFaint), style.Shrink(1), style.MinWidth(0), style.SingleLine(true))
				})
			})
			ui.Text(valText).Style(
				style.Font(FontMono), style.FontSize(10.5), style.FontWeight(600),
				style.TextColor(func() style.Color {
					w, now := readWin()
					_, pctColor := popoverQuotaBarColors(w, now)
					return pctColor
				}),
				style.NoShrink(true), style.SingleLine(true),
			).ContentTransition(numericTransition)
		})
		popoverQuotaProgressBar(
			func() float64 {
				w, now := readWin()
				return w.EffectiveLeft(now)
			},
			func() float64 {
				w, now := readWin()
				expected, _ := w.TimeLeft(now)
				return expected
			},
			func() bool {
				w, now := readWin()
				_, ok := w.TimeLeft(now)
				return ok
			},
			func() style.Color {
				w, now := readWin()
				barColor, _ := popoverQuotaBarColors(w, now)
				return barColor
			},
			5,
		)
	})
}

func (a *App) popoverContextsSection(readActions, latestActions func() TrayPopoverActions) {
	type ctxLayoutKey struct {
		hasDocker       bool
		hasKube         bool
		hasMCP          bool
		hasColima       bool
		dockerCanSwitch bool
		kubeCanSwitch   bool
		mcpCanSwitch    bool
		hasOpenPicker   bool
		hasOpenDocker   bool
		hasOpenKube     bool
		hasOpenMCP      bool
	}
	mcpProfilesOf := func(act TrayPopoverActions) []store.MCPProfile {
		if len(act.MCPProfiles) > 0 {
			return act.MCPProfiles
		}
		return a.MCPProfiles
	}
	layoutKey := ui.NewMemo(func() ctxLayoutKey {
		act := readActions()
		mcpProfiles := mcpProfilesOf(act)
		onSwitchMCP := act.OnSwitchMCPProfile
		if onSwitchMCP == nil {
			onSwitchMCP = a.SwitchMCPProfile
		}
		return ctxLayoutKey{
			hasDocker:       act.DockerContext != "" || len(act.DockerContexts) > 0,
			hasKube:         act.KubeContext != "" || len(act.KubeContexts) > 0,
			hasMCP:          len(mcpProfiles) > 0,
			hasColima:       act.HasColima,
			dockerCanSwitch: len(act.DockerContexts) > 1 && act.OnSwitchDockerContext != nil && act.DockerOverride == "" && !act.Switching,
			kubeCanSwitch:   len(act.KubeContexts) > 1 && act.OnSwitchKubeContext != nil && !act.Switching,
			mcpCanSwitch:    len(mcpProfiles) > 0 && onSwitchMCP != nil && !act.Switching,
			hasOpenPicker:   act.OnOpenContextPicker != nil,
			hasOpenDocker:   act.OnOpenDocker != nil,
			hasOpenKube:     act.OnOpenKube != nil,
			hasOpenMCP:      act.OnOpenMCP != nil,
		}
	})

	ui.Column().Key("popover-sec-contexts").
		Style(style.Radius(10), style.Overflow(style.Clip), style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(pal.Divider), style.Padding(10, 12), style.Gap(8)).
		Children(func() {
			ui.DynamicOn(layoutKey.Get, func(k ctxLayoutKey) {
				hasContexts := k.hasDocker || k.hasKube || k.hasMCP

				ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
					if hasContexts {
						ui.Text(strings.ToUpper(locales.TrayPopoverContextsOneClick())).
							Style(style.FontSize(10), style.FontWeight(600), style.TextColor(pal.TextFaint), style.SingleLine(true))
					}
					ui.Box().Style(style.Grow(1), style.MinWidth(0), style.Height(1))
					if k.hasColima {
						popoverColimaStatus(readActions, latestActions)
					}
				})

				renderMCPSelect := func() {
					readMCPChoice := func(act TrayPopoverActions) (string, []string, map[string]string, func(string)) {
						profiles := mcpProfilesOf(act)
						activeID := act.ActiveMCPProfile
						if activeID == "" && len(act.MCPProfiles) == 0 {
							activeID = a.ActiveMCPProfile
						}
						allLabel := locales.McpProfileAll()
						curLabel := allLabel
						items := make([]string, 0, len(profiles)+1)
						items = append(items, allLabel)
						nameToID := map[string]string{allLabel: ""}
						for _, p := range profiles {
							items = append(items, p.Name)
							nameToID[p.Name] = p.ID
							if p.ID == activeID {
								curLabel = p.Name
							}
						}
						onSwitch := act.OnSwitchMCPProfile
						if onSwitch == nil {
							onSwitch = a.SwitchMCPProfile
						}
						return curLabel, items, nameToID, onSwitch
					}
					popoverContextSelect(
						"pop-ctx-mcp", &a.popoverMCPProfileBtn, locales.TrayMcpProfileLabel(),
						func() string {
							curLabel, _, _, _ := readMCPChoice(readActions())
							return curLabel
						},
						func() (string, []string, func(string)) {
							curLabel, items, nameToID, onSwitch := readMCPChoice(latestActions())
							var onSelect func(string)
							if onSwitch != nil {
								onSelect = func(choice string) { onSwitch(nameToID[choice]) }
							}
							return curLabel, items, onSelect
						},
						k.mcpCanSwitch,
						func() bool { return readActions().OpenContextPickerKey == "pop-ctx-mcp" },
						k.hasOpenPicker,
						latestActions,
						k.hasOpenMCP,
						func() {
							if fn := latestActions().OnOpenMCP; fn != nil {
								fn()
							}
						},
					)
				}

				if hasContexts {
					if k.hasDocker || k.hasKube {
						ui.Row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
							if k.hasDocker {
								popoverContextSelect(
									"pop-ctx-docker", &a.popoverDockerCtxBtn, "Docker",
									func() string { return cmp.Or(readActions().DockerContext, "—") },
									func() (string, []string, func(string)) {
										act := latestActions()
										return cmp.Or(act.DockerContext, "—"), act.DockerContexts, act.OnSwitchDockerContext
									},
									k.dockerCanSwitch,
									func() bool { return readActions().OpenContextPickerKey == "pop-ctx-docker" },
									k.hasOpenPicker,
									latestActions,
									k.hasOpenDocker,
									func() {
										if fn := latestActions().OnOpenDocker; fn != nil {
											fn()
										}
									},
								)
							}
							if k.hasKube {
								popoverContextSelect(
									"pop-ctx-kube", &a.popoverKubeCtxBtn, "K8s",
									func() string { return cmp.Or(readActions().KubeContext, "—") },
									func() (string, []string, func(string)) {
										act := latestActions()
										return cmp.Or(act.KubeContext, "—"), act.KubeContexts, act.OnSwitchKubeContext
									},
									k.kubeCanSwitch,
									func() bool { return readActions().OpenContextPickerKey == "pop-ctx-kube" },
									k.hasOpenPicker,
									latestActions,
									k.hasOpenKube,
									func() {
										if fn := latestActions().OnOpenKube; fn != nil {
											fn()
										}
									},
								)
							}
							if k.hasMCP && (!k.hasDocker || !k.hasKube) {
								renderMCPSelect()
							}
						})
					}
					if k.hasMCP && ((k.hasDocker && k.hasKube) || (!k.hasDocker && !k.hasKube)) {
						ui.Row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
							renderMCPSelect()
						})
					}
				}
			})
		})
}

func (a *App) collectPopoverServices(pal Palette, act TrayPopoverActions) []popoverServiceItem {
	allPorts := a.portRows()
	var items []popoverServiceItem

	type composeStack struct {
		name string
		dir  string
		cts  []docker.Container
		run  *scriptRun
	}
	var composeStacks []composeStack
	composeIndex := map[string]int{}
	var standaloneCts []docker.Container
	for _, ct := range act.Containers {
		if ct.Compose.Name != "" {
			if idx, ok := composeIndex[ct.Compose.Name]; ok {
				composeStacks[idx].cts = append(composeStacks[idx].cts, ct)
				if composeStacks[idx].dir == "" && ct.Compose.Dir != "" {
					composeStacks[idx].dir = ct.Compose.Dir
				}
			} else {
				composeIndex[ct.Compose.Name] = len(composeStacks)
				composeStacks = append(composeStacks, composeStack{
					name: ct.Compose.Name,
					dir:  ct.Compose.Dir,
					cts:  []docker.Container{ct},
				})
			}
		} else {
			standaloneCts = append(standaloneCts, ct)
		}
	}

	matchComposeStackForScript := func(dir string) int {
		if dir == "" {
			return -1
		}
		cleanDir := filepath.ToSlash(filepath.Clean(dir))
		match := -1
		for i := range composeStacks {
			if composeStacks[i].dir == "" || composeStacks[i].run != nil {
				continue
			}
			stackDir := filepath.ToSlash(filepath.Clean(composeStacks[i].dir))
			if within(stackDir, cleanDir) || within(cleanDir, stackDir) {
				if match >= 0 {
					return -1 // ambiguous: multiple compose stacks under this directory
				}
				match = i
			}
		}
		return match
	}

	// 1. Managed project scripts.
	for _, run := range a.scriptRuns {
		if !run.running {
			continue
		}
		r := run
		matched := a.scriptListeners(r, allPorts)
		if len(matched) == 0 {
			if idx := matchComposeStackForScript(r.dir); idx >= 0 {
				// A portless script wrapper (such as `make dev` running `docker compose up`)
				// belongs to the project's running Compose stack: merge them into one row
				// so the tray does not duplicate the same workload.
				composeStacks[idx].run = r
				continue
			}
		}
		sum := a.summarizeScriptListeners(matched)
		tag := cmp.Or(sum.kind, "Dev")
		title := filepath.Base(r.dir)
		if r.script.Name != "" && !strings.EqualFold(r.script.Name, "dev") {
			title = title + " · " + r.script.Name
		}
		sub := formatCPUAndMem(sum.cpu, sum.memBytes)
		if sub == "" {
			sub = r.script.Source
		}
		if r.stopping {
			sub = locales.ProjectScriptsStopping()
		}
		var openURL string
		if sum.firstHTTPPort != "" {
			openURL = listenerURLFor(sum.firstHTTPPort, sum.firstHTTPAddrs)
		}
		if !sum.suppressedCompanion {
			if portNum, err := strconv.Atoi(cmp.Or(sum.firstHTTPPort, sum.firstPort)); err == nil && portNum > 0 {
				if domURL, domHost, ok := a.LocalDomainForPort(portNum, r.dir); ok {
					if !r.stopping {
						sub = domHost
					}
					if a.LocalProxyStatus.Running && domURL != "" {
						openURL = domURL
					}
				}
			}
		}
		var onLogs func()
		if act.OnOpenLogs != nil {
			onLogs = func() { act.OnOpenLogs(r.dir, r.script.Source, r.script.Name) }
		}
		var onStop func()
		stopLabel := locales.ProjectScriptsStop()
		if !r.stopping {
			onStop = func() { a.stopScript(r) }
		} else {
			stopLabel = locales.ProjectScriptsStopping()
		}
		var extraPorts []string
		for _, p := range sum.ports {
			if sum.firstPort == "" || p != ":"+sum.firstPort {
				extraPorts = append(extraPorts, p)
			}
		}
		items = append(items, popoverServiceItem{
			key:        "run:" + r.key,
			port:       sum.firstPort,
			extraPorts: extraPorts,
			tag:        tag,
			tagBg:      pal.AccentSoft,
			tagFg:      pal.AccentInk,
			title:      title,
			subtitle:   sub,
			openURL:    openURL,
			onLogs:     onLogs,
			logsLabel:  locales.ProjectScriptsLogs(),
			onRestart:  func() { a.restartScript(r) },
			onStop:     onStop,
			stopLabel:  stopLabel,
		})
	}

	// 2. External dev servers (excluding managed script listeners), grouped by
	// PID, ancestor chain, or shared dev runner (e.g. Laravel+Vite, Go+Vite,
	// AdonisJS+HMR) so one project run shows one row with its primary app port.
	var devCandidates []devServerEntry
	for _, row := range allPorts {
		if a.scriptRunForListener(row.DatabaseListener) != nil {
			continue
		}
		cls := a.classifyPortRow(row)
		if cls.Role != inventory.RoleDevServer {
			continue
		}
		devCandidates = append(devCandidates, devServerEntry{row: row, cls: cls})
	}
	devGroups := groupExternalDevServers(devCandidates)
	for _, grp := range devGroups {
		primary, cls, extraPorts, project, cpu, mem, own := summarizeDevServerEntries(grp)
		tag := cmp.Or(cls.Kind, "Dev")
		title := primary.Process
		if project != "" {
			title = filepath.Base(project)
		} else if dirTitle := devServerDirTitle(primary.Dirs, a.Home); dirTitle != "" {
			title = dirTitle
		} else if title == "" {
			title = tag
		}
		sub := formatCPUAndMem(cpu, mem)
		if sub == "" {
			sub = cmp.Or(primary.Process, "localhost")
		}
		suppressed := a.isSuppressedCompanionBundler(project, cls)
		var openURL string
		if a.portHTTPOpenable(project, primary.Port, cls) {
			openURL = listenerURLFor(primary.Port, primary.Addresses)
		}
		if !suppressed {
			if portNum, err := strconv.Atoi(primary.Port); err == nil && portNum > 0 {
				if domURL, domHost, ok := a.LocalDomainForPort(portNum, project); ok {
					sub = domHost
					if a.LocalProxyStatus.Running && domURL != "" {
						openURL = domURL
					}
				}
			}
		}
		var onRestart, onStop func()
		if own && (act.OnStopProcess != nil || act.OnRestartProcess != nil) {
			listener := stopListenerForGroup(primary, grp)
			if act.OnRestartProcess != nil && project != "" {
				if sc, ok := a.externalRestartScript(project, listener); ok {
					dir, script := project, sc
					onRestart = func() { act.OnRestartProcess(listener, dir, script) }
				}
			}
			if act.OnStopProcess != nil {
				onStop = func() { act.OnStopProcess(listener) }
			}
		}
		key := "dev:" + primary.Port + ":" + primary.PID
		if primary.RunnerPID != "" && len(grp) > 1 {
			key = "dev:runner:" + primary.RunnerPID + ":" + primary.Port
		} else if primary.PID != "" {
			key = "dev:pid:" + primary.PID
		}
		items = append(items, popoverServiceItem{
			key:        key,
			port:       primary.Port,
			extraPorts: extraPorts,
			tag:        tag,
			tagBg:      pal.AccentSoft,
			tagFg:      pal.AccentInk,
			title:      title,
			subtitle:   sub,
			openURL:    openURL,
			onRestart:  onRestart,
			onStop:     onStop,
			stopLabel:  locales.PortsStop(),
		})
	}

	// 3. Running Docker containers — group multi-container Compose stacks under
	// a single expandable project row (OrbStack style) so a stack with 5+ services
	// does not spam the popover while keeping every container 1 click away.
	makeContainerItem := func(ct docker.Container, title string) popoverServiceItem {
		name := strings.TrimPrefix(ct.Name, "/")
		if name == "" {
			name = ct.ID
		}
		if title == "" {
			title = name
		}
		ports := popoverDockerPorts(ct.Ports)
		port, extraPorts, openURL := pickPopoverDockerPorts(ports)
		var onLogs, onRestart, onStop func()
		if act.OnOpenContainer != nil && ct.ID != "" {
			ctID, ctName := ct.ID, name
			onLogs = func() { act.OnOpenContainer(ctID, ctName) }
		} else if act.OnOpenContainers != nil {
			onLogs = act.OnOpenContainers
		}
		if act.OnRestartContainer != nil && ops.DockerRestart.Applies(ct) {
			onRestart = func() { act.OnRestartContainer(ct) }
		}
		if act.OnStopContainer != nil && ops.DockerStop.Applies(ct) {
			onStop = func() { act.OnStopContainer(ct) }
		}
		return popoverServiceItem{
			key:        "ct:" + ct.ID,
			port:       port,
			extraPorts: extraPorts,
			tag:        "Docker",
			tagBg:      pal.InfoSoft,
			tagFg:      pal.InfoText,
			title:      title,
			subtitle:   ct.Image,
			openURL:    openURL,
			onLogs:     onLogs,
			logsLabel:  locales.PortsOpenLogs(),
			onRestart:  onRestart,
			onStop:     onStop,
			stopLabel:  locales.DockerContainerStop(),
		}
	}

	for _, stack := range composeStacks {
		if len(stack.cts) == 1 && stack.run == nil {
			items = append(items, makeContainerItem(stack.cts[0], ""))
			continue
		}
		cts := slices.Clone(stack.cts)
		slices.SortFunc(cts, func(x, y docker.Container) int {
			px := len(popoverDockerPorts(x.Ports)) > 0
			py := len(popoverDockerPorts(y.Ports)) > 0
			if px != py {
				if px {
					return -1
				}
				return 1
			}
			return cmp.Compare(
				strings.ToLower(composeShortServiceName(x.Name, stack.name)),
				strings.ToLower(composeShortServiceName(y.Name, stack.name)),
			)
		})

		var allBindings []popoverPortBinding
		seenPort := map[string]bool{}
		serviceNames := make([]string, 0, len(cts))
		children := make([]popoverServiceItem, 0, len(cts))
		var restartable, stoppable []docker.Container
		for _, ct := range cts {
			svc := composeShortServiceName(ct.Name, stack.name)
			serviceNames = append(serviceNames, svc)
			for _, b := range popoverDockerPorts(ct.Ports) {
				if !seenPort[b.host] {
					seenPort[b.host] = true
					allBindings = append(allBindings, b)
				}
			}
			if ops.DockerRestart.Applies(ct) {
				restartable = append(restartable, ct)
			}
			if ops.DockerStop.Applies(ct) {
				stoppable = append(stoppable, ct)
			}
			children = append(children, makeContainerItem(ct, svc))
		}
		port, extraPorts, openURL := pickPopoverDockerPorts(allBindings)

		var onLogs, onRestart, onStop func()
		logsLabel := locales.OpenInDocker()
		stopLabel := locales.DockerContainerStop()
		subtitle := strings.Join(serviceNames, ", ")

		if r := stack.run; r != nil {
			if r.stopping {
				subtitle = locales.ProjectScriptsStopping() + " · " + subtitle
			} else if r.script.Source != "" {
				subtitle = r.script.Source + " · " + subtitle
			}
			if act.OnOpenLogs != nil {
				onLogs = func() { act.OnOpenLogs(r.dir, r.script.Source, r.script.Name) }
				logsLabel = locales.ProjectScriptsLogs()
			} else if act.OnOpenContainers != nil {
				onLogs = act.OnOpenContainers
			}
			onRestart = func() { a.restartScript(r) }
			if !r.stopping {
				onStop = func() { a.stopScript(r) }
				stopLabel = locales.ProjectScriptsStop()
			} else {
				stopLabel = locales.ProjectScriptsStopping()
			}
		} else {
			if act.OnOpenContainers != nil {
				onLogs = act.OnOpenContainers
			} else if act.OnOpenDocker != nil {
				onLogs = act.OnOpenDocker
			}
			if len(restartable) > 0 {
				groupRestart := restartable
				if act.OnRestartContainers != nil {
					onRestart = func() { act.OnRestartContainers(groupRestart) }
				} else if act.OnRestartContainer != nil {
					onRestart = func() {
						for _, ct := range groupRestart {
							act.OnRestartContainer(ct)
						}
					}
				}
			}
			if len(stoppable) > 0 {
				groupStop := stoppable
				if act.OnStopContainers != nil {
					onStop = func() { act.OnStopContainers(groupStop) }
				} else if act.OnStopContainer != nil {
					onStop = func() {
						for _, ct := range groupStop {
							act.OnStopContainer(ct)
						}
					}
				}
			}
		}

		items = append(items, popoverServiceItem{
			key:        "compose:" + stack.name,
			port:       port,
			extraPorts: extraPorts,
			tag:        "Compose",
			tagBg:      pal.InfoSoft,
			tagFg:      pal.InfoText,
			title:      stack.name,
			subtitle:   subtitle,
			count:      len(cts),
			openURL:    openURL,
			onLogs:     onLogs,
			logsLabel:  logsLabel,
			onRestart:  onRestart,
			onStop:     onStop,
			stopLabel:  stopLabel,
			children:   children,
		})
	}

	for _, ct := range standaloneCts {
		items = append(items, makeContainerItem(ct, ""))
	}

	// 4. Local running non-Docker databases (service-managed or port-listening).
	coveredDBPorts := map[string]bool{}
	for _, db := range inventory.DatabaseServers(a.Snapshot) {
		if db.Source == "docker" || db.Status != "running" {
			continue
		}
		d := db
		port := ""
		if len(d.Ports) > 0 {
			port = d.Ports[0]
		}
		title := cmp.Or(d.Kind, d.Service)
		if d.Version != "" && !strings.Contains(title, d.Version) {
			major, _, _ := strings.Cut(d.Version, ".")
			if major != "" {
				title = title + " " + major
			}
		}
		sub := cmp.Or(d.Service, d.Source)
		var matchedListener *inventory.DatabaseListener
		for i := range allPorts {
			r := allPorts[i]
			matched := port != "" && r.Port == port
			if !matched && d.Path != "" && r.Path != "" && filepath.Clean(r.Path) == filepath.Clean(d.Path) {
				matched = true
				if port == "" {
					port = r.Port
				}
			}
			if !matched {
				if svc, ok := a.portService(r); ok && svc.Service == d.Service && svc.Kind == d.Kind {
					matched = true
					if port == "" {
						port = r.Port
					}
				}
			}
			if !matched && inventory.DatabaseListenerKind(r.DatabaseListener) == d.Kind {
				matched = true
				if port == "" {
					port = r.Port
				}
			}
			if matched {
				l := r.DatabaseListener
				matchedListener = &l
				if m := formatCPUAndMem(r.CPUPercent, r.MemoryBytes); m != "" {
					sub = m
				}
				break
			}
		}
		if port != "" {
			coveredDBPorts[port] = true
		}
		var onStop func()
		if act.OnStopDatabase != nil && d.Service != "" {
			onStop = func() { act.OnStopDatabase(d) }
		} else if act.OnStopProcess != nil && matchedListener != nil && matchedListener.Own && matchedListener.PID != "" {
			l := *matchedListener
			onStop = func() { act.OnStopProcess(l) }
		}
		items = append(items, popoverServiceItem{
			key:       "db:" + d.Source + ":" + cmp.Or(d.Service, d.Kind) + ":" + port,
			port:      port,
			tag:       locales.PortsDbTag(),
			tagBg:     pal.SuccessSoft,
			tagFg:     pal.SuccessText,
			title:     title,
			subtitle:  sub,
			onStop:    onStop,
			stopLabel: locales.PortsStop(),
		})
	}
	// Also include running local DB or Ollama listeners not backed by a detected DatabaseServer.
	for _, r := range allPorts {
		if r.Port == "" || coveredDBPorts[r.Port] {
			continue
		}
		kind := inventory.DatabaseListenerKind(r.DatabaseListener)
		isOllama := strings.EqualFold(strings.TrimSuffix(r.Process, ".exe"), "ollama")
		if kind == "" && !isOllama {
			continue
		}
		coveredDBPorts[r.Port] = true
		l := r.DatabaseListener
		title := kind
		tag := locales.PortsDbTag()
		if isOllama {
			title = "Ollama"
			tag = "AI"
		}
		sub := cmp.Or(formatCPUAndMem(l.CPUPercent, l.MemoryBytes), l.Process)
		var onStop func()
		if act.OnStopProcess != nil && l.Own && l.PID != "" {
			onStop = func() { act.OnStopProcess(l) }
		}
		items = append(items, popoverServiceItem{
			key:       "db-listener:" + title + ":" + l.Port,
			port:      l.Port,
			tag:       tag,
			tagBg:     pal.SuccessSoft,
			tagFg:     pal.SuccessText,
			title:     title,
			subtitle:  sub,
			onStop:    onStop,
			stopLabel: locales.PortsStop(),
		})
	}

	// 5. Active Kubernetes port-forwards.
	for _, fwd := range a.forwards {
		if fwd.ended {
			continue
		}
		f := fwd
		portStr := strconv.Itoa(f.target.Local)
		title := f.target.Name
		if f.target.Context != "" {
			title = f.target.Context + " · " + f.target.Name
		}
		sub := "localhost:" + portStr + " → :" + strconv.Itoa(f.target.Remote)
		var openURL string
		if !inventory.IsNonHTTPPort(portStr) {
			openURL = listenerURL(portStr)
		}
		var onStop func()
		if f.stop != nil {
			onStop = func() {
				f.stopping = true
				f.stop()
			}
		}
		items = append(items, popoverServiceItem{
			key:       "fwd:" + portStr,
			port:      portStr,
			tag:       "k8s",
			tagBg:     pal.WarningSoft,
			tagFg:     pal.WarningText,
			title:     title,
			subtitle:  sub,
			openURL:   openURL,
			onStop:    onStop,
			stopLabel: locales.ProjectScriptsStop(),
		})
	}

	// 6. Active SSH port-forwards.
	for _, tun := range a.SSHTunnels {
		t := tun
		portStr := strconv.Itoa(t.LocalPort)
		sub := fmt.Sprintf("localhost:%d → %s:%d", t.LocalPort, t.ServerName, t.RemotePort)
		if t.RemoteSocket != "" {
			sub = fmt.Sprintf("localhost:%d → %s (%s)", t.LocalPort, t.ServerName, filepath.Base(t.RemoteSocket))
		}
		var onStop func()
		if a.StopServerTunnel != nil {
			id := t.ID
			onStop = func() { a.StopServerTunnel(id) }
		}
		items = append(items, popoverServiceItem{
			key:       "ssh:" + t.ID,
			port:      portStr,
			tag:       "SSH",
			tagBg:     pal.InfoSoft,
			tagFg:     pal.InfoText,
			title:     t.ServerName,
			subtitle:  sub,
			onStop:    onStop,
			stopLabel: locales.ProjectScriptsStop(),
		})
	}

	return items
}

type devServerEntry struct {
	row portRow
	cls inventory.DevServerInfo
}

func firstRowDir(r portRow) string {
	for _, d := range r.Dirs {
		if d != "" {
			return filepath.ToSlash(filepath.Clean(d))
		}
	}
	if r.Project != "" {
		return filepath.ToSlash(filepath.Clean(r.Project))
	}
	return ""
}

func devEntriesCoupled(a, b portRow) bool {
	if a.PID != "" && a.PID == b.PID {
		return true
	}
	if (a.PID != "" && (b.PPID == a.PID || slices.Contains(b.Ancestors, a.PID))) ||
		(b.PID != "" && (a.PPID == b.PID || slices.Contains(a.Ancestors, b.PID))) {
		return true
	}
	if a.RunnerPID != "" && a.RunnerPID == b.RunnerPID {
		if a.Project != "" && a.Project == b.Project {
			return true
		}
		da, db := firstRowDir(a), firstRowDir(b)
		return da != "" && da == db
	}
	return false
}

func groupExternalDevServers(entries []devServerEntry) [][]devServerEntry {
	var groups [][]devServerEntry
	for _, e := range entries {
		matched := -1
		for i := range groups {
			if slices.ContainsFunc(groups[i], func(other devServerEntry) bool { return devEntriesCoupled(e.row, other.row) }) {
				if matched < 0 {
					groups[i] = append(groups[i], e)
					matched = i
				} else {
					groups[matched] = append(groups[matched], groups[i]...)
					groups[i] = nil
				}
			}
		}
		if matched < 0 {
			groups = append(groups, []devServerEntry{e})
		}
	}
	groups = slices.DeleteFunc(groups, func(g []devServerEntry) bool { return len(g) == 0 })

	// Fold companion-bundler-only (e.g. Vite) or non-HTTP-only groups into a
	// unique primary HTTP server sharing the same RunnerPID.
	runnerOf := func(g []devServerEntry) string {
		for _, e := range g {
			if e.row.RunnerPID != "" {
				return e.row.RunnerPID
			}
		}
		return ""
	}
	hasHTTP := func(g []devServerEntry, nonCompanionOnly bool) bool {
		return slices.ContainsFunc(g, func(e devServerEntry) bool {
			return e.cls.HTTPOpenable && !inventory.IsNonHTTPPort(e.row.Port) && !inventory.IsEphemeralPort(e.row.Port) &&
				(!nonCompanionOnly || !inventory.IsCompanionBundlerKind(e.cls.Kind))
		})
	}
	for i := range groups {
		runner := runnerOf(groups[i])
		if runner == "" || hasHTTP(groups[i], true) {
			continue
		}
		wantNonComp := hasHTTP(groups[i], false)
		target := -1
		for j := range groups {
			if j == i || len(groups[j]) == 0 || runnerOf(groups[j]) != runner || !hasHTTP(groups[j], wantNonComp) {
				continue
			}
			if target >= 0 {
				target = -1
				break
			}
			target = j
		}
		if target >= 0 {
			groups[target] = append(groups[target], groups[i]...)
			groups[i] = nil
		}
	}
	return slices.DeleteFunc(groups, func(g []devServerEntry) bool { return len(g) == 0 })
}

// devPortRank orders candidate ports in a multi-socket dev server group so
// the primary web app port wins over companion asset bundlers (Vite alongside
// Laravel/Go/Rust/AdonisJS), explicitly requested high ports, and non-HTTP
// sockets (inspectors, HMR, unrequested ephemeral ports).
func devPortRank(r portRow, info inventory.DevServerInfo, hasNonCompanionHTTP bool) int {
	pNum, err := strconv.Atoi(r.Port)
	if err != nil {
		pNum = math.MaxInt
	}
	httpOK := info.HTTPOpenable && !inventory.IsNonHTTPPort(r.Port)
	nonEphemeral := pNum > 0 && !inventory.IsEphemeralPort(r.Port)
	companion := inventory.IsCompanionBundlerKind(info.Kind)
	switch {
	case httpOK && nonEphemeral && (!companion || !hasNonCompanionHTTP):
		return 0
	case httpOK && nonEphemeral:
		return 1
	case httpOK:
		return 2
	case !inventory.IsNonHTTPPort(r.Port) && nonEphemeral:
		return 3
	default:
		return 4
	}
}

func stopListenerForGroup(primary portRow, entries []devServerEntry) inventory.DatabaseListener {
	l := primary.DatabaseListener
	if l.RunnerPID == "" {
		for _, e := range entries {
			if e.row.RunnerPID != "" {
				l.RunnerPID = e.row.RunnerPID
				l.RunnerGroupLeader = e.row.RunnerGroupLeader
				l.RunnerGroupPID = e.row.RunnerGroupPID
				return l
			}
		}
		return l
	}
	if l.RunnerGroupPID == "" {
		for _, e := range entries {
			if e.row.RunnerPID == l.RunnerPID && e.row.RunnerGroupPID != "" {
				l.RunnerGroupPID = e.row.RunnerGroupPID
				break
			}
		}
	}
	return l
}

// summarizeDevServerEntries picks the best primary port (preferring non-companion
// HTTP ports like Laravel :8000 / Go :8080 / AdonisJS :3333 over Vite :5173,
// inspectors :9229, HMR :24678, or ephemeral sockets) and merges metadata across
// all sockets in the group without double-counting CPU/RAM for the same PID.
func summarizeDevServerEntries(entries []devServerEntry) (primary portRow, cls inventory.DevServerInfo, extraPorts []string, project string, cpu float64, mem int64, own bool) {
	hasNonCompanionHTTP := false
	for _, e := range entries {
		if e.cls.HTTPOpenable && !inventory.IsNonHTTPPort(e.row.Port) && !inventory.IsEphemeralPort(e.row.Port) && !inventory.IsCompanionBundlerKind(e.cls.Kind) {
			hasNonCompanionHTTP = true
			break
		}
	}
	bestIdx := 0
	bestRank := 99
	bestPortNum := math.MaxInt
	pidCPU := map[string]float64{}
	pidMem := map[string]int64{}
	for i, e := range entries {
		r := e.row
		pNum, err := strconv.Atoi(r.Port)
		if err != nil {
			pNum = math.MaxInt
		}
		rank := devPortRank(r, e.cls, hasNonCompanionHTTP)
		if rank < bestRank || (rank == bestRank && pNum < bestPortNum) {
			bestIdx = i
			bestRank = rank
			bestPortNum = pNum
			cls = e.cls
		}
		if project == "" && r.Project != "" {
			project = r.Project
		}
		pidKey := r.PID
		if pidKey == "" {
			pidKey = "port:" + r.Port
		}
		if r.CPUPercent > pidCPU[pidKey] {
			pidCPU[pidKey] = r.CPUPercent
		}
		if r.MemoryBytes > pidMem[pidKey] {
			pidMem[pidKey] = r.MemoryBytes
		}
		if r.Own {
			own = true
		}
	}
	for _, v := range pidCPU {
		cpu += v
	}
	for _, v := range pidMem {
		mem += v
	}
	primary = entries[bestIdx].row
	if primary.Project != "" {
		project = primary.Project
	}
	for _, e := range entries {
		r := e.row
		if r.Port == "" || r.Port == primary.Port {
			continue
		}
		p := ":" + r.Port
		if !slices.Contains(extraPorts, p) {
			extraPorts = append(extraPorts, p)
		}
	}
	slices.SortFunc(extraPorts, func(a, b string) int {
		na, _ := strconv.Atoi(strings.TrimPrefix(a, ":"))
		nb, _ := strconv.Atoi(strings.TrimPrefix(b, ":"))
		return cmp.Compare(na, nb)
	})
	return primary, cls, extraPorts, project, cpu, mem, own
}

// devServerDirTitle returns a readable folder name from an untracked dev
// server's Dirs (CWD on Unix, absolute command-line paths on Windows),
// stepping up from /node_modules/..., /public, or a script file, and ignoring
// root, home, and system directories.
func devServerDirTitle(dirs []string, home string) string {
	cleanHome := ""
	if home != "" {
		cleanHome = strings.TrimRight(filepath.ToSlash(filepath.Clean(home)), "/")
	}
	for _, raw := range dirs {
		dir := strings.TrimSpace(raw)
		if dir == "" {
			continue
		}
		slash := filepath.ToSlash(filepath.Clean(dir))
		// On Windows, Dirs contains script paths like .../my-app/node_modules/.bin/../vite/bin/vite.js.
		if idx := strings.Index(strings.ToLower(slash), "/node_modules/"); idx > 0 {
			slash = slash[:idx]
		} else if ext := strings.ToLower(filepath.Ext(slash)); ext != "" && ext != ".app" {
			slash = slash[:max(strings.LastIndex(slash, "/"), 0)]
		}
		slash = strings.TrimRight(slash, "/")
		if slash == "" {
			continue
		}
		base := slash[strings.LastIndex(slash, "/")+1:]
		if strings.EqualFold(base, "public") || strings.EqualFold(base, "bin") {
			if i := strings.LastIndex(slash, "/"); i > 0 {
				slash = slash[:i]
				base = slash[strings.LastIndex(slash, "/")+1:]
			}
		}
		if cleanHome != "" && strings.EqualFold(slash, cleanHome) {
			continue
		}
		lower := strings.ToLower(slash)
		switch lower {
		case "", "/", "/tmp", "/private/tmp", "/var", "/private/var", "/usr", "/etc", "/opt":
			continue
		}
		// Reject bare Windows drive root like "c:" or "c:/".
		if len(slash) == 2 && slash[1] == ':' {
			continue
		}
		if base == "" || base == "." || strings.HasPrefix(base, ".") {
			continue
		}
		return base
	}
	return ""
}

type popoverPortBinding struct {
	host      string
	container string
}

func (b popoverPortBinding) isHTTP() bool {
	if b.host == "" || inventory.IsNonHTTPPort(b.host) {
		return false
	}
	if b.container != "" && inventory.IsNonHTTPPort(b.container) {
		return false
	}
	return true
}

func popoverDockerPorts(raw string) []popoverPortBinding {
	if raw == "" {
		return nil
	}
	var out []popoverPortBinding
	seen := map[string]bool{}
	for item := range strings.SplitSeq(raw, ",") {
		host, container, ok := strings.Cut(strings.TrimSpace(item), "->")
		if !ok {
			continue
		}
		_, hostPort, hasColon := strings.CutLast(host, ":")
		if !hasColon {
			continue
		}
		hostPort = strings.TrimSpace(hostPort)
		if hostPort == "" || seen[hostPort] {
			continue
		}
		seen[hostPort] = true
		contPort, _, _ := strings.Cut(strings.TrimSpace(container), "/")
		out = append(out, popoverPortBinding{host: hostPort, container: contPort})
	}
	return out
}

func pickPopoverDockerPorts(bindings []popoverPortBinding) (primary string, extra []string, openURL string) {
	if len(bindings) == 0 {
		return "", nil, ""
	}
	sorted := slices.Clone(bindings)
	slices.SortFunc(sorted, func(a, b popoverPortBinding) int {
		aHTTP := a.isHTTP()
		bHTTP := b.isHTTP()
		if aHTTP != bHTTP {
			if aHTTP {
				return -1
			}
			return 1
		}
		na, errA := strconv.Atoi(a.host)
		nb, errB := strconv.Atoi(b.host)
		if errA == nil && errB == nil && na != nb {
			return cmp.Compare(na, nb)
		}
		return cmp.Compare(a.host, b.host)
	})
	primary = sorted[0].host
	if sorted[0].isHTTP() {
		openURL = listenerURL(primary)
	}
	for _, b := range sorted[1:] {
		extra = append(extra, ":"+b.host)
	}
	return primary, extra, openURL
}

func composeShortServiceName(containerName, project string) string {
	name := strings.TrimPrefix(containerName, "/")
	if name == "" {
		return project
	}
	for _, sep := range []string{"-", "_"} {
		if trimmed, ok := strings.CutPrefix(name, project+sep); ok && trimmed != "" {
			name = trimmed
			break
		}
	}
	for _, sep := range []string{"-", "_"} {
		if head, tail, ok := strings.CutLast(name, sep); ok && head != "" && tail != "" {
			if _, err := strconv.Atoi(tail); err == nil {
				name = head
				break
			}
		}
	}
	return name
}

func (a *App) popoverServiceRow(item popoverServiceItem) {
	c := ui.Current()
	portText := "—"
	if item.port != "" {
		portText = ":" + item.port
	}
	hasChildren := len(item.children) > 0
	expanded := ui.NewSignal(hasChildren && a.popoverComposeExpanded[item.key])

	row := ui.Row().Key("pop-svc:"+item.key).Style(
		style.Gap(10), style.Padding(10, 16), style.MinHeight(52), style.Align(style.Center),
		style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0),
	)
	if hasChildren {
		row.Group().Label(item.title).Style(
			style.Background(style.Palette.Background),
			style.Hover(style.Background(pal.RowHover)),
			colorFade,
		).OnClick(func() {
			next := !expanded.Peek()
			if a.popoverComposeExpanded == nil {
				a.popoverComposeExpanded = map[string]bool{}
			}
			a.popoverComposeExpanded[item.key] = next
			expanded.Set(next)
		})
	}
	row.Children(func() {
		if len(item.extraPorts) > 0 {
			allPorts := append([]string{portText}, item.extraPorts...)
			ui.Column().Style(style.Width(54), style.NoShrink(true), style.Gap(1)).Tooltip(strings.Join(allPorts, ", ")).Children(func() {
				ui.Text(portText).Style(style.Font(FontMono), style.FontSize(12.5), style.TextColor(style.Palette.Text), style.SingleLine(true))
				ui.Textf("+%d", len(item.extraPorts)).Style(style.Font(FontMono), style.FontSize(10), style.TextColor(pal.TextFaint), style.SingleLine(true))
			})
		} else {
			ui.Text(portText).Style(style.Font(FontMono), style.FontSize(12.5), style.TextColor(style.Palette.Text), style.Width(54), style.NoShrink(true), style.SingleLine(true))
		}
		ui.Box().Style(style.Width(68), style.NoShrink(true), style.Padding(3, 6), style.Radius(6), style.Align(style.Center), style.Justify(style.Center), style.Background(item.tagBg)).Children(func() {
			clipped(item.tag).Style(style.FontSize(11), style.FontWeight(500), style.TextColor(item.tagFg))
		})
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
			if hasChildren {
				ui.Row().Style(style.Gap(5), style.Align(style.Center)).Children(func() {
					clipped(item.title).Style(style.FontSize(13), style.FontWeight(500))
					if item.count > 0 {
						ui.Text(strconv.Itoa(item.count)).Style(
							style.Font(FontMono), style.FontSize(10), style.FontWeight(500), style.TextColor(style.Palette.TextMuted),
							style.Padding(1, 5), style.Radius(4), style.Background(pal.Muted), style.SingleLine(true), style.NoShrink(true),
						)
					}
					ui.Icon(func() *ui.SVG {
						if expanded.Get() {
							return Icon("chevron-up")
						}
						return Icon("chevron-down")
					}).Style(
						style.Width(13), style.Height(13), style.TextColor(pal.TextFaint),
						style.GroupHover(style.TextColor(style.Palette.TextMuted)),
						style.NoShrink(true),
					).ContentTransition(iconSwapTransition)
				})
			} else {
				clipped(item.title).Style(style.FontSize(13), style.FontWeight(500))
			}
			if item.subtitle != "" {
				clipped(item.subtitle).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint))
			}
		})
		ui.Row().Style(style.Gap(4), style.Align(style.Center), style.NoShrink(true)).Children(func() {
			if item.openURL != "" {
				u := item.openURL
				subtleSquareIconButton("pop-open:"+item.key, "external-link", locales.PortsOpenBrowser(), 26, func() {
					c.OpenURL(u)
				})
			}
			if item.onLogs != nil {
				fn := item.onLogs
				icon := "scroll-text"
				if hasChildren {
					icon = "container"
				}
				subtleSquareIconButton("pop-logs:"+item.key, icon, cmp.Or(item.logsLabel, locales.ProjectScriptsLogs()), 26, fn)
			}
			if item.onRestart != nil {
				subtleSquareIconButton("pop-restart:"+item.key, "refresh-cw", locales.ProjectScriptsRestart(), 26, item.onRestart)
			}
			if item.onStop != nil {
				dangerIconButton("pop-stop:"+item.key, "square", cmp.Or(item.stopLabel, locales.PortsStop()), 26, item.onStop)
			}
		})
	})
	if hasChildren {
		ui.Show(expanded, func() {
			ui.Column().Key("pop-svc-children:"+item.key).Style(disclosureMotion, style.Background(pal.RowHover), style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0)).Children(func() {
				for i, child := range item.children {
					popoverServiceChildRow(child, i > 0)
				}
			})
		})
	}
}

func popoverServiceChildRow(item popoverServiceItem, topDivider bool) {
	c := ui.Current()
	portText := "—"
	if item.port != "" {
		portText = ":" + item.port
	}
	row := ui.Row().Key("pop-child:"+item.key).Style(
		style.Gap(8), style.Padding(6, 16, 6, 20), style.MinHeight(38), style.Align(style.Center),
		style.Hover(style.Background(pal.RowHover)),
		colorFade,
	)
	if topDivider {
		row.Style(style.BorderWidth(1, 0, 0, 0), style.BorderColor(pal.Line))
	}
	row.Children(func() {
		ui.Box().Style(style.Width(2), style.Height(20), style.Radius(1), style.Background(pal.Divider), style.NoShrink(true))
		if len(item.extraPorts) > 0 {
			allPorts := append([]string{portText}, item.extraPorts...)
			ui.Text(portText).Style(style.Font(FontMono), style.FontSize(11.5), style.TextColor(style.Palette.Text), style.Width(52), style.NoShrink(true), style.SingleLine(true)).
				Tooltip(strings.Join(allPorts, ", "))
		} else {
			portColor := style.Palette.Text
			if item.port == "" {
				portColor = pal.TextFaint
			}
			ui.Text(portText).Style(style.Font(FontMono), style.FontSize(11.5), style.TextColor(portColor), style.Width(52), style.NoShrink(true), style.SingleLine(true))
		}
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(1)).Children(func() {
			clipped(item.title).Style(style.Font(FontMono), style.FontSize(12), style.FontWeight(500))
			if item.subtitle != "" {
				clipped(item.subtitle).Style(style.Font(FontMono), style.FontSize(10.5), style.TextColor(pal.TextFaint))
			}
		})
		ui.Row().Style(style.Gap(3), style.Align(style.Center), style.NoShrink(true)).Children(func() {
			if item.openURL != "" {
				u := item.openURL
				subtleSquareIconButton("pop-child-open:"+item.key, "external-link", locales.PortsOpenBrowser(), 24, func() {
					c.OpenURL(u)
				})
			}
			if item.onLogs != nil {
				subtleSquareIconButton("pop-child-logs:"+item.key, "scroll-text", cmp.Or(item.logsLabel, locales.ProjectScriptsLogs()), 24, item.onLogs)
			}
			if item.onRestart != nil {
				subtleSquareIconButton("pop-child-restart:"+item.key, "refresh-cw", locales.ProjectScriptsRestart(), 24, item.onRestart)
			}
			if item.onStop != nil {
				dangerIconButton("pop-child-stop:"+item.key, "square", cmp.Or(item.stopLabel, locales.PortsStop()), 24, item.onStop)
			}
		})
	})
}

func popoverColimaStatus(readActions, latestActions func() TrayPopoverActions) {
	running := ui.NewMemo(func() bool { return readActions().ColimaRunning })
	actionLabel := ui.NewMemo(func() string {
		if running.Get() {
			return locales.TrayColimaStop()
		}
		return locales.TrayColimaStart()
	})
	statusLabel := ui.NewMemo(func() string {
		if running.Get() {
			return locales.TrayPopoverColimaRunningShort()
		}
		return locales.TrayPopoverColimaStoppedShort()
	})
	ui.ButtonBase().Key("pop-colima-status").Style(
		style.Direction(style.Horizontal), style.Gap(6), style.Padding(3, 6), style.Radius(6), style.Align(style.Center),
		style.Hover(style.Background(pal.RowHover)),
		colorFade,
	).Label(actionLabel).Tooltip(actionLabel).OnClick(func() {
		act := latestActions()
		if act.OnToggleColima != nil {
			act.OnToggleColima(!act.ColimaRunning)
		} else if act.OnOpenDocker != nil {
			act.OnOpenDocker()
		}
	}).Children(func() {
		ui.Box().Style(
			style.Width(6), style.Height(6), style.Radius(3), style.NoShrink(true),
			style.Background(func() style.Color {
				if running.Get() {
					return style.Palette.Success
				}
				return pal.TextFaint
			}),
			colorFade,
		)
		ui.Text(statusLabel).Style(
			style.FontSize(11.5), style.FontWeight(500), style.SingleLine(true),
			style.TextColor(func() style.Color {
				if running.Get() {
					return pal.SuccessText
				}
				return style.Palette.TextMuted
			}),
			colorFade,
		)
	})
}

func popoverContextSelect(
	key string,
	elRef *ui.Element,
	prefix string,
	readCurrent func() string,
	readMenu func() (current string, items []string, onSelect func(string)),
	canSwitch bool,
	readOpen func() bool,
	hasOpenPicker bool,
	latestActions func() TrayPopoverActions,
	hasOpenAction bool,
	onOpen func(),
) {
	labelFn := func() string { return prefix + ": " + readCurrent() }

	if canSwitch {
		btn := ui.ButtonBase().Key(key).Group().Style(
			style.Direction(style.Horizontal),
			style.Grow(1), style.Basis(0), style.MinWidth(0),
			style.Height(34), style.Padding(0, 12), style.Radius(8), style.Gap(6),
			style.Align(style.Center), style.Justify(style.Start),
			style.Background(func() style.Color {
				if readOpen() {
					return pal.RowHover
				}
				return style.Palette.Background
			}),
			style.BorderWidth(1),
			style.BorderColor(func() style.Color {
				if readOpen() {
					return Accent.Alpha(0.5)
				}
				return pal.ControlBorder
			}),
			style.Hover(style.Background(pal.RowHover)),
			colorFade,
		).Label(labelFn)
		if hasOpenPicker {
			if elRef != nil {
				btn.Ref(elRef)
			}
			btn.OnClick(func() {
				var bounds ui.Rect
				if elRef != nil && elRef.Valid() {
					bounds = elRef.Bounds()
				}
				cur, items, onSelect := readMenu()
				if openPicker := latestActions().OnOpenContextPicker; openPicker != nil {
					openPicker(key, bounds, cur, items, onSelect)
				}
			})
		} else {
			dropdownMenu(btn, func(m *ui.Menu) {
				cur, items, onSelect := readMenu()
				for _, item := range items {
					name := item
					m.Item(name).Checked(name == cur).OnClick(func() {
						if name != cur && onSelect != nil {
							onSelect(name)
						}
					})
				}
			})
		}
		btn.Children(func() {
			ui.Text(prefix+":").Style(style.FontSize(baseControlFontSize), style.TextColor(style.Palette.TextMuted), style.SingleLine(true), style.NoShrink(true))
			clipped(readCurrent).Style(style.Font(FontMono), style.FontSize(12), style.FontWeight(500), style.TextColor(style.Palette.Text), style.Grow(1))
			ui.Icon(func() *ui.SVG {
				if readOpen() {
					return Icon("chevron-up")
				}
				return Icon("chevron-down")
			}).Style(
				style.Width(13), style.Height(13), style.TextColor(pal.TextFaint),
				style.GroupHover(style.TextColor(style.Palette.TextMuted)),
				style.NoShrink(true),
			).ContentTransition(iconSwapTransition)
		})
		return
	}

	btn := ui.ButtonBase().Key(key).Group().Style(
		style.Direction(style.Horizontal),
		style.Grow(1), style.Basis(0), style.MinWidth(0),
		style.Height(34), style.Padding(0, 12), style.Radius(8), style.Gap(6),
		style.Align(style.Center), style.Justify(style.Start),
		style.Background(style.Palette.Background),
		style.BorderWidth(1), style.BorderColor(pal.ControlBorder),
		colorFade,
	).Label(labelFn)
	if hasOpenAction {
		btn.OnClick(onOpen).Style(style.Hover(style.Background(pal.RowHover)))
	}
	btn.Children(func() {
		ui.Text(prefix+":").Style(style.FontSize(baseControlFontSize), style.TextColor(style.Palette.TextMuted), style.SingleLine(true), style.NoShrink(true))
		clipped(readCurrent).Style(style.Font(FontMono), style.FontSize(12), style.FontWeight(500), style.TextColor(style.Palette.Text), style.Grow(1))
		if hasOpenAction {
			ui.Icon(Icon("chevron-right")).Style(
				style.Width(13), style.Height(13), style.TextColor(pal.TextFaint),
				style.GroupHover(style.TextColor(style.Palette.TextMuted)),
				style.NoShrink(true),
			)
		}
	})
}

// TrayContextPickerView renders the full-width downward dropdown list for a
// Docker or Kubernetes context selector inside a child flyout anchored directly
// below the trigger button.
func TrayContextPickerView(current string, items []string, onChoose func(string)) {
	c := ui.Current()
	ui.Effect(func() {
		prefs := c.Preferences()
		light := Theme(ui.LightTheme().WithPreferences(prefs))
		dark := Theme(ui.DarkTheme().WithPreferences(prefs))
		c.SetThemes(light, dark)
	})
	c.Root().Style(style.Background(style.Transparent))

	ui.Box().Key("tray-context-picker-wrap").Style(style.Width(style.Fill), style.Padding(4, 10, 14, 10)).Children(func() {
		ui.Column().Key("tray-context-picker").Style(
			style.Width(style.Fill),
			style.Background(colorMenuBg),
			style.BorderWidth(1),
			style.BorderColor(colorMenuBorder),
			style.Radius(10),
			style.Padding(4),
			style.Shadow(
				style.BoxShadow{X: 0, Y: 10, Blur: 24, Spread: -4, Color: colorMenuShadowFar},
				style.BoxShadow{X: 0, Y: 2, Blur: 8, Spread: 0, Color: colorMenuShadowNear},
			),
		).Children(func() {
			ui.ScrollView().Key("tray-context-picker-scroll").Style(style.Width(style.Fill), style.MaxHeight(252)).Children(func() {
				ui.Column().Style(style.Width(style.Fill), style.Gap(2)).Children(func() {
					for _, item := range items {
						name := item
						selected := name == current
						bgAttr := style.Hover(style.Background(colorMenuHoverBg))
						if selected {
							bgAttr = style.Background(pal.ActiveRow)
						}
						ui.ButtonBase().Key("ctx-opt:"+name).Style(
							style.Direction(style.Horizontal),
							style.Width(style.Fill), style.Height(30), style.Padding(0, 10),
							style.Radius(6), style.Gap(8),
							style.Align(style.Center), style.Justify(style.SpaceBetween),
							bgAttr,
							colorFade,
						).Label(name).OnClick(func() {
							if onChoose != nil {
								onChoose(name)
							}
						}).Children(func() {
							weight := style.Weight(400)
							if selected {
								weight = 600
							}
							clipped(name).Style(style.Font(FontMono), style.FontSize(12), style.FontWeight(weight), style.TextColor(style.Palette.Text), style.Grow(1), style.MinWidth(0))
							if selected {
								ui.Icon(Icon("check")).Style(style.Width(13), style.Height(13), style.TextColor(pal.AccentInk), style.NoShrink(true))
							}
						})
					}
				})
			})
		})
	})
}

func popoverAccentLink[V ui.StringValue](key string, label V, onClick func()) {
	ui.ButtonBase().Key(key).Style(
		style.Padding(3, 6), style.Radius(6), style.NoShrink(true),
		style.Hover(style.Background(pal.AccentSoft)),
		colorFade,
	).Label(label).OnClick(onClick).Children(func() {
		ui.Text(label).Style(style.FontSize(11.5), style.FontWeight(500), style.TextColor(pal.AccentInk), style.SingleLine(true))
	})
}

func popoverToolbarIcon[D, S ui.BoolValue](key, icon, label string, disabled D, spinning S, onClick func()) {
	isDisabled := boolReader(disabled)
	ui.ButtonBase().Key(key).Group().Style(
		style.Width(controlHeight), style.Height(controlHeight),
		style.Align(style.Center), style.Justify(style.Center),
		style.Radius(8), style.NoShrink(true),
		style.Background(style.Palette.Background),
		style.BorderWidth(1), style.BorderColor(pal.ControlBorder),
		style.When(func() bool { return !isDisabled() }, style.Hover(style.Background(pal.RowHover))),
		colorFade,
	).Label(label).Tooltip(label).Disabled(disabled).OnClick(onClick).Children(func() {
		spinIcon(icon, 14, style.Palette.Text, spinning)
	})
}

// StopProcessFromTray stops a listening dev server process directly when safe,
// falling back to the confirmation dialog if elevation or review is required.
// Returns true if the confirmation dialog was opened (so the caller can show the window).
func (a *App) StopProcessFromTray(l inventory.DatabaseListener, after func()) bool {
	if a.op.running() {
		a.op.open = true
		a.NotifyOps()
		return true
	}
	plan, ok := ops.ProcessPlan(l, a.detect("databases"))
	if !ok {
		return false
	}
	return !a.RunDirect(plan, after)
}

// RestartProcessFromTray stops an external dev server process and, once the
// stop plan succeeds, relaunches the project's dev script under Hearth.
// Returns true if the confirmation dialog was opened (so the caller can show the window).
func (a *App) RestartProcessFromTray(l inventory.DatabaseListener, dir string, sc projects.Script, after func()) bool {
	if a.op.running() {
		a.op.open = true
		a.NotifyOps()
		return true
	}
	plan, ok := ops.ProcessPlan(l, a.detect("databases"))
	if !ok {
		return false
	}
	return !a.RunDirect(plan, func() {
		a.startScript(dir, sc)
		if after != nil {
			after()
		}
	})
}

// StopDatabaseFromTray stops a local database service directly when non-elevated,
// falling back to the confirmation dialog when admin elevation is required.
// Returns true if the confirmation dialog was opened.
func (a *App) StopDatabaseFromTray(db inventory.Database, after func()) bool {
	if a.op.running() {
		a.op.open = true
		a.NotifyOps()
		return true
	}
	plan, ok := ops.ServicePlan(ops.ServiceStop, db, a.detect("databases"))
	if !ok {
		return false
	}
	return !a.RunDirect(plan, after)
}

// ControlDockerContainerFromTray stops or restarts a Docker container directly
// when safe, invoking onNeedsWindow only if an error or confirmation dialog needs
// the main window to be surfaced.
func (a *App) ControlDockerContainerFromTray(ct docker.Container, action ops.DockerAction, after func(), onNeedsWindow func()) {
	a.ControlDockerContainersFromTray([]docker.Container{ct}, action, after, onNeedsWindow)
}

// ControlDockerContainersFromTray stops or restarts one or more Docker
// containers (such as a Compose stack) directly when safe, invoking
// onNeedsWindow only if an error or confirmation dialog needs the main window.
func (a *App) ControlDockerContainersFromTray(cts []docker.Container, action ops.DockerAction, after func(), onNeedsWindow func()) {
	if a.BuildPlan == nil || len(cts) == 0 {
		return
	}
	if a.op.running() {
		a.op.open = true
		a.NotifyOps()
		if onNeedsWindow != nil {
			onNeedsWindow()
		}
		return
	}
	target, ok := a.selectedDockerTarget()
	if !ok {
		return
	}
	items := slices.Clone(cts)
	a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
		return ops.PlanDockerContainers(target, env, items, action)
	}, func(p ops.Plan, err error) {
		if err != nil {
			a.planErr = err.Error()
			a.NotifyOps()
			if onNeedsWindow != nil {
				onNeedsWindow()
			}
			return
		}
		if !a.RunDirect(p, after) && onNeedsWindow != nil {
			onNeedsWindow()
		}
	})
}
