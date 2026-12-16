//go:build promo

package ui

import (
	"database/sql"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/aiquota"
	"github.com/Blinks44/hearth/internal/apiclient"
	"github.com/Blinks44/hearth/internal/dbview"
	"github.com/Blinks44/hearth/internal/docker"
	"github.com/Blinks44/hearth/internal/forge"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/kube"
	"github.com/Blinks44/hearth/internal/localproxy"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/projects"
	"github.com/Blinks44/hearth/internal/sshhost"
	"github.com/Blinks44/hearth/internal/store"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/internal/sysmon"
	"github.com/Blinks44/hearth/internal/versions"
	"github.com/Blinks44/hearth/locales"
)

const promoHome = "/Users/alex"

// sidebarCropX is the 2x pixel offset immediately after the 244px flush
// sidebar (244 * 2).
const sidebarCropX = 488

// TestGeneratePromoScreenshots renders clean, deterministic Retina (2560x1640)
// screenshots of Hearth in both Light and Dark themes for the website and README.
//
// Run with:
//
//	go test -tags promo -run TestGeneratePromoScreenshots ./internal/ui
func TestGeneratePromoScreenshots(t *testing.T) {
	dir := os.Getenv("HEARTH_PROMO_DIR")
	if dir == "" {
		dir = filepath.Join("..", "..", ".local", "promo")
	}
	panelsDir := filepath.Join(dir, "panels")
	if err := os.MkdirAll(panelsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := RegisterFonts(); err != nil {
		t.Fatal(err)
	}
	i18n.SetLocaleFunc(func() string { return "en" })
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })

	promoDBPath := createPromoSQLiteDB(t)

	shots := []struct {
		name      string
		skipPanel bool
		setup     func(t *testing.T, a *App, now time.Time)
		after     func(t *testing.T, a *App, tt *ui.Tester, now time.Time)
	}{
		{
			name: "overview",
			setup: func(_ *testing.T, a *App, _ time.Time) {
				a.router.Push(overview.path)
			},
		},
		{
			name: "projects-list",
			setup: func(_ *testing.T, a *App, _ time.Time) {
				a.router.Push(projectsPage.path)
			},
		},
		{
			name:      "new-project",
			skipPanel: true,
			setup: func(_ *testing.T, a *App, _ time.Time) {
				a.router.Push(projectsPage.path)
				attachPromoScaffoldTools(a)
				a.openCreateProjectDialog()
				a.selectScaffoldFramework(a.createForm, "laravel-rust")
				a.createForm.req.Name = "pulse-api"
				a.createForm.req.ParentDir = promoHome + "/dev"
			},
		},
		{
			name: "projects",
			setup: func(_ *testing.T, a *App, _ time.Time) {
				a.router.Push(projectPath(promoHome + "/dev/billing-api"))
			},
		},
		{
			name: "issues",
			setup: func(_ *testing.T, a *App, _ time.Time) {
				a.router.Push(problemsPage)
			},
		},
		{
			name: "updates",
			setup: func(_ *testing.T, a *App, _ time.Time) {
				a.router.Push(updatesPage)
			},
		},
		{
			name:      "plan-diff",
			skipPanel: true,
			setup: func(_ *testing.T, a *App, _ time.Time) {
				a.router.Push(pathPage)
				a.Propose(promoPathFixPlan())
			},
		},
		{
			name: "cleanup",
			setup: func(_ *testing.T, a *App, _ time.Time) {
				a.router.Push(cleanupPage)
			},
		},
		{
			name: "setup",
			setup: func(_ *testing.T, a *App, _ time.Time) {
				a.router.Push(setupPage)
			},
		},
		{
			name: "bun",
			setup: func(_ *testing.T, a *App, _ time.Time) {
				a.router.Push("/tools/bun")
			},
		},
		{
			name: "go",
			setup: func(_ *testing.T, a *App, _ time.Time) {
				a.router.Push("/tools/go")
			},
		},
		{
			name: "node",
			setup: func(_ *testing.T, a *App, _ time.Time) {
				a.router.Push("/tools/node")
			},
		},
		{
			name: "python",
			setup: func(_ *testing.T, a *App, _ time.Time) {
				a.router.Push("/tools/python")
			},
		},
		{
			name: "rust",
			setup: func(_ *testing.T, a *App, _ time.Time) {
				a.router.Push("/tools/rust")
			},
		},
		{
			name: "docker",
			setup: func(_ *testing.T, a *App, now time.Time) {
				attachPromoDocker(a, now)
				a.engine.view = dockerOverview
				a.router.Push(dockerEnginePath("colima"))
			},
			after: func(_ *testing.T, a *App, tt *ui.Tester, now time.Time) {
				attachPromoDocker(a, now)
				tt.Frame()
				tt.Advance(time.Second)
			},
		},
		{
			name: "kubernetes",
			setup: func(_ *testing.T, a *App, now time.Time) {
				attachPromoKube(a, now)
				a.router.Push(kubeClusterPath("kind-dev"))
			},
			after: func(t *testing.T, a *App, tt *ui.Tester, now time.Time) {
				t.Helper()
				cluster := promoKubeCluster(now)
				expandGroups(a, cluster)
				tt.Frame()
				tt.Advance(time.Second)
			},
		},
		{
			name: "databases",
			setup: func(_ *testing.T, a *App, _ time.Time) {
				a.router.Push("/tools/databases")
			},
		},
		{
			name: "db-viewer",
			setup: func(t *testing.T, a *App, _ time.Time) {
				wireTestSQLiteViewer(t, a)
				a.openSQLiteDatabase(promoDBPath)
			},
			after: func(t *testing.T, a *App, tt *ui.Tester, _ time.Time) {
				t.Helper()
				if len(a.dbView.tabs) > 0 {
					tab := a.dbView.tabs[0]
					tab.selectedRow = 0
					tab.inspectorOpen = true
					if tab.edits == nil {
						tab.edits = map[int]map[string]dbview.CellValue{}
					}
					tab.edits[0] = map[string]dbview.CellValue{
						"plan": {Text: "enterprise"},
					}
					tt.Frame()
					tt.Advance(500 * time.Millisecond)
				}
			},
		},
		{
			name: "ports",
			setup: func(_ *testing.T, a *App, _ time.Time) {
				a.router.Push(portsPage)
			},
		},
		{
			name: "api",
			setup: func(_ *testing.T, a *App, now time.Time) {
				openPromoAPIWorkspace(a, now)
			},
		},
		{
			name: "api-traffic",
			setup: func(_ *testing.T, a *App, _ time.Time) {
				a.apiState.inspector.selectedID = "tr-1"
				a.router.Push(apiInspectorPage)
			},
		},
		{
			name: "servers",
			setup: func(_ *testing.T, a *App, now time.Time) {
				openPromoServerLive(a, now)
			},
		},
		{
			name: "forge-repo",
			setup: func(_ *testing.T, a *App, _ time.Time) {
				a.openForgeRepo("github-acme", "acme/billing-api", "prs", 0)
			},
		},
		{
			name: "ai-agents",
			setup: func(_ *testing.T, a *App, _ time.Time) {
				a.router.Push("/ai/agents")
			},
		},
		{
			name: "ai-instructions",
			setup: func(_ *testing.T, a *App, _ time.Time) {
				a.router.Push(instructionsPage)
			},
		},
		{
			name: "ai-models",
			setup: func(_ *testing.T, a *App, _ time.Time) {
				a.router.Push(modelsPage)
			},
		},
		{
			name: "ai-quotas",
			setup: func(_ *testing.T, a *App, _ time.Time) {
				a.router.Push(quotasPage)
			},
		},
		{
			name: "ai-usage",
			setup: func(_ *testing.T, a *App, _ time.Time) {
				a.router.Push(usagePage)
			},
		},
		{
			name: "ai-skills",
			setup: func(_ *testing.T, a *App, _ time.Time) {
				a.router.Push(skillsPage)
			},
		},
		{
			name: "ai-mcp",
			setup: func(_ *testing.T, a *App, _ time.Time) {
				a.router.Push(mcpPage)
			},
		},
		{
			name: "resources",
			setup: func(_ *testing.T, a *App, _ time.Time) {
				a.router.Push(resourcesPage)
			},
		},
		{
			name: "path",
			setup: func(_ *testing.T, a *App, _ time.Time) {
				a.router.Push(pathPage)
			},
		},
		{
			name: "packages",
			setup: func(_ *testing.T, a *App, _ time.Time) {
				a.router.Push("/system/packages")
			},
		},
		{
			name: "git",
			setup: func(_ *testing.T, a *App, _ time.Time) {
				a.router.Push(gitPage)
			},
		},
		{
			name: "editors",
			setup: func(_ *testing.T, a *App, _ time.Time) {
				a.router.Push(editorsPage)
			},
		},
		{
			name: "cli",
			setup: func(_ *testing.T, a *App, _ time.Time) {
				a.router.Push(cliPage)
			},
		},
		{
			name: "settings",
			setup: func(_ *testing.T, a *App, _ time.Time) {
				a.router.Push(settings.path)
			},
		},
	}

	themes := []struct {
		suffix string
		dark   bool
		mode   string
	}{
		{"light", false, "light"},
		{"dark", true, "dark"},
	}

	for _, shot := range shots {
		for _, th := range themes {
			t.Run(shot.name+"-"+th.suffix, func(t *testing.T) {
				a := promoApp(time.Unix(1_000_000, 0))
				a.ThemeMode = th.mode
				shot.setup(t, a, time.Unix(1_000_000, 0))

				tt := ui.NewTesterWith(a.View, 1280, 820, ui.TesterOptions{Dark: th.dark})
				tt.SetScale(2)
				tt.SetLocale("en")

				now := time.Now()
				syncPromoTimes(a, now)
				if shot.name == "docker" {
					attachPromoDocker(a, now)
				}
				if shot.name == "kubernetes" {
					attachPromoKube(a, now)
				}

				tt.Frame()
				tt.Advance(time.Second)
				if shot.after != nil {
					shot.after(t, a, tt, now)
				}
				tt.Advance(500 * time.Millisecond)

				img := tt.Image()
				outPath := filepath.Join(dir, shot.name+"-"+th.suffix+".png")
				if err := writePNG(outPath, img); err != nil {
					t.Fatal(err)
				}
				t.Logf("wrote %s (%dx%d)", outPath, img.Bounds().Dx(), img.Bounds().Dy())

				if !shot.skipPanel {
					b := img.Bounds()
					crop := img.SubImage(image.Rect(sidebarCropX, b.Min.Y, b.Max.X, b.Max.Y))
					panelPath := filepath.Join(panelsDir, shot.name+"-"+th.suffix+".png")
					if err := writePNG(panelPath, crop); err != nil {
						t.Fatal(err)
					}
				}
			})
		}
	}

	// Render standalone live menu-bar / tray popover in both themes at 2x Retina.
	for _, th := range themes {
		t.Run("tray-popover-"+th.suffix, func(t *testing.T) {
			a := promoApp(time.Unix(1_000_000, 0))
			a.ThemeMode = th.mode
			act := promoTrayPopoverActions(a, time.Unix(1_000_000, 0))

			tt := ui.NewTesterWith(func() {
				a.TrayPopoverView(func() TrayPopoverActions { return act })
			}, trayPopoverWidth, trayPopoverMaxHeight, ui.TesterOptions{Dark: th.dark})
			tt.SetScale(2)
			tt.SetLocale("en")

			now := time.Now()
			syncPromoTimes(a, now)
			act = promoTrayPopoverActions(a, now)
			tt.Frame()
			tt.Advance(time.Second)

			img := tt.Image()
			outPath := filepath.Join(dir, "tray-popover-"+th.suffix+".png")
			if err := writePNG(outPath, img); err != nil {
				t.Fatal(err)
			}
			t.Logf("wrote %s (%dx%d)", outPath, img.Bounds().Dx(), img.Bounds().Dy())
		})
	}
}

func writePNG(path string, img image.Image) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	if err := png.Encode(f, img); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

func createPromoSQLiteDB(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "billing-local.sqlite")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open promo sqlite: %v", err)
	}
	defer func() { _ = db.Close() }()

	schema := `
	CREATE TABLE customers (
		id INTEGER PRIMARY KEY,
		email TEXT NOT NULL UNIQUE,
		name TEXT NOT NULL,
		plan TEXT NOT NULL,
		country TEXT NOT NULL
	);
	CREATE TABLE orders (
		id INTEGER PRIMARY KEY,
		customer_id INTEGER NOT NULL REFERENCES customers(id),
		status TEXT NOT NULL,
		amount_cents INTEGER NOT NULL,
		currency TEXT NOT NULL,
		gateway TEXT NOT NULL,
		coupon TEXT,
		region TEXT NOT NULL,
		meta TEXT,
		created_at TEXT NOT NULL
	);
	CREATE TABLE invoices (
		id INTEGER PRIMARY KEY,
		order_id INTEGER NOT NULL REFERENCES orders(id),
		number TEXT NOT NULL UNIQUE,
		paid_at TEXT
	);
	CREATE VIEW v_active_revenue AS
		SELECT currency, COUNT(*) AS orders, SUM(amount_cents) AS total_cents
		FROM orders WHERE status = 'paid' GROUP BY currency;

	INSERT INTO customers (id, email, name, plan, country) VALUES
		(1, 'anna@northwind.dev', 'Anna Weber', 'pro', 'DE'),
		(2, 'mark@acme.io', 'Mark Chen', 'team', 'US'),
		(3, 'sofia@kestrel.app', 'Sofia Lindqvist', 'pro', 'SE'),
		(4, 'diego@marina.sh', 'Diego Morales', 'starter', 'ES'),
		(5, 'yuki@sora.jp', 'Yuki Tanaka', 'team', 'JP');

	INSERT INTO orders (id, customer_id, status, amount_cents, currency, gateway, coupon, region, meta, created_at) VALUES
		(10489, 1, 'paid', 14900, 'EUR', 'stripe', 'SPRING20', 'eu-central', '{"seats":4,"plan":"pro","auto_renew":true}', '2026-12-09 09:42:11'),
		(10488, 2, 'paid', 48000, 'USD', 'stripe', NULL, 'us-east', '{"seats":12,"plan":"team","invoice":"INV-488"}', '2026-12-09 09:18:04'),
		(10487, 3, 'pending', 9900, 'EUR', 'stripe', 'EARLY15', 'eu-north', '{"seats":2,"plan":"pro","retry":1}', '2026-12-09 08:55:39'),
		(10486, 5, 'paid', 48000, 'USD', 'adyen', NULL, 'ap-northeast', '{"seats":10,"plan":"team","po":"PO-991"}', '2026-12-08 22:14:52'),
		(10485, 4, 'refunded', 2900, 'EUR', 'stripe', NULL, 'eu-west', '{"reason":"duplicate","refund_id":"re_3QX"}', '2026-12-08 19:03:17'),
		(10484, 1, 'paid', 14900, 'EUR', 'stripe', NULL, 'eu-central', '{"seats":4,"plan":"pro"}', '2026-12-08 16:40:09'),
		(10483, 2, 'paid', 48000, 'USD', 'stripe', 'ANNUAL', 'us-east', '{"seats":12,"plan":"team"}', '2026-12-08 14:11:28'),
		(10482, 3, 'paid', 14900, 'EUR', 'stripe', NULL, 'eu-north', '{"seats":3,"plan":"pro"}', '2026-12-08 11:27:45');

	INSERT INTO invoices (id, order_id, number, paid_at) VALUES
		(1, 10489, 'INV-2026-0489', '2026-12-09 09:42:12'),
		(2, 10488, 'INV-2026-0488', '2026-12-09 09:18:05');
	`
	if _, err := db.Exec(schema); err != nil {
		t.Fatalf("init promo sqlite schema: %v", err)
	}
	return path
}

func promoApp(now time.Time) *App {
	a := NewApp()
	a.Home = promoHome
	a.Machine = "alex-macbook"
	a.OS = "macOS 15.6"
	a.AppVersion = "1.6.0"
	a.Locale = "en"
	a.StartHidden = true
	a.DockerPromoHidden = true
	a.ChooseFolder = func() {}
	a.FindProjects = func() {}
	a.OnScan = func() {}
	a.RefreshQuotas = func(bool) {}
	a.BuildPlan = func(func(sysenv.Env, ops.Terminal) (ops.Plan, error), func(ops.Plan, error)) {}
	a.RunPlan = func(ops.Plan, func(ops.State)) func() { return func() {} }
	a.DatabaseProfiles = []store.DatabaseProfile{
		{
			ID:         "prod-pg",
			Name:       "Prod Analytics",
			Engine:     "postgres",
			Host:       "db.prod.internal",
			Port:       5432,
			User:       "readonly",
			DBName:     "analytics",
			Env:        "prod",
			ReadOnly:   true,
			TLSMode:    "required",
			SSHEnabled: true,
			SSHHost:    "bastion-eu",
		},
		{
			ID:      "staging-redis",
			Name:    "Staging Cache",
			Engine:  "redis",
			Host:    "redis.staging.internal",
			Port:    6379,
			Env:     "staging",
			TLSMode: "preferred",
		},
		{
			ID:       "prod-clickhouse",
			Name:     "Events OLAP",
			Engine:   "clickhouse",
			Host:     "ch.prod.internal",
			Port:     8443,
			DBName:   "events",
			Env:      "prod",
			ReadOnly: true,
			TLSMode:  "required",
		},
		{
			ID:      "dev-mongo",
			Name:    "Catalog MongoDB",
			Engine:  "mongodb",
			Host:    "127.0.0.1",
			Port:    27017,
			DBName:  "catalog",
			Env:     "local",
			TLSMode: "disabled",
		},
	}
	attachPromoAPI(a, now)
	attachPromoServers(a, now)
	attachPromoForge(a, now)
	a.Snapshot = promoSnapshot(now)
	a.Projects = promoProjects(now)
	a.Sizes = promoSizes(now)
	a.Quotas = promoQuotas(now)
	a.Resources = promoResources(now)
	a.NodeVersions = &versions.Node{
		Releases: []versions.Release{
			{Version: "22.15.0", LTS: "Jod"},
			{Version: "20.18.1", LTS: "Iron"},
			{Version: "18.20.7", LTS: "Hydrogen"},
		},
	}
	a.PythonVersions = &versions.Python{
		Lines: []versions.PythonLine{
			{Cycle: "3.13", Latest: "3.13.3", Release: now.AddDate(-1, 0, 0), End: now.AddDate(4, 0, 0)},
			{Cycle: "3.12", Latest: "3.12.9", Release: now.AddDate(-2, 0, 0), End: now.AddDate(3, 0, 0)},
		},
	}
	a.GoVersions = &versions.Go{Releases: []string{"1.24.2", "1.23.7"}}
	a.RustVersions = &versions.Rust{Lines: []versions.Cycle{{Cycle: "1.85", Latest: "1.85.0", Release: now.AddDate(0, 0, -10)}}}
	return a
}

func syncPromoTimes(a *App, now time.Time) {
	a.Snapshot.Taken = now.Add(-2 * time.Minute)
	if a.Sizes != nil {
		a.Sizes.Taken = now.Add(-2 * time.Minute)
	}
	a.Snapshot.Sessions = promoSessions(now)
	a.Projects = promoProjects(now)
	a.Quotas = promoQuotas(now)
	a.Resources = promoResources(now)
}

func promoSnapshot(now time.Time) *inventory.Snapshot {
	brew := inventory.Source{Kind: inventory.KindPackageManager, Manager: "brew"}
	npm := inventory.Source{Kind: inventory.KindPackageManager, Manager: "npm"}
	fnm := func(v string) inventory.Source {
		return inventory.Source{
			Kind:    inventory.KindVersionManager,
			Manager: "fnm",
			Root:    promoHome + "/.local/share/fnm/node-versions/v" + v,
			Version: v,
		}
	}
	uvRoot := func(v string) string {
		return promoHome + "/.local/share/uv/python/cpython-" + v + "-macos-aarch64-none"
	}
	miseRoot := promoHome + "/.local/share/mise"
	rustRoot := func(name string) string { return promoHome + "/.rustup/toolchains/" + name }
	kubeCfg := promoHome + "/.kube/config"
	kubeWork := promoHome + "/.kube/staging.yaml"

	return &inventory.Snapshot{
		Taken: now.Add(-2 * time.Minute),
		Tools: []inventory.ToolState{
			{
				Tool: "node",
				Installations: []inventory.Installation{
					{
						Tool: "node", Version: "22.14.0",
						Path:   promoHome + "/.local/state/fnm_multishells/48121/bin/node",
						Source: fnm("22.14.0"), OnPath: 1, InGUI: 1, Default: true, Corepack: true,
						Packages: []inventory.Package{
							{Name: "pnpm", Version: "10.6.2", Commands: []string{"pnpm"}},
							{Name: "typescript", Version: "5.8.2", Commands: []string{"tsc"}},
						},
					},
					{
						Tool: "node", Version: "20.18.1",
						Path:   promoHome + "/.local/share/fnm/node-versions/v20.18.1/installation/bin/node",
						Source: fnm("20.18.1"),
					},
				},
				Managers: []inventory.Manager{{Name: "fnm", Version: "1.38.1", SwitchOnCD: true, Files: []string{".node-version", ".nvmrc"}}},
			},
			{
				Tool: "python",
				Installations: []inventory.Installation{
					{
						Tool: "python", Version: "3.13.2",
						Path: uvRoot("3.13.2") + "/bin/python3", RealPath: uvRoot("3.13.2") + "/bin/python3",
						Source:  inventory.Source{Kind: inventory.KindVersionManager, Manager: "uv", Root: uvRoot("3.13.2"), Version: "3.13.2"},
						OnPath:  1,
						InGUI:   1,
						Default: true,
					},
					{
						Tool: "python", Version: "3.12.9",
						Path: uvRoot("3.12.9") + "/bin/python3", RealPath: uvRoot("3.12.9") + "/bin/python3",
						Source: inventory.Source{Kind: inventory.KindVersionManager, Manager: "uv", Root: uvRoot("3.12.9"), Version: "3.12.9"},
					},
				},
				Managers: []inventory.Manager{{Name: "uv", Version: "0.6.5"}},
			},
			{
				Tool: "go",
				Installations: []inventory.Installation{
					{
						Tool: "go", Path: miseRoot + "/shims/go", RealPath: miseRoot + "/shims/go",
						Source: inventory.Source{Kind: inventory.KindVersionManager, Manager: "mise", Root: miseRoot, Shim: true},
						OnPath: 1, InGUI: 1,
					},
					{
						Tool: "go", Version: "1.24.1",
						Path: miseRoot + "/installs/go/1.24.1/bin/go", RealPath: miseRoot + "/installs/go/1.24.1/bin/go",
						Source:  inventory.Source{Kind: inventory.KindVersionManager, Manager: "mise", Root: miseRoot + "/installs/go/1.24.1", Version: "1.24.1"},
						Default: true,
					},
				},
				Managers: []inventory.Manager{{Name: "mise", Version: "2025.3.0", SwitchOnCD: true, Shims: true, ShimsInGUI: true}},
			},
			{
				Tool: "rust",
				Installations: []inventory.Installation{
					{
						Tool: "rust", Path: promoHome + "/.cargo/bin/rustc", RealPath: promoHome + "/.cargo/bin/rustup",
						Source: inventory.Source{Kind: inventory.KindVersionManager, Manager: "rustup", Root: promoHome + "/.rustup", Shim: true},
						OnPath: 1, InGUI: 1,
					},
					{
						Tool: "rust", Version: "1.85.0",
						Path: rustRoot("stable-aarch64-apple-darwin") + "/bin/rustc", RealPath: rustRoot("stable-aarch64-apple-darwin") + "/bin/rustc",
						Source:  inventory.Source{Kind: inventory.KindVersionManager, Manager: "rustup", Root: rustRoot("stable-aarch64-apple-darwin")},
						Default: true,
						Rust:    &inventory.RustToolchain{Name: "stable-aarch64-apple-darwin", Date: "2025-02-20", Targets: []string{"aarch64-apple-darwin"}},
					},
				},
				Managers: []inventory.Manager{{Name: "rustup", Version: "1.28.1", SwitchOnCD: true, Shims: true, ShimsInGUI: true}},
			},
			{
				Tool: "bun",
				Installations: []inventory.Installation{
					{
						Tool: "bun", Version: "1.2.4",
						Path: promoHome + "/.bun/bin/bun", RealPath: promoHome + "/.bun/bin/bun",
						Source: inventory.Source{Kind: inventory.KindInstaller, Root: promoHome + "/.bun"},
						OnPath: 1, InGUI: 1, Default: true,
					},
				},
			},
			{
				Tool: "docker",
				Installations: []inventory.Installation{
					{
						Tool: "docker", Version: "27.5.1",
						Path: "/opt/homebrew/bin/docker", RealPath: "/opt/homebrew/Cellar/docker/27.5.1/bin/docker",
						OnPath: 1, InGUI: 1, Source: brew,
					},
				},
				Docker: &inventory.DockerState{
					Selected:   "colima",
					Running:    4,
					Containers: 6,
					Contexts: []inventory.DockerContext{
						{Name: "colima", Endpoint: "unix://" + promoHome + "/.colima/default/docker.sock", Engine: "Colima", Status: "available", Local: true},
						{Name: "default", Endpoint: "unix:///var/run/docker.sock", Local: true},
					},
					Engines: []inventory.DockerEngine{
						{Name: "Colima", Path: "/opt/homebrew/bin/colima"},
						{Name: "Docker Desktop"},
						{Name: "OrbStack"},
					},
					Plugins: []inventory.Package{
						{Name: "compose", Commands: []string{"docker compose"}},
						{Name: "buildx", Commands: []string{"docker buildx"}},
					},
				},
			},
			{
				Tool: "databases",
				Databases: &inventory.DatabaseState{
					Servers: []inventory.Database{
						{Kind: "PostgreSQL", Name: "PostgreSQL", Version: "17.2", Path: "/opt/homebrew/bin/postgres", Source: "brew", Status: "running", Service: "postgresql@17", Ports: []string{"5432"}},
						{Kind: "Redis", Name: "Redis", Version: "7.4.2", Path: "/opt/homebrew/bin/redis-server", Source: "brew", Status: "running", Service: "redis", Ports: []string{"6379"}},
					},
					DevServices: []inventory.DevService{
						{ID: "mailpit", Name: "Mailpit", Description: "Local SMTP & Email Web UI", Status: "running", Source: "docker", ServicePort: "1025", WebUIPort: "8025"},
						{ID: "minio", Name: "MinIO", Description: "S3-compatible object storage", Status: "stopped", Source: "docker", ServicePort: "9000", WebUIPort: "9001"},
					},
					Listeners: []inventory.DatabaseListener{
						{Address: "127.0.0.1", Port: "5173", Process: "node", PID: "48210", Own: true, Path: "/opt/homebrew/bin/node", Args: []string{"node", promoHome + "/dev/acme-web/node_modules/.bin/vite", "--port", "5173"}, Dirs: []string{promoHome + "/dev/acme-web"}, CPUPercent: 4.8, MemoryBytes: 248 << 20, StartedAt: now.Add(-35 * time.Minute)},
						{Address: "127.0.0.1", Port: "8080", Process: "billing-api", PID: "48415", Own: true, Path: promoHome + "/dev/billing-api/bin/server", Args: []string{"go", "run", "./cmd/server", "--addr", ":8080"}, Dirs: []string{promoHome + "/dev/billing-api"}, CPUPercent: 2.1, MemoryBytes: 64 << 20, StartedAt: now.Add(-18 * time.Minute)},
						{Address: "127.0.0.1", Port: "5432", Process: "postgres", PID: "4128", Own: true, CPUPercent: 0.8, MemoryBytes: 92 << 20, StartedAt: now.Add(-4 * time.Hour)},
						{Address: "127.0.0.1", Port: "6379", Process: "redis-server", PID: "4204", Own: true, CPUPercent: 0.3, MemoryBytes: 18 << 20, StartedAt: now.Add(-4 * time.Hour)},
					},
				},
			},
			{
				Tool: "cli",
				Cli: &inventory.CliState{
					Tools: []inventory.Installation{
						{Tool: "kubectl", Version: "1.32.2", Path: "/opt/homebrew/bin/kubectl", OnPath: 1, Source: brew},
						{Tool: "helm", Version: "3.17.1", Path: "/opt/homebrew/bin/helm", OnPath: 1, Source: brew},
						{Tool: "gh", Version: "2.67.0", Path: "/opt/homebrew/bin/gh", OnPath: 1, Source: brew},
						{Tool: "aws", Version: "2.24.1", Path: "/opt/homebrew/bin/aws", OnPath: 1, Source: brew},
						{Tool: "terraform", Version: "1.11.0", Path: "/opt/homebrew/bin/terraform", OnPath: 1, Source: brew},
						{Tool: "jq", Version: "1.7.1", Path: "/opt/homebrew/bin/jq", OnPath: 1, Source: brew},
						{Tool: "ripgrep", Version: "14.1.1", Path: "/opt/homebrew/bin/rg", OnPath: 1, Source: brew},
					},
					Contexts: []inventory.CliContext{{Tool: "kubectl", Name: "kind-dev", File: kubeCfg}},
					KubeContexts: []inventory.KubeContext{
						{Name: "kind-dev", Cluster: "kind-dev", Namespace: "default", File: kubeCfg},
						{Name: "staging", Cluster: "eks-staging", Namespace: "shop", File: kubeWork, Auth: "aws"},
					},
					KubeFiles:     []inventory.KubeFile{{Path: kubeCfg}, {Path: kubeWork}},
					KubeconfigSet: true,
				},
			},
			{
				Tool: "git",
				Installations: []inventory.Installation{
					{Tool: "git", Version: "2.48.1", Path: "/opt/homebrew/bin/git", RealPath: "/opt/homebrew/Cellar/git/2.48.1/bin/git", OnPath: 1, InGUI: 1, Source: brew},
				},
				Git: &inventory.GitState{
					ConfigFile:    promoHome + "/.gitconfig",
					SSHConfigFile: promoHome + "/.ssh/config",
					Config: []inventory.Setting{
						{Name: "user.name", Value: "Alex Mercer"},
						{Name: "user.email", Value: "alex@northwind.dev"},
						{Name: "init.defaultBranch", Value: "main"},
						{Name: "gpg.format", Value: "ssh"},
						{Name: "commit.gpgsign", Value: "true"},
					},
					Helpers: []string{"osxkeychain"},
					GitHub: &inventory.GitHubCLI{
						Path: "/opt/homebrew/bin/gh", Version: "2.67.0",
						Hosts: []inventory.GitHubHost{{Host: "github.com", User: "alexmercer"}},
					},
					Hosts: []inventory.SSHHost{
						{Alias: "github.com", HostName: "github.com", User: "git", IdentityFile: promoHome + "/.ssh/id_ed25519", IdentitiesOnly: true},
						{Alias: "bastion-eu", HostName: "10.24.0.12", User: "ops", Port: "22", IdentityFile: promoHome + "/.ssh/id_ed25519"},
					},
					Keys: []inventory.SSHKey{
						{Name: "id_ed25519", Type: "ED25519", Hosts: []string{"github.com", "bastion-eu"}, InAgent: true},
					},
				},
			},
			{
				Tool: "editors",
				Editors: &inventory.EditorsState{
					Editors: []inventory.Editor{
						{ID: "cursor", Name: "Cursor", Version: "0.48.6", App: "/Applications/Cursor.app", Command: "cursor", CommandPath: "/usr/local/bin/cursor", Extensions: promoHome + "/.cursor/extensions", Installed: []string{"golang.go", "esbenp.prettier-vscode", "bradlc.vscode-tailwindcss", "eamodio.gitlens"}},
						{ID: "vscode", Name: "Visual Studio Code", Version: "1.98.2", App: "/Applications/Visual Studio Code.app", Command: "code", CommandPath: "/usr/local/bin/code", Extensions: promoHome + "/.vscode/extensions", Installed: []string{"golang.go", "rust-lang.rust-analyzer", "ms-python.python"}},
						{ID: "zed", Name: "Zed", Version: "0.178.5", App: "/Applications/Zed.app", Command: "zed", CommandPath: "/usr/local/bin/zed"},
					},
				},
			},
			{
				Tool: "models",
				Models: &inventory.ModelsState{
					Ollama: &inventory.ModelApp{
						Path: "/opt/homebrew/bin/ollama", Version: "0.6.2", Source: brew,
						Dir: promoHome + "/.ollama/models", Port: "11434",
						Models: []inventory.Model{
							{Name: "qwen2.5-coder:14b", Format: "GGUF", Quant: "Q4_K_M", Family: "qwen2", Parameters: "14.8B", Context: 32768, Capabilities: []string{"completion", "tools"}, Size: 8_980_000_000, Frees: 8_980_000_000, Downloaded: now.AddDate(0, 0, -4), Loaded: true, VRAM: 9_600_000_000, Processor: "100% GPU", Until: "4 minutes from now"},
							{Name: "llama3.3:70b", Format: "GGUF", Quant: "Q4_K_M", Family: "llama", Parameters: "70.6B", Context: 131072, Capabilities: []string{"completion"}, Size: 42_500_000_000, Frees: 42_500_000_000, Downloaded: now.AddDate(0, 0, -18)},
						},
					},
				},
			},
			{
				Tool: "packages",
				PackageManagers: []inventory.PackageManager{
					{
						ID: "brew", Name: "Homebrew", Path: "/opt/homebrew/bin/brew", Version: "4.4.24", Prefix: "/opt/homebrew",
						UpdatesKnown: true, UpdatesFetched: now.Add(-12 * time.Minute), ReasonsKnown: true, FetchedAt: now.Add(-2 * time.Minute),
						Taps: []string{"homebrew/core", "homebrew/cask", "blinks44/hearth"},
						Packages: []inventory.SystemPackage{
							{Name: "mise", Version: "2025.3.0", Available: "2025.3.4", Kind: "formula", Path: "/opt/homebrew/Cellar/mise/2025.3.0", Size: 28 << 20, Description: "Polyglot runtime manager", Tap: "homebrew/core"},
							{Name: "colima", Version: "0.8.1", Kind: "formula", Path: "/opt/homebrew/Cellar/colima/0.8.1", Size: 42 << 20, Description: "Container runtimes on macOS with minimal setup", Tap: "homebrew/core"},
							{Name: "postgresql@17", Version: "17.2", Available: "17.4", Kind: "formula", Path: "/opt/homebrew/Cellar/postgresql@17/17.2", Size: 94 << 20, Description: "Object-relational database system", Tap: "homebrew/core"},
							{Name: "ripgrep", Version: "14.1.1", Kind: "formula", Path: "/opt/homebrew/Cellar/ripgrep/14.1.1", Size: 8 << 20, Description: "Fast recursive search tool", Tap: "homebrew/core"},
							{Name: "hearth", Version: "1.5.0", Kind: "cask", Path: "/opt/homebrew/Caskroom/hearth/1.5.0", Size: 24 << 20, Description: "Local developer environment control center", Tap: "blinks44/hearth"},
						},
					},
				},
			},
		},
		TerminalPath: []inventory.PathEntry{
			{Dir: promoHome + "/.local/state/fnm_multishells/48121/bin", Sources: []inventory.PathSource{{File: promoHome + "/.zshrc", Line: 4, Hook: true}}},
			{Dir: "/opt/homebrew/bin", Sources: []inventory.PathSource{{File: promoHome + "/.zprofile", Line: 1, Hook: true}}},
			{Dir: promoHome + "/.local/share/mise/shims", Sources: []inventory.PathSource{{File: promoHome + "/.zshrc", Line: 7, Hook: true}}},
			{Dir: promoHome + "/.cargo/bin", Sources: []inventory.PathSource{{File: promoHome + "/.zshenv", Line: 1}}},
			{Dir: promoHome + "/.nvm/versions/node/v16.20.2/bin", Missing: true, Sources: []inventory.PathSource{{File: promoHome + "/.zshrc", Line: 14}}},
			{Dir: "/usr/local/bin"},
			{Dir: "/usr/bin"},
			{Dir: "/bin"},
		},
		GUIPath: []inventory.PathEntry{
			{Dir: "/opt/homebrew/bin"},
			{Dir: "/usr/local/bin"},
			{Dir: "/usr/bin"},
			{Dir: "/bin"},
		},
		Agents: []inventory.Agent{
			{
				ID: "claude", Dir: promoHome + "/.claude",
				Installations: []inventory.Installation{{Tool: "claude", Version: "2.1.312", Path: "/opt/homebrew/bin/claude", OnPath: 1, Source: brew}},
				Files: []inventory.AgentFile{
					{Path: promoHome + "/.claude/settings.json", Kind: inventory.FileSettings},
					{Path: promoHome + "/.claude/CLAUDE.md", Kind: inventory.FileInstructions},
					{Path: promoHome + "/.claude/skills", Kind: inventory.FileSkills},
				},
			},
			{
				ID: "codex", Dir: promoHome + "/.codex",
				Installations: []inventory.Installation{{Tool: "codex", Version: "0.168.0", Path: promoHome + "/.npm/bin/codex", OnPath: 1, InGUI: 1, Source: npm}},
				Files: []inventory.AgentFile{
					{Path: promoHome + "/.codex/AGENTS.md", Kind: inventory.FileInstructions},
					{Path: promoHome + "/.codex/config.toml", Kind: inventory.FileSettings},
				},
			},
			{
				ID: "cursor", Dir: promoHome + "/.cursor", App: "/Applications/Cursor.app",
				Files: []inventory.AgentFile{{Path: promoHome + "/.cursor/mcp.json", Kind: inventory.FileMCP}},
			},
		},
		Skills: []inventory.Skill{
			{
				Name: "golang-testing", Description: "Table-driven Go tests, fixtures, and race checks",
				Dir: promoHome + "/.agents/skills/golang-testing", Sum: "s1",
				Paths: []inventory.SkillPath{
					{Path: promoHome + "/.claude/skills/golang-testing", Link: true, Agents: []string{"claude"}},
					{Path: promoHome + "/.agents/skills/golang-testing", Agents: []string{"codex"}},
				},
			},
			{
				Name: "react-perf", Description: "Audit bundle size, suspense boundaries, and memoization",
				Dir: promoHome + "/.agents/skills/react-perf", Sum: "s2",
				Paths: []inventory.SkillPath{
					{Path: promoHome + "/.claude/skills/react-perf", Link: true, Agents: []string{"claude"}},
					{Path: promoHome + "/.agents/skills/react-perf", Agents: []string{"codex"}},
				},
			},
			{
				Name: "sql-review", Description: "Check Postgres migrations for locks and missing indexes",
				Dir: promoHome + "/.claude/skills/sql-review", Sum: "s3",
				Paths: []inventory.SkillPath{
					{Path: promoHome + "/.claude/skills/sql-review", Agents: []string{"claude"}},
				},
			},
		},
		MCP: []inventory.MCPServer{
			{
				Name: "hearth", Agent: "claude", File: promoHome + "/.claude.json", Transport: "stdio",
				Command: "/Applications/Hearth.app/Contents/MacOS/hearth", Args: []string{"mcp"},
				CommandPath: "/Applications/Hearth.app/Contents/MacOS/hearth",
			},
			{
				Name: "hearth", Agent: "codex", File: promoHome + "/.codex/config.toml", Transport: "stdio",
				Command: "/Applications/Hearth.app/Contents/MacOS/hearth", Args: []string{"mcp"},
				CommandPath: "/Applications/Hearth.app/Contents/MacOS/hearth",
			},
			{
				Name: "github", Agent: "claude", File: promoHome + "/.claude.json", Transport: "stdio",
				Command: "npx", Args: []string{"-y", "@modelcontextprotocol/server-github"},
				Env: []string{"GITHUB_TOKEN"}, CommandPath: "/opt/homebrew/bin/npx",
			},
			{
				Name: "github", Agent: "cursor", File: promoHome + "/.cursor/mcp.json", Transport: "stdio",
				Command: "npx", Args: []string{"-y", "@modelcontextprotocol/server-github"},
				Env: []string{"GITHUB_TOKEN"}, CommandPath: "/opt/homebrew/bin/npx",
			},
			{
				Name: "linear", Agent: "claude", File: promoHome + "/.claude.json", Transport: "http",
				URL: "https://mcp.linear.app/mcp", Headers: []string{"Authorization"},
			},
			{
				Name: "postgres", Agent: "codex", File: promoHome + "/.codex/config.toml", Transport: "stdio",
				Command: "npx", Args: []string{"-y", "@modelcontextprotocol/server-postgres"},
				Env: []string{"DATABASE_URL"}, CommandPath: "/opt/homebrew/bin/npx",
			},
		},
		Sessions: promoSessions(now),
	}
}

func promoProjects(now time.Time) []projects.Project {
	return []projects.Project{
		{
			Dir:   promoHome + "/dev/acme-web",
			Files: []string{".nvmrc", "package.json", "pnpm-lock.yaml", "compose.yaml"},
			AI:    []string{"CLAUDE.md", "AGENTS.md"},
			Requirements: []projects.Requirement{
				{Tool: "node", Want: "22", File: ".nvmrc"},
				{Tool: "pnpm", File: "pnpm-lock.yaml"},
			},
			Scripts: []projects.Script{
				{Name: "dev", Source: "package.json", Command: "vite --port 5173", Argv: []string{"pnpm", "run", "dev"}, Dev: true},
				{Name: "build", Source: "package.json", Command: "vite build", Argv: []string{"pnpm", "run", "build"}},
				{Name: "test", Source: "package.json", Command: "vitest run", Argv: []string{"pnpm", "run", "test"}},
			},
			Changed: now.AddDate(0, 0, -2),
		},
		{
			Dir:   promoHome + "/dev/billing-api",
			Files: []string{".nvmrc", "go.mod", "Makefile", "compose.yaml"},
			AI:    []string{"CLAUDE.md", ".mcp.json"},
			Requirements: []projects.Requirement{
				{Tool: "node", Want: "18", File: ".nvmrc"},
				{Tool: "go", Want: "1.24", File: "go.mod"},
			},
			Databases: []projects.DatabaseReference{
				{Kind: "PostgreSQL", Service: "postgres", File: "compose.yaml", Ports: []string{"5432"}},
			},
			Scripts: []projects.Script{
				{Name: "dev", Source: "Makefile", Command: "go run ./cmd/server --addr :8080", Argv: []string{"make", "dev"}, Dev: true},
				{Name: "test", Source: "Makefile", Command: "go test -race ./...", Argv: []string{"make", "test"}},
				{Name: "migrate", Source: "Makefile", Command: "goose up", Argv: []string{"make", "migrate"}},
			},
			Changed: now.AddDate(0, 0, -5),
		},
		{
			Dir:   promoHome + "/dev/ml-worker",
			Files: []string{".python-version", "uv.lock"},
			AI:    []string{"AGENTS.md"},
			Requirements: []projects.Requirement{
				{Tool: "python", Want: "3.12", File: ".python-version"},
			},
			Changed: now.AddDate(0, 0, -1),
		},
		{
			Dir:      promoHome + "/archive/legacy-landing",
			Installs: []string{"node_modules"},
			Changed:  now.AddDate(0, -8, 0),
		},
	}
}

func promoSizes(now time.Time) *inventory.Sizes {
	return &inventory.Sizes{
		Taken: now.Add(-2 * time.Minute),
		Paths: map[string]inventory.Usage{
			promoHome + "/Library/pnpm/store":                                  {Bytes: 4_200_000_000},
			promoHome + "/.bun/install/cache":                                  {Bytes: 1_800_000_000},
			promoHome + "/.cache/uv":                                           {Bytes: 1_900_000_000},
			promoHome + "/.local/share/fnm/node-versions/v20.18.1":             {Bytes: 240_000_000},
			filepath.Join(promoHome+"/archive/legacy-landing", "node_modules"): {Bytes: 860_000_000},
		},
		Caches: []inventory.Cache{
			{ID: "pnpm", Path: promoHome + "/Library/pnpm/store"},
			{ID: "bun", Path: promoHome + "/.bun/install/cache"},
			{ID: "uv", Path: promoHome + "/.cache/uv"},
		},
		Docker: []inventory.DockerUsage{
			{Type: "Images", Count: 14, Active: 10, Bytes: 5_800_000_000, Reclaimable: 1_400_000_000},
			{Type: "Containers", Count: 6, Active: 4, Bytes: 320_000_000, Reclaimable: 180_000_000},
			{Type: "Local Volumes", Count: 4, Active: 4, Bytes: 1_100_000_000, Reclaimable: 0},
			{Type: "Build Cache", Count: 34, Bytes: 3_900_000_000, Reclaimable: 3_900_000_000},
		},
	}
}

func promoSessions(now time.Time) []inventory.AgentSession {
	day := func(ago int) string { return now.AddDate(0, 0, -ago).Format(time.DateOnly) }
	web := promoHome + "/dev/acme-web"
	api := promoHome + "/dev/billing-api"
	ml := promoHome + "/dev/ml-worker"

	// Full 30-day realistic weekday/weekend curve across Claude Code and Codex.
	weights := []float64{
		0.72, 1.05, 0.65, 1.25, 0.42, 0.28, 0.90,
		1.12, 0.78, 0.96, 0.58, 0.30, 0.22, 0.85,
		1.02, 0.64, 0.88, 1.18, 0.48, 0.25, 0.76,
		0.94, 0.68, 1.10, 0.82, 0.35, 0.20, 0.74,
		0.92, 0.66,
	}
	var claudeWeb, codexAPI, claudeML []inventory.TokenUsage
	for ago, w := range weights {
		cIn := int64(float64(680_000) * w)
		cOut := int64(float64(150_000) * w)
		xIn := int64(float64(440_000) * w)
		xOut := int64(float64(96_000) * w)
		claudeWeb = append(claudeWeb, inventory.TokenUsage{
			Day: day(ago), Model: "claude-sonnet-4-6",
			Input: cIn, CacheRead: cIn * 3, Output: cOut,
		})
		codexAPI = append(codexAPI, inventory.TokenUsage{
			Day: day(ago), Model: "gpt-5.4",
			Input: xIn, CacheRead: xIn * 2, Output: xOut,
		})
		if ago%2 == 0 {
			mlIn := int64(float64(210_000) * w)
			mlOut := int64(float64(48_000) * w)
			claudeML = append(claudeML, inventory.TokenUsage{
				Day: day(ago), Model: "claude-opus-4-6",
				Input: mlIn, CacheRead: mlIn * 2, Output: mlOut,
			})
		}
	}

	return []inventory.AgentSession{
		{Agent: "claude", Dir: web, Size: 18_400_000, Modified: now.Add(-15 * time.Minute), Usage: claudeWeb},
		{Agent: "codex", Dir: api, Size: 12_100_000, Modified: now.Add(-42 * time.Minute), Usage: codexAPI},
		{Agent: "claude", Dir: ml, Size: 9_600_000, Modified: now.Add(-2 * time.Hour), Usage: claudeML},
		{Agent: "claude", Dir: promoHome + "/archive/old-proto", Size: 42_000_000, Modified: now.AddDate(0, -2, 0)},
	}
}

func promoPathFixPlan() ops.Plan {
	before := strings.Join([]string{
		`eval "$(fnm env --use-on-cd --shell zsh)"`,
		`eval "$(mise activate zsh)"`,
		`export PATH="$HOME/.nvm/versions/node/v16.20.2/bin:$PATH"`,
		`export EDITOR="cursor --wait"`,
	}, "\n") + "\n"
	after := ops.CommentOut(before, []int{3}, "no such folder")
	return ops.Plan{
		Title:           locales.PathFixTitle(1),
		Why:             locales.PathFixWhy(),
		Action:          locales.PathFixComment(1),
		RestartTerminal: true,
		Steps: []ops.Step{
			{Edit: &ops.FileEdit{Path: promoHome + "/.zshrc", Before: before, After: after}},
		},
		Changes: []string{
			"− " + promoHome + "/.nvm/versions/node/v16.20.2/bin",
		},
	}
}

func attachPromoDocker(a *App, now time.Time) {
	problem := docker.Container{
		ID: strings.Repeat("a", 64), Name: "billing-worker", Image: "ghcr.io/acme/billing:2.4.1",
		RestartCount: 8,
		Compose:      docker.ComposeProject{Name: "billing-api", Dir: promoHome + "/dev/billing-api"},
	}
	problem.State.Status, problem.State.ExitCode = "restarting", 1

	e := docker.Engine{
		Taken:      now,
		Version:    "27.5.1",
		OS:         "Ubuntu 24.04.2 LTS",
		Arch:       "aarch64",
		CPUs:       4,
		Memory:     8 << 30,
		Containers: 6,
		Running:    4,
		Stopped:    2,
		Images:     14,
		Overview: docker.Overview{
			Problems:   []docker.Container{problem},
			CPURead:    true,
			MemoryRead: true,
			Cores:      1.3,
			Memory:     4_300_000_000,
			Disk: docker.OverviewDisk{
				Usage: []inventory.DockerUsage{
					{Type: "Images", Count: 14, Active: 10, Bytes: 5_800_000_000, Reclaimable: 1_400_000_000},
					{Type: "Containers", Count: 6, Active: 4, Bytes: 320_000_000, Reclaimable: 180_000_000},
					{Type: "Local Volumes", Count: 4, Active: 4, Bytes: 1_100_000_000, Reclaimable: 0},
					{Type: "Build Cache", Count: 34, Bytes: 3_900_000_000, Reclaimable: 3_900_000_000},
				},
				VM: docker.VMDisk{
					Path:      promoHome + "/.colima/_lima/_disks/colima/datadisk",
					Allocated: 11_100_000_000,
				},
			},
			Events: docker.OverviewEvents{
				Items: []docker.Event{
					{Action: "die", Name: "billing-worker", ExitCode: "1", Count: 8},
				},
			},
		},
	}

	a.WatchDocker = func(_ docker.Target, _ bool, got func(docker.Engine, error)) func() {
		got(e, nil)
		return func() {}
	}
	a.WatchDockerContainers = func(_ docker.Target, got func([]docker.Container, error, error)) func() {
		got([]docker.Container{problem}, nil, nil)
		return func() {}
	}
}

func attachPromoKube(a *App, now time.Time) {
	cluster := promoKubeCluster(now)
	a.WatchCluster = func(_ kube.Target, got func(kube.Cluster, error)) func() {
		got(cluster, nil)
		return func() {}
	}
	a.ListNamespaces = func(_ kube.Target, got func([]string, error)) func() {
		got([]string{"default", "kube-system", "monitoring"}, nil)
		return func() {}
	}
}

func promoKubeCluster(now time.Time) kube.Cluster {
	ago := func(d time.Duration) time.Time { return now.Add(-d) }
	checkout := kube.Owner{Kind: "Deployment", Name: "checkout-api"}
	web := kube.Owner{Kind: "Deployment", Name: "acme-web"}
	worker := kube.Owner{Kind: "Deployment", Name: "billing-worker"}
	running := func(name, image string) kube.Container {
		return kube.Container{Name: name, Image: image, Ready: true, State: "running"}
	}
	api := running("api", "ghcr.io/acme/checkout:2.8.1")

	return kube.Cluster{
		Taken: now,
		Pods: []kube.Pod{
			{
				Namespace: "default", Name: "checkout-api-7d9f8c5b-x2k4p", UID: "p1",
				Phase: "Running", Reason: "CrashLoopBackOff", Ready: 1, Restarts: 9,
				Usage:    &kube.Resources{CPU: 0.46, Memory: 94 << 20},
				Requests: kube.Resources{CPU: 0.1, Memory: 32 << 20},
				Limits:   kube.Resources{CPU: 0.5, Memory: 100 << 20},
				Containers: []kube.Container{
					{
						Name: "api", Image: "ghcr.io/acme/checkout:2.8.1", Restarts: 9,
						State: "waiting", Reason: "CrashLoopBackOff",
						Message: "back-off 2m40s restarting failed container=api",
						Last:    &kube.Run{Reason: "Error", ExitCode: 1, Started: ago(3 * time.Minute), Finished: ago(3*time.Minute - 4*time.Second)},
					},
					running("envoy", "envoyproxy/envoy:v1.32.2"),
				},
				Node: "kind-worker", IP: "10.244.1.17", QoS: "Burstable",
				Created: ago(2 * time.Hour), Owner: checkout,
			},
			{
				Namespace: "default", Name: "checkout-api-7d9f8c5b-m8q2z", UID: "p2",
				Phase: "Running", Ready: 2,
				Usage:      &kube.Resources{CPU: 0.14, Memory: 68 << 20},
				Containers: []kube.Container{api, running("envoy", "envoyproxy/envoy:v1.32.2")},
				Node:       "kind-worker2", Created: ago(2 * time.Hour), Owner: checkout,
			},
			{
				Namespace: "default", Name: "acme-web-6b4d9c8f-j4n7w", UID: "p3",
				Phase: "Running", Ready: 1,
				Usage:      &kube.Resources{CPU: 0.08, Memory: 84 << 20},
				Containers: []kube.Container{running("web", "ghcr.io/acme/web:1.12.0")},
				Node:       "kind-worker", Created: ago(6 * time.Hour), Owner: web,
			},
			{
				Namespace: "default", Name: "acme-web-6b4d9c8f-t9v2r", UID: "p4",
				Phase: "Running", Ready: 1,
				Usage:      &kube.Resources{CPU: 0.06, Memory: 76 << 20},
				Containers: []kube.Container{running("web", "ghcr.io/acme/web:1.12.0")},
				Node:       "kind-worker2", Created: ago(6 * time.Hour), Owner: web,
			},
			{
				Namespace: "default", Name: "billing-worker-5f8a2-k7p3d", UID: "p5",
				Phase: "Running", Ready: 1,
				Usage:      &kube.Resources{CPU: 0.19, Memory: 96 << 20},
				Containers: []kube.Container{running("worker", "ghcr.io/acme/billing:2.4.1")},
				Node:       "kind-worker", Created: ago(14 * time.Hour), Owner: worker,
			},
			{
				Namespace: "default", Name: "db-migrate-29410-abcde", UID: "p6",
				Phase:      "Succeeded",
				Containers: []kube.Container{{Name: "migrate", Image: "ghcr.io/acme/migrate:4.2", State: "terminated", Reason: "Completed"}},
				Created:    ago(38 * time.Minute), Owner: kube.Owner{Kind: "Job", Name: "db-migrate-29410"},
			},
		},
		Deployments: []kube.Deployment{
			{Namespace: "default", Name: "checkout-api", UID: "d1", Replicas: 2, Pods: 2, Ready: 1, Updated: 2, Available: 1, Created: ago(12 * 24 * time.Hour)},
			{Namespace: "default", Name: "acme-web", UID: "d2", Replicas: 2, Pods: 2, Ready: 2, Updated: 2, Available: 2, Created: ago(18 * 24 * time.Hour)},
			{Namespace: "default", Name: "billing-worker", UID: "d3", Replicas: 1, Pods: 1, Ready: 1, Updated: 1, Available: 1, Created: ago(7 * 24 * time.Hour)},
		},
	}
}

func promoQuotas(now time.Time) *aiquota.Snapshot {
	used1240 := 12.40
	limit20 := 20.0
	extraUsed := 4.50
	extraLimit := 50.0
	return &aiquota.Snapshot{
		CheckedAt: now.Add(-40 * time.Second),
		Providers: []aiquota.ProviderQuota{
			{
				Provider:  aiquota.ProviderClaude,
				Name:      "Claude Code",
				Plan:      "Max",
				Status:    aiquota.StatusOK,
				Installed: true,
				UpdatedAt: now.Add(-30 * time.Second),
				Windows: []aiquota.QuotaWindow{
					{Kind: aiquota.WindowSession, Used: 38, Duration: 5 * time.Hour, ResetsAt: now.Add(2*time.Hour + 15*time.Minute)},
					{Kind: aiquota.WindowWeekly, Used: 26, Duration: 7 * 24 * time.Hour, ResetsAt: now.Add(4 * 24 * time.Hour)},
					{Kind: aiquota.WindowWeekly, Model: "Sonnet", Used: 12, Duration: 7 * 24 * time.Hour, ResetsAt: now.Add(4 * 24 * time.Hour)},
				},
			},
			{
				Provider:  aiquota.ProviderCodex,
				Name:      "Codex",
				Plan:      "Plus",
				Status:    aiquota.StatusOK,
				Installed: true,
				UpdatedAt: now.Add(-30 * time.Second),
				Windows: []aiquota.QuotaWindow{
					{Kind: aiquota.WindowSession, Used: 18, Duration: 5 * time.Hour, ResetsAt: now.Add(3*time.Hour + 40*time.Minute)},
					{Kind: aiquota.WindowWeekly, Used: 54, Duration: 7 * 24 * time.Hour, ResetsAt: now.Add(2 * 24 * time.Hour)},
				},
			},
			{
				Provider:  aiquota.ProviderAntigravity,
				Name:      "Antigravity",
				Plan:      "Pro",
				Status:    aiquota.StatusOK,
				Installed: true,
				UpdatedAt: now.Add(-20 * time.Second),
				Windows: []aiquota.QuotaWindow{
					{Kind: aiquota.WindowSession, Group: "Claude", Used: 86, Duration: 5 * time.Hour, ResetsAt: now.Add(52 * time.Minute)},
					{Kind: aiquota.WindowSession, Group: "Gemini Pro", Used: 42, Duration: 5 * time.Hour, ResetsAt: now.Add(3 * time.Hour)},
					{Kind: aiquota.WindowSession, Group: "Gemini Flash", Used: 10, Duration: 5 * time.Hour, ResetsAt: now.Add(4 * time.Hour)},
				},
			},
			{
				Provider:  aiquota.ProviderCursor,
				Name:      "Cursor",
				Plan:      "Pro",
				Status:    aiquota.StatusOK,
				Installed: true,
				UpdatedAt: now.Add(-45 * time.Second),
				Windows: []aiquota.QuotaWindow{
					{Kind: aiquota.WindowMonthly, Used: 62, DollarsUsed: &used1240, DollarsLimit: &limit20, Duration: 30 * 24 * time.Hour, ResetsAt: now.Add(11 * 24 * time.Hour)},
				},
				Credits: &aiquota.CreditsInfo{UsedUSD: &extraUsed, LimitUSD: &extraLimit},
			},
			{
				Provider:  aiquota.ProviderGemini,
				Name:      "Gemini CLI",
				Status:    aiquota.StatusSignedOut,
				Installed: true,
			},
			{
				Provider:  aiquota.ProviderKimi,
				Name:      "Kimi Code",
				Status:    aiquota.StatusAPIKey,
				Installed: true,
			},
		},
	}
}

func promoResources(now time.Time) *sysmon.Snapshot {
	perfPcts := []float64{28, 34, 18, 42, 22, 16}
	effPcts := []float64{64, 58, 72, 49}
	cores := make([]sysmon.CoreUsage, 0, len(perfPcts)+len(effPcts))
	for i, pct := range perfPcts {
		cores = append(cores, sysmon.CoreUsage{
			Index:   i,
			Label:   fmt.Sprintf("P%d", i+1),
			Kind:    sysmon.CorePerformance,
			Percent: pct,
			User:    pct * 0.78,
			System:  pct * 0.22,
		})
	}
	for i, pct := range effPcts {
		cores = append(cores, sysmon.CoreUsage{
			Index:   len(perfPcts) + i,
			Label:   fmt.Sprintf("E%d", i+1),
			Kind:    sysmon.CoreEfficiency,
			Percent: pct,
			User:    pct * 0.74,
			System:  pct * 0.26,
		})
	}

	wave := []float64{
		22, 25, 29, 34, 31, 27, 24, 28, 36, 44,
		41, 35, 30, 26, 29, 38, 46, 52, 43, 34,
		31, 28, 25, 30, 37, 42, 39, 33, 30, 32, 34,
	}
	history := make([]sysmon.HistoryPoint, len(wave))
	for i, total := range wave {
		history[i] = sysmon.HistoryPoint{
			At:     now.Add(-time.Duration(len(wave)-1-i) * 2 * time.Second),
			Total:  total,
			User:   total * 0.76,
			System: total * 0.24,
		}
	}
	history1h := make([]sysmon.HistoryPoint, 61)
	for i := range history1h {
		total := 18 + wave[i%len(wave)]*0.65
		history1h[i] = sysmon.HistoryPoint{
			At:     now.Add(-time.Duration(60-i) * time.Minute),
			Total:  total,
			User:   total * 0.75,
			System: total * 0.25,
		}
	}
	history12h := make([]sysmon.HistoryPoint, 49)
	for i := range history12h {
		total := 14 + wave[i%len(wave)]*0.75
		history12h[i] = sysmon.HistoryPoint{
			At:     now.Add(-time.Duration(48-i) * 15 * time.Minute),
			Total:  total,
			User:   total * 0.74,
			System: total * 0.26,
		}
	}

	gib := uint64(1024 * 1024 * 1024)
	gb := uint64(1000 * 1000 * 1000)

	return &sysmon.Snapshot{
		Taken: now,
		CPU: sysmon.CPUSnapshot{
			Model:       "Apple M3 Pro",
			Total:       34.2,
			User:        26.0,
			System:      8.2,
			Idle:        65.8,
			Load1:       2.18,
			Load5:       1.92,
			Load15:      1.64,
			HasLoadAvg:  true,
			Cores:       cores,
			HasHybrid:   true,
			PerfCores:   len(perfPcts),
			EffCores:    len(effPcts),
			PerfPercent: 27,
			EffPercent:  61,
			Thermal:     sysmon.ThermalNominal,
		},
		Memory: sysmon.MemorySnapshot{
			Total:       32 * gib,
			Used:        14*gib + 600*1024*1024,
			Active:      10*gib + 400*1024*1024,
			Cached:      4*gib + 200*1024*1024,
			Available:   17*gib + 400*1024*1024,
			SwapTotal:   2 * gib,
			SwapUsed:    380 * 1024 * 1024,
			UsedPercent: 45.6,
			Pressure:    sysmon.PressureNormal,
		},
		Disk: sysmon.DiskSnapshot{
			Mount:            "/",
			Label:            "Macintosh HD",
			FileSystem:       "APFS",
			Total:            995 * gb,
			Used:             572 * gb,
			Free:             423 * gb,
			UsedPercent:      57.5,
			ReadBytesPerSec:  24 * 1000 * 1000,
			WriteBytesPerSec: 8 * 1000 * 1000,
			HasThroughput:    true,
		},
		Processes: []sysmon.ProcessInfo{
			{
				PID:      48210,
				Name:     "node",
				Path:     "/opt/homebrew/bin/node",
				Detail:   "vite --port 5173",
				Own:      true,
				CPU:      11.4,
				MemBytes: 420 * 1024 * 1024,
				Category: sysmon.CatDevServer,
				Badge:    "Vite",
				Project:  "acme-web",
				Port:     "5173",
			},
			{
				PID:      31042,
				Name:     "gopls",
				Path:     promoHome + "/go/bin/gopls",
				Detail:   "language server",
				Own:      true,
				CPU:      7.8,
				MemBytes: 1120 * 1024 * 1024,
				Category: sysmon.CatEditorLSP,
				Badge:    "LSP",
				Project:  "billing-api",
			},
			{
				PID:      29410,
				Name:     "colima / lima-vm",
				Path:     "/opt/homebrew/bin/limactl",
				Detail:   "default VM · 4 containers",
				Own:      true,
				CPU:      6.2,
				MemBytes: 2150 * 1024 * 1024,
				Category: sysmon.CatDocker,
				Badge:    "Colima",
			},
			{
				PID:      22410,
				Name:     "ollama runner",
				Path:     "/opt/homebrew/bin/ollama",
				Detail:   "qwen2.5-coder:7b",
				Own:      true,
				CPU:      3.4,
				MemBytes: 4100 * 1024 * 1024,
				Category: sysmon.CatModels,
				Badge:    "Models",
			},
			{
				PID:      4128,
				Name:     "postgres",
				Path:     "/opt/homebrew/bin/postgres",
				Detail:   "postgresql@17 :5432",
				Own:      true,
				CPU:      1.2,
				MemBytes: 184 * 1024 * 1024,
				Category: sysmon.CatDatabase,
				Badge:    "PostgreSQL",
				Port:     "5432",
			},
			{
				PID:      901,
				Name:     "WindowServer",
				Path:     "/System/Library/PrivateFrameworks/SkyLight.framework/Resources/WindowServer",
				Own:      false,
				CPU:      4.2,
				MemBytes: 580 * 1024 * 1024,
				Category: sysmon.CatOther,
			},
		},
		DevStack: sysmon.DevStackSummary{
			MemBytes:     7974 * 1024 * 1024,
			CPUPercent:   30.0,
			ProcessCount: 5,
			Categories: []sysmon.DevCategoryUsage{
				{Category: sysmon.CatModels, MemBytes: 4100 * 1024 * 1024, CPUPercent: 3.4, Count: 1},
				{Category: sysmon.CatDocker, MemBytes: 2150 * 1024 * 1024, CPUPercent: 6.2, Count: 1},
				{Category: sysmon.CatEditorLSP, MemBytes: 1120 * 1024 * 1024, CPUPercent: 7.8, Count: 1},
				{Category: sysmon.CatDevServer, MemBytes: 420 * 1024 * 1024, CPUPercent: 11.4, Count: 1},
				{Category: sysmon.CatDatabase, MemBytes: 184 * 1024 * 1024, CPUPercent: 1.2, Count: 1},
			},
		},
		History:    history,
		History1h:  history1h,
		History12h: history12h,
	}
}

func promoTrayPopoverActions(a *App, now time.Time) TrayPopoverActions {
	// Keep 2 running services in the standalone popover shot (Vite dev server +
	// Docker Postgres) plus 2 compact quota providers so all four sections
	// (Running Now, AI Quotas, Resources, Contexts) stay completely visible
	// inside the 680px popover without scrolling.
	if db, ok := a.Snapshot.Tool("databases"); ok && db.Databases != nil {
		db.Databases.Servers = nil
		if len(db.Databases.Listeners) > 1 {
			db.Databases.Listeners = db.Databases.Listeners[:1]
		}
	}
	pg := docker.Container{
		ID:      "c1",
		Name:    "acme-postgres",
		Image:   "postgres:17-alpine",
		Ports:   "127.0.0.1:5432->5432/tcp",
		Compose: docker.ComposeProject{Name: "billing-api", Dir: promoHome + "/dev/billing-api"},
	}
	pg.State.Status = "running"

	quotas := promoQuotas(now)
	if len(quotas.Providers) > 0 && len(quotas.Providers[0].Windows) > 2 {
		quotas.Providers[0].Windows = quotas.Providers[0].Windows[:2]
	}
	a.QuotaTrayHidden = []string{string(aiquota.ProviderAntigravity), string(aiquota.ProviderCursor)}

	return TrayPopoverActions{
		Containers:            []docker.Container{pg},
		Quotas:                quotas,
		Resources:             promoResources(now),
		HasColima:             true,
		ColimaRunning:         true,
		DockerContext:         "colima",
		DockerContexts:        []string{"colima", "default"},
		KubeContext:           "kind-dev",
		KubeContexts:          []string{"kind-dev", "staging"},
		OnRefresh:             func() {},
		OnOpenHearth:          func() {},
		OnOpenSettings:        func() {},
		OnOpenResources:       func() {},
		OnOpenQuotas:          func() {},
		OnOpenPorts:           func() {},
		OnOpenDocker:          func() {},
		OnOpenContainer:       func(string, string) {},
		OnOpenContainers:      func() {},
		OnOpenKube:            func() {},
		OnStopContainer:       func(docker.Container) {},
		OnRestartContainer:    func(docker.Container) {},
		OnStopDatabase:        func(inventory.Database) {},
		OnStopProcess:         func(inventory.DatabaseListener) {},
		OnToggleColima:        func(bool) {},
		OnSwitchDockerContext: func(string) {},
		OnSwitchKubeContext:   func(string) {},
	}
}

func attachPromoScaffoldTools(a *App) {
	if a.Snapshot == nil {
		return
	}
	brew := inventory.Source{Kind: inventory.KindPackageManager, Manager: "brew"}
	extra := []inventory.ToolState{
		{
			Tool: "pnpm",
			Installations: []inventory.Installation{
				{Tool: "pnpm", Version: "10.6.2", Path: "/opt/homebrew/bin/pnpm", OnPath: 1, InGUI: 1, Source: brew},
			},
		},
		{
			Tool: "php",
			Installations: []inventory.Installation{
				{Tool: "php", Version: "8.4.4", Path: "/opt/homebrew/bin/php", OnPath: 1, InGUI: 1, Source: brew},
			},
		},
		{
			Tool: "composer",
			Installations: []inventory.Installation{
				{Tool: "composer", Version: "2.8.6", Path: "/opt/homebrew/bin/composer", OnPath: 1, InGUI: 1, Source: brew},
			},
		},
		{
			Tool: "git",
			Installations: []inventory.Installation{
				{Tool: "git", Version: "2.48.1", Path: "/opt/homebrew/bin/git", OnPath: 1, InGUI: 1, Source: brew},
			},
		},
	}
	for _, ts := range extra {
		if _, ok := a.Snapshot.Tool(ts.Tool); !ok {
			a.Snapshot.Tools = append(a.Snapshot.Tools, ts)
		}
	}
	// Ensure Go & Rust versions satisfy beta Laravel Go/Rust notes cleanly.
	if g, ok := a.Snapshot.Tool("go"); ok {
		for i := range g.Installations {
			if g.Installations[i].Version != "" {
				g.Installations[i].Version = "1.27.3"
			}
		}
	}
	if r, ok := a.Snapshot.Tool("rust"); ok {
		for i := range r.Installations {
			if r.Installations[i].Version != "" {
				r.Installations[i].Version = "1.99.0"
			}
		}
	}
}

// TestGenerateV14VideoShots renders high-DPI dark-mode New Project modal frames
// across multiple frameworks for the v1.4 launch video.
//
// Run with:
//
//	go test -tags promo -run TestGenerateV14VideoShots ./internal/ui -v
func attachPromoAPI(a *App, now time.Time) {
	a.APIEnvironments = []store.APIEnvironment{
		{
			ID:   "env-local",
			Name: "Local",
			Kind: "local",
			Variables: []store.APIEnvVar{
				{Name: "baseUrl", Value: "https://billing-api.localhost"},
				{Name: "apiVersion", Value: "2026-12"},
				{Name: "stripe_test_key", Secret: true, Remember: true},
			},
		},
		{
			ID:   "env-staging",
			Name: "Staging",
			Kind: "staging",
			Variables: []store.APIEnvVar{
				{Name: "baseUrl", Value: "https://staging.api.acme.dev"},
				{Name: "apiVersion", Value: "2026-12"},
			},
		},
		{
			ID:   "env-prod",
			Name: "Production",
			Kind: "prod",
			Variables: []store.APIEnvVar{
				{Name: "baseUrl", Value: "https://api.acme.dev"},
				{Name: "apiVersion", Value: "2026-12"},
			},
		},
	}
	a.APIActiveEnvID = "env-local"
	a.APICollections = []store.APICollection{
		{
			ID:   "col-billing",
			Name: "Billing API",
			Requests: []store.APISavedRequest{
				{
					ID:       "req-checkout",
					Name:     "Create checkout session",
					Protocol: apiclient.ProtocolHTTP,
					Method:   http.MethodPost,
					URL:      "{{baseUrl}}/v1/checkout/sessions",
					Headers: []store.APIKeyValue{
						{Key: "Content-Type", Value: "application/json", Enabled: true},
						{Key: "X-API-Version", Value: "{{apiVersion}}", Enabled: true},
					},
					Auth:     store.APIAuth{Type: apiclient.AuthBearer, Token: "{{stripe_test_key}}"},
					BodyType: apiclient.BodyJSON,
					Body:     "{\n  \"customer_id\": \"cus_9f8a21\",\n  \"plan\": \"team_annual\",\n  \"seats\": 6,\n  \"currency\": \"USD\"\n}",
				},
				{
					ID:       "req-orders",
					Name:     "List paid orders",
					Protocol: apiclient.ProtocolHTTP,
					Method:   http.MethodGet,
					URL:      "{{baseUrl}}/v1/orders?status=paid&limit=25",
				},
			},
		},
	}
	a.APITrafficRecords = []localproxy.TrafficRecord{
		{
			ID:         "tr-1",
			Timestamp:  now.Add(-14 * time.Second),
			Source:     localproxy.TrafficSourceTunnel,
			Method:     http.MethodPost,
			Scheme:     "https",
			Host:       "amber-brook.trycloudflare.com",
			Path:       "/v1/webhooks/stripe",
			StatusCode: 200,
			DurationMs: 38,
			RequestHeaders: http.Header{
				"Content-Type":     {"application/json"},
				"Stripe-Signature": {"t=1734338100,v1=5257a869e7ecebeda32affa62cdca3fa51cad7e77a0e56ff536d0ce8e108d8bd"},
				"Authorization":    {"Bearer whsec_live_9f8a21c4"},
			},
			ResponseHeaders: http.Header{
				"Content-Type": {"application/json"},
				"X-Request-Id": {"req_01JFX9K2M4"},
			},
			RequestBody:  []byte("{\n  \"id\": \"evt_3QX9k2\",\n  \"type\": \"checkout.session.completed\",\n  \"data\": {\n    \"customer\": \"cus_9f8a21\",\n    \"amount_total\": 48000,\n    \"currency\": \"usd\"\n  }\n}"),
			ResponseBody: []byte("{\n  \"received\": true,\n  \"order_id\": 10489\n}"),
		},
		{
			ID:         "tr-2",
			Timestamp:  now.Add(-42 * time.Second),
			Source:     localproxy.TrafficSourceLocalProxy,
			Method:     http.MethodPost,
			Scheme:     "https",
			Host:       "billing-api.localhost",
			Path:       "/v1/checkout/sessions",
			StatusCode: 201,
			DurationMs: 64,
			RequestHeaders: http.Header{
				"Content-Type": {"application/json"},
			},
			ResponseBody: []byte(`{"id":"cs_test_a19f","status":"open","amount_total":48000}`),
		},
		{
			ID:         "tr-3",
			Timestamp:  now.Add(-2 * time.Minute),
			Source:     localproxy.TrafficSourceLocalProxy,
			Method:     http.MethodGet,
			Scheme:     "https",
			Host:       "billing-api.localhost",
			Path:       "/v1/orders?status=paid&limit=25",
			StatusCode: 200,
			DurationMs: 19,
		},
		{
			ID:         "tr-4",
			Timestamp:  now.Add(-4 * time.Minute),
			Source:     localproxy.TrafficSourceForward,
			Method:     http.MethodPost,
			Scheme:     "https",
			Host:       "api.stripe.com",
			Path:       "/v1/payment_intents",
			StatusCode: 402,
			DurationMs: 218,
		},
	}
}

func openPromoAPIWorkspace(a *App, now time.Time) {
	req := apiclient.Request{
		ID:       "req-checkout",
		Name:     "Create checkout session",
		Protocol: apiclient.ProtocolHTTP,
		Method:   http.MethodPost,
		URL:      "{{baseUrl}}/v1/checkout/sessions",
		Headers: []store.APIKeyValue{
			{Key: "Content-Type", Value: "application/json", Enabled: true},
			{Key: "X-API-Version", Value: "{{apiVersion}}", Enabled: true},
		},
		Auth:     store.APIAuth{Type: apiclient.AuthBearer, Token: "{{stripe_test_key}}"},
		BodyType: apiclient.BodyJSON,
		Body:     "{\n  \"customer_id\": \"cus_9f8a21\",\n  \"plan\": \"team_annual\",\n  \"seats\": 6,\n  \"currency\": \"USD\"\n}",
	}
	tab := a.openAPIRequestTab(req, "col-billing")
	tab.reqSubTab = 3  // Body
	tab.respSubTab = 0 // Pretty
	respBody := []byte("{\n  \"id\": \"cs_test_a19f8c2d\",\n  \"object\": \"checkout.session\",\n  \"status\": \"open\",\n  \"customer\": \"cus_9f8a21\",\n  \"plan\": \"team_annual\",\n  \"seats\": 6,\n  \"amount_total\": 48000,\n  \"currency\": \"usd\",\n  \"url\": \"https://checkout.acme.dev/c/cs_test_a19f8c2d\"\n}")
	tab.lastResp = &apiclient.Response{
		StatusCode:  200,
		Status:      "200 OK",
		Proto:       "HTTP/2.0",
		TLSVersion:  "TLS 1.3",
		ContentType: "application/json; charset=utf-8",
		SizeBytes:   int64(len(respBody)),
		Body:        respBody,
		Headers: http.Header{
			"Content-Type":  {"application/json; charset=utf-8"},
			"X-Request-Id":  {"req_01JFX9K2M4"},
			"Cache-Control": {"no-store"},
		},
		Timings: apiclient.Timings{
			DNS:   4 * time.Millisecond,
			TCP:   8 * time.Millisecond,
			TLS:   14 * time.Millisecond,
			TTFB:  32 * time.Millisecond,
			Total: 64 * time.Millisecond,
		},
		FinalURL:    "https://billing-api.localhost/v1/checkout/sessions",
		CompletedAt: now.Add(-12 * time.Second),
		EnvID:       "env-local",
		EnvName:     "Local",
	}
	a.router.Push(apiWorkspacePage)
}

func attachPromoServers(a *App, now time.Time) {
	a.ServerProfiles = []store.ServerProfile{
		{
			ID:             "srv-prod",
			Name:           "prod-eu-1",
			Host:           "195.201.48.12",
			Port:           22,
			User:           "ubuntu",
			AuthMode:       store.ServerAuthKey,
			ProxyJump:      "bastion-eu",
			Env:            store.ServerEnvProd,
			ReadOnly:       true,
			Favorite:       true,
			RememberSecret: true,
		},
		{
			ID:             "srv-staging",
			Name:           "staging-api",
			Host:           "10.24.8.15",
			Port:           22,
			User:           "deploy",
			AuthMode:       store.ServerAuthKey,
			Env:            store.ServerEnvWork,
			RememberSecret: true,
		},
		{
			ID:       "srv-hetzner",
			Name:     "hetzner-edge",
			Host:     "65.109.14.88",
			Port:     2222,
			User:     "root",
			AuthMode: store.ServerAuthKey,
			Env:      store.ServerEnvPersonal,
		},
	}
	a.SSHConfigHosts = []sshhost.ConfigEntry{
		{Alias: "bastion-eu", HostName: "195.201.48.2", Port: 22, User: "alex"},
		{Alias: "home-nas", HostName: "192.168.1.40", Port: 22, User: "alex"},
	}
	a.SSHTunnels = []sshhost.TunnelInfo{
		{
			ID:          "ssh-tun-pg",
			ServerID:    "srv-prod",
			ServerName:  "prod-eu-1",
			ServerEnv:   store.ServerEnvProd,
			LocalPort:   15432,
			RemoteHost:  "127.0.0.1",
			RemotePort:  5432,
			ServiceHint: "postgres",
			StartedAt:   now.Add(-18 * time.Minute),
		},
	}
	a.KeychainAvailable = func() bool { return true }
	a.HasServerSecret = func(id string) bool { return id == "srv-prod" || id == "srv-staging" }
}

func openPromoServerLive(a *App, now time.Time) {
	p := a.ServerProfiles[0]
	a.servers.activeID = p.ID
	a.servers.activeProfile = p
	a.servers.connected = true
	a.servers.connecting = false
	a.servers.liveTab = 0
	a.servers.overview = sshhost.Overview{
		Taken:           now.Add(-2 * time.Second),
		Hostname:        "prod-eu-1",
		OSName:          "Ubuntu 24.04.2 LTS",
		Kernel:          "6.8.0-51-generic",
		Arch:            "x86_64",
		CPUs:            8,
		CPUPercent:      34.2,
		IOWaitPercent:   1.2,
		Load1:           1.42,
		Load5:           1.28,
		Load15:          1.09,
		UptimeSeconds:   42*86400 + 11*3600 + 24*60,
		MemTotalBytes:   16 * 1024 * 1024 * 1024,
		MemUsedBytes:    9800 * 1024 * 1024,
		MemAvailBytes:   6200 * 1024 * 1024,
		MemCachedBytes:  3400 * 1024 * 1024,
		SwapTotalBytes:  4 * 1024 * 1024 * 1024,
		SwapUsedBytes:   184 * 1024 * 1024,
		RemoteAddr:      "195.201.48.12:22",
		HostFingerprint: "SHA256:9xK4mHearthKeyQ2v8L",
		ProxyInfo:       "ProxyJump: bastion-eu",
		Disks: []sshhost.DiskUsage{
			{Mount: "/", TotalBytes: 160 * 1024 * 1024 * 1024, UsedBytes: 102 * 1024 * 1024 * 1024, UsedPct: 64},
			{Mount: "/var/lib/postgresql", TotalBytes: 240 * 1024 * 1024 * 1024, UsedBytes: 168 * 1024 * 1024 * 1024, UsedPct: 70},
		},
		TopProcesses: []sshhost.RemoteProcess{
			{PID: 1842, Command: "postgres", CPUPercent: 14.8, MemPercent: 26.4, RSSBytes: 4220 * 1024 * 1024},
			{PID: 2410, Command: "billing-api", CPUPercent: 9.2, MemPercent: 11.8, RSSBytes: 1890 * 1024 * 1024},
			{PID: 912, Command: "redis-server", CPUPercent: 3.1, MemPercent: 6.2, RSSBytes: 990 * 1024 * 1024},
			{PID: 644, Command: "nginx", CPUPercent: 1.4, MemPercent: 1.8, RSSBytes: 288 * 1024 * 1024},
		},
	}
	cpuSeries := []float64{24, 26, 29, 27, 31, 38, 42, 36, 33, 30, 35, 39, 37, 34, 32, 36, 35, 34.2}
	pts := make([]serverCPUPoint, 0, len(cpuSeries))
	for i, v := range cpuSeries {
		pts = append(pts, serverCPUPoint{
			At:    now.Add(-time.Duration(len(cpuSeries)-1-i) * 3 * time.Second),
			Total: v,
			Sys:   v * 0.24,
		})
	}
	a.servers.cpuHistory = pts
	a.servers.services = sshhost.ServicesSnapshot{
		Taken:            now.Add(-2 * time.Second),
		SystemdAvailable: true,
		Units: []sshhost.SystemdUnit{
			{Name: "billing-api.service", ActiveState: "active", SubState: "running", Description: "Acme Billing API"},
			{Name: "postgresql@16-main.service", ActiveState: "active", SubState: "running", Description: "PostgreSQL Cluster 16"},
			{Name: "nginx.service", ActiveState: "active", SubState: "running", Description: "High performance web server"},
			{Name: "webhook-retry.service", ActiveState: "failed", SubState: "failed", Description: "Stripe webhook retry worker"},
		},
		Ports: []sshhost.ListenPort{
			{BindAddr: "127.0.0.1", Port: 5432, Process: "postgres", Public: false},
			{BindAddr: "127.0.0.1", Port: 6379, Process: "redis-server", Public: false},
			{BindAddr: "0.0.0.0", Port: 443, Process: "nginx", Public: true},
		},
		Bridges: []sshhost.DetectedBridge{
			{Kind: sshhost.BridgePostgres, Title: "PostgreSQL", Subtitle: "127.0.0.1:5432", RemoteHost: "127.0.0.1", RemotePort: 5432, Available: true},
			{Kind: sshhost.BridgeRedis, Title: "Redis", Subtitle: "127.0.0.1:6379", RemoteHost: "127.0.0.1", RemotePort: 6379, Available: true},
			{Kind: sshhost.BridgeDocker, Title: "Docker Engine", Subtitle: "/var/run/docker.sock", SocketPath: "/var/run/docker.sock", Available: true},
		},
	}
	a.router.Push(serverLivePage)
}

func attachPromoForge(a *App, now time.Time) {
	a.ForgeHosts = []store.ForgeHost{
		{
			ID:            "github-acme",
			Kind:          store.ForgeKindGitHub,
			Name:          "GitHub",
			BaseURL:       "https://github.com",
			Username:      "alexdev",
			AuthMode:      store.ForgeAuthToken,
			RememberToken: true,
		},
		{
			ID:            "gitlab-corp",
			Kind:          store.ForgeKindGitLab,
			Name:          "GitLab · Acme",
			BaseURL:       "https://gitlab.acme.internal",
			Username:      "alex",
			AuthMode:      store.ForgeAuthToken,
			RememberToken: true,
			TLSCAPath:     "/etc/ssl/acme-ca.pem",
		},
	}
	a.ForgeLoadInbox = func(_ store.ForgeHost, done func(forge.Inbox, error)) {
		done(forge.Inbox{
			ReviewRequested: []forge.PullRequest{
				{
					ID: 1, Number: 418, RepoFullName: "acme/billing-api",
					Title: "feat: idempotency keys for stripe webhooks", State: "open",
					Author: "anna-w", SourceBranch: "feat/idempotency", TargetBranch: "main",
					PipelineStatus: forge.StatusSuccess, UpdatedAt: now.Add(-14 * time.Minute),
				},
				{
					ID: 2, Number: 109, RepoFullName: "acme/web-app",
					Title: "fix: keep checkout currency synced on plan switch", State: "open",
					Author: "mark-c", SourceBranch: "fix/currency", TargetBranch: "main",
					PipelineStatus: forge.StatusRunning, UpdatedAt: now.Add(-42 * time.Minute),
				},
			},
			Authored: []forge.PullRequest{
				{
					ID: 3, Number: 421, RepoFullName: "acme/billing-api",
					Title: "feat: ClickHouse analytics export and batching", State: "open",
					Author: "alexdev", SourceBranch: "feat/clickhouse-export", TargetBranch: "main",
					PipelineStatus: forge.StatusSuccess, UpdatedAt: now.Add(-1 * time.Hour),
				},
			},
		}, nil)
	}
	a.ForgeLoadRepos = func(_ store.ForgeHost, _, _ string, done func([]forge.Repo, error)) {
		done([]forge.Repo{
			{ID: 100, Name: "billing-api", FullName: "acme/billing-api", DefaultBranch: "main", Language: "Go"},
			{ID: 101, Name: "web-app", FullName: "acme/web-app", DefaultBranch: "main", Language: "TypeScript"},
		}, nil)
	}
	a.ForgeLoadPRs = func(_ store.ForgeHost, repo string, _ forge.PRFilter, done func([]forge.PullRequest, error)) {
		done([]forge.PullRequest{
			{
				ID: 3, Number: 421, RepoFullName: repo,
				Title: "feat: ClickHouse analytics export and batching", State: "open",
				Author: "alexdev", SourceBranch: "feat/clickhouse-export", TargetBranch: "main",
				PipelineStatus: forge.StatusSuccess, UpdatedAt: now.Add(-18 * time.Minute),
			},
			{
				ID: 1, Number: 418, RepoFullName: repo,
				Title: "feat: idempotency keys for stripe webhooks", State: "open",
				Author: "anna-w", SourceBranch: "feat/idempotency", TargetBranch: "main",
				PipelineStatus: forge.StatusSuccess, UpdatedAt: now.Add(-45 * time.Minute),
			},
			{
				ID: 4, Number: 415, RepoFullName: repo,
				Title: "chore: migrate worker queues to Valkey 8", State: "open",
				Author: "sofia-l", SourceBranch: "chore/valkey-8", TargetBranch: "main",
				PipelineStatus: forge.StatusFailed, UpdatedAt: now.Add(-3 * time.Hour),
			},
		}, nil)
	}
	a.ForgeLoadPipelines = func(_ store.ForgeHost, _, _ string, done func([]forge.Pipeline, error)) {
		done([]forge.Pipeline{
			{ID: 98422, IID: 421, Name: "CI / Test & Build", Ref: "feat/clickhouse-export", SHA: "e41a8c9", Status: forge.StatusSuccess},
			{ID: 98415, IID: 415, Name: "CI / Integration", Ref: "chore/valkey-8", SHA: "a3f91c2", Status: forge.StatusFailed},
		}, nil)
	}
	a.ForgeLoadPRDetail = func(_ store.ForgeHost, repo string, num int, done func(forge.PRDetail, error)) {
		done(forge.PRDetail{
			ID:                3,
			Number:            num,
			RepoFullName:      repo,
			Title:             "feat: ClickHouse analytics export and batching",
			Description:       "Streams batched billing events to ClickHouse over HTTP with backpressure and configurable flush intervals.\n\n- Adds `internal/analytics/clickhouse.go` writer\n- Covers retry/backoff and schema migration in unit tests",
			State:             "open",
			Author:            "alexdev",
			SourceBranch:      "feat/clickhouse-export",
			TargetBranch:      "main",
			PipelineStatus:    forge.StatusSuccess,
			Approvals:         2,
			RequiredApprovals: 2,
			Additions:         248,
			Deletions:         31,
			Files: []forge.PRFile{
				{
					Path: "internal/analytics/clickhouse.go", Status: "added", Additions: 184, Deletions: 0,
					Patch: "@@ -0,0 +1,12 @@\n+package analytics\n+\n+func (w *ClickHouseWriter) Flush(ctx context.Context) error {\n+    return w.sendBatch(ctx, w.buf)\n+}",
				},
				{
					Path: "internal/analytics/clickhouse_test.go", Status: "added", Additions: 64, Deletions: 0,
				},
			},
			Comments: []forge.PRComment{
				{ID: 1, Author: "anna-w", Body: "Benchmarked 50k events/s locally, memory stays flat. LGTM!", CreatedAt: now.Add(-12 * time.Minute)},
			},
		}, nil)
	}
}

func TestGenerateV14VideoShots(t *testing.T) {
	dir := os.Getenv("HEARTH_V14_DIR")
	if dir == "" {
		dir = filepath.Join("..", "..", ".local", "promo-v14")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := RegisterFonts(); err != nil {
		t.Fatal(err)
	}
	i18n.SetLocaleFunc(func() string { return "en" })
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })

	cases := []struct {
		file  string
		fwID  string
		name  string
		setup func(req *ops.ScaffoldRequest)
	}{
		{
			file: "starter-laravel-rust",
			fwID: "laravel-rust",
			name: "pulse-api",
		},
		{
			file: "starter-laravel-go",
			fwID: "laravel-go",
			name: "pulse-api",
		},
		{
			file: "starter-laravel-php",
			fwID: "laravel-php",
			name: "pulse-api",
			setup: func(req *ops.ScaffoldRequest) {
				req.StarterKit = "react"
				req.Database = "pgsql"
				req.TestRunner = "pest"
			},
		},
		{
			file: "starter-tanstack",
			fwID: "tanstack-start",
			name: "pulse-web",
		},
		{
			file: "starter-rsbuild",
			fwID: "rsbuild",
			name: "pulse-ui",
		},
		{
			file: "starter-astro",
			fwID: "astro",
			name: "pulse-docs",
		},
		{
			file: "starter-nextjs",
			fwID: "nextjs",
			name: "pulse-app",
		},
	}

	for _, tc := range cases {
		t.Run(tc.file, func(t *testing.T) {
			a := promoApp(time.Unix(1_000_000, 0))
			a.ThemeMode = "dark"
			a.router.Push(projectsPage.path)
			attachPromoScaffoldTools(a)
			a.openCreateProjectDialog()
			a.selectScaffoldFramework(a.createForm, tc.fwID)
			a.createForm.req.Name = tc.name
			a.createForm.req.ParentDir = promoHome + "/dev"
			if tc.setup != nil {
				tc.setup(&a.createForm.req)
				a.createForm.syncSelectLabels()
			}

			tt := ui.NewTesterWith(a.View, 1280, 820, ui.TesterOptions{Dark: true})
			tt.SetScale(2)
			tt.SetLocale("en")
			syncPromoTimes(a, time.Now())
			tt.Frame()
			tt.Advance(time.Second)

			img := tt.Image()
			outPath := filepath.Join(dir, tc.file+".png")
			if err := writePNG(outPath, img); err != nil {
				t.Fatal(err)
			}
			t.Logf("wrote %s (%dx%d)", outPath, img.Bounds().Dx(), img.Bounds().Dy())
		})
	}
}
