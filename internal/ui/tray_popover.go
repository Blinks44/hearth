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
	tagBg      ui.Color
	tagFg      ui.Color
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
func (a *App) TrayPopoverView(c *ui.Context, act TrayPopoverActions) {
	c.SetTheme(Theme(c.Theme()))
	c.Root().Background(ui.Transparent)
	if act.OnOpenHearth != nil {
		c.OnShortcut(ui.Cmd, ui.KeyO, act.OnOpenHearth)
	}

	t := c.Theme()
	pal := Colors(t)
	now := c.Now()

	services := a.collectPopoverServices(pal, act)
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

	showResources := !a.isTraySectionHidden(traySectionResources) && (resSnap != nil || a.ResourcesRefreshing)
	showServices := !a.isTraySectionHidden(traySectionServices)
	showQuotas := !a.isTraySectionHidden(traySectionQuotas) && len(quotas) > 0
	showContexts := !a.isTraySectionHidden(traySectionContexts) && (hasContexts || act.HasColima)
	activeMCPCount := a.activeMCPServerCount()

	ui.Column(c.Key("tray-popover")).Width(trayPopoverWidth).MaxHeight(trayPopoverMaxHeight).
		Background(pal.Canvas).BorderWidth(1).BorderColor(pal.Divider).Radius(14).Clip().Children(func() {
		// Pinned header: Hearth logo + live badges + [Open ⌘O] + refresh + settings.
		logoOnce.Do(func() { logo, _ = ui.DecodeImage(resources.Logo) })
		ui.Row(c).Shrink(0).Gap(6).Padding(10, 10).AlignItems(ui.Center).Children(func() {
			ui.Box(c).Size(22, 22).Radius(6).Clip().Shrink(0).Children(func() {
				ui.Image(c, logo).Size(22, 22)
			})
			ui.Row(c).Gap(6).AlignItems(ui.Baseline).Shrink(0).Children(func() {
				ui.Text(c, "Hearth").FontSize(14).FontWeight(600).SingleLine()
				if len(a.RadarSessions) > 0 || activeMCPCount > 0 {
					if len(a.RadarSessions) > 0 {
						ui.Text(c, "·").FontSize(11.5).TextColor(pal.TextFaint).SingleLine()
						ui.Text(c, locales.TrayAgentsHeaderBadge(len(a.RadarSessions))).FontSize(11.5).TextColor(t.TextMuted).SingleLine()
					}
					if activeMCPCount > 0 {
						ui.Text(c, "·").FontSize(11.5).TextColor(pal.TextFaint).SingleLine()
						ui.Text(c, locales.TrayMcpHeaderBadge(activeMCPCount)).FontSize(11.5).TextColor(t.TextMuted).SingleLine()
					}
				} else if len(services) > 0 {
					ui.Text(c, "·").FontSize(12).TextColor(pal.TextFaint).SingleLine()
					ui.Text(c, locales.TrayPopoverServicesCount(len(services))).FontSize(12).TextColor(t.TextMuted).SingleLine()
				}
			})
			ui.Box(c).Grow(1).MinWidth(0).Height(1)
			if act.OnOpenHearth != nil {
				openBtn := ui.ButtonBase(c.Key("popover-open")).Row().Height(controlHeight).Padding(0, 10).Radius(8).
					AlignItems(ui.Center).Background(t.Background).BorderWidth(1).BorderColor(pal.ControlBorder).
					Label(locales.TrayOpenHearth()).OnClick(act.OnOpenHearth)
				if openBtn.Hovered() {
					openBtn.Background(pal.RowHover)
				}
				openBtn.Children(func() {
					ui.Row(c).Gap(6).AlignItems(ui.Baseline).Children(func() {
						ui.Text(c, locales.TrayPopoverOpenShort()).FontSize(12.5).FontWeight(500).TextColor(t.Text).SingleLine()
						ui.Text(c, ui.ShortcutText(ui.Cmd, ui.KeyO)).Font(FontMono).FontSize(11).TextColor(pal.TextFaint).SingleLine()
					})
				})
			}
			if act.OnRefresh != nil {
				popoverToolbarIcon(c, "popover-refresh", "refresh-cw", locales.PortsRefresh(), act.Refreshing, act.Refreshing, act.OnRefresh)
			}
			if act.OnOpenSettings != nil {
				popoverToolbarIcon(c, "popover-settings", "settings", locales.TraySettings(), false, false, act.OnOpenSettings)
			}
		})

		// Unified scrollable body so all enabled sections stay reachable without
		// nested scroll traps or clipping the pinned bottom footer.
		ui.Scroll(c.Key("popover-body-scroll")).MaxHeight(trayPopoverBodyMaxH).Shrink(1).Children(func() {
			ui.Column(c).Padding(0, 10, 8, 10).Gap(8).Children(func() {
				if a.PendingMCPProposal != nil {
					a.popoverMCPProposalBanner(c, act)
				}
				if len(a.RadarSessions) > 0 {
					a.popoverAgentsSection(c, act)
				}
				renderedAny := len(a.RadarSessions) > 0 || a.PendingMCPProposal != nil
				for _, sec := range a.traySectionOrder() {
					switch sec {
					case traySectionResources:
						if !showResources {
							continue
						}
						a.popoverResourcesSection(c, resSnap, act, renderedAny)
						renderedAny = true
					case traySectionServices:
						if !showServices {
							continue
						}
						a.popoverServicesSection(c, services, act, showQuotas || showResources || len(a.RadarSessions) > 0, renderedAny)
						renderedAny = true
					case traySectionQuotas:
						if !showQuotas {
							continue
						}
						a.popoverQuotasSection(c, quotas, act, renderedAny, now)
						renderedAny = true
					case traySectionContexts:
						if !showContexts {
							continue
						}
						a.popoverContextsSection(c, act, hasDockerCtx, hasKubeCtx, hasMCPCtx, mcpProfiles, hasContexts, renderedAny)
						renderedAny = true
					}
				}
			})
		})

		// Pinned bottom navigation & status bar.
		ui.Row(c.Key("popover-footer-links")).Shrink(0).
			Padding(6, 14, 10, 14).Gap(10).AlignItems(ui.Center).Children(func() {
			if act.OnOpenPorts != nil {
				popoverAccentLink(c, "popover-all-services", locales.TrayPopoverAllServices(), act.OnOpenPorts)
			}
			ui.Box(c).Grow(1).MinWidth(0).Height(1)
			if act.AppUpdateAvailable != "" && act.OnCheckAppUpdate != nil {
				popoverAccentLink(c, "popover-update", locales.AppUpdateAvailable(act.AppUpdateAvailable), act.OnCheckAppUpdate)
			} else {
				clipped(c, locales.TrayPopoverRightClickHint()).FontSize(11).TextColor(pal.TextFaint).MinWidth(0)
			}
		})
	})
}

func (a *App) popoverMCPProposalBanner(c *ui.Context, act TrayPopoverActions) {
	p := a.PendingMCPProposal
	if p == nil {
		return
	}
	t := c.Theme()
	pal := Colors(t)
	ui.Row(c.Key("popover-mcp-proposal")).Gap(8).Padding(9, 12).Radius(10).AlignItems(ui.Center).
		Background(pal.AccentSoft).BorderWidth(1).BorderColor(t.Accent.Alpha(0.3)).Children(func() {
		ui.Box(c).Size(26, 26).Radius(7).Center().Shrink(0).Background(t.Background).
			BorderWidth(1).BorderColor(t.Accent.Alpha(0.25)).Children(func() {
			ui.Icon(c, Icon("sparkles")).Size(13, 13).TextColor(t.Accent)
		})
		ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
			clipped(c, locales.TrayMcpProposalTitle(cmp.Or(p.Client, "AI"))).FontSize(12).FontWeight(600).TextColor(pal.AccentInk)
			sub := p.Tool
			if p.Target != "" {
				sub += " · " + p.Target
			}
			clipped(c, sub).Font(FontMono).FontSize(10.5).TextColor(t.TextMuted)
		})
		openFn := act.OnOpenMCPProposal
		if openFn == nil {
			openFn = act.OnOpenHearth
		}
		if openFn != nil {
			ui.PrimaryButton(c.Key("popover-mcp-open"), locales.TrayMcpProposalOpen()).Height(26).Shrink(0).OnClick(openFn)
		}
	})
}

func (a *App) popoverAgentsSection(c *ui.Context, act TrayPopoverActions) {
	t := c.Theme()
	pal := Colors(t)
	waiting := a.WaitingAgentsCount()

	col := ui.Column(c.Key("popover-sec-agents")).
		Radius(10).Clip().Background(t.Background).BorderWidth(1).BorderColor(pal.Divider)
	col.Children(func() {
		ui.Row(c).Gap(6).Padding(9, 12, 6, 12).AlignItems(ui.Center).Children(func() {
			ui.Text(c, strings.ToUpper(locales.TrayAgentsSection())+" · "+strconv.Itoa(len(a.RadarSessions))).
				FontSize(10.5).FontWeight(600).TextColor(pal.TextFaint).SingleLine()
			if waiting > 0 {
				chip(c, t.Warning, pal.WarningSoft, pal.WarningText, locales.TrayAgentsWaiting(waiting)).Shrink(0)
			}
			ui.Box(c).Grow(1).MinWidth(0).Height(1)
			if act.OnOpenAgents != nil {
				popoverAccentLink(c, "popover-open-agents", locales.TrayAgentsLink(), act.OnOpenAgents)
			}
		})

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
				meta = append(meta, ago(c, s.UpdatedAt))
			}
			if s.CostUSD > 0 {
				meta = append(meta, usageAxisCost(s.CostUSD))
			}

			row := ui.Row(c.Key("pop-agent:"+key)).Gap(8).Padding(8, 12).AlignItems(ui.Center).
				BorderWidth(1, 0, 0, 0).BorderColor(pal.Line)
			if s.Status == inventory.AgentStatusWaiting {
				row.Background(pal.WarningSoft.Alpha(0.45))
			}
			row.Children(func() {
				agentTile(c, s.Agent, 24)
				ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
					clipped(c, title).FontSize(12.5).FontWeight(500).TextColor(t.Text)
					if len(meta) > 0 {
						clipped(c, strings.Join(meta, " · ")).Font(FontMono).FontSize(10.5).TextColor(t.TextMuted)
					}
				})
				radarStatusChip(c, s.Status)
				if s.Cwd != "" && (act.OnOpenAgentTerminal != nil || a.OpenTerminalInDir != nil) {
					dir := s.Cwd
					subtleSquareIconButton(c, "pop-agent-term:"+key, "terminal", locales.ProjectOpenTerminal(), 26, func() {
						if act.OnOpenAgentTerminal != nil {
							act.OnOpenAgentTerminal(dir)
						} else if a.OpenTerminalInDir != nil {
							a.OpenTerminalInDir(dir, nil)
						}
					})
				}
			})
		}
	})
}

func (a *App) popoverResourcesSection(c *ui.Context, snap *sysmon.Snapshot, act TrayPopoverActions, _ bool) {
	t := c.Theme()
	pal := Colors(t)
	col := ui.Column(c.Key("popover-sec-resources")).
		Radius(10).Clip().Background(t.Background).BorderWidth(1).BorderColor(pal.Divider).
		Padding(10, 12, 12, 12).Gap(8)
	col.Children(func() {
		headerText := strings.ToUpper(locales.TrayPopoverResourcesHeader())
		if snap != nil && len(snap.CPU.Cores) > 0 {
			headerText += " · " + strings.ToUpper(locales.ResourcesCoresCount(len(snap.CPU.Cores)))
		}
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, headerText).FontSize(10.5).FontWeight(600).TextColor(pal.TextFaint).SingleLine()
			ui.Box(c).Grow(1).MinWidth(0).Height(1)
			if act.OnOpenResources != nil {
				popoverAccentLink(c, "popover-open-resources", locales.TrayPopoverResourcesLink(), act.OnOpenResources)
			}
		})

		if snap == nil {
			ui.Row(c.Key("popover-res-loading")).Padding(6, 10).Radius(8).Background(pal.RowHover).
				BorderWidth(1).BorderColor(pal.Line).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, Icon("activity")).Size(13, 13).TextColor(pal.TextFaint)
				ui.Text(c, locales.ResourcesLoading()).FontSize(11.5).TextColor(t.TextMuted).SingleLine()
			})
			return
		}

		// Two side-by-side rounded 10px cards: [CPU + adaptive core capsules] | [Memory + Disk].
		ui.Row(c).Gap(8).AlignItems(ui.Stretch).Children(func() {
			// Left card: CPU + adaptive cores.
			ui.Column(c.Key("popover-res-cpu")).Grow(1).Basis(0).MinWidth(0).
				Padding(8, 10).Gap(5).Radius(10).Background(pal.RowHover).
				BorderWidth(1).BorderColor(pal.Line).Children(func() {
				cpuDot := Accent
				if snap.CPU.Total >= 90 {
					cpuDot = t.Danger
				}
				inlineMeta := locales.TrayPopoverCpuUser(strconv.Itoa(int(math.Round(snap.CPU.User)))) + " · " + locales.TrayPopoverCpuSys(strconv.Itoa(int(math.Round(snap.CPU.System))))
				if snap.CPU.HasHybrid {
					inlineMeta = fmt.Sprintf("P %.0f%% · E %.0f%%", math.Round(snap.CPU.PerfPercent), math.Round(snap.CPU.EffPercent))
				}
				ui.Column(c).Gap(2).Children(func() {
					ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
						ui.Box(c).Size(6, 6).Radius(3).Background(cpuDot).Shrink(0)
						ui.Text(c, locales.ResourcesKpiCpu()).FontSize(11.5).FontWeight(500).TextColor(t.Text).Shrink(0).SingleLine()
						ui.Box(c).Grow(1).MinWidth(0).Height(1)
						ui.Text(c, fmt.Sprintf("%.0f%%", math.Round(snap.CPU.Total))).
							Font(FontMono).FontSize(12.5).FontWeight(600).TextColor(t.Text).
							MinWidth(32).TextAlign(ui.End).Shrink(0).SingleLine()
					})
					clipped(c, inlineMeta).Font(FontMono).FontSize(9.5).TextColor(pal.TextFaint)
				})
				popoverCoreCapsules(c, snap.CPU.Cores)
			})

			// Right card: Memory + Disk stacked with subtle divider.
			ui.Column(c.Key("popover-res-mem-disk")).Grow(1).Basis(0).MinWidth(0).
				Padding(8, 10).Gap(7).Radius(10).Background(pal.RowHover).
				BorderWidth(1).BorderColor(pal.Line).Children(func() {
				// Memory row + bar.
				memColor := resourcesPressureColor(t, snap.Memory.Pressure)
				pBg, pFg := resourcesPressurePillColors(pal, snap.Memory.Pressure)
				memVal := fmt.Sprintf("%s/%s", compactMemNum(snap.Memory.Used), formatResourcesMem(snap.Memory.Total))
				ui.Column(c).Gap(4).Children(func() {
					ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
						ui.Text(c, locales.ResourcesKpiMemory()).FontSize(11.5).FontWeight(500).TextColor(t.Text).Shrink(0).SingleLine()
						ui.Box(c).Padding(1, 5).Radius(5).Background(pBg).Shrink(0).Children(func() {
							ui.Text(c, resourcesPressureLabel(snap.Memory.Pressure)).FontSize(9.5).FontWeight(500).TextColor(pFg).SingleLine()
						})
						ui.Box(c).Grow(1).MinWidth(0).Height(1)
						ui.Text(c, memVal).Font(FontMono).FontSize(10.5).FontWeight(500).TextColor(t.Text).Shrink(0).SingleLine()
					})
					resourcesMiniBar(c, clampPct(snap.Memory.UsedPercent), memColor, 5)
				})

				ui.Box(c).Height(1).Background(pal.Line)

				// Disk row + bar.
				diskColor := resourcesPressureColor(t, resourcesDiskPressure(snap.Disk.UsedPercent))
				diskRight := "—"
				if snap.Disk.Total > 0 {
					diskRight = locales.TrayPopoverDiskFree(formatResourcesDisk(snap.Disk.Free))
				}
				ui.Column(c).Gap(4).Children(func() {
					ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
						ui.Text(c, locales.ResourcesKpiDisk()).FontSize(11.5).FontWeight(500).TextColor(t.Text).Shrink(0).SingleLine()
						ui.Box(c).Grow(1).MinWidth(0).Height(1)
						clipped(c, diskRight).Font(FontMono).FontSize(10.5).FontWeight(500).TextColor(t.Text)
					})
					resourcesMiniBar(c, clampPct(snap.Disk.UsedPercent), diskColor, 5)
				})
			})
		})
	})
}

// popoverCoreCapsules renders adaptive compact per-core capsules inside the tray
// popover CPU card. Machines with >16 logical cores are aggregated into 16
// equal buckets so capsules remain legible and never overflow the card width.
func popoverCoreCapsules(c *ui.Context, cores []sysmon.CoreUsage) {
	t := c.Theme()
	pal := Colors(t)
	if len(cores) == 0 {
		ui.Box(c).Height(26).Radius(4).Background(pal.Muted)
		return
	}

	buckets := bucketPopoverCores(cores, 16)
	gap := float32(3)
	if len(buckets) > 12 {
		gap = 2
	}
	radius := float32(4)
	if len(buckets) > 12 {
		radius = 3
	}

	ui.Row(c.Key("popover-cores-row")).Gap(gap).Height(26).AlignItems(ui.Stretch).Children(func() {
		for i, b := range buckets {
			pct := clampPct(b.Percent)
			fillColor := coreCapsuleColor(t, b)
			tip := fmt.Sprintf("%s: %.0f%%", b.Label, math.Round(pct))
			ui.Box(c.Key("pop-core-" + strconv.Itoa(i))).Grow(1).Basis(0).MinWidth(0).Height(26).
				Radius(radius).Clip().Background(pal.Muted).Tooltip(tip).
				Draw(func(p *ui.Painter, r ui.Rect) {
					if r.W <= 0 || r.H <= 0 || pct <= 0.1 {
						return
					}
					h := float32(pct/100.0) * r.H
					if h < 3 {
						h = 3
					}
					if h > r.H {
						h = r.H
					}
					p.Fill(ui.Rect{X: r.X, Y: r.Y + r.H - h, W: r.W, H: h}, fillColor, min(radius, h/2))
				})
		}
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

func (a *App) popoverServicesSection(c *ui.Context, services []popoverServiceItem, act TrayPopoverActions, compactEmpty, _ bool) {
	t := c.Theme()
	pal := Colors(t)
	col := ui.Column(c.Key("popover-sec-services")).
		Radius(10).Clip().Background(t.Background).BorderWidth(1).BorderColor(pal.Divider)
	col.Children(func() {
		if len(a.ActiveTunnels) > 0 {
			for _, tun := range a.ActiveTunnels {
				a.popoverTunnelStrip(c, tun)
			}
		}
		wsRendered := a.popoverWorkspacesBlock(c, act)
		if len(services) > 0 {
			header := ui.Row(c).Gap(8).Padding(10, 12, 6, 12).AlignItems(ui.Center)
			if wsRendered > 0 {
				header.BorderWidth(1, 0, 0, 0).BorderColor(pal.Line)
			}
			header.Children(func() {
				ui.Text(c, strings.ToUpper(locales.TrayPopoverRunningNow())+" · "+strconv.Itoa(len(services))).
					FontSize(10.5).FontWeight(600).TextColor(pal.TextFaint).SingleLine()
				ui.Box(c).Grow(1).MinWidth(0).Height(1)
				ui.Text(c, locales.TrayPopoverRunningHint()).FontSize(11).TextColor(pal.TextFaint).SingleLine()
			})

			for _, item := range services {
				a.popoverServiceRow(c, item)
			}
			return
		}
		if wsRendered > 0 {
			return
		}
		if compactEmpty {
			ui.Row(c.Key("popover-empty-compact")).Padding(10, 12).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, Icon("layers")).Size(14, 14).TextColor(pal.TextFaint)
				ui.Text(c, locales.TrayPopoverEmpty()).FontSize(12).TextColor(t.TextMuted).SingleLine()
			})
			return
		}
		ui.Column(c.Key("popover-empty")).Padding(28, 24).Center().Gap(6).Children(func() {
			ui.Icon(c, Icon("layers")).Size(22, 22).TextColor(pal.TextFaint)
			ui.Text(c, locales.TrayPopoverEmpty()).FontSize(13).FontWeight(500).TextAlign(ui.Center)
			ui.Text(c, locales.TrayPopoverEmptyBody()).FontSize(11.5).TextColor(t.TextMuted).TextAlign(ui.Center).Wrap()
		})
	})
}

func (a *App) popoverWorkspacesBlock(c *ui.Context, act TrayPopoverActions) int {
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

	t := c.Theme()
	pal := Colors(t)
	ui.Column(c.Key("popover-workspaces")).Padding(10, 16, 10, 16).Gap(6).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, strings.ToUpper(locales.WorkspaceTraySection())+" · "+strconv.Itoa(len(entries))).
				FontSize(10.5).FontWeight(600).TextColor(pal.TextFaint).SingleLine()
			ui.Box(c).Grow(1).MinWidth(0).Height(1)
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

			row := ui.Row(c.Key(rowKey)).Gap(8).Padding(7, 10).Radius(9).AlignItems(ui.Center).
				BorderWidth(1).BorderColor(pal.Line)
			if e.active {
				row.Background(pal.SuccessSoft)
			} else {
				row.Background(pal.RowHover)
			}
			row.Children(func() {
				dot := pal.TextFaint
				if e.active {
					dot = t.Success
				}
				ui.Box(c).Size(7, 7).Radius(4).Background(dot).Shrink(0)
				ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
					clipped(c, name).FontSize(12.5).FontWeight(500).TextColor(t.Text)
					clipped(c, sub).FontSize(11).TextColor(t.TextMuted)
				})
				ui.Row(c).Gap(4).AlignItems(ui.Center).Shrink(0).Children(func() {
					if openURL != "" {
						u := openURL
						subtleSquareIconButton(c, rowKey+":open", "external-link", locales.PortsOpenBrowser(), 26, func() {
							c.OpenURL(u)
						})
					}
					if e.active {
						stopLabel := locales.WorkspaceStop()
						stopFn := func() {
							if busy {
								return
							}
							if act.OnStopWorkspace != nil {
								act.OnStopWorkspace(dir)
							} else if a.StopWorkspace != nil {
								a.StopWorkspace(dir)
							}
						}
						dangerIconButton(c, rowKey+":stop", "square", stopLabel, 26, stopFn)
					} else {
						startLabel := locales.WorkspaceStart()
						startFn := func() {
							if busy {
								return
							}
							if act.OnStartWorkspace != nil {
								act.OnStartWorkspace(dir)
							} else if a.StartWorkspace != nil {
								a.StartWorkspace(dir)
							}
						}
						subtleSquareIconButton(c, rowKey+":start", "play", startLabel, 26, startFn)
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
func (a *App) popoverTunnelStrip(c *ui.Context, tun tunnel.Tunnel) {
	t := c.Theme()
	pal := Colors(t)
	ui.Row(c.Key("pop-tun:"+tun.ID)).Gap(6).Padding(7, 16).AlignItems(ui.Center).
		Background(pal.WarningSoft).BorderWidth(0, 0, 1, 0).BorderColor(pal.Line).Children(func() {
		chip(c, t.Warning, t.Background, pal.WarningText, locales.TunnelPublicBadge()).Shrink(0)
		label := locales.TunnelStarting()
		if tun.PublicURL != "" {
			label = strings.TrimPrefix(tun.PublicURL, "https://")
		} else if tun.Error != "" {
			label = tun.Error
		}
		clippedTip(c, label, FontMono, 11, 0).Grow(1).MinWidth(0).TextColor(t.Text)
		if tun.PublicURL != "" {
			u := tun.PublicURL
			subtleSquareIconButton(c, "pop-tun-copy:"+tun.ID, "copy", locales.LocalDomainCopy(), 24, func() {
				c.WriteClipboard(u)
				c.Toast(locales.LocalDomainCopied())
			})
		}
		if a.StopTunnel != nil {
			id := tun.ID
			dangerIconButton(c, "pop-tun-stop:"+tun.ID, "square", locales.TunnelStopBtn(), 24, func() {
				a.StopTunnel(id)
			})
		}
	})
}

func (a *App) popoverQuotasSection(c *ui.Context, quotas []aiquota.ProviderQuota, act TrayPopoverActions, _ bool, now time.Time) {
	t := c.Theme()
	pal := Colors(t)
	col := ui.Column(c.Key("popover-sec-quotas")).
		Radius(10).Clip().Background(t.Background).BorderWidth(1).BorderColor(pal.Divider)
	col.Children(func() {
		ui.Row(c).Gap(8).Padding(9, 12, 6, 12).AlignItems(ui.Center).Children(func() {
			ui.Text(c, strings.ToUpper(locales.TrayPopoverQuotasHeader())+" · "+strconv.Itoa(len(quotas))).
				FontSize(10.5).FontWeight(600).TextColor(pal.TextFaint).SingleLine()
			ui.Box(c).Grow(1).MinWidth(0).Height(1)
			if act.OnOpenQuotas != nil {
				popoverAccentLink(c, "popover-all-quotas", locales.TrayPopoverAllQuotas(), act.OnOpenQuotas)
			}
		})

		for _, pq := range quotas {
			popoverQuotaRow(c, pq, act.OnOpenQuotas, now)
		}
	})
}

func popoverQuotaRow(c *ui.Context, pq aiquota.ProviderQuota, onOpen func(), now time.Time) {
	t := c.Theme()
	pal := Colors(t)
	info := aiquota.LookupProvider(pq.Provider)
	windows := aiquota.NormalizeWindows(pq.Windows)

	stale := pq.IsStale(now)
	row := ui.ButtonBase(c.Key("pop-quota-"+string(pq.Provider))).Row().
		Padding(9, 12).Gap(10).AlignItems(ui.Center).
		BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).
		Label(pq.Name)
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
	if row.Hovered() {
		row.Background(pal.RowHover)
	}

	// Group windows if provider has 3+ windows (e.g. Antigravity: Gemini 5h/week + Claude 5h/week).
	type winGroup struct {
		name    string
		windows []aiquota.QuotaWindow
	}
	var groups []winGroup
	if len(windows) >= 3 {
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
				groups = append(groups, winGroup{name: gn, windows: []aiquota.QuotaWindow{w}})
			}
		}
		// If everything landed in 1 group with >2 windows, split in chunks of 2.
		if len(groups) == 1 && len(groups[0].windows) > 2 {
			ws := groups[0].windows
			groups = nil
			for i := 0; i < len(ws); i += 2 {
				end := min(i+2, len(ws))
				groups = append(groups, winGroup{windows: ws[i:end]})
			}
		}
	}

	row.Children(func() {
		if len(groups) >= 2 {
			// Compact 2-line layout matching Sketch 158 (Antigravity row).
			ui.Column(c).Width(104).Shrink(0).Gap(3).Children(func() {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					quotaProviderLogo(c, pq.Provider, 15)
					ui.Text(c, info.ShortName).FontSize(12.5).FontWeight(500).SingleLine()
				})
				if stale {
					ui.Text(c, locales.QuotasStaleBadge()).
						FontSize(10.5).FontWeight(500).TextColor(pal.WarningText).SingleLine()
				} else {
					ui.Text(c, locales.QuotasGroupWindowsMeta(len(windows), len(groups))).
						FontSize(10.5).TextColor(pal.TextFaint).SingleLine()
				}
			})
			ui.Column(c).Grow(1).MinWidth(0).Gap(9).Children(func() {
				limit := min(len(groups), 2)
				for gi := range limit {
					g := groups[gi]
					ui.Row(c.Key("g-" + strconv.Itoa(gi))).Gap(12).AlignItems(ui.Center).Children(func() {
						for wi := 0; wi < min(len(g.windows), 2); wi++ {
							w := g.windows[wi]
							lbl := quotaShortWindowLabel(w)
							if wi == 0 && g.name != "" {
								lbl = g.name + " " + lbl
							}
							popoverQuotaMiniBar(c.Key("mb-"+strconv.Itoa(wi)), lbl, w, now)
						}
					})
				}
			})
			return
		}

		// Standard 1-line compact row (1-2 windows).
		if stale {
			ui.Column(c).Width(104).Shrink(0).Gap(2).Children(func() {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					quotaProviderLogo(c, pq.Provider, 15)
					ui.Text(c, info.ShortName).FontSize(12.5).FontWeight(500).SingleLine()
				})
				ui.Text(c, locales.QuotasStaleBadge()).
					FontSize(10).FontWeight(500).TextColor(pal.WarningText).SingleLine()
			})
		} else {
			ui.Row(c).Width(104).Shrink(0).Gap(6).AlignItems(ui.Center).Children(func() {
				quotaProviderLogo(c, pq.Provider, 15)
				ui.Text(c, info.ShortName).FontSize(12.5).FontWeight(500).SingleLine()
			})
		}
		ui.Row(c).Grow(1).MinWidth(0).Gap(12).AlignItems(ui.Center).Children(func() {
			limit := min(len(windows), 2)
			for wi := range limit {
				w := windows[wi]
				popoverQuotaMiniBar(c.Key("mb-"+strconv.Itoa(wi)), quotaShortWindowLabel(w), w, now)
			}
		})
	})
}

func popoverQuotaMiniBar(c *ui.Context, label string, w aiquota.QuotaWindow, now time.Time) {
	t := c.Theme()
	pal := Colors(t)
	left := w.EffectiveLeft(now)
	barColor, pctColor := quotaBarColors(t, pal, w, now)
	valText := fmt.Sprintf("%.0f%%", math.Round(left))
	if w.DollarsUsed != nil && w.DollarsLimit != nil && *w.DollarsLimit > 0 {
		valText = fmt.Sprintf("$%.0f/$%.0f", *w.DollarsUsed, *w.DollarsLimit)
	}
	expectedLeft, hasTick := w.TimeLeft(now)
	resetAt := formatQuotaResetAt(w.ResetsAt, now)

	ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Row(c).Grow(1).MinWidth(0).Gap(3).AlignItems(ui.Center).Children(func() {
				ui.Text(c, label).FontSize(10.5).TextColor(t.TextMuted).SingleLine()
				if resetAt != "" {
					ui.Text(c, "· "+resetAt).FontSize(10).TextColor(pal.TextFaint).Shrink(1).MinWidth(0).SingleLine()
				}
			})
			ui.Text(c, valText).Font(FontMono).FontSize(10.5).FontWeight(600).TextColor(pctColor).Shrink(0).SingleLine()
		})
		quotaProgressBar(c, left, expectedLeft, hasTick, barColor, 5)
	})
}

func (a *App) popoverContextsSection(c *ui.Context, act TrayPopoverActions, hasDockerCtx, hasKubeCtx, hasMCPCtx bool, mcpProfiles []store.MCPProfile, hasContexts, _ bool) {
	t := c.Theme()
	pal := Colors(t)
	col := ui.Column(c.Key("popover-sec-contexts")).
		Radius(10).Clip().Background(t.Background).BorderWidth(1).BorderColor(pal.Divider).
		Padding(10, 12).Gap(8)
	col.Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			if hasContexts {
				ui.Text(c, strings.ToUpper(locales.TrayPopoverContextsOneClick())).
					FontSize(10).FontWeight(600).TextColor(pal.TextFaint).SingleLine()
			}
			ui.Box(c).Grow(1).MinWidth(0).Height(1)
			if act.HasColima {
				popoverColimaStatus(c, act)
			}
		})

		renderMCPSelect := func() {
			activeID := act.ActiveMCPProfile
			if activeID == "" && len(act.MCPProfiles) == 0 {
				activeID = a.ActiveMCPProfile
			}
			allLabel := locales.McpProfileAll()
			curLabel := allLabel
			items := make([]string, 0, len(mcpProfiles)+1)
			items = append(items, allLabel)
			nameToID := map[string]string{allLabel: ""}
			for _, p := range mcpProfiles {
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
			canSwitch := len(items) > 1 && onSwitch != nil && !act.Switching
			popoverContextSelect(
				c, "pop-ctx-mcp", &a.popoverMCPProfileBtn, locales.TrayMcpProfileLabel(),
				curLabel, items, canSwitch, act.OpenContextPickerKey == "pop-ctx-mcp",
				act.OnOpenContextPicker,
				func(choice string) {
					onSwitch(nameToID[choice])
				},
				act.OnOpenMCP,
			)
		}

		if hasContexts {
			if hasDockerCtx || hasKubeCtx {
				ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
					if hasDockerCtx {
						canSwitch := len(act.DockerContexts) > 1 && act.OnSwitchDockerContext != nil && act.DockerOverride == "" && !act.Switching
						popoverContextSelect(
							c, "pop-ctx-docker", &a.popoverDockerCtxBtn, "Docker",
							cmp.Or(act.DockerContext, "—"),
							act.DockerContexts, canSwitch, act.OpenContextPickerKey == "pop-ctx-docker",
							act.OnOpenContextPicker, act.OnSwitchDockerContext, act.OnOpenDocker,
						)
					}
					if hasKubeCtx {
						canSwitch := len(act.KubeContexts) > 1 && act.OnSwitchKubeContext != nil && !act.Switching
						popoverContextSelect(
							c, "pop-ctx-kube", &a.popoverKubeCtxBtn, "K8s",
							cmp.Or(act.KubeContext, "—"),
							act.KubeContexts, canSwitch, act.OpenContextPickerKey == "pop-ctx-kube",
							act.OnOpenContextPicker, act.OnSwitchKubeContext, act.OnOpenKube,
						)
					}
					if hasMCPCtx && (!hasDockerCtx || !hasKubeCtx) {
						renderMCPSelect()
					}
				})
			}
			if hasMCPCtx && (hasDockerCtx && hasKubeCtx || (!hasDockerCtx && !hasKubeCtx)) {
				ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
					renderMCPSelect()
				})
			}
		}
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

func (a *App) popoverServiceRow(c *ui.Context, item popoverServiceItem) {
	t := c.Theme()
	pal := Colors(t)
	portText := "—"
	if item.port != "" {
		portText = ":" + item.port
	}
	hasChildren := len(item.children) > 0
	expanded := hasChildren && a.popoverComposeExpanded[item.key]

	childClicked := false
	row := ui.Row(c.Key("pop-svc:"+item.key)).Gap(10).Padding(10, 16).MinHeight(52).AlignItems(ui.Center).
		BorderWidth(1, 0, 0, 0).BorderColor(pal.Line)
	if hasChildren {
		row.Label(item.title)
		bg := t.Background
		if row.Hovered() {
			bg = pal.RowHover
		}
		row.Background(row.AnimateColor("bg", bg, ui.Animation{Duration: 110 * time.Millisecond}))
	}
	row.Children(func() {
		if len(item.extraPorts) > 0 {
			allPorts := append([]string{portText}, item.extraPorts...)
			ui.Column(c).Width(54).Shrink(0).Gap(1).Tooltip(strings.Join(allPorts, ", ")).Children(func() {
				ui.Text(c, portText).Font(FontMono).FontSize(12.5).TextColor(t.Text).SingleLine()
				ui.Text(c, fmt.Sprintf("+%d", len(item.extraPorts))).Font(FontMono).FontSize(10).TextColor(pal.TextFaint).SingleLine()
			})
		} else {
			ui.Text(c, portText).Font(FontMono).FontSize(12.5).TextColor(t.Text).Width(54).Shrink(0).SingleLine()
		}
		ui.Box(c).Width(68).Shrink(0).Padding(3, 6).Radius(6).Center().Background(item.tagBg).Children(func() {
			clipped(c, item.tag).FontSize(11).FontWeight(500).TextColor(item.tagFg)
		})
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			if hasChildren {
				ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
					clipped(c, item.title).FontSize(13).FontWeight(500)
					if item.count > 0 {
						ui.Text(c, strconv.Itoa(item.count)).Font(FontMono).FontSize(10).FontWeight(500).
							TextColor(t.TextMuted).Padding(1, 5).Radius(4).Background(pal.Muted).SingleLine().Shrink(0)
					}
					chev := "chevron-down"
					if expanded {
						chev = "chevron-up"
					}
					ui.Icon(c, Icon(chev)).Size(13, 13).TextColor(pal.TextFaint).Shrink(0)
				})
			} else {
				clipped(c, item.title).FontSize(13).FontWeight(500)
			}
			if item.subtitle != "" {
				clipped(c, item.subtitle).Font(FontMono).FontSize(11).TextColor(pal.TextFaint)
			}
		})
		ui.Row(c).Gap(4).AlignItems(ui.Center).Shrink(0).Children(func() {
			if item.openURL != "" {
				u := item.openURL
				subtleSquareIconButton(c, "pop-open:"+item.key, "external-link", locales.PortsOpenBrowser(), 26, func() {
					childClicked = true
					c.OpenURL(u)
				})
			}
			if item.onLogs != nil {
				fn := item.onLogs
				icon := "scroll-text"
				if hasChildren {
					icon = "container"
				}
				subtleSquareIconButton(c, "pop-logs:"+item.key, icon, cmp.Or(item.logsLabel, locales.ProjectScriptsLogs()), 26, func() {
					childClicked = true
					fn()
				})
			}
			if item.onRestart != nil {
				fn := item.onRestart
				subtleSquareIconButton(c, "pop-restart:"+item.key, "refresh-cw", locales.ProjectScriptsRestart(), 26, func() {
					childClicked = true
					fn()
				})
			}
			if item.onStop != nil {
				fn := item.onStop
				dangerIconButton(c, "pop-stop:"+item.key, "square", cmp.Or(item.stopLabel, locales.PortsStop()), 26, func() {
					childClicked = true
					fn()
				})
			}
		})
	})
	if hasChildren && row.Clicked() && !childClicked {
		if a.popoverComposeExpanded == nil {
			a.popoverComposeExpanded = map[string]bool{}
		}
		a.popoverComposeExpanded[item.key] = !expanded
	}
	if expanded {
		ui.Column(c.Key("pop-svc-children:"+item.key)).Background(pal.RowHover).
			BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).Children(func() {
			for i, child := range item.children {
				popoverServiceChildRow(c, child, i > 0)
			}
		})
	}
}

func popoverServiceChildRow(c *ui.Context, item popoverServiceItem, topDivider bool) {
	t := c.Theme()
	pal := Colors(t)
	portText := "—"
	if item.port != "" {
		portText = ":" + item.port
	}
	row := ui.Row(c.Key("pop-child:"+item.key)).Gap(8).Padding(6, 16, 6, 20).MinHeight(38).AlignItems(ui.Center)
	if topDivider {
		row.BorderWidth(1, 0, 0, 0).BorderColor(pal.Line)
	}
	if row.Hovered() {
		row.Background(pal.Muted)
	}
	row.Children(func() {
		ui.Box(c).Size(2, 20).Radius(1).Background(pal.Divider).Shrink(0)
		if len(item.extraPorts) > 0 {
			allPorts := append([]string{portText}, item.extraPorts...)
			ui.Text(c, portText).Font(FontMono).FontSize(11.5).TextColor(t.Text).Width(52).Shrink(0).SingleLine().
				Tooltip(strings.Join(allPorts, ", "))
		} else {
			portColor := t.Text
			if item.port == "" {
				portColor = pal.TextFaint
			}
			ui.Text(c, portText).Font(FontMono).FontSize(11.5).TextColor(portColor).Width(52).Shrink(0).SingleLine()
		}
		ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
			clipped(c, item.title).Font(FontMono).FontSize(12).FontWeight(500)
			if item.subtitle != "" {
				clipped(c, item.subtitle).Font(FontMono).FontSize(10.5).TextColor(pal.TextFaint)
			}
		})
		ui.Row(c).Gap(3).AlignItems(ui.Center).Shrink(0).Children(func() {
			if item.openURL != "" {
				u := item.openURL
				subtleSquareIconButton(c, "pop-child-open:"+item.key, "external-link", locales.PortsOpenBrowser(), 24, func() {
					c.OpenURL(u)
				})
			}
			if item.onLogs != nil {
				subtleSquareIconButton(c, "pop-child-logs:"+item.key, "scroll-text", cmp.Or(item.logsLabel, locales.ProjectScriptsLogs()), 24, item.onLogs)
			}
			if item.onRestart != nil {
				subtleSquareIconButton(c, "pop-child-restart:"+item.key, "refresh-cw", locales.ProjectScriptsRestart(), 24, item.onRestart)
			}
			if item.onStop != nil {
				dangerIconButton(c, "pop-child-stop:"+item.key, "square", cmp.Or(item.stopLabel, locales.PortsStop()), 24, item.onStop)
			}
		})
	})
}

func popoverColimaStatus(c *ui.Context, act TrayPopoverActions) {
	t := c.Theme()
	pal := Colors(t)
	dot := pal.TextFaint
	textColor := t.TextMuted
	label := locales.TrayPopoverColimaStoppedShort()
	actionLabel := locales.TrayColimaStart()
	if act.ColimaRunning {
		dot = t.Success
		textColor = pal.SuccessText
		label = locales.TrayPopoverColimaRunningShort()
		actionLabel = locales.TrayColimaStop()
	}
	onClick := func() {
		if act.OnToggleColima != nil {
			act.OnToggleColima(!act.ColimaRunning)
		} else if act.OnOpenDocker != nil {
			act.OnOpenDocker()
		}
	}
	btn := ui.ButtonBase(c.Key("pop-colima-status")).Row().Gap(6).Padding(3, 6).Radius(6).AlignItems(ui.Center).
		Label(actionLabel).Tooltip(actionLabel).OnClick(onClick)
	if btn.Hovered() {
		btn.Background(pal.RowHover)
	}
	btn.Children(func() {
		ui.Box(c).Size(6, 6).Radius(3).Background(dot).Shrink(0)
		ui.Text(c, label).FontSize(11.5).FontWeight(500).TextColor(textColor).SingleLine()
	})
}

func popoverContextSelect(
	c *ui.Context,
	key string,
	handle *ui.Handle,
	prefix, current string,
	items []string,
	canSwitch, open bool,
	onOpenPicker func(key string, anchor ui.Rect, current string, items []string, onSelect func(string)),
	onSelect func(string),
	onOpen func(),
) {
	t := c.Theme()
	pal := Colors(t)
	label := prefix + ": " + current

	if canSwitch {
		btn := ui.ButtonBase(c.Key(key)).Row().Grow(1).Basis(0).MinWidth(0).Height(34).Padding(0, 12).Radius(8).
			Gap(6).AlignItems(ui.Center).Justify(ui.Start).
			Background(t.Background).BorderWidth(1).BorderColor(pal.ControlBorder).Label(label)
		switch {
		case open:
			btn.Background(pal.RowHover).BorderColor(Accent.Alpha(0.5))
		case btn.Hovered():
			btn.Background(pal.RowHover)
		}
		if onOpenPicker != nil {
			if handle != nil {
				btn.Bind(handle)
			}
			btn.OnClick(func() {
				var bounds ui.Rect
				if handle != nil {
					bounds = handle.Bounds(c)
				}
				onOpenPicker(key, bounds, current, items, onSelect)
			})
		} else {
			dropdownMenu(c, btn, func(m *ui.Menu) {
				for _, item := range items {
					name := item
					if m.Item(name).Checked(name == current).Chosen() && name != current && onSelect != nil {
						onSelect(name)
					}
				}
			})
		}
		chev := "chevron-down"
		if open {
			chev = "chevron-up"
		}
		btn.Children(func() {
			ui.Text(c, prefix+":").FontSize(baseControlFontSize).TextColor(t.TextMuted).SingleLine().Shrink(0)
			clipped(c, current).Font(FontMono).FontSize(12).FontWeight(500).TextColor(t.Text).Grow(1)
			ui.Icon(c, Icon(chev)).Size(13, 13).TextColor(pal.TextFaint).Shrink(0)
		})
		return
	}

	btn := ui.ButtonBase(c.Key(key)).Row().Grow(1).Basis(0).MinWidth(0).Height(34).Padding(0, 12).Radius(8).
		Gap(6).AlignItems(ui.Center).Justify(ui.Start).
		Background(t.Background).BorderWidth(1).BorderColor(pal.ControlBorder).Label(label)
	if onOpen != nil {
		btn.OnClick(onOpen)
		if btn.Hovered() {
			btn.Background(pal.RowHover)
		}
	}
	btn.Children(func() {
		ui.Text(c, prefix+":").FontSize(baseControlFontSize).TextColor(t.TextMuted).SingleLine().Shrink(0)
		clipped(c, current).Font(FontMono).FontSize(12).FontWeight(500).TextColor(t.Text).Grow(1)
		if onOpen != nil {
			ui.Icon(c, Icon("chevron-right")).Size(13, 13).TextColor(pal.TextFaint).Shrink(0)
		}
	})
}

// TrayContextPickerView renders the full-width downward dropdown list for a
// Docker or Kubernetes context selector inside a child flyout anchored directly
// below the trigger button.
func TrayContextPickerView(c *ui.Context, current string, items []string, onChoose func(string)) {
	c.SetTheme(Theme(c.Theme()))
	c.Root().Background(ui.Transparent)

	t := c.Theme()
	pal := Colors(t)

	bg, border := t.Background, pal.Divider
	if t.Dark {
		bg, border = pal.Sidebar, pal.ControlBorder
	}
	ui.Box(c.Key("tray-context-picker-wrap")).FillWidth().Padding(4, 10, 14, 10).Children(func() {
		card := ui.Column(c.Key("tray-context-picker")).FillWidth().
			Background(bg).BorderWidth(1).BorderColor(border).Radius(10).Padding(4)
		if t.Dark {
			card.Shadow(0, 10, 24, -4, ui.RGBA(0, 0, 0, 0.48)).
				Shadow(0, 2, 8, 0, ui.RGBA(0, 0, 0, 0.24))
		} else {
			card.Shadow(0, 10, 24, -4, ui.RGBA(0x1D, 0x1B, 0x18, 0.14)).
				Shadow(0, 2, 8, 0, ui.RGBA(0x1D, 0x1B, 0x18, 0.05))
		}
		card.Children(func() {
			ui.Scroll(c.Key("tray-context-picker-scroll")).FillWidth().MaxHeight(252).Vertical().Children(func() {
				ui.Column(c).FillWidth().Gap(2).Children(func() {
					for _, item := range items {
						name := item
						selected := name == current
						row := ui.ButtonBase(c.Key("ctx-opt:"+name)).Row().FillWidth().Height(30).Padding(0, 10).Radius(6).
							Gap(8).AlignItems(ui.Center).Justify(ui.SpaceBetween).Label(name).OnClick(func() {
							if onChoose != nil {
								onChoose(name)
							}
						})
						switch {
						case selected:
							row.Background(pal.ActiveRow)
						case row.Hovered():
							row.Background(menuHoverBg(t))
						}
						row.Children(func() {
							weight := 400
							if selected {
								weight = 600
							}
							clipped(c, name).Font(FontMono).FontSize(12).FontWeight(weight).TextColor(t.Text).Grow(1).MinWidth(0)
							if selected {
								ui.Icon(c, Icon("check")).Size(13, 13).TextColor(pal.AccentInk).Shrink(0)
							}
						})
					}
				})
			})
		})
	})
}

func popoverAccentLink(c *ui.Context, key, label string, onClick func()) {
	pal := Colors(c.Theme())
	link := ui.ButtonBase(c.Key(key)).Padding(3, 6).Radius(6).Shrink(0).
		Label(label).OnClick(onClick)
	if link.Hovered() {
		link.Background(pal.AccentSoft)
	}
	link.Children(func() {
		ui.Text(c, label).FontSize(11.5).FontWeight(500).TextColor(pal.AccentInk).SingleLine()
	})
}

func popoverToolbarIcon(c *ui.Context, key, icon, label string, disabled, spinning bool, onClick func()) {
	t := c.Theme()
	pal := Colors(t)
	b := ui.ButtonBase(c.Key(key)).Size(controlHeight, controlHeight).Center().Radius(8).Shrink(0).
		Background(t.Background).BorderWidth(1).BorderColor(pal.ControlBorder).
		Label(label).Tooltip(label).Disabled(disabled).OnClick(onClick)
	if !disabled && b.Hovered() {
		b.Background(pal.RowHover)
	}
	b.Children(func() {
		if spinning {
			spinIcon(c, icon, 14, t.Text, true)
		} else {
			ui.Icon(c, Icon(icon)).Size(14, 14).TextColor(t.Text)
		}
	})
}

// StopProcessFromTray stops a listening dev server process directly when safe,
// falling back to the confirmation dialog if elevation or review is required.
// Returns true if the confirmation dialog was opened (so the caller can show the window).
func (a *App) StopProcessFromTray(l inventory.DatabaseListener, after func()) bool {
	if a.op.running() {
		a.op.open = true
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
