package proposals

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"
)

// ProposalStatus tracks the desktop review lifecycle of an MCP proposal.
type ProposalStatus string

const (
	StatusPending         ProposalStatus = "pending"
	StatusOpenedForReview ProposalStatus = "opened_for_review"
	StatusApproved        ProposalStatus = "approved"
	StatusRejected        ProposalStatus = "rejected"
	StatusFailed          ProposalStatus = "failed"
)

// ProposalReply returns the tracking identifier and current review state of a
// proposal handled by the running Hearth desktop app.
type ProposalReply struct {
	ProposalID string         `json:"proposal_id,omitempty"`
	Status     ProposalStatus `json:"status,omitempty"`
	Message    string         `json:"message,omitempty"`
	Error      string         `json:"error,omitempty"`
}

// ProposalStatusRequest asks the desktop bridge for the latest status of a
// previously created proposal.
type ProposalStatusRequest struct {
	ProposalID string `json:"proposal_id"`
}

// MCPCapabilities mirrors Hearth's user-configured MCP capability toggles.
type MCPCapabilities struct {
	Enabled     bool `json:"enabled"`
	Diagnostics bool `json:"diagnostics"`
	RuntimeLogs bool `json:"runtime_logs"`
	Docker      bool `json:"docker"`
	Kubernetes  bool `json:"kubernetes"`
	Databases   bool `json:"databases"`
	Proposals   bool `json:"proposals"`
}

// MCPActivityEntry is one sanitized audit entry displayed in the MCP Activity
// feed. It never carries secret values, credentials, or raw database rows.
type MCPActivityEntry struct {
	ID         string `json:"id,omitempty"`
	Timestamp  int64  `json:"timestamp,omitempty"`
	Client     string `json:"client,omitempty"`
	Tool       string `json:"tool"`
	Target     string `json:"target,omitempty"`
	Status     string `json:"status"` // ok, draft, denied, error
	Summary    string `json:"summary,omitempty"`
	DurationMS int64  `json:"duration_ms,omitempty"`
}

// DBProfileSummary exposes only non-sensitive metadata for database profiles
// where the user explicitly enabled AllowMCP. Passwords, DSNs, SSH keys, and
// usernames are intentionally omitted.
type DBProfileSummary struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Engine      string `json:"engine"`
	Environment string `json:"environment"`
	Database    string `json:"database,omitempty"`
	ReadOnly    bool   `json:"read_only"`
}

// DBSchemaRequest selects a profile (by ID or name) and optional database/table
// for read-only metadata introspection.
type DBSchemaRequest struct {
	Profile  string `json:"profile"`
	Database string `json:"database,omitempty"`
	Schema   string `json:"schema,omitempty"`
	Table    string `json:"table,omitempty"`
	Client   string `json:"client,omitempty"`
}

// DBTableSummary describes one table or view from catalog metadata.
type DBTableSummary struct {
	Schema      string `json:"schema,omitempty"`
	Name        string `json:"name"`
	Kind        string `json:"kind"`
	RowEstimate int64  `json:"row_estimate,omitempty"`
}

// DBColumnSummary describes one table column.
type DBColumnSummary struct {
	Name       string `json:"name"`
	Type       string `json:"type"`
	Nullable   bool   `json:"nullable"`
	PrimaryKey bool   `json:"primary_key,omitempty"`
	Default    string `json:"default,omitempty"`
}

// DBIndexSummary describes one table index.
type DBIndexSummary struct {
	Name    string   `json:"name"`
	Columns []string `json:"columns"`
	Unique  bool     `json:"unique,omitempty"`
	Primary bool     `json:"primary,omitempty"`
}

// DBForeignKeySummary describes one foreign key constraint.
type DBForeignKeySummary struct {
	Name       string `json:"name,omitempty"`
	Column     string `json:"column"`
	RefSchema  string `json:"ref_schema,omitempty"`
	RefTable   string `json:"ref_table"`
	RefColumn  string `json:"ref_column"`
	DeleteRule string `json:"delete_rule,omitempty"`
}

// DBSchemaResult returns catalog-level metadata without querying table rows.
type DBSchemaResult struct {
	Profile     string                `json:"profile"`
	Engine      string                `json:"engine"`
	Environment string                `json:"environment"`
	Database    string                `json:"database,omitempty"`
	Databases   []string              `json:"databases,omitempty"`
	Tables      []DBTableSummary      `json:"tables,omitempty"`
	Columns     []DBColumnSummary     `json:"columns,omitempty"`
	Indexes     []DBIndexSummary      `json:"indexes,omitempty"`
	ForeignKeys []DBForeignKeySummary `json:"foreign_keys,omitempty"`
	Error       string                `json:"error,omitempty"`
}

// DBQueryRequest runs a DBMS-enforced read-only query against an AllowMCP profile.
type DBQueryRequest struct {
	Profile      string   `json:"profile"`
	Database     string   `json:"database,omitempty"`
	Query        string   `json:"query,omitempty"`
	RedisCommand string   `json:"redis_command,omitempty"`
	RedisArgs    []string `json:"redis_args,omitempty"`
	Limit        int      `json:"limit,omitempty"`
	TimeoutMS    int      `json:"timeout_ms,omitempty"`
	Client       string   `json:"client,omitempty"`
}

// DBQueryResult holds the bounded, read-only query output.
type DBQueryResult struct {
	Profile        string     `json:"profile"`
	Engine         string     `json:"engine"`
	Environment    string     `json:"environment"`
	Database       string     `json:"database,omitempty"`
	Columns        []string   `json:"columns,omitempty"`
	Rows           [][]string `json:"rows,omitempty"`
	RowCount       int        `json:"row_count"`
	Truncated      bool       `json:"truncated,omitempty"`
	TruncatedBytes bool       `json:"truncated_bytes,omitempty"`
	ElapsedMS      int64      `json:"elapsed_ms"`
	RedisResult    string     `json:"redis_result,omitempty"`
	Error          string     `json:"error,omitempty"`
}

// RuntimeLogsRequest fetches the tail of redacted runtime logs from a managed
// project dev script, Docker container/Compose service, or Kubernetes pod.
type RuntimeLogsRequest struct {
	Source    string `json:"source,omitempty"`  // script, docker, kube
	Context   string `json:"context,omitempty"` // optional Docker or Kubernetes context
	Project   string `json:"project,omitempty"`
	Service   string `json:"service,omitempty"`
	Container string `json:"container,omitempty"` // Docker container name/ID or Kubernetes pod container
	Namespace string `json:"namespace,omitempty"`
	Pod       string `json:"pod,omitempty"`
	Previous  bool   `json:"previous,omitempty"` // Kubernetes --previous (crashed container run)
	Since     string `json:"since,omitempty"`    // e.g. 10m, 1h
	Filter    string `json:"filter,omitempty"`   // case-insensitive substring filter
	Lines     int    `json:"lines,omitempty"`
	Client    string `json:"client,omitempty"`
}

// RuntimeLogsResult returns secret-redacted log lines.
type RuntimeLogsResult struct {
	Source    string   `json:"source"`
	Target    string   `json:"target"`
	Lines     []string `json:"lines"`
	Truncated bool     `json:"truncated,omitempty"`
	Error     string   `json:"error,omitempty"`
}

// HTTPTrafficRequest queries recent secret-redacted HTTP exchanges captured by
// Hearth's in-memory Live HTTP & Webhook Inspector.
type HTTPTrafficRequest struct {
	Host      string `json:"host,omitempty"`
	Method    string `json:"method,omitempty"`
	Source    string `json:"source,omitempty"` // localproxy, tunnel, proxy
	StatusMin int    `json:"status_min,omitempty"`
	Limit     int    `json:"limit,omitempty"`
	Client    string `json:"client,omitempty"`
}

// HTTPTrafficEntry is one secret-redacted HTTP exchange returned via MCP.
type HTTPTrafficEntry struct {
	ID              string              `json:"id"`
	Timestamp       string              `json:"timestamp"`
	Source          string              `json:"source"`
	Method          string              `json:"method"`
	URL             string              `json:"url"`
	StatusCode      int                 `json:"status_code"`
	DurationMs      int64               `json:"duration_ms"`
	RequestHeaders  map[string][]string `json:"request_headers,omitempty"`
	ResponseHeaders map[string][]string `json:"response_headers,omitempty"`
	RequestBody     string              `json:"request_body,omitempty"`
	ResponseBody    string              `json:"response_body,omitempty"`
	Error           string              `json:"error,omitempty"`
}

// HTTPTrafficResult returns recent secret-redacted HTTP traffic entries.
type HTTPTrafficResult struct {
	Recording bool               `json:"recording"`
	Entries   []HTTPTrafficEntry `json:"entries"`
	Error     string             `json:"error,omitempty"`
}

// KubeContextSummary exposes non-sensitive metadata for a Kubernetes context
// where the user explicitly enabled Allow MCP. File paths and credentials are omitted.
type KubeContextSummary struct {
	Name       string   `json:"name"`
	Cluster    string   `json:"cluster,omitempty"`
	Namespace  string   `json:"namespace,omitempty"`
	Current    bool     `json:"current,omitempty"`
	Namespaces []string `json:"namespaces,omitempty"`
}

// KubeInspectRequest queries an Allow MCP Kubernetes context read-only.
type KubeInspectRequest struct {
	Context      string `json:"context,omitempty"`
	Namespace    string `json:"namespace,omitempty"` // empty = context default, "*" or "all" = all namespaces
	Kind         string `json:"kind,omitempty"`      // empty = health overview; pod, deployment, statefulset, daemonset, job, cronjob, service, node, configmap, ingress, pvc, helm
	Name         string `json:"name,omitempty"`      // specific resource name for detail + events + sanitized YAML
	OnlyProblems *bool  `json:"only_problems,omitempty"`
	Client       string `json:"client,omitempty"`
}

// KubeContainerSummary describes one pod container without env values.
type KubeContainerSummary struct {
	Name         string   `json:"name"`
	Image        string   `json:"image,omitempty"`
	Ready        bool     `json:"ready"`
	State        string   `json:"state,omitempty"`
	Reason       string   `json:"reason,omitempty"`
	Message      string   `json:"message,omitempty"`
	Restarts     int      `json:"restarts,omitempty"`
	LastExitCode int      `json:"last_exit_code,omitempty"`
	LastReason   string   `json:"last_reason,omitempty"`
	LastMessage  string   `json:"last_message,omitempty"`
	EnvKeys      []string `json:"env_keys,omitempty"`
}

// KubePodSummary summarizes a pod's status, crash diagnosis, and containers.
type KubePodSummary struct {
	Name           string                 `json:"name"`
	Namespace      string                 `json:"namespace"`
	Phase          string                 `json:"phase"`
	Ready          string                 `json:"ready"`
	Restarts       int                    `json:"restarts,omitempty"`
	Problem        bool                   `json:"problem,omitempty"`
	Reason         string                 `json:"reason,omitempty"`
	Message        string                 `json:"message,omitempty"`
	Unscheduled    string                 `json:"unscheduled,omitempty"`
	Owner          string                 `json:"owner,omitempty"`
	Node           string                 `json:"node,omitempty"`
	Age            string                 `json:"age,omitempty"`
	Containers     []KubeContainerSummary `json:"containers,omitempty"`
	InitContainers []KubeContainerSummary `json:"init_containers,omitempty"`
}

// KubeDeploymentSummary summarizes a Deployment rollout state.
type KubeDeploymentSummary struct {
	Name      string   `json:"name"`
	Namespace string   `json:"namespace"`
	Desired   int      `json:"desired"`
	Ready     int      `json:"ready"`
	Updated   int      `json:"updated"`
	Available int      `json:"available"`
	Paused    bool     `json:"paused,omitempty"`
	Stalled   string   `json:"stalled,omitempty"`
	Problem   bool     `json:"problem,omitempty"`
	Images    []string `json:"images,omitempty"`
}

// KubeNodeSummary summarizes a Kubernetes node health state.
type KubeNodeSummary struct {
	Name          string   `json:"name"`
	Ready         bool     `json:"ready"`
	Unschedulable bool     `json:"unschedulable,omitempty"`
	Version       string   `json:"version,omitempty"`
	Pressure      []string `json:"pressure,omitempty"`
	Problem       bool     `json:"problem,omitempty"`
}

// KubeEventSummary is a secret-redacted Kubernetes event.
type KubeEventSummary struct {
	Type      string `json:"type"`
	Reason    string `json:"reason"`
	Message   string `json:"message"`
	Count     int    `json:"count,omitempty"`
	Object    string `json:"object,omitempty"`
	Namespace string `json:"namespace,omitempty"`
	LastSeen  string `json:"last_seen,omitempty"`
}

// KubeResourceSummary describes a generic non-Secret Kubernetes resource.
type KubeResourceSummary struct {
	Kind      string `json:"kind"`
	Namespace string `json:"namespace,omitempty"`
	Name      string `json:"name"`
	Status    string `json:"status,omitempty"`
	Summary   string `json:"summary,omitempty"`
	Age       string `json:"age,omitempty"`
	Problem   bool   `json:"problem,omitempty"`
}

// KubeHelmSummary describes a Helm release without secret values.
type KubeHelmSummary struct {
	Name       string `json:"name"`
	Namespace  string `json:"namespace"`
	Chart      string `json:"chart,omitempty"`
	AppVersion string `json:"app_version,omitempty"`
	Status     string `json:"status"`
	Revision   int    `json:"revision,omitempty"`
	Updated    string `json:"updated,omitempty"`
	Problem    bool   `json:"problem,omitempty"`
}

// KubeOverviewCounts summarizes cluster/namespace health counts.
type KubeOverviewCounts struct {
	TotalPods            int `json:"total_pods"`
	UnhealthyPods        int `json:"unhealthy_pods"`
	TotalDeployments     int `json:"total_deployments"`
	UnhealthyDeployments int `json:"unhealthy_deployments"`
	WarningEvents        int `json:"warning_events"`
}

// KubeInspectResult returns bounded, secret-free Kubernetes inspection data.
type KubeInspectResult struct {
	Context      string                  `json:"context"`
	Namespace    string                  `json:"namespace"`
	Summary      *KubeOverviewCounts     `json:"summary,omitempty"`
	Pods         []KubePodSummary        `json:"pods,omitempty"`
	Deployments  []KubeDeploymentSummary `json:"deployments,omitempty"`
	Nodes        []KubeNodeSummary       `json:"nodes,omitempty"`
	Events       []KubeEventSummary      `json:"events,omitempty"`
	Resources    []KubeResourceSummary   `json:"resources,omitempty"`
	HelmReleases []KubeHelmSummary       `json:"helm_releases,omitempty"`
	YAML         string                  `json:"yaml,omitempty"`
	Truncated    bool                    `json:"truncated,omitempty"`
	Error        string                  `json:"error,omitempty"`
}

// DockerInspectRequest lists or inspects Docker containers without env values.
type DockerInspectRequest struct {
	Context      string `json:"context,omitempty"`
	Project      string `json:"project,omitempty"`
	Container    string `json:"container,omitempty"`
	OnlyProblems bool   `json:"only_problems,omitempty"`
	Client       string `json:"client,omitempty"`
}

// DockerContainerSummary summarizes one container's status and ports.
type DockerContainerSummary struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	Image          string `json:"image"`
	Status         string `json:"status"`
	Health         string `json:"health,omitempty"`
	Problem        bool   `json:"problem,omitempty"`
	ExitCode       int    `json:"exit_code,omitempty"`
	OOMKilled      bool   `json:"oom_killed,omitempty"`
	Error          string `json:"error,omitempty"`
	ConflictPort   int    `json:"conflict_port,omitempty"`
	Restarts       int    `json:"restarts,omitempty"`
	ComposeProject string `json:"compose_project,omitempty"`
	Ports          string `json:"ports,omitempty"`
	CPU            string `json:"cpu,omitempty"`
	Memory         string `json:"memory,omitempty"`
}

// DockerContainerDetail returns metadata for one container with env values omitted.
type DockerContainerDetail struct {
	ID            string   `json:"id"`
	Name          string   `json:"name"`
	Image         string   `json:"image"`
	Platform      string   `json:"platform,omitempty"`
	RestartPolicy string   `json:"restart_policy,omitempty"`
	Status        string   `json:"status"`
	ExitCode      int      `json:"exit_code,omitempty"`
	OOMKilled     bool     `json:"oom_killed,omitempty"`
	Error         string   `json:"error,omitempty"`
	Ports         []string `json:"ports,omitempty"`
	Mounts        []string `json:"mounts,omitempty"`
	Networks      []string `json:"networks,omitempty"`
	EnvKeys       []string `json:"env_keys,omitempty"`
	HealthLog     []string `json:"health_log,omitempty"`
}

// DockerInspectResult returns bounded, secret-free Docker container state.
type DockerInspectResult struct {
	Context    string                   `json:"context,omitempty"`
	Containers []DockerContainerSummary `json:"containers,omitempty"`
	Detail     *DockerContainerDetail   `json:"detail,omitempty"`
	Error      string                   `json:"error,omitempty"`
}

// LiveRuntimeSummary exposes Hearth-managed live state that exists only inside
// the desktop app (managed script buffers, active workspaces, port-forwards,
// and opt-in MCP target names).
type LiveRuntimeSummary struct {
	RunningScripts      []string `json:"running_scripts,omitempty"`
	RunningWorkspaces   []string `json:"running_workspaces,omitempty"`
	ActivePortForwards  []string `json:"active_port_forwards,omitempty"`
	AllowedKubeContexts []string `json:"allowed_kube_contexts,omitempty"`
	AllowedDBProfiles   []string `json:"allowed_db_profiles,omitempty"`
}

// BridgeHandlers defines all loopback routes served by the running Hearth desktop app.
type BridgeHandlers struct {
	Propose              func(context.Context, Request) (ProposalReply, error)
	ProposalStatus       func(context.Context, string) (ProposalReply, error)
	Capabilities         func() MCPCapabilities
	ListDBProfiles       func(context.Context, string) ([]DBProfileSummary, error)
	GetDBSchema          func(context.Context, DBSchemaRequest) (DBSchemaResult, error)
	RunDBQuery           func(context.Context, DBQueryRequest) (DBQueryResult, error)
	GetRuntimeLogs       func(context.Context, RuntimeLogsRequest) (RuntimeLogsResult, error)
	GetRecentHTTPTraffic func(context.Context, HTTPTrafficRequest) (HTTPTrafficResult, error)
	ListKubeContexts     func(context.Context, string) ([]KubeContextSummary, error)
	InspectKube          func(context.Context, KubeInspectRequest) (KubeInspectResult, error)
	InspectDocker        func(context.Context, DockerInspectRequest) (DockerInspectResult, error)
	RuntimeSummary       func(context.Context) (LiveRuntimeSummary, error)
	RecordActivity       func(MCPActivityEntry)
	OnAgentEvent         func(AgentEvent)
}

type dbProfilesReply struct {
	Profiles []DBProfileSummary `json:"profiles"`
	Error    string             `json:"error,omitempty"`
}

type dbProfilesRequest struct {
	Client string `json:"client,omitempty"`
}

type kubeContextsReply struct {
	Contexts []KubeContextSummary `json:"contexts"`
	Error    string               `json:"error,omitempty"`
}

// SendProposal submits q to the desktop bridge and returns the tracking reply.
func SendProposal(ctx context.Context, dir string, q Request) (ProposalReply, error) {
	if !q.Valid() {
		if q.EffectiveKind() == KindFix {
			return ProposalReply{}, errors.New("invalid issue ID; call get_environment_diagnostics again")
		}
		return ProposalReply{}, errors.New("invalid proposal request; check parameters against the latest read-only query")
	}
	res, err := postBridge(ctx, dir, "/propose", 12*time.Second, q)
	if err != nil {
		return ProposalReply{}, err
	}
	defer func() { _ = res.Body.Close() }()
	var out ProposalReply
	if res.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(res.Body, 8192)).Decode(&out) != nil {
		return ProposalReply{}, errors.New("hearth refused the proposal; retry in its desktop window")
	}
	if out.Error != "" {
		return out, errors.New(out.Error)
	}
	return out, nil
}

// GetProposalStatus queries the desktop bridge for the current status of proposalID.
func GetProposalStatus(ctx context.Context, dir, proposalID string) (ProposalReply, error) {
	proposalID = strings.TrimSpace(proposalID)
	if !isSafeToken(proposalID, 64) {
		return ProposalReply{}, errors.New("invalid proposal_id")
	}
	res, err := postBridge(ctx, dir, "/mcp/proposal-status", 5*time.Second, ProposalStatusRequest{ProposalID: proposalID})
	if err != nil {
		return ProposalReply{}, err
	}
	defer func() { _ = res.Body.Close() }()
	var out ProposalReply
	if res.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(res.Body, 8192)).Decode(&out) != nil {
		return ProposalReply{}, errors.New("hearth could not check proposal status")
	}
	if out.Error != "" {
		return out, errors.New(out.Error)
	}
	return out, nil
}

// GetCapabilities reads live MCP capability flags from the running desktop app.
func GetCapabilities(ctx context.Context, dir string) (MCPCapabilities, error) {
	res, err := postBridge(ctx, dir, "/mcp/capabilities", 3*time.Second, struct{}{})
	if err != nil {
		return MCPCapabilities{}, err
	}
	defer func() { _ = res.Body.Close() }()
	var out MCPCapabilities
	if res.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(res.Body, 2048)).Decode(&out) != nil {
		return MCPCapabilities{}, errors.New("hearth bridge returned invalid capabilities")
	}
	return out, nil
}

// ListDBProfiles fetches database profiles that have AllowMCP enabled.
func ListDBProfiles(ctx context.Context, dir, client string) ([]DBProfileSummary, error) {
	res, err := postBridge(ctx, dir, "/mcp/db/profiles", 5*time.Second, dbProfilesRequest{Client: client})
	if err != nil {
		return nil, err
	}
	defer func() { _ = res.Body.Close() }()
	var out dbProfilesReply
	if res.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(res.Body, 64*1024)).Decode(&out) != nil {
		return nil, errors.New("hearth bridge refused database profile listing")
	}
	if out.Error != "" {
		return nil, errors.New(out.Error)
	}
	return out.Profiles, nil
}

// GetDBSchema introspects an AllowMCP database profile through the desktop bridge.
func GetDBSchema(ctx context.Context, dir string, req DBSchemaRequest) (DBSchemaResult, error) {
	res, err := postBridge(ctx, dir, "/mcp/db/schema", 15*time.Second, req)
	if err != nil {
		return DBSchemaResult{}, err
	}
	defer func() { _ = res.Body.Close() }()
	var out DBSchemaResult
	if res.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(res.Body, 256*1024)).Decode(&out) != nil {
		return DBSchemaResult{}, errors.New("hearth bridge refused database schema request")
	}
	if out.Error != "" {
		return DBSchemaResult{}, errors.New(out.Error)
	}
	return out, nil
}

// RunDBQuery runs a DBMS-enforced read-only query through the desktop bridge.
func RunDBQuery(ctx context.Context, dir string, req DBQueryRequest) (DBQueryResult, error) {
	res, err := postBridge(ctx, dir, "/mcp/db/query", 15*time.Second, req)
	if err != nil {
		return DBQueryResult{}, err
	}
	defer func() { _ = res.Body.Close() }()
	var out DBQueryResult
	if res.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(res.Body, 256*1024)).Decode(&out) != nil {
		return DBQueryResult{}, errors.New("hearth bridge refused database query request")
	}
	if out.Error != "" {
		return DBQueryResult{}, errors.New(out.Error)
	}
	return out, nil
}

// GetRuntimeLogs fetches secret-redacted runtime logs through the desktop bridge.
func GetRuntimeLogs(ctx context.Context, dir string, req RuntimeLogsRequest) (RuntimeLogsResult, error) {
	res, err := postBridge(ctx, dir, "/mcp/logs", 12*time.Second, req)
	if err != nil {
		return RuntimeLogsResult{}, err
	}
	defer func() { _ = res.Body.Close() }()
	var out RuntimeLogsResult
	if res.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(res.Body, 256*1024)).Decode(&out) != nil {
		return RuntimeLogsResult{}, errors.New("hearth bridge refused runtime logs request")
	}
	if out.Error != "" {
		return RuntimeLogsResult{}, errors.New(out.Error)
	}
	return out, nil
}

// GetRecentHTTPTraffic fetches recent secret-redacted HTTP traffic from Hearth's
// in-memory HTTP & Webhook Inspector through the desktop bridge.
func GetRecentHTTPTraffic(ctx context.Context, dir string, req HTTPTrafficRequest) (HTTPTrafficResult, error) {
	res, err := postBridge(ctx, dir, "/mcp/http-traffic", 8*time.Second, req)
	if err != nil {
		return HTTPTrafficResult{}, err
	}
	defer func() { _ = res.Body.Close() }()
	var out HTTPTrafficResult
	if res.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(res.Body, 512*1024)).Decode(&out) != nil {
		return HTTPTrafficResult{}, errors.New("hearth bridge refused http traffic request")
	}
	if out.Error != "" {
		return HTTPTrafficResult{}, errors.New(out.Error)
	}
	return out, nil
}

// ListKubeContexts fetches Kubernetes contexts that have Allow MCP enabled.
func ListKubeContexts(ctx context.Context, dir, client string) ([]KubeContextSummary, error) {
	res, err := postBridge(ctx, dir, "/mcp/kube/contexts", 5*time.Second, dbProfilesRequest{Client: client})
	if err != nil {
		return nil, err
	}
	defer func() { _ = res.Body.Close() }()
	var out kubeContextsReply
	if res.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(res.Body, 64*1024)).Decode(&out) != nil {
		return nil, errors.New("hearth bridge refused kubernetes context listing")
	}
	if out.Error != "" {
		return nil, errors.New(out.Error)
	}
	return out.Contexts, nil
}

// InspectKube queries an Allow MCP Kubernetes context read-only through the bridge.
func InspectKube(ctx context.Context, dir string, req KubeInspectRequest) (KubeInspectResult, error) {
	res, err := postBridge(ctx, dir, "/mcp/kube/inspect", 22*time.Second, req)
	if err != nil {
		return KubeInspectResult{}, err
	}
	defer func() { _ = res.Body.Close() }()
	var out KubeInspectResult
	if res.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(res.Body, 512*1024)).Decode(&out) != nil {
		return KubeInspectResult{}, errors.New("hearth bridge refused kubernetes inspect request")
	}
	if out.Error != "" {
		return KubeInspectResult{}, errors.New(out.Error)
	}
	return out, nil
}

// InspectDocker lists or inspects Docker containers without env values through the bridge.
func InspectDocker(ctx context.Context, dir string, req DockerInspectRequest) (DockerInspectResult, error) {
	res, err := postBridge(ctx, dir, "/mcp/docker/inspect", 15*time.Second, req)
	if err != nil {
		return DockerInspectResult{}, err
	}
	defer func() { _ = res.Body.Close() }()
	var out DockerInspectResult
	if res.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(res.Body, 512*1024)).Decode(&out) != nil {
		return DockerInspectResult{}, errors.New("hearth bridge refused docker inspect request")
	}
	if out.Error != "" {
		return DockerInspectResult{}, errors.New(out.Error)
	}
	return out, nil
}

// GetRuntimeSummary reads Hearth-managed live runtime targets (scripts, workspaces, port-forwards).
func GetRuntimeSummary(ctx context.Context, dir string) (LiveRuntimeSummary, error) {
	res, err := postBridge(ctx, dir, "/mcp/runtime-summary", 3*time.Second, struct{}{})
	if err != nil {
		return LiveRuntimeSummary{}, err
	}
	defer func() { _ = res.Body.Close() }()
	var out LiveRuntimeSummary
	if res.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(res.Body, 64*1024)).Decode(&out) != nil {
		return LiveRuntimeSummary{}, errors.New("hearth bridge refused runtime summary request")
	}
	return out, nil
}

// RecordActivity sends a sanitized MCP call audit record to the desktop app.
func RecordActivity(ctx context.Context, dir string, entry MCPActivityEntry) error {
	if entry.Tool == "" {
		return nil
	}
	res, err := postBridge(ctx, dir, "/mcp/activity", 1500*time.Millisecond, entry)
	if err != nil {
		return err
	}
	_ = res.Body.Close()
	return nil
}
