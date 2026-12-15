package ui

import (
	"cmp"
	"encoding/json"
	"strconv"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/Blinks44/hearth/internal/dbview"
	"github.com/Blinks44/hearth/locales"
)

type dbSearchState struct {
	indices     []dbview.SearchIndexInfo
	loading     bool
	err         string
	indexFilter string
	selected    string

	subView   int // 0 = Documents, 1 = Mapping
	queryText string
	useDSL    bool
	dslBody   string
	hitsLoad  bool
	hitsErr   string
	result    *dbview.SearchQueryResult

	mapping     string
	mappingErr  string
	selectedIdx int
	docEditor   *editor.State
	docOrigJSON string
	docID       string
	docSaving   bool
	docErr      string

	diffDlgOpen   bool
	diffOldJSON   string
	diffNewJSON   string
	deleteDlgOpen bool
	insertDlgOpen bool
	insertID      string
	insertEditor  *editor.State
	insertErr     string
}

func (st *dbSearchState) ensureDocEditor(initial string) *editor.State {
	if st.docEditor == nil {
		buf := editor.NewBuffer(initial)
		buf.SetLanguage(editor.LanguageFor("doc.json"))
		st.docEditor = &editor.State{
			Buffer:          buf,
			Font:            editor.Font{Family: FontMono, Size: 12},
			LineHeight:      1.45,
			GutterDigits:    2,
			SoftWrap:        true,
			NoFolding:       true,
			NoScrollPastEnd: true,
		}
	}
	return st.docEditor
}

func (st *dbSearchState) setDocEditorText(text string) {
	buf := editor.NewBuffer(text)
	buf.SetLanguage(editor.LanguageFor("doc.json"))
	if st.docEditor == nil {
		st.ensureDocEditor(text)
		return
	}
	st.docEditor.Buffer = buf
	st.docEditor.Refresh()
}

func (st *dbSearchState) ensureInsertEditor() *editor.State {
	if st.insertEditor == nil {
		buf := editor.NewBuffer("{\n  \n}")
		buf.SetLanguage(editor.LanguageFor("doc.json"))
		st.insertEditor = &editor.State{
			Buffer:          buf,
			Font:            editor.Font{Family: FontMono, Size: 12},
			LineHeight:      1.45,
			GutterDigits:    2,
			SoftWrap:        true,
			NoFolding:       true,
			NoScrollPastEnd: true,
		}
	}
	return st.insertEditor
}

func (a *App) loadSearchIndices() {
	s := &a.dbView
	if s.sessionID == 0 || a.LoadSearchIndices == nil {
		return
	}
	seq := s.seq
	s.search.loading = true
	s.search.err = ""
	a.NotifyDB()
	a.LoadSearchIndices(s.sessionID, func(idxs []dbview.SearchIndexInfo, err error) {
		if a.dbView.seq != seq {
			return
		}
		st := &a.dbView.search
		st.loading = false
		if err != nil {
			st.err = err.Error()
			a.NotifyDB()
			return
		}
		st.indices = idxs
		if st.selected == "" && len(idxs) > 0 {
			st.selected = idxs[0].Name
			a.NotifyDB()
			a.runSearchQuery()
			a.loadSearchMapping(idxs[0].Name)
			return
		}
		a.NotifyDB()
	})
}

func (a *App) selectSearchIndex(name string) {
	st := &a.dbView.search
	st.selected = name
	st.selectedIdx = -1
	st.docErr = ""
	st.hitsErr = ""
	a.NotifyDB()
	a.runSearchQuery()
	a.loadSearchMapping(name)
}

func (a *App) runSearchQuery() {
	s := &a.dbView
	st := &s.search
	if s.sessionID == 0 || a.RunSearchQuery == nil || st.selected == "" {
		return
	}
	seq := s.seq
	idxName := st.selected
	st.hitsLoad = true
	st.hitsErr = ""
	a.NotifyDB()
	req := dbview.SearchQueryRequest{
		Index:     idxName,
		QueryText: st.queryText,
		Limit:     50,
	}
	if st.useDSL {
		req.BodyJSON = st.dslBody
	}
	a.RunSearchQuery(s.sessionID, req, func(res dbview.SearchQueryResult, err error) {
		if a.dbView.seq != seq || a.dbView.search.selected != idxName {
			return
		}
		st := &a.dbView.search
		st.hitsLoad = false
		if err != nil {
			st.hitsErr = err.Error()
			a.NotifyDB()
			return
		}
		st.result = &res
		st.selectedIdx = -1
		if len(res.Hits) > 0 {
			st.selectedIdx = 0
			st.docOrigJSON = res.Hits[0].SourceJSON
			st.docID = res.Hits[0].ID
			st.setDocEditorText(res.Hits[0].SourceJSON)
		}
		a.NotifyDB()
	})
}

func (a *App) loadSearchMapping(index string) {
	s := &a.dbView
	if s.sessionID == 0 || a.LoadSearchMapping == nil || index == "" {
		return
	}
	seq := s.seq
	a.LoadSearchMapping(s.sessionID, index, func(mapping string, err error) {
		if a.dbView.seq != seq || a.dbView.search.selected != index {
			return
		}
		st := &a.dbView.search
		if err != nil {
			st.mappingErr = err.Error()
		} else {
			st.mappingErr = ""
			st.mapping = mapping
		}
		a.NotifyDB()
	})
}

func (a *App) dbSearchIndicesView() {
	s := &a.dbView
	st := &s.search

	idxFilterSig := boundSignal(func() string {
		a.readDB()
		return st.indexFilter
	}, func(v string) {
		st.indexFilter = v
		a.NotifyDB()
	})
	querySig := boundSignal(func() string {
		a.readDB()
		if st.useDSL {
			return st.dslBody
		}
		return st.queryText
	}, func(v string) {
		if st.useDSL {
			st.dslBody = v
		} else {
			st.queryText = v
		}
	})

	ui.Row().Style(style.Grow(1), style.MinHeight(0), style.Gap(12)).Children(func() {
		// Left sidebar: indices list
		ui.Column().Style(
			style.Width(230), style.NoShrink(true), style.Height(style.Fill),
			style.Background(style.Palette.Surface), style.Radius(12),
			style.BorderWidth(1), style.BorderColor(pal.Line), style.Overflow(style.Clip),
		).Children(func() {
			ui.Row().Style(style.NoShrink(true), style.Padding(10, 10, 8, 10), style.Gap(6)).Children(func() {
				ui.TextInput(idxFilterSig).Placeholder(locales.DbTabIndices()).Key("search-idx-filter").Style(style.Grow(1), style.MinWidth(0), style.Height(28))
			})
			ui.ScrollView().Style(style.Grow(1), style.MinHeight(0), style.Padding(0, 6, 8, 6)).Children(func() {
				ui.Dynamic(func() {
					a.readDB()
					if st.loading && len(st.indices) == 0 {
						ui.Text(locales.Loading()).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.Padding(8, 10))
						return
					}
					if st.err != "" {
						ui.Text(st.err).Style(style.FontSize(11.5), style.TextColor(style.Palette.Danger), style.Padding(8, 10))
						return
					}
					q := strings.ToLower(strings.TrimSpace(st.indexFilter))
					shown := 0
					ui.Column().Style(style.Gap(2)).Children(func() {
						for _, idx := range st.indices {
							if q != "" && !strings.Contains(strings.ToLower(idx.Name), q) {
								continue
							}
							shown++
							cur := idx
							active := cur.Name == st.selected
							bg := style.Transparent
							if active {
								bg = pal.Muted
							}
							dotColor := pal.TextFaint
							switch cur.Health {
							case "green":
								dotColor = style.Palette.Success
							case "yellow":
								dotColor = style.Palette.Warning
							case "red":
								dotColor = style.Palette.Danger
							}
							ui.ButtonBase().Key("search-idx:"+cur.Name).Style(
								style.Width(style.Fill), style.Padding(7, 10), style.Radius(8),
								style.Background(bg), style.Hover(style.Background(pal.Muted)),
								style.Align(style.Center), style.Gap(6),
							).OnClick(func() {
								a.selectSearchIndex(cur.Name)
							}).Children(func() {
								ui.Box().Style(style.Width(7), style.Height(7), style.Radius(4), style.Background(dotColor), style.NoShrink(true))
								lbl := ui.Text(cur.Name).Style(style.FontSize(12.5), style.FontWeight(500), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
								tipIfTruncated(lbl, cur.Name)
								if cur.DocCount >= 0 {
									ui.Text(formatDBCompactCount(cur.DocCount)).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint), style.NoShrink(true))
								}
							})
						}
					})
					if shown == 0 {
						ui.Text(locales.DbSearchNoIndices()).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.Padding(10, 10))
					}
				})
			})
		})

		// Right content area
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Height(style.Fill), style.Gap(10)).Children(func() {
			ui.Row().Style(style.NoShrink(true), style.Gap(6), style.Align(style.Center)).Children(func() {
				ui.Dynamic(func() {
					a.readDB()
					tabs := []string{locales.DbSearchSubDocs(), locales.DbSearchSubMapping()}
					for i, title := range tabs {
						idx := i
						bg := style.Transparent
						fg := style.Palette.TextMuted
						if st.subView == idx {
							bg = pal.Muted
							fg = style.Palette.Text
						}
						ui.ButtonBase().Key("search-sub:"+strconv.Itoa(idx)).Style(
							style.Height(28), style.Padding(0, 10), style.Radius(8),
							style.Background(bg), style.Hover(style.Background(pal.Muted)),
							style.Align(style.Center),
						).OnClick(func() {
							st.subView = idx
							a.NotifyDB()
						}).Children(func() {
							ui.Text(title).Style(style.FontSize(12), style.FontWeight(500), style.TextColor(fg), style.SingleLine(true))
						})
					}
				})
				ui.Box().Style(style.Grow(1), style.Height(1))
				ui.Dynamic(func() {
					a.readDB()
					if st.selected == "" {
						return
					}
					btn := ui.PrimaryButton(locales.DbMongoAddDoc()).Key("search-add-doc").Style(style.Height(28))
					if s.readOnly {
						btn.Disabled(func() bool { return true })
					} else {
						btn.OnClick(func() {
							st.insertErr = ""
							st.insertID = ""
							ed := st.ensureInsertEditor()
							buf := editor.NewBuffer("{\n  \n}")
							buf.SetLanguage(editor.LanguageFor("doc.json"))
							ed.Buffer = buf
							ed.Refresh()
							st.insertDlgOpen = true
							a.NotifyDB()
						})
					}
				})
			})

			ui.Show(func() bool {
				a.readDB()
				return st.subView == 0
			}, func() {
				ui.Row().Style(style.NoShrink(true), style.Gap(6), style.Align(style.Center)).Children(func() {
					ui.TextInput(querySig).Placeholder(locales.DbSearchQueryPlaceholder()).Key("search-query-input").Style(style.Font(FontMono), style.Grow(1), style.MinWidth(0), style.Height(30))
					ui.Dynamic(func() {
						a.readDB()
						bg := style.Transparent
						if st.useDSL {
							bg = pal.Muted
						}
						ui.ButtonBase().Key("search-dsl-toggle").Style(
							style.Height(30), style.Padding(0, 10), style.Radius(8),
							style.Background(bg), style.BorderWidth(1), style.BorderColor(pal.Line),
							style.Align(style.Center), style.NoShrink(true),
						).OnClick(func() {
							st.useDSL = !st.useDSL
							a.NotifyDB()
						}).Children(func() {
							ui.Text(locales.DbSearchDSLToggle()).Style(style.FontSize(11.5), style.FontWeight(500))
						})
					})
					ui.PrimaryButton(locales.DbSearchBtn()).Key("search-run").Style(style.Height(30), style.NoShrink(true)).OnClick(func() {
						a.runSearchQuery()
					})
				})
			})

			ui.Column().Style(
				style.Grow(1), style.MinHeight(0),
				style.Background(style.Palette.Surface), style.Radius(12),
				style.BorderWidth(1), style.BorderColor(pal.Line), style.Overflow(style.Clip),
			).Children(func() {
				ui.Dynamic(func() {
					a.readDB()
					if st.subView == 1 {
						if st.mappingErr != "" {
							ui.Text(st.mappingErr).Style(style.FontSize(12), style.TextColor(style.Palette.Danger), style.Padding(16, 16))
							return
						}
						ui.ScrollView().Style(style.Grow(1), style.MinHeight(0), style.Padding(12, 14)).Children(func() {
							ui.Text(st.mapping).Style(style.Font(FontMono), style.FontSize(11.5))
						})
						return
					}
					a.dbSearchHitsPane()
				})
			})
		})
	})

	a.dbSearchDialogs()
}

func (a *App) dbSearchHitsPane() {
	s := &a.dbView
	st := &s.search
	if st.hitsLoad {
		ui.Text(locales.Loading()).Style(style.FontSize(12.5), style.TextColor(style.Palette.TextMuted), style.Padding(16, 16))
		return
	}
	if st.hitsErr != "" {
		ui.Text(st.hitsErr).Style(style.Font(FontMono), style.FontSize(12), style.TextColor(style.Palette.Danger), style.Padding(16, 16))
		return
	}
	if st.result == nil || len(st.result.Hits) == 0 {
		ui.Text(locales.DbSearchNoHits()).Style(style.FontSize(12.5), style.TextColor(style.Palette.TextMuted), style.Padding(16, 16))
		return
	}

	ui.Row().Style(style.Grow(1), style.MinHeight(0)).Children(func() {
		ui.ScrollView().Style(style.Grow(1), style.MinWidth(0), style.Height(style.Fill), style.Padding(8, 10)).Children(func() {
			cols := st.result.Columns
			if len(cols) > 5 {
				cols = cols[:5]
			}
			ui.Column().Style(style.Gap(4)).Children(func() {
				if len(cols) > 0 {
					ui.Row().Style(style.Padding(6, 8), style.Gap(8), style.BorderWidth(0, 0, 1, 0), style.BorderColor(pal.Line)).Children(func() {
						for _, col := range cols {
							ui.Text(col).Style(style.Font(FontMono), style.FontSize(11), style.FontWeight(600), style.TextColor(style.Palette.TextMuted), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
						}
					})
				}
				for i, hit := range st.result.Hits {
					idx := i
					cur := hit
					bg := style.Transparent
					if idx == st.selectedIdx {
						bg = pal.Muted
					}
					ui.ButtonBase().Key("search-hit:"+strconv.Itoa(idx)).Style(
						style.Width(style.Fill), style.Padding(6, 8), style.Radius(8),
						style.Background(bg), style.Hover(style.Background(pal.Muted)),
					).OnClick(func() {
						st.selectedIdx = idx
						st.docOrigJSON = cur.SourceJSON
						st.docID = cur.ID
						st.docErr = ""
						st.setDocEditorText(cur.SourceJSON)
						a.NotifyDB()
					}).Children(func() {
						ui.Row().Style(style.Width(style.Fill), style.Gap(8)).Children(func() {
							for _, col := range cols {
								val := cmp.Or(cur.Fields[col], "—")
								ui.Text(val).Style(style.Font(FontMono), style.FontSize(11.5), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
							}
						})
					})
				}
			})
		})

		if st.selectedIdx >= 0 && st.selectedIdx < len(st.result.Hits) {
			ed := st.ensureDocEditor(st.docOrigJSON)
			ui.Column().Style(
				style.Width(340), style.NoShrink(true), style.Height(style.Fill),
				style.BorderWidth(0, 0, 0, 1), style.BorderColor(pal.Line),
			).Children(func() {
				ui.Row().Style(style.NoShrink(true), style.Padding(8, 10), style.Gap(6), style.Align(style.Center), style.BorderWidth(0, 0, 1, 0), style.BorderColor(pal.Line)).Children(func() {
					ui.Text("id: "+cmp.Or(st.docID, "?")).Style(style.Font(FontMono), style.FontSize(11.5), style.FontWeight(600), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
					saveBtn := ui.PrimaryButton(locales.DbConnSaveOnly()).Key("search-save-doc").Style(style.Height(26))
					delBtn := ui.Button(locales.KubeResourceDelete()).Key("search-del-doc").Style(style.Height(26))
					if s.readOnly || st.docSaving {
						saveBtn.Disabled(func() bool { return true })
						delBtn.Disabled(func() bool { return true })
					} else {
						saveBtn.OnClick(func() {
							nextJSON := ed.Buffer.String()
							if !json.Valid([]byte(strings.TrimSpace(nextJSON))) {
								st.docErr = locales.DbJSONInvalid("syntax error")
								a.NotifyDB()
								return
							}
							st.docErr = ""
							st.diffOldJSON = st.docOrigJSON
							st.diffNewJSON = nextJSON
							st.diffDlgOpen = true
							a.NotifyDB()
						})
						delBtn.OnClick(func() {
							st.deleteDlgOpen = true
							a.NotifyDB()
						})
					}
				})
				if st.docErr != "" {
					ui.Text(st.docErr).Style(style.FontSize(11), style.TextColor(style.Palette.Danger), style.Padding(6, 10))
				}
				ui.Column().Style(style.Grow(1), style.MinHeight(0)).Children(func() {
					editor.View(ed).Key("search-doc-editor").Style(style.Width(style.Fill), style.Height(style.Fill))
				})
			})
		}
	})
}

func (a *App) dbSearchDialogs() {
	s := &a.dbView
	st := &s.search

	diffSig := boundSignal(func() bool {
		a.readDB()
		return st.diffDlgOpen
	}, func(v bool) {
		st.diffDlgOpen = v
		a.NotifyDB()
	})
	dialogBase(diffSig, func(backdrop, panel ui.Element) {
		styleDBDialog(backdrop, panel, 620, 520)
		dialogHeader(locales.DbMongoDiffTitle(), st.selected, "search-diff-close", func() { diffSig.Set(false) })
		ui.ScrollView().Style(style.Grow(1), style.MinHeight(0), style.Padding(12, 16)).Children(func() {
			ui.Text(simpleLineDiff(st.diffOldJSON, st.diffNewJSON)).Style(style.Font(FontMono), style.FontSize(11.5))
		})
		dialogFooter(func() {
			ui.Button(locales.Cancel()).OnClick(func() { diffSig.Set(false) })
			ui.PrimaryButton(locales.DbConnSaveOnly()).Key("search-confirm-save").OnClick(func() {
				if a.UpsertSearchDoc == nil {
					diffSig.Set(false)
					return
				}
				st.docSaving = true
				diffSig.Set(false)
				a.UpsertSearchDoc(s.sessionID, st.selected, st.docID, st.diffNewJSON, func(_ string, err error) {
					st.docSaving = false
					if err != nil {
						st.docErr = err.Error()
						a.NotifyDB()
						return
					}
					a.runSearchQuery()
				})
			})
		})
	})

	delSig := boundSignal(func() bool {
		a.readDB()
		return st.deleteDlgOpen
	}, func(v bool) {
		st.deleteDlgOpen = v
		a.NotifyDB()
	})
	dialogBase(delSig, func(backdrop, panel ui.Element) {
		styleDBDialog(backdrop, panel, 420, 240)
		dialogHeader(locales.DbMongoDeleteTitle(), st.selected, "search-del-close", func() { delSig.Set(false) })
		ui.Column().Style(style.Padding(12, 16)).Children(func() {
			ui.Text("id: "+st.docID).Style(style.Font(FontMono), style.FontSize(12), style.TextColor(style.Palette.TextMuted))
		})
		dialogFooter(func() {
			ui.Button(locales.Cancel()).OnClick(func() { delSig.Set(false) })
			ui.Button(locales.KubeResourceDelete()).Key("search-confirm-delete").Style(style.Background(style.Palette.Danger), style.TextColor(style.Palette.Surface)).OnClick(func() {
				if a.DeleteSearchDoc == nil {
					delSig.Set(false)
					return
				}
				st.docSaving = true
				delSig.Set(false)
				a.DeleteSearchDoc(s.sessionID, st.selected, st.docID, func(err error) {
					st.docSaving = false
					if err != nil {
						st.docErr = err.Error()
						a.NotifyDB()
						return
					}
					a.runSearchQuery()
				})
			})
		})
	})

	insSig := boundSignal(func() bool {
		a.readDB()
		return st.insertDlgOpen
	}, func(v bool) {
		st.insertDlgOpen = v
		a.NotifyDB()
	})
	idSig := boundSignal(func() string {
		a.readDB()
		return st.insertID
	}, func(v string) {
		st.insertID = v
	})
	dialogBase(insSig, func(backdrop, panel ui.Element) {
		styleDBDialog(backdrop, panel, 560, 460)
		dialogHeader(locales.DbMongoInsertTitle(), st.selected, "search-ins-close", func() { insSig.Set(false) })
		ed := st.ensureInsertEditor()
		ui.Column().Style(style.Grow(1), style.MinHeight(200), style.Padding(10, 16), style.Gap(8)).Children(func() {
			ui.TextInput(idSig).Placeholder(locales.DbSearchDocIDLabel()).Key("search-insert-id").Style(style.Font(FontMono), style.Height(30))
			if st.insertErr != "" {
				ui.Text(st.insertErr).Style(style.FontSize(11.5), style.TextColor(style.Palette.Danger))
			}
			editor.View(ed).Key("search-insert-editor").Style(style.Width(style.Fill), style.Grow(1), style.MinHeight(180))
		})
		dialogFooter(func() {
			ui.Button(locales.Cancel()).OnClick(func() { insSig.Set(false) })
			ui.PrimaryButton(locales.DbMongoInsertTitle()).Key("search-confirm-insert").OnClick(func() {
				body := strings.TrimSpace(ed.Buffer.String())
				if !json.Valid([]byte(body)) {
					st.insertErr = locales.DbJSONInvalid("syntax error")
					a.NotifyDB()
					return
				}
				if a.UpsertSearchDoc == nil {
					insSig.Set(false)
					return
				}
				st.insertErr = ""
				insSig.Set(false)
				a.UpsertSearchDoc(s.sessionID, st.selected, strings.TrimSpace(st.insertID), body, func(_ string, err error) {
					if err != nil {
						st.docErr = err.Error()
						a.NotifyDB()
						return
					}
					a.runSearchQuery()
				})
			})
		})
	})
}
