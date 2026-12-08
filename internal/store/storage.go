package store

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// StorageUsage holds disk usage sizes (in bytes) of Hearth's local folders.
type StorageUsage struct {
	CacheBytes   int64
	LogsBytes    int64
	BackupsBytes int64
	DataBytes    int64
}

// TotalBytes returns the sum of cache, logs, and backup sizes shown in Settings.
func (s StorageUsage) TotalBytes() int64 {
	return s.CacheBytes + s.LogsBytes + s.BackupsBytes
}

// DirSize sums the regular file sizes under root, stopping early if ctx is canceled.
func DirSize(ctx context.Context, root string) int64 {
	if root == "" {
		return 0
	}
	info, err := os.Stat(root)
	if err != nil {
		return 0
	}
	if !info.IsDir() {
		return info.Size()
	}
	var total int64
	_ = filepath.WalkDir(root, func(_ string, d fs.DirEntry, err error) error {
		if ctx != nil && ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil || d == nil || d.IsDir() {
			return nil
		}
		fi, err := d.Info()
		if err == nil && fi.Mode().IsRegular() {
			total += fi.Size()
		}
		return nil
	})
	return total
}

// CanonicalProjectPath cleans p and resolves symlinks when the folder exists
// so equivalent spellings of the same project folder match reliably.
func CanonicalProjectPath(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	cleaned := filepath.Clean(p)
	if resolved, err := filepath.EvalSymlinks(cleaned); err == nil && resolved != "" {
		return filepath.Clean(resolved)
	}
	return cleaned
}

// ProjectPathKey returns a platform-appropriate comparison key for a project path.
func ProjectPathKey(p string) string {
	return normalizePathKey(CanonicalProjectPath(p))
}

// PathKey returns a platform-appropriate comparison key without hitting the filesystem.
// Safe to call from UI render loops where symlink resolution I/O must be avoided.
func PathKey(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	return normalizePathKey(filepath.Clean(p))
}

// DeduplicateProjects merges duplicate and symlink-equivalent project entries,
// preserving order and keeping any Kubernetes link attached to a duplicate entry.
func DeduplicateProjects(list []Project) ([]Project, int) {
	if len(list) == 0 {
		return nil, 0
	}
	out := make([]Project, 0, len(list))
	indexByKey := make(map[string]int, len(list))
	removed := 0
	for _, p := range list {
		trimmed := strings.TrimSpace(p.Path)
		if trimmed == "" {
			removed++
			continue
		}
		canon := CanonicalProjectPath(trimmed)
		key := normalizePathKey(canon)
		if idx, exists := indexByKey[key]; exists {
			if out[idx].Kube == nil && p.Kube != nil {
				out[idx].Kube = p.Kube
			}
			removed++
			continue
		}
		indexByKey[key] = len(out)
		p.Path = canon
		out = append(out, p)
	}
	return out, removed
}
