package sysmon

import (
	"context"
	"encoding/binary"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Blinks44/hearth/internal/run"
)

const (
	darwinMaxTargetedPIDs = 40
	darwinPSTimeout       = 4 * time.Second
)

// parseDarwinPS parses `ps -axo pid=,ppid=,uid=,%cpu=,rss=,comm=` combined with
// `ps -axo pid=,args=` output into ProcessInfo slices.
// Kept OS-agnostic so unit tests run on all platforms.
func parseDarwinPS(summaryOut, argsOut string, selfUID, numCPU int) []ProcessInfo {
	argsByPID := parseDarwinPSArgs(argsOut)
	procs := parseDarwinPSSummary(summaryOut, selfUID, numCPU)
	for i := range procs {
		procs[i].Args = argsByPID[procs[i].PID]
	}
	return procs
}

func parseDarwinPSArgs(argsOut string) map[int][]string {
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
	return argsByPID
}

func parseDarwinPSSummary(summaryOut string, selfUID, numCPU int) []ProcessInfo {
	if numCPU < 1 {
		numCPU = 1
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
		out = append(out, ProcessInfo{
			PID:      pid,
			PPID:     ppid,
			Name:     name,
			Path:     comm,
			Own:      uid == selfUID,
			CPU:      clampPct(cpuRaw / float64(numCPU)),
			MemBytes: rssKiB * 1024,
		})
	}
	return out
}

// readDarwinProcesses runs `/bin/ps` for process stats and reuses cached
// command-line arguments keyed by (pid, comm), only invoking a second `ps`
// when new or exec'd PIDs appear.
func readDarwinProcesses(
	ctx context.Context,
	r run.Runner,
	selfUID, numCPU int,
	prevArgs map[int]cachedProcArgs,
) ([]ProcessInfo, map[int]cachedProcArgs) {
	if r == nil {
		return nil, prevArgs
	}
	pCtx, cancel := context.WithTimeout(ctx, darwinPSTimeout)
	defer cancel()

	resSummary, errSummary := r.Run(pCtx, run.Cmd{
		Args:      []string{"/bin/ps", "-axo", "pid=,ppid=,uid=,%cpu=,rss=,comm="},
		Timeout:   darwinPSTimeout,
		MaxOutput: 2 * 1024 * 1024,
	})
	if errSummary != nil {
		return nil, prevArgs
	}

	procs := parseDarwinPSSummary(string(resSummary.Stdout), selfUID, numCPU)
	var missing []string
	for i := range procs {
		if cached, ok := prevArgs[procs[i].PID]; !ok || cached.comm != procs[i].Path {
			missing = append(missing, strconv.Itoa(procs[i].PID))
		}
	}

	var fetchedArgs map[int][]string
	if len(missing) > 0 {
		var cmd run.Cmd
		if len(prevArgs) == 0 || len(missing) > darwinMaxTargetedPIDs {
			cmd = run.Cmd{
				Args:      []string{"/bin/ps", "-axo", "pid=,args="},
				Timeout:   darwinPSTimeout,
				MaxOutput: 4 * 1024 * 1024,
			}
		} else {
			cmd = run.Cmd{
				Args:      []string{"/bin/ps", "-p", strings.Join(missing, ","), "-o", "pid=,args="},
				Timeout:   darwinPSTimeout,
				MaxOutput: 512 * 1024,
			}
		}
		if resArgs, err := r.Run(pCtx, cmd); err == nil || len(resArgs.Stdout) > 0 {
			fetchedArgs = parseDarwinPSArgs(string(resArgs.Stdout))
		}
	}

	nextArgs := make(map[int]cachedProcArgs, len(procs))
	for i := range procs {
		p := &procs[i]
		if cached, ok := prevArgs[p.PID]; ok && cached.comm == p.Path {
			p.Args = cached.args
			nextArgs[p.PID] = cached
			continue
		}
		args := fetchedArgs[p.PID]
		p.Args = args
		nextArgs[p.PID] = cachedProcArgs{comm: p.Path, args: args}
	}
	return procs, nextArgs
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

const (
	darwinRTMIfInfo2      = 18
	darwinIFFUp           = 0x1
	darwinIFFLoopback     = 0x8
	darwinIFFPointToPoint = 0x10
	darwinIFTGif          = 0x37
	darwinIFTStf          = 0x39
	darwinIFTBridge       = 0xd1
	darwinIfMsgHdr2Size   = 160
	darwinOffIfmType      = 3
	darwinOffIfmFlags     = 8
	darwinOffIfmIndex     = 12
	darwinOffIfiType      = 32
	darwinOffIfiIbytes64  = 96
	darwinOffIfiObytes64  = 104
)

// parseDarwinIfList2 extracts 64-bit inbound and outbound byte counters per
// active non-loopback, non-tunnel/bridge interface from a NET_RT_IFLIST2 buffer.
func parseDarwinIfList2(buf []byte) netCounters {
	var out netCounters
	for off := 0; off+4 <= len(buf); {
		msgLen := int(binary.LittleEndian.Uint16(buf[off : off+2]))
		if msgLen <= 0 || off+msgLen > len(buf) {
			break
		}
		if buf[off+darwinOffIfmType] == darwinRTMIfInfo2 && msgLen >= darwinIfMsgHdr2Size {
			flags := binary.LittleEndian.Uint32(buf[off+darwinOffIfmFlags : off+darwinOffIfmFlags+4])
			ifType := buf[off+darwinOffIfiType]
			if flags&darwinIFFUp != 0 &&
				flags&(darwinIFFLoopback|darwinIFFPointToPoint) == 0 &&
				ifType != darwinIFTBridge && ifType != darwinIFTGif && ifType != darwinIFTStf {
				if out.ifaces == nil {
					out.ifaces = map[string]ifaceBytes{}
				}
				idx := binary.LittleEndian.Uint16(buf[off+darwinOffIfmIndex : off+darwinOffIfmIndex+2])
				key := "if" + strconv.Itoa(int(idx))
				out.ifaces[key] = ifaceBytes{
					rx: binary.LittleEndian.Uint64(buf[off+darwinOffIfiIbytes64 : off+darwinOffIfiIbytes64+8]),
					tx: binary.LittleEndian.Uint64(buf[off+darwinOffIfiObytes64 : off+darwinOffIfiObytes64+8]),
				}
				out.ok = true
			}
		}
		off += msgLen
	}
	return out
}
