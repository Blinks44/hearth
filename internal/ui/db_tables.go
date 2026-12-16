package ui

import (
	"cmp"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/dbview"
	"github.com/Blinks44/hearth/locales"
)

// dbStructureSections renders Columns, Indexes, Foreign Keys, and DDL cards
// inside a table tab's "Structure" subview.
func (a *App) dbStructureSections(st dbview.TableStructure) {
	// Columns table
	listCard(locales.DbStructureColumns(), strconv.Itoa(len(st.Columns)), func() {
		for i, col := range st.Columns {
			ui.Row().Key("scol:"+strconv.Itoa(i)).Style(s.Gap(10), s.Padding(8, 14), s.MinHeight(38), s.Align(s.Center), s.BorderColor(pal.Line), s.BorderWidth(1, 0, 0, 0)).Children(func() {
				ui.Row().Style(s.Width(200), s.NoShrink(true), s.Gap(6), s.Align(s.Center)).Children(func() {
					ui.Text(col.Name).Style(s.Font(FontMono), s.FontSize(12), s.FontWeight(500), s.SingleLine(true), s.MinWidth(0))
					if col.PrimaryKey {
						chip(s.Palette.Accent, pal.AccentSoft, pal.AccentInk, "PK")
					}
				})
				ui.Text(col.Type).Style(s.Width(150), s.NoShrink(true), s.Font(FontMono), s.FontSize(11.5), s.TextColor(pal.MonoText), s.SingleLine(true))
				nullTag := "NOT NULL"
				if col.Nullable {
					nullTag = "NULL"
				}
				ui.Text(nullTag).Style(s.Width(74), s.NoShrink(true), s.Font(FontMono), s.FontSize(10.5), s.TextColor(pal.TextFaint), s.SingleLine(true))
				ui.Text(cmp.Or(col.Default, "—")).Style(s.Grow(1), s.MinWidth(0), s.Font(FontMono), s.FontSize(11), s.TextColor(pal.TextFaint), s.SingleLine(true))
				if col.ForeignKey != nil && col.ForeignKey.RefTable != "" {
					fk := col.ForeignKey
					fkLabel := "→ " + fk.RefTable + "." + fk.RefColumn
					ui.Button(fkLabel).Key("fk:"+col.Name).Style(s.Height(22), s.NoShrink(true)).OnClick(func() {
						a.openTableTab(cmp.Or(fk.RefSchema, st.Schema), fk.RefTable, nil)
					})
				}
			})
		}
	})

	// Indexes
	listCard(locales.DbStructureIndexes(), strconv.Itoa(len(st.Indexes)), func() {
		if len(st.Indexes) == 0 {
			cardNote(locales.DbStructureNoIndexes())
			return
		}
		for i, idx := range st.Indexes {
			ui.Row().Key("sidx:"+strconv.Itoa(i)).Style(s.Gap(10), s.Padding(8, 14), s.Align(s.Center), s.BorderColor(pal.Line), s.BorderWidth(1, 0, 0, 0)).Children(func() {
				ui.Text(idx.Name).Style(s.Font(FontMono), s.FontSize(12), s.FontWeight(500), s.Width(220), s.NoShrink(true), s.SingleLine(true))
				ui.Text(strings.Join(idx.Columns, ", ")).Style(s.Font(FontMono), s.FontSize(11.5), s.TextColor(pal.MonoText), s.Grow(1), s.MinWidth(0), s.SingleLine(true))
				if idx.Primary {
					chip(s.Palette.Accent, pal.AccentSoft, pal.AccentInk, "PRIMARY")
				} else if idx.Unique {
					chip(pal.Info, pal.InfoSoft, pal.InfoText, "UNIQUE")
				}
			})
		}
	})

	// Foreign keys summary
	var fks []dbview.ColumnInfo
	for _, col := range st.Columns {
		if col.ForeignKey != nil && col.ForeignKey.RefTable != "" {
			fks = append(fks, col)
		}
	}
	listCard(locales.DbStructureRelations(), strconv.Itoa(len(fks)), func() {
		if len(fks) == 0 {
			cardNote(locales.DbStructureNoRelations())
			return
		}
		for i, col := range fks {
			fkCol := col
			fk := fkCol.ForeignKey
			ui.Row().Key("sfk:"+strconv.Itoa(i)).Style(s.Gap(10), s.Padding(8, 14), s.Align(s.Center), s.BorderColor(pal.Line), s.BorderWidth(1, 0, 0, 0)).Children(func() {
				ui.Text(fkCol.Name).Style(s.Font(FontMono), s.FontSize(12), s.FontWeight(500), s.Width(180), s.NoShrink(true), s.SingleLine(true))
				ui.Text("→ "+fk.RefTable+"."+fk.RefColumn).Style(s.Font(FontMono), s.FontSize(11.5), s.TextColor(pal.MonoText), s.Grow(1), s.MinWidth(0), s.SingleLine(true))
				ui.Button(locales.DbInspectorFollowFK(fk.RefTable)).Key("sfk-open:"+fkCol.Name).Style(s.Height(24), s.NoShrink(true)).OnClick(func() {
					a.openTableTab(cmp.Or(fk.RefSchema, st.Schema), fk.RefTable, nil)
				})
			})
		}
	})

	// DDL block
	if st.DDL != "" {
		listCard(locales.DbStructureDDL(), "", func() {
			ui.Column().Style(s.Padding(12, 14), s.BorderColor(pal.Line), s.BorderWidth(1, 0, 0, 0)).Children(func() {
				ui.Text(st.DDL).Style(s.Font(FontMono), s.FontSize(11.5), s.TextColor(pal.MonoText)).Selectable()
			})
		})
	}
}
