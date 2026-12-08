package ui

import (
	"cmp"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/dbview"
	"github.com/Blinks44/hearth/locales"
)

// dbStructureSections renders Columns, Indexes, Foreign Keys, and DDL cards
// inside a table tab's "Structure" subview.
func (a *App) dbStructureSections(c *ui.Context, st dbview.TableStructure) {
	t := c.Theme()
	pal := Colors(t)

	// Columns table
	listCard(c, locales.DbStructureColumns(), strconv.Itoa(len(st.Columns)), func() {
		for i, col := range st.Columns {
			ui.Row(c.Key("scol:"+strconv.Itoa(i))).Gap(10).Padding(8, 14).MinHeight(38).AlignItems(ui.Center).
				BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).Children(func() {
				ui.Row(c).Width(200).Shrink(0).Gap(6).AlignItems(ui.Center).Children(func() {
					ui.Text(c, col.Name).Font(FontMono).FontSize(12).FontWeight(500).SingleLine().MinWidth(0)
					if col.PrimaryKey {
						chip(c, t.Accent, pal.AccentSoft, pal.AccentInk, "PK")
					}
				})
				ui.Text(c, col.Type).Width(150).Shrink(0).Font(FontMono).FontSize(11.5).TextColor(pal.MonoText).SingleLine()
				nullTag := "NOT NULL"
				if col.Nullable {
					nullTag = "NULL"
				}
				ui.Text(c, nullTag).Width(74).Shrink(0).Font(FontMono).FontSize(10.5).TextColor(pal.TextFaint).SingleLine()
				ui.Text(c, cmp.Or(col.Default, "—")).Grow(1).MinWidth(0).Font(FontMono).FontSize(11).TextColor(pal.TextFaint).SingleLine()
				if col.ForeignKey != nil && col.ForeignKey.RefTable != "" {
					fk := col.ForeignKey
					fkLabel := "→ " + fk.RefTable + "." + fk.RefColumn
					ui.Button(c.Key("fk:"+col.Name), fkLabel).Height(22).Shrink(0).OnClick(func() {
						a.openTableTab(cmp.Or(fk.RefSchema, st.Schema), fk.RefTable, nil)
					})
				}
			})
		}
	})

	// Indexes
	listCard(c, locales.DbStructureIndexes(), strconv.Itoa(len(st.Indexes)), func() {
		if len(st.Indexes) == 0 {
			cardNote(c, locales.DbStructureNoIndexes())
			return
		}
		for i, idx := range st.Indexes {
			ui.Row(c.Key("sidx:"+strconv.Itoa(i))).Gap(10).Padding(8, 14).AlignItems(ui.Center).
				BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).Children(func() {
				ui.Text(c, idx.Name).Font(FontMono).FontSize(12).FontWeight(500).Width(220).Shrink(0).SingleLine()
				ui.Text(c, strings.Join(idx.Columns, ", ")).Font(FontMono).FontSize(11.5).TextColor(pal.MonoText).Grow(1).MinWidth(0).SingleLine()
				if idx.Primary {
					chip(c, t.Accent, pal.AccentSoft, pal.AccentInk, "PRIMARY")
				} else if idx.Unique {
					chip(c, pal.Info, pal.InfoSoft, pal.InfoText, "UNIQUE")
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
	listCard(c, locales.DbStructureRelations(), strconv.Itoa(len(fks)), func() {
		if len(fks) == 0 {
			cardNote(c, locales.DbStructureNoRelations())
			return
		}
		for i, col := range fks {
			fkCol := col
			fk := fkCol.ForeignKey
			ui.Row(c.Key("sfk:"+strconv.Itoa(i))).Gap(10).Padding(8, 14).AlignItems(ui.Center).
				BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).Children(func() {
				ui.Text(c, fkCol.Name).Font(FontMono).FontSize(12).FontWeight(500).Width(180).Shrink(0).SingleLine()
				ui.Text(c, "→ "+fk.RefTable+"."+fk.RefColumn).Font(FontMono).FontSize(11.5).TextColor(pal.MonoText).Grow(1).MinWidth(0).SingleLine()
				ui.Button(c.Key("sfk-open:"+fkCol.Name), locales.DbInspectorFollowFK(fk.RefTable)).Height(24).Shrink(0).OnClick(func() {
					a.openTableTab(cmp.Or(fk.RefSchema, st.Schema), fk.RefTable, nil)
				})
			})
		}
	})

	// DDL block
	if st.DDL != "" {
		listCard(c, locales.DbStructureDDL(), "", func() {
			ui.Column(c).Padding(12, 14).BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).Children(func() {
				ui.Text(c, st.DDL).Font(FontMono).FontSize(11.5).TextColor(pal.MonoText).Wrap().Selectable()
			})
		})
	}
}
