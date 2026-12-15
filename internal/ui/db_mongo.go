package ui

import (
	"cmp"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/Blinks44/hearth/internal/dbview"
	"github.com/Blinks44/hearth/locales"
)

type dbMongoState struct {
	collections []dbview.MongoCollectionInfo
	loading     bool
	err         string
	collFilter  string
	selected    string

	subView        int // 0 = Table, 1 = JSON, 2 = Indexes, 3 = Aggregate
	filterJSON     string
	sortJSON       string
	projectionJSON string
	limitStr       string
	skip           int
	docsLoading    bool
	docsErr        string
	result         *dbview.MongoFindResult

	indexes    []dbview.MongoIndexInfo
	indexesErr string

	aggPipeline string
	aggResult   *dbview.MongoFindResult
	aggErr      string
	aggLoading  bool

	selectedIdx int // -1 = none
	docEditor   *editor.State
	docOrigJSON string
	docIDJSON   string
	docSaving   bool
	docErr      string

	// Diff confirmation / delete / insert dialogs
	diffDlgOpen   bool
	diffOldJSON   string
	diffNewJSON   string
	deleteDlgOpen bool
	insertDlgOpen bool
	insertEditor  *editor.State
	insertErr     string
}

func (m *dbMongoState) ensureDocEditor(initial string) *editor.State {
	if m.docEditor == nil {
		buf := editor.NewBuffer(initial)
		buf.SetLanguage(editor.LanguageFor("doc.json"))
		m.docEditor = &editor.State{
			Buffer:          buf,
			Font:            editor.Font{Family: FontMono, Size: 12},
			LineHeight:      1.45,
			GutterDigits:    2,
			SoftWrap:        true,
			NoFolding:       true,
			NoScrollPastEnd: true,
		}
	}
	return m.docEditor
}

func (m *dbMongoState) setDocEditorText(text string) {
	buf := editor.NewBuffer(text)
	buf.SetLanguage(editor.LanguageFor("doc.json"))
	if m.docEditor == nil {
		m.ensureDocEditor(text)
		return
	}
	m.docEditor.Buffer = buf
	m.docEditor.Refresh()
}

func (m *dbMongoState) ensureInsertEditor() *editor.State {
	if m.insertEditor == nil {
		buf := editor.NewBuffer("{\n  \n}")
		buf.SetLanguage(editor.LanguageFor("doc.json"))
		m.insertEditor = &editor.State{
			Buffer:          buf,
			Font:            editor.Font{Family: FontMono, Size: 12},
			LineHeight:      1.45,
			GutterDigits:    2,
			SoftWrap:        true,
			NoFolding:       true,
			NoScrollPastEnd: true,
		}
	}
	return m.insertEditor
}

func (a *App) loadMongoCollections() {
	s := &a.dbView
	if s.sessionID == 0 || a.LoadMongoCollections == nil {
		return
	}
	seq := s.seq
	s.mongo.loading = true
	s.mongo.err = ""
	a.NotifyDB()
	a.LoadMongoCollections(s.sessionID, func(cols []dbview.MongoCollectionInfo, err error) {
		if a.dbView.seq != seq {
			return
		}
		m := &a.dbView.mongo
		m.loading = false
		if err != nil {
			m.err = err.Error()
			a.NotifyDB()
			return
		}
		m.collections = cols
		if m.selected == "" && len(cols) > 0 {
			m.selected = cols[0].Name
			a.NotifyDB()
			a.runMongoFind(false, false)
			a.loadMongoIndexes(cols[0].Name)
			return
		}
		a.NotifyDB()
	})
}

func (a *App) selectMongoCollection(name string) {
	m := &a.dbView.mongo
	m.selected = name
	m.skip = 0
	m.selectedIdx = -1
	m.docErr = ""
	m.docsErr = ""
	a.NotifyDB()
	a.runMongoFind(false, false)
	a.loadMongoIndexes(name)
}

func (a *App) runMongoFind(explain, keepSkip bool) {
	s := &a.dbView
	m := &s.mongo
	if s.sessionID == 0 || a.FindMongoDocs == nil || m.selected == "" {
		return
	}
	if !keepSkip {
		m.skip = 0
	}
	limit, err := strconv.Atoi(strings.TrimSpace(m.limitStr))
	if err != nil || limit <= 0 {
		limit = 50
	}
	seq := s.seq
	coll := m.selected
	m.docsLoading = true
	m.docsErr = ""
	a.NotifyDB()
	a.FindMongoDocs(s.sessionID, dbview.MongoFindRequest{
		Collection:     coll,
		FilterJSON:     m.filterJSON,
		SortJSON:       m.sortJSON,
		ProjectionJSON: m.projectionJSON,
		Limit:          limit,
		Skip:           m.skip,
		Explain:        explain,
	}, func(res dbview.MongoFindResult, err error) {
		if a.dbView.seq != seq || a.dbView.mongo.selected != coll {
			return
		}
		m := &a.dbView.mongo
		m.docsLoading = false
		if err != nil {
			m.docsErr = err.Error()
			a.NotifyDB()
			return
		}
		m.result = &res
		m.selectedIdx = -1
		if len(res.Documents) > 0 && !explain {
			m.selectedIdx = 0
			m.docOrigJSON = res.Documents[0].JSON
			m.docIDJSON = res.Documents[0].IDJSON
			m.setDocEditorText(res.Documents[0].JSON)
		}
		a.NotifyDB()
	})
}

func (a *App) loadMongoIndexes(collection string) {
	s := &a.dbView
	if s.sessionID == 0 || a.LoadMongoIndexes == nil || collection == "" {
		return
	}
	seq := s.seq
	a.LoadMongoIndexes(s.sessionID, collection, func(idxs []dbview.MongoIndexInfo, err error) {
		if a.dbView.seq != seq || a.dbView.mongo.selected != collection {
			return
		}
		m := &a.dbView.mongo
		if err != nil {
			m.indexesErr = err.Error()
		} else {
			m.indexesErr = ""
			m.indexes = idxs
		}
		a.NotifyDB()
	})
}

func (a *App) runMongoAggregate(explain bool) {
	s := &a.dbView
	m := &s.mongo
	if s.sessionID == 0 || a.RunMongoAggregate == nil || m.selected == "" {
		return
	}
	seq := s.seq
	coll := m.selected
	m.aggLoading = true
	m.aggErr = ""
	a.NotifyDB()
	a.RunMongoAggregate(s.sessionID, coll, cmp.Or(strings.TrimSpace(m.aggPipeline), `[{"$limit": 20}]`), explain, func(res dbview.MongoFindResult, err error) {
		if a.dbView.seq != seq || a.dbView.mongo.selected != coll {
			return
		}
		m := &a.dbView.mongo
		m.aggLoading = false
		if err != nil {
			m.aggErr = err.Error()
		} else {
			m.aggResult = &res
		}
		a.NotifyDB()
	})
}

func (a *App) dbMongoCollectionsView() {
	s := &a.dbView
	m := &s.mongo

	collFilterSig := boundSignal(func() string {
		a.readDB()
		return m.collFilter
	}, func(v string) {
		m.collFilter = v
		a.NotifyDB()
	})
	filterSig := boundSignal(func() string {
		a.readDB()
		return m.filterJSON
	}, func(v string) {
		m.filterJSON = v
	})
	sortSig := boundSignal(func() string {
		a.readDB()
		return m.sortJSON
	}, func(v string) {
		m.sortJSON = v
	})
	projSig := boundSignal(func() string {
		a.readDB()
		return m.projectionJSON
	}, func(v string) {
		m.projectionJSON = v
	})
	limitSig := boundSignal(func() string {
		a.readDB()
		return cmp.Or(m.limitStr, "50")
	}, func(v string) {
		m.limitStr = v
	})
	aggSig := boundSignal(func() string {
		a.readDB()
		return m.aggPipeline
	}, func(v string) {
		m.aggPipeline = v
	})

	ui.Row().Style(style.Grow(1), style.MinHeight(0), style.Gap(12)).Children(func() {
		// Left sidebar: collections list
		ui.Column().Style(
			style.Width(230), style.NoShrink(true), style.Height(style.Fill),
			style.Background(style.Palette.Surface), style.Radius(12),
			style.BorderWidth(1), style.BorderColor(pal.Line), style.Overflow(style.Clip),
		).Children(func() {
			ui.Row().Style(style.NoShrink(true), style.Padding(10, 10, 8, 10), style.Gap(6), style.Align(style.Center)).Children(func() {
				ui.TextInput(collFilterSig).Placeholder(locales.DbTabCollections()).Key("mongo-coll-filter").Style(style.Grow(1), style.MinWidth(0), style.Height(28))
			})
			ui.ScrollView().Style(style.Grow(1), style.MinHeight(0), style.Padding(0, 6, 8, 6)).Children(func() {
				ui.Dynamic(func() {
					a.readDB()
					if m.loading && len(m.collections) == 0 {
						ui.Text(locales.Loading()).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.Padding(8, 10))
						return
					}
					if m.err != "" {
						ui.Text(m.err).Style(style.FontSize(11.5), style.TextColor(style.Palette.Danger), style.Padding(8, 10))
						return
					}
					q := strings.ToLower(strings.TrimSpace(m.collFilter))
					shown := 0
					ui.Column().Style(style.Gap(2)).Children(func() {
						for _, col := range m.collections {
							if q != "" && !strings.Contains(strings.ToLower(col.Name), q) {
								continue
							}
							shown++
							cur := col
							active := cur.Name == m.selected
							bg := style.Transparent
							if active {
								bg = pal.Muted
							}
							ui.ButtonBase().Key("mongo-coll:"+cur.Name).Style(
								style.Width(style.Fill), style.Padding(7, 10), style.Radius(8),
								style.Background(bg), style.Hover(style.Background(pal.Muted)),
								style.Align(style.Center), style.Gap(6),
							).OnClick(func() {
								a.selectMongoCollection(cur.Name)
							}).Children(func() {
								ui.Icon(Icon("layers")).Style(style.Width(13), style.Height(13), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
								lbl := ui.Text(cur.Name).Style(style.FontSize(12.5), style.FontWeight(500), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
								tipIfTruncated(lbl, cur.Name)
								if cur.DocEstimate >= 0 {
									ui.Text(formatDBCompactCount(cur.DocEstimate)).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint), style.NoShrink(true))
								}
							})
						}
					})
					if shown == 0 {
						ui.Text(locales.DbMongoNoCollections()).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.Padding(10, 10))
					}
				})
			})
		})

		// Right content area: query bar + subviews + JSON inspector
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Height(style.Fill), style.Gap(10)).Children(func() {
			// Sub-view strip + + Document action
			ui.Row().Style(style.NoShrink(true), style.Gap(6), style.Align(style.Center)).Children(func() {
				ui.Dynamic(func() {
					a.readDB()
					tabs := []string{
						locales.DbMongoSubTable(),
						locales.DbMongoSubJSON(),
						locales.DbMongoSubIndexes(),
						locales.DbMongoSubAggregate(),
					}
					for i, title := range tabs {
						idx := i
						active := m.subView == idx
						bg := style.Transparent
						fg := style.Palette.TextMuted
						if active {
							bg = pal.Muted
							fg = style.Palette.Text
						}
						ui.ButtonBase().Key("mongo-sub:"+strconv.Itoa(idx)).Style(
							style.Height(28), style.Padding(0, 10), style.Radius(8),
							style.Background(bg), style.Hover(style.Background(pal.Muted)),
							style.Align(style.Center),
						).OnClick(func() {
							m.subView = idx
							a.NotifyDB()
						}).Children(func() {
							ui.Text(title).Style(style.FontSize(12), style.FontWeight(500), style.TextColor(fg), style.SingleLine(true))
						})
					}
				})
				ui.Box().Style(style.Grow(1), style.Height(1))
				ui.Dynamic(func() {
					a.readDB()
					if m.selected == "" {
						return
					}
					btn := ui.PrimaryButton(locales.DbMongoAddDoc()).Key("mongo-add-doc").Style(style.Height(28))
					if s.readOnly {
						btn.Disabled(func() bool { return true })
					} else {
						btn.OnClick(func() {
							m.insertErr = ""
							ed := m.ensureInsertEditor()
							buf := editor.NewBuffer("{\n  \n}")
							buf.SetLanguage(editor.LanguageFor("doc.json"))
							ed.Buffer = buf
							ed.Refresh()
							m.insertDlgOpen = true
							a.NotifyDB()
						})
					}
				})
			})

			// Find / Sort / Projection / Limit bar (for Table & JSON views)
			ui.Show(func() bool {
				a.readDB()
				return m.subView == 0 || m.subView == 1
			}, func() {
				ui.Row().Style(style.NoShrink(true), style.Gap(6), style.Align(style.Center)).Children(func() {
					ui.TextInput(filterSig).Placeholder(locales.DbMongoFilterPlaceholder()).Key("mongo-filter").Style(style.Font(FontMono), style.Grow(2), style.MinWidth(120), style.Height(30))
					ui.TextInput(sortSig).Placeholder(locales.DbMongoSortPlaceholder()).Key("mongo-sort").Style(style.Font(FontMono), style.Grow(1), style.MinWidth(90), style.Height(30))
					ui.TextInput(projSig).Placeholder(locales.DbMongoProjPlaceholder()).Key("mongo-proj").Style(style.Font(FontMono), style.Grow(1), style.MinWidth(90), style.Height(30))
					ui.TextInput(limitSig).Key("mongo-limit").Style(style.Font(FontMono), style.Width(54), style.NoShrink(true), style.Height(30))
					ui.PrimaryButton(locales.DbMongoFindBtn()).Key("mongo-run-find").Style(style.Height(30), style.NoShrink(true)).OnClick(func() {
						a.runMongoFind(false, false)
					})
					ui.Button(locales.DbMongoExplainBtn()).Key("mongo-run-explain").Style(style.Height(30), style.NoShrink(true)).OnClick(func() {
						a.runMongoFind(true, false)
					})
				})
			})

			// Main body
			ui.Column().Style(
				style.Grow(1), style.MinHeight(0),
				style.Background(style.Palette.Surface), style.Radius(12),
				style.BorderWidth(1), style.BorderColor(pal.Line), style.Overflow(style.Clip),
			).Children(func() {
				ui.Dynamic(func() {
					a.readDB()
					switch m.subView {
					case 2:
						a.dbMongoIndexesPane()
					case 3:
						a.dbMongoAggregatePane(aggSig)
					default:
						a.dbMongoDocumentsPane()
					}
				})
			})
		})
	})

	a.dbMongoDialogs()
}

func (a *App) dbMongoDocumentsPane() {
	s := &a.dbView
	m := &s.mongo
	if m.docsLoading {
		ui.Text(locales.Loading()).Style(style.FontSize(12.5), style.TextColor(style.Palette.TextMuted), style.Padding(16, 16))
		return
	}
	if m.docsErr != "" {
		ui.Text(m.docsErr).Style(style.Font(FontMono), style.FontSize(12), style.TextColor(style.Palette.Danger), style.Padding(16, 16))
		return
	}
	if m.result != nil && m.result.ExplainJSON != "" {
		ui.ScrollView().Style(style.Grow(1), style.MinHeight(0), style.Padding(12, 14)).Children(func() {
			ui.Text(m.result.ExplainJSON).Style(style.Font(FontMono), style.FontSize(11.5))
		})
		return
	}
	if m.result == nil || len(m.result.Documents) == 0 {
		ui.Text(locales.DbMongoNoDocs()).Style(style.FontSize(12.5), style.TextColor(style.Palette.TextMuted), style.Padding(16, 16))
		return
	}

	ui.Row().Style(style.Grow(1), style.MinHeight(0)).Children(func() {
		// Document list (Table or JSON preview)
		ui.ScrollView().Style(style.Grow(1), style.MinWidth(0), style.Height(style.Fill), style.Padding(8, 10)).Children(func() {
			cols := m.result.Columns
			if len(cols) > 6 {
				cols = cols[:6]
			}
			ui.Column().Style(style.Gap(4)).Children(func() {
				if m.subView == 0 && len(cols) > 0 {
					ui.Row().Style(style.Padding(6, 8), style.Gap(8), style.BorderWidth(0, 0, 1, 0), style.BorderColor(pal.Line)).Children(func() {
						for _, col := range cols {
							ui.Text(col).Style(style.Font(FontMono), style.FontSize(11), style.FontWeight(600), style.TextColor(style.Palette.TextMuted), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
						}
					})
				}
				for i, doc := range m.result.Documents {
					idx := i
					cur := doc
					selected := idx == m.selectedIdx
					bg := style.Transparent
					if selected {
						bg = pal.Muted
					}
					ui.ButtonBase().Key("mongo-doc:"+strconv.Itoa(idx)).Style(
						style.Width(style.Fill), style.Padding(6, 8), style.Radius(8),
						style.Background(bg), style.Hover(style.Background(pal.Muted)),
					).OnClick(func() {
						m.selectedIdx = idx
						m.docOrigJSON = cur.JSON
						m.docIDJSON = cur.IDJSON
						m.docErr = ""
						m.setDocEditorText(cur.JSON)
						a.NotifyDB()
					}).Children(func() {
						if m.subView == 1 {
							preview := strings.ReplaceAll(cur.JSON, "\n", " ")
							if len(preview) > 160 {
								preview = preview[:160] + "…"
							}
							ui.Text(preview).Style(style.Font(FontMono), style.FontSize(11.5), style.SingleLine(true), style.Grow(1), style.MinWidth(0))
						} else {
							ui.Row().Style(style.Width(style.Fill), style.Gap(8)).Children(func() {
								for _, col := range cols {
									val := cmp.Or(cur.Fields[col], "—")
									ui.Text(val).Style(style.Font(FontMono), style.FontSize(11.5), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
								}
							})
						}
					})
				}
			})
		})

		// Right JSON Document Inspector
		if m.selectedIdx >= 0 && m.selectedIdx < len(m.result.Documents) {
			ed := m.ensureDocEditor(m.docOrigJSON)
			ui.Column().Style(
				style.Width(340), style.NoShrink(true), style.Height(style.Fill),
				style.BorderWidth(0, 0, 0, 1), style.BorderColor(pal.Line),
			).Children(func() {
				ui.Row().Style(style.NoShrink(true), style.Padding(8, 10), style.Gap(6), style.Align(style.Center), style.BorderWidth(0, 0, 1, 0), style.BorderColor(pal.Line)).Children(func() {
					ui.Text("_id: "+cmp.Or(m.result.Documents[m.selectedIdx].ID, "?")).Style(style.Font(FontMono), style.FontSize(11.5), style.FontWeight(600), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
					saveBtn := ui.PrimaryButton(locales.DbConnSaveOnly()).Key("mongo-save-doc").Style(style.Height(26))
					delBtn := ui.Button(locales.KubeResourceDelete()).Key("mongo-del-doc").Style(style.Height(26))
					if s.readOnly || m.docSaving {
						saveBtn.Disabled(func() bool { return true })
						delBtn.Disabled(func() bool { return true })
					} else {
						saveBtn.OnClick(func() {
							nextJSON := ed.Buffer.String()
							if !json.Valid([]byte(strings.TrimSpace(nextJSON))) {
								m.docErr = locales.DbJSONInvalid("syntax error")
								a.NotifyDB()
								return
							}
							m.docErr = ""
							m.diffOldJSON = m.docOrigJSON
							m.diffNewJSON = nextJSON
							m.diffDlgOpen = true
							a.NotifyDB()
						})
						delBtn.OnClick(func() {
							m.deleteDlgOpen = true
							a.NotifyDB()
						})
					}
				})
				if m.docErr != "" {
					ui.Text(m.docErr).Style(style.FontSize(11), style.TextColor(style.Palette.Danger), style.Padding(6, 10))
				}
				ui.Column().Style(style.Grow(1), style.MinHeight(0)).Children(func() {
					editor.View(ed).Key("mongo-doc-editor").Style(style.Width(style.Fill), style.Height(style.Fill))
				})
			})
		}
	})
}

func (a *App) dbMongoIndexesPane() {
	m := &a.dbView.mongo
	if m.indexesErr != "" {
		ui.Text(m.indexesErr).Style(style.FontSize(12), style.TextColor(style.Palette.Danger), style.Padding(16, 16))
		return
	}
	ui.ScrollView().Style(style.Grow(1), style.MinHeight(0), style.Padding(10, 14)).Children(func() {
		ui.Column().Style(style.Gap(6)).Children(func() {
			for _, idx := range m.indexes {
				ui.Row().Style(style.Padding(8, 10), style.Radius(8), style.Background(pal.Subtle), style.Gap(10), style.Align(style.Center)).Children(func() {
					ui.Text(idx.Name).Style(style.Font(FontMono), style.FontSize(12), style.FontWeight(600), style.Width(180), style.SingleLine(true))
					ui.Text(idx.Keys).Style(style.Font(FontMono), style.FontSize(11.5), style.TextColor(style.Palette.TextMuted), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
					if idx.Unique {
						ui.Text("UNIQUE").Style(style.FontSize(10.5), style.FontWeight(600), style.TextColor(pal.Info))
					}
				})
			}
		})
	})
}

func (a *App) dbMongoAggregatePane(aggSig *ui.Signal[string]) {
	m := &a.dbView.mongo
	ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Padding(12, 14), style.Gap(10)).Children(func() {
		ui.Row().Style(style.NoShrink(true), style.Gap(6), style.Align(style.Center)).Children(func() {
			ui.TextInput(aggSig).Placeholder(locales.DbMongoAggregatePlaceholder()).Key("mongo-agg-input").Style(style.Font(FontMono), style.Grow(1), style.MinWidth(0), style.Height(30))
			ui.PrimaryButton(locales.DbMongoFindBtn()).Key("mongo-agg-run").Style(style.Height(30)).OnClick(func() {
				a.runMongoAggregate(false)
			})
			ui.Button(locales.DbMongoExplainBtn()).Key("mongo-agg-explain").Style(style.Height(30)).OnClick(func() {
				a.runMongoAggregate(true)
			})
		})
		if m.aggLoading {
			ui.Text(locales.Loading()).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
			return
		}
		if m.aggErr != "" {
			ui.Text(m.aggErr).Style(style.Font(FontMono), style.FontSize(12), style.TextColor(style.Palette.Danger))
			return
		}
		if m.aggResult != nil {
			ui.ScrollView().Style(style.Grow(1), style.MinHeight(0)).Children(func() {
				if m.aggResult.ExplainJSON != "" {
					ui.Text(m.aggResult.ExplainJSON).Style(style.Font(FontMono), style.FontSize(11.5))
					return
				}
				var parts []string
				for _, d := range m.aggResult.Documents {
					parts = append(parts, d.JSON)
				}
				ui.Text(strings.Join(parts, "\n\n")).Style(style.Font(FontMono), style.FontSize(11.5))
			})
		}
	})
}

func (a *App) dbMongoDialogs() {
	s := &a.dbView
	m := &s.mongo

	// Diff confirmation dialog for ReplaceDocument
	diffSig := boundSignal(func() bool {
		a.readDB()
		return m.diffDlgOpen
	}, func(v bool) {
		m.diffDlgOpen = v
		a.NotifyDB()
	})
	dialogBase(diffSig, func(backdrop, panel ui.Element) {
		styleDBDialog(backdrop, panel, 620, 520)
		dialogHeader(locales.DbMongoDiffTitle(), m.selected, "mongo-diff-close", func() { diffSig.Set(false) })
		ui.ScrollView().Style(style.Grow(1), style.MinHeight(0), style.Padding(12, 16)).Children(func() {
			ui.Text(simpleLineDiff(m.diffOldJSON, m.diffNewJSON)).Style(style.Font(FontMono), style.FontSize(11.5))
		})
		dialogFooter(func() {
			ui.Button(locales.Cancel()).OnClick(func() { diffSig.Set(false) })
			ui.PrimaryButton(locales.DbConnSaveOnly()).Key("mongo-confirm-save").OnClick(func() {
				if a.ReplaceMongoDoc == nil {
					diffSig.Set(false)
					return
				}
				m.docSaving = true
				diffSig.Set(false)
				a.ReplaceMongoDoc(s.sessionID, m.selected, m.docIDJSON, m.diffNewJSON, func(err error) {
					m.docSaving = false
					if err != nil {
						m.docErr = err.Error()
						a.NotifyDB()
						return
					}
					a.runMongoFind(false, true)
				})
			})
		})
	})

	// Delete confirmation dialog
	delSig := boundSignal(func() bool {
		a.readDB()
		return m.deleteDlgOpen
	}, func(v bool) {
		m.deleteDlgOpen = v
		a.NotifyDB()
	})
	dialogBase(delSig, func(backdrop, panel ui.Element) {
		styleDBDialog(backdrop, panel, 420, 240)
		dialogHeader(locales.DbMongoDeleteTitle(), m.selected, "mongo-del-close", func() { delSig.Set(false) })
		ui.Column().Style(style.Padding(12, 16)).Children(func() {
			ui.Text("_id: "+m.docIDJSON).Style(style.Font(FontMono), style.FontSize(12), style.TextColor(style.Palette.TextMuted))
		})
		dialogFooter(func() {
			ui.Button(locales.Cancel()).OnClick(func() { delSig.Set(false) })
			ui.Button(locales.KubeResourceDelete()).Key("mongo-confirm-delete").Style(style.Background(style.Palette.Danger), style.TextColor(style.Palette.Surface)).OnClick(func() {
				if a.DeleteMongoDoc == nil {
					delSig.Set(false)
					return
				}
				m.docSaving = true
				delSig.Set(false)
				a.DeleteMongoDoc(s.sessionID, m.selected, m.docIDJSON, func(err error) {
					m.docSaving = false
					if err != nil {
						m.docErr = err.Error()
						a.NotifyDB()
						return
					}
					a.runMongoFind(false, true)
				})
			})
		})
	})

	// Insert new document dialog
	insSig := boundSignal(func() bool {
		a.readDB()
		return m.insertDlgOpen
	}, func(v bool) {
		m.insertDlgOpen = v
		a.NotifyDB()
	})
	dialogBase(insSig, func(backdrop, panel ui.Element) {
		styleDBDialog(backdrop, panel, 560, 440)
		dialogHeader(locales.DbMongoInsertTitle(), m.selected, "mongo-ins-close", func() { insSig.Set(false) })
		ed := m.ensureInsertEditor()
		ui.Column().Style(style.Grow(1), style.MinHeight(200), style.Padding(10, 16), style.Gap(6)).Children(func() {
			if m.insertErr != "" {
				ui.Text(m.insertErr).Style(style.FontSize(11.5), style.TextColor(style.Palette.Danger))
			}
			editor.View(ed).Key("mongo-insert-editor").Style(style.Width(style.Fill), style.Grow(1), style.MinHeight(180))
		})
		dialogFooter(func() {
			ui.Button(locales.Cancel()).OnClick(func() { insSig.Set(false) })
			ui.PrimaryButton(locales.DbMongoInsertTitle()).Key("mongo-confirm-insert").OnClick(func() {
				body := strings.TrimSpace(ed.Buffer.String())
				if !json.Valid([]byte(body)) {
					m.insertErr = locales.DbJSONInvalid("syntax error")
					a.NotifyDB()
					return
				}
				if a.InsertMongoDoc == nil {
					insSig.Set(false)
					return
				}
				m.insertErr = ""
				insSig.Set(false)
				a.InsertMongoDoc(s.sessionID, m.selected, body, func(_ string, err error) {
					if err != nil {
						m.docErr = err.Error()
						a.NotifyDB()
						return
					}
					a.runMongoFind(false, false)
				})
			})
		})
	})
}

func formatDBCompactCount(n int64) string {
	switch {
	case n >= 1_000_000:
		return fmt.Sprintf("%.1fM", float64(n)/1_000_000)
	case n >= 1_000:
		return fmt.Sprintf("%.1fK", float64(n)/1_000)
	default:
		return strconv.FormatInt(n, 10)
	}
}

func simpleLineDiff(oldText, newText string) string {
	oldLines := strings.Split(oldText, "\n")
	newLines := strings.Split(newText, "\n")
	var b strings.Builder
	maxLen := max(len(oldLines), len(newLines))
	for i := range maxLen {
		var o, n string
		hasO := i < len(oldLines)
		hasN := i < len(newLines)
		if hasO {
			o = oldLines[i]
		}
		if hasN {
			n = newLines[i]
		}
		if hasO && hasN && o == n {
			b.WriteString("  " + o + "\n")
			continue
		}
		if hasO {
			b.WriteString("- " + o + "\n")
		}
		if hasN {
			b.WriteString("+ " + n + "\n")
		}
	}
	return b.String()
}
