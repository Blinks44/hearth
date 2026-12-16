package ui

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/docker"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/kube"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/pkgmgr"
	"github.com/Blinks44/hearth/internal/projects"
	"github.com/Blinks44/hearth/internal/store"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/internal/sysmon"
	"github.com/Blinks44/hearth/locales"
)

func TestStage8ResourcesSearchAndDetail(t *testing.T) {
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })

	for _, lang := range []string{"en", "ru"} {
		t.Run(lang, func(t *testing.T) {
			i18n.SetLocaleFunc(func() string { return lang })
			a := NewApp()
			a.Home = home
			a.Snapshot = &inventory.Snapshot{
				Tools: []inventory.ToolState{
					{
						Tool: "databases",
						Databases: &inventory.DatabaseState{
							Listeners: []inventory.DatabaseListener{
								{Port: "5173", PID: "4201", Process: "node", Own: true},
							},
						},
					},
				},
			}
			a.Resources = &sysmon.Snapshot{
				Taken: time.Unix(1_000_000, 0),
				CPU: sysmon.CPUSnapshot{
					Total: 28, User: 20, System: 8,
					Cores: []sysmon.CoreUsage{{Index: 0, Label: "C1", Percent: 25}, {Index: 1, Label: "C2", Percent: 31}},
				},
				Memory: sysmon.MemorySnapshot{
					Total: 16 << 30, Used: 9 << 30, Available: 7 << 30, UsedPercent: 56, Pressure: sysmon.PressureNormal,
				},
				Disk: sysmon.DiskSnapshot{Mount: "/", Total: 500 << 30, Used: 200 << 30, Free: 300 << 30, UsedPercent: 40},
				Processes: []sysmon.ProcessInfo{
					{
						PID: 4201, PPID: 1200, Name: "node", Category: sysmon.CatDevServer,
						CPU: 14.5, MemBytes: 256 << 20, Threads: 11,
						CWD: home + "/code/shop", Project: "shop", Port: "5173", Ports: []string{"5173"}, Own: true,
						Args: []string{"node", "vite", "--port", "5173", "--token=[REDACTED]"},
					},
					{
						PID: 8812, PPID: 1, Name: "postgres", Category: sysmon.CatDatabase,
						CPU: 4.1, MemBytes: 180 << 20, Threads: 5,
						CWD: "/var/lib/postgresql", Port: "5432", Ports: []string{"5432"}, Own: true,
						Args: []string{"postgres", "-D", "/var/lib/postgresql"},
					},
				},
			}
			detailRead := 0
			a.ReadProcessDetail = func(pid int, done func(sysmon.ProcessDetail)) {
				detailRead = pid
				done(sysmon.ProcessDetail{
					PID:     pid,
					Threads: 11,
					CWD:     home + "/code/shop",
				})
			}

			for _, sz := range [][2]int{{1280, 820}, {1000, 680}} {
				tt := ui.NewTester(a.View, float32(sz[0]), float32(sz[1]))
				a.router.Push(resourcesPage)
				a.NotifyAll()
				tt.Advance(time.Second)

				// Filter by port to isolate node process.
				a.resourcesProcQuery = "5173"
				a.NotifyAll()
				tt.Frame()
				hasTexts(t, tt, "node", "PID 4201")
				if tt.HasText("PID 8812") {
					t.Fatalf("expected postgres PID 8812 to be filtered out")
				}

				// Click process row to inspect details.
				a.selectProcess(4201)
				a.NotifyAll()
				tt.Frame()
				if detailRead != 4201 {
					t.Fatalf("ReadProcessDetail pid = %d, want 4201", detailRead)
				}
				hasTexts(t, tt,
					locales.ResourcesDetailCommand(),
					"1200",
					"11",
					":5173",
					"node vite --port 5173 --token=[REDACTED]",
					locales.ResourcesDetailCopyCmd(),
				)

				// Escape closes the detail panel.
				tt.Key(0, ui.KeyEscape)
				tt.Frame()
				if a.resourcesSelectedPID != 0 {
					t.Fatalf("Escape did not clear resourcesSelectedPID (%d)", a.resourcesSelectedPID)
				}
				a.resourcesProcQuery = ""
			}
		})
	}
}

func TestStage8PackagesTapFilterAndBrewDoctor(t *testing.T) {
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })

	a := NewApp()
	a.Home = home
	brew := inventory.PackageManager{
		ID:      "brew",
		Name:    "Homebrew",
		Path:    "/opt/homebrew/bin/brew",
		Prefix:  "/opt/homebrew",
		Version: "4.5.0",
		Taps:    []string{"homebrew/core", "oven-sh/bun"},
		Packages: []inventory.SystemPackage{
			{Name: "ripgrep", Version: "14.1.1", Kind: "formula", Origin: "homebrew/core"},
			{Name: "bun", Version: "1.2.4", Kind: "formula", Origin: "oven-sh/bun"},
		},
	}
	a.Snapshot = &inventory.Snapshot{
		Tools: []inventory.ToolState{
			{Tool: "packages", PackageManagers: []inventory.PackageManager{brew}},
		},
	}
	doctorCalled := false
	a.RunBrewDoctor = func(bin string, done func(pkgmgr.BrewDoctorReport)) {
		doctorCalled = true
		done(pkgmgr.BrewDoctorReport{
			OK:  false,
			Raw: "Warning: You have unlinked kegs in your Cellar.\n  brew link node@20",
			Issues: []pkgmgr.BrewDoctorIssue{
				{
					Kind:         "unlinked",
					Title:        "Unlinked kegs in Cellar",
					Detail:       "Formula node@20 is unlinked.",
					ActionKind:   "link",
					ActionTarget: "node@20",
				},
				{
					Kind:       "cleanup",
					Title:      "Old downloads can be removed",
					Detail:     "Run brew cleanup to reclaim space.",
					ActionKind: "cleanup",
				},
			},
		})
	}

	tt := ui.NewTester(a.View, 1280, 820)
	a.packageManager = brew.Path
	a.pkg.view = pkgViewPackages
	a.router.Push(packagesManagerPath(brew.Path))
	a.NotifyAll()
	tt.Advance(time.Second)

	// Both packages visible before tap filter.
	hasTexts(t, tt, "ripgrep", "bun", locales.PkgDoctorButton())

	// Filter by tap oven-sh/bun.
	a.packageTapFilter = "oven-sh/bun"
	a.NotifyAll()
	tt.Frame()
	if !tt.HasText("bun") || tt.HasText("ripgrep") {
		t.Fatalf("tap filter did not isolate oven-sh/bun: %v", tt.Texts())
	}

	// Click brew doctor button.
	if err := tt.Click(locales.PkgDoctorButton()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !doctorCalled {
		t.Fatal("RunBrewDoctor was not called")
	}
	hasTexts(t, tt,
		"Unlinked kegs in Cellar",
		locales.PkgDoctorFixLink(),
		locales.PkgDoctorFixCleanup(),
		locales.PkgDoctorShowRaw(),
	)

	// Toggle raw output.
	if err := tt.Click(locales.PkgDoctorShowRaw()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	hasTexts(t, tt, locales.PkgDoctorHideRaw(), "brew link node@20")

	// Click 1-click brew link fix -> proposes ops.Plan.
	if err := tt.Click(locales.PkgDoctorFixLink()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.op == nil || !a.op.open {
		t.Fatal("expected brew link fix to open plan confirmation dialog")
	}
	a.op = nil

	// Close doctor card and click tap on Overview -> navigates to Packages with tap filter applied.
	a.brewDoctor = nil
	a.brewDoctorShowRaw = false
	a.packageTapFilter = ""
	a.pkg.view = pkgViewOverview
	a.NotifyAll()
	tt.Frame()
	if err := tt.Click("oven-sh/bun"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.pkg.view != pkgViewPackages || a.packageTapFilter != "oven-sh/bun" {
		t.Fatalf("clicking tap in overview: view=%d tap=%q", a.pkg.view, a.packageTapFilter)
	}
}

func TestStage8EnvVarsAndNoRehash(t *testing.T) {
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })

	tmpHome := t.TempDir()
	zshrc := filepath.Join(tmpHome, ".zshrc")
	if err := os.WriteFile(zshrc, []byte("export PATH=\"/usr/local/bin:$PATH\"\neval \"$(pyenv init -)\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	a := NewApp()
	a.Home = tmpHome
	a.BuildPlan = func(build func(sysenv.Env, ops.Terminal) (ops.Plan, error), done func(ops.Plan, error)) {
		p, err := build(nil, nil)
		done(p, err)
	}
	a.Snapshot = &inventory.Snapshot{
		Variables: []inventory.EnvironmentVariable{
			{Name: "GOPATH", Terminal: tmpHome + "/go", GUI: tmpHome + "/go"},
		},
		Startup: &inventory.ShellStartup{
			Shell: "zsh",
			Took:  620 * time.Millisecond,
			Lines: []inventory.StartupLine{
				{
					File: zshrc,
					Line: 2,
					Text: `eval "$(pyenv init -)"`,
					Took: 340 * time.Millisecond,
				},
			},
		},
	}
	a.LoadEnvVars = func(done func([]sysenv.InspectedEnvVar)) {
		done([]sysenv.InspectedEnvVar{
			{Name: "GOPATH", DisplayTerminal: home + "/go", DisplayGUI: home + "/go", Tool: true},
			{Name: "OPENAI_API_KEY", DisplayTerminal: sysenv.MaskedSecret, DisplayGUI: "", Secret: true},
		})
	}
	revealed := false
	a.ReadEnvVar = func(name string, done func(string, string)) {
		if name == "OPENAI_API_KEY" {
			revealed = true
			done("sk-demo-value-1234", "")
		}
	}

	tt := ui.NewTester(a.View, 1280, 820)
	a.pathTab = 2
	a.router.Push(pathPage)
	a.NotifyAll()
	tt.Advance(time.Second)

	hasTexts(t, tt,
		"GOPATH",
		"OPENAI_API_KEY",
		sysenv.MaskedSecret,
		locales.PathVarsSecretsMasked(),
		locales.PathVarsMaskCardTitle(),
	)
	if tt.HasText("sk-demo-value-1234") {
		t.Fatal("secret value must stay masked until explicitly revealed")
	}

	// Reveal secret on demand.
	if err := tt.Click(locales.PathVarsReveal() + " OPENAI_API_KEY"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !revealed || !tt.HasText("sk-demo-value-1234") {
		t.Fatalf("expected secret to be revealed: revealed=%v", revealed)
	}

	// Hide secret again.
	if err := tt.Click(locales.PathVarsHide() + " OPENAI_API_KEY"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tt.HasText("sk-demo-value-1234") {
		t.Fatal("secret should be hidden again")
	}

	// Switch to Startup tab (index 4) and check slow rehash badge + --no-rehash button.
	a.pathTab = 4
	a.NotifyAll()
	tt.Frame()
	hasTexts(t, tt, locales.StartupSlowRehashBadge(), locales.StartupNoRehashBtn())
	if err := tt.Click(locales.StartupNoRehashBtn()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.op == nil || !a.op.open {
		t.Fatal("expected --no-rehash button to open plan preview")
	}
}

func TestStage8SettingsTwoColumnAndControls(t *testing.T) {
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })

	for _, lang := range []string{"en", "ru"} {
		t.Run(lang, func(t *testing.T) {
			i18n.SetLocaleFunc(func() string { return lang })
			a := NewApp()
			a.Home = home
			a.CachePath = home + "/Library/Caches/Hearth"
			a.DataDir = home + "/Library/Application Support/Hearth"
			a.LogsDir = home + "/Library/Logs/Hearth"
			a.SkillBackups = home + "/Library/Application Support/Hearth/skill-backups"
			a.Hidden = []string{"issue:dup-node", "issue:missing-path"}
			a.Projects = []projects.Project{{Dir: home + "/code/hearth"}}
			a.StorageUsage = &store.StorageUsage{
				CacheBytes:   12 << 20,
				LogsBytes:    2 << 20,
				BackupsBytes: 4 << 20,
				DataBytes:    5 << 20,
			}
			a.ClearCache = func() {}
			saved := 0
			a.OnSettings = func() { saved++ }

			tt := ui.NewTester(a.View, 1280, 820)
			a.settingsTab = settingsTabGeneral
			a.router.Push(settings.path)
			a.NotifyAll()
			tt.Advance(time.Second)

			hasTexts(t, tt,
				locales.SettingsHotkeyTitle(),
				locales.SettingsScanSection(),
				locales.SettingsAutoScanTitle(),
				locales.SettingsCmdTimeoutTitle(),
				locales.SettingsPkgTimeoutTitle(),
				locales.SettingsCache(),
				locales.SettingsHiddenIssues(),
				locales.ProblemsRestoreAll(),
				locales.ProjectsTitle(),
				locales.ProjectsCountLabel(1),
			)
			if tt.HasText(locales.SettingsProjectsDedupBadge()) {
				t.Fatalf("unexpected dedup debug badge in General settings")
			}

			// Verify 2-column layout: Network card sits to the right of General card.
			genRect, okGen := tt.Find(locales.SettingsTabGeneral())
			netRect, okNet := tt.Find(locales.SettingsNetwork())
			if !okGen || !okNet {
				t.Fatalf("missing General/Network headers: okGen=%v okNet=%v", okGen, okNet)
			}
			if netRect.X <= genRect.X+100 {
				t.Fatalf("expected Network card in right column: gen=%+v net=%+v", genRect, netRect)
			}

			// Reset all hidden issues.
			if err := tt.Click(locales.ProblemsRestoreAll()); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if len(a.Hidden) != 0 || saved == 0 {
				t.Fatalf("Reset all did not clear hidden issues: hidden=%v saved=%d", a.Hidden, saved)
			}

			// Clicking Manage -> navigates to Projects & Cleanup tab.
			if err := tt.Click(locales.SettingsProjectsManage()); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if a.settingsTab != settingsTabProjects {
				t.Fatalf("settingsTab = %d, want %d", a.settingsTab, settingsTabProjects)
			}
			hasTexts(t, tt, "hearth", "~/code/hearth")
			if tt.HasText(locales.SettingsProjectsDedupBadge()) {
				t.Fatalf("unexpected dedup debug badge in Projects & Cleanup settings")
			}

			// Data & About tab displays total storage size.
			a.settingsTab = settingsTabData
			a.NotifyAll()
			tt.Frame()
			hasTexts(t, tt, locales.SettingsData())
		})
	}
}

func TestStage8TrayPopoverPolish(t *testing.T) {
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })

	for _, tc := range []struct {
		lang     string
		wantUser string
		wantSys  string
	}{
		{"en", "User 24%", "Sys 8%"},
		{"ru", "Польз. 24%", "Сис. 8%"},
	} {
		t.Run(tc.lang, func(t *testing.T) {
			i18n.SetLocaleFunc(func() string { return tc.lang })
			a := NewApp()
			a.Snapshot = &inventory.Snapshot{}
			a.Resources = &sysmon.Snapshot{
				Taken: time.Unix(1_000_000, 0),
				CPU: sysmon.CPUSnapshot{
					Total: 32, User: 24, System: 8,
					Cores: []sysmon.CoreUsage{{Index: 0, Label: "C1", Percent: 30}, {Index: 1, Label: "C2", Percent: 34}},
				},
				Memory: sysmon.MemorySnapshot{
					Total: 16 << 30, Used: 8 << 30, Available: 8 << 30, UsedPercent: 50, Pressure: sysmon.PressureNormal,
				},
				Disk: sysmon.DiskSnapshot{Mount: "/", Total: 500 << 30, Used: 100 << 30, Free: 400 << 30, UsedPercent: 20},
			}
			tt := ui.NewTester(func() {
				a.TrayPopoverView(func() TrayPopoverActions {
					return TrayPopoverActions{
						OnOpenPorts:     func() {},
						OnOpenResources: func() {},
					}
				})
			}, 440, 560)
			tt.Frame()
			texts := strings.Join(tt.Texts(), "\n")
			if !strings.Contains(texts, tc.wantUser) || !strings.Contains(texts, tc.wantSys) {
				t.Fatalf("expected %q and %q in tray popover, got:\n%s", tc.wantUser, tc.wantSys, texts)
			}
		})
	}
}

func TestStage8CommandPalette(t *testing.T) {
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })

	a := NewApp()
	a.Home = home
	brew := inventory.PackageManager{ID: "brew", Name: "Homebrew", Path: "/opt/homebrew/bin/brew"}
	a.Snapshot = &inventory.Snapshot{
		Tools: []inventory.ToolState{
			{
				Tool: "docker",
				Docker: &inventory.DockerState{
					Selected: "orbstack",
					Contexts: []inventory.DockerContext{{Name: "orbstack", Local: true, Status: "available"}},
					PortContainers: []inventory.DockerPortContainer{
						{ID: "c1", Name: "api-postgres", Image: "postgres:16", Status: "running", Ports: []string{"5432"}},
					},
				},
			},
			{
				Tool: "databases",
				Databases: &inventory.DatabaseState{
					Listeners: []inventory.DatabaseListener{
						{Port: "3000", PID: "9001", Process: "vite", Address: "127.0.0.1", Own: true},
					},
				},
			},
			{
				Tool: "cli",
				Cli: &inventory.CliState{
					Contexts:     []inventory.CliContext{{Tool: "kubectl", Name: "dev-cluster"}},
					KubeContexts: []inventory.KubeContext{{Name: "dev-cluster"}},
				},
			},
			{
				Tool:            "packages",
				PackageManagers: []inventory.PackageManager{brew},
			},
		},
	}
	a.engine.containers.items = []docker.Container{
		{ID: "c2", Name: "redis-cache", Image: "redis:7"},
	}
	a.cluster.data = &kube.Cluster{
		Pods:     []kube.Pod{{Namespace: "default", Name: "checkout-api-7f8b", Phase: "Running"}},
		Services: []kube.Service{{Namespace: "default", Name: "payments-svc", Type: "ClusterIP", ClusterIP: "10.0.0.12"}},
	}
	a.Projects = []projects.Project{
		{
			Dir: home + "/code/shop",
			Scripts: []projects.Script{
				{Name: "dev:web", Source: "package.json", Command: "vite --port 3000"},
			},
		},
	}
	doctorRuns := 0
	a.RunBrewDoctor = func(string, func(pkgmgr.BrewDoctorReport)) { doctorRuns++ }
	saved := 0
	a.OnSettings = func() { saved++ }

	// Verify new entity types are indexed.
	for _, tc := range []struct {
		name, query, wantPrefix string
	}{
		{"live docker container", "redis-cache", "container:"},
		{"scan docker container", "api-postgres", "container:"},
		{"k8s pod", "checkout-api-7f8b", "pod:"},
		{"k8s service", "payments-svc", "k8s-svc:"},
		{"active port", "3000 vite", "port:3000:"},
		{"project script", "dev:web", "script:"},
		{"brew doctor action", "brew doctor", "action:brew-doctor"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a.search.query = tc.query
			got := a.searchResults()
			if !slices.ContainsFunc(got, func(r searchResult) bool { return strings.HasPrefix(r.id, tc.wantPrefix) }) {
				t.Fatalf("query %q missing prefix %q in %v", tc.query, tc.wantPrefix, got)
			}
		})
	}

	// Open dialog via Cmd+K, select a script, verify persistence in RecentSearches, then Clear.
	tt := ui.NewTester(a.View, 1280, 820)
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Type("dev:web")
	tt.Frame()
	hasTexts(t, tt, "↑↓", "↵", "Tab", "Esc")
	tt.Key(0, ui.KeyEnter)
	tt.Advance(time.Second)

	if len(a.RecentSearches) != 1 || !strings.HasPrefix(a.RecentSearches[0], "script:") {
		t.Fatalf("RecentSearches not persisted: %v", a.RecentSearches)
	}
	if saved == 0 {
		t.Fatal("OnSettings not called when persisting RecentSearches")
	}
	if a.scriptFilter != "dev:web" || a.projectTab != 1 {
		t.Fatalf("script navigation state: tab=%d filter=%q", a.projectTab, a.scriptFilter)
	}

	// Reopen Cmd+K and click Clear recent.
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Frame()
	hasTexts(t, tt, strings.ToUpper(locales.SearchRecent()), locales.SearchClearRecent())
	if err := tt.Click(locales.SearchClearRecent()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(a.RecentSearches) != 0 || len(a.search.recent) != 0 {
		t.Fatalf("Clear recent did not clear: recent=%v persisted=%v", a.search.recent, a.RecentSearches)
	}

	// Tab toggles available versions mode.
	tt.Key(0, ui.KeyTab)
	tt.Frame()
	if !a.search.available {
		t.Fatal("Tab shortcut did not switch to available versions search")
	}
	tt.Key(0, ui.KeyTab)
	tt.Frame()
	if a.search.available {
		t.Fatal("second Tab shortcut did not switch back to local search")
	}

	// Execute brew doctor action from Cmd+K.
	tt.Type("brew doctor")
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Advance(time.Second)
	if doctorRuns != 1 {
		t.Fatalf("brew doctor quick command runs = %d, want 1", doctorRuns)
	}
}

func TestStage8VMRegressionLayouts(t *testing.T) {
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })

	t.Run("packages toolbar never overlaps tap filter with Casks segment", func(t *testing.T) {
		for _, lang := range []string{"ru", "en"} {
			i18n.SetLocaleFunc(func() string { return lang })
			a := NewApp()
			a.Home = home
			brew := inventory.PackageManager{
				ID:           "brew",
				Name:         "Homebrew",
				Path:         "/opt/homebrew/bin/brew",
				Prefix:       "/opt/homebrew",
				Version:      "4.5.0",
				ReasonsKnown: true,
				Taps:         []string{"homebrew/core", "homebrew/cask", "oven-sh/bun", "egoist/tap"},
				Packages: []inventory.SystemPackage{
					{Name: "ripgrep", Version: "14.1.1", Kind: "formula", Origin: "homebrew/core"},
					{Name: "ghostty", Version: "1.1.0", Kind: "cask", Origin: "homebrew/cask"},
				},
			}
			a.Snapshot = &inventory.Snapshot{
				Tools: []inventory.ToolState{
					{Tool: "packages", PackageManagers: []inventory.PackageManager{brew}},
				},
			}
			for _, sz := range [][2]int{{1000, 680}, {1072, 702}, {1280, 820}} {
				tt := ui.NewTester(a.View, float32(sz[0]), float32(sz[1]))
				a.packageManager = brew.Path
				a.pkg.view = pkgViewPackages
				a.router.Push(packagesManagerPath(brew.Path))
				a.NotifyAll()
				tt.Advance(time.Second)

				casksRect, okC := tt.Find(locales.PkgKindCasks())
				tapRect, okT := tt.Find(locales.PkgTapFilterAll("4"))
				if !okC || !okT {
					t.Fatalf("%s %dx%d: missing rects casks=%v tap=%v", lang, sz[0], sz[1], okC, okT)
				}
				sameRow := casksRect.Y < tapRect.Y+tapRect.H && tapRect.Y < casksRect.Y+casksRect.H
				overlapX := casksRect.X < tapRect.X+tapRect.W && tapRect.X < casksRect.X+casksRect.W
				if sameRow && overlapX {
					t.Fatalf("%s %dx%d: Casks %+v overlaps tap filter %+v", lang, sz[0], sz[1], casksRect, tapRect)
				}
			}
		}
	})

	t.Run("startup fix button sits below advice without crushing text", func(t *testing.T) {
		i18n.SetLocaleFunc(func() string { return "ru" })
		a := NewApp()
		a.Home = home
		a.BuildPlan = func(build func(sysenv.Env, ops.Terminal) (ops.Plan, error), done func(ops.Plan, error)) {}
		a.Snapshot = &inventory.Snapshot{
			Startup: &inventory.ShellStartup{
				Shell: "zsh",
				Took:  1200 * time.Millisecond,
				Lines: []inventory.StartupLine{
					{File: home + "/.zshrc", Line: 4, Text: `eval "$(pyenv init -)"`, Took: 550 * time.Millisecond},
				},
			},
		}
		tt := ui.NewTester(a.View, 1000, 680)
		a.pathTab = 4
		a.router.Push(pathPage)
		a.NotifyAll()
		tt.Advance(time.Second)

		adviceRect, okA := tt.Find(culpritAdvice(sysenv.CulpritPyenv))
		btnRect, okB := tt.Find(locales.StartupNoRehashBtn())
		if !okA || !okB {
			t.Fatalf("missing startup rects advice=%v btn=%v", okA, okB)
		}
		if adviceRect.W < 240 {
			t.Fatalf("startup advice width = %.1f, want >= 240 (crushed by button %+v)", adviceRect.W, btnRect)
		}
		if btnRect.Y < adviceRect.Y+adviceRect.H-1 {
			t.Fatalf("expected button %+v below advice %+v", btnRect, adviceRect)
		}
	})

	t.Run("tray popover CPU user/sys sits on dedicated line", func(t *testing.T) {
		i18n.SetLocaleFunc(func() string { return "ru" })
		a := NewApp()
		a.Home = home
		a.Snapshot = &inventory.Snapshot{}
		a.Resources = &sysmon.Snapshot{
			Taken: time.Unix(1_000_000, 0),
			CPU: sysmon.CPUSnapshot{
				Total: 16, User: 5, System: 11,
				Cores: []sysmon.CoreUsage{{Index: 0, Label: "C1", Percent: 16}},
			},
			Memory: sysmon.MemorySnapshot{Total: 16 << 30, Used: 5 << 30, UsedPercent: 31, Pressure: sysmon.PressureNormal},
			Disk:   sysmon.DiskSnapshot{Mount: "/", Total: 500 << 30, Used: 200 << 30, Free: 300 << 30, UsedPercent: 40},
		}
		tt := ui.NewTester(func() {
			a.TrayPopoverView(func() TrayPopoverActions { return TrayPopoverActions{} })
		}, 420, 480)
		tt.Frame()

		metaText := locales.TrayPopoverCpuUser("5") + " · " + locales.TrayPopoverCpuSys("11")
		metaRect, okM := tt.Find(metaText)
		pctRect, okP := tt.Find("16%")
		if !okM || !okP {
			t.Fatalf("missing popover CPU rects meta=%v pct=%v", okM, okP)
		}
		if metaRect.Y < pctRect.Y+pctRect.H-2 {
			t.Fatalf("expected CPU meta %+v below header pct %+v", metaRect, pctRect)
		}
	})

	t.Run("process detail prefers Path over short Detail when Args empty", func(t *testing.T) {
		i18n.SetLocaleFunc(func() string { return "en" })
		a := NewApp()
		a.Home = home
		exePath := `C:\Users\dev\AppData\Local\Programs\Ollama\ollama.exe`
		a.Snapshot = &inventory.Snapshot{}
		a.Resources = &sysmon.Snapshot{
			Taken:  time.Unix(1_000_000, 0),
			CPU:    sysmon.CPUSnapshot{Total: 10, Cores: []sysmon.CoreUsage{{Index: 0, Label: "C1", Percent: 10}}},
			Memory: sysmon.MemorySnapshot{Total: 16 << 30, Used: 4 << 30, UsedPercent: 25, Pressure: sysmon.PressureNormal},
			Disk:   sysmon.DiskSnapshot{Mount: "C:\\", Total: 500 << 30, Used: 200 << 30, Free: 300 << 30, UsedPercent: 40},
			Processes: []sysmon.ProcessInfo{
				{PID: 5500, PPID: 100, Name: "ollama.exe", Category: sysmon.CatModels, Detail: "Ollama", Path: exePath, Own: true},
			},
		}
		tt := ui.NewTester(a.View, 1280, 820)
		a.router.Push(resourcesPage)
		a.NotifyAll()
		tt.Advance(time.Second)
		a.selectProcess(5500)
		a.NotifyAll()
		tt.Frame()
		hasTexts(t, tt, exePath)
	})

	t.Run("settings global shortcut error renders single prefix", func(t *testing.T) {
		i18n.SetLocaleFunc(func() string { return "ru" })
		a := NewApp()
		a.Home = home
		a.Snapshot = &inventory.Snapshot{}
		a.GlobalShortcut = "Alt+CmdOrCtrl+Shift+H"
		a.GlobalShortcutError = "not supported on Wayland"
		tt := ui.NewTester(a.View, 1280, 820)
		a.router.Push(settings.path)
		a.NotifyAll()
		tt.Advance(time.Second)

		want := locales.SettingsHotkeyError("not supported on Wayland")
		hasTexts(t, tt, want)
		doubled := locales.SettingsHotkeyError(want)
		if tt.HasText(doubled) {
			t.Fatalf("duplicate global shortcut error prefix rendered: %q", doubled)
		}
	})
}
