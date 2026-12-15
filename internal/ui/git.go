package ui

import (
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/detect"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/locales"
)

// gitPage is Git's page in the Tools section.
const gitPage = "/tools/git"

type sshCheckState struct {
	checking bool
	done     bool
	result   detect.SSHHostCheck
}

type gitCheckItem struct {
	key     string
	title   string
	detail  string
	ready   bool
	cta     string
	onClick func()
}

// gitPageView is Git's page: Installed copies + PATH + compact setup summary
// on tab 0, full Git readiness checklist + profile/signing/credentials/SSH on
// tab 1, and dedicated PATH resolution on tab 2.
func (a *App) gitPageView(p page) {
	gitTabSig := boundSignal(
		func() int { a.readGeneral(); return a.gitTab },
		func(v int) { a.gitTab = v; a.Notify() },
	)

	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
		ui.DynamicOn(func() bool {
			a.readSnap()
			_, ok := a.toolState("git")
			return ok
		}, func(hasGit bool) {
			if !hasGit {
				a.headerWith(p.title(), p.subtitle(), headerExtras{
					after: func() {
						ui.PrimaryButton(locales.ForgeConnectHost()).Key("git-forge-connect-hdr").Style(style.Height(controlHeight), style.NoShrink(true)).OnClick(func() {
							a.openForgeHostDialog(nil)
						})
					},
				})
				type emptyGitKey struct {
					hasHosts bool
					git      *inventory.GitState
				}
				ui.DynamicOn(func() emptyGitKey {
					a.readSnap()
					a.readForge()
					st, _ := a.toolState("git")
					hasHosts := len(a.ForgeHosts) > 0 || (st.Git != nil && len(a.undetectedForgeCLIHosts(st.Git)) > 0)
					return emptyGitKey{hasHosts: hasHosts, git: st.Git}
				}, func(k emptyGitKey) {
					if k.hasHosts {
						a.canvasScroll("git-scroll", func() {
							ui.Column().Style(style.Gap(18), style.Padding(22, 28, 24, 28)).Children(func() {
								a.gitForgeHostsSection(k.git)
								a.toolEmpty("git", "Git")
							})
						})
						return
					}
					a.toolEmpty("git", "Git")
				})
				return
			}

			ui.DynamicOn(func() bool {
				a.readSnap()
				st, _ := a.toolState("git")
				ins := st.Installations
				active := inventory.TerminalCopy(ins)
				_, offerBrewGit := a.homebrewGitPlan(ins, active)
				return offerBrewGit
			}, func(offerBrewGit bool) {
				if offerBrewGit {
					a.headerWith(p.title(), p.subtitle(), headerExtras{
						before: func() {
							ui.Button(locales.ForgeConnectHost()).Key("git-forge-connect-hdr").Style(style.Height(controlHeight), style.NoShrink(true)).OnClick(func() {
								a.openForgeHostDialog(nil)
							})
						},
						after: func() {
							ui.PrimaryButton(locales.GitInstallHomebrew()).Key("git-install-brew-hdr").Style(style.Height(controlHeight), style.NoShrink(true)).OnClick(func() {
								st, _ := a.toolState("git")
								ins := st.Installations
								active := inventory.TerminalCopy(ins)
								if brewPlan, ok := a.homebrewGitPlan(ins, active); ok {
									a.Propose(brewPlan)
								}
							})
						},
					})
				} else {
					a.headerWith(p.title(), p.subtitle(), headerExtras{
						after: func() {
							ui.PrimaryButton(locales.ForgeConnectHost()).Key("git-forge-connect-hdr").Style(style.Height(controlHeight), style.NoShrink(true)).OnClick(func() {
								a.openForgeHostDialog(nil)
							})
						},
					})
				}
			})

			a.canvasScroll("git-scroll", func() {
				ui.Column().Style(style.Gap(18), style.Padding(22, 28, 24, 28)).Children(func() {
					type gitSnapKey struct {
						git    *inventory.GitState
						insKey string
					}
					ui.DynamicOn(func() gitSnapKey {
						a.readSnap()
						st, _ := a.toolState("git")
						return gitSnapKey{
							git:    st.Git,
							insKey: gitInstallationsKey(st.Installations, inventory.TerminalCopy(st.Installations)),
						}
					}, func(_ gitSnapKey) {
						st, _ := a.toolState("git")
						ins := st.Installations
						rows := listed(ins)
						active := inventory.TerminalCopy(ins)
						g := a.currentGitState()
						a.gitHeader(ins, rows, active, g)
					})
					ui.DynamicOn(func() int {
						a.readSnap()
						st, _ := a.toolState("git")
						return len(listed(st.Installations))
					}, func(rowCount int) {
						segments("git-tabs", gitTabSig, []segment{
							{locales.Installed(), strconv.Itoa(rowCount)},
							{locales.GitSettingsTab(), ""},
							{"PATH", ""},
						})
					})
					ui.DynamicOn(gitTabSig.Get, func(tab int) {
						switch tab {
						case 0:
							ui.DynamicOn(func() *inventory.GitState {
								a.readSnap()
								st, _ := a.toolState("git")
								return st.Git
							}, func(_ *inventory.GitState) {
								a.gitForgeHostsSection(a.currentGitState())
							})
							type gitTab0Key struct {
								git     *inventory.GitState
								insKey  string
								running bool
							}
							ui.DynamicOn(func() gitTab0Key {
								a.readSnap()
								a.readOps()
								st, _ := a.toolState("git")
								return gitTab0Key{
									git:     st.Git,
									insKey:  gitInstallationsKey(st.Installations, inventory.TerminalCopy(st.Installations)),
									running: a.op.running(),
								}
							}, func(_ gitTab0Key) {
								st, _ := a.toolState("git")
								ins := st.Installations
								rows := listed(ins)
								active := inventory.TerminalCopy(ins)
								g := a.currentGitState()
								columns(12, func() {
									ui.Column().Style(style.Gap(6)).Children(func() {
										groupSectionHeader(nil, locales.Installed(), nil)
										a.versionTable(ins, rows, active, a.packageUpdate)
									})
									if slices.ContainsFunc(rows, func(i int) bool { return inventory.NeededBySystem(ins[i]) }) {
										toolNote(locales.GitSystemNote())
									}
									pathCard("git", ins, active, a.Home)
								}, func() {
									a.gitSetupSummaryCard(g)
								})
							})
						case 1:
							a.gitSetupTab()
						default:
							ui.DynamicOn(func() string {
								a.readSnap()
								st, _ := a.toolState("git")
								return gitInstallationsKey(st.Installations, inventory.TerminalCopy(st.Installations))
							}, func(_ string) {
								st, _ := a.toolState("git")
								ins := st.Installations
								active := inventory.TerminalCopy(ins)
								pathCard("git", ins, active, a.Home)
							})
						}
					})
				})
			})
		})
	})
}

// homebrewGitPlan returns an install plan for Homebrew Git on macOS when the
// active terminal copy is Apple Git (NeededBySystem), Homebrew is installed,
// and no Homebrew copy of Git is present yet.
func (a *App) homebrewGitPlan(ins []inventory.Installation, active int) (ops.Plan, bool) {
	if !gitAppleOfferHere || active < 0 || !inventory.NeededBySystem(ins[active]) {
		return ops.Plan{}, false
	}
	for _, in := range ins {
		if in.Source.Manager == "brew" {
			return ops.Plan{}, false
		}
	}
	pkgState, ok := a.Snapshot.Tool("packages")
	if !ok {
		return ops.Plan{}, false
	}
	for _, m := range pkgState.PackageManagers {
		if m.ID == "brew" {
			return a.packagePlan(ops.PackageInstall, m, []inventory.SystemPackage{{Name: "git", Kind: "formula"}})
		}
	}
	return ops.Plan{}, false
}

// gitHeader is Git's logo, where its copies come from and GitHub CLI's
// version, and the cards: installed, in the terminal, the user.
func (a *App) gitHeader(ins []inventory.Installation, rows []int, active int, g *inventory.GitState) {
	subtitle := strings.Join(sourceNames(ins, rows, active), " · ")
	if g.GitHub != nil {
		subtitle = strings.TrimPrefix(subtitle+" · GitHub CLI "+g.GitHub.Version, " · ")
	}
	toolHead("git", "Git", func() {}, subtitle, func() {
		stateCard(pal.TextFaint, locales.Installed(), locales.CopiesCount(len(rows)), strings.Join(sourceNames(ins, rows, -1), " · "))
		if active >= 0 {
			in := ins[active]
			stateCard(style.Palette.Success, locales.InTerminal(), copyVersion(in), whichCommand+" git → "+sourceName(in.Source))
		} else {
			stateCard(pal.TextFaint, locales.InTerminal(), "—", locales.NotInPath())
		}
		user := "—"
		if v := gitSetting(g, "user.name"); v != "" {
			user = v
		}
		userCaption := gitSetting(g, "user.email")
		if userCaption == "" {
			userCaption = tilde(g.ConfigFile, a.Home)
		}
		stateCard(pal.TextFaint, locales.GitUser(), user, userCaption)
	})
}

func (a *App) gitCheckItems(g *inventory.GitState) ([]gitCheckItem, int) {
	name := gitSetting(g, "user.name")
	email := gitSetting(g, "user.email")
	profileReady := name != "" && email != ""
	profileDetail := locales.GitCheckProfileMissing()
	if profileReady {
		profileDetail = name + " · " + email
	}

	credsReady := len(g.Helpers) > 0 && !slices.Contains(g.Helpers, "store")
	credsDetail := locales.GitCheckCredsMissing()
	if slices.Contains(g.Helpers, "store") {
		credsDetail = locales.GitCheckCredsInsecure()
	} else if len(g.Helpers) > 0 {
		credsDetail = gitHelperName(g.Helpers[0]) + " · " + g.Helpers[0]
	}
	var credsClick func()
	if !credsReady {
		if slices.Contains(g.Helpers, "store") {
			if plan, ok := ops.GitCredentialHelperPlan(a.detect("git")); ok {
				credsClick = func() { a.Propose(plan) }
			}
		} else if a.BuildPlan != nil && ops.GitDefaultCredentialHelper() != "" {
			cfgPath := gitConfigPath(g, a.Home)
			credsClick = func() { a.planGitSetupCredentialHelper(cfgPath) }
		}
	}

	hasKey := len(g.Keys) > 0
	keyDetail := locales.GitCheckSSHKeyMissing()
	if hasKey {
		k := g.Keys[0]
		keyDetail = k.Name
		if k.Type != "" {
			keyDetail += " · " + k.Type
		}
	}

	var missingAgent []inventory.SSHKey
	for _, k := range g.Keys {
		if !k.InAgent {
			missingAgent = append(missingAgent, k)
		}
	}
	agentReady := hasKey && len(missingAgent) == 0
	agentDetail := locales.GitCheckSSHAgentNoKey()
	agentCTA := locales.GitActionCreate()
	var agentClick func()
	if !hasKey {
		agentClick = func() { a.openGitCreateSSH(g, false) }
	} else if len(missingAgent) == 0 {
		agentDetail = locales.GitCheckSSHAgentReady()
		agentCTA = ""
	} else {
		agentDetail = locales.GitCheckSSHAgentPending(len(missingAgent))
		agentCTA = locales.GitActionAdd()
		firstMissing := missingAgent[0]
		agentClick = func() { a.triggerSSHAdd(firstMissing.Name) }
	}

	signingReady := gitSigningEnabled(g)
	signingDetail := locales.GitCheckSigningMissing()
	if signingReady {
		signingDetail = locales.GitCheckSigningReady()
		if k := gitSetting(g, "user.signingkey"); k != "" {
			signingDetail = tilde(k, a.Home)
		}
	}
	var signingClick func()
	if !signingReady {
		signingClick = func() { a.triggerConfigureSigning(g) }
	}

	items := []gitCheckItem{
		{
			key:     "profile",
			title:   locales.GitCheckProfile(),
			detail:  profileDetail,
			ready:   profileReady,
			cta:     locales.GitActionConfigure(),
			onClick: func() { a.openGitProfileEdit(g) },
		},
		{
			key:     "creds",
			title:   locales.GitCheckCreds(),
			detail:  credsDetail,
			ready:   credsReady,
			cta:     locales.GitActionConfigure(),
			onClick: credsClick,
		},
		{
			key:     "ssh-key",
			title:   locales.GitCheckSSHKey(),
			detail:  keyDetail,
			ready:   hasKey,
			cta:     locales.GitActionCreate(),
			onClick: func() { a.openGitCreateSSH(g, false) },
		},
		{
			key:     "ssh-agent",
			title:   locales.GitCheckSSHAgent(),
			detail:  agentDetail,
			ready:   agentReady,
			cta:     agentCTA,
			onClick: agentClick,
		},
		{
			key:     "signing",
			title:   locales.GitCheckSigning(),
			detail:  signingDetail,
			ready:   signingReady,
			cta:     locales.GitActionConfigure(),
			onClick: signingClick,
		},
	}
	done := 0
	for _, it := range items {
		if it.ready {
			done++
		}
	}
	return items, done
}

// gitSetupSummaryCard is the compact 5-item readiness summary shown on the
// Installed tab's right column with a single action jumping to the Settings tab.
func (a *App) gitSetupSummaryCard(g *inventory.GitState) {
	items, done := a.gitCheckItems(g)
	badgeBg, badgeFg := pal.WarningSoft, pal.WarningText
	if done == len(items) {
		badgeBg, badgeFg = pal.SuccessSoft, pal.SuccessText
	}
	aside := func() {
		aiTag(locales.GitSetupProgress(done, len(items)), badgeBg, badgeFg).Style(style.NoShrink(true))
	}
	listCardHeader(locales.GitSetupSummaryTitle(), aside, func() {
		for _, it := range items {
			dotColor := pal.WarningText
			subColor := pal.WarningText
			if it.ready {
				dotColor = style.Palette.Success
				subColor = pal.TextFaint
			}
			ui.Row().Key("git-summary-"+it.key).Style(style.Padding(9, 14), style.Gap(9), style.Align(style.Start), style.BorderColor(pal.Line), style.BorderWidth(0, 0, 1, 0)).Children(func() {
				ui.Box().Style(style.Width(8), style.Height(8), style.Radius(4), style.Background(dotColor), style.Margin(4, 0, 0, 0), style.NoShrink(true))
				ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(1)).Children(func() {
					clipped(it.title).Style(style.FontSize(12.5), style.FontWeight(600), style.TextColor(style.Palette.Text))
					clipped(it.detail).Style(style.FontSize(11.5), style.TextColor(subColor))
				})
			})
		}
		ui.Row().Style(style.Padding(12, 14)).Children(func() {
			ui.Button(locales.GitOpenSetup()).Key("git-open-setup-tab").Style(style.Height(controlHeight), style.Grow(1)).OnClick(func() {
				a.gitTab = 1
				a.Notify()
			})
		})
	})
}

// gitSetupTab renders the dedicated Git Settings tab: top readiness checklist
// and a balanced two-column grid below (Profile + Signing + Credentials on the
// left; SSH keys + SSH hosts on the right).
func (a *App) gitSetupTab() {
	isNarrow := narrowReader()
	a.gitReadinessChecklistCard()
	left := func() {
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(14)).Children(func() {
			a.gitProfileSettingsCard()
			a.gitSigningCard()
			a.gitCredentialsCard()
		})
	}
	right := func() {
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(14)).Children(func() {
			a.gitSSHKeysCard()
			a.gitSSHHostsCard()
		})
	}
	ui.Show(isNarrow, func() {
		ui.Column().Style(style.Gap(14)).Children(func() {
			left()
			right()
		})
	}, func() {
		ui.Row().Style(style.Gap(16), style.Align(style.Start)).Children(func() {
			left()
			right()
		})
	})
}

func (a *App) gitReadinessChecklistCard() {
	isNarrow := narrowReader()
	type checklistKey struct {
		git    *inventory.GitState
		insKey string
	}
	ui.DynamicOn(func() checklistKey {
		a.readSnap()
		a.readOps()
		st, _ := a.toolState("git")
		return checklistKey{
			git:    st.Git,
			insKey: gitInstallationsKey(st.Installations, inventory.TerminalCopy(st.Installations)),
		}
	}, func(_ checklistKey) {
		g := a.currentGitState()
		items, done := a.gitCheckItems(g)
		badgeBg, badgeFg := pal.WarningSoft, pal.WarningText
		if done == len(items) {
			badgeBg, badgeFg = pal.SuccessSoft, pal.SuccessText
		}
		ui.Column().Style(style.Gap(6)).Children(func() {
			ui.Row().Style(style.Padding(0, 4), style.Gap(10), style.Align(style.Center)).Children(func() {
				ui.Text(locales.GitChecklistTitle()).Style(style.FontSize(13.5), style.FontWeight(600), style.TextColor(style.Palette.Text), style.SingleLine(true))
				ui.Show(func() bool { return !isNarrow() }, func() {
					clipped(locales.GitChecklistHint()).Style(style.FontSize(11.5), style.TextColor(pal.TextFaint), style.Grow(1), style.MinWidth(0))
				}, func() {
					ui.Spacer()
				})
				aiTag(locales.GitChecklistProgress(done, len(items)), badgeBg, badgeFg).Style(style.NoShrink(true))
			})
			ui.Column().Style(style.Radius(12), style.Overflow(style.Clip), style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(pal.Divider)).Children(func() {
				tile := func(it gitCheckItem) {
					bg, border, dotColor, subColor := pal.Subtle, pal.Line, style.Palette.Success, style.Palette.TextMuted
					if !it.ready {
						bg, border, dotColor, subColor = pal.WarningSoft, pal.Divider, pal.WarningText, pal.WarningText
					}
					ui.Column().Key("git-check-"+it.key).Style(style.Grow(1), style.MinWidth(0), style.Padding(9, 11), style.Gap(6), style.Radius(8), style.Background(bg), style.BorderWidth(1), style.BorderColor(border)).Children(func() {
						ui.Row().Style(style.Gap(7), style.Align(style.Center)).Children(func() {
							ui.Box().Style(style.Width(7), style.Height(7), style.Radius(4), style.Background(dotColor), style.NoShrink(true))
							clipped(it.title).Style(style.FontSize(12), style.FontWeight(600), style.TextColor(style.Palette.Text), style.Grow(1), style.MinWidth(0))
						})
						ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
							clipped(it.detail).Style(style.FontSize(11), style.TextColor(subColor), style.Grow(1), style.MinWidth(0))
							if !it.ready && it.cta != "" && it.onClick != nil {
								fn := it.onClick
								ui.Button(it.cta).Key("git-check-btn-"+it.key).Style(style.Height(24), style.NoShrink(true)).OnClick(fn)
							}
						})
					})
				}
				ui.Show(isNarrow, func() {
					ui.Column().Style(style.Padding(12, 14), style.Gap(8)).Children(func() {
						ui.Row().Style(style.Gap(8)).Children(func() {
							for _, it := range items[:3] {
								tile(it)
							}
						})
						ui.Row().Style(style.Gap(8)).Children(func() {
							for _, it := range items[3:] {
								tile(it)
							}
						})
					})
				}, func() {
					ui.Row().Style(style.Padding(12, 14), style.Gap(10)).Children(func() {
						for _, it := range items {
							tile(it)
						}
					})
				})
			})
		})
	})
}

func (a *App) gitProfileSettingsCard() {
	configAside := func() {
		ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
			ui.Show(func() bool {
				a.readSnap()
				return tilde(gitConfigPath(a.currentGitState(), a.Home), a.Home) != ""
			}, func() {
				ui.Text(func() string {
					a.readSnap()
					return tilde(gitConfigPath(a.currentGitState(), a.Home), a.Home)
				}).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint), style.SingleLine(true))
			})
			ui.Show(func() bool {
				a.readSnap()
				a.readGeneral()
				return !a.gitProfile.open && a.BuildPlan != nil && gitConfigPath(a.currentGitState(), a.Home) != ""
			}, func() {
				ui.Button(locales.GitActionEdit()).Key("git-profile-edit").Style(style.Height(rowControlHeight), style.NoShrink(true)).OnClick(func() {
					a.openGitProfileEdit(a.currentGitState())
				})
			})
			ui.Show(func() bool {
				a.readSnap()
				g := a.currentGitState()
				return g.ConfigFile != "" && !g.ConfigMissing && a.canOpenFile()
			}, func() {
				iconButton("external-link", locales.OpenFile(filepath.Base(a.currentGitState().ConfigFile))).
					OnClick(func() { a.openFile(a.currentGitState().ConfigFile) })
			})
		})
	}
	listCardHeader(locales.GitProfileCardTitle(), configAside, func() {
		ui.Show(func() bool { a.readGeneral(); return a.gitProfile.open }, func() {
			a.gitProfileInlineForm()
		})
		type profileBodyKey struct {
			git  *inventory.GitState
			open bool
		}
		ui.DynamicOn(func() profileBodyKey {
			a.readSnap()
			a.readGeneral()
			st, _ := a.toolState("git")
			return profileBodyKey{git: st.Git, open: a.gitProfile.open}
		}, func(k profileBodyKey) {
			g := a.currentGitState()
			shownRows := 0
			for _, s := range g.Config {
				if k.open && (s.Name == "user.name" || s.Name == "user.email") {
					continue
				}
				listRow(gitSettingName(s.Name), true, s.Value, func() {})
				shownRows++
			}
			if shownRows == 0 && !k.open {
				cardNote(locales.GitNoSettings())
			}
			if g.Err != "" {
				cardNote(locales.GitConfigFailed(g.Err))
			}
		})
	})
}

func (a *App) gitProfileInlineForm() {
	nameSig := boundSignal(
		func() string { a.readGeneral(); return a.gitProfile.name },
		func(v string) {
			a.gitProfile.name = v
			if a.gitProfile.err != "" {
				a.gitProfile.err = ""
				a.Notify()
			}
		},
	)
	emailSig := boundSignal(
		func() string { a.readGeneral(); return a.gitProfile.email },
		func(v string) {
			a.gitProfile.email = v
			if a.gitProfile.err != "" {
				a.gitProfile.err = ""
				a.Notify()
			}
		},
	)

	submit := func() {
		name := strings.TrimSpace(a.gitProfile.name)
		email := strings.TrimSpace(a.gitProfile.email)
		if name == "" || email == "" {
			a.gitProfile.err = locales.GitProfileValidationEmpty()
			a.Notify()
			return
		}
		if a.BuildPlan == nil {
			return
		}
		a.gitProfile.err = ""
		a.Notify()
		configPath := gitConfigPath(a.currentGitState(), a.Home)
		a.BuildPlan(func(_ sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
			return ops.GitProfilePlan(configPath, name, email, a.detect("git"))
		}, a.proposeThen(func() {
			a.gitProfile.open = false
			a.Notify()
		}))
	}

	ui.Column().Key("git-profile-form").Style(style.Padding(12, 14), style.Gap(10), style.Background(pal.Subtle), style.BorderColor(pal.Line), style.BorderWidth(0, 0, 1, 0)).Children(func() {
		ui.Row().Style(style.Gap(10)).Children(func() {
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(4)).Children(func() {
				ui.Text("user.name").Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint))
				ui.TextInput(nameSig).
					Placeholder(locales.GitProfileNamePlaceholder()).
					OnSubmit(submit).
					Key("git-profile-name").
					Label("user.name").
					Style(style.Height(32)).
					AutoFocus()
			})
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(4)).Children(func() {
				ui.Text("user.email").Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint))
				ui.TextInput(emailSig).
					Placeholder(locales.GitProfileEmailPlaceholder()).
					OnSubmit(submit).
					Key("git-profile-email").
					Label("user.email").
					Style(style.Height(32))
			})
		})
		ui.Show(func() bool { a.readGeneral(); return a.gitProfile.err != "" }, func() {
			ui.Text(func() string { a.readGeneral(); return a.gitProfile.err }).Style(style.FontSize(11.5), style.TextColor(pal.DangerText))
		})
		ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
			clipped(locales.GitProfileEditHint()).Style(style.FontSize(11), style.TextColor(pal.TextFaint), style.Grow(1), style.MinWidth(0))
			ui.Button(locales.Cancel()).Key("git-profile-cancel").Style(style.Height(rowControlHeight)).OnClick(func() {
				a.gitProfile.open = false
				a.gitProfile.err = ""
				a.Notify()
			})
			ui.PrimaryButton(locales.GitProfileReviewPlan()).Key("git-profile-review").Style(style.Height(rowControlHeight)).
				Disabled(a.BuildPlan == nil).OnClick(submit)
		})
	})
}

func (a *App) gitSigningCard() {
	statusAside := func() {
		ui.Show(func() bool {
			a.readSnap()
			return gitSigningEnabled(a.currentGitState())
		}, func() {
			aiTag(locales.GitSigningEnabledBadge(), pal.SuccessSoft, pal.SuccessText).Style(style.NoShrink(true))
		}, func() {
			aiTag(locales.GitSigningDisabledBadge(), pal.WarningSoft, pal.WarningText).Style(style.NoShrink(true))
		})
	}
	listCardHeader(locales.GitSigningCardTitle(), statusAside, func() {
		type signingBodyKey struct {
			enabled bool
			isSSH   bool
			key     string
		}
		ui.DynamicOn(func() signingBodyKey {
			a.readSnap()
			g := a.currentGitState()
			return signingBodyKey{
				enabled: gitSigningEnabled(g),
				isSSH:   strings.EqualFold(gitSetting(g, "gpg.format"), "ssh"),
				key:     gitSetting(g, "user.signingkey"),
			}
		}, func(k signingBodyKey) {
			methodTitle := locales.GitSigningMethodSSH()
			if k.enabled && !k.isSSH {
				methodTitle = locales.GitSigningMethodGPG()
			}
			caption := locales.GitSigningSubDisabled()
			if k.enabled {
				caption = locales.GitSigningSubEnabled(tilde(k.key, a.Home))
			}
			listRow(methodTitle, false, caption, func() {
				if !k.enabled && a.BuildPlan != nil {
					ui.Button(locales.GitSigningConfigureBtn()).Key("git-signing-configure").Style(style.Height(rowControlHeight), style.NoShrink(true)).OnClick(func() {
						a.triggerConfigureSigning(a.currentGitState())
					})
				}
			})
		})
	})
}

func (a *App) gitCredentialsCard() {
	listCard(locales.GitCredentials(), "credential.helper", func() {
		type credsKey struct {
			git          *inventory.GitState
			insKey       string
			canInstallGH bool
		}
		ui.DynamicOn(func() credsKey {
			a.readSnap()
			a.readOps()
			st, _ := a.toolState("git")
			return credsKey{
				git:          st.Git,
				insKey:       gitInstallationsKey(st.Installations, inventory.TerminalCopy(st.Installations)),
				canInstallGH: a.canInstallTool("gh"),
			}
		}, func(_ credsKey) {
			g := a.currentGitState()
			for i, h := range g.Helpers {
				helper := h
				listRow(gitHelperName(helper), false, gitHelperCaption(helper), func() {
					if helper == "store" {
						if plan, ok := ops.GitCredentialHelperPlan(a.detect("git")); ok {
							ui.Button(locales.GitCredFixButton()).Key("git-cred-fix:"+strconv.Itoa(i)).Style(style.Height(rowControlHeight), style.NoShrink(true)).OnClick(func() { a.Propose(plan) })
						}
					} else {
						aiTag(locales.GitStatusReady(), pal.SuccessSoft, pal.SuccessText).Style(style.NoShrink(true))
					}
				})
			}
			if len(g.Helpers) == 0 {
				defaultHelper := ops.GitDefaultCredentialHelper()
				if defaultHelper != "" && a.BuildPlan != nil {
					cfgPath := gitConfigPath(g, a.Home)
					listRow(locales.GitCheckCredsMissing(), false, locales.GitNoHelper(), func() {
						ui.Button(locales.GitCredSetupButton(defaultHelper)).Key("git-cred-setup").Style(style.Height(rowControlHeight), style.NoShrink(true)).OnClick(func() {
							a.planGitSetupCredentialHelper(cfgPath)
						})
					})
				} else {
					cardNote(locales.GitNoHelper())
				}
			}
			if gh := g.GitHub; gh != nil {
				var hosts []string
				for _, h := range gh.Hosts {
					hosts = append(hosts, strings.TrimSpace(h.Host+" "+prefixed("· ", h.User)))
				}
				caption := locales.GitHubSignedOut()
				if len(hosts) > 0 {
					caption = locales.GitHubSignedIn(strings.Join(hosts, ", "))
				}
				listRow("GitHub CLI "+gh.Version, false, caption, func() {
					if len(gh.Hosts) == 0 && a.OpenGitHubLogin != nil {
						ui.Button(locales.GitHubSignIn()).Key("gh-sign-in").Style(style.Height(rowControlHeight), style.NoShrink(true)).OnClick(func() {
							a.OpenGitHubLogin(func(err error) {
								if err != nil {
									a.planErr = err.Error()
									a.NotifyOps()
								}
							})
						})
					}
				})
			} else if a.canInstallTool("gh") {
				listRow("GitHub CLI", false, locales.GitNoGitHub(), func() { a.installToolIconButton("gh") })
			}
		})
	})
}

func (a *App) gitSSHKeysCard() {
	c := ui.Current()
	isNarrow := narrowReader()

	sshAside := func() {
		ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
			ui.Show(func() bool { return !isNarrow() }, func() {
				ui.Text(locales.GitSSHAside()).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint), style.SingleLine(true))
			})
			if a.Home != "" && a.BuildPlan != nil {
				ui.PrimaryButton(locales.GitSSHCreateButton()).Key("git-ssh-create").Style(style.Height(rowControlHeight), style.NoShrink(true)).OnClick(func() {
					a.openGitCreateSSH(a.currentGitState(), false)
				})
			}
			ui.Show(func() bool {
				a.readSnap()
				g := a.currentGitState()
				sshConfigPath, _ := a.sshConfigLocation(g)
				return sshConfigPath != "" && !g.SSHConfigMissing && a.canOpenFile()
			}, func() {
				g := a.currentGitState()
				sshConfigPath, sshConfigLabel := a.sshConfigLocation(g)
				iconButton("external-link", locales.OpenFile(sshConfigLabel)).
					OnClick(func() { a.openFile(sshConfigPath) })
			})
		})
	}
	listCardHeader(locales.GitSSHKeys(), sshAside, func() {
		type sshKeysKey struct {
			git        *inventory.GitState
			signingKey string
		}
		ui.DynamicOn(func() sshKeysKey {
			a.readSnap()
			st, _ := a.toolState("git")
			return sshKeysKey{
				git:        st.Git,
				signingKey: gitSetting(a.currentGitState(), "user.signingkey"),
			}
		}, func(k sshKeysKey) {
			g := a.currentGitState()
			signingKey := k.signingKey
			for _, k := range g.Keys {
				key := k
				var caption []string
				if len(key.Hosts) > 0 {
					caption = append(caption, locales.GitSSHFor(strings.Join(key.Hosts, ", ")))
				}
				if key.InAgent {
					caption = append(caption, locales.GitSSHInAgent())
				}
				if len(caption) == 0 {
					caption = append(caption, locales.GitSSHUnused())
				}
				kind := key.Type
				if key.Bits > 0 {
					kind += " " + strconv.Itoa(key.Bits)
				}
				isSigning := signingKey != "" && a.Home != "" &&
					(filepath.Clean(signingKey) == filepath.Join(a.Home, ".ssh", key.Name+".pub") ||
						strings.HasSuffix(signingKey, "/"+key.Name+".pub"))
				pub := key.PublicKey

				ui.Row().Key("ssh-key-"+key.Name).Style(style.Padding(10, 14), style.Gap(8), style.Align(style.Center), style.BorderColor(pal.Line), style.BorderWidth(0, 0, 1, 0)).Children(func() {
					ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(3)).Children(func() {
						ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
							clipped(key.Name).Style(style.Font(FontMono), style.FontSize(12.5), style.FontWeight(600), style.TextColor(style.Palette.Text))
							if kind != "" {
								aiTag(kind, pal.Subtle, style.Palette.TextMuted).Style(style.NoShrink(true))
							}
							if key.InAgent {
								aiTag(locales.GitSSHInAgent(), pal.SuccessSoft, pal.SuccessText).Style(style.NoShrink(true))
							} else {
								aiTag(locales.GitSSHNotInAgent(), pal.WarningSoft, pal.WarningText).Style(style.NoShrink(true))
							}
							if isSigning {
								aiTag(locales.GitSSHSigningTag(), pal.InfoSoft, pal.InfoText).Style(style.NoShrink(true))
							}
						})
						clipped(strings.Join(caption, " · ")).Style(style.FontSize(11.5), style.TextColor(pal.TextFaint))
					})
					ui.Row().Style(style.Gap(6), style.Align(style.Center), style.NoShrink(true)).Children(func() {
						if !key.InAgent && a.Home != "" && (a.BuildPlan != nil || a.OpenSSHAdd != nil) {
							btnLabel := locales.GitSSHAddAgentBtn()
							if ops.SSHUsesKeychain() {
								btnLabel = locales.GitSSHAddKeychainBtn()
							}
							ui.Button(btnLabel).Key("ssh-add:"+key.Name).Style(style.Height(rowControlHeight), style.NoShrink(true)).OnClick(func() {
								a.triggerSSHAdd(key.Name)
							})
						}
						if pub != "" {
							iconButton("copy", locales.GitCopyPublicKey()).OnClick(func() {
								c.WriteClipboard(pub)
								c.Toast(locales.GitPublicKeyCopied())
							})
							ui.Button(locales.GitSSHPublishBtn()).Key("publish-pub:"+key.Name).Style(style.Height(rowControlHeight), style.NoShrink(true)).OnClick(func() {
								a.openGitPublishSSH(key.Name, pub)
							})
						}
					})
				})
			}
			if len(g.Keys) == 0 {
				cardNote(locales.GitNoSSHKeys())
			}
		})
		ui.Row().Style(style.Padding(10, 14)).Children(func() {
			ui.Column().Style(style.Grow(1), style.Padding(8, 10), style.Radius(8), style.Background(pal.Subtle), style.BorderWidth(1), style.BorderColor(pal.Line)).Children(func() {
				ui.Text(locales.GitSSHPrivacyNote()).Style(style.FontSize(11), style.TextColor(pal.TextFaint))
			})
		})
	})
}

func (a *App) gitSSHHostsCard() {
	sshHostsAside := func() {
		ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
			ui.Text(func() string {
				a.readSnap()
				_, sshConfigLabel := a.sshConfigLocation(a.currentGitState())
				return sshConfigLabel
			}).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint), style.SingleLine(true))
			ui.Show(func() bool {
				a.readSnap()
				g := a.currentGitState()
				sshConfigPath, _ := a.sshConfigLocation(g)
				return sshConfigPath != "" && !g.SSHConfigMissing && a.canOpenFile()
			}, func() {
				g := a.currentGitState()
				sshConfigPath, sshConfigLabel := a.sshConfigLocation(g)
				iconButton("external-link", locales.OpenFile(sshConfigLabel)).
					OnClick(func() { a.openFile(sshConfigPath) })
			})
		})
	}
	listCardHeader(locales.GitSSHHosts(), sshHostsAside, func() {
		ui.DynamicOn(func() *inventory.GitState {
			a.readSnap()
			st, _ := a.toolState("git")
			return st.Git
		}, func(_ *inventory.GitState) {
			g := a.currentGitState()
			for _, host := range g.Hosts {
				h := host
				alias := h.Alias
				caption := sshHostCaption(h, a.Home)
				listRow(alias, true, caption, func() {
					ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
						ui.DynamicOn(func() sshCheckState {
							a.readGeneral()
							return a.sshChecks[alias]
						}, func(st sshCheckState) {
							if st.checking {
								aiTag(locales.GitSSHChecking(), pal.InfoSoft, pal.InfoText).Style(style.NoShrink(true))
							} else if st.done {
								label, bg, fg := sshCheckBadge(pal, st.result)
								tag := aiTag(label, bg, fg).Style(style.NoShrink(true))
								tip := st.result.Message
								if tip == "" {
									tip = st.result.Err
								}
								if tip == "" && st.result.User != "" {
									tip = st.result.User
								}
								if tip != "" {
									tag.Tooltip(tip)
								}
							}
						})
						if a.CheckSSHHost != nil {
							ui.Button(locales.GitSSHCheck()).Key("ssh-test:"+alias).Style(style.Height(rowControlHeight), style.NoShrink(true)).Disabled(func() bool {
								a.readGeneral()
								return a.sshChecks[alias].checking
							}).OnClick(func() {
								if a.sshChecks == nil {
									a.sshChecks = map[string]sshCheckState{}
								}
								a.sshChecks[alias] = sshCheckState{checking: true}
								a.Notify()
								a.CheckSSHHost(alias, func(res detect.SSHHostCheck) {
									if a.sshChecks == nil {
										a.sshChecks = map[string]sshCheckState{}
									}
									a.sshChecks[alias] = sshCheckState{done: true, result: res}
									a.Notify()
								})
							})
						}
					})
				})
			}
			if len(g.Hosts) == 0 {
				cardNote(locales.GitSSHNoHosts())
			}
		})
	})
}

func gitInstallationsKey(ins []inventory.Installation, active int) string {
	var b strings.Builder
	b.WriteString(strconv.Itoa(active))
	for _, in := range ins {
		b.WriteByte('|')
		b.WriteString(in.Path)
		b.WriteByte(':')
		b.WriteString(in.Version)
		b.WriteByte(':')
		b.WriteString(in.Source.Manager)
	}
	return b.String()
}

func (a *App) sshConfigLocation(g *inventory.GitState) (path, label string) {
	path = g.SSHConfigFile
	if path == "" && a.Home != "" && !g.SSHConfigMissing {
		path = filepath.Join(a.Home, ".ssh", "config")
	}
	label = "~/.ssh/config"
	if path != "" {
		label = tilde(path, a.Home)
	}
	return path, label
}

func (a *App) triggerSSHAdd(keyName string) {
	if a.Home == "" || keyName == "" {
		return
	}
	keyPath := filepath.Join(a.Home, ".ssh", keyName)
	if a.BuildPlan != nil {
		home := a.Home
		a.BuildPlan(func(_ sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
			return ops.SSHAddToAgentPlan(home, keyPath, a.detect("git"))
		}, a.proposeOrSay)
		return
	}
	if a.OpenSSHAdd != nil {
		a.OpenSSHAdd(keyPath, func(err error) {
			if err != nil {
				a.planErr = err.Error()
				a.NotifyOps()
			}
		})
	}
}

func (a *App) triggerConfigureSigning(g *inventory.GitState) {
	if a.Home == "" || a.BuildPlan == nil {
		return
	}
	// Pick the best existing key with a .pub half (prefer one already in ssh-agent).
	var chosen string
	for _, k := range g.Keys {
		if k.PublicKey != "" && k.InAgent {
			chosen = k.Name
			break
		}
	}
	if chosen == "" {
		for _, k := range g.Keys {
			if k.PublicKey != "" {
				chosen = k.Name
				break
			}
		}
	}
	if chosen == "" {
		a.openGitCreateSSH(g, true)
		return
	}
	pubPath := filepath.Join(a.Home, ".ssh", chosen+".pub")
	cfgPath := gitConfigPath(g, a.Home)
	a.BuildPlan(func(_ sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
		return ops.GitSSHSigningPlan(cfgPath, pubPath, a.detect("git"))
	}, a.proposeOrSay)
}

func gitConfigPath(g *inventory.GitState, home string) string {
	if g != nil && g.ConfigFile != "" {
		return g.ConfigFile
	}
	if home == "" {
		return ""
	}
	return filepath.Join(home, ".gitconfig")
}

func gitSigningEnabled(g *inventory.GitState) bool {
	return strings.EqualFold(gitSetting(g, "commit.gpgsign"), "true") && gitSetting(g, "user.signingkey") != ""
}

func sshHostCaption(h inventory.SSHHost, home string) string {
	var parts []string
	target := h.HostName
	if target == "" {
		target = h.Alias
	}
	if h.User != "" {
		target = h.User + "@" + target
	}
	if h.Port != "" && h.Port != "22" {
		target += ":" + h.Port
	}
	if target != "" {
		parts = append(parts, target)
	}
	if h.IdentityFile != "" {
		parts = append(parts, tilde(h.IdentityFile, home))
	}
	return strings.Join(parts, " · ")
}

func sshCheckBadge(pal Palette, res detect.SSHHostCheck) (string, style.Color, style.Color) {
	if res.OK {
		return locales.GitSSHCheckOk(), pal.SuccessSoft, pal.SuccessText
	}
	lower := strings.ToLower(res.Err)
	switch {
	case strings.Contains(lower, "permission denied"), strings.Contains(lower, "publickey"), strings.Contains(lower, "authentication"):
		return locales.GitSSHCheckAuth(), pal.WarningSoft, pal.WarningText
	case strings.Contains(lower, "host key"), strings.Contains(lower, "authenticity of host"), strings.Contains(lower, "known_hosts"):
		return locales.GitSSHCheckHostKey(), pal.WarningSoft, pal.WarningText
	case strings.Contains(lower, "timed out"), strings.Contains(lower, "deadline exceeded"), strings.Contains(lower, "timeout"):
		return locales.GitSSHCheckTimeout(), pal.WarningSoft, pal.WarningText
	default:
		return locales.GitSSHCheckFailed(), pal.DangerSoft, pal.DangerText
	}
}

// gitSetting is a global setting's value by its lower-case name; "" when
// not set.
func gitSetting(g *inventory.GitState, name string) string {
	if g == nil {
		return ""
	}
	for _, s := range g.Config {
		if s.Name == name {
			return s.Value
		}
	}
	return ""
}

// gitSettingName writes a setting as git's documentation does:
// init.defaultBranch, not init.defaultbranch, as git config lists it.
func gitSettingName(name string) string {
	if n, ok := map[string]string{
		"init.defaultbranch":         "init.defaultBranch",
		"commit.gpgsign":             "commit.gpgSign",
		"user.signingkey":            "user.signingkey",
		"gpg.ssh.allowedsignersfile": "gpg.ssh.allowedSignersFile",
	}[name]; ok {
		return n
	}
	return name
}

// gitHelperName names a credential helper for people.
func gitHelperName(h string) string {
	switch h {
	case "osxkeychain":
		return locales.GitHelperKeychain()
	case "manager", "manager-core", "credential-manager":
		return "Git Credential Manager"
	case "libsecret":
		return locales.GitHelperLibsecret()
	case "store":
		return locales.GitHelperStore()
	case "cache":
		return locales.GitHelperCache()
	}
	return h
}

func gitHelperCaption(h string) string {
	if h == "store" {
		return h + " · " + locales.GitHelperStorePlain()
	}
	return h + " · " + locales.GitHelperSecrets()
}

func prefixed(p, s string) string {
	if s == "" {
		return ""
	}
	return p + s
}

// packageUpdate tells a copy a package manager has an update for: "update
// 2.48.1".
func (a *App) packageUpdate(in inventory.Installation) (string, bool) {
	if _, p, ok := a.copyPackage(in); ok && p.Available != "" {
		return locales.PkgAvailable() + " " + p.Available, false
	}
	return "", false
}

// copyPackage finds the package that put a copy, and its manager, with
// the updates the online check found.
func (a *App) copyPackage(in inventory.Installation) (inventory.PackageManager, inventory.SystemPackage, bool) {
	st, ok := a.Snapshot.Tool("packages")
	if !ok || in.Source.Root == "" {
		return inventory.PackageManager{}, inventory.SystemPackage{}, false
	}
	for _, m := range st.PackageManagers {
		if m.ID != in.Source.Manager {
			continue
		}
		if checked, ok := a.PackageUpdates[m.Path]; ok {
			m = checked
		}
		for _, p := range m.Packages {
			if p.Path == in.Source.Root {
				return m, p, true
			}
		}
	}
	return inventory.PackageManager{}, inventory.SystemPackage{}, false
}

func (a *App) planGitSetupCredentialHelper(cfgPath string) {
	a.BuildPlan(func(_ sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
		p, ok, err := ops.GitSetupCredentialHelperPlan(cfgPath, a.detect("git"))
		if err != nil {
			return ops.Plan{}, err
		}
		if !ok {
			return ops.Plan{}, ops.ErrNoFix
		}
		return p, nil
	}, a.proposeOrSay)
}
