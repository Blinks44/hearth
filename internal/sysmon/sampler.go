package sysmon

import (
	"context"
	"math"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/projects"
	"github.com/Blinks44/hearth/internal/run"
)

const (
	// MaxHistoryPoints keeps >60 seconds of high-resolution (~2s) CPU history
	// with headroom for manual refreshes and smooth left-edge interpolation.
	MaxHistoryPoints = 40

	// MaxHistory1hPoints keeps >1 hour of 10-second bucketed CPU history.
	MaxHistory1hPoints = 370

	// MaxHistory12hPoints keeps >12 hours of 1-minute bucketed CPU history.
	MaxHistory12hPoints = 730

	history1mMaxAge  = 75 * time.Second
	history1hBucket  = 10 * time.Second
	history1hMaxAge  = 62 * time.Minute
	history12hBucket = time.Minute
	history12hMaxAge = 12*time.Hour + 5*time.Minute

	firstSampleDeltaWait = 120 * time.Millisecond
)

// cpuTicks holds monotonic OS CPU time counters in seconds.
type cpuTicks struct {
	user   float64
	system float64
	idle   float64
	total  float64
}

// diskCounters holds monotonic OS disk I/O byte counters.
type diskCounters struct {
	readBytes  uint64
	writeBytes uint64
	ok         bool
}

// ifaceBytes holds monotonic rx/tx byte totals for a single network interface.
type ifaceBytes struct {
	rx uint64
	tx uint64
}

// netCounters holds monotonic OS network byte counters keyed by interface.
type netCounters struct {
	ifaces map[string]ifaceBytes
	ok     bool
}

func diffNetCounters(prev, cur netCounters) (rxDelta, txDelta uint64) {
	for name, c := range cur.ifaces {
		p, existed := prev.ifaces[name]
		if !existed {
			continue
		}
		if c.rx >= p.rx {
			rxDelta += c.rx - p.rx
		}
		if c.tx >= p.tx {
			txDelta += c.tx - p.tx
		}
	}
	return rxDelta, txDelta
}

// trimRolling drops items older than cutoff (keeping at least the newest item)
// and enforces maxCap by shifting elements in place.
func trimRolling[T any](buf []T, at func(T) time.Time, cutoff time.Time, maxCap int) []T {
	drop := 0
	for drop < len(buf)-1 && at(buf[drop]).Before(cutoff) {
		drop++
	}
	if len(buf)-drop > maxCap {
		drop = len(buf) - maxCap
	}
	if drop > 0 {
		copy(buf, buf[drop:])
		clear(buf[len(buf)-drop:])
		buf = buf[:len(buf)-drop]
	}
	return buf
}

// procCPUTick holds a monotonic CPU time value in seconds for a single PID (used on Linux/Windows).
type procCPUTick float64

// cachedProcArgs caches parsed command-line arguments keyed by PID and binary path
// so repeated macOS process samples avoid re-running full `ps -axo pid=,args=`.
type cachedProcArgs struct {
	comm string
	args []string
}

type historyBucket struct {
	bucketStart time.Time
	lastAt      time.Time
	sumTotal    float64
	sumUser     float64
	sumSystem   float64
	count       int
}

func appendHistoryBucket(buf []historyBucket, pt HistoryPoint, bucketDur, maxAge time.Duration, maxCap int) []historyBucket {
	bStart := pt.At.Truncate(bucketDur)
	if n := len(buf); n > 0 && buf[n-1].bucketStart.Equal(bStart) {
		b := &buf[n-1]
		b.lastAt = pt.At
		b.sumTotal += pt.Total
		b.sumUser += pt.User
		b.sumSystem += pt.System
		b.count++
	} else {
		buf = append(buf, historyBucket{
			bucketStart: bStart,
			lastAt:      pt.At,
			sumTotal:    pt.Total,
			sumUser:     pt.User,
			sumSystem:   pt.System,
			count:       1,
		})
	}
	return trimRolling(buf, func(b historyBucket) time.Time { return b.lastAt }, pt.At.Add(-maxAge), maxCap)
}

func bucketsToHistoryPoints(buf []historyBucket) []HistoryPoint {
	if len(buf) == 0 {
		return nil
	}
	out := make([]HistoryPoint, len(buf))
	for i, b := range buf {
		n := float64(max(b.count, 1))
		out[i] = HistoryPoint{
			At:     b.lastAt,
			Total:  b.sumTotal / n,
			User:   b.sumUser / n,
			System: b.sumSystem / n,
		}
	}
	return out
}

// Sampler maintains prior tick counters and rolling CPU history to produce
// accurate delta-based resource snapshots. It is safe for concurrent use.
type Sampler struct {
	Runner run.Runner

	mu                sync.Mutex
	hasPrevCPU        bool
	prevTotal         cpuTicks
	prevCores         []cpuTicks
	prevDisk          diskCounters
	prevDiskAt        time.Time
	lastDiskReadRate  float64
	lastDiskWriteRate float64
	hasDiskRate       bool
	prevNet           netCounters
	prevNetAt         time.Time
	netSessionRx      uint64
	netSessionTx      uint64
	lastNetRxRate     float64
	lastNetTxRate     float64
	hasNetRate        bool
	netHistory        []NetHistoryPoint
	netBuf            []byte
	prevProcCPU       map[int]procCPUTick
	prevProcAt        time.Time
	procArgsCache     map[int]cachedProcArgs
	history           []HistoryPoint
	history1h         []historyBucket
	history12h        []historyBucket
	cachedModel       string
	cachedHybrid      bool
	cachedPerf        int
	cachedEff         int
}

// NewSampler returns a ready-to-use resource sampler.
func NewSampler(r run.Runner) *Sampler {
	if r == nil {
		r = run.Exec{}
	}
	return &Sampler{
		Runner:      r,
		prevProcCPU: map[int]procCPUTick{},
	}
}

// ClearTransientCaches releases temporary process-argument and network scratch
// buffers while keeping rolling CPU history intact (e.g. when hidden in tray).
func (s *Sampler) ClearTransientCaches() {
	s.mu.Lock()
	s.netBuf = nil
	s.procArgsCache = nil
	s.prevProcCPU = map[int]procCPUTick{}
	s.prevProcAt = time.Time{}
	s.mu.Unlock()
}

func (s *Sampler) appendHistoryLocked(now time.Time, total, user, system float64) {
	if n := len(s.history); n > 0 && now.Before(s.history[n-1].At) {
		now = s.history[n-1].At
	}
	pt := HistoryPoint{
		At:     now,
		Total:  total,
		User:   user,
		System: system,
	}
	s.history = append(s.history, pt)
	s.history = trimRolling(s.history, func(p HistoryPoint) time.Time { return p.At }, now.Add(-history1mMaxAge), MaxHistoryPoints)

	s.history1h = appendHistoryBucket(s.history1h, pt, history1hBucket, history1hMaxAge, MaxHistory1hPoints)
	s.history12h = appendHistoryBucket(s.history12h, pt, history12hBucket, history12hMaxAge, MaxHistory12hPoints)
}

func (s *Sampler) recordHistoryLocked(now time.Time, total, user, system float64) ([]HistoryPoint, []HistoryPoint, []HistoryPoint) {
	s.appendHistoryLocked(now, total, user, system)
	return slices.Clone(s.history), bucketsToHistoryPoints(s.history1h), bucketsToHistoryPoints(s.history12h)
}

func (s *Sampler) recordNetworkLocked(now time.Time, netC netCounters) (NetworkSnapshot, []NetHistoryPoint) {
	netSnap := NetworkSnapshot{
		RxSession: s.netSessionRx,
		TxSession: s.netSessionTx,
	}
	if !netC.ok {
		if s.hasNetRate {
			netSnap.RxBytesPerSec = s.lastNetRxRate
			netSnap.TxBytesPerSec = s.lastNetTxRate
			netSnap.HasThroughput = true
		}
		return netSnap, slices.Clone(s.netHistory)
	}
	if !s.prevNet.ok || s.prevNetAt.IsZero() {
		s.prevNet = netC
		s.prevNetAt = now
		return netSnap, slices.Clone(s.netHistory)
	}
	dt := now.Sub(s.prevNetAt).Seconds()
	if dt > 0.05 {
		rxDelta, txDelta := diffNetCounters(s.prevNet, netC)
		s.netSessionRx += rxDelta
		s.netSessionTx += txDelta
		s.lastNetRxRate = float64(rxDelta) / dt
		s.lastNetTxRate = float64(txDelta) / dt
		s.hasNetRate = true
		s.prevNet = netC
		s.prevNetAt = now
		s.netHistory = append(s.netHistory, NetHistoryPoint{
			At:            now,
			RxBytesPerSec: s.lastNetRxRate,
			TxBytesPerSec: s.lastNetTxRate,
		})
		s.netHistory = trimRolling(s.netHistory, func(p NetHistoryPoint) time.Time { return p.At }, now.Add(-history1mMaxAge), MaxHistoryPoints)
	}
	netSnap.RxSession = s.netSessionRx
	netSnap.TxSession = s.netSessionTx
	if s.hasNetRate {
		netSnap.RxBytesPerSec = s.lastNetRxRate
		netSnap.TxBytesPerSec = s.lastNetTxRate
		netSnap.HasThroughput = true
	}
	return netSnap, slices.Clone(s.netHistory)
}

// SampleBackgroundCPU records a single lightweight CPU utilization sample into
// the rolling 1m/1h/12h history buffers without reading memory, disk, or
// processes. Intended for low-frequency (e.g. every 10s) background sampling
// while Hearth sits in the tray so 1h and 12h charts have continuous data.
func (s *Sampler) SampleBackgroundCPU() {
	total1, cores1, meta := readCPUTicksCommon(context.Background())

	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	if meta.model != "" {
		s.cachedModel = meta.model
	}
	if meta.perfCores > 0 || meta.effCores > 0 {
		s.cachedPerf = meta.perfCores
		s.cachedEff = meta.effCores
		s.cachedHybrid = meta.perfCores > 0 && meta.effCores > 0
	}
	if !s.hasPrevCPU {
		s.prevTotal = total1
		s.prevCores = slices.Clone(cores1)
		s.hasPrevCPU = true
		return
	}
	user, sys, total := deltaCPU(s.prevTotal, total1)
	s.prevTotal = total1
	s.prevCores = slices.Clone(cores1)
	s.appendHistoryLocked(now, total, user, sys)
}

// Sample reads current CPU, memory, disk, and optional process metrics.
// On the very first call, it takes a short delta window so initial CPU
// percentages reflect real load instead of zeros.
func (s *Sampler) Sample(ctx context.Context, inv *inventory.Snapshot, projs []projects.Project, opts SampleOptions) Snapshot {
	// 1. CPU ticks + delta calculation.
	total1, cores1, meta := readCPUTicksCommon(ctx)
	s.mu.Lock()
	needWarmup := !s.hasPrevCPU
	if meta.model != "" {
		s.cachedModel = meta.model
	}
	if meta.perfCores > 0 || meta.effCores > 0 {
		s.cachedPerf = meta.perfCores
		s.cachedEff = meta.effCores
		s.cachedHybrid = meta.perfCores > 0 && meta.effCores > 0
	}
	model := s.cachedModel
	hasHybrid := s.cachedHybrid
	perfCount := s.cachedPerf
	effCount := s.cachedEff
	s.mu.Unlock()

	if needWarmup && len(cores1) > 0 {
		s.mu.Lock()
		s.prevTotal = total1
		s.prevCores = slices.Clone(cores1)
		s.hasPrevCPU = true
		s.mu.Unlock()

		timer := time.NewTimer(firstSampleDeltaWait)
		select {
		case <-ctx.Done():
			timer.Stop()
		case <-timer.C:
		}
		total1, cores1, meta = readCPUTicksCommon(ctx)
	}

	s.mu.Lock()
	now := time.Now()
	cpuSnap := computeCPUSnapshot(s.prevTotal, total1, s.prevCores, cores1, model, hasHybrid, perfCount, effCount, meta)
	s.prevTotal = total1
	s.prevCores = slices.Clone(cores1)
	s.hasPrevCPU = true

	hist, hist1h, hist12h := s.recordHistoryLocked(now, cpuSnap.Total, cpuSnap.User, cpuSnap.System)
	s.mu.Unlock()

	// 2. Memory & Swap.
	memSnap := readMemory(ctx)
	memSnap.Pressure = computeMemoryPressure(memSnap, meta.nativePressure)

	// 3. Disk space + I/O throughput.
	diskSnap, counters := readDisk(ctx)
	s.mu.Lock()
	diskNow := time.Now()
	if counters.ok {
		if !s.prevDisk.ok || s.prevDiskAt.IsZero() {
			s.prevDisk = counters
			s.prevDiskAt = diskNow
		} else if dt := diskNow.Sub(s.prevDiskAt).Seconds(); dt > 0.05 {
			var readRate, writeRate float64
			if counters.readBytes >= s.prevDisk.readBytes {
				readRate = float64(counters.readBytes-s.prevDisk.readBytes) / dt
			}
			if counters.writeBytes >= s.prevDisk.writeBytes {
				writeRate = float64(counters.writeBytes-s.prevDisk.writeBytes) / dt
			}
			s.lastDiskReadRate = readRate
			s.lastDiskWriteRate = writeRate
			s.hasDiskRate = true
			s.prevDisk = counters
			s.prevDiskAt = diskNow
		}
	}
	if s.hasDiskRate {
		diskSnap.ReadBytesPerSec = s.lastDiskReadRate
		diskSnap.WriteBytesPerSec = s.lastDiskWriteRate
		diskSnap.HasThroughput = true
	}
	s.mu.Unlock()

	// 4. Network throughput + rolling 1m history.
	s.mu.Lock()
	netBuf := s.netBuf
	s.netBuf = nil
	s.mu.Unlock()
	netC, netBuf := readNetwork(ctx, netBuf)
	s.mu.Lock()
	if cap(netBuf) > cap(s.netBuf) {
		s.netBuf = netBuf
	}
	netSnap, netHist := s.recordNetworkLocked(time.Now(), netC)
	s.mu.Unlock()

	// 5. Optional top processes + dev-stack attribution.
	var procs []ProcessInfo
	var devStack DevStackSummary
	if opts.IncludeProcesses {
		s.mu.Lock()
		prevProcs := s.prevProcCPU
		prevProcAt := s.prevProcAt
		prevArgs := s.procArgsCache
		s.mu.Unlock()

		procNow := time.Now()
		rawProcs, nextProcs, nextArgs := readProcesses(ctx, s.Runner, len(cpuSnap.Cores), prevProcs, prevProcAt, procNow, prevArgs)
		if nextProcs != nil || nextArgs != nil {
			s.mu.Lock()
			if !procNow.Before(s.prevProcAt) {
				if nextProcs != nil {
					s.prevProcCPU = nextProcs
				}
				if nextArgs != nil {
					s.procArgsCache = nextArgs
				}
				s.prevProcAt = procNow
			}
			s.mu.Unlock()
		}
		procs, devStack = ClassifyProcesses(rawProcs, inv, projs)
	}

	return Snapshot{
		Taken:      now,
		CPU:        cpuSnap,
		Memory:     memSnap,
		Disk:       diskSnap,
		Network:    netSnap,
		Processes:  procs,
		DevStack:   devStack,
		History:    hist,
		History1h:  hist1h,
		History12h: hist12h,
		NetHistory: netHist,
	}
}

type cpuMeta struct {
	model          string
	perfCores      int
	effCores       int
	load1          float64
	load5          float64
	load15         float64
	hasLoadAvg     bool
	thermal        ThermalState
	nativePressure MemoryPressure
}

func computeCPUSnapshot(prevTotal, curTotal cpuTicks, prevCores, curCores []cpuTicks, model string, hasHybrid bool, perfCount, effCount int, meta cpuMeta) CPUSnapshot {
	snap := CPUSnapshot{
		Model:      model,
		Load1:      meta.load1,
		Load5:      meta.load5,
		Load15:     meta.load15,
		HasLoadAvg: meta.hasLoadAvg,
		Thermal:    meta.thermal,
	}

	snap.User, snap.System, snap.Total = deltaCPU(prevTotal, curTotal)
	snap.Idle = clampPct(100 - snap.Total)

	n := len(curCores)
	if n == 0 {
		return snap
	}
	// Verify hybrid core split matches the logical core count.
	validHybrid := hasHybrid && perfCount > 0 && effCount > 0 && perfCount+effCount == n
	snap.HasHybrid = validHybrid
	if validHybrid {
		snap.PerfCores = perfCount
		snap.EffCores = effCount
	}

	snap.Cores = make([]CoreUsage, n)
	var perfSum, effSum float64
	var totalSum, userSum, sysSum float64

	for i := range n {
		var prev cpuTicks
		if i < len(prevCores) {
			prev = prevCores[i]
		}
		u, sys, tot := deltaCPU(prev, curCores[i])
		kind := CoreUniform
		label := "C" + strconv.Itoa(i+1)
		if validHybrid {
			if i < perfCount {
				kind = CorePerformance
				label = "P" + strconv.Itoa(i+1)
				perfSum += tot
			} else {
				kind = CoreEfficiency
				label = "E" + strconv.Itoa(i-perfCount+1)
				effSum += tot
			}
		}
		snap.Cores[i] = CoreUsage{
			Index:   i,
			Label:   label,
			Kind:    kind,
			Percent: tot,
			User:    u,
			System:  sys,
		}
		totalSum += tot
		userSum += u
		sysSum += sys
	}

	// If aggregate counters were zero (e.g. platforms that only supply per-core ticks),
	// derive aggregate percentages from the mean across cores.
	if curTotal.total == 0 && n > 0 {
		snap.Total = clampPct(totalSum / float64(n))
		snap.User = clampPct(userSum / float64(n))
		snap.System = clampPct(sysSum / float64(n))
		snap.Idle = clampPct(100 - snap.Total)
	}

	if validHybrid {
		snap.PerfPercent = clampPct(perfSum / float64(perfCount))
		snap.EffPercent = clampPct(effSum / float64(effCount))
	}

	return snap
}

func deltaCPU(prev, cur cpuTicks) (userPct, sysPct, totalPct float64) {
	if cur.total <= prev.total {
		return 0, 0, 0
	}
	dTotal := cur.total - prev.total
	var dUser, dSys, dIdle float64
	if cur.user >= prev.user {
		dUser = cur.user - prev.user
	}
	if cur.system >= prev.system {
		dSys = cur.system - prev.system
	}
	if cur.idle >= prev.idle {
		dIdle = cur.idle - prev.idle
	}
	userPct = clampPct((dUser / dTotal) * 100)
	sysPct = clampPct((dSys / dTotal) * 100)
	totalPct = clampPct(((dTotal - dIdle) / dTotal) * 100)
	return userPct, sysPct, totalPct
}

func clampPct(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
		return 0
	}
	if v > 100 {
		return 100
	}
	return v
}

func computeMemoryPressure(m MemorySnapshot, native MemoryPressure) MemoryPressure {
	if native != PressureNormal {
		return native
	}
	if m.Total == 0 {
		return PressureNormal
	}
	const twoGiB = 2 * 1024 * 1024 * 1024
	if m.UsedPercent >= 88 || (m.Available > 0 && float64(m.Available)/float64(m.Total) < 0.08) {
		return PressureCritical
	}
	if m.UsedPercent >= 75 || m.SwapUsed >= twoGiB {
		return PressureWarning
	}
	return PressureNormal
}
