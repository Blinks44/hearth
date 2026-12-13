package pkgmgr

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"testing"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/run"
)

type fakeInfoRunner struct {
	gotArgs []string
	out     string
	exit    int
	err     error
}

func (f *fakeInfoRunner) Run(_ context.Context, cmd run.Cmd) (run.Result, error) {
	f.gotArgs = slices.Clone(cmd.Args)
	return run.Result{Stdout: []byte(f.out), ExitCode: f.exit}, f.err
}

func TestInfoValidationAndUnsupported(t *testing.T) {
	t.Parallel()
	r := &fakeInfoRunner{}
	brew := inventory.PackageManager{ID: "brew", Path: "/opt/homebrew/bin/brew"}

	for _, bad := range []string{"", "   ", "-rf", "--version", "foo bar", "foo;rm"} {
		if _, err := Info(context.Background(), r, nil, brew, SearchResult{Name: bad}); !errors.Is(err, ErrInvalidPackageName) {
			t.Errorf("Info(%q) err = %v, want ErrInvalidPackageName", bad, err)
		}
	}
	if _, err := Info(context.Background(), r, nil, inventory.PackageManager{ID: "nix", Path: "/nix/bin/nix-env"}, SearchResult{Name: "ripgrep"}); err == nil {
		t.Fatal("expected unsupported error for nix")
	}
	if _, err := Info(context.Background(), r, nil, inventory.PackageManager{ID: "brew"}, SearchResult{Name: "ripgrep"}); err == nil {
		t.Fatal("expected missing path error for brew")
	}
}

func TestInfoManagers(t *testing.T) {
	t.Parallel()
	bin := t.TempDir()
	cases := []struct {
		name     string
		manager  inventory.PackageManager
		target   SearchResult
		stdout   string
		wantArgs []string
		check    func(t *testing.T, got PackageInfo)
	}{
		{
			name:    "brew_formula",
			manager: inventory.PackageManager{ID: "brew", Path: "/opt/homebrew/bin/brew"},
			target:  SearchResult{Name: "ripgrep", Kind: "formula"},
			stdout: `{
				"formulae": [{
					"name": "ripgrep",
					"full_name": "ripgrep",
					"tap": "homebrew/core",
					"desc": "Search tool like grep",
					"license": "Unlicense",
					"homepage": "https://github.com/BurntSushi/ripgrep",
					"versions": {"stable": "16.0.0"},
					"keg_only": true,
					"deprecated": false,
					"disabled": false,
					"dependencies": ["pcre2"],
					"build_dependencies": ["rust", "pkgconf"],
					"conflicts_with": ["rg-alt"],
					"caveats": "Add to PATH manually."
				}],
				"casks": []
			}`,
			wantArgs: []string{"/opt/homebrew/bin/brew", "info", "--json=v2", "--formula", "--", "ripgrep"},
			check: func(t *testing.T, got PackageInfo) {
				if got.Version != "16.0.0" || got.License != "Unlicense" || got.Origin != "homebrew/core" {
					t.Fatalf("unexpected formula info: %+v", got)
				}
				if got.Homepage != "https://github.com/BurntSushi/ripgrep" || !got.KegOnly || got.Caveats != "Add to PATH manually." {
					t.Fatalf("unexpected formula details: %+v", got)
				}
				if !slices.Equal(got.DependsOn, []string{"pcre2"}) || !slices.Equal(got.BuildDeps, []string{"rust", "pkgconf"}) || !slices.Equal(got.Conflicts, []string{"rg-alt"}) {
					t.Fatalf("unexpected deps/conflicts: %+v", got)
				}
			},
		},
		{
			name:    "brew_cask",
			manager: inventory.PackageManager{ID: "brew", Path: "/opt/homebrew/bin/brew"},
			target:  SearchResult{Name: "firefox", Kind: "cask"},
			stdout: `{
				"formulae": [],
				"casks": [{
					"token": "firefox",
					"tap": "homebrew/cask",
					"name": ["Mozilla Firefox"],
					"desc": "Web browser",
					"homepage": "https://www.mozilla.org/firefox/",
					"version": "161.0.1",
					"deprecated": true,
					"artifacts": [{"app": ["Firefox.app"], "target": "/Applications/Firefox.app"}],
					"depends_on": {"formula": ["gtk+3"], "cask": ["font-fira"]},
					"conflicts_with": {"cask": ["firefox@beta"]},
					"caveats": "Restart browser."
				}]
			}`,
			wantArgs: []string{"/opt/homebrew/bin/brew", "info", "--json=v2", "--cask", "--", "firefox"},
			check: func(t *testing.T, got PackageInfo) {
				if got.Kind != "cask" || got.Version != "161.0.1" || !got.Deprecated {
					t.Fatalf("unexpected cask info: %+v", got)
				}
				if !slices.Equal(got.Artifacts, []string{"/Applications/Firefox.app"}) || !slices.Equal(got.DependsOn, []string{"gtk+3", "font-fira"}) || !slices.Equal(got.Conflicts, []string{"firefox@beta"}) {
					t.Fatalf("unexpected cask arrays: %+v", got)
				}
			},
		},
		{
			name:    "apt",
			manager: inventory.PackageManager{ID: "apt", Path: filepath.Join(bin, "apt")},
			target:  SearchResult{Name: "ripgrep", Kind: "package"},
			stdout: `Package: ripgrep
Version: 14.1.0-1
Installed-Size: 4512
Section: utils
Depends: libc6 (>= 2.34), libpcre2-8-0 | libpcre2
Conflicts: rg-old
Homepage: https://github.com/BurntSushi/ripgrep
Description-en: Recursively searches directories for a regex pattern
 ripgrep is a line-oriented search tool.
 .
 Very fast.

Package: ripgrep
Version: 13.0.0-1
`,
			wantArgs: []string{filepath.Join(bin, "apt-cache"), "show", "--", "ripgrep"},
			check: func(t *testing.T, got PackageInfo) {
				if got.Version != "14.1.0-1" || got.Size != "4512 KiB" || got.Origin != "utils" || got.Homepage != "https://github.com/BurntSushi/ripgrep" {
					t.Fatalf("unexpected apt info: %+v", got)
				}
				if !slices.Equal(got.DependsOn, []string{"libc6", "libpcre2-8-0"}) || !slices.Equal(got.Conflicts, []string{"rg-old"}) {
					t.Fatalf("unexpected apt deps: %+v", got)
				}
			},
		},
		{
			name:    "dnf",
			manager: inventory.PackageManager{ID: "dnf", Path: "/usr/bin/dnf"},
			target:  SearchResult{Name: "ripgrep", Kind: "package"},
			stdout: `Available Packages
Name         : ripgrep
Version      : 14.1.1
Release      : 1.fc41
Size         : 1.8 M
Repository   : fedora
Summary      : Line oriented search tool
URL          : https://github.com/BurntSushi/ripgrep
License      : Unlicense OR MIT
Description  : ripgrep is a line-oriented search tool
             : that recursively searches the current directory.
`,
			wantArgs: []string{"/usr/bin/dnf", "info", "-q", "--", "ripgrep"},
			check: func(t *testing.T, got PackageInfo) {
				if got.Version != "14.1.1-1.fc41" || got.Origin != "fedora" || got.License != "Unlicense OR MIT" || got.Size != "1.8 M" {
					t.Fatalf("unexpected dnf info: %+v", got)
				}
				if got.Description != "ripgrep is a line-oriented search tool\nthat recursively searches the current directory." {
					t.Fatalf("unexpected dnf desc: %q", got.Description)
				}
			},
		},
		{
			name:    "pacman",
			manager: inventory.PackageManager{ID: "pacman", Path: "/usr/bin/pacman"},
			target:  SearchResult{Name: "ripgrep", Kind: "package"},
			stdout: `Repository      : extra
Name            : ripgrep
Version         : 14.1.1-1
Description     : A search tool combining The Silver Searcher and grep
URL             : https://github.com/BurntSushi/ripgrep
Licenses        : MIT  UNLICENSE
Depends On      : gcc-libs  pcre2>=10.40
Conflicts With  : None
Download Size   : 1.45 MiB
Installed Size  : 4.50 MiB
`,
			wantArgs: []string{"/usr/bin/pacman", "-Si", "--", "ripgrep"},
			check: func(t *testing.T, got PackageInfo) {
				if got.Origin != "extra" || got.Size != "4.50 MiB" || !slices.Equal(got.DependsOn, []string{"gcc-libs", "pcre2"}) || len(got.Conflicts) != 0 {
					t.Fatalf("unexpected pacman info: %+v", got)
				}
			},
		},
		{
			name:    "zypper",
			manager: inventory.PackageManager{ID: "zypper", Path: "/usr/bin/zypper"},
			target:  SearchResult{Name: "ripgrep", Kind: "package"},
			stdout: `Information for package ripgrep:
--------------------------------
Repository     : Main Repository (OSS)
Name           : ripgrep
Version        : 14.1.1-1.2
Installed Size : 4.2 MiB
Summary        : Line oriented search tool
Description    :
    ripgrep recursively searches directories.
`,
			wantArgs: []string{"/usr/bin/zypper", "--non-interactive", "info", "--", "ripgrep"},
			check: func(t *testing.T, got PackageInfo) {
				if got.Origin != "Main Repository (OSS)" || got.Size != "4.2 MiB" || got.Description != "ripgrep recursively searches directories." {
					t.Fatalf("unexpected zypper info: %+v", got)
				}
			},
		},
		{
			name:    "apk",
			manager: inventory.PackageManager{ID: "apk", Path: "/sbin/apk"},
			target:  SearchResult{Name: "ripgrep", Kind: "package"},
			stdout: `ripgrep-14.1.1-r0 description:
Fast regex search tool

ripgrep-14.1.1-r0 webpage:
https://github.com/BurntSushi/ripgrep

ripgrep-14.1.1-r0 installed size:
4200 KiB

ripgrep-14.1.1-r0 depends on:
so:libc.musl-x86_64.so.1
so:libpcre2-8.so.0

ripgrep-14.1.1-r0 license:
MIT
`,
			wantArgs: []string{"/sbin/apk", "info", "-a", "--", "ripgrep"},
			check: func(t *testing.T, got PackageInfo) {
				if got.Version != "14.1.1-r0" || got.Homepage != "https://github.com/BurntSushi/ripgrep" || got.License != "MIT" || len(got.DependsOn) != 2 {
					t.Fatalf("unexpected apk info: %+v", got)
				}
			},
		},
		{
			name:    "flatpak",
			manager: inventory.PackageManager{ID: "flatpak", Path: "/usr/bin/flatpak"},
			target:  SearchResult{Name: "org.mozilla.firefox", Kind: "app", Origin: "flathub"},
			stdout: `Firefox - Fast, Private & Safe Web Browser

          ID: org.mozilla.firefox
         Ref: app/org.mozilla.firefox/x86_64/stable
      Origin: flathub
     Version: 132.0
     License: MPL-2.0
    Download: 95.1 MB
   Installed: 254.0 MB
`,
			wantArgs: []string{"/usr/bin/flatpak", "remote-info", "--", "flathub", "org.mozilla.firefox"},
			check: func(t *testing.T, got PackageInfo) {
				if got.Version != "132.0" || got.License != "MPL-2.0" || got.Size != "254.0 MB" || got.Description != "Fast, Private & Safe Web Browser" {
					t.Fatalf("unexpected flatpak info: %+v", got)
				}
			},
		},
		{
			name:    "snap",
			manager: inventory.PackageManager{ID: "snap", Path: "/usr/bin/snap"},
			target:  SearchResult{Name: "ripgrep", Kind: "snap"},
			stdout: `name:      ripgrep
summary:   Fast grep alternative
publisher: BurntSushi
store-url: https://snapcraft.io/ripgrep
license:   MIT
description: |
  Line-oriented search tool.
channels:
  latest/stable:    14.1.1 2025-01-01 (42) 2MB classic
`,
			wantArgs: []string{"/usr/bin/snap", "info", "--", "ripgrep"},
			check: func(t *testing.T, got PackageInfo) {
				if got.Version != "14.1.1" || got.Homepage != "https://snapcraft.io/ripgrep" || got.Origin != "BurntSushi" {
					t.Fatalf("unexpected snap info: %+v", got)
				}
			},
		},
		{
			name:    "winget",
			manager: inventory.PackageManager{ID: "winget"},
			target:  SearchResult{Name: "BurntSushi.ripgrep.MSVC", Kind: "package"},
			stdout: `Found ripgrep [BurntSushi.ripgrep.MSVC]
Version: 14.1.1
Publisher: Andrew Gallant
Publisher Url: https://burntsushi.net
Homepage: https://github.com/BurntSushi/ripgrep
License: MIT
Description: Recursively searches directories for a regex pattern.
`,
			wantArgs: []string{"winget", "show", "--id", "BurntSushi.ripgrep.MSVC", "--exact", "--source", "winget", "--disable-interactivity", "--accept-source-agreements"},
			check: func(t *testing.T, got PackageInfo) {
				if got.Version != "14.1.1" || got.Homepage != "https://github.com/BurntSushi/ripgrep" || got.Origin != "Andrew Gallant" || got.License != "MIT" {
					t.Fatalf("unexpected winget info: %+v", got)
				}
			},
		},
		{
			name:    "winget_localized_ru",
			manager: inventory.PackageManager{ID: "winget"},
			target:  SearchResult{Name: "BurntSushi.ripgrep.MSVC", Kind: "package"},
			stdout: `Найдено RipGrep MSVC [BurntSushi.ripgrep.MSVC]
Версия: 16.0.0
Издатель: BurntSushi
URL-адрес издателя: https://github.com/BurntSushi
Описание:
  ripgrep is a line-oriented search tool.
Домашняя страница: https://github.com/BurntSushi/ripgrep
Лицензия: Dual License (MIT & Unlicense)
`,
			wantArgs: []string{"winget", "show", "--id", "BurntSushi.ripgrep.MSVC", "--exact", "--source", "winget", "--disable-interactivity", "--accept-source-agreements"},
			check: func(t *testing.T, got PackageInfo) {
				if got.Version != "16.0.0" || got.Origin != "BurntSushi" || got.Homepage != "https://github.com/BurntSushi/ripgrep" || got.License != "Dual License (MIT & Unlicense)" || got.Description != "ripgrep is a line-oriented search tool." {
					t.Fatalf("unexpected localized winget info: %+v", got)
				}
			},
		},
		{
			name:    "scoop",
			manager: inventory.PackageManager{ID: "scoop", Path: `C:\Users\dev\scoop\shims\scoop.ps1`},
			target:  SearchResult{Name: "ripgrep", Kind: "app"},
			stdout: `Name        : ripgrep
Description : Fast line-oriented search tool
Version     : 14.1.1
Source      : main
Website     : https://github.com/BurntSushi/ripgrep
License     : MIT
Dependencies: vcredist2022
Notes       : Run rg --help to get started.
`,
			wantArgs: []string{"powershell.exe", "-NoProfile", "-ExecutionPolicy", "Bypass", "-File", `C:\Users\dev\scoop\shims\scoop.ps1`, "info", "ripgrep"},
			check: func(t *testing.T, got PackageInfo) {
				if got.Origin != "main" || got.Homepage != "https://github.com/BurntSushi/ripgrep" || !slices.Equal(got.DependsOn, []string{"vcredist2022"}) || got.Caveats != "Run rg --help to get started." {
					t.Fatalf("unexpected scoop info: %+v", got)
				}
			},
		},
		{
			name:    "choco",
			manager: inventory.PackageManager{ID: "choco", Path: `C:\ProgramData\chocolatey\bin\choco.exe`},
			target:  SearchResult{Name: "ripgrep", Kind: "package"},
			stdout: `Chocolatey v2.2.2
ripgrep 14.1.1 [Approved]
 Title: ripgrep | Published: 2025-01-01
 Summary: Fast search tool
 Software Site: https://github.com/BurntSushi/ripgrep
 Software License: https://github.com/BurntSushi/ripgrep/blob/master/LICENSE-MIT
`,
			wantArgs: []string{`C:\ProgramData\chocolatey\bin\choco.exe`, "info", "ripgrep"},
			check: func(t *testing.T, got PackageInfo) {
				if got.Version != "14.1.1" || got.Homepage != "https://github.com/BurntSushi/ripgrep" || got.Description != "Fast search tool" {
					t.Fatalf("unexpected choco info: %+v", got)
				}
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := &fakeInfoRunner{out: tc.stdout}
			got, err := Info(context.Background(), r, nil, tc.manager, tc.target)
			if err != nil {
				t.Fatalf("Info() error = %v", err)
			}
			if !slices.Equal(r.gotArgs, tc.wantArgs) {
				t.Fatalf("argv = %v, want %v", r.gotArgs, tc.wantArgs)
			}
			tc.check(t, got)
		})
	}
}
