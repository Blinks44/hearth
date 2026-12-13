package ai

import (
	"os"
	"path/filepath"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/sysenv"
)

// MCPAutoApproveSupported reports whether Hearth knows how to read and write
// per-server MCP auto-approval settings for the given agent.
func MCPAutoApproveSupported(agent string) bool {
	switch agent {
	case "antigravity", "claude", "gemini":
		return true
	default:
		return false
	}
}

// MCPAllowRule returns the canonical permissions.allow rule that auto-approves
// all tools of server for agent. Returns "" for agents that do not use allow
// rule arrays (such as Gemini CLI, which uses a per-server "trust" boolean).
func MCPAllowRule(agent, server string) string {
	switch agent {
	case "antigravity":
		return "mcp(" + server + "/*)"
	case "claude":
		return "mcp__" + server + "__*"
	default:
		return ""
	}
}

// MatchesMCPAllowRule reports whether rule in agent's permissions.allow list
// grants server-wide auto-approval for server.
func MatchesMCPAllowRule(agent, server, rule string) bool {
	switch agent {
	case "antigravity":
		return rule == "mcp("+server+"/*)"
	case "claude":
		return rule == "mcp__"+server+"__*" || rule == "mcp__"+server
	default:
		return false
	}
}

// MCPPermissionFile returns the settings file Hearth edits to toggle MCP
// auto-approval for agent in the given scope (project == "" for user scope).
func MCPPermissionFile(agent string, env sysenv.Env, project string) string {
	switch agent {
	case "antigravity":
		d := agentSettingsDir("antigravity", env)
		if d == "" {
			return ""
		}
		return filepath.Join(d, "settings.json")
	case "claude":
		if project != "" {
			return filepath.Join(project, ".claude", "settings.local.json")
		}
		d := agentSettingsDir("claude", env)
		if d == "" {
			return ""
		}
		return filepath.Join(d, "settings.json")
	case "gemini":
		return MCPFile("gemini", env, project)
	default:
		return ""
	}
}

// MCPPermissionReadFiles returns the settings files that can hold
// permissions.allow entries effective for agent in the given scope, ordered
// from most specific to most general.
func MCPPermissionReadFiles(agent string, env sysenv.Env, project string) []string {
	switch agent {
	case "antigravity":
		if p := MCPPermissionFile("antigravity", env, ""); p != "" {
			return []string{p}
		}
	case "claude":
		var out []string
		if project != "" {
			out = append(out,
				filepath.Join(project, ".claude", "settings.local.json"),
				filepath.Join(project, ".claude", "settings.json"),
			)
		}
		if p := MCPPermissionFile("claude", env, ""); p != "" {
			out = append(out, p)
		}
		return out
	}
	return nil
}

func agentSettingsDir(id string, env sysenv.Env) string {
	home := homeDir(env)
	for _, a := range agents {
		if a.id == id {
			return dir(a.dir, env, home)
		}
	}
	return ""
}

// markAutoApproved inspects agent settings files and sets AutoApproved on
// servers whose tools are allowed without confirmation prompts.
func markAutoApproved(servers []inventory.MCPServer, env sysenv.Env) {
	if len(servers) == 0 {
		return
	}
	cache := map[string][]string{}
	readRules := func(path string) []string {
		if rules, ok := cache[path]; ok {
			return rules
		}
		rules := readPermissionAllowRules(path)
		cache[path] = rules
		return rules
	}
	for i := range servers {
		s := &servers[i]
		if s.AutoApproved || (s.Agent != "antigravity" && s.Agent != "claude") {
			continue
		}
		for _, path := range MCPPermissionReadFiles(s.Agent, env, s.Project) {
			for _, rule := range readRules(path) {
				if MatchesMCPAllowRule(s.Agent, s.Name, rule) {
					s.AutoApproved = true
					break
				}
			}
			if s.AutoApproved {
				break
			}
		}
	}
}

func readPermissionAllowRules(path string) []string {
	if path == "" {
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var cfg struct {
		Permissions struct {
			Allow []string `json:"allow"`
		} `json:"permissions"`
	}
	if err := unmarshalJSONC(data, &cfg); err != nil {
		return nil
	}
	return cfg.Permissions.Allow
}
