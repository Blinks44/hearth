package ui

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/detect"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/locales"
)

// Every sidebar item opens its page, whose header shows its title; the
// languages not found wait under "Not found".
func TestSidebarOpensPages(t *testing.T) {
	a := NewApp()
	a.Snapshot = found("node", "bun", "python", "php")
	// Tall enough for every item without scrolling the sidebar.
	tt := ui.NewTester(a.View, 1280, 1800)
	if tt.HasText("Rust") {
		t.Error("a language not found shows before opening the rest")
	}
	if err := tt.Click("Not found"); err != nil {
		t.Fatal(err)
	}
	for _, p := range pages() {
		if err := tt.Click(p.title()); err != nil {
			t.Fatalf("%s: %v", p.title(), err)
		}
		tt.Advance(time.Second) // the page before fades out
		if a.router.Path() != p.path || a.router.Title() != p.title() {
			t.Errorf("clicked %q: page %q titled %q", p.title(), a.router.Path(), a.router.Title())
		}
		built := slices.Contains([]string{settings.path, setupPage, pathPage, resourcesPage, "/system/packages", "/tools/databases", "/tools/docker", "/tools/jspm", "/tools/node", "/tools/bun", "/tools/go", "/tools/python", "/tools/php", "/tools/rust", "/tools/java", "/tools/ruby", "/tools/dotnet", projectsPage.path, cleanupPage, problemsPage, updatesPage, gitPage, cliPage, kubePage, mobilePage, editorsPage, cppPage, modelsPage, overview.path, "/ai/agents", skillsPage, mcpPage, portsPage, apiPage, usagePage, quotasPage, instructionsPage}, p.path)
		if !tt.HasText(p.subtitle()) || !built && !tt.HasText("Coming soon") {
			t.Errorf("%s: header missing, texts %q", p.title(), tt.Texts())
		}
	}
}

// A language page not found on this computer still shows in the sidebar
// while it is open.
func TestSidebarKeepsOpenLanguage(t *testing.T) {
	a := NewApp()
	tt := ui.NewTester(a.View, 1280, 820)
	if !tt.HasText("Not found") || !tt.HasText("10") || tt.HasText("Rust") {
		t.Fatalf("texts %q", tt.Texts())
	}
	a.router.Push("/tools/rust")
	tt.Advance(time.Second)
	if !tt.HasText("Rust") || !tt.HasText("9") {
		t.Errorf("texts %q", tt.Texts())
	}
}

// The sidebar renders as an opaque rounded island when the host window has no
// vibrancy, and punches a translucent hole inside the island (keeping the outer
// Canvas margin opaque) when OS vibrancy is active.
func TestSidebarIsland(t *testing.T) {
	a := NewApp()
	tt := ui.NewTester(a.View, 1280, 820)
	alphaAt := func(x, y int) uint8 {
		img := tt.Image()
		return img.Pix[img.PixOffset(x, y)+3]
	}
	if got := alphaAt(100, 800); got != 255 {
		t.Errorf("sidebar island alpha without vibrancy = %d, want 255", got)
	}
	tt.SetVibrancy(true)
	if got := alphaAt(100, 800); got == 0 || got == 255 {
		t.Errorf("sidebar island alpha with vibrancy = %d, want translucent (0 < a < 255)", got)
	}
	if got := alphaAt(2, 800); got != 255 {
		t.Errorf("canvas margin alpha with vibrancy = %d, want 255", got)
	}
}

// In Russian the shell says the catalog's words, with Russian plurals.
func TestShellInRussian(t *testing.T) {
	i18n.SetLocaleFunc(func() string { return "ru" })
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	a := NewApp()
	a.Snapshot = found("node", "bun", "python", "php")
	tt := ui.NewTester(a.View, 1280, 820)
	a.Snapshot.Taken = tt.Now().Add(-5 * time.Minute)
	tt.Frame()
	for _, s := range []string{"Обзор", "Всё окружение разработчика на этом компьютере", "Языки и рантаймы", "Система", "Инструменты", "Не найдено", "Сканировать", "Проверено 5 мин назад"} {
		if !tt.HasText(s) {
			t.Errorf("no %q in %q", s, tt.Texts())
		}
	}
	if err := tt.Click("Проекты"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if a.router.Title() != "Проекты" || !tt.HasText("Сканировать") {
		t.Errorf("title %q, texts %q", a.router.Title(), tt.Texts())
	}
}

// found is a snapshot that found the tools by their IDs.
func found(tools ...string) *inventory.Snapshot {
	s := &inventory.Snapshot{}
	for _, id := range tools {
		s.Tools = append(s.Tools, inventory.ToolState{Tool: id, Installations: []inventory.Installation{{Tool: id}}})
	}
	return s
}

// Scan starts one scan at a time, and the footer says it is under way,
// then how long ago it ended, as the clock goes on.
func TestScanStatus(t *testing.T) {
	a := NewApp()
	scans := 0
	a.OnScan = func() { scans++ }
	tt := ui.NewTester(a.View, 1280, 820)
	if !tt.HasText("Not checked yet") {
		t.Fatalf("texts %q", tt.Texts())
	}
	for range 2 {
		if err := tt.Click("Scan"); err != nil {
			t.Fatal(err)
		}
	}
	if scans != 1 || !a.Scanning || !tt.HasText("Checking…") {
		t.Errorf("%d scans, scanning %v, texts %q", scans, a.Scanning, tt.Texts())
	}

	// The scan's snapshot arrives, as Window.Update gives it.
	a.Snapshot, a.Scanning = found("node"), false
	a.Snapshot.Taken = tt.Now().Add(-90 * time.Second)
	tt.Frame()
	if !tt.HasText("Checked 1 min ago") || !tt.HasText("Node.js") {
		t.Errorf("texts %q", tt.Texts())
	}
	tt.Advance(time.Minute)
	if !tt.HasText("Checked 2 min ago") {
		t.Errorf("a minute on, texts %q", tt.Texts())
	}
	tt.Advance(3 * time.Hour)
	if !tt.HasText("Checked 3 h ago") {
		t.Errorf("hours on, texts %q", tt.Texts())
	}
	if err := tt.Click("Scan"); err != nil || scans != 2 {
		t.Errorf("scan again: %v, %d scans", err, scans)
	}
}

// The sidebar's theme button turns the appearance through system, light
// and dark, and keeps it.
func TestThemeButton(t *testing.T) {
	a := NewApp()
	saved := 0
	a.OnSettings = func() { saved++ }
	tt := ui.NewTester(a.View, 1280, 820)
	for _, want := range []string{"light", "dark", "system"} {
		if err := tt.Click("Theme: " + map[string]string{"light": "System", "dark": "Light", "system": "Dark"}[want]); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if a.ThemeMode != want {
			t.Errorf("theme %q, want %q", a.ThemeMode, want)
		}
	}
	if saved != 3 {
		t.Errorf("saved %d times, want 3", saved)
	}
}

// Cmd+R scans, Cmd+, opens the settings, and / goes to the page's filter,
// where it types as any other character.
func TestShortcuts(t *testing.T) {
	a := NewApp()
	scans := 0
	a.OnScan = func() { scans++ }
	a.Snapshot = found("node")
	tt := ui.NewTester(a.View, 1280, 820)
	tt.Key(ui.Cmd, ui.KeyR)
	if scans != 1 {
		t.Errorf("%d scans after Cmd+R", scans)
	}
	tt.Key(ui.Cmd, ui.KeyComma)
	tt.Advance(time.Second)
	if a.router.Path() != settings.path {
		t.Errorf("Cmd+, went to %q", a.router.Path())
	}
	a.router.Push("/system/path")
	tt.Advance(time.Second)
	tt.Key(0, ui.KeySlash)
	tt.Frame()
	tt.Type("usr/")
	tt.Frame()
	if a.pathFilter != "usr/" {
		t.Errorf("filter %q after / and typing, want %q", a.pathFilter, "usr/")
	}
}

func TestSidebarNotFound(t *testing.T) {
	a := NewApp()
	a.Snapshot = found("node", "git")
	tt := ui.NewTester(a.View, 1280, 1400)
	tt.Frame()
	// Installed languages and all Infrastructure, Tools, AI, and System pages stay in their own sections.
	for _, s := range []string{"Node.js", "Git", "Infrastructure", "Docker", "Kubernetes", "CLI & clouds", "Editors", "AI", "Local models", "PATH & variables"} {
		if !tt.HasText(s) {
			t.Errorf("no %q in the sidebar", s)
		}
	}
	// Missing languages wait under Not found.
	for _, s := range []string{"Rust", "Go", "PHP"} {
		if tt.HasText(s) {
			t.Errorf("%q shows before Not found opens", s)
		}
	}
	for range 3 {
		if err := tt.Click("Not found"); err != nil {
			t.Fatal(err)
		}
		tt.Advance(80 * time.Millisecond)
		tt.Advance(time.Second)
		if !a.notFoundOpen || !tt.HasText("Rust") || !tt.HasText("Go") {
			t.Fatal("not found did not open")
		}
		screenshot(t, tt, "sidebar-not-found-open")
		if err := tt.Click("Not found"); err != nil {
			t.Fatal(err)
		}
		tt.Advance(80 * time.Millisecond)
		tt.Advance(time.Second)
		if a.notFoundOpen || tt.HasText("Rust") {
			t.Fatal("not found did not close")
		}
	}
	// A missing language stays in Languages while its page is open.
	a.router.Push("/tools/rust")
	tt.Advance(time.Second)
	if !tt.HasText("Rust") || a.notFoundOpen {
		t.Errorf("Rust is not in Languages while shown")
	}
	screenshot(t, tt, "sidebar-not-found-closed")
}

// The sidebar search button, scrolled navigation items, and footer Settings
// item share the same left and right edges while keeping right clearance for
// the scroll bar across locales and window sizes.
func TestSidebarAlignment(t *testing.T) {
	for _, locale := range []string{"en", "ru"} {
		t.Run(locale, func(t *testing.T) {
			i18n.SetLocaleFunc(func() string { return locale })
			t.Cleanup(func() { i18n.SetLocaleFunc(nil) })

			a := NewApp()
			a.Locale = locale
			a.Snapshot = found("node", "bun", "python", "php")
			tt := ui.NewTester(a.View, 1280, 820)

			for _, sz := range [][2]int{{1280, 820}, {1000, 680}} {
				tt.SetSize(sz[0], sz[1])
				tt.Frame()

				findSidebarButton := func(name string) ui.Rect {
					t.Helper()
					for _, info := range tt.AccessAll() {
						if info.Role == ui.RoleButton && info.Name == name && info.Bounds.X < 248 {
							return info.Bounds
						}
					}
					t.Fatalf("locale %s size %v: sidebar button %q not found", locale, sz, name)
					return ui.Rect{}
				}

				searchRect := findSidebarButton(locales.SearchPlaceholder())
				overviewRect := findSidebarButton(locales.OverviewTitle())
				projectsRect := findSidebarButton(locales.ProjectsTitle())
				settingsRect := findSidebarButton(locales.SettingsTitle())

				for name, r := range map[string]ui.Rect{
					"overview": overviewRect,
					"projects": projectsRect,
					"settings": settingsRect,
				} {
					if r.X != searchRect.X || r.W != searchRect.W {
						t.Errorf("locale %s size %v: %s bounds %+v != search bounds %+v", locale, sz, name, r, searchRect)
					}
				}
				if right := searchRect.X + searchRect.W; right > 236 {
					t.Errorf("locale %s size %v: sidebar right edge = %v, leaves insufficient scrollbar clearance inside 240px sidebar island (x=8..248)", locale, sz, right)
				}
			}
		})
	}
}

func TestApplyTargetedPatches(t *testing.T) {
	a := NewApp()
	initial := &inventory.Snapshot{
		Tools: []inventory.ToolState{
			{Tool: "cli", Cli: &inventory.CliState{
				Tools:        []inventory.Installation{{Tool: "kubectl", Version: "1.31.0"}},
				KubeContexts: []inventory.KubeContext{{Name: "staging"}, {Name: "prod"}},
				Contexts: []inventory.CliContext{
					{Tool: "kubectl", Name: "staging"},
					{Tool: "aws", Name: "dev"},
				},
			}},
			{Tool: "docker", Docker: &inventory.DockerState{
				Selected: "default",
				Contexts: []inventory.DockerContext{{Name: "default"}, {Name: "colima"}},
			}},
			{Tool: "packages", PackageManagers: []inventory.PackageManager{
				{
					ID:           "brew",
					Name:         "Homebrew",
					Path:         "/opt/homebrew/bin/brew",
					UpdatesKnown: true,
					Packages: []inventory.SystemPackage{
						{Name: "git", Version: "2.45.0", Available: "2.46.0"},
						{Name: "jq", Version: "1.7.0", Available: "1.7.1"},
					},
				},
			}},
		},
	}
	a.Snapshot = initial
	a.PackageUpdates = map[string]inventory.PackageManager{
		"/opt/homebrew/bin/brew": {
			ID:           "brew",
			Path:         "/opt/homebrew/bin/brew",
			UpdatesKnown: true,
			Packages: []inventory.SystemPackage{
				{Name: "git", Version: "2.45.0", Available: "2.46.0"},
				{Name: "jq", Version: "1.7.0", Available: "1.7.1"},
			},
		},
	}
	a.op = &operation{beforeSnapshot: initial}

	t.Run("ApplyKubeConfig updates kube fields and advances op.beforeSnapshot", func(t *testing.T) {
		a.ApplyKubeConfig(detect.KubeSnapshot{
			Current:  &inventory.CliContext{Tool: "kubectl", Name: "prod"},
			Contexts: []inventory.KubeContext{{Name: "staging"}, {Name: "prod"}},
		})
		if a.Snapshot == initial {
			t.Fatal("Snapshot pointer was not cloned")
		}
		if a.op.hasFreshSnapshot(a) {
			t.Fatal("targeted patch prematurely satisfied hasFreshSnapshot")
		}
		st, ok := a.Snapshot.Tool("cli")
		if !ok || len(st.Cli.Tools) != 1 || len(st.Cli.Contexts) != 2 || st.Cli.Contexts[0].Name != "prod" {
			t.Fatalf("cli = %+v", st.Cli)
		}
	})

	t.Run("ApplyCloudContexts updates cloud contexts while preserving kubectl", func(t *testing.T) {
		a.ApplyCloudContexts([]inventory.CliContext{{Tool: "aws", Name: "prod"}})
		st, _ := a.Snapshot.Tool("cli")
		if len(st.Cli.Contexts) != 2 || st.Cli.Contexts[0].Tool != "kubectl" || st.Cli.Contexts[1].Name != "prod" {
			t.Fatalf("cli contexts = %+v", st.Cli.Contexts)
		}
	})

	t.Run("ApplyDockerSelected updates selected context", func(t *testing.T) {
		a.ApplyDockerSelected("colima")
		st, _ := a.Snapshot.Tool("docker")
		if st.Docker.Selected != "colima" {
			t.Fatalf("docker = %+v", st.Docker)
		}
	})

	t.Run("ApplyPackageManager updates snapshot and clears upgraded package badge in PackageUpdates", func(t *testing.T) {
		a.ApplyPackageManager(inventory.PackageManager{
			ID:           "brew",
			Name:         "Homebrew",
			Path:         "/opt/homebrew/bin/brew",
			UpdatesKnown: false, // simulate quick re-read without re-running outdated
			Packages: []inventory.SystemPackage{
				{Name: "git", Version: "2.46.0"},
				{Name: "jq", Version: "1.7.0"},
			},
		})
		overlay := a.PackageUpdates["/opt/homebrew/bin/brew"]
		byName := map[string]inventory.SystemPackage{}
		for _, p := range overlay.Packages {
			byName[p.Name] = p
		}
		if byName["git"].Available != "" || byName["git"].Version != "2.46.0" {
			t.Errorf("upgraded git package = %+v, want Available cleared", byName["git"])
		}
		if byName["jq"].Available != "1.7.1" {
			t.Errorf("untouched jq package = %+v, want Available 1.7.1 preserved", byName["jq"])
		}
	})

	t.Run("ApplyAIState updates skills and MCP servers", func(t *testing.T) {
		a.ApplyAIState(
			[]inventory.Skill{{Name: "test-skill"}},
			[]inventory.MCPServer{{Name: "hearth"}},
			nil,
		)
		if len(a.Snapshot.Skills) != 1 || a.Snapshot.Skills[0].Name != "test-skill" || len(a.Snapshot.MCP) != 1 {
			t.Fatalf("skills=%+v mcp=%+v", a.Snapshot.Skills, a.Snapshot.MCP)
		}
	})

	t.Run("ApplyToolState updates tool and real full scan still satisfies hasFreshSnapshot", func(t *testing.T) {
		a.ApplyToolState(inventory.ToolState{Tool: "node", Installations: []inventory.Installation{{Tool: "node", Version: "22.1.0"}}})
		if st, ok := a.Snapshot.Tool("node"); !ok || len(st.Installations) != 1 {
			t.Fatalf("node tool not patched: %+v", st)
		}
		if a.op.hasFreshSnapshot(a) {
			t.Fatal("targeted patch prematurely triggered hasFreshSnapshot")
		}
		// A subsequent real full scan replaces a.Snapshot without touching op.beforeSnapshot.
		fullScan := *a.Snapshot
		a.Snapshot = &fullScan
		if !a.op.hasFreshSnapshot(a) {
			t.Fatal("full scan should satisfy hasFreshSnapshot")
		}
	})
}

func TestV15PolishSidebarBlueprintTrayAndMCP(t *testing.T) {
	t.Run("collapsible sidebar sections persist state", func(t *testing.T) {
		a := NewApp()
		a.Snapshot = found("node", "go")
		saves := 0
		a.OnSettings = func() { saves++ }
		tt := ui.NewTester(a.View, 1280, 1200)
		if !tt.HasText(locales.QuotasTitle()) {
			t.Fatalf("expected AI section expanded initially")
		}
		if err := tt.Click(locales.SectionAI()); err != nil {
			t.Fatalf("collapse AI section: %v", err)
		}
		tt.Frame()
		if !slices.Contains(a.SidebarCollapsed, "ai") || saves != 1 {
			t.Fatalf("SidebarCollapsed=%v saves=%d", a.SidebarCollapsed, saves)
		}
		if tt.HasText(locales.QuotasTitle()) {
			t.Fatalf("expected AI items hidden after collapsing AI section")
		}
		if err := tt.Click(locales.SectionAI()); err != nil {
			t.Fatalf("expand AI section: %v", err)
		}
		tt.Frame()
		if !tt.HasText(locales.QuotasTitle()) || slices.Contains(a.SidebarCollapsed, "ai") {
			t.Fatalf("expected AI section expanded again; SidebarCollapsed=%v", a.SidebarCollapsed)
		}
	})

	t.Run("Blueprint in Settings Data and Command Palette entries", func(t *testing.T) {
		a := NewApp()
		a.Snapshot = calmSnapshot()
		a.SaveBlueprint = func([]byte, func(string, error)) {}
		a.OpenBlueprint = func(func(string, []byte, error)) {}
		idx := a.searchIndex()
		wantIDs := []string{changesPage.path, "action:blueprint-export", "action:blueprint-import", "action:tour"}
		for _, id := range wantIDs {
			if !slices.ContainsFunc(idx, func(r searchResult) bool { return r.id == id }) {
				t.Errorf("searchIndex missing %q", id)
			}
		}
		a.OpenSettingsTab(settingsTabData)
		tt := ui.NewTester(a.View, 1280, 900)
		tt.Advance(time.Second)
		hasTexts(t, tt, locales.BlueprintCardTitle(), locales.BlueprintCardExport(), locales.BlueprintCardImport())
	})

	t.Run("tray header keeps service count with active MCP and agents section can be hidden", func(t *testing.T) {
		a := NewApp()
		a.Snapshot = &inventory.Snapshot{
			MCP: []inventory.MCPServer{{Name: "github", Agent: "claude"}},
			Tools: []inventory.ToolState{{
				Tool: "databases",
				Databases: &inventory.DatabaseState{
					Listeners: []inventory.DatabaseListener{
						{Port: "3000", Process: "node", PID: "4242", Address: "127.0.0.1"},
					},
				},
			}},
		}
		a.RadarSessions = []inventory.ActiveAgentSession{{PID: "99", Agent: "claude"}}
		tt := ui.NewTester(func(c *ui.Context) {
			a.TrayPopoverView(c, TrayPopoverActions{})
		}, trayPopoverWidth, trayPopoverMaxHeight)
		texts := strings.Join(tt.Texts(), "\n")
		if !strings.Contains(texts, locales.TrayPopoverServicesCount(1)) {
			t.Fatalf("expected service count in tray header even when MCP is active; got:\n%s", texts)
		}
		if !strings.Contains(texts, strings.ToUpper(locales.TrayAgentsSection())) {
			t.Fatalf("expected AI agent sessions section visible by default")
		}
		a.TrayHiddenSections = []string{traySectionAgents}
		tt.Frame()
		texts = strings.Join(tt.Texts(), "\n")
		if strings.Contains(texts, strings.ToUpper(locales.TrayAgentsSection())) {
			t.Fatalf("expected AI agent sessions section hidden when in TrayHiddenSections")
		}
	})

	t.Run("built-in Hearth MCP stays visible when filtering by agent", func(t *testing.T) {
		a := NewApp()
		a.HearthExecutable = "/usr/local/bin/hearth"
		a.Snapshot = &inventory.Snapshot{
			Agents: []inventory.Agent{
				{ID: "claude", Installations: []inventory.Installation{{Tool: "claude", Path: "/usr/local/bin/claude"}}},
				{ID: "cursor", Installations: []inventory.Installation{{Tool: "cursor", Path: "/usr/local/bin/cursor"}}},
			},
			MCP: []inventory.MCPServer{
				{Name: "github", Agent: "cursor", Transport: "stdio", Command: "npx"},
			},
		}
		a.mcpAgent = "cursor"
		a.router.Push(mcpPage)
		tt := ui.NewTester(a.View, 1280, 900)
		tt.Advance(time.Second)
		hasTexts(t, tt, "hearth", "github")
	})
}
