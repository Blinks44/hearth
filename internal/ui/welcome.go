package ui

import (
	"fmt"
	"math"
	"strconv"
	"sync"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/locales"
	"github.com/Blinks44/hearth/resources"
)

const tourEnd = 6

// StartWelcome opens or replays the 6-step onboarding tour without restarting discovery.
func (a *App) StartWelcome() {
	a.welcomeStep = 1
	a.Notify()
}

func (a *App) finishWelcome() {
	a.welcomeStep = 0
	a.Notify()
	if a.OnWelcomeDone != nil {
		a.OnWelcomeDone()
	}
}

func (a *App) finishWelcomeTo(path string) {
	a.finishWelcome()
	if path != "" {
		a.router.Replace(path)
		a.NotifyNav()
	}
}

func (a *App) welcome() {
	c := ui.Current()
	stepMemo := ui.NewMemo(func() int {
		a.readGeneral()
		step := a.welcomeStep
		if step < 1 || step > tourEnd {
			return 1
		}
		return step
	})

	back := func() {
		cur := stepMemo.Peek()
		a.welcomeStep = max(1, cur-1)
		a.Notify()
	}
	next := func() {
		cur := stepMemo.Peek()
		if cur == tourEnd {
			a.finishWelcome()
			return
		}
		a.welcomeStep = cur + 1
		a.Notify()
	}
	skip := func() {
		a.welcomeStep = tourEnd
		a.Notify()
	}

	ui.Shortcut(0, ui.KeyLeft, back)
	ui.Shortcut(0, ui.KeyRight, next)
	ui.Shortcut(0, ui.KeyEnter, next)
	ui.Shortcut(0, ui.KeyEscape, a.finishWelcome)

	size := c.Size()
	titleBar := c.TitleBar()
	compactSig := ui.NewMemo(func() bool { return size.Get().Width < 1080 })
	topPad := func() float32 {
		tb := titleBar.Get()
		return max(24, max(tb.Left, tb.Right)+16)
	}

	ui.Column().Key("welcome").Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(pal.Canvas)).Children(func() {
		// Top window chrome: draggable header, centered 6-segment progress, right Skip [Esc].
		ui.Row().Key("tour-topbar").Style(
			style.Height(52), style.NoShrink(true),
			style.PaddingLeft(topPad), style.PaddingRight(topPad),
			style.Align(style.Center),
		).DragWindow().Children(func() {
			ui.Box().Style(style.Grow(1), style.Basis(0))
			ui.Row().Key("tour-progress").Style(style.Gap(6), style.Align(style.Center)).Children(func() {
				for n := 1; n <= tourEnd; n++ {
					segStep := n
					ui.ButtonBase().Key("tour-seg-"+strconv.Itoa(segStep)).
						Label(func() string {
							a.readGeneral()
							_, title, _ := a.tourCopy(segStep)
							return title
						}).
						Style(style.Width(38), style.Height(22), style.Align(style.Center), style.Justify(style.Center)).
						OnClick(func() {
							a.welcomeStep = segStep
							a.Notify()
						}).Children(func() {
						ui.Box().Style(
							style.Width(38), style.Height(3), style.Radius(2),
							style.Background(func() style.Color {
								s := stepMemo.Get()
								if segStep == s {
									return Accent
								}
								if segStep < s {
									return style.Palette.Text.Alpha(0.42)
								}
								return pal.ControlBorder
							}),
							colorFade,
						)
					})
				}
			})
			ui.Row().Style(style.Grow(1), style.Basis(0), style.Justify(style.End), style.Align(style.Center)).Children(func() {
				ui.Show(func() bool { return stepMemo.Get() != tourEnd }, func() {
					skipLabel := func() string { a.readGeneral(); return locales.OnboardingSkip() }
					ui.ButtonBase().Key("tour-skip").Label(skipLabel).Style(
						style.Padding(4, 10), style.Radius(7),
						style.Hover(style.Background(pal.Muted)),
						colorFade,
					).OnClick(skip).Children(func() {
						ui.Text(skipLabel).Style(style.FontSize(12), style.FontWeight(500), style.TextColor(style.Palette.TextMuted))
					})
				})
			})
		})

		// Scrollable main stage.
		ui.ScrollView().Key("tour-body").Style(style.Grow(1), style.MinHeight(0)).Children(func() {
			padX := func() float32 {
				if compactSig.Get() {
					return 24
				}
				return 44
			}
			minH := func() float32 {
				return max(0, size.Get().Height-128)
			}
			lastStep := stepMemo.Peek()
			ui.DynamicOn(stepMemo.Get, func(step int) {
				backDir := step < lastStep
				lastStep = step
				ui.Column().Key("tour-page-"+strconv.Itoa(step)).Style(
					style.Width(style.Fill),
					style.MinHeight(minH),
					style.PaddingTop(12), style.PaddingBottom(24),
					style.PaddingLeft(padX), style.PaddingRight(padX),
					style.Align(style.Center), style.Justify(style.Center),
					style.Gap(20),
					stepMotion(backDir),
				).Children(func() {
					if step == 1 {
						a.tourWelcomeHero(compactSig)
					} else {
						a.tourStepHeader(step, compactSig)
						ui.DynamicOn(compactSig.Get, func(compact bool) {
							a.tourStage(step, compact)
						})
					}
				})
			})
		})

		// Bottom navigation footer.
		ui.Row().Key("tour-footer").Style(
			style.Height(72), style.NoShrink(true), style.Padding(0, 28),
			style.BorderColor(pal.Line), style.Align(style.Center), style.Gap(12),
			style.BorderWidth(1, 0, 0, 0),
		).Children(func() {
			// Left: live scan status or replay hint.
			ui.Row().Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Align(style.Center), style.Gap(8)).Children(func() {
				ui.Show(func() bool { return stepMemo.Get() == tourEnd }, func() {
					ui.Text(func() string { a.readGeneral(); return locales.TourReplayHint() }).
						Style(style.FontSize(12), style.TextColor(pal.TextFaint), style.SingleLine(true), style.Shrink(1))
				}, func() {
					scanning := func() bool {
						a.readGeneral()
						a.readSnap()
						return a.Scanning || a.Snapshot == nil
					}
					ui.Box().Style(
						style.Width(8), style.Height(8), style.Radius(4), style.NoShrink(true),
						style.Background(func() style.Color {
							if scanning() {
								return Accent
							}
							return style.Palette.Success
						}),
						colorFade,
					)
					ui.Text(func() string {
						if scanning() {
							return locales.TourScanRunning()
						}
						return locales.TourScanDone()
					}).Style(style.FontSize(12), style.FontWeight(500), style.TextColor(style.Palette.TextMuted), style.SingleLine(true), style.Shrink(1))
				})
			})

			// Center: compact keyboard hint (hidden on very narrow screens to avoid crowding).
			ui.Show(func() bool { return !compactSig.Get() && stepMemo.Get() < tourEnd }, func() {
				ui.Text(func() string { a.readGeneral(); return locales.TourKbdHint() }).
					Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint), style.SingleLine(true), style.NoShrink(true))
			})

			// Right: Back + Primary CTA.
			ui.Row().Style(style.Grow(1), style.Basis(0), style.Justify(style.End), style.Align(style.Center), style.Gap(8)).Children(func() {
				ui.Show(func() bool { return stepMemo.Get() > 1 }, func() {
					ui.Button(func() string { a.readGeneral(); return locales.SetupBack() }).
						Key("tour-back").
						Style(style.Height(36), style.MinWidth(92), style.FontSize(13)).
						OnClick(back)
				})
				nextLabel := func() string {
					a.readGeneral()
					switch stepMemo.Get() {
					case 1:
						return locales.TourStart()
					case tourEnd:
						return locales.TrayOpenHearth()
					default:
						return locales.Next()
					}
				}
				ui.PrimaryButton(nextLabel).Key("tour-next").Style(style.Height(36), style.MinWidth(136), style.FontSize(13)).OnClick(next)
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

func (a *App) tourStepHeader(step int, compactSig *ui.Memo[bool]) {
	ui.Dynamic(func() {
		a.readGeneral()
		a.readSnap()
		eyebrow, title, body := a.tourCopy(step)
		pillBg, pillFg := pal.AccentSoft, pal.AccentInk
		if step == tourEnd && a.Snapshot != nil {
			pillBg, pillFg = pal.SuccessSoft, pal.SuccessText
		}
		titleSize := func() float32 {
			if compactSig.Get() {
				return 24
			}
			return 28
		}
		ui.Column().Style(style.MaxWidth(840), style.Align(style.Center), style.Gap(10)).Children(func() {
			tourPill(eyebrow, pillBg, pillFg)
			ui.Text(title).Style(style.FontSize(titleSize), style.FontWeight(700), style.TextAlign(style.Center))
			ui.Text(body).Style(style.MaxWidth(760), style.FontSize(14), style.LineHeight(1.45), style.TextAlign(style.Center), style.TextColor(style.Palette.TextMuted))
		})
	})
}

var welcomeIcon = sync.OnceValue(func() ui.ImageSource {
	icon, err := ui.DecodeImage(resources.AppIcon)
	if err != nil {
		panic(fmt.Errorf("decode Hearth icon: %w", err))
	}
	return icon
})

func (a *App) tourWelcomeHero(compactSig *ui.Memo[bool]) {
	c := ui.Current()
	hidden := c.WindowHidden()

	introTL := ui.NewTimeline(ui.TimelineOptions{})
	progress := introTL.Tween(ui.Tween{To: 1, Duration: 750 * time.Millisecond}, ui.AtTime(60*time.Millisecond))

	paused := func() bool {
		return hidden.Get() || c.Preferences().ReduceMotion
	}
	glowTL := ui.NewTimeline(ui.TimelineOptions{
		Repeat:    ui.RepeatForever,
		Alternate: true,
		Paused:    ui.Untrack(paused),
	})
	pulse := glowTL.Tween(ui.Tween{To: 0.08, Duration: 3 * time.Second})

	orbitTL := ui.NewTimeline(ui.TimelineOptions{
		Repeat: ui.RepeatForever,
		Paused: ui.Untrack(paused),
	})
	phase := orbitTL.Tween(ui.Tween{To: 2 * math.Pi, Duration: 90 * time.Second, Ease: ui.Linear})

	ui.Watch(paused, func(isPaused, _ bool) {
		if isPaused {
			glowTL.Pause()
			orbitTL.Pause()
		} else {
			glowTL.Play()
			orbitTL.Play()
		}
	})

	ui.DynamicOn(compactSig.Get, func(compact bool) {
		stageW, stageH := float32(460), float32(316)
		if compact {
			stageW, stageH = 420, 268
		}
		cx, cy := stageW/2, stageH/2

		ui.Box().Key("tour-hero-orbit").Style(style.Width(stageW), style.Height(stageH), style.NoShrink(true)).Children(func() {
			glowR := stageH * 0.55
			ui.Box().Style(
				style.Position(style.Absolute),
				style.Width(glowR*2), style.Height(glowR*2),
				style.Left(cx-glowR), style.Top(cy-glowR),
				style.ScaleX(1.35),
				style.Dynamic(func() style.Attr {
					p := pulse.Get()
					return ui.GradientFill(ui.RadialGradient{
						Radius: glowR,
						Stops: []ui.GradientStop{
							{Color: Accent.Alpha(0.18 + p)},
							{At: 0.55, Color: Accent.Alpha(0.05)},
							{At: 1, Color: Accent.Alpha(0)},
						},
					})
				}),
			)

			outerRX, outerRY := stageW*0.39, stageH*0.42
			innerRX, innerRY := stageW*0.24, stageH*0.26
			ui.Box().Style(
				style.Position(style.Absolute),
				style.Left(cx-outerRY), style.Top(cy-outerRY),
				style.Width(outerRY*2), style.Height(outerRY*2),
				style.Radius(outerRY), style.BorderWidth(1), style.BorderColor(pal.Divider),
				style.ScaleX(outerRX/outerRY),
				ui.LiveOpacity(progress),
			)
			ui.Box().Style(
				style.Position(style.Absolute),
				style.Left(cx-innerRY), style.Top(cy-innerRY),
				style.Width(innerRY*2), style.Height(innerRY*2),
				style.Radius(innerRY), style.BorderWidth(1), style.BorderColor(pal.Line),
				style.ScaleX(innerRX/innerRY),
				ui.LiveOpacity(progress),
			)

			// Center Hearth app icon card.
			centerSize := float32(86)
			if compact {
				centerSize = 76
			}
			ui.Box().Style(
				style.Position(style.Absolute),
				style.Left(cx-centerSize/2), style.Top(cy-centerSize/2),
				style.Width(centerSize), style.Height(centerSize),
				style.Radius(20),
				style.Background(style.Palette.Background),
				style.BorderWidth(1), style.BorderColor(pal.Divider),
				style.Shadow(style.BoxShadow{X: 0, Y: 10, Blur: 28, Spread: -4, Color: Accent.Alpha(0.22)}),
				style.Align(style.Center), style.Justify(style.Center),
				ui.LiveOpacity(func() float32 { return min(1, progress.Get()*1.6) }),
				ui.LivePose(func() style.Transform {
					sc := 0.85 + 0.15*min(1, progress.Get()*1.6)
					return style.Transform{Scale: sc}
				}),
			).Children(func() {
				imgSize := centerSize - 12
				ui.Image(welcomeIcon).Style(style.Width(imgSize), style.Height(imgSize))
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
			for i, item := range sats {
				idx := i
				satItem := item
				ui.Box().Key("sat-"+satItem.key).Style(
					style.Position(style.Absolute),
					style.Left(cx-satItem.size/2),
					style.Top(cy-satItem.size/2),
					style.Width(satItem.size), style.Height(satItem.size),
					style.Radius(11),
					style.Background(style.Palette.Background),
					style.BorderWidth(1), style.BorderColor(pal.Divider),
					style.Shadow(style.BoxShadow{X: 0, Y: 4, Blur: 12, Spread: 0, Color: pal.Shadow}),
					style.Align(style.Center), style.Justify(style.Center),
					ui.LiveOpacity(func() float32 {
						return max(0, min(1, (progress.Get()-0.18-float32(idx)*0.05)*4))
					}),
					ui.LivePose(func() style.Transform {
						ang := satItem.angle + float64(phase.Get())
						return style.Transform{
							X: float32(satItem.rx * math.Cos(ang)),
							Y: float32(satItem.ry * math.Sin(ang)),
						}
					}),
				).Children(func() {
					iconOrLogo("brand/"+satItem.key, satItem.size*0.54, style.Palette.Text)
				})
			}
		})
	})

	eyebrow, title, body := a.tourCopy(1)
	titleSize := func() float32 {
		if compactSig.Get() {
			return 28
		}
		return 34
	}
	ui.Column().Style(style.MaxWidth(760), style.Align(style.Center), style.Gap(12)).Children(func() {
		tourPill(eyebrow, pal.AccentSoft, pal.AccentInk)
		ui.Text(title).Style(style.FontSize(titleSize), style.FontWeight(800), style.TextAlign(style.Center))
		ui.Text(body).Style(style.MaxWidth(680), style.FontSize(14.5), style.LineHeight(1.5), style.TextAlign(style.Center), style.TextColor(style.Palette.TextMuted))
	})

	ui.Row().Key("tour-trust").Style(style.Gap(10), style.Wrap(true), style.Justify(style.Center)).Children(func() {
		for i, label := range []string{locales.TourTrustLocal(), locales.TourTrustPlan(), locales.TourTrustNative()} {
			ui.Row().Key("trust-"+strconv.Itoa(i)).Style(
				style.Padding(6, 12), style.Radius(15),
				style.Background(style.Palette.Background),
				style.BorderWidth(1), style.BorderColor(pal.Divider),
				style.Align(style.Center), style.Gap(7),
			).Children(func() {
				ui.Box().Style(style.Width(6), style.Height(6), style.Radius(3), style.Background(style.Palette.Success), style.NoShrink(true))
				ui.Text(label).Style(style.FontSize(11.5), style.FontWeight(500), style.TextColor(style.Palette.Text), style.SingleLine(true))
			})
		}
	})
}
