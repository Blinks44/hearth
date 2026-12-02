package ai

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReadConfiguredModel(t *testing.T) {
	home := t.TempDir()
	write := func(rel, content string) string {
		t.Helper()
		p := filepath.Join(home, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		return filepath.Dir(p)
	}

	claudeDir := write(".claude/settings.json", `{"model": "claude-sonnet-4-6"}`)
	codexDir := write(".codex/config.toml", "model = \"gpt-5.4\"\n")
	geminiDir := write(".gemini/settings.json", `{"model": {"name": "gemini-2.5-pro"}}`)
	opencodeDir := write(".config/opencode/opencode.json", "{ // comment\n \"model\": \"anthropic/claude-opus-4-6\" }\n")
	kimiDir := write(".kimi-code/config.toml", "default_model = \"kimi-k2\"\n")
	write(".aider.conf.yml", "model: sonnet\n")

	tests := []struct {
		agent, dir, want string
	}{
		{"claude", claudeDir, "claude-sonnet-4-6"},
		{"codex", codexDir, "gpt-5.4"},
		{"gemini", geminiDir, "gemini-2.5-pro"},
		{"opencode", opencodeDir, "anthropic/claude-opus-4-6"},
		{"kimi", kimiDir, "kimi-k2"},
		{"aider", "", "sonnet"},
		{"devin", home, ""},
	}
	for _, tt := range tests {
		if got := readConfiguredModel(tt.agent, tt.dir, home); got != tt.want {
			t.Errorf("readConfiguredModel(%q) = %q, want %q", tt.agent, got, tt.want)
		}
	}
}

func TestSkillFilesAndPreview(t *testing.T) {
	root := t.TempDir()
	skillDir := filepath.Join(root, "my-skill")
	write := func(rel string, data []byte) {
		t.Helper()
		p := filepath.Join(skillDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("SKILL.md", []byte("# My Skill\n"))
	write("references/guide.md", []byte("Guide content\n"))
	write("scripts/check.sh", []byte("#!/bin/sh\necho ok\n"))
	write("assets/icon.bin", []byte{0x00, 0x01, 0x02, 0xff})
	write(".hidden/secret.txt", []byte("skip"))

	files, err := SkillFiles(skillDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 4 {
		t.Fatalf("SkillFiles len = %d (%+v), want 4", len(files), files)
	}
	if files[0].Name != "SKILL.md" {
		t.Errorf("first file = %q, want SKILL.md", files[0].Name)
	}

	txt, isText, err := SkillFileText(skillDir, "references/guide.md")
	if err != nil || !isText || txt != "Guide content\n" {
		t.Errorf("SkillFileText(guide.md) = (%q, %v, %v)", txt, isText, err)
	}
	_, isText, err = SkillFileText(skillDir, "assets/icon.bin")
	if err != nil || isText {
		t.Errorf("SkillFileText(icon.bin) = (_, %v, %v), want binary", isText, err)
	}
	if _, _, err := SkillFileText(skillDir, "../outside.txt"); err == nil {
		t.Error("expected error for path traversal")
	}
}

func TestAgentLaunchArgv(t *testing.T) {
	if got := AgentLaunchArgv("claude", "/opt/homebrew/bin/claude"); len(got) != 1 || got[0] != filepath.Clean("/opt/homebrew/bin/claude") {
		t.Errorf("AgentLaunchArgv(cli) = %v", got)
	}
	if got := AgentLaunchArgv("cursor", "/Applications/Cursor.app"); got != nil {
		t.Errorf("AgentLaunchArgv(.app) = %v, want nil", got)
	}
	if got := AgentLaunchArgv("claude", ""); len(got) != 1 || got[0] != "claude" {
		t.Errorf("AgentLaunchArgv(fallback) = %v, want [claude]", got)
	}
	if got := AgentLaunchArgv("unknown-agent", ""); got != nil {
		t.Errorf("AgentLaunchArgv(unknown) = %v, want nil", got)
	}
}
