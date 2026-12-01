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
		Processes: []sysmon.ProcessInfo{
			{
				PID:      48210,
				Name:     "node",
				Path:     filepath.FromSlash("/opt/homebrew/bin/node"),
				Detail:   "storybook :7007",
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
				Name:     "gopls",
				Path:     filepath.FromSlash("/Users/dev/go/bin/gopls"),
				Detail:   "language server",
				Own:      true,
				CPU:      8.2,
				MemBytes: 1100 * 1024 * 1024,
				Category: sysmon.CatEditorLSP,
				Badge:    "LSP",
				Project:  "hearth",
			},
			{
				PID:      22410,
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
			a.Resources = sampleResourcesSnapshot(time.Now(), tc.coreCount, tc.hybrid)
			a.router.Push(resourcesPage)

			tt := ui.NewTester(a.View, tc.width, tc.height)
			if tc.dark {
				tt.SetDark(true)
			}
			tt.Advance(time.Second)

			for _, want := range []string{
				locales.ResourcesTitle(),
				locales.ResourcesPollingActive(),
				locales.ResourcesRange1m(),
				locales.ResourcesRange1h(),
				locales.ResourcesRange12h(),
				locales.ResourcesCpuCardTitle(),
				locales.ResourcesMemoryCardTitle(),
				locales.ResourcesDiskCardTitle(),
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
	a.Resources = sampleResourcesSnapshot(time.Now(), 10, true)
	refreshCalls := 0
	lastIncludeProcs := false
	a.RefreshResources = func(includeProcesses bool) {
		refreshCalls++
		lastIncludeProcs = includeProcesses
	}
	a.router.Push(resourcesPage)

	tt := ui.NewTester(a.View, 1280, 1080)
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
	tt.Move(pollRest.Bounds.X+pollRest.Bounds.W/2, pollRest.Bounds.Y+pollRest.Bounds.H/2)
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
		tt.ClickAt(seg.Bounds.X+seg.Bounds.W/2, seg.Bounds.Y+seg.Bounds.H/2)
		tt.Frame()
		if a.resourcesChartRange != tc.mode || !tt.HasText(tc.want) {
			t.Fatalf("expected range mode %d with axis tick %q; got mode=%d", tc.mode, tc.want, a.resourcesChartRange)
		}
	}

	// 3. Process filter: Dev stack hides WindowServer, All shows it.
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
	// System/non-owned WindowServer renders a disabled Stop button (never actionable).
	if b, ok := tt.AccessByRole(ui.RoleButton, locales.ResourcesProcsStopTooltip("WindowServer")); !ok || !b.Disabled {
		t.Fatalf("system/non-owned process must render a disabled Stop button, got ok=%v info=%+v", ok, b)
	}

	// 4. Stopping an owned user process opens confirmation plan dialog (never stops immediately).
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
	tt.Frame()

	// 5. Clicking Cleanup CTA inside Disk card navigates to cleanupPage.
	cleanupBtn, ok := tt.AccessByRole(ui.RoleButton, locales.CleanupTitle())
	if !ok {
		t.Fatalf("missing Disk cleanup CTA button")
	}
	tt.ClickAt(cleanupBtn.Bounds.X+cleanupBtn.Bounds.W/2, cleanupBtn.Bounds.Y+cleanupBtn.Bounds.H/2)
	tt.Frame()
	if a.router.Path() != cleanupPage {
		t.Fatalf("expected navigation to %q, got %q", cleanupPage, a.router.Path())
	}
}

func TestTrayPopoverResourcesSection(t *testing.T) {
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })

	now := time.Now()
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

	tt := ui.NewTester(func(c *ui.Context) {
		a.TrayPopoverView(c, act)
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
	tt.Frame()
	if tt.HasText(locales.TrayPopoverResourcesLink()) {
		t.Fatalf("expected Resources section hidden when traySectionResources is in TrayHiddenSections")
	}

	// Loading state when Resources == nil and ResourcesRefreshing == true.
	a.TrayHiddenSections = nil
	a.Resources = nil
	act.Resources = nil
	a.ResourcesRefreshing = true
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

			now := time.Now()
			a := NewApp()
			a.Locale = l
			a.Snapshot = calmSnapshot()
			a.Resources = sampleResourcesSnapshot(now, 10, true)
			a.router.Push(resourcesPage)

			tt := ui.NewTester(a.View, 1280, 820)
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
			tt.Move(midX, r50.Y+r50.H/2)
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
			tipR, ok := tt.Find(wantTip)
			if !ok {
				t.Fatalf("missing chart hover tooltip %q; texts=%q", wantTip, tt.Texts())
			}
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

	now := time.Now()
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

	tt := ui.NewTester(func(c *ui.Context) {
		a.TrayPopoverView(c, act)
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
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleButton, locales.PortsOpenBrowser()); ok {
		t.Fatalf("inspector-only port :9229 must not expose open-in-browser action")
	}
}

func TestTrayPopoverUnifiedScrollKeepsFooterVisibleAndLocalizedUnits(t *testing.T) {
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	i18n.SetLocaleFunc(func() string { return "ru" })

	now := time.Now()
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

	tt := ui.NewTester(func(c *ui.Context) {
		a.TrayPopoverView(c, act)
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
	popTT := ui.NewTester(func(c *ui.Context) {
		a.TrayPopoverView(c, TrayPopoverActions{
			Resources:       a.Resources,
			OnOpenHearth:    func() {},
			OnOpenPorts:     func() {},
			OnOpenResources: func() {},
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
	now := time.Now().Truncate(time.Second)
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
	pts := selectCPUHistoryPoints(snap, resourcesRange1m, spec)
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
