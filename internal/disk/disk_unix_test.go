//go:build unix

package disk

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/Blinks44/hearth/internal/sysenv"
)

func TestClaudeTmpDirGuardedByClaudeDir(t *testing.T) {
	home := t.TempDir()
	tmpRoot := t.TempDir()
	orig := claudeTmpRoot
	claudeTmpRoot = tmpRoot
	t.Cleanup(func() { claudeTmpRoot = orig })

	uidDir := filepath.Join(tmpRoot, fmt.Sprintf("claude-%d", os.Getuid()))
	if err := os.MkdirAll(uidDir, 0o755); err != nil {
		t.Fatal(err)
	}
	env := sysenv.Env{"HOME=" + home}

	// Without ~/.claude, the shared /tmp/claude-<uid> folder must not be reported.
	for _, c := range Caches(env, nil) {
		if c.ID == "claude-cache" && slices.Contains(c.AllPaths(), uidDir) {
			t.Fatalf("claude-cache included %s without ~/.claude", uidDir)
		}
	}

	// Once ~/.claude exists, /tmp/claude-<uid> is included in claude-cache.
	if err := os.MkdirAll(filepath.Join(home, ".claude"), 0o755); err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, c := range Caches(env, nil) {
		if c.ID == "claude-cache" && slices.Contains(c.AllPaths(), uidDir) {
			found = true
		}
	}
	if !found {
		t.Fatalf("claude-cache missing %s when ~/.claude exists", uidDir)
	}
}
