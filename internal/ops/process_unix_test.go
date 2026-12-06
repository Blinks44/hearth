//go:build unix

package ops

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"syscall"
	"testing"
	"time"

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

	t.Run("multiplex_subgroup_under_composer", func(t *testing.T) {
		l := base
		l.PID = "50150"
		l.PGID = "50140"
		l.RunnerPID = "50100"
		l.RunnerGroupLeader = false
		l.RunnerGroupPID = "50130"
		p, ok := ProcessPlan(l, nil)
		if !ok || len(p.Steps) != 1 {
			t.Fatalf("plan %+v, %v", p, ok)
		}
		want := []string{"kill", "-TERM", "--", "50150", "-50130", "50100"}
		if !slices.Equal(p.Steps[0].Argv, want) {
			t.Fatalf("argv = %q, want %q", p.Steps[0].Argv, want)
		}
	})

	t.Run("pnpm_v12_sh_subgroup_covers_listener", func(t *testing.T) {
		l := base
		l.PID = "60130"
		l.PGID = "60110"
		l.RunnerPID = "60100"
		l.RunnerGroupLeader = false
		l.RunnerGroupPID = "60110"
		p, ok := ProcessPlan(l, nil)
		if !ok || len(p.Steps) != 1 {
			t.Fatalf("plan %+v, %v", p, ok)
		}
		want := []string{"kill", "-TERM", "--", "-60110", "60100"}
		if !slices.Equal(p.Steps[0].Argv, want) {
			t.Fatalf("argv = %q, want %q", p.Steps[0].Argv, want)
		}
	})

	t.Run("interactive_composer_and_multiplex_both_groups", func(t *testing.T) {
		l := base
		l.PID = "50150"
		l.PGID = "50140"
		l.RunnerPID = "50100"
		l.RunnerGroupLeader = true
		l.RunnerGroupPID = "50130"
		p, ok := ProcessPlan(l, nil)
		if !ok || len(p.Steps) != 1 {
			t.Fatalf("plan %+v, %v", p, ok)
		}
		want := []string{"kill", "-TERM", "--", "50150", "-50130", "-50100"}
		if !slices.Equal(p.Steps[0].Argv, want) {
			t.Fatalf("argv = %q, want %q", p.Steps[0].Argv, want)
		}
	})
}

func TestSignalSurvivingRunnerGroupsSendsSIGINT(t *testing.T) {
	// Spawn a process group that ignores SIGTERM (like AdonisJS `ace serve --hmr`)
	// and exits cleanly on SIGINT.
	cmd := exec.Command("/bin/sh", "-c", "trap '' TERM; trap 'exit 0' INT; echo ready; while true; do sleep 1; done")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if cmd.Process != nil {
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		}
	})
	buf := make([]byte, 16)
	if _, err := stdout.Read(buf); err != nil {
		t.Fatal(err)
	}
	pgid := cmd.Process.Pid
	_ = syscall.Kill(-pgid, syscall.SIGTERM)

	l := inventory.DatabaseListener{
		PID:               strconv.Itoa(pgid + 100000),
		RunnerPID:         strconv.Itoa(pgid),
		RunnerGroupLeader: true,
	}
	signalSurvivingRunnerGroups(t.Context(), l, uint64(pgid))

	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("expected clean SIGINT exit 0, got %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("SIGTERM-ignoring runner group %d did not exit after SIGINT fallback", pgid)
	}
}
