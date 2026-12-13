package mcpserver

import (
	"cmp"
	"math"
	"slices"
	"time"

	"github.com/Blinks44/hearth/internal/ai"
	"github.com/Blinks44/hearth/internal/aiquota"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/issues"
	"github.com/Blinks44/hearth/internal/projects"
)

func metadata(st State) Metadata {
	return Metadata{
		ScannedAt:           st.Snapshot.Taken,
		Cached:              st.Cached,
		TerminalUnavailable: st.TerminalUnavailable,
		Limitations: []string{
			"Read-only snapshot; no commands executed or files modified.",
			"Secrets, credentials, MCP launch args/URLs, raw errors, instructions, and prompts are omitted.",
		},
	}
}

// Issue is a sanitized diagnostic finding with an issue_id usable in propose_fix.
type Issue struct {
	ID          string   `json:"id"`
	Kind        string   `json:"kind"`
	Severity    string   `json:"severity"`
	Tool        string   `json:"tool,omitempty"`
	Project     string   `json:"project,omitempty"`
	Explanation string   `json:"explanation"`
	Agent       string   `json:"agent,omitempty"`
	Servers     []string `json:"servers,omitempty"`
	Skills      []string `json:"skills,omitempty"`
	Paths       []string `json:"paths,omitempty"`
}

// IssuesResult is served by hearth://issues.
type IssuesResult struct {
	Metadata
	Issues []Issue `json:"issues"`
}

// Requirement summarizes one project version pin without returning file contents.
type Requirement struct {
	Tool       string `json:"tool"`
	Want       string `json:"want"`
	File       string `json:"file"`
	Met        bool   `json:"met"`
	Terminal   *Copy  `json:"terminal,omitempty"`
	Matching   *Copy  `json:"matching,omitempty"`
	Unresolved bool   `json:"unresolved,omitempty"`
}

// ProjectStatus summarizes a registered project's version pins and errors.
type ProjectStatus struct {
	Path         string        `json:"path"`
	Requirements []Requirement `json:"requirements"`
	ReadErrors   int           `json:"read_errors,omitempty"`
}

// BrokenMCPInfo flags MCP servers with missing commands or plaintext secrets
// without exposing commands, arguments, URLs, or secret values.
type BrokenMCPInfo struct {
	Name           string `json:"name"`
	Agent          string `json:"agent"`
	Project        string `json:"project,omitempty"`
	Transport      string `json:"transport"`
	Disabled       bool   `json:"disabled,omitempty"`
	CommandMissing bool   `json:"command_missing,omitempty"`
	PlainSecret    bool   `json:"plaintext_secret_detected,omitempty"`
}

// BrokenSkillInfo flags broken or duplicate skills without returning SKILL.md contents.
type BrokenSkillInfo struct {
	Name    string   `json:"name"`
	Project string   `json:"project,omitempty"`
	Agents  []string `json:"agents"`
	Broken  bool     `json:"broken,omitempty"`
	Synced  bool     `json:"synced,omitempty"`
}

// DiagnosticsResult is returned by get_environment_diagnostics.
type DiagnosticsResult struct {
	Metadata
	Issues          []Issue           `json:"issues"`
	Projects        []ProjectStatus   `json:"projects"`
	MCPAttention    []BrokenMCPInfo   `json:"mcp_attention"`
	SkillsAttention []BrokenSkillInfo `json:"skills_attention"`
	MCPReadErrors   int               `json:"mcp_read_errors,omitempty"`
}

func buildIssues(st State) IssuesResult {
	out := IssuesResult{Metadata: metadata(st), Issues: []Issue{}}
	for _, is := range issues.Find(&st.Snapshot, st.Projects, nil, time.Now()) {
		sev := "info"
		if is.Severity == issues.Warning {
			sev = "warning"
		}
		v := Issue{
			ID:          issues.ID(is),
			Kind:        string(is.Kind),
			Severity:    sev,
			Tool:        is.Tool,
			Project:     is.Project,
			Explanation: explain(is.Kind),
			Paths:       is.Dirs,
		}
		if is.Agent != nil {
			v.Agent = is.Agent.ID
		}
		if is.Rule != nil {
			v.Agent = is.Rule.Agent
		}
		for _, server := range is.MCP {
			v.Servers = append(v.Servers, server.Name)
		}
		for _, skill := range is.Skills {
			v.Skills = append(v.Skills, skill.Name)
		}
		out.Issues = append(out.Issues, v)
	}
	return out
}

func buildDiagnostics(st State, projectFilter string) DiagnosticsResult {
	iss := buildIssues(st)
	out := DiagnosticsResult{
		Metadata:        iss.Metadata,
		Issues:          iss.Issues,
		Projects:        []ProjectStatus{},
		MCPAttention:    []BrokenMCPInfo{},
		SkillsAttention: []BrokenSkillInfo{},
		MCPReadErrors:   len(st.Snapshot.MCPErrs),
	}
	if projectFilter != "" {
		filtered := make([]Issue, 0, len(out.Issues))
		for _, is := range out.Issues {
			if is.Project == "" || is.Project == projectFilter {
				filtered = append(filtered, is)
			}
		}
		out.Issues = filtered
	}
	for _, p := range st.Projects {
		if projectFilter != "" && p.Dir != projectFilter {
			continue
		}
		ps := ProjectStatus{Path: p.Dir, Requirements: []Requirement{}, ReadErrors: len(p.Errs)}
		for _, status := range projects.Resolve(p, &st.Snapshot, nil) {
			for _, ch := range status.Checks {
				r := Requirement{
					Tool:       status.Tool,
					Want:       ch.Want,
					File:       ch.File,
					Met:        ch.Met,
					Unresolved: ch.Err != "",
				}
				if status.Terminal != nil {
					c := copyOf(*status.Terminal)
					r.Terminal = &c
				}
				if ch.Installed != nil {
					c := copyOf(*ch.Installed)
					r.Matching = &c
				}
				ps.Requirements = append(ps.Requirements, r)
			}
		}
		out.Projects = append(out.Projects, ps)
	}
	addMCP := func(servers []inventory.MCPServer) {
		for _, s := range servers {
			if !s.Missing && !s.PlainSecret() {
				continue
			}
			if projectFilter != "" && s.Project != "" && s.Project != projectFilter {
				continue
			}
			out.MCPAttention = append(out.MCPAttention, BrokenMCPInfo{
				Name:           s.Name,
				Agent:          s.Agent,
				Project:        s.Project,
				Transport:      s.Transport,
				Disabled:       s.Disabled,
				CommandMissing: s.Missing,
				PlainSecret:    s.PlainSecret(),
			})
		}
	}
	addMCP(st.Snapshot.MCP)
	for _, p := range st.Projects {
		addMCP(p.MCP)
	}
	addSkills := func(skills []inventory.Skill, project string) {
		for _, sk := range skills {
			if !sk.Broken {
				continue
			}
			if projectFilter != "" && project != "" && project != projectFilter {
				continue
			}
			var agents []string
			for _, sp := range sk.Paths {
				for _, ag := range sp.Agents {
					if ag != "" && !slices.Contains(agents, ag) {
						agents = append(agents, ag)
					}
				}
			}
			out.SkillsAttention = append(out.SkillsAttention, BrokenSkillInfo{
				Name:    sk.Name,
				Project: project,
				Agents:  agents,
				Broken:  sk.Broken,
				Synced:  sk.Synced,
			})
		}
	}
	addSkills(st.Snapshot.Skills, "")
	for _, p := range st.Projects {
		addSkills(p.Skills, p.Dir)
	}
	return out
}

// AgentSummary describes one installed or configured AI coding agent.
type AgentSummary struct {
	ID             string `json:"id"`
	Version        string `json:"version,omitempty"`
	DesktopVersion string `json:"desktop_version,omitempty"`
	Configured     bool   `json:"configured,omitempty"`
	MCPCount       int    `json:"mcp_count,omitempty"`
}

// AIQuotaWindowInfo is a safe projection of one subscription rate-limit window.
type AIQuotaWindowInfo struct {
	Kind         string   `json:"kind"`
	Group        string   `json:"group,omitempty"`
	Model        string   `json:"model,omitempty"`
	LeftPercent  float64  `json:"left_percent"`
	UsedPercent  float64  `json:"used_percent"`
	ResetsAt     string   `json:"resets_at,omitempty"`
	RunningLow   bool     `json:"running_low,omitempty"`
	Exhausted    bool     `json:"exhausted,omitempty"`
	Pace         string   `json:"pace,omitempty"`
	DollarsUsed  *float64 `json:"dollars_used,omitempty"`
	DollarsLimit *float64 `json:"dollars_limit,omitempty"`
}

// AIQuotaProviderInfo omits tokens, cookies, API keys, emails, and file paths.
type AIQuotaProviderInfo struct {
	Provider string              `json:"provider"`
	Name     string              `json:"name"`
	Plan     string              `json:"plan,omitempty"`
	Status   string              `json:"status"`
	Stale    bool                `json:"stale,omitempty"`
	Windows  []AIQuotaWindowInfo `json:"windows"`
}

// AIQuotasSummary summarizes connected provider subscription quotas.
type AIQuotasSummary struct {
	CheckedAt      string                `json:"checked_at,omitempty"`
	ConnectedCount int                   `json:"connected_count"`
	LowCount       int                   `json:"low_count"`
	Providers      []AIQuotaProviderInfo `json:"providers"`
}

// UsageAgentSummary aggregates token/cost usage for one agent.
type UsageAgentSummary struct {
	Agent            string  `json:"agent"`
	Sessions         int     `json:"sessions"`
	Tokens           int64   `json:"tokens"`
	EstimatedCostUSD float64 `json:"estimated_cost_usd"`
}

// UsageModelSummary aggregates token/cost usage for one model.
type UsageModelSummary struct {
	Model            string  `json:"model"`
	Tokens           int64   `json:"tokens"`
	EstimatedCostUSD float64 `json:"estimated_cost_usd"`
}

// UsageSummary reports local token and cost totals without prompt content.
type UsageSummary struct {
	Days             int                 `json:"days"`
	PricesAsOf       string              `json:"prices_as_of"`
	SessionCount     int                 `json:"session_count"`
	TotalTokens      int64               `json:"total_tokens"`
	EstimatedCostUSD float64             `json:"estimated_cost_usd"`
	ByAgent          []UsageAgentSummary `json:"by_agent"`
	ByModel          []UsageModelSummary `json:"by_model"`
}

// LocalModelSummary describes a local Ollama or LM Studio model.
type LocalModelSummary struct {
	App       string `json:"app"`
	Name      string `json:"name"`
	Quant     string `json:"quant,omitempty"`
	SizeBytes int64  `json:"size_bytes,omitempty"`
	Loaded    bool   `json:"loaded,omitempty"`
}

// AIOverviewResult is returned by get_ai_overview.
type AIOverviewResult struct {
	Metadata
	Agents      []AgentSummary      `json:"agents"`
	Quotas      AIQuotasSummary     `json:"quotas"`
	Usage       UsageSummary        `json:"usage"`
	LocalModels []LocalModelSummary `json:"local_models"`
}

func buildAIOverview(st State, days int, now time.Time) AIOverviewResult {
	if days <= 0 {
		days = 30
	}
	if days > 90 {
		days = 90
	}
	mcpCount := map[string]int{}
	for _, s := range st.Snapshot.MCP {
		mcpCount[s.Agent]++
	}
	for _, p := range st.Projects {
		for _, s := range p.MCP {
			mcpCount[s.Agent]++
		}
	}

	out := AIOverviewResult{
		Metadata:    metadata(st),
		Agents:      []AgentSummary{},
		Quotas:      buildQuotasSummary(st, now),
		Usage:       buildUsageSummary(st, days, now),
		LocalModels: []LocalModelSummary{},
	}
	for _, a := range st.Snapshot.Agents {
		ver := ""
		if idx := inventory.TerminalCopy(a.Installations); idx >= 0 {
			ver = a.Installations[idx].Version
		} else if len(a.Installations) > 0 {
			ver = a.Installations[0].Version
		}
		configured := len(a.Files) > 0 || mcpCount[a.ID] > 0
		if !a.Found() && !configured {
			continue
		}
		out.Agents = append(out.Agents, AgentSummary{
			ID:             a.ID,
			Version:        ver,
			DesktopVersion: a.AppVersion,
			Configured:     configured,
			MCPCount:       mcpCount[a.ID],
		})
	}
	if ts, ok := st.Snapshot.Tool("models"); ok && ts.Models != nil {
		addApp := func(appName string, app *inventory.ModelApp) {
			if app == nil {
				return
			}
			for _, m := range app.Models {
				out.LocalModels = append(out.LocalModels, LocalModelSummary{
					App:       appName,
					Name:      m.Name,
					Quant:     m.Quant,
					SizeBytes: m.Size,
					Loaded:    m.Loaded,
				})
			}
		}
		addApp("ollama", ts.Models.Ollama)
		addApp("lmstudio", ts.Models.LMStudio)
	}
	return out
}

func buildQuotasSummary(st State, now time.Time) AIQuotasSummary {
	out := AIQuotasSummary{Providers: []AIQuotaProviderInfo{}}
	if st.Quotas == nil {
		return out
	}
	q := *st.Quotas
	if !q.CheckedAt.IsZero() {
		out.CheckedAt = q.CheckedAt.UTC().Format(time.RFC3339)
	}
	out.ConnectedCount = q.ConnectedCount()
	out.LowCount = q.LowCount(now)
	for _, p := range q.Providers {
		if p.Status == "" || p.Status == aiquota.StatusNotFound {
			continue
		}
		info := AIQuotaProviderInfo{
			Provider: string(p.Provider),
			Name:     p.Name,
			Plan:     p.Plan,
			Status:   string(p.Status),
			Stale:    p.IsStale(now),
			Windows:  []AIQuotaWindowInfo{},
		}
		for _, w := range p.Windows {
			wi := AIQuotaWindowInfo{
				Kind:         string(w.Kind),
				Group:        w.Group,
				Model:        w.Model,
				LeftPercent:  math.Round(w.EffectiveLeft(now)*10) / 10,
				UsedPercent:  math.Round(w.Used*10) / 10,
				RunningLow:   w.IsRunningLow(now),
				Exhausted:    w.IsExhausted(now),
				Pace:         string(w.PaceStatus(now)),
				DollarsUsed:  w.DollarsUsed,
				DollarsLimit: w.DollarsLimit,
			}
			if !w.ResetsAt.IsZero() {
				wi.ResetsAt = w.ResetsAt.UTC().Format(time.RFC3339)
			}
			info.Windows = append(info.Windows, wi)
		}
		out.Providers = append(out.Providers, info)
	}
	return out
}

func buildUsageSummary(st State, days int, now time.Time) UsageSummary {
	cutoff := now.AddDate(0, 0, -(days - 1)).Format("2006-01-02")
	type agg struct {
		sessions int
		tokens   int64
		cost     float64
	}
	byAgent := map[string]*agg{}
	byModel := map[string]*agg{}
	out := UsageSummary{
		Days:       days,
		PricesAsOf: ai.PricesAsOf,
		ByAgent:    []UsageAgentSummary{},
		ByModel:    []UsageModelSummary{},
	}
	for _, sess := range st.Snapshot.Sessions {
		var sessTokens int64
		var sessCost float64
		for _, u := range sess.Usage {
			if u.Day != "" && u.Day < cutoff {
				continue
			}
			tok := u.Tokens()
			if tok <= 0 {
				continue
			}
			cost, _ := ai.Cost(u)
			sessTokens += tok
			sessCost += cost
			m := cmp.Or(u.Model, "unknown")
			if byModel[m] == nil {
				byModel[m] = &agg{}
			}
			byModel[m].tokens += tok
			byModel[m].cost += cost
		}
		if sessTokens == 0 {
			continue
		}
		out.SessionCount++
		out.TotalTokens += sessTokens
		out.EstimatedCostUSD += sessCost
		ag := cmp.Or(sess.Agent, "unknown")
		if byAgent[ag] == nil {
			byAgent[ag] = &agg{}
		}
		byAgent[ag].sessions++
		byAgent[ag].tokens += sessTokens
		byAgent[ag].cost += sessCost
	}
	out.EstimatedCostUSD = roundUSD(out.EstimatedCostUSD)
	for ag, v := range byAgent {
		out.ByAgent = append(out.ByAgent, UsageAgentSummary{
			Agent:            ag,
			Sessions:         v.sessions,
			Tokens:           v.tokens,
			EstimatedCostUSD: roundUSD(v.cost),
		})
	}
	slices.SortFunc(out.ByAgent, func(a, b UsageAgentSummary) int {
		if c := cmp.Compare(b.EstimatedCostUSD, a.EstimatedCostUSD); c != 0 {
			return c
		}
		return cmp.Compare(a.Agent, b.Agent)
	})
	for m, v := range byModel {
		out.ByModel = append(out.ByModel, UsageModelSummary{
			Model:            m,
			Tokens:           v.tokens,
			EstimatedCostUSD: roundUSD(v.cost),
		})
	}
	slices.SortFunc(out.ByModel, func(a, b UsageModelSummary) int {
		if c := cmp.Compare(b.EstimatedCostUSD, a.EstimatedCostUSD); c != 0 {
			return c
		}
		return cmp.Compare(a.Model, b.Model)
	})
	return out
}

func roundUSD(v float64) float64 {
	return math.Round(v*10000) / 10000
}
