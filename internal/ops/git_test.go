package ops

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/run"
)

func TestGitCredentialHelperPlan(t *testing.T) {
	helper := gitDefaultCredentialHelper()
	detectOk := func(context.Context) (inventory.ToolState, error) {
		return inventory.ToolState{Tool: "git", Git: &inventory.GitState{Helpers: []string{helper}}}, nil
	}
	p, ok := GitCredentialHelperPlan(detectOk)
	if !ok {
		t.Fatal("expected GitCredentialHelperPlan")
	}
	wantArgv := []string{"git", "config", "--global", "--replace-all", "credential.helper", helper}
	if len(p.Steps) != 1 || !slices.Equal(p.Steps[0].Argv, wantArgv) {
		t.Fatalf("argv = %q, want %q", p.Steps[0].Argv, wantArgv)
	}
	if len(p.Notes) == 0 {
		t.Error("expected warning note about ~/.git-credentials")
	}
	f := &run.Fake{}
	f.Stdout("", wantArgv...)
	if got := Execute(t.Context(), f, p, &strings.Builder{}, func(State) {}); got.Phase != Succeeded {
		t.Errorf("phase = %v, err = %q", got.Phase, got.Err)
	}

	detectStillStore := func(context.Context) (inventory.ToolState, error) {
		return inventory.ToolState{Tool: "git", Git: &inventory.GitState{Helpers: []string{"store"}}}, nil
	}
	p2, _ := GitCredentialHelperPlan(detectStillStore)
	if got := Execute(t.Context(), f, p2, &strings.Builder{}, func(State) {}); got.Phase != NotVerified {
		t.Errorf("still store: phase = %v, want NotVerified", got.Phase)
	}
}

func TestSetGitConfigValues(t *testing.T) {
	tests := []struct {
		name    string
		before  string
		updates []gitConfigKV
		want    string
	}{
		{
			name:   "empty file creates sections",
			before: "",
			updates: []gitConfigKV{
				{Section: "user", Key: "name", Value: "Dev User"},
				{Section: "user", Key: "email", Value: "dev@example.com"},
			},
			want: "[user]\n\tname = Dev User\n\temail = dev@example.com\n",
		},
		{
			name:   "updates existing user and preserves unrelated sections and comments",
			before: "# my gitconfig\n[core]\n\teditor = vim\n\n[user]\n  name = Old Name\n\n[user \"work\"]\n\temail = work@corp.test\n",
			updates: []gitConfigKV{
				{Section: "user", Key: "name", Value: "New Name"},
				{Section: "user", Key: "email", Value: "new@example.com"},
			},
			want: "# my gitconfig\n[core]\n\teditor = vim\n\n[user]\n  name = New Name\n  email = new@example.com\n\n[user \"work\"]\n\temail = work@corp.test\n",
		},
		{
			name:   "adds ssh signing keys across sections",
			before: "[user]\n\tname = Dev User\n\temail = dev@example.com\n",
			updates: []gitConfigKV{
				{Section: "gpg", Key: "format", Value: "ssh"},
				{Section: "user", Key: "signingkey", Value: "/home/dev/.ssh/id_ed25519.pub"},
				{Section: "commit", Key: "gpgSign", Value: "true"},
			},
			want: "[user]\n\tname = Dev User\n\temail = dev@example.com\n\tsigningkey = /home/dev/.ssh/id_ed25519.pub\n\n[gpg]\n\tformat = ssh\n\n[commit]\n\tgpgSign = true\n",
		},
		{
			name:   "quotes values with special characters",
			before: "",
			updates: []gitConfigKV{
				{Section: "user", Key: "name", Value: `Dev "A" #1`},
			},
			want: "[user]\n\tname = \"Dev \\\"A\\\" #1\"\n",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := setGitConfigValues(tc.before, tc.updates)
			if got != tc.want {
				t.Errorf("got:\n%s\nwant:\n%s", got, tc.want)
			}
		})
	}
}

func TestGitProfileAndSigningPlans(t *testing.T) {
	dir := t.TempDir()
	cfg := filepath.Join(dir, ".gitconfig")
	if err := os.WriteFile(cfg, []byte("[init]\n\tdefaultBranch = main\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	p, err := GitProfilePlan(cfg, "Dev User", "dev@example.com", func(context.Context) (inventory.ToolState, error) {
		return inventory.ToolState{Tool: "git", Git: &inventory.GitState{
			Config: []inventory.Setting{
				{Name: "user.name", Value: "Dev User"},
				{Name: "user.email", Value: "dev@example.com"},
			},
		}}, nil
	})
	if err != nil {
		t.Fatalf("GitProfilePlan: %v", err)
	}
	if len(p.Steps) != 1 || p.Steps[0].Edit == nil {
		t.Fatalf("expected 1 FileEdit step, got %#v", p.Steps)
	}
	if got := Execute(t.Context(), &run.Fake{}, p, &strings.Builder{}, func(State) {}); got.Phase != Succeeded {
		t.Fatalf("profile execute phase = %v, err = %q", got.Phase, got.Err)
	}
	data, err := os.ReadFile(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "name = Dev User") || !strings.Contains(string(data), "defaultBranch = main") {
		t.Fatalf("unexpected gitconfig:\n%s", data)
	}

	pubPath := filepath.Join(dir, ".ssh", "id_ed25519.pub")
	sp, err := GitSSHSigningPlan(cfg, pubPath, func(context.Context) (inventory.ToolState, error) {
		return inventory.ToolState{Tool: "git", Git: &inventory.GitState{
			Config: []inventory.Setting{
				{Name: "gpg.format", Value: "ssh"},
				{Name: "commit.gpgsign", Value: "true"},
				{Name: "user.signingkey", Value: pubPath},
			},
		}}, nil
	})
	if err != nil {
		t.Fatalf("GitSSHSigningPlan: %v", err)
	}
	if got := Execute(t.Context(), &run.Fake{}, sp, &strings.Builder{}, func(State) {}); got.Phase != Succeeded {
		t.Fatalf("signing execute phase = %v, err = %q", got.Phase, got.Err)
	}
	data, err = os.ReadFile(cfg)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"format = ssh", "signingkey = " + formatGitConfigValue(pubPath), "gpgSign = true"} {
		if !strings.Contains(string(data), want) {
			t.Errorf("gitconfig missing %q:\n%s", want, data)
		}
	}
}

func TestGitSetupCredentialHelperPlan(t *testing.T) {
	dir := t.TempDir()
	cfg := filepath.Join(dir, ".gitconfig")
	helper := gitDefaultCredentialHelper()
	p, ok, err := GitSetupCredentialHelperPlan(cfg, func(context.Context) (inventory.ToolState, error) {
		return inventory.ToolState{Tool: "git", Git: &inventory.GitState{Helpers: []string{helper}}}, nil
	})
	if err != nil || !ok {
		t.Fatalf("GitSetupCredentialHelperPlan: ok=%v err=%v", ok, err)
	}
	if got := Execute(t.Context(), &run.Fake{}, p, &strings.Builder{}, func(State) {}); got.Phase != Succeeded {
		t.Fatalf("phase = %v, err = %q", got.Phase, got.Err)
	}
	data, err := os.ReadFile(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "helper = "+helper) {
		t.Fatalf("gitconfig missing helper = %s:\n%s", helper, data)
	}
}

func TestValidateSSHKeyName(t *testing.T) {
	for _, good := range []string{"id_ed25519", "id_ed25519_work", "github-2026.key"} {
		if err := ValidateSSHKeyName(good); err != nil {
			t.Errorf("ValidateSSHKeyName(%q) unexpected err: %v", good, err)
		}
	}
	for _, bad := range []string{"", " ", "../evil", "a/b", `a\b`, ".hidden", "-flag", "id_ed25519.pub", "key name"} {
		if err := ValidateSSHKeyName(bad); err == nil {
			t.Errorf("ValidateSSHKeyName(%q) expected error", bad)
		}
	}
}

func TestSSHCreateKeyPlanPassphraseMaskedAndNoOverwrite(t *testing.T) {
	home := t.TempDir()
	cfg := filepath.Join(home, ".gitconfig")
	oldAskpass := AskpassProgram
	AskpassProgram = "/Applications/Hearth.app/Contents/MacOS/Hearth"
	t.Cleanup(func() { AskpassProgram = oldAskpass })

	secret := "s3cr3t-passphrase!"
	p, err := SSHCreateKeyPlan(SSHCreateKeyOptions{
		Home:             home,
		ConfigFile:       cfg,
		KeyName:          "id_ed25519_work",
		Email:            "dev@example.com",
		Passphrase:       secret,
		AddToAgent:       true,
		ConfigureSigning: true,
	}, func(context.Context) (inventory.ToolState, error) {
		return inventory.ToolState{Tool: "git", Git: &inventory.GitState{
			Keys:   []inventory.SSHKey{{Name: "id_ed25519_work", Type: "ED25519", InAgent: true}},
			Config: []inventory.Setting{{Name: "commit.gpgsign", Value: "true"}},
		}}, nil
	})
	if err != nil {
		t.Fatalf("SSHCreateKeyPlan: %v", err)
	}

	// Passphrase must never appear in Shown() commands or Changes/Notes.
	for _, st := range p.Steps {
		if strings.Contains(Command(st.Shown()), secret) {
			t.Fatalf("passphrase leaked in Step.Shown(): %q", Command(st.Shown()))
		}
	}

	keyPath := filepath.Join(home, ".ssh", "id_ed25519_work")
	f := &run.Fake{}
	f.Stdout("", "ssh-keygen", "-t", "ed25519", "-C", "dev@example.com", "-f", keyPath, "-N", secret)
	f.Stdout("", SSHAddArgv(keyPath)...)

	var journal strings.Builder
	state := Execute(t.Context(), f, p, &journal, func(State) {})
	if state.Phase != Succeeded {
		t.Fatalf("phase = %v, err = %q, journal:\n%s", state.Phase, state.Err, journal.String())
	}
	if strings.Contains(journal.String(), secret) {
		t.Fatalf("passphrase leaked into journal:\n%s", journal.String())
	}
	if !dirExists(filepath.Join(home, ".ssh")) {
		t.Error("expected ~/.ssh directory to be created")
	}
	if SSHUsesKeychain() {
		sshCfg, err := os.ReadFile(filepath.Join(home, ".ssh", "config"))
		if err != nil {
			t.Fatalf("read ~/.ssh/config: %v", err)
		}
		if !strings.Contains(string(sshCfg), BlockStart) || !strings.Contains(string(sshCfg), "UseKeychain yes") {
			t.Errorf("unexpected ~/.ssh/config:\n%s", sshCfg)
		}
	}

	// Refuse overwrite if key file exists.
	if err := os.WriteFile(keyPath, []byte("placeholder"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := SSHCreateKeyPlan(SSHCreateKeyOptions{
		Home:    home,
		KeyName: "id_ed25519_work",
	}, nil); err == nil {
		t.Fatal("expected error refusing to overwrite existing SSH key")
	}
}

func TestSSHAddToAgentPlan(t *testing.T) {
	home := t.TempDir()
	sshDir := filepath.Join(home, ".ssh")
	if err := os.MkdirAll(sshDir, 0o700); err != nil {
		t.Fatal(err)
	}
	keyPath := filepath.Join(sshDir, "id_ed25519")
	if err := os.WriteFile(keyPath, []byte("placeholder"), 0o600); err != nil {
		t.Fatal(err)
	}

	// Path traversal outside ~/.ssh must be rejected.
	if _, err := SSHAddToAgentPlan(home, filepath.Join(home, "other_key"), nil); err == nil {
		t.Fatal("expected rejection for key outside ~/.ssh")
	}

	p, err := SSHAddToAgentPlan(home, keyPath, func(context.Context) (inventory.ToolState, error) {
		return inventory.ToolState{Tool: "git", Git: &inventory.GitState{
			Keys: []inventory.SSHKey{{Name: "id_ed25519", InAgent: true}},
		}}, nil
	})
	if err != nil {
		t.Fatalf("SSHAddToAgentPlan: %v", err)
	}
	f := &run.Fake{}
	f.Stdout("", SSHAddArgv(keyPath)...)
	if got := Execute(t.Context(), f, p, &strings.Builder{}, func(State) {}); got.Phase != Succeeded {
		t.Fatalf("phase = %v, err = %q", got.Phase, got.Err)
	}
}
