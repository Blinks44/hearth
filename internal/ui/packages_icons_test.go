package ui

import (
	"image"
	"image/color"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/pkgmgr"
	"github.com/Blinks44/hearth/locales"
)

func TestPackageBrand(t *testing.T) {
	cases := []struct {
		name string
		want string
	}{
		{"postgresql@17", "postgresql"},
		{"python@3.13", "python"},
		{"node@24", "nodedotjs"},
		{"oven-sh/tap/bun", "bun"},
		{"homebrew/cask/docker", "docker"},
		{"colima", "colima"},
		{"claude-code", "claude"},
		{"codex", "openai"},
		{"antigravity-cli", "antigravity"},
		{"gh", "github"},
		{"git", "git"},
		{"Git.Git", "git"},
		{"OpenJS.NodeJS", "nodedotjs"},
		{"helm", "helm"},
		{"terraform", "terraform"},
		{"opentofu", "opentofu"},
		{"awscli", "aws"},
		{"google-cloud-sdk", "googlecloud"},
		{"azure-cli", "azure"},
		{"Microsoft.AzureCLI", "azure"},
		{"MoonshotAI.KimiCodeCLI", "kimi"},
		{"xAI.GrokBuild", "grok"},
		{"nix", "nixos"},
		{"mise", "mise"},
		{"uv", "uv"},
		{"pnpm", "pnpm"},
		{"yarn", "yarn"},
		{"bat", "bat"},
		{"just", "just"},
		{"zig", "zig"},
		{"maven", "apachemaven"},
		{"gradle", "gradle"},
		{"cmake", "cplusplus"},
		{"brotli", ""},
		{"c-ares", ""},
		{"ca-certificates", ""},
		{"hyperkey", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := packageBrand(tc.name); got != tc.want {
				t.Errorf("packageBrand(%q) = %q, want %q", tc.name, got, tc.want)
			}
			if tc.want != "" {
				_ = mustIcon("brand/" + tc.want)
				_ = mustIcon("logo/" + tc.want)
			}
		})
	}
}

func TestPackageNativeIconLoaderAndDetailActions(t *testing.T) {
	a := NewApp()
	a.Home = home
	a.Shell = &fakeShell{}
	a.Snapshot = &inventory.Snapshot{Tools: []inventory.ToolState{{Tool: "packages", PackageManagers: []inventory.PackageManager{
		{
			ID: "brew", Name: "Homebrew", Path: "/opt/homebrew/bin/brew", UpdatesKnown: true, ReasonsKnown: true,
			Packages: []inventory.SystemPackage{
				{
					Name: "hyperkey", Version: "1.56", Available: "1.57", Kind: "cask",
					Path: "/opt/homebrew/Caskroom/hyperkey", Homepage: "https://hyperkey.app/",
					Artifacts: []string{"/Applications/Hyperkey.app"},
				},
				{Name: "brotli", Version: "1.2.1", Kind: "formula", Dependency: true},
			},
		},
	}}}}
	img := image.NewNRGBA(image.Rect(0, 0, 16, 16))
	img.SetNRGBA(0, 0, color.NRGBA{R: 229, G: 88, B: 43, A: 255})
	fakeBmp := ui.NewBitmap(img)

	loadCalls := 0
	a.LoadPackageIcons = func(reqs []PackageIconRequest, onBatch func(map[string]ui.ImageSource)) func() {
		loadCalls++
		out := make(map[string]ui.ImageSource, len(reqs))
		for _, r := range reqs {
			out[r.Key] = fakeBmp
		}
		onBatch(out)
		return func() {}
	}

	a.router.Push(packagesManagerPath("/opt/homebrew/bin/brew"))
	tt := ui.NewTester(a.View, 1280, 820)
	a.NotifyAll()
	tt.Advance(time.Second)

	wantKey := pkgmgr.PackageIconKey(a.Snapshot.Tools[0].PackageManagers[0], a.Snapshot.Tools[0].PackageManagers[0].Packages[0])
	if wantKey != "" {
		if loadCalls != 1 {
			t.Fatalf("LoadPackageIcons called %d times, want 1", loadCalls)
		}
		if a.pkgIcons[wantKey] != fakeBmp {
			t.Fatalf("pkgIcons[%q] not populated", wantKey)
		}
		// Subsequent frames must reuse the cache without re-triggering LoadPackageIcons.
		tt.Frame()
		tt.Advance(time.Second)
		if loadCalls != 1 {
			t.Fatalf("LoadPackageIcons re-triggered: %d calls, want 1", loadCalls)
		}
	}

	// Clicking the row opens the detail panel with actions ordered:
	// Upgrade < Copy < Folder < Website < Remove (icon button).
	a.pkg.detailKey = packageKey(a.Snapshot.Tools[0].PackageManagers[0].Packages[0])
	a.NotifyAll()
	tt.Frame()
	tt.Advance(time.Second)

	btnX := func(name string) float32 {
		t.Helper()
		rects := accessButtonsByName(tt, name)
		if len(rects) == 0 {
			t.Fatalf("missing button %q", name)
		}
		// Pick the topmost occurrence (header toolbar, above the metadata card).
		best := rects[0]
		for _, r := range rects[1:] {
			if r.Y < best.Y {
				best = r
			}
		}
		return best.X
	}
	upgradeX := btnX(locales.PkgDetailUpgrade("1.57"))
	copyX := btnX(locales.CopyPath())
	folderX := btnX(locales.PkgDetailOpenFolder())
	siteX := btnX(locales.PkgDetailHomepage())
	removeX := btnX(locales.RemoveEllipsis())
	if !(upgradeX < copyX && copyX < folderX && folderX < siteX && siteX < removeX) {
		t.Fatalf("detail action order upgrade=%v copy=%v folder=%v site=%v remove=%v, want strictly increasing",
			upgradeX, copyX, folderX, siteX, removeX)
	}

	// Clicking the red trash icon button in detail header proposes an uninstall plan.
	if err := tt.Click(locales.RemoveEllipsis()); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if a.op == nil || a.op.plan.Title == "" {
		t.Fatalf("expected uninstall plan proposal after clicking detail trash icon")
	}
}

func TestPackageSizeColumnAndPurgeToggleDialog(t *testing.T) {
	a := NewApp()
	a.Home = home
	a.Shell = &fakeShell{}
	a.Snapshot = &inventory.Snapshot{Tools: []inventory.ToolState{{Tool: "packages", PackageManagers: []inventory.PackageManager{
		{
			ID: "brew", Name: "Homebrew", Path: "/opt/homebrew/bin/brew", UpdatesKnown: true, ReasonsKnown: true,
			Packages: []inventory.SystemPackage{
				{
					Name: "bruno", Version: "4.4.0", Kind: "cask",
					Path: "/opt/homebrew/Caskroom/bruno", Size: 566 << 20,
					Artifacts: []string{"/Applications/Bruno.app"},
					ZapPaths: []string{
						"~/Library/Application Support/bruno",
						"~/Library/Preferences/com.usebruno.app.plist",
					},
				},
				{Name: "brotli", Version: "1.2.1", Kind: "formula", Dependency: true, Size: 1 << 20},
			},
		},
	}}}}
	a.router.Push(packagesManagerPath("/opt/homebrew/bin/brew"))

	// Verify separate Size column header and left-to-right column order
	// at both standard (1280x820) and narrow (1000x680) window sizes.
	for _, dims := range [][2]int{{1280, 820}, {1000, 680}} {
		tt := ui.NewTester(a.View, float32(dims[0]), float32(dims[1]))
		a.NotifyAll()
		tt.Advance(time.Second)
		kindRect, ok := tt.Find(locales.PkgKind())
		if !ok {
			t.Fatalf("%dx%d: missing %q header", dims[0], dims[1], locales.PkgKind())
		}
		sizeRect, ok := tt.Find(locales.PkgSize())
		if !ok {
			t.Fatalf("%dx%d: missing %q header", dims[0], dims[1], locales.PkgSize())
		}
		usageRect, ok := tt.Find(locales.PkgUsage())
		if !ok {
			t.Fatalf("%dx%d: missing %q header", dims[0], dims[1], locales.PkgUsage())
		}
		if !(kindRect.X < usageRect.X && usageRect.X < sizeRect.X) {
			t.Fatalf("%dx%d: column order kind=%v usage=%v size=%v, want strictly increasing",
				dims[0], dims[1], kindRect.X, usageRect.X, sizeRect.X)
		}
	}

	// Open removal modal for bruno and toggle full removal (--zap).
	tt := ui.NewTester(a.View, 1280, 820)
	tt.Advance(time.Second)
	if err := tt.Click(locales.RemoveEllipsis()); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if a.op == nil || a.op.plan.Toggle == nil {
		t.Fatalf("expected uninstall dialog with purge toggle")
	}
	if _, ok := tt.Find(locales.PkgPurgePathsTitle()); ok {
		t.Fatalf("data paths section should be hidden while toggle is off")
	}

	if err := tt.Click(locales.PkgPurgeOption()); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if !a.op.plan.Toggle.Active {
		t.Fatalf("expected toggle to become active after click")
	}
	if _, ok := tt.Find(locales.PkgPurgePathsTitle()); !ok {
		t.Fatalf("expected %q section after enabling purge toggle", locales.PkgPurgePathsTitle())
	}
	if _, ok := tt.Find(locales.PkgPurgeNoteTitle()); !ok {
		t.Fatalf("expected %q warning note after enabling purge toggle", locales.PkgPurgeNoteTitle())
	}
	gotCmd := a.op.plan.Steps[0].Argv
	if len(gotCmd) < 4 || gotCmd[3] != "--zap" {
		t.Fatalf("expected --zap in rebuilt command, got %v", gotCmd)
	}
}
