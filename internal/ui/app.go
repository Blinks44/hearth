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

	"github.com/egoist/mygo/style"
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
	"github.com/Blinks44/hearth/internal/sshhost"
	"github.com/Blinks44/hearth/internal/store"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/internal/sysmon"
	"github.com/Blinks44/hearth/internal/termbuf"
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
	sig appSignals

	searchOpen       *ui.Signal[bool]
	searchQuery      *ui.Signal[string]
	helpPopoverOpen  *ui.Signal[bool]
	headerStatusOpen *ui.Signal[bool]
	themeModeSig     *ui.Signal[string]
	notFoundOpenSig  *ui.Signal[bool]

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
	// Remote Servers (SSH) persisted profiles, locally parsed ~/.ssh/config entries, and active tunnels.
	ServerProfiles          []store.ServerProfile
	SSHConfigHosts          []sshhost.ConfigEntry
	SSHTunnels              []sshhost.TunnelInfo
	RefreshSSHConfig        func()
	SaveServerProfile       func(p store.ServerProfile, password, passphrase string, clearSecrets bool)
	DeleteServerProfile     func(id string)
	HasServerSecret         func(id string) bool
	CopyServerPassword      func(id string) (string, error)
	TestServerConnection    func(p store.ServerProfile, password, passphrase string, done func(fingerprint string, err error))
	TrustServerHostKey      func(knownHostsPath, authorizedLine string) error
	ConnectServer           func(p store.ServerProfile, password, passphrase string, done func(ov sshhost.Overview, svcs sshhost.ServicesSnapshot, cmds []sshhost.CommandRecord, err error))
	DisconnectServer        func(serverID string, force bool)
	PollServerOverview      func(serverID string, done func(ov sshhost.Overview, cmds []sshhost.CommandRecord, err error))
	RefreshServerServices   func(serverID string, done func(svcs sshhost.ServicesSnapshot, cmds []sshhost.CommandRecord, err error))
	StartServerTerminal     func(spec sshhost.ExecSpec, onData func([]byte), onExit func(error)) (termbuf.ExecHandle, error)
	OpenServerExternalTerm  func(p store.ServerProfile, done func(error))
	StreamServerJournal     func(serverID, unit string, onLine func(string), onDone func(error)) func()
	StartServerForward      func(p store.ServerProfile, localPort int, remoteHost string, remotePort int, hint string, done func(sshhost.TunnelInfo, error))
	StartServerDockerBridge func(p store.ServerProfile, socketPath string, done func(sshhost.TunnelInfo, error))
	StopServerTunnel        func(tunnelID string)
	ReadServerFile          func(serverID, remotePath string, done func(sshhost.FilePreview, []sshhost.CommandRecord, error))
	DownloadServerFile      func(serverID, remotePath string, done func(localPath string, bytes int64, cmds []sshhost.CommandRecord, err error))
	UploadServerFile        func(serverID, remotePath string, done func(remoteDest string, bytes int64, cmds []sshhost.CommandRecord, err error))
	RunServerSystemdAction  func(p store.ServerProfile, unit, action string, after func())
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
	LoadMongoCollections   func(sessionID uint64, done func([]dbview.MongoCollectionInfo, error))
	FindMongoDocs          func(sessionID uint64, req dbview.MongoFindRequest, done func(dbview.MongoFindResult, error))
	LoadMongoIndexes       func(sessionID uint64, collection string, done func([]dbview.MongoIndexInfo, error))
	RunMongoAggregate      func(sessionID uint64, collection, pipelineJSON string, explain bool, done func(dbview.MongoFindResult, error))
	InsertMongoDoc         func(sessionID uint64, collection, docJSON string, done func(string, error))
	ReplaceMongoDoc        func(sessionID uint64, collection, idJSON, docJSON string, done func(error))
	DeleteMongoDoc         func(sessionID uint64, collection, idJSON string, done func(error))
	LoadSearchIndices      func(sessionID uint64, done func([]dbview.SearchIndexInfo, error))
	LoadSearchMapping      func(sessionID uint64, index string, done func(string, error))
	RunSearchQuery         func(sessionID uint64, req dbview.SearchQueryRequest, done func(dbview.SearchQueryResult, error))
	UpsertSearchDoc        func(sessionID uint64, index, id, docJSON string, done func(string, error))
	DeleteSearchDoc        func(sessionID uint64, index, id string, done func(error))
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
	popoverDockerCtxBtn    ui.Element
	popoverKubeCtxBtn      ui.Element
	popoverMCPProfileBtn   ui.Element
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
	filterField       ui.Element // the filter of the page shown, which / focuses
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
	servers               serversUIState             // Remote Servers (SSH) live state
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
		sig:                   newAppSignals(),
		searchOpen:            ui.NewSignal(false),
		searchQuery:           ui.NewSignal(""),
		helpPopoverOpen:       ui.NewSignal(false),
		headerStatusOpen:      ui.NewSignal(false),
		themeModeSig:          ui.NewSignal("system"),
		notFoundOpenSig:       ui.NewSignal(false),
		router:                ui.NewRouter(overview.path),
		ThemeMode:             "system",
		VersionLists:          true,
		ShowInDock:            true,
		QuotaNotifyLow:        true,
		UsageBudgetNotify:     true,
		Locale:                "en",
		usageTab:              1,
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

// Go navigates to path in the router and notifies navigation listeners.
func (a *App) Go(path string) {
	if a.router == nil {
		return
	}
	a.router.Push(path)
	a.NotifyNav()
}

// View builds the window once at mount: theme and vibrancy effects, welcome
// tour or main shell with sidebar, router, shortcuts, and modal dialogs.
func (a *App) View() {
	c := ui.Current()
	a.ensureSignals()
	a.sig.winCtx = c
	lastWinCtx = c
	initSig(&a.searchOpen, false)
	initSig(&a.searchQuery, "")
	initSig(&a.helpPopoverOpen, false)
	initSig(&a.headerStatusOpen, false)
	initSig(&a.themeModeSig, a.ThemeMode)
	initSig(&a.notFoundOpenSig, a.notFoundOpen)

	c.SetMenuPresentation(ui.PopoverMenus)

	type themeKey struct {
		mode  string
		prefs ui.Preferences
	}
	ui.Watch(func() themeKey {
		a.readGeneral()
		mode := a.ThemeMode
		if mode == "" && a.themeModeSig != nil {
			mode = a.themeModeSig.Get()
		} else if a.themeModeSig != nil {
			_ = a.themeModeSig.Get()
		}
		return themeKey{mode: mode, prefs: c.Preferences()}
	}, func(k, _ themeKey) {
		light := Theme(ui.LightTheme().WithPreferences(k.prefs))
		dark := Theme(ui.DarkTheme().WithPreferences(k.prefs))
		switch k.mode {
		case "light":
			c.SetTheme(light)
		case "dark":
			c.SetTheme(dark)
		default:
			c.SetThemes(light, dark)
		}
	})

	c.Root().Style(style.Background(pal.Canvas))

	inWelcome := ui.NewMemo(func() bool {
		a.readGeneral()
		return a.welcomeStep != 0
	})
	ui.Show(inWelcome, func() {
		a.welcome()
	}, func() {
		a.shellView()
	})
}

func (a *App) shellView() {
	c := ui.Current()

	type navKey struct {
		loc   string
		title string
		rev   uint64
	}
	ui.Watch(func() navKey {
		return navKey{
			loc:   a.router.Location(),
			title: a.router.Title(),
			rev:   a.readNav(),
		}
	}, func(_, _ navKey) {
		a.syncNavHistory()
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
			if a.helpPopoverOpen != nil {
				a.helpPopoverOpen.Set(false)
			}
		}
	})

	type syncKey struct {
		loc     string
		general uint64
		snap    uint64
		docker  uint64
		kube    uint64
		db      uint64
		api     uint64
		drawers uint64
	}
	ui.Watch(func() syncKey {
		return syncKey{
			loc:     a.router.Location(),
			general: a.readGeneral(),
			snap:    a.readSnap(),
			docker:  a.readDocker(),
			kube:    a.readKube(),
			db:      a.readDB(),
			api:     a.readAPI(),
			drawers: a.readDrawers(),
		}
	}, func(_, _ syncKey) {
		a.syncCluster()
		a.syncDocker()
		a.syncDatabaseSession()
		a.syncProjectVolumes()
		a.syncPackages()
		a.syncDockerDetail()
		a.syncDockerLogs()
		a.syncHelmContent()
		a.syncCustomDefinitions()
		a.syncResourceYAML()
		a.syncSecrets()
		a.syncLogs()
		a.syncTerminals()
		a.syncForwardForm()
		a.syncEnvVars()
		a.syncStorageUsage()
		if len(a.usageCache) > 0 && a.usageCache[0].key.snapshot != a.Snapshot {
			a.usageCache = nil
		}
		a.syncAPITrafficRecording(a.router.Path())
	})

	type toastKey struct {
		general uint64
		ops     uint64
		docker  uint64
		kube    uint64
		db      uint64
		api     uint64
		forge   uint64
		ai      uint64
		drawers uint64
	}
	ui.Watch(func() toastKey {
		return toastKey{
			general: a.readGeneral(),
			ops:     a.readOps(),
			docker:  a.readDocker(),
			kube:    a.readKube(),
			db:      a.readDB(),
			api:     a.readAPI(),
			forge:   a.readForge(),
			ai:      a.readAI(),
			drawers: a.readDrawers(),
		}
	}, func(_, _ toastKey) {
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
	})

	ui.Shortcut(ui.Cmd, ui.KeyK, func() {
		if !a.anyTerminalFocused() {
			a.toggleSearch()
		}
	})
	ui.Show(func() bool { return a.router.Path() != dbViewPage }, func() {
		ui.Shortcut(ui.Cmd, ui.KeyR, func() {
			if !a.anyTerminalFocused() {
				a.Scan()
			}
		})
	})
	ui.Shortcut(ui.Cmd, ui.KeyComma, func() { a.Go(settings.path) })
	// A focused text field or interactive terminal types the slash; elsewhere
	// it goes to the page's filter.
	ui.Shortcut(0, ui.KeySlash, func() {
		if !a.anyTerminalFocused() {
			a.filterField.Focus()
		}
	})
	ui.Show(func() bool { return a.router.Path() == kubeClusterPage }, func() {
		ui.Shortcut(ui.Cmd, ui.KeyJ, a.toggleClusterKinds)
		ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyK, a.toggleContextSwitcher)
	})
	ui.Show(func() bool { return a.router.Path() == dbViewPage }, func() {
		a.registerDBViewShortcuts()
	})
	ui.Show(func() bool {
		a.readDocker()
		a.readKube()
		a.readOps()
		a.readGeneral()
		a.readSnap()
		a.readResources()
		a.readAI()
		a.readDrawers()
		return a.hasEscapablePanel()
	}, func() {
		ui.Shortcut(0, ui.KeyEscape, a.handleEscapePanel)
	})

	shellTitleBar := c.TitleBar()
	ui.Row().Style(style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Stretch), style.Background(pal.Sidebar)).Children(func() {
		a.sidebar()
		ui.Box().Key("content-island").Style(
			style.Grow(1), style.MinWidth(0), style.MinHeight(0),
			style.Overflow(style.Clip),
			style.Background(pal.Canvas),
			style.Dynamic(func() style.Attr {
				if shellTitleBar.Get().Right > 0 {
					return style.Of(
						style.BorderWidth(0, 0, 0, 1),
						style.BorderColor(pal.Divider),
					)
				}
				return style.Of(
					style.Margin(8, 8, 8, 0),
					style.Radius(14),
					style.BorderWidth(1),
					style.BorderColor(pal.Divider),
					style.Shadow(style.BoxShadow{Y: 2, Blur: 10, Spread: -2, Color: pal.Shadow}),
				)
			}),
		).Children(func() {
			a.router.View(func(r *ui.Route) {
				ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.MinWidth(0), style.MinHeight(0), style.Background(pal.Canvas)).Children(func() {
					if r.Match(agentPage) {
						r.Title(func() string {
							a.readGeneral()
							return agentTitle(r.Query("id"))
						})
						ui.DynamicOn(func() string { return r.Query("id") }, func(id string) {
							a.agentDetail(id)
						})
						return
					}
					if r.Match(kubeClusterPage) {
						r.Title(func() string { return r.Query("context") })
						ui.DynamicOn(func() string { return r.Query("context") }, func(name string) {
							a.kubeClusterView(name)
						})
						return
					}
					if r.Match(dockerEnginePage) {
						r.Title(func() string { return r.Query("context") })
						ui.DynamicOn(func() string { return r.Query("context") }, func(name string) {
							a.dockerEngineView(name)
						})
						return
					}
					if r.Match(dbViewPage) {
						r.Title(func() string {
							a.readDB()
							a.readGeneral()
							if a.dbView.profile.Name != "" {
								return a.dbView.profile.Name
							}
							return locales.DatabasesTitle()
						})
						a.dbViewerView()
						return
					}
					if r.Match(apiWorkspacePage) {
						r.Title(func() string {
							a.readAPI()
							a.readGeneral()
							if a.apiState.activeSourceName != "" {
								return a.apiState.activeSourceName
							}
							return locales.ApiWorkspaceTitle()
						})
						a.apiWorkspaceView()
						return
					}
					if r.Match(apiInspectorPage) {
						r.Title(func() string { a.readGeneral(); return locales.ApiInspectorTitle() })
						a.apiInspectorView()
						return
					}
					if r.Match(serverLivePage) {
						r.Title(func() string {
							a.readServers()
							a.readGeneral()
							if name := a.servers.activeProfile.DisplayName(); name != "" {
								return name
							}
							return locales.ServersTitle()
						})
						a.serverLiveView()
						return
					}
					if r.Match(forgeHostPage) {
						type forgeRouteKey struct{ host, repo, tab, pr string }
						r.Title(func() string {
							a.readForge()
							a.readGeneral()
							hostID := r.Query("host")
							repo := r.Query("repo")
							title := locales.ForgeSectionTitle()
							if h, ok := store.FindForgeHost(a.ForgeHosts, hostID); ok {
								title = h.DisplayName()
							}
							if repo != "" {
								title = repo
							}
							return title
						})
						ui.DynamicOn(func() forgeRouteKey {
							return forgeRouteKey{r.Query("host"), r.Query("repo"), r.Query("tab"), r.Query("pr")}
						}, func(k forgeRouteKey) {
							a.forgeHostView(k.host, k.repo, k.tab, k.pr)
						})
						return
					}
					if r.Match(packagesManagerPage) {
						r.Title(func() string {
							a.readSnap()
							a.readGeneral()
							path := r.Query("path")
							title := locales.PackageManagersTitle()
							if m, ok := a.packageManagerByPath(path); ok && m.Name != "" {
								title = m.Name
							}
							return title
						})
						ui.DynamicOn(func() string { return r.Query("path") }, func(path string) {
							a.packagesManagerView(path)
						})
						return
					}
					if r.Match(changesPage.path) {
						r.Title(func() string { a.readGeneral(); return changesPage.title() })
						a.changesView(changesPage)
						return
					}
					if r.Match(projectPage) {
						r.Title(func() string { return filepath.Base(r.Query("dir")) })
						ui.DynamicOn(func() string { return r.Query("dir") }, func(dir string) {
							a.project(dir)
						})
						return
					}
					for _, p := range pages() {
						if r.Match(p.path) {
							r.Title(func() string { a.readGeneral(); return p.title() })
							switch p.path {
							case settings.path:
								a.settingsPage()
							case setupPage:
								a.setupView()
							case "/tools/node":
								a.node(p)
							case "/tools/jspm":
								a.jspm(p)
							case resourcesPage:
								a.resourcesView(p)
							case pathPage:
								a.paths(p)
							case "/system/packages":
								a.packages(p)
							case "/tools/databases":
								a.databases(p)
							case apiPage:
								a.apiHubView(p)
							case serversPage:
								a.serversHubView(p)
							case gitPage:
								a.gitPageView(p)
							case cliPage:
								a.cliView(p)
							case kubePage:
								a.kubeView(p)
							case portsPage:
								ui.Watch(func() string { return r.Query("filter") }, func(q, _ string) {
									if q != a.portsFilterQuery {
										a.portsFilterQuery = q
										if q != "" {
											a.portsTab = 0
											a.portsFilter = q
											a.Notify()
										}
									}
								})
								a.portsView(p)
							case instructionsPage:
								a.instructionsView(p)
							case usagePage:
								a.usageView(p)
							case quotasPage:
								a.quotasView(p)
							case mobilePage:
								a.mobileView(p)
							case editorsPage:
								a.editorsView(p)
							case cppPage:
								a.cppView(p)
							case modelsPage:
								a.modelsView(p)
							case "/tools/docker":
								a.docker(p)
							case "/tools/bun":
								a.bun(p)
							case "/tools/go":
								a.goPage(p)
							case "/tools/php":
								a.php(p)
							case "/tools/python":
								a.python(p)
							case "/tools/dotnet":
								a.dotnet(p)
							case "/tools/ruby":
								a.ruby(p)
							case "/tools/java":
								a.javaPage(p)
							case "/tools/rust":
								a.rust(p)
							case projectsPage.path:
								a.projectList(p)
							case cleanupPage:
								a.cleanupView(p)
							case updatesPage:
								a.updatesView(p)
							case problemsPage:
								a.problemsView(p)
							case overview.path:
								a.overviewPage(p)
							case "/ai/agents":
								a.agentsPage(p)
							case skillsPage:
								a.skillsPage(p)
							case mcpPage:
								a.mcpPageView(p)
							default:
								a.stub(p)
							}
							return
						}
					}
					r.Title(func() string { a.readGeneral(); return overview.title() })
					a.overviewPage(overview)
				})
			}).Style(style.Width(style.Fill), style.Height(style.Fill), style.MinWidth(0), style.MinHeight(0), style.Background(pal.Canvas))
		})
	})
	a.addDialog()
	a.cloneDialog()
	a.createProjectDialog()
	a.workspaceDialogView()
	a.newWorktreeDialogView()
	a.onboardingDialogView()
	a.searchDialog()
	a.preparationView()
	a.colimaResizeDialog()
	a.wslConfigDialog()
	a.wslDistroDialog()
	a.dockerPullDialog()
	a.gitCreateSSHKeyDialog()
	a.operationView()
	a.blueprintDialogs()
	a.gitPublishSSHKeyDialog()
	a.globalInstructionsDialog()
	a.sharedInstructionsDialog()
	a.projectInstructionsCreateDialog()
	a.mcpFormDialog()
	a.mcpProfileDialog()
	a.skillDiffDialog()
	a.skillCreateDialog()
	a.usageBudgetDialog()
	a.tunnelShareDialog()
	a.dbConnectionDialog()
	a.dbBackupDialogView()
	a.dbCreateDBDialogView()
	a.dbDropDBDialogView()
	a.dbStagedSQLDialogView()
	a.dbSQLConfirmDialogView()
	a.dbExpandFieldDialogView()
	a.apiDialogsView()
	a.forgeDialogsView()
	a.serversDialogsView()
}

func (a *App) hasEscapablePanel() bool {
	if a.router == nil {
		return false
	}
	opOpen := a.op != nil && a.op.open
	switch a.router.Path() {
	case dockerEnginePage:
		return !a.engine.term.focused && !opOpen && (a.engine.containers.logs != nil || a.engine.containers.detail.id != "")
	case packagesManagerPage:
		return a.pkg.managerOpen || (!opOpen && (a.pkg.detailKey != "" || len(a.packageChosen) > 0))
	case kubeClusterPage:
		return a.cluster.kindsOpen || (!a.cluster.term.focused && !opOpen && (a.cluster.logs != nil || len(a.cluster.bulk.selected) > 0))
	case resourcesPage:
		return a.resourcesSelectedPID != 0 && !opOpen
	case "/ai/agents":
		return a.agentSelected != "" && !opOpen
	case projectPage:
		if a.projectTerm.focused || opOpen {
			return false
		}
		dir := a.router.Query("dir")
		return a.activeProjectScriptLogs(dir) != nil || (a.projectLogs != nil && a.projectLogsDir == dir)
	case modelsPage:
		return a.modelSelected != "" && !a.modelPullOpen && !opOpen
	}
	return false
}

func (a *App) handleEscapePanel() {
	if a.router == nil {
		return
	}
	opOpen := a.op != nil && a.op.open
	switch a.router.Path() {
	case dockerEnginePage:
		switch {
		case a.engine.containers.logs != nil && !a.engine.term.focused && !opOpen:
			a.engine.containers.closeLogs()
			a.NotifyDocker()
			a.NotifyDrawers()
		case a.engine.containers.detail.id != "" && !a.engine.term.focused && !opOpen:
			a.engine.containers.closeDetail()
			a.NotifyDocker()
		}
	case packagesManagerPage:
		switch {
		case a.pkg.managerOpen:
			a.pkg.managerOpen = false
			a.NotifyScan()
		case a.pkg.detailKey != "" && !opOpen:
			a.pkg.detailKey = ""
			a.NotifyScan()
		case len(a.packageChosen) > 0 && !opOpen:
			a.packageChosen = nil
			a.NotifyScan()
		}
	case kubeClusterPage:
		switch {
		case a.cluster.kindsOpen:
			a.cluster.kindsOpen = false
			a.NotifyKube()
		case a.cluster.logs != nil && !a.cluster.term.focused && !opOpen:
			a.closeLogs()
			a.NotifyKube()
			a.NotifyDrawers()
		case len(a.cluster.bulk.selected) > 0 && !a.cluster.term.focused && !opOpen:
			a.cluster.bulk.clear()
			a.NotifyKube()
		}
	case resourcesPage:
		if a.resourcesSelectedPID != 0 && !opOpen {
			a.clearSelectedProcess()
			a.NotifyResources()
		}
	case "/ai/agents":
		if a.agentSelected != "" && !opOpen {
			a.agentSelected = ""
			a.NotifyAI()
		}
	case projectPage:
		if !a.projectTerm.focused && !opOpen {
			dir := a.router.Query("dir")
			if a.activeProjectScriptLogs(dir) != nil {
				a.scriptLogsKey = ""
				a.NotifyDrawers()
			} else if a.projectLogs != nil && a.projectLogsDir == dir {
				a.closeProjectLogs()
				a.NotifyDrawers()
			}
		}
	case modelsPage:
		if a.modelSelected != "" && !a.modelPullOpen && !opOpen {
			a.modelSelected = ""
			a.NotifyAI()
		}
	}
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
	case serverLivePage:
		a.serverSyncOnRoute(cur)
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
		a.Notify()
		a.NotifyResources()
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
	a.Notify()
}

// Scan starts a scan, as the header and the sidebar do, unless one is
// under way. It runs on the UI thread.
func (a *App) Scan() {
	if a.OnScan != nil && !a.Scanning {
		a.Scanning = true
		a.Notify()
		a.OnScan()
	}
}

// RestartScan starts a fresh scan even when one is already in flight, so
// changes like tray context switches are never overwritten by a stale scan.
func (a *App) RestartScan() {
	if a.OnScan != nil {
		a.Scanning = true
		a.Notify()
		a.OnScan()
	}
}

// stub is a page still to be built: its header and "Coming soon".
func (a *App) stub(p page) {
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
		a.header(p.title(), p.subtitle())
		ui.Column().Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center), style.Gap(8)).Children(func() {
			ui.Icon(mustIcon(p.icon)).Style(style.Width(28), style.Height(28), style.TextColor(pal.TextFaint))
			ui.Text(func() string { a.readGeneral(); return locales.ComingSoon() }).Style(style.TextColor(style.Palette.TextMuted))
		})
	})
}

// header is the top of a page: its title and subtitle, and on the right
// its actions. It drags the window, and keeps clear of the window
// controls on Windows and Linux.
func (a *App) header(title, subtitle string) {
	a.headerWith(title, subtitle, headerExtras{})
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

func stringReader[V ui.StringValue](v V) func() string {
	switch x := any(v).(type) {
	case string:
		return func() string { return x }
	case func() string:
		return x
	case *ui.Signal[string]:
		return x.Get
	case *ui.Memo[string]:
		return x.Get
	default:
		return func() string { return "" }
	}
}

// headerWith is header with the page's extras.
func (a *App) headerWith(title, subtitle string, x headerExtras) {
	bar := ui.Current().TitleBar()
	ui.Row().Style(
		style.Height(56), style.NoShrink(true), style.Align(style.Center), style.Gap(8),
		style.Padding(func() style.Edges {
			right := float32(28)
			if r := bar.Get().Right; r > 0 {
				right = r + 12
			}
			return style.Pad(0, right, 0, 20)
		}),
	).DragWindow().Children(func() {
		a.historyNav()
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(1)).Children(func() {
			if x.rootClick != nil && x.rootLabel != "" {
				ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
					breadcrumbRoot("header-root", x.rootIcon, x.rootLabel, x.rootTooltip, x.rootClick)
					pathSlash()
					ui.Text(title).Style(style.FontSize(15), style.FontWeight(600), style.SingleLine(true))
				})
			} else {
				ui.Text(title).Style(style.FontSize(15), style.FontWeight(600), style.SingleLine(true))
			}
			sub := ui.Text(subtitle).Style(style.FontSize(11.5), style.SingleLine(true), style.TextColor(pal.TextFaint))
			if subtitle != "" {
				sub.Tooltip(func() string {
					if sub.Truncated().Get() {
						return subtitle
					}
					return ""
				})
			}
		})
		if x.before != nil {
			x.before()
		}
		if x.help != nil {
			a.helpInfoButton(ui.Untrack(a.router.Path), x.help)
		}
		if x.after != nil {
			x.after()
		}
	})
}

// historyNav renders browser-like Back / Forward buttons wired to ui.Router,
// separated from the page title or breadcrumbs by a subtle vertical divider.
func (a *App) historyNav() {
	canBack := ui.NewMemo(func() bool { return a.router.CanGoBack() })
	canFwd := ui.NewMemo(func() bool { return a.router.CanGoForward() })
	backTip := func() string {
		a.readGeneral()
		a.readNav()
		_ = a.router.Location()
		_ = a.router.Title()
		a.syncNavHistory()
		base := locales.NavBack()
		if a.router.CanGoBack() {
			return a.navHistoryTooltip(base, -1)
		}
		return base
	}
	fwdTip := func() string {
		a.readGeneral()
		a.readNav()
		_ = a.router.Location()
		_ = a.router.Title()
		a.syncNavHistory()
		base := locales.NavForward()
		if a.router.CanGoForward() {
			return a.navHistoryTooltip(base, +1)
		}
		return base
	}
	ui.Row().Key("history-nav").Style(style.Gap(2), style.Padding(0, 2, 0, 0), style.NoShrink(true), style.Align(style.Center)).Children(func() {
		navBtn := func(key, icon string, label, tooltip func() string, enabled *ui.Memo[bool], onClick func()) {
			b := ui.ButtonBase().Key(key).Group().Style(
				style.Width(24), style.Height(24), style.NoShrink(true), style.Radius(6),
				style.Align(style.Center), style.Justify(style.Center),
				style.When(enabled, style.Hover(style.Background(pal.Muted))),
				colorFade,
			).Label(label).Tooltip(tooltip).Disabled(func() bool { return !enabled.Get() }).OnClick(onClick)
			b.Children(func() {
				ui.Icon(Icon(icon)).Style(
					style.Width(16), style.Height(16),
					style.TextColor(func() style.Color {
						if enabled.Get() {
							return style.Palette.TextMuted
						}
						return pal.TextFaint.Alpha(0.45)
					}),
					style.When(enabled, style.GroupHover(style.TextColor(style.Palette.Text))),
				)
			})
		}
		navBtn("nav-back", "chevron-left", func() string { a.readGeneral(); return locales.NavBack() }, backTip, canBack, a.router.Back)
		navBtn("nav-forward", "chevron-right", func() string { a.readGeneral(); return locales.NavForward() }, fwdTip, canFwd, a.router.Forward)
		ui.Box().Key("history-divider").Style(style.Width(1), style.Height(16), style.NoShrink(true), style.Margin(0, 2, 0, 6), style.Background(pal.Divider))
	})
}

// breadcrumbRoot renders a clickable section root pill at the start of a
// breadcrumb trail (e.g. "[icon] Docker › colima" or "[icon] Projects › hearth").
func breadcrumbRoot(key, icon, label, tooltip string, onClick func()) {
	accLabel := tooltip
	if accLabel == "" {
		accLabel = label
	}
	b := ui.ButtonBase().Key(key).Group().Style(
		style.Height(controlHeight), style.Padding(0, 8), style.Radius(8),
		style.Align(style.Center), style.Gap(6), style.NoShrink(true),
		style.Background(style.Transparent),
		style.Hover(style.Background(pal.Muted)),
		colorFade,
	).Label(accLabel).OnClick(onClick)
	if tooltip != "" && tooltip != label {
		b.Tooltip(tooltip)
	}
	b.Children(func() {
		if icon != "" {
			iconOrLogo(icon, 16, style.Palette.Text.Alpha(0.82))
		}
		ui.Text(label).Style(
			style.FontSize(13.5), style.FontWeight(500), style.SingleLine(true),
			style.TextColor(style.Palette.Text.Alpha(0.82)),
			style.GroupHover(style.TextColor(style.Palette.Text)),
		)
	})
}

// helpInfoButton renders a toolbar-matched (i) button that toggles a floating
// help popover anchored below its trailing edge.
func (a *App) helpInfoButton(key string, content func()) {
	open := ui.NewSignal(false)
	ui.Watch(a.router.Path, func(path, prev string) {
		if prev != "" && path != prev && open.Peek() {
			open.Set(false)
		}
	})
	ui.Watch(open.Get, func(on, prev bool) {
		if !on && prev && a.helpPage == key {
			a.helpOpen = false
			if a.helpPopoverOpen != nil {
				a.helpPopoverOpen.Set(false)
			}
		}
	})
	btn := ui.Button("").Key("help-info:"+key).Group().
		Label(func() string { a.readGeneral(); return locales.HelpInfoLabel() }).
		Tooltip(func() string { a.readGeneral(); return locales.HelpInfoLabel() }).
		Style(
			style.Width(controlHeight), style.Height(controlHeight), style.NoShrink(true), style.Padding(0),
			style.When(open, style.Background(style.Palette.SurfacePressed), style.Shadow(style.BoxShadow{})),
		).OnClick(func() {
		next := !open.Peek()
		open.Set(next)
		a.helpOpen = next
		if next {
			a.helpPage = key
		}
		if a.helpPopoverOpen != nil {
			a.helpPopoverOpen.Set(next)
		}
	})
	btn.Children(func() {
		ui.Icon(Icon("info")).Style(
			style.Width(15), style.Height(15),
			style.TextColor(style.Palette.TextMuted),
			style.GroupHover(style.TextColor(style.Palette.Text)),
			style.When(open, style.TextColor(style.Palette.Text)),
		)
	})
	ui.PopoverBase(btn, open, func(panel ui.Element) {
		panel.Key("help-popover:"+key).Style(
			style.Margin(6, 0, 0, 0),
			style.Width(344), style.MaxHeight(520), style.Radius(12), style.Overflow(style.Clip),
			style.Background(colorMenuBg),
			style.BorderWidth(1), style.BorderColor(colorMenuBorder),
			style.Shadow(
				style.BoxShadow{Y: 12, Blur: 32, Spread: -4, Color: colorMenuShadowFar},
				style.BoxShadow{Y: 2, Blur: 8, Color: colorMenuShadowNear},
			),
			menuMotion,
		).Children(func() {
			ui.ScrollView().Style(style.Grow(1)).Children(func() {
				ui.Column().Children(content)
			})
		})
	}, ui.Placement{Side: ui.SideBottom, Align: style.End})
}

// liveHeader renders the unified 56px draggable header bar for nested live
// workspace views (Docker Engine, Kubernetes, Databases, Servers, Forge, API,
// Package Managers) with OS TitleBar clearance and Back/Forward history nav.
func (a *App) liveHeader(body func()) {
	titleBar := ui.Current().TitleBar()
	ui.Row().Style(
		style.Height(56),
		style.NoShrink(true),
		style.Align(style.Center),
		style.Gap(6),
		style.Dynamic(func() style.Attr {
			right := pagePadX
			if bar := titleBar.Get(); bar.Right > 0 {
				right = bar.Right + 12
			}
			return style.Padding(0, right, 0, 20)
		}),
	).DragWindow().Children(func() {
		a.historyNav()
		body()
	})
}

// headerIconButton renders a unified 28x28 (controlHeight) bordered toolbar
// icon button for page headers (matching headerRefreshButton and helpInfoButton).
func headerIconButton(key, iconName, tooltip string, danger bool, onClick func()) ui.Element {
	hoverCol := style.Palette.Text
	if danger {
		hoverCol = pal.DangerText
	}
	return ui.Button("").Key(key).Label(tooltip).Tooltip(tooltip).
		Group().
		Style(style.Width(controlHeight), style.Height(controlHeight), style.NoShrink(true), style.Padding(0)).
		OnClick(onClick).
		Children(func() {
			ui.Icon(Icon(iconName)).Style(
				style.Width(14), style.Height(14),
				style.TextColor(style.Palette.TextMuted),
				style.GroupHover(style.TextColor(hoverCol)),
			)
		})
}

// headerRefreshButton renders a compact toolbar-matched refresh icon button
// matching helpInfoButton, keeping page headers spacious in narrow windows
// and long translations while preserving tooltip and accessible label.
func headerRefreshButton[L ui.StringValue, B ui.BoolValue, D ui.BoolValue](key string, label L, busy B, disabled D, onClick func()) {
	isBusy := boolReader(busy)
	isDisabled := boolReader(disabled)
	isInactive := ui.NewMemo(func() bool { return isDisabled() || isBusy() })
	btn := ui.Button("").Key(key).Group().Label(label).Tooltip(label).
		Style(style.Width(controlHeight), style.Height(controlHeight), style.NoShrink(true), style.Padding(0)).
		Disabled(isInactive).OnClick(onClick)
	btn.Children(func() {
		ui.Box().Style(
			style.TextColor(style.Palette.TextMuted),
			style.When(func() bool { return !isInactive.Get() }, style.GroupHover(style.TextColor(style.Palette.Text))),
		).Children(func() {
			spinIcon("refresh-cw", 14, style.Color{}, isBusy)
		})
	})
}

// headerPollingToggle renders the shared live/paused auto-refresh pill in page
// headers (Resources, Services & Ports), keeping a constant 1px border so hover
// never shifts adjacent controls.
func headerPollingToggle[P ui.BoolValue, T ui.StringValue, A ui.StringValue, Tip ui.StringValue](key string, paused P, text T, a11yLabel A, tooltip Tip, onClick func()) {
	isPaused := boolReader(paused)
	btn := ui.ButtonBase().Key(key).Style(
		style.Direction(style.Horizontal), style.Height(controlHeight), style.NoShrink(true),
		style.Padding(0, 10), style.Gap(6), style.Radius(8), style.Align(style.Center),
		style.Background(func() style.Color {
			if isPaused() {
				return pal.Muted
			}
			return pal.SuccessSoft
		}),
		style.BorderWidth(1), style.BorderColor(style.Transparent),
		style.Hover(style.BorderColor(pal.ControlBorder)),
		colorFade,
	).Label(a11yLabel).Tooltip(tooltip).OnClick(onClick)
	btn.Children(func() {
		ui.Box().Style(
			style.Width(6), style.Height(6), style.Radius(3), style.NoShrink(true),
			style.Background(func() style.Color {
				if isPaused() {
					return pal.TextFaint
				}
				return style.Palette.Success
			}),
		)
		ui.Text(text).Style(
			style.FontWeight(500), style.SingleLine(true),
			style.TextColor(func() style.Color {
				if isPaused() {
					return style.Palette.TextMuted
				}
				return pal.SuccessText
			}),
		)
	})
}

// headerStatusPill renders a unified 28px right-aligned status pill in page
// headers (matching headerPollingToggle). When clickable is true, it shows a
// hover/open border and a trailing chevron to signal an expandable details popover.
func headerStatusPill[O ui.BoolValue](key string, dot, bg, fg style.Color, text, extra, tooltip string, open O, clickable bool) ui.Element {
	if !clickable {
		row := ui.Row().Key(key).Style(
			style.Height(controlHeight), style.NoShrink(true), style.Padding(0, 10),
			style.Gap(6), style.Radius(8), style.Align(style.Center),
			style.Background(bg), style.BorderWidth(1), style.BorderColor(style.Transparent),
		)
		if tooltip != "" && tooltip != text {
			row.Tooltip(tooltip)
		}
		return row.Children(func() {
			if dot != style.Transparent {
				ui.Box().Style(style.Width(6), style.Height(6), style.Radius(3), style.Background(dot), style.NoShrink(true))
			}
			ui.Text(text).Style(style.FontSize(12), style.FontWeight(500), style.TextColor(fg), style.SingleLine(true))
		})
	}
	isOpen := boolReader(open)
	btn := ui.ButtonBase().Key(key).Style(
		style.Direction(style.Horizontal), style.Height(controlHeight), style.NoShrink(true),
		style.Padding(0, 9, 0, 10), style.Gap(6), style.Radius(8), style.Align(style.Center),
		style.Background(bg), style.BorderWidth(1), style.BorderColor(style.Transparent),
		style.Hover(style.BorderColor(pal.ControlBorder)),
		style.When(isOpen, style.BorderColor(pal.ControlBorder)),
		colorFade,
	).Label(text)
	if tooltip != "" && tooltip != text {
		btn.Tooltip(tooltip)
	}
	return btn.Children(func() {
		if dot != style.Transparent {
			ui.Box().Style(style.Width(6), style.Height(6), style.Radius(3), style.Background(dot), style.NoShrink(true))
		}
		ui.Text(text).Style(style.FontSize(12), style.FontWeight(500), style.TextColor(fg), style.SingleLine(true))
		if extra != "" {
			ui.Text(extra).Style(style.FontSize(11), style.FontWeight(500), style.TextColor(fg), style.SingleLine(true))
		}
		ui.Icon(Icon("chevron-down")).Style(style.Width(11), style.Height(11), style.TextColor(fg), style.NoShrink(true))
	})
}

// headerFreshness renders a quiet toolbar status label (dot or spinner + text)
// beside headerRefreshButton on pages whose freshness previously occupied a KPI
// cell (Updates, Cleanup).
func headerFreshness[B ui.BoolValue, T ui.StringValue](busy B, text T) {
	isBusy := boolReader(busy)
	getText := stringReader(text)
	ui.Show(func() bool { return isBusy() || getText() != "" }, func() {
		ui.Row().Style(style.Gap(6), style.Align(style.Center), style.NoShrink(true), style.Padding(0, 4)).Children(func() {
			ui.Show(isBusy, func() {
				ui.Spinner().Style(style.Width(11), style.Height(11), style.TextColor(pal.Info))
				ui.Text(text).Style(style.FontSize(11.5), style.TextColor(pal.InfoText), style.SingleLine(true))
			}, func() {
				ui.Box().Style(style.Width(6), style.Height(6), style.Radius(3), style.Background(style.Palette.Success))
				ui.Text(text).Style(style.FontSize(11.5), style.TextColor(pal.TextFaint), style.SingleLine(true))
			})
		})
	})
}

// helpSection renders one titled group inside a help popover.
func helpSection(title, aside string, first bool, rows func()) {
	bw := style.BorderWidth(1, 0, 1, 0)
	if first {
		bw = style.BorderWidth(0, 0, 1, 0)
	}
	ui.Row().Style(
		style.Gap(8), style.Padding(8, 14), style.Align(style.Center),
		style.Background(style.Palette.Background),
		bw, style.BorderColor(pal.Line),
	).Children(func() {
		ui.Text(strings.ToUpper(title)).Style(style.Grow(1), style.FontSize(10.5), style.FontWeight(600), style.TextColor(pal.TextFaint), style.SingleLine(true))
		if aside != "" {
			ui.Text(aside).Style(style.Font(FontMono), style.FontSize(10.5), style.TextColor(pal.TextFaint), style.SingleLine(true))
		}
	})
	ui.Column().Children(rows)
}

// helpRow renders one explanatory item inside a helpSection.
func helpRow(title, caption string, first bool) {
	row := ui.Column().Style(style.Gap(2), style.Padding(9, 14))
	if !first {
		row.Style(style.BorderWidth(1, 0, 0, 0), style.BorderColor(pal.Line))
	}
	row.Children(func() {
		if title != "" {
			ui.Text(title).Style(style.FontSize(13), style.FontWeight(500))
		}
		if caption != "" {
			if title == "" {
				ui.Text(caption).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
			} else {
				ui.Text(caption).Style(style.FontSize(11.5), style.TextColor(pal.TextFaint))
			}
		}
	})
}

var (
	logoOnce sync.Once
	// logo is the app icon in the sidebar, decoded once.
	logo ui.ImageSource
)

// applyScrollEdgeFade masks the top and/or bottom edges of a scroll container
// with an alpha gradient so scrolled items dissolve cleanly into the backdrop
// (including OS vibrancy) without painting an opaque overlay.
func applyScrollEdgeFade(scroll ui.Element, st *ui.ScrollState, fadePx float32) {
	size := scroll.Size()
	ui.Effect(func() {
		y := st.Y()
		maxY := st.MaxY()
		h := size.Get().Height
		topK := min(max(y, 0)/16, 1)
		botK := min(max(maxY-y, 0)/16, 1)
		if topK <= 0 && botK <= 0 {
			scroll.Mask()
			return
		}
		if h <= 0 {
			h = 400
		}
		topFrac := min(fadePx/h, 0.14) * topK
		botFrac := min(fadePx/h, 0.14) * botK
		opaque := style.RGB(0, 0, 0)
		stops := make([]ui.GradientStop, 0, 4)
		if topFrac > 0 {
			stops = append(stops,
				ui.GradientStop{Color: style.Transparent, At: 0},
				ui.GradientStop{Color: opaque, At: topFrac},
			)
		} else {
			stops = append(stops, ui.GradientStop{Color: opaque, At: 0})
		}
		if botFrac > 0 {
			stops = append(stops,
				ui.GradientStop{Color: opaque, At: 1 - botFrac},
				ui.GradientStop{Color: style.Transparent, At: 1},
			)
		} else {
			stops = append(stops, ui.GradientStop{Color: opaque, At: 1})
		}
		scroll.Mask(ui.Mask{Image: ui.LinearGradient{Angle: 180, Stops: stops}})
	})
}

// sidebar is the navigation: the logo, the pages by section, and settings
// with the scan status at the bottom, sitting flush on the window's warm stone
// chrome beside the rounded content island.
func (a *App) sidebar() {
	c := ui.Current()
	bar := c.TitleBar()
	side := ui.Column().Key("sidebar-island").Style(
		style.Width(244), style.NoShrink(true),
		style.Padding(0, 12, 12, 12),
		style.Overflow(style.Clip),
		style.Background(pal.Sidebar),
	)
	side.Children(func() {
		// macOS puts the traffic lights inside the sidebar's top-left corner;
		// Windows and Linux put their window buttons over the content header.
		ui.Box().Style(
			style.Height(func() style.Length {
				if bar.Get().Left > 0 {
					return style.Px(46)
				}
				return style.Px(14)
			}),
			style.NoShrink(true),
		).DragWindow()
		a.brand()
		a.searchButton()
		scrollState := a.pageScrollState("sidebar-nav-scroll")
		scroll := ui.ScrollView().Key("sidebar-nav-scroll").TrackScroll(scrollState).Style(style.Grow(1), style.MinHeight(0), style.Margin(0, -12, 0, 0))
		applyScrollEdgeFade(scroll, scrollState, 24)
		scroll.Children(func() {
			navCol := ui.Column().Key("sidebar-nav").Style(style.Gap(1), style.Padding(0, 12, 0, 0))
			navCol.Children(func() {
				a.item(overview, nil, "sidebar")
				a.item(projectsPage, func() {
					projCount := ui.NewMemo(func() int {
						a.readSnap()
						a.readGeneral()
						return len(a.Projects)
					})
					ui.Show(func() bool { return projCount.Get() > 0 }, func() {
						ui.Text(func() string { return strconv.Itoa(projCount.Get()) }).
							Style(style.FontSize(11), style.TextColor(pal.TextFaint), style.SingleLine(true))
					})
				}, "sidebar")
				a.item(problemsNav, a.pageEnd(problemsNav), "sidebar")
				a.item(updatesNav, a.pageEnd(updatesNav), "sidebar")
				for _, sec := range sections {
					collapsed := ui.NewMemo(func() bool {
						a.readNav()
						return a.isSidebarSectionCollapsed(sec.id)
					})
					a.collapsibleSectionHeader(sec.id, sec.title, collapsed, func() style.Color {
						if !collapsed.Get() {
							return style.Color{}
						}
						return a.sidebarSectionAlert(sec.id)
					})
					ui.Show(func() bool { return !collapsed.Get() }, func() {
						for _, p := range sec.pages {
							a.item(p, a.pageEnd(p), "sidebar")
						}
					})
				}
				a.languagesAndNotFound()
			})
		})
		ui.Box().Style(style.Height(1), style.NoShrink(true), style.Margin(10, 0, 4, 0), style.Background(pal.Line))
		a.item(settings, nil, "")
		a.status()
	})
}

type sidebarBadgeKind uint8

const (
	badgeNone sidebarBadgeKind = iota
	badgeCount
	badgeMono
	badgeLabel
	badgeWarning
	badgeDanger
	badgeDotWarning
	badgeDotSuccess
	badgeNotInstalled
)

type sidebarBadge struct {
	kind sidebarBadgeKind
	text string
}

// pageEnd renders a sidebar item's reactive right-side badge, counter, or
// status dot without reading theme colors or rebuilding the item row.
func (a *App) pageEnd(p page) func() {
	return func() {
		badge := ui.NewMemo(func() sidebarBadge {
			return a.computeSidebarBadge(p)
		})
		ui.DynamicOn(func() sidebarBadgeKind { return badge.Get().kind }, func(kind sidebarBadgeKind) {
			switch kind {
			case badgeCount:
				ui.Text(func() string { return badge.Get().text }).
					Style(style.FontSize(11), style.TextColor(pal.TextFaint), style.SingleLine(true))
			case badgeMono:
				ui.Text(func() string { return badge.Get().text }).
					Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint), style.SingleLine(true))
			case badgeLabel:
				ui.Text(func() string { return badge.Get().text }).
					Style(style.FontSize(11), style.TextColor(pal.TextFaint), style.SingleLine(true), style.MaxWidth(110))
			case badgeWarning:
				ui.Text(func() string { return badge.Get().text }).
					Style(style.FontSize(11), style.FontWeight(500), style.TextColor(pal.WarningText), style.SingleLine(true))
			case badgeDanger:
				ui.Text(func() string { return badge.Get().text }).
					Style(style.FontSize(11), style.FontWeight(500), style.TextColor(pal.DangerText), style.SingleLine(true))
			case badgeDotWarning:
				ui.Box().Style(style.Width(6), style.Height(6), style.Radius(3), style.Background(style.Palette.Warning))
			case badgeDotSuccess:
				ui.Box().Style(style.Width(6), style.Height(6), style.Radius(3), style.Background(style.Palette.Success))
			case badgeNotInstalled:
				a.notInstalledIcon()
			}
		})
	}
}

func (a *App) computeSidebarBadge(p page) sidebarBadge {
	switch p.path {
	case problemsPage:
		a.readSnap()
		a.readOps()
		a.readDocker()
		a.readKube()
		a.readAI()
		a.readGeneral()
		visible, _ := a.visibleIssues(a.issues())
		if n := len(needAttention(visible)); n > 0 {
			return sidebarBadge{kind: badgeWarning, text: strconv.Itoa(n)}
		}
		return sidebarBadge{}
	case updatesPage:
		a.readSnap()
		a.readAI()
		a.readGeneral()
		nv, np := updateCounts(a.updateGroups())
		total := nv + np
		if a.AppUpdateAvailable != "" {
			total++
		}
		if total > 0 {
			return sidebarBadge{kind: badgeCount, text: strconv.Itoa(total)}
		}
		return sidebarBadge{}
	case cleanupPage:
		a.readSnap()
		a.readGeneral()
		if a.Sizes == nil {
			return sidebarBadge{}
		}
		cands := a.candidates()
		if freeable(cands) > 0 {
			return sidebarBadge{kind: badgeMono, text: cleanupAmount(cands)}
		}
		return sidebarBadge{}
	case "/ai/agents":
		a.readSnap()
		a.readAI()
		if n := len(a.foundAgents()); n > 0 {
			return sidebarBadge{kind: badgeCount, text: strconv.Itoa(n)}
		}
		return sidebarBadge{}
	case cliPage:
		a.readSnap()
		a.readGeneral()
		if a.missing(p) {
			return sidebarBadge{kind: badgeNotInstalled}
		}
		if n := a.cliCount(); n > 0 {
			return sidebarBadge{kind: badgeCount, text: strconv.Itoa(n)}
		}
		return sidebarBadge{}
	case mobilePage:
		a.readSnap()
		if a.missing(p) {
			return sidebarBadge{kind: badgeNotInstalled}
		}
		if n := a.mobileCount(); n > 0 {
			return sidebarBadge{kind: badgeCount, text: strconv.Itoa(n)}
		}
		return sidebarBadge{}
	case editorsPage:
		a.readSnap()
		if a.missing(p) {
			return sidebarBadge{kind: badgeNotInstalled}
		}
		if n := len(a.editorsState().Editors); n > 0 {
			return sidebarBadge{kind: badgeCount, text: strconv.Itoa(n)}
		}
		return sidebarBadge{}
	case modelsPage:
		a.readSnap()
		a.readAI()
		if a.missing(p) {
			return sidebarBadge{kind: badgeNotInstalled}
		}
		if n := a.modelCount(); n > 0 {
			return sidebarBadge{kind: badgeCount, text: strconv.Itoa(n)}
		}
		return sidebarBadge{}
	case skillsPage:
		a.readSnap()
		a.readAI()
		if n := len(a.allSkills()); n > 0 {
			return sidebarBadge{kind: badgeCount, text: strconv.Itoa(n)}
		}
		return sidebarBadge{}
	case instructionsPage:
		a.readSnap()
		a.readAI()
		if n := a.projectsWithInstructions(); n > 0 {
			return sidebarBadge{kind: badgeCount, text: strconv.Itoa(n)}
		}
		return sidebarBadge{}
	case mcpPage:
		a.readSnap()
		a.readAI()
		a.readOps()
		if n := len(a.configuredMCPItems()); n > 0 {
			return sidebarBadge{kind: badgeCount, text: strconv.Itoa(n)}
		}
		return sidebarBadge{}
	case apiPage:
		a.readSnap()
		a.readAPI()
		a.readGeneral()
		if n := len(a.apiSources()); n > 0 {
			return sidebarBadge{kind: badgeCount, text: strconv.Itoa(n)}
		}
		return sidebarBadge{}
	case serversPage:
		a.readServers()
		a.readGeneral()
		if n := a.serversCatalogCount(); n > 0 {
			return sidebarBadge{kind: badgeCount, text: strconv.Itoa(n)}
		}
		return sidebarBadge{}
	case quotasPage:
		a.readAI()
		a.readGeneral()
		if a.Quotas != nil {
			if low := a.Quotas.LowCount(a.now()); low > 0 {
				return sidebarBadge{kind: badgeDanger, text: strconv.Itoa(low)}
			}
			if n := a.Quotas.ConnectedCount(); n > 0 {
				return sidebarBadge{kind: badgeCount, text: strconv.Itoa(n)}
			}
		}
		return sidebarBadge{}
	case "/tools/docker":
		a.readSnap()
		a.readDocker()
		a.readGeneral()
		if a.missing(p) {
			return sidebarBadge{kind: badgeNotInstalled}
		}
		for _, is := range a.visibleRawIssues(a.issues()) {
			if issuePage(is) == p.path {
				return sidebarBadge{kind: badgeDotWarning}
			}
		}
		if a.dockerAnswers() {
			return sidebarBadge{kind: badgeDotSuccess}
		}
		return sidebarBadge{}
	case "/tools/databases":
		a.readSnap()
		a.readDB()
		a.readDocker()
		a.readGeneral()
		if a.missing(p) {
			return sidebarBadge{kind: badgeNotInstalled}
		}
		for _, is := range a.visibleRawIssues(a.issues()) {
			if issuePage(is) == p.path {
				return sidebarBadge{kind: badgeDotWarning}
			}
		}
		if n := len(inventory.DatabaseServers(a.Snapshot)); n > 0 {
			return sidebarBadge{kind: badgeCount, text: strconv.Itoa(n)}
		}
		return sidebarBadge{}
	case resourcesPage:
		a.readResources()
		if a.Resources != nil {
			return sidebarBadge{kind: badgeMono, text: fmt.Sprintf("%.0f%%", math.Round(a.Resources.CPU.Total))}
		}
		return sidebarBadge{}
	case pathPage:
		a.readSnap()
		if a.Snapshot != nil {
			if n := pathProblemCount(a.Snapshot.TerminalPath, a.Snapshot.GUIPath); n > 0 {
				return sidebarBadge{kind: badgeWarning, text: strconv.Itoa(n)}
			}
		}
		return sidebarBadge{}
	case kubePage:
		a.readSnap()
		a.readKube()
		if a.missing(p) {
			return sidebarBadge{kind: badgeNotInstalled}
		}
		if cur := kubeCurrent(a.cliState()); cur != nil {
			return sidebarBadge{kind: badgeLabel, text: cur.Name}
		}
		return sidebarBadge{}
	case gitPage:
		a.readSnap()
		a.readForge()
		if a.missing(p) {
			return sidebarBadge{kind: badgeNotInstalled}
		}
		if v := a.version("git"); v != "" {
			return sidebarBadge{kind: badgeMono, text: v}
		}
		return sidebarBadge{}
	case "/tools/jspm":
		a.readSnap()
		if a.missing(p) {
			return sidebarBadge{kind: badgeNotInstalled}
		}
		return sidebarBadge{}
	}
	return sidebarBadge{}
}

// status tells when the computer was last checked, with a button that
// checks it again.
func (a *App) status() {
	c := ui.Current()
	vibrant := c.Vibrancy()
	winHidden := c.WindowHidden()
	tick := ui.NewSignal[uint64](0)

	type tickKey struct {
		taken  time.Time
		hidden bool
		scan   bool
		tick   uint64
	}
	ui.Watch(func() tickKey {
		a.readSnap()
		a.readGeneral()
		var taken time.Time
		if a.Snapshot != nil {
			taken = a.Snapshot.Taken
		}
		return tickKey{
			taken:  taken,
			hidden: a.WindowHidden || winHidden.Get(),
			scan:   a.Scanning,
			tick:   tick.Get(),
		}
	}, func(k, _ tickKey) {
		if k.scan || k.hidden || k.taken.IsZero() {
			return
		}
		_, nextIn := formatChecked(c.Now(), k.taken)
		if nextIn <= 0 {
			return
		}
		cancel := c.After(nextIn, func() {
			tick.Update(func(v uint64) uint64 { return v + 1 })
		})
		ui.OnCleanup(cancel)
	})

	statusText := ui.NewMemo(func() string {
		a.readSnap()
		a.readGeneral()
		tick.Get()
		switch {
		case a.Scanning:
			return locales.Checking()
		case a.Snapshot != nil:
			text, _ := formatChecked(c.Now(), a.Snapshot.Taken)
			return text
		default:
			return locales.NotChecked()
		}
	})
	dotColor := func() style.Color {
		a.readSnap()
		a.readGeneral()
		switch {
		case a.Scanning:
			return pal.Info
		case a.Snapshot != nil:
			return style.Palette.Success
		default:
			return pal.TextFaint
		}
	}
	hoverStyle := style.Dynamic(func() style.Attr {
		if vibrant.Get() {
			return style.Hover(style.Background(pal.SidebarGlassHover))
		}
		return style.Hover(style.Background(pal.SidebarHover))
	})
	themeMode := ui.NewMemo(func() string {
		a.readGeneral()
		if a.themeModeSig != nil {
			_ = a.themeModeSig.Get()
		}
		return a.ThemeMode
	})
	isScanning := ui.NewMemo(func() bool {
		a.readGeneral()
		return a.Scanning
	})

	ui.Row().Style(style.Gap(3), style.Align(style.Center), style.Padding(2, 0, 0, 4)).Children(func() {
		// The status opens what the checks changed.
		status := ui.ButtonBase().Key("changes").Group().Style(
			style.Direction(style.Horizontal), style.Grow(1), style.MinWidth(0),
			style.Gap(5), style.Align(style.Center), style.Radius(6),
		).Label(func() string {
			a.readGeneral()
			return locales.ChangesTitle()
		}).Tooltip(func() string {
			a.readGeneral()
			return locales.ChangesTitle() + " · " + statusText.Get()
		}).OnClick(func() { a.Go(changesPage.path) })
		status.Children(func() {
			ui.Box().Style(style.Width(6), style.Height(6), style.Radius(3), style.NoShrink(true), style.Background(dotColor))
			ui.Text(statusText).Style(
				style.FontSize(11), style.Grow(1), style.MinWidth(0), style.SingleLine(true),
				style.TextColor(pal.TextFaint),
				style.GroupHover(style.TextColor(style.Palette.TextMuted)),
			)
		})

		theme := ui.ButtonBase().Key("theme").Style(
			style.Width(22), style.Height(24), style.Radius(6),
			style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true),
			hoverStyle, colorFade,
		).Label(func() string {
			a.readGeneral()
			_, mode := themeLook(themeMode.Get())
			return locales.ThemeButton(mode)
		}).Tooltip(func() string {
			a.readGeneral()
			_, mode := themeLook(themeMode.Get())
			return locales.ThemeButton(mode)
		}).OnClick(func() {
			a.ThemeMode = nextTheme(a.ThemeMode)
			if a.themeModeSig != nil {
				a.themeModeSig.Set(a.ThemeMode)
			}
			a.Notify()
			a.savePreferences()
		})
		theme.Children(func() {
			ui.Icon(func() *ui.SVG {
				icon, _ := themeLook(themeMode.Get())
				return Icon(icon)
			}).Style(style.Width(12.5), style.Height(12.5), style.TextColor(pal.TextFaint))
		})

		again := ui.ButtonBase().Key("scan-again").Style(
			style.Width(22), style.Height(24), style.Radius(6),
			style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true),
			hoverStyle, colorFade,
		).Label(func() string {
			a.readGeneral()
			return locales.Scan()
		}).Tooltip(func() string {
			a.readGeneral()
			return locales.Scan() + " · " + ui.ShortcutText(ui.Cmd, ui.KeyR)
		}).Disabled(func() bool {
			a.readGeneral()
			return a.OnScan == nil || a.Scanning
		}).OnClick(a.Scan)
		again.Children(func() { spinIcon("refresh-cw", 12, pal.TextFaint, isScanning) })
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

// formatChecked says how long ago taken was relative to now and returns how
// long until the formatted label will next change (0 when static).
func formatChecked(now, taken time.Time) (string, time.Duration) {
	ago := max(now.Sub(taken), 0)
	switch {
	case ago < time.Minute:
		return locales.CheckedJustNow(), time.Minute - ago
	case ago < time.Hour:
		return locales.CheckedMinutesAgo(int(ago / time.Minute)), time.Minute - ago%time.Minute
	case ago < 24*time.Hour:
		return locales.CheckedHoursAgo(int(ago / time.Hour)), time.Hour - ago%time.Hour
	}
	return locales.CheckedOn(taken), 0
}

// formatLiveFreshness formats freshness timestamps for live views on coarse
// 10s / 1m intervals and returns how long until the next update.
func formatLiveFreshness(now, taken time.Time) (string, time.Duration) {
	const step = 10 * time.Second
	since := max(now.Sub(taken), 0)
	switch {
	case since < step:
		return locales.CheckedJustNow(), step - since
	case since < time.Minute:
		return locales.KubeClusterFresh(int(since/step) * 10), step - since%step
	default:
		return formatChecked(now, taken)
	}
}

// liveFreshness formats freshness timestamps for live views (Docker/Kubernetes)
// on coarse 10s / 1m intervals.
func liveFreshness(taken time.Time, _ bool) string {
	text, _ := formatLiveFreshness(windowNow(), taken)
	return text
}

func languageByID(id string) (language, bool) {
	for _, l := range languages {
		if l.id == id {
			return l, true
		}
	}
	return language{}, false
}

// languagesAndNotFound renders the "Languages & runtimes" section (detected
// languages plus any currently open missing language) and the collapsible
// "Not found" section for the remaining languages.
func (a *App) languagesAndNotFound() {
	type langSplit struct {
		shown []string
		rest  []string
	}
	split := ui.NewMemoFunc(func() langSplit {
		a.readSnap()
		a.readGeneral()
		curPath := a.router.Path()
		var out langSplit
		for _, l := range slices.SortedFunc(slices.Values(languages), func(x, y language) int { return a.byTitle(x.title(), y.title()) }) {
			if a.version(l.id) != "" || within(curPath, l.path) {
				out.shown = append(out.shown, l.id)
			} else {
				out.rest = append(out.rest, l.id)
			}
		}
		return out
	}, func(x, y langSplit) bool {
		return slices.Equal(x.shown, y.shown) && slices.Equal(x.rest, y.rest)
	})

	langCollapsed := ui.NewMemo(func() bool {
		a.readNav()
		return a.isSidebarSectionCollapsed("languages")
	})

	ui.Show(func() bool { return len(split.Get().shown) > 0 }, func() {
		a.collapsibleSectionHeader("languages", locales.SectionLanguages, langCollapsed, nil)
		ui.Show(func() bool { return !langCollapsed.Get() }, func() {
			ui.For(func() []string { return split.Get().shown }, func(id string) string { return id }, func(id string) {
				l, ok := languageByID(id)
				if !ok {
					return
				}
				ver := ui.NewMemo(func() string {
					a.readSnap()
					return a.version(l.id)
				})
				a.item(l.page, func() {
					ui.Show(func() bool { return ver.Get() != "" }, func() {
						ui.Text(ver).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint), style.SingleLine(true))
					}, func() {
						a.notInstalledIcon()
					})
				}, "sidebar")
			})
		})
	})

	ui.Show(func() bool { return len(split.Get().rest) > 0 }, func() {
		a.notFound(func() []string { return split.Get().rest })
	})
}

// notInstalledIcon is the end of a sidebar item whose tool the scan did not find.
func (a *App) notInstalledIcon() {
	ui.Icon(Icon("plus")).Style(style.Width(14), style.Height(14), style.TextColor(pal.TextFaint)).
		Tooltip(func() string { a.readGeneral(); return locales.NotInstalledHint() })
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
func (a *App) notFound(rest func() []string) {
	vibrant := ui.Current().Vibrancy()
	isOpen := ui.NewMemo(func() bool {
		a.readNav()
		if a.notFoundOpenSig != nil {
			_ = a.notFoundOpenSig.Get()
		}
		return a.notFoundOpen
	})
	ui.Box().Style(style.Height(8), style.NoShrink(true))
	more := ui.ButtonBase().Key("not-found").Expanded(isOpen).Style(
		style.Height(30), style.NoShrink(true), style.Gap(9), style.Padding(0, 8), style.Radius(8), style.Align(style.Center),
		style.Dynamic(func() style.Attr {
			if vibrant.Get() {
				return style.Hover(style.Background(pal.SidebarGlassHover))
			}
			return style.Hover(style.Background(pal.SidebarHover))
		}),
		colorFade,
	).OnClick(func() {
		a.notFoundOpen = !a.notFoundOpen
		if a.notFoundOpenSig != nil {
			a.notFoundOpenSig.Set(a.notFoundOpen)
		}
		a.NotifyNav()
	})
	more.Children(func() {
		ui.Icon(Icon("layers")).Style(style.Width(16), style.Height(16), style.TextColor(pal.TextFaint))
		ui.Text(func() string { a.readGeneral(); return locales.NotFoundSection() }).
			Style(style.FontSize(13), style.TextColor(pal.TextFaint), style.Grow(1), style.SingleLine(true))
		ui.Text(func() string { return strconv.Itoa(len(rest())) }).
			Style(style.FontSize(11), style.TextColor(pal.TextFaint), style.SingleLine(true))
		disclosureChevron(isOpen, 14)
	})
	ui.Show(isOpen, func() {
		ui.Column().Key("not-found-pages").Style(style.Gap(1), style.NoShrink(true), disclosureMotion).Children(func() {
			ui.For(rest, func(id string) string { return id }, func(id string) {
				if l, ok := languageByID(id); ok {
					a.item(l.page, a.notInstalledIcon, "sidebar")
				}
			})
		})
	})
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

// item is a sidebar entry going to page p; it stands out as a raised card
// while p is shown. end, if not nil, builds what shows on its right.
func (a *App) item(p page, end func(), _ string) {
	isActive := ui.NewMemo(func() bool {
		return within(a.router.Path(), p.path)
	})
	e := ui.ButtonBase().Key(p.path).Group().Style(
		style.Height(30), style.NoShrink(true), style.Gap(9), style.Padding(0, 8),
		style.Radius(8), style.Align(style.Center),
		style.BorderWidth(1), style.BorderColor(style.Transparent),
		style.Background(style.Transparent),
		style.Hover(style.Background(pal.SidebarHover)),
		style.When(isActive,
			style.Background(pal.SidebarChosen),
			style.BorderColor(pal.ControlBorder),
			style.Shadow(style.BoxShadow{Y: 1, Blur: 3, Color: pal.Shadow}),
			style.Hover(style.Background(pal.SidebarChosen)),
		),
		colorFade,
	).OnClick(func() {
		if !within(a.router.Path(), p.path) {
			a.Go(a.entryPath(p.path))
			switch p.path {
			case quotasPage:
				a.maybeRefreshQuotasOnOpen()
			case resourcesPage:
				a.maybeRefreshResourcesOnOpen()
			}
		} else if a.router.Path() != p.path {
			a.Go(p.path)
		}
	})
	e.Children(func() {
		ui.Icon(mustIcon(p.icon)).Style(
			style.Width(16), style.Height(16),
			style.TextColor(style.Palette.TextMuted),
			style.GroupHover(style.TextColor(style.Palette.Text)),
			style.When(isActive,
				style.TextColor(style.Palette.Accent),
				style.GroupHover(style.TextColor(style.Palette.Accent)),
			),
			colorFade,
		)
		ui.Text(func() string { a.readGeneral(); return p.title() }).Style(
			style.FontSize(13), style.FontWeight(500), style.Grow(1), style.SingleLine(true),
			style.TextColor(style.Palette.Text.Alpha(0.78)),
			style.GroupHover(style.TextColor(style.Palette.Text)),
			style.When(isActive, style.TextColor(style.Palette.Text), style.FontWeight(600)),
			colorFade,
		)
		if end != nil {
			end()
		}
	})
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
	a.NotifyNav()
	a.savePreferences()
}

// sidebarSectionAlert returns a status dot color when a collapsed sidebar
// section contains an active warning or danger signal.
func (a *App) sidebarSectionAlert(id string) style.Color {
	switch id {
	case "infra":
		a.readSnap()
		a.readDocker()
		a.readGeneral()
		for _, is := range a.visibleRawIssues(a.issues()) {
			if p := issuePage(is); p == "/tools/docker" || p == "/tools/databases" {
				return style.Palette.Warning
			}
		}
	case "ai":
		a.readAI()
		a.readGeneral()
		if a.Quotas != nil && a.Quotas.LowCount(a.now()) > 0 {
			return style.Palette.Danger
		}
	case "system":
		a.readSnap()
		if a.Snapshot != nil && pathProblemCount(a.Snapshot.TerminalPath, a.Snapshot.GUIPath) > 0 {
			return style.Palette.Warning
		}
	}
	return style.Color{}
}

func (a *App) collapsibleSectionHeader(id string, title func() string, collapsed *ui.Memo[bool], alertColor func() style.Color) {
	hdr := ui.ButtonBase().Key("section:"+id).Group().Style(
		style.Direction(style.Horizontal), style.Align(style.Center), style.Gap(6),
		style.Margin(10, 0, 2, 0), style.Padding(3, 8), style.Radius(6),
	).Expanded(func() bool { return !collapsed.Get() }).Label(func() string {
		a.readGeneral()
		return title()
	}).OnClick(func() { a.toggleSidebarSection(id) })
	hdr.Children(func() {
		ui.Text(func() string { a.readGeneral(); return title() }).Style(
			sidebarMotion,
			style.FontSize(11), style.FontWeight(500),
			style.TextColor(pal.TextFaint),
			style.GroupHover(style.TextColor(style.Palette.TextMuted)),
			style.Grow(1), style.MinWidth(0), style.SingleLine(true),
		)
		if alertColor != nil {
			ui.Show(func() bool { return collapsed.Get() && alertColor().IsSet() }, func() {
				ui.Box().Style(style.Width(6), style.Height(6), style.Radius(3), style.NoShrink(true), style.Background(alertColor))
			})
		}
		disclosureChevron(func() bool { return !collapsed.Get() }, 12).Style(
			style.When(func() bool { return !collapsed.Get() }, style.Opacity(0), style.GroupHover(style.Opacity(1))),
		)
	})
}

// brand is the logo, the app's name and the machine it looks at.
func (a *App) brand() {
	logoOnce.Do(func() { logo, _ = ui.DecodeImage(resources.Logo) })
	machine := ui.NewMemo(func() string {
		a.readGeneral()
		return a.Machine
	})
	ui.Row().Style(style.Gap(10), style.Align(style.Center), style.Padding(2, 8, 14, 8), style.NoShrink(true)).Children(func() {
		ui.Box().Style(
			style.Width(28), style.Height(28), style.Radius(7), style.Overflow(style.Clip),
			style.Shadow(style.BoxShadow{X: 0, Y: 2, Blur: 6, Spread: 0, Color: colorBrandGlow}),
		).Children(func() {
			if bmp, ok := logo.(*ui.Bitmap); ok {
				ui.Image(bmp).Style(style.Width(28), style.Height(28))
			} else if svg, ok := logo.(*ui.SVG); ok {
				ui.Image(svg).Style(style.Width(28), style.Height(28))
			}
		})
		ui.Column().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
			ui.Text("Hearth").Style(style.FontSize(14), style.FontWeight(600), style.SingleLine(true))
			ui.Show(func() bool { return machine.Get() != "" }, func() {
				ui.Text(machine).Style(style.FontSize(11.5), style.TextColor(pal.TextFaint), style.SingleLine(true))
			})
		})
	})
}

// OpenSettings navigates the main window to Settings.
func (a *App) OpenSettings() { a.Go(settings.path) }

// OpenSettingsTab navigates the main window to Settings on a specific tab.
func (a *App) OpenSettingsTab(tab int) {
	if tab >= settingsTabGeneral && tab <= settingsTabData {
		a.settingsTab = tab
		a.Notify()
	}
	a.Go(settings.path)
}

// OpenUpdates navigates the main window to Updates.
func (a *App) OpenUpdates() { a.Go(updatesPage) }

// OpenDocker navigates the main window to Docker.
func (a *App) OpenDocker() { a.Go(dockerPage) }

// OpenDockerContainers opens the selected Docker engine directly on the
// Containers tab, or falls back to the Docker overview when unreachable.
func (a *App) OpenDockerContainers() {
	if a.Snapshot != nil {
		if st, ok := a.Snapshot.Tool("docker"); ok && st.Docker != nil && a.dockerAnswers() && a.dockerOpenable(st.Docker.Selected) {
			a.engine.view = 1
			a.NotifyDocker()
			a.Go(dockerEnginePath(st.Docker.Selected))
			return
		}
	}
	a.Go(dockerPage)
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
		a.NotifyOps()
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
			a.NotifyOps()
			a.Go(dockerPage)
			if onNeedsWindow != nil {
				onNeedsWindow()
			}
			return
		}
		if !a.RunDirect(p, after) {
			a.Go(dockerPage)
			if onNeedsWindow != nil {
				onNeedsWindow()
			}
		}
	})
}

// OpenAgents navigates the main window to the AI Agents page.
func (a *App) OpenAgents() { a.Go("/ai/agents") }

// OpenMCP navigates the main window to the MCP Servers page.
func (a *App) OpenMCP() { a.Go("/ai/mcp") }

// OpenPorts navigates the main window to the Ports page.
func (a *App) OpenPorts() { a.Go(portsPage) }

// OpenProject navigates the main window to a project's page.
func (a *App) OpenProject(dir string) {
	a.scriptLogsKey = ""
	a.NotifyDrawers()
	if dir == "" {
		a.Go("/projects")
		return
	}
	a.Go(projectPath(dir))
}

// OpenProjectServices navigates directly to a project's Run tab.
func (a *App) OpenProjectServices(dir string) {
	a.scriptLogsKey = ""
	a.NotifyDrawers()
	if dir == "" {
		a.Go("/projects")
		return
	}
	a.projectTabDir = dir
	a.projectTab = 0
	a.Notify()
	a.Go(projectPath(dir))
}

// OpenProjectScriptLogs navigates to a project's Services tab with the given
// script's log drawer open.
func (a *App) OpenProjectScriptLogs(dir, source, name string) {
	a.OpenProjectServices(dir)
	a.openProjectScriptLogs(scriptRunKey(dir, source, name))
}

// OpenKube navigates the main window to the Kubernetes page.
func (a *App) OpenKube() { a.Go(kubePage) }

// OpenQuotas navigates the main window to the AI Quotas & limits page.
func (a *App) OpenQuotas() {
	a.Go(quotasPage)
	a.maybeRefreshQuotasOnOpen()
}

// OpenUsage navigates the main window to the AI Usage page.
func (a *App) OpenUsage() {
	a.Go(usagePage)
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
	a.Go(resourcesPage)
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
	case serverLivePage:
		return a.servers.connected && !a.servers.connecting && !a.servers.pollPaused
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
	a.Notify()
}

// ClearRadarRefreshing clears the radar refresh spinner when a background
// refresh is canceled or times out, and drains any coalesced pending refresh.
func (a *App) ClearRadarRefreshing() {
	a.RadarRefreshing = false
	a.NotifyAI()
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
	a.NotifyAI()
	a.RefreshRadar(func(sessions []inventory.ActiveAgentSession) {
		a.RadarRefreshing = false
		a.RadarSessions = sessions
		a.NotifyAI()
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
	a.NotifyScan()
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
			a.NotifyScan()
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
	a.NotifyScan()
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
	a.NotifyKube()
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
	a.NotifyDocker()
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
	a.NotifyAI()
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
