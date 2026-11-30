package ui

import (
	"fmt"
	"math"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/chart"

	"github.com/Blinks44/hearth/internal/kube"
	"github.com/Blinks44/hearth/locales"
)

var kubeMetricsWindows = []struct {
	dur   time.Duration
	label func() string
}{
	{15 * time.Minute, locales.KubeMetricsWindow15m},
	{time.Hour, locales.KubeMetricsWindow1h},
	{6 * time.Hour, locales.KubeMetricsWindow6h},
	{24 * time.Hour, locales.KubeMetricsWindow24h},
}

func (a *App) overviewMetricsCharts(c *ui.Context, cl *kube.Cluster) {
	s := &a.cluster
	ctxName := a.router.Query("context")
	if ctxName == "" {
		return
	}
	if !s.metricsHoverInit {
		s.metricsHoverCPU = -1
		s.metricsHoverMem = -1
		s.metricsHoverInit = true
	}
	if s.metricsWindow < 0 || s.metricsWindow >= len(kubeMetricsWindows) {
		s.metricsWindow = 0
	}
	win := kubeMetricsWindows[s.metricsWindow].dur
	pts := s.metricsHistory.Window(ctxName, win, c.Now())
	if len(pts) == 0 {
		// Try recording current snapshot once in case it just arrived or was set directly in tests.
		if cl != nil && s.metricsHistory.Record(ctxName, *cl) {
			pts = s.metricsHistory.Window(ctxName, win, c.Now())
		}
	}
	// Graceful degradation: when metrics-server is unavailable or forbidden (403), hide empty charts cleanly.
	if len(pts) == 0 {
		return
	}

	t := c.Theme()
	pal := Colors(t)
	fromPods := pts[len(pts)-1].FromPods

	ui.Column(c.Key("kube-metrics-history-card")).Radius(12).Clip().BorderWidth(1).BorderColor(pal.Divider).Background(t.Background).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Padding(10, 14).BorderWidth(0, 0, 1, 0).BorderColor(pal.Line).Wrap().Children(func() {
			ui.Icon(c, Icon("activity")).Size(15, 15).TextColor(Accent).Shrink(0)
			ui.Text(c, locales.KubeMetricsHistoryTitle()).FontSize(13.5).FontWeight(500)
			if fromPods {
				aiTag(c, locales.KubeMetricsPodFallback(), pal.InfoSoft, pal.InfoText)
			}
			ui.Box(c).Grow(1)
			segs := make([]segment, len(kubeMetricsWindows))
			for i, w := range kubeMetricsWindows {
				segs[i] = segment{w.label(), ""}
			}
			segments(c, "kube-metrics-window", &s.metricsWindow, segs)
		})

		latest := pts[len(pts)-1]
		cpuLabel := fmt.Sprintf("%.0f%% · %s", math.Round(latest.CPUPct), metricsCPU(latest.CPUCores))
		memLabel := fmt.Sprintf("%.0f%% · %s", math.Round(latest.MemPct), metricsMemory(latest.MemBytes))

		if narrow(c) {
			ui.Column(c).Gap(12).Padding(12, 14).Children(func() {
				kubeMetricSeriesCard(c, "kube-cpu-chart", locales.KubeMetricsCPUUsage(), cpuLabel, Accent, pts, func(p kube.MetricsSample) float64 { return p.CPUPct }, &s.metricsHoverCPU)
				kubeMetricSeriesCard(c, "kube-mem-chart", locales.KubeMetricsMemUsage(), memLabel, t.Success, pts, func(p kube.MetricsSample) float64 { return p.MemPct }, &s.metricsHoverMem)
			})
		} else {
			ui.Row(c).Gap(14).Padding(12, 14).Children(func() {
				ui.Column(c).Grow(1).Basis(0).MinWidth(0).Children(func() {
					kubeMetricSeriesCard(c, "kube-cpu-chart", locales.KubeMetricsCPUUsage(), cpuLabel, Accent, pts, func(p kube.MetricsSample) float64 { return p.CPUPct }, &s.metricsHoverCPU)
				})
				ui.Column(c).Grow(1).Basis(0).MinWidth(0).Children(func() {
					kubeMetricSeriesCard(c, "kube-mem-chart", locales.KubeMetricsMemUsage(), memLabel, t.Success, pts, func(p kube.MetricsSample) float64 { return p.MemPct }, &s.metricsHoverMem)
				})
			})
		}
	})
}

func kubeMetricSeriesCard(c *ui.Context, key, title, latestLabel string, lineColor ui.Color, pts []kube.MetricsSample, val func(kube.MetricsSample) float64, hover *int) {
	t := c.Theme()
	pal := Colors(t)
	n := len(pts)
	xs := make([]float32, n)
	ys := make([]float32, n)
	for i, p := range pts {
		if n == 1 {
			xs[i] = 1
		} else {
			xs[i] = float32(i) / float32(n-1)
		}
		v := val(p) / 100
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
			{At: 0, Value: 0, Label: "0%"},
			{At: 0.5, Value: 50, Label: "50%"},
			{At: 1, Value: 100, Label: "100%"},
		},
		Bottom: bottomTicks,
		Label: func(_ chart.Side, tk chart.Tick) {
			ui.Text(c, tk.Label).NoWrap().Font(FontMono).FontSize(10).TextColor(pal.TextFaint)
		},
	}

	ui.Column(c.Key(key+"-wrap")).Gap(6).Padding(10, 12).Radius(10).BorderWidth(1).BorderColor(pal.Line).Background(pal.Subtle).Children(func() {
		ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Text(c, title).FontSize(12.5).FontWeight(500)
			ui.Box(c).Grow(1)
			ui.Text(c, latestLabel).Font(FontMono).FontSize(11.5).TextColor(t.TextMuted).SingleLine()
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
						From:  lineColor.Alpha(0.24),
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
				return fmt.Sprintf("%s · %.0f%%", pts[i].At.Local().Format("15:04:05"), math.Round(val(pts[i])))
			}
			chart.Select(c, area, hover, xs, describe)
			if i := *hover; i >= 0 && i < n {
				chart.RuleX(c, xs[i], 1).Background(pal.ControlBorder)
				chart.Point(c, xs[i], ys[i], 8, 8).Radius(4).Background(lineColor).
					BorderWidth(2).BorderColor(t.Background)
				hAlign := ui.Center
				if xs[i] < 0.22 {
					hAlign = ui.Start
				} else if xs[i] > 0.78 {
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
		}).Height(108).Gap(6)
	})
}
