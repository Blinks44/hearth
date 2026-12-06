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
	tt.Advance(time.Second)

	if err := tt.Click(locales.ProjectCreateButton()); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	hasTexts(t, tt, locales.ProjectCreateTitle(), "Laravel (PHP)", "Laravel (Go)", "Laravel (Rust)", "Next.js", "TanStack Start")

	// Switch to Laravel (Go) and verify beta/runtime note appears.
	if err := tt.Click("Laravel (Go)"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.createForm.req.FrameworkID != "laravel-go" {
		t.Fatalf("FrameworkID = %q, want laravel-go", a.createForm.req.FrameworkID)
	}
	hasTexts(t, tt, locales.ProjectCreateLaravelRuntimeNote("Go 1.27+"))

	// Switch to Next.js, enter a project name, verify command and destination preview.
	if err := tt.Click("Next.js"); err != nil {
		t.Fatal(err)
	}
	a.createForm.req.Name = "shop-next"
	tt.Frame()
	hasTexts(t, tt, locales.ProjectCreateDestination("~/shop-next"))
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
	a.router.Push(projectsPage.path)
	tt := ui.NewTester(a.View, 1280, 820)
	tt.Advance(time.Second)

	hasTexts(t, tt, locales.ProjectCreateMissingTitle(), locales.ProjectCreateMissingBody("php, composer"))
	installLabel := locales.ProjectCreateInstallTool(setupTitle("php"))
	if !tt.HasText(installLabel) {
		t.Fatalf("missing install CTA %q in %q", installLabel, tt.Texts())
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

				tt := ui.NewTester(a.View, sz[0], sz[1])
				tt.Advance(time.Second)

				// Check all 4 header action buttons stay inside the window and do not overlap the title.
				titleRect, ok := tt.Find(locales.ProjectsTitle())
				if !ok {
					t.Fatalf("[%s %dx%d] missing page title %q", locale, sz[0], sz[1], locales.ProjectsTitle())
				}
				buttons := []string{
					locales.ProjectCreateButton(),
					locales.GitCloneButton(),
					locales.FindProjects(),
					locales.AddFolder(),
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

				// Open the modal and confirm footer actions are visible and inside the viewport.
				if err := tt.Click(locales.ProjectCreateButton()); err != nil {
					t.Fatalf("[%s %dx%d] click create: %v", locale, sz[0], sz[1], err)
				}
				tt.Advance(time.Second)
				for _, label := range []string{locales.ProjectCreateOpenTerminal(), locales.Cancel(), locales.ProjectCreateAction()} {
					r, ok := tt.Find(label)
					if !ok {
						t.Fatalf("[%s %dx%d] missing dialog footer button %q", locale, sz[0], sz[1], label)
					}
					if r.Y+r.H > float32(sz[1]) || r.X+r.W > float32(sz[0]) {
						t.Errorf("[%s %dx%d] dialog button %q out of viewport: %+v", locale, sz[0], sz[1], label, r)
					}
				}
			}
		})
	}
}
