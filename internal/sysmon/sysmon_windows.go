//go:build windows

package sysmon

import (
	"context"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
	"unsafe"

	"github.com/shirou/gopsutil/v4/mem"
	"github.com/shirou/gopsutil/v4/process"
	"golang.org/x/sys/windows"

	"github.com/Blinks44/hearth/internal/run"
)

const winProcessQueryLimitedInformation = 0x1000

type winPerformanceInfo struct {
	CB                uint32
	CommitTotal       uintptr
	CommitLimit       uintptr
	CommitPeak        uintptr
	PhysicalTotal     uintptr
	PhysicalAvailable uintptr
	SystemCache       uintptr
	KernelTotal       uintptr
	KernelPaged       uintptr
	KernelNonpaged    uintptr
	PageSize          uintptr
	HandleCount       uint32
	ProcessCount      uint32
	ThreadCount       uint32
}

var (
	modPsapi               = windows.NewLazySystemDLL("psapi.dll")
	procGetPerformanceInfo = modPsapi.NewProc("GetPerformanceInfo")

	winSelfSIDOnce sync.Once
	winSelfSID     *windows.SID
)

func currentUserSID() *windows.SID {
	winSelfSIDOnce.Do(func() {
		tok := windows.GetCurrentProcessToken()
		u, err := tok.GetTokenUser()
		if err == nil && u != nil && u.User.Sid != nil {
			winSelfSID, _ = u.User.Sid.Copy()
		}
	})
	return winSelfSID
}

// platformCPUExtra is a no-op on Windows (Windows has no native load average,
// and gopsutil's load.Avg spawns an unbounded background polling goroutine).
func platformCPUExtra(_ context.Context, _ *[]cpuTicks, _ *cpuMeta) {}

func readMemory(ctx context.Context) MemorySnapshot {
	v, err := mem.VirtualMemoryWithContext(ctx)
	if err != nil || v == nil || v.Total == 0 {
		return MemorySnapshot{}
	}

	var cached, swapTotal, swapUsed uint64
	var pi winPerformanceInfo
	pi.CB = uint32(unsafe.Sizeof(pi))
	if r2, _, _ := procGetPerformanceInfo.Call(uintptr(unsafe.Pointer(&pi)), uintptr(pi.CB)); r2 != 0 && pi.PageSize > 0 {
		pageSize := uint64(pi.PageSize)
		cached = uint64(pi.SystemCache) * pageSize
		commitLimit := uint64(pi.CommitLimit) * pageSize
		commitTotal := uint64(pi.CommitTotal) * pageSize
		if commitLimit > v.Total {
			swapTotal = commitLimit - v.Total
		}
		if commitTotal > v.Used {
			swapUsed = commitTotal - v.Used
		}
	}

	active := v.Used
	if cached > 0 && cached < v.Used {
		active = v.Used - cached
	}

	return MemorySnapshot{
		Total:       v.Total,
		Used:        v.Used,
		Active:      active,
		Cached:      cached,
		Available:   v.Available,
		SwapTotal:   swapTotal,
		SwapUsed:    swapUsed,
		UsedPercent: clampPct(float64(v.Used) / float64(v.Total) * 100),
	}
}

func readDisk(ctx context.Context) (DiskSnapshot, diskCounters) {
	drive := os.Getenv("SystemDrive")
	if drive == "" {
		drive = "C:"
	}
	if !strings.HasSuffix(drive, `\`) {
		drive += `\`
	}

	label := strings.TrimSuffix(drive, `\`)
	fsName := ""
	if rootPtr, err := windows.UTF16PtrFromString(drive); err == nil {
		volBuf := make([]uint16, windows.MAX_PATH+1)
		fsBuf := make([]uint16, windows.MAX_PATH+1)
		var serial, maxComp, flags uint32
		if err := windows.GetVolumeInformation(rootPtr, &volBuf[0], uint32(len(volBuf)), &serial, &maxComp, &flags, &fsBuf[0], uint32(len(fsBuf))); err == nil {
			if v := strings.TrimSpace(windows.UTF16ToString(volBuf)); v != "" {
				label = v + " (" + strings.TrimSuffix(drive, `\`) + ")"
			}
			fsName = strings.TrimSpace(windows.UTF16ToString(fsBuf))
		}
	}

	return readDiskCommon(ctx, drive, "", drive, label, fsName, false, nil)
}

func readNetwork(_ context.Context, buf []byte) (netCounters, []byte) {
	var tbl *windows.MibIfTable2
	if err := windows.GetIfTable2Ex(windows.MibIfTableNormal, &tbl); err != nil || tbl == nil {
		return netCounters{}, buf
	}
	defer windows.FreeMibTable(unsafe.Pointer(tbl))

	const (
		flagHardwareInterface = 0x01
		flagFilterInterface   = 0x02
		ifTypePropVirtual     = 53
	)
	rows := unsafe.Slice(&tbl.Table[0], int(tbl.NumEntries))
	var out netCounters
	for i := range rows {
		r := &rows[i]
		if r.OperStatus != windows.IfOperStatusUp {
			continue
		}
		if r.Type == windows.IF_TYPE_SOFTWARE_LOOPBACK || r.Type == windows.IF_TYPE_TUNNEL || r.Type == ifTypePropVirtual {
			continue
		}
		if r.InterfaceAndOperStatusFlags&flagFilterInterface != 0 || r.InterfaceAndOperStatusFlags&flagHardwareInterface == 0 {
			continue
		}
		if out.ifaces == nil {
			out.ifaces = map[string]ifaceBytes{}
		}
		key := "if" + strconv.FormatUint(uint64(r.InterfaceIndex), 10)
		out.ifaces[key] = ifaceBytes{rx: r.InOctets, tx: r.OutOctets}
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
	selfSID := currentUserSID()
	procs, next := readProcessesGopsutil(ctx, numCPU, prev, prevAt, now, func(_ context.Context, p *process.Process) bool {
		return windowsIsOwnProcess(p.Pid, selfSID)
	}, false)
	return procs, next, nil
}

func windowsIsOwnProcess(pid int32, selfSID *windows.SID) bool {
	if selfSID == nil || pid <= 0 {
		return false
	}
	h, err := windows.OpenProcess(winProcessQueryLimitedInformation, false, uint32(pid))
	if err != nil {
		return false
	}
	defer func() { _ = windows.CloseHandle(h) }()

	var tok windows.Token
	if err := windows.OpenProcessToken(h, windows.TOKEN_QUERY, &tok); err != nil {
		return false
	}
	defer func() { _ = tok.Close() }()

	tu, err := tok.GetTokenUser()
	return err == nil && tu != nil && tu.User.Sid != nil && windows.EqualSid(selfSID, tu.User.Sid)
}
