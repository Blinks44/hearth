package ops

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Blinks44/hearth/internal/blueprint"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/skillcatalog"
	"github.com/Blinks44/hearth/internal/sysenv"
)

func TestBlueprintPlanCompositeAndChainedMCP(t *testing.T) {
	home := t.TempDir()
	env := sysenv.Env{"HOME=" + home, "USERPROFILE=" + home}

	bp := blueprint.Blueprint{
		Version: blueprint.CurrentVersion,
		Runtimes: []blueprint.RuntimeSpec{
			{ID: "node", Version: "22.12", Manager: "mise"},
			{ID: "go", Version: "1.26", Manager: "mise"},
		},
		CLI: []string{"ripgrep"},
		Editors: map[string][]string{
			"vscode": {"golang.go", "dbaeumer.vscode-eslint"},
		},
		AI: &blueprint.AISpec{
			Skills: []blueprint.SkillSpec{
				{Name: "cached-skill", Agents: []string{"cursor"}},
				{Name: "uncached-skill", Agents: []string{"cursor"}},
			},
			MCP: []blueprint.MCPSpec{
				{
					Name:        "github",
					Transport:   "stdio",
					Command:     "npx",
					Args:        []string{"-y", "@modelcontextprotocol/server-github"},
					RequiredEnv: []string{"GITHUB_TOKEN"},
					Agents:      []string{"cursor"},
				},
				{
					Name:        "context7",
					Transport:   "stdio",
					Command:     "npx",
					Args:        []string{"-y", "@upstash/context7-mcp"},
					RequiredEnv: []string{"CONTEXT7_KEY"},
					Agents:      []string{"cursor"},
				},
			},
			Instructions: &blueprint.InstructionsSpec{
				SharedAgentsMD: true,
				Agents:         []string{"cursor"},
			},
		},
	}

	snap := &inventory.Snapshot{
		Tools: []inventory.ToolState{
			{
				Tool: "node",
				Installations: []inventory.Installation{
					{Tool: "node", Version: "20.18.0", OnPath: 1, Source: inventory.Source{Kind: inventory.KindVersionManager, Manager: "mise"}},
				},
			},
			{
				Tool: "editors",
				Editors: &inventory.EditorsState{
					Editors: []inventory.Editor{
						{ID: "vscode", Name: "VS Code", App: "/Applications/VSCode.app", CommandPath: "/usr/local/bin/code"},
					},
				},
			},
		},
		Agents: []inventory.Agent{{ID: "cursor"}},
	}

	diff := blueprint.Diff(bp, snap, blueprint.DiffInput{
		GOOS:     "darwin",
		Managers: []inventory.PackageManager{{ID: "brew", Path: "/opt/homebrew/bin/brew"}},
	})

	cachedSkill := skillcatalog.Skill{
		Name:       "cached-skill",
		Dir:        "cached-skill",
		Repository: "example/skills",
		Commit:     "0123456789abcdef0123456789abcdef01234567",
		Files: []skillcatalog.File{
			{Path: "SKILL.md", Data: []byte("---\nname: cached-skill\ndescription: test\n---\n# Test\n")},
		},
	}

	plan, summary, err := BlueprintPlan(BlueprintApplyInput{
		Diff:           diff,
		Selected:       diff.DefaultSelection(),
		ManagerChoices: diff.DefaultManagers(),
		Setup: Setup{
			Have:     map[string]bool{"homebrew": true, "mise": true},
			GOOS:     "darwin",
			Managers: []inventory.PackageManager{{ID: "brew", Path: "/opt/homebrew/bin/brew"}},
			Title:    func(id string) string { return id },
		},
		Env:           env,
		Editors:       snap.Tools[1].Editors.Editors,
		Agents:        snap.Agents,
		CatalogSkills: []skillcatalog.Skill{cachedSkill},
		AgentName:     func(id string) string { return id },
	})
	if err != nil {
		t.Fatalf("BlueprintPlan failed: %v", err)
	}

	if len(plan.Steps) == 0 {
		t.Fatalf("expected non-empty plan steps")
	}
	if !slices.Contains(summary.ManualSkills, "uncached-skill") {
		t.Errorf("expected uncached-skill in ManualSkills, got %+v", summary.ManualSkills)
	}
	if len(summary.RequiredEnv) != 2 {
		t.Errorf("expected 2 RequiredEnv hints, got %+v", summary.RequiredEnv)
	}

	// Verify editor extension steps carry undo commands.
	extSteps := 0
	for _, st := range plan.Steps {
		if len(st.Argv) == 3 && st.Argv[1] == "--install-extension" {
			extSteps++
			if st.Undo == nil || len(st.Undo.Argv) != 3 || st.Undo.Argv[1] != "--uninstall-extension" {
				t.Errorf("extension step missing uninstall undo: %+v", st)
			}
		}
	}
	if extSteps != 2 {
		t.Errorf("expected 2 editor extension install steps, got %d", extSteps)
	}

	// Verify chained MCP edits into ~/.cursor/mcp.json keep BOTH servers and use ${VAR} placeholders.
	cursorPath := filepath.Join(home, ".cursor", "mcp.json")
	var mcpEdits []*FileEdit
	for _, st := range plan.Steps {
		if st.Edit != nil && st.Edit.Path == cursorPath {
			mcpEdits = append(mcpEdits, st.Edit)
		}
	}
	if len(mcpEdits) != 2 {
		t.Fatalf("expected 2 chained MCP edits for %s, got %d", cursorPath, len(mcpEdits))
	}
	if mcpEdits[1].Before != mcpEdits[0].After {
		t.Errorf("second MCP edit does not chain from first edit's After")
	}
	var parsed map[string]map[string]map[string]any
	if err := json.Unmarshal([]byte(mcpEdits[1].After), &parsed); err != nil {
		t.Fatalf("final cursor mcp.json invalid JSON: %v\n%s", err, mcpEdits[1].After)
	}
	servers := parsed["mcpServers"]
	if servers["github"] == nil || servers["context7"] == nil {
		t.Fatalf("chained MCP edits lost a server: %s", mcpEdits[1].After)
	}
	if !strings.Contains(mcpEdits[1].After, "${GITHUB_TOKEN}") || !strings.Contains(mcpEdits[1].After, "${CONTEXT7_KEY}") {
		t.Errorf("expected ${VAR} placeholders in MCP config: %s", mcpEdits[1].After)
	}

	// Execute only the file-based steps (skill + MCP + instructions) to verify real disk execution.
	var fileSteps []Step
	for _, st := range plan.Steps {
		if st.Edit != nil || st.Skill != nil || st.Instructions != nil {
			fileSteps = append(fileSteps, st)
		}
	}
	if len(fileSteps) < 4 {
		t.Fatalf("expected skill + 2 MCP + instructions file steps, got %d", len(fileSteps))
	}
	filePlan := Plan{Title: "file-only", Steps: fileSteps}
	state := Execute(context.Background(), nil, filePlan, io.Discard, func(State) {})
	if state.Phase != Succeeded {
		t.Fatalf("Execute failed: phase=%v err=%q", state.Phase, state.Err)
	}
	if _, err := os.Stat(cursorPath); err != nil {
		t.Errorf("cursor mcp.json not written: %v", err)
	}
	if _, err := os.Stat(filepath.Join(home, ".agents", "AGENTS.md")); err != nil {
		t.Errorf("shared AGENTS.md not created: %v", err)
	}
	if _, err := os.Stat(filepath.Join(home, ".agents", "skills", "cached-skill", "SKILL.md")); err != nil {
		t.Errorf("cached skill not installed: %v", err)
	}
}
