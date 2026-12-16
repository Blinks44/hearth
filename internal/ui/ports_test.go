package ui

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/containerlog"
	"github.com/Blinks44/hearth/internal/detect"
	"github.com/Blinks44/hearth/internal/docker"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/projects"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/locales"
)

// The page names who listens at each port and the project it runs in;
// the menu stops one's own program, or a database's service through its
// manager, and offers nothing for Docker's, the system's or others'.
func TestPorts(t *testing.T) {
	a := NewApp()
	a.Home = home
	shop := home + "/dev/shop"
	a.Projects = []projects.Project{{Dir: shop}}
	a.Snapshot = &inventory.Snapshot{Tools: []inventory.ToolState{{Tool: "databases", Databases: &inventory.DatabaseState{
		Servers: []inventory.Database{{Kind: "PostgreSQL", Name: "PostgreSQL", Source: "brew", Status: "running", Service: "postgresql@17"}},
		Listeners: []inventory.DatabaseListener{
			{Address: "127.0.0.1", Port: "5432", Process: "postgres", PID: "812", Path: "/opt/homebrew/Cellar/postgresql@17/17.2/bin/postgres", Own: true},
			{Address: "*", Port: "3000", Process: "node", PID: "4312", Path: "/opt/homebrew/bin/node", Dirs: []string{shop + "/web"}, Own: true},
			{Address: "[::]", Port: "3000", Process: "node", PID: "4312", Path: "/opt/homebrew/bin/node", Dirs: []string{shop + "/web"}, Own: true},
			{Address: "*", Port: "8080", Process: "com.docker.backend", PID: "700", Path: "/Applications/Docker.app/Contents/MacOS/com.docker.backend", Own: true},
			{Address: "0.0.0.0", Port: "631"},
		}}}}}
	rows := a.portRows()
	if len(rows) != 4 || rows[0].Port != "631" || rows[1].Port != "3000" || rows[1].Project != shop || !rows[1].Network || rows[2].Network {
		t.Fatalf("rows %+v", rows)
	}
	if !slices.Equal(rows[1].Addresses, []string{"*", "[::]"}) {
		t.Fatalf("addresses %+v", rows[1].Addresses)
	}
	for _, r := range []portRow{rows[0], rows[3]} {
		if _, _, ok := a.portAbout(r); ok {
			t.Errorf("offers to stop %+v", r)
		}
	}
	if _, plan, ok := a.portAbout(rows[2]); !ok || !slices.Equal(plan.Steps[0].Argv, []string{"brew", "services", "stop", "postgresql@17"}) {
		t.Errorf("postgres: %+v, %v", plan, ok)
	}

	a.router.Push(portsPage)
	tt := ui.NewTester(a.View, 1280, 820)
	a.NotifyAll()
	tt.Advance(time.Second)
	screenshot(t, tt, "ports")
	hasTexts(t, tt,
		locales.ServicesPortsTitle(),
		locales.PortsColPort(),
		locales.PortsColService(),
		locales.PkgKind(),
		locales.PortsColAddress(),
		"CPU",
		"RAM",
		locales.SearchActions(),
		":3000", "Node", "shop", "127.0.0.1", "*, [::]", "0.0.0.0",
		"service postgresql@17", "another user's or the system's process", "network",
	)
	var prevPortColX float32 = -1
	for _, col := range []string{
		locales.PortsColPort(),
		locales.PortsColService(),
		locales.PkgKind(),
		locales.PortsColAddress(),
		"CPU",
		"RAM",
		locales.SearchActions(),
	} {
		r, ok := tt.Find(col)
		if !ok {
			t.Fatalf("missing Ports header %q", col)
		}
		if r.X <= prevPortColX {
			t.Fatalf("Ports header %q at X=%v not right of previous X=%v", col, r.X, prevPortColX)
		}
		prevPortColX = r.X
	}
	if tt.HasText(strings.ToUpper(locales.PortsQuickTitle())) {
		t.Error("Ports quick control help should stay collapsed inside the toolbar help popover")
	}
	if err := tt.Click(locales.HelpInfoLabel()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	hasTexts(t, tt, strings.ToUpper(locales.PortsQuickTitle()), portsQuickTray())
	if err := tt.Click(locales.HelpInfoLabel()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Resize(1000, 680)
	tt.Advance(time.Second)
	screenshot(t, tt, "ports-1000")
	tt.Resize(1280, 820)
	tt.Advance(time.Second)
	// Narrow to Dev servers tab so port 3000 is the sole row.
	if err := tt.Click(locales.PortsTabDevServers()); err != nil {
		t.Fatalf("click Dev servers tab: %v", err)
	}
	tt.Advance(time.Second)
	if tt.HasText("5432") || !tt.HasText(":3000") {
		t.Fatalf("Dev servers tab did not filter rows: %q", tt.Texts())
	}
	if err := tt.Click(locales.MoreActions()); err != nil {
		t.Fatal(err)
	}
	if menu := drawnMenuItems(tt); !slices.Equal(menu, []string{"Open in browser", "Open project", "Copy localhost:3000", "-", "Stop…"}) {
		t.Fatalf("menu %q", menu)
	}
	if err := chooseDrawnMenuItem(tt, "Stop…"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if a.op == nil || !slices.Contains(a.op.plan.Steps[0].Argv, "4312") {
		t.Fatalf("plan %+v", a.op)
	}
}

func TestPortsFilterByProcess(t *testing.T) {
	a := NewApp()
	a.Home = home
	a.Snapshot = &inventory.Snapshot{Tools: []inventory.ToolState{{Tool: "databases", Databases: &inventory.DatabaseState{
		Listeners: []inventory.DatabaseListener{
			{Address: "127.0.0.1", Port: "5432", Process: "postgres", PID: "812", Path: "/opt/homebrew/bin/pg", Own: true},
			{Address: "*", Port: "3000", Process: "myworker", PID: "4312", Path: "/usr/local/bin/app", Own: true},
		}}}}}
	a.router.Push(portsPage)
	a.portsFilter = "myworker"
	tt := ui.NewTester(a.View, 1280, 820)
	a.NotifyAll()
	tt.Advance(time.Second)
	hasTexts(t, tt, "3000", "myworker")
	if tt.HasText("5432") || tt.HasText("postgres") {
		t.Errorf("filter by process name did not narrow rows: %q", tt.Texts())
	}
}

func TestPortsRefreshAndDockerJump(t *testing.T) {
	webID := strings.Repeat("b", 64)
	a := NewApp()
	a.Home = home
	scans := 0
	a.OnScan = func() { scans++ }
	refreshes := 0
	a.RefreshPorts = func(done func(detect.PortsSnapshot)) {
		refreshes++
		done(detect.PortsSnapshot{
			Listeners: []inventory.DatabaseListener{
				{Address: "0.0.0.0", Port: "8080", Process: "com.docker.backend", PID: "700", Own: true},
			},
			Containers: []inventory.DockerPortContainer{
				{ID: webID, Name: "frontend-nginx", Image: "nginx:1.27", Status: "running", Ports: []string{"8080"}},
			},
			HasDocker: true,
		})
	}
	a.WatchDocker = func(docker.Target, bool, func(docker.Engine, error)) func() { return func() {} }
	a.WatchDockerContainers = func(_ docker.Target, got func([]docker.Container, error, error)) func() {
		ct := docker.Container{ID: webID, Name: "frontend-nginx", Image: "nginx:1.27"}
		ct.State.Status = "running"
		got([]docker.Container{ct}, nil, nil)
		return func() {}
	}
	a.Snapshot = &inventory.Snapshot{Tools: []inventory.ToolState{
		{Tool: "databases", Databases: &inventory.DatabaseState{
			Listeners: []inventory.DatabaseListener{
				{Address: "127.0.0.1", Port: "9000", Process: "old-proc", PID: "100", Own: true},
			},
		}},
		{Tool: "docker",
			Installations: []inventory.Installation{{Tool: "docker", Path: "/usr/local/bin/docker", OnPath: 1}},
			Docker: &inventory.DockerState{
				Selected: "default",
				Contexts: []inventory.DockerContext{{Name: "default", Endpoint: "unix:///var/run/docker.sock", Local: true, Status: "available"}},
			}},
	}}
	a.router.Push(portsPage)
	tt := ui.NewTester(a.View, 1280, 820)
	a.NotifyAll()
	tt.Advance(time.Second)
	hasTexts(t, tt, "9000", "old-proc")

	if err := tt.Click(locales.PortsRefresh()); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if refreshes != 1 || scans != 0 {
		t.Fatalf("refreshes=%d scans=%d, want 1 and 0", refreshes, scans)
	}
	hasTexts(t, tt, "8080", "0.0.0.0", "Docker container frontend-nginx")
	if tt.HasText("old-proc") {
		t.Fatal("old listener still shown after targeted refresh")
	}

	if err := tt.Click(locales.OpenInDocker()); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if a.router.Path() != dockerEnginePage || a.engine.view != dockerContainers || a.engine.containers.detail.id != webID {
		t.Fatalf("after Open in Docker: path=%q view=%d selected=%q", a.router.Path(), a.engine.view, a.engine.containers.detail.id)
	}
}

func TestPortsBindIPAndWarningPreservation(t *testing.T) {
	a := NewApp()
	a.Snapshot = &inventory.Snapshot{
		Tools: []inventory.ToolState{
			{Tool: "databases", Databases: &inventory.DatabaseState{
				Listeners: []inventory.DatabaseListener{
					{Port: "8080", Address: "127.0.0.1", Process: "docker-proxy", PID: "100"},
					{Port: "8080", Address: "127.0.0.2", Process: "node", PID: "200"},
				},
				Warnings: []string{"brew services", "lsof"},
			}},
			{Tool: "docker", Docker: &inventory.DockerState{
				Selected: "default",
				PortContainers: []inventory.DockerPortContainer{{
					ID:       "abcdef123456",
					Name:     "api",
					Status:   "running",
					Ports:    []string{"8080"},
					Bindings: []inventory.DockerPortBinding{{HostIP: "127.0.0.1", HostPort: "8080"}},
				}},
			}},
		},
	}
	rows := a.portRows()
	if len(rows) != 2 {
		t.Fatalf("expected 2 port rows, got %d", len(rows))
	}
	if ct, ok := a.portContainerFor(rows[0]); !ok || ct.Name != "api" {
		t.Fatalf("127.0.0.1 docker-proxy should match api, got %+v, %v", ct, ok)
	}
	if ct, ok := a.portContainerFor(rows[1]); ok {
		t.Fatalf("127.0.0.2 non-docker listener should not match api, got %+v", ct)
	}
	nativeListener := inventory.DatabaseListener{Port: "8080", Address: "127.0.0.1", Process: "postgres", PID: "250"}
	if ct, ok := a.portContainerFor(portRow{DatabaseListener: nativeListener, Addresses: []string{"127.0.0.1"}}); ok {
		t.Fatalf("native postgres on 127.0.0.1 should not match Docker container, got %+v", ct)
	}
	colimaSSHListener := inventory.DatabaseListener{Port: "8080", Address: "127.0.0.1", Process: "ssh", PID: "260", Path: "/usr/local/bin/ssh", Own: true}
	colimaSSH := portRow{DatabaseListener: colimaSSHListener, Addresses: []string{"127.0.0.1"}}
	if ct, ok := a.portContainerFor(colimaSSH); !ok || ct.Name != "api" {
		t.Fatalf("Colima ssh on container port should match api, got %+v, %v", ct, ok)
	}
	userSSHListener := inventory.DatabaseListener{Port: "9090", Address: "127.0.0.1", Process: "ssh", PID: "261", Path: "/usr/local/bin/ssh", Own: true}
	userSSH := portRow{DatabaseListener: userSSHListener, Addresses: []string{"127.0.0.1"}}
	if a.isPortDocker(userSSH) {
		t.Fatalf("standalone user ssh tunnel should not be classified as Docker")
	}
	if _, _, stoppable := a.portAbout(userSSH); !stoppable {
		t.Fatalf("standalone user ssh tunnel should remain stoppable")
	}

	a.applyPortsRefresh(detect.PortsSnapshot{
		Listeners: []inventory.DatabaseListener{{Port: "9000", Address: "127.0.0.1", Process: "vite", PID: "300"}},
	})
	st, _ := a.Snapshot.Tool("databases")
	if !slices.Contains(st.Databases.Warnings, "brew services") {
		t.Fatalf("service warning was wiped on ports refresh: %v", st.Databases.Warnings)
	}
	if slices.Contains(st.Databases.Warnings, "lsof") {
		t.Fatalf("stale listener warning remained after clean refresh: %v", st.Databases.Warnings)
	}
	dst, _ := a.Snapshot.Tool("docker")
	if len(dst.Docker.PortContainers) != 0 || !dst.Docker.PortContainersFresh {
		t.Fatalf("stale Docker port containers were not cleared when HasDocker=false: %+v", dst.Docker)
	}
}

func TestPortsDockerStopAndQuickFilters(t *testing.T) {
	webID := strings.Repeat("c", 64)
	a := NewApp()
	a.Home = home
	a.BuildPlan = func(build func(sysenv.Env, ops.Terminal) (ops.Plan, error), done func(ops.Plan, error)) {
		done(build(sysenv.Env{"HOME=" + t.TempDir()}, nil))
	}
	a.Snapshot = &inventory.Snapshot{Tools: []inventory.ToolState{
		{Tool: "databases", Databases: &inventory.DatabaseState{
			Listeners: []inventory.DatabaseListener{
				{Address: "127.0.0.1", Port: "5432", Process: "postgres", PID: "100", Own: true},
				{Address: "0.0.0.0", Port: "8080", Process: "com.docker.backend", PID: "700", Own: true},
			},
		}},
		{Tool: "docker",
			Installations: []inventory.Installation{{Tool: "docker", Path: "/usr/local/bin/docker", OnPath: 1}},
			Docker: &inventory.DockerState{
				Selected:       "default",
				Contexts:       []inventory.DockerContext{{Name: "default", Endpoint: "unix:///var/run/docker.sock", Local: true, Status: "available"}},
				PortContainers: []inventory.DockerPortContainer{{ID: webID, Name: "frontend-nginx", Image: "nginx:1.27", Status: "running", Ports: []string{"8080"}}},
			}},
	}}
	a.router.Push(portsPage)
	tt := ui.NewTester(a.View, 1280, 820)
	a.NotifyAll()
	tt.Advance(time.Second)
	// Switch to Docker quick filter tab.
	devTab, okDev := tt.Find(locales.PortsTabDevServers())
	if !okDev {
		t.Fatalf("missing Dev servers tab")
	}
	tt.ClickAt(ui.Point{X: devTab.X + devTab.W + 48, Y: devTab.Y + devTab.H/2})
	tt.Advance(time.Second)
	if tt.HasText("5432") || !tt.HasText(":8080") {
		t.Fatalf("Docker tab did not filter rows: %q", tt.Texts())
	}
	// Stop container directly from Ports row.
	if err := tt.Click(locales.DatabaseStopContainer()); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if a.op == nil || a.op.plan.DockerAction != ops.DockerStop {
		t.Fatalf("expected DockerStop plan from Ports, got %+v", a.op)
	}
}

func TestPortsStage4AutoRefreshFiltersAndInspector(t *testing.T) {
	a := NewApp()
	a.Home = home
	moduix := home + "/dev/moduix"
	apiProj := home + "/dev/api"
	a.Projects = []projects.Project{{Dir: moduix}, {Dir: apiProj}}

	started := time.Unix(1_000_000, 0).Add(-15 * time.Minute)
	run := &scriptRun{
		key:       scriptRunKey(moduix, "package.json", "dev"),
		dir:       moduix,
		script:    projects.Script{Name: "dev", Source: "package.json", Command: "rsbuild dev --port 3000"},
		pid:       4189,
		running:   true,
		startedAt: started,
		logs: logView{
			lines: []containerlog.LogLine{
				{At: started, Text: "Rsbuild v1.3.4 ready in 412 ms"},
				{At: started, Text: "Authorization: Bearer supersecretbearervalue12345"},
			},
		},
	}
	a.scriptRuns = []*scriptRun{run}

	fwd := &portForward{
		target:    ops.Forward{Context: "staging-n3", Namespace: "default", Kind: "service", Name: "api-svc", Local: 9090, Remote: 8080},
		startedAt: started,
		stop:      func() {},
		logs:      []string{"Forwarding from 127.0.0.1:9090 -> 8080", "API_KEY=ghp_1234567890abcdefghijklmnopqrstuv"},
	}
	a.forwards = []*portForward{fwd}

	a.Snapshot = &inventory.Snapshot{Tools: []inventory.ToolState{{Tool: "databases", Databases: &inventory.DatabaseState{
		Listeners: []inventory.DatabaseListener{
			{
				Address:       "127.0.0.1",
				Port:          "3000",
				Process:       "node",
				PID:           "4189",
				PPID:          "4102",
				ParentProcess: "pnpm",
				Path:          "/opt/homebrew/bin/node",
				Args:          []string{"node", "./node_modules/.bin/rsbuild", "dev", "--api-token=sk-1234567890abcdef1234567890"},
				Dirs:          []string{moduix},
				StartedAt:     started,
				CPUPercent:    1.4,
				MemoryBytes:   142 * 1024 * 1024,
				Own:           true,
			},
			{
				Address: "0.0.0.0",
				Port:    "8080",
				Process: "go",
				PID:     "5100",
				Path:    "/usr/local/go/bin/go",
				Dirs:    []string{apiProj},
				Own:     true,
			},
		},
	}}}}
	a.router.Push(portsPage)

	tt := ui.NewTester(a.View, 1280, 820)
	a.NotifyAll()
	tt.Advance(time.Second)

	// Auto-refresh badge and pause/resume toggle control NeedsLivePoll.
	if !a.NeedsLivePoll() {
		t.Fatal("expected NeedsLivePoll=true on ports page before pause")
	}
	hasTexts(t, tt, locales.PortsAutoRefresh())
	if err := tt.Click(locales.PortsPauseAuto()); err != nil {
		t.Fatalf("pause auto-refresh: %v", err)
	}
	tt.Advance(time.Second)
	if a.NeedsLivePoll() {
		t.Fatal("expected NeedsLivePoll=false while ports auto-refresh is paused")
	}
	hasTexts(t, tt, locales.PortsAutoPaused())
	if err := tt.Click(locales.PortsResumeAuto()); err != nil {
		t.Fatalf("resume auto-refresh: %v", err)
	}
	tt.Advance(time.Second)
	if !a.NeedsLivePoll() {
		t.Fatal("expected NeedsLivePoll=true after resume")
	}

	// Bind-scope filter: Network only hides localhost :3000 and k8s :9090, keeps :8080.
	a.portsBindFilter = 2
	a.NotifyAll()
	tt.Frame()
	if !tt.HasText(":8080") || tt.HasText(":3000") || tt.HasText(":9090") {
		t.Fatalf("network bind filter mismatch: %q", tt.Texts())
	}
	// Localhost only keeps :3000 and :9090, hides :8080 api.
	a.portsBindFilter = 1
	a.NotifyAll()
	tt.Frame()
	if !tt.HasText(":3000") || !tt.HasText(":9090") || tt.HasText(":8080 api") {
		t.Fatalf("localhost bind filter mismatch: %q", tt.Texts())
	}
	a.portsBindFilter = 0

	// Project filter narrows to moduix.
	a.portsProjectFilter = moduix
	a.NotifyAll()
	tt.Frame()
	if !tt.HasText(":3000") || tt.HasText(":8080 api") || tt.HasText(":9090") {
		t.Fatalf("project filter mismatch: %q", tt.Texts())
	}
	a.portsProjectFilter = ""
	a.NotifyAll()
	tt.Frame()

	// Click :3000 row to open Process Inspector with redacted argv + inline script logs.
	if err := tt.Click(":3000 moduix"); err != nil {
		t.Fatalf("select :3000 row: %v", err)
	}
	tt.Advance(time.Second)
	screenshot(t, tt, "ports-inspector")
	hasTexts(t, tt,
		strings.ToUpper(locales.PortsInspectorTitle()),
		locales.PortsSecretsHidden(),
		"pnpm (PID 4102)",
		locales.PortsInspectorLocalOnly(),
		strings.ToUpper(locales.PortsInspectorLogsLive()),
		"Rsbuild v1.3.4 ready in 412 ms",
	)
	joined := strings.Join(tt.Texts(), "\n")
	if strings.Contains(joined, "sk-1234567890abcdef1234567890") {
		t.Fatalf("raw API token leaked in Process Inspector cmdline")
	}
	if strings.Contains(joined, "supersecretbearervalue12345") {
		t.Fatalf("raw Bearer token leaked in inline script logs")
	}

	// Clear script logs from inspector.
	if err := tt.Click(locales.PortsInspectorLogsClear()); err != nil {
		t.Fatalf("clear script logs: %v", err)
	}
	tt.Advance(time.Second)
	hasTexts(t, tt, locales.PortsInspectorLogsEmpty())

	// Narrow layout stacks inspector cleanly.
	tt.Resize(1000, 680)
	tt.Advance(time.Second)
	hasTexts(t, tt, strings.ToUpper(locales.PortsInspectorTitle()))
	tt.Resize(1280, 820)
	tt.Advance(time.Second)

	// Switch selection to k8s port-forward and verify inline forward logs + redaction.
	if err := tt.Click(":9090 staging-n3 · api-svc"); err != nil {
		t.Fatalf("select :9090 forward row: %v", err)
	}
	tt.Advance(time.Second)
	hasTexts(t, tt,
		strings.ToUpper(locales.PortsInspectorForwardLogsLive()),
		"Forwarding from 127.0.0.1:9090 -> 8080",
	)
	if strings.Contains(strings.Join(tt.Texts(), "\n"), "ghp_1234567890abcdefghijklmnopqrstuv") {
		t.Fatalf("raw GitHub token leaked in port-forward logs")
	}

	// Close inspector -> returns to full table with CPU/RAM columns.
	if err := tt.Click(locales.PortsInspectorClose()); err != nil {
		t.Fatalf("close inspector: %v", err)
	}
	tt.Advance(time.Second)
	if a.portsSelectedKey != "" {
		t.Fatalf("expected empty portsSelectedKey after close, got %q", a.portsSelectedKey)
	}
	hasTexts(t, tt, "CPU", "RAM")
}

func TestPortsRefreshCoalescesPendingAndDemotesStoppedLocalDB(t *testing.T) {
	a := NewApp()
	a.Home = home
	a.Snapshot = &inventory.Snapshot{
		Tools: []inventory.ToolState{
			{
				Tool: "databases",
				Databases: &inventory.DatabaseState{
					Servers: []inventory.Database{
						{
							Kind:    "PostgreSQL",
							Name:    "PostgreSQL",
							Version: "17.2",
							Service: "postgresql@17",
							Path:    "/opt/homebrew/Cellar/postgresql@17/17.2/bin/postgres",
							Source:  "brew",
							Status:  "running",
							Ports:   []string{"5432"},
						},
					},
					Listeners: []inventory.DatabaseListener{
						{Address: "127.0.0.1", Port: "5432", Process: "postgres", PID: "812", Path: "/opt/homebrew/Cellar/postgresql@17/17.2/bin/postgres", Own: true},
					},
					// Historical service-manager warning must not block live listener demotion when lsof succeeds.
					Warnings: []string{"brew services"},
				},
			},
		},
	}

	var pending []func(detect.PortsSnapshot)
	a.RefreshPorts = func(done func(detect.PortsSnapshot)) {
		pending = append(pending, done)
	}

	// First refresh (periodic tick) starts; user stops the DB while it is in flight and calls RefreshPortsNow().
	a.RefreshPortsNow()
	a.RefreshPortsNow()
	a.RefreshPortsNow() // multiple calls coalesce into one follow-up refresh
	if len(pending) != 1 {
		t.Fatalf("concurrent RefreshPorts calls = %d, want 1", len(pending))
	}

	// First refresh finishes with pre-stop data -> immediately kicks off the coalesced follow-up refresh.
	pending[0](detect.PortsSnapshot{
		Listeners: []inventory.DatabaseListener{
			{Address: "127.0.0.1", Port: "5432", Process: "postgres", PID: "812", Path: "/opt/homebrew/Cellar/postgresql@17/17.2/bin/postgres", Own: true},
		},
	})
	if len(pending) != 2 {
		t.Fatalf("pending follow-up refresh not triggered: calls = %d, want 2", len(pending))
	}

	// Second refresh finishes after DB stopped (empty listeners, no probe warnings).
	pending[1](detect.PortsSnapshot{})
	if a.PortsRefreshing() {
		t.Fatal("PortsRefreshing stayed true after follow-up refresh finished")
	}
	if len(pending) != 2 {
		t.Fatalf("extra unexpected refresh started: calls = %d, want 2", len(pending))
	}

	servers := inventory.DatabaseServers(a.Snapshot)
	if len(servers) != 1 || servers[0].Status != "stopped" || len(servers[0].Ports) != 0 {
		t.Fatalf("postgres server after stop refresh = %+v, want stopped with no ports", servers)
	}

	// Tray popover must no longer show the stopped local PostgreSQL database.
	tt := ui.NewTester(func() {
		a.TrayPopoverView(func() TrayPopoverActions {
			return TrayPopoverActions{
				OnOpenHearth: func() {},
				OnOpenPorts:  func() {},
			}
		})
	}, trayPopoverWidth, 560)
	tt.Frame()
	if tt.HasText("PostgreSQL 17") || tt.HasText(":5432") {
		t.Fatalf("stopped local database still rendered in tray popover: %v", tt.Texts())
	}
}

func TestListenerURLFor(t *testing.T) {
	cases := []struct {
		name  string
		port  string
		addrs []string
		want  string
	}{
		{name: "empty", port: "3000", addrs: nil, want: "http://localhost:3000"},
		{name: "wildcard_star", port: "3000", addrs: []string{"*"}, want: "http://localhost:3000"},
		{name: "wildcard_v4", port: "8080", addrs: []string{"0.0.0.0"}, want: "http://localhost:8080"},
		{name: "wildcard_v6", port: "3333", addrs: []string{"[::]"}, want: "http://localhost:3333"},
		{name: "ipv4_loopback_only", port: "8000", addrs: []string{"127.0.0.1"}, want: "http://127.0.0.1:8000"},
		{name: "dual_stack_loopback", port: "5173", addrs: []string{"127.0.0.1", "[::1]"}, want: "http://localhost:5173"},
		{name: "ipv6_loopback_only", port: "5173", addrs: []string{"[::1]"}, want: "http://localhost:5173"},
		{name: "specific_ipv4", port: "8000", addrs: []string{"127.0.0.2"}, want: "http://127.0.0.2:8000"},
		{name: "https_8443", port: "8443", addrs: []string{"127.0.0.1"}, want: "https://127.0.0.1:8443"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := listenerURLFor(tc.port, tc.addrs); got != tc.want {
				t.Fatalf("listenerURLFor(%q, %v) = %q, want %q", tc.port, tc.addrs, got, tc.want)
			}
		})
	}
}

func TestTrayPopoverGroupsLaravelGoRustAdonisDevServers(t *testing.T) {
	a := NewApp()
	a.Projects = []projects.Project{
		{Dir: "/work/laravel-app", Files: []string{"artisan", "composer.json"}},
		{Dir: "/work/go-app", Files: []string{"go.mod"}},
		{Dir: "/work/rust-app", Files: []string{"Cargo.toml"}},
		{Dir: "/work/adonis-app", Files: []string{"package.json"}},
	}
	a.Snapshot = &inventory.Snapshot{
		Tools: []inventory.ToolState{
			{
				Tool: "databases",
				Databases: &inventory.DatabaseState{
					Listeners: []inventory.DatabaseListener{
						// Laravel + companion Vite under same runner.
						{
							Address: "127.0.0.1", Port: "5173", Process: "node", PID: "7010",
							RunnerPID: "7000", RunnerGroupLeader: true,
							Path: "/opt/homebrew/bin/node",
							Args: []string{"node", "/work/laravel-app/node_modules/.bin/vite"},
							Dirs: []string{"/work/laravel-app"}, Own: true,
						},
						{
							Address: "127.0.0.1", Port: "8000", Process: "php", PID: "7020",
							RunnerPID: "7000", RunnerGroupLeader: true,
							Path: "/opt/homebrew/bin/php",
							Args: []string{"/opt/homebrew/bin/php", "-S", "127.0.0.1:8000", "/work/laravel-app/vendor/laravel/framework/src/Illuminate/Foundation/resources/server.php"},
							Dirs: []string{"/work/laravel-app"}, Own: true,
						},
						// Compiled Go binary in project dir + companion Vite under same runner.
						{
							Address: "127.0.0.1", Port: "5174", Process: "node", PID: "8010",
							RunnerPID: "8000", RunnerGroupLeader: true,
							Path: "/opt/homebrew/bin/node",
							Args: []string{"node", "/work/go-app/node_modules/.bin/vite", "--port", "5174"},
							Dirs: []string{"/work/go-app"}, Own: true,
						},
						{
							Address: "127.0.0.1", Port: "8080", Process: "main", PID: "8020",
							RunnerPID: "8000", RunnerGroupLeader: true,
							Path: "/work/go-app/tmp/main",
							Dirs: []string{"/work/go-app"}, Own: true,
						},
						// Compiled Rust binary with an unrequested 5-digit ephemeral socket.
						{
							Address: "127.0.0.1", Port: "54321", Process: "rust-api", PID: "9010",
							Path: "/work/rust-app/target/debug/rust-api",
							Dirs: []string{"/work/rust-app"}, Own: true,
						},
						{
							Address: "127.0.0.1", Port: "8081", Process: "rust-api", PID: "9010",
							Path: "/work/rust-app/target/debug/rust-api",
							Dirs: []string{"/work/rust-app"}, Own: true,
						},
						// AdonisJS with HMR port :24678 and unrequested 5-digit ephemeral socket.
						{
							Address: "*", Port: "24678", Process: "node", PID: "9510",
							Path: "/opt/homebrew/bin/node",
							Args: []string{"node", "ace", "serve", "--hmr"},
							Dirs: []string{"/work/adonis-app"}, Own: true,
						},
						{
							Address: "127.0.0.1", Port: "56123", Process: "node", PID: "9510",
							Path: "/opt/homebrew/bin/node",
							Args: []string{"node", "ace", "serve", "--hmr"},
							Dirs: []string{"/work/adonis-app"}, Own: true,
						},
						{
							Address: "*", Port: "3333", Process: "node", PID: "9510",
							Path: "/opt/homebrew/bin/node",
							Args: []string{"node", "ace", "serve", "--hmr"},
							Dirs: []string{"/work/adonis-app"}, Own: true,
						},
					},
				},
			},
		},
	}

	var stopped []inventory.DatabaseListener
	items := a.collectPopoverServices(Palette{}, TrayPopoverActions{
		OnStopProcess: func(l inventory.DatabaseListener) { stopped = append(stopped, l) },
	})
	if len(items) != 4 {
		t.Fatalf("expected 4 grouped dev servers, got %d: %+v", len(items), items)
	}

	byTitle := map[string]popoverServiceItem{}
	for _, it := range items {
		byTitle[it.title] = it
	}

	want := []struct {
		title string
		port  string
		tag   string
		url   string
		extra int
	}{
		{title: "laravel-app", port: "8000", tag: "Laravel", url: "http://127.0.0.1:8000", extra: 1},
		{title: "go-app", port: "8080", tag: "Go", url: "http://127.0.0.1:8080", extra: 1},
		{title: "rust-app", port: "8081", tag: "Rust", url: "http://127.0.0.1:8081", extra: 1},
		{title: "adonis-app", port: "3333", tag: "AdonisJS", url: "http://localhost:3333", extra: 2},
	}
	for _, w := range want {
		got, ok := byTitle[w.title]
		if !ok {
			t.Fatalf("missing item %q in %+v", w.title, items)
		}
		if got.port != w.port || got.tag != w.tag || got.openURL != w.url || len(got.extraPorts) != w.extra {
			t.Errorf("%s: got port=%q tag=%q url=%q extra=%v, want port=%q tag=%q url=%q len(extra)=%d",
				w.title, got.port, got.tag, got.openURL, got.extraPorts, w.port, w.tag, w.url, w.extra)
		}
	}

	// Stopping Laravel passes RunnerPID=7000 so both php and vite terminate cleanly.
	byTitle["laravel-app"].onStop()
	if len(stopped) != 1 || stopped[0].RunnerPID != "7000" || !stopped[0].RunnerGroupLeader {
		t.Fatalf("laravel stop listener = %+v, want RunnerPID=7000 RunnerGroupLeader=true", stopped)
	}

	// summarizeScriptListeners also prefers Laravel :8000 (127.0.0.1) over Vite :5173.
	allRows := a.portRows()
	var laravelRows []portRow
	for _, r := range allRows {
		if r.Project == "/work/laravel-app" {
			laravelRows = append(laravelRows, r)
		}
	}
	sum := a.summarizeScriptListeners(laravelRows)
	if sum.firstPort != "8000" || sum.firstHTTPPort != "8000" || listenerURLFor(sum.firstHTTPPort, sum.firstHTTPAddrs) != "http://127.0.0.1:8000" {
		t.Fatalf("summarizeScriptListeners(laravel+vite) = %+v", sum)
	}
}

func TestTrayPopoverModernFrameworksFixtures(t *testing.T) {
	a := NewApp()
	a.Projects = []projects.Project{
		{Dir: "/work/demo-laravel-php", Framework: "Laravel"},
		{Dir: "/work/demo-laravel-rust", Framework: "Laravel"},
		{Dir: "/work/demo-laravel-go", Framework: "Laravel"},
		{Dir: "/work/demo-tanstack", Framework: "TanStack Start"},
		{Dir: "/work/demo-sveltekit", Framework: "SvelteKit"},
		{Dir: "/work/demo-nuxt", Framework: "Nuxt"},
		{Dir: "/work/demo-astro", Framework: "Astro"},
		{Dir: "/work/demo-hono", Framework: "Hono"},
		{Dir: "/work/demo-next", Framework: "Next.js"},
		{Dir: "/work/demo-rsbuild", Framework: "Rsbuild"},
	}
	a.Snapshot = &inventory.Snapshot{
		Tools: []inventory.ToolState{
			{
				Tool: "databases",
				Databases: &inventory.DatabaseState{
					Listeners: []inventory.DatabaseListener{
						// Laravel PHP 13: php -S runs in public/, vp dev runs in root, both under composer + @laravel/multiplex.
						{
							Address: "[::1]", Port: "5173", Process: "node", PID: "50180", PGID: "50170",
							RunnerPID: "50100", RunnerGroupPID: "50130",
							Path: "/opt/homebrew/bin/node",
							Args: []string{"node", "/work/demo-laravel-php/node_modules/vite-plus/bin/vp", "dev"},
							Dirs: []string{"/work/demo-laravel-php"}, Own: true,
						},
						{
							Address: "127.0.0.1", Port: "8000", Process: "php", PID: "50150", PGID: "50140",
							RunnerPID: "50100", RunnerGroupPID: "50130",
							Path: "/opt/homebrew/bin/php",
							Args: []string{"php", "-S", "127.0.0.1:8000", "/work/demo-laravel-php/vendor/laravel/framework/src/Illuminate/Foundation/resources/server.php"},
							Dirs: []string{"/work/demo-laravel-php/public"}, Own: true,
						},
						// Laravel Rust: target/debug binary on :8001 + vp dev on :5174 under laravel dev.
						{
							Address: "[::1]", Port: "5174", Process: "node", PID: "51020",
							RunnerPID: "51000", RunnerGroupLeader: true,
							Path: "/opt/homebrew/bin/node",
							Args: []string{"node", "/work/demo-laravel-rust/node_modules/vite-plus/bin/vp", "dev", "--port", "5174"},
							Dirs: []string{"/work/demo-laravel-rust"}, Own: true,
						},
						{
							Address: "127.0.0.1", Port: "8001", Process: "demo-laravel-rust", PID: "51010",
							RunnerPID: "51000", RunnerGroupLeader: true,
							Path: "/work/demo-laravel-rust/target/debug/demo-laravel-rust",
							Dirs: []string{"/work/demo-laravel-rust"}, Own: true,
						},
						// Laravel Go: air binary in storage/framework/air + vp dev on :5175.
						{
							Address: "[::1]", Port: "5175", Process: "node", PID: "52020",
							RunnerPID: "52000", RunnerGroupLeader: true,
							Path: "/opt/homebrew/bin/node",
							Args: []string{"node", "/work/demo-laravel-go/node_modules/vite-plus/bin/vp", "dev", "--port", "5175"},
							Dirs: []string{"/work/demo-laravel-go"}, Own: true,
						},
						{
							Address: "127.0.0.1", Port: "8002", Process: "server", PID: "52010",
							RunnerPID: "52000", RunnerGroupLeader: true,
							Path: "/work/demo-laravel-go/storage/framework/air/server",
							Dirs: []string{"/work/demo-laravel-go"}, Own: true,
						},
						// TanStack Start: single node PID listens on :5176 AND devtools event bus :4206.
						{
							Address: "[::1]", Port: "4206", Process: "node", PID: "53010",
							RunnerPID: "53000", RunnerGroupPID: "53005",
							Path: "/opt/homebrew/bin/node",
							Args: []string{"node", "/work/demo-tanstack/node_modules/vite/bin/vite.js", "dev", "--port", "5176"},
							Dirs: []string{"/work/demo-tanstack"}, Own: true,
						},
						{
							Address: "[::1]", Port: "5176", Process: "node", PID: "53010",
							RunnerPID: "53000", RunnerGroupPID: "53005",
							Path: "/opt/homebrew/bin/node",
							Args: []string{"node", "/work/demo-tanstack/node_modules/vite/bin/vite.js", "dev", "--port", "5176"},
							Dirs: []string{"/work/demo-tanstack"}, Own: true,
						},
						// SvelteKit: runs via vite dev, enriched from Project.Framework.
						{
							Address: "[::1]", Port: "5177", Process: "node", PID: "54010",
							Path: "/opt/homebrew/bin/node",
							Args: []string{"node", "/work/demo-sveltekit/node_modules/vite/bin/vite.js", "dev", "--port", "5177"},
							Dirs: []string{"/work/demo-sveltekit"}, Own: true,
						},
						// Nuxt 4 under pnpm: resolved nuxt/bin/nuxt.mjs.
						{
							Address: "[::1]", Port: "3001", Process: "node", PID: "55010",
							Path: "/opt/homebrew/bin/node",
							Args: []string{"node", "/work/demo-nuxt/node_modules/.pnpm/nuxt@4.7.0/node_modules/nuxt/bin/nuxt.mjs", "dev"},
							Dirs: []string{"/work/demo-nuxt"}, Own: true,
						},
						// Astro 7 under pnpm: resolved astro/bin/astro.mjs.
						{
							Address: "[::1]", Port: "4321", Process: "node", PID: "56010",
							Path: "/opt/homebrew/bin/node",
							Args: []string{"node", "/work/demo-astro/node_modules/.pnpm/astro@7.4.0/node_modules/astro/bin/astro.mjs", "dev"},
							Dirs: []string{"/work/demo-astro"}, Own: true,
						},
						// Hono under tsx watch: plain node process enriched from Project.Framework.
						{
							Address: "*", Port: "3002", Process: "node", PID: "57010",
							RunnerPID: "57000", RunnerGroupPID: "57005",
							Path: "/opt/homebrew/bin/node",
							Args: []string{"node", "src/index.ts"},
							Dirs: []string{"/work/demo-hono"}, Own: true,
						},
						// Next.js 16.
						{
							Address: "*", Port: "3000", Process: "node", PID: "58010",
							Path: "/opt/homebrew/bin/node",
							Args: []string{"next-server", "(v16.5.0)"},
							Dirs: []string{"/work/demo-next"}, Own: true,
						},
						// Rsbuild 2 under pnpm on Linux (comm renamed to node-MainThread, IPv6 loopback).
						{
							Address: "[::1]", Port: "3003", Process: "node-MainThread", PID: "59010",
							RunnerPID: "59000",
							Path:      "/home/dev/.local/share/mise/installs/node/22/bin/node",
							Args:      []string{"node", "/work/demo-rsbuild/node_modules/.bin/../.pnpm/@rsbuild+core@2.3.8/node_modules/@rsbuild/core/bin/rsbuild.js"},
							Dirs:      []string{"/work/demo-rsbuild"}, Own: true,
						},
					},
				},
			},
		},
	}

	var stopped []inventory.DatabaseListener
	items := a.collectPopoverServices(Palette{}, TrayPopoverActions{
		OnStopProcess: func(l inventory.DatabaseListener) { stopped = append(stopped, l) },
	})
	if len(items) != 10 {
		t.Fatalf("expected 10 grouped dev servers, got %d: %+v", len(items), items)
	}
	byTitle := map[string]popoverServiceItem{}
	for _, it := range items {
		byTitle[it.title] = it
	}
	want := []struct {
		title string
		port  string
		tag   string
		url   string
		extra int
	}{
		{title: "demo-laravel-php", port: "8000", tag: "Laravel", url: "http://127.0.0.1:8000", extra: 1},
		{title: "demo-laravel-rust", port: "8001", tag: "Laravel", url: "http://127.0.0.1:8001", extra: 1},
		{title: "demo-laravel-go", port: "8002", tag: "Laravel", url: "http://127.0.0.1:8002", extra: 1},
		{title: "demo-tanstack", port: "5176", tag: "TanStack Start", url: "http://localhost:5176", extra: 1},
		{title: "demo-sveltekit", port: "5177", tag: "SvelteKit", url: "http://localhost:5177", extra: 0},
		{title: "demo-nuxt", port: "3001", tag: "Nuxt", url: "http://localhost:3001", extra: 0},
		{title: "demo-astro", port: "4321", tag: "Astro", url: "http://localhost:4321", extra: 0},
		{title: "demo-hono", port: "3002", tag: "Hono", url: "http://localhost:3002", extra: 0},
		{title: "demo-next", port: "3000", tag: "Next.js", url: "http://localhost:3000", extra: 0},
		{title: "demo-rsbuild", port: "3003", tag: "Rsbuild", url: "http://localhost:3003", extra: 0},
	}
	for _, w := range want {
		got, ok := byTitle[w.title]
		if !ok {
			t.Fatalf("missing item %q", w.title)
		}
		if got.port != w.port || got.tag != w.tag || got.openURL != w.url || len(got.extraPorts) != w.extra {
			t.Errorf("%s: got port=%q tag=%q url=%q extra=%v, want port=%q tag=%q url=%q len(extra)=%d",
				w.title, got.port, got.tag, got.openURL, got.extraPorts, w.port, w.tag, w.url, w.extra)
		}
	}

	// Stopping Laravel PHP preserves RunnerPID (composer) and RunnerGroupPID (@laravel/multiplex).
	byTitle["demo-laravel-php"].onStop()
	if len(stopped) != 1 || stopped[0].RunnerPID != "50100" || stopped[0].RunnerGroupPID != "50130" {
		t.Fatalf("laravel php stop = %+v, want RunnerPID=50100 RunnerGroupPID=50130", stopped)
	}
}

func TestProjectLiveBadgeAndUntrackedPopoverTitles(t *testing.T) {
	a := NewApp()
	a.Home = "/Users/dev"
	a.Projects = []projects.Project{
		{Dir: "/work/demo-laravel", Framework: "Laravel"},
	}
	a.Snapshot = &inventory.Snapshot{
		Tools: []inventory.ToolState{
			{
				Tool: "databases",
				Databases: &inventory.DatabaseState{
					Listeners: []inventory.DatabaseListener{
						// Tracked Laravel project: companion Vite :5173 + primary PHP :8000.
						{
							Address: "::1", Port: "5173", Process: "node", PID: "7010",
							Path: "/opt/homebrew/bin/node",
							Args: []string{"node", "/work/demo-laravel/node_modules/.bin/vite"},
							Dirs: []string{"/work/demo-laravel"}, Own: true,
						},
						{
							Address: "127.0.0.1", Port: "8000", Process: "php", PID: "7020",
							Path: "/opt/homebrew/bin/php",
							Args: []string{"php", "-S", "127.0.0.1:8000", "vendor/laravel/framework/src/Illuminate/Foundation/resources/server.php"},
							Dirs: []string{"/work/demo-laravel/public"}, Own: true,
						},
						// Untracked external Laravel server running from /public.
						{
							Address: "127.0.0.1", Port: "8005", Process: "php", PID: "7030",
							Path: "/opt/homebrew/bin/php",
							Args: []string{"php", "-S", "127.0.0.1:8005", "vendor/laravel/framework/src/Illuminate/Foundation/resources/server.php"},
							Dirs: []string{"/Users/dev/scratch/shop-api/public"}, Own: true,
						},
						// Untracked external Vite server running from a folder.
						{
							Address: "::1", Port: "5179", Process: "node", PID: "7040",
							Path: "/opt/homebrew/bin/node",
							Args: []string{"node", "/Users/dev/scratch/landing/node_modules/.bin/vite"},
							Dirs: []string{"/Users/dev/scratch/landing"}, Own: true,
						},
					},
				},
			},
		},
	}

	running, label := a.projectLiveBadge(a.Projects[0])
	if !running || label != ":8000" {
		t.Fatalf("projectLiveBadge(laravel+vite) = (%v, %q), want (true, \":8000\")", running, label)
	}

	items := a.collectPopoverServices(Palette{}, TrayPopoverActions{})
	byPort := map[string]popoverServiceItem{}
	for _, it := range items {
		byPort[it.port] = it
	}
	if got := byPort["8005"].title; got != "shop-api" {
		t.Errorf("untracked Laravel /public title = %q, want %q", got, "shop-api")
	}
	if got := byPort["5179"].title; got != "landing" {
		t.Errorf("untracked Vite Dirs title = %q, want %q", got, "landing")
	}
	if got := devServerDirTitle([]string{`/Users/dev/code/win-vite/node_modules/vite/bin/vite.js`}, "/Users/dev"); got != "win-vite" {
		t.Errorf("devServerDirTitle(node_modules) = %q, want %q", got, "win-vite")
	}
	if got := devServerDirTitle([]string{"/Users/dev"}, "/Users/dev"); got != "" {
		t.Errorf("devServerDirTitle(home) = %q, want empty", got)
	}
	if got := devServerDirTitle([]string{"/tmp"}, "/Users/dev"); got != "" {
		t.Errorf("devServerDirTitle(/tmp) = %q, want empty", got)
	}
}

func TestExternalDevServerRestart(t *testing.T) {
	a := NewApp()
	a.Home = "/Users/dev"
	var started []ops.ScriptSpec
	a.RunScript = func(spec ops.ScriptSpec, onPID func(int), _ func([]containerlog.LogLine), _ func(error)) func() {
		started = append(started, spec)
		if onPID != nil {
			onPID(99001)
		}
		return func() {}
	}
	var lastOnState func(ops.State)
	a.RunPlan = func(_ ops.Plan, onState func(ops.State)) func() {
		lastOnState = onState
		return func() {}
	}
	a.Projects = []projects.Project{
		{
			Dir:       "/work/moduix",
			Framework: "TanStack Start",
			Scripts: []projects.Script{
				{Name: "dev", Source: "package.json", Argv: []string{"pnpm", "run", "dev"}, Dev: true},
				{Name: "preview", Source: "package.json", Argv: []string{"pnpm", "run", "preview"}, Dev: true},
				{Name: "build", Source: "package.json", Argv: []string{"pnpm", "run", "build"}},
			},
		},
		{
			Dir: "/work/lib-only",
			Scripts: []projects.Script{
				{Name: "build", Source: "package.json", Argv: []string{"pnpm", "run", "build"}},
				{Name: "shell", Source: "Makefile", Argv: []string{"make", "shell"}, Dev: true, Interactive: true},
			},
		},
	}
	a.Snapshot = &inventory.Snapshot{
		Tools: []inventory.ToolState{
			{
				Tool: "databases",
				Databases: &inventory.DatabaseState{
					Listeners: []inventory.DatabaseListener{
						// External dev server of tracked project with dev script.
						{
							Address: "127.0.0.1", Port: "3100", Process: "node", PID: "8100",
							RunnerPID: "8090", RunnerGroupPID: "8090",
							Path: "/opt/homebrew/bin/node",
							Args: []string{"node", "/work/moduix/node_modules/.bin/vite", "--port", "3100"},
							Dirs: []string{"/work/moduix"}, Own: true,
						},
						// External preview server of tracked project -> should pick "preview" script.
						{
							Address: "127.0.0.1", Port: "4173", Process: "node", PID: "8200",
							Path: "/opt/homebrew/bin/node",
							Args: []string{"node", "/work/moduix/node_modules/.bin/vite", "preview"},
							Dirs: []string{"/work/moduix"}, Own: true,
						},
						// Tracked project with no non-interactive dev script -> no Restart.
						{
							Address: "127.0.0.1", Port: "5178", Process: "node", PID: "8300",
							Path: "/opt/homebrew/bin/node",
							Args: []string{"node", "/work/lib-only/node_modules/.bin/vite"},
							Dirs: []string{"/work/lib-only"}, Own: true,
						},
						// Untracked external dev server -> no Restart.
						{
							Address: "127.0.0.1", Port: "5179", Process: "node", PID: "8400",
							Path: "/opt/homebrew/bin/node",
							Args: []string{"node", "/Users/dev/scratch/other/node_modules/.bin/vite"},
							Dirs: []string{"/Users/dev/scratch/other"}, Own: true,
						},
					},
				},
			},
		},
	}

	type restartCall struct {
		l   inventory.DatabaseListener
		dir string
		sc  projects.Script
	}
	var calls []restartCall
	items := a.collectPopoverServices(Palette{}, TrayPopoverActions{
		OnStopProcess: func(inventory.DatabaseListener) {},
		OnRestartProcess: func(l inventory.DatabaseListener, dir string, sc projects.Script) {
			calls = append(calls, restartCall{l: l, dir: dir, sc: sc})
		},
	})
	byPort := map[string]popoverServiceItem{}
	for _, it := range items {
		byPort[it.port] = it
	}
	if byPort["3100"].onRestart == nil {
		t.Fatalf("expected Restart action for tracked external dev server :3100")
	}
	if byPort["4173"].onRestart == nil {
		t.Fatalf("expected Restart action for tracked external preview server :4173")
	}
	if byPort["5178"].onRestart != nil {
		t.Errorf("expected no Restart for tracked project without non-interactive dev script")
	}
	if byPort["5179"].onRestart != nil {
		t.Errorf("expected no Restart for untracked external dev server")
	}

	byPort["3100"].onRestart()
	byPort["4173"].onRestart()
	if len(calls) != 2 {
		t.Fatalf("expected 2 restart calls, got %d", len(calls))
	}
	if calls[0].dir != "/work/moduix" || calls[0].sc.Name != "dev" || calls[0].l.RunnerPID != "8090" {
		t.Errorf("call[0] = %+v, want dir=/work/moduix script=dev RunnerPID=8090", calls[0])
	}
	if calls[1].dir != "/work/moduix" || calls[1].sc.Name != "preview" {
		t.Errorf("call[1] = %+v, want dir=/work/moduix script=preview", calls[1])
	}

	// Failed stop must NOT launch the replacement dev script.
	afterCalls := 0
	if needsWin := a.RestartProcessFromTray(calls[0].l, calls[0].dir, calls[0].sc, func() { afterCalls++ }); needsWin {
		t.Fatalf("expected direct stop+restart without modal")
	}
	lastOnState(ops.State{Phase: ops.Failed})
	if len(started) != 0 || afterCalls != 0 {
		t.Fatalf("failed stop should not start script: started=%d after=%d", len(started), afterCalls)
	}

	// Successful stop launches the dev script under Hearth and invokes after.
	a.op = nil
	if needsWin := a.RestartProcessFromTray(calls[0].l, calls[0].dir, calls[0].sc, func() { afterCalls++ }); needsWin {
		t.Fatalf("expected direct stop+restart without modal")
	}
	lastOnState(ops.State{Phase: ops.Succeeded})
	if len(started) != 1 || started[0].Dir != "/work/moduix" || started[0].Name != "dev" || afterCalls != 1 {
		t.Fatalf("succeeded stop should launch managed dev script: started=%+v after=%d", started, afterCalls)
	}
}

func TestCompanionViteSuppressedWhileBackendCompiles(t *testing.T) {
	laravelProj := projects.Project{Dir: "/work/laravel-go", Framework: "Laravel"}
	adonisProj := projects.Project{Dir: "/work/adonis-app", Framework: "AdonisJS"}
	svelteProj := projects.Project{Dir: "/work/svelte-app", Framework: "SvelteKit"}
	viteProj := projects.Project{Dir: "/work/vite-app", Framework: "Vite"}

	viteListener := func(dir, pid, runnerPID string) inventory.DatabaseListener {
		return inventory.DatabaseListener{
			Address: "127.0.0.1", Port: "5173", Process: "node", PID: pid,
			RunnerPID: runnerPID, RunnerGroupLeader: true,
			Path: "/opt/homebrew/bin/node",
			Args: []string{"node", dir + "/node_modules/vite-plus/bin/vp", "dev"},
			Dirs: []string{dir}, Own: true,
		}
	}

	t.Run("laravel_go_only_vite_listening_hides_open_url", func(t *testing.T) {
		a := NewApp()
		a.Projects = []projects.Project{laravelProj}
		a.scriptRuns = []*scriptRun{{
			key:     scriptRunKey(laravelProj.Dir, "package.json", "dev"),
			dir:     laravelProj.Dir,
			script:  projects.Script{Name: "dev", Source: "package.json", Dev: true},
			running: true,
			pid:     60000,
		}}
		a.Snapshot = &inventory.Snapshot{
			Tools: []inventory.ToolState{{
				Tool: "databases",
				Databases: &inventory.DatabaseState{
					Listeners: []inventory.DatabaseListener{
						viteListener(laravelProj.Dir, "60010", "60000"),
					},
				},
			}},
		}

		allRows := a.portRows()
		sum := a.summarizeScriptListeners(a.scriptListeners(a.scriptRuns[0], allRows))
		if sum.firstPort != "5173" || !sum.suppressedCompanion || sum.firstHTTPPort != "" {
			t.Fatalf("summarizeScriptListeners(only vite) = %+v, want suppressedCompanion=true firstHTTPPort=\"\"", sum)
		}
		if !slices.Equal(sum.ports, []string{":5173"}) {
			t.Fatalf("ports = %v, want [:5173]", sum.ports)
		}

		items := a.collectPopoverServices(Palette{}, TrayPopoverActions{})
		if len(items) != 1 || items[0].openURL != "" {
			t.Fatalf("tray item = %+v, want empty openURL while backend compiles", items)
		}

		running, badge := a.projectLiveBadge(laravelProj)
		if !running || badge != locales.ProjectRunningBadge() {
			t.Fatalf("projectLiveBadge = (%v, %q), want (true, %q)", running, badge, locales.ProjectRunningBadge())
		}

		if port, _ := a.resolveScriptPort(laravelProj.Dir, "", allRows); port != 0 {
			t.Fatalf("resolveScriptPort = %d, want 0 while only companion Vite is up", port)
		}
		if a.portHTTPOpenable(laravelProj.Dir, "5173", a.classifyPortRow(allRows[0])) {
			t.Fatal("portHTTPOpenable should be false for Laravel companion Vite")
		}
	})

	t.Run("laravel_go_backend_bound_wins_and_orders_ports_primary_first", func(t *testing.T) {
		a := NewApp()
		a.Projects = []projects.Project{laravelProj}
		a.scriptRuns = []*scriptRun{{
			key:     scriptRunKey(laravelProj.Dir, "package.json", "dev"),
			dir:     laravelProj.Dir,
			script:  projects.Script{Name: "dev", Source: "package.json", Dev: true},
			running: true,
			pid:     60000,
		}}
		a.Snapshot = &inventory.Snapshot{
			Tools: []inventory.ToolState{{
				Tool: "databases",
				Databases: &inventory.DatabaseState{
					Listeners: []inventory.DatabaseListener{
						viteListener(laravelProj.Dir, "60010", "60000"),
						{
							Address: "127.0.0.1", Port: "8000", Process: "main", PID: "60020",
							RunnerPID: "60000", RunnerGroupLeader: true,
							Path: laravelProj.Dir + "/storage/framework/air/main",
							Dirs: []string{laravelProj.Dir}, Own: true,
						},
					},
				},
			}},
		}

		allRows := a.portRows()
		sum := a.summarizeScriptListeners(a.scriptListeners(a.scriptRuns[0], allRows))
		if sum.firstPort != "8000" || sum.firstHTTPPort != "8000" || sum.suppressedCompanion {
			t.Fatalf("summarizeScriptListeners(backend+vite) = %+v, want :8000 primary openable", sum)
		}
		if !slices.Equal(sum.ports, []string{":8000", ":5173"}) {
			t.Fatalf("ports = %v, want [:8000 :5173] (primary first)", sum.ports)
		}

		items := a.collectPopoverServices(Palette{}, TrayPopoverActions{})
		if len(items) != 1 || items[0].openURL != "http://127.0.0.1:8000" {
			t.Fatalf("tray item = %+v, want openURL http://127.0.0.1:8000", items)
		}

		running, badge := a.projectLiveBadge(laravelProj)
		if !running || badge != ":8000" {
			t.Fatalf("projectLiveBadge = (%v, %q), want (true, \":8000\")", running, badge)
		}

		if port, _ := a.resolveScriptPort(laravelProj.Dir, "", allRows); port != 8000 {
			t.Fatalf("resolveScriptPort = %d, want 8000", port)
		}
	})

	t.Run("adonisjs_external_only_vite_suppressed_and_sveltekit_vite_openable", func(t *testing.T) {
		a := NewApp()
		a.Projects = []projects.Project{adonisProj, svelteProj, viteProj}
		a.Snapshot = &inventory.Snapshot{
			Tools: []inventory.ToolState{{
				Tool: "databases",
				Databases: &inventory.DatabaseState{
					Listeners: []inventory.DatabaseListener{
						viteListener(adonisProj.Dir, "61010", "61000"),
						{
							Address: "127.0.0.1", Port: "5174", Process: "node", PID: "62010",
							Path: "/opt/homebrew/bin/node",
							Args: []string{"node", svelteProj.Dir + "/node_modules/.bin/vite", "--port", "5174"},
							Dirs: []string{svelteProj.Dir}, Own: true,
						},
						{
							Address: "127.0.0.1", Port: "5175", Process: "node", PID: "63010",
							Path: "/opt/homebrew/bin/node",
							Args: []string{"node", viteProj.Dir + "/node_modules/.bin/vite", "--port", "5175"},
							Dirs: []string{viteProj.Dir}, Own: true,
						},
					},
				},
			}},
		}

		items := a.collectPopoverServices(Palette{}, TrayPopoverActions{})
		byTitle := map[string]popoverServiceItem{}
		for _, it := range items {
			byTitle[it.title] = it
		}
		if byTitle["adonis-app"].openURL != "" {
			t.Fatalf("adonis-app companion Vite openURL = %q, want empty", byTitle["adonis-app"].openURL)
		}
		if byTitle["svelte-app"].openURL != "http://127.0.0.1:5174" {
			t.Fatalf("svelte-app openURL = %q, want http://127.0.0.1:5174", byTitle["svelte-app"].openURL)
		}
		if byTitle["vite-app"].openURL != "http://127.0.0.1:5175" {
			t.Fatalf("vite-app openURL = %q, want http://127.0.0.1:5175", byTitle["vite-app"].openURL)
		}
	})
}
