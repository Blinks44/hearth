//go:build darwin

package sysmon

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/shirou/gopsutil/v4/load"
	"github.com/shirou/gopsutil/v4/mem"
	"golang.org/x/sys/unix"

	"github.com/Blinks44/hearth/internal/run"
)

const (
	darwinHostVMInfo64      = 4
	darwinHostVMInfo64Count = 38
)

type darwinVMStats64 struct {
	FreeCount                          uint32
	ActiveCount                        uint32
	InactiveCount                      uint32
	WireCount                          uint32
	ZeroFillCount                      uint64
	Reactivations                      uint64
	Pageins                            uint64
	Pageouts                           uint64
	Faults                             uint64
	CowFaults                          uint64
	Lookups                            uint64
	Hits                               uint64
	Purges                             uint64
	PurgeableCount                     uint32
	SpeculativeCount                   uint32
	Decompressions                     uint64
	Compressions                       uint64
	Swapins                            uint64
	Swapouts                           uint64
	CompressorPageCount                uint32
	ThrottledCount                     uint32
	ExternalPageCount                  uint32
	InternalPageCount                  uint32
	TotalUncompressedPagesInCompressor uint64
}

// darwinAPI holds only the macOS-native symbols not covered accurately or
// without subprocesses by gopsutil:
// - host_statistics64 for Activity Monitor memory breakdown (internal/purgeable/compressor)
// - NSProcessInfo.thermalState for Apple thermal state
// - sysctl(NET_RT_IFLIST2) for zero-subprocess network counters (gopsutil shells out to netstat)
type darwinAPI struct {
	machHostSelf     func() uint32
	hostStatistics64 func(host uint32, flavor int32, outInfo unsafe.Pointer, outCnt *uint32) int32
	sysctl           func(name *int32, namelen uint32, oldp unsafe.Pointer, oldlenp *uintptr, newp unsafe.Pointer, newlen uintptr) int32

	objcMsgSendPtr func(id, sel uintptr) uintptr
	objcMsgSendInt func(id, sel uintptr) int64
	nsProcInfoCls  uintptr
	selProcInfo    uintptr
	selThermal     uintptr
	hasThermal     bool
}

var (
	darwinAPIOnce sync.Once
	darwinAPIVal  *darwinAPI

	darwinHybridOnce sync.Once
	darwinPerfCores  int
	darwinEffCores   int

	darwinDiskStaticOnce sync.Once
	darwinDiskMount      string
	darwinDiskLabel      string
)

func loadDarwinAPI() *darwinAPI {
	darwinAPIOnce.Do(func() {
		lib, err := purego.Dlopen("/usr/lib/libSystem.B.dylib", purego.RTLD_NOW|purego.RTLD_LOCAL)
		if err != nil {
			return
		}
		var api darwinAPI
		if !registerSym(&api.machHostSelf, lib, "mach_host_self") ||
			!registerSym(&api.hostStatistics64, lib, "host_statistics64") {
			return
		}
		registerSym(&api.sysctl, lib, "sysctl")

		if objc, err := purego.Dlopen("/usr/lib/libobjc.A.dylib", purego.RTLD_NOW|purego.RTLD_LOCAL); err == nil {
			var objcGetClass func(name string) uintptr
			var selRegisterName func(name string) uintptr
			if registerSym(&objcGetClass, objc, "objc_getClass") &&
				registerSym(&selRegisterName, objc, "sel_registerName") &&
				registerSym(&api.objcMsgSendPtr, objc, "objc_msgSend") &&
				registerSym(&api.objcMsgSendInt, objc, "objc_msgSend") {
				api.nsProcInfoCls = objcGetClass("NSProcessInfo")
				api.selProcInfo = selRegisterName("processInfo")
				api.selThermal = selRegisterName("thermalState")
				if api.nsProcInfoCls != 0 && api.selProcInfo != 0 && api.selThermal != 0 {
					api.hasThermal = true
				}
			}
		}

		darwinAPIVal = &api
	})
	return darwinAPIVal
}

func registerSym(fptr any, lib uintptr, name string) bool {
	sym, err := purego.Dlsym(lib, name)
	if err != nil {
		return false
	}
	purego.RegisterFunc(fptr, sym)
	return true
}

func darwinHybridCores() (perf, eff int) {
	darwinHybridOnce.Do(func() {
		if p, err := unix.SysctlUint32("hw.perflevel0.logicalcpu"); err == nil && p > 0 {
			darwinPerfCores = int(p)
		}
		if e, err := unix.SysctlUint32("hw.perflevel1.logicalcpu"); err == nil && e > 0 {
			darwinEffCores = int(e)
		}
	})
	return darwinPerfCores, darwinEffCores
}

func platformCPUExtra(ctx context.Context, cores *[]cpuTicks, meta *cpuMeta) {
	meta.perfCores, meta.effCores = darwinHybridCores()

	if avg, err := load.AvgWithContext(ctx); err == nil && avg != nil {
		meta.load1, meta.load5, meta.load15 = avg.Load1, avg.Load5, avg.Load15
		meta.hasLoadAvg = true
	}

	if level, err := unix.SysctlUint32("kern.memorystatus_vm_pressure_level"); err == nil {
		switch {
		case level >= 4:
			meta.nativePressure = PressureCritical
		case level >= 2:
			meta.nativePressure = PressureWarning
		default:
			meta.nativePressure = PressureNormal
		}
	}

	if api := loadDarwinAPI(); api != nil && api.hasThermal {
		meta.thermal = readDarwinThermal(api)
	}

	// On Apple Silicon, host_processor_info lists E-cores first (CPU 0..E-1) and
	// P-cores after them (CPU E..N-1). Reorder so P-cores appear first (P1..Pn, E1..En),
	// matching Hearth's design and hw.perflevel0 / hw.perflevel1 ordering.
	if meta.perfCores > 0 && meta.effCores > 0 && meta.perfCores+meta.effCores == len(*cores) {
		c := *cores
		reordered := make([]cpuTicks, 0, len(c))
		reordered = append(reordered, c[meta.effCores:]...)
		reordered = append(reordered, c[:meta.effCores]...)
		*cores = reordered
	}
}

func readDarwinThermal(api *darwinAPI) ThermalState {
	procInfo := api.objcMsgSendPtr(api.nsProcInfoCls, api.selProcInfo)
	if procInfo == 0 {
		return ThermalUnknown
	}
	switch api.objcMsgSendInt(procInfo, api.selThermal) {
	case 0:
		return ThermalNominal
	case 1:
		return ThermalFair
	case 2:
		return ThermalSerious
	case 3:
		return ThermalCritical
	default:
		return ThermalUnknown
	}
}

func readMemory(ctx context.Context) MemorySnapshot {
	api := loadDarwinAPI()
	total, err := unix.SysctlUint64("hw.memsize")
	if err != nil || total == 0 {
		return MemorySnapshot{}
	}

	pageSize := uint64(os.Getpagesize())
	if pageSize == 0 {
		pageSize = 4096
	}

	var active, cached, used, available uint64
	if api != nil {
		var vm darwinVMStats64
		cnt := uint32(darwinHostVMInfo64Count)
		if api.hostStatistics64(api.machHostSelf(), darwinHostVMInfo64, unsafe.Pointer(&vm), &cnt) == 0 {
			// Activity Monitor formula:
			// App memory = internal - purgeable
			// Used = App + Wired + Compressed
			// Cached = external + purgeable
			var appPages uint64
			if vm.InternalPageCount > vm.PurgeableCount {
				appPages = uint64(vm.InternalPageCount - vm.PurgeableCount)
			}
			wiredPages := uint64(vm.WireCount)
			compPages := uint64(vm.CompressorPageCount)
			active = (appPages + wiredPages) * pageSize
			used = (appPages + wiredPages + compPages) * pageSize
			cached = (uint64(vm.ExternalPageCount) + uint64(vm.PurgeableCount)) * pageSize
			if used > total {
				used = total
			}
			available = total - used
		}
	}

	var swapTotal, swapUsed uint64
	if sw, err := mem.SwapMemoryWithContext(ctx); err == nil && sw != nil {
		swapTotal = sw.Total
		swapUsed = sw.Used
	}

	var pct float64
	if total > 0 {
		pct = clampPct(float64(used) / float64(total) * 100)
	}
	return MemorySnapshot{
		Total:       total,
		Used:        used,
		Active:      active,
		Cached:      cached,
		Available:   available,
		SwapTotal:   swapTotal,
		SwapUsed:    swapUsed,
		UsedPercent: pct,
	}
}

func darwinStaticDisk() (mount, label string) {
	darwinDiskStaticOnce.Do(func() {
		darwinDiskMount = "/"
		if _, err := os.Stat("/System/Volumes/Data"); err == nil {
			darwinDiskMount = "/System/Volumes/Data"
		}
		darwinDiskLabel = darwinVolumeLabel()
	})
	return darwinDiskMount, darwinDiskLabel
}

func readDisk(ctx context.Context) (DiskSnapshot, diskCounters) {
	mount, label := darwinStaticDisk()
	return readDiskCommon(ctx, mount, "/", "/", label, "", true, nil)
}

func darwinVolumeLabel() string {
	entries, err := os.ReadDir("/Volumes")
	if err != nil {
		return "Macintosh HD"
	}
	for _, e := range entries {
		full := filepath.Join("/Volumes", e.Name())
		target, err := os.Readlink(full)
		if err == nil && target == "/" {
			return e.Name()
		}
	}
	return "Macintosh HD"
}

func readNetwork(_ context.Context) netCounters {
	api := loadDarwinAPI()
	if api == nil || api.sysctl == nil {
		return netCounters{}
	}
	mib := [6]int32{unix.CTL_NET, unix.AF_ROUTE, 0, 0, unix.NET_RT_IFLIST2, 0}
	for range 3 {
		var size uintptr
		if api.sysctl(&mib[0], uint32(len(mib)), nil, &size, nil, 0) != 0 || size == 0 {
			return netCounters{}
		}
		buf := make([]byte, size+1024)
		n := uintptr(len(buf))
		if api.sysctl(&mib[0], uint32(len(mib)), unsafe.Pointer(&buf[0]), &n, nil, 0) != 0 {
			continue
		}
		if n == 0 {
			return netCounters{}
		}
		if int(n) > len(buf) {
			n = uintptr(len(buf))
		}
		return parseDarwinIfList2(buf[:n])
	}
	return netCounters{}
}

// readProcesses uses setuid-root /bin/ps on macOS so system processes owned by
// other UIDs (WindowServer, kernel_task, root daemons) report accurate RSS and %CPU.
// Unprivileged proc_pidinfo(PROC_PIDTASKINFO) returns zero for non-owned PIDs.
func readProcesses(ctx context.Context, r run.Runner, numCPU int, _ map[int]procCPUTick, _ time.Time, _ time.Time) ([]ProcessInfo, map[int]procCPUTick) {
	if r == nil {
		return nil, nil
	}
	pCtx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()

	var (
		resSummary run.Result
		errSummary error
		resArgs    run.Result
		wg         sync.WaitGroup
	)
	wg.Go(func() {
		resSummary, errSummary = r.Run(pCtx, run.Cmd{
			Args:      []string{"/bin/ps", "-axo", "pid=,ppid=,uid=,%cpu=,rss=,comm="},
			Timeout:   1500 * time.Millisecond,
			MaxOutput: 2 * 1024 * 1024,
		})
	})
	wg.Go(func() {
		resArgs, _ = r.Run(pCtx, run.Cmd{
			Args:      []string{"/bin/ps", "-axo", "pid=,args="},
			Timeout:   1500 * time.Millisecond,
			MaxOutput: 4 * 1024 * 1024,
		})
	})
	wg.Wait()
	if errSummary != nil {
		return nil, nil
	}
	return parseDarwinPS(string(resSummary.Stdout), string(resArgs.Stdout), os.Getuid(), numCPU), nil
}
