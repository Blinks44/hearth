package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/detect"
	"github.com/Blinks44/hearth/internal/docker"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/projects"
	"github.com/Blinks44/hearth/locales"
)

func TestCommandViewFormattingAndHomeShortening(t *testing.T) {
	home := "/Users/alice"

	if got := shortenHomeInArg("/Users/alice/dev/app", home); got != "~/dev/app" {
		t.Fatalf("plain path: got %q", got)
	}
	if got := shortenHomeInArg("unix:///Users/alice/.colima/default/docker.sock", home); got != "unix://~/.colima/default/docker.sock" {
		t.Fatalf("unix endpoint: got %q", got)
	}
	if got := shortenHomeInArg("--config=/Users/alice/.config/app.yaml", home); got != "--config=~/.config/app.yaml" {
		t.Fatalf("flag assignment: got %q", got)
	}

	short := formatCommandLines([]string{"brew", "install", "--cask", "docker"}, home)
	if len(short) != 1 {
		t.Fatalf("short command should stay single-line, got %d lines: %+v", len(short), short)
	}

	composeArgv := []string{
		"/opt/homebrew/bin/docker",
		"--host", "unix:///Users/alice/.colima/default/docker.sock",
		"compose",
		"--project-directory", "/Users/alice/Desktop/dev/2gis/planeta",
		"-p", "planeta-dev",
		"-f", "/Users/alice/Desktop/dev/2gis/planeta/compose.yaml",
		"up", "-d",
	}
	spans := commandSpans(composeArgv, home, Colors(ui.LightTheme()), ui.LightTheme().Text, false)
	var b strings.Builder
	for _, sp := range spans {
		b.WriteString(sp.Text)
	}
	want := strings.Join([]string{
		`/opt/homebrew/bin/docker \`,
		`  --host unix://~/.colima/default/docker.sock \`,
		`  compose \`,
		`  --project-directory ~/Desktop/dev/2gis/planeta \`,
		`  -p planeta-dev \`,
		`  -f ~/Desktop/dev/2gis/planeta/compose.yaml \`,
		`  up -d`,
	}, "\n")
	if b.String() != want {
		t.Fatalf("formatted compose command:\nGOT:\n%s\nWANT:\n%s", b.String(), want)
	}
}

func TestInspectorCommandRedactionAndCollapse(t *testing.T) {
	redacted := redactArgv([]string{
		"/Users/alice/cef_server",
		"--token", "my-secret-value",
		"--port=30000",
		"cs:log_file=/Users/alice/Library/Logs/cef.log",
		"DATABASE_URL=postgres://user:pass@localhost/db",
	})
	if redacted[2] != "[redacted]" {
		t.Fatalf("expected --token value redacted, got %q", redacted[2])
	}
	if strings.Contains(redacted[4], "pass") {
		t.Fatalf("expected URL password redacted, got %q", redacted[4])
	}

	a := NewApp()
	a.Home = "/Users/alice"
	longArgs := []string{
		"/Users/alice/Library/Application Support/JetBrains/cef_server",
		"--port=30000",
		"--loglevel=disable",
		"arg:--disable-site-isolation-trials",
		"arg:--use-mock-keychain",
		"cs:no_sandbox=false",
		"cs:log_file=/Users/alice/Library/Logs/cef.log",
		"cs:cache_path=/Users/alice/Library/Caches/cef",
		"sch:source=3",
	}
	a.Snapshot = &inventory.Snapshot{Tools: []inventory.ToolState{{Tool: "databases", Databases: &inventory.DatabaseState{
		Listeners: []inventory.DatabaseListener{{
			Address: "127.0.0.1", Port: "30000", Process: "cef_server", PID: "25314",
			Path: longArgs[0], Args: longArgs, Own: true,
		}},
	}}}}
	a.router.Push(portsPage)
	a.portsSelectedKey = portItemKey(a.portRows()[0])

	tt := ui.NewTester(a.View, 1280, 820)
	tt.Advance(time.Second)

	showMore := locales.ProjectScriptsShowMore(len(longArgs) - inspectorCmdPreviewLines)
	hasTexts(t, tt, showMore)
	if tt.HasText("sch:source=3") {
		t.Fatalf("tail argument should stay collapsed before expanding")
	}

	if err := tt.Click(showMore); err != nil {
		t.Fatalf("expand command: %v", err)
	}
	tt.Frame()
	hasTexts(t, tt, locales.ProjectScriptsShowLess())
	joined := strings.Join(tt.Texts(), "\n")
	if !strings.Contains(joined, "sch:source=3") || !strings.Contains(joined, "~/Library/Logs/cef.log") {
		t.Fatalf("expanded command missing shortened args: %q", joined)
	}

	if err := tt.Click(locales.ProjectScriptsShowLess()); err != nil {
		t.Fatalf("collapse command: %v", err)
	}
	tt.Frame()
	hasTexts(t, tt, showMore)
}

func TestOperationDialogComposePlanFormattingAndCopy(t *testing.T) {
	a := NewApp()
	a.Home = "/Users/alice"
	a.Snapshot = found("docker")
	composeArgv := []string{
		"/opt/homebrew/bin/docker",
		"--host", "unix:///Users/alice/.colima/default/docker.sock",
		"compose",
		"--project-directory", "/Users/alice/Desktop/dev/planeta",
		"-p", "planeta-dev",
		"-f", "/Users/alice/Desktop/dev/planeta/compose.yaml",
		"up", "-d",
	}
	a.Propose(ops.Plan{
		Title:        "Bring up environment planeta-dev",
		Why:          locales.DockerComposeEngineWhy("colima"),
		Action:       locales.DockerComposeUp(),
		DockerAction: ops.DockerUp,
		Steps:        []ops.Step{{Argv: composeArgv, Dir: "/Users/alice/Desktop/dev/planeta"}},
	})

	tt := ui.NewTester(a.View, 1280, 820)
	tt.Frame()
	tt.Advance(time.Second)

	hasTexts(t, tt,
		"Bring up environment planeta-dev",
		locales.DockerComposeEngineWhy("colima"),
		"~/Desktop/dev/planeta",
		locales.KubeShellCopy(),
	)
	if tt.HasText(strings.ToUpper(locales.OpWorthKnowing())) {
		t.Fatalf("unexpected Worth Knowing section on clean Compose Up plan: %q", tt.Texts())
	}
	if !tt.HasText("/opt/homebrew/bin/docker \\\n  --host unix://~/.colima/default/docker.sock \\\n  compose \\\n  --project-directory ~/Desktop/dev/planeta \\\n  -p planeta-dev \\\n  -f ~/Desktop/dev/planeta/compose.yaml \\\n  up -d") {
		t.Fatalf("formatted multiline command missing: %q", tt.Texts())
	}
}

func TestTrayPopoverMergesPortlessScriptWithComposeStack(t *testing.T) {
	a := NewApp()
	a.Home = "/Users/alice"
	dir := "/Users/alice/dev/planeta"
	stopped := 0
	run := &scriptRun{
		key:     scriptRunKey(dir, "Makefile", "dev"),
		dir:     dir,
		script:  projects.Script{Name: "dev", Source: "Makefile", Argv: []string{"make", "dev"}},
		running: true,
		stop:    func() { stopped++ },
	}
	a.scriptRuns = []*scriptRun{run}

	nginx := docker.Container{
		ID:      strings.Repeat("a", 64),
		Name:    "planeta-dev-nginx-1",
		Image:   "planeta-dev-nginx",
		Ports:   "127.0.0.1:8081->80/tcp",
		Compose: docker.ComposeProject{Name: "planeta-dev", Dir: dir},
	}
	nginx.State.Status = "running"
	db := docker.Container{
		ID:      strings.Repeat("b", 64),
		Name:    "planeta-dev-db-1",
		Image:   "mariadb:10.11",
		Ports:   "127.0.0.1:3309->3306/tcp",
		Compose: docker.ComposeProject{Name: "planeta-dev", Dir: dir},
	}
	db.State.Status = "running"
	cts := []docker.Container{nginx, db}

	var openedLogsDir, openedLogsSource, openedLogsName string
	act := TrayPopoverActions{
		Containers: cts,
		OnOpenLogs: func(d, src, name string) {
			openedLogsDir, openedLogsSource, openedLogsName = d, src, name
		},
	}

	items := a.collectPopoverServices(Colors(ui.LightTheme()), act)
	if len(items) != 1 {
		t.Fatalf("expected 1 merged service row, got %d: %+v", len(items), items)
	}
	it := items[0]
	if it.tag != "Compose" || it.title != "planeta-dev" || it.count != 2 {
		t.Fatalf("unexpected merged row: %+v", it)
	}
	if !strings.Contains(it.subtitle, "Makefile") {
		t.Fatalf("expected Makefile source in merged subtitle, got %q", it.subtitle)
	}
	if it.onLogs == nil || it.onStop == nil {
		t.Fatalf("merged row missing logs or stop callback: %+v", it)
	}
	it.onLogs()
	if openedLogsDir != dir || openedLogsSource != "Makefile" || openedLogsName != "dev" {
		t.Fatalf("logs opened (%q, %q, %q), want (%q, Makefile, dev)", openedLogsDir, openedLogsSource, openedLogsName, dir)
	}
	it.onStop()
	if stopped != 1 || !run.stopping {
		t.Fatalf("stop did not stop script cleanly: stopped=%d stopping=%v", stopped, run.stopping)
	}

	// While stopping, the merged row shows Stopping status and disables duplicate stop clicks.
	itemsStopping := a.collectPopoverServices(Colors(ui.LightTheme()), act)
	if len(itemsStopping) != 1 || !strings.Contains(itemsStopping[0].subtitle, locales.ProjectScriptsStopping()) || itemsStopping[0].onStop != nil {
		t.Fatalf("stopping state not reflected in tray row: %+v", itemsStopping)
	}
}

func TestApplyPortsRefreshUpdatesComposeContainers(t *testing.T) {
	a := NewApp()
	a.Snapshot = &inventory.Snapshot{Tools: []inventory.ToolState{{
		Tool: "docker",
		Docker: &inventory.DockerState{
			Selected: "colima",
			ComposeContainers: []inventory.DockerPortContainer{{
				ID:             "c1",
				Name:           "planeta-dev-db-1",
				Status:         "exited",
				ComposeDir:     "/dev/planeta",
				ComposeProject: "planeta-dev",
				ComposeService: "db",
			}},
		},
	}}}

	a.applyPortsRefresh(detect.PortsSnapshot{
		HasDocker:      true,
		HasCompose:     true,
		DockerSelected: "colima",
		ComposeContainers: []inventory.DockerPortContainer{{
			ID:             "c1",
			Name:           "planeta-dev-db-1",
			Status:         "running",
			StatusText:     "Up 10 seconds",
			ComposeDir:     "/dev/planeta",
			ComposeProject: "planeta-dev",
			ComposeService: "db",
		}},
	})

	st, _ := a.Snapshot.Tool("docker")
	if len(st.Docker.ComposeContainers) != 1 || st.Docker.ComposeContainers[0].Status != "running" {
		t.Fatalf("ComposeContainers did not update on ports refresh: %+v", st.Docker.ComposeContainers)
	}
}
