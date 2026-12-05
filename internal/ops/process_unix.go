//go:build unix

package ops

import (
	"errors"
	"strconv"
	"syscall"
	"time"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/locales"
)

// stopProcess asks the process to quit with SIGTERM, which a server
// takes as Ctrl+C: it closes what it has open first.
func stopProcess(pid string) Step {
	return Step{Argv: []string{"kill", "-TERM", pid}, Timeout: 30 * time.Second}
}

// stopListener asks the listener and, when known, its owning dev-runner
// chain to quit with SIGTERM. Signaling the runner's process group tears down
// intermediate wrappers (pnpm/turbo/sh -c) and sibling watch tasks so IDEs
// and terminals see the run configuration exit cleanly.
func stopListener(l inventory.DatabaseListener, runnerPID uint64) Step {
	if runnerPID == 0 {
		return stopProcess(l.PID)
	}
	runnerStr := strconv.FormatUint(runnerPID, 10)
	if l.RunnerGroupLeader && int(runnerPID) != syscall.Getpgrp() {
		if l.PGID == runnerStr {
			return Step{Argv: []string{"kill", "-TERM", "--", "-" + runnerStr}, Timeout: 30 * time.Second}
		}
		return Step{Argv: []string{"kill", "-TERM", "--", l.PID, "-" + runnerStr}, Timeout: 30 * time.Second}
	}
	return Step{Argv: []string{"kill", "-TERM", l.PID, runnerStr}, Timeout: 30 * time.Second}
}

func processWhy() string { return locales.ProcessWhyUnix() }

// ProcessAlive reports whether a process with the given PID currently exists.
func ProcessAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}
