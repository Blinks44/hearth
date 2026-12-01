package ops

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Blinks44/hearth/internal/run"
)

func TestSafeGitArgv(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "repo")
	tests := []struct {
		name    string
		req     GitOpRequest
		want    []string
		wantErr bool
	}{
		{
			name: "fetch",
			req:  GitOpRequest{Dir: dir, Action: GitActionFetch},
			want: []string{"/usr/bin/git", "-C", dir, "fetch", "--prune"},
		},
		{
			name: "pull ff-only",
			req:  GitOpRequest{Dir: dir, Action: GitActionPull},
			want: []string{"/usr/bin/git", "-C", dir, "pull", "--ff-only"},
		},
		{
			name: "switch local",
			req:  GitOpRequest{Dir: dir, Action: GitActionSwitch, Branch: "feat/stage-5"},
			want: []string{"/usr/bin/git", "-C", dir, "switch", "feat/stage-5"},
		},
		{
			name: "switch remote track",
			req:  GitOpRequest{Dir: dir, Action: GitActionSwitch, Branch: "release/1.2", RemoteTrack: true},
			want: []string{"/usr/bin/git", "-C", dir, "switch", "--track", "origin/release/1.2"},
		},
		{
			name: "update default",
			req:  GitOpRequest{Dir: dir, Action: GitActionUpdateDefault, Branch: "master"},
			want: []string{"/usr/bin/git", "-C", dir, "fetch", "origin", "master:master"},
		},
		{
			name:    "reject flag injection",
			req:     GitOpRequest{Dir: dir, Action: GitActionSwitch, Branch: "--force"},
			wantErr: true,
		},
		{
			name:    "reject relative dir",
			req:     GitOpRequest{Dir: "relative/path", Action: GitActionFetch},
			wantErr: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := SafeGitArgv("/usr/bin/git", tc.req)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error, got argv=%v", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !slices.Equal(got, tc.want) {
				t.Fatalf("argv = %v, want %v", got, tc.want)
			}
			for _, arg := range got {
				if arg == "--force" || arg == "-f" || arg == "--hard" {
					t.Fatalf("destructive flag %q in %v", arg, got)
				}
			}
		})
	}
}

func TestRunProjectGitAndPlan(t *testing.T) {
	dir := t.TempDir()
	fake := &run.Fake{}
	fake.Stdout("Switched to branch 'main'\n", "/usr/bin/git", "-C", dir, "switch", "main")
	fake.Set(run.Result{ExitCode: 128, Stderr: []byte("fatal: Not possible to fast-forward, aborting.")}, nil, "/usr/bin/git", "-C", dir, "pull", "--ff-only")

	okRes := RunProjectGit(t.Context(), fake, nil, "/usr/bin/git", GitOpRequest{Dir: dir, Action: GitActionSwitch, Branch: "main"})
	if !okRes.OK {
		t.Fatalf("expected OK, got %+v", okRes)
	}
	failRes := RunProjectGit(t.Context(), fake, nil, "/usr/bin/git", GitOpRequest{Dir: dir, Action: GitActionPull})
	if failRes.OK || !strings.Contains(failRes.ErrText, "fast-forward") {
		t.Fatalf("expected fast-forward error, got %+v", failRes)
	}
	for _, call := range fake.Calls() {
		if !slices.Contains(call.Env, "GIT_TERMINAL_PROMPT=0") {
			t.Errorf("expected GIT_TERMINAL_PROMPT=0 in env for %v", call.Args)
		}
	}

	plan, err := PlanProjectGit("/usr/bin/git", nil, GitOpRequest{Dir: dir, Action: GitActionSwitch, Branch: "main"}, "Switch", "Why", "Switch", "Dirty tree")
	if err != nil {
		t.Fatalf("PlanProjectGit error: %v", err)
	}
	if len(plan.Steps) != 1 || len(plan.Notes) != 1 || plan.Notes[0].Title != "Dirty tree" {
		t.Fatalf("unexpected plan: %+v", plan)
	}
}
