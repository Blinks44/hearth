package ui

import (
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/locales"
)

const (
	dialogRadius  = 14
	dialogPadX    = 20
	dialogTitlePx = 16
)

// dialogBase fades the backdrop and its panel together. Only appearance
// animates; content changes and window resizing keep their normal layout.
func dialogBase(c *ui.Context, open *bool, content func(backdrop, panel ui.Element)) ui.Element {
	return ui.DialogBase(c, open, func(backdrop, panel ui.Element) {
		backdrop.Transition(ui.ElementTransition{
			Duration:     160 * time.Millisecond,
			ExitDuration: 100 * time.Millisecond,
			Colors:       true,
			Enter:        &ui.Motion{},
			Exit:         &ui.Motion{},
		})
		content(backdrop, panel)
	})
}

// styleDialogPanel applies Hearth's unified modal backdrop, rounded surface,
// hairline border, and layered warm shadow to a dialogBase pair.
func styleDialogPanel(backdrop, panel ui.Element, t *ui.Theme, width float32) {
	pal := Colors(t)
	if t.Dark {
		backdrop.Background(ui.RGBA(0, 0, 0, 0.48))
		panel.Width(width).Radius(dialogRadius).Clip().Background(t.Background).
			BorderWidth(1).BorderColor(pal.Divider).
			Shadow(0, 18, 48, -4, ui.RGBA(0, 0, 0, 0.52)).
			Shadow(0, 4, 12, 0, ui.RGBA(0, 0, 0, 0.28))
	} else {
		backdrop.Background(ui.RGBA(0, 0, 0, 0.25))
		panel.Width(width).Radius(dialogRadius).Clip().Background(t.Background).
			BorderWidth(1).BorderColor(pal.Divider).
			Shadow(0, 18, 48, -4, ui.RGBA(0x1D, 0x1B, 0x18, 0.18)).
			Shadow(0, 4, 12, 0, ui.RGBA(0x1D, 0x1B, 0x18, 0.06))
	}
}

// dialogCloseButton renders Hearth's standard 28x28 modal close button
// (filled pal.Subtle at rest, pal.Muted on hover, 13px "x" icon).
func dialogCloseButton(c *ui.Context, key, label string, onClose func()) ui.Element {
	t := c.Theme()
	pal := Colors(t)
	if label == "" {
		label = locales.OpClose()
	}
	b := ui.ButtonBase(c.Key(key)).Size(controlHeight, controlHeight).Radius(8).Center().Shrink(0).
		Label(label).Tooltip(label).OnClick(onClose)
	fg := t.TextMuted
	if b.Hovered() {
		b.Background(pal.Muted)
		fg = t.Text
	} else {
		b.Background(pal.Subtle)
	}
	b.Children(func() {
		ui.Icon(c, Icon("x")).Size(13, 13).TextColor(fg)
	})
	return b
}

// dialogHeader renders Hearth's unified modal header bar: 16px semibold title,
// optional muted 12px subtitle, optional right-aligned 28x28 close button, and
// a 1px bottom hairline divider.
func dialogHeader(c *ui.Context, title, subtitle, closeKey string, onClose func()) {
	dialogHeaderColored(c, title, subtitle, c.Theme().Text, closeKey, onClose)
}

// dialogHeaderColored is dialogHeader with a custom title color (for example,
// Danger red on destructive confirmation dialogs).
func dialogHeaderColored(c *ui.Context, title, subtitle string, titleColor ui.Color, closeKey string, onClose func()) {
	t := c.Theme()
	pal := Colors(t)
	ui.Row(c).Padding(16, dialogPadX, 14, dialogPadX).Gap(12).AlignItems(ui.Center).FillWidth().
		BorderWidth(0, 0, 1, 0).BorderColor(pal.Line).Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			ui.Text(c, title).FontSize(dialogTitlePx).FontWeight(600).TextColor(titleColor)
			if subtitle != "" {
				ui.Text(c, subtitle).FontSize(12).TextColor(t.TextMuted).Wrap()
			}
		})
		if onClose != nil {
			dialogCloseButton(c, closeKey, locales.OpClose(), onClose)
		}
	})
}

// dialogFooter renders Hearth's unified modal footer bar with a 1px top
// hairline and standard actionButtonGap (8px) spacing.
func dialogFooter(c *ui.Context, fn func()) {
	pal := Colors(c.Theme())
	ui.Row(c).Padding(12, dialogPadX).Gap(actionButtonGap).AlignItems(ui.Center).Justify(ui.End).
		BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).Children(fn)
}
