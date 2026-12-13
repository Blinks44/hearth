package ui

import (
	"testing"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/locales"
)

func TestMCPAutoApprovedBadge(t *testing.T) {
	a := NewApp()
	snap := aiSnapshot()
	snap.MCP = append(snap.MCP, inventory.MCPServer{
		Name:         "sketch",
		Agent:        "antigravity",
		File:         "/tmp/mcp_config.json",
		Transport:    "http",
		URL:          "http://127.0.0.1:31126/mcp",
		AutoApproved: true,
	})
	a.Snapshot = snap
	a.mcpChosen = "\x00sketch"

	tt := openAI(t, a, mcpPage)
	hasTexts(t, tt, "sketch", locales.McpAutoApprovedTag())
}
