package ops

import (
	"context"
	"errors"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/locales"
)

// ProcessPlan returns the plan that stops the process listening at l. ok
// is false for a process Hearth does not stop: Hearth itself, another
// user's, or one of the system's own programs.
func ProcessPlan(l inventory.DatabaseListener, detect Detect) (p Plan, ok bool) {
	if !l.Own || l.Path == "" || SystemProgram(l.Path) {
		return Plan{}, false
	}
	pid, err := strconv.ParseUint(l.PID, 10, 32)
	if err != nil || pid <= 1 || pid == uint64(os.Getpid()) {
		return Plan{}, false
	}
	runnerPID, _ := validRunnerPID(l.RunnerPID, l.PID)
	name := l.Process
	p.Title = locales.ProcessStopTitle(name, l.Port)
	p.Steps = []Step{stopListener(l, runnerPID)}
	p.Why = processWhy()
	p.Changes = []string{locales.ProcessStopChange(l.Port)}
	if detect != nil {
		p.Verify = func(ctx context.Context) (string, error) {
			signalSurvivingRunnerGroups(ctx, l, runnerPID)
			// A process asked to quit may take a moment to.
			for range 10 {
				st, err := detect(ctx)
				if err != nil {
					return "", err
				}
				if st.Databases == nil || !slices.ContainsFunc(st.Databases.Listeners, func(o inventory.DatabaseListener) bool {
					return o.PID == l.PID && o.Port == l.Port
				}) {
					return locales.ProcessStopChange(l.Port), nil
				}
				select {
				case <-ctx.Done():
					return "", ctx.Err()
				case <-time.After(time.Second):
				}
			}
			return "", errors.New(locales.ProcessCheckBusy(name, l.Port))
		}
	}
	return p, true
}

// SystemProcessPlan returns the plan that stops a running process by PID.
// ok is false for processes Hearth does not stop: Hearth itself, PID 1,
// another user's process, an unknown binary, or one of the system's own programs.
func SystemProcessPlan(pid int, name, path string, own bool, isRunning func(context.Context) bool) (Plan, bool) {
	return pidProcessPlan(pid, name, path, own, false, isRunning)
}

// ForceStopProcessPlan returns the plan that force-terminates a hung process by PID
// (SIGKILL on Unix, taskkill /t /f on Windows), using the same safety checks as SystemProcessPlan.
func ForceStopProcessPlan(pid int, name, path string, own bool, isRunning func(context.Context) bool) (Plan, bool) {
	return pidProcessPlan(pid, name, path, own, true, isRunning)
}

func pidProcessPlan(pid int, name, path string, own, force bool, isRunning func(context.Context) bool) (p Plan, ok bool) {
	if !own || path == "" || SystemProgram(path) || pid <= 1 || pid == os.Getpid() {
		return Plan{}, false
	}
	pidStr := strconv.Itoa(pid)
	if name == "" {
		name = pidStr
	}
	if force {
		p.Title = locales.ProcessForceStopPidTitle(name, pidStr)
		p.Steps = []Step{forceStopProcess(pidStr)}
		p.Why = forceProcessWhy()
	} else {
		p.Title = locales.ProcessStopPidTitle(name, pidStr)
		p.Steps = []Step{stopProcess(pidStr)}
		p.Why = processWhy()
	}
	p.Changes = []string{locales.ProcessStopPidChange(name, pidStr)}
	if isRunning != nil {
		p.Verify = func(ctx context.Context) (string, error) {
			const (
				attempts = 50
				interval = 200 * time.Millisecond
			)
			for i := range attempts {
				if !isRunning(ctx) {
					return locales.ProcessStopPidChange(name, pidStr), nil
				}
				if i == attempts-1 {
					break
				}
				select {
				case <-ctx.Done():
					return "", ctx.Err()
				case <-time.After(interval):
				}
			}
			return "", errors.New(locales.ProcessStopPidStillRunning(name, pidStr))
		}
	}
	return p, true
}

// SystemProgram reports that path is a program of the system's own,
// which Hearth does not stop.
func SystemProgram(path string) bool {
	for _, dir := range systemDirs() {
		if len(path) > len(dir) && strings.EqualFold(path[:len(dir)], dir) {
			return true
		}
	}
	return false
}

func validRunnerPID(runnerPID, listenerPID string) (uint64, bool) {
	if runnerPID == "" || runnerPID == listenerPID {
		return 0, false
	}
	pid, err := strconv.ParseUint(runnerPID, 10, 32)
	if err != nil || pid <= 1 || pid == uint64(os.Getpid()) {
		return 0, false
	}
	return pid, true
}
