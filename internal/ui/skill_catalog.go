package ui

import (
	"bytes"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/ai"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/skillcatalog"
	"github.com/Blinks44/hearth/internal/store"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/locales"
)

type skillCatalogCached struct {
	skills []skillcatalog.Skill
	dirs   map[string]string
}

type skillCatalogState struct {
	// repo is an index into Repositories(), len(Repositories()) for skills.sh
	// directory search, or len(Repositories())+1 for a loaded custom repository.
	repo                 int
	custom               *skillcatalog.Repository
	customURL            string
	urlErr               string
	loading              bool
	skills               []skillcatalog.Skill
	dirs                 map[string]string
	err                  string
	chosen, query, agent string
	project              string
	file                 string
	cancel               func()

	skillsShQuery     string
	skillsShLastQuery string
	skillsShLoading   bool
	skillsShErr       string
	skillsShResults   []skillcatalog.SearchResult
	skillsShCancel    func()
}

func skillsShTabIndex() int { return len(skillcatalog.Repositories()) }
func customTabIndex() int   { return len(skillcatalog.Repositories()) + 1 }

func (s *skillCatalogState) isSkillsSh() bool {
	return s.repo == skillsShTabIndex()
}

func (s *skillCatalogState) activeRepo() skillcatalog.Repository {
	repos := skillcatalog.Repositories()
	if s.custom != nil && s.repo == customTabIndex() {
		return *s.custom
	}
	if s.repo >= 0 && s.repo < len(repos) {
		return repos[s.repo]
	}
	return repos[0]
}

// defaultCatalogAgent picks the first installed agent that supports skills,
// falling back to the first sorted directory entry when none are installed.
func (a *App) defaultCatalogAgent(dirs map[string]string) string {
	for _, id := range a.foundIDs() {
		if dirs[id] != "" {
			return id
		}
	}
	var ids []string
	for id := range dirs {
		ids = append(ids, id)
	}
	slices.SortFunc(ids, func(x, y string) int { return strings.Compare(agentTitle(x), agentTitle(y)) })
	if len(ids) > 0 {
		return ids[0]
	}
	return ""
}

func (a *App) openSkillCatalog(repo int) {
	a.openSkillCatalogRepo(repo, nil, "", false)
}

func (a *App) openSkillCatalogForProject(project string) {
	a.openSkillCatalogRepo(0, nil, "", false)
	if a.skillCatalog != nil {
		a.skillCatalog.project = project
		a.NotifyAI()
	}
	a.router.Push(skillsPage)
}

func (a *App) openSkillsShTab() {
	if a.skillCatalog == nil {
		a.skillCatalog = &skillCatalogState{repo: skillsShTabIndex()}
		a.skillCatalogOpen = true
		a.NotifyAI()
		return
	}
	if a.skillCatalog.cancel != nil {
		a.skillCatalog.cancel()
		a.skillCatalog.cancel = nil
	}
	a.skillCatalog.loading = false
	a.skillCatalog.repo = skillsShTabIndex()
	a.skillCatalogOpen = true
	a.NotifyAI()
}

func (a *App) runSkillsShSearch() {
	s := a.skillCatalog
	if s == nil {
		return
	}
	if s.skillsShCancel != nil {
		s.skillsShCancel()
		s.skillsShCancel = nil
	}
	q := strings.TrimSpace(s.skillsShQuery)
	s.skillsShErr = ""
	if q == "" {
		s.skillsShLastQuery = ""
		s.skillsShResults = nil
		s.skillsShLoading = false
		a.NotifyAI()
		return
	}
	if a.SearchSkillsSh == nil {
		s.skillsShLoading = false
		a.NotifyAI()
		return
	}
	s.skillsShLastQuery = q
	s.skillsShLoading = true
	a.NotifyAI()
	state := s
	state.skillsShCancel = a.SearchSkillsSh(q, func(results []skillcatalog.SearchResult, err error) {
		if a.skillCatalog != state {
			return
		}
		state.skillsShLoading = false
		if err != nil {
			state.skillsShErr = err.Error()
			state.skillsShResults = nil
			a.NotifyAI()
			return
		}
		state.skillsShResults = results
		a.NotifyAI()
	})
}

func (a *App) refreshSkillCatalog() {
	if a.skillCatalog == nil {
		a.openSkillCatalogRepo(0, nil, "", true)
		return
	}
	if a.skillCatalog.isSkillsSh() {
		a.runSkillsShSearch()
		return
	}
	if a.skillCatalog.custom != nil && a.skillCatalog.repo == customTabIndex() {
		custom := *a.skillCatalog.custom
		a.openSkillCatalogRepo(customTabIndex(), &custom, a.skillCatalog.chosen, true)
		return
	}
	a.openSkillCatalogRepo(a.skillCatalog.repo, nil, a.skillCatalog.chosen, true)
}

func selectSkillByHint(skills []skillcatalog.Skill, want string) string {
	want = strings.TrimSpace(want)
	if want == "" {
		return ""
	}
	for _, sk := range skills {
		if strings.EqualFold(sk.Dir, want) || strings.EqualFold(sk.Name, want) {
			return sk.Dir
		}
	}
	return ""
}

func (a *App) openSkillCatalogRepo(repo int, custom *skillcatalog.Repository, wantSkill string, force bool) {
	if a.skillCatalog != nil && a.skillCatalog.cancel != nil {
		a.skillCatalog.cancel()
	}
	repos := skillcatalog.Repositories()
	var target skillcatalog.Repository
	repoIdx := repo
	if custom != nil {
		target = *custom
		repoIdx = customTabIndex()
	} else {
		if repoIdx < 0 || repoIdx >= len(repos) {
			repoIdx = 0
		}
		target = repos[repoIdx]
	}
	state := &skillCatalogState{repo: repoIdx, loading: true}
	if a.skillCatalog != nil {
		state.agent = a.skillCatalog.agent
		state.project = a.skillCatalog.project
		state.customURL = a.skillCatalog.customURL
		state.skillsShQuery = a.skillCatalog.skillsShQuery
		state.skillsShLastQuery = a.skillCatalog.skillsShLastQuery
		state.skillsShResults = a.skillCatalog.skillsShResults
		state.skillsShErr = a.skillCatalog.skillsShErr
		if custom == nil {
			state.custom = a.skillCatalog.custom
		}
	}
	if custom != nil {
		c := *custom
		state.custom = &c
	}
	a.skillCatalog = state
	a.skillCatalogOpen = true

	key := target.Key()
	if force && a.skillCatalogCache != nil {
		delete(a.skillCatalogCache, key)
	}
	if !force {
		if cached, ok := a.skillCatalogCache[key]; ok {
			state.loading = false
			state.skills = cached.skills
			state.dirs = cached.dirs
			if chosen := selectSkillByHint(cached.skills, wantSkill); chosen != "" {
				state.chosen = chosen
				state.file = ""
			}
			a.syncCatalogAgent(state, cached.dirs)
			a.NotifyAI()
			return
		}
	}
	if a.LoadCatalog == nil {
		state.loading = false
		a.NotifyAI()
		return
	}
	a.NotifyAI()
	state.cancel = a.LoadCatalog(target, force, func(skills []skillcatalog.Skill, dirs map[string]string, err error) {
		if a.skillCatalog != state {
			return
		}
		state.loading = false
		state.skills, state.dirs = skills, dirs
		if err != nil {
			state.err = err.Error()
			a.NotifyAI()
			return
		}
		if a.skillCatalogCache == nil {
			a.skillCatalogCache = map[string]skillCatalogCached{}
		}
		a.skillCatalogCache[key] = skillCatalogCached{skills: skills, dirs: dirs}
		if chosen := selectSkillByHint(skills, wantSkill); chosen != "" {
			state.chosen = chosen
			state.file = ""
		}
		a.syncCatalogAgent(state, dirs)
		a.NotifyAI()
	})
}

func (a *App) syncCatalogAgent(s *skillCatalogState, dirs map[string]string) {
	if s.agent != "" && dirs[s.agent] != "" {
		return
	}
	if id := a.defaultCatalogAgent(dirs); id != "" {
		s.agent = id
	}
}

// catalogSkillInstalled reports whether sk is already installed in project
// ("" for user scope).
func (a *App) catalogSkillInstalled(sk skillcatalog.Skill, project string) bool {
	for _, have := range a.allSkills() {
		if have.Broken || have.Project != project {
			continue
		}
		if strings.EqualFold(filepath.Base(have.Dir), sk.Dir) || strings.EqualFold(have.Name, sk.Name) {
			return true
		}
	}
	return false
}

// catalogActiveProject validates s.project against currently registered projects
// without mutating s during render.
func (a *App) catalogActiveProject(s *skillCatalogState) string {
	if s.project == "" {
		return ""
	}
	for _, pr := range a.Projects {
		if pr.Dir == s.project {
			return s.project
		}
	}
	return ""
}

func formatInstalls(n int) string {
	switch {
	case n >= 1_000_000:
		return fmt.Sprintf("%.1fM", float64(n)/1e6)
	case n >= 1_000:
		return fmt.Sprintf("%.1fK", float64(n)/1e3)
	default:
		return strconv.Itoa(n)
	}
}

func (a *App) skillCatalogView(p page) {
	querySig := boundSignal(
		func() string {
			a.readAI()
			if a.skillCatalog == nil {
				return ""
			}
			return a.skillCatalog.query
		},
		func(v string) {
			if a.skillCatalog != nil {
				a.skillCatalog.query = v
				a.NotifyAI()
			}
		},
	)
	customURLSig := boundSignal(
		func() string {
			a.readAI()
			if a.skillCatalog == nil {
				return ""
			}
			return a.skillCatalog.customURL
		},
		func(v string) {
			if a.skillCatalog != nil {
				a.skillCatalog.customURL = v
				a.NotifyAI()
			}
		},
	)
	skillsShQuerySig := boundSignal(
		func() string {
			a.readAI()
			if a.skillCatalog == nil {
				return ""
			}
			return a.skillCatalog.skillsShQuery
		},
		func(v string) {
			if a.skillCatalog != nil {
				a.skillCatalog.skillsShQuery = v
				a.NotifyAI()
			}
		},
	)
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
		subtitle := strings.ReplaceAll(locales.SkillCatalogText(), "\n", " ")
		a.headerWith(locales.SkillCatalogTitle(), subtitle, headerExtras{after: func() {
			ui.Dynamic(func() {
				a.readAI()
				s := a.skillCatalog
				if s == nil {
					return
				}
				busy := s.loading
				refreshDisabled := busy
				if s.isSkillsSh() {
					busy = s.skillsShLoading
					refreshDisabled = busy || strings.TrimSpace(s.skillsShQuery) == ""
				}
				headerRefreshButton("catalog-refresh", locales.SkillCatalogRefresh(), busy, refreshDisabled, func() { a.refreshSkillCatalog() })
			})
			ui.PrimaryButton(locales.SkillCatalogInstalled()).Key("catalog-installed").Style(style.Height(controlHeight)).OnClick(func() {
				a.skillCatalogOpen = false
				a.NotifyAI()
			})
		}})
		a.canvasScroll("skill-catalog-scroll", func() {
			ui.Column().Style(style.Gap(16), style.Padding(22, 28, 24, 28)).Children(func() {
				repos := skillcatalog.Repositories()
				ui.Row().Style(style.Gap(10), style.Align(style.Center), style.Wrap(narrowReader())).Children(func() {
					ui.Dynamic(func() {
						a.readAI()
						s := a.skillCatalog
						if s == nil {
							return
						}
						var segs []segment
						for i, r := range repos {
							count := ""
							if i == s.repo && !s.loading && s.err == "" {
								count = strconv.Itoa(len(s.skills))
							}
							segs = append(segs, segment{r.Name, count})
						}
						shCount := ""
						if s.isSkillsSh() && !s.skillsShLoading && s.skillsShErr == "" && s.skillsShLastQuery != "" {
							shCount = strconv.Itoa(len(s.skillsShResults))
						}
						segs = append(segs, segment{"skills.sh", shCount})
						if s.custom != nil {
							count := ""
							if s.repo == customTabIndex() && !s.loading && s.err == "" {
								count = strconv.Itoa(len(s.skills))
							}
							segs = append(segs, segment{s.custom.Slug, count})
						}
						tabSig := ui.NewSignal(s.repo)
						segments("catalog-repository", tabSig, segs).OnChange(func() {
							tab := tabSig.Peek()
							if tab == s.repo {
								return
							}
							if tab == skillsShTabIndex() {
								a.openSkillsShTab()
								return
							}
							if s.custom != nil && tab == customTabIndex() {
								custom := *s.custom
								a.openSkillCatalogRepo(customTabIndex(), &custom, "", false)
								return
							}
							a.openSkillCatalog(tab)
						})
					})
					ui.Show(func() bool {
						a.readAI()
						return a.skillCatalog != nil && !a.skillCatalog.isSkillsSh()
					}, func() {
						ui.Box().Style(style.Grow(1), style.Height(1))
						ui.SearchField(querySig).Placeholder(locales.SearchByName()).Key("catalog-search").Ref(&a.filterField).Style(style.Height(controlHeight), style.Width(272))
					})
				})
				ui.DynamicOn(func() bool {
					a.readAI()
					return a.skillCatalog != nil && a.skillCatalog.isSkillsSh()
				}, func(isSh bool) {
					if isSh {
						a.skillsShView(skillsShQuerySig)
						return
					}
					loadCustom := func() {
						s := a.skillCatalog
						if s == nil {
							return
						}
						repo, wantSkill, err := skillcatalog.ParseSource(s.customURL)
						if err != nil {
							s.urlErr = err.Error()
							a.NotifyAI()
							return
						}
						s.urlErr = ""
						a.openSkillCatalogRepo(customTabIndex(), &repo, wantSkill, false)
					}
					ui.Column().Style(style.Gap(6)).Children(func() {
						ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
							ui.TextInput(customURLSig).
								Placeholder(locales.SkillCatalogRepoPlaceholder()).
								OnSubmit(loadCustom).Key("catalog-url").
								Style(style.Height(controlHeight), style.Grow(1), style.MinWidth(0))

							ui.Button(locales.SkillCatalogLoad()).Key("catalog-load").
								Style(style.Height(controlHeight)).
								Disabled(func() bool {
									a.readAI()
									return a.skillCatalog != nil && a.skillCatalog.loading
								}).
								OnClick(loadCustom)
							ui.Dynamic(func() {
								a.readAI()
								s := a.skillCatalog
								if s == nil {
									return
								}
								customActive := s.custom != nil && s.repo == customTabIndex()
								if customActive && !s.loading && s.err == "" {
									if a.savedSkillRepoIndex(*s.custom) < 0 {
										repoToSave := *s.custom
										ui.Button(locales.SkillCatalogSaveSource()).Key("catalog-save-source").
											Style(style.Height(controlHeight)).OnClick(func() { a.saveSkillRepo(repoToSave) })
									} else {
										ui.Button(locales.SkillCatalogSavedSource()).Key("catalog-saved-source").
											Style(style.Height(controlHeight)).Disabled(true)
									}
								}
							})
						})
						ui.Dynamic(func() {
							a.readAI()
							s := a.skillCatalog
							if s == nil {
								return
							}
							if s.urlErr != "" {
								ui.Text(s.urlErr).Style(style.FontSize(12), style.TextColor(pal.WarningText))
							}
							if len(a.SkillRepos) > 0 {
								customActive := s.custom != nil && s.repo == customTabIndex()
								savedIdx := -1
								if customActive {
									savedIdx = a.savedSkillRepoIndex(*s.custom)
								}
								ui.Row().Style(style.Gap(6), style.Wrap(true), style.Align(style.Center)).Children(func() {
									ui.Text(locales.SkillCatalogSavedLabel()).Style(style.FontSize(11.5), style.TextColor(pal.TextFaint))
									for i, saved := range a.SkillRepos {
										idx := i
										sr := saved
										label := sr.Name
										if label == "" {
											label = sr.URL
										}
										activeSaved := customActive && savedIdx == idx
										bg, fg, border := pal.Subtle, style.Palette.TextMuted, pal.Line
										if activeSaved {
											bg, fg, border = pal.AccentSoft, pal.AccentInk, pal.AccentSoft
										}
										ui.Row().Key("saved-repo:"+strconv.Itoa(idx)+":"+sr.URL).Style(style.Align(style.Center), style.Gap(2), style.Padding(2, 4, 2, 8), style.Radius(7), style.Background(bg), style.BorderWidth(1), style.BorderColor(border)).Children(func() {
											btn := ui.ButtonBase().Key("open-saved-repo:"+strconv.Itoa(idx)).Label(label).
												Style(style.Gap(5), style.Align(style.Center)).OnClick(func() {
												repo, wantSkill, err := skillcatalog.ParseSource(sr.URL)
												if err != nil {
													s.urlErr = err.Error()
													a.NotifyAI()
													return
												}
												s.customURL = sr.URL
												s.urlErr = ""
												a.openSkillCatalogRepo(customTabIndex(), &repo, wantSkill, false)
											})
											btn.Children(func() {
												ui.Icon(Icon("git-branch")).Style(style.Width(12), style.Height(12), style.TextColor(fg))
												ui.Text(label).Style(style.FontSize(11.5), style.TextColor(fg), style.SingleLine(true))
											})
											rm := ui.ButtonBase().Key("remove-saved-repo:"+strconv.Itoa(idx)).
												Style(style.Width(18), style.Height(18), style.Radius(4), style.Align(style.Center), style.Justify(style.Center), style.Hover(style.Background(pal.Muted))).
												Label(locales.SkillCatalogRemoveSource()).Tooltip(locales.SkillCatalogRemoveSource()).
												OnClick(func() { a.removeSkillRepo(idx) })
											rm.Children(func() {
												ui.Icon(Icon("x")).Style(style.Width(11), style.Height(11), style.TextColor(pal.TextFaint))
											})
										})
									}
								})
							}
						})
					})
					ui.Dynamic(func() {
						a.readSnap()
						a.readAI()
						s := a.skillCatalog
						if s == nil {
							return
						}
						if s.loading {
							listFrame(func() { cardNote(locales.Loading()) })
							return
						}
						if s.err != "" {
							listFrame(func() { cardNote(locales.SkillCatalogError()); cardNote(s.err) })
							return
						}
						var shown []skillcatalog.Skill
						q := strings.ToLower(strings.TrimSpace(s.query))
						for _, sk := range s.skills {
							if q == "" || strings.Contains(strings.ToLower(sk.Name+" "+sk.Description), q) {
								shown = append(shown, sk)
							}
						}
						chosen := slices.IndexFunc(shown, func(sk skillcatalog.Skill) bool { return sk.Dir == s.chosen })
						if chosen < 0 && len(shown) > 0 {
							chosen = 0
						}
						active := s.activeRepo()
						scopeProject := a.catalogActiveProject(s)
						ui.Row().Style(style.Gap(18), style.Align(style.Start)).Children(func() {
							ui.Column().Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Gap(14)).Children(func() {
								listFrame(func() {
									groupTitle(active.Slug, active.SourceLabel())
									if len(shown) == 0 {
										cardNote(locales.NothingMatches())
									}
									for i, sk := range shown {
										installed := a.catalogSkillInstalled(sk, scopeProject)
										bgAttr := style.Hover(style.Background(pal.RowHover))
										if i == chosen {
											bgAttr = style.Background(pal.ActiveRow)
										}
										row := ui.ButtonBase().Key("catalog-skill:"+sk.Dir).Label(sk.Name).Style(
											style.Gap(10), style.Padding(9, 14, 9, 12), style.Align(style.Center),
											style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0),
											bgAttr, colorFade,
										)
										row.OnClick(func() {
											s.chosen = sk.Dir
											s.file = ""
											a.NotifyAI()
										}).Children(func() {
											ui.Box().Style(style.Width(27), style.Height(27), style.NoShrink(true), style.Radius(7), style.Align(style.Center), style.Justify(style.Center), style.Background(pal.Subtle)).Children(func() {
												ui.Icon(Icon("book-open")).Style(style.Width(15), style.Height(15), style.TextColor(style.Palette.TextMuted))
											})
											ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
												ui.Text(sk.Name).Style(style.FontSize(13.5), style.SingleLine(true))
												ui.Text(sk.Description).Style(style.FontSize(11.5), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
											})
											if installed {
												aiTag(locales.Installed(), pal.SuccessSoft, pal.SuccessText)
											}
										})
									}
								})
								ui.Row().Style(style.Gap(10), style.Padding(12, 14), style.Radius(12), style.Align(style.Center), style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(pal.Divider)).Children(func() {
									ui.Icon(Icon("sparkles")).Style(style.Width(16), style.Height(16), style.NoShrink(true), style.TextColor(Accent))
									ui.Text(locales.SkillCatalogHint()).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.Grow(1), style.MinWidth(0))
								})
							})
							detailColumn().Children(func() {
								if chosen >= 0 {
									a.catalogSkillDetail(s, active, shown[chosen])
								}
							})
						})
					})
				})
			})
		})
	})
}

func (a *App) skillsShView(querySig *ui.Signal[string]) {
	ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
		ui.TextInput(querySig).
			Placeholder(locales.SkillCatalogSkillsShPlaceholder()).
			OnSubmit(a.runSkillsShSearch).Key("catalog-skillssh-query").
			Style(style.Height(controlHeight), style.Grow(1), style.MinWidth(0))

		ui.PrimaryButton(locales.SkillCatalogSearch()).Key("catalog-skillssh-search").
			Style(style.Height(controlHeight)).
			Disabled(func() bool {
				a.readAI()
				return (a.skillCatalog != nil && a.skillCatalog.skillsShLoading) || strings.TrimSpace(querySig.Get()) == ""
			}).
			OnClick(a.runSkillsShSearch)
	})
	ui.Dynamic(func() {
		a.readAI()
		s := a.skillCatalog
		if s == nil {
			return
		}
		if s.skillsShLoading {
			listFrame(func() { cardNote(locales.Loading()) })
			return
		}
		if s.skillsShErr != "" {
			listFrame(func() { cardNote(locales.SkillCatalogSkillsShError()); cardNote(s.skillsShErr) })
			return
		}
		if s.skillsShLastQuery == "" {
			ui.Row().Style(style.Gap(10), style.Padding(14, 16), style.Radius(12), style.Align(style.Center), style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(pal.Divider)).Children(func() {
				ui.Icon(Icon("sparkles")).Style(style.Width(16), style.Height(16), style.NoShrink(true), style.TextColor(Accent))
				ui.Text(locales.SkillCatalogSkillsShHint()).Style(style.FontSize(12.5), style.TextColor(style.Palette.TextMuted), style.Grow(1), style.MinWidth(0))
			})
			return
		}
		listFrame(func() {
			groupTitle("skills.sh", strconv.Itoa(len(s.skillsShResults)))
			if len(s.skillsShResults) == 0 {
				cardNote(locales.NothingMatches())
				return
			}
			for i, item := range s.skillsShResults {
				res := item
				row := ui.ButtonBase().Key("skillssh-result:"+strconv.Itoa(i)+":"+res.Source+":"+res.TargetSkill()).
					Label(res.Name+" "+res.Source).
					Style(style.Gap(10), style.Padding(10, 14, 10, 12), style.Align(style.Center), style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0), style.Hover(style.Background(pal.RowHover)), colorFade)
				row.OnClick(func() {
					repo := res.Repository()
					a.openSkillCatalogRepo(customTabIndex(), &repo, res.TargetSkill(), false)
				}).Children(func() {
					ui.Box().Style(style.Width(27), style.Height(27), style.NoShrink(true), style.Radius(7), style.Align(style.Center), style.Justify(style.Center), style.Background(pal.Subtle)).Children(func() {
						ui.Icon(Icon("book-open")).Style(style.Width(15), style.Height(15), style.TextColor(style.Palette.TextMuted))
					})
					ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
						ui.Text(res.Name).Style(style.FontSize(13.5), style.SingleLine(true))
						ui.Text(res.Source).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
					})
					if res.Installs > 0 {
						aiTag(locales.SkillCatalogSkillsShInstalls(formatInstalls(res.Installs)), pal.Subtle, style.Palette.TextMuted)
					}
					ui.Icon(Icon("chevron-right")).Style(style.Width(14), style.Height(14), style.NoShrink(true), style.TextColor(pal.TextFaint))
				})
			}
		})
		ui.Row().Style(style.Gap(10), style.Padding(12, 14), style.Radius(12), style.Align(style.Center), style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(pal.Divider)).Children(func() {
			ui.Icon(Icon("sparkles")).Style(style.Width(16), style.Height(16), style.NoShrink(true), style.TextColor(Accent))
			ui.Text(locales.SkillCatalogSkillsShHint()).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.Grow(1), style.MinWidth(0))
		})
	})
}

func (a *App) catalogSkillDetail(s *skillCatalogState, active skillcatalog.Repository, sk skillcatalog.Skill) {
	c := ui.Current()
	project := a.catalogActiveProject(s)
	installed := a.catalogSkillInstalled(sk, project)
	listFrame(func() {
		ui.Column().Style(style.Gap(6), style.Padding(16, 16, 14, 16)).Children(func() {
			ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				ui.Text(sk.Name).Style(style.FontSize(17), style.FontWeight(500), style.Shrink(1), style.MinWidth(0), style.SingleLine(true))
				aiTag(active.Name, pal.AccentSoft, pal.AccentInk)
				if installed {
					aiTag(locales.Installed(), pal.SuccessSoft, pal.SuccessText)
				}
			})
			ui.Text(sk.Description).Style(style.FontSize(12.5), style.TextColor(style.Palette.TextMuted), style.MaxLines(4))
			copyURL := sk.URL()
			if copyURL == "" {
				copyURL = active.CanonicalURL()
			}
			pathChip(sk.Repository+" · "+sk.Dir, copyURL)
		})
		detailSection(locales.SkillCatalogFor())
		// Optional scope selector when the user has registered projects.
		var scopes, scopeLabels []string
		scopeLabel := locales.SkillCatalogScopeUser()
		if len(a.Projects) > 0 {
			scopes = make([]string, 0, len(a.Projects)+1)
			scopeLabels = make([]string, 0, len(a.Projects)+1)
			scopes = append(scopes, "")
			scopeLabels = append(scopeLabels, locales.SkillCatalogScopeUser())
			dirs := make([]string, len(a.Projects))
			for i, pr := range a.Projects {
				dirs[i] = pr.Dir
			}
			names := projectDisplayNames(dirs, a.Home)
			for i, dir := range dirs {
				scopes = append(scopes, dir)
				scopeLabels = append(scopeLabels, names[i])
			}
			if si := slices.Index(scopes, project); si >= 0 {
				scopeLabel = scopeLabels[si]
			}
		}

		dirs := s.dirs
		if project != "" {
			dirs = ai.ProjectSkillDirectories(project)
		}
		var ids []string
		for id := range dirs {
			ids = append(ids, id)
		}
		slices.SortFunc(ids, func(x, y string) int { return strings.Compare(agentTitle(x), agentTitle(y)) })
		value := slices.Index(ids, s.agent)
		if value < 0 && len(ids) > 0 {
			if def := a.defaultCatalogAgent(dirs); def != "" {
				value = slices.Index(ids, def)
			}
			if value < 0 {
				value = 0
			}
		}
		agent := ""
		if value >= 0 {
			agent = ids[value]
		}
		var allAgents []string
		for _, id := range a.foundIDs() {
			if dirs[id] != "" {
				allAgents = append(allAgents, id)
			}
		}
		ui.Column().Style(style.Gap(6), style.Padding(6, 16, 8, 16)).Children(func() {
			if len(ids) == 0 {
				cardNote(locales.SkillCatalogNoAgent())
				return
			}
			labels := make([]string, len(ids))
			for i, id := range ids {
				labels[i] = agentTitle(id)
			}
			agentSig := ui.NewSignal(agentTitle(agent))
			if len(scopes) > 0 {
				scopeSig := ui.NewSignal(scopeLabel)
				ui.Row().Style(style.Gap(8)).Children(func() {
					ui.Column().Style(style.Gap(3), style.Grow(1), style.Basis(0), style.MinWidth(0)).Children(func() {
						ui.Text(locales.SkillCatalogAgent()).Style(style.FontSize(11), style.TextColor(pal.TextFaint), style.SingleLine(true))
						styledSelect(agentSig, labels).Label(locales.SkillCatalogFor()).Style(style.Width(style.Fill)).OnChange(func() {
							if i := slices.Index(labels, agentSig.Peek()); i >= 0 {
								s.agent = ids[i]
								a.NotifyAI()
							}
						})
					})
					ui.Column().Style(style.Gap(3), style.Grow(1), style.Basis(0), style.MinWidth(0)).Children(func() {
						ui.Text(locales.SkillCatalogTarget()).Style(style.FontSize(11), style.TextColor(pal.TextFaint), style.SingleLine(true))
						styledSelect(scopeSig, scopeLabels).Label(locales.SkillCatalogScope()).Style(style.Width(style.Fill)).OnChange(func() {
							if i := slices.Index(scopeLabels, scopeSig.Peek()); i >= 0 {
								s.project = scopes[i]
								a.NotifyAI()
							}
						})
					})
				})
			} else {
				styledSelect(agentSig, labels).Label(locales.SkillCatalogFor()).Style(style.Width(style.Fill)).OnChange(func() {
					if i := slices.Index(labels, agentSig.Peek()); i >= 0 {
						s.agent = ids[i]
						a.NotifyAI()
					}
				})
			}
			a.catalogDestinationNote(agent, project, dirs[agent], sk.Dir)
		})
		detailSection(locales.FilesSection())
		a.containScroll("catalog-files:"+sk.Dir, ui.ScrollView().Key("catalog-files:"+sk.Dir)).Style(style.MaxHeight(84)).Children(func() {
			ui.Column().Children(func() {
				for _, f := range sk.Files {
					filePath := f.Path
					ui.ButtonBase().Key("catalog-file:"+filePath).Label(filePath).Style(style.Gap(8), style.Padding(4, 16)).OnClick(func() {
						s.file = filePath
						a.NotifyAI()
					}).Children(func() {
						ui.Icon(Icon("file-text")).Style(style.Width(14), style.Height(14), style.TextColor(style.Palette.TextMuted))
						clipped(filePath).Style(style.Font(FontMono), style.FontSize(11.5), style.Grow(1))
					})
				}
			})
		})
		ui.Column().Style(style.Padding(6, 16, 12, 16)).Children(func() {
			a.containScroll("catalog-preview:"+sk.Dir, ui.ScrollView().Key("catalog-preview:"+sk.Dir)).Style(style.Height(160), style.Radius(8), style.Background(pal.Subtle), style.BorderWidth(1), style.BorderColor(pal.Line)).Children(func() {
				// Plain text keeps repository instructions readable without fetching images.
				ui.Text(catalogFileText(sk, s.file)).Style(style.Font(FontMono), style.FontSize(11.5), style.TextColor(pal.MonoText), style.Padding(10, 12))
			})
		})
		ui.Row().Style(style.Gap(8), style.Wrap(true), style.Padding(12, 16, 14, 16), style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0)).Children(func() {
			ui.PrimaryButton(locales.SkillCatalogPlan()).Key("catalog-plan").Style(style.Height(controlHeight)).Disabled(agent == "" || a.BuildPlan == nil).OnClick(func() {
				a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
					return ops.SkillInstallPlanFor(sk, agent, project, env, agentTitle)
				}, a.proposeOrSay)
			})
			if len(allAgents) > 1 && a.BuildPlan != nil {
				targets := slices.Clone(allAgents)
				ui.Button(locales.SkillConnectAll()).Key("catalog-plan-all").Style(style.Height(controlHeight)).OnClick(func() {
					a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
						return ops.SkillInstallAllPlanFor(sk, targets, project, env, agentTitle)
					}, a.proposeOrSay)
				})
			}
			if openURL := sk.URL(); openURL != "" {
				openLabel := locales.SkillCatalogGitHub()
				if active.Provider != "" && active.Provider != "github" {
					openLabel = locales.SkillCatalogOpenRepo()
				}
				ui.Button(openLabel).Key("catalog-github").Style(style.Height(controlHeight)).OnClick(func() { c.OpenURL(openURL) })
			}
		})
	})
}

func (a *App) savedSkillRepoIndex(repo skillcatalog.Repository) int {
	wantKey := repo.Key()
	wantURL := repo.CanonicalURL()
	for i, saved := range a.SkillRepos {
		if saved.URL == wantURL {
			return i
		}
		if parsed, _, err := skillcatalog.ParseSource(saved.URL); err == nil && parsed.Key() == wantKey {
			return i
		}
	}
	return -1
}

func (a *App) saveSkillRepo(repo skillcatalog.Repository) {
	if a.savedSkillRepoIndex(repo) >= 0 {
		return
	}
	name := repo.Slug
	if repo.Host != "" && repo.Host != "github.com" {
		name = repo.Host + "/" + repo.Slug
	}
	a.SkillRepos = append(a.SkillRepos, store.SkillRepo{
		Name: name,
		URL:  repo.CanonicalURL(),
	})
	if a.OnSettings != nil {
		a.OnSettings()
	}
	a.NotifyAI()
}

func (a *App) removeSkillRepo(idx int) {
	if idx < 0 || idx >= len(a.SkillRepos) {
		return
	}
	a.SkillRepos = slices.Delete(slices.Clone(a.SkillRepos), idx, idx+1)
	if a.OnSettings != nil {
		a.OnSettings()
	}
	a.NotifyAI()
}

func (a *App) catalogDestinationNote(agent, project, agentDir, skillDir string) {
	agentPath := filepath.Join(agentDir, skillDir)
	destPath := agentPath
	switch {
	case project != "":
		destPath = filepath.Join(project, ".agents", "skills", skillDir)
	case a.Home != "":
		destPath = filepath.Join(a.Home, ".agents", "skills", skillDir)
	}
	ui.Column().Style(style.Gap(3), style.Padding(8, 10), style.Radius(8), style.Background(pal.Subtle), style.BorderWidth(1), style.BorderColor(pal.Line)).Children(func() {
		ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
			ui.Text(locales.SkillCatalogStoredIn()).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
			clipped(tilde(destPath, a.Home)).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.MonoText), style.Grow(1), style.MinWidth(0))
		})
		if agentPath != destPath {
			ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
				ui.Text(locales.SkillCatalogSymlinkLabel(agentTitle(agent))).Style(style.FontSize(11), style.TextColor(pal.TextFaint), style.NoShrink(true))
				clipped(tilde(agentPath, a.Home)).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint), style.Grow(1), style.MinWidth(0))
			})
		} else {
			ui.Text(locales.SkillCatalogSharedDirect(agentTitle(agent))).Style(style.FontSize(11), style.TextColor(pal.TextFaint), style.SingleLine(true))
		}
	})
}

// catalogFileText previews text files locally; binary files remain downloadable
// as part of the plan but are not passed to the text renderer.
func catalogFileText(sk skillcatalog.Skill, name string) string {
	if name == "" {
		name = "SKILL.md"
	}
	for _, f := range sk.Files {
		if f.Path == name {
			if !utf8.Valid(f.Data) || bytes.IndexByte(f.Data, 0) >= 0 {
				return locales.SkillCatalogBinary()
			}
			const limit = 64 * 1024
			if len(f.Data) > limit {
				text := string(f.Data[:limit])
				for !utf8.ValidString(text) {
					text = text[:len(text)-1]
				}
				return text + "\n" + locales.SkillCatalogTruncated()
			}
			return string(f.Data)
		}
	}
	return sk.Text()
}
