package ai

import (
	"encoding/json"
	"slices"
	"strings"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/store"
)

const (
	// defaultTokensPerTool is a conservative fallback when a tool has no
	// InputSchema or when estimating from a server check lacking byte counts.
	defaultTokensPerTool = 140
)

func estimateToolTokens(t *mcpsdk.Tool) int {
	if t == nil {
		return 0
	}
	n := len(t.Name) + len(t.Description) + 24
	if t.InputSchema != nil {
		if b, err := json.Marshal(t.InputSchema); err == nil {
			n += len(b)
		}
	}
	tok := max((n+3)/4, 24)
	return tok
}

// MCPCheckSummary holds cached check numbers for one MCP server name so
// profile switching can display active tool counts and approximate schema tokens.
type MCPCheckSummary struct {
	Tools        int
	SchemaTokens int
}

// MCPProfileStats summarizes active vs total MCP servers, tools, and approximate
// schema tokens (plus tokens saved compared to enabling all servers).
type MCPProfileStats struct {
	ActiveServers int
	TotalServers  int
	ActiveTools   int
	ActiveTokens  int
	SavedTokens   int
	HasChecks     bool
}

// ComputeMCPProfileStats aggregates server counts, tool counts, and estimated
// schema token usage across distinct MCP server names.
// checks maps server name (lowercase) -> MCPCheckSummary.
func ComputeMCPProfileStats(servers []inventory.MCPServer, checks map[string]MCPCheckSummary) MCPProfileStats {
	type srvState struct {
		enabled bool
		tools   int
		tokens  int
		checked bool
	}
	byName := map[string]*srvState{}
	for _, s := range servers {
		key := strings.ToLower(strings.TrimSpace(s.Name))
		if key == "" {
			continue
		}
		st := byName[key]
		if st == nil {
			st = &srvState{}
			byName[key] = st
		}
		if !s.Disabled {
			st.enabled = true
		}
		if ch, ok := checks[key]; ok {
			st.checked = true
			if ch.Tools > st.tools {
				st.tools = ch.Tools
			}
			tok := ch.SchemaTokens
			if tok == 0 && ch.Tools > 0 {
				tok = ch.Tools * defaultTokensPerTool
			}
			if tok > st.tokens {
				st.tokens = tok
			}
		}
	}

	var stats MCPProfileStats
	stats.TotalServers = len(byName)
	totalTokens := 0
	for _, st := range byName {
		if st.checked {
			stats.HasChecks = true
		}
		totalTokens += st.tokens
		if st.enabled {
			stats.ActiveServers++
			stats.ActiveTools += st.tools
			stats.ActiveTokens += st.tokens
		}
	}
	if totalTokens > stats.ActiveTokens {
		stats.SavedTokens = totalTokens - stats.ActiveTokens
	}
	return stats
}

// ProfileIncludesServer reports whether profile enables serverName (case-insensitive).
func ProfileIncludesServer(p store.MCPProfile, serverName string) bool {
	for _, s := range p.Servers {
		if strings.EqualFold(strings.TrimSpace(s), strings.TrimSpace(serverName)) {
			return true
		}
	}
	return false
}

// ProfileMatchesAgent reports whether profile targets agentID (empty Agents targets all).
func ProfileMatchesAgent(p store.MCPProfile, agentID string) bool {
	if len(p.Agents) == 0 {
		return true
	}
	return slices.ContainsFunc(p.Agents, func(a string) bool {
		return strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(agentID))
	})
}
