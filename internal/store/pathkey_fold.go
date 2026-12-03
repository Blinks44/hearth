//go:build darwin || windows

package store

import "strings"

func normalizePathKey(p string) string {
	return strings.ToLower(p)
}
