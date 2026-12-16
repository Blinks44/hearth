package ui

import (
	"strings"

	"github.com/egoist/mygo/plugins/glass"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Shared layout rhythm constants across pages and split panes.
const (
	pagePadX        float32 = 28
	pagePadBottom   float32 = 24
	sideColStandard float32 = 342
	sideColDetail   float32 = 422
)

var (
	islandChromeStyle = s.Of(
		s.Radius(12),
		s.Overflow(s.Clip),
		s.Background(s.Palette.Background),
		s.BorderWidth(1),
		s.BorderColor(pal.Divider),
	)

	islandFooterStyle = s.Of(
		s.NoShrink(true),
		s.BorderWidth(1, 0, 0, 0),
		s.BorderColor(pal.Line),
	)

	groupHeaderRowStyle = s.Of(
		s.Gap(8),
		s.Padding(0, 4),
		s.Align(s.Center),
	)

	groupCheckHeaderRowStyle = s.Of(
		s.Gap(10),
		s.Padding(0, 17),
		s.Align(s.Center),
	)

	groupHeaderTitleStyle = s.Of(
		s.FontSize(13.5),
		s.FontWeight(600),
		s.TextColor(s.Palette.Text),
		s.Grow(1),
		s.MinWidth(0),
		s.SingleLine(true),
	)

	subSectionHeaderStyle = s.Of(
		s.FontSize(10.5),
		s.FontWeight(600),
		s.TextColor(pal.TextFaint),
		s.SingleLine(true),
	)

	scrollEdgeTopStyle = s.Of(
		s.Position(s.Absolute),
		s.Top(0), s.Left(0), s.Right(0),
		s.Height(18),
	)
)

// scrollIsland renders a flat 12px-radius island whose border, rounded corners,
// and optional header/footer stay pinned to the viewport while only its inner
// body scrolls.
func scrollIsland(scrollKey string, header, body, footer func()) {
	scrollIslandSized(ui.Column().Style(s.Grow(1), s.MinWidth(0)), scrollKey, header, body, footer)
}

// scrollIslandSized applies the pinned-corner inner-scroll island chrome to an
// existing Column element so callers can control width/grow in split layouts.
func scrollIslandSized(el ui.Element, scrollKey string, header, body, footer func()) {
	el.Style(s.MinHeight(0), islandChromeStyle).Children(func() {
		if header != nil {
			ui.Column().Style(s.NoShrink(true)).Children(header)
		}
		ui.ScrollView().Key(scrollKey).Style(s.Grow(1), s.MinHeight(0)).Children(func() {
			ui.Column().Children(body)
		})
		if footer != nil {
			ui.Column().Style(islandFooterStyle).Children(footer)
		}
	})
}

// pageScrollState returns the persistent ScrollState for a page canvas scroll.
func (a *App) pageScrollState(key string) *ui.ScrollState {
	if a.pageScrolls == nil {
		a.pageScrolls = make(map[string]*ui.ScrollState)
	}
	st, ok := a.pageScrolls[key]
	if !ok {
		st = ui.NewScrollState()
		a.pageScrolls[key] = st
	}
	return st
}

// canvasScroll renders a scrollable dashboard/document canvas below a fixed
// page header or tab bar. A crisp 1px hairline and subtle scroll-edge dissolve
// appear once scrolled past Y=0 without shifting layout.
func (a *App) canvasScroll(key string, body func()) ui.Element {
	st := a.pageScrollState(key)
	scrolled := ui.NewMemo(func() bool { return st.Y() > 0.5 })
	return ui.Box().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0)).Children(func() {
		ui.ScrollView().Key(key).TrackScroll(st).Style(
			s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0),
			s.BorderWidth(1, 0, 0, 0),
			s.BorderColor(func() s.Color {
				if scrolled.Get() {
					return pal.Line
				}
				return s.Transparent
			}),
		).Children(body)
		ui.Show(scrolled.Get, func() {
			ui.Box().PassThrough(true).Style(scrollEdgeTopStyle).
				Material(glass.ScrollEdge{Background: pal.Canvas})
		})
	})
}

// groupIsland renders a standalone 12px-radius flat island for one group of
// rows inside a multi-island canvasScroll page.
func groupIsland(key string, body func()) {
	el := ui.Column().Style(islandChromeStyle)
	if key != "" {
		el.Key(key)
	}
	el.Children(body)
}

// groupSectionHeader renders the unified 13.5px semibold section/group header
// above an island (outside the white card surface, directly on Canvas).
func groupSectionHeader[V ui.StringValue](leading func(), title V, trailing func()) {
	ui.Row().Style(groupHeaderRowStyle).Children(func() {
		if leading != nil {
			leading()
		}
		ui.Text(title).Style(groupHeaderTitleStyle)
		if trailing != nil {
			trailing()
		}
	})
}

// titledGroupIsland renders a section/group header directly on Canvas above a
// 12px-radius white island so every group list and data table shares one
// consistent visual hierarchy.
func titledGroupIsland[V ui.StringValue](key string, leading func(), title V, trailing func(), body func()) {
	el := ui.Column().Style(s.Gap(6))
	if key != "" {
		el.Key(key)
	}
	el.Children(func() {
		groupSectionHeader(leading, title, trailing)
		groupIsland("", body)
	})
}

// titledCheckGroupIsland is titledGroupIsland with horizontal padding matching
// the 1px island border + 16px row padding so a leading group checkbox and
// trailing metrics align vertically with the rows inside the island.
func titledCheckGroupIsland[V ui.StringValue](key string, leading func(), title V, trailing func(), body func()) {
	el := ui.Column().Style(s.Gap(6))
	if key != "" {
		el.Key(key)
	}
	el.Children(func() {
		ui.Row().Style(groupCheckHeaderRowStyle).Children(func() {
			if leading != nil {
				leading()
			}
			ui.Text(title).Style(groupHeaderTitleStyle)
			if trailing != nil {
				trailing()
			}
		})
		groupIsland("", body)
	})
}

// subSectionHeader renders a 10.5px uppercase muted divider heading reserved
// strictly for sub-sections inside dialogs, popovers, and side inspector panels.
func subSectionHeader(title string) ui.Element {
	return ui.Text(strings.ToUpper(title)).Style(subSectionHeaderStyle)
}

// collapsibleSection renders a disclosure section headed directly on Canvas
// (matching groupSectionHeader) whose 12px island body expands and collapses
// as one unit with disclosureMotion.
func collapsibleSection[V ui.BoolValue](key, title, count string, expanded V, onToggle func(), body func()) {
	isExp := boolReader(expanded)
	ui.Column().Key(key).Style(s.Gap(6)).Children(func() {
		ui.ButtonBase().Key(key+"-toggle").Group().Label(title).Style(
			s.Direction(s.Horizontal), s.Width(s.Fill),
			s.Gap(6), s.Padding(4, 6), s.Radius(8),
			s.Align(s.Center),
			s.Hover(s.Background(pal.Muted.Alpha(0.55))),
			colorFade,
		).OnClick(onToggle).Children(func() {
			disclosureChevron(isExp, 13)
			ui.Text(title).Style(groupHeaderTitleStyle)
			if count != "" {
				ui.Text(count).Style(s.Font(FontMono), s.FontSize(11), s.TextColor(pal.TextFaint), s.NoShrink(true), s.SingleLine(true))
			}
		})
		ui.Show(isExp, func() {
			ui.Column().Style(disclosureMotion).Children(func() {
				groupIsland("", body)
			})
		})
	})
}

// emptyStateCard renders a unified centered empty-state island with a subtle
// icon tile, semibold title, muted guidance copy, and optional action row.
func emptyStateCard(key, iconName, title, hint string, actions func()) {
	groupIsland(key, func() {
		ui.Column().Style(s.Padding(28, 24), s.Gap(10), s.Align(s.Center)).Children(func() {
			ui.Box().Style(
				s.Width(40), s.Height(40), s.Radius(10), s.NoShrink(true),
				s.Background(pal.Subtle), s.BorderWidth(1), s.BorderColor(pal.Line),
				s.Align(s.Center), s.Justify(s.Center),
			).Children(func() {
				ui.Icon(Icon(iconName)).Style(s.Width(18), s.Height(18), s.TextColor(pal.TextFaint))
			})
			if title != "" {
				ui.Text(title).Style(s.FontSize(14), s.FontWeight(600))
			}
			if hint != "" {
				ui.Text(hint).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.TextAlign(s.Center), s.MaxWidth(440))
			}
			if actions != nil {
				ui.Row().Style(s.Gap(8), s.Margin(4, 0, 0, 0)).Children(actions)
			}
		})
	})
}
