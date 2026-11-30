package detect

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/sysenv"
)

type fakeLocalRunner struct {
	results map[string]run.Result
	calls   []string
}

func (f *fakeLocalRunner) Run(_ context.Context, cmd run.Cmd) (run.Result, error) {
	key := strings.Join(cmd.Args, " ")
	f.calls = append(f.calls, key)
	if res, ok := f.results[key]; ok {
		return res, nil
	}
	return run.Result{ExitCode: 1}, nil
}

func TestDetectLocalKubeClusters(t *testing.T) {
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, ".minikube", "profiles"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(home, ".colima"), 0o755); err != nil {
		t.Fatal(err)
	}

	runner := &fakeLocalRunner{
		results: map[string]run.Result{
			"/usr/local/bin/k3d cluster list -o json": {
				ExitCode: 0,
				Stdout:   []byte(`[{"name":"dev","serversCount":1,"serversRunning":1,"agentsCount":2,"agentsRunning":2},{"name":"lab","serversCount":1,"serversRunning":0,"agentsCount":0,"agentsRunning":0}]`),
			},
			"/usr/local/bin/minikube profile list -o json": {
				ExitCode: 0,
				Stdout:   []byte(`{"valid":[{"Name":"minikube","Status":"Running","Config":{"KubernetesConfig":{"KubernetesVersion":"v1.31.2"},"Nodes":[{},{}]}}]}`),
			},
			"/usr/local/bin/colima list --json": {
				ExitCode: 0,
				Stdout: []byte(
					"{\"name\":\"default\",\"status\":\"Running\",\"kubernetes\":true}\n" +
						"{\"name\":\"docker-only\",\"status\":\"Running\",\"kubernetes\":false}\n" +
						"{\"name\":\"k8s-dev\",\"status\":\"Stopped\",\"kubernetes\":true}\n",
				),
			},
			"/usr/local/bin/orbctl status": {
				ExitCode: 0,
				Stdout:   []byte("Running\n"),
			},
		},
	}

	tools := []inventory.Installation{
		{Tool: "k3d", Path: "/usr/local/bin/k3d"},
		{Tool: "minikube", Path: "/usr/local/bin/minikube"},
		{Tool: "colima", Path: "/usr/local/bin/colima"},
		{Tool: "orbctl", Path: "/usr/local/bin/orbctl"},
	}
	contexts := []inventory.KubeContext{
		{Name: "orbstack"},
		{Name: "docker-desktop"},
	}

	got := detectLocalKubeClusters(context.Background(), runner, sysenv.Env{}, home, tools, contexts)
	if len(got) != 7 {
		t.Fatalf("got %d clusters, want 7: %+v", len(got), got)
	}

	byKey := map[string]inventory.LocalKubeCluster{}
	for _, c := range got {
		byKey[c.Engine+":"+c.Name] = c
	}

	if c := byKey["k3d:dev"]; c.Status != "running" || c.Nodes != 3 || c.Running != 3 || c.Context != "k3d-dev" {
		t.Errorf("unexpected k3d:dev: %+v", c)
	}
	if c := byKey["k3d:lab"]; c.Status != "stopped" || c.Nodes != 1 || c.Running != 0 || c.Context != "k3d-lab" {
		t.Errorf("unexpected k3d:lab: %+v", c)
	}
	if c := byKey["minikube:minikube"]; c.Status != "running" || c.Version != "v1.31.2" || c.Nodes != 2 || c.Context != "minikube" {
		t.Errorf("unexpected minikube: %+v", c)
	}
	if c := byKey["colima:default"]; c.Status != "running" || c.Context != "colima" {
		t.Errorf("unexpected colima:default: %+v", c)
	}
	if _, ok := byKey["colima:docker-only"]; ok {
		t.Errorf("docker-only colima profile should not be included")
	}
	if c := byKey["colima:k8s-dev"]; c.Status != "stopped" || c.Context != "colima-k8s-dev" {
		t.Errorf("unexpected colima:k8s-dev: %+v", c)
	}
	if c := byKey["orbstack:orbstack"]; c.Status != "running" || c.Context != "orbstack" {
		t.Errorf("unexpected orbstack: %+v", c)
	}
	if c := byKey["docker-desktop:docker-desktop"]; c.Context != "docker-desktop" {
		t.Errorf("unexpected docker-desktop: %+v", c)
	}
}

func TestDetectLocalKubeClustersSkipsAbsentDirsAndTools(t *testing.T) {
	home := t.TempDir()
	runner := &fakeLocalRunner{}
	tools := []inventory.Installation{
		{Tool: "minikube", Path: "/usr/local/bin/minikube"},
		{Tool: "colima", Path: "/usr/local/bin/colima"},
	}

	got := detectLocalKubeClusters(context.Background(), runner, sysenv.Env{}, home, tools, nil)
	if len(got) != 0 {
		t.Fatalf("expected 0 clusters, got %+v", got)
	}
	if len(runner.calls) != 0 {
		t.Fatalf("expected no probe commands when profile directories do not exist, got %v", runner.calls)
	}
}
