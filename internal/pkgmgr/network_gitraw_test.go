package pkgmgr

import (
	"path/filepath"
	"testing"
)

func TestGitRepoRawURLLinkedCheckout(t *testing.T) {
	root := t.TempDir()
	writeScoopFile(t, filepath.Join(root, ".git", "config"), "[remote \"origin\"]\nurl = https://github.com/org/bucket.git\n")
	writeScoopFile(t, filepath.Join(root, ".git", "refs", "remotes", "origin", "HEAD"), "ref: refs/remotes/origin/stable\n")
	dir := filepath.Join(root, "linked")
	if got := gitRepoRawURL(dir, "app.json"); got != "" {
		t.Fatalf("inherited enclosing repository: %s", got)
	}
	writeScoopFile(t, filepath.Join(dir, ".git"), "gitdir: ../.git/worktrees/linked\n")
	writeScoopFile(t, filepath.Join(root, ".git", "worktrees", "linked", "commondir"), "../..\n")
	if got := gitRepoRawURL(dir, "app.json"); got != "https://raw.githubusercontent.com/org/bucket/stable/app.json" {
		t.Fatalf("linked repository URL: %s", got)
	}
}
