package store

import (
	"slices"
	"strings"
)

// ProjectWorkspace persists a local launch preset for one project.
// Presets are stored strictly in Hearth's local settings and never written
// into user repositories.
type ProjectWorkspace struct {
	ProjectPath string `json:"projectPath"`
	// DBService and DBSource identify an optional local database service
	// (e.g. "postgresql@16", "brew") to start before Compose/scripts.
	DBService string `json:"dbService,omitempty"`
	DBSource  string `json:"dbSource,omitempty"`
	// ComposeEnabled starts the project's Docker Compose stack when true.
	ComposeEnabled bool `json:"composeEnabled,omitempty"`
	// ComposeFile selects a specific Compose file when a project has several.
	ComposeFile string `json:"composeFile,omitempty"`
	// ComposeProfile optionally passes --profile <name> to docker compose up.
	ComposeProfile string `json:"composeProfile,omitempty"`
	// WaitPorts are local TCP ports to wait for after Compose/DB start before
	// launching project scripts.
	WaitPorts []int `json:"waitPorts,omitempty"`
	// WaitTimeoutSec sets the TCP port readiness timeout in seconds (0 = default 30s).
	WaitTimeoutSec int `json:"waitTimeoutSec,omitempty"`
	// Scripts lists project script names to start under Hearth management.
	Scripts []string `json:"scripts,omitempty"`
	// LocalDomainEnabled enables the project's local HTTPS domain route on start.
	LocalDomainEnabled bool `json:"localDomainEnabled,omitempty"`
}

// Clone returns a deep copy of w.
func (w ProjectWorkspace) Clone() ProjectWorkspace {
	out := w
	out.WaitPorts = slices.Clone(w.WaitPorts)
	out.Scripts = slices.Clone(w.Scripts)
	return out
}

// Equal reports whether w and other represent the same workspace preset.
func (w ProjectWorkspace) Equal(other ProjectWorkspace) bool {
	return ProjectPathKey(w.ProjectPath) == ProjectPathKey(other.ProjectPath) &&
		w.DBService == other.DBService &&
		w.DBSource == other.DBSource &&
		w.ComposeEnabled == other.ComposeEnabled &&
		w.ComposeFile == other.ComposeFile &&
		w.ComposeProfile == other.ComposeProfile &&
		w.WaitTimeoutSec == other.WaitTimeoutSec &&
		w.LocalDomainEnabled == other.LocalDomainEnabled &&
		slices.Equal(w.WaitPorts, other.WaitPorts) &&
		slices.Equal(w.Scripts, other.Scripts)
}

// Empty reports whether no step is enabled in the workspace preset.
func (w ProjectWorkspace) Empty() bool {
	return w.StepCount() == 0
}

// StepCount returns how many launch steps are configured in the preset.
func (w ProjectWorkspace) StepCount() int {
	n := 0
	if strings.TrimSpace(w.DBService) != "" {
		n++
	}
	if w.ComposeEnabled {
		n++
	}
	for _, sc := range w.Scripts {
		if strings.TrimSpace(sc) != "" {
			n++
		}
	}
	if w.LocalDomainEnabled {
		n++
	}
	return n
}

// FindWorkspace finds the persisted preset matching projectPath (canonicalized).
func FindWorkspace(list []ProjectWorkspace, projectPath string) (ProjectWorkspace, bool) {
	key := ProjectPathKey(projectPath)
	if key == "" {
		return ProjectWorkspace{}, false
	}
	for _, ws := range list {
		if ProjectPathKey(ws.ProjectPath) == key {
			return ws.Clone(), true
		}
	}
	return ProjectWorkspace{}, false
}

// UpsertWorkspace inserts or replaces ws in list, removing it when ws.Empty().
func UpsertWorkspace(list []ProjectWorkspace, ws ProjectWorkspace) []ProjectWorkspace {
	key := ProjectPathKey(ws.ProjectPath)
	if key == "" {
		return slices.Clone(list)
	}
	ws = ws.Clone()
	ws.ProjectPath = CanonicalProjectPath(ws.ProjectPath)
	next := make([]ProjectWorkspace, 0, len(list)+1)
	replaced := false
	for _, existing := range list {
		if ProjectPathKey(existing.ProjectPath) == key {
			if !ws.Empty() && !replaced {
				next = append(next, ws)
				replaced = true
			}
			continue
		}
		next = append(next, existing.Clone())
	}
	if !replaced && !ws.Empty() {
		next = append(next, ws)
	}
	return next
}

// WorkspacesEqual reports whether two workspace preset slices are equal.
func WorkspacesEqual(a, b []ProjectWorkspace) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !a[i].Equal(b[i]) {
			return false
		}
	}
	return true
}
