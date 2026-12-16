package ui

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/detect"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/projects"
	"github.com/Blinks44/hearth/internal/sysenv"
)

// TestStage6GitSSHAndHomebrew verifies the Stage 6.1 Git screen:
// SSH hosts card with ~/.ssh/config link, on-demand ssh -T check statuses,
// and macOS Apple Git soft banner + Homebrew Git install proposal.
func TestStage6GitSSHAndHomebrew(t *testing.T) {
	a := NewApp()
	a.Home = home
	sh := &fakeShell{}
	a.Shell = sh
	a.BuildPlan = func(build func(sysenv.Env, ops.Terminal) (ops.Plan, error), done func(ops.Plan, error)) {
		done(build(sysenv.Env{"HOME=" + home}, nil))
	}
	var checked []string
	a.CheckSSHHost = func(alias string, done func(detect.SSHHostCheck)) {
		checked = append(checked, alias)
		if alias == "github-work" {
			done(detect.SSHHostCheck{Alias: alias, OK: true, User: "octocat"})
			return
		}
		done(detect.SSHHostCheck{Alias: alias, Err: "Permission denied (publickey)."})
	}
	a.Snapshot = &inventory.Snapshot{
		Taken: time.Unix(1_000_000, 0),
		Tools: []inventory.ToolState{
			{
				Tool: "packages",
				PackageManagers: []inventory.PackageManager{
					{ID: "brew", Name: "Homebrew", Path: "/opt/homebrew/bin/brew"},
				},
			},
			{
				Tool: "git",
				Installations: []inventory.Installation{
					{Tool: "git", Path: "/usr/bin/git", Version: "2.39.5", Source: inventory.Source{Kind: inventory.KindSystem}, OnPath: 1},
				},
				Git: &inventory.GitState{
					SSHConfigFile: home + "/.ssh/config",
					Hosts: []inventory.SSHHost{
						{Alias: "github-work", HostName: "github.com", User: "git", IdentityFile: home + "/.ssh/id_work"},
						{Alias: "prod-bastion", HostName: "bastion.example.com", User: "deploy", Port: "2222"},
					},
				},
			},
		},
	}

	a.router.Push(gitPage)
	tt := ui.NewTester(a.View, 1280, 820)
	tt.Advance(time.Second)

	if runtime.GOOS == "darwin" {
		hasTexts(t, tt, "Install Homebrew Git")
	}
	if err := tt.Click("Open Git settings →"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)

	hasTexts(t, tt,
		"SSH hosts",
		"github-work",
		"git@github.com · ~/.ssh/id_work",
		"prod-bastion",
		"deploy@bastion.example.com:2222",
		"Test",
	)

	if err := tt.Click("Test"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(checked) != 1 || checked[0] != "github-work" {
		t.Fatalf("checked = %v, want [github-work]", checked)
	}
	hasTexts(t, tt, "Connected")

	// Narrow window and Russian locale render cleanly without missing controls.
	ttNarrow := ui.NewTester(a.View, 1000, 680)
	ttNarrow.Advance(time.Second)
	hasTexts(t, ttNarrow, "SSH hosts", "github-work", "Connected")

	i18n.SetLocaleFunc(func() string { return "ru" })
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	ttRu := ui.NewTester(a.View, 1000, 680)
	ttRu.Advance(time.Second)
	hasTexts(t, ttRu, "SSH-хосты", "Доступен")
}

// TestStage6JSRegistriesCorepackCaches verifies Stage 6.2 npm / pnpm / Yarn:
// Registries & caches segment tab, .npmrc registries (without leaking raw tokens),
// interactive Corepack toggle proposing ops.CorepackPlan, caches cleanup, and Bun card.
func TestStage6JSRegistriesCorepackCaches(t *testing.T) {
	a := NewApp()
	a.Home = home
	sh := &fakeShell{}
	a.Shell = sh
	a.BuildPlan = func(build func(sysenv.Env, ops.Terminal) (ops.Plan, error), done func(ops.Plan, error)) {
		done(build(sysenv.Env{"HOME=" + home}, nil))
	}
	a.Snapshot = &inventory.Snapshot{
		Taken: time.Unix(1_000_000, 0),
		Tools: []inventory.ToolState{
			{
				Tool: "npm",
				Installations: []inventory.Installation{
					{Tool: "npm", Path: "/opt/homebrew/bin/npm", Version: "10.9.0", OnPath: 1},
				},
				NpmRegistries: []inventory.NpmRegistry{
					{URL: "https://registry.npmjs.org/", File: home + "/.npmrc"},
					{Scope: "@acme", URL: "https://npm.pkg.github.com/", HasAuth: true, File: home + "/.npmrc"},
				},
			},
			{
				Tool: "corepack",
				Installations: []inventory.Installation{
					{Tool: "corepack", Path: "/opt/homebrew/bin/corepack", Version: "0.31.0", OnPath: 1},
				},
			},
			{
				Tool: "bun",
				Installations: []inventory.Installation{
					{Tool: "bun", Path: "/opt/homebrew/bin/bun", Version: "1.2.4", OnPath: 1},
				},
			},
		},
	}
	a.Projects = []projects.Project{
		{
			Dir: home + "/work/web",
			NpmRegistries: []inventory.NpmRegistry{
				{Scope: "@internal", URL: "https://pkg.internal.test/", HasAuth: true, File: home + "/work/web/.npmrc"},
			},
		},
	}
	a.Sizes = &inventory.Sizes{
		Taken: time.Unix(1_000_000, 0),
		Caches: []inventory.Cache{
			{ID: "npm", Path: home + "/.npm"},
			{ID: "corepack", Path: home + "/.cache/node/corepack"},
		},
		Paths: map[string]inventory.Usage{
			home + "/.npm":                 {Bytes: 420_000_000},
			home + "/.cache/node/corepack": {Bytes: 48_000_000},
		},
	}

	a.router.Push("/tools/jspm")
	tt := ui.NewTester(a.View, 1280, 820)
	tt.Advance(time.Second)

	// Managers tab: Corepack switch + Bun shortcut card.
	hasTexts(t, tt, "Registries & caches", "Corepack", "Corepack shims", "Bun", "1.2.4")

	// Switch Corepack toggle -> opens confirmed plan dialog.
	if err := tt.Click("Enable Corepack"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	hasTexts(t, tt, "corepack enable")
	// Close dialog.
	if err := tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)

	// Switch to Registries & caches tab (index 2).
	a.jspmTab = 2
	tt.Frame()
	hasTexts(t, tt,
		"Registries & scopes",
		"default registry",
		"global · https://registry.npmjs.org/",
		"@acme",
		"@internal",
		"auth configured",
		"Caches",
		"npm",
		"420 MB",
		"Corepack",
		"48 MB",
	)

	// Narrow + Russian locale check.
	i18n.SetLocaleFunc(func() string { return "ru" })
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	ttRu := ui.NewTester(a.View, 1000, 680)
	ttRu.Advance(time.Second)
	hasTexts(t, ttRu, "Реестры и скоупы", "есть авторизация", "Кэши")
}

// TestStage6EditorsNewEditorsConfigAndStaleCLI verifies Stage 6.3 Editors:
// Zed, Neovim, Sublime Text with clickable config links, stale CLI symlink
// warning + Update CLI… plan, and Install CLI… action.
func TestStage6EditorsNewEditorsConfigAndStaleCLI(t *testing.T) {
	tmpHome := t.TempDir()
	zedCLI := filepath.Join(tmpHome, "Zed.app", "Contents", "MacOS", "cli")
	if err := os.MkdirAll(filepath.Dir(zedCLI), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(zedCLI, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	staleDir := filepath.Join(tmpHome, ".local", "bin")
	if err := os.MkdirAll(staleDir, 0o755); err != nil {
		t.Fatal(err)
	}
	staleLink := filepath.Join(staleDir, "zed")
	if runtime.GOOS != "windows" {
		if err := os.Symlink("/nonexistent/OldZed.app/Contents/MacOS/cli", staleLink); err != nil {
			t.Fatal(err)
		}
	}

	sh := &fakeShell{}
	a := NewApp()
	a.Home = tmpHome
	a.Shell = sh
	a.BuildPlan = func(build func(sysenv.Env, ops.Terminal) (ops.Plan, error), done func(ops.Plan, error)) {
		env := sysenv.Env{"HOME=" + tmpHome, "SHELL=/bin/zsh", "PATH=" + staleDir + ":/usr/bin"}
		done(build(env, nil))
	}

	zedCfg := filepath.Join(tmpHome, ".config", "zed", "settings.json")
	nvimCfg := filepath.Join(tmpHome, ".config", "nvim", "init.lua")
	sublCfg := filepath.Join(tmpHome, "Preferences.sublime-settings")
	a.Snapshot = &inventory.Snapshot{
		Taken: time.Unix(1_000_000, 0),
		Tools: []inventory.ToolState{{
			Tool: "editors",
			Editors: &inventory.EditorsState{
				Editors: []inventory.Editor{
					{
						ID: "zed", Name: "Zed", Version: "0.175.0",
						App:     filepath.Join(tmpHome, "Zed.app"),
						Command: "zed", CommandPath: staleLink, CommandSource: zedCLI,
						CommandStale: true, ConfigFile: zedCfg,
					},
					{
						ID: "nvim", Name: "Neovim", Version: "0.10.4",
						Command: "nvim", CommandPath: "/opt/homebrew/bin/nvim",
						ConfigFile: nvimCfg,
					},
					{
						ID: "sublime", Name: "Sublime Text", Version: "4189",
						App:     filepath.Join(tmpHome, "Sublime Text.app"),
						Command: "subl", ConfigFile: sublCfg,
					},
				},
			},
		}},
	}

	a.router.Push(editorsPage)
	tt := ui.NewTester(a.View, 1280, 820)
	tt.Advance(time.Second)

	hasTexts(t, tt,
		"Zed 0.175.0", "settings.json ↗",
		"Neovim 0.10.4", "init.lua ↗",
		"Sublime Text 4189", "Preferences.sublime-settings ↗",
		"stale CLI symlink",
		"Update CLI…",
	)
	if tt.HasText("Neovim 0.10.4 · app not found") {
		t.Error("Neovim must not show app not found")
	}

	// Clicking editor config link opens the config file.
	if err := tt.Click("Open settings.json"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(sh.opened) != 1 || sh.opened[0] != zedCfg {
		t.Fatalf("opened = %v, want [%s]", sh.opened, zedCfg)
	}

	if runtime.GOOS != "windows" {
		if err := tt.Click("Update CLI…"); err != nil {
			t.Fatal(err)
		}
		tt.Advance(time.Second)
		hasTexts(t, tt, "Update zed CLI link")
		if err := tt.Click("Cancel"); err != nil {
			t.Fatal(err)
		}
		tt.Advance(time.Second)
	}

	// Narrow + Russian locale.
	i18n.SetLocaleFunc(func() string { return "ru" })
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	ttRu := ui.NewTester(a.View, 1000, 680)
	ttRu.Advance(time.Second)
	hasTexts(t, ttRu, "устаревшая ссылка CLI", "Обновить CLI…")
}

// TestStage6MobileDevicesDiagnosticsAndClean verifies Stage 6.4 Mobile:
// 4-card KPI strip, Devices & simulators Start/Stop controls, on-demand
// Flutter doctor + Android licenses acceptance plan, and direct Clean… on caches.
func TestStage6MobileDevicesDiagnosticsAndClean(t *testing.T) {
	sdk := t.TempDir()
	sdkMgrName := "sdkmanager"
	if runtime.GOOS == "windows" {
		sdkMgrName = "sdkmanager.bat"
	}
	sdkMgr := filepath.Join(sdk, "cmdline-tools", "latest", "bin", sdkMgrName)
	if err := os.MkdirAll(filepath.Dir(sdkMgr), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(sdkMgr, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	derived := filepath.Join(t.TempDir(), "DerivedData")
	if err := os.MkdirAll(derived, 0o755); err != nil {
		t.Fatal(err)
	}
	sh := &fakeShell{}
	a := NewApp()
	a.Home = home
	a.Shell = sh
	a.BuildPlan = func(build func(sysenv.Env, ops.Terminal) (ops.Plan, error), done func(ops.Plan, error)) {
		done(build(sysenv.Env{"HOME=" + home}, nil))
	}

	var controlled []string
	a.ControlMobileDevice = func(kind, action, id, serial, sdkRoot string, done func(error)) {
		controlled = append(controlled, kind+":"+action+":"+id)
		done(nil)
	}
	a.RunFlutterDoctor = func(flutterBin string, done func(detect.FlutterDoctorResult)) {
		done(detect.FlutterDoctorResult{
			Issues: 1,
			Checks: []detect.FlutterDoctorCheck{
				{Status: "ok", Summary: "Flutter (Channel stable, 3.27.1)"},
				{Status: "warn", Summary: "Android toolchain - develop for Android devices"},
			},
			Output: "[✓] Flutter\n[!] Android toolchain\n",
		})
	}
	a.Snapshot = &inventory.Snapshot{
		Taken: time.Unix(1_000_000, 0),
		Tools: []inventory.ToolState{{
			Tool: "mobile",
			Mobile: &inventory.MobileState{
				Xcodes: []inventory.XcodeApp{{Path: "/Applications/Xcode.app", Version: "16.2", Selected: true}},
				Simulators: []inventory.SimDevice{
					{UDID: "SIM-16-PRO", Name: "iPhone 16 Pro", Runtime: "iOS 18.2", State: "shutdown"},
				},
				Android: &inventory.AndroidSDK{
					Root:             sdk,
					Var:              "ANDROID_HOME",
					Platforms:        []inventory.AndroidPart{{Name: "android-35", API: 35, Path: filepath.Join(sdk, "platforms", "android-35")}},
					AVDs:             []inventory.AndroidAVD{{ID: "Pixel_8_API_35", Name: "Pixel_8_API_35", API: 35, ABI: "arm64-v8a"}},
					LicensesAccepted: false,
				},
				Flutter: &inventory.Flutter{
					Tool:    "flutter",
					Path:    "/opt/homebrew/bin/flutter",
					Version: "3.27.1",
					Channel: "stable",
				},
			},
		}},
	}
	a.Sizes = &inventory.Sizes{
		Taken:  time.Unix(1_000_000, 0),
		Caches: []inventory.Cache{{ID: "xcode", Path: derived}},
		Paths:  map[string]inventory.Usage{derived: {Bytes: 2_400_000_000}},
	}

	a.router.Push(mobilePage)
	tt := ui.NewTester(a.View, 1280, 820)
	tt.Advance(time.Second)

	hasTexts(t, tt,
		"Devices", "2",
		"Devices & simulators",
		"iPhone 16 Pro", "iOS Simulator · iOS 18.2", "Stopped",
		"Pixel_8_API_35", "Android AVD · API 35 · arm64-v8a",
		"Start",
		"Diagnostics", "Flutter doctor", "Run doctor",
		"Android SDK licenses", "Not accepted", "Accept…",
		"Storage & cleanup", "Xcode DerivedData", "Clean…",
	)

	// Start simulator triggers 1-click reversible control.
	if err := tt.Click("Start"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(controlled) != 1 || controlled[0] != "ios-sim:start:SIM-16-PRO" {
		t.Fatalf("controlled = %v, want [ios-sim:start:SIM-16-PRO]", controlled)
	}

	// Run flutter doctor shows parsed checks and Show output toggle.
	if err := tt.Click("Run doctor"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	hasTexts(t, tt, "1 issue found", "Flutter (Channel stable, 3.27.1)", "Android toolchain - develop for Android devices", "Show output")

	// Accept Android SDK licenses proposes confirmed plan with third-party notice.
	if err := tt.Click("Accept…"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	hasTexts(t, tt, "Accept Android SDK licenses")
	if err := tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)

	// Direct Clean… on DerivedData proposes confirmed cleanup plan.
	if err := tt.Click("Clean…"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	hasTexts(t, tt, "Xcode DerivedData")
	if err := tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)

	// Narrow + Russian locale.
	i18n.SetLocaleFunc(func() string { return "ru" })
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	ttRu := ui.NewTester(a.View, 1000, 680)
	ttRu.Advance(time.Second)
	hasTexts(t, ttRu, "Устройства", "Диагностика", "Место и очистка")
}
