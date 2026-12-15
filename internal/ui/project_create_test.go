package ui

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/locales"
)

func fullScaffoldSnapshot() *inventory.Snapshot {
	return &inventory.Snapshot{
		Tools: []inventory.ToolState{
			{
				Tool: "php",
				Installations: []inventory.Installation{{
					Tool: "php", Version: "8.4.5", Path: "/opt/homebrew/bin/php", OnPath: 1,
				}},
			},
			{
				Tool: "composer",
				Installations: []inventory.Installation{{
					Tool: "composer", Version: "2.8.6", Path: "/opt/homebrew/bin/composer", OnPath: 1,
				}},
			},
			{
				Tool: "node",
				Installations: []inventory.Installation{{
					Tool: "node", Version: "22.14.0", Path: "/opt/homebrew/bin/node", OnPath: 1,
				}},
			},
			{
				Tool: "pnpm",
				Installations: []inventory.Installation{{
					Tool: "pnpm", Version: "10.6.0", Path: "/opt/homebrew/bin/pnpm", OnPath: 1,
				}},
			},
			{
				Tool: "go",
				Installations: []inventory.Installation{{
					Tool: "go", Version: "1.27.3", Path: "/opt/homebrew/bin/go", OnPath: 1,
				}},
			},
			{
				Tool: "rust",
				Installations: []inventory.Installation{{
					Tool: "rust", Version: "1.99.0", Path: "/Users/dev/.cargo/bin/rustc", OnPath: 1,
				}},
			},
			{
				Tool: "packages",
				PackageManagers: []inventory.PackageManager{
					{ID: "brew", Name: "Homebrew", Path: "/opt/homebrew/bin/brew"},
					{ID: "apt", Name: "APT", Path: "/usr/bin/apt-get"},
					{ID: "winget", Name: "WinGet", Path: `C:\Windows\System32\winget.exe`},
				},
			},
		},
	}
}

func TestProjectCreateFlowAndSubmit(t *testing.T) {
	parent := t.TempDir()
	a := NewApp()
	a.Home = parent
	a.Snapshot = fullScaffoldSnapshot()

	var added []string
	a.AddProjects = func(dirs []string) { added = append(added, dirs...) }
	a.BuildPlan = func(build func(sysenv.Env, ops.Terminal) (ops.Plan, error), done func(ops.Plan, error)) {
		p, err := build(sysenv.Env{"HOME=" + parent, "PATH=/opt/homebrew/bin:/usr/bin"}, nil)
		done(p, err)
	}
	a.RunPlan = func(plan ops.Plan, update func(ops.State)) func() {
		steps := make([]ops.StepStatus, len(plan.Steps))
		for i := range steps {
			steps[i] = ops.Done
		}
		update(ops.State{Phase: ops.Succeeded, Steps: steps, Verified: "Created project"})
		return func() {}
	}

	a.router.Push(projectsPage.path)
	tt := ui.NewTester(a.View, 1280, 820)
	a.NotifyAll()
	tt.Advance(time.Second)

	if err := tt.Click(locales.ProjectCreateButton()); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	// First open defaults to the first framework alphabetically (AdonisJS).
	if a.createForm.req.FrameworkID != "adonisjs" {
		t.Fatalf("initial FrameworkID = %q, want adonisjs", a.createForm.req.FrameworkID)
	}
	hasTexts(t, tt, locales.ProjectCreateTitle(), "AdonisJS", "Astro", "Expo", "Hono", "Laravel", "Next.js", "Nuxt", "Rsbuild", "SvelteKit", "TanStack Start", "Vite")

	// Select Rsbuild in the rail and verify create-rsbuild subtitle and preview.
	if err := tt.Click("Rsbuild"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.createForm.req.FrameworkID != "rsbuild" {
		t.Fatalf("FrameworkID = %q, want rsbuild", a.createForm.req.FrameworkID)
	}
	hasTexts(t, tt, "create-rsbuild")
	if !strings.Contains(strings.Join(tt.Texts(), "\n"), "rsbuild@latest") {
		t.Fatalf("expected rsbuild@latest preview in %q", tt.Texts())
	}

	// Select Laravel in the rail and verify PHP/Go/Rust runtime switcher appears.
	if err := tt.Click("Laravel"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	hasTexts(t, tt, "Laravel (PHP)", "Laravel (Go)", "Laravel (Rust)")

	// Switch to Laravel (Go) and verify beta/runtime note appears.
	if err := tt.Click("Laravel (Go)"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.createForm.req.FrameworkID != "laravel-go" {
		t.Fatalf("FrameworkID = %q, want laravel-go", a.createForm.req.FrameworkID)
	}
	hasTexts(t, tt, locales.ProjectCreateLaravelRuntimeNote("Go 1.27+"))

	// Switching to Next.js and back to Laravel remembers the last Laravel runtime.
	if err := tt.Click("Next.js"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Laravel"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.createForm.req.FrameworkID != "laravel-go" {
		t.Fatalf("FrameworkID after returning to Laravel = %q, want laravel-go", a.createForm.req.FrameworkID)
	}

	// Closing and reopening remembers the last chosen framework for this session.
	if err := tt.Click(locales.Cancel()); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if err := tt.Click(locales.ProjectCreateButton()); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if a.createForm.req.FrameworkID != "laravel-go" {
		t.Fatalf("FrameworkID after reopen = %q, want laravel-go", a.createForm.req.FrameworkID)
	}

	// Switch to Next.js, enter a project name, verify command and destination preview.
	if err := tt.Click("Next.js"); err != nil {
		t.Fatal(err)
	}
	a.createForm.req.Name = "shop-next"
	a.NotifyAll()
	tt.Frame()
	hasTexts(t, tt, locales.ProjectCreateDestination(filepath.Join("~", "shop-next")))
	if !strings.Contains(strings.Join(tt.Texts(), "\n"), "create-next-app") {
		t.Fatalf("expected create-next-app preview in %q", tt.Texts())
	}

	// Submit opens the reviewed ops.Plan confirmation dialog.
	if err := tt.Click(locales.ProjectCreateAction()); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if a.op == nil {
		t.Fatal("expected scaffold operation plan dialog to open")
	}
	if len(a.op.plan.Steps) != 1 || !slices.Contains(a.op.plan.Steps[0].Argv, "create-next-app@latest") {
		t.Fatalf("unexpected scaffold plan steps: %+v", a.op.plan.Steps)
	}

	// Confirming runs the plan, adds the new project, and navigates to it.
	if err := tt.Click(locales.ProjectCreatePlanAction()); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	wantTarget := filepath.Join(parent, "shop-next")
	if len(added) != 1 || added[0] != wantTarget {
		t.Fatalf("added projects = %v, want [%s]", added, wantTarget)
	}
	if got := a.router.Location(); got != projectPath(wantTarget) {
		t.Fatalf("route after create = %q, want %q", got, projectPath(wantTarget))
	}
}

func TestProjectCreateMissingToolWarningAndInstall(t *testing.T) {
	for _, sz := range [][2]int{{1280, 820}, {1000, 680}} {
		parent := t.TempDir()
		a := NewApp()
		a.Home = parent
		// Snapshot has package managers but no PHP/Composer/Node/pnpm.
		a.Snapshot = &inventory.Snapshot{
			Tools: []inventory.ToolState{{
				Tool: "packages",
				PackageManagers: []inventory.PackageManager{
					{ID: "brew", Name: "Homebrew", Path: "/opt/homebrew/bin/brew"},
					{ID: "apt", Name: "APT", Path: "/usr/bin/apt-get"},
					{ID: "winget", Name: "WinGet", Path: `C:\Windows\System32\winget.exe`},
				},
			}},
		}
		a.BuildPlan = func(build func(sysenv.Env, ops.Terminal) (ops.Plan, error), done func(ops.Plan, error)) {
			p, err := build(sysenv.Env{"HOME=" + parent}, nil)
			done(p, err)
		}

		a.openCreateProjectDialog()
		a.createForm.selectFramework("laravel-php")
		a.router.Push(projectsPage.path)
		tt := ui.NewTester(a.View, float32(sz[0]), float32(sz[1]))
		a.NotifyAll()
		tt.Advance(time.Second)

		warnLabel := locales.ProjectCreateMissingShort("php, composer")
		installLabel := locales.ProjectCreateInstallTool(setupTitle("php"))
		hasTexts(t, tt, warnLabel, installLabel)

		warnRect, ok := tt.Find(warnLabel)
		if !ok {
			t.Fatalf("[%dx%d] missing warning text %q", sz[0], sz[1], warnLabel)
		}
		installRect, ok := tt.Find(installLabel)
		if !ok {
			t.Fatalf("[%dx%d] missing install CTA %q", sz[0], sz[1], installLabel)
		}
		submitRect, ok := tt.Find(locales.ProjectCreateAction())
		if !ok {
			t.Fatalf("[%dx%d] missing submit button", sz[0], sz[1])
		}
		if warnRect.Y+warnRect.H >= submitRect.Y {
			t.Errorf("[%dx%d] missing-tools banner (bottom=%.0f) overlaps footer (top=%.0f)", sz[0], sz[1], warnRect.Y+warnRect.H, submitRect.Y)
		}
		if installRect.X < warnRect.X+warnRect.W-1 {
			t.Errorf("[%dx%d] install button (x=%.0f) overlaps warning text (right=%.0f)", sz[0], sz[1], installRect.X, warnRect.X+warnRect.W)
		}
		if submitRect.Y+submitRect.H > float32(sz[1]) {
			t.Errorf("[%dx%d] footer overflows viewport: bottom=%.0f > %d", sz[0], sz[1], submitRect.Y+submitRect.H, sz[1])
		}
	}
}

func TestProjectCreateFrameworkBrandLogos(t *testing.T) {
	for _, fw := range ops.ScaffoldFrameworks() {
		if _, ok := loadIcon("logo/" + fw.Logo); !ok {
			t.Errorf("framework %q logo %q did not load", fw.ID, fw.Logo)
		}
	}
	for _, slug := range []string{"nextdotjs-dark", "astro-dark", "tanstack-dark", "expo-dark"} {
		if _, ok := loadIcon("logo/" + slug); !ok {
			t.Errorf("dark framework logo %q did not load", slug)
		}
	}
}

func TestProjectCreateOpenInTerminal(t *testing.T) {
	parent := t.TempDir()
	a := NewApp()
	a.Home = parent
	a.Snapshot = fullScaffoldSnapshot()
	a.BuildPlan = func(build func(sysenv.Env, ops.Terminal) (ops.Plan, error), done func(ops.Plan, error)) {
		p, err := build(sysenv.Env{"HOME=" + parent}, nil)
		done(p, err)
	}

	var termDir string
	var termArgv []string
	a.RunScriptInTerminal = func(dir string, argv []string, done func(error)) {
		termDir = dir
		termArgv = slices.Clone(argv)
		done(nil)
	}

	a.openCreateProjectDialog()
	a.createForm.selectFramework("tanstack-start")
	a.createForm.req.Name = "my-start"
	a.router.Push(projectsPage.path)
	tt := ui.NewTester(a.View, 1280, 820)
	a.NotifyAll()
	tt.Advance(time.Second)

	if err := tt.Click(locales.ProjectCreateOpenTerminal()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if termDir != filepath.Clean(parent) {
		t.Fatalf("terminal dir = %q, want %q", termDir, filepath.Clean(parent))
	}
	if !slices.Contains(termArgv, "@tanstack/cli@latest") || !slices.Contains(termArgv, "my-start") {
		t.Fatalf("unexpected interactive argv: %v", termArgv)
	}
	if a.createForm != nil {
		t.Fatal("expected create dialog to close after opening terminal")
	}
}

func TestProjectCreateCommandPalette(t *testing.T) {
	a := NewApp()
	a.Home = t.TempDir()
	a.Snapshot = fullScaffoldSnapshot()
	a.BuildPlan = func(build func(sysenv.Env, ops.Terminal) (ops.Plan, error), done func(ops.Plan, error)) {
		p, err := build(sysenv.Env{"HOME=" + a.Home}, nil)
		done(p, err)
	}
	a.search.open = true
	a.search.query = "laravel"
	tt := ui.NewTester(a.View, 1280, 820)
	a.NotifyAll()
	tt.Advance(time.Second)

	if !tt.HasText(locales.ProjectCreateTitle()) {
		t.Fatalf("expected %q in command palette results, got %q", locales.ProjectCreateTitle(), tt.Texts())
	}
}

func TestProjectCreateLayoutStandardAndNarrowLocales(t *testing.T) {
	for _, locale := range []string{"en", "ru"} {
		t.Run(locale, func(t *testing.T) {
			i18n.SetLocaleFunc(func() string { return locale })
			t.Cleanup(func() { i18n.SetLocaleFunc(nil) })

			for _, sz := range [][2]int{{1280, 820}, {1000, 680}} {
				a := NewApp()
				a.Home = t.TempDir()
				a.Snapshot = fullScaffoldSnapshot()
				a.Projects = testProjects()
				a.ChooseFolder = func() {}
				a.FindProjects = func() {}
				a.BuildPlan = func(build func(sysenv.Env, ops.Terminal) (ops.Plan, error), done func(ops.Plan, error)) {
					p, err := build(sysenv.Env{"HOME=" + a.Home}, nil)
					done(p, err)
				}
				a.RunScriptInTerminal = func(string, []string, func(error)) {}
				a.router.Push(projectsPage.path)

				tt := ui.NewTester(a.View, float32(sz[0]), float32(sz[1]))
				a.NotifyAll()
				tt.Advance(time.Second)

				// Check the compact 2-button header (Find projects + Add ▾) stays inside the window and does not overlap the title.
				titleRect, ok := tt.Find(locales.ProjectsTitle())
				if !ok {
					t.Fatalf("[%s %dx%d] missing page title %q", locale, sz[0], sz[1], locales.ProjectsTitle())
				}
				buttons := []string{
					locales.FindProjects(),
					locales.ProjectsAddMenu(),
				}
				var prevRight float32
				for _, label := range buttons {
					r, ok := tt.Find(label)
					if !ok {
						t.Fatalf("[%s %dx%d] missing header button %q", locale, sz[0], sz[1], label)
					}
					if r.X < titleRect.X+titleRect.W {
						t.Errorf("[%s %dx%d] button %q (x=%.0f) overlaps title (right=%.0f)", locale, sz[0], sz[1], label, r.X, titleRect.X+titleRect.W)
					}
					if r.X+r.W > float32(sz[0]) {
						t.Errorf("[%s %dx%d] button %q overflows right edge: right=%.0f > %d", locale, sz[0], sz[1], label, r.X+r.W, sz[0])
					}
					if prevRight > 0 && r.X < prevRight-1 {
						t.Errorf("[%s %dx%d] button %q (x=%.0f) overlaps previous button (right=%.0f)", locale, sz[0], sz[1], label, r.X, prevRight)
					}
					prevRight = r.X + r.W
				}

				// Open the Add menu, verify all 3 options are listed, and open the New project modal.
				if err := tt.Click(locales.ProjectsAddMenu()); err != nil {
					t.Fatalf("[%s %dx%d] click add menu: %v", locale, sz[0], sz[1], err)
				}
				tt.Advance(time.Second)
				hasTexts(t, tt, locales.AddFolder(), locales.ProjectCreateButton(), locales.GitCloneButton())
				if err := tt.Click(locales.ProjectCreateButton()); err != nil {
					t.Fatalf("[%s %dx%d] click create: %v", locale, sz[0], sz[1], err)
				}
				tt.Advance(time.Second)
				for _, fwID := range []string{"adonisjs", "nextjs", "rsbuild", "tanstack-start"} {
					a.createForm.selectFramework(fwID)
					tt.Frame()
					submitRect, ok := tt.Find(locales.ProjectCreateAction())
					if !ok {
						t.Fatalf("[%s %dx%d %s] missing submit button", locale, sz[0], sz[1], fwID)
					}
					for _, label := range []string{locales.ProjectCreateOpenTerminal(), locales.Cancel(), locales.ProjectCreateAction()} {
						r, ok := tt.Find(label)
						if !ok {
							t.Fatalf("[%s %dx%d %s] missing dialog footer button %q", locale, sz[0], sz[1], fwID, label)
						}
						if r.Y+r.H > float32(sz[1]) || r.X+r.W > float32(sz[0]) {
							t.Errorf("[%s %dx%d %s] dialog button %q out of viewport: %+v", locale, sz[0], sz[1], fwID, label, r)
						}
					}
					if gitRect, ok := tt.Find(locales.ProjectCreateGitInit()); ok && gitRect.Y+gitRect.H >= submitRect.Y {
						t.Errorf("[%s %dx%d %s] git option (bottom=%.0f) overlaps footer (top=%.0f)", locale, sz[0], sz[1], fwID, gitRect.Y+gitRect.H, submitRect.Y)
					}
				}
			}
		})
	}
}

func TestSlidingIndicatorsSwitchCleanly(t *testing.T) {
	a := NewApp()
	a.Home = t.TempDir()
	a.Snapshot = fullScaffoldSnapshot()
	a.Projects = testProjects()
	a.BuildPlan = func(build func(sysenv.Env, ops.Terminal) (ops.Plan, error), done func(ops.Plan, error)) {
		p, err := build(sysenv.Env{"HOME=" + a.Home}, nil)
		done(p, err)
	}

	tt := ui.NewTester(a.View, 1280, 820)
	a.NotifyAll()
	tt.Advance(time.Second)

	// Main sidebar navigation across scrollable items and Settings.
	if err := tt.Click(locales.ProjectsTitle()); err != nil {
		t.Fatal(err)
	}
	tt.Advance(500 * time.Millisecond)
	if a.router.Path() != projectsPage.path {
		t.Fatalf("path = %q, want %q", a.router.Path(), projectsPage.path)
	}

	// Segmented tabs inside Projects page.
	if err := tt.Click(locales.ProjectsFilterRunning()); err != nil {
		t.Fatal(err)
	}
	tt.Advance(500 * time.Millisecond)
	if a.projectsTab != 1 {
		t.Fatalf("projectsTab = %d, want 1", a.projectsTab)
	}

	// New project modal rail + Laravel PHP/Go/Rust runtime switcher (verify no horizontal width shift).
	a.openCreateProjectDialog()
	tt.Frame()
	tt.Advance(500 * time.Millisecond)
	if err := tt.Click("Laravel"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(500 * time.Millisecond)
	rustBefore, ok := tt.Find("Laravel (Rust)")
	if !ok {
		t.Fatal("missing Laravel (Rust) pill before switch")
	}
	if err := tt.Click("Laravel (Rust)"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(500 * time.Millisecond)
	if a.createForm.req.FrameworkID != "laravel-rust" {
		t.Fatalf("FrameworkID = %q, want laravel-rust", a.createForm.req.FrameworkID)
	}
	rustAfter, ok := tt.Find("Laravel (Rust)")
	if !ok {
		t.Fatal("missing Laravel (Rust) pill after switch")
	}
	if absDiff(rustBefore.X, rustAfter.X) > 1 || absDiff(rustBefore.W, rustAfter.W) > 1 {
		t.Errorf("Laravel runtime pill shifted on selection: before=%+v after=%+v", rustBefore, rustAfter)
	}
	if err := tt.Click(locales.Cancel()); err != nil {
		t.Fatal(err)
	}
	tt.Advance(500 * time.Millisecond)

	// Settings page tabs: switching active tab must not shift neighboring tab geometry.
	if err := tt.Click(locales.SettingsTitle()); err != nil {
		t.Fatal(err)
	}
	tt.Advance(500 * time.Millisecond)
	dataBefore, ok := tt.Find(locales.SettingsTabData())
	if !ok {
		t.Fatal("missing Settings Data tab before switch")
	}
	if err := tt.Click(locales.SettingsTabProjects()); err != nil {
		t.Fatal(err)
	}
	tt.Advance(500 * time.Millisecond)
	if a.settingsTab != 2 {
		t.Fatalf("settingsTab = %d, want 2", a.settingsTab)
	}
	dataAfter, ok := tt.Find(locales.SettingsTabData())
	if !ok {
		t.Fatal("missing Settings Data tab after switch")
	}
	if absDiff(dataBefore.X, dataAfter.X) > 1 || absDiff(dataBefore.W, dataAfter.W) > 1 {
		t.Errorf("Settings Data tab shifted when switching tabs: before=%+v after=%+v", dataBefore, dataAfter)
	}
}

func absDiff(a, b float32) float32 {
	if a > b {
		return a - b
	}
	return b - a
}

func TestProjectCreateLaravelCLIUpdateBannerAndPlan(t *testing.T) {
	t.Run("probe_banner_and_update_plan", func(t *testing.T) {
		parent := t.TempDir()
		a := NewApp()
		a.Home = parent
		a.Snapshot = fullScaffoldSnapshot()

		var probeCalls []bool
		currentVer := "0.5.1"
		a.ProbeLaravelCLI = func(force bool, done func(ops.LaravelCLIStatus)) {
			probeCalls = append(probeCalls, force)
			done(ops.LaravelCLIStatus{
				Path:      filepath.Join(parent, ".laravel", "bin", "laravel"),
				Version:   currentVer,
				Latest:    "0.5.2",
				ManagedBy: "official",
			})
		}
		a.BuildPlan = func(build func(sysenv.Env, ops.Terminal) (ops.Plan, error), done func(ops.Plan, error)) {
			p, err := build(sysenv.Env{"HOME=" + parent}, nil)
			done(p, err)
		}
		a.RunPlan = func(plan ops.Plan, update func(ops.State)) func() {
			currentVer = "0.5.2"
			steps := make([]ops.StepStatus, len(plan.Steps))
			for i := range steps {
				steps[i] = ops.Done
			}
			update(ops.State{Phase: ops.Succeeded, Steps: steps, Verified: locales.ProjectCreateLaravelCLIUpdateDone("0.5.2")})
			return func() {}
		}

		a.router.Push(projectsPage.path)
		a.openCreateProjectDialog()
		tt := ui.NewTester(a.View, 1280, 820)
		a.NotifyAll()
		tt.Advance(time.Second)

		// Default framework is AdonisJS: no Laravel CLI probe yet and no banner.
		if len(probeCalls) != 0 {
			t.Fatalf("unexpected Laravel CLI probe on AdonisJS: %v", probeCalls)
		}
		bannerText := locales.ProjectCreateLaravelCLIUpdateBanner("0.5.1", "0.5.2")
		if tt.HasText(bannerText) {
			t.Fatalf("update banner should not appear for AdonisJS")
		}

		// Selecting Laravel probes once and displays the banner + Update action.
		if err := tt.Click("Laravel"); err != nil {
			t.Fatal(err)
		}
		tt.Advance(time.Second)
		if !slices.Equal(probeCalls, []bool{false}) {
			t.Fatalf("probeCalls = %v, want [false]", probeCalls)
		}
		hasTexts(t, tt, bannerText, locales.ProjectCreateLaravelCLIUpdateAction())

		// Switching away hides the banner without re-probing.
		if err := tt.Click("Next.js"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if tt.HasText(bannerText) {
			t.Fatalf("update banner should hide on Next.js")
		}
		if err := tt.Click("Laravel"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if len(probeCalls) != 1 {
			t.Fatalf("returning to Laravel should reuse cached probe, got %v", probeCalls)
		}

		// Clicking Update closes the scaffold dialog and proposes the update plan.
		if err := tt.Click(locales.ProjectCreateLaravelCLIUpdateAction()); err != nil {
			t.Fatal(err)
		}
		tt.Advance(time.Second)
		if a.op == nil {
			t.Fatal("expected Laravel CLI update plan dialog to open")
		}
		if a.op.plan.Title != locales.ProjectCreateLaravelCLIUpdatePlanTitle("0.5.2") {
			t.Fatalf("plan title = %q, want %q", a.op.plan.Title, locales.ProjectCreateLaravelCLIUpdatePlanTitle("0.5.2"))
		}

		// Confirming runs the plan and forces a re-probe.
		if err := tt.Click(locales.ProjectCreateLaravelCLIUpdatePlanAction()); err != nil {
			t.Fatal(err)
		}
		tt.Advance(time.Second)
		if !slices.Equal(probeCalls, []bool{false, true}) {
			t.Fatalf("probeCalls after update = %v, want [false true]", probeCalls)
		}
		if a.laravelCLI.HasUpdate() {
			t.Fatalf("expected HasUpdate()=false after update, got %+v", a.laravelCLI)
		}
	})

	t.Run("layout_standard_narrow_en_ru", func(t *testing.T) {
		for _, locale := range []string{"en", "ru"} {
			t.Run(locale, func(t *testing.T) {
				i18n.SetLocaleFunc(func() string { return locale })
				t.Cleanup(func() { i18n.SetLocaleFunc(nil) })

				for _, sz := range [][2]int{{1280, 820}, {1000, 680}} {
					parent := t.TempDir()
					a := NewApp()
					a.Home = parent
					a.Snapshot = fullScaffoldSnapshot()
					a.BuildPlan = func(build func(sysenv.Env, ops.Terminal) (ops.Plan, error), done func(ops.Plan, error)) {
						p, err := build(sysenv.Env{"HOME=" + parent}, nil)
						done(p, err)
					}
					a.ProbeLaravelCLI = func(_ bool, done func(ops.LaravelCLIStatus)) {
						done(ops.LaravelCLIStatus{
							Path:      filepath.Join(parent, ".laravel", "bin", "laravel"),
							Version:   "0.5.1",
							Latest:    "0.5.2",
							ManagedBy: "official",
						})
					}
					a.lastScaffoldFramework = "laravel-go"
					a.openCreateProjectDialog()
					a.router.Push(projectsPage.path)

					tt := ui.NewTester(a.View, float32(sz[0]), float32(sz[1]))
					a.NotifyAll()
					tt.Advance(time.Second)

					bannerText := locales.ProjectCreateLaravelCLIUpdateBanner("0.5.1", "0.5.2")
					updateBtn := locales.ProjectCreateLaravelCLIUpdateAction()
					bannerRect, ok := tt.Find(bannerText)
					if !ok {
						t.Fatalf("[%s %dx%d] missing update banner %q", locale, sz[0], sz[1], bannerText)
					}
					btnRect, ok := tt.Find(updateBtn)
					if !ok {
						t.Fatalf("[%s %dx%d] missing update button %q", locale, sz[0], sz[1], updateBtn)
					}
					submitRect, ok := tt.Find(locales.ProjectCreateAction())
					if !ok {
						t.Fatalf("[%s %dx%d] missing submit button", locale, sz[0], sz[1])
					}
					if bannerRect.Y+bannerRect.H >= submitRect.Y {
						t.Errorf("[%s %dx%d] update banner (bottom=%.0f) overlaps footer (top=%.0f)", locale, sz[0], sz[1], bannerRect.Y+bannerRect.H, submitRect.Y)
					}
					if btnRect.X < bannerRect.X+bannerRect.W-1 {
						t.Errorf("[%s %dx%d] update button (x=%.0f) overlaps banner text (right=%.0f)", locale, sz[0], sz[1], btnRect.X, bannerRect.X+bannerRect.W)
					}
				}
			})
		}
	})
}

func TestProjectCreateExpandedOptionsAndAddOnChips(t *testing.T) {
	parent := t.TempDir()
	a := NewApp()
	a.Home = parent
	a.Snapshot = fullScaffoldSnapshot()
	a.BuildPlan = func(build func(sysenv.Env, ops.Terminal) (ops.Plan, error), done func(ops.Plan, error)) {
		p, err := build(sysenv.Env{"HOME=" + parent}, nil)
		done(p, err)
	}

	a.openCreateProjectDialog()
	a.router.Push(projectsPage.path)
	tt := ui.NewTester(a.View, 1000, 680)
	a.NotifyAll()
	tt.Advance(time.Second)

	// Toggle TanStack Start add-on chips and verify command preview updates and footer stays inside viewport.
	if err := tt.Click("TanStack Start"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Query"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("shadcn"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !slices.Contains(a.createForm.req.AddOns, "tanstack-query") || !slices.Contains(a.createForm.req.AddOns, "shadcn") {
		t.Fatalf("expected tanstack-query and shadcn in AddOns, got %v", a.createForm.req.AddOns)
	}
	if !strings.Contains(strings.Join(tt.Texts(), "\n"), "--add-ons tanstack-query,shadcn") {
		t.Fatalf("expected --add-ons preview in %q", tt.Texts())
	}
	submitRect, ok := tt.Find(locales.ProjectCreateAction())
	if !ok {
		t.Fatal("missing submit button on TanStack Start")
	}
	if submitRect.Y+submitRect.H > 680 {
		t.Errorf("TanStack Start footer overflows 1000x680 viewport: bottom=%.0f", submitRect.Y+submitRect.H)
	}

	// Verify Laravel PHP with Livewire starter kit (maximum rows) fits in 1000x680 without overflow.
	a.createForm.selectFramework("laravel-php")
	a.createForm.req.StarterKit = "livewire"
	a.createForm.syncSelectLabels()
	a.NotifyAll()
	tt.Frame()
	hasTexts(t, tt, locales.ProjectCreateAuth(), locales.ProjectCreateTeams(), locales.ProjectCreateLivewireClass(), locales.ProjectCreateInstallNPM())
	submitRect, ok = tt.Find(locales.ProjectCreateAction())
	if !ok {
		t.Fatal("missing submit button on Laravel PHP")
	}
	if submitRect.Y+submitRect.H > 680 {
		t.Errorf("Laravel PHP (Livewire) footer overflows 1000x680 viewport: bottom=%.0f", submitRect.Y+submitRect.H)
	}

	// Verify SvelteKit add-on chips toggle cleanly.
	if err := tt.Click("SvelteKit"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Vitest"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !slices.Contains(a.createForm.req.AddOns, "vitest") {
		t.Fatalf("expected vitest in SvelteKit AddOns, got %v", a.createForm.req.AddOns)
	}
}
