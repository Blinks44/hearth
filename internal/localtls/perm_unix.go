//go:build !windows

package localtls

import "os"

func chmodFile(f *os.File, mode os.FileMode) error {
	return f.Chmod(mode)
}

func chmodPath(path string, mode os.FileMode) error {
	return os.Chmod(path, mode)
}
