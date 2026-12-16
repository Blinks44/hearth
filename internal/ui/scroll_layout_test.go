package ui

import (
	"fmt"
	"math"
	"strconv"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/dbview"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/store"
	"github.com/Blinks44/hearth/internal/sysmon"
	"github.com/Blinks44/hearth/locales"
)

func assertPinnedY(t *testing.T, label string, before, after ui.Rect) {
	t.Helper()
	if math.Abs(float64(after.Y-before.Y)) > 0.5 {
		t.Fatalf("%s moved vertically during inner scroll: before=%.2f after=%.2f", label, before.Y, after.Y)
	}
}

func assertScrolledUp(t *testing.T, label string, before, after ui.Rect) {
	t.Helper()
	if after.Y >= before.Y-40 {
		t.Fatalf("%s did not scroll upward: before=%.2f after=%.2f", label, before.Y, after.Y)
	}
}

func TestWorkingIslandKeepsHeaderAndToolbarPinned(t *testing.T) {
	t.Run("Ports", func(t *testing.T) {
		listeners := make([]inventory.DatabaseListener, 0, 25)
		for i := range 25 {
			port := strconv.Itoa(3000 + i)
			listeners = append(listeners, inventory.DatabaseListener{
				Port:    port,
				Address: "127.0.0.1",
				Process: fmt.Sprintf("worker-%02d", i),
				PID:     strconv.Itoa(4000 + i),
				Own:     true,
			})
		}
		a := NewApp()
		a.Home = home
		a.Snapshot = &inventory.Snapshot{
			Taken: time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC),
			Tools: []inventory.ToolState{{
				Tool:      "databases",
				Databases: &inventory.DatabaseState{Listeners: listeners},
			}},
		}
		a.router.Push(portsPage)
		tt := ui.NewTester(a.View, 1280, 820)
		tt.Advance(time.Second)

		tabBefore, ok := tt.Find(locales.PortsTabDevServers())
		if !ok {
			t.Fatal("missing Ports tab")
		}
		colBefore, ok := tt.Find(locales.PortsColPort())
		if !ok {
			t.Fatal("missing Ports column header")
		}
		rowBefore, ok := tt.Find("worker-02")
		if !ok {
			t.Fatal("missing worker-02 row")
		}

		tt.Scroll(ui.Point{X: rowBefore.X + 20, Y: 500}, 0, 320)
		tt.Advance(500 * time.Millisecond)

		tabAfter, ok := tt.Find(locales.PortsTabDevServers())
		if !ok {
			t.Fatal("missing Ports tab after scroll")
		}
		colAfter, ok := tt.Find(locales.PortsColPort())
		if !ok {
			t.Fatal("missing Ports column header after scroll")
		}
		rowAfter, ok := tt.Find("worker-02")
		if !ok {
			t.Fatal("missing worker-02 row after scroll")
		}

		assertPinnedY(t, "Ports tab bar", tabBefore, tabAfter)
		assertPinnedY(t, "Ports column header", colBefore, colAfter)
		assertScrolledUp(t, "Ports row", rowBefore, rowAfter)
	})

	t.Run("Cleanup", func(t *testing.T) {
		a := cleanupApp()
		cacheIDs := []string{
			"npm", "npm-npx", "pnpm", "yarn", "yarn-berry", "corepack", "bun", "node-gyp",
			"typescript", "deno", "cypress", "puppeteer", "electron", "uv", "pip", "poetry",
			"pre-commit", "brew", "mise", "golangci-lint", "cargo", "rustup", "gradle", "maven",
		}
		a.Sizes.Paths = make(map[string]inventory.Usage, len(cacheIDs))
		a.Sizes.Caches = make([]inventory.Cache, 0, len(cacheIDs))
		for i, id := range cacheIDs {
			p := fmt.Sprintf("%s/.cache/test-%02d-%s", home, i, id)
			a.Sizes.Paths[p] = inventory.Usage{Bytes: int64(25-i) * 100_000_000}
			a.Sizes.Caches = append(a.Sizes.Caches, inventory.Cache{ID: id, Path: p})
		}
		a.router.Push(cleanupPage)
		tt := ui.NewTester(a.View, 1280, 820)
		tt.Advance(time.Second)

		tabBefore, ok := tt.Find(locales.CleanupSortLargest())
		if !ok {
			t.Fatal("missing Cleanup sort control")
		}
		footerBefore, ok := tt.Find(locales.CleanupReadOnly())
		if !ok {
			t.Fatal("missing Cleanup pinned footer")
		}
		rowBefore, ok := tt.Find("~/.cache/test-02-pnpm")
		if !ok {
			t.Fatal("missing cleanup cache row")
		}

		tt.Scroll(ui.Point{X: rowBefore.X + 20, Y: 500}, 0, 320)
		tt.Advance(500 * time.Millisecond)

		tabAfter, ok := tt.Find(locales.CleanupSortLargest())
		if !ok {
			t.Fatal("missing Cleanup sort control after scroll")
		}
		footerAfter, ok := tt.Find(locales.CleanupReadOnly())
		if !ok {
			t.Fatal("missing Cleanup pinned footer after scroll")
		}
		rowAfter, ok := tt.Find("~/.cache/test-02-pnpm")
		if !ok {
			t.Fatal("missing cleanup cache row after scroll")
		}

		assertPinnedY(t, "Cleanup sort toolbar", tabBefore, tabAfter)
		assertPinnedY(t, "Cleanup read-only footer", footerBefore, footerAfter)
		assertScrolledUp(t, "Cleanup row", rowBefore, rowAfter)
	})

	t.Run("PATH", func(t *testing.T) {
		term := make([]inventory.PathEntry, 0, 30)
		for i := range 30 {
			term = append(term, inventory.PathEntry{
				Dir: fmt.Sprintf("/opt/tools/entry-%02d/bin", i),
			})
		}
		a := NewApp()
		a.Home = home
		a.Snapshot = &inventory.Snapshot{
			Taken:        time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC),
			TerminalPath: term,
			GUIPath:      term[:2],
		}
		a.router.Push(pathPage)
		tt := ui.NewTester(a.View, 1280, 820)
		tt.Advance(time.Second)

		colBefore, ok := tt.Find(locales.EnvPathDirectory())
		if !ok {
			t.Fatal("missing PATH Directory column header")
		}
		rowBefore, ok := tt.Find("/opt/tools/entry-02/bin")
		if !ok {
			t.Fatal("missing PATH entry-02 row")
		}

		tt.Scroll(ui.Point{X: rowBefore.X + 20, Y: 500}, 0, 320)
		tt.Advance(500 * time.Millisecond)

		colAfter, ok := tt.Find(locales.EnvPathDirectory())
		if !ok {
			t.Fatal("missing PATH Directory column header after scroll")
		}
		rowAfter, ok := tt.Find("/opt/tools/entry-02/bin")
		if !ok {
			t.Fatal("missing PATH entry-02 row after scroll")
		}

		assertPinnedY(t, "PATH column header", colBefore, colAfter)
		assertScrolledUp(t, "PATH row", rowBefore, rowAfter)
	})

	t.Run("SetupCatalog", func(t *testing.T) {
		g := goos
		t.Cleanup(func() { goos = g })
		goos = "darwin"

		a := NewApp()
		a.Home = home
		a.Snapshot = &inventory.Snapshot{
			Taken: time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC),
			Tools: []inventory.ToolState{
				{Tool: "node", Installations: []inventory.Installation{{Tool: "node", Version: "24.11.0", Path: "/opt/homebrew/bin/node", OnPath: 1}}},
				{Tool: "go", Installations: []inventory.Installation{{Tool: "go", Version: "1.27.3", Path: "/opt/homebrew/bin/go", OnPath: 1}}},
				{Tool: "packages", PackageManagers: []inventory.PackageManager{{ID: "brew", Name: "Homebrew", Path: "/opt/homebrew/bin/brew", Version: "4.5.0"}}},
			},
		}
		a.router.Push(setupPage)
		tt := ui.NewTester(a.View, 1280, 820)
		tt.Advance(time.Second)

		filterBefore, ok := tt.Find(locales.InstallFilterMissing())
		if !ok {
			t.Fatal("missing Install filter segment")
		}
		rowBefore, ok := tt.Find("Rust")
		if !ok {
			t.Fatal("missing Rust row in setup catalog")
		}

		tt.Scroll(ui.Point{X: rowBefore.X + 40, Y: 500}, 0, 320)
		tt.Advance(500 * time.Millisecond)

		filterAfter, ok := tt.Find(locales.InstallFilterMissing())
		if !ok {
			t.Fatal("missing Install filter segment after scroll")
		}
		rowAfter, ok := tt.Find("Rust")
		if !ok {
			t.Fatal("missing Rust row after scroll")
		}

		assertPinnedY(t, "Setup filter toolbar", filterBefore, filterAfter)
		assertScrolledUp(t, "Setup catalog row", rowBefore, rowAfter)
	})

	t.Run("Skills", func(t *testing.T) {
		skills := make([]inventory.Skill, 0, 25)
		for i := range 25 {
			name := fmt.Sprintf("skill-item-%02d", i)
			dir := fmt.Sprintf("%s/.agents/skills/%s", home, name)
			skills = append(skills, inventory.Skill{
				Name:        name,
				Description: "Skill description for " + name,
				Dir:         dir,
				Paths:       []inventory.SkillPath{{Path: dir, Agents: []string{"claude"}}},
			})
		}
		a := NewApp()
		a.Home = home
		a.Snapshot = &inventory.Snapshot{
			Taken:  time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC),
			Agents: []inventory.Agent{{ID: "claude", Installations: []inventory.Installation{{Tool: "claude", Path: "/bin/claude", OnPath: 1}}}},
			Skills: skills,
		}
		tt := openAI(t, a, skillsPage)

		tabBefore, ok := tt.Find("Claude Code")
		if !ok {
			t.Fatal("missing Skills agent filter")
		}
		rowBefore, ok := tt.Find("skill-item-02")
		if !ok {
			t.Fatal("missing skill-item-02 row")
		}

		tt.Scroll(ui.Point{X: rowBefore.X + 20, Y: 500}, 0, 320)
		tt.Advance(500 * time.Millisecond)

		tabAfter, ok := tt.Find("Claude Code")
		if !ok {
			t.Fatal("missing Skills agent filter after scroll")
		}
		rowAfter, ok := tt.Find("skill-item-02")
		if !ok {
			t.Fatal("missing skill-item-02 row after scroll")
		}

		assertPinnedY(t, "Skills filter toolbar", tabBefore, tabAfter)
		assertScrolledUp(t, "Skills row", rowBefore, rowAfter)
	})
}

func TestCanvasScrollTracksOffsetAndPinsTabs(t *testing.T) {
	t.Run("Settings", func(t *testing.T) {
		a := NewApp()
		a.Home = home
		a.Snapshot = calmSnapshot()
		a.router.Push(settings.path)
		tt := ui.NewTester(a.View, 1280, 520)
		tt.Advance(time.Second)

		tabBefore, ok := tt.Find(locales.SettingsTabGeneral())
		if !ok {
			t.Fatal("missing Settings General tab")
		}
		bodyBefore, ok := tt.Find(locales.SettingsAutoScanTitle())
		if !ok {
			t.Fatal("missing Settings AutoScan row")
		}
		if y := a.pageScrollState("settings-scroll").Y(); y > 0.5 {
			t.Fatalf("expected settings scroll at top initially, got %.2f", y)
		}

		tt.Scroll(ui.Point{X: bodyBefore.X + 40, Y: 420}, 0, 260)
		tt.Advance(500 * time.Millisecond)

		if y := a.pageScrollState("settings-scroll").Y(); y <= 0.5 {
			t.Fatalf("expected settings-scroll Y > 0.5 after scroll, got %.2f", y)
		}
		tabAfter, ok := tt.Find(locales.SettingsTabGeneral())
		if !ok {
			t.Fatal("missing Settings General tab after scroll")
		}
		bodyAfter, ok := tt.Find(locales.SettingsAutoScanTitle())
		if !ok {
			t.Fatal("missing Settings AutoScan row after scroll")
		}
		assertPinnedY(t, "Settings tab bar", tabBefore, tabAfter)
		assertScrolledUp(t, "Settings body card", bodyBefore, bodyAfter)
	})

	t.Run("Resources", func(t *testing.T) {
		now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
		snap := sampleResourcesSnapshot(now, 10, true)
		snap.Processes = make([]sysmon.ProcessInfo, 0, 25)
		for i := range 25 {
			snap.Processes = append(snap.Processes, sysmon.ProcessInfo{
				PID:      2000 + i,
				Name:     fmt.Sprintf("dev-proc-%02d", i),
				CPU:      float64(30 - i),
				MemBytes: uint64(25-i) * 64 * 1024 * 1024,
				Category: sysmon.CatDevServer,
				Own:      true,
			})
		}
		a := NewApp()
		a.Home = home
		a.Snapshot = calmSnapshot()
		a.Resources = snap
		a.router.Push(resourcesPage)
		tt := ui.NewTester(a.View, 1280, 820)
		tt.Advance(time.Second)

		cardBefore, ok := tt.Find(locales.ResourcesProcsTitle())
		if !ok {
			t.Fatal("missing Resources processes card title")
		}

		tt.Scroll(ui.Point{X: cardBefore.X + 40, Y: 500}, 0, 320)
		tt.Advance(500 * time.Millisecond)

		if y := a.pageScrollState("resources-scroll").Y(); y <= 0.5 {
			t.Fatalf("expected resources-scroll Y > 0.5 after scroll, got %.2f", y)
		}
		cardAfter, ok := tt.Find(locales.ResourcesProcsTitle())
		if !ok {
			t.Fatal("missing Resources processes card title after scroll")
		}
		assertScrolledUp(t, "Resources processes card", cardBefore, cardAfter)
		if math.Abs(float64(cardAfter.X-cardBefore.X)) > 0.5 {
			t.Fatalf("Resources card shifted horizontally on scroll: before=%.2f after=%.2f", cardBefore.X, cardAfter.X)
		}
	})

	t.Run("Usage", func(t *testing.T) {
		now := time.Unix(1_000_000, 0)
		a := usageApp(now)
		day := now.Format(time.DateOnly)
		for i := range 15 {
			dir := fmt.Sprintf("%s/dev/proj-%02d", home, i)
			a.Snapshot.Sessions = append(a.Snapshot.Sessions, inventory.AgentSession{
				Agent:    "claude",
				Dir:      dir,
				Size:     1e6,
				Modified: now,
				Usage:    []inventory.TokenUsage{{Day: day, Model: "claude-opus-5-5", Input: 5e5}},
			})
		}
		a.router.Push(usagePage)
		tt := ui.NewTester(a.View, 1280, 760)
		tt.Advance(time.Second)

		filterBefore, ok := tt.Find(locales.UsageMetricCost())
		if !ok {
			t.Fatal("missing Usage metric filter")
		}
		cardBefore, ok := tt.Find(locales.UsageByProject())
		if !ok {
			t.Fatal("missing Usage By project card")
		}

		tt.Scroll(ui.Point{X: cardBefore.X + 40, Y: 420}, 0, 320)
		tt.Advance(500 * time.Millisecond)

		if y := a.pageScrollState("usage-scroll").Y(); y <= 0.5 {
			t.Fatalf("expected usage-scroll Y > 0.5 after scroll, got %.2f", y)
		}
		filterAfter, ok := tt.Find(locales.UsageMetricCost())
		if !ok {
			t.Fatal("missing Usage metric filter after scroll")
		}
		cardAfter, ok := tt.Find(locales.UsageByProject())
		if !ok {
			t.Fatal("missing Usage By project card after scroll")
		}
		assertPinnedY(t, "Usage filter bar", filterBefore, filterAfter)
		assertScrolledUp(t, "Usage By project card", cardBefore, cardAfter)
	})
}

func TestScrollLayoutsNarrowViewport(t *testing.T) {
	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		name string
		path string
		want string
	}{
		{name: "Ports", path: portsPage, want: "Services & Ports"},
		{name: "Cleanup", path: cleanupPage, want: locales.CleanupTitle()},
		{name: "PATH", path: pathPage, want: locales.EnvPathOrder()},
		{name: "Skills", path: skillsPage, want: "Skills"},
		{name: "MCP", path: mcpPage, want: "MCP"},
		{name: "Instructions", path: instructionsPage, want: locales.InstructionsTitle()},
		{name: "Setup", path: setupPage, want: locales.InstallTitle()},
		{name: "Settings", path: settings.path, want: locales.SettingsTitle()},
		{name: "Resources", path: resourcesPage, want: locales.ResourcesCpuCardTitle()},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a := cleanupApp()
			a.Snapshot.TerminalPath = []inventory.PathEntry{{Dir: "/opt/homebrew/bin"}, {Dir: "/usr/bin"}}
			a.Snapshot.GUIPath = []inventory.PathEntry{{Dir: "/usr/bin"}}
			a.Snapshot.Agents = []inventory.Agent{{ID: "claude", Installations: []inventory.Installation{{Tool: "claude", Path: "/bin/claude", OnPath: 1}}}}
			a.Resources = sampleResourcesSnapshot(now, 8, false)
			a.router.Push(tc.path)
			tt := ui.NewTester(a.View, 1000, 680)
			tt.Advance(time.Second)
			if !tt.HasText(tc.want) {
				t.Fatalf("narrow %s missing %q: %q", tc.name, tc.want, tt.Texts())
			}
		})
	}
}

func TestHeaderStatusPillStandard(t *testing.T) {
	t.Run("DatabasesStagingRightAlignedWithPopover", func(t *testing.T) {
		a := NewApp()
		a.Home = home
		a.Snapshot = calmSnapshot()
		prof := store.DatabaseProfile{
			ID:         "pg-stg",
			Name:       "Planeta",
			Engine:     "postgres",
			Host:       "stg.planeta.internal",
			Port:       5432,
			DBName:     "planetadb_test",
			Env:        string(dbview.EnvStaging),
			AllowMCP:   true,
			SSHEnabled: true,
			SSHHost:    "bastion.planeta.internal",
			SSHUser:    "ops",
		}
		a.DatabaseProfiles = []store.DatabaseProfile{prof}
		a.OpenDatabaseSession = func(p store.DatabaseProfile, _ dbview.Credentials, done func(uint64, dbview.ServerOverview, []dbview.SchemaInfo, []dbview.TableInfo, error)) {
			done(1, dbview.ServerOverview{Engine: dbview.EnginePostgres, CurrentDatabase: p.DBName, CurrentSchema: "public"}, []dbview.SchemaInfo{{Name: "public", TableCount: 1}}, []dbview.TableInfo{{Schema: "public", Name: "account_deputy", Kind: "table"}}, nil)
		}
		a.openDatabaseProfile(prof, dbview.Credentials{})
		tt := ui.NewTester(a.View, 1280, 820)
		tt.Advance(time.Second)

		// Single right-aligned pill shows Staging +2; secondary flags do not crowd the header bar.
		hasTexts(t, tt, locales.DbEnvStaging(), "+2")
		if tt.HasText(locales.DbMCPRoPill()) {
			t.Fatalf("expected MCP pill collapsed into status popover at rest, got %q", tt.Texts())
		}

		crumb, ok := tt.Find("planetadb_test · public")
		if !ok {
			t.Fatal("missing database breadcrumb")
		}
		pill, ok := tt.Find(locales.DbEnvStaging())
		if !ok {
			t.Fatal("missing right-aligned Staging status pill")
		}
		if pill.Y >= 56 || pill.X < 900 || pill.X <= crumb.X+crumb.W {
			t.Fatalf("status pill should sit in the right status zone of the 56px header: crumb=%+v pill=%+v", crumb, pill)
		}

		// Clicking the status pill reveals MCP · RO, SSH target, address, and Edit connection action.
		if err := tt.Click(locales.DbEnvStaging()); err != nil {
			t.Fatalf("click status pill: %v", err)
		}
		tt.Frame()
		hasTexts(t, tt,
			locales.DbMCPRoPill(),
			"ops@bastion.planeta.internal",
			"stg.planeta.internal:5432",
			locales.DbOverviewEditProfile(),
		)
	})

	t.Run("DatabasesLocalQuietHeader", func(t *testing.T) {
		a := NewApp()
		a.Home = home
		a.Snapshot = calmSnapshot()
		prof := store.DatabaseProfile{
			ID:     "pg-dev",
			Name:   "DevPG",
			Engine: "postgres",
			Host:   "localhost",
			Port:   5432,
			DBName: "app",
			Env:    string(dbview.EnvLocal),
		}
		a.DatabaseProfiles = []store.DatabaseProfile{prof}
		a.OpenDatabaseSession = func(p store.DatabaseProfile, _ dbview.Credentials, done func(uint64, dbview.ServerOverview, []dbview.SchemaInfo, []dbview.TableInfo, error)) {
			done(2, dbview.ServerOverview{Engine: dbview.EnginePostgres, CurrentDatabase: p.DBName, CurrentSchema: "public"}, nil, nil, nil)
		}
		a.openDatabaseProfile(prof, dbview.Credentials{})
		tt := ui.NewTester(a.View, 1280, 820)
		tt.Advance(time.Second)

		if box, ok := tt.Find(locales.DbEnvLocal()); ok && box.Y < 56 {
			t.Fatalf("default safe Local DB should not show redundant Local pill in header: box=%+v", box)
		}
	})

	t.Run("PackageManagerReadOnlyRightAligned", func(t *testing.T) {
		a := NewApp()
		a.Home = home
		a.Snapshot = &inventory.Snapshot{
			Taken: time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC),
			Tools: []inventory.ToolState{{
				Tool: "packages",
				PackageManagers: []inventory.PackageManager{{
					ID:      "nix",
					Name:    "Nix",
					Path:    "/nix/var/nix/profiles/default/bin/nix",
					Version: "2.24.0",
				}},
			}},
		}
		a.router.Push(packagesManagerPath("/nix/var/nix/profiles/default/bin/nix"))
		tt := ui.NewTester(a.View, 1280, 820)
		tt.Advance(time.Second)

		pill, ok := tt.Find(locales.PkgReadOnlyLabel())
		if !ok {
			t.Fatal("missing Read-only status pill")
		}
		if pill.Y >= 56 || pill.X < 900 {
			t.Fatalf("Package Manager Read-only pill should sit in the right status zone of the 56px header: pill=%+v", pill)
		}
	})
}

// Font metrics vary across platforms. Scroll the pane under the target
// before clicking controls near the bottom of the standard window.
func scrollAndClick(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	if r, ok := tt.Find(label); ok && r.Y+r.H > 750 {
		tt.Scroll(ui.Point{X: r.X + r.W/2, Y: 400}, 0, r.Y-500)
		tt.Frame()
	}
	if err := tt.Click(label); err != nil {
		t.Fatal(err)
	}
}
