// Package sqlitero opens SQLite databases strictly read-only without creating
// lock, journal, or shared-memory sidecar files in third-party directories.
package sqlitero

import (
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	_ "modernc.org/sqlite" // Pure-Go SQLite driver (no cgo).
)

// ErrWALWithoutSHM is returned when a non-empty -wal sidecar exists without a
// matching -shm file. Opening such a database would either miss uncommitted
// WAL frames (with immutable=1) or attempt to create a -shm sidecar in another
// application's directory.
var ErrWALWithoutSHM = errors.New("sqlite wal exists without shm")

// Open opens path strictly read-only with a bounded page cache (512 KiB) and
// verifies the handle can read the schema before returning.
func Open(path string, busyTimeout time.Duration) (*sql.DB, error) {
	if path == "" {
		return nil, os.ErrNotExist
	}
	if _, err := os.Stat(path); err != nil {
		return nil, err
	}
	uri, err := ReadOnlyURI(path, busyTimeout)
	if err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", uri)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	if err := probe(db); err != nil {
		Close(db)
		return nil, err
	}
	return db, nil
}

// Close releases SQLite's cached page memory before closing db.
func Close(db *sql.DB) {
	if db == nil {
		return
	}
	_, _ = db.Exec("PRAGMA shrink_memory")
	_ = db.Close()
}

// ReadOnlyURI builds a modernc.org/sqlite file: URI for strictly read-only
// access to path.
func ReadOnlyURI(path string, busyTimeout time.Duration) (string, error) {
	if busyTimeout <= 0 {
		busyTimeout = time.Second
	}
	slashed := filepath.ToSlash(path)
	if !strings.HasPrefix(slashed, "/") {
		slashed = "/" + slashed
	}
	u := &url.URL{
		Scheme: "file",
		Path:   slashed,
	}
	q := u.Query()
	q.Set("mode", "ro")
	q.Add("_pragma", "busy_timeout("+strconv.FormatInt(busyTimeout.Milliseconds(), 10)+")")
	q.Add("_pragma", "query_only(1)")
	q.Add("_pragma", "cache_size(-512)")

	immutable := true
	if wfi, err := os.Stat(path + "-wal"); err == nil && wfi.Size() > 0 {
		if _, shmErr := os.Stat(path + "-shm"); shmErr != nil {
			return "", ErrWALWithoutSHM
		}
		immutable = false
	} else if jfi, err := os.Stat(path + "-journal"); err == nil && jfi.Size() > 0 {
		immutable = false
	}
	if immutable {
		q.Set("immutable", "1")
	}
	u.RawQuery = q.Encode()
	return u.String(), nil
}

func probe(db *sql.DB) error {
	var n int
	err := db.QueryRow("SELECT 1 FROM sqlite_master LIMIT 1").Scan(&n)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	return err
}
