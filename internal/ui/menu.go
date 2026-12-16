package ui

import (
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var (
	// menuMotion animates dropdown menus, selects, and popovers gently into and
	// out of view, flipping direction when the popup opens above its anchor.
	menuMotion = s.Of(
		ui.Animate(&ui.Transition{
			Opacity:      true,
			Pose:         true,
			Animation:    ui.Animation{Duration: 150 * time.Millisecond, Ease: ui.EaseOut},
			ExitDuration: 95 * time.Millisecond,
			Flip:         true,
		}),
		s.Enter(s.Opacity(0), s.Y(-6), s.Scale(0.98), s.Blur(3)),
		s.Exit(s.Opacity(0), s.Y(-4), s.Scale(0.98), s.Blur(2)),
	)

	menuPanelStyle = s.Of(
		s.Background(colorMenuBg),
		s.Radius(12),
		s.Padding(6),
		s.BorderWidth(1),
		s.BorderColor(colorMenuBorder),
		s.Shadow(
			s.BoxShadow{Y: 12, Blur: 32, Spread: -4, Color: colorMenuShadowFar},
			s.BoxShadow{Y: 2, Blur: 8, Color: colorMenuShadowNear},
		),
		menuMotion,
	)

	menuItemNormalStyle = s.Of(
		s.Padding(6, 10),
		s.Radius(7),
		s.Gap(8),
		s.Hover(s.Background(colorMenuHoverBg), s.TextColor(s.Palette.Text)),
		s.Focused(s.Background(colorMenuHoverBg), s.TextColor(s.Palette.Text)),
	)

	selectTriggerStyle = s.Of(
		s.Height(controlHeight),
		s.Padding(0, 10),
		s.Radius(8),
		s.Gap(6),
		s.Background(s.Palette.Surface),
		s.Hover(s.Background(s.Palette.SurfaceHover)),
		s.BorderWidth(1),
		s.BorderColor(pal.ControlBorder),
		s.Align(s.Center),
		s.Justify(s.SpaceBetween),
		s.MinWidth(100),
		colorFade,
	)

	selectOptionStyle = s.Of(
		s.MinHeight(controlHeight),
		s.Padding(5, 10),
		s.Radius(7),
		s.Gap(8),
		s.Align(s.Center),
		s.Justify(s.SpaceBetween),
		s.Focused(s.Background(colorMenuHoverBg)),
		s.Hover(s.Background(colorMenuHoverBg)),
	)
)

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

// dangerItem marks a destructive menu item with Danger styling.
func dangerItem(it *ui.MenuItem) *ui.MenuItem {
	return it.Danger()
}

// brandMenuItemContent renders a menu row with a brand logo, title, and optional
// subtitle. Title and subtitle inherit the row's TextColor so they stay legible
// both on Hearth's neutral hover/focus background and on MyGo's Accent highlight
// when a submenu stays open.
func brandMenuItemContent(item *ui.MenuItem, iconID, title, subtitle string) {
	item.Content(func(mc ui.MenuItemContent) {
		ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
			logoBox := ui.Box().Style(
				s.Width(20), s.Height(20), s.Radius(5),
				s.Background(s.Palette.Surface),
				s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
			)
			if mc.Disabled {
				logoBox.Style(s.Opacity(0.45))
			}
			logoBox.Children(func() {
				iconOrLogo("brand/"+iconID, 15, s.Palette.TextMuted)
			})
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
				titleEl := ui.Text(title).Style(s.SingleLine(true))
				if mc.Disabled {
					titleEl.Style(s.TextColor(pal.TextFaint))
				}
				if subtitle != "" {
					subEl := ui.Text(subtitle).Style(s.FontSize(11), s.Opacity(0.72), s.SingleLine(true))
					if mc.Disabled {
						subEl.Style(s.TextColor(pal.TextFaint))
					}
				}
			})
		})
	})
}

func menuButtonOptions(base ...ui.PopoverMenuButtonOptions) ui.PopoverMenuButtonOptions {
	var o ui.PopoverMenuButtonOptions
	if len(base) > 0 {
		o = base[0]
	}
	o.Panel = s.Of(menuPanelStyle, o.Panel)
	o.Item = s.Of(menuItemNormalStyle, o.Item)
	return o
}

// rowMenu attaches Hearth's airy animated popover menu aligned to the right
// edge of a row overflow (⋯) or top-right action button.
func rowMenu(trigger ui.Element, build func(*ui.Menu)) ui.Element {
	return dropdownMenu(trigger, build, ui.PopoverMenuButtonOptions{
		Placement: ui.Placement{Side: ui.SideBottom, Align: s.End},
	})
}

// dropdownMenu attaches Hearth's airy animated popover menu to any trigger
// button, defaulting to start-aligned below the trigger.
func dropdownMenu(trigger ui.Element, build func(*ui.Menu), opts ...ui.PopoverMenuButtonOptions) ui.Element {
	return trigger.PopoverMenuButton(build, menuButtonOptions(opts...))
}

// contextMenu attaches Hearth's airy animated right-click menu to target.
func contextMenu(target ui.Element, build func(*ui.Menu)) ui.Element {
	return target.PopoverMenu(func(m *ui.Menu) {
		m.Style(menuPanelStyle)
		m.ItemStyle(menuItemNormalStyle)
		build(m)
	})
}

// styledPopover renders a floating custom popover with the same card chrome
// and animation as menus and selects. Note: menuPanelStyle already applies 6px
// outer padding, so callers should not add a second 6px wrapper inside.
func styledPopover(anchor ui.Element, open *ui.Signal[bool], fn func(), place ...ui.Placement) {
	ui.PopoverBase(anchor, open, func(panel ui.Element) {
		panel.Style(
			menuPanelStyle,
			s.Margin(4, 0, 0, 0),
			s.MinWidth(anchor.Bounds().W),
		)
		fn()
	}, place...)
}

// switcherPopoverItem renders a unified selectable row inside a styledPopover
// context/profile/host switcher: 7x10 padding, 8px radius, pal.ActiveRow when
// active, unified colorMenuHoverBg hover, and a trailing 13px Accent check.
func switcherPopoverItem(key, label string, active bool, onClick func(), content func()) ui.Element {
	btn := ui.ButtonBase().Key(key).Label(label).Style(
		s.Direction(s.Horizontal),
		s.Width(s.Fill),
		s.Gap(8),
		s.Padding(7, 10),
		s.Radius(8),
		s.Align(s.Center),
		s.Justify(s.Start),
		s.When(active, s.Background(pal.ActiveRow)),
		s.Hover(s.Background(colorMenuHoverBg)),
		colorFade,
	).OnClick(onClick)
	return btn.Children(func() {
		content()
		if active {
			ui.Icon(Icon("check")).Style(s.Width(13), s.Height(13), s.TextColor(Accent), s.NoShrink(true))
		}
	})
}

// styledSelect is a drop-in replacement for ui.Select whose dropdown panel
// shares Hearth's airy menu chrome, subtle neutral hover, checkmark on the
// active choice, and smooth enter/exit motion.
func styledSelect[V ui.ListValue[string]](selected *ui.Signal[string], options V) ui.Element {
	return styledSelectPrefixed("", selected, options)
}

// styledSelectPrefixed renders a styledSelect with an optional muted prefix
// shown only on the trigger button (e.g. "Project: All"), keeping the dropdown
// menu options clean ("All", "hearth", ...).
func styledSelectPrefixed[V ui.ListValue[string]](prefix string, selected *ui.Signal[string], options V) ui.Element {
	return styledSelectWith(prefix, selected, options, nil)
}

func readStringList[V ui.ListValue[string]](v V) []string {
	switch x := any(v).(type) {
	case []string:
		return x
	case func() []string:
		return x()
	case *ui.Signal[[]string]:
		return x.Peek()
	case *ui.Memo[[]string]:
		return ui.Untrack(x.Get)
	default:
		return nil
	}
}

// styledSelectWith renders a styledSelect where decorate optionally maps each
// option value to a leading icon key ("brand/<slug>" or "lucide/<name>") and a
// human-readable label for both the trigger and dropdown items.
func styledSelectWith[V ui.ListValue[string]](prefix string, selected *ui.Signal[string], options V, decorate func(opt string) (iconKey, label string)) ui.Element {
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
	sel := ui.SelectBase(selected)
	b := sel.Trigger.Style(selectTriggerStyle)
	b.Label(func() string {
		cur := selected.Get()
		_, curLabel := resolve(cur)
		if prefix != "" {
			return strings.TrimSpace(prefix + " " + curLabel)
		}
		return curLabel
	})
	b.Children(func() {
		ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Grow(1), s.MinWidth(0)).Children(func() {
			if prefix != "" {
				ui.Text(prefix).Style(s.TextColor(pal.TextFaint), s.SingleLine(true), s.NoShrink(true))
			}
			if decorate != nil {
				ui.Dynamic(func() {
					curIcon, _ := resolve(selected.Get())
					if curIcon != "" {
						ui.Box().Style(s.Width(16), s.Height(16), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true)).Children(func() {
							iconOrLogo(curIcon, 15, s.Palette.TextMuted)
						})
					}
				})
			}
			clipped(func() string {
				_, lbl := resolve(selected.Get())
				return lbl
			}).Style(s.TextColor(s.Palette.Text), s.Grow(1), s.MinWidth(0))
		})
		ui.Icon(Icon("chevron-down")).Style(s.Width(13), s.Height(13), s.TextColor(pal.TextFaint), s.NoShrink(true))
	})
	sel.Popup(func(panel ui.Element) {
		panel.Style(
			menuPanelStyle,
			s.Margin(4, 0, 0, 0),
			s.MinWidth(b.Bounds().W),
		)
		ui.ScrollView().Style(s.MaxHeight(308)).Children(func() {
			for _, opt := range readStringList(options) {
				optIcon, optLabel := resolve(opt)
				chosen := func() bool { return selected.Get() == opt }
				item := sel.Item(opt).Style(selectOptionStyle)
				item.Children(func() {
					ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Grow(1), s.MinWidth(0)).Children(func() {
						if optIcon != "" {
							ui.Box().Style(s.Width(16), s.Height(16), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true)).Children(func() {
								iconOrLogo(optIcon, 15, s.Palette.TextMuted)
							})
						}
						ui.Text(optLabel).Style(
							s.TextColor(s.Palette.Text),
							s.SingleLine(true),
							s.Grow(1),
							s.MinWidth(0),
							s.When(chosen, s.FontWeight(500)),
						)
					})
					ui.Show(chosen, func() {
						ui.Icon(Icon("check")).Style(s.Width(13), s.Height(13), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
					})
				})
			}
		})
	})
	return b
}
