package ui

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/chart"

	"github.com/Blinks44/hearth/locales"
)

func (a *App) tourStage(c *ui.Context, step int, compact bool) {
	switch step {
	case 2:
		a.tourInfraStage(c, compact)
	case 3:
		a.tourMonitorStage(c, compact)
	case 4:
		a.tourMaintStage(c, compact)
	case 5:
		a.tourMCPStage(c, compact)
	default:
		a.tourReadyStage(c, compact)
	}
}

func tourPill(c *ui.Context, text string, bg, fg ui.Color) {
	ui.Box(c).Padding(4, 10).Radius(11).Background(bg).Shrink(0).Children(func() {
		ui.Text(c, text).FontSize(10.5).FontWeight(700).TextColor(fg).SingleLine()
	})
}

func tourLogoTile(c *ui.Context, key string, size float32) {
	t := c.Theme()
	pal := Colors(t)
	ui.Box(c).Size(size, size).Radius(8).Background(pal.Subtle).BorderWidth(1).BorderColor(pal.Divider).Center().Shrink(0).Children(func() {
		iconOrLogo(c, key, size*0.58, t.Text)
	})
}

func tourIsland(c *ui.Context, key string, accentBorder bool, body func()) {
	t := c.Theme()
	pal := Colors(t)
	border := pal.Divider
	if accentBorder {
		border = Accent.Alpha(0.45)
	}
	ui.Column(c.Key(key)).Grow(1).Basis(0).MinWidth(0).Padding(18).Radius(14).
		Background(t.Background).BorderWidth(1).BorderColor(border).
		Shadow(0, 6, 20, 0, pal.Shadow).Gap(12).Children(body)
}

func tourStaticSwitch(c *ui.Context, color ui.Color) {
	ui.Box(c).Size(32, 18).Radius(9).Background(color).Shrink(0).Children(func() {
		ui.Box(c).Absolute().Left(16).Top(2).Size(14, 14).Radius(7).Background(ui.RGB(0xFF, 0xFF, 0xFF))
	})
}

// Step 2: Infrastructure (Docker · Kubernetes · Databases).
func (a *App) tourInfraStage(c *ui.Context, compact bool) {
	t := c.Theme()
	pal := Colors(t)
	gap := float32(18)
	if compact {
		gap = 12
	}
	darkTermBg := ui.RGB(0x1E, 0x1C, 0x19)
	darkTermBorder := ui.RGB(0x34, 0x31, 0x2C)
	if t.Dark {
		darkTermBg = ui.RGB(0x14, 0x12, 0x10)
	}

	ui.Row(c.Key("tour-infra")).FillWidth().MaxWidth(1160).Gap(gap).AlignItems(ui.Stretch).Children(func() {
		// Card 1: Docker & Containers.
		tourIsland(c, "tour-card-docker", false, func() {
			ui.Row(c).AlignItems(ui.Center).Gap(10).Children(func() {
				tourLogoTile(c, "brand/docker", 34)
				ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
					ui.Text(c, locales.TourDockerTitle()).FontSize(14.5).FontWeight(700).SingleLine()
					ui.Text(c, "Colima · Compose · WSL2").FontSize(11).TextColor(pal.TextFaint).SingleLine()
				})
				tourPill(c, "running", pal.SuccessSoft, pal.SuccessText)
			})
			ui.Row(c).Padding(7, 10).Radius(8).Background(pal.Subtle).BorderWidth(1).BorderColor(pal.Line).
				AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
				ui.Text(c, "hearth-api · compose").Font(FontMono).FontSize(11).FontWeight(600).SingleLine().Shrink(1)
				ui.Text(c, "3/3").Font(FontMono).FontSize(11).FontWeight(600).TextColor(pal.SuccessText).Shrink(0)
			})
			for i, ct := range []struct{ name, img, port, mem string }{
				{"api-server", "golang:1.27", ":8080", "116 MB"},
				{"postgres-16", "postgres:16-alpine", ":5432", "42 MB"},
				{"redis-cache", "redis:7.4-alpine", ":6379", "18 MB"},
			} {
				ui.Row(c.Key("dk-"+strconv.Itoa(i))).Padding(7, 10).Radius(9).Background(t.Background).
					BorderWidth(1).BorderColor(pal.Line).AlignItems(ui.Center).Gap(8).Children(func() {
					ui.Box(c).Size(7, 7).Radius(4).Background(t.Success).Shrink(0)
					ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
						ui.Text(c, ct.name).FontSize(12).FontWeight(600).SingleLine()
						ui.Text(c, ct.img).Font(FontMono).FontSize(10).TextColor(pal.TextFaint).SingleLine()
					})
					ui.Text(c, ct.port).Font(FontMono).FontSize(10.5).TextColor(pal.Info).Shrink(0)
					ui.Text(c, ct.mem).Font(FontMono).FontSize(10.5).TextColor(t.TextMuted).Shrink(0)
				})
			}
			ui.Column(c).Padding(10).Radius(10).Background(darkTermBg).BorderWidth(1).BorderColor(darkTermBorder).Gap(4).Children(func() {
				ui.Text(c, "LOGS · api-server · exec /bin/sh").Font(FontMono).FontSize(9.5).FontWeight(600).TextColor(ui.RGB(0x7D, 0x77, 0x6E)).SingleLine()
				ui.Text(c, "11:14:02 INFO listening :8080\n11:14:03 OK   postgres pool ready\n11:14:05 GET  /v1/health 200 1.2ms").
					Font(FontMono).FontSize(10).LineHeight(1.45).TextColor(ui.RGB(0xE5, 0xE2, 0xDC))
			})
			ui.Box(c).Grow(1)
			ui.Text(c, locales.TourDockerFoot()).FontSize(12).LineHeight(1.4).TextColor(t.TextMuted)
		})

		// Card 2: Kubernetes.
		tourIsland(c, "tour-card-kube", false, func() {
			ui.Row(c).AlignItems(ui.Center).Gap(10).Children(func() {
				tourLogoTile(c, "brand/kubernetes", 34)
				ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
					ui.Text(c, "Kubernetes").FontSize(14.5).FontWeight(700).SingleLine()
					ui.Text(c, "Pods · Helm · Port-forward").FontSize(11).TextColor(pal.TextFaint).SingleLine()
				})
				tourPill(c, "prod-eu", pal.InfoSoft, pal.InfoText)
			})
			ui.Row(c).Padding(7, 10).Radius(8).Background(pal.Subtle).BorderWidth(1).BorderColor(pal.Line).Children(func() {
				ui.Text(c, "ns: checkout · CPU 38% · RAM 61% · 12 pods").Font(FontMono).FontSize(10.5).TextColor(t.TextMuted).SingleLine().Shrink(1)
			})
			for i, pod := range []struct {
				name, state, meta string
				warn              bool
			}{
				{"checkout-api-7f8b", "Running", "2/2 · 14d", false},
				{"worker-queue-4a1c", "Running", "1/1 · 6d", false},
				{"mailer-cron-9d2e", "CrashLoop", "0/1 · 2m", true},
			} {
				rowBg, rowBorder := t.Background, pal.Line
				pillBg, pillFg := pal.SuccessSoft, pal.SuccessText
				if pod.warn {
					rowBg, rowBorder = pal.WarningSoft.Alpha(0.45), t.Warning.Alpha(0.45)
					pillBg, pillFg = pal.WarningSoft, pal.WarningText
				}
				ui.Row(c.Key("kp-"+strconv.Itoa(i))).Padding(9, 10).Radius(9).Background(rowBg).
					BorderWidth(1).BorderColor(rowBorder).AlignItems(ui.Center).Gap(6).Children(func() {
					ui.Text(c, pod.name).Font(FontMono).FontSize(11).FontWeight(600).Grow(1).MinWidth(0).SingleLine()
					tourPill(c, pod.state, pillBg, pillFg)
					ui.Text(c, pod.meta).Font(FontMono).FontSize(10).TextColor(t.TextMuted).Shrink(0)
				})
			}
			ui.Column(c).Padding(10).Radius(10).Background(pal.Subtle).BorderWidth(1).BorderColor(pal.Divider).Gap(5).Children(func() {
				ui.Text(c, "PORT-FORWARD & HELM").FontSize(9.5).FontWeight(700).TextColor(pal.TextFaint).SingleLine()
				ui.Text(c, "127.0.0.1:8080 → checkout-api:80").Font(FontMono).FontSize(11).FontWeight(600).TextColor(pal.SuccessText).SingleLine()
				ui.Text(c, "Helm: checkout-app · rev 14 · diff vs rev 13").FontSize(11).TextColor(t.TextMuted).SingleLine()
			})
			ui.Box(c).Grow(1)
			ui.Text(c, locales.TourKubeFoot(tourKubeShortcut)).FontSize(12).LineHeight(1.4).TextColor(t.TextMuted)
		})

		// Card 3: Databases.
		tourIsland(c, "tour-card-db", false, func() {
			ui.Row(c).AlignItems(ui.Center).Gap(10).Children(func() {
				tourLogoTile(c, "brand/postgresql", 34)
				ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
					ui.Text(c, locales.DatabasesTitle()).FontSize(14.5).FontWeight(700).SingleLine()
					ui.Text(c, "PG · MySQL · SQLite · Redis").FontSize(11).TextColor(pal.TextFaint).SingleLine()
				})
				tourPill(c, "1.4 ms", pal.Muted, t.TextMuted)
			})
			ui.Row(c).Gap(6).Children(func() {
				for i, tab := range []string{"users", "orders", "SQL", "Redis"} {
					bg, fg, brd := pal.Subtle, t.TextMuted, pal.Line
					if i == 0 {
						bg, fg, brd = pal.AccentSoft, pal.AccentInk, Accent.Alpha(0.35)
					}
					ui.Box(c.Key("dbt-"+tab)).Padding(4, 10).Radius(7).Background(bg).BorderWidth(1).BorderColor(brd).Children(func() {
						ui.Text(c, tab).Font(FontMono).FontSize(10.5).FontWeight(600).TextColor(fg).SingleLine()
					})
				}
			})
			ui.Column(c).Radius(10).Clip().Background(t.Background).BorderWidth(1).BorderColor(pal.Line).Children(func() {
				ui.Row(c).Padding(6, 10).Background(pal.Subtle).Gap(6).Children(func() {
					ui.Text(c, "id").Font(FontMono).FontSize(10).FontWeight(600).TextColor(pal.TextFaint).Width(36).Shrink(0)
					ui.Text(c, "email").Font(FontMono).FontSize(10).FontWeight(600).TextColor(pal.TextFaint).Grow(1).MinWidth(0)
					ui.Text(c, "plan").Font(FontMono).FontSize(10).FontWeight(600).TextColor(pal.TextFaint).Width(42).Shrink(0)
					ui.Text(c, "status").Font(FontMono).FontSize(10).FontWeight(600).TextColor(pal.TextFaint).Width(46).Shrink(0)
				})
				for i, r := range []struct {
					id, email, plan, st string
					edited              bool
				}{
					{"1042", "alex@dev.io", "pro", "active", false},
					{"1043", "mira@lab.co", "team", "active", false},
					{"1044", "dan@app.dev", "pro*", "trial", true},
				} {
					rowColor := t.Text
					stColor := pal.SuccessText
					if r.edited {
						rowColor = pal.AccentInk
						stColor = pal.TextFaint
					}
					ui.Row(c.Key("dbr-"+strconv.Itoa(i))).Padding(7, 10).BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).Gap(6).Children(func() {
						ui.Text(c, r.id).Font(FontMono).FontSize(10.5).TextColor(t.TextMuted).Width(36).Shrink(0)
						ui.Text(c, r.email).Font(FontMono).FontSize(10.5).TextColor(rowColor).Grow(1).MinWidth(0).SingleLine()
						ui.Text(c, r.plan).Font(FontMono).FontSize(10.5).TextColor(rowColor).Width(42).Shrink(0)
						ui.Text(c, r.st).Font(FontMono).FontSize(10.5).FontWeight(600).TextColor(stColor).Width(46).Shrink(0)
					})
				}
			})
			ui.Column(c).Padding(10).Radius(10).Background(pal.Subtle).BorderWidth(1).BorderColor(pal.Divider).Gap(4).Children(func() {
				ui.Text(c, locales.TourDbStaged()).FontSize(9.5).FontWeight(700).TextColor(pal.TextFaint).SingleLine()
				ui.Text(c, "BEGIN;\nUPDATE users SET plan = 'pro' WHERE id = 1044;\nCOMMIT;").
					Font(FontMono).FontSize(10).LineHeight(1.45).TextColor(t.TextMuted)
			})
			ui.Box(c).Grow(1)
			ui.Text(c, locales.TourDbFoot()).FontSize(12).LineHeight(1.4).TextColor(t.TextMuted)
		})
	})
}

// Step 3: Monitoring (AI Quotas · System Resources).
func (a *App) tourMonitorStage(c *ui.Context, compact bool) {
	t := c.Theme()
	pal := Colors(t)
	gap := float32(20)
	if compact {
		gap = 14
	}

	ui.Row(c.Key("tour-monitor")).FillWidth().MaxWidth(1160).Gap(gap).AlignItems(ui.Stretch).Children(func() {
		// Left: AI Quotas.
		tourIsland(c, "tour-card-quotas", false, func() {
			ui.Row(c).AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(8).Children(func() {
				ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
					ui.Text(c, locales.TourQuotasTitle()).FontSize(15.5).FontWeight(700).SingleLine()
					ui.Text(c, locales.TourQuotasSub()).FontSize(11.5).TextColor(pal.TextFaint).SingleLine()
				})
				tourPill(c, tourTrayTitle(), pal.AccentSoft, pal.AccentInk)
			})
			for i, q := range []struct {
				name, brand, meta, sub string
				pct, pace              float32
				color                  ui.Color
			}{
				{"Claude Code", "brand/claude", "5h · 2h 14m", "Weekly 41%", 0.64, 0.56, Accent},
				{"Codex", "brand/openai", "5h · 4h 05m", "Weekly 68%", 0.82, 0.65, t.Success},
				{"Cursor", "brand/cursor", "Monthly · $14.40 / $20", "28% left", 0.28, 0.44, t.Warning},
				{"Gemini CLI", "brand/googlegemini", "Daily · 11h", "Pro plan", 0.91, 0.78, t.Success},
			} {
				ui.Row(c.Key("tq-"+strconv.Itoa(i))).Padding(10, 12).Radius(10).Background(pal.Subtle).
					BorderWidth(1).BorderColor(pal.Line).AlignItems(ui.Center).Gap(10).Children(func() {
					tourLogoTile(c, q.brand, 34)
					ui.Column(c).Grow(1).MinWidth(0).Gap(5).Children(func() {
						ui.Row(c).AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(6).Children(func() {
							ui.Text(c, q.name).FontSize(13).FontWeight(700).SingleLine().Shrink(1)
							ui.Text(c, fmt.Sprintf("%d%%", int(q.pct*100))).Font(FontMono).FontSize(12.5).FontWeight(700).Shrink(0)
						})
						ui.Row(c).AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(6).Children(func() {
							ui.Text(c, q.meta).FontSize(10.5).TextColor(t.TextMuted).SingleLine().Shrink(1)
							ui.Text(c, q.sub).Font(FontMono).FontSize(10).TextColor(pal.TextFaint).SingleLine().Shrink(0)
						})
						ui.Box(c).FillWidth().Height(6).Radius(3).Background(pal.Muted).Children(func() {
							ui.Box(c).Absolute().Left(0).Top(0).Height(6).WidthPercent(q.pct * 100).Radius(3).Background(q.color)
							ui.Box(c).Absolute().LeftPercent(q.pace*100).Top(-1).Size(2, 8).Background(t.Text.Alpha(0.45))
						})
					})
				})
			}
			ui.Box(c).Grow(1)
			ui.Box(c).FillWidth().Padding(10, 12).Radius(10).Background(pal.AccentSoft).BorderWidth(1).BorderColor(Accent.Alpha(0.25)).Children(func() {
				ui.Text(c, locales.TourQuotasFoot()).FontSize(11.5).LineHeight(1.4).TextColor(pal.AccentInk)
			})
		})

		// Right: System Resources.
		tourIsland(c, "tour-card-resources", false, func() {
			ui.Row(c).AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(8).Children(func() {
				ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
					ui.Text(c, locales.TourResTitle()).FontSize(15.5).FontWeight(700).SingleLine()
					ui.Text(c, locales.TourResSub()).FontSize(11.5).TextColor(pal.TextFaint).SingleLine()
				})
				tourPill(c, "Live · 2s", pal.SuccessSoft, pal.SuccessText)
			})
			ui.Row(c).Gap(10).Children(func() {
				for i, k := range []struct {
					lbl, val, sub string
					dot           ui.Color
				}{
					{"CPU", "24%", "10P + 2E", Accent},
					{"RAM", "21.4 GB", "32 GB total", pal.Info},
					{"NET", "↓ 14.2 MB/s", "↑ 1.8 MB/s", t.Success},
				} {
					ui.Column(c.Key("tkpi-"+strconv.Itoa(i))).Grow(1).Basis(0).MinWidth(0).Padding(10, 12).Radius(10).
						Background(pal.Subtle).BorderWidth(1).BorderColor(pal.Line).Gap(3).Children(func() {
						ui.Row(c).AlignItems(ui.Center).Gap(6).Children(func() {
							ui.Box(c).Size(6, 6).Radius(3).Background(k.dot).Shrink(0)
							ui.Text(c, k.lbl).FontSize(10).FontWeight(700).TextColor(pal.TextFaint).SingleLine()
						})
						ui.Text(c, k.val).Font(FontMono).FontSize(14.5).FontWeight(700).SingleLine()
						ui.Text(c, k.sub).FontSize(10.5).TextColor(t.TextMuted).SingleLine()
					})
				}
			})
			// Smooth CPU sparkline via mygo/ui/chart.
			ui.Column(c).FillWidth().Padding(10, 12).Radius(10).Background(pal.Subtle).BorderWidth(1).BorderColor(pal.Line).Gap(6).Children(func() {
				ui.Row(c).AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
					ui.Text(c, locales.TourResCpuLabel()).FontSize(10).FontWeight(700).TextColor(pal.TextFaint).SingleLine()
					ui.Row(c).Gap(4).Children(func() {
						tourPill(c, "1m", t.Background, t.Text)
						tourPill(c, "1h", pal.Muted, t.TextMuted)
						tourPill(c, "12h", pal.Muted, t.TextMuted)
					})
				})
				ui.Box(c.Key("tour-cpu-chart")).FillWidth().Height(72).Draw(func(p *ui.Painter, r ui.Rect) {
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
			})
			// Dev-stack RAM bar.
			ui.Column(c).FillWidth().Gap(6).Children(func() {
				ui.Text(c, locales.TourResRamLabel()).FontSize(10).FontWeight(700).TextColor(pal.TextFaint).SingleLine()
				ui.Row(c).FillWidth().Height(9).Gap(3).Children(func() {
					ui.Box(c).Grow(29).Height(9).Radius(3).Background(pal.Info)
					ui.Box(c).Grow(22).Height(9).Radius(3).Background(Accent)
					ui.Box(c).Grow(10).Height(9).Radius(3).Background(t.Success)
					ui.Box(c).Grow(39).Height(9).Radius(3).Background(pal.ControlBorder)
				})
				ui.Row(c).Gap(12).Wrap().Children(func() {
					for i, seg := range []struct {
						lbl string
						col ui.Color
					}{
						{"Docker 6.2 GB", pal.Info},
						{"IDE 4.8 GB", Accent},
						{"Node/Go 1.9 GB", t.Success},
					} {
						ui.Row(c.Key("rseg-" + strconv.Itoa(i))).AlignItems(ui.Center).Gap(5).Children(func() {
							ui.Box(c).Size(6, 6).Radius(3).Background(seg.col).Shrink(0)
							ui.Text(c, seg.lbl).FontSize(10.5).TextColor(t.TextMuted).SingleLine()
						})
					}
				})
			})
			for i, pr := range []struct{ name, meta, cpu, mem string }{
				{"com.docker.backend", "Docker · 142 threads", "8.4%", "6.2 GB"},
				{"WebStorm", "IDE · ~/dev/hearth", "4.1%", "4.8 GB"},
			} {
				ui.Row(c.Key("tpr-"+strconv.Itoa(i))).Padding(8, 12).Radius(9).Background(pal.Subtle).
					BorderWidth(1).BorderColor(pal.Line).AlignItems(ui.Center).Gap(8).Children(func() {
					ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
						ui.Text(c, pr.name).FontSize(12).FontWeight(600).SingleLine()
						ui.Text(c, pr.meta).Font(FontMono).FontSize(10).TextColor(pal.TextFaint).SingleLine()
					})
					ui.Text(c, pr.cpu).Font(FontMono).FontSize(11).TextColor(t.TextMuted).Shrink(0)
					ui.Text(c, pr.mem).Font(FontMono).FontSize(11).FontWeight(700).Shrink(0)
				})
			}
		})
	})
}

// Step 4: Maintenance (Package Managers GUI · Safe Disk Cleanup).
func (a *App) tourMaintStage(c *ui.Context, compact bool) {
	t := c.Theme()
	pal := Colors(t)
	gap := float32(20)
	if compact {
		gap = 14
	}

	ui.Row(c.Key("tour-maint")).FillWidth().MaxWidth(1160).Gap(gap).AlignItems(ui.Stretch).Children(func() {
		// Left: Package Managers GUI.
		tourIsland(c, "tour-card-packages", false, func() {
			ui.Row(c).AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(8).Children(func() {
				ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
					ui.Text(c, locales.TourPkgTitle()).FontSize(15.5).FontWeight(700).SingleLine()
					ui.Text(c, locales.TourPkgSub()).FontSize(11.5).TextColor(pal.TextFaint).SingleLine()
				})
				tourPill(c, "142", pal.Muted, t.TextMuted)
			})
			ui.Row(c).Gap(6).Wrap().Children(func() {
				for i, mgr := range tourManagerPills {
					bg, fg, brd := pal.Subtle, t.TextMuted, pal.Line
					if i == 0 {
						bg, fg, brd = pal.AccentSoft, pal.AccentInk, Accent.Alpha(0.35)
					}
					ui.Box(c.Key("tmgr-"+mgr)).Padding(4, 10).Radius(7).Background(bg).BorderWidth(1).BorderColor(brd).Children(func() {
						ui.Text(c, mgr).FontSize(11).FontWeight(600).TextColor(fg).SingleLine()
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
				ui.Row(c.Key("tpk-"+strconv.Itoa(i))).Padding(9, 12).Radius(10).Background(pal.Subtle).
					BorderWidth(1).BorderColor(pal.Line).AlignItems(ui.Center).Gap(8).Children(func() {
					ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
						ui.Text(c, pk.name).Font(FontMono).FontSize(12.5).FontWeight(700).SingleLine()
						metaColor := t.TextMuted
						if pk.upd {
							metaColor = pal.AccentInk
						}
						ui.Text(c, pk.meta).Font(FontMono).FontSize(10.5).TextColor(metaColor).SingleLine()
					})
					if pk.upd {
						tourPill(c, locales.TourPkgUpdate(), Accent, ui.RGB(0xFF, 0xFF, 0xFF))
					} else {
						tourPill(c, locales.TourPkgUpToDate(), pal.SuccessSoft, pal.SuccessText)
					}
				})
			}
			ui.Box(c).Grow(1)
			ui.Column(c).FillWidth().Padding(10, 12).Radius(10).Background(pal.SuccessSoft).BorderWidth(1).BorderColor(t.Success.Alpha(0.3)).Gap(2).Children(func() {
				ui.Text(c, tourPrimaryMgrDoc).Font(FontMono).FontSize(11.5).FontWeight(700).TextColor(pal.SuccessText).SingleLine()
				ui.Text(c, locales.TourPkgHealth()).FontSize(11.5).TextColor(pal.SuccessText)
			})
		})

		// Right: Safe Disk Cleanup.
		tourIsland(c, "tour-card-cleanup", false, func() {
			ui.Row(c).AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(8).Children(func() {
				ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
					ui.Text(c, locales.TourCleanTitle()).FontSize(15.5).FontWeight(700).SingleLine()
					ui.Text(c, locales.TourCleanSub()).FontSize(11.5).TextColor(pal.TextFaint).SingleLine()
				})
				tourPill(c, "Plan + diff", pal.AccentSoft, pal.AccentInk)
			})
			ui.Column(c).FillWidth().Padding(14).Radius(12).Background(pal.Subtle).BorderWidth(1).BorderColor(pal.Line).Gap(10).Children(func() {
				ui.Row(c).AlignItems(ui.Baseline).Gap(12).Children(func() {
					ui.Text(c, "18.4 GB").Font(FontMono).FontSize(28).FontWeight(800).TextColor(Accent).SingleLine()
					ui.Text(c, locales.TourCleanHero()).FontSize(12.5).TextColor(t.TextMuted).Shrink(1)
				})
				ui.Row(c).FillWidth().Height(9).Gap(4).Children(func() {
					ui.Box(c).Grow(42).Height(9).Radius(3).Background(Accent)
					ui.Box(c).Grow(33).Height(9).Radius(3).Background(t.Warning)
					ui.Box(c).Grow(25).Height(9).Radius(3).Background(pal.Info)
				})
			})
			for i, cat := range []struct {
				title, sub, size string
				dot              ui.Color
			}{
				{locales.TourCleanCat1(), "node_modules, target, .next, .venv", "7.8 GB", Accent},
				{locales.TourCleanCat2(), "DerivedData, npm, uv, JetBrains, Cursor", "6.1 GB", t.Warning},
				{locales.TourCleanCat3(), "Buildx cache, dangling images", "4.5 GB", pal.Info},
			} {
				ui.Row(c.Key("tcl-"+strconv.Itoa(i))).Padding(10, 12).Radius(10).Background(pal.Subtle).
					BorderWidth(1).BorderColor(pal.Line).AlignItems(ui.Center).Gap(10).Children(func() {
					ui.Box(c).Size(18, 18).Radius(5).Background(cat.dot).Center().Shrink(0).Children(func() {
						ui.Icon(c, Icon("check")).Size(11, 11).TextColor(ui.RGB(0xFF, 0xFF, 0xFF))
					})
					ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
						ui.Text(c, cat.title).FontSize(12.5).FontWeight(600).SingleLine()
						ui.Text(c, cat.sub).FontSize(10.5).TextColor(t.TextMuted).SingleLine()
					})
					ui.Text(c, cat.size).Font(FontMono).FontSize(12.5).FontWeight(700).Shrink(0)
				})
			}
			ui.Box(c).Grow(1)
			ui.Box(c).FillWidth().Padding(10, 12).Radius(10).Background(pal.Subtle).BorderWidth(1).BorderColor(pal.Divider).Children(func() {
				ui.Text(c, locales.TourCleanSafe()).FontSize(11.5).LineHeight(1.4).TextColor(t.TextMuted)
			})
		})
	})
}

// Step 5: Hearth MCP 2.0 (Agents -> Gateway -> Human-in-the-loop Proposal).
func (a *App) tourMCPStage(c *ui.Context, compact bool) {
	t := c.Theme()
	pal := Colors(t)
	gap := float32(16)
	if compact {
		gap = 12
	}
	darkBoxBg := ui.RGB(0x1E, 0x1C, 0x19)
	darkBoxBorder := ui.RGB(0x34, 0x31, 0x2C)
	if t.Dark {
		darkBoxBg = ui.RGB(0x14, 0x12, 0x10)
	}

	ui.Row(c.Key("tour-mcp")).FillWidth().MaxWidth(1160).Gap(gap).AlignItems(ui.Stretch).Children(func() {
		// Column 1: Connected AI Agents.
		ui.Column(c.Key("tour-mcp-agents")).Grow(24).Basis(0).MinWidth(0).Padding(18).Radius(14).
			Background(t.Background).BorderWidth(1).BorderColor(pal.Divider).Shadow(0, 6, 20, 0, pal.Shadow).Gap(10).Children(func() {
			ui.Column(c).Gap(2).Children(func() {
				ui.Text(c, locales.TourMcpAgents()).FontSize(14.5).FontWeight(700).SingleLine()
				ui.Text(c, "127.0.0.1 · stdio").Font(FontMono).FontSize(10.5).TextColor(pal.TextFaint).SingleLine()
			})
			for i, ag := range []struct{ name, brand string }{
				{"Claude Code", "brand/claude"},
				{"Cursor", "brand/cursor"},
				{"Codex", "brand/openai"},
				{"Gemini CLI", "brand/googlegemini"},
			} {
				ui.Row(c.Key("mag-"+strconv.Itoa(i))).Padding(8, 10).Radius(10).Background(pal.Subtle).
					BorderWidth(1).BorderColor(pal.Line).AlignItems(ui.Center).Gap(8).Children(func() {
					tourLogoTile(c, ag.brand, 30)
					ui.Text(c, ag.name).FontSize(12.5).FontWeight(600).Grow(1).MinWidth(0).SingleLine()
					ui.Box(c).Size(7, 7).Radius(4).Background(t.Success).Shrink(0)
				})
			}
			ui.Box(c).Grow(1)
			ui.Column(c).FillWidth().Padding(10, 12).Radius(10).Background(darkBoxBg).BorderWidth(1).BorderColor(darkBoxBorder).Gap(3).Children(func() {
				ui.Text(c, "$ hearth mcp").Font(FontMono).FontSize(11.5).FontWeight(600).TextColor(ui.RGB(0xFF, 0x8A, 0x62)).SingleLine()
				ui.Text(c, "15 tools · 2 resources · 0 cloud").Font(FontMono).FontSize(9.5).TextColor(ui.RGB(0xA8, 0xA2, 0x99)).SingleLine()
			})
		})

		// Column 2: Hearth MCP Gateway (6 capability toggles).
		ui.Column(c.Key("tour-mcp-gateway")).Grow(42).Basis(0).MinWidth(0).Padding(18).Radius(14).
			Background(t.Background).BorderWidth(1.5).BorderColor(Accent.Alpha(0.45)).Shadow(0, 8, 24, -2, Accent.Alpha(0.12)).Gap(8).Children(func() {
			ui.Row(c).AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(8).Children(func() {
				ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
					ui.Text(c, locales.TourMcpGateway()).FontSize(15).FontWeight(700).SingleLine()
					ui.Text(c, locales.TourMcpGatewaySub()).FontSize(11).TextColor(pal.TextFaint).SingleLine()
				})
				tourStaticSwitch(c, t.Success)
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
				bg, brd, sw := pal.Subtle, pal.Line, t.Success
				if capItem.accent {
					bg, brd, sw = pal.AccentSoft.Alpha(0.55), Accent.Alpha(0.35), Accent
				}
				ui.Row(c.Key("mcap-"+strconv.Itoa(i))).Padding(9, 12).Radius(9).Background(bg).
					BorderWidth(1).BorderColor(brd).AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(8).Children(func() {
					ui.Text(c, capItem.name).FontSize(12).FontWeight(600).Grow(1).MinWidth(0).SingleLine()
					tourStaticSwitch(c, sw)
				})
			}
		})

		// Column 3: Human-in-the-loop Proposal & SQL draft.
		ui.Column(c.Key("tour-mcp-proposal")).Grow(34).Basis(0).MinWidth(0).Padding(18).Radius(14).
			Background(t.Background).BorderWidth(1).BorderColor(pal.Divider).Shadow(0, 6, 20, 0, pal.Shadow).Gap(10).Children(func() {
			ui.Row(c).Children(func() {
				tourPill(c, locales.TourMcpPropBadge(), pal.AccentSoft, pal.AccentInk)
			})
			ui.Text(c, locales.TourMcpPropTitle()).FontSize(15).FontWeight(700).SingleLine()
			ui.Text(c, locales.TourMcpPropDesc()).FontSize(12).LineHeight(1.4).TextColor(t.TextMuted)
			ui.Column(c).FillWidth().Padding(10).Radius(10).Background(darkBoxBg).BorderWidth(1).BorderColor(darkBoxBorder).Gap(3).Children(func() {
				ui.Text(c, "propose_docker_action").Font(FontMono).FontSize(9.5).FontWeight(600).TextColor(ui.RGB(0x7D, 0x77, 0x6E)).SingleLine()
				ui.Text(c, "docker compose -p hearth-api\n  restart api-server").Font(FontMono).FontSize(10.5).LineHeight(1.4).TextColor(ui.RGB(0xF2, 0xEF, 0xEA))
			})
			ui.Box(c).FillWidth().Padding(7, 12).Radius(8).Background(Accent).Center().Children(func() {
				ui.Text(c, locales.TourMcpPropApprove()).FontSize(12).FontWeight(600).TextColor(ui.RGB(0xFF, 0xFF, 0xFF)).SingleLine()
			})
			ui.Box(c).FillWidth().Height(1).Background(pal.Line)
			ui.Column(c).FillWidth().Padding(10, 12).Radius(10).Background(pal.Subtle).BorderWidth(1).BorderColor(pal.Line).Gap(4).Children(func() {
				ui.Text(c, "SQL · propose_db_query").Font(FontMono).FontSize(10).FontWeight(700).TextColor(pal.Info).SingleLine()
				ui.Text(c, "SELECT id, email, status\nFROM orders WHERE status = 'failed';").Font(FontMono).FontSize(10).LineHeight(1.4)
				ui.Text(c, locales.TourMcpSqlHint()).FontSize(11).LineHeight(1.35).TextColor(t.TextMuted)
			})
		})
	})
}

// Step 6: Live Summary & Quick Setup.
func (a *App) tourReadyStage(c *ui.Context, compact bool) {
	t := c.Theme()
	pal := Colors(t)
	gap := float32(20)
	if compact {
		gap = 14
	}
	darkBoxBg := ui.RGB(0x1E, 0x1C, 0x19)
	darkBoxBorder := ui.RGB(0x34, 0x31, 0x2C)
	if t.Dark {
		darkBoxBg = ui.RGB(0x14, 0x12, 0x10)
	}

	ui.Row(c.Key("tour-ready")).FillWidth().MaxWidth(1160).Gap(gap).AlignItems(ui.Stretch).Children(func() {
		// Left Island: Live scan results (clickable cards jump directly into each section).
		ui.Column(c.Key("tour-ready-found")).Grow(55).Basis(0).MinWidth(0).Padding(18).Radius(14).
			Background(t.Background).BorderWidth(1).BorderColor(pal.Divider).Shadow(0, 6, 20, 0, pal.Shadow).Gap(12).Children(func() {
			ui.Column(c).Gap(2).Children(func() {
				ui.Text(c, locales.TourFoundTitle()).FontSize(15.5).FontWeight(700).SingleLine()
				ui.Text(c, locales.TourFoundSub()).FontSize(11.5).TextColor(pal.TextFaint).SingleLine()
			})

			cards := a.tourFoundCards(c)
			for rowIdx := 0; rowIdx < len(cards); rowIdx += 2 {
				ui.Row(c.Key("tfrow-" + strconv.Itoa(rowIdx))).FillWidth().Gap(10).AlignItems(ui.Stretch).Children(func() {
					for j := rowIdx; j < min(rowIdx+2, len(cards)); j++ {
						card := cards[j]
						bg, brd, titleCol := pal.Subtle, pal.Line, t.Text
						if card.accent {
							bg, brd, titleCol = pal.AccentSoft.Alpha(0.55), Accent.Alpha(0.35), pal.AccentInk
						}
						btn := ui.ButtonBase(c.Key("tfcard-"+strconv.Itoa(j))).Label(card.title).
							Grow(1).Basis(0).MinWidth(0).Padding(12, 14).Radius(11).
							Background(bg).BorderWidth(1).BorderColor(brd).
							OnClick(func() { a.finishWelcomeTo(card.path) })
						if btn.Hovered() {
							btn.BorderColor(Accent.Alpha(0.55))
						}
						btn.Children(func() {
							ui.Column(c).FillWidth().Gap(6).Children(func() {
								ui.Row(c).AlignItems(ui.Center).Gap(7).Children(func() {
									ui.Box(c).Size(7, 7).Radius(4).Background(card.dot).Shrink(0)
									ui.Text(c, card.title).FontSize(13.5).FontWeight(700).TextColor(titleCol).SingleLine().Shrink(1)
								})
								ui.Text(c, card.sub).FontSize(11.5).LineHeight(1.4).TextColor(t.TextMuted)
							})
						})
					}
				})
			}
		})

		// Right Island: Live Quick Setup controls + Cmd+K tip.
		ui.Column(c.Key("tour-ready-setup")).Grow(45).Basis(0).MinWidth(0).Padding(18).Radius(14).
			Background(t.Background).BorderWidth(1).BorderColor(pal.Divider).Shadow(0, 6, 20, 0, pal.Shadow).Gap(12).Children(func() {
			ui.Column(c).Gap(2).Children(func() {
				ui.Text(c, locales.TourQuickTitle()).FontSize(15.5).FontWeight(700).SingleLine()
				ui.Text(c, locales.TourQuickSub()).FontSize(11.5).TextColor(pal.TextFaint).SingleLine()
			})

			// Live Theme segmented control.
			ui.Column(c.Key("tour-quick-theme")).FillWidth().Padding(12, 14).Radius(11).Background(pal.Subtle).
				BorderWidth(1).BorderColor(pal.Line).Gap(8).Children(func() {
				ui.Text(c, locales.SettingsTheme()).FontSize(13).FontWeight(600).SingleLine()
				themeIdx := 2
				switch a.ThemeMode {
				case "light":
					themeIdx = 0
				case "dark":
					themeIdx = 1
				}
				opts := []string{locales.SettingsLight(), locales.SettingsDark(), locales.SettingsSystem()}
				ui.Row(c).FillWidth().Padding(3).Radius(8).Background(pal.Muted).Gap(3).Children(func() {
					for i, lbl := range opts {
						active := i == themeIdx
						b := ui.ButtonBase(c.Key("tth-" + strconv.Itoa(i))).Label(lbl).Grow(1).Basis(0).Height(26).Radius(6).Center().
							OnClick(func() {
								switch i {
								case 0:
									a.ThemeMode = "light"
								case 1:
									a.ThemeMode = "dark"
								default:
									a.ThemeMode = "system"
								}
								a.savePreferences()
							})
						if active {
							b.Background(t.Background).BorderWidth(1).BorderColor(pal.Divider).Shadow(0, 1, 3, 0, pal.Shadow)
						}
						txtCol := t.TextMuted
						if active {
							txtCol = t.Text
						}
						b.Children(func() {
							ui.Text(c, lbl).FontSize(12).FontWeight(500).TextColor(txtCol).SingleLine()
						})
					}
				})
			})

			// Live Menu Bar / System Tray toggle.
			ui.Row(c.Key("tour-quick-tray")).FillWidth().Padding(12, 14).Radius(11).Background(pal.Subtle).
				BorderWidth(1).BorderColor(pal.Line).AlignItems(ui.Center).Gap(12).Children(func() {
				ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
					ui.Text(c, tourTrayTitle()).FontSize(13).FontWeight(600).SingleLine()
					ui.Text(c, locales.TourQuickTraySub()).FontSize(11).TextColor(t.TextMuted)
				})
				toggle(c, "tour-tray-switch", &a.TrayEnabled).Label(tourTrayTitle()).Tooltip(tourTrayTitle()).OnChange(func() {
					a.savePreferences()
				})
			})

			// Live Hearth MCP 2.0 toggle.
			ui.Row(c.Key("tour-quick-mcp")).FillWidth().Padding(12, 14).Radius(11).Background(pal.Subtle).
				BorderWidth(1).BorderColor(pal.Line).AlignItems(ui.Center).Gap(12).Children(func() {
				ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
					ui.Text(c, locales.TourQuickMcp()).FontSize(13).FontWeight(600).SingleLine()
					ui.Text(c, locales.TourQuickMcpSub()).FontSize(11).TextColor(t.TextMuted)
				})
				mcpOn := a.HearthMCP.IsEnabled()
				mcpLbl := locales.McpEnabledLabel()
				if !mcpOn {
					mcpLbl = locales.McpDisabledLabel()
				}
				toggle(c, "tour-mcp-switch", &mcpOn).Label(mcpLbl).Tooltip(locales.TourQuickMcp()).OnClick(func() {
					a.HearthMCP.SetEnabled(mcpOn)
					if a.OnSettings != nil {
						a.OnSettings()
					}
				})
			})

			ui.Box(c).Grow(1)

			// Command Palette power tip.
			ui.Row(c.Key("tour-quick-cmdk")).FillWidth().Padding(12, 14).Radius(11).
				Background(darkBoxBg).BorderWidth(1).BorderColor(darkBoxBorder).AlignItems(ui.Center).Gap(12).Children(func() {
				ui.Box(c).Padding(8, 10).Radius(8).Background(ui.RGB(0x2B, 0x28, 0x24)).
					BorderWidth(1).BorderColor(ui.RGB(0x45, 0x41, 0x3B)).Center().Shrink(0).Children(func() {
					ui.Text(c, tourCmdKShortcut).Font(FontMono).FontSize(12.5).FontWeight(700).TextColor(ui.RGB(0xFF, 0x8A, 0x62)).SingleLine()
				})
				ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
					ui.Text(c, locales.TourCmdKTitle()).FontSize(12.5).FontWeight(600).TextColor(ui.RGB(0xF2, 0xEF, 0xEA)).SingleLine()
					ui.Text(c, locales.TourCmdKSub()).FontSize(11).LineHeight(1.35).TextColor(ui.RGB(0xA8, 0xA2, 0x99))
				})
			})
		})
	})
}

type tourFoundCard struct {
	title, sub, path string
	dot              ui.Color
	accent           bool
}

func (a *App) tourFoundCards(c *ui.Context) []tourFoundCard {
	t := c.Theme()
	pal := Colors(t)

	if a.Snapshot == nil {
		return []tourFoundCard{
			{locales.SectionTools(), locales.TourScanRunning(), "", Accent, false},
			{locales.ProjectsTitle(), locales.TourScanRunning(), projectsPage.path, pal.Info, false},
			{"Docker & Kubernetes", locales.TourScanRunning(), dockerPage, t.Success, false},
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
		cands := a.candidates(c)
		if freeable(cands) > 0 {
			cleanTitle = locales.TourFoundCleanup(cleanupAmount(cands))
			cleanSub = locales.StatFreeCaption()
			cleanAccent = true
		} else {
			cleanSub = locales.StatFreeCaption()
		}
	}

	return []tourFoundCard{
		{locales.TourFoundTools(toolCount), toolSub, "", t.Success, false},
		{locales.TourFoundProjects(len(a.Projects)), projSub, projectsPage.path, pal.Info, false},
		{"Docker & Kubernetes", dkSub, dockerPage, t.Success, false},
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
