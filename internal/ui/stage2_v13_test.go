package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/containerlog"
	"github.com/Blinks44/hearth/internal/docker"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/projects"
	"github.com/Blinks44/hearth/locales"
)

func TestStage2EntityIconHelpers(t *testing.T) {
	t.Run("shortDockerImage", func(t *testing.T) {
		cases := []struct {
			in, want string
		}{
			{"", ""},
			{"nginx:alpine", "nginx:alpine"},
			{"docker.io/library/postgres:16", "postgres:16"},
			{"ghcr.io/org/service/api:v1.2.3", "api:v1.2.3"},
			{"registry.corp.example:5000/team/worker:latest", "team/worker:latest"},
			{"redis@sha256:abcdef123456", "redis"},
			{"localhost:5000/app@sha256:1234", "app"},
		}
		for _, tc := range cases {
			if got := shortDockerImage(tc.in); got != tc.want {
				t.Errorf("shortDockerImage(%q) = %q, want %q", tc.in, got, tc.want)
			}
		}
	})

	t.Run("dockerExitCode", func(t *testing.T) {
		cases := []struct {
			in       string
			wantCode int
			wantOK   bool
		}{
			{"Exited (137) 4 minutes ago", 137, true},
			{"Exited (0) 2 hours ago", 0, true},
			{"Exited (1) Less than a second ago", 1, true},
			{"Up 3 hours", 0, false},
			{"", 0, false},
		}
		for _, tc := range cases {
			code, ok := dockerExitCode(tc.in)
			if ok != tc.wantOK || code != tc.wantCode {
				t.Errorf("dockerExitCode(%q) = (%d, %v), want (%d, %v)", tc.in, code, ok, tc.wantCode, tc.wantOK)
			}
		}
	})

	t.Run("iconResolvers", func(t *testing.T) {
		if got := cliIconKey("aws"); got != "brand/aws" {
			t.Errorf("cliIconKey(aws) = %q", got)
		}
		if got := cliIconKey("terraform"); got != "brand/terraform" {
			t.Errorf("cliIconKey(terraform) = %q", got)
		}
		if got := cliIconKey("vercel"); got != "brand/vercel" {
			t.Errorf("cliIconKey(vercel) = %q", got)
		}
		if got := cliIconKey("flyctl"); got != "brand/flydotio" {
			t.Errorf("cliIconKey(flyctl) = %q", got)
		}
		if got := cliIconKey("wrangler"); got != "brand/cloudflare" {
			t.Errorf("cliIconKey(wrangler) = %q", got)
		}
		if got := cliIconKey("unknown-cli"); got != "lucide/terminal" {
			t.Errorf("cliIconKey(unknown-cli) = %q", got)
		}
		if got := toolIcon("corepack"); got != "brand/nodedotjs" {
			t.Errorf("toolIcon(corepack) = %q", got)
		}
		if got := editorBrandIcon("vscode"); got != "brand/visualstudiocode" {
			t.Errorf("editorBrandIcon(vscode) = %q", got)
		}
		if got := editorBrandIcon("PS"); got != "brand/phpstorm" {
			t.Errorf("editorBrandIcon(PS) = %q", got)
		}
		if got := editorBrandIcon("IU"); got != "brand/intellijidea" {
			t.Errorf("editorBrandIcon(IU) = %q", got)
		}
		if got := editorBrandIcon("nvim"); got != "brand/neovim" {
			t.Errorf("editorBrandIcon(nvim) = %q", got)
		}
		if got := databaseKindIconKey("MariaDB", ""); got != "brand/mariadb" {
			t.Errorf("databaseKindIconKey(MariaDB) = %q", got)
		}
		if got := databaseKindIconKey("PostgreSQL", ""); got != "brand/postgresql" {
			t.Errorf("databaseKindIconKey(PostgreSQL) = %q", got)
		}
		if got := databaseKindIconKey("SQLite", ""); got != "brand/sqlite" {
			t.Errorf("databaseKindIconKey(SQLite) = %q", got)
		}
		if got := databaseKindIconKey("mssql", ""); got != "brand/microsoftsqlserver" {
			t.Errorf("databaseKindIconKey(mssql) = %q", got)
		}
		if got := databaseKindIconKey("CustomDB", ""); got != "lucide/database" {
			t.Errorf("databaseKindIconKey(CustomDB) = %q", got)
		}
		if got := updateRowIconKey(updateRow{pkg: inventory.SystemPackage{Name: "zed", Kind: "cask"}}); got != "brand/zed" {
			t.Errorf("zed cask icon = %q", got)
		}
		if got := updateRowIconKey(updateRow{pkg: inventory.SystemPackage{Name: "Microsoft Visual Studio Code", Reference: "Microsoft.VisualStudioCode"}}); got != "brand/visualstudiocode" {
			t.Errorf("winget vscode icon = %q", got)
		}
		for name, want := range map[string]string{
			"awscli":                         "brand/aws",
			"Amazon.AWSCLI":                  "brand/aws",
			"Microsoft.AzureCLI":             "brand/azure",
			"xAI.GrokBuild":                  "brand/grok",
			"MoonshotAI.KimiCodeCLI":         "brand/kimi",
			"LLVM.LLVM":                      "brand/cplusplus",
			"EclipseAdoptium.Temurin.21.JDK": "brand/openjdk",
		} {
			if got := updateRowIconKey(updateRow{pkg: inventory.SystemPackage{Name: name}}); got != want {
				t.Errorf("updateRowIconKey(%q) = %q, want %q", name, got, want)
			}
		}
		if got := updateRowIconKey(updateRow{pkg: inventory.SystemPackage{Name: "my-custom-cask", Kind: "cask"}}); got != "lucide/layout-dashboard" {
			t.Errorf("cask fallback icon = %q", got)
		}
		if got := updateRowIconKey(updateRow{pkg: inventory.SystemPackage{Name: "ripgrep", Kind: "formula"}}); got != "lucide/package" {
			t.Errorf("formula fallback icon = %q", got)
		}
		if got := jsProjectIconKey(projects.Project{Files: []string{"pnpm-lock.yaml"}}); got != "brand/pnpm" {
			t.Errorf("jsProjectIconKey(pnpm) = %q", got)
		}
	})
}

func TestStage2ProjectComposeRowAndScripts(t *testing.T) {
	dir := home + "/dev/planeta"
	composeFile := dir + "/compose.yaml"
	a := NewApp()
	a.Home = home
	a.Snapshot = &inventory.Snapshot{
		Taken: time.Unix(1_000_000, 0),
		Tools: []inventory.ToolState{{
			Tool: "docker",
			Installations: []inventory.Installation{
				{Tool: "docker", Version: "29.10.1", Path: "/opt/homebrew/bin/docker", OnPath: 1},
			},
			Docker: &inventory.DockerState{
				Selected: "colima",
				Contexts: []inventory.DockerContext{{Name: "colima", Local: true, Status: "available", Engine: "Colima"}},
				ComposeContainers: []inventory.DockerPortContainer{
					{
						ID:             "ct-nginx",
						Name:           "planeta-dev-nginx-1",
						Image:          "registry.corp.example/ops/nginx:1.27-alpine",
						ComposeProject: "planeta-dev",
						ComposeService: "nginx",
						ComposeDir:     dir,
						ComposeFiles:   composeFile,
						Status:         "running",
						StatusText:     "Up 2 hours",
						Ports:          []string{"8080"},
					},
					{
						ID:             "ct-worker",
						Name:           "planeta-dev-worker-1",
						Image:          "planeta-dev-php:latest",
						ComposeProject: "planeta-dev",
						ComposeService: "worker",
						ComposeDir:     dir,
						ComposeFiles:   composeFile,
						Status:         "exited",
						StatusText:     "Exited (137) 5 minutes ago",
					},
				},
			},
		}},
	}
	a.Projects = []projects.Project{{
		Dir:   dir,
		Files: []string{"compose.yaml", "package.json", "pnpm-lock.yaml", "Makefile"},
		Scripts: []projects.Script{
			{Name: "dev", Source: "package.json", Command: "pnpm dev", Argv: []string{"pnpm", "dev"}, Description: "Start Vite dev server"},
			{Name: "migrate", Source: "Makefile", Command: "docker compose exec php bin/console migrate", Argv: []string{"make", "migrate"}},
		},
	}}

	var loggedTarget string
	a.StreamDockerLogs = func(l docker.Logs, _ func([]containerlog.LogLine), _ func(error)) func() {
		if len(l.Containers) > 0 {
			loggedTarget = l.Containers[0].ID
		}
		return func() {}
	}
	var ranScript string
	a.RunScript = func(spec ops.ScriptSpec, _ func(int), _ func([]containerlog.LogLine), _ func(error)) func() {
		ranScript = spec.Name
		return func() {}
	}
	var ranTerm []string
	a.RunScriptInTerminal = func(_ string, argv []string, _ func(error)) {
		ranTerm = argv
	}

	a.router.Push(projectPath(dir))
	tt := ui.NewTester(a.View, 1280, 900)
	a.NotifyAll()
	tt.Advance(time.Second)

	// Compose table shows compact image refs and non-zero exit code without duplicating container name.
	hasTexts(t, tt,
		"nginx", "ops/nginx:1.27-alpine",
		"worker", "planeta-dev-php:latest",
		locales.DockerContainerStopped()+" (137)",
		"dev", "package.json", "Start Vite dev server",
		"migrate", "Makefile", "docker compose exec php bin/console migrate",
	)
	if tt.HasText("planeta-dev-nginx-1") || tt.HasText("registry.corp.example/ops/nginx:1.27-alpine") {
		t.Errorf("compose row should deduplicate container name and strip registry host: %q", tt.Texts())
	}

	// Clicking the compose service row opens its logs.
	if err := tt.Click("nginx"); err != nil {
		t.Fatalf("click compose service row: %v", err)
	}
	tt.Advance(time.Second)
	if loggedTarget != "ct-nginx" {
		t.Errorf("clicking compose row opened logs for %q, want ct-nginx", loggedTarget)
	}

	// Close logs panel so the Scripts card is back in viewport, then test primary Run and secondary Terminal buttons.
	a.closeProjectLogs()
	tt.Frame()
	runBtns := accessButtonsByName(tt, locales.ProjectScriptsRun())
	if len(runBtns) == 0 {
		t.Fatalf("missing script Run button")
	}
	scriptRun := runBtns[len(runBtns)-1]
	tt.ClickAt(ui.Point{X: scriptRun.X + scriptRun.W/2, Y: scriptRun.Y + scriptRun.H/2})
	tt.Frame()
	if ranScript == "" {
		t.Errorf("clicking primary Run did not invoke RunScript")
	}
	if err := tt.Click(locales.ProjectScriptOpenTerminal()); err != nil {
		t.Fatalf("click Run in terminal: %v", err)
	}
	tt.Frame()
	if len(ranTerm) == 0 {
		t.Errorf("clicking Terminal button did not invoke RunScriptInTerminal")
	}
}

func TestStage2UpdatesIconsDisabledCheckboxAndNewLine(t *testing.T) {
	for _, lang := range []string{"en", "ru"} {
		t.Run(lang, func(t *testing.T) {
			i18n.SetLocaleFunc(func() string { return lang })
			t.Cleanup(func() { i18n.SetLocaleFunc(nil) })

			a := updatesApp()
			a.router.Push(updatesPage)
			for _, sz := range [][2]int{{1280, 820}, {1000, 680}} {
				tt := ui.NewTester(a.View, float32(sz[0]), float32(sz[1]))
				a.NotifyAll()
				tt.Advance(time.Second)

				// NewLine row (Go 1.27.4) shows "new branch" tag and installed version context.
				hasTexts(t, tt,
					locales.UpdatesNewBranchTag(),
					"1.27.4",
					"git",
					"orbstack",
					"hello", // Nix non-choosable row renders disabled checkbox
				)
				wantPrefix := locales.UpdatesLineInstalled("1.26.5")
				foundCtx := false
				for _, txt := range tt.Texts() {
					if strings.Contains(txt, wantPrefix) {
						foundCtx = true
						break
					}
				}
				if !foundCtx {
					t.Errorf("size %v (%s): missing installed version context %q in %q", sz, lang, wantPrefix, tt.Texts())
				}
			}
		})
	}
}

func TestStage2CliKpiNoClipAndAvailableSection(t *testing.T) {
	for _, lang := range []string{"en", "ru"} {
		t.Run(lang, func(t *testing.T) {
			i18n.SetLocaleFunc(func() string { return lang })
			t.Cleanup(func() { i18n.SetLocaleFunc(nil) })

			a := cliTestApp()
			a.router.Push(cliPage)
			for _, sz := range [][2]int{{1280, 820}, {1000, 680}} {
				tt := ui.NewTester(a.View, float32(sz[0]), float32(sz[1]))
				a.NotifyAll()
				tt.Advance(time.Second)

				// Top CLI tabs must fit inside window width (no right-edge clipping).
				for _, label := range []string{locales.TabAll(), locales.CliGroupClouds(), locales.CliGroupInfra()} {
					rect, ok := tt.Find(label)
					if !ok {
						t.Fatalf("size %v (%s): missing CLI tab %q", sz, lang, label)
					}
					if rect.X+rect.W > float32(sz[0])-12 {
						t.Errorf("size %v (%s): CLI tab %q clipped at right edge: rect=%+v width=%d", sz, lang, label, rect, sz[0])
					}
				}
			}

			// Search query auto-expands uninstalled CLIs even while cliShowAvailable is false.
			a.cliShowAvailable = false
			a.cliFilter = "azure"
			tt := ui.NewTester(a.View, 1280, 820)
			a.NotifyAll()
			tt.Advance(time.Second)
			hasTexts(t, tt, "az")
		})
	}
}

func TestStage2JSManagersChipsPopoverAndProjects(t *testing.T) {
	a := NewApp()
	a.Home = home
	a.Snapshot = &inventory.Snapshot{
		Taken: time.Unix(1_000_000, 0),
		Tools: []inventory.ToolState{{
			Tool: "pnpm",
			Installations: []inventory.Installation{{
				Tool: "pnpm", Version: "10.6.0", Source: inventory.Source{Kind: inventory.KindPackageManager, Manager: "brew"},
				Path: "/opt/homebrew/bin/pnpm", OnPath: 1,
			}},
		}},
	}
	a.Projects = []projects.Project{
		{Dir: home + "/dev/alpha", Files: []string{"pnpm-lock.yaml"}, Requirements: []projects.Requirement{{Tool: "pnpm", Want: "10.6.0"}}},
		{Dir: home + "/dev/beta", Files: []string{"pnpm-lock.yaml"}, Requirements: []projects.Requirement{{Tool: "pnpm", Want: "10.6.0"}}},
		{Dir: home + "/dev/gamma", Files: []string{"pnpm-lock.yaml"}, Requirements: []projects.Requirement{{Tool: "pnpm", Want: "10.6.0"}}},
		{Dir: home + "/dev/delta", Files: []string{"pnpm-lock.yaml"}, Requirements: []projects.Requirement{{Tool: "pnpm", Want: "10.6.0"}}},
	}

	a.router.Push("/tools/jspm")
	tt := ui.NewTester(a.View, 1280, 900)
	a.NotifyAll()
	tt.Advance(time.Second)

	// Column headers align on the same horizontal line.
	rMgr, ok1 := tt.Find(locales.JsColumnManager())
	rSrc, ok2 := tt.Find(locales.ColumnSource())
	rPath, ok3 := tt.Find(locales.ColumnPath())
	if !ok1 || !ok2 || !ok3 {
		t.Fatalf("missing JS table headers: mgr=%v src=%v path=%v", ok1, ok2, ok3)
	}
	if d := rMgr.Y - rPath.Y; d < -3 || d > 3 {
		t.Errorf("Manager and Path headers not on same row: mgr=%+v path=%+v", rMgr, rPath)
	}
	if !(rMgr.X < rSrc.X && rSrc.X < rPath.X) {
		t.Errorf("JS table headers out of order: mgr=%+v src=%+v path=%+v", rMgr, rSrc, rPath)
	}

	// 4 projects collapse into 2 inline chips + "+2" overflow chip.
	hasTexts(t, tt, "+2")
	if err := tt.Click("+2"); err != nil {
		t.Fatalf("click +2 overflow chip: %v", err)
	}
	tt.Frame()
	if a.jspmUsedByOpen == "" {
		t.Fatalf("clicking +2 did not open jspmUsedByOpen popover")
	}

	// Clicking a project in the popover navigates to that project's page.
	if err := tt.Click("delta"); err != nil {
		t.Fatalf("click project in popover: %v", err)
	}
	tt.Advance(time.Second)
	if a.router.Location() != projectPath(home+"/dev/delta") {
		t.Errorf("navigated to %q, want %q", a.router.Location(), projectPath(home+"/dev/delta"))
	}
}

func TestStage2DockerKubeDatabasesEditorsAndSettings(t *testing.T) {
	dir := home + "/dev/planeta"
	sh := &fakeShell{}
	var openedFile string

	a := NewApp()
	a.Home = home
	a.Shell = sh
	a.OpenInEditor = func(_, _, path string, done func(error)) {
		openedFile = path
		if done != nil {
			done(nil)
		}
	}
	a.Snapshot = &inventory.Snapshot{
		Taken: time.Unix(1_000_000, 0),
		Tools: []inventory.ToolState{
			{
				Tool: "docker",
				Installations: []inventory.Installation{
					{Tool: "docker", Version: "29.10.1", Path: "/opt/homebrew/bin/docker", OnPath: 1},
				},
				Docker: &inventory.DockerState{
					Selected: "colima",
					Contexts: []inventory.DockerContext{{Name: "colima", Local: true, Status: "available", Engine: "Colima"}},
					ComposeContainers: []inventory.DockerPortContainer{
						{ID: "c1", Name: "planeta-db-1", ComposeService: "db", ComposeDir: dir, ComposeFiles: dir + "/compose.yaml", Status: "running"},
						{ID: "c2", Name: "planeta-web-1", ComposeService: "web", ComposeDir: dir, ComposeFiles: dir + "/compose.yaml", Status: "exited"},
					},
				},
			},
			{
				Tool: "cli",
				Cli: &inventory.CliState{
					Tools: []inventory.Installation{
						{Tool: "kubectl", Version: "1.31.4", Path: "/opt/homebrew/bin/kubectl", OnPath: 1, Source: inventory.Source{Kind: inventory.KindPackageManager, Manager: "brew"}},
						{Tool: "helm", Version: "3.16.3", Path: "/opt/homebrew/bin/helm", OnPath: 1, Source: inventory.Source{Kind: inventory.KindPackageManager, Manager: "brew"}},
					},
					KubeFiles: []inventory.KubeFile{{Path: home + "/.kube/config"}},
					KubeContexts: []inventory.KubeContext{{
						Name: "dev", Cluster: "dev", File: home + "/.kube/config",
					}},
				},
			},
			{
				Tool: "databases",
				Databases: &inventory.DatabaseState{
					Servers: []inventory.Database{{
						Kind: "MariaDB", Name: "planeta-db-1", Service: "db", Project: dir,
						Status: "running", Ports: []string{"3306"},
					}},
				},
			},
		},
	}
	a.Projects = []projects.Project{{
		Dir:   dir,
		Files: []string{"compose.yaml", "composer.json"},
		Kube:  []string{"deploy/"},
		Databases: []projects.DatabaseReference{
			{Kind: "MariaDB", Service: "db", File: "compose.yaml", Ports: []string{"3306"}},
			{Kind: "Redis", Service: "cache", File: "compose.yaml", Ports: []string{"6379"}},
		},
	}}

	tt := ui.NewTester(a.View, 1280, 900)

	// 1. Docker -> Projects: compose filename and 1/2 running container ratio.
	a.router.Push("/tools/docker")
	a.dockerTab = 2 // Projects tab
	a.NotifyAll()
	tt.Frame()
	tt.Advance(time.Second)
	hasTexts(t, tt, "planeta", "compose.yaml", "1/2")

	// 2. Kubernetes -> Tools: missing kind shows calm "not installed" chip instead of bare dash.
	a.router.Push(kubePage)
	a.kubeTab = 1
	a.NotifyAll()
	tt.Frame()
	tt.Advance(time.Second)
	hasTexts(t, tt, "kubectl", "helm", "kind", locales.ChipNotInstalled())

	// 3. Kubernetes -> Projects: manifest badge "deploy/" and clickable project row.
	a.kubeTab = 2
	a.NotifyAll()
	tt.Frame()
	tt.Advance(time.Second)
	hasTexts(t, tt, "planeta", "deploy/")

	// 4. Kubernetes -> Files: Show in folder and Open in editor buttons work.
	a.kubeTab = 3
	a.NotifyAll()
	tt.Frame()
	tt.Advance(time.Second)
	if err := tt.Click(showInFolder()); err != nil {
		t.Fatalf("click Show in folder on Kube Files: %v", err)
	}
	if len(sh.revealed) == 0 || !strings.HasSuffix(sh.revealed[0], ".kube/config") {
		t.Errorf("ShowItemInFolder = %v, want ~/.kube/config", sh.revealed)
	}
	if err := tt.Click(locales.OpenInEditor()); err != nil {
		t.Fatalf("click Open in editor on Kube Files: %v", err)
	}
	if !strings.HasSuffix(openedFile, ".kube/config") && (len(sh.opened) == 0 || !strings.HasSuffix(sh.opened[0], ".kube/config")) {
		t.Errorf("OpenInEditor=%q OpenPath=%v, want ~/.kube/config", openedFile, sh.opened)
	}

	// 5. Databases -> Projects: DBMS-first rows with project tag and live running status.
	a.router.Push("/tools/databases")
	a.databaseTab = 2 // Projects tab
	a.NotifyAll()
	tt.Frame()
	tt.Advance(time.Second)
	hasTexts(t, tt, "MariaDB · db", "Redis · cache", "planeta", "compose.yaml · :3306", locales.DatabaseRunning())
}

func TestStage2PolishDockerHeaderAndDatabases(t *testing.T) {
	dir := home + "/dev/planeta"
	a := NewApp()
	a.Home = home
	a.Snapshot = &inventory.Snapshot{
		Taken: time.Unix(1_000_000, 0),
		Tools: []inventory.ToolState{
			{
				Tool: "docker",
				Installations: []inventory.Installation{
					{Tool: "docker", Version: "29.10.1", Path: "/opt/homebrew/bin/docker", OnPath: 1},
				},
				Docker: &inventory.DockerState{
					Selected: "colima",
					Contexts: []inventory.DockerContext{
						{Name: "colima", Local: true, Status: "available", Engine: "Colima", Endpoint: "unix://" + home + "/.colima/default/docker.sock"},
					},
				},
			},
			{
				Tool: "databases",
				Databases: &inventory.DatabaseState{
					Servers: []inventory.Database{
						{Kind: "MySQL", Name: "planeta-db", Version: "8.4", Source: "docker", Status: "running", Ports: []string{"3306"}, Project: dir},
						{Kind: "MariaDB", Name: "planeta-maria", Version: "11.4", Source: "docker", Status: "stopped", Project: dir},
					},
				},
			},
		},
	}
	a.Projects = []projects.Project{{Dir: dir}}

	tt := ui.NewTester(a.View, 1280, 900)

	// 1. Docker engine header omits management pill at rest and shows it in the context popover.
	wantLabel := dockerManagementLabel("Colima")
	a.router.Push(dockerEnginePath("colima"))
	a.NotifyAll()
	tt.Frame()
	tt.Advance(time.Second)
	hasTexts(t, tt, "Docker", "colima")
	if strings.Contains(strings.Join(tt.Texts(), " "), wantLabel) {
		t.Errorf("docker engine header should not display %q pill at rest; got %q", wantLabel, tt.Texts())
	}
	a.engine.contextOpen = true
	a.NotifyAll()
	tt.Frame()
	if !strings.Contains(strings.Join(tt.Texts(), " "), wantLabel) {
		t.Errorf("docker context popover should display %q in caption; got %q", wantLabel, tt.Texts())
	}

	// 2. Databases table keeps address + project chip aligned cleanly on both populated and dash rows.
	a.router.Push("/tools/databases")
	a.databaseTab = 0
	a.NotifyAll()
	tt.Frame()
	tt.Advance(time.Second)
	hasTexts(t, tt, "planeta", "mysql://", "—")
}
