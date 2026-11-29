package sysenv

import (
	"os"
	"slices"
	"sync"

	"github.com/Blinks44/hearth/internal/inventory"
)

type startupFileStamp struct {
	path    string
	exists  bool
	size    int64
	modTime int64
}

type startupCacheEntry struct {
	key    string
	stamps []startupFileStamp
	result *inventory.ShellStartup
}

type startupCache struct {
	mu    sync.Mutex
	entry startupCacheEntry
}

var defaultStartupCache = &startupCache{}

func (c *startupCache) get(key string) *inventory.ShellStartup {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entry.result == nil || c.entry.key != key {
		return nil
	}
	for _, want := range c.entry.stamps {
		if statStartupFile(want.path) != want {
			return nil
		}
	}
	return cloneShellStartup(c.entry.result)
}

func (c *startupCache) set(key string, paths []string, result *inventory.ShellStartup) {
	if result == nil {
		return
	}
	seen := make(map[string]struct{}, len(paths))
	stamps := make([]startupFileStamp, 0, len(paths))
	for _, p := range paths {
		if p == "" {
			continue
		}
		if _, dup := seen[p]; dup {
			continue
		}
		seen[p] = struct{}{}
		stamps = append(stamps, statStartupFile(p))
	}
	c.mu.Lock()
	c.entry = startupCacheEntry{
		key:    key,
		stamps: stamps,
		result: cloneShellStartup(result),
	}
	c.mu.Unlock()
}

func (c *startupCache) reset() {
	c.mu.Lock()
	c.entry = startupCacheEntry{}
	c.mu.Unlock()
}

func statStartupFile(path string) startupFileStamp {
	info, err := os.Stat(path)
	if err != nil {
		return startupFileStamp{path: path}
	}
	return startupFileStamp{
		path:    path,
		exists:  true,
		size:    info.Size(),
		modTime: info.ModTime().UnixNano(),
	}
}

func cloneShellStartup(s *inventory.ShellStartup) *inventory.ShellStartup {
	if s == nil {
		return nil
	}
	cp := *s
	cp.Files = slices.Clone(s.Files)
	cp.Lines = slices.Clone(s.Lines)
	return &cp
}
