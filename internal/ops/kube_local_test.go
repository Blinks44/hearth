package ops

import (
	"context"
	"slices"
	"testing"

	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/sysenv"
)

type localFakeRunner struct {
	out map[string]run.Result
}

func (f *localFakeRunner) Run(_ context.Context, cmd run.Cmd) (run.Result, error) {
	if res, ok := f.out[Command(cmd.Args)]; ok {
		return res, nil
	}
	return run.Result{ExitCode: 1}, nil
}

func TestLocalClusterCreatePlan(t *testing.T) {
	tests := []struct {
		name     string
		engine   string
		cluster  string
		wantArgv []string
		wantCtx  string
	}{
		{
			name:     "k3d",
			engine:   "k3d",
			cluster:  "dev",
			wantArgv: []string{"/usr/local/bin/k3d", "cluster", "create", "dev", "--wait"},
			wantCtx:  "k3d-dev",
		},
		{
			name:     "minikube",
			engine:   "minikube",
			cluster:  "dev",
			wantArgv: []string{"/usr/local/bin/minikube", "start", "-p", "dev"},
			wantCtx:  "dev",
		},
		{
			name:     "colima default",
			engine:   "colima",
			cluster:  "default",
			wantArgv: []string{"/usr/local/bin/colima", "start", "--kubernetes"},
			wantCtx:  "colima",
		},
		{
			name:     "colima named",
			engine:   "colima",
			cluster:  "lab",
			wantArgv: []string{"/usr/local/bin/colima", "start", "--profile", "lab", "--kubernetes"},
			wantCtx:  "colima-lab",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := LocalClusterContextName(tc.engine, tc.cluster); got != tc.wantCtx {
				t.Fatalf("LocalClusterContextName(%q, %q) = %q, want %q", tc.engine, tc.cluster, got, tc.wantCtx)
			}
			plan, err := LocalClusterCreatePlan(tc.engine, "/usr/local/bin/"+tc.engine, "/usr/local/bin/kubectl", tc.cluster, "prod-ctx", sysenv.Env{}, &localFakeRunner{
				out: map[string]run.Result{"/usr/local/bin/kubectl config current-context": {Stdout: []byte("prod-ctx\n")}},
			})
			if err != nil {
				t.Fatalf("LocalClusterCreatePlan error: %v", err)
			}
			if len(plan.Steps) != 2 {
				t.Fatalf("got %d steps, want 2 (create + restore context)", len(plan.Steps))
			}
			if !slices.Equal(plan.Steps[0].Argv, tc.wantArgv) {
				t.Errorf("step[0] argv = %v, want %v", plan.Steps[0].Argv, tc.wantArgv)
			}
			wantRestore := []string{"/usr/local/bin/kubectl", "config", "use-context", "--", "prod-ctx"}
			if !slices.Equal(plan.Steps[1].Argv, wantRestore) {
				t.Errorf("step[1] argv = %v, want %v", plan.Steps[1].Argv, wantRestore)
			}
			if _, err := plan.Verify(context.Background()); err != nil {
				t.Errorf("Verify failed: %v", err)
			}
		})
	}
}

func TestLocalClusterActionPlan(t *testing.T) {
	tests := []struct {
		name     string
		engine   string
		action   string
		cluster  string
		wantArgv []string
		wantErr  bool
	}{
		{"k3d start", "k3d", "start", "dev", []string{"/bin/k3d", "cluster", "start", "dev"}, false},
		{"k3d stop", "k3d", "stop", "dev", []string{"/bin/k3d", "cluster", "stop", "dev"}, false},
		{"k3d delete", "k3d", "delete", "dev", []string{"/bin/k3d", "cluster", "delete", "dev"}, false},
		{"minikube stop", "minikube", "stop", "lab", []string{"/bin/minikube", "stop", "-p", "lab"}, false},
		{"colima default stop", "colima", "stop", "default", []string{"/bin/colima", "stop"}, false},
		{"colima named delete", "colima", "delete", "lab", []string{"/bin/colima", "delete", "--profile", "lab", "--force"}, false},
		{"orbstack start", "orbstack", "start", "orbstack", []string{"/bin/orbctl", "start", "k8s"}, false},
		{"orbstack stop", "orbstack", "stop", "orbstack", []string{"/bin/orbctl", "stop", "k8s"}, false},
		{"orbstack delete rejected", "orbstack", "delete", "orbstack", nil, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			bin := "/bin/" + tc.engine
			if tc.engine == "orbstack" {
				bin = "/bin/orbctl"
			}
			plan, err := LocalClusterActionPlan(tc.engine, bin, tc.action, tc.cluster, sysenv.Env{}, nil)
			if tc.wantErr {
				if err == nil {
					t.Fatal("expected error, got nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(plan.Steps) != 1 || !slices.Equal(plan.Steps[0].Argv, tc.wantArgv) {
				t.Errorf("argv = %v, want %v", plan.Steps[0].Argv, tc.wantArgv)
			}
			if tc.action == "delete" && len(plan.Notes) == 0 {
				t.Errorf("delete plan should include data-loss note")
			}
		})
	}
}
