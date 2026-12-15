package ui

import (
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Blinks44/hearth/internal/catalog"
	"github.com/Blinks44/hearth/internal/cleanup"
	"github.com/Blinks44/hearth/internal/ops"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/locales"
)

func (a *App) docker(p page) {
	tabSig := boundSignal(func() int {
		a.readDocker()
		a.readSnap()
		return a.dockerTab
	}, func(v int) {
		a.dockerTab = v
		a.NotifyDocker()
	})
	filterSig := boundSignal(func() string {
		a.readDocker()
		return a.dockerFilter
	}, func(v string) {
		a.dockerFilter = v
		a.NotifyDocker()
	})
	type dockerTabState struct {
		ready, noCLI, hasWSL, onWSL bool
	}
	ui.Watch(func() dockerTabState {
		a.readSnap()
		a.readDocker()
		st, checked := a.Snapshot.Tool("docker")
		if !checked || st.Err != "" || st.Docker == nil {
			return dockerTabState{}
		}
		return dockerTabState{
			ready:  true,
			noCLI:  inventory.TerminalCopy(st.Installations) < 0,
			hasWSL: st.Docker.WSL != nil,
			onWSL:  a.dockerTab == dockerTabWSL,
		}
	}, func(st, _ dockerTabState) {
		if !st.ready {
			return
		}
		if !a.dockerTabsReady {
			a.dockerTabsReady = true
			if st.noCLI {
				a.dockerTab = 1
				tabSig.Set(1)
			}
		}
		if !st.hasWSL && a.dockerTab == dockerTabWSL {
			a.dockerTab = 0
			tabSig.Set(0)
		}
	})
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		a.headerWith(p.title(), p.subtitle(), headerExtras{
			after: func() {
				ui.Dynamic(func() {
					a.readSnap()
					a.readDocker()
					a.readOps()
					st, _ := a.Snapshot.Tool("docker")
					if a.dockerWSLHeaderCTA(st) {
						return
					}
					if st.Docker != nil && inventory.TerminalCopy(st.Installations) < 0 && a.canInstallColima() {
						ui.PrimaryButton(locales.ColimaInstall()).Key("colima-install").Style(s.Height(controlHeight)).OnClick(func() { a.installColima(false) })
					} else if plan, ok := a.nativeDockerInstallPlan(st); ok {
						ui.PrimaryButton(locales.DockerEngineInstall()).Key("docker-install").Style(s.Height(controlHeight)).OnClick(func() { a.Propose(plan) })
					} else if profile, ok := dockerSelectedColima(st.Docker); ok && profile.Status == "stopped" {
						ui.PrimaryButton(locales.TrayColimaStart()).Key("colima-start").Style(s.Height(controlHeight)).Disabled(a.BuildPlan == nil).
							OnClick(func() { a.changeColima(*st.Docker.Colima, profile, ops.ColimaStart, ops.ColimaLimits{}) })
					} else if plan, ok := a.engineStartPlan(); ok {
						ui.PrimaryButton(plan.Title + "…").Key("engine-start").Style(s.Height(controlHeight)).OnClick(func() { a.Propose(plan) })
					} else if a.dockerAnswers() && a.dockerOpenable(st.Docker.Selected) {
						name := st.Docker.Selected
						ui.PrimaryButton(locales.DockerOpenContext(name)).Key("engine-open").Style(s.Height(controlHeight)).OnClick(func() { a.router.Push(dockerEnginePath(name)) })
					}
				})
			},
			help: func() {
				helpSection(locales.DockerHow(), "", true, func() {
					helpRow(locales.DockerHowScan(), locales.DockerHowScanCaption(), true)
					helpRow(locales.DockerHowView(), locales.DockerHowViewCaption(), false)
					helpRow(locales.DockerHowPlan(), locales.DockerHowPlanCaption(), false)
				})
			},
		})
		ui.Dynamic(func() {
			a.readSnap()
			st, checked := a.Snapshot.Tool("docker")
			if !checked || st.Err != "" || st.Docker == nil {
				a.toolEmpty("docker", "Docker")
				return
			}
			d := st.Docker
			active := inventory.TerminalCopy(st.Installations)
			if a.RefreshDocker != nil && active >= 0 {
				for _, ctx := range d.Contexts {
					if ctx.Name == d.Selected && ctx.Local && !ctx.Denied && ctx.Status == "unavailable" {
						now := time.Now()
						if a.dockerLastCheck.IsZero() || now.Sub(a.dockerLastCheck) >= 5*time.Second {
							a.dockerLastCheck = now
							a.RefreshDocker()
						}
						break
					}
				}
			}
			a.canvasScroll("docker-scroll", func() {
				ui.Column().Style(s.Gap(18), s.Padding(22, 28, 24, 28)).Children(func() {
					for _, context := range d.Contexts {
						if context.Name == d.Selected && context.Status == "unavailable" {
							if context.Denied {
								explain := locales.DockerDeniedExplain()
								if context.Joined {
									explain = locales.DockerSignInExplain()
								}
								warningRow(explain)
							} else {
								warningRow(locales.DockerUnavailableExplain())
							}
						}
					}
					if active < 0 {
						toolNote(locales.DockerNoCli())
					}
					if d.Err != "" {
						warningRow(locales.DockerConfigError())
					}
					ui.Row().Style(s.Gap(12), s.Align(s.Center), s.Wrap(narrow)).Children(func() {
						tabs := []segment{
							{locales.DockerContexts(), strconv.Itoa(len(d.Contexts))},
							{locales.DockerEngines(), strconv.Itoa(len(d.Engines))},
							{locales.ProjectsTitle(), strconv.Itoa(len(a.dockerProjects()))},
							{locales.DockerPluginsTab(), strconv.Itoa(len(d.Plugins))},
							{"PATH", ""},
						}
						if d.WSL != nil {
							wslBadge := ""
							if len(d.WSL.Distros) > 0 {
								wslBadge = strconv.Itoa(len(d.WSL.Distros))
							}
							tabs = append(tabs, segment{locales.WslTab(), wslBadge})
						}
						segments("docker-tabs", tabSig, tabs)
						ui.Box().Style(s.Grow(1))
						ui.Show(func() bool {
							return tabSig.Get() != dockerTabWSL || (d.WSL != nil && d.WSL.Status == inventory.WSLReady)
						}, func() {
							ui.SearchField(filterSig).Placeholder(locales.DockerFilter()).Key("docker-filter").Ref(&a.filterField).Style(s.Height(controlHeight), s.Width(200), s.MinWidth(140), s.Shrink(1))
						})
					})
					ui.Dynamic(func() {
						a.readDocker()
						a.readOps()
						a.readGeneral()
						tab := tabSig.Get()
						filter := filterSig.Get()
						columns(12, func() {
							switch tab {
							case 0:
								a.dockerContexts(d)
								a.dockerQuickViewsCard(d)
								a.dockerDiskSummaryCard()
								toolNote(locales.DockerContextNote())
								if d.Override != "" {
									toolNote(locales.DockerOverrideNote(d.Override))
								}
							case 1:
								a.dockerEngines(st)
							case 2:
								a.dockerProjectList()
							case 3:
								plugins := filterDockerPlugins(d.Plugins, filter)
								emptyMsg := locales.DockerNoPlugins()
								if strings.TrimSpace(filter) != "" && len(d.Plugins) > 0 {
									emptyMsg = locales.DockerNoMatches()
								}
								globalsCard(locales.DockerPlugins(), emptyMsg, plugins, tilde(d.PluginDir, a.Home))
							case 4:
								insts, filteredActive := filterDockerInstalls(st.Installations, active, filter)
								if len(insts) == 0 && strings.TrimSpace(filter) != "" && len(st.Installations) > 0 {
									listCard("PATH", "", func() {
										cardNote(locales.DockerNoMatches())
									})
								} else {
									pathCard("docker", insts, filteredActive, a.Home)
								}
							case dockerTabWSL:
								a.dockerWSLTab(st)
							}
						}, func() {
							if tab == dockerTabWSL && d.WSL != nil {
								a.dockerWSLSidebar(st)
								return
							}
							a.dockerHealthCard(st, d.Selected, d.Health, false)
							a.dockerManagement(st)
							if d.WSL != nil {
								a.dockerWSLSubsystemCard(st, true)
							}
							a.dockerRegistries(st, active)
						})
					})
				})
			})
		})
	})
}

func dockerStatus(status string) (string, s.Color) {
	switch status {
	case "available":
		return locales.DockerAvailable(), s.Palette.Success
	case "unavailable":
		return locales.DockerUnavailable(), s.Palette.Warning
	default:
		return locales.DockerUnchecked(), pal.TextFaint
	}
}

// endpointText shows a context's endpoint: a local socket as its path,
// with ~ for home, the rest as Docker writes it.
func endpointText(endpoint, home string) string {
	if p, ok := strings.CutPrefix(endpoint, "unix://"); ok {
		return tilde(p, home)
	}
	return endpoint
}

// dockerContexts lists the contexts, local ones first, as the Kubernetes
// page lists its own: what each points to, the status of the one checked,
// and Open for an engine on this computer.
func (a *App) dockerContexts(d *inventory.DockerState) {
	shown := 0
	ui.Column().Style(s.Gap(12)).Children(func() {
		for _, local := range []bool{true, false} {
			var rows []inventory.DockerContext
			for _, k := range d.Contexts {
				if k.Local == local && strings.Contains(strings.ToLower(k.Name+" "+k.Engine+" "+k.Endpoint), strings.ToLower(a.dockerFilter)) {
					rows = append(rows, k)
				}
			}
			if len(rows) == 0 {
				continue
			}
			title := locales.DockerRemote()
			key := "docker-remote"
			if local {
				title = locales.DockerLocal()
				key = "docker-local"
			}
			grpRows := rows
			titledGroupIsland(key, nil, title, func() {
				ui.Text(strconv.Itoa(len(grpRows))).Style(s.Font(FontMono), s.FontSize(11), s.TextColor(pal.TextFaint), s.SingleLine(true))
			}, func() {
				for _, k := range grpRows {
					a.dockerContextRow(d, k)
				}
			})
			shown += len(rows)
		}
		if shown == 0 {
			groupIsland("docker-no-matches", func() {
				cardNote(locales.DockerNoMatches())
			})
		}
	})
}

// dockerContextRow is a context: its engine and address, whether the CLI
// uses it, what the scan found of its engine, and its actions; the row's
// right-click and its ⋯ open the same menu.
func (a *App) dockerContextRow(d *inventory.DockerState, k inventory.DockerContext) {
	c := ui.Current()
	selected := k.Name == d.Selected
	plan, canUse := a.contextPlan(k.Name)
	removePlan, canRemove := a.contextRemovePlan(k.Name)
	menu := func(m *ui.Menu) {
		if canUse {
			m.Item(locales.DockerUseContext()).Icon(menuIcon("check")).OnClick(func() {
				a.Propose(plan)
			})
		}
		if k.Local {
			m.Item(locales.CopyPath()).Icon(menuIcon("copy")).OnClick(func() {
				c.WriteClipboard(k.Endpoint)
				c.Toast(locales.PathCopied())
			})
		}
		if canRemove {
			if canUse || k.Local {
				m.Separator()
			}
			dangerItem(m.Item(locales.DockerContextRemove()).Icon(menuIcon("trash-2"))).OnClick(func() {
				a.Propose(removePlan)
			})
		}
	}
	openable := a.dockerOpenable(k.Name)
	hasMenu := canUse || k.Local || canRemove
	var bgAttr s.Attr
	switch {
	case selected && openable:
		bgAttr = s.Of(s.Background(pal.AccentSoft.Alpha(0.4)), s.Hover(s.Background(pal.AccentSoft.Alpha(0.62))))
	case selected:
		bgAttr = s.Background(pal.AccentSoft.Alpha(0.4))
	case openable:
		bgAttr = s.Hover(s.Background(pal.RowHover))
	default:
		bgAttr = s.Of()
	}
	childClicked := false
	var row ui.Element
	if openable {
		row = ui.ButtonBase().Key("docker-ctx:"+k.Name).Group().Style(
			s.Direction(s.Horizontal), s.Gap(10), s.Padding(6, 16), s.MinHeight(44), s.Align(s.Center),
			s.BorderColor(pal.Line), s.BorderWidth(0, 0, 1, 0),
			bgAttr, colorFade,
		).Label(k.Name).OnClick(func() {
			if childClicked {
				childClicked = false
				return
			}
			a.router.Push(dockerEnginePath(k.Name))
		})
	} else {
		row = ui.Row().Key("docker-ctx:"+k.Name).Style(
			s.Gap(10), s.Padding(6, 16), s.MinHeight(44), s.Align(s.Center),
			s.BorderColor(pal.Line), s.BorderWidth(0, 0, 1, 0),
			bgAttr,
		)
	}
	contextMenu(row, menu)
	row.Children(func() {
		entityTile(dockerContextIcon(d, k), 28)
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			clipped(k.Name).Style(s.Font(FontMono), s.FontSize(13))
			caption := dockerContextCaption(k, a.Home)
			if label := dockerManagementLabel(dockerContextEngine(d, k)); k.Local && label != "" {
				caption += " · " + label
			}
			clippedTip(caption, "", 10.5, 0).Style(s.TextColor(pal.TextFaint))
			if !k.Local && k.Endpoint != "" {
				clipped(locales.DockerRemoteNote()).Style(s.FontSize(10.5), s.TextColor(pal.TextFaint))
			}
		})
		if selected {
			aiTag(locales.DockerInCli(), pal.InfoSoft, pal.InfoText)
		}
		// Only the selected context is probed: saying the others were not
		// checked tells nothing.
		if selected || k.Status != "" {
			status, dot := dockerStatus(k.Status)
			bg, ink := pal.Muted, pal.TextFaint
			switch k.Status {
			case "available":
				bg, ink = pal.SuccessSoft, pal.SuccessText
			case "unavailable":
				bg, ink = pal.WarningSoft, pal.WarningText
			}
			chip(dot, bg, ink, status)
		}
		if openable {
			ui.Icon(Icon("chevron-right")).Style(
				s.Width(14), s.Height(14), s.NoShrink(true),
				s.TextColor(pal.TextFaint),
				s.GroupHover(s.TextColor(Accent)),
			)
		}
		if openable && hasMenu {
			rowActionDivider()
		}
		if hasMenu {
			moreBtn := iconButton("ellipsis", locales.MoreActions()).OnClick(func() {
				childClicked = true
			})
			rowMenu(moreBtn, menu)
		} else {
			disabledIconButton("ellipsis", locales.MoreActions())
		}
	})
}

func dockerContextIcon(d *inventory.DockerState, k inventory.DockerContext) string {
	if !k.Local {
		return "lucide/globe"
	}
	if engine := dockerContextEngine(d, k); engine != "" {
		return dockerEngineIcon(engine)
	}
	return "brand/docker"
}

func dockerEngineIcon(name string) string {
	switch name {
	case "Docker Desktop", "Docker Engine":
		return "brand/docker"
	case "Colima":
		return "brand/colima"
	case "OrbStack":
		return "lucide/layers"
	case "Podman", "Podman Desktop":
		return "brand/podman"
	case "Rancher Desktop":
		return "brand/rancher"
	case "Kiri":
		return "brand/kiri"
	default:
		return "lucide/container"
	}
}

func (a *App) dockerEngines(st inventory.ToolState) {
	c := ui.Current()
	query := strings.ToLower(strings.TrimSpace(a.dockerFilter))
	engines := st.Docker.Engines
	cli := inventory.TerminalCopy(st.Installations) >= 0
	heroShown := query == "" && a.dockerHearthHeroCard(st)
	title := locales.DockerEngineOptions()
	if heroShown {
		title = locales.DockerHearthOtherEngines()
	}
	listCard(title, dockerPlatform(), func() {
		shown := 0
		for _, engine := range engines {
			if heroShown && engine.Name == recommendedDockerEngine {
				continue
			}
			if query != "" && !strings.Contains(strings.ToLower(engine.Name+" "+engine.Path+" "+dockerManagementLabel(engine.Name)), query) {
				continue
			}
			shown++
			caption := locales.DockerOpenSource()
			switch engine.Name {
			case "OrbStack":
				caption = locales.DockerOrbTerms()
			case "Docker Desktop":
				caption = locales.DockerDesktopTerms()
			case "Docker Engine":
				caption = locales.DockerEngineTerms()
			}
			if label := dockerManagementLabel(engine.Name); label != "" {
				caption += " · " + label
			}
			listRowWithTile(dockerEngineIcon(engine.Name), engine.Name, false, caption, func() {
				if engine.Name == recommendedDockerEngine {
					chip(s.Palette.Success, pal.SuccessSoft, pal.SuccessText, locales.ColimaRecommended())
				}
				if engine.Name == "Colima" && engine.Path == "" && a.canInstallColima() {
					label := locales.ColimaInstall()
					migrate := cli
					if migrate {
						label = locales.ColimaMigrate()
					}
					ui.Button(label).Key("install-colima").Style(s.Height(rowControlHeight), s.NoShrink(true)).OnClick(func() { a.installColima(migrate) })
					return
				}
				if engine.Name == "Docker Engine" && engine.Path == "" && recommendedDockerEngine == "Docker Engine" {
					if plan, ok := a.dockerEngineInstallOrSwitchPlan(st, cli); ok {
						ui.Button(locales.DockerEngineInstall()).Key("install-docker-engine").Style(s.Height(rowControlHeight), s.NoShrink(true)).OnClick(func() { a.Propose(plan) })
						return
					}
				}
				if engine.Path != "" {
					chip(s.Palette.Success, pal.SuccessSoft, pal.SuccessText, locales.DockerInstalled())
					return
				}
				ui.Text(locales.DockerNotInstalled()).Style(s.FontSize(10.5), s.TextColor(pal.TextFaint), s.SingleLine(true))
				if plan, ok := a.engineInstallPlan(engine.Name, cli); ok && engine.Name != "Colima" {
					iconButton("download", plan.Title).OnClick(func() { a.Propose(plan) })
				} else if m, ok := catalog.EngineMethod(engine.Name, "installer"); ok {
					// No system manager has it: its maker's page, not an install.
					site := strings.TrimSuffix(strings.TrimPrefix(m.Package, "https://"), "/")
					site, _, _ = strings.Cut(site, "/")
					iconButton("external-link", locales.DockerEngineSite(site)).OnClick(func() { c.OpenURL(m.Package) })
				}
			})
		}
		if shown == 0 {
			cardNote(locales.DockerNoMatches())
		}
		ui.Row().Style(s.Gap(8), s.Padding(10, 14)).Children(func() {
			for _, engine := range engines {
				switch engine.Name {
				case "Docker Desktop":
					ui.Link("Docker Desktop · "+locales.DockerTerms(), "https://docs.docker.com/subscription-billing/desktop-license/").Style(s.FontSize(11))
				case "OrbStack":
					ui.Link("OrbStack · "+locales.DockerTerms(), "https://orbstack.dev/pricing").Style(s.FontSize(11))
				}
			}
		})
	})
}

func (a *App) dockerQuickViewsCard(d *inventory.DockerState) {
	if !a.dockerAnswers() || !a.dockerOpenable(d.Selected) {
		return
	}
	selected := d.Selected
	listCard(locales.DockerQuickViews(), selected, func() {
		ui.Row().Style(s.Gap(8), s.Padding(12, 14), s.Wrap(true)).Children(func() {
			for i, v := range dockerViews() {
				view := i
				tile := ui.ButtonBase().Key("quick-view-"+strconv.Itoa(view)).Style(
					s.Padding(8, 12), s.Radius(9), s.BorderWidth(1), s.BorderColor(pal.Line),
					s.Background(s.Palette.Background),
					s.Hover(s.Background(pal.Subtle), s.BorderColor(pal.ControlBorder)),
					s.Gap(7), s.Align(s.Center), colorFade,
				).Label(v.label).OnClick(func() {
					a.engine.view = view
					a.NotifyDocker()
					a.router.Push(dockerEnginePath(selected))
				})
				tile.Children(func() {
					ui.Icon(Icon(v.icon)).Style(s.Width(15), s.Height(15), s.NoShrink(true), s.TextColor(s.Palette.TextMuted))
					clipped(v.label).Style(s.FontSize(12.5), s.FontWeight(500), s.MinWidth(0))
				})
			}
		})
	})
}

func (a *App) dockerDiskSummaryCard() {
	if a.Sizes == nil || len(a.Sizes.Docker) == 0 {
		if a.DockerCounting && a.dockerAnswers() {
			listCard(locales.DockerOverviewDisk(), "", func() {
				cardNote(locales.DockerDiskCounting())
			})
		}
		return
	}
	var total, reclaimable int64
	for _, row := range a.Sizes.Docker {
		total += row.Bytes
		reclaimable += row.Reclaimable
	}
	if total <= 0 {
		return
	}
	listCardHeader(locales.DockerOverviewDisk(), func() {
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			if a.DockerCounting {
				chip(s.Palette.Warning, pal.WarningSoft, pal.WarningText, locales.DockerDiskRefreshing())
			}
			ui.Text(formatBytes(total)).Style(s.Font(FontMono), s.FontSize(11.5), s.TextColor(pal.TextFaint), s.SingleLine(true))
		})
	}, func() {
		for _, row := range a.Sizes.Docker {
			label := row.Type
			switch row.Type {
			case "Images":
				label = locales.DockerViewImages()
			case "Containers":
				label = locales.DockerViewContainers()
			case "Local Volumes":
				label = locales.DockerViewVolumes()
			case "Build Cache":
				label = locales.DockerImageBuildCache()
			}
			ui.Column().Key("disk-"+row.Type).Style(s.Gap(5), s.Padding(8, 14), s.BorderColor(pal.Line), s.BorderWidth(1, 0, 0, 0)).Children(func() {
				ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
					ui.Text(label).Style(s.Grow(1), s.MinWidth(0), s.FontSize(12), s.SingleLine(true))
					ui.Text(formatBytes(row.Bytes)).Style(s.Font(FontMono), s.FontSize(11.5), s.TextColor(pal.TextFaint), s.SingleLine(true))
					if row.Reclaimable > 0 {
						ui.Text("· "+locales.DockerOverviewReclaimable(formatBytes(row.Reclaimable))).Style(s.FontSize(11), s.TextColor(pal.TextFaint), s.SingleLine(true))
					}
				})
				requestBar(float64(row.Bytes)/float64(total), pal.InfoText)
			})
		}
		caption := locales.DockerOverviewReclaimable(formatBytes(reclaimable))
		if a.DockerCounting {
			caption += " · " + locales.DockerDiskCachedNote()
		}
		navListRow("docker-disk-cleanup", locales.ChangesOpenCleanup(), caption, locales.ChangesOpenCleanup(), func() {
			a.cleanupTab = slices.Index(cleanupGroups, cleanup.Docker) + 1
			a.cleanupFilter = ""
			a.router.Push(cleanupPage)
		})
	})
}

func (a *App) dockerProjects() []int {
	var out []int
	for i, p := range a.Projects {
		if _, ok := composeProject(p); ok {
			out = append(out, i)
			continue
		}
		for _, r := range p.Requirements {
			if r.Tool == "docker" {
				out = append(out, i)
				break
			}
		}
	}
	return out
}

func (a *App) dockerProjectList() {
	listCard(locales.ProjectsTitle(), "", func() {
		rows := a.dockerProjects()
		query := strings.ToLower(strings.TrimSpace(a.dockerFilter))
		shown := 0
		for _, i := range rows {
			p := a.Projects[i]
			dir := p.Dir
			if query != "" && !strings.Contains(strings.ToLower(dir+" "+tilde(dir, a.Home)), query) {
				continue
			}
			shown++
			composeFile, running, total := a.projectDockerContainersSummary(p)
			projectRow(projectRowSpec{
				key:         "docker-proj:" + dir,
				iconKey:     a.projectIconKey(p),
				name:        filepath.Base(dir),
				subtitle:    tilde(dir, a.Home),
				actionLabel: locales.Details(),
				showChevron: true,
				onClick: func() {
					a.router.Push(projectPath(dir))
				},
				end: func() {
					if composeFile != "" {
						aiTag(composeFile, pal.Subtle, pal.MonoText)
					}
					if total > 0 {
						ratio := strconv.Itoa(running) + "/" + strconv.Itoa(total)
						dot, bg, ink := pal.TextFaint, pal.Muted, s.Palette.TextMuted
						if running > 0 {
							dot, bg, ink = s.Palette.Success, pal.SuccessSoft, pal.SuccessText
						}
						chip(dot, bg, ink, ratio)
					}
				},
			})
		}
		switch {
		case len(rows) == 0:
			cardNote(locales.DockerNoProjects())
		case shown == 0:
			cardNote(locales.DockerNoMatches())
		}
	})
}

func filterDockerPlugins(plugins []inventory.Package, filter string) []inventory.Package {
	query := strings.ToLower(strings.TrimSpace(filter))
	if query == "" {
		return plugins
	}
	var out []inventory.Package
	for _, p := range plugins {
		if strings.Contains(strings.ToLower(p.Name+" "+p.Version+" "+strings.Join(p.Commands, " ")), query) {
			out = append(out, p)
		}
	}
	return out
}

func filterDockerInstalls(insts []inventory.Installation, active int, filter string) ([]inventory.Installation, int) {
	query := strings.ToLower(strings.TrimSpace(filter))
	if query == "" {
		return insts, active
	}
	var out []inventory.Installation
	filteredActive := -1
	for i, in := range insts {
		if !strings.Contains(strings.ToLower(in.Path+" "+in.Version+" "+sourceName(in.Source)), query) {
			continue
		}
		if i == active {
			filteredActive = len(out)
		}
		out = append(out, in)
	}
	return out, filteredActive
}

// engineStartPlan is the plan that starts the engine of the selected
// context when it did not answer: its own, or the only one installed.
// ok is false when the engine answered, refused this user, or is not
// known.
func (a *App) engineStartPlan() (ops.Plan, bool) {
	st, ok := a.Snapshot.Tool("docker")
	if !ok || st.Docker == nil {
		return ops.Plan{}, false
	}
	d := st.Docker
	i := slices.IndexFunc(d.Contexts, func(c inventory.DockerContext) bool { return c.Name == d.Selected })
	if i < 0 || d.Contexts[i].Status != "unavailable" || d.Contexts[i].Denied || !d.Contexts[i].Local {
		return ops.Plan{}, false
	}
	name := d.Contexts[i].Engine
	var installed []inventory.DockerEngine
	for _, e := range d.Engines {
		if e.Path != "" {
			installed = append(installed, e)
		}
	}
	// Linux's default socket is Docker Engine's.
	if name == "" && slices.ContainsFunc(installed, func(e inventory.DockerEngine) bool { return e.Name == "Docker Engine" }) {
		name = "Docker Engine"
	}
	if name == "" && len(installed) == 1 {
		name = installed[0].Name
	}
	for _, e := range installed {
		if e.Name == name && e.Name != "Colima" {
			return ops.EngineStartPlan(ops.Engine{Name: e.Name, Path: e.Path}, d.Selected, a.detect("docker"))
		}
	}
	return ops.Plan{}, false
}

// contextPlan is the plan that makes name the Docker context, through
// the terminal's CLI; ok is false for the context already selected, or
// one an environment variable would override.
func (a *App) contextPlan(name string) (ops.Plan, bool) {
	st, ok := a.Snapshot.Tool("docker")
	if !ok || st.Docker == nil || st.Docker.Override != "" || name == st.Docker.Selected {
		return ops.Plan{}, false
	}
	active := inventory.TerminalCopy(st.Installations)
	if active < 0 || st.Installations[active].Source.Shim {
		return ops.Plan{}, false
	}
	return ops.ContextPlan(st.Installations[active].Path, st.Docker.Selected, name, a.detect("docker"))
}

// contextRemovePlan is the plan that removes an inactive non-default Docker
// CLI context through the terminal's CLI.
func (a *App) contextRemovePlan(name string) (ops.Plan, bool) {
	st, ok := a.Snapshot.Tool("docker")
	if !ok || st.Docker == nil || name == "default" || name == st.Docker.Selected {
		return ops.Plan{}, false
	}
	active := inventory.TerminalCopy(st.Installations)
	if active < 0 || st.Installations[active].Source.Shim {
		return ops.Plan{}, false
	}
	return ops.ContextRemovePlan(st.Installations[active].Path, name, a.detect("docker"))
}

// credentialHelperInstallPlan returns a package manager installation plan for
// a missing Docker credential helper when a supported package manager is found.
func (a *App) credentialHelperInstallPlan(helper string) (ops.Plan, bool) {
	st, ok := a.Snapshot.Tool("packages")
	if !ok {
		return ops.Plan{}, false
	}
	for _, m := range st.PackageManagers {
		if p, ok := ops.DockerCredentialHelperInstallPlan(helper, m, a.reread(m)); ok {
			return p, true
		}
	}
	return ops.Plan{}, false
}

// engineInstallPlan is the plan that installs engine through the first
// of the system's package managers that has it; cli reports a Docker CLI
// on the terminal's PATH.
func (a *App) engineInstallPlan(engine string, cli bool) (ops.Plan, bool) {
	st, ok := a.Snapshot.Tool("packages")
	if !ok {
		return ops.Plan{}, false
	}
	for _, m := range st.PackageManagers {
		if p, ok := ops.EngineInstallPlan(engine, m, cli, a.reread(m)); ok {
			return p, true
		}
	}
	return ops.Plan{}, false
}

func (a *App) engineSwitchPlan(engine string, cli bool) (ops.Plan, bool) {
	st, ok := a.Snapshot.Tool("packages")
	if !ok {
		return ops.Plan{}, false
	}
	for _, m := range st.PackageManagers {
		if p, ok := ops.EngineSwitchPlan(engine, m, cli, a.reread(m)); ok {
			return p, true
		}
	}
	return ops.Plan{}, false
}

func (a *App) dockerEngineUninstalled(st inventory.ToolState) bool {
	return recommendedDockerEngine == "Docker Engine" && st.Docker != nil &&
		slices.ContainsFunc(st.Docker.Engines, func(e inventory.DockerEngine) bool {
			return e.Name == recommendedDockerEngine && e.Path == ""
		})
}

func (a *App) nativeDockerInstallPlan(st inventory.ToolState) (ops.Plan, bool) {
	if a.dockerEngineUninstalled(st) && inventory.TerminalCopy(st.Installations) < 0 {
		return a.engineInstallPlan(recommendedDockerEngine, false)
	}
	return ops.Plan{}, false
}

func (a *App) dockerEngineSwitchPlan(st inventory.ToolState) (ops.Plan, bool) {
	if a.dockerEngineUninstalled(st) {
		return a.engineSwitchPlan(recommendedDockerEngine, inventory.TerminalCopy(st.Installations) >= 0)
	}
	return ops.Plan{}, false
}

func (a *App) dockerEngineInstallOrSwitchPlan(st inventory.ToolState, hasCLI bool) (ops.Plan, bool) {
	if !a.dockerEngineUninstalled(st) {
		return ops.Plan{}, false
	}
	if hasCLI {
		return a.engineSwitchPlan(recommendedDockerEngine, true)
	}
	return a.engineInstallPlan(recommendedDockerEngine, false)
}
