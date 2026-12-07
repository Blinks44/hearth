package sysmon

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/process"

	"github.com/Blinks44/hearth/internal/run"
)

var (
	cpuModelOnce sync.Once
	cpuModelStr  string
)

func cachedCPUModel(ctx context.Context) string {
	cpuModelOnce.Do(func() {
		infos, err := cpu.InfoWithContext(ctx)
		if err != nil {
			return
		}
		for _, info := range infos {
			if name := strings.TrimSpace(info.ModelName); name != "" {
				cpuModelStr = name
				return
			}
		}
	})
	return cpuModelStr
}

func timesStatToTicks(t cpu.TimesStat) cpuTicks {
	u := t.User + t.Nice
	sys := t.System + t.Irq + t.Softirq + t.Steal
	idle := t.Idle + t.Iowait
	return cpuTicks{
		user:   u,
		system: sys,
		idle:   idle,
		total:  u + sys + idle,
	}
}

func readCPUTicksCommon(ctx context.Context) (total cpuTicks, cores []cpuTicks, meta cpuMeta) {
	meta.model = cachedCPUModel(ctx)

	perCore, err := cpu.TimesWithContext(ctx, true)
	if err == nil && len(perCore) > 0 {
		cores = make([]cpuTicks, len(perCore))
		for i, st := range perCore {
			t := timesStatToTicks(st)
			cores[i] = t
			total.user += t.user
			total.system += t.system
			total.idle += t.idle
			total.total += t.total
		}
	} else if agg, aggErr := cpu.TimesWithContext(ctx, false); aggErr == nil && len(agg) > 0 {
		total = timesStatToTicks(agg[0])
	}

	platformCPUExtra(ctx, &cores, &meta)
	return total, cores, meta
}

func readDiskCommon(ctx context.Context, mount, fallbackMount, displayMount, label, fsOverride string, upperFS bool, filterIO func(name string) bool) (DiskSnapshot, diskCounters) {
	u, err := disk.UsageWithContext(ctx, mount)
	if err != nil && fallbackMount != "" && fallbackMount != mount {
		u, err = disk.UsageWithContext(ctx, fallbackMount)
	}
	var snap DiskSnapshot
	if err == nil && u != nil {
		fsName := fsOverride
		if fsName == "" {
			fsName = u.Fstype
		}
		if upperFS {
			fsName = strings.ToUpper(fsName)
		}
		snap = DiskSnapshot{
			Mount:       displayMount,
			Label:       label,
			FileSystem:  fsName,
			Total:       u.Total,
			Used:        u.Used,
			Free:        u.Free,
			UsedPercent: clampPct(u.UsedPercent),
		}
	}

	var counters diskCounters
	if ioMap, err := disk.IOCountersWithContext(ctx); err == nil {
		for name, stat := range ioMap {
			if filterIO != nil && !filterIO(name) {
				continue
			}
			counters.readBytes += stat.ReadBytes
			counters.writeBytes += stat.WriteBytes
			counters.ok = true
		}
	}
	return snap, counters
}

// ReadProcessDetail collects on-demand working directory and thread count for one PID
// using gopsutil without spawning subprocesses.
func ReadProcessDetail(ctx context.Context, _ run.Runner, pid int) ProcessDetail {
	detail := ProcessDetail{PID: pid}
	if pid <= 0 {
		return detail
	}
	pCtx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()

	p, err := process.NewProcessWithContext(pCtx, int32(pid))
	if err != nil {
		return detail
	}
	if cwd, err := p.CwdWithContext(pCtx); err == nil {
		detail.CWD = cwd
	}
	if threads, err := p.NumThreadsWithContext(pCtx); err == nil && threads > 0 {
		detail.Threads = int(threads)
	}
	return detail
}

// isWholeLinuxDisk filters /proc/diskstats entries to whole block devices so
// partition counters (sda1, nvme0n1p1) and virtual loop/dm/zram devices are not
// double-counted. Kept OS-agnostic so unit tests run on every platform.
func isWholeLinuxDisk(name string) bool {
	if strings.HasPrefix(name, "loop") || strings.HasPrefix(name, "ram") || strings.HasPrefix(name, "dm-") || strings.HasPrefix(name, "sr") || strings.HasPrefix(name, "zram") {
		return false
	}
	// NVMe whole disks look like nvme0n1 (partitions have p1, p2...).
	if strings.HasPrefix(name, "nvme") {
		idx := strings.LastIndexByte(name, 'p')
		return idx < 0 || idx+1 >= len(name) || name[idx+1] < '0' || name[idx+1] > '9'
	}
	// Virtio/SCSI/SATA/Xen whole disks look like vda, sda, xvda, hda (no trailing digit).
	if strings.HasPrefix(name, "sd") || strings.HasPrefix(name, "vd") || strings.HasPrefix(name, "xvd") || strings.HasPrefix(name, "hd") {
		last := name[len(name)-1]
		return last < '0' || last > '9'
	}
	// mmcblk0 (partition mmcblk0p1).
	if strings.HasPrefix(name, "mmcblk") {
		return !strings.Contains(name, "p")
	}
	return false
}

// isVirtualLinuxNetIface skips loopback, container bridges, and VPN tunnels to
// avoid double-counting network traffic on Linux.
func isVirtualLinuxNetIface(iface string) bool {
	if iface == "" || iface == "lo" {
		return true
	}
	for _, prefix := range []string{"veth", "docker", "br-", "virbr", "cni", "podman", "tun", "tap", "wg", "tailscale"} {
		if strings.HasPrefix(iface, prefix) {
			return true
		}
	}
	return false
}
