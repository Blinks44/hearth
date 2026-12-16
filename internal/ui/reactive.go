package ui

import (
	"time"

	"github.com/egoist/mygo/ui"
)

// Domain revision signals coordinate reactive updates from host_*.go,
// background workers, and state mutations on App without rebuilding the
// entire window tree. Views subscribe to only the domain(s) they render.
type appSignals struct {
	winCtx    *ui.Context
	general   *ui.Signal[uint64]
	snap      *ui.Signal[uint64]
	ops       *ui.Signal[uint64]
	docker    *ui.Signal[uint64]
	kube      *ui.Signal[uint64]
	db        *ui.Signal[uint64]
	api       *ui.Signal[uint64]
	forge     *ui.Signal[uint64]
	servers   *ui.Signal[uint64]
	ai        *ui.Signal[uint64]
	resources *ui.Signal[uint64]
	drawers   *ui.Signal[uint64]
	nav       *ui.Signal[uint64]
	tray      *ui.Signal[uint64]
	pkgIcons  *ui.Signal[uint64]
}

func newAppSignals() appSignals {
	return appSignals{
		general:   ui.NewSignal[uint64](0),
		snap:      ui.NewSignal[uint64](0),
		ops:       ui.NewSignal[uint64](0),
		docker:    ui.NewSignal[uint64](0),
		kube:      ui.NewSignal[uint64](0),
		db:        ui.NewSignal[uint64](0),
		api:       ui.NewSignal[uint64](0),
		forge:     ui.NewSignal[uint64](0),
		servers:   ui.NewSignal[uint64](0),
		ai:        ui.NewSignal[uint64](0),
		resources: ui.NewSignal[uint64](0),
		drawers:   ui.NewSignal[uint64](0),
		nav:       ui.NewSignal[uint64](0),
		tray:      ui.NewSignal[uint64](0),
		pkgIcons:  ui.NewSignal[uint64](0),
	}
}

func (a *App) ensureSignals() {
	if a.sig.general == nil {
		a.sig = newAppSignals()
	}
}

func bumpSignal(sig *ui.Signal[uint64]) {
	if sig != nil {
		sig.Update(func(v uint64) uint64 { return v + 1 })
	}
}

// Notify signals that general app state (settings, scanning, welcome, updates,
// cleanup, local domains, workspaces, scripts, ports, path/env) changed.
func (a *App) Notify() {
	a.ensureSignals()
	bumpSignal(a.sig.general)
	bumpSignal(a.sig.tray)
}

// NotifyScan signals that inventory Snapshot, projects, versions, or packages changed.
func (a *App) NotifyScan() {
	a.ensureSignals()
	bumpSignal(a.sig.snap)
	bumpSignal(a.sig.general)
	bumpSignal(a.sig.tray)
}

// NotifyOps signals that operations, plans, history, or MCP banners changed.
func (a *App) NotifyOps() {
	a.ensureSignals()
	bumpSignal(a.sig.ops)
	bumpSignal(a.sig.tray)
}

// NotifyDocker signals that Docker state changed.
func (a *App) NotifyDocker() {
	a.ensureSignals()
	bumpSignal(a.sig.docker)
	bumpSignal(a.sig.tray)
}

// NotifyKube signals that Kubernetes state changed.
func (a *App) NotifyKube() {
	a.ensureSignals()
	bumpSignal(a.sig.kube)
	bumpSignal(a.sig.tray)
}

// NotifyDB signals that Database client state changed.
func (a *App) NotifyDB() {
	a.ensureSignals()
	bumpSignal(a.sig.db)
}

// NotifyAPI signals that API client or live HTTP inspector state changed.
func (a *App) NotifyAPI() {
	a.ensureSignals()
	bumpSignal(a.sig.api)
}

// NotifyForge signals that GitHub & GitLab hub state changed.
func (a *App) NotifyForge() {
	a.ensureSignals()
	bumpSignal(a.sig.forge)
}

// NotifyServers signals that remote SSH server catalog, live view, or tunnels changed.
func (a *App) NotifyServers() {
	a.ensureSignals()
	bumpSignal(a.sig.servers)
	bumpSignal(a.sig.tray)
}

// NotifyAI signals that AI agents, skills, instructions, MCP, quotas, or usage changed.
func (a *App) NotifyAI() {
	a.ensureSignals()
	bumpSignal(a.sig.ai)
	bumpSignal(a.sig.tray)
}

// NotifyResources signals that live system resource metrics changed.
func (a *App) NotifyResources() {
	a.ensureSignals()
	bumpSignal(a.sig.resources)
	bumpSignal(a.sig.tray)
}

// NotifyDrawers signals that bottom terminal or log drawer state changed.
func (a *App) NotifyDrawers() {
	a.ensureSignals()
	bumpSignal(a.sig.drawers)
}

// NotifyNav signals that navigation, search palette, or sidebar state changed.
func (a *App) NotifyNav() {
	a.ensureSignals()
	bumpSignal(a.sig.nav)
}

// NotifyTray signals that tray-only state changed.
func (a *App) NotifyTray() {
	a.ensureSignals()
	bumpSignal(a.sig.tray)
}

// NotifyPkgIcons signals that asynchronous native package icons arrived without
// invalidating the inventory snapshot or rebuilding the package table.
func (a *App) NotifyPkgIcons() {
	a.ensureSignals()
	bumpSignal(a.sig.pkgIcons)
}

// NotifyAll wakes every domain signal (used for broad changes such as locale or
// test fixture updates).
func (a *App) NotifyAll() {
	a.ensureSignals()
	bumpSignal(a.sig.general)
	bumpSignal(a.sig.snap)
	bumpSignal(a.sig.ops)
	bumpSignal(a.sig.docker)
	bumpSignal(a.sig.kube)
	bumpSignal(a.sig.db)
	bumpSignal(a.sig.api)
	bumpSignal(a.sig.forge)
	bumpSignal(a.sig.servers)
	bumpSignal(a.sig.ai)
	bumpSignal(a.sig.resources)
	bumpSignal(a.sig.drawers)
	bumpSignal(a.sig.nav)
	bumpSignal(a.sig.tray)
	bumpSignal(a.sig.pkgIcons)
}

// readDomain subscribes the current reactive scope to one or more domain signals.
func (a *App) readGeneral() uint64   { a.ensureSignals(); return a.sig.general.Get() }
func (a *App) readSnap() uint64      { a.ensureSignals(); return a.sig.snap.Get() }
func (a *App) readOps() uint64       { a.ensureSignals(); return a.sig.ops.Get() }
func (a *App) readDocker() uint64    { a.ensureSignals(); return a.sig.docker.Get() }
func (a *App) readKube() uint64      { a.ensureSignals(); return a.sig.kube.Get() }
func (a *App) readDB() uint64        { a.ensureSignals(); return a.sig.db.Get() }
func (a *App) readAPI() uint64       { a.ensureSignals(); return a.sig.api.Get() }
func (a *App) readForge() uint64     { a.ensureSignals(); return a.sig.forge.Get() }
func (a *App) readServers() uint64   { a.ensureSignals(); return a.sig.servers.Get() }
func (a *App) readAI() uint64        { a.ensureSignals(); return a.sig.ai.Get() }
func (a *App) readResources() uint64 { a.ensureSignals(); return a.sig.resources.Get() }
func (a *App) readDrawers() uint64   { a.ensureSignals(); return a.sig.drawers.Get() }
func (a *App) readNav() uint64       { a.ensureSignals(); return a.sig.nav.Get() }
func (a *App) readTray() uint64      { a.ensureSignals(); return a.sig.tray.Get() }
func (a *App) readPkgIcons() uint64  { a.ensureSignals(); return a.sig.pkgIcons.Get() }

// WatchHints subscribes the current Effect to the reactive signals that affect
// background poller hints (route, pause flags, visibility, popover state).
func (a *App) WatchHints() {
	a.ensureSignals()
	a.sig.nav.Get()
	a.sig.general.Get()
	a.sig.resources.Get()
	a.sig.ai.Get()
	a.sig.docker.Get()
	a.sig.kube.Get()
	a.sig.servers.Get()
	a.router.Path()
}

var lastWinCtx *ui.Context

// windowNow returns the most recently mounted window's clock (respecting
// ui.Tester's virtual clock) without requiring ui.Current() on the stack.
func windowNow() time.Time {
	if lastWinCtx != nil {
		return lastWinCtx.Now()
	}
	return time.Now()
}

// windowSize returns the most recently mounted window's reactive size reader
// without requiring ui.Current() on the stack.
func windowSize() ui.Size {
	if lastWinCtx != nil {
		return lastWinCtx.Size().Get()
	}
	return ui.Size{Width: 1280, Height: 820}
}

// windowSizePeek returns the current window size without subscribing to resize
// notifications. Use for one-shot initial sizing (for example, dialog width).
func windowSizePeek() ui.Size {
	if lastWinCtx != nil {
		return lastWinCtx.Size().Peek()
	}
	return ui.Size{Width: 1280, Height: 820}
}

// now returns the window's clock (which respects ui.Tester's virtual clock)
// without requiring ui.Current() on the call stack, making it safe inside
// reactive memos flushed from external host/test callbacks.
func (a *App) now() time.Time {
	if a.sig.winCtx != nil {
		return a.sig.winCtx.Now()
	}
	return windowNow()
}

// initSig ensures *dst is initialized with initVal and returns it.
func initSig[T comparable](dst **ui.Signal[T], initVal T) *ui.Signal[T] {
	if *dst == nil {
		*dst = ui.NewSignal(initVal)
	}
	return *dst
}

// boundSignal creates a two-way *ui.Signal[T] backed by a domain-tracked
// getter (which must read at least one signal, such as a.readGeneral()) and
// a setter invoked only when the signal changes away from read().
// It never triggers write on initial mount and never loops.
func boundSignal[T comparable](read func() T, write func(T)) *ui.Signal[T] {
	sig := ui.NewSignal(ui.Untrack(read))
	ui.Watch(read, func(v, _ T) {
		if sig.Peek() != v {
			sig.Set(v)
		}
	})
	if write != nil {
		ui.Watch(sig.Get, func(v, _ T) {
			if ui.Untrack(read) != v {
				write(v)
			}
		})
	}
	return sig
}
