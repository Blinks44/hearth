package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Blinks44/hearth/internal/proposals"
)

// SummaryResult is a compact overview served via hearth://summary.
type SummaryResult struct {
	Metadata
	ProjectsCount       int      `json:"projects_count"`
	IssuesWarning       int      `json:"issues_warning"`
	IssuesInfo          int      `json:"issues_info"`
	AgentsFound         int      `json:"agents_found"`
	MCPServersCount     int      `json:"mcp_servers_count"`
	DockerContext       string   `json:"docker_context,omitempty"`
	KubeContext         string   `json:"kube_context,omitempty"`
	RunningScripts      []string `json:"running_scripts,omitempty"`
	RunningWorkspaces   []string `json:"running_workspaces,omitempty"`
	ActivePortForwards  []string `json:"active_port_forwards,omitempty"`
	AllowedKubeContexts []string `json:"allowed_kube_contexts,omitempty"`
	AllowedDBProfiles   []string `json:"allowed_db_profiles,omitempty"`
}

func registerResourcesAndPrompts(
	s *mcp.Server,
	source Source,
	bridge Bridge,
	checkCap func(ctx context.Context, tool, target string, need func(proposals.MCPCapabilities) bool, client string) error,
) {
	jsonResource := func(uri string, payload any) (*mcp.ReadResourceResult, error) {
		data, err := json.MarshalIndent(payload, "", "  ")
		if err != nil {
			return nil, fmt.Errorf("encode resource: %w", err)
		}
		return &mcp.ReadResourceResult{
			Contents: []*mcp.ResourceContents{{
				URI:      uri,
				MIMEType: "application/json",
				Text:     string(data),
			}},
		}, nil
	}

	s.AddResource(&mcp.Resource{
		URI:         "hearth://summary",
		Name:        "Hearth Environment Summary",
		Description: "Compact JSON overview of registered projects, issue counts, AI agents, active Docker/Kubernetes contexts, running Hearth scripts/workspaces, active port-forwards, and opt-in MCP targets.",
		MIMEType:    "application/json",
	}, func(ctx context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		if err := checkCap(ctx, "resource:summary", "", func(c proposals.MCPCapabilities) bool { return c.Diagnostics }, ""); err != nil {
			return nil, err
		}
		st, err := source.Get(ctx, false)
		if err != nil {
			return nil, safeError(err)
		}
		res := buildSummary(st)
		if bridge != nil {
			rctx, cancel := context.WithTimeout(ctx, 800*time.Millisecond)
			live, err := bridge.GetRuntimeSummary(rctx)
			cancel()
			if err == nil {
				res.RunningScripts = live.RunningScripts
				res.RunningWorkspaces = live.RunningWorkspaces
				res.ActivePortForwards = live.ActivePortForwards
				res.AllowedKubeContexts = live.AllowedKubeContexts
				res.AllowedDBProfiles = live.AllowedDBProfiles
			}
		}
		return jsonResource(req.Params.URI, res)
	})

	s.AddResource(&mcp.Resource{
		URI:         "hearth://issues",
		Name:        "Environment Issues",
		Description: "Actionable environment issues computed from the latest Hearth snapshot.",
		MIMEType:    "application/json",
	}, func(ctx context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		if err := checkCap(ctx, "resource:issues", "", func(c proposals.MCPCapabilities) bool { return c.Diagnostics }, ""); err != nil {
			return nil, err
		}
		st, err := source.Get(ctx, false)
		if err != nil {
			return nil, safeError(err)
		}
		return jsonResource(req.Params.URI, buildIssues(st))
	})

	s.AddPrompt(&mcp.Prompt{
		Name:        "diagnose-project",
		Title:       "Diagnose Project Environment",
		Description: "Inspect a registered project's missing runtimes, issues, and runtime logs using Hearth MCP.",
		Arguments: []*mcp.PromptArgument{{
			Name:        "path",
			Title:       "Project path",
			Description: "Absolute path of a project registered in Hearth.",
			Required:    true,
		}},
	}, func(_ context.Context, req *mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
		path := strings.TrimSpace(req.Params.Arguments["path"])
		if path == "" {
			return nil, errors.New("path argument is required")
		}
		text := fmt.Sprintf(
			"Diagnose project %q using Hearth MCP:\n"+
				"1. Call get_environment_diagnostics(project=%q) to inspect issues, unmet version pins, and broken MCP/skills.\n"+
				"2. Call get_runtime_logs(source=\"script\", project=%q) if a managed dev server is failing.\n"+
				"3. Offer to call propose_fix(issue_id=...) or propose_workspace_action for any actionable fix (nothing runs without user confirmation in Hearth).",
			path, path, path,
		)
		return &mcp.GetPromptResult{
			Description: "Project environment diagnosis workflow",
			Messages: []*mcp.PromptMessage{{
				Role:    "user",
				Content: &mcp.TextContent{Text: text},
			}},
		}, nil
	})
}

func buildSummary(st State) SummaryResult {
	iss := buildIssues(st)
	warnCount, infoCount := 0, 0
	for _, is := range iss.Issues {
		if is.Severity == "warning" {
			warnCount++
		} else {
			infoCount++
		}
	}
	agentsFound := 0
	for _, a := range st.Snapshot.Agents {
		if a.Found() {
			agentsFound++
		}
	}
	mcpCount := len(st.Snapshot.MCP)
	for _, p := range st.Projects {
		mcpCount += len(p.MCP)
	}
	dockerCtx := ""
	if ts, ok := st.Snapshot.Tool("docker"); ok && ts.Docker != nil {
		dockerCtx = ts.Docker.Selected
	}
	kubeCtx := ""
	if ts, ok := st.Snapshot.Tool("cli"); ok && ts.Cli != nil {
		for _, ctx := range ts.Cli.Contexts {
			if ctx.Tool == "kubectl" && ctx.Name != "" {
				kubeCtx = ctx.Name
				break
			}
		}
	}
	return SummaryResult{
		Metadata:        metadata(st),
		ProjectsCount:   len(st.Projects),
		IssuesWarning:   warnCount,
		IssuesInfo:      infoCount,
		AgentsFound:     agentsFound,
		MCPServersCount: mcpCount,
		DockerContext:   dockerCtx,
		KubeContext:     kubeCtx,
	}
}
