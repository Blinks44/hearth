package mcpserver

import (
	"context"
	"strings"
	"time"

	"github.com/Blinks44/hearth/internal/proposals"
	"github.com/Blinks44/hearth/internal/store"
)

// Bridge communicates with the running Hearth desktop application exclusively
// over the authenticated 127.0.0.1 loopback bridge. The stdio MCP subprocess
// never accesses OS keychains or opens database connections directly.
type Bridge interface {
	Capabilities(ctx context.Context) (proposals.MCPCapabilities, error)
	Propose(ctx context.Context, req proposals.Request) (proposals.ProposalReply, error)
	ProposalStatus(ctx context.Context, proposalID string) (proposals.ProposalReply, error)
	ListDBProfiles(ctx context.Context, client string) ([]proposals.DBProfileSummary, error)
	GetDBSchema(ctx context.Context, req proposals.DBSchemaRequest) (proposals.DBSchemaResult, error)
	RunDBQuery(ctx context.Context, req proposals.DBQueryRequest) (proposals.DBQueryResult, error)
	GetRuntimeLogs(ctx context.Context, req proposals.RuntimeLogsRequest) (proposals.RuntimeLogsResult, error)
	GetRecentHTTPTraffic(ctx context.Context, req proposals.HTTPTrafficRequest) (proposals.HTTPTrafficResult, error)
	ListKubeContexts(ctx context.Context, client string) ([]proposals.KubeContextSummary, error)
	InspectKube(ctx context.Context, req proposals.KubeInspectRequest) (proposals.KubeInspectResult, error)
	InspectDocker(ctx context.Context, req proposals.DockerInspectRequest) (proposals.DockerInspectResult, error)
	GetRuntimeSummary(ctx context.Context) (proposals.LiveRuntimeSummary, error)
	RecordActivity(ctx context.Context, entry proposals.MCPActivityEntry) error
}

// LoopbackBridge implements Bridge against the running desktop's mcp-bridge.json.
type LoopbackBridge struct {
	SettingsDir string
}

func (b LoopbackBridge) Capabilities(ctx context.Context) (proposals.MCPCapabilities, error) {
	return proposals.GetCapabilities(ctx, b.SettingsDir)
}

func (b LoopbackBridge) Propose(ctx context.Context, req proposals.Request) (proposals.ProposalReply, error) {
	return proposals.SendProposal(ctx, b.SettingsDir, req)
}

func (b LoopbackBridge) ProposalStatus(ctx context.Context, proposalID string) (proposals.ProposalReply, error) {
	return proposals.GetProposalStatus(ctx, b.SettingsDir, proposalID)
}

func (b LoopbackBridge) ListDBProfiles(ctx context.Context, client string) ([]proposals.DBProfileSummary, error) {
	return proposals.ListDBProfiles(ctx, b.SettingsDir, client)
}

func (b LoopbackBridge) GetDBSchema(ctx context.Context, req proposals.DBSchemaRequest) (proposals.DBSchemaResult, error) {
	return proposals.GetDBSchema(ctx, b.SettingsDir, req)
}

func (b LoopbackBridge) RunDBQuery(ctx context.Context, req proposals.DBQueryRequest) (proposals.DBQueryResult, error) {
	return proposals.RunDBQuery(ctx, b.SettingsDir, req)
}

func (b LoopbackBridge) GetRuntimeLogs(ctx context.Context, req proposals.RuntimeLogsRequest) (proposals.RuntimeLogsResult, error) {
	return proposals.GetRuntimeLogs(ctx, b.SettingsDir, req)
}

func (b LoopbackBridge) GetRecentHTTPTraffic(ctx context.Context, req proposals.HTTPTrafficRequest) (proposals.HTTPTrafficResult, error) {
	return proposals.GetRecentHTTPTraffic(ctx, b.SettingsDir, req)
}

func (b LoopbackBridge) ListKubeContexts(ctx context.Context, client string) ([]proposals.KubeContextSummary, error) {
	return proposals.ListKubeContexts(ctx, b.SettingsDir, client)
}

func (b LoopbackBridge) InspectKube(ctx context.Context, req proposals.KubeInspectRequest) (proposals.KubeInspectResult, error) {
	return proposals.InspectKube(ctx, b.SettingsDir, req)
}

func (b LoopbackBridge) InspectDocker(ctx context.Context, req proposals.DockerInspectRequest) (proposals.DockerInspectResult, error) {
	return proposals.InspectDocker(ctx, b.SettingsDir, req)
}

func (b LoopbackBridge) GetRuntimeSummary(ctx context.Context) (proposals.LiveRuntimeSummary, error) {
	return proposals.GetRuntimeSummary(ctx, b.SettingsDir)
}

func (b LoopbackBridge) RecordActivity(ctx context.Context, entry proposals.MCPActivityEntry) error {
	return proposals.RecordActivity(ctx, b.SettingsDir, entry)
}

// CapabilitiesFromSettings converts persisted HearthMCPSettings into bridge capabilities.
func CapabilitiesFromSettings(cfg store.HearthMCPSettings) proposals.MCPCapabilities {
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

// DefaultCapabilities enables all six capabilities (used in tests and when no
// desktop settings file exists yet).
func DefaultCapabilities() proposals.MCPCapabilities {
	return proposals.MCPCapabilities{
		Enabled:     true,
		Diagnostics: true,
		RuntimeLogs: true,
		Docker:      true,
		Kubernetes:  true,
		Databases:   true,
		Proposals:   true,
	}
}

func resolveStartupCapabilities(ctx context.Context, settingsDir string, bridge Bridge) proposals.MCPCapabilities {
	if bridge != nil {
		cctx, cancel := context.WithTimeout(ctx, 800*time.Millisecond)
		caps, err := bridge.Capabilities(cctx)
		cancel()
		if err == nil {
			return caps
		}
	}
	if strings.TrimSpace(settingsDir) != "" {
		if settings, err := store.LoadSettings(settingsDir); err == nil {
			return CapabilitiesFromSettings(settings.HearthMCP)
		}
	}
	return DefaultCapabilities()
}
