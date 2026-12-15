package ui

import (
	"errors"
	"math"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/detect"
	"github.com/Blinks44/hearth/internal/kube"
	"github.com/Blinks44/hearth/locales"
)

func (a *App) metricsNotice(err error) {
	if err == nil {
		a.cluster.metricsNoticeDismissed = ""
		return
	}
	message := locales.KubeMetricsFailed()
	if errors.Is(err, kube.ErrMetricsUnavailable) {
		message = locales.KubeMetricsUnavailable()
	} else if failure, ok := errors.AsType[*kube.Error](err); ok && failure.Access.State == detect.KubeForbidden {
		message = locales.KubeMetricsForbidden()
	}
	if a.cluster.metricsNoticeDismissed == message {
		return
	}
	ui.Row().Key("kube-metrics-notice").Style(s.Align(s.Center), s.Gap(8), s.Padding(7, 8, 7, 12), s.Radius(8), s.Background(pal.InfoSoft), s.NoShrink(true)).Children(func() {
		ui.Icon(Icon("info")).Style(s.Width(14), s.Height(14), s.NoShrink(true), s.TextColor(pal.Info))
		ui.Text(message).Style(s.FontSize(11.5), s.TextColor(pal.InfoText), s.Grow(1), s.MinWidth(0)).Tooltip(err.Error())
		iconButton("x", locales.OpClose()).Style(s.NoShrink(true)).OnClick(func() {
			a.cluster.metricsNoticeDismissed = message
			a.NotifyKube()
		})
	})
}

// metricsCPU says CPU as kubectl top does, in millicores (250m), and in
// cores from one core up (1.5 CPU), where millicores grow long.
func metricsCPU(cores float64) string {
	switch {
	case cores > 0 && cores < 0.001:
		return "<" + locales.KubeMetricsMillicores(1)
	case cores >= 1:
		return locales.KubeMetricsCores(math.Round(cores*100) / 100)
	}
	return locales.KubeMetricsMillicores(math.Round(cores * 1000))
}

// metricsMemory says memory in MiB, and in GiB from 1 GiB up.
func metricsMemory(bytes float64) string {
	switch {
	case bytes > 0 && bytes < 1<<20:
		return "<" + locales.KubeMetricsMiB(1)
	case bytes >= 1<<30:
		return locales.KubeMetricsGiB(math.Round(bytes/(1<<30)*100) / 100)
	}
	return locales.KubeMetricsMiB(math.Round(bytes / (1 << 20)))
}

func podMetricCell(usage *kube.Resources, limits kube.Resources, memory bool) {
	text, color := "–", pal.TextFaint
	tip := locales.KubeMetricsNoSample()
	if usage != nil {
		value, limit := usage.CPU, limits.CPU
		format := metricsCPU
		if memory {
			value, limit, format = usage.Memory, limits.Memory, metricsMemory
		}
		text = format(value)
		tip = text
		if limit > 0 {
			share := value / limit
			text += " · " + requestPercent(share)
			tip = text + " / " + format(limit)
			if share >= .9 {
				color = pal.WarningText
			}
		}
	}
	ui.Text(text).Style(s.Font(FontMono), s.FontSize(11.5), s.TextAlign(s.End), s.SingleLine(true), s.TextColor(color)).Tooltip(tip)
}

// workloadMetrics is what a pod uses of its CPU and memory: for each, the
// use, a bar of it against the limit (or the request without one) with
// the request marked, and the request and limit in words.
func workloadMetrics(usage *kube.Resources, requests, limits kube.Resources) {
	ui.Column().Style(s.Gap(12), s.Padding(4, 16, 10, 16)).Children(func() {
		for _, memory := range []bool{false, true} {
			metricBar(usage, requests, limits, memory)
		}
	})
}

func metricBar(usage *kube.Resources, requests, limits kube.Resources, memory bool) {
	label, requested, limit, format := "CPU", requests.CPU, limits.CPU, metricsCPU
	if memory {
		label, requested, limit, format = locales.KubeMetricsMemory(), requests.Memory, limits.Memory, metricsMemory
	}
	used, sampled := 0.0, usage != nil
	if sampled {
		used = usage.CPU
		if memory {
			used = usage.Memory
		}
	}
	// The bar's whole is the limit, or the request when there is none.
	scale, of := limit, locales.KubeMetricsOfLimit
	if scale == 0 {
		scale, of = requested, locales.KubeMetricsOfRequest
	}
	ui.Column().Style(s.Gap(5)).Children(func() {
		ui.Row().Style(s.Gap(8), s.Align(s.Baseline)).Children(func() {
			ui.Text(label).Style(s.FontSize(12.5), s.FontWeight(500), s.Grow(1))
			if !sampled {
				ui.Text(locales.KubeMetricsNoSample()).Style(s.FontSize(11.5), s.TextColor(pal.TextFaint))
				return
			}
			ui.Text(format(used)).Style(s.Font(FontMono), s.FontSize(12))
			if scale > 0 {
				color := s.Palette.TextMuted
				if used/scale >= .9 {
					color = pal.WarningText
				}
				ui.Text(of(requestPercent(used/scale))).Style(s.FontSize(11.5), s.TextColor(color))
			}
		})
		if scale > 0 {
			share := used / scale
			color := s.Palette.Success
			switch {
			case share >= 1 && limit > 0:
				color = s.Palette.Danger
			case share >= .9:
				color = s.Palette.Warning
			}
			ui.Row().Style(s.Height(6), s.Radius(3), s.Background(pal.Line)).Children(func() {
				if sampled && share > 0 {
					ui.Box().Style(s.Width(s.Percent(float32(min(share, 1)*100))), s.Height(6), s.Radius(3), s.Background(color), barMotion)
				}
				if limit > 0 && requested > 0 && requested < limit {
					// The request, as a tick on the limit's bar.
					ui.Box().Style(s.Position(s.Absolute), s.Left(s.Percent(float32(requested/limit*100))), s.Top(-2), s.Width(2), s.Height(10), s.Radius(1), s.Background(s.Palette.TextMuted))
				}
			})
		}
		parts := []string{locales.KubeMetricsRequestIs(format(requested)), locales.KubeMetricsLimitIs(format(limit))}
		if requested == 0 {
			parts[0] = locales.KubeMetricsNoRequest()
		}
		if limit == 0 {
			parts[1] = locales.KubeMetricsNoLimit()
		}
		ui.Text(strings.Join(parts, " · ")).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
	})
}

// containerMetrics is a container's use in one line under its row.
func containerMetrics(ct kube.Container) {
	if ct.Usage == nil && ct.Requests == (kube.Resources{}) && ct.Limits == (kube.Resources{}) {
		return
	}

	parts := make([]string, 0, 2)
	for _, memory := range []bool{false, true} {
		label, used, requested, limit, format := "CPU", 0.0, ct.Requests.CPU, ct.Limits.CPU, metricsCPU
		if memory {
			label, requested, limit, format = locales.KubeMetricsMemory(), ct.Requests.Memory, ct.Limits.Memory, metricsMemory
		}
		value := "–"
		if ct.Usage != nil {
			used = ct.Usage.CPU
			if memory {
				used = ct.Usage.Memory
			}
			value = format(used)
		}
		text := label + " " + value
		switch {
		case requested > 0 && limit > 0:
			text += " (" + locales.KubeMetricsBounds(format(requested), format(limit)) + ")"
		case requested > 0:
			text += " (" + locales.KubeMetricsRequestIs(format(requested)) + ")"
		case limit > 0:
			text += " (" + locales.KubeMetricsLimitIs(format(limit)) + ")"
		}
		parts = append(parts, text)
	}
	ui.Text(strings.Join(parts, "   ")).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.Padding(0, 16, 8, 30))
}
