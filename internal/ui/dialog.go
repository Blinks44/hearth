package ui

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/locales"
)

const (
	dialogRadius  = 14
	dialogPadX    = 20
	dialogTitlePx = 16
)

var (
	dialogBackdropMotion = s.Of(
		ui.Animate(&ui.Transition{
			Opacity:      true,
			Animation:    ui.Animation{Duration: 170 * time.Millisecond, Ease: ui.EaseOut},
			ExitDuration: 110 * time.Millisecond,
		}),
		s.Enter(s.Opacity(0)),
		s.Exit(s.Opacity(0)),
	)

	dialogPanelMotion = s.Of(
		ui.Animate(&ui.Transition{
			Opacity:      true,
			Pose:         true,
			Animation:    ui.Animation{Duration: 170 * time.Millisecond, Ease: ui.EaseOut},
			ExitDuration: 110 * time.Millisecond,
		}),
		s.Enter(s.Opacity(0), s.Scale(0.97), s.Y(6), s.Blur(4)),
		s.Exit(s.Opacity(0), s.Scale(0.98), s.Y(4), s.Blur(3)),
	)

	dialogPanelBaseStyle = s.Of(
		s.Radius(dialogRadius),
		s.Overflow(s.Clip),
		s.Background(s.Palette.Background),
		s.BorderWidth(1),
		s.BorderColor(pal.Divider),
		s.Shadow(
			s.BoxShadow{Y: 18, Blur: 48, Spread: -4, Color: colorDialogShadFar},
			s.BoxShadow{Y: 4, Blur: 12, Color: colorDialogShadNear},
		),
		dialogPanelMotion,
	)

	dialogCloseBtnStyle = s.Of(
		s.Width(controlHeight), s.Height(controlHeight), s.Padding(0),
		s.Radius(8), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
		s.Background(pal.Subtle),
		s.TextColor(s.Palette.TextMuted),
		s.Hover(s.Background(pal.Muted), s.TextColor(s.Palette.Text)),
		colorFade,
	)

	dialogHeaderStyle = s.Of(
		s.Padding(16, dialogPadX, 14, dialogPadX),
		s.Gap(12), s.Align(s.Center), s.Width(s.Fill),
		s.BorderWidth(0, 0, 1, 0), s.BorderColor(pal.Line),
	)

	dialogFooterStyle = s.Of(
		s.Padding(12, dialogPadX),
		s.Gap(actionButtonGap), s.Align(s.Center), s.Justify(s.End),
		s.BorderWidth(1, 0, 0, 0), s.BorderColor(pal.Line),
	)
)

// dialogBase renders a modal dialog while open is true. In MyGo 1.0, giving the
// panel Enter/Exit transitions automatically fades the backdrop in and out with
// it.
func dialogBase(open *ui.Signal[bool], content func(backdrop, panel ui.Element)) {
	ui.DialogBase(open, func(backdrop, panel ui.Element) {
		backdrop.Style(s.Background(colorDialogBackdrop), dialogBackdropMotion)
		content(backdrop, panel)
	})
}

// styleDialogPanel applies Hearth's unified modal backdrop, rounded surface,
// hairline border, layered warm shadow, and enter/exit blur+scale motion to a
// dialogBase pair.
func styleDialogPanel(backdrop, panel ui.Element, width float32) {
	backdrop.Style(s.Background(colorDialogBackdrop), dialogBackdropMotion)
	panel.Style(dialogPanelBaseStyle, s.Width(width))
}

// dialogCloseButton renders Hearth's standard 28x28 modal close button
// (filled pal.Subtle at rest, pal.Muted on hover, 13px "x" icon).
func dialogCloseButton(key, label string, onClose func()) ui.Element {
	if label == "" {
		label = locales.OpClose()
	}
	b := ui.ButtonBase().Key(key).
		Label(label).Tooltip(label).OnClick(onClose).
		Style(dialogCloseBtnStyle)
	b.Children(func() {
		ui.Icon(Icon("x")).Style(s.Width(14), s.Height(14))
	})
	return b
}

// dialogHeader renders Hearth's unified modal header bar: 16px semibold title,
// optional muted 12px subtitle, optional right-aligned 28x28 close button, and
// a 1px bottom hairline divider.
func dialogHeader(title, subtitle, closeKey string, onClose func()) {
	dialogHeaderColored(title, subtitle, s.Palette.Text, closeKey, onClose)
}

// dialogHeaderColored is dialogHeader with a custom title color (for example,
// Danger red on destructive confirmation dialogs).
func dialogHeaderColored(title, subtitle string, titleColor s.Color, closeKey string, onClose func()) {
	ui.Row().Style(dialogHeaderStyle).Children(func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			ui.Text(title).Style(s.FontSize(dialogTitlePx), s.FontWeight(600), s.TextColor(titleColor))
			if subtitle != "" {
				ui.Text(subtitle).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			}
		})
		if onClose != nil {
			dialogCloseButton(closeKey, locales.OpClose(), onClose)
		}
	})
}

// dialogFooter renders Hearth's unified modal footer bar with a 1px top
// hairline and standard actionButtonGap (8px) spacing.
func dialogFooter(fn func()) {
	ui.Row().Style(dialogFooterStyle).Children(fn)
}
