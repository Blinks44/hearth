package ui

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/ai"
	"github.com/Blinks44/hearth/internal/aiquota"
	"github.com/Blinks44/hearth/internal/detect"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/projects"
	"github.com/Blinks44/hearth/internal/skillcatalog"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/locales"
)

func TestStage7AgentsInlineDetailAndTerminal(t *testing.T) {
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })

	a := NewApp()
	a.Home = home
	snap := aiSnapshot()
	snap.Agents[0].Model = "claude-sonnet-4-6"
	snap.Agents[0].Rules = []inventory.AgentRule{{Kind: inventory.RuleAllow, Rule: "Bash(git *)"}}
	snap.Agents[0].Hooks = []inventory.AgentHook{{Event: "PreToolUse", Command: "make check"}}
	snap.Agents = append(snap.Agents, inventory.Agent{
		ID:         "cursor",
		App:        "/Applications/Cursor.app",
		AppVersion: "3.27.12",
		Dir:        filepath.Join(home, ".cursor"),
	})
	a.Snapshot = snap

	var launched []string
	a.RunInTerminal = func(argv []string, done func(error)) {
		launched = slices.Clone(argv)
		done(nil)
	}

	tt := ui.NewTester(a.View, 1280, 820)
	a.router.Push("/ai/agents")
	tt.Advance(time.Second)

	if err := tt.Click("Claude Code"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	hasTexts(t, tt,
		"claude-sonnet-4-6",
		"Bash(git *)",
		"make check",
		locales.AgentDetailOpenTerminal(),
		locales.AgentDetailOpenPage(),
	)

	if err := tt.Click(locales.AgentDetailOpenTerminal()); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if len(launched) == 0 || launched[0] != "/opt/homebrew/bin/claude" {
		t.Fatalf("unexpected terminal launch argv: %v", launched)
	}

	// Narrow window and Russian locale render cleanly without losing controls.
	i18n.SetLocaleFunc(func() string { return "ru" })
	narrow := ui.NewTester(a.View, 1000, 680)
	narrow.Advance(time.Second)
	hasTexts(t, narrow, "claude-sonnet-4-6", locales.AgentDetailOpenTerminal(), locales.AgentDetailOpenPage())

	// GUI-only desktop app (no CLI installation) must not offer Open in terminal.
	i18n.SetLocaleFunc(nil)
	if err := tt.Click("Cursor"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	hasTexts(t, tt, locales.AgentDetailOpenPage())
	if _, ok := tt.Find(locales.AgentDetailOpenTerminal()); ok {
		t.Fatal("GUI-only desktop agent must not show Open in terminal button")
	}
}

func TestStage7SkillsURLImportTreeAndMoveGlobal(t *testing.T) {
	dir := t.TempDir()
	projDir := filepath.Join(dir, "repo")
	skillDir := filepath.Join(projDir, ".claude", "skills", "deploy")
	if err := os.MkdirAll(filepath.Join(skillDir, "scripts"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte("# Deploy\nShip safely."), 0o644); err != nil {
		t.Fatal(err)
	}

	a := NewApp()
	a.Home = dir
	a.Snapshot = &inventory.Snapshot{
		Taken: time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC),
		Agents: []inventory.Agent{
			{ID: "claude", Dir: filepath.Join(dir, ".claude"), Installations: []inventory.Installation{{Tool: "claude", Path: "/opt/homebrew/bin/claude", OnPath: 1}}},
		},
		Skills: []inventory.Skill{
			{
				Name:    "deploy",
				Dir:     skillDir,
				Project: projDir,
				Paths:   []inventory.SkillPath{{Path: skillDir, Agents: []string{"claude"}}},
			},
		},
	}
	a.LoadSkillFiles = func(_ string, done func([]inventory.Entry, error)) {
		done([]inventory.Entry{
			{Name: "SKILL.md", Size: 22},
			{Name: "scripts/run.sh", Size: 40},
			{Name: "assets/logo.png", Size: 512},
		}, nil)
	}
	a.ReadSkillFile = func(_, rel string, done func(string, bool, error)) {
		switch rel {
		case "SKILL.md":
			done("# Deploy\nShip safely.", true, nil)
		case "scripts/run.sh":
			done("#!/bin/sh\necho deploy", true, nil)
		case "assets/logo.png":
			done("", false, nil)
		}
	}
	a.LoadCatalog = func(_ skillcatalog.Repository, _ bool, done func([]skillcatalog.Skill, map[string]string, error)) func() {
		done(nil, nil, nil)
		return func() {}
	}
	a.BuildPlan = func(build func(sysenv.Env, ops.Terminal) (ops.Plan, error), done func(ops.Plan, error)) {
		done(build(sysenv.Env{"HOME=" + dir, "USERPROFILE=" + dir}, nil))
	}

	tt := openAI(t, a, skillsPage)
	hasTexts(t, tt, locales.SkillImportShort(), "SKILL.md", "scripts/run.sh", "assets/logo.png", "Ship safely.", locales.SkillMoveGlobalButton())
	if err := tt.Click(locales.SkillImportShort()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	hasTexts(t, tt, locales.SkillImportButton())
	// Close popover before interacting with detail pane.
	a.skillImportOpen = false
	tt.Frame()

	if err := tt.Click("scripts/run.sh"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	hasTexts(t, tt, "echo deploy")

	if err := tt.Click("assets/logo.png"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	hasTexts(t, tt, locales.SkillFileBinary())

	if err := tt.Click(locales.SkillMoveGlobalButton()); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if a.op == nil || a.op.started || len(a.op.plan.Steps) == 0 {
		t.Fatalf("expected unconfirmed move-to-global plan, got %+v", a.op)
	}
}

func TestStage7MCPTogglesCheckTabsAndMaskedForm(t *testing.T) {
	a := NewApp()
	a.Home = home
	a.Snapshot = aiSnapshot()
	a.CheckMCP = func(_ inventory.MCPServer, done func(ai.MCPCheck, error)) {
		done(ai.MCPCheck{
			Server:    "github-mcp",
			Version:   "1.2.0",
			Tools:     []ai.MCPTool{{Name: "list_prs", Description: "List pull requests"}},
			Resources: []ai.MCPResource{{Name: "repo-readme", URI: "file:///README.md"}},
			Prompts:   []ai.MCPPrompt{{Name: "review_pr", Description: "Review pull request"}},
			Stderr:    "debug: connected ok",
			Took:      120 * time.Millisecond,
		}, nil)
	}
	a.BuildPlan = func(build func(sysenv.Env, ops.Terminal) (ops.Plan, error), done func(ops.Plan, error)) {
		done(build(sysenv.Env{"HOME=" + home, "USERPROFILE=" + home}, nil))
	}

	tt := openAI(t, a, mcpPage)
	if err := tt.Click(locales.McpCheck()); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	hasTexts(t, tt, "list_prs", locales.McpTabTools(), locales.McpTabResources(), locales.McpTabPrompts(), locales.McpTabStderr())

	if err := tt.Click(locales.McpTabResources()); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	hasTexts(t, tt, "repo-readme", "file:///README.md")

	if err := tt.Click(locales.McpTabPrompts()); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	hasTexts(t, tt, "review_pr")

	if err := tt.Click(locales.McpTabStderr()); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	hasTexts(t, tt, "debug: connected ok")

	// Open Add MCP server dialog and verify structured args and masked KV controls exist.
	if err := tt.Click(locales.McpAddButton()); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	hasTexts(t, tt, locales.McpFormAddArg(), locales.McpFormAddEnv())
}

func TestStage7InstructionsTokensLegacyAndStarter(t *testing.T) {
	dir := t.TempDir()
	projDir := filepath.Join(dir, "my-go-app")
	if err := os.MkdirAll(projDir, 0o755); err != nil {
		t.Fatal(err)
	}
	legacyBody := strings.Repeat("Always run go test before committing. ", 12)
	if err := os.WriteFile(filepath.Join(projDir, ".cursorrules"), []byte(legacyBody), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projDir, ".windsurfrules"), []byte("Keep functions small."), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projDir, "go.mod"), []byte("module example.com/app\n\ngo 1.27\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projDir, "compose.yaml"), []byte("services:\n  db:\n    image: postgres:16\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	a := NewApp()
	a.Home = dir
	a.Snapshot = aiSnapshot()
	a.Projects = []projects.Project{projects.Read(projDir)}
	a.BuildPlan = func(func(sysenv.Env, ops.Terminal) (ops.Plan, error), func(ops.Plan, error)) {}

	tt := openAI(t, a, instructionsPage)
	hasTexts(t, tt, ".cursorrules", ".windsurfrules", locales.InstructionsGenerateStarter())

	if err := tt.Click(locales.InstructionsGenerateStarter()); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if a.projectInstructionsCreate == nil || !a.projectInstructionsCreate.open ||
		!strings.Contains(strings.ToLower(a.projectInstructionsCreate.text), "go") ||
		!strings.Contains(strings.ToLower(a.projectInstructionsCreate.text), "postgres") {
		t.Fatalf("expected stack-aware AGENTS.md starter, got %+v", a.projectInstructionsCreate)
	}
}

func TestStage7ModelsEnginesLoadedChatAndInspect(t *testing.T) {
	a := NewApp()
	a.Home = home
	tt := ui.NewTester(a.View, 1280, 820)
	now := tt.Now()
	const gb = 1_000_000_000
	a.Snapshot = &inventory.Snapshot{
		Taken: now,
		Tools: []inventory.ToolState{
			{Tool: "models", Models: &inventory.ModelsState{
				Ollama: &inventory.ModelApp{
					Path: "/opt/homebrew/bin/ollama", Version: "0.6.0", Port: "11434",
					Models: []inventory.Model{
						{
							Name: "qwen2.5-coder:14b", Format: "GGUF", Quant: "Q4_K_M",
							Size: 9 * gb, Frees: 9 * gb, Loaded: true,
							VRAM: 10 * gb, Processor: "100% GPU", Context: 32768, Until: "4 minutes",
						},
					},
				},
				LlamaCpp:     &inventory.ModelApp{Path: "/opt/homebrew/bin/llama-server", Version: "b4800", Port: "8080"},
				MLX:          &inventory.ModelApp{Path: "/opt/homebrew/bin/mlx_lm.server", Version: "0.21.0", Port: "8080"},
				DockerModels: &inventory.ModelApp{Path: "/usr/local/bin/docker", Version: "0.1.0", Models: []inventory.Model{{Name: "ai/smollm2", Size: 2 * gb}}},
			}},
		},
	}

	var chatArgv []string
	a.RunInTerminal = func(argv []string, done func(error)) {
		chatArgv = slices.Clone(argv)
		done(nil)
	}
	inspected := false
	a.InspectOllamaModel = func(_, name string, done func(detect.OllamaModelInfo, error)) {
		inspected = true
		done(detect.OllamaModelInfo{
			Family:       "qwen2",
			Parameters:   "14.8B",
			Context:      32768,
			Capabilities: []string{"completion", "tools"},
			License:      "Apache-2.0",
		}, nil)
	}

	a.router.Push(modelsPage)
	tt.Advance(time.Second)
	hasTexts(t, tt,
		locales.ModelsLoadedSection(),
		"10.0 GB",
		"100% GPU",
		"qwen2.5-coder:14b",
		"LLAMA.CPP",
		"MLX",
		"DOCKER MODEL RUNNER",
		"ai/smollm2",
		locales.ModelsChatButton(),
	)

	if err := tt.Click(locales.ModelsChatButton()); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if len(chatArgv) != 3 || chatArgv[1] != "run" || chatArgv[2] != "qwen2.5-coder:14b" {
		t.Fatalf("unexpected chat argv: %v", chatArgv)
	}

	if err := tt.Click("in memory now · Q4_K_M"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if !inspected {
		t.Fatal("expected InspectOllamaModel to run on row click")
	}
	hasTexts(t, tt, "qwen2", "14.8B", "Apache-2.0")
}

func TestStage7UsageBudgetAndModelBreakdown(t *testing.T) {
	now := time.Now()
	a := usageApp(now)
	a.UsageBudgetDailyUSD = 5.0 // today's spend in usageApp is $6

	tt := ui.NewTester(a.View, 1280, 820)
	a.router.Push(usagePage)
	tt.Advance(time.Second)

	hasTexts(t, tt, locales.UsageBudgetButton(), "claude-opus-5-5")
	if !tt.HasText("Daily budget exceeded") {
		t.Fatalf("expected daily budget exceeded banner, texts: %q", tt.Texts())
	}

	if err := tt.Click(locales.UsageBudgetButton()); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	hasTexts(t, tt, locales.UsageBudgetTitle(), locales.UsageBudgetDailyLabel(), locales.UsageBudgetMonthlyLabel())

	// Empty state lists supported local agents.
	aEmpty := NewApp()
	aEmpty.Home = home
	aEmpty.Snapshot = calmSnapshot()
	ttEmpty := ui.NewTester(aEmpty.View, 1280, 820)
	aEmpty.router.Push(usagePage)
	ttEmpty.Advance(time.Second)
	hasTexts(t, ttEmpty, locales.UsageEmptySupportedTitle(), "Claude Code", "Codex")
}

func TestStage7QuotasHideRestoreAuthAndTraySettings(t *testing.T) {
	a := NewApp()
	a.Home = home
	a.Snapshot = calmSnapshot()
	now := time.Now()
	snap := sampleQuotasSnapshot(now)
	snap.Providers[0].TokenExpired = true
	a.Quotas = snap

	var authArgv []string
	a.RunInTerminal = func(argv []string, done func(error)) {
		authArgv = slices.Clone(argv)
		done(nil)
	}
	saves := 0
	a.OnSettings = func() { saves++ }

	tt := ui.NewTester(a.View, 1280, 820)
	a.router.Push(quotasPage)
	tt.Advance(time.Second)

	// Re-auth banner on expired connected provider + Sign in icon button on signed-out Gemini CLI.
	hasTexts(t, tt, quotasTraySettingsLabel(), locales.QuotasReauth(), locales.QuotasSignIn()+" Gemini CLI")

	if err := tt.Click(locales.QuotasReauth()); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if len(authArgv) != 2 || authArgv[0] != "claude" || authArgv[1] != "login" {
		t.Fatalf("unexpected claude reauth argv: %v", authArgv)
	}

	// Hide a provider, verify Hidden (1) chip appears, then restore it.
	a.hideQuotaProvider(aiquota.ProviderCursor)
	tt.Frame()
	if tt.HasText("Cursor") {
		t.Fatalf("expected hidden provider Cursor to disappear from main grid")
	}
	hasTexts(t, tt, locales.QuotasHiddenButton(1))

	if err := tt.Click(locales.QuotasHiddenButton(1)); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	hasTexts(t, tt, locales.QuotasHiddenTitle(), "Cursor", locales.QuotasShowProvider())

	if err := tt.Click(locales.QuotasShowProvider()); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if len(a.QuotaHidden) != 0 || saves == 0 {
		t.Fatalf("expected Cursor restored and preferences saved, hidden=%v saves=%d", a.QuotaHidden, saves)
	}

	// Tray / menu bar settings shortcut opens Settings -> Tray tab.
	if err := tt.Click(quotasTraySettingsLabel()); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if a.router.Path() != settings.path || a.settingsTab != settingsTabTray {
		t.Fatalf("expected settings tray tab, got path=%q tab=%d", a.router.Path(), a.settingsTab)
	}
}

func TestUsageUnsupportedAgentsSingularAndPlural(t *testing.T) {
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	i18n.SetLocaleFunc(func() string { return "en" })

	now := time.Now()
	a := usageApp(now)
	a.Snapshot.Agents = append(a.Snapshot.Agents, inventory.Agent{
		ID:  "cursor",
		App: "/Applications/Cursor.app",
	})

	tt := ui.NewTester(a.View, 1280, 820)
	a.router.Push(usagePage)
	tt.Advance(time.Second)

	wantOne := "Cursor does not store token counts locally, so Hearth cannot include it here."
	if !tt.HasText(wantOne) {
		t.Fatalf("expected singular unsupported copy %q, texts: %q", wantOne, tt.Texts())
	}

	a.Snapshot.Agents = append(a.Snapshot.Agents, inventory.Agent{
		ID:            "aider",
		Installations: []inventory.Installation{{Tool: "aider", Path: "/opt/homebrew/bin/aider", OnPath: 1}},
	})
	tt.Frame()

	wantMany := "Cursor, Aider do not store token counts locally, so Hearth cannot include them here."
	if !tt.HasText(wantMany) {
		t.Fatalf("expected plural unsupported copy %q, texts: %q", wantMany, tt.Texts())
	}
}
