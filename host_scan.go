package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/ai"
	"github.com/Blinks44/hearth/internal/aiquota"
	"github.com/Blinks44/hearth/internal/catalog"
	"github.com/Blinks44/hearth/internal/detect"
	"github.com/Blinks44/hearth/internal/disk"
	"github.com/Blinks44/hearth/internal/history"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/pkgmgr"
	"github.com/Blinks44/hearth/internal/projects"
	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/store"
	"github.com/Blinks44/hearth/internal/sysenv"
	hearthui "github.com/Blinks44/hearth/internal/ui"
	"github.com/Blinks44/hearth/internal/versions"
	"github.com/Blinks44/hearth/locales"
)

func (h *appHost) wireScan() {
	a := h.app
	a.CachePath = h.lists.Dir

	a.RereadPackages = func(ctx context.Context, m inventory.PackageManager) (inventory.PackageManager, error) {
		env := h.scanner.Terminal()
		if err := pkgmgr.Forget(h.lists, env, m); err != nil {
			log.Print(err)
		}
		after, err := pkgmgr.Reread(ctx, run.Exec{}, env, m)
		if err == nil {
			h.win.Update(func() {
				a.ApplyPackageManager(after)
			})
		}
		return after, err
	}

	a.SearchPackages = func(m inventory.PackageManager, query, kind string, done func([]pkgmgr.SearchResult, error)) func() {
		ctx, cancel := context.WithTimeout(h.catalogCtx, 35*time.Second)
		env := h.scanner.Terminal()
		go func() {
			defer cancel()
			results, err := pkgmgr.Search(ctx, run.Exec{}, env, m, query, kind)
			if errors.Is(ctx.Err(), context.Canceled) {
				return
			}
			h.win.Update(func() { done(results, err) })
		}()
		return cancel
	}

	a.InspectPackage = func(m inventory.PackageManager, target pkgmgr.SearchResult, done func(pkgmgr.PackageInfo, error)) func() {
		ctx, cancel := context.WithTimeout(h.catalogCtx, 25*time.Second)
		env := h.scanner.Terminal()
		go func() {
			defer cancel()
			info, err := pkgmgr.Info(ctx, run.Exec{}, env, m, target)
			if errors.Is(ctx.Err(), context.Canceled) {
				return
			}
			h.win.Update(func() { done(info, err) })
		}()
		return cancel
	}

	a.LoadPackageIcons = func(reqs []hearthui.PackageIconRequest, onBatch func(map[string]ui.ImageSource)) func() {
		ctx, cancel := context.WithCancel(h.catalogCtx)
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
				h.win.Update(func() { onBatch(send) })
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

	a.CheckUpdates = func() {
		if !a.VersionLists || a.Snapshot == nil {
			return
		}
		h.fetchVersions(true)
		h.fetchPackages(true)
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
		h.scanner.Refresh([]string{"packages"}, func(states []inventory.ToolState) {
			h.win.Update(func() {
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
				h.fetchPackages(false)
				if h.cache != "" {
					snap := next
					go func() {
						if err := store.SaveSnapshot(h.cache, snap); err != nil {
							log.Print(err)
						}
					}()
				}
			})
		})
	}

	a.RecountSizes = func() {
		if a.Snapshot != nil && !a.Counting {
			h.countSizes(a.Snapshot)
		}
	}

	a.ClearCache = func() {
		if a.CacheBusy {
			return
		}
		a.CacheBusy = true
		if h.cancelPackages != nil {
			h.cancelPackages()
		}
		a.PackageUpdates = nil
		a.PackageChecks = nil
		a.VersionChecks = nil
		a.AgentChecking = false
		a.MiseChecking = false
		a.SettingsNotice = ""
		if h.cancelVersions != nil {
			h.cancelVersions()
		}
		h.stopCatalog()
		h.catalogCtx, h.stopCatalog = context.WithCancel(context.Background())
		go func() {
			err := errors.Join(h.lists.Clear(), h.skillCache.Clear(), ai.ClearUsageCache(h.usageCache))
			h.win.Update(func() {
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
				h.fetchVersions(false)
				h.fetchPackages(false)
			})
		}()
	}

	a.OnScan = func() {
		if h.cancelSizes != nil {
			h.cancelSizes()
		}
		if h.cancelPackages != nil {
			h.cancelPackages()
		}
		a.PackageChecks = nil
		a.AgentChecking = false
		a.MiseChecking = false
		h.scanner.Start(h.onScanned)
		h.fetchVersions(false)
		h.list.read()
	}
}

func (h *appHost) updateInstalledAgents(s *inventory.Snapshot) {
	if s == nil {
		return
	}
	m := make(map[aiquota.ProviderID]bool, len(s.Agents))
	for _, ag := range s.Agents {
		if ag.Found() {
			m[aiquota.ProviderID(ag.ID)] = true
		}
	}
	h.installedAgentsMu.Lock()
	h.installedAgents = m
	h.installedAgentsMu.Unlock()
}

func (h *appHost) checkUsageBudgetNotifications() {
	a := h.app
	if !a.UsageBudgetNotify || !mygo.NotificationsSupported() {
		return
	}
	now := time.Now()
	todayUSD, monthUSD := a.UsageBudgetSpend(now)
	notify := func(id, title, spent, limit string) {
		if h.budgetNotified[id] {
			return
		}
		h.budgetNotified[id] = true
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

// countSizes counts disk space after each scan, apart from it: a walk of
// big caches takes long. Each result replaces the previous count.
func (h *appHost) countSizes(s *inventory.Snapshot) {
	a := h.app
	if h.cancelSizes != nil {
		h.cancelSizes()
	}
	ctx, cancel := context.WithCancel(context.Background())
	h.cancelSizes = cancel
	var prevDocker []inventory.DockerUsage
	if a.Sizes != nil && len(a.Sizes.Docker) > 0 {
		prevDocker = slices.Clone(a.Sizes.Docker)
	}
	a.Counting = true
	a.DockerCounting = true
	env := slices.Clone(h.scanner.Terminal())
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
	for _, dir := range h.list.dirs() {
		if dir != "" && !seenProj[dir] {
			seenProj[dir] = true
			projectDirs = append(projectDirs, dir)
		}
	}
	exclude := slices.Clone(a.CleanupExclude)
	includeProtected := a.IncludeProtectedFolders
	projectsCopy := slices.Clone(a.Projects)
	staleAfter := projects.StaleAfter
	if a.CleanupStaleDays > 0 {
		staleAfter = time.Duration(a.CleanupStaleDays) * 24 * time.Hour
	}
	go func() {
		sizes, err := disk.CountWithOptions(ctx, run.Exec{}, env, s, installs, disk.CountOptions{
			Exclude:                 exclude,
			Projects:                projectDirs,
			IncludeProtectedFolders: includeProtected,
		}, func(next inventory.Sizes) {
			h.win.Update(func() {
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
			h.win.Update(func() {
				if ctx.Err() == nil {
					a.Counting = false
					a.DockerCounting = false
					log.Print(err)
				}
			})
			return
		}
		if wts := projects.FindCleanupWorktrees(ctx, run.Exec{}, env, projectsCopy, staleAfter, time.Now()); len(wts) > 0 {
			sizes.Worktrees = make([]inventory.WorktreeCleanup, 0, len(wts))
			for _, wt := range wts {
				sizes.Worktrees = append(sizes.Worktrees, inventory.WorktreeCleanup{
					RepoDir:  wt.RepoDir,
					Path:     wt.Path,
					Branch:   wt.Branch,
					Prunable: wt.Prunable,
					Reason:   wt.Reason,
					Bytes:    wt.Bytes,
					Changed:  wt.Changed,
				})
			}
		}
		// Saved before the view gets them: the next count adds to
		// the map the view has.
		if h.cache != "" {
			if err := store.SaveSizes(h.cache, sizes); err != nil {
				log.Print(err)
			}
		}
		h.win.Update(func() {
			if ctx.Err() == nil {
				a.Sizes, a.Counting, a.DockerCounting = &sizes, false, false
			}
		})
		releaseMemory()
	}()
}

func (h *appHost) onScanned(s inventory.Snapshot) {
	a := h.app
	h.win.Update(func() {
		// What changed since the full scan before goes in the history;
		// compare against lastFullSnapshot so targeted in-memory patches
		// do not swallow entries from History.
		base := h.lastFullSnapshot
		if base == nil {
			base = a.Snapshot
		}
		pkgmgr.MergeStale(base, &s)
		if changes := history.Diff(base, &s, a.Sizes); len(changes) > 0 {
			a.History = history.Add(a.History, history.Entry{Taken: s.Taken, Changes: changes})
			if h.cache != "" {
				entries := slices.Clone(a.History)
				go func() {
					if err := store.SaveHistory(h.cache, entries); err != nil {
						log.Print(err)
					}
				}()
			}
		}
		a.Snapshot, a.Scanning = &s, false
		h.lastFullSnapshot = &s
		h.updateInstalledAgents(&s)
		h.checkUsageBudgetNotifications()
		a.ClearCloudAuth()
		a.RefreshRadarNow()
		if h.tray != nil {
			h.tray.refresh()
			h.tray.refreshContainers()
		}
		h.fetchPackages(false)
		h.countSizes(&s)
		h.list.watch.StartupFiles(detect.StartupFiles(h.scanner.Terminal(), a.Home))
		h.list.watch.KubeConfigFiles(detect.KubeConfigFiles(h.scanner.Terminal(), a.Home))
		h.list.watch.Docker(&s, h.scanner.Terminal())
		if len(h.list.dirs()) > 0 {
			h.list.read()
		}
		h.refreshLocalDomainStatus()
		h.reconcileLocalProxy()
	})
	if h.cache != "" {
		go func() {
			if err := store.SaveSnapshot(h.cache, s); err != nil {
				log.Print(err)
			}
			releaseMemory()
		}()
	} else {
		releaseMemory()
	}
}

func (h *appHost) fetchPackages(force bool) {
	a := h.app
	if h.cancelPackages != nil {
		h.cancelPackages()
	}
	ctx, cancel := context.WithCancel(context.Background())
	h.cancelPackages = cancel
	if force {
		ctx = versions.WithForce(ctx)
	}
	h.lists.SetOffline(!a.VersionLists)
	// The last check's results stay until the new one's come: the
	// packages and what they hold do not drop out meanwhile.
	if a.PackageUpdates == nil {
		a.PackageUpdates = map[string]inventory.PackageManager{}
	}
	a.PackageChecks = map[string]bool{}
	fetchMise(ctx, h.win, h.lists, a, h.scanner.Terminal())
	fetchAgents(ctx, h.win, h.lists, a)
	if a.Snapshot == nil {
		return
	}
	st, ok := a.Snapshot.Tool("packages")
	if !ok {
		return
	}
	managers := slices.Clone(st.PackageManagers)
	env := slices.Clone(h.scanner.Terminal())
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
			result := pkgmgr.Network(queryCtx, h.lists, run.Exec{}, env, mgr)
			stop()
			h.win.Update(func() {
				if ctx.Err() != nil {
					return
				}
				a.PackageUpdates[mgr.Path] = result
				delete(a.PackageChecks, mgr.Path)
			})
		}()
	}
}

func (h *appHost) fetchVersions(force bool) {
	a := h.app
	if h.cancelVersions != nil {
		h.cancelVersions()
	}
	ctx, cancel := context.WithCancel(context.Background())
	h.cancelVersions = cancel
	if force {
		ctx = versions.WithForce(ctx)
	}
	h.lists.SetOffline(!a.VersionLists)
	a.VersionChecks = map[string]bool{}
	fetchList(ctx, h.win, h.lists, a.VersionChecks, "node", versions.FetchNode, &a.NodeVersions, &a.NodeVersionsErr)
	fetchList(ctx, h.win, h.lists, a.VersionChecks, "js", versions.FetchJSManagers, &a.JSVersions, &a.JSVersionsErr)
	fetchList(ctx, h.win, h.lists, a.VersionChecks, "bun", versions.FetchBun, &a.BunLatest, &a.BunLatestErr)
	fetchList(ctx, h.win, h.lists, a.VersionChecks, "go", versions.FetchGo, &a.GoVersions, &a.GoVersionsErr)
	fetchList(ctx, h.win, h.lists, a.VersionChecks, "python", versions.FetchPython, &a.PythonVersions, &a.PythonVersionsErr)
	fetchList(ctx, h.win, h.lists, a.VersionChecks, "php", versions.FetchPHP, &a.PHPVersions, &a.PHPVersionsErr)
	fetchList(ctx, h.win, h.lists, a.VersionChecks, "rust", versions.FetchRust, &a.RustVersions, &a.RustVersionsErr)
	fetchList(ctx, h.win, h.lists, a.VersionChecks, "dotnet", versions.FetchDotnet, &a.DotnetVersions, &a.DotnetVersionsErr)
	fetchList(ctx, h.win, h.lists, a.VersionChecks, "ruby", versions.FetchRuby, &a.RubyVersions, &a.RubyVersionsErr)
	fetchList(ctx, h.win, h.lists, a.VersionChecks, "java", versions.FetchJava, &a.JavaVersions, &a.JavaVersionsErr)
}

func (h *appHost) loadInitialCache() {
	if h.cache == "" {
		return
	}
	a := h.app
	cache := h.cache
	// The last snapshot shows at once, until the scan replaces it.
	go func() {
		// The history comes before the snapshot: a scan compares
		// with the snapshot only once the history is there.
		entries, err := store.LoadHistory(cache)
		switch {
		case err == nil:
			h.win.Update(func() {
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
			h.win.Update(func() {
				if a.Snapshot == nil {
					a.Snapshot = &s
					h.lastFullSnapshot = &s
					h.updateInstalledAgents(&s)
					if h.tray != nil {
						h.tray.refresh()
						h.tray.refreshContainers()
					}
				}
			})
		case !errors.Is(err, os.ErrNotExist):
			log.Print(err)
		}
		sizes, err := store.LoadSizes(cache)
		switch {
		case err == nil:
			h.win.Update(func() {
				if a.Sizes == nil {
					a.Sizes = &sizes
				}
			})
		case !errors.Is(err, os.ErrNotExist):
			log.Print(err)
		}
	}()
}

// fetchMise asks mise in the background which of the tools it installed
// have newer versions, those with a page of their own as Node too, and
// puts the answer in a.MiseOutdated on the UI thread; a failed ask keeps
// the one before.
func fetchMise(ctx context.Context, win *mygo.Window, lists *versions.Cache, a *hearthui.App, env sysenv.Env) {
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
	if len(installed) == 0 {
		a.MiseOutdated = nil
		a.MiseOutdatedErr = ""
		a.MiseChecking = false
		return
	}
	a.MiseChecking = true
	a.MiseOutdatedErr = ""
	env = slices.Clone(env)
	go func() {
		found := sysenv.LookPathAll("mise", env)
		if len(found) == 0 {
			win.Update(func() {
				if ctx.Err() != nil {
					return
				}
				a.MiseOutdated = nil
				a.MiseOutdatedErr = ""
				a.MiseChecking = false
			})
			return
		}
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
