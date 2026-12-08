package ops

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Blinks44/hearth/internal/store"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/locales"
)

// WorktreeEnvMode controls how .env is brought into a newly created Git worktree.
type WorktreeEnvMode int

const (
	WorktreeEnvNone WorktreeEnvMode = iota
	WorktreeEnvCopy
	WorktreeEnvSymlink
)

// CreateWorktreeRequest describes a new Git worktree to plan.
type CreateWorktreeRequest struct {
	RepoDir    string
	TargetPath string
	Branch     string
	BaseBranch string
	NewBranch  bool
	EnvMode    WorktreeEnvMode
}

// RemoveWorktreeRequest describes a Git worktree removal to plan.
type RemoveWorktreeRequest struct {
	RepoDir      string
	WorktreePath string
	Dirty        bool
	Modified     int
	Force        bool
}

// DefaultWorktreePath computes a clean default target path for a new worktree
// either beside the repository ("sibling") or inside "<repo>/.worktrees/".
func DefaultWorktreePath(repoDir, branch string, nested bool) string {
	cleanRepo := filepath.Clean(strings.TrimSpace(repoDir))
	if cleanRepo == "" || cleanRepo == "." {
		return ""
	}
	slug := sanitizeWorktreeSlug(branch)
	if slug == "" {
		slug = "worktree"
	}
	if nested {
		return filepath.Join(cleanRepo, ".worktrees", slug)
	}
	parent := filepath.Dir(cleanRepo)
	base := filepath.Base(cleanRepo)
	return filepath.Join(parent, base+"-"+slug)
}

func sanitizeWorktreeSlug(branch string) string {
	s := strings.TrimSpace(branch)
	if s == "" {
		return ""
	}
	var b strings.Builder
	prevDash := false
	for _, r := range strings.ToLower(s) {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			b.WriteRune(r)
			prevDash = false
		default:
			if !prevDash && b.Len() > 0 {
				b.WriteByte('-')
				prevDash = true
			}
		}
	}
	return strings.Trim(b.String(), "-")
}

// CreateWorktreePlan builds a reviewed ops.Plan that creates a linked Git worktree
// and optionally copies/symlinks .env without ever reading or logging secret values.
func CreateWorktreePlan(gitBin string, env sysenv.Env, req CreateWorktreeRequest) (Plan, error) {
	if gitBin == "" {
		return Plan{}, errors.New("git binary not found")
	}
	if !filepath.IsAbs(req.RepoDir) {
		return Plan{}, errors.New("repository path must be absolute")
	}
	if !filepath.IsAbs(req.TargetPath) {
		return Plan{}, errors.New("worktree target path must be absolute")
	}
	repoDir := filepath.Clean(req.RepoDir)
	targetPath := filepath.Clean(req.TargetPath)
	if store.PathKey(repoDir) == store.PathKey(targetPath) {
		return Plan{}, errors.New("worktree target path must differ from repository path")
	}
	if _, err := os.Lstat(targetPath); err == nil {
		return Plan{}, errors.New(locales.WorktreePathExists())
	} else if !errors.Is(err, os.ErrNotExist) {
		return Plan{}, fmt.Errorf("check target path: %w", err)
	}
	branch := strings.TrimSpace(req.Branch)
	if !validGitBranchName(branch) {
		return Plan{}, fmt.Errorf("invalid branch name %q", branch)
	}
	baseBranch := strings.TrimSpace(req.BaseBranch)
	if req.NewBranch && baseBranch != "" && !validGitBranchName(baseBranch) {
		return Plan{}, fmt.Errorf("invalid base branch name %q", baseBranch)
	}

	argv := []string{gitBin, "-C", repoDir, "worktree", "add"}
	if req.NewBranch {
		argv = append(argv, "-b", branch, targetPath)
		if baseBranch != "" {
			argv = append(argv, baseBranch)
		}
	} else {
		argv = append(argv, targetPath, branch)
	}

	gitEnv := append(append([]string(nil), env...), "GIT_TERMINAL_PROMPT=0")
	steps := []Step{
		{
			Argv:    argv,
			Dir:     repoDir,
			Timeout: gitOpTimeout,
			Undo: &Step{
				Argv:    []string{gitBin, "-C", repoDir, "worktree", "remove", targetPath},
				Dir:     repoDir,
				Timeout: gitOpTimeout,
			},
		},
	}

	changes := []string{targetPath}
	if req.EnvMode != WorktreeEnvNone {
		srcEnv := filepath.Join(repoDir, ".env")
		dstEnv := filepath.Join(targetPath, ".env")
		if info, err := os.Stat(srcEnv); err == nil && info.Mode().IsRegular() {
			steps = append(steps, Step{
				CopyFile: &FileCopy{
					Src:       srcEnv,
					Dst:       dstEnv,
					Symlink:   req.EnvMode == WorktreeEnvSymlink,
					Exclusive: true,
					Mode:      0o600,
				},
				Note: locales.WorktreeCopyEnvHint(),
			})
			changes = append(changes, dstEnv)
		}
	}

	return Plan{
		Title:   locales.WorktreeCreatePlanTitle(),
		Why:     locales.WorktreeCreatePlanWhy(branch, targetPath),
		Action:  strings.TrimSuffix(locales.WorktreeCreateAction(), "…"),
		Env:     gitEnv,
		Steps:   steps,
		Changes: changes,
	}, nil
}

// RemoveWorktreePlan builds a reviewed ops.Plan for `git worktree remove`.
// Never passes --force by default; if the worktree is dirty, adds an explicit
// warning note and an opt-in toggle so the user must explicitly approve --force.
func RemoveWorktreePlan(gitBin string, env sysenv.Env, req RemoveWorktreeRequest) (Plan, error) {
	if gitBin == "" {
		return Plan{}, errors.New("git binary not found")
	}
	if !filepath.IsAbs(req.RepoDir) || !filepath.IsAbs(req.WorktreePath) {
		return Plan{}, errors.New("worktree paths must be absolute")
	}
	repoDir := filepath.Clean(req.RepoDir)
	wtPath := filepath.Clean(req.WorktreePath)
	if store.PathKey(repoDir) == store.PathKey(wtPath) {
		return Plan{}, errors.New("cannot remove main repository working tree")
	}
	gitEnv := append(append([]string(nil), env...), "GIT_TERMINAL_PROMPT=0")

	var build func(force bool) Plan
	build = func(force bool) Plan {
		argv := []string{gitBin, "-C", repoDir, "worktree", "remove"}
		if force {
			argv = append(argv, "--force")
		}
		argv = append(argv, wtPath)
		p := Plan{
			Title:  locales.WorktreeRemovePlanTitle(),
			Why:    locales.WorktreeRemovePlanWhy(wtPath),
			Action: locales.WorktreeRemoveAction(),
			Env:    gitEnv,
			Steps: []Step{{
				Argv:    argv,
				Dir:     repoDir,
				Timeout: gitOpTimeout,
			}},
			Changes: []string{wtPath},
		}
		if req.Dirty {
			count := req.Modified
			if count <= 0 {
				count = 1
			}
			p.Notes = []Note{{
				Title: locales.WorktreeRemoveDirtyTitle(),
				Text:  locales.WorktreeRemoveDirtyText(count),
				Tag:   "dirty",
			}}
			p.Toggle = &PlanToggle{
				Label:   locales.WorktreeRemoveForceToggle(),
				Caption: locales.WorktreeRemoveForceCaption(),
				Active:  force,
				Build:   build,
			}
		}
		return p
	}

	return build(req.Force), nil
}

// PruneWorktreesPlan builds a reviewed ops.Plan running `git worktree prune`
// to clean up administrative metadata for deleted worktree directories.
func PruneWorktreesPlan(gitBin string, env sysenv.Env, repoDir string) (Plan, error) {
	if gitBin == "" {
		return Plan{}, errors.New("git binary not found")
	}
	if !filepath.IsAbs(repoDir) {
		return Plan{}, errors.New("repository path must be absolute")
	}
	cleanRepo := filepath.Clean(repoDir)
	gitEnv := append(append([]string(nil), env...), "GIT_TERMINAL_PROMPT=0")
	return Plan{
		Title:  locales.WorktreePrunePlanTitle(),
		Why:    locales.WorktreePrunePlanWhy(),
		Action: locales.WorktreePruneBtn(),
		Env:    gitEnv,
		Steps: []Step{{
			Argv:    []string{gitBin, "-C", cleanRepo, "worktree", "prune"},
			Dir:     cleanRepo,
			Timeout: gitOpTimeout,
		}},
	}, nil
}
