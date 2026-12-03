package ui

import (
	"cmp"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/chart"

	"github.com/Blinks44/hearth/internal/docker"
	"github.com/Blinks44/hearth/locales"
)

var dockerMetricsWindows = []struct {
	dur   time.Duration
	label func() string
}{
	{15 * time.Minute, locales.KubeMetricsWindow15m},
	{time.Hour, locales.KubeMetricsWindow1h},
	{6 * time.Hour, locales.KubeMetricsWindow6h},
}

func (a *App) dockerDetailMetricsCharts(c *ui.Context, item docker.Container) {
	if !item.Active() {
		return
	}
	s := &a.engine.containers
	d := &s.detail
	if !d.metricsHoverInit {
		d.metricsHoverCPU = -1
		d.metricsHoverMem = -1
		d.metricsHoverInit = true
	}
	if d.metricsWindow < 0 || d.metricsWindow >= len(dockerMetricsWindows) {
		d.metricsWindow = 0
	}
	win := dockerMetricsWindows[d.metricsWindow].dur
	now := c.Now()
	pts := s.metricsHistory.Window(item.ID, win, now)
	if len(pts) == 0 && (item.HasStats || item.CPU != "" || item.Memory != "") {
		s.metricsHistory.Record([]docker.Container{item}, now)
		pts = s.metricsHistory.Window(item.ID, win, now)
	}
	if len(pts) == 0 {
		if item.CPU != "" || item.Memory != "" {
			ui.Row(c).Gap(10).Margin(0, 16, 10, 16).Children(func() {
				dockerDetailMetricTile(c, "CPU", cmp.Or(item.CPU, "—"))
				dockerDetailMetricTile(c, locales.KubeMetricsMemory(), cmp.Or(item.Memory, "—"))
			})
		}
		return
	}

	t := c.Theme()
	pal := Colors(t)

	// Header row: uppercase section title on left, 15m / 1h / 6h window switcher on right.
	ui.Row(c).Gap(8).AlignItems(ui.Center).Padding(4, 16, 6, 16).Wrap().Children(func() {
		ui.Text(c, strings.ToUpper(locales.DockerMetricsTitle())).FontSize(11).FontWeight(600).TextColor(pal.TextFaint)
		ui.Box(c).Grow(1)
		segs := make([]segment, len(dockerMetricsWindows))
		for i, w := range dockerMetricsWindows {
			segs[i] = segment{w.label(), ""}
		}
		segments(c, "docker-metrics-window", &d.metricsWindow, segs)
	})

	latest := pts[len(pts)-1]
	peakCPU := 0.0
	maxMem := int64(0)
	memLimit := latest.MemLimitBytes
	for _, p := range pts {
		if p.CPUPct > peakCPU {
			peakCPU = p.CPUPct
		}
		if p.MemUsedBytes > maxMem {
			maxMem = p.MemUsedBytes
		}
		if p.MemLimitBytes > memLimit {
			memLimit = p.MemLimitBytes
		}
	}

	cpuCap := niceCPUCap(peakCPU)
	cpuSummary := fmt.Sprintf("%.1f%% · %s", latest.CPUPct, locales.DockerMetricsPeak(fmt.Sprintf("%.0f%%", math.Round(peakCPU))))

	memCap := memLimit
	if memCap <= 0 || maxMem > memCap {
		memCap = niceBytesCap(maxMem)
	}
	memSummary := formatBytes(latest.MemUsedBytes)
	if memLimit > 0 {
		memSummary = fmt.Sprintf("%s / %s", formatBytes(latest.MemUsedBytes), formatBytes(memLimit))
	}

	cpuCard := func() {
		dockerMetricSeriesCard(c, "docker-cpu-chart", "CPU", cpuSummary, Accent, pts,
			func(p docker.ContainerMetricsSample) float64 { return p.CPUPct },
			cpuCap,
			func(v float64) string { return fmt.Sprintf("%.0f%%", math.Round(v)) },
			func(p docker.ContainerMetricsSample) string {
				return fmt.Sprintf("%s · %.1f%%", p.At.Local().Format("15:04:05"), p.CPUPct)
			},
			&d.metricsHoverCPU,
		)
	}
	memCard := func() {
		dockerMetricSeriesCard(c, "docker-mem-chart", locales.KubeMetricsMemory(), memSummary, pal.InfoText, pts,
			func(p docker.ContainerMetricsSample) float64 { return float64(p.MemUsedBytes) },
			float64(memCap),
			func(v float64) string { return formatBytes(int64(math.Round(v))) },
			func(p docker.ContainerMetricsSample) string {
				return fmt.Sprintf("%s · %s", p.At.Local().Format("15:04:05"), formatBytes(p.MemUsedBytes))
			},
			&d.metricsHoverMem,
		)
	}

	if narrow(c) {
		ui.Column(c).Gap(10).Margin(0, 16, 10, 16).Children(func() {
			cpuCard()
			memCard()
		})
	} else {
		ui.Row(c).Gap(10).Margin(0, 16, 10, 16).Children(func() {
			ui.Column(c).Grow(1).Basis(0).MinWidth(0).Children(cpuCard)
			ui.Column(c).Grow(1).Basis(0).MinWidth(0).Children(memCard)
		})
	}
}

func dockerMetricSeriesCard(
	c *ui.Context,
	key, title, latestLabel string,
	lineColor ui.Color,
	pts []docker.ContainerMetricsSample,
	val func(docker.ContainerMetricsSample) float64,
	yCap float64,
	formatAxis func(float64) string,
	describeSample func(docker.ContainerMetricsSample) string,
	hover *int,
) {
	t := c.Theme()
	pal := Colors(t)
	n := len(pts)
	if yCap <= 0 {
		yCap = 100
	}
	xs := make([]float32, n)
	ys := make([]float32, n)
	for i, p := range pts {
		if n == 1 {
			xs[i] = 1
		} else {
			xs[i] = float32(i) / float32(n-1)
		}
		v := val(p) / yCap
		if v < 0 {
			v = 0
		} else if v > 1 {
			v = 1
		}
		ys[i] = float32(v)
	}
	if *hover >= n {
		*hover = -1
	}

	var bottomTicks []chart.Tick
	if n >= 2 {
		bottomTicks = []chart.Tick{
			{At: 0, Label: pts[0].At.Local().Format("15:04")},
			{At: 0.5, Label: pts[n/2].At.Local().Format("15:04")},
			{At: 1, Label: pts[n-1].At.Local().Format("15:04")},
		}
	} else if n == 1 {
		bottomTicks = []chart.Tick{{At: 1, Label: pts[0].At.Local().Format("15:04")}}
	}

	axes := chart.Axes{
		Left: []chart.Tick{
			{At: 0.5, Value: yCap * 0.5, Label: formatAxis(yCap * 0.5)},
			{At: 1, Value: yCap, Label: formatAxis(yCap)},
		},
		Bottom: bottomTicks,
		Label: func(_ chart.Side, tk chart.Tick) {
			ui.Text(c, tk.Label).NoWrap().Font(FontMono).FontSize(10).TextColor(pal.TextFaint)
		},
	}

	ui.Column(c.Key(key+"-wrap")).Gap(6).Padding(10, 12).Radius(10).BorderWidth(1).BorderColor(pal.Line).Background(pal.Subtle).Children(func() {
		ui.Row(c).AlignItems(ui.Center).Gap(6).Children(func() {
			ui.Text(c, title).FontSize(12.5).FontWeight(500).SingleLine()
			ui.Box(c).Grow(1)
			clipped(c, latestLabel).Font(FontMono).FontSize(11).TextColor(t.TextMuted).Tooltip(latestLabel)
		})
		chart.Plot(c.Key(key), axes, func(area ui.Element) {
			for _, y := range []float32{0, 0.5, 1} {
				chart.RuleY(c, y, 1).Background(pal.Line)
			}
			area.Draw(func(p *ui.Painter, r ui.Rect) {
				if r.W <= 2 || r.H <= 2 {
					return
				}
				if n == 1 {
					px := r.X + xs[0]*r.W
					py := r.Y + (1-ys[0])*r.H
					p.Fill(ui.Rect{X: px - 3, Y: py - 3, W: 6, H: 6}, lineColor, 3)
					return
				}
				if areaPath := chart.Area(r, xs, nil, ys, chart.CurveMonotone); areaPath != nil {
					p.FillPathGradient(areaPath, ui.LinearGradient{
						From:  lineColor.Alpha(0.22),
						To:    lineColor.Alpha(0.02),
						Angle: 180,
					})
				}
				if stroke := chart.Line(r, xs, ys, chart.CurveMonotone); stroke != nil {
					p.StrokePath(stroke, 2, lineColor)
				}
			})

			describe := func(i int) string {
				if i < 0 || i >= n {
					return ""
				}
				return describeSample(pts[i])
			}
			chart.Select(c, area, hover, xs, describe)
			if i := *hover; i >= 0 && i < n {
				chart.RuleX(c, xs[i], 1).Background(pal.ControlBorder)
				chart.Point(c, xs[i], ys[i], 8, 8).Radius(4).Background(lineColor).
					BorderWidth(2).BorderColor(t.Background)
				hAlign := ui.Center
				if xs[i] < 0.25 {
					hAlign = ui.Start
				} else if xs[i] > 0.75 {
					hAlign = ui.End
				}
				vAlign := ui.End
				yAnchor := ys[i] + 0.08
				if ys[i] > 0.72 {
					vAlign = ui.Start
					yAnchor = ys[i] - 0.08
				}
				chart.Anchor(c, xs[i], yAnchor, hAlign, vAlign, func() {
					ui.Text(c.Key(key+"-tip"), describe(i)).NoWrap().
						Padding(3, 8).Radius(6).Background(t.Text).
						Font(FontMono).FontSize(10.5).FontWeight(500).TextColor(t.Background)
				})
			}
		}).Height(92).Gap(5)
	})
}

func niceCPUCap(peak float64) float64 {
	switch {
	case peak <= 10:
		return 20
	case peak <= 25:
		return 50
	case peak <= 50:
		return 100
	default:
		return math.Ceil(peak/50) * 50
	}
}

func niceBytesCap(maxBytes int64) int64 {
	const mib = int64(1024 * 1024)
	if maxBytes <= 0 {
		return 256 * mib
	}
	capVal := int64(float64(maxBytes) * 1.25)
	step := 64 * mib
	if capVal > 1024*mib {
		step = 256 * mib
	}
	return ((capVal + step - 1) / step) * step
}
