package ui

import (
	"github.com/egoist/mygo/plugins/glass"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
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
