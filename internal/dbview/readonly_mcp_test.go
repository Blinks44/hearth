package dbview

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Blinks44/hearth/internal/store"
)

func TestRunMCPReadOnlyQuery_SQLiteEnforcesReadOnlyAndCaps(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "app #1.db")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer func() { _ = db.Close() }()
	_, err = db.Exec(`
		CREATE TABLE users (id INTEGER PRIMARY KEY, login TEXT NOT NULL, note TEXT NOT NULL);
		INSERT INTO users (login, note) VALUES ('i.login', 'vacation 2026-07-01..2026-07-14');
	`)
	if err != nil {
		t.Fatalf("seed sqlite: %v", err)
	}
	for range 150 {
		if _, err := db.Exec(`INSERT INTO users (login, note) VALUES ('u', ?)`, strings.Repeat("x", 200)); err != nil {
			t.Fatalf("seed rows: %v", err)
		}
	}
	prof := store.DatabaseProfile{
		ID:       "p1",
		Name:     "local-app",
		Engine:   "sqlite",
		File:     dbPath,
		AllowMCP: true,
	}

	ctx := context.Background()

	// 1. Valid SELECT works and enforces row cap.
	res, err := RunMCPReadOnlyQuery(ctx, prof, Credentials{}, "", "SELECT id, login, note FROM users ORDER BY id", MCPQueryOptions{MaxRows: 25})
	if err != nil {
		t.Fatalf("valid SELECT failed: %v", err)
	}
	if len(res.Rows) != 25 || !res.Truncated {
		t.Fatalf("want 25 rows with truncated=true, got rows=%d truncated=%v", len(res.Rows), res.Truncated)
	}
	if res.Rows[0][1].Text != "i.login" {
		t.Fatalf("unexpected first row login: %q", res.Rows[0][1].Text)
	}

	// 2. Byte cap truncates response cleanly.
	resBytes, err := RunMCPReadOnlyQuery(ctx, prof, Credentials{}, "", "SELECT id, login, note FROM users ORDER BY id", MCPQueryOptions{MaxRows: 200, MaxBytes: 1024})
	if err != nil {
		t.Fatalf("byte-capped SELECT failed: %v", err)
	}
	if !resBytes.Truncated || len(resBytes.Rows) >= 20 {
		t.Fatalf("expected byte truncation (<20 rows), got rows=%d truncated=%v", len(resBytes.Rows), resBytes.Truncated)
	}

	// 3. Direct mutation is rejected by classifier.
	_, err = RunMCPReadOnlyQuery(ctx, prof, Credentials{}, "", "UPDATE users SET note='hacked'", MCPQueryOptions{})
	if !errors.Is(err, ErrMCPWriteDenied) {
		t.Fatalf("expected ErrMCPWriteDenied for UPDATE, got %v", err)
	}

	// 4. Write disguised inside SQLite PRAGMA/DDL or CTE is rejected by classifier or SQLite mode=ro.
	for _, q := range []string{
		"DELETE FROM users",
		"DROP TABLE users",
		"INSERT INTO users(login, note) VALUES ('x','y')",
		"WITH c AS (SELECT 1) INSERT INTO users(login, note) SELECT 'a', 'b' FROM c",
		"PRAGMA user_version = 99",
		"VACUUM",
	} {
		if _, err := RunMCPReadOnlyQuery(ctx, prof, Credentials{}, "", q, MCPQueryOptions{Timeout: 3 * time.Second}); err == nil {
			t.Fatalf("expected error for mutating/bypass query %q, got nil", q)
		}
	}

	// 5. Verify SQLite mode=ro itself rejects writes even if ClassifySQL is bypassed directly.
	if _, err := runSQLiteMCPReadOnly(ctx, prof, "INSERT INTO users(login, note) VALUES ('bypass', 'bad')", 10, 4096); err == nil {
		t.Fatal("SQLite mode=ro unexpectedly allowed INSERT")
	}
}

func TestIsMCPAllowedRedisCommand(t *testing.T) {
	allowed := [][]string{
		{"PING"},
		{"GET", "k"},
		{"SCAN", "0", "MATCH", "user:*", "COUNT", "20"},
		{"HGETALL", "session:1"},
		{"TTL", "k"},
		{"INFO", "memory"},
	}
	for _, args := range allowed {
		if !IsMCPAllowedRedisCommand(args) {
			t.Errorf("expected %v to be allowed", args)
		}
	}
	denied := [][]string{
		{"KEYS", "*"},
		{"SET", "k", "v"},
		{"DEL", "k"},
		{"FLUSHDB"},
		{"FLUSHALL"},
		{"EVAL", "return 1", "0"},
		{"CONFIG", "GET", "*"},
		{"SHUTDOWN"},
	}
	for _, args := range denied {
		if IsMCPAllowedRedisCommand(args) {
			t.Errorf("expected %v to be denied", args)
		}
	}
}

func TestRunMCPReadOnlyMongoAndClickHouseRejectWrites(t *testing.T) {
	ctx := context.Background()
	mongoProf := store.DatabaseProfile{Engine: string(EngineMongo), Host: "127.0.0.1", Port: 27017}
	for _, q := range []string{
		`{"collection":"users","aggregate":[{"$match":{}},{"$out":"copy"}]}`,
		`{"collection":"users","aggregate":[{"$merge":{"into":"other"}}]}`,
	} {
		_, err := RunMCPReadOnlyMongo(ctx, mongoProf, Credentials{}, "app", q, MCPQueryOptions{})
		if !errors.Is(err, ErrMCPWriteDenied) {
			t.Errorf("RunMCPReadOnlyMongo(%s): got %v, want ErrMCPWriteDenied", q, err)
		}
	}

	chProf := store.DatabaseProfile{Engine: string(EngineClickHouse), Host: "127.0.0.1", Port: 8123}
	if _, err := RunMCPReadOnlyQuery(ctx, chProf, Credentials{}, "default", "DROP TABLE events", MCPQueryOptions{}); !errors.Is(err, ErrMCPWriteDenied) {
		t.Errorf("RunMCPReadOnlyQuery(ClickHouse DROP): got %v, want ErrMCPWriteDenied", err)
	}
	msProf := store.DatabaseProfile{Engine: string(EngineMSSQL), Host: "127.0.0.1", Port: 1433}
	if _, err := RunMCPReadOnlyQuery(ctx, msProf, Credentials{}, "master", "DELETE FROM users", MCPQueryOptions{}); !errors.Is(err, ErrMCPWriteDenied) {
		t.Errorf("RunMCPReadOnlyQuery(MSSQL DELETE): got %v, want ErrMCPWriteDenied", err)
	}
}
