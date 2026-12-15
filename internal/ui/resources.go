package ui

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/chart"

	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/sysmon"
	"github.com/Blinks44/hearth/locales"
)

const resourcesPage = "/system/resources"

func (a *App) resourcesView(p page) {
	hasData := ui.NewMemo(func() bool {
		a.readResources()
		return a.Resources != nil
	})

	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
		ui.DynamicOn(func() string {
			a.readResources()
			subtitle := p.subtitle()
			if a.Resources != nil {
				if meta := a.resourcesMetaLine(a.Resources); meta != "" {
					subtitle = meta
				}
			}
			return subtitle
		}, func(subtitle string) {
			a.headerWith(p.title(), subtitle, headerExtras{
				after: func() {
					a.resourcesHeaderActions()
				},
			})
		})

		ui.Show(hasData.Get, func() {
			a.canvasScroll("resources-scroll", func() {
				ui.Column().Style(style.Padding(22, 28, 28, 28), style.Gap(16)).Children(func() {
					a.resourcesTopRow()
					columns(14, func() {
						a.resourcesCPUCard()
						a.resourcesProcessesCard()
					}, func() {
						a.resourcesMemoryCard()
						a.resourcesDiskCard()
						a.resourcesNetworkCard()
						a.resourcesDevStackCard()
					})
				})
			})
		}, func() {
			ui.Column().Key("resources-loading").Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center), style.Gap(10), style.Padding(0, 28)).Children(func() {
				ui.Icon(Icon("activity")).Style(style.Width(28), style.Height(28), style.TextColor(pal.TextFaint))
				ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
					ui.Show(func() bool {
						a.readResources()
						return a.ResourcesRefreshing
					}, func() {
						ui.Spinner().Style(style.Width(14), style.Height(14), style.TextColor(style.Palette.TextMuted))
					})
					ui.Text(locales.ResourcesLoading()).Style(style.TextColor(style.Palette.TextMuted))
				})
			})
		})
	})
}

func (a *App) resourcesMetaLine(snap *sysmon.Snapshot) string {
	var metaParts []string
	if snap.CPU.Model != "" {
		metaParts = append(metaParts, snap.CPU.Model)
	}
	if len(snap.CPU.Cores) > 0 {
		metaParts = append(metaParts, locales.ResourcesCoresCount(len(snap.CPU.Cores)))
	}
	if snap.Memory.Total > 0 {
		metaParts = append(metaParts, formatResourcesMem(snap.Memory.Total))
	}
	if a.OS != "" {
		metaParts = append(metaParts, a.OS)
	}
	return strings.Join(metaParts, " · ")
}

func (a *App) resourcesHeaderActions() {
	paused := func() bool {
		a.readResources()
		return a.ResourcesPaused
	}
	pollLabel := func() string {
		if paused() {
			return locales.ResourcesPollingPaused()
		}
		return locales.ResourcesPollingActive()
	}
	headerPollingToggle("resources-polling-toggle", paused, pollLabel, pollLabel, locales.ResourcesPollingTooltip(), func() {
		a.ResourcesPaused = !a.ResourcesPaused
		a.NotifyResources()
		if !a.ResourcesPaused && a.RefreshResources != nil && !a.ResourcesRefreshing {
			a.RefreshResources(true)
		}
	})

	// Manual refresh button.
	headerRefreshButton("resources-refresh", locales.ResourcesRefresh(), func() bool {
		a.readResources()
		return a.ResourcesRefreshing
	}, a.RefreshResources == nil, func() {
		if a.RefreshResources != nil {
			a.RefreshResources(true)
		}
	})
}

func (a *App) resourcesTopRow() {
	cpuDot := func() style.Color {
		a.readResources()
		if a.Resources != nil && a.Resources.CPU.Total >= 90 {
			return style.Palette.Danger
		}
		return Accent
	}
	cpuVal := func() string {
		a.readResources()
		if a.Resources == nil {
			return "0%"
		}
		return fmt.Sprintf("%.0f%%", math.Round(a.Resources.CPU.Total))
	}
	cpuSub := func() string {
		a.readResources()
		if a.Resources == nil {
			return ""
		}
		cpu := a.Resources.CPU
		if cpu.HasHybrid {
			return fmt.Sprintf("P %.0f%% · E %.0f%%", math.Round(cpu.PerfPercent), math.Round(cpu.EffPercent))
		}
		return fmt.Sprintf("%s · %s",
			locales.ResourcesCpuUser(int(math.Round(cpu.User))),
			locales.ResourcesCpuSys(int(math.Round(cpu.System))),
		)
	}

	memDot := func() style.Color {
		a.readResources()
		if a.Resources == nil {
			return style.Palette.Success
		}
		return resourcesPressureColor(a.Resources.Memory.Pressure)
	}
	memVal := func() string {
		a.readResources()
		if a.Resources == nil {
			return "—"
		}
		return formatResourcesMem(a.Resources.Memory.Used)
	}
	memSub := func() string {
		a.readResources()
		if a.Resources == nil {
			return ""
		}
		mem := a.Resources.Memory
		return fmt.Sprintf("%.0f%% · %s", math.Round(mem.UsedPercent), resourcesPressureLabel(mem.Pressure))
	}

	diskDot := func() style.Color {
		a.readResources()
		if a.Resources == nil {
			return style.Palette.Success
		}
		return resourcesPressureColor(resourcesDiskPressure(a.Resources.Disk.UsedPercent))
	}
	diskVal := func() string {
		a.readResources()
		if a.Resources == nil || a.Resources.Disk.Total == 0 {
			return "—"
		}
		return formatResourcesDisk(a.Resources.Disk.Free)
	}
	diskSub := func() string {
		a.readResources()
		if a.Resources == nil || a.Resources.Disk.Total == 0 {
			return "—"
		}
		return locales.ResourcesFreeOf(formatResourcesDisk(a.Resources.Disk.Total))
	}

	devVal := func() string {
		a.readResources()
		if a.Resources == nil {
			return "—"
		}
		return formatResourcesMem(a.Resources.DevStack.MemBytes)
	}
	devSub := func() string {
		a.readResources()
		if a.Resources == nil {
			return ""
		}
		dev := a.Resources.DevStack
		return locales.ResourcesDevStackSub(int(math.Round(dev.CPUPercent)), dev.ProcessCount)
	}

	kpiStrip(func() {
		resourcesKpiCell("cpu", cpuDot, locales.ResourcesKpiCpu(), cpuVal, cpuSub, func() {
			a.resourcesProcSort = tableSort{column: "cpu", desc: true}
			a.NotifyResources()
		})
		resourcesKpiCell("mem", memDot, locales.ResourcesKpiMemory(), memVal, memSub, func() {
			a.resourcesProcSort = tableSort{column: "mem", desc: true}
			a.NotifyResources()
		})
		resourcesKpiCell("disk", diskDot, locales.ResourcesKpiDisk(), diskVal, diskSub, func() {
			a.router.Push(cleanupPage)
		})
		resourcesKpiCell("dev", func() style.Color { return pal.Info }, locales.ResourcesKpiDevStack(), devVal, devSub, func() {
			a.resourcesProcTab = 0
			a.resourcesProcCatFilter = sysmon.CatOther
			a.NotifyResources()
		})
	})
}

func resourcesKpiCell(key string, dot func() style.Color, label string, value, caption func() string, onClick func()) {
	btn := ui.ButtonBase().Key("resources-kpi:"+key).Style(
		style.Direction(style.Vertical), style.Align(style.Stretch), style.Justify(style.Start),
		style.MinWidth(148), style.Grow(1), style.Basis(0), style.Gap(3), style.Padding(8, 14),
		style.Background(style.Palette.Background),
		style.Hover(style.Background(pal.RowHover)),
		stateCardMotion,
	).Label(label).OnClick(onClick)
	btn.Children(func() {
		ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
			ui.Box().Style(style.Width(6.5), style.Height(6.5), style.Radius(3.25), style.Background(dot), style.NoShrink(true), colorFade)
			clipped(label).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
		})
		ui.Row().Style(style.Gap(7), style.Align(style.Baseline), style.MinWidth(0)).Children(func() {
			clippedTip(value, "", 14.5, 600).Style(style.NoShrink(true)).ContentTransition(numericTransition)
			clippedTip(caption, "", 11, 0).Style(style.TextColor(pal.TextFaint), style.Grow(1), style.MinWidth(0))
		})
	})
}

const (
	resourcesRange1m  = 0
	resourcesRange1h  = 1
	resourcesRange12h = 2
)

var (
	cpuRangeSegmentStyle = style.Of(
		style.Position(style.Relative),
		style.Height(22), style.Padding(0, 8), style.Radius(6),
		style.Align(style.Center), style.Justify(style.Center),
		style.TextColor(style.Palette.TextMuted),
		style.Hover(style.TextColor(style.Palette.Text)),
		colorFade,
	)

	cpuRangePillStyle = style.Of(
		style.Radius(6),
		style.Background(style.Palette.Background),
		style.BorderWidth(1),
		style.BorderColor(pal.Divider),
	)
)

func (a *App) resourcesCPUCard() {
	rangeSig := boundSignal(func() int {
		a.readResources()
		return a.resourcesChartRange
	}, func(v int) {
		a.resourcesChartRange = v
		a.resourcesChartHover = -1
		a.NotifyResources()
	})
	hoverSig := boundSignal(func() int {
		a.readResources()
		return a.resourcesChartHover
	}, func(v int) {
		a.resourcesChartHover = v
		a.NotifyResources()
	})

	ui.Column().Key("resources-cpu-card").Style(style.Radius(12), style.Overflow(style.Clip), style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(pal.Divider)).Children(func() {
		// Card header: title + total % + thermal badge + right range selector (1m / 1h / 12h).
		ui.Row().Style(style.Padding(14, 16, 4, 16), style.Gap(8), style.Align(style.Center), style.Wrap(true)).Children(func() {
			ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Grow(1), style.MinWidth(0)).Children(func() {
				ui.Text(locales.ResourcesCpuCardTitle()).Style(style.FontSize(14), style.FontWeight(600), style.SingleLine(true))
				ui.Text(func() string {
					a.readResources()
					if a.Resources == nil {
						return "0%"
					}
					return fmt.Sprintf("%.0f%%", math.Round(a.Resources.CPU.Total))
				}).Style(style.Font(FontMono), style.FontSize(14), style.FontWeight(600), style.TextColor(Accent), style.MinWidth(34), style.SingleLine(true)).ContentTransition(numericTransition)
				ui.DynamicOn(func() sysmon.ThermalState {
					a.readResources()
					if a.Resources == nil {
						return sysmon.ThermalUnknown
					}
					return a.Resources.CPU.Thermal
				}, func(st sysmon.ThermalState) {
					if st != sysmon.ThermalUnknown {
						resourcesThermalPill(st)
					}
				})
			})
			rangeLabels := []string{
				locales.ResourcesRange1m(),
				locales.ResourcesRange1h(),
				locales.ResourcesRange12h(),
			}
			seg := ui.SegmentedBase(rangeSig)
			seg.Group.Key("resources-cpu-range").Style(
				style.Gap(2), style.Padding(2), style.Radius(8), style.Background(pal.Subtle),
				style.BorderWidth(1), style.BorderColor(pal.Line), style.NoShrink(true),
			).Children(func() {
				for i, lbl := range rangeLabels {
					idx := i
					active := func() bool { return rangeSig.Get() == idx }
					seg.Segment().Style(
						cpuRangeSegmentStyle,
						style.When(active, cpuRangePillStyle, style.TextColor(style.Palette.Text)),
					).Label(lbl).Children(func() {
						ui.Text(lbl).Style(style.FontSize(11), style.SingleLine(true))
					})
				}
			})
		})

		// Subtle legend sub-row: User / Sys / Load.
		ui.Row().Style(style.Padding(0, 16, 6, 16), style.Gap(10), style.Align(style.Center), style.Wrap(true)).Children(func() {
			resourcesLegendDot(Accent, func() string {
				a.readResources()
				if a.Resources == nil {
					return locales.ResourcesCpuUser(0)
				}
				return locales.ResourcesCpuUser(int(math.Round(a.Resources.CPU.User)))
			})
			resourcesLegendDot(style.Palette.Warning, func() string {
				a.readResources()
				if a.Resources == nil {
					return locales.ResourcesCpuSys(0)
				}
				return locales.ResourcesCpuSys(int(math.Round(a.Resources.CPU.System)))
			})
			ui.Show(func() bool {
				a.readResources()
				return a.Resources != nil && a.Resources.CPU.HasLoadAvg
			}, func() {
				ui.Box().Style(style.Grow(1), style.MinWidth(0), style.Height(1))
				ui.Text(func() string {
					a.readResources()
					if a.Resources == nil {
						return ""
					}
					return locales.ResourcesCpuLoad(formatDecimal(a.Resources.CPU.Load1, 2))
				}).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint), style.SingleLine(true))
			})
		})

		// Multi-range CPU history area + line chart.
		a.resourcesCPUChart(rangeSig, hoverSig)

		// Per-core utilization capsules (adaptive to any logical core count).
		type coreGridKey struct {
			count     int
			hasHybrid bool
			perfCores int
			effCores  int
		}
		ui.DynamicOn(func() coreGridKey {
			a.readResources()
			if a.Resources == nil {
				return coreGridKey{}
			}
			cpu := a.Resources.CPU
			return coreGridKey{
				count:     len(cpu.Cores),
				hasHybrid: cpu.HasHybrid,
				perfCores: cpu.PerfCores,
				effCores:  cpu.EffCores,
			}
		}, func(k coreGridKey) {
			if k.count > 0 {
				a.resourcesCoreGrid(k.count, k.hasHybrid, k.perfCores, k.effCores)
			}
		})
	})
}

type cpuChartRangeSpec struct {
	windowSec   float64
	maxGapSec   float64
	fallbackDt  time.Duration
	bottomTicks []chart.Tick
}

func cpuChartRangeConfig(mode int) cpuChartRangeSpec {
	switch mode {
	case resourcesRange1h:
		return cpuChartRangeSpec{
			windowSec:  3600,
			maxGapSec:  35,
			fallbackDt: 10 * time.Second,
			bottomTicks: []chart.Tick{
				{At: 0, Label: locales.ResourcesCpuMinAgo(60)},
				{At: 0.25, Label: locales.ResourcesCpuMinAgo(45)},
				{At: 0.5, Label: locales.ResourcesCpuMinAgo(30)},
				{At: 0.75, Label: locales.ResourcesCpuMinAgo(15)},
				{At: 1, Label: locales.ResourcesCpuNow()},
			},
		}
	case resourcesRange12h:
		return cpuChartRangeSpec{
			windowSec:  12 * 3600,
			maxGapSec:  210,
			fallbackDt: time.Minute,
			bottomTicks: []chart.Tick{
				{At: 0, Label: locales.ResourcesCpuHourAgo(12)},
				{At: 0.25, Label: locales.ResourcesCpuHourAgo(9)},
				{At: 0.5, Label: locales.ResourcesCpuHourAgo(6)},
				{At: 0.75, Label: locales.ResourcesCpuHourAgo(3)},
				{At: 1, Label: locales.ResourcesCpuNow()},
			},
		}
	default:
		return cpuChartRangeSpec{
			windowSec:  60,
			maxGapSec:  15,
			fallbackDt: 2 * time.Second,
			bottomTicks: []chart.Tick{
				{At: 0, Label: locales.ResourcesCpuSecAgo(60)},
				{At: 0.25, Label: locales.ResourcesCpuSecAgo(45)},
				{At: 0.5, Label: locales.ResourcesCpuSecAgo(30)},
				{At: 0.75, Label: locales.ResourcesCpuSecAgo(15)},
				{At: 1, Label: locales.ResourcesCpuNow()},
			},
		}
	}
}

func selectCPUHistoryPoints(snap *sysmon.Snapshot, mode int, spec cpuChartRangeSpec, now time.Time) []sysmon.HistoryPoint {
	var raw []sysmon.HistoryPoint
	switch mode {
	case resourcesRange1h:
		raw = snap.History1h
	case resourcesRange12h:
		raw = snap.History12h
	default:
		raw = snap.History
	}
	if len(raw) == 0 && len(snap.History) > 0 {
		raw = snap.History
	}
	if len(raw) == 0 {
		at := snap.Taken
		if at.IsZero() {
			at = now
		}
		return []sysmon.HistoryPoint{
			{At: at.Add(-spec.fallbackDt), Total: snap.CPU.Total, User: snap.CPU.User, System: snap.CPU.System},
			{At: at, Total: snap.CPU.Total, User: snap.CPU.User, System: snap.CPU.System},
		}
	}

	lastAt := raw[len(raw)-1].At
	if lastAt.IsZero() {
		return slices.Clone(raw)
	}
	cutoff := lastAt.Add(-time.Duration(spec.windowSec * float64(time.Second)))

	firstIdx := -1
	for i, pt := range raw {
		if pt.At.IsZero() || !pt.At.Before(cutoff) {
			firstIdx = i
			break
		}
	}
	if firstIdx < 0 {
		firstIdx = len(raw) - 1
	}

	pts := make([]sysmon.HistoryPoint, 0, len(raw)-firstIdx+1)
	// Smoothly interpolate a boundary point right at x = 0 when a prior sample
	// exists within maxGapSec so the left edge slides out instead of jumping.
	if firstIdx > 0 && !raw[firstIdx-1].At.IsZero() && !raw[firstIdx].At.IsZero() {
		prev := raw[firstIdx-1]
		next := raw[firstIdx]
		span := next.At.Sub(prev.At).Seconds()
		if span > 0 && span <= spec.maxGapSec && next.At.After(cutoff) {
			f := cutoff.Sub(prev.At).Seconds() / span
			pts = append(pts, sysmon.HistoryPoint{
				At:     cutoff,
				Total:  prev.Total + (next.Total-prev.Total)*f,
				User:   prev.User + (next.User-prev.User)*f,
				System: prev.System + (next.System-prev.System)*f,
			})
		}
	}
	pts = append(pts, raw[firstIdx:]...)
	if len(pts) == 1 {
		p0 := pts[0]
		pts = []sysmon.HistoryPoint{
			{At: p0.At.Add(-spec.fallbackDt), Total: p0.Total, User: p0.User, System: p0.System},
			p0,
		}
	}
	return pts
}

// normalizeTimeAxis maps sample timestamps into monotonically increasing [0, 1]
// X coordinates spanning windowSec up to the latest point.
func normalizeTimeAxis[T any](pts []T, at func(T) time.Time, windowSec float64, minStep float32) []float32 {
	n := len(pts)
	xs := make([]float32, n)
	if n == 0 {
		return xs
	}
	lastAt := at(pts[n-1])
	firstAt := at(pts[0])
	useTime := !lastAt.IsZero() && !firstAt.IsZero() && lastAt.After(firstAt)
	slots := float32(max(n-1, 1))
	for i, pt := range pts {
		var x float32
		if useTime {
			age := max(lastAt.Sub(at(pt)).Seconds(), 0)
			x = float32(1.0 - age/windowSec)
		} else {
			x = float32(i) / slots
		}
		x = max(0, min(1, x))
		if i > 0 && x <= xs[i-1] {
			x = min(xs[i-1]+minStep, 1)
		}
		xs[i] = x
	}
	xs[n-1] = 1
	return xs
}

func splitCPUHistorySegments(pts []sysmon.HistoryPoint, maxGapSec float64) [][2]int {
	if len(pts) == 0 {
		return nil
	}
	var segs [][2]int
	start := 0
	for i := 1; i < len(pts); i++ {
		if !pts[i].At.IsZero() && !pts[i-1].At.IsZero() {
			if pts[i].At.Sub(pts[i-1].At).Seconds() > maxGapSec {
				segs = append(segs, [2]int{start, i})
				start = i
			}
		}
	}
	segs = append(segs, [2]int{start, len(pts)})
	return segs
}

func formatCPUHoverTip(ageSec int, pct int) string {
	if ageSec < 60 {
		return locales.ResourcesCpuHoverTip(max(ageSec, 1), pct)
	}
	mins := int(math.Round(float64(ageSec) / 60.0))
	if mins < 60 {
		return locales.ResourcesCpuHoverMinTip(mins, pct)
	}
	hrs := mins / 60
	rem := mins % 60
	if rem == 0 {
		return locales.ResourcesCpuHoverHourTip(hrs, pct)
	}
	return locales.ResourcesCpuHoverHourMinTip(hrs, rem, pct)
}

type cpuChartData struct {
	spec    cpuChartRangeSpec
	pts     []sysmon.HistoryPoint
	xs      []float32
	ysTotal []float32
	ysSys   []float32
	segs    [][2]int
}

func (a *App) resourcesCPUChart(rangeSig, hoverSig *ui.Signal[int]) {
	c := ui.Current()

	data := ui.NewMemo(func() *cpuChartData {
		a.readResources()
		mode := rangeSig.Get()
		spec := cpuChartRangeConfig(mode)
		snap := a.Resources
		if snap == nil {
			return &cpuChartData{spec: spec}
		}
		pts := selectCPUHistoryPoints(snap, mode, spec, c.Now())
		n := len(pts)
		xs := normalizeTimeAxis(pts, func(pt sysmon.HistoryPoint) time.Time { return pt.At }, spec.windowSec, 0.0005)
		ysTotal := make([]float32, n)
		ysSys := make([]float32, n)
		for i, pt := range pts {
			ysTotal[i] = float32(clampPct(pt.Total) / 100.0)
			ysSys[i] = float32(clampPct(pt.System) / 100.0)
		}
		segs := splitCPUHistorySegments(pts, spec.maxGapSec)
		return &cpuChartData{
			spec:    spec,
			pts:     pts,
			xs:      xs,
			ysTotal: ysTotal,
			ysSys:   ysSys,
			segs:    segs,
		}
	})

	leftTicks := []chart.Tick{
		{At: 0, Value: 0, Label: "0%"},
		{At: 0.5, Value: 50, Label: "50%"},
		{At: 1, Value: 100, Label: "100%"},
	}

	axes := chart.Axes{
		Gap: 6,
		Ticks: func(side chart.Side) []chart.Tick {
			switch side {
			case chart.Left:
				return leftTicks
			case chart.Bottom:
				return data.Get().spec.bottomTicks
			default:
				return nil
			}
		},
		Label: func(_ chart.Side, tk chart.Tick) {
			ui.Text(tk.Label).Style(style.NoWrap(true), style.Font(FontMono), style.FontSize(10), style.TextColor(pal.TextFaint))
		},
	}

	describe := func(i int) string {
		d := data.Get()
		if i < 0 || i >= len(d.pts) {
			return ""
		}
		pct := int(math.Round(d.pts[i].Total))
		if i == len(d.pts)-1 {
			return locales.ResourcesCpuHoverNow(pct)
		}
		sec := int(math.Round(d.pts[len(d.pts)-1].At.Sub(d.pts[i].At).Seconds()))
		if sec <= 0 {
			sec = int(d.spec.fallbackDt.Seconds()) * (len(d.pts) - 1 - i)
		}
		return formatCPUHoverTip(sec, pct)
	}

	ui.Box().Key("resources-cpu-chart-box").Style(style.Padding(4, 30, 12, 12)).Children(func() {
		chart.Plot(axes, func(area ui.Element) {
			for _, y := range []float32{0, 0.5, 1} {
				chart.RuleY(y, 1).Style(style.Background(pal.Line))
			}
			area.Draw(func(p *ui.Painter, r ui.Rect) {
				if r.W <= 2 || r.H <= 2 {
					return
				}
				d := data.Peek()
				for _, seg := range d.segs {
					s, e := seg[0], seg[1]
					if e-s < 2 {
						// Isolated point after a pause or sleep gap: render a clean dot
						// instead of connecting across missing time with a false step.
						px := r.X + d.xs[s]*r.W
						py := r.Y + (1-d.ysTotal[s])*r.H
						p.Fill(ui.Rect{X: px - 2.5, Y: py - 2.5, W: 5, H: 5}, Accent, 2.5)
						continue
					}
					sxs := d.xs[s:e]
					st := d.ysTotal[s:e]
					ss := d.ysSys[s:e]
					if totalArea := chart.Area(r, sxs, nil, st, chart.CurveMonotone); totalArea != nil {
						p.FillPathGradient(totalArea, ui.LinearGradient{
							From:  Accent.Alpha(0.24),
							To:    Accent.Alpha(0.02),
							Angle: 180,
						})
					}
					if sysArea := chart.Area(r, sxs, nil, ss, chart.CurveMonotone); sysArea != nil {
						p.FillPath(sysArea, style.Palette.Warning.Alpha(0.20))
					}
					if totalLine := chart.Line(r, sxs, st, chart.CurveMonotone); totalLine != nil {
						p.StrokePath(totalLine, 2, Accent)
					}
				}
			})
			ui.Effect(func() {
				_ = data.Get()
				area.Repaint()
			})

			chart.Select(area, chart.Selection{
				Index:    hoverSig,
				Xs:       func() []float32 { return data.Get().xs },
				Label:    locales.ResourcesCpuCardTitle(),
				Describe: describe,
			})
			type cpuHoverKey struct {
				idx int
				x   float32
				y   float32
				tip string
			}
			ui.DynamicOn(func() cpuHoverKey {
				i := hoverSig.Get()
				if i < 0 {
					return cpuHoverKey{idx: -1}
				}
				d := data.Get()
				if i >= len(d.pts) {
					return cpuHoverKey{idx: -1}
				}
				return cpuHoverKey{
					idx: i,
					x:   d.xs[i],
					y:   d.ysTotal[i],
					tip: describe(i),
				}
			}, func(k cpuHoverKey) {
				if k.idx < 0 {
					return
				}
				chart.RuleX(k.x, 1).Style(style.Background(pal.ControlBorder))
				chart.Point(k.x, k.y, 8, 8).Style(
					style.Radius(4), style.Background(Accent),
					style.BorderWidth(2), style.BorderColor(style.Palette.Background),
				)
				hAlign := style.Center
				if k.x < 0.22 {
					hAlign = style.Start
				} else if k.x > 0.78 {
					hAlign = style.End
				}
				vAlign := style.End
				yAnchor := k.y + 0.08
				if k.y > 0.72 {
					vAlign = style.Start
					yAnchor = k.y - 0.08
				}
				chart.Anchor(k.x, yAnchor, hAlign, vAlign, func() {
					ui.Text(k.tip).Key("resources-chart-tooltip").Style(
						style.NoWrap(true), style.Padding(3, 8), style.Radius(6),
						style.Background(style.Palette.Text), style.Font(FontMono),
						style.FontSize(10.5), style.FontWeight(500), style.TextColor(style.Palette.Background),
					)
				})
			})
		}).Key("resources-cpu-plot").Style(style.Height(124))
	})
}

// coreGridLayout computes balanced rows and visual metrics so any core count
// (2, 4, 8, 10, 16, 24, 32, 64+) fits cleanly without overflowing the card.
func coreGridLayout(total int) (rows, cols int, trackH, radius, gap float32, showLabels bool) {
	if total <= 0 {
		return 0, 0, 34, 6, 6, true
	}
	const maxPerRow = 16
	rows = (total + maxPerRow - 1) / maxPerRow
	cols = (total + rows - 1) / rows
	switch {
	case rows == 1 && cols <= 12:
		return rows, cols, 34, 6, 6, true
	case rows == 1:
		return rows, cols, 32, 5, 5, true
	case rows == 2:
		return rows, cols, 26, 5, 4, true
	default:
		return rows, cols, 20, 4, 4, false
	}
}

func (a *App) resourcesCoreGrid(coreCount int, hasHybrid bool, perfCores, effCores int) {
	rows, cols, trackH, radius, gap, showLabels := coreGridLayout(coreCount)
	var barEls []ui.Element

	ui.Column().Key("resources-cores").Style(style.BorderColor(pal.Line), style.Padding(12, 16, 14, 16), style.Gap(8), style.BorderWidth(1, 0, 0, 0)).Children(func() {
		ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Wrap(true)).Children(func() {
			ui.Text(locales.ResourcesCoresHeading(coreCount)).
				Style(style.FontSize(12), style.FontWeight(500), style.TextColor(style.Palette.TextMuted), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
			ui.Row().Style(style.Gap(10), style.Align(style.Center), style.NoShrink(true)).Children(func() {
				if hasHybrid {
					resourcesLegendDot(Accent, func() string {
						a.readResources()
						var pct float64
						if a.Resources != nil {
							pct = a.Resources.CPU.PerfPercent
						}
						return locales.ResourcesPerfCores(perfCores, int(math.Round(pct)))
					})
					resourcesLegendDot(Accent.Alpha(0.50), func() string {
						a.readResources()
						var pct float64
						if a.Resources != nil {
							pct = a.Resources.CPU.EffPercent
						}
						return locales.ResourcesEffCores(effCores, int(math.Round(pct)))
					})
				} else {
					ui.Text(func() string {
						a.readResources()
						var peak float64
						if a.Resources != nil {
							for _, core := range a.Resources.CPU.Cores {
								if core.Percent > peak {
									peak = core.Percent
								}
							}
						}
						return locales.ResourcesCoresPeak(int(math.Round(peak)))
					}).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint), style.SingleLine(true))
				}
			})
		})

		for r := range rows {
			start := r * cols
			end := min(start+cols, coreCount)
			ui.Row().Key("core-row-"+strconv.Itoa(r)).Style(style.Gap(gap), style.Align(style.End)).Children(func() {
				for idx := start; idx < end; idx++ {
					barEl := a.resourcesCoreCapsule(idx, trackH, radius, showLabels, coreCount <= 4)
					barEls = append(barEls, barEl)
				}
				// Pad the last row so column widths match previous rows.
				for pad := end - start; pad < cols; pad++ {
					ui.Box().Key("core-pad-"+strconv.Itoa(pad)).Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Height(1))
				}
			})
		}
	})

	ui.Effect(func() {
		a.readResources()
		for _, el := range barEls {
			el.Repaint()
		}
	})
}

func (a *App) resourcesCoreCapsule(slot int, trackH, radius float32, showLabel, capMaxWidth bool) ui.Element {
	coreAt := func() (sysmon.CoreUsage, bool) {
		if a.Resources == nil || slot >= len(a.Resources.CPU.Cores) {
			return sysmon.CoreUsage{}, false
		}
		return a.Resources.CPU.Cores[slot], true
	}
	keyIdx := slot
	if core, ok := coreAt(); ok {
		keyIdx = core.Index
	}

	col := ui.Column().Key("core-"+strconv.Itoa(keyIdx)).Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Gap(4), style.Align(style.Stretch)).Tooltip(func() string {
		a.readResources()
		core, ok := coreAt()
		if !ok {
			return ""
		}
		pct := clampPct(core.Percent)
		return fmt.Sprintf("%s: %.0f%% (%s, %s)",
			core.Label, math.Round(pct),
			locales.ResourcesCpuUser(int(math.Round(core.User))),
			locales.ResourcesCpuSys(int(math.Round(core.System))),
		)
	})
	if capMaxWidth {
		col.Style(style.MaxWidth(76))
	}
	var barEl ui.Element
	col.Children(func() {
		barEl = ui.Box().Style(style.Height(trackH), style.Radius(radius), style.Overflow(style.Clip), style.Background(pal.Muted)).
			Draw(func(p *ui.Painter, r ui.Rect) {
				core, ok := coreAt()
				if !ok {
					return
				}
				pct := clampPct(core.Percent)
				if r.W <= 0 || r.H <= 0 || pct <= 0.1 {
					return
				}
				h := float32(pct/100.0) * r.H
				if h < 3 {
					h = 3
				}
				if h > r.H {
					h = r.H
				}
				barR := ui.Rect{X: r.X, Y: r.Y + r.H - h, W: r.W, H: h}
				p.Fill(barR, coreCapsuleColor(core), min(radius, h/2))
			})
		if showLabel {
			ui.Text(func() string {
				a.readResources()
				if core, ok := coreAt(); ok {
					return core.Label
				}
				return ""
			}).Style(style.Font(FontMono), style.FontSize(10), style.TextColor(pal.TextFaint), style.TextAlign(style.Center), style.SingleLine(true))
		}
	})
	return barEl
}

func coreCapsuleColor(core sysmon.CoreUsage) style.Color {
	if core.Percent >= 90 {
		return style.Palette.Danger
	}
	if core.Kind == sysmon.CoreEfficiency {
		return Accent.Alpha(0.52)
	}
	return Accent
}

const (
	resourcesProcColToolWidth   = 136
	resourcesProcColCPUWidth    = 82
	resourcesProcColMemWidth    = 88
	resourcesProcColActionWidth = 26
	resourcesProcsDefaultRows   = 25
	resourcesProcsMaxRows       = 250
)

type groupedProc struct {
	info   sysmon.ProcessInfo
	visual processVisual
}

type processGroup struct {
	key      string
	name     string
	visual   processVisual
	procs    []groupedProc
	totalCPU float64
	totalMem uint64
	badge    string
	category sysmon.DevCategory
	project  string
	port     string
}

func (a *App) clearSelectedProcess() {
	a.resourcesSelectedPID = 0
	a.resourcesProcDetail = sysmon.ProcessDetail{}
	a.resourcesProcDetailLoading = false
	a.NotifyResources()
}

func sliceVisibleRows[T any](items []T, searching, showAll bool, isSelected func(T) bool) []T {
	limit := len(items)
	if !searching && !showAll && limit > resourcesProcsDefaultRows {
		limit = resourcesProcsDefaultRows
	} else if limit > resourcesProcsMaxRows {
		limit = resourcesProcsMaxRows
	}
	if limit >= len(items) {
		return items
	}
	visible := items[:limit]
	if isSelected == nil || slices.ContainsFunc(visible, isSelected) {
		return visible
	}
	for _, it := range items[limit:] {
		if isSelected(it) {
			out := make([]T, limit+1)
			copy(out, visible)
			out[limit] = it
			return out
		}
	}
	return visible
}

func (a *App) resourcesProcessesCard() {
	procTabSig := boundSignal(func() int {
		a.readResources()
		return a.resourcesProcTab
	}, func(v int) {
		a.resourcesProcTab = v
		if v == 1 {
			a.resourcesProcCatFilter = sysmon.CatOther
		}
		a.NotifyResources()
	})
	groupedSig := boundSignal(func() bool {
		a.readResources()
		return a.resourcesProcGrouped
	}, func(v bool) {
		a.resourcesProcGrouped = v
		a.NotifyResources()
	})
	querySig := boundSignal(func() string {
		a.readResources()
		return a.resourcesProcQuery
	}, func(v string) {
		a.resourcesProcQuery = v
		a.NotifyResources()
	})

	procCounts := func() (devCount, allCount int) {
		a.readResources()
		if a.Resources == nil {
			return 0, 0
		}
		allCount = len(a.Resources.Processes)
		for _, pr := range a.Resources.Processes {
			if pr.Category != sysmon.CatOther {
				devCount++
			}
		}
		return devCount, allCount
	}

	ui.Column().Key("resources-procs-section").Style(style.Gap(10)).Children(func() {
		// Section toolbar above the table island: title + filter segmented + group toggle + search.
		ui.Row().Style(style.Padding(0, 2), style.Gap(8), style.Align(style.Center), style.Wrap(true)).Children(func() {
			ui.Text(locales.ResourcesProcsTitle()).Style(style.FontSize(14), style.FontWeight(600), style.SingleLine(true))

			seg := ui.SegmentedBase(procTabSig)
			seg.Group.Key("resources-proc-filter").Style(style.Gap(2), style.Padding(2), style.Radius(7), style.Background(pal.Muted)).Children(func() {
				tabs := []struct {
					label string
					count func() int
				}{
					{locales.ResourcesProcsFilterDev(), func() int { d, _ := procCounts(); return d }},
					{locales.ResourcesProcsFilterAll(), func() int { _, n := procCounts(); return n }},
				}
				for i, tab := range tabs {
					idx := i
					cntFn := tab.count
					active := func() bool { return procTabSig.Get() == idx }
					seg.Segment().Style(
						toolTabSegmentStyle,
						style.Padding(4, 10),
						style.When(active, toolTabPillStyle, style.TextColor(style.Palette.Text)),
					).Label(tab.label).Children(func() {
						ui.Text(tab.label).Style(style.FontSize(12), style.SingleLine(true))
						ui.Show(func() bool { return cntFn() > 0 }, func() {
							ui.Text(func() string { return strconv.Itoa(cntFn()) }).Style(style.FontSize(11), style.TextColor(pal.TextFaint), style.SingleLine(true)).ContentTransition(numericTransition)
						})
					})
				}
			})

			ui.Box().Style(style.Grow(1), style.MinWidth(0), style.Height(1))

			ui.Row().Style(style.Gap(8), style.Align(style.Center), style.NoShrink(true)).Children(func() {
				// Compact Group-by-app toggle button.
				groupTip := func() string {
					if groupedSig.Get() {
						return locales.ResourcesProcsViewList()
					}
					return locales.ResourcesProcsViewGrouped()
				}
				grpBtn := ui.ButtonBase().Key("resources-proc-group-toggle").Style(
					style.Width(controlHeight), style.Height(controlHeight), style.Radius(7),
					style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true),
					style.BorderWidth(1),
					style.Background(style.Palette.Background), style.BorderColor(pal.Line),
					style.TextColor(style.Palette.TextMuted),
					style.Hover(style.Background(pal.Subtle), style.BorderColor(pal.ControlBorder), style.TextColor(style.Palette.Text)),
					style.When(groupedSig.Get, style.Background(pal.AccentSoft), style.BorderColor(Accent.Alpha(0.35)), style.TextColor(pal.AccentInk)),
					colorFade,
				).Label(locales.ResourcesProcsViewGrouped()).Tooltip(groupTip).OnClick(func() {
					groupedSig.Set(!groupedSig.Peek())
				})
				grpBtn.Children(func() {
					ui.Icon(Icon("layers")).Style(style.Width(14), style.Height(14))
				})

				ui.SearchField(querySig).
					Placeholder(locales.ResourcesProcsSearchPlaceholder()).
					Key("resources-proc-search").
					Ref(&a.filterField).
					Style(style.Height(controlHeight), style.Width(176))
			})
		})

		type procRowEntry struct {
			key      string
			isGroup  bool
			groupKey string
			pid      int
			indented bool
		}
		type procTableModel struct {
			hasSnap       bool
			memTotal      uint64
			filteredCount int
			totalRows     int
			searching     bool
			procByPID     map[int]sysmon.ProcessInfo
			groupByKey    map[string]processGroup
			rows          []procRowEntry
		}

		procMemo := ui.NewMemo(func() *procTableModel {
			a.readResources()
			a.readSnap()
			snap := a.Resources
			if snap == nil {
				return &procTableModel{}
			}
			procByPID := make(map[int]sysmon.ProcessInfo, len(snap.Processes))
			for _, pr := range snap.Processes {
				procByPID[pr.PID] = pr
			}
			if a.resourcesProcSort.column == "" {
				a.resourcesProcSort = tableSort{column: "cpu", desc: true}
			}

			filtered := a.filterAndSortProcesses(snap.Processes)
			if a.resourcesSelectedPID != 0 {
				selectedVisible := false
				for _, pr := range filtered {
					if pr.PID == a.resourcesSelectedPID {
						selectedVisible = true
						break
					}
				}
				if !selectedVisible {
					a.resourcesSelectedPID = 0
					a.resourcesProcDetail = sysmon.ProcessDetail{}
					a.resourcesProcDetailLoading = false
				}
			}
			searching := strings.TrimSpace(a.resourcesProcQuery) != ""

			model := &procTableModel{
				hasSnap:       true,
				memTotal:      snap.Memory.Total,
				filteredCount: len(filtered),
				searching:     searching,
				procByPID:     procByPID,
			}
			if len(filtered) == 0 {
				return model
			}

			if a.resourcesProcGrouped {
				groups := a.groupProcesses(filtered)
				if len(a.resourcesProcExpanded) > 0 && !searching && a.resourcesProcCatFilter == sysmon.CatOther {
					active := make(map[string]struct{}, len(groups))
					for _, g := range groups {
						active[g.key] = struct{}{}
					}
					for k := range a.resourcesProcExpanded {
						if _, ok := active[k]; !ok {
							delete(a.resourcesProcExpanded, k)
						}
					}
				}
				var isSel func(processGroup) bool
				if a.resourcesSelectedPID != 0 {
					selPID := a.resourcesSelectedPID
					isSel = func(g processGroup) bool {
						for _, gp := range g.procs {
							if gp.info.PID == selPID {
								return true
							}
						}
						return false
					}
				}
				visible := sliceVisibleRows(groups, searching, a.resourcesProcShowAll, isSel)
				model.totalRows = len(groups)
				model.groupByKey = make(map[string]processGroup, len(visible))
				rows := make([]procRowEntry, 0, len(visible))
				for _, g := range visible {
					if len(g.procs) == 1 {
						pid := g.procs[0].info.PID
						rows = append(rows, procRowEntry{
							key: "p:" + strconv.Itoa(pid),
							pid: pid,
						})
						continue
					}
					model.groupByKey[g.key] = g
					rows = append(rows, procRowEntry{
						key:      "g:" + g.key,
						isGroup:  true,
						groupKey: g.key,
					})
					if a.resourcesProcExpanded[g.key] {
						for _, gp := range g.procs {
							pid := gp.info.PID
							rows = append(rows, procRowEntry{
								key:      "pi:" + strconv.Itoa(pid),
								pid:      pid,
								indented: true,
							})
						}
					}
				}
				model.rows = rows
				return model
			}

			var isSel func(sysmon.ProcessInfo) bool
			if a.resourcesSelectedPID != 0 {
				selPID := a.resourcesSelectedPID
				isSel = func(p sysmon.ProcessInfo) bool { return p.PID == selPID }
			}
			visible := sliceVisibleRows(filtered, searching, a.resourcesProcShowAll, isSel)
			model.totalRows = len(filtered)
			rows := make([]procRowEntry, 0, len(visible))
			for _, proc := range visible {
				rows = append(rows, procRowEntry{
					key: "p:" + strconv.Itoa(proc.PID),
					pid: proc.PID,
				})
			}
			model.rows = rows
			return model
		})

		ui.Column().Key("resources-procs-card").Style(style.Radius(12), style.Overflow(style.Clip), style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(pal.Divider)).Children(func() {
			ui.Show(func() bool { return procMemo.Get().hasSnap }, func() {
				// Active Dev-stack category filter strip.
				ui.Show(func() bool {
					a.readResources()
					return a.resourcesProcCatFilter != sysmon.CatOther
				}, func() {
					ui.Row().Key("resources-cat-filter-bar").Style(style.Padding(6, 16), style.Gap(8), style.Align(style.Center), style.Background(pal.AccentSoft), style.BorderColor(pal.Line), style.BorderWidth(0, 0, 1, 0)).Children(func() {
						ui.Box().Style(style.Width(6.5), style.Height(6.5), style.Radius(3.25), style.Background(func() style.Color {
							a.readResources()
							catDot, _ := devCategoryBucketVisual(a.resourcesProcCatFilter)
							return catDot
						}), style.NoShrink(true))
						ui.Text(func() string {
							a.readResources()
							_, catLabel := devCategoryBucketVisual(a.resourcesProcCatFilter)
							return catLabel
						}).Style(style.FontSize(11.5), style.FontWeight(600), style.TextColor(style.Palette.Text), style.SingleLine(true))
						ui.Text(func() string {
							return strconv.Itoa(procMemo.Get().filteredCount)
						}).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
						ui.Box().Style(style.Grow(1), style.MinWidth(0), style.Height(1))
						clr := ui.ButtonBase().Key("resources-cat-filter-clear").Style(
							style.Direction(style.Horizontal), style.Gap(4), style.Padding(2, 7), style.Radius(5), style.Align(style.Center),
							style.Hover(style.Background(style.Palette.Background.Alpha(0.6))),
							colorFade,
						).Label(locales.ResourcesFilterClear()).OnClick(func() {
							a.resourcesProcCatFilter = sysmon.CatOther
							a.NotifyResources()
						})
						clr.Children(func() {
							ui.Text(locales.ResourcesFilterClear()).Style(style.FontSize(11), style.FontWeight(500), style.TextColor(pal.AccentInk), style.SingleLine(true))
							ui.Icon(Icon("x")).Style(style.Width(11), style.Height(11), style.TextColor(pal.AccentInk))
						})
					})
				})

				// Clickable sortable table header.
				a.resourcesProcessTableHead()

				ui.Show(func() bool { return procMemo.Get().filteredCount > 0 }, func() {
					ui.For(func() []procRowEntry { return procMemo.Get().rows },
						func(e procRowEntry) string { return e.key },
						func(entry procRowEntry) {
							if entry.isGroup {
								gKey := entry.groupKey
								a.resourcesProcessGroupRowReactive(gKey,
									func() (processGroup, bool) {
										g, ok := procMemo.Get().groupByKey[gKey]
										return g, ok
									},
									func() uint64 { return procMemo.Get().memTotal },
								)
								return
							}
							pid := entry.pid
							indented := entry.indented
							a.resourcesProcessRowReactive(pid, indented,
								func() (sysmon.ProcessInfo, bool) {
									pr, ok := procMemo.Get().procByPID[pid]
									return pr, ok
								},
								func() map[int]sysmon.ProcessInfo { return procMemo.Get().procByPID },
								func() uint64 { return procMemo.Get().memTotal },
							)
						})

					a.resourcesProcessTableFooterReactive(
						func() int { return procMemo.Get().totalRows },
						func() bool { return procMemo.Get().searching },
					)
				}, func() {
					ui.Box().Key("resources-procs-empty").Style(style.Padding(20, 16)).Children(func() {
						ui.Text(locales.ResourcesProcsEmpty()).Style(style.FontSize(12.5), style.TextColor(style.Palette.TextMuted))
					})
				})
			})
		})
	})
}

func (a *App) resourcesProcessTableHead() {
	ui.Row().Style(style.Padding(9, 16), style.Gap(10), style.Align(style.Center)).Children(func() {
		a.resourcesSortHeader("name", locales.ResourcesProcsColProcess(), 0, false)
		ui.Text(locales.ResourcesProcsColTool()).Style(style.FontSize(11.5), style.FontWeight(600), style.TextColor(pal.TextFaint), style.Width(resourcesProcColToolWidth), style.NoShrink(true), style.SingleLine(true))
		a.resourcesSortHeader("cpu", locales.ResourcesProcsColCpu(), resourcesProcColCPUWidth, false)
		a.resourcesSortHeader("mem", locales.ResourcesProcsColMem(), resourcesProcColMemWidth, true)
		ui.Box().Style(style.Width(resourcesProcColActionWidth), style.NoShrink(true), style.Height(1))
	})
}

func (a *App) resourcesSortHeader(key, rawLabel string, width float32, right bool) {
	isActive := func() bool {
		a.readResources()
		return a.resourcesProcSort.column == key
	}
	isInactive := func() bool { return !isActive() }
	iconSVG := func() *ui.SVG {
		a.readResources()
		if a.resourcesProcSort.desc {
			return Icon("chevron-down")
		}
		return Icon("chevron-up")
	}

	justify := style.Start
	if right {
		justify = style.End
	}
	sizeAttr := style.Of(style.Grow(1), style.MinWidth(0))
	if width > 0 {
		sizeAttr = style.Of(style.Width(width), style.NoShrink(true))
	}
	b := ui.ButtonBase().Key("resources-sort-"+key).Style(
		style.Direction(style.Horizontal), style.Gap(3), style.Align(style.Center), style.Justify(justify),
		sizeAttr,
		style.When(isInactive, style.TextColor(pal.TextFaint), style.Hover(style.TextColor(style.Palette.TextMuted))),
		style.When(isActive, style.TextColor(style.Palette.Text)),
		colorFade,
	).Label(locales.KubeSortBy(rawLabel)).OnClick(func() {
		a.toggleResourcesSort(key)
	})
	b.Children(func() {
		if right {
			ui.Show(isActive, func() {
				ui.Icon(iconSVG).Style(style.Width(11), style.Height(11), style.NoShrink(true), style.TextColor(pal.AccentInk))
			})
		}
		ui.Text(rawLabel).Style(style.FontSize(11.5), style.FontWeight(600), style.SingleLine(true))
		if !right {
			ui.Show(isActive, func() {
				ui.Icon(iconSVG).Style(style.Width(11), style.Height(11), style.NoShrink(true), style.TextColor(pal.AccentInk))
			})
		}
	})
}

func (a *App) toggleResourcesSort(col string) {
	if a.resourcesProcSort.column == col {
		a.resourcesProcSort.desc = !a.resourcesProcSort.desc
		a.NotifyResources()
		return
	}
	// Numeric columns default to highest-first; Process name defaults to A-Z.
	a.resourcesProcSort = tableSort{column: col, desc: col != "name"}
	a.NotifyResources()
}

func (a *App) resourcesProcessTableFooterReactive(totalRows func() int, searching func() bool) {
	ui.Show(func() bool {
		return !searching() && totalRows() > resourcesProcsDefaultRows
	}, func() {
		ui.Row().Style(style.Padding(8, 16), style.Align(style.Center), style.Justify(style.Center), style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0)).Children(func() {
			ui.Show(func() bool {
				a.readResources()
				return a.resourcesProcShowAll
			}, func() {
				label := locales.ResourcesProcsShowLess(resourcesProcsDefaultRows)
				btn := ui.ButtonBase().Key("resources-procs-show-less").Style(
					style.Direction(style.Horizontal), style.Gap(5), style.Padding(4, 12), style.Radius(6), style.Align(style.Center),
					style.TextColor(style.Palette.TextMuted),
					style.Hover(style.Background(pal.Subtle), style.TextColor(style.Palette.Text)),
					colorFade,
				).Label(label).OnClick(func() {
					a.resourcesProcShowAll = false
					a.NotifyResources()
				})
				btn.Children(func() {
					ui.Text(label).Style(style.FontSize(12), style.FontWeight(500), style.SingleLine(true))
					ui.Icon(Icon("chevron-up")).Style(style.Width(12), style.Height(12))
				})
			}, func() {
				labelFn := func() string {
					return locales.ResourcesProcsShowAll(min(totalRows(), resourcesProcsMaxRows))
				}
				btn := ui.ButtonBase().Key("resources-procs-show-all").Style(
					style.Direction(style.Horizontal), style.Gap(5), style.Padding(4, 12), style.Radius(6), style.Align(style.Center),
					style.TextColor(style.Palette.TextMuted),
					style.Hover(style.Background(pal.Subtle), style.TextColor(style.Palette.Text)),
					colorFade,
				).Label(labelFn).OnClick(func() {
					a.resourcesProcShowAll = true
					a.NotifyResources()
				})
				btn.Children(func() {
					ui.Text(labelFn).Style(style.FontSize(12), style.FontWeight(500), style.SingleLine(true))
					ui.Icon(Icon("chevron-down")).Style(style.Width(12), style.Height(12))
				})
			})
		})
	})
}

func (a *App) selectProcess(pid int) {
	if a.resourcesSelectedPID == pid {
		a.clearSelectedProcess()
		return
	}
	a.resourcesSelectedPID = pid
	a.resourcesProcDetail = sysmon.ProcessDetail{PID: pid}
	if a.ReadProcessDetail == nil {
		a.resourcesProcDetailLoading = false
		a.NotifyResources()
		return
	}
	a.resourcesProcDetailLoading = true
	a.NotifyResources()
	a.ReadProcessDetail(pid, func(detail sysmon.ProcessDetail) {
		if a.resourcesSelectedPID != pid {
			return
		}
		a.resourcesProcDetail = detail
		a.resourcesProcDetailLoading = false
		a.NotifyResources()
	})
}

func (a *App) jumpToProcess(snap *sysmon.Snapshot, pid int) {
	var target sysmon.ProcessInfo
	found := false
	for _, pr := range snap.Processes {
		if pr.PID == pid {
			target = pr
			found = true
			break
		}
	}
	if !found {
		return
	}
	if target.Category == sysmon.CatOther {
		a.resourcesProcTab = 1
	}
	if a.resourcesProcCatFilter != sysmon.CatOther && !processMatchesCategoryFilter(target.Category, a.resourcesProcCatFilter) {
		a.resourcesProcCatFilter = sysmon.CatOther
	}
	if q := strings.ToLower(strings.TrimSpace(a.resourcesProcQuery)); q != "" && !processMatchesQuery(target, q) {
		a.resourcesProcQuery = ""
	}
	if a.resourcesProcGrouped {
		if a.resourcesProcExpanded == nil {
			a.resourcesProcExpanded = map[string]bool{}
		}
		a.resourcesProcExpanded[resolveProcessVisual(target).groupKey] = true
	}
	a.resourcesProcShowAll = true
	if a.resourcesSelectedPID != pid {
		a.selectProcess(pid)
	} else {
		a.NotifyResources()
	}
}

func processMatchesCategoryFilter(procCat, filter sysmon.DevCategory) bool {
	if filter == sysmon.CatOther {
		return true
	}
	if filter == sysmon.CatDevServer {
		return procCat == sysmon.CatDevServer || procCat == sysmon.CatDatabase
	}
	return procCat == filter
}

func (a *App) filterAndSortProcesses(procs []sysmon.ProcessInfo) []sysmon.ProcessInfo {
	q := strings.ToLower(strings.TrimSpace(a.resourcesProcQuery))
	out := make([]sysmon.ProcessInfo, 0, len(procs))
	for _, p := range procs {
		if a.resourcesProcTab == 0 && p.Category == sysmon.CatOther {
			continue
		}
		if a.resourcesProcCatFilter != sysmon.CatOther && !processMatchesCategoryFilter(p.Category, a.resourcesProcCatFilter) {
			continue
		}
		if q != "" && !processMatchesQuery(p, q) {
			continue
		}
		out = append(out, p)
	}
	a.sortProcessSlice(out)
	return out
}

func compareProcessMetrics(col string, desc bool, cpuX, cpuY float64, memX, memY uint64, nameX, nameY string) int {
	var c int
	switch col {
	case "mem":
		c = cmp.Compare(memX, memY)
		if desc {
			c = -c
		}
		if c == 0 {
			c = cmp.Compare(cpuY, cpuX)
		}
	case "name":
		c = strings.Compare(strings.ToLower(nameX), strings.ToLower(nameY))
		if desc {
			c = -c
		}
		if c == 0 {
			c = cmp.Compare(cpuY, cpuX)
		}
	default: // "cpu"
		c = cmp.Compare(cpuX, cpuY)
		if desc {
			c = -c
		}
		if c == 0 {
			c = cmp.Compare(memY, memX)
		}
	}
	return c
}

func (a *App) sortProcessSlice(out []sysmon.ProcessInfo) {
	col := a.resourcesProcSort.column
	desc := a.resourcesProcSort.desc
	slices.SortStableFunc(out, func(x, y sysmon.ProcessInfo) int {
		if c := compareProcessMetrics(col, desc, x.CPU, y.CPU, x.MemBytes, y.MemBytes, x.Name, y.Name); c != 0 {
			return c
		}
		return cmp.Compare(x.PID, y.PID)
	})
}

func (a *App) groupProcesses(procs []sysmon.ProcessInfo) []processGroup {
	byKey := make(map[string]int, len(procs))
	groups := make([]processGroup, 0, len(procs))
	for _, p := range procs {
		vis := resolveProcessVisual(p)
		idx, ok := byKey[vis.groupKey]
		if !ok {
			idx = len(groups)
			byKey[vis.groupKey] = idx
			groups = append(groups, processGroup{
				key:      vis.groupKey,
				name:     vis.groupName,
				visual:   vis,
				badge:    p.Badge,
				category: p.Category,
				project:  p.Project,
				port:     p.Port,
			})
		}
		g := &groups[idx]
		g.procs = append(g.procs, groupedProc{info: p, visual: vis})
		g.totalCPU += p.CPU
		g.totalMem += p.MemBytes
		if g.badge == "" && p.Badge != "" {
			g.badge = p.Badge
			g.category = p.Category
		}
		if g.project == "" && p.Project != "" {
			g.project = p.Project
		}
		if g.port == "" && p.Port != "" {
			g.port = p.Port
		}
	}

	col := a.resourcesProcSort.column
	desc := a.resourcesProcSort.desc
	slices.SortStableFunc(groups, func(x, y processGroup) int {
		if c := compareProcessMetrics(col, desc, x.totalCPU, y.totalCPU, x.totalMem, y.totalMem, x.name, y.name); c != 0 {
			return c
		}
		return strings.Compare(strings.ToLower(x.name), strings.ToLower(y.name))
	})
	return groups
}

func processMatchesQuery(p sysmon.ProcessInfo, q string) bool {
	if strings.Contains(strings.ToLower(p.Name), q) ||
		strings.Contains(strconv.Itoa(p.PID), q) ||
		strings.Contains(strings.ToLower(p.Detail), q) ||
		strings.Contains(strings.ToLower(p.Project), q) ||
		strings.Contains(strings.ToLower(p.Badge), q) ||
		strings.Contains(strings.ToLower(p.CWD), q) ||
		strings.Contains(strings.ToLower(p.Path), q) {
		return true
	}
	if p.Port != "" && (strings.Contains(p.Port, q) || strings.Contains(":"+p.Port, q)) {
		return true
	}
	for _, port := range p.Ports {
		if strings.Contains(port, q) || strings.Contains(":"+port, q) {
			return true
		}
	}
	return false
}

func (a *App) resourcesProcessGroupRowReactive(groupKey string, getGroup func() (processGroup, bool), getMemTotal func() uint64) {
	initGroup, ok := getGroup()
	if !ok {
		return
	}
	isExpanded := func() bool {
		a.readResources()
		return a.resourcesProcExpanded[groupKey]
	}
	notExpanded := func() bool { return !isExpanded() }

	row := ui.ButtonBase().Key("proc-group-"+groupKey).Style(
		style.Direction(style.Horizontal), style.Padding(9, 16), style.Gap(10), style.Align(style.Center),
		style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0),
		style.When(isExpanded, style.Background(pal.Subtle)),
		style.When(notExpanded, style.Hover(style.Background(pal.RowHover))),
		colorFade,
	).Label(initGroup.name).OnClick(func() {
		if a.resourcesProcExpanded[groupKey] {
			delete(a.resourcesProcExpanded, groupKey)
			a.NotifyResources()
			return
		}
		if a.resourcesProcExpanded == nil {
			a.resourcesProcExpanded = map[string]bool{}
		}
		a.resourcesProcExpanded[groupKey] = true
		a.NotifyResources()
	})
	row.Children(func() {
		// Icon + group title + process count.
		ui.Row().Style(style.Grow(1), style.MinWidth(0), style.Gap(10), style.Align(style.Center)).Children(func() {
			renderProcessIcon(initGroup.visual)
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
				ui.Row().Style(style.Gap(5), style.Align(style.Center), style.MinWidth(0)).Children(func() {
					ui.Icon(func() *ui.SVG {
						if isExpanded() {
							return Icon("chevron-down")
						}
						return Icon("chevron-right")
					}).Style(style.Width(12), style.Height(12), style.TextColor(pal.TextFaint), style.NoShrink(true))
					clipped(initGroup.name).Style(style.FontSize(13), style.FontWeight(600))
					ui.Box().Style(style.Padding(1, 5), style.Radius(5), style.Background(pal.Muted), style.NoShrink(true)).Children(func() {
						ui.Text(func() string {
							if g, ok := getGroup(); ok {
								return "×" + strconv.Itoa(len(g.procs))
							}
							return ""
						}).Style(style.Font(FontMono), style.FontSize(10.5), style.FontWeight(500), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
					})
				})
				clipped(func() string {
					if g, ok := getGroup(); ok {
						return locales.ResourcesProcsGroupCount(len(g.procs))
					}
					return ""
				}).Style(style.FontSize(11), style.TextColor(pal.TextFaint))
			})
		})

		resourcesProcessBadgesReactive(func() procBadgeKey {
			if g, ok := getGroup(); ok {
				return procBadgeKey{badge: g.badge, cat: g.category, project: g.project, port: g.port}
			}
			return procBadgeKey{}
		})
		resourcesProcessCPUCellReactive(func() float64 {
			if g, ok := getGroup(); ok {
				return g.totalCPU
			}
			return 0
		})
		resourcesProcessMemCellReactive(func() uint64 {
			if g, ok := getGroup(); ok {
				return g.totalMem
			}
			return 0
		}, getMemTotal)
		ui.Box().Style(style.Width(resourcesProcColActionWidth), style.NoShrink(true), style.Height(rowControlHeight))
	})
}

func (a *App) resourcesProcessRowReactive(pid int, indented bool, getProc func() (sysmon.ProcessInfo, bool), getProcByPID func() map[int]sysmon.ProcessInfo, getMemTotal func() uint64) {
	var initProc sysmon.ProcessInfo
	var ok bool
	ui.Untrack(func() struct{} {
		initProc, ok = getProc()
		return struct{}{}
	})
	if !ok {
		return
	}
	vis := resolveProcessVisual(initProc)

	plan, canStop := ops.SystemProcessPlan(initProc.PID, initProc.Name, initProc.Path, initProc.Own, func(context.Context) bool {
		return ops.ProcessAlive(pid)
	})

	isSelected := func() bool {
		a.readResources()
		return a.resourcesSelectedPID == pid
	}
	notSelected := func() bool { return !isSelected() }

	padAttr := style.Padding(9, 16)
	if indented {
		padAttr = style.Padding(8, 16, 8, 34)
	}
	var idleBgAttr style.Attr
	if indented {
		idleBgAttr = style.Of(style.Background(pal.Subtle.Alpha(0.5)), style.Hover(style.Background(pal.RowHover)))
	} else {
		idleBgAttr = style.Hover(style.Background(pal.RowHover))
	}

	row := ui.Row().Key("proc-"+strconv.Itoa(pid)).Style(
		style.Gap(10), style.Align(style.Center), style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0),
		padAttr,
		style.When(isSelected, style.Background(pal.AccentSoft)),
		style.When(notSelected, idleBgAttr),
		colorFade,
	)
	row.Children(func() {
		ui.ButtonBase().Key("proc-select-"+strconv.Itoa(pid)).Style(style.Direction(style.Horizontal), style.Grow(1), style.MinWidth(0), style.Gap(10), style.Align(style.Center)).Label(initProc.Name).
			OnClick(func() { a.selectProcess(pid) }).
			Children(func() {
				// App icon + process name + redacted detail.
				ui.Row().Style(style.Grow(1), style.MinWidth(0), style.Gap(10), style.Align(style.Center)).Children(func() {
					renderProcessIcon(vis)
					ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
						clipped(func() string {
							if pr, ok := getProc(); ok {
								return pr.Name
							}
							return initProc.Name
						}).Style(style.FontSize(13), style.FontWeight(500))
						clipped(func() string {
							pr, ok := getProc()
							if !ok {
								pr = initProc
							}
							sub := "PID " + strconv.Itoa(pr.PID)
							if pr.Detail != "" {
								sub += " · " + pr.Detail
							}
							return sub
						}).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint))
					})
				})

				resourcesProcessBadgesReactive(func() procBadgeKey {
					if pr, ok := getProc(); ok {
						return procBadgeKey{badge: pr.Badge, cat: pr.Category, project: pr.Project, port: pr.Port}
					}
					return procBadgeKey{}
				})
				resourcesProcessCPUCellReactive(func() float64 {
					if pr, ok := getProc(); ok {
						return pr.CPU
					}
					return 0
				})
				resourcesProcessMemCellReactive(func() uint64 {
					if pr, ok := getProc(); ok {
						return pr.MemBytes
					}
					return 0
				}, getMemTotal)
			})

		// Quiet Stop action (rendered only when ops.SystemProcessPlan permits stopping).
		if canStop {
			p := plan
			resourcesProcessStopButton("proc-stop-"+strconv.Itoa(pid),
				locales.ResourcesProcsStopTooltip(initProc.Name), func() {
					a.Propose(p)
				})
		} else {
			ui.Box().Style(style.Width(resourcesProcColActionWidth), style.NoShrink(true), style.Height(rowControlHeight))
		}
	})

	ui.Show(isSelected, func() {
		a.resourcesInlineProcessDetailReactive(pid, indented, getProc, getProcByPID, getMemTotal)
	})
}

type procBadgeKey struct {
	badge   string
	cat     sysmon.DevCategory
	project string
	port    string
}

func resourcesProcessBadgesReactive(getKey func() procBadgeKey) {
	ui.Row().Style(style.Width(resourcesProcColToolWidth), style.NoShrink(true), style.Gap(5), style.Align(style.Center), style.Overflow(style.Clip)).Children(func() {
		ui.DynamicOn(getKey, func(k procBadgeKey) {
			if k.badge != "" {
				bg, fg := devCategoryBadgeColors(pal, k.cat)
				ui.Box().Style(style.Padding(2, 7), style.Radius(6), style.Background(bg), style.NoShrink(true)).Children(func() {
					ui.Text(k.badge).Style(style.FontSize(11), style.FontWeight(500), style.TextColor(fg), style.SingleLine(true))
				})
			}
			extra := k.project
			if extra == "" && k.port != "" {
				extra = ":" + k.port
			}
			if extra != "" {
				ui.Box().Style(style.Padding(2, 6), style.Radius(6), style.Background(pal.Muted), style.Shrink(1), style.MinWidth(0)).Children(func() {
					clipped(extra).Style(style.Font(FontMono), style.FontSize(10.5), style.TextColor(style.Palette.TextMuted))
				})
			}
		})
	})
}

func resourcesProcessCPUCellReactive(getCPU func() float64) {
	cpuColor := func() style.Color {
		cpuPct := clampPct(getCPU())
		if cpuPct >= 75 {
			return pal.DangerText
		}
		if cpuPct >= 25 {
			return pal.AccentInk
		}
		return style.Palette.Text
	}
	barColor := func() style.Color {
		if clampPct(getCPU()) >= 75 {
			return style.Palette.Danger
		}
		return Accent
	}
	ui.Column().Style(style.Width(resourcesProcColCPUWidth), style.NoShrink(true), style.Gap(4)).Children(func() {
		ui.Text(func() string { return formatDecimal(getCPU(), 1) + "%" }).
			Style(style.Font(FontMono), style.FontSize(12), style.FontWeight(500), style.TextColor(cpuColor), style.SingleLine(true))
		resourcesMiniBarReactive(func() float64 { return clampPct(getCPU()) }, barColor, 4)
	})
}

func resourcesProcessMemCellReactive(getMem, getTotal func() uint64) {
	sharePct := func() float64 {
		totalRAM := getTotal()
		if totalRAM == 0 {
			return 0
		}
		return clampPct(float64(getMem()) / float64(totalRAM) * 100)
	}
	barColor := func() style.Color {
		p := sharePct()
		if p >= 30 {
			return style.Palette.Danger
		}
		if p >= 15 {
			return style.Palette.Warning
		}
		return pal.Info
	}
	ui.Column().Style(style.Width(resourcesProcColMemWidth), style.NoShrink(true), style.Gap(4)).Children(func() {
		ui.Text(func() string { return formatResourcesMem(getMem()) }).
			Style(style.Font(FontMono), style.FontSize(12), style.TextColor(style.Palette.Text), style.TextAlign(style.End), style.SingleLine(true))
		resourcesMiniBarReactive(sharePct, barColor, 4)
	})
}

func resourcesProcessStopButton(key, label string, onClick func()) {
	b := ui.ButtonBase().Key(key).Style(
		style.Width(resourcesProcColActionWidth), style.Height(rowControlHeight), style.Radius(6),
		style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true),
		style.TextColor(pal.TextFaint),
		style.Hover(style.Background(pal.DangerSoft), style.TextColor(style.Palette.Danger)),
		colorFade,
	).Label(label).Tooltip(label).OnClick(onClick)
	b.Children(func() {
		ui.Icon(Icon("circle-x")).Style(style.Width(14), style.Height(14))
	})
}

func (a *App) resourcesInlineProcessDetailReactive(pid int, indented bool, getProc func() (sysmon.ProcessInfo, bool), getProcByPID func() map[int]sysmon.ProcessInfo, getMemTotal func() uint64) {
	c := ui.Current()
	initProc, ok := getProc()
	if !ok {
		return
	}

	var cmdArgv []string
	if len(initProc.Args) > 0 {
		cmdArgv = redactArgv(initProc.Args)
	} else if fallback := cmp.Or(initProc.Path, initProc.Detail, initProc.Name); fallback != "" {
		cmdArgv = redactArgv([]string{fallback})
	}
	cmdText := strings.Join(cmdArgv, " ")
	stopPlan, canStop := ops.SystemProcessPlan(initProc.PID, initProc.Name, initProc.Path, initProc.Own, func(context.Context) bool {
		return ops.ProcessAlive(pid)
	})
	forcePlan, canForce := ops.ForceStopProcessPlan(initProc.PID, initProc.Name, initProc.Path, initProc.Own, func(context.Context) bool {
		return ops.ProcessAlive(pid)
	})

	leftPad := float32(52)
	if indented {
		leftPad = 70
	}

	cwdOf := func() string {
		a.readResources()
		cwd := initProc.CWD
		if pr, ok := getProc(); ok && pr.CWD != "" {
			cwd = pr.CWD
		}
		if a.resourcesProcDetail.PID == pid && a.resourcesProcDetail.CWD != "" {
			cwd = a.resourcesProcDetail.CWD
		}
		return cwd
	}

	ui.Column().Key("resources-proc-detail-inline-"+strconv.Itoa(pid)).
		Style(style.Padding(12, 16, 14, leftPad), style.Gap(10), style.Background(pal.Subtle), style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0)).Children(func() {
		// Stats strip + close icon.
		ui.Row().Style(style.Gap(14), style.Align(style.Start)).Children(func() {
			ui.Row().Style(style.Grow(1), style.MinWidth(0), style.Gap(16), style.Wrap(true)).Children(func() {
				procDetailStat("PID", strconv.Itoa(pid))

				// Parent PID (clickable jump when parent is present in snapshot).
				type parentKey struct {
					ppid int
					name string
				}
				ui.DynamicOn(func() parentKey {
					pr, ok := getProc()
					if !ok {
						pr = initProc
					}
					if pr.PPID <= 0 {
						return parentKey{}
					}
					if parent, ok := getProcByPID()[pr.PPID]; ok {
						return parentKey{ppid: parent.PID, name: parent.Name}
					}
					return parentKey{ppid: pr.PPID}
				}, func(pk parentKey) {
					if pk.name != "" && pk.ppid > 0 {
						parentPID := pk.ppid
						ui.Column().Style(style.Gap(2), style.MinWidth(56)).Children(func() {
							ui.Text(locales.ResourcesDetailParent()).Style(style.FontSize(10.5), style.TextColor(pal.TextFaint), style.SingleLine(true))
							btn := ui.ButtonBase().Key("proc-detail-parent-"+strconv.Itoa(parentPID)).Style(
								style.Direction(style.Horizontal), style.Gap(4), style.Align(style.Center), style.Radius(4), style.Padding(0, 2),
								style.Hover(style.Background(pal.AccentSoft)),
								colorFade,
							).Label(locales.ResourcesDetailJumpParent()).Tooltip(locales.ResourcesDetailJumpParent()).
								OnClick(func() {
									if a.Resources != nil {
										a.jumpToProcess(a.Resources, parentPID)
									}
								})
							btn.Children(func() {
								clipped(fmt.Sprintf("%s · %d", pk.name, pk.ppid)).Style(style.Font(FontMono), style.FontSize(12), style.FontWeight(600), style.TextColor(pal.AccentInk))
								ui.Icon(Icon("arrow-up-right")).Style(style.Width(11), style.Height(11), style.TextColor(pal.AccentInk), style.NoShrink(true))
							})
						})
						return
					}
					ppidVal := "—"
					if pk.ppid > 0 {
						ppidVal = strconv.Itoa(pk.ppid)
					}
					procDetailStat(locales.ResourcesDetailParent(), ppidVal)
				})

				procDetailStat(locales.ResourcesDetailThreads(), func() string {
					a.readResources()
					threads := initProc.Threads
					if pr, ok := getProc(); ok && pr.Threads > 0 {
						threads = pr.Threads
					}
					if a.resourcesProcDetail.PID == pid && a.resourcesProcDetail.Threads > 0 {
						threads = a.resourcesProcDetail.Threads
					}
					if threads > 0 {
						return strconv.Itoa(threads)
					}
					if a.resourcesProcDetailLoading {
						return "…"
					}
					return "—"
				})
				procDetailStat(locales.ResourcesKpiCpu(), func() string {
					if pr, ok := getProc(); ok {
						return formatDecimal(pr.CPU, 1) + "%"
					}
					return formatDecimal(initProc.CPU, 1) + "%"
				})
				procDetailStat(locales.ResourcesKpiMemory(), func() string {
					memBytes := initProc.MemBytes
					if pr, ok := getProc(); ok {
						memBytes = pr.MemBytes
					}
					memVal := formatResourcesMem(memBytes)
					if total := getMemTotal(); total > 0 {
						pct := float64(memBytes) / float64(total) * 100
						if pct >= 0.1 {
							memVal += fmt.Sprintf(" (%s%%)", formatDecimal(pct, 1))
						}
					}
					return memVal
				})
			})
			iconButton("x", locales.ResourcesDetailClose()).OnClick(a.clearSelectedProcess)
		})

		// Executable binary path.
		if initProc.Path != "" {
			ui.Column().Style(style.Gap(3)).Children(func() {
				ui.Text(locales.ResourcesDetailBinary()).Style(style.FontSize(10.5), style.FontWeight(500), style.TextColor(pal.TextFaint), style.SingleLine(true))
				ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
					clipped(tilde(initProc.Path, a.Home)).Style(style.Font(FontMono), style.FontSize(11.5), style.Grow(1), style.MinWidth(0))
					a.pathActions("proc-detail-bin", initProc.Path)
				})
			})
		}

		// Working directory.
		type cwdKey struct {
			cwd     string
			loading bool
		}
		ui.DynamicOn(func() cwdKey {
			a.readResources()
			return cwdKey{cwd: cwdOf(), loading: a.resourcesProcDetailLoading}
		}, func(k cwdKey) {
			if k.cwd == "" && !k.loading {
				return
			}
			ui.Column().Style(style.Gap(3)).Children(func() {
				ui.Text(locales.ResourcesDetailCwd()).Style(style.FontSize(10.5), style.FontWeight(500), style.TextColor(pal.TextFaint), style.SingleLine(true))
				if k.cwd == "" {
					ui.Text("…").Style(style.Font(FontMono), style.FontSize(11.5), style.TextColor(pal.TextFaint))
				} else {
					ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
						clipped(tilde(k.cwd, a.Home)).Style(style.Font(FontMono), style.FontSize(11.5), style.Grow(1), style.MinWidth(0))
						a.pathActions("proc-detail-cwd", k.cwd)
					})
				}
			})
		})

		// Listening ports.
		ui.DynamicOn(func() string {
			pr, ok := getProc()
			if !ok {
				pr = initProc
			}
			ports := pr.Ports
			if len(ports) == 0 && pr.Port != "" {
				ports = []string{pr.Port}
			}
			return strings.Join(ports, ",")
		}, func(joinedPorts string) {
			if joinedPorts == "" {
				return
			}
			ports := strings.Split(joinedPorts, ",")
			seenPort := make(map[string]struct{}, len(ports))
			uniquePorts := make([]string, 0, len(ports))
			for _, port := range ports {
				if port == "" {
					continue
				}
				if _, dup := seenPort[port]; dup {
					continue
				}
				seenPort[port] = struct{}{}
				uniquePorts = append(uniquePorts, port)
			}
			pidStr := strconv.Itoa(pid)
			portAddrs := map[string][]string{}
			for _, row := range a.portRows() {
				if row.PID == pidStr {
					portAddrs[row.Port] = row.Addresses
				}
			}
			if len(uniquePorts) > 0 {
				ui.Column().Style(style.Gap(5)).Children(func() {
					ui.Text(locales.ResourcesDetailPorts()).Style(style.FontSize(10.5), style.FontWeight(500), style.TextColor(pal.TextFaint), style.SingleLine(true))
					ui.Row().Style(style.Gap(6), style.Wrap(true)).Children(func() {
						for _, port := range uniquePorts {
							p := port
							if nonHTTPPorts[p] {
								ui.Box().Key("proc-port:"+p).Style(style.Padding(3, 8), style.Radius(6), style.Background(style.Palette.
									Background), style.BorderWidth(1), style.BorderColor(pal.Line)).Children(func() {
									ui.Text(":"+p).Style(style.Font(FontMono), style.FontSize(11), style.FontWeight(500), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
								})
								continue
							}
							u := listenerURLFor(p, portAddrs[p])
							btn := ui.ButtonBase().Key("proc-port:"+p).Style(
								style.Direction(style.Horizontal), style.Padding(3, 8), style.Radius(6), style.Gap(4), style.Align(style.Center),
								style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(pal.Line),
								style.Hover(style.Background(pal.AccentSoft), style.BorderColor(Accent.Alpha(0.35))),
								colorFade,
							).Label(locales.ResourcesDetailOpenPort(p)).OnClick(func() { c.OpenURL(u) })
							btn.Children(func() {
								ui.Text(":"+p).Style(style.Font(FontMono), style.FontSize(11), style.FontWeight(500), style.TextColor(style.Palette.Text), style.SingleLine(true))
								ui.Icon(Icon("external-link")).Style(style.Width(11), style.Height(11), style.TextColor(pal.TextFaint))
							})
						}
					})
				})
			}
		})

		// Redacted command line.
		if len(cmdArgv) > 0 {
			ui.Column().Style(style.Gap(4)).Children(func() {
				ui.Text(locales.ResourcesDetailCommand()).Style(style.FontSize(10.5), style.FontWeight(500), style.TextColor(pal.TextFaint), style.SingleLine(true))
				a.inspectorCommandBox("proc:"+strconv.Itoa(pid), cmdArgv, style.Palette.Background, 11, false)
			})
		}

		// Action buttons: Copy command | Stop… | Force quit…
		ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Wrap(true)).Children(func() {
			ui.Button(locales.ResourcesDetailCopyCmd()).Key("proc-detail-copy-cmd").Style(style.Height(rowControlHeight)).OnClick(func() {
				c.WriteClipboard(cmdText)
				c.Toast(locales.McpCommandCopied())
			})
			ui.Box().Style(style.Grow(1), style.MinWidth(0), style.Height(1))
			if canStop {
				p := stopPlan
				ui.Button(locales.ResourcesDetailStop()).Key("proc-detail-stop").Style(style.Height(rowControlHeight), style.TextColor(style.Palette.
					Text)).OnClick(func() { a.Propose(p) })
			}
			if canForce {
				fp := forcePlan
				ui.Button(locales.ResourcesDetailForceStop()).Key("proc-detail-force-stop").Style(style.Height(rowControlHeight), style.TextColor(pal.DangerText)).OnClick(func() { a.Propose(fp) })
			}
		})
	})
}

func procDetailStat[V ui.StringValue](label string, value V) {
	ui.Column().Style(style.Gap(2), style.MinWidth(52)).Children(func() {
		ui.Text(label).Style(style.FontSize(10.5), style.TextColor(pal.TextFaint), style.SingleLine(true))
		ui.Text(value).Style(style.Font(FontMono), style.FontSize(12), style.FontWeight(600), style.SingleLine(true))
	})
}

func (a *App) resourcesMemoryCard() {
	memOf := func() sysmon.MemorySnapshot {
		a.readResources()
		if a.Resources == nil {
			return sysmon.MemorySnapshot{}
		}
		return a.Resources.Memory
	}
	pBg := func() style.Color {
		bg, _ := resourcesPressurePillColors(pal, memOf().Pressure)
		return bg
	}
	pFg := func() style.Color {
		_, fg := resourcesPressurePillColors(pal, memOf().Pressure)
		return fg
	}
	pColor := func() style.Color {
		return resourcesPressureColor(memOf().Pressure)
	}

	ui.Column().Key("resources-mem-card").Style(style.Radius(12), style.Overflow(style.Clip), style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(pal.Divider)).Children(func() {
		ui.Row().Style(style.Padding(14, 16, 8, 16), style.Gap(8), style.Align(style.Center)).Children(func() {
			ui.Text(locales.ResourcesMemoryCardTitle()).Style(style.FontSize(14), style.FontWeight(600), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
			ui.Box().Style(style.Padding(2, 8), style.Radius(6), style.Background(pBg), style.NoShrink(true), colorFade).Children(func() {
				ui.Text(func() string { return resourcesPressureLabel(memOf().Pressure) }).
					Style(style.FontSize(11), style.FontWeight(500), style.TextColor(pFg), style.SingleLine(true))
			})
		})

		ui.Row().Style(style.Padding(4, 16, 14, 16), style.Gap(14), style.Align(style.Center)).Children(func() {
			// Donut ring with centered percentage.
			donutBox := ui.Box().Key("resources-mem-donut").Style(style.Width(88), style.Height(88), style.NoShrink(true), style.Align(style.Center), style.Justify(style.Center)).Draw(func(p *ui.Painter, r ui.Rect) {
				var mem sysmon.MemorySnapshot
				if a.Resources != nil {
					mem = a.Resources.Memory
				}
				usedVal := float64(mem.Used)
				remaining := float64(0)
				if mem.Total > mem.Used {
					remaining = float64(mem.Total - mem.Used)
				}
				cachedSlice := min(float64(mem.Cached), remaining)
				freeSlice := max(remaining-cachedSlice, 0)
				if mem.Total == 0 {
					freeSlice = 1
				}
				donutValues := []float64{usedVal, cachedSlice, freeSlice}
				donutColors := []style.Color{resourcesPressureColor(mem.Pressure), style.Palette.Success.Alpha(0.32), pal.Muted}

				cx := r.X + r.W/2
				cy := r.Y + r.H/2
				outer := min(r.W, r.H) / 2
				inner := outer - 11
				pieSlices := chart.Pie(donutValues, 0.02)
				for i, sl := range pieSlices {
					if sl.End <= sl.Start {
						continue
					}
					if path := chart.Sector(cx, cy, inner, outer, sl); path != nil {
						p.FillPath(path, donutColors[i])
					}
				}
			})
			donutBox.Children(func() {
				ui.Column().Style(style.Align(style.Center), style.Justify(style.Center), style.Gap(1)).Children(func() {
					ui.Text(func() string { return fmt.Sprintf("%.0f%%", math.Round(memOf().UsedPercent)) }).
						Style(style.Font(FontMono), style.FontSize(15), style.FontWeight(600), style.TextColor(style.Palette.Text), style.SingleLine(true)).ContentTransition(numericTransition)
					ui.Text(locales.ResourcesMemUsedShort()).
						Style(style.FontSize(10), style.TextColor(pal.TextFaint), style.SingleLine(true))
				})
			})
			ui.Effect(func() {
				a.readResources()
				donutBox.Repaint()
			})

			// Right breakdown.
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(6)).Children(func() {
				ui.Column().Style(style.Gap(2)).Children(func() {
					ui.Text(func() string { return formatResourcesMem(memOf().Used) }).
						Style(style.Font(FontMono), style.FontSize(17), style.FontWeight(600), style.TextColor(style.Palette.Text), style.SingleLine(true)).ContentTransition(numericTransition)
					ui.Text(func() string {
						m := memOf()
						return locales.ResourcesMemOfTotal(formatResourcesMem(m.Total), formatResourcesMem(m.Available))
					}).Style(style.FontSize(11), style.TextColor(pal.TextFaint))
				})
				ui.Column().Style(style.Gap(4)).Children(func() {
					resourcesBreakdownRowReactive(pColor, locales.ResourcesMemActive(), func() string { return formatResourcesMem(memOf().Active) })
					resourcesBreakdownRowReactive(func() style.Color { return style.Palette.Success.Alpha(0.45) }, locales.ResourcesMemCached(), func() string { return formatResourcesMem(memOf().Cached) })
					resourcesBreakdownRowReactive(func() style.Color { return style.Palette.Warning }, locales.ResourcesMemSwap(), func() string { return formatResourcesMem(memOf().SwapUsed) })
				})
			})
		})

		ui.Box().Style(style.Padding(10, 16), style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0)).Children(func() {
			ui.Text(func() string { return resourcesPressureNote(memOf().Pressure) }).
				Style(style.FontSize(11.5), style.TextColor(pal.TextFaint))
		})
	})
}

func (a *App) resourcesDiskCard() {
	diskOf := func() sysmon.DiskSnapshot {
		a.readResources()
		if a.Resources == nil {
			return sysmon.DiskSnapshot{}
		}
		return a.Resources.Disk
	}
	diskMeta := func() string {
		d := diskOf()
		meta := d.Label
		if d.FileSystem != "" {
			if meta != "" {
				meta += " · " + d.FileSystem
			} else {
				meta = d.FileSystem
			}
		}
		return meta
	}
	diskPressure := func() sysmon.MemoryPressure {
		return resourcesDiskPressure(diskOf().UsedPercent)
	}
	pBg := func() style.Color {
		bg, _ := resourcesPressurePillColors(pal, diskPressure())
		return bg
	}
	pFg := func() style.Color {
		_, fg := resourcesPressurePillColors(pal, diskPressure())
		return fg
	}
	cleanupTitle := func() string {
		a.readSnap()
		reclaim := freeable(a.candidates())
		if reclaim > 0 {
			return locales.ResourcesCleanupCanFree(formatBytes(reclaim))
		}
		return locales.CleanupTitle()
	}

	ui.Column().Key("resources-disk-card").Style(style.Radius(12), style.Overflow(style.Clip), style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(pal.Divider)).Children(func() {
		ui.Row().Style(style.Padding(14, 16, 8, 16), style.Gap(8), style.Align(style.Center)).Children(func() {
			ui.Text(locales.ResourcesDiskCardTitle()).Style(style.FontSize(14), style.FontWeight(600), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
			ui.Show(func() bool { return diskMeta() != "" }, func() {
				clipped(diskMeta).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint))
			})
			ui.Box().Style(style.Padding(2, 8), style.Radius(6), style.Background(pBg), style.NoShrink(true), colorFade).Children(func() {
				ui.Text(func() string { return resourcesPressureLabel(diskPressure()) }).
					Style(style.FontSize(11), style.FontWeight(500), style.TextColor(pFg), style.SingleLine(true))
			})
		})

		ui.Column().Style(style.Padding(2, 16, 14, 16), style.Gap(10)).Children(func() {
			ui.Row().Style(style.Gap(8), style.Align(style.End)).Children(func() {
				ui.Text(func() string {
					d := diskOf()
					if d.Total == 0 {
						return "—"
					}
					return formatResourcesDisk(d.Free)
				}).Style(style.Font(FontMono), style.FontSize(19), style.FontWeight(600), style.SingleLine(true)).ContentTransition(numericTransition)
				ui.Show(func() bool { return diskOf().Total > 0 }, func() {
					clipped(func() string { return locales.ResourcesFreeOf(formatResourcesDisk(diskOf().Total)) }).
						Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.Padding(0, 0, 2, 0))
				})
			})

			resourcesMiniBarReactive(
				func() float64 { return clampPct(diskOf().UsedPercent) },
				func() style.Color { return resourcesPressureColor(diskPressure()) },
				6,
			)

			ui.Show(func() bool { return diskOf().HasThroughput }, func() {
				ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
					ui.Text(func() string { return "↓ " + locales.ResourcesDiskRead(formatRate(diskOf().ReadBytesPerSec)) }).
						Style(style.Font(FontMono), style.FontSize(11), style.TextColor(style.Palette.TextMuted), style.SingleLine(true)).ContentTransition(numericTransition)
					ui.Text("·").Style(style.FontSize(11), style.TextColor(pal.TextFaint), style.SingleLine(true))
					ui.Text(func() string { return "↑ " + locales.ResourcesDiskWrite(formatRate(diskOf().WriteBytesPerSec)) }).
						Style(style.Font(FontMono), style.FontSize(11), style.TextColor(style.Palette.TextMuted), style.SingleLine(true)).ContentTransition(numericTransition)
				})
			})

			// Clickable Cleanup card row.
			cta := ui.ButtonBase().Key("resources-cleanup-cta").Style(
				style.Direction(style.Horizontal), style.Gap(10), style.Padding(10, 12), style.Radius(9),
				style.Align(style.Center), style.Background(pal.Subtle), style.BorderWidth(1), style.BorderColor(pal.Line),
				style.Hover(style.Background(pal.Muted)),
				colorFade,
			).Label(cleanupTitle).OnClick(func() { a.router.Push(cleanupPage) })
			cta.Children(func() {
				ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
					clipped(cleanupTitle).Style(style.FontSize(12.5), style.FontWeight(600), style.TextColor(style.Palette.Text))
					clipped(locales.ResourcesCleanupHint()).Style(style.FontSize(11), style.TextColor(pal.TextFaint))
				})
				ui.Text(locales.ResourcesCleanupLink()).Style(style.FontSize(12), style.FontWeight(500), style.TextColor(pal.AccentInk), style.NoShrink(true), style.SingleLine(true))
			})
		})
	})
}

func (a *App) resourcesNetworkCard() {
	c := ui.Current()

	type netChartData struct {
		hasThroughput bool
		hasData       bool
		peakRate      float64
		rxRate        float64
		txRate        float64
		rxSession     uint64
		txSession     uint64
		xs            []float32
		ysRx          []float32
		ysTx          []float32
	}
	netMemo := ui.NewMemo(func() *netChartData {
		a.readResources()
		snap := a.Resources
		if snap == nil {
			return &netChartData{}
		}
		net := snap.Network
		peakRate := 64_000.0
		for _, pt := range snap.NetHistory {
			if pt.RxBytesPerSec > peakRate {
				peakRate = pt.RxBytesPerSec
			}
			if pt.TxBytesPerSec > peakRate {
				peakRate = pt.TxBytesPerSec
			}
		}
		if net.RxBytesPerSec > peakRate {
			peakRate = net.RxBytesPerSec
		}
		if net.TxBytesPerSec > peakRate {
			peakRate = net.TxBytesPerSec
		}
		hasData := net.HasThroughput || len(snap.NetHistory) > 0
		res := &netChartData{
			hasThroughput: net.HasThroughput,
			hasData:       hasData,
			peakRate:      peakRate,
			rxRate:        net.RxBytesPerSec,
			txRate:        net.TxBytesPerSec,
			rxSession:     net.RxSession,
			txSession:     net.TxSession,
		}
		if !hasData {
			return res
		}
		pts := snap.NetHistory
		if len(pts) < 2 {
			now := snap.Taken
			if now.IsZero() {
				now = c.Now()
			}
			pts = []sysmon.NetHistoryPoint{
				{At: now.Add(-2 * time.Second), RxBytesPerSec: net.RxBytesPerSec, TxBytesPerSec: net.TxBytesPerSec},
				{At: now, RxBytesPerSec: net.RxBytesPerSec, TxBytesPerSec: net.TxBytesPerSec},
			}
		}
		n := len(pts)
		xs := normalizeTimeAxis(pts, func(pt sysmon.NetHistoryPoint) time.Time { return pt.At }, 60.0, 0.001)
		ysRx := make([]float32, n)
		ysTx := make([]float32, n)
		for i, pt := range pts {
			ysRx[i] = float32(min(max(pt.RxBytesPerSec/peakRate, 0), 1))
			ysTx[i] = float32(min(max(pt.TxBytesPerSec/peakRate, 0), 1))
		}
		res.xs = xs
		res.ysRx = ysRx
		res.ysTx = ysTx
		return res
	})

	ui.Column().Key("resources-net-card").Style(style.Radius(12), style.Overflow(style.Clip), style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(pal.Divider)).Children(func() {
		ui.Row().Style(style.Padding(14, 16, 8, 16), style.Gap(8), style.Align(style.Center)).Children(func() {
			ui.Text(locales.ResourcesNetCardTitle()).Style(style.FontSize(14), style.FontWeight(600), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
			ui.Show(func() bool { return netMemo.Get().hasThroughput }, func() {
				ui.Text(func() string { return formatRate(netMemo.Get().peakRate) }).
					Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint), style.NoShrink(true), style.SingleLine(true)).ContentTransition(numericTransition)
			})
		})

		ui.Show(func() bool { return netMemo.Get().hasData }, func() {
			ui.Column().Style(style.Padding(2, 16, 12, 16), style.Gap(10)).Children(func() {
				// Live Down / Up throughput row.
				ui.Row().Style(style.Gap(12), style.Align(style.Center), style.Wrap(true)).Children(func() {
					ui.Row().Style(style.Gap(6), style.Align(style.Center), style.Grow(1), style.Basis(0), style.MinWidth(116)).Children(func() {
						ui.Box().Style(style.Width(6.5), style.Height(6.5), style.Radius(3.25), style.Background(style.Palette.Success), style.NoShrink(true))
						clipped(func() string { return "↓ " + locales.ResourcesNetRx(formatRate(netMemo.Get().rxRate)) }).
							Style(style.Font(FontMono), style.FontSize(12), style.FontWeight(600), style.TextColor(style.Palette.Text)).ContentTransition(numericTransition)
					})
					ui.Row().Style(style.Gap(6), style.Align(style.Center), style.Grow(1), style.Basis(0), style.MinWidth(116)).Children(func() {
						ui.Box().Style(style.Width(6.5), style.Height(6.5), style.Radius(3.25), style.Background(pal.Info), style.NoShrink(true))
						clipped(func() string { return "↑ " + locales.ResourcesNetTx(formatRate(netMemo.Get().txRate)) }).
							Style(style.Font(FontMono), style.FontSize(12), style.FontWeight(600), style.TextColor(style.Palette.Text)).ContentTransition(numericTransition)
					})
				})

				// 1-minute dual throughput sparkline (Rx area+line, Tx line).
				sparkBox := ui.Box().Key("resources-net-sparkline").Style(style.Height(52), style.Radius(8), style.Overflow(style.Clip), style.Background(pal.Subtle), style.BorderWidth(1), style.BorderColor(pal.Line)).
					Draw(func(p *ui.Painter, r ui.Rect) {
						d := netMemo.Peek()
						if r.W <= 4 || r.H <= 4 || len(d.xs) < 2 {
							return
						}
						pad := float32(4)
						plot := ui.Rect{X: r.X + pad, Y: r.Y + pad, W: r.W - pad*2, H: r.H - pad*2}
						midY := plot.Y + plot.H*0.5
						p.Fill(ui.Rect{X: plot.X, Y: midY, W: plot.W, H: 1}, pal.Line, 0)
						if rxArea := chart.Area(plot, d.xs, nil, d.ysRx, chart.CurveMonotone); rxArea != nil {
							p.FillPathGradient(rxArea, ui.LinearGradient{
								From:  style.Palette.Success.Alpha(0.24),
								To:    style.Palette.Success.Alpha(0.02),
								Angle: 180,
							})
						}
						if rxLine := chart.Line(plot, d.xs, d.ysRx, chart.CurveMonotone); rxLine != nil {
							p.StrokePath(rxLine, 1.75, style.Palette.Success)
						}
						if txLine := chart.Line(plot, d.xs, d.ysTx, chart.CurveMonotone); txLine != nil {
							p.StrokePath(txLine, 1.5, pal.Info)
						}
					})
				ui.Effect(func() {
					_ = netMemo.Get()
					sparkBox.Repaint()
				})
			})

			// Session cumulative totals footer.
			ui.Box().Style(style.Padding(9, 16), style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0)).Children(func() {
				clipped(func() string {
					d := netMemo.Get()
					return locales.ResourcesNetSession(formatResourcesMem(d.rxSession), formatResourcesMem(d.txSession))
				}).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint))
			})
		}, func() {
			ui.Box().Style(style.Padding(2, 16, 14, 16)).Children(func() {
				ui.Text(locales.ResourcesNetIdle()).Style(style.FontSize(12), style.TextColor(pal.TextFaint))
			})
		})
	})
}

func devCategoryBucketVisual(cat sysmon.DevCategory) (style.Color, string) {
	switch cat {
	case sysmon.CatModels:
		return style.Palette.Warning, locales.ResourcesDevCatModels()
	case sysmon.CatEditorLSP:
		return pal.Info, locales.ResourcesDevCatEditors()
	case sysmon.CatDocker:
		return Accent, locales.ResourcesDevCatDocker()
	case sysmon.CatDevServer, sysmon.CatDatabase:
		return style.Palette.Success, locales.ResourcesDevCatServers()
	default:
		return pal.TextFaint, ""
	}
}

func (a *App) resourcesDevStackCard() {
	type devBucket struct {
		cat   sysmon.DevCategory
		label string
		color style.Color
		bytes uint64
	}
	type devStackModel struct {
		memBytes uint64
		total    uint64
		buckets  []devBucket
		byCat    map[sysmon.DevCategory]devBucket
	}

	devMemo := ui.NewMemo(func() *devStackModel {
		a.readResources()
		if a.Resources == nil {
			return &devStackModel{}
		}
		dev := a.Resources.DevStack
		var modelsBytes, editorsBytes, dockerBytes, serversBytes uint64
		for _, cat := range dev.Categories {
			switch cat.Category {
			case sysmon.CatModels:
				modelsBytes += cat.MemBytes
			case sysmon.CatEditorLSP:
				editorsBytes += cat.MemBytes
			case sysmon.CatDocker:
				dockerBytes += cat.MemBytes
			case sysmon.CatDevServer, sysmon.CatDatabase:
				serversBytes += cat.MemBytes
			}
		}
		var buckets []devBucket
		byCat := make(map[sysmon.DevCategory]devBucket, 4)
		var total uint64
		for _, entry := range []struct {
			cat   sysmon.DevCategory
			bytes uint64
		}{
			{sysmon.CatModels, modelsBytes},
			{sysmon.CatEditorLSP, editorsBytes},
			{sysmon.CatDocker, dockerBytes},
			{sysmon.CatDevServer, serversBytes},
		} {
			if entry.bytes > 0 {
				col, lbl := devCategoryBucketVisual(entry.cat)
				b := devBucket{cat: entry.cat, label: lbl, color: col, bytes: entry.bytes}
				buckets = append(buckets, b)
				byCat[entry.cat] = b
				total += entry.bytes
			}
		}
		slices.SortStableFunc(buckets, func(x, y devBucket) int { return cmp.Compare(y.bytes, x.bytes) })
		return &devStackModel{memBytes: dev.MemBytes, total: total, buckets: buckets, byCat: byCat}
	})

	ui.Column().Key("resources-devstack-card").Style(style.Radius(12), style.Overflow(style.Clip), style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(pal.Divider)).Children(func() {
		ui.Row().Style(style.Padding(14, 16, 8, 16), style.Gap(8), style.Align(style.Center)).Children(func() {
			ui.Text(locales.ResourcesDevStackTitle()).Style(style.FontSize(14), style.FontWeight(600), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
			ui.Show(func() bool { return devMemo.Get().memBytes > 0 }, func() {
				ui.Text(func() string { return formatResourcesMem(devMemo.Get().memBytes) }).
					Style(style.Font(FontMono), style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.NoShrink(true), style.SingleLine(true)).ContentTransition(numericTransition)
			})
		})

		ui.Column().Style(style.Padding(2, 0, 10, 0), style.Gap(8)).Children(func() {
			ui.Show(func() bool { return len(devMemo.Get().buckets) > 0 }, func() {
				// Proportional stacked bar.
				ui.Box().Style(style.Padding(0, 16)).Children(func() {
					barBox := ui.Box().Style(style.Height(7), style.Radius(3.5), style.Overflow(style.Clip), style.Background(pal.Muted)).Draw(func(p *ui.Painter, r ui.Rect) {
						d := devMemo.Peek()
						if r.W <= 0 || d.total == 0 {
							return
						}
						x := r.X
						for i, b := range d.buckets {
							w := float32(float64(b.bytes)/float64(d.total)) * r.W
							if i == len(d.buckets)-1 {
								w = r.X + r.W - x
							}
							if w <= 0 {
								continue
							}
							p.Fill(ui.Rect{X: x, Y: r.Y, W: w, H: r.H}, b.color, 0)
							x += w
						}
					})
					ui.Effect(func() {
						_ = devMemo.Get()
						barBox.Repaint()
					})
				})

				ui.Column().Style(style.Padding(0, 10), style.Gap(2)).Children(func() {
					ui.For(func() []devBucket { return devMemo.Get().buckets },
						func(b devBucket) sysmon.DevCategory { return b.cat },
						func(b devBucket) {
							cat := b.cat
							isActive := func() bool {
								a.readResources()
								return a.resourcesProcCatFilter == cat
							}
							isInactive := func() bool { return !isActive() }
							row := ui.ButtonBase().Key("resources-devcat-"+strconv.Itoa(int(cat))).Style(
								style.Direction(style.Horizontal), style.Gap(7), style.Padding(4, 6), style.Radius(6), style.Align(style.Center),
								style.When(isInactive, style.TextColor(style.Palette.TextMuted), style.Hover(style.Background(pal.RowHover), style.TextColor(style.Palette.Text))),
								style.When(isActive, style.Background(pal.AccentSoft), style.TextColor(style.Palette.Text)),
								colorFade,
							).Label(b.label).OnClick(func() {
								if a.resourcesProcCatFilter == cat {
									a.resourcesProcCatFilter = sysmon.CatOther
								} else {
									a.resourcesProcCatFilter = cat
									a.resourcesProcTab = 0
								}
								a.NotifyResources()
							})
							row.Children(func() {
								ui.Box().Style(style.Width(6), style.Height(6), style.Radius(3), style.Background(b.color), style.NoShrink(true))
								clipped(b.label).Style(style.FontSize(12), style.FontWeight(500), style.Grow(1), style.MinWidth(0))
								ui.Text(func() string {
									if cur, ok := devMemo.Get().byCat[cat]; ok {
										return formatResourcesMem(cur.bytes)
									}
									return formatResourcesMem(0)
								}).Style(style.Font(FontMono), style.FontSize(12), style.TextColor(style.Palette.Text), style.NoShrink(true), style.SingleLine(true))
							})
						})
				})
			}, func() {
				ui.Box().Style(style.Padding(0, 16, 4, 16)).Children(func() {
					ui.Text(locales.ResourcesDevStackEmpty()).Style(style.FontSize(12), style.TextColor(pal.TextFaint))
				})
			})
		})
	})
}

func resourcesThermalPill(state sysmon.ThermalState) {
	var bg, fg style.Color
	var label string
	switch state {
	case sysmon.ThermalNominal:
		bg, fg, label = pal.SuccessSoft, pal.SuccessText, locales.ResourcesThermalNominal()
	case sysmon.ThermalFair:
		bg, fg, label = pal.WarningSoft, pal.WarningText, locales.ResourcesThermalFair()
	case sysmon.ThermalSerious:
		bg, fg, label = pal.WarningSoft, pal.WarningText, locales.ResourcesThermalSerious()
	case sysmon.ThermalCritical:
		bg, fg, label = pal.DangerSoft, pal.DangerText, locales.ResourcesThermalCritical()
	default:
		return
	}
	ui.Box().Style(style.Padding(2, 8), style.Radius(6), style.Background(bg), style.NoShrink(true)).Children(func() {
		ui.Text(label).Style(style.FontSize(11), style.FontWeight(500), style.TextColor(fg), style.SingleLine(true))
	})
}

func resourcesLegendDot[V ui.StringValue](color style.Color, label V) {
	ui.Row().Style(style.Gap(5), style.Align(style.Center), style.NoShrink(true)).Children(func() {
		ui.Box().Style(style.Width(7), style.Height(7), style.Radius(3.5), style.Background(color), style.NoShrink(true))
		ui.Text(label).Style(style.FontSize(11.5), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
	})
}

func resourcesBreakdownRowReactive(dot func() style.Color, label string, value func() string) {
	ui.Row().Style(style.Gap(7), style.Align(style.Center)).Children(func() {
		ui.Box().Style(style.Width(6), style.Height(6), style.Radius(3), style.Background(dot), style.NoShrink(true), colorFade)
		clipped(label).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.Grow(1), style.MinWidth(0))
		ui.Text(value).Style(style.Font(FontMono), style.FontSize(12), style.TextColor(style.Palette.Text), style.NoShrink(true), style.SingleLine(true)).ContentTransition(numericTransition)
	})
}

func resourcesMiniBarReactive(getPct func() float64, getColor func() style.Color, h float32) {
	r := h / 2
	var curPct float64
	var curColor style.Color
	barBox := ui.Box().Style(style.Height(h), style.Radius(r), style.Overflow(style.Clip), style.Background(pal.Muted)).Draw(func(painter *ui.Painter, rect ui.Rect) {
		if rect.W <= 0 || curPct <= 0.1 {
			return
		}
		w := float32(curPct/100.0) * rect.W
		if w < h {
			w = h
		}
		if w > rect.W {
			w = rect.W
		}
		painter.Fill(ui.Rect{X: rect.X, Y: rect.Y, W: w, H: rect.H}, curColor, r)
	})
	ui.Effect(func() {
		curPct = clampPct(getPct())
		curColor = getColor()
		barBox.Repaint()
	})
}

func devCategoryBadgeColors(pal Palette, cat sysmon.DevCategory) (bg, fg style.Color) {
	switch cat {
	case sysmon.CatModels:
		return pal.WarningSoft, pal.WarningText
	case sysmon.CatEditorLSP:
		return pal.InfoSoft, pal.InfoText
	case sysmon.CatDocker:
		return pal.AccentSoft, pal.AccentInk
	case sysmon.CatDevServer, sysmon.CatDatabase:
		return pal.SuccessSoft, pal.SuccessText
	default:
		return pal.Muted, pal.MonoText
	}
}

func resourcesDiskPressure(usedPercent float64) sysmon.MemoryPressure {
	switch {
	case usedPercent >= 90:
		return sysmon.PressureCritical
	case usedPercent >= 75:
		return sysmon.PressureWarning
	default:
		return sysmon.PressureNormal
	}
}

func resourcesPressureColor(p sysmon.MemoryPressure) style.Color {
	switch p {
	case sysmon.PressureWarning:
		return style.Palette.Warning
	case sysmon.PressureCritical:
		return style.Palette.Danger
	default:
		return style.Palette.Success
	}
}

func resourcesPressurePillColors(pal Palette, p sysmon.MemoryPressure) (bg, fg style.Color) {
	switch p {
	case sysmon.PressureWarning:
		return pal.WarningSoft, pal.WarningText
	case sysmon.PressureCritical:
		return pal.DangerSoft, pal.DangerText
	default:
		return pal.SuccessSoft, pal.SuccessText
	}
}

func resourcesPressureLabel(p sysmon.MemoryPressure) string {
	switch p {
	case sysmon.PressureWarning:
		return locales.ResourcesPressureWarning()
	case sysmon.PressureCritical:
		return locales.ResourcesPressureCritical()
	default:
		return locales.ResourcesPressureNormal()
	}
}

func resourcesPressureNote(p sysmon.MemoryPressure) string {
	switch p {
	case sysmon.PressureWarning:
		return locales.ResourcesPressureNoteWarning()
	case sysmon.PressureCritical:
		return locales.ResourcesPressureNoteCritical()
	default:
		return locales.ResourcesPressureNoteNormal()
	}
}

func clampPct(v float64) float64 {
	if math.IsNaN(v) || v < 0 {
		return 0
	}
	if v > 100 {
		return 100
	}
	return v
}

// formatDecimal formats v with a fixed number of fractional digits using the
// active locale's decimal separator (e.g. "3.6" in en, "3,6" in ru/de/fr/es).
func formatDecimal(v float64, digits int) string {
	return i18n.FormatNumber(i18n.Locale(), v, i18n.NumberOptions{
		MinFractionDigits: digits,
		MaxFractionDigits: digits,
		NoGrouping:        true,
	})
}

// formatResourcesMem formats RAM sizes in base-2 GiB/MiB using localized
// unit labels matching OS Activity Monitor / Task Manager conventions.
func formatResourcesMem(b uint64) string {
	const (
		kib = 1024.0
		mib = 1024.0 * kib
		gib = 1024.0 * mib
	)
	fb := float64(b)
	switch {
	case fb >= 1023.5*mib:
		v := fb / gib
		if v >= 100 || math.Abs(v-math.Round(v)) < 0.05 {
			return fmt.Sprintf("%.0f %s", v, locales.UnitGb())
		}
		return formatDecimal(v, 1) + " " + locales.UnitGb()
	case fb >= 1023.5*kib:
		return fmt.Sprintf("%.0f %s", fb/mib, locales.UnitMb())
	case b >= 1024:
		return fmt.Sprintf("%.0f %s", fb/kib, locales.UnitKb())
	case b == 0:
		return "0 " + locales.UnitMb()
	default:
		return fmt.Sprintf("%d %s", b, locales.UnitBytes())
	}
}

// formatResourcesDisk formats storage capacities in decimal KB/MB/GB/TB using
// localized unit labels matching OS Finder / lsblk conventions.
func formatResourcesDisk(b uint64) string {
	const (
		kb = 1000.0
		mb = 1000.0 * kb
		gb = 1000.0 * mb
		tb = 1000.0 * gb
	)
	fb := float64(b)
	switch {
	case fb >= 999.5*gb:
		return formatDecimal(fb/tb, 1) + " " + locales.UnitTb()
	case fb >= 999.5*mb:
		v := fb / gb
		if v >= 10 {
			return fmt.Sprintf("%.0f %s", v, locales.UnitGb())
		}
		return formatDecimal(v, 1) + " " + locales.UnitGb()
	case fb >= 999.5*kb:
		return fmt.Sprintf("%.0f %s", fb/mb, locales.UnitMb())
	case b >= 1000:
		return fmt.Sprintf("%.0f %s", fb/kb, locales.UnitKb())
	default:
		return fmt.Sprintf("%d %s", b, locales.UnitBytes())
	}
}

func formatRate(bytesPerSec float64) string {
	if bytesPerSec < 0 || math.IsNaN(bytesPerSec) {
		bytesPerSec = 0
	}
	const (
		kb = 1000.0
		mb = 1000.0 * kb
		gb = 1000.0 * mb
	)
	switch {
	case bytesPerSec >= 999.5*mb:
		return formatDecimal(bytesPerSec/gb, 1) + " " + locales.UnitGbPerSec()
	case bytesPerSec >= 999.5*kb:
		if bytesPerSec >= 10*mb {
			return fmt.Sprintf("%.0f %s", bytesPerSec/mb, locales.UnitMbPerSec())
		}
		return formatDecimal(bytesPerSec/mb, 1) + " " + locales.UnitMbPerSec()
	case bytesPerSec >= kb:
		return fmt.Sprintf("%.0f %s", bytesPerSec/kb, locales.UnitKbPerSec())
	default:
		return "0 " + locales.UnitKbPerSec()
	}
}
