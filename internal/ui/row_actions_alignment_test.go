package ui

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/containerlog"
	"github.com/Blinks44/hearth/internal/docker"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/projects"
	"github.com/Blinks44/hearth/internal/store"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/internal/termbuf"
	"github.com/Blinks44/hearth/locales"
)

func accessButtonsByName(tt *ui.Tester, name string) []ui.Rect {
	var out []ui.Rect
	for _, info := range tt.AccessAll() {
		if info.Name == name && (info.Role == ui.RoleButton || info.Role == ui.RoleMenuButton) {
			out = append(out, info.Bounds)
		}
	}
	return out
}

func assertAlignedColumn(t *testing.T, label string, rects []ui.Rect, wantCount int) float32 {
	t.Helper()
	if len(rects) != wantCount {
		t.Fatalf("%s: got %d buttons, want %d (%+v)", label, len(rects), wantCount, rects)
	}
	x := rects[0].X
	for i, r := range rects {
		if r.X != x {
			t.Fatalf("%s[%d].X = %v, want %v (all=%+v)", label, i, r.X, x, rects)
		}
	}
	return x
}

func TestRowActionsAlignment(t *testing.T) {
	sizes := [][2]int{{1280, 820}, {1000, 680}}

	t.Run("path", func(t *testing.T) {
		a := NewApp()
		a.Home = home
		a.Shell = &fakeShell{}
		a.BuildPlan = func(func(sysenv.Env, ops.Terminal) (ops.Plan, error), func(ops.Plan, error)) {}
		removableSources := []inventory.PathSource{{File: home + "/.zprofile", Line: 2}}
		if runtime.GOOS == "windows" {
			removableSources = append(removableSources, inventory.PathSource{File: ops.UserPathName})
		}
		a.Snapshot = &inventory.Snapshot{
			TerminalPath: []inventory.PathEntry{
				{Dir: home + "/.local/share/mise/shims", Missing: true, Sources: []inventory.PathSource{{File: home + "/.zprofile", Line: 9}}},
				{Dir: "/opt/homebrew/bin", Sources: removableSources},
				{Dir: "/usr/local/bin"},
			},
			GUIPath: []inventory.PathEntry{{Dir: "/usr/local/bin"}},
		}
		a.router.Push("/system/path")
		tt := ui.NewTester(a.View, float32(sizes[0][0]), float32(sizes[0][1]))
		for _, sz := range sizes {
			tt.Resize(float32(sz[0]), float32(sz[1]))
			tt.Advance(time.Second)
			openX := assertAlignedColumn(t, "path open-source", accessButtonsByName(tt, locales.PathOpenSource()), 3)
			copyX := assertAlignedColumn(t, "path copy", accessButtonsByName(tt, locales.CopyPath()), 3)
			moreX := assertAlignedColumn(t, "path more", accessButtonsByName(tt, locales.MoreActions()), 3)
			if !(openX < copyX && copyX < moreX) {
				t.Fatalf("size %v: order open=%v copy=%v more=%v, want open < copy < more", sz, openX, copyX, moreX)
			}
		}
	})

	t.Run("packages", func(t *testing.T) {
		a := NewApp()
		a.Home = home
		a.Shell = &fakeShell{}
		a.BuildPlan = func(func(sysenv.Env, ops.Terminal) (ops.Plan, error), func(ops.Plan, error)) {}
		a.Snapshot = &inventory.Snapshot{Tools: []inventory.ToolState{{Tool: "packages", PackageManagers: []inventory.PackageManager{
			{ID: "brew", Name: "Homebrew", Path: "/opt/homebrew/bin/brew", Prefix: "/opt/homebrew", ReasonsKnown: true, Packages: []inventory.SystemPackage{
				{Name: "amneziavpn", Version: "5.1.1", Kind: "cask", Path: "/opt/homebrew/Caskroom/amneziavpn"},
				{Name: "brotli", Version: "1.2.1", Kind: "formula", Path: "/opt/homebrew/Cellar/brotli/1.2.1", Dependency: true},
				{Name: "node", Version: "24.0.0", Available: "24.1.0", Kind: "formula", Path: "/opt/homebrew/Cellar/node/24.0.0", Dependencies: []string{"brotli"}},
				{Name: "virtual-tool", Version: "1.0.0", Kind: "formula"},
			}},
		}}}}
		a.router.Push(packagesManagerPath("/opt/homebrew/bin/brew"))
		tt := ui.NewTester(a.View, float32(sizes[0][0]), float32(sizes[0][1]))
		for _, sz := range sizes {
			tt.Resize(float32(sz[0]), float32(sz[1]))
			tt.Advance(time.Second)
			lastRow, ok := tt.Find("virtual-tool")
			if !ok {
				t.Fatalf("size %v: missing virtual-tool row", sz)
			}
			inTable := func(rects []ui.Rect) []ui.Rect {
				var out []ui.Rect
				for _, r := range rects {
					if r.Y <= lastRow.Y+lastRow.H+16 {
						out = append(out, r)
					}
				}
				return out
			}
			if more := inTable(accessButtonsByName(tt, locales.MoreActions())); len(more) != 0 {
				t.Fatalf("size %v: expected no ellipsis buttons in packages table, got %+v", sz, more)
			}
			upgradeX := assertAlignedColumn(t, "pkg upgrade", inTable(accessButtonsByName(tt, locales.PkgUpgradeTo("24.1.0"))), 1)
			copyX := assertAlignedColumn(t, "pkg copy", inTable(accessButtonsByName(tt, locales.CopyPath())), 4)
			folderX := assertAlignedColumn(t, "pkg folder", inTable(accessButtonsByName(tt, showInFolder())), 4)
			removeX := assertAlignedColumn(t, "pkg remove", inTable(accessButtonsByName(tt, locales.RemoveEllipsis())), 4)
			if !(upgradeX < copyX && copyX < folderX && folderX < removeX) {
				t.Fatalf("size %v: order upgrade=%v copy=%v folder=%v remove=%v, want upgrade < copy < folder < remove", sz, upgradeX, copyX, folderX, removeX)
			}
		}
	})

	t.Run("ports", func(t *testing.T) {
		a := NewApp()
		a.Home = home
		shop := home + "/dev/shop"
		a.Projects = []projects.Project{{Dir: shop}}
		a.Snapshot = &inventory.Snapshot{Tools: []inventory.ToolState{{Tool: "databases", Databases: &inventory.DatabaseState{
			Servers: []inventory.Database{{Kind: "PostgreSQL", Name: "PostgreSQL", Source: "brew", Status: "running", Service: "postgresql@17"}},
			Listeners: []inventory.DatabaseListener{
				{Address: "0.0.0.0", Port: "631"},
				{Address: "*", Port: "3000", Process: "node", PID: "4312", Path: "/opt/homebrew/bin/node", Dirs: []string{shop + "/web"}, Own: true},
				{Address: "127.0.0.1", Port: "5432", Process: "postgres", PID: "812", Path: "/opt/homebrew/Cellar/postgresql@17/17.2/bin/postgres", Own: true},
			},
		}}}}
		a.router.Push(portsPage)
		tt := ui.NewTester(a.View, float32(sizes[0][0]), float32(sizes[0][1]))
		for _, sz := range sizes {
			tt.Resize(float32(sz[0]), float32(sz[1]))
			tt.Advance(time.Second)
			moreX := assertAlignedColumn(t, "port more", accessButtonsByName(tt, locales.MoreActions()), 3)
			stopX := assertAlignedColumn(t, "port stop", accessButtonsByName(tt, locales.PortsStop()), 3)
			if !(stopX < moreX) {
				t.Fatalf("size %v: stopX=%v should sit left of moreX=%v", sz, stopX, moreX)
			}
			for _, label := range []string{locales.PortsOpenBrowser(), locales.OpenProject()} {
				for _, r := range accessButtonsByName(tt, label) {
					if r.X >= stopX {
						t.Fatalf("size %v: contextual %q at X=%v should sit left of stop X=%v", sz, label, r.X, stopX)
					}
				}
			}
		}
	})

	t.Run("databases", func(t *testing.T) {
		a := NewApp()
		a.Home = home
		a.Shell = &fakeShell{}
		shop := home + "/dev/shop"
		a.Projects = []projects.Project{{Dir: shop}}
		a.Snapshot = &inventory.Snapshot{Tools: []inventory.ToolState{{Tool: "databases", Databases: &inventory.DatabaseState{
			Servers: []inventory.Database{
				{Kind: "PostgreSQL", Name: "PostgreSQL", Version: "17.2", Source: "brew", Status: "running", Service: "postgresql@17", Path: "/opt/homebrew/Cellar/postgresql@17/17.2"},
				{Kind: "Redis", Name: "cache", Version: "redis:7", Source: "docker", Status: "running", Ports: []string{"6379"}, Project: shop},
			},
			Listeners: []inventory.DatabaseListener{
				{Address: "127.0.0.1", Port: "5432", Process: "postgres", PID: "812", Path: "/opt/homebrew/Cellar/postgresql@17/17.2/bin/postgres", Own: true},
				{Address: "127.0.0.1", Port: "6379", Process: "docker", PID: "900", Own: true},
			},
		}}}}
		a.router.Push("/tools/databases")
		tt := ui.NewTester(a.View, float32(sizes[0][0]), float32(sizes[0][1]))
		for _, sz := range sizes {
			tt.Resize(float32(sz[0]), float32(sz[1]))
			tt.Advance(time.Second)
			assertAlignedColumn(t, "db more", accessButtonsByName(tt, locales.MoreActions()), 2)
			if !tt.HasText("shop") {
				t.Fatalf("size %v: expected inline project chip for docker database", sz)
			}
		}
	})

	t.Run("models", func(t *testing.T) {
		a := NewApp()
		a.Home = home
		tt := ui.NewTester(a.View, float32(sizes[0][0]), float32(sizes[0][1]))
		now := time.Unix(1_000_000, 0)
		a.Snapshot = &inventory.Snapshot{Taken: now, Tools: []inventory.ToolState{
			{Tool: "models", Models: &inventory.ModelsState{
				Ollama: &inventory.ModelApp{Path: "/opt/homebrew/bin/ollama", Version: "0.5.4", Port: "11434", Models: []inventory.Model{
					{Name: "qwen2.5-coder:32b", Size: 19_000_000_000},
				}},
				LMStudio: &inventory.ModelApp{Port: "1234", Models: []inventory.Model{
					{Name: "Mistral-Nemo-12B-GGUF", Size: 7_500_000_000},
				}},
			}},
		}}
		a.router.Push(modelsPage)
		for _, sz := range sizes {
			tt.Resize(float32(sz[0]), float32(sz[1]))
			tt.Advance(time.Second)
			copyX := assertAlignedColumn(t, "model copy", accessButtonsByName(tt, locales.ModelsCopyName()), 2)
			moreX := assertAlignedColumn(t, "model more", accessButtonsByName(tt, locales.MoreActions()), 2)
			if !(copyX < moreX) {
				t.Fatalf("size %v: order copy=%v more=%v, want copy < more", sz, copyX, moreX)
			}
		}
	})

	t.Run("docker_containers", func(t *testing.T) {
		a := NewApp()
		a.Home = home
		a.Snapshot = colimaSnapshot()
		a.BuildPlan = func(func(sysenv.Env, ops.Terminal) (ops.Plan, error), func(ops.Plan, error)) {}
		a.WatchDocker = (&engineWatches{}).watch
		a.StreamDockerLogs = func(docker.Logs, func([]containerlog.LogLine), func(error)) func() { return func() {} }
		a.OpenDockerShell = func(docker.Target, string, func(error)) {}
		var receive func([]docker.Container, error, error)
		a.WatchDockerContainers = func(_ docker.Target, got func([]docker.Container, error, error)) func() {
			receive = got
			return func() {}
		}
		a.engine.view = dockerContainers
		a.router.Push(dockerEnginePath("colima"))
		tt := ui.NewTester(a.View, float32(sizes[0][0]), float32(sizes[0][1]))
		tt.Advance(time.Second)
		eng := colimaEngine()
		a.engine.data = &eng
		composeDir := home + "/dev/planeta"
		web := docker.Container{
			ID:      "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
			Name:    "planeta-nginx-1",
			Image:   "nginx:latest",
			Compose: docker.ComposeProject{Name: "planeta", Dir: composeDir, Files: composeDir + "/compose.yaml"},
			Ports:   "0.0.0.0:8081->8080/tcp",
		}
		web.State.Status = "running"
		initCt := docker.Container{
			ID:      "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
			Name:    "planeta-init-1",
			Image:   "planeta-php",
			Compose: web.Compose,
		}
		initCt.State.Status = "exited"
		receive([]docker.Container{web, initCt}, nil, nil)
		for _, sz := range sizes {
			tt.Resize(float32(sz[0]), float32(sz[1]))
			tt.Advance(time.Second)

			// Running Compose stack with an exited one-shot init container shows Stop, never Bring up.
			if upBtns := accessButtonsByName(tt, ops.DockerUp.Label()+"…"); len(upBtns) != 0 {
				t.Fatalf("size %v: running Compose group must not show Bring up button, got %+v", sz, upBtns)
			}

			var logsRects []ui.Rect
			logsRects = append(logsRects, accessButtonsByName(tt, locales.DockerComposeLogs())...)
			logsRects = append(logsRects, accessButtonsByName(tt, locales.KubeLogsOpen())...)
			logsX := assertAlignedColumn(t, "docker logs", logsRects, 3)
			var powerRects []ui.Rect
			powerRects = append(powerRects, accessButtonsByName(tt, ops.DockerStop.Label()+"…")...)
			powerRects = append(powerRects, accessButtonsByName(tt, ops.DockerStart.Label()+"…")...)
			powerX := assertAlignedColumn(t, "docker power", powerRects, 3)
			moreX := assertAlignedColumn(t, "docker more", accessButtonsByName(tt, locales.MoreActions()), 3)
			var removeRects []ui.Rect
			removeRects = append(removeRects, accessButtonsByName(tt, ops.DockerDown.Label()+"…")...)
			removeRects = append(removeRects, accessButtonsByName(tt, ops.DockerRemove.Label()+"…")...)
			removeX := assertAlignedColumn(t, "docker remove", removeRects, 3)
			if !(logsX < powerX && powerX < moreX && moreX < removeX) {
				t.Fatalf("size %v: order logs=%v power=%v more=%v remove=%v, want logs < power < more < remove",
					sz, logsX, powerX, moreX, removeX)
			}

			// Wide layout shows Terminal on both container rows (disabled for exited init container).
			if sz[0] >= 1200 {
				shellBtns := accessButtonsByName(tt, locales.KubeShellAction())
				shellX := assertAlignedColumn(t, "docker terminal", shellBtns, 2)
				if !(shellX < logsX) {
					t.Fatalf("size %v: terminal X=%v should sit left of logs X=%v", sz, shellX, logsX)
				}
				disabledShell := 0
				for _, info := range tt.AccessAll() {
					if info.Name == locales.KubeShellAction() && info.Role == ui.RoleButton && info.Disabled {
						disabledShell++
					}
				}
				if disabledShell != 1 {
					t.Fatalf("size %v: want 1 disabled Terminal button (exited init container), got %d", sz, disabledShell)
				}
			}
		}
	})

	t.Run("project_compose", func(t *testing.T) {
		base := t.TempDir()
		dir := filepath.Join(base, "planeta")
		composeFile := filepath.Join(dir, "compose.yaml")
		overrideFile := filepath.Join(dir, "compose.override.yaml")
		a := NewApp()
		a.Home = base
		a.Shell = &fakeShell{}
		a.BuildPlan = func(func(sysenv.Env, ops.Terminal) (ops.Plan, error), func(ops.Plan, error)) {}
		a.StreamDockerLogs = func(docker.Logs, func([]containerlog.LogLine), func(error)) func() { return func() {} }
		a.StartDockerExec = func(docker.ExecSpec, func([]byte), func(error)) (termbuf.ExecHandle, error) {
			return nil, nil
		}
		a.Projects = []projects.Project{{
			Dir:   dir,
			Files: []string{"compose.yaml"},
		}}
		cts := []inventory.DockerPortContainer{
			{
				ID:             strings.Repeat("a", 64),
				Name:           "planeta-dev-nginx-1",
				Image:          "planeta-dev-nginx",
				Status:         "running",
				ComposeProject: "planeta-dev",
				ComposeService: "nginx",
				ComposeDir:     dir,
				ComposeFiles:   composeFile + "," + overrideFile,
				Ports:          []string{"8081", "8086"},
			},
			{
				ID:             strings.Repeat("b", 64),
				Name:           "planeta-dev-php-1",
				Image:          "planeta-dev-php",
				Status:         "running",
				ComposeProject: "planeta-dev",
				ComposeService: "php",
				ComposeDir:     dir,
				ComposeFiles:   composeFile + "," + overrideFile,
			},
			{
				ID:             strings.Repeat("c", 64),
				Name:           "planeta-dev-init-1",
				Image:          "planeta-dev-php",
				Status:         "exited",
				StatusText:     "Exited (0) 2 minutes ago",
				ComposeProject: "planeta-dev",
				ComposeService: "init",
				ComposeDir:     dir,
				ComposeFiles:   composeFile + "," + overrideFile,
			},
		}
		a.Snapshot = &inventory.Snapshot{Tools: []inventory.ToolState{{
			Tool: "docker",
			Installations: []inventory.Installation{
				{Tool: "docker", Version: "29.10.1", Path: "/opt/homebrew/bin/docker", OnPath: 1},
			},
			Docker: &inventory.DockerState{
				Selected:          "colima",
				Contexts:          []inventory.DockerContext{{Name: "colima", Local: true, Status: "available", Engine: "Colima"}},
				ComposeContainers: cts,
			},
		}}}

		// Verify IDE-started Compose project name and override files are preserved.
		resolved := resolvedComposeProject(docker.ComposeProject{Dir: dir, Files: composeFile}, cts)
		if resolved.Name != "planeta-dev" || resolved.Files != composeFile+","+overrideFile {
			t.Fatalf("resolvedComposeProject = %+v, want Name=planeta-dev Files=%q", resolved, composeFile+","+overrideFile)
		}

		a.router.Push(projectPath(dir))
		tt := ui.NewTester(a.View, float32(sizes[0][0]), float32(sizes[0][1]))
		for _, sz := range sizes {
			tt.Resize(float32(sz[0]), float32(sz[1]))
			tt.Advance(time.Second)

			hasTexts(t, tt,
				locales.KubeClusterName(),
				locales.KubeClusterStatus(),
				locales.PortsColPort(),
				locales.SearchActions(),
			)
			headerRect, ok := tt.Find(locales.SearchActions())
			if !ok {
				t.Fatalf("size %v: missing Actions column header", sz)
			}
			belowHeader := func(rects []ui.Rect) []ui.Rect {
				var out []ui.Rect
				for _, r := range rects {
					if r.Y > headerRect.Y {
						out = append(out, r)
					}
				}
				return out
			}
			execX := assertAlignedColumn(t, "compose exec", belowHeader(accessButtonsByName(tt, locales.KubeShellAction())), 3)
			logsX := assertAlignedColumn(t, "compose logs", belowHeader(accessButtonsByName(tt, locales.ProjectScriptsLogs())), 3)
			restartX := assertAlignedColumn(t, "compose restart", belowHeader(accessButtonsByName(tt, ops.DockerRestart.Label()+"…")), 3)
			var powerRects []ui.Rect
			powerRects = append(powerRects, belowHeader(accessButtonsByName(tt, ops.DockerStop.Label()+"…"))...)
			powerRects = append(powerRects, belowHeader(accessButtonsByName(tt, ops.DockerStart.Label()+"…"))...)
			powerX := assertAlignedColumn(t, "compose power", powerRects, 3)
			moreX := assertAlignedColumn(t, "compose more", belowHeader(accessButtonsByName(tt, locales.MoreActions())), 3)
			if !(execX < logsX && logsX < restartX && restartX < powerX && powerX < moreX) {
				t.Fatalf("size %v: order exec=%v logs=%v restart=%v power=%v more=%v", sz, execX, logsX, restartX, powerX, moreX)
			}
		}
	})

	t.Run("cleanup", func(t *testing.T) {
		a := cleanupApp()
		a.Shell = &fakeShell{}
		a.Projects[0].Installs = []string{"apps/web/node_modules", "apps/api/node_modules"}
		a.Sizes.Paths[filepath.Join(home+"/dev/old-landing", "apps/web/node_modules")] = inventory.Usage{Bytes: 500_000_000}
		a.Sizes.Paths[filepath.Join(home+"/dev/old-landing", "apps/api/node_modules")] = inventory.Usage{Bytes: 200_000_000}
		a.cleanupProjectOpen = map[string]bool{home + "/dev/old-landing": true}
		a.router.Push(cleanupPage)
		tt := ui.NewTester(a.View, 1280, 1200)
		for _, sz := range [][2]int{{1280, 1200}, {1000, 1200}} {
			tt.Resize(float32(sz[0]), float32(sz[1]))
			tt.Advance(time.Second)

			// Exclude buttons on project group header and both child folders align on one X.
			exclRects := accessButtonsByName(tt, locales.CleanupExcludeFolder())
			exclX := assertAlignedColumn(t, "cleanup exclude", exclRects, 3)

			// Folder buttons across caches, extra copies, project header, and child rows align on one X.
			folderRects := accessButtonsByName(tt, showInFolder())
			if len(folderRects) < 6 {
				t.Fatalf("size %v: expected >=6 Show in Folder buttons, got %d", sz, len(folderRects))
			}
			folderX := assertAlignedColumn(t, "cleanup folder", folderRects, len(folderRects))
			if !(exclX < folderX) {
				t.Fatalf("size %v: exclude X=%v should sit left of folder X=%v", sz, exclX, folderX)
			}

			// Size text right-edges align across Caches ("6.4 GB"), Docker ("5.5 GB"), and Project rows ("500 MB", "200 MB").
			rCache, ok1 := tt.Find("6.4 GB")
			rDocker, ok2 := tt.Find("5.5 GB")
			rWeb, ok3 := tt.Find("500 MB")
			rAPI, ok4 := tt.Find("200 MB")
			if !ok1 || !ok2 || !ok3 || !ok4 {
				t.Fatalf("size %v: missing cleanup size labels: cache=%v docker=%v web=%v api=%v", sz, ok1, ok2, ok3, ok4)
			}
			rightCache := rCache.X + rCache.W
			diff := func(a, b float32) float32 {
				if a > b {
					return a - b
				}
				return b - a
			}
			for name, r := range map[string]ui.Rect{"docker": rDocker, "web": rWeb, "api": rAPI} {
				if d := diff(rightCache, r.X+r.W); d > 2 {
					t.Fatalf("size %v: cleanup %s size=%+v (right=%.1f) != cache=%+v (right=%.1f) exclX=%.1f folderX=%.1f", sz, name, r, r.X+r.W, rCache, rightCache, exclX, folderX)
				}
			}
		}
	})
}

func TestLucideIconsUniformStroke(t *testing.T) {
	t.Parallel()
	dir := filepath.Join("..", "..", "resources", "icons", "lucide")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) == 0 {
		t.Fatal("no lucide icons found")
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".svg") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			t.Fatal(err)
		}
		src := string(data)
		if !strings.Contains(src, `viewBox="0 0 24 24"`) {
			t.Errorf("%s: missing viewBox=\"0 0 24 24\"", entry.Name())
		}
		if !strings.Contains(src, `stroke-width="2"`) {
			t.Errorf("%s: missing stroke-width=\"2\"", entry.Name())
		}
	}
}

func TestProjectOverviewServicesCardUniform(t *testing.T) {
	makeApp := func(p projects.Project) *App {
		a := NewApp()
		a.Home = home
		a.Projects = []projects.Project{p}
		a.Snapshot = &inventory.Snapshot{Tools: []inventory.ToolState{{Tool: "databases", Databases: &inventory.DatabaseState{
			Servers: []inventory.Database{
				{Kind: "MariaDB", Name: "MariaDB", Version: "11.4", Source: "docker", Status: "running", Project: p.Dir},
				{Kind: "Redis", Name: "Redis", Version: "7.2", Source: "docker", Status: "stopped", Project: p.Dir},
			},
		}}}}
		a.RunScript = func(ops.ScriptSpec, func(int), func([]containerlog.LogLine), func(error)) func() { return func() {} }
		a.router.Push(projectPath(p.Dir))
		return a
	}

	moduix := projects.Project{
		Dir: home + "/dev/moduix",
		Scripts: []projects.Script{
			{Name: "dev:docs", Source: "package.json", Command: "pnpm --filter docs dev"},
			{Name: "dev:playground:react", Source: "package.json", Command: "pnpm --filter react dev"},
			{Name: "dev:playground:react-tailwind", Source: "package.json", Command: "pnpm --filter react-tw dev"},
			{Name: "dev:playground:solid", Source: "package.json", Command: "pnpm --filter solid dev"},
			{Name: "build", Source: "package.json", Command: "pnpm build"},
		},
	}
	planeta := projects.Project{
		Dir: home + "/dev/planeta",
		Scripts: []projects.Script{
			{Name: "dev", Source: "Makefile", Command: "make dev"},
			{Name: "dev", Source: "package.json", Command: "npm run dev"},
			{Name: "start", Source: "package.json", Command: "npm start"},
			{Name: "storybook", Source: "package.json", Command: "npm run storybook"},
			{Name: "test", Source: "Makefile", Command: "make test"},
		},
		Databases: []projects.DatabaseReference{
			{Kind: "MariaDB", File: "compose.yaml"},
			{Kind: "Redis", File: "compose.yaml"},
		},
	}

	var moduixTitleY, moduixScriptY float32
	for _, tc := range []struct {
		name string
		proj projects.Project
	}{
		{name: "moduix", proj: moduix},
		{name: "planeta", proj: planeta},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := makeApp(tc.proj)
			tt := ui.NewTester(a.View, 1280, 820)
			tt.Advance(time.Second)
			screenshot(t, tt, "proj-ov-"+tc.name)

			titleBox, okTitle := tt.Find(locales.ProjectScriptsTitle())
			if !okTitle {
				t.Fatalf("missing scripts card title %q", locales.ProjectScriptsTitle())
			}
			firstScript, okFirst := tt.Find(tc.proj.Scripts[0].Name)
			if !okFirst {
				t.Fatalf("missing first script %q", tc.proj.Scripts[0].Name)
			}
			if firstScript.Y <= titleBox.Y {
				t.Errorf("scripts (Y=%.1f) should sit below scripts title (Y=%.1f)", firstScript.Y, titleBox.Y)
			}
			if tc.name == "moduix" {
				moduixTitleY, moduixScriptY = titleBox.Y, firstScript.Y
			} else {
				if titleBox.Y != moduixTitleY || firstScript.Y < moduixScriptY {
					t.Errorf("Run tab script card geometry unexpected: planeta=(title=%.1f,script=%.1f) moduix=(title=%.1f,script=%.1f)",
						titleBox.Y, firstScript.Y, moduixTitleY, moduixScriptY)
				}
			}
		})
	}
}

func TestProjectOverviewGridAndSinglePrepareButton(t *testing.T) {
	dir := home + "/dev/planeta"
	a := NewApp()
	a.Home = home
	a.Shell = &fakeShell{}
	a.LinkKube = func(string, *store.KubeLink) {}
	a.BuildPlan = func(build func(sysenv.Env, ops.Terminal) (ops.Plan, error), done func(ops.Plan, error)) {}
	a.RunScript = func(ops.ScriptSpec, func(int), func([]containerlog.LogLine), func(error)) func() { return func() {} }
	a.Projects = []projects.Project{{
		Dir: dir,
		Requirements: []projects.Requirement{
			{Tool: "php", Want: "~8.3.36", File: "composer.json", Key: "require.php"},
			{Tool: "composer", File: "composer.json"},
			{Tool: "docker", File: "compose.yaml"},
		},
		Scripts: []projects.Script{
			{Name: "dev", Source: "Makefile", Command: "make dev"},
			{Name: "start", Source: "package.json", Command: "npm start"},
			{Name: "storybook", Source: "package.json", Command: "npm run storybook"},
		},
		Files:     []string{"compose.yaml", "package.json", "composer.json"},
		Databases: []projects.DatabaseReference{{Kind: "MariaDB", Service: "db", File: "compose.yaml"}, {Kind: "Redis", Service: "redis", File: "compose.yaml"}},
		Kube:      []string{"deploy/"},
		Installs:  []string{"node_modules", "vendor", "build"},
		AI:        []string{"AGENTS.md", ".agents"},
	}}
	a.Snapshot = &inventory.Snapshot{Tools: []inventory.ToolState{
		{Tool: "php"},
		{Tool: "composer"},
		{Tool: "docker", Installations: []inventory.Installation{{Tool: "docker", Version: "29.10.0", OnPath: 1}}, Docker: &inventory.DockerState{
			Selected: "colima",
			Contexts: []inventory.DockerContext{{Name: "colima", Local: true, Status: "available", Engine: "Colima"}},
		}},
		{Tool: "cli", Cli: &inventory.CliState{KubeContexts: []inventory.KubeContext{{Name: "dev-cluster"}}}},
	}}
	a.router.Push(projectPath(dir))
	a.projectTabDir = dir
	a.projectTab = 1 // Environment tab

	tt := ui.NewTester(a.View, 1280, 1180)
	tt.Advance(time.Second)
	screenshot(t, tt, "proj-env-full-grid")

	prepareBtns := accessButtonsByName(tt, locales.PrepareButton())
	if len(prepareBtns) != 1 {
		t.Fatalf("Prepare button count = %d (%v), want exactly 1 (no duplicate in warning banner)", len(prepareBtns), prepareBtns)
	}
	// Environment tab arranges Databases and Kubernetes cards cleanly; manifests folder uses a compact icon button.
	if btns := accessButtonsByName(tt, locales.PrepareOpenFolder()); len(btns) != 1 || btns[0].W > 32 {
		t.Fatalf("expected compact iconButton for Kube manifests folder, got %+v", btns)
	}
}
