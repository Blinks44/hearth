package ops

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Blinks44/hearth/internal/docker"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/projects"
	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/store"
	"github.com/Blinks44/hearth/internal/sysenv"
)

type workspaceFakeRunner struct {
	calls [][]string
	onRun func(cmd run.Cmd) (run.Result, error)
}

func (f *workspaceFakeRunner) Run(_ context.Context, cmd run.Cmd) (run.Result, error) {
	f.calls = append(f.calls, slices.Clone(cmd.Args))
	if f.onRun != nil {
		return f.onRun(cmd)
	}
	return run.Result{ExitCode: 0}, nil
}

func TestWaitTCPPortsReadyAndTimeout(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	port := ln.Addr().(*net.TCPAddr).Port

	if err := WaitTCPPorts(context.Background(), []int{port}, 2*time.Second); err != nil {
		t.Fatalf("WaitTCPPorts on listening port failed: %v", err)
	}

	// Closed port should fail with timeout.
	ln2, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closedPort := ln2.Addr().(*net.TCPAddr).Port
	_ = ln2.Close()

	if err := WaitTCPPorts(context.Background(), []int{closedPort}, 250*time.Millisecond); err == nil {
		t.Fatal("expected timeout error on closed port")
	}

	// Canceled context returns immediately.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := WaitTCPPorts(ctx, []int{closedPort}, 5*time.Second); err == nil || !strings.Contains(err.Error(), "canceled") {
		t.Fatalf("expected canceled error, got %v", err)
	}
}

func TestSharedDBInUse(t *testing.T) {
	p1 := projects.Project{
		Dir: "/code/app-a",
		Databases: []projects.DatabaseReference{
			{Kind: "postgres", Service: "postgresql@16"},
		},
	}
	p2 := projects.Project{
		Dir: "/code/app-b",
		Databases: []projects.DatabaseReference{
			{Kind: "redis", Service: "redis"},
		},
	}
	if !SharedDBInUse("postgresql@16", "brew", "/code/app-b", []projects.Project{p1, p2}, nil) {
		t.Fatal("expected postgres to be detected as shared by app-a")
	}
	if SharedDBInUse("postgresql@16", "brew", "/code/app-a", []projects.Project{p1, p2}, nil) {
		t.Fatal("self project should be excluded from shared DB check")
	}
	activeWS := []store.ProjectWorkspace{
		{ProjectPath: "/code/app-c", DBService: "postgresql@16", DBSource: "brew"},
	}
	if !SharedDBInUse("postgresql@16", "brew", "/code/app-a", nil, activeWS) {
		t.Fatal("expected active workspace app-c to mark postgres as shared")
	}
}

func TestStartAndStopWorkspaceOrder(t *testing.T) {
	dir := t.TempDir()
	composeFile := filepath.Join(dir, "compose.yaml")
	if err := os.WriteFile(composeFile, []byte("services:\n  db:\n    image: postgres:16\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	port := ln.Addr().(*net.TCPAddr).Port

	var order []string
	r := &workspaceFakeRunner{
		onRun: func(cmd run.Cmd) (run.Result, error) {
			joined := strings.Join(cmd.Args, " ")
			switch {
			case strings.Contains(joined, "brew services start"):
				order = append(order, "db-start")
			case strings.Contains(joined, "brew services stop"):
				order = append(order, "db-stop")
			case strings.Contains(joined, "compose") && strings.Contains(joined, "config --format json"):
				return run.Result{ExitCode: 0, Stdout: []byte(`{"name":"demo"}`)}, nil
			case strings.Contains(joined, " ps -a "):
				return run.Result{ExitCode: 0, Stdout: []byte("")}, nil
			case strings.Contains(joined, "compose") && strings.Contains(joined, " up -d"):
				order = append(order, "compose-up")
			case strings.Contains(joined, "compose") && strings.Contains(joined, " stop"):
				order = append(order, "compose-stop")
			}
			return run.Result{ExitCode: 0}, nil
		},
	}

	ws := store.ProjectWorkspace{
		ProjectPath:        dir,
		DBService:          "postgresql@16",
		DBSource:           "brew",
		ComposeEnabled:     true,
		ComposeProfile:     "dev",
		WaitPorts:          []int{port},
		WaitTimeoutSec:     2,
		Scripts:            []string{"dev"},
		LocalDomainEnabled: true,
	}
	dbStopped := &inventory.Database{Kind: "postgres", Service: "postgresql@16", Source: "brew", Status: "stopped"}
	target := docker.Target{Docker: "/usr/local/bin/docker", Endpoint: "unix:///var/run/docker.sock", Context: "colima"}
	compose := docker.ComposeProject{Dir: dir, Files: composeFile}

	var stages []WorkspaceStepKind
	err = StartWorkspace(context.Background(), r, sysenv.Env{}, WorkspaceStartRequest{
		Workspace:    ws,
		DBServer:     dbStopped,
		DockerTarget: target,
		Compose:      compose,
		StartScripts: func(names []string) error {
			order = append(order, "scripts-start:"+strings.Join(names, ","))
			return nil
		},
		EnableDomain: func() error {
			order = append(order, "domain-enable")
			return nil
		},
	}, func(st WorkspaceRunState) {
		if st.Step != "" {
			stages = append(stages, st.Step)
		}
	})
	if err != nil {
		t.Fatalf("StartWorkspace failed: %v", err)
	}
	wantOrder := []string{"db-start", "compose-up", "scripts-start:dev", "domain-enable"}
	if !slices.Equal(order, wantOrder) {
		t.Fatalf("start order = %v, want %v", order, wantOrder)
	}
	wantStages := []WorkspaceStepKind{WorkspaceStepDB, WorkspaceStepCompose, WorkspaceStepWaitPorts, WorkspaceStepScripts, WorkspaceStepDomain}
	if !slices.Equal(stages, wantStages) {
		t.Fatalf("stages = %v, want %v", stages, wantStages)
	}

	// Stop when another running project shares postgres -> skips db-stop.
	order = nil
	dbRunning := &inventory.Database{Kind: "postgres", Service: "postgresql@16", Source: "brew", Status: "running"}
	otherProj := projects.Project{Dir: "/other", Databases: []projects.DatabaseReference{{Kind: "postgres"}}}
	var lastStop WorkspaceRunState
	err = StopWorkspace(context.Background(), r, sysenv.Env{}, WorkspaceStopRequest{
		Workspace:       ws,
		DBServer:        dbRunning,
		DockerTarget:    target,
		Compose:         compose,
		RunningProjects: []projects.Project{otherProj},
		StopScripts: func(names []string) error {
			order = append(order, "scripts-stop:"+strings.Join(names, ","))
			return nil
		},
	}, func(st WorkspaceRunState) {
		lastStop = st
	})
	if err != nil {
		t.Fatalf("StopWorkspace (shared DB) failed: %v", err)
	}
	wantStopShared := []string{"scripts-stop:dev", "compose-stop"}
	if !slices.Equal(order, wantStopShared) {
		t.Fatalf("stop order (shared DB) = %v, want %v", order, wantStopShared)
	}
	if !lastStop.SkippedSharedDB {
		t.Fatal("expected SkippedSharedDB=true when another project uses postgres")
	}

	// Stop when DB is NOT shared -> stops db after compose.
	order = nil
	err = StopWorkspace(context.Background(), r, sysenv.Env{}, WorkspaceStopRequest{
		Workspace:    ws,
		DBServer:     dbRunning,
		DockerTarget: target,
		Compose:      compose,
		StopScripts: func(names []string) error {
			order = append(order, "scripts-stop:"+strings.Join(names, ","))
			return nil
		},
	}, nil)
	if err != nil {
		t.Fatalf("StopWorkspace (unshared DB) failed: %v", err)
	}
	wantStopAll := []string{"scripts-stop:dev", "compose-stop", "db-stop"}
	if !slices.Equal(order, wantStopAll) {
		t.Fatalf("stop order (unshared DB) = %v, want %v", order, wantStopAll)
	}
}

func TestStartWorkspaceErrorsAndStopDBRunningHint(t *testing.T) {
	dir := t.TempDir()
	r := &workspaceFakeRunner{}

	// Missing DB service returns an explicit error instead of succeeding as a no-op.
	err := StartWorkspace(context.Background(), r, sysenv.Env{}, WorkspaceStartRequest{
		Workspace: store.ProjectWorkspace{ProjectPath: dir, DBService: "postgresql@16", DBSource: "brew"},
	}, nil)
	if err == nil || !strings.Contains(err.Error(), "postgresql@16") {
		t.Fatalf("expected missing DB error, got %v", err)
	}

	// Enabled Compose without Docker CLI returns an explicit error.
	err = StartWorkspace(context.Background(), r, sysenv.Env{}, WorkspaceStartRequest{
		Workspace: store.ProjectWorkspace{ProjectPath: dir, ComposeEnabled: true},
	}, nil)
	if err == nil || !strings.Contains(err.Error(), "Docker") {
		t.Fatalf("expected missing Docker error, got %v", err)
	}

	// StopWorkspace honors DBRunningHint even if Snapshot still reports Status="stopped".
	var stoppedDB bool
	r2 := &workspaceFakeRunner{
		onRun: func(cmd run.Cmd) (run.Result, error) {
			if strings.Contains(strings.Join(cmd.Args, " "), "brew services stop") {
				stoppedDB = true
			}
			return run.Result{ExitCode: 0}, nil
		},
	}
	err = StopWorkspace(context.Background(), r2, sysenv.Env{}, WorkspaceStopRequest{
		Workspace:     store.ProjectWorkspace{ProjectPath: dir, DBService: "postgresql@16", DBSource: "brew"},
		DBServer:      &inventory.Database{Kind: "postgres", Service: "postgresql@16", Source: "brew", Status: "stopped"},
		DBRunningHint: true,
	}, nil)
	if err != nil {
		t.Fatalf("StopWorkspace with DBRunningHint failed: %v", err)
	}
	if !stoppedDB {
		t.Fatal("expected StopWorkspace to stop DB when DBRunningHint is true")
	}
}
