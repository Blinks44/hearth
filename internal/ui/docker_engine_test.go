package ui

import (
	"runtime"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/docker"
	"github.com/Blinks44/hearth/internal/inventory"
)

// engineWatches records the engine page's watches: what each reads, how
// to answer it, and whether it was stopped.
type engineWatches struct {
	targets []docker.Target
	got     []func(docker.Engine, error)
	stopped []bool
}

func (w *engineWatches) watch(t docker.Target, _ bool, got func(docker.Engine, error)) func() {
	i := len(w.targets)
	w.targets = append(w.targets, t)
	w.got = append(w.got, got)
	w.stopped = append(w.stopped, false)
	return func() { w.stopped[i] = true }
}

func (w *engineWatches) running() []docker.Target {
	var ts []docker.Target
	for i, t := range w.targets {
		if !w.stopped[i] {
			ts = append(ts, t)
		}
	}
	return ts
}

// colimaSnapshot is dockerSnapshot with Colima selected and answering.
func colimaSnapshot() *inventory.Snapshot {
	snap := dockerSnapshot()
	d := snap.Tools[0].Docker
	d.Selected = "colima"
	d.Contexts[0].Status = ""
	d.Contexts[1].Status = "available"
	d.Contexts = append(d.Contexts, inventory.DockerContext{Name: "build-server", Endpoint: "ssh://", Local: false})
	return snap
}

func colimaEngine() docker.Engine {
	return docker.Engine{Taken: time.Unix(1_000_000, 0), Version: "27.5.1", OS: "Ubuntu 24.04.1 LTS", Arch: "aarch64", CPUs: 4, Memory: 8 << 30,
		Containers: 8, Running: 4, Stopped: 4, Images: 23}
}

func TestDockerEngineOpenAndBack(t *testing.T) {
	a := NewApp()
	a.Snapshot = colimaSnapshot()
	var w engineWatches
	a.WatchDocker = w.watch
	a.WatchDockerResources = func(_ docker.Target, _ docker.ResourceKind, got func([]docker.Resource, error, error)) func() {
		got(nil, nil, nil)
		return func() {}
	}
	tt := openDocker(a)
	if !tt.HasText("Open colima") {
		t.Fatalf("no header button: %q", tt.Texts())
	}
	if len(w.targets) != 0 {
		t.Fatal("the Docker page read an engine")
	}
	if err := tt.Click("Open colima"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if a.router.Path() != dockerEnginePage || a.router.Query("context") != "colima" {
		t.Fatalf("at %s", a.router.Path())
	}
	want := docker.Target{Docker: "/opt/homebrew/bin/docker", Context: "colima", Endpoint: "unix://" + home + "/.colima/default/docker.sock", Provider: "Colima"}
	if got := w.running(); len(got) != 1 || got[0] != want {
		t.Fatalf("watching %+v", got)
	}
	if !tt.HasText("Reading colima…") {
		t.Fatalf("no skeleton: %q", tt.Texts())
	}
	w.got[0](colimaEngine(), nil)
	tt.Advance(time.Second)
	if a.engine.view != dockerContainers {
		t.Fatalf("first view = %d", a.engine.view)
	}
	a.engine.view = dockerOverview
	a.NotifyAll()
	tt.Frame()
	screenshot(t, tt, "docker-engine")
	for _, text := range []string{"Overview", "Containers", "Images", "Volumes", "Networks", "4 of 8 running", "Colima · Docker 27.5.1 · aarch64", "8.6 GB"} {
		if !tt.HasText(text) {
			t.Errorf("missing %q: %q", text, tt.Texts())
		}
	}
	if err := tt.Click("Networks"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if a.engine.view != dockerNetworks || !tt.HasText("No matching networks.") {
		t.Fatalf("view %d: %q", a.engine.view, tt.Texts())
	}
	if len(w.running()) != 1 {
		t.Fatal("changing the view read the engine again")
	}
	if err := tt.Click("Back to Docker"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if a.router.Path() != dockerPage || len(w.running()) != 0 {
		t.Fatalf("at %s, watching %+v", a.router.Path(), w.running())
	}
	// The sidebar goes straight back to the engine, on the view left.
	if got := a.entryPath(dockerPage); got != dockerEnginePath("colima") || a.engine.view != dockerNetworks {
		t.Fatalf("entry %s, view %d", got, a.engine.view)
	}
}

func TestDockerEntryPath(t *testing.T) {
	a := NewApp()
	a.Snapshot = dockerSnapshot() // orbstack selected, not answering
	a.WatchDocker = (&engineWatches{}).watch
	if got := a.entryPath(dockerPage); got != dockerPage {
		t.Fatalf("not answering: %s", got)
	}
	a.Snapshot = colimaSnapshot()
	if got := a.entryPath(dockerPage); got != dockerEnginePath("colima") {
		t.Fatalf("answering: %s", got)
	}
	if got := a.entryPath(kubePage); got != kubePage {
		t.Fatalf("other page: %s", got)
	}
	a.WatchDocker = nil
	if got := a.entryPath(dockerPage); got != dockerPage {
		t.Fatalf("no engine view: %s", got)
	}
}

func TestDockerEngineContexts(t *testing.T) {
	a := NewApp()
	a.Snapshot = colimaSnapshot()
	a.WatchDocker = (&engineWatches{}).watch
	tt := openDocker(a)
	if slices.Contains(tt.Texts(), "Open") {
		t.Fatalf("unexpected Open button on context rows: %q", tt.Texts())
	}
	if !tt.HasText("Remote") || !tt.HasText("Remote endpoint: Hearth does not connect during a scan.") {
		t.Fatalf("missing remote context section: %q", tt.Texts())
	}
	// Clicking a remote context does not navigate to an engine view.
	_ = tt.Click("build-server")
	tt.Advance(time.Second)
	if a.router.Path() != dockerPage {
		t.Fatalf("clicking remote context navigated to %q", a.router.Path())
	}
	// Clicking a local context row opens its engine view.
	if err := tt.Click("orbstack"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if a.router.Location() != dockerEnginePath("orbstack") {
		t.Fatalf("clicking local context navigated to %q, want %q", a.router.Location(), dockerEnginePath("orbstack"))
	}
}

func TestDockerEngineSwitchContext(t *testing.T) {
	a := NewApp()
	a.Snapshot = colimaSnapshot()
	var w engineWatches
	a.WatchDocker = w.watch
	a.Home = home
	a.router.Push(dockerEnginePath("colima"))
	tt := ui.NewTester(a.View, 1280, 820)
	a.NotifyAll()
	tt.Advance(time.Second)
	w.got[0](colimaEngine(), nil)
	tt.Advance(time.Second)
	// The path's context select, as clicking it does.
	a.engine.contextOpen = true
	a.NotifyAll()
	tt.Frame()
	tt.Advance(250 * time.Millisecond)
	screenshot(t, tt, "docker-engine-context-popover")
	if !tt.HasText("Choosing an engine here changes only what Hearth shows. The docker CLI keeps its context.") || tt.HasText("build-server") {
		t.Fatalf("popover: %q", tt.Texts())
	}
	if !tt.HasText("Managed by Hearth") || tt.HasText("~/.colima/default/docker.sock") {
		t.Fatalf("expected concise Colima caption without socket path: %q", tt.Texts())
	}
	allRect, ok := tt.Find("All contexts")
	if !ok {
		t.Fatalf("missing All contexts row in popover: %q", tt.Texts())
	}
	if allRect.W > 280 {
		t.Fatalf("popover row width = %.1f, want compact <= 280", allRect.W)
	}
	if err := tt.Click("orbstack"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	got := w.running()
	if len(got) != 1 || got[0].Context != "orbstack" || a.engine.data != nil {
		t.Fatalf("watching %+v, data %+v", got, a.engine.data)
	}
	if a.op != nil {
		t.Fatal("switching the view proposed a plan")
	}
	// Clicking All contexts navigates back to the Docker overview page.
	a.engine.contextOpen = true
	a.NotifyAll()
	tt.Frame()
	if err := tt.Click("All contexts"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if a.router.Path() != dockerPage || a.engine.contextOpen {
		t.Fatalf("after All contexts: path=%q open=%v", a.router.Path(), a.engine.contextOpen)
	}
}

func TestDockerContextPopoverCaption(t *testing.T) {
	cases := []struct {
		name   string
		ctx    inventory.DockerContext
		engine string
		want   string
	}{
		{
			name:   "colima default avoids duplicate engine and socket",
			ctx:    inventory.DockerContext{Name: "colima", Engine: "Colima", Endpoint: "unix://" + home + "/.colima/default/docker.sock"},
			engine: "Colima",
			want:   "Managed by Hearth",
		},
		{
			name:   "named colima profile shows engine",
			ctx:    inventory.DockerContext{Name: "colima-arm", Engine: "Colima", Endpoint: "unix://" + home + "/.colima/arm/docker.sock"},
			engine: "Colima",
			want:   "Colima",
		},
		{
			name:   "orbstack avoids duplicate engine name",
			ctx:    inventory.DockerContext{Name: "orbstack", Engine: "OrbStack", Endpoint: "unix://" + home + "/.orbstack/run/docker.sock"},
			engine: "OrbStack",
			want:   "Own app",
		},
		{
			name:   "desktop-linux shows engine name",
			ctx:    inventory.DockerContext{Name: "desktop-linux", Engine: "Docker Desktop", Endpoint: "unix://" + home + "/.docker/run/docker.sock"},
			engine: "Docker Desktop",
			want:   "Docker Desktop",
		},
		{
			name:   "unidentified default falls back to socket",
			ctx:    inventory.DockerContext{Name: "default", Endpoint: "unix:///var/run/docker.sock"},
			engine: "",
			want:   "/var/run/docker.sock",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := dockerContextPopoverCaption(tc.ctx, tc.engine, home); got != tc.want {
				t.Fatalf("dockerContextPopoverCaption(%+v, %q) = %q, want %q", tc.ctx, tc.engine, got, tc.want)
			}
		})
	}
}

func TestDockerEngineDown(t *testing.T) {
	a := NewApp()
	a.Snapshot = dockerSnapshot() // orbstack selected, not answering
	var w engineWatches
	a.WatchDocker = w.watch
	a.Home = home
	a.router.Push(dockerEnginePath("orbstack"))
	tt := ui.NewTester(a.View, 1280, 820)
	a.NotifyAll()
	tt.Advance(time.Second)
	w.got[0](docker.Engine{}, &docker.Error{Text: "Cannot connect to the Docker daemon. Is the docker daemon running?"})
	tt.Advance(time.Second)
	screenshot(t, tt, "docker-engine-down")
	want := []string{"orbstack is not responding", "Cannot connect to the Docker daemon. Is the docker daemon running?"}
	if runtime.GOOS == "darwin" {
		want = append(want, "Start OrbStack")
	}
	for _, text := range want {
		if !tt.HasText(text) {
			t.Errorf("missing %q: %q", text, tt.Texts())
		}
	}
	if len(w.running()) != 1 {
		t.Fatal("the watch stopped on a failed read")
	}
}

func TestDockerEngineRemote(t *testing.T) {
	a := NewApp()
	a.Snapshot = colimaSnapshot()
	var w engineWatches
	a.WatchDocker = w.watch
	a.Home = home
	a.router.Push(dockerEnginePath("build-server"))
	tt := ui.NewTester(a.View, 1280, 820)
	a.NotifyAll()
	tt.Advance(time.Second)
	if len(w.targets) != 0 || !tt.HasText("build-server is a remote context: Hearth opens local engines only.") {
		t.Fatalf("watches %+v: %q", w.targets, tt.Texts())
	}
}

func TestStopDocker(t *testing.T) {
	a := NewApp()
	a.Snapshot = colimaSnapshot()
	var w engineWatches
	a.WatchDocker = w.watch
	a.router.Push(dockerEnginePath("colima"))
	tt := ui.NewTester(a.View, 1280, 820)
	a.NotifyAll()
	tt.Advance(time.Second)
	a.StopDocker()
	if len(w.running()) != 0 {
		t.Fatal("still watching after the window closed")
	}
	// A read that arrives after the stop is dropped.
	w.got[0](colimaEngine(), nil)
	if a.engine.data != nil {
		t.Fatal("kept a read after the stop")
	}
}
