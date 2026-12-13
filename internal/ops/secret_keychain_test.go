package ops

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Blinks44/hearth/internal/ai"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/secretstore"
	"github.com/Blinks44/hearth/internal/sysenv"
)

func TestMCPSecretKeychainPlan_JSONAndRollback(t *testing.T) {
	home := t.TempDir()
	env := sysenv.Env{"HOME=" + home, "USERPROFILE=" + home}
	cfgPath := filepath.Join(home, ".cursor", "mcp.json")
	if err := os.MkdirAll(filepath.Dir(cfgPath), 0o755); err != nil {
		t.Fatal(err)
	}
	const secretVal = "ghp_keychain_secret_987654"
	before := `{
  "mcpServers": {
    "github": {
      "command": "npx",
      "args": ["-y", "@modelcontextprotocol/server-github"],
      "env": {
        "GITHUB_TOKEN": "` + secretVal + `"
      }
    }
  }
}
`
	if err := os.WriteFile(cfgPath, []byte(before), 0o600); err != nil {
		t.Fatal(err)
	}

	servers, errs := ai.MCP(env)
	if len(errs) > 0 || len(servers) != 1 {
		t.Fatalf("ai.MCP = %v, errs=%v", servers, errs)
	}
	s := servers[0]
	if !SecretKeychainMovable(s) {
		t.Fatalf("expected SecretKeychainMovable=true for %+v", s)
	}

	mem := secretstore.NewMemoryStore()
	hearthExe := filepath.Join(home, "hearth")
	plan, err := MCPSecretKeychainPlan(s, hearthExe, mem, env, func(id string) string { return id })
	if err != nil {
		t.Fatalf("MCPSecretKeychainPlan: %v", err)
	}
	// Diff must never expose the plaintext secret.
	for _, st := range plan.Steps {
		if st.Edit != nil {
			for _, ln := range st.Edit.PreviewDiff() {
				if strings.Contains(ln.Text, secretVal) {
					t.Fatalf("diff leaked secret: %q", ln.Text)
				}
			}
		}
	}

	res := Execute(context.Background(), nil, plan, io.Discard, func(State) {})
	if res.Phase != Succeeded {
		t.Fatalf("Execute phase = %v, err = %q, log = %v", res.Phase, res.Err, res.Log)
	}
	gotSecret, err := mem.Get("env:GITHUB_TOKEN")
	if err != nil || gotSecret != secretVal {
		t.Fatalf("keychain value = %q, err=%v", gotSecret, err)
	}
	afterRaw, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(afterRaw), secretVal) {
		t.Fatalf("config still contains plaintext secret:\n%s", afterRaw)
	}
	if !strings.Contains(string(afterRaw), `"env"`) || !strings.Contains(string(afterRaw), `"exec"`) {
		t.Fatalf("expected hearth env exec wrapper in config:\n%s", afterRaw)
	}

	// Verify re-scan sees KeychainSecrets and zero PlainEnv.
	afterServers, _ := ai.MCP(env)
	if len(afterServers) != 1 {
		t.Fatalf("rescan count = %d", len(afterServers))
	}
	if len(afterServers[0].PlainEnv) != 0 {
		t.Fatalf("PlainEnv not empty after move: %v", afterServers[0].PlainEnv)
	}
	if !slices.Contains(afterServers[0].KeychainSecrets, "GITHUB_TOKEN") {
		t.Fatalf("KeychainSecrets = %v, want GITHUB_TOKEN", afterServers[0].KeychainSecrets)
	}
}

func TestMCPSecretKeychainPlan_TOMLAndDoubleWrapGuard(t *testing.T) {
	home := t.TempDir()
	env := sysenv.Env{"HOME=" + home, "USERPROFILE=" + home}
	cfgPath := filepath.Join(home, ".codex", "config.toml")
	if err := os.MkdirAll(filepath.Dir(cfgPath), 0o755); err != nil {
		t.Fatal(err)
	}
	hearthExe := filepath.Join(home, "hearth")
	before := `[mcp_servers.linear]
command = ` + `"` + filepath.ToSlash(hearthExe) + `"` + `
args = ["env", "exec", "--secret", "EXISTING_KEY", "--", "npx", "-y", "linear-mcp"]

[mcp_servers.linear.env]
LINEAR_API_KEY = "lin_api_secret_111"
`
	if err := os.WriteFile(cfgPath, []byte(before), 0o600); err != nil {
		t.Fatal(err)
	}

	servers, errs := ai.MCP(env)
	if len(errs) > 0 || len(servers) != 1 {
		t.Fatalf("ai.MCP = %v, errs=%v", servers, errs)
	}

	mem := secretstore.NewMemoryStore()
	plan, err := MCPSecretKeychainPlan(servers[0], hearthExe, mem, env, func(id string) string { return id })
	if err != nil {
		t.Fatalf("MCPSecretKeychainPlan: %v", err)
	}
	res := Execute(context.Background(), nil, plan, io.Discard, func(State) {})
	if res.Phase != Succeeded {
		t.Fatalf("Execute phase = %v, err = %q", res.Phase, res.Err)
	}

	afterServers, _ := ai.MCP(env)
	if len(afterServers) != 1 {
		t.Fatalf("rescan count = %d", len(afterServers))
	}
	if !slices.Contains(afterServers[0].KeychainSecrets, "EXISTING_KEY") || !slices.Contains(afterServers[0].KeychainSecrets, "LINEAR_API_KEY") {
		t.Fatalf("KeychainSecrets = %v", afterServers[0].KeychainSecrets)
	}
	// Ensure we did not double-wrap `env exec`.
	argsJoined := strings.Join(afterServers[0].Args, " ")
	if strings.Count(argsJoined, "env exec") != 1 {
		t.Fatalf("double wrapped args: %q", argsJoined)
	}
}

func TestMCPSecretKeychainPlan_RollsBackKeychainOnConfigFailure(t *testing.T) {
	home := t.TempDir()
	env := sysenv.Env{"HOME=" + home, "USERPROFILE=" + home}
	cfgPath := filepath.Join(home, ".cursor", "mcp.json")
	if err := os.MkdirAll(filepath.Dir(cfgPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfgPath, []byte(`{"mcpServers":{"demo":{"command":"npx","env":{"API_KEY":"secret_rollback"}}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	servers, _ := ai.MCP(env)
	mem := secretstore.NewMemoryStore()
	plan, err := MCPSecretKeychainPlan(servers[0], filepath.Join(home, "hearth"), mem, env, func(id string) string { return id })
	if err != nil {
		t.Fatal(err)
	}
	// Force Verify to fail to trigger Undo on the keychain step.
	plan.Verify = func(context.Context) (string, error) {
		return "", os.ErrInvalid
	}
	res := Execute(context.Background(), nil, plan, io.Discard, func(State) {})
	if res.Phase != NotVerified {
		t.Fatalf("expected NotVerified, got %v", res.Phase)
	}
	if _, err := mem.Get("env:API_KEY"); err == nil {
		t.Fatalf("expected keychain entry to be rolled back on verification failure")
	}
}

func TestSecretKeychainMovable_RejectsHTTP(t *testing.T) {
	if SecretKeychainMovable(inventory.MCPServer{Transport: "http", PlainEnv: []string{"TOKEN"}, Agent: "cursor", File: "/tmp/mcp.json"}) {
		t.Fatal("HTTP server should not be keychain-movable via hearth env exec")
	}
}
