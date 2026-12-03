//go:build !windows

package sysenv

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Blinks44/hearth/internal/run"
)

func TestStartupMeasures(t *testing.T) {
	trace, err := os.ReadFile(filepath.Join("testdata", "startup-zsh.txt"))
	if err != nil {
		t.Fatal(err)
	}
	zsh := []string{"/bin/zsh", "-i", "-l", "-c", "exit"}
	traced := []string{"/bin/zsh", "-o", "promptsubst", "-x", "-i", "-l", "-c", "exit"}
	gui := Env{"SHELL=/bin/zsh", "HOME=/home/u"}

	t.Run("fast start is not traced", func(t *testing.T) {
		r := &run.Fake{}
		r.Set(run.Result{Duration: 120 * time.Millisecond}, nil, zsh...)
		s := startup(t.Context(), r, gui, "M")
		if s == nil || s.Shell != "zsh" || s.Took != 120*time.Millisecond || s.Lines != nil {
			t.Fatalf("startup = %+v", s)
		}
		if n := len(r.Calls()); n != 1 {
			t.Errorf("%d commands, want 1", n)
		}
	})
	t.Run("slow start is traced", func(t *testing.T) {
		r := &run.Fake{}
		r.Set(run.Result{Duration: 600 * time.Millisecond}, nil, zsh...)
		r.Set(run.Result{Stderr: trace}, nil, traced...)
		s := startup(t.Context(), r, gui, "M")
		if s == nil || len(s.Lines) < 3 {
			t.Fatalf("startup = %+v", s)
		}
		if l := s.Lines[0]; l.File != "/home/u/.zshrc" || l.Line != 2 {
			t.Errorf("slowest line %s:%d, want ~/.zshrc:2", l.File, l.Line)
		}
		var sum time.Duration
		for _, f := range s.Files {
			sum += f.Took
		}
		if d := sum - s.Took; d < -time.Millisecond || d > time.Millisecond {
			t.Errorf("files sum to %v, start took %v", sum, s.Took)
		}
		if ps4 := r.Calls()[1].Env; Env(ps4).Get("PS4") == "" {
			t.Error("the trace has no PS4")
		}
	})
	t.Run("shell that does not start", func(t *testing.T) {
		if s := startup(t.Context(), &run.Fake{}, gui, "M"); s != nil {
			t.Errorf("startup = %+v, want nil", s)
		}
	})
}

func (c *startupCache) reset() {
	c.mu.Lock()
	c.entry = startupCacheEntry{}
	c.mu.Unlock()
}

func TestStartupCache(t *testing.T) {
	defaultStartupCache.reset()
	t.Cleanup(defaultStartupCache.reset)

	home := t.TempDir()
	zshrc := filepath.Join(home, ".zshrc")
	if err := os.WriteFile(zshrc, []byte("export FOO=1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	zsh := []string{"/bin/zsh", "-i", "-l", "-c", "exit"}
	gui := Env{"SHELL=/bin/zsh", "HOME=" + home}

	r := &run.Fake{}
	r.Set(run.Result{Duration: 120 * time.Millisecond}, nil, zsh...)

	// First cacheable call measures and populates the cache.
	s1 := startupWithCache(t.Context(), r, gui, "M", true, true)
	if s1 == nil || s1.Took != 120*time.Millisecond {
		t.Fatalf("first = %+v", s1)
	}
	// Second call reuses the cached result without re-running the shell.
	s2 := startupWithCache(t.Context(), r, gui, "M", true, true)
	if s2 == nil || s2.Took != 120*time.Millisecond {
		t.Fatalf("second = %+v", s2)
	}
	if got := len(r.Calls()); got != 1 {
		t.Fatalf("calls = %d, want 1", got)
	}

	// Mutating .zshrc invalidates the cache.
	r.Set(run.Result{Duration: 250 * time.Millisecond}, nil, zsh...)
	if err := os.WriteFile(zshrc, []byte("export FOO=2\nexport BAR=3\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(2 * time.Second)
	if err := os.Chtimes(zshrc, future, future); err != nil {
		t.Fatal(err)
	}
	s3 := startupWithCache(t.Context(), r, gui, "M", true, true)
	if s3 == nil || s3.Took != 250*time.Millisecond {
		t.Fatalf("after edit = %+v", s3)
	}
	if got := len(r.Calls()); got != 2 {
		t.Fatalf("calls after invalidation = %d, want 2", got)
	}

	// allowHit=false (StartupFresh) always re-measures and refreshes the cache.
	r.Set(run.Result{Duration: 180 * time.Millisecond}, nil, zsh...)
	s4 := startupWithCache(t.Context(), r, gui, "M", true, false)
	if s4 == nil || s4.Took != 180*time.Millisecond {
		t.Fatalf("fresh = %+v", s4)
	}
	s5 := startupWithCache(t.Context(), r, gui, "M", true, true)
	if s5 == nil || s5.Took != 180*time.Millisecond {
		t.Fatalf("cached after fresh = %+v", s5)
	}
	if got := len(r.Calls()); got != 3 {
		t.Fatalf("calls after fresh = %d, want 3", got)
	}
}
