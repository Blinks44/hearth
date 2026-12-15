package ui

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/docker"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/locales"
)

func TestDockerImagesView(t *testing.T) {
	a := NewApp()
	a.Snapshot = colimaSnapshot()
	a.WatchDocker = (&engineWatches{}).watch
	var receive func([]docker.Image, error)
	stops := 0
	a.WatchDockerImages = func(target docker.Target, got func([]docker.Image, error)) func() {
		if target.Context != "colima" {
			t.Errorf("target = %+v", target)
		}
		receive = got
		return func() { stops++ }
	}
	a.BuildPlan = func(build func(sysenv.Env, ops.Terminal) (ops.Plan, error), got func(ops.Plan, error)) {
		got(build(nil, nil))
	}
	a.engine.view = dockerImages
	a.router.Push(dockerEnginePath("colima"))
	tt := ui.NewTester(a.View, 1280, 820)
	a.NotifyAll()
	tt.Advance(time.Second)
	a.engine.data = new(colimaEngine())
	legacy := docker.Image{
		ID: "sha256:" + strings.Repeat("a", 64), Architecture: "amd64", OS: "linux", Size: 1200000,
		RepoTags: []string{"ghcr.io/organization/full-length-legacy-application:2.3", "legacy:latest"},
		Users:    []docker.ImageUser{{Name: "legacy-worker"}},
	}
	dangling := docker.Image{ID: "sha256:" + strings.Repeat("b", 64), Architecture: "arm64"}
	items := []docker.Image{legacy, dangling}
	receive(items, nil)
	a.NotifyAll()
	tt.Advance(time.Second)
	for _, size := range [][2]int{{1280, 820}, {1000, 680}} {
		tt.Resize(float32(size[0]), float32(size[1]))
		tt.Advance(time.Second)
		head, headOK := tt.Find(locales.DockerImageUsers())
		user, userOK := tt.Find("legacy-worker")
		if !headOK || !userOK || head.X != user.X {
			t.Fatalf("Used by column at %v: header %+v, cell %+v", size, head, user)
		}
		if !tt.HasText(locales.DockerImageStoppedUser()) || !tt.HasText(locales.Details()+" · "+legacy.Name()) || !tt.HasText("Dangling images") || tt.HasText(dangling.ID) {
			t.Fatalf("image list at %v: %q", size, tt.Texts())
		}
		screenshot(t, tt, fmt.Sprintf("docker-images-%d", size[0]))
	}
	a.engine.images.query = "legacy:latest"
	a.NotifyAll()
	tt.Advance(time.Second)
	if !tt.HasText("legacy-worker") || tt.HasText("Dangling images") {
		t.Fatalf("search by another tag: %q", tt.Texts())
	}
	if err := tt.Click(locales.DockerImageDownload() + "…"); err != nil {
		t.Fatal(err)
	}
	a.engine.images.pullRef = "alpine:3.23"
	a.NotifyAll()
	tt.Advance(time.Second)
	if err := tt.Click(locales.DockerImageReview()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.op == nil || a.op.plan.DockerAction != ops.DockerImagePull || a.op.started {
		t.Fatal("the pull form did not propose a download")
	}
	a.op.open = false
	a.NotifyAll()
	tt.Advance(time.Second)
	if err := tt.Click("Networks"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	receive(items[:1], nil)
	if stops != 1 || len(a.engine.images.items) != 2 {
		t.Fatalf("stops = %d, cached images = %+v (late callback should be ignored)", stops, a.engine.images.items)
	}
	if err := tt.Click("Images"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("legacy-worker") {
		t.Fatalf("returning to Images did not reuse cached items immediately: %q", tt.Texts())
	}
}

func TestDockerImageBlockedPlan(t *testing.T) {
	a := NewApp()
	a.RunPlan = func(ops.Plan, func(ops.State)) func() {
		t.Fatal("blocked plan started")
		return nil
	}
	a.Propose(ops.Plan{
		Title: locales.DockerImageRemoveTitle(1), Why: locales.DockerImageRemoveBlocked(),
		Notes: []ops.Note{{Text: locales.DockerImageInUse("stopped-worker")}}, DockerAction: ops.DockerImageRemove,
	})
	tt := ui.NewTester(a.View, 1000, 680)
	a.NotifyAll()
	tt.Advance(time.Second)
	if a.op.canConfirm() || !tt.HasText("Used by containers: stopped-worker") {
		t.Fatalf("blocked plan: %q", tt.Texts())
	}
}

func TestDockerImageUntagUI(t *testing.T) {
	a := NewApp()
	a.Snapshot = colimaSnapshot()
	a.WatchDocker = (&engineWatches{}).watch
	id := "sha256:" + strings.Repeat("a", 64)
	multi := docker.Image{
		ID: id, Architecture: "arm64", OS: "linux", Size: 1200000,
		RepoTags: []string{"my/app:1.0", "my/app:latest"},
	}
	a.WatchDockerImages = func(_ docker.Target, got func([]docker.Image, error)) func() {
		got([]docker.Image{multi}, nil)
		return func() {}
	}
	a.Runner = imageTestRunner(func(_ context.Context, cmd run.Cmd) (run.Result, error) {
		if len(cmd.Args) >= 5 && cmd.Args[3] == "image" && cmd.Args[4] == "inspect" {
			return run.Result{Stdout: []byte(`{"ID":"` + id + `","RepoTags":["my/app:1.0","my/app:latest"]}` + "\n")}, nil
		}
		return run.Result{ExitCode: 1}, nil
	})
	a.BuildPlan = func(build func(sysenv.Env, ops.Terminal) (ops.Plan, error), got func(ops.Plan, error)) {
		got(build(nil, nil))
	}
	a.engine.view = dockerImages
	a.router.Push(dockerEnginePath("colima"))
	tt := ui.NewTester(a.View, 1280, 820)
	a.NotifyAll()
	tt.Advance(time.Second)
	a.engine.data = new(colimaEngine())
	a.NotifyAll()
	tt.Advance(time.Second)

	hasTexts(t, tt, locales.DockerImageTagsCount(2))
	screenshot(t, tt, "docker-image-untag-1280")
	if err := tt.Click(locales.MoreActions()); err != nil {
		t.Fatal(err)
	}
	if err := chooseDrawnMenuItem(tt, locales.DockerImageUntag("my/app:1.0")); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if a.op == nil || a.op.plan.DockerAction != ops.DockerImageUntag || len(a.op.plan.Steps) != 1 {
		t.Fatalf("expected DockerImageUntag plan, got %+v", a.op)
	}
}

func TestDockerPullDialog(t *testing.T) {
	a := NewApp()
	a.Snapshot = colimaSnapshot()
	a.WatchDocker = (&engineWatches{}).watch
	a.WatchDockerImages = func(_ docker.Target, got func([]docker.Image, error)) func() {
		got([]docker.Image{{ID: "sha256:" + strings.Repeat("c", 64), RepoTags: []string{"alpine:3.21"}}}, nil)
		return func() {}
	}
	a.BuildPlan = func(build func(sysenv.Env, ops.Terminal) (ops.Plan, error), got func(ops.Plan, error)) {
		got(build(nil, nil))
	}

	var searched []string
	var searchErr error
	a.SearchDockerHub = func(query string, done func([]docker.HubSearchResult, error)) func() {
		searched = append(searched, query)
		if searchErr != nil {
			done(nil, searchErr)
			return func() {}
		}
		done([]docker.HubSearchResult{
			{Name: "postgres", Description: "The PostgreSQL object-relational database system", Official: true, Stars: 13200},
			{Name: "postgis/postgis", Description: "PostGIS spatial database extension", Official: false, Stars: 2100},
		}, nil)
		return func() {}
	}
	var loadedTagRepo string
	a.LoadDockerHubTags = func(repo string, done func([]docker.HubTag, error)) func() {
		loadedTagRepo = repo
		done([]docker.HubTag{{Name: "latest"}, {Name: "17-alpine"}, {Name: "16"}}, nil)
		return func() {}
	}

	a.engine.view = dockerImages
	a.router.Push(dockerEnginePath("colima"))
	tt := ui.NewTester(a.View, 1280, 820)
	a.NotifyAll()
	tt.Advance(time.Second)
	a.engine.data = new(colimaEngine())
	a.NotifyAll()
	tt.Advance(time.Second)

	// State 1: Empty input shows popular official images grid.
	if err := tt.Click(locales.DockerImageDownload() + "…"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	hasTexts(t, tt, locales.DockerPullPopularTitle(), "PostgreSQL", "Redis", "Nginx", "MariaDB", "Alpine Linux", "Node.js")
	if len(searched) != 0 {
		t.Fatalf("empty pull dialog should not query Docker Hub: %v", searched)
	}
	if err := tt.Click(locales.DockerImageDownload() + " postgres:17-alpine"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.op == nil || !a.op.open || a.op.plan.DockerAction != ops.DockerImagePull || !slices.Contains(a.op.plan.Steps[0].Argv, "postgres:17-alpine") {
		t.Fatalf("popular pull did not propose postgres:17-alpine: %+v", a.op)
	}
	a.op.open = false
	a.NotifyAll()
	tt.Advance(time.Second)

	// State 2: Private registry ref skips Docker Hub and activates direct pull.
	if err := tt.Click(locales.DockerImageDownload() + "…"); err != nil {
		t.Fatal(err)
	}
	privateRef := "registry.corp.example/digital/redis:bitnami-8.2.0"
	a.engine.images.pullRef = privateRef
	a.NotifyAll()
	tt.Advance(time.Second)
	if len(searched) != 0 {
		t.Fatalf("private registry ref should skip Docker Hub search, got %v", searched)
	}
	hasTexts(t, tt, locales.DockerPullDirectBadge(), "docker --context colima image pull -- "+privateRef)
	if err := tt.Click(locales.DockerImageReview()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.op == nil || !a.op.open || a.op.plan.DockerAction != ops.DockerImagePull || !slices.Contains(a.op.plan.Steps[0].Argv, privateRef) {
		t.Fatalf("direct pull did not propose %q: %+v", privateRef, a.op)
	}
	a.op.open = false
	a.NotifyAll()
	tt.Advance(time.Second)

	// State 3: Short name triggers Docker Hub search, tag loading, and pull with selected tag.
	if err := tt.Click(locales.DockerImageDownload() + "…"); err != nil {
		t.Fatal(err)
	}
	a.engine.images.pullRef = "postgres"
	a.NotifyAll()
	tt.Advance(time.Second)
	if !slices.Equal(searched, []string{"postgres"}) {
		t.Fatalf("searched = %v, want [postgres]", searched)
	}
	hasTexts(t, tt, "postgres", "postgis/postgis", locales.DockerPullOfficial(), "13.2k")

	if err := tt.Click(locales.DockerPullTag() + ": postgres (latest)"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if loadedTagRepo != "postgres" {
		t.Fatalf("loadedTagRepo = %q, want postgres", loadedTagRepo)
	}
	if err := tt.Click("17-alpine"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click(locales.DockerImageDownload() + " postgres"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.op == nil || !a.op.open || !slices.Contains(a.op.plan.Steps[0].Argv, "postgres:17-alpine") {
		t.Fatalf("Hub pull did not use selected tag postgres:17-alpine: %+v", a.op)
	}
	a.op.open = false
	a.NotifyAll()
	tt.Advance(time.Second)

	// Offline degradation: error banner + direct pull fallback still work, and narrow/Russian layout holds.
	searchErr = errors.New("dial tcp: no such host")
	if err := tt.Click(locales.DockerImageDownload() + "…"); err != nil {
		t.Fatal(err)
	}
	a.engine.images.pullRef = "redis"
	a.NotifyAll()
	tt.Advance(time.Second)
	hasTexts(t, tt, locales.DockerPullHubUnavailable("dial tcp: no such host"), locales.DockerPullDirectAction("redis"))

	i18n.SetLocaleFunc(func() string { return "ru" })
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	a.NotifyAll()
	tt.Resize(1000, 680)
	tt.Advance(time.Second)
	if !tt.HasText(locales.DockerPullClose()) {
		t.Fatalf("Russian narrow pull dialog missing Close button: %q", tt.Texts())
	}
}

type imageTestRunner func(context.Context, run.Cmd) (run.Result, error)

func (f imageTestRunner) Run(ctx context.Context, cmd run.Cmd) (run.Result, error) {
	return f(ctx, cmd)
}
