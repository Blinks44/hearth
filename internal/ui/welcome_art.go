package ui

import (
	"path/filepath"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/chart"

	"github.com/Blinks44/hearth/locales"
)

var (
	tourDarkBoxBg     = s.LightDark(s.RGB(0x1E, 0x1C, 0x19), s.RGB(0x14, 0x12, 0x10))
	tourDarkBoxBorder = s.RGB(0x34, 0x31, 0x2C)

	tourThemePillStyle = s.Of(
		s.Radius(6),
		s.Background(colorSegmentPill),
		s.BorderWidth(1),
		s.BorderColor(colorSegmentPillBorder),
		s.Shadow(s.BoxShadow{X: 0, Y: 1, Blur: 3, Spread: 0, Color: colorSegmentPillShadow}),
	)
)

func (a *App) tourStage(step int, compact bool) {
	switch step {
	case 2:
		a.tourInfraStage(compact)
	case 3:
		a.tourMonitorStage(compact)
	case 4:
		a.tourMaintStage(compact)
	case 5:
		a.tourMCPStage(compact)
	default:
		a.tourReadyStage(compact)
	}
}

func tourPill(text string, bg, fg s.Color) {
	ui.Box().Style(s.Padding(4, 10), s.Radius(11), s.Background(bg), s.NoShrink(true)).Children(func() {
		ui.Text(text).Style(s.FontSize(10.5), s.FontWeight(700), s.TextColor(fg), s.SingleLine(true))
	})
}

func tourLogoTile(key string, size float32) {
	ui.Box().Style(s.Width(size), s.Height(size), s.Radius(8), s.Background(pal.Subtle), s.BorderWidth(1), s.BorderColor(pal.Divider), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true)).Children(func() {
		iconOrLogo(key, size*0.58, s.Palette.Text)
	})
}

func tourIsland(key string, accentBorder bool, body func()) {
	border := pal.Divider
	if accentBorder {
		border = Accent.Alpha(0.45)
	}
	ui.Column().Key(key).Style(
		s.Grow(1), s.Basis(0), s.MinWidth(0), s.Padding(18), s.Radius(14),
		s.Background(s.Palette.Background),
		s.BorderWidth(1), s.BorderColor(border),
		s.Shadow(s.BoxShadow{X: 0, Y: 6, Blur: 20, Spread: 0, Color: pal.Shadow}),
		s.Gap(12),
	).Children(body)
}

func tourStaticSwitch(color s.Color) {
	ui.Box().Style(s.Width(32), s.Height(18), s.Radius(9), s.Background(color), s.NoShrink(true)).Children(func() {
		ui.Box().Style(s.Position(s.Absolute), s.Left(16), s.Top(2), s.Width(14), s.Height(14), s.Radius(7), s.Background(s.RGB(0xFF, 0xFF, 0xFF)))
	})
}

// Step 2: Infrastructure (Docker · Kubernetes · Databases).
func (a *App) tourInfraStage(compact bool) {
	gap := float32(18)
	if compact {
		gap = 12
	}

	ui.Row().Key("tour-infra").Style(s.Width(s.Fill), s.MaxWidth(1160), s.Gap(gap), s.Align(s.Stretch)).Children(func() {
		// Card 1: Docker & Containers.
		tourIsland("tour-card-docker", false, func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(10)).Children(func() {
				tourLogoTile("brand/docker", 34)
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
					ui.Text(locales.TourDockerTitle()).Style(s.FontSize(14.5), s.FontWeight(700), s.SingleLine(true))
					ui.Text("Colima · Compose · WSL2").Style(s.FontSize(11), s.TextColor(pal.TextFaint), s.SingleLine(true))
				})
				tourPill("running", pal.SuccessSoft, pal.SuccessText)
			})
			ui.Row().Style(s.Padding(7, 10), s.Radius(8), s.Background(pal.Subtle), s.BorderWidth(1), s.BorderColor(pal.Line), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
				ui.Text("hearth-api · compose").Style(s.Font(FontMono), s.FontSize(11), s.FontWeight(600), s.SingleLine(true), s.Shrink(1))
				ui.Text("3/3").Style(s.Font(FontMono), s.FontSize(11), s.FontWeight(600), s.TextColor(pal.SuccessText), s.NoShrink(true))
			})
			for i, ct := range []struct{ name, img, port, mem string }{
				{"api-server", "golang:1.27", ":8080", "116 MB"},
				{"postgres-16", "postgres:16-alpine", ":5432", "42 MB"},
				{"redis-cache", "redis:7.4-alpine", ":6379", "18 MB"},
			} {
				ui.Row().Key("dk-"+strconv.Itoa(i)).Style(s.Padding(7, 10), s.Radius(9), s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(pal.Line), s.Align(s.Center), s.Gap(8)).Children(func() {
					ui.Box().Style(s.Width(7), s.Height(7), s.Radius(4), s.Background(s.Palette.Success), s.NoShrink(true))
					ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
						ui.Text(ct.name).Style(s.FontSize(12), s.FontWeight(600), s.SingleLine(true))
						ui.Text(ct.img).Style(s.Font(FontMono), s.FontSize(10), s.TextColor(pal.TextFaint), s.SingleLine(true))
					})
					ui.Text(ct.port).Style(s.Font(FontMono), s.FontSize(10.5), s.TextColor(pal.Info), s.NoShrink(true))
					ui.Text(ct.mem).Style(s.Font(FontMono), s.FontSize(10.5), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
				})
			}
			ui.Column().Style(s.Padding(10), s.Radius(10), s.Background(tourDarkBoxBg), s.BorderWidth(1), s.BorderColor(tourDarkBoxBorder), s.Gap(4)).Children(func() {
				ui.Text("LOGS · api-server · exec /bin/sh").Style(s.Font(FontMono), s.FontSize(9.5), s.FontWeight(600), s.TextColor(s.RGB(0x7D, 0x77, 0x6E)), s.SingleLine(true))
				ui.Text("11:14:02 INFO listening :8080\n11:14:03 OK   postgres pool ready\n11:14:05 GET  /v1/health 200 1.2ms").
					Style(s.Font(FontMono), s.FontSize(10), s.LineHeight(1.45), s.TextColor(s.RGB(0xE5, 0xE2, 0xDC)))
			})
			ui.Box().Style(s.Grow(1))
			ui.Text(locales.TourDockerFoot()).Style(s.FontSize(12), s.LineHeight(1.4), s.TextColor(s.Palette.TextMuted))
		})

		// Card 2: Kubernetes.
		tourIsland("tour-card-kube", false, func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(10)).Children(func() {
				tourLogoTile("brand/kubernetes", 34)
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
					ui.Text("Kubernetes").Style(s.FontSize(14.5), s.FontWeight(700), s.SingleLine(true))
					ui.Text("Pods · Helm · Port-forward").Style(s.FontSize(11), s.TextColor(pal.TextFaint), s.SingleLine(true))
				})
				tourPill("prod-eu", pal.InfoSoft, pal.InfoText)
			})
			ui.Row().Style(s.Padding(7, 10), s.Radius(8), s.Background(pal.Subtle), s.BorderWidth(1), s.BorderColor(pal.Line)).Children(func() {
				ui.Text("ns: checkout · CPU 38% · RAM 61% · 12 pods").Style(s.Font(FontMono), s.FontSize(10.5), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.Shrink(1))
			})
			for i, pod := range []struct {
				name, state, meta string
				warn              bool
			}{
				{"checkout-api-7f8b", "Running", "2/2 · 14d", false},
				{"worker-queue-4a1c", "Running", "1/1 · 6d", false},
				{"mailer-cron-9d2e", "CrashLoop", "0/1 · 2m", true},
			} {
				rowBg, rowBorder := s.Palette.Background, pal.Line
				pillBg, pillFg := pal.SuccessSoft, pal.SuccessText
				if pod.warn {
					rowBg, rowBorder = pal.WarningSoft.Alpha(0.45), s.Palette.Warning.Alpha(0.45)
					pillBg, pillFg = pal.WarningSoft, pal.WarningText
				}
				ui.Row().Key("kp-"+strconv.Itoa(i)).Style(s.Padding(9, 10), s.Radius(9), s.Background(rowBg), s.BorderWidth(1), s.BorderColor(rowBorder), s.Align(s.Center), s.Gap(6)).Children(func() {
					ui.Text(pod.name).Style(s.Font(FontMono), s.FontSize(11), s.FontWeight(600), s.Grow(1), s.MinWidth(0), s.SingleLine(true))
					tourPill(pod.state, pillBg, pillFg)
					ui.Text(pod.meta).Style(s.Font(FontMono), s.FontSize(10), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
				})
			}
			ui.Column().Style(s.Padding(10), s.Radius(10), s.Background(pal.Subtle), s.BorderWidth(1), s.BorderColor(pal.Divider), s.Gap(5)).Children(func() {
				ui.Text("PORT-FORWARD & HELM").Style(s.FontSize(9.5), s.FontWeight(700), s.TextColor(pal.TextFaint), s.SingleLine(true))
				ui.Text("127.0.0.1:8080 → checkout-api:80").Style(s.Font(FontMono), s.FontSize(11), s.FontWeight(600), s.TextColor(pal.SuccessText), s.SingleLine(true))
				ui.Text("Helm: checkout-app · rev 14 · diff vs rev 13").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
			})
			ui.Box().Style(s.Grow(1))
			ui.Text(locales.TourKubeFoot(tourKubeShortcut)).Style(s.FontSize(12), s.LineHeight(1.4), s.TextColor(s.Palette.TextMuted))
		})

		// Card 3: Databases.
		tourIsland("tour-card-db", false, func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(10)).Children(func() {
				tourLogoTile("brand/postgresql", 34)
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
					ui.Text(locales.DatabasesTitle()).Style(s.FontSize(14.5), s.FontWeight(700), s.SingleLine(true))
					ui.Text("PG · MySQL · SQLite · Redis").Style(s.FontSize(11), s.TextColor(pal.TextFaint), s.SingleLine(true))
				})
				tourPill("1.4 ms", pal.Muted, s.Palette.TextMuted)
			})
			ui.Row().Style(s.Gap(6)).Children(func() {
				for i, tab := range []string{"users", "orders", "SQL", "Redis"} {
					bg, fg, brd := pal.Subtle, s.Palette.TextMuted, pal.Line
					if i == 0 {
						bg, fg, brd = pal.AccentSoft, pal.AccentInk, Accent.Alpha(0.35)
					}
					ui.Box().Key("dbt-"+tab).Style(s.Padding(4, 10), s.Radius(7), s.Background(bg), s.BorderWidth(1), s.BorderColor(brd)).Children(func() {
						ui.Text(tab).Style(s.Font(FontMono), s.FontSize(10.5), s.FontWeight(600), s.TextColor(fg), s.SingleLine(true))
					})
				}
			})
			ui.Column().Style(s.Radius(10), s.Overflow(s.Clip), s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(pal.Line)).Children(func() {
				ui.Row().Style(s.Padding(6, 10), s.Background(pal.Subtle), s.Gap(6)).Children(func() {
					ui.Text("id").Style(s.Font(FontMono), s.FontSize(10), s.FontWeight(600), s.TextColor(pal.TextFaint), s.Width(36), s.NoShrink(true))
					ui.Text("email").Style(s.Font(FontMono), s.FontSize(10), s.FontWeight(600), s.TextColor(pal.TextFaint), s.Grow(1), s.MinWidth(0))
					ui.Text("plan").Style(s.Font(FontMono), s.FontSize(10), s.FontWeight(600), s.TextColor(pal.TextFaint), s.Width(42), s.NoShrink(true))
					ui.Text("status").Style(s.Font(FontMono), s.FontSize(10), s.FontWeight(600), s.TextColor(pal.TextFaint), s.Width(46), s.NoShrink(true))
				})
				for i, r := range []struct {
					id, email, plan, st string
					edited              bool
				}{
					{"1042", "alex@dev.io", "pro", "active", false},
					{"1043", "mira@lab.co", "team", "active", false},
					{"1044", "dan@app.dev", "pro*", "trial", true},
				} {
					rowColor := s.Palette.Text
					stColor := pal.SuccessText
					if r.edited {
						rowColor = pal.AccentInk
						stColor = pal.TextFaint
					}
					ui.Row().Key("dbr-"+strconv.Itoa(i)).Style(s.Padding(7, 10), s.BorderColor(pal.Line), s.Gap(6), s.BorderWidth(1, 0, 0, 0)).Children(func() {
						ui.Text(r.id).Style(s.Font(FontMono), s.FontSize(10.5), s.TextColor(s.Palette.TextMuted), s.Width(36), s.NoShrink(true))
						ui.Text(r.email).Style(s.Font(FontMono), s.FontSize(10.5), s.TextColor(rowColor), s.Grow(1), s.MinWidth(0), s.SingleLine(true))
						ui.Text(r.plan).Style(s.Font(FontMono), s.FontSize(10.5), s.TextColor(rowColor), s.Width(42), s.NoShrink(true))
						ui.Text(r.st).Style(s.Font(FontMono), s.FontSize(10.5), s.FontWeight(600), s.TextColor(stColor), s.Width(46), s.NoShrink(true))
					})
				}
			})
			ui.Column().Style(s.Padding(10), s.Radius(10), s.Background(pal.Subtle), s.BorderWidth(1), s.BorderColor(pal.Divider), s.Gap(4)).Children(func() {
				ui.Text(locales.TourDbStaged()).Style(s.FontSize(9.5), s.FontWeight(700), s.TextColor(pal.TextFaint), s.SingleLine(true))
				ui.Text("BEGIN;\nUPDATE users SET plan = 'pro' WHERE id = 1044;\nCOMMIT;").
					Style(s.Font(FontMono), s.FontSize(10), s.LineHeight(1.45), s.TextColor(s.Palette.TextMuted))
			})
			ui.Box().Style(s.Grow(1))
			ui.Text(locales.TourDbFoot()).Style(s.FontSize(12), s.LineHeight(1.4), s.TextColor(s.Palette.TextMuted))
		})
	})
}

// Step 3: Monitoring (AI Quotas · System Resources).
func (a *App) tourMonitorStage(compact bool) {
	gap := float32(20)
	if compact {
		gap = 14
	}

	ui.Row().Key("tour-monitor").Style(s.Width(s.Fill), s.MaxWidth(1160), s.Gap(gap), s.Align(s.Stretch)).Children(func() {
		// Left: AI Quotas.
		tourIsland("tour-card-quotas", false, func() {
			ui.Row().Style(s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(8)).Children(func() {
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
					ui.Text(locales.TourQuotasTitle()).Style(s.FontSize(15.5), s.FontWeight(700), s.SingleLine(true))
					ui.Text(locales.TourQuotasSub()).Style(s.FontSize(11.5), s.TextColor(pal.TextFaint), s.SingleLine(true))
				})
				tourPill(tourTrayTitle(), pal.AccentSoft, pal.AccentInk)
			})
			for i, q := range []struct {
				name, brand, meta, sub string
				pct, pace              float32
				color                  s.Color
			}{
				{"Claude Code", "brand/claude", "5h · 2h 14m", "Weekly 41%", 0.64, 0.56, Accent},
				{"Codex", "brand/openai", "5h · 4h 05m", "Weekly 68%", 0.82, 0.65, s.Palette.Success},
				{"Cursor", "brand/cursor", "Monthly · $14.40 / $20", "28% left", 0.28, 0.44, s.Palette.Warning},
				{"Gemini CLI", "brand/googlegemini", "Daily · 11h", "Pro plan", 0.91, 0.78, s.Palette.Success},
			} {
				ui.Row().Key("tq-"+strconv.Itoa(i)).Style(s.Padding(10, 12), s.Radius(10), s.Background(pal.Subtle), s.BorderWidth(1), s.BorderColor(pal.Line), s.Align(s.Center), s.Gap(10)).Children(func() {
					tourLogoTile(q.brand, 34)
					ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(5)).Children(func() {
						ui.Row().Style(s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(6)).Children(func() {
							ui.Text(q.name).Style(s.FontSize(13), s.FontWeight(700), s.SingleLine(true), s.Shrink(1))
							ui.Textf("%d%%", int(q.pct*100)).Style(s.Font(FontMono), s.FontSize(12.5), s.FontWeight(700), s.NoShrink(true))
						})
						ui.Row().Style(s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(6)).Children(func() {
							ui.Text(q.meta).Style(s.FontSize(10.5), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.Shrink(1))
							ui.Text(q.sub).Style(s.Font(FontMono), s.FontSize(10), s.TextColor(pal.TextFaint), s.SingleLine(true), s.NoShrink(true))
						})
						ui.Box().Style(s.Width(s.Fill), s.Height(6), s.Radius(3), s.Background(pal.Muted)).Children(func() {
							ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Height(6), s.Width(s.Percent(q.pct*100)), s.Radius(3), s.Background(q.color))
							ui.Box().Style(s.Position(s.Absolute), s.Left(s.Percent(q.pace*100)), s.Top(-1), s.Width(2), s.Height(8), s.Background(s.Palette.Text.Alpha(0.45)))
						})
					})
				})
			}
			ui.Box().Style(s.Grow(1))
			ui.Box().Style(s.Width(s.Fill), s.Padding(10, 12), s.Radius(10), s.Background(pal.AccentSoft), s.BorderWidth(1), s.BorderColor(Accent.Alpha(0.25))).Children(func() {
				ui.Text(locales.TourQuotasFoot()).Style(s.FontSize(11.5), s.LineHeight(1.4), s.TextColor(pal.AccentInk))
			})
		})

		// Right: System Resources.
		tourIsland("tour-card-resources", false, func() {
			ui.Row().Style(s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(8)).Children(func() {
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
					ui.Text(locales.TourResTitle()).Style(s.FontSize(15.5), s.FontWeight(700), s.SingleLine(true))
					ui.Text(locales.TourResSub()).Style(s.FontSize(11.5), s.TextColor(pal.TextFaint), s.SingleLine(true))
				})
				tourPill("Live · 2s", pal.SuccessSoft, pal.SuccessText)
			})
			ui.Row().Style(s.Gap(10)).Children(func() {
				for i, k := range []struct {
					lbl, val, sub string
					dot           s.Color
				}{
					{"CPU", "24%", "10P + 2E", Accent},
					{"RAM", "21.4 GB", "32 GB total", pal.Info},
					{"NET", "↓ 14.2 MB/s", "↑ 1.8 MB/s", s.Palette.Success},
				} {
					ui.Column().Key("tkpi-"+strconv.Itoa(i)).Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Padding(10, 12), s.Radius(10), s.Background(pal.Subtle), s.BorderWidth(1), s.BorderColor(pal.Line), s.Gap(3)).Children(func() {
						ui.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
							ui.Box().Style(s.Width(6), s.Height(6), s.Radius(3), s.Background(k.dot), s.NoShrink(true))
							ui.Text(k.lbl).Style(s.FontSize(10), s.FontWeight(700), s.TextColor(pal.TextFaint), s.SingleLine(true))
						})
						ui.Text(k.val).Style(s.Font(FontMono), s.FontSize(14.5), s.FontWeight(700), s.SingleLine(true))
						ui.Text(k.sub).Style(s.FontSize(10.5), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
					})
				}
			})
			// Smooth CPU sparkline via mygo/ui/chart.
			ui.Column().Style(s.Width(s.Fill), s.Padding(10, 12), s.Radius(10), s.Background(pal.Subtle), s.BorderWidth(1), s.BorderColor(pal.Line), s.Gap(6)).Children(func() {
				ui.Row().Style(s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
					ui.Text(locales.TourResCpuLabel()).Style(s.FontSize(10), s.FontWeight(700), s.TextColor(pal.TextFaint), s.SingleLine(true))
					ui.Row().Style(s.Gap(4)).Children(func() {
						tourPill("1m", s.Palette.Background, s.Palette.Text)
						tourPill("1h", pal.Muted, s.Palette.TextMuted)
						tourPill("12h", pal.Muted, s.Palette.TextMuted)
					})
				})
				chart.Plot(chart.Axes{}, func(area ui.Element) {
					area.Draw(func(p *ui.Painter, r ui.Rect) {
						if r.W <= 4 || r.H <= 4 {
							return
						}
						xs := []float32{0, 0.08, 0.16, 0.25, 0.34, 0.43, 0.52, 0.62, 0.72, 0.82, 0.91, 1}
						ys := []float32{0.18, 0.28, 0.34, 0.31, 0.62, 0.46, 0.41, 0.78, 0.52, 0.44, 0.60, 0.66}
						if areaPath := chart.Area(r, xs, nil, ys, chart.CurveMonotone); areaPath != nil {
							p.FillPathGradient(areaPath, ui.LinearGradient{
								From:  Accent.Alpha(0.24),
								To:    Accent.Alpha(0.01),
								Angle: 180,
							})
						}
						if linePath := chart.Line(r, xs, ys, chart.CurveMonotone); linePath != nil {
							p.StrokePath(linePath, 2.2, Accent)
						}
						lastX := r.X + r.W - 3
						lastY := r.Y + (1-ys[len(ys)-1])*r.H
						p.Fill(ui.Rect{X: lastX - 3, Y: lastY - 3, W: 6, H: 6}, Accent, 3)
					})
				}).Key("tour-cpu-chart").Style(s.Width(s.Fill), s.Height(72))
			})
			// Dev-stack RAM bar.
			ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
				ui.Text(locales.TourResRamLabel()).Style(s.FontSize(10), s.FontWeight(700), s.TextColor(pal.TextFaint), s.SingleLine(true))
				ui.Row().Style(s.Width(s.Fill), s.Height(9), s.Gap(3)).Children(func() {
					ui.Box().Style(s.Grow(29), s.Height(9), s.Radius(3), s.Background(pal.Info))
					ui.Box().Style(s.Grow(22), s.Height(9), s.Radius(3), s.Background(Accent))
					ui.Box().Style(s.Grow(10), s.Height(9), s.Radius(3), s.Background(s.Palette.Success))
					ui.Box().Style(s.Grow(39), s.Height(9), s.Radius(3), s.Background(pal.ControlBorder))
				})
				ui.Row().Style(s.Gap(12), s.Wrap(true)).Children(func() {
					for i, seg := range []struct {
						lbl string
						col s.Color
					}{
						{"Docker 6.2 GB", pal.Info},
						{"IDE 4.8 GB", Accent},
						{"Node/Go 1.9 GB", s.Palette.Success},
					} {
						ui.Row().Key("rseg-"+strconv.Itoa(i)).Style(s.Align(s.Center), s.Gap(5)).Children(func() {
							ui.Box().Style(s.Width(6), s.Height(6), s.Radius(3), s.Background(seg.col), s.NoShrink(true))
							ui.Text(seg.lbl).Style(s.FontSize(10.5), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
						})
					}
				})
			})
			for i, pr := range []struct{ name, meta, cpu, mem string }{
				{"com.docker.backend", "Docker · 142 threads", "8.4%", "6.2 GB"},
				{"WebStorm", "IDE · ~/dev/hearth", "4.1%", "4.8 GB"},
			} {
				ui.Row().Key("tpr-"+strconv.Itoa(i)).Style(s.Padding(8, 12), s.Radius(9), s.Background(pal.Subtle), s.BorderWidth(1), s.BorderColor(pal.Line), s.Align(s.Center), s.Gap(8)).Children(func() {
					ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
						ui.Text(pr.name).Style(s.FontSize(12), s.FontWeight(600), s.SingleLine(true))
						ui.Text(pr.meta).Style(s.Font(FontMono), s.FontSize(10), s.TextColor(pal.TextFaint), s.SingleLine(true))
					})
					ui.Text(pr.cpu).Style(s.Font(FontMono), s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
					ui.Text(pr.mem).Style(s.Font(FontMono), s.FontSize(11), s.FontWeight(700), s.NoShrink(true))
				})
			}
		})
	})
}

// Step 4: Maintenance (Package Managers GUI · Safe Disk Cleanup).
func (a *App) tourMaintStage(compact bool) {
	gap := float32(20)
	if compact {
		gap = 14
	}

	ui.Row().Key("tour-maint").Style(s.Width(s.Fill), s.MaxWidth(1160), s.Gap(gap), s.Align(s.Stretch)).Children(func() {
		// Left: Package Managers GUI.
		tourIsland("tour-card-packages", false, func() {
			ui.Row().Style(s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(8)).Children(func() {
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
					ui.Text(locales.TourPkgTitle()).Style(s.FontSize(15.5), s.FontWeight(700), s.SingleLine(true))
					ui.Text(locales.TourPkgSub()).Style(s.FontSize(11.5), s.TextColor(pal.TextFaint), s.SingleLine(true))
				})
				tourPill("142", pal.Muted, s.Palette.TextMuted)
			})
			ui.Row().Style(s.Gap(6), s.Wrap(true)).Children(func() {
				for i, mgr := range tourManagerPills {
					bg, fg, brd := pal.Subtle, s.Palette.TextMuted, pal.Line
					if i == 0 {
						bg, fg, brd = pal.AccentSoft, pal.AccentInk, Accent.Alpha(0.35)
					}
					ui.Box().Key("tmgr-"+mgr).Style(s.Padding(4, 10), s.Radius(7), s.Background(bg), s.BorderWidth(1), s.BorderColor(brd)).Children(func() {
						ui.Text(mgr).Style(s.FontSize(11), s.FontWeight(600), s.TextColor(fg), s.SingleLine(true))
					})
				}
			})
			for i, pk := range []struct {
				name, meta string
				upd        bool
			}{
				{"ripgrep", "14.1.1 → 14.1.2", true},
				{"postgresql@16", "16.6 · service", false},
				{"gh", "2.65.0 → 2.67.0", true},
				{"neovim", "0.11.0", false},
			} {
				ui.Row().Key("tpk-"+strconv.Itoa(i)).Style(s.Padding(9, 12), s.Radius(10), s.Background(pal.Subtle), s.BorderWidth(1), s.BorderColor(pal.Line), s.Align(s.Center), s.Gap(8)).Children(func() {
					ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
						ui.Text(pk.name).Style(s.Font(FontMono), s.FontSize(12.5), s.FontWeight(700), s.SingleLine(true))
						metaColor := s.Palette.TextMuted
						if pk.upd {
							metaColor = pal.AccentInk
						}
						ui.Text(pk.meta).Style(s.Font(FontMono), s.FontSize(10.5), s.TextColor(metaColor), s.SingleLine(true))
					})
					if pk.upd {
						tourPill(locales.TourPkgUpdate(), Accent, s.RGB(0xFF, 0xFF, 0xFF))
					} else {
						tourPill(locales.TourPkgUpToDate(), pal.SuccessSoft, pal.SuccessText)
					}
				})
			}
			ui.Box().Style(s.Grow(1))
			ui.Column().Style(s.Width(s.Fill), s.Padding(10, 12), s.Radius(10), s.Background(pal.SuccessSoft), s.BorderWidth(1), s.BorderColor(s.Palette.Success.Alpha(0.3)), s.Gap(2)).Children(func() {
				ui.Text(tourPrimaryMgrDoc).Style(s.Font(FontMono), s.FontSize(11.5), s.FontWeight(700), s.TextColor(pal.SuccessText), s.SingleLine(true))
				ui.Text(locales.TourPkgHealth()).Style(s.FontSize(11.5), s.TextColor(pal.SuccessText))
			})
		})

		// Right: Safe Disk Cleanup.
		tourIsland("tour-card-cleanup", false, func() {
			ui.Row().Style(s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(8)).Children(func() {
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
					ui.Text(locales.TourCleanTitle()).Style(s.FontSize(15.5), s.FontWeight(700), s.SingleLine(true))
					ui.Text(locales.TourCleanSub()).Style(s.FontSize(11.5), s.TextColor(pal.TextFaint), s.SingleLine(true))
				})
				tourPill("Plan + diff", pal.AccentSoft, pal.AccentInk)
			})
			ui.Column().Style(s.Width(s.Fill), s.Padding(14), s.Radius(12), s.Background(pal.Subtle), s.BorderWidth(1), s.BorderColor(pal.Line), s.Gap(10)).Children(func() {
				ui.Row().Style(s.Align(s.Baseline), s.Gap(12)).Children(func() {
					ui.Text("18.4 GB").Style(s.Font(FontMono), s.FontSize(28), s.FontWeight(800), s.TextColor(Accent), s.SingleLine(true))
					ui.Text(locales.TourCleanHero()).Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted), s.Shrink(1))
				})
				ui.Row().Style(s.Width(s.Fill), s.Height(9), s.Gap(4)).Children(func() {
					ui.Box().Style(s.Grow(42), s.Height(9), s.Radius(3), s.Background(Accent))
					ui.Box().Style(s.Grow(33), s.Height(9), s.Radius(3), s.Background(s.Palette.Warning))
					ui.Box().Style(s.Grow(25), s.Height(9), s.Radius(3), s.Background(pal.Info))
				})
			})
			for i, cat := range []struct {
				title, sub, size string
				dot              s.Color
			}{
				{locales.TourCleanCat1(), "node_modules, target, .next, .venv", "7.8 GB", Accent},
				{locales.TourCleanCat2(), "DerivedData, npm, uv, JetBrains, Cursor", "6.1 GB", s.Palette.Warning},
				{locales.TourCleanCat3(), "Buildx cache, dangling images", "4.5 GB", pal.Info},
			} {
				ui.Row().Key("tcl-"+strconv.Itoa(i)).Style(s.Padding(10, 12), s.Radius(10), s.Background(pal.Subtle), s.BorderWidth(1), s.BorderColor(pal.Line), s.Align(s.Center), s.Gap(10)).Children(func() {
					ui.Box().Style(s.Width(18), s.Height(18), s.Radius(5), s.Background(cat.dot), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true)).Children(func() {
						ui.Icon(Icon("check")).Style(s.Width(11), s.Height(11), s.TextColor(s.RGB(0xFF, 0xFF, 0xFF)))
					})
					ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
						ui.Text(cat.title).Style(s.FontSize(12.5), s.FontWeight(600), s.SingleLine(true))
						ui.Text(cat.sub).Style(s.FontSize(10.5), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
					})
					ui.Text(cat.size).Style(s.Font(FontMono), s.FontSize(12.5), s.FontWeight(700), s.NoShrink(true))
				})
			}
			ui.Box().Style(s.Grow(1))
			ui.Box().Style(s.Width(s.Fill), s.Padding(10, 12), s.Radius(10), s.Background(pal.Subtle), s.BorderWidth(1), s.BorderColor(pal.Divider)).Children(func() {
				ui.Text(locales.TourCleanSafe()).Style(s.FontSize(11.5), s.LineHeight(1.4), s.TextColor(s.Palette.TextMuted))
			})
		})
	})
}

// Step 5: Hearth MCP 2.0 (Agents -> Gateway -> Human-in-the-loop Proposal).
func (a *App) tourMCPStage(compact bool) {
	gap := float32(16)
	if compact {
		gap = 12
	}

	ui.Row().Key("tour-mcp").Style(s.Width(s.Fill), s.MaxWidth(1160), s.Gap(gap), s.Align(s.Stretch)).Children(func() {
		// Column 1: Connected AI Agents.
		ui.Column().Key("tour-mcp-agents").Style(
			s.Grow(24), s.Basis(0), s.MinWidth(0), s.Padding(18), s.Radius(14),
			s.Background(s.Palette.Background),
			s.BorderWidth(1), s.BorderColor(pal.Divider),
			s.Shadow(s.BoxShadow{X: 0, Y: 6, Blur: 20, Spread: 0, Color: pal.Shadow}),
			s.Gap(10),
		).Children(func() {
			ui.Column().Style(s.Gap(2)).Children(func() {
				ui.Text(locales.TourMcpAgents()).Style(s.FontSize(14.5), s.FontWeight(700), s.SingleLine(true))
				ui.Text("127.0.0.1 · stdio").Style(s.Font(FontMono), s.FontSize(10.5), s.TextColor(pal.TextFaint), s.SingleLine(true))
			})
			for i, ag := range []struct{ name, brand string }{
				{"Claude Code", "brand/claude"},
				{"Cursor", "brand/cursor"},
				{"Codex", "brand/openai"},
				{"Gemini CLI", "brand/googlegemini"},
			} {
				ui.Row().Key("mag-"+strconv.Itoa(i)).Style(s.Padding(8, 10), s.Radius(10), s.Background(pal.Subtle), s.BorderWidth(1), s.BorderColor(pal.Line), s.Align(s.Center), s.Gap(8)).Children(func() {
					tourLogoTile(ag.brand, 30)
					ui.Text(ag.name).Style(s.FontSize(12.5), s.FontWeight(600), s.Grow(1), s.MinWidth(0), s.SingleLine(true))
					ui.Box().Style(s.Width(7), s.Height(7), s.Radius(4), s.Background(s.Palette.Success), s.NoShrink(true))
				})
			}
			ui.Box().Style(s.Grow(1))
			ui.Column().Style(s.Width(s.Fill), s.Padding(10, 12), s.Radius(10), s.Background(tourDarkBoxBg), s.BorderWidth(1), s.BorderColor(tourDarkBoxBorder), s.Gap(3)).Children(func() {
				ui.Text("$ hearth mcp").Style(s.Font(FontMono), s.FontSize(11.5), s.FontWeight(600), s.TextColor(s.RGB(0xFF, 0x8A, 0x62)), s.SingleLine(true))
				ui.Text("15 tools · 2 resources · 0 cloud").Style(s.Font(FontMono), s.FontSize(9.5), s.TextColor(s.RGB(0xA8, 0xA2, 0x99)), s.SingleLine(true))
			})
		})

		// Column 2: Hearth MCP Gateway (6 capability toggles).
		ui.Column().Key("tour-mcp-gateway").Style(
			s.Grow(42), s.Basis(0), s.MinWidth(0), s.Padding(18), s.Radius(14),
			s.Background(s.Palette.Background),
			s.BorderWidth(1.5), s.BorderColor(Accent.Alpha(0.45)),
			s.Shadow(s.BoxShadow{X: 0, Y: 8, Blur: 24, Spread: -2, Color: Accent.Alpha(0.12)}),
			s.Gap(8),
		).Children(func() {
			ui.Row().Style(s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(8)).Children(func() {
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
					ui.Text(locales.TourMcpGateway()).Style(s.FontSize(15), s.FontWeight(700), s.SingleLine(true))
					ui.Text(locales.TourMcpGatewaySub()).Style(s.FontSize(11), s.TextColor(pal.TextFaint), s.SingleLine(true))
				})
				tourStaticSwitch(s.Palette.Success)
			})
			for i, capItem := range []struct {
				name   string
				accent bool
			}{
				{locales.TourMcpCap1(), false},
				{locales.TourMcpCap2(), false},
				{locales.TourMcpCap3(), false},
				{locales.TourMcpCap4(), false},
				{locales.TourMcpCap5(), false},
				{locales.TourMcpCap6(), true},
			} {
				bg, brd, sw := pal.Subtle, pal.Line, s.Palette.Success
				if capItem.accent {
					bg, brd, sw = pal.AccentSoft.Alpha(0.55), Accent.Alpha(0.35), Accent
				}
				ui.Row().Key("mcap-"+strconv.Itoa(i)).Style(s.Padding(9, 12), s.Radius(9), s.Background(bg), s.BorderWidth(1), s.BorderColor(brd), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(8)).Children(func() {
					ui.Text(capItem.name).Style(s.FontSize(12), s.FontWeight(600), s.Grow(1), s.MinWidth(0), s.SingleLine(true))
					tourStaticSwitch(sw)
				})
			}
		})

		// Column 3: Human-in-the-loop Proposal & SQL draft.
		ui.Column().Key("tour-mcp-proposal").Style(
			s.Grow(34), s.Basis(0), s.MinWidth(0), s.Padding(18), s.Radius(14),
			s.Background(s.Palette.Background),
			s.BorderWidth(1), s.BorderColor(pal.Divider),
			s.Shadow(s.BoxShadow{X: 0, Y: 6, Blur: 20, Spread: 0, Color: pal.Shadow}),
			s.Gap(10),
		).Children(func() {
			ui.Row().Children(func() {
				tourPill(locales.TourMcpPropBadge(), pal.AccentSoft, pal.AccentInk)
			})
			ui.Text(locales.TourMcpPropTitle()).Style(s.FontSize(15), s.FontWeight(700), s.SingleLine(true))
			ui.Text(locales.TourMcpPropDesc()).Style(s.FontSize(12), s.LineHeight(1.4), s.TextColor(s.Palette.TextMuted))
			ui.Column().Style(s.Width(s.Fill), s.Padding(10), s.Radius(10), s.Background(tourDarkBoxBg), s.BorderWidth(1), s.BorderColor(tourDarkBoxBorder), s.Gap(3)).Children(func() {
				ui.Text("propose_docker_action").Style(s.Font(FontMono), s.FontSize(9.5), s.FontWeight(600), s.TextColor(s.RGB(0x7D, 0x77, 0x6E)), s.SingleLine(true))
				ui.Text("docker compose -p hearth-api\n  restart api-server").Style(s.Font(FontMono), s.FontSize(10.5), s.LineHeight(1.4), s.TextColor(s.RGB(0xF2, 0xEF, 0xEA)))
			})
			ui.Box().Style(s.Width(s.Fill), s.Padding(7, 12), s.Radius(8), s.Background(Accent), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				ui.Text(locales.TourMcpPropApprove()).Style(s.FontSize(12), s.FontWeight(600), s.TextColor(s.RGB(0xFF, 0xFF, 0xFF)), s.SingleLine(true))
			})
			ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(pal.Line))
			ui.Column().Style(s.Width(s.Fill), s.Padding(10, 12), s.Radius(10), s.Background(pal.Subtle), s.BorderWidth(1), s.BorderColor(pal.Line), s.Gap(4)).Children(func() {
				ui.Text("SQL · propose_db_query").Style(s.Font(FontMono), s.FontSize(10), s.FontWeight(700), s.TextColor(pal.Info), s.SingleLine(true))
				ui.Text("SELECT id, email, status\nFROM orders WHERE status = 'failed';").Style(s.Font(FontMono), s.FontSize(10), s.LineHeight(1.4))
				ui.Text(locales.TourMcpSqlHint()).Style(s.FontSize(11), s.LineHeight(1.35), s.TextColor(s.Palette.TextMuted))
			})
		})
	})
}

// Step 6: Live Summary & Quick Setup.
func (a *App) tourReadyStage(compact bool) {
	gap := float32(20)
	if compact {
		gap = 14
	}

	ui.Row().Key("tour-ready").Style(s.Width(s.Fill), s.MaxWidth(1160), s.Gap(gap), s.Align(s.Stretch)).Children(func() {
		// Left Island: Live scan results (clickable cards jump directly into each section).
		ui.Column().Key("tour-ready-found").Style(
			s.Grow(55), s.Basis(0), s.MinWidth(0), s.Padding(18), s.Radius(14),
			s.Background(s.Palette.Background),
			s.BorderWidth(1), s.BorderColor(pal.Divider),
			s.Shadow(s.BoxShadow{X: 0, Y: 6, Blur: 20, Spread: 0, Color: pal.Shadow}),
			s.Gap(12),
		).Children(func() {
			ui.Column().Style(s.Gap(2)).Children(func() {
				ui.Text(locales.TourFoundTitle()).Style(s.FontSize(15.5), s.FontWeight(700), s.SingleLine(true))
				ui.Text(locales.TourFoundSub()).Style(s.FontSize(11.5), s.TextColor(pal.TextFaint), s.SingleLine(true))
			})

			ui.Dynamic(func() {
				a.readSnap()
				a.readGeneral()
				cards := a.tourFoundCards()
				for rowIdx := 0; rowIdx < len(cards); rowIdx += 2 {
					ui.Row().Key("tfrow-"+strconv.Itoa(rowIdx)).Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Stretch)).Children(func() {
						for j := rowIdx; j < min(rowIdx+2, len(cards)); j++ {
							card := cards[j]
							bg, brd, titleCol := pal.Subtle, pal.Line, s.Palette.Text
							if card.accent {
								bg, brd, titleCol = pal.AccentSoft.Alpha(0.55), Accent.Alpha(0.35), pal.AccentInk
							}
							btn := ui.ButtonBase().Key("tfcard-"+strconv.Itoa(j)).Label(card.title).
								Style(
									s.Grow(1), s.Basis(0), s.MinWidth(0), s.Padding(12, 14), s.Radius(11),
									s.Background(bg), s.BorderWidth(1), s.BorderColor(brd),
									s.Hover(s.BorderColor(Accent.Alpha(0.55))),
									colorFade,
								).
								OnClick(func() { a.finishWelcomeTo(card.path) })
							btn.Children(func() {
								ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
									ui.Row().Style(s.Align(s.Center), s.Gap(7)).Children(func() {
										ui.Box().Style(s.Width(7), s.Height(7), s.Radius(4), s.Background(card.dot), s.NoShrink(true))
										ui.Text(card.title).Style(s.FontSize(13.5), s.FontWeight(700), s.TextColor(titleCol), s.SingleLine(true), s.Shrink(1))
									})
									ui.Text(card.sub).Style(s.FontSize(11.5), s.LineHeight(1.4), s.TextColor(s.Palette.TextMuted))
								})
							})
						}
					})
				}
			})
		})

		// Right Island: Live Quick Setup controls + Cmd+K tip.
		ui.Column().Key("tour-ready-setup").Style(
			s.Grow(45), s.Basis(0), s.MinWidth(0), s.Padding(18), s.Radius(14),
			s.Background(s.Palette.Background),
			s.BorderWidth(1), s.BorderColor(pal.Divider),
			s.Shadow(s.BoxShadow{X: 0, Y: 6, Blur: 20, Spread: 0, Color: pal.Shadow}),
			s.Gap(12),
		).Children(func() {
			ui.Column().Style(s.Gap(2)).Children(func() {
				ui.Text(locales.TourQuickTitle()).Style(s.FontSize(15.5), s.FontWeight(700), s.SingleLine(true))
				ui.Text(locales.TourQuickSub()).Style(s.FontSize(11.5), s.TextColor(pal.TextFaint), s.SingleLine(true))
			})

			// Live Theme segmented control.
			ui.Column().Key("tour-quick-theme").Style(s.Width(s.Fill), s.Padding(12, 14), s.Radius(11), s.Background(pal.Subtle), s.BorderWidth(1), s.BorderColor(pal.Line), s.Gap(8)).Children(func() {
				ui.Text(locales.SettingsTheme()).Style(s.FontSize(13), s.FontWeight(600), s.SingleLine(true))
				themeIdxSig := boundSignal(func() int {
					a.readGeneral()
					switch a.ThemeMode {
					case "light":
						return 0
					case "dark":
						return 1
					default:
						return 2
					}
				}, func(idx int) {
					switch idx {
					case 0:
						a.ThemeMode = "light"
					case 1:
						a.ThemeMode = "dark"
					default:
						a.ThemeMode = "system"
					}
					initSig(&a.themeModeSig, a.ThemeMode).Set(a.ThemeMode)
					a.savePreferences()
					a.Notify()
				})
				opts := []string{locales.SettingsLight(), locales.SettingsDark(), locales.SettingsSystem()}
				seg := ui.SegmentedBase(themeIdxSig)
				seg.Group.Style(s.Width(s.Fill), s.Padding(3), s.Radius(8), s.Background(colorSegmentTrack), s.Gap(3)).Children(func() {
					for i, lbl := range opts {
						idx := i
						active := func() bool { return themeIdxSig.Get() == idx }
						seg.Segment().Key("tth-"+strconv.Itoa(idx)).Label(lbl).Style(
							s.Grow(1), s.Basis(0), s.Height(26), s.Radius(6),
							s.Align(s.Center), s.Justify(s.Center),
							s.TextColor(s.Palette.TextMuted),
							s.Hover(s.TextColor(s.Palette.Text)),
							s.When(active, tourThemePillStyle, s.TextColor(s.Palette.Text)),
							colorFade,
						).Children(func() {
							ui.Text(lbl).Style(s.FontSize(12), s.FontWeight(500), s.SingleLine(true))
						})
					}
				})
			})

			// Live Menu Bar / System Tray toggle.
			ui.Row().Key("tour-quick-tray").Style(s.Width(s.Fill), s.Padding(12, 14), s.Radius(11), s.Background(pal.Subtle), s.BorderWidth(1), s.BorderColor(pal.Line), s.Align(s.Center), s.Gap(12)).Children(func() {
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
					ui.Text(tourTrayTitle()).Style(s.FontSize(13), s.FontWeight(600), s.SingleLine(true))
					ui.Text(locales.TourQuickTraySub()).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				})
				traySig := boundSignal(
					func() bool { a.readGeneral(); return a.TrayEnabled },
					func(v bool) {
						a.TrayEnabled = v
						if !a.TrayEnabled {
							a.ShowInDock = true
						}
						a.savePreferences()
						a.Notify()
					},
				)
				toggle("tour-tray-switch", traySig).Label(tourTrayTitle()).Tooltip(tourTrayTitle())
			})

			// Live Hearth MCP 2.0 toggle.
			ui.Row().Key("tour-quick-mcp").Style(s.Width(s.Fill), s.Padding(12, 14), s.Radius(11), s.Background(pal.Subtle), s.BorderWidth(1), s.BorderColor(pal.Line), s.Align(s.Center), s.Gap(12)).Children(func() {
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
					ui.Text(locales.TourQuickMcp()).Style(s.FontSize(13), s.FontWeight(600), s.SingleLine(true))
					ui.Text(locales.TourQuickMcpSub()).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				})
				mcpSig := boundSignal(
					func() bool { a.readGeneral(); a.readAI(); return a.HearthMCP.IsEnabled() },
					func(v bool) {
						a.HearthMCP.SetEnabled(v)
						if a.OnSettings != nil {
							a.OnSettings()
						}
						a.Notify()
						a.NotifyAI()
					},
				)
				mcpLbl := func() string {
					if mcpSig.Get() {
						return locales.McpEnabledLabel()
					}
					return locales.McpDisabledLabel()
				}
				toggle("tour-mcp-switch", mcpSig).Label(mcpLbl).Tooltip(locales.TourQuickMcp())
			})

			ui.Box().Style(s.Grow(1))

			// Command Palette power tip.
			ui.Row().Key("tour-quick-cmdk").Style(s.Width(s.Fill), s.Padding(12, 14), s.Radius(11), s.Background(tourDarkBoxBg), s.BorderWidth(1), s.BorderColor(tourDarkBoxBorder), s.Align(s.Center), s.Gap(12)).Children(func() {
				ui.Box().Style(s.Padding(8, 10), s.Radius(8), s.Background(s.RGB(0x2B, 0x28, 0x24)), s.BorderWidth(1), s.BorderColor(s.RGB(0x45, 0x41, 0x3B)), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true)).Children(func() {
					ui.Text(tourCmdKShortcut).Style(s.Font(FontMono), s.FontSize(12.5), s.FontWeight(700), s.TextColor(s.RGB(0xFF, 0x8A, 0x62)), s.SingleLine(true))
				})
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
					ui.Text(locales.TourCmdKTitle()).Style(s.FontSize(12.5), s.FontWeight(600), s.TextColor(s.RGB(0xF2, 0xEF, 0xEA)), s.SingleLine(true))
					ui.Text(locales.TourCmdKSub()).Style(s.FontSize(11), s.LineHeight(1.35), s.TextColor(s.RGB(0xA8, 0xA2, 0x99)))
				})
			})
		})
	})
}

type tourFoundCard struct {
	title, sub, path string
	dot              s.Color
	accent           bool
}

func (a *App) tourFoundCards() []tourFoundCard {
	if a.Snapshot == nil {
		return []tourFoundCard{
			{locales.SectionTools(), locales.TourScanRunning(), "", Accent, false},
			{locales.ProjectsTitle(), locales.TourScanRunning(), projectsPage.path, pal.Info, false},
			{"Docker & Kubernetes", locales.TourScanRunning(), dockerPage, s.Palette.Success, false},
			{locales.DatabasesTitle(), locales.TourScanRunning(), databasesPage, pal.Info, false},
			{locales.AiAgentsTitle(), locales.TourScanRunning(), "/ai/agents", Accent, false},
			{locales.CleanupTitle(), locales.TourScanRunning(), cleanupPage, pal.TextFaint, false},
		}
	}

	// 1. Installed tools.
	var toolNames []string
	toolCount := 0
	for _, ts := range a.Snapshot.Tools {
		if len(listed(ts.Installations)) > 0 {
			toolCount++
			if len(toolNames) < 4 {
				toolNames = append(toolNames, toolDisplayName(ts.Tool))
			}
		}
	}
	toolSub := "-"
	if len(toolNames) > 0 {
		toolSub = strings.Join(toolNames, ", ")
	}

	// 2. Projects.
	var projNames []string
	for _, p := range a.Projects {
		if len(projNames) < 3 {
			projNames = append(projNames, filepath.Base(p.Dir))
		}
	}
	projSub := "-"
	if len(projNames) > 0 {
		projSub = strings.Join(projNames, ", ")
	}

	// 3. Docker & Kubernetes.
	dkParts := []string{}
	if st, ok := a.Snapshot.Tool("docker"); ok && st.Docker != nil && len(st.Docker.Contexts) > 0 {
		dkParts = append(dkParts, "Docker ("+strconv.Itoa(st.Docker.Running)+"/"+strconv.Itoa(st.Docker.Containers)+")")
	}
	if cli := a.cliState(); len(cli.KubeContexts) > 0 {
		dkParts = append(dkParts, "K8s ("+strconv.Itoa(len(cli.KubeContexts))+")")
	}
	dkSub := "-"
	if len(dkParts) > 0 {
		dkSub = strings.Join(dkParts, " · ")
	}

	// 4. Databases.
	dbCount := len(a.DatabaseProfiles)
	if st, ok := a.Snapshot.Tool("databases"); ok && st.Databases != nil {
		dbCount += len(st.Databases.Servers)
	}
	dbSub := "-"
	if dbCount > 0 {
		dbSub = strconv.Itoa(dbCount) + " · PostgreSQL / MySQL / Redis / SQLite"
	}

	// 5. AI agents.
	var agentNames []string
	agentCount := 0
	for _, ag := range a.Snapshot.Agents {
		if ag.Found() {
			agentCount++
			if len(agentNames) < 3 {
				agentNames = append(agentNames, agentTitle(ag.ID))
			}
		}
	}
	agentSub := "-"
	if len(agentNames) > 0 {
		agentSub = strings.Join(agentNames, ", ")
	}

	// 6. Cleanup reclaimable.
	cleanTitle := locales.CleanupTitle()
	cleanSub := locales.CleanupCounting()
	cleanAccent := false
	if a.Sizes != nil {
		cands := a.candidates()
		if freeable(cands) > 0 {
			cleanTitle = locales.TourFoundCleanup(cleanupAmount(cands))
			cleanSub = locales.StatFreeCaption()
			cleanAccent = true
		} else {
			cleanSub = locales.StatFreeCaption()
		}
	}

	return []tourFoundCard{
		{locales.TourFoundTools(toolCount), toolSub, "", s.Palette.Success, false},
		{locales.TourFoundProjects(len(a.Projects)), projSub, projectsPage.path, pal.Info, false},
		{"Docker & Kubernetes", dkSub, dockerPage, s.Palette.Success, false},
		{locales.DatabasesTitle(), dbSub, databasesPage, pal.Info, false},
		{locales.TourFoundAgents(agentCount), agentSub, "/ai/agents", Accent, false},
		{cleanTitle, cleanSub, cleanupPage, Accent, cleanAccent},
	}
}

func toolDisplayName(id string) string {
	switch id {
	case "node":
		return "Node.js"
	case "go":
		return "Go"
	case "python":
		return "Python"
	case "rust":
		return "Rust"
	case "php":
		return "PHP"
	case "java":
		return "Java"
	case "ruby":
		return "Ruby"
	case "dotnet":
		return ".NET"
	case "bun":
		return "Bun"
	case "cpp":
		return "C/C++"
	default:
		return id
	}
}
