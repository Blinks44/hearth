package sysmon

import (
	"path/filepath"
	"strconv"
	"strings"
)

// parseDarwinPS parses `ps -axo pid=,ppid=,uid=,%cpu=,rss=,comm=` combined with
// `ps -axo pid=,args=` output into ProcessInfo slices.
// Kept OS-agnostic so unit tests run on all platforms.
func parseDarwinPS(summaryOut, argsOut string, selfUID, numCPU int) []ProcessInfo {
	if numCPU < 1 {
		numCPU = 1
	}
	argsByPID := map[int][]string{}
	for line := range strings.SplitSeq(argsOut, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		pidStr, rest, ok := cutWhitespace(trimmed)
		if !ok {
			continue
		}
		pid, err := strconv.Atoi(pidStr)
		if err != nil || pid <= 0 {
			continue
		}
		argsByPID[pid] = strings.Fields(rest)
	}

	var out []ProcessInfo
	for line := range strings.SplitSeq(summaryOut, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		// Fields: pid, ppid, uid, %cpu, rss(KiB), comm (which may contain spaces on macOS .app paths)
		pidStr, rest, ok := cutWhitespace(trimmed)
		if !ok {
			continue
		}
		ppidStr, rest, ok := cutWhitespace(rest)
		if !ok {
			continue
		}
		uidStr, rest, ok := cutWhitespace(rest)
		if !ok {
			continue
		}
		cpuStr, rest, ok := cutWhitespace(rest)
		if !ok {
			continue
		}
		rssStr, comm, ok := cutWhitespace(rest)
		if !ok {
			continue
		}
		pid, err := strconv.Atoi(pidStr)
		if err != nil || pid <= 0 {
			continue
		}
		ppid, _ := strconv.Atoi(ppidStr)
		uid, err := strconv.Atoi(uidStr)
		if err != nil {
			continue
		}
		cpuRaw, _ := strconv.ParseFloat(strings.ReplaceAll(cpuStr, ",", "."), 64)
		rssKiB, _ := strconv.ParseUint(rssStr, 10, 64)
		comm = strings.TrimSpace(comm)
		if comm == "" {
			continue
		}
		name := filepath.Base(comm)
		args := argsByPID[pid]
		out = append(out, ProcessInfo{
			PID:      pid,
			PPID:     ppid,
			Name:     name,
			Path:     comm,
			Args:     args,
			Own:      uid == selfUID,
			CPU:      clampPct(cpuRaw / float64(numCPU)),
			MemBytes: rssKiB * 1024,
		})
	}
	return out
}

// parseDarwinLsofCWD parses `lsof -a -p <pid> -d cwd -Fn` output.
func parseDarwinLsofCWD(out string) string {
	for line := range strings.SplitSeq(out, "\n") {
		line = strings.TrimSpace(line)
		if len(line) > 1 && line[0] == 'n' {
			return line[1:]
		}
	}
	return ""
}

// parseDarwinThreadCount counts thread lines from `ps -M -p <pid>` output.
func parseDarwinThreadCount(out string) int {
	lines := 0
	for line := range strings.SplitSeq(out, "\n") {
		if strings.TrimSpace(line) != "" {
			lines++
		}
	}
	if lines <= 1 {
		return 0
	}
	return lines - 1
}

func cutWhitespace(s string) (head, tail string, ok bool) {
	s = strings.TrimLeft(s, " \t")
	if s == "" {
		return "", "", false
	}
	i := strings.IndexAny(s, " \t")
	if i < 0 {
		return s, "", false
	}
	return s[:i], strings.TrimLeft(s[i:], " \t"), true
}
