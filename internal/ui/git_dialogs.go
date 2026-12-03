package ui

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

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
}

func (a *App) openGitPublishSSH(name, publicKey string) {
	a.gitPublishSSH = gitPublishSSHDialog{
		open:      true,
		keyName:   name,
		publicKey: publicKey,
	}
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

func (a *App) gitCreateSSHKeyDialog(c *ui.Context) {
	d := &a.gitCreateSSH
	if !d.open {
		return
	}
	t, pal := c.Theme(), Colors(c.Theme())
	g := a.currentGitState()
	trimmedName := strings.TrimSpace(d.keyName)
	trimmedEmail := strings.TrimSpace(d.email)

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
	canSubmit := nameErr == "" && a.Home != "" && a.BuildPlan != nil

	submit := func() {
		if !canSubmit {
			if nameErr != "" {
				d.err = nameErr
			}
			return
		}
		opts := ops.SSHCreateKeyOptions{
			Home:             a.Home,
			ConfigFile:       gitConfigPath(g, a.Home),
			KeyName:          trimmedName,
			Email:            trimmedEmail,
			Passphrase:       d.passphrase,
			AddToAgent:       d.addToAgent,
			ConfigureSigning: d.configureSigning,
		}
		d.passphrase = ""
		d.err = ""
		d.open = false
		createdName := trimmedName
		a.BuildPlan(func(_ sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
			return ops.SSHCreateKeyPlan(opts, a.detect("git"))
		}, a.proposeThen(func() {
			if a.op != nil {
				a.op.open = false
			}
			a.openGitPublishSSH(createdName, "")
		}))
	}

	panelW := float32(600)
	if narrow(c) {
		panelW = 560
	}

	dialogBase(c.Key("git-create-ssh-dialog"), &d.open, func(backdrop, panel ui.Element) {
		backdrop.Background(ui.RGBA(0, 0, 0, 0.28))
		panel.Width(panelW).Radius(12).Clip().Background(t.Background).BorderWidth(1).BorderColor(pal.Divider).
			Shadow(0, 12, 32, 0, ui.RGBA(0, 0, 0, 0.18))

		// Header
		ui.Row(c).Padding(18, 22, 12, 22).Gap(12).AlignItems(ui.Start).
			BorderWidth(0, 0, 1, 0).BorderColor(pal.Line).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
				ui.Text(c, locales.GitSSHCreateTitle()).FontSize(16).FontWeight(600)
				ui.Text(c, locales.GitSSHCreateSubtitle()).FontSize(12).TextColor(t.TextMuted).Wrap()
			})
			iconButton(c.Key("git-create-ssh-x"), "x", locales.Cancel()).OnClick(func() {
				d.passphrase = ""
				d.open = false
			})
		})

		// Body
		ui.Scroll(c.Key("git-create-ssh-body")).MaxHeight(480).Children(func() {
			ui.Column(c).Padding(16, 22, 16, 22).Gap(12).Children(func() {
				// Filename + email row
				ui.Row(c).Gap(12).AlignItems(ui.Start).Children(func() {
					ui.Column(c).Grow(1).MinWidth(0).Gap(5).Children(func() {
						ui.Text(c, locales.GitSSHCreateNameLabel()).FontSize(12).FontWeight(600)
						ui.TextInput(c.Key("git-ssh-name"), &d.keyName).
							Label(locales.GitSSHCreateNameLabel()).
							Font(FontMono).Height(34).AutoFocus().
							OnChange(func() {
								d.err = ""
								c.Invalidate()
							}).OnSubmit(submit)
						if nameErr != "" {
							ui.Text(c, nameErr).FontSize(11).TextColor(pal.DangerText).Wrap()
						} else if trimmedName != "" {
							ui.Text(c, locales.GitSSHCreateNameFree("~/.ssh/"+trimmedName)).FontSize(11).TextColor(pal.SuccessText).SingleLine()
						}
					})
					ui.Column(c).Grow(1).MinWidth(0).Gap(5).Children(func() {
						ui.Text(c, locales.GitSSHCreateEmailLabel()).FontSize(12).FontWeight(600)
						ui.TextInput(c.Key("git-ssh-email"), &d.email).
							Label(locales.GitSSHCreateEmailLabel()).
							Placeholder(locales.GitProfileEmailPlaceholder()).
							Height(34).OnChange(c.Invalidate).OnSubmit(submit)
						ui.Text(c, locales.GitSSHCreateEmailHint()).FontSize(11).TextColor(pal.TextFaint).SingleLine()
					})
				})

				// Optional passphrase input (masked)
				ui.Column(c).Gap(5).Children(func() {
					ui.Text(c, locales.GitSSHCreatePassLabel()).FontSize(12).FontWeight(600)
					ui.TextInput(c.Key("git-ssh-passphrase"), &d.passphrase).
						Label(locales.GitSSHCreatePassLabel()).
						Placeholder(locales.GitSSHCreatePassPlaceholder()).
						Password().Height(34).OnChange(c.Invalidate).OnSubmit(submit)
					ui.Text(c, locales.GitSSHCreatePassHint()).FontSize(11).TextColor(pal.TextFaint).Wrap()
				})

				// Option 1: Keychain / ssh-agent
				agentTitle := locales.GitSSHCreateOptAgent()
				agentDesc := locales.GitSSHCreateOptAgentDesc()
				if ops.SSHUsesKeychain() {
					agentTitle = locales.GitSSHCreateOptKeychain()
					agentDesc = locales.GitSSHCreateOptKeychainDesc()
				}
				gitWizardOptionCard(c, "git-ssh-opt-agent", &d.addToAgent, agentTitle, agentDesc)

				// Option 2: Verified commit signing
				gitWizardOptionCard(c, "git-ssh-opt-signing", &d.configureSigning,
					locales.GitSSHCreateOptSigning(), locales.GitSSHCreateOptSigningDesc())

				// Live step preview (never reveals passphrase)
				ui.Column(c).Gap(6).Children(func() {
					ui.Text(c, locales.GitSSHCreatePreviewLabel()).FontSize(11.5).FontWeight(600).TextColor(t.TextMuted)
					ui.Column(c).Padding(10, 12).Gap(3).Radius(8).Background(pal.Subtle).Border(1, pal.Line).Children(func() {
						for i, line := range gitCreateSSHPreviewLines(trimmedName, trimmedEmail, d.passphrase != "", d.addToAgent, d.configureSigning) {
							ui.Text(c, fmt.Sprintf("%d. %s", i+1, line)).Font(FontMono).FontSize(10.5).TextColor(t.Text).Wrap()
						}
					})
				})

				if d.err != "" {
					ui.Text(c, d.err).FontSize(11.5).TextColor(pal.DangerText).Wrap()
				}
			})
		})

		// Footer
		ui.Row(c).Gap(8).Padding(12, 22).AlignItems(ui.Center).
			BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).Children(func() {
			clipped(c, locales.GitSSHCreateFooterNote()).FontSize(11).TextColor(pal.TextFaint).Grow(1).MinWidth(0)
			ui.Button(c.Key("git-create-ssh-cancel"), locales.Cancel()).Height(controlHeight).OnClick(func() {
				d.passphrase = ""
				d.open = false
			})
			ui.PrimaryButton(c.Key("git-create-ssh-submit"), locales.GitProfileReviewPlan()).Height(controlHeight).
				Disabled(!canSubmit).OnClick(submit)
		})
	})
	if !d.open {
		d.passphrase = ""
	}
}

func gitWizardOptionCard(c *ui.Context, key string, checked *bool, title, desc string) {
	t, pal := c.Theme(), Colors(c.Theme())
	ui.Row(c.Key(key)).Padding(10, 12).Gap(10).AlignItems(ui.Start).
		Radius(8).Background(pal.Subtle).Border(1, pal.Line).Children(func() {
		ui.Checkbox(c.Key(key+"-chk"), checked, "").Label(title).OnChange(c.Invalidate)
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			ui.Text(c, title).FontSize(12.5).FontWeight(600).TextColor(t.Text)
			ui.Text(c, desc).FontSize(11).TextColor(t.TextMuted).Wrap()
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

func (a *App) gitPublishSSHKeyDialog(c *ui.Context) {
	d := &a.gitPublishSSH
	if !d.open {
		return
	}
	t, pal := c.Theme(), Colors(c.Theme())
	g := a.currentGitState()
	pub := d.publicKey
	if pub == "" && d.keyName != "" {
		for _, k := range g.Keys {
			if k.Name == d.keyName && k.PublicKey != "" {
				pub = k.PublicKey
				d.publicKey = pub
				break
			}
		}
	}
	pubPath := "~/.ssh/" + d.keyName + ".pub"
	if a.Home != "" && d.keyName != "" {
		pubPath = tilde(filepath.Join(a.Home, ".ssh", d.keyName+".pub"), a.Home)
	}

	panelW := float32(604)
	if narrow(c) {
		panelW = 560
	}

	dialogBase(c.Key("git-publish-ssh-dialog"), &d.open, func(backdrop, panel ui.Element) {
		backdrop.Background(ui.RGBA(0, 0, 0, 0.28))
		panel.Width(panelW).Radius(12).Clip().Background(t.Background).BorderWidth(1).BorderColor(pal.Divider).
			Shadow(0, 12, 32, 0, ui.RGBA(0, 0, 0, 0.18))

		// Header
		ui.Row(c).Padding(18, 22, 12, 22).Gap(12).AlignItems(ui.Start).
			BorderWidth(0, 0, 1, 0).BorderColor(pal.Line).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
				ui.Text(c, locales.GitPublishTitle()).FontSize(16).FontWeight(600)
				ui.Text(c, locales.GitPublishSubtitle(pubPath)).FontSize(12).TextColor(t.TextMuted).Wrap()
			})
			iconButton(c.Key("git-publish-ssh-x"), "x", locales.GitPublishDone()).OnClick(func() {
				d.open = false
			})
		})

		// Body
		ui.Column(c).Padding(16, 22, 16, 22).Gap(14).Children(func() {
			// Public key block
			ui.Column(c).Gap(6).Children(func() {
				ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
					ui.Text(c, locales.GitPublishKeyLabel()).FontSize(12).FontWeight(600).Grow(1)
					aiTag(c, locales.GitPublishKeyBadge(), pal.SuccessSoft, pal.SuccessText).Shrink(0)
				})
				ui.Row(c).Padding(10, 12).Gap(10).AlignItems(ui.Center).
					Radius(8).Background(pal.Subtle).Border(1, pal.Line).Children(func() {
					if pub != "" {
						ui.Text(c, pub).Font(FontMono).FontSize(11).TextColor(t.Text).Wrap().Grow(1).MinWidth(0)
					} else {
						ui.Text(c, locales.GitPublishLoading()).FontSize(12).TextColor(t.TextMuted).Grow(1).MinWidth(0)
					}
					ui.PrimaryButton(c.Key("git-publish-copy"), locales.GitPublishCopyBtn()).Height(controlHeight).Shrink(0).
						Disabled(pub == "").OnClick(func() {
						c.WriteClipboard(pub)
						c.Toast(locales.GitPublicKeyCopied())
					})
				})
			})

			// Host links
			ui.Column(c).Gap(8).Children(func() {
				ui.Text(c, locales.GitPublishWhereLabel()).FontSize(12).FontWeight(600)
				gitPublishTargetRow(c, "github-auth",
					locales.GitPublishGitHubAuthTitle(), "github.com/settings/ssh/new",
					locales.GitPublishGitHubAuthDesc(), githubSSHNewURL)
				gitPublishTargetRow(c, "github-sign",
					locales.GitPublishGitHubSignTitle(), "github.com/settings/ssh/new",
					locales.GitPublishGitHubSignDesc(), githubSSHNewURL)
				gitPublishTargetRow(c, "gitlab-ssh",
					locales.GitPublishGitLabTitle(), "gitlab.com/-/user_settings/ssh_keys",
					locales.GitPublishGitLabDesc(), gitlabSSHNewURL)
			})
		})

		// Footer
		ui.Row(c).Gap(8).Padding(12, 22).AlignItems(ui.Center).
			BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).Children(func() {
			clipped(c, locales.GitPublishFooterHint()).FontSize(11).TextColor(pal.TextFaint).Grow(1).MinWidth(0)
			ui.Button(c.Key("git-publish-done"), locales.GitPublishDone()).Height(controlHeight).OnClick(func() {
				d.open = false
			})
		})
	})
}

func gitPublishTargetRow(c *ui.Context, key, title, shortURL, desc, targetURL string) {
	t, pal := c.Theme(), Colors(c.Theme())
	ui.Row(c.Key("publish-target-"+key)).Padding(10, 12).Gap(10).AlignItems(ui.Center).
		Radius(8).Background(pal.Subtle).Border(1, pal.Line).Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, title).FontSize(12.5).FontWeight(600).TextColor(t.Text).SingleLine()
				clipped(c, shortURL).Font(FontMono).FontSize(10.5).TextColor(pal.TextFaint).Grow(1).MinWidth(0)
			})
			ui.Text(c, desc).FontSize(11).TextColor(t.TextMuted).Wrap()
		})
		ui.Button(c.Key("open-"+key), locales.GitPublishOpenLink()).Height(rowControlHeight).Shrink(0).OnClick(func() {
			c.OpenURL(targetURL)
		})
	})
}
