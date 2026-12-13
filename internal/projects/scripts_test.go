package projects

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestReadScriptsPackageJSONAndMakefile(t *testing.T) {
	dir := t.TempDir()
	mustWrite := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	mustWrite("pnpm-lock.yaml", "lockfileVersion: '9.0'\n")
	mustWrite("package.json", `{
  "scripts": {
    "prebuild": "echo pre",
    "build": "vite build",
    "dev": "vite --port 5173",
    "test": "vitest run",
    "lint": "eslint ."
  }
}`)
	mustWrite("Makefile", `.PHONY: all check
check:
	go test ./...
serve:
	python3 -m http.server
`)
	mustWrite("mise.toml", `[tasks]
watch = "air"
_private = "echo hidden"
`)

	p := Read(dir)
	if len(p.Scripts) < 5 {
		t.Fatalf("expected >=5 scripts, got %+v", p.Scripts)
	}
	// "dev" must be sorted first and use pnpm.
	first := p.Scripts[0]
	if first.Name != "dev" || !first.Dev || !slices.Equal(first.Argv, []string{"pnpm", "run", "dev"}) {
		t.Fatalf("unexpected first script: %+v", first)
	}
	// prebuild and _private must be excluded.
	for _, s := range p.Scripts {
		if s.Name == "prebuild" || s.Name == "_private" {
			t.Fatalf("unexpected script included: %+v", s)
		}
	}
	// Makefile "serve" and mise.toml "watch" should be Dev scripts.
	if !slices.ContainsFunc(p.Scripts, func(s Script) bool {
		return s.Name == "serve" && s.Source == "Makefile" && s.Dev && slices.Equal(s.Argv, []string{"make", "serve"})
	}) {
		t.Fatalf("missing Makefile serve script in %+v", p.Scripts)
	}
	if !slices.ContainsFunc(p.Scripts, func(s Script) bool {
		return s.Name == "watch" && s.Source == "mise.toml" && s.Dev && slices.Equal(s.Argv, []string{"mise", "run", "watch"})
	}) {
		t.Fatalf("missing mise.toml watch script in %+v", p.Scripts)
	}
}

func TestReadScriptsGoFallback(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/app\ngo 1.24\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\nfunc main(){}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	p := Read(dir)
	if len(p.Scripts) != 1 || p.Scripts[0].Name != "run" || !slices.Equal(p.Scripts[0].Argv, []string{"go", "run", "."}) {
		t.Fatalf("unexpected Go fallback scripts: %+v", p.Scripts)
	}
}

func TestReadScriptsYarnAndFlagPrefix(t *testing.T) {
	dir := t.TempDir()
	mustWrite := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	mustWrite("yarn.lock", "")
	mustWrite("package.json", `{
  "scripts": {
    "add": "echo shadow",
    "--eval": "echo bad"
  }
}`)
	mustWrite("mise.toml", `[tasks]
"-bad" = "echo nope"
ok = "echo ok"
`)
	p := Read(dir)
	for _, s := range p.Scripts {
		if s.Name == "--eval" || s.Name == "-bad" {
			t.Fatalf("flag-like script should be skipped: %+v", s)
		}
	}
	if !slices.ContainsFunc(p.Scripts, func(s Script) bool {
		return s.Name == "add" && slices.Equal(s.Argv, []string{"yarn", "run", "add"})
	}) {
		t.Fatalf("expected yarn run add, got %+v", p.Scripts)
	}
}

func TestReadScriptsDescriptionsAndInteractive(t *testing.T) {
	dir := t.TempDir()
	makefile := `up: ## Start Docker stack
	docker compose up -d
shell: ## Open interactive container shell
	docker compose exec -it app sh
plain:
	echo hi
`
	if err := os.WriteFile(filepath.Join(dir, "Makefile"), []byte(makefile), 0o600); err != nil {
		t.Fatal(err)
	}
	p := Read(dir)
	var up, sh, plain *Script
	for i := range p.Scripts {
		s := &p.Scripts[i]
		switch s.Name {
		case "up":
			up = s
		case "shell":
			sh = s
		case "plain":
			plain = s
		}
	}
	if up == nil || up.Description != "Start Docker stack" || up.Interactive {
		t.Fatalf("up script = %+v", up)
	}
	if sh == nil || sh.Description != "Open interactive container shell" || !sh.Interactive {
		t.Fatalf("shell script = %+v, want interactive with description", sh)
	}
	if plain == nil || plain.Description != "" || plain.Interactive {
		t.Fatalf("plain script = %+v", plain)
	}
}

func TestReadComposerScripts(t *testing.T) {
	dir := t.TempDir()
	mustWrite := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	mustWrite("artisan", "#!/usr/bin/env php\n")
	mustWrite("composer.json", `{
  "require": { "laravel/framework": "^13.0" },
  "scripts": {
    "dev": [
      "Composer\\Config::disableProcessTimeout",
      "@php artisan dev"
    ],
    "test": "@php artisan test",
    "post-autoload-dump": [
      "@php artisan package:discover"
    ]
  }
}`)
	mustWrite("package.json", `{
  "scripts": {
    "dev": "vp dev",
    "build": "vp build"
  }
}`)

	p := Read(dir)
	if p.Framework != "Laravel" {
		t.Fatalf("Framework = %q, want Laravel", p.Framework)
	}
	if len(p.Scripts) == 0 {
		t.Fatalf("expected scripts, got none")
	}
	// composer.json "dev" must sort ahead of package.json "dev".
	first := p.Scripts[0]
	if first.Source != "composer.json" || first.Name != "dev" || !first.Dev ||
		first.Command != "php artisan dev" || !slices.Equal(first.Argv, []string{"composer", "run", "dev"}) {
		t.Fatalf("first script = %+v, want composer.json dev", first)
	}
	for _, s := range p.Scripts {
		if s.Name == "post-autoload-dump" {
			t.Fatalf("lifecycle hook should be skipped: %+v", s)
		}
	}
}

func TestDetectProjectFramework(t *testing.T) {
	cases := []struct {
		name  string
		files map[string]string
		want  string
	}{
		{
			name: "laravel_php",
			files: map[string]string{
				"composer.json": `{"require":{"laravel/framework":"^13.0"}}`,
				"package.json":  `{"devDependencies":{"vite-plus":"^0.1.0"}}`,
			},
			want: "Laravel",
		},
		{
			name: "laravel_go",
			files: map[string]string{
				"go.mod":       "module demo\n\ngo 1.27\n\nrequire go.laravel.com v0.2.0\n",
				"package.json": `{"devDependencies":{"vite-plus":"^0.1.0"}}`,
			},
			want: "Laravel",
		},
		{
			name: "laravel_rust",
			files: map[string]string{
				"Cargo.toml":   "[package]\nname = \"demo\"\n[dependencies]\nlaravel-rust = \"0.2\"\n",
				"package.json": `{"devDependencies":{"vite-plus":"^0.1.0"}}`,
			},
			want: "Laravel",
		},
		{
			name:  "adonisjs",
			files: map[string]string{"package.json": `{"dependencies":{"@adonisjs/core":"^7.0.0"},"devDependencies":{"vite":"^6.0.0"}}`},
			want:  "AdonisJS",
		},
		{
			name:  "nextjs",
			files: map[string]string{"package.json": `{"dependencies":{"next":"16.5.0"}}`},
			want:  "Next.js",
		},
		{
			name:  "nuxt",
			files: map[string]string{"package.json": `{"dependencies":{"nuxt":"^4.7.0"}}`},
			want:  "Nuxt",
		},
		{
			name:  "sveltekit",
			files: map[string]string{"package.json": `{"devDependencies":{"@sveltejs/kit":"^2.0.0","vite":"^7.0.0"}}`},
			want:  "SvelteKit",
		},
		{
			name:  "astro",
			files: map[string]string{"package.json": `{"dependencies":{"astro":"^7.4.0"}}`},
			want:  "Astro",
		},
		{
			name:  "tanstack_start",
			files: map[string]string{"package.json": `{"dependencies":{"@tanstack/react-start":"^1.0.0"},"devDependencies":{"vite":"^7.0.0"}}`},
			want:  "TanStack Start",
		},
		{
			name:  "hono",
			files: map[string]string{"package.json": `{"dependencies":{"hono":"^4.0.0"}}`},
			want:  "Hono",
		},
		{
			name:  "expo",
			files: map[string]string{"package.json": `{"dependencies":{"expo":"~54.0.0"}}`},
			want:  "Expo",
		},
		{
			name:  "rsbuild",
			files: map[string]string{"package.json": `{"scripts":{"dev":"rsbuild"},"devDependencies":{"@rsbuild/core":"^2.3.8"}}`},
			want:  "Rsbuild",
		},
		{
			name:  "vite",
			files: map[string]string{"package.json": `{"devDependencies":{"vite":"^7.0.0"}}`},
			want:  "Vite",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			for name, content := range tc.files {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if got := Read(dir).Framework; got != tc.want {
				t.Fatalf("Framework = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestReadUTF8BOMManifests(t *testing.T) {
	dir := t.TempDir()
	bom := "\xef\xbb\xbf"
	pkg := bom + `{
  "engines": { "node": ">=20" },
  "devDependencies": { "vite": "^7.0.0" },
  "scripts": { "dev": "vite" }
}`
	if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte(pkg), 0o600); err != nil {
		t.Fatal(err)
	}

	p := Read(dir)
	if p.Framework != "Vite" {
		t.Fatalf("Framework = %q, want Vite", p.Framework)
	}
	if !slices.ContainsFunc(p.Scripts, func(s Script) bool {
		return s.Name == "dev" && s.Command == "vite"
	}) {
		t.Fatalf("expected dev script from BOM-prefixed package.json, got %+v", p.Scripts)
	}
	if !slices.ContainsFunc(p.Requirements, func(r Requirement) bool {
		return r.Tool == "node" && r.Want == ">=20"
	}) {
		t.Fatalf("expected node requirement from BOM-prefixed package.json, got %+v", p.Requirements)
	}
}

func TestLaravelDevFallbackScript(t *testing.T) {
	t.Run("laravel_rust_without_root_dev_gets_laravel_dev", func(t *testing.T) {
		dir := t.TempDir()
		mustWrite := func(name, content string) {
			t.Helper()
			if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		mustWrite("Cargo.toml", "[package]\nname = \"demo\"\n[dependencies]\nlaravel-rust = \"0.2\"\n")
		mustWrite("package.json", `{
  "scripts": {
    "dev:server": "cargo run",
    "dev:vite": "vp dev"
  }
}`)
		p := Read(dir)
		if p.Framework != "Laravel" {
			t.Fatalf("Framework = %q, want Laravel", p.Framework)
		}
		if len(p.Scripts) == 0 {
			t.Fatal("expected scripts")
		}
		first := p.Scripts[0]
		if first.Name != "dev" || first.Source != "laravel" || !first.Dev || !slices.Equal(first.Argv, []string{"laravel", "dev"}) {
			t.Fatalf("first script = %+v, want laravel dev fallback", first)
		}
	})

	t.Run("laravel_go_with_package_dev_does_not_duplicate", func(t *testing.T) {
		dir := t.TempDir()
		mustWrite := func(name, content string) {
			t.Helper()
			if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		mustWrite("go.mod", "module demo\n\ngo 1.27\n\nrequire go.laravel.com v0.2.0\n")
		mustWrite("package.json", `{
  "scripts": {
    "dev": "concurrently \"npm:dev:*\"",
    "dev:server": "go run github.com/air-verse/air",
    "dev:vite": "vp dev"
  }
}`)
		p := Read(dir)
		if p.Framework != "Laravel" {
			t.Fatalf("Framework = %q, want Laravel", p.Framework)
		}
		for _, s := range p.Scripts {
			if s.Source == "laravel" {
				t.Fatalf("unexpected laravel fallback when package.json already defines dev: %+v", p.Scripts)
			}
		}
	})
}
