package ui

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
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
	a.NotifyDB()
	a.LoadDBStructure(s.sessionID, tab.schema, tab.table, func(st dbview.TableStructure, err error) {
		if a.dbView.seq != seq {
			return
		}
		if err != nil {
			tab.loading = false
			tab.structErr = err.Error()
			a.NotifyDB()
			return
		}
		tab.structure = &st
		a.NotifyDB()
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
	a.NotifyDB()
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
			a.NotifyDB()
			return
		}
		tab.page = &res
		tab.edits = map[int]map[string]dbview.CellValue{}
		tab.deletedRows = map[int]bool{}
		tab.inserts = nil
		tab.rowEditCache = map[string]string{}
		if tab.selectedRow >= len(res.Rows) {
			tab.selectRow(-1)
		}
		a.NotifyDB()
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

func hiddenColsSignature(hidden map[string]bool) string {
	if len(hidden) == 0 {
		return ""
	}
	keys := make([]string, 0, len(hidden))
	for k, v := range hidden {
		if v {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	return strings.Join(keys, "\x00")
}

func (a *App) dbDataTabView(tab *dbOpenTab) {
	s := &a.dbView

	type gridKey struct {
		loading   bool
		page      *dbview.PageResult
		structure *dbview.TableStructure
		hiddenSig string
		readOnly  bool
	}

	ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Gap(12)).Children(func() {
		a.dbDataToolbar(tab)

		ui.Show(func() bool {
			a.readDB()
			return tab.subView == 1
		}, func() {
			type structViewKey struct {
				err string
				st  *dbview.TableStructure
			}
			ui.ScrollView().Style(style.Grow(1), style.MinHeight(0)).Children(func() {
				ui.DynamicOn(func() structViewKey {
					a.readDB()
					return structViewKey{err: tab.structErr, st: tab.structure}
				}, func(k structViewKey) {
					ui.Column().Style(style.Gap(14), style.Padding(0, 0, 8, 0)).Children(func() {
						if k.err != "" {
							warningRow(k.err)
						} else if k.st == nil {
							tableSkeleton(tab.table)
						} else {
							a.dbStructureSections(*k.st)
						}
					})
				})
			})
		}, func() {
			// Active filter chips bar, No-PK notice, and error banners
			type filterBarKey struct {
				search   string
				raw      string
				sortCol  string
				sortDesc bool
				fltSig   string
			}
			ui.DynamicOn(func() filterBarKey {
				a.readDB()
				var b strings.Builder
				for _, f := range tab.appliedFlt {
					b.WriteString(f.Column)
					b.WriteByte('|')
					b.WriteString(string(f.Op))
					b.WriteByte('|')
					b.WriteString(f.Value)
					b.WriteByte('\n')
				}
				return filterBarKey{
					search:   tab.appliedSearch,
					raw:      tab.appliedRaw,
					sortCol:  tab.sortCol,
					sortDesc: tab.sortDesc,
					fltSig:   b.String(),
				}
			}, func(k filterBarKey) {
				if k.search != "" || k.fltSig != "" || k.raw != "" || k.sortCol != "" {
					a.dbActiveFilterChips(tab)
				}
			})
			ui.Show(func() bool {
				a.readDB()
				return tab.structure != nil && !tab.structure.CanInlineEdit()
			}, func() {
				ui.Row().Style(style.NoShrink(true), style.Gap(8), style.Padding(8, 12), style.Radius(10), style.Align(style.Center), style.Background(pal.WarningSoft), style.BorderWidth(1), style.BorderColor(pal.Divider)).Children(func() {
					ui.Icon(Icon("info")).Style(style.Width(14), style.Height(14), style.TextColor(pal.WarningText), style.NoShrink(true))
					ui.Text(locales.DbNoPKNotice()).Style(style.FontSize(11.5), style.TextColor(pal.WarningText), style.Grow(1), style.MinWidth(0))
				})
			})
			ui.DynamicOn(func() string {
				a.readDB()
				return tab.pageErr
			}, func(errMsg string) {
				if errMsg != "" {
					warningRow(errMsg)
				}
			})
			ui.DynamicOn(func() string {
				a.readDB()
				return tab.stagedErr
			}, func(errMsg string) {
				if errMsg != "" {
					warningRow(errMsg)
				}
			})

			// Main area: resizable split between Data Grid island and Row Inspector island.
			inspWidth := initSig(&s.inspectorWidth, 400)
			inspHidden := func() bool {
				a.readDB()
				return !tab.inspectorOpen
			}
			ui.Split(inspWidth, func() {
				ui.Column().Key("db-grid-card:"+tab.id).Style(style.Width(style.Fill), style.Height(style.Fill), style.MinWidth(0), style.MinHeight(0), style.Radius(12), style.Overflow(style.Clip), style.Background(style.Palette.
					Background), style.BorderWidth(1), style.BorderColor(pal.Divider)).Children(func() {
					ui.DynamicOn(func() gridKey {
						a.readDB()
						return gridKey{
							loading:   tab.loading && tab.page == nil,
							page:      tab.page,
							structure: tab.structure,
							hiddenSig: hiddenColsSignature(tab.hiddenCols),
							readOnly:  s.readOnly,
						}
					}, func(gk gridKey) {
						if gk.loading {
							ui.Column().Style(style.Grow(1), style.Padding(16, 18)).Children(func() { tableSkeleton(tab.table) })
						} else {
							a.dbDataGrid(tab)
						}
					})
					a.dbDataFooter(tab)
				})
			}, func() {
				ui.Show(func() bool {
					a.readDB()
					return tab.inspectorOpen
				}, func() {
					a.dbRowInspectorPanel(tab)
				})
			}).Second().Gap(14).Reset(400).Collapsed(inspHidden).Limits(ui.SplitLimits{
				FirstMin:  380,
				SecondMin: 280,
				SecondMax: 640,
			}).Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill))

			// Bottom staged SQL diff bar
			ui.Show(func() bool {
				a.readDB()
				return tab.stagedCount() > 0
			}, func() {
				a.dbStagedBar(tab)
			})
		})
	})
}

func (a *App) dbDataToolbar(tab *dbOpenTab) {
	c := ui.Current()
	s := &a.dbView

	subViewSig := boundSignal(func() int {
		a.readDB()
		return tab.subView
	}, func(v int) {
		tab.subView = v
		a.NotifyDB()
	})
	searchSig := boundSignal(func() string {
		a.readDB()
		return tab.quickSearch
	}, func(v string) {
		tab.quickSearch = v
	})
	filterOpenSig := boundSignal(func() bool {
		a.readDB()
		return tab.filterOpen
	}, func(v bool) {
		tab.filterOpen = v
		a.NotifyDB()
	})
	colsOpenSig := ui.NewSignal(tab.colsOpen)
	exportOpenSig := ui.NewSignal(tab.exportOpen)

	ui.Row().Style(style.NoShrink(true), style.Gap(8), style.Align(style.Center), style.Wrap(true)).Children(func() {
		segments("db-sub:"+tab.id, subViewSig, []segment{
			{locales.DbSubData(), ""},
			{locales.DbSubStructure(), ""},
		})

		ui.Show(func() bool {
			return subViewSig.Get() == 1
		}, func() {
			// Structure subview: show table summary + Copy DDL + Open in SQL (hide data-only controls).
			ui.Show(func() bool {
				a.readDB()
				return tab.structure != nil
			}, func() {
				ui.Text(func() string {
					a.readDB()
					if tab.structure == nil {
						return ""
					}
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
					return title + " · " + strings.Join(meta, " · ")
				}).Style(style.Font(FontMono), style.FontSize(11.5), style.TextColor(pal.TextFaint), style.SingleLine(true), style.MinWidth(0))
			})
			ui.Box().Style(style.Grow(1), style.MinWidth(0))
			ui.Show(func() bool {
				a.readDB()
				return tab.structure != nil && tab.structure.DDL != ""
			}, func() {
				ui.Button(locales.DbStructureCopyDDL()).Key("tbl-copy-ddl:"+tab.id).Style(style.Height(28), style.NoShrink(true)).OnClick(func() {
					if tab.structure != nil {
						c.WriteClipboard(tab.structure.DDL)
						c.Toast(locales.DbStructureDDLCopied())
					}
				})
			})
			ui.Button(locales.DbOpenInSQL()).Key("db-tosql-str:"+tab.id).Style(style.Height(28), style.NoShrink(true)).OnClick(func() {
				eng := dbview.NormalizeEngine(s.profile.Engine)
				q := "SELECT * FROM " + dbview.QuoteTable(eng, tab.schema, tab.table) + " LIMIT 100;"
				a.openNewSQLTab(q)
			})
		}, func() {
			// Quick full-row search across non-binary columns
			ui.SearchField(searchSig).
				Placeholder(locales.DbDataSearch()).
				OnSubmit(func() {
					if tab.searchCancel != nil {
						tab.searchCancel()
						tab.searchCancel = nil
					}
					tab.searchDirtyAt = time.Time{}
					trimmed := strings.TrimSpace(tab.quickSearch)
					if trimmed != tab.appliedSearch {
						tab.appliedSearch = trimmed
						tab.pageNum = 0
						a.fetchTabPage(tab)
					}
				}).
				OnChange(func() {
					if tab.searchCancel != nil {
						tab.searchCancel()
						tab.searchCancel = nil
					}
					trimmed := strings.TrimSpace(searchSig.Peek())
					tab.quickSearch = searchSig.Peek()
					switch trimmed {
					case tab.appliedSearch:
						tab.searchDirtyAt = time.Time{}
					case "":
						tab.searchDirtyAt = time.Time{}
						tab.appliedSearch = ""
						tab.pageNum = 0
						a.fetchTabPage(tab)
					default:
						tab.searchDirtyAt = time.Now()
						tab.searchCancel = c.After(dbQuickSearchDebounce, func() {
							tab.searchCancel = nil
							tab.searchDirtyAt = time.Time{}
							cur := strings.TrimSpace(tab.quickSearch)
							if cur != tab.appliedSearch {
								tab.appliedSearch = cur
								tab.pageNum = 0
								a.fetchTabPage(tab)
							}
						})
					}
				}).
				Key("db-search:"+tab.id).
				Label(locales.DbDataSearch()).
				Style(style.Height(controlHeight), style.Width(210), style.MinWidth(130), style.Shrink(1))

			// Filter button + popover
			fltBtn := ui.Button(func() string {
				a.readDB()
				fltCount := len(tab.appliedFlt)
				if tab.appliedRaw != "" {
					fltCount++
				}
				if fltCount > 0 {
					return locales.DbFilterActive(fltCount)
				}
				return locales.DbFilterBtn()
			}).Key("db-flt:"+tab.id).Style(style.Height(28), style.NoShrink(true))
			fltBtn.OnClick(func() {
				next := !filterOpenSig.Peek()
				if next && len(tab.filterDrafts) == 0 && tab.structure != nil && len(tab.structure.Columns) > 0 {
					tab.filterDrafts = []dbFilterDraft{{column: tab.structure.Columns[0].Name, op: "="}}
				}
				filterOpenSig.Set(next)
			})
			styledPopover(fltBtn, filterOpenSig, func() {
				a.dbFilterPopover(tab)
			})

			// Columns visibility popover
			ui.Show(func() bool {
				a.readDB()
				return tab.structure != nil && len(tab.structure.Columns) > 0
			}, func() {
				colBtn := ui.Button(func() string {
					a.readDB()
					if tab.structure == nil {
						return ""
					}
					totalCols := len(tab.structure.Columns)
					shownCols := 0
					for _, col := range tab.structure.Columns {
						if !tab.hiddenCols[col.Name] {
							shownCols++
						}
					}
					return locales.DbColumnsBtn(shownCols, totalCols)
				}).Key("db-cols:"+tab.id).Style(style.Height(28), style.NoShrink(true))
				colBtn.OnClick(func() {
					colsOpenSig.Set(!colsOpenSig.Peek())
				})
				styledPopover(colBtn, colsOpenSig, func() {
					a.dbColumnsPopover(tab)
				})
			})

			ui.Box().Style(style.Grow(1), style.MinWidth(0))

			// + Insert Row
			ui.Show(func() bool {
				a.readDB()
				return tab.structure != nil && tab.structure.CanInlineEdit() && !s.readOnly
			}, func() {
				plusActionButton(locales.DbInsertRow(), 28).Key("db-insert-row:" + tab.id).Style(style.NoShrink(true)).OnClick(func() {
					tab.inspectorNewRow = true
					tab.inspectorOpen = true
					tab.newRowValues = map[string]dbview.CellValue{}
					a.NotifyDB()
				})
			})

			// Export CSV / JSON
			expBtn := ui.Button(locales.DbExportBtn()).Key("db-exp:"+tab.id).Style(style.Height(28), style.NoShrink(true))
			expBtn.OnClick(func() {
				exportOpenSig.Set(!exportOpenSig.Peek())
			})
			styledPopover(expBtn, exportOpenSig, func() {
				ui.Column().Style(style.Width(210), style.Padding(6), style.Gap(2)).Children(func() {
					a.dbSwitchRow("exp-csv", "lucide/download", locales.DbExportCSV(), "", false, func() {
						exportOpenSig.Set(false)
						a.exportTablePage(tab, "csv")
					})
					a.dbSwitchRow("exp-json", "lucide/download", locales.DbExportJSON(), "", false, func() {
						exportOpenSig.Set(false)
						a.exportTablePage(tab, "json")
					})
				})
			})

			// Open current SELECT in new SQL tab
			ui.Button(locales.DbOpenInSQL()).Key("db-tosql:"+tab.id).Style(style.Height(28), style.NoShrink(true)).OnClick(func() {
				eng := dbview.NormalizeEngine(s.profile.Engine)
				q := "SELECT * FROM " + dbview.QuoteTable(eng, tab.schema, tab.table) + " LIMIT 100;"
				a.openNewSQLTab(q)
			})

			// Toggle Row Inspector
			ui.Button(locales.DbInspectorToggle()).Key("db-insp:"+tab.id).Style(
				style.Height(28), style.NoShrink(true),
				style.Dynamic(func() style.Attr {
					a.readDB()
					if tab.inspectorOpen {
						return style.Of(style.Background(pal.AccentSoft), style.BorderColor(style.Palette.Accent.Alpha(0.55)))
					}
					return style.Of()
				}),
			).OnClick(func() {
				tab.inspectorOpen = !tab.inspectorOpen
				tab.inspectorNewRow = false
				if tab.inspectorOpen && tab.selectedRow < 0 && tab.page != nil && len(tab.page.Rows) > 0 {
					tab.selectRow(0)
				}
				a.NotifyDB()
			})
		})
	})
}

func (a *App) dbActiveFilterChips(tab *dbOpenTab) {
	ui.Row().Style(style.NoShrink(true), style.Gap(6), style.Padding(6, 10), style.Radius(10), style.Align(style.Center), style.Wrap(true), style.BorderWidth(1), style.BorderColor(pal.Divider), style.Background(pal.Subtle)).Children(func() {
		if tab.appliedSearch != "" {
			a.dbRemovableChip("fchip-search", `"`+tab.appliedSearch+`"`, pal.AccentSoft, pal.AccentInk, func() {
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
				ui.Text(cmp.Or(tab.appliedJoin, "AND")).Style(style.Font(FontMono), style.FontSize(10.5), style.TextColor(pal.TextFaint))
			}
			label := f.Column + " " + string(f.Op)
			if f.Op != dbview.OpIsNull && f.Op != dbview.OpIsNotNull {
				label += " " + f.Value
			}
			a.dbRemovableChip("fchip:"+strconv.Itoa(idx), label, pal.AccentSoft, pal.AccentInk, func() {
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
			a.dbRemovableChip("fchip-raw", "WHERE "+tab.appliedRaw, pal.AccentSoft, pal.AccentInk, func() {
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
			a.dbRemovableChip("fchip-sort", arrow+tab.sortCol, pal.Muted, style.Palette.Text, func() {
				tab.sortCol = ""
				tab.sortDesc = false
				tab.tableSort = ui.SortOrder{}
				tab.ensureTableSort().Set(ui.SortOrder{})
				tab.pageNum = 0
				a.fetchTabPage(tab)
			})
		}
		ui.Button(locales.DbFilterReset()).Key("fchip-reset").Style(style.Height(22)).OnClick(func() {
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
			tab.ensureTableSort().Set(ui.SortOrder{})
			tab.pageNum = 0
			a.fetchTabPage(tab)
		})
	})
}

func (a *App) dbRemovableChip(key, label string, bg, fg style.Color, onRemove func()) {
	ui.Row().Key(key).Style(style.Height(24), style.Radius(6), style.Padding(0, 4, 0, 8), style.Gap(4), style.Align(style.Center), style.Background(bg)).Children(func() {
		ui.Text(label).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(fg), style.SingleLine(true))
		btn := ui.ButtonBase().Key("x").Style(style.Width(16), style.Height(16), style.Align(style.Center), style.Justify(style.Center), style.Radius(4)).Label(locales.OpClose()).OnClick(onRemove)
		btn.Children(func() {
			ui.Icon(Icon("x")).Style(style.Width(10), style.Height(10), style.TextColor(fg))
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
	a.NotifyDB()
	a.fetchTabPage(tab)
}

func (a *App) dbFilterPopover(tab *dbOpenTab) {
	var colNames []string
	if tab.structure != nil {
		for _, col := range tab.structure.Columns {
			colNames = append(colNames, col.Name)
		}
	}
	opsList := []string{"=", "!=", ">", ">=", "<", "<=", "LIKE", "ILIKE", "IN", "IS NULL", "IS NOT NULL"}

	modeSig := ui.NewSignal(tab.filterMode)
	joinSig := ui.NewSignal(tab.filterJoin)
	rawSig := ui.NewSignal(tab.rawWhere)
	syncFilter := func() {
		tab.filterMode = modeSig.Peek()
		tab.filterJoin = joinSig.Peek()
		tab.rawWhere = rawSig.Peek()
	}
	ui.OnCleanup(syncFilter)

	ui.Column().Style(style.Width(520), style.Padding(12), style.Gap(10)).Children(func() {
		ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
			segments("flt-mode:"+tab.id, modeSig, []segment{
				{locales.DbFilterVisual(), ""},
				{locales.DbFilterRawWhere(), ""},
			})
			ui.Box().Style(style.Grow(1))
			ui.Show(func() bool { return modeSig.Get() == 0 }, func() {
				styledSelect(joinSig, []string{"AND", "OR"}).Style(style.MinWidth(0), style.Width(76), style.Height(26))
			})
		})

		ui.Show(func() bool { return modeSig.Get() == 1 }, func() {
			ui.TextInput(rawSig).Placeholder(locales.DbFilterRawPlaceholder()).OnSubmit(func() {
				syncFilter()
				a.applyTabFilter(tab)
			}).Key("flt-raw:"+tab.id).Style(style.Font(FontMono), style.Height(30))
		}, func() {
			ui.DynamicOn(func() int {
				a.readDB()
				return len(tab.filterDrafts)
			}, func(_ int) {
				for i := range tab.filterDrafts {
					idx := i
					colSig := ui.NewSignal(tab.filterDrafts[idx].column)
					ui.Watch(colSig.Get, func(v, _ string) {
						if idx < len(tab.filterDrafts) {
							tab.filterDrafts[idx].column = v
						}
					})
					opSig := ui.NewSignal(tab.filterDrafts[idx].op)
					ui.Watch(opSig.Get, func(v, _ string) {
						if idx < len(tab.filterDrafts) {
							tab.filterDrafts[idx].op = v
						}
					})
					valSig := ui.NewSignal(tab.filterDrafts[idx].value)
					ui.Watch(valSig.Get, func(v, _ string) {
						if idx < len(tab.filterDrafts) {
							tab.filterDrafts[idx].value = v
						}
					})
					ui.Row().Key("frule:"+strconv.Itoa(idx)).Style(style.Gap(6), style.Align(style.Center)).Children(func() {
						if len(colNames) > 0 {
							ui.Combobox(colSig, colNames).Key("col").
								Label(locales.DbStructureColumns()).Style(style.Width(180), style.Height(28))
						}
						styledSelect(opSig, opsList).Style(style.Width(104), style.Height(28))
						ui.Show(func() bool {
							op := opSig.Get()
							return op != "IS NULL" && op != "IS NOT NULL"
						}, func() {
							ui.TextInput(valSig).Placeholder(func() string {
								op := opSig.Get()
								if op == "LIKE" || op == "ILIKE" {
									return "%value%"
								}
								return ""
							}).OnSubmit(func() {
								syncFilter()
								a.applyTabFilter(tab)
							}).Key("val").Style(style.Font(FontMono), style.Grow(1), style.MinWidth(0), style.Height(28))
						}, func() {
							ui.Box().Style(style.Grow(1))
						})
						kubeIconAction("x", locales.OpClose()).OnClick(func() {
							if idx < len(tab.filterDrafts) {
								tab.filterDrafts = slices.Delete(slices.Clone(tab.filterDrafts), idx, idx+1)
								a.NotifyDB()
							}
						})
					})
				}
			})
			plusActionButton(locales.DbFilterAddRule(), 26).Key("flt-add-rule").OnClick(func() {
				col := ""
				if len(colNames) > 0 {
					col = colNames[0]
				}
				tab.filterDrafts = append(tab.filterDrafts, dbFilterDraft{column: col, op: "="})
				a.NotifyDB()
			})
		})

		ui.Row().Style(style.Gap(8), style.Padding(4, 0, 0, 0), style.BorderColor(pal.Line), style.Justify(style.End), style.BorderWidth(1, 0, 0, 0)).Children(func() {
			ui.Button(locales.DbFilterReset()).Key("flt-clear").Style(style.Height(28)).OnClick(func() {
				tab.appliedFlt = nil
				tab.filterDrafts = nil
				tab.appliedRaw = ""
				tab.rawWhere = ""
				rawSig.Set("")
				tab.filterOpen = false
				tab.pageNum = 0
				a.NotifyDB()
				a.fetchTabPage(tab)
			})
			ui.PrimaryButton(locales.DbFilterApply()).Key("flt-apply").Style(style.Height(28)).OnClick(func() {
				syncFilter()
				a.applyTabFilter(tab)
			})
		})
	})
}

func (a *App) dbColumnsPopover(tab *dbOpenTab) {
	colsSearchSig := ui.NewSignal(tab.colsSearch)
	ui.OnCleanup(func() { tab.colsSearch = colsSearchSig.Peek() })

	ui.Column().Style(style.Width(280), style.Padding(10), style.Gap(8)).Children(func() {
		ui.SearchField(colsSearchSig).Placeholder(locales.DbColumnsSearch()).Key("cols-q:" + tab.id).Style(style.Height(28))
		ui.ScrollView().Style(style.MaxHeight(260)).Children(func() {
			ui.Column().Style(style.Gap(2)).Children(func() {
				ui.For(func() []dbview.ColumnInfo {
					a.readDB()
					if tab.structure == nil {
						return nil
					}
					q := strings.ToLower(strings.TrimSpace(colsSearchSig.Get()))
					if q == "" {
						return tab.structure.Columns
					}
					var matched []dbview.ColumnInfo
					for _, col := range tab.structure.Columns {
						if strings.Contains(strings.ToLower(col.Name+" "+col.Type), q) {
							matched = append(matched, col)
						}
					}
					return matched
				}, func(col dbview.ColumnInfo) string {
					return col.Name
				}, func(col dbview.ColumnInfo) {
					colName := col.Name
					visSig := boundSignal(func() bool {
						a.readDB()
						return !tab.hiddenCols[colName]
					}, func(vis bool) {
						if tab.hiddenCols == nil {
							tab.hiddenCols = map[string]bool{}
						}
						if vis {
							delete(tab.hiddenCols, colName)
						} else {
							tab.hiddenCols[colName] = true
						}
						a.NotifyDB()
					})
					row := ui.Row().Key("colvis:"+colName).Style(style.Gap(8), style.Padding(4, 6), style.Align(style.Center))
					row.Children(func() {
						ui.Checkbox(visSig, colName).Key("cb")
						ui.Box().Style(style.Grow(1))
						ui.Text(col.Type).Style(style.Font(FontMono), style.FontSize(10.5), style.TextColor(pal.TextFaint), style.SingleLine(true))
					})
				})
			})
		})
		ui.Row().Style(style.Gap(6), style.Padding(6, 0, 0, 0), style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0)).Children(func() {
			ui.Button(locales.DbColumnsShowAll()).Key("cols-all").Style(style.Height(26)).OnClick(func() {
				tab.hiddenCols = map[string]bool{}
				a.NotifyDB()
			})
			ui.Button(locales.DbColumnsReset()).Key("cols-reset").Style(style.Height(26)).OnClick(func() {
				tab.hiddenCols = map[string]bool{}
				tab.ensureTableLayout().Set(ui.TableLayout{})
				a.NotifyDB()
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

func (a *App) dbDataGrid(tab *dbOpenTab) {
	c := ui.Current()
	s := &a.dbView
	if tab.page == nil || len(tab.page.Columns) == 0 {
		ui.Column().Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center), style.Padding(24)).Children(func() {
			ui.Text(locales.DbNoRows()).Style(style.FontSize(13), style.TextColor(style.Palette.TextMuted))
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
		ui.Column().Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center), style.Padding(24)).Children(func() {
			ui.Text(locales.DbNoRows()).Style(style.FontSize(13), style.TextColor(style.Palette.TextMuted))
		})
		return
	}

	if len(tab.page.Rows) == 0 {
		ui.Column().Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center), style.Padding(24)).Children(func() {
			ui.Text(locales.DbNoRows()).Style(style.FontSize(13), style.TextColor(style.Palette.TextMuted))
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

	// Keep sort and row selection signals aligned with tab state.
	rowSel := tab.ensureRowSel()
	cellsSig := tab.ensureTableCells()
	layoutSig := tab.ensureTableLayout()
	sortSig := tab.ensureTableSort()
	curSort := ui.SortOrder{Column: tab.sortCol, Descending: tab.sortDesc}
	tab.tableSort = curSort
	ui.Watch(func() ui.SortOrder {
		a.readDB()
		return ui.SortOrder{Column: tab.sortCol, Descending: tab.sortDesc}
	}, func(o, _ ui.SortOrder) {
		tab.tableSort = o
		if sortSig.Peek() != o {
			sortSig.Set(o)
		}
	})
	if tab.selectedRow >= 0 && tab.selectedRow < len(tab.page.Rows) && !rowSel.PeekHas(tab.selectedRow) {
		tab.selectRow(tab.selectedRow)
	}
	canEdit := tab.structure != nil && tab.structure.CanInlineEdit() && !s.readOnly

	// Sync table header sort clicks back to tab state and re-fetch.
	ui.Watch(sortSig.Get, func(o, _ ui.SortOrder) {
		if o.Column != tab.sortCol || o.Descending != tab.sortDesc {
			tab.tableSort = o
			tab.sortCol = o.Column
			tab.sortDesc = o.Descending
			tab.pageNum = 0
			a.fetchTabPage(tab)
		}
	})

	// Sync table row selection back to tab.selectedRow for the Row Inspector & 3px bar.
	ui.Effect(func() {
		keys := rowSel.Keys()
		next := -1
		if len(keys) > 0 {
			if rowSel.Has(tab.selectedRow) {
				next = tab.selectedRow
			} else {
				next = keys[0]
			}
		}
		if next != tab.selectedRow {
			tab.selectedRow = next
			a.NotifyDB()
		}
	})

	rows := make([]int, len(tab.page.Rows))
	for i := range rows {
		rows[i] = i
	}

	tbl := ui.Table(rows, func(r int) int { return r }, tableCols, func(row, col int) {
		if row < 0 || row >= len(tab.page.Rows) || col < 0 || col >= len(visIndices) {
			return
		}
		ci := visIndices[col]
		if ci >= len(tab.page.Rows[row]) {
			return
		}
		colName := tab.page.Columns[ci].Name
		cellRow := ui.Row().Style(
			style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Center), style.Gap(5),
			style.Dynamic(func() style.Attr {
				a.readDB()
				if tab.deletedRows[row] {
					return style.Of(style.Background(pal.DangerSoft), style.Padding(0, 4), style.Radius(4))
				}
				if rowEdits, ok := tab.edits[row]; ok {
					if _, ok := rowEdits[colName]; ok {
						return style.Of(style.Background(pal.WarningSoft), style.Padding(0, 4), style.Radius(4))
					}
				}
				return style.Of()
			}),
		)
		cellRow.DrawOver(func(p *ui.Painter, r ui.Rect) {
			padX := p.Theme().Space(2.5)
			// Edge-to-edge 1px horizontal and vertical gridlines across the cell box.
			p.Fill(ui.Rect{X: r.X - padX, Y: r.Y + r.H - 1, W: r.W + 2*padX, H: 1}, pal.Line, 0)
			p.Fill(ui.Rect{X: r.X + r.W + padX - 1, Y: r.Y, W: 1, H: r.H}, pal.Line, 0)
			if col == 0 && (row == tab.selectedRow || rowSel.PeekHas(row)) {
				p.Fill(ui.Rect{X: r.X - padX, Y: r.Y, W: 3, H: r.H}, style.Palette.Accent, 0)
			}
		})
		if col == 0 {
			ui.Effect(func() {
				a.readDB()
				_ = rowSel.Has(row)
				cellRow.Repaint()
			})
		}
		cellRow.Children(func() {
			type cellRenderKey struct {
				kind    uint8 // 0=null, 1=empty, 2=text
				preview string
				deleted bool
				edited  bool
			}
			ui.DynamicOn(func() cellRenderKey {
				a.readDB()
				val := tab.page.Rows[row][ci]
				edited := false
				if rowEdits, ok := tab.edits[row]; ok {
					if ev, ok := rowEdits[colName]; ok {
						val = ev
						edited = true
					}
				}
				deleted := tab.deletedRows[row]
				if val.Null {
					return cellRenderKey{kind: 0}
				}
				if val.Text == "" {
					return cellRenderKey{kind: 1}
				}
				return cellRenderKey{
					kind:    2,
					preview: dbview.GridPreview(val, 48),
					deleted: deleted,
					edited:  edited,
				}
			}, func(k cellRenderKey) {
				switch k.kind {
				case 0:
					ui.Row().Style(style.Padding(1, 5), style.Radius(4), style.Background(pal.Muted)).Children(func() {
						ui.Text("NULL").Style(style.Font(FontMono), style.FontSize(10.5), style.TextColor(pal.TextFaint), style.SingleLine(true))
					})
				case 1:
					ui.Text(`""`).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint), style.SingleLine(true))
				default:
					fg := style.Palette.Text
					if k.deleted {
						fg = pal.DangerText
					} else if k.edited {
						fg = pal.WarningText
					}
					ui.Text(k.preview).Style(style.Font(FontMono), style.FontSize(11.5), style.TextColor(fg), style.SingleLine(true), style.MinWidth(0))
				}
			})
		})
	}).
		RowHeight(34).
		VirtualColumns().
		Sort(sortSig).
		Columns(layoutSig).
		SelectMany(rowSel).
		CellSelect(cellsSig).
		CellsStyle(ui.CellsStyle{
			Cell:     style.Palette.Accent.Alpha(0.18),
			CellText: style.Palette.Accent.Alpha(0.75),
			Row:      pal.AccentSoft,
		}).
		HeaderCell(func(_ ui.Element, col int) {
			if col == 0 && pinnedIdx >= 0 {
				ui.Icon(Icon("pin")).Style(style.Width(11), style.Height(11), style.TextColor(style.Palette.Accent), style.NoShrink(true))
			}
		}).
		CellMenu(func(m *ui.Menu, row, col int) {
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
			m.Item(locales.DbCtxOpenInspector()).OnClick(func() {
				tab.selectRow(row)
				tab.inspectorNewRow = false
				tab.inspectorOpen = true
				a.NotifyDB()
			})
			m.Item(locales.DbCtxCopyValue()).OnClick(func() {
				c.WriteClipboard(val.DisplayText())
				c.Toast(locales.DbCopiedToast())
			})
			m.Item(locales.DbCtxCopyRowJSON()).OnClick(func() {
				c.WriteClipboard(dbview.FormatRowJSON(tab.page.Columns, tab.page.Rows[row]))
				c.Toast(locales.DbCopiedToast())
			})
			m.Item(locales.DbCtxCopyRowInsert()).OnClick(func() {
				eng := dbview.NormalizeEngine(s.profile.Engine)
				c.WriteClipboard(dbview.FormatRowInsert(eng, tab.schema, tab.table, tab.page.Columns, tab.page.Rows[row]))
				c.Toast(locales.DbCopiedToast())
			})
			m.Separator()
			if !val.Null {
				m.Item(locales.DbCtxFilterByValue()).OnClick(func() {
					tab.appliedFlt = append(tab.appliedFlt, dbview.Filter{Column: colName, Op: dbview.OpEq, Value: val.Text})
					tab.pageNum = 0
					a.fetchTabPage(tab)
				})
			}
			if canEdit {
				m.Separator()
				m.Item(locales.DbCtxDuplicateRow()).OnClick(func() {
					a.duplicateRowIntoInspector(tab, row)
				})
				m.Item(locales.DbCtxSetNull()).OnClick(func() {
					a.stageCellEdit(tab, row, colName, dbview.CellValue{Null: true})
				})
				m.Item(locales.DbCtxDeleteRow()).OnClick(func() {
					tab.deletedRows[row] = !tab.deletedRows[row]
					if !tab.deletedRows[row] {
						delete(tab.deletedRows, row)
					}
					a.NotifyDB()
				})
			}
		}).
		OnActivate(func(row int) {
			if row >= 0 && row < len(tab.page.Rows) {
				tab.selectRow(row)
				tab.inspectorNewRow = false
				tab.inspectorOpen = true
				a.NotifyDB()
			}
		}).
		Style(style.Grow(1), style.MinHeight(0))

	tbl.Key("db-grid:"+tab.id).OnShortcut(ui.Cmd, ui.KeyC, func() {
		if txt, ok := formatTableCellCopy(tbl.SelectedColumns(), cellsSig.Peek().Cursor, rowSel, tab.selectedRow, colIDs, len(tab.page.Rows), func(r, colPos int) string {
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
}

func (a *App) dbDataFooter(tab *dbOpenTab) {
	limitSig := ui.NewSignal(tab.limitLabel)
	ui.Watch(limitSig.Get, func(v, _ string) {
		tab.limitLabel = v
		if n, err := strconv.Atoi(v); err == nil && n > 0 && n != tab.limit {
			tab.limit = n
			tab.pageNum = 0
			a.fetchTabPage(tab)
		}
	})

	ui.Row().Style(style.Height(38), style.NoShrink(true), style.Padding(0, 14), style.Gap(8), style.Align(style.Center), style.BorderColor(pal.Line), style.Background(style.Palette.
		Background), style.BorderWidth(1, 0, 0, 0)).Children(func() {
		ui.Show(func() bool {
			a.readDB()
			return tab.page != nil
		}, func() {
			ui.Text(func() string {
				a.readDB()
				if tab.page == nil {
					return ""
				}
				from := tab.pageNum*tab.limit + 1
				to := tab.pageNum*tab.limit + len(tab.page.Rows)
				if len(tab.page.Rows) == 0 {
					from = 0
				}
				if tab.structure != nil && tab.structure.RowEstimate >= 0 {
					return locales.DbFooterRange(from, to, formatCompactInt(tab.structure.RowEstimate))
				}
				return locales.DbFooterExact(len(tab.page.Rows))
			}).Style(style.Font(FontMono), style.FontSize(11.5), style.TextColor(pal.MonoText), style.SingleLine(true), style.NoShrink(true))
			ui.Text(func() string {
				a.readDB()
				if tab.page == nil {
					return ""
				}
				return "· " + locales.DbOverviewLatency(int(tab.page.Duration.Milliseconds()))
			}).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint), style.SingleLine(true), style.NoShrink(true))
			ui.Show(func() bool {
				a.readDB()
				return !tab.inspectorOpen
			}, func() {
				ui.Text("· "+locales.DbFooterHint()).Style(style.FontSize(11), style.TextColor(pal.TextFaint), style.SingleLine(true), style.MinWidth(0))
			})
		})
		ui.Box().Style(style.Grow(1), style.MinWidth(0))

		ui.Row().Style(style.Gap(6), style.Align(style.Center), style.NoShrink(true)).Children(func() {
			ui.Text(locales.DbRowsPerPage()).Style(style.FontSize(11.5), style.TextColor(pal.TextFaint), style.SingleLine(true), style.NoShrink(true))
			limitOpts := []string{"50", "100", "250", "500"}
			styledSelect(limitSig, limitOpts).Style(style.MinWidth(0), style.Width(68), style.Height(26), style.NoShrink(true))
		})
		ui.Row().Style(style.Gap(4), style.Align(style.Center), style.NoShrink(true)).Children(func() {
			prevBtn := iconButton("chevron-left", locales.NavBack()).Disabled(func() bool {
				a.readDB()
				return tab.pageNum <= 0 || tab.loading
			})
			prevBtn.OnClick(func() {
				if tab.pageNum > 0 {
					tab.pageNum--
					a.fetchTabPage(tab)
				}
			})
			ui.Text(func() string {
				a.readDB()
				return strconv.Itoa(tab.pageNum + 1)
			}).Style(style.Font(FontMono), style.FontSize(11.5), style.TextColor(pal.MonoText), style.SingleLine(true), style.NoShrink(true))
			nextBtn := iconButton("chevron-right", locales.NavForward()).Disabled(func() bool {
				a.readDB()
				hasMore := tab.page != nil && tab.page.HasMore
				return !hasMore || tab.loading
			})
			nextBtn.OnClick(func() {
				if tab.page != nil && tab.page.HasMore {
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
	a.NotifyDB()
}

func (a *App) dbRowInspectorPanel(tab *dbOpenTab) {
	c := ui.Current()
	s := &a.dbView

	inspSearchSig := ui.NewSignal(tab.inspectorSearch)
	ui.OnCleanup(func() { tab.inspectorSearch = inspSearchSig.Peek() })
	inspTabSig := boundSignal(func() int {
		a.readDB()
		return tab.inspectorTab
	}, func(v int) {
		tab.inspectorTab = v
		a.NotifyDB()
	})

	type inspBodyKey struct {
		selectedRow int
		newRow      bool
		inspTab     int
		search      string
		page        *dbview.PageResult
		structure   *dbview.TableStructure
		readOnly    bool
	}

	panel := ui.Column().Key("db-insp-drawer:"+tab.id).Style(
		style.Width(style.Fill), style.Height(style.Fill), style.MinHeight(0),
		style.Radius(12), style.Overflow(style.Clip),
		style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(pal.Divider), drawerEnter,
	)
	panel.Children(func() {
		// Unified white header (matches Docker/K8s detailFrame header rhythm)
		ui.Column().Style(style.NoShrink(true), style.Background(style.Palette.Background), style.BorderColor(pal.Line), style.BorderWidth(0, 0, 1, 0)).Children(func() {
			type inspHeadKey struct {
				hasStruct bool
				rowValid  bool
				canEdit   bool
				hasPK     bool
				readOnly  bool
				isProd    bool
				totalCols int
			}
			ui.DynamicOn(func() inspHeadKey {
				a.readDB()
				if tab.structure == nil {
					return inspHeadKey{}
				}
				hasPK := tab.structure.CanInlineEdit()
				return inspHeadKey{
					hasStruct: true,
					rowValid:  !tab.inspectorNewRow && tab.page != nil && tab.selectedRow >= 0 && tab.selectedRow < len(tab.page.Rows),
					canEdit:   hasPK && !s.readOnly,
					hasPK:     hasPK,
					readOnly:  s.readOnly,
					isProd:    s.profile.Env == string(dbview.EnvProd),
					totalCols: len(tab.structure.Columns),
				}
			}, func(hk inspHeadKey) {
				if !hk.hasStruct {
					return
				}

				// Title row: title + column count badge + uniform 28x28 nav/close icons
				ui.Row().Style(style.Padding(14, 16, 8, 16), style.Gap(8), style.Align(style.Center)).Children(func() {
					ui.Text(func() string {
						a.readDB()
						if tab.structure == nil || tab.inspectorNewRow || tab.page == nil || tab.selectedRow < 0 || tab.selectedRow >= len(tab.page.Rows) {
							return locales.DbInspectorNewRow()
						}
						idLabel := strconv.Itoa(tab.selectedRow + 1)
						if len(tab.structure.RowKeyCols) > 0 {
							if ki := columnIndex(tab.page.Columns, tab.structure.RowKeyCols[0]); ki >= 0 && ki < len(tab.page.Rows[tab.selectedRow]) {
								idLabel = tab.page.Rows[tab.selectedRow][ki].DisplayText()
							}
						}
						return locales.DbInspectorTitle(idLabel)
					}).Style(style.FontSize(14.5), style.FontWeight(600), style.SingleLine(true), style.Grow(1), style.MinWidth(0))
					aiTag(locales.DbInspectorColsCount(hk.totalCols), pal.Muted, style.Palette.TextMuted).Style(style.NoShrink(true))
					ui.Row().Style(style.Gap(iconActionGap), style.Align(style.Center), style.NoShrink(true)).Children(func() {
						if hk.rowValid {
							kubeIconAction("chevron-left", locales.DbInspectorPrevRow()).
								Disabled(func() bool {
									a.readDB()
									return tab.selectedRow <= 0
								}).OnClick(func() {
								if tab.selectedRow > 0 {
									tab.selectRow(tab.selectedRow - 1)
									a.NotifyDB()
								}
							})
							kubeIconAction("chevron-right", locales.DbInspectorNextRow()).
								Disabled(func() bool {
									a.readDB()
									return tab.page == nil || tab.selectedRow >= len(tab.page.Rows)-1
								}).OnClick(func() {
								if tab.page != nil && tab.selectedRow < len(tab.page.Rows)-1 {
									tab.selectRow(tab.selectedRow + 1)
									a.NotifyDB()
								}
							})
						}
						kubeIconAction("x", locales.OpClose()).OnClick(func() {
							tab.inspectorOpen = false
							tab.inspectorNewRow = false
							a.NotifyDB()
						})
					})
				})

				// Explicit read-only explanation + 1-click unlock when editing is disabled
				if !hk.canEdit {
					bg, ink, msg := pal.Subtle, style.Palette.TextMuted, locales.DbSessionReadOnly()
					if !hk.hasPK {
						bg, ink, msg = pal.WarningSoft, pal.WarningText, locales.DbNoPKNotice()
					} else if hk.isProd {
						bg, ink = pal.DangerSoft, pal.DangerText
					}
					ui.Row().Style(style.Margin(0, 16, 8, 16), style.Padding(7, 10), style.Radius(8), style.Gap(8), style.Align(style.Center), style.Background(bg)).Children(func() {
						ui.Icon(Icon("shield")).Style(style.Width(12), style.Height(12), style.TextColor(ink), style.NoShrink(true))
						ui.Text(msg).Style(style.FontSize(11), style.TextColor(ink), style.Grow(1), style.MinWidth(0))
						if hk.hasPK && hk.readOnly {
							ui.Button(locales.DbUnlockWrite()).Key("insp-unlock-ro").Style(style.Height(24), style.NoShrink(true)).OnClick(func() {
								s.readOnly = false
								if a.SetDBReadOnly != nil && s.sessionID != 0 {
									a.SetDBReadOnly(s.sessionID, false)
								}
								a.NotifyDB()
							})
						}
					})
				}
			})

			// Search field (kept outside ui.Dynamic so focus is preserved while typing)
			ui.Column().Style(style.Padding(0, 16, 8, 16)).Children(func() {
				ui.SearchField(inspSearchSig).
					Placeholder(func() string {
						a.readDB()
						if tab.structure == nil {
							return locales.DbInspectorSearch(0)
						}
						return locales.DbInspectorSearch(len(tab.structure.Columns))
					}).Key("insp-search:" + tab.id).
					Style(style.Height(28))
			})

			// Filter segments + uniform 28x28 action icons (matches Docker detailFrame bar)
			type inspBarKey struct {
				hasStruct bool
				rowValid  bool
				canEdit   bool
				deleted   bool
				totalCols int
				nonEmpty  int
				edits     int
			}
			ui.DynamicOn(func() inspBarKey {
				a.readDB()
				if tab.structure == nil {
					return inspBarKey{}
				}
				hasPK := tab.structure.CanInlineEdit()
				canEdit := hasPK && !s.readOnly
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
				return inspBarKey{
					hasStruct: true,
					rowValid:  rowValid,
					canEdit:   canEdit,
					deleted:   rowValid && tab.deletedRows[tab.selectedRow],
					totalCols: totalCols,
					nonEmpty:  nonEmptyCount,
					edits:     editsCount,
				}
			}, func(bk inspBarKey) {
				if !bk.hasStruct {
					return
				}
				ui.Row().Style(style.Padding(0, 16, 12, 16), style.Gap(8), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Wrap(true)).Children(func() {
					segments("insp-tab:"+tab.id, inspTabSig, []segment{
						{locales.DbInspectorAll(bk.totalCols), ""},
						{locales.DbInspectorNonEmpty(bk.nonEmpty), ""},
						{locales.DbInspectorEdits(bk.edits), ""},
					})
					if bk.rowValid {
						ui.Row().Style(style.Gap(iconActionGap), style.NoShrink(true), style.Align(style.Center)).Children(func() {
							kubeIconAction("copy", locales.DbInspectorCopyJSON()).OnClick(func() {
								if tab.page != nil && tab.selectedRow >= 0 && tab.selectedRow < len(tab.page.Rows) {
									c.WriteClipboard(dbview.FormatRowJSON(tab.page.Columns, tab.page.Rows[tab.selectedRow]))
									c.Toast(locales.DbCopiedToast())
								}
							})
							if bk.canEdit {
								kubeIconAction("plus", locales.DbCtxDuplicateRow()).OnClick(func() {
									a.duplicateRowIntoInspector(tab, tab.selectedRow)
								})
								delLabel := locales.DbInspectorDeleteRow()
								if bk.deleted {
									delLabel = locales.DbInspectorRestoreRow()
								}
								btn := kubeDangerIconAction("trash-2", delLabel)
								if bk.deleted {
									btn.Style(style.Background(pal.DangerSoft), style.BorderColor(style.Palette.Danger.Alpha(0.45)))
								}
								btn.OnClick(func() {
									if tab.deletedRows[tab.selectedRow] {
										delete(tab.deletedRows, tab.selectedRow)
									} else {
										tab.deletedRows[tab.selectedRow] = true
									}
									a.NotifyDB()
								})
							}
						})
					}
				})
			})
		})

		// Body: direct full-width fields inside the white drawer with 1px hairlines
		ui.ScrollView().Style(style.Grow(1), style.MinHeight(0)).Children(func() {
			ui.DynamicOn(func() inspBodyKey {
				a.readDB()
				return inspBodyKey{
					selectedRow: tab.selectedRow,
					newRow:      tab.inspectorNewRow,
					inspTab:     tab.inspectorTab,
					search:      inspSearchSig.Get(),
					page:        tab.page,
					structure:   tab.structure,
					readOnly:    s.readOnly,
				}
			}, func(bk inspBodyKey) {
				if bk.structure == nil {
					return
				}
				canEdit := bk.structure.CanInlineEdit() && !bk.readOnly
				rowValid := !bk.newRow && bk.page != nil && bk.selectedRow >= 0 && bk.selectedRow < len(bk.page.Rows)
				q := strings.ToLower(strings.TrimSpace(bk.search))
				ui.Column().Style(style.Padding(4, 0, 12, 0)).Children(func() {
					shown := 0
					for colIdx, col := range bk.structure.Columns {
						if q != "" && !strings.Contains(strings.ToLower(col.Name+" "+col.Type), q) {
							continue
						}
						val, isEdited := inspectorCellValue(tab, col.Name, rowValid)
						if bk.inspTab == 1 && (val.Null || val.Text == "") {
							continue
						}
						if bk.inspTab == 2 && !isEdited {
							continue
						}
						a.dbInspectorField(tab, colIdx, col, canEdit, shown > 0)
						shown++
					}
					if shown == 0 {
						ui.Text(locales.DbNoRows()).Style(style.FontSize(12), style.TextColor(pal.TextFaint), style.Padding(16, 16))
					}
				})
			})
		})

		// Footer only needed for staging a new row insert
		ui.Show(func() bool {
			a.readDB()
			return tab.inspectorNewRow
		}, func() {
			ui.Row().Style(style.NoShrink(true), style.Padding(10, 16), style.Gap(8), style.Align(style.Center), style.Background(style.Palette.
				Background), style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0)).Children(func() {
				plusPrimaryButton(locales.DbInsertRow(), 32).Key("insp-stage-insert:" + tab.id).Style(style.Grow(1)).OnClick(func() {
					if len(tab.newRowValues) > 0 {
						cp := make(map[string]dbview.CellValue, len(tab.newRowValues))
						maps.Copy(cp, tab.newRowValues)
						tab.inserts = append(tab.inserts, cp)
					}
					tab.newRowValues = map[string]dbview.CellValue{}
					tab.inspectorNewRow = false
					a.NotifyDB()
				})
			})
		})
	})
}

func inspectorCellValue(tab *dbOpenTab, colName string, rowValid bool) (dbview.CellValue, bool) {
	if tab.inspectorNewRow {
		if v, ok := tab.newRowValues[colName]; ok {
			return v, true
		}
		return dbview.CellValue{Null: true}, false
	}
	var val dbview.CellValue
	isEdited := false
	if rowValid {
		if ci := columnIndex(tab.page.Columns, colName); ci >= 0 && ci < len(tab.page.Rows[tab.selectedRow]) {
			val = tab.page.Rows[tab.selectedRow][ci]
		}
		if re, ok := tab.edits[tab.selectedRow]; ok {
			if ev, ok := re[colName]; ok {
				val = ev
				isEdited = true
			}
		}
	}
	return val, isEdited
}

func inspectorDisplayValue(col dbview.ColumnInfo, val dbview.CellValue, isEdited bool) string {
	if val.Null {
		return ""
	}
	display := val.Text
	isJSON := strings.Contains(strings.ToLower(col.Type), "json") || looksLikeJSON(val.Text)
	if isJSON && !isEdited && val.Text != "" {
		if formatted, err := formatJSONPretty(val.Text); err == nil {
			display = formatted
		}
	}
	return display
}

func (a *App) dbInspectorField(tab *dbOpenTab, colIdx int, col dbview.ColumnInfo, canEdit, divider bool) {
	c := ui.Current()
	rowValid := !tab.inspectorNewRow && tab.page != nil && tab.selectedRow >= 0 && tab.selectedRow < len(tab.page.Rows)
	initVal, _ := inspectorCellValue(tab, col.Name, rowValid)

	isJSON := strings.Contains(strings.ToLower(col.Type), "json") || looksLikeJSON(initVal.Text)
	isLong := len(initVal.Text) > 90 || strings.Contains(initVal.Text, "\n")

	cacheKey := fmt.Sprintf("%d:%s", tab.selectedRow, col.Name)
	if tab.inspectorNewRow {
		cacheKey = "new:" + col.Name
	}
	editable := canEdit && (!col.PrimaryKey || tab.inspectorNewRow)
	autoGen := isAutoGeneratedColumn(col, structureSinglePK(tab.structure))

	fieldSig := boundSignal(func() string {
		a.readDB()
		rv := !tab.inspectorNewRow && tab.page != nil && tab.selectedRow >= 0 && tab.selectedRow < len(tab.page.Rows)
		v, ed := inspectorCellValue(tab, col.Name, rv)
		return inspectorDisplayValue(col, v, ed)
	}, func(v string) {
		if editable {
			a.applyInspectorChange(tab, col.Name, v)
		}
	})

	rowStyle := []style.Attr{
		style.Padding(10, 16), style.Gap(5),
		style.Dynamic(func() style.Attr {
			a.readDB()
			rv := !tab.inspectorNewRow && tab.page != nil && tab.selectedRow >= 0 && tab.selectedRow < len(tab.page.Rows)
			_, isEdited := inspectorCellValue(tab, col.Name, rv)
			if isEdited {
				return style.Background(pal.WarningSoft.Alpha(0.45))
			}
			return style.Of()
		}),
	}
	if divider {
		rowStyle = append(rowStyle, style.BorderWidth(1, 0, 0, 0), style.BorderColor(pal.Line))
	}

	rowBox := ui.Column().Key("ifld:" + col.Name).Style(rowStyle...)
	rowBox.Children(func() {
		// Fixed 22px meta row prevents any vertical height jump when staging/reverting edits
		// and keeps FK / Expand / NULL / Revert micro-actions neatly inline without overflowing.
		type fieldActionsKey struct {
			hasFK      bool
			canFmtJSON bool
			canExpand  bool
			canSetNull bool
			isEdited   bool
		}
		ui.Row().Style(style.Height(22), style.Gap(6), style.Align(style.Center)).Children(func() {
			ui.Row().Style(style.Grow(1), style.MinWidth(0), style.Gap(5), style.Align(style.Center)).Children(func() {
				ui.Text(col.Name).Style(
					style.Font(FontMono), style.FontSize(12), style.FontWeight(600),
					style.TextColor(func() style.Color {
						a.readDB()
						rv := !tab.inspectorNewRow && tab.page != nil && tab.selectedRow >= 0 && tab.selectedRow < len(tab.page.Rows)
						if _, isEdited := inspectorCellValue(tab, col.Name, rv); isEdited {
							return pal.WarningText
						}
						return style.Palette.Text
					}),
					style.SingleLine(true), style.MinWidth(0),
				)
				if col.PrimaryKey {
					ui.Row().Style(style.Height(16), style.Padding(0, 5), style.Radius(4), style.Align(style.Center), style.Justify(style.Center), style.Background(pal.WarningSoft), style.NoShrink(true)).Children(func() {
						ui.Text("PK").Style(style.Font(FontMono), style.FontSize(9.5), style.FontWeight(600), style.TextColor(pal.WarningText), style.SingleLine(true))
					})
				}
				if autoGen {
					ui.Row().Style(style.Height(16), style.Padding(0, 5), style.Radius(4), style.Align(style.Center), style.Justify(style.Center), style.Background(pal.InfoSoft), style.NoShrink(true)).Children(func() {
						ui.Text("AUTO").Style(style.Font(FontMono), style.FontSize(9.5), style.FontWeight(600), style.TextColor(pal.InfoText), style.SingleLine(true))
					})
				}
				meta := col.Type
				if colIdx >= 10 {
					meta += fmt.Sprintf(" · #%d", colIdx+1)
				}
				if meta != "" {
					ui.Text(meta).Style(style.Font(FontMono), style.FontSize(10.5), style.TextColor(pal.TextFaint), style.SingleLine(true), style.MinWidth(0))
				}
			})

			ui.Row().Style(style.NoShrink(true), style.Gap(4), style.Align(style.Center)).Children(func() {
				ui.DynamicOn(func() fieldActionsKey {
					a.readDB()
					rv := !tab.inspectorNewRow && tab.page != nil && tab.selectedRow >= 0 && tab.selectedRow < len(tab.page.Rows)
					val, isEdited := inspectorCellValue(tab, col.Name, rv)
					cur := inspectorDisplayValue(col, val, isEdited)
					curIsJSON := strings.Contains(strings.ToLower(col.Type), "json") || looksLikeJSON(val.Text)
					curIsLong := len(val.Text) > 90 || strings.Contains(val.Text, "\n")
					return fieldActionsKey{
						hasFK:      col.ForeignKey != nil && col.ForeignKey.RefTable != "" && !val.Null && val.Text != "",
						canFmtJSON: curIsJSON && editable && !val.Null && strings.TrimSpace(cur) != "",
						canExpand:  curIsJSON || curIsLong,
						canSetNull: editable && col.Nullable && (!val.Null || (tab.inspectorNewRow && !isEdited && col.Default != "")),
						isEdited:   isEdited,
					}
				}, func(ak fieldActionsKey) {
					if ak.hasFK {
						fk := col.ForeignKey
						fkBtn := ui.ButtonBase().Key("fk-jump:"+col.Name).Style(
							style.Height(20), style.Padding(0, 6), style.Radius(5), style.Align(style.Center), style.Justify(style.Center),
							style.Background(pal.InfoSoft), style.BorderWidth(1), style.BorderColor(pal.InfoSoft),
							style.Hover(style.BorderColor(pal.Info.Alpha(0.45))),
						).Label(locales.DbInspectorFollowFK(fk.RefTable)).Tooltip(locales.DbInspectorFollowFK(fk.RefTable)).
							OnClick(func() {
								rv := !tab.inspectorNewRow && tab.page != nil && tab.selectedRow >= 0 && tab.selectedRow < len(tab.page.Rows)
								val, _ := inspectorCellValue(tab, col.Name, rv)
								a.openTableTab(cmp.Or(fk.RefSchema, tab.schema), fk.RefTable, []dbview.Filter{
									{Column: fk.RefColumn, Op: dbview.OpEq, Value: val.Text},
								})
							})
						fkBtn.Children(func() {
							ui.Text(fk.RefTable+" ↗").Style(style.Font(FontMono), style.FontSize(10), style.FontWeight(500), style.TextColor(pal.InfoText), style.SingleLine(true))
						})
					}
					if ak.canFmtJSON {
						fmtBtn := ui.ButtonBase().Key("fmt-json:"+col.Name).Style(
							style.Height(20), style.Padding(0, 5), style.Radius(5), style.Align(style.Center), style.Justify(style.Center),
							style.BorderWidth(1), style.BorderColor(style.Transparent),
							style.Hover(style.Background(pal.Muted), style.BorderColor(pal.ControlBorder)),
						).Label(locales.DbJSONFormat()).Tooltip(locales.DbJSONFormat()).
							OnClick(func() {
								rv := !tab.inspectorNewRow && tab.page != nil && tab.selectedRow >= 0 && tab.selectedRow < len(tab.page.Rows)
								val, isEdited := inspectorCellValue(tab, col.Name, rv)
								cur := inspectorDisplayValue(col, val, isEdited)
								formatted, err := formatJSONPretty(cur)
								if err != nil {
									c.Toast(locales.DbJSONInvalid(err.Error()))
									return
								}
								a.applyInspectorChange(tab, col.Name, formatted)
							})
						fmtBtn.Children(func() {
							ui.Text("{}").Style(style.Font(FontMono), style.FontSize(10), style.FontWeight(600), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
						})
					}
					if ak.canExpand {
						expBtn := ui.ButtonBase().Key("exp-fld:"+col.Name).Style(
							style.Width(20), style.Height(20), style.Radius(5), style.Align(style.Center), style.Justify(style.Center),
							style.BorderWidth(1), style.BorderColor(style.Transparent),
							style.Hover(style.Background(pal.Muted), style.BorderColor(pal.ControlBorder)),
						).Label(locales.DbInspectorExpand()).Tooltip(locales.DbInspectorExpand()).
							OnClick(func() {
								rv := !tab.inspectorNewRow && tab.page != nil && tab.selectedRow >= 0 && tab.selectedRow < len(tab.page.Rows)
								val, isEdited := inspectorCellValue(tab, col.Name, rv)
								cur := inspectorDisplayValue(col, val, isEdited)
								curIsJSON := strings.Contains(strings.ToLower(col.Type), "json") || looksLikeJSON(val.Text)
								a.dbExpandDlg = dbExpandDialogState{
									open:     true,
									tabID:    tab.id,
									colName:  col.Name,
									value:    cur,
									editable: editable,
									isJSON:   curIsJSON,
								}
								a.NotifyDB()
							})
						expBtn.Children(func() {
							ui.Icon(Icon("external-link")).Style(style.Width(12), style.Height(12), style.TextColor(style.Palette.TextMuted))
						})
					}
					if ak.canSetNull {
						nullBtn := ui.ButtonBase().Key("null-fld:"+col.Name).Style(
							style.Height(20), style.Padding(0, 5), style.Radius(5), style.Align(style.Center), style.Justify(style.Center),
							style.Background(pal.Muted), style.BorderWidth(1), style.BorderColor(pal.Muted),
							style.Hover(style.Background(pal.ControlBorder), style.BorderColor(pal.ControlBorder)),
						).Label(locales.DbInspectorSetNull()).Tooltip(locales.DbInspectorSetNull()).
							OnClick(func() {
								if tab.inspectorNewRow {
									tab.newRowValues[col.Name] = dbview.CellValue{Null: true}
									a.NotifyDB()
								} else {
									a.stageCellEdit(tab, tab.selectedRow, col.Name, dbview.CellValue{Null: true})
								}
							})
						nullBtn.Children(func() {
							ui.Text("NULL").Style(style.Font(FontMono), style.FontSize(9.5), style.FontWeight(600), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
						})
					}
					if ak.isEdited {
						revBtn := ui.ButtonBase().Key("rev:"+col.Name).Style(
							style.Width(20), style.Height(20), style.Radius(5), style.Align(style.Center), style.Justify(style.Center),
							style.Background(pal.WarningSoft), style.BorderWidth(1), style.BorderColor(pal.WarningSoft),
							style.Hover(style.BorderColor(style.Palette.Warning.Alpha(0.5))),
						).Label(locales.DbStagedDiscard()).Tooltip(locales.DbStagedDiscard()).
							OnClick(func() {
								if tab.inspectorNewRow {
									delete(tab.newRowValues, col.Name)
									a.NotifyDB()
									return
								}
								if re, ok := tab.edits[tab.selectedRow]; ok {
									delete(re, col.Name)
									if len(re) == 0 {
										delete(tab.edits, tab.selectedRow)
									}
								}
								a.NotifyDB()
							})
						revBtn.Children(func() {
							ui.Icon(Icon("x")).Style(style.Width(12), style.Height(12), style.TextColor(pal.WarningText))
						})
					}
				})
			})
		})

		placeholderFn := func() string {
			a.readDB()
			rv := !tab.inspectorNewRow && tab.page != nil && tab.selectedRow >= 0 && tab.selectedRow < len(tab.page.Rows)
			val, isEdited := inspectorCellValue(tab, col.Name, rv)
			return inspectorFieldPlaceholder(col, val, tab.inspectorNewRow, isEdited, autoGen)
		}
		if isLong || isJSON {
			ui.TextArea(fieldSig).Placeholder(placeholderFn).Key("ta:"+cacheKey).Style(style.Font(FontMono), style.Height(84)).Disabled(!editable)
		} else {
			ui.TextInput(fieldSig).Placeholder(placeholderFn).Key("in:"+cacheKey).Style(style.Font(FontMono), style.Height(30)).Disabled(!editable)
		}
	})
}

func (a *App) applyInspectorChange(tab *dbOpenTab, colName, text string) {
	if tab.inspectorNewRow {
		tab.newRowValues[colName] = dbview.CellValue{Text: text}
		a.NotifyDB()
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
	a.NotifyDB()
}

func (a *App) dbStagedBar(tab *dbOpenTab) {
	ui.Row().Style(style.Height(44), style.NoShrink(true), style.Padding(0, 14), style.Gap(10), style.Radius(10), style.Align(style.Center), style.Background(pal.AccentSoft), style.BorderWidth(1), style.BorderColor(style.Palette.
		Accent.Alpha(0.35))).Children(func() {
		ui.Box().Style(style.Width(8), style.Height(8), style.Radius(999), style.Background(style.Palette.Accent), style.NoShrink(true))
		ui.Text(func() string {
			a.readDB()
			return locales.DbStagedBar(tab.stagedCount())
		}).Style(style.FontSize(12.5), style.FontWeight(600), style.TextColor(style.Palette.Text), style.Grow(1), style.MinWidth(0))
		ui.Button(locales.DbStagedDiscard()).Key("staged-discard").Style(style.Height(28)).OnClick(func() {
			tab.edits = map[int]map[string]dbview.CellValue{}
			tab.deletedRows = map[int]bool{}
			tab.inserts = nil
			tab.stagedErr = ""
			a.NotifyDB()
		})
		ui.PrimaryButton(locales.DbStagedReview()).Key("staged-review").Style(style.Height(28)).Disabled(func() bool {
			a.readDB()
			return tab.stagedBusy
		}).OnClick(func() {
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
		a.NotifyDB()
		return
	}
	tab.stagedErr = ""
	s.stagedDlgOpen = true
	s.stagedDlgTab = tab.id
	s.stagedDlgPlan = plan
	a.NotifyDB()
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
		a.NotifyDB()
		return
	}
	a.SaveExportFile(tab.table+"."+ext, strings.ToUpper(ext), []string{ext}, data, func(path string, err error) {
		if err != nil {
			a.planErr = err.Error()
		} else if path != "" {
			a.notice = locales.DbExportSaved(path)
		}
		a.Notify()
	})
}
