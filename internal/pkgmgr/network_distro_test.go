package pkgmgr

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/internal/versions"
)

func TestNetworkAPT(t *testing.T) {
	t.Parallel()
	cacheDir := t.TempDir()
	base := filepath.Join(pkgCacheDir(cacheDir), "apt")
	listsDir := filepath.Join(base, "lists")
	cacheSub := filepath.Join(base, "cache")
	aptOpts := []string{
		"-o", "Dir::State::Lists=" + listsDir,
		"-o", "Dir::Cache=" + cacheSub,
		"-o", "Debug::NoLocking=1",
		"-o", "Acquire::Languages=none",
	}
	binDir := t.TempDir()
	aptPath := filepath.Join(binDir, "apt")
	aptGetPath := filepath.Join(binDir, "apt-get")
	updateArgs := append(append([]string{aptGetPath}, aptOpts...), "-q", "update")
	listArgs := append(append([]string{aptPath}, aptOpts...), "list", "--upgradable")

	f := &run.Fake{}
	f.Set(run.Result{ExitCode: 0}, nil, updateArgs...)
	f.Set(run.Result{
		Stdout: []byte("Listing...\ncurl/noble-updates 8.5.0-2ubuntu10.6 amd64 [upgradable from: 8.5.0-2ubuntu10.5]\n"),
		Stderr: []byte("WARNING: apt does not have a stable CLI interface. Use with caution in scripts.\n"),
	}, nil, listArgs...)

	now := time.Date(2026, 12, 12, 14, 0, 0, 0, time.UTC)
	c := &versions.Cache{Dir: cacheDir, Now: func() time.Time { return now }}
	m := inventory.PackageManager{
		ID:           "apt",
		Name:         "APT",
		Path:         aptPath,
		UpdatesKnown: true,
		Packages: []inventory.SystemPackage{
			{Name: "curl", Version: "8.5.0-2ubuntu10.5", Kind: "package"},
			{Name: "git", Version: "1:2.43.0-1", Available: "old-stale", Kind: "package"},
		},
	}

	got := Network(t.Context(), c, f, sysenv.Env{"PATH=" + binDir}, m)
	if !got.UpdatesKnown || got.UpdateError != "" || !got.UpdatesFetched.Equal(now) {
		t.Fatalf("unexpected apt network result: %+v", got)
	}
	if got.Packages[0].Available != "8.5.0-2ubuntu10.6" || got.Packages[1].Available != "" {
		t.Fatalf("unexpected apt updates: %+v", got.Packages)
	}

	// Total update failure with no cached lists preserves local state.
	fFail := &run.Fake{}
	fFail.Set(run.Result{ExitCode: 100, Stderr: []byte("E: Could not resolve archive.ubuntu.com\n")}, nil, updateArgs...)
	cFail := &versions.Cache{Dir: t.TempDir()}
	failBase := filepath.Join(pkgCacheDir(cFail.Dir), "apt")
	failOpts := []string{
		"-o", "Dir::State::Lists=" + filepath.Join(failBase, "lists"),
		"-o", "Dir::Cache=" + filepath.Join(failBase, "cache"),
		"-o", "Debug::NoLocking=1",
		"-o", "Acquire::Languages=none",
	}
	fFail.Set(run.Result{ExitCode: 100, Stderr: []byte("E: offline\n")}, nil, append(append([]string{aptGetPath}, failOpts...), "-q", "update")...)
	failed := Network(t.Context(), cFail, fFail, sysenv.Env{"PATH=" + binDir}, m)
	if failed.UpdateError == "" || failed.Packages[1].Available != "old-stale" {
		t.Fatalf("expected total APT failure to preserve local state, got %+v", failed)
	}

	// Partial repo failure when lists exist still surfaces updates with a warning.
	cPartial := &versions.Cache{Dir: t.TempDir()}
	partialBase := filepath.Join(pkgCacheDir(cPartial.Dir), "apt")
	partialLists := filepath.Join(partialBase, "lists")
	if err := os.MkdirAll(partialLists, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(partialLists, "archive.ubuntu.com_ubuntu_dists_noble_InRelease"), []byte("ok"), 0o600); err != nil {
		t.Fatal(err)
	}
	partialOpts := []string{
		"-o", "Dir::State::Lists=" + partialLists,
		"-o", "Dir::Cache=" + filepath.Join(partialBase, "cache"),
		"-o", "Debug::NoLocking=1",
		"-o", "Acquire::Languages=none",
	}
	fPartial := &run.Fake{}
	fPartial.Set(run.Result{ExitCode: 100, Stderr: []byte("E: private repo unreadable\n")}, nil, append(append([]string{aptGetPath}, partialOpts...), "-q", "update")...)
	fPartial.Set(run.Result{Stdout: []byte("curl/noble 8.5.0-2ubuntu10.6 amd64\n")}, nil, append(append([]string{aptPath}, partialOpts...), "list", "--upgradable")...)
	partial := Network(t.Context(), cPartial, fPartial, sysenv.Env{"PATH=" + binDir}, m)
	if partial.UpdateError == "" || partial.Packages[0].Available != "8.5.0-2ubuntu10.6" {
		t.Fatalf("expected partial APT updates with warning, got %+v", partial)
	}
}

func TestNetworkDNF(t *testing.T) {
	t.Parallel()
	cacheDir := t.TempDir()
	dnfCache := filepath.Join(pkgCacheDir(cacheDir), "dnf")
	dnfPath := filepath.Join(t.TempDir(), "dnf")
	args := []string{dnfPath, "--refresh", "--setopt=cachedir=" + dnfCache, "--quiet", "check-update"}

	f := &run.Fake{}
	f.Set(run.Result{
		ExitCode: 100,
		Stdout:   []byte("git.x86_64   2.48.1-1.fc41   updates\n"),
	}, nil, args...)

	now := time.Date(2026, 12, 12, 14, 0, 0, 0, time.UTC)
	c := &versions.Cache{Dir: cacheDir, Now: func() time.Time { return now }}
	m := inventory.PackageManager{
		ID:           "dnf",
		Name:         "DNF",
		Path:         dnfPath,
		UpdatesKnown: true,
		Packages: []inventory.SystemPackage{
			{Name: "git", Version: "2.47.0-1.fc41", Kind: "package"},
			{Name: "curl", Version: "8.9.1-1.fc41", Available: "old", Kind: "package"},
		},
	}

	got := Network(t.Context(), c, f, nil, m)
	if !got.UpdatesKnown || got.UpdateError != "" || got.Packages[0].Available != "2.48.1-1.fc41" || got.Packages[1].Available != "" {
		t.Fatalf("unexpected dnf result: %+v", got)
	}

	// Exit 0 means everything is up to date.
	f.Set(run.Result{ExitCode: 0}, nil, args...)
	upToDate := Network(versions.WithForce(t.Context()), c, f, nil, m)
	if !upToDate.UpdatesKnown || upToDate.UpdateError != "" || upToDate.Packages[0].Available != "" {
		t.Fatalf("expected up-to-date dnf result, got %+v", upToDate)
	}
}

func TestNetworkPacmanCheckupdates(t *testing.T) {
	t.Parallel()
	t.Run("with checkupdates", func(t *testing.T) {
		t.Parallel()
		binDir := t.TempDir()
		pacmanPath := filepath.Join(binDir, "pacman")
		helperPath := filepath.Join(binDir, "checkupdates")
		if err := os.WriteFile(helperPath, []byte("#!/bin/sh\n"), 0o700); err != nil {
			t.Fatal(err)
		}
		f := &run.Fake{}
		f.Set(run.Result{ExitCode: 0, Stdout: []byte("git 2.47.0-1 -> 2.48.1-1\n")}, nil, helperPath)
		cacheDir := t.TempDir()
		now := time.Date(2026, 12, 12, 14, 0, 0, 0, time.UTC)
		c := &versions.Cache{Dir: cacheDir, Now: func() time.Time { return now }}
		m := inventory.PackageManager{
			ID:           "pacman",
			Name:         "Pacman",
			Path:         pacmanPath,
			UpdatesKnown: true,
			Packages: []inventory.SystemPackage{
				{Name: "git", Version: "2.47.0-1", Kind: "package"},
			},
		}
		got := Network(t.Context(), c, f, sysenv.Env{"PATH=" + binDir}, m)
		if !got.UpdatesKnown || got.UpdateError != "" || !got.UpdatesFetched.Equal(now) || got.Packages[0].Available != "2.48.1-1" {
			t.Fatalf("unexpected pacman checkupdates result: %+v", got)
		}
		calls := f.Calls()
		if len(calls) != 1 || !slices.ContainsFunc(calls[0].Env, func(kv string) bool { return strings.HasPrefix(kv, "CHECKUPDATES_DB=") }) {
			t.Fatalf("expected CHECKUPDATES_DB env on checkupdates call: %+v", calls)
		}
		// Exit 2 means no updates available.
		f.Set(run.Result{ExitCode: 2}, nil, helperPath)
		empty := Network(versions.WithForce(t.Context()), c, f, sysenv.Env{"PATH=" + binDir}, m)
		if !empty.UpdatesKnown || empty.UpdateError != "" || empty.Packages[0].Available != "" {
			t.Fatalf("expected exit 2 to mean up-to-date, got %+v", empty)
		}
	})

	t.Run("without checkupdates keeps local quietly", func(t *testing.T) {
		t.Parallel()
		binDir := t.TempDir()
		f := &run.Fake{}
		m := inventory.PackageManager{
			ID:           "pacman",
			Name:         "Pacman",
			Path:         filepath.Join(binDir, "pacman"),
			UpdatesKnown: true,
			Packages: []inventory.SystemPackage{
				{Name: "git", Version: "2.47.0-1", Available: "2.48.0-1", Kind: "package"},
			},
		}
		got := Network(t.Context(), &versions.Cache{Dir: t.TempDir()}, f, sysenv.Env{"PATH=" + binDir}, m)
		if len(f.Calls()) != 0 || got.UpdateError != "" || !got.UpdatesFetched.IsZero() || got.Packages[0].Available != "2.48.0-1" {
			t.Fatalf("expected pacman without checkupdates to stay local quietly, got %+v", got)
		}
	})
}
