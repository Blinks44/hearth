package ui

import (
	"cmp"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/Blinks44/hearth/internal/dbview"
	"github.com/Blinks44/hearth/internal/proposals"
	"github.com/Blinks44/hearth/locales"
)

func formatTableCellCopy(selectedCols []string, cursorCol string, sel *ui.Set[int], curRow int, colIDs []string, rowCount int, cellText func(row, colPos int) string) (string, bool) {
	if rowCount <= 0 || len(colIDs) == 0 {
		return "", false
	}
	var rows []int
	if sel != nil {
		for r := range rowCount {
			if sel.Has(r) {
				rows = append(rows, r)
			}
		}
	}
	if len(rows) == 0 && curRow >= 0 && curRow < rowCount {
		rows = []int{curRow}
	}
	if len(rows) == 0 {
		return "", false
	}

	colIndex := make(map[string]int, len(colIDs))
	for i, id := range colIDs {
		colIndex[id] = i
	}
	selCols := selectedCols
	if len(selCols) == 0 && cursorCol != "" {
		selCols = []string{cursorCol}
	}
	var cols []int
	for _, id := range selCols {
		if pos, ok := colIndex[id]; ok {
			cols = append(cols, pos)
		}
	}
	if len(cols) == 0 {
		cols = make([]int, len(colIDs))
		for i := range colIDs {
			cols[i] = i
		}
	}

	var b strings.Builder
	for ri, r := range rows {
		if ri > 0 {
			b.WriteByte('\n')
		}
		for ci, colPos := range cols {
			if ci > 0 {
				b.WriteByte('\t')
			}
			b.WriteString(cellText(r, colPos))
		}
	}
	return b.String(), true
}

func (a *App) dbSQLTabView(tab *dbOpenTab) {
	s := &a.dbView
	ed := tab.ensureSQLEditor()

	// Cmd+Enter executes the query (or active selection) in this tab.
	ui.Shortcut(ui.Cmd, ui.KeyEnter, func() {
		if !tab.sqlRunning {
			a.triggerSQLRun(tab, false)
		}
	})

	histOpenSig := boundSignal(func() bool {
		a.readDB()
		return tab.sqlHistOpen
	}, func(v bool) {
		tab.sqlHistOpen = v
		a.NotifyDB()
	})
	expOpenSig := boundSignal(func() bool {
		a.readDB()
		return tab.sqlExportOpn
	}, func(v bool) {
		tab.sqlExportOpn = v
		a.NotifyDB()
	})

	ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Gap(12)).Children(func() {
		ui.Show(func() bool {
			a.readDB()
			return tab.proposalID != ""
		}, func() {
			a.dbSQLProposalBanner(tab)
		})

		// Toolbar
		ui.Row().Style(style.NoShrink(true), style.Gap(8), style.Align(style.Center)).Children(func() {
			ui.Show(func() bool {
				a.readDB()
				return tab.sqlRunning
			}, func() {
				ui.Button(locales.DbSQLCancel() + " (Esc)").Key("sql-cancel:" + tab.id).Style(style.Height(28)).OnClick(func() {
					if a.CancelDBQuery != nil {
						a.CancelDBQuery(s.sessionID)
					}
				})
				ui.Text(func() string {
					a.readDB()
					elapsed := int(time.Since(tab.sqlStartedAt).Milliseconds())
					return locales.DbOverviewLatency(elapsed)
				}).Style(style.Font(FontMono), style.FontSize(11.5), style.TextColor(pal.TextFaint))
			}, func() {
				runHint := "⌘↵"
				if goos != "darwin" {
					runHint = "Ctrl+Enter"
				}
				ui.PrimaryButton(func() string {
					runLabel := locales.DbSQLRun()
					if strings.TrimSpace(ed.SelectedText()) != "" {
						runLabel = locales.DbSQLRunSelection()
					}
					return runLabel + " (" + runHint + ")"
				}).Key("sql-run:" + tab.id).Style(style.Height(28)).OnClick(func() {
					a.triggerSQLRun(tab, false)
				})
				ui.Button(locales.DbSQLExplain()).Key("sql-explain:" + tab.id).Style(style.Height(28)).OnClick(func() {
					a.triggerSQLRun(tab, true)
				})
			})

			histBtn := ui.Button(locales.DbSQLHistory()).Key("sql-hist:" + tab.id).Style(style.Height(28))
			histBtn.OnClick(func() {
				histOpenSig.Set(!histOpenSig.Peek())
			})
			styledPopover(histBtn, histOpenSig, func() {
				a.dbSQLHistoryPopover(tab)
			})

			ui.Box().Style(style.Grow(1))

			ui.Show(func() bool {
				a.readDB()
				return tab.sqlResult != nil && len(tab.sqlResult.Columns) > 0
			}, func() {
				expBtn := ui.Button(locales.DbExportBtn()).Key("sql-exp:" + tab.id).Style(style.Height(28))
				expBtn.OnClick(func() {
					expOpenSig.Set(!expOpenSig.Peek())
				})
				styledPopover(expBtn, expOpenSig, func() {
					ui.Column().Style(style.Width(210), style.Padding(6), style.Gap(2)).Children(func() {
						a.dbSwitchRow("sqlexp-csv", "lucide/download", locales.DbExportCSV(), "", false, func() {
							expOpenSig.Set(false)
							a.exportSQLResult(tab, "csv")
						})
						a.dbSwitchRow("sqlexp-json", "lucide/download", locales.DbExportJSON(), "", false, func() {
							expOpenSig.Set(false)
							a.exportSQLResult(tab, "json")
						})
					})
				})
			})
		})

		// Resizable vertical split: SQL editor island on top, results/error/preview below.
		resultsPct := initSig(&s.sqlResultsPct, 52)
		noBottom := func() bool {
			a.readDB()
			return tab.sqlErr == "" && tab.sqlResult == nil && (tab.proposalID == "" || tab.previewSQL == "")
		}
		ui.SplitVerticalPercent(resultsPct, func() {
			// Editor card: optional table name quick-insert chips + syntax-highlighted SQL editor
			ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.MinHeight(0), style.Radius(12), style.Overflow(style.Clip), style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(pal.Divider)).Children(func() {
				ui.Show(func() bool {
					a.readDB()
					return len(s.tables) > 0
				}, func() {
					ui.Row().Style(style.NoShrink(true), style.Gap(8), style.Padding(8, 14, 2, 14), style.Align(style.Start), style.Background(style.Palette.
						Background), style.BorderColor(pal.Line), style.BorderWidth(0, 0, 1, 0)).Children(func() {
						ui.Text(locales.DbSQLSchemaHints()).Style(style.FontSize(11), style.TextColor(pal.TextFaint), style.NoShrink(true), style.Padding(4, 0, 0, 0))
						ui.ScrollView().Style(style.Direction(style.Horizontal), style.Overflow(style.ScrollX), style.Grow(1), style.MinWidth(0)).Children(func() {
							ui.Dynamic(func() {
								a.readDB()
								ui.Row().Style(style.Gap(5), style.Padding(0, 0, 11, 0), style.Align(style.Center)).Children(func() {
									limit := min(len(s.tables), 16)
									for i := range limit {
										tblName := s.tables[i].Name
										tblSchema := s.tables[i].Schema
										b := ui.ButtonBase().Key("hint:"+tblName).Style(
											style.Height(22), style.Padding(0, 7), style.Radius(5),
											style.Align(style.Center), style.Justify(style.Center),
											style.Background(style.Palette.Surface),
											style.Hover(style.Background(pal.Muted)),
											style.BorderWidth(1), style.BorderColor(pal.ControlBorder),
											colorFade,
										).Label(tblName).OnClick(func() {
											cur := ed.Buffer.String()
											if strings.TrimSpace(cur) == "" {
												eng := dbview.NormalizeEngine(s.profile.Engine)
												tab.setSQLText("SELECT * FROM " + dbview.QuoteTable(eng, tblSchema, tblName) + " LIMIT 100;")
											} else {
												ins := tblName
												if !strings.HasSuffix(cur, " ") && !strings.HasSuffix(cur, "\n") {
													ins = " " + ins
												}
												ed.Insert(ins)
												tab.sqlText = ed.Buffer.String()
											}
										})
										b.Children(func() {
											ui.Text(tblName).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.MonoText), style.SingleLine(true))
										})
									}
								})
							})
						})
					})
				})
				ui.Column().Style(style.Grow(1), style.MinHeight(0)).Children(func() {
					editor.View(ed).Key("sql-editor:"+tab.id).Style(style.Width(style.Fill), style.Height(style.Fill))
				})
				ui.Show(func() bool {
					a.readDB()
					return tab.proposalID != ""
				}, func() {
					ui.Row().Style(style.NoShrink(true), style.Padding(6, 14), style.Background(pal.Subtle), style.BorderColor(pal.Line), style.Align(style.Center), style.BorderWidth(1, 0, 0, 0)).Children(func() {
						ui.Text(locales.DbProposalEditHint()).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
					})
				})
			})
		}, func() {
			// Error or results area
			ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.MinHeight(0), style.Gap(10)).Children(func() {
				ui.Dynamic(func() {
					a.readDB()
					if tab.sqlErr != "" {
						warningRow(tab.sqlErr)
					}
				})
				ui.Dynamic(func() {
					a.readDB()
					if tab.proposalID != "" && tab.previewSQL != "" && tab.sqlResult == nil {
						a.dbSQLProposalPreviewCard(tab)
					}
				})
				ui.DynamicOn(func() *dbview.QueryResult {
					a.readDB()
					return tab.sqlResult
				}, func(res *dbview.QueryResult) {
					if res != nil {
						a.dbSQLResultsView(tab, res)
					}
				})
			})
		}).Second().Gap(12).Reset(52).Collapsed(noBottom).Limits(ui.SplitLimits{
			FirstMin:  140,
			SecondMin: 120,
		}).Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill))
	})
}

func (a *App) dbSQLProposalBanner(tab *dbOpenTab) {
	s := &a.dbView
	ui.Row().Key("sql-prop-banner:"+tab.id).Style(
		style.NoShrink(true), style.Gap(10), style.Padding(10, 14), style.Radius(10),
		style.Align(style.Center), style.Background(pal.AccentSoft),
		style.BorderWidth(1), style.BorderColor(style.Palette.Accent.Alpha(0.28)),
	).Children(func() {
		ui.Box().Style(
			style.Width(28), style.Height(28), style.Radius(7),
			style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true),
			style.Background(style.Palette.Background),
			style.BorderWidth(1), style.BorderColor(style.Palette.Accent.Alpha(0.25)),
		).Children(func() {
			ui.Icon(Icon("sparkles")).Style(style.Width(14), style.Height(14), style.TextColor(style.Palette.Accent))
		})
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
			ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				ui.Text(locales.DbProposalBannerTitle(tab.proposedBy)).Style(style.FontSize(12.5), style.FontWeight(600), style.TextColor(pal.AccentInk), style.SingleLine(true))
				aiTag(locales.DbProposalDraftTag(), style.Palette.Background, pal.AccentInk)
			})
			if tab.proposalReason != "" {
				ui.Text(tab.proposalReason).Style(style.FontSize(11.5), style.TextColor(style.Palette.Text))
			}
		})
		ui.Row().Style(style.Gap(6), style.Align(style.Center), style.NoShrink(true)).Children(func() {
			ui.Show(func() bool {
				a.readDB()
				return s.readOnly
			}, func() {
				ui.Button(locales.DbProposalEnableWrite()).Key("sql-prop-unlock:" + tab.id).Style(style.Height(26)).OnClick(func() {
					s.readOnly = false
					if a.SetDBReadOnly != nil && s.sessionID != 0 {
						a.SetDBReadOnly(s.sessionID, false)
					}
					a.NotifyDB()
				})
			})
			ui.Button(locales.DbProposalDismiss()).Key("sql-prop-dismiss:" + tab.id).Style(style.Height(26)).OnClick(func() {
				a.closeDBTab(tab.id)
			})
		})
	})
}

func (a *App) dbSQLProposalPreviewCard(tab *dbOpenTab) {
	ui.Column().Key("sql-prop-preview:"+tab.id).Style(style.Grow(1), style.MinHeight(0), style.Radius(12), style.Overflow(style.Clip), style.Background(style.Palette.
		Background), style.BorderWidth(1), style.BorderColor(pal.Divider)).Children(func() {
		ui.Row().Style(style.NoShrink(true), style.Height(34), style.Padding(0, 14), style.Gap(8), style.Align(style.Center), style.Background(style.Palette.
			Background), style.BorderColor(pal.Line), style.BorderWidth(0, 0, 1, 0)).Children(func() {
			aiTag(locales.DbProposalPreviewTag(), pal.InfoSoft, pal.InfoText)
			if tab.previewRunning {
				ui.Spinner().Label(locales.Loading())
			} else if tab.previewResult != nil {
				ms := int(tab.previewResult.Duration.Milliseconds())
				ui.Text(locales.DbProposalPreviewTitle(len(tab.previewResult.Rows), ms)).
					Style(style.Font(FontMono), style.FontSize(11.5), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
			}
			ui.Box().Style(style.Grow(1))
			clipped(strings.Join(strings.Fields(tab.previewSQL), " ")).
				Style(style.Font(FontMono), style.FontSize(10.5), style.TextColor(pal.TextFaint), style.MaxWidth(320))
		})
		if tab.previewErr != "" {
			ui.Column().Style(style.Padding(10, 14)).Children(func() {
				warningRow(tab.previewErr)
			})
			return
		}
		if tab.previewResult == nil || len(tab.previewResult.Columns) == 0 {
			return
		}
		res := tab.previewResult
		ui.ScrollView().Style(style.Grow(1), style.MinHeight(0)).Children(func() {
			ui.Column().Style(style.Padding(8, 14), style.Gap(4)).Children(func() {
				// Column headers
				ui.Row().Style(style.Gap(12), style.Padding(2, 0, 4, 0), style.BorderColor(pal.Line), style.BorderWidth(0, 0, 1, 0)).Children(func() {
					for _, col := range res.Columns {
						clipped(col).Style(style.Font(FontMono), style.FontSize(11), style.FontWeight(600), style.TextColor(pal.TextFaint), style.Width(120), style.NoShrink(true))
					}
				})
				limit := min(len(res.Rows), 20)
				for r := range limit {
					ui.Row().Key("prev-r:"+strconv.Itoa(r)).Style(style.Gap(12), style.Padding(3, 0), style.BorderColor(pal.Line.Alpha(0.5)), style.BorderWidth(0, 0, 1, 0)).Children(func() {
						for col := range res.Columns {
							txt := "NULL"
							colColor := pal.TextFaint
							if col < len(res.Rows[r]) && !res.Rows[r][col].Null {
								txt = dbview.GridPreview(res.Rows[r][col], 36)
								colColor = style.Palette.Text
							}
							clipped(txt).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(colColor), style.Width(120), style.NoShrink(true))
						}
					})
				}
			})
		})
	})
}

func (a *App) dbSQLHistoryPopover(tab *dbOpenTab) {
	ui.Dynamic(func() {
		a.readDB()
		hist := a.dbSQLHistory()
		ui.Column().Style(style.Width(360), style.MaxHeight(320), style.Padding(8), style.Gap(4)).Children(func() {
			if len(hist) == 0 {
				ui.Text(locales.DbSQLHistoryEmpty()).Style(style.FontSize(12), style.TextColor(pal.TextFaint), style.Padding(8, 6))
				return
			}
			ui.ScrollView().Style(style.MaxHeight(252)).Children(func() {
				ui.Column().Style(style.Gap(3)).Children(func() {
					for i, q := range hist {
						item := q
						preview := strings.Join(strings.Fields(item), " ")
						if len(preview) > 72 {
							preview = preview[:71] + "…"
						}
						a.dbSwitchRow("shist:"+strconv.Itoa(i), "lucide/history", preview, "", false, func() {
							tab.setSQLText(item)
							tab.sqlHistOpen = false
							a.NotifyDB()
						})
					}
				})
			})
			ui.Row().Style(style.Padding(6, 2, 0, 2), style.BorderColor(pal.Line), style.Justify(style.End), style.BorderWidth(1, 0, 0, 0)).Children(func() {
				ui.Button(locales.DbSQLHistoryClear()).Key("sql-hist-clear").Style(style.Height(26)).OnClick(func() {
					a.clearDBSQLHistory()
					tab.sqlHistOpen = false
					a.NotifyDB()
				})
			})
		})
	})
}

func (a *App) dbSQLResultsView(tab *dbOpenTab, res *dbview.QueryResult) {
	c := ui.Current()
	ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Radius(12), style.Overflow(style.Clip), style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(pal.Divider)).Children(func() {
		// Status bar
		ui.Row().Style(style.NoShrink(true), style.Height(34), style.Padding(0, 14), style.Gap(10), style.Align(style.Center), style.Background(style.Palette.
			Background), style.BorderColor(pal.Line), style.BorderWidth(0, 0, 1, 0)).Children(func() {
			ms := int(res.Duration.Milliseconds())
			if len(res.Columns) > 0 {
				ui.Text(locales.DbSQLStatusRows(len(res.Rows), ms)).Style(style.Font(FontMono), style.FontSize(11.5), style.TextColor(pal.SuccessText), style.SingleLine(true))
			} else {
				ui.Text(locales.DbSQLStatusAffected(int(res.RowsAffected), ms)).Style(style.Font(FontMono), style.FontSize(11.5), style.TextColor(pal.SuccessText), style.SingleLine(true))
			}
			if res.Truncated {
				chip(style.Palette.Warning, pal.WarningSoft, pal.WarningText, locales.DbSQLTruncated(len(res.Rows)))
			}
		})

		if res.ExplainText != "" && len(res.Columns) == 0 {
			ui.ScrollView().Style(style.Grow(1), style.MinHeight(0)).Children(func() {
				ui.Column().Style(style.Padding(14, 16)).Children(func() {
					ui.Text(res.ExplainText).Style(style.Font(FontMono), style.FontSize(11.5), style.TextColor(pal.MonoText)).Selectable()
				})
			})
			return
		}
		if len(res.Columns) == 0 {
			return
		}
		colInfos := make([]dbview.ColumnInfo, len(res.Columns))
		tableCols := make([]ui.TableColumn, len(res.Columns))
		colIDs := make([]string, len(res.Columns))
		for i, name := range res.Columns {
			colInfos[i] = dbview.ColumnInfo{Name: name}
			id := fmt.Sprintf("sql-col-%d", i)
			colIDs[i] = id
			tableCols[i] = ui.TableColumn{
				Title:    name,
				ID:       id,
				Width:    160,
				MinWidth: 72,
			}
		}
		rows := make([]int, len(res.Rows))
		for i := range rows {
			rows[i] = i
		}
		rowSel := tab.ensureSQLRowSel()
		cellsSig := tab.ensureSQLCells()

		tbl := ui.Table(rows, func(r int) int { return r }, tableCols, func(row, col int) {
			if row >= len(res.Rows) || col >= len(res.Rows[row]) {
				return
			}
			val := res.Rows[row][col]
			cellRow := ui.Row().Style(style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Center))
			cellRow.DrawOver(func(p *ui.Painter, r ui.Rect) {
				padX := p.Theme().Space(2.5)
				p.Fill(ui.Rect{X: r.X - padX, Y: r.Y + r.H - 1, W: r.W + 2*padX, H: 1}, pal.Line, 0)
				p.Fill(ui.Rect{X: r.X + r.W + padX - 1, Y: r.Y, W: 1, H: r.H}, pal.Line, 0)
			})
			cellRow.Children(func() {
				if val.Null {
					ui.Row().Style(style.Padding(1, 5), style.Radius(4), style.Background(pal.Muted)).Children(func() {
						ui.Text("NULL").Style(style.Font(FontMono), style.FontSize(10.5), style.TextColor(pal.TextFaint), style.SingleLine(true))
					})
					return
				}
				ui.Text(dbview.GridPreview(val, 48)).Style(style.Font(FontMono), style.FontSize(11.5), style.TextColor(style.Palette.Text), style.SingleLine(true), style.MinWidth(0))
			})
		}).
			RowHeight(32).
			VirtualColumns().
			SelectMany(rowSel).
			CellSelect(cellsSig).
			CellsStyle(ui.CellsStyle{
				Cell:     style.Palette.Accent.Alpha(0.18),
				CellText: style.Palette.Accent.Alpha(0.75),
				Row:      pal.AccentSoft,
			}).
			CellMenu(func(m *ui.Menu, row, col int) {
				if row < 0 || row >= len(res.Rows) || col < 0 || col >= len(res.Rows[row]) {
					return
				}
				val := res.Rows[row][col]
				m.Item(locales.DbCtxCopyValue()).OnClick(func() {
					c.WriteClipboard(val.DisplayText())
					c.Toast(locales.DbCopiedToast())
				})
				m.Item(locales.DbCtxCopyRowJSON()).OnClick(func() {
					c.WriteClipboard(dbview.FormatRowJSON(colInfos, res.Rows[row]))
					c.Toast(locales.DbCopiedToast())
				})
			}).
			Style(style.Grow(1), style.MinHeight(0))
		tbl.Key("sql-tbl:"+tab.id).OnShortcut(ui.Cmd, ui.KeyC, func() {
			if txt, ok := formatTableCellCopy(tbl.SelectedColumns(), cellsSig.Peek().Cursor, rowSel, tab.sqlSelRow, colIDs, len(res.Rows), func(r, colPos int) string {
				if colPos >= len(res.Rows[r]) {
					return ""
				}
				return res.Rows[r][colPos].DisplayText()
			}); ok {
				c.WriteClipboard(txt)
				c.Toast(locales.DbCopiedToast())
			}
		})
	})
}

func (a *App) triggerSQLRun(tab *dbOpenTab, explain bool) {
	s := &a.dbView
	q := ""
	if tab.sqlEditor != nil {
		q = strings.TrimSpace(tab.sqlEditor.SelectedText())
		if q == "" {
			q = strings.TrimSpace(tab.sqlEditor.Buffer.String())
		}
	}
	q = cmp.Or(q, strings.TrimSpace(tab.sqlText))
	if q == "" || s.sessionID == 0 || a.RunDBQuery == nil {
		return
	}
	analysis := dbview.ClassifySQL(q)
	if s.readOnly && (analysis.Class == dbview.SQLMutation || analysis.Class == dbview.SQLDestructive) {
		tab.sqlErr = locales.DbSQLReadOnlyBlocked()
		a.NotifyDB()
		return
	}
	if !explain && analysis.Class == dbview.SQLDestructive {
		s.sqlConfirmOpen = true
		s.sqlConfirmTabID = tab.id
		s.sqlConfirmQuery = q
		s.sqlConfirmExplain = explain
		a.NotifyDB()
		return
	}
	a.executeSQLQuery(tab, q, explain)
}

func (a *App) executeSQLQuery(tab *dbOpenTab, q string, explain bool) {
	s := &a.dbView
	if s.sessionID == 0 || a.RunDBQuery == nil {
		return
	}
	seq := s.seq
	tab.sqlRunning = true
	tab.sqlStartedAt = time.Now()
	tab.sqlErr = ""
	a.NotifyDB()

	a.pushDBSQLHistory(q)

	a.RunDBQuery(s.sessionID, q, explain, func(res dbview.QueryResult, err error) {
		if a.dbView.seq != seq {
			return
		}
		tab.sqlRunning = false
		if err != nil {
			tab.sqlErr = err.Error()
			if tab.proposalID != "" && !tab.proposalReported && !explain {
				tab.proposalReported = true
				if a.OnProposalUpdate != nil {
					a.OnProposalUpdate(tab.proposalID, proposals.StatusFailed, err.Error())
				}
			}
			a.NotifyDB()
			return
		}
		tab.sqlResult = &res
		if tab.proposalID != "" && !tab.proposalReported && !explain {
			tab.proposalReported = true
			if a.OnProposalUpdate != nil {
				a.OnProposalUpdate(tab.proposalID, proposals.StatusApproved, "executed in Database Viewer")
			}
		}
		a.NotifyDB()
	})
}

func (a *App) exportSQLResult(tab *dbOpenTab, format string) {
	if tab.sqlResult == nil || a.SaveExportFile == nil {
		return
	}
	var data []byte
	var err error
	if format == "json" {
		data, err = dbview.ExportJSON(tab.sqlResult.Columns, tab.sqlResult.Rows)
	} else {
		data, err = dbview.ExportCSV(tab.sqlResult.Columns, tab.sqlResult.Rows)
	}
	if err != nil {
		tab.sqlErr = err.Error()
		a.NotifyDB()
		return
	}
	a.SaveExportFile("query-result."+format, strings.ToUpper(format), []string{format}, data, func(path string, err error) {
		if err != nil {
			a.planErr = err.Error()
		} else if path != "" {
			a.notice = locales.DbExportSaved(path)
		}
		a.Notify()
	})
}
