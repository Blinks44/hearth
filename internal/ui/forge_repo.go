package ui

import (
	"cmp"
	"fmt"
	"regexp"
	"strconv"
	"strings"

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
func (a *App) forgeRepoView(c *ui.Context, host store.ForgeHost, repo string, localProj *projects.Project) {
	t := c.Theme()
	pal := Colors(t)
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

	// Top bar: [PR/MR | Pipelines] + filters / actions.
	ui.Row(c).Shrink(0).Gap(10).AlignItems(ui.Center).Wrap().Children(func() {
		prCount := ""
		if len(s.prs) > 0 {
			prCount = strconv.Itoa(len(s.prs))
		}
		prevTab := s.tab
		segments(c, "forge-repo-tabs", &s.tab, []segment{
			{forgePRTabLabel(host.Kind), prCount},
			{locales.ForgeTabPipelines(), ""},
		})
		if s.tab != prevTab {
			if s.tab == 1 {
				a.ensureForgePipelinesLoaded(host, repo)
			} else {
				a.stopForgePipelinePoll()
				a.ensureForgePRsLoaded(host, repo)
			}
		}

		if s.tab == 0 {
			prevFilter := s.prFilter
			segments(c, "forge-pr-filters", &s.prFilter, []segment{
				{locales.ForgeFilterOpen(), ""},
				{locales.ForgeFilterMine(), ""},
				{locales.ForgeFilterReview(), ""},
				{locales.ForgeFilterMerged(), ""},
			})
			if s.prFilter != prevFilter {
				s.prsLoadedKey = ""
				s.selectedPR = 0
				s.detail = nil
				s.detailKey = ""
				a.ensureForgePRsLoaded(host, repo)
			}
		}

		ui.Box(c).Grow(1).MinWidth(0)

		if localProj != nil {
			branch := ""
			if localProj.Git != nil {
				branch = localProj.Git.Branch
			}
			btnLabel := "+ " + forgeNewPRLabel(host.Kind)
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
					btnLabel = "+ " + locales.ForgeNewMRFromBranch(branch)
				} else {
					btnLabel = "+ " + locales.ForgeNewPRFromBranch(branch)
				}
			}
			ui.Button(c.Key("forge-proj-new-pr"), btnLabel).Height(controlHeight).Shrink(0).OnClick(func() {
				a.openForgeCreatePRDialog(host, repo, branch, cmp.Or(a.forgeDefaultBranch(repo), "main"))
			})
			headerRefreshButton(c, "forge-proj-refresh", locales.KubeClusterRefresh(), s.prsLoading || s.pipesLoading || s.jobsLoading, false, func() {
				a.refreshForgeRepo(host, repo)
			})
		}
	})

	if s.actionErr != "" {
		warningRow(c, s.actionErr)
	}

	if s.tab == 0 {
		a.forgePRsView(c, host, repo, localProj, t, pal)
	} else {
		a.forgePipelinesView(c, host, repo, t, pal)
	}

	// Inside Projects (canvasScroll), dock the collapsible log drawer below the
	// repo view; on the full forgeHostRepoPage it docks flush at window bottom.
	if localProj != nil && s.logOpen && s.selectedJob > 0 {
		a.forgeJobLogDrawerView(c, host, repo, t)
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
	a.ForgeLoadPRs(host, repo, flt, func(prs []forge.PullRequest, err error) {
		if a.forge.repo.hostID != host.ID || a.forge.repo.repo != repo {
			return
		}
		s.prsLoading = false
		s.prsLoadedKey = key
		if err != nil {
			s.prsErr = err.Error()
			return
		}
		s.prs = prs
		if s.selectedPR == 0 && len(prs) > 0 {
			s.selectedPR = prs[0].Number
		}
		if s.selectedPR > 0 {
			a.ensureForgePRDetailLoaded(host, repo, s.selectedPR)
		}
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
	a.ForgeLoadPRDetail(host, repo, number, func(detail forge.PRDetail, err error) {
		if a.forge.repo.hostID != host.ID || a.forge.repo.repo != repo || a.forge.repo.selectedPR != number {
			return
		}
		s.detailLoading = false
		s.detailKey = key
		if err != nil {
			s.detailErr = err.Error()
			return
		}
		s.detail = &detail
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
	a.ForgeLoadPipelines(host, repo, ref, func(pipes []forge.Pipeline, err error) {
		if a.forge.repo.hostID != host.ID || a.forge.repo.repo != repo || a.forge.repo.pipeRefFilter != ref {
			return
		}
		s.pipesLoading = false
		s.pipesLoadedKey = key
		if err != nil {
			s.pipesErr = err.Error()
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
	a.ForgeLoadPipelineJobs(host, repo, pipelineID, func(jobs []forge.Job, err error) {
		if a.forge.repo.hostID != host.ID || a.forge.repo.repo != repo || a.forge.repo.selectedPipe != pipelineID {
			return
		}
		s.jobsLoading = false
		s.jobsLoadedKey = key
		if err != nil {
			s.jobsErr = err.Error()
			return
		}
		s.jobs = jobs
		a.syncForgePipelinePoll(host, repo, pipelineID)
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
	if a.ForgeStreamJobLog == nil {
		s.logLoading = false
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
	}, func(err error) {
		if a.forge.repo.selectedJob != jobID {
			return
		}
		s.logLoading = false
		s.log.ended = true
		s.log.err = err
	})
}

func (a *App) forgePRsView(c *ui.Context, host store.ForgeHost, repo string, localProj *projects.Project, t *ui.Theme, pal Palette) {
	s := &a.forge.repo
	prefix := forgePRPrefix(host.Kind)
	isNarrow := narrow(c)

	if s.prsErr != "" {
		warningRow(c, s.prsErr)
	}

	if s.selectedPR > 0 {
		a.ensureForgePRDetailLoaded(host, repo, s.selectedPR)
	}

	renderListItems := func(onPick func(forge.PullRequest)) {
		if s.prsLoading && len(s.prs) == 0 {
			ui.Row(c).Padding(20, 14).Center().Children(func() {
				ui.Text(c, locales.ForgeLoading()).FontSize(12.5).TextColor(t.TextMuted)
			})
			return
		}
		if len(s.prs) == 0 {
			ui.Row(c).Padding(20, 14).Center().Children(func() {
				ui.Text(c, locales.ForgeNoPRsEmpty()).FontSize(12.5).TextColor(t.TextMuted)
			})
			return
		}
		for _, item := range s.prs {
			pr := item
			active := pr.Number == s.selectedPR
			row := ui.ButtonBase(c.Key("forge-pr-item:"+strconv.Itoa(pr.Number))).Column().FillWidth().
				AlignItems(ui.Start).Padding(10, 12).Gap(4).Radius(9).
				BorderWidth(1).BorderColor(ui.Transparent).
				Label(pr.Title).OnClick(func() { onPick(pr) })
			if active {
				row.Background(pal.AccentSoft).BorderColor(Accent.Alpha(0.35))
			} else if row.Hovered() {
				row.Background(pal.RowHover)
			}
			row.Children(func() {
				ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
					numCol := t.TextMuted
					if active {
						numCol = pal.AccentInk
					}
					ui.Text(c, prefix+strconv.Itoa(pr.Number)).Font(FontMono).FontSize(11).FontWeight(700).TextColor(numCol).SingleLine()
					if age := forgeRelativeAge(c.Now(), pr.UpdatedAt); age != "" {
						ui.Text(c, age).Font(FontMono).FontSize(10.5).TextColor(pal.TextFaint).SingleLine()
					}
					if pr.Draft {
						aiTag(c, locales.ForgeBadgeDraft(), pal.Muted, t.TextMuted)
					}
					ui.Box(c).Grow(1).MinWidth(0)
					if lbl, bg, fg := forgeStatusVisual(t, pr.PipelineStatus); lbl != "" {
						aiTag(c, lbl, bg, fg)
					}
				})
				clipped(c, pr.Title).FontSize(12.5).FontWeight(600).TextColor(t.Text)
				if pr.Author != "" || pr.SourceBranch != "" {
					ui.Row(c).FillWidth().Gap(5).AlignItems(ui.Center).Children(func() {
						if pr.Author != "" {
							ui.Text(c, "@"+pr.Author).Font(FontMono).FontSize(11).FontWeight(500).TextColor(t.TextMuted).Shrink(0).SingleLine()
						}
						if pr.Author != "" && pr.SourceBranch != "" {
							ui.Text(c, "·").FontSize(11).TextColor(pal.TextFaint).Shrink(0).SingleLine()
						}
						if pr.SourceBranch != "" {
							clipped(c, pr.SourceBranch).Grow(1).MinWidth(0).Font(FontMono).FontSize(11).TextColor(pal.TextFaint)
						}
					})
				}
			})
		}
	}

	selectPR := func(pr forge.PullRequest) {
		s.selectedPR = pr.Number
		s.prPickerOpen = false
		s.detailKey = ""
		s.detail = nil
		a.ensureForgePRDetailLoaded(host, repo, pr.Number)
	}

	renderDetail := func() {
		scrollIsland(c, "forge-pr-detail-scroll", nil, func() {
			if s.selectedPR == 0 {
				ui.Row(c).Padding(28, 20).Center().Children(func() {
					ui.Text(c, locales.ForgeSelectPRPrompt()).FontSize(13).TextColor(t.TextMuted)
				})
				return
			}
			if s.detailErr != "" {
				ui.Column(c).Padding(16, 16).Children(func() { warningRow(c, s.detailErr) })
				return
			}
			if s.detail == nil {
				ui.Row(c).Padding(28, 20).Center().Children(func() {
					ui.Text(c, locales.ForgeLoading()).FontSize(13).TextColor(t.TextMuted)
				})
				return
			}
			d := s.detail
			ui.Column(c).FillWidth().Padding(16, 18).Gap(12).Children(func() {
				// Title & metadata
				ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Text(c, prefix+strconv.Itoa(d.Number)).Font(FontMono).FontSize(13).FontWeight(700).TextColor(pal.AccentInk).Shrink(0)
					clipped(c, d.Title).Grow(1).MinWidth(0).FontSize(15).FontWeight(700).TextColor(t.Text)
					if d.Draft {
						aiTag(c, locales.ForgeBadgeDraft(), pal.Muted, t.TextMuted)
					}
				})
				meta := fmt.Sprintf("%s → %s", d.SourceBranch, d.TargetBranch)
				if d.Author != "" {
					meta += " · @" + d.Author
				}
				if age := forgeRelativeAge(c.Now(), d.UpdatedAt); age != "" {
					meta += " · " + age
				}
				ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
					clipped(c, meta).Font(FontMono).FontSize(11.5).TextColor(t.TextMuted)
					if d.SourceBranch != "" {
						iconButton(c.Key("forge-copy-branch"), "copy", d.SourceBranch).OnClick(func() {
							c.WriteClipboard(d.SourceBranch)
						})
					}
				})

				// Status pills + streamlined action buttons (primary + secondary + overflow menu)
				ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
					if lbl, bg, fg := forgeStatusVisual(t, d.PipelineStatus); lbl != "" {
						ciBtn := ui.ButtonBase(c.Key("forge-det-ci")).Padding(1, 6).Radius(5).Background(bg).Label(lbl).OnClick(func() {
							s.detailSubtab = 3
							if d.HeadPipelineID > 0 {
								s.selectedPipe = d.HeadPipelineID
								a.ensureForgeJobsLoaded(host, repo, d.HeadPipelineID)
							} else {
								a.ensureForgePipelinesLoaded(host, repo)
							}
						})
						ciBtn.Children(func() {
							ui.Text(c, lbl).FontSize(10.5).FontWeight(500).TextColor(fg).SingleLine()
						})
					}
					if d.Approvals > 0 || d.RequiredApprovals > 0 {
						appText := locales.ForgeApprovalsCount(d.Approvals)
						if d.RequiredApprovals > 0 {
							appText = fmt.Sprintf("%d/%d ✓", d.Approvals, d.RequiredApprovals)
						}
						aiTag(c, appText, pal.Subtle, t.Text)
					}
					if d.Additions > 0 || d.Deletions > 0 {
						aiTag(c, fmt.Sprintf("+%d −%d", d.Additions, d.Deletions), pal.Subtle, t.TextMuted)
					}

					ui.Box(c).Grow(1).MinWidth(0)

					ui.Row(c).Gap(iconActionGap).Shrink(0).AlignItems(ui.Center).Children(func() {
						// Project context action: Open in Worktree for another branch's PR/MR.
						if localProj != nil && d.SourceBranch != "" && (localProj.Git == nil || localProj.Git.Branch != d.SourceBranch) {
							kubeIconAction(c.Key("forge-det-wt"), "git-branch", locales.ForgeOpenInWorktree()).OnClick(func() {
								a.openWorktreeForBranch(*localProj, d.SourceBranch)
							})
						}
						if d.State == "open" {
							if d.Draft {
								kubeIconAction(c.Key("forge-det-ready"), "sparkles", locales.ForgeMarkReady()).Disabled(s.actionBusy).OnClick(func() {
									a.markForgePRReady(host, repo, d.PullRequest)
								})
							}
							kubeIconAction(c.Key("forge-det-approve"), "check", locales.ForgeApprove()).Disabled(s.actionBusy).OnClick(func() {
								a.openForgeConfirmPR(forgeConfirmApprove, host, repo, d.PullRequest)
							})
							kubeIconAction(c.Key("forge-det-edit"), "sliders-horizontal", locales.ForgeEditPR()).Disabled(s.actionBusy).OnClick(func() {
								a.openForgeEditPRDialog(host, repo, d.PullRequest)
							})
						}
						if d.WebURL != "" {
							kubeIconAction(c.Key("forge-det-web"), "external-link", locales.ForgeOpenInBrowser()).OnClick(func() {
								c.OpenURL(d.WebURL)
							})
						}
						if d.State == "open" {
							kubeDangerIconAction(c.Key("forge-det-close"), "circle-x", locales.ForgeClosePR()).Disabled(s.actionBusy).OnClick(func() {
								a.openForgeConfirmPR(forgeConfirmClose, host, repo, d.PullRequest)
							})
							ui.PrimaryButton(c.Key("forge-det-merge"), locales.ForgeMerge()).Height(podActionHeight).Shrink(0).Disabled(s.actionBusy).OnClick(func() {
								a.openForgeConfirmPR(forgeConfirmMerge, host, repo, d.PullRequest)
							})
						}
					})
				})

				ui.Box(c).FillWidth().Height(1).Background(pal.Line)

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
				prevSub := s.detailSubtab
				segments(c, "forge-det-subtabs", &s.detailSubtab, []segment{
					{locales.ForgeSubtabOverview(), ""},
					{locales.ForgeSubtabDiff(len(d.Files)), ""},
					{locales.ForgeSubtabComments(len(d.Comments)), ""},
					{locales.ForgeTabPipelines(), pipeBadge},
				})
				if s.detailSubtab == 3 && prevSub != 3 {
					if d.HeadPipelineID > 0 {
						s.selectedPipe = d.HeadPipelineID
						a.ensureForgeJobsLoaded(host, repo, d.HeadPipelineID)
					} else {
						a.ensureForgePipelinesLoaded(host, repo)
					}
				}

				switch s.detailSubtab {
				case 1:
					a.forgePRDiffSubtab(c, d, t, pal)
				case 2:
					a.forgePRCommentsSubtab(c, host, repo, d, t, pal)
				case 3:
					a.forgePRPipelineSubtab(c, host, repo, d, t, pal)
				default:
					a.forgePROverviewSubtab(c, host, repo, d, t, pal)
				}
			})
		}, nil)
	}

	if isNarrow {
		ui.Column(c).Grow(1).MinHeight(0).Gap(10).Children(func() {
			pickerLbl := locales.ForgePRPickerLabel(len(s.prs))
			if s.selectedPR > 0 {
				pickerLbl = fmt.Sprintf("%s%d · %s", prefix, s.selectedPR, pickerLbl)
			}
			trigger := ui.ButtonBase(c.Key("forge-narrow-pr-picker")).Row().Height(controlHeight).Padding(0, 10).Radius(8).
				Gap(6).AlignItems(ui.Center).Background(t.Surface).BorderWidth(1).BorderColor(pal.ControlBorder).
				Label(pickerLbl).OnClick(func() { s.prPickerOpen = !s.prPickerOpen })
			trigger.Children(func() {
				ui.Icon(c, Icon("git-branch")).Size(13, 13).TextColor(t.TextMuted)
				ui.Text(c, pickerLbl).FontSize(12).FontWeight(500).TextColor(t.Text).SingleLine()
				ui.Icon(c, Icon("chevron-down")).Size(12, 12).TextColor(t.TextMuted)
			})
			styledPopover(c, trigger, &s.prPickerOpen, func() {
				ui.Column(c).Width(320).MaxHeight(360).Gap(2).Children(func() {
					renderListItems(selectPR)
				})
			})
			renderDetail()
		})
		return
	}

	ui.Row(c).Grow(1).MinHeight(0).Gap(12).AlignItems(ui.Stretch).Children(func() {
		left := ui.Column(c.Key("forge-pr-list-rail")).Width(310).Shrink(0).FillHeight()
		scrollIslandSized(c, left, "forge-pr-list-scroll", nil, func() {
			ui.Column(c).Padding(6, 6).Gap(4).Children(func() {
				renderListItems(selectPR)
			})
		}, nil)
		ui.Column(c).Grow(1).MinWidth(0).FillHeight().Children(func() {
			renderDetail()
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
			return
		}
		img, derr := ui.DecodeImage(data)
		if derr != nil {
			e.err = derr.Error()
			return
		}
		e.img = img
	})
	return e
}

func (a *App) forgeMarkdownWithImages(c *ui.Context, key string, host store.ForgeHost, repo, raw string, t *ui.Theme, pal Palette) {
	cleaned, imgs := forgeExtractMarkdownImages(raw)
	if cleaned != "" {
		markdown.View(c, cleaned, &a.markdown)
	}
	if len(imgs) == 0 {
		return
	}
	ui.Row(c.Key(key + ":imgs")).FillWidth().Gap(10).Wrap().AlignItems(ui.Start).Children(func() {
		for idx, im := range imgs {
			resolved := forge.ResolveAssetURL(host, repo, im.url)
			entry := a.ensureForgeImageLoaded(host, repo, im.url)
			alt := im.alt
			if alt == "" {
				alt = "screenshot"
			}
			card := ui.ButtonBase(c.Key(fmt.Sprintf("%s:img:%d", key, idx))).Column().Padding(6, 6).Gap(4).
				Radius(8).Background(t.Background).BorderWidth(1).BorderColor(pal.Line).
				Label(alt).Tooltip(locales.ForgeOpenInBrowser()).OnClick(func() {
				if resolved != "" {
					c.OpenURL(resolved)
				}
			})
			card.Children(func() {
				switch {
				case entry != nil && entry.img != nil:
					w, h := ui.ImageSize(entry.img)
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
					ui.Image(c, entry.img).Size(w, h).Radius(6)
				case entry != nil && entry.loading:
					ui.Box(c).Size(180, 96).Radius(6).Background(pal.Muted).Center().Children(func() {
						ui.Text(c, locales.ForgeLoading()).FontSize(11).TextColor(t.TextMuted)
					})
				default:
					ui.Row(c).Padding(8, 10).Gap(6).AlignItems(ui.Center).Children(func() {
						ui.Icon(c, Icon("external-link")).Size(12, 12).TextColor(t.TextMuted)
						clipped(c, alt).FontSize(11.5).TextColor(t.TextMuted).MaxWidth(220)
					})
				}
				if entry != nil && entry.img != nil && im.alt != "" {
					clipped(c, im.alt).FontSize(10.5).TextColor(pal.TextFaint).MaxWidth(320)
				}
			})
		}
	})
}

func (a *App) forgePROverviewSubtab(c *ui.Context, host store.ForgeHost, repo string, d *forge.PRDetail, t *ui.Theme, pal Palette) {
	if len(d.Labels) > 0 {
		ui.Row(c).Gap(6).Wrap().Children(func() {
			for _, lbl := range d.Labels {
				aiTag(c, lbl, pal.Muted, t.TextMuted)
			}
		})
	}
	desc := strings.TrimSpace(d.Description)
	if desc == "" {
		ui.Text(c, locales.ForgeNoDescription()).FontSize(12.5).TextColor(t.TextMuted)
	} else {
		ui.Column(c).FillWidth().Padding(12, 14).Gap(10).Radius(8).Background(pal.Subtle).
			BorderWidth(1).BorderColor(pal.Line).Children(func() {
			a.forgeMarkdownWithImages(c, fmt.Sprintf("pr-desc-%d", d.Number), host, repo, desc, t, pal)
		})
	}
	if d.WebURL != "" {
		infoBanner(c, locales.ForgeOpenBrowserForReview(), func() {
			ui.Button(c.Key("forge-ov-browser"), locales.ForgeOpenInBrowser()).Height(rowControlHeight).Shrink(0).OnClick(func() {
				c.OpenURL(d.WebURL)
			})
		})
	}
}

func (a *App) forgePRDiffSubtab(c *ui.Context, d *forge.PRDetail, t *ui.Theme, pal Palette) {
	if len(d.Files) == 0 {
		ui.Text(c, locales.ForgeNoFiles()).FontSize(12.5).TextColor(t.TextMuted)
		return
	}
	ui.Column(c).FillWidth().Gap(12).Children(func() {
		for idx, f := range d.Files {
			file := f
			ui.Column(c.Key("forge-diff-file:" + strconv.Itoa(idx))).FillWidth().Radius(8).Clip().
				Background(t.Background).BorderWidth(1).BorderColor(pal.Line).Children(func() {
				ui.Row(c).FillWidth().Padding(8, 12).Gap(8).AlignItems(ui.Center).
					BorderWidth(0, 0, 1, 0).BorderColor(pal.Line).Children(func() {
					clipped(c, file.Path).Grow(1).MinWidth(0).Font(FontMono).FontSize(11.5).FontWeight(600).TextColor(t.Text)
					ui.Text(c, fmt.Sprintf("+%d", file.Additions)).Font(FontMono).FontSize(11).FontWeight(600).TextColor(pal.SuccessText).Shrink(0)
					ui.Text(c, fmt.Sprintf("−%d", file.Deletions)).Font(FontMono).FontSize(11).FontWeight(600).TextColor(pal.DangerText).Shrink(0)
				})
				if file.Patch != "" {
					ui.Column(c).FillWidth().Padding(6, 0).Children(func() {
						lines := strings.Split(file.Patch, "\n")
						maxLines := min(len(lines), 160)
						for li := range maxLines {
							raw := lines[li]
							bg, fg := ui.Transparent, t.Text
							switch {
							case strings.HasPrefix(raw, "@@"):
								bg, fg = pal.InfoSoft, pal.InfoText
							case strings.HasPrefix(raw, "+") && !strings.HasPrefix(raw, "+++"):
								bg, fg = pal.SuccessSoft, pal.SuccessText
							case strings.HasPrefix(raw, "-") && !strings.HasPrefix(raw, "---"):
								bg, fg = pal.DangerSoft, pal.DangerText
							default:
								fg = t.TextMuted
							}
							row := ui.Row(c).FillWidth().Padding(1, 12)
							if bg != ui.Transparent {
								row.Background(bg)
							}
							row.Children(func() {
								ui.Text(c, raw).Font(FontMono).FontSize(11).TextColor(fg).Wrap()
							})
						}
					})
				}
			})
		}
	})
}

func (a *App) forgePRCommentsSubtab(c *ui.Context, host store.ForgeHost, repo string, d *forge.PRDetail, t *ui.Theme, pal Palette) {
	if len(d.Comments) == 0 {
		ui.Text(c, locales.ForgeNoComments()).FontSize(12.5).TextColor(t.TextMuted)
		return
	}
	ui.Column(c).FillWidth().Gap(10).Children(func() {
		for _, cm := range d.Comments {
			ui.Column(c.Key("forge-cmt:"+strconv.FormatInt(cm.ID, 10))).FillWidth().Padding(10, 12).Gap(6).
				Radius(8).Background(pal.Subtle).BorderWidth(1).BorderColor(pal.Line).Children(func() {
				ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Text(c, "@"+cm.Author).Font(FontMono).FontSize(11.5).FontWeight(600).TextColor(t.Text)
					if age := forgeRelativeAge(c.Now(), cm.CreatedAt); age != "" {
						ui.Text(c, age).Font(FontMono).FontSize(11).TextColor(pal.TextFaint)
					}
				})
				a.forgeMarkdownWithImages(c, fmt.Sprintf("pr-cmt-%d", cm.ID), host, repo, strings.TrimSpace(cm.Body), t, pal)
			})
		}
	})
}

func (a *App) forgePRPipelineSubtab(c *ui.Context, host store.ForgeHost, repo string, d *forge.PRDetail, t *ui.Theme, pal Palette) {
	s := &a.forge.repo
	pipeID := d.HeadPipelineID
	var curPipe forge.Pipeline
	if pipeID > 0 {
		curPipe = forge.Pipeline{
			ID:     pipeID,
			Ref:    d.SourceBranch,
			Status: d.PipelineStatus,
		}
	} else {
		a.ensureForgePipelinesLoaded(host, repo)
		mrRef := fmt.Sprintf("refs/merge-requests/%d/head", d.Number)
		for _, p := range s.pipes {
			if p.Ref == d.SourceBranch || p.Ref == mrRef {
				curPipe = p
				pipeID = p.ID
				break
			}
		}
	}
	if pipeID == 0 {
		if s.pipesLoading {
			ui.Text(c, locales.ForgeLoading()).FontSize(12.5).TextColor(t.TextMuted)
			return
		}
		ui.Text(c, locales.ForgePipelineNone()).FontSize(12.5).TextColor(t.TextMuted)
		return
	}
	if s.selectedPipe != pipeID {
		s.selectedPipe = pipeID
		s.jobsLoadedKey = ""
	}
	a.ensureForgeJobsLoaded(host, repo, pipeID)
	a.forgeStageGraphView(c, host, repo, curPipe, t, pal)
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

func (a *App) forgePipelinesView(c *ui.Context, host store.ForgeHost, repo string, t *ui.Theme, pal Palette) {
	s := &a.forge.repo
	if s.pipesErr != "" {
		warningRow(c, s.pipesErr)
	}

	// Resolve default branch from loaded repo metadata, PR targets, or pipeline refs.
	defaultRef := a.forgeDefaultBranch(repo)
	if s.pipeRefFilter != "" && defaultRef != "" && s.pipeRefFilter != defaultRef {
		s.pipeRefFilter = ""
	}

	renderBranchFilter := func() {
		if defaultRef == "" {
			return
		}
		refIdx := 0
		if s.pipeRefFilter == defaultRef {
			refIdx = 1
		}
		prevIdx := refIdx
		segments(c, "forge-pipe-ref-filter", &refIdx, []segment{
			{locales.ForgeFilterAll(), ""},
			{defaultRef, ""},
		})
		if refIdx != prevIdx {
			if refIdx == 1 {
				s.pipeRefFilter = defaultRef
			} else {
				s.pipeRefFilter = ""
			}
			s.pipesLoadedKey = ""
			s.pipes = nil
			s.selectedPipe = 0
			s.jobsLoadedKey = ""
			s.jobs = nil
			s.selectedJob = 0
			s.logOpen = false
			a.ensureForgePipelinesLoaded(host, repo)
		}
	}

	if s.pipesLoading && len(s.pipes) == 0 {
		ui.Column(c).Gap(10).Children(func() {
			if s.pipeRefFilter != "" {
				renderBranchFilter()
			}
			ui.Row(c).Padding(24, 0).Center().Children(func() {
				ui.Text(c, locales.ForgeLoading()).FontSize(13).TextColor(t.TextMuted)
			})
		})
		return
	}
	if len(s.pipes) == 0 {
		ui.Column(c).Gap(10).Children(func() {
			if s.pipeRefFilter != "" {
				renderBranchFilter()
			}
			groupIsland(c, "forge-pipes-empty", func() {
				ui.Row(c).Padding(24, 18).Center().Children(func() {
					ui.Text(c, locales.ForgePipelineNone()).FontSize(13).TextColor(t.TextMuted)
				})
			})
		})
		return
	}

	visiblePipes := s.pipes

	var curPipe forge.Pipeline
	for _, p := range visiblePipes {
		if p.ID == s.selectedPipe {
			curPipe = p
			break
		}
	}
	if curPipe.ID == 0 {
		curPipe = visiblePipes[0]
		s.selectedPipe = curPipe.ID
	}
	a.ensureForgeJobsLoaded(host, repo, curPipe.ID)

	selectPipe := func(p forge.Pipeline) {
		if s.selectedPipe != p.ID {
			s.selectedPipe = p.ID
			s.jobsLoadedKey = ""
			s.selectedJob = 0
			s.logOpen = false
			a.ensureForgeJobsLoaded(host, repo, p.ID)
		}
		s.pipePickerOpen = false
	}

	renderPipeListItems := func(onPick func(forge.Pipeline)) {
		for _, item := range visiblePipes {
			p := item
			active := p.ID == curPipe.ID
			refLbl := forgePipelineDisplayRef(p, s.prs, host.Kind)
			row := ui.ButtonBase(c.Key("forge-pipe-item:"+strconv.FormatInt(p.ID, 10))).Column().FillWidth().
				AlignItems(ui.Start).Padding(10, 12).Gap(4).Radius(9).
				BorderWidth(1).BorderColor(ui.Transparent).
				Label(fmt.Sprintf("#%d · %s", p.ID, refLbl)).OnClick(func() { onPick(p) })
			if active {
				row.Background(pal.AccentSoft).BorderColor(Accent.Alpha(0.35))
			} else if row.Hovered() {
				row.Background(pal.RowHover)
			}
			row.Children(func() {
				ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
					numCol := t.TextMuted
					if active {
						numCol = pal.AccentInk
					}
					ui.Text(c, fmt.Sprintf("#%d", p.ID)).Font(FontMono).FontSize(11).FontWeight(700).TextColor(numCol).SingleLine()
					if age := forgeRelativeAge(c.Now(), p.UpdatedAt); age != "" {
						ui.Text(c, age).Font(FontMono).FontSize(10.5).TextColor(pal.TextFaint).SingleLine()
					}
					ui.Box(c).Grow(1).MinWidth(0)
					if lbl, bg, fg := forgeStatusVisual(t, p.Status); lbl != "" {
						aiTag(c, lbl, bg, fg)
					}
				})
				clipped(c, refLbl).FontSize(12.5).FontWeight(600).TextColor(t.Text)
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
					clipped(c, strings.Join(metaParts, " · ")).Font(FontMono).FontSize(11).TextColor(pal.TextFaint)
				}
			})
		}
	}

	renderPipeDetail := func() {
		scrollIsland(c, "forge-pipeline-stages-scroll", func() {
			ui.Row(c).FillWidth().Padding(12, 16).Gap(10).AlignItems(ui.Center).Wrap().
				BorderWidth(0, 0, 1, 0).BorderColor(pal.Line).Children(func() {
				pipeTitle := fmt.Sprintf("#%d", curPipe.ID)
				if curPipe.Name != "" && !strings.HasPrefix(curPipe.Name, "#") {
					pipeTitle = curPipe.Name + " " + pipeTitle
				}
				ui.Text(c, pipeTitle).FontSize(13.5).FontWeight(700).TextColor(t.Text).SingleLine()
				if lbl, bg, fg := forgeStatusVisual(t, curPipe.Status); lbl != "" {
					aiTag(c, lbl, bg, fg)
				}
				meta := forgePipelineDisplayRef(curPipe, s.prs, host.Kind)
				if curPipe.SHA != "" {
					meta += " · " + curPipe.SHA
				}
				clipped(c, meta).Font(FontMono).FontSize(11.5).TextColor(t.TextMuted)
				if s.pollStop != nil {
					aiTag(c, "● "+locales.ForgePipelineLivePoll(), pal.InfoSoft, pal.InfoText)
				}

				ui.Box(c).Grow(1).MinWidth(0)

				if curPipe.WebURL != "" {
					kubeIconAction(c.Key("forge-pipe-web"), "external-link", locales.ForgeOpenInBrowser()).OnClick(func() {
						c.OpenURL(curPipe.WebURL)
					})
				}
				if curPipe.Status == forge.StatusRunning || curPipe.Status == forge.StatusPending {
					ui.Button(c.Key("forge-pipe-cancel"), locales.ForgeCancelPipeline()).Height(podActionHeight).Shrink(0).OnClick(func() {
						a.openForgeConfirmCancelPipeline(host, repo, curPipe)
					})
				}
			})
		}, func() {
			ui.Column(c).FillWidth().Padding(14, 16).Gap(10).Children(func() {
				a.forgeStageGraphView(c, host, repo, curPipe, t, pal)
			})
		}, nil)
	}

	if narrow(c) {
		ui.Column(c).Grow(1).MinHeight(0).Gap(10).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
				pickerLbl := fmt.Sprintf("#%d · %s", curPipe.ID, forgePipelineDisplayRef(curPipe, s.prs, host.Kind))
				trigger := ui.ButtonBase(c.Key("forge-narrow-pipe-picker")).Row().Height(controlHeight).Padding(0, 10).Radius(8).
					Gap(6).AlignItems(ui.Center).Background(t.Surface).BorderWidth(1).BorderColor(pal.ControlBorder).
					Label(pickerLbl).OnClick(func() { s.pipePickerOpen = !s.pipePickerOpen })
				trigger.Children(func() {
					ui.Icon(c, Icon("play")).Size(13, 13).TextColor(t.TextMuted)
					ui.Text(c, pickerLbl).FontSize(12).FontWeight(500).TextColor(t.Text).SingleLine()
					ui.Icon(c, Icon("chevron-down")).Size(12, 12).TextColor(t.TextMuted)
				})
				styledPopover(c, trigger, &s.pipePickerOpen, func() {
					ui.Column(c).Width(320).MaxHeight(360).Gap(2).Children(func() {
						renderPipeListItems(selectPipe)
					})
				})
				renderBranchFilter()
			})
			renderPipeDetail()
		})
		return
	}

	ui.Row(c).Grow(1).MinHeight(0).Gap(12).AlignItems(ui.Stretch).Children(func() {
		left := ui.Column(c.Key("forge-pipe-list-rail")).Width(310).Shrink(0).FillHeight()
		var railHeader func()
		if defaultRef != "" {
			railHeader = func() {
				ui.Row(c).FillWidth().Padding(8, 10).AlignItems(ui.Center).
					BorderWidth(0, 0, 1, 0).BorderColor(pal.Line).Children(func() {
					renderBranchFilter()
				})
			}
		}
		scrollIslandSized(c, left, "forge-pipe-list-scroll", railHeader, func() {
			ui.Column(c).Padding(6, 6).Gap(4).Children(func() {
				renderPipeListItems(selectPipe)
			})
		}, nil)
		ui.Column(c).Grow(1).MinWidth(0).FillHeight().Children(func() {
			renderPipeDetail()
		})
	})
}

func (a *App) forgeStageGraphView(c *ui.Context, host store.ForgeHost, repo string, curPipe forge.Pipeline, t *ui.Theme, pal Palette) {
	s := &a.forge.repo
	if s.jobsErr != "" {
		warningRow(c, s.jobsErr)
		return
	}
	if s.jobsLoading && len(s.jobs) == 0 {
		ui.Row(c).Padding(18, 0).Center().Children(func() {
			ui.Text(c, locales.ForgeLoading()).FontSize(12.5).TextColor(t.TextMuted)
		})
		return
	}
	if len(s.jobs) == 0 {
		ui.Text(c, locales.ForgePipelineNone()).FontSize(12.5).TextColor(t.TextMuted)
		return
	}

	failedCount := 0
	for _, j := range s.jobs {
		if j.Status == forge.StatusFailed {
			failedCount++
		}
	}
	if failedCount > 0 {
		ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
			chipBg, chipFg, chipBr := t.Background, t.TextMuted, pal.ControlBorder
			if s.pipeFailedOnly {
				chipBg, chipFg, chipBr = pal.DangerSoft, pal.DangerText, t.Danger.Alpha(0.4)
			}
			lbl := fmt.Sprintf("✕ %s (%d)", locales.ForgeStatusFailed(), failedCount)
			chipBtn := ui.ButtonBase(c.Key("forge-jobs-failed-chip")).Row().Height(26).Padding(0, 10).Radius(999).
				AlignItems(ui.Center).Background(chipBg).BorderWidth(1).BorderColor(chipBr).
				Label(lbl).OnClick(func() { s.pipeFailedOnly = !s.pipeFailedOnly })
			if !s.pipeFailedOnly && chipBtn.Hovered() {
				chipBtn.Background(pal.RowHover)
			}
			chipBtn.Children(func() {
				ui.Text(c, lbl).FontSize(11.5).FontWeight(600).TextColor(chipFg).SingleLine()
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
	ui.Column(c.Key("forge-stages-vlist")).FillWidth().Gap(12).Children(func() {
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
			titledGroupIsland(c, "forge-stage:"+st.name, nil, st.name, func() {
				ui.Text(c, strconv.Itoa(len(st.jobs))).Font(FontMono).FontSize(11).TextColor(pal.TextFaint).SingleLine()
				if stFailed > 0 {
					aiTag(c, fmt.Sprintf("✕ %d", stFailed), pal.DangerSoft, pal.DangerText)
				} else if stPassed == len(st.jobs) && stPassed > 0 {
					aiTag(c, fmt.Sprintf("● %d", stPassed), pal.SuccessSoft, pal.SuccessText)
				}
			}, func() {

				// Job rows inside stage
				for ji, item := range st.jobs {
					job := item
					sel := s.logOpen && job.ID == s.selectedJob
					lbl, bg, fg := forgeStatusVisual(t, job.Status)
					row := ui.Row(c.Key("forge-job:"+strconv.FormatInt(job.ID, 10))).FillWidth().
						Padding(6, 16).MinHeight(44).Gap(10).AlignItems(ui.Center)
					if ji > 0 {
						row.BorderWidth(1, 0, 0, 0).BorderColor(pal.Line)
					}
					if sel {
						row.Background(pal.ActiveRow)
					} else if row.Hovered() {
						row.Background(pal.RowHover)
					}
					row.Children(func() {
						click := ui.ButtonBase(c.Key("forge-job-open:" + strconv.FormatInt(job.ID, 10))).
							Row().Grow(1).MinWidth(0).Gap(10).AlignItems(ui.Center).Label(job.Name).OnClick(func() {
							a.openForgeJobLog(host, repo, job)
						})
						click.Children(func() {
							clipped(c, job.Name).Grow(1).MinWidth(0).Font(FontMono).FontSize(12).FontWeight(500).TextColor(t.Text)
							ui.Row(c).Width(104).Shrink(0).AlignItems(ui.Center).Children(func() {
								if lbl != "" {
									aiTag(c, lbl, bg, fg)
								}
							})
							ui.Row(c).Width(60).Shrink(0).Justify(ui.End).AlignItems(ui.Center).Children(func() {
								if dur := forgeDurationLabel(job.DurationSec); dur != "" {
									ui.Text(c, dur).Font(FontMono).FontSize(11).TextColor(pal.TextFaint).SingleLine()
								}
							})
						})
						ui.Row(c).Width(92).Shrink(0).Justify(ui.End).AlignItems(ui.Center).Children(func() {
							if job.Manual {
								ui.Button(c.Key("forge-job-play:"+strconv.FormatInt(job.ID, 10)), locales.ForgeJobTrigger()).
									Height(rowControlHeight).Shrink(0).OnClick(func() {
									a.openForgeConfirmManualJob(host, repo, curPipe, job)
								})
							} else {
								ui.Icon(c, Icon("chevron-right")).Size(13, 13).TextColor(pal.TextFaint).Shrink(0)
							}
						})
					})
				}
			})
		}
	})
}

func (a *App) forgeJobLogDrawerView(c *ui.Context, host store.ForgeHost, repo string, t *ui.Theme) {
	s := &a.forge.repo
	rows := s.log.matches()
	if s.log.match >= len(rows) {
		s.log.match = 0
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

	a.renderLogDrawer(c, &s.logDrawer, logDrawerConfig{
		drawerKey:  "forge-job-log-drawer",
		title:      s.selectedJobNm,
		subtitle:   sub,
		statusDot:  dot,
		closeLabel: locales.Cancel(),
		log:        &s.log,
		exportName: s.selectedJobNm,
		statusChip: func() {
			if lbl, _, fg := forgeStatusVisual(t, s.selectedJobSt); lbl != "" {
				ui.Text(c, lbl).FontSize(11).FontWeight(600).TextColor(fg).SingleLine()
			}
		},
		extraActions: func() {
			retryBtn := ui.ButtonBase(c.Key("forge-log-retry")).Row().Height(24).Padding(0, 10).Radius(6).
				Gap(5).Justify(ui.Center).AlignItems(ui.Center).Shrink(0).
				Background(logInputBg).BorderWidth(1).BorderColor(logBorderColor).
				Label(locales.ForgeJobRetry()).OnClick(func() {
				a.openForgeConfirmRetryJob(host, repo, curPipe, forge.Job{ID: s.selectedJob, Name: s.selectedJobNm})
			})
			if retryBtn.Hovered() {
				retryBtn.Background(logBorderColor)
			}
			retryBtn.Children(func() {
				ui.Icon(c, Icon("refresh-cw")).Size(12, 12).TextColor(logTextFg).Shrink(0)
				ui.Text(c, locales.ForgeJobRetry()).FontSize(11).FontWeight(500).TextColor(logTextFg).SingleLine()
			})
		},
		controls: func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Wrap().Children(func() {
				s.log.darkSearchControls(c, rows)
			})
			if len(s.log.lines) > 0 {
				s.log.darkFilterBar(c)
			}
		},
		body: func() {
			switch {
			case s.logLoading && len(s.log.lines) == 0:
				ui.Column(c).Grow(1).Center().Children(func() {
					ui.Text(c, locales.ForgeJobLogLoading()).FontSize(12.5).TextColor(logTextMuted)
				})
			case s.log.err != nil:
				ui.Column(c).Padding(14, 16).Children(func() {
					ui.Text(c, s.log.err.Error()).Font(FontMono).FontSize(12).TextColor(logStatusRed).Wrap()
				})
			case len(s.log.lines) == 0:
				ui.Column(c).Grow(1).Center().Children(func() {
					ui.Text(c, locales.ForgeJobLogEmpty()).FontSize(12.5).TextColor(logTextMuted)
				})
			default:
				s.log.logLines(c, rows)
			}
		},
		onClose: func() {
			if s.logStop != nil {
				s.logStop()
				s.logStop = nil
			}
			s.logOpen = false
			s.selectedJob = 0
		},
	})
}

func (a *App) markForgePRReady(host store.ForgeHost, repo string, pr forge.PullRequest) {
	if a.ForgeUpdatePR == nil {
		return
	}
	s := &a.forge.repo
	s.actionBusy = true
	s.actionErr = ""
	draft := false
	title := strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(pr.Title, "Draft:"), "draft:"))
	a.ForgeUpdatePR(host, repo, pr.Number, forge.UpdatePRInput{
		Title: &title,
		Draft: &draft,
	}, func(_ forge.PullRequest, err error) {
		s.actionBusy = false
		if err != nil {
			s.actionErr = err.Error()
			return
		}
		a.refreshForgeRepo(host, repo)
	})
}
