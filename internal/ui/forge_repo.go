package ui

import (
	"cmp"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"github.com/Blinks44/hearth/internal/forge"
	"github.com/Blinks44/hearth/internal/kube"
	"github.com/Blinks44/hearth/internal/projects"
	"github.com/Blinks44/hearth/internal/store"
	"github.com/Blinks44/hearth/locales"
)

// forgeRepoView renders the shared PR/MR + Pipelines & ANSI Job Logs view.
// When localProj is non-nil (called from the Projects › GitHub/GitLab tab),
// it also wires "Open in Worktree" for non-current branches and defaults
// "+ New PR/MR" to the project's active Git branch.
func (a *App) forgeRepoView(host store.ForgeHost, repo string, localProj *projects.Project) {
	s := &a.forge.repo

	if s.hostID != host.ID || s.repo != repo {
		a.stopForgeLiveStreams()
		*s = forgeRepoState{
			hostID: host.ID,
			repo:   repo,
			tab:    s.tab,
		}
	}

	// Ensure data for active sub-tab is loaded on demand.
	if s.tab == 0 {
		a.stopForgePipelinePoll()
		a.ensureForgePRsLoaded(host, repo)
	} else {
		a.ensureForgePipelinesLoaded(host, repo)
	}

	tabSig := boundSignal(
		func() int { a.readForge(); return s.tab },
		func(next int) {
			if s.tab != next {
				s.tab = next
				if next == 1 {
					a.ensureForgePipelinesLoaded(host, repo)
				} else {
					a.stopForgePipelinePoll()
					a.ensureForgePRsLoaded(host, repo)
				}
				a.NotifyForge()
			}
		},
	)
	prFilterSig := boundSignal(
		func() int { a.readForge(); return s.prFilter },
		func(next int) {
			if s.prFilter != next {
				s.prFilter = next
				s.prsLoadedKey = ""
				s.selectedPR = 0
				s.detail = nil
				s.detailKey = ""
				a.ensureForgePRsLoaded(host, repo)
				a.NotifyForge()
			}
		},
	)

	// Top bar: [PR/MR | Pipelines] + filters / actions.
	ui.Row().Style(style.NoShrink(true), style.Gap(10), style.Align(style.Center), style.Wrap(true)).Children(func() {
		ui.DynamicOn(func() int {
			a.readForge()
			return len(s.prs)
		}, func(n int) {
			prCount := ""
			if n > 0 {
				prCount = strconv.Itoa(n)
			}
			segments("forge-repo-tabs", tabSig, []segment{
				{forgePRTabLabel(host.Kind), prCount},
				{locales.ForgeTabPipelines(), ""},
			})
		})

		ui.Show(func() bool { return tabSig.Get() == 0 }, func() {
			segments("forge-pr-filters", prFilterSig, []segment{
				{locales.ForgeFilterOpen(), ""},
				{locales.ForgeFilterMine(), ""},
				{locales.ForgeFilterReview(), ""},
				{locales.ForgeFilterMerged(), ""},
			})
		})

		ui.Box().Style(style.Grow(1), style.MinWidth(0))

		if localProj != nil {
			branch := ""
			if localProj.Git != nil {
				branch = localProj.Git.Branch
			}
			btnLabel := func() string {
				a.readForge()
				lbl := "+ " + forgeNewPRLabel(host.Kind)
				hasBranchPR := false
				if branch != "" {
					for _, pr := range s.prs {
						if pr.State == "open" && pr.SourceBranch == branch {
							hasBranchPR = true
							break
						}
					}
				}
				if branch != "" && !hasBranchPR && branch != "main" && branch != "master" {
					if host.Kind == store.ForgeKindGitLab {
						lbl = "+ " + locales.ForgeNewMRFromBranch(branch)
					} else {
						lbl = "+ " + locales.ForgeNewPRFromBranch(branch)
					}
				}
				return lbl
			}
			ui.Button(btnLabel).Key("forge-proj-new-pr").Style(style.Height(controlHeight), style.NoShrink(true)).OnClick(func() {
				a.openForgeCreatePRDialog(host, repo, branch, cmp.Or(a.forgeDefaultBranch(repo), "main"))
			})
			headerRefreshButton("forge-proj-refresh", locales.KubeClusterRefresh(),
				func() bool {
					a.readForge()
					return s.prsLoading || s.pipesLoading || s.jobsLoading
				}, false, func() {
					a.refreshForgeRepo(host, repo)
				})
		}
	})

	ui.DynamicOn(func() string {
		a.readForge()
		return s.actionErr
	}, func(msg string) {
		if msg != "" {
			warningRow(msg)
		}
	})

	ui.DynamicOn(tabSig.Get, func(tab int) {
		if tab == 0 {
			a.forgePRsView(host, repo, localProj)
		} else {
			a.forgePipelinesView(host, repo)
		}
	})

	// Inside Projects (canvasScroll), dock the collapsible log drawer below the
	// repo view; on the full forgeHostRepoPage it docks flush at window bottom.
	if localProj != nil {
		ui.Show(func() bool {
			a.readForge()
			return s.logOpen && s.selectedJob > 0
		}, func() {
			a.forgeJobLogDrawerView(host, repo)
		})
	}
}

// forgeDefaultBranch resolves the repository's default branch from loaded repo
// metadata, PR target branches, or pipeline refs (returning "" when unknown).
func (a *App) forgeDefaultBranch(repo string) string {
	for _, r := range a.forge.repos {
		if r.FullName == repo && r.DefaultBranch != "" {
			return r.DefaultBranch
		}
	}
	for _, pr := range a.forge.repo.prs {
		if pr.TargetBranch != "" {
			return pr.TargetBranch
		}
	}
	for _, cand := range []string{"main", "master"} {
		for _, p := range a.forge.repo.pipes {
			if p.Ref == cand {
				return cand
			}
		}
	}
	return ""
}

func (a *App) refreshForgeRepo(host store.ForgeHost, repo string) {
	s := &a.forge.repo
	s.prsLoadedKey = ""
	s.detailKey = ""
	s.pipesLoadedKey = ""
	s.jobsLoadedKey = ""
	s.actionErr = ""
	if s.tab == 0 {
		a.ensureForgePRsLoaded(host, repo)
		if s.selectedPR > 0 {
			a.ensureForgePRDetailLoaded(host, repo, s.selectedPR)
		}
	} else {
		a.ensureForgePipelinesLoaded(host, repo)
		if s.selectedPipe > 0 {
			a.ensureForgeJobsLoaded(host, repo, s.selectedPipe)
		}
	}
	a.NotifyForge()
}

func (a *App) currentPRFilter() forge.PRFilter {
	switch a.forge.repo.prFilter {
	case 1:
		return forge.PRFilter{State: "open", Scope: "authored"}
	case 2:
		return forge.PRFilter{State: "open", Scope: "review_requested"}
	case 3:
		return forge.PRFilter{State: "merged", Scope: "all"}
	default:
		return forge.PRFilter{State: "open", Scope: "all"}
	}
}

func (a *App) ensureForgePRsLoaded(host store.ForgeHost, repo string) {
	s := &a.forge.repo
	flt := a.currentPRFilter()
	key := fmt.Sprintf("%s|%s|%s|%s", host.ID, repo, flt.State, flt.Scope)
	if a.ForgeLoadPRs == nil || s.prsLoading || s.prsLoadedKey == key {
		return
	}
	s.prsLoading = true
	s.prsErr = ""
	a.NotifyForge()
	a.ForgeLoadPRs(host, repo, flt, func(prs []forge.PullRequest, err error) {
		if a.forge.repo.hostID != host.ID || a.forge.repo.repo != repo {
			return
		}
		s.prsLoading = false
		s.prsLoadedKey = key
		if err != nil {
			s.prsErr = err.Error()
			a.NotifyForge()
			return
		}
		s.prs = prs
		if s.selectedPR == 0 && len(prs) > 0 {
			s.selectedPR = prs[0].Number
		}
		if s.selectedPR > 0 {
			a.ensureForgePRDetailLoaded(host, repo, s.selectedPR)
		}
		a.NotifyForge()
	})
}

func (a *App) ensureForgePRDetailLoaded(host store.ForgeHost, repo string, number int) {
	s := &a.forge.repo
	key := fmt.Sprintf("%s|%s|%d", host.ID, repo, number)
	if number <= 0 || a.ForgeLoadPRDetail == nil || s.detailLoading || s.detailKey == key {
		return
	}
	s.detailLoading = true
	s.detailErr = ""
	a.NotifyForge()
	a.ForgeLoadPRDetail(host, repo, number, func(detail forge.PRDetail, err error) {
		if a.forge.repo.hostID != host.ID || a.forge.repo.repo != repo || a.forge.repo.selectedPR != number {
			return
		}
		s.detailLoading = false
		s.detailKey = key
		if err != nil {
			s.detailErr = err.Error()
			a.NotifyForge()
			return
		}
		s.detail = &detail
		a.NotifyForge()
	})
}

func (a *App) ensureForgePipelinesLoaded(host store.ForgeHost, repo string) {
	s := &a.forge.repo
	ref := s.pipeRefFilter
	key := host.ID + "|" + repo + "|" + ref
	if a.ForgeLoadPipelines == nil || s.pipesLoading || s.pipesLoadedKey == key {
		return
	}
	s.pipesLoading = true
	s.pipesErr = ""
	a.NotifyForge()
	a.ForgeLoadPipelines(host, repo, ref, func(pipes []forge.Pipeline, err error) {
		if a.forge.repo.hostID != host.ID || a.forge.repo.repo != repo || a.forge.repo.pipeRefFilter != ref {
			return
		}
		s.pipesLoading = false
		s.pipesLoadedKey = key
		if err != nil {
			s.pipesErr = err.Error()
			a.NotifyForge()
			return
		}
		s.pipes = pipes
		foundSelected := false
		for _, p := range pipes {
			if p.ID == s.selectedPipe {
				foundSelected = true
				break
			}
		}
		if !foundSelected {
			s.selectedPipe = 0
			s.jobsLoadedKey = ""
			s.jobs = nil
			if len(pipes) > 0 {
				s.selectedPipe = pipes[0].ID
			}
		}
		if s.selectedPipe > 0 {
			a.ensureForgeJobsLoaded(host, repo, s.selectedPipe)
		}
		a.NotifyForge()
	})
}

func (a *App) ensureForgeJobsLoaded(host store.ForgeHost, repo string, pipelineID int64) {
	s := &a.forge.repo
	key := fmt.Sprintf("%s|%s|%d", host.ID, repo, pipelineID)
	if pipelineID <= 0 || a.ForgeLoadPipelineJobs == nil || s.jobsLoading || s.jobsLoadedKey == key {
		return
	}
	s.jobsLoading = true
	s.jobsErr = ""
	a.NotifyForge()
	a.ForgeLoadPipelineJobs(host, repo, pipelineID, func(jobs []forge.Job, err error) {
		if a.forge.repo.hostID != host.ID || a.forge.repo.repo != repo || a.forge.repo.selectedPipe != pipelineID {
			return
		}
		s.jobsLoading = false
		s.jobsLoadedKey = key
		if err != nil {
			s.jobsErr = err.Error()
			a.NotifyForge()
			return
		}
		s.jobs = jobs
		a.syncForgePipelinePoll(host, repo, pipelineID)
		a.NotifyForge()
	})
}

func (a *App) syncForgePipelinePoll(host store.ForgeHost, repo string, pipelineID int64) {
	s := &a.forge.repo
	inPipeView := s.tab == 1 || (s.tab == 0 && s.detailSubtab == 3)
	if a.ForgeStartPipelinePoll == nil || !inPipeView || pipelineID <= 0 {
		a.stopForgePipelinePoll()
		return
	}
	active := false
	for _, j := range s.jobs {
		if j.Status == forge.StatusRunning || j.Status == forge.StatusPending {
			active = true
			break
		}
	}
	if !active {
		a.stopForgePipelinePoll()
		return
	}
	key := fmt.Sprintf("%s|%s|%d", host.ID, repo, pipelineID)
	if s.pollKey == key && s.pollStop != nil {
		return
	}
	a.stopForgePipelinePoll()
	s.pollKey = key
	s.pollStop = a.ForgeStartPipelinePoll(host, repo, pipelineID, func(jobs []forge.Job, err error) {
		if a.forge.repo.hostID != host.ID || a.forge.repo.repo != repo || a.forge.repo.selectedPipe != pipelineID {
			return
		}
		if err == nil {
			s.jobs = jobs
			for _, j := range jobs {
				if j.ID == s.selectedJob {
					wasLive := s.selectedJobSt == forge.StatusRunning || s.selectedJobSt == forge.StatusPending
					s.selectedJobSt = j.Status
					s.selectedJobDr = j.DurationSec
					nowDone := j.Status != forge.StatusRunning && j.Status != forge.StatusPending
					if wasLive && nowDone && s.logOpen {
						// Do one final non-live fetch to capture the tail and mark ended.
						a.openForgeJobLog(host, repo, j)
					}
					break
				}
			}
			a.syncForgePipelinePoll(host, repo, pipelineID)
			a.NotifyForge()
		}
	})
}

func (a *App) stopForgePipelinePoll() {
	if a.forge.repo.pollStop != nil {
		a.forge.repo.pollStop()
		a.forge.repo.pollStop = nil
	}
	a.forge.repo.pollKey = ""
}

func (a *App) openForgeJobLog(host store.ForgeHost, repo string, job forge.Job) {
	s := &a.forge.repo
	if s.logStop != nil {
		s.logStop()
		s.logStop = nil
	}
	s.selectedJob = job.ID
	s.selectedJobNm = job.Name
	s.selectedJobSt = job.Status
	s.selectedJobRn = job.Runner
	s.selectedJobDr = job.DurationSec
	s.logOpen = true
	s.logDrawer.collapsed = false
	s.log = logView{endedNote: locales.ForgeJobLogEnded()}
	s.logLoading = true
	a.NotifyForge()
	a.NotifyDrawers()
	if a.ForgeStreamJobLog == nil {
		s.logLoading = false
		a.NotifyForge()
		return
	}
	jobID := job.ID
	live := job.Status == forge.StatusRunning || job.Status == forge.StatusPending
	s.logStop = a.ForgeStreamJobLog(host, repo, jobID, live, func(lines []kube.LogLine) {
		if a.forge.repo.selectedJob != jobID {
			return
		}
		s.logLoading = false
		s.log.addLines(lines)
		a.NotifyForge()
		a.NotifyDrawers()
	}, func(err error) {
		if a.forge.repo.selectedJob != jobID {
			return
		}
		s.logLoading = false
		s.log.ended = true
		s.log.err = err
		a.NotifyForge()
		a.NotifyDrawers()
	})
}

func (a *App) forgePRsView(host store.ForgeHost, repo string, localProj *projects.Project) {
	c := ui.Current()
	s := &a.forge.repo
	prefix := forgePRPrefix(host.Kind)
	isNarrow := narrowReader()

	if s.selectedPR > 0 {
		a.ensureForgePRDetailLoaded(host, repo, s.selectedPR)
	}

	prPickerSig := boundSignal(
		func() bool { a.readForge(); return s.prPickerOpen },
		func(v bool) { s.prPickerOpen = v; a.NotifyForge() },
	)
	detailSubtabSig := boundSignal(
		func() int { a.readForge(); return s.detailSubtab },
		func(next int) {
			prev := s.detailSubtab
			s.detailSubtab = next
			if next == 3 && prev != 3 && s.detail != nil {
				if s.detail.HeadPipelineID > 0 {
					s.selectedPipe = s.detail.HeadPipelineID
					a.ensureForgeJobsLoaded(host, repo, s.detail.HeadPipelineID)
				} else {
					a.ensureForgePipelinesLoaded(host, repo)
				}
			}
			a.NotifyForge()
		},
	)

	ui.DynamicOn(func() string {
		a.readForge()
		return s.prsErr
	}, func(msg string) {
		if msg != "" {
			warningRow(msg)
		}
	})

	selectPR := func(pr forge.PullRequest) {
		s.selectedPR = pr.Number
		s.prPickerOpen = false
		s.detailKey = ""
		s.detail = nil
		a.ensureForgePRDetailLoaded(host, repo, pr.Number)
		a.NotifyForge()
	}

	renderListItems := func(onPick func(forge.PullRequest)) {
		type prListStateKey struct {
			loading bool
			empty   bool
			sig     string
		}
		ui.DynamicOn(func() prListStateKey {
			a.readForge()
			return prListStateKey{
				loading: s.prsLoading && len(s.prs) == 0,
				empty:   len(s.prs) == 0,
				sig:     forgePRsKey(s.prs),
			}
		}, func(k prListStateKey) {
			if k.loading {
				ui.Row().Style(style.Padding(20, 14), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
					ui.Text(locales.ForgeLoading()).Style(style.FontSize(12.5), style.TextColor(style.Palette.TextMuted))
				})
				return
			}
			if k.empty {
				ui.Row().Style(style.Padding(20, 14), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
					ui.Text(locales.ForgeNoPRsEmpty()).Style(style.FontSize(12.5), style.TextColor(style.Palette.TextMuted))
				})
				return
			}
			for _, item := range s.prs {
				pr := item
				isActive := func() bool { a.readForge(); return pr.Number == s.selectedPR }
				row := ui.ButtonBase().Key("forge-pr-item:"+strconv.Itoa(pr.Number)).
					Label(pr.Title).
					Style(
						style.Direction(style.Vertical), style.Width(style.Fill), style.Align(style.Start),
						style.Padding(10, 12), style.Gap(4), style.Radius(9),
						style.BorderWidth(1),
						style.When(isActive, style.Background(pal.AccentSoft), style.BorderColor(Accent.Alpha(0.35))),
						style.When(func() bool { return !isActive() }, style.BorderColor(style.Transparent), style.Hover(style.Background(pal.RowHover))),
					).
					OnClick(func() { onPick(pr) })
				row.Children(func() {
					ui.Row().Style(style.Width(style.Fill), style.Gap(6), style.Align(style.Center)).Children(func() {
						ui.Text(prefix+strconv.Itoa(pr.Number)).Style(
							style.Font(FontMono), style.FontSize(11), style.FontWeight(700), style.SingleLine(true),
							style.When(isActive, style.TextColor(pal.AccentInk)),
							style.When(func() bool { return !isActive() }, style.TextColor(style.Palette.TextMuted)),
						)
						if age := forgeRelativeAge(c.Now(), pr.UpdatedAt); age != "" {
							ui.Text(age).Style(style.Font(FontMono), style.FontSize(10.5), style.TextColor(pal.TextFaint), style.SingleLine(true))
						}
						if pr.Draft {
							aiTag(locales.ForgeBadgeDraft(), pal.Muted, style.Palette.TextMuted)
						}
						ui.Box().Style(style.Grow(1), style.MinWidth(0))
						if lbl, bg, fg := forgeStatusVisual(pr.PipelineStatus); lbl != "" {
							aiTag(lbl, bg, fg)
						}
					})
					clipped(pr.Title).Style(style.FontSize(12.5), style.FontWeight(600), style.TextColor(style.Palette.Text))
					if pr.Author != "" || pr.SourceBranch != "" {
						ui.Row().Style(style.Width(style.Fill), style.Gap(5), style.Align(style.Center)).Children(func() {
							if pr.Author != "" {
								ui.Text("@"+pr.Author).Style(style.Font(FontMono), style.FontSize(11), style.FontWeight(500), style.TextColor(style.Palette.TextMuted), style.NoShrink(true), style.SingleLine(true))
							}
							if pr.Author != "" && pr.SourceBranch != "" {
								ui.Text("·").Style(style.FontSize(11), style.TextColor(pal.TextFaint), style.NoShrink(true), style.SingleLine(true))
							}
							if pr.SourceBranch != "" {
								clipped(pr.SourceBranch).Style(style.Grow(1), style.MinWidth(0), style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint))
							}
						})
					}
				})
			}
		})
	}

	renderDetail := func() {
		scrollIsland("forge-pr-detail-scroll", nil, func() {
			type detailKey struct {
				selectedPR int
				detailErr  string
				detail     *forge.PRDetail
			}
			ui.DynamicOn(func() detailKey {
				a.readForge()
				return detailKey{
					selectedPR: s.selectedPR,
					detailErr:  s.detailErr,
					detail:     s.detail,
				}
			}, func(k detailKey) {
				if k.selectedPR == 0 {
					ui.Row().Style(style.Padding(28, 20), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
						ui.Text(locales.ForgeSelectPRPrompt()).Style(style.FontSize(13), style.TextColor(style.Palette.TextMuted))
					})
					return
				}
				if k.detailErr != "" {
					ui.Column().Style(style.Padding(16, 16)).Children(func() { warningRow(k.detailErr) })
					return
				}
				if k.detail == nil {
					ui.Row().Style(style.Padding(28, 20), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
						ui.Text(locales.ForgeLoading()).Style(style.FontSize(13), style.TextColor(style.Palette.TextMuted))
					})
					return
				}
				d := k.detail
				ui.Column().Style(style.Width(style.Fill), style.Padding(16, 18), style.Gap(12)).Children(func() {
					// Title & metadata
					ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center)).Children(func() {
						ui.Text(prefix+strconv.Itoa(d.Number)).Style(style.Font(FontMono), style.FontSize(13), style.FontWeight(700), style.TextColor(pal.AccentInk), style.NoShrink(true))
						clipped(d.Title).Style(style.Grow(1), style.MinWidth(0), style.FontSize(15), style.FontWeight(700), style.TextColor(style.Palette.Text))
						if d.Draft {
							aiTag(locales.ForgeBadgeDraft(), pal.Muted, style.Palette.TextMuted)
						}
					})
					meta := fmt.Sprintf("%s → %s", d.SourceBranch, d.TargetBranch)
					if d.Author != "" {
						meta += " · @" + d.Author
					}
					if age := forgeRelativeAge(c.Now(), d.UpdatedAt); age != "" {
						meta += " · " + age
					}
					ui.Row().Style(style.Width(style.Fill), style.Gap(6), style.Align(style.Center)).Children(func() {
						clipped(meta).Style(style.Font(FontMono), style.FontSize(11.5), style.TextColor(style.Palette.TextMuted))
						if d.SourceBranch != "" {
							iconButton("copy", d.SourceBranch).OnClick(func() {
								c.WriteClipboard(d.SourceBranch)
							})
						}
					})

					// Status pills + streamlined action buttons (primary + secondary + overflow menu)
					ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center), style.Wrap(true)).Children(func() {
						if lbl, bg, fg := forgeStatusVisual(d.PipelineStatus); lbl != "" {
							ciBtn := ui.ButtonBase().Key("forge-det-ci").
								Label(lbl).
								Style(style.Padding(1, 6), style.Radius(5), style.Background(bg)).
								OnClick(func() {
									s.detailSubtab = 3
									if d.HeadPipelineID > 0 {
										s.selectedPipe = d.HeadPipelineID
										a.ensureForgeJobsLoaded(host, repo, d.HeadPipelineID)
									} else {
										a.ensureForgePipelinesLoaded(host, repo)
									}
									a.NotifyForge()
								})
							ciBtn.Children(func() {
								ui.Text(lbl).Style(style.FontSize(10.5), style.FontWeight(500), style.TextColor(fg), style.SingleLine(true))
							})
						}
						if d.Approvals > 0 || d.RequiredApprovals > 0 {
							appText := locales.ForgeApprovalsCount(d.Approvals)
							if d.RequiredApprovals > 0 {
								appText = fmt.Sprintf("%d/%d ✓", d.Approvals, d.RequiredApprovals)
							}
							aiTag(appText, pal.Subtle, style.Palette.Text)
						}
						if d.Additions > 0 || d.Deletions > 0 {
							aiTag(fmt.Sprintf("+%d −%d", d.Additions, d.Deletions), pal.Subtle, style.Palette.TextMuted)
						}

						ui.Box().Style(style.Grow(1), style.MinWidth(0))

						isBusy := func() bool { a.readForge(); return s.actionBusy }
						ui.Row().Style(style.Gap(iconActionGap), style.NoShrink(true), style.Align(style.Center)).Children(func() {
							// Project context action: Open in Worktree for another branch's PR/MR.
							if localProj != nil && d.SourceBranch != "" && (localProj.Git == nil || localProj.Git.Branch != d.SourceBranch) {
								kubeIconAction("git-branch", locales.ForgeOpenInWorktree()).OnClick(func() {
									a.openWorktreeForBranch(*localProj, d.SourceBranch)
								})
							}
							if d.State == "open" {
								if d.Draft {
									kubeIconAction("sparkles", locales.ForgeMarkReady()).Disabled(isBusy).OnClick(func() {
										a.markForgePRReady(host, repo, d.PullRequest)
									})
								}
								kubeIconAction("check", locales.ForgeApprove()).Disabled(isBusy).OnClick(func() {
									a.openForgeConfirmPR(forgeConfirmApprove, host, repo, d.PullRequest)
								})
								kubeIconAction("sliders-horizontal", locales.ForgeEditPR()).Disabled(isBusy).OnClick(func() {
									a.openForgeEditPRDialog(host, repo, d.PullRequest)
								})
							}
							if d.WebURL != "" {
								kubeIconAction("external-link", locales.ForgeOpenInBrowser()).OnClick(func() {
									c.OpenURL(d.WebURL)
								})
							}
							if d.State == "open" {
								kubeDangerIconAction("circle-x", locales.ForgeClosePR()).Disabled(isBusy).OnClick(func() {
									a.openForgeConfirmPR(forgeConfirmClose, host, repo, d.PullRequest)
								})
								ui.PrimaryButton(locales.ForgeMerge()).Key("forge-det-merge").Style(style.Height(podActionHeight), style.NoShrink(true)).Disabled(isBusy).OnClick(func() {
									a.openForgeConfirmPR(forgeConfirmMerge, host, repo, d.PullRequest)
								})
							}
						})
					})

					ui.Box().Style(style.Width(style.Fill), style.Height(1), style.Background(pal.Line))

					// Subtabs: Overview / Diff / Comments / Pipeline
					pipeBadge := ""
					switch d.PipelineStatus {
					case forge.StatusSuccess:
						pipeBadge = "●"
					case forge.StatusFailed:
						pipeBadge = "✕"
					case forge.StatusRunning, forge.StatusPending:
						pipeBadge = "○"
					}
					segments("forge-det-subtabs", detailSubtabSig, []segment{
						{locales.ForgeSubtabOverview(), ""},
						{locales.ForgeSubtabDiff(len(d.Files)), ""},
						{locales.ForgeSubtabComments(len(d.Comments)), ""},
						{locales.ForgeTabPipelines(), pipeBadge},
					})

					ui.DynamicOn(detailSubtabSig.Get, func(sub int) {
						switch sub {
						case 1:
							a.forgePRDiffSubtab(d)
						case 2:
							a.forgePRCommentsSubtab(host, repo, d)
						case 3:
							a.forgePRPipelineSubtab(host, repo, d)
						default:
							a.forgePROverviewSubtab(host, repo, d)
						}
					})
				})
			})
		}, nil)
	}

	ui.Show(isNarrow, func() {
		ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Gap(10)).Children(func() {
			pickerLbl := func() string {
				a.readForge()
				lbl := locales.ForgePRPickerLabel(len(s.prs))
				if s.selectedPR > 0 {
					lbl = fmt.Sprintf("%s%d · %s", prefix, s.selectedPR, lbl)
				}
				return lbl
			}
			trigger := ui.ButtonBase().Key("forge-narrow-pr-picker").
				Label(pickerLbl).
				Style(
					style.Direction(style.Horizontal), style.Height(controlHeight), style.Padding(0, 10),
					style.Radius(8), style.Gap(6), style.Align(style.Center),
					style.Background(style.Palette.Surface), style.BorderWidth(1), style.BorderColor(pal.ControlBorder),
				).
				OnClick(func() {
					s.prPickerOpen = !s.prPickerOpen
					a.NotifyForge()
				})
			trigger.Children(func() {
				ui.Icon(Icon("git-branch")).Style(style.Width(13), style.Height(13), style.TextColor(style.Palette.TextMuted))
				ui.Text(pickerLbl).Style(style.FontSize(12), style.FontWeight(500), style.TextColor(style.Palette.Text), style.SingleLine(true))
				ui.Icon(Icon("chevron-down")).Style(style.Width(12), style.Height(12), style.TextColor(style.Palette.TextMuted))
			})
			styledPopover(trigger, prPickerSig, func() {
				ui.Column().Style(style.Width(320), style.MaxHeight(360), style.Gap(2)).Children(func() {
					renderListItems(selectPR)
				})
			})
			renderDetail()
		})
	}, func() {
		ui.Row().Style(style.Grow(1), style.MinHeight(0), style.Gap(12), style.Align(style.Stretch)).Children(func() {
			left := ui.Column().Key("forge-pr-list-rail").Style(style.Width(310), style.NoShrink(true), style.Height(style.Fill))
			scrollIslandSized(left, "forge-pr-list-scroll", nil, func() {
				ui.Column().Style(style.Padding(6, 6), style.Gap(4)).Children(func() {
					renderListItems(selectPR)
				})
			}, nil)
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Height(style.Fill)).Children(func() {
				renderDetail()
			})
		})
	})
}

type forgeMDImage struct {
	alt string
	url string
}

var forgeMDImageRe = regexp.MustCompile(`!\[([^\]]*)\]\(([^)\s]+)(?:\s+"[^"]*")?\)(?:\{[^}]*\})?`)

// forgeExtractMarkdownImages separates Markdown image tags (including GitLab's
// `{width="..." height="..."}` attribute blocks) from prose so markdown.View
// renders clean text while images are loaded asynchronously with host auth.
func forgeExtractMarkdownImages(raw string) (string, []forgeMDImage) {
	matches := forgeMDImageRe.FindAllStringSubmatch(raw, -1)
	if len(matches) == 0 {
		return raw, nil
	}
	imgs := make([]forgeMDImage, 0, len(matches))
	seen := map[string]bool{}
	for _, m := range matches {
		u := strings.TrimSpace(m[2])
		if u == "" || seen[u] {
			continue
		}
		seen[u] = true
		imgs = append(imgs, forgeMDImage{alt: strings.TrimSpace(m[1]), url: u})
	}
	cleaned := strings.TrimSpace(forgeMDImageRe.ReplaceAllString(raw, ""))
	return cleaned, imgs
}

func (a *App) ensureForgeImageLoaded(host store.ForgeHost, repo, rawURL string) *forgeImageEntry {
	s := &a.forge.repo
	resolved := forge.ResolveAssetURL(host, repo, rawURL)
	if resolved == "" {
		return nil
	}
	if s.images == nil {
		s.images = map[string]*forgeImageEntry{}
	}
	if e, ok := s.images[resolved]; ok {
		return e
	}
	e := &forgeImageEntry{loading: true}
	s.images[resolved] = e
	if a.ForgeFetchImage == nil {
		e.loading = false
		return e
	}
	a.ForgeFetchImage(host, repo, rawURL, func(data []byte, err error) {
		e.loading = false
		if err != nil {
			e.err = err.Error()
			a.NotifyForge()
			return
		}
		img, derr := ui.DecodeImage(data)
		if derr != nil {
			e.err = derr.Error()
			a.NotifyForge()
			return
		}
		e.img = img
		a.NotifyForge()
	})
	return e
}

func (a *App) forgeMarkdownWithImages(key string, host store.ForgeHost, repo, raw string) {
	c := ui.Current()
	cleaned, imgs := forgeExtractMarkdownImages(raw)
	if cleaned != "" {
		markdown.View(cleaned, &a.markdown)
	}
	if len(imgs) == 0 {
		return
	}
	ui.Row().Key(key+":imgs").Style(style.Width(style.Fill), style.Gap(10), style.Wrap(true), style.Align(style.Start)).Children(func() {
		for idx, item := range imgs {
			im := item
			resolved := forge.ResolveAssetURL(host, repo, im.url)
			a.ensureForgeImageLoaded(host, repo, im.url)
			alt := im.alt
			if alt == "" {
				alt = "screenshot"
			}
			card := ui.ButtonBase().Key(fmt.Sprintf("%s:img:%d", key, idx)).
				Label(alt).Tooltip(locales.ForgeOpenInBrowser()).
				Style(
					style.Direction(style.Vertical), style.Padding(6, 6), style.Gap(4),
					style.Radius(8), style.Background(style.Palette.Background),
					style.BorderWidth(1), style.BorderColor(pal.Line),
				).
				OnClick(func() {
					if resolved != "" {
						c.OpenURL(resolved)
					}
				})
			card.Children(func() {
				type imgStateKey struct {
					entry   *forgeImageEntry
					loading bool
					hasImg  bool
				}
				ui.DynamicOn(func() imgStateKey {
					a.readForge()
					entry := a.forge.repo.images[resolved]
					if entry == nil {
						return imgStateKey{}
					}
					return imgStateKey{entry: entry, loading: entry.loading, hasImg: entry.img != nil}
				}, func(k imgStateKey) {
					entry := k.entry
					switch {
					case entry != nil && entry.img != nil:
						img := entry.img
						w, h := ui.ImageSize(img)
						const maxW float32 = 340
						const maxH float32 = 220
						if w > maxW && w > 0 {
							h = h * (maxW / w)
							w = maxW
						}
						if h > maxH && h > 0 {
							w = w * (maxH / h)
							h = maxH
						}
						if w < 40 {
							w = 160
						}
						if h < 40 {
							h = 100
						}
						ui.Image(func() ui.ImageSource { return img }).Style(style.Width(w), style.Height(h), style.Radius(6))
					case entry != nil && entry.loading:
						ui.Box().Style(style.Width(180), style.Height(96), style.Radius(6), style.Background(pal.Muted), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
							ui.Text(locales.ForgeLoading()).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
						})
					default:
						ui.Row().Style(style.Padding(8, 10), style.Gap(6), style.Align(style.Center)).Children(func() {
							ui.Icon(Icon("external-link")).Style(style.Width(12), style.Height(12), style.TextColor(style.Palette.TextMuted))
							clipped(alt).Style(style.FontSize(11.5), style.TextColor(style.Palette.TextMuted), style.MaxWidth(220))
						})
					}
					if entry != nil && entry.img != nil && im.alt != "" {
						clipped(im.alt).Style(style.FontSize(10.5), style.TextColor(pal.TextFaint), style.MaxWidth(320))
					}
				})
			})
		}
	})
}

func (a *App) forgePROverviewSubtab(host store.ForgeHost, repo string, d *forge.PRDetail) {
	c := ui.Current()
	if len(d.Labels) > 0 {
		ui.Row().Style(style.Gap(6), style.Wrap(true)).Children(func() {
			for _, lbl := range d.Labels {
				aiTag(lbl, pal.Muted, style.Palette.TextMuted)
			}
		})
	}
	desc := strings.TrimSpace(d.Description)
	if desc == "" {
		ui.Text(locales.ForgeNoDescription()).Style(style.FontSize(12.5), style.TextColor(style.Palette.TextMuted))
	} else {
		ui.Column().Style(style.Width(style.Fill), style.Padding(12, 14), style.Gap(10), style.Radius(8), style.Background(pal.Subtle), style.BorderWidth(1), style.BorderColor(pal.Line)).Children(func() {
			a.forgeMarkdownWithImages(fmt.Sprintf("pr-desc-%d", d.Number), host, repo, desc)
		})
	}
	if d.WebURL != "" {
		infoBanner(locales.ForgeOpenBrowserForReview(), func() {
			ui.Button(locales.ForgeOpenInBrowser()).Key("forge-ov-browser").Style(style.Height(rowControlHeight), style.NoShrink(true)).OnClick(func() {
				c.OpenURL(d.WebURL)
			})
		})
	}
}

func (a *App) forgePRDiffSubtab(d *forge.PRDetail) {
	if len(d.Files) == 0 {
		ui.Text(locales.ForgeNoFiles()).Style(style.FontSize(12.5), style.TextColor(style.Palette.TextMuted))
		return
	}
	ui.Column().Style(style.Width(style.Fill), style.Gap(12)).Children(func() {
		for idx, f := range d.Files {
			file := f
			ui.Column().Key("forge-diff-file:"+strconv.Itoa(idx)).Style(style.Width(style.Fill), style.Radius(8), style.Overflow(style.Clip), style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(pal.Line)).Children(func() {
				ui.Row().Style(style.Width(style.Fill), style.Padding(8, 12), style.Gap(8), style.Align(style.Center), style.BorderColor(pal.Line), style.BorderWidth(0, 0, 1, 0)).Children(func() {
					clipped(file.Path).Style(style.Grow(1), style.MinWidth(0), style.Font(FontMono), style.FontSize(11.5), style.FontWeight(600), style.TextColor(style.Palette.Text))
					ui.Textf("+%d", file.Additions).Style(style.Font(FontMono), style.FontSize(11), style.FontWeight(600), style.TextColor(pal.SuccessText), style.NoShrink(true))
					ui.Textf("−%d", file.Deletions).Style(style.Font(FontMono), style.FontSize(11), style.FontWeight(600), style.TextColor(pal.DangerText), style.NoShrink(true))
				})
				if file.Patch != "" {
					ui.Column().Style(style.Width(style.Fill), style.Padding(6, 0)).Children(func() {
						lines := strings.Split(file.Patch, "\n")
						maxLines := min(len(lines), 160)
						for li := range maxLines {
							raw := lines[li]
							bg, fg := style.Transparent, style.Palette.Text
							switch {
							case strings.HasPrefix(raw, "@@"):
								bg, fg = pal.InfoSoft, pal.InfoText
							case strings.HasPrefix(raw, "+") && !strings.HasPrefix(raw, "+++"):
								bg, fg = pal.SuccessSoft, pal.SuccessText
							case strings.HasPrefix(raw, "-") && !strings.HasPrefix(raw, "---"):
								bg, fg = pal.DangerSoft, pal.DangerText
							default:
								fg = style.Palette.TextMuted
							}
							rowStyle := style.Of(style.Width(style.Fill), style.Padding(1, 12))
							if bg != style.Transparent {
								rowStyle = style.Of(rowStyle, style.Background(bg))
							}
							ui.Row().Style(rowStyle).Children(func() {
								ui.Text(raw).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(fg))
							})
						}
					})
				}
			})
		}
	})
}

func (a *App) forgePRCommentsSubtab(host store.ForgeHost, repo string, d *forge.PRDetail) {
	c := ui.Current()
	if len(d.Comments) == 0 {
		ui.Text(locales.ForgeNoComments()).Style(style.FontSize(12.5), style.TextColor(style.Palette.TextMuted))
		return
	}
	ui.Column().Style(style.Width(style.Fill), style.Gap(10)).Children(func() {
		for _, cm := range d.Comments {
			ui.Column().Key("forge-cmt:"+strconv.FormatInt(cm.ID, 10)).Style(style.Width(style.Fill), style.Padding(10, 12), style.Gap(6), style.Radius(8), style.Background(pal.Subtle), style.BorderWidth(1), style.BorderColor(pal.Line)).Children(func() {
				ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center)).Children(func() {
					ui.Text("@"+cm.Author).Style(style.Font(FontMono), style.FontSize(11.5), style.FontWeight(600), style.TextColor(style.Palette.Text))
					if age := forgeRelativeAge(c.Now(), cm.CreatedAt); age != "" {
						ui.Text(age).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint))
					}
				})
				a.forgeMarkdownWithImages(fmt.Sprintf("pr-cmt-%d", cm.ID), host, repo, strings.TrimSpace(cm.Body))
			})
		}
	})
}

func (a *App) forgePRPipelineSubtab(host store.ForgeHost, repo string, d *forge.PRDetail) {
	s := &a.forge.repo
	if d.HeadPipelineID == 0 {
		a.ensureForgePipelinesLoaded(host, repo)
	}

	type prPipeKey struct {
		pipeID       int64
		ref          string
		status       string
		pipesLoading bool
		jobsErr      string
		jobsLoading  bool
		failedOnly   bool
		selectedJob  int64
		jobsSig      string
	}
	resolvePRPipe := func() (int64, forge.Pipeline) {
		pipeID := d.HeadPipelineID
		var curPipe forge.Pipeline
		if pipeID > 0 {
			curPipe = forge.Pipeline{
				ID:     pipeID,
				Ref:    d.SourceBranch,
				Status: d.PipelineStatus,
			}
		} else {
			mrRef := fmt.Sprintf("refs/merge-requests/%d/head", d.Number)
			for _, p := range s.pipes {
				if p.Ref == d.SourceBranch || p.Ref == mrRef {
					curPipe = p
					pipeID = p.ID
					break
				}
			}
		}
		return pipeID, curPipe
	}
	ui.DynamicOn(func() prPipeKey {
		a.readForge()
		pipeID, curPipe := resolvePRPipe()
		return prPipeKey{
			pipeID:       pipeID,
			ref:          curPipe.Ref,
			status:       curPipe.Status,
			pipesLoading: s.pipesLoading,
			jobsErr:      s.jobsErr,
			jobsLoading:  s.jobsLoading && len(s.jobs) == 0,
			failedOnly:   s.pipeFailedOnly,
			selectedJob:  s.selectedJob,
			jobsSig:      forgeJobsKey(s.jobs),
		}
	}, func(k prPipeKey) {
		pipeID, curPipe := resolvePRPipe()
		if pipeID == 0 {
			if k.pipesLoading {
				ui.Text(locales.ForgeLoading()).Style(style.FontSize(12.5), style.TextColor(style.Palette.TextMuted))
				return
			}
			ui.Text(locales.ForgePipelineNone()).Style(style.FontSize(12.5), style.TextColor(style.Palette.TextMuted))
			return
		}
		if s.selectedPipe != pipeID {
			s.selectedPipe = pipeID
			s.jobsLoadedKey = ""
		}
		a.ensureForgeJobsLoaded(host, repo, pipeID)
		a.forgeStageGraphView(host, repo, curPipe)
	})
}

func forgePipelineDisplayRef(p forge.Pipeline, prs []forge.PullRequest, kind string) string {
	ref := strings.TrimSpace(p.Ref)
	if rest, ok := strings.CutPrefix(ref, "refs/merge-requests/"); ok {
		if numStr, _, ok := strings.Cut(rest, "/"); ok {
			if num, err := strconv.Atoi(numStr); err == nil {
				prefix := forgePRPrefix(kind)
				for _, pr := range prs {
					if pr.Number == num && pr.SourceBranch != "" {
						return fmt.Sprintf("%s%d · %s", prefix, num, pr.SourceBranch)
					}
				}
				return fmt.Sprintf("MR %s%d", prefix, num)
			}
		}
	}
	return ref
}

func (a *App) forgePipelinesView(host store.ForgeHost, repo string) {
	c := ui.Current()
	s := &a.forge.repo
	isNarrow := narrowReader()

	pipePickerSig := boundSignal(
		func() bool { a.readForge(); return s.pipePickerOpen },
		func(v bool) { s.pipePickerOpen = v; a.NotifyForge() },
	)

	ui.DynamicOn(func() string {
		a.readForge()
		return s.pipesErr
	}, func(msg string) {
		if msg != "" {
			warningRow(msg)
		}
	})

	renderBranchFilter := func(defaultRef string) {
		if defaultRef == "" {
			return
		}
		refSig := boundSignal(
			func() int {
				a.readForge()
				if s.pipeRefFilter == defaultRef {
					return 1
				}
				return 0
			},
			func(next int) {
				want := ""
				if next == 1 {
					want = defaultRef
				}
				if s.pipeRefFilter != want {
					s.pipeRefFilter = want
					s.pipesLoadedKey = ""
					s.pipes = nil
					s.selectedPipe = 0
					s.jobsLoadedKey = ""
					s.jobs = nil
					s.selectedJob = 0
					s.logOpen = false
					a.ensureForgePipelinesLoaded(host, repo)
					a.NotifyForge()
				}
			},
		)
		segments("forge-pipe-ref-filter", refSig, []segment{
			{locales.ForgeFilterAll(), ""},
			{defaultRef, ""},
		})
	}

	selectPipe := func(p forge.Pipeline) {
		if s.selectedPipe != p.ID {
			s.selectedPipe = p.ID
			s.jobsLoadedKey = ""
			s.selectedJob = 0
			s.logOpen = false
			a.ensureForgeJobsLoaded(host, repo, p.ID)
		}
		s.pipePickerOpen = false
		a.NotifyForge()
	}

	resolveCurPipe := func() forge.Pipeline {
		if len(s.pipes) == 0 {
			return forge.Pipeline{}
		}
		for _, p := range s.pipes {
			if p.ID == s.selectedPipe {
				return p
			}
		}
		return s.pipes[0]
	}

	renderPipeListItems := func(onPick func(forge.Pipeline)) {
		ui.DynamicOn(func() string {
			a.readForge()
			return forgePipesKey(s.pipes)
		}, func(_ string) {
			for _, item := range s.pipes {
				p := item
				isActive := func() bool { a.readForge(); return p.ID == resolveCurPipe().ID }
				refLbl := forgePipelineDisplayRef(p, s.prs, host.Kind)
				row := ui.ButtonBase().Key("forge-pipe-item:"+strconv.FormatInt(p.ID, 10)).
					Label(fmt.Sprintf("#%d · %s", p.ID, refLbl)).
					Style(
						style.Direction(style.Vertical), style.Width(style.Fill), style.Align(style.Start),
						style.Padding(10, 12), style.Gap(4), style.Radius(9),
						style.BorderWidth(1),
						style.When(isActive, style.Background(pal.AccentSoft), style.BorderColor(Accent.Alpha(0.35))),
						style.When(func() bool { return !isActive() }, style.BorderColor(style.Transparent), style.Hover(style.Background(pal.RowHover))),
					).
					OnClick(func() { onPick(p) })
				row.Children(func() {
					ui.Row().Style(style.Width(style.Fill), style.Gap(6), style.Align(style.Center)).Children(func() {
						ui.Textf("#%d", p.ID).Style(
							style.Font(FontMono), style.FontSize(11), style.FontWeight(700), style.SingleLine(true),
							style.When(isActive, style.TextColor(pal.AccentInk)),
							style.When(func() bool { return !isActive() }, style.TextColor(style.Palette.TextMuted)),
						)
						if age := forgeRelativeAge(c.Now(), p.UpdatedAt); age != "" {
							ui.Text(age).Style(style.Font(FontMono), style.FontSize(10.5), style.TextColor(pal.TextFaint), style.SingleLine(true))
						}
						ui.Box().Style(style.Grow(1), style.MinWidth(0))
						if lbl, bg, fg := forgeStatusVisual(p.Status); lbl != "" {
							aiTag(lbl, bg, fg)
						}
					})
					clipped(refLbl).Style(style.FontSize(12.5), style.FontWeight(600), style.TextColor(style.Palette.Text))
					var metaParts []string
					if p.Author != "" {
						metaParts = append(metaParts, "@"+p.Author)
					}
					if p.SHA != "" {
						metaParts = append(metaParts, p.SHA)
					}
					if dur := forgeDurationLabel(p.DurationSec); dur != "" {
						metaParts = append(metaParts, dur)
					}
					if len(metaParts) > 0 {
						clipped(strings.Join(metaParts, " · ")).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint))
					}
				})
			}
		})
	}

	renderPipeDetail := func() {
		scrollIsland("forge-pipeline-stages-scroll", func() {
			type pipeHeaderKey struct {
				id      int64
				name    string
				status  string
				meta    string
				webURL  string
				polling bool
			}
			ui.DynamicOn(func() pipeHeaderKey {
				a.readForge()
				curPipe := resolveCurPipe()
				if curPipe.ID == 0 {
					return pipeHeaderKey{}
				}
				meta := forgePipelineDisplayRef(curPipe, s.prs, host.Kind)
				if curPipe.SHA != "" {
					meta += " · " + curPipe.SHA
				}
				return pipeHeaderKey{
					id:      curPipe.ID,
					name:    curPipe.Name,
					status:  curPipe.Status,
					meta:    meta,
					webURL:  curPipe.WebURL,
					polling: s.pollStop != nil,
				}
			}, func(k pipeHeaderKey) {
				if k.id == 0 {
					return
				}
				curPipe := resolveCurPipe()
				ui.Row().Style(style.Width(style.Fill), style.Padding(12, 16), style.Gap(10), style.Align(style.Center), style.Wrap(true), style.BorderColor(pal.Line), style.BorderWidth(0, 0, 1, 0)).Children(func() {
					pipeTitle := fmt.Sprintf("#%d", k.id)
					if k.name != "" && !strings.HasPrefix(k.name, "#") {
						pipeTitle = k.name + " " + pipeTitle
					}
					ui.Text(pipeTitle).Style(style.FontSize(13.5), style.FontWeight(700), style.TextColor(style.Palette.Text), style.SingleLine(true))
					if lbl, bg, fg := forgeStatusVisual(k.status); lbl != "" {
						aiTag(lbl, bg, fg)
					}
					clipped(k.meta).Style(style.Font(FontMono), style.FontSize(11.5), style.TextColor(style.Palette.TextMuted))
					if k.polling {
						aiTag("● "+locales.ForgePipelineLivePoll(), pal.InfoSoft, pal.InfoText)
					}

					ui.Box().Style(style.Grow(1), style.MinWidth(0))

					if k.webURL != "" {
						kubeIconAction("external-link", locales.ForgeOpenInBrowser()).OnClick(func() {
							c.OpenURL(k.webURL)
						})
					}
					if k.status == forge.StatusRunning || k.status == forge.StatusPending {
						ui.Button(locales.ForgeCancelPipeline()).Key("forge-pipe-cancel").Style(style.Height(podActionHeight), style.NoShrink(true)).OnClick(func() {
							a.openForgeConfirmCancelPipeline(host, repo, curPipe)
						})
					}
				})
			})
		}, func() {
			ui.Column().Style(style.Width(style.Fill), style.Padding(14, 16), style.Gap(10)).Children(func() {
				type pipeGraphKey struct {
					pipeID      int64
					jobsErr     string
					jobsLoading bool
					failedOnly  bool
					selectedJob int64
					jobsSig     string
				}
				ui.DynamicOn(func() pipeGraphKey {
					a.readForge()
					curPipe := resolveCurPipe()
					return pipeGraphKey{
						pipeID:      curPipe.ID,
						jobsErr:     s.jobsErr,
						jobsLoading: s.jobsLoading && len(s.jobs) == 0,
						failedOnly:  s.pipeFailedOnly,
						selectedJob: s.selectedJob,
						jobsSig:     forgeJobsKey(s.jobs),
					}
				}, func(k pipeGraphKey) {
					if k.pipeID == 0 {
						return
					}
					curPipe := resolveCurPipe()
					a.forgeStageGraphView(host, repo, curPipe)
				})
			})
		}, nil)
	}

	type pipeStateKey struct {
		loading    bool
		empty      bool
		defaultRef string
		narrow     bool
	}
	ui.DynamicOn(func() pipeStateKey {
		a.readForge()
		return pipeStateKey{
			loading:    s.pipesLoading && len(s.pipes) == 0,
			empty:      len(s.pipes) == 0,
			defaultRef: a.forgeDefaultBranch(repo),
			narrow:     isNarrow(),
		}
	}, func(k pipeStateKey) {
		if k.loading {
			ui.Column().Style(style.Gap(10)).Children(func() {
				if s.pipeRefFilter != "" {
					renderBranchFilter(k.defaultRef)
				}
				ui.Row().Style(style.Padding(24, 0), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
					ui.Text(locales.ForgeLoading()).Style(style.FontSize(13), style.TextColor(style.Palette.TextMuted))
				})
			})
			return
		}
		if k.empty {
			ui.Column().Style(style.Gap(10)).Children(func() {
				if s.pipeRefFilter != "" {
					renderBranchFilter(k.defaultRef)
				}
				groupIsland("forge-pipes-empty", func() {
					ui.Row().Style(style.Padding(24, 18), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
						ui.Text(locales.ForgePipelineNone()).Style(style.FontSize(13), style.TextColor(style.Palette.TextMuted))
					})
				})
			})
			return
		}

		curPipe := resolveCurPipe()
		if curPipe.ID > 0 {
			if s.selectedPipe != curPipe.ID {
				s.selectedPipe = curPipe.ID
			}
			a.ensureForgeJobsLoaded(host, repo, curPipe.ID)
		}

		if k.narrow {
			ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Gap(10)).Children(func() {
				ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Wrap(true)).Children(func() {
					pickerLbl := func() string {
						a.readForge()
						cp := resolveCurPipe()
						return fmt.Sprintf("#%d · %s", cp.ID, forgePipelineDisplayRef(cp, s.prs, host.Kind))
					}
					trigger := ui.ButtonBase().Key("forge-narrow-pipe-picker").
						Label(pickerLbl).
						Style(
							style.Direction(style.Horizontal), style.Height(controlHeight), style.Padding(0, 10),
							style.Radius(8), style.Gap(6), style.Align(style.Center),
							style.Background(style.Palette.Surface), style.BorderWidth(1), style.BorderColor(pal.ControlBorder),
						).
						OnClick(func() {
							s.pipePickerOpen = !s.pipePickerOpen
							a.NotifyForge()
						})
					trigger.Children(func() {
						ui.Icon(Icon("play")).Style(style.Width(13), style.Height(13), style.TextColor(style.Palette.TextMuted))
						ui.Text(pickerLbl).Style(style.FontSize(12), style.FontWeight(500), style.TextColor(style.Palette.Text), style.SingleLine(true))
						ui.Icon(Icon("chevron-down")).Style(style.Width(12), style.Height(12), style.TextColor(style.Palette.TextMuted))
					})
					styledPopover(trigger, pipePickerSig, func() {
						ui.Column().Style(style.Width(320), style.MaxHeight(360), style.Gap(2)).Children(func() {
							renderPipeListItems(selectPipe)
						})
					})
					renderBranchFilter(k.defaultRef)
				})
				renderPipeDetail()
			})
			return
		}

		ui.Row().Style(style.Grow(1), style.MinHeight(0), style.Gap(12), style.Align(style.Stretch)).Children(func() {
			left := ui.Column().Key("forge-pipe-list-rail").Style(style.Width(310), style.NoShrink(true), style.Height(style.Fill))
			var railHeader func()
			if k.defaultRef != "" {
				railHeader = func() {
					ui.Row().Style(style.Width(style.Fill), style.Padding(8, 10), style.Align(style.Center), style.BorderColor(pal.Line), style.BorderWidth(0, 0, 1, 0)).Children(func() {
						renderBranchFilter(k.defaultRef)
					})
				}
			}
			scrollIslandSized(left, "forge-pipe-list-scroll", railHeader, func() {
				ui.Column().Style(style.Padding(6, 6), style.Gap(4)).Children(func() {
					renderPipeListItems(selectPipe)
				})
			}, nil)
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Height(style.Fill)).Children(func() {
				renderPipeDetail()
			})
		})
	})
}

func (a *App) forgeStageGraphView(host store.ForgeHost, repo string, curPipe forge.Pipeline) {
	s := &a.forge.repo
	if s.jobsErr != "" {
		warningRow(s.jobsErr)
		return
	}
	if s.jobsLoading && len(s.jobs) == 0 {
		ui.Row().Style(style.Padding(18, 0), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
			ui.Text(locales.ForgeLoading()).Style(style.FontSize(12.5), style.TextColor(style.Palette.TextMuted))
		})
		return
	}
	if len(s.jobs) == 0 {
		ui.Text(locales.ForgePipelineNone()).Style(style.FontSize(12.5), style.TextColor(style.Palette.TextMuted))
		return
	}

	failedCount := 0
	for _, j := range s.jobs {
		if j.Status == forge.StatusFailed {
			failedCount++
		}
	}
	if failedCount > 0 {
		ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center)).Children(func() {
			chipBg, chipFg, chipBr := style.Palette.Background, style.Palette.TextMuted, pal.ControlBorder
			if s.pipeFailedOnly {
				chipBg, chipFg, chipBr = pal.DangerSoft, pal.DangerText, style.Palette.Danger.Alpha(0.4)
			}
			lbl := fmt.Sprintf("✕ %s (%d)", locales.ForgeStatusFailed(), failedCount)
			chipStyle := style.Of(
				style.Direction(style.Horizontal), style.Height(26), style.Padding(0, 10),
				style.Radius(999), style.Align(style.Center),
				style.Background(chipBg), style.BorderWidth(1), style.BorderColor(chipBr),
			)
			if !s.pipeFailedOnly {
				chipStyle = style.Of(chipStyle, style.Hover(style.Background(pal.RowHover)))
			}
			chipBtn := ui.ButtonBase().Key("forge-jobs-failed-chip").
				Label(lbl).
				Style(chipStyle).
				OnClick(func() {
					s.pipeFailedOnly = !s.pipeFailedOnly
					a.NotifyForge()
				})
			chipBtn.Children(func() {
				ui.Text(lbl).Style(style.FontSize(11.5), style.FontWeight(600), style.TextColor(chipFg), style.SingleLine(true))
			})
		})
	} else {
		s.pipeFailedOnly = false
	}

	// Group jobs by stage preserving appearance order.
	type stageGroup struct {
		name string
		jobs []forge.Job
	}
	var stages []stageGroup
	stageIdx := map[string]int{}
	for _, j := range s.jobs {
		if s.pipeFailedOnly && j.Status != forge.StatusFailed {
			continue
		}
		stName := j.Stage
		if stName == "" {
			stName = "jobs"
		}
		idx, ok := stageIdx[stName]
		if !ok {
			idx = len(stages)
			stageIdx[stName] = idx
			stages = append(stages, stageGroup{name: stName})
		}
		stages[idx].jobs = append(stages[idx].jobs, j)
	}

	// Vertical grouped stage-by-stage job list (no horizontal scrolling).
	ui.Column().Key("forge-stages-vlist").Style(style.Width(style.Fill), style.Gap(12)).Children(func() {
		for _, st := range stages {
			stFailed := 0
			stPassed := 0
			for _, j := range st.jobs {
				switch j.Status {
				case forge.StatusFailed:
					stFailed++
				case forge.StatusSuccess:
					stPassed++
				}
			}
			titledGroupIsland("forge-stage:"+st.name, nil, st.name, func() {
				ui.Text(strconv.Itoa(len(st.jobs))).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint), style.SingleLine(true))
				if stFailed > 0 {
					aiTag(fmt.Sprintf("✕ %d", stFailed), pal.DangerSoft, pal.DangerText)
				} else if stPassed == len(st.jobs) && stPassed > 0 {
					aiTag(fmt.Sprintf("● %d", stPassed), pal.SuccessSoft, pal.SuccessText)
				}
			}, func() {
				// Job rows inside stage
				for ji, item := range st.jobs {
					job := item
					sel := s.logOpen && job.ID == s.selectedJob
					lbl, bg, fg := forgeStatusVisual(job.Status)
					rowStyle := style.Of(
						style.Width(style.Fill), style.Padding(6, 16), style.MinHeight(44),
						style.Gap(10), style.Align(style.Center),
					)
					if ji > 0 {
						rowStyle = style.Of(rowStyle, style.BorderWidth(1, 0, 0, 0), style.BorderColor(pal.Line))
					}
					if sel {
						rowStyle = style.Of(rowStyle, style.Background(pal.ActiveRow))
					} else {
						rowStyle = style.Of(rowStyle, style.Hover(style.Background(pal.RowHover)))
					}
					ui.Row().Key("forge-job:" + strconv.FormatInt(job.ID, 10)).Style(rowStyle).Children(func() {
						click := ui.ButtonBase().Key("forge-job-open:"+strconv.FormatInt(job.ID, 10)).
							Label(job.Name).
							Style(style.Direction(style.Horizontal), style.Grow(1), style.MinWidth(0), style.Gap(10), style.Align(style.Center)).
							OnClick(func() {
								a.openForgeJobLog(host, repo, job)
							})
						click.Children(func() {
							clipped(job.Name).Style(style.Grow(1), style.MinWidth(0), style.Font(FontMono), style.FontSize(12), style.FontWeight(500), style.TextColor(style.Palette.Text))
							ui.Row().Style(style.Width(104), style.NoShrink(true), style.Align(style.Center)).Children(func() {
								if lbl != "" {
									aiTag(lbl, bg, fg)
								}
							})
							ui.Row().Style(style.Width(60), style.NoShrink(true), style.Justify(style.End), style.Align(style.Center)).Children(func() {
								if dur := forgeDurationLabel(job.DurationSec); dur != "" {
									ui.Text(dur).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint), style.SingleLine(true))
								}
							})
						})
						ui.Row().Style(style.Width(92), style.NoShrink(true), style.Justify(style.End), style.Align(style.Center)).Children(func() {
							if job.Manual {
								ui.Button(locales.ForgeJobTrigger()).Key("forge-job-play:"+strconv.FormatInt(job.ID, 10)).
									Style(style.Height(rowControlHeight), style.NoShrink(true)).OnClick(func() {
									a.openForgeConfirmManualJob(host, repo, curPipe, job)
								})
							} else {
								ui.Icon(Icon("chevron-right")).Style(style.Width(13), style.Height(13), style.TextColor(pal.TextFaint), style.NoShrink(true))
							}
						})
					})
				}
			})
		}
	})
}

func (a *App) forgeJobLogDrawerView(host store.ForgeHost, repo string) {
	s := &a.forge.repo
	ui.DynamicOn(func() int64 {
		a.readForge()
		return s.selectedJob
	}, func(jobID int64) {
		if jobID == 0 {
			return
		}
		dot := logStatusGreen
		switch s.selectedJobSt {
		case forge.StatusFailed:
			dot = logStatusRed
		case forge.StatusRunning, forge.StatusPending, forge.StatusManual:
			dot = logStatusAmber
		case forge.StatusCanceled, forge.StatusSkipped:
			dot = logTextMuted
		}
		sub := ""
		if dur := forgeDurationLabel(s.selectedJobDr); dur != "" {
			sub = dur
		}
		if s.selectedJobRn != "" {
			if sub != "" {
				sub += " · "
			}
			sub += s.selectedJobRn
		}
		curPipe := forge.Pipeline{ID: s.selectedPipe}
		for _, p := range s.pipes {
			if p.ID == s.selectedPipe {
				curPipe = p
				break
			}
		}

		a.renderLogDrawer(&s.logDrawer, logDrawerConfig{
			drawerKey:  "forge-job-log-drawer",
			title:      s.selectedJobNm,
			subtitle:   sub,
			statusDot:  dot,
			closeLabel: locales.Cancel(),
			log:        &s.log,
			exportName: s.selectedJobNm,
			statusChip: func() {
				ui.DynamicOn(func() string {
					a.readForge()
					return s.selectedJobSt
				}, func(st string) {
					if lbl, _, fg := forgeStatusVisual(st); lbl != "" {
						ui.Text(lbl).Style(style.FontSize(11), style.FontWeight(600), style.TextColor(fg), style.SingleLine(true))
					}
				})
			},
			extraActions: func() {
				retryBtn := ui.ButtonBase().Key("forge-log-retry").
					Label(locales.ForgeJobRetry()).
					Style(
						style.Direction(style.Horizontal), style.Height(24), style.Padding(0, 10),
						style.Radius(6), style.Gap(5), style.Justify(style.Center), style.Align(style.Center),
						style.NoShrink(true), style.Background(logInputBg), style.BorderWidth(1), style.BorderColor(logBorderColor),
						style.Hover(style.Background(logBorderColor)),
					).
					OnClick(func() {
						a.openForgeConfirmRetryJob(host, repo, curPipe, forge.Job{ID: s.selectedJob, Name: s.selectedJobNm})
					})
				retryBtn.Children(func() {
					ui.Icon(Icon("refresh-cw")).Style(style.Width(12), style.Height(12), style.TextColor(logTextFg), style.NoShrink(true))
					ui.Text(locales.ForgeJobRetry()).Style(style.FontSize(11), style.FontWeight(500), style.TextColor(logTextFg), style.SingleLine(true))
				})
			},
			controls: func() {
				ui.Row().Style(style.Gap(6), style.Align(style.Center), style.Wrap(true)).Children(func() {
					s.log.darkSearchControls(nil)
				})
				ui.Show(func() bool {
					a.readForge()
					a.readDrawers()
					return len(s.log.lines) > 0
				}, func() {
					s.log.darkFilterBar()
				})
			},
			body: func() {
				type logStateKey struct {
					loading bool
					hasErr  bool
					empty   bool
				}
				ui.DynamicOn(func() logStateKey {
					a.readForge()
					a.readDrawers()
					return logStateKey{
						loading: s.logLoading && len(s.log.lines) == 0,
						hasErr:  s.log.err != nil,
						empty:   len(s.log.lines) == 0,
					}
				}, func(k logStateKey) {
					switch {
					case k.loading:
						ui.Column().Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
							ui.Text(locales.ForgeJobLogLoading()).Style(style.FontSize(12.5), style.TextColor(logTextMuted))
						})
					case k.hasErr:
						ui.Column().Style(style.Padding(14, 16)).Children(func() {
							ui.Text(func() string {
								a.readForge()
								a.readDrawers()
								if s.log.err != nil {
									return s.log.err.Error()
								}
								return ""
							}).Style(style.Font(FontMono), style.FontSize(12), style.TextColor(logStatusRed))
						})
					case k.empty:
						ui.Column().Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
							ui.Text(locales.ForgeJobLogEmpty()).Style(style.FontSize(12.5), style.TextColor(logTextMuted))
						})
					default:
						s.log.logLines(nil)
					}
				})
			},
			onClose: func() {
				if s.logStop != nil {
					s.logStop()
					s.logStop = nil
				}
				s.logOpen = false
				s.selectedJob = 0
				a.NotifyForge()
				a.NotifyDrawers()
			},
		})
	})
}

func (a *App) markForgePRReady(host store.ForgeHost, repo string, pr forge.PullRequest) {
	if a.ForgeUpdatePR == nil {
		return
	}
	s := &a.forge.repo
	s.actionBusy = true
	s.actionErr = ""
	a.NotifyForge()
	draft := false
	title := strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(pr.Title, "Draft:"), "draft:"))
	a.ForgeUpdatePR(host, repo, pr.Number, forge.UpdatePRInput{
		Title: &title,
		Draft: &draft,
	}, func(_ forge.PullRequest, err error) {
		s.actionBusy = false
		if err != nil {
			s.actionErr = err.Error()
			a.NotifyForge()
			return
		}
		a.refreshForgeRepo(host, repo)
	})
}

func forgePRsKey(prs []forge.PullRequest) string {
	var b strings.Builder
	for _, pr := range prs {
		b.WriteString(strconv.Itoa(pr.Number))
		b.WriteByte('|')
		b.WriteString(pr.Title)
		b.WriteByte('|')
		if pr.Draft {
			b.WriteByte('1')
		}
		b.WriteByte('|')
		b.WriteString(pr.PipelineStatus)
		b.WriteByte('|')
		b.WriteString(strconv.FormatInt(pr.UpdatedAt.Unix(), 10))
		b.WriteByte('\n')
	}
	return b.String()
}

func forgePipesKey(pipes []forge.Pipeline) string {
	var b strings.Builder
	for _, p := range pipes {
		b.WriteString(strconv.FormatInt(p.ID, 10))
		b.WriteByte('|')
		b.WriteString(p.Status)
		b.WriteByte('|')
		b.WriteString(p.Ref)
		b.WriteByte('|')
		b.WriteString(strconv.Itoa(p.DurationSec))
		b.WriteByte('|')
		b.WriteString(strconv.FormatInt(p.UpdatedAt.Unix(), 10))
		b.WriteByte('\n')
	}
	return b.String()
}

func forgeJobsKey(jobs []forge.Job) string {
	var b strings.Builder
	for _, j := range jobs {
		b.WriteString(strconv.FormatInt(j.ID, 10))
		b.WriteByte('|')
		b.WriteString(j.Stage)
		b.WriteByte('|')
		b.WriteString(j.Name)
		b.WriteByte('|')
		b.WriteString(j.Status)
		b.WriteByte('|')
		b.WriteString(strconv.Itoa(j.DurationSec))
		b.WriteByte('\n')
	}
	return b.String()
}
