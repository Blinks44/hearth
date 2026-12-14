package ui

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/forge"
	"github.com/Blinks44/hearth/internal/store"
	"github.com/Blinks44/hearth/locales"
)

// forgeHostView renders the unified Database-Viewer-style GitHub / GitLab host
// workspace: fixed Inbox & Repositories tabs plus closable repository tabs and
// a shared header breadcrumb with host and repository quick-jump pickers.
func (a *App) forgeHostView(c *ui.Context, hostID, repo, tabQuery, prQuery string) {
	host, ok := store.FindForgeHost(a.ForgeHosts, hostID)
	if !ok && len(a.ForgeHosts) > 0 {
		host = a.ForgeHosts[0]
		ok = true
	}
	if !ok {
		ui.Column(c).Fill().Children(func() {
			a.headerWith(c, locales.ForgeSectionTitle(), "", headerExtras{
				rootIcon:    "brand/git",
				rootLabel:   "Git",
				rootTooltip: locales.ForgeBackToGit(),
				rootClick:   func() { a.router.Push(gitPage) },
			})
			ui.Column(c).Grow(1).Center().Gap(10).Children(func() {
				ui.Text(c, locales.ForgeNoHostsTitle()).FontSize(14).FontWeight(600).TextColor(c.Theme().Text)
				ui.PrimaryButton(c.Key("forge-empty-connect"), locales.ForgeConnectHost()).Height(controlHeight).OnClick(func() {
					a.openForgeHostDialog(nil)
				})
			})
		})
		return
	}

	if a.forge.hostID != host.ID {
		a.stopForgeLiveStreams()
		a.forge.hostID = host.ID
		a.forge.activeTab = forgeTabInbox
		a.forge.openRepos = nil
		a.forge.repoTabs = nil
		a.forge.selectedGroup = ""
		a.forge.repoQuery = ""
		a.forge.inboxQuery = ""
		a.forge.inboxLoadedID = ""
		a.forge.groupsLoadedID = ""
		a.forge.reposLoadedKey = ""
		a.forge.repo = forgeRepoState{}
	}

	routeKey := host.ID + "|" + repo + "|" + tabQuery + "|" + prQuery
	if a.forge.hostRouteKey != routeKey {
		a.forge.hostRouteKey = routeKey
		if repo != "" {
			prNum, _ := strconv.Atoi(prQuery)
			a.activateForgeRepoTab(host.ID, repo, tabQuery, prNum)
		} else {
			switch tabQuery {
			case "repos":
				a.forge.activeTab = forgeTabRepos
			case "inbox":
				a.forge.activeTab = forgeTabInbox
			}
		}
	}
	if a.forge.activeTab == "" {
		a.forge.activeTab = forgeTabInbox
	}

	activeRepo := a.activeForgeRepoName()
	if activeRepo == "" {
		a.stopForgeLiveStreams()
	}

	t := c.Theme()
	pal := Colors(t)

	// Always keep Inbox count fresh on demand when entering the host workspace.
	a.ensureForgeInboxLoaded(host)

	ui.Column(c).Fill().Children(func() {
		a.forgeHostHeader(c, host, activeRepo)
		a.forgeHostTabStrip(c, host)

		switch {
		case activeRepo != "":
			ui.Column(c).Grow(1).MinHeight(0).Padding(0, 28, 16, 28).Gap(12).Children(func() {
				a.forgeRepoView(c, host, activeRepo, nil)
			})
			if a.forge.repo.logOpen && a.forge.repo.selectedJob > 0 {
				a.forgeJobLogDrawerView(c, host, activeRepo, t)
			}
		case a.forge.activeTab == forgeTabRepos:
			a.ensureForgeGroupsLoaded(host)
			a.ensureForgeReposLoaded(host)
			a.forgeGroupsReposBody(c, host, t, pal)
		default:
			a.forgeInboxBody(c, host, t, pal)
		}
	})
}

// forgeHostHeader matches Database Viewer's breadcrumb header:
// ← → | Git / [brand 2gis ▾] / [git-branch repo ▾] ... status / actions.
func (a *App) forgeHostHeader(c *ui.Context, host store.ForgeHost, activeRepo string) {
	t := c.Theme()
	pal := Colors(t)
	right := float32(28)
	if bar := c.TitleBar(); bar.Right > 0 {
		right = bar.Right + 12
	}

	ui.Row(c).Height(56).Shrink(0).AlignItems(ui.Center).Gap(6).Padding(0, right, 0, 20).
		DragWindow().Children(func() {
		a.historyNav(c)
		breadcrumbRoot(c, "forge-root", "brand/git", "Git", locales.ForgeBackToGit(), func() {
			a.router.Push(gitPage)
		})
		pathSlash(c)

		// Host switcher breadcrumb (identical to dbPathButton)
		hostAnchor := dbPathButton(c, "forge-host-switcher", forgeProviderBrandIcon(host.Kind), host.DisplayName(), 180, activeRepo == "")
		if hostAnchor.Clicked() {
			a.forge.hostPopOpen = !a.forge.hostPopOpen
		}
		styledPopover(c, hostAnchor, &a.forge.hostPopOpen, func() {
			ui.Column(c).MinWidth(240).MaxWidth(340).Gap(2).Children(func() {
				for _, cand := range a.ForgeHosts {
					h := cand
					active := h.ID == host.ID
					item := ui.ButtonBase(c.Key("forge-switch-opt:"+h.ID)).Row().FillWidth().Padding(7, 10).Radius(8).
						Gap(8).AlignItems(ui.Center).Label(h.DisplayName()).OnClick(func() {
						a.forge.hostPopOpen = false
						a.openForgeHost(h.ID)
					})
					if item.Hovered() {
						item.Background(menuHoverBg(t))
					}
					item.Children(func() {
						iconOrLogo(c, forgeProviderBrandIcon(h.Kind), 15, t.TextMuted)
						ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
							clipped(c, h.DisplayName()).FontSize(12.5).FontWeight(500).TextColor(t.Text)
							if h.Username != "" {
								clipped(c, "@"+h.Username).Font(FontMono).FontSize(11).TextColor(t.TextMuted)
							}
						})
						if active {
							ui.Icon(c, Icon("check")).Size(13, 13).TextColor(Accent).Shrink(0)
						}
					})
				}
				ui.Box(c).FillWidth().Height(1).Margin(4, 0).Background(pal.Line)
				addIt := ui.ButtonBase(c.Key("forge-switch-add")).Row().FillWidth().Padding(7, 10).Radius(8).
					Gap(8).AlignItems(ui.Center).Label(locales.ForgeAddHost()).OnClick(func() {
					a.forge.hostPopOpen = false
					a.openForgeHostDialog(nil)
				})
				if addIt.Hovered() {
					addIt.Background(menuHoverBg(t))
				}
				addIt.Children(func() {
					ui.Icon(c, Icon("plus")).Size(13, 13).TextColor(t.TextMuted)
					ui.Text(c, locales.ForgeAddHost()).FontSize(12.5).TextColor(t.Text)
				})
			})
		})

		// Quick-Jump repository breadcrumb picker when a repository tab is active
		if activeRepo != "" {
			pathSlash(c)
			repoAnchor := dbPathButton(c, "forge-repo-picker", "lucide/git-branch", activeRepo, 220, true)
			if repoAnchor.Clicked() {
				a.forge.repoPickerOpen = !a.forge.repoPickerOpen
				a.forge.repoPickerQuery = ""
				if a.forge.repoPickerOpen {
					a.ensureForgeReposLoaded(host)
				}
			}
			styledPopover(c, repoAnchor, &a.forge.repoPickerOpen, func() {
				a.forgeRepoQuickJumpPopover(c, host)
			})
		}

		ui.Box(c).Grow(1).Height(1)

		// Right side: connection status or repo actions + Refresh
		if activeRepo != "" {
			if lp, found := a.forgeMatchLocalProject(host.BaseURL, activeRepo); found {
				ui.Button(c.Key("forge-open-local-proj"), locales.ForgeOpenProject()).Height(controlHeight).Shrink(0).OnClick(func() {
					a.projectTab = 4
					a.projectTabDir = lp.Dir
					a.OpenProject(lp.Dir)
				})
			}
			repoURL := strings.TrimRight(host.BaseURL, "/") + "/" + activeRepo
			dbHeaderIconButton(c, "forge-repo-ext", "external-link", locales.ForgeOpenInBrowser(), func() {
				c.OpenURL(repoURL)
			})
		} else {
			statusText := "● " + forgeAuthBadgeLabel(host)
			if host.Username != "" {
				statusText += " · @" + host.Username
			}
			aiTag(c, statusText, pal.SuccessSoft, pal.SuccessText)
		}

		headerRefreshButton(c, "forge-refresh-hdr", locales.KubeClusterRefresh(),
			a.forge.inboxLoading || a.forge.reposLoading || a.forge.repo.prsLoading || a.forge.repo.pipesLoading, false, func() {
				if activeRepo != "" {
					a.refreshForgeRepo(host, activeRepo)
				} else {
					a.forge.inboxLoadedID = ""
					a.forge.groupsLoadedID = ""
					a.forge.reposLoadedKey = ""
					a.ensureForgeInboxLoaded(host)
					if a.forge.activeTab == forgeTabRepos {
						a.ensureForgeGroupsLoaded(host)
						a.ensureForgeReposLoaded(host)
					}
				}
			})

		if activeRepo != "" {
			ui.PrimaryButton(c.Key("forge-new-pr-hdr"), "+ "+forgeNewPRLabel(host.Kind)).Height(controlHeight).Shrink(0).OnClick(func() {
				a.openForgeCreatePRDialog(host, activeRepo, "", cmp.Or(a.forgeDefaultBranch(activeRepo), "main"))
			})
		}
	})
}

// forgeHostTabStrip renders Database Viewer's pill tab bar:
// [Inbox N] [Repositories] | [★ planeta] [vacations ×] ... [search]
func (a *App) forgeHostTabStrip(c *ui.Context, host store.ForgeHost) {
	t := c.Theme()
	pal := Colors(t)
	inboxCount := len(a.forge.inbox.Authored) + len(a.forge.inbox.ReviewRequested)
	pinned := a.forgePinnedRepos(host.ID)

	ui.Row(c).Shrink(0).Padding(20, 28, 12, 28).Gap(6).AlignItems(ui.Center).Wrap().Children(func() {
		a.forgeFixedTabChip(c, forgeTabInbox, "layout-dashboard", locales.ForgeTabInbox(), inboxCount)
		a.forgeFixedTabChip(c, forgeTabRepos, "folder-git-2", locales.ForgeTabGroupsRepos(), 0)

		if len(pinned) > 0 || len(a.forge.openRepos) > 0 {
			ui.Box(c).Width(1).Height(16).Shrink(0).Background(pal.Divider).Margin(0, 2)
		}

		pinnedSet := make(map[string]bool, len(pinned))
		visibleRepos := make([]string, 0, len(pinned)+len(a.forge.openRepos))
		for _, r := range pinned {
			pinnedSet[r] = true
			visibleRepos = append(visibleRepos, r)
		}
		for _, r := range a.forge.openRepos {
			if pinnedSet[r] {
				continue
			}
			visibleRepos = append(visibleRepos, r)
		}
		tabLabels := forgeRepoTabLabels(visibleRepos)

		for _, r := range pinned {
			lbl := tabLabels[r]
			a.forgePinnedRepoTabChip(c, host, r, lbl[0], lbl[1])
		}
		for _, r := range a.forge.openRepos {
			if pinnedSet[r] {
				continue
			}
			lbl := tabLabels[r]
			a.forgeDynamicRepoTabChip(c, host, r, lbl[0], lbl[1])
		}
	})
}

// forgeRepoTabLabels computes [prefix, shortName] for each visible repository
// tab. Unique short names get an empty prefix; colliding names include the
// minimal parent path segments needed to distinguish them (e.g. "info-2.0/").
func forgeRepoTabLabels(repos []string) map[string][2]string {
	out := make(map[string][2]string, len(repos))
	parts := make(map[string][]string, len(repos))
	for _, r := range repos {
		seg := strings.Split(strings.Trim(r, "/"), "/")
		parts[r] = seg
		out[r] = [2]string{"", forgeShortRepoName(r)}
	}
	for depth := 1; ; depth++ {
		counts := map[string]int{}
		for _, r := range repos {
			lbl := out[r][0] + out[r][1]
			counts[lbl]++
		}
		changed := false
		for _, r := range repos {
			lbl := out[r][0] + out[r][1]
			if counts[lbl] <= 1 {
				continue
			}
			seg := parts[r]
			if len(seg) <= depth {
				continue
			}
			start := max(len(seg)-1-depth, 0)
			prefix := strings.Join(seg[start:len(seg)-1], "/") + "/"
			out[r] = [2]string{prefix, seg[len(seg)-1]}
			changed = true
		}
		if !changed {
			break
		}
	}
	return out
}

func (a *App) forgeFixedTabChip(c *ui.Context, id, iconName, label string, count int) {
	t := c.Theme()
	pal := Colors(t)
	active := a.forge.activeTab == id

	btn := ui.ButtonBase(c.Key("forge-ftab:"+id)).Row().Gap(6).Height(28).Padding(0, 11).Radius(999).AlignItems(ui.Center).Shrink(0).
		Label(label).OnClick(func() {
		a.forge.activeTab = id
	})
	bg, fg, border := t.Surface, t.Text, pal.ControlBorder
	if active {
		bg, fg, border = t.Text, t.Background, t.Text
	} else if btn.Hovered() {
		bg = pal.Muted
	}
	btn.Background(bg).BorderWidth(1).BorderColor(border)
	btn.Children(func() {
		ui.Icon(c, Icon(iconName)).Size(14, 14).TextColor(fg).Shrink(0)
		ui.Text(c, label).FontSize(12.5).FontWeight(500).TextColor(fg).SingleLine()
		if count > 0 {
			cntColor := pal.TextFaint
			if active {
				cntColor = t.Background.Alpha(0.75)
			}
			ui.Text(c, strconv.Itoa(count)).Font(FontMono).FontSize(11).TextColor(cntColor).SingleLine()
		}
	})
}

func (a *App) forgeDynamicRepoTabChip(c *ui.Context, host store.ForgeHost, repo, prefix, short string) {
	t := c.Theme()
	pal := Colors(t)
	active := a.forge.activeTab == forgeTabPrefix+repo
	bg, fg, border := t.Surface, t.Text, pal.ControlBorder
	prefixCol := pal.TextFaint
	if active {
		bg, fg, border = t.Text, t.Background, t.Text
		prefixCol = t.Background.Alpha(0.7)
	}

	row := ui.Row(c.Key("forge-dtab:" + repo)).Height(28).Radius(999).AlignItems(ui.Center).Shrink(0).
		Background(bg).BorderWidth(1).BorderColor(border)
	row.Children(func() {
		sel := ui.ButtonBase(c.Key("sel")).Row().Gap(6).Height(26).Padding(0, 4, 0, 11).Radius(999).AlignItems(ui.Center).
			Label(repo).Tooltip(repo).OnClick(func() {
			a.activateForgeRepoTab(host.ID, repo, "", 0)
		})
		if btn, ok := sel.PressedButton(); ok && btn == 2 {
			a.closeForgeRepoTab(repo)
		}
		if !active && sel.Hovered() {
			row.Background(pal.Muted)
		}
		sel.Children(func() {
			ui.Icon(c, Icon("git-branch")).Size(12, 12).TextColor(fg).Shrink(0)
			ui.Row(c).AlignItems(ui.Center).Children(func() {
				if prefix != "" {
					ui.Text(c, prefix).Font(FontMono).FontSize(11.5).TextColor(prefixCol).SingleLine()
				}
				ui.Text(c, short).Font(FontMono).FontSize(12).FontWeight(500).TextColor(fg).SingleLine()
			})
		})
		closeBtn := ui.ButtonBase(c.Key("close")).Size(20, 20).Center().Radius(999).Margin(0, 4, 0, 0).
			Label(locales.OpClose()).OnClick(func() { a.closeForgeRepoTab(repo) })
		closeColor := pal.TextFaint
		if active {
			closeColor = t.Background.Alpha(0.75)
		}
		if closeBtn.Hovered() {
			closeColor = fg
			if active {
				closeBtn.Background(t.Background.Alpha(0.16))
			} else {
				closeBtn.Background(pal.Divider)
			}
		}
		closeBtn.Children(func() {
			ui.Icon(c, Icon("x")).Size(12, 12).TextColor(closeColor)
		})
	})
}

func (a *App) forgePinnedRepoTabChip(c *ui.Context, host store.ForgeHost, repo, prefix, short string) {
	t := c.Theme()
	pal := Colors(t)
	active := a.forge.activeTab == forgeTabPrefix+repo

	btn := ui.ButtonBase(c.Key("forge-ptab:"+repo)).Row().Gap(6).Height(28).Padding(0, 11).Radius(999).AlignItems(ui.Center).Shrink(0).
		Label(repo).Tooltip(repo).OnClick(func() {
		a.activateForgeRepoTab(host.ID, repo, "", 0)
	})
	bg, fg, border := t.Surface, t.Text, pal.ControlBorder
	starCol := t.Accent
	prefixCol := pal.TextFaint
	if active {
		bg, fg, border = t.Text, t.Background, t.Text
		starCol = t.Background
		prefixCol = t.Background.Alpha(0.7)
	} else if btn.Hovered() {
		bg = pal.Muted
	}
	btn.Background(bg).BorderWidth(1).BorderColor(border)
	btn.Children(func() {
		ui.Icon(c, Icon("star-filled")).Size(12, 12).TextColor(starCol).Shrink(0)
		ui.Row(c).AlignItems(ui.Center).Children(func() {
			if prefix != "" {
				ui.Text(c, prefix).Font(FontMono).FontSize(11.5).TextColor(prefixCol).SingleLine()
			}
			ui.Text(c, short).Font(FontMono).FontSize(12).FontWeight(500).TextColor(fg).SingleLine()
		})
	})
}

func (a *App) forgeRepoPinButton(c *ui.Context, host store.ForgeHost, repo string) {
	t := c.Theme()
	pal := Colors(t)
	pinned := a.isForgeRepoPinned(host.ID, repo)
	label := locales.DbPinTable(forgeShortRepoName(repo))
	icon, color := "star", pal.TextFaint
	if pinned {
		label = locales.DbUnpinTable(forgeShortRepoName(repo))
		icon, color = "star-filled", t.Accent
	}
	b := ui.ButtonBase(c.Key("forge-pin:"+repo)).Size(22, 22).Radius(5).Center().
		Label(label).Tooltip(label).Shrink(0).
		OnClick(func() { a.toggleForgeRepoPin(host.ID, repo) })
	if b.Hovered() {
		b.Background(pal.Muted)
		if !pinned {
			color = t.TextMuted
		}
	}
	b.Children(func() { ui.Icon(c, Icon(icon)).Size(14, 14).TextColor(color) })
}

func (a *App) forgeRepoQuickJumpPopover(c *ui.Context, host store.ForgeHost) {
	t := c.Theme()
	pal := Colors(t)
	activeRepo := a.activeForgeRepoName()
	pinnedList := a.forgePinnedRepos(host.ID)

	// Collect unique candidate repos from pinned, open tabs, inbox, and loaded repo list.
	seen := map[string]bool{}
	var candidates []string
	add := func(r string) {
		r = strings.TrimSpace(r)
		if r == "" || seen[r] {
			return
		}
		seen[r] = true
		candidates = append(candidates, r)
	}
	for _, r := range pinnedList {
		add(r)
	}
	for _, r := range a.forge.openRepos {
		add(r)
	}
	for _, pr := range a.forge.inbox.ReviewRequested {
		add(pr.RepoFullName)
	}
	for _, pr := range a.forge.inbox.Authored {
		add(pr.RepoFullName)
	}
	for _, rp := range a.forge.repos {
		add(rp.FullName)
	}

	q := strings.ToLower(strings.TrimSpace(a.forge.repoPickerQuery))
	var pinnedFiltered, otherFiltered []string
	for _, r := range candidates {
		if q != "" && !strings.Contains(strings.ToLower(r), q) {
			continue
		}
		if slices.Contains(pinnedList, r) {
			pinnedFiltered = append(pinnedFiltered, r)
		} else {
			otherFiltered = append(otherFiltered, r)
		}
	}

	renderItem := func(repo string) {
		_, isLocal := a.forgeMatchLocalProject(host.BaseURL, repo)
		isActive := repo == activeRepo
		row := ui.Row(c.Key("forge-qj-row:"+repo)).FillWidth().Radius(7).Padding(2, 4, 2, 2).Gap(4).AlignItems(ui.Center)
		if row.Hovered() {
			row.Background(menuHoverBg(t))
		}
		row.Children(func() {
			item := ui.ButtonBase(c.Key("forge-qj-item:"+repo)).Row().Grow(1).MinWidth(0).Padding(4, 6).Radius(6).
				Gap(8).Justify(ui.Start).AlignItems(ui.Center).Label(repo).OnClick(func() {
				a.forge.repoPickerOpen = false
				a.activateForgeRepoTab(host.ID, repo, "prs", 0)
			})
			item.Children(func() {
				ui.Icon(c, Icon("git-branch")).Size(13, 13).TextColor(t.TextMuted).Shrink(0)
				clipped(c, repo).Grow(1).MinWidth(0).Font(FontMono).FontSize(11.5).TextColor(t.Text)
				if isLocal {
					ui.Box(c).Size(6, 6).Radius(3).Background(t.Success).Shrink(0)
				}
				if isActive {
					ui.Icon(c, Icon("check")).Size(13, 13).TextColor(Accent).Shrink(0)
				}
			})
			a.forgeRepoPinButton(c, host, repo)
		})
	}

	ui.Column(c).Width(320).Gap(6).Children(func() {
		ui.TextInput(c.Key("forge-qj-input"), &a.forge.repoPickerQuery).
			Placeholder(locales.ForgeSearchReposPlaceholder()).FillWidth().Height(28)

		ui.Scroll(c.Key("forge-qj-scroll")).MaxHeight(280).Children(func() {
			ui.Column(c).Gap(2).Children(func() {
				if len(pinnedFiltered) == 0 && len(otherFiltered) == 0 {
					ui.Row(c).Padding(10, 8).Center().Children(func() {
						ui.Text(c, locales.ForgeInboxEmpty()).FontSize(12).TextColor(t.TextMuted)
					})
					return
				}
				for _, r := range pinnedFiltered {
					renderItem(r)
				}
				if len(pinnedFiltered) > 0 && len(otherFiltered) > 0 {
					ui.Box(c).FillWidth().Height(1).Margin(4, 6).Background(pal.Line)
				}
				for _, r := range otherFiltered {
					renderItem(r)
				}
			})
		})
	})
}

func (a *App) ensureForgeInboxLoaded(host store.ForgeHost) {
	if a.ForgeLoadInbox == nil || a.forge.inboxLoading || a.forge.inboxLoadedID == host.ID {
		return
	}
	a.forge.inboxLoading = true
	a.forge.inboxErr = ""
	hostID := host.ID
	a.ForgeLoadInbox(host, func(inbox forge.Inbox, err error) {
		if a.forge.hostID != hostID {
			return
		}
		a.forge.inboxLoading = false
		a.forge.inboxLoadedID = hostID
		if err != nil {
			a.forge.inboxErr = err.Error()
			return
		}
		a.forge.inbox = inbox
	})
}

func (a *App) ensureForgeGroupsLoaded(host store.ForgeHost) {
	if a.ForgeLoadGroups == nil || a.forge.groupsLoading || a.forge.groupsLoadedID == host.ID {
		return
	}
	a.forge.groupsLoading = true
	a.forge.groupsErr = ""
	hostID := host.ID
	a.ForgeLoadGroups(host, func(groups []forge.Group, err error) {
		if a.forge.hostID != hostID {
			return
		}
		a.forge.groupsLoading = false
		a.forge.groupsLoadedID = hostID
		if err != nil {
			a.forge.groupsErr = err.Error()
			return
		}
		a.forge.groups = groups
	})
}

func (a *App) ensureForgeReposLoaded(host store.ForgeHost) {
	key := host.ID + "|" + a.forge.selectedGroup + "|" + strings.TrimSpace(a.forge.repoQuery)
	if a.ForgeLoadRepos == nil || a.forge.reposLoading || a.forge.reposLoadedKey == key {
		return
	}
	a.forge.reposLoading = true
	a.forge.reposErr = ""
	hostID := host.ID
	a.ForgeLoadRepos(host, a.forge.selectedGroup, strings.TrimSpace(a.forge.repoQuery), func(repos []forge.Repo, err error) {
		if a.forge.hostID != hostID {
			return
		}
		a.forge.reposLoading = false
		a.forge.reposLoadedKey = key
		if err != nil {
			a.forge.reposErr = err.Error()
			return
		}
		a.forge.repos = repos
	})
}

func (a *App) forgeInboxBody(c *ui.Context, host store.ForgeHost, t *ui.Theme, pal Palette) {
	a.canvasScroll(c, "forge-inbox-scroll", func() {
		ui.Column(c).Gap(14).Padding(0, 28, 24, 28).Children(func() {
			if a.forge.inboxErr != "" {
				warningRow(c, a.forge.inboxErr)
			}
			if a.forge.inboxLoading && len(a.forge.inbox.Authored) == 0 && len(a.forge.inbox.ReviewRequested) == 0 {
				ui.Row(c).Padding(24, 0).Center().Children(func() {
					ui.Text(c, locales.ForgeLoading()).FontSize(13).TextColor(t.TextMuted)
				})
				return
			}
			q := strings.ToLower(strings.TrimSpace(a.forge.inboxQuery))
			filterPRs := func(in []forge.PullRequest) []forge.PullRequest {
				if q == "" {
					return in
				}
				var out []forge.PullRequest
				for _, pr := range in {
					if strings.Contains(strings.ToLower(pr.Title), q) ||
						strings.Contains(strings.ToLower(pr.RepoFullName), q) ||
						strings.Contains(strings.ToLower(pr.SourceBranch), q) ||
						strings.Contains(strings.ToLower(pr.Author), q) {
						out = append(out, pr)
					}
				}
				return out
			}

			reviewList := filterPRs(a.forge.inbox.ReviewRequested)
			myList := filterPRs(a.forge.inbox.Authored)

			ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
				ui.SearchField(c.Key("forge-inbox-search"), &a.forge.inboxQuery).Bind(&a.filterField).
					Placeholder(locales.ForgeSearchInboxPlaceholder()).Height(controlHeight).Width(280)
			})

			a.forgeInboxGroupIsland(c, "forge-inbox-review", locales.ForgeReviewRequested(), host, reviewList, false)
			myTitle := locales.ForgeMyPRs()
			if host.Kind == store.ForgeKindGitLab {
				myTitle = locales.ForgeMyMRs()
			}
			a.forgeInboxGroupIsland(c, "forge-inbox-mine", myTitle, host, myList, true)
		})
	})
}

func (a *App) forgeInboxGroupIsland(c *ui.Context, key, title string, host store.ForgeHost, items []forge.PullRequest, isMine bool) {
	t := c.Theme()
	pal := Colors(t)
	prefix := forgePRPrefix(host.Kind)
	isNarrow := narrow(c)

	ui.Column(c.Key(key + "-section")).Gap(8).Children(func() {
		ui.Row(c).Padding(0, 2).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, title).FontSize(13.5).FontWeight(600).TextColor(t.Text).SingleLine()
			bg, fg := pal.Muted, t.TextMuted
			if !isMine && len(items) > 0 {
				bg, fg = pal.AccentSoft, pal.AccentInk
			}
			aiTag(c, strconv.Itoa(len(items)), bg, fg)
		})

		groupIsland(c, key, func() {
			if len(items) == 0 {
				ui.Row(c).Padding(16, 16).Children(func() {
					ui.Text(c, locales.ForgeInboxEmpty()).FontSize(12.5).TextColor(t.TextMuted)
				})
				return
			}

			ui.Row(c).FillWidth().Padding(9, 16).Gap(10).AlignItems(ui.Center).
				BorderWidth(0, 0, 1, 0).BorderColor(pal.Line).Children(func() {
				ui.Text(c, forgePRTabLabel(host.Kind)).FontSize(11.5).FontWeight(600).TextColor(pal.TextFaint).Grow(1).MinWidth(0).SingleLine()
				if !isNarrow {
					ui.Text(c, locales.ForgeColStatus()).FontSize(11.5).FontWeight(600).TextColor(pal.TextFaint).Width(86).Shrink(0).SingleLine()
					ui.Text(c, locales.ForgeColRepo()).FontSize(11.5).FontWeight(600).TextColor(pal.TextFaint).Width(190).Shrink(0).SingleLine()
				}
				ui.Text(c, locales.ForgeTabPipelines()).FontSize(11.5).FontWeight(600).TextColor(pal.TextFaint).Width(104).Shrink(0).SingleLine()
				if !isNarrow {
					ui.Box(c).Width(42).Shrink(0)
				}
				ui.Box(c).Width(48).Shrink(0)
			})

			for i, item := range items {
				pr := item
				row := ui.Row(c.Key(key+":row:"+strconv.Itoa(pr.Number)+":"+pr.RepoFullName)).
					FillWidth().Padding(10, 16).Gap(10).AlignItems(ui.Center)
				if i > 0 {
					row.BorderWidth(1, 0, 0, 0).BorderColor(pal.Line)
				}
				if row.Hovered() {
					row.Background(pal.RowHover)
				}
				row.Children(func() {
					numBg, numFg := pal.Subtle, t.TextMuted
					if isMine {
						numBg, numFg = pal.AccentSoft, pal.AccentInk
					}
					openBtn := ui.ButtonBase(c.Key(key + ":open:" + strconv.Itoa(pr.Number) + ":" + pr.RepoFullName)).
						Row().Grow(1).MinWidth(0).Gap(10).AlignItems(ui.Center).
						Label(pr.Title).OnClick(func() {
						a.activateForgeRepoTab(host.ID, pr.RepoFullName, "prs", pr.Number)
					})
					openBtn.Children(func() {
						ui.Box(c).MinWidth(54).Padding(2, 7).Radius(6).Shrink(0).Center().Background(numBg).Children(func() {
							ui.Text(c, prefix+strconv.Itoa(pr.Number)).Font(FontMono).FontSize(11).FontWeight(700).TextColor(numFg).SingleLine()
						})
						ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
							clipped(c, pr.Title).FontSize(13).FontWeight(600).TextColor(t.Text)
							sub := ""
							if isNarrow && pr.RepoFullName != "" {
								sub = pr.RepoFullName
							}
							if pr.Author != "" {
								if sub != "" {
									sub += " · "
								}
								sub += "@" + pr.Author
							}
							if pr.SourceBranch != "" {
								if sub != "" {
									sub += " · "
								}
								sub += pr.SourceBranch
								if pr.TargetBranch != "" {
									sub += " → " + pr.TargetBranch
								}
							}
							if sub != "" {
								clipped(c, sub).Font(FontMono).FontSize(11).TextColor(t.TextMuted)
							}
						})
					})

					if !isNarrow {
						ui.Row(c).Width(86).Shrink(0).AlignItems(ui.Center).Children(func() {
							if pr.Draft {
								aiTag(c, locales.ForgeBadgeDraft(), pal.Muted, t.TextMuted)
							} else {
								ui.Text(c, "—").Font(FontMono).FontSize(11).TextColor(pal.TextFaint).SingleLine()
							}
						})
						repoBtn := ui.ButtonBase(c.Key(key + ":repo:" + strconv.Itoa(pr.Number) + ":" + pr.RepoFullName)).
							Row().Width(190).Shrink(0).Justify(ui.Start).AlignItems(ui.Center).Label(pr.RepoFullName).OnClick(func() {
							a.activateForgeRepoTab(host.ID, pr.RepoFullName, "prs", pr.Number)
						})
						repoBtn.Children(func() {
							clipped(c, pr.RepoFullName).Font(FontMono).FontSize(11.5).TextColor(t.TextMuted)
						})
					}

					ui.Row(c).Width(104).Shrink(0).AlignItems(ui.Center).Children(func() {
						if lbl, bg, fg := forgeStatusVisual(t, pr.PipelineStatus); lbl != "" {
							ciBtn := ui.ButtonBase(c.Key(key+":ci:"+strconv.Itoa(pr.Number)+":"+pr.RepoFullName)).
								Padding(1, 6).Radius(5).Shrink(0).Background(bg).Label(lbl).
								OnClick(func() {
									a.forge.repo.detailSubtab = 3
									a.activateForgeRepoTab(host.ID, pr.RepoFullName, "prs", pr.Number)
								})
							ciBtn.Children(func() {
								ui.Text(c, lbl).FontSize(10.5).FontWeight(500).TextColor(fg).SingleLine()
							})
						} else {
							ui.Text(c, "—").Font(FontMono).FontSize(11).TextColor(pal.TextFaint).SingleLine()
						}
					})

					if !isNarrow {
						ui.Row(c).Width(42).Shrink(0).Justify(ui.End).AlignItems(ui.Center).Children(func() {
							if age := forgeRelativeAge(c.Now(), pr.UpdatedAt); age != "" {
								ui.Text(c, age).Font(FontMono).FontSize(11).TextColor(pal.TextFaint).SingleLine()
							}
						})
					}

					ui.Row(c).Width(48).Shrink(0).Gap(4).Justify(ui.End).AlignItems(ui.Center).Children(func() {
						if pr.WebURL != "" {
							iconButton(c.Key(key+":web:"+strconv.Itoa(pr.Number)+":"+pr.RepoFullName), "external-link", locales.ForgeOpenInBrowser()).
								OnClick(func() { c.OpenURL(pr.WebURL) })
						}
						ui.Icon(c, Icon("chevron-right")).Size(14, 14).TextColor(pal.TextFaint).Shrink(0)
					})
				})
			}
		})
	})
}

func (a *App) forgeGroupsReposBody(c *ui.Context, host store.ForgeHost, t *ui.Theme, pal Palette) {
	isNarrow := narrow(c)

	var filtered []forge.Repo
	localCount := 0
	for _, r := range a.forge.repos {
		_, isLocal := a.forgeMatchLocalProject(host.BaseURL, r.FullName)
		if isLocal {
			localCount++
		}
		if a.forge.repoLocalOnly && !isLocal {
			continue
		}
		filtered = append(filtered, r)
	}

	renderRepoList := func() {
		ui.Column(c).Grow(1).MinWidth(0).MinHeight(0).Gap(10).Children(func() {
			title := locales.ForgeAllRepos()
			if a.forge.selectedGroup != "" {
				title = a.forge.selectedGroup
			}
			ui.Row(c).FillWidth().Padding(0, 2).Gap(10).AlignItems(ui.Center).Shrink(0).Children(func() {
				clipped(c, title).FontSize(13.5).FontWeight(600).TextColor(t.Text)
				ui.Text(c, locales.ForgeRepoCount(len(filtered))).Font(FontMono).FontSize(11).TextColor(pal.TextFaint).SingleLine()
				ui.Box(c).Grow(1).MinWidth(0)
				if localCount > 0 {
					locIdx := 0
					if a.forge.repoLocalOnly {
						locIdx = 1
					}
					segments(c, "forge-repo-loc-filter", &locIdx, []segment{
						{locales.ForgeFilterAll(), strconv.Itoa(len(a.forge.repos))},
						{locales.ForgeFilterLocalOnly(), strconv.Itoa(localCount)},
					})
					a.forge.repoLocalOnly = locIdx == 1
				} else {
					a.forge.repoLocalOnly = false
				}
				prevQ := a.forge.repoQuery
				ui.SearchField(c.Key("forge-repos-search"), &a.forge.repoQuery).Bind(&a.filterField).
					Placeholder(locales.ForgeSearchReposPlaceholder()).Height(controlHeight).Width(220).Shrink(0)
				if a.forge.repoQuery != prevQ {
					a.forge.reposLoadedKey = ""
				}
			})
			scrollIsland(c, "forge-repos-scroll", func() {
				ui.Row(c).FillWidth().Padding(9, 16).Gap(10).AlignItems(ui.Center).
					BorderWidth(0, 0, 1, 0).BorderColor(pal.Line).Children(func() {
					ui.Box(c).Width(22).Shrink(0)
					ui.Text(c, locales.ForgeColRepo()).FontSize(11.5).FontWeight(600).TextColor(pal.TextFaint).Grow(1).MinWidth(0).SingleLine()
					ui.Text(c, locales.ForgeColStatus()).FontSize(11.5).FontWeight(600).TextColor(pal.TextFaint).Width(110).Shrink(0).SingleLine()
					ui.Text(c, locales.ForgeColActions()).FontSize(11.5).FontWeight(600).TextColor(pal.TextFaint).Width(84).Shrink(0).TextAlign(ui.End).SingleLine()
				})
			}, func() {
				if a.forge.reposErr != "" {
					ui.Column(c).Padding(12, 16).Children(func() { warningRow(c, a.forge.reposErr) })
					return
				}
				if a.forge.reposLoading && len(filtered) == 0 {
					ui.Row(c).Padding(24, 16).Center().Children(func() {
						ui.Text(c, locales.ForgeLoading()).FontSize(13).TextColor(t.TextMuted)
					})
					return
				}
				if len(filtered) == 0 {
					ui.Row(c).Padding(24, 16).Center().Children(func() {
						ui.Text(c, locales.ForgeInboxEmpty()).FontSize(12.5).TextColor(t.TextMuted)
					})
					return
				}
				// Float pinned repositories to the top while preserving relative order.
				slices.SortStableFunc(filtered, func(x, y forge.Repo) int {
					px := a.isForgeRepoPinned(host.ID, x.FullName)
					py := a.isForgeRepoPinned(host.ID, y.FullName)
					switch {
					case px && !py:
						return -1
					case !px && py:
						return 1
					default:
						return 0
					}
				})
				for i, item := range filtered {
					rp := item
					lp, isLocal := a.forgeMatchLocalProject(host.BaseURL, rp.FullName)
					row := ui.Row(c.Key("forge-repo-row:"+rp.FullName)).FillWidth().Padding(10, 16).Gap(10).AlignItems(ui.Center)
					if i > 0 {
						row.BorderWidth(1, 0, 0, 0).BorderColor(pal.Line)
					}
					if row.Hovered() {
						row.Background(pal.RowHover)
					}
					row.Children(func() {
						a.forgeRepoPinButton(c, host, rp.FullName)
						openBtn := ui.ButtonBase(c.Key("forge-repo-open:" + rp.FullName)).Row().Grow(1).MinWidth(0).
							AlignItems(ui.Center).Label(rp.FullName).OnClick(func() {
							a.activateForgeRepoTab(host.ID, rp.FullName, "prs", 0)
						})
						openBtn.Children(func() {
							ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
								ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
									clipped(c, rp.Name).FontSize(13).FontWeight(600).TextColor(t.Text)
									if rp.Language != "" {
										aiTag(c, rp.Language, pal.Muted, t.TextMuted)
									}
								})
								sub := rp.FullName
								if rp.DefaultBranch != "" {
									sub += " · " + rp.DefaultBranch
								}
								clipped(c, sub).Font(FontMono).FontSize(11).TextColor(t.TextMuted)
							})
						})

						ui.Column(c).Width(110).Shrink(0).Gap(2).AlignItems(ui.Start).Children(func() {
							if isLocal {
								aiTag(c, "● "+locales.ForgeBadgeLocal(), pal.SuccessSoft, pal.SuccessText)
							} else {
								aiTag(c, locales.ForgeBadgeRemote(), pal.Muted, t.TextMuted)
							}
						})

						ui.Row(c).Width(84).Shrink(0).Gap(2).Justify(ui.End).AlignItems(ui.Center).Children(func() {
							if isLocal {
								iconButton(c.Key("forge-repo-proj:"+rp.FullName), "folder-open", locales.ForgeOpenProject()).OnClick(func() {
									a.projectTab = 4
									a.projectTabDir = lp.Dir
									a.OpenProject(lp.Dir)
								})
							} else {
								cloneURL := rp.CloneURL
								if cloneURL == "" {
									cloneURL = rp.SSHURL
								}
								iconButton(c.Key("forge-repo-clone:"+rp.FullName), "download", locales.ForgeCloneRepo()).OnClick(func() {
									a.openCloneDialogWithURL(cloneURL)
								})
							}
							if rp.WebURL != "" {
								iconButton(c.Key("forge-repo-web:"+rp.FullName), "external-link", locales.ForgeOpenInBrowser()).OnClick(func() {
									c.OpenURL(rp.WebURL)
								})
							}
							ui.Icon(c, Icon("chevron-right")).Size(14, 14).TextColor(pal.TextFaint).Shrink(0)
						})
					})
				}
			}, nil)
		})
	}

	if isNarrow {
		ui.Column(c).Grow(1).MinHeight(0).Padding(0, 20, 20, 20).Gap(10).Children(func() {
			opts := []string{locales.ForgeAllRepos()}
			for _, g := range a.forge.groups {
				opts = append(opts, g.FullPath)
			}
			sel := locales.ForgeAllRepos()
			if a.forge.selectedGroup != "" {
				sel = a.forge.selectedGroup
			}
			prev := sel
			styledSelect(c.Key("forge-narrow-group-sel"), &sel, opts).Height(controlHeight).Width(240)
			if sel != prev {
				if sel == locales.ForgeAllRepos() {
					a.forge.selectedGroup = ""
				} else {
					a.forge.selectedGroup = sel
				}
				a.forge.reposLoadedKey = ""
				a.ensureForgeReposLoaded(host)
			}
			renderRepoList()
		})
		return
	}

	ui.Row(c).Grow(1).MinHeight(0).Padding(0, 28, 24, 28).Gap(12).AlignItems(ui.Stretch).Children(func() {
		// Left rail: groups / namespaces tree.
		ui.Column(c.Key("forge-groups-rail-col")).Width(248).Shrink(0).FillHeight().Gap(10).Children(func() {
			groupSectionHeader(c, nil, locales.ForgeGroupsTitle(), nil)
			left := ui.Column(c.Key("forge-groups-rail")).Grow(1).MinHeight(0).FillWidth()
			scrollIslandSized(c, left, "forge-groups-scroll", nil, func() {
				ui.Column(c).Padding(6, 6).Gap(2).Children(func() {
					renderGroupItem := func(key, label string, depth int, active bool, onClick func()) {
						b := ui.ButtonBase(c.Key("forge-grp:"+key)).Row().FillWidth().
							Padding(6, 10, 6, float32(10+depth*14)).Radius(8).Gap(6).
							Justify(ui.Start).AlignItems(ui.Center).Label(label).OnClick(onClick)
						if active {
							b.Background(pal.AccentSoft)
						} else if b.Hovered() {
							b.Background(pal.RowHover)
						}
						b.Children(func() {
							fg := t.Text
							if active {
								fg = pal.AccentInk
							}
							clipped(c, label).FontSize(12.5).FontWeight(500).TextColor(fg)
						})
					}

					renderGroupItem("all", locales.ForgeAllRepos(), 0, a.forge.selectedGroup == "", func() {
						if a.forge.selectedGroup != "" {
							a.forge.selectedGroup = ""
							a.forge.reposLoadedKey = ""
							a.ensureForgeReposLoaded(host)
						}
					})

					sorted := slices.Clone(a.forge.groups)
					slices.SortStableFunc(sorted, func(x, y forge.Group) int {
						return strings.Compare(strings.ToLower(x.FullPath), strings.ToLower(y.FullPath))
					})
					for _, gr := range sorted {
						g := gr
						depth := strings.Count(g.FullPath, "/")
						lbl := g.Name
						if lbl == "" {
							lbl = g.Path
						}
						renderGroupItem(g.FullPath, lbl, depth, a.forge.selectedGroup == g.FullPath, func() {
							if a.forge.selectedGroup != g.FullPath {
								a.forge.selectedGroup = g.FullPath
								a.forge.reposLoadedKey = ""
								a.ensureForgeReposLoaded(host)
							}
						})
					}
				})
			}, nil)
		})

		// Right pane: repositories table.
		ui.Column(c).Grow(1).MinWidth(0).FillHeight().Children(func() {
			renderRepoList()
		})
	})
}
