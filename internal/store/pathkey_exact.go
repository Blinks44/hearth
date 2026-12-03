//go:build !darwin && !windows

package store

func normalizePathKey(p string) string {
	return p
}
