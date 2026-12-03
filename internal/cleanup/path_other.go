//go:build !windows

package cleanup

import "path/filepath"

func normalizeMatchPath(p string) string {
	return filepath.Clean(p)
}
