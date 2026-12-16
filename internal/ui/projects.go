package ui

import (
	"cmp"
	"net/url"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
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
	a.Notify()
}

// OfferFound shows the dialog adding the projects found in the usual code
// folders; the ones changed lately are chosen. Projects already added are
// skipped, and an empty result shows a toast explaining why.
func (a *App) OfferFound(folders []string, found []projects.Suggestion, now time.Time) {
	if len(folders) == 0 {
		a.notice = locales.FoundNoFolders()
		a.Notify()
		return
	}
	dirs := make([]string, len(folders))
	for i, d := range folders {
		dirs[i] = tilde(d, a.Home)
	}
	where := strings.Join(dirs, ", ")
	if len(found) == 0 {
		a.notice = locales.FoundNothingNew(where)
		a.Notify()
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
		a.Notify()
		return
	}
	a.adding, a.addOpen = add, true
	a.Notify()
}

// projectPath is the router's location of the project in dir: the
// folder goes in the query, as a path has slashes of its own.
func projectPath(dir string) string { return projectPage + "?dir=" + url.QueryEscape(dir) }

// projectPage is the path of a project's page, under the projects.
const projectPage = "/projects/project"

// projectList is the projects page: the projects added, by state, with a
// filter.
func (a *App) projectList(p page) {
	hasProjects := ui.NewMemo(func() bool {
		a.readSnap()
		a.readGeneral()
		return len(a.Projects) > 0
	})
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
		a.headerWith(p.title(), p.subtitle(), headerExtras{
			after: func() {
				ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
					a.findProjectsButton()
					a.projectsAddButton()
				})
			},
			help: func() {
				helpSection(p.title(), "", true, func() {
					helpRow(locales.ColumnProjectTools(), locales.ProjectsNote(), true)
				})
			},
		})
		ui.Show(hasProjects.Get, func() {
			ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Gap(14), style.Padding(20, 28, 24, 28)).Children(func() {
				a.projectRows()
			})
		}, func() {
			a.projectsEmpty()
		})
	})
}

// projectsAddButton groups the project-creation and folder-adding actions into
// a single primary menu button so the Projects header stays uncluttered. When
// only ChooseFolder is wired (e.g. minimal harnesses), it falls back to addButton.
func (a *App) projectsAddButton() {
	if a.BuildPlan == nil {
		a.addButton()
		return
	}
	trigger := ui.PrimaryButton("").Key("projects-add-menu").Label(locales.ProjectsAddMenu()).Style(style.Height(controlHeight)).Children(func() {
		ui.Icon(Icon("plus")).Style(style.Width(14), style.Height(14))
		ui.Text(locales.ProjectsAddMenu()).Style(style.SingleLine(true))
		ui.Icon(Icon("chevron-down")).Style(style.Width(13), style.Height(13))
	})
	rowMenu(trigger, func(m *ui.Menu) {
		if a.ChooseFolder != nil {
			m.Item(locales.AddFolder()).Icon(menuIcon("folder-open")).OnClick(func() {
				a.ChooseFolder()
			})
		}
		m.Item(locales.ProjectCreateButton()).Icon(menuIcon("sparkles")).OnClick(func() {
			a.openCreateProjectDialog()
		})
		m.Item(locales.GitCloneButton()).Icon(menuIcon("git-branch")).OnClick(func() {
			a.openCloneDialog()
		})
	})
}

// addButton asks for a folder to add, when the app can.
func (a *App) addButton() {
	if a.ChooseFolder == nil {
		return
	}
	ui.PrimaryButton("").Label(locales.AddFolder()).Style(style.Height(controlHeight)).OnClick(a.ChooseFolder).Children(func() {
		ui.Icon(Icon("plus")).Style(style.Width(14), style.Height(14))
		ui.Text(locales.AddFolder()).Style(style.SingleLine(true))
	})
}

// findProjectsButton scans the usual code folders for projects, when the app can.
func (a *App) findProjectsButton() {
	if a.FindProjects == nil {
		return
	}
	ui.Button("").Key("find-projects").Label(locales.FindProjects()).Style(style.Height(controlHeight)).OnClick(a.FindProjects).Children(func() {
		ui.Icon(Icon("search")).Style(style.Width(14), style.Height(14), style.TextColor(style.Palette.TextMuted))
		ui.Text(locales.FindProjects()).Style(style.SingleLine(true))
	})
}

// projectsEmpty is the page before any project is added.
func (a *App) projectsEmpty() {
	ui.Column().Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center), style.Gap(10), style.Padding(0, 28)).Children(func() {
		ui.Icon(Icon("folder-git-2")).Style(style.Width(28), style.Height(28), style.TextColor(pal.TextFaint))
		ui.Text(locales.NoProjectsYet()).Style(style.TextColor(style.Palette.TextMuted), style.TextAlign(style.Center))
		ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
			a.addButton()
			a.createProjectButton()
			a.cloneProjectButton()
			a.findProjectsButton()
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
func (a *App) projectRows() {
	tabSig := ui.NewSignal(a.projectsTab)
	filterSig := ui.NewSignal(a.projectFilter)
	ui.Watch(a.readGeneral, func(_, _ uint64) {
		tabSig.Set(a.projectsTab)
		filterSig.Set(a.projectFilter)
	})

	isNarrow := narrowReader()
	searchW := func() float32 {
		if isNarrow() {
			return 240
		}
		return 290
	}
	projW := func() float32 {
		if isNarrow() {
			return 156
		}
		return 196
	}
	gitW := func() float32 {
		if isNarrow() {
			return 108
		}
		return 126
	}
	stateW := func() float32 {
		if isNarrow() {
			return 140
		}
		return 192
	}
	actionsW := func() float32 {
		if isNarrow() {
			return 98
		}
		return 124
	}

	type tabCounts struct {
		all       int
		running   int
		attention int
	}
	countsMemo := ui.NewMemo(func() tabCounts {
		a.readSnap()
		a.readGeneral()
		a.readDocker()
		a.readKube()
		lines := a.nodeLines()
		res := tabCounts{all: len(a.Projects)}
		for _, p := range a.Projects {
			st := projects.Resolve(p, a.Snapshot, lines)
			problem := projectProblem(st)
			if problem != "" || len(p.Errs) > 0 || projectHasEnvIssues(p) {
				res.attention++
			}
			if running, _ := a.projectLiveBadge(p); running {
				res.running++
			}
		}
		return res
	})

	ui.Row().Style(style.Gap(12), style.Align(style.Center), style.NoShrink(true)).Children(func() {
		ui.DynamicOn(countsMemo.Get, func(cnt tabCounts) {
			segments("project-tabs", tabSig, []segment{
				{locales.TabAll(), strconv.Itoa(cnt.all)},
				{locales.ProjectsFilterRunning(), strconv.Itoa(cnt.running)},
				{locales.ProjectsFilterAttention(), strconv.Itoa(cnt.attention)},
			}).OnChange(func() {
				a.projectsTab = tabSig.Peek()
				a.Notify()
			})
		})
		ui.Box().Style(style.Grow(1))
		ui.SearchField(filterSig).
			Placeholder(locales.ProjectsSearchPlaceholder()).
			Key("project-filter").
			Ref(&a.filterField).
			Style(style.Height(controlHeight), style.Width(searchW)).
			OnChange(func() {
				a.projectFilter = filterSig.Peek()
				a.Notify()
			})
	})

	header := func() {
		ui.Row().Style(style.Gap(12), style.Padding(9, 16), style.Background(style.Palette.Background), style.BorderColor(pal.Line), style.BorderWidth(0, 0, 1, 0)).Children(func() {
			head := func(title string) ui.Element {
				return ui.Text(title).Style(style.FontSize(11.5), style.FontWeight(600), style.TextColor(pal.TextFaint), style.SingleLine(true))
			}
			head(locales.ColumnProject()).Style(style.Width(projW), style.NoShrink(true))
			head(locales.ProjectsColumnGit()).Style(style.Width(gitW), style.NoShrink(true))
			head(locales.ColumnProjectTools()).Style(style.Grow(1), style.MinWidth(0))
			head(locales.ColumnState()).Style(style.Width(stateW), style.NoShrink(true))
			ui.Box().Style(style.Width(actionsW), style.NoShrink(true))
		})
	}

	scrollIsland("projects-table-scroll", header, func() {
		ui.Dynamic(func() {
			a.readSnap()
			a.readGeneral()
			a.readDocker()
			a.readKube()
			tab := tabSig.Get()
			q := strings.ToLower(strings.TrimSpace(filterSig.Get()))
			compact := isNarrow()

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
			for _, p := range a.Projects {
				st := projects.Resolve(p, a.Snapshot, lines)
				problem := projectProblem(st)
				issueCount := projectEnvIssueCount(p, st)
				needsAttention := problem != "" || len(p.Errs) > 0 || projectHasEnvIssues(p)
				running, runLabel := a.projectLiveBadge(p)
				if tab == 1 && !running {
					continue
				}
				if tab == 2 && !needsAttention {
					continue
				}
				if q != "" && !projectMatches(p, st, q) {
					continue
				}
				rows = append(rows, row{
					p: p, statuses: st, problem: problem,
					running: running, runLabel: runLabel,
					attention: needsAttention, issueCount: issueCount,
				})
			}

			canComposePlan := a.canPlanDocker() && a.dockerAnswers()
			if len(rows) == 0 {
				cardNote(locales.NoProjectsMatch())
			}
			for _, r := range rows {
				item := r
				dir := item.p.Dir
				stacks := composeProjects(item.p)
				menu := func(m *ui.Menu) { a.projectItems(m, dir, true) }
				e := ui.ButtonBase().Key("project:"+dir).Style(
					style.Gap(12), style.Padding(10, 16), style.Align(style.Center),
					style.BorderColor(pal.Line), style.BorderWidth(0, 0, 1, 0),
					style.Hover(style.Background(pal.RowHover)),
					colorFade,
				).Label(filepath.Base(dir)).OnClick(func() {
					a.Go(projectPath(dir))
				})
				contextMenu(e, menu)
				e.Children(func() {
					// Project name + path
					ui.Row().Style(style.Width(projW), style.NoShrink(true), style.Gap(10), style.Align(style.Center)).Children(func() {
						folderTile(28)
						ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(1)).Children(func() {
							ui.Text(filepath.Base(item.p.Dir)).Style(style.FontSize(13.5), style.FontWeight(500), style.SingleLine(true))
							clipped(tilde(item.p.Dir, a.Home)).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint))
						})
					})

					// Git branch + ahead/behind/dirty + activity time
					ui.Column().Style(style.Width(gitW), style.NoShrink(true), style.Gap(2)).Children(func() {
						if g := item.p.Git; g != nil && g.Branch != "" {
							ui.Row().Style(style.Gap(4), style.Align(style.Center)).Children(func() {
								ui.Icon(Icon("git-branch")).Style(style.Width(11), style.Height(11), style.NoShrink(true), style.TextColor(pal.TextFaint))
								clipped(g.Branch).Style(style.Font(FontMono), style.FontSize(11.5), style.FontWeight(500))
								if g.Behind > 0 {
									ui.Text("↓"+strconv.Itoa(g.Behind)).Style(style.Font(FontMono), style.FontSize(10.5), style.TextColor(Accent), style.NoShrink(true), style.SingleLine(true))
								}
								if g.Ahead > 0 {
									ui.Text("↑"+strconv.Itoa(g.Ahead)).Style(style.Font(FontMono), style.FontSize(10.5), style.TextColor(pal.SuccessText), style.NoShrink(true), style.SingleLine(true))
								}
							})
							var meta []string
							if g.Dirty {
								meta = append(meta, locales.ProjectGitDirty(g.Modified))
							}
							if !g.LastCommitAt.IsZero() {
								meta = append(meta, ago(g.LastCommitAt))
							} else if !item.p.Changed.IsZero() {
								meta = append(meta, ago(item.p.Changed))
							}
							if len(meta) > 0 {
								col := pal.TextFaint
								if g.Dirty {
									col = pal.WarningText
								}
								clipped(strings.Join(meta, " · ")).Style(style.FontSize(11), style.TextColor(col))
							}
						} else {
							ui.Text("—").Style(style.FontSize(11.5), style.TextColor(pal.TextFaint), style.SingleLine(true))
							if !item.p.Changed.IsZero() {
								clipped(ago(item.p.Changed)).Style(style.FontSize(11), style.TextColor(pal.TextFaint))
							}
						}
					})

					// Stack tags (compact cap at 4 + overflow)
					ui.Row().Style(style.Grow(1), style.MinWidth(0), style.Gap(5), style.Wrap(true), style.Align(style.Center)).Children(func() {
						shown := item.statuses
						if len(shown) > 4 {
							shown = shown[:4]
						}
						for _, st := range shown {
							toolTag(st)
						}
						if more := len(item.statuses) - len(shown); more > 0 {
							ui.Textf("+%d", more).Style(style.Font(FontMono), style.FontSize(10.5), style.TextColor(pal.TextFaint), style.SingleLine(true))
						}
						if len(stacks) > 0 && len(item.statuses) == 0 {
							ui.Text("Compose").Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.MonoText), style.SingleLine(true), style.Padding(2, 6), style.Radius(5), style.Background(pal.Subtle), style.BorderWidth(1), style.BorderColor(pal.Line))
						}
					})

					// Live status + attention indicator
					ws, hasWS := a.ProjectWorkspace(item.p.Dir)
					wsConfigured := hasWS && !ws.Empty()
					wsActive := wsConfigured && a.workspaceActive(item.p)
					ui.Row().Style(style.Width(stateW), style.NoShrink(true), style.Gap(6), style.Align(style.Center)).Children(func() {
						if wsActive {
							done, total := a.workspaceProgress(item.p, ws)
							chip(style.Palette.Success, pal.SuccessSoft, pal.SuccessText, locales.WorkspaceBadgeActive(done, total))
							if item.attention {
								ui.Icon(Icon("triangle-alert")).Style(style.Width(13), style.Height(13), style.NoShrink(true), style.TextColor(style.Palette.Warning)).
									Tooltip(locales.ProjectEnvStripIssues(item.issueCount))
							}
						} else if item.running {
							chip(style.Palette.Success, pal.SuccessSoft, pal.SuccessText, item.runLabel)
							if item.attention {
								ui.Icon(Icon("triangle-alert")).Style(style.Width(13), style.Height(13), style.NoShrink(true), style.TextColor(style.Palette.Warning)).
									Tooltip(locales.ProjectEnvStripIssues(item.issueCount))
							}
						} else if item.problem != "" {
							projectChip(item.p, item.statuses, item.problem)
						} else if projectHasEnvIssues(item.p) {
							chip(style.Palette.Warning, pal.WarningSoft, pal.WarningText, ".env")
						} else {
							projectChip(item.p, item.statuses, item.problem)
						}
					})

					// Aligned quick actions: Start/Stop (Workspace or Compose), Editor, Terminal, More, Chevron
					ui.Row().Style(style.Width(actionsW), style.NoShrink(true), style.Gap(6), style.Align(style.Center), style.Justify(style.End)).Children(func() {
						ui.Row().Style(style.Gap(2), style.Align(style.Center), style.NoShrink(true)).Children(func() {
							if wsConfigured {
								wsState := a.workspaceRunState(item.p.Dir)
								busy := wsState.Phase == ops.WorkspaceStarting || wsState.Phase == ops.WorkspaceStopping
								if wsActive {
									tip := locales.WorkspaceStopSteps(ws.StepCount())
									if wsState.Phase == ops.WorkspaceStarting {
										tip = locales.WorkspaceStarting()
									}
									iconButton("square", tip).Disabled(busy).OnClick(func() {
										a.triggerWorkspaceToggle(item.p)
									})
								} else {
									tip := locales.WorkspaceStartSteps(ws.StepCount())
									if wsState.Phase == ops.WorkspaceStopping {
										tip = locales.WorkspaceStopping()
									}
									iconButton("play", tip).Disabled(busy).OnClick(func() {
										a.triggerWorkspaceToggle(item.p)
									})
								}
							} else if canComposePlan && len(stacks) > 0 {
								allCts := a.projectAllComposeContainers(item.p)
								proj := resolvedComposeProject(stacks[0], allCts)
								composeRunning := slices.ContainsFunc(allCts, func(ct inventory.DockerPortContainer) bool {
									return ct.Status == "" || ct.Status == "running"
								})
								if composeRunning {
									iconButton("square", ops.DockerStop.Label()+"…").OnClick(func() {
										a.planDockerCompose(proj, ops.DockerStop)
									})
								} else {
									iconButton("play", ops.DockerUp.Label()+"…").OnClick(func() {
										a.planDockerCompose(proj, ops.DockerUp)
									})
								}
							}
							if a.canOpenFile() {
								iconButton("external-link", locales.OpenInEditor()).OnClick(func() {
									a.openFile(dir)
								})
							}
							if a.OpenTerminalInDir != nil && !compact {
								iconButton("terminal", locales.ProjectOpenTerminal()).OnClick(func() {
									a.OpenTerminalInDir(dir, func(err error) {
										if err != nil {
											a.planErr = err.Error()
											a.Notify()
										}
									})
								})
							}
							rowMenu(iconButton("ellipsis", locales.MoreActions()), menu)
						})
						ui.Icon(Icon("chevron-right")).Style(style.Width(14), style.Height(14), style.NoShrink(true), style.TextColor(pal.TextFaint))
					})
				})
			}
		})
	}, nil)
}

// toolTag is a tool a project needs, as "node 22", in a mono badge.
func toolTag(st projects.Status) {
	text := st.Tool
	if w := statusWant(st); w != "" {
		text += " " + w
	}
	ui.Text(text).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.MonoText), style.SingleLine(true), style.Padding(2, 6), style.Radius(5), style.Background(pal.Subtle), style.BorderWidth(1), style.BorderColor(pal.Line))
}

// projectChip is a project's state: its first problem, files it could
// not read, no versions when its files name none, not checked when the
// scan checks none of its tools, or else ready.
func projectChip(p projects.Project, statuses []projects.Status, problem string) {
	switch {
	case problem != "":
		chip(style.Palette.Warning, pal.WarningSoft, pal.WarningText, problem)
	case len(p.Errs) > 0:
		chip(style.Palette.Warning, pal.WarningSoft, pal.WarningText, locales.ChipReadFailed())
	case len(statuses) == 0:
		chip(pal.TextFaint, pal.Muted, style.Palette.TextMuted, locales.ChipNoVersions())
	case !anyChecked(statuses):
		chip(pal.TextFaint, pal.Muted, style.Palette.TextMuted, locales.ChipNotChecked())
	default:
		chip(style.Palette.Success, pal.SuccessSoft, pal.SuccessText, locales.ChipReady())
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

func (a *App) project(dir string) {
	initIdx := findProjectIndex(a.Projects, dir)
	canonicalDir := dir
	if initIdx >= 0 {
		canonicalDir = a.Projects[initIdx].Dir
	}
	if a.projectTabDir != canonicalDir {
		a.projectTab = 0
		a.projectTabDir = canonicalDir
		a.scriptLogsKey = ""
	}

	tabSig := boundSignal(func() int {
		a.readGeneral()
		return a.projectTab
	}, func(v int) {
		a.projectTab = v
		a.Notify()
	})

	resolveProject := func() (projects.Project, []projects.Status, bool) {
		idx := findProjectIndex(a.Projects, canonicalDir)
		if idx < 0 {
			return projects.Project{}, nil, false
		}
		p := a.Projects[idx]
		statuses := projects.Resolve(p, a.Snapshot, a.nodeLines())
		return p, statuses, true
	}

	hasProject := ui.NewMemo(func() bool {
		a.readSnap()
		a.readGeneral()
		return findProjectIndex(a.Projects, canonicalDir) >= 0
	})

	name := filepath.Base(canonicalDir)
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
		a.headerWith(name, tilde(canonicalDir, a.Home), headerExtras{
			rootIcon:    "lucide/folder-git-2",
			rootLabel:   projectsPage.title(),
			rootTooltip: locales.BackToProjects(),
			rootClick:   func() { a.Go(projectsPage.path) },
			after: func() {
				ui.Dynamic(func() {
					a.readSnap()
					a.readGeneral()
					a.readOps()
					p, statuses, ok := resolveProject()
					if ok && projectNeedsPrepare(p, statuses) {
						ui.PrimaryButton(locales.PrepareButton()).Key("prepare-project").Style(style.Height(controlHeight)).
							Disabled(a.Snapshot == nil || a.BuildPlan == nil || a.preparing != nil).
							OnClick(func() { a.prepareProject(canonicalDir) })
					}
				})
			},
			before: func() {
				ui.Dynamic(func() {
					a.readSnap()
					p, _, ok := resolveProject()
					if ok {
						a.projectHeaderActions(p)
						a.projectMenu(canonicalDir)
					}
				})
			},
		})

		ui.Show(hasProject.Get, func() {
			p0, _, ok := resolveProject()
			if !ok {
				return
			}
			a.kubeLinkView()
			a.kubeApplyView()
			a.kindDialog()
			a.canvasScroll("project-detail-scroll", func() {
				ui.Column().Style(style.Gap(16), style.Padding(20, 28, 24, 28)).Children(func() {
					a.projectHero(canonicalDir)
					a.projectTabs(canonicalDir, tabSig)

					type tabRenderKey struct {
						tab     int
						snapRev uint64
					}
					ui.DynamicOn(func() tabRenderKey {
						snapRev := a.readSnap()
						tab := tabSig.Get()
						p, _, ok := resolveProject()
						if ok {
							_, hasForge := a.projectForgeMatch(p)
							maxTab := 3
							if hasForge {
								maxTab = 4
							}
							if tab > maxTab {
								tab = 0
							}
						}
						return tabRenderKey{tab: tab, snapRev: snapRev}
					}, func(k tabRenderKey) {
						p, statuses, ok := resolveProject()
						if !ok {
							return
						}
						forgeMatch, hasForge := a.projectForgeMatch(p)
						switch k.tab {
						case 1:
							a.projectEnvironmentTab(p, statuses)
						case 2:
							a.projectWorktreesTab(p)
						case 3:
							a.projectAITab(p)
						case 4:
							if hasForge {
								a.projectForgeTab(p, forgeMatch)
							} else {
								a.projectRunTab(p)
							}
						default:
							a.projectRunTab(p)
						}
					})
				})
			})
			a.projectLogsDrawer(p0)
			a.projectTerminalDrawer()
		}, func() {
			ui.Column().Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center), style.Gap(8)).Children(func() {
				ui.Text(locales.ProjectNotAdded()).Style(style.TextColor(style.Palette.TextMuted))
			})
		})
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
func (a *App) projectDatabasesCard(p projects.Project) {
	if len(p.Databases) == 0 {
		return
	}
	ui.Dynamic(func() {
		a.readSnap()
		a.readGeneral()

		servers := inventory.DatabaseServers(a.Snapshot)
		var listeners []inventory.DatabaseListener
		if a.Snapshot != nil {
			if st, ok := a.Snapshot.Tool("databases"); ok && st.Databases != nil {
				listeners = st.Databases.Listeners
			}
		}
		conflictPorts := map[string]bool{}
		for _, is := range a.issues() {
			if is.Kind == issues.DatabasePortConflict && is.Project == p.Dir {
				for _, d := range is.Dirs {
					conflictPorts[d] = true
				}
			}
		}
		ui.Column().Key("project-databases-section").Style(style.Gap(6)).Children(func() {
			ui.Row().Style(style.Gap(8), style.Padding(0, 4), style.Align(style.Center)).Children(func() {
				ui.Text(locales.ProjectDatabasesTitle()).Style(style.FontSize(13.5), style.FontWeight(600), style.TextColor(style.Palette.Text), style.SingleLine(true), style.NoShrink(true))
				clipped("compose · .env").Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint), style.Shrink(1))
				ui.Box().Style(style.Grow(1), style.MinWidth(0), style.Height(1))
				pageLinkAction("project-db-open-all", locales.OpenDatabases(), func() {
					a.Go("/tools/databases")
				})
			})
			ui.Column().Key("project-databases-card").Style(style.Radius(12), style.Overflow(style.Clip), style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(pal.Divider)).Children(func() {
				ui.Column().Style(style.Margin(-1, 0, 0, 0)).Children(func() {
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
						dbRef := ref
						listRow(title, false, caption, func() {
							switch {
							case busyPort != "":
								chip(style.Palette.Warning, pal.WarningSoft, pal.WarningText, locales.ProjectDatabasePortBusy(busyPort))
								port := busyPort
								ui.Button(locales.ProjectDatabaseViewPort(port)).Key("project-db-port:" + key).Style(style.Height(rowControlHeight)).OnClick(func() {
									a.Go(portsPathWithFilter(port))
								})
							case running:
								chip(style.Palette.Success, pal.SuccessSoft, pal.SuccessText, locales.DatabaseRunning())
							case knownStopped:
								chip(pal.TextFaint, pal.Muted, style.Palette.TextMuted, locales.DatabaseStopped())
								if plan, canStart := a.projectDatabaseStartPlan(dbRef, servers); canStart {
									ui.Button(locales.ServiceStart()).Key("project-db-start:" + key).Style(style.Height(rowControlHeight)).OnClick(func() {
										a.Propose(plan)
									})
								}
							}
						})
					}
				})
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
func (a *App) projectMenu(dir string) {
	btn := ui.Button("").Key("project-menu").Style(style.Width(controlHeight), style.Height(controlHeight), style.Padding(0)).Label(locales.MoreActions())
	btn.Children(func() {
		ui.Icon(Icon("ellipsis")).Style(style.Width(14), style.Height(14), style.TextColor(style.Palette.TextMuted))
	})
	rowMenu(btn, func(m *ui.Menu) {
		includePrepare := false
		if idx := findProjectIndex(a.Projects, dir); idx >= 0 {
			p := a.Projects[idx]
			statuses := projects.Resolve(p, a.Snapshot, a.nodeLines())
			includePrepare = !projectNeedsPrepare(p, statuses)
		}
		if includePrepare && a.Snapshot != nil && a.BuildPlan != nil && a.preparing == nil {
			m.Item(locales.PrepareButton()).Icon(menuIcon("refresh-cw")).OnClick(func() {
				a.prepareProject(dir)
			})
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
		m.Item(locales.OpenProject()).Icon(menuIcon("arrow-up-right")).OnClick(func() {
			a.Go(projectPath(dir))
		})
	}
	if proj, ok := a.projectByDir(dir); ok {
		hasTop = true
		m.Item(locales.WorkspaceConfigureMenu()).Icon(menuIcon("sliders-horizontal")).OnClick(func() {
			a.openWorkspaceDialog(proj)
		})
	}
	if a.Shell != nil {
		hasTop = true
		m.Item(showInFolder()).Icon(menuIcon("folder-open")).OnClick(func() {
			a.Shell.ShowItemInFolder(dir)
		})
	}
	if a.RemoveProject == nil {
		return
	}
	if hasTop {
		m.Separator()
	}
	dangerItem(m.Item(locales.RemoveFromList()).Icon(menuIcon("trash-2"))).OnClick(func() {
		a.RemoveProject(dir)
		if a.router.Path() != projectsPage.path {
			a.router.Replace(projectsPage.path)
			a.NotifyNav()
		}
	})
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
		pinPlan := plan
		m.Item(locales.PinMenu(t.Title, t.Version)).Icon(menuIcon("star")).OnClick(func() {
			if a.BuildPlan != nil && slices.ContainsFunc(pinPlan.Steps, func(s ops.Step) bool {
				return len(s.Argv) > 0 && s.Argv[0] == "mise"
			}) {
				base := pinPlan
				a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
					mise, err := ops.SetUpMise(env)
					if err != nil {
						return ops.Plan{}, err
					}
					return ops.WithMise(base, mise), nil
				}, a.proposeOrSay)
			} else {
				a.Propose(pinPlan)
			}
		})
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
func (a *App) projectHero(canonicalDir string) {
	c := ui.Current()
	ui.Dynamic(func() {
		a.readSnap()
		a.readGeneral()
		a.readDocker()
		a.readKube()

		idx := findProjectIndex(a.Projects, canonicalDir)
		if idx < 0 {
			return
		}
		p := a.Projects[idx]
		statuses := projects.Resolve(p, a.Snapshot, a.nodeLines())
		running, runLabel := a.projectLiveBadge(p)
		envIssues := projectEnvIssueCount(p, statuses)

		ui.Row().Style(style.Gap(14), style.Align(style.Center), style.Wrap(true)).Children(func() {
			entityTile(projectStackIcon(p, statuses), 42)
			ui.Column().Style(style.Grow(1), style.MinWidth(220), style.Gap(3)).Children(func() {
				ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Wrap(true)).Children(func() {
					ui.Text(filepath.Base(p.Dir)).Style(style.FontSize(20), style.FontWeight(600), style.SingleLine(true))
					if running {
						chip(style.Palette.Success, pal.SuccessSoft, pal.SuccessText, runLabel)
					}
					if envIssues > 0 {
						label := locales.ChipIssues(envIssues)
						b := ui.ButtonBase().Key("project-env-issues").Style(
							style.Direction(style.Horizontal), style.Gap(4), style.Padding(3, 8), style.Radius(10),
							style.Align(style.Center), style.Background(pal.WarningSoft),
							style.Hover(style.Background(style.Palette.Warning.Alpha(0.22))),
							colorFade,
						).Label(label).Tooltip(locales.ProjectEnvStripIssues(envIssues)).
							OnClick(func() {
								a.projectTab = 1
								a.Notify()
							})
						b.Children(func() {
							ui.Icon(Icon("triangle-alert")).Style(style.Width(12), style.Height(12), style.NoShrink(true), style.TextColor(style.Palette.Warning))
							ui.Text(label).Style(style.FontSize(11.5), style.FontWeight(500), style.TextColor(pal.WarningText), style.SingleLine(true))
							ui.Icon(Icon("chevron-right")).Style(style.Width(11), style.Height(11), style.NoShrink(true), style.TextColor(pal.WarningText))
						})
					} else if !running && anyChecked(statuses) {
						chip(style.Palette.Success, pal.SuccessSoft, pal.SuccessText, locales.ChipReady())
					}
				})
				ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Wrap(true)).Children(func() {
					if g := p.Git; g != nil && g.Remote != "" {
						if g.RemoteURL != "" {
							remoteURL := g.RemoteURL
							btn := ui.ButtonBase().Key("project-git-remote").Style(
								style.Direction(style.Horizontal), style.Gap(4), style.Padding(1, 0), style.Radius(5),
								style.Align(style.Center), style.NoShrink(true),
								style.Hover(style.Background(pal.Subtle)), colorFade,
							).Label(g.Remote).Tooltip(locales.ProjectGitOpenRemote()).
								OnClick(func() { c.OpenURL(remoteURL) })
							btn.Children(func() {
								ui.Text(g.Remote).Style(style.Font(FontMono), style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
								ui.Icon(Icon("external-link")).Style(style.Width(11), style.Height(11), style.TextColor(pal.TextFaint))
							})
						} else {
							ui.Text(g.Remote).Style(style.Font(FontMono), style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
						}
					} else {
						ui.Text(tilde(p.Dir, a.Home)).Style(style.Font(FontMono), style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
					}
					if g := p.Git; g != nil && g.LastCommit != "" {
						commit := g.LastCommit
						if !g.LastCommitAt.IsZero() {
							commit = locales.ProjectCommitAgo(ago(g.LastCommitAt), g.LastCommit)
						}
						clipped("· "+commit).Style(style.FontSize(11.5), style.TextColor(pal.TextFaint), style.Shrink(1))
					}
				})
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
func (a *App) requirementTable(p projects.Project, statuses []projects.Status) {
	hasCompose := len(composeProjects(p)) > 0
	hasInstall := false
	for _, st := range statuses {
		if _, _, ok := a.projectInstallAction(st, a.proposeOrSay); ok {
			hasInstall = true
			break
		}
	}
	isNarrow := narrowReader()
	statusW := func() float32 {
		if isNarrow() {
			return 112
		}
		return 138
	}
	ui.Column().Style(style.Radius(12), style.Overflow(style.Clip), style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(pal.Divider)).Children(func() {
		ui.Row().Style(style.Gap(12), style.Padding(9, 16)).Children(func() {
			ui.Text(locales.ColumnTool()).Style(style.FontSize(11.5), style.FontWeight(600), style.TextColor(pal.TextFaint), style.Grow(columnGrow[0]), style.Basis(0), style.MinWidth(0), style.SingleLine(true))
			ui.Text(locales.KubeClusterStatus()).Style(style.FontSize(11.5), style.FontWeight(600), style.TextColor(pal.TextFaint), style.Width(statusW), style.NoShrink(true), style.SingleLine(true))
			for i, h := range []string{locales.ColumnNeeded(), locales.ColumnInstalled(), locales.ColumnRunsHere()} {
				ui.Text(h).Style(style.FontSize(11.5), style.FontWeight(600), style.TextColor(pal.TextFaint), style.Grow(columnGrow[i+1]), style.Basis(0), style.MinWidth(0), style.SingleLine(true))
			}
			if hasInstall {
				ui.Box().Style(style.Width(116), style.NoShrink(true))
			}
		})
		for _, status := range statuses {
			st := status
			dest := projectToolPath(st.Tool)
			row := ui.ButtonBase().Key("req:"+st.Tool).Style(
				style.Gap(12), style.Padding(12, 16), style.Align(style.Center),
				style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0),
				style.Hover(style.Background(pal.RowHover)),
				colorFade,
			).Label(toolTitle(st.Tool)).OnClick(func() {
				if dest != "" {
					a.Go(dest)
				}
			})
			row.Children(func() {
				ui.Row().Style(style.Grow(columnGrow[0]), style.Basis(0), style.MinWidth(0), style.Gap(10), style.Align(style.Center)).Children(func() {
					iconOrLogo(toolIcon(st.Tool), 16, style.Palette.TextMuted)
					ui.Text(toolTitle(st.Tool)).Style(style.FontSize(13.5), style.SingleLine(true))
				})
				ui.Column().Style(style.Width(statusW), style.NoShrink(true), style.Gap(3), style.Align(style.Start)).Children(func() {
					switch {
					case !st.Checked:
						chip(pal.TextFaint, pal.Muted, style.Palette.TextMuted, locales.ChipNotChecked())
					case statusProblem(st) == "":
						chip(style.Palette.Success, pal.SuccessSoft, pal.SuccessText, locales.ChipReady())
					case hasCompose && isContainerizedRuntime(st.Tool):
						chip(pal.Info, pal.InfoSoft, pal.InfoText, locales.ProjectInContainerHint())
					default:
						chip(style.Palette.Warning, pal.WarningSoft, pal.WarningText, locales.ChipNotReady())
					}
				})
				want := statusWants(st)
				if want == "" {
					want = locales.AnyVersion()
				}
				cell(columnGrow[1], want, checkSources(st), pal.TextFaint)
				installed, caption, warn := installedCell(st)
				color := pal.TextFaint
				if warn {
					color = pal.WarningText
				}
				cell(columnGrow[2], installed, caption, color)
				run, runCaption := "—", locales.NotInPath()
				switch {
				case !st.Checked:
					runCaption = ""
				case st.Downloads:
					run, runCaption = copyVersion(*st.Terminal), locales.CorepackDownloads()
				case st.Terminal != nil:
					run, runCaption = copyVersion(*st.Terminal), sourceName(st.Terminal.Source)
				}
				cell(columnGrow[3], run, runCaption, pal.TextFaint)
				if hasInstall {
					ui.Row().Style(style.Width(116), style.NoShrink(true), style.Justify(style.End)).Children(func() {
						if label, runInstall, install := a.projectInstallAction(st, a.proposeOrSay); install {
							ui.Button("").Key("install:"+st.Tool).Label(label).Style(style.Height(rowControlHeight), style.Padding(0, 10)).OnClick(runInstall).Children(func() {
								ui.Icon(Icon("download")).Style(style.Width(13), style.Height(13), style.TextColor(style.Palette.TextMuted))
								ui.Text(locales.Install()).Style(style.FontSize(12), style.SingleLine(true))
							})
						}
					})
				}
			})
		}
	})
}

// columnGrow are the shares of the requirement table's columns: the
// installed versions take the most.
var columnGrow = [4]float32{0.8, 1, 1.4, 1}

// cell is a table cell taking grow of the row: a value in mono over a
// caption in color.
func cell(grow float32, value, caption string, color style.Color) {
	ui.Column().Style(style.Grow(grow), style.Basis(0), style.MinWidth(0), style.Gap(2)).Children(func() {
		clipped(value).Style(style.Font(FontMono), style.FontSize(13))
		if caption != "" {
			clipped(caption).Style(style.FontSize(11.5), style.TextColor(color))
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
func (a *App) filesCard(p projects.Project) {
	listCard(locales.ProjectFiles(), locales.WhereVersionsFrom(), func() {
		if len(p.Files) == 0 && len(p.Errs) == 0 {
			cardNote(locales.NoProjectFiles())
		}
		for _, f := range p.Files {
			file := f
			var open func()
			if p.Dir != "" && a.canOpenFile() {
				full := filepath.Join(p.Dir, filepath.FromSlash(file))
				open = func() { a.openFile(full) }
			}
			fileRow(p, file, open)
		}
		for _, err := range p.Errs {
			ui.Text(err.Error()).Style(style.FontSize(12), style.TextColor(pal.WarningText), style.Padding(9, 14), style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0))
		}
	})
}

// addDialog shows the folder chosen to add: what was found in it, and the
// projects nested in it, each to add on its own.
func (a *App) addDialog() {
	openSig := ui.NewSignal(a.addOpen && a.adding != nil)
	ui.Watch(a.readGeneral, func(_, _ uint64) {
		openSig.Set(a.addOpen && a.adding != nil)
	})

	dialogBase(openSig, func(backdrop, panel ui.Element) {
		add := a.adding
		if add == nil {
			return
		}
		ui.OnCleanup(func() {
			a.addOpen = false
			if a.adding == add {
				a.adding = nil
			}
		})
		closeDlg := func() {
			a.addOpen = false
			if a.adding == add {
				a.adding = nil
			}
			a.Notify()
		}

		selectedCount := func() int {
			a.readGeneral()
			count := 1
			if add.container() {
				count = 0
			}
			for _, on := range add.on {
				if on {
					count++
				}
			}
			return count
		}

		styleDialogPanel(backdrop, panel, 520)
		ui.Column().Children(func() {
			title, note, where := locales.AddProjectTitle(), locales.AddProjectNote(), tilde(add.root.Dir, a.Home)
			if add.folders != nil {
				title, note = locales.FoundProjectsTitle(), locales.FoundProjectsNote()
				dirs := make([]string, len(add.folders))
				for i, d := range add.folders {
					dirs[i] = tilde(d, a.Home)
				}
				where = strings.Join(dirs, " · ")
			}
			dialogHeader(title, note, "add-project-x", closeDlg)
			ui.Row().Style(style.Gap(8), style.Padding(12, dialogPadX, 8, dialogPadX), style.Align(style.Center)).Children(func() {
				ui.Row().Style(style.Grow(1), style.MinWidth(0), style.Gap(8), style.Padding(6, 10), style.Radius(7), style.Align(style.Center), style.BorderWidth(1), style.BorderColor(pal.ControlBorder)).Children(func() {
					ui.Icon(Icon("folder-open")).Style(style.Width(14), style.Height(14), style.TextColor(style.Palette.TextMuted))
					clipped(where).Style(style.FontSize(12.5))
				})
				if a.ChooseFolder != nil {
					ui.Button(locales.OtherFolder()).Style(style.Height(controlHeight)).OnClick(a.ChooseFolder)
				}
			})
			ui.ScrollView().Style(style.MaxHeight(380)).Children(func() {
				if add.folders != nil {
					a.foundRows(add)
					return
				}
				dialogSection(locales.FoundInFolder())
				if len(add.root.Files) == 0 && len(add.root.AI) == 0 {
					cardNote(locales.NothingFound())
				}
				for _, f := range add.root.Files {
					fileRow(add.root, f, nil)
				}
				if len(add.root.AI) > 0 {
					listRow(strings.Join(add.root.AI, " · "), false, locales.ProjectAI(), func() {})
				}
				if len(add.nested) > 0 {
					dialogSection(locales.NestedProjects())
				}
				for i, p := range add.nested {
					idx := i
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
					onSig := ui.NewSignal(add.on[idx])
					listRow(filepath.ToSlash(rel), false, caption, func() {
						ui.Checkbox(onSig, "").Key("nested:" + p.Dir).Label(filepath.ToSlash(rel)).OnChange(func() {
							add.on[idx] = onSig.Peek()
							a.Notify()
						})
					})
				}
			})
			dialogFooter(func() {
				cancel := locales.Cancel()
				if add.folders != nil {
					cancel = locales.NotNow()
				}
				ui.Button(cancel).Style(style.Height(controlHeight)).OnClick(closeDlg)
				ui.PrimaryButton(func() string {
					return locales.AddProjects(selectedCount())
				}).Style(style.Height(controlHeight)).Disabled(func() bool {
					return selectedCount() == 0
				}).OnClick(func() {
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
					closeDlg()
				})
			})
		})
	})
}

// foundRows are the projects Hearth found by itself, by folder, each with
// a checkbox; the ones long unchanged say so.
func (a *App) foundRows(add *adding) {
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
		dialogSection(locales.FoundIn(tilde(folder, a.Home), len(rows)))
		for _, i := range rows {
			idx := i
			p := add.nested[idx]
			rel, _ := filepath.Rel(folder, p.Dir)
			caption := strings.Join(p.Files, " · ")
			if !add.on[idx] && !add.changed[idx].IsZero() {
				caption = locales.ProjectUnchanged()
			}
			onSig := ui.NewSignal(add.on[idx])
			listRow(filepath.ToSlash(rel), false, caption, func() {
				ui.Checkbox(onSig, "").Key("found:" + p.Dir).Label(filepath.ToSlash(rel)).OnChange(func() {
					add.on[idx] = onSig.Peek()
					a.Notify()
				})
			})
		}
	}
}

func dialogSection(title string) {
	ui.Text(title).Style(style.FontSize(11), style.FontWeight(500), style.TextColor(pal.TextFaint), style.Padding(14, 20, 6, 20), style.BorderColor(pal.Line), style.SingleLine(true), style.BorderWidth(1, 0, 0, 0))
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
func filePinPill(text string) {
	ui.Box().Style(style.Padding(2, 7), style.Radius(5), style.Background(pal.Subtle), style.BorderWidth(1), style.BorderColor(pal.Line)).Children(func() {
		ui.Text(text).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.MonoText), style.SingleLine(true))
	})
}

// fileRow is a project file: its name, the fields versions come from, and
// grouped requirement pills that wrap cleanly below the filename when needed
// so long requirement lists never compress the filename.
func fileRow(p projects.Project, file string, open func()) {
	keys, pills := fileRequirementSummary(p, file)
	ui.Column().Style(style.Gap(6), style.MinHeight(46), style.Padding(9, 12, 9, 14), style.Justify(style.Center), style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0)).Children(func() {
		ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(1)).Children(func() {
				tipIfTruncated(ui.Text(file).Style(style.FontSize(13), style.SingleLine(true)), file)
				if len(keys) > 0 {
					caption := strings.Join(keys, " · ")
					tipIfTruncated(ui.Text(caption).Style(style.FontSize(11.5), style.TextColor(pal.TextFaint), style.SingleLine(true)), caption)
				}
			})
			if open != nil {
				iconButton("external-link", locales.OpenInEditor()).OnClick(open)
			}
		})
		if len(pills) > 0 {
			ui.Row().Style(style.Gap(6), style.Wrap(true)).Children(func() {
				for _, pill := range pills {
					filePinPill(pill)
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
func folderTile(size float32) {
	bg, border := pal.Subtle, pal.Line
	if size >= 40 {
		bg, border = style.Palette.Background, pal.Divider
	}
	ui.Box().Style(style.Width(size), style.Height(size), style.NoShrink(true), style.Radius(size/4), style.Align(style.Center), style.Justify(style.Center), style.Background(bg), style.BorderWidth(1), style.BorderColor(border)).Children(func() {
		ui.Icon(Icon("folder-git-2")).Style(style.Width(size/2), style.Height(size/2), style.TextColor(style.Palette.TextMuted))
	})
}

var (
	segmentTrackStyle = style.Of(
		style.Height(controlHeight),
		style.Gap(2),
		style.Padding(2),
		style.Radius(8),
		style.Background(colorSegmentTrack),
	)

	segmentItemStyle = style.Of(
		style.Position(style.Relative),
		style.Height(controlHeight-4),
		style.Gap(5),
		style.Padding(0, 12),
		style.Radius(6),
		style.Align(style.Center),
		style.TextColor(style.Palette.TextMuted),
		style.Hover(style.TextColor(style.Palette.Text)),
		colorFade,
	)

	segmentPillStyle = style.Of(
		style.Radius(6),
		style.Background(colorSegmentPill),
		style.Shadow(style.BoxShadow{Y: 1, Blur: 2, Color: colorSegmentPillShadow}),
	)

	// pillTabRestStyle / pillTabActiveStyle unify solid-active capsule view tabs
	// and filter chips across Docker, Kubernetes, Databases, Forge, API, and Agents.
	pillTabRestStyle = style.Of(
		style.Direction(style.Horizontal),
		style.Height(controlHeight),
		style.Radius(999),
		style.Align(style.Center),
		style.NoShrink(true),
		style.BorderWidth(1),
		style.Background(style.Palette.Surface),
		style.BorderColor(pal.ControlBorder),
		style.Hover(style.Background(style.Palette.SurfaceHover)),
		colorFade,
	)

	pillTabActiveStyle = style.Of(
		style.Background(style.Palette.Text),
		style.BorderColor(style.Palette.Text),
		style.Hover(style.Background(style.Palette.Text), style.BorderColor(style.Palette.Text)),
	)
)

// segment is a tab of segments: its label and a count after it.
type segment struct{ label, count string }

// segments are tabs switching selected, as the Node.js page's.
func segments(key string, selected *ui.Signal[int], segs []segment) ui.Element {
	return segmentsWithWarn(key, selected, segs, -1)
}

// segmentsWithWarn renders segments, highlighting the count badge of warnIdx
// in warning color when warnIdx >= 0.
func segmentsWithWarn(key string, selected *ui.Signal[int], segs []segment, warnIdx int) ui.Element {
	var track ui.Element
	ui.Row().Children(func() {
		seg := ui.SegmentedBase(selected)
		track = seg.Group
		seg.Group.Key(key).Style(segmentTrackStyle).Children(func() {
			for i, item := range segs {
				idx := i
				active := func() bool { return selected.Get() == idx }
				seg.Segment().Style(
					segmentItemStyle,
					style.When(active, segmentPillStyle, style.TextColor(style.Palette.Text)),
				).Label(item.label).Children(func() {
					ui.Text(item.label).Style(style.FontWeight(500), style.SingleLine(true))
					if item.count != "" {
						cnt := ui.Text(item.count).Style(style.FontSize(11.5), style.TextColor(pal.TextFaint))
						if idx == warnIdx {
							cnt.Style(style.TextColor(pal.WarningText), style.FontWeight(600))
						}
					}
				})
			}
		})
	})
	return track
}
