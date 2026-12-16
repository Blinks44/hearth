package ui

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/containerlog"
	"github.com/Blinks44/hearth/internal/docker"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/projects"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/internal/termbuf"
	"github.com/Blinks44/hearth/locales"
)

type fakeDockerExecHandle struct {
	written []byte
	resizes [][2]uint16
	closed  bool
}

func (f *fakeDockerExecHandle) Write(p []byte) (int, error) {
	f.written = append(f.written, p...)
	return len(p), nil
}

func (f *fakeDockerExecHandle) Resize(cols, rows uint16) {
	f.resizes = append(f.resizes, [2]uint16{cols, rows})
}

func (f *fakeDockerExecHandle) Close() error {
	f.closed = true
	return nil
}

func TestDockerStage4EmbeddedTerminalMetricsAndComposePull(t *testing.T) {
	cid := strings.Repeat("a", 64)
	projDir := filepath.Join(t.TempDir(), "shop")
	composeFile := filepath.Join(projDir, "compose.yaml")

	var (
		gotExecSpec docker.ExecSpec
		gotData     func([]byte)
		handle      *fakeDockerExecHandle
		plannedPull bool
		receive     func([]docker.Container, error, error)
	)

	ct := docker.Container{
		ID:            cid,
		Name:          "shop-web-1",
		Image:         "acme/shop-web:2.3",
		Ports:         "0.0.0.0:3000->3000/tcp",
		CPU:           "4.2%",
		Memory:        "182MiB",
		CPUPct:        4.2,
		MemUsedBytes:  182 << 20,
		MemLimitBytes: 512 << 20,
		HasStats:      true,
		Compose:       docker.ComposeProject{Name: "shop", Dir: projDir, Files: composeFile},
	}
	ct.State.Status = "running"
	ct.State.StartedAt = time.Unix(1_000_000, 0).Add(-2 * time.Hour)

	a := NewApp()
	a.Home = home
	a.Snapshot = colimaSnapshot()
	a.Projects = []projects.Project{{
		Dir:   projDir,
		Files: []string{"compose.yaml"},
	}}
	a.WatchDocker = (&engineWatches{}).watch
	a.WatchDockerContainers = func(_ docker.Target, got func([]docker.Container, error, error)) func() {
		receive = got
		return func() {}
	}
	a.ReadDockerDetail = func(_ docker.Target, _ string, got func(docker.ContainerDetail, error)) func() {
		got(docker.ContainerDetail{
			Created: time.Unix(1_000_000, 0).Add(-2 * time.Hour),
			Image:   "acme/shop-web:2.3",
			Path:    "node",
			Args:    []string{"dist/server.mjs"},
		}, nil)
		return func() {}
	}
	a.StreamDockerLogs = func(_ docker.Logs, _ func([]containerlog.LogLine), _ func(error)) func() { return func() {} }
	a.OpenDockerShell = func(docker.Target, string, func(error)) {}
	a.StartDockerExec = func(spec docker.ExecSpec, onData func([]byte), _ func(error)) (termbuf.ExecHandle, error) {
		gotExecSpec = spec
		gotData = onData
		handle = &fakeDockerExecHandle{}
		return handle, nil
	}
	a.BuildPlan = func(_ func(sysenv.Env, ops.Terminal) (ops.Plan, error), done func(ops.Plan, error)) {
		plannedPull = true
		done(ops.Plan{Title: "Pull images shop", Action: locales.DockerComposePull()}, nil)
	}

	a.engine.view = dockerContainers
	a.router.Push(dockerEnginePath("colima"))
	tt := ui.NewTester(a.View, 1280, 820)
	a.NotifyAll()
	tt.Advance(time.Second)
	eng := colimaEngine()
	a.engine.data = &eng
	receive([]docker.Container{ct}, nil, nil)
	a.NotifyAll()
	tt.Advance(time.Second)

	// Seed a few historical samples so CPU & Memory area charts render multiple points.
	now := time.Unix(1_000_000, 0)
	a.engine.containers.metricsHistory.RecordSample(cid, docker.ContainerMetricsSample{
		At: now.Add(-10 * time.Minute), CPUPct: 2.1, MemUsedBytes: 120 << 20, MemLimitBytes: 512 << 20,
	})
	a.engine.containers.metricsHistory.RecordSample(cid, docker.ContainerMetricsSample{
		At: now.Add(-5 * time.Minute), CPUPct: 11.0, MemUsedBytes: 164 << 20, MemLimitBytes: 512 << 20,
	})
	a.engine.containers.metricsHistory.RecordSample(cid, docker.ContainerMetricsSample{
		At: now.Add(-1 * time.Minute), CPUPct: 4.2, MemUsedBytes: 182 << 20, MemLimitBytes: 512 << 20,
	})

	// 1. Compose Pull action should be present and trigger plan building.
	if err := tt.Click(locales.DockerComposePull() + "…"); err != nil {
		t.Fatalf("click Compose Pull: %v", err)
	}
	tt.Advance(time.Second)
	if !plannedPull {
		t.Fatal("expected clicking Compose Pull to trigger BuildPlan")
	}
	a.op = nil
	a.NotifyAll()
	tt.Advance(time.Second)

	// Running Compose group should already be expanded by default so containers are visible immediately.
	if !tt.HasText("shop-web-1") {
		t.Fatalf("expected running compose group to expand by default, texts=%q", tt.Texts())
	}

	// 2. Embedded terminal button on container row opens drawer & forwards input.
	if err := tt.Click(locales.KubeTermOpen()); err != nil {
		t.Fatalf("click container terminal: %v", err)
	}
	tt.Advance(time.Second)
	if gotExecSpec.Container != cid || len(a.engine.term.tabs) != 1 {
		t.Fatalf("expected Docker exec tab for %s, got spec=%+v tabs=%d", cid, gotExecSpec, len(a.engine.term.tabs))
	}
	gotData([]byte("node@shop-web-1:/app$ "))
	tt.Advance(time.Second)
	if got := a.engine.term.tabs[0].buf.PlainText(); !strings.Contains(got, "node@shop-web-1") {
		t.Fatalf("expected prompt in Docker terminal buffer, got %q", got)
	}
	if handle == nil {
		t.Fatal("expected non-nil exec handle")
	}

	// Interactive typing stays in terminal.
	tt.Type("ls")
	tt.Key(0, ui.KeyEnter)
	tt.Advance(time.Second)
	if string(handle.written) != "ls\r" {
		t.Fatalf("expected written \"ls\\r\", got %q", string(handle.written))
	}

	// Close terminal drawer.
	if err := tt.Click(locales.KubeTermCloseAll()); err != nil {
		t.Fatalf("click close terminal: %v", err)
	}
	tt.Advance(time.Second)
	if !handle.closed || len(a.engine.term.tabs) != 0 {
		t.Fatalf("expected terminal closed, closed=%v tabs=%d", handle.closed, len(a.engine.term.tabs))
	}

	// 3. Clicking container opens split detail pane with historical charts & inline icon actions.
	if err := tt.Click("shop-web-1"); err != nil {
		t.Fatalf("click container row: %v", err)
	}
	tt.Advance(time.Second)
	if _, ok := tt.Find(locales.KubeMetricsWindow15m()); !ok {
		t.Fatal("expected 15m historical metrics window button in container detail")
	}
	if _, ok := tt.Find(locales.KubeMetricsWindow1h()); !ok {
		t.Fatal("expected 1h historical metrics window button in container detail")
	}
	if _, ok := tt.Find(locales.KubeMetricsWindow6h()); !ok {
		t.Fatal("expected 6h historical metrics window button in container detail")
	}
	// Verify narrow viewport renders cleanly without panics.
	narrow := ui.NewTester(a.View, 1000, 680)
	narrow.Advance(time.Second)
}

func TestDockerColimaHeroCardDismissible(t *testing.T) {
	if recommendedDockerEngine != "Colima" {
		t.Skip("Colima promo card is macOS-specific")
	}
	saved := false
	a := NewApp()
	a.Home = home
	a.BuildPlan = func(_ func(sysenv.Env, ops.Terminal) (ops.Plan, error), _ func(ops.Plan, error)) {}
	a.Snapshot = &inventory.Snapshot{
		Tools: []inventory.ToolState{{
			Tool: "docker",
			Docker: &inventory.DockerState{
				Selected: "orbstack",
				Contexts: []inventory.DockerContext{{
					Name:   "orbstack",
					Engine: "OrbStack",
					Local:  true,
				}},
			},
		}},
	}
	a.OnSettings = func() { saved = true }
	a.router.Push(dockerPage)
	tt := ui.NewTester(a.View, 1280, 820)
	a.NotifyAll()
	tt.Advance(time.Second)

	if err := tt.Click(locales.DockerHearthDismiss()); err != nil {
		t.Fatalf("click dismiss Colima card: %v", err)
	}
	tt.Advance(time.Second)
	if !a.DockerPromoHidden || !saved {
		t.Fatalf("expected DockerPromoHidden=true and OnSettings called, got hidden=%v saved=%v", a.DockerPromoHidden, saved)
	}
	if _, ok := tt.Find(locales.DockerHearthDismiss()); ok {
		t.Fatal("expected promo card to disappear after dismiss")
	}
}

func TestDockerComposeSubdirMatchingAndUnstartedGroup(t *testing.T) {
	root := t.TempDir()
	planetaDir := filepath.Join(root, "planeta")
	stoppedDir := filepath.Join(root, "stopped-app")
	idleDir := filepath.Join(root, "idle-app")

	a := NewApp()
	a.Home = home
	a.Snapshot = colimaSnapshot()
	a.Projects = []projects.Project{
		{Dir: planetaDir, Files: []string{"docker-compose.yml"}},
		{Dir: stoppedDir, Files: []string{"compose.yaml"}},
		{Dir: idleDir, Files: []string{"compose.yaml"}},
	}
	a.WatchDocker = (&engineWatches{}).watch
	a.BuildPlan = func(_ func(sysenv.Env, ops.Terminal) (ops.Plan, error), _ func(ops.Plan, error)) {}
	var receive func([]docker.Container, error, error)
	a.WatchDockerContainers = func(_ docker.Target, got func([]docker.Container, error, error)) func() {
		receive = got
		return func() {}
	}
	a.engine.view = dockerContainers
	a.router.Push(dockerEnginePath("colima"))
	tt := ui.NewTester(a.View, 1280, 820)
	a.NotifyAll()
	tt.Advance(time.Second)
	eng := colimaEngine()
	a.engine.data = &eng

	runningCt := docker.Container{
		ID:      strings.Repeat("b", 64),
		Name:    "planeta-api-1",
		Image:   "node:22",
		Compose: docker.ComposeProject{Name: "planeta", Dir: filepath.Join(planetaDir, "docker"), Files: filepath.Join(planetaDir, "docker", "compose.yaml")},
	}
	runningCt.State.Status = "running"

	stoppedCt := docker.Container{
		ID:      strings.Repeat("c", 64),
		Name:    "stopped-db-1",
		Image:   "postgres:16",
		Compose: docker.ComposeProject{Name: "stopped-app", Dir: stoppedDir, Files: filepath.Join(stoppedDir, "compose.yaml")},
	}
	stoppedCt.State.Status = "exited"

	receive([]docker.Container{runningCt, stoppedCt}, nil, nil)
	tt.Advance(time.Second)

	groups := a.dockerGroups(a.engine.containers.items, dockerAll, "")
	if len(groups) != 3 {
		t.Fatalf("expected 3 groups (running planeta + stopped stopped-app + unstarted idle-app), got %d: %+v", len(groups), groups)
	}
	// Both running and stopped Compose groups expand automatically so containers are immediately visible.
	hasTexts(t, tt,
		"planeta-api-1",
		"stopped-db-1",
		"idle-app",
		locales.DockerComposeNotStarted(),
		locales.DockerContainersCount(2, 1),
	)
	// Unstarted Compose group renders without bulk checkbox and is excluded from the Stopped filter.
	if _, ok := tt.Find(locales.KubeBulkSelect("idle-app")); ok {
		t.Fatal("unstarted compose group should not render a bulk-select checkbox")
	}
	if stoppedGroups := a.dockerGroups(a.engine.containers.items, dockerStopped, ""); len(stoppedGroups) != 1 || stoppedGroups[0].name != "stopped-app" {
		t.Fatalf("Stopped filter should only include stacks with stopped containers, got %+v", stoppedGroups)
	}
	// Quick Remove button is visible on the stopped container row and Compose group exposes Remove environment.
	if _, ok := tt.Find(ops.DockerRemove.Label() + "…"); !ok {
		t.Fatal("expected quick Remove button on stopped container row")
	}
	if _, ok := tt.Find(ops.DockerDown.Label() + "…"); !ok {
		t.Fatal("expected Remove environment (down) button on Compose group")
	}
}
