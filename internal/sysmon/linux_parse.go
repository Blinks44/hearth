package sysmon

import (
	"strconv"
	"strings"
)

// parseLinuxProcStat parses /proc/stat into aggregate and per-core CPU ticks.
// It is kept OS-agnostic so unit tests run on every platform.
func parseLinuxProcStat(data string) (total cpuTicks, cores []cpuTicks) {
	for line := range strings.SplitSeq(data, "\n") {
		if !strings.HasPrefix(line, "cpu") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 5 {
			continue
		}
		name := fields[0]
		user, _ := strconv.ParseUint(fields[1], 10, 64)
		nice, _ := strconv.ParseUint(fields[2], 10, 64)
		sys, _ := strconv.ParseUint(fields[3], 10, 64)
		idle, _ := strconv.ParseUint(fields[4], 10, 64)
		var iowait, irq, softirq, steal uint64
		if len(fields) > 5 {
			iowait, _ = strconv.ParseUint(fields[5], 10, 64)
		}
		if len(fields) > 6 {
			irq, _ = strconv.ParseUint(fields[6], 10, 64)
		}
		if len(fields) > 7 {
			softirq, _ = strconv.ParseUint(fields[7], 10, 64)
		}
		if len(fields) > 8 {
			steal, _ = strconv.ParseUint(fields[8], 10, 64)
		}
		tick := cpuTicks{
			user:   user + nice,
			system: sys + irq + softirq + steal,
			idle:   idle + iowait,
			total:  user + nice + sys + idle + iowait + irq + softirq + steal,
		}
		if name == "cpu" {
			total = tick
		} else if len(name) > 3 && name[3] >= '0' && name[3] <= '9' {
			cores = append(cores, tick)
		}
	}
	return total, cores
}

// parseLinuxMeminfo parses /proc/meminfo into MemorySnapshot.
func parseLinuxMeminfo(data string) MemorySnapshot {
	vals := map[string]uint64{}
	for line := range strings.SplitSeq(data, "\n") {
		k, rest, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		fields := strings.Fields(rest)
		if len(fields) == 0 {
			continue
		}
		n, err := strconv.ParseUint(fields[0], 10, 64)
		if err != nil {
			continue
		}
		// /proc/meminfo reports KiB when "kB" is present.
		if len(fields) > 1 && strings.EqualFold(fields[1], "kB") {
			n *= 1024
		}
		vals[strings.TrimSpace(k)] = n
	}

	total := vals["MemTotal"]
	avail := vals["MemAvailable"]
	free := vals["MemFree"]
	buffers := vals["Buffers"]
	cached := vals["Cached"] + vals["SReclaimable"]
	if cached >= vals["Shmem"] {
		cached -= vals["Shmem"]
	}
	if avail == 0 && total > 0 {
		avail = min(free+buffers+cached, total)
	}
	var used uint64
	if total > avail {
		used = total - avail
	}
	active := vals["Active"]
	if active == 0 || active > used {
		active = used
	}
	// Display Cached as non-active cache memory (buffers + reclaimable cache) capped cleanly.
	dispCached := buffers + cached
	if dispCached > total {
		dispCached = 0
	}

	swapTotal := vals["SwapTotal"]
	swapFree := vals["SwapFree"]
	var swapUsed uint64
	if swapTotal > swapFree {
		swapUsed = swapTotal - swapFree
	}

	var pct float64
	if total > 0 {
		pct = clampPct(float64(used) / float64(total) * 100)
	}
	return MemorySnapshot{
		Total:       total,
		Used:        used,
		Active:      active,
		Cached:      dispCached,
		Available:   avail,
		SwapTotal:   swapTotal,
		SwapUsed:    swapUsed,
		UsedPercent: pct,
	}
}

// parseLinuxLoadavg parses /proc/loadavg.
func parseLinuxLoadavg(data string) (l1, l5, l15 float64, ok bool) {
	fields := strings.Fields(data)
	if len(fields) < 3 {
		return 0, 0, 0, false
	}
	v1, err1 := strconv.ParseFloat(fields[0], 64)
	v5, err5 := strconv.ParseFloat(fields[1], 64)
	v15, err15 := strconv.ParseFloat(fields[2], 64)
	if err1 != nil || err5 != nil || err15 != nil {
		return 0, 0, 0, false
	}
	return v1, v5, v15, true
}

// parseLinuxDiskstats sums read and written bytes across whole physical/virtual
// block devices in /proc/diskstats (avoiding double-counting partitions or loop devices).
func parseLinuxDiskstats(data string) diskCounters {
	var readSectors, writeSectors uint64
	found := false
	for line := range strings.SplitSeq(data, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 10 {
			continue
		}
		name := fields[2]
		if !isWholeLinuxDisk(name) {
			continue
		}
		r, errR := strconv.ParseUint(fields[5], 10, 64)
		w, errW := strconv.ParseUint(fields[9], 10, 64)
		if errR != nil || errW != nil {
			continue
		}
		readSectors += r
		writeSectors += w
		found = true
	}
	return diskCounters{
		readBytes:  readSectors * 512,
		writeBytes: writeSectors * 512,
		ok:         found,
	}
}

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

// parseLinuxProcPIDStat extracts (comm, ppid, utime+stime) from /proc/<pid>/stat.
func parseLinuxProcPIDStat(data string) (comm string, ppid int, cpuTime uint64, ok bool) {
	open := strings.IndexByte(data, '(')
	closeIdx := strings.LastIndexByte(data, ')')
	if open < 0 || closeIdx <= open || closeIdx+2 >= len(data) {
		return "", 0, 0, false
	}
	comm = data[open+1 : closeIdx]
	rest := strings.Fields(data[closeIdx+2:])
	// After ") ", field[0] is state (field 3), field[1] is ppid (field 4),
	// utime (field 14) is index 11 and stime (field 15) is index 12.
	if len(rest) < 13 {
		return comm, 0, 0, false
	}
	ppid, _ = strconv.Atoi(rest[1])
	utime, errU := strconv.ParseUint(rest[11], 10, 64)
	stime, errS := strconv.ParseUint(rest[12], 10, 64)
	if errU != nil || errS != nil {
		return comm, ppid, 0, false
	}
	return comm, ppid, utime + stime, true
}

// parseLinuxProcStatus parses Uid, Threads, and VmRSS from /proc/<pid>/status.
func parseLinuxProcStatus(data string) (uid, threads int, rssBytes uint64) {
	uid = -1
	for line := range strings.SplitSeq(data, "\n") {
		switch {
		case strings.HasPrefix(line, "Uid:"):
			fields := strings.Fields(line[4:])
			if len(fields) > 0 {
				if v, err := strconv.Atoi(fields[0]); err == nil {
					uid = v
				}
			}
		case strings.HasPrefix(line, "Threads:"):
			fields := strings.Fields(line[8:])
			if len(fields) > 0 {
				if v, err := strconv.Atoi(fields[0]); err == nil {
					threads = v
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
	return uid, threads, rssBytes
}

// parseLinuxCPUModel extracts the CPU model string from /proc/cpuinfo.
func parseLinuxCPUModel(data string) string {
	for line := range strings.SplitSeq(data, "\n") {
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		key := strings.TrimSpace(strings.ToLower(k))
		if key == "model name" || key == "model" || key == "hardware" {
			if val := strings.TrimSpace(v); val != "" {
				return val
			}
		}
	}
	return ""
}
