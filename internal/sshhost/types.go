// Package sshhost provides a pure-Go, zero-agent SSH client, ~/.ssh/config
// reader, strict known_hosts verifier, multiplexed remote Linux inspector,
// interactive PTY terminal bridge, and local port-forward manager.
package sshhost

import (
	"net"
	"time"

	"golang.org/x/crypto/ssh"
)

// ConfigEntry represents one non-wildcard Host entry parsed from ~/.ssh/config
// (including nested Include files).
type ConfigEntry struct {
	Alias        string
	HostName     string
	Port         int
	User         string
	IdentityFile string
	ProxyJump    string
	ProxyCommand string
	SourceFile   string
}

// EffectiveHost returns HostName when specified, otherwise Alias.
func (e ConfigEntry) EffectiveHost() string {
	if e.HostName != "" {
		return e.HostName
	}
	return e.Alias
}

// EffectivePort returns Port when > 0, otherwise 22.
func (e ConfigEntry) EffectivePort() int {
	if e.Port > 0 && e.Port <= 65535 {
		return e.Port
	}
	return 22
}

// ConnectOptions specifies everything needed to establish a multiplexed SSH
// connection without leaking secrets into logs or errors.
type ConnectOptions struct {
	ID           string
	Name         string
	SSHAlias     string
	Host         string
	Port         int
	User         string
	AuthMode     string // "key" or "password"
	KeyPath      string
	Passphrase   string
	Password     string
	ProxyJump    string
	ProxyCommand string
	// ConfigPath overrides ~/.ssh/config (used by tests).
	ConfigPath string
	// KnownHostsPath overrides ~/.ssh/known_hosts (used by tests).
	KnownHostsPath string
	// HostKeyCallback overrides strict known_hosts when explicitly provided (tests).
	HostKeyCallback ssh.HostKeyCallback
	// DisableAgent skips local ssh-agent lookup (used by deterministic tests).
	DisableAgent bool
	// Timeout bounds TCP dial and SSH handshake (defaults to 12s).
	Timeout time.Duration
}

// CommandRecord logs one read-only or user-confirmed command executed over the
// SSH session so the user has full transparency in the session command log.
type CommandRecord struct {
	At       time.Time
	Command  string
	Duration time.Duration
	ExitCode int
	Err      string
	ReadOnly bool
}

// CPUStat holds raw /proc/stat CPU counters for accurate delta calculation.
type CPUStat struct {
	User, Nice, System, Idle, IOWait, IRQ, SoftIRQ, Steal uint64
}

// Total returns the sum of all CPU jiffies.
func (c CPUStat) Total() uint64 {
	return c.User + c.Nice + c.System + c.Idle + c.IOWait + c.IRQ + c.SoftIRQ + c.Steal
}

// Active returns non-idle jiffies.
func (c CPUStat) Active() uint64 {
	return c.Total() - c.Idle - c.IOWait
}

// DiskUsage holds one mounted filesystem entry from `df -P -k`.
type DiskUsage struct {
	Filesystem string
	Mount      string
	TotalBytes uint64
	UsedBytes  uint64
	AvailBytes uint64
	UsedPct    float64
}

// RemoteProcess holds one row from `ps` on the remote host.
type RemoteProcess struct {
	PID        int
	Command    string
	CPUPercent float64
	MemPercent float64
	RSSBytes   uint64
}

// Overview holds zero-agent system metrics collected from /proc, df, and uname.
type Overview struct {
	Taken           time.Time
	Hostname        string
	OSName          string
	Kernel          string
	Arch            string
	CPUs            int
	CPUPercent      float64
	CPUUserPercent  float64
	CPUSysPercent   float64
	IOWaitPercent   float64
	CPUStat         CPUStat
	Load1           float64
	Load5           float64
	Load15          float64
	UptimeSeconds   uint64
	MemTotalBytes   uint64
	MemUsedBytes    uint64
	MemAvailBytes   uint64
	MemCachedBytes  uint64
	SwapTotalBytes  uint64
	SwapUsedBytes   uint64
	Disks           []DiskUsage
	TopProcesses    []RemoteProcess
	RemoteAddr      string
	HostFingerprint string
	ProxyInfo       string
}

// SystemdUnit represents one Linux systemd service unit.
type SystemdUnit struct {
	Name        string
	LoadState   string
	ActiveState string // active, failed, inactive, activating...
	SubState    string // running, exited, dead, failed...
	Description string
	MemoryBytes uint64
}

// ListenPort represents one TCP listening socket on the remote host.
type ListenPort struct {
	BindAddr string // 127.0.0.1, 0.0.0.0, ::1, ::
	Port     int
	Process  string
	PID      int
	Public   bool
}

// BridgeKind identifies an existing Hearth surface that can connect to a service
// discovered on the remote server.
type BridgeKind string

const (
	BridgePostgres BridgeKind = "postgres"
	BridgeMySQL    BridgeKind = "mysql"
	BridgeRedis    BridgeKind = "redis"
	BridgeDocker   BridgeKind = "docker"
)

// DetectedBridge describes a database or Docker engine passively detected on
// the remote server without requiring sudo.
type DetectedBridge struct {
	Kind       BridgeKind
	Title      string
	Subtitle   string
	RemoteHost string
	RemotePort int
	SocketPath string
	Available  bool
}

// ServicesSnapshot combines systemd units, listening TCP ports, and bridges.
type ServicesSnapshot struct {
	Taken            time.Time
	SystemdAvailable bool
	Units            []SystemdUnit
	Ports            []ListenPort
	Bridges          []DetectedBridge
	NoSudoNotice     bool
}

// TunnelInfo describes an active SSH local port-forward managed by Hearth.
type TunnelInfo struct {
	ID           string
	ServerID     string
	ServerName   string
	ServerEnv    string
	LocalPort    int
	RemoteHost   string
	RemotePort   int
	RemoteSocket string // non-empty when forwarding a remote unix socket (e.g. /var/run/docker.sock)
	ServiceHint  string // e.g. "postgres", "redis", "docker"
	StartedAt    time.Time
}

// ExecSpec describes an interactive SSH shell tab in the embedded terminal drawer.
type ExecSpec struct {
	ServerID string
	Title    string
	Target   string // user@host display
	Shell    string
	Cols     uint16
	Rows     uint16
}

// FilePreview holds a bounded read-only preview of a remote config or log file.
type FilePreview struct {
	Path      string
	Content   string
	SizeBytes int64
	Truncated bool
	MaskedEnv bool
}

// UnknownHostKeyError is returned when connecting to a host not yet present in
// ~/.ssh/known_hosts so the UI can display its SHA-256 fingerprint for approval.
type UnknownHostKeyError struct {
	Hostname      string
	RemoteAddr    net.Addr
	KeyType       string
	Fingerprint   string
	PublicKey     ssh.PublicKey
	KnownHosts    string
	AuthorizedKey string
}

func (e *UnknownHostKeyError) Error() string {
	return "unknown SSH host key for " + e.Hostname + " (" + e.KeyType + " " + e.Fingerprint + ")"
}

// HostKeyMismatchError is returned when a host's presented key differs from the
// entry recorded in ~/.ssh/known_hosts (possible MITM or server rebuild).
type HostKeyMismatchError struct {
	Hostname    string
	KeyType     string
	Fingerprint string
	KnownHosts  string
}

func (e *HostKeyMismatchError) Error() string {
	return "SSH host key mismatch for " + e.Hostname + " (" + e.KeyType + " " + e.Fingerprint + ") in " + e.KnownHosts
}
