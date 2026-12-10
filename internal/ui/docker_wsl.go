package ui

import (
	"cmp"
	"context"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/cleanup"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/locales"
)

const dockerTabWSL = 5

var wslDistroPresets = []string{"Ubuntu-24.04", "Debian", "Ubuntu-22.04"}

type wslConfigForm struct {
	open           bool
	wslExe         string
	path           string
	exists         bool
	raw            string
	memory         string
	processors     string
	swap           string
	reclaim        string
	networkingMode string
	dnsTunneling   bool
	dnsConfigured  bool
	restartAfter   bool
}

type wslDistroForm struct {
	open        bool
	wslExe      string
	distro      string
	webDownload bool
}

func newWSLConfigForm(w *inventory.WSLState, home string) wslConfigForm {
	cfg := w.Config
	path := w.ConfigPath
	if path == "" && home != "" {
		path = filepath.Join(home, ".wslconfig")
	}
	procs := ""
	if cfg.Processors > 0 {
		procs = strconv.Itoa(cfg.Processors)
	}
	dns := false
	dnsCfg := false
	if cfg.DNSTunneling != nil {
		dns = *cfg.DNSTunneling
		dnsCfg = true
	}
	return wslConfigForm{
		open:           true,
		wslExe:         w.Path,
		path:           path,
		exists:         w.ConfigExists,
		raw:            w.ConfigRaw,
		memory:         cfg.Memory,
		processors:     procs,
		swap:           cfg.Swap,
		reclaim:        cfg.AutoMemoryReclaim,
		networkingMode: cfg.NetworkingMode,
		dnsTunneling:   dns,
		dnsConfigured:  dnsCfg,
		restartAfter:   w.RunningCount() > 0,
	}
}

func (f *wslConfigForm) config() inventory.WSLConfig {
	procs, _ := strconv.Atoi(f.processors)
	var dns *bool
	if f.dnsConfigured {
		v := f.dnsTunneling
		dns = &v
	}
	return inventory.WSLConfig{
		Memory:            f.memory,
		Processors:        procs,
		Swap:              f.swap,
		AutoMemoryReclaim: f.reclaim,
		NetworkingMode:    f.networkingMode,
		DNSTunneling:      dns,
	}
}

func wslStatusBadge(c *ui.Context, st inventory.WSLStatus, version string) (string, ui.Color, ui.Color, ui.Color) {
	t, pal := c.Theme(), Colors(c.Theme())
	switch st {
	case inventory.WSLReady:
		label := locales.WslStatusReady(cmp.Or(version, "2"))
		return label, t.Success, pal.SuccessSoft, pal.SuccessText
	case inventory.WSLNeedsReboot:
		return locales.WslStatusNeedsReboot(), t.Warning, pal.WarningSoft, pal.WarningText
	case inventory.WSLNeedsUpdate:
		return locales.WslStatusNeedsUpdate(), t.Warning, pal.WarningSoft, pal.WarningText
	case inventory.WSLNoDistros:
		return locales.WslStatusNoDistros(), pal.Info, pal.InfoSoft, pal.InfoText
	default:
		return locales.WslStatusNotInstalled(), pal.TextFaint, pal.Subtle, t.TextMuted
	}
}

func wslConfigSummary(cfg inventory.WSLConfig) string {
	var parts []string
	if cfg.Memory != "" {
		parts = append(parts, cfg.Memory)
	}
	if cfg.Processors > 0 {
		parts = append(parts, strconv.Itoa(cfg.Processors)+" CPU")
	}
	if cfg.NetworkingMode != "" {
		parts = append(parts, cfg.NetworkingMode)
	}
	if cfg.AutoMemoryReclaim != "" {
		parts = append(parts, cfg.AutoMemoryReclaim)
	}
	if len(parts) == 0 {
		return locales.WslConfigAuto()
	}
	return strings.Join(parts, " · ")
}

func wslHasDockerContext(d *inventory.DockerState) (string, bool) {
	if d == nil {
		return "", false
	}
	for _, k := range d.Contexts {
		if k.Local && strings.HasPrefix(strings.ToLower(k.Name), "wsl-") {
			return k.Name, true
		}
	}
	return "", false
}

func wslHasDesktopEngine(d *inventory.DockerState) bool {
	if d == nil {
		return false
	}
	return slices.ContainsFunc(d.Engines, func(e inventory.DockerEngine) bool {
		return e.Name == "Docker Desktop" && e.Path != ""
	})
}

func (a *App) dockerWSLHeaderCTA(c *ui.Context, st inventory.ToolState) bool {
	if st.Docker == nil || st.Docker.WSL == nil || a.dockerTab != dockerTabWSL {
		return false
	}
	w := st.Docker.WSL
	switch w.Status {
	case inventory.WSLNotInstalled:
		disabled := w.WindowsBuild > 0 && w.WindowsBuild < 19041
		ui.PrimaryButton(c.Key("wsl-header-install"), locales.WslStep1Action()).Height(controlHeight).
			Disabled(disabled || a.op.running()).
			OnClick(func() { a.proposeWSLInstall(w.Path, a.wslWebDownload) })
		return true
	case inventory.WSLNeedsUpdate:
		ui.PrimaryButton(c.Key("wsl-header-update"), locales.WslStep1UpdateAction()).Height(controlHeight).
			Disabled(a.op.running()).
			OnClick(func() { a.proposeWSLUpdate(w.Path, a.wslWebDownload) })
		return true
	case inventory.WSLReady:
		if distro, ok := w.PreferredDockerDistro(); ok {
			if _, hasCtx := wslHasDockerContext(st.Docker); !hasCtx && !wslHasDesktopEngine(st.Docker) {
				ui.PrimaryButton(c.Key("wsl-header-docker"), locales.WslDockerHeroAction()).Height(controlHeight).
					Disabled(a.op.running()).
					OnClick(func() { a.proposeWSLDockerEngine(st, distro.Name) })
				return true
			}
		}
	}
	return false
}

// dockerWSLTab renders the left column of the Docker -> WSL2 tab.
func (a *App) dockerWSLTab(c *ui.Context, st inventory.ToolState) {
	w := st.Docker.WSL
	if w == nil {
		return
	}
	if w.Status != inventory.WSLReady {
		a.dockerWSLOnboarding(c, w)
		return
	}

	// Offer native Docker Engine in WSL2 hero card when Docker Desktop is not installed
	// and no wsl-* context is configured yet.
	if distro, ok := w.PreferredDockerDistro(); ok {
		if _, hasCtx := wslHasDockerContext(st.Docker); !hasCtx && !wslHasDesktopEngine(st.Docker) {
			a.dockerWSLHeroCard(c, st, distro.Name)
		}
	}
	a.dockerWSLDistrosCard(c, st, w)
	toolNote(c, locales.WslReadOnlyNote())
}

func (a *App) dockerWSLHeroCard(c *ui.Context, st inventory.ToolState, distro string) {
	t, pal := c.Theme(), Colors(c.Theme())
	ui.Column(c.Key("wsl-docker-hero")).Radius(12).Clip().
		LinearGradient(ui.LinearGradient{Angle: 150, Stops: []ui.GradientStop{
			{Color: pal.HeroFrom, At: 0}, {Color: pal.HeroMid, At: 1},
		}}).
		BorderWidth(1).BorderColor(pal.HeroBorder).Children(func() {
		row := ui.Row(c).Gap(14).Padding(16, 16, 16, 18).AlignItems(ui.Center)
		if narrow(c) {
			row.Wrap()
		}
		row.Children(func() {
			hearthBadge(c, 36, 9)
			ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
				ui.Row(c).Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
					ui.Text(c, locales.WslDockerHeroTitle()).FontSize(14).FontWeight(700).Wrap()
					chip(c, t.Success, pal.SuccessSoft, pal.SuccessText, locales.ColimaRecommended())
				})
				ui.Text(c, locales.WslDockerHeroDesc(distro)).FontSize(12).TextColor(t.TextMuted).Wrap()
			})
			ui.PrimaryButton(c.Key("wsl-hero-install-docker"), locales.WslDockerHeroAction()).Height(controlHeight).
				Disabled(a.op.running()).
				OnClick(func() { a.proposeWSLDockerEngine(st, distro) })
		})
	})
}

func (a *App) dockerWSLDistrosCard(c *ui.Context, st inventory.ToolState, w *inventory.WSLState) {
	t, pal := c.Theme(), Colors(c.Theme())
	filter := strings.ToLower(strings.TrimSpace(a.dockerFilter))
	var rows []inventory.WSLDistro
	for _, d := range w.Distros {
		if filter == "" || strings.Contains(strings.ToLower(d.Name+" "+d.State), filter) {
			rows = append(rows, d)
		}
	}
	listCardHeader(c, locales.WslDistrosTitle(), func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			if ctxName, ok := wslHasDockerContext(st.Docker); ok {
				chip(c, t.Success, pal.SuccessSoft, pal.SuccessText, locales.WslDockerReadyBadge()+" · "+ctxName)
			}
			ui.Button(c.Key("wsl-add-distro"), locales.WslAddDistroBtn()).Height(26).FontSize(11.5).
				Disabled(a.op.running()).
				OnClick(func() {
					a.wslDistro = wslDistroForm{
						open:        true,
						wslExe:      w.Path,
						distro:      wslDistroPresets[0],
						webDownload: a.wslWebDownload,
					}
				})
		})
	}, func() {
		if len(rows) == 0 {
			cardNote(c, locales.DockerNoMatches())
			return
		}
		for _, d := range rows {
			a.dockerWSLDistroRow(c.Key("wsl-distro:"+d.Name), w, d)
		}
	})
}

func (a *App) dockerWSLDistroRow(c *ui.Context, w *inventory.WSLState, d inventory.WSLDistro) {
	t, pal := c.Theme(), Colors(c.Theme())
	running := d.State == "Running"
	row := ui.Row(c).Gap(10).Padding(8, 16).MinHeight(50).AlignItems(ui.Center).
		BorderWidth(0, 0, 1, 0).BorderColor(pal.Line)
	if narrow(c) {
		row.Wrap()
	}
	row.Children(func() {
		wslDistroTile(c, d.Name, 30)
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Wrap().Children(func() {
				clipped(c, d.Name).Font(FontMono).FontSize(13).FontWeight(500)
				if d.Default {
					ui.Text(c, locales.WslDefaultBadge()).FontSize(10).FontWeight(500).
						TextColor(pal.AccentInk).SingleLine().Shrink(0).Padding(1, 6).Radius(4).Background(pal.AccentSoft)
				}
				if d.System {
					ui.Text(c, locales.WslSystemBadge()).FontSize(10).FontWeight(500).
						TextColor(t.TextMuted).SingleLine().Shrink(0).Padding(1, 6).Radius(4).Background(pal.Subtle)
				}
			})
			meta := locales.WslDistroMetaNoSize(d.Version)
			if d.VHDXBytes > 0 {
				meta = locales.WslDistroMeta(d.Version, formatBytes(d.VHDXBytes))
				if d.Sparse {
					meta += " · " + locales.WslSparseOn()
				} else if !d.System {
					meta += " · " + locales.WslSparseOff()
				}
			}
			clipped(c, meta).FontSize(11).TextColor(pal.TextFaint)
		})
		// Status pill
		dotColor, bg, fg, statusLabel := pal.TextFaint, pal.Subtle, t.TextMuted, locales.WslStatusStopped()
		if running {
			dotColor, bg, fg, statusLabel = t.Success, pal.SuccessSoft, pal.SuccessText, locales.WslStatusRunning()
		} else if d.State == "Installing" {
			dotColor, bg, fg, statusLabel = pal.Info, pal.InfoSoft, pal.InfoText, locales.WslStatusInstalling()
		}
		chip(c, dotColor, bg, fg, statusLabel)

		// Routine actions
		if !d.System {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Shrink(0).Children(func() {
				if a.RunScriptInTerminal != nil {
					termLabel := locales.WslTerminalBtn()
					if !running {
						termLabel = locales.WslStartInTerminal()
					}
					ui.Button(c.Key("wsl-term"), termLabel).Height(26).FontSize(11.5).
						OnClick(func() { a.openWSLTerminal(w.Path, d.Name) })
				}
				if running {
					ui.Button(c.Key("wsl-stop"), locales.WslStopBtn()).Height(26).FontSize(11.5).
						Disabled(a.op.running()).
						OnClick(func() { a.proposeWSLDistroAction(w.Path, d.Name, ops.WSLActionTerminate) })
				}
				hasCleanup := d.VHDXPath != "" && d.VHDXBytes > 0
				if !d.Default || hasCleanup {
					rowMenu(c, iconButton(c.Key("wsl-more"), "ellipsis", locales.MoreActions()), func(m *ui.Menu) {
						if !d.Default && m.Item(locales.WslSetDefault()).Icon(menuIcon("star")).Chosen() {
							a.proposeWSLDistroAction(w.Path, d.Name, ops.WSLActionSetDefault)
						}
						if hasCleanup && m.Item(locales.WslOpenCleanup()).Icon(menuIcon("hard-drive")).Chosen() {
							a.openWSLCleanup()
						}
					})
				}
			})
		}
	})
}

func wslDistroTile(c *ui.Context, name string, size float32) {
	pal := Colors(c.Theme())
	iconSize := size * 0.62
	ui.Box(c).Size(size, size).Shrink(0).Radius(size * 0.25).Center().
		Background(pal.Subtle).BorderWidth(1).BorderColor(pal.Line).Children(func() {
		if slug := dockerImageBrand(name); slug != "" {
			iconOrLogo(c, "brand/"+slug, iconSize, pal.TextFaint)
		} else {
			ui.Icon(c, Icon("terminal")).Size(iconSize, iconSize).TextColor(pal.TextFaint)
		}
	})
}

func (a *App) dockerWSLOnboarding(c *ui.Context, w *inventory.WSLState) {
	t, pal := c.Theme(), Colors(c.Theme())
	oldBuild := w.WindowsBuild > 0 && w.WindowsBuild < 19041
	step1Done := w.Status == inventory.WSLNoDistros
	needsReboot := w.Status == inventory.WSLNeedsReboot
	needsUpdate := w.Status == inventory.WSLNeedsUpdate

	if needsReboot {
		ui.Row(c.Key("wsl-reboot-banner")).Gap(10).Padding(12, 16).Radius(10).
			Background(pal.WarningSoft).BorderWidth(1).BorderColor(t.Warning.Alpha(0.35)).AlignItems(ui.Start).Children(func() {
			ui.Icon(c, Icon("triangle-alert")).Size(16, 16).Shrink(0).TextColor(pal.WarningText).Padding(2, 0, 0, 0)
			ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
				ui.Text(c, locales.WslRebootBannerTitle()).FontSize(13).FontWeight(600).TextColor(pal.WarningText).Wrap()
				ui.Text(c, locales.WslRebootBannerText()).FontSize(12).TextColor(pal.WarningText).Wrap()
			})
		})
	}
	if oldBuild {
		warningRow(c, locales.WslOldBuildBanner(w.WindowsBuild))
	}

	ui.Column(c.Key("wsl-onboarding-card")).Radius(12).Clip().Background(t.Background).
		BorderWidth(1).BorderColor(pal.Divider).Children(func() {
		ui.Column(c).Gap(4).Padding(16, 18, 14, 18).BorderWidth(0, 0, 1, 0).BorderColor(pal.Line).Children(func() {
			ui.Text(c, locales.WslSetupTitle()).FontSize(15).FontWeight(700).Wrap()
			ui.Text(c, locales.WslSetupLead()).FontSize(12.5).TextColor(t.TextMuted).Wrap()
		})

		// Step 1: WSL2 subsystem
		ui.Column(c.Key("wsl-step-1")).Gap(10).Padding(14, 18).BorderWidth(0, 0, 1, 0).BorderColor(pal.Line).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
				ui.Text(c, locales.WslStep1Title()).FontSize(13.5).FontWeight(600).Grow(1).MinWidth(0).Wrap()
				if step1Done {
					chip(c, t.Success, pal.SuccessSoft, pal.SuccessText, locales.WslStep1Done())
				} else {
					label, dot, bg, fg := wslStatusBadge(c, w.Status, w.Version)
					chip(c, dot, bg, fg, label)
				}
			})
			ui.Text(c, locales.WslStep1Desc()).FontSize(12).TextColor(t.TextMuted).Wrap()
			if !step1Done {
				ui.Column(c).Gap(4).Children(func() {
					ui.Checkbox(c.Key("wsl-web-dl"), &a.wslWebDownload, locales.WslWebDownloadLabel())
					ui.Text(c, locales.WslWebDownloadHint()).FontSize(11).TextColor(pal.TextFaint).Padding(0, 0, 0, 24).Wrap()
				})
				ui.Row(c).Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
					if needsUpdate {
						ui.PrimaryButton(c.Key("wsl-step1-update"), locales.WslStep1UpdateAction()).Height(controlHeight).
							Disabled(a.op.running()).
							OnClick(func() { a.proposeWSLUpdate(w.Path, a.wslWebDownload) })
					} else {
						ui.PrimaryButton(c.Key("wsl-step1-install"), locales.WslStep1Action()).Height(controlHeight).
							Disabled(oldBuild || needsReboot || a.op.running()).
							OnClick(func() { a.proposeWSLInstall(w.Path, a.wslWebDownload) })
					}
				})
			}
		})

		// Step 2: Linux distribution
		ui.Column(c.Key("wsl-step-2")).Gap(10).Padding(14, 18).BorderWidth(0, 0, 1, 0).BorderColor(pal.Line).Children(func() {
			ui.Text(c, locales.WslStep2Title()).FontSize(13.5).FontWeight(600).Wrap()
			ui.Text(c, locales.WslStep2Desc()).FontSize(12).TextColor(t.TextMuted).Wrap()
			ui.Row(c).Gap(8).Wrap().Children(func() {
				for _, preset := range wslDistroPresets {
					name := preset
					if step1Done && name == wslDistroPresets[0] {
						ui.PrimaryButton(c.Key("wsl-install-"+name), locales.WslStep2Install(name)).Height(controlHeight).
							Disabled(a.op.running()).
							OnClick(func() { a.proposeWSLDistroInstall(w.Path, name, a.wslWebDownload) })
					} else {
						ui.Button(c.Key("wsl-install-"+name), locales.WslStep2Install(name)).Height(controlHeight).
							Disabled(!step1Done || a.op.running()).
							OnClick(func() { a.proposeWSLDistroInstall(w.Path, name, a.wslWebDownload) })
					}
				}
			})
			ui.Text(c, locales.WslStep2OpenHint()).FontSize(11).TextColor(pal.TextFaint).Wrap()
		})

		// Step 3: Docker Engine & .wslconfig
		ui.Column(c.Key("wsl-step-3")).Gap(4).Padding(14, 18).Children(func() {
			ui.Text(c, locales.WslStep3Title()).FontSize(13.5).FontWeight(600).TextColor(pal.TextFaint).Wrap()
			ui.Text(c, locales.WslStep3Desc()).FontSize(12).TextColor(pal.TextFaint).Wrap()
		})
	})
}

// dockerWSLSidebar renders the right column on the Docker -> WSL2 tab.
func (a *App) dockerWSLSidebar(c *ui.Context, st inventory.ToolState) {
	w := st.Docker.WSL
	if w == nil {
		return
	}
	showSubsystem := w.Status == inventory.WSLReady ||
		w.Status == inventory.WSLNoDistros ||
		w.Status == inventory.WSLNeedsUpdate ||
		w.ConfigExists ||
		w.Version != ""
	if showSubsystem {
		a.dockerWSLSubsystemCard(c, st, false)
	}
	if w.Status != inventory.WSLReady {
		a.dockerWSLRequirementsCard(c, w)
	}
}

// dockerWSLSubsystemCard renders the WSL2 summary/controls card.
// When compact is true (shown on non-WSL Docker tabs), it includes a shortcut to the WSL2 tab.
func (a *App) dockerWSLSubsystemCard(c *ui.Context, st inventory.ToolState, compact bool) {
	w := st.Docker.WSL
	if w == nil {
		return
	}
	t, pal := c.Theme(), Colors(c.Theme())
	label, dot, bg, fg := wslStatusBadge(c, w.Status, w.Version)
	canUpdate := w.Path != "" && w.Status != inventory.WSLNotInstalled && w.Status != inventory.WSLNeedsReboot
	canShutdown := w.Status == inventory.WSLReady && w.RunningCount() > 0
	hasCompact := w.WSLTotalVHDXBytes() > 0

	listCardHeader(c, locales.WslSubsystemTitle(), func() {
		chip(c, dot, bg, fg, label)
	}, func() {
		if w.Version != "" {
			wslKVRow(c, locales.WslVersionRow(), w.Version, nil)
		}
		if w.KernelVersion != "" {
			wslKVRow(c, locales.WslKernelRow(), w.KernelVersion, nil)
		}
		if w.Status == inventory.WSLReady || w.ConfigExists {
			wslKVRow(c, locales.WslConfigRow(), wslConfigSummary(w.Config), func() {
				iconButton(c.Key("wsl-edit-config"), "sliders-horizontal", locales.WslConfigEdit()).
					Disabled(w.ConfigExists && w.ConfigRaw == "").
					OnClick(func() { a.wslConfig = newWSLConfigForm(w, a.Home) })
			})
		}
		if w.Status == inventory.WSLReady {
			running := w.RunningCount()
			total := w.WSLTotalVHDXBytes()
			summary := locales.WslRunningCount(running)
			if total > 0 {
				summary = locales.WslTotalDisk(formatBytes(total)) + " · " + summary
			}
			ui.Row(c).Padding(8, 16).AlignItems(ui.Center).BorderWidth(0, 0, 1, 0).BorderColor(pal.Line).Children(func() {
				clipped(c, summary).FontSize(11.5).TextColor(t.TextMuted).Grow(1)
			})
		}
		if compact || canUpdate || canShutdown {
			actions := ui.Row(c).Gap(8).Padding(10, 16).Wrap()
			if hasCompact {
				actions.BorderWidth(0, 0, 1, 0).BorderColor(pal.Line)
			}
			actions.Children(func() {
				if compact {
					ui.Button(c.Key("wsl-open-tab"), locales.WslTab()+" →").Height(26).FontSize(11.5).
						OnClick(func() { a.dockerTab = dockerTabWSL })
				}
				if canUpdate {
					ui.Button(c.Key("wsl-update-btn"), locales.WslUpdateBtn()).Height(26).FontSize(11.5).
						Disabled(a.op.running()).
						OnClick(func() { a.proposeWSLUpdate(w.Path, a.wslWebDownload) })
				}
				if canShutdown {
					ui.Button(c.Key("wsl-shutdown-all"), locales.WslShutdownAllBtn()).Height(26).FontSize(11.5).
						Disabled(a.op.running()).
						OnClick(func() { a.proposeWSLDistroAction(w.Path, "", ops.WSLActionShutdown) })
				}
			})
		}
		if hasCompact {
			btn := ui.ButtonBase(c.Key("wsl-compact-nav")).Row().Gap(8).Padding(9, 16).AlignItems(ui.Center).
				Label(locales.WslCompactLink()).Transition(colorFade)
			if btn.Hovered() {
				btn.Background(pal.RowHover)
			}
			btn.Children(func() {
				ui.Icon(c, Icon("hard-drive")).Size(14, 14).Shrink(0).TextColor(pal.TextFaint)
				clipped(c, locales.WslCompactLink()).FontSize(12).TextColor(t.Text).Grow(1)
				ui.Icon(c, Icon("chevron-right")).Size(14, 14).Shrink(0).TextColor(pal.TextFaint)
			}).OnClick(func() { a.openWSLCleanup() })
		}
	})
}

func wslKVRow(c *ui.Context, key, val string, action func()) {
	pal := Colors(c.Theme())
	ui.Row(c).Gap(8).Padding(8, 16).MinHeight(36).AlignItems(ui.Center).
		BorderWidth(0, 0, 1, 0).BorderColor(pal.Line).Children(func() {
		ui.Text(c, key).FontSize(12).TextColor(pal.TextFaint).SingleLine().Shrink(0)
		clipped(c, val).Font(FontMono).FontSize(12).Grow(1).TextAlign(ui.End)
		if action != nil {
			action()
		}
	})
}

func (a *App) dockerWSLRequirementsCard(c *ui.Context, w *inventory.WSLState) {
	t, pal := c.Theme(), Colors(c.Theme())
	listCard(c, locales.WslRequirementsTitle(), "", func() {
		if w.WindowsBuild > 0 {
			ok := w.WindowsBuild >= 19041
			text := locales.WslReqBuildOk(w.WindowsBuild)
			iconName, color := "circle-check", t.Success
			if !ok {
				text = locales.WslReqBuildOld(w.WindowsBuild)
				iconName, color = "circle-alert", t.Warning
			}
			ui.Row(c).Gap(10).Padding(10, 16).AlignItems(ui.Center).
				BorderWidth(0, 0, 1, 0).BorderColor(pal.Line).Children(func() {
				ui.Icon(c, Icon(iconName)).Size(15, 15).Shrink(0).TextColor(color)
				ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
					ui.Text(c, locales.WslReqBuild()).FontSize(12).FontWeight(500)
					ui.Text(c, text).FontSize(11.5).TextColor(t.TextMuted).Wrap()
				})
			})
		}
		ui.Row(c).Gap(10).Padding(10, 16).AlignItems(ui.Start).Children(func() {
			ui.Icon(c, Icon("cpu")).Size(15, 15).Shrink(0).TextColor(pal.TextFaint).Padding(2, 0, 0, 0)
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Text(c, locales.WslReqVirt()).FontSize(12).FontWeight(500)
				ui.Text(c, locales.WslReqVirtDesc()).FontSize(11.5).TextColor(t.TextMuted).Wrap()
			})
		})
	})
}

// wslConfigDialog renders the modal editor for %USERPROFILE%\.wslconfig with a live diff preview.
func (a *App) wslConfigDialog(c *ui.Context) {
	d := &a.wslConfig
	if !d.open {
		return
	}
	t, pal := c.Theme(), Colors(c.Theme())
	dialogBase(c.Key("wsl-config-dialog"), &d.open, func(backdrop, panel ui.Element) {
		styleDialogPanel(backdrop, panel, t, 640)
		dialogHeader(c, locales.WslConfigDialogTitle(), locales.WslConfigDialogLead(d.path), "wsl-config-x", func() { d.open = false })

		autoOpt := locales.WslConfigAuto()
		memPresets := []string{"", "4GB", "8GB", "12GB", "16GB", "24GB", "32GB"}
		cpuOpts := []string{autoOpt}
		maxCPU := max(runtime.NumCPU(), 4)
		for _, n := range []int{2, 4, 6, 8, 12, 16} {
			if n <= maxCPU {
				cpuOpts = append(cpuOpts, strconv.Itoa(n))
			}
		}
		if d.processors != "" && !slices.Contains(cpuOpts, d.processors) {
			cpuOpts = append(cpuOpts, d.processors)
		}
		swapOpts := []string{autoOpt, "0", "2GB", "4GB", "8GB"}
		if d.swap != "" && !slices.Contains(swapOpts, d.swap) {
			swapOpts = append(swapOpts, d.swap)
		}
		reclaimOpts := []string{autoOpt, "gradual", "dropcache", "disabled"}
		netModes := []string{"", "nat", "mirrored"}

		var plan ops.Plan
		var changed bool
		var err error

		ui.Scroll(c).MaxHeight(460).Children(func() {
			ui.Column(c).Padding(14, dialogPadX, 12, dialogPadX).Gap(12).Children(func() {
				// Memory preset chips
				ui.Column(c).Gap(6).Children(func() {
					ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
						ui.Text(c, locales.WslConfigMemory()).FontSize(13).FontWeight(500).Grow(1)
						if total := sysenv.TotalMemoryBytes(); total > 0 {
							ui.Text(c, locales.WslConfigMemoryHint(formatBytes(int64(total)))).FontSize(11).TextColor(pal.TextFaint).SingleLine()
						}
					})
					ui.Row(c).Gap(6).Wrap().Children(func() {
						for _, preset := range memPresets {
							val := preset
							lbl := val
							if lbl == "" {
								lbl = autoOpt
							}
							selected := strings.EqualFold(d.memory, val)
							btn := ui.ButtonBase(c.Key("wsl-mem-"+cmp.Or(val, "auto"))).
								Padding(5, 10).Radius(6).BorderWidth(1).Label(lbl).Transition(colorFade)
							if selected {
								btn.Background(pal.AccentSoft).BorderColor(Accent)
							} else {
								btn.Background(t.Background).BorderColor(pal.Divider)
							}
							btn.Children(func() {
								txt := ui.Text(c, lbl).Font(FontMono).FontSize(12).SingleLine()
								if selected {
									txt.TextColor(pal.AccentInk).FontWeight(600)
								}
							}).OnClick(func() { d.memory = val })
						}
					})
				})

				// CPU + Swap selects side-by-side
				ui.Row(c).Gap(12).Wrap().Children(func() {
					ui.Column(c).Grow(1).MinWidth(180).Gap(4).Children(func() {
						ui.Text(c, locales.WslConfigProcessors()).FontSize(12.5).FontWeight(500)
						sel := cmp.Or(d.processors, autoOpt)
						if styledSelect(c.Key("wsl-cpu-sel"), &sel, cpuOpts).Changed() {
							if sel == autoOpt {
								d.processors = ""
							} else {
								d.processors = sel
							}
						}
					})
					ui.Column(c).Grow(1).MinWidth(180).Gap(4).Children(func() {
						ui.Text(c, locales.WslConfigSwap()).FontSize(12.5).FontWeight(500)
						sel := cmp.Or(d.swap, autoOpt)
						if styledSelect(c.Key("wsl-swap-sel"), &sel, swapOpts).Changed() {
							if sel == autoOpt {
								d.swap = ""
							} else {
								d.swap = sel
							}
						}
					})
				})

				// Auto memory reclaim
				ui.Column(c).Gap(4).Children(func() {
					ui.Text(c, locales.WslConfigReclaim()).FontSize(12.5).FontWeight(500)
					sel := cmp.Or(d.reclaim, autoOpt)
					if styledSelect(c.Key("wsl-reclaim-sel"), &sel, reclaimOpts).Changed() {
						if sel == autoOpt {
							d.reclaim = ""
						} else {
							d.reclaim = sel
						}
					}
					ui.Text(c, locales.WslConfigReclaimDesc()).FontSize(11).TextColor(pal.TextFaint).Wrap()
				})

				// Networking mode
				ui.Column(c).Gap(6).Children(func() {
					ui.Text(c, locales.WslConfigNetworking()).FontSize(12.5).FontWeight(500)
					netIdx := 0
					for i, m := range netModes {
						if strings.EqualFold(d.networkingMode, m) {
							netIdx = i
						}
					}
					segments(c, "wsl-net-mode", &netIdx, []segment{
						{autoOpt, ""},
						{"NAT", ""},
						{"Mirrored", ""},
					})
					d.networkingMode = netModes[netIdx]
				})

				// DNS tunneling toggle
				ui.Row(c.Key("wsl-dns-row")).MinHeight(38).AlignItems(ui.Center).Gap(12).
					Padding(8, 0, 2, 0).BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).Children(func() {
					ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
						ui.Text(c, locales.WslConfigDNSTunneling()).FontSize(13)
						ui.Text(c, locales.WslConfigDNSTunnelingHint()).FontSize(11.5).TextColor(t.TextMuted).Wrap()
					})
					if toggle(c, "wsl-dns-toggle", &d.dnsTunneling).Label(locales.WslConfigDNSTunneling()).Changed() {
						d.dnsConfigured = true
					}
				})

				// Restart WSL after saving checkbox
				ui.Column(c).Gap(3).Padding(8, 0, 0, 0).BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).Children(func() {
					ui.Checkbox(c.Key("wsl-restart-after"), &d.restartAfter, locales.WslConfigRestartAfter())
					ui.Text(c, locales.WslConfigRestartHint()).FontSize(11).TextColor(pal.TextFaint).Padding(0, 0, 0, 24).Wrap()
				})
			})

			plan, changed, err = ops.UpdateWSLConfigPlan(d.wslExe, d.path, []byte(d.raw), d.exists, d.config(), d.restartAfter, a.wslVerify())
			if err == nil && changed {
				a.operationPlan(c, plan)
			} else if err == nil {
				ui.Row(c).Padding(8, dialogPadX, 14, dialogPadX).Children(func() {
					ui.Text(c, locales.WslConfigNoChanges()).FontSize(12).TextColor(pal.TextFaint)
				})
			}
		})

		dialogFooter(c, func() {
			ui.Button(c.Key("wsl-cfg-cancel"), locales.Cancel()).Height(controlHeight).OnClick(func() { d.open = false })
			ui.PrimaryButton(c.Key("wsl-cfg-save"), locales.WslConfigSaveAction()).Height(controlHeight).
				Disabled(err != nil || !changed || a.RunPlan == nil || a.op.running()).
				OnClick(func() {
					d.open = false
					a.Propose(plan)
					a.startOperation()
				})
		})
	})
}

// wslDistroDialog renders the modal for installing an additional WSL2 distribution.
func (a *App) wslDistroDialog(c *ui.Context) {
	d := &a.wslDistro
	if !d.open {
		return
	}
	t, pal := c.Theme(), Colors(c.Theme())
	dialogBase(c.Key("wsl-distro-dialog"), &d.open, func(backdrop, panel ui.Element) {
		styleDialogPanel(backdrop, panel, t, 520)
		dialogHeader(c, locales.WslDistroDialogTitle(), locales.WslDistroDialogLead(), "wsl-distro-x", func() { d.open = false })
		ui.Column(c).Padding(16, dialogPadX, 16, dialogPadX).Gap(12).Children(func() {
			ui.Column(c).Gap(6).Children(func() {
				for _, preset := range wslDistroPresets {
					name := preset
					selected := d.distro == name
					btn := ui.ButtonBase(c.Key("wsl-pick-"+name)).Row().Gap(10).Padding(10, 12).Radius(8).
						BorderWidth(1).AlignItems(ui.Center).Label(name).Transition(colorFade)
					if selected {
						btn.Background(pal.AccentSoft).BorderColor(Accent)
					} else {
						btn.Background(t.Background).BorderColor(pal.Divider)
					}
					btn.Children(func() {
						wslDistroTile(c, name, 28)
						ui.Text(c, name).Font(FontMono).FontSize(13).FontWeight(500).Grow(1)
						if selected {
							ui.Icon(c, Icon("check")).Size(15, 15).TextColor(pal.AccentInk)
						}
					}).OnClick(func() { d.distro = name })
				}
			})
			ui.Column(c).Gap(4).Children(func() {
				ui.Checkbox(c.Key("wsl-distro-web-dl"), &d.webDownload, locales.WslWebDownloadLabel())
				ui.Text(c, locales.WslWebDownloadHint()).FontSize(11).TextColor(pal.TextFaint).Padding(0, 0, 0, 24).Wrap()
			})
		})
		dialogFooter(c, func() {
			ui.Button(c.Key("wsl-distro-cancel"), locales.Cancel()).Height(controlHeight).OnClick(func() { d.open = false })
			ui.PrimaryButton(c.Key("wsl-distro-install"), locales.WslInstallDistroAction(d.distro)).Height(controlHeight).
				Disabled(d.distro == "" || a.op.running()).
				OnClick(func() {
					distro := d.distro
					exe := d.wslExe
					web := d.webDownload
					a.wslWebDownload = web
					d.open = false
					a.proposeWSLDistroInstall(exe, distro, web)
				})
		})
	})
}

func (a *App) wslVerify() func(context.Context) (string, error) {
	detectDocker := a.detect("docker")
	return func(ctx context.Context) (string, error) {
		if detectDocker != nil {
			_, _ = detectDocker(ctx)
		}
		return "", nil
	}
}

func (a *App) openWSLTerminal(wslExe, distro string) {
	if a.RunScriptInTerminal == nil {
		return
	}
	exe := cmp.Or(wslExe, "wsl.exe")
	a.RunScriptInTerminal("", []string{exe, "-d", distro}, func(err error) {
		if err != nil {
			a.planErr = err.Error()
		}
	})
}

func (a *App) openWSLCleanup() {
	if idx := slices.Index(cleanupGroups, cleanup.WSL); idx >= 0 {
		a.cleanupTab = idx + 1
	} else {
		a.cleanupTab = 0
	}
	a.router.Push(cleanupPage)
}

func (a *App) proposeWSLInstall(wslExe string, webDownload bool) {
	a.Propose(ops.InstallWSLPlan(wslExe, webDownload, a.wslVerify()))
}

func (a *App) proposeWSLDistroInstall(wslExe, distro string, webDownload bool) {
	plan, err := ops.InstallWSLDistroPlan(wslExe, distro, webDownload, a.wslVerify())
	a.proposeOrSay(plan, err)
}

func (a *App) proposeWSLUpdate(wslExe string, webDownload bool) {
	a.Propose(ops.UpdateWSLPlan(wslExe, webDownload, a.wslVerify()))
}

func (a *App) proposeWSLDistroAction(wslExe, distro string, action ops.WSLAction) {
	plan, err := ops.WSLDistroPlan(wslExe, distro, action, a.wslVerify())
	a.proposeOrSay(plan, err)
}

func (a *App) proposeWSLDockerEngine(st inventory.ToolState, distro string) {
	w := st.Docker.WSL
	dockerCLI := ""
	if i := inventory.TerminalCopy(st.Installations); i >= 0 {
		dockerCLI = st.Installations[i].Path
	}
	wingetPath := ""
	for _, m := range a.packageManagers() {
		if m.ID == "winget" && m.Path != "" {
			wingetPath = m.Path
			break
		}
	}
	ctxName := "wsl-" + distro
	ctxExists := slices.ContainsFunc(st.Docker.Contexts, func(k inventory.DockerContext) bool {
		return strings.EqualFold(k.Name, ctxName)
	})
	detectDocker := a.detect("docker")
	plan, err := ops.DockerEngineInWSLPlan(w.Path, dockerCLI, wingetPath, distro, ctxExists, func(ctx context.Context) (string, error) {
		if detectDocker != nil {
			_, _ = detectDocker(ctx)
		}
		return locales.WslDockerVerified(distro), nil
	})
	a.proposeOrSay(plan, err)
}
