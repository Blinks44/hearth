// Package mcpserver exposes a read-only projection of Hearth through MCP.
package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/Blinks44/hearth/internal/aiquota"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/projects"
	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/scan"
	"github.com/Blinks44/hearth/internal/store"
	"github.com/Blinks44/hearth/internal/sysenv"
)

// State is private to the server; only explicitly selected fields reach clients.
type State struct {
	Snapshot                    inventory.Snapshot
	Sizes                       *inventory.Sizes
	Projects                    []projects.Project
	Quotas                      *aiquota.Snapshot
	Cached, TerminalUnavailable bool
}

// Source provides one immutable snapshot per request. Refresh is always explicit.
type Source interface {
	Get(context.Context, bool) (State, error)
}

type fileStamp struct {
	modTime int64
	size    int64
	exists  bool
}

type readerStamp struct {
	snapshot fileStamp
	sizes    fileStamp
	settings fileStamp
	quotas   fileStamp
}

func statFile(path string) fileStamp {
	fi, err := os.Stat(path)
	if err != nil {
		return fileStamp{}
	}
	return fileStamp{modTime: fi.ModTime().UnixNano(), size: fi.Size(), exists: true}
}

func (r *Reader) diskStamp() readerStamp {
	return readerStamp{
		snapshot: statFile(filepath.Join(r.CacheDir, "snapshot.json")),
		sizes:    statFile(filepath.Join(r.CacheDir, "sizes.json")),
		settings: statFile(filepath.Join(r.SettingsDir, "settings.json")),
		quotas:   statFile(filepath.Join(r.SettingsDir, "ai-quotas.json")),
	}
}

// Reader serializes loads and scans, while allowing a waiting request to cancel.
// It never saves data or changes the user's settings.
type Reader struct {
	CacheDir, SettingsDir string
	Scan                  func(context.Context) (inventory.Snapshot, bool, error)
	once                  sync.Once
	gate                  chan struct{}
	state                 *State
	stamp                 readerStamp
}

func (r *Reader) Get(ctx context.Context, refresh bool) (State, error) {
	r.once.Do(func() { r.gate = make(chan struct{}, 1) })
	select {
	case r.gate <- struct{}{}:
		defer func() { <-r.gate }()
	case <-ctx.Done():
		return State{}, ctx.Err()
	}
	if err := ctx.Err(); err != nil {
		return State{}, err
	}
	stamp := r.diskStamp()
	if r.state != nil && !refresh && stamp == r.stamp {
		st := *r.state
		st.Cached = true
		return st, nil
	}
	var st State
	var err error
	if !refresh {
		st.Snapshot, err = store.LoadSnapshot(r.CacheDir)
	}
	if refresh || err != nil || st.Snapshot.Taken.IsZero() {
		scan := r.Scan
		if scan == nil {
			scan = scanSystem
		}
		st.Snapshot, st.TerminalUnavailable, err = scan(ctx)
		if err != nil {
			return State{}, fmt.Errorf("scan environment: %w", err)
		}
	} else {
		st.Cached = true
	}
	if err := ctx.Err(); err != nil {
		return State{}, err
	}
	if sz, szErr := store.LoadSizes(r.CacheDir); szErr == nil && !sz.Taken.IsZero() {
		st.Sizes = &sz
	}
	if !refresh {
		if q, qErr := aiquota.LoadCache(r.SettingsDir); qErr == nil && !q.CheckedAt.IsZero() {
			st.Quotas = &q
		}
	}
	if st.Quotas == nil && refresh {
		home, _ := os.UserHomeDir()
		installed := make(map[aiquota.ProviderID]bool, len(st.Snapshot.Agents))
		for _, ag := range st.Snapshot.Agents {
			if ag.Found() {
				installed[aiquota.ProviderID(ag.ID)] = true
			}
		}
		q := aiquota.FetchAll(ctx, aiquota.FetchEnv{
			Home:      home,
			Env:       sysenv.GUI(),
			Runner:    run.Exec{},
			Installed: installed,
		})
		st.Quotas = &q
	}
	st.Projects, err = readProjects(r.SettingsDir, sysenv.GUI())
	if err != nil {
		return State{}, err
	}
	r.state = &st
	r.stamp = r.diskStamp()
	return st, nil
}

// DefaultReader uses the same platform directories as the desktop app, without
// calling mygo.App.Path, which would create directories even in read-only mode.
func DefaultReader(appName string) (*Reader, error) {
	if appName == "" {
		appName = "Hearth"
	}
	config, err := os.UserConfigDir()
	if err != nil {
		return nil, fmt.Errorf("locate settings: %w", err)
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		return nil, fmt.Errorf("locate snapshot: %w", err)
	}
	return &Reader{CacheDir: filepath.Join(cache, appName), SettingsDir: filepath.Join(config, appName)}, nil
}

func readProjects(dir string, env sysenv.Env) ([]projects.Project, error) {
	data, err := os.ReadFile(filepath.Join(dir, "settings.json"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read project list: %w", err)
	}
	// Do not use LoadSettings: it renames invalid settings to a .bad copy.
	var cfg struct {
		Format   int             `json:"format"`
		Projects []store.Project `json:"projects"`
	}
	if err = json.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("read project list: %w", err)
	}
	if cfg.Format > 1 {
		return nil, errors.New("settings format is newer than this server")
	}
	var out []projects.Project
	for _, p := range cfg.Projects {
		if filepath.IsAbs(p.Path) {
			out = append(out, projects.ReadWithEnv(p.Path, env))
		}
	}
	return out, nil
}

func scanSystem(ctx context.Context) (inventory.Snapshot, bool, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	runner := run.Exec{}
	term, err := sysenv.Terminal(ctx, runner)
	unavailable := err != nil
	if unavailable {
		term = sysenv.GUI()
	}
	snap := scan.Run(ctx, runner, term, sysenv.GUI(), scan.Detectors)
	return snap, unavailable, ctx.Err()
}
