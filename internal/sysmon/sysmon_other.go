//go:build !darwin && !linux && !windows

package sysmon

import (
	"context"
	"time"

	"github.com/Blinks44/hearth/internal/run"
)

func platformCPUExtra(_ context.Context, _ *[]cpuTicks, _ *cpuMeta) {}
func readMemory(_ context.Context) MemorySnapshot                   { return MemorySnapshot{} }
func readDisk(_ context.Context) (DiskSnapshot, diskCounters)       { return DiskSnapshot{}, diskCounters{} }
func readNetwork(_ context.Context) netCounters                     { return netCounters{} }
func readProcesses(context.Context, run.Runner, int, map[int]procCPUTick, time.Time, time.Time) ([]ProcessInfo, map[int]procCPUTick) {
	return nil, nil
}
