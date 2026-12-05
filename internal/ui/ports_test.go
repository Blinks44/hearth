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
	tt.SetSize(1000, 680)
	tt.Advance(time.Second)
	screenshot(t, tt, "ports-1000")
	tt.SetSize(1280, 820)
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
	if menu := tt.Menu(); !slices.Equal(menu, []string{"Open in browser", "Open project", "Copy localhost:3000", "-", "Stop…"}) {
		t.Fatalf("menu %q", menu)
	}
	if err := tt.ChooseMenuItem("Stop…"); err != nil {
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
	tt.Advance(time.Second)
	// Switch to Docker quick filter tab.
	devTab, okDev := tt.Find(locales.PortsTabDevServers())
	if !okDev {
		t.Fatalf("missing Dev servers tab")
	}
	tt.ClickAt(devTab.X+devTab.W+48, devTab.Y+devTab.H/2)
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

	started := time.Now().Add(-15 * time.Minute)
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
	tt.Frame()
	if !tt.HasText(":8080") || tt.HasText(":3000") || tt.HasText(":9090") {
		t.Fatalf("network bind filter mismatch: %q", tt.Texts())
	}
	// Localhost only keeps :3000 and :9090, hides :8080 api.
	a.portsBindFilter = 1
	tt.Frame()
	if !tt.HasText(":3000") || !tt.HasText(":9090") || tt.HasText(":8080 api") {
		t.Fatalf("localhost bind filter mismatch: %q", tt.Texts())
	}
	a.portsBindFilter = 0

	// Project filter narrows to moduix.
	a.portsProjectFilter = moduix
	tt.Frame()
	if !tt.HasText(":3000") || tt.HasText(":8080 api") || tt.HasText(":9090") {
		t.Fatalf("project filter mismatch: %q", tt.Texts())
	}
	a.portsProjectFilter = ""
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
	tt.SetSize(1000, 680)
	tt.Advance(time.Second)
	hasTexts(t, tt, strings.ToUpper(locales.PortsInspectorTitle()))
	tt.SetSize(1280, 820)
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
	tt := ui.NewTester(func(c *ui.Context) {
		a.TrayPopoverView(c, TrayPopoverActions{
			OnOpenHearth: func() {},
			OnOpenPorts:  func() {},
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
