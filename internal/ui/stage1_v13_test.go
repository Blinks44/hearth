package ui

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/docker"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/projects"
	"github.com/Blinks44/hearth/internal/skillcatalog"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/locales"
)

func TestStage1NavHistoryAndBreadcrumbs(t *testing.T) {
	a := NewApp()
	a.Home = home
	a.Snapshot = calmSnapshot()
	a.Projects = testProjects()
	tt := ui.NewTester(a.View, 1280, 820)
	a.NotifyAll()
	tt.Advance(time.Second)

	// Navigate Overview -> Projects -> shop-web detail.
	a.router.Push(projectsPage.path)
	a.NotifyAll()
	tt.Advance(time.Second)
	a.router.Push(projectPath(home + "/dev/shop-web"))
	a.NotifyAll()
	tt.Advance(time.Second)

	if got, want := a.navHistoryTooltip(locales.NavBack(), -1), locales.NavBack()+" · "+projectsPage.title(); got != want {
		t.Errorf("back tooltip = %q, want %q", got, want)
	}
	if got, want := a.navHistoryTooltip(locales.NavForward(), +1), locales.NavForward(); got != want {
		t.Errorf("forward tooltip at tail = %q, want %q", got, want)
	}

	// Step back via router and verify forward tooltip names shop-web.
	a.router.Back()
	tt.Advance(time.Second)
	if got, want := a.navHistoryTooltip(locales.NavForward(), +1), locales.NavForward()+" · shop-web"; got != want {
		t.Errorf("forward tooltip after Back = %q, want %q", got, want)
	}
	if got, want := a.navHistoryTooltip(locales.NavBack(), -1), locales.NavBack()+" · "+overview.title(); got != want {
		t.Errorf("back tooltip on Projects = %q, want %q", got, want)
	}

	// Return forward to project detail and verify breadcrumb pill navigates back to Projects.
	a.router.Forward()
	tt.Advance(time.Second)
	if a.router.Location() != projectPath(home+"/dev/shop-web") {
		t.Fatalf("Forward location = %q", a.router.Location())
	}
	if err := tt.Click(projectsPage.title()); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if a.router.Path() != projectsPage.path {
		t.Errorf("breadcrumb click went to %q, want %q", a.router.Path(), projectsPage.path)
	}

	// Verify Russian localization of Back/Forward tooltips.
	i18n.SetLocaleFunc(func() string { return "ru" })
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	tt.Frame()
	if got := a.navHistoryTooltip(locales.NavBack(), -1); !strings.Contains(got, "·") {
		t.Errorf("ru back tooltip missing destination: %q", got)
	}
}

func TestStage1DockerImagesUsedByPopover(t *testing.T) {
	a := NewApp()
	a.Home = home
	a.Snapshot = colimaSnapshot()
	a.WatchDocker = (&engineWatches{}).watch
	var receive func([]docker.Image, error)
	a.WatchDockerImages = func(_ docker.Target, got func([]docker.Image, error)) func() {
		receive = got
		return func() {}
	}
	a.WatchDockerContainers = func(_ docker.Target, got func([]docker.Container, error, error)) func() {
		got(nil, nil, nil)
		return func() {}
	}
	a.engine.view = dockerImages
	a.router.Push(dockerEnginePath("colima"))
	tt := ui.NewTester(a.View, 1280, 820)
	a.NotifyAll()
	tt.Advance(time.Second)
	a.engine.data = new(colimaEngine())
	receive([]docker.Image{{
		ID:           "sha256:" + strings.Repeat("a", 64),
		Architecture: "arm64",
		OS:           "linux",
		Size:         64_000_000,
		RepoTags:     []string{"postgres:17"},
		Users: []docker.ImageUser{
			{ID: "c1", Name: "shop-db-primary", Active: true},
			{ID: "c2", Name: "shop-db-replica", Active: true},
			{ID: "c3", Name: "shop-db-migrate", Active: false},
		},
	}}, nil)
	tt.Advance(time.Second)

	// First container and +2 badge are shown; extra containers are inside the popover.
	hasTexts(t, tt, "shop-db-primary", "+2")
	if tt.HasText("shop-db-replica") {
		t.Fatalf("secondary container should stay inside popover before click: %q", tt.Texts())
	}
	if err := tt.Click("+2"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	hasTexts(t, tt, "shop-db-primary", "shop-db-replica", "shop-db-migrate")
	if err := tt.Click("shop-db-replica"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if a.engine.view != dockerContainers {
		t.Errorf("clicking container in popover stayed in view %v, want dockerContainers", a.engine.view)
	}
	if a.engine.images.usedByOpen != "" {
		t.Errorf("usedByOpen should clear after navigation, got %q", a.engine.images.usedByOpen)
	}
}

func TestStage1DatabasesNoTrailingDot(t *testing.T) {
	a := NewApp()
	a.Home = home
	a.Snapshot = &inventory.Snapshot{Tools: []inventory.ToolState{{
		Tool:      "databases",
		Databases: &inventory.DatabaseState{},
	}}}
	a.Projects = []projects.Project{{
		Dir: home + "/dev/api",
		Databases: []projects.DatabaseReference{
			{Kind: "PostgreSQL", Service: "db", File: "compose.yaml"},
			{Kind: "Redis", Service: "cache", File: "compose.yaml", Ports: []string{"6379"}},
		},
	}}
	a.router.Push("/tools/databases")
	tt := ui.NewTester(a.View, 1280, 820)
	a.NotifyAll()
	tt.Advance(time.Second)
	for _, txt := range tt.Texts() {
		if strings.HasSuffix(txt, "· ") || strings.HasSuffix(txt, "·") {
			t.Errorf("trailing separator in Databases text: %q", txt)
		}
	}
	hasTexts(t, tt, "PostgreSQL · db", "api", "compose.yaml", "Redis · cache", "compose.yaml · :6379")
}

func TestStage1PortsPrefixedSelects(t *testing.T) {
	for _, lang := range []string{"en", "ru"} {
		t.Run(lang, func(t *testing.T) {
			i18n.SetLocaleFunc(func() string { return lang })
			t.Cleanup(func() { i18n.SetLocaleFunc(nil) })

			a := NewApp()
			a.Home = home
			a.Snapshot = &inventory.Snapshot{Tools: []inventory.ToolState{{
				Tool: "databases",
				Databases: &inventory.DatabaseState{Listeners: []inventory.DatabaseListener{
					{Port: "3000", Address: "127.0.0.1", Process: "node", PID: "123", Dirs: []string{home + "/dev/shop-web"}},
					{Port: "5432", Address: "*", Process: "postgres", PID: "456"},
				}},
			}}}
			a.Projects = []projects.Project{{Dir: home + "/dev/shop-web"}}
			a.router.Push(portsPage)
			tt := ui.NewTester(a.View, 1280, 820)
			a.NotifyAll()
			tt.Advance(time.Second)

			hasTexts(t, tt,
				locales.PortsFilterProjectLabel(),
				locales.PortsFilterBindLabel(),
				locales.TabAll(),
			)
		})
	}
}

func TestStage1ProjectHeroTabsAndGitPill(t *testing.T) {
	for _, tc := range []struct {
		lang string
		w, h int
	}{
		{"en", 1280, 820},
		{"en", 1000, 680},
		{"ru", 1280, 820},
		{"ru", 1000, 680},
	} {
		t.Run(tc.lang+"-"+string(rune('0'+tc.w/1000)), func(t *testing.T) {
			i18n.SetLocaleFunc(func() string { return tc.lang })
			t.Cleanup(func() { i18n.SetLocaleFunc(nil) })

			a := NewApp()
			a.Home = home
			a.Snapshot = calmSnapshot()
			p := testProjects()[1] // legacy-admin needing Node 18
			p.Git = &projects.GitInfo{Branch: "main", Modified: 0}
			a.Projects = []projects.Project{p}
			a.router.Push(projectPath(p.Dir))
			tt := ui.NewTester(a.View, float32(tc.w), float32(tc.h))
			a.NotifyAll()
			tt.Advance(time.Second)

			// Old bottom env health strip is gone; compact hero issues chip is shown and switches to Environment tab.
			if tt.HasText(locales.ProjectEnvStripIssues(1)) {
				t.Errorf("removed env health strip text still shown: %q", tt.Texts())
			}
			if tt.HasText("· " + locales.ProjectGitClean()) {
				t.Errorf("Git pill should use clean dot instead of verbose clean text: %q", tt.Texts())
			}
			hasTexts(t, tt, "legacy-admin", "main", locales.ChipIssues(1))

			if err := tt.Click(locales.ChipIssues(1)); err != nil {
				t.Fatalf("clicking hero issues chip: %v", err)
			}
			tt.Frame()
			if a.projectTab != 1 {
				t.Errorf("projectTab = %d after clicking issues chip, want 1 (Environment)", a.projectTab)
			}
		})
	}
}

func TestStage1DockerComposeGroupTwoLineAndContextMenuGuard(t *testing.T) {
	// 1. Clicking More (⋯) on a local Docker context opens menu without navigating into engine.
	a := NewApp()
	a.Home = home
	a.Snapshot = colimaSnapshot()
	a.WatchDocker = (&engineWatches{}).watch
	tt := openDocker(a)
	if err := tt.Click(locales.MoreActions()); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if a.router.Path() != dockerPage {
		t.Errorf("clicking More on context row navigated to %q", a.router.Path())
	}

	// 2. Compose group header displays two-line name + path without [Compose] text badge,
	//    and clicking the path navigates to the project without toggling the group.
	a2 := NewApp()
	a2.Home = home
	a2.Snapshot = colimaSnapshot()
	a2.Projects = []projects.Project{{Dir: home + "/dev/shop-web"}}
	a2.WatchDocker = (&engineWatches{}).watch
	c := docker.Container{
		ID:      "c1",
		Name:    "shop-web-api-1",
		Image:   "node:22",
		Compose: docker.ComposeProject{Name: "shop-web", Dir: home + "/dev/shop-web"},
	}
	c.State.Status = "running"
	a2.WatchDockerContainers = func(_ docker.Target, got func([]docker.Container, error, error)) func() {
		got([]docker.Container{c}, nil, nil)
		return func() {}
	}
	a2.engine.view = dockerContainers
	a2.router.Push(dockerEnginePath("colima"))
	tt2 := ui.NewTester(a2.View, 1280, 820)
	a2.NotifyAll()
	tt2.Advance(time.Second)
	a2.engine.data = new(colimaEngine())
	a2.NotifyAll()
	tt2.Advance(time.Second)

	if slices.Contains(tt2.Texts(), "Compose") {
		t.Errorf("Compose text pill should be replaced by layers icon: %q", tt2.Texts())
	}
	hasTexts(t, tt2, "shop-web", "~/dev/shop-web", "shop-web-api-1")
	if err := tt2.Click("~/dev/shop-web"); err != nil {
		t.Fatal(err)
	}
	tt2.Advance(time.Second)
	if a2.router.Location() != projectPath(home+"/dev/shop-web") {
		t.Errorf("clicking compose group path went to %q, want %q", a2.router.Location(), projectPath(home+"/dev/shop-web"))
	}
}

func TestStage1EditorsExpandGuardTrashAndStaleCLI(t *testing.T) {
	a := NewApp()
	a.Home = home
	a.Shell = &fakeShell{}
	plans := 0
	a.BuildPlan = func(_ func(sysenv.Env, ops.Terminal) (ops.Plan, error), _ func(ops.Plan, error)) {
		plans++
	}
	superseded := home + "/.vscode/extensions/golang.go-0.44.0"
	a.Sizes = &inventory.Sizes{
		Paths: map[string]inventory.Usage{
			home + "/.vscode/extensions": {Bytes: 6 * 1024 * 1024},
			superseded:                   {Bytes: 1024 * 1024},
			home + "/.cursor/extensions": {Bytes: 3 * 1024 * 1024},
		},
	}
	a.Snapshot = &inventory.Snapshot{Tools: []inventory.ToolState{{
		Tool: "editors",
		Editors: &inventory.EditorsState{Editors: []inventory.Editor{{
			ID:            "vscode",
			Name:          "Visual Studio Code",
			App:           "/Applications/Visual Studio Code.app",
			Version:       "1.98.0",
			Command:       "code",
			CommandPath:   "/usr/local/bin/code",
			CommandSource: "/Applications/Visual Studio Code.app/Contents/Resources/app/bin/code",
			CommandStale:  true,
			Extensions:    home + "/.vscode/extensions",
			Installed:     []string{"golang.go", "rust-lang.rust-analyzer"},
			Superseded:    []string{superseded},
		}, {
			ID:          "cursor",
			Name:        "Cursor",
			App:         "/Applications/Cursor.app",
			Version:     "0.49.0",
			Command:     "cursor",
			CommandPath: "/usr/local/bin/cursor",
			Extensions:  home + "/.cursor/extensions",
			Installed:   []string{"golang.go"},
		}}},
	}}}
	a.router.Push("/tools/editors")
	tt := newTester(a)

	// Size columns across editors with and without extra actions must share the same right edge.
	rVSCode, okV := tt.Find("6 MB")
	rCursor, okC := tt.Find("3 MB")
	if !okV || !okC {
		t.Fatalf("missing editor sizes: vscode=%v cursor=%v", okV, okC)
	}
	if diff := (rVSCode.X + rVSCode.W) - (rCursor.X + rCursor.W); diff < -1 || diff > 1 {
		t.Errorf("editor size right edges misaligned across groups: vscode=%+v cursor=%+v", rVSCode, rCursor)
	}

	// Clicking Copy path on the expandable Extensions row must NOT expand the row.
	if err := tt.Click(locales.CopyPath()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tt.HasText("rust-lang.rust-analyzer") {
		t.Errorf("clicking Copy path toggled extensions expansion")
	}

	// Trailing Remove… trash button on Old extensions opens the cleanup plan.
	if err := tt.Click(locales.RemoveEllipsis()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if plans != 1 {
		t.Fatalf("clicking trash-2 Remove… built %d plans, want 1", plans)
	}

	// Clicking the stale CLI warning badge triggers BuildPlan for CLI update.
	if err := tt.Click(locales.EditorsCommandStale()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if plans != 2 {
		t.Fatalf("clicking stale CLI badge built %d plans, want 2", plans)
	}
}

func TestStage1SkillsHeaderImportAndTopDetailActions(t *testing.T) {
	a := NewApp()
	a.Home = home
	a.Shell = &fakeShell{}
	a.Snapshot = aiSnapshot()
	a.LoadCatalog = func(_ skillcatalog.Repository, _ bool, done func([]skillcatalog.Skill, map[string]string, error)) func() {
		done(nil, nil, nil)
		return func() {}
	}
	a.BuildPlan = func(func(sysenv.Env, ops.Terminal) (ops.Plan, error), func(ops.Plan, error)) {}
	tt := openAI(t, a, skillsPage)

	// Header shows Import… trigger; inline Import from URL bar is hidden until opened.
	hasTexts(t, tt, locales.SkillImportShort())
	if tt.HasText(locales.SkillImportButton()) {
		t.Errorf("Import from URL should be inside header popover, not inline: %q", tt.Texts())
	}

	// Detail action icons (Open in editor, Show in folder) sit in the top header row with the skill name.
	if err := tt.Click("plan"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	openRect, okOpen := tt.Find(locales.OpenInEditor())
	showRect, okShow := tt.Find(showInFolder())
	if !okOpen || !okShow {
		t.Fatalf("missing top detail action buttons: open=%v show=%v", okOpen, okShow)
	}
	if openRect.Y != showRect.Y {
		t.Errorf("detail action icon buttons misaligned vertically: open=%+v show=%+v", openRect, showRect)
	}
}
