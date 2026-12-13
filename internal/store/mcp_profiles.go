package store

import (
	"slices"
	"strings"
)

// MCPProfile is a named set of MCP server names (and optional target agents)
// that can be activated together through a confirmed ops.Plan.
// It stores only server and agent identifiers, never credentials or commands.
type MCPProfile struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Servers []string `json:"servers,omitempty"`
	Agents  []string `json:"agents,omitempty"` // empty means all detected agents
}

// Clone returns a deep copy of p.
func (p MCPProfile) Clone() MCPProfile {
	return MCPProfile{
		ID:      p.ID,
		Name:    p.Name,
		Servers: slices.Clone(p.Servers),
		Agents:  slices.Clone(p.Agents),
	}
}

// UpsertMCPProfile inserts or updates p by ID and returns the updated slice.
func UpsertMCPProfile(list []MCPProfile, p MCPProfile) []MCPProfile {
	p.ID = strings.TrimSpace(p.ID)
	p.Name = strings.TrimSpace(p.Name)
	if p.ID == "" || p.Name == "" {
		return slices.Clone(list)
	}
	out := make([]MCPProfile, len(list))
	for i := range list {
		out[i] = list[i].Clone()
		if out[i].ID == p.ID {
			out[i] = p.Clone()
			return out
		}
	}
	return append(out, p.Clone())
}

// DeleteMCPProfile removes the profile with id from list.
func DeleteMCPProfile(list []MCPProfile, id string) []MCPProfile {
	out := make([]MCPProfile, 0, len(list))
	for _, p := range list {
		if p.ID != id {
			out = append(out, p.Clone())
		}
	}
	return out
}

// FindMCPProfile locates a saved profile by ID.
func FindMCPProfile(list []MCPProfile, id string) (MCPProfile, bool) {
	for _, p := range list {
		if p.ID == id {
			return p.Clone(), true
		}
	}
	return MCPProfile{}, false
}

// HearthMCPSettings controls the built-in `hearth mcp` server kill-switch and
// per-capability exposure. Nil pointer fields default to true so existing
// setups keep working until the user narrows them. Kubernetes contexts are
// strictly opt-in via AllowedKubeContexts (defaulting to none allowed).
type HearthMCPSettings struct {
	Enabled             *bool    `json:"enabled,omitempty"`
	Diagnostics         *bool    `json:"diagnostics,omitempty"`
	RuntimeLogs         *bool    `json:"runtimeLogs,omitempty"`
	Docker              *bool    `json:"docker,omitempty"`
	Kubernetes          *bool    `json:"kubernetes,omitempty"`
	Databases           *bool    `json:"databases,omitempty"`
	Proposals           *bool    `json:"proposals,omitempty"`
	AllowedKubeContexts []string `json:"allowedKubeContexts,omitempty"`
}

func boolOrDefault(b *bool, def bool) bool {
	if b == nil {
		return def
	}
	return *b
}

// Clone returns a deep copy of s.
func (s HearthMCPSettings) Clone() HearthMCPSettings {
	var out HearthMCPSettings
	if s.Enabled != nil {
		out.Enabled = new(*s.Enabled)
	}
	if s.Diagnostics != nil {
		out.Diagnostics = new(*s.Diagnostics)
	}
	if s.RuntimeLogs != nil {
		out.RuntimeLogs = new(*s.RuntimeLogs)
	}
	if s.Docker != nil {
		out.Docker = new(*s.Docker)
	}
	if s.Kubernetes != nil {
		out.Kubernetes = new(*s.Kubernetes)
	}
	if s.Databases != nil {
		out.Databases = new(*s.Databases)
	}
	if s.Proposals != nil {
		out.Proposals = new(*s.Proposals)
	}
	out.AllowedKubeContexts = slices.Clone(s.AllowedKubeContexts)
	return out
}

func (s HearthMCPSettings) IsEnabled() bool { return boolOrDefault(s.Enabled, true) }
func (s HearthMCPSettings) DiagnosticsEnabled() bool {
	return s.IsEnabled() && boolOrDefault(s.Diagnostics, true)
}
func (s HearthMCPSettings) RuntimeLogsEnabled() bool {
	return s.IsEnabled() && boolOrDefault(s.RuntimeLogs, true)
}
func (s HearthMCPSettings) DockerEnabled() bool {
	return s.IsEnabled() && boolOrDefault(s.Docker, true)
}
func (s HearthMCPSettings) KubernetesEnabled() bool {
	return s.IsEnabled() && boolOrDefault(s.Kubernetes, true)
}
func (s HearthMCPSettings) DatabasesEnabled() bool {
	return s.IsEnabled() && boolOrDefault(s.Databases, true)
}
func (s HearthMCPSettings) ProposalsEnabled() bool {
	return s.IsEnabled() && boolOrDefault(s.Proposals, true)
}

func (s *HearthMCPSettings) SetEnabled(v bool)     { s.Enabled = new(v) }
func (s *HearthMCPSettings) SetDiagnostics(v bool) { s.Diagnostics = new(v) }
func (s *HearthMCPSettings) SetRuntimeLogs(v bool) { s.RuntimeLogs = new(v) }
func (s *HearthMCPSettings) SetDocker(v bool)      { s.Docker = new(v) }
func (s *HearthMCPSettings) SetKubernetes(v bool)  { s.Kubernetes = new(v) }
func (s *HearthMCPSettings) SetDatabases(v bool)   { s.Databases = new(v) }
func (s *HearthMCPSettings) SetProposals(v bool)   { s.Proposals = new(v) }

// IsKubeContextAllowed reports whether the named Kubernetes context has been
// explicitly opted into read-only MCP access.
func (s HearthMCPSettings) IsKubeContextAllowed(name string) bool {
	name = strings.TrimSpace(name)
	if name == "" {
		return false
	}
	return slices.Contains(s.AllowedKubeContexts, name)
}

// SetKubeContextAllowed adds or removes name from AllowedKubeContexts.
func (s *HearthMCPSettings) SetKubeContextAllowed(name string, allow bool) {
	name = strings.TrimSpace(name)
	if name == "" {
		return
	}
	if allow {
		if !slices.Contains(s.AllowedKubeContexts, name) {
			s.AllowedKubeContexts = append(slices.Clone(s.AllowedKubeContexts), name)
		}
		return
	}
	if i := slices.Index(s.AllowedKubeContexts, name); i >= 0 {
		s.AllowedKubeContexts = slices.Delete(slices.Clone(s.AllowedKubeContexts), i, i+1)
	}
}

// EnabledCount returns how many of the 6 capabilities are currently active.
func (s HearthMCPSettings) EnabledCount() int {
	if !s.IsEnabled() {
		return 0
	}
	n := 0
	if s.DiagnosticsEnabled() {
		n++
	}
	if s.RuntimeLogsEnabled() {
		n++
	}
	if s.DockerEnabled() {
		n++
	}
	if s.KubernetesEnabled() {
		n++
	}
	if s.DatabasesEnabled() {
		n++
	}
	if s.ProposalsEnabled() {
		n++
	}
	return n
}
