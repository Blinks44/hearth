//go:build !windows

package main

import (
	"os"
	"syscall"
)

func envExecSignals() []os.Signal {
	return []os.Signal{os.Interrupt, syscall.SIGTERM}
}

func envKeysCaseInsensitive() bool { return false }
