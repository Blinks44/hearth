// Package sysmon samples local CPU, memory, disk, and process metrics
// strictly read-only across macOS, Linux, and Windows without cgo.
package sysmon

import "time"

// CoreKind distinguishes hybrid performance/efficiency cores from uniform cores.
type CoreKind int

const (
	CoreUniform CoreKind = iota
	CorePerformance
	CoreEfficiency
)

// CoreUsage holds the latest utilization for a single logical CPU core.
type CoreUsage struct {
	Index   int
	Label   string // e.g. "P1", "E1", "C1"
	Kind    CoreKind
	Percent float64 // 0..100
	User    float64 // 0..100
	System  float64 // 0..100
}

// ThermalState is the OS-reported thermal pressure when available (macOS).
type ThermalState int

const (
	ThermalUnknown ThermalState = iota
	ThermalNominal
	ThermalFair
	ThermalSerious
	ThermalCritical
)

// CPUSnapshot holds aggregate and per-core CPU utilization.
type CPUSnapshot struct {
	Model       string
	Total       float64 // 0..100
	User        float64 // 0..100
	System      float64 // 0..100
	Idle        float64 // 0..100
	Load1       float64
	Load5       float64
	Load15      float64
	HasLoadAvg  bool
	Cores       []CoreUsage
	HasHybrid   bool
	PerfCores   int
	EffCores    int
	PerfPercent float64
	EffPercent  float64
	Thermal     ThermalState
}

// MemoryPressure categorizes current RAM pressure.
type MemoryPressure int

const (
	PressureNormal MemoryPressure = iota
	PressureWarning
	PressureCritical
)

// MemorySnapshot holds physical RAM and swap usage.
type MemorySnapshot struct {
	Total       uint64
	Used        uint64
	Active      uint64
	Cached      uint64
	Available   uint64
	SwapTotal   uint64
	SwapUsed    uint64
	UsedPercent float64 // 0..100
	Pressure    MemoryPressure
}

// DiskSnapshot holds primary volume capacity and recent I/O throughput.
type DiskSnapshot struct {
	Mount            string
	Label            string
	FileSystem       string
	Total            uint64
	Used             uint64
	Free             uint64
	UsedPercent      float64 // 0..100
	ReadBytesPerSec  float64
	WriteBytesPerSec float64
	HasThroughput    bool
}

// DevCategory classifies a process for Hearth's dev-stack attribution.
type DevCategory int

const (
	CatOther DevCategory = iota
	CatModels
	CatEditorLSP
	CatDocker
	CatDevServer
	CatDatabase
)

// ProcessInfo describes a running process with redacted arguments and dev attribution.
type ProcessInfo struct {
	PID      int
	PPID     int
	Threads  int
	Name     string
	Path     string
	CWD      string
	Detail   string // short redacted subtitle (e.g. ":7007", "language server")
	Args     []string
	Own      bool
	CPU      float64 // 0..100 normalized to total machine CPU capacity
	MemBytes uint64
	Category DevCategory
	Badge    string   // short badge label (e.g. "Storybook", "LSP", "Docker", "Models", "DB", "Editor")
	Project  string   // matched Hearth project name when known
	Port     string   // matched listening TCP port when known
	Ports    []string // all matched listening TCP ports when known
}

// ProcessDetail holds extra on-demand details for a single inspected process.
type ProcessDetail struct {
	PID     int
	CWD     string
	Threads int
}

// DevCategoryUsage aggregates memory and CPU for one dev-stack bucket.
type DevCategoryUsage struct {
	Category   DevCategory
	MemBytes   uint64
	CPUPercent float64
	Count      int
}

// DevStackSummary aggregates resources used by recognized developer tools.
type DevStackSummary struct {
	MemBytes     uint64
	CPUPercent   float64
	ProcessCount int
	Categories   []DevCategoryUsage
}

// HistoryPoint is one timestamped CPU utilization point in the rolling window.
type HistoryPoint struct {
	At     time.Time
	Total  float64
	User   float64
	System float64
}

// NetworkSnapshot holds aggregate non-loopback network throughput and session totals.
type NetworkSnapshot struct {
	RxBytesPerSec float64
	TxBytesPerSec float64
	RxSession     uint64
	TxSession     uint64
	HasThroughput bool
}

// NetHistoryPoint is one timestamped network throughput point in the rolling 1m window.
type NetHistoryPoint struct {
	At            time.Time
	RxBytesPerSec float64
	TxBytesPerSec float64
}

// Snapshot is a complete point-in-time read of local machine resources.
type Snapshot struct {
	Taken      time.Time
	CPU        CPUSnapshot
	Memory     MemorySnapshot
	Disk       DiskSnapshot
	Network    NetworkSnapshot
	Processes  []ProcessInfo
	DevStack   DevStackSummary
	History    []HistoryPoint    // ~1 minute high-resolution (~2s cadence)
	History1h  []HistoryPoint    // ~1 hour medium-resolution (~10s cadence)
	History12h []HistoryPoint    // ~12 hours coarse-resolution (1m buckets)
	NetHistory []NetHistoryPoint // ~1 minute high-resolution (~2s cadence)
}

// SampleOptions controls optional parts of a sample pass.
type SampleOptions struct {
	// IncludeProcesses enables per-process enumeration and dev-stack attribution.
	// Tray-only polling leaves this false for sub-millisecond overhead.
	IncludeProcesses bool
}
