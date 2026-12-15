package ui

import (
	"slices"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/locales"
)

// compactWorkloadTracks are shared by Pods and Deployments when the detail
// pane is open alongside the list.
var compactWorkloadTracks = []s.Track{s.Fr(1), s.Fixed(22)}

var (
	tableHeadStyle = s.Of(
		s.Padding(9, 16),
		s.Background(s.Palette.Background),
		s.BorderColor(pal.Line),
		s.BorderWidth(0, 0, 1, 0),
	)

	tableHeadTextStyle = s.Of(
		s.FontSize(11.5),
		s.FontWeight(600),
		s.TextColor(pal.TextFaint),
		s.SingleLine(true),
	)

	sortHeadButtonBaseStyle = s.Of(
		s.MinWidth(0),
		s.Gap(3),
		s.Align(s.Center),
		s.TextColor(pal.TextFaint),
		s.Hover(s.TextColor(s.Palette.TextMuted)),
		colorFade,
	)

	sortHeadLabelStyle = s.Of(
		s.FontSize(11.5),
		s.FontWeight(600),
		s.SingleLine(true),
		s.MinWidth(0),
	)
)

func resourceGrid(row ui.Element, tracks []s.Track) ui.Element {
	return row.Style(s.Columns(s.Tracks(tracks...)), s.Gap(10), s.Align(s.Center))
}

func resourceHead(tracks []s.Track, headers ...string) {
	workloadHead(tracks, nil, headers...)
}

func workloadHead(tracks []s.Track, check func(), headers ...string) {
	resourceGrid(ui.Box(), tracks).Style(tableHeadStyle).Children(func() {
		if check != nil {
			check()
		}
		for _, header := range headers {
			ui.Text(header).Style(tableHeadTextStyle)
		}
	})
}

// The checkbox and row button are siblings so assistive technology can
// reach both actions.
func workloadSelectionRow(line s.Color) ui.Element {
	return ui.Row().Style(
		s.Gap(10),
		s.Padding(0, 16),
		s.Align(s.Stretch),
		s.BorderColor(line),
		s.BorderWidth(0, 0, 1, 0),
		s.Hover(s.Background(pal.RowHover)),
	)
}

func workloadStatus(label string, bg, fg s.Color) {
	ui.Column().Style(s.Align(s.Start), s.MinWidth(0)).Children(func() {
		tipIfTruncated(aiTag(label, bg, fg).Style(s.MaxWidth(s.Percent(100))), label)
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
func (ts tableSort) next(column string) tableSort {
	switch {
	case ts.column != column:
		return tableSort{column: column}
	case !ts.desc:
		return tableSort{column: column, desc: true}
	}
	return tableSort{}
}

// sortRows orders items by the sort's column, keeping the order they came
// in for those it finds equal; by holds a comparison for each column key.
func sortRows[T any](ts tableSort, items []T, by map[string]func(x, y T) int) {
	compare, ok := by[ts.column]
	if !ok {
		return
	}
	slices.SortStableFunc(items, func(x, y T) int {
		if ts.desc {
			return compare(y, x)
		}
		return compare(x, y)
	})
}

// sortHead is a table's header whose columns sort the rows as they are
// clicked, the sorted one with an arrow; check is the select-all box,
// nil for none. onSort, when non-nil, runs after *sort changes so callers
// can notify their domain signal.
func sortHead(tracks []s.Track, check func(), sort *tableSort, onSort func(), columns ...sortColumn) {
	curSort := ui.NewSignal(*sort)
	resourceGrid(ui.Box(), tracks).Style(tableHeadStyle).Children(func() {
		if check != nil {
			check()
		}
		for _, col := range columns {
			if col.key == "" {
				txt := ui.Text(col.label).Style(tableHeadTextStyle)
				if col.right {
					txt.Style(s.TextAlign(s.End))
				}
				continue
			}
			justify := s.Start
			if col.right {
				justify = s.End
			}
			on := func() bool { return curSort.Get().column == col.key }
			arrow := func() {
				ui.Show(on, func() {
					ui.Icon(func() *ui.SVG {
						if curSort.Get().desc {
							return Icon("chevron-down")
						}
						return Icon("chevron-up")
					}).Style(s.Width(11), s.Height(11), s.NoShrink(true))
				})
			}
			b := ui.ButtonBase().Key("sort-"+col.key).
				Style(
					sortHeadButtonBaseStyle,
					s.Justify(justify),
					s.When(on, s.TextColor(s.Palette.TextMuted)),
				).
				Label(locales.KubeSortBy(col.label)).
				OnClick(func() {
					next := sort.next(col.key)
					*sort = next
					curSort.Set(next)
					if onSort != nil {
						onSort()
					}
				})
			b.Children(func() {
				if col.right {
					arrow()
				}
				ui.Text(col.label).Style(sortHeadLabelStyle)
				if !col.right {
					arrow()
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
func metricCell(text string, color s.Color, tip string) ui.Element {
	el := clipped(text).Style(s.Font(FontMono), s.FontSize(11.5), s.TextAlign(s.End), s.TextColor(color))
	if tip != "" {
		el.Tooltip(tip)
	}
	return el
}

// ageCell renders a right-aligned monospace relative age with the local
// creation timestamp in its tooltip, or a faint dash when created is zero.
func ageCell(created time.Time, color s.Color) ui.Element {
	if created.IsZero() {
		return metricCell("—", pal.TextFaint, "")
	}
	return metricCell(age(created), color, created.Local().Format(time.DateTime))
}

// kubeNameCell renders a resource's name with an optional namespace subtitle.
func kubeNameCell(name, namespace string) {
	ui.Column().Style(s.MinWidth(0), s.Gap(1)).Children(func() {
		clippedTip(name, "", 13, 500)
		if namespace != "" {
			clipped(namespace).Style(s.FontSize(10.5), s.TextColor(pal.TextFaint))
		}
	})
}

const (
	kubeRowMinHeight    = 44
	kubeSearchWidthFull = 260
)

func kubeSearchWidth() float32 {
	if narrow() {
		return 190
	}
	return kubeSearchWidthFull
}

// kubeSearchField renders the standard right-aligned toolbar search field across
// Kubernetes resource kinds, flexing down cleanly on narrow viewports.
func kubeSearchField(key string, value *ui.Signal[string], field *ui.Element, placeholder string) ui.Element {
	sf := ui.SearchField(value).Placeholder(placeholder).Key(key).Label(placeholder).
		Style(
			s.Height(controlHeight),
			s.Grow(1),
			s.MinWidth(100),
			s.MaxWidth(func() s.Length { return s.Px(kubeSearchWidth()) }),
		)
	if field != nil {
		sf.Ref(field)
	}
	return sf
}

// kubeToolbar keeps the filter bar height, spacing, and right-aligned search
// field identical when switching between Kubernetes resource kinds.
func kubeToolbar(left, right func()) {
	ui.Row().Style(s.Gap(10), s.Align(s.Center), s.Wrap(true), s.NoShrink(true)).Children(func() {
		if left != nil {
			ui.Row().Style(s.Gap(8), s.Align(s.Center), s.NoShrink(true)).Children(left)
		}
		if right != nil {
			ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Grow(1), s.MinWidth(0), s.Justify(s.End)).Children(right)
		}
	})
}
