package ops

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/Blinks44/hearth/internal/ai"
	"github.com/Blinks44/hearth/internal/store"
	"github.com/Blinks44/hearth/internal/sysenv"
)

func TestApplyMCPProfilePlan(t *testing.T) {
	home := t.TempDir()
	env := sysenv.Env{"HOME=" + home, "USERPROFILE=" + home}

	codexPath := filepath.Join(home, ".codex", "config.toml")
	if err := os.MkdirAll(filepath.Dir(codexPath), 0o755); err != nil {
		t.Fatal(err)
	}
	codexTOML := `[mcp_servers.hearth]
command = "/usr/local/bin/hearth"
args = ["mcp"]

[mcp_servers.github]
command = "npx"
args = ["-y", "github-mcp"]

[mcp_servers.figma]
command = "npx"
args = ["-y", "figma-mcp"]
`
	if err := os.WriteFile(codexPath, []byte(codexTOML), 0o600); err != nil {
		t.Fatal(err)
	}

	cursorPath := filepath.Join(home, ".cursor", "mcp.json")
	if err := os.MkdirAll(filepath.Dir(cursorPath), 0o755); err != nil {
		t.Fatal(err)
	}
	cursorJSON := `{"mcpServers":{"figma":{"command":"npx","args":["figma"]}}}`
	if err := os.WriteFile(cursorPath, []byte(cursorJSON), 0o600); err != nil {
		t.Fatal(err)
	}

	servers, errs := ai.MCP(env)
	if len(errs) > 0 {
		t.Fatalf("ai.MCP errs: %v", errs)
	}

	profile := store.MCPProfile{
		ID:      "backend",
		Name:    "Backend",
		Servers: []string{"github"},
	}

	plan, err := ApplyMCPProfilePlan(profile, servers, env, func(id string) string { return id })
	if err != nil {
		t.Fatalf("ApplyMCPProfilePlan: %v", err)
	}
	if len(plan.Steps) != 1 {
		t.Fatalf("expected 1 edited file (codex), got %d", len(plan.Steps))
	}
	if len(plan.Notes) == 0 {
		t.Fatalf("expected note about untoggleable agent cursor")
	}

	res := Execute(context.Background(), nil, plan, io.Discard, func(State) {})
	if res.Phase != Succeeded {
		t.Fatalf("Execute phase = %v, err=%q", res.Phase, res.Err)
	}

	after, _ := ai.MCP(env)
	for _, s := range after {
		if s.Agent != "codex" {
			continue
		}
		switch s.Name {
		case "hearth":
			if s.Disabled {
				t.Fatalf("built-in hearth server must never be disabled by a profile")
			}
		case "github":
			if s.Disabled {
				t.Fatalf("github should remain enabled")
			}
		case "figma":
			if !s.Disabled {
				t.Fatalf("figma should be disabled by Backend profile")
			}
		}
	}

	// Re-applying the same profile should report up-to-date.
	if _, err := ApplyMCPProfilePlan(profile, after, env, func(id string) string { return id }); !errors.Is(err, ErrMCPProfileUpToDate) {
		t.Fatalf("expected ErrMCPProfileUpToDate, got %v", err)
	}
}
