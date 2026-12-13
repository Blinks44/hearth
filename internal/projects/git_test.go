package projects

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/Blinks44/hearth/internal/run"
)

func TestParseGitRemote(t *testing.T) {
	tests := []struct {
		raw         string
		wantDisplay string
		wantURL     string
	}{
		{"git@github.com:Blinks44/hearth.git", "github.com/Blinks44/hearth", "https://github.com/Blinks44/hearth"},
		{"ssh://git@gitlab.corp.local:2222/team/sub/repo.git", "gitlab.corp.local/team/sub/repo", "https://gitlab.corp.local/team/sub/repo"},
		{"https://user:secret-token@github.com/org/app.git", "github.com/org/app", "https://github.com/org/app"},
		{"http://git.local:8080/group/proj", "git.local:8080/group/proj", "http://git.local:8080/group/proj"},
		{"file:///tmp/repo", "", ""},
		{"/local/path/repo", "", ""},
	}
	for _, tt := range tests {
		gotDisplay, gotURL := parseGitRemote(tt.raw)
		if gotDisplay != tt.wantDisplay || gotURL != tt.wantURL {
			t.Errorf("parseGitRemote(%q) = (%q, %q), want (%q, %q)", tt.raw, gotDisplay, gotURL, tt.wantDisplay, tt.wantURL)
		}
	}
}

func TestReadGitInfoFilesAndWorktree(t *testing.T) {
	root := t.TempDir()
	dotGit := filepath.Join(root, ".git")
	if err := os.MkdirAll(dotGit, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dotGit, "HEAD"), []byte("ref: refs/heads/feat/skills\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := "[core]\n\trepositoryformatversion = 0\n[remote \"origin\"]\n\turl = git@github.com:acme/web.git\n"
	if err := os.WriteFile(filepath.Join(dotGit, "config"), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}

	got := readGitInfo(root, nil)
	if got == nil {
		t.Fatal("readGitInfo returned nil")
	}
	if got.Branch != "feat/skills" || got.Detached {
		t.Fatalf("branch = %q detached=%v", got.Branch, got.Detached)
	}
	if got.Remote != "github.com/acme/web" || got.RemoteURL != "https://github.com/acme/web" {
		t.Fatalf("remote = %q (%q)", got.Remote, got.RemoteURL)
	}

	// Subfolder inherits parent .git.
	sub := filepath.Join(root, "packages", "ui")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if subInfo := readGitInfo(sub, nil); subInfo == nil || subInfo.Branch != "feat/skills" {
		t.Fatalf("subfolder git info = %+v", subInfo)
	}

	// Worktree .git file pointing to worktree gitdir + commondir.
	wt := t.TempDir()
	wtGitDir := filepath.Join(dotGit, "worktrees", "wt1")
	if err := os.MkdirAll(wtGitDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wtGitDir, "HEAD"), []byte("0123456789abcdef\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wtGitDir, "commondir"), []byte("../..\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wt, ".git"), []byte("gitdir: "+wtGitDir+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	wtInfo := readGitInfo(wt, nil)
	if wtInfo == nil || wtInfo.Branch != "0123456" || !wtInfo.Detached || wtInfo.Remote != "github.com/acme/web" {
		t.Fatalf("worktree git info = %+v", wtInfo)
	}
}

func TestEnrichGitWithCLI(t *testing.T) {
	fake := &run.Fake{}
	fake.Stdout("## main...origin/main\n M package.json\n?? notes.txt\n",
		"/usr/bin/git", "--no-optional-locks", "-C", "/repo", "status", "--porcelain=v1", "-b")
	fake.Stdout("1760000000\x00feat: add tabs\n",
		"/usr/bin/git", "--no-optional-locks", "-C", "/repo", "log", "-1", "--format=%ct%x00%s")
	info := &GitInfo{}
	enrichGitWithCLI(context.Background(), fake, "/usr/bin/git", "/repo", []string{"PATH=/usr/bin"}, info)
	if info.Branch != "main" || !info.Dirty || info.Modified != 2 {
		t.Fatalf("status = %+v", info)
	}
	if info.LastCommit != "feat: add tabs" || !info.LastCommitAt.Equal(time.Unix(1760000000, 0)) {
		t.Fatalf("commit = %q at %v", info.LastCommit, info.LastCommitAt)
	}
}

func TestEnrichGitAheadBehindAndListBranches(t *testing.T) {
	info := &GitInfo{}
	parseGitStatus("## feat/ui...origin/feat/ui [ahead 2, behind 3]\n M app.go\n", info)
	if info.Branch != "feat/ui" || info.Upstream != "origin/feat/ui" || info.Ahead != 2 || info.Behind != 3 || !info.Dirty || info.Modified != 1 {
		t.Fatalf("parsed status = %+v", info)
	}

	// Verify read-only ListGitBranches with a fake git binary in PATH.
	fakeGit, env := fakeGitEnv(t)
	const sep = "\x1f"
	fake := &run.Fake{}
	fake.Stdout("## feat/ui...origin/feat/ui [ahead 1]\n",
		fakeGit, "--no-optional-locks", "-C", "/repo", "status", "--porcelain=v1", "-b")
	fake.Stdout(
		"*"+sep+"feat/ui"+sep+"origin/feat/ui"+sep+"[ahead 1]"+sep+"1760000100"+sep+"wip ui\n"+
			" "+sep+"master"+sep+"origin/master"+sep+"[behind 4]"+sep+"1760000000"+sep+"merge pr\n",
		fakeGit, "--no-optional-locks", "-C", "/repo", "for-each-ref",
		"--sort=-committerdate",
		"--format=%(HEAD)"+sep+"%(refname:short)"+sep+"%(upstream:short)"+sep+"%(upstream:track)"+sep+"%(committerdate:unix)"+sep+"%(subject)",
		"refs/heads",
	)
	fake.Stdout(
		sep+"origin/HEAD"+sep+sep+sep+"1760000000"+sep+"\n"+
			sep+"origin/master"+sep+sep+sep+"1760000000"+sep+"merge pr\n"+
			sep+"origin/release/2.0"+sep+sep+sep+"1759999000"+sep+"cut 2.0\n",
		fakeGit, "--no-optional-locks", "-C", "/repo", "for-each-ref",
		"--sort=-committerdate",
		"--format="+sep+"%(refname:short)"+sep+sep+sep+"%(committerdate:unix)"+sep+"%(subject)",
		"refs/remotes/origin",
	)
	fake.Stdout("origin/master\n",
		fakeGit, "--no-optional-locks", "-C", "/repo", "symbolic-ref", "--short", "refs/remotes/origin/HEAD")

	list, err := ListGitBranches(context.Background(), fake, env, "/repo")
	if err != nil {
		t.Fatalf("ListGitBranches: %v", err)
	}
	if list.Current != "feat/ui" || list.DefaultBranch != "master" || list.DefaultBehind != 4 || list.Dirty {
		t.Fatalf("branch list summary = %+v", list)
	}
	if len(list.Local) != 2 || !list.Local[0].Current || list.Local[0].Ahead != 1 || list.Local[1].Behind != 4 {
		t.Fatalf("local branches = %+v", list.Local)
	}
	if len(list.Remote) != 1 || list.Remote[0].Name != "release/2.0" || list.Remote[0].Upstream != "origin/release/2.0" {
		t.Fatalf("remote branches = %+v", list.Remote)
	}
}

func fakeGitEnv(t *testing.T) (string, []string) {
	t.Helper()
	binDir := t.TempDir()
	gitName := "git"
	if runtime.GOOS == "windows" {
		gitName = "git.exe"
	}
	fakeGit := filepath.Join(binDir, gitName)
	if err := os.WriteFile(fakeGit, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return fakeGit, []string{"PATH=" + binDir}
}
