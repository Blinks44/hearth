package ui

import (
	"math"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/docker"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/locales"
	"github.com/Blinks44/hearth/resources"
)

func dockerManagementLabel(engine string) string {
	switch {
	case engine == "Colima":
		return locales.ColimaManaged()
	case engine == "":
		return ""
	case dockerEngineIsService(engine):
		return locales.ColimaExternalService()
	default:
		return locales.ColimaExternalApp()
	}
}

func dockerContextEngine(d *inventory.DockerState, k inventory.DockerContext) string {
	if k.Engine != "" {
		return k.Engine
	}
	if k.Name == "default" && k.Local && d.Override != "DOCKER_HOST" {
		for _, engine := range d.Engines {
			if engine.Name == "Docker Engine" && engine.Path != "" {
				return engine.Name
			}
		}
	}
	return ""
}

func dockerSelectedColima(d *inventory.DockerState) (inventory.ColimaProfile, bool) {
	if d == nil {
		return inventory.ColimaProfile{}, false
	}
	return dockerColimaProfile(d, d.Selected)
}

// Match the managed VM by its reported socket, or the native Colima
// socket layout for a stopped profile. A context name alone can be reused.
func dockerColimaProfile(d *inventory.DockerState, contextName string) (inventory.ColimaProfile, bool) {
	if d == nil || d.Colima == nil {
		return inventory.ColimaProfile{}, false
	}
	for _, k := range d.Contexts {
		socket, ok := strings.CutPrefix(k.Endpoint, "unix://")
		if k.Name != contextName || !k.Local || !ok {
			continue
		}
		for _, p := range d.Colima.Profiles {
			if p.Socket == k.Endpoint || p.Socket == "" && k.Engine == "Colima" &&
				filepath.Base(socket) == "docker.sock" && filepath.Base(filepath.Dir(socket)) == p.Name {
				return p, true
			}
		}
	}
	return inventory.ColimaProfile{}, false
}

func (a *App) canInstallColima() bool {
	return a.BuildPlan != nil && recommendedDockerEngine == "Colima"
}

func (a *App) colimaBrew() inventory.PackageManager {
	for _, m := range a.packageManagers() {
		if m.ID == "brew" {
			return m
		}
	}
	return inventory.PackageManager{}
}

func (a *App) installColima(migrate bool) {
	brew := a.colimaBrew()
	a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
		return ops.ColimaInstallPlan(brew, migrate, env, run.Exec{})
	}, a.proposeOrSay)
}

// A failed first boot can leave the formula and VM on disk before Colima
// has prepared the Docker runtime. Keep the installation plan available.
func colimaNeedsSetup(colima *inventory.ColimaState) bool {
	return colima == nil || !colima.Unreadable && !slices.ContainsFunc(colima.Profiles, func(p inventory.ColimaProfile) bool {
		return p.Name == "default" && p.Runtime != ""
	})
}

func (a *App) changeColima(colima inventory.ColimaState, profile inventory.ColimaProfile, action ops.ColimaAction, limits ops.ColimaLimits) {
	if a.BuildPlan == nil {
		return
	}
	done := a.proposeOrSay
	if action == ops.ColimaStart || action == ops.ColimaStop {
		done = a.runDirectOrSay
	}
	a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
		return ops.ColimaPlan(run.Exec{}, env, colima, profile, action, limits)
	}, done)
}

func hearthBadge(size float32, radius float32) {
	logoOnce.Do(func() { logo, _ = ui.DecodeImage(resources.Logo) })
	ui.Box().Style(s.Width(size), s.Height(size), s.Radius(radius), s.Overflow(s.Clip), s.NoShrink(true), s.Shadow(s.BoxShadow{X: 0, Y: 2, Blur: 6, Spread: 0, Color: s.Hex("#C2410C").Alpha(0.22)})).Children(func() {
		ui.Image(func() ui.ImageSource { return logo }).Style(s.Width(size), s.Height(size))
	})
}

func (a *App) dockerHearthHeroCard(st inventory.ToolState) bool {
	if a.DockerPromoHidden {
		return false
	}
	d := st.Docker
	if d == nil {
		return false
	}
	cli := inventory.TerminalCopy(st.Installations) >= 0

	var tag, body, ctaLabel, ctaHint string
	var features []string
	var onInstall func()

	switch {
	case a.canInstallColima() && colimaNeedsSetup(d.Colima):
		tag = locales.DockerHearthColimaTag()
		body = locales.DockerHearthHeroBody()
		ctaHint = locales.DockerHearthBrewHint()
		if cli {
			ctaLabel = locales.ColimaMigrate()
		} else {
			ctaLabel = locales.ColimaInstall()
		}
		features = []string{
			locales.DockerHearthFeaturePackages(),
			locales.DockerHearthFeatureResources(),
			locales.DockerHearthFeatureFree(),
		}
		onInstall = func() { a.installColima(cli) }
	case recommendedDockerEngine == "Docker Engine":
		installed := slices.ContainsFunc(d.Engines, func(e inventory.DockerEngine) bool {
			return e.Name == "Docker Engine" && e.Path != ""
		})
		if installed {
			return false
		}
		plan, ok := a.dockerEngineInstallOrSwitchPlan(st, cli)
		if !ok {
			return false
		}
		tag = locales.DockerHearthEngineTag()
		body = locales.DockerHearthLinuxHeroBody()
		ctaLabel = locales.DockerEngineInstall()
		ctaHint = locales.DockerHearthLinuxHint()
		features = []string{
			locales.DockerHearthLinuxFeaturePackages(),
			locales.DockerHearthLinuxFeatureNative(),
			locales.DockerHearthFeatureFree(),
		}
		onInstall = func() { a.Propose(plan) }
	default:
		return false
	}

	ui.Column().Key("docker-hearth-hero").Style(s.Radius(12), s.Overflow(s.Clip), ui.GradientFill(ui.LinearGradient{Angle: 150, Stops: []ui.GradientStop{
		{Color: pal.HeroFrom, At: 0}, {Color: pal.HeroMid, At: 1},
	}}), s.BorderWidth(1), s.BorderColor(pal.HeroBorder)).Children(func() {
		ui.Row().Style(s.Gap(14), s.Padding(16, 14, 14, 18), s.Align(s.Start)).Children(func() {
			hearthBadge(36, 9)
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(4)).Children(func() {
				ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
					ui.Text(locales.DockerHearthTitle()).Style(s.FontSize(14.5), s.FontWeight(700), s.SingleLine(true))
					chip(s.Palette.Success, pal.SuccessSoft, pal.SuccessText, locales.ColimaRecommended())
				})
				ui.Text(tag).Style(s.FontSize(11.5), s.FontWeight(500), s.TextColor(pal.AccentInk))
				ui.Text(body).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			})
			ui.Column().Style(s.NoShrink(true), s.Gap(5), s.Align(s.Center), s.Padding(4, 0, 0, 0)).Children(func() {
				ui.PrimaryButton(ctaLabel).Key("hearth-docker-install").Style(s.Height(controlHeight)).OnClick(onInstall)
				ui.Text(ctaHint).Style(s.FontSize(10.5), s.TextColor(pal.TextFaint), s.SingleLine(true))
			})
			iconButton("x", locales.DockerHearthDismiss()).OnClick(func() {
				a.DockerPromoHidden = true
				if a.OnSettings != nil {
					a.OnSettings()
				}
				a.NotifyDocker()
			})
		})
		ui.Row().Style(s.Gap(16), s.Padding(10, 18), s.Wrap(true), s.BorderColor(pal.HeroBorder), s.BorderWidth(1, 0, 0, 0)).Children(func() {
			for i, feat := range features {
				ui.Row().Key("feat-"+strconv.Itoa(i)).Style(s.Gap(5), s.Align(s.Center)).Children(func() {
					ui.Icon(Icon("check")).Style(s.Width(12), s.Height(12), s.NoShrink(true), s.TextColor(pal.AccentInk))
					ui.Text(feat).Style(s.FontSize(11), s.FontWeight(500), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
				})
			}
		})
	})
	return true
}

func (a *App) dockerHearthSwitchCard(st inventory.ToolState, foreignEngine string) {
	if a.DockerPromoHidden || st.Docker == nil {
		return
	}
	var tag, body, ctaLabel, hint string
	var onAction func()

	switch {
	case a.canInstallColima() && colimaNeedsSetup(st.Docker.Colima):
		tag = locales.DockerHearthColimaShortTag()
		body = locales.ColimaSwitchHint(foreignEngine)
		ctaLabel = locales.ColimaMigrate()
		hint = locales.DockerHearthColimaHint()
		onAction = func() { a.installColima(true) }
	case recommendedDockerEngine == "Docker Engine" && foreignEngine != "Docker Engine":
		plan, ok := a.dockerEngineSwitchPlan(st)
		if !ok {
			return
		}
		tag = locales.DockerHearthEngineShortTag()
		body = locales.DockerEngineSwitchHint(foreignEngine)
		ctaLabel = locales.DockerEngineInstall()
		hint = locales.DockerHearthLinuxSwitchHint()
		onAction = func() { a.Propose(plan) }
	default:
		return
	}

	ui.Column().Key("docker-hearth-switch").Style(s.Radius(12), s.Overflow(s.Clip), ui.GradientFill(ui.LinearGradient{Angle: 150, Stops: []ui.GradientStop{
		{Color: pal.HeroFrom, At: 0}, {Color: pal.HeroMid, At: 1},
	}}), s.BorderWidth(1), s.BorderColor(pal.HeroBorder), s.Padding(14), s.Gap(10)).Children(func() {
		ui.Row().Style(s.Gap(10), s.Align(s.Start)).Children(func() {
			hearthBadge(26, 7)
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
				clipped(locales.DockerHearthTitle()).Style(s.FontSize(13), s.FontWeight(700))
				clipped(tag).Style(s.FontSize(11), s.FontWeight(500), s.TextColor(pal.AccentInk))
			})
			iconButton("x", locales.DockerHearthDismiss()).OnClick(func() {
				a.DockerPromoHidden = true
				if a.OnSettings != nil {
					a.OnSettings()
				}
				a.NotifyDocker()
			})
		})
		ui.Text(body).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
		ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
			ui.Button(ctaLabel).Key("hearth-docker-switch").Style(s.Height(controlHeight)).OnClick(onAction)
			ui.Text(hint).Style(s.FontSize(10.5), s.TextColor(pal.TextFaint), s.Grow(1), s.MinWidth(0))
		})
	})
}

func (a *App) dockerManagement(st inventory.ToolState) {
	d := st.Docker
	if a.dockerTab == 1 && d.Colima != nil && len(d.Colima.Profiles) > 0 {
		shown := false
		for _, p := range d.Colima.Profiles {
			if p.Runtime == "docker" {
				a.colimaCard(*d.Colima, p)
				shown = true
			}
		}
		if shown {
			return
		}
	}
	if a.dockerTab == 1 && d.Service != nil {
		a.dockerServiceCard(*d.Service)
		return
	}
	if p, ok := dockerSelectedColima(d); ok {
		a.colimaCard(*d.Colima, p)
		return
	}
	for _, k := range d.Contexts {
		if k.Name != d.Selected || !k.Local || inventory.TerminalCopy(st.Installations) < 0 {
			continue
		}
		name := dockerContextEngine(d, k)
		if name == "Docker Engine" && d.Service != nil {
			a.dockerServiceCard(*d.Service)
			return
		}
		if name != "" && name != "Colima" {
			a.dockerExternalCard(st, name)
			a.dockerHearthSwitchCard(st, name)
			a.dockerColimaCompanionCard(st)
			return
		}
	}
	if colima := d.Colima; colima != nil {
		if colima.Unreadable {
			listCard("Colima", "", func() { cardNote(locales.ColimaUnavailable()) })
			return
		}
		if len(colima.Profiles) == 0 && colima.Path != "" {
			a.colimaCard(*colima, inventory.ColimaProfile{Name: "default"})
			return
		}
		if colimaNeedsSetup(colima) && a.canInstallColima() {
			listCard("Colima", "", func() {
				listRowWrapped(locales.ColimaUnavailable(), locales.ColimaPackagesHint(), func() {
					ui.Button(locales.ColimaInstall()).Key("colima-setup").OnClick(func() { a.installColima(false) })
				})
			})
			return
		}
		for _, p := range colima.Profiles {
			if p.Name == "default" && p.Runtime == "docker" {
				a.colimaCard(*colima, p)
				return
			}
		}
	}
	if a.canInstallColima() && inventory.TerminalCopy(st.Installations) < 0 {
		listCard(locales.DockerHearthNeedToKnow(), "", func() {
			listRowWrapped(locales.ColimaPackages(), locales.ColimaPackagesHint(), func() {})
			listRowWrapped(locales.ColimaOtherEngine(), locales.ColimaOtherEngineHint(), func() {})
		})
	} else if _, ok := a.nativeDockerInstallPlan(st); ok {
		listCard(locales.DockerHearthNeedToKnow(), "", func() {
			listRowWrapped(locales.DockerHearthLinuxFeaturePackages(), locales.DockerLinuxWizard(), func() {})
			listRowWrapped(locales.ColimaOtherEngine(), locales.ColimaOtherEngineHint(), func() {})
		})
	}
}

func (a *App) dockerExternalCard(st inventory.ToolState, name string) {
	c := ui.Current()
	path := ""
	for _, e := range st.Docker.Engines {
		if e.Name == name {
			path = e.Path
			break
		}
	}
	listCard(name, "", func() {
		if dockerManagementLabel(name) == locales.ColimaExternalApp() {
			listRow(locales.ColimaExternalResources(), false, locales.ColimaExternalResourcesHint(name), func() {
				switch {
				case a.Shell != nil && strings.HasSuffix(strings.ToLower(path), ".app"):
					ui.Button(locales.KubeClusterOpen()).Key("external-open").OnClick(func() {
						if err := a.Shell.OpenPath(path); err != nil {
							c.Toast(locales.OpenFailed(tilde(path, a.Home), err.Error()))
						}
					})
				case goos == "windows":
					if p, ok := ops.EngineStartPlan(ops.Engine{Name: name, Path: path}, st.Docker.Selected, nil); ok {
						ui.Button(locales.KubeClusterOpen()).Key("external-open").OnClick(func() { a.Propose(p) })
					}
				}
			})
		}
		listRow(locales.ColimaDockerResources(), false, locales.ColimaDockerResourcesHint(), func() {})
	})
}

func (a *App) dockerColimaCompanionCard(st inventory.ToolState) {
	if st.Docker == nil || st.Docker.Colima == nil || st.Docker.Colima.Unreadable {
		return
	}
	for _, p := range st.Docker.Colima.Profiles {
		if p.Name == "default" && p.Runtime == "docker" {
			listCard("Colima", "", func() {
				status := colimaProfileStatus(p.Status)
				listRow(status, false, locales.ColimaManaged(), func() {
					if p.Status == "stopped" {
						ui.Button(locales.SetupStart()).Key("external-start-colima").Style(s.NoShrink(true)).Disabled(a.BuildPlan == nil).
							OnClick(func() { a.changeColima(*st.Docker.Colima, p, ops.ColimaStart, ops.ColimaLimits{}) })
					}
					if p.Status == "running" {
						for _, k := range st.Docker.Contexts {
							if profile, ok := dockerColimaProfile(st.Docker, k.Name); ok && profile.Name == p.Name && a.dockerOpenable(k.Name) {
								ui.Button(locales.KubeClusterOpen()).Key("external-view-colima").Style(s.NoShrink(true)).OnClick(func() { a.router.Push(dockerEnginePath(k.Name)) })
								break
							}
						}
					}
				})
			})
			return
		}
	}
}

func colimaProfileStatus(status string) string {
	switch status {
	case "":
		return locales.ColimaNotStarted()
	case "stopped":
		return locales.ColimaStopped()
	case "running":
		return locales.ColimaRunning()
	default:
		return locales.ColimaUnavailable()
	}
}

func (a *App) colimaCard(colima inventory.ColimaState, p inventory.ColimaProfile) {
	if p.Runtime != "" && p.Runtime != "docker" {
		return
	}
	listCard("Colima", "", func() {
		details := []string{locales.ColimaProfile(p.Name)}
		for _, detail := range []string{p.Driver, p.Mount} {
			if detail != "" {
				details = append(details, detail)
			}
		}
		caption := strings.Join(details, " · ")
		hasResources := p.CPU > 0 && p.Memory > 0 && p.Disk > 0
		if hasResources {
			listRow(locales.ColimaResourceSummary(strconv.Itoa(p.CPU), colimaGiB(p.Memory), colimaGiB(p.Disk)), false, caption, func() {
				disabled := a.BuildPlan == nil || (p.Status != "running" && p.Status != "stopped")
				iconButton("sliders-horizontal", locales.ColimaEdit()).Disabled(disabled).
					OnClick(func() {
						a.colimaResize = newColimaResize(colima, p)
						a.NotifyDocker()
					})
			})
		}
		if p.Name == "default" && colima.Brew != "" {
			title, hint, label, action := locales.ColimaAutostartOff(), "", locales.ColimaEnable(), ops.ColimaEnable
			on := colima.Autostart == "on"
			switch colima.Autostart {
			case "on":
				title, hint, label, action = locales.ColimaAutostartOn(), locales.ColimaAutostartOnHint(), locales.ColimaDisable(), ops.ColimaDisable
			case "":
				title, hint = locales.ColimaAutostartUnknown(), ""
			}
			listRow(title, false, hint, func() {
				if colima.Autostart != "" {
					toggleAction("colima-autostart", func() bool { return on }, func(bool) {
						a.changeColima(colima, p, action, ops.ColimaLimits{})
					}).Label(label).Tooltip(label).Disabled(a.BuildPlan == nil || a.op.running())
				}
			})
		}
		statusCaption := ""
		if !hasResources {
			statusCaption = caption
		}
		listRow(colimaProfileStatus(p.Status), false, statusCaption, func() {
			var label string
			var action ops.ColimaAction
			running := p.Status == "running"
			switch p.Status {
			case "", "stopped":
				label, action = locales.SetupStart(), ops.ColimaStart
			case "running":
				label, action = locales.PortsStop(), ops.ColimaStop
			default:
				return
			}
			toggleAction("colima-running", func() bool { return running }, func(bool) {
				a.changeColima(colima, p, action, ops.ColimaLimits{})
			}).Label(label).Tooltip(label).Disabled(a.BuildPlan == nil || a.op.running())
		})
	})
}

func dockerServiceStatus(status string) string {
	switch status {
	case "running":
		return locales.DockerServiceRunning()
	case "stopped":
		return locales.DockerServiceStopped()
	case "error":
		return locales.DockerServiceError()
	default:
		return locales.ColimaUnavailable()
	}
}

func (a *App) dockerServiceCard(svc inventory.DockerServiceState) {
	listCard("Docker Engine", svc.Unit, func() {
		title, hint, label, action := locales.ColimaAutostartOff(), "", locales.ColimaEnable(), ops.DockerServiceEnable
		on := svc.Autostart == "on"
		switch svc.Autostart {
		case "on":
			title, hint, label, action = locales.ColimaAutostartOn(), locales.DockerServiceAutostartOnHint(), locales.ColimaDisable(), ops.DockerServiceDisable
		case "":
			title, hint = locales.ColimaAutostartUnknown(), ""
		}
		listRow(title, false, hint, func() {
			if svc.Autostart != "" {
				if plan, ok := ops.DockerServicePlan(action, svc, a.detect("docker")); ok {
					toggleAction("docker-service-autostart", func() bool { return on }, func(bool) {
						a.Propose(plan)
					}).Label(label).Tooltip(label).Disabled(a.op.running())
				}
			}
		})
		listRow(dockerServiceStatus(svc.Status), false, "", func() {
			var label string
			var action ops.DockerServiceAction
			running := svc.Status == "running"
			switch svc.Status {
			case "stopped", "error":
				label, action = locales.SetupStart(), ops.DockerServiceStart
			case "running":
				label, action = locales.PortsStop(), ops.DockerServiceStop
			default:
				return
			}
			if plan, ok := ops.DockerServicePlan(action, svc, a.detect("docker")); ok {
				toggleAction("docker-service-running", func() bool { return running }, func(bool) {
					a.Propose(plan)
				}).Label(label).Tooltip(label).Disabled(a.op.running())
			}
		})
	})
}

func colimaGiB(bytes int64) string {
	return strconv.FormatFloat(float64(bytes)/float64(docker.ColimaGiB), 'f', -1, 64)
}

type colimaResizeForm struct {
	open              bool
	colima            inventory.ColimaState
	profile           inventory.ColimaProfile
	cpu, memory, disk float64
	mountInotify      bool
}

func newColimaResize(colima inventory.ColimaState, p inventory.ColimaProfile) colimaResizeForm {
	return colimaResizeForm{
		open:         true,
		colima:       colima,
		profile:      p,
		cpu:          float64(p.CPU),
		memory:       float64(p.Memory) / float64(docker.ColimaGiB),
		disk:         math.Ceil(float64(p.Disk) / float64(docker.ColimaGiB)),
		mountInotify: p.MountInotify,
	}
}

func (a *App) colimaResizeDialog() {
	d := &a.colimaResize
	openSig := boundSignal(func() bool {
		a.readDocker()
		return d.open
	}, func(v bool) {
		d.open = v
		a.NotifyDocker()
	})
	inotifySig := boundSignal(func() bool {
		a.readDocker()
		return d.mountInotify
	}, func(v bool) {
		d.mountInotify = v
		a.NotifyDocker()
	})
	dialogBase(openSig, func(backdrop, panel ui.Element) {
		styleDialogPanel(backdrop, panel, 640)
		dialogHeader(locales.ColimaResources(), locales.ColimaResizeWhy(d.profile.Name), "colima-resize-x", func() { openSig.Set(false) })
		minDisk := math.Ceil(float64(d.profile.Disk) / float64(docker.ColimaGiB))
		memory := float64(d.profile.Memory) / float64(docker.ColimaGiB)
		maxMemory := float64(1024)
		if total := sysenv.TotalMemoryBytes(); total > 0 {
			hostGiB := math.Floor(float64(total)/float64(docker.ColimaGiB)*2) / 2
			if hostGiB >= 1 {
				maxMemory = min(maxMemory, hostGiB)
			}
		}
		limits := func() ops.ColimaLimits {
			l := ops.ColimaLimits{CPU: int(d.cpu), Memory: d.memory, Disk: int64(d.disk)}
			if d.mountInotify != d.profile.MountInotify {
				v := d.mountInotify
				l.MountInotify = &v
			}
			return l
		}
		ui.ScrollView().Style(s.MaxHeight(440)).Children(func() {
			ui.Column().Style(s.Padding(14, dialogPadX, 12, dialogPadX), s.Gap(6)).Children(func() {
				ui.Dynamic(func() {
					a.readDocker()
					colimaLimit("colima-limit-cpu", locales.DockerCpus(), &d.cpu, 1, float64(max(runtime.NumCPU(), d.profile.CPU)), 1, a.NotifyDocker)
					colimaLimit("colima-limit-memory", locales.ColimaMemoryGiB(), &d.memory, min(1, memory), max(maxMemory, memory), 0.5, a.NotifyDocker)
					colimaLimit("colima-limit-disk", locales.ColimaDiskGiB(), &d.disk, minDisk, max(minDisk, 16384), 1, a.NotifyDocker)
				})
				ui.Row().Key("colima-mount-inotify").Style(s.MinHeight(38), s.Align(s.Center), s.Gap(12), s.Padding(8, 0, 2, 0), s.BorderColor(pal.Line), s.BorderWidth(1, 0, 0, 0)).Children(func() {
					ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
						ui.Text(locales.ColimaMountInotify()).Style(s.FontSize(13))
						ui.Text(locales.ColimaMountInotifyHint()).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
					})
					toggle("colima-mount-inotify-toggle", inotifySig).Label(locales.ColimaMountInotify())
				})
			})
			ui.Dynamic(func() {
				a.readDocker()
				if plan, err := ops.ColimaPlan(run.Exec{}, nil, d.colima, d.profile, ops.ColimaResize, limits()); err == nil {
					a.operationPlan(plan)
				}
			})
		})
		dialogFooter(func() {
			ui.Button(locales.Cancel()).Key("colima-cancel").Style(s.Height(controlHeight)).OnClick(func() { openSig.Set(false) })
			applyLabel := locales.ColimaRestart()
			if d.profile.Status == "stopped" {
				applyLabel = locales.ColimaStart()
			}
			ui.PrimaryButton(applyLabel).Key("colima-apply").Style(s.Height(controlHeight)).
				Disabled(func() bool {
					a.readDocker()
					a.readOps()
					_, err := ops.ColimaPlan(run.Exec{}, nil, d.colima, d.profile, ops.ColimaResize, limits())
					unchanged := int(d.cpu) == d.profile.CPU && d.memory == memory && d.disk == minDisk && d.mountInotify == d.profile.MountInotify
					return err != nil || unchanged || a.BuildPlan == nil || a.RunPlan == nil || a.op.running()
				}).
				OnClick(func() {
					openSig.Set(false)
					a.applyColimaResize(d.colima, d.profile, limits())
				})
		})
	})
}

func colimaLimit(key, label string, value *float64, lo, hi, step float64, onChange func()) {
	ui.Row().Key(key).Style(s.MinHeight(34), s.Align(s.Center), s.Gap(8)).Children(func() {
		ui.Text(label).Style(s.FontSize(13), s.Grow(1))
		stepper(strconv.FormatFloat(*value, 'f', -1, 64), 52,
			"decrease", "increase",
			locales.ColimaDecrease(label), locales.ColimaIncrease(label),
			*value <= lo, *value >= hi,
			func() {
				*value = max(lo, *value-step)
				if onChange != nil {
					onChange()
				}
			},
			func() {
				*value = min(hi, *value+step)
				if onChange != nil {
					onChange()
				}
			})
	})
}

// The resize dialog already shows and confirms these exact commands.
// BuildPlan supplies the terminal environment to the confirmed operation.
func (a *App) applyColimaResize(colima inventory.ColimaState, profile inventory.ColimaProfile, limits ops.ColimaLimits) {
	a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
		return ops.ColimaPlan(run.Exec{}, env, colima, profile, ops.ColimaResize, limits)
	}, func(plan ops.Plan, err error) {
		if err != nil || a.op.running() {
			a.proposeOrSay(plan, err)
			return
		}
		a.Propose(plan)
		a.startOperation()
	})
}
