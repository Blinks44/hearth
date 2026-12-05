//go:build unix

package ops

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"syscall"
	"testing"

	"github.com/Blinks44/hearth/internal/inventory"
)

func TestProcessPlanRunnerChainUnix(t *testing.T) {
	base := inventory.DatabaseListener{
		Address: "127.0.0.1",
		Port:    "3100",
		Process: "node",
		PID:     "37150",
		PGID:    "37150",
		Path:    filepath.FromSlash("/opt/homebrew/bin/node"),
		Own:     true,
	}

	t.Run("runner_group_leader_different_pgid", func(t *testing.T) {
		l := base
		l.RunnerPID = "37116"
		l.RunnerGroupLeader = true
		p, ok := ProcessPlan(l, nil)
		if !ok || len(p.Steps) != 1 {
			t.Fatalf("plan %+v, %v", p, ok)
		}
		want := []string{"kill", "-TERM", "--", "37150", "-37116"}
		if !slices.Equal(p.Steps[0].Argv, want) {
			t.Fatalf("argv = %q, want %q", p.Steps[0].Argv, want)
		}
	})

	t.Run("runner_group_leader_same_pgid", func(t *testing.T) {
		l := base
		l.PGID = "37116"
		l.RunnerPID = "37116"
		l.RunnerGroupLeader = true
		p, ok := ProcessPlan(l, nil)
		if !ok || len(p.Steps) != 1 {
			t.Fatalf("plan %+v, %v", p, ok)
		}
		want := []string{"kill", "-TERM", "--", "-37116"}
		if !slices.Equal(p.Steps[0].Argv, want) {
			t.Fatalf("argv = %q, want %q", p.Steps[0].Argv, want)
		}
	})

	t.Run("runner_not_group_leader", func(t *testing.T) {
		l := base
		l.RunnerPID = "37116"
		l.RunnerGroupLeader = false
		p, ok := ProcessPlan(l, nil)
		if !ok || len(p.Steps) != 1 {
			t.Fatalf("plan %+v, %v", p, ok)
		}
		want := []string{"kill", "-TERM", "37150", "37116"}
		if !slices.Equal(p.Steps[0].Argv, want) {
			t.Fatalf("argv = %q, want %q", p.Steps[0].Argv, want)
		}
	})

	t.Run("ignores_unsafe_runner_pids", func(t *testing.T) {
		for _, badRunner := range []string{"", "0", "1", base.PID, strconv.Itoa(os.Getpid()), "not-a-pid"} {
			l := base
			l.RunnerPID = badRunner
			l.RunnerGroupLeader = true
			p, ok := ProcessPlan(l, nil)
			if !ok || len(p.Steps) != 1 {
				t.Fatalf("runner %q: plan %+v, %v", badRunner, p, ok)
			}
			want := []string{"kill", "-TERM", "37150"}
			if !slices.Equal(p.Steps[0].Argv, want) {
				t.Fatalf("runner %q: argv = %q, want %q", badRunner, p.Steps[0].Argv, want)
			}
		}
	})

	t.Run("never_signals_hearth_own_pgrp", func(t *testing.T) {
		selfPgrp := strconv.Itoa(syscall.Getpgrp())
		if selfPgrp == strconv.Itoa(os.Getpid()) || selfPgrp == base.PID {
			// Skip only if test runner happens to lead its own pgrp (already blocked by self-PID guard).
			return
		}
		l := base
		l.RunnerPID = selfPgrp
		l.RunnerGroupLeader = true
		p, ok := ProcessPlan(l, nil)
		if !ok || len(p.Steps) != 1 {
			t.Fatalf("plan %+v, %v", p, ok)
		}
		want := []string{"kill", "-TERM", "37150", selfPgrp}
		if !slices.Equal(p.Steps[0].Argv, want) {
			t.Fatalf("argv = %q, want %q", p.Steps[0].Argv, want)
		}
	})
}
