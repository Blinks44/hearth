package ui

import (
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/projects"
	"github.com/Blinks44/hearth/internal/store"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/locales"
)

type newWorktreeState struct {
	open            bool
	repoDir         string
	hasEnv          bool
	mode            int // 0 = new branch, 1 = existing branch
	branch          string
	existingBranch  string
	baseBranch      string
	branches        []string
	branchesLoading bool
	pathPreset      int // 0 = sibling, 1 = nested (.worktrees/)
	targetPath      string
	autoPath        string
	pathEdited      bool
	lastAutoKey     string
	copyEnv         bool
	envMode         int // 0 = copy, 1 = symlink
	runPrepare      bool
	err             string
}

// SetWorktrees sets cached worktrees for dir (used by host callbacks and tests).
func (a *App) SetWorktrees(dir string, wts []projects.Worktree) {
	if a.worktreesByDir == nil {
		a.worktreesByDir = map[string][]projects.Worktree{}
	}
	a.worktreesByDir[store.ProjectPathKey(dir)] = slices.Clone(wts)
}

func (a *App) worktreesFor(dir string) ([]projects.Worktree, bool) {
	if a.worktreesByDir == nil {
		return nil, false
	}
	wts, ok := a.worktreesByDir[store.ProjectPathKey(dir)]
	return wts, ok
}

func (a *App) projectWorktreeCount(dir string) int {
	wts, ok := a.worktreesFor(dir)
	if !ok {
		return 0
	}
	return len(wts)
}

func (a *App) ensureWorktreesLoaded(dir string, enrich bool) {
	if dir == "" || a.LoadWorktrees == nil {
		return
	}
	key := store.ProjectPathKey(dir)
	if a.worktreesLoading[key] {
		return
	}
	if existing, ok := a.worktreesByDir[key]; ok {
		if !enrich {
			return
		}
		// If already enriched (at least one non-prunable worktree has StatusChecked), keep cached.
		enriched := true
		for _, wt := range existing {
			if !wt.Bare && !wt.Prunable && !wt.StatusChecked {
				enriched = false
				break
			}
		}
		if enriched {
			return
		}
	}
	a.refreshWorktrees(dir, enrich)
}

func (a *App) refreshWorktrees(dir string, enrich bool) {
	if dir == "" || a.LoadWorktrees == nil {
		return
	}
	key := store.ProjectPathKey(dir)
	if a.worktreesLoading == nil {
		a.worktreesLoading = map[string]bool{}
	}
	if a.worktreesErr == nil {
		a.worktreesErr = map[string]string{}
	}
	a.worktreesLoading[key] = true
	a.worktreesErr[key] = ""
	a.LoadWorktrees(dir, enrich, func(wts []projects.Worktree, err error) {
		delete(a.worktreesLoading, key)
		if err != nil {
			a.worktreesErr[key] = err.Error()
			return
		}
		delete(a.worktreesErr, key)
		a.SetWorktrees(dir, wts)
	})
}

func (a *App) openNewWorktreeDialog(p projects.Project) {
	a.openNewWorktreeDialogBranch(p, "")
}

func (a *App) openWorktreeForBranch(p projects.Project, branch string) {
	a.openNewWorktreeDialogBranch(p, strings.TrimSpace(branch))
}

func (a *App) openNewWorktreeDialogBranch(p projects.Project, prefillBranch string) {
	defaultBase := ""
	if p.Git != nil {
		defaultBase = p.Git.Branch
	}
	hasEnv := p.Env != nil && p.Env.HasEnv
	st := &newWorktreeState{
		open:       true,
		repoDir:    p.Dir,
		hasEnv:     hasEnv,
		baseBranch: defaultBase,
		copyEnv:    hasEnv,
	}
	if prefillBranch != "" {
		st.mode = 1
		st.existingBranch = prefillBranch
		st.branches = []string{prefillBranch}
	} else if defaultBase != "" {
		st.branches = []string{defaultBase}
	}
	a.worktreeDlg = st
	if a.ListProjectGitBranches != nil {
		st.branchesLoading = true
		dir := p.Dir
		a.ListProjectGitBranches(dir, func(list projects.GitBranchList, err error) {
			if a.worktreeDlg != st {
				return
			}
			st.branchesLoading = false
			if err != nil {
				return
			}
			var names []string
			for _, b := range list.Local {
				if b.Name != "" && !slices.Contains(names, b.Name) {
					names = append(names, b.Name)
				}
			}
			for _, b := range list.Remote {
				if b.Name != "" && !slices.Contains(names, b.Name) {
					names = append(names, b.Name)
				}
			}
			if len(names) > 0 {
				st.branches = names
				if st.baseBranch == "" || !slices.Contains(names, st.baseBranch) {
					if list.Current != "" && slices.Contains(names, list.Current) {
						st.baseBranch = list.Current
					} else {
						st.baseBranch = names[0]
					}
				}
				if st.existingBranch == "" {
					// Pick a non-current branch if available.
					for _, n := range names {
						if n != list.Current {
							st.existingBranch = n
							break
						}
					}
					if st.existingBranch == "" {
						st.existingBranch = names[0]
					}
				}
			}
		})
	}
}

func (a *App) worktreePorts(wtPath string) []string {
	if wtPath == "" {
		return nil
	}
	rows := a.portRows()
	var ports []string
	addPort := func(port string) {
		if port == "" {
			return
		}
		p := ":" + port
		if !slices.Contains(ports, p) {
			ports = append(ports, p)
		}
	}
	for _, r := range rows {
		if r.Port != "" && listenerWithinDir(r.Dirs, wtPath) {
			addPort(r.Port)
		}
	}
	for _, sr := range a.scriptRuns {
		if !sr.running || !pathWithinDir(sr.dir, wtPath) {
			continue
		}
		for _, l := range a.scriptListeners(sr, rows) {
			addPort(l.Port)
		}
	}
	return ports
}

func (a *App) worktreeAgents(wtPath string) []inventory.ActiveAgentSession {
	if wtPath == "" || len(a.RadarSessions) == 0 {
		return nil
	}
	var out []inventory.ActiveAgentSession
	seen := map[string]bool{}
	for _, s := range a.RadarSessions {
		if !pathWithinDir(s.Cwd, wtPath) {
			continue
		}
		k := s.Agent + ":" + s.PID
		if seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, s)
	}
	return out
}

func (a *App) projectWorktreesTab(c *ui.Context, p projects.Project) {
	t := c.Theme()
	pal := Colors(t)

	if p.Git == nil {
		listCard(c, locales.WorktreesTitle(), "", func() {
			cardNote(c, locales.WorktreeNotGit())
		})
		return
	}

	a.ensureWorktreesLoaded(p.Dir, true)
	key := store.ProjectPathKey(p.Dir)
	wts, hasData := a.worktreesFor(p.Dir)
	loading := a.worktreesLoading[key]
	errText := a.worktreesErr[key]

	hasPrunable := slices.ContainsFunc(wts, func(w projects.Worktree) bool { return w.Prunable })
	hasCleanupWorktree := hasPrunable
	if !hasCleanupWorktree && a.Sizes != nil {
		for _, cw := range a.Sizes.Worktrees {
			if store.ProjectPathKey(cw.RepoDir) == key {
				hasCleanupWorktree = true
				break
			}
		}
	}

	ui.Column(c.Key("project-worktrees-section")).Gap(10).Children(func() {
		// Section toolbar above the table island
		ui.Row(c).Gap(8).Padding(0, 2).AlignItems(ui.Center).Wrap().Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Text(c, locales.WorktreesTitle()).FontSize(14).FontWeight(600).SingleLine()
					if len(wts) > 0 {
						ui.Text(c, strconv.Itoa(len(wts))).Font(FontMono).FontSize(11).TextColor(pal.TextFaint)
					}
				})
				ui.Text(c, locales.WorktreesSubtitle()).FontSize(12).TextColor(t.TextMuted)
			})
			if a.LoadWorktrees != nil {
				iconButton(c.Key("wt-refresh"), "refresh-cw", locales.PortsRefresh()).Disabled(loading).OnClick(func() {
					a.refreshWorktrees(p.Dir, true)
				})
			}
			if hasPrunable && a.BuildPlan != nil {
				ui.Button(c.Key("wt-prune"), locales.WorktreePruneBtn()).Height(controlHeight).OnClick(func() {
					repoDir := p.Dir
					a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
						return ops.PruneWorktreesPlan(projects.GitBinary(env), env, repoDir)
					}, a.proposeThen(func() {
						a.refreshWorktrees(repoDir, true)
					}))
				})
			}
			if a.BuildPlan != nil {
				ui.PrimaryButton(c.Key("wt-new"), locales.WorktreeNewBtn()).Height(controlHeight).OnClick(func() {
					a.openNewWorktreeDialog(p)
				})
			}
		})

		ui.Column(c.Key("project-worktrees-card")).Radius(12).Clip().Background(t.Background).
			BorderWidth(1).BorderColor(pal.Divider).Children(func() {
			if errText != "" {
				ui.Row(c).Gap(8).Padding(10, 16).BorderWidth(0, 0, 1, 0).BorderColor(pal.Line).
					Background(pal.WarningSoft).AlignItems(ui.Center).Children(func() {
					ui.Icon(c, Icon("triangle-alert")).Size(14, 14).TextColor(pal.WarningText)
					ui.Text(c, errText).FontSize(12).TextColor(pal.WarningText).Grow(1).MinWidth(0)
				})
			}

			if loading && !hasData {
				cardNote(c, locales.Loading())
				return
			}
			if len(wts) == 0 {
				cardNote(c, locales.WorktreeEmpty())
				return
			}

			// Column header row (desktop layout)
			compact := narrow(c)
			if !compact {
				ui.Row(c).Gap(12).Padding(9, 16).Background(t.Background).AlignItems(ui.Center).Children(func() {
					ui.Text(c, locales.WorktreeColBranch()).FontSize(11.5).FontWeight(600).TextColor(pal.TextFaint).Width(175)
					ui.Text(c, locales.WorktreeColPath()).FontSize(11.5).FontWeight(600).TextColor(pal.TextFaint).Grow(1).MinWidth(0)
					ui.Text(c, locales.WorktreeColStatus()).FontSize(11.5).FontWeight(600).TextColor(pal.TextFaint).Width(135)
					ui.Text(c, locales.WorktreeColActivity()).FontSize(11.5).FontWeight(600).TextColor(pal.TextFaint).Width(155)
					ui.Text(c, locales.WorktreeColArtifacts()).FontSize(11.5).FontWeight(600).TextColor(pal.TextFaint).Width(84)
					ui.Box(c).Width(128).Height(1)
				})
			}

			for idx, w := range wts {
				wt := w
				rowKey := "wt-row-" + strconv.Itoa(idx)
				a.worktreeRow(c, p, wt, rowKey, compact)
			}

			if hasCleanupWorktree {
				ui.Row(c).Gap(10).Padding(10, 16).BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).
					Background(t.Background).AlignItems(ui.Center).Children(func() {
					ui.Icon(c, Icon("brush-cleaning")).Size(14, 14).TextColor(t.TextMuted)
					ui.Text(c, locales.WorktreeCleanupHint()).FontSize(12).TextColor(t.TextMuted).Grow(1).MinWidth(0)
					pageLinkAction(c, "wt-open-cleanup", locales.WorktreeOpenCleanup(), func() {
						a.cleanupTab = 0
						a.router.Push(cleanupPage)
					})
				})
			}
		})
	})
}

func (a *App) worktreeRow(c *ui.Context, p projects.Project, wt projects.Worktree, rowKey string, compact bool) {
	t := c.Theme()
	pal := Colors(t)

	branchLabel := wt.Branch
	if branchLabel == "" {
		if wt.HEAD != "" && len(wt.HEAD) >= 7 {
			branchLabel = locales.WorktreeDetached() + " · " + wt.HEAD[:7]
		} else {
			branchLabel = locales.WorktreeDetached()
		}
	}

	renderBranch := func() {
		ui.Column(c).Gap(4).Children(func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, Icon("git-branch")).Size(13, 13).TextColor(t.TextMuted)
				clipped(c, branchLabel).Font(FontMono).FontSize(12.5).FontWeight(500).Grow(1).MinWidth(0)
			})
			if wt.Main || wt.Locked || wt.Prunable {
				ui.Row(c).Gap(4).Wrap().Children(func() {
					if wt.Main {
						aiTag(c, locales.WorktreeMainBadge(), pal.Subtle, t.TextMuted)
					}
					if wt.Locked {
						aiTag(c, locales.WorktreeLockedBadge(), pal.WarningSoft, pal.WarningText)
					}
					if wt.Prunable {
						aiTag(c, locales.WorktreePrunableBadge(), pal.DangerSoft, pal.DangerText)
					}
				})
			}
		})
	}

	renderStatus := func() {
		switch {
		case wt.Prunable:
			chip(c, t.Danger, pal.DangerSoft, pal.DangerText, locales.WorktreePrunableBadge())
		case wt.Dirty:
			count := wt.Modified
			if count <= 0 {
				count = 1
			}
			chip(c, t.Warning, pal.WarningSoft, pal.WarningText, locales.WorktreeStatusDirty(count))
		case wt.StatusChecked:
			lbl := locales.WorktreeStatusClean()
			if wt.Ahead > 0 || wt.Behind > 0 {
				var ab []string
				if wt.Ahead > 0 {
					ab = append(ab, fmt.Sprintf("↑%d", wt.Ahead))
				}
				if wt.Behind > 0 {
					ab = append(ab, fmt.Sprintf("↓%d", wt.Behind))
				}
				lbl = lbl + " · " + strings.Join(ab, " ")
			}
			chip(c, t.Success, pal.SuccessSoft, pal.SuccessText, lbl)
		default:
			ui.Text(c, "-").FontSize(12).TextColor(pal.TextFaint)
		}
	}

	renderActivity := func() {
		ports := a.worktreePorts(wt.Path)
		agents := a.worktreeAgents(wt.Path)
		if len(ports) == 0 && len(agents) == 0 {
			ui.Text(c, locales.WorktreeActivityIdle()).FontSize(12).TextColor(pal.TextFaint)
			return
		}
		ui.Row(c).Gap(4).Wrap().AlignItems(ui.Center).Children(func() {
			for i, ag := range agents {
				session := ag
				name := agentTitle(session.Agent)
				if name == "" {
					name = session.Agent
				}
				tip := locales.WorktreeAgentTooltip(name)
				ui.ButtonBase(c.Key(rowKey+"-ag-"+strconv.Itoa(i))).Row().Gap(4).Padding(2, 7).Radius(999).
					AlignItems(ui.Center).Background(pal.SuccessSoft).Label(tip).Tooltip(tip).
					OnClick(func() {
						if slices.ContainsFunc(a.agents(), func(x inventory.Agent) bool { return x.ID == session.Agent }) {
							a.router.Push(agentPath(session.Agent))
						} else {
							a.router.Push("/ai/agents")
						}
					}).Children(func() {
					ui.Box(c).Size(6, 6).Radius(3).Background(t.Success)
					ui.Text(c, name).FontSize(11).FontWeight(500).TextColor(pal.SuccessText).SingleLine()
					ui.Icon(c, Icon("arrow-up-right")).Size(11, 11).TextColor(pal.SuccessText)
				})
			}
			for i, port := range ports {
				pt := port
				ui.ButtonBase(c.Key(rowKey+"-port-"+strconv.Itoa(i))).Padding(2, 6).Radius(6).
					Background(pal.Subtle).BorderWidth(1).BorderColor(pal.Line).
					Label(pt).OnClick(func() {
					a.router.Push(portsPathWithFilter(strings.TrimPrefix(pt, ":")))
				}).Children(func() {
					ui.Text(c, pt).Font(FontMono).FontSize(11).TextColor(t.TextMuted).SingleLine()
				})
			}
		})
	}

	renderArtifacts := func() {
		if wt.ArtifactBytes <= 0 {
			ui.Text(c, locales.WorktreeArtifactsNone()).FontSize(12).TextColor(pal.TextFaint)
			return
		}
		tip := strings.Join(wt.ArtifactNames, ", ")
		txt := ui.Text(c, ops.FormatSize(wt.ArtifactBytes)).Font(FontMono).FontSize(12).TextColor(t.TextMuted).SingleLine()
		if tip != "" {
			txt.Tooltip(tip)
		}
	}

	renderActions := func() {
		ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
			if a.canOpenFile() {
				iconButton(c.Key(rowKey+"-ed"), "external-link", locales.OpenInEditor()).
					Disabled(wt.Prunable).OnClick(func() {
					a.openFile(c, wt.Path)
				})
			}
			if a.OpenTerminalInDir != nil {
				iconButton(c.Key(rowKey+"-term"), "terminal", locales.ProjectOpenTerminal()).
					Disabled(wt.Prunable).OnClick(func() {
					a.OpenTerminalInDir(wt.Path, func(err error) {
						if err != nil {
							a.planErr = err.Error()
						}
					})
				})
			}
			if a.Shell != nil {
				iconButton(c.Key(rowKey+"-dir"), "folder-open", showInFolder()).
					Disabled(wt.Prunable).OnClick(func() {
					a.Shell.ShowItemInFolder(wt.Path)
				})
			}
			if a.BuildPlan != nil {
				if wt.Prunable {
					iconButton(c.Key(rowKey+"-prune"), "brush-cleaning", locales.WorktreePruneBtn()).
						OnClick(func() {
							repoDir := p.Dir
							a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
								return ops.PruneWorktreesPlan(projects.GitBinary(env), env, repoDir)
							}, a.proposeThen(func() {
								a.refreshWorktrees(repoDir, true)
							}))
						})
				} else {
					disabled := wt.Main || wt.Locked
					iconButton(c.Key(rowKey+"-rm"), "trash-2", locales.WorktreeRemoveAction()).
						Disabled(disabled).OnClick(func() {
						repoDir := p.Dir
						req := ops.RemoveWorktreeRequest{
							RepoDir:      repoDir,
							WorktreePath: wt.Path,
							Dirty:        wt.Dirty,
							Modified:     wt.Modified,
						}
						a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
							return ops.RemoveWorktreePlan(projects.GitBinary(env), env, req)
						}, a.proposeThen(func() {
							a.refreshWorktrees(repoDir, true)
						}))
					})
				}
			}
		})
	}

	displayPath := displayWorktreePath(wt.Path, p.Dir, a.Home)
	if compact {
		ui.Column(c.Key(rowKey)).Gap(8).Padding(12, 16).BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Box(c).Grow(1).MinWidth(0).Children(renderBranch)
				renderActions()
			})
			clipped(c, displayPath).Font(FontMono).FontSize(11.5).TextColor(t.TextMuted).Tooltip(wt.Path)
			ui.Row(c).Gap(10).Wrap().AlignItems(ui.Center).Children(func() {
				renderStatus()
				renderActivity()
				renderArtifacts()
			})
		})
		return
	}

	ui.Row(c.Key(rowKey)).Gap(12).Padding(10, 16).MinHeight(52).BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).
		AlignItems(ui.Center).Children(func() {
		ui.Box(c).Width(175).Shrink(0).Children(renderBranch)
		clipped(c, displayPath).Font(FontMono).FontSize(11.5).TextColor(t.TextMuted).
			Grow(1).MinWidth(0).Tooltip(wt.Path)
		ui.Row(c).Width(135).Shrink(0).AlignItems(ui.Center).Children(renderStatus)
		ui.Row(c).Width(155).Shrink(0).AlignItems(ui.Center).Children(renderActivity)
		ui.Row(c).Width(84).Shrink(0).AlignItems(ui.Center).Children(renderArtifacts)
		ui.Row(c).Width(128).Shrink(0).AlignItems(ui.Center).Justify(ui.End).Children(renderActions)
	})
}

// displayWorktreePath formats a worktree path compactly relative to the main
// repository so sibling (`../repo-branch`) and nested (`.worktrees/branch`)
// paths remain distinguishable even in narrow columns. Full path stays in Tooltip.
func displayWorktreePath(wtPath, repoDir, home string) string {
	if store.PathKey(wtPath) == store.PathKey(repoDir) {
		if base := filepath.Base(wtPath); base != "" && base != "." {
			return base
		}
	}
	if rel, err := filepath.Rel(repoDir, wtPath); err == nil && rel != "" && rel != "." {
		slash := filepath.ToSlash(rel)
		if !strings.HasPrefix(slash, "../../") {
			return slash
		}
	}
	return tilde(wtPath, home)
}

func (a *App) newWorktreeDialogView(c *ui.Context) {
	st := a.worktreeDlg
	if st == nil || !st.open {
		return
	}
	t := c.Theme()
	pal := Colors(t)

	activeBranch := strings.TrimSpace(st.branch)
	if st.mode == 1 {
		activeBranch = strings.TrimSpace(st.existingBranch)
	}
	autoKey := strconv.Itoa(st.pathPreset) + "\x00" + activeBranch
	if autoKey != st.lastAutoKey {
		st.lastAutoKey = autoKey
		computed := ops.DefaultWorktreePath(st.repoDir, activeBranch, st.pathPreset == 1)
		if !st.pathEdited || strings.TrimSpace(st.targetPath) == "" || st.targetPath == st.autoPath {
			st.targetPath = computed
			st.autoPath = computed
			st.pathEdited = false
		}
	}

	submit := func() {
		branch := strings.TrimSpace(st.branch)
		if st.mode == 1 {
			branch = strings.TrimSpace(st.existingBranch)
		}
		target := strings.TrimSpace(st.targetPath)
		if branch == "" || target == "" {
			return
		}
		envMode := ops.WorktreeEnvNone
		if st.hasEnv && st.copyEnv {
			if st.envMode == 1 {
				envMode = ops.WorktreeEnvSymlink
			} else {
				envMode = ops.WorktreeEnvCopy
			}
		}
		req := ops.CreateWorktreeRequest{
			RepoDir:    st.repoDir,
			TargetPath: target,
			Branch:     branch,
			BaseBranch: st.baseBranch,
			NewBranch:  st.mode == 0,
			EnvMode:    envMode,
		}
		repoDir := st.repoDir
		runPrep := st.runPrepare
		st.err = ""
		st.open = false
		if a.BuildPlan == nil {
			return
		}
		a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
			return ops.CreateWorktreePlan(projects.GitBinary(env), env, req)
		}, a.proposeThen(func() {
			a.refreshWorktrees(repoDir, true)
			if runPrep {
				if a.AddProjects != nil {
					a.AddProjects([]string{target})
				}
				a.prepareProject(target)
			}
		}))
	}

	canSubmit := activeBranch != "" && strings.TrimSpace(st.targetPath) != ""

	_, height := c.Size()
	bodyMaxH := min(float32(480), max(float32(220), height-220))

	dialogBase(c.Key("new-worktree-dialog"), &st.open, func(backdrop, panel ui.Element) {
		styleDialogPanel(backdrop, panel, t, 540)
		ui.Column(c).Children(func() {
			dialogHeader(c, locales.WorktreeDialogTitle(), locales.WorktreeDialogNote(), "wt-x", func() { st.open = false })

			ui.Scroll(c.Key("new-worktree-scroll")).MaxHeight(bodyMaxH).Children(func() {
				ui.Column(c).Gap(14).Padding(16, dialogPadX).Children(func() {
					segments(c, "wt-mode-seg", &st.mode, []segment{
						{locales.WorktreeModeNew(), ""},
						{locales.WorktreeModeExisting(), ""},
					})

					if st.mode == 0 {
						ui.Row(c).Gap(10).Children(func() {
							ui.Column(c).Grow(2).MinWidth(0).Gap(4).Children(func() {
								ui.Text(c, locales.WorktreeBranchLabel()).FontSize(12).FontWeight(500)
								ui.TextInput(c.Key("wt-branch-input"), &st.branch).
									Placeholder(locales.WorktreeBranchPlaceholder()).
									Height(controlHeight).FillWidth().AutoFocus().OnSubmit(submit)
							})
							if len(st.branches) > 0 {
								ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
									ui.Text(c, locales.WorktreeBaseLabel()).FontSize(12).FontWeight(500)
									styledSelect(c.Key("wt-base-select"), &st.baseBranch, st.branches).
										Label(locales.WorktreeBaseLabel()).FillWidth()
								})
							}
						})
					} else {
						ui.Column(c).Gap(4).Children(func() {
							ui.Text(c, locales.WorktreeBranchLabel()).FontSize(12).FontWeight(500)
							if len(st.branches) > 0 {
								styledSelect(c.Key("wt-existing-select"), &st.existingBranch, st.branches).
									Label(locales.WorktreeBranchLabel()).FillWidth()
							} else {
								ui.TextInput(c.Key("wt-existing-input"), &st.existingBranch).
									Placeholder(locales.WorktreeBranchPlaceholder()).
									Height(controlHeight).FillWidth().OnSubmit(submit)
							}
						})
					}

					ui.Column(c).Gap(6).Children(func() {
						ui.Text(c, locales.WorktreePathPresetLabel()).FontSize(12).FontWeight(500)
						segments(c, "wt-preset-seg", &st.pathPreset, []segment{
							{locales.WorktreePathSibling(), ""},
							{locales.WorktreePathNested(), ""},
						})
					})

					ui.Column(c).Gap(4).Children(func() {
						ui.Text(c, locales.WorktreePathLabel()).FontSize(12).FontWeight(500)
						prev := st.targetPath
						ui.TextInput(c.Key("wt-target-path"), &st.targetPath).
							Height(controlHeight).FillWidth().OnSubmit(submit)
						if st.targetPath != prev {
							st.pathEdited = strings.TrimSpace(st.targetPath) != "" && st.targetPath != st.autoPath
						}
					})

					if st.hasEnv {
						ui.Column(c).Gap(8).Padding(10, 12).Radius(8).Background(pal.Subtle).
							BorderWidth(1).BorderColor(pal.Line).Children(func() {
							ui.Checkbox(c.Key("wt-copy-env"), &st.copyEnv, locales.WorktreeCopyEnv())
							if st.copyEnv {
								segments(c, "wt-env-mode", &st.envMode, []segment{
									{locales.WorktreeCopyEnvCopy(), ""},
									{locales.WorktreeCopyEnvSymlink(), ""},
								})
							}
							ui.Text(c, locales.WorktreeCopyEnvHint()).FontSize(11.5).TextColor(t.TextMuted)
						})
					}

					ui.Checkbox(c.Key("wt-run-prepare"), &st.runPrepare, locales.WorktreeRunPrepare())
				})
			})

			if st.err != "" {
				ui.Text(c, st.err).FontSize(12).TextColor(pal.WarningText).Padding(0, dialogPadX, 8, dialogPadX)
			}

			dialogFooter(c, func() {
				ui.Button(c.Key("wt-cancel"), locales.Cancel()).Height(controlHeight).OnClick(func() {
					st.open = false
				})
				ui.PrimaryButton(c.Key("wt-submit"), locales.WorktreeCreateAction()).Height(controlHeight).
					Disabled(!canSubmit).OnClick(submit)
			})
		})
	})

	if !st.open {
		a.worktreeDlg = nil
	}
}
