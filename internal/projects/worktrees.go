package projects

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/sysenv"
)

// Worktree describes one Git worktree entry parsed from `git worktree list --porcelain`.
type Worktree struct {
	Path           string
	HEAD           string
	Branch         string
	Main           bool
	Bare           bool
	Detached       bool
	Locked         bool
	LockReason     string
	Prunable       bool
	PrunableReason string
	// On-demand detail fields populated by EnrichWorktrees (not during global scans).
	StatusChecked bool
	Dirty         bool
	Modified      int
	Ahead         int
	Behind        int
	ArtifactBytes int64
	ArtifactNames []string
	LastChanged   time.Time
}

// ParseWorktreesPorcelain parses the output of `git worktree list --porcelain`.
func ParseWorktreesPorcelain(out string) []Worktree {
	var items []Worktree
	var cur *Worktree
	flush := func() {
		if cur != nil && cur.Path != "" {
			items = append(items, *cur)
		}
		cur = nil
	}
	for raw := range strings.SplitSeq(strings.ReplaceAll(out, "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" {
			flush()
			continue
		}
		switch {
		case strings.HasPrefix(line, "worktree "):
			flush()
			p := strings.TrimSpace(strings.TrimPrefix(line, "worktree "))
			if p != "" {
				cur = &Worktree{Path: filepath.Clean(p)}
			}
		case cur == nil:
			continue
		case strings.HasPrefix(line, "HEAD "):
			cur.HEAD = strings.TrimSpace(strings.TrimPrefix(line, "HEAD "))
		case strings.HasPrefix(line, "branch "):
			ref := strings.TrimSpace(strings.TrimPrefix(line, "branch "))
			cur.Branch = strings.TrimPrefix(ref, "refs/heads/")
		case line == "bare":
			cur.Bare = true
		case line == "detached":
			cur.Detached = true
		case line == "locked":
			cur.Locked = true
		case strings.HasPrefix(line, "locked "):
			cur.Locked = true
			cur.LockReason = strings.TrimSpace(strings.TrimPrefix(line, "locked "))
		case line == "prunable":
			cur.Prunable = true
		case strings.HasPrefix(line, "prunable "):
			cur.Prunable = true
			cur.PrunableReason = strings.TrimSpace(strings.TrimPrefix(line, "prunable "))
		}
	}
	flush()
	if len(items) > 0 {
		items[0].Main = true
	}
	return items
}

// ListWorktrees runs read-only `git --no-optional-locks -C <dir> worktree list --porcelain`.
func ListWorktrees(ctx context.Context, r run.Runner, env sysenv.Env, dir string) ([]Worktree, error) {
	if r == nil {
		return nil, errors.New("runner unavailable")
	}
	bin := findRealGit(env)
	if bin == "" {
		return nil, errors.New("git binary not found")
	}
	if !filepath.IsAbs(dir) {
		return nil, errors.New("project directory must be an absolute path")
	}
	gitEnv := append(append([]string(nil), env...), "GIT_OPTIONAL_LOCKS=0", "GIT_TERMINAL_PROMPT=0")
	res, err := r.Run(ctx, run.Cmd{
		Args:    []string{bin, "--no-optional-locks", "-C", dir, "worktree", "list", "--porcelain"},
		Env:     gitEnv,
		Timeout: gitReadTimeout,
	})
	if err != nil {
		return nil, err
	}
	if res.ExitCode != 0 {
		msg := strings.TrimSpace(string(res.Stderr))
		if msg == "" {
			msg = strings.TrimSpace(string(res.Stdout))
		}
		if msg == "" {
			msg = "git worktree list failed"
		}
		return nil, errors.New(msg)
	}
	return ParseWorktreesPorcelain(string(res.Stdout)), nil
}

// EnrichWorktrees inspects dirty status, ahead/behind counts, and local
// dependency/build artifact sizes for each existing worktree. Intended for
// on-demand calls when viewing Project Detail, never during global scans.
func EnrichWorktrees(ctx context.Context, r run.Runner, env sysenv.Env, items []Worktree) []Worktree {
	out := slices.Clone(items)
	bin := findRealGit(env)
	gitEnv := append(append([]string(nil), env...), "GIT_OPTIONAL_LOCKS=0", "GIT_TERMINAL_PROMPT=0")
	for i := range out {
		if ctx.Err() != nil {
			break
		}
		wt := &out[i]
		if wt.Bare || wt.Prunable || wt.Path == "" {
			continue
		}
		info, err := os.Stat(wt.Path)
		if err != nil || !info.IsDir() {
			continue
		}
		wt.LastChanged = worktreeLastChanged(wt.Path, info.ModTime())
		if bin != "" && r != nil {
			if res, err := r.Run(ctx, run.Cmd{
				Args:    []string{bin, "--no-optional-locks", "-C", wt.Path, "status", "--porcelain=v1", "-b"},
				Env:     gitEnv,
				Timeout: gitReadTimeout,
			}); err == nil && res.ExitCode == 0 {
				var gi GitInfo
				parseGitStatus(string(res.Stdout), &gi)
				wt.StatusChecked = true
				wt.Dirty = gi.Dirty
				wt.Modified = gi.Modified
				wt.Ahead = gi.Ahead
				wt.Behind = gi.Behind
				if wt.Branch == "" && gi.Branch != "" {
					wt.Branch = gi.Branch
				}
			}
		}
		wt.ArtifactBytes, wt.ArtifactNames = measureWorktreeArtifacts(ctx, wt.Path)
	}
	return out
}

var worktreeArtifactDirs = []string{
	"node_modules",
	"vendor",
	".venv",
	"venv",
	"target",
	".next",
	".nuxt",
	"dist",
	"build",
	".turbo",
}

func measureWorktreeArtifacts(ctx context.Context, dir string) (int64, []string) {
	var total int64
	var names []string
	for _, name := range worktreeArtifactDirs {
		if ctx.Err() != nil {
			break
		}
		sub := filepath.Join(dir, name)
		st, err := os.Lstat(sub)
		if err != nil || !st.IsDir() {
			continue
		}
		sz := quickDirBytes(ctx, sub)
		names = append(names, name)
		total += sz
	}
	return total, names
}

func quickDirBytes(ctx context.Context, root string) int64 {
	var total int64
	_ = filepath.WalkDir(root, func(_ string, d fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil || d.IsDir() {
			return nil
		}
		if info, ierr := d.Info(); ierr == nil && info.Mode().IsRegular() {
			total += info.Size()
		}
		return nil
	})
	return total
}

// StaleWorktreeCandidate summarizes a prunable or stale non-main worktree
// discovered for a tracked project, suitable for surfacing in Cleanup.
type StaleWorktreeCandidate struct {
	RepoDir  string
	Path     string
	Branch   string
	Prunable bool
	Reason   string
	Bytes    int64
	Changed  time.Time
}

// FindCleanupWorktrees lists non-main worktrees across tracked Git projects that
// are either prunable (missing directory on disk) or untouched longer than staleAfter.
// Always read-only.
func FindCleanupWorktrees(ctx context.Context, r run.Runner, env sysenv.Env, ps []Project, staleAfter time.Duration, now time.Time) []StaleWorktreeCandidate {
	if r == nil || findRealGit(env) == "" {
		return nil
	}
	seenRepo := map[string]bool{}
	seenWT := map[string]bool{}
	var out []StaleWorktreeCandidate
	for _, p := range ps {
		if ctx.Err() != nil {
			break
		}
		if p.Git == nil || p.Dir == "" {
			continue
		}
		_, commonDir, ok := findGitDirs(p.Dir)
		if !ok {
			continue
		}
		if seenRepo[commonDir] {
			continue
		}
		seenRepo[commonDir] = true
		wts, err := ListWorktrees(ctx, r, env, p.Dir)
		if err != nil || len(wts) <= 1 {
			continue
		}
		for _, wt := range wts {
			if wt.Main || wt.Bare || wt.Path == "" {
				continue
			}
			clean := filepath.Clean(wt.Path)
			if seenWT[clean] {
				continue
			}
			seenWT[clean] = true
			if wt.Prunable {
				out = append(out, StaleWorktreeCandidate{
					RepoDir:  p.Dir,
					Path:     clean,
					Branch:   wt.Branch,
					Prunable: true,
					Reason:   wt.PrunableReason,
				})
				continue
			}
			st, err := os.Stat(clean)
			if err != nil || !st.IsDir() {
				out = append(out, StaleWorktreeCandidate{
					RepoDir:  p.Dir,
					Path:     clean,
					Branch:   wt.Branch,
					Prunable: true,
					Reason:   "directory missing",
				})
				continue
			}
			changed := worktreeLastChanged(clean, st.ModTime())
			if staleAfter > 0 && now.Sub(changed) >= staleAfter {
				bytes, _ := measureWorktreeArtifacts(ctx, clean)
				out = append(out, StaleWorktreeCandidate{
					RepoDir:  p.Dir,
					Path:     clean,
					Branch:   wt.Branch,
					Prunable: false,
					Bytes:    bytes,
					Changed:  changed,
				})
			}
		}
	}
	return out
}

func worktreeLastChanged(dir string, dirMod time.Time) time.Time {
	last := dirMod
	if gitTime := gitChangedTime(dir); gitTime.After(last) {
		last = gitTime
	}
	return last
}
