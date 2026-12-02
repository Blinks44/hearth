package ui

import (
	"context"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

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
	if a.router == nil || a.router.Path() != projectPage || a.projectTab != 1 ||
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
	a.ListProjectGitBranches(dir, func(list projects.GitBranchList, err error) {
		if g.gen != gen {
			return
		}
		g.loading = false
		if err != nil {
			g.err = err.Error()
			return
		}
		g.list = list
		g.loadedDir = dir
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
			return
		}
		a.notice = locales.ProjectGitDone()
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

func (a *App) projectGitPill(c *ui.Context, p projects.Project) {
	if p.Git == nil || p.Git.Branch == "" {
		return
	}
	t := c.Theme()
	pal := Colors(t)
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

	btn := ui.ButtonBase(c.Key("project-git-pill")).Row().Height(26).Padding(0, 9).Gap(6).Radius(7).
		AlignItems(ui.Center).Background(pal.Subtle).
		Label(p.Git.Branch).Tooltip(gitBranchTooltip(p.Git)).Disabled(!canInteract)
	if btn.Hovered() && canInteract {
		btn.Background(pal.Muted)
	}
	btn.Children(func() {
		ui.Icon(c, Icon("git-branch")).Size(12, 12).Shrink(0).TextColor(t.TextMuted)
		ui.Text(c, p.Git.Branch).Font(FontMono).FontSize(11.5).FontWeight(500).SingleLine()
		if p.Git.Behind > 0 {
			ui.Text(c, "↓"+strconv.Itoa(p.Git.Behind)).Font(FontMono).FontSize(11).TextColor(Accent).SingleLine()
		}
		if p.Git.Ahead > 0 {
			ui.Text(c, "↑"+strconv.Itoa(p.Git.Ahead)).Font(FontMono).FontSize(11).TextColor(pal.SuccessText).SingleLine()
		}
		if p.Git.Dirty {
			ui.Box(c).Size(6, 6).Radius(3).Shrink(0).Background(t.Warning)
			ui.Text(c, locales.ProjectGitDirty(p.Git.Modified)).FontSize(11).TextColor(pal.WarningText).SingleLine()
		} else {
			ui.Box(c).Size(6, 6).Radius(3).Shrink(0).Background(t.Success)
		}
		if canInteract {
			ui.Icon(c, Icon("chevron-down")).Size(11, 11).Shrink(0).TextColor(pal.TextFaint)
		}
	})
	if btn.Clicked() && canInteract {
		g.open = !g.open
		if g.open {
			a.loadProjectGitBranches(p.Dir)
		}
	}

	if g.open && canInteract {
		a.projectGitPopover(c, p, btn)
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

func (a *App) projectGitPopover(c *ui.Context, p projects.Project, anchor ui.Element) {
	t := c.Theme()
	pal := Colors(t)
	g := &a.projectGit
	dirty := p.Git != nil && p.Git.Dirty
	modified := 0
	if p.Git != nil {
		modified = p.Git.Modified
	}
	if g.loadedDir == p.Dir {
		dirty = g.list.Dirty
		modified = g.list.Modified
	}

	styledPopover(c.Key("project-git-popover"), anchor, &g.open, func() {
		ui.Column(c).Width(348).Gap(10).Padding(12).Children(func() {
			// Quick safe Git action buttons.
			ui.Row(c).Gap(6).Wrap().AlignItems(ui.Center).Children(func() {
				fetchBtn := ui.Button(c.Key("git-fetch"), "").Height(26).Padding(0, 9).
					Label(locales.ProjectGitFetch()).Disabled(g.busy || a.RunProjectGit == nil).
					OnClick(func() {
						a.runOrPlanProjectGit(p, ops.GitOpRequest{Dir: p.Dir, Action: ops.GitActionFetch}, dirty, modified)
					})
				fetchBtn.Children(func() {
					ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
						spinIcon(c, "refresh-cw", 12, t.TextMuted, g.busy)
						ui.Text(c, locales.ProjectGitFetch()).FontSize(12).FontWeight(500).SingleLine()
					})
				})

				pullLabel := locales.ProjectGitPull()
				if p.Git != nil && p.Git.Behind > 0 {
					pullLabel += " ↓" + strconv.Itoa(p.Git.Behind)
				}
				pullBtn := ui.Button(c.Key("git-pull"), "").Height(26).Padding(0, 9).
					Label(pullLabel).Disabled(g.busy || a.RunProjectGit == nil || (p.Git != nil && p.Git.Detached)).
					OnClick(func() {
						branch := ""
						if p.Git != nil {
							branch = p.Git.Branch
						}
						a.runOrPlanProjectGit(p, ops.GitOpRequest{Dir: p.Dir, Action: ops.GitActionPull, Branch: branch}, dirty, modified)
					})
				pullBtn.Children(func() {
					ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
						ui.Icon(c, Icon("download")).Size(12, 12).TextColor(t.TextMuted)
						ui.Text(c, pullLabel).FontSize(12).FontWeight(500).SingleLine()
					})
				})

				defBranch := g.list.DefaultBranch
				if defBranch != "" && p.Git != nil && defBranch != p.Git.Branch {
					updLabel := locales.ProjectGitUpdateDefault(defBranch)
					if g.list.DefaultBehind > 0 {
						updLabel += " ↓" + strconv.Itoa(g.list.DefaultBehind)
					}
					updBtn := ui.Button(c.Key("git-update-default"), "").Height(26).Padding(0, 9).
						Label(updLabel).Disabled(g.busy || a.RunProjectGit == nil).
						OnClick(func() {
							a.runOrPlanProjectGit(p, ops.GitOpRequest{Dir: p.Dir, Action: ops.GitActionUpdateDefault, Branch: defBranch}, dirty, modified)
						})
					updBtn.Children(func() {
						ui.Text(c, updLabel).FontSize(12).FontWeight(500).SingleLine()
					})
				}
			})

			if dirty {
				ui.Row(c).Gap(7).Padding(7, 9).Radius(7).Background(pal.WarningSoft).AlignItems(ui.Start).Children(func() {
					ui.Icon(c, Icon("triangle-alert")).Size(13, 13).Shrink(0).TextColor(t.Warning).Margin(1, 0, 0, 0)
					ui.Text(c, locales.ProjectGitDirtyWarning(modified)).FontSize(11).TextColor(pal.WarningText).Grow(1).MinWidth(0)
				})
			}

			if g.err != "" {
				ui.Row(c).Gap(7).Padding(7, 9).Radius(7).Background(pal.DangerSoft).AlignItems(ui.Start).Children(func() {
					ui.Icon(c, Icon("circle-alert")).Size(13, 13).Shrink(0).TextColor(t.Danger).Margin(1, 0, 0, 0)
					ui.Text(c, g.err).FontSize(11).TextColor(pal.DangerText).Grow(1).MinWidth(0).MaxLines(3).Ellipsis("…")
				})
			}

			ui.TextInput(c.Key("git-branch-search"), &g.query).Placeholder(locales.ProjectGitSearchBranches()).Height(28).FillWidth()

			if g.loading && g.loadedDir != p.Dir {
				ui.Row(c).Gap(8).Padding(12, 4).AlignItems(ui.Center).Children(func() {
					ui.Spinner(c).Size(13, 13).TextColor(t.TextMuted)
					ui.Text(c, locales.ProjectGitLoading()).FontSize(12).TextColor(t.TextMuted)
				})
			} else {
				q := strings.ToLower(strings.TrimSpace(g.query))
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
					ui.Text(c, locales.ProjectGitNoBranches()).FontSize(12).TextColor(pal.TextFaint).Padding(8, 4)
				} else {
					ui.Scroll(c.Key("git-branches-scroll")).MaxHeight(220).Children(func() {
						ui.Column(c).Gap(4).Children(func() {
							if len(local) > 0 {
								ui.Text(c, locales.ProjectGitLocalBranches()).FontSize(10.5).FontWeight(600).TextColor(pal.TextFaint).Padding(2, 4)
								for _, b := range local {
									a.projectGitBranchRow(c, p, b, dirty, modified)
								}
							}
							if len(remote) > 0 {
								ui.Text(c, locales.ProjectGitRemoteBranches()).FontSize(10.5).FontWeight(600).TextColor(pal.TextFaint).Padding(6, 4, 2, 4)
								for _, b := range remote {
									a.projectGitBranchRow(c, p, b, dirty, modified)
								}
							}
						})
					})
				}
			}

			ui.Text(c, locales.ProjectGitSafeNote()).FontSize(10.5).TextColor(pal.TextFaint).
				Padding(6, 0, 0, 0).BorderWidth(1, 0, 0, 0).BorderColor(pal.Line)
		})
	})
}

func (a *App) projectGitBranchRow(c *ui.Context, p projects.Project, b projects.GitBranch, dirty bool, modified int) {
	t := c.Theme()
	pal := Colors(t)
	g := &a.projectGit
	keyPrefix := "local:"
	if b.Remote {
		keyPrefix = "remote:"
	}
	row := ui.ButtonBase(c.Key("git-br:"+keyPrefix+b.Name)).Row().FillWidth().Gap(8).Padding(6, 8).Radius(6).
		AlignItems(ui.Center).Label(b.Name).Disabled(g.busy || b.Current).
		OnClick(func() {
			a.runOrPlanProjectGit(p, ops.GitOpRequest{
				Dir:         p.Dir,
				Action:      ops.GitActionSwitch,
				Branch:      b.Name,
				RemoteTrack: b.Remote,
			}, dirty, modified)
		})
	if b.Current {
		row.Background(pal.AccentSoft.Alpha(0.6))
	} else if row.Hovered() {
		row.Background(pal.Subtle)
	}
	row.Children(func() {
		if b.Current {
			ui.Icon(c, Icon("check")).Size(13, 13).Shrink(0).TextColor(Accent)
		} else if b.Remote {
			ui.Icon(c, Icon("globe")).Size(12, 12).Shrink(0).TextColor(pal.TextFaint)
		} else {
			ui.Icon(c, Icon("git-branch")).Size(12, 12).Shrink(0).TextColor(pal.TextFaint)
		}
		ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
			display := b.Name
			if b.Remote {
				display = "origin/" + b.Name
			}
			clipped(c, display).Font(FontMono).FontSize(12).FontWeight(500)
			if b.Subject != "" {
				clipped(c, b.Subject).FontSize(10.5).TextColor(pal.TextFaint)
			}
		})
		if b.Behind > 0 {
			ui.Text(c, "↓"+strconv.Itoa(b.Behind)).Font(FontMono).FontSize(10.5).TextColor(Accent).Shrink(0).SingleLine()
		}
		if b.Ahead > 0 {
			ui.Text(c, "↑"+strconv.Itoa(b.Ahead)).Font(FontMono).FontSize(10.5).TextColor(pal.SuccessText).Shrink(0).SingleLine()
		}
	})
}

// projectEnvCard renders the key-only .env vs .env.example comparison card
// inside the Project Environment tab. Values are never read or displayed.
func (a *App) projectEnvCard(c *ui.Context, p projects.Project) {
	if p.Env == nil {
		return
	}
	t := c.Theme()
	pal := Colors(t)
	env := p.Env

	ui.Column(c.Key("project-env-card")).Radius(12).Clip().Background(t.Background).
		BorderWidth(1).BorderColor(pal.Divider).Children(func() {
		ui.Row(c).Gap(8).Padding(10, 14, 8, 14).MinHeight(44).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, Icon("key-round")).Size(15, 15).Shrink(0).TextColor(t.TextMuted)
			ui.Text(c, locales.ProjectEnvCardTitle()).FontSize(13.5).FontWeight(600).SingleLine()
			if env.HasEnv {
				ui.Text(c, locales.ProjectEnvPresentCount(env.PresentCount)).Font(FontMono).FontSize(11).TextColor(pal.TextFaint).SingleLine()
			}
			ui.Box(c).Grow(1).MinWidth(0).Height(1)
			if a.canOpenFile() {
				if env.HasEnv {
					envPath := filepath.Join(p.Dir, env.EnvFile)
					ui.Button(c.Key("open-env-file"), env.EnvFile).Height(26).Padding(0, 9).
						OnClick(func() { a.openFile(c, envPath) })
				}
				if env.ExampleFile != "" {
					exPath := filepath.Join(p.Dir, env.ExampleFile)
					ui.Button(c.Key("open-env-example"), env.ExampleFile).Height(26).Padding(0, 9).
						OnClick(func() { a.openFile(c, exPath) })
				}
			}
		})

		ui.Column(c).Gap(10).Padding(12, 14).BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).Children(func() {
			switch {
			case !env.HasEnv && env.ExampleFile != "":
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Icon(c, Icon("triangle-alert")).Size(14, 14).Shrink(0).TextColor(t.Warning)
					ui.Text(c, locales.ProjectEnvMissingFile(env.ExampleCount, env.ExampleFile)).FontSize(12.5).FontWeight(500).TextColor(pal.WarningText)
				})
			case env.ExampleFile != "" && len(env.MissingKeys) == 0:
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Icon(c, Icon("circle-check")).Size(14, 14).Shrink(0).TextColor(t.Success)
					ui.Text(c, locales.ProjectEnvAllPresent(env.ExampleCount, env.ExampleFile)).FontSize(12.5).TextColor(pal.SuccessText)
				})
			}

			if len(env.MissingKeys) > 0 {
				ui.Column(c).Gap(6).Children(func() {
					ui.Text(c, locales.ProjectEnvMissingKeys(len(env.MissingKeys))).FontSize(11.5).FontWeight(600).TextColor(pal.WarningText)
					ui.Row(c).Gap(6).Wrap().Children(func() {
						for _, k := range env.MissingKeys {
							aiTag(c, k, pal.WarningSoft, pal.WarningText)
						}
					})
				})
			}

			if len(env.ExtraKeys) > 0 {
				ui.Column(c).Gap(6).Children(func() {
					ui.Text(c, locales.ProjectEnvExtraKeys(len(env.ExtraKeys))).FontSize(11.5).FontWeight(500).TextColor(t.TextMuted)
					ui.Row(c).Gap(6).Wrap().Children(func() {
						for _, k := range env.ExtraKeys {
							aiTag(c, k, pal.Muted, t.TextMuted)
						}
					})
				})
			}

			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, Icon("shield")).Size(13, 13).Shrink(0).TextColor(pal.TextFaint)
				ui.Text(c, locales.ProjectEnvKeysOnlyNote()).FontSize(11).TextColor(pal.TextFaint)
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
func (a *App) projectVolumesCard(c *ui.Context, p projects.Project) {
	vols := a.projectMatchingVolumes(p)
	hasCompose := len(composeProjects(p)) > 0
	if !hasCompose && len(p.Installs) == 0 {
		return
	}
	t := c.Theme()
	pal := Colors(t)

	ui.Column(c.Key("project-volumes-card")).Radius(12).Clip().Background(t.Background).
		BorderWidth(1).BorderColor(pal.Divider).Children(func() {
		ui.Row(c).Gap(8).Padding(10, 14, 8, 14).MinHeight(44).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, Icon("hard-drive")).Size(15, 15).Shrink(0).TextColor(t.TextMuted)
			ui.Text(c, locales.ProjectVolumesCardTitle()).FontSize(13.5).FontWeight(600).SingleLine()
			total := len(vols) + len(p.Installs)
			if total > 0 {
				ui.Text(c, strconv.Itoa(total)).Font(FontMono).FontSize(11).TextColor(pal.TextFaint).SingleLine()
			}
		})

		if hasCompose {
			if len(vols) == 0 && a.projectVolumes.loaded {
				ui.Row(c).Padding(10, 14).BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).Children(func() {
					ui.Text(c, locales.ProjectVolumesEmpty()).FontSize(12).TextColor(pal.TextFaint)
				})
			}
			for _, vol := range vols {
				item := vol
				ui.Row(c.Key("proj-vol:"+item.Name)).Gap(10).Padding(9, 14).MinHeight(44).AlignItems(ui.Center).
					BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).Children(func() {
					ui.Icon(c, Icon("database")).Size(14, 14).Shrink(0).TextColor(pal.InfoText)
					ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
						clipped(c, item.Name).Font(FontMono).FontSize(12.5).FontWeight(500)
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
							clipped(c, sub).FontSize(11).TextColor(pal.TextFaint)
						}
					})
					if a.canPlanDocker() && a.projectVolumes.target.Docker != "" {
						target := a.projectVolumes.target
						hoverDangerIconButton(c.Key("proj-vol-rm:"+item.Name), "trash-2", locales.DockerContainerRemove()+"…", func() {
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
			ui.Row(c.Key("proj-dir:"+dirName)).Gap(10).Padding(9, 14).MinHeight(42).AlignItems(ui.Center).
				BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).Children(func() {
				ui.Icon(c, Icon("folder-open")).Size(14, 14).Shrink(0).TextColor(t.TextMuted)
				clipped(c, dirName).Font(FontMono).FontSize(12.5).Grow(1).MinWidth(0)
				if sizeText != "" {
					ui.Text(c, sizeText).Font(FontMono).FontSize(11.5).TextColor(pal.TextFaint).Shrink(0).SingleLine()
				}
				if a.Shell != nil {
					path := fullPath
					iconButton(c.Key("proj-dir-reveal:"+dirName), "folder-open", showInFolder()).OnClick(func() {
						a.Shell.ShowItemInFolder(path)
					})
				}
			})
		}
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
}

func (a *App) openProjectLogs(dir, name string, targets []docker.LogTarget, combined bool) {
	a.closeProjectLogs()
	a.projectLogsDir = dir
	a.projectLogs = &dockerLogState{name: name, targets: targets}
	a.projectLogs.times, a.projectLogs.combined = true, combined
}

func (a *App) closeProjectLogs() {
	if l := a.projectLogs; l != nil && l.stop != nil {
		l.stop()
	}
	a.projectLogs = nil
	a.projectLogsDir = ""
}

func (a *App) syncProjectLogs() {
	l := a.projectLogs
	if l == nil || a.StreamDockerLogs == nil {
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
	l.list = ui.ListState{}
	l.run++
	l.revision++
	gen := l.run
	spec := docker.Logs{Target: target, Containers: l.targets, Since: logPeriods[l.since]}
	l.stop = a.StreamDockerLogs(spec, func(lines []containerlog.LogLine) {
		if a.projectLogs == l && l.run == gen {
			l.addLines(lines)
		}
	}, func(err error) {
		if a.projectLogs == l && l.run == gen {
			l.err, l.ended = err, err == nil
		}
	})
}

func (a *App) renderProjectDockerLogsPanel(c *ui.Context) {
	l := a.projectLogs
	if l == nil {
		return
	}
	a.syncProjectLogs()
	rows := l.matches()
	if l.match >= len(rows) {
		l.match = 0
	}
	t := c.Theme()
	pal := Colors(t)
	ui.Column(c.Key("project-docker-logs")).Radius(12).Clip().Background(t.Background).
		BorderWidth(1).BorderColor(pal.Divider).Height(320).Children(func() {
		ui.Row(c).Gap(8).Padding(8, 12).AlignItems(ui.Center).Background(pal.Subtle).
			BorderWidth(0, 0, 1, 0).BorderColor(pal.Line).Wrap().Children(func() {
			ui.Icon(c, Icon("scroll-text")).Size(14, 14).Shrink(0).TextColor(t.TextMuted)
			clipped(c, l.name).Font(FontMono).FontSize(12.5).FontWeight(600).Grow(1).MinWidth(100)
			l.periodControl(c)
			l.searchControls(c, rows)
			iconButton(c.Key("project-logs-close"), "x", locales.OpClose()).OnClick(func() {
				a.closeProjectLogs()
			})
		})
		a.logPanel(c, &l.logView, rows, locales.DockerLogsFailed(), nil)
	})
}
