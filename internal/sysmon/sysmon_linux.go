//go:build linux

package sysmon

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/unix"

	"github.com/Blinks44/hearth/internal/run"
)

const linuxClockTicksPerSec = 100.0

var (
	linuxCPUModelOnce sync.Once
	linuxCPUModelStr  string
)

func linuxCPUModel() string {
	linuxCPUModelOnce.Do(func() {
		if b, err := os.ReadFile("/proc/cpuinfo"); err == nil {
			linuxCPUModelStr = parseLinuxCPUModel(string(b))
		}
	})
	return linuxCPUModelStr
}

func readCPUTicks() (total cpuTicks, cores []cpuTicks, meta cpuMeta) {
	if b, err := os.ReadFile("/proc/stat"); err == nil {
		total, cores = parseLinuxProcStat(string(b))
	}
	meta.model = linuxCPUModel()
	if b, err := os.ReadFile("/proc/loadavg"); err == nil {
		meta.load1, meta.load5, meta.load15, meta.hasLoadAvg = parseLinuxLoadavg(string(b))
	}
	return total, cores, meta
}

func readMemory() MemorySnapshot {
	b, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return MemorySnapshot{}
	}
	return parseLinuxMeminfo(string(b))
}

func readDisk() (DiskSnapshot, diskCounters) {
	var st unix.Statfs_t
	if err := unix.Statfs("/", &st); err != nil {
		return DiskSnapshot{}, diskCounters{}
	}
	bsize := uint64(st.Bsize)
	total := st.Blocks * bsize
	free := st.Bavail * bsize
	var used uint64
	if total > free {
		used = total - free
	}
	var pct float64
	if total > 0 {
		pct = clampPct(float64(used) / float64(total) * 100)
	}
	snap := DiskSnapshot{
		Mount:       "/",
		Label:       "/",
		FileSystem:  linuxFSName(int64(st.Type)),
		Total:       total,
		Used:        used,
		Free:        free,
		UsedPercent: pct,
	}
	var counters diskCounters
	if b, err := os.ReadFile("/proc/diskstats"); err == nil {
		counters = parseLinuxDiskstats(string(b))
	}
	return snap, counters
}

func linuxFSName(magic int64) string {
	switch magic {
	case 0xEF53:
		return "ext4"
	case 0x9123683E:
		return "btrfs"
	case 0x58465342:
		return "xfs"
	case 0x01021994:
		return "tmpfs"
	case 0x2FC12FC1:
		return "zfs"
	case 0x794C7630:
		return "overlay"
	default:
		return ""
	}
}

func readProcesses(ctx context.Context, _ run.Runner, numCPU int, prev map[int]procCPUTick, prevAt, now time.Time) ([]ProcessInfo, map[int]procCPUTick) {
	if numCPU < 1 {
		numCPU = 1
	}
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil, nil
	}
	selfUID := os.Getuid()
	dt := now.Sub(prevAt).Seconds()
	hasDelta := !prevAt.IsZero() && dt > 0.05

	next := make(map[int]procCPUTick, len(entries))
	out := make([]ProcessInfo, 0, 128)

	for _, e := range entries {
		if ctx.Err() != nil {
			break
		}
		if !e.IsDir() {
			continue
		}
		pid, err := strconv.Atoi(e.Name())
		if err != nil || pid <= 0 {
			continue
		}
		pdir := filepath.Join("/proc", e.Name())
		statBytes, err := os.ReadFile(filepath.Join(pdir, "stat"))
		if err != nil {
			continue
		}
		comm, ticks, ok := parseLinuxProcPIDStat(string(statBytes))
		if !ok {
			continue
		}
		next[pid] = procCPUTick(ticks)

		var cpuPct float64
		if hasDelta {
			if p, ok := prev[pid]; ok && ticks >= uint64(p) {
				dTicks := float64(ticks - uint64(p))
				cpuPct = clampPct((dTicks / (dt * linuxClockTicksPerSec * float64(numCPU))) * 100)
			}
		}

		uid, rssBytes := readLinuxProcStatus(filepath.Join(pdir, "status"))
		if rssBytes == 0 && cpuPct == 0 {
			// Skip kernel threads with zero RSS and zero CPU.
			continue
		}

		exePath, _ := os.Readlink(filepath.Join(pdir, "exe"))
		var args []string
		if rawCmd, err := os.ReadFile(filepath.Join(pdir, "cmdline")); err == nil && len(rawCmd) > 0 {
			parts := bytes.Split(bytes.TrimRight(rawCmd, "\x00"), []byte{0})
			for _, part := range parts {
				if len(part) > 0 {
					args = append(args, string(part))
				}
			}
		}
		name := comm
		if exePath != "" {
			if base := filepath.Base(exePath); base != "" {
				name = base
			}
		}
		out = append(out, ProcessInfo{
			PID:      pid,
			Name:     name,
			Path:     exePath,
			Args:     args,
			Own:      uid == selfUID,
			CPU:      cpuPct,
			MemBytes: rssBytes,
		})
	}
	return out, next
}

func readLinuxProcStatus(path string) (uid int, rssBytes uint64) {
	uid = -1
	b, err := os.ReadFile(path)
	if err != nil {
		return uid, 0
	}
	for line := range strings.SplitSeq(string(b), "\n") {
		switch {
		case strings.HasPrefix(line, "Uid:"):
			fields := strings.Fields(line[4:])
			if len(fields) > 0 {
				if v, err := strconv.Atoi(fields[0]); err == nil {
					uid = v
				}
			}
		case strings.HasPrefix(line, "VmRSS:"):
			fields := strings.Fields(line[6:])
			if len(fields) > 0 {
				if v, err := strconv.ParseUint(fields[0], 10, 64); err == nil {
					rssBytes = v * 1024
				}
			}
		}
	}
	return uid, rssBytes
}
