package ui

import (
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/sysmon"
	"github.com/Blinks44/hearth/locales"
)

func sampleResourcesSnapshot(now time.Time, coreCount int, hybrid bool) *sysmon.Snapshot {
	cores := make([]sysmon.CoreUsage, coreCount)
	perfCount := 0
	effCount := 0
	for i := range coreCount {
		kind := sysmon.CoreUniform
		label := fmt.Sprintf("C%d", i+1)
		pct := float64(15 + (i*19)%78)
		if hybrid {
			effStart := max(coreCount-2, coreCount*3/4)
			if i < effStart {
				kind = sysmon.CorePerformance
				perfCount++
				label = fmt.Sprintf("P%d", perfCount)
			} else {
				kind = sysmon.CoreEfficiency
				effCount++
				label = fmt.Sprintf("E%d", effCount)
				pct = 92
			}
		}
		cores[i] = sysmon.CoreUsage{
			Index:   i,
			Label:   label,
			Kind:    kind,
			Percent: pct,
			User:    pct * 0.78,
			System:  pct * 0.22,
		}
	}

	history := make([]sysmon.HistoryPoint, 31)
	for i := range history {
		total := 24 + float64((i*7)%32)
		history[i] = sysmon.HistoryPoint{
			At:     now.Add(-time.Duration(30-i) * 2 * time.Second),
			Total:  total,
			User:   total * 0.76,
			System: total * 0.24,
		}
	}
	history1h := make([]sysmon.HistoryPoint, 61)
	for i := range history1h {
		total := 18 + float64((i*5)%40)
		history1h[i] = sysmon.HistoryPoint{
			At:     now.Add(-time.Duration(60-i) * time.Minute),
			Total:  total,
			User:   total * 0.75,
			System: total * 0.25,
		}
	}
	history12h := make([]sysmon.HistoryPoint, 49)
	for i := range history12h {
		total := 14 + float64((i*9)%48)
		history12h[i] = sysmon.HistoryPoint{
			At:     now.Add(-time.Duration(48-i) * 15 * time.Minute),
			Total:  total,
			User:   total * 0.74,
			System: total * 0.26,
		}
	}

	netHistory := make([]sysmon.NetHistoryPoint, 31)
	for i := range netHistory {
		phase := float64(i) * 0.45
		netHistory[i] = sysmon.NetHistoryPoint{
			At:            now.Add(-time.Duration(30-i) * 2 * time.Second),
			RxBytesPerSec: 1_200_000 + 950_000*math.Sin(phase) + 250_000*math.Cos(phase*1.7),
			TxBytesPerSec: 280_000 + 180_000*math.Sin(phase*0.8+1.1),
		}
	}

	gib := uint64(1024 * 1024 * 1024)
	gb := uint64(1000 * 1000 * 1000)

	return &sysmon.Snapshot{
		Taken: now,
		CPU: sysmon.CPUSnapshot{
			Model:       "Apple M3 Pro",
			Total:       31.4,
			User:        24.1,
			System:      7.3,
			Idle:        68.6,
			Load1:       2.14,
			Load5:       1.85,
			Load15:      1.62,
			HasLoadAvg:  true,
			Cores:       cores,
			HasHybrid:   hybrid,
			PerfCores:   perfCount,
			EffCores:    effCount,
			PerfPercent: 14,
			EffPercent:  96,
			Thermal:     sysmon.ThermalNominal,
		},
		Memory: sysmon.MemorySnapshot{
			Total:       32 * gib,
			Used:        13*gib + 400*1024*1024,
			Active:      9*gib + 600*1024*1024,
			Cached:      3*gib + 800*1024*1024,
			Available:   18*gib + 600*1024*1024,
			SwapTotal:   2 * gib,
			SwapUsed:    410 * 1024 * 1024,
			UsedPercent: 42,
			Pressure:    sysmon.PressureNormal,
		},
		Disk: sysmon.DiskSnapshot{
			Mount:            "/",
			Label:            "Macintosh HD",
			FileSystem:       "APFS",
			Total:            995 * gb,
			Used:             572 * gb,
			Free:             423 * gb,
			UsedPercent:      57.5,
			ReadBytesPerSec:  18 * 1000 * 1000,
			WriteBytesPerSec: 6 * 1000 * 1000,
			HasThroughput:    true,
		},
		Network: sysmon.NetworkSnapshot{
			RxBytesPerSec: 2_350_000,
			TxBytesPerSec: 410_000,
			RxSession:     1_420 * 1024 * 1024,
			TxSession:     218 * 1024 * 1024,
			HasThroughput: true,
		},
		Processes: []sysmon.ProcessInfo{
			{
				PID:      48210,
				PPID:     31042,
				Name:     "node",
				Path:     filepath.FromSlash("/opt/homebrew/bin/node"),
				Detail:   "storybook :7007",
				Args:     []string{"/opt/homebrew/bin/node", "/Users/dev/moduix/node_modules/.bin/storybook", "dev", "-p", "7007"},
				Own:      true,
				CPU:      12.4,
				MemBytes: 412 * 1024 * 1024,
				Category: sysmon.CatDevServer,
				Badge:    "Storybook",
				Project:  "moduix",
				Port:     "7007",
			},
			{
				PID:      31042,
				PPID:     1,
				Name:     "gopls",
				Path:     filepath.FromSlash("/Users/dev/go/bin/gopls"),
				Detail:   "language server",
				Args:     []string{"/Users/dev/go/bin/gopls", "-mode=stdio"},
				Own:      true,
				CPU:      8.2,
				MemBytes: 1100 * 1024 * 1024,
				Category: sysmon.CatEditorLSP,
				Badge:    "LSP",
				Project:  "hearth",
			},
			{
				PID:      22410,
				PPID:     1,
				Name:     "ollama runner",
				Path:     filepath.FromSlash("/usr/local/bin/ollama"),
				Detail:   "qwen2.5-coder:7b",
				Own:      true,
				CPU:      3.1,
				MemBytes: 4100 * 1024 * 1024,
				Category: sysmon.CatModels,
				Badge:    "Models",
			},
			{
				PID:      901,
				PPID:     1,
				Name:     "WindowServer",
				Path:     filepath.FromSlash("/System/Library/PrivateFrameworks/SkyLight.framework/Resources/WindowServer"),
				Detail:   "",
				Own:      false,
				CPU:      5.6,
				MemBytes: 620 * 1024 * 1024,
				Category: sysmon.CatOther,
			},
		},
		DevStack: sysmon.DevStackSummary{
			MemBytes:     5612 * 1024 * 1024,
			CPUPercent:   23.7,
			ProcessCount: 3,
			Categories: []sysmon.DevCategoryUsage{
				{Category: sysmon.CatModels, MemBytes: 4100 * 1024 * 1024, CPUPercent: 3.1, Count: 1},
				{Category: sysmon.CatEditorLSP, MemBytes: 1100 * 1024 * 1024, CPUPercent: 8.2, Count: 1},
				{Category: sysmon.CatDevServer, MemBytes: 412 * 1024 * 1024, CPUPercent: 12.4, Count: 1},
			},
		},
		History:    history,
		History1h:  history1h,
		History12h: history12h,
		NetHistory: netHistory,
	}
}

func TestResourcesPageLayoutsAndControls(t *testing.T) {
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })

	for _, tc := range []struct {
		name      string
		width     int
		height    int
		dark      bool
		locale    string
		coreCount int
		hybrid    bool
	}{
		{name: "standard_light_en_10cores", width: 1280, height: 820, dark: false, locale: "en", coreCount: 10, hybrid: true},
		{name: "standard_dark_ru_10cores", width: 1280, height: 820, dark: true, locale: "ru", coreCount: 10, hybrid: true},
		{name: "narrow_light_en_2cores", width: 1000, height: 680, dark: false, locale: "en", coreCount: 2, hybrid: false},
		{name: "narrow_light_ru_32cores", width: 1000, height: 680, dark: false, locale: "ru", coreCount: 32, hybrid: false},
		{name: "standard_light_en_64cores", width: 1280, height: 820, dark: false, locale: "en", coreCount: 64, hybrid: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			loc := tc.locale
			i18n.SetLocaleFunc(func() string { return loc })

			a := NewApp()
			a.OS = "macOS 15.4 (arm64)"
			a.Locale = loc
			a.Snapshot = calmSnapshot()
			a.Resources = sampleResourcesSnapshot(time.Unix(1_000_000, 0), tc.coreCount, tc.hybrid)
			a.router.Push(resourcesPage)

			tt := ui.NewTester(a.View, float32(tc.width), float32(tc.height))
			if tc.dark {
				tt.SetDark(true)
			}
			a.NotifyAll()
			tt.Advance(time.Second)
			screenshot(t, tt, "resources-"+tc.name)

			for _, want := range []string{
				locales.ResourcesTitle(),
				locales.ResourcesPollingActive(),
				locales.ResourcesRange1m(),
				locales.ResourcesRange1h(),
				locales.ResourcesRange12h(),
				locales.ResourcesCpuCardTitle(),
				locales.ResourcesMemoryCardTitle(),
				locales.ResourcesDiskCardTitle(),
				locales.ResourcesNetCardTitle(),
				locales.ResourcesDevStackTitle(),
				locales.ResourcesProcsTitle(),
				"gopls",
				"ollama runner",
			} {
				if !tt.HasText(want) {
					t.Fatalf("missing %q in %s", want, tc.name)
				}
			}
			for _, node := range tt.AccessAll() {
				if node.Role == ui.RoleSwitch {
					t.Fatalf("Resources page should not duplicate tray switches (now in Settings -> Tray & Startup), found %q", node.Name)
				}
			}

			// Verify no accessible widget overflows the window horizontally.
			for _, node := range tt.AccessAll() {
				if node.Bounds.W <= 0 || node.Bounds.H <= 0 {
					continue
				}
				if node.Bounds.X+node.Bounds.W > float32(tc.width)+1 {
					t.Errorf("node %q (role=%v) overflows width %d: x=%.1f w=%.1f",
						node.Name, node.Role, tc.width, node.Bounds.X, node.Bounds.W)
				}
			}
		})
	}
}

func TestResourcesPageInteractions(t *testing.T) {
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })

	a := NewApp()
	a.Snapshot = calmSnapshot()
	a.Resources = sampleResourcesSnapshot(time.Unix(1_000_000, 0), 10, true)
	refreshCalls := 0
	lastIncludeProcs := false
	a.RefreshResources = func(includeProcesses bool) {
		refreshCalls++
		lastIncludeProcs = includeProcesses
	}
	a.router.Push(resourcesPage)

	tt := ui.NewTester(a.View, 1280, 1080)
	a.NotifyAll()
	tt.Advance(time.Second)

	// 1. Hovering the polling status button must not shift its width or adjacent buttons.
	pollRest, ok := tt.AccessByRole(ui.RoleButton, locales.ResourcesPollingActive())
	if !ok {
		t.Fatalf("missing polling status button")
	}
	refRest, ok := tt.AccessByRole(ui.RoleButton, locales.ResourcesRefresh())
	if !ok {
		t.Fatalf("missing refresh button")
	}
	tt.MoveTo(ui.Point{X: pollRest.Bounds.X + pollRest.Bounds.W/2, Y: pollRest.Bounds.Y + pollRest.Bounds.H/2})
	tt.Frame()
	pollHover, ok := tt.AccessByRole(ui.RoleButton, locales.ResourcesPollingActive())
	if !ok {
		t.Fatalf("missing polling status button on hover")
	}
	refHover, ok := tt.AccessByRole(ui.RoleButton, locales.ResourcesRefresh())
	if !ok {
		t.Fatalf("missing refresh button on hover")
	}
	if math.Abs(float64(pollHover.Bounds.W-pollRest.Bounds.W)) > 0.5 ||
		math.Abs(float64(pollHover.Bounds.X-pollRest.Bounds.X)) > 0.5 ||
		math.Abs(float64(refHover.Bounds.X-refRest.Bounds.X)) > 0.5 {
		t.Fatalf("hovering polling button shifted header controls: poll rest=%+v hover=%+v; ref rest=%+v hover=%+v",
			pollRest.Bounds, pollHover.Bounds, refRest.Bounds, refHover.Bounds)
	}

	// 2. Toggle polling Every 2s -> Paused -> Every 2s.
	if err := tt.Click(locales.ResourcesPollingActive()); err != nil {
		t.Fatalf("click polling active: %v", err)
	}
	tt.Frame()
	if !a.ResourcesPaused || !tt.HasText(locales.ResourcesPollingPaused()) {
		t.Fatalf("expected ResourcesPaused=true after toggle")
	}
	if err := tt.Click(locales.ResourcesPollingPaused()); err != nil {
		t.Fatalf("click polling paused: %v", err)
	}
	tt.Frame()
	if a.ResourcesPaused || refreshCalls != 1 || !lastIncludeProcs {
		t.Fatalf("expected resume to trigger RefreshResources(true); paused=%v calls=%d procs=%v",
			a.ResourcesPaused, refreshCalls, lastIncludeProcs)
	}

	// 3. Switch CPU chart range 1m -> 1h -> 12h and verify axis ticks update.
	for _, tc := range []struct {
		label string
		want  string
		mode  int
	}{
		{label: locales.ResourcesRange1h(), want: locales.ResourcesCpuMinAgo(60), mode: resourcesRange1h},
		{label: locales.ResourcesRange12h(), want: locales.ResourcesCpuHourAgo(12), mode: resourcesRange12h},
		{label: locales.ResourcesRange1m(), want: locales.ResourcesCpuSecAgo(60), mode: resourcesRange1m},
	} {
		seg, ok := tt.AccessByRole(ui.RoleRadio, tc.label)
		if !ok {
			seg, ok = tt.AccessByRole(ui.RoleTab, tc.label)
		}
		if !ok {
			t.Fatalf("missing CPU range segment %q", tc.label)
		}
		tt.ClickAt(ui.Point{X: seg.Bounds.X + seg.Bounds.W/2, Y: seg.Bounds.Y + seg.Bounds.H/2})
		tt.Frame()
		if a.resourcesChartRange != tc.mode || !tt.HasText(tc.want) {
			t.Fatalf("expected range mode %d with axis tick %q; got mode=%d", tc.mode, tc.want, a.resourcesChartRange)
		}
	}

	// 4. Process filter: Dev stack hides WindowServer, All shows it.
	if tt.HasText("WindowServer") {
		t.Fatalf("WindowServer should be hidden under Dev stack filter")
	}
	if err := tt.Click(locales.ResourcesProcsFilterAll()); err != nil {
		t.Fatalf("click All filter: %v", err)
	}
	tt.Frame()
	if !tt.HasText("WindowServer") {
		t.Fatalf("WindowServer should appear under All filter")
	}
	// System/non-owned WindowServer must NOT render a stop button at all.
	if b, ok := tt.AccessByRole(ui.RoleButton, locales.ResourcesProcsStopTooltip("WindowServer")); ok {
		t.Fatalf("system/non-owned process must not render a Stop button, got info=%+v", b)
	}

	// 5. Stopping an owned user process opens confirmation plan dialog (never stops immediately).
	if err := tt.Click(locales.ResourcesProcsStopTooltip("gopls")); err != nil {
		t.Fatalf("click stop gopls: %v", err)
	}
	tt.Frame()
	if a.op == nil || !a.op.open {
		t.Fatalf("expected Stop button to open confirmation modal with ops.Plan")
	}
	if !strings.Contains(a.op.plan.Title, "gopls") || !strings.Contains(a.op.plan.Title, "31042") {
		t.Fatalf("unexpected stop plan title: %q", a.op.plan.Title)
	}
	a.op.open = false
	a.NotifyAll()
	tt.Frame()

	// 6. Clicking Cleanup CTA inside Disk card navigates to cleanupPage.
	cleanupBtn, ok := tt.AccessByRole(ui.RoleButton, locales.CleanupTitle())
	if !ok {
		t.Fatalf("missing Disk cleanup CTA button")
	}
	tt.ClickAt(ui.Point{X: cleanupBtn.Bounds.X + cleanupBtn.Bounds.W/2, Y: cleanupBtn.Bounds.Y + cleanupBtn.Bounds.H/2})
	tt.Frame()
	if a.router.Path() != cleanupPage {
		t.Fatalf("expected navigation to %q, got %q", cleanupPage, a.router.Path())
	}
}

func TestTrayPopoverResourcesSection(t *testing.T) {
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })

	now := time.Unix(1_000_000, 0)
	a := NewApp()
	a.Snapshot = calmSnapshot()
	a.Resources = sampleResourcesSnapshot(now, 32, false)

	openedResources := false
	act := TrayPopoverActions{
		Resources: a.Resources,
		OnOpenResources: func() {
			openedResources = true
		},
		OnOpenHearth: func() {},
		OnOpenPorts:  func() {},
	}

	tt := ui.NewTester(func() {
		a.TrayPopoverView(func() TrayPopoverActions { return act })
	}, trayPopoverWidth, 680)
	tt.Frame()

	for _, want := range []string{
		strings.ToUpper(locales.TrayPopoverResourcesHeader()),
		locales.TrayPopoverResourcesLink(),
		"31%",
		locales.ResourcesKpiMemory(),
		locales.ResourcesKpiDisk(),
		locales.TrayPopoverDiskFree("423 GB"),
	} {
		if !tt.HasText(want) {
			t.Fatalf("tray popover missing %q", want)
		}
	}

	// Verify 32-core popover capsules stay strictly within the 444px popover width.
	for _, node := range tt.AccessAll() {
		if node.Bounds.W <= 0 {
			continue
		}
		if node.Bounds.X+node.Bounds.W > trayPopoverWidth+1 {
			t.Errorf("tray popover node %q overflows %dpx: x=%.1f w=%.1f",
				node.Name, trayPopoverWidth, node.Bounds.X, node.Bounds.W)
		}
	}

	// Click "Resources →" link.
	if err := tt.Click(locales.TrayPopoverResourcesLink()); err != nil {
		t.Fatalf("click Resources link: %v", err)
	}
	if !openedResources {
		t.Fatalf("expected OnOpenResources callback")
	}

	// Hiding traySectionResources removes the block completely.
	a.TrayHiddenSections = []string{traySectionResources}
	a.NotifyAll()
	tt.Frame()
	if tt.HasText(locales.TrayPopoverResourcesLink()) {
		t.Fatalf("expected Resources section hidden when traySectionResources is in TrayHiddenSections")
	}

	// Loading state when Resources == nil and ResourcesRefreshing == true.
	a.TrayHiddenSections = nil
	a.Resources = nil
	act.Resources = nil
	a.ResourcesRefreshing = true
	a.NotifyAll()
	tt.Frame()
	if !tt.HasText(locales.ResourcesLoading()) {
		t.Fatalf("expected loading hint when ResourcesRefreshing is true and snapshot is nil")
	}
}

func TestCoreGridLayoutAndBucketing(t *testing.T) {
	for _, n := range []int{1, 2, 4, 8, 10, 16, 20, 24, 32, 48, 64, 128} {
		rows, cols, trackH, radius, _, _ := coreGridLayout(n)
		if rows <= 0 || cols <= 0 || cols > 16 || rows*cols < n {
			t.Errorf("coreGridLayout(%d) = rows=%d cols=%d invalid", n, rows, cols)
		}
		if trackH <= 0 || radius <= 0 {
			t.Errorf("coreGridLayout(%d) invalid trackH=%v radius=%v", n, trackH, radius)
		}
	}

	cores64 := make([]sysmon.CoreUsage, 64)
	for i := range cores64 {
		cores64[i] = sysmon.CoreUsage{Index: i, Label: fmt.Sprintf("C%d", i+1), Percent: 50}
	}
	buckets := bucketPopoverCores(cores64, 16)
	if len(buckets) != 16 {
		t.Fatalf("expected 16 buckets for 64 cores, got %d", len(buckets))
	}
	if buckets[0].Label != "C1-C4" || buckets[15].Label != "C61-C64" {
		t.Errorf("unexpected bucket labels: first=%q last=%q", buckets[0].Label, buckets[15].Label)
	}
}

func TestResourcesChartTooltipAndAxisLabels(t *testing.T) {
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })

	for _, loc := range []string{"en", "ru"} {
		t.Run(loc, func(t *testing.T) {
			l := loc
			i18n.SetLocaleFunc(func() string { return l })

			now := time.Unix(1_000_000, 0)
			a := NewApp()
			a.Locale = l
			a.Snapshot = calmSnapshot()
			a.Resources = sampleResourcesSnapshot(now, 10, true)
			a.router.Push(resourcesPage)

			tt := ui.NewTester(a.View, 1280, 820)
			a.NotifyAll()
			tt.Advance(time.Second)

			// Verify X-axis labels render at real non-zero width (not truncated to "...").
			for _, label := range []string{
				locales.ResourcesCpuSecAgo(60),
				locales.ResourcesCpuSecAgo(30),
				locales.ResourcesCpuNow(),
			} {
				r, ok := tt.Find(label)
				if !ok {
					t.Fatalf("missing axis tick %q", label)
				}
				if r.W < 14 {
					t.Errorf("axis tick %q collapsed too narrow: %+v", label, r)
				}
			}

			// Hover the center of the plot area and verify tooltip renders with full width.
			r60, ok60 := tt.Find(locales.ResourcesCpuSecAgo(60))
			rNow, okNow := tt.Find(locales.ResourcesCpuNow())
			r50, ok50 := tt.Find("50%")
			if !ok60 || !okNow || !ok50 {
				t.Fatalf("missing plot landmarks: 60=%v now=%v 50%%=%v", ok60, okNow, ok50)
			}
			midX := (r60.X + rNow.X) / 2
			tt.MoveTo(ui.Point{X: midX, Y: r50.Y + r50.H/2})
			tt.Frame()

			if a.resourcesChartHover < 0 {
				t.Fatalf("expected hover selection on CPU plot at (%.1f, %.1f), got %d", midX, r50.Y+r50.H/2, a.resourcesChartHover)
			}
			idx := a.resourcesChartHover
			pts := a.Resources.History
			pct := int(math.Round(pts[idx].Total))
			sec := int(math.Round(pts[len(pts)-1].At.Sub(pts[idx].At).Seconds()))
			wantTip := locales.ResourcesCpuHoverTip(sec, pct)
			if idx == len(pts)-1 {
				wantTip = locales.ResourcesCpuHoverNow(pct)
			}
			tipInfo, ok := tt.AccessByRole(ui.RoleText, wantTip)
			if !ok {
				t.Fatalf("missing chart hover tooltip %q; texts=%q", wantTip, tt.Texts())
			}
			tipR := tipInfo.Bounds
			if tipR.W < 48 || tipR.H < 14 {
				t.Errorf("chart tooltip %q collapsed: rect=%+v", wantTip, tipR)
			}
			// Verify the dark pill background actually covers the full width of the tooltip.
			img := tt.Image()
			for _, px := range []int{int(tipR.X) + 4, int(tipR.X + tipR.W/2), int(tipR.X+tipR.W) - 4} {
				py := int(tipR.Y) + 2
				c := img.RGBAAt(px, py)
				if c.R > 80 || c.G > 80 || c.B > 80 {
					t.Errorf("tooltip %q background missing at (%d,%d) rect=%+v got rgba=%+v", wantTip, px, py, tipR, c)
				}
			}
			t.Logf("tooltip %q rect=%+v", wantTip, tipR)
		})
	}
}

func TestResourcesKpiCardsFixedWidth(t *testing.T) {
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	i18n.SetLocaleFunc(func() string { return "ru" })

	now := time.Unix(1_000_000, 0)
	a := NewApp()
	a.OS = "macOS 15.4 (arm64)"
	a.Locale = "ru"
	a.Snapshot = calmSnapshot()
	snap := sampleResourcesSnapshot(now, 10, true)
	snap.CPU.Total = 2
	snap.CPU.PerfPercent = 1
	snap.CPU.EffPercent = 3
	snap.Memory.Used = 4 * 1024 * 1024 * 1024
	snap.Memory.UsedPercent = 12
	snap.Disk.Free = 85 * 1_000_000_000
	snap.DevStack.MemBytes = 512 * 1024 * 1024
	snap.DevStack.CPUPercent = 0
	snap.DevStack.ProcessCount = 3
	a.Resources = snap
	a.router.Push(resourcesPage)

	tt := ui.NewTester(a.View, 1280, 820)
	a.NotifyAll()
	tt.Advance(time.Second)

	labels := []string{
		locales.ResourcesKpiCpu(),
		locales.ResourcesKpiMemory(),
		locales.ResourcesKpiDisk(),
		locales.ResourcesKpiDevStack(),
	}
	before := make([]ui.Rect, len(labels))
	for i, lbl := range labels {
		r, ok := tt.Find(lbl)
		if !ok {
			t.Fatalf("frame 1 missing KPI label %q", lbl)
		}
		before[i] = r
	}

	// Update to wide values that previously caused cards to jump horizontally.
	wide := sampleResourcesSnapshot(now.Add(2*time.Second), 10, true)
	wide.CPU.Total = 100
	wide.CPU.PerfPercent = 100
	wide.CPU.EffPercent = 100
	wide.Memory.Used = 28 * 1024 * 1024 * 1024
	wide.Memory.UsedPercent = 88
	wide.Disk.Free = 954 * 1_000_000_000
	wide.DevStack.MemBytes = 18 * 1024 * 1024 * 1024
	wide.DevStack.CPUPercent = 98
	wide.DevStack.ProcessCount = 142
	a.Resources = wide
	a.NotifyAll()
	tt.Frame()

	for i, lbl := range labels {
		after, ok := tt.Find(lbl)
		if !ok {
			t.Fatalf("frame 2 missing KPI label %q", lbl)
		}
		if math.Abs(float64(after.X-before[i].X)) > 0.5 {
			t.Errorf("KPI card %q shifted horizontally: before X=%.1f, after X=%.1f", lbl, before[i].X, after.X)
		}
	}
}

func TestTrayPopoverGroupsMultiPortExternalDevServer(t *testing.T) {
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })

	if !nonHTTPPorts["9229"] || !nonHTTPPorts["9230"] {
		t.Fatalf("expected debugger inspector ports 9229 and 9230 in nonHTTPPorts")
	}

	snap := calmSnapshot()
	// One Vite node process listening on primary HTTP (:3000), V8 Inspector (:9229),
	// and an ephemeral HMR/internal socket (:56806) in unsorted order.
	viteArgs := []string{"node", "/Users/dev/app/node_modules/.bin/vite", "--port", "3000"}
	snap.Tools = append(snap.Tools, inventory.ToolState{
		Tool: "databases",
		Databases: &inventory.DatabaseState{
			Listeners: []inventory.DatabaseListener{
				{Address: "127.0.0.1", Port: "56806", Process: "node", PID: "48210", Args: viteArgs, Own: true, MemoryBytes: 518 * 1024 * 1024},
				{Address: "127.0.0.1", Port: "9229", Process: "node", PID: "48210", Args: viteArgs, Own: true, MemoryBytes: 518 * 1024 * 1024},
				{Address: "127.0.0.1", Port: "3000", Process: "node", PID: "48210", Args: viteArgs, Own: true, MemoryBytes: 518 * 1024 * 1024},
			},
		},
	})

	a := NewApp()
	a.Snapshot = snap
	act := TrayPopoverActions{
		OnOpenHearth:  func() {},
		OnOpenPorts:   func() {},
		OnStopProcess: func(inventory.DatabaseListener) {},
	}

	tt := ui.NewTester(func() {
		a.TrayPopoverView(func() TrayPopoverActions { return act })
	}, trayPopoverWidth, trayPopoverMaxHeight)
	tt.Frame()

	for _, want := range []string{
		locales.TrayPopoverServicesCount(1),
		":3000",
		"+2",
		"Vite",
	} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q in grouped multi-port popover; texts=%q", want, tt.Texts())
		}
	}
	for _, unwanted := range []string{":9229", ":56806"} {
		if tt.HasText(unwanted) {
			t.Fatalf("expected secondary socket %q to collapse under :3000; texts=%q", unwanted, tt.Texts())
		}
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, locales.PortsOpenBrowser()); !ok {
		t.Fatalf("expected open-in-browser button for primary HTTP port :3000")
	}

	// A process exposing ONLY V8 inspector :9229 must not offer "Open in browser".
	snapOnlyInspector := calmSnapshot()
	snapOnlyInspector.Tools = append(snapOnlyInspector.Tools, inventory.ToolState{
		Tool: "databases",
		Databases: &inventory.DatabaseState{
			Listeners: []inventory.DatabaseListener{
				{Address: "127.0.0.1", Port: "9229", Process: "node", PID: "48211", Args: viteArgs, Own: true},
			},
		},
	})
	a.Snapshot = snapOnlyInspector
	a.NotifyAll()
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleButton, locales.PortsOpenBrowser()); ok {
		t.Fatalf("inspector-only port :9229 must not expose open-in-browser action")
	}
}

func TestTrayPopoverUnifiedScrollKeepsFooterVisibleAndLocalizedUnits(t *testing.T) {
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	i18n.SetLocaleFunc(func() string { return "ru" })

	now := time.Unix(1_000_000, 0)
	snap := calmSnapshot()
	listeners := make([]inventory.DatabaseListener, 0, 6)
	for i := range 6 {
		listeners = append(listeners, inventory.DatabaseListener{
			Address:     "127.0.0.1",
			Port:        fmt.Sprintf("%d", 3000+i),
			Process:     "node",
			PID:         fmt.Sprintf("%d", 50000+i),
			Args:        []string{"node", "/Users/dev/app/node_modules/.bin/vite"},
			Own:         true,
			MemoryBytes: 518 * 1024 * 1024,
		})
	}
	snap.Tools = append(snap.Tools, inventory.ToolState{
		Tool:      "databases",
		Databases: &inventory.DatabaseState{Listeners: listeners},
	})

	a := NewApp()
	a.Locale = "ru"
	a.Snapshot = snap
	a.Quotas = sampleQuotasSnapshot(now)
	a.Resources = sampleResourcesSnapshot(now, 10, true)

	act := TrayPopoverActions{
		Quotas:          a.Quotas,
		Resources:       a.Resources,
		HasColima:       true,
		ColimaRunning:   true,
		DockerContext:   "default",
		DockerContexts:  []string{"default", "colima"},
		KubeContext:     "dev-cluster",
		KubeContexts:    []string{"dev-cluster", "staging"},
		OnOpenHearth:    func() {},
		OnOpenPorts:     func() {},
		OnOpenQuotas:    func() {},
		OnOpenResources: func() {},
		OnStopProcess:   func(inventory.DatabaseListener) {},
	}

	tt := ui.NewTester(func() {
		a.TrayPopoverView(func() TrayPopoverActions { return act })
	}, trayPopoverWidth, trayPopoverMaxHeight)
	tt.Frame()

	// Pinned bottom footer must stay visible and unclipped inside 680px flyout.
	footerRect, ok := tt.Find(locales.TrayPopoverAllServices())
	if !ok {
		t.Fatalf("missing pinned footer link %q in tall popover", locales.TrayPopoverAllServices())
	}
	if footerRect.Y < 0 || footerRect.Y+footerRect.H > float32(trayPopoverMaxHeight)+0.5 {
		t.Fatalf("pinned footer clipped outside %dpx popover: rect=%+v", trayPopoverMaxHeight, footerRect)
	}

	// Verify Russian localized byte units on Resources page (no stray English "GB"/"MB").
	a.router.Push(resourcesPage)
	resTT := ui.NewTester(a.View, 1280, 820)
	resTT.Advance(time.Second)

	resTexts := strings.Join(resTT.Texts(), "\n")
	if !strings.Contains(resTexts, "ГБ") || !strings.Contains(resTexts, "МБ") {
		t.Fatalf("expected localized Russian byte units (ГБ/МБ) on Resources page; got %q", resTexts)
	}
	for _, english := range []string{" GB", " MB", " KB"} {
		if strings.Contains(resTexts, english) {
			t.Errorf("unexpected unlocalized English unit %q on Russian Resources page", english)
		}
	}

	// Verify Russian localized units inside tray popover Resources card too.
	popTT := ui.NewTester(func() {
		a.TrayPopoverView(func() TrayPopoverActions {
			return TrayPopoverActions{
				Resources:       a.Resources,
				OnOpenHearth:    func() {},
				OnOpenPorts:     func() {},
				OnOpenResources: func() {},
			}
		})
	}, trayPopoverWidth, trayPopoverMaxHeight)
	popTT.Frame()
	popTexts := strings.Join(popTT.Texts(), "\n")
	if !strings.Contains(popTexts, "ГБ") {
		t.Fatalf("expected localized Russian ГБ unit in tray popover Resources; got %q", popTexts)
	}
	if strings.Contains(popTexts, " GB") {
		t.Errorf("unexpected unlocalized English GB unit in Russian tray popover: %q", popTexts)
	}
}

func TestCPUChartLeftEdgeInterpolationAndGapSplitting(t *testing.T) {
	now := time.Unix(1_000_000, 0).Truncate(time.Second)
	spec := cpuChartRangeConfig(resourcesRange1m)

	// 1. Left-edge interpolation: point at -62s (20%) and -58s (60%) should
	// synthesize an interpolated boundary point right at -60s (40%).
	snap := &sysmon.Snapshot{
		Taken: now,
		History: []sysmon.HistoryPoint{
			{At: now.Add(-62 * time.Second), Total: 20, User: 16, System: 4},
			{At: now.Add(-58 * time.Second), Total: 60, User: 48, System: 12},
			{At: now.Add(-56 * time.Second), Total: 50, User: 40, System: 10},
			{At: now, Total: 30, User: 24, System: 6},
		},
	}
	pts := selectCPUHistoryPoints(snap, resourcesRange1m, spec, now)
	if len(pts) != 4 {
		t.Fatalf("expected 4 points (1 interpolated + 3 in-window), got %d", len(pts))
	}
	wantCutoff := now.Add(-60 * time.Second)
	if !pts[0].At.Equal(wantCutoff) || math.Abs(pts[0].Total-40) > 0.01 {
		t.Fatalf("unexpected left-edge interpolated point: at=%v total=%.2f (want %v / 40.0)", pts[0].At, pts[0].Total, wantCutoff)
	}

	// 2. Gap splitting: a 20s pause between -56s and -36s must split into two
	// distinct segments so no false vertical step is drawn across the gap.
	ptsWithGap := []sysmon.HistoryPoint{
		{At: now.Add(-58 * time.Second), Total: 20},
		{At: now.Add(-56 * time.Second), Total: 25},
		{At: now.Add(-36 * time.Second), Total: 80},
		{At: now.Add(-34 * time.Second), Total: 75},
		{At: now, Total: 30},
	}
	segs := splitCPUHistorySegments(ptsWithGap, spec.maxGapSec)
	if len(segs) != 3 {
		t.Fatalf("expected 3 segments around two large gaps, got %v", segs)
	}
	if segs[0] != [2]int{0, 2} || segs[1] != [2]int{2, 4} || segs[2] != [2]int{4, 5} {
		t.Fatalf("unexpected segment ranges: %v", segs)
	}
}

func TestResourcesColumnSortingGroupingAndShowAll(t *testing.T) {
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })

	a := NewApp()
	a.Snapshot = calmSnapshot()
	snap := sampleResourcesSnapshot(time.Unix(1_000_000, 0), 10, true)
	// Add two Chrome helper processes under the same .app bundle plus enough
	// processes to exercise Show all (>25).
	snap.Processes = append(snap.Processes,
		sysmon.ProcessInfo{
			PID:      6001,
			Name:     "Google Chrome",
			Path:     filepath.FromSlash("/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"),
			Own:      true,
			CPU:      4.5,
			MemBytes: 320 * 1024 * 1024,
			Category: sysmon.CatOther,
		},
		sysmon.ProcessInfo{
			PID:      6002,
			PPID:     6001,
			Name:     "Google Chrome Helper (Renderer)",
			Path:     filepath.FromSlash("/Applications/Google Chrome.app/Contents/Frameworks/Google Chrome Framework.framework/Helpers/Google Chrome Helper (Renderer).app/Contents/MacOS/Google Chrome Helper (Renderer)"),
			Own:      true,
			CPU:      7.5,
			MemBytes: 480 * 1024 * 1024,
			Category: sysmon.CatOther,
		},
	)
	for i := range 28 {
		snap.Processes = append(snap.Processes, sysmon.ProcessInfo{
			PID:      7000 + i,
			Name:     fmt.Sprintf("worker-%02d", i),
			Path:     filepath.FromSlash("/usr/local/bin/worker"),
			Own:      true,
			CPU:      0.1,
			MemBytes: uint64(20+i) * 1024 * 1024,
			Category: sysmon.CatOther,
		})
	}
	a.Resources = snap
	a.resourcesProcTab = 1 // All
	a.router.Push(resourcesPage)

	tt := ui.NewTester(a.View, 1280, 1200)
	a.NotifyAll()
	tt.Advance(time.Second)

	// 1. Default sort is CPU desc (node 12.4% above ollama 3.1%).
	nodeRect, okNode := tt.Find("node")
	ollamaRect, okOllama := tt.Find("ollama runner")
	if !okNode || !okOllama || nodeRect.Y >= ollamaRect.Y {
		t.Fatalf("expected node above ollama under default CPU desc sort: node=%+v(%v) ollama=%+v(%v)", nodeRect, okNode, ollamaRect, okOllama)
	}

	// 2. Click MEMORY column header -> ollama (4.0 GB) moves above node (412 MB).
	memSortBtn, ok := tt.AccessByRole(ui.RoleButton, locales.KubeSortBy(locales.ResourcesProcsColMem()))
	if !ok {
		t.Fatalf("missing MEMORY sort button")
	}
	tt.ClickAt(ui.Point{X: memSortBtn.Bounds.X + memSortBtn.Bounds.W/2, Y: memSortBtn.Bounds.Y + memSortBtn.Bounds.H/2})
	tt.Frame()
	if a.resourcesProcSort.column != "mem" || !a.resourcesProcSort.desc {
		t.Fatalf("expected mem desc sort, got %+v", a.resourcesProcSort)
	}
	nodeRect, _ = tt.Find("node")
	ollamaRect, _ = tt.Find("ollama runner")
	if ollamaRect.Y >= nodeRect.Y {
		t.Fatalf("expected ollama above node under MEMORY desc sort: ollama=%+v node=%+v", ollamaRect, nodeRect)
	}

	// 3. Click MEMORY again -> flips to ascending.
	tt.ClickAt(ui.Point{X: memSortBtn.Bounds.X + memSortBtn.Bounds.W/2, Y: memSortBtn.Bounds.Y + memSortBtn.Bounds.H/2})
	tt.Frame()
	if a.resourcesProcSort.column != "mem" || a.resourcesProcSort.desc {
		t.Fatalf("expected mem asc sort after second click, got %+v", a.resourcesProcSort)
	}

	// 4. Click PROCESS column header -> sorts A-Z (asc first).
	nameSortBtn, ok := tt.AccessByRole(ui.RoleButton, locales.KubeSortBy(locales.ResourcesProcsColProcess()))
	if !ok {
		t.Fatalf("missing PROCESS sort button")
	}
	tt.ClickAt(ui.Point{X: nameSortBtn.Bounds.X + nameSortBtn.Bounds.W/2, Y: nameSortBtn.Bounds.Y + nameSortBtn.Bounds.H/2})
	tt.Frame()
	if a.resourcesProcSort.column != "name" || a.resourcesProcSort.desc {
		t.Fatalf("expected name asc sort, got %+v", a.resourcesProcSort)
	}

	// 5. Switch back to CPU desc and verify Show all (N) pagination button works.
	cpuSortBtn, ok := tt.AccessByRole(ui.RoleButton, locales.KubeSortBy(locales.ResourcesProcsColCpu()))
	if !ok {
		t.Fatalf("missing CPU sort button")
	}
	tt.ClickAt(ui.Point{X: cpuSortBtn.Bounds.X + cpuSortBtn.Bounds.W/2, Y: cpuSortBtn.Bounds.Y + cpuSortBtn.Bounds.H/2})
	tt.Frame()
	if !tt.HasText(locales.ResourcesProcsShowAll(len(snap.Processes))) {
		t.Fatalf("expected Show all (%d) footer button when rows > %d", len(snap.Processes), resourcesProcsDefaultRows)
	}
	a.resourcesProcShowAll = true
	a.NotifyAll()
	tt.Frame()
	if !tt.HasText(locales.ResourcesProcsShowLess(resourcesProcsDefaultRows)) {
		t.Fatalf("expected Show top %d footer button when expanded", resourcesProcsDefaultRows)
	}

	// 6. Toggle Group-by-app mode -> Chrome processes collapse under "Google Chrome ×2".
	grpBtn, ok := tt.AccessByRole(ui.RoleButton, locales.ResourcesProcsViewGrouped())
	if !ok {
		t.Fatalf("missing Group by app toggle button")
	}
	tt.ClickAt(ui.Point{X: grpBtn.Bounds.X + grpBtn.Bounds.W/2, Y: grpBtn.Bounds.Y + grpBtn.Bounds.H/2})
	tt.Frame()
	if !a.resourcesProcGrouped {
		t.Fatalf("expected resourcesProcGrouped=true after click")
	}
	if !tt.HasText("×2") || !tt.HasText(locales.ResourcesProcsGroupCount(2)) {
		t.Fatalf("expected collapsed Google Chrome group with ×2 badge")
	}
	if tt.HasText("Google Chrome Helper (Renderer)") {
		t.Fatalf("child helper should stay hidden until group is expanded")
	}
	screenshot(t, tt, "resources-grouped")

	// Expand Chrome group -> child helper row appears.
	chromeRect, ok := tt.Find("Google Chrome")
	if !ok {
		t.Fatalf("missing Google Chrome group row")
	}
	tt.ClickAt(ui.Point{X: chromeRect.X + chromeRect.W/2, Y: chromeRect.Y + chromeRect.H/2})
	tt.Frame()
	if !tt.HasText("Google Chrome Helper (Renderer)") {
		t.Fatalf("expected Google Chrome Helper (Renderer) after expanding group")
	}
}

func TestResourcesInlineInspectorParentJumpAndForceQuit(t *testing.T) {
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })

	a := NewApp()
	a.Snapshot = calmSnapshot()
	a.Resources = sampleResourcesSnapshot(time.Unix(1_000_000, 0), 10, true)
	a.ReadProcessDetail = func(pid int, done func(sysmon.ProcessDetail)) {
		done(sysmon.ProcessDetail{PID: pid, CWD: "/Users/dev/moduix", Threads: 18})
	}
	a.router.Push(resourcesPage)

	tt := ui.NewTester(a.View, 1280, 1080)
	a.NotifyAll()
	tt.Advance(time.Second)

	// Click "node" row to open inline process inspector.
	nodeRect, ok := tt.Find("node")
	if !ok {
		t.Fatalf("missing node process row")
	}
	tt.ClickAt(ui.Point{X: nodeRect.X + nodeRect.W/2, Y: nodeRect.Y + nodeRect.H/2})
	tt.Frame()
	if a.resourcesSelectedPID != 48210 {
		t.Fatalf("expected selected PID 48210, got %d", a.resourcesSelectedPID)
	}
	for _, want := range []string{
		locales.ResourcesDetailBinary(),
		"/opt/homebrew/bin/node",
		locales.ResourcesDetailCwd(),
		"/Users/dev/moduix",
		"18",
		"gopls · 31042",
		locales.ResourcesDetailForceStop(),
	} {
		if !tt.HasText(want) {
			t.Fatalf("inline inspector missing %q", want)
		}
	}
	screenshot(t, tt, "resources-inspector")

	// Clicking "Force quit…" opens ops.ForceStopProcessPlan confirmation modal.
	if err := tt.Click(locales.ResourcesDetailForceStop()); err != nil {
		t.Fatalf("click force quit: %v", err)
	}
	tt.Frame()
	if a.op == nil || !a.op.open {
		t.Fatalf("expected Force quit to open confirmation modal")
	}
	if !strings.Contains(a.op.plan.Title, "48210") {
		t.Fatalf("unexpected force-stop plan title: %q", a.op.plan.Title)
	}
	a.op.open = false
	a.NotifyAll()
	tt.Frame()

	// Clicking parent link "gopls · 31042" jumps inspection to PID 31042.
	if err := tt.Click(locales.ResourcesDetailJumpParent()); err != nil {
		t.Fatalf("click parent jump: %v", err)
	}
	tt.Frame()
	if a.resourcesSelectedPID != 31042 {
		t.Fatalf("expected parent jump to select PID 31042, got %d", a.resourcesSelectedPID)
	}
}

func TestResourcesNetworkAndInteractiveCategoryFilter(t *testing.T) {
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })

	a := NewApp()
	a.Snapshot = calmSnapshot()
	a.Resources = sampleResourcesSnapshot(time.Unix(1_000_000, 0), 10, true)
	a.router.Push(resourcesPage)

	tt := ui.NewTester(a.View, 1280, 1080)
	a.NotifyAll()
	tt.Advance(time.Second)

	// Network card renders live Down/Up rates and session totals.
	for _, want := range []string{
		locales.ResourcesNetCardTitle(),
		"2.4 MB/s",
		"410 KB/s",
	} {
		if !tt.HasText(want) {
			t.Fatalf("Network card missing %q", want)
		}
	}

	// Clicking "Editors & LSP" row in Dev stack card filters process table to Editors only.
	if err := tt.Click(locales.ResourcesDevCatEditors()); err != nil {
		t.Fatalf("click Editors category row: %v", err)
	}
	tt.Frame()
	if a.resourcesProcCatFilter != sysmon.CatEditorLSP {
		t.Fatalf("expected category filter CatEditorLSP, got %v", a.resourcesProcCatFilter)
	}
	if !tt.HasText("gopls") || tt.HasText("ollama runner") {
		t.Fatalf("expected only gopls visible under Editors filter")
	}
	if !tt.HasText(locales.ResourcesFilterClear()) {
		t.Fatalf("expected Clear filter button when category filter is active")
	}

	// Clicking Clear filter restores all dev-stack processes.
	if err := tt.Click(locales.ResourcesFilterClear()); err != nil {
		t.Fatalf("click Clear filter: %v", err)
	}
	tt.Frame()
	if a.resourcesProcCatFilter != sysmon.CatOther || !tt.HasText("ollama runner") {
		t.Fatalf("expected ollama runner visible after clearing category filter")
	}

	// Clicking Memory KPI cell switches process sort to Memory desc.
	memKpi, ok := tt.AccessByRole(ui.RoleButton, locales.ResourcesKpiMemory())
	if !ok {
		t.Fatalf("missing Memory KPI button")
	}
	tt.ClickAt(ui.Point{X: memKpi.Bounds.X + memKpi.Bounds.W/2, Y: memKpi.Bounds.Y + memKpi.Bounds.H/2})
	tt.Frame()
	if a.resourcesProcSort.column != "mem" || !a.resourcesProcSort.desc {
		t.Fatalf("expected Memory KPI click to sort by mem desc, got %+v", a.resourcesProcSort)
	}
}

func TestResolveProcessVisual(t *testing.T) {
	cases := []struct {
		name      string
		proc      sysmon.ProcessInfo
		wantSlug  string
		wantGroup string
		wantIcon  string
	}{
		{
			name: "chrome helper groups under Google Chrome",
			proc: sysmon.ProcessInfo{
				Name: "Google Chrome Helper (GPU)",
				Path: "/Applications/Google Chrome.app/Contents/Frameworks/Google Chrome Framework.framework/Helpers/Google Chrome Helper (GPU).app/Contents/MacOS/Google Chrome Helper (GPU)",
				Own:  true,
			},
			wantSlug:  "googlechrome",
			wantGroup: "Google Chrome",
		},
		{
			name: "node running Vite upgrades icon to Vite",
			proc: sysmon.ProcessInfo{
				Name:     "node",
				Path:     "/opt/homebrew/bin/node",
				Badge:    "Vite",
				Category: sysmon.CatDevServer,
				Own:      true,
			},
			wantSlug:  "vite",
			wantGroup: "Node.js",
		},
		{
			name: "gopls resolves Go icon",
			proc: sysmon.ProcessInfo{
				Name:     "gopls",
				Path:     "/Users/dev/go/bin/gopls",
				Category: sysmon.CatEditorLSP,
				Own:      true,
			},
			wantSlug:  "go",
			wantGroup: "Go",
		},
		{
			name: "kube-apiserver resolves Kubernetes icon",
			proc: sysmon.ProcessInfo{
				Name: "kube-apiserver",
				Path: "/usr/local/bin/kube-apiserver",
			},
			wantSlug:  "kubernetes",
			wantGroup: "Kubernetes",
		},
		{
			name: "Hearth resolves flame icon",
			proc: sysmon.ProcessInfo{
				Name: "Hearth.exe",
				Path: `C:\Users\dev\Desktop\Hearth.exe`,
				Own:  true,
			},
			wantIcon:  "flame",
			wantGroup: "Hearth",
		},
		{
			name: "PowerShell resolves terminal icon",
			proc: sysmon.ProcessInfo{
				Name: "powershell.exe",
				Path: `C:\Windows\System32\WindowsPowerShell\v1.0\powershell.exe`,
				Own:  true,
			},
			wantIcon:  "terminal",
			wantGroup: "powershell.exe",
		},
		{
			name: "file manager resolves folder-open icon",
			proc: sysmon.ProcessInfo{
				Name: "nautilus",
				Path: "/usr/bin/nautilus",
				Own:  true,
			},
			wantIcon:  "folder-open",
			wantGroup: "nautilus",
		},
		{
			name: "Linux desktop shell resolves layout-dashboard icon",
			proc: sysmon.ProcessInfo{
				Name: "gnome-shell",
				Path: "/usr/bin/gnome-shell",
				Own:  true,
			},
			wantIcon:  "layout-dashboard",
			wantGroup: "gnome-shell",
		},
		{
			name: "system process falls back to settings icon",
			proc: sysmon.ProcessInfo{
				Name: "WindowServer",
				Path: "/System/Library/PrivateFrameworks/SkyLight.framework/Resources/WindowServer",
				Own:  false,
			},
			wantIcon:  "settings",
			wantGroup: "WindowServer",
		},
		{
			name: "unknown user binary falls back to terminal or box",
			proc: sysmon.ProcessInfo{
				Name: "custom-daemon",
				Path: "/Users/dev/custom-daemon",
				Own:  true,
			},
			wantIcon:  "box",
			wantGroup: "custom-daemon",
		},
		{
			name: "uppercase Windows EXE strips suffix case-insensitively",
			proc: sysmon.ProcessInfo{
				Name: "NODE.EXE",
				Path: `C:\Program Files\nodejs\NODE.EXE`,
				Own:  true,
			},
			wantSlug:  "nodedotjs",
			wantGroup: "Node.js",
		},
		{
			name: "versioned node22 matches Node.js",
			proc: sysmon.ProcessInfo{
				Name: "node22",
				Path: "/opt/homebrew/bin/node22",
				Own:  true,
			},
			wantSlug:  "nodedotjs",
			wantGroup: "Node.js",
		},
		{
			name: "python3.13 matches Python",
			proc: sysmon.ProcessInfo{
				Name: "python3.13",
				Path: "/usr/bin/python3.13",
				Own:  true,
			},
			wantSlug:  "python",
			wantGroup: "Python",
		},
		{
			name: "pythonista does not falsely match Python",
			proc: sysmon.ProcessInfo{
				Name: "pythonista",
				Path: "/Users/dev/bin/pythonista",
				Own:  true,
			},
			wantIcon:  "box",
			wantGroup: "pythonista",
		},
		{
			name: "generic electron does not falsely get VS Code icon",
			proc: sysmon.ProcessInfo{
				Name: "Electron",
				Path: "/Users/dev/my-app/Electron",
				Own:  true,
			},
			wantIcon:  "box",
			wantGroup: "Electron",
		},
		{
			name: "arch and archive do not falsely match Arc browser",
			proc: sysmon.ProcessInfo{
				Name: "archd",
				Path: "/Users/dev/archive/archd",
				Own:  true,
			},
			wantIcon:  "box",
			wantGroup: "archd",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			vis := resolveProcessVisual(tc.proc)
			if vis.logoSlug != tc.wantSlug {
				t.Errorf("logoSlug = %q, want %q", vis.logoSlug, tc.wantSlug)
			}
			if tc.wantIcon != "" && vis.lucide != tc.wantIcon {
				t.Errorf("lucide = %q, want %q", vis.lucide, tc.wantIcon)
			}
			if vis.groupName != tc.wantGroup {
				t.Errorf("groupName = %q, want %q", vis.groupName, tc.wantGroup)
			}
		})
	}
}

func TestProcessVisualSlugsExist(t *testing.T) {
	seen := map[string]struct{}{}
	check := func(slug, source string) {
		if slug == "" {
			return
		}
		if _, ok := seen[slug]; ok {
			return
		}
		seen[slug] = struct{}{}
		if _, ok := loadIcon("logo/" + slug); !ok {
			t.Errorf("missing embedded logo resources/icons/logo/%s.svg referenced by %s", slug, source)
		}
	}
	for _, r := range processBrandRules {
		check(r.slug, "processBrandRules:"+r.match)
	}
	for k, r := range exactBinaryBrands {
		check(r.slug, "exactBinaryBrands:"+k)
	}
	for _, badge := range []string{"vite", "next.js", "astro", "nuxt", "svelte", "expo", "rsbuild"} {
		check(matchFrameworkLogo(sysmon.ProcessInfo{Badge: badge}), "matchFrameworkLogo:"+badge)
	}
	check("go", "resolveProcessVisual:go")
}

func TestResourcesRegressions(t *testing.T) {
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })

	a := NewApp()
	a.Snapshot = calmSnapshot()
	snap := sampleResourcesSnapshot(time.Unix(1_000_000, 0), 10, true)
	// Give node both an HTTP port (duplicated) and a non-HTTP database port.
	snap.Processes[0].Ports = []string{"7007", "5432", "7007"}
	a.Resources = snap
	a.ReadProcessDetail = func(pid int, done func(sysmon.ProcessDetail)) {
		done(sysmon.ProcessDetail{PID: pid, CWD: "/Users/dev/moduix", Threads: 12})
	}
	a.router.Push(resourcesPage)

	tt := ui.NewTester(a.View, 1280, 1080)
	a.NotifyAll()
	tt.Advance(time.Second)

	// 1. Switching from Dev-stack category filter to All tab clears resourcesProcCatFilter.
	if err := tt.Click(locales.ResourcesDevCatEditors()); err != nil {
		t.Fatalf("click Editors category: %v", err)
	}
	tt.Frame()
	if a.resourcesProcCatFilter != sysmon.CatEditorLSP {
		t.Fatalf("expected CatEditorLSP filter, got %v", a.resourcesProcCatFilter)
	}
	if err := tt.Click(locales.ResourcesProcsFilterAll()); err != nil {
		t.Fatalf("click All filter: %v", err)
	}
	tt.Frame()
	if a.resourcesProcTab != 1 || a.resourcesProcCatFilter != sysmon.CatOther {
		t.Fatalf("switching to All tab must clear category filter: tab=%d cat=%v", a.resourcesProcTab, a.resourcesProcCatFilter)
	}

	// 2. Inline inspector renders HTTP port :7007 as button, non-HTTP :5432 as non-clickable text.
	nodeBtn, ok := tt.AccessByRole(ui.RoleButton, "node")
	if !ok {
		t.Fatalf("expected accessible ButtonBase for process row 'node'")
	}
	tt.ClickAt(ui.Point{X: nodeBtn.Bounds.X + nodeBtn.Bounds.W/2, Y: nodeBtn.Bounds.Y + nodeBtn.Bounds.H/2})
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleButton, locales.ResourcesDetailOpenPort("7007")); !ok {
		t.Fatalf("expected HTTP port :7007 to render as clickable open-port button")
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, locales.ResourcesDetailOpenPort("5432")); ok {
		t.Fatalf("non-HTTP port :5432 must not render as open-in-browser button")
	}
	if !tt.HasText(":5432") {
		t.Fatalf("non-HTTP port :5432 should still be visible as a static chip")
	}

	// 3. Closing inspector via × clears both PID and cached ProcessDetail.
	if err := tt.Click(locales.ResourcesDetailClose()); err != nil {
		t.Fatalf("click close inspector: %v", err)
	}
	tt.Frame()
	if a.resourcesSelectedPID != 0 || a.resourcesProcDetail.PID != 0 || a.resourcesProcDetail.CWD != "" {
		t.Fatalf("closing inspector must clear selected PID and cached detail: pid=%d detail=%+v", a.resourcesSelectedPID, a.resourcesProcDetail)
	}

	// 4. Formatter boundary rollovers never emit "1024 MB" or "1000 KB/s".
	if got := formatResourcesMem(1024*1024*1024 - 100*1024); got != "1 GB" {
		t.Errorf("formatResourcesMem(near 1 GiB) = %q, want %q", got, "1 GB")
	}
	if got := formatResourcesDisk(2500); got != "2 KB" && got != "3 KB" {
		t.Errorf("formatResourcesDisk(2500) = %q, want KB unit", got)
	}
	if got := formatRate(999_900); got != "1.0 MB/s" {
		t.Errorf("formatRate(999_900) = %q, want %q", got, "1.0 MB/s")
	}
}
