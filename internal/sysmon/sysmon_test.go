package sysmon

import (
	"context"
	"math"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/projects"
	"github.com/Blinks44/hearth/internal/run"
)

func TestParseLinuxProcStat(t *testing.T) {
	t.Parallel()
	const sample = `cpu  1000 100 500 8000 200 50 150 0 0 0
cpu0 500 50 250 4000 100 25 75 0 0 0
cpu1 500 50 250 4000 100 25 75 0 0 0
intr 12345
ctxt 67890
`
	total, cores := parseLinuxProcStat(sample)
	if len(cores) != 2 {
		t.Fatalf("cores = %d, want 2", len(cores))
	}
	if total.user != 1100 || total.system != 700 || total.idle != 8200 || total.total != 10000 {
		t.Fatalf("unexpected total ticks: %+v", total)
	}
	if cores[0].user != 550 || cores[0].system != 350 || cores[0].idle != 4100 || cores[0].total != 5000 {
		t.Fatalf("unexpected core0 ticks: %+v", cores[0])
	}
}

func TestParseLinuxMeminfo(t *testing.T) {
	t.Parallel()
	const sample = `MemTotal:       16384000 kB
MemFree:         2048000 kB
MemAvailable:    8192000 kB
Buffers:          512000 kB
Cached:          4096000 kB
Active:          6144000 kB
SReclaimable:     512000 kB
Shmem:            256000 kB
SwapTotal:       4096000 kB
SwapFree:        3072000 kB
`
	m := parseLinuxMeminfo(sample)
	if m.Total != 16384000*1024 {
		t.Fatalf("Total = %d, want %d", m.Total, 16384000*1024)
	}
	if m.Available != 8192000*1024 {
		t.Fatalf("Available = %d, want %d", m.Available, 8192000*1024)
	}
	if m.Used != 8192000*1024 {
		t.Fatalf("Used = %d, want %d", m.Used, 8192000*1024)
	}
	if math.Abs(m.UsedPercent-50) > 0.1 {
		t.Fatalf("UsedPercent = %.2f, want 50", m.UsedPercent)
	}
	if m.SwapTotal != 4096000*1024 || m.SwapUsed != 1024000*1024 {
		t.Fatalf("Swap = %d / %d", m.SwapUsed, m.SwapTotal)
	}
}

func TestParseLinuxLoadavg(t *testing.T) {
	t.Parallel()
	l1, l5, l15, ok := parseLinuxLoadavg("1.25 0.90 0.75 2/512 9999\n")
	if !ok {
		t.Fatal("expected ok=true")
	}
	if l1 != 1.25 || l5 != 0.90 || l15 != 0.75 {
		t.Fatalf("got %.2f %.2f %.2f", l1, l5, l15)
	}
}

func TestParseLinuxDiskstats(t *testing.T) {
	t.Parallel()
	const sample = `   7       0 loop0 100 0 800 0 0 0 0 0 0 0 0
   8       0 sda 1000 0 2000 0 500 0 1000 0 0 0 0
   8       1 sda1 1000 0 2000 0 500 0 1000 0 0 0 0
 259       0 nvme0n1 500 0 4000 0 250 0 2000 0 0 0 0
 259       1 nvme0n1p1 500 0 4000 0 250 0 2000 0 0 0 0
`
	c := parseLinuxDiskstats(sample)
	if !c.ok {
		t.Fatal("expected ok=true")
	}
	// Should count only whole disks sda + nvme0n1 (not loop0, sda1, nvme0n1p1).
	wantRead := uint64(2000+4000) * 512
	wantWrite := uint64(1000+2000) * 512
	if c.readBytes != wantRead || c.writeBytes != wantWrite {
		t.Fatalf("got read=%d write=%d, want %d/%d", c.readBytes, c.writeBytes, wantRead, wantWrite)
	}
}

func TestParseLinuxProcPIDStat(t *testing.T) {
	t.Parallel()
	const sample = "42 (Web Content (1)) S 1 42 42 0 -1 4194304 100 0 0 0 250 75 0 0 20 0 1 0 1000 0 0"
	comm, ppid, ticks, ok := parseLinuxProcPIDStat(sample)
	if !ok {
		t.Fatal("expected ok=true")
	}
	if comm != "Web Content (1)" {
		t.Fatalf("comm = %q", comm)
	}
	if ppid != 1 {
		t.Fatalf("ppid = %d, want 1", ppid)
	}
	if ticks != 325 {
		t.Fatalf("ticks = %d, want 325", ticks)
	}
}

func TestParseLinuxProcStatus(t *testing.T) {
	t.Parallel()
	const sample = "Name:\tnode\nUid:\t1000\t1000\t1000\t1000\nThreads:\t14\nVmRSS:\t204800 kB\n"
	uid, threads, rss := parseLinuxProcStatus(sample)
	if uid != 1000 || threads != 14 || rss != 204800*1024 {
		t.Fatalf("got uid=%d threads=%d rss=%d", uid, threads, rss)
	}
}

func TestParseLinuxCPUModel(t *testing.T) {
	t.Parallel()
	const sample = `processor	: 0
vendor_id	: GenuineIntel
model name	: Intel(R) Core(TM) i7-13700K
`
	if got := parseLinuxCPUModel(sample); got != "Intel(R) Core(TM) i7-13700K" {
		t.Fatalf("got %q", got)
	}
	const armSample = `processor	: 0
Hardware	: Apple Silicon Virtual Machine
`
	if got := parseLinuxCPUModel(armSample); got != "Apple Silicon Virtual Machine" {
		t.Fatalf("got %q", got)
	}
}

func TestParseDarwinPS(t *testing.T) {
	t.Parallel()
	const summary = `  101   50 501  80.0 102400 /usr/local/bin/node
  202    1   0  20.0 204800 /Applications/Docker.app/Contents/MacOS/com.docker.backend
`
	const args = `  101 /usr/local/bin/node /Users/dev/app/node_modules/.bin/storybook dev --token=secret123
  202 /Applications/Docker.app/Contents/MacOS/com.docker.backend
`
	procs := parseDarwinPS(summary, args, 501, 4)
	if len(procs) != 2 {
		t.Fatalf("got %d procs, want 2", len(procs))
	}
	if procs[0].PID != 101 || procs[0].PPID != 50 || !procs[0].Own || math.Abs(procs[0].CPU-20.0) > 0.01 || procs[0].MemBytes != 102400*1024 {
		t.Fatalf("unexpected proc[0]: %+v", procs[0])
	}
	if procs[1].PID != 202 || procs[1].PPID != 1 || procs[1].Own || procs[1].Name != "com.docker.backend" {
		t.Fatalf("unexpected proc[1]: %+v", procs[1])
	}
}

func TestParseDarwinProcessDetails(t *testing.T) {
	t.Parallel()
	const lsofOut = "p48210\nfcwd\nn/Users/dev/moduix\n"
	if got := parseDarwinLsofCWD(lsofOut); got != "/Users/dev/moduix" {
		t.Fatalf("cwd = %q, want /Users/dev/moduix", got)
	}
	const psThreads = "USER   PID  %CPU %MEM\ndev  48210   1.0  0.5\n     48210   0.0  0.5\n     48210   0.0  0.5\n"
	if got := parseDarwinThreadCount(psThreads); got != 3 {
		t.Fatalf("threads = %d, want 3", got)
	}
}

func TestComputeCPUSnapshotHybridAndUniform(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		hasHybrid  bool
		perf, eff  int
		nCores     int
		wantLabels []string
		wantHybrid bool
	}{
		{
			name:       "apple silicon 4P+2E",
			hasHybrid:  true,
			perf:       4,
			eff:        2,
			nCores:     6,
			wantLabels: []string{"P1", "P2", "P3", "P4", "E1", "E2"},
			wantHybrid: true,
		},
		{
			name:       "uniform 4 cores",
			hasHybrid:  false,
			nCores:     4,
			wantLabels: []string{"C1", "C2", "C3", "C4"},
			wantHybrid: false,
		},
		{
			name:       "mismatched hybrid falls back to uniform",
			hasHybrid:  true,
			perf:       4,
			eff:        4,
			nCores:     6,
			wantLabels: []string{"C1", "C2", "C3", "C4", "C5", "C6"},
			wantHybrid: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			prev := make([]cpuTicks, tt.nCores)
			cur := make([]cpuTicks, tt.nCores)
			for i := range tt.nCores {
				prev[i] = cpuTicks{user: 100, system: 50, idle: 850, total: 1000}
				cur[i] = cpuTicks{user: 150, system: 75, idle: 875, total: 1100} // 75% busy (50u + 25s)
			}
			snap := computeCPUSnapshot(
				cpuTicks{user: 100, system: 50, idle: 850, total: 1000},
				cpuTicks{user: 150, system: 75, idle: 875, total: 1100},
				prev, cur, "Test CPU", tt.hasHybrid, tt.perf, tt.eff, cpuMeta{},
			)
			if snap.HasHybrid != tt.wantHybrid {
				t.Fatalf("HasHybrid = %v, want %v", snap.HasHybrid, tt.wantHybrid)
			}
			gotLabels := make([]string, len(snap.Cores))
			for i, c := range snap.Cores {
				gotLabels[i] = c.Label
				if math.Abs(c.Percent-75) > 0.1 {
					t.Errorf("core %d pct = %.1f, want 75", i, c.Percent)
				}
			}
			if !slices.Equal(gotLabels, tt.wantLabels) {
				t.Fatalf("labels = %v, want %v", gotLabels, tt.wantLabels)
			}
		})
	}
}

func TestClassifyProcessesAndRedaction(t *testing.T) {
	t.Parallel()
	inv := &inventory.Snapshot{
		Tools: []inventory.ToolState{
			{
				Tool: "databases",
				Databases: &inventory.DatabaseState{
					Listeners: []inventory.DatabaseListener{
						{
							PID:     "1001",
							Port:    "7007",
							Process: "node",
							Path:    "/usr/local/bin/node",
							Dirs:    []string{"/Users/dev/moduix"},
							Args:    []string{"node", "storybook", "dev", "-p", "7007"},
						},
					},
				},
			},
		},
	}
	projs := []projects.Project{
		{Dir: "/Users/dev/moduix"},
		{Dir: "/Users/dev/hearth"},
	}

	raw := []ProcessInfo{
		{
			PID:      1001,
			Name:     "node",
			Path:     "/usr/local/bin/node",
			Args:     []string{"node", "storybook", "dev", "--api-key=supersecret123"},
			Own:      true,
			CPU:      12.4,
			MemBytes: 412 * 1024 * 1024,
		},
		{
			PID:      1002,
			Name:     "gopls",
			Path:     "/Users/dev/go/bin/gopls",
			Args:     []string{"gopls", "-cwd=/Users/dev/hearth"},
			Own:      true,
			CPU:      8.2,
			MemBytes: 1100 * 1024 * 1024,
		},
		{
			PID:      1003,
			Name:     "ollama",
			Path:     "/usr/local/bin/ollama",
			Args:     []string{"ollama", "runner", "--model", "qwen2.5-coder:7b"},
			Own:      true,
			CPU:      3.1,
			MemBytes: 4100 * 1024 * 1024,
		},
		{
			PID:      1004,
			Name:     "limactl",
			Path:     "/opt/homebrew/bin/limactl",
			Args:     []string{"limactl", "hostagent", "colima"},
			Own:      true,
			CPU:      6.4,
			MemBytes: 1800 * 1024 * 1024,
		},
		{
			PID:      1005,
			Name:     "Finder",
			Path:     "/System/Library/CoreServices/Finder.app/Contents/MacOS/Finder",
			Own:      true,
			CPU:      0.2,
			MemBytes: 120 * 1024 * 1024,
		},
	}

	procs, summary := ClassifyProcesses(raw, inv, projs)
	if len(procs) != 5 {
		t.Fatalf("len(procs) = %d, want 5", len(procs))
	}
	if summary.ProcessCount != 4 {
		t.Fatalf("DevStack.ProcessCount = %d, want 4", summary.ProcessCount)
	}
	if summary.MemBytes == 0 || summary.CPUPercent < 29 {
		t.Fatalf("unexpected DevStack summary: %+v", summary)
	}

	byPID := map[int]ProcessInfo{}
	for _, p := range procs {
		byPID[p.PID] = p
	}
	if byPID[1001].Category != CatDevServer || byPID[1001].Badge != "Storybook" || byPID[1001].Project != "moduix" || byPID[1001].Port != "7007" {
		t.Fatalf("unexpected storybook classification: %+v", byPID[1001])
	}
	if strings.Contains(strings.Join(byPID[1001].Args, " "), "supersecret123") {
		t.Fatalf("secret leaked in process Args: %v", byPID[1001].Args)
	}
	if byPID[1002].Category != CatEditorLSP || byPID[1002].Badge != "LSP" || byPID[1002].Project != "hearth" {
		t.Fatalf("unexpected gopls classification: %+v", byPID[1002])
	}
	if byPID[1003].Category != CatModels || byPID[1003].Detail != "qwen2.5-coder:7b" {
		t.Fatalf("unexpected ollama classification: %+v", byPID[1003])
	}
	if byPID[1004].Category != CatDocker || byPID[1004].Detail != "Colima" {
		t.Fatalf("unexpected colima classification: %+v", byPID[1004])
	}
	if byPID[1005].Category != CatOther {
		t.Fatalf("Finder should be CatOther, got %+v", byPID[1005])
	}
}

func TestSamplerLiveSmoke(t *testing.T) {
	s := NewSampler(run.Exec{})
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	snap := s.Sample(ctx, nil, nil, SampleOptions{IncludeProcesses: true})
	if len(snap.CPU.Cores) != runtime.NumCPU() {
		t.Errorf("cores = %d, want runtime.NumCPU()=%d", len(snap.CPU.Cores), runtime.NumCPU())
	}
	if snap.Memory.Total == 0 {
		t.Errorf("Memory.Total = 0, want > 0")
	}
	if snap.Memory.Used == 0 || snap.Memory.Used > snap.Memory.Total {
		t.Errorf("Memory.Used = %d out of range (Total=%d)", snap.Memory.Used, snap.Memory.Total)
	}
	if snap.Disk.Total == 0 {
		t.Errorf("Disk.Total = 0, want > 0")
	}
	if len(snap.History) != 1 {
		t.Errorf("History len = %d, want 1", len(snap.History))
	}
	if len(snap.Processes) == 0 {
		t.Errorf("expected at least 1 process in live smoke test")
	}

	// Second sample should extend history and compute delta without warmup sleep.
	snap2 := s.Sample(ctx, nil, nil, SampleOptions{IncludeProcesses: false})
	if len(snap2.History) != 2 {
		t.Errorf("History len after 2nd sample = %d, want 2", len(snap2.History))
	}
	t.Logf("OS=%s CPU=%q cores=%d (hybrid=%v P=%d E=%d) total=%.1f%% thermal=%v RAM=%.1f/%.1fGiB (active=%.1f cached=%.1f swap=%.2f) Disk=%.0f/%.0fGB (%s %s, io=%v) procs=%d",
		runtime.GOOS, snap.CPU.Model, len(snap.CPU.Cores), snap.CPU.HasHybrid, snap.CPU.PerfCores, snap.CPU.EffCores,
		snap.CPU.Total, snap.CPU.Thermal,
		float64(snap.Memory.Used)/(1<<30), float64(snap.Memory.Total)/(1<<30),
		float64(snap.Memory.Active)/(1<<30), float64(snap.Memory.Cached)/(1<<30), float64(snap.Memory.SwapUsed)/(1<<30),
		float64(snap.Disk.Free)/1e9, float64(snap.Disk.Total)/1e9, snap.Disk.Label, snap.Disk.FileSystem, snap2.Disk.HasThroughput,
		len(snap.Processes),
	)
}

func TestRollingHistoryBucketingAndBackgroundSample(t *testing.T) {
	t.Parallel()

	s := NewSampler(nil)
	base := time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC)

	// Record five 2-second samples inside the same 10-second bucket (10:00:00..10:00:08)
	// and two samples in the next minute (10:01:02, 10:01:12).
	s.mu.Lock()
	for i := range 5 {
		s.recordHistoryLocked(base.Add(time.Duration(i*2)*time.Second), float64(10*(i+1)), float64(8*(i+1)), float64(2*(i+1)))
	}
	s.recordHistoryLocked(base.Add(62*time.Second), 80, 60, 20)
	h1m, h1h, h12h := s.recordHistoryLocked(base.Add(72*time.Second), 40, 30, 10)
	s.mu.Unlock()

	if len(h1m) != 7 {
		t.Fatalf("h1m len = %d, want 7", len(h1m))
	}
	// 1h uses 10s buckets: [10:00:00..09], [10:01:00..09], [10:01:10..19] => 3 buckets.
	if len(h1h) != 3 {
		t.Fatalf("h1h len = %d, want 3 (got %+v)", len(h1h), h1h)
	}
	// First 10s bucket averaged 10,20,30,40,50 => 30.
	if math.Abs(h1h[0].Total-30) > 0.01 {
		t.Fatalf("h1h[0].Total = %.2f, want 30.0", h1h[0].Total)
	}
	// 12h uses 1m buckets: [10:00], [10:01] => 2 buckets; second bucket averaged 80 and 40 => 60.
	if len(h12h) != 2 {
		t.Fatalf("h12h len = %d, want 2 (got %+v)", len(h12h), h12h)
	}
	if math.Abs(h12h[1].Total-60) > 0.01 {
		t.Fatalf("h12h[1].Total = %.2f, want 60.0", h12h[1].Total)
	}

	// Live background sampler: first call seeds baseline, second appends to all 3 buffers.
	bg := NewSampler(nil)
	bg.SampleBackgroundCPU()
	bg.SampleBackgroundCPU()
	bg.mu.Lock()
	got1m, got1h, got12h := len(bg.history), len(bg.history1h), len(bg.history12h)
	bg.mu.Unlock()
	if got1m != 1 || got1h != 1 || got12h != 1 {
		t.Fatalf("expected 1 point after seed+sample in all buffers; got 1m=%d 1h=%d 12h=%d", got1m, got1h, got12h)
	}
}

func TestClassifyProcessesRetainsAllDevStack(t *testing.T) {
	t.Parallel()
	var raw []ProcessInfo
	// 55 high-RSS unrelated processes that would crowd out low-RSS dev-stack processes under naive top-48 truncation.
	for i := range 55 {
		raw = append(raw, ProcessInfo{
			PID:      2000 + i,
			Name:     "Chrome Helper",
			MemBytes: uint64(500+i) * 1024 * 1024,
			CPU:      1.0,
		})
	}
	for i := range 5 {
		raw = append(raw, ProcessInfo{
			PID:      3000 + i,
			Name:     "postgres",
			MemBytes: uint64(10+i) * 1024 * 1024,
			CPU:      0.1,
		})
	}
	procs, dev := ClassifyProcesses(raw, nil, nil)
	if dev.ProcessCount != 5 {
		t.Fatalf("DevStack.ProcessCount = %d, want 5", dev.ProcessCount)
	}
	devRows := 0
	for _, p := range procs {
		if p.Category != CatOther {
			devRows++
		}
	}
	if devRows != dev.ProcessCount {
		t.Errorf("returned dev-stack rows = %d, want %d (matching DevStack.ProcessCount)", devRows, dev.ProcessCount)
	}
}

func TestClassifyProcessesIgnoresAirportd(t *testing.T) {
	t.Parallel()
	raw := []ProcessInfo{
		{PID: 170, Name: "airportd", Path: "/usr/libexec/airportd", MemBytes: 22 * 1024 * 1024},
		{PID: 171, Name: "air", Path: "/Users/dev/go/bin/air", MemBytes: 18 * 1024 * 1024},
	}
	procs, dev := ClassifyProcesses(raw, nil, nil)
	if dev.ProcessCount != 1 {
		t.Fatalf("DevStack.ProcessCount = %d, want 1 (only air, not airportd)", dev.ProcessCount)
	}
	for _, p := range procs {
		if p.Name == "airportd" && p.Category != CatOther {
			t.Errorf("airportd misclassified as %v (%q)", p.Category, p.Badge)
		}
		if p.Name == "air" && p.Badge != "Air" {
			t.Errorf("air badge = %q, want Air", p.Badge)
		}
	}
}
