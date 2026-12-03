package ai

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"
	"github.com/tailscale/hujson"
	"go.yaml.in/yaml/v3"
)

// unmarshalJSONC parses standard JSON as well as JSONC (comments and trailing
// commas) used by editor and AI agent config files.
func unmarshalJSONC(data []byte, v any) error {
	if std, err := hujson.Standardize(slices.Clone(data)); err == nil {
		data = std
	}
	return json.Unmarshal(data, v)
}

// readConfiguredModel reads the user's configured default model for an agent
// from its primary settings file, returning "" when unset or unreadable.
func readConfiguredModel(agentID, dir, home string) string {
	switch agentID {
	case "claude":
		return readJSONModel(resolve("settings.json", dir, home), "model")
	case "codex":
		return readTOMLModel(resolve("config.toml", dir, home), "model")
	case "gemini":
		return readJSONModel(resolve("settings.json", dir, home), "model.name", "model")
	case "antigravity":
		return readJSONModel(resolve("settings.json", dir, home), "model.name", "model")
	case "copilot":
		return readJSONModel(resolve("settings.json", dir, home), "model")
	case "cursor":
		return readJSONModel(resolve("cli-config.json", dir, home), "model", "defaultModel")
	case "opencode":
		return readJSONModel(resolve("opencode.json", dir, home), "model")
	case "grok":
		return readTOMLModel(resolve("config.toml", dir, home), "model", "default_model")
	case "kimi":
		return readTOMLModel(resolve("config.toml", dir, home), "default_model", "model")
	case "aider":
		return readYAMLModel(resolve("~/.aider.conf.yml", dir, home), "model")
	}
	return ""
}

func readJSONModel(path string, keys ...string) string {
	if path == "" {
		return ""
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	var root map[string]any
	if err := unmarshalJSONC(data, &root); err != nil {
		return ""
	}
	for _, key := range keys {
		if v := lookupNestedString(root, strings.Split(key, ".")); v != "" {
			return v
		}
	}
	return ""
}

func readTOMLModel(path string, keys ...string) string {
	if path == "" {
		return ""
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	var root map[string]any
	if _, err := toml.Decode(string(data), &root); err != nil {
		return ""
	}
	for _, key := range keys {
		if v := lookupNestedString(root, strings.Split(key, ".")); v != "" {
			return v
		}
	}
	return ""
}

func readYAMLModel(path string, keys ...string) string {
	if path == "" {
		return ""
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	var root map[string]any
	if err := yaml.Unmarshal(data, &root); err != nil {
		return ""
	}
	for _, key := range keys {
		if v := lookupNestedString(root, strings.Split(key, ".")); v != "" {
			return v
		}
	}
	return ""
}

func lookupNestedString(m map[string]any, parts []string) string {
	cur := any(m)
	for _, part := range parts {
		obj, ok := cur.(map[string]any)
		if !ok {
			return ""
		}
		cur, ok = obj[part]
		if !ok {
			return ""
		}
	}
	s, ok := cur.(string)
	if !ok {
		return ""
	}
	return strings.TrimSpace(s)
}

// AgentCommand returns the primary CLI command name for launching an agent in
// a terminal, or "" if the agent is unknown.
func AgentCommand(id string) string {
	for _, a := range agents {
		if a.id == id && len(a.commands) > 0 {
			return a.commands[0]
		}
	}
	return ""
}

// AgentLaunchArgv returns the command argv to launch an agent interactively in
// a terminal, preferring the resolved terminal binary path when available.
// macOS .app bundles are GUI applications and return nil.
func AgentLaunchArgv(id, binPath string) []string {
	if trimmed := strings.TrimSpace(binPath); trimmed != "" {
		clean := filepath.Clean(trimmed)
		if strings.HasSuffix(strings.ToLower(clean), ".app") {
			return nil
		}
		return []string{clean}
	}
	if cmd := AgentCommand(id); cmd != "" {
		return []string{cmd}
	}
	return nil
}
