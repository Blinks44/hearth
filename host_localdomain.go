package main

import (
	"context"
	"log"
	"slices"
	"time"

	"github.com/Blinks44/hearth/internal/localproxy"
	"github.com/Blinks44/hearth/internal/localtls"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/tunnel"
)

func (h *appHost) wireLocalDomains() {
	a := h.app
	a.CertsDir = h.certsDir

	h.tunnels = tunnel.NewManager(func() {
		if h.closing.Load() || h.win == nil {
			return
		}
		snap := h.tunnels.Snapshot()
		h.win.Update(func() {
			a.ActiveTunnels = snap
			if h.tray != nil {
				h.tray.invalidatePopover()
			}
		})
	})

	a.RefreshLocalDomainStatus = h.refreshLocalDomainStatus
	a.ReconcileLocalProxy = h.reconcileLocalProxy
	a.StartTunnel = func(req tunnel.StartRequest) error {
		req.Env = slices.Clone(h.scanner.Terminal())
		return h.tunnels.Start(req)
	}
	a.StopTunnel = func(id string) {
		if h.tunnels != nil {
			h.tunnels.Stop(id)
		}
	}
	a.StopTunnelsForProject = func(projectPath string) {
		if h.tunnels != nil {
			h.tunnels.StopForProject(projectPath)
		}
	}
	a.StopTunnelsForPort = func(port int) {
		if h.tunnels != nil {
			h.tunnels.StopForPort(port)
		}
	}
}

// refreshLocalDomainStatus checks CA trust, OS standard-port/.test setup, and
// installed tunnel CLIs in the background without touching disk or mutating OS state.
func (h *appHost) refreshLocalDomainStatus() {
	if h.closing.Load() || h.win == nil {
		return
	}
	a := h.app
	seq := h.localStatusSeq.Add(1)
	certsDir := h.certsDir
	exePath := a.HearthExecutable
	testHosts := a.EnabledTestHosts()
	env := slices.Clone(h.scanner.Terminal())

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		trust := localtls.CheckTrust(ctx, run.Exec{}, certsDir)
		sys := ops.CheckLocalDomainSystem(ctx, run.Exec{}, exePath, testHosts)
		providers := tunnel.DetectProviders(env)

		if h.closing.Load() || seq != h.localStatusSeq.Load() {
			return
		}
		h.win.Update(func() {
			if h.closing.Load() || seq != h.localStatusSeq.Load() {
				return
			}
			prevSys := a.LocalDomainSystem
			a.LocalCATrust = trust
			a.LocalDomainSystem = sys
			a.TunnelProviders = providers
			if prevSys != sys {
				h.reconcileLocalProxy()
			}
		})
	}()
}

// reconcileLocalProxy snapshots the current enabled routes and settings on the UI
// thread and reconciles the embedded loopback proxy on a serialized background worker.
func (h *appHost) reconcileLocalProxy() {
	if h.closing.Load() || h.win == nil || h.localProxy == nil {
		return
	}
	a := h.app
	routes := a.ResolvedLocalProxyRoutes()
	zone := localproxy.NormalizeZone(a.LocalDomainZone)
	standard := a.LocalProxyStandard
	sys := a.LocalDomainSystem
	certsDir := h.certsDir
	seq := h.localProxySeq.Add(1)

	httpPort, httpsPort, displayStandard, enableDNS := localDomainProxyPorts(
		standard,
		sys.StandardPortsReady && !sys.StandardPortsNeedRestart,
		zone == localproxy.ZoneTest,
		sys.TestZoneReady,
	)

	go func() {
		h.localDomainMu.Lock()
		defer h.localDomainMu.Unlock()

		if h.closing.Load() || seq != h.localProxySeq.Load() {
			return
		}

		cfg := localproxy.Config{
			HTTPPort:        httpPort,
			HTTPSPort:       httpsPort,
			DisplayStandard: displayStandard,
			EnableDNS:       enableDNS,
			DNSPort:         localproxy.DefaultDNSPort,
		}

		if len(routes) > 0 && certsDir != "" {
			// Lazy-load or create the local CA only once the user enables at least one route.
			if h.localCA == nil {
				ca, err := localtls.LoadOrCreate(certsDir)
				if err != nil {
					log.Printf("localtls load/create: %v", err)
					st := localproxy.Status{
						HTTPPort:        httpPort,
						HTTPSPort:       httpsPort,
						DisplayStandard: displayStandard,
						RouteCount:      len(routes),
						Error:           err.Error(),
					}
					h.publishLocalProxyStatus(seq, st)
					return
				}
				h.localCA = ca
			}
			cfg.TLSConfig = h.localCA.TLSConfig()
		}

		st := h.localProxy.Reconcile(cfg, routes)
		h.publishLocalProxyStatus(seq, st)
	}()
}

func (h *appHost) publishLocalProxyStatus(seq int64, st localproxy.Status) {
	if h.closing.Load() || seq != h.localProxySeq.Load() {
		return
	}
	h.win.Update(func() {
		if h.quitting || seq != h.localProxySeq.Load() {
			return
		}
		h.app.LocalProxyStatus = st
		if h.tray != nil {
			h.tray.invalidatePopover()
		}
	})
}

// closeLocalDomains shuts down all active tunnels and embedded proxy listeners
// so no child processes or loopback sockets survive Hearth exit.
func (h *appHost) closeLocalDomains() {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if h.tunnels != nil {
		h.tunnels.StopAll(ctx)
	}
	if h.localProxy != nil {
		if err := h.localProxy.Close(ctx); err != nil {
			log.Printf("localproxy close: %v", err)
		}
	}
}
