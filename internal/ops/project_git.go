package ops

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/sysenv"
)

// GitAction identifies a safe, non-destructive Git operation on a project directory.
type GitAction string

const (
	// GitActionFetch runs `git fetch --prune`.
	GitActionFetch GitAction = "fetch"
	// GitActionPull runs `git pull --ff-only`.
	GitActionPull GitAction = "pull"
	// GitActionSwitch runs `git switch <branch>` (or `--track origin/<branch>`).
	GitActionSwitch GitAction = "switch"
	// GitActionUpdateDefault runs `git fetch origin <branch>:<branch>` to fast-forward
	// the local default branch (master/main) without leaving the current branch.
	GitActionUpdateDefault GitAction = "update-default"
)

// GitOpRequest describes a safe Git action to execute or plan in Dir.
type GitOpRequest struct {
	Dir         string
	Action      GitAction
	Branch      string
	RemoteTrack bool
}

// GitOpResult is the outcome of a direct safe Git action.
type GitOpResult struct {
	OK      bool
	Output  string
	ErrText string
}

const gitOpTimeout = 30 * time.Second

// SafeGitArgv builds the explicit argv for a non-destructive Git command.
// Hearth never issues --force, reset --hard, rebase, or merge commits here.
func SafeGitArgv(gitBin string, req GitOpRequest) ([]string, error) {
	if gitBin == "" {
		return nil, errors.New("git binary not found")
	}
	if !filepath.IsAbs(req.Dir) {
		return nil, errors.New("project directory must be an absolute path")
	}
	switch req.Action {
	case GitActionFetch:
		return []string{gitBin, "-C", req.Dir, "fetch", "--prune"}, nil
	case GitActionPull:
		return []string{gitBin, "-C", req.Dir, "pull", "--ff-only"}, nil
	case GitActionSwitch:
		if !validGitBranchName(req.Branch) {
			return nil, fmt.Errorf("invalid branch name %q", req.Branch)
		}
		if req.RemoteTrack {
			return []string{gitBin, "-C", req.Dir, "switch", "--track", "origin/" + req.Branch}, nil
		}
		return []string{gitBin, "-C", req.Dir, "switch", req.Branch}, nil
	case GitActionUpdateDefault:
		if !validGitBranchName(req.Branch) {
			return nil, fmt.Errorf("invalid default branch name %q", req.Branch)
		}
		return []string{gitBin, "-C", req.Dir, "fetch", "origin", req.Branch + ":" + req.Branch}, nil
	default:
		return nil, fmt.Errorf("unknown git action %q", req.Action)
	}
}

// RunProjectGit runs a safe Git action directly via internal/run with
// GIT_TERMINAL_PROMPT=0 so it never hangs waiting for interactive credentials.
func RunProjectGit(ctx context.Context, r run.Runner, env sysenv.Env, gitBin string, req GitOpRequest) GitOpResult {
	argv, err := SafeGitArgv(gitBin, req)
	if err != nil {
		return GitOpResult{ErrText: err.Error()}
	}
	gitEnv := append(append([]string(nil), env...), "GIT_TERMINAL_PROMPT=0")
	res, err := r.Run(ctx, run.Cmd{
		Args:    argv,
		Dir:     req.Dir,
		Env:     gitEnv,
		Timeout: gitOpTimeout,
	})
	combined := strings.TrimSpace(strings.TrimSpace(string(res.Stdout)) + "\n" + strings.TrimSpace(string(res.Stderr)))
	if err != nil {
		msg := err.Error()
		if combined != "" {
			msg = combined
		}
		return GitOpResult{Output: combined, ErrText: msg}
	}
	if res.ExitCode != 0 {
		msg := combined
		if msg == "" {
			msg = fmt.Sprintf("git exited with status %d", res.ExitCode)
		}
		return GitOpResult{Output: combined, ErrText: msg}
	}
	return GitOpResult{OK: true, Output: combined}
}

// PlanProjectGit creates a reviewable ops.Plan for a safe Git action (used when
// the working tree has uncommitted changes or the user reviews the command).
func PlanProjectGit(gitBin string, env sysenv.Env, req GitOpRequest, title, why, actionLabel, warningNote string) (Plan, error) {
	argv, err := SafeGitArgv(gitBin, req)
	if err != nil {
		return Plan{}, err
	}
	gitEnv := append(append([]string(nil), env...), "GIT_TERMINAL_PROMPT=0")
	var notes []Note
	if warningNote != "" {
		notes = append(notes, Note{Title: warningNote})
	}
	return Plan{
		Title:  title,
		Why:    why,
		Action: actionLabel,
		Notes:  notes,
		Env:    gitEnv,
		Steps: []Step{{
			Argv:    argv,
			Dir:     req.Dir,
			Timeout: gitOpTimeout,
		}},
	}, nil
}

func validGitBranchName(name string) bool {
	if name == "" || strings.HasPrefix(name, "-") || strings.Contains(name, "..") || strings.ContainsAny(name, " \t\r\n~^:?*\\") {
		return false
	}
	return true
}
