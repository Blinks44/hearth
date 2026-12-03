package ops

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/locales"
)

// SSHCreateKeyOptions configures SSHCreateKeyPlan.
type SSHCreateKeyOptions struct {
	Home             string
	ConfigFile       string
	KeyName          string
	Email            string
	Passphrase       string
	AddToAgent       bool
	ConfigureSigning bool
}

// GitCredentialHelperPlan returns a plan that switches the global Git
// credential.helper away from plain-text "store" to the platform default.
func GitCredentialHelperPlan(detect Detect) (Plan, bool) {
	helper := gitDefaultCredentialHelper()
	if helper == "" {
		return Plan{}, false
	}
	p := Plan{
		Title:   locales.GitCredFixTitle(helper),
		Why:     locales.GitCredFixWhy(),
		Changes: []string{locales.GitCredFixChange(helper)},
		Steps:   []Step{{Argv: []string{"git", "config", "--global", "--replace-all", "credential.helper", helper}}},
		Notes: []Note{{
			Title: locales.GitCredFixNoteTitle(),
			Text:  locales.GitCredFixNoteBody(),
		}},
	}
	if detect != nil {
		p.Verify = func(ctx context.Context) (string, error) {
			st, err := detect(ctx)
			if err != nil {
				return "", err
			}
			if st.Git != nil && slices.Contains(st.Git.Helpers, "store") {
				return "", errors.New("git credential.helper is still store")
			}
			return locales.GitCredFixChange(helper), nil
		}
	}
	return p, true
}

// ValidateSSHKeyName validates a bare filename inside ~/.ssh for key creation.
func ValidateSSHKeyName(name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New(locales.GitSSHCreateNameInvalid())
	}
	if strings.HasPrefix(name, ".") || strings.HasPrefix(name, "-") || strings.HasSuffix(strings.ToLower(name), ".pub") {
		return errors.New(locales.GitSSHCreateNameInvalid())
	}
	if filepath.Base(name) != name || strings.ContainsAny(name, `/\`) {
		return errors.New(locales.GitSSHCreateNameInvalid())
	}
	for _, r := range name {
		isASCII := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')
		if !isASCII && r != '.' && r != '_' && r != '-' {
			return errors.New(locales.GitSSHCreateNameInvalid())
		}
	}
	return nil
}

// SSHAddToAgentPlan returns a reviewed plan that adds an existing SSH key
// inside ~/.ssh to ssh-agent (and macOS Keychain + ~/.ssh/config Hearth block).
func SSHAddToAgentPlan(home, keyPath string, detect Detect) (Plan, error) {
	clean, err := ValidateSSHKeyPath(home, keyPath)
	if err != nil {
		return Plan{}, err
	}
	keyName := filepath.Base(clean)
	var steps []Step
	if edit, err := sshConfigAgentEdit(home); err != nil {
		return Plan{}, err
	} else if edit != nil {
		steps = append(steps, Step{Edit: edit})
	}
	addStep := Step{Argv: SSHAddArgv(clean)}
	if AskpassProgram != "" {
		addStep.Env = []string{
			"SSH_ASKPASS=" + AskpassProgram,
			"SSH_ASKPASS_REQUIRE=force",
			"DISPLAY=:0",
		}
	}
	steps = append(steps, addStep)

	title := locales.GitSSHAddPlanTitle(keyName)
	why := locales.GitSSHAddPlanWhy(keyName)
	if SSHUsesKeychain() {
		title = locales.GitSSHAddPlanTitleMac(keyName)
		why = locales.GitSSHAddPlanWhyMac(keyName)
	}
	p := Plan{
		Title:   title,
		Why:     why,
		Changes: []string{locales.GitSSHAddPlanChange(keyName)},
		Steps:   steps,
	}
	if detect != nil {
		p.Verify = func(ctx context.Context) (string, error) {
			st, err := detect(ctx)
			if err != nil {
				return "", err
			}
			if st.Git != nil {
				for _, k := range st.Git.Keys {
					if k.Name == keyName && k.InAgent {
						return locales.GitSSHAddPlanChange(keyName), nil
					}
				}
			}
			return "", fmt.Errorf("SSH key %s is not loaded in ssh-agent", keyName)
		}
	}
	return p, nil
}

// SSHCreateKeyPlan returns a reviewed plan that generates a new ed25519 SSH
// key pair in ~/.ssh without overwriting existing files, optionally registers
// it in Keychain / ssh-agent, and optionally enables SSH commit signing.
func SSHCreateKeyPlan(opts SSHCreateKeyOptions, detect Detect) (Plan, error) {
	if strings.TrimSpace(opts.Home) == "" {
		return Plan{}, errors.New("home directory is unavailable")
	}
	keyName := strings.TrimSpace(opts.KeyName)
	if err := ValidateSSHKeyName(keyName); err != nil {
		return Plan{}, err
	}
	email := strings.TrimSpace(opts.Email)
	if hasControlChars(email) {
		return Plan{}, errors.New("email comment must not contain control characters")
	}
	if hasControlChars(opts.Passphrase) {
		return Plan{}, errors.New("passphrase must not contain control characters")
	}

	sshDir := sshDirPath(opts.Home)
	keyPath := filepath.Join(sshDir, keyName)
	pubPath := keyPath + ".pub"
	if fileExists(keyPath) || fileExists(pubPath) {
		return Plan{}, errors.New(locales.GitSSHCreateNameExists())
	}

	var steps []Step
	if !dirExists(sshDir) {
		steps = append(steps, Step{Mkdir: sshDir})
	}

	keygenArgv := []string{"ssh-keygen", "-t", "ed25519"}
	if email != "" {
		keygenArgv = append(keygenArgv, "-C", email)
	}
	keygenArgv = append(keygenArgv, "-f", keyPath, "-N", opts.Passphrase)
	keygenStep := Step{Argv: keygenArgv}
	if opts.Passphrase != "" {
		shown := slices.Clone(keygenArgv)
		shown[len(shown)-1] = inventory.Hidden
		keygenStep.Runs = shown
	}
	steps = append(steps, keygenStep)

	changes := []string{locales.GitSSHCreatePlanChange(keyName)}
	var notes []Note

	if opts.AddToAgent {
		if edit, err := sshConfigAgentEdit(opts.Home); err != nil {
			return Plan{}, err
		} else if edit != nil {
			steps = append(steps, Step{Edit: edit})
		}
		addStep := Step{Argv: SSHAddArgv(keyPath)}
		if opts.Passphrase != "" && AskpassProgram != "" {
			addStep.Env = []string{
				"SSH_ASKPASS=" + AskpassProgram,
				"SSH_ASKPASS_REQUIRE=force",
				"DISPLAY=:0",
				"HEARTH_SSH_ASKPASS=1",
				"HEARTH_SSH_PASSPHRASE=" + opts.Passphrase,
			}
		}
		steps = append(steps, addStep)
		changes = append(changes, locales.GitSSHAddPlanChange(keyName))
	}

	if opts.ConfigureSigning {
		configFile := strings.TrimSpace(opts.ConfigFile)
		if configFile == "" {
			configFile = filepath.Join(opts.Home, ".gitconfig")
		}
		signEdit, err := gitConfigFileEdit(configFile, sshSigningConfigUpdates(pubPath))
		if err != nil {
			return Plan{}, err
		}
		steps = append(steps, Step{Edit: signEdit})
		changes = append(changes, locales.GitSigningPlanChange(pubPath))
		notes = append(notes, Note{
			Title: locales.GitSigningPlanNoteTitle(),
			Text:  locales.GitSigningPlanNoteBody(),
		})
	}

	p := Plan{
		Title:   locales.GitSSHCreatePlanTitle(keyName),
		Why:     locales.GitSSHCreatePlanWhy(),
		Changes: changes,
		Steps:   steps,
		Notes:   notes,
	}
	if detect != nil {
		p.Verify = func(ctx context.Context) (string, error) {
			st, err := detect(ctx)
			if err != nil {
				return "", err
			}
			if st.Git == nil {
				return "", errors.New("git state unavailable")
			}
			found := false
			for _, k := range st.Git.Keys {
				if k.Name == keyName {
					found = true
					break
				}
			}
			if !found {
				return "", fmt.Errorf("SSH key %s was not found in ~/.ssh", keyName)
			}
			if opts.ConfigureSigning && !strings.EqualFold(gitSettingValue(st.Git, "commit.gpgsign"), "true") {
				return "", errors.New("git SSH commit signing is not active")
			}
			return locales.GitSSHCreatePlanChange(keyName), nil
		}
	}
	return p, nil
}

func sshConfigAgentEdit(home string) (*FileEdit, error) {
	block := sshConfigAgentBlock()
	if block == "" || strings.TrimSpace(home) == "" {
		return nil, nil
	}
	configPath := filepath.Join(sshDirPath(home), "config")
	before, missing, err := readOptionalText(configPath)
	if err != nil {
		return nil, err
	}
	// If the managed Hearth block already has AddKeysToAgent and UseKeychain,
	// no file edit is needed.
	lines := splitLines(before)
	if start, end := blockLines(lines); start >= 0 {
		body := strings.Join(lines[start+1:end], "\n")
		if strings.Contains(body, "AddKeysToAgent yes") && strings.Contains(body, "UseKeychain yes") {
			return nil, nil
		}
		combined := strings.TrimRight(body, "\n")
		if combined != "" {
			combined += "\n\n"
		}
		combined += block
		after := Block(before, combined)
		return &FileEdit{
			Path:   configPath,
			Before: before,
			After:  after,
			New:    missing,
			Mode:   0o600,
		}, nil
	}
	after := Block(before, block)
	return &FileEdit{
		Path:   configPath,
		Before: before,
		After:  after,
		New:    missing,
		Mode:   0o600,
	}, nil
}

// ValidateSSHKeyPath verifies that keyPath (including symlinks) resides inside ~/.ssh.
func ValidateSSHKeyPath(home, keyPath string) (string, error) {
	if strings.TrimSpace(home) == "" || hasControlChars(keyPath) {
		return "", errors.New("SSH key must be inside ~/.ssh")
	}
	sshDir := filepath.Clean(sshDirPath(home))
	clean := filepath.Clean(keyPath)
	rel, err := filepath.Rel(sshDir, clean)
	if err != nil || rel == "." || !filepath.IsLocal(rel) {
		return "", errors.New("SSH key must be inside ~/.ssh")
	}
	if realSSH, errSSH := filepath.EvalSymlinks(sshDir); errSSH == nil {
		if realKey, errKey := filepath.EvalSymlinks(clean); errKey == nil {
			if realRel, errRel := filepath.Rel(realSSH, realKey); errRel != nil || realRel == "." || !filepath.IsLocal(realRel) {
				return "", errors.New("SSH key must be inside ~/.ssh")
			}
		}
	}
	return clean, nil
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func dirExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}
