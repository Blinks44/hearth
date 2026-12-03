// Package pkgmgr reads installed packages and checks availability. Detect is
// local; Network may refresh manager metadata when allowed. Neither installs
// packages, changes profiles or accepts source agreements.
package pkgmgr

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/sysenv"
)

type spec struct {
	id, name, command    string
	installed, updates   []string
	format, updateFormat string
	// updatesExit is an exit code of the updates query that still means
	// success: dnf's 100 when updates exist, pacman's 1 when none do.
	updatesExit int
}

// Detect finds managers in the terminal's and GUI's PATHs, plus standard
// installation locations. One failing probe preserves the other results.
func Detect(ctx context.Context, r run.Runner, term, gui sysenv.Env) (inventory.ToolState, error) {
	st := inventory.ToolState{Tool: "packages"}
	for _, s := range specs() {
		if ctx.Err() != nil {
			break
		}
		paths := append(sysenv.LookPathAll(s.command, term), sysenv.LookPathAll(s.command, gui)...)
		paths = append(paths, standardPaths(s.id, term)...)
		seen := map[string]bool{}
		for _, path := range paths {
			real, err := sysenv.RealPath(path)
			if err != nil {
				// An app execution alias, as WinGet's in WindowsApps,
				// cannot be opened: it stands for itself.
				if _, statErr := os.Stat(path); statErr != nil {
					continue
				}
				real = path
			}
			if seen[real] {
				continue
			}
			seen[real] = true
			st.PackageManagers = append(st.PackageManagers, detectManager(ctx, r, term, s, path))
		}
	}
	st.PackageManagers = append(st.PackageManagers, localManagers(term)...)
	return st, nil
}

// detectManager reads the packages of the manager s at path.
func detectManager(ctx context.Context, r run.Runner, term sysenv.Env, s spec, path string) inventory.PackageManager {
	m := inventory.PackageManager{ID: s.id, Name: s.name, Path: path}
	env := append(slices.Clone(term), "LC_ALL=C", "LANG=C", "NO_COLOR=1", "HOMEBREW_NO_AUTO_UPDATE=1", "HOMEBREW_NO_ANALYTICS=1", "HOMEBREW_NO_ENV_HINTS=1")
	probeTimeout := func(timeout time.Duration, args ...string) ([]byte, error) {
		res, err := r.Run(ctx, run.Cmd{Args: append([]string{path}, args...), Env: env, Timeout: timeout, MaxOutput: 16 << 20})
		if err != nil {
			return nil, fmt.Errorf("%s: %w", strings.Join(args, " "), err)
		}
		if res.Truncated {
			return nil, fmt.Errorf("%s: output truncated", strings.Join(args, " "))
		}
		if s.id == "apk" && slices.Equal(args, s.updates) && len(res.Stderr) > 0 {
			return nil, fmt.Errorf("%s: %s", strings.Join(args, " "), strings.TrimSpace(string(res.Stderr)))
		}
		if !s.exitOK(args, res.ExitCode) {
			return nil, fmt.Errorf("%s: exit %d", strings.Join(args, " "), res.ExitCode)
		}
		return res.Stdout, nil
	}
	probe := func(args ...string) ([]byte, error) {
		return probeTimeout(20*time.Second, args...)
	}
	if s.id == "brew" {
		brew(&m, probeTimeout)
		for _, key := range []string{"HOMEBREW_NO_AUTO_UPDATE", "HOMEBREW_NO_ANALYTICS"} {
			value := term.Get(key)
			if value == "" {
				value = "—"
			}
			m.Settings = append(m.Settings, key+"="+value)
		}
	} else {
		// Chocolatey's version comes with its packages, read from files.
		if s.id != "choco" {
			if data, err := probe("--version"); err == nil {
				m.Version = firstLine(string(data))
			}
		}
	}
	if s.id == "brew" {
		// Handled above with bounded concurrency and dedicated timeouts.
	} else if s.id == "winget" {
		wingetPackages(&m)
		m.FetchedAt = time.Now()
	} else if s.id == "choco" {
		chocoLocal(&m)
		m.FetchedAt = time.Now()
	} else if s.id == "nix" && nixProfiles(&m, term, probe) {
		// Modern profiles are local JSON, not nix-env environments.
		m.FetchedAt = time.Now()
	} else if len(s.installed) == 0 {
		m.Unlisted = true
	} else {
		data, err := probe(s.installed...)
		if err == nil {
			m.Packages, err = parse(s.format, data)
		}
		if err == nil {
			m.FetchedAt = time.Now()
			m.ReasonsKnown = reasons(&m, aptStates, pacmanDB)
			recordedSizes(&m, dpkgStatus, pacmanDB)
			orphans(ctx, r, env, &m)
		}
		if err != nil {
			m.Warnings = append(m.Warnings, err.Error())
		}
		if len(s.updates) > 0 && err == nil {
			data, err = probe(s.updates...)
			if err == nil {
				format := s.updateFormat
				if format == "" {
					format = s.format
				}
				err = applyUpdates(&m, format, data)
			}
			if err != nil {
				m.Warnings = append(m.Warnings, err.Error())
			} else {
				m.UpdatesKnown = true
			}
		}
	}
	slices.SortFunc(m.Packages, func(a, b inventory.SystemPackage) int { return strings.Compare(a.Name, b.Name) })
	return m
}

// exitOK reports whether a query of args that exited with code succeeded.
func (s spec) exitOK(args []string, code int) bool {
	return code == 0 || code == s.updatesExit && len(s.updates) > 0 && slices.Equal(args, s.updates)
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	return strings.Join(strings.Fields(line), " ") // snap --version pads its columns
}

func applyUpdates(m *inventory.PackageManager, format string, data []byte) error {
	packages, err := parse(format, data)
	if err != nil {
		return err
	}
	for _, u := range packages {
		for i := range m.Packages {
			if m.Packages[i].Name == u.Name && m.Packages[i].Architecture == u.Architecture {
				m.Packages[i].Available = u.Version
			}
		}
	}
	return nil
}

// MergeStale preserves previously fetched packages and metadata for any
// package manager whose latest probe failed with an empty package list, marking
// those managers Stale so the UI can show cached data alongside the error.
func MergeStale(prev, next *inventory.Snapshot) {
	if prev == nil || next == nil {
		return
	}
	prevSt, ok := prev.Tool("packages")
	if !ok || len(prevSt.PackageManagers) == 0 {
		return
	}
	for i := range next.Tools {
		if next.Tools[i].Tool != "packages" {
			continue
		}
		for j := range next.Tools[i].PackageManagers {
			m := &next.Tools[i].PackageManagers[j]
			if len(m.Packages) > 0 || len(m.Warnings) == 0 {
				continue
			}
			prevM, found := findPrevManager(prevSt.PackageManagers, m.Path, m.ID)
			if !found || len(prevM.Packages) == 0 {
				continue
			}
			m.Packages = slices.Clone(prevM.Packages)
			m.ReasonsKnown = prevM.ReasonsKnown
			m.UpdatesKnown = prevM.UpdatesKnown
			m.UpdatesFetched = prevM.UpdatesFetched
			if len(m.Taps) == 0 {
				m.Taps = slices.Clone(prevM.Taps)
			}
			m.Prefix = cmp.Or(m.Prefix, prevM.Prefix)
			m.Version = cmp.Or(m.Version, prevM.Version)
			if !prevM.FetchedAt.IsZero() {
				m.FetchedAt = prevM.FetchedAt
			} else if !prev.Taken.IsZero() {
				m.FetchedAt = prev.Taken
			}
			m.Stale = true
		}
		return
	}
}

func findPrevManager(prev []inventory.PackageManager, path, id string) (inventory.PackageManager, bool) {
	if path != "" {
		for _, m := range prev {
			if m.Path == path {
				return m, true
			}
		}
	}
	for _, m := range prev {
		if m.ID == id {
			return m, true
		}
	}
	return inventory.PackageManager{}, false
}
