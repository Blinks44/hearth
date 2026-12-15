package ui

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/localproxy"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/projects"
	"github.com/Blinks44/hearth/internal/store"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/locales"
)

func phase2FixtureApp(t *testing.T) (*App, string) {
	t.Helper()
	a := NewApp()
	a.Home = home
	a.Shell = &fakeShell{}
	a.OpenTerminalInDir = func(string, func(error)) {}

	dir := filepath.Join(home, "dev", "portal-app")
	a.Projects = []projects.Project{{
		Dir:    dir,
		Readme: "README.md",
		Files:  []string{"package.json", "compose.yaml", ".nvmrc"},
		Git: &projects.GitInfo{
			Branch: "main",
		},
		Compose: []projects.ComposeConfig{{
			File:     "compose.yaml",
			Services: []string{"web", "db"},
		}},
		Scripts: []projects.Script{
			{Source: "package.json", Name: "dev", Command: "vite", Argv: []string{"pnpm", "run", "dev"}},
			{Source: "package.json", Name: "worker", Command: "node worker.js", Argv: []string{"pnpm", "run", "worker"}},
		},
		Env: &projects.EnvStatus{
			HasEnv:       true,
			EnvFile:      ".env",
			ExampleFile:  ".env.example",
			PresentCount: 3,
			ExampleCount: 3,
		},
	}}
	a.Snapshot = &inventory.Snapshot{
		Agents: []inventory.Agent{{ID: "claude"}},
		Tools: []inventory.ToolState{
			{
				Tool: "databases",
				Databases: &inventory.DatabaseState{
					Servers: []inventory.Database{
						{Kind: "PostgreSQL", Service: "postgresql@16", Source: "brew", Status: "stopped", Ports: []string{"5432"}},
					},
					Listeners: []inventory.DatabaseListener{
						{Address: "127.0.0.1", Port: "3000", Process: "node", PID: "4321", Dirs: []string{home + "/dev/portal-app-feat-auth"}, Own: true},
					},
				},
			},
		},
	}
	return a, dir
}

func TestPhase2ProjectHeaderAndWorkspacePreset(t *testing.T) {
	a, dir := phase2FixtureApp(t)
	saved := 0
	var startedDir, stoppedDir string
	a.OnSettings = func() { saved++ }
	a.StartWorkspace = func(d string) {
		startedDir = d
		if a.WorkspaceStates == nil {
			a.WorkspaceStates = map[string]ops.WorkspaceRunState{}
		}
		a.WorkspaceStates[store.ProjectPathKey(d)] = ops.WorkspaceRunState{
			Phase:     ops.WorkspaceRunning,
			Completed: 2,
			Total:     2,
		}
	}
	a.StopWorkspace = func(d string) {
		stoppedDir = d
		if a.WorkspaceStates != nil {
			delete(a.WorkspaceStates, store.ProjectPathKey(d))
		}
		a.Notify()
	}

	a.router.Push(projectPath(dir))

	// Compact icon-only header buttons and Git branch pill must fit in the top bar
	// at both standard and narrow sizes.
	for _, sz := range [][2]int{{1280, 820}, {1000, 680}} {
		tt := ui.NewTester(a.View, float32(sz[0]), float32(sz[1]))
		a.NotifyAll()
		tt.Advance(time.Second)

		for _, label := range []string{
			"main",
			locales.WorkspaceConfigure(),
			locales.OpenInEditor(),
			locales.ProjectOpenTerminal(),
			locales.ProjectOpenReadme("README.md"),
		} {
			btns := accessButtonsByName(tt, label)
			if len(btns) == 0 {
				t.Fatalf("size %dx%d missing header action %q", sz[0], sz[1], label)
			}
			if btns[0].Y+btns[0].H > 56 {
				t.Fatalf("size %dx%d header action %q not inside 56px top bar: %+v", sz[0], sz[1], label, btns[0])
			}
			if btns[0].X+btns[0].W > float32(sz[0]) {
				t.Fatalf("size %dx%d header action %q overflows viewport: %+v", sz[0], sz[1], label, btns[0])
			}
		}
	}

	// Open workspace preset config dialog, configure steps, save & start.
	tt := ui.NewTester(a.View, 1280, 820)
	tt.Advance(time.Second)
	a.openWorkspaceDialog(a.Projects[0])
	tt.Frame()
	hasTexts(t, tt, locales.WorkspaceTitle(), locales.WorkspaceStoredLocally(), locales.WorkspaceStepDB(), locales.WorkspaceStepCompose(), locales.WorkspaceStepScripts(), locales.WorkspaceStepDomain())

	a.workspaceDlg.composeEnabled = true
	a.workspaceDlg.scripts = []string{"dev"}
	a.workspaceDlg.domainEnabled = true
	a.NotifyAll()
	tt.Frame()

	if err := tt.Click(locales.WorkspaceSaveAndStart()); err != nil {
		t.Fatalf("click Save & start: %v", err)
	}
	tt.Frame()

	if saved == 0 {
		t.Fatalf("expected OnSettings save when persisting workspace preset")
	}
	if startedDir != dir {
		t.Fatalf("StartWorkspace called with %q, want %q", startedDir, dir)
	}
	ws, ok := a.ProjectWorkspace(dir)
	if !ok || !ws.ComposeEnabled || len(ws.Scripts) != 1 || ws.Scripts[0] != "dev" || !ws.LocalDomainEnabled {
		t.Fatalf("unexpected persisted workspace preset: %+v (ok=%v)", ws, ok)
	}

	// Command Palette indexes Stop Workspace when active, and switches to Start Workspace when stopped.
	results := a.searchIndex()
	foundStop := false
	for _, r := range results {
		if r.id == "workspace:"+dir && r.title == locales.WorkspaceSearchStop("portal-app") {
			foundStop = true
			break
		}
	}
	if !foundStop {
		t.Fatalf("expected Command Palette to index %q while workspace active", locales.WorkspaceSearchStop("portal-app"))
	}

	// Projects list shows active workspace badge.
	a.router.Push("/projects")
	a.NotifyAll()
	tt.Advance(time.Second)
	hasTexts(t, tt, "portal-app", locales.WorkspaceBadgeActive(0, 3))

	// Tray popover shows active workspace with Stop button and optional domain open button.
	a.LocalProxyStatus = localproxy.Status{Running: true, HTTPSPort: localproxy.DefaultHTTPSPort}
	a.LocalDomainRoutes = []store.LocalDomainRoute{{ProjectPath: dir, Slug: "portal-app", Enabled: true}}
	var trayStopDir, trayStartDir string
	popTT := ui.NewTester(func() {
		a.TrayPopoverView(func() TrayPopoverActions {
			return TrayPopoverActions{
				OnStartWorkspace: func(d string) { trayStartDir = d },
				OnStopWorkspace:  func(d string) { trayStopDir = d },
			}
		})
	}, 444, 680)
	popTT.Advance(time.Second)
	hasTexts(t, popTT, strings.ToUpper(locales.WorkspaceTraySection())+" · 1", "portal-app")
	if err := popTT.Click(locales.WorkspaceStop()); err != nil {
		t.Fatalf("click tray stop workspace: %v", err)
	}
	if trayStopDir != dir {
		t.Fatalf("tray OnStopWorkspace = %q, want %q", trayStopDir, dir)
	}

	// Stop workspace and verify Command Palette cache invalidates to Start Workspace and tray offers Start.
	a.StopWorkspace(dir)
	if stoppedDir != dir {
		t.Fatalf("StopWorkspace called with %q, want %q", stoppedDir, dir)
	}
	results = a.searchIndex()
	foundStart := false
	for _, r := range results {
		if r.id == "workspace:"+dir && r.title == locales.WorkspaceSearchStart("portal-app") {
			foundStart = true
			break
		}
	}
	if !foundStart {
		t.Fatalf("expected Command Palette to update to %q after workspace stop", locales.WorkspaceSearchStart("portal-app"))
	}

	popTT.Frame()
	if err := popTT.Click(locales.WorkspaceStart()); err != nil {
		t.Fatalf("click tray start workspace: %v", err)
	}
	if trayStartDir != dir {
		t.Fatalf("tray OnStartWorkspace = %q, want %q", trayStartDir, dir)
	}
}

func TestPhase2WorktreesTabAndDialogs(t *testing.T) {
	a, _ := phase2FixtureApp(t)
	tmp := t.TempDir()
	dir := filepath.Join(tmp, "portal-app")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte("TOKEN=top-secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	wtFeat := filepath.Join(tmp, "portal-app-feat-auth")
	wtOld := filepath.Join(tmp, "portal-app-old")
	a.Home = tmp
	a.Projects[0].Dir = dir
	a.Snapshot.Tools[0].Databases.Listeners[0].Dirs = []string{wtFeat}

	env := gitPlanEnv(t)
	var builtPlans []ops.Plan
	a.BuildPlan = func(build func(sysenv.Env, ops.Terminal) (ops.Plan, error), done func(ops.Plan, error)) {
		p, err := build(env, nil)
		if err == nil {
			builtPlans = append(builtPlans, p)
		}
		if done != nil {
			done(p, err)
		}
	}
	a.LoadWorktrees = func(string, bool, func([]projects.Worktree, error)) {}
	a.SetWorktrees(dir, []projects.Worktree{
		{Path: dir, Branch: "main", Main: true, StatusChecked: true},
		{Path: wtFeat, Branch: "feat/auth", Dirty: true, Modified: 2, StatusChecked: true, ArtifactBytes: 256 * 1024 * 1024, ArtifactNames: []string{"node_modules"}},
		{Path: wtOld, Branch: "old-exp", Prunable: true, PrunableReason: "gitdir file points to non-existent location"},
	})
	a.RadarSessions = []inventory.ActiveAgentSession{{
		Agent: "claude",
		Cwd:   wtFeat,
		PID:   "9001",
	}}

	a.router.Push(projectPath(dir))
	a.projectTab = 2
	a.projectTabDir = dir

	for _, sz := range [][2]int{{1280, 820}, {1000, 680}} {
		tt := ui.NewTester(a.View, float32(sz[0]), float32(sz[1]))
		a.NotifyAll()
		tt.Advance(time.Second)

		hasTexts(t, tt,
			locales.WorktreesTitle(),
			"main", "feat/auth", "old-exp",
			locales.WorktreeMainBadge(),
			locales.WorktreeStatusDirty(2),
			locales.WorktreePrunableBadge(),
			"Claude Code",
			":3000",
		)
	}

	// Verify Russian localization renders cleanly at narrow width too.
	i18n.SetLocaleFunc(func() string { return "ru" })
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	ttRu := ui.NewTester(a.View, 1000, 680)
	ttRu.Advance(time.Second)
	hasTexts(t, ttRu, locales.WorktreesTitle(), locales.WorktreeNewBtn())
	i18n.SetLocaleFunc(nil)

	tt := ui.NewTester(a.View, 1280, 820)
	tt.Advance(time.Second)

	// Open New Worktree dialog and submit a create plan.
	if err := tt.Click(locales.WorktreeNewBtn()); err != nil {
		t.Fatalf("click New Worktree: %v", err)
	}
	tt.Frame()
	if a.worktreeDlg == nil || !a.worktreeDlg.open {
		t.Fatalf("expected newWorktreeDialog to open")
	}
	a.worktreeDlg.branch = "feat/billing"
	a.worktreeDlg.copyEnv = true
	a.worktreeDlg.envMode = 0
	a.NotifyAll()
	tt.Frame()
	if err := tt.Click(locales.WorktreeCreateAction()); err != nil {
		t.Fatalf("click Create worktree: %v", err)
	}
	tt.Frame()

	if len(builtPlans) != 1 {
		t.Fatalf("expected 1 create worktree plan, got %d", len(builtPlans))
	}
	if len(builtPlans[0].Steps) == 0 || !strings.Contains(ops.Command(builtPlans[0].Steps[0].Argv), "worktree add") {
		t.Fatalf("unexpected create worktree plan steps: %+v", builtPlans[0].Steps)
	}
	hasCopyFile := false
	for _, s := range builtPlans[0].Steps {
		if s.CopyFile != nil {
			hasCopyFile = true
			break
		}
	}
	if !hasCopyFile {
		t.Fatalf("expected O_EXCL .env CopyFile step on create worktree plan: %+v", builtPlans[0].Steps)
	}
	a.op = nil
	a.NotifyAll()
	tt.Frame()

	// Clicking Remove on the dirty worktree builds a RemoveWorktreePlan with warning and opt-in force toggle.
	removeBtns := accessButtonsByName(tt, locales.WorktreeRemoveAction())
	if len(removeBtns) != 2 {
		t.Fatalf("expected 2 Remove worktree buttons (main disabled + feat/auth enabled), got %d", len(removeBtns))
	}
	b := removeBtns[1]
	tt.ClickAt(ui.Point{X: b.X + b.W/2, Y: b.Y + b.H/2})
	tt.Frame()

	if len(builtPlans) != 2 {
		t.Fatalf("expected dirty remove worktree plan to be built, got %d plans", len(builtPlans))
	}
	rmPlan := builtPlans[1]
	if len(rmPlan.Notes) == 0 || rmPlan.Toggle == nil {
		t.Fatalf("dirty worktree removal must include warning note and opt-in force toggle: %+v", rmPlan)
	}
	if strings.Contains(ops.Command(rmPlan.Steps[0].Argv), "--force") {
		t.Fatalf("dirty worktree removal must NOT pass --force by default: %v", rmPlan.Steps[0].Argv)
	}
	if toggled := rmPlan.Toggle.Build(true); toggled.Toggle == nil || !toggled.Toggle.Active {
		t.Fatalf("dirty worktree force toggle must remain attached after enabling: %+v", toggled.Toggle)
	}

	// Verify the New Worktree dialog .env mode segments fit inside the 540px modal bounds.
	a.op = nil
	a.openNewWorktreeDialog(a.Projects[0])
	a.NotifyAll()
	tt.Frame()
	var copyRect, symRect ui.Rect
	for _, n := range tt.AccessAll() {
		switch n.Name {
		case locales.WorktreeCopyEnvCopy():
			copyRect = n.Bounds
		case locales.WorktreeCopyEnvSymlink():
			symRect = n.Bounds
		}
	}
	if copyRect.W == 0 || symRect.W == 0 {
		t.Fatalf("missing .env segment buttons: copy=%+v sym=%+v", copyRect, symRect)
	}
	if symRect.X+symRect.W > (1280+540)/2 {
		t.Fatalf("symlink .env segment overflows 540px modal: copy=%+v sym=%+v", copyRect, symRect)
	}
}

func TestPhase2PostCloneOnboarding(t *testing.T) {
	tmp := t.TempDir()
	projDir := filepath.Join(tmp, "cloned-app")
	if err := os.MkdirAll(projDir, 0o755); err != nil {
		t.Fatal(err)
	}
	// Write .env.example with a secret value that must NEVER appear in UI text.
	const secretVal = "SUPER_SECRET_DO_NOT_SHOW_999"
	if err := os.WriteFile(filepath.Join(projDir, ".env.example"), []byte("API_KEY=\nDATABASE_URL=\nPUBLIC_NAME="+secretVal+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projDir, "pnpm-lock.yaml"), []byte("lockfileVersion: '9.0'\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	a := NewApp()
	a.Home = tmp
	a.Shell = &fakeShell{}
	a.Snapshot = nodeSnapshot()
	var builtPlan ops.Plan
	var buildCalled bool
	a.BuildPlan = func(build func(sysenv.Env, ops.Terminal) (ops.Plan, error), done func(ops.Plan, error)) {
		buildCalled = true
		p, err := build(sysenv.Env{"PATH=/usr/bin"}, nil)
		if err != nil {
			t.Fatalf("BuildOnboardingPlan error: %v", err)
		}
		builtPlan = p
		if done != nil {
			done(p, nil)
		}
	}
	a.ScanProjectForOnboarding = func(dir string, done func(projects.Project, ops.DependencyInstall, bool)) {
		read := projects.Read(dir)
		p := projects.Project{
			Dir: dir,
			Requirements: []projects.Requirement{
				{Tool: "node", Want: "18", File: ".nvmrc"},
			},
			Env: read.Env,
		}
		done(p, ops.DependencyInstall{Manager: "pnpm", Argv: []string{"pnpm", "install"}}, true)
	}

	a.openOnboarding(projDir)
	tt := ui.NewTester(a.View, 1280, 820)
	tt.Advance(time.Second)

	hasTexts(t, tt,
		locales.OnboardingTitle(),
		locales.OnboardingStepRuntimes(),
		locales.OnboardingStepEnv(".env.example"),
		locales.OnboardingEnvEmptyKeys(),
		"API_KEY", "DATABASE_URL",
		locales.OnboardingStepDeps(),
		"pnpm install",
	)
	if tt.HasText(secretVal) {
		t.Fatalf("onboarding dialog must never display .env.example values")
	}

	if err := tt.Click(locales.OnboardingAction()); err != nil {
		t.Fatalf("click Prepare repository: %v", err)
	}
	tt.Frame()

	if !buildCalled {
		t.Fatalf("expected BuildPlan to be called on onboarding submit")
	}
	hasCopyFile := false
	hasDepsStep := false
	for _, s := range builtPlan.Steps {
		if s.CopyFile != nil {
			hasCopyFile = true
		}
		if strings.Contains(ops.Command(s.Argv), "pnpm install") {
			hasDepsStep = true
		}
	}
	if !hasCopyFile {
		t.Fatalf("expected O_EXCL .env CopyFile step in onboarding plan: %+v", builtPlan.Steps)
	}
	if !hasDepsStep {
		t.Fatalf("expected pnpm install step in onboarding plan: %+v", builtPlan.Steps)
	}
}

func TestPhase2WorktreePortsFromManagedScriptRun(t *testing.T) {
	a, dir := phase2FixtureApp(t)
	a.Snapshot.Tools[0].Databases.Listeners = []inventory.DatabaseListener{
		{Address: "127.0.0.1", Port: "18421", Process: "node", PID: "7777", Own: true},
	}
	a.scriptRuns = []*scriptRun{{
		key:     scriptRunKey(dir, "package.json", "dev"),
		dir:     dir,
		running: true,
		pid:     7777,
	}}
	ports := a.worktreePorts(dir)
	if len(ports) != 1 || ports[0] != ":18421" {
		t.Fatalf("worktreePorts(%q) = %v, want [:18421]", dir, ports)
	}
}

func TestPhase2WorkspaceModalScrollWithManyScripts(t *testing.T) {
	a, dir := phase2FixtureApp(t)
	scripts := make([]projects.Script, 0, 32)
	for i := range 32 {
		name := "dev:playground:target-" + strconv.Itoa(i)
		scripts = append(scripts, projects.Script{
			Source:  "package.json",
			Name:    name,
			Command: "vite",
			Argv:    []string{"pnpm", "run", name},
		})
	}
	a.Projects[0].Scripts = scripts
	a.router.Push(projectPath(dir))

	tt := ui.NewTester(a.View, 1000, 680)
	a.NotifyAll()
	tt.Advance(time.Second)
	a.openWorkspaceDialog(a.Projects[0])
	tt.Frame()

	// Footer buttons must stay visible inside the 680px window despite 32 scripts.
	for _, label := range []string{locales.Cancel(), locales.WorkspaceSave(), locales.WorkspaceSaveAndStart()} {
		btns := accessButtonsByName(tt, label)
		if len(btns) == 0 {
			t.Fatalf("missing workspace footer button %q", label)
		}
		if btns[0].Y+btns[0].H > 680 {
			t.Fatalf("workspace footer button %q clipped outside 680px viewport: %+v", label, btns[0])
		}
	}

	// Scrolling the step list must move step 1 upward so step 4 becomes reachable.
	firstBefore := accessButtonsByName(tt, "dev:playground:target-0")
	if len(firstBefore) == 0 {
		t.Fatalf("expected first script button in workspace modal")
	}
	tt.Scroll(ui.Point{X: 500, Y: 340}, 0, 400)
	tt.Frame()
	firstAfter := accessButtonsByName(tt, "dev:playground:target-0")
	if len(firstAfter) > 0 && firstAfter[0].Y >= firstBefore[0].Y {
		t.Fatalf("workspace modal scroll did not move content: before=%+v after=%+v", firstBefore[0], firstAfter[0])
	}
}
