// Package proposals carries requests to the desktop, never executable plans.
package proposals

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

var ErrNoWindow = errors.New("open the Hearth desktop window before proposing a fix")

// Proposal action kinds accepted by the desktop bridge. Empty kind defaults
// to KindFix for backward compatibility with older propose_fix callers.
const (
	KindFix             = "fix"
	KindProjectPrepare  = "project_prepare"
	KindStopProcess     = "stop_process"
	KindServiceAction   = "service_action"
	KindSkillAction     = "skill_action"
	KindToolInstall     = "tool_install"
	KindCleanup         = "cleanup"
	KindDBQuery         = "db_query"
	KindWorkspaceAction = "workspace_action"
	KindKubeAction      = "kube_action"
	KindDockerAction    = "docker_action"
)

// Request selects an existing desktop plan action or opens a SQL draft tab;
// commands, edits, and confirmation are never accepted across the MCP boundary.
type Request struct {
	Kind         string   `json:"kind,omitempty" jsonschema:"Proposal kind; omit for propose_fix."`
	Client       string   `json:"client,omitempty" jsonschema:"Optional calling AI client label."`
	IssueID      string   `json:"issue_id,omitempty" jsonschema:"ID returned by get_environment_diagnostics. The desktop rechecks this issue; no command or plan can be supplied."`
	Project      string   `json:"project,omitempty" jsonschema:"Registered project absolute path."`
	Port         string   `json:"port,omitempty" jsonschema:"Listening TCP port number."`
	PID          string   `json:"pid,omitempty" jsonschema:"Process ID."`
	Service      string   `json:"service,omitempty" jsonschema:"Local database service name or identifier."`
	Action       string   `json:"action,omitempty" jsonschema:"Action selector (start/stop/restart for services, workspaces, or Docker containers; restart/scale for Kubernetes workloads; link_all/remove/remove_broken/merge_duplicates for skills)."`
	Skill        string   `json:"skill,omitempty" jsonschema:"Skill name."`
	Tool         string   `json:"tool,omitempty" jsonschema:"Hearth tool ID such as node, python, go, or rust."`
	Version      string   `json:"version,omitempty" jsonschema:"Optional target version string."`
	Kinds        []string `json:"kinds,omitempty" jsonschema:"Optional cleanup candidate kinds."`
	Profile      string   `json:"profile,omitempty" jsonschema:"AllowMCP database profile ID or name for db_query proposals."`
	Database     string   `json:"database,omitempty" jsonschema:"Optional target database name for db_query proposals."`
	Title        string   `json:"title,omitempty" jsonschema:"Optional short draft tab name for db_query proposals."`
	SQL          string   `json:"sql,omitempty" jsonschema:"Proposed SQL draft for manual review and execution in Hearth Database Viewer."`
	PreviewSQL   string   `json:"preview_sql,omitempty" jsonschema:"Optional read-only SELECT or EXPLAIN preview query."`
	Reason       string   `json:"reason,omitempty" jsonschema:"Short human-readable explanation of what the proposed query or action does."`
	Context      string   `json:"context,omitempty" jsonschema:"Allow MCP Kubernetes context or optional Docker context."`
	Namespace    string   `json:"namespace,omitempty" jsonschema:"Kubernetes namespace."`
	ResourceKind string   `json:"resource_kind,omitempty" jsonschema:"Kubernetes workload kind (Deployment, StatefulSet, DaemonSet)."`
	ResourceName string   `json:"resource_name,omitempty" jsonschema:"Kubernetes workload name."`
	Replicas     *int     `json:"replicas,omitempty" jsonschema:"Target replica count for Kubernetes scale action (0-100)."`
	Container    string   `json:"container,omitempty" jsonschema:"Docker container name or ID."`
}

// EffectiveKind normalizes empty Kind to KindFix.
func (r Request) EffectiveKind() string {
	if r.Kind == "" {
		return KindFix
	}
	return r.Kind
}

func isSafeToken(s string, maxLen int) bool {
	if len(s) == 0 || len(s) > maxLen {
		return false
	}
	for _, c := range s {
		if c < 0x20 || c == 0x7f {
			return false
		}
	}
	return true
}

func isDigits(s string, maxLen int) bool {
	if len(s) == 0 || len(s) > maxLen {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

func isToolID(s string) bool {
	if len(s) == 0 || len(s) > 64 {
		return false
	}
	for i, c := range s {
		alphaNum := (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9')
		if i == 0 {
			if !alphaNum {
				return false
			}
			continue
		}
		if !alphaNum && c != '_' && c != '-' {
			return false
		}
	}
	return true
}

func isVersionSpec(s string) bool {
	if len(s) == 0 || len(s) > 64 {
		return false
	}
	for i, c := range s {
		alphaNum := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
		if i == 0 {
			if !alphaNum {
				return false
			}
			continue
		}
		if !alphaNum && c != '.' && c != '+' && c != '_' && c != '-' {
			return false
		}
	}
	return true
}

func isSafeText(s string, maxLen int) bool {
	if len(s) == 0 || len(s) > maxLen {
		return false
	}
	for _, c := range s {
		if c == 0 || (c < 0x20 && c != '\n' && c != '\r' && c != '\t') || c == 0x7f {
			return false
		}
	}
	return true
}

func (r Request) Valid() bool {
	if r.Client != "" && !isSafeToken(r.Client, 64) {
		return false
	}
	switch r.EffectiveKind() {
	case KindFix:
		if len(r.IssueID) != 64 {
			return false
		}
		for _, c := range r.IssueID {
			if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
				return false
			}
		}
		return true
	case KindProjectPrepare:
		return isSafeToken(r.Project, 512) && filepath.IsAbs(r.Project)
	case KindStopProcess:
		return isDigits(r.Port, 5) && isDigits(r.PID, 10)
	case KindServiceAction:
		if !isSafeToken(r.Service, 128) {
			return false
		}
		switch r.Action {
		case "start", "stop", "restart":
			return true
		}
		return false
	case KindSkillAction:
		if r.Project != "" && (!isSafeToken(r.Project, 512) || !filepath.IsAbs(r.Project)) {
			return false
		}
		switch r.Action {
		case "merge_duplicates":
			return r.Skill == "" || isSafeToken(r.Skill, 128)
		case "link_all", "remove", "remove_broken":
			return isSafeToken(r.Skill, 128)
		}
		return false
	case KindToolInstall:
		if !isToolID(r.Tool) {
			return false
		}
		if r.Version != "" && !isVersionSpec(r.Version) {
			return false
		}
		return true
	case KindCleanup:
		if len(r.Kinds) > 16 {
			return false
		}
		for _, k := range r.Kinds {
			if !isSafeToken(k, 64) {
				return false
			}
		}
		return true
	case KindDBQuery:
		if !isSafeToken(r.Profile, 128) || !isSafeText(strings.TrimSpace(r.SQL), 32*1024) {
			return false
		}
		if r.Database != "" && !isSafeToken(r.Database, 128) {
			return false
		}
		if r.Title != "" && !isSafeToken(r.Title, 128) {
			return false
		}
		if r.PreviewSQL != "" && !isSafeText(strings.TrimSpace(r.PreviewSQL), 16*1024) {
			return false
		}
		if r.Reason != "" && !isSafeText(strings.TrimSpace(r.Reason), 512) {
			return false
		}
		return true
	case KindWorkspaceAction:
		if !isSafeToken(r.Project, 512) || !filepath.IsAbs(r.Project) {
			return false
		}
		if r.Reason != "" && !isSafeText(strings.TrimSpace(r.Reason), 512) {
			return false
		}
		switch r.Action {
		case "start", "stop", "restart":
			return true
		}
		return false
	case KindKubeAction:
		if !isSafeToken(r.Context, 256) || strings.HasPrefix(r.Context, "-") {
			return false
		}
		if !isSafeToken(r.Namespace, 128) || strings.HasPrefix(r.Namespace, "-") {
			return false
		}
		if !isSafeToken(r.ResourceName, 253) || strings.HasPrefix(r.ResourceName, "-") {
			return false
		}
		if r.Reason != "" && !isSafeText(strings.TrimSpace(r.Reason), 512) {
			return false
		}
		switch r.Action {
		case "restart":
			return r.ResourceKind == "Deployment" || r.ResourceKind == "StatefulSet" || r.ResourceKind == "DaemonSet"
		case "scale":
			if r.ResourceKind != "Deployment" && r.ResourceKind != "StatefulSet" {
				return false
			}
			return r.Replicas != nil && *r.Replicas >= 0 && *r.Replicas <= 100
		}
		return false
	case KindDockerAction:
		if !isSafeToken(r.Container, 256) || strings.HasPrefix(r.Container, "-") {
			return false
		}
		if r.Context != "" && (!isSafeToken(r.Context, 128) || strings.HasPrefix(r.Context, "-")) {
			return false
		}
		if r.Reason != "" && !isSafeText(strings.TrimSpace(r.Reason), 512) {
			return false
		}
		switch r.Action {
		case "start", "stop", "restart":
			return true
		}
		return false
	default:
		return false
	}
}

type endpoint struct{ Address, Token string }
type reply struct {
	Error string `json:"error,omitempty"`
}

// Listen publishes an authenticated loopback endpoint in the user's config dir.
// Closing the window cancels handlers, closes sockets and removes its own record.
func Listen(dir string, handle func(context.Context, Request) error) (func(), error) {
	return ListenWithEvents(dir, handle, nil)
}

// ListenWithEvents publishes the authenticated loopback endpoint for both
// proposal requests (/propose) and strict-schema agent lifecycle events (/agent-event).
func ListenWithEvents(dir string, handle func(context.Context, Request) error, onEvent func(AgentEvent)) (func(), error) {
	var proposeFn func(context.Context, Request) (ProposalReply, error)
	if handle != nil {
		proposeFn = func(ctx context.Context, q Request) (ProposalReply, error) {
			if err := handle(ctx, q); err != nil {
				return ProposalReply{}, err
			}
			return ProposalReply{Status: StatusPending}, nil
		}
	}
	return ListenWithBridge(dir, BridgeHandlers{
		Propose:      proposeFn,
		OnAgentEvent: onEvent,
	})
}

func decodeStrictJSON(w http.ResponseWriter, body io.ReadCloser, limit int64, dst any) bool {
	d := json.NewDecoder(http.MaxBytesReader(w, body, limit))
	d.DisallowUnknownFields()
	if err := d.Decode(dst); err != nil {
		return false
	}
	return d.Decode(new(any)) == io.EOF
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

// ListenWithBridge publishes the authenticated loopback endpoint for all
// Hearth MCP 2.0 routes (proposals, proposal status, capabilities, opt-in DB
// gateway, redacted runtime logs, activity audit log, and agent hook events).
func ListenWithBridge(dir string, h BridgeHandlers) (func(), error) {
	if dir == "" {
		return nil, errors.New("proposal config directory is unavailable")
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("listen for proposals: %w", err)
	}
	ep := endpoint{ln.Addr().String(), rand.Text()}
	ctx, cancel := context.WithCancel(context.Background())
	server := &http.Server{ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 25 * time.Second, BaseContext: func(net.Listener) context.Context { return ctx }}
	server.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+ep.Token)) != 1 {
			http.Error(w, "refused", http.StatusForbidden)
			return
		}
		switch r.URL.Path {
		case "/propose":
			var q Request
			if !decodeStrictJSON(w, r.Body, 64*1024, &q) || !q.Valid() {
				http.Error(w, "invalid proposal request", http.StatusBadRequest)
				return
			}
			callCtx, stop := context.WithTimeout(r.Context(), 10*time.Second)
			defer stop()
			var result ProposalReply
			if h.Propose != nil {
				out, err := h.Propose(callCtx, q)
				result = out
				if err != nil && result.Error == "" {
					result.Error = err.Error()
				}
			}
			writeJSON(w, result)

		case "/mcp/proposal-status":
			if h.ProposalStatus == nil {
				http.Error(w, "unavailable", http.StatusNotFound)
				return
			}
			var q ProposalStatusRequest
			if !decodeStrictJSON(w, r.Body, 1024, &q) || !isSafeToken(strings.TrimSpace(q.ProposalID), 64) {
				http.Error(w, "invalid proposal status request", http.StatusBadRequest)
				return
			}
			callCtx, stop := context.WithTimeout(r.Context(), 5*time.Second)
			defer stop()
			out, err := h.ProposalStatus(callCtx, strings.TrimSpace(q.ProposalID))
			if err != nil && out.Error == "" {
				out.Error = err.Error()
			}
			writeJSON(w, out)

		case "/mcp/capabilities":
			if h.Capabilities == nil {
				http.Error(w, "unavailable", http.StatusNotFound)
				return
			}
			_, _ = io.Copy(io.Discard, http.MaxBytesReader(w, r.Body, 1024))
			writeJSON(w, h.Capabilities())

		case "/mcp/db/profiles":
			if h.ListDBProfiles == nil {
				http.Error(w, "unavailable", http.StatusNotFound)
				return
			}
			var q dbProfilesRequest
			if !decodeStrictJSON(w, r.Body, 1024, &q) {
				http.Error(w, "invalid request", http.StatusBadRequest)
				return
			}
			callCtx, stop := context.WithTimeout(r.Context(), 5*time.Second)
			defer stop()
			profiles, err := h.ListDBProfiles(callCtx, strings.TrimSpace(q.Client))
			out := dbProfilesReply{Profiles: profiles}
			if err != nil {
				out.Error = err.Error()
			}
			writeJSON(w, out)

		case "/mcp/db/schema":
			if h.GetDBSchema == nil {
				http.Error(w, "unavailable", http.StatusNotFound)
				return
			}
			var q DBSchemaRequest
			if !decodeStrictJSON(w, r.Body, 4096, &q) || !isSafeToken(strings.TrimSpace(q.Profile), 128) {
				http.Error(w, "invalid db schema request", http.StatusBadRequest)
				return
			}
			callCtx, stop := context.WithTimeout(r.Context(), 12*time.Second)
			defer stop()
			out, err := h.GetDBSchema(callCtx, q)
			if err != nil && out.Error == "" {
				out.Error = err.Error()
			}
			writeJSON(w, out)

		case "/mcp/db/query":
			if h.RunDBQuery == nil {
				http.Error(w, "unavailable", http.StatusNotFound)
				return
			}
			var q DBQueryRequest
			if !decodeStrictJSON(w, r.Body, 64*1024, &q) || !isSafeToken(strings.TrimSpace(q.Profile), 128) {
				http.Error(w, "invalid db query request", http.StatusBadRequest)
				return
			}
			callCtx, stop := context.WithTimeout(r.Context(), 12*time.Second)
			defer stop()
			out, err := h.RunDBQuery(callCtx, q)
			if err != nil && out.Error == "" {
				out.Error = err.Error()
			}
			writeJSON(w, out)

		case "/mcp/logs":
			if h.GetRuntimeLogs == nil {
				http.Error(w, "unavailable", http.StatusNotFound)
				return
			}
			var q RuntimeLogsRequest
			if !decodeStrictJSON(w, r.Body, 4096, &q) {
				http.Error(w, "invalid runtime logs request", http.StatusBadRequest)
				return
			}
			callCtx, stop := context.WithTimeout(r.Context(), 12*time.Second)
			defer stop()
			out, err := h.GetRuntimeLogs(callCtx, q)
			if err != nil && out.Error == "" {
				out.Error = err.Error()
			}
			writeJSON(w, out)

		case "/mcp/http-traffic":
			if h.GetRecentHTTPTraffic == nil {
				http.Error(w, "unavailable", http.StatusNotFound)
				return
			}
			var q HTTPTrafficRequest
			if !decodeStrictJSON(w, r.Body, 4096, &q) {
				http.Error(w, "invalid http traffic request", http.StatusBadRequest)
				return
			}
			callCtx, stop := context.WithTimeout(r.Context(), 8*time.Second)
			defer stop()
			out, err := h.GetRecentHTTPTraffic(callCtx, q)
			if err != nil && out.Error == "" {
				out.Error = err.Error()
			}
			writeJSON(w, out)

		case "/mcp/kube/contexts":
			if h.ListKubeContexts == nil {
				http.Error(w, "unavailable", http.StatusNotFound)
				return
			}
			var q dbProfilesRequest
			if !decodeStrictJSON(w, r.Body, 1024, &q) {
				http.Error(w, "invalid request", http.StatusBadRequest)
				return
			}
			callCtx, stop := context.WithTimeout(r.Context(), 5*time.Second)
			defer stop()
			contexts, err := h.ListKubeContexts(callCtx, strings.TrimSpace(q.Client))
			out := kubeContextsReply{Contexts: contexts}
			if err != nil {
				out.Error = err.Error()
			}
			writeJSON(w, out)

		case "/mcp/kube/inspect":
			if h.InspectKube == nil {
				http.Error(w, "unavailable", http.StatusNotFound)
				return
			}
			var q KubeInspectRequest
			if !decodeStrictJSON(w, r.Body, 4096, &q) {
				http.Error(w, "invalid kubernetes inspect request", http.StatusBadRequest)
				return
			}
			callCtx, stop := context.WithTimeout(r.Context(), 20*time.Second)
			defer stop()
			out, err := h.InspectKube(callCtx, q)
			if err != nil && out.Error == "" {
				out.Error = err.Error()
			}
			writeJSON(w, out)

		case "/mcp/docker/inspect":
			if h.InspectDocker == nil {
				http.Error(w, "unavailable", http.StatusNotFound)
				return
			}
			var q DockerInspectRequest
			if !decodeStrictJSON(w, r.Body, 4096, &q) {
				http.Error(w, "invalid docker inspect request", http.StatusBadRequest)
				return
			}
			callCtx, stop := context.WithTimeout(r.Context(), 12*time.Second)
			defer stop()
			out, err := h.InspectDocker(callCtx, q)
			if err != nil && out.Error == "" {
				out.Error = err.Error()
			}
			writeJSON(w, out)

		case "/mcp/runtime-summary":
			if h.RuntimeSummary == nil {
				writeJSON(w, LiveRuntimeSummary{})
				return
			}
			_, _ = io.Copy(io.Discard, http.MaxBytesReader(w, r.Body, 1024))
			callCtx, stop := context.WithTimeout(r.Context(), 3*time.Second)
			defer stop()
			out, err := h.RuntimeSummary(callCtx)
			if err != nil {
				writeJSON(w, LiveRuntimeSummary{})
				return
			}
			writeJSON(w, out)

		case "/mcp/activity":
			if h.RecordActivity == nil {
				writeJSON(w, reply{})
				return
			}
			var entry MCPActivityEntry
			if !decodeStrictJSON(w, r.Body, 2048, &entry) || !isSafeToken(entry.Tool, 64) {
				http.Error(w, "invalid activity entry", http.StatusBadRequest)
				return
			}
			if entry.Timestamp == 0 {
				entry.Timestamp = time.Now().Unix()
			}
			h.RecordActivity(entry)
			writeJSON(w, reply{})

		case "/agent-event":
			if h.OnAgentEvent == nil {
				http.Error(w, "unavailable", http.StatusNotFound)
				return
			}
			var ev AgentEvent
			if !decodeStrictJSON(w, r.Body, 2048, &ev) || !ev.Valid() {
				http.Error(w, "invalid agent event", http.StatusBadRequest)
				return
			}
			if ev.Timestamp == 0 {
				ev.Timestamp = time.Now().Unix()
			}
			h.OnAgentEvent(ev)
			writeJSON(w, reply{})

		default:
			http.Error(w, "refused", http.StatusForbidden)
		}
	})
	path := filepath.Join(dir, "mcp-bridge.json")
	data, _ := json.Marshal(ep)
	// A new inode avoids retaining permissive modes from a previous record.
	tmp, err := os.CreateTemp(dir, ".mcp-bridge-*")
	if err == nil {
		_, err = tmp.Write(data)
		closeErr := tmp.Close()
		if err == nil {
			err = closeErr
		}
		if err == nil {
			err = os.Rename(tmp.Name(), path)
		}
		_ = os.Remove(tmp.Name())
	}
	if err != nil {
		cancel()
		_ = ln.Close()
		return nil, fmt.Errorf("publish proposal endpoint: %w", err)
	}
	go func() { _ = server.Serve(ln) }()
	return func() {
		cancel()
		_ = server.Close()
		if current, err := os.ReadFile(path); err == nil && string(current) == string(data) {
			_ = os.Remove(path)
		}
	}, nil
}

func postBridge(ctx context.Context, dir, route string, timeout time.Duration, payload any) (*http.Response, error) {
	if dir == "" {
		return nil, ErrNoWindow
	}
	data, err := os.ReadFile(filepath.Join(dir, "mcp-bridge.json"))
	if err != nil {
		return nil, ErrNoWindow
	}
	var ep endpoint
	if json.Unmarshal(data, &ep) != nil || ep.Token == "" {
		return nil, ErrNoWindow
	}
	host, port, err := net.SplitHostPort(ep.Address)
	if err != nil || host != "127.0.0.1" || port == "" {
		return nil, ErrNoWindow
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://"+ep.Address+route, strings.NewReader(string(body)))
	if err != nil {
		return nil, ErrNoWindow
	}
	req.Header.Set("Authorization", "Bearer "+ep.Token)
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{
		Timeout:       timeout,
		Transport:     &http.Transport{Proxy: nil, DisableKeepAlives: true},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	res, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if os.IsTimeout(err) || errors.Is(err, context.DeadlineExceeded) {
			return nil, errors.New("hearth desktop window timed out responding to the proposal; retry in the desktop")
		}
		return nil, ErrNoWindow
	}
	return res, nil
}

// Send never opens a window or starts an operation. Only the desktop can plan.
func Send(ctx context.Context, dir string, q Request) error {
	if !q.Valid() {
		if q.EffectiveKind() == KindFix {
			return errors.New("invalid issue ID; call get_issues again")
		}
		return errors.New("invalid proposal request; check parameters against the latest read-only query")
	}
	res, err := postBridge(ctx, dir, "/propose", 12*time.Second, q)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	var out reply
	if res.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(res.Body, 2048)).Decode(&out) != nil {
		return errors.New("hearth refused the proposal; retry in its desktop window")
	}
	if out.Error != "" {
		return errors.New(out.Error)
	}
	return nil
}
