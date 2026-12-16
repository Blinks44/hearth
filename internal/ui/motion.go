package ui

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Shared style-attribute transitions for Hearth's retained UI.
var (
	// colorFade eases the colors and shadow an element changes, as a card
	// the pointer comes to and goes from, or a step's status tag.
	colorFade = ui.Animate(&ui.Transition{
		Colors:    true,
		Shadow:    true,
		Animation: ui.Animation{Duration: 140 * time.Millisecond},
	})

	// stateCardMotion smoothly shifts a header state card between active/counting
	// tint and its resting neutral state.
	stateCardMotion = ui.Animate(&ui.Transition{
		Colors:    true,
		Animation: ui.Animation{Duration: 260 * time.Millisecond},
	})

	// skeletonExit fades a skeleton out as the card it stood for comes in.
	skeletonExit = s.Of(
		ui.Animate(&ui.Transition{
			Colors:    true,
			Opacity:   true,
			Animation: ui.Animation{Duration: 200 * time.Millisecond},
		}),
		s.Exit(s.Opacity(0)),
	)

	// rowMotion grows rows in, collapses those that go and slides the others
	// to their places, as a filter or a removal changes a table.
	rowMotion = s.Of(
		ui.Animate(&ui.Transition{
			Position:  true,
			Opacity:   true,
			Animation: ui.Smooth,
		}),
		s.Enter(s.Opacity(0), s.Collapse(true)),
		s.Exit(s.Opacity(0), s.Collapse(true)),
	)

	// disclosureMotion smoothly expands and collapses a disclosure group or
	// section as one unit: 180ms enter, faster 130ms exit (Linear/macOS feel).
	disclosureMotion = s.Of(
		ui.Animate(&ui.Transition{
			Position:     true,
			Opacity:      true,
			Animation:    ui.Animation{Duration: 180 * time.Millisecond},
			ExitDuration: 130 * time.Millisecond,
		}),
		s.Enter(s.Opacity(0), s.Collapse(true)),
		s.Exit(s.Opacity(0), s.Collapse(true)),
	)

	// disclosureChevronMotion rotates a chevron-right icon 90 deg smoothly.
	disclosureChevronMotion = ui.Animate(&ui.Transition{
		Pose:      true,
		Colors:    true,
		Animation: ui.Animation{Duration: 150 * time.Millisecond},
	})

	// drawerEnter slides a right-hand inspector drawer in beside its list or table.
	drawerEnter = s.Of(
		ui.Animate(&ui.Transition{
			Colors:       true,
			Opacity:      true,
			Pose:         true,
			Animation:    ui.Animation{Duration: 200 * time.Millisecond},
			ExitDuration: 150 * time.Millisecond,
		}),
		s.Enter(s.Opacity(0), s.X(28)),
		s.Exit(s.Opacity(0), s.X(28)),
	)

	// bulkBarEnter lifts the floating bulk action bar smoothly into view from
	// below the list when items are selected.
	bulkBarEnter = s.Of(
		ui.Animate(&ui.Transition{
			Opacity:      true,
			Pose:         true,
			Animation:    ui.Snappy,
			ExitDuration: 110 * time.Millisecond,
		}),
		s.Enter(s.Opacity(0), s.Y(12), s.Scale(0.97), s.Blur(4)),
		s.Exit(s.Opacity(0), s.Y(8), s.Scale(0.98), s.Blur(3)),
	)

	// barMotion moves a progress bar's fill to its new share and color.
	barMotion = ui.Animate(&ui.Transition{
		Width:     true,
		Colors:    true,
		Animation: ui.Smooth,
	})

	// sidebarMotion follows the rows moved by expanding sidebar sections.
	sidebarMotion = ui.Animate(&ui.Transition{
		Position:  true,
		Colors:    true,
		Shadow:    true,
		Animation: ui.Animation{Duration: 200 * time.Millisecond},
	})

	// iconSwapTransition smoothly replaces an icon (e.g. play/stop, copy/check).
	iconSwapTransition = ui.ContentTransition{Animation: ui.Snappy}

	// numericTransition rolls changed digits smoothly on KPI and status counters.
	numericTransition = ui.ContentTransition{Numeric: true, Animation: ui.Snappy}
)

// stepShift is how far a wizard's step comes in from the side it lies on:
// from the right going forward, from the left going back.
func stepShift(back bool) float32 {
	if back {
		return -24
	}
	return 24
}

// stepMotion brings a wizard's step in by stepShift once the step it
// replaces is gone: the two crossing would mix their lines.
func stepMotion(back bool) s.Attr {
	dx := stepShift(back)
	return s.Of(
		ui.Animate(&ui.Transition{
			Colors:       true,
			Opacity:      true,
			Pose:         true,
			Animation:    ui.Animation{Duration: 220 * time.Millisecond},
			ExitDuration: 120 * time.Millisecond,
			AfterExits:   true,
		}),
		s.Enter(s.Opacity(0), s.X(dx)),
		s.Exit(s.Opacity(0), s.X(-dx)),
	)
}

// spinIcon renders an icon that spins smoothly using MyGo 1.0's ui.Loop and
// ui.LivePose (paint-only rotation, zero bindings or layout per frame) while
// spinning is true, and rests still otherwise.
func spinIcon[V ui.BoolValue](name string, size float32, color s.Color, spinning V) {
	isSpin := boolReader(spinning)
	ui.Show(isSpin, func() {
		loop := ui.Loop(900*time.Millisecond, ui.Linear)
		ui.Box().Style(
			s.Width(size), s.Height(size), s.NoShrink(true),
			s.Align(s.Center), s.Justify(s.Center),
			ui.LivePose(func() s.Transform {
				return s.Transform{Rotate: 360 * loop.Get()}
			}),
		).Children(func() {
			ic := ui.Icon(Icon(name)).Style(s.Width(size), s.Height(size))
			if color.IsSet() {
				ic.Style(s.TextColor(color))
			}
		})
	}, func() {
		ui.Box().Style(
			s.Width(size), s.Height(size), s.NoShrink(true),
			s.Align(s.Center), s.Justify(s.Center),
		).Children(func() {
			ic := ui.Icon(Icon(name)).Style(s.Width(size), s.Height(size))
			if color.IsSet() {
				ic.Style(s.TextColor(color))
			}
		})
	})
}

// disclosureChevron renders a chevron-right icon that smoothly rotates 90 deg
// clockwise when expanded is true.
func disclosureChevron[V ui.BoolValue](expanded V, size float32) ui.Element {
	isExp := boolReader(expanded)
	return ui.Icon(Icon("chevron-right")).Style(
		s.Width(size), s.Height(size), s.NoShrink(true),
		s.TextColor(pal.TextFaint),
		s.GroupHover(s.TextColor(s.Palette.Text)),
		s.Rotate(func() float32 {
			if isExp() {
				return 90
			}
			return 0
		}),
		disclosureChevronMotion,
	)
}

func boolReader[V ui.BoolValue](v V) func() bool {
	switch x := any(v).(type) {
	case bool:
		return func() bool { return x }
	case func() bool:
		return x
	case *ui.Signal[bool]:
		return x.Get
	case *ui.Memo[bool]:
		return x.Get
	default:
		return func() bool { return false }
	}
}
