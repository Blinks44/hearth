package ui

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/forge"
	"github.com/Blinks44/hearth/internal/store"
	"github.com/Blinks44/hearth/locales"
)

// forgeHostView renders the unified Database-Viewer-style GitHub / GitLab host
// workspace: fixed Inbox & Repositories tabs plus closable repository tabs and
// a shared header breadcrumb with host and repository quick-jump pickers.
func (a *App) forgeHostView(hostID, repo, tabQuery, prQuery string) {
	resolveHost := func() (store.ForgeHost, bool) {
		host, ok := store.FindForgeHost(a.ForgeHosts, hostID)
		if !ok && len(a.ForgeHosts) > 0 {
			host = a.ForgeHosts[0]
			ok = true
		}
		return host, ok
	}

	ui.DynamicOn(func() string {
		a.readForge()
		if h, ok := resolveHost(); ok {
			return h.ID
		}
		return ""
	}, func(resolvedID string) {
		if resolvedID == "" {
			ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
				a.headerWith(locales.ForgeSectionTitle(), "", headerExtras{
					rootIcon:    "brand/git",
					rootLabel:   "Git",
					rootTooltip: locales.ForgeBackToGit(),
					rootClick:   func() { a.router.Push(gitPage) },
				})
				ui.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(10)).Children(func() {
					ui.Text(locales.ForgeNoHostsTitle()).Style(s.FontSize(14), s.FontWeight(600), s.TextColor(s.Palette.Text))
					ui.PrimaryButton(locales.ForgeConnectHost()).Key("forge-empty-connect").Style(s.Height(controlHeight)).OnClick(func() {
						a.openForgeHostDialog(nil)
					})
				})
			})
			return
		}

		host, _ := resolveHost()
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

		// Always keep Inbox count fresh on demand when entering the host workspace.
		a.ensureForgeInboxLoaded(host)

		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			a.forgeHostHeader(host)
			a.forgeHostTabStrip(host)

			ui.DynamicOn(func() string {
				a.readForge()
				if a.forge.activeTab == "" {
					return forgeTabInbox
				}
				return a.forge.activeTab
			}, func(tab string) {
				activeRepo, isRepo := strings.CutPrefix(tab, forgeTabPrefix)
				if !isRepo {
					activeRepo = ""
				}
				if activeRepo == "" {
					a.stopForgeLiveStreams()
				}

				switch {
				case activeRepo != "":
					ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Padding(0, 28, 16, 28), s.Gap(12)).Children(func() {
						a.forgeRepoView(host, activeRepo, nil)
					})
					ui.Show(func() bool {
						a.readForge()
						return a.forge.repo.logOpen && a.forge.repo.selectedJob > 0
					}, func() {
						a.forgeJobLogDrawerView(host, activeRepo)
					})
				case tab == forgeTabRepos:
					a.ensureForgeGroupsLoaded(host)
					a.ensureForgeReposLoaded(host)
					a.forgeGroupsReposBody(host)
				default:
					a.forgeInboxBody(host)
				}
			})
		})
	})
}

// forgeHostHeader matches Database Viewer's breadcrumb header:
// ← → | Git / [brand 2gis ▾] / [git-branch repo ▾] ... status / actions.
func (a *App) forgeHostHeader(host store.ForgeHost) {
	c := ui.Current()
	titleBar := c.TitleBar()
	hostPopSig := boundSignal(
		func() bool { a.readForge(); return a.forge.hostPopOpen },
		func(v bool) { a.forge.hostPopOpen = v; a.NotifyForge() },
	)
	repoPickerSig := boundSignal(
		func() bool { a.readForge(); return a.forge.repoPickerOpen },
		func(v bool) { a.forge.repoPickerOpen = v; a.NotifyForge() },
	)

	ui.Row().Style(
		s.Height(56), s.NoShrink(true), s.Align(s.Center), s.Gap(6),
		s.Dynamic(func() s.Attr {
			right := float32(28)
			if bar := titleBar.Get(); bar.Right > 0 {
				right = bar.Right + 12
			}
			return s.Padding(0, right, 0, 20)
		}),
	).DragWindow().Children(func() {
		a.historyNav()
		breadcrumbRoot("forge-root", "brand/git", "Git", locales.ForgeBackToGit(), func() {
			a.router.Push(gitPage)
		})
		pathSlash()

		// Host switcher breadcrumb (identical to dbPathButton)
		ui.DynamicOn(func() bool {
			a.readForge()
			return a.activeForgeRepoName() == ""
		}, func(isHostActive bool) {
			hostAnchor := dbPathButton("forge-host-switcher", forgeProviderBrandIcon(host.Kind), host.DisplayName(), 180, isHostActive)
			hostAnchor.OnClick(func() {
				a.forge.hostPopOpen = !a.forge.hostPopOpen
				a.NotifyForge()
			})
			styledPopover(hostAnchor, hostPopSig, func() {
				ui.Column().Style(s.MinWidth(240), s.MaxWidth(340), s.Gap(2)).Children(func() {
					ui.Dynamic(func() {
						a.readForge()
						for _, cand := range a.ForgeHosts {
							h := cand
							active := h.ID == host.ID
							item := ui.ButtonBase().Key("forge-switch-opt:"+h.ID).
								Label(h.DisplayName()).
								Style(
									s.Direction(s.Horizontal), s.Width(s.Fill), s.Padding(7, 10),
									s.Radius(8), s.Gap(8), s.Align(s.Center),
									s.Hover(s.Background(colorMenuHoverBg)),
								).
								OnClick(func() {
									a.forge.hostPopOpen = false
									a.NotifyForge()
									a.openForgeHost(h.ID)
								})
							item.Children(func() {
								iconOrLogo(forgeProviderBrandIcon(h.Kind), 15, s.Palette.TextMuted)
								ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
									clipped(h.DisplayName()).Style(s.FontSize(12.5), s.FontWeight(500), s.TextColor(s.Palette.Text))
									if h.Username != "" {
										clipped("@"+h.Username).Style(s.Font(FontMono), s.FontSize(11), s.TextColor(s.Palette.TextMuted))
									}
								})
								if active {
									ui.Icon(Icon("check")).Style(s.Width(13), s.Height(13), s.TextColor(Accent), s.NoShrink(true))
								}
							})
						}
					})
					ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Margin(4, 0), s.Background(pal.Line))
					addIt := ui.ButtonBase().Key("forge-switch-add").
						Label(locales.ForgeAddHost()).
						Style(
							s.Direction(s.Horizontal), s.Width(s.Fill), s.Padding(7, 10),
							s.Radius(8), s.Gap(8), s.Align(s.Center),
							s.Hover(s.Background(colorMenuHoverBg)),
						).
						OnClick(func() {
							a.forge.hostPopOpen = false
							a.NotifyForge()
							a.openForgeHostDialog(nil)
						})
					addIt.Children(func() {
						ui.Icon(Icon("plus")).Style(s.Width(13), s.Height(13), s.TextColor(s.Palette.TextMuted))
						ui.Text(locales.ForgeAddHost()).Style(s.FontSize(12.5), s.TextColor(s.Palette.Text))
					})
				})
			})
		})

		// Quick-Jump repository breadcrumb picker when a repository tab is active
		ui.DynamicOn(func() string {
			a.readForge()
			return a.activeForgeRepoName()
		}, func(activeRepo string) {
			if activeRepo == "" {
				return
			}
			pathSlash()
			repoAnchor := dbPathButton("forge-repo-picker", "lucide/git-branch", activeRepo, 220, true)
			repoAnchor.OnClick(func() {
				a.forge.repoPickerOpen = !a.forge.repoPickerOpen
				a.forge.repoPickerQuery = ""
				if a.forge.repoPickerOpen {
					a.ensureForgeReposLoaded(host)
				}
				a.NotifyForge()
			})
			styledPopover(repoAnchor, repoPickerSig, func() {
				a.forgeRepoQuickJumpPopover(host)
			})
		})

		ui.Box().Style(s.Grow(1), s.Height(1))

		// Right side: connection status or repo actions + Refresh
		ui.DynamicOn(func() string {
			a.readForge()
			return a.activeForgeRepoName()
		}, func(activeRepo string) {
			if activeRepo != "" {
				ui.Dynamic(func() {
					a.readSnap()
					if lp, found := a.forgeMatchLocalProject(host.BaseURL, activeRepo); found {
						ui.Button(locales.ForgeOpenProject()).Key("forge-open-local-proj").Style(s.Height(controlHeight), s.NoShrink(true)).OnClick(func() {
							a.projectTab = 4
							a.projectTabDir = lp.Dir
							a.Notify()
							a.OpenProject(lp.Dir)
						})
					}
				})
				repoURL := strings.TrimRight(host.BaseURL, "/") + "/" + activeRepo
				dbHeaderIconButton("forge-repo-ext", "external-link", locales.ForgeOpenInBrowser(), func() {
					c.OpenURL(repoURL)
				})
			} else {
				statusText := "● " + forgeAuthBadgeLabel(host)
				if host.Username != "" {
					statusText += " · @" + host.Username
				}
				aiTag(statusText, pal.SuccessSoft, pal.SuccessText)
			}
		})

		headerRefreshButton("forge-refresh-hdr", locales.KubeClusterRefresh(),
			func() bool {
				a.readForge()
				return a.forge.inboxLoading || a.forge.reposLoading || a.forge.repo.prsLoading || a.forge.repo.pipesLoading
			}, false, func() {
				if activeRepo := a.activeForgeRepoName(); activeRepo != "" {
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
					a.NotifyForge()
				}
			})

		ui.DynamicOn(func() string {
			a.readForge()
			return a.activeForgeRepoName()
		}, func(activeRepo string) {
			if activeRepo == "" {
				return
			}
			ui.PrimaryButton("+ "+forgeNewPRLabel(host.Kind)).Key("forge-new-pr-hdr").Style(s.Height(controlHeight), s.NoShrink(true)).OnClick(func() {
				a.openForgeCreatePRDialog(host, activeRepo, "", cmp.Or(a.forgeDefaultBranch(activeRepo), "main"))
			})
		})
	})
}

// forgeHostTabStrip renders Database Viewer's pill tab bar:
// [Inbox N] [Repositories] | [★ planeta] [vacations ×] ...
func (a *App) forgeHostTabStrip(host store.ForgeHost) {
	ui.Row().Style(s.NoShrink(true), s.Padding(20, 28, 12, 28), s.Gap(6), s.Align(s.Center), s.Wrap(true)).Children(func() {
		ui.Dynamic(func() {
			a.readForge()
			inboxCount := len(a.forge.inbox.Authored) + len(a.forge.inbox.ReviewRequested)
			pinned := a.forgePinnedRepos(host.ID)

			a.forgeFixedTabChip(forgeTabInbox, "layout-dashboard", locales.ForgeTabInbox(), inboxCount)
			a.forgeFixedTabChip(forgeTabRepos, "folder-git-2", locales.ForgeTabGroupsRepos(), 0)

			if len(pinned) > 0 || len(a.forge.openRepos) > 0 {
				ui.Box().Style(s.Width(1), s.Height(16), s.NoShrink(true), s.Background(pal.Divider), s.Margin(0, 2))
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
				a.forgePinnedRepoTabChip(host, r, lbl[0], lbl[1])
			}
			for _, r := range a.forge.openRepos {
				if pinnedSet[r] {
					continue
				}
				lbl := tabLabels[r]
				a.forgeDynamicRepoTabChip(host, r, lbl[0], lbl[1])
			}
		})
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

func (a *App) forgeFixedTabChip(id, iconName, label string, count int) {
	active := a.forge.activeTab == id

	bg, fg, border := s.Palette.Surface, s.Palette.Text, pal.ControlBorder
	if active {
		bg, fg, border = s.Palette.Text, s.Palette.Background, s.Palette.Text
	}
	btnStyle := s.Of(
		s.Direction(s.Horizontal), s.Gap(6), s.Height(28), s.Padding(0, 11),
		s.Radius(999), s.Align(s.Center), s.NoShrink(true),
		s.Background(bg), s.BorderWidth(1), s.BorderColor(border),
	)
	if !active {
		btnStyle = s.Of(btnStyle, s.Hover(s.Background(pal.Muted)))
	}

	btn := ui.ButtonBase().Key("forge-ftab:" + id).
		Label(label).
		Style(btnStyle).
		OnClick(func() {
			a.forge.activeTab = id
			a.NotifyForge()
		})
	btn.Children(func() {
		ui.Icon(Icon(iconName)).Style(s.Width(14), s.Height(14), s.TextColor(fg), s.NoShrink(true))
		ui.Text(label).Style(s.FontSize(12.5), s.FontWeight(500), s.TextColor(fg), s.SingleLine(true))
		if count > 0 {
			cntColor := pal.TextFaint
			if active {
				cntColor = s.Palette.Background.Alpha(0.75)
			}
			ui.Text(strconv.Itoa(count)).Style(s.Font(FontMono), s.FontSize(11), s.TextColor(cntColor), s.SingleLine(true))
		}
	})
}

func (a *App) forgeDynamicRepoTabChip(host store.ForgeHost, repo, prefix, short string) {
	active := a.forge.activeTab == forgeTabPrefix+repo
	bg, fg, border := s.Palette.Surface, s.Palette.Text, pal.ControlBorder
	prefixCol := pal.TextFaint
	if active {
		bg, fg, border = s.Palette.Text, s.Palette.Background, s.Palette.Text
		prefixCol = s.Palette.Background.Alpha(0.7)
	}

	rowStyle := s.Of(
		s.Height(28), s.Radius(999), s.Align(s.Center), s.NoShrink(true),
		s.Background(bg), s.BorderWidth(1), s.BorderColor(border),
	)
	if !active {
		rowStyle = s.Of(rowStyle, s.Hover(s.Background(pal.Muted)))
	}

	ui.Row().Key("forge-dtab:" + repo).Style(rowStyle).Children(func() {
		sel := ui.ButtonBase().Key("sel").
			Label(repo).Tooltip(repo).
			Style(s.Direction(s.Horizontal), s.Gap(6), s.Height(26), s.Padding(0, 4, 0, 11), s.Radius(999), s.Align(s.Center)).
			OnClick(func() {
				a.activateForgeRepoTab(host.ID, repo, "", 0)
			}).
			OnPointer(func(e ui.PointerEvent) {
				if e.Kind == ui.PointerPress && e.Button == 2 {
					a.closeForgeRepoTab(repo)
				}
			})
		sel.Children(func() {
			ui.Icon(Icon("git-branch")).Style(s.Width(12), s.Height(12), s.TextColor(fg), s.NoShrink(true))
			ui.Row().Style(s.Align(s.Center)).Children(func() {
				if prefix != "" {
					ui.Text(prefix).Style(s.Font(FontMono), s.FontSize(11.5), s.TextColor(prefixCol), s.SingleLine(true))
				}
				ui.Text(short).Style(s.Font(FontMono), s.FontSize(12), s.FontWeight(500), s.TextColor(fg), s.SingleLine(true))
			})
		})

		closeStyle := s.Of(
			s.Width(20), s.Height(20), s.Align(s.Center), s.Justify(s.Center),
			s.Radius(999), s.Margin(0, 4, 0, 0),
		)
		if active {
			closeStyle = s.Of(
				closeStyle,
				s.TextColor(s.Palette.Background.Alpha(0.75)),
				s.Hover(s.Background(s.Palette.Background.Alpha(0.16)), s.TextColor(fg)),
			)
		} else {
			closeStyle = s.Of(
				closeStyle,
				s.TextColor(pal.TextFaint),
				s.Hover(s.Background(pal.Divider), s.TextColor(fg)),
			)
		}
		closeBtn := ui.ButtonBase().Key("close").
			Label(locales.OpClose()).
			Style(closeStyle).
			OnClick(func() { a.closeForgeRepoTab(repo) })
		closeBtn.Children(func() {
			ui.Icon(Icon("x")).Style(s.Width(12), s.Height(12))
		})
	})
}

func (a *App) forgePinnedRepoTabChip(host store.ForgeHost, repo, prefix, short string) {
	active := a.forge.activeTab == forgeTabPrefix+repo

	bg, fg, border := s.Palette.Surface, s.Palette.Text, pal.ControlBorder
	starCol := s.Palette.Accent
	prefixCol := pal.TextFaint
	if active {
		bg, fg, border = s.Palette.Text, s.Palette.Background, s.Palette.Text
		starCol = s.Palette.Background
		prefixCol = s.Palette.Background.Alpha(0.7)
	}
	btnStyle := s.Of(
		s.Direction(s.Horizontal), s.Gap(6), s.Height(28), s.Padding(0, 11),
		s.Radius(999), s.Align(s.Center), s.NoShrink(true),
		s.Background(bg), s.BorderWidth(1), s.BorderColor(border),
	)
	if !active {
		btnStyle = s.Of(btnStyle, s.Hover(s.Background(pal.Muted)))
	}

	btn := ui.ButtonBase().Key("forge-ptab:" + repo).
		Label(repo).Tooltip(repo).
		Style(btnStyle).
		OnClick(func() {
			a.activateForgeRepoTab(host.ID, repo, "", 0)
		})
	btn.Children(func() {
		ui.Icon(Icon("star-filled")).Style(s.Width(12), s.Height(12), s.TextColor(starCol), s.NoShrink(true))
		ui.Row().Style(s.Align(s.Center)).Children(func() {
			if prefix != "" {
				ui.Text(prefix).Style(s.Font(FontMono), s.FontSize(11.5), s.TextColor(prefixCol), s.SingleLine(true))
			}
			ui.Text(short).Style(s.Font(FontMono), s.FontSize(12), s.FontWeight(500), s.TextColor(fg), s.SingleLine(true))
		})
	})
}

func (a *App) forgeRepoPinButton(host store.ForgeHost, repo string) {
	pinned := a.isForgeRepoPinned(host.ID, repo)
	label := locales.DbPinTable(forgeShortRepoName(repo))
	icon := "star"
	btnStyle := s.Of(
		s.Width(22), s.Height(22), s.Radius(5),
		s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
	)
	if pinned {
		label = locales.DbUnpinTable(forgeShortRepoName(repo))
		icon = "star-filled"
		btnStyle = s.Of(btnStyle, s.TextColor(s.Palette.Accent), s.Hover(s.Background(pal.Muted)))
	} else {
		btnStyle = s.Of(btnStyle, s.TextColor(pal.TextFaint), s.Hover(s.Background(pal.Muted), s.TextColor(s.Palette.TextMuted)))
	}
	b := ui.ButtonBase().Key("forge-pin:" + repo).
		Label(label).Tooltip(label).
		Style(btnStyle).
		OnClick(func() { a.toggleForgeRepoPin(host.ID, repo) })
	b.Children(func() {
		ui.Icon(Icon(icon)).Style(s.Width(14), s.Height(14))
	})
}

func (a *App) forgeRepoQuickJumpPopover(host store.ForgeHost) {
	querySig := boundSignal(
		func() string { a.readForge(); return a.forge.repoPickerQuery },
		func(v string) { a.forge.repoPickerQuery = v; a.NotifyForge() },
	)

	ui.Column().Style(s.Width(320), s.Gap(6)).Children(func() {
		ui.TextInput(querySig).
			Placeholder(locales.ForgeSearchReposPlaceholder()).
			Key("forge-qj-input").
			Style(s.Width(s.Fill), s.Height(28))

		ui.ScrollView().Key("forge-qj-scroll").Style(s.MaxHeight(280)).Children(func() {
			ui.Column().Style(s.Gap(2)).Children(func() {
				ui.Dynamic(func() {
					a.readForge()
					a.readSnap()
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

					q := strings.ToLower(strings.TrimSpace(querySig.Get()))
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
						ui.Row().Key("forge-qj-row:"+repo).Style(
							s.Width(s.Fill), s.Radius(7), s.Padding(2, 4, 2, 2),
							s.Gap(4), s.Align(s.Center),
							s.Hover(s.Background(colorMenuHoverBg)),
						).Children(func() {
							item := ui.ButtonBase().Key("forge-qj-item:"+repo).
								Label(repo).
								Style(s.Direction(s.Horizontal), s.Grow(1), s.MinWidth(0), s.Padding(4, 6), s.Radius(6), s.Gap(8), s.Justify(s.Start), s.Align(s.Center)).
								OnClick(func() {
									a.forge.repoPickerOpen = false
									a.activateForgeRepoTab(host.ID, repo, "prs", 0)
								})
							item.Children(func() {
								ui.Icon(Icon("git-branch")).Style(s.Width(13), s.Height(13), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
								clipped(repo).Style(s.Grow(1), s.MinWidth(0), s.Font(FontMono), s.FontSize(11.5), s.TextColor(s.Palette.Text))
								if isLocal {
									ui.Box().Style(s.Width(6), s.Height(6), s.Radius(3), s.Background(s.Palette.Success), s.NoShrink(true))
								}
								if isActive {
									ui.Icon(Icon("check")).Style(s.Width(13), s.Height(13), s.TextColor(Accent), s.NoShrink(true))
								}
							})
							a.forgeRepoPinButton(host, repo)
						})
					}

					if len(pinnedFiltered) == 0 && len(otherFiltered) == 0 {
						ui.Row().Style(s.Padding(10, 8), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
							ui.Text(locales.ForgeInboxEmpty()).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
						})
						return
					}
					for _, r := range pinnedFiltered {
						renderItem(r)
					}
					if len(pinnedFiltered) > 0 && len(otherFiltered) > 0 {
						ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Margin(4, 6), s.Background(pal.Line))
					}
					for _, r := range otherFiltered {
						renderItem(r)
					}
				})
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
	a.NotifyForge()
	hostID := host.ID
	a.ForgeLoadInbox(host, func(inbox forge.Inbox, err error) {
		if a.forge.hostID != hostID {
			return
		}
		a.forge.inboxLoading = false
		a.forge.inboxLoadedID = hostID
		if err != nil {
			a.forge.inboxErr = err.Error()
			a.NotifyForge()
			return
		}
		a.forge.inbox = inbox
		a.NotifyForge()
	})
}

func (a *App) ensureForgeGroupsLoaded(host store.ForgeHost) {
	if a.ForgeLoadGroups == nil || a.forge.groupsLoading || a.forge.groupsLoadedID == host.ID {
		return
	}
	a.forge.groupsLoading = true
	a.forge.groupsErr = ""
	a.NotifyForge()
	hostID := host.ID
	a.ForgeLoadGroups(host, func(groups []forge.Group, err error) {
		if a.forge.hostID != hostID {
			return
		}
		a.forge.groupsLoading = false
		a.forge.groupsLoadedID = hostID
		if err != nil {
			a.forge.groupsErr = err.Error()
			a.NotifyForge()
			return
		}
		a.forge.groups = groups
		a.NotifyForge()
	})
}

func (a *App) ensureForgeReposLoaded(host store.ForgeHost) {
	key := host.ID + "|" + a.forge.selectedGroup + "|" + strings.TrimSpace(a.forge.repoQuery)
	if a.ForgeLoadRepos == nil || a.forge.reposLoading || a.forge.reposLoadedKey == key {
		return
	}
	a.forge.reposLoading = true
	a.forge.reposErr = ""
	a.NotifyForge()
	hostID := host.ID
	a.ForgeLoadRepos(host, a.forge.selectedGroup, strings.TrimSpace(a.forge.repoQuery), func(repos []forge.Repo, err error) {
		if a.forge.hostID != hostID {
			return
		}
		a.forge.reposLoading = false
		a.forge.reposLoadedKey = key
		if err != nil {
			a.forge.reposErr = err.Error()
			a.NotifyForge()
			return
		}
		a.forge.repos = repos
		a.NotifyForge()
	})
}

func (a *App) forgeInboxBody(host store.ForgeHost) {
	inboxQuerySig := boundSignal(
		func() string { a.readForge(); return a.forge.inboxQuery },
		func(v string) { a.forge.inboxQuery = v; a.NotifyForge() },
	)

	a.canvasScroll("forge-inbox-scroll", func() {
		ui.Column().Style(s.Gap(14), s.Padding(0, 28, 24, 28)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
				ui.SearchField(inboxQuerySig).
					Placeholder(locales.ForgeSearchInboxPlaceholder()).
					Key("forge-inbox-search").
					Ref(&a.filterField).
					Style(s.Height(controlHeight), s.Width(280))
			})

			ui.Dynamic(func() {
				a.readForge()
				if a.forge.inboxErr != "" {
					warningRow(a.forge.inboxErr)
				}
				if a.forge.inboxLoading && len(a.forge.inbox.Authored) == 0 && len(a.forge.inbox.ReviewRequested) == 0 {
					ui.Row().Style(s.Padding(24, 0), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
						ui.Text(locales.ForgeLoading()).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
					})
					return
				}
				q := strings.ToLower(strings.TrimSpace(inboxQuerySig.Get()))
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

				a.forgeInboxGroupIsland("forge-inbox-review", locales.ForgeReviewRequested(), host, reviewList, false)
				myTitle := locales.ForgeMyPRs()
				if host.Kind == store.ForgeKindGitLab {
					myTitle = locales.ForgeMyMRs()
				}
				a.forgeInboxGroupIsland("forge-inbox-mine", myTitle, host, myList, true)
			})
		})
	})
}

func (a *App) forgeInboxGroupIsland(key, title string, host store.ForgeHost, items []forge.PullRequest, isMine bool) {
	c := ui.Current()
	prefix := forgePRPrefix(host.Kind)
	isNarrow := narrowReader()

	ui.Column().Key(key + "-section").Style(s.Gap(8)).Children(func() {
		ui.Row().Style(s.Padding(0, 2), s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Text(title).Style(s.FontSize(13.5), s.FontWeight(600), s.TextColor(s.Palette.Text), s.SingleLine(true))
			bg, fg := pal.Muted, s.Palette.TextMuted
			if !isMine && len(items) > 0 {
				bg, fg = pal.AccentSoft, pal.AccentInk
			}
			aiTag(strconv.Itoa(len(items)), bg, fg)
		})

		groupIsland(key, func() {
			if len(items) == 0 {
				ui.Row().Style(s.Padding(16, 16)).Children(func() {
					ui.Text(locales.ForgeInboxEmpty()).Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted))
				})
				return
			}

			ui.Row().Style(s.Width(s.Fill), s.Padding(9, 16), s.Gap(10), s.Align(s.Center), s.BorderColor(pal.Line), s.BorderWidth(0, 0, 1, 0)).Children(func() {
				ui.Text(forgePRTabLabel(host.Kind)).Style(s.FontSize(11.5), s.FontWeight(600), s.TextColor(pal.TextFaint), s.Grow(1), s.MinWidth(0), s.SingleLine(true))
				ui.Show(func() bool { return !isNarrow() }, func() {
					ui.Text(locales.ForgeColStatus()).Style(s.FontSize(11.5), s.FontWeight(600), s.TextColor(pal.TextFaint), s.Width(86), s.NoShrink(true), s.SingleLine(true))
					ui.Text(locales.ForgeColRepo()).Style(s.FontSize(11.5), s.FontWeight(600), s.TextColor(pal.TextFaint), s.Width(190), s.NoShrink(true), s.SingleLine(true))
				})
				ui.Text(locales.ForgeTabPipelines()).Style(s.FontSize(11.5), s.FontWeight(600), s.TextColor(pal.TextFaint), s.Width(104), s.NoShrink(true), s.SingleLine(true))
				ui.Show(func() bool { return !isNarrow() }, func() {
					ui.Box().Style(s.Width(42), s.NoShrink(true))
				})
				ui.Box().Style(s.Width(48), s.NoShrink(true))
			})

			for i, item := range items {
				pr := item
				rowStyle := s.Of(s.Width(s.Fill), s.Padding(10, 16), s.Gap(10), s.Align(s.Center), s.Hover(s.Background(pal.RowHover)))
				if i > 0 {
					rowStyle = s.Of(rowStyle, s.BorderWidth(1, 0, 0, 0), s.BorderColor(pal.Line))
				}
				ui.Row().Key(key + ":row:" + strconv.Itoa(pr.Number) + ":" + pr.RepoFullName).Style(rowStyle).Children(func() {
					numBg, numFg := pal.Subtle, s.Palette.TextMuted
					if isMine {
						numBg, numFg = pal.AccentSoft, pal.AccentInk
					}
					openBtn := ui.ButtonBase().Key(key+":open:"+strconv.Itoa(pr.Number)+":"+pr.RepoFullName).
						Label(pr.Title).
						Style(s.Direction(s.Horizontal), s.Grow(1), s.MinWidth(0), s.Gap(10), s.Align(s.Center)).
						OnClick(func() {
							a.activateForgeRepoTab(host.ID, pr.RepoFullName, "prs", pr.Number)
						})
					openBtn.Children(func() {
						ui.Box().Style(s.MinWidth(54), s.Padding(2, 7), s.Radius(6), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center), s.Background(numBg)).Children(func() {
							ui.Text(prefix+strconv.Itoa(pr.Number)).Style(s.Font(FontMono), s.FontSize(11), s.FontWeight(700), s.TextColor(numFg), s.SingleLine(true))
						})
						ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
							clipped(pr.Title).Style(s.FontSize(13), s.FontWeight(600), s.TextColor(s.Palette.Text))
							subFn := func() string {
								sub := ""
								if isNarrow() && pr.RepoFullName != "" {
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
								return sub
							}
							ui.Show(func() bool { return subFn() != "" }, func() {
								clipped(subFn).Style(s.Font(FontMono), s.FontSize(11), s.TextColor(s.Palette.TextMuted))
							})
						})
					})

					ui.Show(func() bool { return !isNarrow() }, func() {
						ui.Row().Style(s.Width(86), s.NoShrink(true), s.Align(s.Center)).Children(func() {
							if pr.Draft {
								aiTag(locales.ForgeBadgeDraft(), pal.Muted, s.Palette.TextMuted)
							} else {
								ui.Text("—").Style(s.Font(FontMono), s.FontSize(11), s.TextColor(pal.TextFaint), s.SingleLine(true))
							}
						})
						repoBtn := ui.ButtonBase().Key(key+":repo:"+strconv.Itoa(pr.Number)+":"+pr.RepoFullName).
							Label(pr.RepoFullName).
							Style(s.Direction(s.Horizontal), s.Width(190), s.NoShrink(true), s.Justify(s.Start), s.Align(s.Center)).
							OnClick(func() {
								a.activateForgeRepoTab(host.ID, pr.RepoFullName, "prs", pr.Number)
							})
						repoBtn.Children(func() {
							clipped(pr.RepoFullName).Style(s.Font(FontMono), s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
						})
					})

					ui.Row().Style(s.Width(104), s.NoShrink(true), s.Align(s.Center)).Children(func() {
						if lbl, bg, fg := forgeStatusVisual(pr.PipelineStatus); lbl != "" {
							ciBtn := ui.ButtonBase().Key(key+":ci:"+strconv.Itoa(pr.Number)+":"+pr.RepoFullName).
								Label(lbl).
								Style(s.Padding(1, 6), s.Radius(5), s.NoShrink(true), s.Background(bg)).
								OnClick(func() {
									a.forge.repo.detailSubtab = 3
									a.activateForgeRepoTab(host.ID, pr.RepoFullName, "prs", pr.Number)
								})
							ciBtn.Children(func() {
								ui.Text(lbl).Style(s.FontSize(10.5), s.FontWeight(500), s.TextColor(fg), s.SingleLine(true))
							})
						} else {
							ui.Text("—").Style(s.Font(FontMono), s.FontSize(11), s.TextColor(pal.TextFaint), s.SingleLine(true))
						}
					})

					ui.Show(func() bool { return !isNarrow() }, func() {
						ui.Row().Style(s.Width(42), s.NoShrink(true), s.Justify(s.End), s.Align(s.Center)).Children(func() {
							if age := forgeRelativeAge(c.Now(), pr.UpdatedAt); age != "" {
								ui.Text(age).Style(s.Font(FontMono), s.FontSize(11), s.TextColor(pal.TextFaint), s.SingleLine(true))
							}
						})
					})

					ui.Row().Style(s.Width(48), s.NoShrink(true), s.Gap(4), s.Justify(s.End), s.Align(s.Center)).Children(func() {
						if pr.WebURL != "" {
							iconButton("external-link", locales.ForgeOpenInBrowser()).
								OnClick(func() { c.OpenURL(pr.WebURL) })
						}
						ui.Icon(Icon("chevron-right")).Style(s.Width(14), s.Height(14), s.TextColor(pal.TextFaint), s.NoShrink(true))
					})
				})
			}
		})
	})
}

func (a *App) forgeGroupsReposBody(host store.ForgeHost) {
	c := ui.Current()
	isNarrow := narrowReader()

	repoQuerySig := boundSignal(
		func() string { a.readForge(); return a.forge.repoQuery },
		func(v string) {
			if a.forge.repoQuery != v {
				a.forge.repoQuery = v
				a.forge.reposLoadedKey = ""
				a.ensureForgeReposLoaded(host)
				a.NotifyForge()
			}
		},
	)
	localOnlySig := boundSignal(
		func() int {
			a.readForge()
			if a.forge.repoLocalOnly {
				return 1
			}
			return 0
		},
		func(v int) {
			a.forge.repoLocalOnly = v == 1
			a.NotifyForge()
		},
	)
	narrowGroupSig := boundSignal(
		func() string {
			a.readForge()
			if a.forge.selectedGroup == "" {
				return locales.ForgeAllRepos()
			}
			return a.forge.selectedGroup
		},
		func(sel string) {
			next := sel
			if sel == locales.ForgeAllRepos() {
				next = ""
			}
			if a.forge.selectedGroup != next {
				a.forge.selectedGroup = next
				a.forge.reposLoadedKey = ""
				a.ensureForgeReposLoaded(host)
				a.NotifyForge()
			}
		},
	)

	computeFiltered := func() ([]forge.Repo, int) {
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
		return filtered, localCount
	}

	renderRepoList := func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0), s.Gap(10)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Padding(0, 2), s.Gap(10), s.Align(s.Center), s.NoShrink(true)).Children(func() {
				clipped(func() string {
					a.readForge()
					if a.forge.selectedGroup != "" {
						return a.forge.selectedGroup
					}
					return locales.ForgeAllRepos()
				}).Style(s.FontSize(13.5), s.FontWeight(600), s.TextColor(s.Palette.Text))

				ui.Text(func() string {
					a.readForge()
					a.readSnap()
					filtered, _ := computeFiltered()
					return locales.ForgeRepoCount(len(filtered))
				}).Style(s.Font(FontMono), s.FontSize(11), s.TextColor(pal.TextFaint), s.SingleLine(true))

				ui.Box().Style(s.Grow(1), s.MinWidth(0))

				type locKey struct {
					total int
					local int
				}
				ui.DynamicOn(func() locKey {
					a.readForge()
					a.readSnap()
					_, localCount := computeFiltered()
					return locKey{total: len(a.forge.repos), local: localCount}
				}, func(k locKey) {
					if k.local > 0 {
						segments("forge-repo-loc-filter", localOnlySig, []segment{
							{locales.ForgeFilterAll(), strconv.Itoa(k.total)},
							{locales.ForgeFilterLocalOnly(), strconv.Itoa(k.local)},
						})
					}
				})

				ui.SearchField(repoQuerySig).
					Placeholder(locales.ForgeSearchReposPlaceholder()).
					Key("forge-repos-search").
					Ref(&a.filterField).
					Style(s.Height(controlHeight), s.Width(220), s.NoShrink(true))
			})
			scrollIsland("forge-repos-scroll", func() {
				ui.Row().Style(s.Width(s.Fill), s.Padding(9, 16), s.Gap(10), s.Align(s.Center), s.BorderColor(pal.Line), s.BorderWidth(0, 0, 1, 0)).Children(func() {
					ui.Box().Style(s.Width(22), s.NoShrink(true))
					ui.Text(locales.ForgeColRepo()).Style(s.FontSize(11.5), s.FontWeight(600), s.TextColor(pal.TextFaint), s.Grow(1), s.MinWidth(0), s.SingleLine(true))
					ui.Text(locales.ForgeColStatus()).Style(s.FontSize(11.5), s.FontWeight(600), s.TextColor(pal.TextFaint), s.Width(110), s.NoShrink(true), s.SingleLine(true))
					ui.Text(locales.ForgeColActions()).Style(s.FontSize(11.5), s.FontWeight(600), s.TextColor(pal.TextFaint), s.Width(84), s.NoShrink(true), s.TextAlign(s.End), s.SingleLine(true))
				})
			}, func() {
				ui.Dynamic(func() {
					a.readForge()
					a.readSnap()
					if a.forge.reposErr != "" {
						ui.Column().Style(s.Padding(12, 16)).Children(func() { warningRow(a.forge.reposErr) })
						return
					}
					filtered, _ := computeFiltered()
					if a.forge.reposLoading && len(filtered) == 0 {
						ui.Row().Style(s.Padding(24, 16), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
							ui.Text(locales.ForgeLoading()).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
						})
						return
					}
					if len(filtered) == 0 {
						ui.Row().Style(s.Padding(24, 16), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
							ui.Text(locales.ForgeInboxEmpty()).Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted))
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
						rowStyle := s.Of(s.Width(s.Fill), s.Padding(10, 16), s.Gap(10), s.Align(s.Center), s.Hover(s.Background(pal.RowHover)))
						if i > 0 {
							rowStyle = s.Of(rowStyle, s.BorderWidth(1, 0, 0, 0), s.BorderColor(pal.Line))
						}
						ui.Row().Key("forge-repo-row:" + rp.FullName).Style(rowStyle).Children(func() {
							a.forgeRepoPinButton(host, rp.FullName)
							openBtn := ui.ButtonBase().Key("forge-repo-open:"+rp.FullName).
								Label(rp.FullName).
								Style(s.Direction(s.Horizontal), s.Grow(1), s.MinWidth(0), s.Align(s.Center)).
								OnClick(func() {
									a.activateForgeRepoTab(host.ID, rp.FullName, "prs", 0)
								})
							openBtn.Children(func() {
								ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
									ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
										clipped(rp.Name).Style(s.FontSize(13), s.FontWeight(600), s.TextColor(s.Palette.Text))
										if rp.Language != "" {
											aiTag(rp.Language, pal.Muted, s.Palette.TextMuted)
										}
									})
									sub := rp.FullName
									if rp.DefaultBranch != "" {
										sub += " · " + rp.DefaultBranch
									}
									clipped(sub).Style(s.Font(FontMono), s.FontSize(11), s.TextColor(s.Palette.TextMuted))
								})
							})

							ui.Column().Style(s.Width(110), s.NoShrink(true), s.Gap(2), s.Align(s.Start)).Children(func() {
								if isLocal {
									aiTag("● "+locales.ForgeBadgeLocal(), pal.SuccessSoft, pal.SuccessText)
								} else {
									aiTag(locales.ForgeBadgeRemote(), pal.Muted, s.Palette.TextMuted)
								}
							})

							ui.Row().Style(s.Width(84), s.NoShrink(true), s.Gap(2), s.Justify(s.End), s.Align(s.Center)).Children(func() {
								if isLocal {
									iconButton("folder-open", locales.ForgeOpenProject()).OnClick(func() {
										a.projectTab = 4
										a.projectTabDir = lp.Dir
										a.Notify()
										a.OpenProject(lp.Dir)
									})
								} else {
									cloneURL := rp.CloneURL
									if cloneURL == "" {
										cloneURL = rp.SSHURL
									}
									iconButton("download", locales.ForgeCloneRepo()).OnClick(func() {
										a.openCloneDialogWithURL(cloneURL)
									})
								}
								if rp.WebURL != "" {
									iconButton("external-link", locales.ForgeOpenInBrowser()).OnClick(func() {
										c.OpenURL(rp.WebURL)
									})
								}
								ui.Icon(Icon("chevron-right")).Style(s.Width(14), s.Height(14), s.TextColor(pal.TextFaint), s.NoShrink(true))
							})
						})
					}
				})
			}, nil)
		})
	}

	ui.Show(isNarrow, func() {
		ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Padding(0, 20, 20, 20), s.Gap(10)).Children(func() {
			styledSelect(narrowGroupSig, func() []string {
				a.readForge()
				opts := []string{locales.ForgeAllRepos()}
				for _, g := range a.forge.groups {
					opts = append(opts, g.FullPath)
				}
				return opts
			}).Style(s.Height(controlHeight), s.Width(240))
			renderRepoList()
		})
	}, func() {
		ui.Row().Style(s.Grow(1), s.MinHeight(0), s.Padding(0, 28, 24, 28), s.Gap(12), s.Align(s.Stretch)).Children(func() {
			// Left rail: groups / namespaces tree.
			ui.Column().Key("forge-groups-rail-col").Style(s.Width(248), s.NoShrink(true), s.Height(s.Fill), s.Gap(10)).Children(func() {
				groupSectionHeader(nil, locales.ForgeGroupsTitle(), nil)
				left := ui.Column().Key("forge-groups-rail").Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill))
				scrollIslandSized(left, "forge-groups-scroll", nil, func() {
					ui.Column().Style(s.Padding(6, 6), s.Gap(2)).Children(func() {
						ui.Dynamic(func() {
							a.readForge()
							renderGroupItem := func(key, label string, depth int, active bool, onClick func()) {
								btnStyle := s.Of(
									s.Direction(s.Horizontal), s.Width(s.Fill),
									s.Padding(6, 10, 6, float32(10+depth*14)),
									s.Radius(8), s.Gap(6), s.Justify(s.Start), s.Align(s.Center),
								)
								fg := s.Palette.Text
								if active {
									btnStyle = s.Of(btnStyle, s.Background(pal.AccentSoft))
									fg = pal.AccentInk
								} else {
									btnStyle = s.Of(btnStyle, s.Hover(s.Background(pal.RowHover)))
								}
								b := ui.ButtonBase().Key("forge-grp:" + key).
									Label(label).
									Style(btnStyle).
									OnClick(onClick)
								b.Children(func() {
									clipped(label).Style(s.FontSize(12.5), s.FontWeight(500), s.TextColor(fg))
								})
							}

							renderGroupItem("all", locales.ForgeAllRepos(), 0, a.forge.selectedGroup == "", func() {
								if a.forge.selectedGroup != "" {
									a.forge.selectedGroup = ""
									a.forge.reposLoadedKey = ""
									a.ensureForgeReposLoaded(host)
									a.NotifyForge()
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
										a.NotifyForge()
									}
								})
							}
						})
					})
				}, nil)
			})

			// Right pane: repositories table.
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Height(s.Fill)).Children(func() {
				renderRepoList()
			})
		})
	})
}
