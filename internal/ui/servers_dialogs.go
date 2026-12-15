package ui

import (
	"errors"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/sshhost"
	"github.com/Blinks44/hearth/internal/store"
	"github.com/Blinks44/hearth/locales"
)

func (a *App) serversDialogsView() {
	a.serverEditDialogView()
	a.serverQuickConnectDialogView()
	a.serverTrustHostDialogView()
}

func (a *App) openServerDialog(existing *store.ServerProfile) {
	d := &a.servers.dlg
	*d = serverDlgState{
		open:     true,
		port:     "22",
		authMode: store.ServerAuthKey,
		env:      store.ServerEnvPersonal,
		remember: a.KeychainAvailable != nil && a.KeychainAvailable(),
	}
	if existing != nil {
		d.editingID = existing.ID
		d.name = existing.Name
		d.sshAlias = existing.SSHAlias
		d.host = existing.Host
		if existing.Port > 0 {
			d.port = strconv.Itoa(existing.Port)
		}
		d.user = existing.User
		d.authMode = existing.NormalizedAuthMode()
		d.keyPath = existing.KeyPath
		d.proxyJump = existing.ProxyJump
		d.proxyCommand = existing.ProxyCommand
		d.env = existing.NormalizedEnv()
		d.projectDir = existing.ProjectDir
		d.notes = existing.Notes
		d.remember = existing.RememberSecret || (a.KeychainAvailable != nil && a.KeychainAvailable())
		d.advancedOpen = existing.ProxyJump != "" || existing.ProxyCommand != "" || existing.ProjectDir != "" || existing.Notes != ""
		if existing.ID != "" && a.HasServerSecret != nil {
			d.hasSavedSecret = a.HasServerSecret(existing.ID)
		}
	}
	a.NotifyServers()
}

func (a *App) openQuickConnectDialog() {
	a.servers.quick = quickConnectDlgState{
		open:     true,
		authMode: store.ServerAuthKey,
	}
	a.NotifyServers()
}

func (a *App) serverEditDialogView() {
	d := &a.servers.dlg
	openSig := boundSignal(
		func() bool { a.readServers(); return d.open },
		func(v bool) { d.open = v; a.NotifyServers() },
	)

	dialogBase(openSig, func(backdrop, panel ui.Element) {
		styleDialogPanel(backdrop, panel, 580)

		title := locales.ServersDlgAddTitle()
		if d.editingID != "" {
			title = locales.ServersDlgEditTitle()
		}

		advSig := ui.NewSignal(d.advancedOpen)
		nameSig := ui.NewSignal(d.name)
		hostSig := ui.NewSignal(d.host)
		portSig := ui.NewSignal(d.port)
		userSig := ui.NewSignal(d.user)
		initEnv := 0
		switch d.env {
		case store.ServerEnvWork:
			initEnv = 1
		case store.ServerEnvProd:
			initEnv = 2
		}
		envSig := ui.NewSignal(initEnv)
		initAuth := 0
		if d.authMode == store.ServerAuthPassword {
			initAuth = 1
		}
		authSig := ui.NewSignal(initAuth)
		keySig := ui.NewSignal(d.keyPath)
		phraseSig := ui.NewSignal(d.passphrase)
		passSig := ui.NewSignal(d.password)
		jumpSig := ui.NewSignal(d.proxyJump)
		pcmdSig := ui.NewSignal(d.proxyCommand)
		notesSig := ui.NewSignal(d.notes)
		rememberSig := ui.NewSignal(d.remember)
		writeCfgSig := ui.NewSignal(d.writeSSHConfig)

		projDirs := []string{""}
		projLabels := []string{locales.ServersDlgProjectNone()}
		initProjLabel := projLabels[0]
		for _, pr := range a.Projects {
			lbl := filepath.Base(pr.Dir)
			projDirs = append(projDirs, pr.Dir)
			projLabels = append(projLabels, lbl)
			if pr.Dir == d.projectDir {
				initProjLabel = lbl
			}
		}
		projSig := ui.NewSignal(initProjLabel)

		buildProfile := func() (store.ServerProfile, string, string, string) {
			host := strings.TrimSpace(hostSig.Peek())
			if host == "" {
				return store.ServerProfile{}, "", "", locales.ServersDlgHost()
			}
			port := 22
			if ps := strings.TrimSpace(portSig.Peek()); ps != "" {
				n, err := strconv.Atoi(ps)
				if err != nil || n <= 0 || n > 65535 {
					return store.ServerProfile{}, "", "", locales.ServersDlgPort()
				}
				port = n
			}
			env := store.ServerEnvPersonal
			switch envSig.Peek() {
			case 1:
				env = store.ServerEnvWork
			case 2:
				env = store.ServerEnvProd
			}
			authMode := store.ServerAuthKey
			if authSig.Peek() == 1 {
				authMode = store.ServerAuthPassword
			}
			projDir := ""
			if idx := slices.Index(projLabels, projSig.Peek()); idx >= 0 && idx < len(projDirs) {
				projDir = projDirs[idx]
			}
			name := strings.TrimSpace(nameSig.Peek())
			if name == "" {
				name = host
			}
			prof := store.ServerProfile{
				ID:             d.editingID,
				Name:           name,
				SSHAlias:       strings.TrimSpace(d.sshAlias),
				Host:           host,
				Port:           port,
				User:           strings.TrimSpace(userSig.Peek()),
				AuthMode:       authMode,
				KeyPath:        strings.TrimSpace(keySig.Peek()),
				ProxyJump:      strings.TrimSpace(jumpSig.Peek()),
				ProxyCommand:   strings.TrimSpace(pcmdSig.Peek()),
				Env:            env,
				ReadOnly:       env == store.ServerEnvProd,
				ProjectDir:     projDir,
				Notes:          strings.TrimSpace(notesSig.Peek()),
				RememberSecret: rememberSig.Peek(),
			}
			return prof, passSig.Peek(), phraseSig.Peek(), ""
		}

		dialogHeader(title, locales.ServersDlgSub(), "srv-dlg-close", func() {
			d.open = false
			a.NotifyServers()
		})

		ui.ScrollView().Style(style.MaxHeight(480)).Children(func() {
			ui.Column().Style(style.Padding(16, dialogPadX), style.Gap(12)).Children(func() {
				// Name + Environment row
				ui.Row().Style(style.Gap(10), style.Align(style.End)).Children(func() {
					ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(4)).Children(func() {
						ui.Text(locales.ServersDlgName()).Style(style.FontSize(11.5), style.FontWeight(600), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
						ui.TextInput(nameSig).Placeholder("staging-api").Key("srv-dlg-name").Style(style.Height(controlHeight))
					})
					ui.Column().Style(style.NoShrink(true), style.Gap(4)).Children(func() {
						ui.Text(locales.ServersDlgEnv()).Style(style.FontSize(11.5), style.FontWeight(600), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
						segments("srv-dlg-env", envSig, []segment{
							{locales.ServersEnvPersonal(), ""},
							{locales.ServersEnvWork(), ""},
							{locales.ServersEnvProd(), ""},
						})
					})
				})

				// Host + Port + User
				ui.Row().Style(style.Gap(10), style.Align(style.End)).Children(func() {
					ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(4)).Children(func() {
						ui.Text(locales.ServersDlgHost()).Style(style.FontSize(11.5), style.FontWeight(600), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
						ui.TextInput(hostSig).Placeholder("195.201.48.12").Key("srv-dlg-host").Style(style.Height(controlHeight), style.Font(FontMono))
					})
					ui.Column().Style(style.Width(78), style.NoShrink(true), style.Gap(4)).Children(func() {
						ui.Text(locales.ServersDlgPort()).Style(style.FontSize(11.5), style.FontWeight(600), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
						ui.TextInput(portSig).Placeholder("22").Key("srv-dlg-port").Style(style.Height(controlHeight), style.Font(FontMono))
					})
					ui.Column().Style(style.Width(140), style.NoShrink(true), style.Gap(4)).Children(func() {
						ui.Text(locales.ServersDlgUser()).Style(style.FontSize(11.5), style.FontWeight(600), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
						ui.TextInput(userSig).Placeholder("ubuntu").Key("srv-dlg-user").Style(style.Height(controlHeight), style.Font(FontMono))
					})
				})

				// Authentication mode
				keyTabLbl, _, _ := strings.Cut(locales.ServersDlgAuthKey(), " / ")
				ui.Column().Style(style.Gap(4)).Children(func() {
					ui.Text(locales.ServersDlgAuth()).Style(style.FontSize(11.5), style.FontWeight(600), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
					segments("srv-dlg-auth", authSig, []segment{
						{keyTabLbl, ""},
						{locales.ServersDlgPassword(), ""},
					})
				})

				ui.Show(func() bool { return authSig.Get() == 0 }, func() {
					ui.Row().Style(style.Gap(10), style.Align(style.End)).Children(func() {
						ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(4)).Children(func() {
							ui.Text(locales.ServersDlgKeyPath()).Style(style.FontSize(11.5), style.FontWeight(600), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
							ui.TextInput(keySig).Placeholder(locales.ServersDlgKeyAutoPlaceholder()).Key("srv-dlg-key").Style(style.Height(controlHeight), style.Font(FontMono))
						})
						ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(4)).Children(func() {
							ui.Text(locales.ServersDlgPassphrase()).Style(style.FontSize(11.5), style.FontWeight(600), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
							ui.TextInput(phraseSig).Password(true).Placeholder("••••••••").Key("srv-dlg-phrase").Style(style.Height(controlHeight))
						})
					})
				}, func() {
					ui.Column().Style(style.Gap(4)).Children(func() {
						ui.Text(locales.ServersDlgPassword()).Style(style.FontSize(11.5), style.FontWeight(600), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
						ph := "••••••••"
						if d.hasSavedSecret {
							ph = locales.ServersDlgPasswordSaved()
						}
						ui.TextInput(passSig).Password(true).Placeholder(ph).Key("srv-dlg-pass").Style(style.Height(controlHeight))
					})
				})

				// Keychain remember checkbox
				keychainAvail := a.KeychainAvailable != nil && a.KeychainAvailable()
				remLabel := locales.ServersDlgRemember()
				if !keychainAvail {
					remLabel = locales.ServersDlgRememberSession()
				}
				ui.Checkbox(rememberSig, remLabel).Key("srv-dlg-remember")

				// Collapsible Advanced section (ProxyJump, ProxyCommand, Project link, Notes, ~/.ssh/config)
				ui.Box().Style(style.BorderWidth(1, 0, 0, 0), style.BorderColor(pal.Line), style.Padding(8, 0, 0, 0)).Children(func() {
					ui.ButtonBase().Key("srv-dlg-adv-toggle").
						Label(locales.ServersDlgAdvanced()).
						Style(
							style.Width(style.Fill), style.Direction(style.Horizontal), style.Gap(6),
							style.Align(style.Center), style.Justify(style.Start),
							style.Padding(6, 8), style.Radius(8),
							style.Hover(style.Background(pal.RowHover)), colorFade,
						).
						OnClick(func() {
							next := !advSig.Peek()
							advSig.Set(next)
							d.advancedOpen = next
						}).
						Children(func() {
							ui.DynamicOn(advSig.Get, func(open bool) {
								ic := "chevron-right"
								if open {
									ic = "chevron-down"
								}
								ui.Icon(Icon(ic)).Style(style.Width(14), style.Height(14), style.TextColor(style.Palette.TextMuted))
							})
							ui.Text(locales.ServersDlgAdvanced()).Style(style.FontSize(12), style.FontWeight(600), style.TextColor(style.Palette.TextMuted))
						})
				})

				ui.Show(advSig.Get, func() {
					ui.Column().Style(style.Gap(10)).Children(func() {
						// ProxyJump + ProxyCommand
						ui.Row().Style(style.Gap(10), style.Align(style.End)).Children(func() {
							ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(4)).Children(func() {
								ui.Text(locales.ServersDlgProxyJump()).Style(style.FontSize(11.5), style.FontWeight(600), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
								ui.TextInput(jumpSig).Placeholder("bastion-corp").Key("srv-dlg-jump").Style(style.Height(controlHeight), style.Font(FontMono))
							})
							ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(4)).Children(func() {
								ui.Text(locales.ServersDlgProxyCmd()).Style(style.FontSize(11.5), style.FontWeight(600), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
								ui.TextInput(pcmdSig).Placeholder("cloudflared access ssh --hostname %h").Key("srv-dlg-pcmd").Style(style.Height(controlHeight), style.Font(FontMono))
							})
						})

						// Project link + Notes (both single-line labels, aligned to bottom)
						ui.Row().Style(style.Gap(10), style.Align(style.End)).Children(func() {
							if len(projLabels) > 1 {
								ui.Column().Style(style.Width(200), style.NoShrink(true), style.Gap(4)).Children(func() {
									ui.Text(locales.ServersDlgProject()).Style(style.FontSize(11.5), style.FontWeight(600), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
									styledSelect(projSig, projLabels).Key("srv-dlg-proj")
								})
							}
							ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(4)).Children(func() {
								ui.Text(locales.ServersDlgNotes()).Style(style.FontSize(11.5), style.FontWeight(600), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
								ui.TextInput(notesSig).Key("srv-dlg-notes").Style(style.Height(controlHeight))
							})
						})

						ui.Checkbox(writeCfgSig, locales.ServersDlgWriteConfig()).Key("srv-dlg-writecfg")
					})
				})

				// Test/validation feedback
				ui.Dynamic(func() {
					a.readServers()
					if d.formErr != "" {
						warningRow(d.formErr)
					} else if d.testErr != "" {
						warningRow(d.testErr)
					} else if d.testOK != "" {
						infoBanner(d.testOK, nil)
					}
				})
			})
		})

		dialogFooter(func() {
			ui.Dynamic(func() {
				a.readServers()
				lbl := locales.ServersDlgTest()
				if d.testing {
					lbl = locales.ServersDlgTesting()
				}
				ui.Button(lbl).Key("srv-dlg-test").
					Disabled(d.testing || a.TestServerConnection == nil).
					Style(style.Height(controlHeight)).
					OnClick(func() {
						prof, pass, phrase, ferr := buildProfile()
						if ferr != "" {
							d.formErr = ferr
							a.NotifyServers()
							return
						}
						d.formErr, d.testErr, d.testOK = "", "", ""
						d.testing = true
						a.NotifyServers()
						a.TestServerConnection(prof, pass, phrase, func(fp string, err error) {
							d.testing = false
							if err != nil {
								if unk, ok := errors.AsType[*sshhost.UnknownHostKeyError](err); ok {
									a.servers.trust = trustHostDlgState{
										open: true,
										err:  unk,
										onRetry: func() {
											a.TestServerConnection(prof, pass, phrase, func(fp2 string, err2 error) {
												if err2 != nil {
													d.testErr = err2.Error()
												} else {
													d.testOK = locales.ServersDlgTestOK(fp2)
												}
												a.NotifyServers()
											})
										},
									}
									a.NotifyServers()
									return
								}
								d.testErr = err.Error()
							} else {
								d.testOK = locales.ServersDlgTestOK(fp)
							}
							a.NotifyServers()
						})
					})
			})
			ui.Spacer()
			ui.Button(locales.Cancel()).Key("srv-dlg-cancel").Style(style.Height(controlHeight)).OnClick(func() {
				d.open = false
				a.NotifyServers()
			})
			ui.PrimaryButton(locales.ServersDlgSave()).Key("srv-dlg-save").Style(style.Height(controlHeight)).OnClick(func() {
				prof, pass, phrase, ferr := buildProfile()
				if ferr != "" {
					d.formErr = ferr
					a.NotifyServers()
					return
				}
				writeCfg := writeCfgSig.Peek()
				d.open = false
				if a.SaveServerProfile != nil {
					a.SaveServerProfile(prof, pass, phrase, false)
				}
				if writeCfg {
					alias := prof.SSHAlias
					if alias == "" {
						alias = strings.ReplaceAll(strings.ToLower(prof.DisplayName()), " ", "-")
					}
					if plan, err := ops.PlanSSHConfigUpsert(sshhost.DefaultConfigPath(), ops.SSHConfigEntry{
						Alias:        alias,
						HostName:     prof.Host,
						Port:         prof.EffectivePort(),
						User:         prof.User,
						IdentityFile: prof.KeyPath,
						ProxyJump:    prof.ProxyJump,
						ProxyCommand: prof.ProxyCommand,
					}); err == nil {
						a.Propose(plan)
					}
				}
				a.NotifyServers()
			})
		})
	})
}

func (a *App) serverQuickConnectDialogView() {
	q := &a.servers.quick
	openSig := boundSignal(
		func() bool { a.readServers(); return q.open },
		func(v bool) { q.open = v; a.NotifyServers() },
	)

	dialogBase(openSig, func(backdrop, panel ui.Element) {
		styleDialogPanel(backdrop, panel, 460)
		targetSig := ui.NewSignal(q.target)
		authSig := ui.NewSignal(0)
		keySig := ui.NewSignal(q.keyPath)
		passSig := ui.NewSignal(q.password)

		dialogHeader(locales.ServersQuickTitle(), locales.ServersQuickSub(), "srv-quick-close", func() {
			q.open = false
			a.NotifyServers()
		})

		ui.Column().Style(style.Padding(16, dialogPadX), style.Gap(12)).Children(func() {
			ui.Column().Style(style.Gap(4)).Children(func() {
				ui.Text(locales.ServersQuickTarget()).Style(style.FontSize(11.5), style.FontWeight(600), style.TextColor(style.Palette.TextMuted))
				ui.TextInput(targetSig).Placeholder("root@195.201.48.12:22").Key("srv-quick-target").Style(style.Height(controlHeight), style.Font(FontMono))
			})
			ui.Column().Style(style.Gap(4)).Children(func() {
				ui.Text(locales.ServersDlgAuth()).Style(style.FontSize(11.5), style.FontWeight(600), style.TextColor(style.Palette.TextMuted))
				keyTabLbl, _, _ := strings.Cut(locales.ServersDlgAuthKey(), " / ")
				segments("srv-quick-auth", authSig, []segment{
					{keyTabLbl, ""},
					{locales.ServersDlgPassword(), ""},
				})
			})
			ui.Show(func() bool { return authSig.Get() == 0 }, func() {
				ui.TextInput(keySig).Placeholder(locales.ServersDlgKeyAutoPlaceholder()).Key("srv-quick-key").Style(style.Height(controlHeight), style.Font(FontMono))
			}, func() {
				ui.TextInput(passSig).Password(true).Placeholder("••••••••").Key("srv-quick-pass").Style(style.Height(controlHeight))
			})
			ui.Dynamic(func() {
				a.readServers()
				if q.formErr != "" {
					warningRow(q.formErr)
				}
			})
		})

		dialogFooter(func() {
			ui.Spacer()
			ui.Button(locales.Cancel()).Key("srv-quick-cancel").Style(style.Height(controlHeight)).OnClick(func() {
				q.open = false
				a.NotifyServers()
			})
			ui.PrimaryButton(locales.ServersQuickConnectBtn()).Key("srv-quick-go").Style(style.Height(controlHeight)).OnClick(func() {
				user, host, port, err := parseQuickConnectTarget(targetSig.Peek())
				if err != nil {
					q.formErr = err.Error()
					a.NotifyServers()
					return
				}
				authMode := store.ServerAuthKey
				if authSig.Peek() == 1 {
					authMode = store.ServerAuthPassword
				}
				prof := store.ServerProfile{
					ID:       "quick:" + host + ":" + strconv.Itoa(port),
					Name:     host,
					Host:     host,
					Port:     port,
					User:     user,
					AuthMode: authMode,
					KeyPath:  strings.TrimSpace(keySig.Peek()),
					Env:      store.ServerEnvPersonal,
				}
				pw := passSig.Peek()
				q.open = false
				q.formErr = ""
				a.NotifyServers()
				a.openServerLive(prof, pw, "", true)
			})
		})
	})
}

func (a *App) serverTrustHostDialogView() {
	tr := &a.servers.trust
	openSig := boundSignal(
		func() bool { a.readServers(); return tr.open && tr.err != nil },
		func(v bool) { tr.open = v; a.NotifyServers() },
	)

	dialogBase(openSig, func(backdrop, panel ui.Element) {
		styleDialogPanel(backdrop, panel, 500)
		unk := tr.err
		if unk == nil {
			return
		}
		dialogHeader(locales.ServersTrustTitle(), locales.ServersTrustSub(), "srv-trust-close", func() {
			tr.open = false
			a.NotifyServers()
		})
		ui.Column().Style(style.Padding(16, dialogPadX), style.Gap(12)).Children(func() {
			ui.Column().Style(
				style.Padding(12, 14), style.Gap(6), style.Radius(8),
				style.Background(pal.Subtle), style.BorderWidth(1), style.BorderColor(pal.Line),
			).Children(func() {
				ui.Row().Style(style.Gap(8)).Children(func() {
					ui.Text(locales.ServersTrustHost()).Style(style.Width(110), style.FontSize(11.5), style.TextColor(style.Palette.TextMuted))
					ui.Text(unk.Hostname).Style(style.Font(FontMono), style.FontSize(12), style.FontWeight(600))
				})
				ui.Row().Style(style.Gap(8)).Children(func() {
					ui.Text(locales.ServersTrustKeyType()).Style(style.Width(110), style.FontSize(11.5), style.TextColor(style.Palette.TextMuted))
					ui.Text(unk.KeyType).Style(style.Font(FontMono), style.FontSize(12))
				})
				ui.Column().Style(style.Gap(2)).Children(func() {
					ui.Text(locales.ServersTrustFingerprint()).Style(style.FontSize(11.5), style.TextColor(style.Palette.TextMuted))
					ui.Text(unk.Fingerprint).Style(style.Font(FontMono), style.FontSize(12), style.FontWeight(600))
				})
			})
			warningRow(locales.ServersTrustWarn())
			ui.Dynamic(func() {
				a.readServers()
				if tr.saveErr != "" {
					warningRow(tr.saveErr)
				}
			})
		})
		dialogFooter(func() {
			ui.Spacer()
			ui.Button(locales.Cancel()).Key("srv-trust-cancel").Style(style.Height(controlHeight)).OnClick(func() {
				tr.open = false
				a.NotifyServers()
			})
			ui.PrimaryButton(locales.ServersTrustApprove()).Key("srv-trust-approve").Style(style.Height(controlHeight)).OnClick(func() {
				if a.TrustServerHostKey != nil {
					if err := a.TrustServerHostKey(unk.KnownHosts, unk.AuthorizedKey); err != nil {
						tr.saveErr = err.Error()
						a.NotifyServers()
						return
					}
				}
				retry := tr.onRetry
				tr.open = false
				tr.saveErr = ""
				a.NotifyServers()
				if retry != nil {
					retry()
				}
			})
		})
	})
}
