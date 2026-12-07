//go:build unix

package ops

import (
	"context"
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

func forceStopProcess(pid string) Step {
	return Step{Argv: []string{"kill", "-KILL", pid}, Timeout: 30 * time.Second}
}

func runnerGroupPGIDs(l inventory.DatabaseListener, runnerPID uint64) []int {
	if runnerPID == 0 {
		return nil
	}
	selfPgrp := syscall.Getpgrp()
	var pgids []int
	if groupPID, hasGroup := validRunnerPID(l.RunnerGroupPID, l.PID); hasGroup && groupPID != runnerPID && int(groupPID) != selfPgrp {
		pgids = append(pgids, int(groupPID))
	}
	if l.RunnerGroupLeader && int(runnerPID) != selfPgrp {
		pgids = append(pgids, int(runnerPID))
	}
	return pgids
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
	selfPgrp := syscall.Getpgrp()
	useRunnerGroup := l.RunnerGroupLeader && int(runnerPID) != selfPgrp

	groupPID, hasGroup := validRunnerPID(l.RunnerGroupPID, l.PID)
	useSubGroup := hasGroup && groupPID != runnerPID && int(groupPID) != selfPgrp
	groupStr := ""
	if useSubGroup {
		groupStr = strconv.FormatUint(groupPID, 10)
	}

	if !useRunnerGroup && !useSubGroup {
		return Step{Argv: []string{"kill", "-TERM", l.PID, runnerStr}, Timeout: 30 * time.Second}
	}

	argv := []string{"kill", "-TERM", "--"}
	listenerCovered := (useRunnerGroup && l.PGID == runnerStr) || (useSubGroup && l.PGID == groupStr)
	if !listenerCovered {
		argv = append(argv, l.PID)
	}
	if useSubGroup {
		argv = append(argv, "-"+groupStr)
	}
	if useRunnerGroup {
		argv = append(argv, "-"+runnerStr)
	} else {
		argv = append(argv, runnerStr)
	}
	return Step{Argv: argv, Timeout: 30 * time.Second}
}

// signalSurvivingRunnerGroups sends SIGINT to validated dev-runner process
// groups that survive SIGTERM (for example AdonisJS `ace serve --hmr`, which
// only handles Ctrl+C / SIGINT). Groups that already exited on SIGTERM return
// ESRCH on the first probe with zero extra delay.
func signalSurvivingRunnerGroups(ctx context.Context, l inventory.DatabaseListener, runnerPID uint64) {
	pgids := runnerGroupPGIDs(l, runnerPID)
	if len(pgids) == 0 {
		return
	}
	anyAlive := func() []int {
		var alive []int
		for _, pgid := range pgids {
			if pgid > 1 && syscall.Kill(-pgid, 0) == nil {
				alive = append(alive, pgid)
			}
		}
		return alive
	}
	alive := anyAlive()
	if len(alive) == 0 {
		return
	}
	// Give SIGTERM a short grace period before sending SIGINT.
	for range 5 {
		select {
		case <-ctx.Done():
			return
		case <-time.After(30 * time.Millisecond):
		}
		alive = anyAlive()
		if len(alive) == 0 {
			return
		}
	}
	for _, pgid := range alive {
		_ = syscall.Kill(-pgid, syscall.SIGINT)
	}
}

func processWhy() string      { return locales.ProcessWhyUnix() }
func forceProcessWhy() string { return locales.ProcessForceStopWhyUnix() }

// ProcessAlive reports whether a process with the given PID currently exists.
func ProcessAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}
