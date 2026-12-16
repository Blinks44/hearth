package sshhost

import (
	"context"
	"encoding/hex"
	"fmt"
	"net"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

const probeDelim = "===HEARTH_SEC==="

// overviewProbeCmd collects read-only Linux metrics in a single multiplexed
// SSH exec call without requiring root or sudo.
const overviewProbeCmd = `sh -c '` +
	`echo "` + probeDelim + `HOST"; hostname 2>/dev/null || true; ` +
	`echo "` + probeDelim + `UNAME"; uname -srm 2>/dev/null || true; ` +
	`echo "` + probeDelim + `OSREL"; cat /etc/os-release 2>/dev/null || true; ` +
	`echo "` + probeDelim + `NPROC"; nproc 2>/dev/null || grep -c ^processor /proc/cpuinfo 2>/dev/null || echo 1; ` +
	`echo "` + probeDelim + `STAT"; head -n 1 /proc/stat 2>/dev/null || true; ` +
	`echo "` + probeDelim + `MEM"; cat /proc/meminfo 2>/dev/null || true; ` +
	`echo "` + probeDelim + `LOAD"; cat /proc/loadavg 2>/dev/null || true; ` +
	`echo "` + probeDelim + `UPTIME"; cat /proc/uptime 2>/dev/null || true; ` +
	`echo "` + probeDelim + `DF"; df -P -k 2>/dev/null || true; ` +
	`echo "` + probeDelim + `PS"; ps -eo pid,comm,pcpu,pmem,rss --sort=-pcpu 2>/dev/null | head -n 7 || ps -eo pid,comm,pcpu,pmem,rss 2>/dev/null | head -n 7 || true'`

// overviewInitialProbeCmd takes two /proc/stat samples 250ms apart when no
// prior CPU baseline exists so the very first Overview screen shows live CPU%.
const overviewInitialProbeCmd = `sh -c '` +
	`echo "` + probeDelim + `STAT0"; head -n 1 /proc/stat 2>/dev/null || true; ` +
	`sleep 0.25 2>/dev/null || sleep 1; ` +
	`echo "` + probeDelim + `HOST"; hostname 2>/dev/null || true; ` +
	`echo "` + probeDelim + `UNAME"; uname -srm 2>/dev/null || true; ` +
	`echo "` + probeDelim + `OSREL"; cat /etc/os-release 2>/dev/null || true; ` +
	`echo "` + probeDelim + `NPROC"; nproc 2>/dev/null || grep -c ^processor /proc/cpuinfo 2>/dev/null || echo 1; ` +
	`echo "` + probeDelim + `STAT"; head -n 1 /proc/stat 2>/dev/null || true; ` +
	`echo "` + probeDelim + `MEM"; cat /proc/meminfo 2>/dev/null || true; ` +
	`echo "` + probeDelim + `LOAD"; cat /proc/loadavg 2>/dev/null || true; ` +
	`echo "` + probeDelim + `UPTIME"; cat /proc/uptime 2>/dev/null || true; ` +
	`echo "` + probeDelim + `DF"; df -P -k 2>/dev/null || true; ` +
	`echo "` + probeDelim + `PS"; ps -eo pid,comm,pcpu,pmem,rss --sort=-pcpu 2>/dev/null | head -n 7 || ps -eo pid,comm,pcpu,pmem,rss 2>/dev/null | head -n 7 || true'`

// servicesProbeCmd collects systemd services (if available), listening TCP
// sockets (ss or /proc/net/tcp fallback), and Docker socket accessibility.
const servicesProbeCmd = `sh -c '` +
	`echo "` + probeDelim + `SYSD"; ` +
	`if command -v systemctl >/dev/null 2>&1 && [ -d /run/systemd/system ]; then ` +
	`  echo "AVAILABLE"; ` +
	`  systemctl list-units --type=service --all --no-pager --no-legend --plain 2>/dev/null | head -n 120; ` +
	`else echo "UNAVAILABLE"; fi; ` +
	`echo "` + probeDelim + `SS"; ` +
	`if command -v ss >/dev/null 2>&1; then ss -tlnp 2>/dev/null || ss -tln 2>/dev/null || true; fi; ` +
	`echo "` + probeDelim + `TCP4"; cat /proc/net/tcp 2>/dev/null || true; ` +
	`echo "` + probeDelim + `TCP6"; cat /proc/net/tcp6 2>/dev/null || true; ` +
	`echo "` + probeDelim + `DOCKER"; ` +
	`if [ -r /var/run/docker.sock ] && [ -w /var/run/docker.sock ]; then echo "RW"; ` +
	`elif [ -S /var/run/docker.sock ]; then echo "NO_PERM"; else echo "NONE"; fi'`

// ProbeOverview collects CPU, RAM, Swap, Load, Uptime, OS/kernel, and Disk
// usage over an active SSH session without requiring sudo or any remote agent.
func ProbeOverview(ctx context.Context, client *Client, prevCPU *CPUStat) (Overview, error) {
	if client == nil {
		return Overview{}, fmt.Errorf("SSH client is not connected")
	}
	cmd := overviewProbeCmd
	if prevCPU == nil || prevCPU.Total() == 0 {
		cmd = overviewInitialProbeCmd
	}
	res, err := client.Exec(ctx, cmd, 256*1024, true)
	if err != nil && len(res.Stdout) == 0 {
		return Overview{}, fmt.Errorf("probe overview: %w", err)
	}
	secs := splitProbeSections(string(res.Stdout))
	ov := Overview{
		Taken:           time.Now(),
		Hostname:        strings.TrimSpace(secs["HOST"]),
		OSName:          ParseOSRelease(secs["OSREL"]),
		RemoteAddr:      client.RemoteAddr(),
		HostFingerprint: client.Fingerprint(),
		ProxyInfo:       client.ProxyInfo(),
	}
	ov.Kernel, ov.Arch = parseUname(secs["UNAME"])
	if ov.OSName == "" {
		ov.OSName = strings.TrimSpace(secs["UNAME"])
	}
	if n, err := strconv.Atoi(strings.TrimSpace(secs["NPROC"])); err == nil && n > 0 {
		ov.CPUs = n
	}
	if stat, ok := ParseProcStat(secs["STAT"]); ok {
		ov.CPUStat = stat
		base := prevCPU
		if base == nil || base.Total() == 0 {
			if s0, ok0 := ParseProcStat(secs["STAT0"]); ok0 && s0.Total() > 0 {
				base = &s0
			}
		}
		if base != nil && base.Total() > 0 {
			ov.CPUPercent, ov.CPUUserPercent, ov.CPUSysPercent, ov.IOWaitPercent = ComputeCPUBreakdown(*base, stat)
		}
	}
	ov.MemTotalBytes, ov.MemUsedBytes, ov.MemAvailBytes, ov.MemCachedBytes, ov.SwapTotalBytes, ov.SwapUsedBytes = ParseProcMeminfo(secs["MEM"])
	ov.Load1, ov.Load5, ov.Load15 = ParseProcLoadavg(secs["LOAD"])
	ov.UptimeSeconds = ParseProcUptime(secs["UPTIME"])
	ov.Disks = ParseDFOutput(secs["DF"])
	ov.TopProcesses = ParseTopProcesses(secs["PS"])
	return ov, nil
}

// ProbeServices collects systemd services, listening TCP ports, and passively
// detected database/Docker bridges over an active SSH session.
func ProbeServices(ctx context.Context, client *Client) (ServicesSnapshot, error) {
	if client == nil {
		return ServicesSnapshot{}, fmt.Errorf("SSH client is not connected")
	}
	res, err := client.Exec(ctx, servicesProbeCmd, 512*1024, true)
	if err != nil && len(res.Stdout) == 0 {
		return ServicesSnapshot{}, fmt.Errorf("probe services: %w", err)
	}
	secs := splitProbeSections(string(res.Stdout))
	snap := ServicesSnapshot{
		Taken: time.Now(),
	}
	sysdRaw := strings.TrimSpace(secs["SYSD"])
	if strings.HasPrefix(sysdRaw, "AVAILABLE") {
		snap.SystemdAvailable = true
		rest := strings.TrimPrefix(sysdRaw, "AVAILABLE")
		snap.Units = ParseSystemctlUnits(rest)
	}
	ssRaw := strings.TrimSpace(secs["SS"])
	if ssRaw != "" {
		snap.Ports = ParseSSOutput(ssRaw)
	}
	if len(snap.Ports) == 0 {
		tcp4 := ParseProcNetTCP(secs["TCP4"], false)
		tcp6 := ParseProcNetTCP(secs["TCP6"], true)
		snap.Ports = mergeListenPorts(tcp4, tcp6)
	}
	hasProcInfo := false
	for _, p := range snap.Ports {
		if p.Process != "" {
			hasProcInfo = true
			break
		}
	}
	dockerState := strings.TrimSpace(secs["DOCKER"])
	if !hasProcInfo && len(snap.Ports) > 0 || dockerState == "NO_PERM" {
		snap.NoSudoNotice = true
	}
	snap.Bridges = DetectBridges(snap.Ports, dockerState)
	return snap, nil
}

var safeUnitRe = regexp.MustCompile(`^[A-Za-z0-9@._:-]+$`)

// ValidateUnitName verifies that a systemd unit name contains only safe
// characters and cannot inject shell metacharacters.
func ValidateUnitName(unit string) error {
	unit = strings.TrimSpace(unit)
	if unit == "" || len(unit) > 128 || !safeUnitRe.MatchString(unit) {
		return fmt.Errorf("invalid systemd unit name %q", unit)
	}
	return nil
}

// JournalctlCommand returns the exact read-only journalctl command for a unit.
func JournalctlCommand(unit string, lines int) (string, error) {
	if err := ValidateUnitName(unit); err != nil {
		return "", err
	}
	if lines <= 0 {
		lines = 100
	}
	return fmt.Sprintf("journalctl -u %s -n %d -f --no-pager", shellQuote(unit), lines), nil
}

// StreamJournald streams `journalctl -u <unit> -f` lines until ctx is cancelled.
func StreamJournald(ctx context.Context, client *Client, unit string, lines int, onLine func(string)) error {
	cmd, err := JournalctlCommand(unit, lines)
	if err != nil {
		return err
	}
	return client.StreamCommand(ctx, cmd, onLine)
}

// SystemdActionCommand returns the validated systemctl command for start/stop/restart.
func SystemdActionCommand(unit, action string) (string, error) {
	if err := ValidateUnitName(unit); err != nil {
		return "", err
	}
	switch action {
	case "restart", "start", "stop", "reload":
	default:
		return "", fmt.Errorf("unsupported systemd action %q", action)
	}
	return fmt.Sprintf("systemctl %s %s", action, shellQuote(unit)), nil
}

func splitProbeSections(out string) map[string]string {
	secs := map[string]string{}
	for p := range strings.SplitSeq(out, probeDelim) {
		if p == "" {
			continue
		}
		key, body, ok := strings.Cut(p, "\n")
		if !ok {
			secs[strings.TrimSpace(p)] = ""
			continue
		}
		secs[strings.TrimSpace(key)] = body
	}
	return secs
}

func parseUname(s string) (kernel, arch string) {
	fields := strings.Fields(s)
	if len(fields) >= 2 {
		kernel = fields[1]
	}
	if len(fields) >= 3 {
		arch = fields[2]
	}
	return kernel, arch
}

// ParseOSRelease extracts PRETTY_NAME (or NAME + VERSION_ID) from /etc/os-release.
func ParseOSRelease(s string) string {
	var pretty, name, version string
	for line := range strings.SplitSeq(s, "\n") {
		line = strings.TrimSpace(line)
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		v = strings.Trim(v, `"'`)
		switch k {
		case "PRETTY_NAME":
			pretty = v
		case "NAME":
			name = v
		case "VERSION_ID":
			version = v
		}
	}
	if pretty != "" {
		return pretty
	}
	if name != "" && version != "" {
		return name + " " + version
	}
	return name
}

// ParseProcStat parses the first `cpu ...` line of /proc/stat.
func ParseProcStat(s string) (CPUStat, bool) {
	for line := range strings.SplitSeq(s, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 5 || fields[0] != "cpu" {
			continue
		}
		vals := make([]uint64, 8)
		for i := 0; i < 8 && i+1 < len(fields); i++ {
			v, err := strconv.ParseUint(fields[i+1], 10, 64)
			if err != nil {
				return CPUStat{}, false
			}
			vals[i] = v
		}
		return CPUStat{
			User:    vals[0],
			Nice:    vals[1],
			System:  vals[2],
			Idle:    vals[3],
			IOWait:  vals[4],
			IRQ:     vals[5],
			SoftIRQ: vals[6],
			Steal:   vals[7],
		}, true
	}
	return CPUStat{}, false
}

// ComputeCPUPercent computes overall CPU% and iowait% between two /proc/stat snapshots.
func ComputeCPUPercent(prev, curr CPUStat) (cpuPct, iowaitPct float64) {
	total, _, _, io := ComputeCPUBreakdown(prev, curr)
	return total, io
}

// ComputeCPUBreakdown computes overall CPU%, user%, sys%, and iowait% between
// two /proc/stat snapshots.
func ComputeCPUBreakdown(prev, curr CPUStat) (cpuPct, userPct, sysPct, iowaitPct float64) {
	totalDelta := float64(curr.Total()) - float64(prev.Total())
	if totalDelta <= 0 {
		return 0, 0, 0, 0
	}
	clamp := func(v float64) float64 {
		if v < 0 {
			return 0
		}
		if v > 100 {
			return 100
		}
		return v
	}
	activeDelta := float64(curr.Active()) - float64(prev.Active())
	userDelta := float64(curr.User+curr.Nice) - float64(prev.User+prev.Nice)
	sysDelta := float64(curr.System+curr.IRQ+curr.SoftIRQ+curr.Steal) - float64(prev.System+prev.IRQ+prev.SoftIRQ+prev.Steal)
	ioDelta := float64(curr.IOWait) - float64(prev.IOWait)
	return clamp(activeDelta / totalDelta * 100),
		clamp(userDelta / totalDelta * 100),
		clamp(sysDelta / totalDelta * 100),
		clamp(ioDelta / totalDelta * 100)
}

// ParseTopProcesses parses `ps -eo pid,comm,pcpu,pmem,rss` output.
func ParseTopProcesses(s string) []RemoteProcess {
	var out []RemoteProcess
	for line := range strings.SplitSeq(s, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 5 {
			continue
		}
		pid, err := strconv.Atoi(fields[0])
		if err != nil || pid <= 0 {
			continue
		}
		cpuPct, _ := strconv.ParseFloat(fields[2], 64)
		memPct, _ := strconv.ParseFloat(fields[3], 64)
		rssKB, _ := strconv.ParseUint(fields[4], 10, 64)
		out = append(out, RemoteProcess{
			PID:        pid,
			Command:    fields[1],
			CPUPercent: cpuPct,
			MemPercent: memPct,
			RSSBytes:   rssKB * 1024,
		})
		if len(out) >= 6 {
			break
		}
	}
	return out
}

// ParseProcMeminfo parses /proc/meminfo into byte counts.
func ParseProcMeminfo(s string) (total, used, avail, cached, swapTotal, swapUsed uint64) {
	vals := map[string]uint64{}
	for line := range strings.SplitSeq(s, "\n") {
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
		// /proc/meminfo reports KiB when unit is kB.
		if len(fields) >= 2 && strings.EqualFold(fields[1], "kB") {
			n *= 1024
		}
		vals[strings.TrimSpace(k)] = n
	}
	total = vals["MemTotal"]
	if a, ok := vals["MemAvailable"]; ok {
		avail = a
	} else {
		avail = vals["MemFree"] + vals["Buffers"] + vals["Cached"]
	}
	if total >= avail {
		used = total - avail
	}
	cached = vals["Buffers"] + vals["Cached"] + vals["SReclaimable"]
	swapTotal = vals["SwapTotal"]
	swapFree := vals["SwapFree"]
	if swapTotal >= swapFree {
		swapUsed = swapTotal - swapFree
	}
	return total, used, avail, cached, swapTotal, swapUsed
}

// ParseProcLoadavg parses the first three floats of /proc/loadavg.
func ParseProcLoadavg(s string) (l1, l5, l15 float64) {
	fields := strings.Fields(s)
	if len(fields) >= 1 {
		l1, _ = strconv.ParseFloat(fields[0], 64)
	}
	if len(fields) >= 2 {
		l5, _ = strconv.ParseFloat(fields[1], 64)
	}
	if len(fields) >= 3 {
		l15, _ = strconv.ParseFloat(fields[2], 64)
	}
	return l1, l5, l15
}

// ParseProcUptime parses the leading uptime seconds from /proc/uptime.
func ParseProcUptime(s string) uint64 {
	fields := strings.Fields(s)
	if len(fields) == 0 {
		return 0
	}
	f, err := strconv.ParseFloat(fields[0], 64)
	if err != nil || f < 0 {
		return 0
	}
	return uint64(f)
}

// ParseDFOutput parses POSIX `df -P -k` output, skipping pseudo-filesystems.
func ParseDFOutput(s string) []DiskUsage {
	var out []DiskUsage
	seenMount := map[string]bool{}
	for i, line := range strings.Split(s, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || i == 0 && strings.HasPrefix(line, "Filesystem") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 6 {
			continue
		}
		fs := fields[0]
		mount := strings.Join(fields[5:], " ")
		if isPseudoFS(fs, mount) || seenMount[mount] {
			continue
		}
		totalK, err1 := strconv.ParseUint(fields[1], 10, 64)
		usedK, err2 := strconv.ParseUint(fields[2], 10, 64)
		availK, err3 := strconv.ParseUint(fields[3], 10, 64)
		if err1 != nil || err2 != nil || err3 != nil || totalK == 0 {
			continue
		}
		pctStr := strings.TrimSuffix(fields[4], "%")
		pct, err := strconv.ParseFloat(pctStr, 64)
		if err != nil {
			pct = (float64(usedK) / float64(totalK)) * 100
		}
		seenMount[mount] = true
		out = append(out, DiskUsage{
			Filesystem: fs,
			Mount:      mount,
			TotalBytes: totalK * 1024,
			UsedBytes:  usedK * 1024,
			AvailBytes: availK * 1024,
			UsedPct:    pct,
		})
	}
	return out
}

func isPseudoFS(fs, mount string) bool {
	if fs == "tmpfs" || fs == "devtmpfs" || fs == "udev" || fs == "overlay" || fs == "squashfs" || fs == "efivarfs" {
		return true
	}
	if strings.HasPrefix(fs, "shm") || strings.HasPrefix(mount, "/snap/") || strings.HasPrefix(mount, "/run") || strings.HasPrefix(mount, "/dev") || strings.HasPrefix(mount, "/sys") || strings.HasPrefix(mount, "/proc") {
		return true
	}
	return false
}

// ParseSystemctlUnits parses `systemctl list-units --type=service --all --no-pager --no-legend --plain`.
func ParseSystemctlUnits(s string) []SystemdUnit {
	var out []SystemdUnit
	for line := range strings.SplitSeq(s, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		// Strip optional bullet glyph if --plain was ignored on older systemd.
		line = strings.TrimSpace(strings.TrimPrefix(line, "●"))
		fields := strings.Fields(line)
		if len(fields) < 4 || !strings.HasSuffix(fields[0], ".service") {
			continue
		}
		desc := ""
		if len(fields) > 4 {
			desc = strings.Join(fields[4:], " ")
		}
		out = append(out, SystemdUnit{
			Name:        fields[0],
			LoadState:   fields[1],
			ActiveState: fields[2],
			SubState:    fields[3],
			Description: desc,
		})
	}
	// Sort failed first, then active, then alphabetical.
	slices.SortFunc(out, func(a, b SystemdUnit) int {
		ra, rb := unitStateRank(a.ActiveState), unitStateRank(b.ActiveState)
		if ra != rb {
			return ra - rb
		}
		return strings.Compare(a.Name, b.Name)
	})
	return out
}

func unitStateRank(state string) int {
	switch state {
	case "failed":
		return 0
	case "activating", "reloading":
		return 1
	case "active":
		return 2
	default:
		return 3
	}
}

var ssProcRe = regexp.MustCompile(`users:\(\("([^"]+)",pid=(\d+)`)

// ParseSSOutput parses `ss -tlnp` or `ss -tln` listening TCP rows.
func ParseSSOutput(s string) []ListenPort {
	var out []ListenPort
	seen := map[string]bool{}
	for line := range strings.SplitSeq(s, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "State") || strings.HasPrefix(line, "Netid") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 4 {
			continue
		}
		// `ss -tln` columns: State Recv-Q Send-Q LocalAddress:Port PeerAddress:Port [Process]
		localIdx := 3
		if strings.EqualFold(fields[0], "tcp") {
			localIdx = 4
		}
		if localIdx >= len(fields) {
			continue
		}
		addr, port := splitListenAddr(fields[localIdx])
		if port <= 0 {
			continue
		}
		proc := ""
		pid := 0
		if m := ssProcRe.FindStringSubmatch(line); len(m) == 3 {
			proc = m[1]
			pid, _ = strconv.Atoi(m[2])
		}
		key := fmt.Sprintf("%s:%d", addr, port)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, ListenPort{
			BindAddr: addr,
			Port:     port,
			Process:  proc,
			PID:      pid,
			Public:   isPublicBind(addr),
		})
	}
	slices.SortFunc(out, func(a, b ListenPort) int {
		if a.Port != b.Port {
			return a.Port - b.Port
		}
		return strings.Compare(a.BindAddr, b.BindAddr)
	})
	return out
}

func splitListenAddr(raw string) (string, int) {
	// Handle ss interface suffix like 127.0.0.53%lo:53 or [::]:443 or *:80.
	host, portStr, ok := strings.CutLast(raw, ":")
	if !ok {
		return "", 0
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port <= 0 || port > 65535 {
		return "", 0
	}
	host = strings.Trim(host, "[]")
	if pct := strings.IndexByte(host, '%'); pct >= 0 {
		host = host[:pct]
	}
	if host == "*" || host == "" {
		host = "0.0.0.0"
	}
	return host, port
}

func isPublicBind(addr string) bool {
	return addr == "0.0.0.0" || addr == "::" || addr == "*"
}

// ParseProcNetTCP parses /proc/net/tcp (or /proc/net/tcp6 when ipv6 is true)
// for LISTEN sockets (state 0A). Works on every Linux distro including Alpine
// without ss or sudo.
func ParseProcNetTCP(s string, ipv6 bool) []ListenPort {
	var out []ListenPort
	seen := map[string]bool{}
	for line := range strings.SplitSeq(s, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 4 || fields[0] == "sl" {
			continue
		}
		if fields[3] != "0A" { // TCP_LISTEN
			continue
		}
		hexIP, hexPort, ok := strings.Cut(fields[1], ":")
		if !ok {
			continue
		}
		port64, err := strconv.ParseUint(hexPort, 16, 16)
		if err != nil || port64 == 0 {
			continue
		}
		addr := decodeProcHexIP(hexIP, ipv6)
		key := fmt.Sprintf("%s:%d", addr, port64)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, ListenPort{
			BindAddr: addr,
			Port:     int(port64),
			Public:   isPublicBind(addr),
		})
	}
	return out
}

func decodeProcHexIP(h string, ipv6 bool) string {
	raw, err := hex.DecodeString(h)
	if err != nil {
		return "0.0.0.0"
	}
	if !ipv6 && len(raw) == 4 {
		// Little-endian 32-bit word on x86/arm64 Linux.
		ip := net.IPv4(raw[3], raw[2], raw[1], raw[0])
		return ip.String()
	}
	if ipv6 && len(raw) == 16 {
		ip := make(net.IP, 16)
		for word := range 4 {
			off := word * 4
			ip[off+0] = raw[off+3]
			ip[off+1] = raw[off+2]
			ip[off+2] = raw[off+1]
			ip[off+3] = raw[off+0]
		}
		return ip.String()
	}
	return "0.0.0.0"
}

func mergeListenPorts(a, b []ListenPort) []ListenPort {
	out := make([]ListenPort, 0, len(a)+len(b))
	seen := map[string]bool{}
	for _, list := range [][]ListenPort{a, b} {
		for _, p := range list {
			k := fmt.Sprintf("%s:%d", p.BindAddr, p.Port)
			if seen[k] {
				continue
			}
			seen[k] = true
			out = append(out, p)
		}
	}
	slices.SortFunc(out, func(x, y ListenPort) int {
		if x.Port != y.Port {
			return x.Port - y.Port
		}
		return strings.Compare(x.BindAddr, y.BindAddr)
	})
	return out
}

// DetectBridges passively identifies PostgreSQL, MySQL/MariaDB, Redis, and
// Docker Engine available on the remote host for 1-click Hearth integrations.
func DetectBridges(ports []ListenPort, dockerState string) []DetectedBridge {
	var out []DetectedBridge
	added := map[BridgeKind]bool{}

	for _, p := range ports {
		proc := strings.ToLower(p.Process)
		switch {
		case (p.Port == 5432 || strings.Contains(proc, "postgres")) && !added[BridgePostgres]:
			added[BridgePostgres] = true
			out = append(out, DetectedBridge{
				Kind:       BridgePostgres,
				Title:      "PostgreSQL",
				Subtitle:   fmt.Sprintf("%s:%d", bridgeHost(p.BindAddr), p.Port),
				RemoteHost: bridgeHost(p.BindAddr),
				RemotePort: p.Port,
				Available:  true,
			})
		case (p.Port == 3306 || strings.Contains(proc, "mysql") || strings.Contains(proc, "mariadb")) && !added[BridgeMySQL]:
			added[BridgeMySQL] = true
			out = append(out, DetectedBridge{
				Kind:       BridgeMySQL,
				Title:      "MySQL / MariaDB",
				Subtitle:   fmt.Sprintf("%s:%d", bridgeHost(p.BindAddr), p.Port),
				RemoteHost: bridgeHost(p.BindAddr),
				RemotePort: p.Port,
				Available:  true,
			})
		case (p.Port == 6379 || strings.Contains(proc, "redis") || strings.Contains(proc, "valkey")) && !added[BridgeRedis]:
			added[BridgeRedis] = true
			out = append(out, DetectedBridge{
				Kind:       BridgeRedis,
				Title:      "Redis",
				Subtitle:   fmt.Sprintf("%s:%d", bridgeHost(p.BindAddr), p.Port),
				RemoteHost: bridgeHost(p.BindAddr),
				RemotePort: p.Port,
				Available:  true,
			})
		}
	}
	switch dockerState {
	case "RW":
		out = append(out, DetectedBridge{
			Kind:       BridgeDocker,
			Title:      "Docker Engine",
			Subtitle:   "/var/run/docker.sock",
			SocketPath: "/var/run/docker.sock",
			Available:  true,
		})
	case "NO_PERM":
		out = append(out, DetectedBridge{
			Kind:       BridgeDocker,
			Title:      "Docker Engine",
			Subtitle:   "/var/run/docker.sock (no permission)",
			SocketPath: "/var/run/docker.sock",
			Available:  false,
		})
	}
	return out
}

func bridgeHost(bind string) string {
	if bind == "0.0.0.0" || bind == "::" || bind == "*" || bind == "" {
		return "127.0.0.1"
	}
	return bind
}
