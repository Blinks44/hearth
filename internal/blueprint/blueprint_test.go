package blueprint

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/Blinks44/hearth/internal/catalog"
	"github.com/Blinks44/hearth/internal/inventory"
)

func TestExportPrivacyInvariant(t *testing.T) {
	// Populate a snapshot with every class of sensitive value: API tokens,
	// passwords in URLs, Bearer headers, emails, home/absolute paths on
	// macOS/Linux/Windows, PlainEnv/PlainHeaders, KeychainSecrets, Hidden.
	snap := &inventory.Snapshot{
		Tools: []inventory.ToolState{
			{
				Tool: "node",
				Installations: []inventory.Installation{
					{
						Tool: "node", Version: "22.12.0",
						Path:   "/Users/alice/.local/share/mise/installs/node/22.12.0/bin/node",
						OnPath: 1,
						Source: inventory.Source{Kind: inventory.KindVersionManager, Manager: "mise"},
					},
				},
			},
			{
				Tool: "docker",
				Docker: &inventory.DockerState{
					Engines: []inventory.DockerEngine{{Name: "Colima", Path: "/opt/homebrew/bin/colima"}},
				},
			},
			{
				Tool: "editors",
				Editors: &inventory.EditorsState{
					Editors: []inventory.Editor{
						{
							ID:          "vscode",
							Name:        "VS Code",
							App:         "/Applications/Visual Studio Code.app",
							CommandPath: "/usr/local/bin/code",
							Installed:   []string{"golang.go", "/Users/alice/bad-path", "dbaeumer.vscode-eslint"},
						},
					},
				},
			},
		},
		Agents: []inventory.Agent{
			{
				ID: "claude",
				Instructions: &inventory.GlobalInstructions{
					Shared: inventory.InstructionFile{Path: "/Users/alice/.agents/AGENTS.md", Exists: true},
					Native: inventory.InstructionFile{Path: "/Users/alice/.claude/CLAUDE.md", Exists: true, Link: true},
					State:  "linked",
				},
			},
		},
		Skills: []inventory.Skill{
			{
				Name: "golang-testing",
				Dir:  "/Users/alice/.agents/skills/golang-testing",
				Paths: []inventory.SkillPath{
					{Path: "/Users/alice/.claude/skills/golang-testing", Agents: []string{"claude"}},
				},
			},
			{
				Name:    "project-only-secret",
				Project: "/Users/alice/work/private-repo",
			},
			{
				Name:   "synced-org-skill",
				Synced: true,
			},
		},
		MCP: []inventory.MCPServer{
			{
				Name:      "github",
				Agent:     "claude",
				File:      "/Users/alice/.claude.json",
				Transport: "stdio",
				Command:   "/Users/alice/.local/bin/npx",
				Args: []string{
					"-y",
					"@modelcontextprotocol/server-github",
					"--token", "ghp_1234567890abcdef1234567890abcdef1234",
					"--api-key=sk-proj-secretvalue1234567890",
					"--workspace=/Users/alice/work/company-secret",
					`C:\Users\bob\Documents\private`,
					"alice@company.com",
					"postgres://admin:supersecret@db.internal:5432/prod?api_key=secret12345",
					inventory.Hidden,
				},
				Env:             []string{"GITHUB_TOKEN"},
				PlainEnv:        []string{"OPENAI_API_KEY"},
				KeychainSecrets: []string{"DB_PASSWORD"},
				PlainArgs:       true,
			},
			{
				Name:         "remote-api",
				Agent:        "cursor",
				Transport:    "http",
				URL:          "https://alice:topsecretpass@mcp.example.com/sse?token=ghp_1234567890abcdef1234567890abcdef1234&mode=readonly",
				Headers:      []string{"Authorization"},
				PlainHeaders: []string{"X-API-Key"},
			},
			{
				Name:      "project-mcp",
				Agent:     "claude",
				Project:   "/Users/alice/work/private-repo",
				Transport: "stdio",
				Command:   "node",
			},
		},
	}

	bp, stats := Export(snap, AllOptions())
	raw, err := Marshal(bp)
	if err != nil {
		t.Fatalf("Marshal failed: %v", err)
	}
	yamlText := string(raw)

	forbidden := []string{
		"alice",
		"bob",
		"company.com",
		"/Users/",
		`C:\Users\`,
		"ghp_",
		"sk-proj-",
		"supersecret",
		"topsecretpass",
		"secret12345",
		"private-repo",
		"bad-path",
		inventory.Hidden,
		"synced-org-skill",
		"project-mcp",
	}
	for _, bad := range forbidden {
		if strings.Contains(yamlText, bad) {
			t.Errorf("exported YAML leaked sensitive string %q:\n%s", bad, yamlText)
		}
	}

	if stats.SanitizedSecrets == 0 {
		t.Errorf("expected SanitizedSecrets > 0, got 0")
	}
	if stats.SanitizedPaths == 0 {
		t.Errorf("expected SanitizedPaths > 0, got 0")
	}

	// Verify safe content survived export.
	if len(bp.Runtimes) != 1 || bp.Runtimes[0].ID != "node" || bp.Runtimes[0].Version != "22.12" || bp.Runtimes[0].Manager != "mise" {
		t.Errorf("unexpected runtimes: %+v", bp.Runtimes)
	}
	if bp.Docker == nil || bp.Docker.Engine != "Colima" {
		t.Errorf("unexpected docker: %+v", bp.Docker)
	}
	if !slices.Equal(bp.Editors["vscode"], []string{"dbaeumer.vscode-eslint", "golang.go"}) {
		t.Errorf("unexpected vscode extensions: %+v", bp.Editors["vscode"])
	}
	if bp.AI == nil || len(bp.AI.MCP) != 2 {
		t.Fatalf("expected 2 exported MCP servers, got %+v", bp.AI)
	}
	gh := bp.AI.MCP[0]
	if gh.Name != "github" || gh.Command != "npx" {
		t.Errorf("unexpected github MCP: %+v", gh)
	}
	if !slices.Equal(gh.RequiredEnv, []string{"DB_PASSWORD", "GITHUB_TOKEN", "OPENAI_API_KEY"}) {
		t.Errorf("unexpected required_env: %+v", gh.RequiredEnv)
	}
	if !slices.Contains(gh.Args, "@modelcontextprotocol/server-github") {
		t.Errorf("safe package arg dropped: %+v", gh.Args)
	}
	remote := bp.AI.MCP[1]
	if remote.URL != "https://mcp.example.com/sse?mode=readonly" {
		t.Errorf("unexpected sanitized URL: %q", remote.URL)
	}
	if !slices.Equal(remote.RequiredHeaders, []string{"Authorization", "X-API-Key"}) {
		t.Errorf("unexpected required_headers: %+v", remote.RequiredHeaders)
	}
	if bp.AI.Instructions == nil || !bp.AI.Instructions.SharedAgentsMD {
		t.Errorf("expected shared instructions exported")
	}
}

func TestMarshalParseRoundTripAndLegacySet(t *testing.T) {
	bp := Blueprint{
		Version: CurrentVersion,
		Name:    "Backend Team",
		Runtimes: []RuntimeSpec{
			{ID: "node", Version: "22.12", Manager: "mise"},
			{ID: "go", Version: "1.26", Manager: "brew"},
		},
		CLI:    []string{"git", "ripgrep"},
		Docker: &DockerSpec{Engine: "Colima"},
		Editors: map[string][]string{
			"vscode": {"golang.go", "esbenp.prettier-vscode"},
		},
		AI: &AISpec{
			Skills: []SkillSpec{{Name: "golang-testing", Agents: []string{"claude"}}},
			MCP: []MCPSpec{{
				Name:        "github",
				Transport:   "stdio",
				Command:     "npx",
				Args:        []string{"-y", "@modelcontextprotocol/server-github"},
				RequiredEnv: []string{"GITHUB_TOKEN"},
			}},
			Instructions: &InstructionsSpec{SharedAgentsMD: true, Agents: []string{"claude"}},
		},
	}

	raw, err := Marshal(bp)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	parsed, err := Parse(raw)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if parsed.Version != 1 || parsed.Name != "Backend Team" || len(parsed.Runtimes) != 2 || len(parsed.CLI) != 2 {
		t.Fatalf("round-trip mismatch: %+v", parsed)
	}

	// Legacy hearth-set.json compatibility.
	legacy, err := catalog.MarshalSet([]string{"homebrew", "node", "git", "docker", "claude"})
	if err != nil {
		t.Fatalf("MarshalSet: %v", err)
	}
	fromLegacy, err := Parse(legacy)
	if err != nil {
		t.Fatalf("Parse legacy set: %v", err)
	}
	if len(fromLegacy.Runtimes) != 1 || fromLegacy.Runtimes[0].ID != "node" {
		t.Errorf("legacy runtimes: %+v", fromLegacy.Runtimes)
	}
	if !slices.Equal(fromLegacy.CLI, []string{"git", "claude"}) {
		t.Errorf("legacy cli: %+v", fromLegacy.CLI)
	}
	if fromLegacy.Docker == nil || fromLegacy.Docker.Engine != "Docker" {
		t.Errorf("legacy docker: %+v", fromLegacy.Docker)
	}

	// Error cases.
	if _, err := Parse([]byte("version: 99\ncli: [git]\n")); !errors.Is(err, ErrNewerVersion) {
		t.Errorf("expected ErrNewerVersion, got %v", err)
	}
	if _, err := Parse([]byte(`{"notes": []}`)); !errors.Is(err, ErrInvalidBlueprint) {
		t.Errorf("expected ErrInvalidBlueprint, got %v", err)
	}
	if _, err := Parse([]byte("")); !errors.Is(err, ErrInvalidBlueprint) {
		t.Errorf("expected ErrInvalidBlueprint on empty input, got %v", err)
	}
}

func TestDiffClassificationAcrossOS(t *testing.T) {
	bp := Blueprint{
		Version: CurrentVersion,
		Runtimes: []RuntimeSpec{
			{ID: "node", Version: "22.12", Manager: "mise"},
			{ID: "python", Version: "3.13", Manager: "mise"},
			{ID: "go", Version: "1.26", Manager: "brew"},
		},
		CLI:    []string{"ripgrep", "git"},
		Docker: &DockerSpec{Engine: "Colima"},
		Editors: map[string][]string{
			"vscode": {"golang.go", "dbaeumer.vscode-eslint"},
			"cursor": {"eamodio.gitlens"},
		},
		AI: &AISpec{
			Skills: []SkillSpec{{Name: "golang-testing"}, {Name: "already-here"}},
			MCP: []MCPSpec{
				{Name: "github", Transport: "stdio", Command: "npx", RequiredEnv: []string{"GITHUB_TOKEN"}},
				{Name: "existing-mcp", Transport: "stdio", Command: "npx"},
			},
			Instructions: &InstructionsSpec{SharedAgentsMD: true},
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
				Tool: "python",
				Installations: []inventory.Installation{
					{Tool: "python", Version: "3.13.2", OnPath: 1, Source: inventory.Source{Kind: inventory.KindVersionManager, Manager: "mise"}},
				},
			},
			{
				Tool: "git",
				Installations: []inventory.Installation{
					{Tool: "git", Version: "2.48.1", OnPath: 1, Source: inventory.Source{Kind: inventory.KindPackageManager, Manager: "brew"}},
				},
			},
			{
				Tool: "editors",
				Editors: &inventory.EditorsState{
					Editors: []inventory.Editor{
						{ID: "vscode", Name: "VS Code", App: "/Applications/VSCode.app", CommandPath: "/usr/local/bin/code", Installed: []string{"golang.go"}},
					},
				},
			},
		},
		Agents: []inventory.Agent{{ID: "claude"}},
		Skills: []inventory.Skill{{Name: "already-here"}},
		MCP:    []inventory.MCPServer{{Name: "existing-mcp", Agent: "claude", Transport: "stdio"}},
	}

	macIn := DiffInput{
		GOOS:     "darwin",
		Managers: []inventory.PackageManager{{ID: "brew", Path: "/bin/mgr"}},
	}
	res := Diff(bp, snap, macIn)
	byKey := map[string]DiffItem{}
	for _, it := range res.Items {
		byKey[it.Key] = it
	}

	if byKey["runtime:node"].Status != StatusVersionDiff {
		t.Errorf("node status = %v, want VersionDiff", byKey["runtime:node"].Status)
	}
	if byKey["runtime:python"].Status != StatusMatch {
		t.Errorf("python status = %v, want Match", byKey["runtime:python"].Status)
	}
	if byKey["runtime:go"].Status != StatusMissing || byKey["runtime:go"].PreferredManager != "mise" {
		t.Errorf("go item = %+v, want Missing via mise", byKey["runtime:go"])
	}
	if byKey["cli:git"].Status != StatusMatch {
		t.Errorf("git status = %v, want Match", byKey["cli:git"].Status)
	}
	if byKey["cli:ripgrep"].Status != StatusMissing {
		t.Errorf("ripgrep status = %v, want Missing", byKey["cli:ripgrep"].Status)
	}
	if byKey["docker:colima"].Status != StatusMissing {
		t.Errorf("colima on darwin = %+v, want Missing", byKey["docker:colima"])
	}
	if byKey["editor:vscode"].Status != StatusMissing || !slices.Equal(byKey["editor:vscode"].MissingExtensions, []string{"dbaeumer.vscode-eslint"}) {
		t.Errorf("vscode item = %+v", byKey["editor:vscode"])
	}
	if byKey["editor:cursor"].Status != StatusUnsupported {
		t.Errorf("cursor status = %v, want Unsupported (not installed)", byKey["editor:cursor"].Status)
	}
	if byKey["skill:golang-testing"].Status != StatusMissing || byKey["skill:already-here"].Status != StatusMatch {
		t.Errorf("skills = %+v / %+v", byKey["skill:golang-testing"], byKey["skill:already-here"])
	}
	if byKey["mcp:github"].Status != StatusMissing || byKey["mcp:existing-mcp"].Status != StatusMatch {
		t.Errorf("mcp = %+v / %+v", byKey["mcp:github"], byKey["mcp:existing-mcp"])
	}
	if byKey["instructions:shared"].Status != StatusMissing {
		t.Errorf("instructions = %+v, want Missing", byKey["instructions:shared"])
	}

	// On Windows, Colima is unsupported (macOS-only in catalog).
	winIn := DiffInput{
		GOOS:     "windows",
		Managers: []inventory.PackageManager{{ID: "winget", Path: `C:\winget.exe`}},
	}
	winRes := Diff(bp, snap, winIn)
	for _, it := range winRes.Items {
		if it.Key == "docker:colima" && it.Status != StatusUnsupported {
			t.Errorf("colima on windows = %v, want Unsupported", it.Status)
		}
		if it.Key == "runtime:go" && it.PreferredManager == "brew" {
			t.Errorf("go on windows should not pick brew: %+v", it)
		}
	}
	if byKey["mcp:github"].Detail != "stdio" {
		t.Errorf("mcp:github detail = %q, want %q (required_env must not be duplicated into Detail)", byKey["mcp:github"].Detail, "stdio")
	}
}

func TestDiffContextEngineSecondaryVersionAndBareTmp(t *testing.T) {
	snap := &inventory.Snapshot{
		Tools: []inventory.ToolState{
			{
				Tool: "node",
				Installations: []inventory.Installation{
					{Tool: "node", Version: "24.22.2", OnPath: 1, Source: inventory.Source{Kind: inventory.KindVersionManager, Manager: "mise"}},
					{Tool: "node", Version: "22.14.0", OnPath: 0, Source: inventory.Source{Kind: inventory.KindVersionManager, Manager: "mise"}},
				},
			},
			{
				Tool: "docker",
				Docker: &inventory.DockerState{
					Contexts: []inventory.DockerContext{
						{Name: "kiri", Engine: "Kiri", Local: true, Status: "available"},
					},
					Engines: []inventory.DockerEngine{
						{Name: "Docker Desktop", Path: "/Applications/Docker.app"},
					},
				},
			},
		},
		MCP: []inventory.MCPServer{
			{
				Name:      "fs",
				Agent:     "claude",
				Transport: "stdio",
				Command:   "npx",
				Args:      []string{"-y", "@modelcontextprotocol/server-filesystem", "/tmp"},
			},
		},
	}

	bp, stats := Export(snap, ExportOptions{Runtimes: true, Docker: true, MCP: true})
	if bp.Docker == nil || bp.Docker.Engine != "Kiri" {
		t.Fatalf("expected Kiri exported, got %+v", bp.Docker)
	}
	if bp.AI == nil || len(bp.AI.MCP) != 1 || slices.Contains(bp.AI.MCP[0].Args, "/tmp") {
		t.Fatalf("expected bare /tmp stripped from MCP args, got %+v", bp.AI)
	}
	if stats.SanitizedPaths == 0 {
		t.Errorf("expected SanitizedPaths > 0 for bare /tmp")
	}

	// Re-importing exported Kiri should match; requesting Colima should compare against active Kiri.
	res := Diff(Blueprint{
		Version:  CurrentVersion,
		Runtimes: []RuntimeSpec{{ID: "node", Version: "22"}},
		Docker:   &DockerSpec{Engine: "Kiri"},
	}, snap, DiffInput{GOOS: "darwin", Managers: []inventory.PackageManager{{ID: "brew", Path: "/opt/homebrew/bin/brew"}}})
	for _, it := range res.Items {
		switch it.Key {
		case "runtime:node":
			if it.Status != StatusMatch || it.CurrentVersion != "22.14.0" || it.Detail != "22.14.0" {
				t.Errorf("node secondary version match = %+v, want Match with 22.14.0", it)
			}
		case "docker:kiri":
			if it.Status != StatusMatch || it.CurrentVersion != "Kiri" {
				t.Errorf("docker:kiri = %+v, want Match with Kiri", it)
			}
		}
	}

	colimaRes := Diff(Blueprint{
		Version: CurrentVersion,
		Docker:  &DockerSpec{Engine: "Colima"},
	}, snap, DiffInput{GOOS: "darwin", Managers: []inventory.PackageManager{{ID: "brew", Path: "/opt/homebrew/bin/brew"}}})
	if len(colimaRes.Items) != 1 || colimaRes.Items[0].CurrentVersion != "Kiri" || colimaRes.Items[0].Detail != "Kiri -> Colima" {
		t.Errorf("colima diff against active Kiri = %+v, want CurrentVersion=Kiri", colimaRes.Items)
	}
}
