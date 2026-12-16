package ui

import (
	"cmp"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/pkgmgr"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/locales"
)

func TestPackagesDirectEntryAndLanding(t *testing.T) {
	a := NewApp()
	a.Home = home
	a.BuildPlan = func(build func(sysenv.Env, ops.Terminal) (ops.Plan, error), done func(ops.Plan, error)) {
		p, err := build(sysenv.Env{}, nil)
		done(p, err)
	}
	// Without detected managers, sidebar entry stays on /system/packages landing.
	a.Snapshot = &inventory.Snapshot{Tools: []inventory.ToolState{{Tool: "packages"}}}
	if got := a.entryPath(packagesPage); got != packagesPage {
		t.Fatalf("empty entryPath = %q, want %q", got, packagesPage)
	}

	// With Homebrew detected, sidebar entry jumps directly to Homebrew's drill-down.
	a.Snapshot.Tools[0].PackageManagers = []inventory.PackageManager{
		{
			ID: "brew", Name: "Homebrew", Path: "/opt/homebrew/bin/brew", Prefix: "/opt/homebrew",
			Version: "Homebrew 4.4.20", UpdatesKnown: true, ReasonsKnown: true,
			Packages: []inventory.SystemPackage{
				{Name: "jq", Version: "1.7.1", Available: "1.8.2", Kind: "formula"},
				{Name: "oniguruma", Version: "6.9.9", Kind: "formula", Dependency: true},
			},
		},
		{ID: "nix", Name: "Nix", Path: "/nix/bin/nix-env", Packages: []inventory.SystemPackage{{Name: "hello", Version: "2.12", Kind: "profile"}}},
	}
	want := packagesManagerPath("/opt/homebrew/bin/brew")
	if got := a.entryPath(packagesPage); got != want {
		t.Fatalf("entryPath = %q, want %q", got, want)
	}

	// Landing page shows detected managers, quick sections, attention, and Available tab.
	a.router.Push(packagesPage)
	tt := ui.NewTester(a.View, 1280, 820)
	a.NotifyAll()
	tt.Advance(time.Second)
	screenshot(t, tt, "packages-landing")
	hasTexts(t, tt, "Package managers", "Detected managers", "Homebrew", "Nix", "Manager sections", "Available", "Open Homebrew")
	if slices.Contains(tt.Texts(), locales.KubeClusterOpen()) {
		t.Fatalf("unexpected Open button on detected manager rows: %q", tt.Texts())
	}

	// Clicking Available tab displays platform catalog managers without Open buttons.
	if err := tt.Click("Available"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	hasTexts(t, tt, "Available package managers")
	if slices.Contains(tt.Texts(), locales.KubeClusterOpen()) {
		t.Fatalf("unexpected Open button on Available tab rows: %q", tt.Texts())
	}
	avail := pkgmgr.AvailableManagers()
	if len(avail) == 0 || !tt.HasText(avail[0].Name) {
		t.Fatalf("Available tab missing %+v: %q", avail, tt.Texts())
	}

	// Clicking "Open Homebrew" jumps into the drill-down view.
	if err := tt.Click("Open Homebrew"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if a.router.Location() != want {
		t.Fatalf("Open Homebrew navigated to %q, want %q", a.router.Location(), want)
	}
	// Clicking back returns to /system/packages.
	if err := tt.Click("Back to Package Managers"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if a.router.Path() != packagesPage {
		t.Fatalf("back navigated to %q, want %q", a.router.Path(), packagesPage)
	}

	// Clicking a detected manager row opens its drill-down page directly.
	if err := tt.Click(locales.PkgTabManagers()); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if err := tt.Click("Nix"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if got := a.router.Location(); got != packagesManagerPath("/nix/bin/nix-env") {
		t.Fatalf("clicking Nix row navigated to %q", got)
	}
}

func TestPackagesPage(t *testing.T) {
	a := NewApp()
	a.Home = home
	a.Snapshot = &inventory.Snapshot{Tools: []inventory.ToolState{{Tool: "packages", PackageManagers: []inventory.PackageManager{
		{
			ID: "brew", Name: "Homebrew", Path: "/opt/homebrew/bin/brew", Prefix: "/opt/homebrew",
			Version: "Homebrew 4.4.20", UpdatesKnown: true, ReasonsKnown: true,
			Taps:     []string{"custom/tools"},
			Settings: []string{"HOMEBREW_NO_AUTO_UPDATE=—"},
			Packages: []inventory.SystemPackage{
				{Name: "postgresql@17", Version: "17.2", Available: "17.3", Kind: "formula", Path: "/opt/homebrew/Cellar/postgresql@17/17.2"},
				{Name: "python@3.13", Version: "3.13.1", Available: "3.13.2", Kind: "formula", Path: "/opt/homebrew/Cellar/python@3.13/3.13.1"},
				{Name: "orbstack", Version: "1.9.5", Available: "1.9.6", Kind: "cask", Path: "/opt/homebrew/Caskroom/orbstack"},
				{Name: "node", Version: "23.6.0", Kind: "formula", Path: "/opt/homebrew/Cellar/node/23.6.0"},
			},
		},
		{ID: "nix", Name: "Nix", Path: "/nix/bin/nix-env", Packages: []inventory.SystemPackage{{Name: "hello", Version: "2.12", Kind: "profile"}}},
		{ID: "winget", Name: "WinGet", Path: "/winget", Unlisted: true, Packages: []inventory.SystemPackage{{Name: "Example.CLI", Version: "2.0", Kind: "portable"}}},
	}}}}
	a.router.Push(packagesManagerPath("/opt/homebrew/bin/brew"))
	tt := ui.NewTester(a.View, 1280, 820)
	a.NotifyAll()
	tt.Advance(time.Second)
	screenshot(t, tt, "packages")
	hasTexts(t, tt, "postgresql@17", "orbstack", "node")
	if tt.HasText("Managed by Hearth") {
		t.Fatalf("unexpected Managed by Hearth badge in Homebrew header: %q", tt.Texts())
	}

	// Overview view shows taps and settings.
	a.pkg.view = pkgViewOverview
	a.NotifyAll()
	tt.Frame()
	tt.Advance(time.Second)
	hasTexts(t, tt, "custom/tools", "HOMEBREW_NO_AUTO_UPDATE=—", "Taps")

	// Updates view filters to packages with updates only.
	a.pkg.view = pkgViewUpdates
	a.NotifyAll()
	tt.Frame()
	tt.Advance(time.Second)
	if tt.HasText("node") || !tt.HasText("python@3.13") {
		t.Fatal(tt.Texts())
	}

	// Switching to Nix shows read-only badge and unknown-updates note.
	a.router.Replace(packagesManagerPath("/nix/bin/nix-env"))
	a.pkg.view = pkgViewPackages
	a.NotifyAll()
	tt.Frame()
	tt.Advance(time.Second)
	hasTexts(t, tt, "hello", "read only", "Online Nix update data is not available yet. Flake versions are evaluated without building packages or changing profiles; configured channels are queried as they are.")

	// Switching to WinGet shows local-only note.
	a.router.Replace(packagesManagerPath("/winget"))
	a.NotifyAll()
	tt.Frame()
	tt.Advance(time.Second)
	hasTexts(t, tt, "Example.CLI", "Only locally registered portable packages are shown until an online WinGet query succeeds. Sources may require agreements you must accept outside Hearth.")
	screenshot(t, tt, "packages-winget")

	// Clearing managers leaves no stale packages shown.
	a.Snapshot.Tools[0].PackageManagers = nil
	a.NotifyAll()
	tt.Frame()
	tt.Advance(time.Second)
	if tt.HasText("hello") || tt.HasText("Example.CLI") {
		t.Fatal(tt.Texts())
	}
}

func TestPackagesOnlineOverlay(t *testing.T) {
	a := NewApp()
	local := inventory.PackageManager{ID: "winget", Name: "WinGet", Path: "/winget", Unlisted: true}
	a.Snapshot = &inventory.Snapshot{Tools: []inventory.ToolState{{Tool: "packages", PackageManagers: []inventory.PackageManager{local}}}}
	a.PackageUpdates = map[string]inventory.PackageManager{"/winget": {ID: "winget", Name: "WinGet", Path: "/winget", UpdatesKnown: true, UpdatesFetched: time.Date(2026, 11, 5, 12, 0, 0, 0, time.UTC), Packages: []inventory.SystemPackage{{Name: "Example.CLI", Version: "1.0", Available: "2.0"}}}}
	a.router.Push(packagesManagerPath("/winget"))
	tt := ui.NewTester(a.View, 1280, 820)
	a.NotifyAll()
	tt.Advance(time.Second)
	if !tt.HasText("Example.CLI") || !tt.HasText("available 2.0") {
		t.Fatal(tt.Texts())
	}
	screenshot(t, tt, "packages-online")
	// A new local scan must not continue showing a result for its predecessor.
	a.PackageUpdates = nil
	a.PackageChecks = map[string]bool{"/winget": true}
	a.NotifyAll()
	tt.Frame()
	tt.Advance(time.Second)
	if tt.HasText("Example.CLI") || !tt.HasText("Checking…") {
		t.Fatal(tt.Texts())
	}
}

func TestPackagesPartialSources(t *testing.T) {
	a := NewApp()
	m := inventory.PackageManager{ID: "winget", Name: "WinGet", Path: "/winget", Unlisted: true}
	a.Snapshot = &inventory.Snapshot{Tools: []inventory.ToolState{{Tool: "packages", PackageManagers: []inventory.PackageManager{m}}}}
	m.UpdatesFetched = time.Date(2026, 11, 5, 12, 0, 0, 0, time.UTC)
	m.UpdateError = "some package sources could not be queried"
	m.Packages = []inventory.SystemPackage{{Name: "Microsoft.OneDrive", Version: "22.1", Available: "26.1"}, {Name: "Microsoft.Teams", Version: "26.1"}}
	a.PackageUpdates = map[string]inventory.PackageManager{"/winget": m}
	a.pkg.view = pkgViewOverview
	a.router.Push(packagesManagerPath("/winget"))
	tt := ui.NewTester(a.View, 1280, 820)
	a.NotifyAll()
	tt.Advance(time.Second)
	for _, s := range []string{"≥ 2", "≥ 1", "not all sources responded"} {
		if !tt.HasText(s) {
			t.Errorf("no %q: %q", s, tt.Texts())
		}
	}
	if tt.HasText("Only locally registered portable packages are shown until an online WinGet query succeeds. Sources may require agreements you must accept outside Hearth.") {
		t.Error("local-only note after an online query")
	}
	if tt.HasText("Available updates have not been checked for this manager.") {
		t.Error("updates of the sources that answered count as unchecked")
	}
}

func TestPackageNameTooltip(t *testing.T) {
	long := "docker-hub.example.org/digital/platform/redis-with-modules"
	a := NewApp()
	a.Home = home
	a.Snapshot = &inventory.Snapshot{Tools: []inventory.ToolState{{Tool: "packages", PackageManagers: []inventory.PackageManager{
		{ID: "brew", Name: "Homebrew", Path: "/opt/homebrew/bin/brew", Packages: []inventory.SystemPackage{{Name: long, Version: "1.0", Kind: "formula"}}},
	}}}}
	a.router.Push(packagesManagerPath("/opt/homebrew/bin/brew"))
	tt := ui.NewTester(a.View, 1000, 680)
	a.NotifyAll()
	tt.Advance(time.Second)
	verAt, ok := tt.Find("1.0")
	if !ok {
		t.Fatalf("no version label: %q", tt.Texts())
	}
	before := countText(tt, long)
	if before < 1 {
		t.Fatalf("%d copies of the name before resting on it", before)
	}
	// tt.Find(long) returns the outer row ButtonBase (whose Label is pkg.Name)
	// rather than the clipped name text sitting above the version line. Hovering
	// directly above the version line lands on the name text regardless of OS
	// font line-height differences.
	tt.MoveTo(ui.Point{X: verAt.X + 40, Y: verAt.Y - 8})
	tt.Advance(time.Second)
	if n := countText(tt, long); n != before+1 {
		t.Errorf("%d copies of the name after resting on it, want %d (cell plus tooltip)", n, before+1)
	}
}

func TestPackageShortNameNoTooltip(t *testing.T) {
	const short = "jq"
	a := NewApp()
	a.Home = home
	a.Snapshot = &inventory.Snapshot{Tools: []inventory.ToolState{{Tool: "packages", PackageManagers: []inventory.PackageManager{
		{ID: "brew", Name: "Homebrew", Path: "/opt/homebrew/bin/brew", Packages: []inventory.SystemPackage{{Name: short, Version: "1.7", Kind: "formula"}}},
	}}}}
	a.router.Push(packagesManagerPath("/opt/homebrew/bin/brew"))
	tt := ui.NewTester(a.View, 1000, 680)
	a.NotifyAll()
	tt.Advance(time.Second)
	verAt, ok := tt.Find("1.7")
	if !ok {
		t.Fatalf("no version label: %q", tt.Texts())
	}
	before := countText(tt, short)
	tt.MoveTo(ui.Point{X: verAt.X + 8, Y: verAt.Y - 8})
	tt.Advance(time.Second)
	if n := countText(tt, short); n != before {
		t.Errorf("%d copies of short name %q after resting on it, want %d (no redundant tooltip)", n, short, before)
	}
}

func countText(tt *ui.Tester, s string) int {
	n := 0
	for _, text := range tt.Texts() {
		if text == s {
			n++
		}
	}
	return n
}

func TestPackageReasonsAndDependenciesAutoremove(t *testing.T) {
	a := NewApp()
	a.Home = home
	a.Snapshot = &inventory.Snapshot{Tools: []inventory.ToolState{{Tool: "packages", PackageManagers: []inventory.PackageManager{
		{ID: "brew", Name: "Homebrew", Path: "/opt/homebrew/bin/brew", ReasonsKnown: true, Packages: []inventory.SystemPackage{
			{Name: "node", Version: "24.0.0", Kind: "formula", Dependencies: []string{"icu4c"}},
			{Name: "icu4c", Version: "76.1", Kind: "formula", Dependency: true},
			{Name: "oniguruma", Version: "6.9.9", Kind: "formula", Dependency: true},
		}},
	}}}}
	a.router.Push(packagesManagerPath("/opt/homebrew/bin/brew"))
	tt := ui.NewTester(a.View, 1280, 820)
	a.NotifyAll()
	tt.Advance(time.Second)
	hasTexts(t, tt, "Installed by you", "installed by you", "needed by node", "dependency · no longer needed")

	// Switch to Dependencies kind chip.
	if err := tt.Click("Dependencies"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if slices.Contains(tt.Texts(), "node") || !tt.HasText("icu4c") || !tt.HasText("oniguruma") {
		t.Errorf("dependencies view: %q", tt.Texts())
	}

	// Switch to Unused sub-tab: only oniguruma remains.
	if err := tt.Click("Unused"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if tt.HasText("icu4c") || !tt.HasText("oniguruma") {
		t.Fatalf("unused filter failed: %q", tt.Texts())
	}

	// Clicking Autoremove… opens brew autoremove plan.
	if err := tt.Click("Autoremove…"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if a.op == nil || !slices.Equal(a.op.plan.Steps[0].Argv, []string{"/opt/homebrew/bin/brew", "autoremove"}) {
		t.Fatalf("autoremove plan = %+v", a.op)
	}
}

func TestPackageDependentNamesTruncation(t *testing.T) {
	a := NewApp()
	a.Home = home
	a.Snapshot = &inventory.Snapshot{Tools: []inventory.ToolState{{Tool: "packages", PackageManagers: []inventory.PackageManager{
		{ID: "brew", Name: "Homebrew", Path: "/opt/homebrew/bin/brew", ReasonsKnown: true, Packages: []inventory.SystemPackage{
			{Name: "app-b", Kind: "formula", Dependencies: []string{"libx"}},
			{Name: "app-a", Kind: "formula", Dependencies: []string{"libx"}},
			{Name: "app-c", Kind: "formula", Dependencies: []string{"libx"}},
			{Name: "dep-d", Kind: "formula", Dependency: true, Dependencies: []string{"libx"}},
			{Name: "libx", Kind: "formula", Dependency: true},
		}},
	}}}}
	a.router.Push(packagesManagerPath("/opt/homebrew/bin/brew"))
	tt := ui.NewTester(a.View, 1280, 820)
	a.NotifyAll()
	tt.Advance(time.Second)
	hasTexts(t, tt, "needed by app-a, app-b, app-c (+1)")
}

func TestPackageSizes(t *testing.T) {
	a := NewApp()
	a.Home = home
	a.Snapshot = &inventory.Snapshot{Tools: []inventory.ToolState{{Tool: "packages", PackageManagers: []inventory.PackageManager{
		{ID: "brew", Name: "Homebrew", Path: "/opt/homebrew/bin/brew", ReasonsKnown: true, Packages: []inventory.SystemPackage{
			{Name: "node", Kind: "formula", Path: "/brew/node"},
			{Name: "orbstack", Kind: "cask", Path: "/brew/orbstack", Artifacts: []string{"/Applications/OrbStack.app"}},
			{Name: "icu4c", Kind: "formula", Dependency: true, Path: "/brew/icu4c"},
			{Name: "zlib", Kind: "formula", Dependency: true, Path: "/brew/zlib"},
		}},
	}}}}
	a.Sizes = &inventory.Sizes{Paths: map[string]inventory.Usage{
		"/brew/node":                 {Bytes: 74_000_000},
		"/brew/orbstack":             {Bytes: 2_000_000},
		"/Applications/OrbStack.app": {Bytes: 1_410_000_000},
		"/brew/icu4c":                {Bytes: 900, Partial: true},
	}}
	a.router.Push(packagesManagerPath("/opt/homebrew/bin/brew"))
	tt := ui.NewTester(a.View, 1280, 820)
	a.NotifyAll()
	tt.Advance(time.Second)
	screenshot(t, tt, "packages-sizes")
	hasTexts(t, tt, "Size", "Who installed it and who needs it", "74 MB", "1.4 GB",
		"≥ 1 KB", "—", "installed by you", "dependency · no longer needed")
	if tt.HasText("/brew/node") {
		t.Error("the path shows next to who installed it")
	}
	a.packageSort = sortBySize
	a.NotifyAll()
	tt.Frame()
	tt.Advance(time.Second)
	var order []string
	for _, text := range tt.Texts() {
		if text == "node" || text == "orbstack" || text == "icu4c" || text == "zlib" {
			order = append(order, text)
		}
	}
	order = slices.Compact(order)
	if want := []string{"orbstack", "node", "icu4c", "zlib"}; !slices.Equal(order, want) {
		t.Errorf("by size: %q, want %q", order, want)
	}
}

func TestPackageOperationsAndBulkBar(t *testing.T) {
	a := NewApp()
	a.Home = home
	a.Snapshot = &inventory.Snapshot{Tools: []inventory.ToolState{{Tool: "packages", PackageManagers: []inventory.PackageManager{
		{ID: "brew", Name: "Homebrew", Path: "/opt/homebrew/bin/brew", UpdatesKnown: true, ReasonsKnown: true, Packages: []inventory.SystemPackage{
			{Name: "jq", Version: "1.7.1", Available: "1.8.2", Kind: "formula"},
			{Name: "oniguruma", Version: "6.9.9", Kind: "formula", Dependency: true},
			{Name: "gh", Version: "2.60.0", Available: "2.63.0", Kind: "formula", Dependencies: []string{"oniguruma"}},
		}},
		{ID: "pacman", Name: "Pacman", Path: "/usr/bin/pacman", UpdatesKnown: true, Packages: []inventory.SystemPackage{
			{Name: "git", Version: "2.47.0", Available: "2.47.1", Kind: "package"},
		}},
	}}}}
	a.router.Push(packagesManagerPath("/opt/homebrew/bin/brew"))
	tt := ui.NewTester(a.View, 1280, 820)
	a.NotifyAll()
	tt.Advance(time.Second)
	screenshot(t, tt, "packages-actions")

	// A dependency has no menu: other packages may need it.
	brew := a.Snapshot.Tools[0].PackageManagers[0]
	if a.packageCan(brew, brew.Packages[1]) {
		t.Error("a dependency offers its removal")
	}
	if err := tt.Click("Update to 1.8.2"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if a.op == nil || !slices.Equal(a.op.plan.Steps[0].Argv, []string{"/opt/homebrew/bin/brew", "upgrade", "--formula", "jq"}) {
		t.Fatalf("plan %+v", a.op)
	}
	if err := tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if err := tt.Click(locales.RemoveEllipsis()); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if a.op == nil || !slices.Equal(a.op.plan.Steps[0].Argv, []string{"/opt/homebrew/bin/brew", "uninstall", "--formula", "jq"}) {
		t.Fatalf("remove plan %+v", a.op)
	}
	if err := tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)

	// Switch to Updates view and select all -> floating bulk bar appears.
	a.pkg.view = pkgViewUpdates
	a.NotifyAll()
	tt.Frame()
	tt.Advance(time.Second)
	if tt.HasText("oniguruma") {
		t.Fatalf("Updates view should not show up-to-date packages: %q", tt.Texts())
	}
	if err := tt.Click("Select all"); err != nil {
		t.Fatalf("click Select all: %v", err)
	}
	tt.Advance(time.Second)
	hasTexts(t, tt, "2 packages selected", "Upgrade · 2", "Remove · 2")
	if err := tt.Click("Upgrade · 2"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if a.op == nil || !slices.Equal(a.op.plan.Steps[0].Argv, []string{"/opt/homebrew/bin/brew", "upgrade", "--formula", "jq", "gh"}) {
		t.Fatalf("bulk upgrade plan = %+v", a.op)
	}
	// Cancelling preserves selection.
	if err := tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if len(a.packageChosen) != 2 {
		t.Fatalf("cancelling proposal cleared packageChosen: %+v", a.packageChosen)
	}
	// Bulk remove proposes uninstall for both packages.
	if err := tt.Click("Remove · 2"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if a.op == nil || !slices.Equal(a.op.plan.Steps[0].Argv, []string{"/opt/homebrew/bin/brew", "uninstall", "--formula", "jq", "gh"}) {
		t.Fatalf("bulk remove plan = %+v", a.op)
	}
	a.op = nil
	a.packageChosen = nil

	// Pacman updates the whole system only.
	a.router.Replace(packagesManagerPath("/usr/bin/pacman"))
	a.pkg.view = pkgViewUpdates
	a.NotifyAll()
	tt.Frame()
	tt.Advance(time.Second)
	if err := tt.Click("Update the whole system…"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if a.op == nil || !slices.Equal(a.op.plan.Steps[0].Argv, []string{"/usr/bin/pacman", "-Syu", "--noconfirm"}) {
		t.Fatalf("pacman plan = %+v", a.op)
	}
}

func TestPackageDetailSplitView(t *testing.T) {
	a := NewApp()
	a.Home = home
	a.Shell = &fakeShell{}
	a.Snapshot = &inventory.Snapshot{Tools: []inventory.ToolState{
		{Tool: "packages", PackageManagers: []inventory.PackageManager{
			{
				ID: "brew", Name: "Homebrew", Path: "/opt/homebrew/bin/brew", UpdatesKnown: true, ReasonsKnown: true,
				Packages: []inventory.SystemPackage{
					{
						Name: "gh", Version: "2.60.0", Available: "2.63.0", Kind: "formula",
						Path: "/opt/homebrew/Cellar/gh/2.60.0", Description: "GitHub command-line tool",
						Homepage: "https://cli.github.com/", License: "MIT", Tap: "homebrew/core",
						Dependencies: []string{"oniguruma"},
						Artifacts:    []string{"/opt/homebrew/bin/gh"},
					},
					{Name: "oniguruma", Version: "6.9.9", Kind: "formula", Dependency: true},
				},
			},
		}},
		{Tool: "gh", Installations: []inventory.Installation{
			{RealPath: "/opt/homebrew/Cellar/gh/2.60.0/bin/gh", Source: inventory.Source{Manager: "brew"}},
		}},
	}}
	a.router.Push(packagesManagerPath("/opt/homebrew/bin/brew"))
	tt := ui.NewTester(a.View, 1280, 820)
	a.NotifyAll()
	tt.Advance(time.Second)

	// Clicking anywhere on a package row (e.g. its usage column) opens the split-view inspector.
	if err := tt.Click("installed by you"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if want := packageKey(a.Snapshot.Tools[0].PackageManagers[0].Packages[0]); a.pkg.detailKey != want {
		t.Fatalf("detailKey = %q after clicking row usage cell, want %q", a.pkg.detailKey, want)
	}
	screenshot(t, tt, "packages-detail")
	hasTexts(t, tt, "GitHub command-line tool", "homebrew/core", "MIT", "Upgrade to 2.63.0…", "Open folder", "Website", "INSTALLED APPS", "/opt/homebrew/bin/gh", "USED BY HEARTH TOOLS")

	// Switch to Dependencies tab inside detail panel and jump to oniguruma.
	a.pkg.detailTab = 1
	a.NotifyAll()
	tt.Frame()
	tt.Advance(time.Second)
	hasTexts(t, tt, "oniguruma")
	a.pkg.detailKey = packageKey(a.Snapshot.Tools[0].PackageManagers[0].Packages[1])
	a.pkg.detailTab = 2
	a.NotifyAll()
	tt.Frame()
	tt.Advance(time.Second)
	hasTexts(t, tt, "gh")

	// Close button clears detailKey.
	if err := tt.Click("Close details"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if a.pkg.detailKey != "" {
		t.Fatalf("detailKey = %q after close, want empty", a.pkg.detailKey)
	}
}

func TestPackageInstallSearchView(t *testing.T) {
	a := NewApp()
	a.Home = home
	var searched []string
	var inspected []string
	a.SearchPackages = func(m inventory.PackageManager, query, kind string, done func([]pkgmgr.SearchResult, error)) func() {
		searched = append(searched, m.ID+":"+query+":"+kind)
		if query == "fail" {
			done(nil, errors.New("network unreachable"))
			return func() {}
		}
		done([]pkgmgr.SearchResult{
			{Name: "ripgrep", Version: "14.1.1", Kind: "formula", Description: "Fast recursive grep"},
			{Name: "jq", Version: "1.8.2", Kind: "formula", Description: "JSON processor"},
		}, nil)
		return func() {}
	}
	a.InspectPackage = func(m inventory.PackageManager, target pkgmgr.SearchResult, done func(pkgmgr.PackageInfo, error)) func() {
		inspected = append(inspected, m.ID+":"+target.Name+":"+target.Kind)
		done(pkgmgr.PackageInfo{
			Name:        target.Name,
			Kind:        target.Kind,
			Version:     "16.0.0",
			Description: "Search tool like grep and The Silver Searcher",
			Homepage:    "https://github.com/BurntSushi/ripgrep",
			License:     "Unlicense",
			Origin:      "homebrew/core",
			DependsOn:   []string{"pcre2"},
			BuildDeps:   []string{"rust"},
			Conflicts:   []string{"rg-alt"},
			Caveats:     "Shell completions installed automatically.",
		}, nil)
		return func() {}
	}
	a.Snapshot = &inventory.Snapshot{Tools: []inventory.ToolState{{Tool: "packages", PackageManagers: []inventory.PackageManager{
		{
			ID: "brew", Name: "Homebrew", Path: "/opt/homebrew/bin/brew", UpdatesKnown: true,
			Packages: []inventory.SystemPackage{{Name: "jq", Version: "1.7.1", Kind: "formula", Description: "Lightweight CLI JSON processor"}},
		},
		{ID: "nix", Name: "Nix", Path: "/nix/bin/nix-env"},
	}}}}
	a.pkg.view = pkgViewInstall
	a.router.Push(packagesManagerPath("/opt/homebrew/bin/brew"))
	tt := ui.NewTester(a.View, 1280, 820)
	a.NotifyAll()
	tt.Advance(time.Second)

	// Must never query before explicit Search action.
	a.pkg.searchQuery = "ripgrep"
	a.NotifyAll()
	tt.Frame()
	if len(searched) != 0 {
		t.Fatalf("searched while typing: %v", searched)
	}
	if err := tt.Click("Search"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if len(searched) != 1 || searched[0] != "brew:ripgrep:" {
		t.Fatalf("searched = %v, want [brew:ripgrep:]", searched)
	}
	if len(inspected) != 0 {
		t.Fatalf("must not inspect before row click, got %v", inspected)
	}
	hasTexts(t, tt, "ripgrep", "Fast recursive grep", "installed", "Install…")

	// Row download icon button stays compact (26x26) and opens the install plan immediately.
	installBtn, ok := tt.Find("Install…")
	if !ok {
		t.Fatal("missing compact Install icon button")
	}
	if installBtn.W > 30 || installBtn.H > 30 {
		t.Fatalf("expected compact iconButton in search row, got %.0fx%.0f", installBtn.W, installBtn.H)
	}
	if err := tt.Click("Install…"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if a.op == nil || !slices.Equal(a.op.plan.Steps[0].Argv, []string{"/opt/homebrew/bin/brew", "install", "--formula", "ripgrep"}) {
		t.Fatalf("install plan from icon button = %+v", a.op)
	}
	a.op = nil
	a.NotifyAll()
	tt.Frame()

	// Clicking a not-installed row opens the split detail pane and fetches full metadata lazily.
	if err := tt.Click("Fast recursive grep"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if len(inspected) != 1 || inspected[0] != "brew:ripgrep:formula" {
		t.Fatalf("inspected = %v, want [brew:ripgrep:formula]", inspected)
	}
	hasTexts(t, tt,
		"Search tool like grep and The Silver Searcher",
		"Unlicense",
		"homebrew/core",
		"https://github.com/BurntSushi/ripgrep",
		"pcre2",
		"rust",
		"rg-alt",
		"Shell completions installed automatically.",
	)

	// Narrow window (1000x680) keeps the split pane readable.
	tt.Resize(1000, 680)
	tt.Frame()
	hasTexts(t, tt, "Unlicense", "pcre2")
	tt.Resize(1280, 820)
	tt.Frame()

	// Primary Install… button and adjacent Homepage icon action share identical height.
	detailInstallBtns := accessButtonsByName(tt, "Install…")
	siteBtns := accessButtonsByName(tt, locales.PkgDetailHomepage())
	if len(detailInstallBtns) != 1 || len(siteBtns) == 0 {
		t.Fatalf("expected detail Install and Homepage buttons, got install=%+v site=%+v", detailInstallBtns, siteBtns)
	}
	if detailInstallBtns[0].H != siteBtns[0].H {
		t.Fatalf("detail action bar height mismatch: Install=%.1f Homepage=%.1f", detailInstallBtns[0].H, siteBtns[0].H)
	}
	if err := tt.Click("Install…"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if a.op == nil || !slices.Equal(a.op.plan.Steps[0].Argv, []string{"/opt/homebrew/bin/brew", "install", "--formula", "ripgrep"}) {
		t.Fatalf("install plan from detail header = %+v", a.op)
	}
	a.op = nil
	a.NotifyAll()
	tt.Frame()

	// Clicking an already-installed row shows its local details inline without leaving Install tab.
	if err := tt.Click("jq"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if a.pkg.view != pkgViewInstall || a.pkg.searchDetailKey == "" {
		t.Fatalf("installed row click: view=%d searchDetailKey=%q", a.pkg.view, a.pkg.searchDetailKey)
	}
	hasTexts(t, tt, "Lightweight CLI JSON processor")

	// Re-selecting ripgrep reuses cached InspectPackage result without re-querying.
	if err := tt.Click("ripgrep"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if len(inspected) != 1 {
		t.Fatalf("expected cached info reuse, got inspected=%v", inspected)
	}

	// Closing detail pane restores full-width results table.
	if err := tt.Click(locales.PkgDetailClose()); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if a.pkg.searchDetailKey != "" {
		t.Fatalf("searchDetailKey = %q after close, want empty", a.pkg.searchDetailKey)
	}

	// Error response shows warning.
	a.pkg.searchQuery = "fail"
	a.NotifyAll()
	tt.Frame()
	if err := tt.Click("Search"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	hasTexts(t, tt, "network unreachable")

	// Read-only Nix shows unsupported note and clears previous search query.
	a.router.Replace(packagesManagerPath("/nix/bin/nix-env"))
	a.NotifyAll()
	tt.Frame()
	tt.Advance(time.Second)
	if a.pkg.searchQuery != "" {
		t.Fatalf("searchQuery = %q after switching manager, want empty", a.pkg.searchQuery)
	}
	hasTexts(t, tt, "Catalog search is not available for Nix.")
}

func TestKubeContextIconKindCluster(t *testing.T) {
	cases := []struct {
		ctx  inventory.KubeContext
		want string
	}{
		{inventory.KubeContext{Name: "limited", Cluster: "kind-s10"}, "lucide/container"},
		{inventory.KubeContext{Name: "colima", Cluster: "colima"}, "brand/colima"},
		{inventory.KubeContext{Name: "rancher-desktop", Cluster: "rancher-desktop"}, "brand/rancher"},
		{inventory.KubeContext{Name: "k3d-dev", Cluster: "k3d-dev"}, "brand/k3s"},
		{inventory.KubeContext{Name: "prod-eu", Cluster: "prod-eu"}, "brand/kubernetes"},
	}
	for _, tc := range cases {
		if got := kubeContextIcon(tc.ctx); got != tc.want {
			t.Errorf("kubeContextIcon(%+v) = %q, want %q", tc.ctx, got, tc.want)
		}
	}
}

func TestPackagesShowMoreAndRefresh(t *testing.T) {
	total := 2*maxPackageRows + 10
	pkgs := make([]inventory.SystemPackage, total)
	for i := range pkgs {
		pkgs[i] = inventory.SystemPackage{
			Name:    "pkg-" + string(rune('a'+i/100)) + "-" + time.Duration(i).String(),
			Version: "1.0.0",
			Kind:    "formula",
		}
		if i == 0 {
			pkgs[i].Available = "1.1.0"
		}
	}
	a := NewApp()
	a.Home = home
	a.Snapshot = &inventory.Snapshot{Tools: []inventory.ToolState{{Tool: "packages", PackageManagers: []inventory.PackageManager{
		{ID: "brew", Name: "Homebrew", Path: "/opt/homebrew/bin/brew", Version: "4.4.20", UpdatesKnown: true, Packages: pkgs},
		{ID: "pacman", Name: "pacman", Path: "/usr/bin/pacman", Version: "7.0", Packages: pkgs[:2]},
	}}}}
	a.router.Push(packagesManagerPath("/opt/homebrew/bin/brew"))
	tt := ui.NewTester(a.View, 1280, 820)
	a.NotifyAll()
	tt.Advance(time.Second)

	// Refresh index button is shown for brew and proposes brew update.
	if !tt.HasText("Refresh index…") {
		t.Fatalf("missing Refresh index button: %q", tt.Texts())
	}
	if err := tt.Click("Refresh index…"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if a.op == nil || !slices.Equal(a.op.plan.Steps[0].Argv, []string{"/opt/homebrew/bin/brew", "update"}) {
		t.Fatalf("refresh plan = %+v", a.op)
	}
	a.op.open = false
	a.NotifyAll()
	tt.Frame()

	// Initially shows maxPackageRows of total packages with "Show <maxPackageRows> more".
	firstSummary := locales.PkgShownMore(maxPackageRows, total)
	firstMore := locales.PkgShowMore(maxPackageRows)
	if !tt.HasText(firstSummary) || !tt.HasText(firstMore) {
		t.Fatalf("initial pagination missing: %q", tt.Texts())
	}
	if a.packageLimit != maxPackageRows {
		t.Fatalf("packageLimit = %d, want %d", a.packageLimit, maxPackageRows)
	}
	scrollTo := func(label string) {
		t.Helper()
		b, ok := tt.Find(label)
		if !ok {
			t.Fatalf("cannot find %q", label)
		}
		tt.Scroll(ui.Point{X: 500, Y: 400}, 0, b.Y-400)
		tt.Frame()
	}
	scrollTo(firstMore)
	if err := tt.Click(firstMore); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	secondSummary := locales.PkgShownMore(2*maxPackageRows, total)
	lastMore := locales.PkgShowMore(10)
	if a.packageLimit != 2*maxPackageRows || !tt.HasText(secondSummary) || !tt.HasText(lastMore) {
		t.Fatalf("after first expand: limit=%d", a.packageLimit)
	}
	scrollTo(lastMore)
	if err := tt.Click(lastMore); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if tt.HasText(lastMore) || tt.HasText(secondSummary) {
		t.Fatal("pagination footer should disappear once all rows are shown")
	}

	// Filtering resets packageLimit back to maxPackageRows.
	a.packageFilter = "pkg-"
	a.NotifyAll()
	tt.Frame()
	if a.packageLimit != maxPackageRows {
		t.Fatalf("filter did not reset packageLimit: %d", a.packageLimit)
	}
	a.packageFilter = ""
	a.NotifyAll()
	tt.Frame()

	// Narrow window check (1000x680).
	narrow := ui.NewTester(a.View, 1000, 680)
	narrow.Advance(time.Second)
	if !narrow.HasText("Refresh index…") {
		t.Fatalf("Refresh index missing at 1000x680: %q", narrow.Texts())
	}
	screenshot(t, narrow, "packages-narrow")

	// Switching to pacman hides Refresh index (Arch forbids -Sy without -u).
	a.router.Replace(packagesManagerPath("/usr/bin/pacman"))
	a.NotifyAll()
	tt.Frame()
	tt.Advance(time.Second)
	if tt.HasText("Refresh index…") {
		t.Fatal("pacman should not show Refresh index button")
	}
}

func TestPackagesLandingCompactControls(t *testing.T) {
	i18n.SetLocaleFunc(func() string { return "ru" })
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })

	a := NewApp()
	a.Home = home
	a.Snapshot = &inventory.Snapshot{Tools: []inventory.ToolState{
		{Tool: "packages", PackageManagers: []inventory.PackageManager{
			{
				ID: "brew", Name: "Homebrew", Path: "/opt/homebrew/bin/brew", Prefix: "/opt/homebrew",
				Version: "Homebrew 4.4.20", UpdatesKnown: true, ReasonsKnown: true,
				Packages: []inventory.SystemPackage{
					{Name: "jq", Version: "1.7.1", Available: "1.8.2", Kind: "formula"},
				},
			},
		}},
		{Tool: "databases", Databases: &inventory.DatabaseState{
			Servers: []inventory.Database{{Kind: "PostgreSQL", Name: "PostgreSQL", Source: "brew", Status: "running", Service: "postgresql@17"}},
		}},
	}}
	a.router.Push(packagesPage)

	tt := ui.NewTester(a.View, 1000, 680)
	a.NotifyAll()
	tt.Advance(time.Second)

	var refreshIcon *ui.Rect
	for _, r := range accessButtonsByName(tt, locales.PkgRefresh()) {
		if r.Y > 80 {
			rect := r
			refreshIcon = &rect
			break
		}
	}
	if refreshIcon == nil {
		t.Fatalf("missing Maintenance %q icon button (all=%+v)", locales.PkgRefresh(), accessButtonsByName(tt, locales.PkgRefresh()))
	}
	if refreshIcon.W > 32 || refreshIcon.X+refreshIcon.W > 1000-20 {
		t.Fatalf("refresh icon button unexpected bounds: %+v", *refreshIcon)
	}
	cleanupRow, ok := tt.AccessByRole(ui.RoleButton, locales.PkgOpenCleanup())
	if !ok {
		t.Fatalf("missing %q nav row", locales.PkgOpenCleanup())
	}
	if cleanupRow.Bounds.W < 180 {
		t.Fatalf("expected full-width clickable nav row for cleanup, got %+v", cleanupRow.Bounds)
	}
	if cleanupRow.Bounds.Y+cleanupRow.Bounds.H > 680 {
		tt.Scroll(ui.Point{X: 500, Y: 400}, 0, cleanupRow.Bounds.Y-300)
		tt.Frame()
	}
	if err := tt.Click(locales.PkgOpenCleanup()); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if a.router.Path() != cleanupPage {
		t.Fatalf("clicking maintenance cleanup row navigated to %q, want %q", a.router.Path(), cleanupPage)
	}
}

func TestPackagesInstallWinGetKindAgnosticMatch(t *testing.T) {
	a := NewApp()
	a.Home = home
	a.Snapshot = &inventory.Snapshot{Tools: []inventory.ToolState{{
		Tool: "packages",
		PackageManagers: []inventory.PackageManager{{
			ID:   "winget",
			Name: "WinGet",
			Path: `C:\Users\dev\AppData\Local\Microsoft\WindowsApps\winget.exe`,
			Packages: []inventory.SystemPackage{
				{Name: "jqlang.jq", Version: "1.7.1", Kind: "portable"},
			},
		}},
	}}}
	a.SearchPackages = func(_ inventory.PackageManager, _ string, _ string, done func([]pkgmgr.SearchResult, error)) func() {
		done([]pkgmgr.SearchResult{
			{Name: "jqlang.jq", Version: "1.7.1", Kind: "package", Description: "jq", Origin: "winget"},
			{Name: "BurntSushi.rg", Version: "14.1.1", Kind: "package", Description: "ripgrep", Origin: "winget"},
		}, nil)
		return func() {}
	}
	a.pkg.view = pkgViewInstall
	a.router.Push(packagesManagerPath(`C:\Users\dev\AppData\Local\Microsoft\WindowsApps\winget.exe`))

	tt := ui.NewTester(a.View, 1280, 820)
	a.NotifyAll()
	tt.Advance(time.Second)
	a.pkg.searchQuery = "jq"
	a.NotifyAll()
	tt.Frame()
	if err := tt.Click(locales.PkgSearchButton()); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if !tt.HasText(locales.PkgSearchInstalled()) {
		t.Fatalf("expected installed chip for WinGet portable package, texts: %q", tt.Texts())
	}
	if err := tt.Click("jqlang.jq"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if a.pkg.view != pkgViewInstall || a.pkg.searchDetailKey == "" {
		t.Fatalf("clicking installed search row did not open inline package detail: view=%d searchDetailKey=%q", a.pkg.view, a.pkg.searchDetailKey)
	}
	hasTexts(t, tt, locales.PkgDetailOverview(), "1.7.1")
}

func TestPackagesSeparateFiltersAndBrewKindAutoSearch(t *testing.T) {
	a := NewApp()
	a.Home = home
	a.Snapshot = &inventory.Snapshot{Tools: []inventory.ToolState{{
		Tool: "packages",
		PackageManagers: []inventory.PackageManager{{
			ID: "brew", Name: "Homebrew", Path: "/opt/homebrew/bin/brew", UpdatesKnown: true, ReasonsKnown: true,
			Packages: []inventory.SystemPackage{
				{Name: "ripgrep", Version: "14.1.0", Available: "14.1.1", Kind: "formula"},
				{Name: "jq", Version: "1.7.0", Available: "1.8.0", Kind: "formula"},
				{Name: "oniguruma", Version: "6.9.9", Kind: "formula", Dependency: true},
			},
		}},
	}}}
	var searches []string
	a.SearchPackages = func(_ inventory.PackageManager, q, kind string, done func([]pkgmgr.SearchResult, error)) func() {
		searches = append(searches, q+":"+kind)
		done([]pkgmgr.SearchResult{{Name: "ripgrep", Kind: cmp.Or(kind, "formula")}}, nil)
		return func() {}
	}
	a.pkg.view = pkgViewPackages
	a.router.Push(packagesManagerPath("/opt/homebrew/bin/brew"))
	tt := ui.NewTester(a.View, 1280, 820)
	a.NotifyAll()
	tt.Advance(time.Second)

	// Filtering Packages does not carry over to Updates or Dependencies.
	a.packageFilter = "ripgrep"
	a.NotifyAll()
	tt.Frame()
	if tt.HasText("jq") {
		t.Fatalf("Packages filter failed to hide jq: %q", tt.Texts())
	}
	a.pkg.view = pkgViewUpdates
	a.NotifyAll()
	tt.Frame()
	hasTexts(t, tt, "ripgrep", "jq")
	a.pkg.updatesFilter = "jq"
	a.NotifyAll()
	tt.Frame()
	if tt.HasText("ripgrep") {
		t.Fatalf("Updates filter failed to hide ripgrep: %q", tt.Texts())
	}
	a.pkg.view = pkgViewDependencies
	a.NotifyAll()
	tt.Frame()
	hasTexts(t, tt, "oniguruma")

	// Switching Homebrew All / Formulae / Casks auto re-runs search when query is non-empty.
	a.pkg.view = pkgViewInstall
	a.pkg.searchQuery = "rip"
	a.NotifyAll()
	tt.Frame()
	if err := tt.Click(locales.PkgKindCasks()); err != nil {
		t.Fatalf("click Casks segment: %v", err)
	}
	tt.Frame()
	if !slices.Equal(searches, []string{"rip:cask"}) {
		t.Fatalf("searches after clicking Casks = %q, want [rip:cask]", searches)
	}
}

func TestPackagesManagerPopover(t *testing.T) {
	a := NewApp()
	a.Home = home
	a.Snapshot = &inventory.Snapshot{Tools: []inventory.ToolState{{
		Tool: "packages",
		PackageManagers: []inventory.PackageManager{
			{
				ID: "brew", Name: "Homebrew", Version: "4.4.18", Path: "/opt/homebrew/bin/brew", Prefix: "/opt/homebrew", UpdatesKnown: true,
				Packages: []inventory.SystemPackage{
					{Name: "ripgrep", Version: "14.1.0", Available: "14.1.1", Kind: "formula"},
				},
			},
			{
				ID: "nix", Name: "Nix", Version: "2.24.0", Path: "/nix/var/nix/profiles/default/bin/nix",
			},
		},
	}}}
	a.router.Push(packagesManagerPath("/opt/homebrew/bin/brew"))
	tt := ui.NewTester(a.View, 1280, 820)
	a.NotifyAll()
	tt.Advance(time.Second)

	a.pkg.managerOpen = true
	a.NotifyAll()
	tt.Frame()
	tt.Advance(250 * time.Millisecond)
	screenshot(t, tt, "packages-manager-popover")
	if !tt.HasText(locales.PkgPickNote()) {
		t.Fatalf("missing pick note: %q", tt.Texts())
	}
	if !tt.HasText("4.4.18") || tt.HasText("4.4.18 · /opt/homebrew") {
		t.Fatalf("expected concise version caption for unique manager: %q", tt.Texts())
	}
	allRect, ok := tt.Find(locales.PkgAllManagers())
	if !ok {
		t.Fatalf("missing All managers row: %q", tt.Texts())
	}
	if allRect.W > 280 {
		t.Fatalf("popover row width = %.1f, want compact <= 280", allRect.W)
	}

	// Switch to Nix via popover.
	if err := tt.Click("Nix"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if a.router.Location() != packagesManagerPath("/nix/var/nix/profiles/default/bin/nix") || a.pkg.managerOpen {
		t.Fatalf("after switching to Nix: location=%q open=%v", a.router.Location(), a.pkg.managerOpen)
	}

	// Navigate to All managers via footer row.
	a.pkg.managerOpen = true
	a.NotifyAll()
	tt.Frame()
	if err := tt.Click(locales.PkgAllManagers()); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if a.router.Path() != packagesPage || a.pkg.managerOpen {
		t.Fatalf("after All managers: path=%q open=%v", a.router.Path(), a.pkg.managerOpen)
	}
}

func TestPackagesManagerPopoverCaption(t *testing.T) {
	cases := []struct {
		name      string
		mgr       inventory.PackageManager
		duplicate bool
		want      string
	}{
		{
			name: "unique manager shows version only",
			mgr:  inventory.PackageManager{Name: "Homebrew", Version: "4.4.18", Path: "/opt/homebrew/bin/brew", Prefix: "/opt/homebrew"},
			want: "4.4.18",
		},
		{
			name:      "duplicate manager names show prefix to disambiguate",
			mgr:       inventory.PackageManager{Name: "Homebrew", Version: "4.4.18", Path: "/opt/homebrew/bin/brew", Prefix: "/opt/homebrew"},
			duplicate: true,
			want:      "/opt/homebrew",
		},
		{
			name: "manager without version falls back to tilde path",
			mgr:  inventory.PackageManager{Name: "Scoop", Path: home + "/scoop/shims/scoop"},
			want: "~/scoop/shims/scoop",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := packagesManagerPopoverCaption(tc.mgr, tc.duplicate, home); got != tc.want {
				t.Fatalf("packagesManagerPopoverCaption(%+v, %v) = %q, want %q", tc.mgr, tc.duplicate, got, tc.want)
			}
		})
	}
}
