//go:build darwin

package sysenv

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSpotlightDarwinReadOnly(t *testing.T) {
	if !SpotlightAvailable() {
		t.Fatal("SpotlightAvailable() = false on macOS, expected true")
	}
	exclusions, err := SpotlightExclusions()
	if err != nil {
		t.Fatalf("SpotlightExclusions() error: %v", err)
	}
	for _, ex := range exclusions {
		if !filepath.IsAbs(ex) {
			t.Errorf("SpotlightExclusions() returned non-absolute path %q", ex)
		}
	}
}

func TestResolveSpotlightDir(t *testing.T) {
	tmp := t.TempDir()
	realDir := filepath.Join(tmp, "dev")
	if err := os.Mkdir(realDir, 0o755); err != nil {
		t.Fatal(err)
	}
	linkDir := filepath.Join(tmp, "dev-link")
	if err := os.Symlink(realDir, linkDir); err != nil {
		t.Fatal(err)
	}
	filePath := filepath.Join(tmp, "file.txt")
	if err := os.WriteFile(filePath, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	got, err := resolveSpotlightDir(realDir, true)
	if err != nil {
		t.Fatalf("resolveSpotlightDir(realDir) unexpected error: %v", err)
	}
	want, _ := filepath.EvalSymlinks(realDir)
	if got != filepath.Clean(want) {
		t.Fatalf("resolveSpotlightDir(realDir) = %q, want %q", got, want)
	}

	if _, err := resolveSpotlightDir(linkDir, true); err == nil {
		t.Fatal("resolveSpotlightDir(symlink) = nil error, want error")
	}
	if _, err := resolveSpotlightDir(filePath, true); err == nil {
		t.Fatal("resolveSpotlightDir(file) = nil error, want error")
	}
	if _, err := resolveSpotlightDir("relative/dir", true); err == nil {
		t.Fatal("resolveSpotlightDir(relative) = nil error, want error")
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		if _, err := resolveSpotlightDir(home, true); err == nil {
			t.Fatalf("resolveSpotlightDir(%q, checkForbidden=true) = nil error, want error", home)
		}
	}
}
