package ui

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/containerlog"
	"github.com/Blinks44/hearth/internal/docker"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/locales"
)

func TestDockerDetailsAndLogs(t *testing.T) {
	a := NewApp()
	a.Snapshot = colimaSnapshot()
	a.WatchDocker = (&engineWatches{}).watch
	item := docker.Container{ID: strings.Repeat("a", 64), Name: "shop-web-1"}
	item.State.Status = "running"
	a.WatchDockerContainers = func(_ docker.Target, got func([]docker.Container, error, error)) func() {
		got([]docker.Container{item}, nil, nil)
		return func() {}
	}
	a.ReadDockerDetail = func(target docker.Target, id string, got func(docker.ContainerDetail, error)) func() {
		if id != item.ID || target.Context != "colima" {
			t.Fatalf("detail target = %+v %s", target, id)
		}
		got(docker.ContainerDetail{Image: "shop:latest", Platform: "linux/arm64", EnvKeys: []string{"KEY"}, Inspect: `{"Env":["KEY=••••••••"]}`}, nil)
		return func() {}
	}
	a.SecretTimer = func(time.Duration, func()) func() { return func() {} }
	a.ReadDockerEnv = func(_ docker.Target, id, key string, got func([]byte, error)) func() {
		if id != item.ID || key != "KEY" {
			t.Fatalf("read env %s of %s", key, id)
		}
		got([]byte("test-env-value"), nil)
		return func() {}
	}
	var gotLogs func([]containerlog.LogLine)
	var logsStopped int
	a.StreamDockerLogs = func(l docker.Logs, got func([]containerlog.LogLine), _ func(error)) func() {
		if len(l.Containers) != 1 || l.Containers[0].ID != item.ID || l.Target.Context != "colima" {
			t.Fatalf("log targets = %+v", l)
		}
		gotLogs = got
		return func() { logsStopped++ }
	}
	a.SaveLogs = func(name, text string, done func(string, error)) {
		if name != item.Name+".log" || text != "hello logs\n" {
			t.Fatalf("save %q: %q", name, text)
		}
		done("/tmp/sample.log", nil)
	}
	a.router.Push(dockerEnginePath("colima"))
	tt := ui.NewTester(a.View, 1280, 820)
	a.engine.data = new(colimaEngine())
	a.NotifyAll()
	tt.Advance(time.Second)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Advance(time.Second)
	}
	click(item.Name)
	hasTexts(t, tt, "shop:latest", "linux/arm64", "Shell")
	tt.Resize(1000, 680)
	tt.Advance(time.Second)
	if tt.HasText("STATUS") {
		t.Fatalf("compact list should use icon status instead of STATUS header: %q", tt.Texts())
	}
	nameBox, ok := tt.Find(item.Name)
	if !ok || nameBox.X+nameBox.W > 550 || nameBox.W < 60 {
		t.Fatalf("compact list name is misaligned or cramped: %+v", nameBox)
	}
	click("Env")
	hasTexts(t, tt, "KEY", "••••••••")
	click(locales.KubeSecretShow("KEY"))
	if a.engine.containers.detail.secret.revealed == nil || tt.HasText("test-env-value") {
		t.Fatal("reveal must draw the value outside the text tree")
	}
	tt.Advance(31 * time.Second)
	if a.engine.containers.detail.secret.revealed != nil {
		t.Fatal("value remained visible past 30 seconds")
	}
	click(locales.KubeSecretCopy("KEY"))
	if tt.Clipboard() != "test-env-value" || a.engine.containers.detail.secret.revealed != nil {
		t.Fatal("copy did not keep the value hidden")
	}
	click("Inspect")
	hasTexts(t, tt, `{"Env":["KEY=••••••••"]}`)
	click(locales.KubeLogsOpen())
	gotLogs([]containerlog.LogLine{{Text: "hello logs"}})
	tt.Advance(time.Second)
	hasTexts(t, tt, "hello logs")
	click(locales.KubeLogsSave())
	tt.MoveTo(ui.Point{})
	tt.Key(0, ui.KeyEscape)
	tt.Advance(time.Second)
	if logsStopped != 1 || a.engine.containers.logs != nil {
		t.Fatalf("closed log: stops=%d", logsStopped)
	}
	click(locales.KubeLogsOpen())
	a.router.Push(dockerPage)
	a.NotifyAll()
	tt.Advance(time.Second)
	if logsStopped != 2 || a.engine.containers.detail.id != "" {
		t.Fatalf("route change: stops=%d, detail=%+v", logsStopped, a.engine.containers.detail)
	}
}

func TestDockerPauseAndUnpauseUI(t *testing.T) {
	a := NewApp()
	a.Snapshot = colimaSnapshot()
	a.WatchDocker = (&engineWatches{}).watch
	running := docker.Container{ID: strings.Repeat("a", 64), Name: "api-1"}
	running.State.Status = "running"
	paused := docker.Container{ID: strings.Repeat("b", 64), Name: "worker-1"}
	paused.State.Status = "paused"
	a.WatchDockerContainers = func(_ docker.Target, got func([]docker.Container, error, error)) func() {
		got([]docker.Container{running, paused}, nil, nil)
		return func() {}
	}
	a.ReadDockerDetail = func(_ docker.Target, _ string, got func(docker.ContainerDetail, error)) func() {
		got(docker.ContainerDetail{Image: "app:1"}, nil)
		return func() {}
	}
	a.BuildPlan = func(build func(sysenv.Env, ops.Terminal) (ops.Plan, error), got func(ops.Plan, error)) {
		got(build(nil, nil))
	}
	a.router.Push(dockerEnginePath("colima"))
	tt := ui.NewTester(a.View, 1280, 820)
	a.engine.data = new(colimaEngine())
	a.NotifyAll()
	tt.Advance(time.Second)

	// Open running container details and click Pause.
	if err := tt.Click("api-1"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	screenshot(t, tt, "docker-pause-1280")
	if err := tt.Click(locales.DockerContainerPause() + "…"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if a.op == nil || a.op.plan.DockerAction != ops.DockerPause {
		t.Fatalf("expected DockerPause plan, got %+v", a.op)
	}
	if err := tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)

	// Open paused container details and click Resume.
	if err := tt.Click("worker-1"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	screenshot(t, tt, "docker-unpause-1280")
	if err := tt.Click(locales.DockerContainerUnpause() + "…"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if a.op == nil || a.op.plan.DockerAction != ops.DockerUnpause {
		t.Fatalf("expected DockerUnpause plan, got %+v", a.op)
	}
}

func TestDockerCompactListNoLayoutShift(t *testing.T) {
	a := NewApp()
	a.Snapshot = colimaSnapshot()
	a.WatchDocker = (&engineWatches{}).watch
	item := docker.Container{
		ID:      strings.Repeat("c", 64),
		Name:    "planeta-dev-db-1",
		Image:   "mariadb:10.11.19",
		Compose: docker.ComposeProject{Name: "planeta-dev", Dir: "/work/planeta-dev", Files: "/work/planeta-dev/compose.yml"},
	}
	item.State.Status = "running"
	a.WatchDockerContainers = func(_ docker.Target, got func([]docker.Container, error, error)) func() {
		got([]docker.Container{item}, nil, nil)
		return func() {}
	}
	a.ReadDockerDetail = func(_ docker.Target, _ string, got func(docker.ContainerDetail, error)) func() {
		got(docker.ContainerDetail{Image: "mariadb:10.11.19", Platform: "linux/arm64"}, nil)
		return func() {}
	}
	a.router.Push(dockerEnginePath("colima"))
	tt := ui.NewTester(a.View, 1280, 820)
	a.engine.data = new(colimaEngine())
	a.NotifyAll()
	tt.Advance(time.Second)

	groupBefore, ok := tt.Find("planeta-dev")
	if !ok {
		t.Fatalf("group header missing before detail open: %q", tt.Texts())
	}
	nameBefore, ok := tt.Find(item.Name)
	if !ok {
		t.Fatalf("container name missing before detail open: %q", tt.Texts())
	}
	imgBefore, ok := tt.Find(item.Image)
	if !ok {
		t.Fatalf("container image missing before detail open: %q", tt.Texts())
	}

	if err := tt.Click(item.Name); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)

	groupAfter, ok := tt.Find("planeta-dev")
	if !ok {
		t.Fatalf("group header missing in compact mode: %q", tt.Texts())
	}
	nameAfter, ok := tt.Find(item.Name)
	if !ok {
		t.Fatalf("container name missing in compact mode: %q", tt.Texts())
	}
	imgAfter, ok := tt.Find(item.Image)
	if !ok {
		t.Fatalf("container image hidden in compact mode: %q", tt.Texts())
	}
	if slices.Contains(tt.Texts(), "Compose") {
		t.Fatalf("compact group header should keep layers icon instead of adding Compose subtitle: %q", tt.Texts())
	}

	abs := func(v float32) float32 {
		if v < 0 {
			return -v
		}
		return v
	}
	if abs(groupBefore.X-groupAfter.X) > 0.5 || abs(groupBefore.Y-groupAfter.Y) > 0.5 {
		t.Fatalf("group header shifted on detail open: before=%+v after=%+v", groupBefore, groupAfter)
	}
	if abs(nameBefore.X-nameAfter.X) > 0.5 || abs(nameBefore.Y-nameAfter.Y) > 0.5 {
		t.Fatalf("container name shifted on detail open: before=%+v after=%+v", nameBefore, nameAfter)
	}
	if abs(imgBefore.X-imgAfter.X) > 0.5 || abs(imgBefore.Y-imgAfter.Y) > 0.5 {
		t.Fatalf("container image shifted on detail open: before=%+v after=%+v", imgBefore, imgAfter)
	}

	tt.Resize(1000, 680)
	tt.Advance(time.Second)
	narrowImg, ok := tt.Find(item.Image)
	if !ok || narrowImg.X+narrowImg.W > 550 || narrowImg.W < 40 {
		t.Fatalf("compact image subtitle misaligned or cramped at 1000x680: ok=%v rect=%+v", ok, narrowImg)
	}
}
