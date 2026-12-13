package ui

import (
	"fmt"
	"math"
	"strconv"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/locales"
	"github.com/Blinks44/hearth/resources"
)

const tourEnd = 6

// StartWelcome opens or replays the 6-step onboarding tour without restarting discovery.
func (a *App) StartWelcome() { a.welcomeStep = 1 }

func (a *App) finishWelcome() {
	a.welcomeStep = 0
	if a.OnWelcomeDone != nil {
		a.OnWelcomeDone()
	}
}

func (a *App) finishWelcomeTo(path string) {
	a.finishWelcome()
	if path != "" {
		a.router.Replace(path)
	}
}

func (a *App) welcome(c *ui.Context) {
	step := a.welcomeStep
	if step < 1 || step > tourEnd {
		step = 1
	}
	back := func() { a.welcomeStep = max(1, step-1) }
	next := func() {
		if step == tourEnd {
			a.finishWelcome()
			return
		}
		a.welcomeStep = step + 1
	}
	skip := func() { a.welcomeStep = tourEnd }

	c.OnShortcut(0, ui.KeyLeft, back)
	c.OnShortcut(0, ui.KeyRight, next)
	c.OnShortcut(0, ui.KeyEnter, next)
	c.OnShortcut(0, ui.KeyEscape, a.finishWelcome)

	t := c.Theme()
	pal := Colors(t)
	width, height := c.Size()
	compact := width < 1080

	ui.Column(c.Key("welcome")).Fill().Background(pal.Canvas).Children(func() {
		// Top window chrome: draggable header, centered 6-segment progress, right Skip [Esc].
		topPad := max(24, max(c.TitleBar().Left, c.TitleBar().Right)+16)
		ui.Row(c.Key("tour-topbar")).Height(52).Shrink(0).
			Padding(0, topPad, 0, topPad).
			DragWindow().AlignItems(ui.Center).Children(func() {
			ui.Box(c).Grow(1).Basis(0)
			ui.Row(c.Key("tour-progress")).Gap(6).AlignItems(ui.Center).Children(func() {
				for n := 1; n <= tourEnd; n++ {
					_, title, _ := a.tourCopy(n)
					segColor := pal.ControlBorder
					if n == step {
						segColor = Accent
					} else if n < step {
						segColor = t.Text.Alpha(0.42)
					}
					ui.ButtonBase(c.Key("tour-seg-"+strconv.Itoa(n))).Label(title).Size(38, 22).Center().
						OnClick(func() { a.welcomeStep = n }).Children(func() {
						ui.Box(c).Size(38, 3).Radius(2).Background(segColor)
					})
				}
			})
			ui.Row(c).Grow(1).Basis(0).Justify(ui.End).AlignItems(ui.Center).Children(func() {
				if step != tourEnd {
					ui.ButtonBase(c.Key("tour-skip")).Label(locales.OnboardingSkip()).Padding(4, 8).Radius(7).
						OnClick(skip).Children(func() {
						ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
							ui.Text(c, locales.OnboardingSkip()).FontSize(12).FontWeight(500).TextColor(t.TextMuted)
							ui.Box(c).Padding(2, 6).Radius(4).Background(pal.Muted).BorderWidth(1).BorderColor(pal.ControlBorder).Children(func() {
								ui.Text(c, "Esc").Font(FontMono).FontSize(10).TextColor(t.TextMuted)
							})
						})
					})
				}
			})
		})

		// Scrollable main stage.
		ui.Scroll(c.Key("tour-body")).Grow(1).MinHeight(0).Children(func() {
			padX := float32(44)
			if compact {
				padX = 24
			}
			page := ui.Column(c.Key("tour-page")).FillWidth().MinHeight(max(0, height-128)).
				Padding(12, padX, 24, padX).Center().Gap(20)
			tl := page.Timeline("appearance", ui.TimelineOptions{Run: uint64(step)})
			enter := tl.Tween(ui.Tween{To: 1, Duration: 240 * time.Millisecond})
			progress := tl.Tween(ui.Tween{To: 1, Duration: 750 * time.Millisecond}, ui.AtTime(60*time.Millisecond))
			if c.Preferences().ReduceMotion {
				enter, progress = 1, 1
			}
			page.Opacity(enter).Translate(0, 8*(1-enter)).Children(func() {
				if step == 1 {
					a.tourWelcomeHero(c, progress, compact)
				} else {
					a.tourStepHeader(c, step, compact)
					a.tourStage(c, step, compact)
				}
			})
		})

		// Bottom navigation footer.
		ui.Row(c.Key("tour-footer")).Height(72).Shrink(0).Padding(0, 28).
			BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).AlignItems(ui.Center).Gap(12).Children(func() {
			// Left: live scan status or replay hint.
			ui.Row(c).Grow(1).Basis(0).MinWidth(0).AlignItems(ui.Center).Gap(8).Children(func() {
				if step == tourEnd {
					ui.Text(c, locales.TourReplayHint()).FontSize(12).TextColor(pal.TextFaint).SingleLine().Shrink(1)
				} else {
					dotColor := t.Success
					statusText := locales.TourScanDone()
					if a.Scanning || a.Snapshot == nil {
						dotColor = Accent
						statusText = locales.TourScanRunning()
					}
					ui.Box(c).Size(8, 8).Radius(4).Background(dotColor).Shrink(0)
					ui.Text(c, statusText).FontSize(12).FontWeight(500).TextColor(t.TextMuted).SingleLine().Shrink(1)
				}
			})

			// Center: compact keyboard hint (hidden on very narrow screens to avoid crowding).
			if !compact && step < tourEnd {
				ui.Text(c, locales.TourKbdHint()).Font(FontMono).FontSize(11).TextColor(pal.TextFaint).SingleLine().Shrink(0)
			}

			// Right: Back + Primary CTA.
			ui.Row(c).Grow(1).Basis(0).Justify(ui.End).AlignItems(ui.Center).Gap(8).Children(func() {
				if step > 1 {
					ui.Button(c.Key("tour-back"), locales.SetupBack()).Height(36).MinWidth(92).FontSize(13).OnClick(back)
				}
				label := locales.Next()
				switch step {
				case 1:
					label = locales.TourStart()
				case tourEnd:
					label = locales.TrayOpenHearth()
				}
				ui.PrimaryButton(c.Key("tour-next"), label).Height(36).MinWidth(136).FontSize(13).OnClick(next)
			})
		})
	})
}

func (a *App) tourCopy(step int) (eyebrow, title, body string) {
	switch step {
	case 1:
		return locales.TourBadgeWelcome(), locales.TourWelcome(), locales.TourIntro()
	case 2:
		return locales.TourEyebrowInfra(), locales.TourInfraTitle(), locales.TourInfraBody()
	case 3:
		return locales.TourEyebrowMon(), locales.TourMonTitle(), locales.TourMonBody()
	case 4:
		return locales.TourEyebrowMaint(), locales.TourMaintTitle(), locales.TourMaintBody()
	case 5:
		return locales.TourEyebrowMcp(), locales.TourMcpTitle(), locales.TourMcpBody()
	default:
		if a.Snapshot == nil {
			return locales.TourEyebrowReady(), locales.TourWaiting(), locales.TourWaitingText()
		}
		return locales.TourEyebrowReady(), locales.TourResults(), locales.TourResultsText()
	}
}

func (a *App) tourStepHeader(c *ui.Context, step int, compact bool) {
	eyebrow, title, body := a.tourCopy(step)
	t := c.Theme()
	pal := Colors(t)
	pillBg, pillFg := pal.AccentSoft, pal.AccentInk
	if step == tourEnd && a.Snapshot != nil {
		pillBg, pillFg = pal.SuccessSoft, pal.SuccessText
	}
	titleSize := float32(28)
	if compact {
		titleSize = 24
	}
	ui.Column(c).MaxWidth(840).AlignItems(ui.Center).Gap(10).Children(func() {
		tourPill(c, eyebrow, pillBg, pillFg)
		ui.Text(c, title).FontSize(titleSize).FontWeight(700).TextAlign(ui.Center)
		ui.Text(c, body).MaxWidth(760).FontSize(14).LineHeight(1.45).TextAlign(ui.Center).TextColor(t.TextMuted)
	})
}

var welcomeIcon = sync.OnceValue(func() ui.ImageSource {
	icon, err := ui.DecodeImage(resources.AppIcon)
	if err != nil {
		panic(fmt.Errorf("decode Hearth icon: %w", err))
	}
	return icon
})

func (a *App) tourWelcomeHero(c *ui.Context, progress float32, compact bool) {
	t := c.Theme()
	pal := Colors(t)
	eyebrow, title, body := a.tourCopy(1)

	stageW, stageH := float32(460), float32(316)
	if compact {
		stageW, stageH = 420, 268
	}
	cx, cy := stageW/2, stageH/2

	hero := ui.Box(c.Key("tour-hero-orbit")).Size(stageW, stageH).Shrink(0)
	var pulse, phase float32
	if !c.Preferences().ReduceMotion {
		pulse = hero.Timeline("glow", ui.TimelineOptions{Repeat: ui.RepeatForever, Alternate: true, Paused: c.WindowHidden()}).
			Tween(ui.Tween{To: 0.08, Duration: 3 * time.Second})
		phase = hero.Timeline("orbit", ui.TimelineOptions{Repeat: ui.RepeatForever, Paused: c.WindowHidden()}).
			Tween(ui.Tween{To: 2 * math.Pi, Duration: 90 * time.Second, Ease: ui.Linear})
	}
	hero.Children(func() {
		glowR := stageH * 0.55
		ui.Box(c).Absolute().Size(glowR*2, glowR*2).Left(cx-glowR).Top(cy-glowR).Scale(1.35, 1).
			RadialGradient(ui.RadialGradient{
				Radius: glowR,
				Stops: []ui.GradientStop{
					{Color: Accent.Alpha(0.18 + pulse)},
					{At: 0.55, Color: Accent.Alpha(0.05)},
					{At: 1, Color: Accent.Alpha(0)},
				},
			})

		outerRX, outerRY := stageW*0.39, stageH*0.42
		innerRX, innerRY := stageW*0.24, stageH*0.26
		ui.Box(c).Absolute().Left(cx-outerRY).Top(cy-outerRY).Size(outerRY*2, outerRY*2).Radius(outerRY).
			BorderWidth(1).BorderColor(pal.Divider).Scale(outerRX/outerRY, 1).Opacity(progress)
		ui.Box(c).Absolute().Left(cx-innerRY).Top(cy-innerRY).Size(innerRY*2, innerRY*2).Radius(innerRY).
			BorderWidth(1).BorderColor(pal.Line).Scale(innerRX/innerRY, 1).Opacity(progress)

		// Center Hearth app icon card.
		centerSize := float32(86)
		if compact {
			centerSize = 76
		}
		scale := min(1, progress*1.6)
		ui.Box(c).Absolute().Left(cx-centerSize/2).Top(cy-centerSize/2).Size(centerSize, centerSize).
			Radius(20).Background(t.Background).BorderWidth(1).BorderColor(pal.Divider).
			Shadow(0, 10, 28, -4, Accent.Alpha(0.22)).Center().
			Scale(0.85+0.15*scale, 0.85+0.15*scale).Opacity(scale).Children(func() {
			imgSize := centerSize - 12
			ui.Image(c, welcomeIcon()).Size(imgSize, imgSize)
		})

		type sat struct {
			key   string
			rx    float64
			ry    float64
			angle float64
			size  float32
		}
		sats := []sat{
			{"docker", float64(innerRX), float64(innerRY), -2.35, 44},
			{"kubernetes", float64(innerRX), float64(innerRY), -0.78, 44},
			{"postgresql", float64(innerRX), float64(innerRY), 2.35, 44},
			{"claude", float64(innerRX), float64(innerRY), 0.78, 44},
			{"redis", float64(outerRX), float64(outerRY), math.Pi, 38},
			{"cursor", float64(outerRX), float64(outerRY), 0, 38},
			{"nodedotjs", float64(outerRX), float64(outerRY), -math.Pi / 2, 38},
			{"go", float64(outerRX), float64(outerRY), math.Pi / 2, 38},
		}
		for i, s := range sats {
			ang := s.angle + float64(phase)
			x := cx + float32(s.rx*math.Cos(ang)) - s.size/2
			y := cy + float32(s.ry*math.Sin(ang)) - s.size/2
			appear := max(0, min(1, (progress-0.18-float32(i)*0.05)*4))
			ui.Box(c.Key("sat-"+s.key)).Absolute().Left(x).Top(y).Size(s.size, s.size).
				Radius(11).Background(t.Background).BorderWidth(1).BorderColor(pal.Divider).
				Shadow(0, 4, 12, 0, pal.Shadow).Center().Opacity(appear).Children(func() {
				iconOrLogo(c, "brand/"+s.key, s.size*0.54, t.Text)
			})
		}
	})

	titleSize := float32(34)
	if compact {
		titleSize = 28
	}
	ui.Column(c).MaxWidth(760).AlignItems(ui.Center).Gap(12).Children(func() {
		tourPill(c, eyebrow, pal.AccentSoft, pal.AccentInk)
		ui.Text(c, title).FontSize(titleSize).FontWeight(800).TextAlign(ui.Center)
		ui.Text(c, body).MaxWidth(680).FontSize(14.5).LineHeight(1.5).TextAlign(ui.Center).TextColor(t.TextMuted)
	})

	ui.Row(c.Key("tour-trust")).Gap(10).Wrap().Justify(ui.Center).Children(func() {
		for i, label := range []string{locales.TourTrustLocal(), locales.TourTrustPlan(), locales.TourTrustNative()} {
			ui.Row(c.Key("trust-"+strconv.Itoa(i))).Padding(6, 12).Radius(15).
				Background(t.Background).BorderWidth(1).BorderColor(pal.Divider).
				AlignItems(ui.Center).Gap(7).Children(func() {
				ui.Box(c).Size(6, 6).Radius(3).Background(t.Success).Shrink(0)
				ui.Text(c, label).FontSize(11.5).FontWeight(500).TextColor(t.Text).SingleLine()
			})
		}
	})
}
