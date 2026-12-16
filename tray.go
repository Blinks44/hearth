package main

import (
	"context"
	"log"
	"math"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/aiquota"
	"github.com/Blinks44/hearth/internal/detect"
	"github.com/Blinks44/hearth/internal/docker"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/projects"
	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/sysenv"
	hearthui "github.com/Blinks44/hearth/internal/ui"
	"github.com/Blinks44/hearth/locales"
)

const trayMaxContainers = 8

var (
	trayRunningDotOnce sync.Once
	trayRunningDotIcon *mygo.MenuIcon
)

func trayRunningIcon() *mygo.MenuIcon {
	trayRunningDotOnce.Do(func() {
		svg := ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 16 16"><circle cx="8" cy="8" r="4" fill="#2E9A5C"/></svg>`))
		icon, err := mygo.NewMenuIconSVG(svg, false)
		if err != nil {
			log.Printf("tray running icon: %v", err)
			return
		}
		trayRunningDotIcon = icon
	})
	return trayRunningDotIcon
}

type trayActions struct {
	openPopover     func()
	openHearth      func()
	openContainers  func()
	openDocker      func()
	startColima     func()
	stopColima      func()
	switchDockerCtx func(name string)
	switchKubeCtx   func(name string)
	checkAppUpdate  func()
	openSettings    func()
	quit            func()
}

type trayController struct {
	win              *mygo.Window
	app              *hearthui.App
	env              func() sysenv.Env
	onQuit           func()
	tray             *mygo.Tray
	enabled          bool
	popover          *mygo.Window
	popoverOpen      bool
	contextPicker    *mygo.Window
	contextPickerKey string
	manualRefresh    bool
	containers       []docker.Container
	readContainers   func(context.Context, sysenv.Env, docker.Target) ([]docker.Container, error)
	postUpdate       func(func())
	readSeq          uint64
	reading          bool
	cancelRead       context.CancelFunc
	switching        bool
	onShowWindow     func()
	onPopoverChange  func(bool)
}

func newTrayController(win *mygo.Window, a *hearthui.App, env func() sysenv.Env, onQuit func()) *trayController {
	return &trayController{
		win:    win,
		app:    a,
		env:    env,
		onQuit: onQuit,
	}
}

// syncDockIcon applies the macOS activation policy for Hearth's Dock icon.
// It is a no-op on Windows and Linux. When ShowInDock is off and the menu bar
// icon is enabled, the Dock icon stays visible while the window is open (so
// Cmd+Tab works) and hides once the window is closed to the menu bar.
func syncDockIcon(trayEnabled, showInDock, windowVisible bool) {
	if trayEnabled && !showInDock && !windowVisible {
		mygo.App.SetActivationPolicy(mygo.ActivationPolicyAccessory)
		return
	}
	mygo.App.SetActivationPolicy(mygo.ActivationPolicyRegular)
}

func (t *trayController) sync(enabled bool) {
	if !enabled {
		t.destroy()
		return
	}
	if t.tray == nil {
		icon, template := trayIcon()
		tr, err := mygo.NewTray(mygo.TrayOptions{
			ID:             "hearth-tray",
			Icon:           icon,
			IconIsTemplate: template,
			ToolTip:        "Hearth",
			Menu:           t.initialTrayMenu(),
		})
		if err != nil {
			log.Printf("create tray: %v", err)
			return
		}
		t.tray = tr
		t.enabled = true
		t.bindTrayClicks()
	}
	t.refresh()
	t.refreshContainers()
}

func (t *trayController) destroy() {
	t.enabled = false
	t.readSeq++
	t.reading = false
	if t.cancelRead != nil {
		t.cancelRead()
		t.cancelRead = nil
	}
	t.hidePopover()
	if t.tray != nil {
		t.tray.Destroy()
		t.tray = nil
	}
}

func (t *trayController) refresh() {
	if !t.app.PortsRefreshing() && !t.app.QuotasRefreshing {
		t.manualRefresh = false
	}
	if t.tray == nil {
		return
	}
	t.syncTrayMenu()
	t.invalidatePopover()
}

func (t *trayController) isPopoverOpen() bool {
	return t.popover != nil && t.popoverOpen
}

func (t *trayController) setPopoverOpen(open bool) {
	t.popoverOpen = open
	if t.onPopoverChange != nil {
		t.onPopoverChange(open)
	}
}

func (t *trayController) invalidatePopover() {
	if t.app != nil {
		t.app.NotifyTray()
	}
}

func (t *trayController) popoverBgColor() string {
	switch t.app.ThemeMode {
	case "light":
		return "#F7F5F1"
	case "dark":
		return "#1A1816"
	default:
		return "light-dark(#F7F5F1, #1A1816)"
	}
}

func (t *trayController) showPopover() {
	if t.tray == nil || t.popover != nil {
		return
	}
	pop := mygo.NewFlyout(mygo.FlyoutOptions{
		Tray:            t.tray,
		Placement:       mygo.PlacementBottom,
		Gap:             6,
		Popover:         true,
		BackgroundColor: t.popoverBgColor(),
		FitContent:      true,
		Focusable:       true,
		Hidden:          true,
		Shadow:          true,
		CornerRadius:    14,
		Width:           444,
		Height:          520,
		MinWidth:        444,
		MaxWidth:        444,
		MaxHeight:       680,
		Content: ui.View(func() {
			t.app.TrayPopoverView(t.popoverActions)
		}),
	})
	t.popover = pop
	pop.OnReadyToShow(func() {
		if t.popover == pop {
			pop.Show()
		}
	})
	pop.OnClosed(func() {
		t.closeContextPicker()
		if t.popover == pop {
			t.popover = nil
		}
		t.manualRefresh = false
		t.setPopoverOpen(false)
	})
	t.setPopoverOpen(true)
	t.refreshAllLive(false)
}

func (t *trayController) hidePopover() {
	t.closeContextPicker()
	if t.popover != nil {
		pop := t.popover
		t.popover = nil
		pop.Close()
	}
	t.manualRefresh = false
	t.setPopoverOpen(false)
}

func (t *trayController) closeContextPicker() {
	t.contextPickerKey = ""
	if t.contextPicker != nil {
		p := t.contextPicker
		t.contextPicker = nil
		p.Close()
	}
	t.invalidatePopover()
}

func (t *trayController) openContextPicker(key string, anchor ui.Rect, current string, items []string, onSelect func(string)) {
	if t.popover == nil || len(items) == 0 {
		return
	}
	wasSame := t.contextPicker != nil && t.contextPickerKey == key
	t.closeContextPicker()
	if wasSame {
		return
	}
	w := int(math.Round(float64(anchor.W)))
	if w < 160 {
		w = 200
	}
	h := int(math.Round(float64(anchor.H)))
	if h <= 0 {
		h = 34
	}
	const shadowPad = 10
	picker := mygo.NewFlyout(mygo.FlyoutOptions{
		Parent: t.popover,
		Anchor: mygo.Rectangle{
			X:      int(math.Round(float64(anchor.X))) - shadowPad,
			Y:      int(math.Round(float64(anchor.Y))),
			Width:  w + shadowPad*2,
			Height: h,
		},
		Placement:  mygo.PlacementBottomStart,
		Gap:        0,
		FitContent: true,
		Focusable:  true,
		Hidden:     true,
		Shadow:     false,
		Width:      w + shadowPad*2,
		MinWidth:   w + shadowPad*2,
		MaxWidth:   w + shadowPad*2,
		MaxHeight:  278,
		Content: ui.View(func() {
			hearthui.TrayContextPickerView(current, items, func(choice string) {
				if t.popover != nil {
					t.popover.Focus()
				}
				t.closeContextPicker()
				if choice != current && onSelect != nil {
					onSelect(choice)
				}
			})
		}),
	})
	t.contextPicker = picker
	picker.OnReadyToShow(func() {
		if t.contextPicker == picker {
			picker.Show()
		}
	})
	t.contextPickerKey = key
	picker.OnClosed(func() {
		if t.contextPicker == picker {
			t.contextPicker = nil
			t.contextPickerKey = ""
			t.invalidatePopover()
		}
	})
	t.invalidatePopover()
}

func (t *trayController) togglePopover() {
	if t.popover != nil {
		t.hidePopover()
		return
	}
	t.showPopover()
}

func (t *trayController) refreshAllLive(manual bool) {
	if manual {
		t.manualRefresh = true
		t.refreshContainers()
	} else {
		t.pollContainers()
	}
	t.app.RefreshPortsNow()
	t.app.RefreshRadarNow()
	if !t.app.IsTraySectionHidden("resources") && t.app.RefreshResources != nil {
		t.app.RefreshResources(false)
	}
	if t.app.RefreshQuotas != nil {
		if manual {
			t.app.RefreshQuotas(true)
		} else if t.app.Quotas == nil || time.Since(t.app.Quotas.CheckedAt) >= aiquota.ActivePollInterval {
			t.app.RefreshQuotas(false)
		}
	}
	if manual && !t.app.PortsRefreshing() && !t.app.QuotasRefreshing && !t.app.ResourcesRefreshing {
		t.manualRefresh = false
	}
	t.invalidatePopover()
}

func (t *trayController) popoverActions() hearthui.TrayPopoverActions {
	var hasColima, colimaRunning bool
	var dockerCtx, dockerOverride, kubeCtx string
	var dockerContexts, kubeContexts []string
	if snap := t.app.Snapshot; snap != nil {
		if st, ok := snap.Tool("docker"); ok && st.Docker != nil {
			dockerHasCLI := inventory.TerminalCopy(st.Installations) >= 0
			dockerCtx = st.Docker.Selected
			dockerOverride = st.Docker.Override
			if dockerHasCLI {
				for _, k := range st.Docker.Contexts {
					if k.Name != "" {
						dockerContexts = append(dockerContexts, k.Name)
					}
				}
			}
			if p, ok := trayColimaProfile(st.Docker); ok {
				hasColima = true
				colimaRunning = p.Status == "running"
			}
		}
		if st, ok := snap.Tool("cli"); ok && st.Cli != nil {
			kubeCtx = trayKubeCurrent(*st.Cli)
			if trayKubectlPath(*st.Cli) != "" {
				kubeContexts = trayKubeContexts(*st.Cli)
			}
		}
	}
	return hearthui.TrayPopoverActions{
		Containers:         t.containers,
		Quotas:             t.app.Quotas,
		Resources:          t.app.Resources,
		HasColima:          hasColima,
		ColimaRunning:      colimaRunning,
		DockerContext:      dockerCtx,
		DockerContexts:     dockerContexts,
		DockerOverride:     dockerOverride,
		KubeContext:        kubeCtx,
		KubeContexts:       kubeContexts,
		Switching:          t.switching || t.app.OperationRunning(),
		AppUpdateAvailable: t.app.AppUpdateAvailable,
		Refreshing:         t.manualRefresh && (t.app.PortsRefreshing() || t.app.QuotasRefreshing || t.app.ResourcesRefreshing),
		OnRefresh: func() {
			t.refreshAllLive(true)
		},
		OnOpenHearth: func() {
			t.hidePopover()
			t.showWindow()
		},
		OnOpenSettings: func() {
			t.hidePopover()
			t.app.OpenSettings()
			t.showWindow()
		},
		OnOpenResources: func() {
			t.hidePopover()
			t.app.OpenResources()
			t.showWindow()
		},
		OnCheckAppUpdate: func() {
			t.hidePopover()
			if t.app.CheckAppUpdate != nil {
				t.app.CheckAppUpdate()
			}
		},
		OnOpenPorts: func() {
			t.hidePopover()
			t.app.OpenPorts()
			t.showWindow()
		},
		OnOpenQuotas: func() {
			t.hidePopover()
			t.app.OpenQuotas()
			t.showWindow()
		},
		OnOpenDocker: func() {
			t.hidePopover()
			t.app.OpenDocker()
			t.showWindow()
		},
		OnOpenContainer: func(id, name string) {
			t.hidePopover()
			t.app.OpenDockerContainerLogs(id, name)
			t.showWindow()
		},
		OnOpenContainers: func() {
			t.hidePopover()
			t.app.OpenDockerContainers()
			t.showWindow()
		},
		OnOpenKube: func() {
			t.hidePopover()
			t.app.OpenKube()
			t.showWindow()
		},
		OnOpenLogs: func(dir, source, name string) {
			t.hidePopover()
			t.app.OpenProjectScriptLogs(dir, source, name)
			t.showWindow()
		},
		OnStopContainer: func(ct docker.Container) {
			t.app.ControlDockerContainerFromTray(ct, ops.DockerStop, func() {
				t.refreshContainers()
				t.app.RefreshPortsNow()
				t.invalidatePopover()
			}, func() {
				t.hidePopover()
				t.showWindow()
			})
			t.invalidatePopover()
		},
		OnRestartContainer: func(ct docker.Container) {
			t.app.ControlDockerContainerFromTray(ct, ops.DockerRestart, func() {
				t.refreshContainers()
				t.app.RefreshPortsNow()
				t.invalidatePopover()
			}, func() {
				t.hidePopover()
				t.showWindow()
			})
			t.invalidatePopover()
		},
		OnStopContainers: func(cts []docker.Container) {
			t.app.ControlDockerContainersFromTray(cts, ops.DockerStop, func() {
				t.refreshContainers()
				t.app.RefreshPortsNow()
				t.invalidatePopover()
			}, func() {
				t.hidePopover()
				t.showWindow()
			})
			t.invalidatePopover()
		},
		OnRestartContainers: func(cts []docker.Container) {
			t.app.ControlDockerContainersFromTray(cts, ops.DockerRestart, func() {
				t.refreshContainers()
				t.app.RefreshPortsNow()
				t.invalidatePopover()
			}, func() {
				t.hidePopover()
				t.showWindow()
			})
			t.invalidatePopover()
		},
		OnStopDatabase: func(db inventory.Database) {
			if t.app.StopDatabaseFromTray(db, func() {
				t.app.RefreshPortsNow()
				t.invalidatePopover()
			}) {
				t.hidePopover()
				t.showWindow()
				return
			}
			t.invalidatePopover()
		},
		OnStopProcess: func(l inventory.DatabaseListener) {
			if t.app.StopProcessFromTray(l, func() {
				t.app.RefreshPortsNow()
				t.invalidatePopover()
			}) {
				t.hidePopover()
				t.showWindow()
				return
			}
			t.invalidatePopover()
		},
		OnRestartProcess: func(l inventory.DatabaseListener, dir string, sc projects.Script) {
			if t.app.RestartProcessFromTray(l, dir, sc, func() {
				t.app.RefreshPortsNow()
				t.invalidatePopover()
			}) {
				t.hidePopover()
				t.showWindow()
				return
			}
			t.invalidatePopover()
		},
		OnToggleColima: func(start bool) {
			t.app.TriggerColimaFromTray(start, func() {
				t.refreshContainers()
				t.invalidatePopover()
			}, func() {
				t.hidePopover()
				t.showWindow()
			})
			t.invalidatePopover()
		},
		OnSwitchDockerContext: t.switchDockerContext,
		OnSwitchKubeContext:   t.switchKubeContext,
		OnStartWorkspace: func(dir string) {
			if t.app.StartWorkspace != nil {
				t.app.StartWorkspace(dir)
			}
			t.invalidatePopover()
		},
		OnStopWorkspace: func(dir string) {
			if t.app.StopWorkspace != nil {
				t.app.StopWorkspace(dir)
			}
			t.invalidatePopover()
		},
		MCPProfiles:      t.app.MCPProfiles,
		ActiveMCPProfile: t.app.ActiveMCPProfile,
		OnSwitchMCPProfile: func(id string) {
			t.hidePopover()
			t.app.SwitchMCPProfile(id)
			t.showWindow()
		},
		OnOpenMCP: func() {
			t.hidePopover()
			t.app.OpenMCP()
			t.showWindow()
		},
		OnOpenMCPProposal: func() {
			t.hidePopover()
			t.showWindow()
		},
		OnOpenAgents: func() {
			t.hidePopover()
			t.app.OpenAgents()
			t.showWindow()
		},
		OnOpenAgentTerminal: func(dir string) {
			t.hidePopover()
			if t.app.OpenTerminalInDir != nil {
				t.app.OpenTerminalInDir(dir, nil)
			}
		},
		OpenContextPickerKey: t.contextPickerKey,
		OnOpenContextPicker:  t.openContextPicker,
	}
}

func (t *trayController) showWindow() {
	if t.onShowWindow != nil {
		t.onShowWindow()
		return
	}
	syncDockIcon(t.app.TrayEnabled, t.app.ShowInDock, true)
	t.app.NotifyAll()
	t.win.Show()
	t.win.Focus()
}

func (t *trayController) refreshContainers() {
	t.startContainerRefresh(true)
}

func (t *trayController) pollContainers() {
	t.startContainerRefresh(false)
}

func (t *trayController) startContainerRefresh(force bool) {
	if !t.enabled || t.app == nil || t.app.Snapshot == nil {
		return
	}
	target, ok := trayDockerTarget(t.app.Snapshot)
	if !ok {
		t.readSeq++
		t.reading = false
		if t.cancelRead != nil {
			t.cancelRead()
			t.cancelRead = nil
		}
		if len(t.containers) > 0 {
			t.containers = nil
			t.refresh()
		}
		return
	}
	if !force && t.reading {
		return
	}
	if t.cancelRead != nil {
		t.cancelRead()
	}
	t.readSeq++
	seq := t.readSeq
	t.reading = true
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.cancelRead = cancel
	var env sysenv.Env
	if t.env != nil {
		env = slices.Clone(t.env())
	}
	readFn := t.readContainers
	if readFn == nil {
		readFn = func(ctx context.Context, env sysenv.Env, target docker.Target) ([]docker.Container, error) {
			return docker.ReadContainers(ctx, run.Exec{}, env, target)
		}
	}
	post := t.postUpdate
	if post == nil {
		post = t.win.Update
	}
	go func() {
		defer cancel()
		items, err := readFn(ctx, env, target)
		if ctx.Err() != nil {
			post(func() {
				if seq == t.readSeq {
					t.reading = false
				}
			})
			return
		}
		var active []docker.Container
		if err == nil {
			for _, c := range items {
				if c.Active() {
					active = append(active, c)
				}
			}
		}
		// Never check ctx.Err() inside post: post is asynchronous and defer cancel()
		// usually cancels ctx before the main thread runs this callback. Guard with
		// readSeq instead so fresh results are applied and superseded reads are dropped.
		post(func() {
			if seq != t.readSeq {
				return
			}
			t.reading = false
			if !t.enabled {
				return
			}
			t.containers = active
			t.refresh()
		})
	}()
}

func (t *trayController) switchDockerContext(to string) {
	if t.switching || t.app.Snapshot == nil {
		return
	}
	st, ok := t.app.Snapshot.Tool("docker")
	if !ok || st.Docker == nil || st.Docker.Override != "" || st.Docker.Selected == to {
		return
	}
	active := inventory.TerminalCopy(st.Installations)
	if active < 0 {
		return
	}
	cli := st.Installations[active].Path
	plan, ok := ops.ContextPlan(cli, st.Docker.Selected, to, nil)
	if !ok || len(plan.Steps) == 0 {
		return
	}
	t.runQuickSwitch(plan.Steps[0].Argv, nil, func() {
		t.app.ApplyDockerSelected(to)
		t.refresh()
		t.refreshContainers()
		if t.app.RefreshDocker != nil {
			t.app.RefreshDocker()
		} else {
			t.app.RestartScan()
		}
	})
}

func (t *trayController) switchKubeContext(to string) {
	if t.switching || t.app.Snapshot == nil {
		return
	}
	st, ok := t.app.Snapshot.Tool("cli")
	if !ok || st.Cli == nil {
		return
	}
	from := trayKubeCurrent(*st.Cli)
	if from == to {
		return
	}
	cli := trayKubectlPath(*st.Cli)
	if cli == "" {
		return
	}
	env := slices.Clone(t.env())
	plan, err := ops.KubeContextPlan(cli, from, to, env, run.Exec{})
	if err != nil || len(plan.Steps) == 0 {
		return
	}
	var ks detect.KubeSnapshot
	t.runQuickSwitch(plan.Steps[0].Argv, func(cmdEnv sysenv.Env) {
		ks = detect.ReadKubeConfig(cmdEnv)
	}, func() {
		t.app.ApplyKubeConfig(ks)
		t.refresh()
	})
}

func (t *trayController) runQuickSwitch(argv []string, bgAfter func(sysenv.Env), uiAfter func()) {
	t.switching = true
	t.refresh()
	env := slices.Clone(t.env())
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		res, err := (run.Exec{}).Run(ctx, run.Cmd{Args: argv, Env: env, Timeout: 15 * time.Second})
		if err != nil || res.ExitCode != 0 {
			log.Printf("tray context switch %v failed: err=%v exit=%d stderr=%s", argv, err, res.ExitCode, strings.TrimSpace(string(res.Stderr)))
			t.win.Update(func() {
				t.switching = false
				t.refresh()
			})
			return
		}
		if bgAfter != nil {
			bgAfter(env)
		}
		t.win.Update(func() {
			t.switching = false
			if uiAfter != nil {
				uiAfter()
			} else {
				t.app.RestartScan()
				t.refresh()
			}
		})
	}()
}

func buildTrayMenuItems(snap *inventory.Snapshot, containers []docker.Container, switching bool, appUpdateAvailable string, act trayActions) []*mygo.MenuItem {
	var items []*mygo.MenuItem
	if act.openPopover != nil {
		items = append(items, &mygo.MenuItem{
			ID:    "control-center",
			Label: locales.TrayPopoverControlCenter(),
			Click: func(*mygo.MenuItem, *mygo.Window) {
				act.openPopover()
			},
		})
	}
	items = append(items, &mygo.MenuItem{
		ID:          "open",
		Label:       locales.TrayOpenHearth(),
		Accelerator: "CmdOrCtrl+O",
		Click: func(*mygo.MenuItem, *mygo.Window) {
			if act.openHearth != nil {
				act.openHearth()
			}
		},
	})

	// Containers section (when Docker CLI or contexts are present).
	var dockerState *inventory.DockerState
	var dockerHasCLI bool
	if snap != nil {
		if st, ok := snap.Tool("docker"); ok && st.Docker != nil {
			dockerState = st.Docker
			dockerHasCLI = inventory.TerminalCopy(st.Installations) >= 0
		}
	}
	if dockerState != nil && (dockerHasCLI || len(dockerState.Contexts) > 0) {
		items = append(items, mygo.Separator())
		header := &mygo.MenuItem{
			ID:       "containers-header",
			Label:    locales.TrayContainers(),
			Disabled: true,
		}
		if len(containers) > 0 {
			header.Badge = locales.TrayContainersRunning(strconv.Itoa(len(containers)))
		}
		items = append(items, header)
		if len(containers) == 0 {
			items = append(items, &mygo.MenuItem{
				ID:       "containers-none",
				Label:    locales.TrayContainersNone(),
				Disabled: true,
			})
		} else {
			dot := trayRunningIcon()
			limit := min(len(containers), trayMaxContainers)
			for i := range limit {
				c := containers[i]
				label := strings.TrimPrefix(c.Name, "/")
				if label == "" {
					label = c.ID
				}
				var portBadge string
				if p := docker.FirstPublishedPort(c.Ports); p != "" {
					portBadge = ":" + p
				}
				items = append(items, &mygo.MenuItem{
					ID:    "container-" + c.ID,
					Label: label,
					Icon:  dot,
					Badge: portBadge,
					Click: func(*mygo.MenuItem, *mygo.Window) {
						if act.openContainers != nil {
							act.openContainers()
						}
					},
				})
			}
		}
		items = append(items, &mygo.MenuItem{
			ID:    "containers-all",
			Label: locales.TrayAllContainers(),
			Click: func(*mygo.MenuItem, *mygo.Window) {
				if act.openContainers != nil {
					act.openContainers()
				}
			},
		})
	}

	// Colima control submenu when default Colima docker profile exists.
	if p, ok := trayColimaProfile(dockerState); ok {
		items = append(items, mygo.Separator())
		running := p.Status == "running"
		title := locales.TrayColimaStopped()
		actionLabel := locales.TrayColimaStart()
		actionFn := act.startColima
		if running {
			title = locales.TrayColimaRunning()
			actionLabel = locales.TrayColimaStop()
			actionFn = act.stopColima
		}
		items = append(items, &mygo.MenuItem{
			ID:    "colima",
			Label: title,
			Submenu: []*mygo.MenuItem{
				{
					ID:    "colima-toggle",
					Label: actionLabel,
					Click: func(*mygo.MenuItem, *mygo.Window) {
						if actionFn != nil {
							actionFn()
						}
					},
				},
				{
					ID:    "colima-settings",
					Label: locales.TrayColimaSettings(),
					Click: func(*mygo.MenuItem, *mygo.Window) {
						if act.openDocker != nil {
							act.openDocker()
						}
					},
				},
			},
		})
	}

	// Contexts submenu (Docker + Kubernetes, 1-click switching).
	var ctxSub []*mygo.MenuItem
	if dockerState != nil && dockerHasCLI && len(dockerState.Contexts) > 0 {
		ctxSub = append(ctxSub, &mygo.MenuItem{ID: "ctx-docker-hdr", Label: "Docker", Disabled: true})
		for _, k := range dockerState.Contexts {
			name := k.Name
			ctxSub = append(ctxSub, &mygo.MenuItem{
				ID:       "ctx-docker-" + name,
				Label:    name,
				Type:     mygo.MenuItemRadio,
				Checked:  name == dockerState.Selected,
				Disabled: switching || dockerState.Override != "",
				Click: func(*mygo.MenuItem, *mygo.Window) {
					if act.switchDockerCtx != nil {
						act.switchDockerCtx(name)
					}
				},
			})
		}
	}
	if snap != nil {
		if st, ok := snap.Tool("cli"); ok && st.Cli != nil && trayKubectlPath(*st.Cli) != "" {
			kubeNames := trayKubeContexts(*st.Cli)
			if len(kubeNames) > 0 {
				if len(ctxSub) > 0 {
					ctxSub = append(ctxSub, mygo.Separator())
				}
				current := trayKubeCurrent(*st.Cli)
				ctxSub = append(ctxSub, &mygo.MenuItem{ID: "ctx-kube-hdr", Label: "Kubernetes", Disabled: true})
				for _, name := range kubeNames {
					ctxName := name
					ctxSub = append(ctxSub, &mygo.MenuItem{
						ID:       "ctx-kube-" + ctxName,
						Label:    ctxName,
						Type:     mygo.MenuItemRadio,
						Checked:  ctxName == current,
						Disabled: switching,
						Click: func(*mygo.MenuItem, *mygo.Window) {
							if act.switchKubeCtx != nil {
								act.switchKubeCtx(ctxName)
							}
						},
					})
				}
			}
		}
	}
	if len(ctxSub) > 0 {
		items = append(items, mygo.Separator(), &mygo.MenuItem{
			ID:      "contexts",
			Label:   locales.TrayContexts(),
			Submenu: ctxSub,
		})
	}

	appUpdateLabel := locales.TrayCheckUpdates()
	if appUpdateAvailable != "" {
		appUpdateLabel = locales.AppUpdateAvailable(appUpdateAvailable)
	}
	items = append(items,
		mygo.Separator(),
		&mygo.MenuItem{
			ID:    "app-update",
			Label: appUpdateLabel,
			Click: func(*mygo.MenuItem, *mygo.Window) {
				if act.checkAppUpdate != nil {
					act.checkAppUpdate()
				}
			},
		},
		&mygo.MenuItem{
			ID:          "settings",
			Label:       locales.TraySettings(),
			Accelerator: "CmdOrCtrl+,",
			Click: func(*mygo.MenuItem, *mygo.Window) {
				if act.openSettings != nil {
					act.openSettings()
				}
			},
		},
		mygo.Separator(),
		&mygo.MenuItem{
			ID:          "quit",
			Label:       locales.TrayQuit(),
			Accelerator: "CmdOrCtrl+Q",
			Click: func(*mygo.MenuItem, *mygo.Window) {
				if act.quit != nil {
					act.quit()
				}
			},
		},
	)
	return items
}

func trayDockerTarget(snap *inventory.Snapshot) (docker.Target, bool) {
	st, ok := snap.Tool("docker")
	if !ok || st.Docker == nil {
		return docker.Target{}, false
	}
	active := inventory.TerminalCopy(st.Installations)
	if active < 0 {
		return docker.Target{}, false
	}
	for _, k := range st.Docker.Contexts {
		if k.Name == st.Docker.Selected && k.Local && k.Status == "available" && k.Endpoint != "" {
			return docker.Target{
				Docker:   st.Installations[active].Path,
				Endpoint: k.Endpoint,
			}, true
		}
	}
	return docker.Target{}, false
}

func trayColimaProfile(d *inventory.DockerState) (inventory.ColimaProfile, bool) {
	if d == nil || d.Colima == nil || d.Colima.Unreadable {
		return inventory.ColimaProfile{}, false
	}
	for _, p := range d.Colima.Profiles {
		if p.Name == "default" && p.Runtime == "docker" {
			return p, true
		}
	}
	return inventory.ColimaProfile{}, false
}

func trayKubectlPath(cli inventory.CliState) string {
	var installs []inventory.Installation
	for _, in := range cli.Tools {
		if in.Tool == "kubectl" {
			installs = append(installs, in)
		}
	}
	if i := inventory.TerminalCopy(installs); i >= 0 {
		return installs[i].Path
	}
	return ""
}

func trayKubeCurrent(cli inventory.CliState) string {
	for _, c := range cli.Contexts {
		if c.Tool == "kubectl" {
			return c.Name
		}
	}
	return ""
}

func trayKubeContexts(cli inventory.CliState) []string {
	var out []string
	for _, k := range cli.KubeContexts {
		if !k.Shadowed && k.Name != "" {
			out = append(out, k.Name)
		}
	}
	return out
}
