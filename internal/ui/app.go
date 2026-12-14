package ui

import (
	"context"
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"github.com/Blinks44/hearth/internal/ai"
	"github.com/Blinks44/hearth/internal/aiquota"
	"github.com/Blinks44/hearth/internal/apiclient"
	"github.com/Blinks44/hearth/internal/containerlog"
	"github.com/Blinks44/hearth/internal/dbview"
	"github.com/Blinks44/hearth/internal/detect"
	"github.com/Blinks44/hearth/internal/docker"
	"github.com/Blinks44/hearth/internal/forge"
	"github.com/Blinks44/hearth/internal/history"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/kube"
	"github.com/Blinks44/hearth/internal/localproxy"
	"github.com/Blinks44/hearth/internal/localtls"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/pkgmgr"
	"github.com/Blinks44/hearth/internal/projects"
	"github.com/Blinks44/hearth/internal/proposals"
	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/skillcatalog"
	"github.com/Blinks44/hearth/internal/store"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/internal/sysmon"
	"github.com/Blinks44/hearth/internal/tunnel"
	"github.com/Blinks44/hearth/internal/versions"
	"github.com/Blinks44/hearth/locales"
	"github.com/Blinks44/hearth/resources"
)

// PendingMCPBanner summarizes an incoming MCP proposal awaiting human review.
type PendingMCPBanner struct {
	ID     string
	Client string
	Tool   string
	Target string
	Kind   string
}

// App is the state of Hearth's main window.
type App struct {
	mcpPending bool // a requested MCP plan is being prepared, never confirmed
	// Machine is the caption under the logo, as "studio · macOS 15.4".
	Machine string
	// OS is the system for the report, without the computer's name, as
	// "macOS 15.4 (arm64)".
	OS string
	// ThemeMode is the saved appearance: "light", "dark" or "system".
	ThemeMode string
	// Locale is the interface language, a catalog of locales/ as "en".
	Locale string
	// VersionLists allows version lists and package-manager availability queries; without
	// it, only the kept copies show.
	VersionLists bool
	// AppVersion is the build's version; "" in a development build.
	AppVersion string
	// AppUpdateEnabled reports whether the running build supports self-updates (mygo.Updater.Enabled()).
	AppUpdateEnabled bool
	// AppUpdateAvailable is the newer Hearth release version discovered by the updater plugin; "" when none.
	AppUpdateAvailable string
	// AppUpdateAutoCheck reflects updater.AutomaticChecks() for the Settings About card.
	AppUpdateAutoCheck bool
	// CheckAppUpdate triggers a manual Hearth update check (opens the native update dialog).
	CheckAppUpdate func()
	// OnAppUpdateAutoCheck toggles automatic background checks for Hearth releases.
	OnAppUpdateAutoCheck func(bool)
	// CachePath is where the version lists are kept.
	CachePath string
	// DataDir and LogsDir are Hearth's user data and logs directories shown in Settings.
	DataDir string
	LogsDir string
	// OpenFolder opens a folder in the OS file manager after checking it exists off the UI thread.
	OpenFolder func(path string, done func(error))
	// PickPath opens a native file or folder picker off the UI thread.
	PickPath func(title string, directory bool, done func(string, error))
	// CacheBusy is true while the version lists are being cleared.
	CacheBusy bool
	// Hidden are the keys of the issues worth knowing the user hid: they
	// leave the Issues page.
	Hidden []string
	// HiddenCLIs are CLI command IDs hidden from the main CLI & clouds table.
	HiddenCLIs    []string
	OnWelcomeDone func()
	welcomeStep   int // 0 outside the tour, 1..6 while open
	// StartHidden keeps the introductory actions dismissed across launches.
	StartHidden bool
	// DockerPromoHidden keeps the built-in Hearth Docker card dismissed when another engine is installed.
	DockerPromoHidden bool
	// TrayEnabled controls whether Hearth shows a menu bar / tray icon and keeps running in background on window close.
	TrayEnabled bool
	// ShowInDock controls whether Hearth shows a macOS Dock icon (only configurable while TrayEnabled is true).
	ShowInDock bool
	// TraySections and TrayHiddenSections control the order and visibility of
	// sections inside the tray popover ("agents", "services", "quotas", "resources", "contexts").
	TraySections       []string
	TrayHiddenSections []string
	// SidebarCollapsed lists sidebar section IDs collapsed by the user.
	SidebarCollapsed []string
	// QuotaOrder, QuotaTrayHidden, and QuotaHidden control provider ordering,
	// tray visibility, and hiding providers from the Quotas page.
	QuotaOrder      []string
	QuotaTrayHidden []string
	QuotaHidden     []string
	// QuotaNotifyLow controls OS notifications when an active quota window drops below 10%.
	QuotaNotifyLow bool
	// UsageBudgetDailyUSD, UsageBudgetMonthlyUSD, and UsageBudgetNotify configure
	// optional spending alerts on the Usage page.
	UsageBudgetDailyUSD   float64
	UsageBudgetMonthlyUSD float64
	UsageBudgetNotify     bool
	// Quotas holds the latest AI subscription quota snapshot published by the host monitor.
	Quotas *aiquota.Snapshot
	// QuotasRefreshing is true while a quota refresh pass is in flight.
	QuotasRefreshing bool
	// RefreshQuotas triggers an asynchronous quota refresh on the host monitor.
	RefreshQuotas func(force bool)
	// Resources holds the latest live system resource snapshot (CPU, memory, disk, processes).
	Resources *sysmon.Snapshot
	// ResourcesRefreshing is true while a resource sample is in flight.
	ResourcesRefreshing bool
	// ResourcesPaused pauses the 2-second live polling on the Resources page.
	ResourcesPaused bool
	// RefreshResources triggers an asynchronous system resource sample on the host monitor.
	RefreshResources func(includeProcesses bool)
	// ReadProcessDetail reads on-demand process metadata (CWD, thread count) off the UI thread.
	ReadProcessDetail func(pid int, done func(sysmon.ProcessDetail))
	// RunBrewDoctor runs `brew doctor` on demand off the UI thread.
	RunBrewDoctor func(bin string, done func(pkgmgr.BrewDoctorReport))
	// LoadEnvVars reads and masks all terminal/GUI environment variables off the UI thread.
	LoadEnvVars func(done func([]sysenv.InspectedEnvVar))
	// ReadEnvVar reads a single unmasked environment variable on demand for reveal or copy.
	ReadEnvVar func(name string, done func(termVal, guiVal string))
	// AutoScanMinutes configures background auto-scan interval (0 = manual only).
	AutoScanMinutes int
	// CommandTimeoutSec and PackageTimeoutSec configure fast command and package-manager timeouts.
	CommandTimeoutSec int
	PackageTimeoutSec int
	// GlobalShortcut is the optional system-wide accelerator to toggle the Hearth window.
	GlobalShortcut      string
	GlobalShortcutError string
	// StorageUsage holds computed sizes of Hearth's cache, data, logs, and backups directories.
	StorageUsage        *store.StorageUsage
	StorageUsageLoading bool
	RefreshStorageUsage func()
	// RecentSearches stores persisted recent Cmd+K navigation IDs.
	RecentSearches []string
	// LocalDomainZone ("localhost" or "test"), LocalProxyStandard (ports 80/443),
	// and LocalDomainRoutes are persisted local domain settings.
	LocalDomainZone    string
	LocalProxyStandard bool
	LocalDomainRoutes  []store.LocalDomainRoute
	// LocalCATrust, LocalProxyStatus, LocalDomainSystem, TunnelProviders, and
	// ActiveTunnels hold read-only live state published by the host via win.Update.
	LocalCATrust      localtls.TrustStatus
	LocalProxyStatus  localproxy.Status
	LocalDomainSystem ops.LocalDomainSystemStatus
	TunnelProviders   []tunnel.ProviderInfo
	ActiveTunnels     []tunnel.Tunnel
	// CertsDir is Hearth's local Root CA directory (PathUserData/certs).
	CertsDir string
	// Host callbacks for local domains and preview tunnels.
	RefreshLocalDomainStatus func()
	ReconcileLocalProxy      func()
	StartTunnel              func(req tunnel.StartRequest) error
	StopTunnel               func(id string)
	StopTunnelsForProject    func(projectPath string)
	StopTunnelsForPort       func(port int)
	// ProjectWorkspaces holds persisted per-project launch presets (stored locally in Hearth settings).
	ProjectWorkspaces []store.ProjectWorkspace
	// DatabaseProfiles holds saved database connection profiles (metadata only; secrets live in OS Keychain).
	DatabaseProfiles []store.DatabaseProfile
	// API client persisted settings (metadata and non-secret variables only; secrets live in OS Keychain).
	APIEnvironments       []store.APIEnvironment
	APICollections        []store.APICollection
	APIActiveEnvID        string
	APIProxySettings      store.APIProxySettings
	APITrafficRecords     []localproxy.TrafficRecord
	APIForwardProxyStatus localproxy.ForwardProxyStatus
	// API client & Live HTTP Inspector host callbacks (all I/O runs off the UI thread).
	RunAPIRequest             func(tabID string, req apiclient.Request, opts apiclient.RunOptions, done func(*apiclient.Response, []apiclient.HistoryEntry, error))
	CancelAPIRequest          func(tabID string)
	ConnectAPIWebSocket       func(tabID string, req apiclient.Request, opts apiclient.RunOptions, onMsg func(apiclient.StreamMessage), onClose func(error))
	SendAPIWebSocket          func(tabID, payload string) error
	CloseAPIWebSocket         func(tabID string)
	StartAPISSE               func(tabID string, req apiclient.Request, opts apiclient.RunOptions, onMsg func(apiclient.StreamMessage), onDone func(error))
	FetchAPIOAuth2Token       func(tokenURL, clientID, clientSecret, scope string, done func(accessToken string, err error))
	ReadAPIFile               func(path string) ([]byte, error)
	SaveAPIHTTPFile           func(title, path, after string, onDone func())
	SaveAPIResponseToFile     func(data []byte, suggestedName string)
	PickAPIImportFile         func(done func(content string, err error))
	GetAPISecret              func(envID, varName string, remember bool) (string, bool)
	SetAPISecret              func(envID, varName, value string, remember bool) error
	DeleteAPISecret           func(envID, varName string) error
	SetAPITrafficRecording    func(on bool)
	ClearAPITraffic           func()
	ToggleAPIForwardProxy     func(enable bool, port int, allowlist []string)
	APIForwardProxyEnvSnippet func() string
	ReplayAPITraffic          func(rec localproxy.TrafficRecord)
	// GitHub & GitLab Hub persisted host profiles (metadata only; PATs live in secretstore or CLI).
	ForgeHosts []store.ForgeHost
	// GitHub & GitLab Hub host callbacks (strictly on-demand, off the UI thread).
	ForgeTestHost          func(host store.ForgeHost, rawToken string, done func(forge.User, error))
	ForgeSaveSecret        func(host store.ForgeHost, token string, done func(persistent bool, err error))
	ForgeDeleteSecret      func(host store.ForgeHost)
	ForgePickCAFile        func(done func(string))
	ForgeLoadInbox         func(host store.ForgeHost, done func(forge.Inbox, error))
	ForgeLoadGroups        func(host store.ForgeHost, done func([]forge.Group, error))
	ForgeLoadRepos         func(host store.ForgeHost, groupPath, query string, done func([]forge.Repo, error))
	ForgeLoadPRs           func(host store.ForgeHost, repo string, filter forge.PRFilter, done func([]forge.PullRequest, error))
	ForgeLoadPRDetail      func(host store.ForgeHost, repo string, number int, done func(forge.PRDetail, error))
	ForgeCreatePR          func(host store.ForgeHost, repo string, in forge.CreatePRInput, done func(forge.PullRequest, error))
	ForgeUpdatePR          func(host store.ForgeHost, repo string, number int, in forge.UpdatePRInput, done func(forge.PullRequest, error))
	ForgeApprovePR         func(host store.ForgeHost, repo string, number int, done func(error))
	ForgeMergePR           func(host store.ForgeHost, repo string, number int, in forge.MergePRInput, done func(error))
	ForgeClosePR           func(host store.ForgeHost, repo string, number int, done func(error))
	ForgeLoadPipelines     func(host store.ForgeHost, repo, ref string, done func([]forge.Pipeline, error))
	ForgeLoadPipelineJobs  func(host store.ForgeHost, repo string, pipelineID int64, done func([]forge.Job, error))
	ForgeStreamJobLog      func(host store.ForgeHost, repo string, jobID int64, live bool, onLines func([]kube.LogLine), onDone func(error)) (stop func())
	ForgeRetryJob          func(host store.ForgeHost, repo string, jobID int64, done func(error))
	ForgeCancelPipeline    func(host store.ForgeHost, repo string, pipelineID int64, done func(error))
	ForgeTriggerManualJob  func(host store.ForgeHost, repo string, jobID int64, done func(error))
	ForgeStartPipelinePoll func(host store.ForgeHost, repo string, pipelineID int64, onTick func([]forge.Job, error)) (stop func())
	ForgeFetchImage        func(host store.ForgeHost, repo, imgURL string, done func([]byte, error))
	// DBPinnedTables maps a database scope key to pinned table keys shown in the Database Viewer tab strip.
	DBPinnedTables map[string][]string
	// DBSQLHistory maps a database scope key to recent executed SQL queries (newest first).
	DBSQLHistory map[string][]string
	// Database viewer host callbacks (all run off the UI thread and publish results via Window.Update).
	OpenDatabaseSession    func(profile store.DatabaseProfile, creds dbview.Credentials, done func(sessionID uint64, ov dbview.ServerOverview, schemas []dbview.SchemaInfo, tables []dbview.TableInfo, err error))
	CloseDatabaseSession   func(sessionID uint64)
	TestDatabaseConnection func(profile store.DatabaseProfile, creds dbview.Credentials, done func(latency time.Duration, version string, err error))
	SaveDatabaseSecret     func(key, value string, done func(error))
	DeleteDatabaseSecret   func(key string)
	LoadDatabaseSecret     func(key string, done func(value string, found bool, err error))
	KeychainAvailable      func() bool
	SetDBReadOnly          func(sessionID uint64, ro bool)
	LoadDBOverview         func(sessionID uint64, done func(dbview.ServerOverview, error))
	SwitchDatabase         func(sessionID uint64, dbName string, done func(dbview.ServerOverview, []dbview.SchemaInfo, []dbview.TableInfo, error))
	LoadDBTables           func(sessionID uint64, schema string, done func([]dbview.TableInfo, error))
	LoadDBStructure        func(sessionID uint64, schema, table string, done func(dbview.TableStructure, error))
	FetchDBPage            func(sessionID uint64, req dbview.PageRequest, done func(dbview.PageResult, error))
	ApplyDBStaged          func(sessionID uint64, plan dbview.StagedPlan, done func(int64, error))
	RunDBQuery             func(sessionID uint64, sqlText string, explain bool, done func(dbview.QueryResult, error))
	CancelDBQuery          func(sessionID uint64)
	ScanRedisKeys          func(sessionID uint64, pattern string, cursor uint64, count int64, done func([]dbview.RedisKey, uint64, error))
	InspectRedisKey        func(sessionID uint64, key string, done func(dbview.RedisValue, error))
	SetRedisString         func(sessionID uint64, key, value string, ttl time.Duration, done func(error))
	SetRedisHashField      func(sessionID uint64, key, field, value string, done func(error))
	DelRedisHashField      func(sessionID uint64, key, field string, done func(error))
	SetRedisTTL            func(sessionID uint64, key string, ttl time.Duration, done func(error))
	DelRedisKey            func(sessionID uint64, key string, done func(error))
	RunRedisCommand        func(sessionID uint64, args []string, done func(string, time.Duration, error))
	ListSSHConfigHosts     func() []string
	SaveExportFile         func(defaultName, kind string, exts []string, data []byte, done func(path string, err error))
	SaveBackupPath         func(defaultName string, exts []string, done func(path string, err error))
	BuildDBBackupPlan      func(sessionID uint64, opts ops.BackupOptions, restore bool, done func(ops.Plan, error))
	BuildDBCreatePlan      func(sessionID uint64, profile store.DatabaseProfile, dbName string, done func(ops.Plan, error))
	BuildDBDropPlan        func(sessionID uint64, profile store.DatabaseProfile, dbName string, done func(ops.Plan, error))
	BuildRedisFlushPlan    func(sessionID uint64, profile store.DatabaseProfile, done func(ops.Plan, error))
	// WorkspaceStates tracks live start/stop progress keyed by store.ProjectPathKey(dir).
	WorkspaceStates map[string]ops.WorkspaceRunState
	// Host callbacks for project workspaces, Git worktrees, and post-clone onboarding.
	StartWorkspace           func(dir string)
	StopWorkspace            func(dir string)
	LoadWorktrees            func(dir string, enrich bool, done func([]projects.Worktree, error))
	ScanProjectForOnboarding func(dir string, done func(projects.Project, ops.DependencyInstall, bool))
	// OpenAtLogin reflects the OS login-item setting for launching Hearth automatically at sign-in.
	OpenAtLogin bool
	// OnOpenAtLogin updates the OS login-item registration off the UI thread or via mygo.App.SetOpenAtLogin.
	OnOpenAtLogin func(bool) error
	// KubePinned are the Kubernetes kinds pinned above the cluster's
	// tables, by their short names; nil pins the default ones.
	KubePinned []string
	// KubePinnedContexts are context names pinned to the top of the
	// cluster context switcher.
	KubePinnedContexts []string
	// Terminal and Editor are the apps chosen to open shells and files;
	// "" uses the system's. Terminals are those installed to choose from.
	Terminal, Editor string
	Terminals        []string
	// EditorApps are the common editors installed, beside the IDEs the
	// Editors page finds.
	EditorApps []run.App
	// OpenInEditor opens path in an editor's app or command, telling done
	// how it went; nil opens files with the system's apps only.
	OpenInEditor func(app, command, path string, done func(error))
	// OnSettings saves ThemeMode, VersionLists, Hidden, StartHidden,
	// DockerPromoHidden, TrayEnabled, ShowInDock, KubePinned, Terminal and Editor after the user
	// changed them; OnLocale shows and keeps another language.
	OnSettings func()
	OnLocale   func(string)
	// ClearCache removes the kept version lists.
	ClearCache func()
	// CleanupStaleDays, CleanupMinMB, CleanupExclude, and IncludeProtectedFolders
	// configure Cleanup thresholds and $HOME folder scanning saved in Settings.
	CleanupStaleDays        int
	CleanupMinMB            int
	CleanupExclude          []string
	IncludeProtectedFolders bool
	// SkillRepos are saved custom/corporate skill catalog repositories.
	SkillRepos []store.SkillRepo
	// OverviewPinnedTools are tool IDs pinned to the top of the Overview tools grid.
	OverviewPinnedTools []string
	// UpdatesPinned are update row keys pinned by the user to stay on their current version.
	UpdatesPinned []string
	// UpdatesIgnored are update item keys (key@target) ignored for a specific release.
	UpdatesIgnored []string
	// SettingsError says why settings could not be saved or the cache
	// cleared; SettingsNotice confirms the cache was cleared.
	SettingsError  string
	SettingsNotice string
	// Home is the user's home directory, which paths show as ~.
	Home string
	// globalInstructions is the open global instructions preview; nil when none.
	globalInstructions        *globalInstructionPreview
	sharedInstructions        *sharedInstructionsSetup
	projectInstructionsCreate *projectInstructionCreate
	globalPreviewCache        map[string]*globalMarkdownCache
	// ReadInstruction reads a global instruction file off the UI thread and
	// delivers its text to done via Window.Update; nil hides global markdown preview.
	ReadInstruction func(path string, done func(string, error))
	// Snapshot is what the last scan found; nil before the first.
	Snapshot *inventory.Snapshot
	// Scanning reports a scan under way.
	Scanning bool
	// PackageUpdates overlays immutable local inventory with cached online results.
	PackageUpdates map[string]inventory.PackageManager
	// RetryPackages re-runs the local read-only package-manager scan (for example after a timeout).
	RetryPackages func()
	PackageChecks map[string]bool
	VersionChecks map[string]bool
	// Sizes are what the count of disk space found, kept from the last
	// one until the next ends; nil before the first. Counting reports a
	// count under way; DockerCounting specifically tracks the Docker df refresh.
	Sizes          *inventory.Sizes
	Counting       bool
	DockerCounting bool
	// History is what the last checks changed, the newest first.
	History []history.Entry
	// NodeVersions is what nodejs.org says of Node's versions; nil until
	// the list comes, or when it could not, NodeVersionsErr says why.
	NodeVersions    *versions.Node
	NodeVersionsErr string
	// JSVersions holds the latest stable package manager releases; nil
	// until fetched, with JSVersionsErr explaining a failed request.
	JSVersions    *versions.JSManagers
	JSVersionsErr string
	// BunLatest is Bun's newest stable version, as the npm registry says;
	// nil until it comes, or when it could not, BunLatestErr says why.
	BunLatest    *versions.Latest
	BunLatestErr string
	// GoVersions are Go's supported releases, as go.dev says; nil until
	// they come, or when they could not, GoVersionsErr says why.
	GoVersions    *versions.Go
	GoVersionsErr string
	// PythonVersions are Python's release lines; nil until they come, or
	// when they could not, PythonVersionsErr says why.
	PythonVersions    *versions.Python
	PythonVersionsErr string
	// PHPVersions are PHP's release lines; nil until they come, or when
	// they could not, PHPVersionsErr says why.
	PHPVersions    *versions.PHP
	PHPVersionsErr string
	// RustVersions are Rust's release lines; nil until they come, or when
	// they could not, RustVersionsErr says why.
	RustVersions      *versions.Rust
	RustVersionsErr   string
	DotnetVersions    *versions.Dotnet
	DotnetVersionsErr string
	RubyVersions      *versions.Ruby
	RubyVersionsErr   string
	JavaVersions      *versions.Java
	JavaVersionsErr   string
	// MiseOutdated is what mise says of newer versions of its tools
	// without a page of their own; nil until it comes, or without mise.
	MiseOutdated    *versions.Mise
	MiseOutdatedErr string
	MiseChecking    bool
	// AgentVersions holds the latest npm releases for installed npm-packaged
	// AI agents; nil until fetched.
	AgentVersions    *versions.Agents
	AgentVersionsErr string
	AgentChecking    bool
	// Shell reveals and opens files; nil hides those actions.
	Shell Shell
	// Runner runs read-only commands needed while building a plan (such as
	// xcrun simctl runtime list); nil skips them.
	Runner run.Runner
	// OnScan starts a scan, whose snapshot comes back through
	// Window.Update; nil disables scanning.
	OnScan func()
	// CheckUpdates revalidates version lists, agent releases, mise outdated,
	// and package-manager updates right now (bypassing cache MaxAge).
	CheckUpdates func()
	// RecountSizes recounts disk usage for Cleanup right now.
	RecountSizes func()
	// RefreshPorts re-reads active TCP listeners and port-publishing Docker
	// containers without running a full system scan.
	RefreshPorts func(done func(detect.PortsSnapshot))
	// RefreshKubeConfig re-reads local kubeconfig files without running a full scan.
	RefreshKubeConfig func()
	// RefreshCloudContexts re-reads local AWS/gcloud/az context files without running a full scan.
	RefreshCloudContexts func()
	// RefreshAI re-reads local AI skills and MCP config files without running a full scan.
	RefreshAI func()
	// MeasureStartup re-measures shell startup timing without a full scan.
	MeasureStartup   func()
	StartupMeasuring bool
	// OpenDBClient opens the user's terminal running a database CLI command.
	OpenDBClient func(argv []string, done func(error))
	// PingDatabase runs an on-demand reachability probe against a local database
	// server and delivers the observed latency on the UI thread.
	PingDatabase func(kind, host, port string, done func(time.Duration, error))
	// CheckSSHHost runs `ssh -T` against a configured SSH host alias off the UI
	// thread and delivers the result on the UI thread.
	CheckSSHHost func(alias string, done func(detect.SSHHostCheck))
	// ProbeMobileDevices queries live iOS simulator and Android adb device states
	// on demand off the UI thread and delivers the merged list on the UI thread.
	ProbeMobileDevices func(m inventory.MobileState, done func(detect.MobileDevicesResult))
	// ControlMobileDevice starts or stops an iOS simulator or Android AVD off the
	// UI thread and delivers completion on the UI thread.
	ControlMobileDevice func(kind, action, id, serial, sdkRoot string, done func(error))
	// RunFlutterDoctor runs `flutter doctor --no-color` on demand off the UI
	// thread and delivers parsed checks and raw output on the UI thread.
	RunFlutterDoctor func(flutterBin string, done func(detect.FlutterDoctorResult))
	// ProbeLaravelCLI checks the installed unified Laravel CLI version and its
	// latest GitHub release off the UI thread and delivers the status on the UI thread.
	ProbeLaravelCLI func(force bool, done func(ops.LaravelCLIStatus))
	// Projects are the folders the user added, as last read.
	Projects []projects.Project
	// ChooseFolder asks for a folder to add, and shows it with Offer
	// through Window.Update; nil hides adding.
	ChooseFolder func()
	// FindProjects looks for projects in the usual code folders, and shows
	// them with OfferFound through Window.Update; nil hides it.
	FindProjects func()
	// AddProjects adds the folders to the projects, and RemoveProject
	// takes one off the list, leaving the folder be.
	AddProjects   func(dirs []string)
	RemoveProject func(dir string)
	// KubeLinks are the projects' Kubernetes contexts by folder, and
	// LinkKube links one, or unlinks it when link is nil; nil hides
	// linking.
	KubeLinks    map[string]store.KubeLink
	LinkKube     func(dir string, link *store.KubeLink)
	PickManifest func(dir string, folder bool, done func(string, error))
	// LoadSkill reads a skill's folder, its files and SKILL.md, in the
	// background, and gives them to done through Window.Update; nil shows
	// neither.
	LoadSkill func(dir string, done func(entries []inventory.Entry, skillMD string, err error))
	// LoadSkillFiles lists files recursively inside a skill folder off the UI thread.
	LoadSkillFiles func(dir string, done func([]inventory.Entry, error))
	// ReadSkillFile reads a single file inside a skill folder off the UI thread.
	ReadSkillFile func(dir, relPath string, done func(text string, isText bool, err error))
	// RunInTerminal opens the user's chosen terminal running an interactive argv command.
	RunInTerminal func(argv []string, done func(error))
	// InspectOllamaModel runs `ollama show <name>` on demand off the UI thread.
	InspectOllamaModel func(ollamaPath, name string, done func(detect.OllamaModelInfo, error))
	// DiffSkills compares two local skill folders in the background and returns
	// per-file diffs through Window.Update.
	DiffSkills func(dirA, dirB string, done func([]ai.SkillFileDiff, error))
	// LoadCatalog downloads on request and publishes through Window.Update.
	// The returned function cancels a superseded request.
	LoadCatalog func(repo skillcatalog.Repository, force bool, done func([]skillcatalog.Skill, map[string]string, error)) func()
	// SearchSkillsSh queries the public skills.sh directory in the background
	// and publishes results through Window.Update.
	SearchSkillsSh    func(query string, done func([]skillcatalog.SearchResult, error)) func()
	skillCatalogOpen  bool
	skillCatalog      *skillCatalogState
	skillCatalogCache map[string]skillCatalogCached
	skillDiff         *skillDiffState
	// CheckMCP starts or reaches an MCP server as its agent would, with
	// the terminal's environment, and asks for its tools, in the
	// background, giving done the answer through Window.Update; nil hides
	// the check.
	CheckMCP func(s inventory.MCPServer, done func(ai.MCPCheck, error))
	// CheckKube asks a context's cluster through kubectl, with the
	// terminal's environment, in the background, giving done the answer
	// through Window.Update; nil hides the check.
	CheckKube func(kubectl string, k inventory.KubeContext, done func(detect.KubeAccess))
	// CheckCloudAuth checks who a cloud CLI sees as signed in, on demand
	// only, returning the result on the UI thread via Window.Update.
	CheckCloudAuth func(tool, bin string, done func(detect.CloudAuth))
	// ListGcloudProjects asks gcloud for accessible GCP projects on demand,
	// returning them on the UI thread via Window.Update.
	ListGcloudProjects func(bin string, done func([]string, error))
	// OpenCloudLogin opens a terminal running a cloud CLI command (such as
	// aws configure sso) when interactive setup is needed.
	OpenCloudLogin func(argv []string, done func(error))
	// OpenGitHubLogin opens a terminal running gh auth login.
	OpenGitHubLogin func(done func(error))
	// OpenSSHAdd opens a terminal running ssh-add for an SSH key inside ~/.ssh.
	OpenSSHAdd func(keyPath string, done func(error))
	// WatchCluster reads the target's cluster now and again, giving each
	// read to got on the UI thread, until stop is called. ListNamespaces
	// asks the cluster for its namespaces once. Nil hides the cluster.
	WatchCluster func(t kube.Target, got func(kube.Cluster, error)) (stop func())
	// WatchDocker reads a local Docker engine now and again, giving each
	// read to got on the UI thread, until stop is called; nil hides the
	// engine view.
	WatchDocker           func(t docker.Target, overview bool, got func(docker.Engine, error)) (stop func())
	RefreshDocker         func()
	WatchDockerContainers func(t docker.Target, got func([]docker.Container, error, error)) (stop func())
	WatchDockerResources  func(docker.Target, docker.ResourceKind, func([]docker.Resource, error, error)) (stop func())
	WatchDockerImages     func(t docker.Target, got func([]docker.Image, error)) (stop func())
	SearchDockerHub       func(query string, done func([]docker.HubSearchResult, error)) (stop func())
	LoadDockerHubTags     func(repo string, done func([]docker.HubTag, error)) (stop func())
	ReadDockerDetail      func(docker.Target, string, func(docker.ContainerDetail, error)) (stop func())
	ReadDockerEnv         func(docker.Target, string, string, func([]byte, error)) (stop func())
	StreamDockerLogs      func(docker.Logs, func([]containerlog.LogLine), func(error)) (stop func())
	OpenDockerShell       func(docker.Target, string, func(error))
	StartDockerExec       docker.ExecFunc
	OpenDockerLogin       func([]string, func(error))
	ListNamespaces        func(t kube.Target, done func([]string, error)) (stop func())
	ListCustomDefinitions func(kube.Target, func(*kube.CustomDefinitions)) (stop func())
	SearchKubeCleanup     func(t kube.Target, namespace, query string, extraCRDs []kube.CustomDefinition, done func(kube.CleanupScan, error)) (stop func())
	LoadKubeRelated       func(t kube.Target, root kube.CleanupItem, done func(kube.CleanupScan, error)) (stop func())
	ProbeCustomPresence   func(kube.Target, []kube.CustomDefinition, func(map[string]bool)) (stop func())
	// ReadSecretValue reads one selected key and delivers its bytes through Window.Update.
	ReadSecretValue func(kube.Target, kube.Secret, string, func([]byte, error)) (stop func())
	// ReadConfigMapData reads the data key-value map of one ConfigMap and delivers it through Window.Update.
	ReadConfigMapData func(kube.Target, string, string, func(map[string]string, error)) (stop func())
	ReadHelmHistory   func(kube.HelmTarget, func([]kube.HelmRevision, error)) (stop func())
	ReadHelmContent   func(kube.HelmTarget, int, bool, func(string, error)) (stop func())
	ReadResourceYAML  func(kube.Target, kube.Resource, func(string, error)) (stop func())
	// SecretTimer schedules a callback on the UI thread and returns its cancellation.
	SecretTimer     func(time.Duration, func()) (stop func())
	secretClipboard *secretClipboard
	// StreamLogs reads a container's log in the background, giving the
	// lines as they come to got and how the read ended to done, on the UI
	// thread, until stop is called. Nil hides the logs.
	StreamLogs func(l kube.Logs, got func([]kube.LogLine), done func(error)) (stop func())
	// SaveLogs exports the shown lines to a file chosen by the user.
	SaveLogs func(name, text string, done func(path string, err error))
	// OpenKubeShell hands a container session to the system terminal.
	OpenKubeShell func(kube.Shell, func(error))
	// StartKubeExec starts an embedded interactive container terminal session.
	StartKubeExec kube.ExecFunc
	// OpenTerminal opens the chosen terminal with the user's shell and
	// kubectl's environment, as for signing in to a cluster.
	OpenTerminal func(done func(error))
	// OpenTerminalInDir opens the chosen terminal in a project directory.
	OpenTerminalInDir func(dir string, done func(error))
	// RunScriptInTerminal opens the chosen terminal in a project directory running argv.
	RunScriptInTerminal func(dir string, argv []string, done func(error))
	// ListProjectGitBranches reads local and origin branches for dir off the UI thread.
	ListProjectGitBranches func(dir string, done func(projects.GitBranchList, error))
	// RunProjectGit runs a safe non-destructive Git command off the UI thread.
	RunProjectGit func(req ops.GitOpRequest, done func(ops.GitOpResult))

	CheckForwardPort func(port int, done func(int, error))
	RunForward       func(f ops.Forward, ready func(kube.ForwardPod), done func(error)) (stop func())
	// RunScript starts a project script in the background, streaming output
	// lines via Window.Update, and returns a stop function that kills the
	// process group cleanly.
	RunScript func(spec ops.ScriptSpec, onStart func(pid int), onLines func([]containerlog.LogLine), done func(error)) (stop func())
	// RadarSessions holds the latest merged active AI agent sessions.
	RadarSessions          []inventory.ActiveAgentSession
	RadarHooksInstalled    map[string]bool
	RadarRefreshing        bool
	radarRefreshPending    bool
	popoverDockerCtxBtn    ui.Handle
	popoverKubeCtxBtn      ui.Handle
	popoverMCPProfileBtn   ui.Handle
	popoverComposeExpanded map[string]bool
	// RefreshRadar scans live AI agent processes and merges them with hook
	// events and recent usage sessions off the UI thread.
	RefreshRadar func(done func([]inventory.ActiveAgentSession))

	// Hearth MCP 2.0, MCP profiles, activity feed, and pending proposals.
	MCPProfiles             []store.MCPProfile
	ActiveMCPProfile        string
	HearthMCP               store.HearthMCPSettings
	MCPBridgeActive         bool
	MCPActivity             []proposals.MCPActivityEntry
	PendingMCPCount         int
	PendingMCPProposal      *PendingMCPBanner
	BuildKeychainSecretPlan func(s inventory.MCPServer, names func(string) string, done func(ops.Plan, error))
	OnProposalUpdate        func(id string, status proposals.ProposalStatus, msg string)

	// PlanPath makes, in the background, the plan that fixes dirs of
	// entries, the terminal's PATH, all its problems when dirs is nil, and
	// gives it to done through Window.Update; nil offers no fixes.
	PlanPath func(entries []inventory.PathEntry, dirs []string, done func(ops.Plan, error))

	// BuildPlan makes a plan in the background, as build does with the
	// terminal's environment and a way to check a new terminal, and gives
	// it to done through Window.Update; nil offers no such plans.
	BuildPlan func(build func(env sysenv.Env, terminal ops.Terminal) (ops.Plan, error), done func(ops.Plan, error))

	// RunPlan executes a plan the user confirmed in the background,
	// giving update how it goes through Window.Update, and returns what
	// stops it; nil shows plans without running them.
	RunPlan func(p ops.Plan, update func(ops.State)) (stop func())
	// JournalPath is the log of operations, which their dialog opens.
	JournalPath string
	// HearthExecutable is the installed binary offered as a read-only MCP server.
	HearthExecutable string
	// DetectTool finds a tool again, as a scan would, for an operation's
	// check; it runs on the operation's goroutine.
	DetectTool func(ctx context.Context, tool string) (inventory.ToolState, error)
	// CountDocker asks the Docker engine of s, with the terminal's env,
	// what pruning would free, for what a cleanup freed; it runs on the
	// operation's goroutine.
	CountDocker func(ctx context.Context, env sysenv.Env, s *inventory.Snapshot) ([]inventory.DockerUsage, error)
	// SkillBackups is the folder copies of skills move to when they are
	// merged; "" offers no merge.
	SkillBackups string
	// SaveSet asks where to save a set's file and writes data there, and
	// OpenSet asks for a set's file and reads it; both give done the file
	// chosen, "" when the user canceled, through Window.Update. nil hides
	// them.
	SaveSet func(data []byte, done func(path string, err error))
	OpenSet func(done func(path string, data []byte, err error))
	// SaveBlueprint asks where to save hearth-blueprint.yaml and writes data
	// there; OpenBlueprint opens a .yaml/.yml or legacy .json blueprint file.
	SaveBlueprint func(data []byte, done func(path string, err error))
	OpenBlueprint func(done func(path string, data []byte, err error))
	// DetectAgent finds an agent again, as a scan would, for an
	// operation's check; it runs on the operation's goroutine.
	DetectAgent func(ctx context.Context, id string) (inventory.Agent, error)
	// RereadPackages lists m's packages again, as the scan found m, for a
	// package operation's check, and drops m's kept online answer; it
	// runs on the operation's goroutine.
	RereadPackages func(ctx context.Context, m inventory.PackageManager) (inventory.PackageManager, error)
	// SearchPackages runs an explicit user-triggered catalog search against m
	// in the background and delivers results to done via Window.Update;
	// returns a cancel function.
	SearchPackages func(m inventory.PackageManager, query, kind string, done func([]pkgmgr.SearchResult, error)) func()
	// InspectPackage fetches detailed read-only catalog metadata for a single
	// search result in the background and delivers the result to done via
	// Window.Update; returns a cancel function.
	InspectPackage func(m inventory.PackageManager, target pkgmgr.SearchResult, done func(pkgmgr.PackageInfo, error)) func()
	// LoadPackageIcons reads and decodes local native package icons in the
	// background, delivering batches to onBatch via Window.Update; returns a
	// cancel function.
	LoadPackageIcons func(reqs []PackageIconRequest, onBatch func(map[string]ui.ImageSource)) func()

	preparing         *preparing
	op                *operation // the operation shown or running; nil when none
	setup             setupState // where the new computer wizard is
	blueprint         blueprintState
	search            searchState
	filterField       ui.Handle // the filter of the page shown, which / focuses
	router            *ui.Router
	navHistory        []navEntry
	navIndex          int
	notFoundOpen      bool                // the languages and tools not found show in the sidebar
	nodeTab           int                 // the tab of the Node.js page shown
	jspmTab           int                 // the tab of the package managers page shown
	jspmFilter        string              // the package managers table's filter
	jspmUsedByOpen    string              // manager copy key whose "+N projects" popover is open
	pathTab           int                 // the tab of the PATH page shown
	pathFilter        string              // the PATH table's filter
	pathFixErr        string              // why the PATH problems asked to fix have no plan
	pathFixSnap       *inventory.Snapshot // snapshot pathFixErr belongs to
	pathFixAllNone    bool                // fixing all PATH problems already returned ErrNoFix
	pathAddOpen       bool                // the dialog to add a directory to PATH is open
	pathAddInput      string              // the directory typed in the PATH add dialog
	pathAddErr        string              // why the entered directory cannot be added
	planErr           string              // why a plan asked for could not be made, until a toast says it
	notice            string              // what a toast says next, as a set saved
	packageLandingTab int                 // the tab of the Package Managers landing page shown
	packageTab        int                 // the sub-filter tab in the Packages view
	packageManager    string              // the path of the package manager last opened
	packageFilter     string              // the package table's filter
	packageSort       int                 // the package table's order: sortByName, sortByDependents or sortBySize
	packageLimit      int                 // max rows shown in the package table before "Show more"
	packageLimitKey   string              // resets packageLimit when manager/tab/sort/filter changes
	// packageChosen are the packages checked for bulk actions, by manager path
	// and packageKey.
	packageChosen map[string]bool
	// pkgIcons caches decoded native package icons keyed by pkgmgr.PackageIconKey.
	// A nil value records a completed lookup that found no native icon.
	pkgIcons                  map[string]ui.ImageSource
	pkg                       packageManagerState
	terminalCustomOpen        bool                     // whether the custom terminal path input is expanded in Settings
	terminalCustomInput       string                   // custom terminal path being edited in Settings
	editorCustomOpen          bool                     // whether the custom editor path input is expanded in Settings
	editorCustomInput         string                   // custom editor path being edited in Settings
	gitTab                    int                      // the Git page's tab: installed, settings, PATH
	sshChecks                 map[string]sshCheckState // per-host ssh -T probe status
	gitProfile                gitProfileEditState      // inline editor for global user.name and user.email
	gitCreateSSH              gitCreateSSHDialog       // Create SSH key modal wizard
	gitPublishSSH             gitPublishSSHDialog      // Publish .pub key to GitHub / GitLab modal
	cppTab                    int                      // the C/C++ page's tab: installed, PATH
	modelsTab                 int                      // the local models page's tab: all, then an app each
	modelsFilter              string                   // the local models table's filter
	modelPull                 string                   // the name of the Ollama model to download
	modelPullOpen             bool                     // the dialog to download an Ollama model is open
	cliTab                    int                      // the CLI & clouds page's tab
	cliFilter                 string                   // the CLI & clouds table's filter
	cliShowHidden             bool                     // whether hidden CLIs are currently shown in the table
	cliShowAvailable          bool                     // whether uninstalled non-required CLIs are expanded on the All tab
	cloudAuth                 map[string]cloudAuthEntry
	cloudSwitch               cloudSwitchDialog
	cloudLogin                cloudLoginDialog
	kubeTab                   int    // the Kubernetes page's tab
	kubeFilter                string // the Kubernetes page's filter
	kubeNS                    kubeNamespaceDialog
	kubeChecks                map[string]kubeCheck
	cluster                   kubeClusterState
	engine                    dockerEngineState // the Docker engine page's
	issuePopover              string            // key of the open row issue popover; "" when none
	issuePopoverOn            bool
	kind                      kindCreateDialog
	kubeLink                  kubeLinkDialog
	kubeConfig                kubeConfigDialog
	kubeApply                 *kubeApplyDialog
	forwards                  []*portForward
	scriptRuns                []*scriptRun
	scriptLogsKey             string          // active project script log panel key; "" when closed
	scriptsExpanded           map[string]bool // project dirs with full script list expanded
	scriptFilter              string          // search filter in project's Scripts card
	scriptSourceFilter        string          // source file filter in project's Scripts card ("" = all)
	scriptFilterDir           string          // project dir scriptFilter belongs to
	portsTab                  int             // the Services & Ports page's quick filter: all, dev servers, docker, db, k8s
	portsFilter               string          // the Ports table's filter
	portsFilterQuery          string          // last ?filter= query applied to Ports
	portsRefreshing           bool
	portsRefreshPending       bool
	portsPaused               bool   // user paused live auto-refresh on Services & Ports
	portsBindFilter           int    // 0 = all, 1 = localhost, 2 = network
	portsProjectFilter        string // "" = all projects, else project dir
	portsSelectedKey          string // selected row key for Process Inspector ("port:..." or "fwd:...")
	expandedCmds              map[string]bool
	portsRefreshSeq           int
	portsLastRefresh          time.Time
	portsBusy                 bool   // a Docker container stop plan is being built on Ports
	portsErr                  string // last Docker container stop error on Ports
	projectTab                int    // the project detail page's tab: overview, services, ai, files
	projectTabDir             string // project dir the current projectTab belongs to
	instructionsQuery         string // the Instructions page's filter
	instructionsChosen        string // the project shown on the Instructions page
	instructionsShowAllGlobal bool   // show uninstalled agents without global instructions
	usageTab                  int    // the Usage page's period, by usagePeriods
	usageMetric               int    // the Usage page's metric: 0 cost, 1 tokens
	usageAgent                string // the Usage page's agent filter, "" for all
	usageAgentLabel           string
	usageProject              string // the Usage page's project filter, "" for all
	usageProjectLabel         string
	usageModel                string // the Usage page's model filter, "" for all
	usageCache                []usageSummaryCacheEntry
	mobileTab                 int                         // the mobile page's tab: all, then a group each
	mobileFilter              string                      // the mobile table's filter
	mobileDevices             []detect.MobileDevice       // merged static/live mobile devices
	mobileDevicesProbed       bool                        // live probe completed for current snapshot
	mobileDevicesBusy         bool                        // live device probe in flight
	mobileDevicesErr          string                      // last live probe error
	mobileDevicesSnap         *inventory.Snapshot         // snapshot last auto-probed for Mobile
	mobileDeviceBusy          map[string]string           // device ID -> "starting" | "stopping"
	flutterDoctor             *detect.FlutterDoctorResult // last on-demand flutter doctor run
	flutterDoctorBusy         bool                        // flutter doctor run in flight
	flutterDoctorExpanded     bool                        // show raw flutter doctor output
	editorsTab                int                         // the editors page's tab: all, extensions, commands
	editorsFilter             string                      // the editors table's filter
	changesTab                int                         // the What changed page's tab: all, added, updated, removed
	changesFilter             string                      // the What changed table's filter
	problemsTab               int                         // the Issues page's tab: all, then an area each
	problemsSeverity          int                         // the Issues page's severity filter: 0 all, 1 important, 2 info
	problemsFilter            string                      // the Issues table's filter
	problemsShowHidden        bool                        // whether the hidden issues list is expanded on the Issues page
	settingsTab               int                         // active Settings tab: general, tray, projects, data
	cleanupExcludeInput       string                      // new $HOME exclusion path being typed in Settings
	shownSettingsNotice       string                      // last SettingsNotice emitted as a toast
	shownSettingsError        string                      // last SettingsError emitted as a toast
	cleanupTab                int                         // the Cleanup page's tab: all, then a group each
	cleanupAge                int                         // age filter: 0 any, 1 >30d, 2 >90d, 3 >180d
	cleanupSort               int                         // sort order: 0 largest first, 1 oldest first
	cleanupFilter             string                      // the Cleanup table's filter
	// cleanupChoice is what the user checked or unchecked on the Cleanup
	// page, by candidateKey; the others are as Hearth offers them.
	cleanupChoice map[string]bool
	// cleanupProjectOpen records explicit expand/collapse state for project
	// buckets on the Cleanup page, keyed by project root directory.
	cleanupProjectOpen map[string]bool
	updatesTab         int    // the Updates page's tab: all, versions, packages
	updatesFilter      string // the Updates table's filter
	// updateChoice is what the user checked or unchecked on the Updates
	// page, by updateRow.key; the others are as Hearth offers them.
	updateChoice          map[string]bool
	databaseTab           int                        // the tab of the databases page shown
	databaseFilter        string                     // the databases table's filter
	databaseErr           string                     // last terminal launch error on the Databases page
	apiState              apiUIState                 // API client & HTTP/Webhook Inspector UI state
	forge                 forgeUIState               // GitHub & GitLab Hub live state
	databaseBusy          bool                       // a Docker database start/stop plan is being built
	dbPings               map[string]dbPingState     // last on-demand ping result per server key
	dockerTab             int                        // the tab of the Docker page shown
	dockerFilter          string                     // the Docker contexts table's filter
	bunTab                int                        // the tab of the Bun page shown
	goTab                 int                        // the tab of the Go page shown
	phpTab                int                        // the tab of the PHP page shown
	pythonTab             int                        // the tab of the Python page shown
	dotnetTab             int                        // the tab of the .NET page shown
	rubyTab               int                        // the tab of the Ruby page shown
	javaTab               int                        // the tab of the Java page shown
	rustTab               int                        // the tab of the Rust page shown
	rustToolchain         string                     // selected rustup toolchain for Targets/Components
	rustToolchainLabel    string                     // ui.Select label binding for rustToolchain
	rustToolchainInput    string                     // custom toolchain name or version to install via rustup
	rustTargetInput       string                     // custom target triple to add via rustup target add
	versionInput          map[string]*string         // custom version spec input per language page
	editorsExpanded       map[string]bool            // expanded extension/superseded lists on Editors page
	projectsTab           int                        // 0 all, 1 running, 2 attention
	projectFilter         string                     // the projects page's filter
	projectTerm           terminalDrawerState        // embedded container terminal drawer inside Project page
	projectLogDrawer      logDrawerState             // bottom log console drawer inside Project page
	projectLogs           *dockerLogState            // active Docker Compose logs stream for Project page
	projectLogsDir        string                     // project dir that owns projectLogs
	nestedScrolls         map[string]*ui.ScrollState // scroll states for nested scroll containment
	pageScrolls           map[string]*ui.ScrollState // scroll states for canvasScroll top hairlines
	projectGit            projectGitState            // Git branch picker popover & op status for Project detail
	projectVolumes        projectVolumesState        // Docker Compose volumes watch state for Project Environment tab
	overviewToolsAll      bool                       // whether Overview Tools grid is expanded beyond 8 items
	cleanupExcludedOpen   bool                       // whether Excluded folders popover is open on Cleanup page
	adding                *adding                    // the folder the add dialog shows; nil when closed
	addOpen               bool
	cloneForm             *cloneProjectState  // open Clone from Git dialog; nil when closed
	createForm            *createProjectState // open New project scaffold dialog; nil when closed
	workspaceDlg          *workspaceDialogState
	worktreesByDir        map[string][]projects.Worktree
	worktreesLoading      map[string]bool
	worktreesErr          map[string]string
	worktreeDlg           *newWorktreeState
	onboardingDlg         *onboardingState
	lastScaffoldFramework string // last chosen framework ID in New project dialog for this session
	laravelCLI            ops.LaravelCLIStatus
	laravelCLIProbed      bool
	laravelCLIProbing     bool
	licensesOpen          bool // the licenses dialog from Settings

	dockerTabsReady bool
	dockerLastCheck time.Time
	colimaResize    colimaResizeForm
	wslConfig       wslConfigForm
	wslDistro       wslDistroForm
	wslWebDownload  bool
	composeUp       composeUpUIState

	// The skills and MCP pages: the agent filtered by, "" for all; the
	// scope, as scopeSegments; the search; and the key of the one shown.
	agentSelected              string // selected agent ID in inline detail panel on /ai/agents
	skillAgent, mcpAgent       string
	skillScope, mcpScope       int
	skillProject               string
	skillGroupOpen             map[string]bool
	skillCreate                *skillCreateState
	skillQuery, mcpQuery       string
	skillChosen, mcpChosen     string
	skillFolder                skillFolder               // what was read of the skill shown
	skillFileChosen            string                    // relative path selected inside skillFolder
	skillFileCache             map[string]*skillFileRead // cached file reads keyed by dir+"\x00"+relPath
	skillImportOpen            bool                      // import-by-URL popover open on Skills header
	skillImportURL             string                    // GitHub/GitLab URL input on Skills page
	skillImportErr             string                    // validation error for skillImportURL
	mcpChecks                  map[string]mcpCheck       // last check of each MCP server declaration
	mcpCheckDecl               map[string]int            // chosen declaration index per MCP item key
	mcpCheckTab                map[string]int            // active result tab per MCP declKey: 0 tools, 1 resources, 2 prompts, 3 stderr
	mcpForm                    *mcpFormState             // open add/edit MCP server dialog; nil when none
	mcpProfileDlg              *mcpProfileDialogState    // open create/edit MCP profile dialog; nil when none
	modelSelected              string                    // selected model key ("engine:name") on Local Models page
	modelDetails               map[string]*modelDetailState
	usageBudgetOpen            bool
	usageBudgetDailyInput      string
	usageBudgetMonthlyInput    string
	usageBudgetErr             string
	tunnelDialogOpen           bool
	tunnelDialogPort           int
	tunnelDialogProjectPath    string
	tunnelDialogProjectName    string
	tunnelDialogTargetLabel    string
	tunnelDialogProvider       tunnel.Provider
	tunnelDialogErr            string
	domainFixedPortInputs      map[string]string
	quotasTab                  int                // 0 all, 1 in tray, 2 running low
	quotasSort                 int                // 0 custom, 1 least remaining, 2 soonest reset
	quotasSortLabel            string             // ui.Select label binding for quotasSort
	quotasHiddenOpen           bool               // whether the hidden providers restore popover is open
	resourcesProcTab           int                // 0 dev stack, 1 all processes
	resourcesProcGrouped       bool               // false = flat list, true = grouped by app
	resourcesProcSort          tableSort          // active column sort (default cpu desc)
	resourcesProcCatFilter     sysmon.DevCategory // active Dev-stack category filter (CatOther = none)
	resourcesProcShowAll       bool               // false = top 25, true = all matching rows
	resourcesProcExpanded      map[string]bool    // expanded app group keys in grouped mode
	resourcesProcQuery         string             // process table search query
	resourcesSelectedPID       int                // selected process PID for inline detail panel (0 = none)
	resourcesProcDetail        sysmon.ProcessDetail
	resourcesProcDetailLoading bool
	resourcesChartRange        int // 0 = 1m, 1 = 1h, 2 = 12h
	resourcesChartHover        int // hovered point index on CPU history chart (-1 = none)
	packageTapFilter           string
	brewDoctor                 *pkgmgr.BrewDoctorReport
	brewDoctorRunning          bool
	brewDoctorShowRaw          bool
	envVars                    []sysenv.InspectedEnvVar
	envVarsLoaded              bool
	envVarsLoading             bool
	envVarsSnap                *inventory.Snapshot
	envVarsTab                 int // 0 = all, 1 = secrets, 2 = tools
	envRevealedKey             string
	envRevealedTerm            string
	envRevealedGUI             string
	envRevealStop              func()
	storageUsageRequested      bool
	helpOpen                   bool   // whether the toolbar info help popover is open
	helpPage                   string // route path that owns the open help popover
	lastRoute                  string // previous route path for resetting transient popovers
	dbView                     dbViewerState
	dbConnDlg                  dbConnDialogState
	dbBackupDlg                dbBackupDialogState
	dbCreateDlg                dbCreateDialogState
	dbDropDlg                  dbDropDialogState
	dbExpandDlg                dbExpandDialogState
	WindowHidden               bool // true while main window is hidden in tray (pauses polling/streams)
	issuesCache                issuesMemo
	updatesCache               updatesMemo
	candidatesCache            candidatesMemo
	markdown                   markdown.Options
}

func (a *App) resetTransientPopovers() {
	a.composeUp.openKey = ""
	a.jspmUsedByOpen = ""
	a.quotasHiddenOpen = false
	a.cleanupExcludedOpen = false
	a.skillImportOpen = false
	a.projectGit.open = false
	a.issuePopoverOn = false
	a.issuePopover = ""
	a.dbView.serverSwitchOpen = false
	a.dbView.dbSwitchOpen = false
	a.dbView.quickJumpOpen = false
}

// NewApp returns the app showing the overview.
func NewApp() *App {
	a := &App{
		router: ui.NewRouter(overview.path), ThemeMode: "system", VersionLists: true, ShowInDock: true, QuotaNotifyLow: true, UsageBudgetNotify: true, Locale: "en", usageTab: 1,
		CommandTimeoutSec:     int(run.DefaultTimeout.Seconds()),
		PackageTimeoutSec:     int(run.DefaultPackageTimeout.Seconds()),
		resourcesProcSort:     tableSort{column: "cpu", desc: true},
		resourcesProcExpanded: map[string]bool{},
		resourcesChartHover:   -1,
		engine:                dockerEngineState{view: dockerContainers},
		pkg:                   packageManagerState{view: pkgViewPackages},
	}
	a.markdown.EnableFrontmatter()
	return a
}

// View builds the window: the sidebar and the page shown beside it.
func (a *App) View(c *ui.Context) {
	c.SetTheme(Theme(c.Theme()))
	if a.welcomeStep != 0 {
		a.welcome(c)
		return
	}
	a.syncCluster()
	a.syncDocker()
	a.syncDatabaseSession()
	a.syncProjectVolumes()
	a.syncPackages()
	a.syncDockerDetail(c)
	a.syncDockerLogs()
	a.syncHelmContent()
	a.syncCustomDefinitions()
	a.syncResourceYAML()
	a.syncSecrets(c)
	a.syncLogs()
	a.syncTerminals()
	a.syncForwardForm()
	a.syncEnvVars()
	a.syncStorageUsage()
	if len(a.usageCache) > 0 && a.usageCache[0].key.snapshot != a.Snapshot {
		a.usageCache = nil
	}
	curRoute := a.router.Path()
	if curRoute != a.lastRoute {
		if a.lastRoute != "" {
			a.resetTransientPopovers()
			a.evictLeftRouteCaches(a.lastRoute, curRoute)
		}
		a.lastRoute = curRoute
	}
	a.syncAPITrafficRecording(curRoute)
	if a.helpOpen && a.helpPage != curRoute {
		a.helpOpen = false
	}
	if !a.anyTerminalFocused() {
		c.OnShortcut(ui.Cmd, ui.KeyK, a.toggleSearch)
		if curRoute != dbViewPage {
			c.OnShortcut(ui.Cmd, ui.KeyR, a.Scan)
		}
	}
	c.OnShortcut(ui.Cmd, ui.KeyComma, func() { a.router.Push(settings.path) })
	if curRoute == kubeClusterPage {
		c.OnShortcut(ui.Cmd, ui.KeyJ, a.toggleClusterKinds)
		c.OnShortcut(ui.Cmd|ui.Shift, ui.KeyK, a.toggleContextSwitcher)
	}
	if curRoute == dbViewPage {
		a.registerDBViewShortcuts(c)
	}
	if curRoute == dockerEnginePage {
		switch {
		case a.engine.containers.logs != nil && !a.engine.term.focused && (a.op == nil || !a.op.open):
			c.OnShortcut(0, ui.KeyEscape, a.engine.containers.closeLogs)
		case a.engine.containers.detail.id != "" && !a.engine.term.focused && (a.op == nil || !a.op.open):
			c.OnShortcut(0, ui.KeyEscape, a.engine.containers.closeDetail)
		}
	}
	if curRoute == packagesManagerPage {
		switch {
		case a.pkg.managerOpen:
			c.OnShortcut(0, ui.KeyEscape, func() { a.pkg.managerOpen = false })
		case a.pkg.detailKey != "" && (a.op == nil || !a.op.open):
			c.OnShortcut(0, ui.KeyEscape, func() { a.pkg.detailKey = "" })
		case len(a.packageChosen) > 0 && (a.op == nil || !a.op.open):
			c.OnShortcut(0, ui.KeyEscape, func() { a.packageChosen = nil })
		}
	}
	if curRoute == kubeClusterPage {
		switch {
		case a.cluster.kindsOpen:
			c.OnShortcut(0, ui.KeyEscape, func() { a.cluster.kindsOpen = false })
		case a.cluster.logs != nil && !a.cluster.term.focused && (a.op == nil || !a.op.open):
			// Wherever the focus is, as the button that opened the log is gone.
			c.OnShortcut(0, ui.KeyEscape, a.closeLogs)
		case len(a.cluster.bulk.selected) > 0 && !a.cluster.term.focused && (a.op == nil || !a.op.open):
			c.OnShortcut(0, ui.KeyEscape, a.cluster.bulk.clear)
		}
	}
	if a.router.Path() == resourcesPage && a.resourcesSelectedPID != 0 && (a.op == nil || !a.op.open) {
		c.OnShortcut(0, ui.KeyEscape, a.clearSelectedProcess)
	}
	if a.router.Path() == "/ai/agents" && a.agentSelected != "" && (a.op == nil || !a.op.open) {
		c.OnShortcut(0, ui.KeyEscape, func() { a.agentSelected = "" })
	}
	if a.router.Path() == projectPage && !a.projectTerm.focused && (a.op == nil || !a.op.open) {
		dir := a.router.Query("dir")
		if a.activeProjectScriptLogs(dir) != nil {
			c.OnShortcut(0, ui.KeyEscape, func() { a.scriptLogsKey = "" })
		} else if a.projectLogs != nil && a.projectLogsDir == dir {
			c.OnShortcut(0, ui.KeyEscape, a.closeProjectLogs)
		}
	}
	if a.router.Path() == modelsPage && a.modelSelected != "" && !a.modelPullOpen && (a.op == nil || !a.op.open) {
		c.OnShortcut(0, ui.KeyEscape, func() { a.modelSelected = "" })
	}
	// A focused text field or interactive terminal types the slash; elsewhere
	// it goes to the page's filter.
	if !a.anyTerminalFocused() {
		c.OnShortcut(0, ui.KeySlash, func() { a.filterField.Focus(c) })
	}
	if a.planErr != "" {
		// Long enough to read, and closed sooner by its button.
		c.AddToast(ui.Toast{Title: a.planErr, Type: "error", Timeout: 10 * time.Second, Action: locales.OpClose(), OnAction: func() {}})
		a.planErr = ""
	}
	if a.notice != "" {
		c.Toast(a.notice)
		a.notice = ""
	}
	if a.SettingsError == "" {
		a.shownSettingsError = ""
	} else if a.SettingsError != a.shownSettingsError {
		c.AddToast(ui.Toast{Title: a.SettingsError, Type: "error", Timeout: 10 * time.Second, Action: locales.OpClose(), OnAction: func() {}})
		a.shownSettingsError = a.SettingsError
	}
	if a.SettingsNotice == "" {
		a.shownSettingsNotice = ""
	} else if a.SettingsNotice != a.shownSettingsNotice {
		c.Toast(a.SettingsNotice)
		a.shownSettingsNotice = a.SettingsNotice
	}
	c.SetMenuPresentation(ui.PopoverMenus)
	if c.Vibrancy() {
		c.Root().Background(ui.Transparent)
	}
	t := c.Theme()
	ui.Row(c).Fill().AlignItems(ui.Stretch).Background(Colors(t).Canvas).Children(func() {
		a.sidebar(c)
		a.router.View(c, func(r *ui.Route) {
			if r.Match(agentPage) {
				id := r.Query("id")
				r.Title(agentTitle(id))
				a.agentDetail(c, id)
				return
			}
			if r.Match(kubeClusterPage) {
				name := r.Query("context")
				r.Title(name)
				a.kubeClusterView(c, name)
				return
			}
			if r.Match(dockerEnginePage) {
				name := r.Query("context")
				r.Title(name)
				a.dockerEngineView(c, name)
				return
			}
			if r.Match(dbViewPage) {
				title := a.dbView.profile.Name
				if title == "" {
					title = locales.DatabasesTitle()
				}
				r.Title(title)
				a.dbViewerView(c)
				return
			}
			if r.Match(apiWorkspacePage) {
				title := a.apiState.activeSourceName
				if title == "" {
					title = locales.ApiWorkspaceTitle()
				}
				r.Title(title)
				a.apiWorkspaceView(c)
				return
			}
			if r.Match(apiInspectorPage) {
				r.Title(locales.ApiInspectorTitle())
				a.apiInspectorView(c)
				return
			}
			if r.Match(forgeHostPage) {
				hostID := r.Query("host")
				repo := r.Query("repo")
				title := locales.ForgeSectionTitle()
				if h, ok := store.FindForgeHost(a.ForgeHosts, hostID); ok {
					title = h.DisplayName()
				}
				if repo != "" {
					title = repo
				}
				r.Title(title)
				a.forgeHostView(c, hostID, repo, r.Query("tab"), r.Query("pr"))
				return
			}
			if r.Match(packagesManagerPage) {
				path := r.Query("path")
				title := locales.PackageManagersTitle()
				if m, ok := a.packageManagerByPath(path); ok && m.Name != "" {
					title = m.Name
				}
				r.Title(title)
				a.packagesManagerView(c, path)
				return
			}
			if r.Match(changesPage.path) {
				r.Title(changesPage.title())
				a.changesView(c, changesPage)
				return
			}
			if r.Match(projectPage) {
				dir := r.Query("dir")
				r.Title(filepath.Base(dir))
				a.project(c, dir)
				return
			}
			for _, p := range pages() {
				if r.Match(p.path) {
					r.Title(p.title())
					switch p.path {
					case settings.path:
						a.settingsPage(c)
					case setupPage:
						a.setupView(c)
					case "/tools/node":
						a.node(c, p)
					case "/tools/jspm":
						a.jspm(c, p)
					case resourcesPage:
						a.resourcesView(c, p)
					case pathPage:
						a.paths(c, p)
					case "/system/packages":
						a.packages(c, p)
					case "/tools/databases":
						a.databases(c, p)
					case apiPage:
						a.apiHubView(c, p)
					case gitPage:
						a.gitPageView(c, p)
					case cliPage:
						a.cliView(c, p)
					case kubePage:
						a.kubeView(c, p)
					case portsPage:
						if q := r.Query("filter"); q != a.portsFilterQuery {
							a.portsFilterQuery = q
							if q != "" {
								a.portsTab = 0
								a.portsFilter = q
							}
						}
						a.portsView(c, p)
					case instructionsPage:
						a.instructionsView(c, p)
					case usagePage:
						a.usageView(c, p)
					case quotasPage:
						a.quotasView(c, p)
					case mobilePage:
						a.mobileView(c, p)
					case editorsPage:
						a.editorsView(c, p)
					case cppPage:
						a.cppView(c, p)
					case modelsPage:
						a.modelsView(c, p)
					case "/tools/docker":
						a.docker(c, p)
					case "/tools/bun":
						a.bun(c, p)
					case "/tools/go":
						a.goPage(c, p)
					case "/tools/php":
						a.php(c, p)
					case "/tools/python":
						a.python(c, p)
					case "/tools/dotnet":
						a.dotnet(c, p)
					case "/tools/ruby":
						a.ruby(c, p)
					case "/tools/java":
						a.javaPage(c, p)
					case "/tools/rust":
						a.rust(c, p)
					case projectsPage.path:
						a.projectList(c, p)
					case cleanupPage:
						a.cleanupView(c, p)
					case updatesPage:
						a.updatesView(c, p)
					case problemsPage:
						a.problemsView(c, p)
					case overview.path:
						a.overviewPage(c, p)
					case "/ai/agents":
						a.agentsPage(c, p)
					case skillsPage:
						a.skillsPage(c, p)
					case mcpPage:
						a.mcpPageView(c, p)
					default:
						a.stub(c, p)
					}
					return
				}
			}
			r.Title(overview.title())
			a.overviewPage(c, overview)
		}).Grow(1).MinWidth(0).Background(Colors(t).Canvas)
	})
	a.addDialog(c)
	a.cloneDialog(c)
	a.createProjectDialog(c)
	a.workspaceDialogView(c)
	a.newWorktreeDialogView(c)
	a.onboardingDialogView(c)
	a.searchDialog(c)
	a.preparationView(c)
	a.colimaResizeDialog(c)
	a.wslConfigDialog(c)
	a.wslDistroDialog(c)
	a.dockerPullDialog(c)
	a.gitCreateSSHKeyDialog(c)
	a.operationView(c)
	a.blueprintDialogs(c)
	a.gitPublishSSHKeyDialog(c)
	a.globalInstructionsDialog(c)
	a.sharedInstructionsDialog(c)
	a.projectInstructionsCreateDialog(c)
	a.mcpFormDialog(c)
	a.mcpProfileDialog(c)
	a.skillDiffDialog(c)
	a.skillCreateDialog(c)
	a.usageBudgetDialog(c)
	a.tunnelShareDialog(c)
	a.dbConnectionDialog(c)
	a.dbBackupDialogView(c)
	a.dbCreateDBDialogView(c)
	a.dbDropDBDialogView(c)
	a.dbStagedSQLDialogView(c)
	a.dbSQLConfirmDialogView(c)
	a.dbExpandFieldDialogView(c)
	a.apiDialogsView(c)
	a.forgeDialogsView(c)
}

// evictLeftRouteCaches drops reloadable per-page caches when navigating away
// from heavy screens while the window stays open.
func (a *App) evictLeftRouteCaches(prev, cur string) {
	switch prev {
	case packagesManagerPage:
		if cur != packagesManagerPage {
			a.pkgIcons = nil
			a.pkg.tableCache = pkgTableMemo{}
		}
	case skillsPage:
		if cur != skillsPage {
			a.skillFileCache = nil
		}
	case instructionsPage:
		if cur != instructionsPage {
			a.globalPreviewCache = nil
		}
	case dbViewPage:
		if cur != dbViewPage {
			a.evictIdleDBViewCaches()
		}
	case kubeClusterPage:
		if cur != kubeClusterPage {
			a.cluster.cache = nil
		}
	case modelsPage:
		if cur != modelsPage {
			a.modelDetails = nil
		}
	case forgeHostPage, projectPage:
		if cur != forgeHostPage && cur != projectPage {
			a.stopForgeLiveStreams()
		}
	}
}

// ClearSkillCatalogCache drops the in-memory skill catalog cache.
func (a *App) ClearSkillCatalogCache() {
	a.skillCatalogCache = nil
}

// SetWindowHidden updates whether the main window is hidden in the system tray.
// Hiding stops Kubernetes/Docker watchers, log streams, and in-flight package
// icon loads (without closing interactive terminal sessions or wiping open
// views) and evicts reloadable UI caches so Go can return heap pages to the OS.
func (a *App) SetWindowHidden(hidden bool) {
	if a.WindowHidden == hidden {
		return
	}
	a.WindowHidden = hidden
	if hidden {
		a.syncCluster()
		a.syncDocker()
		a.syncProjectVolumes()
		a.syncLogs()
		a.syncDockerLogs()
		a.syncProjectLogs()
		a.syncPackages()
		a.pkgIcons = nil
		a.skillFileCache = nil
		a.skillCatalogCache = nil
		a.globalPreviewCache = nil
		a.usageCache = nil
		a.worktreesByDir = nil
		a.modelDetails = nil
		a.envVars = nil
		a.envVarsLoaded = false
		a.envVarsSnap = nil
		if a.Resources != nil && (len(a.Resources.Processes) > 0 || len(a.Resources.DevStack.Categories) > 0 || a.Resources.DevStack.ProcessCount > 0) {
			res := *a.Resources
			res.Processes = nil
			res.DevStack = sysmon.DevStackSummary{}
			a.Resources = &res
		}
		a.evictIdleDBViewCaches()
		a.cluster.cache = nil
		a.issuesCache = issuesMemo{}
		a.updatesCache = updatesMemo{}
		a.candidatesCache = candidatesMemo{}
		a.pkg.tableCache = pkgTableMemo{}
		return
	}
	if a.router != nil {
		a.syncCluster()
		a.syncDocker()
		a.syncProjectVolumes()
		a.syncLogs()
		a.syncDockerLogs()
		a.syncProjectLogs()
		a.syncPackages()
	}
}

// Scan starts a scan, as the header and the sidebar do, unless one is
// under way. It runs on the UI thread.
func (a *App) Scan() {
	if a.OnScan != nil && !a.Scanning {
		a.Scanning = true
		a.OnScan()
	}
}

// RestartScan starts a fresh scan even when one is already in flight, so
// changes like tray context switches are never overwritten by a stale scan.
func (a *App) RestartScan() {
	if a.OnScan != nil {
		a.Scanning = true
		a.OnScan()
	}
}

// stub is a page still to be built: its header and "Coming soon".
func (a *App) stub(c *ui.Context, p page) {
	ui.Column(c).Fill().Children(func() {
		a.header(c, p.title(), p.subtitle())
		ui.Column(c).Grow(1).Center().Gap(8).Children(func() {
			ui.Icon(c, mustIcon(p.icon)).Size(28, 28).TextColor(Colors(c.Theme()).TextFaint)
			ui.Text(c, locales.ComingSoon()).TextColor(c.Theme().TextMuted)
		})
	})
}

// header is the top of a page: its title and subtitle, and on the right
// its actions. It drags the window, and keeps clear of the window
// controls on Windows and Linux.
func (a *App) header(c *ui.Context, title, subtitle string) {
	a.headerWith(c, title, subtitle, headerExtras{})
}

// navEntry tracks a visited router location and its title for informative
// Back/Forward tooltips.
type navEntry struct {
	loc   string
	title string
}

// syncNavHistory keeps App's shadow stack aligned with ui.Router so historyNav
// can show the destination title in Back/Forward tooltips.
func (a *App) syncNavHistory() {
	if a.router == nil {
		return
	}
	loc := a.router.Location()
	title := a.router.Title()
	if len(a.navHistory) == 0 {
		a.navHistory = []navEntry{{loc: loc, title: title}}
		a.navIndex = 0
		return
	}
	if a.navIndex >= 0 && a.navIndex < len(a.navHistory) && a.navHistory[a.navIndex].loc == loc {
		if title != "" {
			a.navHistory[a.navIndex].title = title
		}
		return
	}
	if a.router.CanGoForward() && a.navIndex > 0 && a.navHistory[a.navIndex-1].loc == loc {
		a.navIndex--
		if title != "" {
			a.navHistory[a.navIndex].title = title
		}
		return
	}
	if a.navIndex+1 < len(a.navHistory) && a.navHistory[a.navIndex+1].loc == loc {
		a.navIndex++
		if title != "" {
			a.navHistory[a.navIndex].title = title
		}
		if !a.router.CanGoForward() {
			a.navHistory = a.navHistory[:a.navIndex+1]
		}
		return
	}
	if !a.router.CanGoBack() {
		a.navHistory = []navEntry{{loc: loc, title: title}}
		a.navIndex = 0
		return
	}
	a.navHistory = append(a.navHistory[:a.navIndex+1], navEntry{loc: loc, title: title})
	a.navIndex = len(a.navHistory) - 1
}

func (a *App) navHistoryTooltip(base string, delta int) string {
	idx := a.navIndex + delta
	if idx < 0 || idx >= len(a.navHistory) {
		return base
	}
	if title := a.navHistory[idx].title; title != "" {
		return base + " · " + title
	}
	return base
}

// headerExtras are what a page adds to its header: an optional clickable
// section root before the title, actions before/after, and an optional
// toolbar info popover for static help content.
type headerExtras struct {
	rootIcon               string
	rootLabel, rootTooltip string
	rootClick              func()
	before, after          func()
	help                   func()
}

// headerWith is header with the page's extras.
func (a *App) headerWith(c *ui.Context, title, subtitle string, x headerExtras) {
	t := c.Theme()
	pal := Colors(t)
	right := float32(28)
	if bar := c.TitleBar(); bar.Right > 0 {
		right = bar.Right + 12
	}
	ui.Row(c).Height(56).Shrink(0).AlignItems(ui.Center).Gap(8).Padding(0, right, 0, 20).
		DragWindow().Children(func() {
		a.historyNav(c)
		ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
			if x.rootClick != nil && x.rootLabel != "" {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					breadcrumbRoot(c, "header-root", x.rootIcon, x.rootLabel, x.rootTooltip, x.rootClick)
					pathSlash(c)
					ui.Text(c, title).FontSize(15).FontWeight(600).SingleLine()
				})
			} else {
				ui.Text(c, title).FontSize(15).FontWeight(600).SingleLine()
			}
			clippedTip(c, subtitle, "", 11.5, 0).TextColor(pal.TextFaint)
		})
		if x.before != nil {
			x.before()
		}
		if x.help != nil {
			a.helpInfoButton(c, a.router.Path(), x.help)
		}
		if x.after != nil {
			x.after()
		}
	})
}

// historyNav renders browser-like Back / Forward buttons wired to ui.Router,
// separated from the page title or breadcrumbs by a subtle vertical divider.
func (a *App) historyNav(c *ui.Context) {
	a.syncNavHistory()
	t := c.Theme()
	pal := Colors(t)
	canBack := a.router.CanGoBack()
	canFwd := a.router.CanGoForward()
	backTip := locales.NavBack()
	if canBack {
		backTip = a.navHistoryTooltip(backTip, -1)
	}
	fwdTip := locales.NavForward()
	if canFwd {
		fwdTip = a.navHistoryTooltip(fwdTip, +1)
	}
	ui.Row(c.Key("history-nav")).Gap(2).Padding(0, 2, 0, 0).Shrink(0).AlignItems(ui.Center).Children(func() {
		navBtn := func(key, icon, label, tooltip string, enabled bool, onClick func()) {
			b := ui.ButtonBase(c.Key(key)).Size(24, 24).Shrink(0).Radius(6).Center().
				Label(label).Tooltip(tooltip).Disabled(!enabled).OnClick(onClick)
			col := pal.TextFaint.Alpha(0.45)
			if enabled {
				col = t.TextMuted
				if b.Hovered() {
					b.Background(pal.Muted)
					col = t.Text
				}
			}
			b.Children(func() {
				ui.Icon(c, Icon(icon)).Size(16, 16).TextColor(col)
			})
		}
		navBtn("nav-back", "chevron-left", locales.NavBack(), backTip, canBack, a.router.Back)
		navBtn("nav-forward", "chevron-right", locales.NavForward(), fwdTip, canFwd, a.router.Forward)
		ui.Box(c.Key("history-divider")).Width(1).Height(16).Shrink(0).Margin(0, 2, 0, 6).Background(pal.Divider)
	})
}

// breadcrumbRoot renders a clickable section root pill at the start of a
// breadcrumb trail (e.g. "[icon] Docker › colima" or "[icon] Projects › hearth").
func breadcrumbRoot(c *ui.Context, key, icon, label, tooltip string, onClick func()) {
	t := c.Theme()
	pal := Colors(t)
	accLabel := tooltip
	if accLabel == "" {
		accLabel = label
	}
	b := ui.ButtonBase(c.Key(key)).Height(controlHeight).Padding(0, 8).Radius(8).
		AlignItems(ui.Center).Gap(6).Shrink(0).Label(accLabel).OnClick(onClick)
	if tooltip != "" && tooltip != label {
		b.Tooltip(tooltip)
	}
	bg := ui.Transparent
	col := t.Text.Alpha(0.82)
	if b.Hovered() {
		bg = pal.Muted
		col = t.Text
	}
	b.Background(bg)
	b.Children(func() {
		if icon != "" {
			iconOrLogo(c, icon, 16, col)
		}
		ui.Text(c, label).FontSize(13.5).FontWeight(500).TextColor(col).SingleLine()
	})
}

// helpInfoButton renders a toolbar-matched (i) button that toggles a floating
// help popover anchored below its trailing edge.
func (a *App) helpInfoButton(c *ui.Context, key string, content func()) {
	t := c.Theme()
	pal := Colors(t)
	open := a.helpOpen && a.helpPage == key
	btn := ui.Button(c.Key("help-info:"+key), "").Label(locales.HelpInfoLabel()).Tooltip(locales.HelpInfoLabel()).
		Size(controlHeight, controlHeight).Shrink(0).Padding(0).OnClick(func() {
		if a.helpOpen && a.helpPage == key {
			a.helpOpen = false
			return
		}
		a.helpPage = key
		a.helpOpen = true
	})
	iconCol := t.TextMuted
	if open {
		btn.Background(t.SurfacePressed).NoShadow()
		iconCol = t.Text
	}
	btn.Children(func() {
		ui.Icon(c, Icon("info")).Size(15, 15).TextColor(iconCol)
	})
	if a.helpPage == key {
		ui.PopoverBase(c.Key("help-popover:"+key), btn, &a.helpOpen, func(panel ui.Element) {
			panel.AttachTo(btn, ui.AnchorBottomEnd, ui.AnchorTopEnd).Margin(6, 0, 0, 0).
				Width(344).MaxHeight(520).Radius(12).Clip().
				Background(t.Surface).BorderWidth(1).BorderColor(pal.ControlBorder).
				Shadow(0, 10, 28, 0, ui.RGBA(0, 0, 0, 0.14)).Transition(menuMotion).
				Children(func() {
					ui.Scroll(c).Grow(1).Children(func() {
						ui.Column(c).Children(content)
					})
				})
		})
	}
}

// headerRefreshButton renders a compact toolbar-matched refresh icon button
// matching helpInfoButton, keeping page headers spacious in narrow windows
// and long translations while preserving tooltip and accessible label.
func headerRefreshButton(c *ui.Context, key, label string, busy, disabled bool, onClick func()) {
	t := c.Theme()
	btn := ui.Button(c.Key(key), "").Label(label).Tooltip(label).
		Size(controlHeight, controlHeight).Shrink(0).Padding(0).
		Disabled(disabled || busy).OnClick(onClick)
	iconCol := t.TextMuted
	if btn.Hovered() && !disabled && !busy {
		iconCol = t.Text
	}
	btn.Children(func() {
		spinIcon(c, "refresh-cw", 14, iconCol, busy)
	})
}

// headerPollingToggle renders the shared live/paused auto-refresh pill in page
// headers (Resources, Services & Ports), keeping a constant 1px border so hover
// never shifts adjacent controls.
func headerPollingToggle(c *ui.Context, key string, paused bool, text, a11yLabel, tooltip string, onClick func()) {
	t := c.Theme()
	pal := Colors(t)
	bg, fg, dot := pal.SuccessSoft, pal.SuccessText, t.Success
	if paused {
		bg, fg, dot = pal.Muted, t.TextMuted, pal.TextFaint
	}
	btn := ui.ButtonBase(c.Key(key)).Row().Height(controlHeight).Shrink(0).
		Padding(0, 10).Gap(6).Radius(8).AlignItems(ui.Center).
		Background(bg).BorderWidth(1).BorderColor(ui.Transparent).
		Label(a11yLabel).Tooltip(tooltip).
		OnClick(onClick)
	if btn.Hovered() {
		btn.BorderColor(pal.ControlBorder)
	}
	btn.Children(func() {
		ui.Box(c).Size(6, 6).Radius(3).Background(dot).Shrink(0)
		ui.Text(c, text).FontWeight(500).TextColor(fg).SingleLine()
	})
}

// headerStatusPill renders a unified 28px right-aligned status pill in page
// headers (matching headerPollingToggle). When clickable is true, it shows a
// hover/open border and a trailing chevron to signal an expandable details popover.
func headerStatusPill(c *ui.Context, key string, dot, bg, fg ui.Color, text, extra, tooltip string, open, clickable bool) ui.Element {
	pal := Colors(c.Theme())
	if !clickable {
		row := ui.Row(c.Key(key)).Height(controlHeight).Shrink(0).
			Padding(0, 10).Gap(6).Radius(8).AlignItems(ui.Center).
			Background(bg).BorderWidth(1).BorderColor(ui.Transparent)
		if tooltip != "" && tooltip != text {
			row.Tooltip(tooltip)
		}
		return row.Children(func() {
			if dot != ui.Transparent {
				ui.Box(c).Size(6, 6).Radius(3).Background(dot).Shrink(0)
			}
			ui.Text(c, text).FontSize(12).FontWeight(500).TextColor(fg).SingleLine()
		})
	}
	btn := ui.ButtonBase(c.Key(key)).Row().Height(controlHeight).Shrink(0).
		Padding(0, 9, 0, 10).Gap(6).Radius(8).AlignItems(ui.Center).
		Background(bg).BorderWidth(1).BorderColor(ui.Transparent).
		Label(text)
	if tooltip != "" && tooltip != text {
		btn.Tooltip(tooltip)
	}
	if open || btn.Hovered() {
		btn.BorderColor(pal.ControlBorder)
	}
	return btn.Children(func() {
		if dot != ui.Transparent {
			ui.Box(c).Size(6, 6).Radius(3).Background(dot).Shrink(0)
		}
		ui.Text(c, text).FontSize(12).FontWeight(500).TextColor(fg).SingleLine()
		if extra != "" {
			ui.Text(c, extra).FontSize(11).FontWeight(500).TextColor(fg).SingleLine()
		}
		ui.Icon(c, Icon("chevron-down")).Size(11, 11).TextColor(fg).Shrink(0)
	})
}

// headerFreshness renders a quiet toolbar status label (dot or spinner + text)
// beside headerRefreshButton on pages whose freshness previously occupied a KPI
// cell (Updates, Cleanup).
func headerFreshness(c *ui.Context, busy bool, text string) {
	if text == "" && !busy {
		return
	}
	t := c.Theme()
	pal := Colors(t)
	ui.Row(c).Gap(6).AlignItems(ui.Center).Shrink(0).Padding(0, 4).Children(func() {
		if busy {
			ui.Spinner(c).Size(11, 11).TextColor(pal.Info)
			ui.Text(c, text).FontSize(11.5).TextColor(pal.InfoText).SingleLine()
			return
		}
		ui.Box(c).Size(6, 6).Radius(3).Background(t.Success)
		ui.Text(c, text).FontSize(11.5).TextColor(pal.TextFaint).SingleLine()
	})
}

// helpSection renders one titled group inside a help popover.
func helpSection(c *ui.Context, title, aside string, first bool, rows func()) {
	t := c.Theme()
	pal := Colors(t)
	hdr := ui.Row(c).Gap(8).Padding(8, 14).AlignItems(ui.Center).Background(t.Background)
	if !first {
		hdr.BorderWidth(1, 0, 1, 0).BorderColor(pal.Line)
	} else {
		hdr.BorderWidth(0, 0, 1, 0).BorderColor(pal.Line)
	}
	hdr.Children(func() {
		ui.Text(c, strings.ToUpper(title)).Grow(1).FontSize(10.5).FontWeight(600).TextColor(pal.TextFaint).SingleLine()
		if aside != "" {
			ui.Text(c, aside).Font(FontMono).FontSize(10.5).TextColor(pal.TextFaint).SingleLine()
		}
	})
	ui.Column(c).Children(rows)
}

// helpRow renders one explanatory item inside a helpSection.
func helpRow(c *ui.Context, title, caption string, first bool) {
	pal := Colors(c.Theme())
	row := ui.Column(c).Gap(2).Padding(9, 14)
	if !first {
		row.BorderWidth(1, 0, 0, 0).BorderColor(pal.Line)
	}
	row.Children(func() {
		if title != "" {
			ui.Text(c, title).FontSize(13).FontWeight(500).Wrap()
		}
		if caption != "" {
			txt := ui.Text(c, caption).Wrap()
			if title == "" {
				txt.FontSize(12).TextColor(c.Theme().TextMuted)
			} else {
				txt.FontSize(11.5).TextColor(pal.TextFaint)
			}
		}
	})
}

var (
	logoOnce sync.Once
	// logo is the app icon in the sidebar, decoded once.
	logo ui.ImageSource
)

// vibrantIsland punches a rounded transparent hole through the opaque window
// canvas so the OS vibrancy material shows strictly inside the sidebar island,
// then layers a soft warm veil over it to keep Hearth's palette and contrast.
type vibrantIsland struct {
	tint     ui.Color
	fallback ui.Color
}

func (v vibrantIsland) PaintMaterial(p *ui.Painter, box ui.Rect, radii [4]float32) {
	if p.Preferences().ReduceTransparency {
		p.FillRadii(box, radii, v.fallback)
		return
	}
	p.Hole(box, radii)
	if v.tint.A > 0 {
		p.FillRadii(box, radii, v.tint)
	}
}

// applyScrollEdgeFade masks the top and/or bottom edges of a scroll container
// with an alpha gradient so scrolled items dissolve cleanly into the backdrop
// (including OS vibrancy) without painting an opaque overlay.
func applyScrollEdgeFade(scroll ui.Element, st *ui.ScrollState, fadePx float32) {
	topK := min(max(st.Y, 0)/16, 1)
	botK := min(max(st.MaxY-st.Y, 0)/16, 1)
	if topK <= 0 && botK <= 0 {
		return
	}
	h := scroll.LayoutBounds().H
	if h <= 0 {
		h = 400
	}
	topFrac := min(fadePx/h, 0.14) * topK
	botFrac := min(fadePx/h, 0.14) * botK
	opaque := ui.RGB(0, 0, 0)
	stops := make([]ui.GradientStop, 0, 4)
	if topFrac > 0 {
		stops = append(stops,
			ui.GradientStop{Color: ui.Transparent, At: 0},
			ui.GradientStop{Color: opaque, At: topFrac},
		)
	} else {
		stops = append(stops, ui.GradientStop{Color: opaque, At: 0})
	}
	if botFrac > 0 {
		stops = append(stops,
			ui.GradientStop{Color: opaque, At: 1 - botFrac},
			ui.GradientStop{Color: ui.Transparent, At: 1},
		)
	} else {
		stops = append(stops, ui.GradientStop{Color: opaque, At: 1})
	}
	scroll.MaskLinearGradient(ui.LinearGradient{Angle: 180, Stops: stops})
}

// sidebar is the navigation: the logo, the pages by section, and settings
// with the scan status at the bottom, rendered as a floating rounded island.
func (a *App) sidebar(c *ui.Context) {
	t := c.Theme()
	pal := Colors(t)
	vibrant := c.Vibrancy()
	side := ui.Column(c.Key("sidebar-island")).Width(240).Shrink(0).
		Margin(8, 0, 8, 8).Padding(0, 12, 12, 10).
		Radius(12).Clip().BorderWidth(1)
	if vibrant {
		side.Material(vibrantIsland{tint: pal.SidebarTint, fallback: pal.Sidebar}).
			BorderColor(pal.SidebarGlassBorder).
			InsetShadow(0, 1, 0, 0, pal.SidebarSheen)
	} else {
		side.Background(pal.Sidebar).BorderColor(pal.Divider)
	}
	side.Children(func() {
		// macOS puts the traffic lights inside the sidebar island's top
		// corner; Windows and Linux put their window buttons over the header.
		if bar := c.TitleBar(); bar.Left > 0 {
			ui.Box(c).Height(44).Shrink(0).DragWindow()
		} else {
			ui.Box(c).Height(12).Shrink(0).DragWindow()
		}
		brand(c, a.Machine)
		a.searchButton(c)
		scrollState := a.pageScrollState("sidebar-nav-scroll")
		scroll := ui.Scroll(c.Key("sidebar-nav-scroll")).TrackScroll(scrollState).Grow(1).MinHeight(0).Margin(0, -12, 0, 0)
		applyScrollEdgeFade(scroll, scrollState, 24)
		scroll.Children(func() {
			navCol := ui.Column(c.Key("sidebar-nav")).Gap(1).Padding(0, 12, 0, 0)
			navCol.Children(func() {
				var activeEl ui.Element
				var hasActive bool
				trackActive := func(e ui.Element) bool {
					activeEl = e
					hasActive = true
					return canSlideIndicator(navCol, e)
				}
				a.item(c, overview, nil, trackActive)
				a.item(c, projectsPage, func() {
					if len(a.Projects) > 0 {
						ui.Text(c, strconv.Itoa(len(a.Projects))).FontSize(11).TextColor(pal.TextFaint).SingleLine()
					}
				}, trackActive)
				a.item(c, problemsNav, a.pageEnd(c, problemsNav), trackActive)
				a.item(c, updatesNav, a.pageEnd(c, updatesNav), trackActive)
				for _, s := range sections {
					collapsed := a.isSidebarSectionCollapsed(s.id)
					var alertColor ui.Color
					if collapsed {
						alertColor = a.sidebarSectionAlert(c, s.id)
					}
					a.collapsibleSectionHeader(c, s.id, s.title(), collapsed, alertColor)
					if collapsed {
						continue
					}
					for _, p := range s.pages {
						end := a.pageEnd(c, p)
						if a.missing(p) {
							end = notInstalled(c)
						}
						a.item(c, p, end, trackActive)
					}
				}
				missing := a.languages(c, trackActive)
				a.notFound(c, missing, trackActive)
				if hasActive {
					pillBg := pal.AccentSoft
					if vibrant {
						pillBg = pal.AccentSoft.Alpha(0.88)
					}
					slidingIndicator(c, "sidebar-nav", navCol, activeEl, 0, func(pill ui.Element) {
						pill.Radius(8).Background(pillBg)
					})
				}
			})
		})
		ui.Box(c).Height(1).Shrink(0).Margin(10, 0, 4, 0).Background(pal.Line)
		a.item(c, settings, nil, nil)
		a.status(c)
	})
}

// pageEnd is what an item shows on its right: how many agents, skills or
// MCP servers were found on the AI pages', and the PATH's issues on its.
func (a *App) pageEnd(c *ui.Context, p page) func() {
	n := 0
	switch p.path {
	case problemsPage:
		return a.problemsEnd(c)
	case updatesPage:
		return a.updatesEnd(c)
	case cleanupPage:
		return a.cleanupEnd(c)
	case "/ai/agents":
		n = len(a.foundAgents())
	case cliPage:
		n = a.cliCount()
	case mobilePage:
		n = a.mobileCount()
	case editorsPage:
		n = len(a.editorsState().Editors)
	case modelsPage:
		n = a.modelCount()
	case skillsPage:
		n = len(a.allSkills())
	case instructionsPage:
		n = a.projectsWithInstructions()
	case mcpPage:
		n = len(a.configuredMCPItems())
	case apiPage:
		n = len(a.apiSources())
	case quotasPage:
		if a.Quotas != nil {
			if low := a.Quotas.LowCount(c.Now()); low > 0 {
				return func() {
					ui.Text(c, strconv.Itoa(low)).FontSize(11).FontWeight(500).TextColor(Colors(c.Theme()).DangerText).SingleLine()
				}
			}
			n = a.Quotas.ConnectedCount()
		}
	case "/tools/docker", "/tools/databases":
		for _, is := range a.visibleRawIssues(a.issues(c)) {
			if issuePage(is) == p.path {
				return func() { ui.Box(c).Size(6, 6).Radius(3).Background(c.Theme().Warning) }
			}
		}
		if p.path == "/tools/databases" {
			n = len(inventory.DatabaseServers(a.Snapshot))
		} else if a.dockerAnswers() {
			// The engine Docker goes to answers.
			return func() { ui.Box(c).Size(6, 6).Radius(3).Background(c.Theme().Success) }
		}
	case resourcesPage:
		if a.Resources != nil {
			pct := fmt.Sprintf("%.0f%%", math.Round(a.Resources.CPU.Total))
			return func() {
				ui.Text(c, pct).Font(FontMono).FontSize(11).TextColor(Colors(c.Theme()).TextFaint).SingleLine()
			}
		}
	case pathPage:
		return a.issueCount(c)
	case kubePage:
		// kubectl's context, as the design has it.
		if cur := kubeCurrent(a.cliState()); cur != nil {
			return func() {
				ui.Text(c, cur.Name).FontSize(11).TextColor(Colors(c.Theme()).TextFaint).SingleLine().MaxWidth(110)
			}
		}
	case gitPage:
		// The version the terminal runs, as the languages show theirs.
		if v := a.version("git"); v != "" {
			return func() {
				ui.Text(c, v).Font(FontMono).FontSize(11).TextColor(Colors(c.Theme()).TextFaint).SingleLine()
			}
		}
	}
	if n == 0 {
		return nil
	}
	return func() {
		ui.Text(c, strconv.Itoa(n)).FontSize(11).TextColor(Colors(c.Theme()).TextFaint).SingleLine()
	}
}

// issueCount shows how many problematic entries the PATH has; nil for none.
func (a *App) issueCount(c *ui.Context) func() {
	if a.Snapshot == nil {
		return nil
	}
	return warningCount(c, pathProblemCount(a.Snapshot.TerminalPath, a.Snapshot.GUIPath))
}

// status tells when the computer was last checked, with a button that
// checks it again.
func (a *App) status(c *ui.Context) {
	t := c.Theme()
	pal := Colors(t)
	dot, text := pal.TextFaint, locales.NotChecked()
	switch {
	case a.Scanning:
		dot, text = pal.Info, locales.Checking()
	case a.Snapshot != nil:
		dot, text = t.Success, checked(c, a.Snapshot.Taken, a.WindowHidden)
	}
	ui.Row(c).Gap(3).AlignItems(ui.Center).Padding(2, 0, 0, 4).Children(func() {
		// The status opens what the checks changed.
		status := ui.ButtonBase(c.Key("changes")).Row().Grow(1).MinWidth(0).Gap(5).AlignItems(ui.Center).Radius(6).
			Label(locales.ChangesTitle()).Tooltip(locales.ChangesTitle() + " · " + text).OnClick(func() { a.router.Push(changesPage.path) })
		textColor := pal.TextFaint
		if status.Hovered() {
			textColor = t.TextMuted
		}
		status.Children(func() {
			ui.Box(c).Size(6, 6).Radius(3).Shrink(0).Background(dot)
			ui.Text(c, text).FontSize(11).TextColor(textColor).Grow(1).MinWidth(0).SingleLine()
		})
		icon, mode := themeLook(a.ThemeMode)
		theme := ui.ButtonBase(c.Key("theme")).Size(22, 24).Radius(6).Center().Shrink(0).
			Label(locales.ThemeButton(mode)).Tooltip(locales.ThemeButton(mode)).
			OnClick(func() { a.ThemeMode = nextTheme(a.ThemeMode); a.savePreferences() })
		hoverBg := pal.SidebarHover
		if c.Vibrancy() {
			hoverBg = pal.SidebarGlassHover
		}
		if theme.Hovered() {
			theme.Background(hoverBg)
		}
		theme.Children(func() {
			ui.Icon(c, Icon(icon)).Size(12.5, 12.5).TextColor(pal.TextFaint)
		})
		again := ui.ButtonBase(c.Key("scan-again")).Size(22, 24).Radius(6).Center().Shrink(0).
			Label(locales.Scan()).Tooltip(locales.Scan() + " · " + ui.ShortcutText(ui.Cmd, ui.KeyR)).Disabled(a.OnScan == nil || a.Scanning).OnClick(a.Scan)
		if again.Hovered() {
			again.Background(hoverBg)
		}
		again.Children(func() { spinIcon(c, "refresh-cw", 12, pal.TextFaint, a.Scanning) })
	})
}

// themeLook is the icon of the appearance mode and its name.
func themeLook(mode string) (icon, name string) {
	switch mode {
	case "light":
		return "sun", locales.SettingsLight()
	case "dark":
		return "moon", locales.SettingsDark()
	}
	return "sun-moon", locales.SettingsSystem()
}

// nextTheme is the appearance after mode, as the sidebar's button turns
// through them: system, light, dark.
func nextTheme(mode string) string {
	switch mode {
	case "system":
		return "light"
	case "light":
		return "dark"
	}
	return "system"
}

// checked says how long ago taken was, and asks for a frame when the text
// would change while the window is visible.
func checked(c *ui.Context, taken time.Time, hidden bool) string {
	ago := max(c.Now().Sub(taken), 0)
	switch {
	case ago < time.Minute:
		if !hidden {
			c.After(time.Minute - ago)
		}
		return locales.CheckedJustNow()
	case ago < time.Hour:
		if !hidden {
			c.After(time.Minute - ago%time.Minute)
		}
		return locales.CheckedMinutesAgo(int(ago / time.Minute))
	case ago < 24*time.Hour:
		if !hidden {
			c.After(time.Hour - ago%time.Hour)
		}
		return locales.CheckedHoursAgo(int(ago / time.Hour))
	}
	return locales.CheckedOn(taken)
}

// liveFreshness formats freshness timestamps for live views (Docker/Kubernetes)
// on coarse 10s / 1m intervals instead of scheduling 1 Hz full-window redraws.
func liveFreshness(c *ui.Context, taken time.Time, hidden bool) string {
	const step = 10 * time.Second
	since := max(c.Now().Sub(taken), 0)
	switch {
	case since < step:
		if !hidden {
			c.After(step - since)
		}
		return locales.CheckedJustNow()
	case since < time.Minute:
		if !hidden {
			c.After(step - since%step)
		}
		return locales.KubeClusterFresh(int(since/step) * 10)
	default:
		return checked(c, taken, hidden)
	}
}

// languages is the "Languages & runtimes" section: the languages found
// and the page shown if it is another one. It returns the rest, which
// notFound lists.
func (a *App) languages(c *ui.Context, trackActive func(ui.Element) bool) []page {
	var shown []language
	var rest []page
	for _, l := range slices.SortedFunc(slices.Values(languages), func(x, y language) int { return a.byTitle(x.title(), y.title()) }) {
		if a.version(l.id) != "" || within(a.router.Path(), l.path) {
			shown = append(shown, l)
		} else {
			rest = append(rest, l.page)
		}
	}
	if len(shown) == 0 {
		return rest
	}
	collapsed := a.isSidebarSectionCollapsed("languages")
	a.collapsibleSectionHeader(c, "languages", locales.SectionLanguages(), collapsed, ui.Color{})
	if collapsed {
		return rest
	}
	pal := Colors(c.Theme())
	for _, l := range shown {
		v := a.version(l.id)
		if v == "" {
			a.item(c, l.page, notInstalled(c), trackActive)
			continue
		}
		a.item(c, l.page, func() {
			ui.Text(c, v).Font(FontMono).FontSize(11).TextColor(pal.TextFaint).SingleLine()
		}, trackActive)
	}
	return rest
}

// notInstalled is the end of an item whose tool the scan did not find.
func notInstalled(c *ui.Context) func() {
	return func() {
		ui.Icon(c, Icon("plus")).Size(14, 14).TextColor(Colors(c.Theme()).TextFaint).Tooltip(locales.NotInstalledHint())
	}
}

// missing reports that the last scan found nothing a tool page p shows,
// so the sidebar marks it with "+" instead of a count. Pages that always
// have something to show, and every page before a scan, are never missing.
func (a *App) missing(p page) bool {
	if a.Snapshot == nil {
		return false
	}
	switch p.path {
	case "/tools/docker":
		if a.version("docker") != "" {
			return false
		}
		st, _ := a.Snapshot.Tool("docker")
		return st.Docker == nil || !slices.ContainsFunc(st.Docker.Engines, func(e inventory.DockerEngine) bool { return e.Path != "" })
	case kubePage:
		_, ok := cliCopy(a.cliState(), "kubectl")
		return !ok
	case "/tools/databases":
		return len(inventory.DatabaseServers(a.Snapshot)) == 0 && len(a.DatabaseProfiles) == 0
	case cliPage:
		return a.cliCount() == 0
	case gitPage:
		return a.version("git") == "" && len(a.ForgeHosts) == 0
	case "/tools/jspm":
		return a.jsCount() == 0
	case editorsPage:
		return len(a.editorsState().Editors) == 0
	case mobilePage:
		return !a.mobileFound()
	case modelsPage:
		return len(a.modelApps()) == 0
	}
	return false
}

// dockerAnswers reports that the engine of Docker's selected context
// answered the last scan.
func (a *App) dockerAnswers() bool {
	st, _ := a.Snapshot.Tool("docker")
	return st.Docker != nil && slices.ContainsFunc(st.Docker.Contexts, func(ctx inventory.DockerContext) bool {
		return ctx.Name == st.Docker.Selected && ctx.Status == "available"
	})
}

// notFound is the "Not found" item at the end of the sections: it opens
// the languages the scan did not find.
func (a *App) notFound(c *ui.Context, rest []page, trackActive func(ui.Element) bool) {
	if len(rest) == 0 {
		return
	}
	pal := Colors(c.Theme())
	ui.Box(c).Height(8).Shrink(0)
	more := ui.ButtonBase(c.Key("not-found")).Expanded(a.notFoundOpen).Height(30).Shrink(0).Gap(9).Padding(0, 8).Radius(8).AlignItems(ui.Center)
	if more.Hovered() {
		more.Background(pal.SidebarHover)
	}
	more.Children(func() {
		ui.Icon(c, Icon("layers")).Size(16, 16).TextColor(pal.TextFaint)
		ui.Text(c, locales.NotFoundSection()).FontSize(13).TextColor(pal.TextFaint).Grow(1).SingleLine()
		ui.Text(c, strconv.Itoa(len(rest))).FontSize(11).TextColor(pal.TextFaint).SingleLine()
		chevron := "chevron-right"
		if a.notFoundOpen {
			chevron = "chevron-down"
		}
		ui.Icon(c, Icon(chevron)).Size(14, 14).TextColor(pal.TextFaint)
	})
	if more.Clicked() {
		a.notFoundOpen = !a.notFoundOpen
	}
	if a.notFoundOpen {
		ui.Column(c.Key("not-found-pages")).Gap(1).Shrink(0).Transition(rowMotion).Children(func() {
			for _, p := range rest {
				a.item(c, p, notInstalled(c), trackActive)
			}
		})
	}
}

// version is the sidebar's version of a tool the last scan found, as
// 22.12: the one the terminal runs, else the first known; "…" when its
// version is unknown, and "" when the scan found no copy but stubs.
func (a *App) version(tool string) string {
	if a.Snapshot == nil {
		return ""
	}
	st, _ := a.Snapshot.Tool(tool)
	if !slices.ContainsFunc(st.Installations, func(in inventory.Installation) bool { return !in.Stub }) {
		return ""
	}
	v := ""
	if i := inventory.TerminalCopy(st.Installations); i >= 0 {
		v = st.Installations[i].Version
	}
	for _, in := range st.Installations {
		if v == "" {
			v = in.Version
		}
	}
	if v == "" {
		return "…"
	}
	if major, rest, ok := strings.Cut(v, "."); ok {
		minor, _, _ := strings.Cut(rest, ".")
		return major + "." + minor
	}
	return v
}

// item is a sidebar entry going to page p; it stands out while p is
// shown. end, if not nil, builds what shows on its right.
func (a *App) item(c *ui.Context, p page, end func(), trackActive func(ui.Element) bool) {
	t := c.Theme()
	pal := Colors(t)
	chosen := within(a.router.Path(), p.path)
	e := ui.ButtonBase(c.Key(p.path)).Transition(sidebarMotion).Height(30).Shrink(0).Gap(9).Padding(0, 8).Radius(8).AlignItems(ui.Center)
	iconColor := t.TextMuted
	textColor := t.Text.Alpha(0.78)
	switch {
	case chosen:
		if trackActive == nil || !trackActive(e) {
			bg := pal.AccentSoft
			if c.Vibrancy() {
				bg = bg.Alpha(0.88)
			}
			e.Background(bg)
		}
		iconColor = t.Accent
		textColor = t.Text
	case e.Hovered():
		bg := pal.SidebarHover
		if c.Vibrancy() {
			bg = pal.SidebarGlassHover
		}
		e.Background(bg)
		textColor = t.Text
	}
	e.Children(func() {
		ui.Icon(c, mustIcon(p.icon)).Size(16, 16).TextColor(iconColor)
		ui.Text(c, p.title()).FontSize(13).FontWeight(500).TextColor(textColor).Grow(1).SingleLine()
		if end != nil {
			end()
		}
	})
	if e.Clicked() {
		if !chosen {
			a.router.Push(a.entryPath(p.path))
			switch p.path {
			case quotasPage:
				a.maybeRefreshQuotasOnOpen()
			case resourcesPage:
				a.maybeRefreshResourcesOnOpen()
			}
		} else if a.router.Path() != p.path {
			a.router.Push(p.path)
		}
	}
}

func (a *App) isSidebarSectionCollapsed(id string) bool {
	return slices.Contains(a.SidebarCollapsed, id)
}

func (a *App) toggleSidebarSection(id string) {
	if a.isSidebarSectionCollapsed(id) {
		a.SidebarCollapsed = slices.DeleteFunc(slices.Clone(a.SidebarCollapsed), func(s string) bool { return s == id })
	} else {
		a.SidebarCollapsed = append(slices.Clone(a.SidebarCollapsed), id)
	}
	a.savePreferences()
}

// sidebarSectionAlert returns a status dot color when a collapsed sidebar
// section contains an active warning or danger signal.
func (a *App) sidebarSectionAlert(c *ui.Context, id string) ui.Color {
	t := c.Theme()
	switch id {
	case "infra":
		for _, is := range a.visibleRawIssues(a.issues(c)) {
			if p := issuePage(is); p == "/tools/docker" || p == "/tools/databases" {
				return t.Warning
			}
		}
	case "ai":
		if a.Quotas != nil && a.Quotas.LowCount(c.Now()) > 0 {
			return t.Danger
		}
	case "system":
		if a.Snapshot != nil && pathProblemCount(a.Snapshot.TerminalPath, a.Snapshot.GUIPath) > 0 {
			return t.Warning
		}
	}
	return ui.Color{}
}

func (a *App) collapsibleSectionHeader(c *ui.Context, id, title string, collapsed bool, alertColor ui.Color) {
	t := c.Theme()
	pal := Colors(t)
	hdr := ui.ButtonBase(c.Key("section:"+id)).Row().Expanded(!collapsed).AlignItems(ui.Center).
		Gap(6).Margin(10, 0, 2, 0).Padding(3, 8).Radius(6).Label(title).
		OnClick(func() { a.toggleSidebarSection(id) })
	textColor := pal.TextFaint
	if hdr.Hovered() {
		textColor = t.TextMuted
	}
	hdr.Children(func() {
		ui.Text(c, title).Transition(sidebarMotion).FontSize(11).FontWeight(500).TextColor(textColor).Grow(1).MinWidth(0).SingleLine()
		if collapsed && alertColor.A > 0 {
			ui.Box(c).Size(6, 6).Radius(3).Shrink(0).Background(alertColor)
		}
		if collapsed {
			ui.Icon(c, Icon("chevron-right")).Size(12, 12).Shrink(0).TextColor(textColor)
		} else if hdr.Hovered() {
			ui.Icon(c, Icon("chevron-down")).Size(12, 12).Shrink(0).TextColor(textColor)
		}
	})
}

// brand is the logo, the app's name and the machine it looks at.
func brand(c *ui.Context, machine string) {
	logoOnce.Do(func() { logo, _ = ui.DecodeImage(resources.Logo) })
	pal := Colors(c.Theme())
	ui.Row(c).Gap(10).AlignItems(ui.Center).Padding(2, 8, 14, 8).Shrink(0).Children(func() {
		ui.Box(c).Size(28, 28).Radius(7).Clip().Shadow(0, 2, 6, 0, ui.Hex("#C2410C").Alpha(0.25)).Children(func() {
			ui.Image(c, logo).Size(28, 28)
		})
		ui.Column(c).Grow(1).MinWidth(0).Children(func() {
			ui.Text(c, "Hearth").FontSize(14).FontWeight(600).SingleLine()
			if machine != "" {
				ui.Text(c, machine).FontSize(11.5).TextColor(pal.TextFaint).SingleLine()
			}
		})
	})
}

// OpenSettings navigates the main window to Settings.
func (a *App) OpenSettings() { a.router.Push(settings.path) }

// OpenSettingsTab navigates the main window to Settings on a specific tab.
func (a *App) OpenSettingsTab(tab int) {
	if tab >= settingsTabGeneral && tab <= settingsTabData {
		a.settingsTab = tab
	}
	a.router.Push(settings.path)
}

// OpenUpdates navigates the main window to Updates.
func (a *App) OpenUpdates() { a.router.Push(updatesPage) }

// OpenDocker navigates the main window to Docker.
func (a *App) OpenDocker() { a.router.Push(dockerPage) }

// OpenDockerContainers opens the selected Docker engine directly on the
// Containers tab, or falls back to the Docker overview when unreachable.
func (a *App) OpenDockerContainers() {
	if a.Snapshot != nil {
		if st, ok := a.Snapshot.Tool("docker"); ok && st.Docker != nil && a.dockerAnswers() && a.dockerOpenable(st.Docker.Selected) {
			a.engine.view = 1
			a.router.Push(dockerEnginePath(st.Docker.Selected))
			return
		}
	}
	a.router.Push(dockerPage)
}

// TriggerColimaFromTray starts or stops the default Colima profile directly
// without opening the main window when safe. If confirmation or error display
// is needed, it navigates to the Docker page and invokes onNeedsWindow.
func (a *App) TriggerColimaFromTray(start bool, after func(), onNeedsWindow func()) {
	if a.Snapshot == nil || a.BuildPlan == nil {
		return
	}
	if a.op.running() {
		a.op.open = true
		if onNeedsWindow != nil {
			onNeedsWindow()
		}
		return
	}
	st, ok := a.Snapshot.Tool("docker")
	if !ok || st.Docker == nil || st.Docker.Colima == nil {
		return
	}
	var profile inventory.ColimaProfile
	found := false
	for _, p := range st.Docker.Colima.Profiles {
		if p.Name == "default" && p.Runtime == "docker" {
			profile = p
			found = true
			break
		}
	}
	if !found && start && len(st.Docker.Colima.Profiles) == 0 && st.Docker.Colima.Path != "" && !st.Docker.Colima.Unreadable {
		profile = inventory.ColimaProfile{Name: "default"}
		found = true
	}
	if !found {
		return
	}
	action := ops.ColimaStop
	if start {
		action = ops.ColimaStart
	}
	colima := *st.Docker.Colima
	a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
		return ops.ColimaPlan(run.Exec{}, env, colima, profile, action, ops.ColimaLimits{})
	}, func(p ops.Plan, err error) {
		if err != nil {
			a.planErr = err.Error()
			a.router.Push(dockerPage)
			if onNeedsWindow != nil {
				onNeedsWindow()
			}
			return
		}
		if !a.RunDirect(p, after) {
			a.router.Push(dockerPage)
			if onNeedsWindow != nil {
				onNeedsWindow()
			}
		}
	})
}

// OpenAgents navigates the main window to the AI Agents page.
func (a *App) OpenAgents() { a.router.Push("/ai/agents") }

// OpenMCP navigates the main window to the MCP Servers page.
func (a *App) OpenMCP() { a.router.Push("/ai/mcp") }

// OpenPorts navigates the main window to the Ports page.
func (a *App) OpenPorts() { a.router.Push(portsPage) }

// OpenProject navigates the main window to a project's page.
func (a *App) OpenProject(dir string) {
	a.scriptLogsKey = ""
	if dir == "" {
		a.router.Push("/projects")
		return
	}
	a.router.Push(projectPath(dir))
}

// OpenProjectServices navigates directly to a project's Run tab.
func (a *App) OpenProjectServices(dir string) {
	a.scriptLogsKey = ""
	if dir == "" {
		a.router.Push("/projects")
		return
	}
	a.projectTabDir = dir
	a.projectTab = 0
	a.router.Push(projectPath(dir))
}

// OpenProjectScriptLogs navigates to a project's Services tab with the given
// script's log drawer open.
func (a *App) OpenProjectScriptLogs(dir, source, name string) {
	a.OpenProjectServices(dir)
	a.openProjectScriptLogs(scriptRunKey(dir, source, name))
}

// OpenKube navigates the main window to the Kubernetes page.
func (a *App) OpenKube() { a.router.Push(kubePage) }

// OpenQuotas navigates the main window to the AI Quotas & limits page.
func (a *App) OpenQuotas() {
	a.router.Push(quotasPage)
	a.maybeRefreshQuotasOnOpen()
}

// OpenUsage navigates the main window to the AI Usage page.
func (a *App) OpenUsage() {
	a.router.Push(usagePage)
}

// IsQuotaHidden reports whether the user hid provider id on the Quotas page.
func (a *App) IsQuotaHidden(id aiquota.ProviderID) bool {
	return slices.Contains(a.QuotaHidden, string(id))
}

func (a *App) maybeRefreshQuotasOnOpen() {
	if a.RefreshQuotas == nil || a.QuotasRefreshing {
		return
	}
	if a.Quotas == nil || a.Quotas.CheckedAt.IsZero() || time.Since(a.Quotas.CheckedAt) >= aiquota.ActivePollInterval {
		a.RefreshQuotas(false)
	}
}

// ViewingQuotas reports whether the AI Quotas & limits page is currently open.
func (a *App) ViewingQuotas() bool { return a.router != nil && a.router.Path() == quotasPage }

// OpenResources navigates the main window to the System Resources page.
func (a *App) OpenResources() {
	a.router.Push(resourcesPage)
	a.maybeRefreshResourcesOnOpen()
}

func (a *App) maybeRefreshResourcesOnOpen() {
	if a.RefreshResources == nil {
		return
	}
	if a.Resources == nil || len(a.Resources.Processes) == 0 || time.Since(a.Resources.Taken) >= 2*time.Second {
		a.RefreshResources(true)
	}
}

// ViewingResources reports whether the System Resources page is currently open.
func (a *App) ViewingResources() bool { return a.router != nil && a.router.Path() == resourcesPage }

// ViewingOverview reports whether the Overview page is currently open.
func (a *App) ViewingOverview() bool { return a.router != nil && a.router.Path() == overview.path }

// IsTraySectionHidden reports whether the named tray popover section is hidden
// by user preferences ("resources", "services", "quotas", "contexts").
func (a *App) IsTraySectionHidden(id string) bool { return a.isTraySectionHidden(id) }

// NeedsLivePoll reports whether the currently visible page benefits from
// lightweight background polling (ports, dev servers, or AI agent radar).
func (a *App) NeedsLivePoll() bool {
	if a.router == nil {
		return false
	}
	switch a.router.Path() {
	case portsPage:
		return !a.portsPaused
	case "/ai/agents":
		return true
	case projectPage:
		return a.projectTab == 0 || a.projectTab == 1
	default:
		return false
	}
}

// TodayUsageCostUSD returns today's estimated API cost across all AI coding
// agents from cached local session usage (zero I/O).
func (a *App) TodayUsageCostUSD() float64 {
	if a.Snapshot == nil || len(a.Snapshot.Sessions) == 0 {
		return 0
	}
	return a.usageSummary(time.Now(), 7).today.cost
}

// UsageBudgetSpend returns estimated API-equivalent spend for today and for the
// current calendar month (zero I/O, from cached local session usage).
func (a *App) UsageBudgetSpend(now time.Time) (todayUSD, monthUSD float64) {
	if a.Snapshot == nil || len(a.Snapshot.Sessions) == 0 {
		return 0, 0
	}
	todayKey := now.Format(time.DateOnly)
	monthPrefix := now.Format("2006-01")
	for _, ss := range a.Snapshot.Sessions {
		for _, u := range ss.Usage {
			cost, ok := ai.Cost(u)
			if !ok || cost <= 0 {
				continue
			}
			if u.Day == todayKey {
				todayUSD += cost
			}
			if strings.HasPrefix(u.Day, monthPrefix) {
				monthUSD += cost
			}
		}
	}
	return todayUSD, monthUSD
}

// WaitingAgentsCount returns how many active AI sessions currently wait for
// user approval or input.
func (a *App) WaitingAgentsCount() int {
	n := 0
	for _, s := range a.RadarSessions {
		if s.Status == inventory.AgentStatusWaiting {
			n++
		}
	}
	return n
}

// RefreshPortsNow triggers an asynchronous lightweight refresh of listening
// ports and port-publishing Docker containers.
func (a *App) RefreshPortsNow() { a.refreshPortsNow() }

// PortsRefreshing reports whether a lightweight ports refresh is in flight.
func (a *App) PortsRefreshing() bool { return a.portsRefreshing }

// ClearPortsRefreshing clears the ports refresh spinner when a background
// refresh is canceled or times out before delivering a result.
func (a *App) ClearPortsRefreshing() {
	a.portsRefreshing = false
	a.portsRefreshPending = false
}

// ClearRadarRefreshing clears the radar refresh spinner when a background
// refresh is canceled or times out, and drains any coalesced pending refresh.
func (a *App) ClearRadarRefreshing() {
	a.RadarRefreshing = false
	if a.radarRefreshPending {
		a.radarRefreshPending = false
		a.RefreshRadarNow()
	}
}

// RefreshRadarNow triggers an asynchronous refresh of live AI agent sessions.
func (a *App) RefreshRadarNow() {
	if a.RefreshRadar == nil {
		return
	}
	if a.RadarRefreshing {
		a.radarRefreshPending = true
		return
	}
	a.RadarRefreshing = true
	a.RefreshRadar(func(sessions []inventory.ActiveAgentSession) {
		a.RadarRefreshing = false
		a.RadarSessions = sessions
		if a.radarRefreshPending {
			a.radarRefreshPending = false
			a.RefreshRadarNow()
		}
	})
}

// patchSnapshot applies a targeted in-memory update to a cloned copy of
// a.Snapshot without fooling an active operation into treating a partial patch
// as its post-operation full rescan.
func (a *App) patchSnapshot(mutate func(next *inventory.Snapshot)) {
	if a.Snapshot == nil {
		return
	}
	prev := a.Snapshot
	next := *prev
	mutate(&next)
	a.Snapshot = &next
	if a.op != nil && a.op.beforeSnapshot == prev {
		a.op.beforeSnapshot = a.Snapshot
	}
}

// ApplyToolState replaces or appends one tool's verified state in a.Snapshot.
func (a *App) ApplyToolState(st inventory.ToolState) {
	if st.Tool == "" || a.Snapshot == nil {
		return
	}
	a.patchSnapshot(func(next *inventory.Snapshot) {
		next.Tools = slices.Clone(next.Tools)
		if i := slices.IndexFunc(next.Tools, func(t inventory.ToolState) bool { return t.Tool == st.Tool }); i >= 0 {
			next.Tools[i] = st
		} else {
			next.Tools = append(next.Tools, st)
		}
	})
}

// ApplyPackageManager updates one package manager in a.Snapshot and keeps the
// cached online update overlay consistent with the verified package list.
func (a *App) ApplyPackageManager(m inventory.PackageManager) {
	if a.Snapshot == nil || (m.Path == "" && m.ID == "") {
		return
	}
	matchMgr := func(cur inventory.PackageManager) bool {
		if m.Path != "" {
			return cur.Path == m.Path
		}
		return cur.ID == m.ID
	}
	a.patchSnapshot(func(next *inventory.Snapshot) {
		next.Tools = slices.Clone(next.Tools)
		for i := range next.Tools {
			if next.Tools[i].Tool != "packages" {
				continue
			}
			mgrs := slices.Clone(next.Tools[i].PackageManagers)
			if j := slices.IndexFunc(mgrs, matchMgr); j >= 0 {
				mgrs[j] = m
			} else {
				mgrs = append(mgrs, m)
			}
			next.Tools[i].PackageManagers = mgrs
			return
		}
		next.Tools = append(next.Tools, inventory.ToolState{
			Tool:            "packages",
			PackageManagers: []inventory.PackageManager{m},
		})
	})

	if m.Path == "" {
		return
	}
	prev, hasOverlay := a.PackageUpdates[m.Path]
	if m.UpdatesKnown || m.ID == "winget" {
		if hasOverlay || m.ID == "winget" {
			if a.PackageUpdates == nil {
				a.PackageUpdates = map[string]inventory.PackageManager{}
			}
			overlay := m
			overlay.UpdatesKnown = true
			if overlay.UpdatesFetched.IsZero() {
				overlay.UpdatesFetched = time.Now()
			}
			a.PackageUpdates[m.Path] = overlay
		}
		return
	}
	if !hasOverlay {
		return
	}
	// Preserve cached online Available versions for untouched packages while
	// clearing stale badges for packages whose version changed or was removed.
	overlay := m
	overlay.Packages = slices.Clone(m.Packages)
	overlay.UpdatesKnown = prev.UpdatesKnown
	overlay.UpdatesFetched = prev.UpdatesFetched
	overlay.UpdateError = prev.UpdateError
	for i := range overlay.Packages {
		pkg := &overlay.Packages[i]
		j := slices.IndexFunc(prev.Packages, func(p inventory.SystemPackage) bool {
			return strings.EqualFold(p.Name, pkg.Name) && p.Architecture == pkg.Architecture
		})
		if j >= 0 && prev.Packages[j].Version == pkg.Version {
			pkg.Available = prev.Packages[j].Available
		}
	}
	a.PackageUpdates[m.Path] = overlay
}

// ApplyKubeConfig updates only Kubernetes context/file state in a.Snapshot
// without touching CLI tool versions or cloud contexts.
func (a *App) ApplyKubeConfig(ks detect.KubeSnapshot) {
	if a.Snapshot == nil {
		return
	}
	a.patchSnapshot(func(next *inventory.Snapshot) {
		next.Tools = slices.Clone(next.Tools)
		idx := slices.IndexFunc(next.Tools, func(t inventory.ToolState) bool { return t.Tool == "cli" })
		var cli inventory.CliState
		if idx >= 0 && next.Tools[idx].Cli != nil {
			cli = *next.Tools[idx].Cli
		}
		cli.KubeContexts = slices.Clone(ks.Contexts)
		cli.KubeFiles = slices.Clone(ks.Files)
		cli.KubeconfigSet = ks.KubeconfigSet
		var contexts []inventory.CliContext
		if ks.Current != nil {
			contexts = append(contexts, *ks.Current)
		}
		for _, c := range cli.Contexts {
			if c.Tool != "kubectl" {
				contexts = append(contexts, c)
			}
		}
		cli.Contexts = contexts
		if idx >= 0 {
			next.Tools[idx].Cli = &cli
		} else {
			next.Tools = append(next.Tools, inventory.ToolState{Tool: "cli", Cli: &cli})
		}
	})
}

// ApplyCloudContexts replaces non-kubectl cloud contexts (aws, gcloud, az) in
// a.Snapshot while preserving kubectl contexts and CLI versions.
func (a *App) ApplyCloudContexts(cloud []inventory.CliContext) {
	if a.Snapshot == nil {
		return
	}
	a.patchSnapshot(func(next *inventory.Snapshot) {
		next.Tools = slices.Clone(next.Tools)
		idx := slices.IndexFunc(next.Tools, func(t inventory.ToolState) bool { return t.Tool == "cli" })
		if idx < 0 || next.Tools[idx].Cli == nil {
			return
		}
		cli := *next.Tools[idx].Cli
		var contexts []inventory.CliContext
		for _, c := range cli.Contexts {
			if c.Tool == "kubectl" {
				contexts = append(contexts, c)
			}
		}
		contexts = append(contexts, cloud...)
		cli.Contexts = contexts
		next.Tools[idx].Cli = &cli
	})
}

// ApplyDockerSelected immediately updates the selected Docker context name in
// a.Snapshot after a confirmed context switch.
func (a *App) ApplyDockerSelected(selected string) {
	if a.Snapshot == nil || selected == "" {
		return
	}
	a.patchSnapshot(func(next *inventory.Snapshot) {
		next.Tools = slices.Clone(next.Tools)
		idx := slices.IndexFunc(next.Tools, func(t inventory.ToolState) bool { return t.Tool == "docker" })
		if idx < 0 || next.Tools[idx].Docker == nil {
			return
		}
		d := *next.Tools[idx].Docker
		d.Selected = selected
		next.Tools[idx].Docker = &d
	})
}

// ApplyAIState updates local AI skills and MCP servers in a.Snapshot.
func (a *App) ApplyAIState(skills []inventory.Skill, mcp []inventory.MCPServer, mcpErrs []string) {
	if a.Snapshot == nil {
		return
	}
	a.patchSnapshot(func(next *inventory.Snapshot) {
		next.Skills = slices.Clone(skills)
		next.MCP = slices.Clone(mcp)
		next.MCPErrs = slices.Clone(mcpErrs)
	})
}

func (a *App) refreshKubeConfigAfter() {
	if a.RefreshKubeConfig != nil {
		a.RefreshKubeConfig()
	}
}

func (a *App) refreshCloudAfter(tool string) {
	delete(a.cloudAuth, tool)
	if a.RefreshCloudContexts != nil {
		a.RefreshCloudContexts()
	}
}

func (a *App) refreshAIAfter() {
	if a.RefreshAI != nil {
		a.RefreshAI()
	}
}
