package pkgmgr

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/sysenv"
)

const linuxNetworkTimeout = 90 * time.Second

// queryAPTNetwork refreshes APT package lists into an isolated Hearth cache
// directory without root privileges or touching /var/lib/apt/lists, then lists
// upgradable packages against that isolated cache.
func queryAPTNetwork(ctx context.Context, r run.Runner, env sysenv.Env, cacheDir string, m inventory.PackageManager) ([]inventory.SystemPackage, error) {
	base := filepath.Join(cacheDir, "apt")
	listsDir := filepath.Join(base, "lists")
	cacheSub := filepath.Join(base, "cache")
	for _, dir := range []string{
		filepath.Join(listsDir, "partial"),
		filepath.Join(cacheSub, "archives", "partial"),
	} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, fmt.Errorf("prepare apt cache: %w", err)
		}
	}

	aptOpts := []string{
		"-o", "Dir::State::Lists=" + listsDir,
		"-o", "Dir::Cache=" + cacheSub,
		"-o", "Debug::NoLocking=1",
		"-o", "Acquire::Languages=none",
	}

	aptGet := "apt-get"
	if filepath.IsAbs(m.Path) {
		aptGet = filepath.Join(filepath.Dir(m.Path), "apt-get")
	}

	updateArgs := append(append([]string{aptGet}, aptOpts...), "-q", "update")
	res, err := r.Run(ctx, run.Cmd{Args: updateArgs, Env: env, Timeout: linuxNetworkTimeout, MaxOutput: 16 << 20})
	if err != nil {
		return nil, fmt.Errorf("apt-get update: %w", err)
	}
	if res.Truncated {
		return nil, fmt.Errorf("apt-get update: output truncated")
	}
	var partialErr error
	if res.ExitCode != 0 {
		partialErr = queryExitError(res)
		if !aptHasPackageLists(listsDir) {
			return nil, partialErr
		}
	}

	listArgs := append(append([]string{m.Path}, aptOpts...), "list", "--upgradable")
	res, err = r.Run(ctx, run.Cmd{Args: listArgs, Env: env, Timeout: 30 * time.Second, MaxOutput: 16 << 20})
	if err != nil {
		return nil, fmt.Errorf("apt list --upgradable: %w", err)
	}
	if res.Truncated {
		return nil, fmt.Errorf("apt list --upgradable: output truncated")
	}
	if res.ExitCode != 0 {
		return nil, queryExitError(res)
	}
	return applyParsedUpdates(m.Packages, "apt", res.Stdout, partialErr)
}

func aptHasPackageLists(listsDir string) bool {
	entries, err := os.ReadDir(listsDir)
	if err != nil {
		return false
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if name == "lock" {
			continue
		}
		if strings.Contains(name, "_Packages") || strings.HasSuffix(name, "_InRelease") || strings.HasSuffix(name, "_Release") {
			return true
		}
	}
	return false
}

// queryDNFNetwork refreshes repository metadata into an isolated user cache
// directory without root privileges or touching /var/cache/dnf.
func queryDNFNetwork(ctx context.Context, r run.Runner, env sysenv.Env, cacheDir string, m inventory.PackageManager) ([]inventory.SystemPackage, error) {
	dnfCache := filepath.Join(cacheDir, "dnf")
	if err := os.MkdirAll(dnfCache, 0o700); err != nil {
		return nil, fmt.Errorf("prepare dnf cache: %w", err)
	}
	args := []string{m.Path, "--refresh", "--setopt=cachedir=" + dnfCache, "--quiet", "check-update"}
	res, err := r.Run(ctx, run.Cmd{Args: args, Env: env, Timeout: linuxNetworkTimeout, MaxOutput: 16 << 20})
	if err != nil {
		return nil, fmt.Errorf("dnf check-update: %w", err)
	}
	if res.Truncated {
		return nil, fmt.Errorf("dnf check-update: output truncated")
	}
	if res.ExitCode == 0 {
		return clearAvailable(m.Packages), nil
	}
	if res.ExitCode != 100 {
		return nil, queryExitError(res)
	}
	return applyParsedUpdates(m.Packages, "rpm", res.Stdout, nil)
}

// queryPacmanNetwork runs pacman-contrib's rootless checkupdates helper in an
// isolated temporary sync database so /var/lib/pacman/sync is never modified.
func queryPacmanNetwork(ctx context.Context, r run.Runner, env sysenv.Env, cacheDir string, m inventory.PackageManager) ([]inventory.SystemPackage, error) {
	helper := findCheckupdates(m.Path, env)
	if helper == "" {
		return nil, fmt.Errorf("checkupdates not installed")
	}
	dbDir := filepath.Join(cacheDir, "pacman")
	if err := os.MkdirAll(dbDir, 0o700); err != nil {
		return nil, fmt.Errorf("prepare pacman checkupdates db: %w", err)
	}
	runEnv := append(slices.Clone(env), "CHECKUPDATES_DB="+dbDir)
	res, err := r.Run(ctx, run.Cmd{Args: []string{helper}, Env: runEnv, Timeout: linuxNetworkTimeout, MaxOutput: 16 << 20})
	if err != nil {
		return nil, fmt.Errorf("checkupdates: %w", err)
	}
	if res.Truncated {
		return nil, fmt.Errorf("checkupdates: output truncated")
	}
	// checkupdates exits 2 when no updates are available, 0 when updates exist.
	if res.ExitCode == 2 {
		return clearAvailable(m.Packages), nil
	}
	if res.ExitCode != 0 {
		return nil, queryExitError(res)
	}
	return applyParsedUpdates(m.Packages, "pairs", res.Stdout, nil)
}

func findCheckupdates(pacmanPath string, env sysenv.Env) string {
	if filepath.IsAbs(pacmanPath) {
		sibling := filepath.Join(filepath.Dir(pacmanPath), "checkupdates")
		if info, err := os.Stat(sibling); err == nil && !info.IsDir() {
			return sibling
		}
	}
	if paths := sysenv.LookPathAll("checkupdates", env); len(paths) > 0 {
		return paths[0]
	}
	return ""
}

func clearAvailable(pkgs []inventory.SystemPackage) []inventory.SystemPackage {
	out := slices.Clone(pkgs)
	for i := range out {
		out[i].Available = ""
	}
	return out
}

func applyParsedUpdates(installed []inventory.SystemPackage, format string, data []byte, partialErr error) ([]inventory.SystemPackage, error) {
	updates, err := parse(format, data)
	if err != nil {
		return nil, err
	}
	out := clearAvailable(installed)
	for _, u := range updates {
		for i := range out {
			if out[i].Name == u.Name && out[i].Architecture == u.Architecture {
				out[i].Available = u.Version
			}
		}
	}
	return out, partialErr
}
