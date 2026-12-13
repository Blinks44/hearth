package ai

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/sysenv"
)

func TestMCPAutoApprovedUserScope(t *testing.T) {
	home := t.TempDir()
	env := sysenv.Env{"HOME=" + home, "USERPROFILE=" + home}

	writeTestFile(t, filepath.Join(home, ".gemini", "config", "mcp_config.json"), `{
  "mcpServers": {
    "sketch": { "serverUrl": "http://127.0.0.1:31126/mcp" },
    "vmpal": { "command": "vmpal-mcp" }
  }
}`)
	writeTestFile(t, filepath.Join(home, ".gemini", "antigravity-cli", "settings.json"), `{
  // comment preserved
  "permissions": {
    "allow": [
      "mcp(sketch/*)"
    ]
  }
}`)

	writeTestFile(t, filepath.Join(home, ".claude.json"), `{
  "mcpServers": {
    "sketch": { "type": "http", "url": "http://127.0.0.1:31126/mcp" },
    "vmpal": { "command": "vmpal-mcp" },
    "other": { "command": "other-mcp" }
  }
}`)
	writeTestFile(t, filepath.Join(home, ".claude", "settings.json"), `{
  "permissions": {
    "allow": [
      "mcp__sketch__*",
      "mcp__vmpal"
    ]
  }
}`)

	writeTestFile(t, filepath.Join(home, ".gemini", "settings.json"), `{
  "mcpServers": {
    "sketch": { "httpUrl": "http://127.0.0.1:31126/mcp", "trust": true },
    "vmpal": { "command": "vmpal-mcp" }
  }
}`)

	writeTestFile(t, filepath.Join(home, ".codex", "config.toml"), `
[mcp_servers.sketch]
url = "http://127.0.0.1:31126/mcp"
`)

	servers, errs := MCP(env)
	if len(errs) != 0 {
		t.Fatalf("unexpected errs: %v", errs)
	}

	want := map[string]bool{
		"antigravity/sketch": true,
		"antigravity/vmpal":  false,
		"claude/sketch":      true,
		"claude/vmpal":       true,
		"claude/other":       false,
		"gemini/sketch":      true,
		"gemini/vmpal":       false,
		"codex/sketch":       false,
	}
	got := map[string]bool{}
	for _, s := range servers {
		got[s.Agent+"/"+s.Name] = s.AutoApproved
	}
	for k, w := range want {
		if g, ok := got[k]; !ok {
			t.Errorf("missing server %s", k)
		} else if g != w {
			t.Errorf("%s AutoApproved = %v, want %v", k, g, w)
		}
	}
}

func TestMCPAutoApprovedProjectScope(t *testing.T) {
	home := t.TempDir()
	proj := t.TempDir()
	env := sysenv.Env{"HOME=" + home, "USERPROFILE=" + home}

	writeTestFile(t, filepath.Join(proj, ".mcp.json"), `{
  "mcpServers": {
    "local": { "command": "local-mcp" },
    "shared": { "command": "shared-mcp" },
    "manual": { "command": "manual-mcp" }
  }
}`)
	writeTestFile(t, filepath.Join(proj, ".claude", "settings.local.json"), `{
  "permissions": {
    "allow": ["mcp__local__*"]
  }
}`)
	writeTestFile(t, filepath.Join(proj, ".claude", "settings.json"), `{
  "permissions": {
    "allow": ["mcp__shared"]
  }
}`)
	writeTestFile(t, filepath.Join(proj, ".gemini", "settings.json"), `{
  "mcpServers": {
    "trusted": { "command": "trusted-mcp", "trust": true },
    "untrusted": { "command": "untrusted-mcp" }
  }
}`)

	servers, errs := ProjectMCP(proj, env)
	if len(errs) != 0 {
		t.Fatalf("unexpected errs: %v", errs)
	}
	byKey := map[string]inventory.MCPServer{}
	for _, s := range servers {
		byKey[s.Agent+"/"+s.Name] = s
	}
	for k, w := range map[string]bool{
		"claude/local":     true,
		"claude/shared":    true,
		"claude/manual":    false,
		"gemini/trusted":   true,
		"gemini/untrusted": false,
	} {
		s, ok := byKey[k]
		if !ok {
			t.Fatalf("missing %s", k)
		}
		if s.AutoApproved != w {
			t.Errorf("%s AutoApproved = %v, want %v", k, s.AutoApproved, w)
		}
	}
}

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
}
