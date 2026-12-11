package ui

import (
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/locales"
)

// compactWorkloadTracks are shared by Pods and Deployments when the detail
// pane is open alongside the list.
var compactWorkloadTracks = []ui.Track{ui.Fr(1), ui.Fixed(22)}

func resourceGrid(row ui.Element, tracks []ui.Track) ui.Element {
	return row.Grid().ColumnTracks(tracks...).Gap(10).AlignItems(ui.Center)
}

func resourceHead(c *ui.Context, tracks []ui.Track, headers ...string) {
	workloadHead(c, tracks, nil, headers...)
}

func workloadHead(c *ui.Context, tracks []ui.Track, check func(), headers ...string) {
	t := c.Theme()
	pal := Colors(t)
	resourceGrid(ui.Box(c), tracks).Padding(9, 16).Background(t.Background).
		BorderWidth(0, 0, 1, 0).BorderColor(pal.Line).Children(func() {
		if check != nil {
			check()
		}
		for _, header := range headers {
			ui.Text(c, strings.ToUpper(header)).FontSize(10.5).FontWeight(600).TextColor(pal.TextFaint).SingleLine()
		}
	})
}

// The checkbox and row button are siblings so assistive technology can
// reach both actions.
func workloadSelectionRow(c *ui.Context, line ui.Color) ui.Element {
	return ui.Row(c).Gap(10).Padding(0, 16).AlignItems(ui.Stretch).
		BorderWidth(0, 0, 1, 0).BorderColor(line)
}

func workloadStatus(c *ui.Context, label string, bg, fg ui.Color) {
	ui.Column(c).AlignItems(ui.Start).MinWidth(0).Children(func() {
		tipIfTruncated(aiTag(c, label, bg, fg).MaxWidthPercent(100), label)
	})
}

// tableSort is the order a table's rows show in: by one of its columns,
// ascending or not, or by the table's own order while column is "".
type tableSort struct {
	column string
	desc   bool
}

// sortColumn is a column's header: its label, and the key a click sorts
// by; "" for a column that does not sort. Set right for right-aligned
// metric, size and time columns.
type sortColumn struct {
	label, key string
	right      bool
}

// next is the order after a click on the column: ascending, descending,
// then the table's own order again.
func (s tableSort) next(column string) tableSort {
	switch {
	case s.column != column:
		return tableSort{column: column}
	case !s.desc:
		return tableSort{column: column, desc: true}
	}
	return tableSort{}
}

// sortRows orders items by the sort's column, keeping the order they came
// in for those it finds equal; by holds a comparison for each column key.
func sortRows[T any](s tableSort, items []T, by map[string]func(x, y T) int) {
	compare, ok := by[s.column]
	if !ok {
		return
	}
	slices.SortStableFunc(items, func(x, y T) int {
		if s.desc {
			return compare(y, x)
		}
		return compare(x, y)
	})
}

// sortHead is a table's header whose columns sort the rows as they are
// clicked, the sorted one with an arrow; check is the select-all box,
// nil for none.
func sortHead(c *ui.Context, tracks []ui.Track, check func(), sort *tableSort, columns ...sortColumn) {
	t := c.Theme()
	pal := Colors(t)
	resourceGrid(ui.Box(c), tracks).Padding(9, 16).Background(t.Background).
		BorderWidth(0, 0, 1, 0).BorderColor(pal.Line).Children(func() {
		if check != nil {
			check()
		}
		for _, col := range columns {
			label := strings.ToUpper(col.label)
			if col.key == "" {
				txt := ui.Text(c, label).FontSize(10.5).FontWeight(600).TextColor(pal.TextFaint).SingleLine()
				if col.right {
					txt.TextAlign(ui.End)
				}
				continue
			}
			on := sort.column == col.key
			justify := ui.Start
			if col.right {
				justify = ui.End
			}
			b := ui.ButtonBase(c.Key("sort-" + col.key)).MinWidth(0).Gap(3).AlignItems(ui.Center).Justify(justify).
				Label(locales.KubeSortBy(col.label)).OnClick(func() { *sort = sort.next(col.key) })
			color := pal.TextFaint
			if on || b.Hovered() {
				color = t.TextMuted
			}
			b.Children(func() {
				if on && col.right {
					icon := "chevron-up"
					if sort.desc {
						icon = "chevron-down"
					}
					ui.Icon(c, Icon(icon)).Size(11, 11).Shrink(0).TextColor(color)
				}
				ui.Text(c, label).FontSize(10.5).FontWeight(600).TextColor(color).SingleLine().MinWidth(0)
				if on && !col.right {
					icon := "chevron-up"
					if sort.desc {
						icon = "chevron-down"
					}
					ui.Icon(c, Icon(icon)).Size(11, 11).Shrink(0).TextColor(color)
				}
			})
		}
	})
}

// sortCol returns a left-aligned sortable column header.
func sortCol(label, key string) sortColumn {
	return sortColumn{label: label, key: key}
}

// sortColRight returns a right-aligned sortable column header for slot-5
// metrics, sizes, and timestamps.
func sortColRight(label, key string) sortColumn {
	return sortColumn{label: label, key: key, right: true}
}

// metricCell renders a right-aligned monospace table cell for slot-5 values
// (size, uptime, age, CPU, RAM).
func metricCell(c *ui.Context, text string, color ui.Color, tip string) ui.Element {
	el := clipped(c, text).Font(FontMono).FontSize(11.5).TextAlign(ui.End).TextColor(color)
	if tip != "" {
		el.Tooltip(tip)
	}
	return el
}

// ageCell renders a right-aligned monospace relative age with the local
// creation timestamp in its tooltip, or a faint dash when created is zero.
func ageCell(c *ui.Context, created time.Time, color ui.Color) ui.Element {
	if created.IsZero() {
		return metricCell(c, "—", Colors(c.Theme()).TextFaint, "")
	}
	return metricCell(c, age(c, created), color, created.Local().Format(time.DateTime))
}

// kubeNameCell renders a resource's name with an optional namespace subtitle.
func kubeNameCell(c *ui.Context, name, namespace string) {
	ui.Column(c).MinWidth(0).Gap(1).Children(func() {
		clippedTip(c, name, "", 13, 500)
		if namespace != "" {
			clipped(c, namespace).FontSize(10.5).TextColor(Colors(c.Theme()).TextFaint)
		}
	})
}

const (
	kubeRowMinHeight    = 44
	kubeSearchWidthFull = 260
)

func kubeSearchWidth(c *ui.Context) float32 {
	if narrow(c) {
		return 190
	}
	return kubeSearchWidthFull
}

// kubeSearchField renders the standard right-aligned toolbar search field across
// Kubernetes resource kinds, flexing down cleanly on narrow viewports.
func kubeSearchField(c *ui.Context, key string, value *string, field *ui.Handle, placeholder string) ui.Element {
	sf := ui.SearchField(c.Key(key), value).Placeholder(placeholder).Label(placeholder).
		Height(controlHeight).Grow(1).MinWidth(100).MaxWidth(kubeSearchWidth(c))
	if field != nil {
		sf.Bind(field)
	}
	return sf
}

// kubeToolbar keeps the filter bar height, spacing, and right-aligned search
// field identical when switching between Kubernetes resource kinds.
func kubeToolbar(c *ui.Context, left, right func()) {
	ui.Row(c).Gap(10).AlignItems(ui.Center).Wrap().Shrink(0).Children(func() {
		if left != nil {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Shrink(0).Children(left)
		}
		if right != nil {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Grow(1).MinWidth(0).Justify(ui.End).Children(right)
		}
	})
}
