package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/docker"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/locales"
)

func TestColimaResourcesFlow(t *testing.T) {
	for _, size := range []struct {
		name string
		w, h int
	}{{"normal", 1280, 820}, {"minimum", 1000, 680}} {
		t.Run(size.name, func(t *testing.T) {
			a := NewApp()
			a.Home = home
			a.Snapshot = colimaSnapshot()
			d := a.Snapshot.Tools[0].Docker
			p := inventory.ColimaProfile{Name: "default", Status: "running", Runtime: "docker", Driver: "VZ", Mount: "virtiofs",
				Socket: "unix://" + home + "/.colima/default/docker.sock", CPU: 4, Memory: 8 * docker.ColimaGiB, Disk: 60 * docker.ColimaGiB}
			d.Colima = &inventory.ColimaState{Path: "/opt/homebrew/bin/colima", Brew: "/opt/homebrew/bin/brew", Profiles: []inventory.ColimaProfile{p}, Autostart: "off"}
			a.BuildPlan = func(build func(sysenv.Env, ops.Terminal) (ops.Plan, error), done func(ops.Plan, error)) {
				plan, err := build(nil, nil)
				done(plan, err)
			}
			var executed ops.Plan
			a.RunPlan = func(plan ops.Plan, _ func(ops.State)) func() {
				executed = plan
				return func() {}
			}
			a.router.Push(dockerPage)
			tt := ui.NewTester(a.View, float32(size.w), float32(size.h))
			a.NotifyAll()
			tt.Advance(time.Second)
			hasTexts(t, tt, locales.ColimaRunning(), "Colima · ~/.colima/default/docker.sock · Managed by Hearth", "Current", "running", locales.ColimaAutostartOff())
			screenshot(t, tt, "docker-colima-"+size.name)
			if edit, ok := tt.AccessByRole(ui.RoleButton, locales.ColimaEdit()); ok &&
				edit.Bounds.Y+edit.Bounds.H > float32(size.h) {
				tt.Scroll(ui.Point{X: float32(size.w - 40), Y: float32(size.h - 90)}, 0, 220)
				tt.Advance(time.Second)
			}
			if err := tt.Click(locales.ColimaEdit()); err != nil {
				t.Fatal(err)
			}
			tt.Advance(time.Second)
			hasTexts(t, tt, locales.ColimaResources(), locales.ColimaDiskGrowthHint())
			screenshot(t, tt, "docker-colima-resources-"+size.name)
			if len(executed.Steps) != 0 {
				t.Fatal("opening the editor executed a plan")
			}
			if err := tt.Click(locales.ColimaIncrease(locales.ColimaDiskGiB())); err != nil {
				t.Fatal(err)
			}
			tt.Advance(time.Second)
			if err := tt.Click(locales.ColimaRestart()); err != nil {
				t.Fatal(err)
			}
			tt.Advance(time.Second)
			if len(executed.Steps) != 2 || executed.Steps[1].Argv[len(executed.Steps[1].Argv)-1] != "61" {
				t.Fatalf("resize plan = %+v", executed.Steps)
			}
		})
	}
}

func TestColimaChoiceAndExternalEngine(t *testing.T) {
	if goos != "darwin" {
		t.Skip("OrbStack is a macOS engine")
	}
	for _, tc := range []struct {
		name    string
		clean   bool
		partial bool
	}{
		{"clean", true, false},
		{"external", false, false},
		{"partial", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := NewApp()
			a.Snapshot = dockerSnapshot()
			st := &a.Snapshot.Tools[0]
			if tc.clean {
				st.Installations = nil
				st.Docker.Contexts = nil
				st.Docker.Selected = ""
				st.Docker.Plugins = nil
				st.Docker.Engines = []inventory.DockerEngine{{Name: "Colima"}, {Name: "OrbStack"}}
			}
			if tc.partial {
				st.Docker.Colima = &inventory.ColimaState{Path: "/opt/homebrew/bin/colima",
					Profiles: []inventory.ColimaProfile{{Name: "default", Status: "stopped"}}}
			}
			var planned bool
			a.BuildPlan = func(_ func(sysenv.Env, ops.Terminal) (ops.Plan, error), _ func(ops.Plan, error)) {
				planned = true
			}
			tt := openDocker(a)
			action := locales.ColimaMigrate()
			if tc.clean {
				action = locales.ColimaInstall()
				hasTexts(t, tt, locales.DockerHearthTitle(), locales.DockerHearthNeedToKnow(), locales.ColimaRecommended(), locales.ColimaOtherEngineHint())
			} else {
				hasTexts(t, tt, locales.DockerHearthTitle(), locales.ColimaSwitchHint("OrbStack"), action)
			}
			screenshot(t, tt, "docker-colima-"+tc.name)
			if planned {
				t.Fatal("rendering built an installation plan")
			}
			if err := tt.Click(action); err != nil {
				t.Fatal(err)
			}
			if !planned {
				t.Fatal("click did not request an installation plan")
			}
		})
	}
}

func TestDockerPromoDismiss(t *testing.T) {
	if goos != "darwin" {
		t.Skip("Colima promo is a macOS card")
	}
	a := NewApp()
	a.Snapshot = dockerSnapshot()
	a.BuildPlan = func(_ func(sysenv.Env, ops.Terminal) (ops.Plan, error), _ func(ops.Plan, error)) {}
	saved := 0
	a.OnSettings = func() { saved++ }
	tt := openDocker(a)
	hasTexts(t, tt, locales.DockerHearthTitle(), locales.ColimaMigrate())
	if err := tt.Click(locales.DockerHearthDismiss()); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if !a.DockerPromoHidden || saved != 1 {
		t.Fatalf("dismiss state: hidden=%v saved=%d, want true, 1", a.DockerPromoHidden, saved)
	}
	if tt.HasText(locales.DockerHearthTitle()) {
		t.Fatalf("promo card still visible after dismiss: %v", tt.Texts())
	}
}

func TestDockerDiskRefreshing(t *testing.T) {
	a := NewApp()
	a.Snapshot = dockerSnapshot()
	a.Snapshot.Tools[0].Docker.Contexts[0].Status = "available"
	a.DockerCounting = true
	tt := openDocker(a)
	hasTexts(t, tt, locales.DockerOverviewDisk(), locales.DockerDiskCounting())

	a.Sizes = &inventory.Sizes{
		Docker: []inventory.DockerUsage{
			{Type: "Images", Bytes: 2 << 30, Reclaimable: 512 << 20},
			{Type: "Containers", Bytes: 128 << 20},
		},
	}
	a.NotifyAll()
	tt.Frame()
	hasTexts(t, tt, locales.DockerOverviewDisk(), locales.DockerDiskRefreshing(), locales.DockerDiskCachedNote())

	a.DockerCounting = false
	a.NotifyAll()
	tt.Frame()
	if tt.HasText(locales.DockerDiskRefreshing()) {
		t.Fatalf("refreshing chip remained after DockerCounting finished: %v", tt.Texts())
	}
}

func TestColimaCardRussianNarrow(t *testing.T) {
	i18n.SetLocaleFunc(func() string { return "ru" })
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })

	a := NewApp()
	a.Home = home
	a.Snapshot = colimaSnapshot()
	d := a.Snapshot.Tools[0].Docker
	p := inventory.ColimaProfile{
		Name: "default", Status: "running", Runtime: "docker", Driver: "VZ", Mount: "virtiofs",
		Socket: "unix://" + home + "/.colima/default/docker.sock",
		CPU:    2, Memory: 2 * docker.ColimaGiB, Disk: 100 * docker.ColimaGiB,
	}
	d.Colima = &inventory.ColimaState{
		Path: "/opt/homebrew/bin/colima", Brew: "/opt/homebrew/bin/brew",
		Profiles: []inventory.ColimaProfile{p}, Autostart: "off",
	}
	a.BuildPlan = func(build func(sysenv.Env, ops.Terminal) (ops.Plan, error), done func(ops.Plan, error)) {
		plan, err := build(nil, nil)
		done(plan, err)
	}
	a.router.Push(dockerPage)

	tt := ui.NewTester(a.View, 1000, 680)
	a.NotifyAll()
	tt.Advance(time.Second)

	hasTexts(t, tt,
		locales.ColimaResourceSummary("2", "2", "100"),
		locales.ColimaAutostartOff(),
		locales.ColimaRunning(),
	)
	if tt.HasText(locales.ColimaStop()) {
		t.Fatalf("unexpected verbose Colima stop button in card: %v", tt.Texts())
	}
	captionCount := 0
	wantCaption := locales.ColimaProfile("default") + " · VZ · virtiofs"
	for _, txt := range tt.Texts() {
		if txt == wantCaption {
			captionCount++
		}
	}
	if captionCount != 1 {
		t.Fatalf("caption %q rendered %d times, want 1", wantCaption, captionCount)
	}
	editBtn, ok := tt.AccessByRole(ui.RoleButton, locales.ColimaEdit())
	if !ok {
		t.Fatalf("missing %q icon button", locales.ColimaEdit())
	}
	if editBtn.Bounds.W > 32 || editBtn.Bounds.X+editBtn.Bounds.W > 1000-20 {
		t.Fatalf("edit icon button unexpected bounds: %+v", editBtn.Bounds)
	}
	stopSw, ok := tt.AccessByRole(ui.RoleSwitch, locales.PortsStop())
	if !ok {
		t.Fatalf("missing %q switch", locales.PortsStop())
	}
	if stopSw.Bounds.X+stopSw.Bounds.W > 1000-20 {
		t.Fatalf("stop switch clips right edge: %+v", stopSw.Bounds)
	}
}

func TestColimaEditDialogMountInotify(t *testing.T) {
	i18n.SetLocaleFunc(func() string { return "en" })
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })

	a := NewApp()
	a.Home = home
	a.Snapshot = colimaSnapshot()
	d := a.Snapshot.Tools[0].Docker
	p := inventory.ColimaProfile{
		Name: "default", Status: "running", Runtime: "docker", Driver: "VZ", Mount: "virtiofs",
		Socket: "unix://" + home + "/.colima/default/docker.sock",
		CPU:    2, Memory: 4 * docker.ColimaGiB, Disk: 100 * docker.ColimaGiB, MountInotify: false,
	}
	d.Colima = &inventory.ColimaState{
		Path: "/opt/homebrew/bin/colima", Brew: "/opt/homebrew/bin/brew",
		Profiles: []inventory.ColimaProfile{p}, Autostart: "off",
	}
	a.BuildPlan = func(build func(sysenv.Env, ops.Terminal) (ops.Plan, error), done func(ops.Plan, error)) {
		plan, err := build(nil, nil)
		done(plan, err)
	}
	a.RunPlan = func(ops.Plan, func(ops.State)) func() { return func() {} }
	a.router.Push(dockerPage)

	tt := ui.NewTester(a.View, 1280, 820)
	a.NotifyAll()
	tt.Advance(time.Second)
	if err := tt.Click(locales.ColimaEdit()); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)

	hasTexts(t, tt, locales.ColimaMountInotify(), locales.ColimaMountInotifyHint())
	applyBefore, ok := tt.AccessByRole(ui.RoleButton, locales.ColimaRestart())
	if !ok || !applyBefore.Disabled {
		t.Fatalf("Restart button before change = (%+v, ok=%v), want disabled", applyBefore, ok)
	}
	sw, ok := tt.AccessByRole(ui.RoleSwitch, locales.ColimaMountInotify())
	if !ok {
		t.Fatalf("missing %q switch", locales.ColimaMountInotify())
	}
	tt.ClickAt(ui.Point{X: sw.Bounds.X + sw.Bounds.W/2, Y: sw.Bounds.Y + sw.Bounds.H/2})
	tt.Advance(time.Second)

	applyAfter, ok := tt.AccessByRole(ui.RoleButton, locales.ColimaRestart())
	if !ok || applyAfter.Disabled {
		t.Fatalf("Restart button after toggling inotify = (%+v, ok=%v), want enabled", applyAfter, ok)
	}
	if !strings.Contains(strings.Join(tt.Texts(), "\n"), "--mount-inotify=true") {
		t.Fatalf("expected --mount-inotify=true in live plan preview, got %v", tt.Texts())
	}
}
