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
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/chart"

	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/sysmon"
	"github.com/Blinks44/hearth/locales"
)

const resourcesPage = "/system/resources"

func (a *App) resourcesView(c *ui.Context, p page) {
	t := c.Theme()
	pal := Colors(t)

	subtitle := p.subtitle()
	if a.Resources != nil {
		if meta := a.resourcesMetaLine(a.Resources); meta != "" {
			subtitle = meta
		}
	}

	ui.Column(c).Fill().Children(func() {
		a.headerWith(c, p.title(), subtitle, headerExtras{
			after: func() {
				a.resourcesHeaderActions(c)
			},
		})

		if a.Resources == nil {
			ui.Column(c.Key("resources-loading")).Grow(1).Center().Gap(10).Padding(0, 28).Children(func() {
				ui.Icon(c, Icon("activity")).Size(28, 28).TextColor(pal.TextFaint)
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					if a.ResourcesRefreshing {
						ui.Spinner(c).Size(14, 14).TextColor(t.TextMuted)
					}
					ui.Text(c, locales.ResourcesLoading()).TextColor(t.TextMuted)
				})
			})
			return
		}

		snap := a.Resources
		ui.Scroll(c.Key("resources-scroll")).Grow(1).Children(func() {
			ui.Column(c).Padding(22, 28, 28, 28).Gap(16).Children(func() {
				a.resourcesTopRow(c, snap)
				columns(c, 14, func() {
					a.resourcesCPUCard(c, snap)
					a.resourcesProcessesCard(c, snap)
				}, func() {
					a.resourcesMemoryCard(c, snap.Memory)
					a.resourcesDiskCard(c, snap.Disk)
					a.resourcesProcessDetailCard(c, snap)
					a.resourcesDevStackCard(c, snap.DevStack)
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

func (a *App) resourcesHeaderActions(c *ui.Context) {
	t := c.Theme()
	pal := Colors(t)

	// Clear polling status button: "Every 2s" / "Paused".
	// Keep a constant 1px border (transparent at rest) so hover never shifts
	// adjacent header controls.
	pollBg, pollFg, pollDot := pal.SuccessSoft, pal.SuccessText, t.Success
	pollLabel := locales.ResourcesPollingActive()
	if a.ResourcesPaused {
		pollBg, pollFg, pollDot = pal.Muted, t.TextMuted, pal.TextFaint
		pollLabel = locales.ResourcesPollingPaused()
	}
	pollBtn := ui.ButtonBase(c.Key("resources-polling-toggle")).Row().Height(controlHeight).
		Padding(0, 10).Gap(6).Radius(7).AlignItems(ui.Center).
		Background(pollBg).BorderWidth(1).BorderColor(ui.Transparent).
		Label(pollLabel).Tooltip(locales.ResourcesPollingTooltip()).
		OnClick(func() {
			a.ResourcesPaused = !a.ResourcesPaused
			if !a.ResourcesPaused && a.RefreshResources != nil && !a.ResourcesRefreshing {
				a.RefreshResources(true)
			}
		})
	if pollBtn.Hovered() {
		pollBtn.BorderColor(pal.ControlBorder)
	}
	pollBtn.Children(func() {
		ui.Box(c).Size(6, 6).Radius(3).Background(pollDot).Shrink(0)
		ui.Text(c, pollLabel).FontSize(12).FontWeight(500).TextColor(pollFg).SingleLine()
	})

	// Manual refresh button.
	btn := ui.Button(c.Key("resources-refresh"), "").Label(locales.ResourcesRefresh()).
		Height(controlHeight).Padding(0, 12).
		Disabled(a.RefreshResources == nil || a.ResourcesRefreshing).
		OnClick(func() {
			if a.RefreshResources != nil {
				a.RefreshResources(true)
			}
		})
	btn.Children(func() {
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			spinIcon(c, "refresh-cw", 13, t.TextMuted, a.ResourcesRefreshing)
			ui.Text(c, locales.ResourcesRefresh()).FontSize(12.5).FontWeight(500).SingleLine()
		})
	})
}

func (a *App) resourcesTopRow(c *ui.Context, snap *sysmon.Snapshot) {
	t := c.Theme()
	pal := Colors(t)

	cpuDot := Accent
	if snap.CPU.Total >= 90 {
		cpuDot = t.Danger
	}
	cpuSub := fmt.Sprintf("%s · %s",
		locales.ResourcesCpuUser(int(math.Round(snap.CPU.User))),
		locales.ResourcesCpuSys(int(math.Round(snap.CPU.System))),
	)
	if snap.CPU.HasHybrid {
		cpuSub = fmt.Sprintf("P %.0f%% · E %.0f%%", math.Round(snap.CPU.PerfPercent), math.Round(snap.CPU.EffPercent))
	}

	memDot := resourcesPressureColor(t, snap.Memory.Pressure)
	memSub := fmt.Sprintf("%.0f%% · %s", math.Round(snap.Memory.UsedPercent), resourcesPressureLabel(snap.Memory.Pressure))

	diskPressure := resourcesDiskPressure(snap.Disk.UsedPercent)
	diskDot := resourcesPressureColor(t, diskPressure)
	diskVal := "—"
	diskSub := "—"
	if snap.Disk.Total > 0 {
		diskVal = formatResourcesDisk(snap.Disk.Free)
		diskSub = locales.ResourcesFreeOf(formatResourcesDisk(snap.Disk.Total))
	}

	devVal := formatResourcesMem(snap.DevStack.MemBytes)
	devSub := locales.ResourcesDevStackSub(int(math.Round(snap.DevStack.CPUPercent)), snap.DevStack.ProcessCount)

	kpiStrip(c, func() {
		resourcesKpiCard(c, "cpu", cpuDot, locales.ResourcesKpiCpu(), fmt.Sprintf("%.0f%%", math.Round(snap.CPU.Total)), cpuSub)
		resourcesKpiCard(c, "mem", memDot, locales.ResourcesKpiMemory(), formatResourcesMem(snap.Memory.Used), memSub)
		resourcesKpiCard(c, "disk", diskDot, locales.ResourcesKpiDisk(), diskVal, diskSub)
		resourcesKpiCard(c, "dev", pal.Info, locales.ResourcesKpiDevStack(), devVal, devSub)
	})
}

// resourcesKpiCard renders a top-row live metric card with equal flex share
// and no width transition, so values updating every 2 seconds never shift
// adjacent cards.
func resourcesKpiCard(c *ui.Context, id string, dot ui.Color, label, value, caption string) {
	t := c.Theme()
	pal := Colors(t)
	ui.Column(c.Key("resources-kpi-"+id)).Grow(1).Basis(0).MinWidth(0).Gap(3).Padding(10, 12).Radius(10).
		Background(pal.Subtle).BorderWidth(1).BorderColor(pal.Line).Children(func() {
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Box(c).Size(7, 7).Radius(3.5).Background(dot).Shrink(0)
			ui.Text(c, label).FontSize(11.5).TextColor(t.TextMuted).SingleLine()
		})
		clipped(c, value).Font(FontMono).FontSize(14).FontWeight(600)
		clipped(c, caption).FontSize(11).TextColor(pal.TextFaint)
	})
}

const (
	resourcesRange1m  = 0
	resourcesRange1h  = 1
	resourcesRange12h = 2
)

func (a *App) resourcesCPUCard(c *ui.Context, snap *sysmon.Snapshot) {
	t := c.Theme()
	pal := Colors(t)
	cpu := snap.CPU

	ui.Column(c.Key("resources-cpu-card")).Radius(12).Clip().Background(t.Background).
		BorderWidth(1).BorderColor(pal.Divider).Children(func() {
		// Card header: title + total % + thermal badge + right range selector (1m / 1h / 12h).
		ui.Row(c).Padding(14, 16, 4, 16).Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Grow(1).MinWidth(0).Children(func() {
				ui.Text(c, locales.ResourcesCpuCardTitle()).FontSize(14).FontWeight(600).SingleLine()
				ui.Text(c, fmt.Sprintf("%.0f%%", math.Round(cpu.Total))).
					Font(FontMono).FontSize(14).FontWeight(600).TextColor(Accent).MinWidth(34).SingleLine()
				if cpu.Thermal != sysmon.ThermalUnknown {
					resourcesThermalPill(c, cpu.Thermal)
				}
			})
			rangeLabels := []string{
				locales.ResourcesRange1m(),
				locales.ResourcesRange1h(),
				locales.ResourcesRange12h(),
			}
			prevRange := a.resourcesChartRange
			seg := ui.SegmentedBase(c.Key("resources-cpu-range"), &a.resourcesChartRange, len(rangeLabels))
			seg.Track.Gap(2).Padding(2).Radius(8).Background(pal.Subtle).
				BorderWidth(1).BorderColor(pal.Line).Shrink(0).Children(func() {
				var activeEl ui.Element
				hasActive := false
				for i, lbl := range rangeLabels {
					active := a.resourcesChartRange == i
					s := seg.Segment(i).Height(22).Padding(0, 8).Radius(6).Center().Label(lbl).
						BorderWidth(1).BorderColor(ui.Transparent)
					fg := t.TextMuted
					weight := 400
					if active {
						activeEl = s
						hasActive = true
						if !canSlideIndicator(seg.Track, s) {
							s.Background(t.Background).BorderColor(pal.Divider)
						}
						fg = t.Text
						weight = 500
					} else if s.Hovered() {
						fg = t.Text
					}
					s.Children(func() {
						ui.Text(c, lbl).FontSize(11).FontWeight(weight).TextColor(fg).SingleLine()
					})
				}
				if hasActive {
					slidingIndicator(c, "resources-cpu-range", seg.Track, activeEl, 1, func(pill ui.Element) {
						pill.Radius(6).Background(t.Background).BorderWidth(1).BorderColor(pal.Divider)
					})
				}
			})
			if a.resourcesChartRange != prevRange {
				a.resourcesChartHover = -1
			}
		})

		// Subtle legend sub-row: User / Sys / Load.
		ui.Row(c).Padding(0, 16, 6, 16).Gap(10).AlignItems(ui.Center).Wrap().Children(func() {
			resourcesLegendDot(c, Accent, locales.ResourcesCpuUser(int(math.Round(cpu.User))))
			resourcesLegendDot(c, t.Warning, locales.ResourcesCpuSys(int(math.Round(cpu.System))))
			if cpu.HasLoadAvg {
				ui.Box(c).Grow(1).MinWidth(0).Height(1)
				ui.Text(c, locales.ResourcesCpuLoad(formatDecimal(cpu.Load1, 2))).
					Font(FontMono).FontSize(11).TextColor(pal.TextFaint).SingleLine()
			}
		})

		// Multi-range CPU history area + line chart.
		a.resourcesCPUChart(c, snap)

		// Per-core utilization capsules (adaptive to any logical core count).
		if len(cpu.Cores) > 0 {
			a.resourcesCoreGrid(c, cpu)
		}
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
			maxGapSec:  6,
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

func selectCPUHistoryPoints(snap *sysmon.Snapshot, mode int, spec cpuChartRangeSpec) []sysmon.HistoryPoint {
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
			at = time.Now()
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

func (a *App) resourcesCPUChart(c *ui.Context, snap *sysmon.Snapshot) {
	t := c.Theme()
	pal := Colors(t)

	spec := cpuChartRangeConfig(a.resourcesChartRange)
	pts := selectCPUHistoryPoints(snap, a.resourcesChartRange, spec)

	n := len(pts)
	xs := make([]float32, n)
	ysTotal := make([]float32, n)
	ysSys := make([]float32, n)
	lastAt := pts[n-1].At
	useTime := !lastAt.IsZero() && !pts[0].At.IsZero() && lastAt.After(pts[0].At)
	slots := float32(max(n-1, 1))
	for i, pt := range pts {
		var x float32
		if useTime {
			age := lastAt.Sub(pt.At).Seconds()
			if age < 0 {
				age = 0
			}
			x = float32(1.0 - age/spec.windowSec)
		} else {
			x = float32(i) / slots
		}
		if x < 0 {
			x = 0
		}
		if x > 1 {
			x = 1
		}
		if i > 0 && x <= xs[i-1] {
			x = min(xs[i-1]+0.0005, 1)
		}
		xs[i] = x
		ysTotal[i] = float32(clampPct(pt.Total) / 100.0)
		ysSys[i] = float32(clampPct(pt.System) / 100.0)
	}
	xs[n-1] = 1
	segs := splitCPUHistorySegments(pts, spec.maxGapSec)

	axes := chart.Axes{
		Left: []chart.Tick{
			{At: 0, Value: 0, Label: "0%"},
			{At: 0.5, Value: 50, Label: "50%"},
			{At: 1, Value: 100, Label: "100%"},
		},
		Bottom: spec.bottomTicks,
		Label: func(_ chart.Side, tk chart.Tick) {
			ui.Text(c, tk.Label).NoWrap().Font(FontMono).FontSize(10).TextColor(pal.TextFaint)
		},
	}

	if a.resourcesChartHover >= n {
		a.resourcesChartHover = -1
	}

	ui.Box(c.Key("resources-cpu-chart-box")).Padding(4, 30, 12, 12).Children(func() {
		chart.Plot(c.Key("resources-cpu-plot"), axes, func(area ui.Element) {
			for _, y := range []float32{0, 0.5, 1} {
				chart.RuleY(c, y, 1).Background(pal.Line)
			}
			area.Draw(func(p *ui.Painter, r ui.Rect) {
				if r.W <= 2 || r.H <= 2 {
					return
				}
				for _, seg := range segs {
					s, e := seg[0], seg[1]
					if e-s < 2 {
						// Isolated point after a pause or sleep gap: render a clean dot
						// instead of connecting across missing time with a false step.
						px := r.X + xs[s]*r.W
						py := r.Y + (1-ysTotal[s])*r.H
						p.Fill(ui.Rect{X: px - 2.5, Y: py - 2.5, W: 5, H: 5}, Accent, 2.5)
						continue
					}
					sxs := xs[s:e]
					st := ysTotal[s:e]
					ss := ysSys[s:e]
					if totalArea := chart.Area(r, sxs, nil, st, chart.CurveMonotone); totalArea != nil {
						p.FillPathGradient(totalArea, ui.LinearGradient{
							From:  Accent.Alpha(0.24),
							To:    Accent.Alpha(0.02),
							Angle: 180,
						})
					}
					if sysArea := chart.Area(r, sxs, nil, ss, chart.CurveMonotone); sysArea != nil {
						p.FillPath(sysArea, t.Warning.Alpha(0.20))
					}
					if totalLine := chart.Line(r, sxs, st, chart.CurveMonotone); totalLine != nil {
						p.StrokePath(totalLine, 2, Accent)
					}
				}
			})

			describe := func(i int) string {
				if i < 0 || i >= len(pts) {
					return ""
				}
				pct := int(math.Round(pts[i].Total))
				if i == len(pts)-1 {
					return locales.ResourcesCpuHoverNow(pct)
				}
				sec := int(math.Round(pts[len(pts)-1].At.Sub(pts[i].At).Seconds()))
				if sec <= 0 {
					sec = int(spec.fallbackDt.Seconds()) * (len(pts) - 1 - i)
				}
				return formatCPUHoverTip(sec, pct)
			}

			chart.Select(c, area, &a.resourcesChartHover, xs, describe)
			if i := a.resourcesChartHover; i >= 0 && i < len(pts) {
				chart.RuleX(c, xs[i], 1).Background(pal.ControlBorder)
				chart.Point(c, xs[i], ysTotal[i], 8, 8).Radius(4).Background(Accent).
					BorderWidth(2).BorderColor(t.Background)
				hAlign := ui.Center
				if xs[i] < 0.22 {
					hAlign = ui.Start
				} else if xs[i] > 0.78 {
					hAlign = ui.End
				}
				vAlign := ui.End
				yAnchor := ysTotal[i] + 0.08
				if ysTotal[i] > 0.72 {
					vAlign = ui.Start
					yAnchor = ysTotal[i] - 0.08
				}
				chart.Anchor(c, xs[i], yAnchor, hAlign, vAlign, func() {
					ui.Text(c.Key("resources-chart-tooltip"), describe(i)).NoWrap().
						Padding(3, 8).Radius(6).Background(t.Text).
						Font(FontMono).FontSize(10.5).FontWeight(500).TextColor(t.Background)
				})
			}
		}).Height(124).Gap(6)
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

func (a *App) resourcesCoreGrid(c *ui.Context, cpu sysmon.CPUSnapshot) {
	t := c.Theme()
	pal := Colors(t)
	cores := cpu.Cores

	var peak float64
	for _, core := range cores {
		if core.Percent > peak {
			peak = core.Percent
		}
	}

	rows, cols, trackH, radius, gap, showLabels := coreGridLayout(len(cores))

	ui.Column(c.Key("resources-cores")).BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).
		Padding(12, 16, 14, 16).Gap(8).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
			ui.Text(c, locales.ResourcesCoresHeading(len(cores))).
				FontSize(12).FontWeight(500).TextColor(t.TextMuted).Grow(1).MinWidth(0).SingleLine()
			ui.Row(c).Gap(10).AlignItems(ui.Center).Shrink(0).Children(func() {
				if cpu.HasHybrid {
					resourcesLegendDot(c, Accent, locales.ResourcesPerfCores(cpu.PerfCores, int(math.Round(cpu.PerfPercent))))
					resourcesLegendDot(c, Accent.Alpha(0.50), locales.ResourcesEffCores(cpu.EffCores, int(math.Round(cpu.EffPercent))))
				} else {
					ui.Text(c, locales.ResourcesCoresPeak(int(math.Round(peak)))).
						Font(FontMono).FontSize(11).TextColor(pal.TextFaint).SingleLine()
				}
			})
		})

		for r := range rows {
			start := r * cols
			end := min(start+cols, len(cores))
			rowCores := cores[start:end]
			ui.Row(c.Key("core-row-" + strconv.Itoa(r))).Gap(gap).AlignItems(ui.End).Children(func() {
				for _, core := range rowCores {
					resourcesCoreCapsule(c, core, trackH, radius, showLabels, len(cores) <= 4)
				}
				// Pad the last row so column widths match previous rows.
				for pad := len(rowCores); pad < cols; pad++ {
					ui.Box(c.Key("core-pad-" + strconv.Itoa(pad))).Grow(1).Basis(0).MinWidth(0).Height(1)
				}
			})
		}
	})
}

func resourcesCoreCapsule(c *ui.Context, core sysmon.CoreUsage, trackH, radius float32, showLabel, capMaxWidth bool) {
	t := c.Theme()
	pal := Colors(t)
	pct := clampPct(core.Percent)

	fillColor := coreCapsuleColor(t, core)
	tip := fmt.Sprintf("%s: %.0f%% (%s, %s)",
		core.Label, math.Round(pct),
		locales.ResourcesCpuUser(int(math.Round(core.User))),
		locales.ResourcesCpuSys(int(math.Round(core.System))),
	)

	col := ui.Column(c.Key("core-" + strconv.Itoa(core.Index))).Grow(1).Basis(0).MinWidth(0).
		Gap(4).AlignItems(ui.Stretch).Tooltip(tip)
	if capMaxWidth {
		col.MaxWidth(76)
	}
	col.Children(func() {
		ui.Box(c).Height(trackH).Radius(radius).Clip().Background(pal.Muted).
			Draw(func(p *ui.Painter, r ui.Rect) {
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
				p.Fill(barR, fillColor, min(radius, h/2))
			})
		if showLabel {
			ui.Text(c, core.Label).Font(FontMono).FontSize(10).TextColor(pal.TextFaint).
				TextAlign(ui.Center).SingleLine()
		}
	})
}

func coreCapsuleColor(t *ui.Theme, core sysmon.CoreUsage) ui.Color {
	if core.Percent >= 90 {
		return t.Danger
	}
	if core.Kind == sysmon.CoreEfficiency {
		return Accent.Alpha(0.52)
	}
	return Accent
}

func (a *App) resourcesProcessesCard(c *ui.Context, snap *sysmon.Snapshot) {
	t := c.Theme()
	pal := Colors(t)

	devCount := 0
	for _, pr := range snap.Processes {
		if pr.Category != sysmon.CatOther {
			devCount++
		}
	}

	sortOptions := []string{locales.ResourcesProcsSortCpu(), locales.ResourcesProcsSortMem()}
	if a.resourcesProcSort < 0 || a.resourcesProcSort >= len(sortOptions) {
		a.resourcesProcSort = 0
	}
	a.resourcesProcSortLabel = sortOptions[a.resourcesProcSort]

	filtered := a.filterAndSortProcesses(snap.Processes)

	ui.Column(c.Key("resources-procs-card")).Radius(12).Clip().Background(t.Background).
		BorderWidth(1).BorderColor(pal.Divider).Children(func() {
		// Card header: title + filter segmented + sort select.
		ui.Row(c).Padding(12, 16).Gap(10).AlignItems(ui.Center).Wrap().Children(func() {
			ui.Text(c, locales.ResourcesProcsTitle()).FontSize(14).FontWeight(600).SingleLine()

			seg := ui.SegmentedBase(c.Key("resources-proc-filter"), &a.resourcesProcTab, 2)
			seg.Track.Gap(2).Padding(2).Radius(7).Background(pal.Muted).Children(func() {
				tabs := []struct {
					label string
					count int
				}{
					{locales.ResourcesProcsFilterDev(), devCount},
					{locales.ResourcesProcsFilterAll(), len(snap.Processes)},
				}
				var activeEl ui.Element
				var hasActive bool
				for i, tab := range tabs {
					s := seg.Segment(i).Gap(5).Padding(4, 10).Radius(6).AlignItems(ui.Center).Label(tab.label)
					color := t.TextMuted
					if i == a.resourcesProcTab {
						activeEl = s
						hasActive = true
						if !canSlideIndicator(seg.Track, s) {
							s.Background(t.Background).Shadow(0, 1, 2, 0, t.Text.Alpha(0.1))
						}
						color = t.Text
					}
					s.Children(func() {
						ui.Text(c, tab.label).FontSize(12).TextColor(color).SingleLine()
						if tab.count > 0 {
							ui.Text(c, strconv.Itoa(tab.count)).FontSize(11).TextColor(pal.TextFaint).SingleLine()
						}
					})
				}
				if hasActive {
					slidingIndicator(c, "resources-proc-filter", seg.Track, activeEl, 0, func(pill ui.Element) {
						pill.Radius(6).Background(t.Background).Shadow(0, 1, 2, 0, t.Text.Alpha(0.1))
					})
				}
			})

			ui.Box(c).Grow(1).MinWidth(0).Height(1)
			ui.SearchField(c.Key("resources-proc-search"), &a.resourcesProcQuery).Bind(&a.filterField).
				Placeholder(locales.ResourcesProcsSearchPlaceholder()).Height(controlHeight).Width(200)
			styledSelect(c.Key("resources-proc-sort"), &a.resourcesProcSortLabel, sortOptions).Width(132).OnChange(func() {
				if idx := slices.Index(sortOptions, a.resourcesProcSortLabel); idx >= 0 {
					a.resourcesProcSort = idx
				}
			})
		})

		// Table header.
		ui.Row(c).Padding(7, 16).Gap(10).Background(pal.Subtle).
			BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).AlignItems(ui.Center).Children(func() {
			ui.Text(c, locales.ResourcesProcsColProcess()).FontSize(10.5).FontWeight(600).
				TextColor(pal.TextFaint).Grow(1).MinWidth(0).SingleLine()
			ui.Text(c, locales.ResourcesProcsColTool()).FontSize(10.5).FontWeight(600).
				TextColor(pal.TextFaint).Width(148).Shrink(0).SingleLine()
			ui.Text(c, locales.ResourcesProcsColCpu()).FontSize(10.5).FontWeight(600).
				TextColor(pal.TextFaint).Width(82).Shrink(0).SingleLine()
			ui.Text(c, locales.ResourcesProcsColMem()).FontSize(10.5).FontWeight(600).
				TextColor(pal.TextFaint).Width(74).Shrink(0).TextAlign(ui.End).SingleLine()
			ui.Box(c).Width(24).Shrink(0).Height(1)
		})

		if len(filtered) == 0 {
			ui.Box(c.Key("resources-procs-empty")).Padding(20, 16).Children(func() {
				ui.Text(c, locales.ResourcesProcsEmpty()).FontSize(12.5).TextColor(t.TextMuted)
			})
			return
		}

		const maxRows = 20
		if len(filtered) > maxRows {
			filtered = filtered[:maxRows]
		}
		for _, proc := range filtered {
			a.resourcesProcessRow(c, proc)
		}
	})
}

func (a *App) selectProcess(pid int) {
	if a.resourcesSelectedPID == pid {
		a.resourcesSelectedPID = 0
		a.resourcesProcDetail = sysmon.ProcessDetail{}
		a.resourcesProcDetailLoading = false
		return
	}
	a.resourcesSelectedPID = pid
	a.resourcesProcDetail = sysmon.ProcessDetail{PID: pid}
	if a.ReadProcessDetail == nil {
		a.resourcesProcDetailLoading = false
		return
	}
	a.resourcesProcDetailLoading = true
	a.ReadProcessDetail(pid, func(detail sysmon.ProcessDetail) {
		if a.resourcesSelectedPID != pid {
			return
		}
		a.resourcesProcDetail = detail
		a.resourcesProcDetailLoading = false
	})
}

func (a *App) filterAndSortProcesses(procs []sysmon.ProcessInfo) []sysmon.ProcessInfo {
	q := strings.ToLower(strings.TrimSpace(a.resourcesProcQuery))
	out := make([]sysmon.ProcessInfo, 0, len(procs))
	for _, p := range procs {
		if a.resourcesProcTab == 0 && p.Category == sysmon.CatOther {
			continue
		}
		if q != "" && !processMatchesQuery(p, q) {
			continue
		}
		out = append(out, p)
	}
	if a.resourcesProcSort == 1 {
		slices.SortStableFunc(out, func(x, y sysmon.ProcessInfo) int {
			if c := cmp.Compare(y.MemBytes, x.MemBytes); c != 0 {
				return c
			}
			return cmp.Compare(y.CPU, x.CPU)
		})
	} else {
		slices.SortStableFunc(out, func(x, y sysmon.ProcessInfo) int {
			if c := cmp.Compare(y.CPU, x.CPU); c != 0 {
				return c
			}
			return cmp.Compare(y.MemBytes, x.MemBytes)
		})
	}
	return out
}

func processMatchesQuery(p sysmon.ProcessInfo, q string) bool {
	if strings.Contains(strings.ToLower(p.Name), q) ||
		strings.Contains(strconv.Itoa(p.PID), q) ||
		strings.Contains(strings.ToLower(p.Detail), q) ||
		strings.Contains(strings.ToLower(p.Project), q) ||
		strings.Contains(strings.ToLower(p.Badge), q) ||
		strings.Contains(strings.ToLower(p.CWD), q) {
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

func (a *App) resourcesProcessRow(c *ui.Context, proc sysmon.ProcessInfo) {
	t := c.Theme()
	pal := Colors(t)

	sub := "PID " + strconv.Itoa(proc.PID)
	if proc.Detail != "" {
		sub += " · " + proc.Detail
	}

	plan, canStop := ops.SystemProcessPlan(proc.PID, proc.Name, proc.Path, proc.Own, func(context.Context) bool {
		return ops.ProcessAlive(proc.PID)
	})

	selected := a.resourcesSelectedPID == proc.PID
	childClicked := false
	row := ui.Row(c.Key("proc-"+strconv.Itoa(proc.PID))).Padding(10, 16).Gap(10).AlignItems(ui.Center).
		BorderWidth(1, 0, 0, 0).BorderColor(pal.Line)
	if selected {
		row.Background(pal.AccentSoft)
	} else if row.Hovered() {
		row.Background(pal.Subtle)
	}
	row.Children(func() {
		// Process name + redacted detail.
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			clipped(c, proc.Name).FontSize(13).FontWeight(500)
			clipped(c, sub).Font(FontMono).FontSize(11).TextColor(pal.TextFaint)
		})

		// Attribution badges (Category + Project / Port).
		ui.Row(c).Width(148).Shrink(0).Gap(5).AlignItems(ui.Center).Clip().Children(func() {
			if proc.Badge != "" {
				bg, fg := devCategoryBadgeColors(pal, proc.Category)
				ui.Box(c).Padding(2, 7).Radius(6).Background(bg).Shrink(0).Children(func() {
					ui.Text(c, proc.Badge).FontSize(11).FontWeight(500).TextColor(fg).SingleLine()
				})
			}
			extra := proc.Project
			if extra == "" && proc.Port != "" {
				extra = ":" + proc.Port
			}
			if extra != "" {
				ui.Box(c).Padding(2, 6).Radius(6).Background(pal.Muted).Shrink(1).MinWidth(0).Children(func() {
					clipped(c, extra).Font(FontMono).FontSize(10.5).TextColor(t.TextMuted)
				})
			}
		})

		// CPU % + mini bar.
		cpuPct := clampPct(proc.CPU)
		cpuColor := t.Text
		barColor := Accent
		if cpuPct >= 25 {
			cpuColor = pal.AccentInk
		}
		if cpuPct >= 75 {
			cpuColor = pal.DangerText
			barColor = t.Danger
		}
		ui.Column(c).Width(82).Shrink(0).Gap(4).Children(func() {
			ui.Text(c, formatDecimal(proc.CPU, 1)+"%").Font(FontMono).FontSize(12).
				FontWeight(500).TextColor(cpuColor).SingleLine()
			resourcesMiniBar(c, cpuPct, barColor, 4)
		})

		// Memory.
		ui.Text(c, formatResourcesMem(proc.MemBytes)).Font(FontMono).FontSize(12).
			TextColor(t.Text).Width(74).Shrink(0).TextAlign(ui.End).SingleLine()

		// Safe Stop action (only when ops.SystemProcessPlan allows it).
		if canStop {
			p := plan
			dangerIconButton(c, "proc-stop-"+strconv.Itoa(proc.PID), "square",
				locales.ResourcesProcsStopTooltip(proc.Name), rowControlHeight, func() {
					childClicked = true
					a.Propose(p)
				})
		} else {
			disabledIconButton(c.Key("proc-stop-"+strconv.Itoa(proc.PID)), "square", locales.ResourcesProcsStopTooltip(proc.Name))
		}
	})
	if row.Clicked() && !childClicked {
		a.selectProcess(proc.PID)
	}
}

func (a *App) resourcesProcessDetailCard(c *ui.Context, snap *sysmon.Snapshot) {
	if a.resourcesSelectedPID == 0 {
		return
	}
	var proc sysmon.ProcessInfo
	found := false
	for _, p := range snap.Processes {
		if p.PID == a.resourcesSelectedPID {
			proc = p
			found = true
			break
		}
	}
	if !found {
		a.resourcesSelectedPID = 0
		return
	}

	t := c.Theme()
	pal := Colors(t)

	cwd := proc.CWD
	threads := proc.Threads
	if a.resourcesProcDetail.PID == proc.PID {
		if a.resourcesProcDetail.CWD != "" {
			cwd = a.resourcesProcDetail.CWD
		}
		if a.resourcesProcDetail.Threads > 0 {
			threads = a.resourcesProcDetail.Threads
		}
	}
	ports := proc.Ports
	if len(ports) == 0 && proc.Port != "" {
		ports = []string{proc.Port}
	}
	cmdText := cmp.Or(strings.Join(proc.Args, " "), proc.Path, proc.Detail, proc.Name)
	plan, canStop := ops.SystemProcessPlan(proc.PID, proc.Name, proc.Path, proc.Own, func(context.Context) bool {
		return ops.ProcessAlive(proc.PID)
	})

	ui.Column(c.Key("resources-proc-detail-card")).Radius(12).Clip().Background(t.Background).
		BorderWidth(1).BorderColor(pal.Divider).Children(func() {
		// Header.
		ui.Row(c).Padding(12, 16).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					clipped(c, proc.Name).FontSize(14).FontWeight(600)
					if proc.Badge != "" {
						bg, fg := devCategoryBadgeColors(pal, proc.Category)
						ui.Box(c).Padding(2, 7).Radius(6).Background(bg).Shrink(0).Children(func() {
							ui.Text(c, proc.Badge).FontSize(10.5).FontWeight(500).TextColor(fg).SingleLine()
						})
					}
				})
				ui.Text(c, locales.ResourcesDetailTitle()).FontSize(11.5).TextColor(pal.TextFaint).SingleLine()
			})
			iconButton(c.Key("proc-detail-close"), "x", locales.ResourcesDetailClose()).OnClick(func() {
				a.resourcesSelectedPID = 0
			})
		})

		// Metrics row: PID, PPID, Threads, CPU, RAM.
		ui.Row(c).Padding(10, 16).Gap(12).Wrap().BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).Children(func() {
			procDetailStat(c, "PID", strconv.Itoa(proc.PID))
			ppidVal := "—"
			if proc.PPID > 0 {
				ppidVal = strconv.Itoa(proc.PPID)
			}
			procDetailStat(c, locales.ResourcesDetailParent(), ppidVal)
			threadVal := "—"
			if threads > 0 {
				threadVal = strconv.Itoa(threads)
			} else if a.resourcesProcDetailLoading {
				threadVal = "…"
			}
			procDetailStat(c, locales.ResourcesDetailThreads(), threadVal)
			procDetailStat(c, locales.ResourcesKpiCpu(), formatDecimal(proc.CPU, 1)+"%")
			procDetailStat(c, locales.ResourcesKpiMemory(), formatResourcesMem(proc.MemBytes))
		})

		// Working directory.
		if cwd != "" || a.resourcesProcDetailLoading {
			ui.Column(c).Padding(10, 16).Gap(4).BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).Children(func() {
				ui.Text(c, locales.ResourcesDetailCwd()).FontSize(11).FontWeight(500).TextColor(pal.TextFaint).SingleLine()
				if cwd == "" {
					ui.Text(c, "…").Font(FontMono).FontSize(11.5).TextColor(pal.TextFaint)
				} else {
					ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
						clipped(c, tilde(cwd, a.Home)).Font(FontMono).FontSize(11.5).Grow(1).MinWidth(0)
						a.pathActions(c, "proc-detail-cwd", cwd)
					})
				}
			})
		}

		// Listening ports.
		if len(ports) > 0 {
			pidStr := strconv.Itoa(proc.PID)
			portAddrs := map[string][]string{}
			for _, row := range a.portRows() {
				if row.PID == pidStr {
					portAddrs[row.Port] = row.Addresses
				}
			}
			ui.Column(c).Padding(10, 16).Gap(6).BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).Children(func() {
				ui.Text(c, locales.ResourcesDetailPorts()).FontSize(11).FontWeight(500).TextColor(pal.TextFaint).SingleLine()
				ui.Row(c).Gap(6).Wrap().Children(func() {
					for _, port := range ports {
						p := port
						u := listenerURLFor(p, portAddrs[p])
						btn := ui.ButtonBase(c.Key("proc-port:"+p)).Row().Padding(3, 8).Radius(6).Gap(4).AlignItems(ui.Center).
							Background(pal.Muted).Label(locales.ResourcesDetailOpenPort(p)).
							OnClick(func() { c.OpenURL(u) })
						if btn.Hovered() {
							btn.Background(pal.AccentSoft)
						}
						btn.Children(func() {
							ui.Text(c, ":"+p).Font(FontMono).FontSize(11).FontWeight(500).TextColor(t.Text).SingleLine()
							ui.Icon(c, Icon("external-link")).Size(11, 11).TextColor(pal.TextFaint)
						})
					}
				})
			})
		}

		// Redacted command line.
		ui.Column(c).Padding(10, 16).Gap(4).BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).Children(func() {
			ui.Text(c, locales.ResourcesDetailCommand()).FontSize(11).FontWeight(500).TextColor(pal.TextFaint).SingleLine()
			ui.Box(c).Padding(8, 10).Radius(8).Background(pal.Subtle).BorderWidth(1).BorderColor(pal.Line).Children(func() {
				ui.Text(c, cmdText).Font(FontMono).FontSize(11).TextColor(t.TextMuted).Wrap().Selectable()
			})
		})

		// Action buttons.
		ui.Row(c).Padding(10, 16).Gap(8).AlignItems(ui.Center).BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).Children(func() {
			ui.Button(c.Key("proc-detail-copy-cmd"), locales.ResourcesDetailCopyCmd()).Height(rowControlHeight).OnClick(func() {
				c.WriteClipboard(cmdText)
				c.Toast(locales.KubeSecretCopied())
			})
			ui.Box(c).Grow(1).MinWidth(0).Height(1)
			if canStop {
				p := plan
				ui.Button(c.Key("proc-detail-stop"), locales.ResourcesDetailStop()).Height(rowControlHeight).
					TextColor(pal.DangerText).OnClick(func() { a.Propose(p) })
			}
		})
	})
}

func procDetailStat(c *ui.Context, label, value string) {
	pal := Colors(c.Theme())
	ui.Column(c).Gap(2).MinWidth(56).Children(func() {
		ui.Text(c, label).FontSize(10.5).TextColor(pal.TextFaint).SingleLine()
		ui.Text(c, value).Font(FontMono).FontSize(12).FontWeight(600).SingleLine()
	})
}

func (a *App) resourcesMemoryCard(c *ui.Context, mem sysmon.MemorySnapshot) {
	t := c.Theme()
	pal := Colors(t)

	pBg, pFg := resourcesPressurePillColors(pal, mem.Pressure)
	pColor := resourcesPressureColor(t, mem.Pressure)

	// Donut slices sum to Total: solid Used + soft Cached (bounded to remaining) + free track.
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
	donutColors := []ui.Color{pColor, t.Success.Alpha(0.32), pal.Muted}

	ui.Column(c.Key("resources-mem-card")).Radius(12).Clip().Background(t.Background).
		BorderWidth(1).BorderColor(pal.Divider).Children(func() {
		ui.Row(c).Padding(14, 16, 8, 16).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, locales.ResourcesMemoryCardTitle()).FontSize(14).FontWeight(600).
				Grow(1).MinWidth(0).SingleLine()
			ui.Box(c).Padding(2, 8).Radius(6).Background(pBg).Shrink(0).Children(func() {
				ui.Text(c, resourcesPressureLabel(mem.Pressure)).FontSize(11).FontWeight(500).
					TextColor(pFg).SingleLine()
			})
		})

		ui.Row(c).Padding(4, 16, 14, 16).Gap(14).AlignItems(ui.Center).Children(func() {
			// Donut ring with centered percentage.
			ui.Box(c.Key("resources-mem-donut")).Size(88, 88).Shrink(0).Center().Draw(func(p *ui.Painter, r ui.Rect) {
				cx := r.X + r.W/2
				cy := r.Y + r.H/2
				outer := min(r.W, r.H) / 2
				inner := outer - 11
				slices := chart.Pie(donutValues, 0.02)
				for i, sl := range slices {
					if sl.End <= sl.Start {
						continue
					}
					if path := chart.Sector(cx, cy, inner, outer, sl); path != nil {
						p.FillPath(path, donutColors[i])
					}
				}
			}).Children(func() {
				ui.Column(c).Center().Gap(1).Children(func() {
					ui.Text(c, fmt.Sprintf("%.0f%%", math.Round(mem.UsedPercent))).
						Font(FontMono).FontSize(15).FontWeight(600).TextColor(t.Text).SingleLine()
					ui.Text(c, locales.ResourcesMemUsedShort()).
						FontSize(10).TextColor(pal.TextFaint).SingleLine()
				})
			})

			// Right breakdown.
			ui.Column(c).Grow(1).MinWidth(0).Gap(6).Children(func() {
				ui.Column(c).Gap(2).Children(func() {
					ui.Text(c, formatResourcesMem(mem.Used)).Font(FontMono).FontSize(17).
						FontWeight(600).TextColor(t.Text).SingleLine()
					ui.Text(c, locales.ResourcesMemOfTotal(
						formatResourcesMem(mem.Total),
						formatResourcesMem(mem.Available),
					)).FontSize(11).TextColor(pal.TextFaint).Wrap()
				})
				ui.Column(c).Gap(4).Children(func() {
					resourcesBreakdownRow(c, pColor, locales.ResourcesMemActive(), formatResourcesMem(mem.Active))
					resourcesBreakdownRow(c, t.Success.Alpha(0.45), locales.ResourcesMemCached(), formatResourcesMem(mem.Cached))
					resourcesBreakdownRow(c, t.Warning, locales.ResourcesMemSwap(), formatResourcesMem(mem.SwapUsed))
				})
			})
		})

		ui.Box(c).Padding(10, 16).BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).Children(func() {
			ui.Text(c, resourcesPressureNote(mem.Pressure)).FontSize(11.5).TextColor(pal.TextFaint).Wrap()
		})
	})
}

func (a *App) resourcesDiskCard(c *ui.Context, disk sysmon.DiskSnapshot) {
	t := c.Theme()
	pal := Colors(t)

	meta := disk.Label
	if disk.FileSystem != "" {
		if meta != "" {
			meta += " · " + disk.FileSystem
		} else {
			meta = disk.FileSystem
		}
	}

	diskPressure := resourcesDiskPressure(disk.UsedPercent)
	barColor := resourcesPressureColor(t, diskPressure)
	pBg, pFg := resourcesPressurePillColors(pal, diskPressure)

	reclaim := freeable(a.candidates(c))
	cleanupTitle := locales.CleanupTitle()
	if reclaim > 0 {
		cleanupTitle = locales.ResourcesCleanupCanFree(formatBytes(reclaim))
	}

	ui.Column(c.Key("resources-disk-card")).Radius(12).Clip().Background(t.Background).
		BorderWidth(1).BorderColor(pal.Divider).Children(func() {
		ui.Row(c).Padding(14, 16, 8, 16).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, locales.ResourcesDiskCardTitle()).FontSize(14).FontWeight(600).
				Grow(1).MinWidth(0).SingleLine()
			if meta != "" {
				clipped(c, meta).Font(FontMono).FontSize(11).TextColor(pal.TextFaint)
			}
			ui.Box(c).Padding(2, 8).Radius(6).Background(pBg).Shrink(0).Children(func() {
				ui.Text(c, resourcesPressureLabel(diskPressure)).FontSize(11).FontWeight(500).
					TextColor(pFg).SingleLine()
			})
		})

		ui.Column(c).Padding(2, 16, 14, 16).Gap(10).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.End).Children(func() {
				freeText := "—"
				if disk.Total > 0 {
					freeText = formatResourcesDisk(disk.Free)
				}
				ui.Text(c, freeText).Font(FontMono).FontSize(19).FontWeight(600).SingleLine()
				if disk.Total > 0 {
					clipped(c, locales.ResourcesFreeOf(formatResourcesDisk(disk.Total))).
						FontSize(12).TextColor(t.TextMuted).Padding(0, 0, 2, 0)
				}
			})

			resourcesMiniBar(c, clampPct(disk.UsedPercent), barColor, 6)

			if disk.HasThroughput {
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Text(c, "↓ "+locales.ResourcesDiskRead(formatRate(disk.ReadBytesPerSec))).
						Font(FontMono).FontSize(11).TextColor(t.TextMuted).SingleLine()
					ui.Text(c, "·").FontSize(11).TextColor(pal.TextFaint).SingleLine()
					ui.Text(c, "↑ "+locales.ResourcesDiskWrite(formatRate(disk.WriteBytesPerSec))).
						Font(FontMono).FontSize(11).TextColor(t.TextMuted).SingleLine()
				})
			}

			// Clickable Cleanup card row.
			cta := ui.ButtonBase(c.Key("resources-cleanup-cta")).Row().Gap(10).Padding(10, 12).
				Radius(9).AlignItems(ui.Center).Background(pal.Subtle).
				BorderWidth(1).BorderColor(pal.Line).Label(cleanupTitle).
				OnClick(func() { a.router.Push(cleanupPage) })
			if cta.Hovered() {
				cta.Background(pal.Muted)
			}
			cta.Children(func() {
				ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
					clipped(c, cleanupTitle).FontSize(12.5).FontWeight(600).TextColor(t.Text)
					clipped(c, locales.ResourcesCleanupHint()).FontSize(11).TextColor(pal.TextFaint)
				})
				ui.Text(c, locales.ResourcesCleanupLink()).FontSize(12).FontWeight(500).
					TextColor(pal.AccentInk).Shrink(0).SingleLine()
			})
		})
	})
}

func (a *App) resourcesDevStackCard(c *ui.Context, dev sysmon.DevStackSummary) {
	t := c.Theme()
	pal := Colors(t)

	// Merge DevServer and Database into a single "Dev servers & DBs" bucket matching Sketch 162.
	type bucket struct {
		label string
		color ui.Color
		bytes uint64
	}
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
	var buckets []bucket
	for _, b := range []bucket{
		{locales.ResourcesDevCatModels(), t.Warning, modelsBytes},
		{locales.ResourcesDevCatEditors(), pal.Info, editorsBytes},
		{locales.ResourcesDevCatDocker(), Accent, dockerBytes},
		{locales.ResourcesDevCatServers(), t.Success, serversBytes},
	} {
		if b.bytes > 0 {
			buckets = append(buckets, b)
		}
	}
	slices.SortStableFunc(buckets, func(x, y bucket) int { return cmp.Compare(y.bytes, x.bytes) })

	ui.Column(c.Key("resources-devstack-card")).Radius(12).Clip().Background(t.Background).
		BorderWidth(1).BorderColor(pal.Divider).Children(func() {
		ui.Row(c).Padding(14, 16, 8, 16).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, locales.ResourcesDevStackTitle()).FontSize(14).FontWeight(600).
				Grow(1).MinWidth(0).SingleLine()
			if dev.MemBytes > 0 {
				ui.Text(c, formatResourcesMem(dev.MemBytes)).Font(FontMono).FontSize(12).
					TextColor(t.TextMuted).Shrink(0).SingleLine()
			}
		})

		ui.Column(c).Padding(2, 16, 14, 16).Gap(10).Children(func() {
			if len(buckets) == 0 {
				ui.Text(c, locales.ResourcesDevStackEmpty()).FontSize(12).TextColor(pal.TextFaint).Wrap()
				return
			}

			var total uint64
			for _, b := range buckets {
				total += b.bytes
			}

			// Proportional stacked bar.
			ui.Box(c).Height(7).Radius(3.5).Clip().Background(pal.Muted).Draw(func(p *ui.Painter, r ui.Rect) {
				if r.W <= 0 || total == 0 {
					return
				}
				x := r.X
				for i, b := range buckets {
					w := float32(float64(b.bytes)/float64(total)) * r.W
					if i == len(buckets)-1 {
						w = r.X + r.W - x
					}
					if w <= 0 {
						continue
					}
					p.Fill(ui.Rect{X: x, Y: r.Y, W: w, H: r.H}, b.color, 0)
					x += w
				}
			})

			ui.Column(c).Gap(6).Children(func() {
				for _, b := range buckets {
					resourcesBreakdownRow(c, b.color, b.label, formatResourcesMem(b.bytes))
				}
			})
		})
	})
}

func resourcesThermalPill(c *ui.Context, state sysmon.ThermalState) {
	pal := Colors(c.Theme())
	var bg, fg ui.Color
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
	ui.Box(c).Padding(2, 8).Radius(6).Background(bg).Shrink(0).Children(func() {
		ui.Text(c, label).FontSize(11).FontWeight(500).TextColor(fg).SingleLine()
	})
}

func resourcesLegendDot(c *ui.Context, color ui.Color, label string) {
	ui.Row(c).Gap(5).AlignItems(ui.Center).Shrink(0).Children(func() {
		ui.Box(c).Size(7, 7).Radius(3.5).Background(color).Shrink(0)
		ui.Text(c, label).FontSize(11.5).TextColor(c.Theme().TextMuted).SingleLine()
	})
}

func resourcesBreakdownRow(c *ui.Context, dot ui.Color, label, value string) {
	t := c.Theme()
	ui.Row(c).Gap(7).AlignItems(ui.Center).Children(func() {
		ui.Box(c).Size(6, 6).Radius(3).Background(dot).Shrink(0)
		clipped(c, label).FontSize(12).TextColor(t.TextMuted).Grow(1).MinWidth(0)
		ui.Text(c, value).Font(FontMono).FontSize(12).TextColor(t.Text).Shrink(0).SingleLine()
	})
}

func resourcesMiniBar(c *ui.Context, pct float64, color ui.Color, h float32) {
	pal := Colors(c.Theme())
	p := clampPct(pct)
	r := h / 2
	ui.Box(c).Height(h).Radius(r).Clip().Background(pal.Muted).Draw(func(painter *ui.Painter, rect ui.Rect) {
		if rect.W <= 0 || p <= 0.1 {
			return
		}
		w := float32(p/100.0) * rect.W
		if w < h {
			w = h
		}
		if w > rect.W {
			w = rect.W
		}
		painter.Fill(ui.Rect{X: rect.X, Y: rect.Y, W: w, H: rect.H}, color, r)
	})
}

func devCategoryBadgeColors(pal Palette, cat sysmon.DevCategory) (bg, fg ui.Color) {
	switch cat {
	case sysmon.CatModels:
		return pal.WarningSoft, pal.WarningText
	case sysmon.CatEditorLSP:
		return pal.InfoSoft, pal.InfoText
	case sysmon.CatDocker:
		return pal.InfoSoft, pal.InfoText
	case sysmon.CatDevServer:
		return pal.AccentSoft, pal.AccentInk
	case sysmon.CatDatabase:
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

func resourcesPressureColor(t *ui.Theme, p sysmon.MemoryPressure) ui.Color {
	switch p {
	case sysmon.PressureWarning:
		return t.Warning
	case sysmon.PressureCritical:
		return t.Danger
	default:
		return t.Success
	}
}

func resourcesPressurePillColors(pal Palette, p sysmon.MemoryPressure) (bg, fg ui.Color) {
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
		kib = 1024
		mib = 1024 * kib
		gib = 1024 * mib
	)
	switch {
	case b >= gib:
		v := float64(b) / float64(gib)
		if v >= 100 || math.Abs(v-math.Round(v)) < 0.05 {
			return fmt.Sprintf("%.0f %s", v, locales.UnitGb())
		}
		return formatDecimal(v, 1) + " " + locales.UnitGb()
	case b >= mib:
		return fmt.Sprintf("%.0f %s", float64(b)/float64(mib), locales.UnitMb())
	case b >= kib:
		return fmt.Sprintf("%.0f %s", float64(b)/float64(kib), locales.UnitKb())
	case b == 0:
		return "0 " + locales.UnitMb()
	default:
		return fmt.Sprintf("%d %s", b, locales.UnitBytes())
	}
}

// formatResourcesDisk formats storage capacities in decimal GB/TB using
// localized unit labels matching OS Finder / lsblk conventions.
func formatResourcesDisk(b uint64) string {
	const (
		kb = 1000
		mb = 1000 * kb
		gb = 1000 * mb
		tb = 1000 * gb
	)
	switch {
	case b >= tb:
		return formatDecimal(float64(b)/float64(tb), 1) + " " + locales.UnitTb()
	case b >= gb:
		v := float64(b) / float64(gb)
		if v >= 10 {
			return fmt.Sprintf("%.0f %s", v, locales.UnitGb())
		}
		return formatDecimal(v, 1) + " " + locales.UnitGb()
	case b >= mb:
		return fmt.Sprintf("%.0f %s", float64(b)/float64(mb), locales.UnitMb())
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
	case bytesPerSec >= gb:
		return formatDecimal(bytesPerSec/gb, 1) + " " + locales.UnitGbPerSec()
	case bytesPerSec >= mb:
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
