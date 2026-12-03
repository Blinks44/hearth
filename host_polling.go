package main

import (
	"context"
	"fmt"
	"log"
	"maps"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"

	"github.com/Blinks44/hearth/internal/aiquota"
	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/sysmon"
	hearthui "github.com/Blinks44/hearth/internal/ui"
	"github.com/Blinks44/hearth/locales"
)

// syncUIHints mirrors lightweight UI route/state flags into atomics so
// background pollers skip mygo.RunOnMain completely when the window is hidden
// or on a page that does not need live polling.
func (h *appHost) syncUIHints() {
	a := h.app
	h.needsLivePoll.Store(a.NeedsLivePoll())
	h.viewingResources.Store(a.ViewingResources())
	h.viewingOverview.Store(a.ViewingOverview())
	h.resourcesPaused.Store(a.ResourcesPaused)
	h.trayResourcesHidden.Store(a.IsTraySectionHidden("resources"))
	h.quotaNotifyLow.Store(a.QuotaNotifyLow)
	h.hasResources.Store(a.Resources != nil)
}

func (h *appHost) wirePolling() {
	h.startLivePoller()
	h.startQuotaPoller()
	h.startResourcesPoller()
	h.applyGlobalShortcut(h.app.GlobalShortcut)
	h.syncAutoScan(h.app.AutoScanMinutes)
}

// startLivePoller runs lightweight polling only while the Tray Popover is open
// or the main window is visible on Ports, Agents, or a project's Services tab.
func (h *appHost) startLivePoller() {
	go func() {
		ticker := time.NewTicker(3 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-h.livePollCtx.Done():
				return
			case <-ticker.C:
				if !h.popoverOpen.Load() && (!h.winVisible.Load() || !h.needsLivePoll.Load()) {
					continue
				}
				mygo.RunOnMain(func() {
					if h.livePollCtx.Err() != nil {
						return
					}
					if h.tray != nil && h.tray.isPopoverOpen() {
						h.tray.refreshAllLive(false)
						return
					}
					if h.win.IsVisible() && h.app.NeedsLivePoll() {
						h.app.RefreshPortsNow()
						h.app.RefreshRadarNow()
					}
				})
			}
		}
	}()
}

func (h *appHost) startQuotaPoller() {
	a := h.app
	quotaMonitor := aiquota.NewMonitor(h.list.dir, func() aiquota.FetchEnv {
		h.installedAgentsMu.RLock()
		inst := maps.Clone(h.installedAgents)
		h.installedAgentsMu.RUnlock()
		return aiquota.FetchEnv{
			Home:      a.Home,
			Env:       slices.Clone(h.scanner.Terminal()),
			Runner:    run.Exec{},
			Installed: inst,
		}
	}, func(snap aiquota.Snapshot, events []aiquota.AlertEvent) {
		if h.quotaCtx.Err() != nil {
			return
		}
		h.win.Update(func() {
			if h.quotaCtx.Err() != nil {
				return
			}
			s := snap
			a.Quotas = &s
			a.QuotasRefreshing = false
			if h.tray != nil {
				h.tray.refresh()
			}
			if a.QuotaNotifyLow && mygo.NotificationsSupported() && len(events) > 0 {
				now := time.Now()
				for _, ev := range events {
					if a.IsQuotaHidden(ev.Provider) {
						continue
					}
					winLabel := hearthui.QuotaWindowDisplayName(ev.Window)
					notifID := fmt.Sprintf("hearth-quota:%s:%s", ev.Provider, ev.Window.Key())
					var title, body string
					if ev.Reset {
						title = locales.QuotaNotifyResetTitle(ev.Name)
						body = locales.QuotaNotifyResetBody(winLabel)
					} else {
						left := int(math.Round(ev.Window.EffectiveLeft(now)))
						title = locales.QuotaNotifyLowTitle(ev.Name)
						body = locales.QuotaNotifyLowBody(winLabel, left)
					}
					go func(id, title, body string) {
						n := mygo.NewNotification(mygo.NotificationOptions{
							ID:    id,
							Title: title,
							Body:  body,
							Group: "hearth-quotas",
						})
						if err := n.Show(); err != nil {
							log.Printf("quota notification: %v", err)
						}
					}(notifID, title, body)
				}
			}
		})
	})

	quotaMonitor.OnProgress = func(snap aiquota.Snapshot) {
		if h.quotaCtx.Err() != nil {
			return
		}
		h.win.Update(func() {
			if h.quotaCtx.Err() != nil {
				return
			}
			s := snap
			a.Quotas = &s
			if h.tray != nil {
				h.tray.refresh()
			}
		})
	}
	if cachedQuotas := quotaMonitor.Snapshot(); !cachedQuotas.CheckedAt.IsZero() {
		a.Quotas = &cachedQuotas
	}

	runQuotaPoll := func(mode aiquota.PollMode) {
		if h.quotaCtx.Err() != nil || a.QuotasRefreshing {
			return
		}
		if mode == aiquota.PollActive {
			a.QuotasRefreshing = true
			if h.tray != nil {
				h.tray.invalidatePopover()
			}
		}
		h.quotasWG.Go(func() {
			ctx, cancel := context.WithTimeout(h.quotaCtx, 25*time.Second)
			defer cancel()
			quotaMonitor.RefreshMode(ctx, mode)
		})
	}
	a.RefreshQuotas = func(force bool) {
		_ = force
		runQuotaPoll(aiquota.PollActive)
	}

	// Adaptive AI quota polling:
	// - Skip startup network poll if persisted cache is fresher than 2 minutes.
	// - While /ai/quotas or the tray popover is open, poll every 2 minutes.
	// - In the background, make 0 network requests when QuotaNotifyLow is off;
	//   when on, run Monitor's per-provider adaptive schedule (5m active ->
	//   15m idle -> sleep until ResetsAt when exhausted -> 30m for missing).
	h.quotasWG.Go(func() {
		initial := time.NewTimer(2 * time.Second)
		defer initial.Stop()
		select {
		case <-h.quotaCtx.Done():
			return
		case <-initial.C:
			mygo.RunOnMain(func() {
				if h.quotaCtx.Err() != nil {
					return
				}
				if a.Quotas != nil && !a.Quotas.CheckedAt.IsZero() && time.Since(a.Quotas.CheckedAt) < aiquota.ActivePollInterval {
					return
				}
				runQuotaPoll(aiquota.PollActive)
			})
		}
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-h.quotaCtx.Done():
				return
			case <-ticker.C:
				if !h.winVisible.Load() && !h.popoverOpen.Load() && !h.quotaNotifyLow.Load() {
					continue
				}
				mygo.RunOnMain(func() {
					if h.quotaCtx.Err() != nil {
						return
					}
					active := (h.win.IsVisible() && a.ViewingQuotas()) || (h.tray != nil && h.tray.isPopoverOpen())
					if active {
						var lastChecked time.Time
						if a.Quotas != nil {
							lastChecked = a.Quotas.CheckedAt
						}
						if lastChecked.IsZero() || time.Since(lastChecked) >= aiquota.ActivePollInterval {
							runQuotaPoll(aiquota.PollActive)
						}
						return
					}
					if !a.QuotaNotifyLow {
						return
					}
					runQuotaPoll(aiquota.PollBackground)
				})
			}
		}
	})
}

func (h *appHost) startResourcesPoller() {
	a := h.app
	resourcesSampler := sysmon.NewSampler(run.Exec{})
	var resourcesPendingProcs bool

	a.RefreshResources = func(includeProcesses bool) {
		if h.resourcesCtx.Err() != nil {
			return
		}
		if a.ResourcesRefreshing {
			if includeProcesses {
				resourcesPendingProcs = true
			}
			return
		}
		a.ResourcesRefreshing = true
		inv := a.Snapshot
		projs := slices.Clone(a.Projects)
		h.resourcesWG.Go(func() {
			ctx, cancel := context.WithTimeout(h.resourcesCtx, 5*time.Second)
			defer cancel()
			snap := resourcesSampler.Sample(ctx, inv, projs, sysmon.SampleOptions{
				IncludeProcesses: includeProcesses,
			})
			if h.resourcesCtx.Err() != nil {
				return
			}
			h.win.Update(func() {
				if h.resourcesCtx.Err() != nil {
					return
				}
				a.ResourcesRefreshing = false
				s := snap
				if !includeProcesses && a.Resources != nil && len(a.Resources.Processes) > 0 {
					s.Processes = a.Resources.Processes
					s.DevStack = a.Resources.DevStack
				}
				a.Resources = &s
				h.hasResources.Store(true)
				if h.tray != nil {
					h.tray.invalidatePopover()
				}
				if resourcesPendingProcs && !includeProcesses {
					resourcesPendingProcs = false
					a.RefreshResources(true)
				}
			})
		})
	}

	a.ReadProcessDetail = func(pid int, done func(sysmon.ProcessDetail)) {
		if pid <= 0 {
			return
		}
		h.resourcesWG.Go(func() {
			ctx, cancel := context.WithTimeout(h.resourcesCtx, 3*time.Second)
			defer cancel()
			detail := sysmon.ReadProcessDetail(ctx, run.Exec{}, pid)
			if h.resourcesCtx.Err() != nil {
				return
			}
			h.win.Update(func() { done(detail) })
		})
	}

	// System Resources 2-second full polling runs while the Resources page is
	// visible and unpaused, or while the tray popover is open with Resources
	// enabled. When hidden or idle on another page, a lightweight CPU-counter-only
	// sample runs every 10s directly on this background goroutine with zero
	// main-thread wakeups so 1h/12h history charts stay continuous at ~0% overhead.
	h.resourcesWG.Go(func() {
		resourcesSampler.SampleBackgroundCPU()
		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()
		var idleTicks int
		for {
			select {
			case <-h.resourcesCtx.Done():
				return
			case <-ticker.C:
				winVis := h.winVisible.Load()
				pageActive := winVis && h.viewingResources.Load() && !h.resourcesPaused.Load()
				overviewActive := winVis && h.viewingOverview.Load()
				trayActive := h.popoverOpen.Load() && !h.trayResourcesHidden.Load()
				if !pageActive && !overviewActive && !trayActive {
					idleTicks++
					if idleTicks >= 5 {
						idleTicks = 0
						if h.resourcesCtx.Err() == nil {
							resourcesSampler.SampleBackgroundCPU()
						}
					}
					continue
				}
				if pageActive || trayActive {
					idleTicks = 0
				} else if overviewActive {
					idleTicks++
					if idleTicks < 3 && h.hasResources.Load() {
						continue
					}
					idleTicks = 0
				}
				mygo.RunOnMain(func() {
					if h.resourcesCtx.Err() != nil {
						return
					}
					mainPageActive := h.win.IsVisible() && a.ViewingResources() && !a.ResourcesPaused
					mainOverviewActive := h.win.IsVisible() && a.ViewingOverview()
					mainTrayActive := h.tray != nil && h.tray.isPopoverOpen() && !a.IsTraySectionHidden("resources")
					if mainPageActive || mainTrayActive {
						a.RefreshResources(mainPageActive)
						return
					}
					if mainOverviewActive {
						a.RefreshResources(false)
					}
				})
			}
		}
	})
}

func (h *appHost) applyGlobalShortcut(acc string) {
	if h.registeredShortcut != "" {
		mygo.GlobalShortcut.Unregister(h.registeredShortcut)
		h.registeredShortcut = ""
	}
	h.app.GlobalShortcutError = ""
	acc = strings.TrimSpace(acc)
	if acc == "" {
		return
	}
	err := mygo.GlobalShortcut.RegisterWith(acc, mygo.GlobalShortcutOptions{Description: "Toggle Hearth"}, func() {
		h.win.Update(func() {
			if h.win.IsVisible() && !h.win.IsMinimized() {
				h.hideMainWindow()
			} else {
				h.showMainWindow()
			}
		})
	})
	if err != nil {
		h.app.GlobalShortcutError = err.Error()
		log.Printf("global shortcut %q: %v", acc, err)
		return
	}
	h.registeredShortcut = acc
}

func (h *appHost) syncAutoScan(mins int) {
	if h.cancelAutoScan != nil {
		h.cancelAutoScan()
		h.cancelAutoScan = nil
	}
	if mins <= 0 {
		return
	}
	ctx, cancel := context.WithCancel(h.resourcesCtx)
	h.cancelAutoScan = cancel
	interval := time.Duration(mins) * time.Minute
	h.resourcesWG.Go(func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				h.win.Update(func() {
					if !h.app.Scanning {
						h.app.Scan()
					}
				})
			}
		}
	})
}
