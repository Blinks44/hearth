package detect

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Blinks44/hearth/internal/run"
)

func TestVersionCacheHitAndInvalidation(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "node")
	if err := os.WriteFile(bin, []byte("v1"), 0o755); err != nil {
		t.Fatal(err)
	}

	r := &run.Fake{}
	r.Stdout("v22.1.0\n", bin, "--version")

	// First call populates cache.
	out, ok := cachedCommandStdoutWith(t.Context(), r, nil, bin, bin, []string{"--version"}, time.Second, true)
	if !ok || out != "v22.1.0\n" {
		t.Fatalf("first call = (%q, %v)", out, ok)
	}
	// Second call hits cache without executing runner.
	out, ok = cachedCommandStdoutWith(t.Context(), r, nil, bin, bin, []string{"--version"}, time.Second, true)
	if !ok || out != "v22.1.0\n" {
		t.Fatalf("second call = (%q, %v)", out, ok)
	}
	if got := len(r.Calls()); got != 1 {
		t.Fatalf("runner calls = %d, want 1", got)
	}

	// Updating binary size/mtime invalidates the cache entry.
	r.Stdout("v22.2.0\n", bin, "--version")
	if err := os.WriteFile(bin, []byte("v2-updated"), 0o755); err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(2 * time.Second)
	if err := os.Chtimes(bin, future, future); err != nil {
		t.Fatal(err)
	}
	out, ok = cachedCommandStdoutWith(t.Context(), r, nil, bin, bin, []string{"--version"}, time.Second, true)
	if !ok || out != "v22.2.0\n" {
		t.Fatalf("after edit = (%q, %v)", out, ok)
	}
	if got := len(r.Calls()); got != 2 {
		t.Fatalf("runner calls after invalidation = %d, want 2", got)
	}
}

func TestVersionCacheBypassesShimsAndFakeRunner(t *testing.T) {
	dir := t.TempDir()
	shim := filepath.Join(dir, "shims", "node")
	if err := os.MkdirAll(filepath.Dir(shim), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(shim, []byte("shim"), 0o755); err != nil {
		t.Fatal(err)
	}

	r := &run.Fake{}
	r.Stdout("v20.0.0\n", shim, "--version")
	for range 2 {
		if _, ok := cachedCommandStdoutWith(t.Context(), r, nil, shim, shim, []string{"--version"}, time.Second, true); !ok {
			t.Fatal("shim call failed")
		}
	}
	if got := len(r.Calls()); got != 2 {
		t.Errorf("shim runner calls = %d, want 2 (never cached)", got)
	}

	plain := filepath.Join(dir, "go")
	if err := os.WriteFile(plain, []byte("go"), 0o755); err != nil {
		t.Fatal(err)
	}
	r2 := &run.Fake{}
	r2.Stdout("go1.27.3\n", plain, "version")
	for range 2 {
		if _, ok := cachedCommandStdout(t.Context(), r2, nil, plain, plain, []string{"version"}, time.Second, true); !ok {
			t.Fatal("fake runner call failed")
		}
	}
	if got := len(r2.Calls()); got != 2 {
		t.Errorf("fake runner calls = %d, want 2 (cachedCommandStdout must bypass cache for non-Exec)", got)
	}
}
