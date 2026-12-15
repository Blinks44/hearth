package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"

	"github.com/Blinks44/hearth/internal/dbview"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/proposals"
	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/store"
	hearthui "github.com/Blinks44/hearth/internal/ui"
	"github.com/Blinks44/hearth/locales"
)

const (
	mcpActivityLimit     = 50
	mcpMaxRuntimeLogRows = 200
	mcpDefaultLogRows    = 80
)

// pendingMCPProposal is a lightweight summary shown in the Tray banner while
// an incoming MCP proposal awaits human review in the Hearth window.
type pendingMCPProposal struct {
	ID     string
	Client string
	Tool   string
	Target string
	Kind   string
}

type mcpBridgeHub struct {
	mu       sync.Mutex
	seq      uint64
	activity []proposals.MCPActivityEntry
	tracked  map[string]proposals.ProposalReply
	order    []string
	pending  []pendingMCPProposal
}

func newMCPBridgeHub() *mcpBridgeHub {
	return &mcpBridgeHub{
		tracked: map[string]proposals.ProposalReply{},
	}
}

func (m *mcpBridgeHub) nextProposalID() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.seq++
	return fmt.Sprintf("p-%d", m.seq)
}

func (m *mcpBridgeHub) recordActivity(e proposals.MCPActivityEntry) []proposals.MCPActivityEntry {
	m.mu.Lock()
	defer m.mu.Unlock()
	if e.Timestamp == 0 {
		e.Timestamp = time.Now().Unix()
	}
	if e.ID == "" {
		m.seq++
		e.ID = fmt.Sprintf("act-%d", m.seq)
	}
	if len(e.Target) > 96 {
		e.Target = e.Target[:96]
	}
	if len(e.Summary) > 120 {
		e.Summary = e.Summary[:120]
	}
	m.activity = append([]proposals.MCPActivityEntry{e}, m.activity...)
	if len(m.activity) > mcpActivityLimit {
		m.activity = m.activity[:mcpActivityLimit]
	}
	return slices.Clone(m.activity)
}

func (m *mcpBridgeHub) trackProposal(id string, reply proposals.ProposalReply, banner *pendingMCPProposal) {
	m.mu.Lock()
	defer m.mu.Unlock()
	reply.ProposalID = id
	m.tracked[id] = reply
	m.order = append(m.order, id)
	for len(m.order) > 100 {
		old := m.order[0]
		m.order = m.order[1:]
		delete(m.tracked, old)
	}
	if banner != nil {
		m.pending = append([]pendingMCPProposal{*banner}, m.pending...)
		if len(m.pending) > 10 {
			m.pending = m.pending[:10]
		}
	}
}

func (m *mcpBridgeHub) updateProposal(id string, status proposals.ProposalStatus, msg string) {
	if id == "" {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	cur, ok := m.tracked[id]
	if !ok {
		cur = proposals.ProposalReply{ProposalID: id}
	}
	cur.Status = status
	if msg != "" {
		cur.Message = msg
	}
	m.tracked[id] = cur
	if status == proposals.StatusApproved || status == proposals.StatusRejected || status == proposals.StatusFailed {
		m.pending = slices.DeleteFunc(m.pending, func(p pendingMCPProposal) bool { return p.ID == id })
	}
}

func (m *mcpBridgeHub) proposalStatus(id string) (proposals.ProposalReply, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.tracked[id]
	return r, ok
}

func (m *mcpBridgeHub) latestPending() *pendingMCPProposal {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.pending) == 0 {
		return nil
	}
	cp := m.pending[0]
	return &cp
}

func (m *mcpBridgeHub) pendingCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.pending)
}

func (h *appHost) currentMCPCapabilities() proposals.MCPCapabilities {
	cfg := h.list.settings.HearthMCP
	return proposals.MCPCapabilities{
		Enabled:     cfg.IsEnabled(),
		Diagnostics: cfg.DiagnosticsEnabled(),
		RuntimeLogs: cfg.RuntimeLogsEnabled(),
		Docker:      cfg.DockerEnabled(),
		Kubernetes:  cfg.KubernetesEnabled(),
		Databases:   cfg.DatabasesEnabled(),
		Proposals:   cfg.ProposalsEnabled(),
	}
}

func (h *appHost) publishMCPActivity(e proposals.MCPActivityEntry) {
	if h.mcpHub == nil {
		return
	}
	feed := h.mcpHub.recordActivity(e)
	if h.win != nil && !h.closing.Load() {
		h.updateMCP(func() {
			h.app.MCPActivity = feed
		})
	}
}

func (h *appHost) syncPendingMCPToUI() {
	if h.mcpHub == nil || h.win == nil || h.closing.Load() {
		return
	}
	latest := h.mcpHub.latestPending()
	count := h.mcpHub.pendingCount()
	h.updateMCP(func() {
		h.app.PendingMCPCount = count
		if latest != nil {
			h.app.PendingMCPProposal = &hearthui.PendingMCPBanner{
				ID:     latest.ID,
				Client: latest.Client,
				Tool:   latest.Tool,
				Target: latest.Target,
				Kind:   latest.Kind,
			}
		} else {
			h.app.PendingMCPProposal = nil
		}
		if h.tray != nil {
			h.tray.invalidatePopover()
		}
	})
}

func (h *appHost) findAllowedMCPProfile(selector string) (store.DatabaseProfile, bool, bool) {
	selector = strings.TrimSpace(selector)
	if selector == "" {
		return store.DatabaseProfile{}, false, false
	}
	var matched *store.DatabaseProfile
	for i := range h.list.settings.DatabaseProfiles {
		p := h.list.settings.DatabaseProfiles[i]
		if p.ID == selector || strings.EqualFold(p.Name, selector) {
			cp := p
			matched = &cp
			break
		}
	}
	if matched == nil {
		return store.DatabaseProfile{}, false, false
	}
	return *matched, true, matched.AllowMCP
}

func (h *appHost) mcpListDBProfiles(_ context.Context, client string) ([]proposals.DBProfileSummary, error) {
	start := time.Now()
	caps := h.currentMCPCapabilities()
	if !caps.Enabled || !caps.Databases {
		h.publishMCPActivity(proposals.MCPActivityEntry{
			Client: client, Tool: "db_list_profiles", Status: "denied", Summary: "capability disabled",
		})
		return nil, errors.New("database MCP capability is disabled in Hearth -> MCP")
	}
	out := []proposals.DBProfileSummary{}
	for _, p := range h.list.settings.DatabaseProfiles {
		if !p.AllowMCP {
			continue
		}
		out = append(out, proposals.DBProfileSummary{
			ID:          p.ID,
			Name:        p.Name,
			Engine:      p.Engine,
			Environment: cmp.Or(p.Env, "local"),
			Database:    p.DBName,
			ReadOnly:    true,
		})
	}
	h.publishMCPActivity(proposals.MCPActivityEntry{
		Client:     client,
		Tool:       "db_list_profiles",
		Status:     "ok",
		Summary:    fmt.Sprintf("%d profiles", len(out)),
		DurationMS: time.Since(start).Milliseconds(),
	})
	return out, nil
}

func (h *appHost) mcpGetDBSchema(ctx context.Context, req proposals.DBSchemaRequest) (proposals.DBSchemaResult, error) {
	start := time.Now()
	caps := h.currentMCPCapabilities()
	if !caps.Enabled || !caps.Databases {
		h.publishMCPActivity(proposals.MCPActivityEntry{
			Client: req.Client, Tool: "db_schema", Target: req.Profile, Status: "denied", Summary: "capability disabled",
		})
		return proposals.DBSchemaResult{}, errors.New("database MCP capability is disabled in Hearth -> MCP")
	}
	prof, found, allowed := h.findAllowedMCPProfile(req.Profile)
	if !found {
		h.publishMCPActivity(proposals.MCPActivityEntry{
			Client: req.Client, Tool: "db_schema", Target: req.Profile, Status: "denied", Summary: "profile not found",
		})
		return proposals.DBSchemaResult{}, errors.New("database profile not found or not enabled for MCP")
	}
	if !allowed {
		h.publishMCPActivity(proposals.MCPActivityEntry{
			Client: req.Client, Tool: "db_schema", Target: prof.Name, Status: "denied", Summary: "Allow MCP is off",
		})
		return proposals.DBSchemaResult{}, fmt.Errorf("profile %q does not have Allow MCP enabled", prof.Name)
	}
	if req.Database != "" {
		prof.DBName = req.Database
	}
	prof.ReadOnly = true
	creds := h.resolveDBCredentials(prof, dbview.Credentials{})

	sess, err := dbview.Open(ctx, prof, creds)
	if err != nil {
		h.publishMCPActivity(proposals.MCPActivityEntry{
			Client: req.Client, Tool: "db_schema", Target: prof.Name, Status: "error", Summary: "connection failed", DurationMS: time.Since(start).Milliseconds(),
		})
		return proposals.DBSchemaResult{}, errors.New("could not connect to database profile; verify connection in Hearth")
	}
	defer func() { _ = sess.Close() }()

	res := proposals.DBSchemaResult{
		Profile:     prof.Name,
		Engine:      prof.Engine,
		Environment: cmp.Or(prof.Env, "local"),
		Database:    prof.DBName,
	}
	if ov, err := sess.Overview(ctx); err == nil {
		for _, db := range ov.Databases {
			if db.Name != "" {
				res.Databases = append(res.Databases, db.Name)
			}
		}
	}
	if sqlSess, ok := sess.(dbview.SQLSession); ok {
		schemaName := req.Schema
		if schemaName == "" {
			switch dbview.NormalizeEngine(prof.Engine) {
			case dbview.EnginePostgres:
				schemaName = "public"
			case dbview.EngineMSSQL:
				schemaName = "dbo"
			}
		}
		if req.Table != "" {
			if st, err := sqlSess.Structure(ctx, schemaName, req.Table); err == nil {
				for _, col := range st.Columns {
					res.Columns = append(res.Columns, proposals.DBColumnSummary{
						Name:       col.Name,
						Type:       col.Type,
						Nullable:   col.Nullable,
						PrimaryKey: col.PrimaryKey,
						Default:    col.Default,
					})
					if col.ForeignKey != nil {
						res.ForeignKeys = append(res.ForeignKeys, proposals.DBForeignKeySummary{
							Name:      col.ForeignKey.ConstraintName,
							Column:    col.Name,
							RefSchema: col.ForeignKey.RefSchema,
							RefTable:  col.ForeignKey.RefTable,
							RefColumn: col.ForeignKey.RefColumn,
						})
					}
				}
				for _, idx := range st.Indexes {
					res.Indexes = append(res.Indexes, proposals.DBIndexSummary{
						Name:    idx.Name,
						Columns: idx.Columns,
						Unique:  idx.Unique,
						Primary: idx.Primary,
					})
				}
			}
		} else {
			if tables, err := sqlSess.Tables(ctx, schemaName); err == nil {
				for _, tbl := range tables {
					if req.Schema != "" && tbl.Schema != "" && tbl.Schema != req.Schema {
						continue
					}
					res.Tables = append(res.Tables, proposals.DBTableSummary{
						Schema:      tbl.Schema,
						Name:        tbl.Name,
						Kind:        tbl.Kind,
						RowEstimate: tbl.RowEstimate,
					})
				}
			}
		}
	} else if mongoSess, ok := sess.(dbview.MongoSession); ok {
		if req.Table != "" {
			if idxs, err := mongoSess.Indexes(ctx, req.Table); err == nil {
				for _, idx := range idxs {
					res.Indexes = append(res.Indexes, proposals.DBIndexSummary{
						Name:    idx.Name,
						Columns: []string{idx.Keys},
						Unique:  idx.Unique,
						Primary: idx.Name == "_id_",
					})
				}
			}
		} else if cols, err := mongoSess.Collections(ctx); err == nil {
			for _, col := range cols {
				res.Tables = append(res.Tables, proposals.DBTableSummary{
					Schema:      prof.DBName,
					Name:        col.Name,
					Kind:        cmp.Or(col.Type, "collection"),
					RowEstimate: col.DocEstimate,
				})
			}
		}
	} else if searchSess, ok := sess.(dbview.SearchSession); ok {
		if idxs, err := searchSess.Indices(ctx); err == nil {
			for _, idx := range idxs {
				res.Tables = append(res.Tables, proposals.DBTableSummary{
					Name:        idx.Name,
					Kind:        "index",
					RowEstimate: idx.DocCount,
				})
			}
		}
	}

	summary := fmt.Sprintf("%d tables", len(res.Tables))
	if req.Table != "" {
		summary = fmt.Sprintf("%s · %d cols", req.Table, len(res.Columns))
	}
	h.publishMCPActivity(proposals.MCPActivityEntry{
		Client:     req.Client,
		Tool:       "db_schema",
		Target:     prof.Name,
		Status:     "ok",
		Summary:    summary,
		DurationMS: time.Since(start).Milliseconds(),
	})
	return res, nil
}

func (h *appHost) mcpRunDBQuery(ctx context.Context, req proposals.DBQueryRequest) (proposals.DBQueryResult, error) {
	start := time.Now()
	caps := h.currentMCPCapabilities()
	if !caps.Enabled || !caps.Databases {
		h.publishMCPActivity(proposals.MCPActivityEntry{
			Client: req.Client, Tool: "db_query", Target: req.Profile, Status: "denied", Summary: "capability disabled",
		})
		return proposals.DBQueryResult{}, errors.New("database MCP capability is disabled in Hearth -> MCP")
	}
	prof, found, allowed := h.findAllowedMCPProfile(req.Profile)
	if !found {
		h.publishMCPActivity(proposals.MCPActivityEntry{
			Client: req.Client, Tool: "db_query", Target: req.Profile, Status: "denied", Summary: "profile not found",
		})
		return proposals.DBQueryResult{}, errors.New("database profile not found or not enabled for MCP")
	}
	if !allowed {
		h.publishMCPActivity(proposals.MCPActivityEntry{
			Client: req.Client, Tool: "db_query", Target: prof.Name, Status: "denied", Summary: "Allow MCP is off",
		})
		return proposals.DBQueryResult{}, fmt.Errorf("profile %q does not have Allow MCP enabled", prof.Name)
	}
	if req.Database != "" {
		prof.DBName = req.Database
	}
	prof.ReadOnly = true
	creds := h.resolveDBCredentials(prof, dbview.Credentials{})

	opts := dbview.MCPQueryOptions{
		MaxRows: req.Limit,
		Timeout: time.Duration(req.TimeoutMS) * time.Millisecond,
	}
	engine := dbview.NormalizeEngine(prof.Engine)
	if engine == dbview.EngineRedis {
		args := make([]string, 0, 1+len(req.RedisArgs))
		if cmd := strings.TrimSpace(req.RedisCommand); cmd != "" {
			args = append(args, cmd)
		}
		args = append(args, req.RedisArgs...)
		out, truncatedBytes, err := dbview.RunMCPReadOnlyRedis(ctx, prof, creds, args, opts)
		if err != nil {
			h.publishMCPActivity(proposals.MCPActivityEntry{
				Client: req.Client, Tool: "db_query", Target: prof.Name, Status: "error", Summary: "query rejected", DurationMS: time.Since(start).Milliseconds(),
			})
			return proposals.DBQueryResult{}, err
		}
		h.publishMCPActivity(proposals.MCPActivityEntry{
			Client:     req.Client,
			Tool:       "db_query",
			Target:     prof.Name,
			Status:     "ok",
			Summary:    strings.ToUpper(req.RedisCommand),
			DurationMS: time.Since(start).Milliseconds(),
		})
		return proposals.DBQueryResult{
			Profile:        prof.Name,
			Engine:         prof.Engine,
			Environment:    cmp.Or(prof.Env, "local"),
			Database:       prof.DBName,
			RedisResult:    out.Output,
			TruncatedBytes: truncatedBytes,
			ElapsedMS:      out.Duration.Milliseconds(),
		}, nil
	}

	var qr dbview.QueryResult
	var err error
	if engine == dbview.EngineMongo {
		qr, err = dbview.RunMCPReadOnlyMongo(ctx, prof, creds, req.Database, req.Query, opts)
	} else {
		qr, err = dbview.RunMCPReadOnlyQuery(ctx, prof, creds, req.Database, req.Query, opts)
	}
	if err != nil {
		h.publishMCPActivity(proposals.MCPActivityEntry{
			Client: req.Client, Tool: "db_query", Target: prof.Name, Status: "error", Summary: "read-only error", DurationMS: time.Since(start).Milliseconds(),
		})
		return proposals.DBQueryResult{}, err
	}
	rows := make([][]string, len(qr.Rows))
	for i, row := range qr.Rows {
		outRow := make([]string, len(row))
		for j, cell := range row {
			outRow[j] = cell.DisplayText()
		}
		rows[i] = outRow
	}
	elapsed := qr.Duration.Milliseconds()
	h.publishMCPActivity(proposals.MCPActivityEntry{
		Client:     req.Client,
		Tool:       "db_query",
		Target:     prof.Name,
		Status:     "ok",
		Summary:    fmt.Sprintf("%d rows", len(rows)),
		DurationMS: elapsed,
	})
	return proposals.DBQueryResult{
		Profile:     prof.Name,
		Engine:      prof.Engine,
		Environment: cmp.Or(prof.Env, "local"),
		Database:    prof.DBName,
		Columns:     qr.Columns,
		Rows:        rows,
		RowCount:    len(rows),
		Truncated:   qr.Truncated,
		ElapsedMS:   elapsed,
	}, nil
}

func (h *appHost) mcpGetRuntimeLogs(ctx context.Context, req proposals.RuntimeLogsRequest) (proposals.RuntimeLogsResult, error) {
	start := time.Now()
	caps := h.currentMCPCapabilities()
	if !caps.Enabled || !caps.RuntimeLogs {
		h.publishMCPActivity(proposals.MCPActivityEntry{
			Client: req.Client, Tool: "get_runtime_logs", Target: cmp.Or(req.Pod, req.Container, req.Service), Status: "denied", Summary: "capability disabled",
		})
		return proposals.RuntimeLogsResult{}, errors.New("runtime logs MCP capability is disabled in Hearth -> MCP")
	}

	limit := req.Lines
	if limit <= 0 {
		limit = mcpDefaultLogRows
	}
	if limit > mcpMaxRuntimeLogRows {
		limit = mcpMaxRuntimeLogRows
	}

	since := strings.TrimSpace(req.Since)
	if since != "" && !validLogDuration(since) {
		return proposals.RuntimeLogsResult{}, errors.New("invalid since duration; use formats like 5m, 1h, 30s, or 2d")
	}
	filter := strings.TrimSpace(req.Filter)
	fetchTail := limit
	if filter != "" {
		// Fetch a wider window before filtering so matching lines are not missed.
		fetchTail = min(max(limit*5, 500), 2000)
	}

	source := strings.ToLower(strings.TrimSpace(req.Source))
	if source == "" {
		switch {
		case req.Pod != "":
			source = "kube"
		case req.Container != "":
			source = "docker"
		default:
			source = "script"
		}
	}

	var rawLines []string
	var target string

	switch source {
	case "script":
		type scriptRes struct {
			target string
			lines  []string
			ok     bool
		}
		ch := make(chan scriptRes, 1)
		h.updateMCP(func() {
			t, ls, ok := h.app.ScriptLogTail(req.Project, req.Service, fetchTail)
			ch <- scriptRes{target: t, lines: ls, ok: ok}
		})
		select {
		case res := <-ch:
			if !res.ok {
				return proposals.RuntimeLogsResult{}, errors.New("no matching Hearth-managed project script logs found")
			}
			target = res.target
			rawLines = res.lines
		case <-ctx.Done():
			return proposals.RuntimeLogsResult{}, ctx.Err()
		}

	case "docker":
		container := strings.TrimSpace(req.Container)
		if container == "" {
			container = strings.TrimSpace(req.Service)
		}
		if container == "" || strings.HasPrefix(container, "-") {
			return proposals.RuntimeLogsResult{}, errors.New("valid container name or ID is required for source=docker")
		}
		infra, err := h.readMCPInfraSnapshot(ctx)
		if err != nil {
			return proposals.RuntimeLogsResult{}, err
		}
		dt, err := resolveMCPDockerTarget(infra, req.Context)
		if err != nil {
			return proposals.RuntimeLogsResult{}, err
		}
		target = container
		if dt.Context != "" {
			target = dt.Context + "/" + container
		}
		env := h.scanner.Terminal()
		args := []string{"logs", "--tail", strconv.Itoa(fetchTail)}
		if since != "" {
			args = append(args, "--since", since)
		}
		args = append(args, "--", container)
		cmd := dt.Command(env, args...)
		cmd.Timeout = 10 * time.Second
		cmd.MaxOutput = 256 * 1024
		out, err := run.Exec{}.Run(ctx, cmd)
		if err != nil {
			return proposals.RuntimeLogsResult{}, fmt.Errorf("read docker logs for %s: %w", container, err)
		}
		if out.ExitCode != 0 {
			msg := strings.TrimSpace(string(out.Stderr))
			if msg == "" {
				msg = fmt.Sprintf("docker logs exited with code %d", out.ExitCode)
			}
			return proposals.RuntimeLogsResult{}, fmt.Errorf("read docker logs for %s: %s", container, inventory.RedactLogLine(msg))
		}
		combined := strings.TrimSpace(string(out.Stdout) + "\n" + string(out.Stderr))
		if combined != "" {
			rawLines = strings.Split(combined, "\n")
		}

	case "kube":
		pod := strings.TrimSpace(req.Pod)
		if pod == "" || strings.HasPrefix(pod, "-") {
			return proposals.RuntimeLogsResult{}, errors.New("valid pod name is required for source=kube")
		}
		ns := strings.TrimSpace(req.Namespace)
		if strings.HasPrefix(ns, "-") {
			return proposals.RuntimeLogsResult{}, errors.New("invalid namespace")
		}
		container := strings.TrimSpace(req.Container)
		if strings.HasPrefix(container, "-") {
			return proposals.RuntimeLogsResult{}, errors.New("invalid container name")
		}
		infra, err := h.readMCPInfraSnapshot(ctx)
		if err != nil {
			return proposals.RuntimeLogsResult{}, err
		}
		kctx, err := resolveAllowedKubeContext(infra, req.Context)
		if err != nil {
			h.publishMCPActivity(proposals.MCPActivityEntry{
				Client: req.Client, Tool: "get_runtime_logs", Target: cmp.Or(req.Context, pod), Status: "denied", Summary: "Allow MCP is off",
			})
			return proposals.RuntimeLogsResult{}, err
		}
		if infra.kubectlPath == "" {
			return proposals.RuntimeLogsResult{}, errors.New("kubectl binary was not found in PATH")
		}
		if ns == "" {
			ns = cmp.Or(kctx.Namespace, "default")
		}
		// Structurally only `kubectl logs` on pods; Kubernetes Secrets are never read.
		argv := []string{
			infra.kubectlPath,
			"--context=" + kctx.Name,
			"logs",
			"--tail=" + strconv.Itoa(fetchTail),
			"--namespace=" + ns,
		}
		if container != "" {
			argv = append(argv, "-c", container)
		}
		if req.Previous {
			argv = append(argv, "--previous")
		}
		if since != "" {
			argv = append(argv, "--since="+since)
		}
		argv = append(argv, "--", pod)
		target = kctx.Name + "/" + ns + "/" + pod
		if container != "" {
			target += ":" + container
		}
		env := h.scanner.Terminal()
		out, err := run.Exec{}.Run(ctx, run.Cmd{
			Args:      argv,
			Env:       env,
			Timeout:   12 * time.Second,
			MaxOutput: 256 * 1024,
		})
		if err != nil {
			return proposals.RuntimeLogsResult{}, fmt.Errorf("read pod logs for %s: %w", target, err)
		}
		if out.ExitCode != 0 {
			msg := strings.TrimSpace(string(out.Stderr))
			if msg == "" {
				msg = fmt.Sprintf("kubectl logs exited with code %d", out.ExitCode)
			}
			return proposals.RuntimeLogsResult{}, fmt.Errorf("read pod logs for %s: %s", target, inventory.RedactLogLine(msg))
		}
		combined := strings.TrimSpace(string(out.Stdout))
		if combined != "" {
			rawLines = strings.Split(combined, "\n")
		}

	default:
		return proposals.RuntimeLogsResult{}, errors.New("source must be one of: script, docker, kube")
	}

	if filter != "" {
		rawLines = filterLogLines(rawLines, filter)
	}

	truncated := false
	if len(rawLines) > limit {
		rawLines = rawLines[len(rawLines)-limit:]
		truncated = true
	}
	redacted := make([]string, 0, len(rawLines))
	totalBytes := 0
	const maxLogBytes = 64 * 1024
	for _, ln := range rawLines {
		clean := inventory.RedactLogLine(ln)
		if totalBytes+len(clean)+1 > maxLogBytes {
			truncated = true
			break
		}
		totalBytes += len(clean) + 1
		redacted = append(redacted, clean)
	}

	h.publishMCPActivity(proposals.MCPActivityEntry{
		Client:     req.Client,
		Tool:       "get_runtime_logs",
		Target:     target,
		Status:     "ok",
		Summary:    fmt.Sprintf("%d lines", len(redacted)),
		DurationMS: time.Since(start).Milliseconds(),
	})
	return proposals.RuntimeLogsResult{
		Source:    source,
		Target:    target,
		Lines:     redacted,
		Truncated: truncated,
	}, nil
}

func (h *appHost) mcpHandleProposal(ctx context.Context, q proposals.Request) (proposals.ProposalReply, error) {
	caps := h.currentMCPCapabilities()
	toolName := proposalToolName(q.EffectiveKind())
	target := proposalTarget(q)
	if !caps.Enabled || !caps.Proposals {
		h.publishMCPActivity(proposals.MCPActivityEntry{
			Client: q.Client, Tool: toolName, Target: target, Status: "denied", Summary: "capability disabled",
		})
		return proposals.ProposalReply{}, errors.New("action proposals MCP capability is disabled in Hearth -> MCP")
	}

	if q.EffectiveKind() == proposals.KindDBQuery {
		prof, found, allowed := h.findAllowedMCPProfile(q.Profile)
		if !found || !allowed {
			h.publishMCPActivity(proposals.MCPActivityEntry{
				Client: q.Client, Tool: toolName, Target: q.Profile, Status: "denied", Summary: "Allow MCP is off",
			})
			return proposals.ProposalReply{}, errors.New("database profile is not found or does not have Allow MCP enabled")
		}
		q.Profile = prof.ID
		target = prof.Name
	}
	if q.EffectiveKind() == proposals.KindKubeAction {
		infra, err := h.readMCPInfraSnapshot(ctx)
		if err != nil {
			return proposals.ProposalReply{}, err
		}
		kctx, err := resolveAllowedKubeContext(infra, q.Context)
		if err != nil {
			h.publishMCPActivity(proposals.MCPActivityEntry{
				Client: q.Client, Tool: toolName, Target: q.Context, Status: "denied", Summary: "Allow MCP is off",
			})
			return proposals.ProposalReply{}, err
		}
		q.Context = kctx.Name
	}

	proposalID := h.mcpHub.nextProposalID()
	done := make(chan error, 1)
	h.updateMCP(func() {
		if ctx.Err() != nil {
			done <- ctx.Err()
			return
		}
		var err error
		if q.EffectiveKind() == proposals.KindDBQuery {
			err = h.app.OpenProposedDBQuery(proposalID, q)
		} else {
			err = h.app.RequestFixWithID(proposalID, q)
		}
		if err == nil {
			h.notifyOrFocusProposal(proposalID, q, toolName, target)
		}
		done <- err
	})
	select {
	case err := <-done:
		if err != nil {
			h.publishMCPActivity(proposals.MCPActivityEntry{
				Client: q.Client, Tool: toolName, Target: target, Status: "error", Summary: err.Error(),
			})
			return proposals.ProposalReply{}, err
		}
	case <-ctx.Done():
		return proposals.ProposalReply{}, errors.New("hearth window did not respond; retry in the desktop")
	}

	status := proposals.StatusPending
	actStatus := "draft"
	msg := "Review the proposed plan in Hearth. Nothing has been executed; confirm there to proceed."
	if q.EffectiveKind() == proposals.KindDBQuery {
		status = proposals.StatusOpenedForReview
		msg = "SQL draft tab opened in Hearth Database Viewer with manual review required. Nothing was executed."
	}
	reply := proposals.ProposalReply{
		ProposalID: proposalID,
		Status:     status,
		Message:    msg,
	}
	h.mcpHub.trackProposal(proposalID, reply, &pendingMCPProposal{
		ID:     proposalID,
		Client: cmp.Or(q.Client, "AI agent"),
		Tool:   toolName,
		Target: target,
		Kind:   q.EffectiveKind(),
	})
	h.publishMCPActivity(proposals.MCPActivityEntry{
		Client:  q.Client,
		Tool:    toolName,
		Target:  target,
		Status:  actStatus,
		Summary: string(status),
	})
	h.syncPendingMCPToUI()
	return reply, nil
}

func (h *appHost) notifyOrFocusProposal(proposalID string, q proposals.Request, toolName, target string) {
	if (!h.win.IsVisible() || h.win.IsMinimized()) && mygo.NotificationsSupported() {
		title := locales.McpProposalNotifyTitle()
		body := locales.McpProposalNotifyBody()
		if q.EffectiveKind() == proposals.KindDBQuery {
			title = locales.McpProposalDbNotifyTitle(cmp.Or(q.Client, "AI"))
			body = locales.McpProposalDbNotifyBody(target)
		} else if target != "" {
			body = fmt.Sprintf("%s · %s", toolName, target)
		}
		notifID := "mcp-proposal:" + proposalID
		go func() {
			n := mygo.NewNotification(mygo.NotificationOptions{
				ID:    notifID,
				Title: title,
				Body:  body,
				Group: "hearth-proposals",
			})
			if nerr := n.Show(); nerr != nil {
				log.Printf("proposal notification: %v", nerr)
				h.updateMCP(h.showMainWindow)
			}
		}()
	} else {
		h.showMainWindow()
	}
}

func (h *appHost) mcpProposalStatus(_ context.Context, proposalID string) (proposals.ProposalReply, error) {
	caps := h.currentMCPCapabilities()
	if !caps.Enabled || !caps.Proposals {
		return proposals.ProposalReply{}, errors.New("action proposals MCP capability is disabled in Hearth -> MCP")
	}
	r, ok := h.mcpHub.proposalStatus(proposalID)
	if !ok {
		return proposals.ProposalReply{}, errors.New("unknown proposal_id")
	}
	return r, nil
}

func proposalToolName(kind string) string {
	switch kind {
	case proposals.KindDBQuery:
		return "propose_db_query"
	case proposals.KindWorkspaceAction:
		return "propose_workspace_action"
	case proposals.KindKubeAction:
		return "propose_kube_action"
	case proposals.KindDockerAction:
		return "propose_docker_action"
	case proposals.KindFix:
		return "propose_fix"
	default:
		return "propose_" + kind
	}
}

func proposalTarget(q proposals.Request) string {
	switch q.EffectiveKind() {
	case proposals.KindDBQuery:
		return q.Profile
	case proposals.KindWorkspaceAction, proposals.KindProjectPrepare:
		if q.Project != "" {
			return filepath.Base(q.Project)
		}
	case proposals.KindKubeAction:
		if q.Namespace != "" {
			return q.Namespace + "/" + q.ResourceName
		}
		return q.ResourceName
	case proposals.KindDockerAction:
		return q.Container
	case proposals.KindServiceAction:
		return q.Service
	case proposals.KindFix:
		if len(q.IssueID) > 8 {
			return q.IssueID[:8]
		}
		return q.IssueID
	}
	return cmp.Or(q.Tool, q.Skill, q.Port)
}
