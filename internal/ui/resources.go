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
		a.canvasScroll(c, "resources-scroll", func() {
			ui.Column(c).Padding(22, 28, 28, 28).Gap(16).Children(func() {
				a.resourcesTopRow(c, snap)
				columns(c, 14, func() {
					a.resourcesCPUCard(c, snap)
					a.resourcesProcessesCard(c, snap)
				}, func() {
					a.resourcesMemoryCard(c, snap.Memory)
					a.resourcesDiskCard(c, snap.Disk)
					a.resourcesNetworkCard(c, snap)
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
	pollLabel := locales.ResourcesPollingActive()
	if a.ResourcesPaused {
		pollLabel = locales.ResourcesPollingPaused()
	}
	headerPollingToggle(c, "resources-polling-toggle", a.ResourcesPaused, pollLabel, pollLabel, locales.ResourcesPollingTooltip(), func() {
		a.ResourcesPaused = !a.ResourcesPaused
		if !a.ResourcesPaused && a.RefreshResources != nil && !a.ResourcesRefreshing {
			a.RefreshResources(true)
		}
	})

	// Manual refresh button.
	headerRefreshButton(c, "resources-refresh", locales.ResourcesRefresh(), a.ResourcesRefreshing, a.RefreshResources == nil, func() {
		if a.RefreshResources != nil {
			a.RefreshResources(true)
		}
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
		resourcesKpiCell(c, "cpu", cpuDot, locales.ResourcesKpiCpu(), fmt.Sprintf("%.0f%%", math.Round(snap.CPU.Total)), cpuSub, func() {
			a.resourcesProcSort = tableSort{column: "cpu", desc: true}
		})
		resourcesKpiCell(c, "mem", memDot, locales.ResourcesKpiMemory(), formatResourcesMem(snap.Memory.Used), memSub, func() {
			a.resourcesProcSort = tableSort{column: "mem", desc: true}
		})
		resourcesKpiCell(c, "disk", diskDot, locales.ResourcesKpiDisk(), diskVal, diskSub, func() {
			a.router.Push(cleanupPage)
		})
		resourcesKpiCell(c, "dev", pal.Info, locales.ResourcesKpiDevStack(), devVal, devSub, func() {
			a.resourcesProcTab = 0
			a.resourcesProcCatFilter = sysmon.CatOther
		})
	})
}

func resourcesKpiCell(c *ui.Context, key string, dot ui.Color, label, value, caption string, onClick func()) {
	t := c.Theme()
	pal := Colors(t)
	btn := ui.ButtonBase(c.Key("resources-kpi:"+key)).Column().Transition(stateCardMotion).
		AlignItems(ui.Stretch).Justify(ui.Start).
		MinWidth(148).Grow(1).Basis(0).Gap(3).Padding(8, 14).
		Background(t.Background).Label(label).OnClick(onClick)
	if btn.Hovered() {
		btn.Background(pal.RowHover)
	}
	btn.Children(func() {
		kpiCardContent(c, dot, label, value, caption)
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
			seg := ui.SegmentedBase(c.Key("resources-cpu-range"), &a.resourcesChartRange, len(rangeLabels))
			seg.Track.Gap(2).Padding(2).Radius(8).Background(pal.Subtle).
				BorderWidth(1).BorderColor(pal.Line).Shrink(0).
				OnChange(func() { a.resourcesChartHover = -1 }).
				Children(func() {
					var activeEl ui.Element
					hasActive := false
					for i, lbl := range rangeLabels {
						active := a.resourcesChartRange == i
						s := seg.Segment(i).Height(22).Padding(0, 8).Radius(6).Center().Label(lbl).
							BorderWidth(1).BorderColor(ui.Transparent)
						fg := t.TextMuted
						if active {
							activeEl = s
							hasActive = true
							if !canSlideIndicator(seg.Track, s) {
								s.Background(t.Background).BorderColor(pal.Divider)
							}
							fg = t.Text
						} else if s.Hovered() {
							fg = t.Text
						}
						s.Children(func() {
							ui.Text(c, lbl).FontSize(11).TextColor(fg).SingleLine()
						})
					}
					if hasActive {
						slidingIndicator(c, "resources-cpu-range", seg.Track, activeEl, 1, func(pill ui.Element) {
							pill.Radius(6).Background(t.Background).BorderWidth(1).BorderColor(pal.Divider)
						})
					}
				})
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

func (a *App) resourcesCPUChart(c *ui.Context, snap *sysmon.Snapshot) {
	t := c.Theme()
	pal := Colors(t)

	spec := cpuChartRangeConfig(a.resourcesChartRange)
	pts := selectCPUHistoryPoints(snap, a.resourcesChartRange, spec, c.Now())

	n := len(pts)
	xs := normalizeTimeAxis(pts, func(pt sysmon.HistoryPoint) time.Time { return pt.At }, spec.windowSec, 0.0005)
	ysTotal := make([]float32, n)
	ysSys := make([]float32, n)
	for i, pt := range pts {
		ysTotal[i] = float32(clampPct(pt.Total) / 100.0)
		ysSys[i] = float32(clampPct(pt.System) / 100.0)
	}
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

func (a *App) resourcesProcessesCard(c *ui.Context, snap *sysmon.Snapshot) {
	t := c.Theme()
	pal := Colors(t)

	devCount := 0
	procByPID := make(map[int]sysmon.ProcessInfo, len(snap.Processes))
	for _, pr := range snap.Processes {
		procByPID[pr.PID] = pr
		if pr.Category != sysmon.CatOther {
			devCount++
		}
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
			a.clearSelectedProcess()
		}
	}
	searching := strings.TrimSpace(a.resourcesProcQuery) != ""

	ui.Column(c.Key("resources-procs-section")).Gap(10).Children(func() {
		// Section toolbar above the table island: title + filter segmented + group toggle + search.
		ui.Row(c).Padding(0, 2).Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
			ui.Text(c, locales.ResourcesProcsTitle()).FontSize(14).FontWeight(600).SingleLine()

			seg := ui.SegmentedBase(c.Key("resources-proc-filter"), &a.resourcesProcTab, 2)
			seg.Track.Gap(2).Padding(2).Radius(7).Background(pal.Muted).
				OnChange(func() {
					if a.resourcesProcTab == 1 {
						a.resourcesProcCatFilter = sysmon.CatOther
					}
				}).
				Children(func() {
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

			ui.Row(c).Gap(8).AlignItems(ui.Center).Shrink(0).Children(func() {
				// Compact Group-by-app toggle button.
				groupTip := locales.ResourcesProcsViewGrouped()
				if a.resourcesProcGrouped {
					groupTip = locales.ResourcesProcsViewList()
				}
				grpBtn := ui.ButtonBase(c.Key("resources-proc-group-toggle")).
					Size(controlHeight, controlHeight).Radius(7).Center().Shrink(0).
					BorderWidth(1).Label(locales.ResourcesProcsViewGrouped()).Tooltip(groupTip).
					OnClick(func() {
						a.resourcesProcGrouped = !a.resourcesProcGrouped
					})
				grpFg := t.TextMuted
				if a.resourcesProcGrouped {
					grpBtn.Background(pal.AccentSoft).BorderColor(Accent.Alpha(0.35))
					grpFg = pal.AccentInk
				} else {
					grpBtn.Background(t.Background).BorderColor(pal.Line)
					if grpBtn.Hovered() {
						grpBtn.Background(pal.Subtle).BorderColor(pal.ControlBorder)
						grpFg = t.Text
					}
				}
				grpBtn.Children(func() {
					ui.Icon(c, Icon("layers")).Size(14, 14).TextColor(grpFg)
				})

				ui.SearchField(c.Key("resources-proc-search"), &a.resourcesProcQuery).Bind(&a.filterField).
					Placeholder(locales.ResourcesProcsSearchPlaceholder()).Height(controlHeight).Width(176)
			})
		})

		ui.Column(c.Key("resources-procs-card")).Radius(12).Clip().Background(t.Background).
			BorderWidth(1).BorderColor(pal.Divider).Children(func() {
			// Active Dev-stack category filter strip.
			if a.resourcesProcCatFilter != sysmon.CatOther {
				catDot, catLabel := devCategoryBucketVisual(t, a.resourcesProcCatFilter)
				ui.Row(c.Key("resources-cat-filter-bar")).Padding(6, 16).Gap(8).AlignItems(ui.Center).
					Background(pal.AccentSoft).BorderWidth(0, 0, 1, 0).BorderColor(pal.Line).Children(func() {
					ui.Box(c).Size(6.5, 6.5).Radius(3.25).Background(catDot).Shrink(0)
					ui.Text(c, catLabel).FontSize(11.5).FontWeight(600).TextColor(t.Text).SingleLine()
					ui.Text(c, strconv.Itoa(len(filtered))).Font(FontMono).FontSize(11).TextColor(t.TextMuted).SingleLine()
					ui.Box(c).Grow(1).MinWidth(0).Height(1)
					clr := ui.ButtonBase(c.Key("resources-cat-filter-clear")).Row().Gap(4).Padding(2, 7).Radius(5).
						AlignItems(ui.Center).Label(locales.ResourcesFilterClear()).
						OnClick(func() { a.resourcesProcCatFilter = sysmon.CatOther })
					if clr.Hovered() {
						clr.Background(t.Background.Alpha(0.6))
					}
					clr.Children(func() {
						ui.Text(c, locales.ResourcesFilterClear()).FontSize(11).FontWeight(500).TextColor(pal.AccentInk).SingleLine()
						ui.Icon(c, Icon("x")).Size(11, 11).TextColor(pal.AccentInk)
					})
				})
			}

			// Clickable sortable table header.
			a.resourcesProcessTableHead(c)

			if len(filtered) == 0 {
				ui.Box(c.Key("resources-procs-empty")).Padding(20, 16).Children(func() {
					ui.Text(c, locales.ResourcesProcsEmpty()).FontSize(12.5).TextColor(t.TextMuted)
				})
				return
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
				for _, g := range visible {
					if len(g.procs) == 1 {
						a.resourcesProcessRow(c, snap, procByPID, g.procs[0].info, g.procs[0].visual, false)
						continue
					}
					a.resourcesProcessGroupRow(c, snap, procByPID, g)
				}
				a.resourcesProcessTableFooter(c, len(groups), searching)
				return
			}

			var isSel func(sysmon.ProcessInfo) bool
			if a.resourcesSelectedPID != 0 {
				selPID := a.resourcesSelectedPID
				isSel = func(p sysmon.ProcessInfo) bool { return p.PID == selPID }
			}
			visible := sliceVisibleRows(filtered, searching, a.resourcesProcShowAll, isSel)
			for _, proc := range visible {
				a.resourcesProcessRow(c, snap, procByPID, proc, resolveProcessVisual(proc), false)
			}
			a.resourcesProcessTableFooter(c, len(filtered), searching)
		})
	})
}

func (a *App) resourcesProcessTableHead(c *ui.Context) {
	pal := Colors(c.Theme())
	ui.Row(c).Padding(9, 16).Gap(10).AlignItems(ui.Center).Children(func() {
		a.resourcesSortHeader(c, "name", locales.ResourcesProcsColProcess(), 0, false)
		ui.Text(c, locales.ResourcesProcsColTool()).FontSize(11.5).FontWeight(600).
			TextColor(pal.TextFaint).Width(resourcesProcColToolWidth).Shrink(0).SingleLine()
		a.resourcesSortHeader(c, "cpu", locales.ResourcesProcsColCpu(), resourcesProcColCPUWidth, false)
		a.resourcesSortHeader(c, "mem", locales.ResourcesProcsColMem(), resourcesProcColMemWidth, true)
		ui.Box(c).Width(resourcesProcColActionWidth).Shrink(0).Height(1)
	})
}

func (a *App) resourcesSortHeader(c *ui.Context, key, rawLabel string, width float32, right bool) {
	t := c.Theme()
	pal := Colors(t)
	on := a.resourcesProcSort.column == key
	justify := ui.Start
	if right {
		justify = ui.End
	}
	b := ui.ButtonBase(c.Key("resources-sort-" + key)).Row().Gap(3).AlignItems(ui.Center).Justify(justify).
		Label(locales.KubeSortBy(rawLabel)).OnClick(func() {
		a.toggleResourcesSort(key)
	})
	if width > 0 {
		b.Width(width).Shrink(0)
	} else {
		b.Grow(1).MinWidth(0)
	}
	fg := pal.TextFaint
	if on {
		fg = t.Text
	} else if b.Hovered() {
		fg = t.TextMuted
	}
	iconName := "chevron-up"
	if a.resourcesProcSort.desc {
		iconName = "chevron-down"
	}
	b.Children(func() {
		if on && right {
			ui.Icon(c, Icon(iconName)).Size(11, 11).Shrink(0).TextColor(pal.AccentInk)
		}
		ui.Text(c, rawLabel).FontSize(11.5).FontWeight(600).TextColor(fg).SingleLine()
		if on && !right {
			ui.Icon(c, Icon(iconName)).Size(11, 11).Shrink(0).TextColor(pal.AccentInk)
		}
	})
}

func (a *App) toggleResourcesSort(col string) {
	if a.resourcesProcSort.column == col {
		a.resourcesProcSort.desc = !a.resourcesProcSort.desc
		return
	}
	// Numeric columns default to highest-first; Process name defaults to A-Z.
	a.resourcesProcSort = tableSort{column: col, desc: col != "name"}
}

func (a *App) resourcesProcessTableFooter(c *ui.Context, totalRows int, searching bool) {
	if searching || totalRows <= resourcesProcsDefaultRows {
		return
	}
	t := c.Theme()
	pal := Colors(t)
	label := locales.ResourcesProcsShowAll(min(totalRows, resourcesProcsMaxRows))
	key := "resources-procs-show-all"
	if a.resourcesProcShowAll {
		label = locales.ResourcesProcsShowLess(resourcesProcsDefaultRows)
		key = "resources-procs-show-less"
	}
	ui.Row(c).Padding(8, 16).Center().BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).Children(func() {
		btn := ui.ButtonBase(c.Key(key)).Row().Gap(5).Padding(4, 12).Radius(6).AlignItems(ui.Center).
			Label(label).OnClick(func() {
			a.resourcesProcShowAll = !a.resourcesProcShowAll
		})
		fg := t.TextMuted
		if btn.Hovered() {
			btn.Background(pal.Subtle)
			fg = t.Text
		}
		btn.Children(func() {
			icon := "chevron-down"
			if a.resourcesProcShowAll {
				icon = "chevron-up"
			}
			ui.Text(c, label).FontSize(12).FontWeight(500).TextColor(fg).SingleLine()
			ui.Icon(c, Icon(icon)).Size(12, 12).TextColor(fg)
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

func (a *App) resourcesProcessGroupRow(c *ui.Context, snap *sysmon.Snapshot, procByPID map[int]sysmon.ProcessInfo, g processGroup) {
	t := c.Theme()
	pal := Colors(t)
	expanded := a.resourcesProcExpanded[g.key]

	row := ui.ButtonBase(c.Key("proc-group-"+g.key)).Row().Padding(9, 16).Gap(10).AlignItems(ui.Center).
		BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).Label(g.name).
		OnClick(func() {
			if expanded {
				delete(a.resourcesProcExpanded, g.key)
				return
			}
			if a.resourcesProcExpanded == nil {
				a.resourcesProcExpanded = map[string]bool{}
			}
			a.resourcesProcExpanded[g.key] = true
		})
	if expanded {
		row.Background(pal.Subtle)
	} else if row.Hovered() {
		row.Background(pal.RowHover)
	}
	row.Children(func() {
		// Icon + group title + process count.
		ui.Row(c).Grow(1).MinWidth(0).Gap(10).AlignItems(ui.Center).Children(func() {
			renderProcessIcon(c, g.visual)
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Row(c).Gap(5).AlignItems(ui.Center).MinWidth(0).Children(func() {
					chev := "chevron-right"
					if expanded {
						chev = "chevron-down"
					}
					ui.Icon(c, Icon(chev)).Size(12, 12).TextColor(pal.TextFaint).Shrink(0)
					clipped(c, g.name).FontSize(13).FontWeight(600)
					ui.Box(c).Padding(1, 5).Radius(5).Background(pal.Muted).Shrink(0).Children(func() {
						ui.Text(c, "×"+strconv.Itoa(len(g.procs))).Font(FontMono).FontSize(10.5).FontWeight(500).TextColor(t.TextMuted).SingleLine()
					})
				})
				clipped(c, locales.ResourcesProcsGroupCount(len(g.procs))).FontSize(11).TextColor(pal.TextFaint)
			})
		})

		resourcesProcessBadges(c, g.badge, g.category, g.project, g.port)
		resourcesProcessCPUCell(c, g.totalCPU)
		resourcesProcessMemCell(c, g.totalMem, snap.Memory.Total)
		ui.Box(c).Width(resourcesProcColActionWidth).Shrink(0).Height(rowControlHeight)
	})

	if expanded {
		for _, gp := range g.procs {
			a.resourcesProcessRow(c, snap, procByPID, gp.info, gp.visual, true)
		}
	}
}

func (a *App) resourcesProcessRow(c *ui.Context, snap *sysmon.Snapshot, procByPID map[int]sysmon.ProcessInfo, proc sysmon.ProcessInfo, vis processVisual, indented bool) {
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
	row := ui.Row(c.Key("proc-"+strconv.Itoa(proc.PID))).Gap(10).AlignItems(ui.Center).
		BorderWidth(1, 0, 0, 0).BorderColor(pal.Line)
	if indented {
		row.Padding(8, 16, 8, 34)
	} else {
		row.Padding(9, 16)
	}
	switch {
	case selected:
		row.Background(pal.AccentSoft)
	case row.Hovered():
		row.Background(pal.RowHover)
	case indented:
		row.Background(pal.Subtle.Alpha(0.5))
	}
	row.Children(func() {
		ui.ButtonBase(c.Key("proc-select-" + strconv.Itoa(proc.PID))).Row().Grow(1).MinWidth(0).
			Gap(10).AlignItems(ui.Center).Label(proc.Name).
			OnClick(func() { a.selectProcess(proc.PID) }).
			Children(func() {
				// App icon + process name + redacted detail.
				ui.Row(c).Grow(1).MinWidth(0).Gap(10).AlignItems(ui.Center).Children(func() {
					renderProcessIcon(c, vis)
					ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
						clipped(c, proc.Name).FontSize(13).FontWeight(500)
						clipped(c, sub).Font(FontMono).FontSize(11).TextColor(pal.TextFaint)
					})
				})

				resourcesProcessBadges(c, proc.Badge, proc.Category, proc.Project, proc.Port)
				resourcesProcessCPUCell(c, proc.CPU)
				resourcesProcessMemCell(c, proc.MemBytes, snap.Memory.Total)
			})

		// Quiet Stop action (rendered only when ops.SystemProcessPlan permits stopping).
		if canStop {
			p := plan
			resourcesProcessStopButton(c, "proc-stop-"+strconv.Itoa(proc.PID),
				locales.ResourcesProcsStopTooltip(proc.Name), func() {
					a.Propose(p)
				})
		} else {
			ui.Box(c).Width(resourcesProcColActionWidth).Shrink(0).Height(rowControlHeight)
		}
	})

	if selected {
		a.resourcesInlineProcessDetail(c, snap, procByPID, proc, indented)
	}
}

func resourcesProcessBadges(c *ui.Context, badge string, cat sysmon.DevCategory, project, port string) {
	t := c.Theme()
	pal := Colors(t)
	ui.Row(c).Width(resourcesProcColToolWidth).Shrink(0).Gap(5).AlignItems(ui.Center).Clip().Children(func() {
		if badge != "" {
			bg, fg := devCategoryBadgeColors(pal, cat)
			ui.Box(c).Padding(2, 7).Radius(6).Background(bg).Shrink(0).Children(func() {
				ui.Text(c, badge).FontSize(11).FontWeight(500).TextColor(fg).SingleLine()
			})
		}
		extra := project
		if extra == "" && port != "" {
			extra = ":" + port
		}
		if extra != "" {
			ui.Box(c).Padding(2, 6).Radius(6).Background(pal.Muted).Shrink(1).MinWidth(0).Children(func() {
				clipped(c, extra).Font(FontMono).FontSize(10.5).TextColor(t.TextMuted)
			})
		}
	})
}

func resourcesProcessCPUCell(c *ui.Context, cpu float64) {
	t := c.Theme()
	pal := Colors(t)
	cpuPct := clampPct(cpu)
	cpuColor := t.Text
	barColor := Accent
	if cpuPct >= 25 {
		cpuColor = pal.AccentInk
	}
	if cpuPct >= 75 {
		cpuColor = pal.DangerText
		barColor = t.Danger
	}
	ui.Column(c).Width(resourcesProcColCPUWidth).Shrink(0).Gap(4).Children(func() {
		ui.Text(c, formatDecimal(cpu, 1)+"%").Font(FontMono).FontSize(12).
			FontWeight(500).TextColor(cpuColor).SingleLine()
		resourcesMiniBar(c, cpuPct, barColor, 4)
	})
}

func resourcesProcessMemCell(c *ui.Context, memBytes, totalRAM uint64) {
	t := c.Theme()
	pal := Colors(t)
	var sharePct float64
	if totalRAM > 0 {
		sharePct = clampPct(float64(memBytes) / float64(totalRAM) * 100)
	}
	barColor := pal.Info
	if sharePct >= 30 {
		barColor = t.Danger
	} else if sharePct >= 15 {
		barColor = t.Warning
	}
	ui.Column(c).Width(resourcesProcColMemWidth).Shrink(0).Gap(4).Children(func() {
		ui.Text(c, formatResourcesMem(memBytes)).Font(FontMono).FontSize(12).
			TextColor(t.Text).TextAlign(ui.End).SingleLine()
		resourcesMiniBar(c, sharePct, barColor, 4)
	})
}

func resourcesProcessStopButton(c *ui.Context, key, label string, onClick func()) {
	t := c.Theme()
	pal := Colors(t)
	b := ui.ButtonBase(c.Key(key)).Size(resourcesProcColActionWidth, rowControlHeight).Radius(6).
		Center().Shrink(0).Label(label).Tooltip(label).OnClick(onClick)
	fg := pal.TextFaint
	if b.Hovered() {
		b.Background(pal.DangerSoft)
		fg = t.Danger
	}
	b.Children(func() {
		ui.Icon(c, Icon("circle-x")).Size(14, 14).TextColor(fg)
	})
}

func (a *App) resourcesInlineProcessDetail(c *ui.Context, snap *sysmon.Snapshot, procByPID map[int]sysmon.ProcessInfo, proc sysmon.ProcessInfo, indented bool) {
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
	var cmdArgv []string
	if len(proc.Args) > 0 {
		cmdArgv = redactArgv(proc.Args)
	} else if fallback := cmp.Or(proc.Path, proc.Detail, proc.Name); fallback != "" {
		cmdArgv = redactArgv([]string{fallback})
	}
	cmdText := strings.Join(cmdArgv, " ")
	stopPlan, canStop := ops.SystemProcessPlan(proc.PID, proc.Name, proc.Path, proc.Own, func(context.Context) bool {
		return ops.ProcessAlive(proc.PID)
	})
	forcePlan, canForce := ops.ForceStopProcessPlan(proc.PID, proc.Name, proc.Path, proc.Own, func(context.Context) bool {
		return ops.ProcessAlive(proc.PID)
	})

	leftPad := float32(52)
	if indented {
		leftPad = 70
	}

	ui.Column(c.Key("resources-proc-detail-inline-"+strconv.Itoa(proc.PID))).
		Padding(12, 16, 14, leftPad).Gap(10).
		Background(pal.Subtle).BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).Children(func() {
		// Stats strip + close icon.
		ui.Row(c).Gap(14).AlignItems(ui.Start).Children(func() {
			ui.Row(c).Grow(1).MinWidth(0).Gap(16).Wrap().Children(func() {
				procDetailStat(c, "PID", strconv.Itoa(proc.PID))

				// Parent PID (clickable jump when parent is present in snapshot).
				if parent, ok := procByPID[proc.PPID]; ok && proc.PPID > 0 {
					parentPID := parent.PID
					ui.Column(c).Gap(2).MinWidth(56).Children(func() {
						ui.Text(c, locales.ResourcesDetailParent()).FontSize(10.5).TextColor(pal.TextFaint).SingleLine()
						btn := ui.ButtonBase(c.Key("proc-detail-parent-"+strconv.Itoa(parentPID))).Row().Gap(4).
							AlignItems(ui.Center).Radius(4).Padding(0, 2).
							Label(locales.ResourcesDetailJumpParent()).Tooltip(locales.ResourcesDetailJumpParent()).
							OnClick(func() { a.jumpToProcess(snap, parentPID) })
						fg := pal.AccentInk
						if btn.Hovered() {
							btn.Background(pal.AccentSoft)
						}
						btn.Children(func() {
							clipped(c, fmt.Sprintf("%s · %d", parent.Name, parent.PID)).Font(FontMono).FontSize(12).FontWeight(600).TextColor(fg)
							ui.Icon(c, Icon("arrow-up-right")).Size(11, 11).TextColor(fg).Shrink(0)
						})
					})
				} else {
					ppidVal := "—"
					if proc.PPID > 0 {
						ppidVal = strconv.Itoa(proc.PPID)
					}
					procDetailStat(c, locales.ResourcesDetailParent(), ppidVal)
				}

				threadVal := "—"
				if threads > 0 {
					threadVal = strconv.Itoa(threads)
				} else if a.resourcesProcDetailLoading {
					threadVal = "…"
				}
				procDetailStat(c, locales.ResourcesDetailThreads(), threadVal)
				procDetailStat(c, locales.ResourcesKpiCpu(), formatDecimal(proc.CPU, 1)+"%")
				memVal := formatResourcesMem(proc.MemBytes)
				if snap.Memory.Total > 0 {
					pct := float64(proc.MemBytes) / float64(snap.Memory.Total) * 100
					if pct >= 0.1 {
						memVal += fmt.Sprintf(" (%s%%)", formatDecimal(pct, 1))
					}
				}
				procDetailStat(c, locales.ResourcesKpiMemory(), memVal)
			})
			iconButton(c.Key("proc-detail-close"), "x", locales.ResourcesDetailClose()).OnClick(a.clearSelectedProcess)
		})

		// Executable binary path.
		if proc.Path != "" {
			ui.Column(c).Gap(3).Children(func() {
				ui.Text(c, locales.ResourcesDetailBinary()).FontSize(10.5).FontWeight(500).TextColor(pal.TextFaint).SingleLine()
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					clipped(c, tilde(proc.Path, a.Home)).Font(FontMono).FontSize(11.5).Grow(1).MinWidth(0)
					a.pathActions(c, "proc-detail-bin", proc.Path)
				})
			})
		}

		// Working directory.
		if cwd != "" || a.resourcesProcDetailLoading {
			ui.Column(c).Gap(3).Children(func() {
				ui.Text(c, locales.ResourcesDetailCwd()).FontSize(10.5).FontWeight(500).TextColor(pal.TextFaint).SingleLine()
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
			pidStr := strconv.Itoa(proc.PID)
			portAddrs := map[string][]string{}
			for _, row := range a.portRows() {
				if row.PID == pidStr {
					portAddrs[row.Port] = row.Addresses
				}
			}
			if len(uniquePorts) > 0 {
				ui.Column(c).Gap(5).Children(func() {
					ui.Text(c, locales.ResourcesDetailPorts()).FontSize(10.5).FontWeight(500).TextColor(pal.TextFaint).SingleLine()
					ui.Row(c).Gap(6).Wrap().Children(func() {
						for _, port := range uniquePorts {
							p := port
							if nonHTTPPorts[p] {
								ui.Box(c.Key("proc-port:"+p)).Padding(3, 8).Radius(6).
									Background(t.Background).BorderWidth(1).BorderColor(pal.Line).Children(func() {
									ui.Text(c, ":"+p).Font(FontMono).FontSize(11).FontWeight(500).TextColor(t.TextMuted).SingleLine()
								})
								continue
							}
							u := listenerURLFor(p, portAddrs[p])
							btn := ui.ButtonBase(c.Key("proc-port:"+p)).Row().Padding(3, 8).Radius(6).Gap(4).AlignItems(ui.Center).
								Background(t.Background).BorderWidth(1).BorderColor(pal.Line).Label(locales.ResourcesDetailOpenPort(p)).
								OnClick(func() { c.OpenURL(u) })
							if btn.Hovered() {
								btn.Background(pal.AccentSoft).BorderColor(Accent.Alpha(0.35))
							}
							btn.Children(func() {
								ui.Text(c, ":"+p).Font(FontMono).FontSize(11).FontWeight(500).TextColor(t.Text).SingleLine()
								ui.Icon(c, Icon("external-link")).Size(11, 11).TextColor(pal.TextFaint)
							})
						}
					})
				})
			}
		}

		// Redacted command line.
		if len(cmdArgv) > 0 {
			ui.Column(c).Gap(4).Children(func() {
				ui.Text(c, locales.ResourcesDetailCommand()).FontSize(10.5).FontWeight(500).TextColor(pal.TextFaint).SingleLine()
				a.inspectorCommandBox(c, "proc:"+strconv.Itoa(proc.PID), cmdArgv, t.Background, 11, false)
			})
		}

		// Action buttons: Copy command | Stop… | Force quit…
		ui.Row(c).Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
			ui.Button(c.Key("proc-detail-copy-cmd"), locales.ResourcesDetailCopyCmd()).Height(rowControlHeight).OnClick(func() {
				c.WriteClipboard(cmdText)
				c.Toast(locales.McpCommandCopied())
			})
			ui.Box(c).Grow(1).MinWidth(0).Height(1)
			if canStop {
				p := stopPlan
				ui.Button(c.Key("proc-detail-stop"), locales.ResourcesDetailStop()).Height(rowControlHeight).
					TextColor(t.Text).OnClick(func() { a.Propose(p) })
			}
			if canForce {
				fp := forcePlan
				ui.Button(c.Key("proc-detail-force-stop"), locales.ResourcesDetailForceStop()).Height(rowControlHeight).
					TextColor(pal.DangerText).OnClick(func() { a.Propose(fp) })
			}
		})
	})
}

func procDetailStat(c *ui.Context, label, value string) {
	pal := Colors(c.Theme())
	ui.Column(c).Gap(2).MinWidth(52).Children(func() {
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

func (a *App) resourcesNetworkCard(c *ui.Context, snap *sysmon.Snapshot) {
	t := c.Theme()
	pal := Colors(t)
	net := snap.Network

	// Compute auto-scale ceiling from recent 1-minute history (minimum 64 KB/s).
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

	ui.Column(c.Key("resources-net-card")).Radius(12).Clip().Background(t.Background).
		BorderWidth(1).BorderColor(pal.Divider).Children(func() {
		ui.Row(c).Padding(14, 16, 8, 16).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, locales.ResourcesNetCardTitle()).FontSize(14).FontWeight(600).
				Grow(1).MinWidth(0).SingleLine()
			if net.HasThroughput {
				ui.Text(c, formatRate(peakRate)).Font(FontMono).FontSize(11).
					TextColor(pal.TextFaint).Shrink(0).SingleLine()
			}
		})

		if !net.HasThroughput && len(snap.NetHistory) == 0 {
			ui.Box(c).Padding(2, 16, 14, 16).Children(func() {
				ui.Text(c, locales.ResourcesNetIdle()).FontSize(12).TextColor(pal.TextFaint).Wrap()
			})
			return
		}

		ui.Column(c).Padding(2, 16, 12, 16).Gap(10).Children(func() {
			// Live Down / Up throughput row.
			ui.Row(c).Gap(12).AlignItems(ui.Center).Wrap().Children(func() {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Grow(1).Basis(0).MinWidth(116).Children(func() {
					ui.Box(c).Size(6.5, 6.5).Radius(3.25).Background(t.Success).Shrink(0)
					clipped(c, "↓ "+locales.ResourcesNetRx(formatRate(net.RxBytesPerSec))).
						Font(FontMono).FontSize(12).FontWeight(600).TextColor(t.Text)
				})
				ui.Row(c).Gap(6).AlignItems(ui.Center).Grow(1).Basis(0).MinWidth(116).Children(func() {
					ui.Box(c).Size(6.5, 6.5).Radius(3.25).Background(pal.Info).Shrink(0)
					clipped(c, "↑ "+locales.ResourcesNetTx(formatRate(net.TxBytesPerSec))).
						Font(FontMono).FontSize(12).FontWeight(600).TextColor(t.Text)
				})
			})

			// 1-minute dual throughput sparkline (Rx area+line, Tx line).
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

			ui.Box(c.Key("resources-net-sparkline")).Height(52).Radius(8).Clip().
				Background(pal.Subtle).BorderWidth(1).BorderColor(pal.Line).
				Draw(func(p *ui.Painter, r ui.Rect) {
					if r.W <= 4 || r.H <= 4 {
						return
					}
					pad := float32(4)
					plot := ui.Rect{X: r.X + pad, Y: r.Y + pad, W: r.W - pad*2, H: r.H - pad*2}
					midY := plot.Y + plot.H*0.5
					p.Fill(ui.Rect{X: plot.X, Y: midY, W: plot.W, H: 1}, pal.Line, 0)
					if rxArea := chart.Area(plot, xs, nil, ysRx, chart.CurveMonotone); rxArea != nil {
						p.FillPathGradient(rxArea, ui.LinearGradient{
							From:  t.Success.Alpha(0.24),
							To:    t.Success.Alpha(0.02),
							Angle: 180,
						})
					}
					if rxLine := chart.Line(plot, xs, ysRx, chart.CurveMonotone); rxLine != nil {
						p.StrokePath(rxLine, 1.75, t.Success)
					}
					if txLine := chart.Line(plot, xs, ysTx, chart.CurveMonotone); txLine != nil {
						p.StrokePath(txLine, 1.5, pal.Info)
					}
				})
		})

		// Session cumulative totals footer.
		ui.Box(c).Padding(9, 16).BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).Children(func() {
			clipped(c, locales.ResourcesNetSession(
				formatResourcesMem(net.RxSession),
				formatResourcesMem(net.TxSession),
			)).Font(FontMono).FontSize(11).TextColor(pal.TextFaint)
		})
	})
}

func devCategoryBucketVisual(t *ui.Theme, cat sysmon.DevCategory) (ui.Color, string) {
	pal := Colors(t)
	switch cat {
	case sysmon.CatModels:
		return t.Warning, locales.ResourcesDevCatModels()
	case sysmon.CatEditorLSP:
		return pal.Info, locales.ResourcesDevCatEditors()
	case sysmon.CatDocker:
		return Accent, locales.ResourcesDevCatDocker()
	case sysmon.CatDevServer, sysmon.CatDatabase:
		return t.Success, locales.ResourcesDevCatServers()
	default:
		return pal.TextFaint, ""
	}
}

func (a *App) resourcesDevStackCard(c *ui.Context, dev sysmon.DevStackSummary) {
	t := c.Theme()
	pal := Colors(t)

	// Merge DevServer and Database into a single "Dev servers & DBs" bucket matching Sketch 162.
	type bucket struct {
		cat   sysmon.DevCategory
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
			col, lbl := devCategoryBucketVisual(t, entry.cat)
			buckets = append(buckets, bucket{cat: entry.cat, label: lbl, color: col, bytes: entry.bytes})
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

		ui.Column(c).Padding(2, 0, 10, 0).Gap(8).Children(func() {
			if len(buckets) == 0 {
				ui.Box(c).Padding(0, 16, 4, 16).Children(func() {
					ui.Text(c, locales.ResourcesDevStackEmpty()).FontSize(12).TextColor(pal.TextFaint).Wrap()
				})
				return
			}

			var total uint64
			for _, b := range buckets {
				total += b.bytes
			}

			// Proportional stacked bar.
			ui.Box(c).Padding(0, 16).Children(func() {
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
			})

			ui.Column(c).Padding(0, 10).Gap(2).Children(func() {
				for _, b := range buckets {
					cat := b.cat
					active := a.resourcesProcCatFilter == cat
					row := ui.ButtonBase(c.Key("resources-devcat-"+strconv.Itoa(int(cat)))).Row().
						Gap(7).Padding(4, 6).Radius(6).AlignItems(ui.Center).
						Label(b.label).OnClick(func() {
						if a.resourcesProcCatFilter == cat {
							a.resourcesProcCatFilter = sysmon.CatOther
						} else {
							a.resourcesProcCatFilter = cat
							a.resourcesProcTab = 0
						}
					})
					lblCol := t.TextMuted
					valCol := t.Text
					if active {
						row.Background(pal.AccentSoft)
						lblCol = t.Text
					} else if row.Hovered() {
						row.Background(pal.RowHover)
						lblCol = t.Text
					}
					row.Children(func() {
						ui.Box(c).Size(6, 6).Radius(3).Background(b.color).Shrink(0)
						clipped(c, b.label).FontSize(12).FontWeight(500).TextColor(lblCol).Grow(1).MinWidth(0)
						ui.Text(c, formatResourcesMem(b.bytes)).Font(FontMono).FontSize(12).TextColor(valCol).Shrink(0).SingleLine()
					})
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
