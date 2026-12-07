//go:build !windows

package run

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestDetach(t *testing.T) {
	res, err := Exec{}.Run(t.Context(), Cmd{Args: []string{"/bin/sh", "-c", `echo $$ $(ps -o pgid= -p $$)`}})
	if err != nil {
		t.Fatal(err)
	}
	f := strings.Fields(string(res.Stdout))
	if len(f) != 2 || f[0] != f[1] {
		t.Fatalf("not a process group of its own: %q", res.Stdout)
	}
}

func TestExecRunKillGroupCancelsGrandchild(t *testing.T) {
	t.Parallel()
	pidFile := filepath.Join(t.TempDir(), "child.pid")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	go func() {
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			if b, err := os.ReadFile(pidFile); err == nil && strings.TrimSpace(string(b)) != "" {
				cancel()
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
		cancel()
	}()

	_, err := Exec{}.Run(ctx, Cmd{
		Args:      []string{"/bin/sh", "-c", `sleep 30 & echo $! > "$1"; wait`, "_", pidFile},
		KillGroup: true,
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
	raw, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatalf("child pid file not written: %v", err)
	}
	childPID, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil || childPID <= 1 {
		t.Fatalf("bad child pid %q: %v", string(raw), err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if err := syscall.Kill(childPID, 0); errors.Is(err, syscall.ESRCH) {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	_ = syscall.Kill(childPID, syscall.SIGKILL)
	t.Fatalf("grandchild pid %d survived Exec.Run cancel with KillGroup=true", childPID)
}

func TestLinesCancelWithInheritedPipe(t *testing.T) {
	t.Parallel()
	for _, stream := range []struct {
		name string
		read func(context.Context, Cmd, func(string)) error
	}{
		{"stdout", Lines},
		{"combined", CombinedLines},
	} {
		t.Run(stream.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			// The grandchild holds the pipe open after its parent is stopped.
			cmd := Cmd{Args: []string{"/bin/sh", "-c", "sleep 5 & echo ready; wait"}}
			start := time.Now()
			err := stream.read(ctx, cmd, func(line string) {
				if line == "ready" {
					cancel()
				}
			})
			if !errors.Is(err, context.Canceled) || time.Since(start) >= 3*time.Second {
				t.Fatalf("canceled stream after %v: %v", time.Since(start), err)
			}
		})
	}
}

func TestCombinedLinesStopGraceAllowsSIGINTCleanup(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	marker := filepath.Join(t.TempDir(), "cleaned")
	// Emulate a `make dev` / `docker compose up` script whose Ctrl+C (SIGINT)
	// handler prints shutdown logs and takes ~200ms to stop containers cleanly.
	script := `trap 'echo stopping; sleep 0.2; echo cleaned > "$1"; echo done; exit 0' INT; echo ready; while true; do sleep 0.05; done`
	cmd := Cmd{
		Args:      []string{"/bin/sh", "-c", script, "_", marker},
		KillGroup: true,
		Interrupt: true,
		StopGrace: 4 * time.Second,
	}
	var got []string
	err := CombinedLines(ctx, cmd, func(line string) {
		got = append(got, line)
		if line == "ready" {
			cancel()
		}
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if _, statErr := os.Stat(marker); statErr != nil {
		t.Fatalf("SIGINT cleanup did not finish before process kill: %v (lines: %q)", statErr, got)
	}
	joined := strings.Join(got, "\n")
	if !strings.Contains(joined, "stopping") || !strings.Contains(joined, "done") {
		t.Fatalf("shutdown output was cut off prematurely: %q", got)
	}
}
