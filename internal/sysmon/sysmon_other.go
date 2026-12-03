//go:build !darwin && !linux && !windows

package sysmon

import (
	"context"
	"time"

	"github.com/Blinks44/hearth/internal/run"
)

func readCPUTicks() (cpuTicks, []cpuTicks, cpuMeta) { return cpuTicks{}, nil, cpuMeta{} }
func readMemory() MemorySnapshot                    { return MemorySnapshot{} }
func readDisk() (DiskSnapshot, diskCounters)        { return DiskSnapshot{}, diskCounters{} }
func readProcesses(context.Context, run.Runner, int, map[int]procCPUTick, time.Time, time.Time) ([]ProcessInfo, map[int]procCPUTick) {
	return nil, nil
}

// ReadProcessDetail returns empty details on unsupported platforms.
func ReadProcessDetail(_ context.Context, _ run.Runner, pid int) ProcessDetail {
	return ProcessDetail{PID: pid}
}
