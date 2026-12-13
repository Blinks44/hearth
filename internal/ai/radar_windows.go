package ai

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unsafe"

	"github.com/shirou/gopsutil/v4/process"
	"golang.org/x/sys/windows"

	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/sysenv"
)

func scanLiveAgentProcesses(ctx context.Context, _ run.Runner, _ sysenv.Env) []LiveAgentProcess {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil
	}
	defer func() { _ = windows.CloseHandle(snap) }()

	var entry windows.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	if err := windows.Process32First(snap, &entry); err != nil {
		return nil
	}
	selfPID := uint32(os.Getpid())
	var out []LiveAgentProcess
	for ctx.Err() == nil {
		if entry.ProcessID != selfPID && entry.ProcessID > 4 {
			exe := windows.UTF16ToString(entry.ExeFile[:])
			if agent := windowsAgentProcess(ctx, entry.ProcessID, exe); agent != "" {
				out = append(out, LiveAgentProcess{
					Agent: agent,
					PID:   strconv.FormatUint(uint64(entry.ProcessID), 10),
				})
			}
		}
		if err := windows.Process32Next(snap, &entry); err != nil {
			break
		}
	}
	return out
}

// Check the snapshot name and owner before querying any command line.
// An inaccessible process cannot be distinguished from an IDE helper.
func windowsAgentProcess(ctx context.Context, pid uint32, exe string) string {
	base := strings.TrimSuffix(strings.ToLower(exe), ".exe")
	if exactAgentBinary(base) == "" && !agentInterpreter(base) {
		return ""
	}
	if !sysenv.OwnProcess(int32(pid)) {
		return ""
	}
	p := &process.Process{Pid: int32(pid)}
	args, err := p.CmdlineSliceWithContext(ctx)
	if err != nil {
		return ""
	}
	id := matchAgentProcess(exe, args)
	if id == "" || agentInterpreter(base) {
		return id
	}
	// Electron desktop apps can share the CLI's filename even in the main process.
	path, err := p.ExeWithContext(ctx)
	if err != nil {
		return ""
	}
	resources := filepath.Join(filepath.Dir(path), "resources")
	for _, file := range []string{"app.asar", filepath.Join("app", "package.json")} {
		if _, err := os.Stat(filepath.Join(resources, file)); err == nil {
			return ""
		}
	}
	return id
}
