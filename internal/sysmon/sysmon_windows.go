//go:build windows

package sysmon

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"github.com/Blinks44/hearth/internal/run"
)

const (
	winSystemProcessorPerformanceInformation = 8
	winProcessQueryLimitedInformation        = 0x1000
	winTH32CSSnapProcess                     = 0x00000002
)

type winSysProcPerfInfo struct {
	IdleTime       int64
	KernelTime     int64
	UserTime       int64
	DpcTime        int64
	InterruptTime  int64
	InterruptCount uint32
	_              uint32
}

type winMemoryStatusEx struct {
	Length               uint32
	MemoryLoad           uint32
	TotalPhys            uint64
	AvailPhys            uint64
	TotalPageFile        uint64
	AvailPageFile        uint64
	TotalVirtual         uint64
	AvailVirtual         uint64
	AvailExtendedVirtual uint64
}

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

type winProcessMemoryCounters struct {
	CB                         uint32
	PageFaultCount             uint32
	PeakWorkingSetSize         uintptr
	WorkingSetSize             uintptr
	QuotaPeakPagedPoolUsage    uintptr
	QuotaPagedPoolUsage        uintptr
	QuotaPeakNonPagedPoolUsage uintptr
	QuotaNonPagedPoolUsage     uintptr
	PagefileUsage              uintptr
	PeakPagefileUsage          uintptr
}

var (
	modNtdll    = windows.NewLazySystemDLL("ntdll.dll")
	modKernel32 = windows.NewLazySystemDLL("kernel32.dll")
	modPsapi    = windows.NewLazySystemDLL("psapi.dll")

	procNtQuerySystemInformation = modNtdll.NewProc("NtQuerySystemInformation")
	procGlobalMemoryStatusEx     = modKernel32.NewProc("GlobalMemoryStatusEx")
	procGetPerformanceInfo       = modPsapi.NewProc("GetPerformanceInfo")
	procGetProcessMemoryInfo     = modPsapi.NewProc("GetProcessMemoryInfo")

	winCPUModelOnce sync.Once
	winCPUModelStr  string

	winSelfSIDOnce sync.Once
	winSelfSID     *windows.SID
)

func windowsCPUModel() string {
	winCPUModelOnce.Do(func() {
		k, err := registry.OpenKey(registry.LOCAL_MACHINE, `HARDWARE\DESCRIPTION\System\CentralProcessor\0`, registry.QUERY_VALUE)
		if err != nil {
			return
		}
		defer func() { _ = k.Close() }()
		if v, _, err := k.GetStringValue("ProcessorNameString"); err == nil {
			winCPUModelStr = strings.TrimSpace(v)
		}
	})
	return winCPUModelStr
}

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

func readCPUTicks() (total cpuTicks, cores []cpuTicks, meta cpuMeta) {
	meta.model = windowsCPUModel()

	n := max(runtime.NumCPU(), 1)
	buf := make([]winSysProcPerfInfo, n)
	var retLen uint32
	size := uint32(len(buf) * int(unsafe.Sizeof(winSysProcPerfInfo{})))
	r1, _, _ := procNtQuerySystemInformation.Call(
		uintptr(winSystemProcessorPerformanceInformation),
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(size),
		uintptr(unsafe.Pointer(&retLen)),
	)
	if r1 != 0 || retLen == 0 {
		return cpuTicks{}, nil, meta
	}

	count := min(int(retLen)/int(unsafe.Sizeof(winSysProcPerfInfo{})), len(buf))
	cores = make([]cpuTicks, count)
	for i := range count {
		info := buf[i]
		idle := uint64(max(info.IdleTime, 0))
		// On Windows, KernelTime includes IdleTime.
		sys := uint64(max(info.KernelTime-info.IdleTime, 0))
		user := uint64(max(info.UserTime, 0))
		t := cpuTicks{
			user:   user,
			system: sys,
			idle:   idle,
			total:  user + sys + idle,
		}
		cores[i] = t
		total.user += user
		total.system += sys
		total.idle += idle
		total.total += t.total
	}
	return total, cores, meta
}

func readMemory() MemorySnapshot {
	var ms winMemoryStatusEx
	ms.Length = uint32(unsafe.Sizeof(ms))
	r1, _, _ := procGlobalMemoryStatusEx.Call(uintptr(unsafe.Pointer(&ms)))
	if r1 == 0 || ms.TotalPhys == 0 {
		return MemorySnapshot{}
	}

	total := ms.TotalPhys
	avail := ms.AvailPhys
	var used uint64
	if total > avail {
		used = total - avail
	}

	var cached uint64
	var swapTotal, swapUsed uint64
	var pi winPerformanceInfo
	pi.CB = uint32(unsafe.Sizeof(pi))
	if r2, _, _ := procGetPerformanceInfo.Call(uintptr(unsafe.Pointer(&pi)), uintptr(pi.CB)); r2 != 0 && pi.PageSize > 0 {
		pageSize := uint64(pi.PageSize)
		cached = uint64(pi.SystemCache) * pageSize
		commitLimit := uint64(pi.CommitLimit) * pageSize
		commitTotal := uint64(pi.CommitTotal) * pageSize
		if commitLimit > total {
			swapTotal = commitLimit - total
		}
		if commitTotal > used {
			swapUsed = commitTotal - used
		}
	} else if ms.TotalPageFile > total {
		swapTotal = ms.TotalPageFile - total
		if ms.TotalPageFile > ms.AvailPageFile {
			pfUsed := ms.TotalPageFile - ms.AvailPageFile
			if pfUsed > used {
				swapUsed = pfUsed - used
			}
		}
	}

	active := used
	if cached > 0 && cached < used {
		active = used - cached
	}

	pct := clampPct(float64(used) / float64(total) * 100)
	return MemorySnapshot{
		Total:       total,
		Used:        used,
		Active:      active,
		Cached:      cached,
		Available:   avail,
		SwapTotal:   swapTotal,
		SwapUsed:    swapUsed,
		UsedPercent: pct,
	}
}

func readDisk() (DiskSnapshot, diskCounters) {
	drive := os.Getenv("SystemDrive")
	if drive == "" {
		drive = "C:"
	}
	if !strings.HasSuffix(drive, `\`) {
		drive += `\`
	}
	rootPtr, err := windows.UTF16PtrFromString(drive)
	if err != nil {
		return DiskSnapshot{}, diskCounters{}
	}
	var freeAvail, totalBytes, totalFree uint64
	if err := windows.GetDiskFreeSpaceEx(rootPtr, &freeAvail, &totalBytes, &totalFree); err != nil || totalBytes == 0 {
		return DiskSnapshot{}, diskCounters{}
	}
	var used uint64
	if totalBytes > freeAvail {
		used = totalBytes - freeAvail
	}

	label := strings.TrimSuffix(drive, `\`)
	fsName := ""
	volBuf := make([]uint16, windows.MAX_PATH+1)
	fsBuf := make([]uint16, windows.MAX_PATH+1)
	var serial, maxComp, flags uint32
	if err := windows.GetVolumeInformation(rootPtr, &volBuf[0], uint32(len(volBuf)), &serial, &maxComp, &flags, &fsBuf[0], uint32(len(fsBuf))); err == nil {
		if v := strings.TrimSpace(windows.UTF16ToString(volBuf)); v != "" {
			label = v + " (" + strings.TrimSuffix(drive, `\`) + ")"
		}
		fsName = strings.TrimSpace(windows.UTF16ToString(fsBuf))
	}

	return DiskSnapshot{
		Mount:       drive,
		Label:       label,
		FileSystem:  fsName,
		Total:       totalBytes,
		Used:        used,
		Free:        freeAvail,
		UsedPercent: clampPct(float64(used) / float64(totalBytes) * 100),
	}, diskCounters{}
}

func readProcesses(ctx context.Context, _ run.Runner, numCPU int, prev map[int]procCPUTick, prevAt, now time.Time) ([]ProcessInfo, map[int]procCPUTick) {
	if numCPU < 1 {
		numCPU = max(runtime.NumCPU(), 1)
	}
	snap, err := windows.CreateToolhelp32Snapshot(winTH32CSSnapProcess, 0)
	if err != nil {
		return nil, nil
	}
	defer func() { _ = windows.CloseHandle(snap) }()

	var entry windows.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	if err := windows.Process32First(snap, &entry); err != nil {
		return nil, nil
	}

	selfSID := currentUserSID()
	dt := now.Sub(prevAt).Seconds()
	hasDelta := !prevAt.IsZero() && dt > 0.05
	// FILETIME units are 100-nanosecond intervals (1e7 per second).
	const filetimeTicksPerSec = 1e7

	next := make(map[int]procCPUTick, 128)
	out := make([]ProcessInfo, 0, 128)
	pathBuf := make([]uint16, windows.MAX_PATH*2)

	for ctx.Err() == nil {
		pid := int(entry.ProcessID)
		if pid > 0 {
			name := windows.UTF16ToString(entry.ExeFile[:])
			if h, err := windows.OpenProcess(winProcessQueryLimitedInformation, false, entry.ProcessID); err == nil {
				var createT, exitT, kernelT, userT windows.Filetime
				var ticks uint64
				if err := windows.GetProcessTimes(h, &createT, &exitT, &kernelT, &userT); err == nil {
					ticks = filetimeToUint64(kernelT) + filetimeToUint64(userT)
					next[pid] = procCPUTick(ticks)
				}
				var cpuPct float64
				if hasDelta && ticks > 0 {
					if p, ok := prev[pid]; ok && ticks >= uint64(p) {
						dTicks := float64(ticks - uint64(p))
						cpuPct = clampPct((dTicks / (dt * filetimeTicksPerSec * float64(numCPU))) * 100)
					}
				}

				var mem winProcessMemoryCounters
				mem.CB = uint32(unsafe.Sizeof(mem))
				var memBytes uint64
				if r1, _, _ := procGetProcessMemoryInfo.Call(uintptr(h), uintptr(unsafe.Pointer(&mem)), uintptr(mem.CB)); r1 != 0 {
					memBytes = uint64(mem.WorkingSetSize)
				}

				var exePath string
				bufLen := uint32(len(pathBuf))
				if err := windows.QueryFullProcessImageName(h, 0, &pathBuf[0], &bufLen); err == nil && bufLen > 0 {
					exePath = windows.UTF16ToString(pathBuf[:bufLen])
					if name == "" {
						name = filepath.Base(exePath)
					}
				}

				own := false
				if selfSID != nil {
					var tok windows.Token
					if err := windows.OpenProcessToken(h, windows.TOKEN_QUERY, &tok); err == nil {
						if tu, err := tok.GetTokenUser(); err == nil && tu != nil && tu.User.Sid != nil {
							own = windows.EqualSid(selfSID, tu.User.Sid)
						}
						_ = tok.Close()
					}
				}
				_ = windows.CloseHandle(h)

				if memBytes > 0 || cpuPct > 0 {
					out = append(out, ProcessInfo{
						PID:      pid,
						PPID:     int(entry.ParentProcessID),
						Threads:  int(entry.Threads),
						Name:     name,
						Path:     exePath,
						Own:      own,
						CPU:      cpuPct,
						MemBytes: memBytes,
					})
				}
			}
		}
		if err := windows.Process32Next(snap, &entry); err != nil {
			break
		}
	}

	return out, next
}

// ReadProcessDetail returns on-demand process metadata on Windows.
func ReadProcessDetail(_ context.Context, _ run.Runner, pid int) ProcessDetail {
	return ProcessDetail{PID: pid}
}

func filetimeToUint64(ft windows.Filetime) uint64 {
	return uint64(ft.HighDateTime)<<32 | uint64(ft.LowDateTime)
}
