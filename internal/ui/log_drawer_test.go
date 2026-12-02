package ui

import (
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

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
		Taken: time.Now(),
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
		{At: time.Now(), Text: "server ready on :5173", Level: containerlog.LevelInfo},
		{At: time.Now(), Text: "failed connecting to redis", Level: containerlog.LevelError},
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
	tt.SetSize(1000, 680)
	tt.Frame()
	hasTexts(t, tt, "planeta", "server ready on :5173")
	tt.SetSize(1280, 820)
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
	emitComposeLines([]containerlog.LogLine{{At: time.Now(), Text: "GET /health 200", Pod: "nginx"}})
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
	emitLines([]containerlog.LogLine{{At: time.Now(), Text: "nginx worker started", Level: containerlog.LevelInfo}})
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
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.engine.containers.logs != nil {
		t.Fatal("Escape did not close Docker log drawer")
	}
}

func TestContainScrollPreventsParentLeak(t *testing.T) {
	a := NewApp()
	var outerState ui.ScrollState

	view := func(c *ui.Context) {
		ui.Scroll(c.Key("outer")).TrackScroll(&outerState).Size(400, 300).Children(func() {
			ui.Column(c).Gap(12).Children(func() {
				// Overflowing nested scroll (height 100, content > 400).
				a.containScroll("overflow-inner", ui.Scroll(c.Key("overflow-inner")).Height(100)).Children(func() {
					ui.Column(c).Children(func() {
						for i := range 25 {
							ui.Text(c, fmt.Sprintf("inner-line-%d", i)).Height(20)
						}
					})
				})
				// Non-overflowing nested scroll (MaxHeight 100, content 20).
				a.containScroll("short-inner", ui.Scroll(c.Key("short-inner")).MaxHeight(100)).Children(func() {
					ui.Text(c, "short-line").Height(20)
				})
				// Extra content so the outer scroll overflows significantly.
				for i := range 30 {
					ui.Text(c, fmt.Sprintf("outer-line-%d", i)).Height(20)
				}
			})
		})
	}

	tt := ui.NewTester(view, 400, 300)
	tt.Frame()

	// Scroll down past the bottom of the overflowing inner box: inner reaches MaxY, outer must NOT jump.
	for range 20 {
		tt.Scroll(50, 50, 0, 120)
		tt.Frame()
	}
	inner := a.nestedScrolls["overflow-inner"]
	if inner == nil || inner.MaxY <= 0 || inner.Y < inner.MaxY-1 {
		t.Fatalf("expected overflowing inner scroll to reach bottom, got %+v", inner)
	}
	if outerState.Y != 0 {
		t.Fatalf("overscrolling inner box leaked to outer page scroll: outer.Y=%.1f", outerState.Y)
	}

	// Scrolling over the non-overflowing inner box (MaxY == 0) must still scroll the outer page.
	tt.Scroll(50, 120, 0, 80)
	tt.Frame()
	if outerState.Y <= 0 {
		t.Fatalf("expected scroll over non-overflowing inner box to pass through to outer scroll, got outer.Y=%.1f", outerState.Y)
	}
}
