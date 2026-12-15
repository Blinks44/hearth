package ui

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/docker"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/projects"
	"github.com/Blinks44/hearth/locales"
)

type dockerDetailState struct {
	id              string
	tab             int
	key             string
	request         *byte
	stop            func()
	data            *docker.ContainerDetail
	err             error
	secret          secretView
	shellRequest    *byte
	metricsWindow   int
	metricsHoverCPU *ui.Signal[int]
	metricsHoverMem *ui.Signal[int]
}

func (s *dockerContainersState) selectContainer(id string) {
	s.closeDetail()
	s.detail.id = id
}

func (s *dockerContainersState) closeDetail() {
	d := &s.detail
	if d.stop != nil {
		d.stop()
	}
	d.secret.reset()
	*d = dockerDetailState{}
}

func (s *dockerContainersState) selectedContainer() (docker.Container, bool) {
	if i := slices.IndexFunc(s.items, func(c docker.Container) bool { return c.ID == s.detail.id }); i >= 0 {
		return s.items[i], true
	}
	return docker.Container{}, false
}

func (a *App) syncDockerDetail() {
	s := &a.engine.containers
	d := &s.detail
	if d.id == "" {
		return
	}
	item, ok := s.selectedContainer()
	if !ok || s.watching == "" {
		s.closeDetail()
		return
	}
	if d.tab != 1 || s.logs != nil || s.err != nil {
		d.secret.reset()
	} else if reveal := d.secret.revealed; reveal != nil {
		c := ui.Current()
		if reveal.until.IsZero() {
			reveal.until = c.Now().Add(secretRevealTime)
		}
		if reveal.tickStop != nil {
			reveal.tickStop()
			reveal.tickStop = nil
		}
		if remaining := reveal.until.Sub(c.Now()); remaining > 0 {
			reveal.tickStop = c.After(remaining, func() {
				if d.secret.revealed == reveal {
					d.secret.hide()
					a.NotifyDocker()
				}
			})
		} else {
			d.secret.hide()
		}
	}
	if a.ReadDockerDetail == nil || s.logs != nil {
		return
	}
	status := ""
	if item.State.Health != nil {
		status = item.State.Health.Status
	}
	key := fmt.Sprintf("%s/%s/%s/%d/%s", s.watching, item.State.Status, item.State.StartedAt, item.RestartCount, status)
	if key == d.key {
		return
	}
	if d.stop != nil {
		d.stop()
	}
	req := new(byte)
	d.key, d.err, d.request = key, nil, req
	d.stop = a.ReadDockerDetail(s.target, item.ID, func(detail docker.ContainerDetail, err error) {
		if d.request != req {
			return
		}
		d.err = err
		if err == nil {
			d.data = &detail
		}
		a.NotifyDocker()
	})
}

func dockerContainerDotKind(item docker.Container) int {
	switch {
	case item.Problem() && item.State.Status != "restarting":
		return 1
	case item.State.Status == "restarting" || item.State.Status == "paused":
		return 2
	case item.State.Status == "running":
		return 3
	default:
		return 0
	}
}

func dockerContainerDotColor(kind int) style.Color {
	switch kind {
	case 1:
		return style.Palette.Danger
	case 2:
		return style.Palette.Warning
	case 3:
		return style.Palette.Success
	default:
		return pal.TextFaint.Alpha(0.45)
	}
}

func (a *App) dockerDetails(id string) {
	s := &a.engine.containers
	d := &s.detail
	peekItem := func() (docker.Container, bool) {
		if i := slices.IndexFunc(s.items, func(c docker.Container) bool { return c.ID == id }); i >= 0 {
			return s.items[i], true
		}
		return docker.Container{}, false
	}
	currentItem := func() (docker.Container, bool) {
		a.readDocker()
		return peekItem()
	}
	tabSig := boundSignal(func() int {
		a.readDocker()
		return d.tab
	}, func(v int) {
		d.tab = v
		a.NotifyDocker()
	})

	type tileKey struct {
		image   string
		dotKind int
	}
	type statusKey struct {
		status       string
		restartCount int
		exitCode     int
		oom          bool
		errText      string
		health       string
		conflictPort int
	}
	makeStatusKey := func(item docker.Container) statusKey {
		health := ""
		if item.State.Health != nil {
			health = item.State.Health.Status
		}
		return statusKey{
			status:       item.State.Status,
			restartCount: item.RestartCount,
			exitCode:     item.State.ExitCode,
			oom:          item.State.OOMKilled,
			errText:      item.State.Error,
			health:       health,
			conflictPort: item.ConflictPort(),
		}
	}
	type composeKey struct {
		name       string
		dir        string
		hasProject bool
	}
	type actionsKey struct {
		status    string
		active    bool
		canAct    bool
		hasErr    bool
		shellBusy bool
	}
	type bodyPhaseKey struct {
		phase int // 0=loading, 1=empty/err-only, 2=loaded
		tab   int
	}
	type envKey struct {
		data        *docker.ContainerDetail
		errText     string
		revealedKey string
		revealedLen int
		canRead     bool
	}
	type overviewStaticKey struct {
		data   *docker.ContainerDetail
		status string
		active bool
		health string
	}

	ui.Column().Key("docker-detail-content").Style(style.Grow(1), style.MinHeight(0), style.Radius(12), style.Overflow(style.Clip), style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(pal.Divider)).Children(func() {
		ui.Column().Style(style.NoShrink(true)).Children(func() {
			ui.Column().Style(style.Gap(8), style.Padding(16, 16, 10, 16)).Children(func() {
				ui.Row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
					ui.DynamicOn(func() tileKey {
						item, ok := currentItem()
						if !ok {
							return tileKey{}
						}
						return tileKey{image: item.Image, dotKind: dockerContainerDotKind(item)}
					}, func(k tileKey) {
						dot := dockerContainerDotColor(k.dotKind)
						dockerTechTile(k.image, 30, &dot)
					})
					ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
						ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
							ui.DynamicOn(func() string {
								item, ok := currentItem()
								if !ok {
									return ""
								}
								return item.Name
							}, func(name string) {
								clippedTip(name, FontMono, 15, 500).Style(style.MinWidth(0))
							})
							ui.DynamicOn(func() statusKey {
								item, ok := currentItem()
								if !ok {
									return statusKey{}
								}
								return makeStatusKey(item)
							}, func(_ statusKey) {
								item, ok := peekItem()
								if !ok {
									return
								}
								status, bg, fg := dockerContainerStatus(item)
								tipIfTruncated(aiTag(status, bg, fg).Style(style.MaxWidth(style.Percent(40)), style.NoShrink(true)), status)
							})
						})
						ui.DynamicOn(func() bool {
							a.readDocker()
							return d.data != nil
						}, func(hasData bool) {
							if hasData {
								clipped(func() string {
									item, ok := currentItem()
									if !ok || d.data == nil {
										return ""
									}
									times := locales.KubeCreatedAgo(age(d.data.Created))
									if item.Active() && !item.State.StartedAt.IsZero() {
										times += " · " + age(item.State.StartedAt)
									} else if !item.Active() && !d.data.Finished.IsZero() {
										times += " · " + locales.DockerFinishedAgo(age(d.data.Finished))
									}
									return times
								}).Style(style.FontSize(11.5), style.TextColor(style.Palette.TextMuted))
								return
							}
							clipped(func() string {
								item, ok := currentItem()
								if !ok {
									return ""
								}
								return item.Image
							}).Style(style.Font(FontMono), style.FontSize(11.5), style.TextColor(style.Palette.TextMuted))
						})
					})
					iconButton("x", locales.KubeCloseDetails()).OnClick(func() {
						s.closeDetail()
						a.NotifyDocker()
					})
				})
				ui.DynamicOn(func() composeKey {
					a.readSnap()
					item, ok := currentItem()
					if !ok || item.Compose.Name == "" {
						return composeKey{}
					}
					return composeKey{
						name:       item.Compose.Name,
						dir:        item.Compose.Dir,
						hasProject: slices.ContainsFunc(a.Projects, func(p projects.Project) bool { return p.Dir == item.Compose.Dir }),
					}
				}, func(k composeKey) {
					if k.name == "" {
						return
					}
					if item, ok := peekItem(); ok {
						a.dockerDetailProject(item)
					}
				})
			})
			ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Wrap(true), style.Padding(0, 16, 12, 16)).Children(func() {
				ui.DynamicOn(func() int {
					a.readDocker()
					if d.data == nil {
						return -1
					}
					return len(d.data.EnvKeys)
				}, func(envCount int) {
					count := ""
					if envCount >= 0 {
						count = strconv.Itoa(envCount)
					}
					segments("docker-detail-tab", tabSig, []segment{
						{locales.KubeTabOverview(), ""},
						{locales.DockerEnvTab(), count},
						{locales.DockerInspectTab(), ""},
					})
				})
				ui.DynamicOn(func() actionsKey {
					a.readOps()
					item, ok := currentItem()
					if !ok {
						return actionsKey{}
					}
					return actionsKey{
						status:    item.State.Status,
						active:    item.Active(),
						canAct:    a.canActOnDockerContainers(),
						hasErr:    s.err != nil,
						shellBusy: s.detail.shellRequest != nil,
					}
				}, func(_ actionsKey) {
					if item, ok := peekItem(); ok {
						a.dockerDetailActions(item)
					}
				})
			})
		})
		ui.DynamicOn(tabSig.Get, func(tab int) {
			ui.ScrollView().Key("detail-tab-"+strconv.Itoa(tab)).Style(style.Grow(1), style.MinHeight(0)).Children(func() {
				ui.Column().Style(style.Padding(0, 0, 12, 0)).Children(func() {
					ui.DynamicOn(func() string {
						a.readDocker()
						if d.err != nil {
							return d.err.Error()
						}
						return ""
					}, func(errMsg string) {
						if errMsg != "" {
							ui.Column().Style(style.Padding(6, 16, 8, 16)).Children(func() { warningRow(errMsg) })
						}
					})
					ui.DynamicOn(func() bodyPhaseKey {
						a.readDocker()
						phase := 2
						switch {
						case d.data == nil && d.err == nil:
							phase = 0
						case d.data == nil:
							phase = 1
						}
						return bodyPhaseKey{phase: phase, tab: tab}
					}, func(bp bodyPhaseKey) {
						switch bp.phase {
						case 0:
							ui.Column().Style(style.Padding(8, 16)).Children(func() { tableSkeleton(locales.DockerDetailReading()) })
						case 1:
						default:
							switch bp.tab {
							case 1:
								ui.DynamicOn(func() envKey {
									a.readDocker()
									rk, rl := "", -1
									if d.secret.revealed != nil {
										rk = d.secret.revealed.key
										rl = len(d.secret.revealed.value)
									}
									return envKey{
										data:        d.data,
										errText:     d.secret.err,
										revealedKey: rk,
										revealedLen: rl,
										canRead:     a.ReadDockerEnv != nil && a.SecretTimer != nil && s.err == nil,
									}
								}, func(k envKey) {
									if k.data != nil {
										a.dockerEnv(id)
									}
								})
							case 2:
								ui.DynamicOn(func() *docker.ContainerDetail {
									a.readDocker()
									return d.data
								}, func(data *docker.ContainerDetail) {
									if data == nil {
										return
									}
									ui.Column().Style(style.Gap(10), style.Padding(4, 16, 12, 16)).Children(func() {
										toolNote(locales.DockerInspectMasked())
										ui.Column().Style(style.Padding(10, 12), style.Radius(8), style.Background(pal.Subtle), style.BorderWidth(1), style.BorderColor(pal.Line)).Children(func() {
											ui.Text(data.Inspect).Style(style.Font(FontMono), style.FontSize(11.5)).Selectable()
										})
									})
								})
							default:
								ui.DynamicOn(func() statusKey {
									item, ok := currentItem()
									if !ok {
										return statusKey{}
									}
									return makeStatusKey(item)
								}, func(_ statusKey) {
									item, ok := peekItem()
									if !ok {
										return
									}
									a.dockerDetailProblemBanner(item)
								})
								ui.Dynamic(func() {
									item, ok := currentItem()
									if !ok {
										return
									}
									a.dockerDetailMetricsCharts(item)
								})
								ui.DynamicOn(func() overviewStaticKey {
									item, ok := currentItem()
									if !ok || d.data == nil {
										return overviewStaticKey{}
									}
									health := ""
									if item.State.Health != nil {
										health = item.State.Health.Status
									}
									return overviewStaticKey{
										data:   d.data,
										status: item.State.Status,
										active: item.Active(),
										health: health,
									}
								}, func(k overviewStaticKey) {
									if k.data == nil {
										return
									}
									item, ok := peekItem()
									if !ok {
										return
									}
									a.dockerDetailOverviewStatic(item, k.data)
								})
							}
						}
					})
				})
			})
		})
	})
}

func (a *App) dockerDetailProject(item docker.Container) {
	name := "Compose " + item.Compose.Name
	if item.Compose.Dir != "" {
		name += " · " + tilde(item.Compose.Dir, a.Home)
	}
	if slices.ContainsFunc(a.Projects, func(p projects.Project) bool { return p.Dir == item.Compose.Dir }) {
		b := ui.ButtonBase().Key("docker-detail-project").Style(style.Height(26), style.Radius(13), style.Padding(0, 8), style.Gap(6), style.AlignSelf(style.Start), style.MaxWidth(style.Percent(
			100)), style.MinWidth(0), style.Align(style.Center), style.BorderWidth(1), style.BorderColor(pal.ControlBorder), style.Hover(style.Background(pal.Muted))).Label(name).
			OnClick(func() { a.router.Push(projectPath(item.Compose.Dir)) })
		b.Children(func() {
			ui.Icon(Icon("folder-open")).Style(style.Width(14), style.Height(14), style.NoShrink(true))
			tipIfTruncated(clipped(name).Style(style.FontSize(12), style.MinWidth(0)), name)
		})
		return
	}
	clippedTip(name, "", 12, 0).Style(style.TextColor(style.Palette.TextMuted))
}

func (a *App) dockerDetailActions(item docker.Container) {
	s := &a.engine.containers
	ui.Row().Style(style.Gap(iconActionGap), style.Align(style.Center), style.NoShrink(true)).Children(func() {
		kubeIconAction("scroll-text", locales.KubeLogsOpen()).
			Disabled(a.StreamDockerLogs == nil).
			OnClick(func() { a.openDockerLogs(item.Name, []docker.LogTarget{{ID: item.ID}}, false) })
		action, icon := ops.DockerStart, "play"
		switch {
		case item.State.Status == "paused":
			action, icon = ops.DockerUnpause, "play"
		case item.Active():
			action, icon = ops.DockerStop, "square"
		}
		if action.Applies(item) {
			kubeIconAction(icon, action.Label()+"…").
				Disabled(!a.canActOnDockerContainers()).
				OnClick(func() { a.planDockerContainers([]docker.Container{item}, action) })
		}
		if ops.DockerPause.Applies(item) {
			kubeIconAction("pause", ops.DockerPause.Label()+"…").
				Disabled(!a.canActOnDockerContainers()).
				OnClick(func() { a.planDockerContainers([]docker.Container{item}, ops.DockerPause) })
		}
		if ops.DockerRestart.Applies(item) {
			kubeIconAction("refresh-cw", ops.DockerRestart.Label()+"…").
				Disabled(!a.canActOnDockerContainers()).
				OnClick(func() { a.planDockerContainers([]docker.Container{item}, ops.DockerRestart) })
		}
		if a.StartDockerExec != nil {
			kubeIconAction("square-terminal", locales.KubeTermOpen()).
				Disabled(item.State.Status != "running" || s.err != nil).
				OnClick(func() { a.openDockerTerminal(item) })
		}
		kubeIconAction("terminal", locales.KubeShellAction()).
			Disabled(a.OpenDockerShell == nil || item.State.Status != "running" || s.detail.shellRequest != nil || s.err != nil).
			OnClick(func() { a.openDockerShell(item) })
		kubeDangerIconAction("trash-2", ops.DockerRemove.Label()+"…").
			Disabled(!a.canActOnDockerContainers() || !ops.DockerRemove.Applies(item)).
			OnClick(func() { a.planDockerContainers([]docker.Container{item}, ops.DockerRemove) })
	})
}

func (a *App) dockerDetailProblemBanner(item docker.Container) {
	problem := dockerContainerProblem(item)
	if problem == "" {
		return
	}
	bg, fg, icon := pal.DangerSoft, pal.DangerText, "circle-alert"
	if item.State.Status == "restarting" {
		bg, fg, icon = pal.WarningSoft, pal.WarningText, "triangle-alert"
	}
	ui.Column().Style(style.Gap(8), style.Margin(0, 16, 10, 16), style.Padding(12, 14), style.Radius(10), style.Background(bg)).Children(func() {
		ui.Row().Style(style.Gap(8), style.Align(style.Start)).Children(func() {
			ui.Icon(Icon(icon)).Style(style.Width(15), style.Height(15), style.NoShrink(true), style.TextColor(fg), style.Margin(1, 0, 0, 0))
			ui.Text(problem).Style(style.FontSize(12.5), style.FontWeight(500), style.TextColor(fg), style.Grow(1), style.MinWidth(0))
		})
		if port := item.ConflictPort(); port > 0 {
			ui.Row().Style(style.Padding(0, 0, 0, 23)).Children(func() {
				ui.Button(locales.DockerOpenPorts()).Key("docker-detail-conflict").Style(style.Height(24)).OnClick(func() {
					a.portsFilter = strconv.Itoa(port)
					a.router.Push(portsPage)
				})
			})
		}
	})
}

func (a *App) dockerDetailOverviewStatic(item docker.Container, d *docker.ContainerDetail) {
	if len(d.Ports)+len(d.Mounts) != 0 {
		detailSection(locales.DockerPortsMounts())
		a.dockerPortsMounts(item, d)
	}
	detailSection(locales.Details())
	a.dockerDetailFactsCard(item, d)
	if len(d.Health) > 0 {
		detailSection(locales.DockerHealthChecks())
		dockerHealthChecksCard(d.Health)
	}
	if len(d.Networks) > 0 {
		detailSection(locales.DockerViewNetworks())
		dockerNetworksCard(d.Networks)
	}
	if len(d.Labels) > 0 {
		detailSection(locales.DockerLabels())
		dockerLabelsCard(d.Labels)
	}
}

func dockerDetailMetricTile(label, value string) {
	ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(3), style.Padding(9, 12), style.Radius(9), style.Background(pal.Subtle), style.BorderWidth(1), style.BorderColor(pal.Line)).Children(func() {
		ui.Text(strings.ToUpper(label)).Style(style.FontSize(10.5), style.FontWeight(500), style.TextColor(pal.TextFaint), style.SingleLine(true))
		ui.Text(value).ContentTransition(numericTransition).Style(style.Font(FontMono), style.FontSize(15), style.FontWeight(600), style.SingleLine(true))
	})
}

func (a *App) dockerDetailFactsCard(item docker.Container, d *docker.ContainerDetail) {
	command := strings.TrimSpace(strings.Join(append([]string{d.Path}, d.Args...), " "))
	copyEnd := func(val string) func() {
		return func() {
			iconButton("copy", locales.KubeLogsCopy()).OnClick(func() { copyName(val) })
		}
	}
	var rows []detailFactRow
	if d.Image != "" {
		rows = append(rows, detailFactRow{label: locales.DockerImage(), value: d.Image, tooltip: d.Image, end: copyEnd(d.Image)})
	}
	if d.ImageID != "" {
		rows = append(rows, detailFactRow{label: locales.DockerImageID(), value: shortDockerHash(d.ImageID), tooltip: d.ImageID, end: copyEnd(d.ImageID)})
	}
	for _, digest := range d.Digests {
		rows = append(rows, detailFactRow{label: locales.DockerImageDigest(), value: shortDockerHash(digest), tooltip: digest, end: copyEnd(digest)})
	}
	if command != "" {
		rows = append(rows, detailFactRow{label: locales.DockerCommand(), value: command, tooltip: command, end: copyEnd(command)})
	}
	if d.Platform != "" {
		rows = append(rows, detailFactRow{label: locales.DockerPlatform(), value: d.Platform})
	}
	if d.RestartPolicy != "" {
		rows = append(rows, detailFactRow{label: locales.DockerRestartPolicy(), value: d.RestartPolicy})
	}
	if item.State.Health != nil && item.Active() {
		hl, hbg, hfg := dockerHealthBadge(item.State.Health.Status)
		rows = append(rows, detailFactRow{label: locales.DockerHealth(), value: hl, chip: true, chipBg: hbg, chipFg: hfg})
	}
	detailFactsCard(rows)
}

func shortDockerHash(s string) string {
	if prefix, hex, ok := strings.Cut(s, "sha256:"); ok && len(hex) > 12 {
		return prefix + "sha256:" + hex[:12] + "…"
	}
	return s
}

func dockerHealthBadge(status string) (string, style.Color, style.Color) {
	switch status {
	case "healthy":
		return locales.DockerHealthHealthy(), pal.SuccessSoft, pal.SuccessText
	case "unhealthy":
		return locales.DockerHealthUnhealthy(), pal.DangerSoft, pal.DangerText
	case "starting":
		return locales.DockerHealthStarting(), pal.WarningSoft, pal.WarningText
	default:
		return status, pal.Muted, style.Palette.TextMuted
	}
}

func dockerHealthChecksCard(checks []docker.HealthCheck) {
	ui.Column().Style(style.Margin(0, 16, 6, 16), style.Radius(9), style.Overflow(style.Clip), style.BorderWidth(1), style.BorderColor(pal.Line)).Children(func() {
		total := len(checks)
		for idx, check := range slices.Backward(checks) {
			row := ui.Row().Key(fmt.Sprintf("hc-%d", idx)).Style(style.Padding(8, 12), style.Gap(10), style.Align(style.Start))
			if idx > 0 && total > 1 {
				row.Style(style.BorderWidth(0, 0, 1, 0), style.BorderColor(pal.Line))
			}
			ok := check.ExitCode == 0
			icon, color, badgeBg, badgeFg, badgeText := "circle-x", style.Palette.Danger, pal.DangerSoft, pal.DangerText, locales.DockerContainerExit(check.ExitCode)
			if ok {
				icon, color, badgeBg, badgeFg, badgeText = "circle-check", style.Palette.Success, pal.SuccessSoft, pal.SuccessText, locales.DockerHealthPassed()
			}
			row.Children(func() {
				ui.Icon(Icon(icon)).Style(style.Width(14), style.Height(14), style.NoShrink(true), style.TextColor(color), style.Margin(2, 0, 0, 0))
				ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(3)).Children(func() {
					ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
						aiTag(badgeText, badgeBg, badgeFg).Style(style.NoShrink(true))
						ui.Text(check.End.Local().Format("15:04:05")).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint), style.SingleLine(true))
					})
					if output := strings.TrimSpace(check.Output); output != "" {
						ui.Text(output).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(style.Palette.TextMuted)).Selectable()
					}
				})
			})
		}
	})
}

func dockerNetworksCard(networks map[string]string) {
	names := slices.Sorted(maps.Keys(networks))
	ui.Column().Style(style.Margin(0, 16, 6, 16), style.Radius(9), style.Overflow(style.Clip), style.BorderWidth(1), style.BorderColor(pal.Line)).Children(func() {
		for i, name := range names {
			ip := networks[name]
			row := ui.Row().Key("net-"+name).Style(style.Padding(7, 12), style.Gap(10), style.Align(style.Center))
			if i < len(names)-1 {
				row.Style(style.BorderWidth(0, 0, 1, 0), style.BorderColor(pal.Line))
			}
			row.Children(func() {
				ui.Icon(Icon("network")).Style(style.Width(13), style.Height(13), style.NoShrink(true), style.TextColor(pal.TextFaint))
				clippedTip(name, FontMono, 12, 0).Style(style.Grow(1), style.MinWidth(0))
				if ip != "" {
					aiTag(ip, pal.Muted, pal.MonoText).Style(style.Font(FontMono), style.NoShrink(true))
					iconButton("copy", locales.KubeLogsCopy()).OnClick(func() { copyName(ip) })
				}
			})
		}
	})
}

func dockerLabelsCard(labels map[string]string) {
	keys := slices.Sorted(maps.Keys(labels))
	ui.Column().Style(style.Margin(0, 16, 6, 16), style.Radius(9), style.Overflow(style.Clip), style.BorderWidth(1), style.BorderColor(pal.Line)).Children(func() {
		for i, key := range keys {
			row := ui.Column().Key("lbl-"+key).Style(style.Padding(7, 12), style.Gap(2))
			if i < len(keys)-1 {
				row.Style(style.BorderWidth(0, 0, 1, 0), style.BorderColor(pal.Line))
			}
			row.Children(func() {
				ui.Text(key).Style(style.Font(FontMono), style.FontSize(10.5), style.TextColor(style.Palette.TextMuted)).Selectable()
				ui.Text(cmp.Or(labels[key], "—")).Style(style.Font(FontMono), style.FontSize(11.5)).Selectable()
			})
		}
	})
}

func (a *App) dockerPortsMounts(item docker.Container, d *docker.ContainerDetail) {
	c := ui.Current()
	type entry struct {
		key, icon, name, info, url, button string
	}
	var entries []entry
	for _, port := range slices.Sorted(maps.Keys(d.Ports)) {
		if len(d.Ports[port]) == 0 {
			entries = append(entries, entry{key: "port:" + port, icon: "network", name: port, info: locales.DockerUnpublishedPort()})
		}
		for _, binding := range d.Ports[port] {
			address, button := binding.URL(port), ""
			if item.State.Status == "running" && address != "" {
				button = locales.OpOpenLink()
			}
			info := cmp.Or(address, strings.Trim(binding.HostIP+":"+binding.HostPort, ":"))
			if item.State.Status == "paused" {
				info = strings.TrimSpace(info + " · " + locales.DockerContainerPaused())
			} else if item.State.Status != "running" {
				info = strings.TrimSpace(info + " · " + locales.DockerContainerStopped())
			}
			entries = append(entries, entry{
				key:    binding.HostIP + ":" + binding.HostPort + "/" + port,
				icon:   "network",
				name:   binding.HostPort + " → " + port,
				info:   info,
				url:    address,
				button: button,
			})
		}
	}
	for i, mount := range d.Mounts {
		access := locales.DockerMountReadOnly()
		if mount.RW {
			access = locales.DockerMountWrite()
		}
		source := cmp.Or(mount.Name, tilde(mount.Source, a.Home), mount.Type)
		entries = append(entries, entry{
			key:  fmt.Sprintf("mount:%d", i),
			icon: "hard-drive",
			name: source + " → " + mount.Destination,
			info: mount.Type + " · " + access,
		})
	}
	ui.Column().Style(style.Margin(0, 16, 6, 16), style.Radius(9), style.Overflow(style.Clip), style.BorderWidth(1), style.BorderColor(pal.Line)).Children(func() {
		for i, e := range entries {
			row := ui.Row().Key(e.key).Style(style.Padding(8, 12), style.Gap(10), style.Align(style.Center))
			if i < len(entries)-1 {
				row.Style(style.BorderWidth(0, 0, 1, 0), style.BorderColor(pal.Line))
			}
			row.Children(func() {
				ui.Icon(Icon(e.icon)).Style(style.Width(14), style.Height(14), style.NoShrink(true), style.TextColor(pal.TextFaint))
				ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
					ui.Text(e.name).Style(style.Font(FontMono), style.FontSize(12)).Selectable()
					ui.Text(e.info).Style(style.FontSize(11), style.TextColor(pal.TextFaint))
				})
				if e.button != "" {
					url := e.url
					kubeActionButton("external-link", e.button, 24).Key("open-" + e.key).Tooltip(url).OnClick(func() { c.OpenURL(url) })
				}
			})
		}
	})
}

func (a *App) dockerEnv(id string) {
	c := ui.Current()
	s := &a.engine.containers
	v := &s.detail.secret
	ui.Column().Style(style.Gap(10), style.Padding(4, 16, 12, 16)).Children(func() {
		toolNote(locales.DockerInspectMasked())
		if v.err != "" {
			warningRow(v.err)
		}
		if len(s.detail.data.EnvKeys) == 0 {
			toolNote(locales.KubeSecretNoKeys())
			return
		}
		canRead := a.ReadDockerEnv != nil && a.SecretTimer != nil && s.err == nil
		ui.Column().Style(style.Radius(9), style.Overflow(style.Clip), style.BorderWidth(1), style.BorderColor(pal.Line)).Children(func() {
			for i, key := range s.detail.data.EnvKeys {
				row := ui.Row().Key(key).Style(style.Gap(6), style.Align(style.Center), style.Padding(7, 12))
				if i < len(s.detail.data.EnvKeys)-1 {
					row.Style(style.BorderWidth(0, 0, 1, 0), style.BorderColor(pal.Line))
				}
				row.Children(func() {
					reveal := v.revealed
					shown := reveal != nil && reveal.key == key
					ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(3)).Children(func() {
						clippedTip(key, FontMono, 12, 0)
						switch {
						case !shown:
							ui.Text("••••••••").Style(style.Font(FontMono), style.FontSize(11), style.TextColor(style.Palette.TextMuted))
						case len(reveal.value) == 0:
							ui.Text(locales.KubeSecretEmptyValue()).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
						default:
							secretValue(reveal)
						}
					})
					if shown {
						iconButton("eye-off", locales.KubeSecretHide(key)).OnClick(func() {
							v.hide()
							a.NotifyDocker()
						})
					} else {
						iconButton("eye", locales.KubeSecretShow(key)).Disabled(!canRead).
							OnClick(func() { a.loadDockerEnv(c, id, key, false) })
					}
					iconButton("copy", locales.KubeSecretCopy(key)).Disabled(!canRead).
						OnClick(func() { a.loadDockerEnv(c, id, key, true) })
				})
			}
		})
	})
}

func (a *App) loadDockerEnv(c *ui.Context, id, key string, copyValue bool) {
	s := &a.engine.containers
	v := &s.detail.secret
	v.cancel()
	if !copyValue {
		v.hide()
	}
	v.err = ""
	a.NotifyDocker()
	req := &secretRequest{key: key}
	v.request = req
	target := s.target
	req.stop = a.ReadDockerEnv(target, id, key, func(value []byte, err error) {
		if v.request != req || s.detail.tab != 1 || !a.isWatchingDockerContainer(target) {
			clear(value)
			return
		}
		v.cancel()
		if err != nil {
			clear(value)
			v.err = err.Error()
			a.NotifyDocker()
			return
		}
		a.presentSecret(c, v, key, value, copyValue)
		a.NotifyDocker()
	})
}

func (a *App) isWatchingDockerContainer(target docker.Target) bool {
	if a.engine.view != dockerContainers || a.router.Path() != dockerEnginePage {
		return false
	}
	current, problem := a.engineTarget(a.router.Query("context"))
	return problem == "" && current == target
}
