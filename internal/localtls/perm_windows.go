//go:build windows

package localtls

import "os"

func chmodFile(_ *os.File, _ os.FileMode) error { return nil }

func chmodPath(_ string, _ os.FileMode) error { return nil }
