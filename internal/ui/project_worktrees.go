package ui

import (
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/style"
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
	a.Notify()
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
	a.Notify()
	a.LoadWorktrees(dir, enrich, func(wts []projects.Worktree, err error) {
		delete(a.worktreesLoading, key)
		if err != nil {
			a.worktreesErr[key] = err.Error()
			a.Notify()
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
		a.Notify()
		a.ListProjectGitBranches(dir, func(list projects.GitBranchList, err error) {
			if a.worktreeDlg != st {
				return
			}
			st.branchesLoading = false
			if err != nil {
				a.Notify()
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
			a.Notify()
		})
		return
	}
	a.Notify()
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

func (a *App) projectWorktreesTab(p projects.Project) {
	if p.Git == nil {
		listCard(locales.WorktreesTitle(), "", func() {
			cardNote(locales.WorktreeNotGit())
		})
		return
	}

	ui.Effect(func() {
		ui.Untrack(func() struct{} {
			a.ensureWorktreesLoaded(p.Dir, true)
			return struct{}{}
		})
	})

	isNarrow := narrowReader()
	ui.Dynamic(func() {
		a.readGeneral()
		a.readSnap()
		a.readAI()
		compact := isNarrow()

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

		ui.Column().Key("project-worktrees-section").Style(style.Gap(10)).Children(func() {
			// Section toolbar above the table island
			ui.Row().Style(style.Gap(8), style.Padding(0, 2), style.Align(style.Center), style.Wrap(true)).Children(func() {
				ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
					ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
						ui.Text(locales.WorktreesTitle()).Style(style.FontSize(14), style.FontWeight(600), style.SingleLine(true))
						if len(wts) > 0 {
							ui.Text(strconv.Itoa(len(wts))).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint))
						}
					})
					ui.Text(locales.WorktreesSubtitle()).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
				})
				if a.LoadWorktrees != nil {
					iconButton("refresh-cw", locales.PortsRefresh()).Disabled(loading).OnClick(func() {
						a.refreshWorktrees(p.Dir, true)
					})
				}
				if hasPrunable && a.BuildPlan != nil {
					ui.Button(locales.WorktreePruneBtn()).Key("wt-prune").Style(style.Height(controlHeight)).OnClick(func() {
						repoDir := p.Dir
						a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
							return ops.PruneWorktreesPlan(projects.GitBinary(env), env, repoDir)
						}, a.proposeThen(func() {
							a.refreshWorktrees(repoDir, true)
						}))
					})
				}
				if a.BuildPlan != nil {
					ui.PrimaryButton(locales.WorktreeNewBtn()).Key("wt-new").Style(style.Height(controlHeight)).OnClick(func() {
						a.openNewWorktreeDialog(p)
					})
				}
			})

			ui.Column().Key("project-worktrees-card").Style(style.Radius(12), style.Overflow(style.Clip), style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(pal.Divider)).Children(func() {
				if errText != "" {
					ui.Row().Style(style.Gap(8), style.Padding(10, 16), style.BorderColor(pal.Line), style.Background(pal.WarningSoft), style.Align(style.Center), style.BorderWidth(0, 0, 1, 0)).Children(func() {
						ui.Icon(Icon("triangle-alert")).Style(style.Width(14), style.Height(14), style.TextColor(pal.WarningText))
						ui.Text(errText).Style(style.FontSize(12), style.TextColor(pal.WarningText), style.Grow(1), style.MinWidth(0))
					})
				}

				if loading && !hasData {
					cardNote(locales.Loading())
					return
				}
				if len(wts) == 0 {
					cardNote(locales.WorktreeEmpty())
					return
				}

				// Column header row (desktop layout)
				if !compact {
					ui.Row().Style(style.Gap(12), style.Padding(9, 16), style.Background(style.Palette.Background), style.Align(style.Center)).Children(func() {
						ui.Text(locales.WorktreeColBranch()).Style(style.FontSize(11.5), style.FontWeight(600), style.TextColor(pal.TextFaint), style.Width(175))
						ui.Text(locales.WorktreeColPath()).Style(style.FontSize(11.5), style.FontWeight(600), style.TextColor(pal.TextFaint), style.Grow(1), style.MinWidth(0))
						ui.Text(locales.WorktreeColStatus()).Style(style.FontSize(11.5), style.FontWeight(600), style.TextColor(pal.TextFaint), style.Width(135))
						ui.Text(locales.WorktreeColActivity()).Style(style.FontSize(11.5), style.FontWeight(600), style.TextColor(pal.TextFaint), style.Width(155))
						ui.Text(locales.WorktreeColArtifacts()).Style(style.FontSize(11.5), style.FontWeight(600), style.TextColor(pal.TextFaint), style.Width(84))
						ui.Box().Style(style.Width(128), style.Height(1))
					})
				}

				for idx, w := range wts {
					wt := w
					rowKey := "wt-row-" + strconv.Itoa(idx)
					a.worktreeRow(p, wt, rowKey, compact)
				}

				if hasCleanupWorktree {
					ui.Row().Style(style.Gap(10), style.Padding(10, 16), style.BorderColor(pal.Line), style.Background(style.Palette.Background), style.Align(style.Center), style.BorderWidth(1, 0, 0, 0)).Children(func() {
						ui.Icon(Icon("brush-cleaning")).Style(style.Width(14), style.Height(14), style.TextColor(style.Palette.TextMuted))
						ui.Text(locales.WorktreeCleanupHint()).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.Grow(1), style.MinWidth(0))
						pageLinkAction("wt-open-cleanup", locales.WorktreeOpenCleanup(), func() {
							a.cleanupTab = 0
							a.Notify()
							a.Go(cleanupPage)
						})
					})
				}
			})
		})
	})
}

func (a *App) worktreeRow(p projects.Project, wt projects.Worktree, rowKey string, compact bool) {
	branchLabel := wt.Branch
	if branchLabel == "" {
		if wt.HEAD != "" && len(wt.HEAD) >= 7 {
			branchLabel = locales.WorktreeDetached() + " · " + wt.HEAD[:7]
		} else {
			branchLabel = locales.WorktreeDetached()
		}
	}

	renderBranch := func() {
		ui.Column().Style(style.Gap(4)).Children(func() {
			ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
				ui.Icon(Icon("git-branch")).Style(style.Width(13), style.Height(13), style.TextColor(style.Palette.TextMuted))
				clipped(branchLabel).Style(style.Font(FontMono), style.FontSize(12.5), style.FontWeight(500), style.Grow(1), style.MinWidth(0))
			})
			if wt.Main || wt.Locked || wt.Prunable {
				ui.Row().Style(style.Gap(4), style.Wrap(true)).Children(func() {
					if wt.Main {
						aiTag(locales.WorktreeMainBadge(), pal.Subtle, style.Palette.TextMuted)
					}
					if wt.Locked {
						aiTag(locales.WorktreeLockedBadge(), pal.WarningSoft, pal.WarningText)
					}
					if wt.Prunable {
						aiTag(locales.WorktreePrunableBadge(), pal.DangerSoft, pal.DangerText)
					}
				})
			}
		})
	}

	renderStatus := func() {
		switch {
		case wt.Prunable:
			chip(style.Palette.Danger, pal.DangerSoft, pal.DangerText, locales.WorktreePrunableBadge())
		case wt.Dirty:
			count := wt.Modified
			if count <= 0 {
				count = 1
			}
			chip(style.Palette.Warning, pal.WarningSoft, pal.WarningText, locales.WorktreeStatusDirty(count))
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
			chip(style.Palette.Success, pal.SuccessSoft, pal.SuccessText, lbl)
		default:
			ui.Text("-").Style(style.FontSize(12), style.TextColor(pal.TextFaint))
		}
	}

	renderActivity := func() {
		ports := a.worktreePorts(wt.Path)
		agents := a.worktreeAgents(wt.Path)
		if len(ports) == 0 && len(agents) == 0 {
			ui.Text(locales.WorktreeActivityIdle()).Style(style.FontSize(12), style.TextColor(pal.TextFaint))
			return
		}
		ui.Row().Style(style.Gap(4), style.Wrap(true), style.Align(style.Center)).Children(func() {
			for i, ag := range agents {
				session := ag
				name := agentTitle(session.Agent)
				if name == "" {
					name = session.Agent
				}
				tip := locales.WorktreeAgentTooltip(name)
				ui.ButtonBase().Key(rowKey+"-ag-"+strconv.Itoa(i)).Style(style.Direction(style.Horizontal), style.Gap(4), style.Padding(2, 7), style.Radius(999), style.Align(style.Center), style.Background(pal.SuccessSoft)).Label(tip).Tooltip(tip).
					OnClick(func() {
						if slices.ContainsFunc(a.agents(), func(x inventory.Agent) bool { return x.ID == session.Agent }) {
							a.Go(agentPath(session.Agent))
						} else {
							a.Go("/ai/agents")
						}
					}).Children(func() {
					ui.Box().Style(style.Width(6), style.Height(6), style.Radius(3), style.Background(style.Palette.Success))
					ui.Text(name).Style(style.FontSize(11), style.FontWeight(500), style.TextColor(pal.SuccessText), style.SingleLine(true))
					ui.Icon(Icon("arrow-up-right")).Style(style.Width(11), style.Height(11), style.TextColor(pal.SuccessText))
				})
			}
			for i, port := range ports {
				pt := port
				ui.ButtonBase().Key(rowKey+"-port-"+strconv.Itoa(i)).Style(style.Padding(2, 6), style.Radius(6), style.Background(pal.Subtle), style.BorderWidth(1), style.BorderColor(pal.Line)).
					Label(pt).OnClick(func() {
					a.Go(portsPathWithFilter(strings.TrimPrefix(pt, ":")))
				}).Children(func() {
					ui.Text(pt).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
				})
			}
		})
	}

	renderArtifacts := func() {
		if wt.ArtifactBytes <= 0 {
			ui.Text(locales.WorktreeArtifactsNone()).Style(style.FontSize(12), style.TextColor(pal.TextFaint))
			return
		}
		tip := strings.Join(wt.ArtifactNames, ", ")
		txt := ui.Text(ops.FormatSize(wt.ArtifactBytes)).Style(style.Font(FontMono), style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
		if tip != "" {
			txt.Tooltip(tip)
		}
	}

	renderActions := func() {
		ui.Row().Style(style.Gap(4), style.Align(style.Center)).Children(func() {
			if a.canOpenFile() {
				iconButton("external-link", locales.OpenInEditor()).
					Disabled(wt.Prunable).OnClick(func() {
					a.openFile(wt.Path)
				})
			}
			if a.OpenTerminalInDir != nil {
				iconButton("terminal", locales.ProjectOpenTerminal()).
					Disabled(wt.Prunable).OnClick(func() {
					a.OpenTerminalInDir(wt.Path, func(err error) {
						if err != nil {
							a.planErr = err.Error()
							a.Notify()
						}
					})
				})
			}
			if a.Shell != nil {
				iconButton("folder-open", showInFolder()).
					Disabled(wt.Prunable).OnClick(func() {
					a.Shell.ShowItemInFolder(wt.Path)
				})
			}
			if a.BuildPlan != nil {
				if wt.Prunable {
					iconButton("brush-cleaning", locales.WorktreePruneBtn()).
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
					iconButton("trash-2", locales.WorktreeRemoveAction()).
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
		ui.Column().Key(rowKey).Style(style.Gap(8), style.Padding(12, 16), style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0)).Children(func() {
			ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				ui.Box().Style(style.Grow(1), style.MinWidth(0)).Children(renderBranch)
				renderActions()
			})
			clipped(displayPath).Style(style.Font(FontMono), style.FontSize(11.5), style.TextColor(style.Palette.TextMuted)).Tooltip(wt.Path)
			ui.Row().Style(style.Gap(10), style.Wrap(true), style.Align(style.Center)).Children(func() {
				renderStatus()
				renderActivity()
				renderArtifacts()
			})
		})
		return
	}

	ui.Row().Key(rowKey).Style(style.Gap(12), style.Padding(10, 16), style.MinHeight(52), style.BorderColor(pal.Line), style.Align(style.Center), style.BorderWidth(1, 0, 0, 0)).Children(func() {
		ui.Box().Style(style.Width(175), style.NoShrink(true)).Children(renderBranch)
		clipped(displayPath).Style(style.Font(FontMono), style.FontSize(11.5), style.TextColor(style.Palette.TextMuted), style.Grow(1), style.MinWidth(0)).Tooltip(wt.Path)
		ui.Row().Style(style.Width(135), style.NoShrink(true), style.Align(style.Center)).Children(renderStatus)
		ui.Row().Style(style.Width(155), style.NoShrink(true), style.Align(style.Center)).Children(renderActivity)
		ui.Row().Style(style.Width(84), style.NoShrink(true), style.Align(style.Center)).Children(renderArtifacts)
		ui.Row().Style(style.Width(128), style.NoShrink(true), style.Align(style.Center), style.Justify(style.End)).Children(renderActions)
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

func (a *App) newWorktreeDialogView() {
	openSig := boundSignal(func() bool {
		a.readGeneral()
		return a.worktreeDlg != nil && a.worktreeDlg.open
	}, func(v bool) {
		if !v && a.worktreeDlg != nil {
			a.worktreeDlg.open = false
			a.worktreeDlg = nil
			a.Notify()
		}
	})

	dialogBase(openSig, func(backdrop, panel ui.Element) {
		st := a.worktreeDlg
		if st == nil {
			return
		}
		closeDlg := func() {
			st.open = false
			if a.worktreeDlg == st {
				a.worktreeDlg = nil
			}
			a.Notify()
		}

		modeSig := ui.NewSignal(st.mode)
		branchSig := ui.NewSignal(st.branch)
		existingBranchSig := ui.NewSignal(st.existingBranch)
		baseBranchSig := ui.NewSignal(st.baseBranch)
		pathPresetSig := ui.NewSignal(st.pathPreset)
		targetPathSig := ui.NewSignal(st.targetPath)
		copyEnvSig := ui.NewSignal(st.copyEnv)
		envModeSig := ui.NewSignal(st.envMode)
		runPrepareSig := ui.NewSignal(st.runPrepare)

		type worktreeSync struct {
			mode, pathPreset, envMode                      int
			branch, existingBranch, baseBranch, targetPath string
			copyEnv, runPrepare                            bool
		}
		ui.Watch(func() worktreeSync {
			a.readGeneral()
			return worktreeSync{
				mode:           st.mode,
				branch:         st.branch,
				existingBranch: st.existingBranch,
				baseBranch:     st.baseBranch,
				pathPreset:     st.pathPreset,
				targetPath:     st.targetPath,
				copyEnv:        st.copyEnv,
				envMode:        st.envMode,
				runPrepare:     st.runPrepare,
			}
		}, func(s, _ worktreeSync) {
			modeSig.Set(s.mode)
			branchSig.Set(s.branch)
			existingBranchSig.Set(s.existingBranch)
			baseBranchSig.Set(s.baseBranch)
			pathPresetSig.Set(s.pathPreset)
			targetPathSig.Set(s.targetPath)
			copyEnvSig.Set(s.copyEnv)
			envModeSig.Set(s.envMode)
			runPrepareSig.Set(s.runPrepare)
		})

		type worktreeAutoKey struct {
			preset int
			branch string
		}
		ui.Watch(func() worktreeAutoKey {
			a.readGeneral()
			mode := modeSig.Get()
			preset := pathPresetSig.Get()
			activeBranch := strings.TrimSpace(branchSig.Get())
			if mode == 1 {
				activeBranch = strings.TrimSpace(existingBranchSig.Get())
			}
			return worktreeAutoKey{preset: preset, branch: activeBranch}
		}, func(k, _ worktreeAutoKey) {
			autoKey := strconv.Itoa(k.preset) + "\x00" + k.branch
			if autoKey != st.lastAutoKey {
				st.lastAutoKey = autoKey
				computed := ops.DefaultWorktreePath(st.repoDir, k.branch, k.preset == 1)
				if !st.pathEdited || strings.TrimSpace(st.targetPath) == "" || st.targetPath == st.autoPath {
					st.targetPath = computed
					st.autoPath = computed
					st.pathEdited = false
					if targetPathSig.Peek() != computed {
						targetPathSig.Set(computed)
					}
				}
			}
		})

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
			closeDlg()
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

		canSubmit := func() bool {
			activeBranch := strings.TrimSpace(branchSig.Get())
			if modeSig.Get() == 1 {
				activeBranch = strings.TrimSpace(existingBranchSig.Get())
			}
			return activeBranch != "" && strings.TrimSpace(targetPathSig.Get()) != ""
		}

		branchesList := func() []string {
			a.readGeneral()
			return st.branches
		}
		hasBranches := func() bool {
			return len(branchesList()) > 0
		}

		winSize := ui.Current().Size()
		bodyMaxH := func() float32 {
			return min(float32(480), max(float32(220), winSize.Get().Height-220))
		}

		styleDialogPanel(backdrop, panel, 540)
		ui.Column().Children(func() {
			dialogHeader(locales.WorktreeDialogTitle(), locales.WorktreeDialogNote(), "wt-x", closeDlg)

			ui.ScrollView().Key("new-worktree-scroll").Style(style.MaxHeight(bodyMaxH)).Children(func() {
				ui.Column().Style(style.Gap(14), style.Padding(16, dialogPadX)).Children(func() {
					segments("wt-mode-seg", modeSig, []segment{
						{locales.WorktreeModeNew(), ""},
						{locales.WorktreeModeExisting(), ""},
					}).OnChange(func() { st.mode = modeSig.Peek() })

					ui.Show(func() bool { return modeSig.Get() == 0 }, func() {
						ui.Row().Style(style.Gap(10)).Children(func() {
							ui.Column().Style(style.Grow(2), style.MinWidth(0), style.Gap(4)).Children(func() {
								ui.Text(locales.WorktreeBranchLabel()).Style(style.FontSize(12), style.FontWeight(500))
								ui.TextInput(branchSig).
									OnChange(func() { st.branch = branchSig.Peek() }).
									Placeholder(locales.WorktreeBranchPlaceholder()).
									OnSubmit(submit).
									Key("wt-branch-input").
									Style(style.Height(controlHeight), style.Width(style.Fill)).
									AutoFocus()
							})
							ui.Show(hasBranches, func() {
								ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(4)).Children(func() {
									ui.Text(locales.WorktreeBaseLabel()).Style(style.FontSize(12), style.FontWeight(500))
									styledSelect(baseBranchSig, branchesList).
										Label(locales.WorktreeBaseLabel()).Style(style.Width(style.Fill)).
										OnChange(func() { st.baseBranch = baseBranchSig.Peek() })
								})
							})
						})
					}, func() {
						ui.Column().Style(style.Gap(4)).Children(func() {
							ui.Text(locales.WorktreeBranchLabel()).Style(style.FontSize(12), style.FontWeight(500))
							ui.Show(hasBranches, func() {
								styledSelect(existingBranchSig, branchesList).
									Label(locales.WorktreeBranchLabel()).Style(style.Width(style.Fill)).
									OnChange(func() { st.existingBranch = existingBranchSig.Peek() })
							}, func() {
								ui.TextInput(existingBranchSig).
									OnChange(func() { st.existingBranch = existingBranchSig.Peek() }).
									Placeholder(locales.WorktreeBranchPlaceholder()).
									OnSubmit(submit).
									Key("wt-existing-input").
									Style(style.Height(controlHeight), style.Width(style.Fill))
							})
						})
					})

					ui.Column().Style(style.Gap(6)).Children(func() {
						ui.Text(locales.WorktreePathPresetLabel()).Style(style.FontSize(12), style.FontWeight(500))
						segments("wt-preset-seg", pathPresetSig, []segment{
							{locales.WorktreePathSibling(), ""},
							{locales.WorktreePathNested(), ""},
						}).OnChange(func() { st.pathPreset = pathPresetSig.Peek() })
					})

					ui.Column().Style(style.Gap(4)).Children(func() {
						ui.Text(locales.WorktreePathLabel()).Style(style.FontSize(12), style.FontWeight(500))
						ui.TextInput(targetPathSig).
							OnChange(func() {
								v := targetPathSig.Peek()
								st.targetPath = v
								st.pathEdited = strings.TrimSpace(v) != "" && v != st.autoPath
							}).
							OnSubmit(submit).
							Key("wt-target-path").
							Style(style.Height(controlHeight), style.Width(style.Fill))
					})

					if st.hasEnv {
						ui.Column().Style(style.Gap(8), style.Padding(10, 12), style.Radius(8), style.Background(pal.Subtle), style.BorderWidth(1), style.BorderColor(pal.Line)).Children(func() {
							ui.Checkbox(copyEnvSig, locales.WorktreeCopyEnv()).Key("wt-copy-env").
								OnChange(func() { st.copyEnv = copyEnvSig.Peek() })
							ui.Show(copyEnvSig.Get, func() {
								segments("wt-env-mode", envModeSig, []segment{
									{locales.WorktreeCopyEnvCopy(), ""},
									{locales.WorktreeCopyEnvSymlink(), ""},
								}).OnChange(func() { st.envMode = envModeSig.Peek() })
							})
							ui.Text(locales.WorktreeCopyEnvHint()).Style(style.FontSize(11.5), style.TextColor(style.Palette.TextMuted))
						})
					}

					ui.Checkbox(runPrepareSig, locales.WorktreeRunPrepare()).Key("wt-run-prepare").
						OnChange(func() { st.runPrepare = runPrepareSig.Peek() })
				})
			})

			ui.Show(func() bool {
				a.readGeneral()
				return st.err != ""
			}, func() {
				ui.Text(func() string {
					a.readGeneral()
					return st.err
				}).Style(style.FontSize(12), style.TextColor(pal.WarningText), style.Padding(0, dialogPadX, 8, dialogPadX))
			})

			dialogFooter(func() {
				ui.Button(locales.Cancel()).Key("wt-cancel").Style(style.Height(controlHeight)).OnClick(closeDlg)
				ui.PrimaryButton(locales.WorktreeCreateAction()).Key("wt-submit").Style(style.Height(controlHeight)).
					Disabled(func() bool { return !canSubmit() }).OnClick(submit)
			})
		})
	})
}
