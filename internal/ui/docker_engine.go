package ui

import (
	"fmt"
	"net/url"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/docker"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/locales"
)

// dockerPage is Docker: the CLI, its contexts, the engines and projects.
const dockerPage = "/tools/docker"

// dockerEnginePage is a local context's engine: its overview, containers,
// images, volumes and networks, read while the page shows.
const dockerEnginePage = dockerPage + "/engine"

// dockerEnginePath is the engine page of the context name.
func dockerEnginePath(name string) string {
	return dockerEnginePage + "?context=" + url.QueryEscape(name)
}

// The views of an engine, in their chips' order.
const (
	dockerOverview = iota
	dockerContainers
	dockerImages
	dockerVolumes
	dockerNetworks
)

type dockerView struct{ label, icon string }

func dockerViews() []dockerView {
	return []dockerView{
		{locales.DockerViewOverview(), "layout-dashboard"},
		{locales.DockerViewContainers(), "container"},
		{locales.DockerViewImages(), "layers"},
		{locales.DockerViewVolumes(), "hard-drive"},
		{locales.DockerViewNetworks(), "network"},
	}
}

// dockerEngineState is the engine page's: the view shown, what it reads
// and what it read.
type dockerEngineState struct {
	// view stays as the user left it, so the sidebar comes back to it.
	view        int
	contextOpen bool
	// target is the engine the data was read from; running is what the
	// watch reads, with refresh, and stop ends it.
	target, running string
	refresh, watch  int
	stop            func()
	data            *docker.Engine
	err             error
	// reading is true from a read the user waits for to its answer.
	reading      bool
	problemCount int
	containers   dockerContainersState
	images       dockerImagesState
	resources    dockerResourcesState
	term         terminalDrawerState
	logDrawer    logDrawerState
}

// engineTarget is the engine of the context name, or why Hearth cannot
// read it.
func (a *App) engineTarget(name string) (docker.Target, string) {
	if srvName, ok := strings.CutPrefix(name, "ssh:"); ok {
		for _, tun := range a.SSHTunnels {
			if tun.RemoteSocket != "" && tun.ServerName == srvName {
				cli := ""
				if st, found := a.Snapshot.Tool("docker"); found {
					if active := inventory.TerminalCopy(st.Installations); active >= 0 {
						cli = st.Installations[active].Path
					}
				}
				if cli == "" {
					return docker.Target{}, locales.DockerEngineNoCli()
				}
				return docker.Target{
					Docker:   cli,
					Context:  name,
					Endpoint: fmt.Sprintf("tcp://127.0.0.1:%d", tun.LocalPort),
					Provider: "SSH",
				}, ""
			}
		}
	}
	st, ok := a.Snapshot.Tool("docker")
	if !ok || st.Docker == nil {
		return docker.Target{}, locales.DockerEngineMissing(name)
	}
	var context *inventory.DockerContext
	for i, k := range st.Docker.Contexts {
		if k.Name == name {
			context = &st.Docker.Contexts[i]
		}
	}
	switch {
	case context == nil:
		return docker.Target{}, locales.DockerEngineMissing(name)
	case !context.Local:
		return docker.Target{}, locales.DockerEngineRemote(name)
	}
	active := inventory.TerminalCopy(st.Installations)
	if active < 0 {
		return docker.Target{}, locales.DockerEngineNoCli()
	}
	target := docker.Target{Docker: st.Installations[active].Path, Context: name, Endpoint: context.Endpoint, Provider: context.Engine}
	if profile, ok := dockerColimaProfile(st.Docker, name); ok {
		target.Provider, target.ColimaProfile = "Colima", profile.Name
	}
	return target, ""
}

// dockerOpenable reports that the context's engine has a page: a local
// context, with a CLI to read it.
func (a *App) dockerOpenable(name string) bool {
	_, problem := a.engineTarget(name)
	return problem == "" && a.WatchDocker != nil
}

// entryPath resolves the sidebar destination for the current session.
func (a *App) entryPath(path string) string {
	if path == kubePage {
		return a.kubeEntryPath()
	}
	if path == packagesPage {
		return a.packagesEntryPath()
	}
	if path != dockerPage || !a.dockerAnswers() {
		return path
	}
	st, _ := a.Snapshot.Tool("docker")
	if !a.dockerOpenable(st.Docker.Selected) {
		return path
	}
	return dockerEnginePath(st.Docker.Selected)
}

// syncDocker keeps the watch of the engine page's engine running while
// the page shows and stops it once it does not, as syncCluster does for
// clusters.
func (a *App) syncDocker() {
	s := &a.engine
	var t docker.Target
	target := ""
	if a.router.Path() == dockerEnginePage && a.WatchDocker != nil && a.Snapshot != nil {
		if tt, problem := a.engineTarget(a.router.Query("context")); problem == "" {
			t = tt
			target = fmt.Sprintf("%q", []string{t.Docker, t.Context, t.Endpoint, t.Provider, t.ColimaProfile})
		}
	}
	running := ""
	if !a.WindowHidden && target != "" {
		running = fmt.Sprintf("%s#%d", target, s.refresh)
	}
	a.syncDockerContainers(t, running)
	a.syncDockerImages(t, running)
	a.syncDockerResources(t, running)
	overview := s.view == dockerOverview
	if running != "" && overview {
		running += "/overview"
	}
	if running == s.running {
		return
	}
	if s.stop != nil {
		s.stop()
		s.stop = nil
	}
	s.running = running
	s.watch++
	if target != s.target {
		// Another engine: what was read is not its.
		s.target, s.data, s.err, s.problemCount = target, nil, nil, 0
	}
	if running == "" {
		s.reading = false
		return
	}
	watch := s.watch
	s.reading = true
	s.stop = a.WatchDocker(t, overview, func(e docker.Engine, err error) {
		if s.watch != watch {
			return
		}
		s.reading = false
		if err != nil {
			s.err = err
			a.NotifyDocker()
			return
		}
		if overview {
			s.problemCount = len(e.Overview.Problems)
		}
		s.data, s.err = &e, nil
		a.NotifyDocker()
	})
}

// StopDocker ends the engine page's reads, as the window closes.
func (a *App) StopDocker() {
	s := &a.engine
	s.containers.stopWatch()
	s.containers.pending = nil
	s.containers.closeLogs()
	s.containers.closeDetail()
	s.term.closeAll()
	s.images.stopWatch()
	s.resources.stopWatch()
	if s.stop != nil {
		s.stop()
		s.stop, s.running, s.reading = nil, "", false
		s.watch++
	}
}

func (a *App) dockerEngineView(name string) {
	s := &a.engine
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
		a.dockerEngineHeader(name)
		ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Gap(14), style.Padding(20, 28, 24, 28)).Children(func() {
			ui.Dynamic(func() {
				a.readDocker()
				ui.Row().Style(style.Gap(6), style.Wrap(true), style.NoShrink(true)).Children(func() {
					for i, v := range dockerViews() {
						count := 0
						if i == dockerContainers {
							switch {
							case s.containers.loaded:
								for _, item := range s.containers.items {
									if item.Problem() {
										count++
									}
								}
							case s.view == dockerOverview && s.data != nil:
								count = len(s.data.Overview.Problems)
							default:
								count = s.problemCount
							}
						}
						kindChip(&s.view, i, v.icon, v.label, count, func() { a.NotifyDocker() })
					}
				})
			})
			type dockerEngineMode struct {
				state int // 0=waiting, 1=problem, 2=down, 3=reading, 4=ready
				view  int
			}
			mode := ui.NewMemo(func() dockerEngineMode {
				a.readSnap()
				a.readDocker()
				_, problem := a.engineTarget(name)
				switch {
				case a.Snapshot == nil:
					return dockerEngineMode{state: 0}
				case problem != "":
					return dockerEngineMode{state: 1}
				case s.data == nil && s.err != nil:
					return dockerEngineMode{state: 2}
				case s.data == nil:
					return dockerEngineMode{state: 3}
				default:
					return dockerEngineMode{state: 4, view: s.view}
				}
			})
			ui.Dynamic(func() {
				m := mode.Get()
				switch m.state {
				case 0:
					toolNote(locales.CleanupWaiting())
				case 1:
					ui.Dynamic(func() {
						a.readSnap()
						_, problem := a.engineTarget(name)
						if problem != "" {
							warningRow(problem)
						}
					})
				case 2:
					ui.Dynamic(func() {
						a.readDocker()
						a.readSnap()
						if s.err != nil {
							a.dockerEngineDown(name, s.err)
						}
					})
				case 3:
					tableSkeleton(locales.DockerEngineReading(name))
				default:
					ui.Dynamic(func() {
						a.readDocker()
						a.readSnap()
						a.readOps()
						if s.err == nil {
							return
						}
						ui.Row().Style(style.Gap(10), style.Padding(10, 14), style.Radius(10), style.Align(style.Center), style.Background(pal.WarningSoft), style.BorderWidth(1), style.BorderColor(pal.Divider)).Children(func() {
							ui.Icon(Icon("triangle-alert")).Style(style.Width(15), style.Height(15), style.NoShrink(true), style.TextColor(style.Palette.Warning))
							ui.Text(locales.KubeClusterStale(s.err.Error())).Style(style.FontSize(12), style.TextColor(pal.WarningText), style.Grow(1), style.MinWidth(0))
							st, _ := a.Snapshot.Tool("docker")
							if profile, ok := dockerColimaProfile(st.Docker, name); ok && (profile.Status == "stopped" || profile.Status == "") {
								ui.Button(locales.TrayColimaStart()).Key("engine-stale-start-colima").Style(style.Height(controlHeight), style.NoShrink(true)).Disabled(a.BuildPlan == nil).
									OnClick(func() { a.changeColima(*st.Docker.Colima, profile, ops.ColimaStart, ops.ColimaLimits{}) })
							} else if plan, ok := a.engineStartPlan(); ok && st.Docker != nil && st.Docker.Selected == name {
								ui.Button(plan.Title+"…").Key("engine-stale-start").Style(style.Height(controlHeight), style.NoShrink(true)).OnClick(func() { a.Propose(plan) })
							}
						})
					})
					switch m.view {
					case dockerOverview:
						a.canvasScroll("docker-overview-scroll", func() {
							ui.Column().Style(style.Gap(14)).Children(func() {
								ui.Dynamic(func() {
									a.readDocker()
									a.readSnap()
									a.readOps()
									if s.data != nil {
										a.dockerOverviewView(name, *s.data)
									}
								})
							})
						})
					case dockerContainers:
						a.dockerContainersView()
					case dockerImages:
						a.dockerImagesView()
					case dockerVolumes, dockerNetworks:
						a.dockerResourcesView()
					}
				}
			})
		})
		a.dockerLogsDrawer()
		a.dockerTerminalDrawer()
	})
}

// dockerEngineHeader is the page's path: the context and the view, each a
// select; how fresh the data is, and a button reading it again.
func (a *App) dockerEngineHeader(name string) {
	c := ui.Current()
	s := &a.engine
	titleBar := c.TitleBar()
	contextOpen := boundSignal(func() bool {
		a.readDocker()
		return s.contextOpen
	}, func(v bool) {
		s.contextOpen = v
		a.NotifyDocker()
	})
	ui.Row().Style(
		style.Height(56),
		style.NoShrink(true),
		style.Align(style.Center),
		style.Gap(6),
		style.Dynamic(func() style.Attr {
			right := float32(28)
			if bar := titleBar.Get(); bar.Right > 0 {
				right = bar.Right + 12
			}
			return style.Padding(0, right, 0, 20)
		}),
	).DragWindow().Children(func() {
		a.historyNav()
		breadcrumbRoot("docker-root", "brand/docker", "Docker", locales.BackToDocker(), func() { a.router.Push(dockerPage) })
		pathSlash()
		ctxIcon := "brand/docker"
		if st, _ := a.Snapshot.Tool("docker"); st.Docker != nil {
			for _, ctx := range st.Docker.Contexts {
				if ctx.Name == name {
					ctxIcon = dockerContextIcon(st.Docker, ctx)
					break
				}
			}
		}
		anchor := pathButton("engine-context", ctxIcon, name, 0)
		anchor.OnClick(func() {
			contextOpen.Set(!contextOpen.Peek())
		})
		styledPopover(anchor, contextOpen, func() { a.dockerContextPopover(name, contextOpen) })
		ui.Box().Style(style.Grow(1), style.Height(1))
		a.dockerFreshness()
		headerRefreshButton("docker-engine-refresh", locales.KubeClusterRefresh(), func() bool {
			a.readDocker()
			return s.reading
		}, false, func() {
			s.refresh++
			a.NotifyDocker()
		})
	})
}

// dockerFreshness says when the engine was read: how long ago while reads
// keep coming, and why after one failed.
func (a *App) dockerFreshness() {
	s := &a.engine
	ui.Row().Style(style.Gap(6), style.Align(style.Center), style.NoShrink(true), style.Padding(0, 4)).Children(func() {
		ui.Box().Style(style.Width(6), style.Height(6), style.Radius(3), style.Background(func() style.Color {
			a.readDocker()
			switch {
			case s.err != nil:
				return style.Palette.Warning
			case s.data != nil:
				return style.Palette.Success
			default:
				return pal.TextFaint
			}
		}))
		ui.Text(func() string {
			a.readDocker()
			switch {
			case s.err != nil:
				return locales.DockerUnavailable()
			case s.data != nil:
				return liveFreshness(s.data.Taken, a.WindowHidden)
			default:
				return locales.KubeClusterConnecting()
			}
		}).Style(style.FontSize(11.5), style.TextColor(style.Palette.TextMuted), style.SingleLine(true), style.MaxWidth(260))
	})
}

// dockerContextPopover chooses the local engine the page shows; it does
// not change the CLI's context.
func (a *App) dockerContextPopover(name string, contextOpen *ui.Signal[bool]) {
	ui.Column().Style(style.Width(280), style.Gap(2), style.Padding(6)).Children(func() {
		ui.Dynamic(func() {
			a.readSnap()
			st, _ := a.Snapshot.Tool("docker")
			if st.Docker == nil {
				return
			}
			for _, k := range st.Docker.Contexts {
				if !k.Local {
					continue
				}
				active := k.Name == name
				row := ui.ButtonBase().Key("engine-context-"+k.Name).Style(
					style.Direction(style.Horizontal),
					style.Padding(6, 8),
					style.Radius(7),
					style.Align(style.Center),
					style.Gap(8),
					style.When(active, style.Background(pal.ActiveRow)),
					style.When(!active, style.Hover(style.Background(colorMenuHoverBg))),
				).Label(k.Name)
				row.OnClick(func() {
					contextOpen.Set(false)
					if !active {
						a.router.Replace(dockerEnginePath(k.Name))
					}
				}).Children(func() {
					entityTile(dockerContextIcon(st.Docker, k), 24)
					engine := dockerContextEngine(st.Docker, k)
					ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(1)).Children(func() {
						ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
							clipped(k.Name).Style(style.FontSize(12.5), style.FontWeight(500))
							if k.Name == st.Docker.Selected {
								aiTag(locales.DockerInCli(), pal.InfoSoft, pal.InfoText)
							}
						})
						if caption := dockerContextPopoverCaption(k, engine, a.Home); caption != "" {
							clipped(caption).Style(style.FontSize(10.5), style.TextColor(pal.TextFaint))
						}
					})
					if active {
						ui.Icon(Icon("check")).Style(style.Width(13), style.Height(13), style.TextColor(style.Palette.Accent), style.NoShrink(true))
					}
				})
			}
		})
		ui.Text(locales.DockerPickNote()).Style(style.FontSize(10.5), style.TextColor(pal.TextFaint), style.Padding(4, 8, 2, 8))
		ui.Box().Style(style.Height(1), style.Background(pal.Line), style.Margin(4, 2))
		allRow := ui.ButtonBase().Key("engine-all").Style(
			style.Direction(style.Horizontal),
			style.Padding(6, 8),
			style.Radius(7),
			style.Align(style.Center),
			style.Gap(6),
			style.Hover(style.Background(colorMenuHoverBg)),
		).Label(locales.KubeClusterAllContexts())
		allRow.OnClick(func() {
			contextOpen.Set(false)
			a.router.Push(dockerPage)
		}).Children(func() {
			ui.Text(locales.KubeClusterAllContexts()).Style(style.FontSize(12.5), style.FontWeight(500), style.TextColor(style.Palette.TextMuted), style.Grow(1), style.SingleLine(true))
			ui.Icon(Icon("chevron-right")).Style(style.Width(13), style.Height(13), style.TextColor(pal.TextFaint), style.NoShrink(true))
		})
	})
}

// dockerEngineDown is an engine that did not answer: what Docker said, and
// the plan that starts it when it is the selected context's.
func (a *App) dockerEngineDown(name string, err error) {
	ui.Column().Style(style.Gap(8), style.Padding(14, 16), style.Radius(12), style.Background(pal.WarningSoft), style.BorderWidth(1), style.BorderColor(pal.Divider)).Children(func() {
		ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
			ui.Icon(Icon("triangle-alert")).Style(style.Width(15), style.Height(15), style.TextColor(style.Palette.Warning))
			ui.Text(locales.DockerEngineDown(name)).Style(style.FontSize(13.5), style.FontWeight(600), style.TextColor(pal.WarningText))
		})
		ui.Text(err.Error()).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.WarningText))
		ui.Text(locales.DockerEngineDownHint()).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
		ui.Row().Style(style.Gap(8), style.Padding(4, 0, 0, 0)).Children(func() {
			st, _ := a.Snapshot.Tool("docker")
			if profile, ok := dockerColimaProfile(st.Docker, name); ok && profile.Status == "stopped" {
				ui.PrimaryButton(locales.TrayColimaStart()).Key("engine-start-colima").Style(style.Height(controlHeight)).Disabled(a.BuildPlan == nil).
					OnClick(func() { a.changeColima(*st.Docker.Colima, profile, ops.ColimaStart, ops.ColimaLimits{}) })
			} else if plan, ok := a.engineStartPlan(); ok && st.Docker != nil && st.Docker.Selected == name {
				ui.PrimaryButton(plan.Title + "…").Key("engine-start").Style(style.Height(controlHeight)).OnClick(func() { a.Propose(plan) })
			}
			ui.Button(locales.KubeClusterAllContexts()).Key("engine-contexts").Style(style.Height(controlHeight)).OnClick(func() { a.router.Push(dockerPage) })
		})
	})
}

// dockerContextCaption is what a context row says under its name: its
// engine and address.
func dockerContextCaption(k inventory.DockerContext, home string) string {
	text := endpointText(k.Endpoint, home)
	if k.Engine != "" {
		text = k.Engine + " · " + text
	}
	return text
}

// dockerContextPopoverCaption is the short secondary line in the engine
// header switcher: the engine name when it adds information, the
// management label when the context already carries the engine's name,
// or the socket address when no engine was identified.
func dockerContextPopoverCaption(k inventory.DockerContext, engine, home string) string {
	if engine != "" {
		if strings.EqualFold(engine, k.Name) {
			return dockerManagementLabel(engine)
		}
		return engine
	}
	return endpointText(k.Endpoint, home)
}
