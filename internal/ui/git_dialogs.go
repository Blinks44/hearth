package ui

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/locales"
)

const (
	githubSSHNewURL = "https://github.com/settings/ssh/new"
	gitlabSSHNewURL = "https://gitlab.com/-/user_settings/ssh_keys"
)

type gitProfileEditState struct {
	open  bool
	name  string
	email string
	err   string
}

type gitCreateSSHDialog struct {
	open             bool
	keyName          string
	email            string
	passphrase       string
	addToAgent       bool
	configureSigning bool
	err              string
}

type gitPublishSSHDialog struct {
	open      bool
	keyName   string
	publicKey string
}

func (a *App) openGitProfileEdit(g *inventory.GitState) {
	a.gitProfile = gitProfileEditState{
		open:  true,
		name:  gitSetting(g, "user.name"),
		email: gitSetting(g, "user.email"),
	}
	a.Notify()
}

func (a *App) openGitCreateSSH(g *inventory.GitState, forceSigning bool) {
	name := suggestSSHKeyName(g)
	signingOn := forceSigning || !gitSigningEnabled(g)
	a.gitCreateSSH = gitCreateSSHDialog{
		open:             true,
		keyName:          name,
		email:            gitSetting(g, "user.email"),
		passphrase:       "",
		addToAgent:       true,
		configureSigning: signingOn,
	}
	a.Notify()
}

func (a *App) openGitPublishSSH(name, publicKey string) {
	a.gitPublishSSH = gitPublishSSHDialog{
		open:      true,
		keyName:   name,
		publicKey: publicKey,
	}
	a.Notify()
}

func suggestSSHKeyName(g *inventory.GitState) string {
	exists := func(candidate string) bool {
		if g == nil {
			return false
		}
		for _, k := range g.Keys {
			if strings.EqualFold(k.Name, candidate) {
				return true
			}
		}
		return false
	}
	for _, base := range []string{"id_ed25519", "id_ed25519_github", "id_ed25519_work"} {
		if !exists(base) {
			return base
		}
	}
	for i := 2; i <= 99; i++ {
		cand := "id_ed25519_" + strconv.Itoa(i)
		if !exists(cand) {
			return cand
		}
	}
	return "id_ed25519_new"
}

func (a *App) currentGitState() *inventory.GitState {
	if st, ok := a.toolState("git"); ok && st.Git != nil {
		return st.Git
	}
	return &inventory.GitState{}
}

func (a *App) gitCreateSSHKeyDialog() {
	d := &a.gitCreateSSH
	openSig := boundSignal(
		func() bool { a.readGeneral(); return d.open },
		func(v bool) {
			d.open = v
			if !v {
				d.passphrase = ""
			}
			a.Notify()
		},
	)

	dialogBase(openSig, func(backdrop, panel ui.Element) {
		panelW := float32(600)
		if narrowPeek() {
			panelW = 560
		}
		styleDialogPanel(backdrop, panel, panelW)

		keyNameSig := ui.NewSignal(d.keyName)
		emailSig := ui.NewSignal(d.email)
		passSig := ui.NewSignal(d.passphrase)
		agentSig := ui.NewSignal(d.addToAgent)
		signSig := ui.NewSignal(d.configureSigning)
		ui.Watch(func() [2]string {
			a.readGeneral()
			return [2]string{d.keyName, d.passphrase}
		}, func(v, _ [2]string) {
			keyNameSig.Set(v[0])
			passSig.Set(v[1])
		})

		validateName := func() (string, string) {
			a.readGeneral()
			a.readSnap()
			g := a.currentGitState()
			trimmedName := strings.TrimSpace(d.keyName)
			nameErr := ""
			if err := ops.ValidateSSHKeyName(trimmedName); err != nil {
				nameErr = err.Error()
			} else {
				for _, k := range g.Keys {
					if strings.EqualFold(k.Name, trimmedName) {
						nameErr = locales.GitSSHCreateNameExists()
						break
					}
				}
			}
			return trimmedName, nameErr
		}

		canSubmitFn := func() bool {
			_, nameErr := validateName()
			return nameErr == "" && a.Home != "" && a.BuildPlan != nil
		}

		submit := func() {
			trimmedName, nameErr := validateName()
			if nameErr != "" || a.Home == "" || a.BuildPlan == nil {
				if nameErr != "" {
					d.err = nameErr
					a.Notify()
				}
				return
			}
			g := a.currentGitState()
			opts := ops.SSHCreateKeyOptions{
				Home:             a.Home,
				ConfigFile:       gitConfigPath(g, a.Home),
				KeyName:          trimmedName,
				Email:            strings.TrimSpace(d.email),
				Passphrase:       d.passphrase,
				AddToAgent:       d.addToAgent,
				ConfigureSigning: d.configureSigning,
			}
			d.passphrase = ""
			d.err = ""
			d.open = false
			a.Notify()
			createdName := trimmedName
			a.BuildPlan(func(_ sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
				return ops.SSHCreateKeyPlan(opts, a.detect("git"))
			}, a.proposeThen(func() {
				if a.op != nil {
					a.op.open = false
					a.NotifyOps()
				}
				a.openGitPublishSSH(createdName, "")
			}))
		}

		panel.Children(func() {
			// Header
			ui.Row().Style(s.Padding(16, dialogPadX, 14, dialogPadX), s.Gap(12), s.Align(s.Center), s.Width(s.Fill), s.BorderColor(pal.Line), s.BorderWidth(0, 0, 1, 0)).Children(func() {
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
					ui.Text(locales.GitSSHCreateTitle()).Style(s.FontSize(dialogTitlePx), s.FontWeight(600))
					ui.Text(locales.GitSSHCreateSubtitle()).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
				})
				dialogCloseButton("git-create-ssh-x", locales.Cancel(), func() {
					d.passphrase = ""
					d.open = false
					a.Notify()
				})
			})

			// Body
			ui.ScrollView().Key("git-create-ssh-body").Style(s.MaxHeight(480)).Children(func() {
				ui.Column().Style(s.Padding(16, dialogPadX), s.Gap(12)).Children(func() {
					// Filename + email row
					ui.Row().Style(s.Gap(12), s.Align(s.Start)).Children(func() {
						ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(5)).Children(func() {
							ui.Text(locales.GitSSHCreateNameLabel()).Style(s.FontSize(12), s.FontWeight(600))
							ui.TextInput(keyNameSig).
								OnChange(func() { d.keyName = keyNameSig.Peek(); d.err = ""; a.Notify() }).
								OnSubmit(submit).Key("git-ssh-name").
								Label(locales.GitSSHCreateNameLabel()).
								Style(s.Font(FontMono), s.Height(controlHeight)).AutoFocus()
							ui.Dynamic(func() {
								trimmedName, nameErr := validateName()
								if nameErr != "" {
									ui.Text(nameErr).Style(s.FontSize(11), s.TextColor(pal.DangerText))
								} else if trimmedName != "" {
									ui.Text(locales.GitSSHCreateNameFree("~/.ssh/"+trimmedName)).Style(s.FontSize(11), s.TextColor(pal.SuccessText), s.SingleLine(true))
								}
							})
						})
						ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(5)).Children(func() {
							ui.Text(locales.GitSSHCreateEmailLabel()).Style(s.FontSize(12), s.FontWeight(600))
							ui.TextInput(emailSig).
								OnChange(func() { d.email = emailSig.Peek(); a.Notify() }).
								Placeholder(locales.GitProfileEmailPlaceholder()).
								OnSubmit(submit).Key("git-ssh-email").
								Label(locales.GitSSHCreateEmailLabel()).
								Style(s.Height(controlHeight))
							ui.Text(locales.GitSSHCreateEmailHint()).Style(s.FontSize(11), s.TextColor(pal.TextFaint), s.SingleLine(true))
						})
					})

					// Optional passphrase input (masked)
					ui.Column().Style(s.Gap(5)).Children(func() {
						ui.Text(locales.GitSSHCreatePassLabel()).Style(s.FontSize(12), s.FontWeight(600))
						ui.TextInput(passSig).
							OnChange(func() { d.passphrase = passSig.Peek(); a.Notify() }).
							Placeholder(locales.GitSSHCreatePassPlaceholder()).
							Password(true).OnSubmit(submit).Key("git-ssh-passphrase").
							Label(locales.GitSSHCreatePassLabel()).
							Style(s.Height(34))
						ui.Text(locales.GitSSHCreatePassHint()).Style(s.FontSize(11), s.TextColor(pal.TextFaint))
					})

					// Option 1: Keychain / ssh-agent
					agentTitle := locales.GitSSHCreateOptAgent()
					agentDesc := locales.GitSSHCreateOptAgentDesc()
					if ops.SSHUsesKeychain() {
						agentTitle = locales.GitSSHCreateOptKeychain()
						agentDesc = locales.GitSSHCreateOptKeychainDesc()
					}
					gitWizardOptionCard("git-ssh-opt-agent", agentSig, agentTitle, agentDesc, func() {
						d.addToAgent = agentSig.Peek()
						a.Notify()
					})

					// Option 2: Verified commit signing
					gitWizardOptionCard("git-ssh-opt-signing", signSig,
						locales.GitSSHCreateOptSigning(), locales.GitSSHCreateOptSigningDesc(), func() {
							d.configureSigning = signSig.Peek()
							a.Notify()
						})

					// Live step preview (never reveals passphrase)
					ui.Column().Style(s.Gap(6)).Children(func() {
						ui.Text(locales.GitSSHCreatePreviewLabel()).Style(s.FontSize(11.5), s.FontWeight(600), s.TextColor(s.Palette.TextMuted))
						ui.Column().Style(s.Padding(10, 12), s.Gap(3), s.Radius(8), s.Background(pal.Subtle), s.BorderWidth(1), s.BorderColor(pal.Line)).Children(func() {
							ui.Dynamic(func() {
								a.readGeneral()
								lines := gitCreateSSHPreviewLines(
									strings.TrimSpace(d.keyName),
									strings.TrimSpace(d.email),
									d.passphrase != "",
									d.addToAgent,
									d.configureSigning,
								)
								for i, line := range lines {
									ui.Textf("%d. %s", i+1, line).Style(s.Font(FontMono), s.FontSize(10.5), s.TextColor(s.Palette.Text))
								}
							})
						})
					})

					ui.Show(func() bool {
						a.readGeneral()
						return d.err != ""
					}, func() {
						ui.Text(func() string {
							a.readGeneral()
							return d.err
						}).Style(s.FontSize(11.5), s.TextColor(pal.DangerText))
					})
				})
			})

			// Footer
			ui.Row().Style(s.Gap(actionButtonGap), s.Padding(12, dialogPadX), s.Align(s.Center), s.BorderColor(pal.Line), s.BorderWidth(1, 0, 0, 0)).Children(func() {
				clipped(locales.GitSSHCreateFooterNote()).Style(s.FontSize(11), s.TextColor(pal.TextFaint), s.Grow(1), s.MinWidth(0))
				ui.Button(locales.Cancel()).Key("git-create-ssh-cancel").Style(s.Height(controlHeight)).OnClick(func() {
					d.passphrase = ""
					d.open = false
					a.Notify()
				})
				ui.PrimaryButton(locales.GitProfileReviewPlan()).Key("git-create-ssh-submit").Style(s.Height(controlHeight)).
					Disabled(func() bool { return !canSubmitFn() }).OnClick(submit)
			})
		})
	})
}

func gitWizardOptionCard(key string, checked *ui.Signal[bool], title, desc string, onChange func()) {
	ui.Row().Key(key).Style(s.Padding(10, 12), s.Gap(10), s.Align(s.Start), s.Radius(8), s.Background(pal.Subtle), s.BorderWidth(1), s.BorderColor(pal.Line)).Children(func() {
		chk := ui.Checkbox(checked, "").Key(key + "-chk").Label(title)
		if onChange != nil {
			chk.OnChange(onChange)
		}
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			ui.Text(title).Style(s.FontSize(12.5), s.FontWeight(600), s.TextColor(s.Palette.Text))
			ui.Text(desc).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
		})
	})
}

func gitCreateSSHPreviewLines(keyName, email string, hasPassphrase, addToAgent, configureSigning bool) []string {
	if keyName == "" {
		keyName = "id_ed25519"
	}
	keyPath := "~/.ssh/" + keyName
	passDisplay := `""`
	if hasPassphrase {
		passDisplay = inventory.Hidden
	}
	keygen := "ssh-keygen -t ed25519"
	if email != "" {
		keygen += fmt.Sprintf(" -C %q", email)
	}
	keygen += fmt.Sprintf(" -f %s -N %s", keyPath, passDisplay)

	lines := []string{keygen}
	if addToAgent {
		if ops.SSHUsesKeychain() {
			lines = append(lines,
				"ssh-add --apple-use-keychain "+keyPath,
				locales.GitSSHCreatePlanStepConfig(),
			)
		} else {
			lines = append(lines, "ssh-add "+keyPath)
		}
	}
	if configureSigning {
		lines = append(lines, locales.GitSSHCreatePlanStepSigning())
	}
	return lines
}

func (a *App) gitPublishSSHKeyDialog() {
	d := &a.gitPublishSSH
	openSig := boundSignal(
		func() bool { a.readGeneral(); return d.open },
		func(v bool) { d.open = v; a.Notify() },
	)

	dialogBase(openSig, func(backdrop, panel ui.Element) {
		c := ui.Current()
		panelW := float32(604)
		if narrowPeek() {
			panelW = 560
		}
		styleDialogPanel(backdrop, panel, panelW)

		resolvePub := func() string {
			a.readGeneral()
			a.readSnap()
			pub := d.publicKey
			if pub == "" && d.keyName != "" {
				g := a.currentGitState()
				for _, k := range g.Keys {
					if k.Name == d.keyName && k.PublicKey != "" {
						pub = k.PublicKey
						d.publicKey = pub
						break
					}
				}
			}
			return pub
		}

		pubPath := "~/.ssh/" + d.keyName + ".pub"
		if a.Home != "" && d.keyName != "" {
			pubPath = tilde(filepath.Join(a.Home, ".ssh", d.keyName+".pub"), a.Home)
		}

		panel.Children(func() {
			// Header
			ui.Row().Style(s.Padding(16, dialogPadX, 14, dialogPadX), s.Gap(12), s.Align(s.Center), s.Width(s.Fill), s.BorderColor(pal.Line), s.BorderWidth(0, 0, 1, 0)).Children(func() {
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
					ui.Text(locales.GitPublishTitle()).Style(s.FontSize(dialogTitlePx), s.FontWeight(600))
					ui.Text(locales.GitPublishSubtitle(pubPath)).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
				})
				dialogCloseButton("git-publish-ssh-x", locales.GitPublishDone(), func() {
					d.open = false
					a.Notify()
				})
			})

			// Body
			ui.Column().Style(s.Padding(16, dialogPadX), s.Gap(14)).Children(func() {
				// Public key block
				ui.Column().Style(s.Gap(6)).Children(func() {
					ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
						ui.Text(locales.GitPublishKeyLabel()).Style(s.FontSize(12), s.FontWeight(600), s.Grow(1))
						aiTag(locales.GitPublishKeyBadge(), pal.SuccessSoft, pal.SuccessText).Style(s.NoShrink(true))
					})
					ui.Row().Style(s.Padding(10, 12), s.Gap(10), s.Align(s.Center), s.Radius(8), s.Background(pal.Subtle), s.BorderWidth(1), s.BorderColor(pal.Line)).Children(func() {
						ui.Dynamic(func() {
							pub := resolvePub()
							if pub != "" {
								ui.Text(pub).Style(s.Font(FontMono), s.FontSize(11), s.TextColor(s.Palette.Text), s.Grow(1), s.MinWidth(0))
							} else {
								ui.Text(locales.GitPublishLoading()).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Grow(1), s.MinWidth(0))
							}
						})
						ui.PrimaryButton(locales.GitPublishCopyBtn()).Key("git-publish-copy").Style(s.Height(controlHeight), s.NoShrink(true)).
							Disabled(func() bool { return resolvePub() == "" }).OnClick(func() {
							pub := resolvePub()
							if pub == "" {
								return
							}
							c.WriteClipboard(pub)
							c.Toast(locales.GitPublicKeyCopied())
						})
					})
				})

				// Host links
				ui.Column().Style(s.Gap(8)).Children(func() {
					ui.Text(locales.GitPublishWhereLabel()).Style(s.FontSize(12), s.FontWeight(600))
					gitPublishTargetRow("github-auth",
						locales.GitPublishGitHubAuthTitle(), "github.com/settings/ssh/new",
						locales.GitPublishGitHubAuthDesc(), githubSSHNewURL)
					gitPublishTargetRow("github-sign",
						locales.GitPublishGitHubSignTitle(), "github.com/settings/ssh/new",
						locales.GitPublishGitHubSignDesc(), githubSSHNewURL)
					gitPublishTargetRow("gitlab-ssh",
						locales.GitPublishGitLabTitle(), "gitlab.com/-/user_settings/ssh_keys",
						locales.GitPublishGitLabDesc(), gitlabSSHNewURL)
				})
			})

			// Footer
			ui.Row().Style(s.Gap(actionButtonGap), s.Padding(12, dialogPadX), s.Align(s.Center), s.BorderColor(pal.Line), s.BorderWidth(1, 0, 0, 0)).Children(func() {
				clipped(locales.GitPublishFooterHint()).Style(s.FontSize(11), s.TextColor(pal.TextFaint), s.Grow(1), s.MinWidth(0))
				ui.Button(locales.GitPublishDone()).Key("git-publish-done").Style(s.Height(controlHeight)).OnClick(func() {
					d.open = false
					a.Notify()
				})
			})
		})
	})
}

func gitPublishTargetRow(key, title, shortURL, desc, targetURL string) {
	c := ui.Current()
	ui.Row().Key("publish-target-"+key).Style(s.Padding(10, 12), s.Gap(10), s.Align(s.Center), s.Radius(8), s.Background(pal.Subtle), s.BorderWidth(1), s.BorderColor(pal.Line)).Children(func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Text(title).Style(s.FontSize(12.5), s.FontWeight(600), s.TextColor(s.Palette.Text), s.SingleLine(true))
				clipped(shortURL).Style(s.Font(FontMono), s.FontSize(10.5), s.TextColor(pal.TextFaint), s.Grow(1), s.MinWidth(0))
			})
			ui.Text(desc).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
		})
		ui.Button(locales.GitPublishOpenLink()).Key("open-"+key).Style(s.Height(rowControlHeight), s.NoShrink(true)).OnClick(func() {
			c.OpenURL(targetURL)
		})
	})
}
