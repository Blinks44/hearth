//go:build linux

package sysmon

import (
	"context"
	"os"
	"time"

	"github.com/shirou/gopsutil/v4/load"
	"github.com/shirou/gopsutil/v4/mem"
	gnet "github.com/shirou/gopsutil/v4/net"
	"github.com/shirou/gopsutil/v4/process"

	"github.com/Blinks44/hearth/internal/run"
)

func platformCPUExtra(ctx context.Context, _ *[]cpuTicks, meta *cpuMeta) {
	if avg, err := load.AvgWithContext(ctx); err == nil && avg != nil {
		meta.load1, meta.load5, meta.load15 = avg.Load1, avg.Load5, avg.Load15
		meta.hasLoadAvg = true
	}
}

func readMemory(ctx context.Context) MemorySnapshot {
	v, err := mem.VirtualMemoryWithContext(ctx)
	if err != nil || v == nil || v.Total == 0 {
		return MemorySnapshot{}
	}

	active := v.Active
	if active == 0 || active > v.Used {
		active = v.Used
	}
	cached := v.Cached
	if cached >= v.Shared {
		cached -= v.Shared
	}
	dispCached := v.Buffers + cached
	if dispCached > v.Total {
		dispCached = 0
	}

	var swapUsed uint64
	if v.SwapTotal > v.SwapFree {
		swapUsed = v.SwapTotal - v.SwapFree
	}

	return MemorySnapshot{
		Total:       v.Total,
		Used:        v.Used,
		Active:      active,
		Cached:      dispCached,
		Available:   v.Available,
		SwapTotal:   v.SwapTotal,
		SwapUsed:    swapUsed,
		UsedPercent: clampPct(v.UsedPercent),
	}
}

func readDisk(ctx context.Context) (DiskSnapshot, diskCounters) {
	snap, counters := readDiskCommon(ctx, "/", "", "/", "/", "", false, isWholeLinuxDisk)
	if snap.FileSystem == "ext2/ext3" {
		snap.FileSystem = "ext4"
	}
	return snap, counters
}

func readNetwork(ctx context.Context, buf []byte) (netCounters, []byte) {
	stats, err := gnet.IOCountersWithContext(ctx, true)
	if err != nil {
		return netCounters{}, buf
	}
	var out netCounters
	for _, st := range stats {
		if isVirtualLinuxNetIface(st.Name) {
			continue
		}
		if out.ifaces == nil {
			out.ifaces = map[string]ifaceBytes{}
		}
		out.ifaces[st.Name] = ifaceBytes{rx: st.BytesRecv, tx: st.BytesSent}
		out.ok = true
	}
	return out, buf
}

func readProcesses(
	ctx context.Context,
	_ run.Runner,
	numCPU int,
	prev map[int]procCPUTick,
	prevAt, now time.Time,
	_ map[int]cachedProcArgs,
) ([]ProcessInfo, map[int]procCPUTick, map[int]cachedProcArgs) {
	selfUID := uint32(os.Getuid())
	procs, next := readProcessesGopsutil(ctx, numCPU, prev, prevAt, now, func(ctx context.Context, p *process.Process) bool {
		uids, err := p.UidsWithContext(ctx)
		return err == nil && len(uids) > 0 && uids[0] == selfUID
	}, true)
	return procs, next, nil
}
