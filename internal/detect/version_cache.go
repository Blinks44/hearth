package detect

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/sysenv"
)

type versionCacheEntry struct {
	size    int64
	modNano int64
	out     string
}

var versionCache = struct {
	mu      sync.RWMutex
	entries map[string]versionCacheEntry
}{
	entries: map[string]versionCacheEntry{},
}

// isDynamicWrapperPath reports paths whose reported --version depends on
// runtime config or environment rather than the binary bytes alone.
func isDynamicWrapperPath(p string) bool {
	lower := strings.ToLower(filepath.ToSlash(p))
	return strings.Contains(lower, "/shims/") ||
		strings.Contains(lower, "/volta/") ||
		strings.Contains(lower, "/corepack/") ||
		strings.Contains(lower, "/fnm_multishells/")
}

// cachedCommandStdout runs [binPath, args...] and caches successful stdout for
// real OS executions keyed by (realPath, args, file size, mtime).
// Fake runners in tests bypass the cache completely.
func cachedCommandStdout(ctx context.Context, r run.Runner, env sysenv.Env, binPath, realPath string, args []string, timeout time.Duration, cacheable bool) (string, bool) {
	return cachedCommandStdoutWith(ctx, r, env, binPath, realPath, args, timeout, cacheable && run.IsExec(r))
}

func cachedCommandStdoutWith(ctx context.Context, r run.Runner, env sysenv.Env, binPath, realPath string, args []string, timeout time.Duration, useCache bool) (string, bool) {
	var (
		cacheKey string
		statSize int64
		statMod  int64
		canCache bool
	)
	if useCache {
		rp := realPath
		if rp == "" {
			if resolved, err := sysenv.RealPath(binPath); err == nil {
				rp = resolved
			} else {
				rp = binPath
			}
		}
		if rp != "" && !isDynamicWrapperPath(rp) && !isDynamicWrapperPath(binPath) {
			if info, err := os.Stat(rp); err == nil && !info.IsDir() {
				cacheKey = rp + "\x00" + strings.Join(args, "\x00")
				statSize = info.Size()
				statMod = info.ModTime().UnixNano()
				canCache = true

				versionCache.mu.RLock()
				entry, ok := versionCache.entries[cacheKey]
				versionCache.mu.RUnlock()
				if ok && entry.size == statSize && entry.modNano == statMod {
					return entry.out, true
				}
			}
		}
	}

	res, err := r.Run(ctx, run.Cmd{
		Args:    append([]string{binPath}, args...),
		Env:     env,
		Timeout: timeout,
	})
	if err != nil || res.ExitCode != 0 {
		return "", false
	}
	out := string(res.Stdout)
	if canCache {
		versionCache.mu.Lock()
		versionCache.entries[cacheKey] = versionCacheEntry{
			size:    statSize,
			modNano: statMod,
			out:     out,
		}
		versionCache.mu.Unlock()
	}
	return out, true
}
