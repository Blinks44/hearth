package ops

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/projects"
	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/sysenv"
)

func TestDetectDependencyInstall(t *testing.T) {
	tests := []struct {
		name     string
		files    []string
		wantArgv []string
		wantOK   bool
	}{
		{"pnpm", []string{"package.json", "pnpm-lock.yaml"}, []string{"pnpm", "install"}, true},
		{"npm ci", []string{"package.json", "package-lock.json"}, []string{"npm", "ci"}, true},
		{"yarn", []string{"package.json", "yarn.lock"}, []string{"yarn", "install"}, true},
		{"bun", []string{"package.json", "bun.lock"}, []string{"bun", "install"}, true},
		{"uv", []string{"pyproject.toml", "uv.lock"}, []string{"uv", "sync"}, true},
		{"composer", []string{"composer.json"}, []string{"composer", "install"}, true},
		{"go", []string{"go.mod"}, []string{"go", "mod", "download"}, true},
		{"cargo", []string{"Cargo.toml"}, []string{"cargo", "fetch"}, true},
		{"none", []string{"README.md"}, nil, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			for _, f := range tt.files {
				if err := os.WriteFile(filepath.Join(dir, f), []byte("{}"), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			got, ok := DetectDependencyInstall(dir, nil)
			if ok != tt.wantOK {
				t.Fatalf("ok = %v, want %v", ok, tt.wantOK)
			}
			if !slices.Equal(got.Argv, tt.wantArgv) {
				t.Fatalf("argv = %v, want %v", got.Argv, tt.wantArgv)
			}
		})
	}

	t.Run("pnpm lockfile never falls back to npm", func(t *testing.T) {
		dir := t.TempDir()
		for _, f := range []string{"package.json", "pnpm-lock.yaml"} {
			if err := os.WriteFile(filepath.Join(dir, f), []byte("{}"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		binDir := t.TempDir()
		npmPath := filepath.Join(binDir, "npm")
		if err := os.WriteFile(npmPath, []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		env := sysenv.Env{"PATH=" + binDir}
		if got, ok := DetectDependencyInstall(dir, env); ok {
			t.Fatalf("expected no fallback when pnpm is missing, got %+v", got)
		}
	})
}

func TestBuildOnboardingPlanEnvOExclAndDeps(t *testing.T) {
	dir := t.TempDir()
	exampleContent := "APP_ENV=local\nAPI_SECRET=\n"
	if err := os.WriteFile(filepath.Join(dir, ".env.example"), []byte(exampleContent), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/app\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	p := projects.Read(dir)
	if p.Env == nil || p.Env.HasEnv || p.Env.ExampleFile != ".env.example" {
		t.Fatalf("unexpected project env: %+v", p.Env)
	}
	if !slices.Equal(p.Env.EmptyKeys, []string{"API_SECRET"}) {
		t.Fatalf("EmptyKeys = %v, want [API_SECRET]", p.Env.EmptyKeys)
	}

	plan, err := BuildOnboardingPlan(ProjectInput{
		Project:  p,
		Snapshot: &inventory.Snapshot{},
	}, sysenv.Env{}, OnboardingOptions{
		InstallRuntimes: false,
		CreateEnv:       true,
		InstallDeps:     true,
		DepsArgv:        []string{"go", "mod", "download"},
	})
	if err != nil {
		t.Fatalf("BuildOnboardingPlan error: %v", err)
	}
	if len(plan.Steps) != 2 {
		t.Fatalf("steps = %d, want 2", len(plan.Steps))
	}
	if plan.Steps[0].CopyFile == nil || !plan.Steps[0].CopyFile.Exclusive {
		t.Fatalf("step 0 should be exclusive CopyFile: %+v", plan.Steps[0])
	}
	if !slices.Equal(plan.Steps[1].Argv, []string{"go", "mod", "download"}) || plan.Steps[1].Dir != dir {
		t.Fatalf("step 1 = %+v", plan.Steps[1])
	}

	var journal bytes.Buffer
	r := &workspaceFakeRunner{
		onRun: func(_ run.Cmd) (run.Result, error) {
			return run.Result{ExitCode: 0}, nil
		},
	}
	st := Execute(context.Background(), r, plan, &journal, func(State) {})
	if st.Phase != Succeeded {
		t.Fatalf("Execute failed: %+v", st)
	}
	created, err := os.ReadFile(filepath.Join(dir, ".env"))
	if err != nil {
		t.Fatalf(".env not created: %v", err)
	}
	if string(created) != exampleContent {
		t.Fatalf(".env content mismatch: %q", string(created))
	}
	if strings.Contains(journal.String(), "APP_ENV=local") {
		t.Fatalf("journal must never log .env contents: %s", journal.String())
	}
}
