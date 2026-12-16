package ui

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/aiquota"
	"github.com/Blinks44/hearth/internal/containerlog"
	"github.com/Blinks44/hearth/internal/docker"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/projects"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/internal/sysmon"
	"github.com/Blinks44/hearth/internal/versions"
	"github.com/Blinks44/hearth/locales"
)

func TestStage5OverviewPinsCapsResourcesAndQuotas(t *testing.T) {
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })

	now := time.Unix(1_000_000, 0)
	tools := []inventory.ToolState{
		{Tool: "node", Installations: []inventory.Installation{{Tool: "node", Version: "22.12.0", Path: "/opt/homebrew/bin/node", OnPath: 1, InGUI: 1}}},
		{Tool: "go", Installations: []inventory.Installation{{Tool: "go", Version: "1.27.3", Path: "/opt/homebrew/bin/go", OnPath: 1, InGUI: 1}}},
		{Tool: "python", Installations: []inventory.Installation{{Tool: "python", Version: "3.13.1", Path: "/opt/homebrew/bin/python3", OnPath: 1, InGUI: 1}}},
		{Tool: "rust", Installations: []inventory.Installation{{Tool: "rust", Version: "1.85.0", Path: "/Users/me/.cargo/bin/rustc", OnPath: 1, InGUI: 1}}},
		{Tool: "php", Installations: []inventory.Installation{{Tool: "php", Version: "8.4.3", Path: "/opt/homebrew/bin/php", OnPath: 1, InGUI: 1}}},
		{Tool: "ruby", Installations: []inventory.Installation{{Tool: "ruby", Version: "3.4.1", Path: "/opt/homebrew/bin/ruby", OnPath: 1, InGUI: 1}}},
		{Tool: "java", Installations: []inventory.Installation{{Tool: "java", Version: "23.0.1", Path: "/opt/homebrew/bin/java", OnPath: 1, InGUI: 1}}},
		{Tool: "bun", Installations: []inventory.Installation{{Tool: "bun", Version: "1.2.5", Path: "/Users/me/.bun/bin/bun", OnPath: 1, InGUI: 1}}},
		{Tool: "deno", Installations: []inventory.Installation{{Tool: "deno", Version: "2.2.0", Path: "/opt/homebrew/bin/deno", OnPath: 1, InGUI: 1}}},
		{Tool: "zig", Installations: []inventory.Installation{{Tool: "zig", Version: "0.14.0", Path: "/opt/homebrew/bin/zig", OnPath: 1, InGUI: 1}}},
	}
	projs := make([]projects.Project, 6)
	for i := range projs {
		projs[i] = projects.Project{
			Dir:     filepath.Join(home, "dev", fmt.Sprintf("proj-%d", i+1)),
			Changed: now.Add(-time.Duration(i+1) * time.Hour),
		}
	}

	settingsSaved := 0
	a := NewApp()
	a.Home = home
	a.StartHidden = true
	a.OnSettings = func() { settingsSaved++ }
	a.Projects = projs
	a.Snapshot = &inventory.Snapshot{
		Taken: now,
		Tools: tools,
		Sessions: []inventory.AgentSession{
			{Agent: "claude", ID: "s1", Modified: now, Usage: []inventory.TokenUsage{
				{Day: now.Format("2006-01-02"), Model: "claude-sonnet-4-5", Input: 400_000, Output: 50_000},
			}},
		},
	}
	a.Resources = &sysmon.Snapshot{
		Taken: now,
		CPU:   sysmon.CPUSnapshot{Total: 22},
		Memory: sysmon.MemorySnapshot{
			Total:       24 << 30,
			Used:        14 << 30,
			UsedPercent: 58,
		},
		Disk: sysmon.DiskSnapshot{
			Total:       512 << 30,
			Used:        100 << 30,
			Free:        412 << 30,
			UsedPercent: 20,
		},
	}
	a.Quotas = &aiquota.Snapshot{
		CheckedAt: now,
		Providers: []aiquota.ProviderQuota{
			{Provider: aiquota.ProviderClaude, Name: "Claude Code", Status: aiquota.StatusOK, Windows: []aiquota.QuotaWindow{{Kind: aiquota.WindowSession, Used: 34}}},
			{Provider: aiquota.ProviderCodex, Name: "Codex", Status: aiquota.StatusOK, Windows: []aiquota.QuotaWindow{{Kind: aiquota.WindowWeekly, Used: 62}}},
			{Provider: aiquota.ProviderCopilot, Name: "Copilot", Status: aiquota.StatusOK, Windows: []aiquota.QuotaWindow{{Kind: aiquota.WindowMonthly, Used: 18}}},
			{Provider: aiquota.ProviderCursor, Name: "Cursor", Status: aiquota.StatusOK, Windows: []aiquota.QuotaWindow{{Kind: aiquota.WindowMonthly, Used: 81}}},
		},
	}

	for _, loc := range []string{"en", "ru"} {
		i18n.SetLocaleFunc(func() string { return loc })
		for _, dims := range [][2]int{{1280, 820}, {1000, 680}} {
			tt := ui.NewTester(a.View, float32(dims[0]), float32(dims[1]))
			tt.Advance(time.Second)

			// Projects card caps at top 4 (proj-1..4 shown, proj-5..6 hidden behind All projects).
			hasTexts(t, tt, "proj-1", "proj-4", locales.OverviewSystemResources(), locales.OverviewAiQuotasTitle(), locales.OverviewDetails())
			if tt.HasText("proj-5") || tt.HasText("proj-6") {
				t.Fatalf("loc=%s %dx%d: expected top-4 projects cap on Overview", loc, dims[0], dims[1])
			}
			// AI quotas card caps at top 3 providers (highest usage first) + overflow badge.
			hasTexts(t, tt, "Claude Code", "Codex", "Cursor", locales.OverviewMoreQuotas(1))
			if tt.HasText("Copilot") {
				t.Fatalf("loc=%s %dx%d: expected top-3 AI quotas cap on Overview", loc, dims[0], dims[1])
			}
			// Quotas header title and Details link must not overlap, and quota rows must stretch full width (not center/collapse).
			qTitle, okTitle := tt.Find(locales.OverviewAiQuotasTitle())
			qLink, okLink := tt.Find(locales.OverviewDetails())
			if !okTitle || !okLink || qTitle.X+qTitle.W > qLink.X {
				t.Fatalf("loc=%s %dx%d: quotas header overlap/missing: title=(%+v,%v) link=(%+v,%v)", loc, dims[0], dims[1], qTitle, okTitle, qLink, okLink)
			}
			qName, okName := tt.Find("Claude Code")
			qPct, okPct := tt.Find("66%")
			if !okName || !okPct || qPct.X-qName.X < 100 {
				t.Fatalf("loc=%s %dx%d: quota row collapsed/centered: name=(%+v,%v) pct=(%+v,%v)", loc, dims[0], dims[1], qName, okName, qPct, okPct)
			}
			// Tools cap at 8 with expand toggle for all 10.
			hasTexts(t, tt, locales.OverviewAllTools(10))
		}
	}

	// Pinning a tool persists via OnSettings and moves it into OverviewPinnedTools.
	i18n.SetLocaleFunc(func() string { return "en" })
	tt := ui.NewTester(a.View, 1280, 820)
	tt.Advance(time.Second)
	a.toggleOverviewToolPin("zig")
	tt.Frame()
	if !slices.Contains(a.OverviewPinnedTools, "zig") || settingsSaved == 0 {
		t.Fatalf("OverviewPinnedTools = %v saved=%d, want zig persisted", a.OverviewPinnedTools, settingsSaved)
	}
	hasTexts(t, tt, "zig", locales.OverviewPinnedCount(1), locales.OverviewUnpinTool())
}

func TestStage5ProjectsGitComposeEnvAndScripts(t *testing.T) {
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })

	env := gitPlanEnv(t)
	dir := filepath.Join(t.TempDir(), "planeta")
	var gitOps []ops.GitOpRequest
	var ranInTerminalDir string
	var ranInTerminalArgv []string

	a := NewApp()
	a.Home = home
	a.Shell = &fakeShell{}
	a.RunScriptInTerminal = func(d string, argv []string, done func(error)) {
		ranInTerminalDir = d
		ranInTerminalArgv = argv
		done(nil)
	}
	a.BuildPlan = func(build func(sysenv.Env, ops.Terminal) (ops.Plan, error), done func(ops.Plan, error)) {
		p, err := build(env, nil)
		done(p, err)
	}
	a.ListProjectGitBranches = func(_ string, done func(projects.GitBranchList, error)) {
		done(projects.GitBranchList{
			Current:       "feat/ui",
			DefaultBranch: "master",
			DefaultBehind: 3,
			Local: []projects.GitBranch{
				{Name: "feat/ui", Current: true, Upstream: "origin/feat/ui", Ahead: 1},
				{Name: "master", Upstream: "origin/master", Behind: 3},
			},
			Remote: []projects.GitBranch{
				{Name: "release/1.3", Remote: true, Upstream: "origin/release/1.3"},
			},
		}, nil)
	}
	a.RunProjectGit = func(req ops.GitOpRequest, done func(ops.GitOpResult)) {
		gitOps = append(gitOps, req)
		done(ops.GitOpResult{OK: true})
	}
	a.StreamDockerLogs = func(docker.Logs, func([]containerlog.LogLine), func(error)) func() {
		return func() {}
	}
	a.WatchDockerResources = func(_ docker.Target, _ docker.ResourceKind, got func([]docker.Resource, error, error)) func() {
		got([]docker.Resource{
			{Name: "planeta_db_data", Driver: "local", Project: "planeta", Size: 42 << 20, Users: []docker.ResourceUser{{Name: "planeta-web-1", Active: true}}},
			{Name: "other_app_data", Driver: "local", Project: "other", Size: 10 << 20},
		}, nil, nil)
		return func() {}
	}
	a.RunScript = func(ops.ScriptSpec, func(int), func([]containerlog.LogLine), func(error)) func() {
		return func() {}
	}

	a.Snapshot = &inventory.Snapshot{
		Taken: time.Unix(1_000_000, 0),
		Tools: []inventory.ToolState{
			{Tool: "git", Installations: []inventory.Installation{{Tool: "git", Version: "2.49.0", Path: "/usr/bin/git", OnPath: 1}}},
			{
				Tool: "docker",
				Installations: []inventory.Installation{{
					Tool: "docker", Version: "28.0.4", Path: "/opt/homebrew/bin/docker", OnPath: 1,
				}},
				Docker: &inventory.DockerState{
					Selected: "colima",
					Contexts: []inventory.DockerContext{{
						Name: "colima", Local: true, Status: "available", Engine: "Colima", Endpoint: "unix:///var/run/docker.sock",
					}},
					ComposeContainers: []inventory.DockerPortContainer{
						{
							ID: strings.Repeat("a", 64), Name: "planeta-web-1", ComposeService: "web", Image: "nginx:alpine",
							ComposeProject: "planeta", ComposeDir: dir, Status: "running", Ports: []string{"8080"},
						},
						{
							ID: strings.Repeat("b", 64), Name: "planeta-migrate-1", ComposeService: "migrate", Image: "php:8.3",
							ComposeProject: "planeta", ComposeDir: dir, Status: "exited", StatusText: "Exited (0) 2 minutes ago",
						},
					},
				},
			},
		},
	}
	a.Projects = []projects.Project{
		{
			Dir:   dir,
			Files: []string{"compose.yaml", "Makefile"},
			Git: &projects.GitInfo{
				Branch: "feat/ui", Ahead: 1, Behind: 2, Upstream: "origin/feat/ui",
			},
			Env: &projects.EnvStatus{
				ExampleFile: ".env.example",
				EnvFile:     ".env",
				HasEnv:      true,
				MissingKeys: []string{"SENTRY_DSN", "APP_CACHE_TTL"},
			},
			Scripts: []projects.Script{
				{Name: "up", Source: "Makefile", Command: "docker compose up -d", Description: "Start local stack", Argv: []string{"make", "up"}},
				{Name: "shell", Source: "Makefile", Command: "docker compose exec -it web sh", Description: "Interactive container shell", Interactive: true, Argv: []string{"make", "shell"}},
			},
		},
		{
			Dir: filepath.Join(home, "dev", "idle-lib"),
			Git: &projects.GitInfo{Branch: "main"},
		},
	}

	// 1. Projects list: Running filter + branch search.
	a.router.Push("/projects")
	tt := ui.NewTester(a.View, 1280, 820)
	a.NotifyAll()
	tt.Advance(time.Second)
	hasTexts(t, tt, "planeta", "idle-lib", "feat/ui")
	if err := tt.Click(locales.ProjectsFilterRunning()); err != nil {
		t.Fatalf("click Running filter: %v", err)
	}
	tt.Frame()
	if !tt.HasText("planeta") || tt.HasText("idle-lib") {
		t.Fatalf("Running filter mismatch: %q", tt.Texts())
	}
	a.projectsTab = 0
	a.projectFilter = "feat/ui"
	a.NotifyAll()
	tt.Frame()
	if !tt.HasText("planeta") || tt.HasText("idle-lib") {
		t.Fatalf("branch search mismatch: %q", tt.Texts())
	}
	a.projectFilter = ""

	// 2. Project detail Run tab: Compose containers (including Completed (0)), script description + interactive badge, terminal action.
	a.router.Push(projectPath(dir))
	a.NotifyAll()
	tt.Advance(time.Second)
	hasTexts(t, tt,
		"web", "nginx:alpine", ":8080",
		"migrate", "php:8.3", locales.DockerContainerCompleted(),
		"Start local stack", "Interactive container shell", locales.ProjectScriptInteractiveHint(),
	)

	// Run-in-terminal action invokes RunScriptInTerminal.
	if err := tt.Click(locales.ProjectScriptOpenTerminal()); err != nil {
		t.Fatalf("click run in terminal: %v", err)
	}
	tt.Frame()
	if ranInTerminalDir != dir || len(ranInTerminalArgv) == 0 {
		t.Fatalf("RunScriptInTerminal = (%q, %v), want dir=%q", ranInTerminalDir, ranInTerminalArgv, dir)
	}

	// 3. Git pill popover: fetch and clean switch run directly; dirty switch opens ops.Plan confirmation.
	a.projectGit.open = true
	a.projectGit.dir = dir
	a.loadProjectGitBranches(dir)
	a.NotifyAll()
	tt.Frame()
	hasTexts(t, tt, "master", "release/1.3", locales.ProjectGitFetch(), locales.ProjectGitUpdateDefault("master"))
	if err := tt.Click(locales.ProjectGitFetch()); err != nil {
		t.Fatalf("click Fetch: %v", err)
	}
	tt.Frame()
	if len(gitOps) != 1 || gitOps[0].Action != ops.GitActionFetch {
		t.Fatalf("gitOps after fetch = %+v", gitOps)
	}

	// Dirty tree branch switch requires ops.Plan confirmation.
	a.Projects[0].Git.Dirty = true
	a.Projects[0].Git.Modified = 2
	a.runOrPlanProjectGit(a.Projects[0], ops.GitOpRequest{Dir: dir, Action: ops.GitActionSwitch, Branch: "master"}, true, 2)
	a.NotifyAll()
	tt.Frame()
	if a.op == nil || !a.op.open {
		t.Fatal("expected dirty-tree branch switch to open ops.Plan confirmation")
	}
	a.op = nil

	// 4. Environment tab: .env key-only diff + Compose volumes (only matching project volume).
	volWatchStopped := 0
	a.WatchDockerResources = func(_ docker.Target, _ docker.ResourceKind, got func([]docker.Resource, error, error)) func() {
		got([]docker.Resource{
			{Name: "planeta_db_data", Driver: "local", Project: "planeta", Size: 42 << 20, Users: []docker.ResourceUser{{Name: "planeta-web-1", Active: true}}},
			{Name: "other_app_data", Driver: "local", Project: "other", Size: 10 << 20},
		}, nil, nil)
		return func() { volWatchStopped++ }
	}
	a.projectGit.open = false
	a.projectTabDir = dir
	a.projectTab = 1
	a.NotifyAll()
	tt.Frame()
	hasTexts(t, tt, "SENTRY_DSN", "APP_CACHE_TTL", "planeta_db_data")
	if tt.HasText("other_app_data") {
		t.Fatalf("unrelated Docker volume leaked into project Environment tab")
	}

	// Navigating away from the project page must stop the volume watcher (no leak).
	a.router.Push("/projects")
	a.NotifyAll()
	tt.Frame()
	if volWatchStopped == 0 {
		t.Fatal("expected project volume watcher to stop when leaving project page")
	}
	a.router.Push(projectPath(dir))

	// 5. Verify RU locale & narrow 1000x680 render cleanly without panic.
	i18n.SetLocaleFunc(func() string { return "ru" })
	tt.Resize(1000, 680)
	a.projectTab = 0
	a.NotifyAll()
	tt.Frame()
	hasTexts(t, tt, "planeta", locales.ProjectTabRun(), locales.ProjectTabEnvironment())
}

func TestStage5UpdatesPinAndIgnore(t *testing.T) {
	settingsSaved := 0
	a := NewApp()
	a.Home = home
	a.OnSettings = func() { settingsSaved++ }
	a.Snapshot = &inventory.Snapshot{
		Taken: time.Unix(1_000_000, 0),
		Tools: []inventory.ToolState{
			{
				Tool: "node",
				Installations: []inventory.Installation{{
					Tool: "node", Version: "22.12.0", Path: "/opt/homebrew/bin/node", OnPath: 1,
					Source: inventory.Source{Kind: inventory.KindVersionManager, Manager: "fnm"},
				}},
			},
			{
				Tool: "packages",
				PackageManagers: []inventory.PackageManager{{
					ID: "brew", Name: "Homebrew", Path: "/opt/homebrew/bin/brew", UpdatesKnown: true,
					Packages: []inventory.SystemPackage{
						{Name: "ripgrep", Version: "14.1.0", Available: "14.1.1", Kind: "formula"},
					},
				}},
			},
		},
	}
	a.NodeVersions = &versions.Node{
		Releases: []versions.Release{
			{Version: "22.14.0", LTS: "Jod"},
		},
	}
	a.router.Push(updatesPage)
	tt := ui.NewTester(a.View, 1280, 820)
	a.NotifyAll()
	tt.Advance(time.Second)

	hasTexts(t, tt, "Node.js", "ripgrep", locales.UpdatesSegmentPinned())
	if got := a.updateCount(); got != "2" {
		t.Fatalf("initial updateCount = %q, want 2", got)
	}

	// Pin Node.js via row button -> excluded from active count & saved to settings.
	if err := tt.Click(locales.UpdatesPinVersion()); err != nil {
		t.Fatalf("click Pin version: %v", err)
	}
	tt.Frame()
	if got := a.updateCount(); got != "1" {
		t.Fatalf("updateCount after pin = %q, want 1", got)
	}
	if settingsSaved == 0 || !slices.Contains(a.UpdatesPinned, "tool:node") {
		t.Fatalf("UpdatesPinned not persisted: %v saved=%d", a.UpdatesPinned, settingsSaved)
	}

	// Ignore ripgrep 14.1.1 via row button -> active count drops to 0.
	if err := tt.Click(locales.UpdatesIgnoreRelease("14.1.1")); err != nil {
		t.Fatalf("click Ignore release: %v", err)
	}
	tt.Frame()
	if got := a.updateCount(); got != "0" {
		t.Fatalf("updateCount after pin+ignore = %q, want 0", got)
	}

	// Switch to Pinned & ignored tab and verify Reset all restores both.
	if err := tt.Click(locales.UpdatesSegmentPinned()); err != nil {
		t.Fatalf("click Pinned & ignored tab: %v", err)
	}
	tt.Frame()
	hasTexts(t, tt, locales.UpdatesResetAll(), locales.UpdatesUnpinVersion(), locales.UpdatesRestoreRelease())
	if err := tt.Click(locales.UpdatesResetAll()); err != nil {
		t.Fatalf("click Reset all: %v", err)
	}
	tt.Frame()
	if len(a.UpdatesPinned) != 0 || len(a.UpdatesIgnored) != 0 {
		t.Fatalf("reset all left pinned=%v ignored=%v", a.UpdatesPinned, a.UpdatesIgnored)
	}
	if got := a.updateCount(); got != "2" {
		t.Fatalf("updateCount after reset = %q, want 2", got)
	}
}

func TestStage5CleanupInlineExcludeAndRestore(t *testing.T) {
	now := time.Unix(1_000_000, 0)
	root := t.TempDir()
	projDir := filepath.Join(root, "work", "old-app")
	nmPath := filepath.Join(projDir, "node_modules")

	settingsSaved := 0
	a := NewApp()
	a.Home = root
	a.CleanupStaleDays = 30
	a.OnSettings = func() { settingsSaved++ }
	a.Snapshot = &inventory.Snapshot{Taken: now}
	a.Projects = []projects.Project{
		{Dir: projDir, Installs: []string{"node_modules"}, Changed: now.Add(-60 * 24 * time.Hour)},
	}
	a.Sizes = &inventory.Sizes{
		Taken: now,
		Paths: map[string]inventory.Usage{
			nmPath: {Bytes: 300 << 20},
		},
	}

	a.router.Push(cleanupPage)
	tt := ui.NewTester(a.View, 1280, 820)
	a.NotifyAll()
	tt.Advance(time.Second)
	hasTexts(t, tt, "old-app")

	// Inline exclude removes the project from Cleanup and surfaces Excluded folders chip.
	if err := tt.Click(locales.CleanupExcludeFolder()); err != nil {
		t.Fatalf("click inline exclude: %v", err)
	}
	tt.Frame()
	if tt.HasText("old-app") {
		t.Fatalf("excluded project still visible in Cleanup: %q", tt.Texts())
	}
	if len(a.CleanupExclude) != 1 || settingsSaved == 0 {
		t.Fatalf("CleanupExclude = %v saved=%d", a.CleanupExclude, settingsSaved)
	}
	hasTexts(t, tt, locales.CleanupExcludedChip(1))

	// Restoring the path brings the candidate back immediately.
	a.restoreCleanupExcludedPath(a.CleanupExclude[0])
	tt.Frame()
	hasTexts(t, tt, "old-app")
}

func TestStage5InstallFullSearchAndManagerPicker(t *testing.T) {
	orig := goos
	goos = "darwin"
	t.Cleanup(func() { goos = orig })

	a := NewApp()
	a.Home = home
	a.Snapshot = &inventory.Snapshot{
		Taken: time.Unix(1_000_000, 0),
		Tools: []inventory.ToolState{
			{Tool: "node", Installations: []inventory.Installation{{Tool: "node", Version: "22.12.0", Path: "/opt/homebrew/bin/node", OnPath: 1}}},
			{
				Tool: "packages",
				PackageManagers: []inventory.PackageManager{
					{ID: "brew", Name: "Homebrew", Path: "/opt/homebrew/bin/brew"},
					{ID: "npm", Name: "npm", Path: "/opt/homebrew/bin/npm"},
				},
			},
		},
	}

	a.router.Push(setupPage)
	tt := ui.NewTester(a.View, 1280, 820)
	a.NotifyAll()
	tt.Advance(time.Second)

	// Narrow to Languages category, then search "codex" (which is in Agents): full-catalog search must find it.
	a.setup.cat = catLanguages
	a.setup.query = "codex"
	a.NotifyAll()
	tt.Frame()
	hasTexts(t, tt, "Codex")

	// Manager picker overrides codex from brew to npm and flows into setupInput().
	if a.setup.managers == nil {
		a.setup.managers = map[string]string{}
	}
	a.setup.managers["codex"] = "npm"
	a.NotifyAll()
	tt.Frame()
	in := a.setupInput()
	if got := in.ManagerChoices["codex"]; got != "npm" {
		t.Fatalf("setupInput().ManagerChoices[codex] = %q, want npm", got)
	}
	hasTexts(t, tt, locales.SetupVia("npm"))
}
