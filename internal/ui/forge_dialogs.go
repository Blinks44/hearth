package ui

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/forge"
	"github.com/Blinks44/hearth/internal/store"
	"github.com/Blinks44/hearth/locales"
)

func (a *App) forgeDialogsView(c *ui.Context) {
	a.forgeHostDialogView(c)
	a.forgePRDialogView(c)
	a.forgeConfirmDialogView(c)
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
}

func (a *App) forgeHostDialogView(c *ui.Context) {
	d := &a.forge.hostDlg
	if !d.open {
		return
	}
	t := c.Theme()

	title := locales.ForgeDialogConnectTitle()
	if d.editingID != "" {
		title = locales.ForgeDialogEditTitle()
	}

	buildDraftHost := func() store.ForgeHost {
		id := d.editingID
		normURL := store.NormalizeForgeBaseURL(d.kind, d.baseURL)
		if id == "" {
			id = d.kind + "-" + sanitizeForgeID(store.ForgeHostname(normURL))
		}
		var pinned []string
		if existing, ok := store.FindForgeHost(a.ForgeHosts, id); ok {
			pinned = existing.PinnedRepos
		}
		return store.ForgeHost{
			ID:            id,
			Kind:          d.kind,
			Name:          strings.TrimSpace(d.name),
			BaseURL:       normURL,
			Username:      strings.TrimSpace(d.username),
			AuthMode:      d.authMode,
			RememberToken: d.remember && a.hasKeychain(),
			TLSCAPath:     strings.TrimSpace(d.caPath),
			PinnedRepos:   pinned,
		}
	}

	dialogBase(c, &d.open, func(backdrop, panel ui.Element) {
		styleDialogPanel(backdrop, panel, t, 540)
		panel.Children(func() {
			ui.Column(c).FillWidth().Children(func() {
				dialogHeader(c, title, locales.ForgeTokensNote(), "forge-host-dlg-close", func() { d.open = false })

				ui.Column(c).FillWidth().Padding(16, dialogPadX).Gap(12).Children(func() {
					// Row 1: Provider + Auth mode side-by-side.
					ui.Row(c).FillWidth().Gap(12).AlignItems(ui.Start).Children(func() {
						ui.Column(c).Shrink(0).Gap(5).Children(func() {
							ui.Text(c, locales.ForgeProviderLabel()).FontSize(12).FontWeight(600).TextColor(t.Text)
							provIdx := 0
							if d.kind == store.ForgeKindGitLab {
								provIdx = 1
							}
							prevProv := provIdx
							segments(c, "forge-dlg-provider", &provIdx, []segment{
								{"GitHub", ""},
								{"GitLab", ""},
							})
							if provIdx != prevProv {
								if provIdx == 1 {
									d.kind = store.ForgeKindGitLab
									if d.baseURL == "" || d.baseURL == "https://github.com" {
										d.baseURL = "https://gitlab.com"
									}
									if d.authMode == store.ForgeAuthGH {
										d.authMode = store.ForgeAuthGLab
									}
								} else {
									d.kind = store.ForgeKindGitHub
									if d.baseURL == "" || d.baseURL == "https://gitlab.com" {
										d.baseURL = "https://github.com"
									}
									if d.authMode == store.ForgeAuthGLab {
										d.authMode = store.ForgeAuthGH
									}
								}
								d.testOK = ""
								d.err = ""
							}
						})

						ui.Column(c).Grow(1).MinWidth(0).Gap(5).Children(func() {
							ui.Text(c, locales.ForgeAuthModeLabel()).FontSize(12).FontWeight(600).TextColor(t.Text)
							cliMode := store.ForgeAuthGH
							cliLbl := locales.ForgeAuthGH()
							if d.kind == store.ForgeKindGitLab {
								cliMode = store.ForgeAuthGLab
								cliLbl = locales.ForgeAuthGLab()
							}
							authIdx := 0
							if d.authMode == cliMode {
								authIdx = 1
							}
							prevAuth := authIdx
							segments(c, "forge-dlg-auth", &authIdx, []segment{
								{locales.ForgeAuthModeToken(), ""},
								{cliLbl, ""},
							})
							if authIdx != prevAuth {
								if authIdx == 1 {
									d.authMode = cliMode
								} else {
									d.authMode = store.ForgeAuthToken
								}
								d.testOK = ""
								d.err = ""
							}
						})
					})

					// Row 2: Host URL + Optional display name side-by-side.
					ui.Row(c).FillWidth().Gap(10).Children(func() {
						ui.Column(c).Grow(3).MinWidth(0).Gap(5).Children(func() {
							ui.Text(c, locales.ForgeHostURLLabel()).FontSize(12).FontWeight(600).TextColor(t.Text)
							ph := "https://github.com"
							if d.kind == store.ForgeKindGitLab {
								ph = "https://gitlab.company.ru"
							}
							ui.TextInput(c.Key("forge-dlg-url"), &d.baseURL).Placeholder(ph).FillWidth().Height(controlHeight)
						})
						ui.Column(c).Grow(2).MinWidth(0).Gap(5).Children(func() {
							ui.Text(c, locales.ForgeHostNameLabel()).FontSize(12).FontWeight(600).TextColor(t.Text)
							ui.TextInput(c.Key("forge-dlg-name"), &d.name).Placeholder("Company GitLab").FillWidth().Height(controlHeight)
						})
					})

					if d.authMode == store.ForgeAuthToken {
						ui.Column(c).FillWidth().Gap(6).Children(func() {
							ui.Text(c, locales.ForgeTokenLabel()).FontSize(12).FontWeight(600).TextColor(t.Text)
							ph := locales.ForgeTokenPlaceholder()
							if d.editingID != "" {
								ph = locales.ForgeTokenKeepPlaceholder()
							}
							ui.TextInput(c.Key("forge-dlg-token"), &d.token).Password().Placeholder(ph).FillWidth().Height(controlHeight)
							if a.hasKeychain() {
								ui.Checkbox(c.Key("forge-dlg-remember"), &d.remember, locales.ForgeRememberToken())
							} else {
								ui.Text(c, locales.ForgeSessionOnlyNote()).FontSize(11).TextColor(t.TextMuted)
							}
						})
					}

					// Collapsible corporate CA PEM section (expanded if toggled or already set).
					caExpanded := d.showCA || strings.TrimSpace(d.caPath) != ""
					if !caExpanded {
						toggle := ui.ButtonBase(c.Key("forge-dlg-ca-toggle")).Row().Gap(6).Padding(4, 2).Radius(6).
							AlignItems(ui.Center).Label(locales.ForgeCAPathLabel()).OnClick(func() { d.showCA = true })
						toggle.Children(func() {
							ui.Icon(c, Icon("chevron-right")).Size(13, 13).TextColor(t.TextMuted)
							ui.Text(c, locales.ForgeCAPathLabel()).FontSize(12).TextColor(t.TextMuted)
						})
					} else {
						ui.Column(c).FillWidth().Gap(5).Children(func() {
							toggle := ui.ButtonBase(c.Key("forge-dlg-ca-toggle")).Row().Gap(6).Padding(2, 0).Radius(6).
								AlignItems(ui.Center).Label(locales.ForgeCAPathLabel()).OnClick(func() { d.showCA = false })
							toggle.Children(func() {
								ui.Icon(c, Icon("chevron-down")).Size(13, 13).TextColor(t.TextMuted)
								ui.Text(c, locales.ForgeCAPathLabel()).FontSize(12).FontWeight(600).TextColor(t.Text)
							})
							ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
								ui.TextInput(c.Key("forge-dlg-ca"), &d.caPath).Placeholder("/path/to/corp-ca.pem").Grow(1).MinWidth(0).Height(controlHeight)
								if a.ForgePickCAFile != nil {
									ui.Button(c.Key("forge-dlg-pick-ca"), locales.ForgePickFile()).Height(controlHeight).Shrink(0).OnClick(func() {
										a.ForgePickCAFile(func(path string) { d.caPath = path })
									})
								}
							})
						})
					}

					if d.testOK != "" {
						infoBanner(c, d.testOK, nil)
					}
					if d.err != "" {
						warningRow(c, d.err)
					}
				})

				dialogFooter(c, func() {
					if a.ForgeTestHost != nil {
						testLbl := locales.ForgeTestConnection()
						if d.testing {
							testLbl = locales.ForgeTesting()
						}
						ui.Button(c.Key("forge-dlg-test"), testLbl).Height(controlHeight).Disabled(d.testing).OnClick(func() {
							d.testing = true
							d.err = ""
							d.testOK = ""
							draft := buildDraftHost()
							a.ForgeTestHost(draft, strings.TrimSpace(d.token), func(u forge.User, err error) {
								d.testing = false
								if err != nil {
									d.err = err.Error()
									return
								}
								d.username = u.Username
								d.testOK = locales.ForgeTestOK(u.Username)
							})
						})
					}
					ui.Box(c).Grow(1).MinWidth(0)
					ui.Button(c.Key("forge-dlg-cancel"), locales.Cancel()).Height(controlHeight).OnClick(func() {
						d.open = false
					})
					ui.PrimaryButton(c.Key("forge-dlg-save"), locales.ForgeSaveHost()).Height(controlHeight).Disabled(d.testing).OnClick(func() {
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
						}
						if host.AuthMode == store.ForgeAuthToken {
							tok := strings.TrimSpace(d.token)
							if tok == "" && d.editingID == "" {
								d.err = locales.ForgeTokenLabel()
								return
							}
							if tok != "" && a.ForgeSaveSecret != nil {
								d.testing = true
								d.err = ""
								a.ForgeSaveSecret(host, tok, func(persistent bool, err error) {
									if err != nil && !host.RememberToken {
										d.testing = false
										d.err = err.Error()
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
}

func (a *App) forgePRDialogView(c *ui.Context) {
	d := &a.forge.prDlg
	if !d.open {
		return
	}
	t := c.Theme()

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

	dialogBase(c, &d.open, func(backdrop, panel ui.Element) {
		styleDialogPanel(backdrop, panel, t, 560)
		panel.Children(func() {
			ui.Column(c).FillWidth().Children(func() {
				dialogHeader(c, title, subtitle, "forge-pr-dlg-close", func() { d.open = false })

				ui.Column(c).FillWidth().Padding(16, dialogPadX).Gap(12).Children(func() {
					ui.Column(c).FillWidth().Gap(5).Children(func() {
						ui.Text(c, locales.ForgePRTitleLabel()).FontSize(12).FontWeight(600).TextColor(t.Text)
						ui.TextInput(c.Key("forge-pr-title"), &d.title).FillWidth().Height(controlHeight)
					})

					ui.Row(c).FillWidth().Gap(10).Children(func() {
						if d.editingNum == 0 {
							ui.Column(c).Grow(1).MinWidth(0).Gap(5).Children(func() {
								ui.Text(c, locales.ForgeSourceBranchLabel()).FontSize(12).FontWeight(600).TextColor(t.Text)
								ui.TextInput(c.Key("forge-pr-src"), &d.sourceBranch).Placeholder("feat/my-branch").FillWidth().Height(controlHeight)
							})
						}
						ui.Column(c).Grow(1).MinWidth(0).Gap(5).Children(func() {
							ui.Text(c, locales.ForgeTargetBranchLabel()).FontSize(12).FontWeight(600).TextColor(t.Text)
							ui.TextInput(c.Key("forge-pr-tgt"), &d.targetBranch).Placeholder("main").FillWidth().Height(controlHeight)
						})
					})

					ui.Column(c).FillWidth().Gap(5).Children(func() {
						ui.Text(c, locales.ForgePRDescLabel()).FontSize(12).FontWeight(600).TextColor(t.Text)
						ui.TextArea(c.Key("forge-pr-desc"), &d.description).FillWidth().Height(140)
					})

					ui.Row(c).FillWidth().Gap(10).Children(func() {
						ui.Column(c).Grow(1).MinWidth(0).Gap(5).Children(func() {
							ui.Text(c, locales.ForgeLabelsLabel()).FontSize(12).FontWeight(600).TextColor(t.Text)
							ui.TextInput(c.Key("forge-pr-labels"), &d.labels).Placeholder("bug, backend").FillWidth().Height(controlHeight)
						})
						if d.editingNum == 0 {
							ui.Column(c).Grow(1).MinWidth(0).Gap(5).Children(func() {
								ui.Text(c, locales.ForgeReviewersLabel()).FontSize(12).FontWeight(600).TextColor(t.Text)
								ui.TextInput(c.Key("forge-pr-reviewers"), &d.reviewers).Placeholder("alice, bob").FillWidth().Height(controlHeight)
							})
						}
					})

					ui.Checkbox(c.Key("forge-pr-draft"), &d.draft, locales.ForgeDraftToggle())

					if d.err != "" {
						warningRow(c, d.err)
					}
				})

				dialogFooter(c, func() {
					ui.Box(c).Grow(1).MinWidth(0)
					ui.Button(c.Key("forge-pr-cancel"), locales.Cancel()).Height(controlHeight).OnClick(func() {
						d.open = false
					})
					saveLbl := forgeNewPRLabel(d.host.Kind)
					if d.editingNum > 0 {
						saveLbl = locales.ForgeSaveHost()
					}
					ui.PrimaryButton(c.Key("forge-pr-submit"), saveLbl).Height(controlHeight).Disabled(d.submitting).OnClick(func() {
						if strings.TrimSpace(d.title) == "" {
							d.err = locales.ForgePRTitleLabel()
							return
						}
						d.submitting = true
						d.err = ""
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
									return
								}
								d.open = false
								a.refreshForgeRepo(d.host, d.repo)
							})
							return
						}
						if a.ForgeCreatePR != nil {
							if strings.TrimSpace(d.sourceBranch) == "" {
								d.submitting = false
								d.err = locales.ForgeSourceBranchLabel()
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
									return
								}
								d.open = false
								a.forge.repo.selectedPR = created.Number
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
}

func (a *App) openForgeConfirmDisconnect(host store.ForgeHost) {
	a.forge.confirm = forgeConfirmState{
		open: true,
		kind: forgeConfirmDisconnectHost,
		host: host,
	}
}

func (a *App) forgeConfirmDialogView(c *ui.Context) {
	d := &a.forge.confirm
	if !d.open {
		return
	}
	t := c.Theme()
	pal := Colors(t)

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

	dialogBase(c, &d.open, func(backdrop, panel ui.Element) {
		styleDialogPanel(backdrop, panel, t, 480)
		panel.Children(func() {
			ui.Column(c).FillWidth().Children(func() {
				titleColor := t.Text
				if danger {
					titleColor = pal.DangerText
				}
				dialogHeaderColored(c, locales.ForgeConfirmTitle(), "", titleColor, "forge-confirm-close", func() { d.open = false })

				ui.Column(c).FillWidth().Padding(16, dialogPadX).Gap(12).Children(func() {
					ui.Text(c, body).FontSize(13).TextColor(t.Text).Wrap()

					if d.repo != "" {
						target := locales.ForgeConfirmTarget(store.ForgeHostname(d.host.BaseURL), d.repo, d.branch)
						ui.Row(c).FillWidth().Padding(8, 10).Radius(8).Background(pal.Subtle).
							BorderWidth(1).BorderColor(pal.Line).Children(func() {
							ui.Text(c, target).Font(FontMono).FontSize(11.5).TextColor(t.TextMuted).Wrap()
						})
					}

					if d.isProd {
						warningRow(c, locales.ForgeConfirmProdWarning())
					}

					if d.kind == forgeConfirmMerge {
						ui.Column(c).FillWidth().Gap(6).Children(func() {
							ui.Text(c, locales.ForgeMergeMethodLabel()).FontSize(12).FontWeight(600).TextColor(t.Text)
							mIdx := 1
							switch d.mergeMethod {
							case forge.MergeMethodMerge:
								mIdx = 0
							case forge.MergeMethodSquash:
								mIdx = 1
							case forge.MergeMethodRebase:
								mIdx = 2
							}
							segments(c, "forge-merge-method", &mIdx, []segment{
								{"Merge", ""},
								{"Squash", ""},
								{"Rebase", ""},
							})
							switch mIdx {
							case 0:
								d.mergeMethod = forge.MergeMethodMerge
							case 2:
								d.mergeMethod = forge.MergeMethodRebase
							default:
								d.mergeMethod = forge.MergeMethodSquash
							}
							ui.Checkbox(c.Key("forge-merge-del-branch"), &d.deleteSourceBranch, locales.ForgeMergeDeleteBranch())
						})
					}

					if d.err != "" {
						warningRow(c, d.err)
					}
				})

				dialogFooter(c, func() {
					ui.Box(c).Grow(1).MinWidth(0)
					ui.Button(c.Key("forge-confirm-cancel"), locales.Cancel()).Height(controlHeight).OnClick(func() {
						d.open = false
					})
					confirmBtn := ui.PrimaryButton(c.Key("forge-confirm-ok"), cta).Height(controlHeight).Disabled(d.busy)
					if danger {
						confirmBtn.Background(t.Danger)
					}
					confirmBtn.OnClick(func() {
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
			return
		}
		d.open = false
		if d.kind == forgeConfirmApprove || d.kind == forgeConfirmMerge || d.kind == forgeConfirmClose {
			a.forge.inboxLoadedID = ""
		}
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
	case forgeConfirmApprove:
		if a.ForgeApprovePR == nil {
			return
		}
		d.busy = true
		a.ForgeApprovePR(d.host, d.repo, d.prNumber, finish)
	case forgeConfirmMerge:
		if a.ForgeMergePR == nil {
			return
		}
		d.busy = true
		a.ForgeMergePR(d.host, d.repo, d.prNumber, forge.MergePRInput{
			Method:             d.mergeMethod,
			DeleteSourceBranch: d.deleteSourceBranch,
		}, finish)
	case forgeConfirmClose:
		if a.ForgeClosePR == nil {
			return
		}
		d.busy = true
		a.ForgeClosePR(d.host, d.repo, d.prNumber, finish)
	case forgeConfirmRetryJob:
		if a.ForgeRetryJob == nil {
			return
		}
		d.busy = true
		a.ForgeRetryJob(d.host, d.repo, d.jobID, finish)
	case forgeConfirmCancelPipeline:
		if a.ForgeCancelPipeline == nil {
			return
		}
		d.busy = true
		a.ForgeCancelPipeline(d.host, d.repo, d.pipelineID, finish)
	case forgeConfirmTriggerManual:
		if a.ForgeTriggerManualJob == nil {
			return
		}
		d.busy = true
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
