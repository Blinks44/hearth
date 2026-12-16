package ui

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/docker"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/projects"
	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/locales"
)

func TestDockerContainersView(t *testing.T) {
	a := NewApp()
	a.Snapshot = colimaSnapshot()
	dir := filepath.FromSlash("/work/shop")
	a.Projects = []projects.Project{{Dir: dir, Files: []string{"compose.yaml"}}}
	a.WatchDocker = (&engineWatches{}).watch
	var receive func([]docker.Container, error, error)
	stops := 0
	a.WatchDockerContainers = func(target docker.Target, got func([]docker.Container, error, error)) func() {
		if target.Context != "colima" {
			t.Errorf("target = %+v", target)
		}
		receive = got
		return func() { stops++ }
	}
	a.engine.view = dockerContainers
	a.router.Push(dockerEnginePath("colima"))
	tt := ui.NewTester(a.View, 1280, 820)
	a.NotifyAll()
	tt.Advance(time.Second)
	a.engine.data = new(colimaEngine())
	web := docker.Container{ID: strings.Repeat("a", 64), Name: "shop-web-1", Image: "nginx", CPU: "4.18%", Ports: "5432/tcp, 0.0.0.0:8080->80/tcp, [::]:8080->80/tcp",
		Compose: docker.ComposeProject{Name: "shop", Dir: dir}}
	web.State.Status = "running"
	crash := docker.Container{ID: strings.Repeat("b", 64), Name: "shop-api-1", Compose: web.Compose}
	crash.State.Status, crash.State.ExitCode = "exited", 127
	kind := docker.Container{ID: strings.Repeat("c", 64), Name: "dev-node", Kind: "dev"}
	kind.State.Status = "running"
	receive([]docker.Container{web, crash, kind}, nil, nil)
	a.NotifyAll()
	tt.Advance(time.Second)
	for _, size := range [][2]int{{1280, 820}, {1000, 680}} {
		tt.Resize(float32(size[0]), float32(size[1]))
		tt.Advance(time.Second)
		head, headOK := tt.Find("CPU")
		cell, cellOK := tt.Find(web.CPU)
		if !headOK || !cellOK || (head.X+head.W)-(cell.X+cell.W) > 0.5 || (cell.X+cell.W)-(head.X+head.W) > 0.5 {
			t.Fatalf("CPU column at %v: header %+v, cell %+v", size, head, cell)
		}
		screenshot(t, tt, "docker-containers-"+strconv.Itoa(size[0]))
		if !tt.HasText(locales.Details()+" · shop-api-1") || !tt.HasText("shop-web-1") || !tt.HasText("8080 → 80") {
			t.Fatalf("container rows: %q", tt.Texts())
		}
	}
	if err := tt.Click(locales.Details() + " · shop-api-1"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("The startup command was not found (exit 127).") {
		t.Fatalf("container issue popover: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	a.engine.containers.query = "8080"
	a.NotifyAll()
	tt.Advance(time.Second)
	if tt.HasText("shop-api-1") || !tt.HasText("shop-web-1") {
		t.Fatalf("port search: %q", tt.Texts())
	}
	a.BuildPlan = func(build func(sysenv.Env, ops.Terminal) (ops.Plan, error), got func(ops.Plan, error)) {
		got(build(nil, nil))
	}
	if err := tt.Click(locales.KubeBulkSelect(web.Name)); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click(locales.DockerContainerRemove() + "…"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.op == nil || !a.op.open || len(a.op.plan.Steps) != 1 || a.op.plan.DockerAction != ops.DockerRemove {
		t.Fatal("the selected container did not open a remove plan")
	}
	if err := tt.Click(locales.Cancel()); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	a.engine.refresh++
	a.NotifyAll()
	tt.Advance(time.Second)
	if stops != 1 || !tt.HasText("8080 → 80") || !a.engine.containers.bulk.selected[web.ID] {
		t.Fatalf("refresh lost the visible list or selection: %q", tt.Texts())
	}
	if err := tt.Click("Networks"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	receive([]docker.Container{web}, nil, nil)
	if stops != 2 || len(a.engine.containers.items) != 3 {
		t.Fatalf("stops = %d, cached items = %+v (late callback should be ignored)", stops, a.engine.containers.items)
	}
	if err := tt.Click("Containers"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("8080 → 80") {
		t.Fatalf("returning to Containers did not reuse cached items immediately: %q", tt.Texts())
	}
}

func TestProjectComposeUpSplitButton(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "planeta")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	composePath := filepath.Join(dir, "compose.yaml")
	if err := os.WriteFile(composePath, []byte("services:\n  api:\n    image: golang:1.24\n  mailpit:\n    image: axllent/mailpit\n    profiles: [debug, tools]\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	snap := colimaSnapshot()
	st, ok := snap.Tool("docker")
	if !ok || st.Docker == nil {
		t.Fatal("colimaSnapshot missing docker tool state")
	}
	dockerState := st.Docker
	dockerState.ComposeContainers = []inventory.DockerPortContainer{
		{
			ID:             "ct1",
			Name:           "planeta-api-1",
			Image:          "golang:1.24",
			Status:         "exited",
			StatusText:     "Exited (0) 2 hours ago",
			ComposeProject: "planeta",
			ComposeService: "api",
			ComposeDir:     dir,
			ComposeFiles:   composePath,
		},
	}

	a := NewApp()
	a.Snapshot = snap
	a.Projects = []projects.Project{{
		Dir:   dir,
		Files: []string{"compose.yaml"},
		Compose: []projects.ComposeConfig{{
			File:     "compose.yaml",
			Services: []string{"api", "mailpit"},
			Profiles: []string{"debug", "tools"},
		}},
	}}
	a.Runner = imageTestRunner(func(_ context.Context, cmd run.Cmd) (run.Result, error) {
		if slices.Contains(cmd.Args, "config") {
			return run.Result{Stdout: []byte(`{"name":"planeta","services":{"api":{}}}`)}, nil
		}
		return run.Result{}, nil
	})
	a.BuildPlan = func(build func(sysenv.Env, ops.Terminal) (ops.Plan, error), got func(ops.Plan, error)) {
		got(build(nil, nil))
	}
	a.router.Push(projectPath(dir))

	tt := ui.NewTester(a.View, 1280, 820)
	a.NotifyAll()
	tt.Advance(time.Second)

	// Stopped stack shows split-button Bring up environment + caret, without duplicate Rebuild button.
	if !tt.HasText(ops.DockerUp.Label()) {
		t.Fatalf("expected Compose Up label, got %q", tt.Texts())
	}
	if tt.HasText(ops.DockerUpBuild.Label()) {
		t.Fatalf("stopped stack should not show duplicate Rebuild button: %q", tt.Texts())
	}

	// 1-click main button opens standard docker compose up -d plan.
	if err := tt.Click(ops.DockerUp.Label() + "…"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.op == nil || !a.op.open || a.op.plan.DockerAction != ops.DockerUp {
		t.Fatalf("1-click compose up did not propose DockerUp plan: %+v", a.op)
	}
	if err := tt.Click(locales.Cancel()); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)

	// Click caret to open options popover, toggle flags and profile, verify live preview and plan argv.
	if err := tt.Click(locales.DockerComposeUpOptions()); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	hasTexts(t, tt,
		locales.DockerComposeUpFlags(),
		locales.DockerComposeUpFlagBuild(),
		locales.DockerComposeUpProfiles(),
		"docker compose up -d",
		"debug",
		"tools",
	)

	if err := tt.Click(locales.DockerComposeUpFlagBuild()); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click(locales.DockerComposeUpFlagRemoveOrphans()); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("debug"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	wantPreview := "docker compose --profile debug up -d --build --remove-orphans"
	if !tt.HasText(wantPreview) {
		t.Fatalf("expected live preview %q, got %q", wantPreview, tt.Texts())
	}

	if err := tt.Click(locales.DockerImageReview()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.op == nil || !a.op.open || len(a.op.plan.Steps) != 1 {
		t.Fatalf("options popover did not propose Compose Up plan: %+v", a.op)
	}
	argv := a.op.plan.Steps[0].Argv
	for _, wantArg := range []string{"--profile", "debug", "up", "-d", "--build", "--remove-orphans"} {
		if !slices.Contains(argv, wantArg) {
			t.Fatalf("plan argv = %v, missing %q", argv, wantArg)
		}
	}
	if err := tt.Click(locales.Cancel()); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)

	// Re-open popover and test Reset button.
	if err := tt.Click(locales.DockerComposeUpOptions()); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if err := tt.Click(locales.DockerComposeUpReset()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("docker compose up -d") {
		t.Fatalf("reset did not restore base preview: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Advance(time.Second)

	// Running stack shows Stop + Rebuild split-button with caret.
	dockerState.ComposeContainers[0].Status = "running"
	dockerState.ComposeContainers[0].StatusText = "Up 10 minutes"
	for _, loc := range []string{"en", "ru"} {
		i18n.SetLocaleFunc(func() string { return loc })
		a.NotifyAll()
		for _, size := range [][2]int{{1280, 820}, {1000, 680}} {
			tt.Resize(float32(size[0]), float32(size[1]))
			tt.Advance(time.Second)
			if !tt.HasText(ops.DockerStop.Label()) || !tt.HasText(ops.DockerUpBuild.Label()) {
				t.Fatalf("running stack (%s %v) missing Stop/Rebuild split controls: %q", loc, size, tt.Texts())
			}
			if _, ok := tt.Find(locales.DockerComposeUpOptions()); !ok {
				t.Fatalf("running stack (%s %v) missing split options caret", loc, size)
			}
		}
	}
	i18n.SetLocaleFunc(nil)
}

func TestDockerContainersFooterPinnedToBottom(t *testing.T) {
	a := NewApp()
	a.Snapshot = colimaSnapshot()
	a.WatchDocker = (&engineWatches{}).watch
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
	a.engine.data = new(colimaEngine())
	c1 := docker.Container{
		ID:      strings.Repeat("e", 64),
		Name:    "app-web-1",
		Image:   "nginx",
		Compose: docker.ComposeProject{Name: "app"},
	}
	c1.State.Status = "exited"
	c1.State.ExitCode = 1
	receive([]docker.Container{c1}, nil, nil)
	a.NotifyAll()
	tt.Advance(time.Second)

	footerRect, ok := tt.Find(locales.DockerContainersCount(1, 0))
	if !ok {
		t.Fatalf("missing Docker containers footer count: %q", tt.Texts())
	}
	if footerRect.Y < 700 {
		t.Fatalf("short-list footer should stay pinned near the bottom of the 820px island, got Y=%.1f", footerRect.Y)
	}
}
