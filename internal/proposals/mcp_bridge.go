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
	Source    string `json:"source,omitempty"` // script, docker, kube
	Project   string `json:"project,omitempty"`
	Service   string `json:"service,omitempty"`
	Container string `json:"container,omitempty"`
	Namespace string `json:"namespace,omitempty"`
	Pod       string `json:"pod,omitempty"`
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

// BridgeHandlers defines all loopback routes served by the running Hearth desktop app.
type BridgeHandlers struct {
	Propose        func(context.Context, Request) (ProposalReply, error)
	ProposalStatus func(context.Context, string) (ProposalReply, error)
	Capabilities   func() MCPCapabilities
	ListDBProfiles func(context.Context, string) ([]DBProfileSummary, error)
	GetDBSchema    func(context.Context, DBSchemaRequest) (DBSchemaResult, error)
	RunDBQuery     func(context.Context, DBQueryRequest) (DBQueryResult, error)
	GetRuntimeLogs func(context.Context, RuntimeLogsRequest) (RuntimeLogsResult, error)
	RecordActivity func(MCPActivityEntry)
	OnAgentEvent   func(AgentEvent)
}

type dbProfilesReply struct {
	Profiles []DBProfileSummary `json:"profiles"`
	Error    string             `json:"error,omitempty"`
}

type dbProfilesRequest struct {
	Client string `json:"client,omitempty"`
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
