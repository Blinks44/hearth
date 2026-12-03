package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"maps"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/updater"
	"github.com/egoist/mygo/plugins/updater/native"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/ai"
	"github.com/Blinks44/hearth/internal/aiquota"
	"github.com/Blinks44/hearth/internal/catalog"
	"github.com/Blinks44/hearth/internal/containerlog"
	"github.com/Blinks44/hearth/internal/detect"
	"github.com/Blinks44/hearth/internal/disk"
	"github.com/Blinks44/hearth/internal/docker"
	"github.com/Blinks44/hearth/internal/history"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/kube"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/pkgmgr"
	"github.com/Blinks44/hearth/internal/projects"
	"github.com/Blinks44/hearth/internal/proposals"
	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/scan"
	"github.com/Blinks44/hearth/internal/skillcatalog"
	"github.com/Blinks44/hearth/internal/store"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/internal/sysmon"
	"github.com/Blinks44/hearth/internal/termbuf"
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

func main() {
	if len(os.Args) > 1 && os.Args[1] == "mcp" {
		os.Exit(serveMCP(os.Args[2:], os.Stderr))
	}
	if len(os.Args) > 1 && os.Args[1] == "notify" {
		os.Exit(runNotify(os.Args[2:], os.Stdin))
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
	// Hearth sits idle in the tray most of the time; a tighter GC target keeps
	// its steady-state Go heap closer to live data unless the caller overrides GOGC.
	if os.Getenv("GOGC") == "" {
		debug.SetGCPercent(50)
	}
	// Native UI updater window: needs no webview (no WebKitGTK / WebView2).
	mygo.Use(native.New(updater.Options{Icon: resources.Logo}))
	if err := hearthui.RegisterFonts(); err != nil {
		log.Fatal(err)
	}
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
	a.ThemeMode, a.VersionLists, a.Hidden = list.settings.Theme, list.settings.VersionLists, list.settings.Hidden
	a.HiddenCLIs = slices.Clone(list.settings.HiddenCLIs)
	a.StartHidden = list.settings.StartHidden
	a.DockerPromoHidden = list.settings.DockerPromoHidden
	a.CleanupStaleDays = list.settings.CleanupStaleDays
	a.CleanupMinMB = list.settings.CleanupMinMB
	a.CleanupExclude = slices.Clone(list.settings.CleanupExclude)
	a.IncludeProtectedFolders = list.settings.IncludeProtectedFolders
	a.SkillRepos = slices.Clone(list.settings.SkillRepos)
	a.OverviewPinnedTools = slices.Clone(list.settings.OverviewPinnedTools)
	a.UpdatesPinned = slices.Clone(list.settings.UpdatesPinned)
	a.UpdatesIgnored = slices.Clone(list.settings.UpdatesIgnored)
	a.TrayEnabled = !list.settings.TrayDisabled
	a.ShowInDock = !list.settings.DockHidden || !a.TrayEnabled
	a.TraySections = slices.Clone(list.settings.TraySections)
	a.TrayHiddenSections = slices.Clone(list.settings.TrayHiddenSections)
	a.QuotaOrder = slices.Clone(list.settings.QuotaOrder)
	a.QuotaTrayHidden = slices.Clone(list.settings.QuotaTrayHidden)
	a.QuotaHidden = slices.Clone(list.settings.QuotaHidden)
	a.QuotaNotifyLow = list.settings.QuotaNotifyLow == nil || *list.settings.QuotaNotifyLow
	a.UsageBudgetDailyUSD = list.settings.UsageBudgetDailyUSD
	a.UsageBudgetMonthlyUSD = list.settings.UsageBudgetMonthlyUSD
	a.UsageBudgetNotify = list.settings.UsageBudgetNotify == nil || *list.settings.UsageBudgetNotify
	a.KubePinned, a.Terminal, a.Editor = list.settings.KubePinned, list.settings.Terminal, list.settings.Editor
	a.KubePinnedContexts = slices.Clone(list.settings.KubePinnedContexts)
	a.KubeLinks = list.kubeLinks()
	a.AutoScanMinutes = list.settings.AutoScanMinutes
	a.CommandTimeoutSec = list.settings.CommandTimeoutSec
	a.PackageTimeoutSec = list.settings.PackageTimeoutSec
	a.GlobalShortcut = list.settings.GlobalShortcut
	a.RecentSearches = slices.Clone(list.settings.RecentSearches)
	run.SetTimeouts(time.Duration(a.CommandTimeoutSec)*time.Second, time.Duration(a.PackageTimeoutSec)*time.Second)
	// The native parts follow it too: the sidebar's material, the window
	// controls, the menus and the macOS Dock icon policy.
	mygo.Theme.SetSource(mygo.ThemeSource(a.ThemeMode))
	forwardCtx, stopForwards := context.WithCancel(context.Background())
	dockerCtx, stopDocker := context.WithCancel(context.Background())
	scriptCtx, stopScripts := context.WithCancel(context.Background())
	livePollCtx, stopLivePoll := context.WithCancel(context.Background())
	quotaCtx, stopQuotas := context.WithCancel(context.Background())
	resourcesCtx, stopResources := context.WithCancel(context.Background())
	var forwards, dockerWorkers, scriptsWG, quotasWG, resourcesWG sync.WaitGroup
	mygo.App.WhenReady(func() {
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
		var tray *trayController
		var openSettings func()
		a.OnLocale = func(tag string) {
			mygo.App.SetLocale(tag)
			setAppMenu(openSettings)
			if tray != nil {
				tray.refresh()
			}
		}
		quitting := false
		mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) {
			quitting = true
		})
		startHidden := a.TrayEnabled && mygo.App.WasOpenedAtLogin()
		syncDockIcon(a.TrayEnabled, a.ShowInDock, !startHidden)
		win := mygo.NewWindow(mygo.WindowOptions{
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
			// Centered in the sidebar's top row of 52, as in the design.
			TrafficLightPosition: &mygo.Point{X: 20, Y: 20},
			// Under the sidebar: a material on macOS, Mica on Windows 11.
			Vibrancy: mygo.VibrancySidebar,
			Content:  ui.View(a.View),
		})
		showMainWindow := func() {
			syncDockIcon(a.TrayEnabled, a.ShowInDock, true)
			if win.IsMinimized() {
				win.Restore()
			}
			win.Show()
			win.Focus()
		}
		openSettings = func() {
			win.Update(func() {
				a.OpenSettings()
				showMainWindow()
			})
		}
		setAppMenu(openSettings)
		offUpdater := updater.OnChange(func() {
			win.Update(func() {
				syncUpdater()
				if tray != nil {
					tray.refresh()
				}
			})
		})
		win.OnClosed(offUpdater)
		mygo.App.OnActivate(func(hasVisibleWindows bool) {
			if !hasVisibleWindows {
				showMainWindow()
			}
		})
		catalogCtx, stopCatalog := context.WithCancel(context.Background())
		skillCache := &skillcatalog.Cache{}
		a.LoadCatalog = func(repo skillcatalog.Repository, force bool, done func([]skillcatalog.Skill, map[string]string, error)) func() {
			ctx, cancel := context.WithTimeout(catalogCtx, 2*time.Minute)
			env := scanner.Terminal()
			go func() {
				defer cancel()
				skills, err := skillCache.FetchWith(ctx, nil, run.Exec{}, env, repo, force)
				dirs := ai.SkillDirectories(env)
				win.Update(func() { done(skills, dirs, err) })
			}()
			return cancel
		}
		a.SearchSkillsSh = func(query string, done func([]skillcatalog.SearchResult, error)) func() {
			ctx, cancel := context.WithTimeout(catalogCtx, 20*time.Second)
			go func() {
				defer cancel()
				results, err := skillcatalog.SearchSkillsSh(ctx, nil, query, 20)
				if ctx.Err() != nil {
					return
				}
				win.Update(func() { done(results, err) })
			}()
			return cancel
		}
		radar := newRadarHub()
		offNotifClick := mygo.App.OnNotificationClick(func(id string) {
			if strings.HasPrefix(id, "mcp-proposal:") {
				win.Update(func() {
					showMainWindow()
				})
				return
			}
			if strings.HasPrefix(id, "hearth-quota:") {
				win.Update(func() {
					a.OpenQuotas()
					showMainWindow()
				})
				return
			}
			if strings.HasPrefix(id, "hearth-usage:") {
				win.Update(func() {
					a.OpenUsage()
					showMainWindow()
				})
				return
			}
			cwd, ok := radar.targetForNotification(id)
			if !ok {
				return
			}
			win.Update(func() {
				if cwd != "" {
					cleanCwd := filepath.ToSlash(filepath.Clean(cwd))
					matched := ""
					for _, p := range a.Projects {
						cleanProj := filepath.ToSlash(filepath.Clean(p.Dir))
						if cleanCwd == cleanProj || strings.HasPrefix(cleanCwd, cleanProj+"/") {
							if len(p.Dir) > len(matched) {
								matched = p.Dir
							}
						}
					}
					if matched != "" {
						a.OpenProject(matched)
					} else {
						a.OpenAgents()
					}
				} else {
					a.OpenAgents()
				}
				showMainWindow()
			})
		})
		win.OnClosed(offNotifClick)
		// IPC is a request to select a plan, never an execution endpoint.
		// Agent lifecycle events carry only status metadata (never prompts).
		stopProposals, err := proposals.ListenWithEvents(list.dir, func(ctx context.Context, q proposals.Request) error {
			done := make(chan error, 1)
			win.Update(func() {
				if ctx.Err() != nil {
					done <- ctx.Err()
					return
				}
				err := a.RequestFix(q)
				if err == nil {
					if (!win.IsVisible() || win.IsMinimized()) && mygo.NotificationsSupported() {
						title := locales.McpProposalNotifyTitle()
						body := locales.McpProposalNotifyBody()
						notifID := fmt.Sprintf("mcp-proposal:%d", time.Now().UnixNano())
						go func() {
							n := mygo.NewNotification(mygo.NotificationOptions{
								ID:    notifID,
								Title: title,
								Body:  body,
								Group: "hearth-proposals",
							})
							if nerr := n.Show(); nerr != nil {
								log.Printf("proposal notification: %v", nerr)
								win.Update(func() { showMainWindow() })
							}
						}()
					} else {
						showMainWindow()
					}
				}
				done <- err
			})
			select {
			case err := <-done:
				return err
			case <-ctx.Done():
				return errors.New("hearth window did not respond; retry in the desktop")
			}
		}, func(ev proposals.AgentEvent) {
			notify, notifID, title, body := radar.record(time.Now(), ev)
			if notify && mygo.NotificationsSupported() {
				go func() {
					n := mygo.NewNotification(mygo.NotificationOptions{
						ID:    notifID,
						Title: title,
						Body:  body,
						Group: "hearth-agents",
					})
					if err := n.Show(); err != nil {
						log.Printf("agent notification: %v", err)
					}
				}()
			}
			win.Update(func() {
				a.RefreshRadarNow()
			})
		})
		if err != nil {
			log.Print(err)
		} else {
			win.OnClosed(stopProposals)
		}
		list.win = win
		a.ChooseFolder, a.AddProjects, a.RemoveProject = list.choose, list.add, list.remove
		a.FindProjects = list.find
		a.LinkKube = list.linkKube
		a.LoadSkill = func(dir string, done func([]inventory.Entry, string, error)) {
			go func() {
				entries, text, err := ai.SkillFolder(dir)
				win.Update(func() { done(entries, text, err) })
			}()
		}
		a.LoadSkillFiles = func(dir string, done func([]inventory.Entry, error)) {
			go func() {
				entries, err := ai.SkillFiles(dir)
				win.Update(func() { done(entries, err) })
			}()
		}
		a.ReadSkillFile = func(dir, relPath string, done func(string, bool, error)) {
			go func() {
				text, isText, err := ai.SkillFileText(dir, relPath)
				win.Update(func() { done(text, isText, err) })
			}()
		}
		a.RunInTerminal = func(argv []string, done func(error)) {
			env, terminal, hint := scanner.Terminal(), a.Terminal, locales.KubeShellCloseHint()
			go func() {
				err := run.OpenTerminal(context.Background(), run.Exec{}, terminal, argv, env, env.Get("PATH"), "", hint)
				win.Update(func() { done(err) })
			}()
		}
		a.InspectOllamaModel = func(ollamaPath, name string, done func(detect.OllamaModelInfo, error)) {
			env := scanner.Terminal()
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
				defer cancel()
				details, err := detect.InspectOllamaModel(ctx, run.Exec{}, env, ollamaPath, name)
				win.Update(func() { done(details, err) })
			}()
		}
		a.ReadInstruction = func(path string, done func(string, error)) {
			go func() {
				text, err := ai.InstructionText(path)
				win.Update(func() { done(text, err) })
			}()
		}
		a.DiffSkills = func(dirA, dirB string, done func([]ai.SkillFileDiff, error)) {
			go func() {
				diffs, err := ai.SkillDiff(dirA, dirB)
				win.Update(func() { done(diffs, err) })
			}()
		}
		a.CheckMCP = func(s inventory.MCPServer, done func(ai.MCPCheck, error)) {
			env := scanner.Terminal()
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), ai.MCPCheckTimeout)
				defer cancel()
				res, err := ai.CheckMCP(ctx, s, env)
				win.Update(func() { done(res, err) })
			}()
		}
		a.CheckKube = func(kubectl string, k inventory.KubeContext, done func(detect.KubeAccess)) {
			env := scanner.Terminal()
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), detect.KubeAccessTimeout)
				defer cancel()
				res := detect.CheckKubeAccess(ctx, run.Exec{}, kubectl, k, env)
				win.Update(func() { done(res) })
			}()
		}
		a.CheckCloudAuth = func(tool, bin string, done func(detect.CloudAuth)) {
			env := scanner.Terminal()
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), detect.CloudAuthTimeout)
				defer cancel()
				res := detect.CheckCloudAuth(ctx, run.Exec{}, tool, bin, env)
				win.Update(func() { done(res) })
			}()
		}
		a.ListGcloudProjects = func(bin string, done func([]string, error)) {
			env := scanner.Terminal()
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), detect.CloudAuthTimeout)
				defer cancel()
				res, err := detect.ListGcloudProjects(ctx, run.Exec{}, bin, env)
				win.Update(func() { done(res, err) })
			}()
		}
		a.OpenCloudLogin = func(argv []string, done func(error)) {
			env, terminal, hint := scanner.Terminal(), a.Terminal, locales.KubeShellCloseHint()
			go func() {
				err := run.OpenTerminal(context.Background(), run.Exec{}, terminal, argv, env, env.Get("PATH"), "", hint)
				win.Update(func() { done(err) })
			}()
		}
		a.OpenGitHubLogin = func(done func(error)) {
			env, terminal, hint := scanner.Terminal(), a.Terminal, locales.KubeShellCloseHint()
			go func() {
				err := run.OpenTerminal(context.Background(), run.Exec{}, terminal, []string{"gh", "auth", "login"}, env, env.Get("PATH"), "", hint)
				win.Update(func() { done(err) })
			}()
		}
		a.OpenSSHAdd = func(keyPath string, done func(error)) {
			if a.Home == "" || strings.ContainsFunc(keyPath, func(r rune) bool { return r < 0x20 || r == 0x7f }) {
				done(errors.New("SSH key must be inside ~/.ssh"))
				return
			}
			sshDir := filepath.Clean(filepath.Join(a.Home, ".ssh"))
			clean := filepath.Clean(keyPath)
			rel, err := filepath.Rel(sshDir, clean)
			if err != nil || rel == "." || !filepath.IsLocal(rel) {
				done(errors.New("SSH key must be inside ~/.ssh"))
				return
			}
			if realSSH, errSSH := filepath.EvalSymlinks(sshDir); errSSH == nil {
				if realKey, errKey := filepath.EvalSymlinks(clean); errKey == nil {
					if realRel, errRel := filepath.Rel(realSSH, realKey); errRel != nil || realRel == "." || !filepath.IsLocal(realRel) {
						done(errors.New("SSH key must be inside ~/.ssh"))
						return
					}
				}
			}
			env, terminal, hint := scanner.Terminal(), a.Terminal, locales.KubeShellCloseHint()
			argv := ops.SSHAddArgv(clean)
			go func() {
				err := run.OpenTerminal(context.Background(), run.Exec{}, terminal, argv, env, env.Get("PATH"), "", hint)
				win.Update(func() { done(err) })
			}()
		}
		var startupMu sync.Mutex
		var startupCancel context.CancelFunc
		var startupSeq uint64
		var startupClosed bool
		win.OnClosed(func() {
			startupMu.Lock()
			startupClosed = true
			if startupCancel != nil {
				startupCancel()
			}
			startupMu.Unlock()
		})
		a.MeasureStartup = func() {
			if a.StartupMeasuring || a.Snapshot == nil {
				return
			}
			a.StartupMeasuring = true
			term := scanner.Terminal()
			gui := sysenv.GUI()
			startupMu.Lock()
			if startupCancel != nil {
				startupCancel()
			}
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			startupCancel = cancel
			startupSeq++
			seq := startupSeq
			startupMu.Unlock()
			go func() {
				defer cancel()
				measured := sysenv.StartupFresh(ctx, run.Exec{}, term, gui)
				timedOutOrCanceled := ctx.Err() != nil
				startupMu.Lock()
				closed := startupClosed
				startupMu.Unlock()
				if closed {
					return
				}
				win.Update(func() {
					startupMu.Lock()
					stale := seq != startupSeq
					startupMu.Unlock()
					if stale {
						return
					}
					a.StartupMeasuring = false
					if !timedOutOrCanceled && a.Snapshot != nil && measured != nil {
						cp := *a.Snapshot
						cp.Startup = measured
						a.Snapshot = &cp
					}
				})
			}()
		}
		// The cluster view's reads keep their sign-in and connection.
		api := kube.NewAPI()
		a.WatchCluster = func(t kube.Target, got func(kube.Cluster, error)) func() {
			env := scanner.Terminal()
			t.API = api
			ctx, cancel := context.WithCancel(context.Background())
			go kube.Watch(ctx, run.Exec{}, env, t, func(c kube.Cluster, err error) {
				win.Update(func() { got(c, err) })
			})
			return cancel
		}
		a.WatchDocker = func(t docker.Target, overview bool, got func(docker.Engine, error)) func() {
			env := scanner.Terminal()
			ctx, cancel := context.WithCancel(dockerCtx)
			dockerWorkers.Go(func() {
				docker.Watch(ctx, run.Exec{}, env, t, overview, func(e docker.Engine, err error) {
					win.Update(func() { got(e, err) })
				})
			})
			return cancel
		}
		a.WatchDockerContainers = func(t docker.Target, got func([]docker.Container, error, error)) func() {
			env := scanner.Terminal()
			ctx, cancel := context.WithCancel(dockerCtx)
			dockerWorkers.Go(func() {
				docker.WatchContainers(ctx, run.Exec{}, env, t, func(items []docker.Container, err, statsErr error) {
					win.Update(func() { got(items, err, statsErr) })
				})
			})
			return cancel
		}

		a.WatchDockerResources = func(t docker.Target, kind docker.ResourceKind, got func([]docker.Resource, error, error)) func() {
			env := scanner.Terminal()
			ctx, cancel := context.WithCancel(dockerCtx)
			dockerWorkers.Go(func() {
				docker.WatchResources(ctx, run.Exec{}, env, t, kind, func(items []docker.Resource, err, sizeErr error) {
					win.Update(func() { got(items, err, sizeErr) })
				})
			})
			return cancel
		}
		a.WatchDockerImages = func(t docker.Target, got func([]docker.Image, error)) func() {
			env := scanner.Terminal()
			ctx, cancel := context.WithCancel(dockerCtx)
			dockerWorkers.Go(func() {
				docker.WatchImages(ctx, run.Exec{}, env, t, func(items []docker.Image, err error) {
					win.Update(func() { got(items, err) })
				})
			})
			return cancel
		}
		a.SearchDockerHub = func(query string, done func([]docker.HubSearchResult, error)) func() {
			ctx, cancel := context.WithTimeout(dockerCtx, 15*time.Second)
			dockerWorkers.Go(func() {
				defer cancel()
				timer := time.NewTimer(220 * time.Millisecond)
				select {
				case <-ctx.Done():
					timer.Stop()
					return
				case <-timer.C:
				}
				results, err := docker.SearchHub(ctx, nil, query, 20)
				if ctx.Err() != nil {
					return
				}
				win.Update(func() {
					if ctx.Err() == nil {
						done(results, err)
					}
				})
			})
			return cancel
		}
		a.LoadDockerHubTags = func(repo string, done func([]docker.HubTag, error)) func() {
			ctx, cancel := context.WithTimeout(dockerCtx, 15*time.Second)
			dockerWorkers.Go(func() {
				defer cancel()
				tags, err := docker.ListHubTags(ctx, nil, repo, 30)
				if ctx.Err() != nil {
					return
				}
				win.Update(func() {
					if ctx.Err() == nil {
						done(tags, err)
					}
				})
			})
			return cancel
		}

		a.ReadDockerDetail = func(t docker.Target, id string, done func(docker.ContainerDetail, error)) func() {
			env := scanner.Terminal()
			ctx, cancel := context.WithCancel(dockerCtx)
			dockerWorkers.Go(func() {
				d, err := docker.ReadContainerDetail(ctx, run.Exec{}, env, t, id)
				win.Update(func() {
					if ctx.Err() == nil {
						done(d, err)
					}
				})
			})
			return cancel
		}
		a.ReadDockerEnv = func(t docker.Target, id, key string, done func([]byte, error)) func() {
			env := scanner.Terminal()
			ctx, cancel := context.WithCancel(dockerCtx)
			dockerWorkers.Go(func() {
				value, err := docker.ReadContainerEnv(ctx, run.Exec{}, env, t, id, key)
				if ctx.Err() != nil {
					clear(value)
					return
				}
				win.Update(func() {
					if ctx.Err() != nil {
						clear(value)
						return
					}
					done(value, err)
				})
			})
			return cancel
		}
		a.StreamDockerLogs = func(l docker.Logs, got func([]containerlog.LogLine), done func(error)) func() {
			env := scanner.Terminal()
			ctx, cancel := context.WithCancel(dockerCtx)
			dockerWorkers.Go(func() {
				err := l.Stream(ctx, run.CombinedLines, env, func(batch []containerlog.LogLine) {
					if ctx.Err() == nil {
						win.Update(func() {
							if ctx.Err() == nil {
								got(batch)
							}
						})
					}
				})
				if ctx.Err() == nil {
					win.Update(func() {
						if ctx.Err() == nil {
							done(err)
						}
					})
				}
			})
			return cancel
		}
		a.OpenDockerShell = func(t docker.Target, id string, done func(error)) {
			env, terminal, hint := scanner.Terminal(), a.Terminal, locales.KubeShellCloseHint()
			go func() {
				ctx := context.Background()
				cmd, err := docker.ShellCommand(ctx, run.Exec{}, env, t, id)
				if err == nil {
					err = run.OpenTerminal(ctx, run.Exec{}, terminal, cmd.Args, cmd.Env, env.Get("PATH"), env.Get("KUBECONFIG"), hint, "DOCKER_CONTEXT=")
				}
				win.Update(func() { done(err) })
			}()
		}
		a.StartDockerExec = func(spec docker.ExecSpec, onData func([]byte), onExit func(error)) (termbuf.ExecHandle, error) {
			return docker.StartExec(context.Background(), spec, func(chunk []byte) {
				win.Update(func() { onData(chunk) })
			}, func(err error) {
				win.Update(func() { onExit(err) })
			})
		}

		a.OpenDockerLogin = func(argv []string, done func(error)) {
			env, terminal, hint := scanner.Terminal(), a.Terminal, locales.KubeShellCloseHint()
			go func() {
				err := run.OpenTerminal(context.Background(), run.Exec{}, terminal, argv, env, env.Get("PATH"), "", hint)
				win.Update(func() { done(err) })
			}()
		}

		a.OpenDBClient = func(argv []string, done func(error)) {
			env, terminal, hint := scanner.Terminal(), a.Terminal, locales.KubeShellCloseHint()
			go func() {
				err := run.OpenTerminal(context.Background(), run.Exec{}, terminal, argv, env, env.Get("PATH"), "", hint)
				win.Update(func() { done(err) })
			}()
		}

		a.PingDatabase = func(kind, host, port string, done func(time.Duration, error)) {
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
				defer cancel()
				lat, err := detect.PingDatabase(ctx, kind, host, port)
				win.Update(func() { done(lat, err) })
			}()
		}

		a.CheckSSHHost = func(alias string, done func(detect.SSHHostCheck)) {
			env := scanner.Terminal()
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), detect.SSHCheckTimeout+2*time.Second)
				defer cancel()
				res := detect.CheckSSHHost(ctx, run.Exec{}, alias, env)
				win.Update(func() { done(res) })
			}()
		}

		a.ProbeMobileDevices = func(m inventory.MobileState, done func(detect.MobileDevicesResult)) {
			env := scanner.Terminal()
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
				defer cancel()
				res := detect.ProbeMobileDevices(ctx, run.Exec{}, env, m)
				win.Update(func() { done(res) })
			}()
		}

		a.ControlMobileDevice = func(kind, action, id, serial, sdkRoot string, done func(error)) {
			env := scanner.Terminal()
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
				defer cancel()
				var err error
				switch kind + ":" + action {
				case "ios-sim:start":
					err = ops.StartSimulator(ctx, run.Exec{}, env, id)
				case "ios-sim:stop":
					err = ops.StopSimulator(ctx, run.Exec{}, env, id)
				case "android-avd:start":
					err = ops.StartAVD(env, sdkRoot, id)
				case "android-avd:stop":
					err = ops.StopAVD(ctx, run.Exec{}, env, sdkRoot, serial)
				default:
					err = ops.ErrNoFix
				}
				win.Update(func() { done(err) })
			}()
		}

		a.RunFlutterDoctor = func(flutterBin string, done func(detect.FlutterDoctorResult)) {
			env := scanner.Terminal()
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), 65*time.Second)
				defer cancel()
				res := detect.RunFlutterDoctor(ctx, run.Exec{}, env, flutterBin)
				win.Update(func() { done(res) })
			}()
		}

		a.SecretTimer = func(delay time.Duration, done func()) func() {
			timer := time.AfterFunc(delay, func() { win.Update(done) })
			return func() { timer.Stop() }
		}
		a.ReadSecretValue = func(t kube.Target, secret kube.Secret, key string, done func([]byte, error)) func() {
			env := scanner.Terminal()
			t.API = api
			ctx, cancel := context.WithCancel(context.Background())
			go func() {
				value, err := kube.ReadSecretValue(ctx, run.Exec{}, env, t, secret, key)
				if ctx.Err() != nil {
					clear(value)
					return
				}
				win.Update(func() {
					if ctx.Err() != nil {
						clear(value)
						return
					}
					done(value, err)
				})
			}()
			return cancel
		}
		a.ReadConfigMapData = func(t kube.Target, namespace, name string, done func(map[string]string, error)) func() {
			env := scanner.Terminal()
			t.API = api
			ctx, cancel := context.WithCancel(context.Background())
			go func() {
				data, err := kube.ReadConfigMapData(ctx, run.Exec{}, env, t, namespace, name)
				if ctx.Err() != nil {
					return
				}
				win.Update(func() {
					if ctx.Err() != nil {
						return
					}
					done(data, err)
				})
			}()
			return cancel
		}
		a.StreamLogs = func(l kube.Logs, got func([]kube.LogLine), done func(error)) func() {
			env := scanner.Terminal()
			ctx, cancel := context.WithCancel(context.Background())
			go func() {
				err := kube.Stream(ctx, run.Lines, env, l, func(lines []kube.LogLine) {
					if ctx.Err() != nil {
						return
					}
					win.Update(func() {
						if ctx.Err() == nil {
							got(lines)
						}
					})
				})
				if ctx.Err() == nil {
					win.Update(func() {
						if ctx.Err() == nil {
							done(err)
						}
					})
				}
			}()
			return cancel
		}
		a.Terminals, a.EditorApps = run.Terminals(), run.EditorApps()
		a.OpenInEditor = func(app, command, path string, done func(error)) {
			env := scanner.Terminal()
			go func() {
				err := run.OpenWith(context.Background(), run.Exec{}, app, command, path, env)
				win.Update(func() { done(err) })
			}()
		}
		a.OpenTerminal = func(done func(error)) {
			env := scanner.Terminal()
			terminal := a.Terminal
			go func() {
				err := run.OpenTerminal(context.Background(), run.Exec{}, terminal, run.DefaultShellArgs(env), env, env.Get("PATH"), env.Get("KUBECONFIG"), "")
				win.Update(func() { done(err) })
			}()
		}
		a.OpenTerminalInDir = func(dir string, done func(error)) {
			env := scanner.Terminal()
			terminal := a.Terminal
			go func() {
				err := run.OpenTerminalInDir(context.Background(), run.Exec{}, terminal, dir, run.DefaultShellArgs(env), env, env.Get("PATH"), env.Get("KUBECONFIG"), "")
				win.Update(func() { done(err) })
			}()
		}
		a.RunScriptInTerminal = func(dir string, argv []string, done func(error)) {
			env := scanner.Terminal()
			terminal := a.Terminal
			closeHint := locales.KubeShellCloseHint()
			args := slices.Clone(argv)
			go func() {
				err := run.OpenTerminalInDir(context.Background(), run.Exec{}, terminal, dir, args, env, env.Get("PATH"), env.Get("KUBECONFIG"), closeHint)
				win.Update(func() { done(err) })
			}()
		}
		a.ListProjectGitBranches = func(dir string, done func(projects.GitBranchList, error)) {
			env := slices.Clone(scanner.Terminal())
			go func() {
				res, err := projects.ListGitBranches(context.Background(), run.Exec{}, env, dir)
				win.Update(func() { done(res, err) })
			}()
		}
		a.RunProjectGit = func(req ops.GitOpRequest, done func(ops.GitOpResult)) {
			env := slices.Clone(scanner.Terminal())
			go func() {
				gitBin := projects.GitBinary(env)
				res := ops.RunProjectGit(context.Background(), run.Exec{}, env, gitBin, req)
				var refreshed *projects.Project
				if res.OK {
					p := projects.ReadWithEnv(req.Dir, env)
					refreshed = &p
				}
				win.Update(func() {
					if refreshed != nil {
						list.update(*refreshed)
					}
					done(res)
				})
			}()
		}
		a.OpenKubeShell = func(s kube.Shell, done func(error)) {
			env := scanner.Terminal()
			closeHint := locales.KubeShellCloseHint()
			terminal := a.Terminal
			go func() {
				err := run.OpenTerminal(context.Background(), run.Exec{}, terminal, s.Args(), env, env.Get("PATH"), env.Get("KUBECONFIG"), closeHint)
				win.Update(func() { done(err) })
			}()
		}
		a.StartKubeExec = func(spec kube.ExecSpec, onData func([]byte), onExit func(error)) (kube.ExecHandle, error) {
			env := scanner.Terminal()
			return kube.StartExec(context.Background(), api, env, spec, func(chunk []byte) {
				win.Update(func() { onData(chunk) })
			}, func(err error) {
				win.Update(func() { onExit(err) })
			})
		}
		a.ListCustomDefinitions = func(t kube.Target, done func(*kube.CustomDefinitions)) func() {
			env := scanner.Terminal()
			t.API = api
			ctx, cancel := context.WithCancel(context.Background())
			go func() {
				defs := kube.ListCustomDefinitions(ctx, run.Exec{}, env, t)
				if ctx.Err() == nil {
					win.Update(func() { done(defs) })
				}
			}()
			return cancel
		}
		a.ProbeCustomPresence = func(t kube.Target, defs []kube.CustomDefinition, done func(map[string]bool)) func() {
			env := scanner.Terminal()
			t.API = api
			ctx, cancel := context.WithCancel(context.Background())
			go func() {
				present := kube.ProbeCustomPresence(ctx, env, t, defs)
				if ctx.Err() == nil {
					win.Update(func() { done(present) })
				}
			}()
			return cancel
		}
		a.ReadHelmHistory = func(t kube.HelmTarget, done func([]kube.HelmRevision, error)) func() {
			env := scanner.Terminal()
			ctx, cancel := context.WithCancel(context.Background())
			go func() {
				history, err := kube.HelmHistory(ctx, run.Exec{}, env, t, "")
				if ctx.Err() == nil {
					win.Update(func() { done(history, err) })
				}
			}()
			return cancel
		}
		a.ReadHelmContent = func(t kube.HelmTarget, revision int, manifest bool, done func(string, error)) func() {
			env := scanner.Terminal()
			ctx, cancel := context.WithCancel(context.Background())
			go func() {
				text, err := kube.HelmContent(ctx, run.Exec{}, env, t, "", revision, manifest)
				if ctx.Err() == nil {
					win.Update(func() { done(text, err) })
				}
			}()
			return cancel
		}
		a.ReadResourceYAML = func(t kube.Target, resource kube.Resource, done func(string, error)) func() {
			env := scanner.Terminal()
			t.API = api
			ctx, cancel := context.WithCancel(context.Background())
			go func() {
				yaml, err := kube.ReadResourceYAML(ctx, run.Exec{}, env, t, resource)
				if ctx.Err() == nil {
					win.Update(func() { done(yaml, err) })
				}
			}()
			return cancel
		}
		a.CheckForwardPort = func(port int, done func(int, error)) {
			go func() {
				suggestion, err := ops.CheckForwardPort(port)
				win.Update(func() { done(suggestion, err) })
			}()
		}
		a.RunForward = func(f ops.Forward, ready func(kube.ForwardPod), done func(error)) func() {
			env := scanner.Terminal()
			ctx, cancel := context.WithCancel(forwardCtx)
			forwards.Go(func() {
				defer cancel()
				err := ops.RunForwardWithLogs(ctx, run.Exec{}, run.Lines, env, f, func(pod kube.ForwardPod) {
					win.Update(func() {
						ready(pod)
						if tray != nil {
							tray.invalidatePopover()
						}
					})
				}, func(line string) {
					if forwardCtx.Err() == nil {
						win.Update(func() { a.AppendForwardLog(f.Local, line) })
					}
				})
				if forwardCtx.Err() == nil {
					win.Update(func() {
						done(err)
						if tray != nil {
							tray.invalidatePopover()
						}
					})
				}
			})
			return cancel
		}
		a.RunScript = func(spec ops.ScriptSpec, onStart func(pid int), onLines func([]containerlog.LogLine), done func(error)) func() {
			env := slices.Clone(scanner.Terminal())
			ctx, cancel := context.WithCancel(scriptCtx)
			scriptsWG.Go(func() {
				defer cancel()
				err := ops.RunScript(ctx, run.CombinedLines, env, spec, func(pid int) {
					if scriptCtx.Err() == nil {
						win.Update(func() {
							onStart(pid)
							if tray != nil {
								tray.invalidatePopover()
							}
						})
					}
				}, func(lines []containerlog.LogLine) {
					if scriptCtx.Err() == nil {
						win.Update(func() { onLines(lines) })
					}
				})
				if scriptCtx.Err() == nil {
					win.Update(func() {
						done(err)
						if tray != nil {
							tray.invalidatePopover()
						}
					})
				}
			})
			return cancel
		}
		a.ListNamespaces = func(t kube.Target, done func([]string, error)) func() {
			env := scanner.Terminal()
			t.API = api
			ctx, cancel := context.WithCancel(context.Background())
			go func() {
				names, err := kube.Namespaces(ctx, run.Exec{}, env, t)
				if ctx.Err() != nil {
					return
				}
				win.Update(func() {
					if ctx.Err() == nil {
						done(names, err)
					}
				})
			}()
			return cancel
		}
		a.SaveSet = func(data []byte, done func(string, error)) { saveSet(win, data, done) }
		a.SaveLogs = func(name, text string, done func(string, error)) { saveLogs(win, name, text, done) }
		a.OpenSet = func(done func(string, []byte, error)) { openSet(win, done) }
		a.PickManifest = func(dir string, folder bool, done func(string, error)) { pickManifest(win, dir, folder, done) }
		a.OpenFolder = func(path string, done func(error)) {
			go func() {
				var err error
				if _, statErr := os.Stat(path); statErr != nil {
					err = statErr
				} else {
					err = mygo.Shell.OpenPath(path)
				}
				win.Update(func() { done(err) })
			}()
		}
		a.PickPath = func(title string, directory bool, done func(string, error)) {
			go func() {
				paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: win, Title: title, Directory: directory})
				var chosen string
				if len(paths) > 0 {
					chosen = paths[0]
				}
				win.Update(func() { done(chosen, err) })
			}()
		}
		// Operations run one at a time in the background, as the user's
		// own commands would in the terminal, and append all their output
		// to the operations log.
		if logs, err := mygo.App.Path(mygo.PathLogs); err != nil {
			log.Print(err)
		} else {
			a.LogsDir = logs
			a.JournalPath = filepath.Join(logs, "operations.log")
		}
		a.DetectTool = func(ctx context.Context, tool string) (inventory.ToolState, error) {
			st, err := scanner.Detect(ctx, tool)
			if err == nil && st.Tool != "" {
				win.Update(func() {
					a.ApplyToolState(st)
					if tray != nil && (st.Tool == "docker" || st.Tool == "cli" || st.Tool == "databases") {
						tray.refresh()
						if st.Tool == "docker" {
							tray.refreshContainers()
						}
					}
				})
			}
			return st, err
		}
		a.CountDocker = func(ctx context.Context, env sysenv.Env, s *inventory.Snapshot) ([]inventory.DockerUsage, error) {
			return disk.Docker(ctx, run.Exec{}, env, s)
		}
		a.DetectAgent = scanner.Agent
		a.BuildPlan = func(build func(sysenv.Env, ops.Terminal) (ops.Plan, error), done func(ops.Plan, error)) {
			env := scanner.Terminal()
			go func() {
				terminal := func(ctx context.Context) (sysenv.Env, error) { return sysenv.Terminal(ctx, run.Exec{}) }
				p, err := build(env, terminal)
				win.Update(func() { done(p, err) })
			}()
		}
		a.PlanPath = func(entries []inventory.PathEntry, dirs []string, done func(ops.Plan, error)) {
			env := scanner.Terminal()
			go func() {
				terminal := func(ctx context.Context) (sysenv.Env, error) { return sysenv.Terminal(ctx, run.Exec{}) }
				p, err := ops.PathPlan(entries, dirs, env, terminal)
				win.Update(func() { done(p, err) })
			}()
		}
		a.RunPlan = func(p ops.Plan, update func(ops.State)) func() {
			if p.Env == nil {
				p.Env = slices.Clone(scanner.Terminal())
			}
			ctx, cancel := context.WithCancel(context.Background())
			journalPath := a.JournalPath
			go func() {
				defer cancel()
				journal := io.Discard
				if journalPath != "" {
					f, err := os.OpenFile(journalPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
					if err != nil {
						log.Print(err)
					} else {
						defer func() { _ = f.Close() }()
						journal = f
					}
				}
				ops.Execute(ctx, run.Exec{}, p, journal, func(s ops.State) {
					win.Update(func() {
						update(s)
						if tray != nil {
							tray.invalidatePopover()
						}
					})
				})
			}()
			return cancel
		}
		refreshDocker := func() {
			scanner.Refresh([]string{"docker", "databases"}, func(states []inventory.ToolState) {
				win.Update(func() {
					if a.Snapshot == nil {
						return
					}
					for _, st := range states {
						a.ApplyToolState(st)
					}
					list.watch.Docker(a.Snapshot, scanner.Terminal())
					if tray != nil {
						tray.refresh()
						tray.refreshContainers()
					}
				})
			})
		}
		a.RefreshDocker = refreshDocker
		refreshKubeConfig := func() {
			env := slices.Clone(scanner.Terminal())
			if len(env) == 0 {
				env = sysenv.GUI()
			}
			go func() {
				ks := detect.ReadKubeConfig(env)
				win.Update(func() {
					a.ApplyKubeConfig(ks)
					if tray != nil {
						tray.refresh()
					}
				})
			}()
		}
		a.RefreshKubeConfig = refreshKubeConfig
		a.RefreshCloudContexts = func() {
			env := slices.Clone(scanner.Terminal())
			if len(env) == 0 {
				env = sysenv.GUI()
			}
			go func() {
				cloud := detect.ReadCloudContexts(env)
				win.Update(func() {
					a.ApplyCloudContexts(cloud)
				})
			}()
		}
		a.RefreshAI = func() {
			env := slices.Clone(scanner.Terminal())
			if len(env) == 0 {
				env = sysenv.GUI()
			}
			go func() {
				skills := ai.Skills(env)
				mcp, mcpErrs := ai.MCP(env)
				win.Update(func() {
					a.ApplyAIState(skills, mcp, mcpErrs)
				})
			}()
		}
		// Project files and the shells' startup files are followed: a
		// change reads that project again, or scans again. Kubeconfig edits
		// refresh only kube contexts, and Docker container events check
		// Docker and the databases again.
		list.watch = &watch.Service{
			Start: func(ctx context.Context, path string) (watch.Watcher, error) {
				return mygo.WatchFiles(ctx, path, mygo.FileWatchOptions{Debounce: 300 * time.Millisecond})
			},
			Project:    func(p projects.Project) { win.Update(func() { list.update(p) }) },
			Shell:      func() { win.Update(a.Scan) },
			KubeConfig: refreshKubeConfig,
			Lines:      run.Lines,
			Containers: refreshDocker,
			Err:        func(err error) { log.Print(err) },
			Env:        scanner.Terminal,
		}
		list.env = scanner.Terminal
		list.watch.StartupFiles(detect.StartupFiles(sysenv.GUI(), a.Home))
		list.watch.KubeConfigFiles(detect.KubeConfigFiles(scanner.Terminal(), a.Home))
		list.read()
		cache, err := mygo.App.Path(mygo.PathCache)
		if err != nil {
			log.Print(err)
		}
		tray = newTrayController(win, a, scanner.Terminal, func() {
			quitting = true
			mygo.App.Quit()
		})
		tray.sync(a.TrayEnabled)
		var fetchPackages func(force bool)
		// Disk space is counted after each scan, apart from it: a walk of
		// big caches takes long. Each result replaces the previous count.
		var cancelSizes context.CancelFunc
		countSizes := func(s *inventory.Snapshot) {
			if cancelSizes != nil {
				cancelSizes()
			}
			ctx, cancel := context.WithCancel(context.Background())
			cancelSizes = cancel
			var prevDocker []inventory.DockerUsage
			if a.Sizes != nil && len(a.Sizes.Docker) > 0 {
				prevDocker = slices.Clone(a.Sizes.Docker)
			}
			a.Counting = true
			a.DockerCounting = true
			env := slices.Clone(scanner.Terminal())
			var installs []string
			projectDirs := make([]string, 0, len(a.Projects))
			seenProj := map[string]bool{}
			for _, p := range a.Projects {
				if p.Dir != "" && !seenProj[p.Dir] {
					seenProj[p.Dir] = true
					projectDirs = append(projectDirs, p.Dir)
				}
				for _, name := range p.Installs {
					installs = append(installs, filepath.Join(p.Dir, name))
				}
			}
			for _, dir := range list.dirs() {
				if dir != "" && !seenProj[dir] {
					seenProj[dir] = true
					projectDirs = append(projectDirs, dir)
				}
			}
			exclude := slices.Clone(a.CleanupExclude)
			includeProtected := a.IncludeProtectedFolders
			go func() {
				sizes, err := disk.CountWithOptions(ctx, run.Exec{}, env, s, installs, disk.CountOptions{
					Exclude:                 exclude,
					Projects:                projectDirs,
					IncludeProtectedFolders: includeProtected,
				}, func(next inventory.Sizes) {
					win.Update(func() {
						if ctx.Err() != nil {
							return
						}
						if len(next.Docker) > 0 || next.DockerErr != "" {
							a.DockerCounting = false
						} else if a.DockerCounting && len(prevDocker) > 0 {
							next.Docker = slices.Clone(prevDocker)
						}
						a.Sizes = &next
					})
				})
				if err != nil {
					win.Update(func() {
						if ctx.Err() == nil {
							a.Counting = false
							a.DockerCounting = false
							log.Print(err)
						}
					})
					return
				}
				// Saved before the view gets them: the next count adds to
				// the map the view has.
				if cache != "" {
					if err := store.SaveSizes(cache, sizes); err != nil {
						log.Print(err)
					}
				}
				win.Update(func() {
					if ctx.Err() == nil {
						a.Sizes, a.Counting, a.DockerCounting = &sizes, false, false
					}
				})
				releaseMemory()
			}()
		}
		var installedAgentsMu sync.RWMutex
		installedAgents := map[aiquota.ProviderID]bool{}
		updateInstalledAgents := func(s *inventory.Snapshot) {
			if s == nil {
				return
			}
			m := make(map[aiquota.ProviderID]bool, len(s.Agents))
			for _, ag := range s.Agents {
				if ag.Found() {
					m[aiquota.ProviderID(ag.ID)] = true
				}
			}
			installedAgentsMu.Lock()
			installedAgents = m
			installedAgentsMu.Unlock()
		}
		var lastFullSnapshot *inventory.Snapshot
		budgetNotified := map[string]bool{}
		checkUsageBudgetNotifications := func() {
			if !a.UsageBudgetNotify || !mygo.NotificationsSupported() {
				return
			}
			now := time.Now()
			todayUSD, monthUSD := a.UsageBudgetSpend(now)
			notify := func(id, title, spent, limit string) {
				if budgetNotified[id] {
					return
				}
				budgetNotified[id] = true
				body := locales.UsageBudgetNotifyBody(spent, limit)
				go func() {
					n := mygo.NewNotification(mygo.NotificationOptions{
						ID:    id,
						Title: title,
						Body:  body,
						Group: "hearth-usage",
					})
					if err := n.Show(); err != nil {
						log.Printf("usage budget notification: %v", err)
					}
				}()
			}
			if a.UsageBudgetDailyUSD > 0 && todayUSD >= a.UsageBudgetDailyUSD {
				id := "hearth-usage:daily:" + now.Format(time.DateOnly)
				notify(id, locales.UsageBudgetNotifyDailyTitle(), fmt.Sprintf("$%.2f", todayUSD), fmt.Sprintf("$%.2f", a.UsageBudgetDailyUSD))
			}
			if a.UsageBudgetMonthlyUSD > 0 && monthUSD >= a.UsageBudgetMonthlyUSD {
				id := "hearth-usage:monthly:" + now.Format("2006-01")
				notify(id, locales.UsageBudgetNotifyMonthlyTitle(), fmt.Sprintf("$%.2f", monthUSD), fmt.Sprintf("$%.2f", a.UsageBudgetMonthlyUSD))
			}
		}
		scanned := func(s inventory.Snapshot) {
			win.Update(func() {
				// What changed since the full scan before goes in the history;
				// compare against lastFullSnapshot so targeted in-memory patches
				// do not swallow entries from History.
				base := lastFullSnapshot
				if base == nil {
					base = a.Snapshot
				}
				pkgmgr.MergeStale(base, &s)
				if changes := history.Diff(base, &s, a.Sizes); len(changes) > 0 {
					a.History = history.Add(a.History, history.Entry{Taken: s.Taken, Changes: changes})
					if cache != "" {
						entries := slices.Clone(a.History)
						go func() {
							if err := store.SaveHistory(cache, entries); err != nil {
								log.Print(err)
							}
						}()
					}
				}
				a.Snapshot, a.Scanning = &s, false
				lastFullSnapshot = &s
				updateInstalledAgents(&s)
				checkUsageBudgetNotifications()
				a.ClearCloudAuth()
				a.RefreshRadarNow()
				if tray != nil {
					tray.refresh()
					tray.refreshContainers()
				}
				if fetchPackages != nil {
					fetchPackages(false)
				}
				countSizes(&s)
				list.watch.StartupFiles(detect.StartupFiles(scanner.Terminal(), a.Home))
				list.watch.KubeConfigFiles(detect.KubeConfigFiles(scanner.Terminal(), a.Home))
				list.watch.Docker(&s, scanner.Terminal())
				if len(list.dirs()) > 0 {
					list.read()
				}
			})
			if cache != "" {
				go func() {
					if err := store.SaveSnapshot(cache, s); err != nil {
						log.Print(err)
					}
					releaseMemory()
				}()
			} else {
				releaseMemory()
			}
		}
		// The version lists, kept a day, come again with every scan.
		lists := &versions.Cache{Dir: filepath.Join(cache, "versions")}
		skillCache.Dir = filepath.Join(cache, "skillcatalog")
		usageCache := filepath.Join(cache, "usage-cache.json")
		if cache == "" {
			lists.Dir = filepath.Join(os.TempDir(), "hearth-versions")
			skillCache.Dir = filepath.Join(os.TempDir(), "hearth-skillcatalog")
			usageCache = filepath.Join(os.TempDir(), "hearth-usage-cache.json")
		}
		scanner.UsageCache = usageCache
		a.RereadPackages = func(ctx context.Context, m inventory.PackageManager) (inventory.PackageManager, error) {
			env := scanner.Terminal()
			if err := pkgmgr.Forget(lists, env, m); err != nil {
				log.Print(err)
			}
			after, err := pkgmgr.Reread(ctx, run.Exec{}, env, m)
			if err == nil {
				win.Update(func() {
					a.ApplyPackageManager(after)
				})
			}
			return after, err
		}
		a.SearchPackages = func(m inventory.PackageManager, query, kind string, done func([]pkgmgr.SearchResult, error)) func() {
			ctx, cancel := context.WithTimeout(catalogCtx, 35*time.Second)
			env := scanner.Terminal()
			go func() {
				defer cancel()
				results, err := pkgmgr.Search(ctx, run.Exec{}, env, m, query, kind)
				if errors.Is(ctx.Err(), context.Canceled) {
					return
				}
				win.Update(func() { done(results, err) })
			}()
			return cancel
		}
		a.LoadPackageIcons = func(reqs []hearthui.PackageIconRequest, onBatch func(map[string]ui.ImageSource)) func() {
			ctx, cancel := context.WithCancel(catalogCtx)
			go func() {
				defer cancel()
				type iconResult struct {
					key string
					src ui.ImageSource
				}
				workers := min(4, len(reqs))
				jobs := make(chan hearthui.PackageIconRequest, len(reqs))
				for _, r := range reqs {
					jobs <- r
				}
				close(jobs)
				results := make(chan iconResult, len(reqs))
				var wg sync.WaitGroup
				for range workers {
					wg.Go(func() {
						for req := range jobs {
							if ctx.Err() != nil {
								return
							}
							var src ui.ImageSource
							if data, isSVG, ok := pkgmgr.ReadPackageIcon(req.Manager, req.Pkg); ok {
								if isSVG {
									if svg, err := ui.ParseSVG(data); err == nil {
										src = svg
									}
								} else if bmp, err := ui.DecodeBitmapScaled(data, 64); err == nil {
									src = bmp
								}
							}
							select {
							case results <- iconResult{key: req.Key, src: src}:
							case <-ctx.Done():
								return
							}
						}
					})
				}
				go func() {
					wg.Wait()
					close(results)
				}()
				const batchSize = 6
				batch := make(map[string]ui.ImageSource, batchSize)
				flush := func() {
					if len(batch) == 0 || ctx.Err() != nil {
						return
					}
					send := batch
					batch = make(map[string]ui.ImageSource, batchSize)
					win.Update(func() { onBatch(send) })
				}
				for {
					select {
					case <-ctx.Done():
						return
					case res, ok := <-results:
						if !ok {
							flush()
							return
						}
						batch[res.key] = res.src
						if len(batch) >= batchSize {
							flush()
						}
					}
				}
			}()
			return cancel
		}
		var cancelVersions context.CancelFunc
		var cancelPackages context.CancelFunc
		fetchPackages = func(force bool) {
			if cancelPackages != nil {
				cancelPackages()
			}
			ctx, cancel := context.WithCancel(context.Background())
			cancelPackages = cancel
			if force {
				ctx = versions.WithForce(ctx)
			}
			lists.SetOffline(!a.VersionLists)
			// The last check's results stay until the new one's come: the
			// packages and what they hold do not drop out meanwhile.
			if a.PackageUpdates == nil {
				a.PackageUpdates = map[string]inventory.PackageManager{}
			}
			a.PackageChecks = map[string]bool{}
			fetchMise(ctx, win, lists, a, scanner.Terminal())
			fetchAgents(ctx, win, lists, a)
			if a.Snapshot == nil {
				return
			}
			st, ok := a.Snapshot.Tool("packages")
			if !ok {
				return
			}
			managers := slices.Clone(st.PackageManagers)
			env := slices.Clone(scanner.Terminal())
			for _, m := range managers {
				if !pkgmgr.HasNetworkQuery(m.ID) {
					continue
				}
				a.PackageChecks[m.Path] = true
				mgr := m
				go func() {
					if ctx.Err() != nil {
						return
					}
					queryCtx, stop := context.WithTimeout(ctx, 2*time.Minute)
					result := pkgmgr.Network(queryCtx, lists, run.Exec{}, env, mgr)
					stop()
					win.Update(func() {
						if ctx.Err() != nil {
							return
						}
						a.PackageUpdates[mgr.Path] = result
						delete(a.PackageChecks, mgr.Path)
					})
				}()
			}
		}
		fetchVersions := func(force bool) {
			if cancelVersions != nil {
				cancelVersions()
			}
			ctx, cancel := context.WithCancel(context.Background())
			cancelVersions = cancel
			if force {
				ctx = versions.WithForce(ctx)
			}
			lists.SetOffline(!a.VersionLists)
			a.VersionChecks = map[string]bool{}
			fetchList(ctx, win, lists, a.VersionChecks, "node", versions.FetchNode, &a.NodeVersions, &a.NodeVersionsErr)
			fetchList(ctx, win, lists, a.VersionChecks, "js", versions.FetchJSManagers, &a.JSVersions, &a.JSVersionsErr)
			fetchList(ctx, win, lists, a.VersionChecks, "bun", versions.FetchBun, &a.BunLatest, &a.BunLatestErr)
			fetchList(ctx, win, lists, a.VersionChecks, "go", versions.FetchGo, &a.GoVersions, &a.GoVersionsErr)
			fetchList(ctx, win, lists, a.VersionChecks, "python", versions.FetchPython, &a.PythonVersions, &a.PythonVersionsErr)
			fetchList(ctx, win, lists, a.VersionChecks, "php", versions.FetchPHP, &a.PHPVersions, &a.PHPVersionsErr)
			fetchList(ctx, win, lists, a.VersionChecks, "rust", versions.FetchRust, &a.RustVersions, &a.RustVersionsErr)
			fetchList(ctx, win, lists, a.VersionChecks, "dotnet", versions.FetchDotnet, &a.DotnetVersions, &a.DotnetVersionsErr)
			fetchList(ctx, win, lists, a.VersionChecks, "ruby", versions.FetchRuby, &a.RubyVersions, &a.RubyVersionsErr)
			fetchList(ctx, win, lists, a.VersionChecks, "java", versions.FetchJava, &a.JavaVersions, &a.JavaVersionsErr)
		}
		a.CheckUpdates = func() {
			if !a.VersionLists || a.Snapshot == nil {
				return
			}
			fetchVersions(true)
			fetchPackages(true)
		}
		a.RetryPackages = func() {
			if a.Snapshot == nil || a.Scanning {
				return
			}
			if a.PackageChecks == nil {
				a.PackageChecks = map[string]bool{}
			}
			var paths []string
			if st, ok := a.Snapshot.Tool("packages"); ok {
				for _, m := range st.PackageManagers {
					a.PackageChecks[m.Path] = true
					paths = append(paths, m.Path)
				}
			}
			scanner.Refresh([]string{"packages"}, func(states []inventory.ToolState) {
				win.Update(func() {
					for _, p := range paths {
						delete(a.PackageChecks, p)
					}
					if a.Snapshot == nil || len(states) == 0 {
						return
					}
					next := *a.Snapshot
					next.Tools = slices.Clone(a.Snapshot.Tools)
					for _, st := range states {
						if i := slices.IndexFunc(next.Tools, func(t inventory.ToolState) bool { return t.Tool == st.Tool }); i >= 0 {
							next.Tools[i] = st
						} else {
							next.Tools = append(next.Tools, st)
						}
					}
					pkgmgr.MergeStale(a.Snapshot, &next)
					a.Snapshot = &next
					if fetchPackages != nil {
						fetchPackages(false)
					}
					if cache != "" {
						snap := next
						go func() {
							if err := store.SaveSnapshot(cache, snap); err != nil {
								log.Print(err)
							}
						}()
					}
				})
			})
		}
		a.RecountSizes = func() {
			if a.Snapshot != nil && !a.Counting {
				countSizes(a.Snapshot)
			}
		}
		var cancelPorts context.CancelFunc
		var portsSeq int
		a.RefreshPorts = func(done func(detect.PortsSnapshot)) {
			if cancelPorts != nil {
				cancelPorts()
			}
			portsSeq++
			seq := portsSeq
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			cancelPorts = cancel
			env := scanner.Terminal()
			snap := a.Snapshot
			go func() {
				defer cancel()
				res := detect.RefreshPorts(ctx, run.Exec{}, env, snap)
				if ctx.Err() != nil {
					win.Update(func() {
						if seq == portsSeq {
							a.ClearPortsRefreshing()
							if tray != nil {
								tray.refresh()
							}
						}
					})
					return
				}
				win.Update(func() {
					done(res)
					if tray != nil {
						tray.refresh()
					}
				})
			}()
		}
		var cancelRadar context.CancelFunc
		var radarSeq int
		a.RefreshRadar = func(done func([]inventory.ActiveAgentSession)) {
			if cancelRadar != nil {
				cancelRadar()
			}
			radarSeq++
			seq := radarSeq
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			cancelRadar = cancel
			env := scanner.Terminal()
			home := a.Home
			var recent []inventory.AgentSession
			if a.Snapshot != nil {
				recent = slices.Clone(a.Snapshot.Sessions)
			}
			go func() {
				defer cancel()
				sessions, hooks := radar.refresh(ctx, run.Exec{}, env, home, recent)
				if ctx.Err() != nil {
					win.Update(func() {
						if seq == radarSeq {
							a.ClearRadarRefreshing()
						}
					})
					return
				}
				win.Update(func() {
					a.RadarHooksInstalled = hooks
					done(sessions)
				})
			}()
		}
		// Lightweight live polling runs only while the Tray Popover is open or
		// the main window is visible on Ports, Agents, or a project's Services tab.
		go func() {
			ticker := time.NewTicker(3 * time.Second)
			defer ticker.Stop()
			for {
				select {
				case <-livePollCtx.Done():
					return
				case <-ticker.C:
					mygo.RunOnMain(func() {
						if livePollCtx.Err() != nil {
							return
						}
						if tray != nil && tray.isPopoverOpen() {
							tray.refreshAllLive(false)
							return
						}
						if win.IsVisible() && a.NeedsLivePoll() {
							a.RefreshPortsNow()
							a.RefreshRadarNow()
						}
					})
				}
			}
		}()
		quotaMonitor := aiquota.NewMonitor(list.dir, func() aiquota.FetchEnv {
			installedAgentsMu.RLock()
			inst := maps.Clone(installedAgents)
			installedAgentsMu.RUnlock()
			return aiquota.FetchEnv{
				Home:      a.Home,
				Env:       slices.Clone(scanner.Terminal()),
				Runner:    run.Exec{},
				Installed: inst,
			}
		}, func(snap aiquota.Snapshot, events []aiquota.AlertEvent) {
			if quotaCtx.Err() != nil {
				return
			}
			win.Update(func() {
				if quotaCtx.Err() != nil {
					return
				}
				s := snap
				a.Quotas = &s
				a.QuotasRefreshing = false
				if tray != nil {
					tray.refresh()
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
			if quotaCtx.Err() != nil {
				return
			}
			win.Update(func() {
				if quotaCtx.Err() != nil {
					return
				}
				s := snap
				a.Quotas = &s
				if tray != nil {
					tray.refresh()
				}
			})
		}
		if cachedQuotas := quotaMonitor.Snapshot(); !cachedQuotas.CheckedAt.IsZero() {
			a.Quotas = &cachedQuotas
		}
		runQuotaPoll := func(mode aiquota.PollMode) {
			if quotaCtx.Err() != nil || a.QuotasRefreshing {
				return
			}
			if mode == aiquota.PollActive {
				a.QuotasRefreshing = true
				if tray != nil {
					tray.invalidatePopover()
				}
			}
			quotasWG.Go(func() {
				ctx, cancel := context.WithTimeout(quotaCtx, 25*time.Second)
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
		quotasWG.Go(func() {
			initial := time.NewTimer(2 * time.Second)
			defer initial.Stop()
			select {
			case <-quotaCtx.Done():
				return
			case <-initial.C:
				mygo.RunOnMain(func() {
					if quotaCtx.Err() != nil {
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
				case <-quotaCtx.Done():
					return
				case <-ticker.C:
					mygo.RunOnMain(func() {
						if quotaCtx.Err() != nil {
							return
						}
						active := (win.IsVisible() && a.ViewingQuotas()) || (tray != nil && tray.isPopoverOpen())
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
		resourcesSampler := sysmon.NewSampler(run.Exec{})
		var resourcesPendingProcs bool
		a.RefreshResources = func(includeProcesses bool) {
			if resourcesCtx.Err() != nil {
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
			resourcesWG.Go(func() {
				ctx, cancel := context.WithTimeout(resourcesCtx, 5*time.Second)
				defer cancel()
				snap := resourcesSampler.Sample(ctx, inv, projs, sysmon.SampleOptions{
					IncludeProcesses: includeProcesses,
				})
				if resourcesCtx.Err() != nil {
					return
				}
				win.Update(func() {
					if resourcesCtx.Err() != nil {
						return
					}
					a.ResourcesRefreshing = false
					s := snap
					if !includeProcesses && a.Resources != nil && len(a.Resources.Processes) > 0 {
						s.Processes = a.Resources.Processes
						s.DevStack = a.Resources.DevStack
					}
					a.Resources = &s
					if tray != nil {
						tray.invalidatePopover()
					}
					if resourcesPendingProcs && !includeProcesses {
						resourcesPendingProcs = false
						a.RefreshResources(true)
					}
				})
			})
		}
		// System Resources 2-second full polling runs while the Resources page is
		// visible and unpaused, or while the tray popover is open with Resources
		// enabled. When hidden, a lightweight CPU-counter-only sample runs every
		// 10s off the UI thread so 1h/12h history charts stay continuous at ~0% overhead.
		resourcesWG.Go(func() {
			resourcesSampler.SampleBackgroundCPU()
			ticker := time.NewTicker(2 * time.Second)
			defer ticker.Stop()
			var idleTicks int
			for {
				select {
				case <-resourcesCtx.Done():
					return
				case <-ticker.C:
					mygo.RunOnMain(func() {
						if resourcesCtx.Err() != nil {
							return
						}
						pageActive := win.IsVisible() && a.ViewingResources() && !a.ResourcesPaused
						overviewActive := win.IsVisible() && a.ViewingOverview()
						trayActive := tray != nil && tray.isPopoverOpen() && !a.IsTraySectionHidden("resources")
						if pageActive || trayActive {
							idleTicks = 0
							a.RefreshResources(pageActive)
							return
						}
						if overviewActive {
							idleTicks++
							if a.Resources == nil || idleTicks >= 3 {
								idleTicks = 0
								a.RefreshResources(false)
							}
							return
						}
						if a.ResourcesRefreshing {
							return
						}
						idleTicks++
						if idleTicks >= 5 {
							idleTicks = 0
							resourcesWG.Go(func() {
								if resourcesCtx.Err() == nil {
									resourcesSampler.SampleBackgroundCPU()
								}
							})
						}
					})
				}
			}
		})
		a.CachePath = lists.Dir
		a.ReadProcessDetail = func(pid int, done func(sysmon.ProcessDetail)) {
			if pid <= 0 {
				return
			}
			resourcesWG.Go(func() {
				ctx, cancel := context.WithTimeout(resourcesCtx, 3*time.Second)
				defer cancel()
				detail := sysmon.ReadProcessDetail(ctx, run.Exec{}, pid)
				if resourcesCtx.Err() != nil {
					return
				}
				win.Update(func() { done(detail) })
			})
		}
		a.RunBrewDoctor = func(bin string, done func(pkgmgr.BrewDoctorReport)) {
			env := scanner.Terminal()
			go func() {
				ctx, cancel := context.WithTimeout(resourcesCtx, run.PackageTimeout())
				defer cancel()
				rep := pkgmgr.RunBrewDoctor(ctx, run.Exec{}, bin, env)
				if resourcesCtx.Err() != nil {
					return
				}
				win.Update(func() { done(rep) })
			}()
		}
		a.LoadEnvVars = func(done func([]sysenv.InspectedEnvVar)) {
			term := scanner.Terminal()
			go func() {
				vars := sysenv.InspectVariables(term, sysenv.GUI())
				if resourcesCtx.Err() != nil {
					return
				}
				win.Update(func() { done(vars) })
			}()
		}
		a.ReadEnvVar = func(name string, done func(termVal, guiVal string)) {
			term := scanner.Terminal()
			go func() {
				tv, gv := sysenv.ReadEnvValue(term, sysenv.GUI(), name)
				if resourcesCtx.Err() != nil {
					return
				}
				win.Update(func() { done(tv, gv) })
			}()
		}
		var storageSeq int
		a.RefreshStorageUsage = func() {
			if a.StorageUsageLoading {
				return
			}
			a.StorageUsageLoading = true
			storageSeq++
			seq := storageSeq
			cacheDir, logsDir, backupsDir, dataDir := a.CachePath, a.LogsDir, a.SkillBackups, a.DataDir
			go func() {
				ctx, cancel := context.WithTimeout(resourcesCtx, 10*time.Second)
				defer cancel()
				usage := store.StorageUsage{
					CacheBytes:   store.DirSize(ctx, cacheDir),
					LogsBytes:    store.DirSize(ctx, logsDir),
					BackupsBytes: store.DirSize(ctx, backupsDir),
					DataBytes:    store.DirSize(ctx, dataDir),
				}
				if resourcesCtx.Err() != nil {
					return
				}
				win.Update(func() {
					if storageSeq != seq {
						return
					}
					a.StorageUsageLoading = false
					a.StorageUsage = &usage
				})
			}()
		}
		var registeredShortcut string
		applyGlobalShortcut := func(acc string) {
			if registeredShortcut != "" {
				mygo.GlobalShortcut.Unregister(registeredShortcut)
				registeredShortcut = ""
			}
			a.GlobalShortcutError = ""
			acc = strings.TrimSpace(acc)
			if acc == "" {
				return
			}
			err := mygo.GlobalShortcut.RegisterWith(acc, mygo.GlobalShortcutOptions{Description: "Toggle Hearth"}, func() {
				win.Update(func() {
					if win.IsVisible() && !win.IsMinimized() {
						win.Hide()
						syncDockIcon(a.TrayEnabled, a.ShowInDock, false)
					} else {
						showMainWindow()
					}
				})
			})
			if err != nil {
				a.GlobalShortcutError = err.Error()
				log.Printf("global shortcut %q: %v", acc, err)
				return
			}
			registeredShortcut = acc
		}
		var cancelAutoScan context.CancelFunc
		syncAutoScan := func(mins int) {
			if cancelAutoScan != nil {
				cancelAutoScan()
				cancelAutoScan = nil
			}
			if mins <= 0 {
				return
			}
			ctx, cancel := context.WithCancel(resourcesCtx)
			cancelAutoScan = cancel
			interval := time.Duration(mins) * time.Minute
			resourcesWG.Go(func() {
				ticker := time.NewTicker(interval)
				defer ticker.Stop()
				for {
					select {
					case <-ctx.Done():
						return
					case <-ticker.C:
						win.Update(func() {
							if !a.Scanning {
								a.Scan()
							}
						})
					}
				}
			})
		}
		applyGlobalShortcut(a.GlobalShortcut)
		syncAutoScan(a.AutoScanMinutes)
		win.OnClose(func(e *mygo.CloseEvent) {
			a.ClearSecretClipboard()
			if !quitting && a.TrayEnabled {
				e.PreventDefault()
				win.Hide()
				syncDockIcon(a.TrayEnabled, a.ShowInDock, false)
			}
		})
		win.OnClosed(func() {
			mygo.GlobalShortcut.UnregisterAll()
			if cancelAutoScan != nil {
				cancelAutoScan()
			}
			stopLivePoll()
			stopQuotas()
			stopResources()
			if tray != nil {
				tray.destroy()
			}
			a.StopAllScripts()
			stopScripts()
			a.CancelPreparation()
			a.StopCluster()
			a.StopDocker()
			stopForwards()
			stopCatalog()
			if cancelPorts != nil {
				cancelPorts()
			}
			if cancelRadar != nil {
				cancelRadar()
			}
			if cancelVersions != nil {
				cancelVersions()
			}
			if cancelPackages != nil {
				cancelPackages()
			}
			if cancelSizes != nil {
				cancelSizes()
			}
		})
		a.OnSettings = func() {
			onlineChanged := list.settings.VersionLists != a.VersionLists
			excludeChanged := !slices.Equal(list.settings.CleanupExclude, a.CleanupExclude)
			protectedChanged := list.settings.IncludeProtectedFolders != a.IncludeProtectedFolders
			autoScanChanged := list.settings.AutoScanMinutes != a.AutoScanMinutes
			timeoutsChanged := list.settings.CommandTimeoutSec != a.CommandTimeoutSec || list.settings.PackageTimeoutSec != a.PackageTimeoutSec
			shortcutChanged := list.settings.GlobalShortcut != a.GlobalShortcut
			if !a.TrayEnabled {
				a.ShowInDock = true
			}
			list.settings.Theme, list.settings.VersionLists, list.settings.Hidden = a.ThemeMode, a.VersionLists, a.Hidden
			list.settings.HiddenCLIs = slices.Clone(a.HiddenCLIs)
			list.settings.StartHidden = a.StartHidden
			list.settings.DockerPromoHidden = a.DockerPromoHidden
			list.settings.CleanupStaleDays = a.CleanupStaleDays
			list.settings.CleanupMinMB = a.CleanupMinMB
			list.settings.CleanupExclude = slices.Clone(a.CleanupExclude)
			list.settings.IncludeProtectedFolders = a.IncludeProtectedFolders
			list.settings.SkillRepos = slices.Clone(a.SkillRepos)
			list.settings.OverviewPinnedTools = slices.Clone(a.OverviewPinnedTools)
			list.settings.UpdatesPinned = slices.Clone(a.UpdatesPinned)
			list.settings.UpdatesIgnored = slices.Clone(a.UpdatesIgnored)
			list.settings.TrayDisabled = !a.TrayEnabled
			list.settings.DockHidden = !a.ShowInDock
			list.settings.TraySections = slices.Clone(a.TraySections)
			list.settings.TrayHiddenSections = slices.Clone(a.TrayHiddenSections)
			list.settings.QuotaOrder = slices.Clone(a.QuotaOrder)
			list.settings.QuotaTrayHidden = slices.Clone(a.QuotaTrayHidden)
			list.settings.QuotaHidden = slices.Clone(a.QuotaHidden)
			notifyLow := a.QuotaNotifyLow
			list.settings.QuotaNotifyLow = &notifyLow
			list.settings.UsageBudgetDailyUSD = a.UsageBudgetDailyUSD
			list.settings.UsageBudgetMonthlyUSD = a.UsageBudgetMonthlyUSD
			budgetNotify := a.UsageBudgetNotify
			list.settings.UsageBudgetNotify = &budgetNotify
			list.settings.KubePinned, list.settings.Terminal, list.settings.Editor = a.KubePinned, a.Terminal, a.Editor
			list.settings.KubePinnedContexts = slices.Clone(a.KubePinnedContexts)
			list.settings.AutoScanMinutes = a.AutoScanMinutes
			list.settings.CommandTimeoutSec = a.CommandTimeoutSec
			list.settings.PackageTimeoutSec = a.PackageTimeoutSec
			list.settings.GlobalShortcut = a.GlobalShortcut
			list.settings.RecentSearches = slices.Clone(a.RecentSearches)
			mygo.Theme.SetSource(mygo.ThemeSource(a.ThemeMode))
			if tray != nil {
				tray.sync(a.TrayEnabled)
			}
			prevPolicy := mygo.App.ActivationPolicy()
			syncDockIcon(a.TrayEnabled, a.ShowInDock, win.IsVisible())
			if mygo.App.ActivationPolicy() != prevPolicy && win.IsVisible() {
				win.Show()
				win.Focus()
			}
			if timeoutsChanged {
				run.SetTimeouts(time.Duration(a.CommandTimeoutSec)*time.Second, time.Duration(a.PackageTimeoutSec)*time.Second)
			}
			if autoScanChanged {
				syncAutoScan(a.AutoScanMinutes)
			}
			if shortcutChanged {
				applyGlobalShortcut(a.GlobalShortcut)
			}
			list.save()
			checkUsageBudgetNotifications()
			if onlineChanged {
				fetchVersions(false)
				fetchPackages(false)
			}
			if (excludeChanged || protectedChanged) && a.Snapshot != nil {
				countSizes(a.Snapshot)
			}
		}
		a.ClearCache = func() {
			if a.CacheBusy {
				return
			}
			a.CacheBusy = true
			if cancelPackages != nil {
				cancelPackages()
			}
			a.PackageUpdates = nil
			a.PackageChecks = nil
			a.VersionChecks = nil
			a.AgentChecking = false
			a.MiseChecking = false
			a.SettingsNotice = ""
			if cancelVersions != nil {
				cancelVersions()
			}
			stopCatalog()
			catalogCtx, stopCatalog = context.WithCancel(context.Background())
			go func() {
				err := errors.Join(lists.Clear(), skillCache.Clear(), ai.ClearUsageCache(usageCache))
				win.Update(func() {
					a.CacheBusy = false
					if err != nil {
						a.SettingsError = locales.SettingsCacheError(err.Error())
						return
					}
					a.ClearSkillCatalogCache()
					a.NodeVersions = nil
					a.JSVersions = nil
					a.BunLatest = nil
					a.GoVersions = nil
					a.PythonVersions = nil
					a.PHPVersions = nil
					a.RustVersions = nil
					a.DotnetVersions = nil
					a.RubyVersions = nil
					a.JavaVersions = nil
					a.AgentVersions = nil
					a.MiseOutdated = nil
					a.NodeVersionsErr = ""
					a.JSVersionsErr = ""
					a.BunLatestErr = ""
					a.GoVersionsErr = ""
					a.PythonVersionsErr = ""
					a.PHPVersionsErr = ""
					a.RustVersionsErr = ""
					a.DotnetVersionsErr = ""
					a.RubyVersionsErr = ""
					a.JavaVersionsErr = ""
					a.AgentVersionsErr = ""
					a.MiseOutdatedErr = ""
					a.SettingsError = ""
					a.SettingsNotice = locales.SettingsCleared()
					a.RefreshStorageUsage()
					fetchVersions(false)
					fetchPackages(false)
				})
			}()
		}
		a.OnScan = func() {
			if cancelSizes != nil {
				cancelSizes()
			}
			if cancelPackages != nil {
				cancelPackages()
			}
			a.PackageChecks = nil
			a.AgentChecking = false
			a.MiseChecking = false
			scanner.Start(scanned)
			fetchVersions(false)
			list.read()
		}
		// The last snapshot shows at once, until the scan replaces it.
		if cache != "" {
			go func() {
				// The history comes before the snapshot: a scan compares
				// with the snapshot only once the history is there.
				entries, err := store.LoadHistory(cache)
				switch {
				case err == nil:
					win.Update(func() {
						if a.History == nil {
							a.History = entries
						}
					})
				case !errors.Is(err, os.ErrNotExist):
					log.Print(err)
				}
				s, err := store.LoadSnapshot(cache)
				switch {
				case err == nil:
					win.Update(func() {
						if a.Snapshot == nil {
							a.Snapshot = &s
							lastFullSnapshot = &s
							updateInstalledAgents(&s)
							if tray != nil {
								tray.refresh()
								tray.refreshContainers()
							}
						}
					})
				case !errors.Is(err, os.ErrNotExist):
					log.Print(err)
				}
				sizes, err := store.LoadSizes(cache)
				switch {
				case err == nil:
					win.Update(func() {
						if a.Sizes == nil {
							a.Sizes = &sizes
						}
					})
				case !errors.Is(err, os.ErrNotExist):
					log.Print(err)
				}
			}()
		}
		a.Scanning = true
		scanner.Start(scanned)
		fetchVersions(false)
	})
	err := mygo.App.Run()
	stopLivePoll()
	stopQuotas()
	stopResources()
	stopScripts()
	stopForwards()
	stopDocker()
	quotasWG.Wait()
	resourcesWG.Wait()
	scriptsWG.Wait()
	forwards.Wait()
	dockerWorkers.Wait()
	if err != nil {
		log.Fatal(err)
	}
}

// fetchMise asks mise in the background which of the tools it installed
// have newer versions, those with a page of their own as Node too, and
// puts the answer in a.MiseOutdated on the UI thread; a failed ask keeps
// the one before.
func fetchMise(ctx context.Context, win *mygo.Window, lists *versions.Cache, a *hearthui.App, env sysenv.Env) {
	found := sysenv.LookPathAll("mise", env)
	var installed []string
	if a.Snapshot != nil {
		for _, st := range a.Snapshot.Tools {
			for _, in := range st.Installations {
				if in.Source.Manager == "mise" && !in.Source.Shim {
					installed = append(installed, filepath.Base(filepath.Dir(in.Source.Root))+"@"+in.Version)
				}
			}
			for _, mt := range st.MiseTools {
				for _, in := range mt.Installations {
					installed = append(installed, mt.Name+"@"+in.Version)
				}
			}
		}
	}
	if len(installed) == 0 || len(found) == 0 {
		a.MiseOutdated = nil
		a.MiseOutdatedErr = ""
		a.MiseChecking = false
		return
	}
	a.MiseChecking = true
	a.MiseOutdatedErr = ""
	env = slices.Clone(env)
	go func() {
		m, err := versions.FetchMise(ctx, lists, run.Exec{}, env, found[0], installed)
		if err != nil && !errors.Is(err, versions.ErrOffline) && ctx.Err() == nil {
			log.Print(err)
		}
		win.Update(func() {
			if ctx.Err() != nil {
				return
			}
			a.MiseChecking = false
			switch {
			case errors.Is(err, versions.ErrOffline):
				a.MiseOutdatedErr = locales.VersionsOffline()
				if len(m.Tools) > 0 {
					a.MiseOutdated = &m
				}
			case err != nil:
				a.MiseOutdatedErr = err.Error()
				if len(m.Tools) > 0 {
					a.MiseOutdated = &m
				}
			default:
				a.MiseOutdated = &m
				a.MiseOutdatedErr = ""
			}
		})
	}()
}

// fetchAgents asks the npm registry in the background for the latest
// release of installed npm-packaged AI agents and puts the answer in
// a.AgentVersions on the UI thread; a failed ask keeps the previous one.
func fetchAgents(ctx context.Context, win *mygo.Window, lists *versions.Cache, a *hearthui.App) {
	all := catalog.AgentNpmPackages()
	pkgs := map[string]string{}
	if a.Snapshot != nil {
		for _, ag := range a.Snapshot.Agents {
			if len(ag.Installations) == 0 {
				continue
			}
			if pkg, ok := all[ag.ID]; ok {
				pkgs[ag.ID] = pkg
			}
		}
	}
	if len(pkgs) == 0 {
		a.AgentVersions = nil
		a.AgentVersionsErr = ""
		a.AgentChecking = false
		return
	}
	a.AgentChecking = true
	a.AgentVersionsErr = ""
	go func() {
		agents, err := versions.FetchAgents(ctx, lists, pkgs)
		if err != nil && !errors.Is(err, versions.ErrOffline) && ctx.Err() == nil {
			log.Print(err)
		}
		win.Update(func() {
			if ctx.Err() != nil {
				return
			}
			a.AgentChecking = false
			switch {
			case errors.Is(err, versions.ErrOffline):
				a.AgentVersionsErr = locales.VersionsOffline()
				if len(agents.Latest) > 0 {
					a.AgentVersions = &agents
				}
			case err != nil:
				a.AgentVersionsErr = err.Error()
				if uerr, ok := errors.AsType[*url.Error](err); ok {
					if u, perr := url.Parse(uerr.URL); perr == nil {
						a.AgentVersionsErr = locales.VersionsUnreachable(u.Host)
					}
				}
				if len(agents.Latest) > 0 {
					a.AgentVersions = &agents
				}
			default:
				a.AgentVersions = &agents
				a.AgentVersionsErr = ""
			}
		})
	}()
}

// fetchList gets a version list through lists in the background and
// puts it in *dst on the UI thread; when it cannot, the list shown before
// stays and *errText says why.
func fetchList[T any](ctx context.Context, win *mygo.Window, lists *versions.Cache, checks map[string]bool, key string, fetch func(context.Context, *versions.Cache) (T, error), dst **T, errText *string) {
	checks[key] = true
	go func() {
		list, err := fetch(ctx, lists)
		if err != nil && !errors.Is(err, versions.ErrOffline) {
			log.Print(err)
		}
		win.Update(func() {
			if ctx.Err() != nil {
				return
			}
			delete(checks, key)
			switch {
			case errors.Is(err, versions.ErrOffline):
				*errText = locales.VersionsOffline()
				return
			case err != nil:
				*errText = err.Error()
				// A request that got no answer says which server, not Go's
				// wording of the network error.
				if uerr, ok := errors.AsType[*url.Error](err); ok {
					if u, perr := url.Parse(uerr.URL); perr == nil {
						*errText = locales.VersionsUnreachable(u.Host)
					}
				}
				return
			}
			*dst, *errText = &list, ""
		})
	}()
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

// setFilter is the filter of a set's file in the open and save dialogs.
func setFilter() []mygo.FileFilter {
	return []mygo.FileFilter{{Name: locales.SetFileKind(), Extensions: []string{"json"}}}
}

// saveSet asks where to save a set and writes data there, giving done the
// file through win.Update; "" when the user canceled.
func saveSet(win *mygo.Window, data []byte, done func(path string, err error)) {
	go func() {
		// In Documents: without a folder macOS offers the disk's root,
		// where the user cannot write.
		dir, _ := mygo.App.Path(mygo.PathDocuments)
		path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
			Parent: win, Title: locales.SetSaveTitle(), DefaultPath: filepath.Join(dir, catalog.SetName), Filters: setFilter(), CreateDirectories: true,
		})
		if err == nil && path != "" {
			err = os.WriteFile(path, data, 0o644)
		}
		win.Update(func() { done(path, err) })
	}()
}

func saveLogs(win *mygo.Window, name, text string, done func(string, error)) {
	go func() {
		dir, _ := mygo.App.Path(mygo.PathDocuments)
		path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
			Parent: win, Title: locales.KubeLogsSave(), DefaultPath: filepath.Join(dir, name),
			Filters:           []mygo.FileFilter{{Name: locales.KubeLogsFileKind(), Extensions: []string{"log"}}},
			CreateDirectories: true,
		})
		if err == nil && path != "" {
			if writeErr := store.WriteFile(filepath.Dir(path), filepath.Base(path), []byte(text)); writeErr != nil {
				err = fmt.Errorf("write log: %w", writeErr)
			}
		}
		win.Update(func() { done(path, err) })
	}()
}

// openSet asks for a set's file and reads it, giving done the file and
// what it holds through win.Update; "" when the user canceled.
func openSet(win *mygo.Window, done func(path string, data []byte, err error)) {
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: win, Title: locales.SetOpenTitle(), Filters: setFilter()})
		if err != nil {
			log.Print(err)
		}
		if len(paths) == 0 {
			return
		}
		data, err := os.ReadFile(paths[0])
		win.Update(func() { done(paths[0], data, err) })
	}()
}

func pickManifest(win *mygo.Window, dir string, folder bool, done func(string, error)) {
	go func() {
		opts := mygo.OpenDialogOptions{Parent: win, DefaultPath: dir, Directory: folder, Title: locales.KubeApplyChooseFolder()}
		if !folder {
			opts.Title = locales.KubeApplyChooseFile()
			opts.Filters = []mygo.FileFilter{{Name: locales.KubeApplySource(), Extensions: []string{"yaml", "yml", "json"}}}
		}
		paths, err := mygo.Dialog.Open(opts)
		var path string
		if len(paths) > 0 {
			path = paths[0]
		}
		win.Update(func() { done(path, err) })
	}()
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
