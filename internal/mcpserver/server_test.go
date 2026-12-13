package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Blinks44/hearth/internal/aiquota"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/projects"
	"github.com/Blinks44/hearth/internal/proposals"
)

type fakeSource struct {
	state   State
	err     error
	refresh bool
}

func (f *fakeSource) Get(_ context.Context, refresh bool) (State, error) {
	f.refresh = refresh
	return f.state, f.err
}

type fakeBridge struct {
	mu          sync.Mutex
	caps        proposals.MCPCapabilities
	profiles    []proposals.DBProfileSummary
	schema      proposals.DBSchemaResult
	queryRes    proposals.DBQueryResult
	logsRes     proposals.RuntimeLogsResult
	lastLogsReq proposals.RuntimeLogsRequest
	kubeCtxs    []proposals.KubeContextSummary
	kubeRes     proposals.KubeInspectResult
	dockerRes   proposals.DockerInspectResult
	runtimeSum  proposals.LiveRuntimeSummary
	statuses    map[string]proposals.ProposalReply
	proposed    []proposals.Request
	activity    []proposals.MCPActivityEntry
	proposeE    error
}

func newFakeBridge() *fakeBridge {
	return &fakeBridge{
		caps: DefaultCapabilities(),
		profiles: []proposals.DBProfileSummary{
			{ID: "db-local", Name: "Local Postgres", Engine: "postgres", Environment: "local", ReadOnly: true},
		},
		schema: proposals.DBSchemaResult{
			Profile:     "Local Postgres",
			Engine:      "postgres",
			Environment: "local",
			Database:    "app",
			Tables:      []proposals.DBTableSummary{{Schema: "public", Name: "users", Kind: "table", RowEstimate: 42}},
		},
		queryRes: proposals.DBQueryResult{
			Profile:     "Local Postgres",
			Engine:      "postgres",
			Environment: "local",
			Database:    "app",
			Columns:     []string{"id", "email"},
			Rows:        [][]string{{"1", "dev@example.com"}},
			RowCount:    1,
		},
		logsRes: proposals.RuntimeLogsResult{
			Source: "script",
			Target: "api",
			Lines:  []string{"server listening on :3000"},
		},
		kubeCtxs: []proposals.KubeContextSummary{
			{Name: "corp-staging", Cluster: "eks-staging", Namespace: "payments", Current: true},
		},
		kubeRes: proposals.KubeInspectResult{
			Context:   "corp-staging",
			Namespace: "payments",
			Summary:   &proposals.KubeOverviewCounts{TotalPods: 1, UnhealthyPods: 1, WarningEvents: 1},
			Pods: []proposals.KubePodSummary{
				{
					Name:      "checkout-api-7f8b",
					Namespace: "payments",
					Phase:     "Running",
					Ready:     "0/1",
					Reason:    "CrashLoopBackOff",
					Restarts:  4,
					Problem:   true,
					Containers: []proposals.KubeContainerSummary{
						{Name: "api", State: "waiting", Reason: "CrashLoopBackOff", LastReason: "OOMKilled", LastExitCode: 137},
					},
				},
			},
			Events: []proposals.KubeEventSummary{
				{Type: "Warning", Reason: "BackOff", Object: "Pod/checkout-api-7f8b", Message: "Back-off restarting failed container", Count: 5},
			},
		},
		dockerRes: proposals.DockerInspectResult{
			Context: "colima",
			Detail: &proposals.DockerContainerDetail{
				ID:      "abc123def456",
				Name:    "api-worker",
				Image:   "acme/worker:dev",
				Status:  "running",
				EnvKeys: []string{"DATABASE_URL", "REDIS_URL"},
			},
		},
		runtimeSum: proposals.LiveRuntimeSummary{
			RunningScripts:      []string{"project:api (pid 4242)"},
			RunningWorkspaces:   []string{"/project"},
			ActivePortForwards:  []string{"corp-staging/payments svc/checkout-api 18080->8080"},
			AllowedKubeContexts: []string{"corp-staging"},
			AllowedDBProfiles:   []string{"Local Postgres"},
		},
		statuses: map[string]proposals.ProposalReply{
			"prop-1": {ProposalID: "prop-1", Status: proposals.StatusApproved, Message: "applied"},
		},
	}
}

func (b *fakeBridge) Capabilities(context.Context) (proposals.MCPCapabilities, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.caps, nil
}

func (b *fakeBridge) Propose(_ context.Context, req proposals.Request) (proposals.ProposalReply, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.proposed = append(b.proposed, req)
	if b.proposeE != nil {
		return proposals.ProposalReply{}, b.proposeE
	}
	st := proposals.StatusPending
	if req.EffectiveKind() == proposals.KindDBQuery {
		st = proposals.StatusOpenedForReview
	}
	return proposals.ProposalReply{ProposalID: "prop-1", Status: st}, nil
}

func (b *fakeBridge) ProposalStatus(_ context.Context, id string) (proposals.ProposalReply, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if rep, ok := b.statuses[id]; ok {
		return rep, nil
	}
	return proposals.ProposalReply{}, errors.New("proposal not found")
}

func (b *fakeBridge) ListDBProfiles(context.Context, string) ([]proposals.DBProfileSummary, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.profiles, nil
}

func (b *fakeBridge) GetDBSchema(_ context.Context, _ proposals.DBSchemaRequest) (proposals.DBSchemaResult, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.schema, nil
}

func (b *fakeBridge) RunDBQuery(_ context.Context, _ proposals.DBQueryRequest) (proposals.DBQueryResult, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.queryRes, nil
}

func (b *fakeBridge) GetRuntimeLogs(_ context.Context, req proposals.RuntimeLogsRequest) (proposals.RuntimeLogsResult, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.lastLogsReq = req
	return b.logsRes, nil
}

func (b *fakeBridge) GetRecentHTTPTraffic(_ context.Context, _ proposals.HTTPTrafficRequest) (proposals.HTTPTrafficResult, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return proposals.HTTPTrafficResult{Recording: true, Entries: []proposals.HTTPTrafficEntry{}}, nil
}

func (b *fakeBridge) ListKubeContexts(context.Context, string) ([]proposals.KubeContextSummary, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.kubeCtxs, nil
}

func (b *fakeBridge) InspectKube(_ context.Context, _ proposals.KubeInspectRequest) (proposals.KubeInspectResult, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.kubeRes, nil
}

func (b *fakeBridge) InspectDocker(_ context.Context, _ proposals.DockerInspectRequest) (proposals.DockerInspectResult, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.dockerRes, nil
}

func (b *fakeBridge) GetRuntimeSummary(context.Context) (proposals.LiveRuntimeSummary, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.runtimeSum, nil
}

func (b *fakeBridge) RecordActivity(_ context.Context, entry proposals.MCPActivityEntry) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.activity = append(b.activity, entry)
	return nil
}

func clientWithOptions(t *testing.T, src Source, opts Options) *mcp.ClientSession {
	t.Helper()
	ct, st := mcp.NewInMemoryTransports()
	ss, err := NewWithOptions(src, "test", opts).Connect(t.Context(), st, nil)
	if err != nil {
		t.Fatal(err)
	}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "claude-code"}, nil).Connect(t.Context(), ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cs.Close(); _ = ss.Close() })
	return cs
}

func fixture() State {
	copies := []inventory.Installation{
		{Tool: "node", Version: "22.1.0", Path: "/tools/node22/bin/node", OnPath: 1},
		{Tool: "node", Version: "20.1.0", Path: "/tools/node20/bin/node", OnPath: 2},
	}
	return State{
		Cached:   true,
		Snapshot: inventory.Snapshot{Taken: time.Date(2026, 11, 15, 0, 0, 0, 0, time.UTC), Tools: []inventory.ToolState{{Tool: "node", Installations: copies}}},
		Projects: []projects.Project{{Dir: "/project", Requirements: []projects.Requirement{{Tool: "node", Want: "20", File: ".nvmrc"}}}},
	}
}

func richFixture() State {
	st := fixture()
	today := time.Now().Format("2006-01-02")
	st.Snapshot.Tools = append(st.Snapshot.Tools,
		inventory.ToolState{
			Tool: "docker",
			Installations: []inventory.Installation{
				{Tool: "docker", Version: "28.0.0", Path: "/usr/local/bin/docker", OnPath: 1},
			},
			Docker: &inventory.DockerState{
				Selected:   "colima",
				Running:    1,
				Containers: 2,
				Contexts:   []inventory.DockerContext{{Name: "colima", Engine: "colima", Status: "running", Version: "28.0.0", Local: true, Endpoint: "unix:///tmp/colima.sock"}},
			},
		},
		inventory.ToolState{
			Tool: "cli",
			Cli: &inventory.CliState{
				Contexts:     []inventory.CliContext{{Tool: "kubectl", Name: "kind-dev"}},
				KubeContexts: []inventory.KubeContext{{Name: "kind-dev", Cluster: "kind-dev", Namespace: "default"}},
			},
		},
		inventory.ToolState{
			Tool: "models",
			Models: &inventory.ModelsState{
				Ollama: &inventory.ModelApp{
					Version: "0.6.0",
					Port:    "11434",
					Dir:     "/home/u/.ollama",
					Models:  []inventory.Model{{Name: "llama3.2:latest", Size: 2_000_000_000, Downloaded: time.Now()}},
				},
			},
		},
	)
	st.Snapshot.Agents = []inventory.Agent{
		{
			ID: "claude",
			Instructions: &inventory.GlobalInstructions{
				State:  "linked",
				Active: "/home/u/.claude/CLAUDE.md",
				Native: inventory.InstructionFile{Path: "/home/u/.claude/CLAUDE.md", Exists: true, Link: true},
			},
		},
	}
	st.Snapshot.Skills = []inventory.Skill{
		{Name: "broken-skill", Broken: true, Dir: "/home/u/.agents/skills/broken-skill", Paths: []inventory.SkillPath{{Path: "/home/u/.claude/skills/broken-skill", Agents: []string{"claude"}, Link: true}}},
	}
	st.Snapshot.Sessions = []inventory.AgentSession{
		{ID: "sess-1", Agent: "claude", Usage: []inventory.TokenUsage{{Day: today, Model: "claude-sonnet-4", Input: 1000, Output: 500}}},
	}
	st.Quotas = &aiquota.Snapshot{
		CheckedAt: time.Now(),
		Providers: []aiquota.ProviderQuota{
			{
				Provider:  aiquota.ProviderClaude,
				Name:      "Claude Code",
				Plan:      "Max",
				Status:    aiquota.StatusOK,
				UpdatedAt: time.Now(),
				Windows: []aiquota.QuotaWindow{{
					ID:       "five_hour",
					Kind:     aiquota.WindowSession,
					Used:     28,
					ResetsAt: time.Now().Add(2 * time.Hour),
					Duration: 5 * time.Hour,
				}},
			},
		},
	}
	return st
}

func TestTools(t *testing.T) {
	src := &fakeSource{state: richFixture()}
	br := newFakeBridge()
	caps := DefaultCapabilities()
	cs := clientWithOptions(t, src, Options{Bridge: br, Capabilities: &caps})

	list, err := cs.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Tools) != 16 {
		t.Fatalf("expected 16 tools in Hearth MCP, got %d: %+v", len(list.Tools), list.Tools)
	}
	readOnlyCount := 0
	proposalCount := 0
	for _, tool := range list.Tools {
		if strings.HasPrefix(tool.Name, "propose_") {
			proposalCount++
			if tool.Annotations == nil || tool.Annotations.ReadOnlyHint {
				t.Fatalf("proposal tool should not be read-only: %s", tool.Name)
			}
			continue
		}
		readOnlyCount++
		if tool.Annotations == nil || !tool.Annotations.ReadOnlyHint {
			t.Fatalf("not read-only: %s", tool.Name)
		}
	}
	if readOnlyCount != 11 || proposalCount != 5 {
		t.Fatalf("readOnly=%d proposal=%d, want 11 and 5", readOnlyCount, proposalCount)
	}

	for _, tc := range []struct {
		name, want string
		args       map[string]any
	}{
		{"get_environment_diagnostics", "Multiple installed copies", map[string]any{"project": "/project"}},
		{"get_ai_overview", "Claude Code", map[string]any{"days": 30}},
		{"get_runtime_logs", "server listening on :3000", map[string]any{
			"source":    "kube",
			"context":   "corp-staging",
			"namespace": "payments",
			"pod":       "checkout-api-7f8b",
			"container": "api",
			"previous":  true,
			"since":     "10m",
			"filter":    "panic",
			"lines":     50,
		}},
		{"get_recent_http_traffic", `"recording":true`, map[string]any{
			"host":   "moduix.localhost",
			"method": "POST",
			"limit":  10,
		}},
		{"docker_inspect", "DATABASE_URL", map[string]any{"context": "colima", "container": "api-worker"}},
		{"kube_list_contexts", "corp-staging", nil},
		{"kube_inspect", "CrashLoopBackOff", map[string]any{"context": "corp-staging", "namespace": "payments"}},
		{"db_list_profiles", "Local Postgres", nil},
		{"db_schema", "users", map[string]any{"profile": "db-local"}},
		{"db_query", "dev@example.com", map[string]any{"profile": "db-local", "query": "SELECT id, email FROM users"}},
		{"get_proposal_status", "approved", map[string]any{"proposal_id": "prop-1"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: tc.name, Arguments: tc.args})
			if err != nil || res.IsError {
				t.Fatalf("call: %v %+v", err, res)
			}
			data, err := json.Marshal(res)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(data), tc.want) {
				t.Fatalf("missing %q in result: %s", tc.want, data)
			}
		})
	}

	br.mu.Lock()
	gotLogs := br.lastLogsReq
	br.mu.Unlock()
	if gotLogs.Context != "corp-staging" || gotLogs.Container != "api" || !gotLogs.Previous || gotLogs.Since != "10m" || gotLogs.Filter != "panic" || gotLogs.Lines != 50 {
		t.Fatalf("get_runtime_logs parameters not forwarded: %+v", gotLogs)
	}

	res, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: "get_environment_diagnostics", Arguments: map[string]any{"refresh": true}})
	if err != nil || res.IsError || !src.refresh {
		t.Fatalf("refresh not forwarded: %v %+v", err, res)
	}
}

func TestCapabilitiesAndKillSwitch(t *testing.T) {
	t.Run("kill-switch registers zero tools", func(t *testing.T) {
		caps := proposals.MCPCapabilities{Enabled: false, Diagnostics: true, RuntimeLogs: true, Docker: true, Kubernetes: true, Databases: true, Proposals: true}
		cs := clientWithOptions(t, &fakeSource{state: richFixture()}, Options{Capabilities: &caps})
		list, err := cs.ListTools(t.Context(), nil)
		if err != nil {
			t.Fatal(err)
		}
		if len(list.Tools) != 0 {
			t.Fatalf("expected 0 tools when disabled, got %d", len(list.Tools))
		}
	})

	t.Run("startup capability filtering", func(t *testing.T) {
		caps := proposals.MCPCapabilities{Enabled: true, Diagnostics: true, RuntimeLogs: false, Docker: false, Kubernetes: false, Databases: false, Proposals: false}
		cs := clientWithOptions(t, &fakeSource{state: richFixture()}, Options{Capabilities: &caps})
		list, err := cs.ListTools(t.Context(), nil)
		if err != nil {
			t.Fatal(err)
		}
		if len(list.Tools) != 2 {
			t.Fatalf("expected 2 diagnostics tools, got %d", len(list.Tools))
		}
	})

	t.Run("live capability denial", func(t *testing.T) {
		br := newFakeBridge()
		caps := DefaultCapabilities()
		cs := clientWithOptions(t, &fakeSource{state: richFixture()}, Options{Bridge: br, Capabilities: &caps})

		// Disable databases, docker, and kubernetes live via bridge after startup.
		br.mu.Lock()
		br.caps.Databases = false
		br.caps.Docker = false
		br.caps.Kubernetes = false
		br.mu.Unlock()

		for _, name := range []string{"db_list_profiles", "docker_inspect", "kube_list_contexts", "kube_inspect"} {
			res, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: name})
			if err != nil {
				t.Fatal(err)
			}
			if !res.IsError {
				t.Fatalf("expected %s to be denied after live disable", name)
			}
		}

		// Trigger master kill-switch live.
		br.mu.Lock()
		br.caps.Enabled = false
		br.mu.Unlock()

		res, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: "get_environment_diagnostics"})
		if err != nil {
			t.Fatal(err)
		}
		if !res.IsError {
			t.Fatal("expected get_environment_diagnostics to be denied after live kill-switch")
		}
		br.mu.Lock()
		denied := 0
		for _, act := range br.activity {
			if act.Status == "denied" {
				denied++
			}
		}
		br.mu.Unlock()
		if denied < 5 {
			t.Fatalf("expected at least 5 denied activity entries, got %d", denied)
		}
	})
}

func TestResourcesAndPrompts(t *testing.T) {
	caps := DefaultCapabilities()
	br := newFakeBridge()
	cs := clientWithOptions(t, &fakeSource{state: richFixture()}, Options{Bridge: br, Capabilities: &caps})

	rList, err := cs.ListResources(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(rList.Resources) != 2 {
		t.Fatalf("expected 2 resources, got %d", len(rList.Resources))
	}
	for _, tc := range []struct{ uri, want string }{
		{"hearth://summary", `"docker_context": "colima"`},
		{"hearth://summary", `"kube_context": "kind-dev"`},
		{"hearth://summary", `"running_scripts"`},
		{"hearth://summary", `"active_port_forwards"`},
		{"hearth://summary", `"allowed_kube_contexts"`},
		{"hearth://summary", `"allowed_db_profiles"`},
		{"hearth://issues", "Multiple installed copies"},
	} {
		t.Run(tc.uri+"/"+tc.want, func(t *testing.T) {
			res, err := cs.ReadResource(t.Context(), &mcp.ReadResourceParams{URI: tc.uri})
			if err != nil || len(res.Contents) != 1 {
				t.Fatalf("read %s: %v %+v", tc.uri, err, res)
			}
			if !strings.Contains(res.Contents[0].Text, tc.want) {
				t.Fatalf("resource %s missing %q: %s", tc.uri, tc.want, res.Contents[0].Text)
			}
		})
	}

	pList, err := cs.ListPrompts(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(pList.Prompts) != 1 {
		t.Fatalf("expected 1 prompt, got %d", len(pList.Prompts))
	}
	res, err := cs.GetPrompt(t.Context(), &mcp.GetPromptParams{Name: "diagnose-project", Arguments: map[string]string{"path": "/project"}})
	if err != nil || len(res.Messages) == 0 {
		t.Fatalf("prompt diagnose-project: %v %+v", err, res)
	}
	txt, ok := res.Messages[0].Content.(*mcp.TextContent)
	if !ok || !strings.Contains(txt.Text, "get_environment_diagnostics") {
		t.Fatalf("prompt missing tool guidance: %+v", res.Messages[0].Content)
	}
	if _, err := cs.GetPrompt(t.Context(), &mcp.GetPromptParams{Name: "diagnose-project"}); err == nil {
		t.Fatal("diagnose-project accepted missing path")
	}
}

func TestSecretsNeverReturned(t *testing.T) {
	const secret = "secret-do-not-return-123"
	st := richFixture()
	st.Snapshot.Tools[0].Err = secret
	st.Snapshot.Tools[0].Vars = map[string]string{"TOKEN": secret}
	st.Snapshot.Tools[0].Managers = []inventory.Manager{{Settings: map[string]string{"token": secret}}}
	st.Snapshot.Variables = []inventory.EnvironmentVariable{{Name: "TOKEN", Terminal: secret, GUI: secret}}
	st.Snapshot.MCPErrs = []string{secret}
	st.Snapshot.MCP = []inventory.MCPServer{{Name: "service", Agent: "claude", Transport: "http", Command: secret, Args: []string{secret}, URL: "https://user:" + secret + "@example.com/?token=" + secret, PlainArgs: true}}
	st.Snapshot.Agents[0].Rules = []inventory.AgentRule{{Rule: secret}}
	st.Snapshot.Agents[0].Hooks = []inventory.AgentHook{{Command: secret}}
	st.Projects[0].Texts = map[string]string{"package.json": secret}
	st.Projects[0].Errs = []error{errors.New(secret)}
	st.Projects[0].Instructions.Agents.Text = secret
	st.Projects[0].MCP = st.Snapshot.MCP
	st.Snapshot.Sessions = []inventory.AgentSession{{ID: secret, Agent: "claude", Usage: []inventory.TokenUsage{{Day: time.Now().Format("2006-01-02"), Model: "claude-sonnet-4", Input: 10, Output: 10}}}}

	src := &fakeSource{state: st}
	caps := DefaultCapabilities()
	cs := clientWithOptions(t, src, Options{Capabilities: &caps})

	for _, name := range []string{"get_environment_diagnostics", "get_ai_overview"} {
		t.Run("tool/"+name, func(t *testing.T) {
			res, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: name})
			if err != nil {
				t.Fatal(err)
			}
			data, _ := json.Marshal(res)
			if strings.Contains(string(data), secret) {
				t.Fatalf("secret leaked by %s: %s", name, data)
			}
		})
	}
	for _, uri := range []string{"hearth://summary", "hearth://issues"} {
		t.Run("resource/"+uri, func(t *testing.T) {
			res, err := cs.ReadResource(t.Context(), &mcp.ReadResourceParams{URI: uri})
			if err != nil {
				t.Fatal(err)
			}
			data, _ := json.Marshal(res)
			if strings.Contains(string(data), secret) {
				t.Fatalf("secret leaked by %s: %s", uri, data)
			}
		})
	}
	src.err = errors.New(secret)
	res, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: "get_environment_diagnostics"})
	if err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(res)
	if !res.IsError || strings.Contains(string(data), secret) {
		t.Fatalf("error leaked a secret: %s", data)
	}
}
