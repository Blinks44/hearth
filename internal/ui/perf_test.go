package ui

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/dbview"
	"github.com/Blinks44/hearth/internal/docker"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/kube"
	"github.com/Blinks44/hearth/internal/pkgmgr"
	"github.com/Blinks44/hearth/internal/projects"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/internal/sysmon"
)

func TestSetWindowHiddenPausesWatchersAndEvictsCaches(t *testing.T) {
	a := NewApp()
	a.Snapshot = &inventory.Snapshot{
		Taken: time.Date(2026, 4, 1, 10, 0, 0, 0, time.UTC),
		Tools: []inventory.ToolState{
			{
				Tool: "cli",
				Installations: []inventory.Installation{
					{Tool: "kubectl", Path: "/usr/local/bin/kubectl", OnPath: 1},
				},
				Cli: &inventory.CliState{
					KubeContexts: []inventory.KubeContext{
						{Name: "orbstack", Cluster: "orbstack", Namespace: "default"},
					},
				},
			},
			{
				Tool: "docker",
				Installations: []inventory.Installation{
					{Tool: "docker", Path: "/usr/local/bin/docker", OnPath: 1},
				},
				Docker: &inventory.DockerState{
					Selected: "orbstack",
					Contexts: []inventory.DockerContext{
						{Name: "orbstack", Endpoint: "unix:///var/run/docker.sock", Local: true, Engine: "OrbStack"},
					},
				},
			},
		},
	}

	var kubeStarts, kubeStops int
	a.WatchCluster = func(target kube.Target, got func(kube.Cluster, error)) func() {
		kubeStarts++
		got(kube.Cluster{
			Pods: []kube.Pod{{Name: "api-0", Namespace: "default", Phase: "Running"}},
		}, nil)
		return func() { kubeStops++ }
	}
	var dockerStarts, dockerStops int
	a.WatchDocker = func(target docker.Target, overview bool, got func(docker.Engine, error)) func() {
		dockerStarts++
		got(docker.Engine{
			Version:    "27.0.0",
			Containers: 1,
			Running:    1,
		}, nil)
		return func() { dockerStops++ }
	}

	// Open Kubernetes cluster view and populate caches + selection.
	a.router.Push(kubeClusterPath("orbstack"))
	a.syncCluster()
	if kubeStarts != 1 || kubeStops != 0 {
		t.Fatalf("after initial syncCluster: starts=%d stops=%d, want 1, 0", kubeStarts, kubeStops)
	}
	a.cluster.bulk.selected = map[string]bool{"default/api-0": true}
	a.cluster.cache = map[string]kube.Cluster{"pods": {}}
	a.pkgIcons = map[string]ui.ImageSource{"k": nil}
	a.skillFileCache = map[string]*skillFileRead{"s": {}}
	a.skillCatalogCache = map[string]skillCatalogCached{"repo": {}}
	a.globalPreviewCache = map[string]*globalMarkdownCache{"g": {}}
	a.usageCache = []usageSummaryCacheEntry{{}}
	a.worktreesByDir = map[string][]projects.Worktree{"/tmp/p": {{Path: "/tmp/p"}}}
	a.modelDetails = map[string]*modelDetailState{"ollama:llama3": {}}
	a.envVars = []sysenv.InspectedEnvVar{{Name: "PATH"}}
	a.envVarsLoaded = true
	a.Resources = &sysmon.Snapshot{
		CPU:       sysmon.CPUSnapshot{Total: 12.5},
		Processes: []sysmon.ProcessInfo{{PID: 100, Name: "node"}},
		DevStack:  sysmon.DevStackSummary{ProcessCount: 1},
	}
	a.dbView.tables = []dbview.TableInfo{{Name: "users"}}
	a.dbView.tabs = []*dbOpenTab{{page: &dbview.PageResult{}, sqlResult: &dbview.QueryResult{}}}
	a.issuesCache = issuesMemo{valid: true}
	a.updatesCache = updatesMemo{valid: true}
	a.candidatesCache = candidatesMemo{valid: true}
	a.pkg.tableCache = pkgTableMemo{valid: true}

	// Hide window: cluster watch must stop, reloadable caches must be evicted,
	// while cached cluster data and bulk selection stay intact.
	a.SetWindowHidden(true)
	if kubeStops != 1 {
		t.Fatalf("after SetWindowHidden(true): kubeStops=%d, want 1", kubeStops)
	}
	if a.cluster.data == nil || len(a.cluster.data.Pods) != 1 {
		t.Fatalf("SetWindowHidden(true) wiped cached cluster data")
	}
	if !a.cluster.bulk.selected["default/api-0"] {
		t.Fatalf("SetWindowHidden(true) cleared cluster bulk selection")
	}
	if a.pkgIcons != nil || a.skillFileCache != nil || a.skillCatalogCache != nil ||
		a.globalPreviewCache != nil || a.usageCache != nil || a.worktreesByDir != nil ||
		a.modelDetails != nil || a.envVars != nil || a.envVarsLoaded || a.cluster.cache != nil {
		t.Fatalf("SetWindowHidden(true) did not evict reloadable map/slice caches")
	}
	if a.Resources == nil || a.Resources.CPU.Total != 12.5 || len(a.Resources.Processes) != 0 || a.Resources.DevStack.ProcessCount != 0 {
		t.Fatalf("SetWindowHidden(true) should drop Resources.Processes/DevStack while preserving CPU summary")
	}
	if len(a.dbView.tables) != 0 || a.dbView.tabs[0].page != nil || a.dbView.tabs[0].sqlResult != nil {
		t.Fatalf("SetWindowHidden(true) did not evict idle dbView buffers")
	}
	if a.issuesCache.valid || a.updatesCache.valid || a.candidatesCache.valid || a.pkg.tableCache.valid {
		t.Fatalf("SetWindowHidden(true) did not clear memo caches")
	}

	// Show window: cluster watch resumes automatically.
	a.SetWindowHidden(false)
	if kubeStarts != 2 {
		t.Fatalf("after SetWindowHidden(false): kubeStarts=%d, want 2", kubeStarts)
	}

	// Switch to Docker engine view, populate selection, hide and show.
	a.router.Push(dockerEnginePath("orbstack"))
	a.syncCluster()
	a.syncDocker()
	if dockerStarts != 1 || dockerStops != 0 {
		t.Fatalf("after initial syncDocker: starts=%d stops=%d, want 1, 0", dockerStarts, dockerStops)
	}
	a.engine.containers.bulk.selected = map[string]bool{"abc123": true}
	a.SetWindowHidden(true)
	if dockerStops != 1 {
		t.Fatalf("after Docker SetWindowHidden(true): dockerStops=%d, want 1", dockerStops)
	}
	if a.engine.data == nil || a.engine.data.Containers != 1 {
		t.Fatalf("SetWindowHidden(true) wiped cached docker data")
	}
	if !a.engine.containers.bulk.selected["abc123"] {
		t.Fatalf("SetWindowHidden(true) cleared docker container selection")
	}
	a.SetWindowHidden(false)
	if dockerStarts != 2 {
		t.Fatalf("after Docker SetWindowHidden(false): dockerStarts=%d, want 2", dockerStarts)
	}
}

func TestMemoInvalidation(t *testing.T) {
	a := NewApp()
	a.Snapshot = &inventory.Snapshot{
		Taken: time.Date(2026, 4, 1, 10, 0, 0, 0, time.UTC),
		MCP: []inventory.MCPServer{
			{Name: "a", Agent: "claude", Command: "missing-a", Missing: true},
			{Name: "b", Agent: "claude", Command: "missing-b", Missing: true},
		},
		Tools: []inventory.ToolState{
			{
				Tool: "packages",
				PackageManagers: []inventory.PackageManager{
					{
						ID:   "brew",
						Name: "Homebrew",
						Path: "/opt/homebrew/bin/brew",
						Packages: []inventory.SystemPackage{
							{Name: "ripgrep", Version: "14.0.0"},
						},
					},
				},
			},
			{
				Tool: "node",
				Installations: []inventory.Installation{
					{
						Tool: "node", Version: "22.14.0", Path: "/opt/node22/bin/node", OnPath: 1,
						Source: inventory.Source{Kind: inventory.KindVersionManager, Manager: "fnm", Root: "/opt/node22"},
					},
					{
						Tool: "node", Version: "18.19.0", Path: "/opt/node18/bin/node",
						Source: inventory.Source{Kind: inventory.KindVersionManager, Manager: "fnm", Root: "/opt/node18"},
					},
				},
			},
		},
	}

	tester := ui.NewTester(func() {
		ui.Dynamic(func() {
			a.readSnap()
			a.readGeneral()
			_ = a.issues()
			_ = a.updateGroups()
			_ = a.candidates()
		})
	}, 400, 300)

	// First render populates all three memos.
	tester.Frame()
	if !a.issuesCache.valid || !a.updatesCache.valid || !a.candidatesCache.valid {
		t.Fatalf("expected all memos valid after first render")
	}
	initialIssues := len(a.issuesCache.items)
	if initialIssues < 2 {
		t.Fatalf("got %d issues, want >= 2", initialIssues)
	}

	// In-place slice shrink on Snapshot must invalidate issues memo.
	a.Snapshot.MCP = a.Snapshot.MCP[:1]
	a.NotifyAll()
	tester.Frame()
	if len(a.issuesCache.items) != initialIssues-1 {
		t.Fatalf("after in-place Snapshot.MCP shrink: got %d issues, want %d", len(a.issuesCache.items), initialIssues-1)
	}

	// Adding a project with a missing pinned version invalidates issues memo.
	a.Projects = []projects.Project{
		{
			Dir: "/tmp/web",
			Requirements: []projects.Requirement{
				{Tool: "node", Want: "20.0.0", File: ".nvmrc"},
			},
		},
	}
	a.NotifyAll()
	tester.Frame()
	if len(a.issuesCache.items) <= initialIssues-1 {
		t.Fatalf("after adding project with missing pin: got %d issues, want > %d", len(a.issuesCache.items), initialIssues-1)
	}

	// Updating PackageUpdates overlay invalidates updateGroups memo.
	beforeUpdates := len(a.updatesCache.groups)
	a.PackageUpdates = map[string]inventory.PackageManager{
		"/opt/homebrew/bin/brew": {
			ID:           "brew",
			Name:         "Homebrew",
			Path:         "/opt/homebrew/bin/brew",
			UpdatesKnown: true,
			Packages: []inventory.SystemPackage{
				{Name: "ripgrep", Version: "14.0.0", Available: "14.1.0"},
			},
		},
	}
	a.NotifyAll()
	tester.Frame()
	if len(a.updatesCache.groups) == beforeUpdates {
		t.Fatalf("after setting PackageUpdates: groups stayed %d, expected cache invalidation", beforeUpdates)
	}

	// Pinning the package invalidates updateGroups memo again.
	a.UpdatesPinned = []string{"pkg:/opt/homebrew/bin/brew:ripgrep"}
	prevKey := a.updatesCache.key
	a.NotifyAll()
	tester.Frame()
	if a.updatesCache.key == prevKey {
		t.Fatalf("expected UpdatesPinned change to change updatesCache key")
	}

	// Changing CleanupExclude invalidates candidates memo.
	prevCandKey := a.candidatesCache.key
	a.CleanupExclude = []string{"/opt/node18"}
	a.NotifyAll()
	tester.Frame()
	if a.candidatesCache.key == prevCandKey {
		t.Fatalf("expected CleanupExclude change to change candidatesCache key")
	}
}

func TestPackageIconsCanceledOnHideAndRouteLeave(t *testing.T) {
	candidates := []struct {
		mgr inventory.PackageManager
		pkg inventory.SystemPackage
	}{
		{
			mgr: inventory.PackageManager{ID: "brew", Name: "Homebrew", Path: "/opt/homebrew/bin/brew"},
			pkg: inventory.SystemPackage{Name: "firefox", Version: "130.0", Kind: "cask"},
		},
		{
			mgr: inventory.PackageManager{ID: "flatpak", Name: "Flatpak", Path: "/usr/bin/flatpak"},
			pkg: inventory.SystemPackage{Name: "org.mozilla.firefox", Version: "130.0"},
		},
		{
			mgr: inventory.PackageManager{ID: "winget", Name: "WinGet", Path: `C:\Windows\System32\winget.exe`},
			pkg: inventory.SystemPackage{Name: "Mozilla.Firefox", Version: "130.0"},
		},
	}

	var chosenMgr inventory.PackageManager
	found := false
	for _, cand := range candidates {
		if pkgmgr.PackageIconKey(cand.mgr, cand.pkg) != "" {
			chosenMgr = cand.mgr
			chosenMgr.Packages = []inventory.SystemPackage{cand.pkg}
			found = true
			break
		}
	}
	if !found {
		t.Skip("no OS-supported native package icon key on this platform")
	}

	a := NewApp()
	a.Snapshot = &inventory.Snapshot{
		Tools: []inventory.ToolState{
			{
				Tool:            "packages",
				PackageManagers: []inventory.PackageManager{chosenMgr},
			},
		},
	}

	var loads, cancels int
	a.LoadPackageIcons = func(reqs []PackageIconRequest, onBatch func(map[string]ui.ImageSource)) func() {
		loads++
		return func() { cancels++ }
	}

	a.router.Push(packagesManagerPath(chosenMgr.Path))
	a.syncPackages()
	if loads != 1 || cancels != 0 {
		t.Fatalf("after entering manager: loads=%d cancels=%d, want 1, 0", loads, cancels)
	}

	// Hiding the window cancels the in-flight icon loader.
	a.SetWindowHidden(true)
	if cancels != 1 {
		t.Fatalf("after SetWindowHidden(true): cancels=%d, want 1", cancels)
	}

	// Showing resumes loading; leaving the route cancels it again.
	a.SetWindowHidden(false)
	if loads != 2 {
		t.Fatalf("after SetWindowHidden(false): loads=%d, want 2", loads)
	}
	a.router.Push(overview.path)
	a.syncPackages()
	if cancels != 2 {
		t.Fatalf("after leaving manager route: cancels=%d, want 2", cancels)
	}
}

func TestOverviewResourcesSignature(t *testing.T) {
	base := &sysmon.Snapshot{
		CPU: sysmon.CPUSnapshot{Total: 14.2},
		Memory: sysmon.MemorySnapshot{
			Used:        8 * 1024 * 1024 * 1024,
			Total:       16 * 1024 * 1024 * 1024,
			UsedPercent: 50.1,
			Pressure:    sysmon.PressureNormal,
		},
		Disk: sysmon.DiskSnapshot{
			Free:        120 * 1000 * 1000 * 1000,
			Total:       500 * 1000 * 1000 * 1000,
			UsedPercent: 76.0,
		},
	}
	same := *base
	same.CPU.Total = 14.4 // rounds to 14%, same visible text
	if OverviewResourcesSignature(base) != OverviewResourcesSignature(&same) {
		t.Fatalf("minor sub-integer CPU noise changed Overview signature")
	}
	changed := *base
	changed.CPU.Total = 15.1 // rounds to 15%
	if OverviewResourcesSignature(base) == OverviewResourcesSignature(&changed) {
		t.Fatalf("visible CPU percentage change produced identical Overview signature")
	}
}

func TestEvictLeftRouteCaches(t *testing.T) {
	a := &App{}
	a.pkgIcons = map[string]ui.ImageSource{"k": nil}
	a.pkg.tableCache = pkgTableMemo{valid: true}
	a.skillFileCache = map[string]*skillFileRead{"s": {}}
	a.globalPreviewCache = map[string]*globalMarkdownCache{"g": {}}
	a.cluster.cache = map[string]kube.Cluster{"pods": {}}
	a.modelDetails = map[string]*modelDetailState{"ollama:llama3": {}}
	a.dbView.tables = []dbview.TableInfo{{Name: "users"}}

	a.evictLeftRouteCaches(packagesManagerPage, overview.path)
	if a.pkgIcons != nil || a.pkg.tableCache.valid {
		t.Fatalf("leaving packagesManagerPage did not evict pkgIcons/tableCache")
	}
	a.evictLeftRouteCaches(skillsPage, overview.path)
	if a.skillFileCache != nil {
		t.Fatalf("leaving skillsPage did not evict skillFileCache")
	}
	a.evictLeftRouteCaches(instructionsPage, overview.path)
	if a.globalPreviewCache != nil {
		t.Fatalf("leaving instructionsPage did not evict globalPreviewCache")
	}
	a.evictLeftRouteCaches(kubeClusterPage, overview.path)
	if a.cluster.cache != nil {
		t.Fatalf("leaving kubeClusterPage did not evict cluster.cache")
	}
	a.evictLeftRouteCaches(modelsPage, overview.path)
	if a.modelDetails != nil {
		t.Fatalf("leaving modelsPage did not evict modelDetails")
	}
	a.evictLeftRouteCaches(dbViewPage, overview.path)
	if len(a.dbView.tables) != 0 {
		t.Fatalf("leaving dbViewPage did not evict idle dbView tables")
	}
}
