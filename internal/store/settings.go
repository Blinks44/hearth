package store

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
)

const (
	settingsFile = "settings.json"
	// settingsFormat is the version of settings.json this build writes.
	// A change that older builds would misread takes the next number.
	settingsFormat = 1
)

// Settings is what the user chose in Hearth, kept in PathUserData. The
// language is not here: mygo keeps the one App.SetLocale chose.
type Settings struct {
	Format int `json:"format"`
	// Theme is "light", "dark" or "system".
	Theme string `json:"theme"`
	// VersionLists allows release lists and package-manager availability
	// queries, which may refresh manager metadata.
	VersionLists bool      `json:"versionLists"`
	Projects     []Project `json:"projects"`
	// WelcomeDone records that the user has seen or dismissed the 1.5+ onboarding tour.
	WelcomeDone bool `json:"welcomeDone,omitempty"`
	// StartHidden keeps the overview's introductory actions dismissed.
	StartHidden bool `json:"startHidden,omitempty"`
	// DockerPromoHidden keeps the built-in Hearth Docker promo card dismissed.
	DockerPromoHidden bool `json:"dockerPromoHidden,omitempty"`
	// TrayDisabled hides Hearth's menu bar / system tray icon when true.
	TrayDisabled bool `json:"trayDisabled,omitempty"`
	// DockHidden hides Hearth's macOS Dock icon when true (only while TrayDisabled is false).
	DockHidden bool `json:"dockHidden,omitempty"`
	// Hidden are the issues worth knowing the user hid, by their keys.
	Hidden []string `json:"hidden,omitempty"`
	// HiddenCLIs are CLI command IDs hidden from the main CLI & clouds table.
	HiddenCLIs []string `json:"hiddenCLIs,omitempty"`
	// KubePinned are the Kubernetes kinds pinned above the cluster's
	// tables, by their short names; nil pins the default ones.
	KubePinned []string `json:"kubePinned"`
	// KubePinnedContexts are Kubernetes context names pinned to the top
	// of the cluster quick-switch popover.
	KubePinnedContexts []string `json:"kubePinnedContexts,omitempty"`
	// Terminal and Editor are the apps that open shells and files, by
	// their names; "" uses the system's.
	Terminal string `json:"terminal,omitempty"`
	Editor   string `json:"editor,omitempty"`
	// CleanupStaleDays overrides projects.StaleAfter (in days) for stale
	// project installs and agent history when > 0.
	CleanupStaleDays int `json:"cleanupStaleDays,omitempty"`
	// CleanupMinMB overrides the minimum cache/artifact size (in MB) offered
	// by Cleanup when > 0.
	CleanupMinMB int `json:"cleanupMinMB,omitempty"`
	// CleanupExclude are extra folders under $HOME (or absolute paths) skipped
	// when walking for project dependency folders.
	CleanupExclude []string `json:"cleanupExclude,omitempty"`
	// IncludeProtectedFolders opts into scanning macOS TCC-guarded folders
	// (Desktop, Documents, Downloads) during automatic Cleanup discovery.
	IncludeProtectedFolders bool `json:"includeProtectedFolders,omitempty"`
	// SkillRepos are user-saved custom or corporate Git skill repositories shown
	// alongside the built-in catalog sources.
	SkillRepos []SkillRepo `json:"skillRepos,omitempty"`
	// TraySections sets the order of sections inside the tray popover
	// ("services", "quotas", "contexts"). Empty uses the default order.
	TraySections []string `json:"traySections,omitempty"`
	// TrayHiddenSections lists tray popover section IDs hidden by the user.
	TrayHiddenSections []string `json:"trayHiddenSections,omitempty"`
	// SidebarCollapsed lists sidebar section IDs collapsed by the user.
	SidebarCollapsed []string `json:"sidebarCollapsed,omitempty"`
	// QuotaOrder lists AI quota provider IDs in the user's preferred order.
	QuotaOrder []string `json:"quotaOrder,omitempty"`
	// QuotaTrayHidden lists AI quota provider IDs hidden from the tray popover.
	QuotaTrayHidden []string `json:"quotaTrayHidden,omitempty"`
	// QuotaHidden lists AI quota provider IDs hidden from the Quotas screen,
	// tray popover, and low-quota notifications.
	QuotaHidden []string `json:"quotaHidden,omitempty"`
	// QuotaNotifyLow controls OS notifications when an active AI quota window
	// drops below 10% remaining (nil defaults to true).
	QuotaNotifyLow *bool `json:"quotaNotifyLow,omitempty"`
	// UsageBudgetDailyUSD and UsageBudgetMonthlyUSD set optional USD spending
	// alerts on the Usage screen (0 disables the threshold).
	UsageBudgetDailyUSD   float64 `json:"usageBudgetDailyUSD,omitempty"`
	UsageBudgetMonthlyUSD float64 `json:"usageBudgetMonthlyUSD,omitempty"`
	// UsageBudgetNotify controls OS notifications when daily or monthly AI
	// usage crosses a configured budget (nil defaults to true).
	UsageBudgetNotify *bool `json:"usageBudgetNotify,omitempty"`
	// OverviewPinnedTools lists tool IDs pinned to the top of the Overview tools grid.
	OverviewPinnedTools []string `json:"overviewPinnedTools,omitempty"`
	// UpdatesPinned lists update item keys pinned by the user to stay on their current version.
	UpdatesPinned []string `json:"updatesPinned,omitempty"`
	// UpdatesIgnored lists update item keys (id@target) ignored for a specific version release.
	UpdatesIgnored []string `json:"updatesIgnored,omitempty"`
	// AutoScanMinutes sets the periodic background rescan interval in minutes (0 disables periodic rescans).
	AutoScanMinutes int `json:"autoScanMinutes,omitempty"`
	// CommandTimeoutSec overrides the default fast command timeout in seconds (0 uses run.DefaultTimeout).
	CommandTimeoutSec int `json:"commandTimeoutSec,omitempty"`
	// PackageTimeoutSec overrides the package-manager probe timeout in seconds (0 uses run.DefaultPackageTimeout).
	PackageTimeoutSec int `json:"packageTimeoutSec,omitempty"`
	// GlobalShortcut holds the system-wide accelerator (e.g. "Alt+CmdOrCtrl+H") that toggles the Hearth window.
	GlobalShortcut string `json:"globalShortcut,omitempty"`
	// RecentSearches stores the most recent Command Palette (Cmd+K) item IDs across restarts.
	RecentSearches []string `json:"recentSearches,omitempty"`
	// LocalDomainZone selects the local domain suffix: "" / "localhost" (default) or "test".
	LocalDomainZone string `json:"localDomainZone,omitempty"`
	// LocalProxyStandard uses standard ports 80/443 instead of unprivileged 18080/18443.
	LocalProxyStandard bool `json:"localProxyStandard,omitempty"`
	// LocalDomainRoutes stores per-project local domain mappings.
	LocalDomainRoutes []LocalDomainRoute `json:"localDomainRoutes,omitempty"`
	// ProjectWorkspaces stores per-project launch presets (DB, Compose, scripts, domain).
	ProjectWorkspaces []ProjectWorkspace `json:"projectWorkspaces,omitempty"`
	// DatabaseProfiles stores saved database connection profiles (metadata only; passwords live in secretstore).
	DatabaseProfiles []DatabaseProfile `json:"databaseProfiles,omitempty"`
	// DBPinnedTables maps a database scope key (profile/db or local endpoint/db) to pinned table keys.
	DBPinnedTables map[string][]string `json:"dbPinnedTables,omitempty"`
	// DBSQLHistory maps a database scope key to recent executed SQL queries (newest first).
	DBSQLHistory map[string][]string `json:"dbSQLHistory,omitempty"`
	// MCPProfiles stores named sets of enabled MCP servers (no secrets).
	MCPProfiles []MCPProfile `json:"mcpProfiles,omitempty"`
	// ActiveMCPProfile holds the ID of the last applied MCP profile, if any.
	ActiveMCPProfile string `json:"activeMCPProfile,omitempty"`
	// HearthMCP controls the built-in hearth mcp server kill-switch and capabilities.
	HearthMCP HearthMCPSettings `json:"hearthMCP,omitzero"`
	// APIEnvironments stores API client environments (metadata and non-secret variables only;
	// secret values live exclusively in internal/secretstore).
	APIEnvironments []APIEnvironment `json:"apiEnvironments,omitempty"`
	// APICollections stores user-created API client collections in Hearth.
	APICollections []APICollection `json:"apiCollections,omitempty"`
	// APIActiveEnvID remembers the last selected API client environment.
	APIActiveEnvID string `json:"apiActiveEnvID,omitempty"`
	// APIProxySettings holds the opt-in forward proxy port and host allowlist (never auto-started).
	APIProxySettings APIProxySettings `json:"apiProxySettings,omitzero"`
	// ForgeHosts stores connected GitHub and GitLab hosts (metadata only; PATs live in secretstore or CLI).
	ForgeHosts []ForgeHost `json:"forgeHosts,omitempty"`
	// ServerProfiles stores saved remote SSH server profiles (metadata only; passwords and passphrases live in secretstore).
	ServerProfiles []ServerProfile `json:"serverProfiles,omitempty"`
}

// LocalDomainRoute persists a local domain mapping for one project.
type LocalDomainRoute struct {
	ProjectPath string `json:"projectPath"`
	Slug        string `json:"slug"`
	Enabled     bool   `json:"enabled"`
	// TargetKind is ""/"auto", "script", "compose", or "port".
	TargetKind string `json:"targetKind,omitempty"`
	// TargetName identifies the script or Compose service name when applicable.
	TargetName string `json:"targetName,omitempty"`
	// TargetPort is the fixed local TCP port when TargetKind is "port".
	TargetPort int `json:"targetPort,omitempty"`
}

// Clone returns a deep copy of s safe to serialize from a background goroutine.
func (s Settings) Clone() Settings {
	out := s
	if s.Projects != nil {
		out.Projects = make([]Project, len(s.Projects))
		for i, p := range s.Projects {
			if p.Kube != nil {
				k := *p.Kube
				p.Kube = &k
			}
			out.Projects[i] = p
		}
	}
	out.Hidden = slices.Clone(s.Hidden)
	out.HiddenCLIs = slices.Clone(s.HiddenCLIs)
	out.KubePinned = slices.Clone(s.KubePinned)
	out.KubePinnedContexts = slices.Clone(s.KubePinnedContexts)
	out.CleanupExclude = slices.Clone(s.CleanupExclude)
	out.SkillRepos = slices.Clone(s.SkillRepos)
	out.TraySections = slices.Clone(s.TraySections)
	out.TrayHiddenSections = slices.Clone(s.TrayHiddenSections)
	out.SidebarCollapsed = slices.Clone(s.SidebarCollapsed)
	out.QuotaOrder = slices.Clone(s.QuotaOrder)
	out.QuotaTrayHidden = slices.Clone(s.QuotaTrayHidden)
	out.QuotaHidden = slices.Clone(s.QuotaHidden)
	if s.QuotaNotifyLow != nil {
		v := *s.QuotaNotifyLow
		out.QuotaNotifyLow = &v
	}
	if s.UsageBudgetNotify != nil {
		v := *s.UsageBudgetNotify
		out.UsageBudgetNotify = &v
	}
	out.OverviewPinnedTools = slices.Clone(s.OverviewPinnedTools)
	out.UpdatesPinned = slices.Clone(s.UpdatesPinned)
	out.UpdatesIgnored = slices.Clone(s.UpdatesIgnored)
	out.RecentSearches = slices.Clone(s.RecentSearches)
	out.LocalDomainRoutes = slices.Clone(s.LocalDomainRoutes)
	if s.ProjectWorkspaces != nil {
		out.ProjectWorkspaces = make([]ProjectWorkspace, len(s.ProjectWorkspaces))
		for i, ws := range s.ProjectWorkspaces {
			out.ProjectWorkspaces[i] = ws.Clone()
		}
	}
	out.DatabaseProfiles = slices.Clone(s.DatabaseProfiles)
	if len(s.DBPinnedTables) > 0 {
		out.DBPinnedTables = make(map[string][]string, len(s.DBPinnedTables))
		for k, v := range s.DBPinnedTables {
			out.DBPinnedTables[k] = slices.Clone(v)
		}
	}
	if len(s.DBSQLHistory) > 0 {
		out.DBSQLHistory = make(map[string][]string, len(s.DBSQLHistory))
		for k, v := range s.DBSQLHistory {
			out.DBSQLHistory[k] = slices.Clone(v)
		}
	}
	if s.MCPProfiles != nil {
		out.MCPProfiles = make([]MCPProfile, len(s.MCPProfiles))
		for i, p := range s.MCPProfiles {
			out.MCPProfiles[i] = p.Clone()
		}
	}
	out.HearthMCP = s.HearthMCP.Clone()
	if s.APIEnvironments != nil {
		out.APIEnvironments = make([]APIEnvironment, len(s.APIEnvironments))
		for i, e := range s.APIEnvironments {
			out.APIEnvironments[i] = e.Sanitized()
		}
	}
	if s.APICollections != nil {
		out.APICollections = make([]APICollection, len(s.APICollections))
		for i, c := range s.APICollections {
			out.APICollections[i] = c.Clone()
		}
	}
	out.APIProxySettings = s.APIProxySettings.Clone()
	if len(s.ForgeHosts) > 0 {
		out.ForgeHosts = make([]ForgeHost, len(s.ForgeHosts))
		for i, h := range s.ForgeHosts {
			out.ForgeHosts[i] = h.Clone()
		}
	}
	out.ServerProfiles = slices.Clone(s.ServerProfiles)
	return out
}

// SkillRepo is a saved custom or corporate Git skill repository URL.
type SkillRepo struct {
	Name string `json:"name,omitempty"`
	URL  string `json:"url"`
}

// Project is a folder the user added to Hearth.
type Project struct {
	Path string `json:"path"`
	// Kube is the Kubernetes context the user linked the project to; nil
	// when none is.
	Kube *KubeLink `json:"kube,omitempty"`
}

// KubeLink is the kubeconfig context and namespace a project works with.
// Saving a link does not change kubectl's settings or kubeconfig.
type KubeLink struct {
	Context   string `json:"context"`
	Namespace string `json:"namespace"`
}

// DefaultSettings is what a new user starts with. A field that a file
// lacks keeps its value from here.
func DefaultSettings() Settings {
	return Settings{Format: settingsFormat, Theme: "system", VersionLists: true}
}

// LoadSettings reads the settings SaveSettings kept in dir, or returns
// DefaultSettings when there are none. A file this build cannot read,
// broken or written by a newer Hearth, is moved aside to settings.json.bad,
// so that saving does not lose it, and the error says so beside the
// defaults.
func LoadSettings(dir string) (Settings, error) {
	s := DefaultSettings()
	path := filepath.Join(dir, settingsFile)
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return s, fmt.Errorf("read settings: %w", err)
	}
	data = bytes.TrimPrefix(data, []byte("\ufeff")) // PowerShell 5 writes UTF-8 with a BOM
	if err = json.Unmarshal(data, &s); err == nil && s.Format > settingsFormat {
		err = fmt.Errorf("format %d is newer than %d", s.Format, settingsFormat)
	}
	if err == nil {
		s.Format = settingsFormat
		s.Projects, _ = DeduplicateProjects(s.Projects)
		return s, nil
	}
	if rerr := os.Rename(path, path+".bad"); rerr != nil {
		return DefaultSettings(), fmt.Errorf("read settings: %w (keep it aside: %w)", err, rerr)
	}
	return DefaultSettings(), fmt.Errorf("read settings, kept as %s.bad: %w", settingsFile, err)
}

// SaveSettings keeps s in dir, replacing the file whole.
func SaveSettings(dir string, s Settings) error {
	s = s.Clone()
	s.Format = settingsFormat
	s.Projects, _ = DeduplicateProjects(s.Projects)
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return fmt.Errorf("encode settings: %w", err)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("save settings: %w", err)
	}
	if err := WriteFile(dir, settingsFile, data); err != nil {
		return fmt.Errorf("save settings: %w", err)
	}
	return nil
}
