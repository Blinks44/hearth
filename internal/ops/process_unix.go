//go:build unix

package ops

import (
	"errors"
	"syscall"
	"time"

	"github.com/Blinks44/hearth/locales"
)

// stopProcess asks the process to quit with SIGTERM, which a server
// takes as Ctrl+C: it closes what it has open first.
func stopProcess(pid string) Step {
	return Step{Argv: []string{"kill", "-TERM", pid}, Timeout: 30 * time.Second}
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
