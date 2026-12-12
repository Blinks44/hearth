//go:build integration

package ai

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/sysenv"
)

// Run inert copies of TestMain alongside each other, then check only their PIDs.
func TestRadarRealProcesses(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	env := sysenv.GUI()
	want := map[string]string{}
	for _, tc := range []struct {
		name, mode, agent string
	}{
		{"antigravity", "acp", ""},
		{"antigravity", "", "antigravity"},
		{"codex", "app-server", ""},
		{"claude", "mcp", ""},
		{"gemini", "--version", ""},
		{"node", "codex.js", "codex"},
	} {
		path := filepath.Join(dir, tc.name+".exe")
		if _, err := os.Stat(path); os.IsNotExist(err) {
			if err := os.WriteFile(path, data, 0o700); err != nil {
				t.Fatal(err)
			}
		}
		args := []string{path}
		if tc.mode != "" {
			args = append(args, tc.mode)
		}
		cmd := run.Command(ctx, run.Cmd{Args: args, Env: env.With("HEARTH_FAKE_MCP", "hang")})
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = cmd.Wait() })
		want[strconv.Itoa(cmd.Process.Pid)] = tc.agent
	}
	got := map[string]string{}
	for _, p := range ScanLiveAgentProcesses(ctx, run.Exec{}, env) {
		got[p.PID] = p.Agent
	}
	for pid, id := range want {
		if got[pid] != id {
			t.Errorf("pid %s: got %q, want %q", pid, got[pid], id)
		}
	}
}
