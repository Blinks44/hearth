//go:build windows

package main

import "os"

func envExecSignals() []os.Signal {
	return []os.Signal{os.Interrupt}
}

func envKeysCaseInsensitive() bool { return true }
