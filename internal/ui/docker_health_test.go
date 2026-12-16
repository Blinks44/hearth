package ui

import (
	"fmt"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/docker"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/locales"
)

func TestDockerHealthUI(t *testing.T) {
	a := NewApp()
	a.Home = home
	a.Snapshot = colimaSnapshot()
	d := a.Snapshot.Tools[0].Docker
	d.ConfigDir = filepath.Join(t.TempDir(), ".docker")
	d.CredentialIssues = []inventory.DockerCredentialIssue{{Registry: "ghcr.io", Key: "ghcr.io", Name: "desktop", Replacement: "osxkeychain"}}
	d.Registries = []inventory.DockerRegistry{{Name: "registry.example:5000"}, {Name: "ghcr.io", MissingHelper: true}}
	d.BrokenPlugins = []string{"docker-compose"}
	d.PluginDir = d.ConfigDir + "/cli-plugins"
	d.Health = inventory.DockerHealth{Emulated: []inventory.DockerEmulatedContainer{
		{ID: "legacy", Name: "legacy-api", ImageArch: "amd64", EngineArch: "arm64"},
	}}
	a.Shell = &fakeShell{}
	var planBuilt bool
	a.BuildPlan = func(_ func(sysenv.Env, ops.Terminal) (ops.Plan, error), done func(ops.Plan, error)) {
		planBuilt = true
		done(ops.Plan{Title: locales.DockerHelperPlanTitle(), Steps: []ops.Step{{Edit: &ops.FileEdit{
			Path: d.ConfigDir + "/config.json", Before: `{"credsStore":"desktop"}`, After: `{"credsStore":"osxkeychain"}`,
		}}}}, nil)
	}
	var login []string
	a.OpenDockerLogin = func(argv []string, done func(error)) { login = argv; done(nil) }
	var w engineWatches
	a.WatchDocker = w.watch
	a.WatchDockerContainers = func(_ docker.Target, got func([]docker.Container, error, error)) func() {
		got([]docker.Container{{ID: "legacy", Name: "legacy-api"}}, nil, nil)
		return func() {}
	}
	a.router.Push(dockerPage)
	tt := ui.NewTester(a.View, 1280, 820)
	a.NotifyAll()
	tt.Advance(time.Second)
	tt.Resize(1280, 1100)
	tt.Advance(time.Second)
	if err := tt.Click(locales.DockerRegistryLogin()); err != nil {
		t.Fatal(err)
	}
	if want := []string{"/opt/homebrew/bin/docker", "--config", d.ConfigDir, "login", "registry.example:5000"}; !slices.Equal(login, want) {
		t.Errorf("login argv = %q, want %q", login, want)
	}
	for _, size := range [][2]int{{1000, 680}, {1280, 820}} {
		tt.Resize(float32(size[0]), float32(size[1]))
		tt.Advance(time.Second)
		for _, label := range []string{
			locales.DockerAttention(), locales.DockerHelperRegistry("ghcr.io"),
			locales.DockerBrokenPlugin("docker-compose"), locales.DockerEmulatedContainer("legacy-api"),
		} {
			if !tt.HasText(label) {
				t.Fatalf("at %v missing %q: %v", size, label, tt.Texts())
			}
		}
		screenshot(t, tt, fmt.Sprintf("docker-health-%d", size[0]))
	}
	if err := tt.Click(locales.DockerHelperFix()); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if !planBuilt || a.op == nil || a.op.started {
		t.Fatal("diagnosis did not open a confirmation plan")
	}
	screenshot(t, tt, "docker-health-repair")
	a.op.open = false
	a.NotifyAll()
	tt.Advance(time.Second)
	d.Colima = &inventory.ColimaState{Profiles: []inventory.ColimaProfile{{
		Name: "default", Runtime: "docker", Status: "running", CPU: 4, Memory: 8 << 30, Disk: 60 << 30,
		Socket: d.Contexts[1].Endpoint,
	}}}
	d.Health.ContainerMemory, d.Health.Memory = 13<<29, 8<<30
	a.engine.view = dockerOverview
	a.router.Push(dockerEnginePath("colima"))
	tt.Resize(1000, 680)
	tt.Advance(time.Second)
	e := colimaEngine()
	e.Health = d.Health
	w.got[len(w.got)-1](e, nil)
	for _, width := range []int{1280, 1000} {
		height := 820
		if width == 1000 {
			height = 680
		}
		tt.Resize(float32(width), float32(height))
		tt.Advance(time.Second)
		if !tt.HasText(locales.DockerLowMemory()) {
			t.Fatal("the overview did not show Colima memory pressure")
		}
		screenshot(t, tt, fmt.Sprintf("docker-health-overview-%d", width))
	}
	if box, ok := tt.Find(locales.KubeClusterOpen()); ok && box.Y+box.H > 680 {
		tt.Scroll(ui.Point{X: 500, Y: 340}, 0, box.Y-340)
		tt.Advance(time.Second)
	}
	if err := tt.Click(locales.KubeClusterOpen()); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if a.engine.view != dockerContainers || a.engine.containers.detail.id != "legacy" {
		t.Fatal("opening a diagnosis did not select its container")
	}
}

func TestDockerDefaultSocketLinkPlan(t *testing.T) {
	if goos == "windows" {
		t.Skip("default /var/run/docker.sock symlink plan is Unix-only")
	}
	a := NewApp()
	a.Home = home
	a.Snapshot = colimaSnapshot()
	d := a.Snapshot.Tools[0].Docker
	d.DefaultSocketIssue = "different"
	a.BuildPlan = func(build func(sysenv.Env, ops.Terminal) (ops.Plan, error), done func(ops.Plan, error)) {
		done(build(sysenv.Env{"HOME=" + home}, nil))
	}
	a.router.Push(dockerPage)
	tt := ui.NewTester(a.View, 1280, 820)
	a.NotifyAll()
	tt.Advance(time.Second)
	btn := locales.DockerSocketLinkButton(d.Selected)
	if !tt.HasText(btn) {
		t.Fatalf("missing link socket button %q in %q", btn, tt.Texts())
	}
	if err := tt.Click(btn); err != nil {
		t.Fatalf("click %q: %v", btn, err)
	}
	tt.Advance(time.Second)
	if a.op == nil || a.op.started || len(a.op.plan.Steps) != 1 || !a.op.plan.Steps[0].Admin {
		t.Fatalf("expected pending admin symlink plan, got %+v", a.op)
	}
	wantArgv := []string{"ln", "-sfn", home + "/.colima/default/docker.sock", "/var/run/docker.sock"}
	if !slices.Equal(a.op.plan.Steps[0].Shown(), wantArgv) {
		t.Fatalf("symlink command = %q, want %q", a.op.plan.Steps[0].Shown(), wantArgv)
	}
}

func TestDockerHealthCleanupActions(t *testing.T) {
	a := NewApp()
	a.Home = home
	a.Snapshot = colimaSnapshot()
	a.Snapshot.Tools = append(a.Snapshot.Tools, inventory.ToolState{
		Tool:            "packages",
		PackageManagers: []inventory.PackageManager{{ID: "brew", Name: "Homebrew", Path: "/opt/homebrew/bin/brew"}},
	})
	d := a.Snapshot.Tools[0].Docker
	d.ConfigDir = filepath.Join(t.TempDir(), ".docker")
	d.PluginDir = filepath.Join(d.ConfigDir, "cli-plugins")
	d.CredentialIssues = []inventory.DockerCredentialIssue{{Name: "osxkeychain"}}
	d.BrokenPlugins = []string{"docker-compose"}
	a.Shell = &fakeShell{}
	var removePluginBuilt bool
	a.BuildPlan = func(_ func(sysenv.Env, ops.Terminal) (ops.Plan, error), done func(ops.Plan, error)) {
		removePluginBuilt = true
		done(ops.Plan{
			Title: locales.DockerBrokenPluginRemoveTitle("docker-compose"),
			Steps: []ops.Step{{Remove: filepath.Join(d.PluginDir, "docker-compose")}},
		}, nil)
	}
	a.router.Push(dockerPage)
	tt := ui.NewTester(a.View, 1280, 820)
	a.NotifyAll()
	tt.Advance(time.Second)

	for _, size := range [][2]int{{1000, 680}, {1280, 820}} {
		tt.Resize(float32(size[0]), float32(size[1]))
		tt.Advance(time.Second)
		for _, want := range []string{
			locales.DockerHelperInstall(),
			locales.OpenInEditor(),
			locales.DockerBrokenPluginRemove(),
			locales.DockerOpenFolder(),
		} {
			if !tt.HasText(want) {
				t.Fatalf("at %v missing %q in %v", size, want, tt.Texts())
			}
		}
	}

	if err := tt.Click(locales.DockerHelperInstall()); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	wantInstall := []string{"/opt/homebrew/bin/brew", "install", "--formula", "docker-credential-helper"}
	if a.op == nil || a.op.started || len(a.op.plan.Steps) != 1 || !slices.Equal(a.op.plan.Steps[0].Argv, wantInstall) {
		t.Fatalf("install plan = %+v, want %q", a.op, wantInstall)
	}
	if err := tt.Click(locales.Cancel()); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)

	if err := tt.Click(locales.DockerBrokenPluginRemove()); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if !removePluginBuilt || a.op == nil || a.op.started || len(a.op.plan.Steps) != 1 || a.op.plan.Steps[0].Remove != filepath.Join(d.PluginDir, "docker-compose") {
		t.Fatalf("remove plugin plan = %+v (built=%v)", a.op, removePluginBuilt)
	}
}
