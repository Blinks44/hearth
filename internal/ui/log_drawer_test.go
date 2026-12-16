package ui

import (
	"math"
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/containerlog"
	"github.com/Blinks44/hearth/internal/docker"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/projects"
	"github.com/Blinks44/hearth/internal/termbuf"
	"github.com/Blinks44/hearth/locales"
)

type noopExecHandle struct{}

func (noopExecHandle) Write(p []byte) (int, error) { return len(p), nil }
func (noopExecHandle) Resize(uint16, uint16)       {}
func (noopExecHandle) Close() error                { return nil }

func TestUnifiedLogDrawerProjectsAndScriptButtons(t *testing.T) {
	dir := home + "/dev/planeta"
	composeFile := dir + "/compose.yaml"
	a := NewApp()
	a.Home = home
	a.Snapshot = &inventory.Snapshot{
		Taken: time.Unix(1_000_000, 0),
		Tools: []inventory.ToolState{{
			Tool: "docker",
			Installations: []inventory.Installation{
				{Tool: "docker", Version: "29.10.1", Path: "/opt/homebrew/bin/docker", OnPath: 1},
			},
			Docker: &inventory.DockerState{
				Selected: "colima",
				Contexts: []inventory.DockerContext{{Name: "colima", Local: true, Status: "available", Engine: "Colima"}},
				ComposeContainers: []inventory.DockerPortContainer{{
					ID:             "ct-nginx",
					Name:           "planeta-nginx-1",
					Image:          "nginx:1.27-alpine",
					ComposeProject: "planeta",
					ComposeService: "nginx",
					ComposeDir:     dir,
					ComposeFiles:   composeFile,
					Status:         "running",
					StatusText:     "Up 1 hour",
				}},
			},
		}},
	}
	a.Projects = []projects.Project{{
		Dir:   dir,
		Files: []string{"compose.yaml", "package.json", "Makefile"},
		Scripts: []projects.Script{
			{Name: "dev", Source: "package.json", Command: "pnpm dev", Argv: []string{"pnpm", "dev"}},
			{Name: "migrate", Source: "Makefile", Command: "make migrate", Argv: []string{"make", "migrate"}},
		},
	}}

	var emitScriptLines func([]containerlog.LogLine)
	a.RunScript = func(_ ops.ScriptSpec, onStart func(int), onLines func([]containerlog.LogLine), _ func(error)) func() {
		emitScriptLines = onLines
		onStart(4242)
		return func() {}
	}
	a.RunScriptInTerminal = func(_ string, _ []string, _ func(error)) {}
	var emitComposeLines func([]containerlog.LogLine)
	a.StreamDockerLogs = func(_ docker.Logs, onLines func([]containerlog.LogLine), _ func(error)) func() {
		emitComposeLines = onLines
		return func() {}
	}
	a.StartDockerExec = func(_ docker.ExecSpec, _ func([]byte), _ func(error)) (termbuf.ExecHandle, error) {
		return noopExecHandle{}, nil
	}

	a.router.Push(projectsPage.path)
	a.router.Push(projectPath(dir))
	tt := ui.NewTester(a.View, 1280, 820)
	tt.Frame()

	// Start the first script ("dev") while keeping "migrate" idle.
	a.startScript(dir, a.Projects[0].Scripts[0])
	emitScriptLines([]containerlog.LogLine{
		{At: time.Unix(1_000_000, 0), Text: "server ready on :5173", Level: containerlog.LevelInfo},
		{At: time.Unix(1_000_000, 0), Text: "failed connecting to redis", Level: containerlog.LevelError},
	})
	tt.Frame()

	// Verify script row button alignment: terminal, logs, and play/stop stay in fixed 24x24 columns.
	termBtns := accessButtonsByName(tt, locales.ProjectScriptOpenTerminal())
	if len(termBtns) != 2 {
		t.Fatalf("expected 2 script terminal buttons, got %d", len(termBtns))
	}
	if math.Abs(float64(termBtns[0].X-termBtns[1].X)) > 0.5 {
		t.Errorf("terminal buttons shifted between running and idle script rows: %.1f vs %.1f", termBtns[0].X, termBtns[1].X)
	}
	runBtns := accessButtonsByName(tt, locales.ProjectScriptsRun())
	stopBtns := accessButtonsByName(tt, locales.ProjectScriptsStop())
	if len(runBtns) == 0 || len(stopBtns) == 0 {
		t.Fatalf("expected both Run (%d) and Stop (%d) buttons", len(runBtns), len(stopBtns))
	}
	// Last stop button belongs to the Scripts card (projectRunningCard renders above it).
	scriptStop := stopBtns[len(stopBtns)-1]
	scriptRun := runBtns[len(runBtns)-1]
	if math.Abs(float64(scriptStop.X-scriptRun.X)) > 0.5 {
		t.Errorf("play and stop buttons misaligned in Scripts card: stop.X=%.1f run.X=%.1f", scriptStop.X, scriptRun.X)
	}
	if scriptStop.W != rowControlHeight || scriptStop.H != rowControlHeight || scriptRun.W != rowControlHeight || scriptRun.H != rowControlHeight {
		t.Errorf("play/stop button sizes mismatch 24x24: stop=%+v run=%+v", scriptStop, scriptRun)
	}

	// Open script logs -> opens bottom drawer without leaving the Project page.
	a.openProjectScriptLogs(scriptRunKey(dir, "package.json", "dev"))
	tt.Frame()
	hasTexts(t, tt,
		"planeta",                     // project header still visible
		locales.ProjectScriptsTitle(), // scripts card still visible above drawer
		"server ready on :5173",       // log line in bottom drawer
		"failed connecting to redis",
	)

	// Expand button stretches drawer height toward 80% of window height and toggles back.
	if err := tt.Click(locales.LogDrawerExpand()); err != nil {
		t.Fatalf("click expand log drawer: %v", err)
	}
	tt.Frame()
	if a.projectLogDrawer.height < 820*0.75 {
		t.Errorf("expanded log drawer height = %.1f, want >= %.1f", a.projectLogDrawer.height, 820*0.75)
	}
	if err := tt.Click(locales.LogDrawerCollapse()); err != nil {
		t.Fatalf("click collapse log drawer: %v", err)
	}
	tt.Frame()
	if a.projectLogDrawer.height != logDrawerDefaultHeight {
		t.Errorf("restored log drawer height = %.1f, want %.1f", a.projectLogDrawer.height, logDrawerDefaultHeight)
	}

	// Narrow window (1000x680) renders cleanly with drawer open.
	tt.Resize(1000, 680)
	tt.Frame()
	hasTexts(t, tt, "planeta", "server ready on :5173")
	tt.Resize(1280, 820)
	tt.Frame()

	// Opening Compose logs switches the drawer to Compose logs and clears scriptLogsKey.
	a.openProjectLogs(dir, "nginx", []docker.LogTarget{{ID: "ct-nginx", Name: "nginx"}}, false)
	tt.Frame()
	if a.scriptLogsKey != "" {
		t.Errorf("opening Compose logs should clear scriptLogsKey, got %q", a.scriptLogsKey)
	}
	if emitComposeLines == nil {
		t.Fatal("StreamDockerLogs not invoked for project Compose drawer")
	}
	emitComposeLines([]containerlog.LogLine{{At: time.Unix(1_000_000, 0), Text: "GET /health 200", Pod: "nginx"}})
	tt.Frame()
	hasTexts(t, tt, "[nginx] GET /health 200", locales.ProjectScriptsTitle())

	// Mutual collapse with terminal drawer.
	a.projectOpenDockerTerminal(dir, "ct-nginx", "nginx")
	tt.Frame()
	if !a.projectLogDrawer.collapsed || a.projectTerm.collapsed {
		t.Errorf("opening terminal should collapse log drawer: logCollapsed=%v termCollapsed=%v", a.projectLogDrawer.collapsed, a.projectTerm.collapsed)
	}

	// Closing terminal and pressing Escape closes Compose logs cleanly.
	a.projectTerm.closeAll()
	a.NotifyDrawers()
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.projectLogs != nil {
		t.Fatal("Escape did not close project Compose log drawer")
	}

	// Back button returns directly to Projects list cleanly even when logs were open.
	a.openProjectScriptLogs(scriptRunKey(dir, "package.json", "dev"))
	tt.Frame()
	if err := tt.Click(locales.NavBack()); err != nil {
		t.Fatalf("click Back: %v", err)
	}
	tt.Frame()
	if a.router.Path() != projectsPage.path {
		t.Errorf("Back from project with log drawer open went to %q, want %q", a.router.Path(), projectsPage.path)
	}
}

func TestUnifiedLogDrawerDockerEngine(t *testing.T) {
	a := NewApp()
	a.Snapshot = colimaSnapshot()
	a.WatchDocker = (&engineWatches{}).watch
	var receive func([]docker.Container, error, error)
	a.WatchDockerContainers = func(_ docker.Target, got func([]docker.Container, error, error)) func() {
		receive = got
		return func() {}
	}
	var emitLines func([]containerlog.LogLine)
	a.StreamDockerLogs = func(_ docker.Logs, onLines func([]containerlog.LogLine), _ func(error)) func() {
		emitLines = onLines
		return func() {}
	}
	a.StartDockerExec = func(_ docker.ExecSpec, _ func([]byte), _ func(error)) (termbuf.ExecHandle, error) {
		return noopExecHandle{}, nil
	}

	a.engine.view = dockerContainers
	a.router.Push(dockerEnginePath("colima"))
	tt := ui.NewTester(a.View, 1280, 820)
	tt.Advance(time.Second)
	a.engine.data = new(colimaEngine())
	web := docker.Container{ID: strings.Repeat("a", 64), Name: "shop-web-1", Image: "nginx"}
	web.State.Status = "running"
	receive([]docker.Container{web}, nil, nil)
	tt.Advance(time.Second)

	a.openDockerLogs(web.Name, []docker.LogTarget{{ID: web.ID}}, false)
	tt.Advance(time.Second)
	if emitLines == nil {
		t.Fatal("StreamDockerLogs not invoked")
	}
	emitLines([]containerlog.LogLine{{At: time.Unix(1_000_000, 0), Text: "nginx worker started", Level: containerlog.LevelInfo}})
	tt.Frame()

	// Both the container list above and the bottom log drawer are visible simultaneously.
	hasTexts(t, tt, "Docker", "colima", "shop-web-1", "nginx worker started")

	// Opening Docker terminal collapses the log drawer; re-opening logs collapses the terminal.
	a.openDockerTerminal(web)
	tt.Frame()
	if !a.engine.logDrawer.collapsed || a.engine.term.collapsed {
		t.Errorf("mutual collapse failed: log=%v term=%v", a.engine.logDrawer.collapsed, a.engine.term.collapsed)
	}
	a.openDockerLogs(web.Name, []docker.LogTarget{{ID: web.ID}}, false)
	tt.Frame()
	if a.engine.logDrawer.collapsed || !a.engine.term.collapsed {
		t.Errorf("reopening logs should collapse terminal: log=%v term=%v", a.engine.logDrawer.collapsed, a.engine.term.collapsed)
	}

	// Escape closes Docker log drawer cleanly.
	a.engine.term.closeAll()
	a.NotifyDrawers()
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.engine.containers.logs != nil {
		t.Fatal("Escape did not close Docker log drawer")
	}
}

func TestContainScrollPreventsParentLeak(t *testing.T) {
	a := NewApp()
	outerState := ui.NewScrollState()

	view := func() {
		ui.ScrollView().Key("outer").TrackScroll(outerState).Style(s.Width(400), s.Height(300)).Children(func() {
			ui.Column().Style(s.Gap(12)).Children(func() {
				// Overflowing nested scroll (height 100, content > 400).
				a.containScroll("overflow-inner", ui.ScrollView().Key("overflow-inner").Style(s.Height(100))).Children(func() {
					ui.Column().Children(func() {
						for i := range 25 {
							ui.Textf("inner-line-%d", i).Style(s.Height(20))
						}
					})
				})
				// Non-overflowing nested scroll (MaxHeight 100, content 20).
				a.containScroll("short-inner", ui.ScrollView().Key("short-inner").Style(s.MaxHeight(100))).Children(func() {
					ui.Text("short-line").Style(s.Height(20))
				})
				// Extra content so the outer scroll overflows significantly.
				for i := range 30 {
					ui.Textf("outer-line-%d", i).Style(s.Height(20))
				}
			})
		})
	}

	tt := ui.NewTester(view, 400, 300)
	tt.Frame()

	// Scroll down past the bottom of the overflowing inner box: inner reaches MaxY, outer must NOT jump.
	for range 20 {
		tt.Scroll(ui.Point{X: 50, Y: 50}, 0, 120)
		tt.Frame()
	}
	inner := a.nestedScrolls["overflow-inner"]
	if inner == nil || inner.MaxY() <= 0 || inner.Y() < inner.MaxY()-1 {
		t.Fatalf("expected overflowing inner scroll to reach bottom, got %+v", inner)
	}
	if outerState.Y() != 0 {
		t.Fatalf("overscrolling inner box leaked to outer page scroll: outer.Y=%.1f", outerState.Y())
	}

	// Scrolling over the non-overflowing inner box (MaxY == 0) must still scroll the outer page.
	tt.Scroll(ui.Point{X: 50, Y: 120}, 0, 80)
	tt.Frame()
	if outerState.Y() <= 0 {
		t.Fatalf("expected scroll over non-overflowing inner box to pass through to outer scroll, got outer.Y=%.1f", outerState.Y())
	}
}

func TestDockerLogDrawerDragResize(t *testing.T) {
	a := NewApp()
	a.Snapshot = colimaSnapshot()
	a.WatchDocker = (&engineWatches{}).watch
	ct := docker.Container{ID: "ct-resize-1", Name: "shop-db-1", Image: "mariadb:10"}
	ct.State.Status = "running"
	a.WatchDockerContainers = func(_ docker.Target, got func([]docker.Container, error, error)) func() {
		got([]docker.Container{ct}, nil, nil)
		return func() {}
	}
	a.StreamDockerLogs = func(_ docker.Logs, got func([]containerlog.LogLine), _ func(error)) func() {
		got([]containerlog.LogLine{{Text: "ready for connections"}})
		return func() {}
	}

	a.engine.view = dockerContainers
	a.router.Push(dockerEnginePath("colima"))
	tt := ui.NewTester(a.View, 1280, 820)
	a.NotifyAll()
	tt.Advance(time.Second)

	a.OpenDockerContainerLogs(ct.ID, ct.Name)
	tt.Advance(time.Second)

	grip, ok := tt.Find(locales.LogDrawerResize())
	if !ok {
		t.Fatalf("resize grip %q not found", locales.LogDrawerResize())
	}
	startH := a.engine.logDrawer.height
	midX := grip.X + grip.W/2
	midY := grip.Y + grip.H/2

	// Drag upward by 80px -> drawer must grow by ~80px.
	tt.PressButton(ui.Point{X: midX, Y: midY}, 0, 1)
	tt.MoveTo(ui.Point{X: midX, Y: midY - 40})
	tt.MoveTo(ui.Point{X: midX, Y: midY - 80})
	tt.ReleaseButton(ui.Point{X: midX, Y: midY - 80}, 0)
	tt.Frame()

	grownH := a.engine.logDrawer.height
	if grownH < startH+70 || grownH > startH+90 {
		t.Fatalf("expected drawer height to grow from %.1f by ~80px, got %.1f", startH, grownH)
	}

	// Drag downward by 60px -> drawer must shrink by ~60px.
	grip2, ok := tt.Find(locales.LogDrawerResize())
	if !ok {
		t.Fatalf("resize grip not found after grow")
	}
	midY2 := grip2.Y + grip2.H/2
	tt.PressButton(ui.Point{X: midX, Y: midY2}, 0, 1)
	tt.MoveTo(ui.Point{X: midX, Y: midY2 + 60})
	tt.ReleaseButton(ui.Point{X: midX, Y: midY2 + 60}, 0)
	tt.Frame()

	shrunkH := a.engine.logDrawer.height
	if shrunkH > grownH-50 || shrunkH < grownH-70 {
		t.Fatalf("expected drawer height to shrink from %.1f by ~60px, got %.1f", grownH, shrunkH)
	}
}
