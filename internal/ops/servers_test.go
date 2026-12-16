package ops

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPlanSSHConfigUpsertPreservesUserLines(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config")
	initial := "Host manual-box\n  HostName 1.2.3.4\n  User admin\n"
	if err := os.WriteFile(cfgPath, []byte(initial), 0o600); err != nil {
		t.Fatal(err)
	}

	plan, err := PlanSSHConfigUpsert(cfgPath, SSHConfigEntry{
		Alias:     "staging-api",
		HostName:  "10.24.8.15",
		User:      "deploy",
		Port:      2222,
		ProxyJump: "bastion-corp",
	})
	if err != nil {
		t.Fatalf("PlanSSHConfigUpsert: %v", err)
	}
	if len(plan.Steps) != 1 || plan.Steps[0].Edit == nil {
		t.Fatalf("expected single FileEdit step")
	}
	after := plan.Steps[0].Edit.After
	if !strings.Contains(after, "Host manual-box") {
		t.Fatalf("user lines lost:\n%s", after)
	}
	if !strings.Contains(after, BlockStart) || !strings.Contains(after, "Host staging-api") || !strings.Contains(after, "ProxyJump bastion-corp") {
		t.Fatalf("managed block missing expected content:\n%s", after)
	}

	// Updating same alias replaces it in place without duplicating.
	if err := os.WriteFile(cfgPath, []byte(after), 0o600); err != nil {
		t.Fatal(err)
	}
	plan2, err := PlanSSHConfigUpsert(cfgPath, SSHConfigEntry{
		Alias:    "staging-api",
		HostName: "10.24.8.99",
		User:     "deploy",
	})
	if err != nil {
		t.Fatalf("second PlanSSHConfigUpsert: %v", err)
	}
	after2 := plan2.Steps[0].Edit.After
	if strings.Count(after2, "Host staging-api") != 1 || !strings.Contains(after2, "10.24.8.99") || strings.Contains(after2, "10.24.8.15") {
		t.Fatalf("alias not updated cleanly:\n%s", after2)
	}
}

func TestPlanServerSystemdProdNote(t *testing.T) {
	called := false
	plan, err := PlanServerSystemd("prod-eu-1", "ubuntu@195.201.48.12", "prod", "nginx.service", "restart", true, func(_ context.Context, _ func(string, ...any)) error {
		called = true
		return nil
	})
	if err != nil {
		t.Fatalf("PlanServerSystemd: %v", err)
	}
	if len(plan.Steps) != 1 || len(plan.Notes) == 0 || plan.Notes[0].Tag != "Prod" {
		t.Fatalf("expected warning note for prod plan: %+v", plan)
	}
	if err := plan.Steps[0].Action(context.Background(), func(string, ...any) {}); err != nil || !called {
		t.Fatalf("expected step action to run")
	}
}
