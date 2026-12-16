package ui

import (
	"cmp"
	"slices"
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/cleanup"
	"github.com/Blinks44/hearth/internal/docker"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/locales"
)

func (a *App) dockerOverviewView(name string, e docker.Engine) {
	target, _ := a.engineTarget(name)
	o := e.Overview
	var bytes, reclaimable int64
	for _, usage := range o.Disk.Usage {
		bytes += usage.Bytes
		reclaimable += usage.Reclaimable
	}
	total, reclaim := "-", locales.DockerOverviewDiskUnavailable()
	if o.Disk.Usage != nil {
		total, reclaim = formatBytes(bytes), locales.DockerOverviewReclaimable(formatBytes(reclaimable))
	}
	provider := cmp.Or(target.Provider, "Docker")
	engine := "Docker " + e.Version
	if provider != "Docker" {
		engine = provider + " · " + engine
	}
	ui.Row().Style(s.Gap(12), s.Align(s.Stretch)).Children(func() {
		overviewStat(locales.DockerViewContainers(), locales.DockerRunningOf(strconv.Itoa(e.Running), strconv.Itoa(e.Containers)), func() {
			dockerOverviewCaption(engine+" · "+e.Arch, pal.TextFaint)
			dockerOverviewCaption(locales.DockerStoppedPaused(strconv.Itoa(e.Stopped), strconv.Itoa(e.Paused)), pal.TextFaint)
		})
		overviewStat(locales.DockerOverviewDisk(), total, func() {
			dockerOverviewCaption(reclaim, pal.TextFaint)
		})
		dockerOverviewMetric(locales.DockerOverviewCPU(), o.Cores, float64(e.CPUs), o.CPURead,
			locales.KubeOverviewCores(o.Cores, float64(e.CPUs)), locales.DockerOverviewCPUCapacity(e.CPUs), Accent)
		dockerOverviewMetric(locales.DockerOverviewMemory(), float64(o.Memory), float64(e.Memory), o.MemoryRead,
			locales.DockerOverviewMemoryAmount(formatBytes(o.Memory), formatBytes(e.Memory)), formatBytes(e.Memory), pal.WarningText)
	})
	st, _ := a.Snapshot.Tool("docker")
	columns(14, func() {
		a.dockerOverviewDisk(st.Docker, target, o.Disk, total, bytes)
		a.dockerOverviewEvents(name, o.Events)
	}, func() {
		a.dockerHealthCard(st, name, e.Health, true)
		if profile, ok := dockerColimaProfile(st.Docker, name); ok {
			a.colimaCard(*st.Docker.Colima, profile)
		}
	})
}

func dockerOverviewCaption(label string, color s.Color) {
	ui.Text(label).Style(s.FontSize(11.5), s.TextColor(color))
}

func dockerOverviewMetric(label string, used, total float64, sampled bool, amount, capacity string, color s.Color) {
	if !sampled || total <= 0 {
		overviewStat(label, capacity, func() {
			dockerOverviewCaption(locales.DockerOverviewSampleUnavailable(), pal.TextFaint)
		})
		return
	}
	share := used / total
	overviewStat(label, requestPercent(share), func() {
		requestBar(share, color)
		dockerOverviewCaption(amount, pal.TextFaint)
	})
}

func (a *App) dockerProblemRows(items []docker.Container, context string) []dockerHealthRow {
	rows := make([]dockerHealthRow, 0, len(items))
	for _, item := range items {
		row := dockerHealthRow{
			key:    "container:" + item.ID,
			title:  item.Name,
			detail: cmp.Or(dockerContainerProblem(item), locales.DockerOverviewContainerFailed()),
			danger: item.State.Status != "restarting",
		}
		switch {
		case item.ConflictPort() != 0:
			row.button = locales.DockerOpenPorts()
			row.action = func() {
				a.portsFilter = strconv.Itoa(item.ConflictPort())
				a.router.Push(portsPage)
			}
		case item.State.Status == "restarting" && a.StreamDockerLogs != nil && a.WatchDockerContainers != nil:
			row.button = locales.KubeLogsOpen()
			row.action = func() {
				a.requestDockerContainer(context, item.ID, item.Name, true, true)
			}
		case a.WatchDockerContainers != nil:
			row.button = locales.KubeClusterOpen()
			row.action = func() { a.requestDockerContainer(context, item.ID, item.Name, true, false) }
		}
		rows = append(rows, row)
	}
	return rows
}

func (a *App) requestDockerContainer(context, id, name string, overview, logs bool) {
	target, problem := a.engineTarget(context)
	if problem != "" {
		return
	}
	a.engine.view = dockerContainers
	a.engine.containers.pending = &dockerContainerRequest{target: target, item: docker.LogTarget{ID: id, Name: name}, logs: logs}
	if !overview {
		a.router.Push(dockerEnginePath(context))
	}
	a.NotifyDocker()
}

func (a *App) selectedDockerTarget() (docker.Target, bool) {
	st, ok := a.Snapshot.Tool("docker")
	if !ok || st.Docker == nil || st.Docker.Selected == "" {
		return docker.Target{}, false
	}
	target, problem := a.engineTarget(st.Docker.Selected)
	return target, problem == ""
}

func (a *App) canOpenDockerContainer() bool {
	if a.WatchDocker == nil || a.WatchDockerContainers == nil {
		return false
	}
	_, ok := a.selectedDockerTarget()
	return ok
}

// OpenDockerContainer navigates to the selected Docker context's container detail view.
func (a *App) OpenDockerContainer(id, name string) {
	a.openDockerContainer(id, name)
}

// OpenDockerContainerLogs navigates to the selected Docker context's containers
// view and opens the live log drawer for the container.
func (a *App) OpenDockerContainerLogs(id, name string) {
	st, ok := a.Snapshot.Tool("docker")
	if !ok || st.Docker == nil || st.Docker.Selected == "" {
		return
	}
	a.requestDockerContainer(st.Docker.Selected, id, name, false, true)
}

func (a *App) openDockerContainer(id, name string) {
	st, ok := a.Snapshot.Tool("docker")
	if !ok || st.Docker == nil || st.Docker.Selected == "" {
		return
	}
	a.requestDockerContainer(st.Docker.Selected, id, name, false, false)
}

func (a *App) dockerOverviewDisk(d *inventory.DockerState, target docker.Target, disk docker.OverviewDisk, total string, bytes int64) {
	overviewPanel(locales.DockerOverviewDisk(), total, func() {
		if disk.Usage == nil {
			overviewMessage(locales.DockerOverviewDiskUnavailable())
		}
		for _, usage := range disk.Usage {
			label := usage.Type
			switch usage.Type {
			case "Images":
				label = locales.DockerViewImages()
			case "Containers":
				label = locales.DockerViewContainers()
			case "Local Volumes":
				label = locales.DockerViewVolumes()
			case "Build Cache":
				label = locales.DockerImageBuildCache()
			}
			ui.Column().Key(usage.Type).Style(s.Gap(5), s.Padding(8, 13)).Children(func() {
				ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
					ui.Text(label).Style(s.Grow(1), s.MinWidth(0), s.FontSize(12))
					overviewCaption(formatBytes(usage.Bytes), pal.TextFaint)
					if usage.Reclaimable > 0 {
						overviewCaption("· "+locales.DockerOverviewReclaimable(formatBytes(usage.Reclaimable)), pal.TextFaint)
					}
				})
				share := 0.0
				if bytes > 0 {
					share = float64(usage.Bytes) / float64(bytes)
				}
				requestBar(share, pal.InfoText)
			})
		}
		if disk.Usage != nil {
			var reclaimable int64
			for _, u := range disk.Usage {
				reclaimable += u.Reclaimable
			}
			navListRow("docker-overview-cleanup", locales.ChangesOpenCleanup(), locales.DockerOverviewReclaimable(formatBytes(reclaimable)), locales.ChangesOpenCleanup(), func() {
				a.cleanupTab = slices.Index(cleanupGroups, cleanup.Docker) + 1
				a.cleanupFilter = ""
				a.router.Push(cleanupPage)
			})
		}
		switch target.Provider {
		case "Colima", "OrbStack", "Docker Desktop", "Podman":
			a.dockerVMDisk(d, target, disk.VM)
		}
	})
}

func (a *App) dockerVMDisk(d *inventory.DockerState, target docker.Target, disk docker.VMDisk) {
	c := ui.Current()
	ui.Column().Style(s.Gap(6), s.Padding(10, 13), s.BorderColor(pal.Line), s.BorderWidth(1, 0, 0, 0)).Children(func() {
		if disk.Path == "" {
			dockerOverviewCaption(locales.DockerOverviewVMDiskUnavailable(), pal.TextFaint)
		} else {
			dockerOverviewCaption(locales.DockerOverviewVMDisk(formatBytes(disk.Allocated)), s.Palette.TextMuted)
			path := tilde(disk.Path, a.Home)
			dockerOverviewCaption(path, pal.TextFaint)
		}
		dockerOverviewCaption(locales.DockerOverviewPrune(), pal.TextFaint)
		switch target.Provider {
		case "Colima":
			profile, matched := dockerColimaProfile(d, target.Context)
			if matched && disk.Path != "" && profile.Status == "running" && a.canPlanDocker() {
				ui.Button(locales.DockerOverviewTrim()).Key("trim").Style(s.Height(24)).OnClick(func() {
					a.changeColima(*d.Colima, profile, ops.ColimaTrim, ops.ColimaLimits{})
				})
			}
		case "OrbStack":
			dockerOverviewCaption(locales.DockerOverviewOrbReclaim(), pal.TextFaint)
		case "Docker Desktop":
			ui.Button(locales.DockerOverviewDesktopHelp()).Key("desktop-disk").Style(s.Height(24)).OnClick(func() {
				c.OpenURL("https://docs.docker.com/desktop/settings-and-maintenance/settings/#advanced")
			})
		}
	})
}

func (a *App) dockerOverviewEvents(contextName string, events docker.OverviewEvents) {
	total := 0
	for _, event := range events.Items {
		total += event.Count
	}
	overviewPanel(locales.DockerOverviewEvents(), locales.DockerOverviewEventCount(strconv.Itoa(total)), func() {
		switch {
		case events.Err != nil:
			overviewMessage(locales.DockerOverviewEventsUnavailable())
		case len(events.Items) == 0:
			overviewMessage(locales.DockerOverviewNoEvents())
		}
		for i, event := range events.Items {
			ev := event
			name := ev.Name
			if code, err := strconv.Atoi(ev.ExitCode); err == nil {
				name += " · " + locales.DockerContainerExit(code)
			}
			canOpen := contextName != "" && (ev.ID != "" || ev.Name != "")
			if !canOpen {
				ui.Row().Style(s.Gap(8), s.Padding(5, 13), s.Align(s.Center)).Children(func() {
					ui.Text(ev.Action).Style(s.Font(FontMono), s.FontSize(10.5), s.TextColor(pal.WarningText))
					ui.Text(name).Style(s.Font(FontMono), s.FontSize(11), s.Grow(1))
					overviewCaption("×"+strconv.Itoa(ev.Count), pal.TextFaint)
				})
				continue
			}
			btn := ui.ButtonBase().Key("event-"+strconv.Itoa(i)+"-"+ev.Name).
				Style(s.Gap(8), s.Padding(5, 13), s.Align(s.Center)).Label(name).
				OnClick(func() { a.requestDockerContainer(contextName, ev.ID, ev.Name, true, false) })
			btn.Style(s.Hover(s.Background(pal.RowHover)))
			btn.Children(func() {
				ui.Text(ev.Action).Style(s.Font(FontMono), s.FontSize(10.5), s.TextColor(pal.WarningText))
				ui.Text(name).Style(s.Font(FontMono), s.FontSize(11), s.TextColor(pal.AccentInk), s.Grow(1))
				overviewCaption("×"+strconv.Itoa(ev.Count), pal.TextFaint)
			})
		}
	})
}
