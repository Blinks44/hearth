package ui

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"
	_ "modernc.org/sqlite"

	"github.com/Blinks44/hearth/internal/dbview"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/projects"
	"github.com/Blinks44/hearth/internal/store"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/locales"
)

func createUITestSQLiteDB(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "orders.sqlite")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer func() { _ = db.Close() }()

	schema := `
	CREATE TABLE users (
		id INTEGER PRIMARY KEY,
		email TEXT NOT NULL UNIQUE,
		name TEXT NOT NULL
	);
	CREATE TABLE orders (
		id INTEGER PRIMARY KEY,
		user_id INTEGER NOT NULL REFERENCES users(id),
		status TEXT NOT NULL,
		total INTEGER NOT NULL,
		currency TEXT NOT NULL,
		coupon TEXT,
		note TEXT,
		country TEXT,
		city TEXT,
		shipping TEXT,
		gateway TEXT,
		meta TEXT,
		ext_ref TEXT,
		created_at TEXT NOT NULL,
		updated_at TEXT
	);
	CREATE VIEW v_paid_orders AS SELECT id, status, total FROM orders WHERE status = 'paid';

	INSERT INTO users (id, email, name) VALUES
		(1, 'anna@acme.dev', 'Anna'),
		(2, 'mark@north.io', 'Mark');
	INSERT INTO orders (id, user_id, status, total, currency, coupon, note, country, city, shipping, gateway, meta, ext_ref, created_at, updated_at) VALUES
		(10482, 1, 'paid', 12400, 'EUR', 'SPRING20', '', 'DE', 'Berlin', 'express', 'stripe', '{"gateway":"stripe","qty":1}', 'pi_3QX', '2026-12-08 10:42', NULL),
		(10481, 2, 'refunded', 8900, 'USD', NULL, NULL, 'US', 'Austin', 'standard', 'stripe', '{"gateway":"stripe","qty":2}', 'pi_9AB', '2026-12-08 10:19', '2026-12-08 11:00');
	`
	if _, err := db.Exec(schema); err != nil {
		t.Fatalf("init sqlite schema: %v", err)
	}
	return path
}

func wireTestSQLiteViewer(t *testing.T, a *App) (closedCount *int) {
	t.Helper()
	var sess dbview.Session
	var activeID uint64
	closed := 0
	t.Cleanup(func() {
		if sess != nil {
			_ = sess.Close()
		}
	})
	a.OpenDatabaseSession = func(profile store.DatabaseProfile, creds dbview.Credentials, done func(uint64, dbview.ServerOverview, []dbview.SchemaInfo, []dbview.TableInfo, error)) {
		if sess != nil {
			_ = sess.Close()
		}
		ctx := context.Background()
		s, err := dbview.Open(ctx, profile, creds)
		if err != nil {
			done(0, dbview.ServerOverview{}, nil, nil, err)
			return
		}
		sess = s
		activeID++
		ov, _ := s.Overview(ctx)
		var schemas []dbview.SchemaInfo
		var tables []dbview.TableInfo
		if sqlSess, ok := s.(dbview.SQLSession); ok {
			schemas, _ = sqlSess.Schemas(ctx)
			schema := ov.CurrentSchema
			if schema == "" && len(schemas) > 0 {
				schema = schemas[0].Name
			}
			tables, _ = sqlSess.Tables(ctx, schema)
		}
		done(activeID, ov, schemas, tables, nil)
	}
	a.CloseDatabaseSession = func(uint64) {
		if sess != nil {
			_ = sess.Close()
			sess = nil
			closed++
		}
	}
	a.SetDBReadOnly = func(_ uint64, ro bool) {
		if sess != nil {
			sess.SetReadOnly(ro)
		}
	}
	a.LoadDBOverview = func(_ uint64, done func(dbview.ServerOverview, error)) {
		ov, err := sess.Overview(context.Background())
		done(ov, err)
	}
	a.LoadDBTables = func(_ uint64, schema string, done func([]dbview.TableInfo, error)) {
		tbls, err := sess.(dbview.SQLSession).Tables(context.Background(), schema)
		done(tbls, err)
	}
	a.LoadDBStructure = func(_ uint64, schema, table string, done func(dbview.TableStructure, error)) {
		st, err := sess.(dbview.SQLSession).Structure(context.Background(), schema, table)
		done(st, err)
	}
	a.FetchDBPage = func(_ uint64, req dbview.PageRequest, done func(dbview.PageResult, error)) {
		res, err := sess.(dbview.SQLSession).FetchPage(context.Background(), req)
		done(res, err)
	}
	a.ApplyDBStaged = func(_ uint64, plan dbview.StagedPlan, done func(int64, error)) {
		err := sess.(dbview.SQLSession).ApplyStaged(context.Background(), plan)
		done(int64(len(plan.Statements)), err)
	}
	a.RunDBQuery = func(_ uint64, sqlText string, explain bool, done func(dbview.QueryResult, error)) {
		res, err := sess.(dbview.SQLSession).RunQuery(context.Background(), sqlText, explain)
		done(res, err)
	}
	a.BuildDBBackupPlan = func(_ uint64, opts ops.BackupOptions, restore bool, done func(ops.Plan, error)) {
		if restore {
			p, err := ops.RestoreDatabasePlan(opts)
			done(p, err)
			return
		}
		p, err := ops.BackupDatabasePlan(opts)
		done(p, err)
	}
	return &closed
}

func TestDatabasesRootSavedProfilesKubeForwardAndDevServices(t *testing.T) {
	a := NewApp()
	a.Home = home
	a.Shell = &fakeShell{}
	a.BuildPlan = func(build func(sysenv.Env, ops.Terminal) (ops.Plan, error), done func(ops.Plan, error)) {
		done(build(sysenv.Env{"HOME=" + t.TempDir()}, nil))
	}
	a.OpenDatabaseSession = func(store.DatabaseProfile, dbview.Credentials, func(uint64, dbview.ServerOverview, []dbview.SchemaInfo, []dbview.TableInfo, error)) {
	}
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
			SSHHost:    "bastion",
		},
	}
	a.forwards = []*portForward{{
		target: ops.Forward{
			Context:   "prod-eu",
			Namespace: "billing",
			Kind:      "service",
			Name:      "orders-postgres",
			Local:     15432,
			Remote:    5432,
		},
	}}
	a.Snapshot = &inventory.Snapshot{Tools: []inventory.ToolState{
		{Tool: "databases", Databases: &inventory.DatabaseState{
			Servers: []inventory.Database{
				{Kind: "PostgreSQL", Name: "PostgreSQL", Version: "17.2", Source: "brew", Status: "running", Service: "postgresql@17"},
			},
			DevServices: []inventory.DevService{
				{ID: "mailpit", Name: "Mailpit", Description: "SMTP & Email Web UI", Status: "running", Source: "docker", ServicePort: "1025", WebUIPort: "8025"},
			},
		}},
		{Tool: "docker",
			Installations: []inventory.Installation{{Tool: "docker", Path: "/usr/local/bin/docker", OnPath: 1}},
			Docker: &inventory.DockerState{
				Selected: "default",
				Contexts: []inventory.DockerContext{{Name: "default", Endpoint: "unix:///var/run/docker.sock", Local: true, Status: "available"}},
			}},
	}}
	a.Projects = []projects.Project{{
		Dir: home + "/dev/shop",
		SQLiteFiles: []projects.SQLiteFile{
			{Path: home + "/dev/shop/data.sqlite", RelPath: "data.sqlite", Size: 2048},
		},
	}}

	a.router.Push(databasesPage)
	tt := ui.NewTester(a.View, 1280, 820)
	a.NotifyAll()
	tt.Advance(time.Second)

	hasTexts(t, tt,
		locales.DbNewConnection(),
		locales.DbSavedConnections(),
		"Prod Analytics",
		"SSH",
		"TLS",
		"orders-postgres (prod-eu)",
		locales.DbKubeForwardTag(),
		locales.DbDevServicesTitle(),
		"Mailpit",
		"MinIO",
		"Meilisearch",
	)

	// Clicking "+ Connection…" opens the connection modal; switching to prod enables Read-Only.
	if err := tt.Click(locales.DbNewConnection()); err != nil {
		t.Fatalf("click new connection: %v", err)
	}
	tt.Advance(time.Second)
	hasTexts(t, tt, locales.DbConnModalNewTitle(), locales.DbConnParseDSN())
	a.dbConnDlg.dsnInput = "postgresql://alice:s3cr3t@db.example.com:5433/billing?sslmode=require"
	a.NotifyAll()
	tt.Frame()
	if err := tt.Click(locales.DbConnParseDSN()); err != nil {
		t.Fatalf("click parse dsn: %v", err)
	}
	tt.Advance(time.Second)
	if a.dbConnDlg.host != "db.example.com" || a.dbConnDlg.port != "5433" || a.dbConnDlg.dbName != "billing" || a.dbConnDlg.tlsMode != "required" {
		t.Fatalf("parsed dsn mismatch: %+v", a.dbConnDlg)
	}
	a.dbConnDlg.open = false
	a.NotifyAll()
	tt.Frame()

	// Starting MinIO in Docker proposes an ops.Plan (never mutates silently).
	if err := tt.Click(locales.DbDevServiceStartDocker()); err != nil {
		t.Fatalf("click start dev service in docker: %v", err)
	}
	tt.Advance(time.Second)
	if a.op == nil || a.op.started || !strings.Contains(a.op.plan.Title, "MinIO") {
		t.Fatalf("expected MinIO Docker plan, got %+v", a.op)
	}
}

func TestDatabaseViewerSQLiteEndToEnd(t *testing.T) {
	dbPath := createUITestSQLiteDB(t)
	a := NewApp()
	a.Home = home
	a.Snapshot = &inventory.Snapshot{Tools: []inventory.ToolState{
		{Tool: "databases", Databases: &inventory.DatabaseState{}},
	}}
	closed := wireTestSQLiteViewer(t, a)

	a.openSQLiteDatabase(dbPath)
	tt := ui.NewTester(a.View, 1280, 820)
	a.NotifyAll()
	tt.Advance(time.Second)

	if a.router.Path() != dbViewPage {
		t.Fatalf("expected route %q, got %q", dbViewPage, a.router.Path())
	}
	// SQLite auto-opens the first table ("orders") directly as an active tab.
	if len(a.dbView.tabs) != 1 || a.dbView.tabs[0].table != "orders" {
		t.Fatalf("expected auto-opened orders tab, got %+v", a.dbView.tabs)
	}
	tab := a.dbView.tabs[0]
	if tab.page == nil || len(tab.page.Rows) != 2 {
		t.Fatalf("expected 2 rows in orders, got %+v", tab.page)
	}
	hasTexts(t, tt, "orders.sqlite", "orders", "10481", "10482", "paid", "12400")

	// Clicking the table picker in the top breadcrumb header (Y < 56) opens the searchable table/view picker popover.
	hdrPicker, ok := tt.Find("orders")
	if !ok || hdrPicker.Y >= 56 {
		t.Fatalf("expected active table picker 'orders' in top breadcrumb header (Y < 56), ok=%v rect=%+v", ok, hdrPicker)
	}
	tt.ClickAt(ui.Point{X: hdrPicker.X + hdrPicker.W/2, Y: hdrPicker.Y + hdrPicker.H/2})
	tt.Frame()
	if !a.dbView.quickJumpOpen {
		t.Fatal("expected Tables breadcrumb picker popover to open")
	}
	hasTexts(t, tt, locales.DbQuickJumpPlaceholder(), "orders", "users", "v_paid_orders", locales.DbViewsOnly())
	a.dbView.quickJumpOpen = false
	a.NotifyAll()
	tt.Frame()

	// Structure subview hides data-only controls and shows Copy DDL + Columns card.
	tab.subView = 1
	a.NotifyAll()
	tt.Frame()
	hasTexts(t, tt, locales.DbStructureColumns(), locales.DbStructureCopyDDL())
	if _, found := tt.Find(locales.DbFilterBtn()); found {
		t.Fatal("expected Filter button to be hidden in Structure subview")
	}
	if _, found := tt.Find(locales.DbInsertRow()); found {
		t.Fatal("expected Insert row button to be hidden in Structure subview")
	}
	tab.subView = 0
	a.NotifyAll()
	tt.Frame()

	// Open Row Inspector on row 1 (id=10482) and edit status -> review Staged SQL -> Apply.
	tab.selectedRow = 1
	tab.inspectorOpen = true
	a.NotifyAll()
	tt.Frame()
	hasTexts(t, tt, locales.DbInspectorTitle("10482"), "SPRING20")

	// Narrow window renders inspector as an overlay without crashing.
	tt.Resize(1000, 680)
	tt.Frame()
	hasTexts(t, tt, locales.DbInspectorTitle("10482"))
	tt.Resize(1280, 820)
	tt.Frame()

	// Stage a change via applyInspectorChange and apply through Staged SQL review modal.
	a.applyInspectorChange(tab, "status", "shipped")
	tt.Frame()
	if tab.stagedCount() == 0 {
		t.Fatal("expected staged edit after inspector change")
	}
	hasTexts(t, tt, locales.DbStagedReview())
	if err := tt.Click(locales.DbStagedReview()); err != nil {
		t.Fatalf("click review SQL: %v", err)
	}
	tt.Frame()
	if !a.dbView.stagedDlgOpen || !strings.Contains(a.dbView.stagedDlgPlan.SQLPreview, "UPDATE") {
		t.Fatalf("expected staged SQL preview dialog, open=%v sql=%q", a.dbView.stagedDlgOpen, a.dbView.stagedDlgPlan.SQLPreview)
	}
	if err := tt.Click(locales.DbStagedApplyBtn()); err != nil {
		t.Fatalf("click apply staged SQL: %v", err)
	}
	tt.Frame()

	// Verify the update persisted to SQLite and reloaded in the grid.
	if tab.stagedCount() != 0 {
		t.Fatal("expected staged edits to clear after apply")
	}
	hasTexts(t, tt, "shipped")

	// View without PRIMARY KEY disables inline editing.
	a.openTableTab("main", "v_paid_orders", nil)
	tt.Frame()
	viewTab := a.dbView.tabs[len(a.dbView.tabs)-1]
	if viewTab.structure == nil || viewTab.structure.CanInlineEdit() {
		t.Fatalf("view should not allow inline editing: %+v", viewTab.structure)
	}

	// Open SQL Runner tab, run SELECT, verify Read-Only blocks UPDATE, and destructive DELETE prompts confirmation.
	a.openNewSQLTab("")
	sqlTab := a.dbView.tabs[len(a.dbView.tabs)-1]
	sqlTab.setSQLText("SELECT id, status FROM orders ORDER BY id DESC")
	a.triggerSQLRun(sqlTab, false)
	tt.Frame()
	if sqlTab.sqlResult == nil || len(sqlTab.sqlResult.Rows) != 2 {
		t.Fatalf("expected 2 rows from SQL runner, got %+v err=%q", sqlTab.sqlResult, sqlTab.sqlErr)
	}

	// Read-only mode blocks mutations.
	a.dbView.readOnly = true
	sqlTab.setSQLText("UPDATE orders SET status = 'cancelled' WHERE id = 10482")
	a.triggerSQLRun(sqlTab, false)
	a.NotifyAll()
	tt.Frame()
	if sqlTab.sqlErr != locales.DbSQLReadOnlyBlocked() {
		t.Fatalf("expected read-only block error, got %q", sqlTab.sqlErr)
	}

	// Disabling read-only: destructive DELETE without WHERE opens confirmation dialog instead of executing immediately.
	a.dbView.readOnly = false
	sqlTab.setSQLText("DELETE FROM orders")
	a.triggerSQLRun(sqlTab, false)
	a.NotifyAll()
	tt.Frame()
	if !a.dbView.sqlConfirmOpen {
		t.Fatal("expected destructive SQL confirmation dialog for DELETE without WHERE")
	}
	a.dbView.sqlConfirmOpen = false

	// Backup dialog builds a confirmed ops.Plan via a.Propose.
	a.openBackupDialog(a.dbView.profile, "orders.sqlite")
	a.NotifyAll()
	tt.Frame()
	hasTexts(t, tt, locales.DbBackupModalTitle())
	if err := tt.Click(locales.DbBackupReviewPlan()); err != nil {
		t.Fatalf("click backup review plan: %v", err)
	}
	tt.Frame()
	if a.op == nil || a.op.started {
		t.Fatalf("expected unstarted backup plan preview, got %+v", a.op)
	}
	a.op = nil

	// Leaving /tools/databases/view closes the active DB session.
	a.router.Push(databasesPage)
	a.NotifyAll()
	tt.Frame()
	if *closed != 1 {
		t.Fatalf("expected DB session to close on route leave, closed=%d", *closed)
	}
}

func TestDatabaseViewerRedisBrowser(t *testing.T) {
	a := NewApp()
	a.Home = home
	a.OpenDatabaseSession = func(profile store.DatabaseProfile, _ dbview.Credentials, done func(uint64, dbview.ServerOverview, []dbview.SchemaInfo, []dbview.TableInfo, error)) {
		done(42, dbview.ServerOverview{
			Engine:          dbview.EngineRedis,
			Version:         "7.4.1",
			CurrentDatabase: "db0",
			TotalKeys:       2,
		}, nil, nil, nil)
	}
	a.ScanRedisKeys = func(_ uint64, _ string, _ uint64, _ int64, done func([]dbview.RedisKey, uint64, error)) {
		done([]dbview.RedisKey{
			{Key: "session:42", Type: "string", HasTTL: true, TTL: 5 * time.Minute},
			{Key: "user:1:prefs", Type: "hash"},
		}, 0, nil)
	}
	a.InspectRedisKey = func(_ uint64, key string, done func(dbview.RedisValue, error)) {
		done(dbview.RedisValue{
			Key:       key,
			Type:      "string",
			HasTTL:    true,
			TTL:       5 * time.Minute,
			StringVal: `{"user":"anna"}`,
		}, nil)
	}
	a.RunRedisCommand = func(_ uint64, args []string, done func(string, time.Duration, error)) {
		done("PONG", time.Millisecond, nil)
	}

	a.openDatabaseProfile(store.DatabaseProfile{
		ID:     "local-redis",
		Name:   "Local Redis",
		Engine: "redis",
		Host:   "127.0.0.1",
		Port:   6379,
		Env:    "local",
	}, dbview.Credentials{})

	tt := ui.NewTester(a.View, 1280, 820)
	tt.Frame()
	hasTexts(t, tt, "Local Redis", "session:42", "user:1:prefs")

	a.inspectRedisKey("session:42")
	tt.Frame()
	if a.dbView.redis.inspectVal == nil || !strings.Contains(a.dbView.redis.editStr, `"anna"`) {
		t.Fatalf("expected inspected JSON value in editStr, got %q", a.dbView.redis.editStr)
	}
	hasTexts(t, tt, locales.DbRedisSaveValue())

	// Switch to Console and run PING.
	a.dbView.activeTab = dbFixedConsole
	a.dbView.redis.consoleInput = "PING"
	a.runRedisConsoleCommand()
	a.NotifyAll()
	tt.Frame()
	hasTexts(t, tt, "PONG")
}

func TestDatabaseViewerPostgresOverviewAndLayout(t *testing.T) {
	a := NewApp()
	a.Home = home
	a.OpenDatabaseSession = func(profile store.DatabaseProfile, _ dbview.Credentials, done func(uint64, dbview.ServerOverview, []dbview.SchemaInfo, []dbview.TableInfo, error)) {
		done(7, dbview.ServerOverview{
			Engine:            dbview.EnginePostgres,
			Version:           "17.11",
			CurrentDatabase:   "hearth_demo",
			CurrentSchema:     "public",
			ActiveConnections: 2,
			MaxConnections:    100,
			Databases: []dbview.DatabaseInfo{
				{Name: "postgres", SizeBytes: 8 * 1024 * 1024},
				{Name: "hearth_demo", SizeBytes: 16 * 1024 * 1024},
			},
			Connections: []dbview.ActiveConnection{
				{PID: "1234", User: "admin", Database: "hearth_demo", State: "active", Query: "SELECT 1"},
			},
		}, []dbview.SchemaInfo{{Name: "public", TableCount: 1}}, []dbview.TableInfo{{Schema: "public", Name: "customers", Kind: "table", RowEstimate: 3}}, nil)
	}
	a.LoadDBStructure = func(_ uint64, schema, table string, done func(dbview.TableStructure, error)) {
		cols := make([]dbview.ColumnInfo, 0, 14)
		for i := range 14 {
			cols = append(cols, dbview.ColumnInfo{
				Name:       fmt.Sprintf("col_%02d", i+1),
				Type:       "TEXT",
				PrimaryKey: i == 0,
			})
		}
		done(dbview.TableStructure{
			Schema:     schema,
			Table:      table,
			RowKeyKind: dbview.RowKeyPK,
			RowKeyCols: []string{"col_01"},
			Columns:    cols,
			DDL:        "CREATE TABLE customers (col_01 TEXT PRIMARY KEY);",
		}, nil)
	}

	a.FetchDBPage = func(_ uint64, _ dbview.PageRequest, done func(dbview.PageResult, error)) {
		done(dbview.PageResult{
			Columns:    []dbview.ColumnInfo{{Name: "col_01", Type: "TEXT", PrimaryKey: true}},
			Rows:       [][]dbview.CellValue{{{Text: "row-1"}}},
			RowKeyKind: dbview.RowKeyPK,
			RowKeyCols: []string{"col_01"},
		}, nil)
	}

	a.openDatabaseProfile(store.DatabaseProfile{
		ID:      "pg-local",
		Name:    "PostgreSQL 17.11",
		Engine:  "postgres",
		Host:    "127.0.0.1",
		Port:    5432,
		User:    "admin",
		DBName:  "hearth_demo",
		TLSMode: "prefer",
		Env:     "local",
	}, dbview.Credentials{})

	// Because DBName is specified and tables exist, the viewer opens directly on the first table tab ("customers").
	tt := ui.NewTester(a.View, 1280, 820)
	tt.Frame()
	if len(a.dbView.tabs) != 1 || a.dbView.activeTab != a.dbView.tabs[0].id || a.dbView.tabs[0].table != "customers" {
		t.Fatalf("expected profile with DBName to auto-open customers tab, active=%q tabs=%+v", a.dbView.activeTab, a.dbView.tabs)
	}
	hasTexts(t, tt, "PostgreSQL 17.11", "customers", "row-1")
	r, ok := tt.Find("row-1")
	if !ok {
		t.Fatal("expected row-1 in auto-opened customers Data Grid")
	}
	if r.Y < 100 {
		t.Fatalf("expected data grid below top bar & tab strip (Y >= 100), got Y=%.1f", r.Y)
	}
	// With zero views, opening the Tables picker keeps the All/Tables/Views filter bar hidden.
	a.dbView.quickJumpOpen = true
	a.NotifyAll()
	tt.Frame()
	if _, found := tt.Find(locales.DbViewsOnly()); found {
		t.Fatal("expected Views filter pill to stay hidden when viewCount == 0")
	}
	a.dbView.quickJumpOpen = false
	a.NotifyAll()
	tt.Frame()

	// Overview tab must render without panicking (regression for nil end callback in listRow).
	a.dbView.activeTab = dbFixedOverview
	a.NotifyAll()
	tt.Frame()
	hasTexts(t, tt, "PostgreSQL 17.11", "hearth_demo", "SELECT 1")

	// Switching database from Overview auto-opens the new database's first table tab (or Overview when empty).
	a.SwitchDatabase = func(_ uint64, dbName string, done func(dbview.ServerOverview, []dbview.SchemaInfo, []dbview.TableInfo, error)) {
		done(dbview.ServerOverview{
			Engine:          dbview.EnginePostgres,
			Version:         "17.11",
			CurrentDatabase: dbName,
			CurrentSchema:   "public",
		}, []dbview.SchemaInfo{{Name: "public", TableCount: 1}}, []dbview.TableInfo{{Schema: "public", Name: "settings", Kind: "table"}}, nil)
	}
	a.switchActiveDatabase("postgres")
	a.NotifyAll()
	tt.Frame()
	if len(a.dbView.tabs) != 1 || a.dbView.tabs[0].table != "settings" || a.dbView.activeTab != a.dbView.tabs[0].id {
		t.Fatalf("expected switchActiveDatabase to auto-open settings tab, active=%q tabs=%+v", a.dbView.activeTab, a.dbView.tabs)
	}
}

func TestDatabaseViewerRegressionFixes(t *testing.T) {
	dbPath := createUITestSQLiteDB(t)

	// 1. All columns visible by default (no silent hiding after column 10).
	a := NewApp()
	a.Home = home
	wireTestSQLiteViewer(t, a)
	a.openSQLiteDatabase(dbPath)
	tt := ui.NewTester(a.View, 1280, 820)
	a.NotifyAll()
	tt.Frame()
	tab := a.dbView.tabs[0]
	if len(tab.hiddenCols) != 0 {
		t.Fatalf("expected all columns visible by default, hiddenCols=%v", tab.hiddenCols)
	}
	if tab.structure == nil || len(tab.structure.Columns) < 12 {
		t.Fatalf("expected >=12 columns in orders, got %+v", tab.structure)
	}
	hasTexts(t, tt, locales.DbColumnsBtn(len(tab.structure.Columns), len(tab.structure.Columns)))

	// 2. Returning to /tools/databases/view with an empty session reconnects a saved profile
	// instead of rendering a blank viewer; unknown IDs redirect cleanly back to /tools/databases.
	a2 := NewApp()
	a2.Home = home
	reconnected := ""
	a2.DatabaseProfiles = []store.DatabaseProfile{{
		ID:       "staging-planeta",
		Name:     "Planeta",
		Engine:   "mariadb",
		Host:     "db.staging.local",
		Port:     3306,
		DBName:   "planeta_test",
		Env:      "staging",
		ReadOnly: false,
	}}
	a2.OpenDatabaseSession = func(profile store.DatabaseProfile, _ dbview.Credentials, done func(uint64, dbview.ServerOverview, []dbview.SchemaInfo, []dbview.TableInfo, error)) {
		reconnected = profile.ID
		done(99, dbview.ServerOverview{
			Engine:          dbview.EngineMariaDB,
			Version:         "10.5.18-MariaDB",
			CurrentDatabase: profile.DBName,
		}, nil, []dbview.TableInfo{{Name: "users", Kind: "table"}}, nil)
	}
	a2.router.Push(dbViewPage + "?id=staging-planeta")
	tt2 := ui.NewTester(a2.View, 1280, 820)
	a2.NotifyAll()
	tt2.Frame()
	if reconnected != "staging-planeta" {
		t.Fatalf("expected auto-reconnect for staging-planeta, got %q", reconnected)
	}
	if a2.dbView.readOnly {
		t.Fatal("expected staging profile with ReadOnly=false to open writable")
	}
	if len(a2.dbView.tabs) != 1 || a2.dbView.tabs[0].table != "users" || a2.dbView.activeTab != a2.dbView.tabs[0].id {
		t.Fatalf("expected profile with DBName to auto-open users tab, active=%q tabs=%+v", a2.dbView.activeTab, a2.dbView.tabs)
	}

	// Unknown profile ID with empty session redirects back to /tools/databases.
	a3 := NewApp()
	a3.Home = home
	a3.router.Push(dbViewPage + "?id=missing-profile")
	tt3 := ui.NewTester(a3.View, 1280, 820)
	a3.NotifyAll()
	tt3.Frame()
	if a3.router.Path() != databasesPage {
		t.Fatalf("expected redirect to %q for missing session, got %q", databasesPage, a3.router.Path())
	}

	// 3. Prod profile defaults to Read-Only, and Row Inspector shows 1-click Unlock Write.
	a4 := NewApp()
	a4.Home = home
	wireTestSQLiteViewer(t, a4)
	a4.openDatabaseProfile(store.DatabaseProfile{
		ID:       "prod-orders",
		Name:     "Prod Orders",
		Engine:   "sqlite",
		File:     dbPath,
		Env:      "prod",
		ReadOnly: false,
	}, dbview.Credentials{})
	tt4 := ui.NewTester(a4.View, 1280, 820)
	a4.NotifyAll()
	tt4.Frame()
	if !a4.dbView.readOnly {
		t.Fatal("expected prod profile to default to read-only")
	}
	prodTab := a4.dbView.tabs[0]
	prodTab.selectedRow = 0
	prodTab.inspectorOpen = true
	tt4.Frame()
	hasTexts(t, tt4, locales.DbUnlockWrite())
	if err := tt4.Click(locales.DbUnlockWrite()); err != nil {
		t.Fatalf("click unlock write: %v", err)
	}
	tt4.Frame()
	if a4.dbView.readOnly {
		t.Fatal("expected clicking Unlock write to disable read-only for the session")
	}
}

func TestDatabaseViewerVisualPolishInvariants(t *testing.T) {
	dbPath := createUITestSQLiteDB(t)
	a := NewApp()
	a.Home = home
	wireTestSQLiteViewer(t, a)
	a.openSQLiteDatabase(dbPath)

	tt := ui.NewTester(a.View, 1280, 820)
	a.NotifyAll()
	tt.Frame()

	// 1. K8s-style Table Picker lives in the top breadcrumb header (Y < 56) and opens searchable popover cleanly below it.
	settingsSaved := 0
	a.OnSettings = func() { settingsSaved++ }
	a.dbView.activeTab = dbFixedOverview
	a.NotifyAll()
	tt.Frame()
	tblLabel := fmt.Sprintf("%s (%d)", locales.DbTabTables(), len(a.dbView.tables))
	hdrRect, ok := tt.Find(tblLabel)
	if !ok || hdrRect.Y >= 56 {
		t.Fatalf("expected Tables breadcrumb picker %q in top header (Y < 56), ok=%v rect=%+v", tblLabel, ok, hdrRect)
	}
	if err := tt.Click(tblLabel); err != nil {
		t.Fatalf("click header tables picker: %v", err)
	}
	tt.Frame()
	searchRect, ok := tt.Find(locales.DbQuickJumpPlaceholder())
	if !ok {
		t.Fatal("expected search field inside Tables picker popover")
	}
	if searchRect.Y <= hdrRect.Y+hdrRect.H {
		t.Fatalf("expected Tables picker popover below header: hdrBottom=%.1f searchY=%.1f", hdrRect.Y+hdrRect.H, searchRect.Y)
	}
	hasTexts(t, tt, locales.KubeKindHintMove(), locales.KubeKindHintOpen(), locales.KubeKindHintPin())

	// Pin "users" via its star button, verify persistence + Pinned group + 1-click pinned chip without duplicating open tab.
	if err := tt.Click(locales.DbPinTable("users")); err != nil {
		t.Fatalf("click pin star for users: %v", err)
	}
	tt.Frame()
	if settingsSaved == 0 {
		t.Fatal("expected pinning a table to trigger OnSettings persistence")
	}
	if !a.isDBTablePinned("main", "users") {
		t.Fatalf("expected users to be pinned in DBPinnedTables, got %+v", a.DBPinnedTables)
	}
	hasTexts(t, tt, strings.ToUpper(locales.DbTablesPinnedGroup()))

	// Close popover: pinned chip for "users" appears in tab strip and opens it without creating a duplicate chip.
	a.dbView.quickJumpOpen = false
	a.NotifyAll()
	tt.Frame()
	if err := tt.Click("users"); err != nil {
		t.Fatalf("click pinned users chip: %v", err)
	}
	tt.Frame()
	if cur := a.activeDBTab(); cur == nil || cur.table != "users" {
		t.Fatalf("expected clicking pinned users chip to activate users tab, got %+v", cur)
	}
	// Verify footer shows "Rows:" label and clean numeric limit "100" (not "Limit 100").
	hasTexts(t, tt, locales.DbRowsPerPage(), "100")

	// Unpinning "users" removes it from DBPinnedTables.
	a.toggleDBTablePin("main", "users")
	tt.Frame()
	if a.isDBTablePinned("main", "users") {
		t.Fatalf("expected users to be unpinned, got %+v", a.DBPinnedTables)
	}

	a.dbView.activeTab = a.dbView.tabs[0].id
	a.NotifyAll()
	tt.Frame()

	// 2. Data Grid: CellSelect, row selection, and sort signals are wired on the active tab.
	tab := a.dbView.tabs[0]
	if tab.rowSel == nil || tab.tableCells == nil || tab.tableSortSig == nil {
		t.Fatalf("expected Data Grid signals wired (rowSel=%v, tableCells=%v, tableSortSig=%v)", tab.rowSel != nil, tab.tableCells != nil, tab.tableSortSig != nil)
	}

	// 3. Row Inspector: staging an edit must NOT change the Y position of subsequent fields (zero height jump).
	tab.selectRow(0)
	tab.inspectorOpen = true
	tt.Advance(time.Second)

	beforeTotal, ok := tt.Find("total")
	if !ok {
		t.Fatal("expected 'total' field in Row Inspector")
	}
	a.applyInspectorChange(tab, "status", "processing")
	tt.Advance(time.Second)

	afterTotal, ok := tt.Find("total")
	if !ok {
		t.Fatal("expected 'total' field in Row Inspector after staging edit")
	}
	if beforeTotal.Y != afterTotal.Y {
		t.Fatalf("staging edit shifted subsequent field Y from %.1f to %.1f", beforeTotal.Y, afterTotal.Y)
	}

	// 4. Narrow window (1000x680) keeps Row Inspector inline (narrower 320px width, no overlay backdrop).
	tt.Resize(1000, 680)
	tt.Advance(time.Second)
	hasTexts(t, tt, locales.DbInspectorTitle("10481"), "total")
	cellRect, ok := tt.Find("10481")
	if !ok {
		t.Fatal("expected grid cell '10481' in narrow window")
	}
	inspTitleRect, ok := tt.Find(locales.DbInspectorTitle("10481"))
	if !ok {
		t.Fatal("expected inspector title in narrow window")
	}
	if inspTitleRect.X <= cellRect.X+cellRect.W || inspTitleRect.X < 640 {
		t.Fatalf("expected compact inline inspector to sit beside grid on right side (cell=%+v insp=%+v)", cellRect, inspTitleRect)
	}

	// 5. Russian ICU pluralization across 1 / 2-4 / 5+ / 21 forms.
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	i18n.SetLocaleFunc(func() string { return "ru" })
	if got := locales.DbInspectorColsCount(1); got != "1 колонка" {
		t.Fatalf("DbInspectorColsCount(1) = %q, want %q", got, "1 колонка")
	}
	if got := locales.DbInspectorColsCount(4); got != "4 колонки" {
		t.Fatalf("DbInspectorColsCount(4) = %q, want %q", got, "4 колонки")
	}
	if got := locales.DbInspectorColsCount(5); got != "5 колонок" {
		t.Fatalf("DbInspectorColsCount(5) = %q, want %q", got, "5 колонок")
	}
	if got := locales.DbInspectorColsCount(21); got != "21 колонка" {
		t.Fatalf("DbInspectorColsCount(21) = %q, want %q", got, "21 колонка")
	}
	if got := locales.DbFooterExact(4); got != "4 строки" {
		t.Fatalf("DbFooterExact(4) = %q, want %q", got, "4 строки")
	}
	if got := locales.DbStagedBar(2); got != "2 изменения в черновике" {
		t.Fatalf("DbStagedBar(2) = %q, want %q", got, "2 изменения в черновике")
	}
}

func TestDatabaseViewerPowerFeatures(t *testing.T) {
	dbPath := createUITestSQLiteDB(t)
	a := NewApp()
	a.Home = home
	wireTestSQLiteViewer(t, a)
	var savedSettings int
	a.OnSettings = func() { savedSettings++ }
	a.openSQLiteDatabase(dbPath)

	tt := ui.NewTester(a.View, 1280, 820)
	a.NotifyAll()
	tt.Frame()
	tab := a.dbView.tabs[0]

	// 1. Duplicate row prefills non-PK columns (including staged edits) and skips auto-increment integer PK.
	a.stageCellEdit(tab, 0, "status", dbview.CellValue{Text: "shipped"})
	a.duplicateRowIntoInspector(tab, 0)
	tt.Frame()
	if !tab.inspectorOpen || !tab.inspectorNewRow {
		t.Fatal("expected duplicate row to open new-row inspector")
	}
	if _, hasPK := tab.newRowValues["id"]; hasPK {
		t.Fatalf("expected auto-increment integer PK 'id' to be skipped on duplicate, got %+v", tab.newRowValues)
	}
	if got := tab.newRowValues["status"].Text; got != "shipped" {
		t.Fatalf("expected duplicated status to include staged edit 'shipped', got %q", got)
	}
	if got := tab.newRowValues["total"].Text; got != "8900" {
		t.Fatalf("expected duplicated total '8900', got %q", got)
	}

	// 2. formatTableCellCopy builds TSV for selected rows/columns and single cell values.
	sel := ui.NewSet[int]()
	sel.Add(0)
	sel.Add(1)
	gotSingle, ok := formatTableCellCopy(nil, "status", sel, 0, []string{"id", "status", "total"}, 2, func(r, colPos int) string {
		return fmt.Sprintf("r%dc%d", r, colPos)
	})
	if !ok || gotSingle != "r0c1\nr1c1" {
		t.Fatalf("formatTableCellCopy multi-row cursor = (%q, %v), want (%q, true)", gotSingle, ok, "r0c1\nr1c1")
	}

	// 3. JSON Format & Minify in expand dialog + invalid JSON error.
	a.dbExpandDlg = dbExpandDialogState{
		open:     true,
		tabID:    tab.id,
		colName:  "payload",
		value:    `{"b":2,"a":1}`,
		editable: true,
		isJSON:   true,
	}
	a.NotifyAll()
	tt.Frame()
	if err := tt.Click(locales.DbJSONFormat()); err != nil {
		t.Fatalf("click format JSON: %v", err)
	}
	tt.Frame()
	if !strings.Contains(a.dbExpandDlg.value, "\n  \"b\": 2") {
		t.Fatalf("expected pretty-printed JSON preserving key order, got %q", a.dbExpandDlg.value)
	}
	if err := tt.Click(locales.DbJSONMinify()); err != nil {
		t.Fatalf("click minify JSON: %v", err)
	}
	tt.Frame()
	if a.dbExpandDlg.value != `{"b":2,"a":1}` {
		t.Fatalf("expected minified JSON, got %q", a.dbExpandDlg.value)
	}
	a.dbExpandDlg.value = `{broken`
	a.NotifyAll()
	tt.Frame()
	if err := tt.Click(locales.DbJSONFormat()); err != nil {
		t.Fatalf("click format invalid JSON: %v", err)
	}
	tt.Frame()
	if a.dbExpandDlg.jsonErr == "" {
		t.Fatal("expected invalid JSON error to be populated")
	}
	a.dbExpandDlg.open = false
	a.NotifyAll()
	tt.Frame()

	// 4. SQL Editor: Run selection runs ONLY the highlighted query and persists deduplicated SQL history.
	a.openNewSQLTab("SELECT 1 AS first_q;\nSELECT id FROM orders WHERE id = 10482;")
	sqlTab := a.dbView.tabs[len(a.dbView.tabs)-1]
	tt.Frame()
	ed := sqlTab.ensureSQLEditor()
	full := ed.Buffer.String()
	start := strings.Index(full, "SELECT id")
	ed.Select(start, len(full))
	tt.Frame()
	if got := strings.TrimSpace(ed.SelectedText()); got != "SELECT id FROM orders WHERE id = 10482;" {
		t.Fatalf("unexpected selected text: %q", got)
	}
	a.triggerSQLRun(sqlTab, false)
	tt.Frame()
	if sqlTab.sqlResult == nil || len(sqlTab.sqlResult.Rows) != 1 || sqlTab.sqlResult.Rows[0][0].Text != "10482" {
		t.Fatalf("expected Run selection to execute only second query, got %+v err=%q", sqlTab.sqlResult, sqlTab.sqlErr)
	}
	hist := a.dbSQLHistory()
	if len(hist) != 1 || hist[0] != "SELECT id FROM orders WHERE id = 10482;" {
		t.Fatalf("expected persistent SQL history with 1 entry, got %v", hist)
	}
	if savedSettings == 0 {
		t.Fatal("expected OnSettings to be triggered when pushing SQL history")
	}
	a.clearDBSQLHistory()
	if len(a.dbSQLHistory()) != 0 {
		t.Fatalf("expected cleared SQL history, got %v", a.dbSQLHistory())
	}

	// 5. Middle-click closes a dynamic tab chip.
	a.openNewSQLTab("SELECT 2;")
	tt.Frame()
	sql2Title := a.dbView.tabs[len(a.dbView.tabs)-1].title
	tabsBeforeMid := len(a.dbView.tabs)
	midRect, ok := tt.Find(sql2Title)
	if !ok {
		t.Fatalf("expected second SQL tab chip %q", sql2Title)
	}
	tt.PressButton(ui.Point{X: midRect.X + midRect.W/2, Y: midRect.Y + midRect.H/2}, 2, 1)
	tt.ReleaseButton(ui.Point{X: midRect.X + midRect.W/2, Y: midRect.Y + midRect.H/2}, 2)
	tt.Frame()
	if len(a.dbView.tabs) != tabsBeforeMid-1 {
		t.Fatalf("expected middle-click to close tab %q (%d -> %d), got %d", sql2Title, tabsBeforeMid, tabsBeforeMid-1, len(a.dbView.tabs))
	}

	// 6. Cmd+W closes the active dynamic SQL tab, returning focus to the orders tab; Cmd+F opens filter popover.
	tabsBefore := len(a.dbView.tabs)
	tt.Key(ui.Cmd, ui.KeyW)
	tt.Frame()
	if len(a.dbView.tabs) != tabsBefore-1 {
		t.Fatalf("expected Cmd+W to close active tab (%d -> %d), got %d", tabsBefore, tabsBefore-1, len(a.dbView.tabs))
	}
	if a.dbView.activeTab != tab.id {
		t.Fatalf("expected orders tab to become active after closing SQL tab, got %q", a.dbView.activeTab)
	}
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Frame()
	if !tab.filterOpen {
		t.Fatal("expected Cmd+F to open filter popover on active table tab")
	}
}

func TestDatabaseViewerCloseNonLastTabAndFilterRuleNoPanic(t *testing.T) {
	dbPath := createUITestSQLiteDB(t)
	a := NewApp()
	a.Home = home
	wireTestSQLiteViewer(t, a)
	a.openSQLiteDatabase(dbPath)
	a.openTableTab("main", "users", nil)
	a.openNewSQLTab("SELECT 1;")

	tt := ui.NewTester(a.View, 1280, 820)
	a.NotifyAll()
	tt.Frame()
	if len(a.dbView.tabs) != 3 {
		t.Fatalf("expected 3 open tabs, got %d", len(a.dbView.tabs))
	}

	// Middle-click the FIRST (non-last) tab: previously panicked when slices.Delete
	// zeroed the tail slot of s.tabs mid-loop.
	firstTab := a.dbView.tabs[0]
	firstRect, ok := tt.Find(firstTab.title)
	if !ok {
		t.Fatalf("expected first tab chip %q", firstTab.title)
	}
	tt.PressButton(ui.Point{X: firstRect.X + firstRect.W/2, Y: firstRect.Y + firstRect.H/2}, 2, 1)
	tt.ReleaseButton(ui.Point{X: firstRect.X + firstRect.W/2, Y: firstRect.Y + firstRect.H/2}, 2)
	tt.Frame()
	if len(a.dbView.tabs) != 2 {
		t.Fatalf("expected 2 tabs after middle-clicking first tab, got %d", len(a.dbView.tabs))
	}

	// Click the close ("x") button on the now-first (still non-last) tab in the tab strip.
	var targetClose ui.Rect
	for _, info := range tt.AccessAll() {
		if info.Name != locales.OpClose() || info.Bounds.W == 0 {
			continue
		}
		if targetClose.W == 0 || info.Bounds.Y < targetClose.Y-4 || (info.Bounds.Y <= targetClose.Y+4 && info.Bounds.X < targetClose.X) {
			targetClose = info.Bounds
		}
	}
	if targetClose.W == 0 {
		t.Fatal("expected close button in DB tab strip")
	}
	tt.ClickAt(ui.Point{X: targetClose.X + targetClose.W/2, Y: targetClose.Y + targetClose.H/2})
	tt.Frame()
	if len(a.dbView.tabs) != 1 {
		t.Fatalf("expected 1 tab after clicking close on non-last tab, got %d", len(a.dbView.tabs))
	}

	// Also verify removing the first (non-last) filter rule in dbFilterPopover does not panic.
	a.openTableTab("main", "orders", nil)
	tblTab := a.activeDBTab()
	tblTab.filterOpen = true
	tblTab.filterMode = 0
	tblTab.filterDrafts = []dbFilterDraft{
		{column: "status", op: "=", value: "paid"},
		{column: "total", op: ">", value: "100"},
	}
	a.NotifyAll()
	tt.Frame()
	// Find the first remove button inside the filter popover (below the tab bar, y > 100).
	var firstRuleRm ui.Rect
	for _, info := range tt.AccessAll() {
		if info.Name != locales.OpClose() {
			continue
		}
		if info.Bounds.Y > 100 {
			firstRuleRm = info.Bounds
			break
		}
	}
	if firstRuleRm.W == 0 {
		t.Fatal("expected remove button for first filter draft rule")
	}
	tt.ClickAt(ui.Point{X: firstRuleRm.X + firstRuleRm.W/2, Y: firstRuleRm.Y + firstRuleRm.H/2})
	tt.Frame()
	if len(tblTab.filterDrafts) != 1 || tblTab.filterDrafts[0].column != "total" {
		t.Fatalf("expected only second filter rule to remain, got %+v", tblTab.filterDrafts)
	}
}

func TestDatabaseViewerSQLTabCloseByXButtonAndInspectorSpacing(t *testing.T) {
	dbPath := createUITestSQLiteDB(t)
	a := NewApp()
	a.Home = home
	wireTestSQLiteViewer(t, a)
	a.openSQLiteDatabase(dbPath)
	a.openNewSQLTab("SELECT 1;")

	tt := ui.NewTester(a.View, 1280, 820)
	a.NotifyAll()
	tt.Frame()

	sqlTitle := "query-1.sql"
	if a.activeDBTab() == nil || a.activeDBTab().kind != dbTabSQL || a.activeDBTab().title != sqlTitle {
		t.Fatalf("expected active SQL tab %q, got %+v", sqlTitle, a.activeDBTab())
	}

	clickTabCloseFor := func(title string) {
		t.Helper()
		tabRect, ok := tt.Find(title)
		if !ok {
			t.Fatalf("tab chip %q not found", title)
		}
		var closeRect ui.Rect
		for _, info := range tt.AccessAll() {
			if info.Name != locales.OpClose() || info.Bounds.W == 0 {
				continue
			}
			// Same tab strip row, immediately to the right of the tab label button.
			dy := info.Bounds.Y - tabRect.Y
			if dy < -8 || dy > 8 {
				continue
			}
			if info.Bounds.X >= tabRect.X+tabRect.W-4 && info.Bounds.X <= tabRect.X+tabRect.W+20 {
				closeRect = info.Bounds
				break
			}
		}
		if closeRect.W == 0 {
			t.Fatalf("close X button for tab %q not found (tabRect=%+v)", title, tabRect)
		}
		tt.ClickAt(ui.Point{X: closeRect.X + closeRect.W/2, Y: closeRect.Y + closeRect.H/2})
		tt.Frame()
	}

	// 1. Closing active query-1.sql while a table tab is open removes only query-1.sql.
	clickTabCloseFor(sqlTitle)
	if len(a.dbView.tabs) != 1 || a.dbView.tabs[0].kind != dbTabTable {
		t.Fatalf("expected only table tab left after closing %q, got %+v", sqlTitle, a.dbView.tabs)
	}

	// 2. Closing a sole SQL tab via its X button returns cleanly to Overview.
	a.closeDBTab(a.dbView.tabs[0].id)
	a.openNewSQLTab("SELECT 2;")
	tt.Frame()
	sqlTitle2 := a.activeDBTab().title
	clickTabCloseFor(sqlTitle2)
	if len(a.dbView.tabs) != 0 || a.dbView.activeTab != dbFixedOverview {
		t.Fatalf("expected 0 tabs and Overview active after closing sole SQL tab, got tabs=%d active=%q", len(a.dbView.tabs), a.dbView.activeTab)
	}

	// 3. Row Inspector top (< > x) and bottom (copy + delete) icon clusters both use iconActionGap (4px).
	a.openTableTab("main", "orders", nil)
	tab := a.activeDBTab()
	tab.selectedRow = 0
	tab.inspectorOpen = true
	a.NotifyAll()
	tt.Frame()

	prevR, ok1 := tt.Find(locales.DbInspectorPrevRow())
	nextR, ok2 := tt.Find(locales.DbInspectorNextRow())
	copyR, ok3 := tt.Find(locales.DbInspectorCopyJSON())
	addR, ok4 := tt.Find(locales.DbCtxDuplicateRow())
	delR, ok5 := tt.Find(locales.DbInspectorDeleteRow())
	if !ok1 || !ok2 || !ok3 || !ok4 || !ok5 {
		t.Fatalf("expected inspector icon buttons, found=%v/%v/%v/%v/%v", ok1, ok2, ok3, ok4, ok5)
	}
	assertGap := func(name string, left, right ui.Rect) {
		t.Helper()
		gap := right.X - (left.X + left.W)
		if gap < iconActionGap-0.5 || gap > iconActionGap+0.5 {
			t.Fatalf("%s gap = %.2f, want %.1f (left=%+v right=%+v)", name, gap, float32(iconActionGap), left, right)
		}
	}
	assertGap("inspector top prev->next", prevR, nextR)
	assertGap("inspector bottom copy->add", copyR, addR)
	assertGap("inspector bottom add->delete", addR, delR)
}

func TestDatabaseViewerQuickTableSearch(t *testing.T) {
	dbPath := createUITestSQLiteDB(t)
	a := NewApp()
	a.Home = home
	wireTestSQLiteViewer(t, a)
	a.openSQLiteDatabase(dbPath)

	tt := ui.NewTester(a.View, 1280, 820)
	a.NotifyAll()
	tt.Frame()

	tab := a.activeDBTab()
	if tab == nil || tab.page == nil || len(tab.page.Rows) != 2 {
		t.Fatalf("expected 2 initial rows in orders table, got tab=%+v", tab)
	}

	// Quick search input is visible in the toolbar and filters rows on Enter.
	if err := tt.Click(locales.DbDataSearch()); err != nil {
		t.Fatalf("click quick search input: %v", err)
	}
	tt.Type("austin")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()

	if tab.appliedSearch != "austin" {
		t.Fatalf("appliedSearch = %q, want %q", tab.appliedSearch, "austin")
	}
	if tab.page == nil || len(tab.page.Rows) != 1 || tab.page.Rows[0][0].Text != "10481" {
		t.Fatalf("expected quick search 'austin' to return only order 10481, got %+v", tab.page)
	}
	if !slices.Contains(tt.Texts(), `"austin"`) {
		t.Fatalf("expected active quick search chip in %q", tt.Texts())
	}

	// Reset button clears quick search and restores all rows.
	if err := tt.Click(locales.DbFilterReset()); err != nil {
		t.Fatalf("click reset chip: %v", err)
	}
	tt.Frame()
	if tab.quickSearch != "" || tab.appliedSearch != "" {
		t.Fatalf("expected quick search cleared, got quick=%q applied=%q", tab.quickSearch, tab.appliedSearch)
	}
	if tab.page == nil || len(tab.page.Rows) != 2 {
		t.Fatalf("expected 2 rows restored after reset, got %+v", tab.page)
	}

	// Verify narrow 1000x680 layout renders cleanly without panic or missing toolbar controls.
	ttNarrow := ui.NewTester(a.View, 1000, 680)
	ttNarrow.Frame()
	if _, ok := ttNarrow.Find(locales.DbDataSearch()); !ok {
		t.Fatalf("quick search input not found at 1000x680")
	}
}

func TestDatabaseInspectorNewRowHints(t *testing.T) {
	cases := []struct {
		name     string
		col      dbview.ColumnInfo
		val      dbview.CellValue
		newRow   bool
		isEdited bool
		autoGen  bool
		want     string
	}{
		{
			name:    "auto-increment PK omitted",
			col:     dbview.ColumnInfo{Name: "id", Type: "int(10) unsigned", PrimaryKey: true, AutoIncrement: true},
			val:     dbview.CellValue{Null: true},
			newRow:  true,
			autoGen: true,
			want:    locales.DbInspectorAutoPlaceholder(),
		},
		{
			name:   "column with default omitted",
			col:    dbview.ColumnInfo{Name: "created_at", Type: "datetime", Default: "CURRENT_TIMESTAMP"},
			val:    dbview.CellValue{Null: true},
			newRow: true,
			want:   locales.DbInspectorDefaultPlaceholder("CURRENT_TIMESTAMP"),
		},
		{
			name:     "nullable column with default explicitly set to NULL",
			col:      dbview.ColumnInfo{Name: "note", Type: "text", Nullable: true, Default: "''"},
			val:      dbview.CellValue{Null: true},
			newRow:   true,
			isEdited: true,
			want:     "NULL",
		},
		{
			name:   "nullable column without default omitted",
			col:    dbview.ColumnInfo{Name: "note", Type: "text", Nullable: true},
			val:    dbview.CellValue{Null: true},
			newRow: true,
			want:   "NULL",
		},
		{
			name:   "required NOT NULL column without default",
			col:    dbview.ColumnInfo{Name: "title", Type: "varchar(100)", Nullable: false},
			val:    dbview.CellValue{Null: true},
			newRow: true,
			want:   locales.DbInspectorRequiredPlaceholder(),
		},
		{
			name:   "existing row null stays NULL",
			col:    dbview.ColumnInfo{Name: "id", Type: "int", PrimaryKey: true, AutoIncrement: true},
			val:    dbview.CellValue{Null: true},
			newRow: false,
			want:   "NULL",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := inspectorFieldPlaceholder(tc.col, tc.val, tc.newRow, tc.isEdited, tc.autoGen); got != tc.want {
				t.Errorf("inspectorFieldPlaceholder() = %q, want %q", got, tc.want)
			}
		})
	}

	// Render the new-row inspector on a cloned SQLite row and verify AUTO badge and clear button.
	dbPath := createUITestSQLiteDB(t)
	a := NewApp()
	a.Home = home
	wireTestSQLiteViewer(t, a)
	a.openSQLiteDatabase(dbPath)

	tt := ui.NewTester(a.View, 1280, 820)
	a.NotifyAll()
	tt.Frame()
	tab := a.dbView.tabs[0]
	a.duplicateRowIntoInspector(tab, 0)
	tt.Advance(time.Second)

	texts := tt.Texts()
	if !slices.Contains(texts, "AUTO") {
		t.Fatalf("expected AUTO badge on auto-increment PK in inspector, got %q", texts)
	}
	foundAutoPlaceholder := false
	for _, info := range tt.AccessAll() {
		if info.Placeholder == locales.DbInspectorAutoPlaceholder() {
			foundAutoPlaceholder = true
			break
		}
	}
	if !foundAutoPlaceholder {
		t.Fatalf("expected text input with placeholder %q on skipped auto-increment PK", locales.DbInspectorAutoPlaceholder())
	}

	// Clearing a duplicated field removes it from newRowValues so it can fall back to DB default/NULL.
	before := len(tab.newRowValues)
	if before == 0 {
		t.Fatal("expected duplicated row to prefill non-PK values")
	}
	if err := tt.Click(locales.DbStagedDiscard()); err != nil {
		t.Fatalf("click field discard in new-row inspector: %v", err)
	}
	tt.Frame()
	if len(tab.newRowValues) != before-1 {
		t.Fatalf("expected discarding one duplicated field to leave %d values, got %d (%+v)", before-1, len(tab.newRowValues), tab.newRowValues)
	}
}

func TestDatabaseViewerMongoAndSearchLayouts(t *testing.T) {
	t.Run("MongoDB collections and Prod RO guard", func(t *testing.T) {
		a := NewApp()
		a.Home = home
		a.OpenDatabaseSession = func(_ store.DatabaseProfile, _ dbview.Credentials, done func(uint64, dbview.ServerOverview, []dbview.SchemaInfo, []dbview.TableInfo, error)) {
			done(1, dbview.ServerOverview{
				Engine:          dbview.EngineMongo,
				Version:         "8.0.4",
				CurrentDatabase: "shop",
			}, nil, nil, nil)
		}
		a.LoadMongoCollections = func(_ uint64, done func([]dbview.MongoCollectionInfo, error)) {
			done([]dbview.MongoCollectionInfo{
				{Name: "orders", Type: "collection", DocEstimate: 1240},
				{Name: "users", Type: "collection", DocEstimate: 85},
			}, nil)
		}
		a.FindMongoDocs = func(_ uint64, _ dbview.MongoFindRequest, done func(dbview.MongoFindResult, error)) {
			done(dbview.MongoFindResult{
				Columns: []string{"_id", "status", "total"},
				Documents: []dbview.MongoDocument{
					{
						ID:     "65f1a0",
						IDJSON: `{"$oid":"65f1a0"}`,
						JSON:   "{\n  \"_id\": \"65f1a0\",\n  \"status\": \"paid\"\n}",
						Fields: map[string]string{"_id": "65f1a0", "status": "paid", "total": "49.99"},
					},
				},
			}, nil)
		}
		a.LoadMongoIndexes = func(_ uint64, _ string, done func([]dbview.MongoIndexInfo, error)) {
			done([]dbview.MongoIndexInfo{
				{Name: "_id_", Keys: `{"_id":1}`, Unique: true},
			}, nil)
		}

		a.openDatabaseProfile(store.DatabaseProfile{
			ID:       "mongo-prod",
			Name:     "Prod Mongo",
			Engine:   string(dbview.EngineMongo),
			Host:     "mongo.prod.internal",
			Port:     27017,
			DBName:   "shop",
			Env:      string(dbview.EnvProd),
			ReadOnly: true,
		}, dbview.Credentials{})

		for _, sz := range [][2]float32{{1280, 820}, {1000, 680}} {
			tt := ui.NewTester(a.View, sz[0], sz[1])
			a.NotifyAll()
			tt.Frame()
			texts := tt.Texts()
			if !slices.Contains(texts, "orders") || !slices.Contains(texts, "paid") {
				t.Fatalf("at %.0fx%.0f expected Mongo collection and doc in %q", sz[0], sz[1], texts)
			}
			if _, ok := tt.Find(locales.DbMongoFindBtn()); !ok {
				t.Fatalf("at %.0fx%.0f Find button missing", sz[0], sz[1])
			}
			if !a.dbView.readOnly {
				t.Fatalf("expected Prod Mongo profile to stay read-only")
			}
		}
	})

	t.Run("Elasticsearch indices and mapping", func(t *testing.T) {
		a := NewApp()
		a.Home = home
		a.OpenDatabaseSession = func(_ store.DatabaseProfile, _ dbview.Credentials, done func(uint64, dbview.ServerOverview, []dbview.SchemaInfo, []dbview.TableInfo, error)) {
			done(2, dbview.ServerOverview{
				Engine:          dbview.EngineElastic,
				Version:         "8.15.0",
				CurrentDatabase: "local-es",
			}, nil, nil, nil)
		}
		a.LoadSearchIndices = func(_ uint64, done func([]dbview.SearchIndexInfo, error)) {
			done([]dbview.SearchIndexInfo{
				{Name: "app-logs", Health: "green", Status: "open", DocCount: 512},
			}, nil)
		}
		a.RunSearchQuery = func(_ uint64, _ dbview.SearchQueryRequest, done func(dbview.SearchQueryResult, error)) {
			done(dbview.SearchQueryResult{
				Total:   1,
				Columns: []string{"_id", "message"},
				Hits: []dbview.SearchHit{
					{
						ID:         "log-1",
						Index:      "app-logs",
						SourceJSON: "{\n  \"message\": \"started\"\n}",
						Fields:     map[string]string{"_id": "log-1", "message": "started"},
					},
				},
			}, nil)
		}
		a.LoadSearchMapping = func(_ uint64, _ string, done func(string, error)) {
			done(`{"app-logs":{"mappings":{"properties":{"message":{"type":"text"}}}}}`, nil)
		}

		a.openDatabaseProfile(store.DatabaseProfile{
			ID:     "es-local",
			Name:   "Local ES",
			Engine: string(dbview.EngineElastic),
			Host:   "127.0.0.1",
			Port:   9200,
			Env:    string(dbview.EnvLocal),
		}, dbview.Credentials{})

		for _, sz := range [][2]float32{{1280, 820}, {1000, 680}} {
			tt := ui.NewTester(a.View, sz[0], sz[1])
			a.NotifyAll()
			tt.Frame()
			texts := tt.Texts()
			if !slices.Contains(texts, "app-logs") || !slices.Contains(texts, "started") {
				t.Fatalf("at %.0fx%.0f expected ES index and hit in %q", sz[0], sz[1], texts)
			}
			if _, ok := tt.Find(locales.DbSearchBtn()); !ok {
				t.Fatalf("at %.0fx%.0f Search button missing", sz[0], sz[1])
			}
		}
	})
}
