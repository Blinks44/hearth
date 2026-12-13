package sysmon

import (
	"context"
	"encoding/binary"
	"math"
	"os"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/shirou/gopsutil/v4/cpu"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/projects"
	"github.com/Blinks44/hearth/internal/run"
)

func TestTimesStatToTicks(t *testing.T) {
	t.Parallel()
	got := timesStatToTicks(cpu.TimesStat{
		User:    10.0,
		Nice:    1.0,
		System:  5.0,
		Idle:    80.0,
		Iowait:  2.0,
		Irq:     0.5,
		Softirq: 1.5,
		Steal:   0.0,
		Guest:   3.0, // already accounted in User on Linux, must not double-count
	})
	if got.user != 11.0 || got.system != 7.0 || got.idle != 82.0 || got.total != 100.0 {
		t.Fatalf("unexpected ticks: %+v", got)
	}
}

func TestIsWholeLinuxDisk(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		want bool
	}{
		{"sda", true},
		{"sda1", false},
		{"vda", true},
		{"vda2", false},
		{"nvme0n1", true},
		{"nvme0n1p1", false},
		{"mmcblk0", true},
		{"mmcblk0p1", false},
		{"loop0", false},
		{"dm-0", false},
		{"zram0", false},
	}
	for _, tt := range tests {
		if got := isWholeLinuxDisk(tt.name); got != tt.want {
			t.Errorf("isWholeLinuxDisk(%q) = %v, want %v", tt.name, got, tt.want)
		}
	}
}

func TestIsVirtualLinuxNetIface(t *testing.T) {
	t.Parallel()
	tests := []struct {
		iface string
		want  bool
	}{
		{"eth0", false},
		{"wlan0", false},
		{"enp0s3", false},
		{"lo", true},
		{"veth1a2b", true},
		{"docker0", true},
		{"br-1234", true},
		{"tun0", true},
		{"tailscale0", true},
	}
	for _, tt := range tests {
		if got := isVirtualLinuxNetIface(tt.iface); got != tt.want {
			t.Errorf("isVirtualLinuxNetIface(%q) = %v, want %v", tt.iface, got, tt.want)
		}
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

type fakePSRunner struct {
	calls [][]string
	reply func(args []string) (string, error)
}

func (f *fakePSRunner) Run(_ context.Context, c run.Cmd) (run.Result, error) {
	f.calls = append(f.calls, slices.Clone(c.Args))
	out, err := f.reply(c.Args)
	return run.Result{Stdout: []byte(out)}, err
}

func TestReadDarwinProcessesIncrementalArgsCache(t *testing.T) {
	t.Parallel()
	summary := "  101   50 501  80.0 102400 /usr/local/bin/node\n  202    1   0  20.0 204800 /usr/sbin/syslogd\n"
	fullArgs := "  101 /usr/local/bin/node server.js\n  202 /usr/sbin/syslogd\n"
	targetedArgs := ""

	r := &fakePSRunner{
		reply: func(args []string) (string, error) {
			if len(args) >= 3 && args[1] == "-axo" && strings.Contains(args[2], "comm=") {
				return summary, nil
			}
			if len(args) >= 3 && args[1] == "-axo" && strings.Contains(args[2], "args=") {
				return fullArgs, nil
			}
			if len(args) >= 4 && args[1] == "-p" {
				return targetedArgs, nil
			}
			t.Fatalf("unexpected ps invocation: %v", args)
			return "", nil
		},
	}

	// 1. Cold cache: runs summary + full args.
	procs, cache := readDarwinProcesses(t.Context(), r, 501, 4, nil)
	if len(r.calls) != 2 {
		t.Fatalf("cold tick ps calls = %d, want 2 (%v)", len(r.calls), r.calls)
	}
	if len(procs) != 2 || !slices.Equal(procs[0].Args, []string{"/usr/local/bin/node", "server.js"}) {
		t.Fatalf("cold tick procs = %+v", procs)
	}

	// 2. Steady state (same PIDs + same comm): runs ONLY summary (1 ps call).
	r.calls = nil
	procs, cache = readDarwinProcesses(t.Context(), r, 501, 4, cache)
	if len(r.calls) != 1 {
		t.Fatalf("steady tick ps calls = %d, want 1 (%v)", len(r.calls), r.calls)
	}
	if !slices.Equal(procs[0].Args, []string{"/usr/local/bin/node", "server.js"}) {
		t.Fatalf("steady tick lost cached args: %+v", procs[0].Args)
	}

	// 3. New PID 303 spawns and PID 202 exits: runs summary + targeted `ps -p 303`.
	r.calls = nil
	summary = "  101   50 501  40.0 102400 /usr/local/bin/node\n  303  101 501  10.0  40960 /usr/bin/python3\n"
	targetedArgs = "  303 /usr/bin/python3 app.py\n"
	procs, cache = readDarwinProcesses(t.Context(), r, 501, 4, cache)
	if len(r.calls) != 2 || r.calls[1][1] != "-p" || r.calls[1][2] != "303" {
		t.Fatalf("new PID tick calls = %v, want targeted -p 303", r.calls)
	}
	if _, stale := cache[202]; stale {
		t.Fatalf("exited PID 202 was not evicted from cache")
	}
	if len(procs) != 2 || !slices.Equal(procs[1].Args, []string{"/usr/bin/python3", "app.py"}) {
		t.Fatalf("new PID procs = %+v", procs)
	}

	// 4. PID 303 execs a different binary: comm mismatch triggers targeted refresh.
	r.calls = nil
	summary = "  101   50 501  40.0 102400 /usr/local/bin/node\n  303  101 501  10.0  40960 /usr/bin/ruby\n"
	targetedArgs = "  303 /usr/bin/ruby worker.rb\n"
	procs, _ = readDarwinProcesses(t.Context(), r, 501, 4, cache)
	if len(r.calls) != 2 || r.calls[1][1] != "-p" || r.calls[1][2] != "303" {
		t.Fatalf("exec'd PID tick calls = %v, want targeted -p 303", r.calls)
	}
	if !slices.Equal(procs[1].Args, []string{"/usr/bin/ruby", "worker.rb"}) {
		t.Fatalf("exec'd PID args not refreshed: %+v", procs[1].Args)
	}
}

func TestReadProcessDetailLiveSelf(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	// Runner is nil to verify zero-subprocess execution via gopsutil.
	detail := ReadProcessDetail(ctx, nil, os.Getpid())
	if detail.PID != os.Getpid() {
		t.Fatalf("PID = %d, want %d", detail.PID, os.Getpid())
	}
	if detail.Threads <= 0 {
		t.Errorf("Threads = %d, want > 0", detail.Threads)
	}
	if detail.CWD == "" {
		t.Errorf("CWD is empty, want non-empty working directory")
	}
	t.Logf("OS=%s pid=%d cwd=%q threads=%d", runtime.GOOS, detail.PID, detail.CWD, detail.Threads)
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
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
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

	// Sleep briefly so second sample computes disk & network throughput deltas cleanly.
	time.Sleep(100 * time.Millisecond)
	snap2 := s.Sample(ctx, nil, nil, SampleOptions{IncludeProcesses: false})
	if len(snap2.History) != 2 {
		t.Errorf("History len after 2nd sample = %d, want 2", len(snap2.History))
	}
	var ownCnt, argsCnt int
	for _, p := range snap.Processes {
		if p.Own {
			ownCnt++
		}
		if len(p.Args) > 0 {
			argsCnt++
		}
	}
	t.Logf("OS=%s CPU=%q cores=%d (hybrid=%v P=%d E=%d) total=%.1f%% thermal=%v RAM=%.1f/%.1fGiB (active=%.1f cached=%.1f swap=%.2f) Disk=%.0f/%.0fGB (%s %s, io=%v) Net(io=%v rx=%.0f tx=%.0f) procs=%d (own=%d args=%d)",
		runtime.GOOS, snap.CPU.Model, len(snap.CPU.Cores), snap.CPU.HasHybrid, snap.CPU.PerfCores, snap.CPU.EffCores,
		snap.CPU.Total, snap.CPU.Thermal,
		float64(snap.Memory.Used)/(1<<30), float64(snap.Memory.Total)/(1<<30),
		float64(snap.Memory.Active)/(1<<30), float64(snap.Memory.Cached)/(1<<30), float64(snap.Memory.SwapUsed)/(1<<30),
		float64(snap.Disk.Free)/1e9, float64(snap.Disk.Total)/1e9, snap.Disk.Label, snap.Disk.FileSystem, snap2.Disk.HasThroughput,
		snap2.Network.HasThroughput, snap2.Network.RxBytesPerSec, snap2.Network.TxBytesPerSec,
		len(snap.Processes), ownCnt, argsCnt,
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
	// Exceed classifyMaxProcesses with high-RSS unrelated processes to exercise
	// the truncation path while verifying all low-RSS dev-stack processes survive.
	for i := range classifyMaxProcesses + 25 {
		raw = append(raw, ProcessInfo{
			PID:      2000 + i,
			Name:     "Chrome Helper",
			MemBytes: uint64(500+i) * 1024 * 1024,
			CPU:      1.0,
		})
	}
	for i := range 5 {
		raw = append(raw, ProcessInfo{
			PID:      5000 + i,
			Name:     "postgres",
			MemBytes: uint64(10+i) * 1024 * 1024,
			CPU:      0.1,
		})
	}
	procs, dev := ClassifyProcesses(raw, nil, nil)
	if len(procs) != classifyMaxProcesses {
		t.Fatalf("len(procs) = %d, want %d", len(procs), classifyMaxProcesses)
	}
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

func TestParseDarwinIfList2(t *testing.T) {
	t.Parallel()
	makeRec := func(typ byte, flags uint32, idx uint16, ifType byte, rx, tx uint64) []byte {
		b := make([]byte, darwinIfMsgHdr2Size)
		binary.LittleEndian.PutUint16(b[0:2], uint16(len(b)))
		b[darwinOffIfmType] = typ
		binary.LittleEndian.PutUint32(b[darwinOffIfmFlags:darwinOffIfmFlags+4], flags)
		binary.LittleEndian.PutUint16(b[darwinOffIfmIndex:darwinOffIfmIndex+2], idx)
		b[darwinOffIfiType] = ifType
		binary.LittleEndian.PutUint64(b[darwinOffIfiIbytes64:darwinOffIfiIbytes64+8], rx)
		binary.LittleEndian.PutUint64(b[darwinOffIfiObytes64:darwinOffIfiObytes64+8], tx)
		return b
	}
	var buf []byte
	buf = append(buf, makeRec(darwinRTMIfInfo2, darwinIFFUp|darwinIFFLoopback, 1, 0x18, 999999, 999999)...)    // loopback ignored
	buf = append(buf, makeRec(darwinRTMIfInfo2, darwinIFFUp|darwinIFFPointToPoint, 2, 0x1, 888888, 888888)...) // utun VPN ignored
	buf = append(buf, makeRec(darwinRTMIfInfo2, darwinIFFUp, 3, darwinIFTBridge, 777777, 777777)...)           // bridge0 ignored
	buf = append(buf, makeRec(darwinRTMIfInfo2, 0, 4, 0x6, 555555, 555555)...)                                 // down ignored
	buf = append(buf, makeRec(darwinRTMIfInfo2, darwinIFFUp, 5, 0x6, 4096, 2048)...)                           // en0
	buf = append(buf, makeRec(darwinRTMIfInfo2, darwinIFFUp, 6, 0x6, 1024, 512)...)                            // en1

	c := parseDarwinIfList2(buf)
	if !c.ok {
		t.Fatal("expected ok=true")
	}
	if len(c.ifaces) != 2 {
		t.Fatalf("ifaces = %+v, want 2 physical interfaces", c.ifaces)
	}
	if got := c.ifaces["if5"]; got.rx != 4096 || got.tx != 2048 {
		t.Fatalf("if5 = %+v", got)
	}
	if got := c.ifaces["if6"]; got.rx != 1024 || got.tx != 512 {
		t.Fatalf("if6 = %+v", got)
	}
}

func TestSamplerNetworkPerInterface(t *testing.T) {
	t.Parallel()
	s := NewSampler(nil)
	t0 := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)

	// Seed with en0 + en1.
	snap, _ := s.recordNetworkLocked(t0, netCounters{
		ok: true,
		ifaces: map[string]ifaceBytes{
			"en0": {rx: 1000, tx: 500},
			"en1": {rx: 50000, tx: 25000},
		},
	})
	if snap.HasThroughput || snap.RxSession != 0 {
		t.Fatalf("initial seed should have no throughput or session bytes: %+v", snap)
	}

	// Normal 2s tick: en0 transfers +2000 rx / +1000 tx.
	snap, hist := s.recordNetworkLocked(t0.Add(2*time.Second), netCounters{
		ok: true,
		ifaces: map[string]ifaceBytes{
			"en0": {rx: 3000, tx: 1500},
			"en1": {rx: 50000, tx: 25000},
		},
	})
	if !snap.HasThroughput || snap.RxBytesPerSec != 1000 || snap.TxBytesPerSec != 500 {
		t.Fatalf("unexpected rates: %+v", snap)
	}
	if snap.RxSession != 2000 || snap.TxSession != 1000 || len(hist) != 1 {
		t.Fatalf("unexpected session/history: %+v len=%d", snap, len(hist))
	}

	// en1 goes down, en2 comes up with 10 GB historical lifetime bytes -> must NOT reset session or spike rate.
	snap, _ = s.recordNetworkLocked(t0.Add(4*time.Second), netCounters{
		ok: true,
		ifaces: map[string]ifaceBytes{
			"en0": {rx: 5000, tx: 2500},
			"en2": {rx: 10_000_000_000, tx: 5_000_000_000},
		},
	})
	if snap.RxBytesPerSec != 1000 || snap.TxBytesPerSec != 500 {
		t.Fatalf("new interface caused fake rate spike: %+v", snap)
	}
	if snap.RxSession != 4000 || snap.TxSession != 2000 {
		t.Fatalf("interface churn broke session totals: %+v", snap)
	}

	// Rapid sample (dt <= 0.05s) preserves previous rates and does not drop HasThroughput.
	snap, _ = s.recordNetworkLocked(t0.Add(4*time.Second+10*time.Millisecond), netCounters{
		ok: true,
		ifaces: map[string]ifaceBytes{
			"en0": {rx: 5500, tx: 2700},
			"en2": {rx: 10_000_000_000, tx: 5_000_000_000},
		},
	})
	if !snap.HasThroughput || snap.RxBytesPerSec != 1000 {
		t.Fatalf("rapid sample dropped throughput: %+v", snap)
	}

	// Brief offline sample preserves session totals and history.
	snap, hist = s.recordNetworkLocked(t0.Add(6*time.Second), netCounters{ok: false})
	if snap.RxSession != 4000 || len(hist) != 2 {
		t.Fatalf("offline sample wiped session/history: %+v len=%d", snap, len(hist))
	}
}
