package sqlitero

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestOpenReadOnlyAndWALGuards(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "sample.db")

	rw, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rw.Exec("CREATE TABLE items (id INT, name TEXT); INSERT INTO items VALUES (1, 'ok');"); err != nil {
		_ = rw.Close()
		t.Fatal(err)
	}
	_ = rw.Close()

	// Without -wal, URI uses immutable=1 and reads cleanly.
	uri, err := ReadOnlyURI(dbPath, 250*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(uri, "immutable=1") || !strings.Contains(uri, "cache_size") {
		t.Fatalf("unexpected URI: %s", uri)
	}
	ro, err := Open(dbPath, 250*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	var got string
	if err := ro.QueryRow("SELECT name FROM items WHERE id = 1").Scan(&got); err != nil || got != "ok" {
		Close(ro)
		t.Fatalf("got=%q err=%v", got, err)
	}
	if _, err := ro.Exec("INSERT INTO items VALUES (2, 'nope')"); err == nil {
		Close(ro)
		t.Fatal("expected write to fail on read-only connection")
	}
	Close(ro)

	// A lone non-empty -wal without -shm must be refused.
	if err := os.WriteFile(dbPath+"-wal", []byte("wal"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(dbPath, 250*time.Millisecond); !errors.Is(err, ErrWALWithoutSHM) {
		t.Fatalf("expected ErrWALWithoutSHM, got %v", err)
	}
	_ = os.Remove(dbPath + "-wal")

	// Missing file fails cleanly.
	if _, err := Open(filepath.Join(dir, "missing.db"), 0); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected os.ErrNotExist, got %v", err)
	}
}
