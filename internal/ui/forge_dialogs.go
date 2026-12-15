package ui

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/forge"
	"github.com/Blinks44/hearth/internal/store"
	"github.com/Blinks44/hearth/locales"
)

func (a *App) forgeDialogsView() {
	a.forgeHostDialogView()
	a.forgePRDialogView()
	a.forgeConfirmDialogView()
}

func (a *App) openForgeHostDialog(existing *store.ForgeHost) {
	d := &a.forge.hostDlg
	*d = forgeHostDlgState{
		open:     true,
		kind:     store.ForgeKindGitHub,
		baseURL:  "https://github.com",
		authMode: store.ForgeAuthToken,
		remember: a.hasKeychain(),
	}
	if existing != nil {
		d.editingID = existing.ID
		d.kind = existing.Kind
		d.name = existing.Name
		d.baseURL = existing.BaseURL
		d.authMode = existing.AuthMode
		d.remember = existing.RememberToken
		d.caPath = existing.TLSCAPath
		d.username = existing.Username
	}
	a.NotifyForge()
}

func (a *App) openForgeHostDialogPrefilled(kind, baseURL, authMode string) {
	d := &a.forge.hostDlg
	if authMode == "" {
		authMode = store.ForgeAuthToken
	}
	*d = forgeHostDlgState{
		open:     true,
		kind:     kind,
		baseURL:  store.NormalizeForgeBaseURL(kind, baseURL),
		authMode: authMode,
		remember: a.hasKeychain(),
	}
	a.NotifyForge()
}

func (a *App) forgeHostDialogView() {
	d := &a.forge.hostDlg
	openSig := boundSignal(
		func() bool { a.readForge(); return d.open },
		func(v bool) { d.open = v; a.NotifyForge() },
	)

	dialogBase(openSig, func(backdrop, panel ui.Element) {
		styleDialogPanel(backdrop, panel, 540)

		title := locales.ForgeDialogConnectTitle()
		if d.editingID != "" {
			title = locales.ForgeDialogEditTitle()
		}

		initProv := 0
		if d.kind == store.ForgeKindGitLab {
			initProv = 1
		}
		initAuth := 0
		if d.authMode == store.ForgeAuthGH || d.authMode == store.ForgeAuthGLab {
			initAuth = 1
		}
		provSig := ui.NewSignal(initProv)
		authIdxSig := ui.NewSignal(initAuth)
		urlSig := ui.NewSignal(d.baseURL)
		nameSig := ui.NewSignal(d.name)
		tokenSig := ui.NewSignal(d.token)
		rememberSig := ui.NewSignal(d.remember)
		caSig := ui.NewSignal(d.caPath)
		showCASig := ui.NewSignal(d.showCA)

		clearStatus := func() {
			if d.testOK != "" || d.err != "" {
				d.testOK = ""
				d.err = ""
				a.NotifyForge()
			}
		}
		ui.Watch(provSig.Get, func(provIdx, _ int) {
			if provIdx == 1 {
				if u := urlSig.Peek(); u == "" || u == "https://github.com" {
					urlSig.Set("https://gitlab.com")
				}
			} else if u := urlSig.Peek(); u == "" || u == "https://gitlab.com" {
				urlSig.Set("https://github.com")
			}
			clearStatus()
		})
		ui.Watch(authIdxSig.Get, func(_, _ int) { clearStatus() })

		buildDraftHost := func() store.ForgeHost {
			kind := store.ForgeKindGitHub
			authMode := store.ForgeAuthToken
			if provSig.Peek() == 1 {
				kind = store.ForgeKindGitLab
				if authIdxSig.Peek() == 1 {
					authMode = store.ForgeAuthGLab
				}
			} else if authIdxSig.Peek() == 1 {
				authMode = store.ForgeAuthGH
			}
			id := d.editingID
			normURL := store.NormalizeForgeBaseURL(kind, urlSig.Peek())
			if id == "" {
				id = kind + "-" + sanitizeForgeID(store.ForgeHostname(normURL))
			}
			var pinned []string
			if existing, ok := store.FindForgeHost(a.ForgeHosts, id); ok {
				pinned = existing.PinnedRepos
			}
			return store.ForgeHost{
				ID:            id,
				Kind:          kind,
				Name:          strings.TrimSpace(nameSig.Peek()),
				BaseURL:       normURL,
				Username:      strings.TrimSpace(d.username),
				AuthMode:      authMode,
				RememberToken: rememberSig.Peek() && a.hasKeychain(),
				TLSCAPath:     strings.TrimSpace(caSig.Peek()),
				PinnedRepos:   pinned,
			}
		}

		panel.Children(func() {
			ui.Column().Style(style.Width(style.Fill)).Children(func() {
				dialogHeader(title, locales.ForgeTokensNote(), "forge-host-dlg-close", func() {
					d.open = false
					a.NotifyForge()
				})

				fieldLabel := func(text string) {
					ui.Text(text).Style(style.FontSize(12), style.FontWeight(500), style.TextColor(style.Palette.TextMuted))
				}

				ui.Column().Style(style.Width(style.Fill), style.Padding(18, dialogPadX, 16, dialogPadX), style.Gap(14)).Children(func() {
					// Row 1: Provider + Auth mode side-by-side.
					ui.Row().Style(style.Width(style.Fill), style.Gap(16), style.Align(style.Start)).Children(func() {
						ui.Column().Style(style.NoShrink(true), style.Gap(6)).Children(func() {
							fieldLabel(locales.ForgeProviderLabel())
							provSeg := ui.SegmentedBase(provSig)
							provSeg.Group.Key("forge-dlg-provider").Style(segmentTrackStyle).Children(func() {
								for i, opt := range []struct {
									name string
									logo string
								}{
									{"GitHub", "brand/github"},
									{"GitLab", "brand/gitlab"},
								} {
									idx := i
									active := func() bool { return provSig.Get() == idx }
									provSeg.Segment().Style(
										segmentItemStyle,
										style.Gap(6),
										style.When(active, segmentPillStyle, style.TextColor(style.Palette.Text)),
									).Label(opt.name).Children(func() {
										iconOrLogo(opt.logo, 14, style.Palette.TextMuted)
										ui.Text(opt.name).Style(style.FontWeight(500), style.SingleLine(true))
									})
								}
							})
						})

						ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(6)).Children(func() {
							fieldLabel(locales.ForgeAuthModeLabel())
							ui.DynamicOn(provSig.Get, func(provIdx int) {
								cliLbl := locales.ForgeAuthGH()
								if provIdx == 1 {
									cliLbl = locales.ForgeAuthGLab()
								}
								segments("forge-dlg-auth", authIdxSig, []segment{
									{locales.ForgeAuthModeToken(), ""},
									{cliLbl, ""},
								})
							})
						})
					})

					// Row 2: Host URL + Optional display name side-by-side.
					ui.Row().Style(style.Width(style.Fill), style.Gap(12)).Children(func() {
						ui.Column().Style(style.Grow(3), style.MinWidth(0), style.Gap(6)).Children(func() {
							fieldLabel(locales.ForgeHostURLLabel())
							ui.TextInput(urlSig).Placeholder(func() string {
								if provSig.Get() == 1 {
									return "https://gitlab.company.ru"
								}
								return "https://github.com"
							}).Key("forge-dlg-url").Style(style.Width(style.Fill), style.Height(controlHeight))
						})
						ui.Column().Style(style.Grow(2), style.MinWidth(0), style.Gap(6)).Children(func() {
							fieldLabel(locales.ForgeHostNameLabel())
							ui.TextInput(nameSig).Placeholder(func() string {
								if provSig.Get() == 1 {
									return "Company GitLab"
								}
								return "GitHub Enterprise"
							}).Key("forge-dlg-name").Style(style.Width(style.Fill), style.Height(controlHeight))
						})
					})

					// Auth details: PAT input when token mode is active, or CLI status/install card when gh/glab CLI is active.
					ui.Show(func() bool {
						return authIdxSig.Get() == 0
					}, func() {
						ui.Column().Style(style.Width(style.Fill), style.Gap(8)).Children(func() {
							fieldLabel(locales.ForgeTokenLabel())
							ph := locales.ForgeTokenPlaceholder()
							if d.editingID != "" {
								ph = locales.ForgeTokenKeepPlaceholder()
							}
							ui.TextInput(tokenSig).Password(true).Placeholder(ph).Key("forge-dlg-token").Style(style.Width(style.Fill), style.Height(controlHeight))
							if a.hasKeychain() {
								ui.Checkbox(rememberSig, locales.ForgeRememberToken()).Key("forge-dlg-remember")
							} else {
								ui.Text(locales.ForgeSessionOnlyNote()).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
							}
						})
					}, func() {
						type cliCardKey struct {
							cliID      string
							installed  bool
							canInstall bool
						}
						ui.DynamicOn(func() cliCardKey {
							a.readSnap()
							cliID := "gh"
							if provSig.Get() == 1 {
								cliID = "glab"
							}
							return cliCardKey{
								cliID:      cliID,
								installed:  a.setupHave(cliID),
								canInstall: a.canInstallTool(cliID),
							}
						}, func(ck cliCardKey) {
							cliName := setupTitle(ck.cliID)
							if ck.installed {
								ui.Row().Style(
									style.Width(style.Fill), style.Padding(10, 12), style.Radius(9), style.Gap(8), style.Align(style.Center),
									style.Background(pal.Subtle), style.BorderWidth(1), style.BorderColor(pal.Line),
								).Children(func() {
									ui.Box().Style(style.Width(7), style.Height(7), style.Radius(4), style.Background(style.Palette.Success), style.NoShrink(true))
									ui.Text(locales.ForgeCliDetected(cliName)).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.Grow(1), style.MinWidth(0))
								})
								return
							}
							var action func()
							if ck.canInstall {
								action = func() {
									ui.Button(locales.InstallNamed(cliName)).Key("forge-dlg-install-cli:"+ck.cliID).Style(style.Height(rowControlHeight), style.NoShrink(true)).OnClick(func() {
										d.open = false
										a.NotifyForge()
										a.installTool(ck.cliID)
									})
								}
							}
							infoBanner(locales.ForgeCliMissing(cliName), action)
						})
					})

					// Collapsible corporate CA PEM section (flush-left, expanded if toggled or already set).
					ui.Show(func() bool {
						return showCASig.Get() || strings.TrimSpace(caSig.Get()) != ""
					}, func() {
						ui.Column().Style(style.Width(style.Fill), style.Gap(6)).Children(func() {
							ui.Row().Style(style.Width(style.Fill), style.Align(style.Center)).Children(func() {
								toggle := ui.ButtonBase().Key("forge-dlg-ca-toggle").Style(
									style.Direction(style.Horizontal), style.Gap(5), style.Padding(2, 4), style.Radius(6),
									style.Align(style.Center), style.Hover(style.Background(pal.Subtle)), colorFade,
								).Label(locales.ForgeCAPathLabel()).OnClick(func() {
									showCASig.Set(false)
								})
								toggle.Children(func() {
									ui.Icon(Icon("chevron-down")).Style(style.Width(13), style.Height(13), style.TextColor(style.Palette.TextMuted))
									ui.Text(locales.ForgeCAPathLabel()).Style(style.FontSize(12), style.FontWeight(500), style.TextColor(style.Palette.TextMuted))
								})
							})
							ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center)).Children(func() {
								ui.TextInput(caSig).Placeholder("/path/to/corp-ca.pem").Key("forge-dlg-ca").Style(style.Grow(1), style.MinWidth(0), style.Height(controlHeight))
								if a.ForgePickCAFile != nil {
									ui.Button(locales.ForgePickFile()).Key("forge-dlg-pick-ca").Style(style.Height(controlHeight), style.NoShrink(true)).OnClick(func() {
										a.ForgePickCAFile(func(path string) {
											caSig.Set(path)
										})
									})
								}
							})
						})
					}, func() {
						ui.Row().Style(style.Width(style.Fill), style.Align(style.Center)).Children(func() {
							toggle := ui.ButtonBase().Key("forge-dlg-ca-toggle").Style(
								style.Direction(style.Horizontal), style.Gap(5), style.Padding(3, 4), style.Radius(6),
								style.Align(style.Center), style.Hover(style.Background(pal.Subtle)), colorFade,
							).Label(locales.ForgeCAPathLabel()).OnClick(func() {
								showCASig.Set(true)
							})
							toggle.Children(func() {
								ui.Icon(Icon("chevron-right")).Style(style.Width(13), style.Height(13), style.TextColor(style.Palette.TextMuted))
								ui.Text(locales.ForgeCAPathLabel()).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
							})
						})
					})

					ui.Show(func() bool {
						a.readForge()
						return d.testOK != ""
					}, func() {
						ui.Dynamic(func() {
							a.readForge()
							if d.testOK != "" {
								infoBanner(d.testOK, nil)
							}
						})
					})
					ui.Show(func() bool {
						a.readForge()
						return d.err != ""
					}, func() {
						ui.Dynamic(func() {
							a.readForge()
							if d.err != "" {
								warningRow(d.err)
							}
						})
					})
				})

				dialogFooter(func() {
					if a.ForgeTestHost != nil {
						ui.Button(func() string {
							a.readForge()
							if d.testing {
								return locales.ForgeTesting()
							}
							return locales.ForgeTestConnection()
						}).Key("forge-dlg-test").Style(style.Height(controlHeight)).Disabled(func() bool {
							a.readForge()
							return d.testing
						}).OnClick(func() {
							d.testing = true
							d.err = ""
							d.testOK = ""
							a.NotifyForge()
							draft := buildDraftHost()
							a.ForgeTestHost(draft, strings.TrimSpace(tokenSig.Peek()), func(u forge.User, err error) {
								d.testing = false
								if err != nil {
									d.err = err.Error()
									a.NotifyForge()
									return
								}
								d.username = u.Username
								d.testOK = locales.ForgeTestOK(u.Username)
								a.NotifyForge()
							})
						})
					}
					ui.Box().Style(style.Grow(1), style.MinWidth(0))
					ui.Button(locales.Cancel()).Key("forge-dlg-cancel").Style(style.Height(controlHeight)).OnClick(func() {
						d.open = false
						a.NotifyForge()
					})
					ui.PrimaryButton(locales.ForgeSaveHost()).Key("forge-dlg-save").Style(style.Height(controlHeight)).Disabled(func() bool {
						a.readForge()
						return d.testing
					}).OnClick(func() {
						host := buildDraftHost()
						finishSave := func(saved store.ForgeHost) {
							a.ForgeHosts = store.UpsertForgeHost(a.ForgeHosts, saved)
							a.savePreferences()
							d.open = false
							d.token = ""
							d.testing = false
							// Reset cached host data so fresh credentials take effect immediately.
							a.forge.inboxLoadedID = ""
							a.forge.groupsLoadedID = ""
							a.forge.reposLoadedKey = ""
							a.NotifyForge()
						}
						if host.AuthMode == store.ForgeAuthToken {
							tok := strings.TrimSpace(tokenSig.Peek())
							if tok == "" && d.editingID == "" {
								d.err = locales.ForgeTokenLabel()
								a.NotifyForge()
								return
							}
							if tok != "" && a.ForgeSaveSecret != nil {
								d.testing = true
								d.err = ""
								a.NotifyForge()
								a.ForgeSaveSecret(host, tok, func(persistent bool, err error) {
									if err != nil && !host.RememberToken {
										d.testing = false
										d.err = err.Error()
										a.NotifyForge()
										return
									}
									// If OS keychain is locked/unavailable, secretstore has already
									// kept the token in session memory: save host honestly as session-only.
									host.RememberToken = persistent
									finishSave(host)
								})
								return
							}
						}
						finishSave(host)
					})
				})
			})
		})
	})
}

func (a *App) openForgeCreatePRDialog(host store.ForgeHost, repo, sourceBranch, targetBranch string) {
	if targetBranch == "" {
		targetBranch = "main"
	}
	a.forge.prDlg = forgePRDlgState{
		open:         true,
		host:         host,
		repo:         repo,
		sourceBranch: sourceBranch,
		targetBranch: targetBranch,
	}
	a.NotifyForge()
}

func (a *App) openForgeEditPRDialog(host store.ForgeHost, repo string, pr forge.PullRequest) {
	a.forge.prDlg = forgePRDlgState{
		open:         true,
		editingNum:   pr.Number,
		host:         host,
		repo:         repo,
		title:        pr.Title,
		description:  pr.Description,
		sourceBranch: pr.SourceBranch,
		targetBranch: pr.TargetBranch,
		draft:        pr.Draft,
		labels:       strings.Join(pr.Labels, ", "),
		reviewers:    strings.Join(pr.Reviewers, ", "),
	}
	a.NotifyForge()
}

func (a *App) forgePRDialogView() {
	d := &a.forge.prDlg
	openSig := boundSignal(
		func() bool { a.readForge(); return d.open },
		func(v bool) { d.open = v; a.NotifyForge() },
	)

	dialogBase(openSig, func(backdrop, panel ui.Element) {
		styleDialogPanel(backdrop, panel, 560)

		title := locales.ForgeCreatePRTitle()
		if d.host.Kind == store.ForgeKindGitLab {
			title = locales.ForgeCreateMRTitle()
		}
		if d.editingNum > 0 {
			if d.host.Kind == store.ForgeKindGitLab {
				title = locales.ForgeEditMRTitle()
			} else {
				title = locales.ForgeEditPRTitle()
			}
		}
		subtitle := store.ForgeHostname(d.host.BaseURL) + " · " + d.repo

		titleSig := ui.NewSignal(d.title)
		srcSig := ui.NewSignal(d.sourceBranch)
		tgtSig := ui.NewSignal(d.targetBranch)
		descSig := ui.NewSignal(d.description)
		labelsSig := ui.NewSignal(d.labels)
		reviewersSig := ui.NewSignal(d.reviewers)
		draftSig := ui.NewSignal(d.draft)

		panel.Children(func() {
			ui.Column().Style(style.Width(style.Fill)).Children(func() {
				dialogHeader(title, subtitle, "forge-pr-dlg-close", func() {
					d.open = false
					a.NotifyForge()
				})

				ui.Column().Style(style.Width(style.Fill), style.Padding(16, dialogPadX), style.Gap(12)).Children(func() {
					ui.Column().Style(style.Width(style.Fill), style.Gap(5)).Children(func() {
						ui.Text(locales.ForgePRTitleLabel()).Style(style.FontSize(12), style.FontWeight(600), style.TextColor(style.Palette.Text))
						ui.TextInput(titleSig).Key("forge-pr-title").Style(style.Width(style.Fill), style.Height(controlHeight))
					})

					ui.Row().Style(style.Width(style.Fill), style.Gap(10)).Children(func() {
						if d.editingNum == 0 {
							ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(5)).Children(func() {
								ui.Text(locales.ForgeSourceBranchLabel()).Style(style.FontSize(12), style.FontWeight(600), style.TextColor(style.Palette.Text))
								ui.TextInput(srcSig).Placeholder("feat/my-branch").Key("forge-pr-src").Style(style.Width(style.Fill), style.Height(controlHeight))
							})
						}
						ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(5)).Children(func() {
							ui.Text(locales.ForgeTargetBranchLabel()).Style(style.FontSize(12), style.FontWeight(600), style.TextColor(style.Palette.Text))
							ui.TextInput(tgtSig).Placeholder("main").Key("forge-pr-tgt").Style(style.Width(style.Fill), style.Height(controlHeight))
						})
					})

					ui.Column().Style(style.Width(style.Fill), style.Gap(5)).Children(func() {
						ui.Text(locales.ForgePRDescLabel()).Style(style.FontSize(12), style.FontWeight(600), style.TextColor(style.Palette.Text))
						ui.TextArea(descSig).Key("forge-pr-desc").Style(style.Width(style.Fill), style.Height(140))
					})

					ui.Row().Style(style.Width(style.Fill), style.Gap(10)).Children(func() {
						ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(5)).Children(func() {
							ui.Text(locales.ForgeLabelsLabel()).Style(style.FontSize(12), style.FontWeight(600), style.TextColor(style.Palette.Text))
							ui.TextInput(labelsSig).Placeholder("bug, backend").Key("forge-pr-labels").Style(style.Width(style.Fill), style.Height(controlHeight))
						})
						if d.editingNum == 0 {
							ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(5)).Children(func() {
								ui.Text(locales.ForgeReviewersLabel()).Style(style.FontSize(12), style.FontWeight(600), style.TextColor(style.Palette.Text))
								ui.TextInput(reviewersSig).Placeholder("alice, bob").Key("forge-pr-reviewers").Style(style.Width(style.Fill), style.Height(controlHeight))
							})
						}
					})

					ui.Checkbox(draftSig, locales.ForgeDraftToggle()).Key("forge-pr-draft")

					ui.Show(func() bool {
						a.readForge()
						return d.err != ""
					}, func() {
						ui.Dynamic(func() {
							a.readForge()
							if d.err != "" {
								warningRow(d.err)
							}
						})
					})
				})

				dialogFooter(func() {
					ui.Box().Style(style.Grow(1), style.MinWidth(0))
					ui.Button(locales.Cancel()).Key("forge-pr-cancel").Style(style.Height(controlHeight)).OnClick(func() {
						d.open = false
						a.NotifyForge()
					})
					saveLbl := forgeNewPRLabel(d.host.Kind)
					if d.editingNum > 0 {
						saveLbl = locales.ForgeSaveHost()
					}
					ui.PrimaryButton(saveLbl).Key("forge-pr-submit").Style(style.Height(controlHeight)).Disabled(func() bool {
						a.readForge()
						return d.submitting
					}).OnClick(func() {
						d.title = titleSig.Peek()
						d.sourceBranch = srcSig.Peek()
						d.targetBranch = tgtSig.Peek()
						d.description = descSig.Peek()
						d.labels = labelsSig.Peek()
						d.reviewers = reviewersSig.Peek()
						d.draft = draftSig.Peek()
						if strings.TrimSpace(d.title) == "" {
							d.err = locales.ForgePRTitleLabel()
							a.NotifyForge()
							return
						}
						d.submitting = true
						d.err = ""
						a.NotifyForge()
						labels := splitCSV(d.labels)
						if d.editingNum > 0 && a.ForgeUpdatePR != nil {
							tt := strings.TrimSpace(d.title)
							desc := d.description
							tgt := strings.TrimSpace(d.targetBranch)
							draft := d.draft
							a.ForgeUpdatePR(d.host, d.repo, d.editingNum, forge.UpdatePRInput{
								Title:        &tt,
								Description:  &desc,
								TargetBranch: &tgt,
								Draft:        &draft,
								Labels:       labels,
								SetLabels:    true,
							}, func(_ forge.PullRequest, err error) {
								d.submitting = false
								if err != nil {
									d.err = err.Error()
									a.NotifyForge()
									return
								}
								d.open = false
								a.NotifyForge()
								a.refreshForgeRepo(d.host, d.repo)
							})
							return
						}
						if a.ForgeCreatePR != nil {
							if strings.TrimSpace(d.sourceBranch) == "" {
								d.submitting = false
								d.err = locales.ForgeSourceBranchLabel()
								a.NotifyForge()
								return
							}
							a.ForgeCreatePR(d.host, d.repo, forge.CreatePRInput{
								Title:        strings.TrimSpace(d.title),
								Description:  d.description,
								SourceBranch: strings.TrimSpace(d.sourceBranch),
								TargetBranch: strings.TrimSpace(d.targetBranch),
								Draft:        d.draft,
								Labels:       labels,
								Reviewers:    splitCSV(d.reviewers),
							}, func(created forge.PullRequest, err error) {
								d.submitting = false
								if err != nil {
									d.err = err.Error()
									a.NotifyForge()
									return
								}
								d.open = false
								a.forge.repo.selectedPR = created.Number
								a.NotifyForge()
								a.refreshForgeRepo(d.host, d.repo)
							})
						}
					})
				})
			})
		})
	})
}

func (a *App) openForgeConfirmPR(kind forgeConfirmKind, host store.ForgeHost, repo string, pr forge.PullRequest) {
	a.forge.confirm = forgeConfirmState{
		open:         true,
		kind:         kind,
		host:         host,
		repo:         repo,
		branch:       pr.SourceBranch + " → " + pr.TargetBranch,
		prNumber:     pr.Number,
		prTitle:      pr.Title,
		targetBranch: pr.TargetBranch,
		mergeMethod:  forge.MergeMethodSquash,
	}
	a.NotifyForge()
}

func (a *App) openForgeConfirmRetryJob(host store.ForgeHost, repo string, pipe forge.Pipeline, job forge.Job) {
	a.forge.confirm = forgeConfirmState{
		open:       true,
		kind:       forgeConfirmRetryJob,
		host:       host,
		repo:       repo,
		branch:     pipe.Ref,
		pipelineID: pipe.ID,
		jobID:      job.ID,
		jobName:    job.Name,
		jobStage:   job.Stage,
	}
	a.NotifyForge()
}

func (a *App) openForgeConfirmCancelPipeline(host store.ForgeHost, repo string, pipe forge.Pipeline) {
	a.forge.confirm = forgeConfirmState{
		open:       true,
		kind:       forgeConfirmCancelPipeline,
		host:       host,
		repo:       repo,
		branch:     pipe.Ref,
		pipelineID: pipe.ID,
	}
	a.NotifyForge()
}

func (a *App) openForgeConfirmManualJob(host store.ForgeHost, repo string, pipe forge.Pipeline, job forge.Job) {
	a.forge.confirm = forgeConfirmState{
		open:       true,
		kind:       forgeConfirmTriggerManual,
		host:       host,
		repo:       repo,
		branch:     pipe.Ref,
		pipelineID: pipe.ID,
		jobID:      job.ID,
		jobName:    job.Name,
		jobStage:   job.Stage,
		isProd:     forge.IsProductionJobName(job.Name, job.Stage),
	}
	a.NotifyForge()
}

func (a *App) openForgeConfirmDisconnect(host store.ForgeHost) {
	a.forge.confirm = forgeConfirmState{
		open: true,
		kind: forgeConfirmDisconnectHost,
		host: host,
	}
	a.NotifyForge()
}

func (a *App) forgeConfirmDialogView() {
	d := &a.forge.confirm
	openSig := boundSignal(
		func() bool { a.readForge(); return d.open },
		func(v bool) { d.open = v; a.NotifyForge() },
	)

	dialogBase(openSig, func(backdrop, panel ui.Element) {
		styleDialogPanel(backdrop, panel, 480)

		var body, cta string
		danger := false
		switch d.kind {
		case forgeConfirmApprove:
			body = locales.ForgeConfirmApproveBody(d.prNumber, d.prTitle)
			cta = locales.ForgeApprove()
		case forgeConfirmMerge:
			body = locales.ForgeConfirmMergeBody(d.prNumber, d.prTitle, d.targetBranch)
			cta = locales.ForgeMerge()
		case forgeConfirmClose:
			body = locales.ForgeConfirmCloseBody(d.prNumber, d.prTitle)
			cta = locales.ForgeClosePR()
			danger = true
		case forgeConfirmRetryJob:
			body = locales.ForgeConfirmRetryBody(d.jobName, strconv.FormatInt(d.pipelineID, 10))
			cta = locales.ForgeJobRetry()
		case forgeConfirmCancelPipeline:
			body = locales.ForgeConfirmCancelBody(strconv.FormatInt(d.pipelineID, 10), d.branch)
			cta = locales.ForgeCancelPipeline()
			danger = true
		case forgeConfirmTriggerManual:
			body = locales.ForgeConfirmManualBody(d.jobName, d.jobStage)
			cta = locales.ForgeJobTrigger()
			danger = d.isProd
		case forgeConfirmDisconnectHost:
			body = locales.ForgeConfirmDisconnectBody(d.host.DisplayName())
			cta = locales.ForgeRemoveHost()
			danger = true
		}

		initMergeIdx := 1
		switch d.mergeMethod {
		case forge.MergeMethodMerge:
			initMergeIdx = 0
		case forge.MergeMethodRebase:
			initMergeIdx = 2
		}
		mergeMethodSig := ui.NewSignal(initMergeIdx)
		delBranchSig := ui.NewSignal(d.deleteSourceBranch)

		panel.Children(func() {
			ui.Column().Style(style.Width(style.Fill)).Children(func() {
				titleColor := style.Palette.Text
				if danger {
					titleColor = pal.DangerText
				}
				dialogHeaderColored(locales.ForgeConfirmTitle(), "", titleColor, "forge-confirm-close", func() {
					d.open = false
					a.NotifyForge()
				})

				ui.Column().Style(style.Width(style.Fill), style.Padding(16, dialogPadX), style.Gap(12)).Children(func() {
					ui.Text(body).Style(style.FontSize(13), style.TextColor(style.Palette.Text))

					if d.repo != "" {
						target := locales.ForgeConfirmTarget(store.ForgeHostname(d.host.BaseURL), d.repo, d.branch)
						ui.Row().Style(style.Width(style.Fill), style.Padding(8, 10), style.Radius(8), style.Background(pal.Subtle), style.BorderWidth(1), style.BorderColor(pal.Line)).Children(func() {
							ui.Text(target).Style(style.Font(FontMono), style.FontSize(11.5), style.TextColor(style.Palette.TextMuted))
						})
					}

					if d.isProd {
						warningRow(locales.ForgeConfirmProdWarning())
					}

					if d.kind == forgeConfirmMerge {
						ui.Column().Style(style.Width(style.Fill), style.Gap(6)).Children(func() {
							ui.Text(locales.ForgeMergeMethodLabel()).Style(style.FontSize(12), style.FontWeight(600), style.TextColor(style.Palette.Text))
							segments("forge-merge-method", mergeMethodSig, []segment{
								{"Merge", ""},
								{"Squash", ""},
								{"Rebase", ""},
							})
							ui.Checkbox(delBranchSig, locales.ForgeMergeDeleteBranch()).Key("forge-merge-del-branch")
						})
					}

					ui.Show(func() bool {
						a.readForge()
						return d.err != ""
					}, func() {
						ui.Dynamic(func() {
							a.readForge()
							if d.err != "" {
								warningRow(d.err)
							}
						})
					})
				})

				dialogFooter(func() {
					ui.Box().Style(style.Grow(1), style.MinWidth(0))
					ui.Button(locales.Cancel()).Key("forge-confirm-cancel").Style(style.Height(controlHeight)).OnClick(func() {
						d.open = false
						a.NotifyForge()
					})
					confirmBtn := ui.PrimaryButton(cta).Key("forge-confirm-ok").Style(style.Height(controlHeight)).Disabled(func() bool {
						a.readForge()
						return d.busy
					})
					if danger {
						confirmBtn.Style(style.Background(style.Palette.Danger))
					}
					confirmBtn.OnClick(func() {
						switch mergeMethodSig.Peek() {
						case 0:
							d.mergeMethod = forge.MergeMethodMerge
						case 2:
							d.mergeMethod = forge.MergeMethodRebase
						default:
							d.mergeMethod = forge.MergeMethodSquash
						}
						d.deleteSourceBranch = delBranchSig.Peek()
						a.executeForgeConfirmedAction()
					})
				})
			})
		})
	})
}

func (a *App) executeForgeConfirmedAction() {
	d := &a.forge.confirm
	finish := func(err error) {
		d.busy = false
		if err != nil {
			d.err = err.Error()
			a.NotifyForge()
			return
		}
		d.open = false
		if d.kind == forgeConfirmApprove || d.kind == forgeConfirmMerge || d.kind == forgeConfirmClose {
			a.forge.inboxLoadedID = ""
		}
		a.NotifyForge()
		a.refreshForgeRepo(d.host, d.repo)
	}

	switch d.kind {
	case forgeConfirmDisconnectHost:
		if a.ForgeDeleteSecret != nil {
			a.ForgeDeleteSecret(d.host)
		}
		a.ForgeHosts = store.DeleteForgeHost(a.ForgeHosts, d.host.ID)
		a.savePreferences()
		d.open = false
		a.NotifyForge()
	case forgeConfirmApprove:
		if a.ForgeApprovePR == nil {
			return
		}
		d.busy = true
		a.NotifyForge()
		a.ForgeApprovePR(d.host, d.repo, d.prNumber, finish)
	case forgeConfirmMerge:
		if a.ForgeMergePR == nil {
			return
		}
		d.busy = true
		a.NotifyForge()
		a.ForgeMergePR(d.host, d.repo, d.prNumber, forge.MergePRInput{
			Method:             d.mergeMethod,
			DeleteSourceBranch: d.deleteSourceBranch,
		}, finish)
	case forgeConfirmClose:
		if a.ForgeClosePR == nil {
			return
		}
		d.busy = true
		a.NotifyForge()
		a.ForgeClosePR(d.host, d.repo, d.prNumber, finish)
	case forgeConfirmRetryJob:
		if a.ForgeRetryJob == nil {
			return
		}
		d.busy = true
		a.NotifyForge()
		a.ForgeRetryJob(d.host, d.repo, d.jobID, finish)
	case forgeConfirmCancelPipeline:
		if a.ForgeCancelPipeline == nil {
			return
		}
		d.busy = true
		a.NotifyForge()
		a.ForgeCancelPipeline(d.host, d.repo, d.pipelineID, finish)
	case forgeConfirmTriggerManual:
		if a.ForgeTriggerManualJob == nil {
			return
		}
		d.busy = true
		a.NotifyForge()
		a.ForgeTriggerManualJob(d.host, d.repo, d.jobID, finish)
	}
}

func splitCSV(raw string) []string {
	var out []string
	for part := range strings.SplitSeq(raw, ",") {
		if s := strings.TrimSpace(part); s != "" {
			out = append(out, s)
		}
	}
	return out
}

func forgeRepoBannerTitle(host store.ForgeHost, pr forge.PullRequest) string {
	return fmt.Sprintf("%s%d  %s", forgePRPrefix(host.Kind), pr.Number, pr.Title)
}
