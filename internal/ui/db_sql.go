package ui

import (
	"cmp"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/Blinks44/hearth/internal/dbview"
	"github.com/Blinks44/hearth/internal/proposals"
	"github.com/Blinks44/hearth/locales"
)

func formatTableCellCopy(st *ui.ListState, sel *ui.Selection[int], curRow int, colIDs []string, rowCount int, cellText func(row, colPos int) string) (string, bool) {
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
	selCols := st.SelectedColumns()
	if len(selCols) == 0 && st.Cells.Cursor != "" {
		selCols = []string{st.Cells.Cursor}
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

func (a *App) dbSQLTabView(c *ui.Context, tab *dbOpenTab) {
	s := &a.dbView
	t := c.Theme()
	pal := Colors(t)
	ed := tab.ensureSQLEditor()
	selText := strings.TrimSpace(ed.SelectedText())

	// Cmd+Enter executes the query (or active selection) in this tab.
	c.OnShortcut(ui.Cmd, ui.KeyEnter, func() {
		if !tab.sqlRunning {
			a.triggerSQLRun(tab, false)
		}
	})

	ui.Column(c).Grow(1).MinHeight(0).Gap(12).Children(func() {
		if tab.proposalID != "" {
			a.dbSQLProposalBanner(c, tab)
		}
		// Toolbar
		ui.Row(c).Shrink(0).Gap(8).AlignItems(ui.Center).Children(func() {
			if tab.sqlRunning {
				elapsed := int(time.Since(tab.sqlStartedAt).Milliseconds())
				ui.Button(c.Key("sql-cancel:"+tab.id), locales.DbSQLCancel()+" (Esc)").Height(28).OnClick(func() {
					if a.CancelDBQuery != nil {
						a.CancelDBQuery(s.sessionID)
					}
				})
				ui.Text(c, locales.DbOverviewLatency(elapsed)).Font(FontMono).FontSize(11.5).TextColor(pal.TextFaint)
			} else {
				runHint := "⌘↵"
				if goos != "darwin" {
					runHint = "Ctrl+Enter"
				}
				runLabel := locales.DbSQLRun()
				if selText != "" {
					runLabel = locales.DbSQLRunSelection()
				}
				ui.PrimaryButton(c.Key("sql-run:"+tab.id), runLabel+" ("+runHint+")").Height(28).OnClick(func() {
					a.triggerSQLRun(tab, false)
				})
				ui.Button(c.Key("sql-explain:"+tab.id), locales.DbSQLExplain()).Height(28).OnClick(func() {
					a.triggerSQLRun(tab, true)
				})
			}

			histBtn := ui.Button(c.Key("sql-hist:"+tab.id), locales.DbSQLHistory()).Height(28)
			if histBtn.Clicked() {
				tab.sqlHistOpen = !tab.sqlHistOpen
			}
			styledPopover(c, histBtn, &tab.sqlHistOpen, func() {
				a.dbSQLHistoryPopover(c, tab)
			})

			ui.Box(c).Grow(1)

			if tab.sqlResult != nil && len(tab.sqlResult.Columns) > 0 {
				expBtn := ui.Button(c.Key("sql-exp:"+tab.id), locales.DbExportBtn()).Height(28)
				if expBtn.Clicked() {
					tab.sqlExportOpn = !tab.sqlExportOpn
				}
				styledPopover(c, expBtn, &tab.sqlExportOpn, func() {
					ui.Column(c).Width(210).Padding(6).Gap(2).Children(func() {
						a.dbSwitchRow(c, "sqlexp-csv", "lucide/download", locales.DbExportCSV(), "", false, func() {
							tab.sqlExportOpn = false
							a.exportSQLResult(tab, "csv")
						})
						a.dbSwitchRow(c, "sqlexp-json", "lucide/download", locales.DbExportJSON(), "", false, func() {
							tab.sqlExportOpn = false
							a.exportSQLResult(tab, "json")
						})
					})
				})
			}
		})

		// Editor card: optional table name quick-insert chips + syntax-highlighted SQL editor
		ui.Column(c).Shrink(0).Radius(12).Clip().Background(t.Background).BorderWidth(1).BorderColor(pal.Divider).Children(func() {
			if len(s.tables) > 0 {
				ui.Row(c).Shrink(0).Gap(8).Padding(8, 14, 2, 14).AlignItems(ui.Start).
					Background(t.Background).BorderWidth(0, 0, 1, 0).BorderColor(pal.Line).Children(func() {
					ui.Text(c, locales.DbSQLSchemaHints()).FontSize(11).TextColor(pal.TextFaint).Shrink(0).Padding(4, 0, 0, 0)
					ui.ScrollHorizontal(c).Grow(1).MinWidth(0).Children(func() {
						ui.Row(c).Gap(5).Padding(0, 0, 11, 0).AlignItems(ui.Center).Children(func() {
							limit := min(len(s.tables), 16)
							for i := range limit {
								tblName := s.tables[i].Name
								tblSchema := s.tables[i].Schema
								b := ui.ButtonBase(c.Key("hint:"+tblName)).Height(22).Padding(0, 7).Radius(5).Center().
									Background(t.Surface).BorderWidth(1).BorderColor(pal.ControlBorder).Label(tblName).
									OnClick(func() {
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
								if b.Hovered() {
									b.Background(pal.Muted)
								}
								b.Children(func() {
									ui.Text(c, tblName).Font(FontMono).FontSize(11).TextColor(pal.MonoText).SingleLine()
								})
							}
						})
					})
				})
			}
			ui.Column(c).Height(196).Shrink(0).Children(func() {
				editor.View(c.Key("sql-editor:"+tab.id), ed).Fill()
			})
			tab.sqlText = ed.Buffer.String()
			if tab.proposalID != "" {
				ui.Row(c).Shrink(0).Padding(6, 14).Background(pal.Subtle).
					BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).AlignItems(ui.Center).Children(func() {
					ui.Text(c, locales.DbProposalEditHint()).FontSize(11).TextColor(t.TextMuted).SingleLine()
				})
			}
		})

		// Error or results area
		if tab.sqlErr != "" {
			warningRow(c, tab.sqlErr)
		}
		if tab.proposalID != "" && tab.previewSQL != "" && tab.sqlResult == nil {
			a.dbSQLProposalPreviewCard(c, tab)
		}
		a.dbSQLResultsView(c, tab)
	})
}

func (a *App) dbSQLProposalBanner(c *ui.Context, tab *dbOpenTab) {
	s := &a.dbView
	t := c.Theme()
	pal := Colors(t)
	ui.Row(c.Key("sql-prop-banner:"+tab.id)).Shrink(0).Gap(10).Padding(10, 14).Radius(10).
		AlignItems(ui.Center).Background(pal.AccentSoft).BorderWidth(1).BorderColor(t.Accent.Alpha(0.28)).Children(func() {
		ui.Box(c).Size(28, 28).Radius(7).Center().Shrink(0).Background(t.Background).
			BorderWidth(1).BorderColor(t.Accent.Alpha(0.25)).Children(func() {
			ui.Icon(c, Icon("sparkles")).Size(14, 14).TextColor(t.Accent)
		})
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, locales.DbProposalBannerTitle(tab.proposedBy)).FontSize(12.5).FontWeight(600).TextColor(pal.AccentInk).SingleLine()
				aiTag(c, locales.DbProposalDraftTag(), t.Background, pal.AccentInk)
			})
			if tab.proposalReason != "" {
				ui.Text(c, tab.proposalReason).FontSize(11.5).TextColor(t.Text).Wrap()
			}
		})
		ui.Row(c).Gap(6).AlignItems(ui.Center).Shrink(0).Children(func() {
			if s.readOnly {
				ui.Button(c.Key("sql-prop-unlock:"+tab.id), locales.DbProposalEnableWrite()).Height(26).OnClick(func() {
					s.readOnly = false
					if a.SetDBReadOnly != nil && s.sessionID != 0 {
						a.SetDBReadOnly(s.sessionID, false)
					}
				})
			}
			ui.Button(c.Key("sql-prop-dismiss:"+tab.id), locales.DbProposalDismiss()).Height(26).OnClick(func() {
				a.closeDBTab(tab.id)
			})
		})
	})
}

func (a *App) dbSQLProposalPreviewCard(c *ui.Context, tab *dbOpenTab) {
	t := c.Theme()
	pal := Colors(t)
	ui.Column(c.Key("sql-prop-preview:" + tab.id)).Grow(1).MinHeight(0).Radius(12).Clip().
		Background(t.Background).BorderWidth(1).BorderColor(pal.Divider).Children(func() {
		ui.Row(c).Shrink(0).Height(34).Padding(0, 14).Gap(8).AlignItems(ui.Center).
			Background(t.Background).BorderWidth(0, 0, 1, 0).BorderColor(pal.Line).Children(func() {
			aiTag(c, locales.DbProposalPreviewTag(), pal.InfoSoft, pal.InfoText)
			if tab.previewRunning {
				ui.Spinner(c).Label(locales.Loading())
			} else if tab.previewResult != nil {
				ms := int(tab.previewResult.Duration.Milliseconds())
				ui.Text(c, locales.DbProposalPreviewTitle(len(tab.previewResult.Rows), ms)).
					Font(FontMono).FontSize(11.5).TextColor(t.TextMuted).SingleLine()
			}
			ui.Box(c).Grow(1)
			clipped(c, strings.Join(strings.Fields(tab.previewSQL), " ")).
				Font(FontMono).FontSize(10.5).TextColor(pal.TextFaint).MaxWidth(320)
		})
		if tab.previewErr != "" {
			ui.Column(c).Padding(10, 14).Children(func() {
				warningRow(c, tab.previewErr)
			})
			return
		}
		if tab.previewResult == nil || len(tab.previewResult.Columns) == 0 {
			return
		}
		res := tab.previewResult
		ui.Scroll(c).Grow(1).MinHeight(0).Children(func() {
			ui.Column(c).Padding(8, 14).Gap(4).Children(func() {
				// Column headers
				ui.Row(c).Gap(12).Padding(2, 0, 4, 0).BorderWidth(0, 0, 1, 0).BorderColor(pal.Line).Children(func() {
					for _, col := range res.Columns {
						clipped(c, col).Font(FontMono).FontSize(11).FontWeight(600).TextColor(pal.TextFaint).Width(120).Shrink(0)
					}
				})
				limit := min(len(res.Rows), 20)
				for r := range limit {
					ui.Row(c.Key("prev-r:"+strconv.Itoa(r))).Gap(12).Padding(3, 0).
						BorderWidth(0, 0, 1, 0).BorderColor(pal.Line.Alpha(0.5)).Children(func() {
						for col := range res.Columns {
							txt := "NULL"
							colColor := pal.TextFaint
							if col < len(res.Rows[r]) && !res.Rows[r][col].Null {
								txt = dbview.GridPreview(res.Rows[r][col], 36)
								colColor = t.Text
							}
							clipped(c, txt).Font(FontMono).FontSize(11).TextColor(colColor).Width(120).Shrink(0)
						}
					})
				}
			})
		})
	})
}

func (a *App) dbSQLHistoryPopover(c *ui.Context, tab *dbOpenTab) {
	pal := Colors(c.Theme())
	hist := a.dbSQLHistory()
	ui.Column(c).Width(360).MaxHeight(320).Padding(8).Gap(4).Children(func() {
		if len(hist) == 0 {
			ui.Text(c, locales.DbSQLHistoryEmpty()).FontSize(12).TextColor(pal.TextFaint).Padding(8, 6)
			return
		}
		ui.Scroll(c).MaxHeight(252).Children(func() {
			ui.Column(c).Gap(3).Children(func() {
				for i, q := range hist {
					item := q
					preview := strings.Join(strings.Fields(item), " ")
					if len(preview) > 72 {
						preview = preview[:71] + "…"
					}
					a.dbSwitchRow(c, "shist:"+strconv.Itoa(i), "lucide/history", preview, "", false, func() {
						tab.setSQLText(item)
						tab.sqlHistOpen = false
					})
				}
			})
		})
		ui.Row(c).Padding(6, 2, 0, 2).BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).Justify(ui.End).Children(func() {
			ui.Button(c.Key("sql-hist-clear"), locales.DbSQLHistoryClear()).Height(26).OnClick(func() {
				a.clearDBSQLHistory()
				tab.sqlHistOpen = false
			})
		})
	})
}

func (a *App) dbSQLResultsView(c *ui.Context, tab *dbOpenTab) {
	t := c.Theme()
	pal := Colors(t)
	if tab.sqlResult == nil {
		return
	}
	res := tab.sqlResult
	ui.Column(c).Grow(1).MinHeight(0).Radius(12).Clip().Background(t.Background).BorderWidth(1).BorderColor(pal.Divider).Children(func() {
		// Status bar
		ui.Row(c).Shrink(0).Height(34).Padding(0, 14).Gap(10).AlignItems(ui.Center).
			Background(t.Background).BorderWidth(0, 0, 1, 0).BorderColor(pal.Line).Children(func() {
			ms := int(res.Duration.Milliseconds())
			if len(res.Columns) > 0 {
				ui.Text(c, locales.DbSQLStatusRows(len(res.Rows), ms)).Font(FontMono).FontSize(11.5).TextColor(pal.SuccessText).SingleLine()
			} else {
				ui.Text(c, locales.DbSQLStatusAffected(int(res.RowsAffected), ms)).Font(FontMono).FontSize(11.5).TextColor(pal.SuccessText).SingleLine()
			}
			if res.Truncated {
				chip(c, t.Warning, pal.WarningSoft, pal.WarningText, locales.DbSQLTruncated(len(res.Rows)))
			}
		})

		if res.ExplainText != "" && len(res.Columns) == 0 {
			ui.Scroll(c).Grow(1).MinHeight(0).Children(func() {
				ui.Column(c).Padding(14, 16).Children(func() {
					ui.Text(c, res.ExplainText).Font(FontMono).FontSize(11.5).TextColor(pal.MonoText).Wrap().Selectable()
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
		tab.sqlTable.CellSelect = true
		tab.sqlTable.Selected = &tab.sqlSelRow
		tab.sqlTable.Selection = &tab.sqlRowSel
		tab.sqlTable.VirtualColumns = true
		tab.sqlTable.RowHeight = 32
		tab.sqlTable.CellsStyle = ui.CellsStyle{
			Cell:     t.Accent.Alpha(0.18),
			CellText: t.Accent.Alpha(0.75),
			Row:      pal.AccentSoft,
		}
		tab.sqlTable.CellMenu = func(m *ui.Menu, row, col int) {
			if row < 0 || row >= len(res.Rows) || col < 0 || col >= len(res.Rows[row]) {
				return
			}
			val := res.Rows[row][col]
			if m.Item(locales.DbCtxCopyValue()).Chosen() {
				c.WriteClipboard(val.DisplayText())
				c.Toast(locales.DbCopiedToast())
			}
			if m.Item(locales.DbCtxCopyRowJSON()).Chosen() {
				c.WriteClipboard(dbview.FormatRowJSON(colInfos, res.Rows[row]))
				c.Toast(locales.DbCopiedToast())
			}
		}
		padX := t.Space(2.5)
		tbl := ui.Table(c.Key("sql-tbl:"+tab.id), &tab.sqlTable, tableCols, len(res.Rows), func(row, col int) {
			if row >= len(res.Rows) || col >= len(res.Rows[row]) {
				return
			}
			val := res.Rows[row][col]
			cellRow := ui.Row(c).Fill().AlignItems(ui.Center)
			cellRow.DrawOver(func(p *ui.Painter, r ui.Rect) {
				p.Fill(ui.Rect{X: r.X - padX, Y: r.Y + r.H - 1, W: r.W + 2*padX, H: 1}, pal.Line, 0)
				p.Fill(ui.Rect{X: r.X + r.W + padX - 1, Y: r.Y, W: 1, H: r.H}, pal.Line, 0)
			})
			cellRow.Children(func() {
				if val.Null {
					ui.Row(c).Padding(1, 5).Radius(4).Background(pal.Muted).Children(func() {
						ui.Text(c, "NULL").Font(FontMono).FontSize(10.5).TextColor(pal.TextFaint).SingleLine()
					})
					return
				}
				ui.Text(c, dbview.GridPreview(val, 48)).Font(FontMono).FontSize(11.5).TextColor(t.Text).SingleLine().MinWidth(0)
			})
		}).Grow(1).MinHeight(0)
		tbl.OnShortcut(ui.Cmd, ui.KeyC, func() {
			if txt, ok := formatTableCellCopy(&tab.sqlTable, &tab.sqlRowSel, tab.sqlSelRow, colIDs, len(res.Rows), func(r, colPos int) string {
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
		return
	}
	if !explain && analysis.Class == dbview.SQLDestructive {
		s.sqlConfirmOpen = true
		s.sqlConfirmTabID = tab.id
		s.sqlConfirmQuery = q
		s.sqlConfirmExplain = explain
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
			return
		}
		tab.sqlResult = &res
		if tab.proposalID != "" && !tab.proposalReported && !explain {
			tab.proposalReported = true
			if a.OnProposalUpdate != nil {
				a.OnProposalUpdate(tab.proposalID, proposals.StatusApproved, "executed in Database Viewer")
			}
		}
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
		return
	}
	a.SaveExportFile("query-result."+format, strings.ToUpper(format), []string{format}, data, func(path string, err error) {
		if err != nil {
			a.planErr = err.Error()
		} else if path != "" {
			a.notice = locales.DbExportSaved(path)
		}
	})
}
