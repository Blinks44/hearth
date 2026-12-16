package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/updater"

	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/aiquota"
	"github.com/Blinks44/hearth/internal/detect"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/kube"
	"github.com/Blinks44/hearth/internal/localproxy"
	"github.com/Blinks44/hearth/internal/localtls"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/projects"
	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/scan"
	"github.com/Blinks44/hearth/internal/secretstore"
	"github.com/Blinks44/hearth/internal/skillcatalog"
	"github.com/Blinks44/hearth/internal/store"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/internal/sysmon"
	"github.com/Blinks44/hearth/internal/tunnel"
	hearthui "github.com/Blinks44/hearth/internal/ui"
	"github.com/Blinks44/hearth/internal/versions"
	"github.com/Blinks44/hearth/internal/watch"
	"github.com/Blinks44/hearth/locales"
	"github.com/Blinks44/hearth/resources"
)

var releasingMemory atomic.Bool

// releaseMemory returns unused Go heap pages to the OS after heavy
// background passes without blocking the UI thread.
func releaseMemory() {
	if !releasingMemory.CompareAndSwap(false, true) {
		return
	}
	go func() {
		defer releasingMemory.Store(false)
		debug.FreeOSMemory()
	}()
}

// appHost owns the desktop window, background workers, watchers, and caches
// wired into hearthui.App.
type appHost struct {
	app              *hearthui.App
	win              *mygo.Window
	scanner          *scan.Scanner
	list             *projectList
	tray             *trayController
	radar            *radarHub
	mcpHub           *mcpBridgeHub
	kubeAPI          *kube.API
	resourcesSampler *sysmon.Sampler

	cache      string
	lists      *versions.Cache
	skillCache *skillcatalog.Cache
	usageCache string

	quitting           bool
	registeredShortcut string
	lastFullSnapshot   *inventory.Snapshot
	budgetNotified     map[string]bool
	spaceSeq           uint64
	spaceResetTimer    *time.Timer
	memTrimSeq         uint64
	memTrimTimer       *time.Timer

	installedAgentsMu sync.RWMutex
	installedAgents   map[aiquota.ProviderID]bool

	certsDir       string
	localDomainMu  sync.Mutex
	localCA        *localtls.CA
	localProxy     *localproxy.Server
	tunnels        *tunnel.Manager
	localProxySeq  atomic.Int64
	localStatusSeq atomic.Int64
	closing        atomic.Bool

	forwardCtx                  context.Context
	cancelForwards              context.CancelFunc
	dockerCtx                   context.Context
	cancelDocker                context.CancelFunc
	scriptCtx                   context.Context
	cancelScripts               context.CancelFunc
	livePollCtx                 context.Context
	cancelLivePoll              context.CancelFunc
	quotaCtx                    context.Context
	cancelQuotas                context.CancelFunc
	resourcesCtx                context.Context
	cancelResources             context.CancelFunc
	workspaceCtx                context.Context
	cancelWorkspaces            context.CancelFunc
	dbCtx                       context.Context
	cancelDB                    context.CancelFunc
	secrets                     *secretstore.Manager
	dbMgr                       *dbHostManager
	apiMgr                      *apiHostManager
	forgeMgr                    *forgeHostManager
	serversMgr                  *serversHostManager
	catalogCtx                  context.Context
	stopCatalog                 context.CancelFunc
	cancelSizes, cancelVersions context.CancelFunc
	cancelPackages, cancelPorts context.CancelFunc
	cancelRadar, cancelAutoScan context.CancelFunc
	portsSeq, radarSeq          int
	forwardsWG, dockerWG        sync.WaitGroup
	scriptsWG, quotasWG         sync.WaitGroup
	resourcesWG, workspaceWG    sync.WaitGroup
	workspaceMu                 sync.Mutex
	workspaceSeq                uint64
	workspaceCancels            map[string]workspaceRunHandle

	// Atomic UI state hints checked by background pollers before scheduling
	// mygo.RunOnMain, avoiding idle main-thread wakeups while hidden in tray.
	winVisible          atomic.Bool
	winFocused          atomic.Bool
	popoverOpen         atomic.Bool
	needsLivePoll       atomic.Bool
	viewingResources    atomic.Bool
	viewingOverview     atomic.Bool
	viewingQuotas       atomic.Bool
	resourcesPaused     atomic.Bool
	trayResourcesHidden atomic.Bool
	quotaNotifyLow      atomic.Bool
	hasResources        atomic.Bool

	liveWake      chan struct{}
	quotaWake     chan struct{}
	resourcesWake chan struct{}
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "mcp" {
		os.Exit(serveMCP(os.Args[2:], os.Stderr))
	}
	if len(os.Args) > 1 && os.Args[1] == "notify" {
		os.Exit(runNotify(os.Args[2:], os.Stdin))
	}
	if len(os.Args) > 1 && os.Args[1] == "env" {
		os.Exit(runEnv(os.Args[2:], nil, os.Stdin, os.Stdout, os.Stderr))
	}
	// sudo runs Hearth as its askpass program, for a plan's step, with
	// its prompt as the one argument.
	if self, _ := os.Executable(); len(os.Args) == 2 && self != "" && os.Getenv("SUDO_ASKPASS") == self {
		os.Exit(askpass(locales.AskpassPrompt()))
	}
	// ssh-add runs Hearth as SSH_ASKPASS during a reviewed SSH plan:
	// when invoked from the key-creation wizard, it forwards the in-memory
	// passphrase from the child environment without writing it to disk;
	// otherwise it asks through the OS password dialog.
	if self, _ := os.Executable(); self != "" && os.Getenv("SSH_ASKPASS") == self {
		if os.Getenv("HEARTH_SSH_ASKPASS") == "1" {
			_, _ = fmt.Fprintln(os.Stdout, os.Getenv("HEARTH_SSH_PASSPHRASE"))
			os.Exit(0)
		}
		os.Exit(askpass(locales.GitSSHPassphrasePrompt()))
	}
	// Hearth sits idle in the tray most of the time; a tighter GC target and
	// soft memory limit keep its steady-state Go heap closer to live data
	// unless the caller overrides GOGC or GOMEMLIMIT.
	if os.Getenv("GOGC") == "" {
		debug.SetGCPercent(50)
	}
	if os.Getenv("GOMEMLIMIT") == "" {
		debug.SetMemoryLimit(96 << 20)
	}
	// Native UI updater window: needs no webview (no WebKitGTK / WebView2).
	mygo.Use(updater.New(updater.Options{Icon: resources.Logo}))
	if err := hearthui.RegisterFonts(); err != nil {
		log.Fatal(err)
	}

	h := newAppHost()
	mygo.App.WhenReady(h.onReady)
	err := mygo.App.Run()
	h.shutdown()
	if err != nil {
		log.Fatal(err)
	}
}

func newAppHost() *appHost {
	a := hearthui.NewApp()
	a.Machine, a.OS = machine()
	a.Home, _ = os.UserHomeDir() // without it, paths show in full
	a.Shell = mygo.Shell
	a.Runner = run.Exec{}
	a.HearthExecutable, _ = os.Executable()
	ops.AskpassProgram = a.HearthExecutable

	scanner := &scan.Scanner{Runner: run.Exec{}, Detectors: scan.Detectors}
	list := &projectList{app: a, settings: store.DefaultSettings()}
	if dir, err := mygo.App.Path(mygo.PathUserData); err != nil {
		log.Print(err)
	} else {
		list.dir = dir
		a.DataDir = dir
		a.SkillBackups = filepath.Join(dir, "skill-backups")
		// A broken file is kept aside; Hearth starts with the defaults.
		if list.settings, err = store.LoadSettings(dir); err != nil {
			log.Print(err)
		}
	}

	forwardCtx, cancelForwards := context.WithCancel(context.Background())
	dockerCtx, cancelDocker := context.WithCancel(context.Background())
	scriptCtx, cancelScripts := context.WithCancel(context.Background())
	livePollCtx, cancelLivePoll := context.WithCancel(context.Background())
	quotaCtx, cancelQuotas := context.WithCancel(context.Background())
	resourcesCtx, cancelResources := context.WithCancel(context.Background())
	workspaceCtx, cancelWorkspaces := context.WithCancel(context.Background())
	dbCtx, cancelDB := context.WithCancel(context.Background())
	catalogCtx, stopCatalog := context.WithCancel(context.Background())

	certsDir := localtls.CertsDir(list.dir)
	if list.dir == "" {
		certsDir = filepath.Join(os.TempDir(), "hearth-certs")
	}

	h := &appHost{
		app:              a,
		scanner:          scanner,
		list:             list,
		radar:            newRadarHub(),
		mcpHub:           newMCPBridgeHub(),
		skillCache:       &skillcatalog.Cache{},
		budgetNotified:   map[string]bool{},
		installedAgents:  map[aiquota.ProviderID]bool{},
		certsDir:         certsDir,
		localProxy:       localproxy.NewServer(),
		forwardCtx:       forwardCtx,
		cancelForwards:   cancelForwards,
		dockerCtx:        dockerCtx,
		cancelDocker:     cancelDocker,
		scriptCtx:        scriptCtx,
		cancelScripts:    cancelScripts,
		livePollCtx:      livePollCtx,
		cancelLivePoll:   cancelLivePoll,
		quotaCtx:         quotaCtx,
		cancelQuotas:     cancelQuotas,
		resourcesCtx:     resourcesCtx,
		cancelResources:  cancelResources,
		workspaceCtx:     workspaceCtx,
		cancelWorkspaces: cancelWorkspaces,
		dbCtx:            dbCtx,
		cancelDB:         cancelDB,
		secrets:          secretstore.DefaultManager(),
		dbMgr:            &dbHostManager{},
		catalogCtx:       catalogCtx,
		stopCatalog:      stopCatalog,
		liveWake:         make(chan struct{}, 1),
		quotaWake:        make(chan struct{}, 1),
		resourcesWake:    make(chan struct{}, 1),
	}
	h.applySettingsToApp()
	// The native parts follow it too: the sidebar's material, the window
	// controls, the menus and the macOS Dock icon policy.
	mygo.Theme.SetSource(mygo.ThemeSource(a.ThemeMode))
	return h
}

const (
	windowSpaceResetDelay = 250 * time.Millisecond
	// mygo releases window framebuffers and text shaping caches after 2s of
	// idle time; a delayed scavenge returns those newly freed pages to the OS.
	hiddenMemoryTrimDelay = 3 * time.Second
)

func (h *appHost) cancelSpaceReset() {
	h.spaceSeq++
	if h.spaceResetTimer != nil {
		h.spaceResetTimer.Stop()
		h.spaceResetTimer = nil
	}
}

func (h *appHost) scheduleSpaceReset() {
	if !supportsWindowMoveToActiveSpace {
		return
	}
	seq := h.spaceSeq
	h.spaceResetTimer = time.AfterFunc(windowSpaceResetDelay, func() {
		mygo.RunOnMain(func() {
			if h.spaceSeq != seq || !h.winVisible.Load() || h.quitting {
				return
			}
			h.spaceResetTimer = nil
			setWindowMoveToActiveSpace(h.win, false)
		})
	})
}

func (h *appHost) cancelHiddenMemoryTrim() {
	h.memTrimSeq++
	if h.memTrimTimer != nil {
		h.memTrimTimer.Stop()
		h.memTrimTimer = nil
	}
}

func (h *appHost) scheduleHiddenMemoryTrim() {
	h.cancelHiddenMemoryTrim()
	seq := h.memTrimSeq
	h.memTrimTimer = time.AfterFunc(hiddenMemoryTrimDelay, func() {
		mygo.RunOnMain(func() {
			if h.memTrimSeq != seq || h.winVisible.Load() || h.quitting || h.closing.Load() {
				return
			}
			h.memTrimTimer = nil
			releaseMemory()
		})
	})
}

func (h *appHost) showMainWindow() {
	h.cancelHiddenMemoryTrim()
	wasHidden := !h.winVisible.Swap(true)
	h.winFocused.Store(true)
	h.app.SetWindowHidden(false)
	if wasHidden {
		h.cancelSpaceReset()
		// Open a previously hidden window on the current macOS Space rather
		// than jumping back to the Space where it was closed.
		setWindowMoveToActiveSpace(h.win, true)
		h.list.resumeWatch()
	}
	syncDockIcon(h.app.TrayEnabled, h.app.ShowInDock, true)
	if h.win.IsMinimized() {
		h.win.Restore()
	}
	h.app.NotifyAll()
	h.win.Show()
	h.win.Focus()
	h.wakePollers()
	if wasHidden {
		h.scheduleSpaceReset()
	}
}

func (h *appHost) hideMainWindow() {
	h.cancelSpaceReset()
	h.winVisible.Store(false)
	h.winFocused.Store(false)
	h.app.SetWindowHidden(true)
	h.list.pauseWatch()
	if h.resourcesSampler != nil {
		h.resourcesSampler.ClearTransientCaches()
	}
	h.win.Hide()
	setWindowMoveToActiveSpace(h.win, true)
	syncDockIcon(h.app.TrayEnabled, h.app.ShowInDock, false)
	h.wakePollers()
	releaseMemory()
	h.scheduleHiddenMemoryTrim()
}

func (h *appHost) onReady() {
	a := h.app
	a.Locale = mygo.App.Locale()
	a.AppVersion = mygo.App.Version()
	// Prerelease builds (such as 1.0.0-rc.1) track prereleases so they can
	// update to subsequent RCs and then to the final stable release.
	if v, _, _ := strings.Cut(a.AppVersion, "+"); strings.Contains(v, "-") {
		mygo.Updater.SetPrereleases(true)
	}
	a.OpenAtLogin = mygo.App.OpenAtLogin()
	a.OnOpenAtLogin = mygo.App.SetOpenAtLogin
	a.CheckAppUpdate = updater.CheckForUpdates
	a.OnAppUpdateAutoCheck = updater.SetAutomaticChecks
	syncUpdater := func() {
		a.AppUpdateEnabled = mygo.Updater.Enabled()
		a.AppUpdateAvailable = updater.AvailableVersion()
		a.AppUpdateAutoCheck = updater.AutomaticChecks()
	}
	syncUpdater()

	var openSettings func()
	a.OnLocale = func(tag string) {
		mygo.App.SetLocale(tag)
		setAppMenu(openSettings)
		if h.tray != nil {
			h.tray.refresh()
		}
	}
	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) {
		h.quitting = true
	})

	startHidden := a.TrayEnabled && mygo.App.WasOpenedAtLogin()
	h.winVisible.Store(!startHidden)
	h.winFocused.Store(!startHidden)
	a.WindowHidden = startHidden
	syncDockIcon(a.TrayEnabled, a.ShowInDock, !startHidden)

	h.win = mygo.NewWindow(mygo.WindowOptions{
		Title:     "Hearth",
		Width:     1280,
		Height:    820,
		MinWidth:  1000,
		MinHeight: 680,
		Hidden:    startHidden,
		// Opens where the user left it last time.
		StateKey: "main",
		// The view draws the title bar: the window controls sit over
		// the sidebar on macOS and over the page's header elsewhere.
		TitleBarStyle:  mygo.TitleBarHidden,
		TitleBarHeight: titleBarHeight,
		// Centered in the sidebar island's top area on macOS.
		TrafficLightPosition: &mygo.Point{X: 20, Y: 20},
		Content: ui.View(func() {
			a.View()
			ui.Effect(func() {
				a.WatchHints()
				h.syncUIHints()
			})
		}),
	})
	if startHidden {
		setWindowMoveToActiveSpace(h.win, true)
	}

	offFocus := h.win.OnFocus(func() {
		if !h.winFocused.Swap(true) {
			h.wakePollers()
		}
	})
	offBlur := h.win.OnBlur(func() {
		if h.winFocused.Swap(false) {
			h.wakePollers()
		}
	})
	h.win.OnClosed(func() {
		offFocus()
		offBlur()
	})

	openSettings = func() {
		h.win.Update(func() {
			a.OpenSettings()
			h.showMainWindow()
		})
	}
	setAppMenu(openSettings)
	offUpdater := updater.OnChange(func() {
		h.win.Update(func() {
			syncUpdater()
			a.Notify()
			if h.tray != nil {
				h.tray.refresh()
			}
		})
	})
	h.win.OnClosed(offUpdater)
	mygo.App.OnActivate(func(hasVisibleWindows bool) {
		if !hasVisibleWindows {
			h.showMainWindow()
		}
	})

	h.list.win = h.win
	a.ChooseFolder, a.AddProjects, a.RemoveProject = h.list.choose, h.list.add, h.list.remove
	a.FindProjects = h.list.find
	a.LinkKube = h.list.linkKube

	cache, err := mygo.App.Path(mygo.PathCache)
	if err != nil {
		log.Print(err)
	}
	h.cache = cache
	// The version lists, kept a day, come again with every scan.
	h.lists = &versions.Cache{Dir: filepath.Join(cache, "versions")}
	h.skillCache.Dir = filepath.Join(cache, "skillcatalog")
	h.usageCache = filepath.Join(cache, "usage-cache.json")
	if cache == "" {
		h.lists.Dir = filepath.Join(os.TempDir(), "hearth-versions")
		h.skillCache.Dir = filepath.Join(os.TempDir(), "hearth-skillcatalog")
		h.usageCache = filepath.Join(os.TempDir(), "hearth-usage-cache.json")
	}
	h.scanner.UsageCache = h.usageCache

	h.wireAI()
	h.wireKube()
	h.wireDocker()
	h.wireDatabases()
	h.wireAPIClient()
	h.wireForge()
	h.wireServers()
	h.wireOps()
	h.wireLocalDomains()
	h.wireWorkspaces()
	h.wireDialogs()
	h.wireScan()

	// Project files and the shells' startup files are followed: a
	// change reads that project again, or scans again. Kubeconfig edits
	// refresh only kube contexts, and Docker container events check
	// Docker and the databases again.
	h.list.watch = &watch.Service{
		Start: func(ctx context.Context, path string) (watch.Watcher, error) {
			return mygo.WatchFiles(ctx, path, mygo.FileWatchOptions{Debounce: 300 * time.Millisecond})
		},
		Project:    func(p projects.Project) { h.updateScan(func() { h.list.update(p) }) },
		Shell:      func() { h.updateScan(a.Scan) },
		KubeConfig: h.refreshKubeConfig,
		Lines:      run.Lines,
		Containers: h.refreshDocker,
		Err:        func(err error) { log.Print(err) },
		Env:        h.scanner.Terminal,
	}
	h.list.env = h.scanner.Terminal
	h.list.onRead = h.reconcileLocalProxy
	h.list.watch.StartupFiles(detect.StartupFiles(sysenv.GUI(), a.Home))
	h.list.watch.KubeConfigFiles(detect.KubeConfigFiles(h.scanner.Terminal(), a.Home))
	if startHidden {
		h.list.watchPaused = true
	}
	h.list.read()

	h.tray = newTrayController(h.win, a, h.scanner.Terminal, func() {
		h.quitting = true
		mygo.App.Quit()
	})
	h.tray.onShowWindow = h.showMainWindow
	h.tray.onPopoverChange = func(open bool) {
		h.popoverOpen.Store(open)
		h.wakePollers()
	}
	h.tray.sync(a.TrayEnabled)

	h.syncUIHints()
	h.wirePolling()

	h.win.OnClose(func(e *mygo.CloseEvent) {
		a.ClearSecretClipboard()
		if !h.quitting && a.TrayEnabled {
			e.PreventDefault()
			h.hideMainWindow()
		}
	})
	h.win.OnClosed(h.onWindowClosed)
	a.OnSettings = h.onSettingsChanged

	h.loadInitialCache()
	a.Scanning = true
	h.scanner.Start(h.onScanned)
	h.fetchVersions(false)
	h.refreshLocalDomainStatus()
	h.reconcileLocalProxy()
}

func (h *appHost) onWindowClosed() {
	h.closing.Store(true)
	h.cancelSpaceReset()
	h.cancelHiddenMemoryTrim()
	h.winVisible.Store(false)
	h.winFocused.Store(false)
	mygo.GlobalShortcut.UnregisterAll()
	if h.cancelAutoScan != nil {
		h.cancelAutoScan()
	}
	h.cancelLivePoll()
	h.cancelQuotas()
	h.cancelResources()
	h.cancelWorkspaces()
	if h.tray != nil {
		h.tray.destroy()
	}
	h.app.StopAllScripts()
	h.cancelScripts()
	h.app.CancelPreparation()
	h.app.StopCluster()
	h.app.StopDocker()
	h.app.StopDatabase()
	h.cancelDocker()
	h.cancelDB()
	if h.dbMgr != nil {
		go h.dbMgr.closeIf(0)
	}
	if h.serversMgr != nil {
		go h.serversMgr.closeAll()
	}
	go h.closeLocalDomains()
	if h.list.watch != nil {
		go h.list.watch.Close()
	}
	h.cancelForwards()
	h.stopCatalog()
	if h.cancelPorts != nil {
		h.cancelPorts()
	}
	if h.cancelRadar != nil {
		h.cancelRadar()
	}
	if h.cancelVersions != nil {
		h.cancelVersions()
	}
	if h.cancelPackages != nil {
		h.cancelPackages()
	}
	if h.cancelSizes != nil {
		h.cancelSizes()
	}
}

func (h *appHost) shutdown() {
	h.closing.Store(true)
	h.closeLocalDomains()
	h.cancelLivePoll()
	h.cancelQuotas()
	h.cancelResources()
	h.cancelWorkspaces()
	h.cancelScripts()
	h.cancelForwards()
	h.cancelDocker()
	h.cancelDB()
	if h.dbMgr != nil {
		h.dbMgr.closeIf(0)
	}
	if h.apiMgr != nil {
		h.apiMgr.closeAll()
	}
	if h.forgeMgr != nil {
		h.forgeMgr.closeAll()
	}
	if h.serversMgr != nil {
		h.serversMgr.closeAll()
	}
	if h.list.watch != nil {
		h.list.watch.Close()
	}
	h.quotasWG.Wait()
	h.resourcesWG.Wait()
	h.workspaceWG.Wait()
	h.scriptsWG.Wait()
	h.forwardsWG.Wait()
	h.dockerWG.Wait()
}

// machine is the caption under the logo: the computer's name and its OS,
// as "studio · macOS 15.4"; and the OS for the report, as "macOS 15.4
// (arm64)".
func machine() (caption, system string) {
	var parts []string
	if host, err := os.Hostname(); err == nil {
		parts = append(parts, strings.TrimSuffix(host, ".local"))
	}
	o, err := sysenv.ReadOS()
	if err != nil {
		log.Print(err)
	}
	name := strings.TrimSpace(o.Name + " " + o.Version)
	parts = append(parts, name)
	return strings.Join(parts, " · "), name + " (" + o.Arch + ")"
}

// askpass prints the password the user gives for why, as sudo's askpass
// program; it fails when the user would not give it.
func askpass(why string) int {
	password, err := ops.AskPassword(context.Background(), run.Exec{}, why)
	if err != nil {
		log.Print(err)
		return 1
	}
	fmt.Println(password)
	return 0
}
