package ops

import (
	"context"
	"path/filepath"
	"strconv"
	"time"

	"golang.org/x/sys/windows"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/locales"
)

// stopProcess ends the process: taskkill without /f only asks windows to
// close, and a console program such as node has none.
func stopProcess(pid string) Step {
	return Step{Argv: []string{"taskkill.exe", "/pid", pid, "/f"}, Timeout: 30 * time.Second}
}

func forceStopProcess(pid string) Step {
	return Step{Argv: []string{"taskkill.exe", "/pid", pid, "/t", "/f"}, Timeout: 30 * time.Second}
}

// stopListener terminates the listener's owning dev-runner tree with /t when
// known, otherwise stops the listener process directly.
func stopListener(l inventory.DatabaseListener, runnerPID uint64) Step {
	if runnerPID != 0 {
		return Step{Argv: []string{"taskkill.exe", "/pid", strconv.FormatUint(runnerPID, 10), "/t", "/f"}, Timeout: 30 * time.Second}
	}
	return stopProcess(l.PID)
}

func signalSurvivingRunnerGroups(context.Context, inventory.DatabaseListener, uint64) {}

func processWhy() string      { return locales.ProcessWhyWindows() }
func forceProcessWhy() string { return locales.ProcessForceStopWhyWindows() }

func systemDirs() []string {
	root, err := windows.GetSystemWindowsDirectory()
	if err != nil {
		root = `C:\Windows`
	}
	return []string{filepath.Clean(root) + `\`}
}

// ProcessAlive reports whether a process with the given PID currently exists.
func ProcessAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return false
	}
	defer func() { _ = windows.CloseHandle(h) }()
	const stillActive = 259
	var code uint32
	if err := windows.GetExitCodeProcess(h, &code); err != nil {
		return false
	}
	return code == stillActive
}
