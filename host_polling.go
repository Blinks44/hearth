package main

import (
	"context"
	"fmt"
	"log"
	"maps"
	"math"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"

	"github.com/Blinks44/hearth/internal/aiquota"
	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/sysmon"
	hearthui "github.com/Blinks44/hearth/internal/ui"
	"github.com/Blinks44/hearth/locales"
)

func signalWake(ch chan struct{}) {
	if ch == nil {
		return
	}
	select {
	case ch <- struct{}{}:
	default:
	}
}

func (h *appHost) wakePollers() {
	signalWake(h.liveWake)
	signalWake(h.quotaWake)
	signalWake(h.resourcesWake)
}

func stopTimer(t **time.Timer) {
	if *t == nil {
		return
	}
	if !(*t).Stop() {
		select {
		case <-(*t).C:
		default:
		}
	}
	*t = nil
}

func resetTimer(t **time.Timer, d time.Duration) <-chan time.Time {
	if *t == nil {
		*t = time.NewTimer(d)
	} else {
		if !(*t).Stop() {
			select {
			case <-(*t).C:
			default:
			}
		}
		(*t).Reset(d)
	}
	return (*t).C
}

// syncUIHints mirrors lightweight UI route/state flags into atomics so
// background pollers sleep cleanly without waking the main thread when the
// window is hidden or on a page that does not need live polling.
func (h *appHost) syncUIHints() {
	a := h.app
	needsLive := a.NeedsLivePoll()
	liveChanged := h.needsLivePoll.Swap(needsLive) != needsLive

	viewRes := a.ViewingResources()
	viewOv := a.ViewingOverview()
	resPaused := a.ResourcesPaused
	trayResHidden := a.IsTraySectionHidden("resources")
	resChanged := h.viewingResources.Swap(viewRes) != viewRes ||
		h.viewingOverview.Swap(viewOv) != viewOv ||
		h.resourcesPaused.Swap(resPaused) != resPaused ||
		h.trayResourcesHidden.Swap(trayResHidden) != trayResHidden

	viewQuotas := a.ViewingQuotas()
	notifyLow := a.QuotaNotifyLow
	quotaChanged := h.viewingQuotas.Swap(viewQuotas) != viewQuotas ||
		h.quotaNotifyLow.Swap(notifyLow) != notifyLow

	h.hasResources.Store(a.Resources != nil)

	if liveChanged {
		signalWake(h.liveWake)
	}
	if resChanged {
		signalWake(h.resourcesWake)
	}
	if quotaChanged {
		signalWake(h.quotaWake)
	}
}

func (h *appHost) wirePolling() {
	h.startLivePoller()
	h.startQuotaPoller()
	h.startResourcesPoller()
	h.applyGlobalShortcut(h.app.GlobalShortcut)
	h.syncAutoScan(h.app.AutoScanMinutes)
}

// startLivePoller runs lightweight 3s polling only while the Tray Popover is
// open or the main window is visible on Ports, Agents, or a project's Services
// tab. While inactive, no timer runs (zero background wakeups).
func (h *appHost) startLivePoller() {
	go func() {
		const liveInterval = 3 * time.Second
		var timer *time.Timer
		var tickCh <-chan time.Time
		defer stopTimer(&timer)

		isActive := func() bool {
			return h.popoverOpen.Load() || (h.winVisible.Load() && h.needsLivePoll.Load())
		}
		if isActive() {
			tickCh = resetTimer(&timer, liveInterval)
		}
		for {
			select {
			case <-h.livePollCtx.Done():
				return
			case <-h.liveWake:
				if isActive() {
					if timer == nil {
						tickCh = resetTimer(&timer, liveInterval)
					}
				} else {
					stopTimer(&timer)
					tickCh = nil
				}
			case <-tickCh:
				tickCh = nil
				if !isActive() {
					stopTimer(&timer)
					continue
				}
				tickCh = resetTimer(&timer, liveInterval)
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
						h.app.PollActiveServerNow()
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
		h.updatePolling(func() {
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
		h.updatePolling(func() {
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
	// - While /ai/quotas or the tray popover is open, check every 30s (poll every 2 minutes).
	// - In the background, sleep with no timer when QuotaNotifyLow is off; when on,
	//   check every 2m and let Monitor enforce its per-provider schedule (5m..30m).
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

		const (
			quotaActiveCheck = 30 * time.Second
			quotaBgCheck     = 2 * time.Minute
		)
		var timer *time.Timer
		var tickCh <-chan time.Time
		var curInterval time.Duration
		defer stopTimer(&timer)

		desiredInterval := func() time.Duration {
			if (h.winVisible.Load() && h.viewingQuotas.Load()) || h.popoverOpen.Load() {
				return quotaActiveCheck
			}
			if h.quotaNotifyLow.Load() {
				return quotaBgCheck
			}
			return 0
		}
		syncTimer := func() {
			want := desiredInterval()
			if want == 0 {
				stopTimer(&timer)
				tickCh = nil
				curInterval = 0
				return
			}
			if timer == nil || want < curInterval {
				tickCh = resetTimer(&timer, want)
				curInterval = want
			}
		}
		syncTimer()

		for {
			select {
			case <-h.quotaCtx.Done():
				return
			case <-h.quotaWake:
				syncTimer()
			case <-tickCh:
				tickCh = nil
				curInterval = 0
				want := desiredInterval()
				if want == 0 {
					stopTimer(&timer)
					continue
				}
				tickCh = resetTimer(&timer, want)
				curInterval = want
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
	h.resourcesSampler = resourcesSampler
	var resourcesPendingProcs bool
	var lastOverviewSig atomic.Value // string

	publishOverviewSig := func(snap *sysmon.Snapshot) {
		lastOverviewSig.Store(hearthui.OverviewResourcesSignature(snap))
	}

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
			h.updatePolling(func() {
				if h.resourcesCtx.Err() != nil {
					return
				}
				a.ResourcesRefreshing = false
				s := snap
				if !includeProcesses && a.ViewingResources() && a.Resources != nil && len(a.Resources.Processes) > 0 {
					s.Processes = a.Resources.Processes
					s.DevStack = a.Resources.DevStack
				}
				a.Resources = &s
				h.hasResources.Store(true)
				publishOverviewSig(&s)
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
			h.updatePolling(func() { done(detail) })
		})
	}

	// Adaptive System Resources polling:
	// - Resources page (visible, focused & unpaused) or open tray popover: 2s charts,
	//   with full process list refreshed every 4s on the Resources page.
	// - Resources page visible while window is unfocused: 5s interval so mygo can
	//   enter its 2s idle window and release transient frame/text buffers.
	// - Overview page while window is focused: 15s background sample that only
	//   wakes the UI thread if the displayed CPU/RAM/Disk summary actually changed.
	// - Hidden, unfocused, or on other pages: 10s CPU-counter-only sample with
	//   zero main-thread wakeups so 1h/12h charts stay continuous.
	h.resourcesWG.Go(func() {
		const (
			activeInterval          = 2 * time.Second
			unfocusedActiveInterval = 5 * time.Second
			overviewInterval        = 15 * time.Second
			bgCPUInterval           = 10 * time.Second
		)
		type pollMode int
		const (
			modeIdle pollMode = iota
			modeOverview
			modeActiveUnfocused
			modeActive
		)

		currentMode := func() pollMode {
			winVis := h.winVisible.Load()
			if h.popoverOpen.Load() && !h.trayResourcesHidden.Load() {
				return modeActive
			}
			if winVis && h.viewingResources.Load() && !h.resourcesPaused.Load() {
				if h.winFocused.Load() {
					return modeActive
				}
				return modeActiveUnfocused
			}
			if winVis && h.winFocused.Load() && h.viewingOverview.Load() {
				return modeOverview
			}
			return modeIdle
		}
		intervalFor := func(m pollMode) time.Duration {
			switch m {
			case modeActive:
				return activeInterval
			case modeActiveUnfocused:
				return unfocusedActiveInterval
			case modeOverview:
				return overviewInterval
			default:
				return bgCPUInterval
			}
		}

		resourcesSampler.SampleBackgroundCPU()
		var timer *time.Timer
		defer stopTimer(&timer)

		mode := currentMode()
		tickCh := resetTimer(&timer, intervalFor(mode))
		var (
			procTick     int
			lastOverview time.Time
		)

		for {
			select {
			case <-h.resourcesCtx.Done():
				return
			case <-h.resourcesWake:
				next := currentMode()
				if next == mode {
					continue
				}
				prev := mode
				mode = next
				if mode != modeActive && mode != modeActiveUnfocused {
					procTick = 0
				}
				// Switching from idle/overview to active or refocusing Overview
				// after a quiet period refreshes promptly; otherwise switch cleanly.
				delay := intervalFor(mode)
				if mode == modeOverview && prev == modeIdle && !lastOverview.IsZero() && time.Since(lastOverview) >= overviewInterval {
					delay = 200 * time.Millisecond
				}
				tickCh = resetTimer(&timer, delay)
			case <-tickCh:
				mode = currentMode()
				tickCh = resetTimer(&timer, intervalFor(mode))

				switch mode {
				case modeIdle:
					procTick = 0
					if h.resourcesCtx.Err() == nil {
						resourcesSampler.SampleBackgroundCPU()
					}
				case modeOverview:
					procTick = 0
					if !h.hasResources.Load() {
						mygo.RunOnMain(func() {
							if h.resourcesCtx.Err() != nil {
								return
							}
							if h.win.IsVisible() && a.ViewingOverview() {
								a.RefreshResources(false)
							}
						})
						continue
					}
					ctx, cancel := context.WithTimeout(h.resourcesCtx, 5*time.Second)
					snap := resourcesSampler.Sample(ctx, nil, nil, sysmon.SampleOptions{IncludeProcesses: false})
					cancel()
					if h.resourcesCtx.Err() != nil {
						return
					}
					lastOverview = time.Now()
					sig := hearthui.OverviewResourcesSignature(&snap)
					prevSig, _ := lastOverviewSig.Load().(string)
					if sig == prevSig {
						continue
					}
					lastOverviewSig.Store(sig)
					h.updatePolling(func() {
						if h.resourcesCtx.Err() != nil {
							return
						}
						if !h.win.IsVisible() || !a.ViewingOverview() {
							return
						}
						s := snap
						a.Resources = &s
						h.hasResources.Store(true)
					})
				case modeActive, modeActiveUnfocused:
					wantProcs := procTick%2 == 0
					procTick++
					mygo.RunOnMain(func() {
						if h.resourcesCtx.Err() != nil {
							return
						}
						mainPageActive := h.win.IsVisible() && a.ViewingResources() && !a.ResourcesPaused
						mainTrayActive := h.tray != nil && h.tray.isPopoverOpen() && !a.IsTraySectionHidden("resources")
						if mainPageActive {
							needProcs := wantProcs || a.Resources == nil || len(a.Resources.Processes) == 0
							a.RefreshResources(needProcs)
							return
						}
						if mainTrayActive {
							a.RefreshResources(false)
						}
					})
				}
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
		h.updatePolling(func() {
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
				h.updatePolling(func() {
					if !h.app.Scanning {
						h.app.Scan()
					}
				})
			}
		}
	})
}
