package mcpserver

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Blinks44/hearth/internal/proposals"
)

func TestProposalTool(t *testing.T) {
	for _, live := range []bool{false, true} {
		t.Run(map[bool]string{false: "closed window", true: "open window"}[live], func(t *testing.T) {
			calls := 0
			server := New(&fakeSource{state: fixture()}, "test", func(_ context.Context, q proposals.Request) error {
				calls++
				if !live {
					return proposals.ErrNoWindow
				}
				return nil
			})
			ct, st := mcp.NewInMemoryTransports()
			ss, err := server.Connect(t.Context(), st, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = ss.Close() }()
			cs, err := mcp.NewClient(&mcp.Implementation{Name: "test"}, nil).Connect(t.Context(), ct, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = cs.Close() }()
			res, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: "propose_fix", Arguments: map[string]any{"issue_id": strings.Repeat("a", 64)}})
			if err != nil || res.IsError == live || calls != 1 {
				t.Fatalf("proposal: %v %+v calls %d", err, res, calls)
			}
			res, err = cs.CallTool(t.Context(), &mcp.CallToolParams{Name: "propose_fix", Arguments: map[string]any{"issue_id": "invalid"}})
			if err != nil || !res.IsError || calls != 1 {
				t.Fatal("invalid request forwarded")
			}
		})
	}
}

func TestStage4ProposalTools(t *testing.T) {
	br := newFakeBridge()
	caps := DefaultCapabilities()
	cs := clientWithOptions(t, &fakeSource{state: fixture()}, Options{Bridge: br, Capabilities: &caps})

	projDir := t.TempDir()
	cases := []struct {
		name       string
		args       map[string]any
		wantKind   string
		wantStatus string
		wantErr    bool
	}{
		{
			name:       "propose_fix",
			args:       map[string]any{"issue_id": strings.Repeat("c", 64)},
			wantKind:   proposals.KindFix,
			wantStatus: string(proposals.StatusPending),
		},
		{
			name: "propose_db_query",
			args: map[string]any{
				"profile":     "db-local",
				"sql":         "UPDATE users SET active = true WHERE id = 1;",
				"preview_sql": "SELECT id, active FROM users WHERE id = 1;",
				"title":       "activate_user.sql",
				"reason":      "Activate dev test account",
			},
			wantKind:   proposals.KindDBQuery,
			wantStatus: string(proposals.StatusOpenedForReview),
		},
		{
			name:    "propose_db_query",
			args:    map[string]any{"profile": "db-local", "sql": ""},
			wantErr: true,
		},
		{
			name:       "propose_workspace_action",
			args:       map[string]any{"project": projDir, "action": "restart", "reason": "Apply env change"},
			wantKind:   proposals.KindWorkspaceAction,
			wantStatus: string(proposals.StatusPending),
		},
		{
			name:    "propose_workspace_action",
			args:    map[string]any{"project": "relative/dir", "action": "restart"},
			wantErr: true,
		},
		{
			name:    "propose_workspace_action",
			args:    map[string]any{"project": projDir, "action": "destroy"},
			wantErr: true,
		},
		{
			name: "propose_kube_action",
			args: map[string]any{
				"context":       "corp-staging",
				"namespace":     "payments",
				"resource_kind": "deploy",
				"resource_name": "checkout-api",
				"action":        "restart",
				"reason":        "Recover from stale config",
			},
			wantKind:   proposals.KindKubeAction,
			wantStatus: string(proposals.StatusPending),
		},
		{
			name: "propose_kube_action",
			args: map[string]any{
				"context":       "corp-staging",
				"namespace":     "payments",
				"resource_kind": "StatefulSet",
				"resource_name": "worker",
				"action":        "scale",
				"replicas":      3,
			},
			wantKind:   proposals.KindKubeAction,
			wantStatus: string(proposals.StatusPending),
		},
		{
			name: "propose_kube_action",
			args: map[string]any{
				"context":       "corp-staging",
				"namespace":     "payments",
				"resource_kind": "Secret",
				"resource_name": "db-creds",
				"action":        "restart",
			},
			wantErr: true,
		},
		{
			name: "propose_kube_action",
			args: map[string]any{
				"context":       "corp-staging",
				"namespace":     "payments",
				"resource_kind": "DaemonSet",
				"resource_name": "node-agent",
				"action":        "scale",
				"replicas":      2,
			},
			wantErr: true,
		},
		{
			name: "propose_kube_action",
			args: map[string]any{
				"context":       "corp-staging",
				"namespace":     "payments",
				"resource_kind": "Deployment",
				"resource_name": "checkout-api",
				"action":        "scale",
				"replicas":      101,
			},
			wantErr: true,
		},
		{
			name: "propose_kube_action",
			args: map[string]any{
				"context":       "corp-staging",
				"namespace":     "payments",
				"resource_kind": "Deployment",
				"resource_name": "checkout-api",
				"action":        "scale",
				"replicas":      -1,
			},
			wantErr: true,
		},
		{
			name: "propose_docker_action",
			args: map[string]any{
				"context":   "colima",
				"container": "api-worker",
				"action":    "restart",
				"reason":    "Reload after crash",
			},
			wantKind:   proposals.KindDockerAction,
			wantStatus: string(proposals.StatusPending),
		},
		{
			name: "propose_docker_action",
			args: map[string]any{
				"container": "api-worker",
				"action":    "rm",
			},
			wantErr: true,
		},
	}

	expectedCalls := 0
	for _, tc := range cases {
		res, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: tc.name, Arguments: tc.args})
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if res.IsError != tc.wantErr {
			t.Fatalf("%s(%v): IsError=%v want %v", tc.name, tc.args, res.IsError, tc.wantErr)
		}
		if !tc.wantErr {
			expectedCalls++
			last := br.proposed[len(br.proposed)-1]
			if last.EffectiveKind() != tc.wantKind {
				t.Fatalf("%s: got kind %q want %q", tc.name, last.EffectiveKind(), tc.wantKind)
			}
			raw, _ := json.Marshal(res.StructuredContent)
			if !strings.Contains(string(raw), tc.wantStatus) || !strings.Contains(string(raw), `"prop-1"`) {
				t.Fatalf("%s: unexpected result %s", tc.name, raw)
			}
		}
	}
	if len(br.proposed) != expectedCalls {
		t.Fatalf("forwarded %d requests, want %d", len(br.proposed), expectedCalls)
	}
}
