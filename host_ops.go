package main

import (
	"context"
	"io"
	"log"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/egoist/mygo"

	"github.com/Blinks44/hearth/internal/containerlog"
	"github.com/Blinks44/hearth/internal/detect"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/pkgmgr"
	"github.com/Blinks44/hearth/internal/projects"
	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/store"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/internal/versions"
	"github.com/Blinks44/hearth/locales"
)

func (h *appHost) wireOps() {
	a := h.app

	a.Terminals, a.EditorApps = run.Terminals(), run.EditorApps()
	a.OpenInEditor = func(app, command, path string, done func(error)) {
		env := h.scanner.Terminal()
		go func() {
			err := run.OpenWith(context.Background(), run.Exec{}, app, command, path, env)
			h.win.Update(func() { done(err) })
		}()
	}

	openTermCmd := func(argv []string, done func(error)) {
		env, terminal, hint := h.scanner.Terminal(), a.Terminal, locales.KubeShellCloseHint()
		go func() {
			err := run.OpenTerminal(context.Background(), run.Exec{}, terminal, argv, env, env.Get("PATH"), "", hint)
			h.win.Update(func() { done(err) })
		}()
	}
	a.RunInTerminal = openTermCmd
	a.OpenCloudLogin = openTermCmd
	a.OpenDBClient = openTermCmd
	a.OpenGitHubLogin = func(done func(error)) {
		openTermCmd([]string{"gh", "auth", "login"}, done)
	}
	a.OpenSSHAdd = func(keyPath string, done func(error)) {
		home, env, terminal, hint := a.Home, h.scanner.Terminal(), a.Terminal, locales.KubeShellCloseHint()
		go func() {
			clean, err := ops.ValidateSSHKeyPath(home, keyPath)
			if err != nil {
				h.win.Update(func() { done(err) })
				return
			}
			argv := ops.SSHAddArgv(clean)
			err = run.OpenTerminal(context.Background(), run.Exec{}, terminal, argv, env, env.Get("PATH"), "", hint)
			h.win.Update(func() { done(err) })
		}()
	}

	a.OpenTerminal = func(done func(error)) {
		env := h.scanner.Terminal()
		terminal := a.Terminal
		go func() {
			err := run.OpenTerminal(context.Background(), run.Exec{}, terminal, run.DefaultShellArgs(env), env, env.Get("PATH"), env.Get("KUBECONFIG"), "")
			h.win.Update(func() { done(err) })
		}()
	}
	a.OpenTerminalInDir = func(dir string, done func(error)) {
		env := h.scanner.Terminal()
		terminal := a.Terminal
		go func() {
			err := run.OpenTerminalInDir(context.Background(), run.Exec{}, terminal, dir, run.DefaultShellArgs(env), env, env.Get("PATH"), env.Get("KUBECONFIG"), "")
			h.win.Update(func() { done(err) })
		}()
	}
	a.RunScriptInTerminal = func(dir string, argv []string, done func(error)) {
		env := h.scanner.Terminal()
		terminal := a.Terminal
		closeHint := locales.KubeShellCloseHint()
		args := slices.Clone(argv)
		go func() {
			err := run.OpenTerminalInDir(context.Background(), run.Exec{}, terminal, dir, args, env, env.Get("PATH"), env.Get("KUBECONFIG"), closeHint)
			h.win.Update(func() { done(err) })
		}()
	}

	a.ListProjectGitBranches = func(dir string, done func(projects.GitBranchList, error)) {
		env := slices.Clone(h.scanner.Terminal())
		go func() {
			res, err := projects.ListGitBranches(context.Background(), run.Exec{}, env, dir)
			h.win.Update(func() { done(res, err) })
		}()
	}
	a.RunProjectGit = func(req ops.GitOpRequest, done func(ops.GitOpResult)) {
		env := slices.Clone(h.scanner.Terminal())
		go func() {
			gitBin := projects.GitBinary(env)
			res := ops.RunProjectGit(context.Background(), run.Exec{}, env, gitBin, req)
			var refreshed *projects.Project
			if res.OK {
				p := projects.ReadWithEnv(req.Dir, env)
				refreshed = &p
			}
			h.win.Update(func() {
				if refreshed != nil {
					h.list.update(*refreshed)
				}
				done(res)
			})
		}()
	}

	a.RunScript = func(spec ops.ScriptSpec, onStart func(pid int), onLines func([]containerlog.LogLine), done func(error)) func() {
		env := slices.Clone(h.scanner.Terminal())
		if spec.HearthExecutable == "" {
			spec.HearthExecutable = a.HearthExecutable
		}
		ctx, cancel := context.WithCancel(h.scriptCtx)
		h.scriptsWG.Go(func() {
			defer cancel()
			err := ops.RunScript(ctx, run.CombinedLines, env, spec, func(pid int) {
				if h.scriptCtx.Err() == nil {
					h.win.Update(func() {
						onStart(pid)
						if h.tray != nil {
							h.tray.invalidatePopover()
						}
					})
				}
			}, func(lines []containerlog.LogLine) {
				if h.scriptCtx.Err() == nil {
					h.win.Update(func() { onLines(lines) })
				}
			})
			if h.scriptCtx.Err() == nil {
				h.win.Update(func() {
					done(err)
					if h.tray != nil {
						h.tray.invalidatePopover()
					}
				})
			}
		})
		return cancel
	}

	a.CheckCloudAuth = func(tool, bin string, done func(detect.CloudAuth)) {
		env := h.scanner.Terminal()
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), detect.CloudAuthTimeout)
			defer cancel()
			res := detect.CheckCloudAuth(ctx, run.Exec{}, tool, bin, env)
			h.win.Update(func() { done(res) })
		}()
	}
	a.ListGcloudProjects = func(bin string, done func([]string, error)) {
		env := h.scanner.Terminal()
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), detect.CloudAuthTimeout)
			defer cancel()
			res, err := detect.ListGcloudProjects(ctx, run.Exec{}, bin, env)
			h.win.Update(func() { done(res, err) })
		}()
	}
	a.RefreshCloudContexts = func() {
		env := slices.Clone(h.scanner.Terminal())
		if len(env) == 0 {
			env = sysenv.GUI()
		}
		go func() {
			cloud := detect.ReadCloudContexts(env)
			h.win.Update(func() {
				a.ApplyCloudContexts(cloud)
			})
		}()
	}

	a.PingDatabase = func(kind, host, port string, done func(time.Duration, error)) {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			lat, err := detect.PingDatabase(ctx, kind, host, port)
			h.win.Update(func() { done(lat, err) })
		}()
	}
	a.CheckSSHHost = func(alias string, done func(detect.SSHHostCheck)) {
		env := h.scanner.Terminal()
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), detect.SSHCheckTimeout+2*time.Second)
			defer cancel()
			res := detect.CheckSSHHost(ctx, run.Exec{}, alias, env)
			h.win.Update(func() { done(res) })
		}()
	}
	a.ProbeMobileDevices = func(m inventory.MobileState, done func(detect.MobileDevicesResult)) {
		env := h.scanner.Terminal()
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
			defer cancel()
			res := detect.ProbeMobileDevices(ctx, run.Exec{}, env, m)
			h.win.Update(func() { done(res) })
		}()
	}
	a.ProbeLaravelCLI = func(force bool, done func(ops.LaravelCLIStatus)) {
		env := slices.Clone(h.scanner.Terminal())
		if len(env) == 0 {
			env = sysenv.GUI()
		}
		offline := !a.VersionLists
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			status := ops.ProbeLaravelCLI(ctx, run.Exec{}, env)
			if status.Version != "" {
				h.lists.SetOffline(offline)
				fetchCtx := ctx
				if force {
					fetchCtx = versions.WithForce(ctx)
				}
				if latest, err := versions.FetchLaravelCLI(fetchCtx, h.lists); err == nil {
					status.Latest = latest.Version
				}
			}
			h.win.Update(func() { done(status) })
		}()
	}
	a.ControlMobileDevice = func(kind, action, id, serial, sdkRoot string, done func(error)) {
		env := h.scanner.Terminal()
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
			h.win.Update(func() { done(err) })
		}()
	}
	a.RunFlutterDoctor = func(flutterBin string, done func(detect.FlutterDoctorResult)) {
		env := h.scanner.Terminal()
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 65*time.Second)
			defer cancel()
			res := detect.RunFlutterDoctor(ctx, run.Exec{}, env, flutterBin)
			h.win.Update(func() { done(res) })
		}()
	}

	a.SecretTimer = func(delay time.Duration, done func()) func() {
		timer := time.AfterFunc(delay, func() { h.win.Update(done) })
		return func() { timer.Stop() }
	}

	h.wireStartupMeasurement()
	h.wirePlanExecution()
	h.wireSystemTools()
}

func (h *appHost) wireStartupMeasurement() {
	a := h.app
	var mu sync.Mutex
	var cancelFn context.CancelFunc
	var seq uint64
	var closed bool
	h.win.OnClosed(func() {
		mu.Lock()
		closed = true
		if cancelFn != nil {
			cancelFn()
		}
		mu.Unlock()
	})
	a.MeasureStartup = func() {
		if a.StartupMeasuring || a.Snapshot == nil {
			return
		}
		a.StartupMeasuring = true
		term := h.scanner.Terminal()
		gui := sysenv.GUI()
		mu.Lock()
		if cancelFn != nil {
			cancelFn()
		}
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		cancelFn = cancel
		seq++
		curSeq := seq
		mu.Unlock()
		go func() {
			defer cancel()
			measured := sysenv.StartupFresh(ctx, run.Exec{}, term, gui)
			timedOutOrCanceled := ctx.Err() != nil
			mu.Lock()
			isClosed := closed
			mu.Unlock()
			if isClosed {
				return
			}
			h.win.Update(func() {
				mu.Lock()
				stale := curSeq != seq
				mu.Unlock()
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
}

func (h *appHost) wirePlanExecution() {
	a := h.app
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
		st, err := h.scanner.Detect(ctx, tool)
		if err == nil && st.Tool != "" {
			h.win.Update(func() {
				a.ApplyToolState(st)
				if h.tray != nil && (st.Tool == "docker" || st.Tool == "cli" || st.Tool == "databases") {
					h.tray.refresh()
					if st.Tool == "docker" {
						h.tray.refreshContainers()
					}
				}
			})
		}
		return st, err
	}
	a.DetectAgent = h.scanner.Agent

	a.BuildPlan = func(build func(sysenv.Env, ops.Terminal) (ops.Plan, error), done func(ops.Plan, error)) {
		env := h.scanner.Terminal()
		go func() {
			terminal := func(ctx context.Context) (sysenv.Env, error) { return sysenv.Terminal(ctx, run.Exec{}) }
			p, err := build(env, terminal)
			h.win.Update(func() { done(p, err) })
		}()
	}
	a.PlanPath = func(entries []inventory.PathEntry, dirs []string, done func(ops.Plan, error)) {
		env := h.scanner.Terminal()
		go func() {
			terminal := func(ctx context.Context) (sysenv.Env, error) { return sysenv.Terminal(ctx, run.Exec{}) }
			p, err := ops.PathPlan(entries, dirs, env, terminal)
			h.win.Update(func() { done(p, err) })
		}()
	}
	a.RunPlan = func(p ops.Plan, update func(ops.State)) func() {
		if p.Env == nil {
			p.Env = slices.Clone(h.scanner.Terminal())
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
				h.win.Update(func() {
					update(s)
					if h.tray != nil {
						h.tray.invalidatePopover()
					}
				})
			})
		}()
		return cancel
	}
}

func (h *appHost) wireSystemTools() {
	a := h.app

	a.RunBrewDoctor = func(bin string, done func(pkgmgr.BrewDoctorReport)) {
		env := h.scanner.Terminal()
		go func() {
			ctx, cancel := context.WithTimeout(h.resourcesCtx, run.PackageTimeout())
			defer cancel()
			rep := pkgmgr.RunBrewDoctor(ctx, run.Exec{}, bin, env)
			if h.resourcesCtx.Err() != nil {
				return
			}
			h.win.Update(func() { done(rep) })
		}()
	}

	a.LoadEnvVars = func(done func([]sysenv.InspectedEnvVar)) {
		term := h.scanner.Terminal()
		go func() {
			vars := sysenv.InspectVariables(term, sysenv.GUI())
			if h.resourcesCtx.Err() != nil {
				return
			}
			h.win.Update(func() { done(vars) })
		}()
	}

	a.ReadEnvVar = func(name string, done func(termVal, guiVal string)) {
		term := h.scanner.Terminal()
		go func() {
			tv, gv := sysenv.ReadEnvValue(term, sysenv.GUI(), name)
			if h.resourcesCtx.Err() != nil {
				return
			}
			h.win.Update(func() { done(tv, gv) })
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
			ctx, cancel := context.WithTimeout(h.resourcesCtx, 10*time.Second)
			defer cancel()
			usage := store.StorageUsage{
				CacheBytes:   store.DirSize(ctx, cacheDir),
				LogsBytes:    store.DirSize(ctx, logsDir),
				BackupsBytes: store.DirSize(ctx, backupsDir),
				DataBytes:    store.DirSize(ctx, dataDir),
			}
			if h.resourcesCtx.Err() != nil {
				return
			}
			h.win.Update(func() {
				if storageSeq != seq {
					return
				}
				a.StorageUsageLoading = false
				a.StorageUsage = &usage
			})
		}()
	}

	a.RefreshPorts = func(done func(detect.PortsSnapshot)) {
		if h.cancelPorts != nil {
			h.cancelPorts()
		}
		h.portsSeq++
		seq := h.portsSeq
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		h.cancelPorts = cancel
		env := h.scanner.Terminal()
		snap := a.Snapshot
		go func() {
			defer cancel()
			res := detect.RefreshPorts(ctx, run.Exec{}, env, snap)
			if ctx.Err() != nil {
				h.win.Update(func() {
					if seq == h.portsSeq {
						a.ClearPortsRefreshing()
						if h.tray != nil {
							h.tray.refresh()
						}
					}
				})
				return
			}
			h.win.Update(func() {
				done(res)
				h.reconcileLocalProxy()
				if h.tray != nil {
					h.tray.refresh()
				}
			})
		}()
	}
}
