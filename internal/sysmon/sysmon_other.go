//go:build !darwin && !linux && !windows

package sysmon

import (
	"context"
	"time"

	"github.com/Blinks44/hearth/internal/run"
)

func platformCPUExtra(_ context.Context, _ *[]cpuTicks, _ *cpuMeta)   {}
func readMemory(_ context.Context) MemorySnapshot                     { return MemorySnapshot{} }
func readDisk(_ context.Context) (DiskSnapshot, diskCounters)         { return DiskSnapshot{}, diskCounters{} }
func readNetwork(_ context.Context, buf []byte) (netCounters, []byte) { return netCounters{}, buf }
func readProcesses(
	context.Context,
	run.Runner,
	int,
	map[int]procCPUTick,
	time.Time,
	time.Time,
	map[int]cachedProcArgs,
) ([]ProcessInfo, map[int]procCPUTick, map[int]cachedProcArgs) {
	return nil, nil, nil
}
