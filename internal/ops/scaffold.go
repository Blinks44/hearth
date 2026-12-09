package ops

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Masterminds/semver/v3"

	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/locales"
)

const scaffoldTimeout = 10 * time.Minute

// ScaffoldFramework describes a supported modern framework whose official CLI
// Hearth can invoke to create a new project. Keep CLI flags synced with
// docs/maintenance.md (last verified 2026-12-07).
type ScaffoldFramework struct {
	ID        string
	Name      string
	Logo      string // slug in resources/icons/logo/
	Beta      bool
	UsesJS    bool
	IsLaravel bool
	// RuntimeNote names a minimum toolchain requirement shown for beta stacks.
	RuntimeNote string
	// RequiredTools lists Hearth catalog IDs required in addition to any chosen JS PM.
	RequiredTools []string
}

// ScaffoldRequest holds the user's selections in the New project dialog.
type ScaffoldRequest struct {
	FrameworkID string
	Name        string
	ParentDir   string

	// JS package manager ("pnpm", "npm", "bun", "yarn").
	PackageManager string

	// Shared / framework-specific options.
	StarterKit    string // Laravel PHP: "", "react", "vue", "svelte", "livewire"; AdonisJS: "react", "vue", "hypermedia", "api", "api-monorepo"
	Database      string // Laravel PHP: "sqlite", "pgsql", "mysql", "mariadb"
	TestRunner    string // Laravel PHP: "pest", "phpunit"
	Boost         bool   // Laravel PHP: --boost / --no-boost
	Template      string // Nuxt, Rsbuild, SvelteKit, Astro, TanStack Start, Vite, Hono, Expo
	TypeScript    bool   // Next.js, SvelteKit
	Tailwind      bool   // Next.js, Rsbuild, Astro, SvelteKit
	ReactCompiler bool   // Next.js: --react-compiler
	Linter        string // Next.js: "eslint", "biome", "none"; Rsbuild: "none", "rslint", "biome", "eslint"; TanStack Start: "none", "biome", "eslint"
	BuildTool     string // TanStack Start: "vite", "rsbuild"; Next.js: "turbopack", "rspack"
	UIFramework   string // TanStack Start: "React", "Solid"
	GitInit       bool   // Next.js, Nuxt, Rsbuild, Astro, TanStack Start, AdonisJS
}

var scaffoldCatalog = []ScaffoldFramework{
	{
		ID: "adonisjs", Name: "AdonisJS", Logo: "adonisjs", UsesJS: true,
		RequiredTools: []string{"node"},
	},
	{
		ID: "astro", Name: "Astro", Logo: "astro", UsesJS: true,
		RequiredTools: []string{"node"},
	},
	{
		ID: "expo", Name: "Expo", Logo: "expo", UsesJS: true,
		RequiredTools: []string{"node"},
	},
	{
		ID: "hono", Name: "Hono", Logo: "hono", UsesJS: true,
		RequiredTools: []string{"node"},
	},
	{
		ID: "laravel-php", Name: "Laravel (PHP)", Logo: "laravel", IsLaravel: true,
		RequiredTools: []string{"php", "composer"},
	},
	{
		ID: "laravel-go", Name: "Laravel (Go)", Logo: "laravel", Beta: true, IsLaravel: true,
		RuntimeNote: "Go 1.27+", RequiredTools: []string{"go"},
	},
	{
		ID: "laravel-rust", Name: "Laravel (Rust)", Logo: "laravel", Beta: true, IsLaravel: true,
		RuntimeNote: "Rust 1.99+", RequiredTools: []string{"rust"},
	},
	{
		ID: "nextjs", Name: "Next.js", Logo: "nextdotjs", UsesJS: true,
		RequiredTools: []string{"node"},
	},
	{
		ID: "nuxt", Name: "Nuxt", Logo: "nuxt", UsesJS: true,
		RequiredTools: []string{"node"},
	},
	{
		ID: "rsbuild", Name: "Rsbuild", Logo: "rsbuild", UsesJS: true,
		RequiredTools: []string{"node"},
	},
	{
		ID: "sveltekit", Name: "SvelteKit", Logo: "svelte", UsesJS: true,
		RequiredTools: []string{"node"},
	},
	{
		ID: "tanstack-start", Name: "TanStack Start", Logo: "tanstack", UsesJS: true,
		RequiredTools: []string{"node"},
	},
	{
		ID: "vite", Name: "Vite", Logo: "vite", UsesJS: true,
		RequiredTools: []string{"node"},
	},
}

// ScaffoldFrameworks returns all supported frameworks in display order.
func ScaffoldFrameworks() []ScaffoldFramework {
	return slices.Clone(scaffoldCatalog)
}

// FindScaffoldFramework looks up a framework by ID.
func FindScaffoldFramework(id string) (ScaffoldFramework, bool) {
	for _, fw := range scaffoldCatalog {
		if fw.ID == id {
			return fw, true
		}
	}
	return ScaffoldFramework{}, false
}

// DefaultScaffoldRequest returns sensible defaults for framework id and preferred JS package manager.
func DefaultScaffoldRequest(frameworkID, defaultPM string) ScaffoldRequest {
	pm := normalizeScaffoldPM(defaultPM)
	req := ScaffoldRequest{
		FrameworkID:    frameworkID,
		PackageManager: pm,
		Database:       "sqlite",
		TestRunner:     "pest",
		Boost:          true,
		TypeScript:     true,
		Tailwind:       true,
		Linter:         "eslint",
		UIFramework:    "React",
		GitInit:        true,
	}
	switch frameworkID {
	case "laravel-php":
		req.StarterKit = ""
	case "adonisjs":
		req.StarterKit = "react"
	case "nextjs":
		req.BuildTool = "turbopack"
	case "nuxt":
		req.Template = "minimal"
	case "rsbuild":
		req.Template = "react-ts"
		req.Tailwind = false
		req.Linter = "none"
	case "sveltekit":
		req.Template = "minimal"
		req.Tailwind = false
	case "astro":
		req.Template = "minimal"
		req.Tailwind = false
	case "tanstack-start":
		req.Template = "starter"
		req.BuildTool = "vite"
		req.Linter = "none"
	case "vite":
		req.Template = "react-ts"
	case "hono":
		req.Template = "nodejs"
	case "expo":
		req.Template = "default"
	}
	return req
}

// RsbuildSupportsTools reports whether create-rsbuild accepts --tools for the
// given template (delegated custom templates like tanstack-start-* and lynx-*
// reject --tools and run their own dependency install).
func RsbuildSupportsTools(template string) bool {
	switch template {
	case "tanstack-start-react", "tanstack-start-solid", "lynx-js", "lynx-ts":
		return false
	default:
		return true
	}
}

// ValidateScaffoldName validates a project folder name for framework CLIs.
func ValidateScaffoldName(name string) error {
	name = strings.TrimSpace(name)
	if name == "" || name == "." || name == ".." || strings.HasPrefix(name, "-") || strings.HasPrefix(name, ".") {
		return errors.New(locales.ProjectCreateErrName())
	}
	for _, r := range name {
		ok := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.'
		if !ok {
			return errors.New(locales.ProjectCreateErrName())
		}
	}
	return nil
}

// FindUnifiedLaravelCLI looks for the standalone unified Laravel CLI
// (~/.laravel/bin/laravel) rather than the legacy Composer laravel/installer
// (which only supports PHP and lacks --go / --rust).
func FindUnifiedLaravelCLI(env sysenv.Env) (string, bool) {
	home := envHome(env)
	if bin := laravelBinPath(home); bin != "" && fileExists(bin) {
		return bin, true
	}
	for _, p := range sysenv.LookPathAll("laravel", env) {
		if !isLegacyComposerLaravel(p) {
			return p, true
		}
	}
	return "", false
}

func isLegacyComposerLaravel(path string) bool {
	lower := strings.ToLower(filepath.ToSlash(path))
	return strings.Contains(lower, "/composer/vendor/bin/") || strings.Contains(lower, "/.composer/vendor/bin/")
}

func detectLaravelCLIManager(path string) string {
	lower := strings.ToLower(filepath.ToSlash(path))
	if strings.Contains(lower, "/mise/installs/") ||
		strings.Contains(lower, "/mise/shims/") ||
		strings.Contains(lower, "/.local/share/mise/") ||
		strings.Contains(lower, "/appdata/local/mise/") {
		return "mise"
	}
	return "official"
}

// LaravelCLIStatus describes the installed standalone unified Laravel CLI and
// any newer stable release published on GitHub (laravel/cli-releases).
type LaravelCLIStatus struct {
	Path      string
	Version   string
	Latest    string
	ManagedBy string // "mise" or "official"
}

// HasUpdate reports whether a newer stable Laravel CLI release is available.
func (s LaravelCLIStatus) HasUpdate() bool {
	if s.Version == "" || s.Latest == "" {
		return false
	}
	return compareStableSemver(s.Latest, s.Version) > 0
}

func compareStableSemver(a, b string) int {
	va, err := semver.NewVersion(strings.TrimPrefix(strings.TrimSpace(a), "v"))
	if err != nil || va.Prerelease() != "" {
		return 0
	}
	vb, err := semver.NewVersion(strings.TrimPrefix(strings.TrimSpace(b), "v"))
	if err != nil {
		return 0
	}
	return va.Compare(vb)
}

// ParseLaravelCLIVersion extracts the semver from `laravel --version` output
// of the unified Laravel CLI (e.g. "Laravel CLI 0.5.1"). Returns "" for the
// legacy Composer installer ("Laravel Installer 5.x") or unrecognized output.
func ParseLaravelCLIVersion(out string) string {
	for line := range strings.SplitSeq(out, "\n") {
		line = strings.TrimSpace(line)
		const prefix = "Laravel CLI "
		if !strings.HasPrefix(line, prefix) {
			continue
		}
		fields := strings.Fields(strings.TrimPrefix(line, prefix))
		if len(fields) == 0 {
			continue
		}
		raw := strings.TrimPrefix(fields[0], "v")
		if _, err := semver.NewVersion(raw); err == nil {
			return raw
		}
	}
	return ""
}

// ProbeLaravelCLI locates the unified Laravel CLI in env and queries its
// installed version via `laravel --version`. Read-only.
func ProbeLaravelCLI(ctx context.Context, r run.Runner, env sysenv.Env) LaravelCLIStatus {
	bin, ok := FindUnifiedLaravelCLI(env)
	if !ok {
		return LaravelCLIStatus{}
	}
	status := LaravelCLIStatus{
		Path:      bin,
		ManagedBy: detectLaravelCLIManager(bin),
	}
	if r == nil {
		return status
	}
	res, err := r.Run(ctx, run.Cmd{
		Args:    []string{bin, "--version"},
		Env:     env,
		Timeout: 3 * time.Second,
	})
	if err != nil || res.ExitCode != 0 {
		return status
	}
	out := string(res.Stdout)
	if strings.TrimSpace(out) == "" {
		out = string(res.Stderr)
	}
	status.Version = ParseLaravelCLIVersion(out)
	return status
}

// UpdateLaravelCLIPlan builds a reviewed ops.Plan that updates the unified
// Laravel CLI via its owning manager (mise or the official installer).
func UpdateLaravelCLIPlan(status LaravelCLIStatus, r run.Runner, env sysenv.Env) (Plan, error) {
	if status.Version == "" || status.Latest == "" {
		return Plan{}, errors.New("laravel CLI update requires both current and latest versions")
	}
	var steps []Step
	var method string
	if status.ManagedBy == "mise" {
		method = locales.ProjectCreateLaravelCLIUpdateMethodMise()
		steps = []Step{{
			Argv: []string{"mise", "upgrade", "--prune", "github:laravel/cli-releases"},
		}}
	} else {
		method = locales.ProjectCreateLaravelCLIUpdateMethodOfficial()
		var ok bool
		steps, ok = laravelCLIInstallSteps(env)
		if !ok || len(steps) == 0 {
			return Plan{}, errors.New("no official Laravel CLI installer configured")
		}
	}
	target := status.Latest
	return Plan{
		Title:   locales.ProjectCreateLaravelCLIUpdatePlanTitle(target),
		Why:     locales.ProjectCreateLaravelCLIUpdatePlanWhy(status.Version, target, method),
		Action:  locales.ProjectCreateLaravelCLIUpdatePlanAction(),
		Env:     slices.Clone(env),
		Steps:   steps,
		Changes: []string{locales.ProjectCreateLaravelCLIUpdateChange(status.Version, target)},
		Verify: func(ctx context.Context) (string, error) {
			after := ProbeLaravelCLI(ctx, r, env)
			if after.Version != "" && compareStableSemver(after.Version, target) >= 0 {
				return locales.ProjectCreateLaravelCLIUpdateDone(after.Version), nil
			}
			return "", errors.New(locales.ProjectCreateLaravelCLIUpdateVerifyErr(target))
		},
	}, nil
}

func envHome(env sysenv.Env) string {
	if h := env.Get("HOME"); h != "" {
		return h
	}
	return env.Get("USERPROFILE")
}

func normalizeScaffoldPM(pm string) string {
	switch strings.ToLower(strings.TrimSpace(pm)) {
	case "pnpm", "npm", "bun", "yarn":
		return strings.ToLower(strings.TrimSpace(pm))
	default:
		return "pnpm"
	}
}

func jsCreateArgv(pm, pkg, name string, flags ...string) []string {
	pm = normalizeScaffoldPM(pm)
	if pm == "npm" {
		argv := []string{"npm", "create", "--yes", pkg, name}
		if len(flags) > 0 {
			argv = append(argv, "--")
			argv = append(argv, flags...)
		}
		return argv
	}
	argv := []string{pm, "create", pkg, name}
	return append(argv, flags...)
}

func jsDlxArgv(pm, pkg string, args ...string) []string {
	pm = normalizeScaffoldPM(pm)
	switch pm {
	case "npm":
		return append([]string{"npx", "--yes", pkg}, args...)
	case "yarn":
		return append([]string{"yarn", "dlx", pkg}, args...)
	case "bun":
		return append([]string{"bunx", pkg}, args...)
	default:
		return append([]string{"pnpm", "dlx", pkg}, args...)
	}
}

// ScaffoldPreviewArgv returns the non-interactive command argv shown live in
// the New project dialog (using "laravel" as the display executable for Laravel).
func ScaffoldPreviewArgv(req ScaffoldRequest) ([]string, error) {
	steps, err := buildScaffoldSteps(req, "laravel", "")
	if err != nil || len(steps) == 0 {
		return nil, err
	}
	return steps[0].Argv, nil
}

// ScaffoldInteractiveArgv returns the minimal official CLI command suitable for
// launching the framework's own interactive wizard in the user's terminal.
func ScaffoldInteractiveArgv(req ScaffoldRequest) ([]string, error) {
	fw, ok := FindScaffoldFramework(req.FrameworkID)
	if !ok {
		return nil, fmt.Errorf("unknown framework %q", req.FrameworkID)
	}
	name := strings.TrimSpace(req.Name)
	pm := normalizeScaffoldPM(req.PackageManager)
	switch fw.ID {
	case "laravel-php":
		argv := []string{"laravel", "new"}
		if name != "" {
			argv = append(argv, name)
		}
		return append(argv, "--php"), nil
	case "laravel-go":
		argv := []string{"laravel", "new"}
		if name != "" {
			argv = append(argv, name)
		}
		return append(argv, "--go"), nil
	case "laravel-rust":
		argv := []string{"laravel", "new"}
		if name != "" {
			argv = append(argv, name)
		}
		return append(argv, "--rust"), nil
	case "nextjs":
		if name != "" {
			return jsDlxArgv(pm, "create-next-app@latest", name), nil
		}
		return jsDlxArgv(pm, "create-next-app@latest"), nil
	case "nuxt":
		if name != "" {
			return jsCreateArgv(pm, "nuxt@latest", name), nil
		}
		return []string{pm, "create", "nuxt@latest"}, nil
	case "rsbuild":
		if name != "" {
			return jsCreateArgv(pm, "rsbuild@latest", name), nil
		}
		return []string{pm, "create", "rsbuild@latest"}, nil
	case "sveltekit":
		if name != "" {
			return jsDlxArgv(pm, "sv@latest", "create", name), nil
		}
		return jsDlxArgv(pm, "sv@latest", "create"), nil
	case "astro":
		if name != "" {
			return jsCreateArgv(pm, "astro@latest", name), nil
		}
		return []string{pm, "create", "astro@latest"}, nil
	case "tanstack-start":
		if name != "" {
			return jsDlxArgv(pm, "@tanstack/cli@latest", "create", name), nil
		}
		return jsDlxArgv(pm, "@tanstack/cli@latest", "create"), nil
	case "adonisjs":
		if name != "" {
			return jsCreateArgv(pm, "adonisjs@latest", name), nil
		}
		return []string{pm, "create", "adonisjs@latest"}, nil
	case "vite":
		if name != "" {
			return jsCreateArgv(pm, "vite@latest", name), nil
		}
		return []string{pm, "create", "vite@latest"}, nil
	case "hono":
		if name != "" {
			return jsCreateArgv(pm, "hono@latest", name), nil
		}
		return []string{pm, "create", "hono@latest"}, nil
	case "expo":
		if name != "" {
			return jsDlxArgv(pm, "create-expo-app@latest", name), nil
		}
		return jsDlxArgv(pm, "create-expo-app@latest"), nil
	default:
		return nil, fmt.Errorf("unknown framework %q", req.FrameworkID)
	}
}

func buildScaffoldSteps(req ScaffoldRequest, laravelExe, target string) ([]Step, error) {
	fw, ok := FindScaffoldFramework(req.FrameworkID)
	if !ok {
		return nil, fmt.Errorf("unknown framework %q", req.FrameworkID)
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = "my-app"
	}
	pm := normalizeScaffoldPM(req.PackageManager)
	stepEnv := []string{"GIT_TERMINAL_PROMPT=0"}

	var argv []string
	var extra []Step
	switch fw.ID {
	case "laravel-php":
		argv = []string{laravelExe, "new", name, "--php"}
		switch req.StarterKit {
		case "react", "vue", "svelte", "livewire":
			argv = append(argv, "--"+req.StarterKit)
		}
		db := req.Database
		if db == "" {
			db = "sqlite"
		}
		argv = append(argv, "--database", db)
		if req.TestRunner == "phpunit" {
			argv = append(argv, "--phpunit")
		} else {
			argv = append(argv, "--pest")
		}
		if req.Boost {
			argv = append(argv, "--boost")
		} else {
			argv = append(argv, "--no-boost")
		}
		argv = append(argv, "--npm")
	case "laravel-go":
		argv = []string{laravelExe, "new", name, "--go"}
	case "laravel-rust":
		argv = []string{laravelExe, "new", name, "--rust"}
	case "nextjs":
		args := []string{name, "--yes", "--use-" + pm}
		if req.TypeScript {
			args = append(args, "--ts")
		} else {
			args = append(args, "--js")
		}
		if req.Tailwind {
			args = append(args, "--tailwind")
		} else {
			args = append(args, "--no-tailwind")
		}
		switch req.Linter {
		case "biome":
			args = append(args, "--biome")
		case "none":
			args = append(args, "--no-linter")
		default:
			args = append(args, "--eslint")
		}
		if req.ReactCompiler {
			args = append(args, "--react-compiler")
		}
		if req.BuildTool == "rspack" {
			args = append(args, "--rspack")
		}
		if !req.GitInit {
			args = append(args, "--disable-git")
		}
		argv = jsDlxArgv(pm, "create-next-app@latest", args...)
	case "nuxt":
		tpl := req.Template
		if tpl == "" {
			tpl = "minimal"
		}
		flags := []string{"--template", tpl, "--packageManager", pm, "--no-modules"}
		if req.GitInit {
			flags = append(flags, "--gitInit")
		} else {
			flags = append(flags, "--no-gitInit")
		}
		argv = jsCreateArgv(pm, "nuxt@latest", name, flags...)
	case "rsbuild":
		tpl := req.Template
		if tpl == "" {
			tpl = "react-ts"
		}
		flags := []string{"--template", tpl}
		if RsbuildSupportsTools(tpl) {
			var tools []string
			if req.Tailwind {
				tools = append(tools, "tailwindcss")
			}
			switch req.Linter {
			case "rslint", "biome", "eslint":
				tools = append(tools, req.Linter)
			}
			if len(tools) > 0 {
				flags = append(flags, "--tools", strings.Join(tools, ","))
			}
		}
		if !req.GitInit {
			flags = append(flags, "--no-git")
		}
		argv = jsCreateArgv(pm, "rsbuild@latest", name, flags...)
		if target != "" && RsbuildSupportsTools(tpl) {
			extra = append(extra, Step{
				Argv:    []string{pm, "install"},
				Dir:     target,
				Env:     stepEnv,
				Timeout: scaffoldTimeout,
			})
		}
	case "sveltekit":
		tpl := req.Template
		if tpl == "" {
			tpl = "minimal"
		}
		types := "ts"
		if !req.TypeScript {
			types = "jsdoc"
		}
		args := []string{"create", "--template", tpl, "--types", types}
		if req.Tailwind {
			args = append(args, "--add", "tailwindcss=plugins:none")
		} else {
			args = append(args, "--no-add-ons")
		}
		args = append(args, "--install", pm, name)
		argv = jsDlxArgv(pm, "sv@latest", args...)
	case "astro":
		tpl := req.Template
		if tpl == "" {
			tpl = "minimal"
		}
		flags := []string{"--template", tpl}
		if req.Tailwind {
			flags = append(flags, "--add", "tailwind")
		}
		flags = append(flags, "--install", "--no-ai", "--skip-houston", "--yes")
		if req.GitInit {
			flags = append(flags, "--git")
		} else {
			flags = append(flags, "--no-git")
		}
		argv = jsCreateArgv(pm, "astro@latest", name, flags...)
	case "tanstack-start":
		uiFW := req.UIFramework
		if uiFW != "Solid" {
			uiFW = "React"
		}
		args := []string{"create", name, "--package-manager", pm, "--framework", uiFW}
		if req.BuildTool == "rsbuild" {
			args = append(args, "--build-tool", "rsbuild")
		}
		switch req.Linter {
		case "biome", "eslint":
			args = append(args, "--toolchain", req.Linter)
		}
		args = append(args, "-y")
		switch req.Template {
		case "blank":
			args = append(args, "--blank")
		case "router-only":
			args = append(args, "--router-only")
		}
		if !req.GitInit {
			args = append(args, "--no-git")
		}
		argv = jsDlxArgv(pm, "@tanstack/cli@latest", args...)
	case "adonisjs":
		kit := req.StarterKit
		if kit == "" {
			kit = "react"
		}
		flags := []string{"--kit=" + kit, "--pkg=" + pm, "--skip-migrations"}
		if req.GitInit {
			flags = append(flags, "--git-init")
		}
		argv = jsCreateArgv(pm, "adonisjs@latest", name, flags...)
	case "vite":
		tpl := req.Template
		if tpl == "" {
			tpl = "react-ts"
		}
		argv = jsCreateArgv(pm, "vite@latest", name, "--template", tpl, "--no-interactive")
		if target != "" {
			extra = append(extra, Step{
				Argv:    []string{pm, "install"},
				Dir:     target,
				Env:     stepEnv,
				Timeout: scaffoldTimeout,
			})
		}
	case "hono":
		tpl := req.Template
		if tpl == "" {
			tpl = "nodejs"
		}
		argv = jsCreateArgv(pm, "hono@latest", name, "--template", tpl, "--pm", pm, "--install")
	case "expo":
		tpl := req.Template
		if tpl == "" {
			tpl = "default"
		}
		argv = jsDlxArgv(pm, "create-expo-app@latest", name, "--template", tpl, "--yes")
	default:
		return nil, fmt.Errorf("unknown framework %q", req.FrameworkID)
	}

	steps := append([]Step{{
		Argv:    argv,
		Env:     stepEnv,
		Timeout: scaffoldTimeout,
	}}, extra...)
	return steps, nil
}

func checkScaffoldTarget(parent, target string, env sysenv.Env) error {
	info, err := os.Stat(parent)
	if err != nil || !info.IsDir() {
		return errors.New(locales.ProjectCreateErrParent())
	}
	if _, err := os.Lstat(target); err == nil {
		return errors.New(locales.ProjectCreateErrExists(tildeIn(target, env)))
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("check destination %s: %w", target, err)
	}
	return nil
}

func prependPathEnv(env sysenv.Env, extraDir string, base []string) []string {
	if extraDir == "" {
		return base
	}
	cur := env.Get("PATH")
	existing := filepath.SplitList(cur)
	for _, d := range existing {
		if sysenv.SamePath(d, extraDir) {
			return base
		}
	}
	parts := append([]string{extraDir}, existing...)
	return append(slices.Clone(base), "PATH="+strings.Join(parts, string(filepath.ListSeparator)))
}

// ScaffoldPlan builds a reviewed ops.Plan that scaffolds a new framework project
// inside filepath.Join(req.ParentDir, req.Name) without overwriting an existing folder.
// For Laravel (PHP/Go/Rust), if the unified Laravel CLI is not installed yet, the
// plan prepends its official installer step as a separate part.
func ScaffoldPlan(req ScaffoldRequest, env sysenv.Env) (Plan, error) {
	fw, ok := FindScaffoldFramework(req.FrameworkID)
	if !ok {
		return Plan{}, fmt.Errorf("unknown framework %q", req.FrameworkID)
	}
	name := strings.TrimSpace(req.Name)
	if err := ValidateScaffoldName(name); err != nil {
		return Plan{}, err
	}
	home := envHome(env)
	parent := ExpandCloneParent(req.ParentDir, home)
	if parent == "" || !filepath.IsAbs(parent) {
		return Plan{}, errors.New(locales.ProjectCreateErrParent())
	}
	parent = filepath.Clean(parent)
	target := filepath.Join(parent, name)
	if err := checkScaffoldTarget(parent, target, env); err != nil {
		return Plan{}, err
	}

	laravelExe := "laravel"
	var installSteps []Step
	var changes []string
	var parts []int
	restartTerminal := false

	if fw.IsLaravel {
		if found, ok := FindUnifiedLaravelCLI(env); ok {
			laravelExe = found
		} else {
			if steps, ok := laravelCLIInstallSteps(env); ok {
				installSteps = steps
				changes = append(changes, locales.ProjectCreateLaravelCLIInstallChange())
				restartTerminal = true
				if bin := laravelBinPath(home); bin != "" {
					laravelExe = bin
				}
			}
		}
	}

	req.Name = name
	scaffoldSteps, err := buildScaffoldSteps(req, laravelExe, target)
	if err != nil {
		return Plan{}, err
	}
	for i := range scaffoldSteps {
		if scaffoldSteps[i].Dir == "" {
			scaffoldSteps[i].Dir = parent
		}
		if fw.IsLaravel {
			scaffoldSteps[i].Env = prependPathEnv(env, laravelBinDir(home), scaffoldSteps[i].Env)
		}
	}

	var allSteps []Step
	if len(installSteps) > 0 {
		parts = []int{0, len(installSteps)}
		allSteps = append(allSteps, installSteps...)
	}
	allSteps = append(allSteps, scaffoldSteps...)
	changes = append(changes, "+ "+tildeIn(target, env))

	return Plan{
		Title:           locales.ProjectCreatePlanTitle(fw.Name, name),
		Why:             locales.ProjectCreatePlanWhy(fw.Name, tildeIn(parent, env), name),
		Action:          locales.ProjectCreatePlanAction(),
		Env:             slices.Clone(env),
		RestartTerminal: restartTerminal,
		Before: func(context.Context) error {
			return checkScaffoldTarget(parent, target, env)
		},
		Steps:   allSteps,
		Parts:   parts,
		Changes: changes,
		Verify: func(context.Context) (string, error) {
			entries, err := os.ReadDir(target)
			if err != nil || len(entries) == 0 {
				return "", errors.New(locales.ProjectCreateErrEmpty())
			}
			return locales.ProjectCreateDone(name), nil
		},
	}, nil
}
