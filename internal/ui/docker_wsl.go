package ui

import (
	"cmp"
	"context"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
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

func wslStatusBadge(st inventory.WSLStatus, version string) (string, s.Color, s.Color, s.Color) {
	switch st {
	case inventory.WSLReady:
		label := locales.WslStatusReady(cmp.Or(version, "2"))
		return label, s.Palette.Success, pal.SuccessSoft, pal.SuccessText
	case inventory.WSLNeedsReboot:
		return locales.WslStatusNeedsReboot(), s.Palette.Warning, pal.WarningSoft, pal.WarningText
	case inventory.WSLNeedsUpdate:
		return locales.WslStatusNeedsUpdate(), s.Palette.Warning, pal.WarningSoft, pal.WarningText
	case inventory.WSLNoDistros:
		return locales.WslStatusNoDistros(), pal.Info, pal.InfoSoft, pal.InfoText
	default:
		return locales.WslStatusNotInstalled(), pal.TextFaint, pal.Subtle, s.Palette.TextMuted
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

func (a *App) dockerWSLHeaderCTA(st inventory.ToolState) bool {
	if st.Docker == nil || st.Docker.WSL == nil || a.dockerTab != dockerTabWSL {
		return false
	}
	w := st.Docker.WSL
	switch w.Status {
	case inventory.WSLNotInstalled:
		disabled := w.WindowsBuild > 0 && w.WindowsBuild < 19041
		ui.PrimaryButton(locales.WslStep1Action()).Key("wsl-header-install").Style(s.Height(controlHeight)).
			Disabled(disabled || a.op.running()).
			OnClick(func() { a.proposeWSLInstall(w.Path, a.wslWebDownload) })
		return true
	case inventory.WSLNeedsUpdate:
		ui.PrimaryButton(locales.WslStep1UpdateAction()).Key("wsl-header-update").Style(s.Height(controlHeight)).
			Disabled(a.op.running()).
			OnClick(func() { a.proposeWSLUpdate(w.Path, a.wslWebDownload) })
		return true
	case inventory.WSLReady:
		if distro, ok := w.PreferredDockerDistro(); ok {
			if _, hasCtx := wslHasDockerContext(st.Docker); !hasCtx && !wslHasDesktopEngine(st.Docker) {
				ui.PrimaryButton(locales.WslDockerHeroAction()).Key("wsl-header-docker").Style(s.Height(controlHeight)).
					Disabled(a.op.running()).
					OnClick(func() { a.proposeWSLDockerEngine(st, distro.Name) })
				return true
			}
		}
	}
	return false
}

// dockerWSLTab renders the left column of the Docker -> WSL2 tab.
func (a *App) dockerWSLTab(st inventory.ToolState) {
	w := st.Docker.WSL
	if w == nil {
		return
	}
	if w.Status != inventory.WSLReady {
		a.dockerWSLOnboarding(w)
		return
	}

	// Offer native Docker Engine in WSL2 hero card when Docker Desktop is not installed
	// and no wsl-* context is configured yet.
	if distro, ok := w.PreferredDockerDistro(); ok {
		if _, hasCtx := wslHasDockerContext(st.Docker); !hasCtx && !wslHasDesktopEngine(st.Docker) {
			a.dockerWSLHeroCard(st, distro.Name)
		}
	}
	a.dockerWSLDistrosCard(st, w)
	toolNote(locales.WslReadOnlyNote())
}

func (a *App) dockerWSLHeroCard(st inventory.ToolState, distro string) {
	ui.Column().Key("wsl-docker-hero").Style(s.Radius(12), s.Overflow(s.Clip), ui.GradientFill(ui.LinearGradient{Angle: 150, Stops: []ui.GradientStop{
		{Color: pal.HeroFrom, At: 0}, {Color: pal.HeroMid, At: 1},
	}}), s.BorderWidth(1), s.BorderColor(pal.HeroBorder)).Children(func() {
		ui.Row().Style(s.Gap(14), s.Padding(16, 16, 16, 18), s.Align(s.Center), s.Wrap(narrow)).Children(func() {
			hearthBadge(36, 9)
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(4)).Children(func() {
				ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
					ui.Text(locales.WslDockerHeroTitle()).Style(s.FontSize(14), s.FontWeight(700))
					chip(s.Palette.Success, pal.SuccessSoft, pal.SuccessText, locales.ColimaRecommended())
				})
				ui.Text(locales.WslDockerHeroDesc(distro)).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			})
			ui.PrimaryButton(locales.WslDockerHeroAction()).Key("wsl-hero-install-docker").Style(s.Height(controlHeight)).
				Disabled(a.op.running()).
				OnClick(func() { a.proposeWSLDockerEngine(st, distro) })
		})
	})
}

func (a *App) dockerWSLDistrosCard(st inventory.ToolState, w *inventory.WSLState) {
	filter := strings.ToLower(strings.TrimSpace(a.dockerFilter))
	var rows []inventory.WSLDistro
	for _, d := range w.Distros {
		if filter == "" || strings.Contains(strings.ToLower(d.Name+" "+d.State), filter) {
			rows = append(rows, d)
		}
	}
	listCardHeader(locales.WslDistrosTitle(), func() {
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			if ctxName, ok := wslHasDockerContext(st.Docker); ok {
				chip(s.Palette.Success, pal.SuccessSoft, pal.SuccessText, locales.WslDockerReadyBadge()+" · "+ctxName)
			}
			ui.Button(locales.WslAddDistroBtn()).Key("wsl-add-distro").Style(s.Height(26), s.FontSize(11.5)).
				Disabled(a.op.running()).
				OnClick(func() {
					a.wslDistro = wslDistroForm{
						open:        true,
						wslExe:      w.Path,
						distro:      wslDistroPresets[0],
						webDownload: a.wslWebDownload,
					}
					a.NotifyDocker()
				})
		})
	}, func() {
		if len(rows) == 0 {
			cardNote(locales.DockerNoMatches())
			return
		}
		for _, d := range rows {
			a.dockerWSLDistroRow(w, d)
		}
	})
}

func (a *App) dockerWSLDistroRow(w *inventory.WSLState, d inventory.WSLDistro) {
	running := d.State == "Running"
	row := ui.Row().Key("wsl-distro:"+d.Name).Style(s.Gap(10), s.Padding(8, 16), s.MinHeight(50), s.Align(s.Center), s.BorderColor(pal.Line), s.BorderWidth(0, 0, 1, 0), s.Wrap(narrow))
	row.Children(func() {
		wslDistroTile(d.Name, 30)
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Wrap(true)).Children(func() {
				clipped(d.Name).Style(s.Font(FontMono), s.FontSize(13), s.FontWeight(500))
				if d.Default {
					ui.Text(locales.WslDefaultBadge()).Style(s.FontSize(10), s.FontWeight(500), s.TextColor(pal.AccentInk), s.SingleLine(true), s.NoShrink(true), s.Padding(1, 6), s.Radius(4), s.Background(pal.AccentSoft))
				}
				if d.System {
					ui.Text(locales.WslSystemBadge()).Style(s.FontSize(10), s.FontWeight(500), s.TextColor(s.Palette.
						TextMuted), s.SingleLine(true), s.NoShrink(true), s.Padding(1, 6), s.Radius(4), s.Background(pal.Subtle))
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
			clipped(meta).Style(s.FontSize(11), s.TextColor(pal.TextFaint))
		})
		// Status pill
		dotColor, bg, fg, statusLabel := pal.TextFaint, pal.Subtle, s.Palette.TextMuted, locales.WslStatusStopped()
		if running {
			dotColor, bg, fg, statusLabel = s.Palette.Success, pal.SuccessSoft, pal.SuccessText, locales.WslStatusRunning()
		} else if d.State == "Installing" {
			dotColor, bg, fg, statusLabel = pal.Info, pal.InfoSoft, pal.InfoText, locales.WslStatusInstalling()
		}
		chip(dotColor, bg, fg, statusLabel)

		// Routine actions
		if !d.System {
			ui.Row().Style(s.Gap(6), s.Align(s.Center), s.NoShrink(true)).Children(func() {
				if a.RunScriptInTerminal != nil {
					termLabel := locales.WslTerminalBtn()
					if !running {
						termLabel = locales.WslStartInTerminal()
					}
					ui.Button(termLabel).Key("wsl-term").Style(s.Height(26), s.FontSize(11.5)).
						OnClick(func() { a.openWSLTerminal(w.Path, d.Name) })
				}
				if running {
					ui.Button(locales.WslStopBtn()).Key("wsl-stop").Style(s.Height(26), s.FontSize(11.5)).
						Disabled(a.op.running()).
						OnClick(func() { a.proposeWSLDistroAction(w.Path, d.Name, ops.WSLActionTerminate) })
				}
				hasCleanup := d.VHDXPath != "" && d.VHDXBytes > 0
				if !d.Default || hasCleanup {
					rowMenu(iconButton("ellipsis", locales.MoreActions()), func(m *ui.Menu) {
						if !d.Default {
							m.Item(locales.WslSetDefault()).Icon(menuIcon("star")).OnClick(func() {
								a.proposeWSLDistroAction(w.Path, d.Name, ops.WSLActionSetDefault)
							})
						}
						if hasCleanup {
							m.Item(locales.WslOpenCleanup()).Icon(menuIcon("hard-drive")).OnClick(func() {
								a.openWSLCleanup()
							})
						}
					})
				}
			})
		}
	})
}

func wslDistroTile(name string, size float32) {
	iconSize := size * 0.62
	ui.Box().Style(s.Width(size), s.Height(size), s.NoShrink(true), s.Radius(size*0.25), s.Align(s.Center), s.Justify(s.Center), s.Background(pal.Subtle), s.BorderWidth(1), s.BorderColor(pal.Line)).Children(func() {
		if slug := dockerImageBrand(name); slug != "" {
			iconOrLogo("brand/"+slug, iconSize, pal.TextFaint)
		} else {
			ui.Icon(Icon("terminal")).Style(s.Width(iconSize), s.Height(iconSize), s.TextColor(pal.TextFaint))
		}
	})
}

func (a *App) dockerWSLOnboarding(w *inventory.WSLState) {
	oldBuild := w.WindowsBuild > 0 && w.WindowsBuild < 19041
	step1Done := w.Status == inventory.WSLNoDistros
	needsReboot := w.Status == inventory.WSLNeedsReboot
	needsUpdate := w.Status == inventory.WSLNeedsUpdate

	if needsReboot {
		ui.Row().Key("wsl-reboot-banner").Style(s.Gap(10), s.Padding(12, 16), s.Radius(10), s.Background(pal.WarningSoft), s.BorderWidth(1), s.BorderColor(s.Palette.Warning.Alpha(0.35)), s.Align(s.Start)).Children(func() {
			ui.Icon(Icon("triangle-alert")).Style(s.Width(16), s.Height(16), s.NoShrink(true), s.TextColor(pal.WarningText), s.Padding(2, 0, 0, 0))
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
				ui.Text(locales.WslRebootBannerTitle()).Style(s.FontSize(13), s.FontWeight(600), s.TextColor(pal.WarningText))
				ui.Text(locales.WslRebootBannerText()).Style(s.FontSize(12), s.TextColor(pal.WarningText))
			})
		})
	}
	if oldBuild {
		warningRow(locales.WslOldBuildBanner(w.WindowsBuild))
	}

	webDlSig := ui.NewSignal(a.wslWebDownload)

	ui.Column().Key("wsl-onboarding-card").Style(s.Radius(12), s.Overflow(s.Clip), s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(pal.Divider)).Children(func() {
		ui.Column().Style(s.Gap(4), s.Padding(16, 18, 14, 18), s.BorderColor(pal.Line), s.BorderWidth(0, 0, 1, 0)).Children(func() {
			ui.Text(locales.WslSetupTitle()).Style(s.FontSize(15), s.FontWeight(700))
			ui.Text(locales.WslSetupLead()).Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted))
		})

		// Step 1: WSL2 subsystem
		ui.Column().Key("wsl-step-1").Style(s.Gap(10), s.Padding(14, 18), s.BorderColor(pal.Line), s.BorderWidth(0, 0, 1, 0)).Children(func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
				ui.Text(locales.WslStep1Title()).Style(s.FontSize(13.5), s.FontWeight(600), s.Grow(1), s.MinWidth(0))
				if step1Done {
					chip(s.Palette.Success, pal.SuccessSoft, pal.SuccessText, locales.WslStep1Done())
				} else {
					label, dot, bg, fg := wslStatusBadge(w.Status, w.Version)
					chip(dot, bg, fg, label)
				}
			})
			ui.Text(locales.WslStep1Desc()).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			if !step1Done {
				ui.Column().Style(s.Gap(4)).Children(func() {
					ui.Checkbox(webDlSig, locales.WslWebDownloadLabel()).Key("wsl-web-dl").
						OnChange(func() { a.wslWebDownload = webDlSig.Peek(); a.NotifyDocker() })
					ui.Text(locales.WslWebDownloadHint()).Style(s.FontSize(11), s.TextColor(pal.TextFaint), s.Padding(0, 0, 0, 24))
				})
				ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
					if needsUpdate {
						ui.PrimaryButton(locales.WslStep1UpdateAction()).Key("wsl-step1-update").Style(s.Height(controlHeight)).
							Disabled(a.op.running()).
							OnClick(func() { a.proposeWSLUpdate(w.Path, a.wslWebDownload) })
					} else {
						ui.PrimaryButton(locales.WslStep1Action()).Key("wsl-step1-install").Style(s.Height(controlHeight)).
							Disabled(oldBuild || needsReboot || a.op.running()).
							OnClick(func() { a.proposeWSLInstall(w.Path, a.wslWebDownload) })
					}
				})
			}
		})

		// Step 2: Linux distribution
		ui.Column().Key("wsl-step-2").Style(s.Gap(10), s.Padding(14, 18), s.BorderColor(pal.Line), s.BorderWidth(0, 0, 1, 0)).Children(func() {
			ui.Text(locales.WslStep2Title()).Style(s.FontSize(13.5), s.FontWeight(600))
			ui.Text(locales.WslStep2Desc()).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			ui.Row().Style(s.Gap(8), s.Wrap(true)).Children(func() {
				for _, preset := range wslDistroPresets {
					name := preset
					if step1Done && name == wslDistroPresets[0] {
						ui.PrimaryButton(locales.WslStep2Install(name)).Key("wsl-install-" + name).Style(s.Height(controlHeight)).
							Disabled(a.op.running()).
							OnClick(func() { a.proposeWSLDistroInstall(w.Path, name, a.wslWebDownload) })
					} else {
						ui.Button(locales.WslStep2Install(name)).Key("wsl-install-" + name).Style(s.Height(controlHeight)).
							Disabled(!step1Done || a.op.running()).
							OnClick(func() { a.proposeWSLDistroInstall(w.Path, name, a.wslWebDownload) })
					}
				}
			})
			ui.Text(locales.WslStep2OpenHint()).Style(s.FontSize(11), s.TextColor(pal.TextFaint))
		})

		// Step 3: Docker Engine & .wslconfig
		ui.Column().Key("wsl-step-3").Style(s.Gap(4), s.Padding(14, 18)).Children(func() {
			ui.Text(locales.WslStep3Title()).Style(s.FontSize(13.5), s.FontWeight(600), s.TextColor(pal.TextFaint))
			ui.Text(locales.WslStep3Desc()).Style(s.FontSize(12), s.TextColor(pal.TextFaint))
		})
	})
}

// dockerWSLSidebar renders the right column on the Docker -> WSL2 tab.
func (a *App) dockerWSLSidebar(st inventory.ToolState) {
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
		a.dockerWSLSubsystemCard(st, false)
	}
	if w.Status != inventory.WSLReady {
		a.dockerWSLRequirementsCard(w)
	}
}

// dockerWSLSubsystemCard renders the WSL2 summary/controls card.
// When compact is true (shown on non-WSL Docker tabs), it includes a shortcut to the WSL2 tab.
func (a *App) dockerWSLSubsystemCard(st inventory.ToolState, compact bool) {
	w := st.Docker.WSL
	if w == nil {
		return
	}
	label, dot, bg, fg := wslStatusBadge(w.Status, w.Version)
	canUpdate := w.Path != "" && w.Status != inventory.WSLNotInstalled && w.Status != inventory.WSLNeedsReboot
	canShutdown := w.Status == inventory.WSLReady && w.RunningCount() > 0
	hasCompact := w.WSLTotalVHDXBytes() > 0

	listCardHeader(locales.WslSubsystemTitle(), func() {
		chip(dot, bg, fg, label)
	}, func() {
		if w.Version != "" {
			wslKVRow(locales.WslVersionRow(), w.Version, nil)
		}
		if w.KernelVersion != "" {
			wslKVRow(locales.WslKernelRow(), w.KernelVersion, nil)
		}
		if w.Status == inventory.WSLReady || w.ConfigExists {
			wslKVRow(locales.WslConfigRow(), wslConfigSummary(w.Config), func() {
				iconButton("sliders-horizontal", locales.WslConfigEdit()).
					Disabled(w.ConfigExists && w.ConfigRaw == "").
					OnClick(func() {
						a.wslConfig = newWSLConfigForm(w, a.Home)
						a.NotifyDocker()
					})
			})
		}
		if w.Status == inventory.WSLReady {
			running := w.RunningCount()
			total := w.WSLTotalVHDXBytes()
			summary := locales.WslRunningCount(running)
			if total > 0 {
				summary = locales.WslTotalDisk(formatBytes(total)) + " · " + summary
			}
			ui.Row().Style(s.Padding(8, 16), s.Align(s.Center), s.BorderColor(pal.Line), s.BorderWidth(0, 0, 1, 0)).Children(func() {
				clipped(summary).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.Grow(1))
			})
		}
		if compact || canUpdate || canShutdown {
			actions := ui.Row().Style(s.Gap(8), s.Padding(10, 16), s.Wrap(true))
			if hasCompact {
				actions.Style(s.BorderWidth(0, 0, 1, 0), s.BorderColor(pal.Line))
			}
			actions.Children(func() {
				if compact {
					ui.Button(locales.WslTab()+" →").Key("wsl-open-tab").Style(s.Height(26), s.FontSize(11.5)).
						OnClick(func() {
							a.dockerTab = dockerTabWSL
							a.NotifyDocker()
						})
				}
				if canUpdate {
					ui.Button(locales.WslUpdateBtn()).Key("wsl-update-btn").Style(s.Height(26), s.FontSize(11.5)).
						Disabled(a.op.running()).
						OnClick(func() { a.proposeWSLUpdate(w.Path, a.wslWebDownload) })
				}
				if canShutdown {
					ui.Button(locales.WslShutdownAllBtn()).Key("wsl-shutdown-all").Style(s.Height(26), s.FontSize(11.5)).
						Disabled(a.op.running()).
						OnClick(func() { a.proposeWSLDistroAction(w.Path, "", ops.WSLActionShutdown) })
				}
			})
		}
		if hasCompact {
			btn := ui.ButtonBase().Key("wsl-compact-nav").Style(s.Direction(s.Horizontal), s.Gap(8), s.Padding(9, 16), s.Align(s.Center), s.Hover(s.Background(pal.RowHover)), colorFade).
				Label(locales.WslCompactLink())
			btn.Children(func() {
				ui.Icon(Icon("hard-drive")).Style(s.Width(14), s.Height(14), s.NoShrink(true), s.TextColor(pal.TextFaint))
				clipped(locales.WslCompactLink()).Style(s.FontSize(12), s.TextColor(s.Palette.Text), s.Grow(1))
				ui.Icon(Icon("chevron-right")).Style(s.Width(14), s.Height(14), s.NoShrink(true), s.TextColor(pal.TextFaint))
			}).OnClick(func() { a.openWSLCleanup() })
		}
	})
}

func wslKVRow(key, val string, action func()) {
	ui.Row().Style(s.Gap(8), s.Padding(8, 16), s.MinHeight(36), s.Align(s.Center), s.BorderColor(pal.Line), s.BorderWidth(0, 0, 1, 0)).Children(func() {
		ui.Text(key).Style(s.FontSize(12), s.TextColor(pal.TextFaint), s.SingleLine(true), s.NoShrink(true))
		clipped(val).Style(s.Font(FontMono), s.FontSize(12), s.Grow(1), s.TextAlign(s.End))
		if action != nil {
			action()
		}
	})
}

func (a *App) dockerWSLRequirementsCard(w *inventory.WSLState) {
	listCard(locales.WslRequirementsTitle(), "", func() {
		if w.WindowsBuild > 0 {
			ok := w.WindowsBuild >= 19041
			text := locales.WslReqBuildOk(w.WindowsBuild)
			iconName, color := "circle-check", s.Palette.Success
			if !ok {
				text = locales.WslReqBuildOld(w.WindowsBuild)
				iconName, color = "circle-alert", s.Palette.Warning
			}
			ui.Row().Style(s.Gap(10), s.Padding(10, 16), s.Align(s.Center), s.BorderColor(pal.Line), s.BorderWidth(0, 0, 1, 0)).Children(func() {
				ui.Icon(Icon(iconName)).Style(s.Width(15), s.Height(15), s.NoShrink(true), s.TextColor(color))
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
					ui.Text(locales.WslReqBuild()).Style(s.FontSize(12), s.FontWeight(500))
					ui.Text(text).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
				})
			})
		}
		ui.Row().Style(s.Gap(10), s.Padding(10, 16), s.Align(s.Start)).Children(func() {
			ui.Icon(Icon("cpu")).Style(s.Width(15), s.Height(15), s.NoShrink(true), s.TextColor(pal.TextFaint), s.Padding(2, 0, 0, 0))
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
				ui.Text(locales.WslReqVirt()).Style(s.FontSize(12), s.FontWeight(500))
				ui.Text(locales.WslReqVirtDesc()).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
			})
		})
	})
}

// wslConfigDialog renders the modal editor for %USERPROFILE%\.wslconfig with a live diff preview.
func (a *App) wslConfigDialog() {
	d := &a.wslConfig
	openSig := boundSignal(func() bool {
		a.readDocker()
		return d.open
	}, func(v bool) {
		d.open = v
		a.NotifyDocker()
	})
	dialogBase(openSig, func(backdrop, panel ui.Element) {
		styleDialogPanel(backdrop, panel, 640)
		dialogHeader(locales.WslConfigDialogTitle(), locales.WslConfigDialogLead(d.path), "wsl-config-x", func() { openSig.Set(false) })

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

		netIdx := 0
		for i, m := range netModes {
			if strings.EqualFold(d.networkingMode, m) {
				netIdx = i
				break
			}
		}
		cpuSig := ui.NewSignal(cmp.Or(d.processors, autoOpt))
		swapSig := ui.NewSignal(cmp.Or(d.swap, autoOpt))
		reclaimSig := ui.NewSignal(cmp.Or(d.reclaim, autoOpt))
		netIdxSig := ui.NewSignal(netIdx)
		dnsSig := ui.NewSignal(d.dnsTunneling)
		restartSig := ui.NewSignal(d.restartAfter)

		ui.ScrollView().Style(s.MaxHeight(460)).Children(func() {
			ui.Column().Style(s.Padding(14, dialogPadX, 12, dialogPadX), s.Gap(12)).Children(func() {
				// Memory preset chips
				ui.Column().Style(s.Gap(6)).Children(func() {
					ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
						ui.Text(locales.WslConfigMemory()).Style(s.FontSize(13), s.FontWeight(500), s.Grow(1))
						if total := sysenv.TotalMemoryBytes(); total > 0 {
							ui.Text(locales.WslConfigMemoryHint(formatBytes(int64(total)))).Style(s.FontSize(11), s.TextColor(pal.TextFaint), s.SingleLine(true))
						}
					})
					ui.Row().Style(s.Gap(6), s.Wrap(true)).Children(func() {
						for _, preset := range memPresets {
							val := preset
							lbl := val
							if lbl == "" {
								lbl = autoOpt
							}
							isSelected := func() bool {
								a.readDocker()
								return strings.EqualFold(d.memory, val)
							}
							btn := ui.ButtonBase().Key("wsl-mem-"+cmp.Or(val, "auto")).Style(
								s.Padding(5, 10), s.Radius(6), s.BorderWidth(1),
								s.Background(s.Palette.Background), s.BorderColor(pal.Divider),
								s.When(isSelected, s.Background(pal.AccentSoft), s.BorderColor(Accent)),
								colorFade,
							).Label(lbl)
							btn.Children(func() {
								ui.Text(lbl).Style(
									s.Font(FontMono), s.FontSize(12), s.SingleLine(true),
									s.When(isSelected, s.TextColor(pal.AccentInk), s.FontWeight(600)),
								)
							}).OnClick(func() {
								d.memory = val
								a.NotifyDocker()
							})
						}
					})
				})

				// CPU + Swap selects side-by-side
				ui.Row().Style(s.Gap(12), s.Wrap(true)).Children(func() {
					ui.Column().Style(s.Grow(1), s.MinWidth(180), s.Gap(4)).Children(func() {
						ui.Text(locales.WslConfigProcessors()).Style(s.FontSize(12.5), s.FontWeight(500))
						styledSelect(cpuSig, cpuOpts).OnChange(func() {
							if v := cpuSig.Peek(); v == autoOpt {
								d.processors = ""
							} else {
								d.processors = v
							}
							a.NotifyDocker()
						})
					})
					ui.Column().Style(s.Grow(1), s.MinWidth(180), s.Gap(4)).Children(func() {
						ui.Text(locales.WslConfigSwap()).Style(s.FontSize(12.5), s.FontWeight(500))
						styledSelect(swapSig, swapOpts).OnChange(func() {
							if v := swapSig.Peek(); v == autoOpt {
								d.swap = ""
							} else {
								d.swap = v
							}
							a.NotifyDocker()
						})
					})
				})

				// Auto memory reclaim
				ui.Column().Style(s.Gap(4)).Children(func() {
					ui.Text(locales.WslConfigReclaim()).Style(s.FontSize(12.5), s.FontWeight(500))
					styledSelect(reclaimSig, reclaimOpts).OnChange(func() {
						if v := reclaimSig.Peek(); v == autoOpt {
							d.reclaim = ""
						} else {
							d.reclaim = v
						}
						a.NotifyDocker()
					})
					ui.Text(locales.WslConfigReclaimDesc()).Style(s.FontSize(11), s.TextColor(pal.TextFaint))
				})

				// Networking mode
				ui.Column().Style(s.Gap(6)).Children(func() {
					ui.Text(locales.WslConfigNetworking()).Style(s.FontSize(12.5), s.FontWeight(500))
					segments("wsl-net-mode", netIdxSig, []segment{
						{autoOpt, ""},
						{"NAT", ""},
						{"Mirrored", ""},
					}).OnChange(func() {
						if i := netIdxSig.Peek(); i >= 0 && i < len(netModes) {
							d.networkingMode = netModes[i]
							a.NotifyDocker()
						}
					})
				})

				// DNS tunneling toggle
				ui.Row().Key("wsl-dns-row").Style(s.MinHeight(38), s.Align(s.Center), s.Gap(12), s.Padding(8, 0, 2, 0), s.BorderColor(pal.Line), s.BorderWidth(1, 0, 0, 0)).Children(func() {
					ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
						ui.Text(locales.WslConfigDNSTunneling()).Style(s.FontSize(13))
						ui.Text(locales.WslConfigDNSTunnelingHint()).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
					})
					toggle("wsl-dns-toggle", dnsSig).Label(locales.WslConfigDNSTunneling()).OnChange(func() {
						d.dnsTunneling = dnsSig.Peek()
						d.dnsConfigured = true
						a.NotifyDocker()
					})
				})

				// Restart WSL after saving checkbox
				ui.Column().Style(s.Gap(3), s.Padding(8, 0, 0, 0), s.BorderColor(pal.Line), s.BorderWidth(1, 0, 0, 0)).Children(func() {
					ui.Checkbox(restartSig, locales.WslConfigRestartAfter()).Key("wsl-restart-after").
						OnChange(func() { d.restartAfter = restartSig.Peek(); a.NotifyDocker() })
					ui.Text(locales.WslConfigRestartHint()).Style(s.FontSize(11), s.TextColor(pal.TextFaint), s.Padding(0, 0, 0, 24))
				})
			})

			ui.Dynamic(func() {
				a.readDocker()
				plan, changed, err := ops.UpdateWSLConfigPlan(d.wslExe, d.path, []byte(d.raw), d.exists, d.config(), d.restartAfter, a.wslVerify())
				if err == nil && changed {
					a.operationPlan(plan)
				} else if err == nil {
					ui.Row().Style(s.Padding(8, dialogPadX, 14, dialogPadX)).Children(func() {
						ui.Text(locales.WslConfigNoChanges()).Style(s.FontSize(12), s.TextColor(pal.TextFaint))
					})
				}
			})
		})

		dialogFooter(func() {
			ui.Button(locales.Cancel()).Key("wsl-cfg-cancel").Style(s.Height(controlHeight)).OnClick(func() { openSig.Set(false) })
			ui.PrimaryButton(locales.WslConfigSaveAction()).Key("wsl-cfg-save").Style(s.Height(controlHeight)).
				Disabled(func() bool {
					a.readDocker()
					a.readOps()
					_, changed, err := ops.UpdateWSLConfigPlan(d.wslExe, d.path, []byte(d.raw), d.exists, d.config(), d.restartAfter, a.wslVerify())
					return err != nil || !changed || a.RunPlan == nil || a.op.running()
				}).
				OnClick(func() {
					plan, changed, err := ops.UpdateWSLConfigPlan(d.wslExe, d.path, []byte(d.raw), d.exists, d.config(), d.restartAfter, a.wslVerify())
					if err != nil || !changed {
						return
					}
					openSig.Set(false)
					a.Propose(plan)
					a.startOperation()
				})
		})
	})
}

// wslDistroDialog renders the modal for installing an additional WSL2 distribution.
func (a *App) wslDistroDialog() {
	d := &a.wslDistro
	openSig := boundSignal(func() bool {
		a.readDocker()
		return d.open
	}, func(v bool) {
		d.open = v
		a.NotifyDocker()
	})
	dialogBase(openSig, func(backdrop, panel ui.Element) {
		webDlSig := ui.NewSignal(d.webDownload)
		styleDialogPanel(backdrop, panel, 520)
		dialogHeader(locales.WslDistroDialogTitle(), locales.WslDistroDialogLead(), "wsl-distro-x", func() { openSig.Set(false) })
		ui.Column().Style(s.Padding(16, dialogPadX, 16, dialogPadX), s.Gap(12)).Children(func() {
			ui.Column().Style(s.Gap(6)).Children(func() {
				for _, preset := range wslDistroPresets {
					name := preset
					isSelected := func() bool {
						a.readDocker()
						return d.distro == name
					}
					btn := ui.ButtonBase().Key("wsl-pick-"+name).Style(
						s.Direction(s.Horizontal), s.Gap(10), s.Padding(10, 12), s.Radius(8), s.BorderWidth(1), s.Align(s.Center),
						s.Background(s.Palette.Background), s.BorderColor(pal.Divider),
						s.When(isSelected, s.Background(pal.AccentSoft), s.BorderColor(Accent)),
						colorFade,
					).Label(name)
					btn.Children(func() {
						wslDistroTile(name, 28)
						ui.Text(name).Style(s.Font(FontMono), s.FontSize(13), s.FontWeight(500), s.Grow(1))
						ui.Show(isSelected, func() {
							ui.Icon(Icon("check")).Style(s.Width(15), s.Height(15), s.TextColor(pal.AccentInk))
						})
					}).OnClick(func() {
						d.distro = name
						a.NotifyDocker()
					})
				}
			})
			ui.Column().Style(s.Gap(4)).Children(func() {
				ui.Checkbox(webDlSig, locales.WslWebDownloadLabel()).Key("wsl-distro-web-dl").
					OnChange(func() { d.webDownload = webDlSig.Peek(); a.NotifyDocker() })
				ui.Text(locales.WslWebDownloadHint()).Style(s.FontSize(11), s.TextColor(pal.TextFaint), s.Padding(0, 0, 0, 24))
			})
		})
		dialogFooter(func() {
			ui.Button(locales.Cancel()).Key("wsl-distro-cancel").Style(s.Height(controlHeight)).OnClick(func() { openSig.Set(false) })
			ui.PrimaryButton(func() string {
				a.readDocker()
				return locales.WslInstallDistroAction(d.distro)
			}).Key("wsl-distro-install").Style(s.Height(controlHeight)).
				Disabled(func() bool {
					a.readDocker()
					a.readOps()
					return d.distro == "" || a.op.running()
				}).
				OnClick(func() {
					distro := d.distro
					exe := d.wslExe
					web := d.webDownload
					a.wslWebDownload = web
					openSig.Set(false)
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
			a.NotifyOps()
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
