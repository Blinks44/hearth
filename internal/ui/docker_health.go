package ui

import (
	"path/filepath"
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/docker"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/locales"
)

type dockerHealthRow struct {
	key, title, detail string
	action             func()
	button             string
	secondaryAction    func()
	secondaryButton    string
	danger             bool
}

func (a *App) dockerHealthCard(st inventory.ToolState, context string, health inventory.DockerHealth, overview bool) {
	c := ui.Current()
	d := st.Docker
	var rows []dockerHealthRow
	if overview && a.engine.data != nil {
		rows = a.dockerProblemRows(a.engine.data.Overview.Problems, context)
	}
	for _, issue := range d.CredentialIssues {
		title := locales.DockerHelperTitle()
		if issue.Registry != "" {
			title = locales.DockerHelperRegistry(issue.Registry)
		}
		detail := locales.DockerHelperInvalid()
		if issue.Name != "" {
			detail = locales.DockerHelperMissing("docker-credential-" + issue.Name)
		}
		row := dockerHealthRow{key: "helper:" + issue.Key, title: title, detail: detail, danger: true}
		if issue.Replacement != "" && a.canPlanDocker() {
			row.button = locales.DockerHelperFix()
			row.action = func() {
				a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
					return ops.DockerCredentialPlan(env, d.ConfigDir, issue)
				}, a.proposeOrSay)
			}
		} else if plan, ok := a.credentialHelperInstallPlan(issue.Name); ok && !a.op.running() {
			row.button = locales.DockerHelperInstall()
			row.action = func() { a.Propose(plan) }
			if a.canOpenFile() {
				path := filepath.Join(d.ConfigDir, "config.json")
				row.secondaryButton = locales.OpenInEditor()
				row.secondaryAction = func() { a.openFile(path) }
			}
		} else if a.canOpenFile() {
			path := filepath.Join(d.ConfigDir, "config.json")
			row.button = locales.OpenInEditor()
			row.action = func() { a.openFile(path) }
		}
		rows = append(rows, row)
	}
	for _, file := range d.BrokenPlugins {
		row := dockerHealthRow{key: "plugin:" + file, title: locales.DockerBrokenPlugin(file), detail: tilde(d.PluginDir, a.Home)}
		openFolder := func() {
			if err := a.Shell.OpenPath(d.PluginDir); err != nil {
				c.Toast(locales.OpenFailed(tilde(d.PluginDir, a.Home), err.Error()))
			}
		}
		if a.canPlanDocker() && filepath.IsAbs(d.PluginDir) {
			row.button = locales.DockerBrokenPluginRemove()
			row.action = func() {
				a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
					return ops.DockerRemoveBrokenPluginPlan(env, d.PluginDir, file, a.detect("docker"))
				}, a.proposeOrSay)
			}
			if a.Shell != nil {
				row.secondaryButton = locales.DockerOpenFolder()
				row.secondaryAction = openFolder
			}
		} else if a.Shell != nil {
			row.button = locales.DockerOpenFolder()
			row.action = openFolder
		}
		rows = append(rows, row)
	}
	if d.DefaultSocketIssue != "" && context == d.Selected {
		row := dockerHealthRow{key: "socket", title: locales.DockerDefaultSocket(), detail: locales.DockerSocketDifferent(d.Selected)}
		switch d.DefaultSocketIssue {
		case "missing":
			row.detail = locales.DockerSocketMissing(d.Selected)
		case "unavailable":
			row.detail = locales.DockerSocketUnavailable()
		}
		var selectedEndpoint string
		for _, ctx := range d.Contexts {
			if ctx.Name == d.Selected {
				selectedEndpoint = ctx.Endpoint
				break
			}
		}
		if d.DefaultSocketIssue != "unavailable" && a.canPlanDocker() {
			if plan, ok := ops.DockerDefaultSocketPlan(d.Selected, selectedEndpoint, a.detect("docker")); ok {
				row.button = locales.DockerSocketLinkButton(d.Selected)
				row.action = func() { a.Propose(plan) }
			}
		}
		if row.action == nil {
			if d.DefaultSocketIssue != "unavailable" || a.dockerAnswers() {
				row.button = locales.KubeShellCopy()
				command := run.TerminalCommand([]string{"docker", "--context", d.Selected, "ps"})
				row.action = func() {
					c.WriteClipboard(command)
					c.Toast(locales.PrepareCopied())
				}
			} else if plan, ok := a.engineStartPlan(); ok && !a.op.running() {
				row.button = plan.Title + "…"
				row.action = func() { a.Propose(plan) }
			}
		}
		rows = append(rows, row)
	}
	if profile, ok := dockerColimaProfile(d, context); ok && health.Memory > 0 &&
		float64(health.ContainerMemory)/float64(health.Memory) >= 0.8 {
		row := dockerHealthRow{
			key: "low-memory", title: locales.DockerLowMemory(),
			detail: locales.DockerLowMemoryDetail(formatBytes(health.ContainerMemory), formatBytes(health.Memory)),
			danger: true,
		}
		if profile.Status == "running" && profile.CPU > 0 && profile.Memory > 0 && profile.Disk > 0 && a.canPlanDocker() {
			row.button = locales.ColimaEdit()
			row.action = func() {
				a.colimaResize = newColimaResize(*d.Colima, profile)
				a.NotifyDocker()
			}
		}
		rows = append(rows, row)
	}
	for _, item := range health.Emulated {
		row := dockerHealthRow{
			key: "emulated:" + item.ID, title: locales.DockerEmulatedContainer(item.Name),
			detail: locales.DockerEmulatedDetail(item.ImageArch, item.EngineArch),
		}
		if a.dockerOpenable(context) && a.WatchDockerContainers != nil {
			row.button = locales.KubeClusterOpen()
			row.action = func() { a.requestDockerContainer(context, item.ID, item.Name, overview, false) }
		}
		rows = append(rows, row)
	}
	if len(rows) == 0 && !overview {
		return
	}

	body := func() {
		if overview {
			if a.engine.data.Overview.ContainersErr != nil {
				overviewMessage(locales.DockerOverviewContainersUnavailable())
			} else if len(rows) == 0 {
				overviewMessage(locales.DockerOverviewNoProblems())
			}
		}
		for i, row := range rows {
			dockerHealthRowView(row, i > 0 || !overview)
		}
	}
	if overview {
		overviewPanel(locales.DockerAttention(), strconv.Itoa(len(rows)), body)
	} else {
		listCard(locales.DockerAttention(), strconv.Itoa(len(rows)), body)
	}
}

func dockerHealthRowView(row dockerHealthRow, divider bool) {
	box := ui.Column().Key(row.key).Style(s.Gap(8), s.Padding(10, 13))
	if divider {
		box.Style(s.BorderWidth(1, 0, 0, 0), s.BorderColor(pal.Line))
	}
	box.Children(func() {
		ui.Row().Style(s.Gap(8), s.Align(s.Start)).Children(func() {
			icon, color := "triangle-alert", pal.WarningText
			if row.danger {
				icon, color = "circle-alert", pal.DangerText
			}
			ui.Box().Style(s.Padding(2, 0, 0, 0), s.NoShrink(true)).Children(func() {
				ui.Icon(Icon(icon)).Style(s.Width(15), s.Height(15), s.TextColor(color))
			})
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
				ui.Text(row.title).Style(s.FontSize(13))
				ui.Text(row.detail).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
			})
		})
		if row.action != nil || row.secondaryAction != nil {
			ui.Row().Style(s.Padding(0, 0, 0, 23), s.Gap(8), s.Wrap(true)).Children(func() {
				dockerHealthButton(row)
				if row.secondaryAction != nil {
					ui.Button(row.secondaryButton).Key("secondary").Style(s.Height(24), s.NoShrink(true)).OnClick(row.secondaryAction)
				}
			})
		}
	})
}

func dockerHealthButton(row dockerHealthRow) {
	if row.action != nil {
		ui.Button(row.button).Key("action").Style(s.Height(24), s.NoShrink(true)).OnClick(row.action)
	}
}

func (a *App) dockerRegistries(st inventory.ToolState, active int) {
	d := st.Docker
	if len(d.Registries) == 0 {
		return
	}
	listCard(locales.DockerRegistries(), strconv.Itoa(len(d.Registries)), func() {
		for _, registry := range d.Registries {
			detail := locales.DockerRegistryConfigured()
			if registry.MissingHelper {
				detail = locales.DockerRegistryBlocked()
			}
			listRowWrapped(registry.Name, detail, func() {
				if a.OpenDockerLogin == nil || active < 0 || st.Installations[active].Source.Shim || !filepath.IsAbs(d.ConfigDir) {
					return
				}
				ui.Button(locales.DockerRegistryLogin()).Key("docker-login:"+registry.Name).Style(s.Height(24), s.NoShrink(true)).
					Disabled(registry.MissingHelper).OnClick(func() {
					argv := []string{st.Installations[active].Path, "--config", d.ConfigDir, "login"}
					if registry.Name != docker.HubRegistry {
						argv = append(argv, registry.Name)
					}
					a.OpenDockerLogin(argv, func(err error) {
						if err != nil {
							a.planErr = locales.KubeShellLaunchFailed(err.Error())
							a.NotifyOps()
						}
					})
				})
			})
		}
	})
}
