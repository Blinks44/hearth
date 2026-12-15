package ui

import (
	"fmt"
	"math"
	"time"

	"github.com/egoist/mygo/style"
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

func (a *App) overviewMetricsCharts(cl *kube.Cluster) {
	c := ui.Current()
	s := &a.cluster
	winSig := boundSignal(
		func() int { a.readKube(); return s.metricsWindow },
		func(v int) { s.metricsWindow = v; a.NotifyKube() },
	)
	ui.Dynamic(func() {
		a.readKube()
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
		cur := cl
		if s.data != nil {
			cur = s.data
		}
		win := kubeMetricsWindows[s.metricsWindow].dur
		pts := s.metricsHistory.Window(ctxName, win, c.Now())
		if len(pts) == 0 {
			// Try recording current snapshot once in case it just arrived or was set directly in tests.
			if cur != nil && s.metricsHistory.Record(ctxName, *cur) {
				pts = s.metricsHistory.Window(ctxName, win, c.Now())
			}
		}
		// Graceful degradation: when metrics-server is unavailable or forbidden (403), hide empty charts cleanly.
		if len(pts) == 0 {
			return
		}

		fromPods := pts[len(pts)-1].FromPods

		ui.Column().Key("kube-metrics-history-card").Style(style.Radius(12), style.Overflow(style.Clip), style.BorderWidth(1), style.BorderColor(pal.Divider), style.Background(style.Palette.Background)).Children(func() {
			ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Padding(10, 14), style.BorderColor(pal.Line), style.Wrap(true), style.BorderWidth(0, 0, 1, 0)).Children(func() {
				ui.Icon(Icon("activity")).Style(style.Width(15), style.Height(15), style.TextColor(Accent), style.NoShrink(true))
				ui.Text(locales.KubeMetricsHistoryTitle()).Style(style.FontSize(13.5), style.FontWeight(500))
				if fromPods {
					aiTag(locales.KubeMetricsPodFallback(), pal.InfoSoft, pal.InfoText)
				}
				ui.Box().Style(style.Grow(1))
				segs := make([]segment, len(kubeMetricsWindows))
				for i, w := range kubeMetricsWindows {
					segs[i] = segment{w.label(), ""}
				}
				segments("kube-metrics-window", winSig, segs)
			})

			latest := pts[len(pts)-1]
			cpuLabel := fmt.Sprintf("%.0f%% · %s", math.Round(latest.CPUPct), metricsCPU(latest.CPUCores))
			memLabel := fmt.Sprintf("%.0f%% · %s", math.Round(latest.MemPct), metricsMemory(latest.MemBytes))

			ui.Show(narrow, func() {
				ui.Column().Style(style.Gap(12), style.Padding(12, 14)).Children(func() {
					kubeMetricSeriesCard("kube-cpu-chart", locales.KubeMetricsCPUUsage(), cpuLabel, Accent, pts, func(p kube.MetricsSample) float64 { return p.CPUPct }, &s.metricsHoverCPU)
					kubeMetricSeriesCard("kube-mem-chart", locales.KubeMetricsMemUsage(), memLabel, style.Palette.Success, pts, func(p kube.MetricsSample) float64 { return p.MemPct }, &s.metricsHoverMem)
				})
			}, func() {
				ui.Row().Style(style.Gap(14), style.Padding(12, 14)).Children(func() {
					ui.Column().Style(style.Grow(1), style.Basis(0), style.MinWidth(0)).Children(func() {
						kubeMetricSeriesCard("kube-cpu-chart", locales.KubeMetricsCPUUsage(), cpuLabel, Accent, pts, func(p kube.MetricsSample) float64 { return p.CPUPct }, &s.metricsHoverCPU)
					})
					ui.Column().Style(style.Grow(1), style.Basis(0), style.MinWidth(0)).Children(func() {
						kubeMetricSeriesCard("kube-mem-chart", locales.KubeMetricsMemUsage(), memLabel, style.Palette.Success, pts, func(p kube.MetricsSample) float64 { return p.MemPct }, &s.metricsHoverMem)
					})
				})
			})
		})
	})
}

func kubeMetricSeriesCard(key, title, latestLabel string, lineColor style.Color, pts []kube.MetricsSample, val func(kube.MetricsSample) float64, hover *int) {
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
	hoverSig := ui.NewSignal(*hover)
	ui.Watch(hoverSig.Get, func(v, _ int) {
		*hover = v
	})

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
		Gap:    6,
		Label: func(_ chart.Side, tk chart.Tick) {
			ui.Text(tk.Label).Style(style.NoWrap(true), style.Font(FontMono), style.FontSize(10), style.TextColor(pal.TextFaint))
		},
	}

	ui.Column().Key(key+"-wrap").Style(style.Gap(6), style.Padding(10, 12), style.Radius(10), style.BorderWidth(1), style.BorderColor(pal.Line), style.Background(pal.Subtle)).Children(func() {
		ui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
			ui.Text(title).Style(style.FontSize(12.5), style.FontWeight(500))
			ui.Box().Style(style.Grow(1))
			ui.Text(latestLabel).Style(style.Font(FontMono), style.FontSize(11.5), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
		})
		chart.Plot(axes, func(area ui.Element) {
			for _, y := range []float32{0, 0.5, 1} {
				chart.RuleY(y, 1).Style(style.Background(pal.Line))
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
			chart.Select(area, chart.Selection{
				Index:    hoverSig,
				Xs:       func() []float32 { return xs },
				Label:    title,
				Describe: describe,
			})
			ui.Dynamic(func() {
				i := hoverSig.Get()
				if i < 0 || i >= n {
					return
				}
				chart.RuleX(xs[i], 1).Style(style.Background(pal.ControlBorder))
				chart.Point(xs[i], ys[i], 8, 8).Style(
					style.Radius(4),
					style.Background(lineColor),
					style.BorderWidth(2),
					style.BorderColor(style.Palette.Background),
				)
				hAlign := style.Center
				if xs[i] < 0.22 {
					hAlign = style.Start
				} else if xs[i] > 0.78 {
					hAlign = style.End
				}
				vAlign := style.End
				yAnchor := ys[i] + 0.08
				if ys[i] > 0.72 {
					vAlign = style.Start
					yAnchor = ys[i] - 0.08
				}
				chart.Anchor(xs[i], yAnchor, hAlign, vAlign, func() {
					ui.Text(describe(i)).Key(key+"-tip").Style(style.NoWrap(true), style.Padding(3, 8), style.Radius(6), style.Background(style.Palette.
						Text), style.Font(FontMono), style.FontSize(10.5), style.FontWeight(500), style.TextColor(style.Palette.
						Background))
				})
			})
		}).Key(key).Style(style.Height(108))
	})
}
