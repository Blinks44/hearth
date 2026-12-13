package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/proposals"
)

// Query asks for a new read-only scan instead of the cached snapshot.
type Query struct {
	Refresh bool `json:"refresh,omitempty" jsonschema:"Run a fresh local scan; otherwise use cached snapshot."`
}

// DiagnosticsQuery filters optional project details in get_environment_diagnostics.
type DiagnosticsQuery struct {
	Query
	Project string `json:"project,omitempty" jsonschema:"Optional absolute path of a registered Hearth project."`
}

// AIOverviewQuery selects usage window length for get_ai_overview.
type AIOverviewQuery struct {
	Query
	Days int `json:"days,omitempty" jsonschema:"Usage window in days (1-90, default 30)."`
}

// Metadata makes snapshot freshness and security limits explicit.
type Metadata struct {
	ScannedAt           time.Time `json:"scanned_at"`
	Cached              bool      `json:"cached"`
	TerminalUnavailable bool      `json:"terminal_environment_unavailable,omitempty"`
	Limitations         []string  `json:"limitations,omitempty"`
}

// Copy is a safe projection of one detected tool copy.
type Copy struct {
	Version string `json:"version"`
	Path    string `json:"path"`
	Manager string `json:"manager,omitempty"`
	OnPath  int    `json:"path_rank,omitempty"`
	Stub    bool   `json:"stub,omitempty"`
}

func copyOf(in inventory.Installation) Copy {
	return Copy{Version: in.Version, Path: in.Path, Manager: in.Source.Manager, OnPath: int(in.OnPath), Stub: in.Stub}
}

// ProposalResult returns the proposal tracking ID and current review state.
type ProposalResult struct {
	ProposalID string `json:"proposal_id,omitempty"`
	Status     string `json:"status"`
	Message    string `json:"message"`
}

// Options configures Hearth MCP 2.0 server wiring.
type Options struct {
	SettingsDir  string
	Bridge       Bridge
	Capabilities *proposals.MCPCapabilities
}

// New constructs a Hearth MCP 2.0 server with default capabilities (convenience
// wrapper used by tests and simple callers).
func New(source Source, version string, propose ...func(context.Context, proposals.Request) error) *mcp.Server {
	var bridge Bridge
	if len(propose) > 0 && propose[0] != nil {
		fn := propose[0]
		bridge = funcBridge{propose: fn}
	}
	caps := DefaultCapabilities()
	return NewWithOptions(source, version, Options{
		Bridge:       bridge,
		Capabilities: &caps,
	})
}

// NewWithOptions constructs the Hearth MCP 2.0 server, registering only enabled
// capabilities and re-verifying live capabilities on every tool call.
func NewWithOptions(source Source, version string, opts Options) *mcp.Server {
	startupCaps := DefaultCapabilities()
	if opts.Capabilities != nil {
		startupCaps = *opts.Capabilities
	} else {
		startupCaps = resolveStartupCapabilities(context.Background(), opts.SettingsDir, opts.Bridge)
	}

	instructions := "Hearth local environment gateway. Read-only snapshot tools omit secrets, credentials, MCP launch args/URLs, and prompt contents. Live Docker, Kubernetes, database queries, and runtime logs go strictly through the running Hearth desktop app with read-only enforcement, Allow MCP context/profile opt-in, blocked Kubernetes Secrets, and secret/env redaction. Proposal tools never execute mutations automatically; a human must review and confirm in Hearth."
	s := mcp.NewServer(&mcp.Implementation{Name: "hearth", Version: version}, &mcp.ServerOptions{Instructions: instructions})

	if !startupCaps.Enabled {
		return s
	}

	checkCap := func(ctx context.Context, tool, target string, need func(proposals.MCPCapabilities) bool, client string) error {
		caps := startupCaps
		if opts.Bridge != nil {
			cctx, cancel := context.WithTimeout(ctx, 800*time.Millisecond)
			live, err := opts.Bridge.Capabilities(cctx)
			cancel()
			if err == nil {
				caps = live
			}
		}
		if !caps.Enabled {
			recordActivity(opts.Bridge, client, tool, target, "denied", "disabled by kill-switch", 0)
			return errors.New("hearth MCP is disabled by the user in Hearth -> MCP")
		}
		if !need(caps) {
			recordActivity(opts.Bridge, client, tool, target, "denied", "capability disabled", 0)
			return fmt.Errorf("capability for %s is disabled in Hearth -> MCP", tool)
		}
		return nil
	}

	roTool := func(name, description string) *mcp.Tool {
		return &mcp.Tool{Name: name, Description: description, Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}}
	}
	propTool := func(name, description string) *mcp.Tool {
		return &mcp.Tool{Name: name, Description: description, Annotations: &mcp.ToolAnnotations{DestructiveHint: new(false)}}
	}

	// 1. Diagnostics & AI (snapshot-backed, zero secrets).
	if startupCaps.Diagnostics {
		mcp.AddTool(s, roTool("get_environment_diagnostics", "Environment issues (with issue_id for propose_fix), PATH conflicts, registered project version checks, and broken MCP/skills metadata without secrets."), func(ctx context.Context, req *mcp.CallToolRequest, q DiagnosticsQuery) (*mcp.CallToolResult, DiagnosticsResult, error) {
			client := clientLabel(req)
			start := time.Now()
			if err := checkCap(ctx, "get_environment_diagnostics", q.Project, func(c proposals.MCPCapabilities) bool { return c.Diagnostics }, client); err != nil {
				return nil, DiagnosticsResult{}, err
			}
			st, err := source.Get(ctx, q.Refresh)
			if err != nil {
				recordActivity(opts.Bridge, client, "get_environment_diagnostics", q.Project, "error", "snapshot error", time.Since(start))
				return nil, DiagnosticsResult{}, safeError(err)
			}
			res := buildDiagnostics(st, strings.TrimSpace(q.Project))
			recordActivity(opts.Bridge, client, "get_environment_diagnostics", q.Project, "ok", fmt.Sprintf("%d issues", len(res.Issues)), time.Since(start))
			return nil, res, nil
		})

		mcp.AddTool(s, roTool("get_ai_overview", "Installed AI coding agents, subscription quotas, token/cost usage summary, and local Ollama/LM Studio models without credentials or prompts."), func(ctx context.Context, req *mcp.CallToolRequest, q AIOverviewQuery) (*mcp.CallToolResult, AIOverviewResult, error) {
			client := clientLabel(req)
			start := time.Now()
			if err := checkCap(ctx, "get_ai_overview", "", func(c proposals.MCPCapabilities) bool { return c.Diagnostics }, client); err != nil {
				return nil, AIOverviewResult{}, err
			}
			st, err := source.Get(ctx, q.Refresh)
			if err != nil {
				recordActivity(opts.Bridge, client, "get_ai_overview", "", "error", "snapshot error", time.Since(start))
				return nil, AIOverviewResult{}, safeError(err)
			}
			res := buildAIOverview(st, q.Days, time.Now())
			recordActivity(opts.Bridge, client, "get_ai_overview", "", "ok", fmt.Sprintf("%d agents · %d quotas", len(res.Agents), len(res.Quotas.Providers)), time.Since(start))
			return nil, res, nil
		})

		registerResourcesAndPrompts(s, source, opts.Bridge, checkCap)
	}

	// 2. Runtime Logs (strictly through running Hearth bridge, secret-redacted).
	if startupCaps.RuntimeLogs {
		type RuntimeLogsQuery struct {
			Source    string `json:"source" jsonschema:"Log source: script (managed Hearth dev server), docker (container/Compose service), or kube (Kubernetes pod in an Allow MCP context)."`
			Context   string `json:"context,omitempty" jsonschema:"Optional Docker context or Allow MCP Kubernetes context (defaults to active context)."`
			Project   string `json:"project,omitempty" jsonschema:"Registered project path or name (for source=script)."`
			Service   string `json:"service,omitempty" jsonschema:"Script name (for source=script) or Docker container fallback."`
			Container string `json:"container,omitempty" jsonschema:"Docker container name/ID (for source=docker) or container name inside a multi-container Kubernetes pod (for source=kube)."`
			Namespace string `json:"namespace,omitempty" jsonschema:"Kubernetes namespace (for source=kube)."`
			Pod       string `json:"pod,omitempty" jsonschema:"Kubernetes pod name (for source=kube; Secrets are structurally excluded)."`
			Previous  bool   `json:"previous,omitempty" jsonschema:"For source=kube: read logs from the previous terminated container run (--previous), useful for CrashLoopBackOff."`
			Since     string `json:"since,omitempty" jsonschema:"Optional relative duration such as 10m or 1h (for source=docker or kube)."`
			Filter    string `json:"filter,omitempty" jsonschema:"Optional case-insensitive substring filter applied to returned log lines."`
			Lines     int    `json:"lines,omitempty" jsonschema:"Tail line count (default 80, max 200)."`
		}
		mcp.AddTool(s, roTool("get_runtime_logs", "Fetch secret-redacted tail logs from Hearth managed project dev servers, Docker containers, or Kubernetes pods (supporting context, container, --previous, since, and filter) via the running Hearth app."), func(ctx context.Context, req *mcp.CallToolRequest, q RuntimeLogsQuery) (*mcp.CallToolResult, proposals.RuntimeLogsResult, error) {
			client := clientLabel(req)
			target := firstNonEmpty(q.Pod, q.Container, q.Service, q.Project)
			if err := checkCap(ctx, "get_runtime_logs", target, func(c proposals.MCPCapabilities) bool { return c.RuntimeLogs }, client); err != nil {
				return nil, proposals.RuntimeLogsResult{}, err
			}
			if opts.Bridge == nil {
				return nil, proposals.RuntimeLogsResult{}, proposals.ErrNoWindow
			}
			out, err := opts.Bridge.GetRuntimeLogs(ctx, proposals.RuntimeLogsRequest{
				Source:    strings.TrimSpace(q.Source),
				Context:   strings.TrimSpace(q.Context),
				Project:   strings.TrimSpace(q.Project),
				Service:   strings.TrimSpace(q.Service),
				Container: strings.TrimSpace(q.Container),
				Namespace: strings.TrimSpace(q.Namespace),
				Pod:       strings.TrimSpace(q.Pod),
				Previous:  q.Previous,
				Since:     strings.TrimSpace(q.Since),
				Filter:    strings.TrimSpace(q.Filter),
				Lines:     q.Lines,
				Client:    client,
			})
			if err != nil {
				return nil, proposals.RuntimeLogsResult{}, err
			}
			return nil, out, nil
		})

		type RecentHTTPTrafficQuery struct {
			Host      string `json:"host,omitempty" jsonschema:"Optional case-insensitive host substring filter (e.g. moduix.localhost)."`
			Method    string `json:"method,omitempty" jsonschema:"Optional HTTP method filter (GET, POST, PUT, PATCH, DELETE)."`
			Source    string `json:"source,omitempty" jsonschema:"Optional traffic source: localproxy, tunnel, or proxy."`
			StatusMin int    `json:"status_min,omitempty" jsonschema:"Optional minimum HTTP status code (e.g. 400 for 4xx/5xx errors)."`
			Limit     int    `json:"limit,omitempty" jsonschema:"Maximum number of entries to return (default 20, max 50)."`
		}
		mcp.AddTool(s, roTool("get_recent_http_traffic", "Fetch recent secret-redacted HTTP exchanges captured by Hearth's Live HTTP & Webhook Inspector (Authorization, Cookie, Set-Cookie, and API keys are always masked)."), func(ctx context.Context, req *mcp.CallToolRequest, q RecentHTTPTrafficQuery) (*mcp.CallToolResult, proposals.HTTPTrafficResult, error) {
			client := clientLabel(req)
			target := firstNonEmpty(q.Host, q.Source, "inspector")
			if err := checkCap(ctx, "get_recent_http_traffic", target, func(c proposals.MCPCapabilities) bool { return c.RuntimeLogs }, client); err != nil {
				return nil, proposals.HTTPTrafficResult{}, err
			}
			if opts.Bridge == nil {
				return nil, proposals.HTTPTrafficResult{}, proposals.ErrNoWindow
			}
			out, err := opts.Bridge.GetRecentHTTPTraffic(ctx, proposals.HTTPTrafficRequest{
				Host:      strings.TrimSpace(q.Host),
				Method:    strings.ToUpper(strings.TrimSpace(q.Method)),
				Source:    strings.ToLower(strings.TrimSpace(q.Source)),
				StatusMin: q.StatusMin,
				Limit:     q.Limit,
				Client:    client,
			})
			if err != nil {
				return nil, proposals.HTTPTrafficResult{}, err
			}
			return nil, out, nil
		})
	}

	// 3. Docker (read-only container list & secret-free inspection via bridge).
	if startupCaps.Docker {
		type DockerInspectQuery struct {
			Context      string `json:"context,omitempty" jsonschema:"Optional Docker context name (defaults to active Hearth/Docker context)."`
			Project      string `json:"project,omitempty" jsonschema:"Optional Compose project name or directory filter."`
			Container    string `json:"container,omitempty" jsonschema:"Optional container name or ID to inspect ports, mounts, health log, and env key names (values are never returned)."`
			OnlyProblems bool   `json:"only_problems,omitempty" jsonschema:"When listing containers, return only crashed, restarting, or unhealthy containers."`
		}
		mcp.AddTool(s, roTool("docker_inspect", "List Docker containers with status, exit codes, ports, and Compose project, or inspect one container's mounts, healthcheck log, and env key names without exposing env values."), func(ctx context.Context, req *mcp.CallToolRequest, q DockerInspectQuery) (*mcp.CallToolResult, proposals.DockerInspectResult, error) {
			client := clientLabel(req)
			target := firstNonEmpty(q.Container, q.Project, q.Context)
			if err := checkCap(ctx, "docker_inspect", target, func(c proposals.MCPCapabilities) bool { return c.Docker }, client); err != nil {
				return nil, proposals.DockerInspectResult{}, err
			}
			if opts.Bridge == nil {
				return nil, proposals.DockerInspectResult{}, proposals.ErrNoWindow
			}
			out, err := opts.Bridge.InspectDocker(ctx, proposals.DockerInspectRequest{
				Context:      strings.TrimSpace(q.Context),
				Project:      strings.TrimSpace(q.Project),
				Container:    strings.TrimSpace(q.Container),
				OnlyProblems: q.OnlyProblems,
				Client:       client,
			})
			if err != nil {
				return nil, proposals.DockerInspectResult{}, err
			}
			return nil, out, nil
		})
	}

	// 4. Kubernetes (strictly opt-in Allow MCP per context, read-only, Secrets blocked).
	if startupCaps.Kubernetes {
		type KubeContextsResult struct {
			Contexts []proposals.KubeContextSummary `json:"contexts"`
		}
		mcp.AddTool(s, roTool("kube_list_contexts", "List Kubernetes contexts where the user explicitly enabled Allow MCP (read-only) in Hearth -> Kubernetes. Credentials and kubeconfig paths are never returned."), func(ctx context.Context, req *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, KubeContextsResult, error) {
			client := clientLabel(req)
			if err := checkCap(ctx, "kube_list_contexts", "", func(c proposals.MCPCapabilities) bool { return c.Kubernetes }, client); err != nil {
				return nil, KubeContextsResult{}, err
			}
			if opts.Bridge == nil {
				return nil, KubeContextsResult{}, proposals.ErrNoWindow
			}
			contexts, err := opts.Bridge.ListKubeContexts(ctx, client)
			if err != nil {
				return nil, KubeContextsResult{}, err
			}
			if contexts == nil {
				contexts = []proposals.KubeContextSummary{}
			}
			return nil, KubeContextsResult{Contexts: contexts}, nil
		})

		type KubeInspectQuery struct {
			Context      string `json:"context,omitempty" jsonschema:"Allow MCP Kubernetes context name from kube_list_contexts (defaults to current context if allowed)."`
			Namespace    string `json:"namespace,omitempty" jsonschema:"Optional namespace; omit for context default, or pass '*' / 'all' for all namespaces."`
			Kind         string `json:"kind,omitempty" jsonschema:"Optional resource kind: omit for cluster/namespace health overview (pods, deployments, warning events), or specify pod, deployment, statefulset, daemonset, job, cronjob, service, node, configmap, ingress, pvc, or helm. Secrets are blocked."`
			Name         string `json:"name,omitempty" jsonschema:"Optional resource name for detailed inspection, object events, and secret-redacted YAML."`
			OnlyProblems *bool  `json:"only_problems,omitempty" jsonschema:"Filter to unhealthy/failed resources and warning events (defaults to true for overview calls without kind/name)."`
		}
		mcp.AddTool(s, roTool("kube_inspect", "Read-only Kubernetes diagnosis on an Allow MCP context: find crashed/pending pods with container exit codes and reasons, unhealthy deployments, warning events, or inspect a specific non-Secret resource without env values."), func(ctx context.Context, req *mcp.CallToolRequest, q KubeInspectQuery) (*mcp.CallToolResult, proposals.KubeInspectResult, error) {
			client := clientLabel(req)
			target := firstNonEmpty(q.Name, q.Kind, q.Namespace, q.Context)
			if err := checkCap(ctx, "kube_inspect", target, func(c proposals.MCPCapabilities) bool { return c.Kubernetes }, client); err != nil {
				return nil, proposals.KubeInspectResult{}, err
			}
			if opts.Bridge == nil {
				return nil, proposals.KubeInspectResult{}, proposals.ErrNoWindow
			}
			out, err := opts.Bridge.InspectKube(ctx, proposals.KubeInspectRequest{
				Context:      strings.TrimSpace(q.Context),
				Namespace:    strings.TrimSpace(q.Namespace),
				Kind:         strings.TrimSpace(q.Kind),
				Name:         strings.TrimSpace(q.Name),
				OnlyProblems: q.OnlyProblems,
				Client:       client,
			})
			if err != nil {
				return nil, proposals.KubeInspectResult{}, err
			}
			return nil, out, nil
		})
	}

	// 3. Databases (strictly opt-in AllowMCP, DBMS-enforced read-only via bridge).
	if startupCaps.Databases {
		type DBProfilesResult struct {
			Profiles []proposals.DBProfileSummary `json:"profiles"`
		}
		mcp.AddTool(s, roTool("db_list_profiles", "List Hearth database profiles where the user explicitly enabled Allow MCP (read-only). Credentials, hosts, and DSNs are never returned."), func(ctx context.Context, req *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, DBProfilesResult, error) {
			client := clientLabel(req)
			if err := checkCap(ctx, "db_list_profiles", "", func(c proposals.MCPCapabilities) bool { return c.Databases }, client); err != nil {
				return nil, DBProfilesResult{}, err
			}
			if opts.Bridge == nil {
				return nil, DBProfilesResult{}, proposals.ErrNoWindow
			}
			profiles, err := opts.Bridge.ListDBProfiles(ctx, client)
			if err != nil {
				return nil, DBProfilesResult{}, err
			}
			if profiles == nil {
				profiles = []proposals.DBProfileSummary{}
			}
			return nil, DBProfilesResult{Profiles: profiles}, nil
		})

		type DBSchemaQuery struct {
			Profile  string `json:"profile" jsonschema:"Database profile ID or name from db_list_profiles."`
			Database string `json:"database,omitempty" jsonschema:"Optional database name override."`
			Schema   string `json:"schema,omitempty" jsonschema:"Optional schema name (e.g. public)."`
			Table    string `json:"table,omitempty" jsonschema:"Optional table name to inspect columns, PK/FK, and indexes."`
		}
		mcp.AddTool(s, roTool("db_schema", "Introspect databases, tables, row estimates, columns, PK/FK, and indexes of an Allow MCP database profile using catalog metadata only."), func(ctx context.Context, req *mcp.CallToolRequest, q DBSchemaQuery) (*mcp.CallToolResult, proposals.DBSchemaResult, error) {
			client := clientLabel(req)
			profile := strings.TrimSpace(q.Profile)
			if profile == "" {
				return nil, proposals.DBSchemaResult{}, errors.New("profile is required; call db_list_profiles first")
			}
			if err := checkCap(ctx, "db_schema", profile, func(c proposals.MCPCapabilities) bool { return c.Databases }, client); err != nil {
				return nil, proposals.DBSchemaResult{}, err
			}
			if opts.Bridge == nil {
				return nil, proposals.DBSchemaResult{}, proposals.ErrNoWindow
			}
			out, err := opts.Bridge.GetDBSchema(ctx, proposals.DBSchemaRequest{
				Profile:  profile,
				Database: strings.TrimSpace(q.Database),
				Schema:   strings.TrimSpace(q.Schema),
				Table:    strings.TrimSpace(q.Table),
				Client:   client,
			})
			if err != nil {
				return nil, proposals.DBSchemaResult{}, err
			}
			return nil, out, nil
		})

		type DBQueryInput struct {
			Profile      string   `json:"profile" jsonschema:"Database profile ID or name from db_list_profiles."`
			Database     string   `json:"database,omitempty" jsonschema:"Optional database name override."`
			Query        string   `json:"query,omitempty" jsonschema:"Read-only SQL query (SELECT/EXPLAIN/SHOW). Executed inside a DBMS READ ONLY transaction with timeout and row/byte caps."`
			RedisCommand string   `json:"redis_command,omitempty" jsonschema:"Read-only Redis command from strict allowlist (e.g. SCAN, GET, HGETALL, TTL, DBSIZE; KEYS is blocked)."`
			RedisArgs    []string `json:"redis_args,omitempty" jsonschema:"Arguments for redis_command."`
			Limit        int      `json:"limit,omitempty" jsonschema:"Row cap (default 100, max 200)."`
			TimeoutMS    int      `json:"timeout_ms,omitempty" jsonschema:"Timeout in milliseconds (default 5000, max 10000)."`
		}
		mcp.AddTool(s, roTool("db_query", "Run a strictly read-only SQL or allowlisted Redis query against an Allow MCP database profile through Hearth. Mutations are rejected by the DBMS; use propose_db_query for writes."), func(ctx context.Context, req *mcp.CallToolRequest, q DBQueryInput) (*mcp.CallToolResult, proposals.DBQueryResult, error) {
			client := clientLabel(req)
			profile := strings.TrimSpace(q.Profile)
			if profile == "" {
				return nil, proposals.DBQueryResult{}, errors.New("profile is required; call db_list_profiles first")
			}
			if strings.TrimSpace(q.Query) == "" && strings.TrimSpace(q.RedisCommand) == "" {
				return nil, proposals.DBQueryResult{}, errors.New("query (for SQL) or redis_command (for Redis) is required")
			}
			if err := checkCap(ctx, "db_query", profile, func(c proposals.MCPCapabilities) bool { return c.Databases }, client); err != nil {
				return nil, proposals.DBQueryResult{}, err
			}
			if opts.Bridge == nil {
				return nil, proposals.DBQueryResult{}, proposals.ErrNoWindow
			}
			out, err := opts.Bridge.RunDBQuery(ctx, proposals.DBQueryRequest{
				Profile:      profile,
				Database:     strings.TrimSpace(q.Database),
				Query:        q.Query,
				RedisCommand: strings.TrimSpace(q.RedisCommand),
				RedisArgs:    q.RedisArgs,
				Limit:        q.Limit,
				TimeoutMS:    q.TimeoutMS,
				Client:       client,
			})
			if err != nil {
				return nil, proposals.DBQueryResult{}, err
			}
			return nil, out, nil
		})
	}

	// 4. Action Proposals (never auto-executed; human confirms in Hearth).
	if startupCaps.Proposals {
		dispatch := func(ctx context.Context, tool, target string, req proposals.Request, invalidMsg string, client string) (*mcp.CallToolResult, ProposalResult, error) {
			if err := checkCap(ctx, tool, target, func(c proposals.MCPCapabilities) bool { return c.Proposals }, client); err != nil {
				return nil, ProposalResult{}, err
			}
			req.Client = client
			if !req.Valid() {
				return nil, ProposalResult{}, errors.New(invalidMsg)
			}
			if opts.Bridge == nil {
				return nil, ProposalResult{}, proposals.ErrNoWindow
			}
			reply, err := opts.Bridge.Propose(ctx, req)
			if err != nil {
				return nil, ProposalResult{}, err
			}
			status := string(reply.Status)
			if status == "" {
				status = string(proposals.StatusPending)
			}
			msg := reply.Message
			if msg == "" {
				msg = "Proposal opened for human review in Hearth. Nothing has been executed; use get_proposal_status to check the outcome."
			}
			return nil, ProposalResult{
				ProposalID: reply.ProposalID,
				Status:     status,
				Message:    msg,
			}, nil
		}

		type FixProposalQuery struct {
			IssueID string `json:"issue_id" jsonschema:"Issue ID returned by get_environment_diagnostics."`
		}
		mcp.AddTool(s, propTool("propose_fix", "Propose an existing issue fix plan in Hearth for human review. Never executes automatically; returns proposal_id for get_proposal_status."), func(ctx context.Context, req *mcp.CallToolRequest, in FixProposalQuery) (*mcp.CallToolResult, ProposalResult, error) {
			id := strings.TrimSpace(in.IssueID)
			return dispatch(ctx, "propose_fix", id, proposals.Request{
				Kind:    proposals.KindFix,
				IssueID: id,
			}, "invalid issue_id; call get_environment_diagnostics first", clientLabel(req))
		})

		type DBQueryProposalInput struct {
			Profile    string `json:"profile" jsonschema:"Allow MCP database profile ID or name from db_list_profiles."`
			Database   string `json:"database,omitempty" jsonschema:"Optional target database name."`
			SQL        string `json:"sql" jsonschema:"Prepared SQL draft (for example UPDATE/INSERT/DDL) to review and edit in Hearth Database Viewer. Never auto-executed."`
			PreviewSQL string `json:"preview_sql,omitempty" jsonschema:"Optional read-only SELECT or EXPLAIN preview query to display affected rows."`
			Title      string `json:"title,omitempty" jsonschema:"Optional short tab filename such as update_vacation.sql."`
			Reason     string `json:"reason,omitempty" jsonschema:"Short explanation of what the SQL draft does."`
		}
		mcp.AddTool(s, propTool("propose_db_query", "Open a prepared SQL draft tab in Hearth Database Viewer with an optional read-only preview and explanation. Never auto-executes; the user reviews, edits, and runs it manually."), func(ctx context.Context, req *mcp.CallToolRequest, in DBQueryProposalInput) (*mcp.CallToolResult, ProposalResult, error) {
			profile := strings.TrimSpace(in.Profile)
			return dispatch(ctx, "propose_db_query", profile, proposals.Request{
				Kind:       proposals.KindDBQuery,
				Profile:    profile,
				Database:   strings.TrimSpace(in.Database),
				SQL:        in.SQL,
				PreviewSQL: in.PreviewSQL,
				Title:      strings.TrimSpace(in.Title),
				Reason:     strings.TrimSpace(in.Reason),
			}, "invalid db query proposal; profile and non-empty sql are required", clientLabel(req))
		})

		type WorkspaceActionInput struct {
			Project string `json:"project" jsonschema:"Absolute path of a registered Hearth project."`
			Action  string `json:"action" jsonschema:"Workspace action: start, stop, or restart."`
			Reason  string `json:"reason,omitempty" jsonschema:"Optional short reason shown to the user."`
		}
		mcp.AddTool(s, propTool("propose_workspace_action", "Request starting, stopping, or restarting a registered Project Workspace in Hearth with human confirmation."), func(ctx context.Context, req *mcp.CallToolRequest, in WorkspaceActionInput) (*mcp.CallToolResult, ProposalResult, error) {
			project := strings.TrimSpace(in.Project)
			return dispatch(ctx, "propose_workspace_action", project, proposals.Request{
				Kind:    proposals.KindWorkspaceAction,
				Project: project,
				Action:  strings.TrimSpace(in.Action),
				Reason:  strings.TrimSpace(in.Reason),
			}, "invalid workspace action; pass a registered absolute project path and action start|stop|restart", clientLabel(req))
		})

		type KubeActionInput struct {
			Context      string `json:"context" jsonschema:"Allow MCP Kubernetes context name from kube_list_contexts."`
			Namespace    string `json:"namespace" jsonschema:"Kubernetes namespace."`
			ResourceKind string `json:"resource_kind" jsonschema:"Workload kind: Deployment, StatefulSet, or DaemonSet (scale supports Deployment and StatefulSet)."`
			ResourceName string `json:"resource_name" jsonschema:"Workload name."`
			Action       string `json:"action" jsonschema:"Action: restart (rollout restart) or scale."`
			Replicas     *int   `json:"replicas,omitempty" jsonschema:"Target replica count (0-100), required when action=scale."`
			Reason       string `json:"reason,omitempty" jsonschema:"Optional short reason shown to the user."`
		}
		mcp.AddTool(s, propTool("propose_kube_action", "Propose a Kubernetes rollout restart or scale plan on an Allow MCP context for human review in Hearth. Never executes automatically."), func(ctx context.Context, req *mcp.CallToolRequest, in KubeActionInput) (*mcp.CallToolResult, ProposalResult, error) {
			kind := normalizeKubeWorkloadKind(in.ResourceKind)
			name := strings.TrimSpace(in.ResourceName)
			ns := strings.TrimSpace(in.Namespace)
			target := firstNonEmpty(ns+"/"+name, name, in.Context)
			return dispatch(ctx, "propose_kube_action", target, proposals.Request{
				Kind:         proposals.KindKubeAction,
				Context:      strings.TrimSpace(in.Context),
				Namespace:    ns,
				ResourceKind: kind,
				ResourceName: name,
				Action:       strings.ToLower(strings.TrimSpace(in.Action)),
				Replicas:     in.Replicas,
				Reason:       strings.TrimSpace(in.Reason),
			}, "invalid kubernetes action; pass Allow MCP context, namespace, Deployment|StatefulSet|DaemonSet, resource_name, and action restart|scale", clientLabel(req))
		})

		type DockerActionInput struct {
			Context   string `json:"context,omitempty" jsonschema:"Optional Docker context name."`
			Container string `json:"container" jsonschema:"Docker container name or ID."`
			Action    string `json:"action" jsonschema:"Container action: start, stop, or restart."`
			Reason    string `json:"reason,omitempty" jsonschema:"Optional short reason shown to the user."`
		}
		mcp.AddTool(s, propTool("propose_docker_action", "Propose starting, stopping, or restarting a Docker container in Hearth with human confirmation. Never executes automatically."), func(ctx context.Context, req *mcp.CallToolRequest, in DockerActionInput) (*mcp.CallToolResult, ProposalResult, error) {
			container := strings.TrimSpace(in.Container)
			return dispatch(ctx, "propose_docker_action", container, proposals.Request{
				Kind:      proposals.KindDockerAction,
				Context:   strings.TrimSpace(in.Context),
				Container: container,
				Action:    strings.ToLower(strings.TrimSpace(in.Action)),
				Reason:    strings.TrimSpace(in.Reason),
			}, "invalid docker action; pass container name/ID and action start|stop|restart", clientLabel(req))
		})

		type ProposalStatusQuery struct {
			ProposalID string `json:"proposal_id" jsonschema:"Proposal ID returned by a propose_* tool."`
		}
		mcp.AddTool(s, roTool("get_proposal_status", "Check the current review status of a proposal (pending, opened_for_review, approved, rejected, or failed)."), func(ctx context.Context, req *mcp.CallToolRequest, in ProposalStatusQuery) (*mcp.CallToolResult, ProposalResult, error) {
			client := clientLabel(req)
			id := strings.TrimSpace(in.ProposalID)
			if err := checkCap(ctx, "get_proposal_status", id, func(c proposals.MCPCapabilities) bool { return c.Proposals }, client); err != nil {
				return nil, ProposalResult{}, err
			}
			if id == "" {
				return nil, ProposalResult{}, errors.New("proposal_id is required")
			}
			if opts.Bridge == nil {
				return nil, ProposalResult{}, proposals.ErrNoWindow
			}
			reply, err := opts.Bridge.ProposalStatus(ctx, id)
			if err != nil {
				return nil, ProposalResult{}, err
			}
			return nil, ProposalResult{
				ProposalID: reply.ProposalID,
				Status:     string(reply.Status),
				Message:    reply.Message,
			}, nil
		})
	}

	return s
}

func normalizeKubeWorkloadKind(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "deployment", "deployments", "deploy":
		return "Deployment"
	case "statefulset", "statefulsets", "sts":
		return "StatefulSet"
	case "daemonset", "daemonsets", "ds":
		return "DaemonSet"
	default:
		return strings.TrimSpace(raw)
	}
}

func clientLabel(req *mcp.CallToolRequest) string {
	if req == nil || req.Session == nil {
		return ""
	}
	params := req.Session.InitializeParams()
	if params == nil || params.ClientInfo == nil {
		return ""
	}
	name := strings.TrimSpace(params.ClientInfo.Name)
	if len(name) > 48 {
		name = name[:48]
	}
	return name
}

func recordActivity(bridge Bridge, client, tool, target, status, summary string, dur time.Duration) {
	if bridge == nil || tool == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	_ = bridge.RecordActivity(ctx, proposals.MCPActivityEntry{
		Timestamp:  time.Now().Unix(),
		Client:     client,
		Tool:       tool,
		Target:     target,
		Status:     status,
		Summary:    summary,
		DurationMS: dur.Milliseconds(),
	})
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}

// safeError must not forward detector or parser messages containing credentials.
func safeError(err error) error {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("environment request cancelled or timed out")
	}
	return fmt.Errorf("could not read the Hearth environment; inspect local settings or retry with refresh=true")
}

// funcBridge adapts a simple propose callback (used by legacy New callers/tests).
type funcBridge struct {
	propose func(context.Context, proposals.Request) error
}

func (f funcBridge) Capabilities(context.Context) (proposals.MCPCapabilities, error) {
	return DefaultCapabilities(), nil
}

func (f funcBridge) Propose(ctx context.Context, req proposals.Request) (proposals.ProposalReply, error) {
	if err := f.propose(ctx, req); err != nil {
		return proposals.ProposalReply{}, err
	}
	status := proposals.StatusPending
	if req.EffectiveKind() == proposals.KindDBQuery {
		status = proposals.StatusOpenedForReview
	}
	return proposals.ProposalReply{ProposalID: "p-local", Status: status}, nil
}

func (f funcBridge) ProposalStatus(context.Context, string) (proposals.ProposalReply, error) {
	return proposals.ProposalReply{}, errors.New("proposal status unavailable")
}

func (f funcBridge) ListDBProfiles(context.Context, string) ([]proposals.DBProfileSummary, error) {
	return nil, proposals.ErrNoWindow
}

func (f funcBridge) GetDBSchema(context.Context, proposals.DBSchemaRequest) (proposals.DBSchemaResult, error) {
	return proposals.DBSchemaResult{}, proposals.ErrNoWindow
}

func (f funcBridge) RunDBQuery(context.Context, proposals.DBQueryRequest) (proposals.DBQueryResult, error) {
	return proposals.DBQueryResult{}, proposals.ErrNoWindow
}

func (f funcBridge) GetRuntimeLogs(context.Context, proposals.RuntimeLogsRequest) (proposals.RuntimeLogsResult, error) {
	return proposals.RuntimeLogsResult{}, proposals.ErrNoWindow
}

func (f funcBridge) GetRecentHTTPTraffic(context.Context, proposals.HTTPTrafficRequest) (proposals.HTTPTrafficResult, error) {
	return proposals.HTTPTrafficResult{}, proposals.ErrNoWindow
}

func (f funcBridge) ListKubeContexts(context.Context, string) ([]proposals.KubeContextSummary, error) {
	return nil, proposals.ErrNoWindow
}

func (f funcBridge) InspectKube(context.Context, proposals.KubeInspectRequest) (proposals.KubeInspectResult, error) {
	return proposals.KubeInspectResult{}, proposals.ErrNoWindow
}

func (f funcBridge) InspectDocker(context.Context, proposals.DockerInspectRequest) (proposals.DockerInspectResult, error) {
	return proposals.DockerInspectResult{}, proposals.ErrNoWindow
}

func (f funcBridge) GetRuntimeSummary(context.Context) (proposals.LiveRuntimeSummary, error) {
	return proposals.LiveRuntimeSummary{}, nil
}

func (f funcBridge) RecordActivity(context.Context, proposals.MCPActivityEntry) error {
	return nil
}
