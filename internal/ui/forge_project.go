package ui

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/forge"
	"github.com/Blinks44/hearth/internal/projects"
	"github.com/Blinks44/hearth/internal/store"
	"github.com/Blinks44/hearth/locales"
)

// projectForgeTab renders the 5th contextual "GitHub" / "GitLab" tab inside a
// project's detail page over the shared forgeRepoView component.
func (a *App) projectForgeTab(p projects.Project, match forge.ProjectMatch) {
	ui.DynamicOn(func() string {
		a.readForge()
		if m, ok := a.projectForgeMatch(p); ok && m.Connected {
			return m.Host.ID + "|" + m.Remote.RepoPath
		}
		if match.Connected {
			return match.Host.ID + "|" + match.Remote.RepoPath
		}
		return ""
	}, func(connKey string) {
		curMatch := match
		if m, ok := a.projectForgeMatch(p); ok {
			curMatch = m
		}
		provTitle := forgeProviderTitle(curMatch.Kind)

		if connKey == "" {
			ui.Dynamic(func() {
				a.readSnap()
				a.readForge()
				var detMatch *detectedCLIHost
				if st, ok := a.toolState("git"); ok && st.Git != nil {
					for _, d := range a.undetectedForgeCLIHosts(st.Git) {
						if d.Kind == curMatch.Kind && d.Host == curMatch.Remote.Host {
							cp := d
							detMatch = &cp
							break
						}
					}
				}
				groupIsland("project-forge-unconnected", func() {
					ui.Column().Style(s.Width(s.Fill), s.Padding(24, 20), s.Gap(10), s.Align(s.Start)).Children(func() {
						ui.Text(locales.ForgeProjectNotConnectedTitle(provTitle, curMatch.Remote.Host)).Style(s.FontSize(14), s.FontWeight(700), s.TextColor(s.Palette.Text))
						ui.Text(locales.ForgeProjectNotConnectedHint(curMatch.Remote.Host, curMatch.Remote.RepoPath)).Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted))
						ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
							if detMatch != nil {
								det := *detMatch
								ui.PrimaryButton(locales.ForgeConnectDetected() + " (" + det.CLI + ")").Key("proj-forge-connect-cli").Style(s.Height(controlHeight)).OnClick(func() {
									a.connectDetectedCLIHost(det)
									a.projectTab = 4
									a.projectTabDir = p.Dir
									a.Notify()
									a.OpenProject(p.Dir)
								})
							}
							btn := ui.Button(locales.ForgeConnectHost()).Key("proj-forge-connect-pat").Style(s.Height(controlHeight))
							if detMatch == nil {
								btn = ui.PrimaryButton(locales.ForgeConnectHost()).Key("proj-forge-connect-pat").Style(s.Height(controlHeight))
							}
							btn.OnClick(func() {
								a.openForgeHostDialogPrefilled(curMatch.Kind, "https://"+curMatch.Remote.Host, store.ForgeAuthToken)
							})
						})
					})
				})
			})
			return
		}

		// Connected host: highlight the current branch's open PR/MR (if present) or
		// offer 1-click Create PR/MR from the current branch, then render the shared
		// Repo View below.
		ui.Dynamic(func() {
			a.readForge()
			curBranch := ""
			if p.Git != nil {
				curBranch = strings.TrimSpace(p.Git.Branch)
			}
			var branchPR *forge.PullRequest
			if curBranch != "" && a.forge.repo.hostID == curMatch.Host.ID && a.forge.repo.repo == curMatch.Remote.RepoPath {
				for i := range a.forge.repo.prs {
					pr := a.forge.repo.prs[i]
					if pr.State == "open" && pr.SourceBranch == curBranch {
						branchPR = &pr
						break
					}
				}
			}

			if branchPR != nil {
				pr := *branchPR
				ui.Row().Key("proj-forge-branch-banner").Style(s.Width(s.Fill), s.Radius(12), s.Overflow(s.Clip), s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(Accent.Alpha(0.35)), s.Align(s.Stretch)).Children(func() {
					ui.Box().Style(s.Width(4), s.NoShrink(true), s.Background(Accent))
					ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Padding(12, 16), s.Gap(10), s.Align(s.Center), s.Wrap(true)).Children(func() {
						ui.Column().Style(s.Grow(1), s.MinWidth(220), s.Gap(4)).Children(func() {
							ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
								aiTag(strings.ToUpper(locales.ForgeCurrentBranchBadge()), pal.AccentSoft, pal.AccentInk)
								clipped(forgeRepoBannerTitle(curMatch.Host, pr)).Style(s.FontSize(13.5), s.FontWeight(700), s.TextColor(s.Palette.Text))
							})
							sub := fmt.Sprintf("%s → %s", pr.SourceBranch, pr.TargetBranch)
							if lbl, _, _ := forgeStatusVisual(pr.PipelineStatus); lbl != "" {
								sub += " · " + lbl
							}
							clipped(sub).Style(s.Font(FontMono), s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
						})
						ui.Row().Style(s.Gap(6), s.NoShrink(true), s.Align(s.Center)).Children(func() {
							ui.PrimaryButton(locales.ForgeMerge()).Key("proj-forge-cur-merge").Style(s.Height(controlHeight)).OnClick(func() {
								a.openForgeConfirmPR(forgeConfirmMerge, curMatch.Host, curMatch.Remote.RepoPath, pr)
							})
							ui.Button(locales.ForgeTabPipelines()).Key("proj-forge-cur-pipe").Style(s.Height(controlHeight)).OnClick(func() {
								a.forge.repo.tab = 1
								a.NotifyForge()
								a.ensureForgePipelinesLoaded(curMatch.Host, curMatch.Remote.RepoPath)
							})
						})
					})
				})
			} else if curBranch != "" && curBranch != "main" && curBranch != "master" {
				btnText := locales.ForgeNewPRFromBranch(curBranch)
				if curMatch.Kind == store.ForgeKindGitLab {
					btnText = locales.ForgeNewMRFromBranch(curBranch)
				}
				infoBanner(fmt.Sprintf("%s · %s", curMatch.Remote.RepoPath, curBranch), func() {
					ui.PrimaryButton("+ "+btnText).Key("proj-forge-create-branch-pr").Style(s.Height(rowControlHeight), s.NoShrink(true)).OnClick(func() {
						a.openForgeCreatePRDialog(curMatch.Host, curMatch.Remote.RepoPath, curBranch, "main")
					})
				})
			}
		})

		// Shared Repo View (PR/MR + Pipelines & ANSI Logs) with project context.
		ui.Column().Key("proj-forge-repo-wrap").Style(s.Width(s.Fill), s.MinHeight(560), s.Gap(12)).Children(func() {
			a.forgeRepoView(curMatch.Host, curMatch.Remote.RepoPath, &p)
		})
	})
}
