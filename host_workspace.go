package main

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Blinks44/hearth/internal/docker"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/projects"
	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/store"
	"github.com/Blinks44/hearth/locales"
)

func (h *appHost) wireWorkspaces() {
	a := h.app

	a.StartWorkspace = func(dir string) {
		h.runWorkspaceStart(dir)
	}

	a.StopWorkspace = func(dir string) {
		h.runWorkspaceStop(dir)
	}

	a.LoadWorktrees = func(dir string, enrich bool, done func([]projects.Worktree, error)) {
		if dir == "" || done == nil {
			return
		}
		env := slices.Clone(h.scanner.Terminal())
		h.workspaceWG.Go(func() {
			ctx, cancel := context.WithTimeout(h.workspaceCtx, 20*time.Second)
			defer cancel()
			wts, err := projects.ListWorktrees(ctx, run.Exec{}, env, dir)
			if err == nil && enrich && len(wts) > 0 {
				wts = projects.EnrichWorktrees(ctx, run.Exec{}, env, wts)
			}
			if errors.Is(ctx.Err(), context.Canceled) || h.closing.Load() {
				return
			}
			h.win.Update(func() {
				done(wts, err)
			})
		})
	}

	a.ScanProjectForOnboarding = func(dir string, done func(projects.Project, ops.DependencyInstall, bool)) {
		if dir == "" || done == nil {
			return
		}
		env := slices.Clone(h.scanner.Terminal())
		h.workspaceWG.Go(func() {
			p := projects.ReadWithEnv(dir, env)
			dep, ok := ops.DetectDependencyInstall(dir, env)
			if h.closing.Load() {
				return
			}
			h.win.Update(func() {
				h.list.update(p)
				done(p, dep, ok)
			})
		})
	}
}

func (h *appHost) beginWorkspaceRun(key string) (context.Context, uint64) {
	h.workspaceMu.Lock()
	defer h.workspaceMu.Unlock()
	if h.workspaceCancels == nil {
		h.workspaceCancels = map[string]workspaceRunHandle{}
	}
	if prev, ok := h.workspaceCancels[key]; ok && prev.cancel != nil {
		prev.cancel()
	}
	h.workspaceSeq++
	seq := h.workspaceSeq
	ctx, cancel := context.WithCancel(h.workspaceCtx)
	h.workspaceCancels[key] = workspaceRunHandle{seq: seq, cancel: cancel}
	return ctx, seq
}

func (h *appHost) endWorkspaceRun(key string, seq uint64) {
	h.workspaceMu.Lock()
	defer h.workspaceMu.Unlock()
	if cur, ok := h.workspaceCancels[key]; ok && cur.seq == seq {
		if cur.cancel != nil {
			cur.cancel()
		}
		delete(h.workspaceCancels, key)
	}
}

func (h *appHost) findLocalDB(service, source string) *inventory.Database {
	a := h.app
	if strings.TrimSpace(service) == "" || a.Snapshot == nil {
		return nil
	}
	for _, db := range inventory.DatabaseServers(a.Snapshot) {
		if db.Source == "docker" || db.Service == "" {
			continue
		}
		if strings.EqualFold(db.Service, service) &&
			(source == "" || strings.EqualFold(db.Source, source)) {
			cp := db
			return &cp
		}
	}
	return nil
}

func (h *appHost) callOnUI(ctx context.Context, fn func() error) error {
	if h.closing.Load() || ctx.Err() != nil {
		return context.Canceled
	}
	done := make(chan error, 1)
	h.win.Update(func() {
		if h.closing.Load() || ctx.Err() != nil {
			done <- context.Canceled
			return
		}
		done <- fn()
	})
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (h *appHost) runWorkspaceStart(dir string) {
	a := h.app
	ws, ok := a.ProjectWorkspace(dir)
	if !ok || ws.Empty() {
		return
	}
	key := store.ProjectPathKey(dir)
	if cur := a.WorkspaceStates[key]; cur.Phase == ops.WorkspaceStarting || cur.Phase == ops.WorkspaceStopping {
		return
	}

	var compose docker.ComposeProject
	for _, p := range a.Projects {
		if store.ProjectPathKey(p.Dir) == key {
			compose, _ = a.ProjectCompose(p)
			break
		}
	}
	dbServer := h.findLocalDB(ws.DBService, ws.DBSource)
	dockerTarget := a.WorkspaceDockerTarget()
	env := slices.Clone(h.scanner.Terminal())
	name := filepath.Base(dir)

	if a.WorkspaceStates == nil {
		a.WorkspaceStates = map[string]ops.WorkspaceRunState{}
	}
	a.WorkspaceStates[key] = ops.WorkspaceRunState{
		ProjectPath: dir,
		Phase:       ops.WorkspaceStarting,
	}
	if h.tray != nil {
		h.tray.invalidatePopover()
	}

	ctx, seq := h.beginWorkspaceRun(key)
	h.workspaceWG.Go(func() {
		defer h.endWorkspaceRun(key, seq)
		req := ops.WorkspaceStartRequest{
			Workspace:    ws.Clone(),
			DBServer:     dbServer,
			DockerTarget: dockerTarget,
			Compose:      compose,
			StartScripts: func(names []string) error {
				return h.callOnUI(ctx, func() error {
					return a.StartProjectScripts(dir, names)
				})
			},
			EnableDomain: func() error {
				return h.callOnUI(ctx, func() error {
					return a.EnableProjectLocalDomain(dir)
				})
			},
		}
		err := ops.StartWorkspace(ctx, run.Exec{}, env, req, func(st ops.WorkspaceRunState) {
			if h.closing.Load() {
				return
			}
			h.win.Update(func() {
				if a.WorkspaceStates == nil {
					a.WorkspaceStates = map[string]ops.WorkspaceRunState{}
				}
				a.WorkspaceStates[key] = st
				if h.tray != nil {
					h.tray.invalidatePopover()
				}
			})
		})
		if h.closing.Load() || errors.Is(err, context.Canceled) {
			return
		}
		h.win.Update(func() {
			if err != nil {
				a.SetPlanError(err.Error())
			} else {
				a.SetNotice(locales.WorkspaceStartedToast(name))
			}
			if h.tray != nil {
				h.tray.invalidatePopover()
			}
		})
		if ws.ComposeEnabled || ws.DBService != "" {
			h.refreshDocker()
		}
	})
}

func (h *appHost) runWorkspaceStop(dir string) {
	a := h.app
	ws, ok := a.ProjectWorkspace(dir)
	if !ok || ws.Empty() {
		return
	}
	key := store.ProjectPathKey(dir)
	cur := a.WorkspaceStates[key]
	if cur.Phase == ops.WorkspaceStarting || cur.Phase == ops.WorkspaceStopping {
		return
	}
	prevStartedDB := cur.StartedDB

	var compose docker.ComposeProject
	for _, p := range a.Projects {
		if store.ProjectPathKey(p.Dir) == key {
			compose, _ = a.ProjectCompose(p)
			break
		}
	}
	dbServer := h.findLocalDB(ws.DBService, ws.DBSource)
	dockerTarget := a.WorkspaceDockerTarget()
	runningProjects := a.RunningProjectsList(dir)
	activeWorkspaces := a.ActiveWorkspacesList(dir)
	env := slices.Clone(h.scanner.Terminal())
	name := filepath.Base(dir)

	if a.WorkspaceStates == nil {
		a.WorkspaceStates = map[string]ops.WorkspaceRunState{}
	}
	a.WorkspaceStates[key] = ops.WorkspaceRunState{
		ProjectPath: dir,
		Phase:       ops.WorkspaceStopping,
	}
	if h.tray != nil {
		h.tray.invalidatePopover()
	}

	ctx, seq := h.beginWorkspaceRun(key)
	h.workspaceWG.Go(func() {
		defer h.endWorkspaceRun(key, seq)
		var lastState ops.WorkspaceRunState
		req := ops.WorkspaceStopRequest{
			Workspace:        ws.Clone(),
			DBServer:         dbServer,
			DBRunningHint:    prevStartedDB,
			DockerTarget:     dockerTarget,
			Compose:          compose,
			RunningProjects:  runningProjects,
			ActiveWorkspaces: activeWorkspaces,
			StopScripts: func(names []string) error {
				return h.callOnUI(ctx, func() error {
					return a.StopProjectScripts(dir, names)
				})
			},
		}
		err := ops.StopWorkspace(ctx, run.Exec{}, env, req, func(st ops.WorkspaceRunState) {
			lastState = st
			if h.closing.Load() {
				return
			}
			h.win.Update(func() {
				if a.WorkspaceStates == nil {
					a.WorkspaceStates = map[string]ops.WorkspaceRunState{}
				}
				a.WorkspaceStates[key] = st
				if h.tray != nil {
					h.tray.invalidatePopover()
				}
			})
		})
		if h.closing.Load() || errors.Is(err, context.Canceled) {
			return
		}
		h.win.Update(func() {
			switch {
			case err != nil:
				a.SetPlanError(err.Error())
			case lastState.SkippedSharedDB:
				a.SetNotice(locales.WorkspaceStoppedSharedDBToast(name))
			default:
				a.SetNotice(locales.WorkspaceStoppedToast(name))
			}
			if h.tray != nil {
				h.tray.invalidatePopover()
			}
		})
		if ws.ComposeEnabled || ws.DBService != "" {
			h.refreshDocker()
		}
	})
}

type workspaceRunHandle struct {
	seq    uint64
	cancel context.CancelFunc
}
