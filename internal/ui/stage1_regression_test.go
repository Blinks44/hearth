package ui

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/aiquota"
	"github.com/Blinks44/hearth/internal/docker"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/projects"
	"github.com/Blinks44/hearth/internal/sysmon"
	"github.com/Blinks44/hearth/locales"
)

func withLocale(t *testing.T, lang string) {
	t.Helper()
	i18n.SetLocaleFunc(func() string { return lang })
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
}

// Package Managers: timeout shows friendly banner (not raw error or "Everything
// looks healthy"), keeps stale cached packages visible, toggles Details, and
// wires Retry across desktop and narrow widths in en/ru/de/fr.
func TestStage1PackageManagerTimeoutAndStaleCache(t *testing.T) {
	fetchedAt := time.Date(2026, 11, 29, 14, 15, 0, 0, time.Local)
	for _, lang := range []string{"en", "ru", "de", "fr"} {
		t.Run(lang, func(t *testing.T) {
			withLocale(t, lang)
			a := NewApp()
			a.Home = home
			retried := 0
			a.RetryPackages = func() { retried++ }
			mgr := inventory.PackageManager{
				ID:        "brew",
				Name:      "Homebrew",
				Path:      "/opt/homebrew/bin/brew",
				Version:   "4.5.0",
				Stale:     true,
				FetchedAt: fetchedAt,
				Warnings:  []string{"brew info --json=v2 --installed: context deadline exceeded"},
				Packages: []inventory.SystemPackage{
					{Name: "ripgrep", Version: "14.1.1", Kind: "formula"},
					{Name: "jq", Version: "1.7.1", Kind: "formula"},
				},
			}
			a.Snapshot = &inventory.Snapshot{
				Taken: time.Unix(1_000_000, 0),
				Tools: []inventory.ToolState{{
					Tool:            "packages",
					PackageManagers: []inventory.PackageManager{mgr},
				}},
			}
			a.packageManager = mgr.Path
			a.pkg.view = pkgViewOverview
			a.router.Push(packagesManagerPath(mgr.Path))

			for _, sz := range [][2]int{{1280, 820}, {1000, 680}} {
				tt := ui.NewTester(a.View, float32(sz[0]), float32(sz[1]))
				a.NotifyAll()
				tt.Advance(time.Second)

				if tt.HasText(locales.PkgNoAttention()) {
					t.Errorf("%s %dx%d: timed-out manager must not show PkgNoAttention", lang, sz[0], sz[1])
				}
				hasTexts(t, tt,
					locales.PkgTimeoutTitle("Homebrew"),
					locales.PkgRetry(),
				)
				if sz[0] >= 1200 {
					hasTexts(t, tt, locales.PkgFreshnessStale(fetchedAt.Local().Format("15:04")))
				}
				// Raw error string stays hidden until Details is expanded.
				if tt.HasText("context deadline exceeded") {
					t.Errorf("%s: raw timeout error should stay collapsed until Details is clicked", lang)
				}
			}

			// Interactive check on desktop size: Details expands raw warning, Retry triggers callback.
			tt := ui.NewTester(a.View, 1280, 820)
			tt.Advance(time.Second)
			if err := tt.Click(locales.PkgProbeDetails()); err != nil {
				t.Fatalf("%s: click Details: %v", lang, err)
			}
			tt.Frame()
			if !tt.HasText("brew info --json=v2 --installed: context deadline exceeded") {
				t.Errorf("%s: raw details not shown after clicking Details: %q", lang, tt.Texts())
			}
			if err := tt.Click(locales.PkgRetry()); err != nil {
				t.Fatalf("%s: click Retry: %v", lang, err)
			}
			tt.Frame()
			if retried != 1 {
				t.Errorf("%s: Retry count = %d, want 1", lang, retried)
			}

			// Packages list keeps showing cached rows with stale footer note.
			a.pkg.view = pkgViewPackages
			a.NotifyAll()
			tt.Frame()
			hasTexts(t, tt, "ripgrep", "jq", locales.PkgShownCached(2, 2, fetchedAt.Local().Format("15:04")))
		})
	}
}

// Resources: disk pressure color thresholds and Russian layout at 1280x820 / 1000x680.
func TestStage1ResourcesDiskPressureAndRussianLayout(t *testing.T) {
	if got := resourcesDiskPressure(8); got != sysmon.PressureNormal {
		t.Errorf("8%% used = %v, want PressureNormal (green)", got)
	}
	if got := resourcesDiskPressure(78); got != sysmon.PressureWarning {
		t.Errorf("78%% used = %v, want PressureWarning (amber)", got)
	}
	if got := resourcesDiskPressure(93); got != sysmon.PressureCritical {
		t.Errorf("93%% used = %v, want PressureCritical (red)", got)
	}

	withLocale(t, "ru")
	a := NewApp()
	a.Home = home
	a.Snapshot = calmSnapshot()
	snap := sampleResourcesSnapshot(time.Unix(1_000_000, 0), 5, true)
	snap.Disk = sysmon.DiskSnapshot{
		Mount:       "/",
		Label:       "Macintosh HD",
		FileSystem:  "APFS",
		Total:       500 << 30,
		Used:        40 << 30,
		Free:        460 << 30,
		UsedPercent: 8.0,
	}
	a.Resources = snap
	a.router.Push(resourcesPage)

	for _, sz := range [][2]int{{1280, 820}, {1000, 680}} {
		tt := ui.NewTester(a.View, float32(sz[0]), float32(sz[1]))
		a.NotifyAll()
		tt.Advance(time.Second)
		hasTexts(t, tt, locales.ResourcesCpuNow(), locales.ResourcesPressureNormal())
		nowPos, ok := tt.Find(locales.ResourcesCpuNow())
		if !ok {
			t.Fatalf("%dx%d: missing %q", sz[0], sz[1], locales.ResourcesCpuNow())
		}
		if nowPos.X <= 0 || nowPos.X >= float32(sz[0])-12 {
			t.Errorf("%dx%d: CPU axis 'now' label clipped at x=%.1f", sz[0], sz[1], nowPos.X)
		}
	}
}

// Overview, Install, and Sidebar: single-line Install button & no "...." artifact,
// Install horizontal category bar + checkboxes, and non-clipped Russian sidebar footer.
func TestStage1OverviewInstallAndSidebar(t *testing.T) {
	longExplain := "The terminal runs Homebrew Node while apps outside the terminal run an older system copy. Open PATH to align both."
	if got := shortIssueExplain(longExplain); got != "The terminal runs Homebrew Node while apps outside the terminal run an older system copy." {
		t.Errorf("shortIssueExplain(long) = %q", got)
	}

	withLocale(t, "ru")
	a := NewApp()
	a.Home = home
	a.Snapshot = calmSnapshot()
	tt := ui.NewTester(a.View, 1280, 820)
	a.Snapshot.Taken = time.Unix(1_000_000, 0).Add(-12 * time.Minute)
	a.NotifyAll()
	tt.Frame()

	hasTexts(t, tt, "Проверено 12 мин назад", locales.InstallTitle())
	footerPos, ok := tt.Find("Проверено 12 мин назад")
	if !ok || footerPos.X >= 220 {
		t.Errorf("sidebar footer position invalid: ok=%v pos=%+v", ok, footerPos)
	}

	// Open Install page at narrow width and verify categories & rows render cleanly.
	a.router.Push(setupPage)
	ttNarrow := ui.NewTester(a.View, 1000, 680)
	a.NotifyAll()
	ttNarrow.Advance(time.Second)
	hasTexts(t, ttNarrow, locales.InstallTitle(), locales.TabAll())
}

// Instructions, Quotas, Agents, Docker Containers, Project Detail,
// and PATH sidebar badge counter consistency.
func TestStage1CountersAndDetectionConsistency(t *testing.T) {
	// 1. Instructions: count only projects that actually have instruction files; no empty GLOBAL + "Show more".
	a := NewApp()
	a.Home = home
	a.Snapshot = calmSnapshot()
	a.Snapshot.Agents = []inventory.Agent{
		{ID: "claude", Instructions: &inventory.GlobalInstructions{State: "missing"}},
		{ID: "cursor", Instructions: &inventory.GlobalInstructions{State: "missing"}},
	}
	a.Projects = []projects.Project{
		{Dir: filepath.Join(home, "work", "with-rules"), Instructions: projects.Instructions{
			Claude: projects.InstructionFile{Path: "CLAUDE.md", Text: "Use gofmt\n", Exists: true},
		}},
		{Dir: filepath.Join(home, "work", "empty-1")},
		{Dir: filepath.Join(home, "work", "empty-2")},
	}
	if got := a.projectsWithInstructions(); got != 1 {
		t.Fatalf("projectsWithInstructions() = %d, want 1", got)
	}
	a.router.Push(instructionsPage)
	tt := ui.NewTester(a.View, 1280, 820)
	a.NotifyAll()
	tt.Advance(time.Second)
	if tt.HasText(strings.ToUpper(locales.InstructionsGlobal())) {
		t.Errorf("empty GLOBAL section header should not render when no global files exist: %q", tt.Texts())
	}

	// 2. Quotas: 0 connected providers hides pacing legend & empty Upcoming resets, shows empty-state card.
	a.Quotas = &aiquota.Snapshot{
		CheckedAt: time.Unix(1_000_000, 0),
		Providers: []aiquota.ProviderQuota{
			{Provider: aiquota.ProviderClaude, Name: "Claude Code", Installed: true, Status: aiquota.StatusSignedOut},
			{Provider: aiquota.ProviderCodex, Name: "Codex", Installed: false, Status: aiquota.StatusNotFound},
		},
	}
	a.router.Push(quotasPage)
	a.NotifyAll()
	tt.Advance(time.Second)
	hasTexts(t, tt, locales.QuotasNoConnectedTitle(), locales.QuotasStatAfterSignIn(), locales.QuotasStatOfFound(1))
	if tt.HasText(locales.QuotasRightUpcomingTitle()) {
		t.Errorf("empty Upcoming resets card should be hidden when 0 providers are connected")
	}

	// 3. Agents: KPI MCP count ignores MCP servers attached to unfound agents.
	a.Snapshot.Agents = []inventory.Agent{
		{ID: "cursor", App: "/Applications/Cursor.app", AppVersion: "1.7.2"},
		{ID: "claude"}, // not found
	}
	a.Snapshot.MCP = []inventory.MCPServer{
		{Name: "orphan-mcp", Agent: "claude", Transport: "stdio", Command: "npx"},
	}
	a.router.Push("/ai/agents")
	a.NotifyAll()
	tt.Advance(time.Second)
	texts := tt.Texts()
	if idx := slices.Index(texts, "MCP"); idx >= 0 && idx > 0 && texts[idx-1] == "1" {
		t.Errorf("Agents KPI counted MCP server from unfound agent: %q", texts)
	}

	// 4. Docker Containers: tab counts and footer count reflect real Docker containers (unstarted Compose stacks are labeled Not started).
	a.Snapshot = colimaSnapshot()
	a.Projects = []projects.Project{{
		Dir:   filepath.Join(home, "work", "idle-stack"),
		Files: []string{"compose.yaml"},
	}}
	a.WatchDocker = (&engineWatches{}).watch
	var receive func([]docker.Container, error, error)
	a.WatchDockerContainers = func(_ docker.Target, got func([]docker.Container, error, error)) func() {
		receive = got
		return func() {}
	}
	a.engine.view = dockerContainers
	a.router.Push(dockerEnginePath("colima"))
	a.NotifyAll()
	tt.Advance(time.Second)
	eng := colimaEngine()
	a.engine.data = &eng
	a.NotifyAll()
	tt.Frame()
	runningCt := docker.Container{
		ID:    strings.Repeat("c", 64),
		Name:  "active-web",
		Image: "nginx",
	}
	runningCt.State.Status = "running"
	receive([]docker.Container{runningCt}, nil, nil)
	tt.Frame()
	hasTexts(t, tt, locales.DockerContainersCount(1, 1), locales.DockerComposeNotStarted())

	// 5. Project Detail: Run & Services count includes project scripts.
	p := projects.Project{
		Dir: filepath.Join(home, "work", "web"),
		Scripts: []projects.Script{
			{Name: "dev", Command: "vite"},
			{Name: "build", Command: "vite build"},
			{Name: "test", Command: "vitest"},
		},
	}
	if got := a.projectServicesCount(p); got != 3 {
		t.Errorf("projectServicesCount with 3 scripts = %d, want 3", got)
	}

	// 6. PATH sidebar badge matches pathProblemCount on the PATH page.
	a.Snapshot = calmSnapshot()
	a.Snapshot.TerminalPath = []inventory.PathEntry{
		{Dir: filepath.Join(t.TempDir(), "missing-a"), Missing: true},
		{Dir: filepath.Join(t.TempDir(), "missing-b"), Missing: true},
	}
	a.router.Push(pathPage)
	a.NotifyAll()
	tt.Advance(time.Second)
	pathTexts := tt.Texts()
	idx := slices.Index(pathTexts, locales.PathTitle())
	if idx < 0 || idx+1 >= len(pathTexts) || pathTexts[idx+1] != "2" {
		t.Errorf("PATH sidebar badge should match 2 missing entries, got around %q", pathTexts)
	}
}
