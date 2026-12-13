package cleanup

import (
	"testing"
	"time"

	"github.com/Blinks44/hearth/internal/inventory"
)

func TestFindGitWorktreesUncheckedByDefault(t *testing.T) {
	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	sizes := &inventory.Sizes{
		Worktrees: []inventory.WorktreeCleanup{
			{
				RepoDir:  "/work/app",
				Path:     "/work/app-old-feat",
				Branch:   "feat/old",
				Prunable: false,
				Bytes:    450_000_000,
				Changed:  now.Add(-90 * 24 * time.Hour),
			},
			{
				RepoDir:  "/work/app",
				Path:     "/work/app-gone",
				Branch:   "fix/gone",
				Prunable: true,
				Reason:   "gitdir file points to non-existent location",
			},
			{
				RepoDir: "/work/excluded",
				Path:    "/work/excluded-wt",
				Branch:  "feat/skip",
				Bytes:   200_000_000,
				Changed: now.Add(-120 * 24 * time.Hour),
			},
		},
	}

	cands := FindWithOptions(&inventory.Snapshot{}, sizes, nil, nil, now, Options{
		Exclude: []string{"/work/excluded"},
	})
	if len(cands) != 2 {
		t.Fatalf("got %d candidates, want 2: %+v", len(cands), cands)
	}
	for _, c := range cands {
		if c.Kind != GitWorktree {
			t.Errorf("kind = %q, want %q", c.Kind, GitWorktree)
		}
		if c.Kind.Group() != Projects {
			t.Errorf("group = %v, want Projects", c.Kind.Group())
		}
		if c.Selected {
			t.Errorf("worktree candidate %q must be unchecked by default", c.ID)
		}
	}
	if cands[0].ID != "feat/old" || cands[0].Role != "stale" || cands[0].Frees() != 450_000_000 {
		t.Errorf("stale candidate = %+v", cands[0])
	}
	if cands[1].ID != "fix/gone" || cands[1].Role != "prunable" {
		t.Errorf("prunable candidate = %+v", cands[1])
	}
}
