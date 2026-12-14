package ui

import (
	"cmp"
	"fmt"
	"net/url"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"golang.org/x/mod/semver"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/issues"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/projects"
	"github.com/Blinks44/hearth/internal/store"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/internal/versions"
	"github.com/Blinks44/hearth/locales"
)

// adding is a folder chosen to add, as projects.Find read it, and which of
// the projects nested in it are to be added too.
type adding struct {
	root   projects.Project
	nested []projects.Project
	on     []bool
	// folders are the usual code folders the projects were found in, when
	// Hearth offers them by itself; nil for a folder the user chose.
	folders []string
	changed []time.Time // when each nested project last changed, with folders
}

// container reports a folder that only holds projects, as ~/code: no
// project files of its own, so it is not added, only what it holds.
func (add *adding) container() bool {
	return len(add.root.Files) == 0 && len(add.root.AI) == 0 && len(add.nested) > 0
}

// Offer shows the dialog adding the folder root.Dir, which projects.Find
// read, with the projects nested in it; the ones with versions of their
// own are chosen at first, all of them in a container.
func (a *App) Offer(root projects.Project, nested []projects.Project) {
	add := &adding{root: root, nested: nested, on: make([]bool, len(nested))}
	for i, p := range nested {
		add.on[i] = add.container() || len(p.Versions()) > 0
	}
	a.adding, a.addOpen = add, true
}

// OfferFound shows the dialog adding the projects found in the usual code
// folders; the ones changed lately are chosen. Projects already added are
// skipped, and an empty result shows a toast explaining why.
func (a *App) OfferFound(folders []string, found []projects.Suggestion, now time.Time) {
	if len(folders) == 0 {
		a.notice = locales.FoundNoFolders()
		return
	}
	dirs := make([]string, len(folders))
	for i, d := range folders {
		dirs[i] = tilde(d, a.Home)
	}
	where := strings.Join(dirs, ", ")
	if len(found) == 0 {
		a.notice = locales.FoundNothingNew(where)
		return
	}
	add := &adding{folders: folders}
	for _, s := range found {
		if slices.ContainsFunc(a.Projects, func(p projects.Project) bool { return p.Dir == s.Project.Dir }) {
			continue
		}
		add.nested = append(add.nested, s.Project)
		add.changed = append(add.changed, s.Changed)
		add.on = append(add.on, now.Sub(s.Changed) < projects.StaleAfter)
	}
	if len(add.nested) == 0 {
		a.notice = locales.FoundAllAdded(where)
		return
	}
	a.adding, a.addOpen = add, true
}

// projectPath is the router's location of the project in dir: the
// folder goes in the query, as a path has slashes of its own.
func projectPath(dir string) string { return projectPage + "?dir=" + url.QueryEscape(dir) }

// projectPage is the path of a project's page, under the projects.
const projectPage = "/projects/project"

// projectList is the projects page: the projects added, by state, with a
// filter.
func (a *App) projectList(c *ui.Context, p page) {
	ui.Column(c).Fill().Children(func() {
		a.headerWith(c, p.title(), p.subtitle(), headerExtras{
			after: func() {
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					a.findProjectsButton(c)
					a.projectsAddButton(c)
				})
			},
			help: func() {
				helpSection(c, p.title(), "", true, func() {
					helpRow(c, locales.ColumnProjectTools(), locales.ProjectsNote(), true)
				})
			},
		})
		if len(a.Projects) == 0 {
			a.projectsEmpty(c)
		} else {
			ui.Column(c).Grow(1).MinHeight(0).Gap(14).Padding(20, 28, 24, 28).Children(func() {
				a.projectRows(c)
			})
		}
	})
}

// projectsAddButton groups the project-creation and folder-adding actions into
// a single primary menu button so the Projects header stays uncluttered. When
// only ChooseFolder is wired (e.g. minimal harnesses), it falls back to addButton.
func (a *App) projectsAddButton(c *ui.Context) {
	if a.BuildPlan == nil {
		a.addButton(c)
		return
	}
	trigger := ui.PrimaryButton(c.Key("projects-add-menu"), "").Label(locales.ProjectsAddMenu()).Height(controlHeight).Children(func() {
		ui.Icon(c, Icon("plus")).Size(14, 14)
		ui.Text(c, locales.ProjectsAddMenu()).SingleLine()
		ui.Icon(c, Icon("chevron-down")).Size(13, 13)
	})
	rowMenu(c, trigger, func(m *ui.Menu) {
		if a.ChooseFolder != nil {
			if m.Item(locales.AddFolder()).Icon(menuIcon("folder-open")).Chosen() {
				a.ChooseFolder()
			}
		}
		if m.Item(locales.ProjectCreateButton()).Icon(menuIcon("sparkles")).Chosen() {
			a.openCreateProjectDialog()
		}
		if m.Item(locales.GitCloneButton()).Icon(menuIcon("git-branch")).Chosen() {
			a.openCloneDialog()
		}
	})
}

// addButton asks for a folder to add, when the app can.
func (a *App) addButton(c *ui.Context) {
	if a.ChooseFolder == nil {
		return
	}
	ui.PrimaryButton(c, "").Label(locales.AddFolder()).Height(controlHeight).OnClick(a.ChooseFolder).Children(func() {
		ui.Icon(c, Icon("plus")).Size(14, 14)
		ui.Text(c, locales.AddFolder()).SingleLine()
	})
}

// findProjectsButton scans the usual code folders for projects, when the app can.
func (a *App) findProjectsButton(c *ui.Context) {
	if a.FindProjects == nil {
		return
	}
	ui.Button(c.Key("find-projects"), "").Label(locales.FindProjects()).Height(controlHeight).OnClick(a.FindProjects).Children(func() {
		ui.Icon(c, Icon("search")).Size(14, 14).TextColor(c.Theme().TextMuted)
		ui.Text(c, locales.FindProjects()).SingleLine()
	})
}

// projectsEmpty is the page before any project is added.
func (a *App) projectsEmpty(c *ui.Context) {
	pal := Colors(c.Theme())
	ui.Column(c).Grow(1).Center().Gap(10).Padding(0, 28).Children(func() {
		ui.Icon(c, Icon("folder-git-2")).Size(28, 28).TextColor(pal.TextFaint)
		ui.Text(c, locales.NoProjectsYet()).TextColor(c.Theme().TextMuted).TextAlign(ui.Center)
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			a.addButton(c)
			a.createProjectButton(c)
			a.cloneProjectButton(c)
			a.findProjectsButton(c)
		})
	})
}

// projectHasEnvIssues reports whether a project has a missing .env file
// alongside .env.example or missing required keys.
func projectHasEnvIssues(p projects.Project) bool {
	return p.Env != nil && ((!p.Env.HasEnv && p.Env.ExampleFile != "") || len(p.Env.MissingKeys) > 0)
}

// projectEnvIssueCount returns the number of environment checks needing attention
// (unmet tools, config read errors, and missing .env file/keys).
func projectEnvIssueCount(p projects.Project, statuses []projects.Status) int {
	n := len(p.Errs)
	for _, st := range statuses {
		if statusProblem(st) != "" {
			n++
		}
	}
	if p.Env != nil {
		if !p.Env.HasEnv && p.Env.ExampleFile != "" {
			n++
		} else if len(p.Env.MissingKeys) > 0 {
			n++
		}
	}
	return n
}

// projectRows are the tabs, the filter and the table of projects.
func (a *App) projectRows(c *ui.Context) {
	t := c.Theme()
	pal := Colors(t)
	lines := a.nodeLines()
	type row struct {
		p          projects.Project
		statuses   []projects.Status
		problem    string
		running    bool
		runLabel   string
		attention  bool
		issueCount int
	}
	var rows []row
	runningCount := 0
	attentionCount := 0
	for _, p := range a.Projects {
		st := projects.Resolve(p, a.Snapshot, lines)
		problem := projectProblem(st)
		issueCount := projectEnvIssueCount(p, st)
		needsAttention := problem != "" || len(p.Errs) > 0 || projectHasEnvIssues(p)
		running, runLabel := a.projectLiveBadge(p)
		if running {
			runningCount++
		}
		if needsAttention {
			attentionCount++
		}
		if a.projectsTab == 1 && !running {
			continue
		}
		if a.projectsTab == 2 && !needsAttention {
			continue
		}
		if q := strings.ToLower(strings.TrimSpace(a.projectFilter)); q != "" && !projectMatches(p, st, q) {
			continue
		}
		rows = append(rows, row{
			p: p, statuses: st, problem: problem,
			running: running, runLabel: runLabel,
			attention: needsAttention, issueCount: issueCount,
		})
	}
	isNarrow := narrow(c)
	searchW := float32(290)
	if isNarrow {
		searchW = 240
	}
	ui.Row(c).Gap(12).AlignItems(ui.Center).Shrink(0).Children(func() {
		segments(c, "project-tabs", &a.projectsTab, []segment{
			{locales.TabAll(), strconv.Itoa(len(a.Projects))},
			{locales.ProjectsFilterRunning(), strconv.Itoa(runningCount)},
			{locales.ProjectsFilterAttention(), strconv.Itoa(attentionCount)},
		})
		ui.Box(c).Grow(1)
		ui.SearchField(c.Key("project-filter"), &a.projectFilter).Bind(&a.filterField).
			Placeholder(locales.ProjectsSearchPlaceholder()).Height(controlHeight).Width(searchW)
	})

	projW, gitW, stateW, actionsW := float32(196), float32(126), float32(192), float32(124)
	if isNarrow {
		projW, gitW, stateW, actionsW = 156, 108, 140, 98
	}
	canComposePlan := a.canPlanDocker() && a.dockerAnswers()

	header := func() {
		ui.Row(c).Gap(12).Padding(9, 16).Background(t.Background).BorderWidth(0, 0, 1, 0).BorderColor(pal.Line).Children(func() {
			head := func(title string) ui.Element {
				return ui.Text(c, title).FontSize(11.5).FontWeight(600).TextColor(pal.TextFaint).SingleLine()
			}
			head(locales.ColumnProject()).Width(projW).Shrink(0)
			head(locales.ProjectsColumnGit()).Width(gitW).Shrink(0)
			head(locales.ColumnProjectTools()).Grow(1).MinWidth(0)
			head(locales.ColumnState()).Width(stateW).Shrink(0)
			ui.Box(c).Width(actionsW).Shrink(0)
		})
	}
	scrollIsland(c, "projects-table-scroll", header, func() {
		if len(rows) == 0 {
			cardNote(c, locales.NoProjectsMatch())
		}
		for _, r := range rows {
			dir := r.p.Dir
			stacks := composeProjects(r.p)
			menu := func(m *ui.Menu) { a.projectItems(m, dir, true) }
			e := ui.ButtonBase(c.Key("project:"+dir)).Gap(12).Padding(10, 16).AlignItems(ui.Center).
				BorderWidth(0, 0, 1, 0).BorderColor(pal.Line).Label(filepath.Base(dir)).
				Transition(colorFade)
			contextMenu(c, e, menu)
			if e.Hovered() {
				e.Background(pal.RowHover)
			}
			childClicked := false
			e.Children(func() {
				// Project name + path
				ui.Row(c).Width(projW).Shrink(0).Gap(10).AlignItems(ui.Center).Children(func() {
					folderTile(c, 28)
					ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
						ui.Text(c, filepath.Base(r.p.Dir)).FontSize(13.5).FontWeight(500).SingleLine()
						clipped(c, tilde(r.p.Dir, a.Home)).Font(FontMono).FontSize(11).TextColor(pal.TextFaint)
					})
				})

				// Git branch + ahead/behind/dirty + activity time
				ui.Column(c).Width(gitW).Shrink(0).Gap(2).Children(func() {
					if g := r.p.Git; g != nil && g.Branch != "" {
						ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
							ui.Icon(c, Icon("git-branch")).Size(11, 11).Shrink(0).TextColor(pal.TextFaint)
							clipped(c, g.Branch).Font(FontMono).FontSize(11.5).FontWeight(500)
							if g.Behind > 0 {
								ui.Text(c, "↓"+strconv.Itoa(g.Behind)).Font(FontMono).FontSize(10.5).TextColor(Accent).Shrink(0).SingleLine()
							}
							if g.Ahead > 0 {
								ui.Text(c, "↑"+strconv.Itoa(g.Ahead)).Font(FontMono).FontSize(10.5).TextColor(pal.SuccessText).Shrink(0).SingleLine()
							}
						})
						var meta []string
						if g.Dirty {
							meta = append(meta, locales.ProjectGitDirty(g.Modified))
						}
						if !g.LastCommitAt.IsZero() {
							meta = append(meta, ago(c, g.LastCommitAt))
						} else if !r.p.Changed.IsZero() {
							meta = append(meta, ago(c, r.p.Changed))
						}
						if len(meta) > 0 {
							col := pal.TextFaint
							if g.Dirty {
								col = pal.WarningText
							}
							clipped(c, strings.Join(meta, " · ")).FontSize(11).TextColor(col)
						}
					} else {
						ui.Text(c, "—").FontSize(11.5).TextColor(pal.TextFaint).SingleLine()
						if !r.p.Changed.IsZero() {
							clipped(c, ago(c, r.p.Changed)).FontSize(11).TextColor(pal.TextFaint)
						}
					}
				})

				// Stack tags (compact cap at 4 + overflow)
				ui.Row(c).Grow(1).MinWidth(0).Gap(5).Wrap().AlignItems(ui.Center).Children(func() {
					shown := r.statuses
					if len(shown) > 4 {
						shown = shown[:4]
					}
					for _, st := range shown {
						toolTag(c, st)
					}
					if more := len(r.statuses) - len(shown); more > 0 {
						ui.Text(c, fmt.Sprintf("+%d", more)).Font(FontMono).FontSize(10.5).TextColor(pal.TextFaint).SingleLine()
					}
					if len(stacks) > 0 && len(r.statuses) == 0 {
						ui.Text(c, "Compose").Font(FontMono).FontSize(11).TextColor(pal.MonoText).SingleLine().
							Padding(2, 6).Radius(5).Background(pal.Subtle).BorderWidth(1).BorderColor(pal.Line)
					}
				})

				// Live status + attention indicator
				ws, hasWS := a.ProjectWorkspace(r.p.Dir)
				wsConfigured := hasWS && !ws.Empty()
				wsActive := wsConfigured && a.workspaceActive(r.p)
				ui.Row(c).Width(stateW).Shrink(0).Gap(6).AlignItems(ui.Center).Children(func() {
					if wsActive {
						done, total := a.workspaceProgress(r.p, ws)
						chip(c, t.Success, pal.SuccessSoft, pal.SuccessText, locales.WorkspaceBadgeActive(done, total))
						if r.attention {
							ui.Icon(c, Icon("triangle-alert")).Size(13, 13).Shrink(0).TextColor(t.Warning).
								Tooltip(locales.ProjectEnvStripIssues(r.issueCount))
						}
					} else if r.running {
						chip(c, t.Success, pal.SuccessSoft, pal.SuccessText, r.runLabel)
						if r.attention {
							ui.Icon(c, Icon("triangle-alert")).Size(13, 13).Shrink(0).TextColor(t.Warning).
								Tooltip(locales.ProjectEnvStripIssues(r.issueCount))
						}
					} else if r.problem != "" {
						projectChip(c, r.p, r.statuses, r.problem)
					} else if projectHasEnvIssues(r.p) {
						chip(c, t.Warning, pal.WarningSoft, pal.WarningText, ".env")
					} else {
						projectChip(c, r.p, r.statuses, r.problem)
					}
				})

				// Aligned quick actions: Start/Stop (Workspace or Compose), Editor, Terminal, More, Chevron
				ui.Row(c).Width(actionsW).Shrink(0).Gap(6).AlignItems(ui.Center).Justify(ui.End).Children(func() {
					ui.Row(c).Gap(2).AlignItems(ui.Center).Shrink(0).Children(func() {
						if wsConfigured {
							wsState := a.workspaceRunState(r.p.Dir)
							busy := wsState.Phase == ops.WorkspaceStarting || wsState.Phase == ops.WorkspaceStopping
							if wsActive {
								tip := locales.WorkspaceStopSteps(ws.StepCount())
								if wsState.Phase == ops.WorkspaceStarting {
									tip = locales.WorkspaceStarting()
								}
								iconButton(c.Key("ws-stop:"+dir), "square", tip).Disabled(busy).OnClick(func() {
									childClicked = true
									a.triggerWorkspaceToggle(r.p)
								})
							} else {
								tip := locales.WorkspaceStartSteps(ws.StepCount())
								if wsState.Phase == ops.WorkspaceStopping {
									tip = locales.WorkspaceStopping()
								}
								iconButton(c.Key("ws-start:"+dir), "play", tip).Disabled(busy).OnClick(func() {
									childClicked = true
									a.triggerWorkspaceToggle(r.p)
								})
							}
						} else if canComposePlan && len(stacks) > 0 {
							allCts := a.projectAllComposeContainers(r.p)
							proj := resolvedComposeProject(stacks[0], allCts)
							composeRunning := slices.ContainsFunc(allCts, func(ct inventory.DockerPortContainer) bool {
								return ct.Status == "" || ct.Status == "running"
							})
							if composeRunning {
								iconButton(c.Key("stop:"+dir), "square", ops.DockerStop.Label()+"…").OnClick(func() {
									childClicked = true
									a.planDockerCompose(proj, ops.DockerStop)
								})
							} else {
								iconButton(c.Key("start:"+dir), "play", ops.DockerUp.Label()+"…").OnClick(func() {
									childClicked = true
									a.planDockerCompose(proj, ops.DockerUp)
								})
							}
						}
						if a.canOpenFile() {
							iconButton(c.Key("editor:"+dir), "external-link", locales.OpenInEditor()).OnClick(func() {
								childClicked = true
								a.openFile(c, dir)
							})
						}
						if a.OpenTerminalInDir != nil && !isNarrow {
							iconButton(c.Key("term:"+dir), "terminal", locales.ProjectOpenTerminal()).OnClick(func() {
								childClicked = true
								a.OpenTerminalInDir(dir, func(err error) {
									if err != nil {
										a.planErr = err.Error()
									}
								})
							})
						}
						moreBtn := iconButton(c.Key("menu:"+dir), "ellipsis", locales.MoreActions())
						if moreBtn.Clicked() {
							childClicked = true
						}
						rowMenu(c, moreBtn, menu)
					})
					ui.Icon(c, Icon("chevron-right")).Size(14, 14).Shrink(0).TextColor(pal.TextFaint)
				})
			})
			if e.Clicked() && !childClicked {
				a.router.Push(projectPath(r.p.Dir))
			}
		}
	}, nil)
}

// toolTag is a tool a project needs, as "node 22", in a mono badge.
func toolTag(c *ui.Context, st projects.Status) {
	pal := Colors(c.Theme())
	text := st.Tool
	if w := statusWant(st); w != "" {
		text += " " + w
	}
	ui.Text(c, text).Font(FontMono).FontSize(11).TextColor(pal.MonoText).SingleLine().
		Padding(2, 6).Radius(5).Background(pal.Subtle).BorderWidth(1).BorderColor(pal.Line)
}

// projectChip is a project's state: its first problem, files it could
// not read, no versions when its files name none, not checked when the
// scan checks none of its tools, or else ready.
func projectChip(c *ui.Context, p projects.Project, statuses []projects.Status, problem string) {
	t := c.Theme()
	pal := Colors(t)
	switch {
	case problem != "":
		chip(c, t.Warning, pal.WarningSoft, pal.WarningText, problem)
	case len(p.Errs) > 0:
		chip(c, t.Warning, pal.WarningSoft, pal.WarningText, locales.ChipReadFailed())
	case len(statuses) == 0:
		chip(c, pal.TextFaint, pal.Muted, t.TextMuted, locales.ChipNoVersions())
	case !anyChecked(statuses):
		chip(c, pal.TextFaint, pal.Muted, t.TextMuted, locales.ChipNotChecked())
	default:
		chip(c, t.Success, pal.SuccessSoft, pal.SuccessText, locales.ChipReady())
	}
}

// project is the page of the project in dir: what it needs against what
// is installed, its Git status, services, AI settings, disk, and files.
func findProjectIndex(list []projects.Project, dir string) int {
	if i := slices.IndexFunc(list, func(p projects.Project) bool { return p.Dir == dir }); i >= 0 {
		return i
	}
	wantKey := store.PathKey(dir)
	if i := slices.IndexFunc(list, func(p projects.Project) bool { return store.PathKey(p.Dir) == wantKey }); i >= 0 {
		return i
	}
	wantCanon := store.ProjectPathKey(dir)
	return slices.IndexFunc(list, func(p projects.Project) bool { return store.ProjectPathKey(p.Dir) == wantCanon })
}

func (a *App) project(c *ui.Context, dir string) {
	i := findProjectIndex(a.Projects, dir)
	canonicalDir := dir
	if i >= 0 {
		canonicalDir = a.Projects[i].Dir
	}
	if a.projectTabDir != canonicalDir {
		a.projectTab = 0
		a.projectTabDir = canonicalDir
		a.scriptLogsKey = ""
	}
	var statuses []projects.Status
	needsPrepare := false
	if i >= 0 {
		statuses = projects.Resolve(a.Projects[i], a.Snapshot, a.nodeLines())
		needsPrepare = projectNeedsPrepare(a.Projects[i], statuses)
	}
	name := filepath.Base(canonicalDir)
	ui.Column(c).Fill().Children(func() {
		a.headerWith(c, name, tilde(canonicalDir, a.Home), headerExtras{
			rootIcon:    "lucide/folder-git-2",
			rootLabel:   projectsPage.title(),
			rootTooltip: locales.BackToProjects(),
			rootClick:   func() { a.router.Push(projectsPage.path) },
			after: func() {
				if i >= 0 && needsPrepare {
					ui.PrimaryButton(c.Key("prepare-project"), locales.PrepareButton()).Height(controlHeight).Disabled(a.Snapshot == nil || a.BuildPlan == nil || a.preparing != nil).OnClick(func() { a.prepareProject(canonicalDir) })
				}
			},
			before: func() {
				if i >= 0 {
					a.projectHeaderActions(c, a.Projects[i])
					a.projectMenu(c, canonicalDir, !needsPrepare)
				}
			},
		})
		// The header's menu may have just taken the project off the list.
		i = findProjectIndex(a.Projects, canonicalDir)
		if i < 0 {
			ui.Column(c).Grow(1).Center().Gap(8).Children(func() {
				ui.Text(c, locales.ProjectNotAdded()).TextColor(c.Theme().TextMuted)
			})
			return
		}
		p := a.Projects[i]
		forgeMatch, hasForge := a.projectForgeMatch(p)
		maxTab := 3
		if hasForge {
			maxTab = 4
		}
		if a.projectTab > maxTab {
			a.projectTab = 0
		}
		a.kubeLinkView(c)
		a.kubeApplyView(c)
		a.kindDialog(c)
		a.canvasScroll(c, "project-detail-scroll", func() {
			ui.Column(c).Gap(16).Padding(20, 28, 24, 28).Children(func() {
				a.projectHero(c, p, statuses)
				a.projectTabs(c, p, statuses)
				switch a.projectTab {
				case 1:
					a.projectEnvironmentTab(c, p, statuses)
				case 2:
					a.projectWorktreesTab(c, p)
				case 3:
					a.projectAITab(c, p)
				case 4:
					if hasForge {
						a.projectForgeTab(c, p, forgeMatch)
					} else {
						a.projectRunTab(c, p)
					}
				default:
					a.projectRunTab(c, p)
				}
			})
		})
		a.projectLogsDrawer(c, p)
		a.projectTerminalDrawer(c)
	})
}

// projectMatches reports whether project p matches the lowercased filter query
// by directory path, Git branch/remote, required tools, titles, versions,
// config files, databases, or AI agents.
func projectMatches(p projects.Project, statuses []projects.Status, q string) bool {
	if strings.Contains(strings.ToLower(p.Dir), q) {
		return true
	}
	if p.Git != nil {
		if strings.Contains(strings.ToLower(p.Git.Branch), q) ||
			strings.Contains(strings.ToLower(p.Git.Remote), q) {
			return true
		}
	}
	for _, st := range statuses {
		if strings.Contains(strings.ToLower(st.Tool), q) ||
			strings.Contains(strings.ToLower(toolTitle(st.Tool)), q) {
			return true
		}
		for _, ch := range st.Checks {
			if strings.Contains(strings.ToLower(ch.Want), q) ||
				strings.Contains(strings.ToLower(ch.File), q) ||
				strings.Contains(strings.ToLower(st.Tool+" "+ch.Want), q) ||
				strings.Contains(strings.ToLower(toolTitle(st.Tool)+" "+ch.Want), q) {
				return true
			}
		}
	}
	for _, f := range p.Files {
		if strings.Contains(strings.ToLower(f), q) {
			return true
		}
	}
	for _, db := range p.Databases {
		if strings.Contains(strings.ToLower(db.Kind), q) ||
			strings.Contains(strings.ToLower(db.Service), q) ||
			slices.ContainsFunc(db.Ports, func(port string) bool { return strings.Contains(port, q) }) {
			return true
		}
	}
	for _, id := range projectAgents(p) {
		if strings.Contains(strings.ToLower(id), q) ||
			strings.Contains(strings.ToLower(agentTitle(id)), q) {
			return true
		}
	}
	return false
}

// projectDatabasesCard shows the local databases referenced by Compose and .env
// for project p, matched against observed servers, listeners, and port conflicts.
func (a *App) projectDatabasesCard(c *ui.Context, p projects.Project) {
	if len(p.Databases) == 0 {
		return
	}
	t := c.Theme()
	pal := Colors(t)
	servers := inventory.DatabaseServers(a.Snapshot)
	var listeners []inventory.DatabaseListener
	if st, ok := a.Snapshot.Tool("databases"); ok && st.Databases != nil {
		listeners = st.Databases.Listeners
	}
	conflictPorts := map[string]bool{}
	for _, is := range a.issues(c) {
		if is.Kind == issues.DatabasePortConflict && is.Project == p.Dir {
			for _, d := range is.Dirs {
				conflictPorts[d] = true
			}
		}
	}
	ui.Column(c.Key("project-databases-section")).Gap(6).Children(func() {
		ui.Row(c).Gap(8).Padding(0, 4).AlignItems(ui.Center).Children(func() {
			ui.Text(c, locales.ProjectDatabasesTitle()).FontSize(13.5).FontWeight(600).TextColor(t.Text).SingleLine().Shrink(0)
			clipped(c, "compose · .env").Font(FontMono).FontSize(11).TextColor(pal.TextFaint).Shrink(1)
			ui.Box(c).Grow(1).MinWidth(0).Height(1)
			pageLinkAction(c, "project-db-open-all", locales.OpenDatabases(), func() {
				a.router.Push("/tools/databases")
			})
		})
		ui.Column(c.Key("project-databases-card")).Radius(12).Clip().Background(t.Background).
			BorderWidth(1).BorderColor(pal.Divider).Children(func() {
			ui.Column(c).Margin(-1, 0, 0, 0).Children(func() {
				for i, ref := range p.Databases {
					title := ref.Kind
					if ref.Service != "" {
						title += " · " + ref.Service
					}
					caption := ref.File
					if len(ref.Ports) > 0 {
						ports := make([]string, len(ref.Ports))
						for j, port := range ref.Ports {
							ports[j] = ":" + port
						}
						caption += " · " + strings.Join(ports, ", ")
					}
					busyPort := ""
					for _, port := range ref.Ports {
						if conflictPorts[port] {
							busyPort = port
							break
						}
					}
					running, knownStopped := projectDatabaseState(ref, servers, listeners)
					key := strconv.Itoa(i)
					listRow(c, title, false, caption, func() {
						switch {
						case busyPort != "":
							chip(c, t.Warning, pal.WarningSoft, pal.WarningText, locales.ProjectDatabasePortBusy(busyPort))
							port := busyPort
							ui.Button(c.Key("project-db-port:"+key), locales.ProjectDatabaseViewPort(port)).Height(rowControlHeight).OnClick(func() {
								a.router.Push(portsPathWithFilter(port))
							})
						case running:
							chip(c, t.Success, pal.SuccessSoft, pal.SuccessText, locales.DatabaseRunning())
						case knownStopped:
							chip(c, pal.TextFaint, pal.Muted, t.TextMuted, locales.DatabaseStopped())
							if plan, canStart := a.projectDatabaseStartPlan(ref, servers); canStart {
								ui.Button(c.Key("project-db-start:"+key), locales.ServiceStart()).Height(rowControlHeight).OnClick(func() {
									a.Propose(plan)
								})
							}
						}
					})
				}
			})
		})
	})
}

func projectDatabaseState(ref projects.DatabaseReference, servers []inventory.Database, listeners []inventory.DatabaseListener) (running, knownStopped bool) {
	for _, port := range ref.Ports {
		if slices.ContainsFunc(listeners, func(l inventory.DatabaseListener) bool { return l.Port == port }) {
			return true, false
		}
	}
	for _, db := range servers {
		if db.Kind != ref.Kind {
			continue
		}
		if db.Status == "running" {
			return true, false
		}
		if db.Status == "stopped" {
			knownStopped = true
		}
	}
	return false, knownStopped
}

// projectNeedsPrepare reports whether the project has unmet requirements,
// config read errors, or unchecked tools that warrant the primary Prepare
// button in the page header.
func projectNeedsPrepare(p projects.Project, statuses []projects.Status) bool {
	if len(p.Errs) > 0 || projectProblem(statuses) != "" {
		return true
	}
	return len(statuses) > 0 && !anyChecked(statuses)
}

// projectMenu is the project's "…": optional re-check/prepare when ready,
// pin actions, show its folder, and remove it from the list.
func (a *App) projectMenu(c *ui.Context, dir string, includePrepare bool) {
	btn := ui.Button(c.Key("project-menu"), "").Size(controlHeight, controlHeight).Padding(0).Label(locales.MoreActions())
	btn.Children(func() {
		ui.Icon(c, Icon("ellipsis")).Size(14, 14).TextColor(c.Theme().TextMuted)
	})
	rowMenu(c, btn, func(m *ui.Menu) {
		if includePrepare && a.Snapshot != nil && a.BuildPlan != nil && a.preparing == nil {
			if m.Item(locales.PrepareButton()).Icon(menuIcon("refresh-cw")).Chosen() {
				a.prepareProject(dir)
			}
			m.Separator()
		}
		a.pinItems(m, dir)
		a.projectItems(m, dir, false)
	})
}

// projectItems are the actions on the project in dir, for its menus:
// open its page when open, show its folder, and remove it from the list,
// which leaves the folder be and goes back to the projects.
func (a *App) projectItems(m *ui.Menu, dir string, open bool) {
	hasTop := false
	if open {
		hasTop = true
		if m.Item(locales.OpenProject()).Icon(menuIcon("arrow-up-right")).Chosen() {
			a.router.Push(projectPath(dir))
		}
	}
	if proj, ok := a.projectByDir(dir); ok {
		hasTop = true
		if m.Item(locales.WorkspaceConfigureMenu()).Icon(menuIcon("sliders-horizontal")).Chosen() {
			a.openWorkspaceDialog(proj)
		}
	}
	if a.Shell != nil {
		hasTop = true
		if m.Item(showInFolder()).Icon(menuIcon("folder-open")).Chosen() {
			a.Shell.ShowItemInFolder(dir)
		}
	}
	if a.RemoveProject == nil {
		return
	}
	if hasTop {
		m.Separator()
	}
	if dangerItem(m.Item(locales.RemoveFromList()).Icon(menuIcon("trash-2"))).Chosen() {
		a.RemoveProject(dir)
		if a.router.Path() != projectsPage.path {
			a.router.Replace(projectsPage.path)
		}
	}
}

// pinItems offer to pin, in the project in dir, the versions its terminal
// runs of its tools, where its files do not pin them already.
func (a *App) pinItems(m *ui.Menu, dir string) {
	i := slices.IndexFunc(a.Projects, func(p projects.Project) bool { return p.Dir == dir })
	if i < 0 {
		return
	}
	p := a.Projects[i]
	added := false
	for _, st := range projects.Resolve(p, a.Snapshot, a.nodeLines()) {
		if st.Terminal == nil || st.Downloads || st.Terminal.Version == "" {
			continue
		}
		ts, _ := a.toolState(st.Tool)
		if ts.Tool == "" {
			ts.Tool = st.Tool
		}
		t := ops.PinTarget{Tool: st.Tool, Title: toolTitle(st.Tool), Version: st.Terminal.Version, Manager: a.installManager(ts)}
		plan, ok := ops.PinPlan(p, t)
		if !ok {
			continue
		}
		added = true
		if m.Item(locales.PinMenu(t.Title, t.Version)).Icon(menuIcon("star")).Chosen() {
			if a.BuildPlan != nil && slices.ContainsFunc(plan.Steps, func(s ops.Step) bool {
				return len(s.Argv) > 0 && s.Argv[0] == "mise"
			}) {
				base := plan
				a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
					mise, err := ops.SetUpMise(env)
					if err != nil {
						return ops.Plan{}, err
					}
					return ops.WithMise(base, mise), nil
				}, a.proposeOrSay)
			} else {
				a.Propose(plan)
			}
		}
	}
	if added {
		m.Separator()
	}
}

// projectInstall is the plan that installs the version a project needs and
// does not have: the newest matching release through the manager in use (or
// system package manager for PHP).
func (a *App) projectInstall(st projects.Status) (ops.Plan, bool) {
	ch, ok := st.Unmet()
	if !ok || ch.Installed != nil {
		return ops.Plan{}, false
	}
	version, ok := a.projectInstallVersion(st, ch)
	if !ok {
		return ops.Plan{}, false
	}
	if st.Tool == "php" {
		newest := ""
		if a.PHPVersions != nil {
			newest = a.PHPVersions.Newest(time.Now())
		}
		return a.phpInstall(version, newest)
	}
	ts, _ := a.toolState(st.Tool)
	if ts.Tool == "" {
		ts.Tool = st.Tool
	}
	manager := a.installManager(ts)
	if manager == "" {
		return ops.Plan{}, false
	}
	installVersion, label := projectInstallTarget(st.Tool, version)
	return a.versionPlan(ops.VersionInstall, st.Tool, manager, installVersion, label, "")
}

func (a *App) projectInstallVersion(st projects.Status, ch projects.Check) (string, bool) {
	releases := a.projectReleases()
	if st.Tool == "dotnet" && ch.SDK != nil {
		return projects.PickDotnetSDK(releases["dotnet"], *ch.SDK)
	}
	selection, err := projects.SelectVersion(st, releases[st.Tool], a.nodeLines())
	if err != nil || selection.Installed != nil {
		return "", false
	}
	return selection.Version, true
}

func projectInstallTarget(tool, version string) (installVersion, label string) {
	installVersion = version
	label = versionLabel(tool, version)
	switch tool {
	case "java":
		installVersion, _, _ = strings.Cut(version, ".")
		label = "Temurin " + version
	case "dotnet":
		label = "SDK " + version
	}
	return installVersion, label
}

// projectInstallAction returns an inline install action for an unmet,
// uninstalled requirement: through the installed version manager, the tool
// catalog for unversioned tools (Composer, uv, Docker, Git…), or auto-mise
// when a versioned tool has no version manager yet.
func (a *App) projectInstallAction(st projects.Status, done func(ops.Plan, error)) (label string, run func(), ok bool) {
	ch, unmet := st.Unmet()
	if !unmet || ch.Installed != nil {
		return "", nil, false
	}
	if plan, ok := a.projectInstall(st); ok {
		return plan.Title, func() { done(plan, nil) }, true
	}
	if ch.Want == "" && statusWant(st) == "" && a.canInstallTool(st.Tool) {
		tool := st.Tool
		return locales.PkgInstallTitle(toolTitle(tool)), func() { a.installToolPlan(tool, done) }, true
	}
	if st.Tool == "php" || a.BuildPlan == nil {
		return "", nil, false
	}
	version, ok := a.projectInstallVersion(st, ch)
	if !ok {
		return "", nil, false
	}
	ts, _ := a.toolState(st.Tool)
	if ts.Tool == "" {
		ts.Tool = st.Tool
	}
	if a.installManager(ts) != "" {
		return "", nil, false
	}
	installVersion, verLabel := projectInstallTarget(st.Tool, version)
	p, ok := a.versionPlan(ops.VersionInstall, st.Tool, "mise", installVersion, verLabel, "")
	if !ok {
		return "", nil, false
	}
	return p.Title, func() {
		a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
			s, err := ops.SetUpMise(env)
			return ops.WithMise(p, s), err
		}, done)
	}, true
}

// projectStackIcon picks the primary stack brand icon for a project hero tile,
// preferring a detected web/app framework, then languages, branded tools,
// Docker Compose, and falling back to the generic git-folder icon.
func projectStackIcon(p projects.Project, statuses []projects.Status) string {
	if icon := frameworkIconKey(p.Framework); icon != "" {
		return icon
	}
	for _, st := range statuses {
		if slices.ContainsFunc(languages, func(l language) bool { return l.id == st.Tool }) {
			if icon := toolIcon(st.Tool); strings.HasPrefix(icon, "brand/") {
				return icon
			}
		}
	}
	for _, st := range statuses {
		if icon := toolIcon(st.Tool); strings.HasPrefix(icon, "brand/") {
			return icon
		}
	}
	if len(composeProjects(p)) > 0 {
		return "brand/docker"
	}
	return "lucide/folder-git-2"
}

func frameworkIconKey(framework string) string {
	switch framework {
	case "Laravel":
		return "brand/laravel"
	case "Next.js":
		return "brand/nextdotjs"
	case "Nuxt":
		return "brand/nuxt"
	case "Rsbuild":
		return "brand/rsbuild"
	case "SvelteKit":
		return "brand/svelte"
	case "Astro":
		return "brand/astro"
	case "TanStack Start":
		return "brand/tanstack"
	case "AdonisJS":
		return "brand/adonisjs"
	case "Vite":
		return "brand/vite"
	case "Hono":
		return "brand/hono"
	case "Expo":
		return "brand/expo"
	default:
		return ""
	}
}

// projectHero is the compact project header: stack icon, name, remote/path line,
// and live status / clickable issues badge.
func (a *App) projectHero(c *ui.Context, p projects.Project, statuses []projects.Status) {
	t := c.Theme()
	pal := Colors(t)
	running, runLabel := a.projectLiveBadge(p)
	envIssues := projectEnvIssueCount(p, statuses)

	ui.Row(c).Gap(14).AlignItems(ui.Center).Wrap().Children(func() {
		entityTile(c, projectStackIcon(p, statuses), 42)
		ui.Column(c).Grow(1).MinWidth(220).Gap(3).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
				ui.Text(c, filepath.Base(p.Dir)).FontSize(20).FontWeight(600).SingleLine()
				if running {
					chip(c, t.Success, pal.SuccessSoft, pal.SuccessText, runLabel)
				}
				if envIssues > 0 {
					label := locales.ChipIssues(envIssues)
					b := ui.ButtonBase(c.Key("project-env-issues")).Row().Gap(4).Padding(3, 8).Radius(10).
						AlignItems(ui.Center).Background(pal.WarningSoft).
						Label(label).Tooltip(locales.ProjectEnvStripIssues(envIssues)).
						OnClick(func() { a.projectTab = 1 })
					if b.Hovered() {
						b.Background(t.Warning.Alpha(0.22))
					}
					b.Children(func() {
						ui.Icon(c, Icon("triangle-alert")).Size(12, 12).Shrink(0).TextColor(t.Warning)
						ui.Text(c, label).FontSize(11.5).FontWeight(500).TextColor(pal.WarningText).SingleLine()
						ui.Icon(c, Icon("chevron-right")).Size(11, 11).Shrink(0).TextColor(pal.WarningText)
					})
				} else if !running && anyChecked(statuses) {
					chip(c, t.Success, pal.SuccessSoft, pal.SuccessText, locales.ChipReady())
				}
			})
			ui.Row(c).Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
				if g := p.Git; g != nil && g.Remote != "" {
					if g.RemoteURL != "" {
						remoteURL := g.RemoteURL
						btn := ui.ButtonBase(c.Key("project-git-remote")).Row().Gap(4).Padding(1, 0).Radius(5).
							AlignItems(ui.Center).Shrink(0).Label(g.Remote).Tooltip(locales.ProjectGitOpenRemote()).
							OnClick(func() { c.OpenURL(remoteURL) })
						if btn.Hovered() {
							btn.Background(pal.Subtle)
						}
						btn.Children(func() {
							ui.Text(c, g.Remote).Font(FontMono).FontSize(12).TextColor(t.TextMuted).SingleLine()
							ui.Icon(c, Icon("external-link")).Size(11, 11).TextColor(pal.TextFaint)
						})
					} else {
						ui.Text(c, g.Remote).Font(FontMono).FontSize(12).TextColor(t.TextMuted).SingleLine()
					}
				} else {
					ui.Text(c, tilde(p.Dir, a.Home)).Font(FontMono).FontSize(12).TextColor(t.TextMuted).SingleLine()
				}
				if g := p.Git; g != nil && g.LastCommit != "" {
					commit := g.LastCommit
					if !g.LastCommitAt.IsZero() {
						commit = locales.ProjectCommitAgo(ago(c, g.LastCommitAt), g.LastCommit)
					}
					clipped(c, "· "+commit).FontSize(11.5).TextColor(pal.TextFaint).Shrink(1)
				}
			})
		})
	})
}

func isContainerizedRuntime(tool string) bool {
	switch tool {
	case "php", "composer", "node", "python", "ruby", "go", "rust", "java", "dotnet", "bun", "pnpm", "yarn", "npm":
		return true
	}
	return false
}

// requirementTable is a row per tool: what the project needs and from
// which files, what is installed, and what the terminal runs in its folder.
func (a *App) requirementTable(c *ui.Context, p projects.Project, statuses []projects.Status) {
	t := c.Theme()
	pal := Colors(t)
	hasCompose := len(composeProjects(p)) > 0
	hasInstall := false
	for _, st := range statuses {
		if _, _, ok := a.projectInstallAction(st, a.proposeOrSay); ok {
			hasInstall = true
			break
		}
	}
	statusW := float32(138)
	if narrow(c) {
		statusW = 112
	}
	ui.Column(c).Radius(12).Clip().Background(t.Background).BorderWidth(1).BorderColor(pal.Divider).Children(func() {
		ui.Row(c).Gap(12).Padding(9, 16).Children(func() {
			ui.Text(c, locales.ColumnTool()).FontSize(11.5).FontWeight(600).TextColor(pal.TextFaint).Grow(columnGrow[0]).Basis(0).MinWidth(0).SingleLine()
			ui.Text(c, locales.KubeClusterStatus()).FontSize(11.5).FontWeight(600).TextColor(pal.TextFaint).Width(statusW).Shrink(0).SingleLine()
			for i, h := range []string{locales.ColumnNeeded(), locales.ColumnInstalled(), locales.ColumnRunsHere()} {
				ui.Text(c, h).FontSize(11.5).FontWeight(600).TextColor(pal.TextFaint).Grow(columnGrow[i+1]).Basis(0).MinWidth(0).SingleLine()
			}
			if hasInstall {
				ui.Box(c).Width(116).Shrink(0)
			}
		})
		for _, st := range statuses {
			dest := projectToolPath(st.Tool)
			row := ui.ButtonBase(c.Key("req:"+st.Tool)).Gap(12).Padding(12, 16).AlignItems(ui.Center).
				BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).Label(toolTitle(st.Tool)).Transition(colorFade)
			if row.Hovered() {
				row.Background(pal.RowHover)
			}
			childClicked := false
			row.Children(func() {
				ui.Row(c).Grow(columnGrow[0]).Basis(0).MinWidth(0).Gap(10).AlignItems(ui.Center).Children(func() {
					iconOrLogo(c, toolIcon(st.Tool), 16, t.TextMuted)
					ui.Text(c, toolTitle(st.Tool)).FontSize(13.5).SingleLine()
				})
				ui.Column(c).Width(statusW).Shrink(0).Gap(3).AlignItems(ui.Start).Children(func() {
					switch {
					case !st.Checked:
						chip(c, pal.TextFaint, pal.Muted, t.TextMuted, locales.ChipNotChecked())
					case statusProblem(st) == "":
						chip(c, t.Success, pal.SuccessSoft, pal.SuccessText, locales.ChipReady())
					case hasCompose && isContainerizedRuntime(st.Tool):
						chip(c, pal.Info, pal.InfoSoft, pal.InfoText, locales.ProjectInContainerHint())
					default:
						chip(c, t.Warning, pal.WarningSoft, pal.WarningText, locales.ChipNotReady())
					}
				})
				want := statusWants(st)
				if want == "" {
					want = locales.AnyVersion()
				}
				cell(c, columnGrow[1], want, checkSources(st), pal.TextFaint)
				installed, caption, warn := installedCell(st)
				color := pal.TextFaint
				if warn {
					color = pal.WarningText
				}
				cell(c, columnGrow[2], installed, caption, color)
				run, runCaption := "—", locales.NotInPath()
				switch {
				case !st.Checked:
					runCaption = ""
				case st.Downloads:
					run, runCaption = copyVersion(*st.Terminal), locales.CorepackDownloads()
				case st.Terminal != nil:
					run, runCaption = copyVersion(*st.Terminal), sourceName(st.Terminal.Source)
				}
				cell(c, columnGrow[3], run, runCaption, pal.TextFaint)
				if hasInstall {
					ui.Row(c).Width(116).Shrink(0).Justify(ui.End).Children(func() {
						if label, runInstall, install := a.projectInstallAction(st, a.proposeOrSay); install {
							ui.Button(c.Key("install:"+st.Tool), "").Label(label).Height(rowControlHeight).Padding(0, 10).OnClick(func() {
								childClicked = true
								runInstall()
							}).Children(func() {
								ui.Icon(c, Icon("download")).Size(13, 13).TextColor(t.TextMuted)
								ui.Text(c, locales.Install()).FontSize(12).SingleLine()
							})
						}
					})
				}
			})
			if row.Clicked() && !childClicked && dest != "" {
				a.router.Push(dest)
			}
		}
	})
}

// columnGrow are the shares of the requirement table's columns: the
// installed versions take the most.
var columnGrow = [4]float32{0.8, 1, 1.4, 1}

// cell is a table cell taking grow of the row: a value in mono over a
// caption in color.
func cell(c *ui.Context, grow float32, value, caption string, color ui.Color) {
	ui.Column(c).Grow(grow).Basis(0).MinWidth(0).Gap(2).Children(func() {
		clipped(c, value).Font(FontMono).FontSize(13)
		if caption != "" {
			clipped(c, caption).FontSize(11.5).TextColor(color)
		}
	})
}

// installedCell is what is installed of a tool: its versions, and under
// them whether the one needed is among them, a warning when it is not.
func installedCell(st projects.Status) (value, caption string, warn bool) {
	if !st.Checked {
		return "—", locales.NotCheckedYet(toolTitle(st.Tool)), false
	}
	vs := installedVersions(st)
	if len(vs) == 0 && st.Downloads {
		return "—", locales.NotInCorepackCache(), false
	}
	if len(vs) == 0 {
		return "—", locales.ToolNotInstalled(toolTitle(st.Tool)), true
	}
	for _, ch := range st.Checks {
		if ch.Err == "" && ch.Installed == nil {
			return strings.Join(vs, " · "), locales.NeededMissing(ch.Want), true
		}
	}
	return strings.Join(vs, " · "), "", false
}

// installedVersions are the versions of a tool the scan found, each once,
// oldest first.
func installedVersions(st projects.Status) []string {
	var vs []string
	for _, in := range st.Installations {
		if in.Version != "" && !slices.Contains(vs, in.Version) {
			vs = append(vs, in.Version)
		}
	}
	slices.SortFunc(vs, func(a, b string) int { return semver.Compare("v"+a, "v"+b) })
	return vs
}

// filesCard lists the project files the versions come from, and the ones
// that could not be read.
func (a *App) filesCard(c *ui.Context, p projects.Project) {
	pal := Colors(c.Theme())
	listCard(c, locales.ProjectFiles(), locales.WhereVersionsFrom(), func() {
		if len(p.Files) == 0 && len(p.Errs) == 0 {
			cardNote(c, locales.NoProjectFiles())
		}
		for _, f := range p.Files {
			file := f
			var open func()
			if p.Dir != "" && a.canOpenFile() {
				full := filepath.Join(p.Dir, filepath.FromSlash(file))
				open = func() { a.openFile(c, full) }
			}
			fileRow(c, p, file, open)
		}
		for _, err := range p.Errs {
			ui.Text(c, err.Error()).FontSize(12).TextColor(pal.WarningText).Padding(9, 14).
				BorderWidth(1, 0, 0, 0).BorderColor(pal.Line)
		}
	})
}

// addDialog shows the folder chosen to add: what was found in it, and the
// projects nested in it, each to add on its own.
func (a *App) addDialog(c *ui.Context) {
	add := a.adding
	if add == nil {
		return
	}
	t := c.Theme()
	pal := Colors(t)
	dialogBase(c, &a.addOpen, func(backdrop, panel ui.Element) {
		styleDialogPanel(backdrop, panel, t, 520)
		ui.Column(c).Children(func() {
			title, note, where := locales.AddProjectTitle(), locales.AddProjectNote(), tilde(add.root.Dir, a.Home)
			if add.folders != nil {
				title, note = locales.FoundProjectsTitle(), locales.FoundProjectsNote()
				dirs := make([]string, len(add.folders))
				for i, d := range add.folders {
					dirs[i] = tilde(d, a.Home)
				}
				where = strings.Join(dirs, " · ")
			}
			dialogHeader(c, title, note, "add-project-x", func() { a.addOpen = false })
			ui.Row(c).Gap(8).Padding(12, dialogPadX, 8, dialogPadX).AlignItems(ui.Center).Children(func() {
				ui.Row(c).Grow(1).MinWidth(0).Gap(8).Padding(6, 10).Radius(7).AlignItems(ui.Center).
					BorderWidth(1).BorderColor(pal.ControlBorder).Children(func() {
					ui.Icon(c, Icon("folder-open")).Size(14, 14).TextColor(t.TextMuted)
					clipped(c, where).FontSize(12.5)
				})
				if a.ChooseFolder != nil {
					ui.Button(c, locales.OtherFolder()).Height(controlHeight).OnClick(a.ChooseFolder)
				}
			})
			ui.Scroll(c).MaxHeight(380).Children(func() {
				if add.folders != nil {
					a.foundRows(c, add)
					return
				}
				dialogSection(c, locales.FoundInFolder())
				if len(add.root.Files) == 0 && len(add.root.AI) == 0 {
					cardNote(c, locales.NothingFound())
				}
				for _, f := range add.root.Files {
					fileRow(c, add.root, f, nil)
				}
				if len(add.root.AI) > 0 {
					listRow(c, strings.Join(add.root.AI, " · "), false, locales.ProjectAI(), func() {})
				}
				if len(add.nested) > 0 {
					dialogSection(c, locales.NestedProjects())
				}
				for i, p := range add.nested {
					rel, err := filepath.Rel(add.root.Dir, p.Dir)
					if err != nil {
						rel = p.Dir
					}
					caption := locales.SameVersions()
					if add.container() {
						caption = strings.Join(p.Files, " · ")
					}
					if v := p.Versions(); len(v) > 0 {
						caption = locales.OwnVersion(v[0].File, toolTitle(v[0].Tool)+" "+v[0].Want)
					}
					listRow(c, filepath.ToSlash(rel), false, caption, func() {
						ui.Checkbox(c.Key("nested:"+p.Dir), &add.on[i], "").Label(filepath.ToSlash(rel))
					})
				}
			})
			count := 1
			if add.container() {
				count = 0
			}
			for _, on := range add.on {
				if on {
					count++
				}
			}
			dialogFooter(c, func() {
				cancel := locales.Cancel()
				if add.folders != nil {
					cancel = locales.NotNow()
				}
				ui.Button(c, cancel).Height(controlHeight).OnClick(func() { a.addOpen = false })
				ui.PrimaryButton(c, locales.AddProjects(count)).Height(controlHeight).Disabled(count == 0).OnClick(func() {
					var dirs []string
					if !add.container() {
						dirs = append(dirs, add.root.Dir)
					}
					for i, p := range add.nested {
						if add.on[i] {
							dirs = append(dirs, p.Dir)
						}
					}
					if a.AddProjects != nil {
						a.AddProjects(dirs)
					}
					a.addOpen = false
				})
			})
		})
	})
	if !a.addOpen {
		a.adding = nil
	}
}

// foundRows are the projects Hearth found by itself, by folder, each with
// a checkbox; the ones long unchanged say so.
func (a *App) foundRows(c *ui.Context, add *adding) {
	for _, folder := range add.folders {
		var rows []int
		for i, p := range add.nested {
			if strings.HasPrefix(p.Dir, folder+string(filepath.Separator)) {
				rows = append(rows, i)
			}
		}
		if len(rows) == 0 {
			continue
		}
		dialogSection(c, locales.FoundIn(tilde(folder, a.Home), len(rows)))
		for _, i := range rows {
			p := add.nested[i]
			rel, _ := filepath.Rel(folder, p.Dir)
			caption := strings.Join(p.Files, " · ")
			if !add.on[i] && !add.changed[i].IsZero() {
				caption = locales.ProjectUnchanged()
			}
			listRow(c, filepath.ToSlash(rel), false, caption, func() {
				ui.Checkbox(c.Key("found:"+p.Dir), &add.on[i], "").Label(filepath.ToSlash(rel))
			})
		}
	}
}

func dialogSection(c *ui.Context, title string) {
	pal := Colors(c.Theme())
	ui.Text(c, title).FontSize(11).FontWeight(500).TextColor(pal.TextFaint).Padding(14, 20, 6, 20).
		BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).SingleLine()
}

// fileRequirementSummary returns deduplicated keys and per-tool grouped pins
// for one project file (for example ["node >=24 · ^24.0.0", "pnpm >=12.14.0 · 12.14.0"]).
func fileRequirementSummary(p projects.Project, file string) (keys, pills []string) {
	type toolPins struct {
		tool  string
		wants []string
	}
	var grouped []toolPins
	for _, r := range p.Requirements {
		if r.File != file {
			continue
		}
		if r.Key != "" && !slices.Contains(keys, r.Key) {
			keys = append(keys, r.Key)
		}
		idx := slices.IndexFunc(grouped, func(g toolPins) bool { return g.tool == r.Tool })
		if idx < 0 {
			grouped = append(grouped, toolPins{tool: r.Tool})
			idx = len(grouped) - 1
		}
		if want := strings.TrimSpace(r.Want); want != "" && !slices.Contains(grouped[idx].wants, want) {
			grouped[idx].wants = append(grouped[idx].wants, want)
		}
	}
	pills = make([]string, 0, len(grouped))
	for _, g := range grouped {
		if len(g.wants) > 0 {
			pills = append(pills, g.tool+" "+strings.Join(g.wants, " · "))
		} else {
			pills = append(pills, g.tool)
		}
	}
	return keys, pills
}

// filePinPill renders one compact mono requirement badge.
func filePinPill(c *ui.Context, text string) {
	pal := Colors(c.Theme())
	ui.Box(c).Padding(2, 7).Radius(5).Background(pal.Subtle).BorderWidth(1).BorderColor(pal.Line).Children(func() {
		ui.Text(c, text).Font(FontMono).FontSize(11).TextColor(pal.MonoText).SingleLine()
	})
}

// fileRow is a project file: its name, the fields versions come from, and
// grouped requirement pills that wrap cleanly below the filename when needed
// so long requirement lists never compress the filename.
func fileRow(c *ui.Context, p projects.Project, file string, open func()) {
	pal := Colors(c.Theme())
	keys, pills := fileRequirementSummary(p, file)
	ui.Column(c).Gap(6).MinHeight(46).Padding(9, 12, 9, 14).Justify(ui.Center).
		BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
				tipIfTruncated(ui.Text(c, file).FontSize(13).SingleLine(), file)
				if len(keys) > 0 {
					caption := strings.Join(keys, " · ")
					tipIfTruncated(ui.Text(c, caption).FontSize(11.5).TextColor(pal.TextFaint).SingleLine(), caption)
				}
			})
			if open != nil {
				iconButton(c.Key("file-open:"+file), "external-link", locales.OpenInEditor()).OnClick(open)
			}
		})
		if len(pills) > 0 {
			ui.Row(c).Gap(6).Wrap().Children(func() {
				for _, pill := range pills {
					filePinPill(c, pill)
				}
			})
		}
	})
}

// nodeLines are Node's release lines, which lts/* needs; nil until the
// version list comes.
func (a *App) nodeLines() map[int]versions.Line {
	if a.NodeVersions == nil {
		return nil
	}
	return a.NodeVersions.Lines
}

// statusWant is the version a project wants of a tool, by its first file
// that names one; "" when none does.
func statusWant(st projects.Status) string {
	for _, ch := range st.Checks {
		if ch.Want != "" {
			return ch.Want
		}
	}
	return ""
}

// statusWants joins every distinct non-empty version requirement for a tool.
func statusWants(st projects.Status) string {
	var wants []string
	for _, ch := range st.Checks {
		if want := strings.TrimSpace(ch.Want); want != "" && !slices.Contains(wants, want) {
			wants = append(wants, want)
		}
	}
	return strings.Join(wants, " · ")
}

// checkSource is where a requirement comes from, as "package.json ·
// packageManager".
func checkSource(ch projects.Check) string {
	if ch.Key == "" || ch.File == ".tool-versions" {
		return ch.File
	}
	return ch.File + " · " + ch.Key
}

// checkSources joins every distinct requirement source for a tool.
func checkSources(st projects.Status) string {
	var sources []string
	for _, ch := range st.Checks {
		if src := checkSource(ch); src != "" && !slices.Contains(sources, src) {
			sources = append(sources, src)
		}
	}
	return strings.Join(sources, ", ")
}

// statusProblem is what keeps a checked tool from being ready in the
// project: the needed version is not installed, or the terminal runs
// another; "" when nothing does.
func statusProblem(st projects.Status) string {
	ch, ok := st.Unmet()
	switch {
	case !ok && st.EngineDown:
		return locales.ProblemEngineDown(toolTitle(st.Tool))
	case !ok:
		return ""
	case ch.Installed == nil:
		return locales.ProblemMissing(toolTitle(st.Tool) + withSpace(ch.Want))
	}
	return locales.ProblemTerminal(toolTitle(st.Tool) + withSpace(ch.Want))
}

// projectProblem is a project's first problem, "" when it has none.
func projectProblem(statuses []projects.Status) string {
	for _, st := range statuses {
		if p := statusProblem(st); p != "" {
			return p
		}
	}
	return ""
}

type projectProblemBanner struct {
	Title string
	Meta  string
}

// problemBanner summarizes a project's environment issues as a clear heading
// and concise metadata line: single issues state what is missing or mismatched
// and where it is declared; multiple issues list the affected tools directly.
func problemBanner(statuses []projects.Status) projectProblemBanner {
	type problemDetail struct {
		title string
		meta  string
		short string
	}
	var items []problemDetail
	for _, st := range statuses {
		ch, ok := st.Unmet()
		if !ok {
			if st.EngineDown {
				var file string
				if len(st.Checks) > 0 {
					file = st.Checks[0].File
				}
				meta := locales.ProblemEngineDownMeta()
				if file != "" {
					meta = locales.ProblemEngineDownForFile(file)
				}
				items = append(items, problemDetail{
					title: locales.ProblemEngineDownTitle(),
					meta:  meta,
					short: locales.ProblemItemEngineDown(),
				})
			}
			continue
		}

		tool := toolTitle(st.Tool)
		need := tool + withSpace(ch.Want)
		vs := installedVersions(st)

		var title, meta, short string
		switch {
		case len(vs) == 0:
			title = locales.ProblemNotInstalledTitle(need)
			if ch.File != "" {
				meta = locales.ProblemRequiredBy(ch.File)
			} else {
				meta = locales.ProblemNotInstalledMeta()
			}
			short = locales.ProblemItemNotInstalled(need)

		case ch.Installed != nil:
			want := cmp.Or(ch.Want, copyVersion(*ch.Installed))
			if st.Terminal != nil {
				runVer := copyVersion(*st.Terminal)
				title = locales.ProblemWrongActiveTitle(tool, runVer, want)
				short = locales.ProblemItemWrongVersion(need, runVer)
			} else {
				title = locales.ProblemNotInPathTitle(need)
				short = locales.ProblemItemNotInPath(need)
			}
			meta = locales.ProblemAlreadyInstalledMeta(want)
			if ch.File != "" {
				meta = locales.ProblemRequiredBy(ch.File) + " · " + meta
			}

		default:
			title = locales.ProblemMissingVersionTitle(need)
			var stateMeta string
			if st.Terminal != nil {
				stateMeta = locales.ProblemInstalledMeta(strings.Join(vs, ", "), copyVersion(*st.Terminal))
			} else {
				stateMeta = locales.ProblemInstalledNotInPathMeta(strings.Join(vs, ", "))
			}
			if ch.File != "" {
				meta = locales.ProblemRequiredBy(ch.File) + " · " + stateMeta
			} else {
				meta = stateMeta
			}
			short = locales.ProblemItemMissing(need)
		}

		items = append(items, problemDetail{title: title, meta: meta, short: short})
	}

	if len(items) == 0 {
		return projectProblemBanner{}
	}
	if len(items) == 1 {
		return projectProblemBanner{Title: items[0].title, Meta: items[0].meta}
	}

	const maxListed = 3
	listed := make([]string, 0, min(len(items), maxListed)+1)
	for i := range min(len(items), maxListed) {
		listed = append(listed, items[i].short)
	}
	if len(items) > maxListed {
		listed = append(listed, locales.AttentionMore(len(items)-maxListed))
	}
	return projectProblemBanner{
		Title: locales.ProblemMultiTitle(len(items)),
		Meta:  strings.Join(listed, " · "),
	}
}

// anyChecked reports that the scan checked a tool of the project: until
// then the project cannot be called ready.
func anyChecked(statuses []projects.Status) bool {
	for _, st := range statuses {
		if st.Checked {
			return true
		}
	}
	return false
}

func withSpace(s string) string {
	if s == "" {
		return ""
	}
	return " " + s
}

// projectAgents are the agents whose files the project has: Claude Code
// for CLAUDE.md, .claude and .mcp.json; Codex and others for AGENTS.md;
// GitHub Copilot for .github/copilot-instructions.md; Cursor for .cursor.
func projectAgents(p projects.Project) []string {
	var out []string
	add := func(id string) {
		if !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	for _, f := range p.AI {
		switch f {
		case "CLAUDE.md", ".claude", ".mcp.json":
			add("claude")
		case "AGENTS.md", ".agents":
			add("codex")
			add("antigravity")
		case "GEMINI.md":
			add("antigravity")
			add("gemini")
		case ".github/copilot-instructions.md":
			add("copilot")
		case ".agent", "_agents", "_agent":
			add("antigravity")
		case ".cursor":
			add("cursor")
		}
	}
	return out
}

// aiFileCaption says what an AI file of a project is.
func aiFileCaption(f string) string {
	switch f {
	case "CLAUDE.md":
		return locales.AiInstructions("Claude Code")
	case ".claude":
		return locales.AiSettings("Claude Code")
	case ".mcp.json":
		return locales.AiMcp()
	case "AGENTS.md":
		return locales.AiInstructions("Codex, Copilot, Gemini CLI, Antigravity CLI")
	case "GEMINI.md":
		return locales.AiInstructions("Gemini CLI, Antigravity CLI")
	case ".github/copilot-instructions.md":
		return locales.AiInstructions("GitHub Copilot")
	case ".agents":
		return locales.AiSkills()
	case ".agent", "_agents", "_agent":
		return locales.AiSettings("Antigravity CLI")
	case ".cursor":
		return locales.AiSettings("Cursor")
	}
	return ""
}

// toolTitles are the names of tools projects need, as they are written.
var toolTitles = map[string]string{
	"node": "Node", "npm": "npm", "pnpm": "pnpm", "yarn": "Yarn", "bun": "Bun", "deno": "Deno",
	"python": "Python", "uv": "uv", "rust": "Rust", "go": "Go", "java": "Java", "ruby": "Ruby",
	"php": "PHP", "composer": "Composer", "dotnet": ".NET", "docker": "Docker", "git": "Git", "cpp": "C/C++",
	"pipx": "pipx", "bundler": "Bundler", "maven": "Maven", "gradle": "Gradle", "helm": "Helm",
	"terraform": "Terraform", "tofu": "OpenTofu",
}

func toolTitle(id string) string {
	if n, ok := toolTitles[id]; ok {
		return n
	}
	return id
}

// toolIcon is the icon key of a tool's logo, or of a package for a tool
// without one.
func toolIcon(id string) string {
	for _, l := range languages {
		if l.id == id {
			return l.icon
		}
	}
	switch id {
	case "npm", "pnpm", "yarn", "bun", "composer", "uv", "pipx", "gradle", "helm", "docker", "git", "mise":
		return "brand/" + id
	case "maven":
		return "brand/apachemaven"
	case "corepack":
		return "brand/nodedotjs"
	case "kubectl", "kind":
		return "brand/kubernetes"
	}
	return "lucide/package"
}

// folderTile is a project's folder icon on a tile of size.
func folderTile(c *ui.Context, size float32) {
	t := c.Theme()
	pal := Colors(t)
	bg, border := pal.Subtle, pal.Line
	if size >= 40 {
		bg, border = t.Background, pal.Divider
	}
	ui.Box(c).Size(size, size).Shrink(0).Radius(size / 4).Center().Background(bg).
		BorderWidth(1).BorderColor(border).Children(func() {
		ui.Icon(c, Icon("folder-git-2")).Size(size/2, size/2).TextColor(t.TextMuted)
	})
}

// segment is a tab of segments: its label and a count after it.
type segment struct{ label, count string }

// segments are tabs switching *tab, as the Node.js page's.
func segments(c *ui.Context, key string, tab *int, segs []segment) ui.Element {
	return segmentsWithWarn(c, key, tab, segs, -1)
}

// segmentsWithWarn renders segments, highlighting the count badge of warnIdx
// in warning color when warnIdx >= 0.
func segmentsWithWarn(c *ui.Context, key string, tab *int, segs []segment, warnIdx int) ui.Element {
	t := c.Theme()
	pal := Colors(t)
	var track ui.Element
	ui.Row(c).Children(func() {
		seg := ui.SegmentedBase(c.Key(key), tab, len(segs))
		track = seg.Track
		seg.Track.Height(controlHeight).Gap(2).Padding(2).Radius(8).Background(pal.Muted).Children(func() {
			var activeEl ui.Element
			hasActive := false
			for i, s := range segs {
				e := seg.Segment(i).Height(controlHeight-4).Gap(5).Padding(0, 12).Radius(6).AlignItems(ui.Center).Label(s.label)
				color := t.TextMuted
				if i == *tab {
					activeEl = e
					hasActive = true
					if !canSlideIndicator(seg.Track, e) {
						e.Background(t.Background).Shadow(0, 1, 2, 0, t.Text.Alpha(0.1))
					}
					color = t.Text
				}
				e.Children(func() {
					ui.Text(c, s.label).TextColor(color).SingleLine()
					if s.count != "" {
						cnt := ui.Text(c, s.count).FontSize(11.5).TextColor(pal.TextFaint)
						if i == warnIdx {
							cnt.TextColor(pal.WarningText).FontWeight(600)
						}
					}
				})
			}
			if hasActive {
				slidingIndicator(c, key, seg.Track, activeEl, 0, func(pill ui.Element) {
					pill.Radius(6).Background(t.Background).Shadow(0, 1, 2, 0, t.Text.Alpha(0.1))
				})
			}
		})
	})
	return track
}
