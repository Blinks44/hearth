package ai

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/store"
)

func TestComputeMCPProfileStats(t *testing.T) {
	servers := []inventory.MCPServer{
		{Name: "github", Agent: "claude", Disabled: false},
		{Name: "github", Agent: "codex", Disabled: false},
		{Name: "linear", Agent: "claude", Disabled: false},
		{Name: "playwright", Agent: "claude", Disabled: true},
	}
	checks := map[string]MCPCheckSummary{
		"github":     {Tools: 46, SchemaTokens: 6400},
		"linear":     {Tools: 18, SchemaTokens: 2800},
		"playwright": {Tools: 22, SchemaTokens: 3500},
	}
	stats := ComputeMCPProfileStats(servers, checks)
	if stats.TotalServers != 3 || stats.ActiveServers != 2 {
		t.Fatalf("servers = %d/%d, want 2/3", stats.ActiveServers, stats.TotalServers)
	}
	if stats.ActiveTools != 64 {
		t.Fatalf("activeTools = %d, want 64", stats.ActiveTools)
	}
	if stats.ActiveTokens != 9200 || stats.SavedTokens != 3500 || !stats.HasChecks {
		t.Fatalf("tokens = %+v, want active=9200 saved=3500 hasChecks=true", stats)
	}

	p := store.MCPProfile{ID: "min", Name: "Minimal", Servers: []string{"github"}, Agents: []string{"claude"}}
	if !ProfileIncludesServer(p, "GitHub") || ProfileIncludesServer(p, "linear") {
		t.Fatalf("ProfileIncludesServer mismatch")
	}
	if !ProfileMatchesAgent(p, "claude") || ProfileMatchesAgent(p, "codex") {
		t.Fatalf("ProfileMatchesAgent mismatch")
	}
}

func TestMaskMCP_HearthEnvExecPreservesKeychainNames(t *testing.T) {
	s := inventory.MCPServer{
		Name:      "postgres",
		Transport: "stdio",
		Command:   "/Applications/Hearth.app/Contents/MacOS/hearth",
		Args:      []string{"env", "exec", "--secret", "DATABASE_URL", "--secret", "API_TOKEN", "--", "npx", "-y", "server-postgres"},
	}
	m := MaskMCP(s)
	if !slices.Equal(m.KeychainSecrets, []string{"API_TOKEN", "DATABASE_URL"}) {
		t.Fatalf("KeychainSecrets = %v, want [API_TOKEN DATABASE_URL]", m.KeychainSecrets)
	}
	if slices.Contains(m.Args, inventory.Hidden) {
		t.Fatalf("hearth env exec --secret names must not be masked as secrets: %v", m.Args)
	}
	if plainArgs(m, s.Args, s.URL) {
		t.Fatalf("hearth env exec wrapper must not trigger PlainArgs")
	}
}

func TestEnrichRadarSessions_ProjectWorktreeAndGitHead(t *testing.T) {
	root := t.TempDir()
	projDir := filepath.Join(root, "portal-app")
	wtDir := filepath.Join(root, "portal-app-wt")
	if err := os.MkdirAll(filepath.Join(projDir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projDir, ".git", "HEAD"), []byte("ref: refs/heads/main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Worktree with .git file pointing to gitdir.
	wtGitDir := filepath.Join(projDir, ".git", "worktrees", "feat")
	if err := os.MkdirAll(wtGitDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wtGitDir, "HEAD"), []byte("ref: refs/heads/feat/db-viewer\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(wtDir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wtDir, ".git"), []byte("gitdir: "+wtGitDir+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	sessions := []inventory.ActiveAgentSession{
		{Key: "1", Agent: "claude", Cwd: filepath.Join(wtDir, "sub")},
		{Key: "2", Agent: "codex", Cwd: projDir},
	}
	refs := []RadarProjectRef{
		{
			Dir:  projDir,
			Name: "portal-app",
			Worktrees: []RadarWorktreeRef{
				{Path: wtDir, Branch: "feat/db-viewer"},
			},
		},
	}
	enriched := EnrichRadarSessions(sessions, refs)
	if enriched[0].ProjectName != "portal-app" || enriched[0].Branch != "feat/db-viewer" || enriched[0].WorktreePath != wtDir {
		t.Fatalf("worktree session = %+v", enriched[0])
	}
	if enriched[1].ProjectName != "portal-app" || enriched[1].Branch != "main" {
		t.Fatalf("main session = %+v", enriched[1])
	}
}
