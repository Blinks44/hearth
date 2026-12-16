package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/blueprint"
	"github.com/Blinks44/hearth/internal/catalog"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/locales"
)

func blueprintTestApp(t *testing.T) *App {
	t.Helper()
	g := goos
	t.Cleanup(func() { goos = g })
	goos = "darwin"

	a := NewApp()
	a.Home = "/Users/dev"
	a.Snapshot = &inventory.Snapshot{
		Taken: time.Unix(1_000_000, 0),
		Tools: []inventory.ToolState{
			{
				Tool: "packages",
				PackageManagers: []inventory.PackageManager{
					{ID: "brew", Name: "Homebrew", Path: "/opt/homebrew/bin/brew"},
				},
			},
			{
				Tool: "node",
				Installations: []inventory.Installation{
					{Tool: "node", Version: "24.11.0", Path: "/Users/dev/.local/share/mise/installs/node/24.11.0/bin/node", Source: inventory.Source{Kind: inventory.KindVersionManager, Manager: "mise"}, OnPath: 1},
				},
				Managers: []inventory.Manager{
					{Name: "mise", Version: "2026.2.0", Activated: true},
				},
			},
			{
				Tool: "python",
				Installations: []inventory.Installation{
					{Tool: "python", Version: "3.12.4", Path: "/Users/dev/.local/share/mise/installs/python/3.12.4/bin/python3", Source: inventory.Source{Kind: inventory.KindVersionManager, Manager: "mise"}, OnPath: 1},
				},
			},
			{
				Tool: "cli",
				Cli: &inventory.CliState{
					Tools: []inventory.Installation{
						{Tool: "ripgrep", Version: "14.1.0", Path: "/opt/homebrew/bin/rg", OnPath: 1},
					},
				},
			},
			{
				Tool: "docker",
				Docker: &inventory.DockerState{
					Engines: []inventory.DockerEngine{
						{Name: "Colima", Path: "/opt/homebrew/bin/colima"},
					},
					Contexts: []inventory.DockerContext{
						{Name: "colima", Local: true, Status: "available"},
					},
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
							Installed:   []string{"golang.go", "esbenp.prettier-vscode"},
						},
					},
				},
			},
		},
		Agents: []inventory.Agent{
			{
				ID:  "claude",
				Dir: "/Users/dev/.claude",
				Instructions: &inventory.GlobalInstructions{
					Shared: inventory.InstructionFile{Path: "/Users/dev/.agents/AGENTS.md", Exists: true},
					Native: inventory.InstructionFile{Path: "/Users/dev/.claude/CLAUDE.md", Exists: true, Link: true},
					State:  "linked",
				},
			},
		},
		Skills: []inventory.Skill{
			{
				Name: "golang-testing",
				Dir:  "/Users/dev/.agents/skills/golang-testing",
				Paths: []inventory.SkillPath{
					{Path: "/Users/dev/.claude/skills/golang-testing", Agents: []string{"claude"}},
				},
			},
		},
		MCP: []inventory.MCPServer{
			{
				Name:      "github",
				Agent:     "claude",
				File:      "/Users/dev/.claude.json",
				Transport: "stdio",
				Command:   "/Users/dev/.local/bin/npx",
				Args: []string{
					"-y",
					"@modelcontextprotocol/server-github",
					"--token", "ghp_super_secret_token_value",
				},
				Env:      []string{"GITHUB_TOKEN"},
				PlainEnv: []string{"OPENAI_API_KEY"},
			},
		},
	}
	env := sysenv.Env{
		"HOME=" + t.TempDir(),
		"SHELL=/bin/zsh",
		"PATH=/opt/homebrew/bin:/usr/bin",
	}
	a.BuildPlan = func(build func(sysenv.Env, ops.Terminal) (ops.Plan, error), done func(ops.Plan, error)) {
		done(build(env, nil))
	}
	a.router.Push(setupPage)
	return a
}

func TestBlueprintExportDialog(t *testing.T) {
	a := blueprintTestApp(t)
	var savedData []byte
	a.SaveBlueprint = func(data []byte, done func(string, error)) {
		savedData = append([]byte(nil), data...)
		done("/Users/dev/Documents/hearth-blueprint.yaml", nil)
	}
	a.OpenBlueprint = func(func(string, []byte, error)) {}

	tt := newTester(a)
	hasTexts(t, tt, locales.BlueprintCardTitle(), locales.BlueprintCardExport(), locales.BlueprintCardImport())

	if err := tt.Click(locales.BlueprintCardExport()); err != nil {
		t.Fatalf("click export: %v", err)
	}
	tt.Advance(time.Second)
	if !a.blueprint.exportOpen {
		t.Fatalf("export dialog did not open")
	}

	hasTexts(t, tt,
		locales.BlueprintExportTitle(),
		locales.BlueprintPrivacyTitle(),
		locales.BlueprintSecRuntimes(),
		locales.BlueprintSecMCP(),
		locales.BlueprintCopyYaml(),
		locales.BlueprintSaveBtn(),
	)

	// Privacy invariant: secret value must never appear in the YAML preview,
	// while required_env variable name GITHUB_TOKEN does.
	yamlText := string(a.blueprint.exportYAML)
	if strings.Contains(yamlText, "ghp_super_secret_token_value") {
		t.Fatalf("secret leaked into export YAML preview:\n%s", yamlText)
	}
	if !strings.Contains(yamlText, "GITHUB_TOKEN") {
		t.Fatalf("expected GITHUB_TOKEN in required_env:\n%s", yamlText)
	}
	screenshot(t, tt, "blueprint-export-1280")

	// Narrow window geometry check.
	ttNarrow := ui.NewTester(a.View, 1000, 680)
	ttNarrow.Advance(time.Second)
	hasTexts(t, ttNarrow, locales.BlueprintExportTitle(), locales.BlueprintSaveBtn())
	screenshot(t, ttNarrow, "blueprint-export-1000")

	// Toggle MCP section off and verify preview updates.
	a.blueprint.exportOpts.MCP = false
	a.NotifyAll()
	tt.Frame()
	if strings.Contains(string(a.blueprint.exportYAML), "GITHUB_TOKEN") {
		t.Fatalf("expected MCP section removed from YAML after unchecking:\n%s", string(a.blueprint.exportYAML))
	}

	// Copy YAML shows toast notice.
	if err := tt.Click(locales.BlueprintCopyYaml()); err != nil {
		t.Fatalf("click copy yaml: %v", err)
	}
	tt.Frame()
	hasTexts(t, tt, locales.BlueprintCopied())

	// Save Blueprint writes YAML and closes modal.
	if err := tt.Click(locales.BlueprintSaveBtn()); err != nil {
		t.Fatalf("click save blueprint: %v", err)
	}
	tt.Frame()
	if a.blueprint.exportOpen {
		t.Fatalf("export dialog stayed open after saving")
	}
	if len(savedData) == 0 {
		t.Fatalf("SaveBlueprint was not called with YAML bytes")
	}
	parsed, err := blueprint.Parse(savedData)
	if err != nil {
		t.Fatalf("saved blueprint failed to parse: %v", err)
	}
	if len(parsed.Runtimes) == 0 {
		t.Fatalf("expected runtimes in saved blueprint: %+v", parsed)
	}
}

func TestBlueprintImportDialogPlanAndSummary(t *testing.T) {
	a := blueprintTestApp(t)
	a.SaveBlueprint = func([]byte, func(string, error)) {}

	const teamYAML = `version: 1
name: team-stack
runtimes:
  - id: node
    version: "24"
    manager: mise
  - id: python
    version: "3.13"
    manager: mise
  - id: go
    version: "1.24"
    manager: mise
cli:
  - jq
  - ripgrep
editors:
  vscode:
    - golang.go
    - eamodio.gitlens
ai:
  skills:
    - name: team-review
  mcp:
    - name: postgres
      transport: stdio
      command: npx
      args: ["-y", "@modelcontextprotocol/server-postgres"]
      required_env:
        - DATABASE_URL
      agents:
        - claude
`
	a.OpenBlueprint = func(done func(string, []byte, error)) {
		done("/Users/dev/team/hearth-blueprint.yaml", []byte(teamYAML), nil)
	}

	tt := newTester(a)
	if err := tt.Click(locales.BlueprintCardImport()); err != nil {
		t.Fatalf("click import: %v", err)
	}
	tt.Advance(time.Second)
	if !a.blueprint.importOpen {
		t.Fatalf("import dialog did not open: planErr=%q", a.planErr)
	}

	// Verify diff classification and required_env warning banner.
	counts := a.blueprint.importDiff.Counts
	if counts.Match < 2 || counts.Missing < 3 || counts.VersionDiff < 1 {
		t.Fatalf("unexpected diff counts: %+v", counts)
	}
	hasTexts(t, tt,
		locales.BlueprintImportTitle(),
		locales.BlueprintStatusMissing(),
		locales.BlueprintStatusVersion(),
		locales.BlueprintStatusMatch(),
		locales.BlueprintEnvWarnTitle(),
		"DATABASE_URL",
	)
	screenshot(t, tt, "blueprint-import-1280")

	// Narrow window check.
	ttNarrow := ui.NewTester(a.View, 1000, 680)
	ttNarrow.Advance(time.Second)
	hasTexts(t, ttNarrow, locales.BlueprintImportTitle(), locales.BlueprintEnvWarnTitle())
	screenshot(t, ttNarrow, "blueprint-import-1000")

	// Filter to Missing only and back to All.
	if err := tt.Click(locales.BlueprintFilterMissing(counts.Missing)); err != nil {
		t.Fatalf("click missing filter: %v", err)
	}
	tt.Frame()
	if a.blueprint.importFilter != bpFilterMissing {
		t.Fatalf("filter = %d, want %d", a.blueprint.importFilter, bpFilterMissing)
	}
	if err := tt.Click(locales.BlueprintFilterAll(counts.Total)); err != nil {
		t.Fatalf("click all filter: %v", err)
	}
	tt.Frame()

	// Build reviewed plan.
	selected := 0
	for i, it := range a.blueprint.importDiff.Items {
		if a.blueprint.importRows[i].selected && (it.Status == blueprint.StatusMissing || it.Status == blueprint.StatusVersionDiff) {
			selected++
		}
	}
	if err := tt.Click(locales.BlueprintReviewPlan(selected)); err != nil {
		t.Fatalf("click review plan: %v", err)
	}
	tt.Advance(time.Second)
	if a.blueprint.importOpen {
		t.Fatalf("import dialog stayed open after building plan; planErr=%q", a.planErr)
	}
	if a.op == nil || !a.op.open {
		t.Fatalf("expected operation review dialog to open; planErr=%q", a.planErr)
	}
	if len(a.op.plan.Steps) == 0 {
		t.Fatalf("expected non-empty blueprint plan steps")
	}

	// Simulate successful execution callback -> post-apply summary dialog.
	if a.op.after == nil {
		t.Fatalf("expected post-apply summary callback on operation")
	}
	a.op.after()
	tt.Frame()
	tt.Advance(time.Second)
	if !a.blueprint.doneOpen {
		t.Fatalf("expected Blueprint Applied summary dialog to open")
	}
	hasTexts(t, tt,
		locales.BlueprintDoneTitle(),
		locales.BlueprintDoneApplied(),
		locales.BlueprintDoneRemaining(),
		"DATABASE_URL",
		locales.BlueprintDoneOpenMCP(),
		locales.BlueprintDoneOpenSkills(),
	)
	screenshot(t, tt, "blueprint-done-1280")

	// Quick navigation to MCP page closes summary dialog.
	if err := tt.Click(locales.BlueprintDoneOpenMCP()); err != nil {
		t.Fatalf("click Open MCP: %v", err)
	}
	tt.Frame()
	if a.blueprint.doneOpen {
		t.Fatalf("done dialog stayed open after Open MCP")
	}
	if a.router.Path() != mcpPage {
		t.Fatalf("route = %q, want %q", a.router.Path(), mcpPage)
	}
}

func TestBlueprintImportLegacySetAndInvalidFile(t *testing.T) {
	a := blueprintTestApp(t)
	a.SaveBlueprint = func([]byte, func(string, error)) {}
	a.OpenBlueprint = func(func(string, []byte, error)) {}

	legacyBytes, err := catalog.MarshalSet([]string{"node", "jq"})
	if err != nil {
		t.Fatalf("MarshalSet: %v", err)
	}
	a.loadBlueprintImport("/Users/dev/hearth-set.json", legacyBytes)
	if !a.blueprint.importOpen {
		t.Fatalf("legacy hearth-set.json failed to open in blueprint import dialog: err=%q", a.planErr)
	}
	if a.blueprint.importDiff.Counts.Total < 2 {
		t.Fatalf("expected legacy set items in diff: %+v", a.blueprint.importDiff.Counts)
	}
	a.blueprint.importOpen = false

	// Invalid file surfaces localized error.
	a.loadBlueprintImport("/Users/dev/notes.yaml", []byte("hello: world\n"))
	if a.blueprint.importOpen {
		t.Fatalf("invalid file should not open import dialog")
	}
	if a.planErr != locales.BlueprintInvalid("notes.yaml") {
		t.Fatalf("planErr = %q, want %q", a.planErr, locales.BlueprintInvalid("notes.yaml"))
	}
}

func TestBlueprintDialogsRussianAndDark(t *testing.T) {
	i18n.SetLocaleFunc(func() string { return "ru" })
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })

	a := blueprintTestApp(t)
	a.Locale = "ru"
	a.SaveBlueprint = func([]byte, func(string, error)) {}
	a.OpenBlueprint = func(func(string, []byte, error)) {}

	a.openBlueprintExport()
	tt := newTester(a)
	hasTexts(t, tt, "Экспорт Blueprint", "Проверка приватности пройдена", "Копировать YAML", "Сохранить Blueprint…")
	tt.SetDark(true)
	tt.Frame()
	tt.Advance(time.Second)
	screenshot(t, tt, "blueprint-export-ru-dark-1280")

	a.blueprint.exportOpen = false
	a.loadBlueprintImport("/Users/dev/team.yaml", []byte("version: 1\nruntimes:\n  - id: go\n    version: \"1.24\"\n"))
	tt.Frame()
	tt.Advance(time.Second)
	hasTexts(t, tt, "Импорт Blueprint", "Нужно поставить")
	screenshot(t, tt, "blueprint-import-ru-dark-1280")
}
