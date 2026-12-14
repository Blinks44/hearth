package ui

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/locales"
)

func TestHearthMCPPreset(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "Hearth")
	if err := os.WriteFile(exe, nil, 0755); err != nil {
		t.Fatal(err)
	}
	a := NewApp()
	a.Snapshot = aiSnapshot()
	a.HearthExecutable = exe
	a.mcpChosen = "\x00hearth"
	a.BuildPlan = func(build func(sysenv.Env, ops.Terminal) (ops.Plan, error), done func(ops.Plan, error)) {
		done(build(sysenv.Env{"HOME=" + dir, "USERPROFILE=" + dir}, nil))
	}
	tt := openAI(t, a, mcpPage)
	hasTexts(t, tt, "hearth", "Active · 16 tools", "CAPABILITIES · AGENT ACCESS", "Agents can request")
	screenshot(t, tt, "mcp-hearth")
	scrollAndClick(t, tt, "Connect")
	tt.Advance(time.Second)
	if a.op == nil || a.op.started {
		t.Fatal("connect did not propose a plan")
	}
	if _, err := os.Stat(filepath.Join(dir, ".claude.json")); !os.IsNotExist(err) {
		t.Fatal("preview changed agent config")
	}
	tt = ui.NewTester(a.View, 1280, 820)
	tt.Advance(time.Second)
	screenshot(t, tt, "mcp-hearth-plan")
}

func TestHearthMCPPathMismatchUpdateButton(t *testing.T) {
	dir := t.TempDir()
	oldExe := filepath.Join(dir, "Hearth Dev")
	newExe := filepath.Join(dir, "Hearth")
	for _, p := range []string{oldExe, newExe} {
		if err := os.WriteFile(p, nil, 0755); err != nil {
			t.Fatal(err)
		}
	}
	cfgPath := filepath.Join(dir, ".codex", "config.toml")
	if err := os.MkdirAll(filepath.Dir(cfgPath), 0755); err != nil {
		t.Fatal(err)
	}
	toml := "[mcp_servers.hearth]\ncommand = \"" + filepath.ToSlash(oldExe) + "\"\nargs = [\"mcp\"]\n"
	if err := os.WriteFile(cfgPath, []byte(toml), 0644); err != nil {
		t.Fatal(err)
	}

	snap := aiSnapshot()
	snap.MCP = append(snap.MCP, inventory.MCPServer{
		Name:      "hearth",
		Agent:     "codex",
		Transport: "stdio",
		Command:   oldExe,
		Args:      []string{"mcp"},
		File:      cfgPath,
	})
	a := NewApp()
	a.Snapshot = snap
	a.HearthExecutable = newExe
	a.mcpChosen = "\x00hearth"
	a.BuildPlan = func(build func(sysenv.Env, ops.Terminal) (ops.Plan, error), done func(ops.Plan, error)) {
		done(build(sysenv.Env{"HOME=" + dir, "USERPROFILE=" + dir}, nil))
	}
	tt := openAI(t, a, mcpPage)
	hasTexts(t, tt, locales.HearthMCPUpdatePath())
	scrollAndClick(t, tt, locales.HearthMCPUpdatePath())
	tt.Advance(time.Second)
	if a.op == nil || a.op.started {
		t.Fatalf("update path did not propose a plan: op=%+v", a.op)
	}
}
