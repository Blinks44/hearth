package ops

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/sysenv"
)

func TestCreateWorktreePlanAndEnvCopyOExcl(t *testing.T) {
	root := t.TempDir()
	repoDir := filepath.Join(root, "portal-app")
	if err := os.MkdirAll(repoDir, 0o755); err != nil {
		t.Fatal(err)
	}
	secret := "TOP_SECRET_VALUE_999"
	if err := os.WriteFile(filepath.Join(repoDir, ".env"), []byte("API_TOKEN="+secret+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	target := DefaultWorktreePath(repoDir, "feat/oauth-refresh", false)
	if !strings.HasSuffix(target, "portal-app-feat-oauth-refresh") {
		t.Fatalf("unexpected default sibling path: %s", target)
	}
	nested := DefaultWorktreePath(repoDir, "feat/oauth-refresh", true)
	if !strings.HasSuffix(filepath.ToSlash(nested), "portal-app/.worktrees/feat-oauth-refresh") {
		t.Fatalf("unexpected default nested path: %s", nested)
	}

	plan, err := CreateWorktreePlan("/usr/bin/git", sysenv.Env{}, CreateWorktreeRequest{
		RepoDir:    repoDir,
		TargetPath: target,
		Branch:     "feat/oauth-refresh",
		BaseBranch: "main",
		NewBranch:  true,
		EnvMode:    WorktreeEnvCopy,
	})
	if err != nil {
		t.Fatalf("CreateWorktreePlan error: %v", err)
	}
	if len(plan.Steps) != 2 {
		t.Fatalf("steps = %d, want 2 (git worktree add + .env copy)", len(plan.Steps))
	}
	wantArgv := []string{"/usr/bin/git", "-C", repoDir, "worktree", "add", "-b", "feat/oauth-refresh", target, "main"}
	if !slices.Equal(plan.Steps[0].Argv, wantArgv) {
		t.Fatalf("argv = %v, want %v", plan.Steps[0].Argv, wantArgv)
	}
	if plan.Steps[1].CopyFile == nil || !plan.Steps[1].CopyFile.Exclusive || plan.Steps[1].CopyFile.Symlink {
		t.Fatalf("unexpected CopyFile step: %+v", plan.Steps[1].CopyFile)
	}

	// Execute plan with a fake runner that creates the target folder, and verify:
	// 1) .env is copied at OS level, 2) secret never appears in journal logs.
	var journal bytes.Buffer
	r := &workspaceFakeRunner{
		onRun: func(_ run.Cmd) (run.Result, error) {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return run.Result{ExitCode: 1}, err
			}
			return run.Result{ExitCode: 0}, nil
		},
	}
	st := Execute(context.Background(), r, plan, &journal, func(State) {})
	if st.Phase != Succeeded {
		t.Fatalf("Execute failed: %+v", st)
	}
	copied, err := os.ReadFile(filepath.Join(target, ".env"))
	if err != nil {
		t.Fatalf("copied .env missing: %v", err)
	}
	if string(copied) != "API_TOKEN="+secret+"\n" {
		t.Fatalf("copied .env content mismatch")
	}
	if strings.Contains(journal.String(), secret) {
		t.Fatalf("secret leaked into operations journal!")
	}

	// O_EXCL invariant: running CopyFile when destination already exists must fail without overwriting.
	if err := os.WriteFile(filepath.Join(target, ".env"), []byte("EXISTING=keep\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := applyFileCopy(*plan.Steps[1].CopyFile); err == nil {
		t.Fatal("expected O_EXCL error when destination .env already exists")
	}
	after, _ := os.ReadFile(filepath.Join(target, ".env"))
	if string(after) != "EXISTING=keep\n" {
		t.Fatalf("existing .env was overwritten: %q", string(after))
	}
}

func TestRemoveWorktreePlanDirtySafety(t *testing.T) {
	repoDir := filepath.Join(t.TempDir(), "repo")
	wtPath := filepath.Join(t.TempDir(), "repo-feat")

	p, err := RemoveWorktreePlan("/usr/bin/git", sysenv.Env{}, RemoveWorktreeRequest{
		RepoDir:      repoDir,
		WorktreePath: wtPath,
		Dirty:        true,
		Modified:     3,
	})
	if err != nil {
		t.Fatalf("RemoveWorktreePlan error: %v", err)
	}
	if slices.Contains(p.Steps[0].Argv, "--force") {
		t.Fatalf("dirty removal must NOT include --force by default: %v", p.Steps[0].Argv)
	}
	if len(p.Notes) == 0 {
		t.Fatal("expected dirty warning note")
	}
	if p.Toggle == nil {
		t.Fatal("expected opt-in --force toggle for dirty worktree")
	}
	forced := p.Toggle.Build(true)
	if !slices.Contains(forced.Steps[0].Argv, "--force") {
		t.Fatalf("opt-in forced plan should contain --force: %v", forced.Steps[0].Argv)
	}
}

func TestCreateWorktreeValidation(t *testing.T) {
	dir := t.TempDir()
	existing := filepath.Join(dir, "exists")
	if err := os.MkdirAll(existing, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := CreateWorktreePlan("/usr/bin/git", nil, CreateWorktreeRequest{
		RepoDir:    dir,
		TargetPath: existing,
		Branch:     "feat/ok",
		NewBranch:  true,
	}); err == nil {
		t.Fatal("expected error when target directory already exists")
	}
	if _, err := CreateWorktreePlan("/usr/bin/git", nil, CreateWorktreeRequest{
		RepoDir:    dir,
		TargetPath: filepath.Join(dir, "new"),
		Branch:     "-bad-flag",
		NewBranch:  true,
	}); err == nil {
		t.Fatal("expected error for branch name starting with dash")
	}
}

func TestRemoveWorktreePlanToggleReversibleAndCleanAction(t *testing.T) {
	dir := t.TempDir()
	wtPath := filepath.Join(dir, "..", "wt-dirty")

	createPlan, err := CreateWorktreePlan("/usr/bin/git", nil, CreateWorktreeRequest{
		RepoDir:    dir,
		TargetPath: filepath.Join(dir, "..", "wt-new"),
		Branch:     "feat/test",
		NewBranch:  true,
	})
	if err != nil {
		t.Fatalf("CreateWorktreePlan: %v", err)
	}
	if strings.HasSuffix(createPlan.Action, "…") {
		t.Fatalf("CreateWorktreePlan Action must not end with ellipsis: %q", createPlan.Action)
	}

	rmPlan, err := RemoveWorktreePlan("/usr/bin/git", nil, RemoveWorktreeRequest{
		RepoDir:      dir,
		WorktreePath: wtPath,
		Dirty:        true,
		Modified:     3,
	})
	if err != nil {
		t.Fatalf("RemoveWorktreePlan: %v", err)
	}
	if rmPlan.Toggle == nil || rmPlan.Toggle.Active {
		t.Fatalf("expected inactive toggle on dirty remove plan, got %+v", rmPlan.Toggle)
	}
	forced := rmPlan.Toggle.Build(true)
	if forced.Toggle == nil || !forced.Toggle.Active {
		t.Fatalf("force toggle must remain attached and active after enabling --force, got %+v", forced.Toggle)
	}
	if !strings.Contains(Command(forced.Steps[0].Argv), "--force") {
		t.Fatalf("expected --force in toggled plan argv: %v", forced.Steps[0].Argv)
	}
	reverted := forced.Toggle.Build(false)
	if reverted.Toggle == nil || reverted.Toggle.Active {
		t.Fatalf("force toggle must remain attached and inactive after disabling --force, got %+v", reverted.Toggle)
	}
	if strings.Contains(Command(reverted.Steps[0].Argv), "--force") {
		t.Fatalf("expected --force removed after toggling off: %v", reverted.Steps[0].Argv)
	}
}
