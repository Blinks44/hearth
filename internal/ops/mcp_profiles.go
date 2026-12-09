package ops

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/Blinks44/hearth/internal/ai"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/store"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/locales"
)

// ErrMCPProfileUpToDate reports that applying an MCP profile requires no edits
// to toggleable agent config files.
var ErrMCPProfileUpToDate = errors.New("mcp profile already matches config files")

type mcpProfileToggle struct {
	server inventory.MCPServer
	wantOn bool
}

// ApplyMCPProfilePlan builds a single reviewed plan that enables servers listed
// in profile.Servers and disables other toggleable user-level servers across
// agents matching profile.Agents. The built-in "hearth" server is never disabled
// by a profile (it has its own kill-switch). Agents without a native config
// toggle are left untouched and noted in Plan.Notes.
func ApplyMCPProfilePlan(
	profile store.MCPProfile,
	all []inventory.MCPServer,
	env sysenv.Env,
	names func(string) string,
) (Plan, error) {
	byFile := map[string][]mcpProfileToggle{}
	var skippedAgents []string
	var expected []mcpProfileToggle

	for _, s := range all {
		if s.Project != "" || s.Name == "hearth" {
			continue
		}
		if !ai.ProfileMatchesAgent(profile, s.Agent) {
			continue
		}
		wantOn := ai.ProfileIncludesServer(profile, s.Name)
		if wantOn != s.Disabled {
			// Already in desired state.
			continue
		}
		if !MCPToggles(s) {
			title := names(s.Agent)
			if !slices.Contains(skippedAgents, title) {
				skippedAgents = append(skippedAgents, title)
			}
			continue
		}
		toggle := mcpProfileToggle{server: s, wantOn: wantOn}
		byFile[s.File] = append(byFile[s.File], toggle)
		expected = append(expected, toggle)
	}

	if len(byFile) == 0 {
		return Plan{}, ErrMCPProfileUpToDate
	}

	p := Plan{
		Title: locales.McpProfileApplyTitle(profile.Name),
		Why:   locales.McpProfileApplyWhy(profile.Name),
	}
	if len(skippedAgents) > 0 {
		slices.Sort(skippedAgents)
		p.Notes = append(p.Notes, Note{
			Text: locales.McpProfileUntoggleableNote(strings.Join(skippedAgents, ", ")),
		})
	}

	for _, path := range slices.Sorted(maps.Keys(byFile)) {
		before, _, err := readText(path)
		if err != nil {
			return Plan{}, err
		}
		after := before
		var hide []string
		for _, t := range byFile[path] {
			s := t.server
			switch {
			case formatOf(s.Agent, s.File) == mcpTOML:
				after, err = setTOMLRaw(after, serverTable(s.Name), "enabled", strconv.FormatBool(t.wantOn))
			case s.Agent == "antigravity":
				after, err = JSONSet(after, []string{"mcpServers", s.Name, "disabled"}, json.RawMessage(strconv.FormatBool(!t.wantOn)))
			default:
				after, err = JSONSet(after, []string{"mcp", s.Name, "enabled"}, json.RawMessage(strconv.FormatBool(t.wantOn)))
			}
			if err != nil {
				return Plan{}, fmt.Errorf("%s: %w", path, err)
			}
			def, _ := readDef(s)
			hide = append(hide, secrets(def, s)...)
			hide = hideMCPFile(s.Agent, before, hide)
			prefix := "− "
			if t.wantOn {
				prefix = "+ "
			}
			p.Changes = append(p.Changes, prefix+s.Name+" · "+names(s.Agent))
		}
		p.Steps = append(p.Steps, Step{
			Edit: &FileEdit{Path: path, Before: before, After: after, Hide: hide},
		})
	}

	p.Verify = func(context.Context) (string, error) {
		current := readServers(env, "")
		for _, t := range expected {
			found, ok := findServer(current, t.server.Agent, t.server.Name, "")
			if !ok || found.Disabled == t.wantOn {
				return "", errors.New(locales.McpProfileVerifyFailed(profile.Name))
			}
		}
		return locales.McpProfileVerified(profile.Name), nil
	}
	return p, nil
}
