package ui

import (
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// menuMotion animates dropdown menus, selects, and popovers gently into and
// out of view, flipping direction when the popup opens above its anchor.
var menuMotion = ui.ElementTransition{
	Duration:     150 * time.Millisecond,
	ExitDuration: 95 * time.Millisecond,
	Enter:        &ui.Motion{Y: -6, Scale: 0.98, Flip: true},
	Exit:         &ui.Motion{Y: -4, Scale: 0.98, Flip: true},
}

var (
	menuIconsMu sync.Mutex
	menuIcons   = map[string]ui.MenuIcon{}
)

// menuIcon returns a cached monochrome template MenuIcon built from Hearth's
// embedded Lucide SVG set so menus share the same iconography as table rows.
func menuIcon(name string) ui.MenuIcon {
	menuIconsMu.Lock()
	defer menuIconsMu.Unlock()
	if ic, ok := menuIcons[name]; ok {
		return ic
	}
	ic, err := mygo.NewMenuIconSVG(Icon(name), true)
	if err != nil {
		return nil
	}
	menuIcons[name] = ic
	return ic
}

// menuDangerHighlighted is set during a menu build pass when a destructive item
// marked via dangerItem is highlighted, letting withMenuTheme switch the menu
// theme's highlight fill to Palette.DangerSoft for that pass. menuDangerMu
// serializes concurrent build passes (e.g. parallel ui.NewTester runs).
var (
	menuDangerMu          sync.Mutex
	menuDangerHighlighted bool
)

// dangerItem marks a destructive menu item with Danger styling and records when
// it is highlighted so the menu draws a soft red hover fill with red text/icon.
func dangerItem(it *ui.MenuItem) *ui.MenuItem {
	it.Danger()
	if it.Highlighted() {
		menuDangerHighlighted = true
	}
	return it
}

// menuHoverBg returns the unified neutral hover fill for rows inside floating
// menus, selects, and popovers across light and dark themes.
func menuHoverBg(t *ui.Theme) ui.Color {
	pal := Colors(t)
	if t.Dark {
		return pal.Muted
	}
	return pal.Subtle
}

// menuTheme returns a shallow theme copy for floating menus where item hover
// uses a quiet neutral tint instead of the brand terracotta accent, and Danger
// red clears WCAG 4.5:1 contrast on both neutral and DangerSoft hover fills so
// MyGo keeps destructive text and template icons red even when highlighted.
func menuTheme(orig *ui.Theme) *ui.Theme {
	pal := Colors(orig)
	mt := *orig
	mt.Accent = menuHoverBg(orig)
	mt.AccentText = orig.Text
	mt.SurfaceHover = pal.Subtle
	mt.Border = pal.Divider
	mt.Danger = ui.Hex("#C53028")
	if orig.Dark {
		mt.Background = pal.Sidebar
		mt.Border = pal.ControlBorder
		mt.Danger = pal.DangerText
	}
	return &mt
}

// styleMenuPanel applies Hearth's airy floating card chrome and motion to any
// menu, select, or popover panel.
func styleMenuPanel(t *ui.Theme, panel ui.Element) {
	pal := Colors(t)
	bg, border := t.Background, pal.Divider
	if t.Dark {
		bg, border = pal.Sidebar, pal.ControlBorder
	}
	panel.Background(bg).Radius(12).Padding(6).Border(1, border).NoShadow().Transition(menuMotion)
	if t.Dark {
		panel.Shadow(0, 14, 36, -4, ui.RGBA(0, 0, 0, 0.48)).
			Shadow(0, 2, 10, 0, ui.RGBA(0, 0, 0, 0.25))
	} else {
		panel.Shadow(0, 12, 32, -4, ui.RGBA(0x1D, 0x1B, 0x18, 0.14)).
			Shadow(0, 2, 8, 0, ui.RGBA(0x1D, 0x1B, 0x18, 0.05))
	}
}

func styleMenuItem(item ui.Element) {
	item.Padding(6, 10).Radius(7).Gap(8)
}

func menuButtonOptions(t *ui.Theme, base ...ui.PopoverMenuButtonOptions) ui.PopoverMenuButtonOptions {
	var o ui.PopoverMenuButtonOptions
	if len(base) > 0 {
		o = base[0]
	}
	prevPanel, prevItem := o.Panel, o.Item
	o.Panel = func(panel ui.Element) {
		styleMenuPanel(t, panel)
		if prevPanel != nil {
			prevPanel(panel)
		}
	}
	o.Item = func(item ui.Element) {
		styleMenuItem(item)
		if prevItem != nil {
			prevItem(item)
		}
	}
	return o
}

// rowMenu attaches Hearth's airy animated popover menu aligned to the right
// edge of a row overflow (⋯) or top-right action button.
func rowMenu(c *ui.Context, trigger ui.Element, build func(*ui.Menu)) ui.Element {
	return dropdownMenu(c, trigger, build, ui.PopoverMenuButtonOptions{
		At:   ui.AnchorBottomEnd,
		Self: ui.AnchorTopEnd,
	})
}

// withMenuTheme temporarily scopes c.Theme() to Hearth's quiet neutral menu
// theme while building a PopoverMenu or PopoverMenuButton. Unlike
// Context.SetTheme, ui.Themed does not mutate the window root background, so
// macOS sidebar vibrancy and transparent tray popovers stay intact.
func withMenuTheme(c *ui.Context, build func(*ui.Menu), fn func(orig *ui.Theme, wrapped func(*ui.Menu)) ui.Element) ui.Element {
	orig := c.Theme()
	mt := menuTheme(orig)
	pal := Colors(orig)
	neutralAccent := mt.Accent
	wrapped := func(m *ui.Menu) {
		menuDangerMu.Lock()
		defer menuDangerMu.Unlock()
		menuDangerHighlighted = false
		build(m)
		if menuDangerHighlighted {
			mt.Accent = pal.DangerSoft
		} else {
			mt.Accent = neutralAccent
		}
	}
	var out ui.Element
	ui.Themed(c, mt).Hidden(true).Children(func() {
		out = fn(orig, wrapped)
	})
	return out
}

// dropdownMenu attaches Hearth's airy animated popover menu to any trigger
// button, defaulting to start-aligned below the trigger.
func dropdownMenu(c *ui.Context, trigger ui.Element, build func(*ui.Menu), opts ...ui.PopoverMenuButtonOptions) ui.Element {
	return withMenuTheme(c, build, func(orig *ui.Theme, wrapped func(*ui.Menu)) ui.Element {
		return trigger.PopoverMenuButton(wrapped, menuButtonOptions(orig, opts...))
	})
}

// contextMenu attaches Hearth's airy animated right-click menu to target.
func contextMenu(c *ui.Context, target ui.Element, build func(*ui.Menu)) ui.Element {
	return withMenuTheme(c, build, func(orig *ui.Theme, wrapped func(*ui.Menu)) ui.Element {
		return target.PopoverMenu(wrapped, ui.PopoverMenuOptions{
			Panel: func(panel ui.Element) { styleMenuPanel(orig, panel) },
			Item:  styleMenuItem,
		})
	})
}

// styledPopover renders a floating custom popover with the same card chrome
// and animation as menus and selects.
func styledPopover(c *ui.Context, anchor ui.Element, open *bool, fn func()) ui.Element {
	t := c.Theme()
	return ui.PopoverBase(c, anchor, open, func(panel ui.Element) {
		panel.Margin(4, 0, 0, 0).MinWidth(anchor.Bounds().W)
		styleMenuPanel(t, panel)
		fn()
	})
}

// styledSelect is a drop-in replacement for ui.Select whose dropdown panel
// shares Hearth's airy menu chrome, subtle neutral hover, checkmark on the
// active choice, and smooth enter/exit motion.
func styledSelect(c *ui.Context, selected *string, options []string) ui.Element {
	return styledSelectPrefixed(c, "", selected, options)
}

// styledSelectPrefixed renders a styledSelect with an optional muted prefix
// shown only on the trigger button (e.g. "Project: All"), keeping the dropdown
// menu options clean ("All", "hearth", ...).
func styledSelectPrefixed(c *ui.Context, prefix string, selected *string, options []string) ui.Element {
	return styledSelectWith(c, prefix, selected, options, nil)
}

// styledSelectWith renders a styledSelect where decorate optionally maps each
// option value to a leading icon key ("brand/<slug>" or "lucide/<name>") and a
// human-readable label for both the trigger and dropdown items.
func styledSelectWith(c *ui.Context, prefix string, selected *string, options []string, decorate func(opt string) (iconKey, label string)) ui.Element {
	t := c.Theme()
	pal := Colors(t)
	resolve := func(opt string) (string, string) {
		if decorate == nil {
			return "", opt
		}
		iconKey, label := decorate(opt)
		if label == "" {
			label = opt
		}
		return iconKey, label
	}
	sel := ui.SelectBase(c, selected)
	b := sel.Trigger
	bg := t.Background
	if b.Hovered() && !b.IsDisabled() {
		bg = pal.Subtle
	}
	b.Height(controlHeight).Padding(0, 10).Radius(8).Gap(6).
		Background(bg).Border(1, pal.ControlBorder).
		AlignItems(ui.Center).Justify(ui.SpaceBetween).MinWidth(100)
	curIcon, curLabel := resolve(*selected)
	if prefix != "" {
		b.Label(strings.TrimSpace(prefix + " " + curLabel))
	} else if curLabel != *selected {
		b.Label(curLabel)
	}
	b.Children(func() {
		ui.Row(c).Gap(6).AlignItems(ui.Center).Grow(1).MinWidth(0).Children(func() {
			if prefix != "" {
				ui.Text(c, prefix).TextColor(pal.TextFaint).SingleLine().Shrink(0)
			}
			if curIcon != "" {
				ui.Box(c).Size(16, 16).Center().Shrink(0).Children(func() {
					iconOrLogo(c, curIcon, 15, t.TextMuted)
				})
			}
			clipped(c, curLabel).TextColor(t.Text).Grow(1).MinWidth(0)
		})
		ui.Icon(c, Icon("chevron-down")).Size(13, 13).TextColor(pal.TextFaint).Shrink(0)
	})
	hoverBg := menuHoverBg(t)
	sel.Popup(func(panel ui.Element) {
		panel.Margin(4, 0, 0, 0).MinWidth(b.Bounds().W)
		styleMenuPanel(t, panel)
		ui.Scroll(c).MaxHeight(308).Children(func() {
			for _, opt := range options {
				chosen := opt == *selected
				optIcon, optLabel := resolve(opt)
				item := sel.Item(opt).MinHeight(controlHeight).Padding(5, 10).Radius(7).Gap(8).
					AlignItems(ui.Center).Justify(ui.SpaceBetween)
				if item.Highlighted() {
					item.Background(hoverBg)
				}
				item.Children(func() {
					ui.Row(c).Gap(8).AlignItems(ui.Center).Grow(1).MinWidth(0).Children(func() {
						if optIcon != "" {
							ui.Box(c).Size(16, 16).Center().Shrink(0).Children(func() {
								iconOrLogo(c, optIcon, 15, t.TextMuted)
							})
						}
						txt := ui.Text(c, optLabel).TextColor(t.Text).SingleLine().Grow(1).MinWidth(0)
						if chosen {
							txt.FontWeight(500)
						}
					})
					if chosen {
						ui.Icon(c, Icon("check")).Size(13, 13).TextColor(t.TextMuted).Shrink(0)
					}
				})
			}
		})
	})
	return b
}
