package ui

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/cleanup"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/locales"
)

func sampleWSLSnapshot(status inventory.WSLStatus) *inventory.Snapshot {
	dns := true
	w := &inventory.WSLState{
		Path:           `C:\Windows\System32\wsl.exe`,
		Status:         status,
		Version:        "2.4.11.0",
		KernelVersion:  "5.15.167.4-1",
		DefaultVersion: 2,
		DefaultDistro:  "Ubuntu-24.04",
		ConfigPath:     `C:\Users\dev\.wslconfig`,
		ConfigExists:   true,
		ConfigRaw:      "[wsl2]\nmemory=8GB\nprocessors=4\nnetworkingMode=mirrored\ndnsTunneling=true\n\n[experimental]\nautoMemoryReclaim=gradual\n",
		Config: inventory.WSLConfig{
			Memory:            "8GB",
			Processors:        4,
			AutoMemoryReclaim: "gradual",
			NetworkingMode:    "mirrored",
			DNSTunneling:      &dns,
		},
		WindowsBuild: 26100,
	}
	if status == inventory.WSLReady {
		w.Distros = []inventory.WSLDistro{
			{
				Name:      "Ubuntu-24.04",
				State:     "Running",
				Version:   2,
				Default:   true,
				VHDXPath:  `C:\Users\dev\AppData\Local\Packages\Ubuntu\ext4.vhdx`,
				VHDXBytes: 18_400_000_000,
				Sparse:    false,
			},
			{
				Name:      "Debian",
				State:     "Stopped",
				Version:   2,
				VHDXPath:  `C:\Users\dev\AppData\Local\Packages\Debian\ext4.vhdx`,
				VHDXBytes: 4_100_000_000,
				Sparse:    true,
			},
			{
				Name:      "docker-desktop-data",
				State:     "Stopped",
				Version:   2,
				System:    true,
				VHDXPath:  `C:\Users\dev\AppData\Local\Docker\wsl\data\ext4.vhdx`,
				VHDXBytes: 24_000_000_000,
			},
		}
	}
	return &inventory.Snapshot{
		Taken: time.Unix(1_000_000, 0),
		Tools: []inventory.ToolState{{
			Tool: "docker",
			Docker: &inventory.DockerState{
				WSL: w,
			},
		}},
	}
}

func TestDockerWSLReadyAndConfigDialog(t *testing.T) {
	a := NewApp()
	a.Home = `C:\Users\dev`
	a.Snapshot = sampleWSLSnapshot(inventory.WSLReady)
	a.Sizes = &inventory.Sizes{Taken: time.Unix(1_000_000, 0)}
	a.RunPlan = func(ops.Plan, func(ops.State)) func() { return func() {} }
	var ranArgv []string
	a.RunScriptInTerminal = func(_ string, argv []string, _ func(error)) {
		ranArgv = slices.Clone(argv)
	}
	a.router.Push("/tools/docker")
	a.dockerTab = dockerTabWSL
	a.dockerTabsReady = true

	for _, sz := range [][2]int{{1280, 820}, {1000, 680}} {
		tt := ui.NewTester(a.View, float32(sz[0]), float32(sz[1]))
		a.NotifyAll()
		tt.Advance(time.Second)
		hasTexts(t, tt,
			locales.WslTab(),
			locales.WslDistrosTitle(),
			locales.WslSubsystemTitle(),
			locales.WslDockerHeroTitle(),
			"Ubuntu-24.04",
			"Debian",
			"docker-desktop-data",
			"2.4.11.0",
			"5.15.167.4-1",
		)
	}

	tt := ui.NewTester(a.View, 1280, 820)
	tt.Advance(time.Second)

	// Terminal button opens wsl.exe -d Ubuntu-24.04.
	if err := tt.Click(locales.WslTerminalBtn()); err != nil {
		t.Fatalf("click Terminal: %v", err)
	}
	if !slices.Equal(ranArgv, []string{`C:\Windows\System32\wsl.exe`, "-d", "Ubuntu-24.04"}) {
		t.Fatalf("RunScriptInTerminal argv = %v", ranArgv)
	}

	// Open .wslconfig dialog and change memory preset to 16GB; verify live diff preview.
	if err := tt.Click(locales.WslConfigEdit()); err != nil {
		t.Fatalf("click Configure .wslconfig: %v", err)
	}
	tt.Frame()
	if !a.wslConfig.open {
		t.Fatal("expected wslConfig dialog to open")
	}
	if err := tt.Click("16GB"); err != nil {
		t.Fatalf("click 16GB preset: %v", err)
	}
	tt.Frame()
	if a.wslConfig.memory != "16GB" {
		t.Fatalf("memory = %q, want 16GB", a.wslConfig.memory)
	}
	hasTexts(t, tt, locales.WslConfigDialogTitle(), locales.WslConfigSaveAction())
	a.wslConfig.open = false
	a.NotifyAll()
	tt.Frame()

	// Navigate to Cleanup -> WSL2 tab via sidebar link.
	if err := tt.Click(locales.WslCompactLink()); err != nil {
		t.Fatalf("click Compact link: %v", err)
	}
	tt.Advance(time.Second)
	if a.router.Path() != cleanupPage || cleanupGroups[a.cleanupTab-1] != cleanup.WSL {
		t.Fatalf("expected Cleanup WSL tab, got path=%s tab=%d", a.router.Path(), a.cleanupTab)
	}
	hasTexts(t, tt,
		locales.CleanupWSLWarningTitle(),
		locales.CleanupWSLTitle("Ubuntu-24.04"),
		locales.CleanupWSLTitle("Debian"),
		locales.CleanupWSLStopsBadge(),
	)
	if tt.HasText("docker-desktop-data") {
		t.Error("system distro docker-desktop-data must not appear in Cleanup")
	}
	// Verify WSL2 candidates remain unchecked by default.
	for _, cand := range cleanup.Find(a.Snapshot, a.Sizes, nil, nil, time.Unix(1_000_000, 0)) {
		if cand.Kind == cleanup.WSLDisk && a.chosen(cand) {
			t.Errorf("WSL disk %s should be unchecked by default", cand.ID)
		}
	}
}

func TestDockerWSLOnboardingStates(t *testing.T) {
	for _, status := range []inventory.WSLStatus{
		inventory.WSLNotInstalled,
		inventory.WSLNeedsReboot,
		inventory.WSLNoDistros,
	} {
		t.Run(string(status), func(t *testing.T) {
			a := NewApp()
			a.Home = `C:\Users\dev`
			a.Snapshot = sampleWSLSnapshot(status)
			a.router.Push("/tools/docker")
			a.dockerTab = dockerTabWSL
			a.dockerTabsReady = true

			tt := ui.NewTester(a.View, 1000, 680)
			a.NotifyAll()
			tt.Advance(time.Second)
			hasTexts(t, tt, locales.WslSetupTitle(), locales.WslStep1Title(), locales.WslStep2Title(), locales.WslRequirementsTitle())
			if status == inventory.WSLNeedsReboot && !tt.HasText(locales.WslRebootBannerTitle()) {
				t.Errorf("missing reboot banner in WSLNeedsReboot state")
			}
			if status == inventory.WSLNotInstalled {
				if err := tt.Click(locales.WslStep1Action()); err != nil {
					t.Fatalf("click Install WSL2: %v", err)
				}
				tt.Frame()
				if !a.op.open || len(a.op.plan.Steps) == 0 || !strings.Contains(ops.Command(a.op.plan.Steps[0].Argv), "--no-distribution") {
					t.Fatalf("expected InstallWSLPlan proposed, got open=%v steps=%+v", a.op.open, a.op.plan.Steps)
				}
			}
		})
	}
}

func TestDockerNonWindowsHidesWSLTab(t *testing.T) {
	a := NewApp()
	a.Home = home
	a.Snapshot = &inventory.Snapshot{
		Taken: time.Unix(1_000_000, 0),
		Tools: []inventory.ToolState{{
			Tool:   "docker",
			Docker: &inventory.DockerState{WSL: nil},
		}},
	}
	a.Sizes = &inventory.Sizes{Taken: time.Unix(1_000_000, 0)}
	a.router.Push("/tools/docker")
	tt := ui.NewTester(a.View, 1280, 820)
	a.NotifyAll()
	tt.Advance(time.Second)
	if tt.HasText(locales.WslTab()) {
		t.Errorf("WSL2 tab must not appear when Docker.WSL is nil")
	}
	a.router.Push(cleanupPage)
	a.NotifyAll()
	tt.Advance(time.Second)
	if tt.HasText(locales.CleanupGroupWSL()) {
		t.Errorf("WSL2 cleanup tab must not appear when no WSL disks exist")
	}
}
