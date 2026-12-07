//go:build linux || windows

package sysmon

import (
	"context"
	"path/filepath"
	"time"

	"github.com/shirou/gopsutil/v4/process"
)

func readProcessesGopsutil(
	ctx context.Context,
	numCPU int,
	prev map[int]procCPUTick,
	prevAt, now time.Time,
	isOwn func(context.Context, *process.Process) bool,
	includeThreads bool,
) ([]ProcessInfo, map[int]procCPUTick) {
	if numCPU < 1 {
		numCPU = 1
	}
	procs, err := process.ProcessesWithContext(ctx)
	if err != nil {
		return nil, nil
	}

	dt := now.Sub(prevAt).Seconds()
	hasDelta := !prevAt.IsZero() && dt > 0.05

	next := make(map[int]procCPUTick, len(procs))
	out := make([]ProcessInfo, 0, min(len(procs), 128))

	for _, p := range procs {
		if ctx.Err() != nil {
			break
		}
		pid := int(p.Pid)
		if pid <= 0 {
			continue
		}

		var cpuPct float64
		if times, err := p.TimesWithContext(ctx); err == nil && times != nil {
			sec := times.User + times.System
			next[pid] = procCPUTick(sec)
			if hasDelta {
				if prevSec, ok := prev[pid]; ok && sec >= float64(prevSec) {
					cpuPct = clampPct(((sec - float64(prevSec)) / (dt * float64(numCPU))) * 100)
				}
			}
		}

		var rssBytes uint64
		if memInfo, err := p.MemoryInfoWithContext(ctx); err == nil && memInfo != nil {
			rssBytes = memInfo.RSS
		}
		if rssBytes == 0 && cpuPct == 0 {
			// Skip kernel threads or inaccessible system entries with zero RSS and zero CPU.
			continue
		}

		exePath, _ := p.ExeWithContext(ctx)
		name, _ := p.NameWithContext(ctx)
		if exePath != "" {
			if base := filepath.Base(exePath); base != "" {
				name = base
			}
		}
		if name == "" {
			continue
		}

		ppid32, _ := p.PpidWithContext(ctx)
		var threads int
		if includeThreads {
			if t, err := p.NumThreadsWithContext(ctx); err == nil && t > 0 {
				threads = int(t)
			}
		}
		args, _ := p.CmdlineSliceWithContext(ctx)
		own := isOwn != nil && isOwn(ctx, p)

		out = append(out, ProcessInfo{
			PID:      pid,
			PPID:     int(ppid32),
			Threads:  threads,
			Name:     name,
			Path:     exePath,
			Args:     args,
			Own:      own,
			CPU:      cpuPct,
			MemBytes: rssBytes,
		})
	}
	return out, next
}
