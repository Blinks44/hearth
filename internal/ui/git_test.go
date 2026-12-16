package ui

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/locales"
)

// The Installed tab shows brew's Git with its update, the system's one, the
// PATH trace, and a compact 5-item Setup status summary linking to the Settings
// tab where profile settings, commit signing, credentials, GitHub CLI, and SSH
// keys live without duplication.
func TestGitPage(t *testing.T) {
	a := NewApp()
	a.Home = home
	brew := inventory.Installation{Tool: "git", Version: "2.47.1", Path: "/opt/homebrew/bin/git", OnPath: 1, InGUI: 2,
		Source: inventory.Source{Kind: inventory.KindPackageManager, Manager: "brew", Root: "/opt/homebrew/Cellar/git/2.47.1"}}
	system := inventory.Installation{Tool: "git", Version: "2.39.5", Path: "/usr/bin/git", OnPath: 2, InGUI: 1,
		Source: inventory.Source{Kind: inventory.KindSystem, Root: "/usr"}}
	a.Snapshot = &inventory.Snapshot{Taken: time.Unix(1_000_000, 0), Tools: []inventory.ToolState{
		{Tool: "git", Installations: []inventory.Installation{brew, system}, Git: &inventory.GitState{
			ConfigFile: home + "/.gitconfig",
			Config: []inventory.Setting{{Name: "user.name", Value: "Dev User"}, {Name: "user.email", Value: "dev@example.com"},
				{Name: "init.defaultbranch", Value: "main"}, {Name: "core.editor", Value: "code --wait"}},
			Helpers: []string{"osxkeychain"},
			GitHub:  &inventory.GitHubCLI{Version: "2.63.2", Hosts: []inventory.GitHubHost{{Host: "github.com", User: "devuser"}}},
			Keys: []inventory.SSHKey{{Name: "id_ed25519", Type: "ED25519", Hosts: []string{"github.com"}, InAgent: true},
				{Name: "id_rsa", Type: "RSA", Bits: 2048}},
		}},
		{Tool: "packages", PackageManagers: []inventory.PackageManager{{ID: "brew", Name: "Homebrew", Path: "/opt/homebrew/bin/brew",
			Packages: []inventory.SystemPackage{{Name: "git", Version: "2.47.1", Available: "2.48.1", Path: "/opt/homebrew/Cellar/git/2.47.1"}}}}},
	}}
	a.router.Push(gitPage)
	tt := ui.NewTester(a.View, 1280, 820)
	a.NotifyAll()
	tt.Advance(time.Second)
	screenshot(t, tt, "git")
	hasTexts(t, tt, "Tools · version control", "2 copies", whichCommand+" git → brew", "Dev User",
		"2.47.1", "available 2.48.1", "2.39.5",
		"Setup status", "3 of 5", "Open Git settings →",
		"The system's Git is the OS's own (on macOS from the Command Line Tools): Hearth does not remove or update it.")
	// Installed tab does not duplicate full configuration cards.
	if tt.HasText(locales.GitProfileCardTitle()) || tt.HasText(locales.GitSSHKeys()) {
		t.Errorf("Installed tab should not duplicate full settings cards: %q", tt.Texts())
	}
	// The sidebar shows the version the terminal runs.
	if !tt.HasText("2.47") {
		t.Errorf("no version in the sidebar: %q", tt.Texts())
	}

	// Clicking "Open Git settings →" opens the Settings tab with all config cards.
	if err := tt.Click(locales.GitOpenSetup()); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	screenshot(t, tt, "git-settings")
	hasTexts(t, tt,
		locales.GitChecklistTitle(), "3 of 5 ready",
		locales.GitProfileCardTitle(), "~/.gitconfig", "init.defaultBranch", "main", "code --wait",
		locales.GitSigningCardTitle(),
		"macOS keychain", "osxkeychain · passwords and tokens are kept there",
		"GitHub CLI 2.63.2", "signed in to github.com · devuser · the token is not shown",
		"SSH keys", "id_ed25519", "for github.com · in ssh-agent", "ED25519", "id_rsa", "not in the SSH config or the agent", "RSA 2048",
	)
}

func TestGitActionsAndInstallGH(t *testing.T) {
	orig := goos
	goos = "darwin"
	t.Cleanup(func() { goos = orig })

	sh := &fakeShell{}
	a := NewApp()
	a.Home = home
	a.Shell = sh
	a.BuildPlan = func(build func(sysenv.Env, ops.Terminal) (ops.Plan, error), done func(ops.Plan, error)) {
		done(build(sysenv.Env{"HOME=" + home}, nil))
	}
	pub := "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAITestKey user@host"
	a.Snapshot = &inventory.Snapshot{Taken: time.Unix(1_000_000, 0), Tools: []inventory.ToolState{
		{Tool: "git", Installations: []inventory.Installation{
			{Tool: "git", Version: "2.47.1", Path: "/opt/homebrew/bin/git", OnPath: 1, Source: inventory.Source{Kind: inventory.KindPackageManager, Manager: "brew"}},
		}, Git: &inventory.GitState{
			ConfigFile: home + "/.gitconfig",
			Keys:       []inventory.SSHKey{{Name: "id_ed25519", Type: "ED25519", PublicKey: pub}},
		}},
		{Tool: "packages", PackageManagers: []inventory.PackageManager{{ID: "brew", Name: "Homebrew", Path: "/opt/homebrew/bin/brew"}}},
	}}
	a.router.Push(gitPage)
	tt := ui.NewTester(a.View, 1280, 820)
	a.NotifyAll()
	tt.Advance(time.Second)
	if err := tt.Click(locales.GitOpenSetup()); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	screenshot(t, tt, "git-actions")
	ttNarrow := ui.NewTester(a.View, 1000, 680)
	ttNarrow.Advance(time.Second)
	screenshot(t, ttNarrow, "git-actions-narrow")

	if err := tt.Click("Open .gitconfig"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Open " + filepath.FromSlash("~/.ssh/config")); err != nil {
		t.Fatal(err)
	}
	wantSSH := filepath.Join(home, ".ssh", "config")
	if !slices.Contains(sh.opened, home+"/.gitconfig") || !slices.Contains(sh.opened, wantSSH) {
		t.Errorf("opened = %q, want .gitconfig and %s", sh.opened, wantSSH)
	}

	if err := tt.Click("Copy public key"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := tt.Clipboard(); got != pub {
		t.Errorf("clipboard = %q, want %q", got, pub)
	}

	hasTexts(t, tt, "GitHub CLI", locales.GitNoGitHub(), locales.InstallNamed(setupTitle("gh")))
	if err := tt.Click(locales.InstallNamed(setupTitle("gh"))); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if !tt.HasText("/opt/homebrew/bin/brew install --formula gh") {
		t.Fatalf("expected gh install plan: %q", tt.Texts())
	}
}

func TestGitStage4ProfileCredsAndSigningPlans(t *testing.T) {
	tmpHome := t.TempDir()
	cfgPath := filepath.Join(tmpHome, ".gitconfig")
	if err := os.WriteFile(cfgPath, []byte("[init]\n\tdefaultBranch = main\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	pub := "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIStage4Key dev@example.com"

	a := NewApp()
	a.Home = tmpHome
	a.BuildPlan = func(build func(sysenv.Env, ops.Terminal) (ops.Plan, error), done func(ops.Plan, error)) {
		done(build(sysenv.Env{"HOME=" + tmpHome}, nil))
	}
	a.Snapshot = &inventory.Snapshot{Taken: time.Unix(1_000_000, 0), Tools: []inventory.ToolState{
		{Tool: "git", Installations: []inventory.Installation{
			{Tool: "git", Version: "2.47.1", Path: "/opt/homebrew/bin/git", OnPath: 1, Source: inventory.Source{Kind: inventory.KindPackageManager, Manager: "brew"}},
		}, Git: &inventory.GitState{
			ConfigFile: cfgPath,
			Config:     []inventory.Setting{{Name: "init.defaultbranch", Value: "main"}},
			Keys:       []inventory.SSHKey{{Name: "id_ed25519", Type: "ED25519", PublicKey: pub, InAgent: true}},
		}},
	}}
	a.gitTab = 1
	a.router.Push(gitPage)
	tt := ui.NewTester(a.View, 1280, 820)
	a.NotifyAll()
	tt.Advance(time.Second)

	planEdits := func(p ops.Plan) []*ops.FileEdit {
		var out []*ops.FileEdit
		for _, s := range p.Steps {
			if s.Edit != nil {
				out = append(out, s.Edit)
			}
		}
		return out
	}

	// 1. Inline profile editing opens ops.Plan with ~/.gitconfig diff.
	if err := tt.Click(locales.GitActionEdit()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	a.gitProfile.name = "Alice Dev"
	a.gitProfile.email = "alice@example.com"
	a.NotifyAll()
	tt.Frame()
	if err := tt.Click(locales.GitProfileReviewPlan()); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if a.op == nil {
		t.Fatalf("expected profile plan")
	}
	edits := planEdits(a.op.plan)
	if len(edits) != 1 {
		t.Fatalf("expected profile plan with 1 edit, got %d", len(edits))
	}
	if !strings.Contains(edits[0].After, "name = Alice Dev") ||
		!strings.Contains(edits[0].After, "email = alice@example.com") {
		t.Fatalf("unexpected .gitconfig edit:\n%s", edits[0].After)
	}
	a.op = nil
	a.gitProfile.open = false
	a.NotifyAll()
	tt.Frame()

	// 2. Credential helper setup button opens ops.Plan configuring default helper.
	if helper := ops.GitDefaultCredentialHelper(); helper != "" {
		if err := tt.Click(locales.GitCredSetupButton(helper)); err != nil {
			t.Fatal(err)
		}
		tt.Advance(time.Second)
		if a.op == nil {
			t.Fatalf("expected credential helper plan")
		}
		edits = planEdits(a.op.plan)
		if len(edits) != 1 || !strings.Contains(edits[0].After, "helper = "+helper) {
			t.Fatalf("expected credential helper edit, got %+v", edits)
		}
		a.op = nil
		a.NotifyAll()
		tt.Frame()
	}

	// 3. Commit signing ("Verified") setup opens ops.Plan configuring ssh signing.
	if err := tt.Click(locales.GitSigningConfigureBtn()); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if a.op == nil {
		t.Fatalf("expected signing plan")
	}
	edits = planEdits(a.op.plan)
	if len(edits) != 1 {
		t.Fatalf("expected signing plan with 1 edit, got %d", len(edits))
	}
	after := edits[0].After
	key := filepath.Join(tmpHome, ".ssh", "id_ed25519.pub")
	if strings.ContainsRune(key, '\\') {
		key = strconv.Quote(key)
	}
	for _, want := range []string{"format = ssh", "signingkey = " + key, "gpgSign = true"} {
		if !strings.Contains(after, want) {
			t.Errorf("missing %q in signing edit:\n%s", want, after)
		}
	}
}

func TestGitStage4CreateSSHKeyAndPublishModal(t *testing.T) {
	tmpHome := t.TempDir()
	cfgPath := filepath.Join(tmpHome, ".gitconfig")
	if err := os.WriteFile(cfgPath, []byte("[user]\n\tname = Dev\n\temail = dev@example.com\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	existingPub := "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIExisting dev@example.com"
	newPub := "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAINewWorkKey dev@example.com"

	a := NewApp()
	a.Home = tmpHome
	a.BuildPlan = func(build func(sysenv.Env, ops.Terminal) (ops.Plan, error), done func(ops.Plan, error)) {
		done(build(sysenv.Env{"HOME=" + tmpHome}, nil))
	}
	a.Snapshot = &inventory.Snapshot{Taken: time.Unix(1_000_000, 0), Tools: []inventory.ToolState{
		{Tool: "git", Installations: []inventory.Installation{
			{Tool: "git", Version: "2.47.1", Path: "/opt/homebrew/bin/git", OnPath: 1, Source: inventory.Source{Kind: inventory.KindPackageManager, Manager: "brew"}},
		}, Git: &inventory.GitState{
			ConfigFile: cfgPath,
			Config:     []inventory.Setting{{Name: "user.name", Value: "Dev"}, {Name: "user.email", Value: "dev@example.com"}},
			Keys:       []inventory.SSHKey{{Name: "id_ed25519", Type: "ED25519", PublicKey: existingPub}},
		}},
	}}
	a.gitTab = 1
	a.router.Push(gitPage)
	tt := ui.NewTester(a.View, 1280, 820)
	a.NotifyAll()
	tt.Advance(time.Second)

	// Open Create SSH key wizard.
	if err := tt.Click(locales.GitSSHCreateButton()); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	hasTexts(t, tt, locales.GitSSHCreateTitle(), locales.GitSSHCreatePassLabel())
	// Auto-suggested name skips existing id_ed25519.
	if a.gitCreateSSH.keyName != "id_ed25519_github" {
		t.Fatalf("suggested keyName = %q, want id_ed25519_github", a.gitCreateSSH.keyName)
	}

	// Duplicate name shows validation error.
	a.gitCreateSSH.keyName = "id_ed25519"
	a.NotifyAll()
	tt.Frame()
	hasTexts(t, tt, locales.GitSSHCreateNameExists())

	// Valid new name + secret passphrase: preview MUST mask passphrase.
	const secretPass = "super-secret-passphrase-99"
	a.gitCreateSSH.keyName = "id_ed25519_work"
	a.gitCreateSSH.passphrase = secretPass
	a.NotifyAll()
	tt.Frame()
	if tt.HasText(secretPass) {
		t.Fatalf("wizard leaked passphrase in UI texts: %q", tt.Texts())
	}
	hasTexts(t, tt, inventory.Hidden)

	// Submit builds ops.Plan and clears passphrase from dialog state.
	if err := tt.Click(locales.GitProfileReviewPlan()); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if a.gitCreateSSH.passphrase != "" {
		t.Fatalf("passphrase not cleared after submit")
	}
	if a.op == nil {
		t.Fatalf("expected ops.Plan dialog after submitting Create SSH key wizard")
	}
	for _, s := range a.op.plan.Steps {
		if strings.Contains(strings.Join(s.Shown(), " "), secretPass) {
			t.Fatalf("plan step Shown() leaked passphrase: %v", s.Shown())
		}
	}
	if tt.HasText(secretPass) {
		t.Fatalf("plan dialog UI leaked passphrase: %q", tt.Texts())
	}

	// Simulate post-apply callback opening Publish .pub modal and snapshot refresh.
	a.Snapshot.Tools[0].Git.Keys = append(a.Snapshot.Tools[0].Git.Keys,
		inventory.SSHKey{Name: "id_ed25519_work", Type: "ED25519", PublicKey: newPub, InAgent: true})
	after := a.op.after
	a.op = nil
	if after == nil {
		t.Fatalf("expected after callback to open Publish .pub modal")
	}
	after()
	a.NotifyAll()
	tt.Frame()
	tt.Advance(time.Second)
	hasTexts(t, tt,
		locales.GitPublishTitle(),
		newPub,
		locales.GitPublishGitHubAuthTitle(),
		locales.GitPublishGitHubSignTitle(),
		locales.GitPublishGitLabTitle(),
	)
	if err := tt.Click(locales.GitPublishCopyBtn()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := tt.Clipboard(); got != newPub {
		t.Fatalf("clipboard = %q, want %q", got, newPub)
	}

	// Narrow window and Russian locale render cleanly.
	ttNarrow := ui.NewTester(a.View, 1000, 680)
	ttNarrow.Advance(time.Second)
	hasTexts(t, ttNarrow, locales.GitPublishTitle(), locales.GitPublishGitLabTitle())

	i18n.SetLocaleFunc(func() string { return "ru" })
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	a.gitPublishSSH.open = false
	ttRu := ui.NewTester(a.View, 1000, 680)
	a.NotifyAll()
	ttRu.Advance(time.Second)
	hasTexts(t, ttRu, locales.GitChecklistTitle(), locales.GitProfileCardTitle(), locales.GitSigningCardTitle(), locales.GitSSHCreateButton())
}

// Plans resolve git through PATH but never execute the binary.
func gitPlanEnv(t *testing.T) sysenv.Env {
	t.Helper()
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, gitFixtureName), nil, 0o755); err != nil {
		t.Fatal(err)
	}
	return sysenv.Env{"PATH=" + bin}
}
