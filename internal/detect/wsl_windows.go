//go:build windows

package detect

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/sysenv"
)

const wslProbeTimeout = 5 * time.Second

// detectWSL inspects Windows Subsystem for Linux strictly read-only without
// waking stopped distributions.
func detectWSL(ctx context.Context, r run.Runner, env sysenv.Env, home string) *inventory.WSLState {
	st := &inventory.WSLState{
		WindowsBuild: readWindowsBuild(),
	}
	if home != "" {
		st.ConfigPath = filepath.Join(home, ".wslconfig")
		if data, err := os.ReadFile(st.ConfigPath); err == nil {
			st.ConfigExists = true
			if len(data) <= 64*1024 {
				st.ConfigRaw = string(data)
			}
			st.Config = ParseWSLConfig(data)
		}
	}

	wslExe := findWSLExe(env)
	st.Path = wslExe
	if wslExe == "" {
		st.Status = inventory.WSLNotInstalled
		return st
	}

	wslEnv := append(slices.Clone(env), "WSL_UTF8=1")

	listRes, listErr := r.Run(ctx, run.Cmd{
		Args:    []string{wslExe, "--list", "--verbose"},
		Env:     wslEnv,
		Timeout: wslProbeTimeout,
	})
	listCode := listRes.ExitCode
	if listErr != nil && listCode == 0 {
		listCode = 1
	}
	if listErr == nil && listRes.ExitCode == 0 {
		st.Distros = ParseWSLListVerbose(listRes.Stdout)
	}

	statusRes, statusErr := r.Run(ctx, run.Cmd{
		Args:    []string{wslExe, "--status"},
		Env:     wslEnv,
		Timeout: wslProbeTimeout,
	})
	statusCode := statusRes.ExitCode
	if statusErr != nil && statusCode == 0 {
		statusCode = 1
	}
	combinedStatus := append(slices.Clone(statusRes.Stdout), '\n')
	combinedStatus = append(combinedStatus, statusRes.Stderr...)
	info := ParseWSLStatus(combinedStatus)

	// Probe --version (supported on modern WSL 2.0+ Store/GitHub builds) without waking any distro.
	if verRes, err := r.Run(ctx, run.Cmd{
		Args:    []string{wslExe, "--version"},
		Env:     wslEnv,
		Timeout: wslProbeTimeout,
	}); err == nil && verRes.ExitCode == 0 {
		v, k := ParseWSLVersion(verRes.Stdout)
		if v != "" {
			info.Version = v
		}
		if k != "" {
			info.KernelVersion = k
		}
	}

	st.Version = info.Version
	st.KernelVersion = info.KernelVersion
	st.DefaultVersion = info.DefaultVersion
	st.DefaultDistro = info.DefaultDistro
	for _, d := range st.Distros {
		if d.Default {
			st.DefaultDistro = d.Name
			break
		}
	}

	enrichWSLDistrosFromRegistry(st.Distros)
	st.Status = ClassifyWSLStatus(true, st.Distros, info, listCode, statusCode)
	return st
}

func findWSLExe(env sysenv.Env) string {
	if paths := sysenv.LookPathAll("wsl.exe", env); len(paths) > 0 {
		return paths[0]
	}
	if sysDir, err := windows.GetSystemDirectory(); err == nil && sysDir != "" {
		candidate := filepath.Join(sysDir, "wsl.exe")
		if _, err := os.Stat(candidate); err == nil {
			return candidate
		}
	}
	return ""
}

func readWindowsBuild() int {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\Windows NT\CurrentVersion`, registry.QUERY_VALUE)
	if err != nil {
		return 0
	}
	defer func() { _ = k.Close() }()
	s, _, err := k.GetStringValue("CurrentBuildNumber")
	if err != nil {
		return 0
	}
	n, _ := strconv.Atoi(strings.TrimSpace(s))
	return n
}

type lxssEntry struct {
	basePath  string
	vhdxPath  string
	vhdxBytes int64
	sparse    bool
}

// enrichWSLDistrosFromRegistry reads HKCU\Software\Microsoft\Windows\CurrentVersion\Lxss
// to obtain each distribution's BasePath and ext4.vhdx size without starting VMs.
func enrichWSLDistrosFromRegistry(distros []inventory.WSLDistro) {
	if len(distros) == 0 {
		return
	}
	entries := readLxssEntries()
	for i := range distros {
		key := strings.ToLower(distros[i].Name)
		e, ok := entries[key]
		if !ok {
			continue
		}
		distros[i].BasePath = e.basePath
		distros[i].VHDXPath = e.vhdxPath
		distros[i].VHDXBytes = e.vhdxBytes
		distros[i].Sparse = e.sparse
	}
}

func readLxssEntries() map[string]lxssEntry {
	root, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Lxss`, registry.ENUMERATE_SUB_KEYS)
	if err != nil {
		return nil
	}
	defer func() { _ = root.Close() }()

	names, err := root.ReadSubKeyNames(-1)
	if err != nil {
		return nil
	}
	out := make(map[string]lxssEntry, len(names))
	for _, sub := range names {
		k, err := registry.OpenKey(root, sub, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		distroName, _, err1 := k.GetStringValue("DistributionName")
		basePath, _, err2 := k.GetStringValue("BasePath")
		_ = k.Close()
		if err1 != nil || err2 != nil || distroName == "" || basePath == "" {
			continue
		}
		cleanBase := cleanWindowsLongPath(basePath)
		e := lxssEntry{basePath: cleanBase}
		vhdx := filepath.Join(cleanBase, "ext4.vhdx")
		if info, err := os.Stat(vhdx); err == nil && !info.IsDir() {
			e.vhdxPath = vhdx
			e.vhdxBytes = info.Size()
			e.sparse = isSparseFile(vhdx)
		}
		out[strings.ToLower(distroName)] = e
	}
	return out
}

func cleanWindowsLongPath(p string) string {
	p = strings.TrimSpace(p)
	if strings.HasPrefix(p, `\\?\UNC\`) {
		return `\\` + strings.TrimPrefix(p, `\\?\UNC\`)
	}
	return strings.TrimPrefix(p, `\\?\`)
}

func isSparseFile(path string) bool {
	ptr, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return false
	}
	attrs, err := windows.GetFileAttributes(ptr)
	if err != nil {
		return false
	}
	return attrs&windows.FILE_ATTRIBUTE_SPARSE_FILE != 0
}
