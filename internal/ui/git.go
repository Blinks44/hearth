package ui

import (
	"path/filepath"
	"slices"
	"strconv"
	"strings"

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
func (a *App) gitPageView(c *ui.Context, p page) {
	ui.Column(c).Fill().Children(func() {
		st, ok := a.toolState("git")
		if !ok {
			a.headerWith(c, p.title(), p.subtitle(), headerExtras{
				after: func() {
					ui.PrimaryButton(c.Key("git-forge-connect-hdr"), locales.ForgeConnectHost()).Height(controlHeight).Shrink(0).OnClick(func() {
						a.openForgeHostDialog(nil)
					})
				},
			})
			if len(a.ForgeHosts) > 0 || (st.Git != nil && len(a.undetectedForgeCLIHosts(st.Git)) > 0) {
				a.canvasScroll(c, "git-scroll", func() {
					ui.Column(c).Gap(18).Padding(22, 28, 24, 28).Children(func() {
						a.gitForgeHostsSection(c, st.Git)
						a.toolEmpty(c, "git", "Git")
					})
				})
				return
			}
			a.toolEmpty(c, "git", "Git")
			return
		}
		ins := st.Installations
		rows := listed(ins)
		active := inventory.TerminalCopy(ins)
		g := st.Git
		if g == nil {
			g = &inventory.GitState{}
		}
		brewPlan, offerBrewGit := a.homebrewGitPlan(ins, active)
		if offerBrewGit {
			a.headerWith(c, p.title(), p.subtitle(), headerExtras{
				before: func() {
					ui.Button(c.Key("git-forge-connect-hdr"), locales.ForgeConnectHost()).Height(controlHeight).Shrink(0).OnClick(func() {
						a.openForgeHostDialog(nil)
					})
				},
				after: func() {
					ui.PrimaryButton(c.Key("git-install-brew-hdr"), locales.GitInstallHomebrew()).Height(controlHeight).Shrink(0).OnClick(func() {
						a.Propose(brewPlan)
					})
				},
			})
		} else {
			a.headerWith(c, p.title(), p.subtitle(), headerExtras{
				after: func() {
					ui.PrimaryButton(c.Key("git-forge-connect-hdr"), locales.ForgeConnectHost()).Height(controlHeight).Shrink(0).OnClick(func() {
						a.openForgeHostDialog(nil)
					})
				},
			})
		}
		a.canvasScroll(c, "git-scroll", func() {
			ui.Column(c).Gap(18).Padding(22, 28, 24, 28).Children(func() {
				a.gitHeader(c, ins, rows, active, g)
				segments(c, "git-tabs", &a.gitTab, []segment{
					{locales.Installed(), strconv.Itoa(len(rows))},
					{locales.GitSettingsTab(), ""},
					{"PATH", ""},
				})
				switch a.gitTab {
				case 0:
					a.gitForgeHostsSection(c, g)
					columns(c, 12, func() {
						a.versionTable(c, ins, rows, active, a.packageUpdate)
						if slices.ContainsFunc(rows, func(i int) bool { return inventory.NeededBySystem(ins[i]) }) {
							toolNote(c, locales.GitSystemNote())
						}
						pathCard(c, "git", ins, active, a.Home)
					}, func() {
						a.gitSetupSummaryCard(c, g)
					})
				case 1:
					a.gitSetupTab(c, g)
				default:
					pathCard(c, "git", ins, active, a.Home)
				}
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
func (a *App) gitHeader(c *ui.Context, ins []inventory.Installation, rows []int, active int, g *inventory.GitState) {
	t := c.Theme()
	pal := Colors(t)
	subtitle := strings.Join(sourceNames(ins, rows, active), " · ")
	if g.GitHub != nil {
		subtitle = strings.TrimPrefix(subtitle+" · GitHub CLI "+g.GitHub.Version, " · ")
	}
	toolHead(c, "git", "Git", func() {}, subtitle, func() {
		stateCard(c, pal.TextFaint, locales.Installed(), locales.CopiesCount(len(rows)), strings.Join(sourceNames(ins, rows, -1), " · "))
		if active >= 0 {
			in := ins[active]
			stateCard(c, t.Success, locales.InTerminal(), copyVersion(in), whichCommand+" git → "+sourceName(in.Source))
		} else {
			stateCard(c, pal.TextFaint, locales.InTerminal(), "—", locales.NotInPath())
		}
		user := "—"
		if v := gitSetting(g, "user.name"); v != "" {
			user = v
		}
		userCaption := gitSetting(g, "user.email")
		if userCaption == "" {
			userCaption = tilde(g.ConfigFile, a.Home)
		}
		stateCard(c, pal.TextFaint, locales.GitUser(), user, userCaption)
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
func (a *App) gitSetupSummaryCard(c *ui.Context, g *inventory.GitState) {
	t, pal := c.Theme(), Colors(c.Theme())
	items, done := a.gitCheckItems(g)
	badgeBg, badgeFg := pal.WarningSoft, pal.WarningText
	if done == len(items) {
		badgeBg, badgeFg = pal.SuccessSoft, pal.SuccessText
	}
	aside := func() {
		aiTag(c, locales.GitSetupProgress(done, len(items)), badgeBg, badgeFg).Shrink(0)
	}
	listCardHeader(c, locales.GitSetupSummaryTitle(), aside, func() {
		for _, it := range items {
			dotColor := pal.WarningText
			subColor := pal.WarningText
			if it.ready {
				dotColor = t.Success
				subColor = pal.TextFaint
			}
			ui.Row(c.Key("git-summary-"+it.key)).Padding(9, 14).Gap(9).AlignItems(ui.Start).
				BorderWidth(0, 0, 1, 0).BorderColor(pal.Line).Children(func() {
				ui.Box(c).Size(8, 8).Radius(4).Background(dotColor).Margin(4, 0, 0, 0).Shrink(0)
				ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
					clipped(c, it.title).FontSize(12.5).FontWeight(600).TextColor(t.Text)
					clipped(c, it.detail).FontSize(11.5).TextColor(subColor)
				})
			})
		}
		ui.Row(c).Padding(12, 14).Children(func() {
			ui.Button(c.Key("git-open-setup-tab"), locales.GitOpenSetup()).Height(controlHeight).Grow(1).OnClick(func() {
				a.gitTab = 1
			})
		})
	})
}

// gitSetupTab renders the dedicated Git Settings tab: top readiness checklist
// and a balanced two-column grid below (Profile + Signing + Credentials on the
// left; SSH keys + SSH hosts on the right).
func (a *App) gitSetupTab(c *ui.Context, g *inventory.GitState) {
	a.gitReadinessChecklistCard(c, g)
	left := func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(14).Children(func() {
			a.gitProfileSettingsCard(c, g)
			a.gitSigningCard(c, g)
			a.gitCredentialsCard(c, g)
		})
	}
	right := func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(14).Children(func() {
			a.gitSSHKeysCard(c, g)
			a.gitSSHHostsCard(c, g)
		})
	}
	if narrow(c) {
		ui.Column(c).Gap(14).Children(func() {
			left()
			right()
		})
		return
	}
	ui.Row(c).Gap(16).AlignItems(ui.Start).Children(func() {
		left()
		right()
	})
}

func (a *App) gitReadinessChecklistCard(c *ui.Context, g *inventory.GitState) {
	t, pal := c.Theme(), Colors(c.Theme())
	items, done := a.gitCheckItems(g)
	badgeBg, badgeFg := pal.WarningSoft, pal.WarningText
	if done == len(items) {
		badgeBg, badgeFg = pal.SuccessSoft, pal.SuccessText
	}
	ui.Column(c).Gap(6).Children(func() {
		ui.Row(c).Padding(0, 4).Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Text(c, locales.GitChecklistTitle()).FontSize(13.5).FontWeight(600).TextColor(t.Text).SingleLine()
			if !narrow(c) {
				clipped(c, locales.GitChecklistHint()).FontSize(11.5).TextColor(pal.TextFaint).Grow(1).MinWidth(0)
			} else {
				ui.Spacer(c)
			}
			aiTag(c, locales.GitChecklistProgress(done, len(items)), badgeBg, badgeFg).Shrink(0)
		})
		ui.Column(c).Radius(12).Clip().Background(t.Background).BorderWidth(1).BorderColor(pal.Divider).Children(func() {
			tile := func(it gitCheckItem) {
				bg, border, dotColor, subColor := pal.Subtle, pal.Line, t.Success, t.TextMuted
				if !it.ready {
					bg, border, dotColor, subColor = pal.WarningSoft, pal.Divider, pal.WarningText, pal.WarningText
				}
				ui.Column(c.Key("git-check-"+it.key)).Grow(1).MinWidth(0).Padding(9, 11).Gap(6).
					Radius(8).Background(bg).Border(1, border).Children(func() {
					ui.Row(c).Gap(7).AlignItems(ui.Center).Children(func() {
						ui.Box(c).Size(7, 7).Radius(4).Background(dotColor).Shrink(0)
						clipped(c, it.title).FontSize(12).FontWeight(600).TextColor(t.Text).Grow(1).MinWidth(0)
					})
					ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
						clipped(c, it.detail).FontSize(11).TextColor(subColor).Grow(1).MinWidth(0)
						if !it.ready && it.cta != "" && it.onClick != nil {
							fn := it.onClick
							ui.Button(c.Key("git-check-btn-"+it.key), it.cta).Height(24).Shrink(0).OnClick(fn)
						}
					})
				})
			}
			if narrow(c) {
				ui.Column(c).Padding(12, 14).Gap(8).Children(func() {
					ui.Row(c).Gap(8).Children(func() {
						for _, it := range items[:3] {
							tile(it)
						}
					})
					ui.Row(c).Gap(8).Children(func() {
						for _, it := range items[3:] {
							tile(it)
						}
					})
				})
			} else {
				ui.Row(c).Padding(12, 14).Gap(10).Children(func() {
					for _, it := range items {
						tile(it)
					}
				})
			}
		})
	})
}

func (a *App) gitProfileSettingsCard(c *ui.Context, g *inventory.GitState) {
	pal := Colors(c.Theme())
	configPath := gitConfigPath(g, a.Home)
	configAside := func() {
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			if label := tilde(configPath, a.Home); label != "" {
				ui.Text(c, label).Font(FontMono).FontSize(11).TextColor(pal.TextFaint).SingleLine()
			}
			if !a.gitProfile.open && a.BuildPlan != nil && configPath != "" {
				ui.Button(c.Key("git-profile-edit"), locales.GitActionEdit()).Height(rowControlHeight).Shrink(0).OnClick(func() {
					a.openGitProfileEdit(g)
				})
			}
			if g.ConfigFile != "" && !g.ConfigMissing && a.canOpenFile() {
				iconButton(c.Key("open-gitconfig"), "external-link", locales.OpenFile(filepath.Base(g.ConfigFile))).
					OnClick(func() { a.openFile(c, g.ConfigFile) })
			}
		})
	}
	listCardHeader(c, locales.GitProfileCardTitle(), configAside, func() {
		if a.gitProfile.open {
			a.gitProfileInlineForm(c, configPath)
		}
		shownRows := 0
		for _, s := range g.Config {
			if a.gitProfile.open && (s.Name == "user.name" || s.Name == "user.email") {
				continue
			}
			listRow(c, gitSettingName(s.Name), true, s.Value, func() {})
			shownRows++
		}
		if shownRows == 0 && !a.gitProfile.open {
			cardNote(c, locales.GitNoSettings())
		}
		if g.Err != "" {
			cardNote(c, locales.GitConfigFailed(g.Err))
		}
	})
}

func (a *App) gitProfileInlineForm(c *ui.Context, configPath string) {
	pal := Colors(c.Theme())
	submit := func() {
		name := strings.TrimSpace(a.gitProfile.name)
		email := strings.TrimSpace(a.gitProfile.email)
		if name == "" || email == "" {
			a.gitProfile.err = locales.GitProfileValidationEmpty()
			return
		}
		if a.BuildPlan == nil {
			return
		}
		a.gitProfile.err = ""
		a.BuildPlan(func(_ sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
			return ops.GitProfilePlan(configPath, name, email, a.detect("git"))
		}, a.proposeThen(func() {
			a.gitProfile.open = false
		}))
	}
	ui.Column(c.Key("git-profile-form")).Padding(12, 14).Gap(10).Background(pal.Subtle).
		BorderWidth(0, 0, 1, 0).BorderColor(pal.Line).Children(func() {
		ui.Row(c).Gap(10).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
				ui.Text(c, "user.name").Font(FontMono).FontSize(11).TextColor(pal.TextFaint)
				ui.TextInput(c.Key("git-profile-name"), &a.gitProfile.name).
					Label("user.name").Placeholder(locales.GitProfileNamePlaceholder()).
					Height(32).AutoFocus().OnChange(func() {
					a.gitProfile.err = ""
					c.Invalidate()
				}).OnSubmit(submit)
			})
			ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
				ui.Text(c, "user.email").Font(FontMono).FontSize(11).TextColor(pal.TextFaint)
				ui.TextInput(c.Key("git-profile-email"), &a.gitProfile.email).
					Label("user.email").Placeholder(locales.GitProfileEmailPlaceholder()).
					Height(32).OnChange(func() {
					a.gitProfile.err = ""
					c.Invalidate()
				}).OnSubmit(submit)
			})
		})
		if a.gitProfile.err != "" {
			ui.Text(c, a.gitProfile.err).FontSize(11.5).TextColor(pal.DangerText).Wrap()
		}
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			clipped(c, locales.GitProfileEditHint()).FontSize(11).TextColor(pal.TextFaint).Grow(1).MinWidth(0)
			ui.Button(c.Key("git-profile-cancel"), locales.Cancel()).Height(rowControlHeight).OnClick(func() {
				a.gitProfile.open = false
				a.gitProfile.err = ""
			})
			ui.PrimaryButton(c.Key("git-profile-review"), locales.GitProfileReviewPlan()).Height(rowControlHeight).
				Disabled(a.BuildPlan == nil).OnClick(submit)
		})
	})
}

func (a *App) gitSigningCard(c *ui.Context, g *inventory.GitState) {
	pal := Colors(c.Theme())
	enabled := gitSigningEnabled(g)
	statusAside := func() {
		if enabled {
			aiTag(c, locales.GitSigningEnabledBadge(), pal.SuccessSoft, pal.SuccessText).Shrink(0)
		} else {
			aiTag(c, locales.GitSigningDisabledBadge(), pal.WarningSoft, pal.WarningText).Shrink(0)
		}
	}
	listCardHeader(c, locales.GitSigningCardTitle(), statusAside, func() {
		methodTitle := locales.GitSigningMethodSSH()
		if enabled && !strings.EqualFold(gitSetting(g, "gpg.format"), "ssh") {
			methodTitle = locales.GitSigningMethodGPG()
		}
		caption := locales.GitSigningSubDisabled()
		if enabled {
			caption = locales.GitSigningSubEnabled(tilde(gitSetting(g, "user.signingkey"), a.Home))
		}
		listRow(c, methodTitle, false, caption, func() {
			if !enabled && a.BuildPlan != nil {
				ui.Button(c.Key("git-signing-configure"), locales.GitSigningConfigureBtn()).Height(rowControlHeight).Shrink(0).OnClick(func() {
					a.triggerConfigureSigning(g)
				})
			}
		})
	})
}

func (a *App) gitCredentialsCard(c *ui.Context, g *inventory.GitState) {
	pal := Colors(c.Theme())
	listCard(c, locales.GitCredentials(), "credential.helper", func() {
		for i, h := range g.Helpers {
			helper := h
			listRow(c, gitHelperName(helper), false, gitHelperCaption(helper), func() {
				if helper == "store" {
					if plan, ok := ops.GitCredentialHelperPlan(a.detect("git")); ok {
						ui.Button(c.Key("git-cred-fix:"+strconv.Itoa(i)), locales.GitCredFixButton()).Height(rowControlHeight).Shrink(0).OnClick(func() { a.Propose(plan) })
					}
				} else {
					aiTag(c, locales.GitStatusReady(), pal.SuccessSoft, pal.SuccessText).Shrink(0)
				}
			})
		}
		if len(g.Helpers) == 0 {
			defaultHelper := ops.GitDefaultCredentialHelper()
			if defaultHelper != "" && a.BuildPlan != nil {
				cfgPath := gitConfigPath(g, a.Home)
				listRow(c, locales.GitCheckCredsMissing(), false, locales.GitNoHelper(), func() {
					ui.Button(c.Key("git-cred-setup"), locales.GitCredSetupButton(defaultHelper)).Height(rowControlHeight).Shrink(0).OnClick(func() {
						a.planGitSetupCredentialHelper(cfgPath)
					})
				})
			} else {
				cardNote(c, locales.GitNoHelper())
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
			listRow(c, "GitHub CLI "+gh.Version, false, caption, func() {
				if len(gh.Hosts) == 0 && a.OpenGitHubLogin != nil {
					ui.Button(c.Key("gh-sign-in"), locales.GitHubSignIn()).Height(rowControlHeight).Shrink(0).OnClick(func() {
						a.OpenGitHubLogin(func(err error) {
							if err != nil {
								a.planErr = err.Error()
							}
						})
					})
				}
			})
		} else if a.canInstallTool("gh") {
			listRow(c, "GitHub CLI", false, locales.GitNoGitHub(), func() { a.installToolIconButton(c, "gh") })
		}
	})
}

func (a *App) gitSSHKeysCard(c *ui.Context, g *inventory.GitState) {
	t, pal := c.Theme(), Colors(c.Theme())
	sshConfigPath, sshConfigLabel := a.sshConfigLocation(g)
	signingKey := gitSetting(g, "user.signingkey")

	sshAside := func() {
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			if !narrow(c) {
				ui.Text(c, locales.GitSSHAside()).Font(FontMono).FontSize(11).TextColor(pal.TextFaint).SingleLine()
			}
			if a.Home != "" && a.BuildPlan != nil {
				ui.PrimaryButton(c.Key("git-ssh-create"), locales.GitSSHCreateButton()).Height(rowControlHeight).Shrink(0).OnClick(func() {
					a.openGitCreateSSH(g, false)
				})
			}
			if sshConfigPath != "" && !g.SSHConfigMissing && a.canOpenFile() {
				iconButton(c.Key("open-ssh-config"), "external-link", locales.OpenFile(sshConfigLabel)).
					OnClick(func() { a.openFile(c, sshConfigPath) })
			}
		})
	}
	listCardHeader(c, locales.GitSSHKeys(), sshAside, func() {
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

			ui.Row(c.Key("ssh-key-"+key.Name)).Padding(10, 14).Gap(8).AlignItems(ui.Center).
				BorderWidth(0, 0, 1, 0).BorderColor(pal.Line).Children(func() {
				ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
					ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
						clipped(c, key.Name).Font(FontMono).FontSize(12.5).FontWeight(600).TextColor(t.Text)
						if kind != "" {
							aiTag(c, kind, pal.Subtle, t.TextMuted).Shrink(0)
						}
						if key.InAgent {
							aiTag(c, locales.GitSSHInAgent(), pal.SuccessSoft, pal.SuccessText).Shrink(0)
						} else {
							aiTag(c, locales.GitSSHNotInAgent(), pal.WarningSoft, pal.WarningText).Shrink(0)
						}
						if isSigning {
							aiTag(c, locales.GitSSHSigningTag(), pal.InfoSoft, pal.InfoText).Shrink(0)
						}
					})
					clipped(c, strings.Join(caption, " · ")).FontSize(11.5).TextColor(pal.TextFaint)
				})
				ui.Row(c).Gap(6).AlignItems(ui.Center).Shrink(0).Children(func() {
					if !key.InAgent && a.Home != "" && (a.BuildPlan != nil || a.OpenSSHAdd != nil) {
						btnLabel := locales.GitSSHAddAgentBtn()
						if ops.SSHUsesKeychain() {
							btnLabel = locales.GitSSHAddKeychainBtn()
						}
						ui.Button(c.Key("ssh-add:"+key.Name), btnLabel).Height(rowControlHeight).Shrink(0).OnClick(func() {
							a.triggerSSHAdd(key.Name)
						})
					}
					if pub != "" {
						iconButton(c.Key("copy-pub:"+key.Name), "copy", locales.GitCopyPublicKey()).OnClick(func() {
							c.WriteClipboard(pub)
							c.Toast(locales.GitPublicKeyCopied())
						})
						ui.Button(c.Key("publish-pub:"+key.Name), locales.GitSSHPublishBtn()).Height(rowControlHeight).Shrink(0).OnClick(func() {
							a.openGitPublishSSH(key.Name, pub)
						})
					}
				})
			})
		}
		if len(g.Keys) == 0 {
			cardNote(c, locales.GitNoSSHKeys())
		}
		ui.Row(c).Padding(10, 14).Children(func() {
			ui.Column(c).Grow(1).Padding(8, 10).Radius(8).Background(pal.Subtle).Border(1, pal.Line).Children(func() {
				ui.Text(c, locales.GitSSHPrivacyNote()).FontSize(11).TextColor(pal.TextFaint).Wrap()
			})
		})
	})
}

func (a *App) gitSSHHostsCard(c *ui.Context, g *inventory.GitState) {
	pal := Colors(c.Theme())
	sshConfigPath, sshConfigLabel := a.sshConfigLocation(g)
	sshHostsAside := func() {
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Text(c, sshConfigLabel).Font(FontMono).FontSize(11).TextColor(pal.TextFaint).SingleLine()
			if sshConfigPath != "" && !g.SSHConfigMissing && a.canOpenFile() {
				iconButton(c.Key("open-ssh-config-hosts"), "external-link", locales.OpenFile(sshConfigLabel)).
					OnClick(func() { a.openFile(c, sshConfigPath) })
			}
		})
	}
	listCardHeader(c, locales.GitSSHHosts(), sshHostsAside, func() {
		for _, host := range g.Hosts {
			h := host
			caption := sshHostCaption(h, a.Home)
			listRow(c, h.Alias, true, caption, func() {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					st := a.sshChecks[h.Alias]
					if st.checking {
						aiTag(c, locales.GitSSHChecking(), pal.InfoSoft, pal.InfoText).Shrink(0)
					} else if st.done {
						label, bg, fg := sshCheckBadge(pal, st.result)
						tag := aiTag(c, label, bg, fg).Shrink(0)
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
					if a.CheckSSHHost != nil {
						alias := h.Alias
						ui.Button(c.Key("ssh-test:"+alias), locales.GitSSHCheck()).Height(rowControlHeight).Shrink(0).Disabled(st.checking).OnClick(func() {
							if a.sshChecks == nil {
								a.sshChecks = map[string]sshCheckState{}
							}
							a.sshChecks[alias] = sshCheckState{checking: true}
							a.CheckSSHHost(alias, func(res detect.SSHHostCheck) {
								if a.sshChecks == nil {
									a.sshChecks = map[string]sshCheckState{}
								}
								a.sshChecks[alias] = sshCheckState{done: true, result: res}
							})
						})
					}
				})
			})
		}
		if len(g.Hosts) == 0 {
			cardNote(c, locales.GitSSHNoHosts())
		}
	})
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

func sshCheckBadge(pal Palette, res detect.SSHHostCheck) (string, ui.Color, ui.Color) {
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
