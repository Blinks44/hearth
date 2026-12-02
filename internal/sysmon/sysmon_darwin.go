//go:build darwin

package sysmon

import (
	"context"
	"encoding/binary"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
	"golang.org/x/sys/unix"

	"github.com/Blinks44/hearth/internal/run"
)

const (
	darwinProcessorCPULoadInfo = 2
	darwinCPUStateUser         = 0
	darwinCPUStateSystem       = 1
	darwinCPUStateIdle         = 2
	darwinCPUStateNice         = 3
	darwinCPUStateMax          = 4

	darwinHostVMInfo64      = 4
	darwinHostVMInfo64Count = 38

	kCFStringEncodingUTF8 = 0x08000100
	kCFNumberSInt64Type   = 4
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

type darwinAPI struct {
	machHostSelf      func() uint32
	taskSelfTrap      func() uint32
	hostProcessorInfo func(host uint32, flavor int32, outCount *uint32, outInfo **uint32, outInfoCnt *uint32) int32
	hostStatistics64  func(host uint32, flavor int32, outInfo unsafe.Pointer, outCnt *uint32) int32
	vmDeallocate      func(task uint32, addr, size uintptr) int32
	getloadavg        func(out *float64, nelem int32) int32

	// Optional Objective-C thermal state (class and selectors resolved once).
	objcMsgSendPtr func(id, sel uintptr) uintptr
	objcMsgSendInt func(id, sel uintptr) int64
	nsProcInfoCls  uintptr
	selProcInfo    uintptr
	selThermal     uintptr
	hasThermal     bool

	// Optional IOKit + CoreFoundation for zero-subprocess disk I/O throughput.
	ioServiceMatching        func(name string) uintptr
	ioServiceGetMatchingSvcs func(mainPort uint32, matching uintptr, existing *uint32) int32
	ioIteratorNext           func(iter uint32) uint32
	ioObjectRelease          func(obj uint32) int32
	ioRegistryCreateProps    func(entry uint32, props *uintptr, alloc uintptr, opts uint32) int32
	cfStringCreateWithCStr   func(alloc uintptr, cstr string, enc uint32) uintptr
	cfDictionaryGetValue     func(dict, key uintptr) uintptr
	cfNumberGetValue         func(num uintptr, typ int32, out unsafe.Pointer) bool
	cfRelease                func(cf uintptr)
	cfKeyStatistics          uintptr
	cfKeyBytesRead           uintptr
	cfKeyBytesWritten        uintptr
	hasIOKit                 bool
}

var (
	darwinAPIOnce sync.Once
	darwinAPIVal  *darwinAPI

	darwinCPUStaticOnce sync.Once
	darwinCPUModel      string
	darwinPerfCores     int
	darwinEffCores      int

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
			!registerSym(&api.taskSelfTrap, lib, "task_self_trap") ||
			!registerSym(&api.hostProcessorInfo, lib, "host_processor_info") ||
			!registerSym(&api.hostStatistics64, lib, "host_statistics64") ||
			!registerSym(&api.vmDeallocate, lib, "vm_deallocate") ||
			!registerSym(&api.getloadavg, lib, "getloadavg") {
			return
		}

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

		if iokit, err := purego.Dlopen("/System/Library/Frameworks/IOKit.framework/IOKit", purego.RTLD_NOW|purego.RTLD_LOCAL); err == nil {
			if cf, err := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_NOW|purego.RTLD_LOCAL); err == nil {
				if registerSym(&api.ioServiceMatching, iokit, "IOServiceMatching") &&
					registerSym(&api.ioServiceGetMatchingSvcs, iokit, "IOServiceGetMatchingServices") &&
					registerSym(&api.ioIteratorNext, iokit, "IOIteratorNext") &&
					registerSym(&api.ioObjectRelease, iokit, "IOObjectRelease") &&
					registerSym(&api.ioRegistryCreateProps, iokit, "IORegistryEntryCreateCFProperties") &&
					registerSym(&api.cfStringCreateWithCStr, cf, "CFStringCreateWithCString") &&
					registerSym(&api.cfDictionaryGetValue, cf, "CFDictionaryGetValue") &&
					registerSym(&api.cfNumberGetValue, cf, "CFNumberGetValue") &&
					registerSym(&api.cfRelease, cf, "CFRelease") {
					api.cfKeyStatistics = api.cfStringCreateWithCStr(0, "Statistics", kCFStringEncodingUTF8)
					api.cfKeyBytesRead = api.cfStringCreateWithCStr(0, "Bytes (Read)", kCFStringEncodingUTF8)
					api.cfKeyBytesWritten = api.cfStringCreateWithCStr(0, "Bytes (Write)", kCFStringEncodingUTF8)
					if api.cfKeyStatistics != 0 && api.cfKeyBytesRead != 0 && api.cfKeyBytesWritten != 0 {
						api.hasIOKit = true
					}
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

func darwinStaticCPU() (model string, perf, eff int) {
	darwinCPUStaticOnce.Do(func() {
		if brand, err := unix.Sysctl("machdep.cpu.brand_string"); err == nil {
			darwinCPUModel = strings.TrimSpace(brand)
		}
		if p, err := unix.SysctlUint32("hw.perflevel0.logicalcpu"); err == nil && p > 0 {
			darwinPerfCores = int(p)
		}
		if e, err := unix.SysctlUint32("hw.perflevel1.logicalcpu"); err == nil && e > 0 {
			darwinEffCores = int(e)
		}
	})
	return darwinCPUModel, darwinPerfCores, darwinEffCores
}

func readCPUTicks() (total cpuTicks, cores []cpuTicks, meta cpuMeta) {
	api := loadDarwinAPI()
	if api == nil {
		return cpuTicks{}, nil, cpuMeta{}
	}

	meta.model, meta.perfCores, meta.effCores = darwinStaticCPU()

	var loads [3]float64
	if api.getloadavg(&loads[0], 3) == 3 {
		meta.load1, meta.load5, meta.load15 = loads[0], loads[1], loads[2]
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

	if api.hasThermal {
		meta.thermal = readDarwinThermal(api)
	}

	host := api.machHostSelf()
	var cpuCount uint32
	var infoPtr *uint32
	var infoCnt uint32
	kr := api.hostProcessorInfo(host, darwinProcessorCPULoadInfo, &cpuCount, &infoPtr, &infoCnt)
	if kr != 0 || cpuCount == 0 || infoPtr == nil {
		return cpuTicks{}, nil, meta
	}
	defer func() {
		api.vmDeallocate(api.taskSelfTrap(), uintptr(unsafe.Pointer(infoPtr)), uintptr(infoCnt)*4)
	}()

	raw := unsafe.Slice(infoPtr, int(infoCnt))
	n := int(cpuCount)
	if len(raw) < n*darwinCPUStateMax {
		n = len(raw) / darwinCPUStateMax
	}
	cores = make([]cpuTicks, n)
	for i := range n {
		base := i * darwinCPUStateMax
		u := uint64(raw[base+darwinCPUStateUser]) + uint64(raw[base+darwinCPUStateNice])
		sys := uint64(raw[base+darwinCPUStateSystem])
		idle := uint64(raw[base+darwinCPUStateIdle])
		t := cpuTicks{
			user:   u,
			system: sys,
			idle:   idle,
			total:  u + sys + idle,
		}
		cores[i] = t
		total.user += u
		total.system += sys
		total.idle += idle
		total.total += t.total
	}

	// On Apple Silicon, host_processor_info lists E-cores first (CPU 0..E-1) and
	// P-cores after them (CPU E..N-1). Reorder so P-cores appear first (P1..Pn, E1..En),
	// matching Hearth's design and hw.perflevel0 / hw.perflevel1 ordering.
	if meta.perfCores > 0 && meta.effCores > 0 && meta.perfCores+meta.effCores == len(cores) {
		reordered := make([]cpuTicks, 0, len(cores))
		reordered = append(reordered, cores[meta.effCores:]...)
		reordered = append(reordered, cores[:meta.effCores]...)
		cores = reordered
	}

	return total, cores, meta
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

func readMemory() MemorySnapshot {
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
	if raw, err := unix.SysctlRaw("vm.swapusage"); err == nil && len(raw) >= 24 {
		swapTotal = binary.LittleEndian.Uint64(raw[0:8])
		swapUsed = binary.LittleEndian.Uint64(raw[16:24])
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

func readDisk() (DiskSnapshot, diskCounters) {
	mount, label := darwinStaticDisk()
	var st unix.Statfs_t
	if err := unix.Statfs(mount, &st); err != nil {
		if mount != "/" {
			if err2 := unix.Statfs("/", &st); err2 != nil {
				return DiskSnapshot{}, diskCounters{}
			}
		} else {
			return DiskSnapshot{}, diskCounters{}
		}
	}
	bsize := uint64(st.Bsize)
	total := st.Blocks * bsize
	free := st.Bavail * bsize
	var used uint64
	if total > free {
		used = total - free
	}
	fsName := strings.ToUpper(unix.ByteSliceToString(st.Fstypename[:]))
	var pct float64
	if total > 0 {
		pct = clampPct(float64(used) / float64(total) * 100)
	}
	snap := DiskSnapshot{
		Mount:       "/",
		Label:       label,
		FileSystem:  fsName,
		Total:       total,
		Used:        used,
		Free:        free,
		UsedPercent: pct,
	}
	return snap, readDarwinDiskCounters()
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

func readDarwinDiskCounters() diskCounters {
	api := loadDarwinAPI()
	if api == nil || !api.hasIOKit {
		return diskCounters{}
	}
	matching := api.ioServiceMatching("IOBlockStorageDriver")
	if matching == 0 {
		return diskCounters{}
	}
	var iter uint32
	if api.ioServiceGetMatchingSvcs(0, matching, &iter) != 0 || iter == 0 {
		return diskCounters{}
	}
	defer api.ioObjectRelease(iter)

	var totalRead, totalWrite uint64
	found := false
	for {
		entry := api.ioIteratorNext(iter)
		if entry == 0 {
			break
		}
		var props uintptr
		if api.ioRegistryCreateProps(entry, &props, 0, 0) == 0 && props != 0 {
			stats := api.cfDictionaryGetValue(props, api.cfKeyStatistics)
			if stats != 0 {
				if v := api.cfDictionaryGetValue(stats, api.cfKeyBytesRead); v != 0 {
					var n int64
					if api.cfNumberGetValue(v, kCFNumberSInt64Type, unsafe.Pointer(&n)) && n >= 0 {
						totalRead += uint64(n)
						found = true
					}
				}
				if v := api.cfDictionaryGetValue(stats, api.cfKeyBytesWritten); v != 0 {
					var n int64
					if api.cfNumberGetValue(v, kCFNumberSInt64Type, unsafe.Pointer(&n)) && n >= 0 {
						totalWrite += uint64(n)
						found = true
					}
				}
			}
			api.cfRelease(props)
		}
		api.ioObjectRelease(entry)
	}
	return diskCounters{
		readBytes:  totalRead,
		writeBytes: totalWrite,
		ok:         found,
	}
}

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

// ReadProcessDetail collects on-demand working directory and thread count for one PID.
func ReadProcessDetail(ctx context.Context, r run.Runner, pid int) ProcessDetail {
	detail := ProcessDetail{PID: pid}
	if r == nil || pid <= 0 {
		return detail
	}
	pCtx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()

	pidStr := strconv.Itoa(pid)
	var (
		resCWD     run.Result
		resThreads run.Result
		wg         sync.WaitGroup
	)
	wg.Go(func() {
		resCWD, _ = r.Run(pCtx, run.Cmd{
			Args:      []string{"/usr/sbin/lsof", "-a", "-p", pidStr, "-d", "cwd", "-Fn"},
			Timeout:   1500 * time.Millisecond,
			MaxOutput: 64 * 1024,
		})
	})
	wg.Go(func() {
		resThreads, _ = r.Run(pCtx, run.Cmd{
			Args:      []string{"/bin/ps", "-M", "-p", pidStr},
			Timeout:   1500 * time.Millisecond,
			MaxOutput: 256 * 1024,
		})
	})
	wg.Wait()

	detail.CWD = parseDarwinLsofCWD(string(resCWD.Stdout))
	detail.Threads = parseDarwinThreadCount(string(resThreads.Stdout))
	return detail
}
