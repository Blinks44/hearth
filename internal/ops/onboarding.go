package ops

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/locales"
)

// DependencyInstall describes an inferred project dependency installation command.
type DependencyInstall struct {
	Manager string
	Argv    []string
	Reason  string // manifest/lockfile that triggered the detection
}

// OnboardingOptions controls which optional steps are included in BuildOnboardingPlan.
type OnboardingOptions struct {
	InstallRuntimes bool
	CreateEnv       bool
	InstallDeps     bool
	DepsArgv        []string
}

// DetectDependencyInstall inspects lockfiles and manifests in dir to suggest
// the idiomatic dependency install command for a newly cloned repository.
// Read-only: only checks file existence and tool availability on env.
func DetectDependencyInstall(dir string, env sysenv.Env) (DependencyInstall, bool) {
	if dir == "" {
		return DependencyInstall{}, false
	}
	hasFile := func(name string) bool {
		info, err := os.Stat(filepath.Join(dir, name))
		return err == nil && !info.IsDir()
	}
	hasBin := func(bin string) bool {
		return len(env) == 0 || len(sysenv.LookPathAll(bin, env)) > 0
	}

	// JavaScript / TypeScript package managers (strict lockfile match: never fall
	// back to npm install when a pnpm/yarn/bun lockfile is present).
	if hasFile("package.json") {
		switch {
		case hasFile("pnpm-lock.yaml"):
			if hasBin("pnpm") {
				return DependencyInstall{Manager: "pnpm", Argv: []string{"pnpm", "install"}, Reason: "pnpm-lock.yaml"}, true
			}
		case hasFile("bun.lock") || hasFile("bun.lockb"):
			if hasBin("bun") {
				return DependencyInstall{Manager: "bun", Argv: []string{"bun", "install"}, Reason: "bun.lock"}, true
			}
		case hasFile("yarn.lock"):
			if hasBin("yarn") {
				return DependencyInstall{Manager: "yarn", Argv: []string{"yarn", "install"}, Reason: "yarn.lock"}, true
			}
		case hasFile("package-lock.json"):
			if hasBin("npm") {
				return DependencyInstall{Manager: "npm", Argv: []string{"npm", "ci"}, Reason: "package-lock.json"}, true
			}
		case hasBin("npm"):
			return DependencyInstall{Manager: "npm", Argv: []string{"npm", "install"}, Reason: "package.json"}, true
		}
	}

	// Python (uv).
	if (hasFile("uv.lock") || hasFile("pyproject.toml")) && hasBin("uv") {
		reason := "pyproject.toml"
		if hasFile("uv.lock") {
			reason = "uv.lock"
		}
		return DependencyInstall{Manager: "uv", Argv: []string{"uv", "sync"}, Reason: reason}, true
	}

	// PHP (Composer).
	if hasFile("composer.json") && hasBin("composer") {
		return DependencyInstall{Manager: "composer", Argv: []string{"composer", "install"}, Reason: "composer.json"}, true
	}

	// Go modules.
	if hasFile("go.mod") && hasBin("go") {
		return DependencyInstall{Manager: "go", Argv: []string{"go", "mod", "download"}, Reason: "go.mod"}, true
	}

	// Rust Cargo.
	if hasFile("Cargo.toml") && hasBin("cargo") {
		return DependencyInstall{Manager: "cargo", Argv: []string{"cargo", "fetch"}, Reason: "Cargo.toml"}, true
	}

	return DependencyInstall{}, false
}

// BuildOnboardingPlan combines post-clone onboarding steps into a single
// reviewable ops.Plan:
//  1. Missing tool/runtime installations from PrepareProject (if InstallRuntimes).
//  2. Creating .env from .env.example via O_EXCL OS-level copy (if CreateEnv and .env is missing).
//  3. Installing project dependencies (if InstallDeps and DepsArgv is set).
func BuildOnboardingPlan(in ProjectInput, env sysenv.Env, opts OnboardingOptions) (Plan, error) {
	dir := filepath.Clean(strings.TrimSpace(in.Project.Dir))
	if dir == "" || !filepath.IsAbs(dir) {
		return Plan{}, errors.New("project directory must be an absolute path")
	}
	name := filepath.Base(dir)

	var steps []Step
	var notes []Note
	var changes []string
	var parts []int
	var restartTerminal bool

	if opts.InstallRuntimes {
		prep, err := PrepareProject(in, env)
		if err == nil && len(prep.Plan.Steps) > 0 {
			parts = append(parts, len(steps))
			steps = append(steps, prep.Plan.Steps...)
			notes = append(notes, prep.Plan.Notes...)
			changes = append(changes, prep.Plan.Changes...)
			restartTerminal = restartTerminal || prep.Plan.RestartTerminal
		}
	}

	if opts.CreateEnv && in.Project.Env != nil && !in.Project.Env.HasEnv && in.Project.Env.ExampleFile != "" {
		src := filepath.Join(dir, in.Project.Env.ExampleFile)
		dst := filepath.Join(dir, ".env")
		if info, err := os.Stat(src); err == nil && info.Mode().IsRegular() {
			if _, dstErr := os.Lstat(dst); errors.Is(dstErr, os.ErrNotExist) {
				parts = append(parts, len(steps))
				steps = append(steps, Step{
					CopyFile: &FileCopy{
						Src:       src,
						Dst:       dst,
						Exclusive: true,
						Mode:      0o600,
					},
					Note: locales.OnboardingCopyEnvStep(in.Project.Env.ExampleFile),
				})
				changes = append(changes, dst)
			}
		}
	}

	if opts.InstallDeps && len(opts.DepsArgv) > 0 {
		parts = append(parts, len(steps))
		argv := slices.Clone(opts.DepsArgv)
		steps = append(steps, Step{
			Argv:    argv,
			Dir:     dir,
			Timeout: 15 * time.Minute,
		})
		changes = append(changes, Command(argv))
	}

	if len(steps) == 0 {
		return Plan{}, ErrNoFix
	}

	return Plan{
		Title:           locales.OnboardingPlanTitle(name),
		Why:             locales.OnboardingPlanWhy(),
		Action:          strings.TrimSuffix(locales.OnboardingAction(), "…"),
		Steps:           steps,
		Notes:           notes,
		Changes:         changes,
		Parts:           parts,
		Env:             slices.Clone(env),
		RestartTerminal: restartTerminal,
	}, nil
}
