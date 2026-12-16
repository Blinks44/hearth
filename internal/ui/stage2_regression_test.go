package ui

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/history"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/sysmon"
	"github.com/Blinks44/hearth/locales"
)

func stage2App(now time.Time) *App {
	a := cleanupApp()
	a.Snapshot.Taken = now
	a.Snapshot.Tools = append(a.Snapshot.Tools,
		dockerSnapshot().Tools[0],
		kubeApp().Snapshot.Tools[0],
		inventory.ToolState{
			Tool: "packages",
			PackageManagers: []inventory.PackageManager{{
				ID: "brew", Name: "Homebrew", Path: "/opt/homebrew/bin/brew", Version: "4.5.0", UpdatesKnown: true,
				Packages: []inventory.SystemPackage{
					{Name: "ripgrep", Version: "14.1.0", Available: "14.1.1", Kind: "formula"},
				},
			}},
		},
		inventory.ToolState{
			Tool: "editors",
			Editors: &inventory.EditorsState{
				Editors: []inventory.Editor{{
					ID: "vscode", Name: "VS Code", Version: "1.96.2",
					App: "/Applications/Visual Studio Code.app", Command: "code", CommandPath: "/usr/local/bin/code",
				}},
			},
		},
	)
	a.Resources = sampleResourcesSnapshot(now, 10, true)
	a.History = []history.Entry{{
		Taken: now.Add(-time.Hour),
		Changes: []history.Change{{
			Kind: history.Added, Area: history.Copy, Name: "bun", Manager: "script",
			Path: home + "/.bun/bin/bun", Root: home + "/.bun", To: "1.2.5",
		}},
	}}
	return a
}

// TestStage2HistoryNavigationAndSidebarRootReturn verifies browser-like
// Back/Forward history navigation in the toolbar and returning to a section
// root when clicking an already-active sidebar item from a nested sub-route.
func TestStage2HistoryNavigationAndSidebarRootReturn(t *testing.T) {
	a := NewApp()
	a.Home = home
	a.Snapshot = dockerSnapshot()
	// Make orbstack running so entering the engine sub-route works directly.
	a.Snapshot.Tools[0].Docker.Contexts[0].Status = "running"
	tt := ui.NewTester(a.View, 1280, 900)
	tt.Advance(time.Second)

	if a.router.CanGoBack() || a.router.CanGoForward() {
		t.Fatalf("expected empty history on initial screen, back=%v forward=%v", a.router.CanGoBack(), a.router.CanGoForward())
	}

	// Navigate: Overview -> Docker landing -> Docker engine -> Editors.
	a.router.Push("/tools/docker")
	tt.Advance(time.Second)
	enginePath := dockerEnginePath("orbstack")
	a.router.Push(enginePath)
	tt.Advance(time.Second)
	a.router.Push(editorsPage)
	tt.Advance(time.Second)

	if !a.router.CanGoBack() || a.router.CanGoForward() {
		t.Fatalf("expected back=true forward=false on Editors, got back=%v forward=%v", a.router.CanGoBack(), a.router.CanGoForward())
	}

	// Click Back twice: Editors -> Docker engine -> Docker landing.
	if err := tt.Click(locales.NavBack()); err != nil {
		t.Fatalf("click Back (1): %v", err)
	}
	tt.Advance(time.Second)
	if a.router.Path() != dockerEnginePage || a.router.Query("context") != "orbstack" {
		t.Fatalf("after 1st Back: got path=%q context=%q, want %q orbstack", a.router.Path(), a.router.Query("context"), dockerEnginePage)
	}

	if err := tt.Click(locales.NavBack()); err != nil {
		t.Fatalf("click Back (2): %v", err)
	}
	tt.Advance(time.Second)
	if a.router.Path() != "/tools/docker" {
		t.Fatalf("after 2nd Back: got %q, want /tools/docker", a.router.Path())
	}

	// Click Forward: Docker landing -> Docker engine.
	if err := tt.Click(locales.NavForward()); err != nil {
		t.Fatalf("click Forward: %v", err)
	}
	tt.Advance(time.Second)
	if a.router.Path() != dockerEnginePage || a.router.Query("context") != "orbstack" {
		t.Fatalf("after Forward: got path=%q context=%q, want %q orbstack", a.router.Path(), a.router.Query("context"), dockerEnginePage)
	}

	// Second click on active sidebar item "Docker" from nested engine sub-route returns to /tools/docker.
	if err := tt.Click("Docker"); err != nil {
		t.Fatalf("click active Docker sidebar item: %v", err)
	}
	tt.Advance(time.Second)
	if a.router.Path() != "/tools/docker" {
		t.Fatalf("clicking active Docker in sidebar from sub-route went to %q, want /tools/docker", a.router.Path())
	}
}

// TestStage2HelpPopoverToggleAndAutoClose verifies the toolbar (i) help popover
// opens, shows page help, auto-closes on navigation, and that Editors collapses
// its Hints rail when no hints are present.
func TestStage2HelpPopoverToggleAndAutoClose(t *testing.T) {
	a := stage2App(time.Date(2026, 11, 30, 12, 0, 0, 0, time.Local))
	tt := ui.NewTester(a.View, 1280, 820)
	tt.Advance(time.Second)

	cases := []struct {
		path string
		want string
	}{
		{"/tools/docker", strings.ToUpper(locales.DockerHow())},
		{kubePage, strings.ToUpper(locales.KubeHow())},
		{packagesPage, strings.ToUpper(locales.PkgHowTitle())},
		{updatesPage, strings.ToUpper(locales.CleanupAtOnce())},
		{cleanupPage, strings.ToUpper(locales.CleanupAtOnce())},
		{portsPage, strings.ToUpper(locales.PortsQuickTitle())},
		{editorsPage, strings.ToUpper(locales.EditorsUntouched())},
		{changesPage.path, strings.ToUpper(locales.ChangesKept())},
	}

	for _, tc := range cases {
		a.router.Push(tc.path)
		tt.Advance(time.Second)
		if a.helpOpen {
			t.Fatalf("%s: help popover must auto-close after navigation", tc.path)
		}
		if tt.HasText(tc.want) {
			t.Fatalf("%s: static help %q should be collapsed before clicking info button", tc.path, tc.want)
		}
		if err := tt.Click(locales.HelpInfoLabel()); err != nil {
			t.Fatalf("%s: click info button: %v", tc.path, err)
		}
		tt.Frame()
		if !a.helpOpen || !tt.HasText(tc.want) {
			t.Fatalf("%s: expected help popover open with %q, open=%v", tc.path, tc.want, a.helpOpen)
		}
	}

	// Navigating away from the last page auto-closes the open popover.
	a.router.Push(overview.path)
	tt.Advance(time.Second)
	if a.helpOpen {
		t.Fatal("help popover stayed open after navigating to Overview")
	}

	// Editors without hints renders full-width table without the Hints side rail.
	a.router.Push(editorsPage)
	tt.Advance(time.Second)
	if tt.HasText(locales.EditorsHints()) {
		t.Fatalf("Editors without hints should collapse the Hints side column: %q", tt.Texts())
	}
}

// TestStage2LocaleDecimalsAndFrenchICU verifies locale-aware decimal formatting
// across Resources/Ports/Tray popover and checks that all 9 previously broken
// French ICU date/number placeholders format cleanly without raw braces.
func TestStage2LocaleDecimalsAndFrenchICU(t *testing.T) {
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.Local)
	snap := sampleResourcesSnapshot(now, 10, true)
	snap.CPU.Load1 = 2.45
	snap.Processes = []sysmon.ProcessInfo{{
		PID: 1234, Name: "node", Detail: "dev server", Own: true,
		CPU: 14.6, MemBytes: 3_865_470_566, Category: sysmon.CatDevServer, Badge: "Node",
	}}

	for _, tc := range []struct {
		lang     string
		wantCPU  string
		wantMem  string
		wantLoad string
		wantPort string
	}{
		{"en", "14.6%", "3.6 GB", "2.45", "14.6%"},
		{"ru", "14,6%", "3,6 ГБ", "2,45", "14,6%"},
		{"de", "14,6%", "3,6 GB", "2,45", "14,6%"},
		{"fr", "14,6%", "3,6 Go", "2,45", "14,6%"},
		{"es", "14,6%", "3,6 GB", "2,45", "14,6%"},
	} {
		t.Run(tc.lang, func(t *testing.T) {
			withLocale(t, tc.lang)
			a := NewApp()
			a.Home = home
			a.Resources = snap
			a.router.Push(resourcesPage)
			tt := ui.NewTester(a.View, 1280, 820)
			tt.Advance(time.Second)

			hasTexts(t, tt, tc.wantCPU, tc.wantMem)
			if !strings.Contains(strings.Join(tt.Texts(), " "), tc.wantLoad) {
				t.Errorf("%s: missing formatted load %q in %q", tc.lang, tc.wantLoad, tt.Texts())
			}
			if got := formatPortCPU(14.6, 1024); got != tc.wantPort {
				t.Errorf("%s: formatPortCPU(14.6) = %q, want %q", tc.lang, got, tc.wantPort)
			}
		})
	}

	// Verify all 9 fixed French ICU placeholders render cleanly without raw braces or broken skeletons.
	t.Run("fr_icu_placeholders", func(t *testing.T) {
		withLocale(t, "fr")
		samples := []struct {
			name string
			got  string
		}{
			{"CheckedOn", locales.CheckedOn(now)},
			{"VersionsAsOf", locales.VersionsAsOf(now)},
			{"NoteSupportUntil", locales.NoteSupportUntil(now)},
			{"SizeGb", locales.SizeGb(3.6)},
			{"ReasonUnchanged", locales.ReasonUnchanged(now)},
			{"AgoOn", locales.AgoOn(now)},
			{"ChangesSince", locales.ChangesSince(now)},
			{"ChangesOn", locales.ChangesOn(now)},
			{"ChangesTryCaption", locales.ChangesTryCaption(now)},
		}
		for _, s := range samples {
			if s.got == "" || strings.ContainsAny(s.got, "{}") || strings.Contains(s.got, "::") {
				t.Errorf("fr %s formatted unexpectedly: %q", s.name, s.got)
			}
		}
	})

	// Verify Services & Ports zero-RAM summary uses the localized memory unit (never hardcoded "0 B").
	t.Run("ports_zero_ram_unit", func(t *testing.T) {
		for _, tc := range []struct {
			lang string
			want string
		}{
			{"en", "0 MB RAM"},
			{"ru", "0 МБ RAM"},
			{"fr", "0 Mo RAM"},
		} {
			withLocale(t, tc.lang)
			a := NewApp()
			a.Home = home
			snap := calmSnapshot()
			snap.Tools = append(snap.Tools, inventory.ToolState{
				Tool: "databases",
				Databases: &inventory.DatabaseState{
					Listeners: []inventory.DatabaseListener{{Port: "3000", Process: "node", PID: "42"}},
				},
			})
			a.Snapshot = snap
			a.router.Push(portsPage)
			tt := ui.NewTester(a.View, 1280, 820)
			tt.Advance(time.Second)
			if !slices.ContainsFunc(tt.Texts(), func(s string) bool { return strings.Contains(s, tc.want) }) {
				t.Fatalf("%s: missing %q in %q", tc.lang, tc.want, tt.Texts())
			}
			if slices.ContainsFunc(tt.Texts(), func(s string) bool { return strings.Contains(s, "0 B RAM") }) {
				t.Fatalf("%s: ports subtitle showed hardcoded 0 B RAM: %q", tc.lang, tt.Texts())
			}
		}
	})
}

// TestStage2MultiLocaleNoOverflow renders updated Stage 2 screens across all 6
// locales at standard (1280x820) and narrow (1000x680) widths, asserting no
// accessible element overflows the viewport width.
func TestStage2MultiLocaleNoOverflow(t *testing.T) {
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.Local)
	routes := []string{
		problemsPage,
		updatesPage,
		cleanupPage,
		portsPage,
		editorsPage,
		resourcesPage,
		pathPage,
		"/tools/docker",
		kubePage,
		packagesPage,
		settings.path,
	}
	for _, lang := range languageTags {
		t.Run(lang, func(t *testing.T) {
			withLocale(t, lang)
			a := stage2App(now)
			a.Locale = lang
			for _, sz := range [][2]int{{1280, 820}, {1000, 680}} {
				tt := ui.NewTester(a.View, float32(sz[0]), float32(sz[1]))
				for _, route := range routes {
					a.router.Push(route)
					tt.Advance(time.Second)
					for _, node := range tt.AccessAll() {
						if node.Bounds.W <= 0 || node.Bounds.H <= 0 {
							continue
						}
						if node.Bounds.X+node.Bounds.W > float32(sz[0])+1 {
							t.Errorf("[%s %dx%d %s] element %q overflows viewport: x=%.1f w=%.1f",
								lang, sz[0], sz[1], route, node.Name, node.Bounds.X, node.Bounds.W)
						}
					}
				}
			}
		})
	}
}
