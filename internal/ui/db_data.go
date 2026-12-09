package ui

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/dbview"
	"github.com/Blinks44/hearth/locales"
)

const dbQuickSearchDebounce = 350 * time.Millisecond

func (a *App) loadTabStructureAndPage(tab *dbOpenTab) {
	s := &a.dbView
	if s.sessionID == 0 || a.LoadDBStructure == nil {
		return
	}
	seq := s.seq
	tab.loading = true
	a.LoadDBStructure(s.sessionID, tab.schema, tab.table, func(st dbview.TableStructure, err error) {
		if a.dbView.seq != seq {
			return
		}
		if err != nil {
			tab.loading = false
			tab.structErr = err.Error()
			return
		}
		tab.structure = &st
		a.fetchTabPage(tab)
	})
}

func (a *App) fetchTabPage(tab *dbOpenTab) {
	s := &a.dbView
	if s.sessionID == 0 || a.FetchDBPage == nil {
		return
	}
	seq := s.seq
	tab.fetchSeq++
	fseq := tab.fetchSeq
	tab.loading = true
	tab.pageErr = ""
	req := dbview.PageRequest{
		Schema:     tab.schema,
		Table:      tab.table,
		Search:     tab.appliedSearch,
		Filters:    tab.appliedFlt,
		Combinator: cmp.Or(tab.appliedJoin, "AND"),
		RawWhere:   tab.appliedRaw,
		Limit:      tab.limit,
		Offset:     tab.pageNum * tab.limit,
	}
	if tab.sortCol != "" {
		req.Sort = &dbview.SortSpec{Column: tab.sortCol, Desc: tab.sortDesc}
	}
	a.FetchDBPage(s.sessionID, req, func(res dbview.PageResult, err error) {
		if a.dbView.seq != seq || tab.fetchSeq != fseq {
			return
		}
		tab.loading = false
		if err != nil {
			tab.pageErr = err.Error()
			return
		}
		tab.page = &res
		tab.edits = map[int]map[string]dbview.CellValue{}
		tab.deletedRows = map[int]bool{}
		tab.inserts = nil
		tab.rowEditCache = map[string]string{}
		if tab.selectedRow >= len(res.Rows) {
			tab.selectedRow = -1
		}
	})
}

func columnIndex(cols []dbview.ColumnInfo, name string) int {
	for i, c := range cols {
		if c.Name == name {
			return i
		}
	}
	return -1
}

func columnNames(cols []dbview.ColumnInfo) []string {
	out := make([]string, len(cols))
	for i, c := range cols {
		out[i] = c.Name
	}
	return out
}

func (a *App) dbDataTabView(c *ui.Context, tab *dbOpenTab) {
	t := c.Theme()
	pal := Colors(t)

	ui.Column(c).Grow(1).MinHeight(0).Gap(12).Children(func() {
		a.dbDataToolbar(c, tab)
		if tab.subView == 1 {
			ui.Scroll(c).Grow(1).MinHeight(0).Children(func() {
				ui.Column(c).Gap(14).Padding(0, 0, 8, 0).Children(func() {
					if tab.structErr != "" {
						warningRow(c, tab.structErr)
					} else if tab.structure == nil {
						tableSkeleton(c, tab.table)
					} else {
						a.dbStructureSections(c, *tab.structure)
					}
				})
			})
			return
		}

		// Active filter chips bar
		if tab.appliedSearch != "" || len(tab.appliedFlt) > 0 || tab.appliedRaw != "" || tab.sortCol != "" {
			a.dbActiveFilterChips(c, tab)
		}

		// No-PK read-only editing notice
		if tab.structure != nil && !tab.structure.CanInlineEdit() {
			ui.Row(c).Shrink(0).Gap(8).Padding(8, 12).Radius(10).AlignItems(ui.Center).
				Background(pal.WarningSoft).BorderWidth(1).BorderColor(pal.Divider).Children(func() {
				ui.Icon(c, Icon("info")).Size(14, 14).TextColor(pal.WarningText).Shrink(0)
				ui.Text(c, locales.DbNoPKNotice()).FontSize(11.5).TextColor(pal.WarningText).Grow(1).MinWidth(0).Wrap()
			})
		}

		if tab.pageErr != "" {
			warningRow(c, tab.pageErr)
		}
		if tab.stagedErr != "" {
			warningRow(c, tab.stagedErr)
		}

		// Main area: rounded Data Grid card + inline Row Inspector panel (narrower on compact widths)
		winW, _ := c.Size()
		isNarrow := winW > 0 && winW < 1120
		ui.Row(c).Grow(1).MinHeight(0).Gap(14).AlignItems(ui.Stretch).Children(func() {
			ui.Column(c.Key("db-grid-card:" + tab.id)).Grow(1).MinWidth(0).MinHeight(0).
				Radius(12).Clip().Background(t.Background).BorderWidth(1).BorderColor(pal.Divider).Children(func() {
				if tab.loading && tab.page == nil {
					ui.Column(c).Grow(1).Padding(16, 18).Children(func() { tableSkeleton(c, tab.table) })
				} else {
					a.dbDataGrid(c, tab)
				}
				a.dbDataFooter(c, tab)
			})
			if tab.inspectorOpen {
				a.dbRowInspectorPanel(c, tab, isNarrow)
			}
		})

		// Bottom staged SQL diff bar
		if tab.stagedCount() > 0 {
			a.dbStagedBar(c, tab)
		}
	})
}

func (a *App) dbDataToolbar(c *ui.Context, tab *dbOpenTab) {
	s := &a.dbView
	t := c.Theme()
	pal := Colors(t)
	canEdit := tab.structure != nil && tab.structure.CanInlineEdit() && !s.readOnly

	ui.Row(c).Shrink(0).Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
		segments(c, "db-sub:"+tab.id, &tab.subView, []segment{
			{locales.DbSubData(), ""},
			{locales.DbSubStructure(), ""},
		})

		if tab.subView == 1 {
			// Structure subview: show table summary + Copy DDL + Open in SQL (hide data-only controls).
			if tab.structure != nil {
				st := *tab.structure
				var meta []string
				meta = append(meta, locales.DbInspectorColsCount(len(st.Columns)))
				if st.RowKeyKind != dbview.RowKeyNone {
					meta = append(meta, string(st.RowKeyKind)+": "+strings.Join(st.RowKeyCols, ", "))
				}
				title := st.Table
				if st.Schema != "" {
					title = st.Schema + "." + st.Table
				}
				ui.Text(c, title+" · "+strings.Join(meta, " · ")).Font(FontMono).FontSize(11.5).TextColor(pal.TextFaint).SingleLine().MinWidth(0)
			}
			ui.Box(c).Grow(1).MinWidth(0)
			if tab.structure != nil && tab.structure.DDL != "" {
				ui.Button(c.Key("tbl-copy-ddl:"+tab.id), locales.DbStructureCopyDDL()).Height(28).Shrink(0).OnClick(func() {
					c.WriteClipboard(tab.structure.DDL)
					c.Toast(locales.DbStructureDDLCopied())
				})
			}
			ui.Button(c.Key("db-tosql-str:"+tab.id), locales.DbOpenInSQL()).Height(28).Shrink(0).OnClick(func() {
				eng := dbview.NormalizeEngine(s.profile.Engine)
				q := "SELECT * FROM " + dbview.QuoteTable(eng, tab.schema, tab.table) + " LIMIT 100;"
				a.openNewSQLTab(q)
			})
			return
		}

		// Quick full-row search across non-binary columns
		searchIn := ui.SearchField(c.Key("db-search:"+tab.id), &tab.quickSearch).
			Label(locales.DbDataSearch()).Placeholder(locales.DbDataSearch()).
			Height(controlHeight).Width(210).MinWidth(130).Shrink(1)
		trimmedSearch := strings.TrimSpace(tab.quickSearch)
		switch {
		case searchIn.Submitted():
			tab.searchDirtyAt = time.Time{}
			if trimmedSearch != tab.appliedSearch {
				tab.appliedSearch = trimmedSearch
				tab.pageNum = 0
				a.fetchTabPage(tab)
			}
		case searchIn.Changed():
			switch trimmedSearch {
			case tab.appliedSearch:
				tab.searchDirtyAt = time.Time{}
			case "":
				tab.searchDirtyAt = time.Time{}
				tab.appliedSearch = ""
				tab.pageNum = 0
				a.fetchTabPage(tab)
			default:
				tab.searchDirtyAt = c.Now()
				c.After(dbQuickSearchDebounce)
			}
		case !tab.searchDirtyAt.IsZero():
			if trimmedSearch == tab.appliedSearch {
				tab.searchDirtyAt = time.Time{}
			} else if elapsed := c.Now().Sub(tab.searchDirtyAt); elapsed >= dbQuickSearchDebounce {
				tab.searchDirtyAt = time.Time{}
				tab.appliedSearch = trimmedSearch
				tab.pageNum = 0
				a.fetchTabPage(tab)
			} else {
				c.After(dbQuickSearchDebounce - elapsed)
			}
		}

		// Filter button + popover
		fltCount := len(tab.appliedFlt)
		if tab.appliedRaw != "" {
			fltCount++
		}
		fltLabel := locales.DbFilterBtn()
		if fltCount > 0 {
			fltLabel = locales.DbFilterActive(fltCount)
		}
		fltBtn := ui.Button(c.Key("db-flt:"+tab.id), fltLabel).Height(28).Shrink(0)
		if fltBtn.Clicked() {
			tab.filterOpen = !tab.filterOpen
			if tab.filterOpen && len(tab.filterDrafts) == 0 && tab.structure != nil && len(tab.structure.Columns) > 0 {
				tab.filterDrafts = []dbFilterDraft{{column: tab.structure.Columns[0].Name, op: "="}}
			}
		}
		styledPopover(c, fltBtn, &tab.filterOpen, func() {
			a.dbFilterPopover(c, tab)
		})

		// Columns visibility popover
		totalCols := 0
		shownCols := 0
		if tab.structure != nil {
			totalCols = len(tab.structure.Columns)
			for _, col := range tab.structure.Columns {
				if !tab.hiddenCols[col.Name] {
					shownCols++
				}
			}
		}
		if totalCols > 0 {
			colBtn := ui.Button(c.Key("db-cols:"+tab.id), locales.DbColumnsBtn(shownCols, totalCols)).Height(28).Shrink(0)
			if colBtn.Clicked() {
				tab.colsOpen = !tab.colsOpen
			}
			styledPopover(c, colBtn, &tab.colsOpen, func() {
				a.dbColumnsPopover(c, tab)
			})
		}

		ui.Box(c).Grow(1).MinWidth(0)

		// + Insert Row
		if canEdit {
			plusActionButton(c.Key("db-ins:"+tab.id), locales.DbInsertRow(), 28).Shrink(0).OnClick(func() {
				tab.inspectorNewRow = true
				tab.inspectorOpen = true
				tab.newRowValues = map[string]dbview.CellValue{}
			})
		}

		// Export CSV / JSON
		expBtn := ui.Button(c.Key("db-exp:"+tab.id), locales.DbExportBtn()).Height(28).Shrink(0)
		if expBtn.Clicked() {
			tab.exportOpen = !tab.exportOpen
		}
		styledPopover(c, expBtn, &tab.exportOpen, func() {
			ui.Column(c).Width(210).Padding(6).Gap(2).Children(func() {
				a.dbSwitchRow(c, "exp-csv", "lucide/download", locales.DbExportCSV(), "", false, func() {
					tab.exportOpen = false
					a.exportTablePage(tab, "csv")
				})
				a.dbSwitchRow(c, "exp-json", "lucide/download", locales.DbExportJSON(), "", false, func() {
					tab.exportOpen = false
					a.exportTablePage(tab, "json")
				})
			})
		})

		// Open current SELECT in new SQL tab
		ui.Button(c.Key("db-tosql:"+tab.id), locales.DbOpenInSQL()).Height(28).Shrink(0).OnClick(func() {
			eng := dbview.NormalizeEngine(s.profile.Engine)
			q := "SELECT * FROM " + dbview.QuoteTable(eng, tab.schema, tab.table) + " LIMIT 100;"
			a.openNewSQLTab(q)
		})

		// Toggle Row Inspector
		inspBtn := ui.Button(c.Key("db-insp:"+tab.id), locales.DbInspectorToggle()).Height(28).Shrink(0).OnClick(func() {
			tab.inspectorOpen = !tab.inspectorOpen
			tab.inspectorNewRow = false
			if tab.inspectorOpen && tab.selectedRow < 0 && tab.page != nil && len(tab.page.Rows) > 0 {
				tab.selectRow(0)
			}
		})
		if tab.inspectorOpen {
			inspBtn.Background(pal.AccentSoft).BorderColor(t.Accent.Alpha(0.55))
		}
	})
}

func (a *App) dbActiveFilterChips(c *ui.Context, tab *dbOpenTab) {
	t := c.Theme()
	pal := Colors(t)
	ui.Row(c).Shrink(0).Gap(6).Padding(6, 10).Radius(10).AlignItems(ui.Center).Wrap().
		BorderWidth(1).BorderColor(pal.Divider).Background(pal.Subtle).Children(func() {
		if tab.appliedSearch != "" {
			a.dbRemovableChip(c, "fchip-search", `"`+tab.appliedSearch+`"`, pal.AccentSoft, pal.AccentInk, func() {
				tab.quickSearch = ""
				tab.appliedSearch = ""
				tab.searchDirtyAt = time.Time{}
				tab.pageNum = 0
				a.fetchTabPage(tab)
			})
		}
		for i, f := range tab.appliedFlt {
			idx := i
			if idx > 0 {
				ui.Text(c, cmp.Or(tab.appliedJoin, "AND")).Font(FontMono).FontSize(10.5).TextColor(pal.TextFaint)
			}
			label := f.Column + " " + string(f.Op)
			if f.Op != dbview.OpIsNull && f.Op != dbview.OpIsNotNull {
				label += " " + f.Value
			}
			a.dbRemovableChip(c, "fchip:"+strconv.Itoa(idx), label, pal.AccentSoft, pal.AccentInk, func() {
				if idx < len(tab.appliedFlt) {
					tab.appliedFlt = slices.Delete(slices.Clone(tab.appliedFlt), idx, idx+1)
				}
				if idx < len(tab.filterDrafts) {
					tab.filterDrafts = slices.Delete(slices.Clone(tab.filterDrafts), idx, idx+1)
				}
				tab.pageNum = 0
				a.fetchTabPage(tab)
			})
		}
		if tab.appliedRaw != "" {
			a.dbRemovableChip(c, "fchip-raw", "WHERE "+tab.appliedRaw, pal.AccentSoft, pal.AccentInk, func() {
				tab.appliedRaw = ""
				tab.rawWhere = ""
				tab.pageNum = 0
				a.fetchTabPage(tab)
			})
		}
		if tab.sortCol != "" {
			arrow := "↑ "
			if tab.sortDesc {
				arrow = "↓ "
			}
			a.dbRemovableChip(c, "fchip-sort", arrow+tab.sortCol, pal.Muted, t.Text, func() {
				tab.sortCol = ""
				tab.sortDesc = false
				tab.tableSort = ui.SortOrder{}
				tab.pageNum = 0
				a.fetchTabPage(tab)
			})
		}
		ui.Button(c.Key("fchip-reset"), locales.DbFilterReset()).Height(22).OnClick(func() {
			tab.quickSearch = ""
			tab.appliedSearch = ""
			tab.searchDirtyAt = time.Time{}
			tab.appliedFlt = nil
			tab.filterDrafts = nil
			tab.appliedRaw = ""
			tab.rawWhere = ""
			tab.sortCol = ""
			tab.sortDesc = false
			tab.tableSort = ui.SortOrder{}
			tab.pageNum = 0
			a.fetchTabPage(tab)
		})
	})
}

func (a *App) dbRemovableChip(c *ui.Context, key, label string, bg, fg ui.Color, onRemove func()) {
	ui.Row(c.Key(key)).Height(24).Radius(6).Padding(0, 4, 0, 8).Gap(4).AlignItems(ui.Center).Background(bg).Children(func() {
		ui.Text(c, label).Font(FontMono).FontSize(11).TextColor(fg).SingleLine()
		btn := ui.ButtonBase(c.Key("x")).Size(16, 16).Center().Radius(4).Label(locales.OpClose()).OnClick(onRemove)
		btn.Children(func() {
			ui.Icon(c, Icon("x")).Size(10, 10).TextColor(fg)
		})
	})
}

func (a *App) applyTabFilter(tab *dbOpenTab) {
	if tab.filterMode == 1 {
		tab.appliedRaw = strings.TrimSpace(tab.rawWhere)
		tab.appliedFlt = nil
	} else {
		tab.appliedRaw = ""
		tab.appliedJoin = cmp.Or(tab.filterJoin, "AND")
		var flts []dbview.Filter
		for _, d := range tab.filterDrafts {
			if d.column == "" || d.op == "" {
				continue
			}
			flts = append(flts, dbview.Filter{Column: d.column, Op: dbview.FilterOp(d.op), Value: d.value})
		}
		tab.appliedFlt = flts
	}
	tab.filterOpen = false
	tab.pageNum = 0
	a.fetchTabPage(tab)
}

func (a *App) dbFilterPopover(c *ui.Context, tab *dbOpenTab) {
	pal := Colors(c.Theme())
	var colNames []string
	if tab.structure != nil {
		for _, col := range tab.structure.Columns {
			colNames = append(colNames, col.Name)
		}
	}
	ops := []string{"=", "!=", ">", ">=", "<", "<=", "LIKE", "ILIKE", "IN", "IS NULL", "IS NOT NULL"}

	ui.Column(c).Width(520).Padding(12).Gap(10).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			segments(c, "flt-mode:"+tab.id, &tab.filterMode, []segment{
				{locales.DbFilterVisual(), ""},
				{locales.DbFilterRawWhere(), ""},
			})
			ui.Box(c).Grow(1)
			if tab.filterMode == 0 {
				styledSelect(c.Key("flt-join:"+tab.id), &tab.filterJoin, []string{"AND", "OR"}).MinWidth(0).Width(76).Height(26)
			}
		})

		if tab.filterMode == 1 {
			inp := ui.TextInput(c.Key("flt-raw:"+tab.id), &tab.rawWhere).Font(FontMono).Placeholder(locales.DbFilterRawPlaceholder()).Height(30)
			if inp.Submitted() {
				a.applyTabFilter(tab)
			}
		} else {
			for i := range tab.filterDrafts {
				idx := i
				ui.Row(c.Key("frule:" + strconv.Itoa(idx))).Gap(6).AlignItems(ui.Center).Children(func() {
					if len(colNames) > 0 {
						ui.Combobox(c.Key("col"), &tab.filterDrafts[idx].column, colNames).
							Label(locales.DbStructureColumns()).Width(180).Height(28)
					}
					styledSelect(c.Key("op"), &tab.filterDrafts[idx].op, ops).Width(104).Height(28)
					if tab.filterDrafts[idx].op != "IS NULL" && tab.filterDrafts[idx].op != "IS NOT NULL" {
						valIn := ui.TextInput(c.Key("val"), &tab.filterDrafts[idx].value).Font(FontMono).Grow(1).MinWidth(0).Height(28)
						if tab.filterDrafts[idx].op == "LIKE" || tab.filterDrafts[idx].op == "ILIKE" {
							valIn.Placeholder("%value%")
						}
						if valIn.Submitted() {
							a.applyTabFilter(tab)
						}
					} else {
						ui.Box(c).Grow(1)
					}
					kubeIconAction(c.Key("rm"), "x", locales.OpClose()).OnClick(func() {
						if idx < len(tab.filterDrafts) {
							tab.filterDrafts = slices.Delete(slices.Clone(tab.filterDrafts), idx, idx+1)
						}
					})
				})
			}
			plusActionButton(c.Key("flt-add"), locales.DbFilterAddRule(), 26).OnClick(func() {
				col := ""
				if len(colNames) > 0 {
					col = colNames[0]
				}
				tab.filterDrafts = append(tab.filterDrafts, dbFilterDraft{column: col, op: "="})
			})
		}

		ui.Row(c).Gap(8).Padding(4, 0, 0, 0).BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).Justify(ui.End).Children(func() {
			ui.Button(c.Key("flt-clear"), locales.DbFilterReset()).Height(28).OnClick(func() {
				tab.appliedFlt = nil
				tab.filterDrafts = nil
				tab.appliedRaw = ""
				tab.rawWhere = ""
				tab.filterOpen = false
				tab.pageNum = 0
				a.fetchTabPage(tab)
			})
			ui.PrimaryButton(c.Key("flt-apply"), locales.DbFilterApply()).Height(28).OnClick(func() {
				a.applyTabFilter(tab)
			})
		})
	})
}

func (a *App) dbColumnsPopover(c *ui.Context, tab *dbOpenTab) {
	pal := Colors(c.Theme())
	ui.Column(c).Width(280).Padding(10).Gap(8).Children(func() {
		ui.SearchField(c.Key("cols-q:"+tab.id), &tab.colsSearch).Placeholder(locales.DbColumnsSearch()).Height(28)
		q := strings.ToLower(strings.TrimSpace(tab.colsSearch))
		ui.Scroll(c).MaxHeight(260).Children(func() {
			ui.Column(c).Gap(2).Children(func() {
				if tab.structure == nil {
					return
				}
				for _, col := range tab.structure.Columns {
					colName := col.Name
					if q != "" && !strings.Contains(strings.ToLower(colName+" "+col.Type), q) {
						continue
					}
					vis := !tab.hiddenCols[colName]
					row := ui.Row(c.Key("colvis:"+colName)).Gap(8).Padding(4, 6).AlignItems(ui.Center)
					row.Children(func() {
						cb := ui.Checkbox(c.Key("cb"), &vis, colName)
						if cb.Changed() {
							if vis {
								delete(tab.hiddenCols, colName)
							} else {
								tab.hiddenCols[colName] = true
							}
						}
						ui.Box(c).Grow(1)
						ui.Text(c, col.Type).Font(FontMono).FontSize(10.5).TextColor(pal.TextFaint).SingleLine()
					})
				}
			})
		})
		ui.Row(c).Gap(6).Padding(6, 0, 0, 0).BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).Children(func() {
			ui.Button(c.Key("cols-all"), locales.DbColumnsShowAll()).Height(26).OnClick(func() {
				tab.hiddenCols = map[string]bool{}
			})
			ui.Button(c.Key("cols-reset"), locales.DbColumnsReset()).Height(26).OnClick(func() {
				tab.hiddenCols = map[string]bool{}
				tab.tableState.Columns = ui.TableLayout{}
			})
		})
	})
}

func defaultDBColumnWidth(col dbview.ColumnInfo, pinned bool) float32 {
	if pinned {
		return 116
	}
	typ := strings.ToLower(col.Type)
	switch {
	case strings.Contains(typ, "bool") || strings.Contains(typ, "tinyint(1)"):
		return 88
	case strings.Contains(typ, "int") || strings.Contains(typ, "float") || strings.Contains(typ, "double") || strings.Contains(typ, "decimal") || strings.Contains(typ, "numeric"):
		return 118
	case strings.Contains(typ, "time") || strings.Contains(typ, "date") || strings.Contains(typ, "uuid"):
		return 176
	case strings.Contains(typ, "json") || strings.Contains(typ, "text"):
		return 210
	default:
		return 160
	}
}

func (a *App) dbDataGrid(c *ui.Context, tab *dbOpenTab) {
	s := &a.dbView
	t := c.Theme()
	pal := Colors(t)
	if tab.page == nil || len(tab.page.Columns) == 0 {
		ui.Column(c).Grow(1).Center().Padding(24).Children(func() {
			ui.Text(c, locales.DbNoRows()).FontSize(13).TextColor(t.TextMuted)
		})
		return
	}

	// Build visible column order with primary key pinned (Frozen) first.
	pinnedIdx := -1
	if tab.structure != nil && len(tab.structure.RowKeyCols) > 0 {
		pinnedIdx = columnIndex(tab.page.Columns, tab.structure.RowKeyCols[0])
	}
	var visIndices []int
	if pinnedIdx >= 0 {
		visIndices = append(visIndices, pinnedIdx)
	}
	for i, col := range tab.page.Columns {
		if i == pinnedIdx || tab.hiddenCols[col.Name] {
			continue
		}
		visIndices = append(visIndices, i)
	}
	if len(visIndices) == 0 {
		ui.Column(c).Grow(1).Center().Padding(24).Children(func() {
			ui.Text(c, locales.DbNoRows()).FontSize(13).TextColor(t.TextMuted)
		})
		return
	}

	structByName := map[string]dbview.ColumnInfo{}
	if tab.structure != nil {
		for _, col := range tab.structure.Columns {
			structByName[col.Name] = col
		}
	}

	tableCols := make([]ui.TableColumn, len(visIndices))
	colIDs := make([]string, len(visIndices))
	for pos, ci := range visIndices {
		col := tab.page.Columns[ci]
		if sc, ok := structByName[col.Name]; ok && sc.Type != "" {
			col = sc
		}
		isPinned := ci == pinnedIdx
		colIDs[pos] = col.Name
		tableCols[pos] = ui.TableColumn{
			Title:    col.Name,
			ID:       col.Name,
			Width:    defaultDBColumnWidth(col, isPinned),
			MinWidth: 72,
			Sortable: true,
			Frozen:   isPinned,
		}
	}

	// Keep ListState sort and row selection aligned with tab state.
	tab.tableSort = ui.SortOrder{Column: tab.sortCol, Descending: tab.sortDesc}
	if tab.selectedRow >= 0 && tab.selectedRow < len(tab.page.Rows) && !tab.rowSel.Has(tab.selectedRow) {
		tab.selectRow(tab.selectedRow)
	}
	canEdit := tab.structure != nil && tab.structure.CanInlineEdit() && !s.readOnly

	tab.tableState.CellSelect = true
	tab.tableState.Selected = &tab.selectedRow
	tab.tableState.Selection = &tab.rowSel
	tab.tableState.Sort = &tab.tableSort
	tab.tableState.VirtualColumns = true
	tab.tableState.RowHeight = 34
	tab.tableState.CellsStyle = ui.CellsStyle{
		Cell:     t.Accent.Alpha(0.18),
		CellText: t.Accent.Alpha(0.75),
		Row:      pal.AccentSoft,
	}
	tab.tableState.HeaderCell = func(_ ui.Element, col int) {
		if col == 0 && pinnedIdx >= 0 {
			ui.Icon(c, Icon("pin")).Size(11, 11).TextColor(t.Accent).Shrink(0)
		}
	}
	tab.tableState.CellMenu = func(m *ui.Menu, row, col int) {
		if row < 0 || row >= len(tab.page.Rows) || col < 0 || col >= len(visIndices) {
			return
		}
		ci := visIndices[col]
		if ci < 0 || ci >= len(tab.page.Columns) || ci >= len(tab.page.Rows[row]) {
			return
		}
		colName := tab.page.Columns[ci].Name
		val := tab.page.Rows[row][ci]
		if re, ok := tab.edits[row]; ok {
			if ev, ok := re[colName]; ok {
				val = ev
			}
		}
		if m.Item(locales.DbCtxOpenInspector()).Chosen() {
			tab.selectRow(row)
			tab.inspectorNewRow = false
			tab.inspectorOpen = true
		}
		if m.Item(locales.DbCtxCopyValue()).Chosen() {
			c.WriteClipboard(val.DisplayText())
			c.Toast(locales.DbCopiedToast())
		}
		if m.Item(locales.DbCtxCopyRowJSON()).Chosen() {
			c.WriteClipboard(dbview.FormatRowJSON(tab.page.Columns, tab.page.Rows[row]))
			c.Toast(locales.DbCopiedToast())
		}
		if m.Item(locales.DbCtxCopyRowInsert()).Chosen() {
			eng := dbview.NormalizeEngine(s.profile.Engine)
			c.WriteClipboard(dbview.FormatRowInsert(eng, tab.schema, tab.table, tab.page.Columns, tab.page.Rows[row]))
			c.Toast(locales.DbCopiedToast())
		}
		m.Separator()
		if !val.Null && m.Item(locales.DbCtxFilterByValue()).Chosen() {
			tab.appliedFlt = append(tab.appliedFlt, dbview.Filter{Column: colName, Op: dbview.OpEq, Value: val.Text})
			tab.pageNum = 0
			a.fetchTabPage(tab)
		}
		if canEdit {
			m.Separator()
			if m.Item(locales.DbCtxDuplicateRow()).Chosen() {
				a.duplicateRowIntoInspector(tab, row)
			}
			if m.Item(locales.DbCtxSetNull()).Chosen() {
				a.stageCellEdit(tab, row, colName, dbview.CellValue{Null: true})
			}
			if m.Item(locales.DbCtxDeleteRow()).Chosen() {
				tab.deletedRows[row] = !tab.deletedRows[row]
				if !tab.deletedRows[row] {
					delete(tab.deletedRows, row)
				}
			}
		}
	}

	if len(tab.page.Rows) == 0 {
		ui.Column(c).Grow(1).Center().Padding(24).Children(func() {
			ui.Text(c, locales.DbNoRows()).FontSize(13).TextColor(t.TextMuted)
		})
		return
	}

	padX := t.Space(2.5)
	tbl := ui.Table(c.Key("db-grid:"+tab.id), &tab.tableState, tableCols, len(tab.page.Rows), func(row, col int) {
		if row < 0 || row >= len(tab.page.Rows) || col < 0 || col >= len(visIndices) {
			return
		}
		ci := visIndices[col]
		if ci >= len(tab.page.Rows[row]) {
			return
		}
		colName := tab.page.Columns[ci].Name
		val := tab.page.Rows[row][ci]
		edited := false
		if rowEdits, ok := tab.edits[row]; ok {
			if ev, ok := rowEdits[colName]; ok {
				val = ev
				edited = true
			}
		}
		deleted := tab.deletedRows[row]
		isSelectedRow := row == tab.selectedRow
		cellRow := ui.Row(c).Fill().AlignItems(ui.Center).Gap(5)
		if deleted {
			cellRow.Background(pal.DangerSoft).Padding(0, 4).Radius(4)
		} else if edited {
			cellRow.Background(pal.WarningSoft).Padding(0, 4).Radius(4)
		}
		cellRow.DrawOver(func(p *ui.Painter, r ui.Rect) {
			// Edge-to-edge 1px horizontal and vertical gridlines across the cell box.
			p.Fill(ui.Rect{X: r.X - padX, Y: r.Y + r.H - 1, W: r.W + 2*padX, H: 1}, pal.Line, 0)
			p.Fill(ui.Rect{X: r.X + r.W + padX - 1, Y: r.Y, W: 1, H: r.H}, pal.Line, 0)
			if col == 0 && isSelectedRow {
				p.Fill(ui.Rect{X: r.X - padX, Y: r.Y, W: 3, H: r.H}, t.Accent, 0)
			}
		})
		cellRow.Children(func() {
			if val.Null {
				ui.Row(c).Padding(1, 5).Radius(4).Background(pal.Muted).Children(func() {
					ui.Text(c, "NULL").Font(FontMono).FontSize(10.5).TextColor(pal.TextFaint).SingleLine()
				})
				return
			}
			if val.Text == "" {
				ui.Text(c, `""`).Font(FontMono).FontSize(11).TextColor(pal.TextFaint).SingleLine()
				return
			}
			fg := t.Text
			if deleted {
				fg = pal.DangerText
			} else if edited {
				fg = pal.WarningText
			}
			ui.Text(c, dbview.GridPreview(val, 48)).Font(FontMono).FontSize(11.5).TextColor(fg).SingleLine().MinWidth(0)
		})
	}).Grow(1).MinHeight(0)

	tbl.OnShortcut(ui.Cmd, ui.KeyC, func() {
		if txt, ok := formatTableCellCopy(&tab.tableState, &tab.rowSel, tab.selectedRow, colIDs, len(tab.page.Rows), func(r, colPos int) string {
			ci := visIndices[colPos]
			if ci < 0 || ci >= len(tab.page.Rows[r]) {
				return ""
			}
			val := tab.page.Rows[r][ci]
			if re, ok := tab.edits[r]; ok {
				if ev, ok := re[tab.page.Columns[ci].Name]; ok {
					val = ev
				}
			}
			return val.DisplayText()
		}); ok {
			c.WriteClipboard(txt)
			c.Toast(locales.DbCopiedToast())
		}
	})

	// Sort changed via header click
	if tab.tableSort.Column != tab.sortCol || tab.tableSort.Descending != tab.sortDesc {
		tab.sortCol = tab.tableSort.Column
		tab.sortDesc = tab.tableSort.Descending
		tab.pageNum = 0
		a.fetchTabPage(tab)
	}
	// Double-click or Enter opens Row Inspector for the selected row
	if tbl.Submitted() && tab.selectedRow >= 0 && tab.selectedRow < len(tab.page.Rows) {
		tab.inspectorNewRow = false
		tab.inspectorOpen = true
	}
}

func (a *App) dbDataFooter(c *ui.Context, tab *dbOpenTab) {
	t := c.Theme()
	pal := Colors(t)
	ui.Row(c).Height(38).Shrink(0).Padding(0, 14).Gap(8).AlignItems(ui.Center).
		BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).Background(t.Background).Children(func() {
		if tab.page != nil {
			from := tab.pageNum*tab.limit + 1
			to := tab.pageNum*tab.limit + len(tab.page.Rows)
			if len(tab.page.Rows) == 0 {
				from = 0
			}
			if tab.structure != nil && tab.structure.RowEstimate >= 0 {
				ui.Text(c, locales.DbFooterRange(from, to, formatCompactInt(tab.structure.RowEstimate))).Font(FontMono).FontSize(11.5).TextColor(pal.MonoText).SingleLine().Shrink(0)
			} else {
				ui.Text(c, locales.DbFooterExact(len(tab.page.Rows))).Font(FontMono).FontSize(11.5).TextColor(pal.MonoText).SingleLine().Shrink(0)
			}
			ui.Text(c, "· "+locales.DbOverviewLatency(int(tab.page.Duration.Milliseconds()))).Font(FontMono).FontSize(11).TextColor(pal.TextFaint).SingleLine().Shrink(0)
			if !tab.inspectorOpen {
				ui.Text(c, "· "+locales.DbFooterHint()).FontSize(11).TextColor(pal.TextFaint).SingleLine().MinWidth(0)
			}
		}
		ui.Box(c).Grow(1).MinWidth(0)

		ui.Row(c).Gap(6).AlignItems(ui.Center).Shrink(0).Children(func() {
			ui.Text(c, locales.DbRowsPerPage()).FontSize(11.5).TextColor(pal.TextFaint).SingleLine().Shrink(0)
			limitOpts := []string{"50", "100", "250", "500"}
			sel := styledSelect(c.Key("db-lim:"+tab.id), &tab.limitLabel, limitOpts).MinWidth(0).Width(68).Height(26).Shrink(0)
			if sel.Changed() {
				if n, err := strconv.Atoi(tab.limitLabel); err == nil && n > 0 {
					tab.limit = n
					tab.pageNum = 0
					a.fetchTabPage(tab)
				}
			}
		})
		ui.Row(c).Gap(4).AlignItems(ui.Center).Shrink(0).Children(func() {
			prevBtn := iconButton(c.Key("db-prev:"+tab.id), "chevron-left", locales.NavBack()).Disabled(tab.pageNum <= 0 || tab.loading)
			prevBtn.OnClick(func() {
				if tab.pageNum > 0 {
					tab.pageNum--
					a.fetchTabPage(tab)
				}
			})
			ui.Text(c, strconv.Itoa(tab.pageNum+1)).Font(FontMono).FontSize(11.5).TextColor(pal.MonoText).SingleLine().Shrink(0)
			hasMore := tab.page != nil && tab.page.HasMore
			nextBtn := iconButton(c.Key("db-next:"+tab.id), "chevron-right", locales.NavForward()).Disabled(!hasMore || tab.loading)
			nextBtn.OnClick(func() {
				if hasMore {
					tab.pageNum++
					a.fetchTabPage(tab)
				}
			})
		})
	})
}

func structureSinglePK(st *dbview.TableStructure) bool {
	if st == nil {
		return false
	}
	pkCount := 0
	for _, col := range st.Columns {
		if col.PrimaryKey {
			pkCount++
		}
	}
	return pkCount == 1
}

func isAutoGeneratedColumn(col dbview.ColumnInfo, singlePK bool) bool {
	if col.AutoIncrement {
		return true
	}
	if !col.PrimaryKey {
		return false
	}
	def := strings.ToLower(col.Default)
	typ := strings.ToLower(col.Type)
	if strings.Contains(def, "nextval") || strings.Contains(def, "auto") || strings.Contains(typ, "serial") {
		return true
	}
	return singlePK && strings.Contains(typ, "int")
}

func isAutoGeneratedPK(col dbview.ColumnInfo, singlePK bool) bool {
	return col.PrimaryKey && isAutoGeneratedColumn(col, singlePK)
}

func inspectorFieldPlaceholder(col dbview.ColumnInfo, val dbview.CellValue, newRow, isEdited, autoGen bool) string {
	if newRow && !isEdited {
		switch {
		case autoGen:
			return locales.DbInspectorAutoPlaceholder()
		case col.Default != "":
			return locales.DbInspectorDefaultPlaceholder(col.Default)
		case col.Nullable:
			return "NULL"
		default:
			return locales.DbInspectorRequiredPlaceholder()
		}
	}
	if val.Null {
		return "NULL"
	}
	return ""
}

func (a *App) duplicateRowIntoInspector(tab *dbOpenTab, rowIdx int) {
	if tab.structure == nil || tab.page == nil || rowIdx < 0 || rowIdx >= len(tab.page.Rows) {
		return
	}
	singlePK := structureSinglePK(tab.structure)
	vals := make(map[string]dbview.CellValue, len(tab.structure.Columns))
	row := tab.page.Rows[rowIdx]
	for _, col := range tab.structure.Columns {
		if isAutoGeneratedPK(col, singlePK) {
			continue
		}
		ci := columnIndex(tab.page.Columns, col.Name)
		if ci < 0 || ci >= len(row) {
			continue
		}
		v := row[ci]
		if re, ok := tab.edits[rowIdx]; ok {
			if ev, ok := re[col.Name]; ok {
				v = ev
			}
		}
		if !v.Null {
			vals[col.Name] = v
		}
	}
	tab.newRowValues = vals
	tab.inspectorNewRow = true
	tab.inspectorOpen = true
	tab.inspectorTab = 0
}

func (a *App) dbRowInspectorPanel(c *ui.Context, tab *dbOpenTab, narrow bool) {
	s := &a.dbView
	t := c.Theme()
	pal := Colors(t)
	hasPK := tab.structure != nil && tab.structure.CanInlineEdit()
	canEdit := hasPK && !s.readOnly

	panelW := float32(400)
	if narrow {
		panelW = 320
	}
	panel := ui.Column(c.Key("db-insp-drawer:" + tab.id)).Width(panelW).Shrink(0).MinHeight(0).
		Radius(12).Clip().Background(t.Background).BorderWidth(1).BorderColor(pal.Divider).
		Transition(drawerEnter)
	panel.Children(func() {
		if tab.structure == nil {
			return
		}
		totalCols := len(tab.structure.Columns)
		rowValid := !tab.inspectorNewRow && tab.page != nil && tab.selectedRow >= 0 && tab.selectedRow < len(tab.page.Rows)

		nonEmptyCount, editsCount := 0, 0
		if rowValid {
			row := tab.page.Rows[tab.selectedRow]
			for ci, col := range tab.page.Columns {
				if ci >= len(row) {
					continue
				}
				v := row[ci]
				if re, ok := tab.edits[tab.selectedRow]; ok {
					if ev, ok := re[col.Name]; ok {
						v = ev
						editsCount++
					}
				}
				if !v.Null && v.Text != "" {
					nonEmptyCount++
				}
			}
		} else if tab.inspectorNewRow {
			editsCount = len(tab.newRowValues)
			nonEmptyCount = editsCount
		}

		// Unified white header (matches Docker/K8s detailFrame header rhythm)
		ui.Column(c).Shrink(0).Background(t.Background).BorderWidth(0, 0, 1, 0).BorderColor(pal.Line).Children(func() {
			// Title row: title + column count badge + uniform 28x28 nav/close icons
			ui.Row(c).Padding(14, 16, 8, 16).Gap(8).AlignItems(ui.Center).Children(func() {
				title := locales.DbInspectorNewRow()
				if rowValid {
					idLabel := strconv.Itoa(tab.selectedRow + 1)
					if len(tab.structure.RowKeyCols) > 0 {
						if ki := columnIndex(tab.page.Columns, tab.structure.RowKeyCols[0]); ki >= 0 && ki < len(tab.page.Rows[tab.selectedRow]) {
							idLabel = tab.page.Rows[tab.selectedRow][ki].DisplayText()
						}
					}
					title = locales.DbInspectorTitle(idLabel)
				}
				ui.Text(c, title).FontSize(14.5).FontWeight(600).SingleLine().Grow(1).MinWidth(0)
				aiTag(c, locales.DbInspectorColsCount(totalCols), pal.Muted, t.TextMuted).Shrink(0)
				ui.Row(c).Gap(iconActionGap).AlignItems(ui.Center).Shrink(0).Children(func() {
					if rowValid {
						kubeIconAction(c.Key("insp-prev"), "chevron-left", locales.DbInspectorPrevRow()).
							Disabled(tab.selectedRow <= 0).OnClick(func() {
							if tab.selectedRow > 0 {
								tab.selectRow(tab.selectedRow - 1)
							}
						})
						kubeIconAction(c.Key("insp-next"), "chevron-right", locales.DbInspectorNextRow()).
							Disabled(tab.selectedRow >= len(tab.page.Rows)-1).OnClick(func() {
							if tab.selectedRow < len(tab.page.Rows)-1 {
								tab.selectRow(tab.selectedRow + 1)
							}
						})
					}
					kubeIconAction(c.Key("insp-close"), "x", locales.OpClose()).OnClick(func() {
						tab.inspectorOpen = false
						tab.inspectorNewRow = false
					})
				})
			})

			// Explicit read-only explanation + 1-click unlock when editing is disabled
			if !canEdit {
				bg, ink, msg := pal.Subtle, t.TextMuted, locales.DbSessionReadOnly()
				if !hasPK {
					bg, ink, msg = pal.WarningSoft, pal.WarningText, locales.DbNoPKNotice()
				} else if s.profile.Env == string(dbview.EnvProd) {
					bg, ink = pal.DangerSoft, pal.DangerText
				}
				ui.Row(c).Margin(0, 16, 8, 16).Padding(7, 10).Radius(8).Gap(8).AlignItems(ui.Center).Background(bg).Children(func() {
					ui.Icon(c, Icon("shield")).Size(12, 12).TextColor(ink).Shrink(0)
					ui.Text(c, msg).FontSize(11).TextColor(ink).Grow(1).MinWidth(0).Wrap()
					if hasPK && s.readOnly {
						ui.Button(c.Key("insp-unlock-ro"), locales.DbUnlockWrite()).Height(24).Shrink(0).OnClick(func() {
							s.readOnly = false
							if a.SetDBReadOnly != nil && s.sessionID != 0 {
								a.SetDBReadOnly(s.sessionID, false)
							}
						})
					}
				})
			}

			// Search field
			ui.Column(c).Padding(0, 16, 8, 16).Children(func() {
				ui.SearchField(c.Key("insp-search:"+tab.id), &tab.inspectorSearch).
					Placeholder(locales.DbInspectorSearch(totalCols)).Height(28)
			})

			// Filter segments + uniform 28x28 action icons (matches Docker detailFrame bar)
			ui.Row(c).Padding(0, 16, 12, 16).Gap(8).AlignItems(ui.Center).Justify(ui.SpaceBetween).Wrap().Children(func() {
				segments(c, "insp-tab:"+tab.id, &tab.inspectorTab, []segment{
					{locales.DbInspectorAll(totalCols), ""},
					{locales.DbInspectorNonEmpty(nonEmptyCount), ""},
					{locales.DbInspectorEdits(editsCount), ""},
				})
				if rowValid {
					ui.Row(c).Gap(iconActionGap).Shrink(0).AlignItems(ui.Center).Children(func() {
						kubeIconAction(c.Key("insp-copy-json"), "copy", locales.DbInspectorCopyJSON()).OnClick(func() {
							c.WriteClipboard(dbview.FormatRowJSON(tab.page.Columns, tab.page.Rows[tab.selectedRow]))
							c.Toast(locales.DbCopiedToast())
						})
						if canEdit {
							kubeIconAction(c.Key("insp-dup-row"), "plus", locales.DbCtxDuplicateRow()).OnClick(func() {
								a.duplicateRowIntoInspector(tab, tab.selectedRow)
							})
							del := tab.deletedRows[tab.selectedRow]
							delLabel := locales.DbInspectorDeleteRow()
							if del {
								delLabel = locales.DbInspectorRestoreRow()
							}
							btn := kubeDangerIconAction(c.Key("insp-del-row"), "trash-2", delLabel)
							if del {
								btn.Background(pal.DangerSoft).BorderColor(t.Danger.Alpha(0.45))
							}
							btn.OnClick(func() {
								if del {
									delete(tab.deletedRows, tab.selectedRow)
								} else {
									tab.deletedRows[tab.selectedRow] = true
								}
							})
						}
					})
				}
			})
		})

		// Body: direct full-width fields inside the white drawer with 1px hairlines
		q := strings.ToLower(strings.TrimSpace(tab.inspectorSearch))
		ui.Scroll(c).Grow(1).MinHeight(0).Children(func() {
			ui.Column(c).Padding(4, 0, 12, 0).Children(func() {
				shown := 0
				for colIdx, col := range tab.structure.Columns {
					if q != "" && !strings.Contains(strings.ToLower(col.Name+" "+col.Type), q) {
						continue
					}
					var val dbview.CellValue
					isEdited := false
					if tab.inspectorNewRow {
						if v, ok := tab.newRowValues[col.Name]; ok {
							val = v
							isEdited = true
						} else {
							val = dbview.CellValue{Null: true}
						}
					} else if rowValid {
						if ci := columnIndex(tab.page.Columns, col.Name); ci >= 0 && ci < len(tab.page.Rows[tab.selectedRow]) {
							val = tab.page.Rows[tab.selectedRow][ci]
						}
						if re, ok := tab.edits[tab.selectedRow]; ok {
							if ev, ok := re[col.Name]; ok {
								val = ev
								isEdited = true
							}
						}
					}
					if tab.inspectorTab == 1 && (val.Null || val.Text == "") {
						continue
					}
					if tab.inspectorTab == 2 && !isEdited {
						continue
					}
					a.dbInspectorField(c, tab, colIdx, col, val, isEdited, canEdit, shown > 0)
					shown++
				}
				if shown == 0 {
					ui.Text(c, locales.DbNoRows()).FontSize(12).TextColor(pal.TextFaint).Padding(16, 16)
				}
			})
		})

		// Footer only needed for staging a new row insert
		if tab.inspectorNewRow {
			ui.Row(c).Shrink(0).Padding(10, 16).Gap(8).AlignItems(ui.Center).
				Background(t.Background).BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).Children(func() {
				plusPrimaryButton(c.Key("insp-stage-ins"), locales.DbInsertRow(), 32).Grow(1).OnClick(func() {
					if len(tab.newRowValues) > 0 {
						cp := make(map[string]dbview.CellValue, len(tab.newRowValues))
						maps.Copy(cp, tab.newRowValues)
						tab.inserts = append(tab.inserts, cp)
					}
					tab.newRowValues = map[string]dbview.CellValue{}
					tab.inspectorNewRow = false
				})
			})
		}
	})
}

func (a *App) dbInspectorField(c *ui.Context, tab *dbOpenTab, colIdx int, col dbview.ColumnInfo, val dbview.CellValue, isEdited, canEdit, divider bool) {
	t := c.Theme()
	pal := Colors(t)

	isJSON := strings.Contains(strings.ToLower(col.Type), "json") || looksLikeJSON(val.Text)
	isLong := len(val.Text) > 90 || strings.Contains(val.Text, "\n")

	cacheKey := fmt.Sprintf("%d:%s", tab.selectedRow, col.Name)
	if tab.inspectorNewRow {
		cacheKey = "new:" + col.Name
	}
	display := val.Text
	if val.Null {
		display = ""
	}
	if isJSON && !isEdited && val.Text != "" {
		if formatted, err := formatJSONPretty(val.Text); err == nil {
			display = formatted
		}
	}
	cur := display
	editable := canEdit && (!col.PrimaryKey || tab.inspectorNewRow)
	autoGen := isAutoGeneratedColumn(col, structureSinglePK(tab.structure))
	hasFK := col.ForeignKey != nil && col.ForeignKey.RefTable != "" && !val.Null && val.Text != ""

	rowBox := ui.Column(c.Key("ifld:"+col.Name)).Padding(10, 16).Gap(5)
	if divider {
		rowBox.BorderWidth(1, 0, 0, 0).BorderColor(pal.Line)
	}
	if isEdited {
		rowBox.Background(pal.WarningSoft.Alpha(0.45))
	}
	rowBox.Children(func() {
		// Fixed 22px meta row prevents any vertical height jump when staging/reverting edits
		// and keeps FK / Expand / NULL / Revert micro-actions neatly inline without overflowing.
		ui.Row(c).Height(22).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Row(c).Grow(1).MinWidth(0).Gap(5).AlignItems(ui.Center).Children(func() {
				nameCol := t.Text
				if isEdited {
					nameCol = pal.WarningText
				}
				ui.Text(c, col.Name).Font(FontMono).FontSize(12).FontWeight(600).TextColor(nameCol).SingleLine().MinWidth(0)
				if col.PrimaryKey {
					ui.Row(c).Height(16).Padding(0, 5).Radius(4).Center().Background(pal.WarningSoft).Shrink(0).Children(func() {
						ui.Text(c, "PK").Font(FontMono).FontSize(9.5).FontWeight(600).TextColor(pal.WarningText).SingleLine()
					})
				}
				if autoGen {
					ui.Row(c).Height(16).Padding(0, 5).Radius(4).Center().Background(pal.InfoSoft).Shrink(0).Children(func() {
						ui.Text(c, "AUTO").Font(FontMono).FontSize(9.5).FontWeight(600).TextColor(pal.InfoText).SingleLine()
					})
				}
				meta := col.Type
				if colIdx >= 10 {
					meta += fmt.Sprintf(" · #%d", colIdx+1)
				}
				if meta != "" {
					ui.Text(c, meta).Font(FontMono).FontSize(10.5).TextColor(pal.TextFaint).SingleLine().MinWidth(0)
				}
			})

			ui.Row(c).Shrink(0).Gap(4).AlignItems(ui.Center).Children(func() {
				if hasFK {
					fk := col.ForeignKey
					fkBtn := ui.ButtonBase(c.Key("fk-jump:"+col.Name)).Height(20).Padding(0, 6).Radius(5).Center().
						Background(pal.InfoSoft).BorderWidth(1).BorderColor(pal.InfoSoft).
						Label(locales.DbInspectorFollowFK(fk.RefTable)).Tooltip(locales.DbInspectorFollowFK(fk.RefTable)).
						OnClick(func() {
							a.openTableTab(cmp.Or(fk.RefSchema, tab.schema), fk.RefTable, []dbview.Filter{
								{Column: fk.RefColumn, Op: dbview.OpEq, Value: val.Text},
							})
						})
					if fkBtn.Hovered() {
						fkBtn.BorderColor(pal.Info.Alpha(0.45))
					}
					fkBtn.Children(func() {
						ui.Text(c, fk.RefTable+" ↗").Font(FontMono).FontSize(10).FontWeight(500).TextColor(pal.InfoText).SingleLine()
					})
				}
				if isJSON && editable && !val.Null && strings.TrimSpace(cur) != "" {
					fmtBtn := ui.ButtonBase(c.Key("fmt-json:"+col.Name)).Height(20).Padding(0, 5).Radius(5).Center().
						BorderWidth(1).BorderColor(ui.Color{}).
						Label(locales.DbJSONFormat()).Tooltip(locales.DbJSONFormat()).
						OnClick(func() {
							formatted, err := formatJSONPretty(cur)
							if err != nil {
								c.Toast(locales.DbJSONInvalid(err.Error()))
								return
							}
							a.applyInspectorChange(tab, col.Name, formatted)
						})
					if fmtBtn.Hovered() {
						fmtBtn.Background(pal.Muted).BorderColor(pal.ControlBorder)
					}
					fmtBtn.Children(func() {
						ui.Text(c, "{}").Font(FontMono).FontSize(10).FontWeight(600).TextColor(t.TextMuted).SingleLine()
					})
				}
				if isJSON || isLong {
					expBtn := ui.ButtonBase(c.Key("exp-fld:"+col.Name)).Size(20, 20).Radius(5).Center().
						BorderWidth(1).BorderColor(ui.Color{}).
						Label(locales.DbInspectorExpand()).Tooltip(locales.DbInspectorExpand()).
						OnClick(func() {
							a.dbExpandDlg = dbExpandDialogState{
								open:     true,
								tabID:    tab.id,
								colName:  col.Name,
								value:    cur,
								editable: editable,
								isJSON:   isJSON,
							}
						})
					if expBtn.Hovered() {
						expBtn.Background(pal.Muted).BorderColor(pal.ControlBorder)
					}
					expBtn.Children(func() {
						ui.Icon(c, Icon("external-link")).Size(12, 12).TextColor(t.TextMuted)
					})
				}
				canSetNull := editable && col.Nullable && (!val.Null || (tab.inspectorNewRow && !isEdited && col.Default != ""))
				if canSetNull {
					nullBtn := ui.ButtonBase(c.Key("null-fld:"+col.Name)).Height(20).Padding(0, 5).Radius(5).Center().
						Background(pal.Muted).BorderWidth(1).BorderColor(pal.Muted).
						Label(locales.DbInspectorSetNull()).Tooltip(locales.DbInspectorSetNull()).
						OnClick(func() {
							if tab.inspectorNewRow {
								tab.newRowValues[col.Name] = dbview.CellValue{Null: true}
							} else {
								a.stageCellEdit(tab, tab.selectedRow, col.Name, dbview.CellValue{Null: true})
							}
						})
					if nullBtn.Hovered() {
						nullBtn.Background(pal.ControlBorder).BorderColor(pal.ControlBorder)
					}
					nullBtn.Children(func() {
						ui.Text(c, "NULL").Font(FontMono).FontSize(9.5).FontWeight(600).TextColor(t.TextMuted).SingleLine()
					})
				}
				if isEdited {
					revBtn := ui.ButtonBase(c.Key("rev:"+col.Name)).Size(20, 20).Radius(5).Center().
						Background(pal.WarningSoft).BorderWidth(1).BorderColor(pal.WarningSoft).
						Label(locales.DbStagedDiscard()).Tooltip(locales.DbStagedDiscard()).
						OnClick(func() {
							if tab.inspectorNewRow {
								delete(tab.newRowValues, col.Name)
								return
							}
							if re, ok := tab.edits[tab.selectedRow]; ok {
								delete(re, col.Name)
								if len(re) == 0 {
									delete(tab.edits, tab.selectedRow)
								}
							}
						})
					if revBtn.Hovered() {
						revBtn.BorderColor(t.Warning.Alpha(0.5))
					}
					revBtn.Children(func() {
						ui.Icon(c, Icon("x")).Size(12, 12).TextColor(pal.WarningText)
					})
				}
			})
		})

		placeholder := inspectorFieldPlaceholder(col, val, tab.inspectorNewRow, isEdited, autoGen)
		if isLong || isJSON {
			ta := ui.TextArea(c.Key("ta:"+cacheKey), &cur).Font(FontMono).Placeholder(placeholder).Height(84).Disabled(!editable)
			if ta.Changed() && editable {
				a.applyInspectorChange(tab, col.Name, cur)
			}
		} else {
			inp := ui.TextInput(c.Key("in:"+cacheKey), &cur).Font(FontMono).Placeholder(placeholder).Height(30).Disabled(!editable)
			if inp.Changed() && editable {
				a.applyInspectorChange(tab, col.Name, cur)
			}
		}
	})
}

func (a *App) applyInspectorChange(tab *dbOpenTab, colName, text string) {
	if tab.inspectorNewRow {
		tab.newRowValues[colName] = dbview.CellValue{Text: text}
		return
	}
	a.stageCellEdit(tab, tab.selectedRow, colName, dbview.CellValue{Text: text})
}

func (a *App) stageCellEdit(tab *dbOpenTab, rowIdx int, colName string, val dbview.CellValue) {
	if rowIdx < 0 || tab.page == nil || rowIdx >= len(tab.page.Rows) {
		return
	}
	if tab.edits == nil {
		tab.edits = map[int]map[string]dbview.CellValue{}
	}
	if tab.edits[rowIdx] == nil {
		tab.edits[rowIdx] = map[string]dbview.CellValue{}
	}
	tab.edits[rowIdx][colName] = val
}

func (a *App) dbStagedBar(c *ui.Context, tab *dbOpenTab) {
	t := c.Theme()
	pal := Colors(t)
	ui.Row(c).Height(44).Shrink(0).Padding(0, 14).Gap(10).Radius(10).AlignItems(ui.Center).
		Background(pal.AccentSoft).BorderWidth(1).BorderColor(t.Accent.Alpha(0.35)).Children(func() {
		ui.Box(c).Size(8, 8).Radius(999).Background(t.Accent).Shrink(0)
		ui.Text(c, locales.DbStagedBar(tab.stagedCount())).FontSize(12.5).FontWeight(600).TextColor(t.Text).Grow(1).MinWidth(0)
		ui.Button(c.Key("staged-discard"), locales.DbStagedDiscard()).Height(28).OnClick(func() {
			tab.edits = map[int]map[string]dbview.CellValue{}
			tab.deletedRows = map[int]bool{}
			tab.inserts = nil
			tab.stagedErr = ""
		})
		ui.PrimaryButton(c.Key("staged-review"), locales.DbStagedReview()).Height(28).Disabled(tab.stagedBusy).OnClick(func() {
			a.openStagedSQLReview(tab)
		})
	})
}

func (a *App) openStagedSQLReview(tab *dbOpenTab) {
	s := &a.dbView
	if tab.structure == nil || tab.page == nil {
		return
	}
	eng := dbview.NormalizeEngine(s.profile.Engine)
	var edits []dbview.RowEdit
	for rIdx, cols := range tab.edits {
		if rIdx < 0 || rIdx >= len(tab.page.Rows) || len(cols) == 0 || tab.deletedRows[rIdx] {
			continue
		}
		edits = append(edits, dbview.RowEdit{
			Kind:      dbview.EditUpdate,
			KeyValues: extractRowKeys(*tab.structure, tab.page, rIdx),
			Changes:   cols,
		})
	}
	for rIdx := range tab.deletedRows {
		if rIdx < 0 || rIdx >= len(tab.page.Rows) {
			continue
		}
		edits = append(edits, dbview.RowEdit{
			Kind:      dbview.EditDelete,
			KeyValues: extractRowKeys(*tab.structure, tab.page, rIdx),
		})
	}
	for _, ins := range tab.inserts {
		if len(ins) == 0 {
			continue
		}
		edits = append(edits, dbview.RowEdit{
			Kind:    dbview.EditInsert,
			Changes: ins,
		})
	}
	plan, err := dbview.BuildStagedSQL(eng, *tab.structure, edits)
	if err != nil {
		tab.stagedErr = err.Error()
		return
	}
	tab.stagedErr = ""
	s.stagedDlgOpen = true
	s.stagedDlgTab = tab.id
	s.stagedDlgPlan = plan
}

func extractRowKeys(st dbview.TableStructure, page *dbview.PageResult, rIdx int) map[string]dbview.CellValue {
	if st.RowKeyKind == dbview.RowKeyRowID && rIdx >= 0 && rIdx < len(page.RowIDs) {
		return map[string]dbview.CellValue{
			"_rowid_": {Text: page.RowIDs[rIdx]},
		}
	}
	row := page.Rows[rIdx]
	out := make(map[string]dbview.CellValue, len(st.RowKeyCols))
	for _, kc := range st.RowKeyCols {
		if ci := columnIndex(page.Columns, kc); ci >= 0 && ci < len(row) {
			out[kc] = row[ci]
		}
	}
	return out
}

func (a *App) exportTablePage(tab *dbOpenTab, format string) {
	if tab.page == nil || a.SaveExportFile == nil {
		return
	}
	cols := columnNames(tab.page.Columns)
	var data []byte
	var err error
	ext := format
	if format == "json" {
		data, err = dbview.ExportJSON(cols, tab.page.Rows)
	} else {
		data, err = dbview.ExportCSV(cols, tab.page.Rows)
	}
	if err != nil {
		tab.pageErr = err.Error()
		return
	}
	a.SaveExportFile(tab.table+"."+ext, strings.ToUpper(ext), []string{ext}, data, func(path string, err error) {
		if err != nil {
			a.planErr = err.Error()
		} else if path != "" {
			a.notice = locales.DbExportSaved(path)
		}
	})
}
