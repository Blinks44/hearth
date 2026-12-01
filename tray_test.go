package main

import (
	"context"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo"

	"github.com/Blinks44/hearth/internal/docker"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/sysenv"
	hearthui "github.com/Blinks44/hearth/internal/ui"
	"github.com/Blinks44/hearth/locales"
)

func TestFirstPublishedPort(t *testing.T) {
	cases := []struct {
		raw  string
		want string
	}{
		{"", ""},
		{"5432/tcp", ""},
		{"0.0.0.0:5432->5432/tcp, [::]:5432->5432/tcp", "5432"},
		{"127.0.0.1:8080->80/tcp, 0.0.0.0:8443->443/tcp", "8080"},
	}
	for _, tc := range cases {
		if got := docker.FirstPublishedPort(tc.raw); got != tc.want {
			t.Errorf("docker.FirstPublishedPort(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}
}

func TestBuildTrayMenuItems(t *testing.T) {
	snap := &inventory.Snapshot{
		Tools: []inventory.ToolState{
			{
				Tool: "docker",
				Installations: []inventory.Installation{
					{Tool: "docker", Path: "/opt/homebrew/bin/docker", OnPath: 1},
				},
				Docker: &inventory.DockerState{
					Selected: "colima",
					Contexts: []inventory.DockerContext{
						{Name: "colima", Endpoint: "unix:///home/.colima/default/docker.sock", Local: true, Status: "available"},
						{Name: "orbstack", Endpoint: "unix:///home/.orbstack/run/docker.sock", Local: true},
					},
					Colima: &inventory.ColimaState{
						Path: "/opt/homebrew/bin/colima",
						Profiles: []inventory.ColimaProfile{
							{Name: "default", Runtime: "docker", Status: "running"},
						},
					},
				},
			},
			{
				Tool: "cli",
				Cli: &inventory.CliState{
					Tools: []inventory.Installation{
						{Tool: "kubectl", Path: "/opt/homebrew/bin/kubectl", OnPath: 1},
					},
					Contexts: []inventory.CliContext{
						{Tool: "kubectl", Name: "staging-n3"},
					},
					KubeContexts: []inventory.KubeContext{
						{Name: "kind-dev"},
						{Name: "staging-n3"},
						{Name: "shadowed-ctx", Shadowed: true},
					},
				},
			},
		},
	}

	containers := []docker.Container{
		{ID: "c1", Name: "/postgres-dev", Ports: "0.0.0.0:5432->5432/tcp"},
		{ID: "c2", Name: "redis-cache", Ports: "127.0.0.1:6379->6379/tcp"},
	}

	var switchedDocker, switchedKube string
	var appUpdateChecks int
	items := buildTrayMenuItems(snap, containers, false, "", trayActions{
		switchDockerCtx: func(name string) { switchedDocker = name },
		switchKubeCtx:   func(name string) { switchedKube = name },
		checkAppUpdate:  func() { appUpdateChecks++ },
	})

	byID := func(list []*mygo.MenuItem, id string) *mygo.MenuItem {
		for _, it := range list {
			if it.ID == id {
				return it
			}
		}
		return nil
	}

	if got := byID(items, "container-c1"); got == nil || got.Label != "postgres-dev" || got.Badge != ":5432" {
		t.Fatalf("postgres container item = %+v", got)
	}
	if col := byID(items, "colima"); col == nil || len(col.Submenu) != 2 {
		t.Fatalf("colima submenu = %+v", col)
	}
	ctxMenu := byID(items, "contexts")
	if ctxMenu == nil {
		t.Fatal("missing contexts submenu")
	}
	if byID(ctxMenu.Submenu, "ctx-kube-shadowed-ctx") != nil {
		t.Fatal("shadowed kubernetes context should not appear in tray menu")
	}
	colimaItem := byID(ctxMenu.Submenu, "ctx-docker-colima")
	orbItem := byID(ctxMenu.Submenu, "ctx-docker-orbstack")
	if colimaItem == nil || !colimaItem.Checked || orbItem == nil || orbItem.Checked {
		t.Fatalf("docker context radio states wrong: colima=%+v orb=%+v", colimaItem, orbItem)
	}
	orbItem.Click(orbItem, nil)
	if switchedDocker != "orbstack" {
		t.Fatalf("switchedDocker = %q, want orbstack", switchedDocker)
	}

	kindItem := byID(ctxMenu.Submenu, "ctx-kube-kind-dev")
	stagingItem := byID(ctxMenu.Submenu, "ctx-kube-staging-n3")
	if kindItem == nil || kindItem.Checked || stagingItem == nil || !stagingItem.Checked {
		t.Fatalf("kube context radio states wrong: kind=%+v staging=%+v", kindItem, stagingItem)
	}
	kindItem.Click(kindItem, nil)
	if switchedKube != "kind-dev" {
		t.Fatalf("switchedKube = %q, want kind-dev", switchedKube)
	}

	if byID(items, "updates") != nil {
		t.Fatal("tray menu should not include a separate tool updates item")
	}
	appUpdateItem := byID(items, "app-update")
	if appUpdateItem == nil || appUpdateItem.Label != locales.TrayCheckUpdates() {
		t.Fatalf("app-update item = %+v, want %q", appUpdateItem, locales.TrayCheckUpdates())
	}
	appUpdateItem.Click(appUpdateItem, nil)
	if appUpdateChecks != 1 {
		t.Fatalf("appUpdateChecks = %d, want 1", appUpdateChecks)
	}

	itemsWithUpdate := buildTrayMenuItems(snap, containers, false, "1.1.0", trayActions{})
	appUpdateAvail := byID(itemsWithUpdate, "app-update")
	if appUpdateAvail == nil || appUpdateAvail.Label != locales.AppUpdateAvailable("1.1.0") {
		t.Fatalf("app-update item with available version = %+v, want %q", appUpdateAvail, locales.AppUpdateAvailable("1.1.0"))
	}

	// Verify tray icon bytes are embedded and non-empty.
	png, _ := trayIcon()
	if len(png) < 100 || !slices.Equal(png[:4], []byte{0x89, 'P', 'N', 'G'}) {
		t.Fatalf("trayIcon returned invalid PNG (%d bytes)", len(png))
	}
}

func TestSyncDockIcon(t *testing.T) {
	t.Cleanup(func() { mygo.App.SetActivationPolicy(mygo.ActivationPolicyRegular) })

	cases := []struct {
		tray, dock, visible bool
		want                mygo.ActivationPolicy
	}{
		{true, true, true, mygo.ActivationPolicyRegular},
		{true, true, false, mygo.ActivationPolicyRegular},
		{true, false, true, mygo.ActivationPolicyRegular},
		{true, false, false, mygo.ActivationPolicyAccessory},
		{false, true, false, mygo.ActivationPolicyRegular},
		{false, false, false, mygo.ActivationPolicyRegular},
	}
	for _, tc := range cases {
		syncDockIcon(tc.tray, tc.dock, tc.visible)
		if got := mygo.App.ActivationPolicy(); got != tc.want {
			t.Errorf("syncDockIcon(tray=%v, dock=%v, visible=%v) policy = %q, want %q", tc.tray, tc.dock, tc.visible, got, tc.want)
		}
	}
}

func testTrayDockerSnapshot() *inventory.Snapshot {
	return &inventory.Snapshot{
		Tools: []inventory.ToolState{
			{
				Tool: "docker",
				Installations: []inventory.Installation{
					{Tool: "docker", Path: "/opt/homebrew/bin/docker", OnPath: 1},
				},
				Docker: &inventory.DockerState{
					Selected: "default",
					Contexts: []inventory.DockerContext{
						{Name: "default", Endpoint: "unix:///home/.colima/default/docker.sock", Local: true, Status: "available"},
					},
				},
			},
		},
	}
}

func TestTrayRefreshContainersAppliesAsyncUpdatesAfterDeferCancel(t *testing.T) {
	app := hearthui.NewApp()
	app.Snapshot = testTrayDockerSnapshot()

	running := docker.Container{ID: "c1", Name: "planeta-dev-nginx-1"}
	running.State.Status = "running"
	stopped := docker.Container{ID: "c2", Name: "planeta-dev-db-1"}
	stopped.State.Status = "exited"

	var current []docker.Container
	var lastCtx context.Context
	updates := make(chan func(), 8)

	tc := &trayController{
		app:     app,
		env:     func() sysenv.Env { return nil },
		enabled: true,
		readContainers: func(ctx context.Context, _ sysenv.Env, _ docker.Target) ([]docker.Container, error) {
			lastCtx = ctx
			return slices.Clone(current), nil
		},
		postUpdate: func(fn func()) {
			updates <- fn
		},
	}

	drainOne := func() {
		t.Helper()
		var fn func()
		select {
		case fn = <-updates:
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for tray update callback")
		}
		// Wait until the worker goroutine exits and runs defer cancel(),
		// matching real asynchronous win.Update delivery on the main thread.
		select {
		case <-lastCtx.Done():
		case <-time.After(2 * time.Second):
			t.Fatal("worker goroutine did not cancel its context on exit")
		}
		fn()
	}

	// Starting containers must appear immediately even when the UI callback runs after defer cancel().
	current = []docker.Container{running, stopped}
	tc.refreshContainers()
	drainOne()
	if tc.reading {
		t.Fatal("reading flag stayed true after refresh completed")
	}
	if len(tc.containers) != 1 || tc.containers[0].ID != "c1" {
		t.Fatalf("containers after start = %+v, want [c1]", tc.containers)
	}

	// Stopping all containers must clear the tray list immediately.
	current = []docker.Container{stopped}
	tc.refreshContainers()
	drainOne()
	if tc.reading {
		t.Fatal("reading flag stayed true after stop refresh")
	}
	if len(tc.containers) != 0 {
		t.Fatalf("containers after stop = %+v, want empty", tc.containers)
	}
}

func TestTrayPollContainersSkipsWhileInFlightAndForceSupersedes(t *testing.T) {
	app := hearthui.NewApp()
	app.Snapshot = testTrayDockerSnapshot()

	firstStarted := make(chan struct{})
	firstCanceled := make(chan struct{})
	releaseFirst := make(chan struct{})
	var calls atomic.Int32
	updates := make(chan func(), 8)

	firstCt := docker.Container{ID: "stale", Name: "stale-ct"}
	firstCt.State.Status = "running"
	freshCt := docker.Container{ID: "fresh", Name: "fresh-ct"}
	freshCt.State.Status = "running"

	tc := &trayController{
		app:     app,
		env:     func() sysenv.Env { return nil },
		enabled: true,
		readContainers: func(ctx context.Context, _ sysenv.Env, _ docker.Target) ([]docker.Container, error) {
			n := calls.Add(1)
			if n == 1 {
				close(firstStarted)
				select {
				case <-ctx.Done():
					close(firstCanceled)
					return []docker.Container{firstCt}, nil
				case <-releaseFirst:
					return []docker.Container{firstCt}, nil
				}
			}
			return []docker.Container{freshCt}, nil
		},
		postUpdate: func(fn func()) {
			updates <- fn
		},
	}

	tc.pollContainers()
	<-firstStarted

	// Periodic poll while a read is already in flight must not cancel or start a duplicate read.
	tc.pollContainers()
	if got := calls.Load(); got != 1 {
		t.Fatalf("pollContainers started duplicate read while in flight: calls=%d", got)
	}
	select {
	case <-firstCanceled:
		t.Fatal("pollContainers must not cancel an in-flight container read")
	default:
	}

	// Forced refresh supersedes the in-flight read and applies only the newer result.
	tc.refreshContainers()
	select {
	case <-firstCanceled:
	case <-time.After(2 * time.Second):
		t.Fatal("forced refreshContainers did not cancel the previous in-flight read")
	}

	deadline := time.After(2 * time.Second)
	for len(tc.containers) == 0 || tc.reading {
		select {
		case fn := <-updates:
			fn()
		case <-deadline:
			t.Fatalf("timed out waiting for superseded refresh; reading=%v containers=%+v", tc.reading, tc.containers)
		}
	}
	if len(tc.containers) != 1 || tc.containers[0].ID != "fresh" {
		t.Fatalf("containers after forced refresh = %+v, want [fresh]", tc.containers)
	}
}
