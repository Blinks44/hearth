package ui

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/forge"
	"github.com/Blinks44/hearth/internal/projects"
	"github.com/Blinks44/hearth/internal/store"
	"github.com/Blinks44/hearth/locales"
)

// projectForgeTab renders the 5th contextual "GitHub" / "GitLab" tab inside a
// project's detail page over the shared forgeRepoView component.
func (a *App) projectForgeTab(c *ui.Context, p projects.Project, match forge.ProjectMatch) {
	t := c.Theme()
	pal := Colors(t)
	provTitle := forgeProviderTitle(match.Kind)

	if !match.Connected {
		// Check whether gh / glab CLI is already signed in to this host so the
		// user can connect with a single click.
		var detMatch *detectedCLIHost
		if st, ok := a.toolState("git"); ok && st.Git != nil {
			for _, d := range a.undetectedForgeCLIHosts(st.Git) {
				if d.Kind == match.Kind && d.Host == match.Remote.Host {
					cp := d
					detMatch = &cp
					break
				}
			}
		}
		groupIsland(c, "project-forge-unconnected", func() {
			ui.Column(c).FillWidth().Padding(24, 20).Gap(10).AlignItems(ui.Start).Children(func() {
				ui.Text(c, locales.ForgeProjectNotConnectedTitle(provTitle, match.Remote.Host)).FontSize(14).FontWeight(700).TextColor(t.Text)
				ui.Text(c, locales.ForgeProjectNotConnectedHint(match.Remote.Host, match.Remote.RepoPath)).FontSize(12.5).TextColor(t.TextMuted).Wrap()
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					if detMatch != nil {
						det := *detMatch
						ui.PrimaryButton(c.Key("proj-forge-connect-cli"), locales.ForgeConnectDetected()+" ("+det.CLI+")").Height(controlHeight).OnClick(func() {
							a.connectDetectedCLIHost(det)
							a.projectTab = 4
							a.projectTabDir = p.Dir
							a.OpenProject(p.Dir)
						})
					}
					btn := ui.Button(c.Key("proj-forge-connect-pat"), locales.ForgeConnectHost()).Height(controlHeight)
					if detMatch == nil {
						btn = ui.PrimaryButton(c.Key("proj-forge-connect-pat"), locales.ForgeConnectHost()).Height(controlHeight)
					}
					btn.OnClick(func() {
						a.openForgeHostDialogPrefilled(match.Kind, "https://"+match.Remote.Host, store.ForgeAuthToken)
					})
				})
			})
		})
		return
	}

	// Connected host: highlight the current branch's open PR/MR (if present) or
	// offer 1-click Create PR/MR from the current branch, then render the shared
	// Repo View below.
	curBranch := ""
	if p.Git != nil {
		curBranch = strings.TrimSpace(p.Git.Branch)
	}
	var branchPR *forge.PullRequest
	if curBranch != "" && a.forge.repo.hostID == match.Host.ID && a.forge.repo.repo == match.Remote.RepoPath {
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
		ui.Row(c.Key("proj-forge-branch-banner")).FillWidth().Radius(12).Clip().
			Background(t.Background).BorderWidth(1).BorderColor(Accent.Alpha(0.35)).AlignItems(ui.Stretch).Children(func() {
			ui.Box(c).Width(4).Shrink(0).Background(Accent)
			ui.Row(c).Grow(1).MinWidth(0).Padding(12, 16).Gap(10).AlignItems(ui.Center).Wrap().Children(func() {
				ui.Column(c).Grow(1).MinWidth(220).Gap(4).Children(func() {
					ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
						aiTag(c, strings.ToUpper(locales.ForgeCurrentBranchBadge()), pal.AccentSoft, pal.AccentInk)
						clipped(c, forgeRepoBannerTitle(match.Host, pr)).FontSize(13.5).FontWeight(700).TextColor(t.Text)
					})
					sub := fmt.Sprintf("%s → %s", pr.SourceBranch, pr.TargetBranch)
					if lbl, _, _ := forgeStatusVisual(t, pr.PipelineStatus); lbl != "" {
						sub += " · " + lbl
					}
					clipped(c, sub).Font(FontMono).FontSize(11.5).TextColor(t.TextMuted)
				})
				ui.Row(c).Gap(6).Shrink(0).AlignItems(ui.Center).Children(func() {
					ui.PrimaryButton(c.Key("proj-forge-cur-merge"), locales.ForgeMerge()).Height(controlHeight).OnClick(func() {
						a.openForgeConfirmPR(forgeConfirmMerge, match.Host, match.Remote.RepoPath, pr)
					})
					ui.Button(c.Key("proj-forge-cur-pipe"), locales.ForgeTabPipelines()).Height(controlHeight).OnClick(func() {
						a.forge.repo.tab = 1
						a.ensureForgePipelinesLoaded(match.Host, match.Remote.RepoPath)
					})
				})
			})
		})
	} else if curBranch != "" && curBranch != "main" && curBranch != "master" {
		btnText := locales.ForgeNewPRFromBranch(curBranch)
		if match.Kind == store.ForgeKindGitLab {
			btnText = locales.ForgeNewMRFromBranch(curBranch)
		}
		infoBanner(c, fmt.Sprintf("%s · %s", match.Remote.RepoPath, curBranch), func() {
			ui.PrimaryButton(c.Key("proj-forge-create-branch-pr"), "+ "+btnText).Height(rowControlHeight).Shrink(0).OnClick(func() {
				a.openForgeCreatePRDialog(match.Host, match.Remote.RepoPath, curBranch, "main")
			})
		})
	}

	// Shared Repo View (PR/MR + Pipelines & ANSI Logs) with project context.
	ui.Column(c.Key("proj-forge-repo-wrap")).FillWidth().MinHeight(560).Gap(12).Children(func() {
		a.forgeRepoView(c, match.Host, match.Remote.RepoPath, &p)
	})
}
