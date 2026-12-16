package ops

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/sysenv"
)

func TestValidateScaffoldName(t *testing.T) {
	for _, good := range []string{"my-app", "demo_api", "app.v2", "LaravelApp1"} {
		if err := ValidateScaffoldName(good); err != nil {
			t.Errorf("ValidateScaffoldName(%q) unexpected err: %v", good, err)
		}
	}
	for _, bad := range []string{"", " ", ".", "..", ".hidden", "-flag", "a/b", "a\\b", "my app", "foo:bar"} {
		if err := ValidateScaffoldName(bad); err == nil {
			t.Errorf("ValidateScaffoldName(%q) expected error, got nil", bad)
		}
	}
}

func TestScaffoldPlanAllFrameworks(t *testing.T) {
	parent := t.TempDir()
	home := t.TempDir()
	laravelBin := laravelBinPath(home)
	if err := os.MkdirAll(filepath.Dir(laravelBin), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(laravelBin, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	env := sysenv.Env{"HOME=" + home, "USERPROFILE=" + home, "PATH=/usr/bin:/bin"}

	cases := []struct {
		name      string
		req       ScaffoldRequest
		wantSteps int
		wantArgv0 []string
	}{
		{
			name: "laravel_php_react_pgsql",
			req: func() ScaffoldRequest {
				r := DefaultScaffoldRequest("laravel-php", "pnpm")
				r.Name = "shop-php"
				r.ParentDir = parent
				r.StarterKit = "react"
				r.Database = "pgsql"
				r.TestRunner = "pest"
				r.Boost = true
				return r
			}(),
			wantSteps: 1,
			wantArgv0: []string{laravelBin, "new", "shop-php", "--php", "--react", "--database", "pgsql", "--pest", "--boost", "--npm"},
		},
		{
			name: "laravel_go",
			req: func() ScaffoldRequest {
				r := DefaultScaffoldRequest("laravel-go", "pnpm")
				r.Name = "shop-go"
				r.ParentDir = parent
				return r
			}(),
			wantSteps: 1,
			wantArgv0: []string{laravelBin, "new", "shop-go", "--go"},
		},
		{
			name: "laravel_rust",
			req: func() ScaffoldRequest {
				r := DefaultScaffoldRequest("laravel-rust", "pnpm")
				r.Name = "shop-rust"
				r.ParentDir = parent
				return r
			}(),
			wantSteps: 1,
			wantArgv0: []string{laravelBin, "new", "shop-rust", "--rust"},
		},
		{
			name: "nextjs_pnpm_biome",
			req: func() ScaffoldRequest {
				r := DefaultScaffoldRequest("nextjs", "pnpm")
				r.Name = "web-next"
				r.ParentDir = parent
				r.Linter = "biome"
				r.GitInit = false
				return r
			}(),
			wantSteps: 1,
			wantArgv0: []string{"pnpm", "dlx", "create-next-app@latest", "web-next", "--yes", "--use-pnpm", "--ts", "--tailwind", "--biome", "--disable-git"},
		},
		{
			name: "nextjs_rspack_react_compiler",
			req: func() ScaffoldRequest {
				r := DefaultScaffoldRequest("nextjs", "pnpm")
				r.Name = "web-next-rc"
				r.ParentDir = parent
				r.BuildTool = "rspack"
				r.ReactCompiler = true
				return r
			}(),
			wantSteps: 1,
			wantArgv0: []string{"pnpm", "dlx", "create-next-app@latest", "web-next-rc", "--yes", "--use-pnpm", "--ts", "--tailwind", "--eslint", "--react-compiler", "--rspack"},
		},
		{
			name: "nuxt_npm_dashdash",
			req: func() ScaffoldRequest {
				r := DefaultScaffoldRequest("nuxt", "npm")
				r.Name = "web-nuxt"
				r.ParentDir = parent
				r.Template = "ui"
				r.GitInit = false
				return r
			}(),
			wantSteps: 1,
			wantArgv0: []string{"npm", "create", "--yes", "nuxt@latest", "web-nuxt", "--", "--template", "ui", "--packageManager", "npm", "--no-modules", "--no-gitInit"},
		},
		{
			name: "nuxt_pnpm_gitinit",
			req: func() ScaffoldRequest {
				r := DefaultScaffoldRequest("nuxt", "pnpm")
				r.Name = "web-nuxt-git"
				r.ParentDir = parent
				return r
			}(),
			wantSteps: 1,
			wantArgv0: []string{"pnpm", "create", "nuxt@latest", "web-nuxt-git", "--template", "minimal", "--packageManager", "pnpm", "--no-modules", "--gitInit"},
		},
		{
			name: "sveltekit_bun",
			req: func() ScaffoldRequest {
				r := DefaultScaffoldRequest("sveltekit", "bun")
				r.Name = "web-svelte"
				r.ParentDir = parent
				r.Template = "demo"
				return r
			}(),
			wantSteps: 1,
			wantArgv0: []string{"bunx", "sv@latest", "create", "--template", "demo", "--types", "ts", "--no-add-ons", "--install", "bun", "web-svelte"},
		},
		{
			name: "sveltekit_tailwind",
			req: func() ScaffoldRequest {
				r := DefaultScaffoldRequest("sveltekit", "pnpm")
				r.Name = "web-svelte-tw"
				r.ParentDir = parent
				r.Tailwind = true
				return r
			}(),
			wantSteps: 1,
			wantArgv0: []string{"pnpm", "dlx", "sv@latest", "create", "--template", "minimal", "--types", "ts", "--add", "tailwindcss=plugins:none", "--install", "pnpm", "web-svelte-tw"},
		},
		{
			name: "astro_pnpm",
			req: func() ScaffoldRequest {
				r := DefaultScaffoldRequest("astro", "pnpm")
				r.Name = "docs-astro"
				r.ParentDir = parent
				r.Template = "blog"
				return r
			}(),
			wantSteps: 1,
			wantArgv0: []string{"pnpm", "create", "astro@latest", "docs-astro", "--template", "blog", "--install", "--no-ai", "--skip-houston", "--yes", "--git"},
		},
		{
			name: "astro_basics_tailwind",
			req: func() ScaffoldRequest {
				r := DefaultScaffoldRequest("astro", "pnpm")
				r.Name = "site-astro"
				r.ParentDir = parent
				r.Template = "basics"
				r.Tailwind = true
				return r
			}(),
			wantSteps: 1,
			wantArgv0: []string{"pnpm", "create", "astro@latest", "site-astro", "--template", "basics", "--add", "tailwind", "--install", "--no-ai", "--skip-houston", "--yes", "--git"},
		},
		{
			name: "tanstack_start_solid",
			req: func() ScaffoldRequest {
				r := DefaultScaffoldRequest("tanstack-start", "pnpm")
				r.Name = "app-tanstack"
				r.ParentDir = parent
				r.Template = "blank"
				r.UIFramework = "Solid"
				return r
			}(),
			wantSteps: 1,
			wantArgv0: []string{"pnpm", "dlx", "@tanstack/cli@latest", "create", "app-tanstack", "--package-manager", "pnpm", "--framework", "Solid", "-y", "--blank"},
		},
		{
			name: "tanstack_start_rsbuild_biome",
			req: func() ScaffoldRequest {
				r := DefaultScaffoldRequest("tanstack-start", "pnpm")
				r.Name = "app-ts-rsbuild"
				r.ParentDir = parent
				r.BuildTool = "rsbuild"
				r.Linter = "biome"
				return r
			}(),
			wantSteps: 1,
			wantArgv0: []string{"pnpm", "dlx", "@tanstack/cli@latest", "create", "app-ts-rsbuild", "--package-manager", "pnpm", "--framework", "React", "--build-tool", "rsbuild", "--toolchain", "biome", "-y"},
		},
		{
			name: "tanstack_start_router_only",
			req: func() ScaffoldRequest {
				r := DefaultScaffoldRequest("tanstack-start", "pnpm")
				r.Name = "spa-tanstack"
				r.ParentDir = parent
				r.Template = "router-only"
				return r
			}(),
			wantSteps: 1,
			wantArgv0: []string{"pnpm", "dlx", "@tanstack/cli@latest", "create", "spa-tanstack", "--package-manager", "pnpm", "--framework", "React", "-y", "--router-only"},
		},
		{
			name: "adonisjs_pnpm",
			req: func() ScaffoldRequest {
				r := DefaultScaffoldRequest("adonisjs", "pnpm")
				r.Name = "api-adonis"
				r.ParentDir = parent
				r.StarterKit = "api"
				return r
			}(),
			wantSteps: 1,
			wantArgv0: []string{"pnpm", "create", "adonisjs@latest", "api-adonis", "--kit=api", "--pkg=pnpm", "--skip-migrations", "--git-init"},
		},
		{
			name: "rsbuild_two_steps",
			req: func() ScaffoldRequest {
				r := DefaultScaffoldRequest("rsbuild", "pnpm")
				r.Name = "app-rsbuild"
				r.ParentDir = parent
				r.Tailwind = true
				r.Linter = "rslint"
				r.GitInit = false
				return r
			}(),
			wantSteps: 2,
			wantArgv0: []string{"pnpm", "create", "rsbuild@latest", "app-rsbuild", "--template", "react-ts", "--tools", "tailwindcss,rslint", "--no-git"},
		},
		{
			name: "rsbuild_tanstack_start_custom_skips_tools_and_install",
			req: func() ScaffoldRequest {
				r := DefaultScaffoldRequest("rsbuild", "pnpm")
				r.Name = "app-rsbuild-ts"
				r.ParentDir = parent
				r.Template = "tanstack-start-react"
				r.Tailwind = true
				r.Linter = "biome"
				return r
			}(),
			wantSteps: 1,
			wantArgv0: []string{"pnpm", "create", "rsbuild@latest", "app-rsbuild-ts", "--template", "tanstack-start-react"},
		},
		{
			name: "vite_two_steps",
			req: func() ScaffoldRequest {
				r := DefaultScaffoldRequest("vite", "pnpm")
				r.Name = "spa-vite"
				r.ParentDir = parent
				r.Template = "vue-ts"
				return r
			}(),
			wantSteps: 2,
			wantArgv0: []string{"pnpm", "create", "vite@latest", "spa-vite", "--template", "vue-ts", "--no-interactive"},
		},
		{
			name: "hono_bun",
			req: func() ScaffoldRequest {
				r := DefaultScaffoldRequest("hono", "bun")
				r.Name = "edge-hono"
				r.ParentDir = parent
				r.Template = "bun"
				return r
			}(),
			wantSteps: 1,
			wantArgv0: []string{"bun", "create", "hono@latest", "edge-hono", "--template", "bun", "--pm", "bun", "--install"},
		},
		{
			name: "expo_npm",
			req: func() ScaffoldRequest {
				r := DefaultScaffoldRequest("expo", "npm")
				r.Name = "mobile-expo"
				r.ParentDir = parent
				r.Template = "tabs"
				return r
			}(),
			wantSteps: 1,
			wantArgv0: []string{"npx", "--yes", "create-expo-app@latest", "mobile-expo", "--template", "tabs", "--yes"},
		},
		{
			name: "laravel_php_livewire_workos_teams_no_node",
			req: func() ScaffoldRequest {
				r := DefaultScaffoldRequest("laravel-php", "pnpm")
				r.Name = "portal-php"
				r.ParentDir = parent
				r.StarterKit = "livewire"
				r.Auth = "workos"
				r.Teams = true
				r.LivewireClass = true
				r.Database = "sqlsrv"
				r.InstallNPM = false
				return r
			}(),
			wantSteps: 1,
			wantArgv0: []string{laravelBin, "new", "portal-php", "--php", "--livewire", "--workos", "--teams", "--livewire-class-components", "--database", "sqlsrv", "--pest", "--boost", "--no-node"},
		},
		{
			name: "nextjs_api_src_cache_no_agents",
			req: func() ScaffoldRequest {
				r := DefaultScaffoldRequest("nextjs", "pnpm")
				r.Name = "api-next"
				r.ParentDir = parent
				r.Preset = "api"
				r.SrcDir = true
				r.CacheComponents = true
				r.AgentsMD = false
				return r
			}(),
			wantSteps: 1,
			wantArgv0: []string{"pnpm", "dlx", "create-next-app@latest", "api-next", "--yes", "--use-pnpm", "--ts", "--tailwind", "--eslint", "--api", "--src-dir", "--cache-components", "--no-agents-md"},
		},
		{
			name: "nuxt_official_modules",
			req: func() ScaffoldRequest {
				r := DefaultScaffoldRequest("nuxt", "pnpm")
				r.Name = "web-nuxt-mods"
				r.ParentDir = parent
				r.AddOns = []string{"fonts", "eslint", "image"}
				return r
			}(),
			wantSteps: 1,
			wantArgv0: []string{"pnpm", "create", "nuxt@latest", "web-nuxt-mods", "--template", "minimal", "--packageManager", "pnpm", "--modules", "eslint,image,fonts", "--gitInit"},
		},
		{
			name: "rsbuild_js_react_compiler_and_addons",
			req: func() ScaffoldRequest {
				r := DefaultScaffoldRequest("rsbuild", "pnpm")
				r.Name = "app-rsbuild-js"
				r.ParentDir = parent
				r.TypeScript = false
				r.ReactCompiler = true
				r.AddOns = []string{"storybook", "prettier", "rstest"}
				return r
			}(),
			wantSteps: 2,
			wantArgv0: []string{"pnpm", "create", "rsbuild@latest", "app-rsbuild-js", "--template", "react-js", "--tools", "react-compiler,prettier,rstest,storybook"},
		},
		{
			name: "sveltekit_addons_and_adapter",
			req: func() ScaffoldRequest {
				r := DefaultScaffoldRequest("sveltekit", "pnpm")
				r.Name = "app-svelte-full"
				r.ParentDir = parent
				r.Tailwind = true
				r.Adapter = "cloudflare"
				r.AddOns = []string{"playwright", "eslint", "prettier", "vitest", "devtools"}
				return r
			}(),
			wantSteps: 1,
			wantArgv0: []string{
				"pnpm", "dlx", "sv@latest", "create", "--template", "minimal", "--types", "ts",
				"--add", "tailwindcss=plugins:none", "eslint", "prettier", "vitest=usages:unit,component", "playwright=demo:no", "devtools=plugins:rolldown,vite,vitest", "sveltekit-adapter=adapter:cloudflare",
				"--install", "pnpm", "app-svelte-full",
			},
		},
		{
			name: "astro_integrations_and_ai_files",
			req: func() ScaffoldRequest {
				r := DefaultScaffoldRequest("astro", "pnpm")
				r.Name = "site-astro-full"
				r.ParentDir = parent
				r.Tailwind = true
				r.UIFramework = "react"
				r.Adapter = "cloudflare"
				r.AddOns = []string{"sitemap", "mdx"}
				r.AgentsMD = true
				return r
			}(),
			wantSteps: 1,
			wantArgv0: []string{"pnpm", "create", "astro@latest", "site-astro-full", "--template", "minimal", "--add", "tailwind,react,mdx,sitemap,cloudflare", "--install", "--skip-houston", "--yes", "--git"},
		},
		{
			name: "tanstack_start_deploy_addons_intent_no_examples",
			req: func() ScaffoldRequest {
				r := DefaultScaffoldRequest("tanstack-start", "pnpm")
				r.Name = "app-ts-full"
				r.ParentDir = parent
				r.Adapter = "cloudflare"
				r.AddOns = []string{"shadcn", "tanstack-query", "better-auth"}
				r.IncludeExamples = false
				r.TanStackIntent = true
				return r
			}(),
			wantSteps: 1,
			wantArgv0: []string{"pnpm", "dlx", "@tanstack/cli@latest", "create", "app-ts-full", "--package-manager", "pnpm", "--framework", "React", "--deployment", "cloudflare", "--add-ons", "tanstack-query,shadcn,better-auth", "-y", "--no-examples", "--intent"},
		},
		{
			name: "vite_js_eslint_devtools",
			req: func() ScaffoldRequest {
				r := DefaultScaffoldRequest("vite", "pnpm")
				r.Name = "spa-vite-js"
				r.ParentDir = parent
				r.TypeScript = false
				r.Linter = "eslint"
				r.DevTools = true
				return r
			}(),
			wantSteps: 2,
			wantArgv0: []string{"pnpm", "create", "vite@latest", "spa-vite-js", "--template", "react", "--eslint", "--devtools", "--no-interactive"},
		},
		{
			name: "hono_aws_lambda",
			req: func() ScaffoldRequest {
				r := DefaultScaffoldRequest("hono", "pnpm")
				r.Name = "fn-hono"
				r.ParentDir = parent
				r.Template = "aws-lambda"
				return r
			}(),
			wantSteps: 1,
			wantArgv0: []string{"pnpm", "create", "hono@latest", "fn-hono", "--template", "aws-lambda", "--pm", "pnpm", "--install"},
		},
		{
			name: "expo_no_agents_md",
			req: func() ScaffoldRequest {
				r := DefaultScaffoldRequest("expo", "pnpm")
				r.Name = "mobile-no-agents"
				r.ParentDir = parent
				r.AgentsMD = false
				return r
			}(),
			wantSteps: 1,
			wantArgv0: []string{"pnpm", "dlx", "create-expo-app@latest", "mobile-no-agents", "--template", "default", "--no-agents-md", "--yes"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p, err := ScaffoldPlan(tc.req, env)
			if err != nil {
				t.Fatalf("ScaffoldPlan: %v", err)
			}
			if len(p.Steps) != tc.wantSteps {
				t.Fatalf("steps = %d, want %d (%+v)", len(p.Steps), tc.wantSteps, p.Steps)
			}
			if !slices.Equal(p.Steps[0].Argv, tc.wantArgv0) {
				t.Fatalf("argv =\n  got:  %q\n  want: %q", p.Steps[0].Argv, tc.wantArgv0)
			}
			if p.Steps[0].Dir != parent {
				t.Fatalf("step[0].Dir = %q, want %q", p.Steps[0].Dir, parent)
			}
			if tc.wantSteps == 2 {
				wantTarget := filepath.Join(parent, tc.req.Name)
				if p.Steps[1].Dir != wantTarget {
					t.Fatalf("step[1].Dir = %q, want %q", p.Steps[1].Dir, wantTarget)
				}
			}
			if inter, err := ScaffoldInteractiveArgv(tc.req); err != nil || len(inter) < 2 {
				t.Fatalf("ScaffoldInteractiveArgv = %q, %v", inter, err)
			}
		})
	}
}

func TestScaffoldPlanPrependsLaravelCLIInstallWhenMissing(t *testing.T) {
	parent := t.TempDir()
	home := t.TempDir()
	env := sysenv.Env{"HOME=" + home, "USERPROFILE=" + home, "PATH=/usr/bin:/bin", "SHELL=/bin/zsh"}

	req := DefaultScaffoldRequest("laravel-rust", "pnpm")
	req.Name = "rust-app"
	req.ParentDir = parent

	p, err := ScaffoldPlan(req, env)
	if err != nil {
		t.Fatalf("ScaffoldPlan: %v", err)
	}
	if !p.RestartTerminal || len(p.Parts) != 2 || len(p.Steps) != 2 {
		t.Fatalf("expected 2-step Laravel CLI install + scaffold plan, got RestartTerminal=%v Parts=%v Steps=%d", p.RestartTerminal, p.Parts, len(p.Steps))
	}
	if p.Steps[0].Edit != nil {
		t.Fatalf("install step should not schedule rc FileEdit (upstream installer edits shell rc files): %+v", p.Steps[0])
	}
	if cmd := Command(p.Steps[0].Shown()); strings.Contains(cmd, `"|"`) {
		t.Fatalf("pipe should not be quoted in Command preview: %s", cmd)
	}
	last := p.Steps[len(p.Steps)-1]
	if last.Argv[0] != laravelBinPath(home) || !slices.Contains(last.Argv, "--rust") {
		t.Fatalf("final scaffold step = %+v", last)
	}
	if !slices.ContainsFunc(last.Env, func(e string) bool { return strings.HasPrefix(e, "PATH=") && strings.Contains(e, laravelBinDir(home)) }) {
		t.Fatalf("expected ~/.laravel/bin in scaffold step PATH: %v", last.Env)
	}
}

func TestScaffoldPlanRejectsExistingDestination(t *testing.T) {
	parent := t.TempDir()
	if err := os.Mkdir(filepath.Join(parent, "taken"), 0o755); err != nil {
		t.Fatal(err)
	}
	req := DefaultScaffoldRequest("vite", "pnpm")
	req.Name = "taken"
	req.ParentDir = parent
	if _, err := ScaffoldPlan(req, sysenv.Env{"HOME=" + parent}); err == nil {
		t.Fatal("expected error when destination directory already exists")
	}
}

func TestParseLaravelCLIVersion(t *testing.T) {
	cases := []struct {
		out  string
		want string
	}{
		{"Laravel CLI 0.5.1\n", "0.5.1"},
		{"Laravel CLI v0.5.2 (abc1234)\n", "0.5.2"},
		{"Laravel Installer 5.14.0\n", ""},
		{"", ""},
		{"Laravel CLI not-a-version\n", ""},
	}
	for _, tc := range cases {
		if got := ParseLaravelCLIVersion(tc.out); got != tc.want {
			t.Errorf("ParseLaravelCLIVersion(%q) = %q, want %q", tc.out, got, tc.want)
		}
	}
}

func TestLaravelCLIStatusHasUpdate(t *testing.T) {
	cases := []struct {
		status LaravelCLIStatus
		want   bool
	}{
		{LaravelCLIStatus{Version: "0.5.1", Latest: "0.5.2"}, true},
		{LaravelCLIStatus{Version: "0.5.2", Latest: "0.5.2"}, false},
		{LaravelCLIStatus{Version: "0.6.0", Latest: "0.5.2"}, false},
		{LaravelCLIStatus{Version: "0.5.1", Latest: "0.6.0-rc.1"}, false},
		{LaravelCLIStatus{Version: "", Latest: "0.5.2"}, false},
		{LaravelCLIStatus{Version: "0.5.1", Latest: ""}, false},
	}
	for _, tc := range cases {
		if got := tc.status.HasUpdate(); got != tc.want {
			t.Errorf("%+v.HasUpdate() = %v, want %v", tc.status, got, tc.want)
		}
	}
}

func TestProbeLaravelCLI(t *testing.T) {
	t.Run("official_install", func(t *testing.T) {
		home := t.TempDir()
		bin := laravelBinPath(home)
		if err := os.MkdirAll(filepath.Dir(bin), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		env := sysenv.Env{"HOME=" + home, "USERPROFILE=" + home, "PATH=/usr/bin:/bin"}
		r := &run.Fake{}
		r.Set(run.Result{Stdout: []byte("Laravel CLI 0.5.1\n")}, nil, bin, "--version")

		got := ProbeLaravelCLI(t.Context(), r, env)
		if got.Path != bin || got.Version != "0.5.1" || got.ManagedBy != "official" {
			t.Fatalf("ProbeLaravelCLI = %+v", got)
		}
	})

	t.Run("mise_shim", func(t *testing.T) {
		home := t.TempDir()
		shimsDir := filepath.Join(home, ".local", "share", "mise", "shims")
		if err := os.MkdirAll(shimsDir, 0o755); err != nil {
			t.Fatal(err)
		}
		binName := filepath.Base(laravelBinPath(home))
		bin := filepath.Join(shimsDir, binName)
		if err := os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		env := sysenv.Env{"HOME=" + home, "USERPROFILE=" + home, "PATH=" + shimsDir}
		r := &run.Fake{}
		r.Set(run.Result{Stdout: []byte("Laravel CLI 0.5.1\n")}, nil, bin, "--version")

		got := ProbeLaravelCLI(t.Context(), r, env)
		if got.Path != bin || got.Version != "0.5.1" || got.ManagedBy != "mise" {
			t.Fatalf("ProbeLaravelCLI = %+v", got)
		}
	})

	t.Run("rejects_legacy_installer_output", func(t *testing.T) {
		home := t.TempDir()
		bin := laravelBinPath(home)
		if err := os.MkdirAll(filepath.Dir(bin), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		env := sysenv.Env{"HOME=" + home, "USERPROFILE=" + home, "PATH=/usr/bin:/bin"}
		r := &run.Fake{}
		r.Set(run.Result{Stdout: []byte("Laravel Installer 5.14.0\n")}, nil, bin, "--version")

		got := ProbeLaravelCLI(t.Context(), r, env)
		if got.Version != "" {
			t.Fatalf("expected empty version for legacy installer, got %+v", got)
		}
	})

	t.Run("missing", func(t *testing.T) {
		home := t.TempDir()
		env := sysenv.Env{"HOME=" + home, "USERPROFILE=" + home, "PATH=/nonexistent"}
		got := ProbeLaravelCLI(t.Context(), &run.Fake{}, env)
		if got.Path != "" || got.Version != "" {
			t.Fatalf("expected empty status, got %+v", got)
		}
	})
}

func TestUpdateLaravelCLIPlan(t *testing.T) {
	home := t.TempDir()
	bin := laravelBinPath(home)
	if err := os.MkdirAll(filepath.Dir(bin), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	env := sysenv.Env{"HOME=" + home, "USERPROFILE=" + home, "PATH=/usr/bin:/bin"}

	t.Run("official_and_verify", func(t *testing.T) {
		r := &run.Fake{}
		r.Set(run.Result{Stdout: []byte("Laravel CLI 0.5.2\n")}, nil, bin, "--version")

		p, err := UpdateLaravelCLIPlan(LaravelCLIStatus{
			Path:      bin,
			Version:   "0.5.1",
			Latest:    "0.5.2",
			ManagedBy: "official",
		}, r, env)
		if err != nil {
			t.Fatalf("UpdateLaravelCLIPlan: %v", err)
		}
		if len(p.Steps) != 1 || len(p.Steps[0].Runs) == 0 {
			t.Fatalf("expected official install step, got %+v", p.Steps)
		}
		msg, err := p.Verify(t.Context())
		if err != nil || !strings.Contains(msg, "0.5.2") {
			t.Fatalf("Verify = %q, %v", msg, err)
		}
	})

	t.Run("verify_fails_when_still_old", func(t *testing.T) {
		r := &run.Fake{}
		r.Set(run.Result{Stdout: []byte("Laravel CLI 0.5.1\n")}, nil, bin, "--version")

		p, err := UpdateLaravelCLIPlan(LaravelCLIStatus{
			Path:      bin,
			Version:   "0.5.1",
			Latest:    "0.5.2",
			ManagedBy: "official",
		}, r, env)
		if err != nil {
			t.Fatalf("UpdateLaravelCLIPlan: %v", err)
		}
		if _, err := p.Verify(t.Context()); err == nil {
			t.Fatal("expected Verify error when version did not advance")
		}
	})

	t.Run("mise", func(t *testing.T) {
		p, err := UpdateLaravelCLIPlan(LaravelCLIStatus{
			Path:      "/Users/dev/.local/share/mise/shims/laravel",
			Version:   "0.5.1",
			Latest:    "0.5.2",
			ManagedBy: "mise",
		}, &run.Fake{}, env)
		if err != nil {
			t.Fatalf("UpdateLaravelCLIPlan(mise): %v", err)
		}
		want := []string{"mise", "upgrade", "--prune", "github:laravel/cli-releases"}
		if len(p.Steps) != 1 || !slices.Equal(p.Steps[0].Argv, want) {
			t.Fatalf("steps = %+v, want %q", p.Steps, want)
		}
	})
}
