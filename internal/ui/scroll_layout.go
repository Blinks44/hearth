package ui

import "github.com/egoist/mygo/ui"

// scrollIsland renders a flat 12px-radius island whose border, rounded corners,
// and optional header/footer stay pinned to the viewport while only its inner
// body scrolls.
func scrollIsland(c *ui.Context, scrollKey string, header, body, footer func()) {
	scrollIslandSized(c, ui.Column(c).Grow(1).MinWidth(0), scrollKey, header, body, footer)
}

// scrollIslandSized applies the pinned-corner inner-scroll island chrome to an
// existing Column element so callers can control width/grow in split layouts.
func scrollIslandSized(c *ui.Context, el ui.Element, scrollKey string, header, body, footer func()) {
	t := c.Theme()
	pal := Colors(t)
	el.MinHeight(0).Radius(12).Clip().Background(t.Background).
		BorderWidth(1).BorderColor(pal.Divider).Children(func() {
		if header != nil {
			ui.Column(c).Shrink(0).Children(header)
		}
		ui.Scroll(c.Key(scrollKey)).Grow(1).MinHeight(0).Children(func() {
			ui.Column(c).Children(body)
		})
		if footer != nil {
			ui.Column(c).Shrink(0).BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).Children(footer)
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
		st = &ui.ScrollState{}
		a.pageScrolls[key] = st
	}
	return st
}

// canvasScroll renders a scrollable dashboard/document canvas below a fixed
// page header or tab bar. A crisp 1px hairline appears at the top edge once
// scrolled past Y=0 without shifting layout.
func (a *App) canvasScroll(c *ui.Context, key string, body func()) ui.Element {
	pal := Colors(c.Theme())
	st := a.pageScrollState(key)
	topBorder := ui.Transparent
	if st.Y > 0.5 {
		topBorder = pal.Line
	}
	return ui.Scroll(c.Key(key)).TrackScroll(st).Grow(1).MinHeight(0).
		BorderWidth(1, 0, 0, 0).BorderColor(topBorder).Children(body)
}

// groupIsland renders a standalone 12px-radius flat island for one group of
// rows inside a multi-island canvasScroll page.
func groupIsland(c *ui.Context, key string, body func()) {
	t := c.Theme()
	pal := Colors(t)
	ctx := c
	if key != "" {
		ctx = c.Key(key)
	}
	ui.Column(ctx).Radius(12).Clip().Background(t.Background).
		BorderWidth(1).BorderColor(pal.Divider).Children(body)
}

// groupIslandHeader renders the unified 13.5px semibold group card header
// (optional leading control/icon, title, optional trailing metrics/actions)
// separated from the rows below by a 1px hairline.
func groupIslandHeader(c *ui.Context, leading func(), title string, trailing func()) {
	t := c.Theme()
	pal := Colors(t)
	ui.Row(c).Gap(10).Padding(11, 16, 10, 16).AlignItems(ui.Center).
		Background(t.Background).BorderWidth(0, 0, 1, 0).BorderColor(pal.Line).Children(func() {
		if leading != nil {
			leading()
		}
		ui.Text(c, title).FontSize(13.5).FontWeight(600).TextColor(t.Text).Grow(1).MinWidth(0).SingleLine()
		if trailing != nil {
			trailing()
		}
	})
}
