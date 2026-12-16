package ui

import (
	"context"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/containerlog"
	"github.com/Blinks44/hearth/internal/docker"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/projects"
	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/locales"
)

type projectGitState struct {
	open      bool
	dir       string
	loading   bool
	busy      bool
	err       string
	query     string
	list      projects.GitBranchList
	loadedDir string
	gen       uint64
	opGen     uint64
}

type projectVolumesState struct {
	watching string
	target   docker.Target
	items    []docker.Resource
	err      error
	loaded   bool
	revision int
	stop     func()
}

func (s *projectVolumesState) stopWatch() {
	if s.stop != nil {
		s.stop()
	}
	s.watching, s.stop = "", nil
	s.revision++
}

func (a *App) syncProjectVolumes() {
	s := &a.projectVolumes
	stopIfWatching := func() {
		if s.watching != "" {
			s.stopWatch()
		}
	}
	if a.WindowHidden || a.router == nil || a.router.Path() != projectPage || a.projectTab != 1 ||
		a.WatchDockerResources == nil || !a.dockerAnswers() {
		stopIfWatching()
		return
	}
	dir := a.router.Query("dir")
	idx := slices.IndexFunc(a.Projects, func(p projects.Project) bool { return p.Dir == dir })
	if idx < 0 || len(composeProjects(a.Projects[idx])) == 0 {
		stopIfWatching()
		return
	}
	target, ok := a.selectedDockerTarget()
	if !ok {
		stopIfWatching()
		return
	}
	key := dir + "\x00" + target.Context + "\x00" + target.Endpoint
	if s.watching == key {
		return
	}
	s.stopWatch()
	s.watching = key
	s.target = target
	s.items, s.err, s.loaded = nil, nil, false
	rev := s.revision
	s.stop = a.WatchDockerResources(target, docker.VolumeResource, func(items []docker.Resource, err, _ error) {
		if s.revision != rev {
			return
		}
		s.err = err
		if err == nil {
			s.items = items
			s.loaded = true
		}
		a.NotifyDocker()
	})
}

func (a *App) loadProjectGitBranches(dir string) {
	g := &a.projectGit
	if a.ListProjectGitBranches == nil {
		return
	}
	g.gen++
	gen := g.gen
	g.dir = dir
	g.loading = true
	g.err = ""
	a.Notify()
	a.ListProjectGitBranches(dir, func(list projects.GitBranchList, err error) {
		if g.gen != gen {
			return
		}
		g.loading = false
		if err != nil {
			g.err = err.Error()
			a.Notify()
			return
		}
		g.list = list
		g.loadedDir = dir
		a.Notify()
	})
}

func (a *App) runOrPlanProjectGit(p projects.Project, req ops.GitOpRequest, dirty bool, modified int) {
	g := &a.projectGit
	// Fetch and UpdateDefault (when not on the default branch) never touch the working tree,
	// so they can always run directly. Switch and Pull on a dirty tree open a reviewable plan.
	needsConfirm := dirty && (req.Action == ops.GitActionSwitch || req.Action == ops.GitActionPull)
	if needsConfirm && a.BuildPlan != nil {
		title, why, actionLabel := projectGitPlanCopy(req)
		warn := locales.ProjectGitDirtyWarning(modified)
		g.open = false
		a.Notify()
		a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
			return ops.PlanProjectGit(projects.GitBinary(env), env, req, title, why, actionLabel, warn)
		}, a.proposeOrSay)
		return
	}
	if a.RunProjectGit == nil {
		return
	}
	g.opGen++
	opGen := g.opGen
	dir := p.Dir
	g.busy = true
	g.err = ""
	a.Notify()
	a.RunProjectGit(req, func(res ops.GitOpResult) {
		sameProject := g.opGen == opGen && g.dir == dir
		if sameProject {
			g.busy = false
			if !res.OK {
				g.err = res.ErrText
			}
		}
		if !res.OK {
			a.planErr = locales.ProjectGitFailed()
			a.Notify()
			return
		}
		a.notice = locales.ProjectGitDone()
		a.Notify()
		if sameProject {
			a.loadProjectGitBranches(dir)
		}
	})
}

func projectGitPlanCopy(req ops.GitOpRequest) (title, why, actionLabel string) {
	if req.Action == ops.GitActionPull {
		b := req.Branch
		if b == "" {
			b = "HEAD"
		}
		return locales.ProjectGitPullTitle(b), locales.ProjectGitPullWhy(), locales.ProjectGitPull()
	}
	return locales.ProjectGitSwitchTitle(req.Branch), locales.ProjectGitSwitchWhy(), locales.ProjectGitSwitchAction()
}

func (a *App) projectGitPill(p projects.Project) {
	if p.Git == nil || p.Git.Branch == "" {
		return
	}
	g := &a.projectGit
	if g.dir != p.Dir {
		g.gen++
		g.opGen++
		g.open = false
		g.loading = false
		g.busy = false
		g.query = ""
		g.err = ""
		g.loadedDir = ""
		g.list = projects.GitBranchList{}
		g.dir = p.Dir
	}
	canInteract := a.ListProjectGitBranches != nil || a.RunProjectGit != nil
	openSig := boundSignal(func() bool {
		a.readGeneral()
		return g.open && g.dir == p.Dir
	}, func(v bool) {
		g.open = v
		a.Notify()
	})

	isNarrow := narrowReader()
	branchMaxW := func() float32 {
		if isNarrow() {
			return 110
		}
		return 160
	}

	btn := ui.ButtonBase().Key("project-git-pill").Style(
		style.Direction(style.Horizontal), style.Height(controlHeight), style.Padding(0, 9), style.Gap(6),
		style.Radius(8), style.NoShrink(true), style.Align(style.Center),
		style.Background(style.Palette.Background),
		style.BorderWidth(1), style.BorderColor(pal.Line),
		style.Hover(style.Background(pal.Subtle)),
		colorFade,
	).Label(p.Git.Branch).Tooltip(gitBranchTooltip(p.Git)).Disabled(!canInteract).
		OnClick(func() {
			if !canInteract {
				return
			}
			g.open = !g.open
			a.Notify()
			if g.open {
				a.loadProjectGitBranches(p.Dir)
			}
		})
	btn.Children(func() {
		ui.Icon(Icon("git-branch")).Style(style.Width(12), style.Height(12), style.NoShrink(true), style.TextColor(style.Palette.TextMuted))
		clipped(p.Git.Branch).Style(style.Font(FontMono), style.FontSize(11.5), style.FontWeight(500), style.MaxWidth(branchMaxW))
		if p.Git.Behind > 0 {
			ui.Text("↓"+strconv.Itoa(p.Git.Behind)).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(Accent), style.SingleLine(true))
		}
		if p.Git.Ahead > 0 {
			ui.Text("↑"+strconv.Itoa(p.Git.Ahead)).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.SuccessText), style.SingleLine(true))
		}
		if p.Git.Dirty {
			ui.Box().Style(style.Width(6), style.Height(6), style.Radius(3), style.NoShrink(true), style.Background(style.Palette.Warning))
			ui.Text(locales.ProjectGitDirty(p.Git.Modified)).Style(style.FontSize(11), style.TextColor(pal.WarningText), style.SingleLine(true))
		} else {
			ui.Box().Style(style.Width(6), style.Height(6), style.Radius(3), style.NoShrink(true), style.Background(style.Palette.Success))
		}
		if canInteract {
			ui.Icon(Icon("chevron-down")).Style(style.Width(11), style.Height(11), style.NoShrink(true), style.TextColor(pal.TextFaint))
		}
	})

	if canInteract {
		a.projectGitPopover(p, btn, openSig)
	}
}

func gitBranchTooltip(g *projects.GitInfo) string {
	parts := []string{g.Branch}
	if g.Dirty {
		parts = append(parts, locales.ProjectGitDirty(g.Modified))
	} else {
		parts = append(parts, locales.ProjectGitClean())
	}
	if g.Upstream != "" {
		parts = append(parts, "→ "+g.Upstream)
	}
	if g.LastCommit != "" {
		parts = append(parts, g.LastCommit)
	}
	return strings.Join(parts, " · ")
}

func (a *App) projectGitPopover(p projects.Project, anchor ui.Element, openSig *ui.Signal[bool]) {
	g := &a.projectGit
	dirtyState := func() (bool, int) {
		dirty := p.Git != nil && p.Git.Dirty
		modified := 0
		if p.Git != nil {
			modified = p.Git.Modified
		}
		if g.loadedDir == p.Dir {
			dirty = g.list.Dirty
			modified = g.list.Modified
		}
		return dirty, modified
	}

	styledPopover(anchor, openSig, func() {
		querySig := boundSignal(func() string {
			a.readGeneral()
			return g.query
		}, func(v string) {
			g.query = v
			a.Notify()
		})

		ui.Column().Style(style.Width(348), style.Gap(10), style.Padding(12)).Children(func() {
			// Quick safe Git action buttons.
			ui.Dynamic(func() {
				a.readGeneral()
				dirty, modified := dirtyState()

				ui.Row().Style(style.Gap(6), style.Wrap(true), style.Align(style.Center)).Children(func() {
					fetchBtn := ui.Button("").Key("git-fetch").Style(style.Height(26), style.Padding(0, 9)).
						Label(locales.ProjectGitFetch()).Disabled(g.busy || a.RunProjectGit == nil).
						OnClick(func() {
							a.runOrPlanProjectGit(p, ops.GitOpRequest{Dir: p.Dir, Action: ops.GitActionFetch}, dirty, modified)
						})
					fetchBtn.Children(func() {
						ui.Row().Style(style.Gap(5), style.Align(style.Center)).Children(func() {
							spinIcon("refresh-cw", 12, style.Palette.TextMuted, g.busy)
							ui.Text(locales.ProjectGitFetch()).Style(style.FontSize(12), style.FontWeight(500), style.SingleLine(true))
						})
					})

					pullLabel := locales.ProjectGitPull()
					if p.Git != nil && p.Git.Behind > 0 {
						pullLabel += " ↓" + strconv.Itoa(p.Git.Behind)
					}
					pullBtn := ui.Button("").Key("git-pull").Style(style.Height(26), style.Padding(0, 9)).
						Label(pullLabel).Disabled(g.busy || a.RunProjectGit == nil || (p.Git != nil && p.Git.Detached)).
						OnClick(func() {
							branch := ""
							if p.Git != nil {
								branch = p.Git.Branch
							}
							a.runOrPlanProjectGit(p, ops.GitOpRequest{Dir: p.Dir, Action: ops.GitActionPull, Branch: branch}, dirty, modified)
						})
					pullBtn.Children(func() {
						ui.Row().Style(style.Gap(5), style.Align(style.Center)).Children(func() {
							ui.Icon(Icon("download")).Style(style.Width(12), style.Height(12), style.TextColor(style.Palette.TextMuted))
							ui.Text(pullLabel).Style(style.FontSize(12), style.FontWeight(500), style.SingleLine(true))
						})
					})

					defBranch := g.list.DefaultBranch
					if defBranch != "" && p.Git != nil && defBranch != p.Git.Branch {
						updLabel := locales.ProjectGitUpdateDefault(defBranch)
						if g.list.DefaultBehind > 0 {
							updLabel += " ↓" + strconv.Itoa(g.list.DefaultBehind)
						}
						updBtn := ui.Button("").Key("git-update-default").Style(style.Height(26), style.Padding(0, 9)).
							Label(updLabel).Disabled(g.busy || a.RunProjectGit == nil).
							OnClick(func() {
								a.runOrPlanProjectGit(p, ops.GitOpRequest{Dir: p.Dir, Action: ops.GitActionUpdateDefault, Branch: defBranch}, dirty, modified)
							})
						updBtn.Children(func() {
							ui.Text(updLabel).Style(style.FontSize(12), style.FontWeight(500), style.SingleLine(true))
						})
					}
				})

				if dirty {
					ui.Row().Style(style.Gap(7), style.Padding(7, 9), style.Radius(7), style.Background(pal.WarningSoft), style.Align(style.Start)).Children(func() {
						ui.Icon(Icon("triangle-alert")).Style(style.Width(13), style.Height(13), style.NoShrink(true), style.TextColor(style.Palette.Warning), style.Margin(1, 0, 0, 0))
						ui.Text(locales.ProjectGitDirtyWarning(modified)).Style(style.FontSize(11), style.TextColor(pal.WarningText), style.Grow(1), style.MinWidth(0))
					})
				}

				if g.err != "" {
					ui.Row().Style(style.Gap(7), style.Padding(7, 9), style.Radius(7), style.Background(pal.DangerSoft), style.Align(style.Start)).Children(func() {
						ui.Icon(Icon("circle-alert")).Style(style.Width(13), style.Height(13), style.NoShrink(true), style.TextColor(style.Palette.Danger), style.Margin(1, 0, 0, 0))
						ui.Text(g.err).Style(style.FontSize(11), style.TextColor(pal.DangerText), style.Grow(1), style.MinWidth(0), style.MaxLines(3), style.Ellipsis("…"))
					})
				}
			})

			ui.SearchField(querySig).
				Placeholder(locales.ProjectGitSearchBranches()).
				Key("git-branch-search").
				Style(style.Height(controlHeight), style.Width(style.Fill))

			ui.Dynamic(func() {
				a.readGeneral()
				q := strings.ToLower(strings.TrimSpace(querySig.Get()))
				dirty, modified := dirtyState()

				if g.loading && g.loadedDir != p.Dir {
					ui.Row().Style(style.Gap(8), style.Padding(12, 4), style.Align(style.Center)).Children(func() {
						ui.Spinner().Style(style.Width(13), style.Height(13), style.TextColor(style.Palette.TextMuted))
						ui.Text(locales.ProjectGitLoading()).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
					})
					return
				}

				var local, remote []projects.GitBranch
				for _, b := range g.list.Local {
					if q == "" || strings.Contains(strings.ToLower(b.Name), q) {
						local = append(local, b)
					}
				}
				for _, b := range g.list.Remote {
					if q == "" || strings.Contains(strings.ToLower(b.Name), q) {
						remote = append(remote, b)
					}
				}
				if len(local) == 0 && len(remote) == 0 {
					ui.Text(locales.ProjectGitNoBranches()).Style(style.FontSize(12), style.TextColor(pal.TextFaint), style.Padding(8, 4))
					return
				}
				ui.ScrollView().Key("git-branches-scroll").Style(style.MaxHeight(220)).Children(func() {
					ui.Column().Style(style.Gap(4)).Children(func() {
						if len(local) > 0 {
							ui.Text(locales.ProjectGitLocalBranches()).Style(style.FontSize(10.5), style.FontWeight(600), style.TextColor(pal.TextFaint), style.Padding(2, 4))
							for _, b := range local {
								a.projectGitBranchRow(p, b, dirty, modified)
							}
						}
						if len(remote) > 0 {
							ui.Text(locales.ProjectGitRemoteBranches()).Style(style.FontSize(10.5), style.FontWeight(600), style.TextColor(pal.TextFaint), style.Padding(6, 4, 2, 4))
							for _, b := range remote {
								a.projectGitBranchRow(p, b, dirty, modified)
							}
						}
					})
				})
			})

			ui.Text(locales.ProjectGitSafeNote()).Style(style.FontSize(10.5), style.TextColor(pal.TextFaint), style.Padding(6, 0, 0, 0), style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0))
		})
	})
}

func (a *App) projectGitBranchRow(p projects.Project, b projects.GitBranch, dirty bool, modified int) {
	g := &a.projectGit
	keyPrefix := "local:"
	if b.Remote {
		keyPrefix = "remote:"
	}
	row := ui.ButtonBase().Key("git-br:"+keyPrefix+b.Name).Style(
		style.Direction(style.Horizontal), style.Width(style.Fill),
		style.Gap(8), style.Padding(6, 8), style.Radius(6), style.Align(style.Center),
		colorFade,
	).Label(b.Name).Disabled(g.busy || b.Current).
		OnClick(func() {
			a.runOrPlanProjectGit(p, ops.GitOpRequest{
				Dir:         p.Dir,
				Action:      ops.GitActionSwitch,
				Branch:      b.Name,
				RemoteTrack: b.Remote,
			}, dirty, modified)
		})
	if b.Current {
		row.Style(style.Background(pal.AccentSoft.Alpha(0.6)))
	} else {
		row.Style(style.Hover(style.Background(colorMenuHoverBg)))
	}
	row.Children(func() {
		if b.Current {
			ui.Icon(Icon("check")).Style(style.Width(13), style.Height(13), style.NoShrink(true), style.TextColor(Accent))
		} else if b.Remote {
			ui.Icon(Icon("globe")).Style(style.Width(12), style.Height(12), style.NoShrink(true), style.TextColor(pal.TextFaint))
		} else {
			ui.Icon(Icon("git-branch")).Style(style.Width(12), style.Height(12), style.NoShrink(true), style.TextColor(pal.TextFaint))
		}
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(1)).Children(func() {
			display := b.Name
			if b.Remote {
				display = "origin/" + b.Name
			}
			clipped(display).Style(style.Font(FontMono), style.FontSize(12), style.FontWeight(500))
			if b.Subject != "" {
				clipped(b.Subject).Style(style.FontSize(10.5), style.TextColor(pal.TextFaint))
			}
		})
		if b.Behind > 0 {
			ui.Text("↓"+strconv.Itoa(b.Behind)).Style(style.Font(FontMono), style.FontSize(10.5), style.TextColor(Accent), style.NoShrink(true), style.SingleLine(true))
		}
		if b.Ahead > 0 {
			ui.Text("↑"+strconv.Itoa(b.Ahead)).Style(style.Font(FontMono), style.FontSize(10.5), style.TextColor(pal.SuccessText), style.NoShrink(true), style.SingleLine(true))
		}
	})
}

// projectEnvCard renders the key-only .env vs .env.example comparison card
// inside the Project Environment tab. Values are never read or displayed.
func (a *App) projectEnvCard(p projects.Project) {
	if p.Env == nil {
		return
	}
	env := p.Env

	ui.Column().Key("project-env-section").Style(style.Gap(6)).Children(func() {
		ui.Row().Style(style.Gap(8), style.Padding(0, 4), style.Align(style.Center)).Children(func() {
			ui.Icon(Icon("key-round")).Style(style.Width(15), style.Height(15), style.NoShrink(true), style.TextColor(style.Palette.TextMuted))
			ui.Text(locales.ProjectEnvCardTitle()).Style(style.FontSize(13.5), style.FontWeight(600), style.TextColor(style.Palette.Text), style.SingleLine(true))
			if env.HasEnv {
				ui.Text(locales.ProjectEnvPresentCount(env.PresentCount)).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint), style.SingleLine(true))
			}
			ui.Box().Style(style.Grow(1), style.MinWidth(0), style.Height(1))
			if a.canOpenFile() {
				if env.HasEnv {
					envPath := filepath.Join(p.Dir, env.EnvFile)
					ui.Button(env.EnvFile).Key("open-env-file").Style(style.Height(26), style.Padding(0, 9)).
						OnClick(func() { a.openFile(envPath) })
				}
				if env.ExampleFile != "" {
					exPath := filepath.Join(p.Dir, env.ExampleFile)
					ui.Button(env.ExampleFile).Key("open-env-example").Style(style.Height(26), style.Padding(0, 9)).
						OnClick(func() { a.openFile(exPath) })
				}
			}
		})

		ui.Column().Key("project-env-card").Style(style.Radius(12), style.Overflow(style.Clip), style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(pal.Divider), style.Padding(12, 14), style.Gap(10)).Children(func() {
			switch {
			case !env.HasEnv && env.ExampleFile != "":
				ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
					ui.Icon(Icon("triangle-alert")).Style(style.Width(14), style.Height(14), style.NoShrink(true), style.TextColor(style.Palette.Warning))
					ui.Text(locales.ProjectEnvMissingFile(env.ExampleCount, env.ExampleFile)).Style(style.FontSize(12.5), style.FontWeight(500), style.TextColor(pal.WarningText))
				})
			case env.ExampleFile != "" && len(env.MissingKeys) == 0:
				ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
					ui.Icon(Icon("circle-check")).Style(style.Width(14), style.Height(14), style.NoShrink(true), style.TextColor(style.Palette.Success))
					ui.Text(locales.ProjectEnvAllPresent(env.ExampleCount, env.ExampleFile)).Style(style.FontSize(12.5), style.TextColor(pal.SuccessText))
				})
			}

			if len(env.MissingKeys) > 0 {
				ui.Column().Style(style.Gap(6)).Children(func() {
					ui.Text(locales.ProjectEnvMissingKeys(len(env.MissingKeys))).Style(style.FontSize(11.5), style.FontWeight(600), style.TextColor(pal.WarningText))
					ui.Row().Style(style.Gap(6), style.Wrap(true)).Children(func() {
						for _, k := range env.MissingKeys {
							aiTag(k, pal.WarningSoft, pal.WarningText)
						}
					})
				})
			}

			if len(env.ExtraKeys) > 0 {
				ui.Column().Style(style.Gap(6)).Children(func() {
					ui.Text(locales.ProjectEnvExtraKeys(len(env.ExtraKeys))).Style(style.FontSize(11.5), style.FontWeight(500), style.TextColor(style.Palette.TextMuted))
					ui.Row().Style(style.Gap(6), style.Wrap(true)).Children(func() {
						for _, k := range env.ExtraKeys {
							aiTag(k, pal.Muted, style.Palette.TextMuted)
						}
					})
				})
			}

			ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
				ui.Icon(Icon("shield")).Style(style.Width(13), style.Height(13), style.NoShrink(true), style.TextColor(pal.TextFaint))
				ui.Text(locales.ProjectEnvKeysOnlyNote()).Style(style.FontSize(11), style.TextColor(pal.TextFaint))
			})
		})
	})
}

func (a *App) projectComposeNames(p projects.Project) []string {
	var names []string
	add := func(n string) {
		n = strings.TrimSpace(n)
		if n != "" && !slices.Contains(names, n) {
			names = append(names, n)
		}
	}
	for _, ct := range a.projectAllComposeContainers(p) {
		add(ct.ComposeProject)
	}
	add(strings.ToLower(filepath.Base(p.Dir)))
	return names
}

func (a *App) projectMatchingVolumes(p projects.Project) []docker.Resource {
	if len(a.projectVolumes.items) == 0 {
		return nil
	}
	names := a.projectComposeNames(p)
	var out []docker.Resource
	for _, v := range a.projectVolumes.items {
		matched := false
		if v.Project != "" && slices.Contains(names, v.Project) {
			matched = true
		} else {
			lower := strings.ToLower(v.Name)
			for _, n := range names {
				if strings.HasPrefix(lower, strings.ToLower(n)+"_") {
					matched = true
					break
				}
			}
		}
		if matched {
			out = append(out, v)
		}
	}
	return out
}

// projectVolumesCard shows Compose volumes (with confirmed removal via ops.Plan)
// and local dependency folders (node_modules, .venv, etc.) inside Environment tab.
func (a *App) projectVolumesCard(p projects.Project) {
	hasCompose := len(composeProjects(p)) > 0
	if !hasCompose && len(p.Installs) == 0 {
		return
	}

	ui.Dynamic(func() {
		a.readDocker()
		a.readSnap()
		a.readGeneral()

		vols := a.projectMatchingVolumes(p)
		ui.Column().Key("project-volumes-section").Style(style.Gap(6)).Children(func() {
			ui.Row().Style(style.Gap(8), style.Padding(0, 4), style.Align(style.Center)).Children(func() {
				ui.Icon(Icon("hard-drive")).Style(style.Width(15), style.Height(15), style.NoShrink(true), style.TextColor(style.Palette.TextMuted))
				ui.Text(locales.ProjectVolumesCardTitle()).Style(style.FontSize(13.5), style.FontWeight(600), style.TextColor(style.Palette.Text), style.SingleLine(true))
				total := len(vols) + len(p.Installs)
				if total > 0 {
					ui.Text(strconv.Itoa(total)).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint), style.SingleLine(true))
				}
			})

			ui.Column().Key("project-volumes-card").Style(style.Radius(12), style.Overflow(style.Clip), style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(pal.Divider)).Children(func() {
				ui.Column().Style(style.Margin(-1, 0, 0, 0)).Children(func() {
					if hasCompose {
						if len(vols) == 0 && a.projectVolumes.loaded {
							ui.Row().Style(style.Padding(10, 14), style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0)).Children(func() {
								ui.Text(locales.ProjectVolumesEmpty()).Style(style.FontSize(12), style.TextColor(pal.TextFaint))
							})
						}
						for _, vol := range vols {
							item := vol
							ui.Row().Key("proj-vol:"+item.Name).Style(style.Gap(10), style.Padding(9, 14), style.MinHeight(44), style.Align(style.Center), style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0)).Children(func() {
								ui.Icon(Icon("database")).Style(style.Width(14), style.Height(14), style.NoShrink(true), style.TextColor(pal.InfoText))
								ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(1)).Children(func() {
									clipped(item.Name).Style(style.Font(FontMono), style.FontSize(12.5), style.FontWeight(500))
									sub := ""
									if item.Size > 0 {
										sub = formatBytes(item.Size)
									}
									if len(item.Users) > 0 {
										if sub != "" {
											sub += " · "
										}
										names := make([]string, 0, len(item.Users))
										for _, u := range item.Users {
											if u.Name != "" {
												names = append(names, u.Name)
											}
										}
										sub += strings.Join(names, ", ")
									}
									if sub != "" {
										clipped(sub).Style(style.FontSize(11), style.TextColor(pal.TextFaint))
									}
								})
								if a.canPlanDocker() && a.projectVolumes.target.Docker != "" {
									target := a.projectVolumes.target
									hoverDangerIconButton("trash-2", locales.DockerContainerRemove()+"…", func() {
										a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
											r := a.Runner
											if r == nil {
												r = run.Exec{}
											}
											return ops.PlanDockerResourceRemoval(context.Background(), r, target, env, docker.VolumeResource, item)
										}, a.proposeOrSay)
									})
								}
							})
						}
					}

					for _, dirName := range p.Installs {
						fullPath := filepath.Join(p.Dir, dirName)
						sizeText := ""
						if a.Sizes != nil {
							if u, ok := a.Sizes.Paths[fullPath]; ok && u.Bytes > 0 {
								sizeText = formatBytes(u.Bytes)
							}
						}
						ui.Row().Key("proj-dir:"+dirName).Style(style.Gap(10), style.Padding(9, 14), style.MinHeight(42), style.Align(style.Center), style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0)).Children(func() {
							ui.Icon(Icon("folder-open")).Style(style.Width(14), style.Height(14), style.NoShrink(true), style.TextColor(style.Palette.TextMuted))
							clipped(dirName).Style(style.Font(FontMono), style.FontSize(12.5), style.Grow(1), style.MinWidth(0))
							if sizeText != "" {
								ui.Text(sizeText).Style(style.Font(FontMono), style.FontSize(11.5), style.TextColor(pal.TextFaint), style.NoShrink(true), style.SingleLine(true))
							}
							if a.Shell != nil {
								path := fullPath
								iconButton("folder-open", showInFolder()).OnClick(func() {
									a.Shell.ShowItemInFolder(path)
								})
							}
						})
					}
				})
			})
		})
	})
}

// projectOpenDockerTerminal opens an interactive exec shell inside the Project
// detail's bottom terminal drawer without leaving the project screen.
func (a *App) projectOpenDockerTerminal(dir, containerID, name string) {
	if a.StartDockerExec == nil || containerID == "" {
		return
	}
	target, ok := a.selectedDockerTarget()
	if !ok {
		return
	}
	title := name
	if title == "" {
		title = containerID[:min(12, len(containerID))]
	}
	spec := docker.ExecSpec{
		Target:    target,
		Container: containerID,
		Name:      title,
		Shell:     "sh",
	}
	key := a.dockerTerminalKey(target, containerID)
	a.projectTerm.openTab(dir, key, title, spec.Shell, func(tab *terminalTab) {
		specCopy := spec
		tab.dockerSpec = &specCopy
	}, a.startDockerTerminalSession)
	if a.projectLogs != nil || a.scriptLogsKey != "" {
		a.projectLogDrawer.collapsed = true
	}
	a.NotifyDrawers()
}

func (a *App) openProjectLogs(dir, name string, targets []docker.LogTarget, combined bool) {
	a.closeProjectLogs()
	a.scriptLogsKey = ""
	a.projectLogsDir = dir
	a.projectLogs = &dockerLogState{name: name, targets: targets}
	a.projectLogs.times, a.projectLogs.combined = true, combined
	a.projectLogDrawer.collapsed = false
	if len(a.projectTerm.tabs) > 0 {
		a.projectTerm.collapsed = true
	}
	a.NotifyDrawers()
}

func (a *App) closeProjectLogs() {
	if l := a.projectLogs; l != nil && l.stop != nil {
		l.stop()
	}
	a.projectLogs = nil
	a.projectLogsDir = ""
	a.NotifyDrawers()
}

func (a *App) syncProjectLogs() {
	l := a.projectLogs
	if l == nil {
		return
	}
	if a.WindowHidden {
		if l.stop != nil {
			l.stop()
			l.stop = nil
		}
		l.key = ""
		return
	}
	if a.StreamDockerLogs == nil {
		return
	}
	target, ok := a.selectedDockerTarget()
	if !ok {
		return
	}
	key := target.Context + "/" + target.Endpoint + "/" + strconv.Itoa(l.since)
	if l.key == key {
		return
	}
	if l.stop != nil {
		l.stop()
	}
	l.key = key
	l.lines, l.dropped, l.err, l.ended, l.match = nil, 0, nil, false, 0
	l.run++
	l.revision++
	gen := l.run
	spec := docker.Logs{Target: target, Containers: l.targets, Since: logPeriods[l.since]}
	l.stop = a.StreamDockerLogs(spec, func(lines []containerlog.LogLine) {
		if a.projectLogs == l && l.run == gen {
			l.addLines(lines)
			a.NotifyDrawers()
		}
	}, func(err error) {
		if a.projectLogs == l && l.run == gen {
			l.err, l.ended = err, err == nil
			a.NotifyDrawers()
		}
	})
}
