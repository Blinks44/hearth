package ops

import (
	"context"
	"database/sql"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	_ "modernc.org/sqlite"

	"github.com/Blinks44/hearth/internal/dbview"
	"github.com/Blinks44/hearth/internal/docker"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/store"
)

func TestValidDatabaseName(t *testing.T) {
	tests := []struct {
		name string
		want bool
	}{
		{"app_dev", true},
		{"orders-2026", true},
		{"_scratch", true},
		{"", false},
		{"123db", false},
		{"bad name", false},
		{"bad;DROP TABLE x", false},
		{strings.Repeat("a", 64), false},
	}
	for _, tc := range tests {
		if got := ValidDatabaseName(tc.name); got != tc.want {
			t.Errorf("ValidDatabaseName(%q) = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestDropDatabasePlanRefusesSystemDB(t *testing.T) {
	p := store.DatabaseProfile{Name: "Local PG", Engine: "postgres", Host: "127.0.0.1", Port: 5432}
	for _, sysDB := range []string{"postgres", "mysql", "information_schema", "performance_schema", "sys"} {
		if _, err := DropDatabasePlan(p, dbview.Credentials{}, sysDB); err == nil {
			t.Fatalf("expected error dropping system db %q", sysDB)
		}
	}
}

func TestBackupDatabasePlanNeverLeaksPasswordInArgv(t *testing.T) {
	secret := "s3cr3t-pass-value"

	pgPlan, err := BackupDatabasePlan(BackupOptions{
		Profile: store.DatabaseProfile{
			Name:   "Local PG",
			Engine: "postgres",
			Host:   "127.0.0.1",
			Port:   5432,
			User:   "dev",
			DBName: "shop",
		},
		Password: secret,
		Format:   BackupFormatCustom,
		Scope:    BackupScopeAll,
		Path:     "/tmp/shop.dump",
	})
	if err != nil {
		t.Fatalf("pg backup plan: %v", err)
	}
	if len(pgPlan.Steps) != 2 {
		t.Fatalf("expected 2 steps, got %d", len(pgPlan.Steps))
	}
	step := pgPlan.Steps[1]
	if strings.Contains(strings.Join(step.Argv, " "), secret) || strings.Contains(strings.Join(step.Shown(), " "), secret) {
		t.Fatalf("password leaked into pg_dump argv/shown: %v", step.Argv)
	}
	if !slices.Contains(step.Env, "PGPASSWORD="+secret) {
		t.Fatalf("expected PGPASSWORD in step.Env, got %v", step.Env)
	}

	myPlan, err := BackupDatabasePlan(BackupOptions{
		Profile: store.DatabaseProfile{
			Name:   "Local MySQL",
			Engine: "mysql",
			Host:   "127.0.0.1",
			Port:   3306,
			User:   "root",
			DBName: "shop",
		},
		Password: secret,
		Format:   BackupFormatSQL,
		Scope:    BackupScopeSchemaOnly,
		Path:     "/tmp/shop.sql",
	})
	if err != nil {
		t.Fatalf("mysql backup plan: %v", err)
	}
	myStep := myPlan.Steps[1]
	if strings.Contains(strings.Join(myStep.Argv, " "), secret) || strings.Contains(strings.Join(myStep.Shown(), " "), secret) {
		t.Fatalf("password leaked into mysqldump argv/shown: %v", myStep.Argv)
	}
	if !slices.Contains(myStep.Env, "MYSQL_PWD="+secret) {
		t.Fatalf("expected MYSQL_PWD in step.Env, got %v", myStep.Env)
	}
	if !slices.Contains(myStep.Argv, "--no-data") {
		t.Fatalf("expected --no-data for schema-only mysql backup, got %v", myStep.Argv)
	}
}

func TestSQLiteBackupAndRestoreRoundTrip(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "app.sqlite")
	bakPath := filepath.Join(dir, "backups", "app-backup.sqlite")

	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE items(id INTEGER PRIMARY KEY, name TEXT); INSERT INTO items(name) VALUES ('before');`); err != nil {
		_ = db.Close()
		t.Fatal(err)
	}
	_ = db.Close()

	profile := store.DatabaseProfile{Name: "app.sqlite", Engine: "sqlite", File: dbPath}
	backupPlan, err := BackupDatabasePlan(BackupOptions{
		Profile: profile,
		Format:  BackupFormatSQLite,
		Path:    bakPath,
	})
	if err != nil {
		t.Fatalf("BackupDatabasePlan: %v", err)
	}
	res := Execute(context.Background(), run.Exec{}, backupPlan, io.Discard, func(State) {})
	if res.Phase != Succeeded {
		t.Fatalf("backup Execute failed: phase=%v err=%s", res.Phase, res.Err)
	}
	if _, err := os.Stat(bakPath); err != nil {
		t.Fatalf("backup file not created: %v", err)
	}

	// Mutate live DB so we can verify restore reverts it.
	db, err = sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE items SET name = 'mutated' WHERE id = 1;`); err != nil {
		_ = db.Close()
		t.Fatal(err)
	}
	_ = db.Close()

	restorePlan, err := RestoreDatabasePlan(BackupOptions{
		Profile: profile,
		Path:    bakPath,
	})
	if err != nil {
		t.Fatalf("RestoreDatabasePlan: %v", err)
	}
	res = Execute(context.Background(), run.Exec{}, restorePlan, io.Discard, func(State) {})
	if res.Phase != Succeeded {
		t.Fatalf("restore Execute failed: phase=%v err=%s", res.Phase, res.Err)
	}
	if _, err := os.Stat(dbPath + ".bak"); err != nil {
		t.Fatalf("expected safety .bak copy alongside restored sqlite file: %v", err)
	}

	db, err = sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	var got string
	if err := db.QueryRow(`SELECT name FROM items WHERE id = 1`).Scan(&got); err != nil {
		t.Fatal(err)
	}
	if got != "before" {
		t.Fatalf("restored value = %q, want %q", got, "before")
	}
}

func TestDevServicePlansAndResolve(t *testing.T) {
	target := docker.Target{Docker: "/usr/local/bin/docker", Endpoint: "unix:///var/run/docker.sock"}
	plan, err := StartDevServiceDockerPlan(target, "mailpit")
	if err != nil {
		t.Fatalf("StartDevServiceDockerPlan: %v", err)
	}
	if len(plan.Steps) != 1 || !slices.Contains(plan.Steps[0].Argv, "axllent/mailpit:latest") {
		t.Fatalf("unexpected docker plan steps: %+v", plan.Steps)
	}
	brewPlan, err := InstallDevServiceBrewPlan("minio")
	if err != nil {
		t.Fatalf("InstallDevServiceBrewPlan: %v", err)
	}
	if !slices.Contains(brewPlan.Steps[0].Argv, "minio") {
		t.Fatalf("unexpected brew plan: %+v", brewPlan.Steps)
	}

	snap := &inventory.Snapshot{
		Tools: []inventory.ToolState{
			{
				Tool: "databases",
				Databases: &inventory.DatabaseState{
					DevServices: []inventory.DevService{
						{ID: "mailpit", Name: "Mailpit", Status: "stopped", Source: "brew"},
					},
				},
			},
			{
				Tool: "docker",
				Docker: &inventory.DockerState{
					DevServices: []inventory.DevService{
						{ID: "mailpit", Name: "Mailpit", Status: "running", Source: "docker", ContainerID: "abc123", ServicePort: "1025", WebUIPort: "8025"},
						{ID: "minio", Name: "RustFS", Status: "running", Source: "docker", ContainerID: "def456", ServicePort: "9000", WebUIPort: "9001"},
					},
				},
			},
		},
	}
	resolved := inventory.ResolveDevServices(snap)
	if len(resolved) != 5 {
		t.Fatalf("expected 5 curated dev services, got %d", len(resolved))
	}
	if resolved[0].ID != "mailpit" || resolved[0].Status != "running" || resolved[0].Source != "docker" {
		t.Fatalf("expected running docker mailpit to win over stopped brew, got %+v", resolved[0])
	}
	if resolved[1].ID != "minio" || resolved[1].Name != "RustFS" || DevServiceWebURL(resolved[1]) != "http://localhost:9001" {
		t.Fatalf("unexpected minio/rustfs entry: %+v", resolved[1])
	}
	if resolved[2].ID != "meilisearch" || resolved[2].Status != "not-installed" {
		t.Fatalf("expected meilisearch not-installed, got %+v", resolved[2])
	}
}
