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
	"github.com/Blinks44/hearth/locales"
)

// gitPage is Git's page in the Tools section.
const gitPage = "/tools/git"

type sshCheckState struct {
	checking bool
	done     bool
	result   detect.SSHHostCheck
}

// gitPageView is Git's page: the copies and how the terminal finds git,
// the user's global settings, the credential helpers and GitHub CLI, the
// configured SSH hosts with on-demand connection checks, and SSH keys by name.
func (a *App) gitPageView(c *ui.Context, p page) {
	ui.Column(c).Fill().Children(func() {
		st, ok := a.toolState("git")
		if !ok {
			a.header(c, p.title(), p.subtitle())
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
				after: func() {
					ui.PrimaryButton(c.Key("git-install-brew-hdr"), locales.GitInstallHomebrew()).Height(controlHeight).Shrink(0).OnClick(func() {
						a.Propose(brewPlan)
					})
				},
			})
		} else {
			a.header(c, p.title(), p.subtitle())
		}
		ui.Scroll(c).Grow(1).Children(func() {
			ui.Column(c).Gap(18).Padding(22, 28, 24, 28).Children(func() {
				a.gitHeader(c, ins, rows, active, g)
				segments(c, "git-tabs", &a.gitTab, []segment{
					{locales.Installed(), strconv.Itoa(len(rows))},
					{locales.GitSettingsTab(), ""},
					{"PATH", ""},
				})
				switch a.gitTab {
				case 0:
					columns(c, 12, func() {
						if offerBrewGit && active >= 0 {
							infoBanner(c, locales.GitAppleBanner(copyVersion(ins[active])), func() {
								ui.Button(c.Key("git-install-brew-banner"), locales.GitInstallHomebrew()).Height(rowControlHeight).Shrink(0).OnClick(func() {
									a.Propose(brewPlan)
								})
							})
						}
						a.versionTable(c, ins, rows, active, a.packageUpdate)
						if slices.ContainsFunc(rows, func(i int) bool { return inventory.NeededBySystem(ins[i]) }) {
							toolNote(c, locales.GitSystemNote())
						}
						pathCard(c, "git", ins, active, a.Home)
					}, func() { a.gitCards(c, g) })
				case 1:
					columns(c, 14, func() { a.gitCards(c, g) }, nil)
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

// gitCards are the global settings, the credentials, the SSH hosts and the SSH keys.
func (a *App) gitCards(c *ui.Context, g *inventory.GitState) {
	t := c.Theme()
	pal := Colors(t)
	configAside := func() {
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			if label := tilde(g.ConfigFile, a.Home); label != "" {
				ui.Text(c, label).Font(FontMono).FontSize(11).TextColor(pal.TextFaint).SingleLine()
			}
			if g.ConfigFile != "" && !g.ConfigMissing && a.canOpenFile() {
				iconButton(c.Key("open-gitconfig"), "external-link", locales.OpenFile(filepath.Base(g.ConfigFile))).
					OnClick(func() { a.openFile(c, g.ConfigFile) })
			}
		})
	}
	listCardHeader(c, locales.GitGlobal(), configAside, func() {
		for _, s := range g.Config {
			listRow(c, gitSettingName(s.Name), true, s.Value, func() {})
		}
		if len(g.Config) == 0 {
			cardNote(c, locales.GitNoSettings())
		}
		if g.Err != "" {
			cardNote(c, locales.GitConfigFailed(g.Err))
		}
	})
	listCard(c, locales.GitCredentials(), "credential.helper", func() {
		for i, h := range g.Helpers {
			helper := h
			listRow(c, gitHelperName(helper), false, gitHelperCaption(helper), func() {
				if helper == "store" {
					if plan, ok := ops.GitCredentialHelperPlan(a.detect("git")); ok {
						ui.Button(c.Key("git-cred-fix:"+strconv.Itoa(i)), locales.GitCredFixButton()).Height(rowControlHeight).Shrink(0).OnClick(func() { a.Propose(plan) })
					}
				}
			})
		}
		if len(g.Helpers) == 0 {
			cardNote(c, locales.GitNoHelper())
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
	sshConfigPath := g.SSHConfigFile
	if sshConfigPath == "" && a.Home != "" && !g.SSHConfigMissing {
		sshConfigPath = filepath.Join(a.Home, ".ssh", "config")
	}
	sshConfigLabel := "~/.ssh/config"
	if sshConfigPath != "" {
		sshConfigLabel = tilde(sshConfigPath, a.Home)
	}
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
	sshAside := func() {
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Text(c, locales.GitSSHAside()).Font(FontMono).FontSize(11).TextColor(pal.TextFaint).SingleLine()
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
			pub := key.PublicKey
			listRow(c, key.Name, true, strings.Join(caption, " · "), func() {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					ui.Text(c, kind).Font(FontMono).FontSize(10.5).TextColor(pal.TextFaint).SingleLine()
					if !key.InAgent && a.OpenSSHAdd != nil && a.Home != "" {
						keyPath := filepath.Join(a.Home, ".ssh", key.Name)
						ui.Button(c.Key("ssh-add:"+key.Name), locales.GitSSHAdd()).Height(rowControlHeight).Shrink(0).OnClick(func() {
							a.OpenSSHAdd(keyPath, func(err error) {
								if err != nil {
									a.planErr = err.Error()
								}
							})
						})
					}
					if pub != "" {
						iconButton(c.Key("copy-pub:"+key.Name), "copy", locales.GitCopyPublicKey()).OnClick(func() {
							c.WriteClipboard(pub)
							c.Toast(locales.GitPublicKeyCopied())
						})
					}
				})
			})
		}
		if len(g.Keys) == 0 {
			cardNote(c, locales.GitNoSSHKeys())
		}
	})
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
	if n, ok := map[string]string{"init.defaultbranch": "init.defaultBranch", "commit.gpgsign": "commit.gpgSign"}[name]; ok {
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
