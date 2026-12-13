package pkgmgr

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/internal/versions"
)

// HasNetworkQuery distinguishes managers with a separate online query from
// those already reporting their locally cached repository data.
func HasNetworkQuery(id string) bool {
	return slices.Contains([]string{"brew", "scoop", "apt", "dnf", "pacman", "winget", "choco", "snap", "flatpak", "nix"}, id)
}

// Network checks availability only. Managers may refresh their own metadata;
// no install, upgrade, source agreement or profile change is requested.
func Network(ctx context.Context, c *versions.Cache, r run.Runner, env sysenv.Env, m inventory.PackageManager) inventory.PackageManager {
	if !HasNetworkQuery(m.ID) {
		return m
	}
	// Pacman's rootless online check requires pacman-contrib's checkupdates;
	// without it, keep local pacman -Qu results quietly without an error.
	if m.ID == "pacman" && findCheckupdates(m.Path, env) == "" {
		return m
	}
	m.Packages = slices.Clone(m.Packages)
	key := networkKey(env, m)
	cacheDir := pkgCacheDir(c.Dir)
	data, fetched, err := c.Query(ctx, key, func(ctx context.Context) ([]byte, error) {
		packages, e := queryNetwork(ctx, c.Client, cacheDir, r, env, m)
		if e != nil && len(packages) == 0 {
			return nil, e
		}
		result := networkResult{Packages: packages, Complete: e == nil}
		if e != nil {
			result.Warning = "some package sources could not be queried: " + strings.ReplaceAll(e.Error(), "\n", "; ")
		}
		if m.ID == "winget" {
			for _, local := range m.Packages {
				i := slices.IndexFunc(result.Packages, func(p inventory.SystemPackage) bool {
					return strings.EqualFold(p.Name, local.Name) && p.Version == local.Version
				})
				if i >= 0 {
					if local.Path != "" {
						result.Packages[i].Path = local.Path
					}
					if local.Kind != "" {
						result.Packages[i].Kind = local.Kind
					}
				} else {
					local.Available = ""
					result.Packages = append(result.Packages, local)
					result.Complete = false
					result.Warning = "some locally registered packages have no matched source"
				}
			}
		}
		return json.Marshal(result)
	})
	m.UpdateError = ""
	if len(data) > 0 {
		var result networkResult
		if e := json.Unmarshal(data, &result); e != nil {
			err = fmt.Errorf("read cached package query: %w", e)
		} else {
			m.Packages, m.UpdatesKnown, m.UpdatesFetched = result.Packages, result.Complete, fetched
			m.UpdateError = result.Warning
			if m.ID == "winget" {
				m.Unlisted = !result.Complete
			}
		}
	}
	if err != nil && !errors.Is(err, versions.ErrOffline) {
		m.UpdateError = err.Error()
	}
	return m
}

func pkgCacheDir(base string) string {
	if base != "" {
		return filepath.Join(base, "pkgmgr-cache")
	}
	return filepath.Join(os.TempDir(), "hearth-pkgmgr-cache")
}

// networkKey names the kept result of m's network query: m and the
// packages it holds, so that it is asked again once they change.
func networkKey(env sysenv.Env, m inventory.PackageManager) string {
	identity := slices.Clone(m.Packages)
	for i := range identity {
		identity[i].Available = ""
	}
	slices.SortFunc(identity, func(a, b inventory.SystemPackage) int {
		return strings.Compare(a.Name+"\x00"+a.Version+"\x00"+a.Path+"\x00"+a.Scope+"\x00"+a.Reference, b.Name+"\x00"+b.Version+"\x00"+b.Path+"\x00"+b.Scope+"\x00"+b.Reference)
	})
	keyEnv := queryEnv(env)
	keyData, _ := json.Marshal([]any{3, m.ID, m.Path, m.Prefix, keyEnv, identity})
	return fmt.Sprintf("packages-%x.json", sha256.Sum256(keyData))
}

// Forget drops the kept result of m's network query, as an operation
// changed its packages: WinGet's local list may not show it.
func Forget(c *versions.Cache, env sysenv.Env, m inventory.PackageManager) error {
	if !HasNetworkQuery(m.ID) {
		return nil
	}
	return c.Forget(networkKey(env, m))
}

// queryEnv keeps the variables that select a manager's installation and
// sources. Session values such as SSH_AUTH_SOCK change on every login and
// would make the offline cache unreachable.
func queryEnv(env sysenv.Env) []string {
	var out []string
	for _, kv := range env {
		name, _, _ := strings.Cut(kv, "=")
		switch {
		case slices.Contains([]string{"PATH", "Path", "HOME", "USERPROFILE", "LOCALAPPDATA", "ProgramData", "ChocolateyInstall", "SCOOP", "SCOOP_GLOBAL", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_STATE_HOME", "XDG_CACHE_HOME", "XDG_DATA_DIRS"}, name),
			strings.HasPrefix(name, "NIX_"), strings.HasPrefix(name, "FLATPAK_"):
			out = append(out, kv)
		}
	}
	slices.Sort(out)
	return out
}

type networkResult struct {
	Packages []inventory.SystemPackage
	Complete bool
	Warning  string
}

type networkProbe func(args ...string) (run.Result, error)

func queryNetwork(ctx context.Context, client *http.Client, cacheDir string, r run.Runner, env sysenv.Env, m inventory.PackageManager) ([]inventory.SystemPackage, error) {
	switch m.ID {
	case "brew":
		return queryBrewNetwork(ctx, client, m)
	case "scoop":
		return queryScoopNetwork(ctx, client, env, m)
	}
	env = append(slices.Clone(env), "LC_ALL=C", "LANG=C", "NO_COLOR=1", "TERM=dumb", "FLATPAK_FANCY_OUTPUT=0")
	switch m.ID {
	case "apt":
		return queryAPTNetwork(ctx, r, env, cacheDir, m)
	case "dnf":
		return queryDNFNetwork(ctx, r, env, cacheDir, m)
	case "pacman":
		return queryPacmanNetwork(ctx, r, env, cacheDir, m)
	}
	probe := func(args ...string) (run.Result, error) {
		res, err := r.Run(ctx, run.Cmd{Args: append([]string{m.Path}, args...), Env: env, Timeout: 60 * time.Second, MaxOutput: 16 << 20})
		if err != nil {
			return res, err
		}
		if res.Truncated {
			return res, fmt.Errorf("package query output truncated")
		}
		if res.ExitCode != 0 && (m.ID != "choco" || res.ExitCode != 2) {
			return res, queryExitError(res)
		}
		// Nix prints evaluation warnings of nixpkgs on any successful query.
		if len(strings.TrimSpace(string(res.Stderr))) > 0 && m.ID != "nix" {
			return res, fmt.Errorf("package query: %s", strings.TrimSpace(string(res.Stderr)))
		}
		return res, nil
	}
	switch m.ID {
	case "winget":
		return queryWinget(probe)
	case "choco":
		res, err := probe("outdated", "--limit-output", "--no-color")
		if err != nil {
			return nil, err
		}
		return chocoUpdates(m.Packages, res.Stdout)
	case "snap":
		res, err := probe("refresh", "--list")
		// snap reports the no-updates case on stderr.
		if err != nil && res.ExitCode == 0 && !res.Truncated && strings.TrimSpace(string(res.Stderr)) == snapUpToDate {
			res.Stdout, err = res.Stderr, nil
		}
		if err != nil {
			return nil, err
		}
		return snapUpdates(m.Packages, res.Stdout)
	case "flatpak":
		return queryFlatpak(probe)
	case "nix":
		return queryNixNetwork(ctx, r, env, m, probe)
	}
	return nil, fmt.Errorf("unsupported package query %s", m.ID)
}

// queryExitError names a failed query by its exit code, in hex for Windows'
// HRESULTs as WinGet's 0x8a15005e, and by the last line it printed, where
// WinGet and the others say why.
func queryExitError(res run.Result) error {
	code := strconv.Itoa(res.ExitCode)
	if res.ExitCode < 0 || res.ExitCode > 255 {
		code = fmt.Sprintf("%#x", uint32(res.ExitCode))
	}
	lines := strings.Split(strings.TrimSpace(string(res.Stderr)+"\n"+string(res.Stdout)), "\n")
	if last := strings.TrimSpace(renderLine(lines[len(lines)-1])); last != "" {
		return fmt.Errorf("package query exited %s: %s", code, last)
	}
	return fmt.Errorf("package query exited %s", code)
}
