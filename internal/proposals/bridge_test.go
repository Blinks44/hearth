package proposals

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
)

func TestBridge(t *testing.T) {
	dir := t.TempDir()
	q := Request{IssueID: strings.Repeat("a", 64)}
	if err := Send(t.Context(), dir, q); !errors.Is(err, ErrNoWindow) {
		t.Fatal(err)
	}
	var calls atomic.Int32
	stop, err := Listen(dir, func(_ context.Context, got Request) error {
		if !reflect.DeepEqual(got, q) {
			t.Errorf("got %+v want %+v", got, q)
		}
		calls.Add(1)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	data, err := os.ReadFile(filepath.Join(dir, "mcp-bridge.json"))
	if err != nil {
		t.Fatal(err)
	}
	var ep endpoint
	if err = json.Unmarshal(data, &ep); err != nil {
		t.Fatal(err)
	}
	// Local browser requests and callers without the file's token are refused.
	res, err := http.Post("http://"+ep.Address+"/propose", "application/json", strings.NewReader(`{"issue_id":"`+q.IssueID+`"}`))
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusForbidden || calls.Load() != 0 {
		t.Fatal("unauthenticated request reached window")
	}
	if err = Send(t.Context(), dir, q); err != nil || calls.Load() != 1 {
		t.Fatalf("send: %v calls %d", err, calls.Load())
	}
	for _, body := range []string{`{"issue_id":"bad"}`, `{"issue_id":"` + q.IssueID + `","command":"rm"}`} {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, "http://"+ep.Address+"/propose", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+ep.Token)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		if res.StatusCode != http.StatusBadRequest || calls.Load() != 1 {
			t.Fatal("invalid request reached window")
		}
	}
	stop()
	if err = Send(t.Context(), dir, q); !errors.Is(err, ErrNoWindow) {
		t.Fatal(err)
	}
}

func TestBridgeProposalKinds(t *testing.T) {
	dir := t.TempDir()
	projDir := filepath.Join(t.TempDir(), "app")
	valid := []Request{
		{Kind: KindFix, IssueID: strings.Repeat("b", 64)},
		{Kind: KindProjectPrepare, Project: projDir},
		{Kind: KindStopProcess, Port: "3000", PID: "4242"},
		{Kind: KindServiceAction, Service: "postgresql@16", Action: "restart"},
		{Kind: KindSkillAction, Action: "link_all", Skill: "my-skill"},
		{Kind: KindSkillAction, Action: "merge_duplicates"},
		{Kind: KindToolInstall, Tool: "node", Version: "22.14.0"},
		{Kind: KindCleanup, Kinds: []string{"cache", "docker"}},
		{Kind: KindCleanup},
		{Kind: KindKubeAction, Context: "corp-staging", Namespace: "payments", ResourceKind: "Deployment", ResourceName: "api", Action: "restart"},
		{Kind: KindKubeAction, Context: "corp-staging", Namespace: "payments", ResourceKind: "StatefulSet", ResourceName: "db", Action: "scale", Replicas: new(2)},
		{Kind: KindDockerAction, Context: "colima", Container: "api-worker", Action: "restart"},
	}
	var received []Request
	stop, err := Listen(dir, func(_ context.Context, got Request) error {
		received = append(received, got)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	for _, req := range valid {
		if !req.Valid() {
			t.Fatalf("expected valid: %+v", req)
		}
		if err := Send(t.Context(), dir, req); err != nil {
			t.Fatalf("Send(%+v): %v", req, err)
		}
	}
	if len(received) != len(valid) {
		t.Fatalf("received %d, want %d", len(received), len(valid))
	}
	invalid := []Request{
		{Kind: "unknown"},
		{Kind: KindProjectPrepare, Project: "relative/path"},
		{Kind: KindStopProcess, Port: "abc", PID: "42"},
		{Kind: KindStopProcess, Port: "3000", PID: ""},
		{Kind: KindServiceAction, Service: "postgres", Action: "drop"},
		{Kind: KindSkillAction, Action: "link_all", Skill: ""},
		{Kind: KindSkillAction, Action: "exec", Skill: "x"},
		{Kind: KindToolInstall, Tool: ""},
		{Kind: KindToolInstall, Tool: "node\nrm"},
		{Kind: KindToolInstall, Tool: "ubi:attacker/repo", Version: "1.0.0"},
		{Kind: KindToolInstall, Tool: "node", Version: "--global"},
		{Kind: KindCleanup, Kinds: []string{""}},
		{Kind: KindKubeAction, Context: "corp-staging", Namespace: "payments", ResourceKind: "Secret", ResourceName: "creds", Action: "restart"},
		{Kind: KindKubeAction, Context: "corp-staging", Namespace: "payments", ResourceKind: "DaemonSet", ResourceName: "agent", Action: "scale", Replicas: new(1)},
		{Kind: KindKubeAction, Context: "corp-staging", Namespace: "payments", ResourceKind: "Deployment", ResourceName: "api", Action: "scale", Replicas: new(101)},
		{Kind: KindKubeAction, Context: "corp-staging", Namespace: "payments", ResourceKind: "Deployment", ResourceName: "api", Action: "delete"},
		{Kind: KindDockerAction, Container: "api", Action: "rm"},
		{Kind: KindDockerAction, Container: "", Action: "restart"},
	}
	for _, req := range invalid {
		if req.Valid() {
			t.Fatalf("expected invalid: %+v", req)
		}
		if err := Send(t.Context(), dir, req); err == nil {
			t.Fatalf("Send accepted invalid: %+v", req)
		}
	}
}

func TestBridgeRefusalAndCancellation(t *testing.T) {
	dir := t.TempDir()
	q := Request{IssueID: strings.Repeat("a", 64)}
	entered := make(chan struct{})
	stop, err := Listen(dir, func(ctx context.Context, _ Request) error {
		close(entered)
		<-ctx.Done()
		return errors.New("window closed")
	})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- Send(t.Context(), dir, q) }()
	<-entered
	stop()
	if err := <-done; err == nil {
		t.Fatal("closed window accepted request")
	}
}

func TestBridgeV2Routes(t *testing.T) {
	dir := t.TempDir()
	projDir := t.TempDir()

	var recorded []MCPActivityEntry
	stop, err := ListenWithBridge(dir, BridgeHandlers{
		Capabilities: func() MCPCapabilities {
			return MCPCapabilities{Enabled: true, Diagnostics: true, RuntimeLogs: true, Docker: true, Kubernetes: true, Databases: true, Proposals: true}
		},
		Propose: func(_ context.Context, req Request) (ProposalReply, error) {
			st := StatusPending
			if req.EffectiveKind() == KindDBQuery {
				st = StatusOpenedForReview
			}
			return ProposalReply{ProposalID: "p-42", Status: st, Message: "opened"}, nil
		},
		ProposalStatus: func(_ context.Context, id string) (ProposalReply, error) {
			if id == "p-42" {
				return ProposalReply{ProposalID: "p-42", Status: StatusApproved, Message: "done"}, nil
			}
			return ProposalReply{}, errors.New("not found")
		},
		ListDBProfiles: func(_ context.Context, _ string) ([]DBProfileSummary, error) {
			return []DBProfileSummary{{ID: "pg1", Name: "Local PG", Engine: "postgres", Environment: "local", ReadOnly: true}}, nil
		},
		GetDBSchema: func(_ context.Context, req DBSchemaRequest) (DBSchemaResult, error) {
			return DBSchemaResult{Profile: req.Profile, Engine: "postgres", Tables: []DBTableSummary{{Name: "users", Kind: "table"}}}, nil
		},
		RunDBQuery: func(_ context.Context, req DBQueryRequest) (DBQueryResult, error) {
			return DBQueryResult{Profile: req.Profile, Columns: []string{"n"}, Rows: [][]string{{"1"}}, RowCount: 1}, nil
		},
		GetRuntimeLogs: func(_ context.Context, req RuntimeLogsRequest) (RuntimeLogsResult, error) {
			return RuntimeLogsResult{Source: req.Source, Target: req.Service, Lines: []string{"ready"}}, nil
		},
		ListKubeContexts: func(_ context.Context, _ string) ([]KubeContextSummary, error) {
			return []KubeContextSummary{{Name: "corp-staging", Namespace: "payments", Current: true}}, nil
		},
		InspectKube: func(_ context.Context, req KubeInspectRequest) (KubeInspectResult, error) {
			return KubeInspectResult{Context: req.Context, Namespace: req.Namespace, Summary: &KubeOverviewCounts{TotalPods: 2, UnhealthyPods: 1}}, nil
		},
		InspectDocker: func(_ context.Context, req DockerInspectRequest) (DockerInspectResult, error) {
			return DockerInspectResult{Context: req.Context, Containers: []DockerContainerSummary{{ID: "c1", Name: "api"}}}, nil
		},
		RuntimeSummary: func(_ context.Context) (LiveRuntimeSummary, error) {
			return LiveRuntimeSummary{AllowedKubeContexts: []string{"corp-staging"}, AllowedDBProfiles: []string{"Local PG"}}, nil
		},
		RecordActivity: func(e MCPActivityEntry) {
			recorded = append(recorded, e)
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer stop()

	caps, err := GetCapabilities(t.Context(), dir)
	if err != nil || !caps.Enabled || !caps.Databases || !caps.Docker || !caps.Kubernetes {
		t.Fatalf("GetCapabilities: %+v err=%v", caps, err)
	}

	reply, err := SendProposal(t.Context(), dir, Request{
		Kind:       KindDBQuery,
		Profile:    "pg1",
		SQL:        "UPDATE users SET active = true WHERE id = 1;",
		PreviewSQL: "SELECT id FROM users WHERE id = 1;",
		Title:      "activate.sql",
	})
	if err != nil || reply.ProposalID != "p-42" || reply.Status != StatusOpenedForReview {
		t.Fatalf("SendProposal(db_query): %+v err=%v", reply, err)
	}

	wsReply, err := SendProposal(t.Context(), dir, Request{
		Kind:    KindWorkspaceAction,
		Project: projDir,
		Action:  "restart",
	})
	if err != nil || wsReply.Status != StatusPending {
		t.Fatalf("SendProposal(workspace): %+v err=%v", wsReply, err)
	}

	st, err := GetProposalStatus(t.Context(), dir, "p-42")
	if err != nil || st.Status != StatusApproved {
		t.Fatalf("GetProposalStatus: %+v err=%v", st, err)
	}

	profs, err := ListDBProfiles(t.Context(), dir, "claude-code")
	if err != nil || len(profs) != 1 || profs[0].ID != "pg1" {
		t.Fatalf("ListDBProfiles: %+v err=%v", profs, err)
	}

	sch, err := GetDBSchema(t.Context(), dir, DBSchemaRequest{Profile: "pg1"})
	if err != nil || len(sch.Tables) != 1 || sch.Tables[0].Name != "users" {
		t.Fatalf("GetDBSchema: %+v err=%v", sch, err)
	}

	qr, err := RunDBQuery(t.Context(), dir, DBQueryRequest{Profile: "pg1", Query: "SELECT 1"})
	if err != nil || qr.RowCount != 1 {
		t.Fatalf("RunDBQuery: %+v err=%v", qr, err)
	}

	logs, err := GetRuntimeLogs(t.Context(), dir, RuntimeLogsRequest{Source: "script", Service: "api", Lines: 20})
	if err != nil || len(logs.Lines) != 1 || logs.Lines[0] != "ready" {
		t.Fatalf("GetRuntimeLogs: %+v err=%v", logs, err)
	}

	kctxs, err := ListKubeContexts(t.Context(), dir, "claude-code")
	if err != nil || len(kctxs) != 1 || kctxs[0].Name != "corp-staging" {
		t.Fatalf("ListKubeContexts: %+v err=%v", kctxs, err)
	}

	kres, err := InspectKube(t.Context(), dir, KubeInspectRequest{Context: "corp-staging", Namespace: "payments"})
	if err != nil || kres.Context != "corp-staging" || kres.Summary == nil || kres.Summary.UnhealthyPods != 1 {
		t.Fatalf("InspectKube: %+v err=%v", kres, err)
	}

	dres, err := InspectDocker(t.Context(), dir, DockerInspectRequest{Context: "colima"})
	if err != nil || dres.Context != "colima" || len(dres.Containers) != 1 || dres.Containers[0].Name != "api" {
		t.Fatalf("InspectDocker: %+v err=%v", dres, err)
	}

	rsum, err := GetRuntimeSummary(t.Context(), dir)
	if err != nil || len(rsum.AllowedKubeContexts) != 1 || rsum.AllowedKubeContexts[0] != "corp-staging" {
		t.Fatalf("GetRuntimeSummary: %+v err=%v", rsum, err)
	}

	if err := RecordActivity(t.Context(), dir, MCPActivityEntry{Client: "claude", Tool: "db_query", Status: "ok"}); err != nil {
		t.Fatalf("RecordActivity: %v", err)
	}
	if len(recorded) != 1 || recorded[0].Tool != "db_query" {
		t.Fatalf("expected recorded activity, got %+v", recorded)
	}

	// Verify unauthenticated requests are rejected on v2 endpoints.
	raw, err := os.ReadFile(filepath.Join(dir, "mcp-bridge.json"))
	if err != nil {
		t.Fatal(err)
	}
	var ep endpoint
	if err := json.Unmarshal(raw, &ep); err != nil {
		t.Fatal(err)
	}
	res, err := http.Get("http://" + ep.Address + "/mcp/capabilities")
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusForbidden {
		t.Fatalf("unauthenticated /mcp/capabilities status=%d want 403", res.StatusCode)
	}
}
