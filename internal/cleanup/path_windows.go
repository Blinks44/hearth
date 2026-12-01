package cleanup

import (
	"path/filepath"
	"strings"
)

func normalizeMatchPath(p string) string {
	return strings.ToLower(filepath.Clean(p))
}
