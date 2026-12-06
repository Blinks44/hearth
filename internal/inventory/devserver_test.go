package inventory

import (
	"slices"
	"testing"
)

func TestRedactArgs(t *testing.T) {
	in := []string{
		"node",
		"/dev/app/node_modules/.bin/vite",
		"--port=5173",
		"-p",
		"3000",
		"--token=ghp_supersecret123",
		"--api-key",
		"sk-live-secret",
		"DATABASE_URL=postgres://admin:topsecret@localhost:5432/app",
		"REDIS_URL=redis://:secret@localhost:6379/0",
		"https://ghp_xxx@github.com/org/repo.git",
		"OPENAI_API_KEY=sk-12345",
		"Bearer my-jwt-token",
		"-H",
		"Authorization: Bearer tok123",
		"-pSECRET",
	}
	got := RedactArgs(in)
	want := []string{
		"node",
		"/dev/app/node_modules/.bin/vite",
		"--port=5173",
		"-p",
		"3000",
		"--token=[redacted]",
		"--api-key",
		"[redacted]",
		"DATABASE_URL=postgres://admin:[redacted]@localhost:5432/app",
		"REDIS_URL=redis://:[redacted]@localhost:6379/0",
		"https://[redacted]@github.com/org/repo.git",
		"OPENAI_API_KEY=[redacted]",
		"Bearer [redacted]",
		"-H",
		"Authorization: Bearer [redacted]",
		"-p[redacted]",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("RedactArgs:\n got: %q\nwant: %q", got, want)
	}
}

func TestClassifyDevServer(t *testing.T) {
	cases := []struct {
		name string
		l    DatabaseListener
		want DevServerInfo
	}{
		{
			name: "vite",
			l:    DatabaseListener{Process: "node", Port: "5173", Args: []string{"node", "/app/node_modules/.bin/vite", "--port", "5173"}},
			want: DevServerInfo{Kind: "Vite", Role: RoleDevServer, HTTPOpenable: true},
		},
		{
			name: "nextjs",
			l:    DatabaseListener{Process: "node", Port: "3000", Args: []string{"next-server", "(v15.2.0)"}},
			want: DevServerInfo{Kind: "Next.js", Role: RoleDevServer, HTTPOpenable: true},
		},
		{
			name: "uvicorn",
			l:    DatabaseListener{Process: "python3", Port: "8000", Args: []string{"python3", "-m", "uvicorn", "main:app", "--reload"}},
			want: DevServerInfo{Kind: "Uvicorn", Role: RoleDevServer, HTTPOpenable: true},
		},
		{
			name: "postgres",
			l:    DatabaseListener{Process: "postgres", Port: "5432"},
			want: DevServerInfo{Kind: "PostgreSQL", Role: RoleDatabase, HTTPOpenable: false},
		},
		{
			name: "airplay",
			l:    DatabaseListener{Process: "ControlCenter", Port: "5000", Path: "/System/Library/CoreServices/ControlCenter.app/Contents/MacOS/ControlCenter"},
			want: DevServerInfo{Kind: "AirPlay", Role: RoleSystem, HTTPOpenable: false},
		},
		{
			name: "ide_helper",
			l:    DatabaseListener{Process: "Code Helper", Port: "41234", Path: "/Applications/Visual Studio Code.app/Contents/Frameworks/Code Helper.app/Contents/MacOS/Code Helper"},
			want: DevServerInfo{Kind: "", Role: RoleIDE, HTTPOpenable: false},
		},
		{
			name: "raycast_backend",
			l:    DatabaseListener{Process: "node", Port: "7265", Args: []string{"Raycast", "Backend"}},
			want: DevServerInfo{Kind: "", Role: RoleIDE, HTTPOpenable: false},
		},
		{
			name: "kubectl_forward",
			l:    DatabaseListener{Process: "kubectl", Port: "8080", Args: []string{"kubectl", "port-forward", "pod/api", "8080:8080"}},
			want: DevServerInfo{Kind: "kubectl", Role: RoleKubeForward, HTTPOpenable: true},
		},
		{
			name: "kubectl_forward_db",
			l:    DatabaseListener{Process: "kubectl", Port: "5432", Args: []string{"kubectl", "port-forward", "svc/db", "5432:5432"}},
			want: DevServerInfo{Kind: "kubectl", Role: RoleKubeForward, HTTPOpenable: false},
		},
		{
			name: "adonis_ace_serve",
			l:    DatabaseListener{Process: "node", Port: "3333", Args: []string{"node", "ace", "serve", "--hmr"}},
			want: DevServerInfo{Kind: "AdonisJS", Role: RoleDevServer, HTTPOpenable: true},
		},
		{
			name: "adonis_hmr_port_not_openable",
			l:    DatabaseListener{Process: "node", Port: "24678", Args: []string{"node", "ace", "serve", "--hmr"}},
			want: DevServerInfo{Kind: "AdonisJS", Role: RoleDevServer, HTTPOpenable: false},
		},
		{
			name: "laravel_builtin_php_server",
			l:    DatabaseListener{Process: "php", Port: "8000", Args: []string{"/opt/homebrew/bin/php", "-S", "127.0.0.1:8000", "/repo/vendor/laravel/framework/src/Illuminate/Foundation/resources/server.php"}},
			want: DevServerInfo{Kind: "Laravel", Role: RoleDevServer, HTTPOpenable: true},
		},
		{
			name: "rust_target_debug_binary",
			l:    DatabaseListener{Process: "my-api", Port: "8080", Path: "/Users/dev/my-api/target/debug/my-api"},
			want: DevServerInfo{Kind: "Rust", Role: RoleDevServer, HTTPOpenable: true},
		},
		{
			name: "rust_target_debug_deps_ignored",
			l:    DatabaseListener{Process: "build-script", Port: "8080", Path: "/Users/dev/my-api/target/debug/deps/build-script"},
			want: DevServerInfo{Kind: "", Role: RoleOther, HTTPOpenable: true},
		},
		{
			name: "rust_cargo_parent",
			l:    DatabaseListener{Process: "server", Port: "3000", Path: "/tmp/out/server", ParentProcess: "cargo"},
			want: DevServerInfo{Kind: "Rust", Role: RoleDevServer, HTTPOpenable: true},
		},
		{
			name: "go_build_cache_binary",
			l:    DatabaseListener{Process: "main", Port: "8080", Path: "/var/folders/xx/T/go-build123456/b001/exe/main"},
			want: DevServerInfo{Kind: "Go", Role: RoleDevServer, HTTPOpenable: true},
		},
		{
			name: "go_air_parent",
			l:    DatabaseListener{Process: "main", Port: "8080", Path: "/Users/dev/api/tmp/main", ParentProcess: "air"},
			want: DevServerInfo{Kind: "Go", Role: RoleDevServer, HTTPOpenable: true},
		},
		{
			name: "ephemeral_port_unrequested_not_openable",
			l:    DatabaseListener{Process: "node", Port: "56806", Args: []string{"node", "/app/node_modules/.bin/vite", "--port", "5173"}},
			want: DevServerInfo{Kind: "Vite", Role: RoleDevServer, HTTPOpenable: false},
		},
		{
			name: "ephemeral_port_explicitly_requested_openable",
			l:    DatabaseListener{Process: "node", Port: "51234", Args: []string{"node", "/app/node_modules/.bin/vite", "--port", "51234"}},
			want: DevServerInfo{Kind: "Vite", Role: RoleDevServer, HTTPOpenable: true},
		},
		{
			name: "delve_debugger_port_not_openable",
			l:    DatabaseListener{Process: "dlv", Port: "2345", ParentProcess: "go"},
			want: DevServerInfo{Kind: "Go", Role: RoleDevServer, HTTPOpenable: false},
		},
		{
			name: "xdebug_port_not_openable",
			l:    DatabaseListener{Process: "php", Port: "9003", Args: []string{"php", "artisan", "serve"}},
			want: DevServerInfo{Kind: "Laravel", Role: RoleDevServer, HTTPOpenable: false},
		},
		{
			name: "tanstack_devtools_event_bus_not_openable",
			l:    DatabaseListener{Process: "node", Port: "4206", Args: []string{"node", "/repo/node_modules/vite/bin/vite.js", "dev", "--port", "3000"}},
			want: DevServerInfo{Kind: "Vite", Role: RoleDevServer, HTTPOpenable: false},
		},
		{
			name: "vite_plus_vp_dev",
			l:    DatabaseListener{Process: "node", Port: "5173", Args: []string{"node", "/repo/node_modules/vite-plus/bin/vp", "dev"}},
			want: DevServerInfo{Kind: "Vite", Role: RoleDevServer, HTTPOpenable: true},
		},
		{
			name: "nuxt_pnpm_resolved_bin",
			l:    DatabaseListener{Process: "node", Port: "3000", Args: []string{"node", "/repo/node_modules/.pnpm/nuxt@4.7.0/node_modules/nuxt/bin/nuxt.mjs", "dev"}},
			want: DevServerInfo{Kind: "Nuxt", Role: RoleDevServer, HTTPOpenable: true},
		},
		{
			name: "astro_pnpm_resolved_bin",
			l:    DatabaseListener{Process: "node", Port: "4321", Args: []string{"node", "/repo/node_modules/.pnpm/astro@7.4.0/node_modules/astro/bin/astro.mjs", "dev"}},
			want: DevServerInfo{Kind: "Astro", Role: RoleDevServer, HTTPOpenable: true},
		},
		{
			name: "expo_pnpm_resolved_bin",
			l:    DatabaseListener{Process: "node", Port: "8081", Args: []string{"node", "/repo/node_modules/.bin/../.pnpm/expo@58.1.1/node_modules/expo/bin/cli", "start"}},
			want: DevServerInfo{Kind: "Expo", Role: RoleDevServer, HTTPOpenable: true},
		},
		{
			name: "laravel_go_air_binary",
			l:    DatabaseListener{Process: "server", Port: "8000", Path: "/repo/storage/framework/air/server"},
			want: DevServerInfo{Kind: "Go", Role: RoleDevServer, HTTPOpenable: true},
		},
		{
			name: "windows_vite_backslashes",
			l:    DatabaseListener{Process: "node.exe", Port: "5173", Path: `C:\Users\dev\AppData\Local\mise\shims\node.exe`, Args: []string{"node", `C:\Users\dev\code\live-vite\node_modules\.bin\..\vite\bin\vite.js`}},
			want: DevServerInfo{Kind: "Vite", Role: RoleDevServer, HTTPOpenable: true},
		},
		{
			name: "windows_next_backslashes",
			l:    DatabaseListener{Process: "node.exe", Port: "3000", Path: `C:\Program Files\nodejs\node.exe`, Args: []string{"node", `C:\Users\dev\code\web\node_modules\next\dist\bin\next`, "dev"}},
			want: DevServerInfo{Kind: "Next.js", Role: RoleDevServer, HTTPOpenable: true},
		},
		{
			name: "rsbuild_linux_node_mainthread",
			l: DatabaseListener{
				Process: "node-MainThread",
				Port:    "3000",
				Path:    "/home/dev/.local/share/mise/installs/node/22/bin/node",
				Args:    []string{"node", "/work/app/node_modules/.bin/../.pnpm/@rsbuild+core@2.3.8/node_modules/@rsbuild/core/bin/rsbuild.js"},
			},
			want: DevServerInfo{Kind: "Rsbuild", Role: RoleDevServer, HTTPOpenable: true},
		},
		{
			name: "node_mainthread_generic_fallback",
			l: DatabaseListener{
				Process: "node-MainThread",
				Port:    "4000",
				Path:    "/home/dev/.local/share/mise/installs/node/22/bin/node",
				Args:    []string{"node", "server.mjs"},
			},
			want: DevServerInfo{Kind: "Node", Role: RoleDevServer, HTTPOpenable: true},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ClassifyDevServer(tc.l); got != tc.want {
				t.Fatalf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestIsDevRunnerProcess(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		proc string
		path string
		args []string
		want bool
	}{
		{name: "pnpm", proc: "pnpm", path: "/opt/homebrew/bin/pnpm", args: []string{"pnpm", "run", "dev"}, want: true},
		{name: "turbo", proc: "turbo", path: "/repo/node_modules/@turbo/darwin-arm64/bin/turbo", args: []string{"turbo", "run", "dev"}, want: true},
		{name: "cargo", proc: "cargo", path: "/Users/me/.cargo/bin/cargo", args: []string{"cargo", "run"}, want: true},
		{name: "air", proc: "air", path: "/Users/me/go/bin/air", args: []string{"air"}, want: true},
		{name: "composer", proc: "composer", path: "/opt/homebrew/bin/composer", args: []string{"composer", "dev"}, want: true},
		{name: "laravel_cli", proc: "laravel", path: "/Users/me/.laravel/bin/laravel", args: []string{"laravel", "dev"}, want: true},
		{name: "vp_cli", proc: "vp", path: "/repo/node_modules/.bin/vp", args: []string{"vp", "dev"}, want: true},
		{name: "sh_dash_c", proc: "sh", path: "/bin/sh", args: []string{"sh", "-c", "turbo run dev"}, want: true},
		{name: "interactive_zsh", proc: "-zsh", path: "/bin/zsh", args: []string{"-zsh"}, want: false},
		{name: "plain_zsh", proc: "zsh", path: "/bin/zsh", args: []string{"zsh"}, want: false},
		{name: "webstorm_app", proc: "webstorm", path: "/Applications/WebStorm.app/Contents/MacOS/webstorm", args: []string{"/Applications/WebStorm.app/Contents/MacOS/webstorm"}, want: false},
		{name: "ghostty", proc: "ghostty", path: "/Applications/Ghostty.app/Contents/MacOS/ghostty", args: []string{"ghostty"}, want: false},
		{name: "tmux", proc: "tmux", path: "/opt/homebrew/bin/tmux", args: []string{"tmux"}, want: false},
		{name: "hearth", proc: "hearth", path: "/Applications/Hearth.app/Contents/MacOS/hearth", args: []string{"hearth"}, want: false},
		{name: "launchd", proc: "launchd", path: "/sbin/launchd", args: []string{"/sbin/launchd"}, want: false},
		{name: "docker", proc: "docker", path: "/usr/local/bin/docker", args: []string{"docker"}, want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := IsDevRunnerProcess(tc.proc, tc.path, tc.args); got != tc.want {
				t.Fatalf("IsDevRunnerProcess(%q, %q, %v) = %v, want %v", tc.proc, tc.path, tc.args, got, tc.want)
			}
		})
	}
}

func TestReconcileDatabaseListeners(t *testing.T) {
	t.Parallel()
	d := &DatabaseState{
		Servers: []Database{
			{Kind: "PostgreSQL", Name: "PostgreSQL", Path: "/opt/homebrew/Cellar/postgresql@16/16.4/bin/postgres", Source: "brew", Status: ""},
			{Kind: "Redis", Name: "Redis", Path: "/opt/homebrew/Cellar/redis/7.4.0/bin/redis-server", Source: "brew", Status: "stopped"},
			{Kind: "MongoDB", Name: "MongoDB", Path: "/opt/homebrew/Cellar/mongodb-community/8.0/bin/mongod", Source: "brew", Status: "stopped"},
		},
		Listeners: []DatabaseListener{
			{Process: "postgres", Port: "5432", Path: "/opt/homebrew/Cellar/postgresql@16/16.4/bin/postgres"},
			{Process: "redis-server", Port: "6379"},
		},
	}
	ReconcileDatabaseListeners(d)

	if d.Servers[0].Status != "running" || len(d.Servers[0].Ports) != 1 || d.Servers[0].Ports[0] != "5432" {
		t.Errorf("postgres server = %+v, want running on 5432", d.Servers[0])
	}
	if d.Servers[1].Status != "running" || len(d.Servers[1].Ports) != 1 || d.Servers[1].Ports[0] != "6379" {
		t.Errorf("redis server = %+v, want running on 6379", d.Servers[1])
	}
	if d.Servers[2].Status != "stopped" || len(d.Servers[2].Ports) != 0 {
		t.Errorf("mongo server = %+v, want stopped with no ports", d.Servers[2])
	}
}

func TestReconcileLiveDatabaseListeners(t *testing.T) {
	t.Parallel()
	makeState := func(listeners []DatabaseListener) *DatabaseState {
		return &DatabaseState{
			Servers: []Database{
				{Kind: "PostgreSQL", Name: "PostgreSQL", Path: "/opt/homebrew/Cellar/postgresql@16/16.4/bin/postgres", Source: "brew", Status: "running", Ports: []string{"5432"}},
				{Kind: "Redis", Name: "Redis", Path: "/opt/homebrew/Cellar/redis/7.4.0/bin/redis-server", Source: "brew", Status: "stopped"},
				{Kind: "MySQL", Name: "MySQL", Path: "/opt/homebrew/bin/mysqld", Source: "brew", Status: "running"}, // Unix socket / root-owned: no observed TCP port
				{Kind: "MariaDB", Name: "MariaDB", Source: "docker", Status: "running", Ports: []string{"3309"}},
			},
			Listeners: listeners,
		}
	}

	// Probe failed (listenersComplete=false): never demote previously running servers.
	incomplete := makeState(nil)
	ReconcileLiveDatabaseListeners(incomplete, false)
	if incomplete.Servers[0].Status != "running" || !slices.Equal(incomplete.Servers[0].Ports, []string{"5432"}) {
		t.Fatalf("incomplete probe demoted postgres: %+v", incomplete.Servers[0])
	}

	// Complete probe with postgres stopped and redis started: postgres demotes to stopped,
	// redis promotes to running, socket-only MySQL and Docker MariaDB stay untouched.
	live := makeState([]DatabaseListener{
		{Process: "redis-server", Port: "6379", Path: "/opt/homebrew/Cellar/redis/7.4.0/bin/redis-server"},
	})
	ReconcileLiveDatabaseListeners(live, true)
	if live.Servers[0].Status != "stopped" || len(live.Servers[0].Ports) != 0 {
		t.Errorf("stopped postgres = %+v, want stopped with no ports", live.Servers[0])
	}
	if live.Servers[1].Status != "running" || !slices.Equal(live.Servers[1].Ports, []string{"6379"}) {
		t.Errorf("started redis = %+v, want running on 6379", live.Servers[1])
	}
	if live.Servers[2].Status != "running" {
		t.Errorf("socket-only mysql = %+v, want running preserved", live.Servers[2])
	}
	if live.Servers[3].Status != "running" || !slices.Equal(live.Servers[3].Ports, []string{"3309"}) {
		t.Errorf("docker mariadb = %+v, want running untouched", live.Servers[3])
	}
}

func TestRedactLogLine(t *testing.T) {
	t.Parallel()
	cases := []struct {
		in   string
		want string
	}{
		{
			in:   "connecting to postgres://admin:s3cr3tPass@localhost:5432/app",
			want: "connecting to postgres://admin:[redacted]@localhost:5432/app",
		},
		{
			in:   "Authorization: Bearer super_secret_token_12345",
			want: "Authorization: Bearer [redacted]",
		},
		{
			in:   "started with API_KEY=abcd1234 --env=development",
			want: "started with API_KEY=[redacted] --env=development",
		},
		{
			in:   "loaded key sk-proj1234567890abcdef and ghp_1234567890abcdefghij1234",
			want: "loaded key [redacted] and [redacted]",
		},
		{
			in:   "GET /api/health 200 2ms",
			want: "GET /api/health 200 2ms",
		},
	}
	for _, tc := range cases {
		if got := RedactLogLine(tc.in); got != tc.want {
			t.Errorf("RedactLogLine(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
