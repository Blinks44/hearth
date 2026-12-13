package ops

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Blinks44/hearth/internal/ai"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/sysenv"
)

func TestMCPAutoApprovePlanAntigravity(t *testing.T) {
	home := t.TempDir()
	env := sysenv.Env{"HOME=" + home, "USERPROFILE=" + home}
	mcpPath := filepath.Join(home, ".gemini", "config", "mcp_config.json")
	writeOpsFile(t, mcpPath, "{\n  \"mcpServers\": {\n    \"sketch\": { \"serverUrl\": \"http://127.0.0.1:31126/mcp\" }\n  }\n}\n")

	servers, errs := ai.MCP(env)
	if len(errs) != 0 || len(servers) != 1 {
		t.Fatalf("MCP = %v, errs = %v", servers, errs)
	}
	s := servers[0]
	if s.AutoApproved {
		t.Fatal("expected AutoApproved false before plan")
	}

	// Enable when settings.json does not exist yet.
	plan, err := MCPAutoApprovePlan(s, true, env, func(id string) string { return id })
	if err != nil {
		t.Fatalf("enable plan: %v", err)
	}
	if len(plan.Steps) != 1 || plan.Steps[0].Edit == nil || !plan.Steps[0].Edit.New {
		t.Fatalf("expected 1 new file edit step, got %+v", plan.Steps)
	}
	runEdits(t, plan)

	settingsPath := filepath.Join(home, ".gemini", "antigravity-cli", "settings.json")
	data, err := os.ReadFile(settingsPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"mcp(sketch/*)"`) {
		t.Fatalf("settings.json missing allow rule:\n%s", data)
	}

	// Revoke.
	servers, _ = ai.MCP(env)
	if !servers[0].AutoApproved {
		t.Fatal("expected AutoApproved true after enable")
	}
	revokePlan, err := MCPAutoApprovePlan(servers[0], false, env, func(id string) string { return id })
	if err != nil {
		t.Fatalf("revoke plan: %v", err)
	}
	runEdits(t, revokePlan)

	data, _ = os.ReadFile(settingsPath)
	if strings.Contains(string(data), `mcp(sketch/*)`) {
		t.Fatalf("settings.json still contains allow rule:\n%s", data)
	}
}

func TestMCPAutoApprovePlanClaudeProject(t *testing.T) {
	home := t.TempDir()
	proj := t.TempDir()
	env := sysenv.Env{"HOME=" + home, "USERPROFILE=" + home}

	writeOpsFile(t, filepath.Join(proj, ".mcp.json"), "{\n  \"mcpServers\": {\n    \"vmpal\": { \"command\": \"vmpal-mcp\" }\n  }\n}\n")
	writeOpsFile(t, filepath.Join(proj, ".claude", "settings.local.json"), "{\n  \"permissions\": {\n    \"allow\": [\"Bash(git status)\"]\n  }\n}\n")

	servers, _ := ai.ProjectMCP(proj, env)
	var s inventory.MCPServer
	for _, srv := range servers {
		if srv.Agent == "claude" && srv.Name == "vmpal" {
			s = srv
			break
		}
	}
	if s.Name == "" {
		t.Fatalf("claude/vmpal not found in %+v", servers)
	}

	plan, err := MCPAutoApprovePlan(s, true, env, func(id string) string { return id })
	if err != nil {
		t.Fatalf("enable plan: %v", err)
	}
	runEdits(t, plan)

	localSettings := filepath.Join(proj, ".claude", "settings.local.json")
	data, _ := os.ReadFile(localSettings)
	if !strings.Contains(string(data), `"Bash(git status)"`) || !strings.Contains(string(data), `"mcp__vmpal__*"`) {
		t.Fatalf("unexpected settings.local.json:\n%s", data)
	}

	// Revoke removes only the MCP rule, keeping existing allow entries.
	servers, _ = ai.ProjectMCP(proj, env)
	for _, srv := range servers {
		if srv.Agent == "claude" && srv.Name == "vmpal" {
			s = srv
			break
		}
	}
	revokePlan, err := MCPAutoApprovePlan(s, false, env, func(id string) string { return id })
	if err != nil {
		t.Fatalf("revoke plan: %v", err)
	}
	runEdits(t, revokePlan)

	data, _ = os.ReadFile(localSettings)
	if !strings.Contains(string(data), `"Bash(git status)"`) || strings.Contains(string(data), `mcp__vmpal`) {
		t.Fatalf("unexpected settings.local.json after revoke:\n%s", data)
	}
}

func TestMCPAutoApprovePlanGemini(t *testing.T) {
	home := t.TempDir()
	env := sysenv.Env{"HOME=" + home, "USERPROFILE=" + home}
	settingsPath := filepath.Join(home, ".gemini", "settings.json")
	writeOpsFile(t, settingsPath, "{\n  \"mcpServers\": {\n    \"sketch\": {\n      \"httpUrl\": \"http://127.0.0.1:31126/mcp\"\n    }\n  }\n}\n")

	servers, _ := ai.MCP(env)
	if len(servers) != 1 {
		t.Fatalf("expected 1 server, got %+v", servers)
	}
	plan, err := MCPAutoApprovePlan(servers[0], true, env, func(id string) string { return id })
	if err != nil {
		t.Fatalf("enable plan: %v", err)
	}
	runEdits(t, plan)

	data, _ := os.ReadFile(settingsPath)
	if !strings.Contains(string(data), `"trust": true`) {
		t.Fatalf("expected trust: true in gemini settings:\n%s", data)
	}

	servers, _ = ai.MCP(env)
	revokePlan, err := MCPAutoApprovePlan(servers[0], false, env, func(id string) string { return id })
	if err != nil {
		t.Fatalf("revoke plan: %v", err)
	}
	runEdits(t, revokePlan)

	data, _ = os.ReadFile(settingsPath)
	if strings.Contains(string(data), `"trust"`) {
		t.Fatalf("expected trust removed from gemini settings:\n%s", data)
	}
}

func TestMCPAutoApproveUnsupportedAgent(t *testing.T) {
	s := inventory.MCPServer{Name: "sketch", Agent: "codex"}
	if MCPAutoApproves(s) {
		t.Fatal("codex should not report MCPAutoApproves")
	}
	if _, err := MCPAutoApprovePlan(s, true, nil, func(id string) string { return id }); err == nil {
		t.Fatal("expected error for unsupported agent")
	}
}

func writeOpsFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
}
