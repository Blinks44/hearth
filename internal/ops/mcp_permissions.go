package ops

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/tailscale/hujson"

	"github.com/Blinks44/hearth/internal/ai"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/locales"
)

// MCPAutoApproves reports whether Hearth can toggle per-server MCP
// auto-approval for s's agent.
func MCPAutoApproves(s inventory.MCPServer) bool {
	if !ai.MCPAutoApproveSupported(s.Agent) {
		return false
	}
	if s.Agent == "gemini" && s.File == "" {
		return false
	}
	return true
}

// MCPAutoApprovePlan returns a plan that enables or revokes per-server MCP
// auto-approval for s in its agent's settings file. It reads the disk: call it
// in the background.
func MCPAutoApprovePlan(s inventory.MCPServer, allow bool, env sysenv.Env, names func(string) string) (Plan, error) {
	title := names(s.Agent)
	if !MCPAutoApproves(s) {
		return Plan{}, errors.New(locales.McpNoAutoApprove(title))
	}
	var steps []Step
	switch s.Agent {
	case "gemini":
		path := s.File
		before, isNew, err := readText(path)
		if err != nil {
			return Plan{}, err
		}
		if isNew {
			return Plan{}, errors.New(locales.McpCheckMissing(s.Name, title))
		}
		var after string
		if allow {
			after, err = JSONSet(before, []string{"mcpServers", s.Name, "trust"}, json.RawMessage("true"))
		} else {
			after, err = JSONDelete(before, []string{"mcpServers", s.Name, "trust"})
		}
		if err != nil {
			return Plan{}, fmt.Errorf("%s: %w", path, err)
		}
		def, _ := readDef(s)
		steps = []Step{{Edit: &FileEdit{
			Path:   path,
			Before: before,
			After:  after,
			Hide:   secrets(def, s),
		}}}
	case "antigravity", "claude":
		var err error
		steps, err = permissionAllowSteps(s, allow, env, title)
		if err != nil {
			return Plan{}, err
		}
	default:
		return Plan{}, errors.New(locales.McpNoAutoApprove(title))
	}

	p := Plan{
		Title: locales.McpRequireConfirmTitle(s.Name, title),
		Why:   locales.McpRequireConfirmWhy(s.Name, title),
		Steps: steps,
	}
	if allow {
		p.Title = locales.McpAutoApproveTitle(s.Name, title)
		p.Why = locales.McpAutoApproveWhy(s.Name, title)
	}
	p.Changes = []string{p.Title}
	p.Verify = func(context.Context) (string, error) {
		found, ok := findServer(readServers(env, s.Project), s.Agent, s.Name, s.Project)
		if !ok || found.AutoApproved != allow {
			return "", errors.New(locales.McpCheckAutoApprove(s.Name, title))
		}
		if allow {
			return locales.McpCheckAutoApproved(s.Name, title), nil
		}
		return locales.McpCheckConfirmRequired(s.Name, title), nil
	}
	return p, nil
}

func permissionAllowSteps(s inventory.MCPServer, allow bool, env sysenv.Env, title string) ([]Step, error) {
	if allow {
		path := ai.MCPPermissionFile(s.Agent, env, s.Project)
		if path == "" {
			return nil, errors.New(locales.McpNoAutoApprove(title))
		}
		before, isNew, err := readText(path)
		if err != nil {
			return nil, err
		}
		source := before
		if isNew || strings.TrimSpace(before) == "" {
			source = "{}\n"
		}
		rules, err := readPermissionsAllow(source)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		if !slices.ContainsFunc(rules, func(r string) bool { return ai.MatchesMCPAllowRule(s.Agent, s.Name, r) }) {
			rules = append(rules, ai.MCPAllowRule(s.Agent, s.Name))
		}
		raw, err := json.Marshal(rules)
		if err != nil {
			return nil, err
		}
		after, err := JSONSet(source, []string{"permissions", "allow"}, raw)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		return []Step{{Edit: &FileEdit{Path: path, Before: before, After: after, New: isNew}}}, nil
	}

	var steps []Step
	for _, path := range ai.MCPPermissionReadFiles(s.Agent, env, s.Project) {
		before, isNew, err := readText(path)
		if err != nil {
			return nil, err
		}
		if isNew || strings.TrimSpace(before) == "" {
			continue
		}
		rules, err := readPermissionsAllow(before)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		filtered := make([]string, 0, len(rules))
		changed := false
		for _, r := range rules {
			if ai.MatchesMCPAllowRule(s.Agent, s.Name, r) {
				changed = true
				continue
			}
			filtered = append(filtered, r)
		}
		if !changed {
			continue
		}
		raw, err := json.Marshal(filtered)
		if err != nil {
			return nil, err
		}
		after, err := JSONSet(before, []string{"permissions", "allow"}, raw)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		steps = append(steps, Step{Edit: &FileEdit{Path: path, Before: before, After: after}})
	}
	if len(steps) == 0 {
		return nil, errors.New(locales.McpCheckAutoApprove(s.Name, title))
	}
	return steps, nil
}

func readPermissionsAllow(text string) ([]string, error) {
	std, err := hujson.Standardize([]byte(text))
	if err != nil {
		return nil, fmt.Errorf("read JSON: %w", err)
	}
	var cfg struct {
		Permissions struct {
			Allow []string `json:"allow"`
		} `json:"permissions"`
	}
	if err := json.Unmarshal(std, &cfg); err != nil {
		return nil, fmt.Errorf("read JSON: %w", err)
	}
	return cfg.Permissions.Allow, nil
}
