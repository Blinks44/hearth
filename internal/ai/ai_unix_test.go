//go:build !windows

package ai

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/sysenv"
)

func TestAntigravityInventory(t *testing.T) {
	home, project := t.TempDir(), t.TempDir()
	bin := filepath.Join(home, "bin")
	agy := executable(t, filepath.Join(bin, "agy"))
	gemini := executable(t, filepath.Join(bin, "gemini"))
	tree(t, home, map[string]string{
		".gemini/settings.json": `{"mcpServers":{"legacy":{"command":"gemini-server"}}}`,
		".gemini/GEMINI.md":     "# Shared context\n",
		".gemini/antigravity-cli/settings.json": `{
			"toolPermission":"always-proceed",
			"permissions":{"allow":["command(*)"],"ask":["command(git push)"],"deny":["command(sudo)"]},
			"hooks":{"Stop":[{"command":"not-loaded"}]}
		}`,
		".gemini/config/hooks.json": `{
			"lint":{"PostToolUse":[{"matcher":"run_command","hooks":[{"command":"make lint"}]}]},
			"off":{"enabled":false,"Stop":[{"command":"not-loaded"}]}
		}`,
		".gemini/config/mcp_config.json":     `{"mcpServers":{"remote":{"serverUrl":"https://example.test/mcp","disabled":true}}}`,
		".gemini/config/rules/style.md":      "---\ntrigger: always_on\n---\nKeep replies concise.\n",
		".gemini/config/skills/agy/SKILL.md": "---\nname: agy\n---\n",
		".gemini/skills/shared/SKILL.md":     "---\nname: shared\n---\n",
	}, nil)
	tree(t, project, map[string]string{
		".agents/skills/workspace/SKILL.md": "---\nname: workspace\n---\n",
		".agents/mcp_config.json":           `{"mcpServers":{"local":{"command":"server"}}}`,
		".agents/hooks.json":                `{"init":{"SessionStart":[{"command":"./init.sh"}]}}`,
	}, nil)
	env := sysenv.Env{"HOME=" + home, "PATH=" + bin, "AGY_CLI_DISABLE_AUTO_UPDATE=false"}
	fake := &run.Fake{}
	fake.Stdout("1.5.12\n", agy, "--version")
	fake.Stdout("0.68.0\n", gemini, "--version")
	detected := byID(Detect(t.Context(), fake, env, nil))
	a := detected["antigravity"]
	if len(a.Installations) != 1 || a.Installations[0].Version != "1.5.12" || !detected["gemini"].Found() {
		t.Fatalf("Antigravity: %+v, Gemini: %+v", a, detected["gemini"])
	}
	for _, call := range fake.Calls() {
		if call.Args[0] == agy && sysenv.Env(call.Env).Get("AGY_CLI_DISABLE_AUTO_UPDATE") != "true" {
			t.Error("Antigravity version probe must disable updates")
		}
	}
	if len(a.Hooks) != 1 || a.Hooks[0].Command != "make lint" || a.Hooks[0].Matcher != "run_command" {
		t.Errorf("hooks = %+v", a.Hooks)
	}
	if len(a.Rules) != 4 || !a.Rules[0].Risky || !a.Rules[1].Risky {
		t.Errorf("permissions = %+v", a.Rules)
	}
	if !slices.Contains(a.Files, inventory.AgentFile{Path: filepath.Join(home, ".gemini/config/rules/style.md"), Kind: inventory.FileInstructions}) {
		t.Errorf("modular rule file missing from Files: %+v", a.Files)
	}
	if a.Instructions == nil || a.Instructions.State != "native" || a.Instructions.Active != filepath.Join(home, ".gemini/GEMINI.md") {
		t.Errorf("instructions = %+v", a.Instructions)
	}
	user, issues := MCP(env)
	if len(issues) != 0 || len(user) != 2 || user[0].Agent != "antigravity" ||
		user[0].Name != "remote" || user[0].Transport != "http" || !user[0].Disabled ||
		user[1].Agent != "gemini" || user[1].Name != "legacy" {
		t.Errorf("user MCP = %+v, errors = %v", user, issues)
	}
	workspace, problems := ProjectMCP(project)
	if len(problems) != 0 || len(workspace) != 1 || workspace[0].Agent != "antigravity" || workspace[0].Command != "server" {
		t.Errorf("project MCP = %+v, errors = %v", workspace, problems)
	}
	_, hooks, problems := ProjectAccess(project)
	if len(problems) != 0 || len(hooks) != 1 || hooks[0].Agent != "antigravity" || hooks[0].Command != "./init.sh" {
		t.Errorf("project hooks = %+v, errors = %v", hooks, problems)
	}
	for _, scope := range [][]inventory.Skill{Skills(env), ProjectSkills(project)} {
		for _, s := range scope {
			if len(s.Paths) != 1 || !slices.Contains(s.Paths[0].Agents, "antigravity") {
				t.Errorf("skill unavailable to Antigravity: %+v", s)
			}
		}
	}
}

func executable(t *testing.T, path string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		t.Fatal(err)
	}
	return real
}

// Claude Code's native install names its version in the path, so it is
// not run; Codex from npm is asked, and the apps' PATH finds only it.
func TestDetectCommands(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "home")
	claude := executable(t, filepath.Join(home, ".local", "share", "claude", "versions", "1.0.83"))
	bin := filepath.Join(home, ".local", "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(claude, filepath.Join(bin, "claude")); err != nil {
		t.Fatal(err)
	}
	npm := filepath.Join(root, "npm", "bin")
	codex := executable(t, filepath.Join(npm, "codex"))
	term := sysenv.Env{"HOME=" + home, "PATH=" + bin + string(os.PathListSeparator) + npm}
	gui := sysenv.Env{"PATH=" + npm}
	r := &run.Fake{}
	r.Stdout("codex-cli 0.29.0\n", codex, "--version")

	found := byID(Detect(t.Context(), r, term, gui))
	got := found["claude"].Installations
	if len(got) != 1 || got[0].Version != "1.0.83" || got[0].OnPath != 1 || got[0].InGUI != 0 || got[0].Tool != "claude" {
		t.Errorf("claude: %+v", got)
	}
	got = found["codex"].Installations
	if len(got) != 1 || got[0].Version != "0.29.0" || got[0].OnPath != 1 || got[0].InGUI != 1 {
		t.Errorf("codex: %+v", got)
	}
	var ran [][]string
	for _, c := range r.Calls() {
		ran = append(ran, c.Args)
	}
	if want := [][]string{{codex, "--version"}}; !reflect.DeepEqual(ran, want) {
		t.Errorf("ran %q, want %q", ran, want)
	}
	if !found["claude"].Found() || found["gemini"].Found() {
		t.Error("found: claude must be, gemini must not")
	}
}

// A server's command is found on the terminal's PATH or at its path; the
// path of one by name is the first on PATH.
func TestMCPCommands(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(root, "home")
	bin := filepath.Join(root, "bin")
	npx := executable(t, filepath.Join(bin, "npx"))
	server := executable(t, filepath.Join(root, "opt", "server"))
	tree(t, home, map[string]string{".cursor/mcp.json": `{"mcpServers": {
		"byName": {"command": "npx"}, "byPath": {"command": "` + server + `"},
		"gone": {"command": "` + filepath.Join(root, "opt", "gone") + `"}, "home": {"command": "~/bin/x"}}}`}, nil)
	got, errs := MCP(sysenv.Env{"HOME=" + home, "PATH=" + bin})
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	type check struct {
		name, path string
		missing    bool
	}
	var checks []check
	for _, s := range got {
		checks = append(checks, check{s.Name, s.CommandPath, s.Missing})
	}
	want := []check{{"byName", npx, false}, {"byPath", server, false}, {"gone", "", true}, {"home", "", false}}
	if !reflect.DeepEqual(checks, want) {
		t.Errorf("got  %+v\nwant %+v", checks, want)
	}
}

// A mise shim leads to mise itself: the shim is asked, not mise, which
// would tell its own version.
func TestDetectShimVersion(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "home")
	mise := executable(t, filepath.Join(root, "bin", "mise"))
	shims := filepath.Join(home, ".local", "share", "mise", "shims")
	if err := os.MkdirAll(shims, 0o755); err != nil {
		t.Fatal(err)
	}
	shim := filepath.Join(shims, "gemini")
	if err := os.Symlink(mise, shim); err != nil {
		t.Fatal(err)
	}
	term := sysenv.Env{"HOME=" + home, "PATH=" + shims}
	r := &run.Fake{}
	r.Stdout("0.68.0\n", shim, "--version")
	r.Stdout("2026.11.1 linux-arm64\n", mise, "--version")
	got := byID(Detect(t.Context(), r, term, sysenv.Env{}))["gemini"].Installations
	if len(got) != 1 || !got[0].Source.Shim || got[0].Version != "0.68.0" {
		t.Errorf("gemini: %+v", got)
	}
}

// A Homebrew cask carrying its binary in a subdirectory (such as
// Caskroom/codex/0.174.0/bin/codex) gets its version from the Caskroom path
// without running the binary; a Cellar runtime hosting an agent still runs
// --version so Node's version is never reported as the agent's.
func TestDetectCaskVersion(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	brew := filepath.Join(root, "brew")
	bin := filepath.Join(brew, "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	codexReal := executable(t, filepath.Join(brew, "Caskroom", "codex", "0.174.0", "bin", "codex"))
	if err := os.Symlink(codexReal, filepath.Join(bin, "codex")); err != nil {
		t.Fatal(err)
	}
	agyReal := executable(t, filepath.Join(brew, "Caskroom", "antigravity-cli", "1.5.25,4542227695927296", ".homebrew-command-wrappers", "agy"))
	if err := os.Symlink(agyReal, filepath.Join(bin, "agy")); err != nil {
		t.Fatal(err)
	}
	geminiReal := executable(t, filepath.Join(brew, "Cellar", "node", "24.0.0", "bin", "gemini"))
	if err := os.Symlink(geminiReal, filepath.Join(bin, "gemini")); err != nil {
		t.Fatal(err)
	}
	term := sysenv.Env{"HOME=" + filepath.Join(root, "home"), "HOMEBREW_PREFIX=" + brew, "PATH=" + bin}
	r := &run.Fake{}
	r.Stdout("0.68.0\n", geminiReal, "--version")

	found := byID(Detect(t.Context(), r, term, sysenv.Env{}))
	if got := found["codex"].Installations; len(got) != 1 || got[0].Version != "0.174.0" {
		t.Errorf("codex: %+v", got)
	}
	if got := found["antigravity"].Installations; len(got) != 1 || got[0].Version != "1.5.25" {
		t.Errorf("antigravity: %+v", got)
	}
	if got := found["gemini"].Installations; len(got) != 1 || got[0].Version != "0.68.0" {
		t.Errorf("gemini: %+v", got)
	}
	var ran [][]string
	for _, c := range r.Calls() {
		ran = append(ran, c.Args)
	}
	if want := [][]string{{geminiReal, "--version"}}; !reflect.DeepEqual(ran, want) {
		t.Errorf("ran %q, want %q", ran, want)
	}
}
