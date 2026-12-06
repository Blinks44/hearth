package detect

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/sysenv"
)

func TestDatabaseLocationsDarwin(t *testing.T) {
	patterns := databaseGlobs(sysenv.Env{"HOMEBREW_PREFIX=/test/brew"}, "postgres")
	if !strings.Contains(strings.Join(patterns, ":"), "/test/brew/Cellar/*/*/bin/postgres") || !strings.Contains(strings.Join(patterns, ":"), "Postgres.app") {
		t.Fatal(patterns)
	}
}

func TestDatabaseListenersDarwin(t *testing.T) {
	got := databaseLsof("p812\ncpostgres\nu501\nn127.0.0.1:5432\nn[::1]:5433\np815\ncredis-server\nu0\nn*:6379\n", "501")
	if len(got) != 3 || got[0].Port != "5432" || got[1].Address != "[::1]" || !got[1].Own || got[2].Process != "redis-server" || got[2].PID != "815" || got[2].Own {
		t.Fatal(got)
	}
}

func TestListenerProcessesDarwin(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "lsof")
	fakeExe(t, exe)
	r := &run.Fake{}
	r.Stdout("p4312\ncnode\nu501\nn*:5173\nn[::]:5173\np90\ncControlCenter\nu501\nn*:5000\n", exe, "+c0", "-nP", "-iTCP", "-sTCP:LISTEN", "-Fpcun")
	r.Set(run.Result{ExitCode: 1, Stdout: []byte("p4312\nfcwd\nn/Users/me/dev/shop\nftxt\nn/opt/homebrew/bin/node\nftxt\nn/usr/lib/dyld\np90\nfcwd\nn/\nftxt\nn/System/Library/CoreServices/ControlCenter.app/Contents/MacOS/ControlCenter\n")}, nil,
		exe, "-a", "-p", "4312,90", "-d", "cwd,txt", "-Fpfn")
	d := &inventory.DatabaseState{}
	databaseListeners(t.Context(), r, sysenv.Env{"PATH=" + dir}, d)
	if len(d.Listeners) != 3 || d.Listeners[1].Path != "/opt/homebrew/bin/node" || len(d.Listeners[1].Dirs) != 1 || d.Listeners[1].Dirs[0] != "/Users/me/dev/shop" ||
		!strings.HasPrefix(d.Listeners[2].Path, "/System/") || d.Listeners[2].Dirs != nil {
		t.Fatal(d.Listeners)
	}
}

func TestDatabaseNoListenersDarwin(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "lsof")
	fakeExe(t, exe)
	r := &run.Fake{}
	r.Set(run.Result{ExitCode: 1}, nil, exe, "+c0", "-nP", "-iTCP", "-sTCP:LISTEN", "-Fpcun")
	d := &inventory.DatabaseState{}
	databaseListeners(t.Context(), r, sysenv.Env{"PATH=" + dir}, d)
	if len(d.Warnings) != 0 || len(d.Listeners) != 0 {
		t.Fatal(d)
	}
}

func TestParseDarwinPSPGID(t *testing.T) {
	raw := "  4769  4760  4678  1.4  145408  05:12 /opt/homebrew/bin/node /repo/node_modules/.bin/rsbuild dev\n"
	meta := parseDarwinPS(raw)
	m, ok := meta["4769"]
	if !ok {
		t.Fatalf("missing pid 4769 in %+v", meta)
	}
	if m.ppid != "4760" || m.pgid != "4678" || m.cpu != 1.4 || m.mem != 145408*1024 {
		t.Fatalf("unexpected psMeta: %+v", m)
	}
	if len(m.args) < 2 || !strings.HasSuffix(m.args[1], "rsbuild") {
		t.Fatalf("unexpected args: %+v", m.args)
	}
}

func TestParseDarwinParentMapAndAncestors(t *testing.T) {
	raw := "" +
		"    1     0     1   0 /sbin/launchd\n" +
		" 27716     1 27716 501 /opt/homebrew/bin/pnpm run dev:docs\n" +
		" 27740 27716 27716 501 node /repo/node_modules/.bin/turbo\n" +
		" 27780 27740 27716 501 /usr/local/bin/turbo run dev\n" +
		" 27803 27780 27803 501 /usr/local/bin/node /repo/node_modules/.bin/rspress dev\n"
	procs := parseDarwinProcTable(raw)
	parents := make(map[string]string, len(procs))
	for pid, p := range procs {
		parents[pid] = p.ppid
	}
	got := walkAncestorPIDs("27803", parents, 12)
	want := []string{"27780", "27740", "27716"}
	if len(got) != len(want) {
		t.Fatalf("walkAncestorPIDs got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("walkAncestorPIDs[%d] = %q, want %q", i, got[i], want[i])
		}
	}
	if procs["27716"].name != "pnpm" || procs["27780"].name != "turbo" {
		t.Fatalf("unexpected parent names: %+v", procs)
	}
}

func TestFindDarwinRunnerRoot(t *testing.T) {
	raw := "" +
		"    1     0     1   0 /sbin/launchd\n" +
		" 2368     1  2368 501 /Applications/WebStorm.app/Contents/MacOS/webstorm\n" +
		"37116  2368 37116 501 /opt/homebrew/bin/pnpm run dev:docs\n" +
		"37120 37116 37116 501 /opt/homebrew/bin/pnpm\n" +
		"37121 37120 37116 501 sh -c turbo run dev -F docs -F react\n" +
		"37122 37121 37116 501 /opt/homebrew/bin/node /repo/node_modules/.bin/turbo run dev\n" +
		"37130 37122 37116 501 /repo/node_modules/@turbo/darwin-arm64/bin/turbo run dev\n" +
		"37150 37130 37150 501 /opt/homebrew/bin/node /repo/node_modules/.bin/rspress dev\n" +
		"40000     1 40000 501 -zsh\n" +
		"40010 40000 40010 501 /Users/me/project/target/debug/my-api\n" +
		"41000 40000 41000 501 /opt/homebrew/bin/cargo run\n" +
		"41010 41000 41000 501 /Users/me/project/target/debug/my-api\n"
	procs := parseDarwinProcTable(raw)

	// WebStorm -> pnpm -> sh -c -> turbo -> rspress: stops at pnpm (group leader), never crosses WebStorm.
	runner, leader, groupPID := findDarwinRunnerRoot("37150", "501", "99999", procs)
	if runner != "37116" || !leader || groupPID != "" {
		t.Fatalf("webstorm turbo chain: got runner=%q leader=%v group=%q, want 37116 true ''", runner, leader, groupPID)
	}

	// Direct interactive shell child: must NOT select -zsh as runner.
	runner, leader, groupPID = findDarwinRunnerRoot("40010", "501", "99999", procs)
	if runner != "" || leader || groupPID != "" {
		t.Fatalf("interactive shell child: got runner=%q leader=%v group=%q, want empty false empty", runner, leader, groupPID)
	}

	// Interactive shell -> cargo run -> target/debug/my-api: stops at cargo, not zsh.
	runner, leader, groupPID = findDarwinRunnerRoot("41010", "501", "99999", procs)
	if runner != "41000" || !leader || groupPID != "" {
		t.Fatalf("cargo run chain: got runner=%q leader=%v group=%q, want 41000 true ''", runner, leader, groupPID)
	}
}

func TestFindDarwinRunnerRootMultiGroupWrappers(t *testing.T) {
	// Real Laravel PHP 13 (@laravel/multiplex under composer) and pnpm v12 (sh -c own pgrp).
	raw := "" +
		"    1     0     1   0 /sbin/launchd\n" +
		"50000     1 50000 501 /bin/zsh\n" +
		"50100 50000 50000 501 /opt/homebrew/bin/php /opt/homebrew/bin/composer run dev\n" +
		"50110 50100 50000 501 /opt/homebrew/bin/php artisan dev\n" +
		"50120 50110 50000 501 /opt/homebrew/bin/pnpm dlx @laravel/multiplex\n" +
		"50130 50120 50130 501 /opt/homebrew/bin/node /Users/dev/Library/Caches/pnpm/dlx/abc/node_modules/@laravel/multiplex/dist/cli.js\n" +
		"50140 50130 50140 501 /opt/homebrew/bin/php artisan serve\n" +
		"50150 50140 50140 501 /opt/homebrew/bin/php -S 127.0.0.1:8000 /repo/vendor/laravel/framework/src/Illuminate/Foundation/resources/server.php\n" +
		"50160 50130 50160 501 /opt/homebrew/bin/pnpm run dev\n" +
		"50170 50160 50170 501 sh -c vp dev\n" +
		"50180 50170 50170 501 /opt/homebrew/bin/node /repo/node_modules/vite-plus/bin/vp dev\n" +
		"60100 50000 50000 501 /opt/homebrew/bin/pnpm run dev\n" +
		"60110 60100 60110 501 sh -c tsx watch src/index.ts\n" +
		"60120 60110 60110 501 /opt/homebrew/bin/node /repo/node_modules/.bin/tsx watch src/index.ts\n" +
		"60130 60120 60110 501 /opt/homebrew/bin/node src/index.ts\n"
	procs := parseDarwinProcTable(raw)

	// Laravel PHP php -S: top runner is composer (50100), highest intermediate group leader is @laravel/multiplex (50130).
	runner, leader, groupPID := findDarwinRunnerRoot("50150", "501", "99999", procs)
	if runner != "50100" || leader || groupPID != "50130" {
		t.Fatalf("laravel php -S: got runner=%q leader=%v group=%q, want 50100 false 50130", runner, leader, groupPID)
	}

	// Laravel PHP companion vp dev: shares exact same top runner (50100) and multiplex group (50130).
	runner, leader, groupPID = findDarwinRunnerRoot("50180", "501", "99999", procs)
	if runner != "50100" || leader || groupPID != "50130" {
		t.Fatalf("laravel vp dev: got runner=%q leader=%v group=%q, want 50100 false 50130", runner, leader, groupPID)
	}

	// pnpm v12 -> sh -c (new pgrp 60110) -> tsx watch -> node: top runner is pnpm (60100), sub-group is sh (60110).
	runner, leader, groupPID = findDarwinRunnerRoot("60130", "501", "99999", procs)
	if runner != "60100" || leader || groupPID != "60110" {
		t.Fatalf("pnpm v12 tsx chain: got runner=%q leader=%v group=%q, want 60100 false 60110", runner, leader, groupPID)
	}
}
