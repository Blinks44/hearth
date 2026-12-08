package ui

import (
	"time"

	"github.com/egoist/mygo/ui"
)

// colorFade eases the colors and the shadow an element changes, as a card
// the pointer comes to and goes from, or a step's status tag.
var colorFade = ui.ElementTransition{Colors: true, Shadows: true, Duration: 140 * time.Millisecond}

// stateCardMotion smoothly shifts a header state card between active/counting
// tint and its resting neutral state.
var stateCardMotion = ui.ElementTransition{Colors: true, Duration: 260 * time.Millisecond}

// skeletonExit fades a skeleton out as the card it stood for comes in.
var skeletonExit = ui.ElementTransition{Colors: true, Duration: 200 * time.Millisecond, Exit: &ui.Motion{}}

// rowMotion grows rows in, collapses those that go and slides the others
// to their places, as a filter or a removal changes a table.
var rowMotion = ui.ElementTransition{
	Enter: &ui.Motion{Collapse: true},
	Exit:  &ui.Motion{Collapse: true},
}

// stepShift is how far a wizard's step comes in from the side it lies on:
// from the right going forward, from the left going back. The step it
// leaves goes the other way, which its parent's ChildExit says: the step
// was built before the user chose the way.
func stepShift(back bool) float32 {
	if back {
		return -24
	}
	return 24
}

// stepMotion brings a wizard's step in by stepShift once the step it
// replaces is gone: the two crossing would mix their lines.
func stepMotion(back bool) ui.ElementTransition {
	dx := stepShift(back)
	return ui.ElementTransition{
		Colors:       true,
		Duration:     220 * time.Millisecond,
		ExitDuration: 120 * time.Millisecond,
		Enter:        &ui.Motion{X: dx},
		Exit:         &ui.Motion{X: -dx},
		AfterExits:   true,
	}
}

// detailEnter brings a resource's details in beside its list, from a
// little to the right.
var detailEnter = ui.ElementTransition{
	Duration: 180 * time.Millisecond,
	Enter:    &ui.Motion{X: 12},
}

// drawerEnter slides an elevated inspector drawer in from the right edge.
var drawerEnter = ui.ElementTransition{
	Colors:       true,
	Shadows:      true,
	Duration:     200 * time.Millisecond,
	ExitDuration: 150 * time.Millisecond,
	Enter:        &ui.Motion{X: 36},
	Exit:         &ui.Motion{X: 36},
}

// bulkBarEnter lifts the floating bulk action bar smoothly into view from
// below the list when items are selected.
var bulkBarEnter = ui.ElementTransition{
	Duration: 180 * time.Millisecond,
	Enter:    &ui.Motion{Y: 10},
}

// barMotion moves a progress bar's fill to its new share and color.
var barMotion = ui.ElementTransition{Width: true, Colors: true, Animation: &ui.Smooth}

// sidebarMotion follows the rows moved by the expanding language group.
var sidebarMotion = ui.ElementTransition{Position: true, Colors: true, Shadows: true, Duration: 200 * time.Millisecond}

// indicatorSpring is a crisp spring for sliding tab and sidebar selection pills.
var indicatorSpring = ui.Animation{Spring: ui.SpringOptions{Duration: 240 * time.Millisecond, Bounce: 0.08}}

// canSlideIndicator reports whether track and active already have previous-frame
// layout geometry so the animated pill can paint behind active instead of on it.
func canSlideIndicator(track, active ui.Element) bool {
	tb := track.LayoutBounds()
	ab := active.LayoutBounds()
	return tb.W > 0 && tb.H > 0 && ab.W > 0 && ab.H > 0
}

// slidingIndicator places a single animated selection pill behind all siblings
// of track, tracking active's layout box across selection changes. borderInset
// compensates for track's border width because Absolute positions relative to
// track's padding box while LayoutBounds reports the border box.
func slidingIndicator(c *ui.Context, key string, track, active ui.Element, borderInset float32, style func(ui.Element)) {
	if !canSlideIndicator(track, active) {
		c.Invalidate()
		return
	}
	tb := track.LayoutBounds()
	ab := active.LayoutBounds()
	pill := ui.Box(c.Key(key+":pill")).
		Absolute().
		Left(ab.X-tb.X-borderInset).
		Top(ab.Y-tb.Y-borderInset).
		Size(ab.W, ab.H).
		ZIndex(-1).
		Transition(ui.ElementTransition{
			Position:  true,
			Size:      true,
			Colors:    true,
			Shadows:   true,
			Animation: &indicatorSpring,
		})
	style(pill)
}

// spinIcon is an icon that turns while spinning is true, as the refresh
// icon of something being read or checked; still otherwise.
func spinIcon(c *ui.Context, name string, size float32, color ui.Color, spinning bool) {
	box := ui.Box(c).Size(size, size).Shrink(0).Center()
	if spinning {
		const turn = 900 * time.Millisecond
		box.Rotate(float32(c.Now().UnixNano()%int64(turn)) / float32(turn) * 360)
		c.Invalidate()
	}
	box.Children(func() {
		ic := ui.Icon(c, Icon(name)).Size(size, size)
		if color.A > 0 {
			ic.TextColor(color)
		}
	})
}
