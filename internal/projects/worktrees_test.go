package projects

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/sysenv"
)

type worktreeFakeRunner struct {
	results map[string]run.Result
}

func (f *worktreeFakeRunner) Run(_ context.Context, cmd run.Cmd) (run.Result, error) {
	joined := strings.Join(cmd.Args, " ")
	for key, res := range f.results {
		if strings.Contains(joined, key) {
			return res, nil
		}
	}
	return run.Result{ExitCode: 0}, nil
}

func TestParseWorktreesPorcelain(t *testing.T) {
	raw := strings.Join([]string{
		"worktree /Users/dev/code/portal-app",
		"HEAD 9a4f3b1234567890",
		"branch refs/heads/master",
		"",
		"worktree /Users/dev/code/portal-app-auth",
		"HEAD 1c2d3e4567890abc",
		"branch refs/heads/feat/oauth-refresh",
		"locked agent session in progress",
		"",
		"worktree /Users/dev/code/portal-app-detached",
		"HEAD deadbeef12345678",
		"detached",
		"",
		"worktree /Users/dev/code/portal-app-old",
		"HEAD 0011223344556677",
		"branch refs/heads/fix/old-pr",
		"prunable gitdir file points to non-existent location",
		"",
	}, "\n")

	got := ParseWorktreesPorcelain(raw)
	if len(got) != 4 {
		t.Fatalf("len = %d, want 4: %+v", len(got), got)
	}
	if !got[0].Main || got[0].Branch != "master" || got[0].Path != "/Users/dev/code/portal-app" {
		t.Fatalf("entry 0 = %+v", got[0])
	}
	if got[1].Main || got[1].Branch != "feat/oauth-refresh" || !got[1].Locked || got[1].LockReason != "agent session in progress" {
		t.Fatalf("entry 1 = %+v", got[1])
	}
	if !got[2].Detached || got[2].Branch != "" {
		t.Fatalf("entry 2 = %+v", got[2])
	}
	if !got[3].Prunable || got[3].Branch != "fix/old-pr" || got[3].PrunableReason == "" {
		t.Fatalf("entry 3 = %+v", got[3])
	}
}

func TestListAndEnrichWorktrees(t *testing.T) {
	mainDir := t.TempDir()
	wtDir := t.TempDir()
	nm := filepath.Join(wtDir, "node_modules")
	if err := os.MkdirAll(nm, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(nm, "pkg.bin"), make([]byte, 4096), 0o644); err != nil {
		t.Fatal(err)
	}
	// Fake git executable in a temp bin directory so findRealGit resolves it.
	binDir := t.TempDir()
	gitPath := filepath.Join(binDir, "git")
	if err := os.WriteFile(gitPath, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	env := sysenv.Env{"PATH=" + binDir}

	porcelain := "worktree " + mainDir + "\nHEAD 1111111\nbranch refs/heads/main\n\n" +
		"worktree " + wtDir + "\nHEAD 2222222\nbranch refs/heads/feat/ui\n\n"
	r := &worktreeFakeRunner{
		results: map[string]run.Result{
			"worktree list --porcelain": {ExitCode: 0, Stdout: []byte(porcelain)},
			mainDir + " status":         {ExitCode: 0, Stdout: []byte("## main...origin/main [behind 2]\n")},
			wtDir + " status":           {ExitCode: 0, Stdout: []byte("## feat/ui...origin/feat/ui [ahead 1]\n M src/app.go\n?? new.go\n")},
		},
	}

	wts, err := ListWorktrees(context.Background(), r, env, mainDir)
	if err != nil {
		t.Fatalf("ListWorktrees error: %v", err)
	}
	if len(wts) != 2 {
		t.Fatalf("len = %d, want 2", len(wts))
	}
	enriched := EnrichWorktrees(context.Background(), r, env, wts)
	if !enriched[0].StatusChecked || enriched[0].Dirty || enriched[0].Behind != 2 {
		t.Fatalf("main enriched = %+v", enriched[0])
	}
	if !enriched[1].StatusChecked || !enriched[1].Dirty || enriched[1].Modified != 2 || enriched[1].Ahead != 1 {
		t.Fatalf("wt enriched = %+v", enriched[1])
	}
	if enriched[1].ArtifactBytes != 4096 || !slices.Equal(enriched[1].ArtifactNames, []string{"node_modules"}) {
		t.Fatalf("wt artifacts = %d %v, want 4096 [node_modules]", enriched[1].ArtifactBytes, enriched[1].ArtifactNames)
	}
}
