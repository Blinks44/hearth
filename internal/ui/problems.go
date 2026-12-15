package ui

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/issues"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/locales"
)

// problemsPage is the Issues page's path.
const problemsPage = "/issues"

// The areas of the Issues page's tabs, after All.
const (
	areaTools = iota + 1
	areaPath
	areaAI
	areaProjects
)

// issueArea is the tab an issue shows under: a skill's or server's in AI,
// a project's in Projects, the PATH's in PATH, the rest in Tools.
func issueArea(is issues.Issue) int {
	switch page := issuePage(is); {
	case page == instructionsPage || page == skillsPage || page == mcpPage || strings.HasPrefix(page, agentPage+"?"):
		return areaAI
	case page == pathPage:
		return areaPath
	case page == projectsPage.path || strings.HasPrefix(page, projectPage+"?"):
		return areaProjects
	}
	return areaTools
}

func (a *App) problemMatchesFilters(it attentionItem, filter string) bool {
	if a.problemsTab != 0 && it.area != a.problemsTab {
		return false
	}
	switch a.problemsSeverity {
	case 1:
		if !isActionableIssue(it) {
			return false
		}
	case 2:
		if isActionableIssue(it) {
			return false
		}
	}
	return strings.Contains(strings.ToLower(it.title+" "+it.explain), filter)
}

func (a *App) runBulkFix(fixable []attentionItem) {
	if len(fixable) == 0 {
		return
	}
	pending := len(fixable)
	var plans []ops.Plan
	var firstErr error
	for _, it := range fixable {
		build := it.fixPlan
		build(func(p ops.Plan, err error) {
			pending--
			if err != nil {
				if firstErr == nil {
					firstErr = err
				}
			} else if len(p.Steps) > 0 {
				plans = append(plans, p)
			}
			if pending > 0 {
				return
			}
			if combined, ok := ops.BulkFixPlan(plans); ok {
				a.Propose(combined)
				return
			}
			if firstErr != nil {
				a.planErr = firstErr.Error()
				a.Notify()
			}
		})
	}
}

// problemsView is every issue of the last scan: warnings, then what is
// only worth knowing, each with its whole explanation, a fix when an
// operation makes one, and the page it lives on.
func (a *App) problemsView(p page) {
	tabSig := boundSignal(func() int {
		a.readGeneral()
		return a.problemsTab
	}, func(v int) {
		a.problemsTab = v
		a.Notify()
	})
	filterSig := boundSignal(func() string {
		a.readGeneral()
		return a.problemsFilter
	}, func(v string) {
		a.problemsFilter = v
		a.Notify()
	})
	sevLabels := func() []string {
		a.readGeneral()
		return []string{
			locales.ProblemsSeverityAll(),
			locales.ProblemsSeverityImportant(),
			locales.ProblemsSeverityInfo(),
		}
	}
	sevSig := boundSignal(func() string {
		labels := sevLabels()
		idx := a.problemsSeverity
		if idx < 0 || idx >= len(labels) {
			idx = 0
		}
		return labels[idx]
	}, func(v string) {
		labels := sevLabels()
		if idx := slices.Index(labels, v); idx >= 0 {
			a.problemsSeverity = idx
			a.Notify()
		}
	})
	isNarrow := narrowReader()

	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		a.headerWith(p.title(), p.subtitle(), headerExtras{
			after: func() {
				ui.Dynamic(func() {
					a.readSnap()
					a.readGeneral()
					a.readOps()
					if a.firstScan() {
						return
					}
					items, _ := a.visibleIssues(a.issues())
					filter := strings.ToLower(a.problemsFilter)
					var fixable []attentionItem
					totalFiltered := 0
					for _, it := range items {
						if !a.problemMatchesFilters(it, filter) {
							continue
						}
						totalFiltered++
						if it.fixPlan != nil {
							fixable = append(fixable, it)
						}
					}
					if len(fixable) < 2 {
						return
					}
					batch := fixable
					label := locales.ProblemsBulkFix(len(batch))
					if len(batch) < totalFiltered {
						label = locales.ProblemsBulkFixOf(len(batch), totalFiltered)
					}
					ui.PrimaryButton(label).Key("problems-bulk-fix").
						Style(s.Height(controlHeight)).
						Disabled(a.op.running()).
						OnClick(func() { a.runBulkFix(batch) })
				})
			},
		})
		ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Gap(14), s.Padding(20, 28, 24, 28)).Children(func() {
			ui.Row().Style(s.Gap(10), s.Align(s.Center), s.NoShrink(true), s.Wrap(isNarrow)).Children(func() {
				ui.Dynamic(func() {
					a.readSnap()
					a.readGeneral()
					items, _ := a.visibleIssues(a.issues())
					count := func(area int) string {
						n := 0
						for _, it := range items {
							if it.area == area {
								n++
							}
						}
						return strconv.Itoa(n)
					}
					segments("problems-tabs", tabSig, []segment{
						{locales.TabAll(), strconv.Itoa(len(items))},
						{locales.SectionTools(), count(areaTools)},
						{"PATH", count(areaPath)},
						{locales.SectionAI(), count(areaAI)},
						{locales.ProjectsTitle(), count(areaProjects)},
					})
				})
				styledSelect(sevSig, sevLabels).Style(s.Height(controlHeight), s.Width(172))
				ui.Box().Style(s.Grow(1), s.Height(1))
				ui.SearchField(filterSig).Placeholder(locales.CleanupFilter()).Key("problems-filter").Ref(&a.filterField).Style(s.Height(controlHeight), s.Width(200))
			})

			ui.DynamicOn(func() int {
				a.readSnap()
				a.readGeneral()
				if a.firstScan() {
					return 0
				}
				items, _ := a.visibleIssues(a.issues())
				if len(items) == 0 {
					return 1
				}
				return 2
			}, func(mode int) {
				switch mode {
				case 0:
					toolNote(locales.IssuesAfterScanText())
				case 1:
					toolNote(locales.NoIssues() + ". " + locales.NoIssuesText())
					ui.Show(func() bool {
						a.readSnap()
						a.readGeneral()
						_, hidden := a.visibleIssues(a.issues())
						return len(hidden) > 0
					}, func() {
						a.canvasScroll("problems-hidden-scroll", func() {
							ui.Column().Style(s.Padding(8, 0, 0, 0)).Children(func() {
								ui.Dynamic(func() {
									a.readSnap()
									a.readGeneral()
									_, hidden := a.visibleIssues(a.issues())
									if len(hidden) > 0 {
										a.hiddenProblemsSection(hidden)
									}
								})
							})
						})
					})
				case 2:
					a.canvasScroll("problems-list-scroll", func() {
						ui.Column().Style(s.Gap(12)).Children(func() {
							ui.Dynamic(func() {
								a.readSnap()
								a.readGeneral()
								items, hidden := a.visibleIssues(a.issues())
								filter := strings.ToLower(a.problemsFilter)
								shown := 0
								for _, actionable := range []bool{true, false} {
									var rows []attentionItem
									for _, it := range items {
										if isActionableIssue(it) == actionable && a.problemMatchesFilters(it, filter) {
											rows = append(rows, it)
										}
									}
									if len(rows) == 0 {
										continue
									}
									title := locales.ProblemsGroupImportant()
									key := "problems-important"
									if !actionable {
										title = locales.ProblemsGroupInfo()
										key = "problems-info"
									}
									grpRows := rows
									titledGroupIsland(key, nil, title, func() {
										ui.Text(strconv.Itoa(len(grpRows))).Style(s.Font(FontMono), s.FontSize(11), s.TextColor(pal.TextFaint), s.SingleLine(true))
									}, func() {
										for _, it := range grpRows {
											shown++
											a.problemRow(it)
										}
									})
								}
								if shown == 0 {
									groupIsland("problems-none", func() {
										cardNote(locales.ProblemsNone())
									})
								}
								if len(hidden) > 0 && a.problemsShowHidden {
									titledGroupIsland("problems-hidden", nil, locales.ProblemsGroupHidden(), func() {
										ui.Text(strconv.Itoa(len(hidden))).Style(s.Font(FontMono), s.FontSize(11), s.TextColor(pal.TextFaint), s.SingleLine(true))
									}, func() {
										for _, it := range hidden {
											a.hiddenProblemRow(it)
										}
									})
								}
							})
						})
					})
					ui.Show(func() bool {
						a.readSnap()
						a.readGeneral()
						_, hidden := a.visibleIssues(a.issues())
						return len(hidden) > 0
					}, func() {
						ui.Box().Style(s.NoShrink(true)).Children(func() {
							groupIsland("problems-hidden-bar", func() {
								ui.Row().Style(s.Gap(8), s.Padding(8, 16), s.Align(s.Center)).Children(func() {
									ui.Text(func() string {
										a.readSnap()
										a.readGeneral()
										_, hidden := a.visibleIssues(a.issues())
										return locales.ProblemsHidden(len(hidden))
									}).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
									ui.Button(func() string {
										a.readGeneral()
										if a.problemsShowHidden {
											return locales.ProblemsHideHidden()
										}
										return locales.ProblemsShowHidden()
									}).Key("problems-toggle-hidden").Style(s.Height(rowControlHeight)).OnClick(func() {
										a.problemsShowHidden = !a.problemsShowHidden
										a.Notify()
									})
									ui.Button(locales.ProblemsRestoreAll()).Key("problems-unhide").Style(s.Height(rowControlHeight)).OnClick(func() {
										a.problemsShowHidden = false
										a.setHidden(nil)
									})
								})
							})
						})
					})
				}
			})
		})
	})
}

// setHidden keeps keys as the hidden issues.
func (a *App) setHidden(keys []string) {
	a.Hidden = keys
	if a.OnSettings != nil {
		a.OnSettings()
	}
	a.Notify()
}

func (a *App) hideIssue(key string) {
	if slices.Contains(a.Hidden, key) {
		return
	}
	a.setHidden(append(slices.Clone(a.Hidden), key))
}

func (a *App) unhideIssue(key string) {
	next := slices.DeleteFunc(slices.Clone(a.Hidden), func(k string) bool { return k == key })
	if len(next) == 0 {
		next = nil
		a.problemsShowHidden = false
	}
	a.setHidden(next)
}

func (a *App) hiddenProblemsSection(hidden []attentionItem) {
	ui.Column().Style(s.Gap(10)).Children(func() {
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Text(locales.ProblemsHidden(len(hidden))).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			toggleLabel := locales.ProblemsShowHidden()
			if a.problemsShowHidden {
				toggleLabel = locales.ProblemsHideHidden()
			}
			ui.Button(toggleLabel).Key("problems-toggle-hidden").Style(s.Height(controlHeight)).OnClick(func() {
				a.problemsShowHidden = !a.problemsShowHidden
				a.Notify()
			})
			ui.Button(locales.ProblemsRestoreAll()).Key("problems-unhide").Style(s.Height(controlHeight)).OnClick(func() {
				a.problemsShowHidden = false
				a.setHidden(nil)
			})
		})
		if !a.problemsShowHidden {
			return
		}
		titledGroupIsland("problems-hidden-empty", nil, locales.ProblemsGroupHidden(), func() {
			ui.Text(strconv.Itoa(len(hidden))).Style(s.Font(FontMono), s.FontSize(11), s.TextColor(pal.TextFaint), s.SingleLine(true))
		}, func() {
			for _, it := range hidden {
				a.hiddenProblemRow(it)
			}
		})
	})
}

func (a *App) hiddenProblemRow(it attentionItem) {
	isNarrow := narrowReader()
	icon := "triangle-alert"
	if it.severity == issues.Info {
		icon = "info"
	}
	restoreKey := cmp.Or(it.hiddenKey, it.key)
	actions := func() {
		ui.Row().Style(s.Gap(2), s.Align(s.Center), s.NoShrink(true)).Children(func() {
			iconButton("eye", locales.ProblemsRestore()).OnClick(func() { a.unhideIssue(restoreKey) })
			iconButton("arrow-up-right", locales.IssueOpen()).OnClick(func() { a.Go(it.page) })
		})
	}
	ui.Row().Key("hidden-problem:"+it.key).Style(
		s.Gap(10), s.Padding(13, 14),
		s.Align(func() s.Alignment {
			if isNarrow() {
				return s.Start
			}
			return s.Center
		}),
		s.BorderColor(pal.Line), s.BorderWidth(0, 0, 1, 0),
	).Children(func() {
		ui.Box().Style(s.Width(28), s.Height(28), s.NoShrink(true), s.Radius(8), s.Align(s.Center), s.Justify(s.Center), s.Background(pal.Muted)).Children(func() {
			ui.Icon(Icon(icon)).Style(s.Width(16), s.Height(16), s.TextColor(s.Palette.TextMuted))
		})
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
			ui.Text(it.title).Style(s.FontSize(13.5), s.FontWeight(500), s.TextColor(s.Palette.TextMuted))
			ui.Text(it.explain).Style(s.FontSize(11.5), s.TextColor(pal.TextFaint))
			ui.Show(isNarrow, func() {
				ui.Box().Style(s.Height(5))
				actions()
			})
		})
		ui.Show(func() bool { return !isNarrow() }, actions)
	})
}

// problemRow is an issue in the table: its level, what it is and the whole
// of why it matters, and on the right its fix and the page it lives on.
func (a *App) problemRow(it attentionItem) {
	isNarrow := narrowReader()
	icon, bg, color := "triangle-alert", pal.WarningSoft, s.Palette.Warning
	if it.severity == issues.Info {
		icon, bg, color = "info", pal.Muted, s.Palette.TextMuted
	}
	actions := func() {
		ui.Row().Style(s.Gap(6), s.Align(s.Center), s.NoShrink(true), s.Wrap(true)).Children(func() {
			if it.fix != nil {
				fixLabel := cmp.Or(it.fixLabel, locales.IssueFix())
				ui.Button("").Key("fix").Style(
					s.Height(rowControlHeight), s.Padding(0, 10),
					s.Background(colorDarkActionBg), s.BorderColor(colorDarkActionBg),
					s.Hover(s.Background(colorDarkActionHov), s.BorderColor(colorDarkActionHov)),
					colorFade,
				).Label(fixLabel).OnClick(it.fix).Children(func() {
					ui.Text(fixLabel).Style(s.FontSize(12), s.TextColor(colorDarkActionText), s.SingleLine(true))
				})
				rowActionDivider()
			}
			ui.Row().Style(s.Gap(2), s.Align(s.Center), s.NoShrink(true)).Children(func() {
				iconButtonTip("eye-off", locales.ProblemHide(), locales.ProblemHideHint()).
					OnClick(func() { a.hideIssue(it.key) })
				iconButton("arrow-up-right", locales.IssueOpen()).
					OnClick(func() { a.Go(it.page) })
			})
		})
	}
	ui.Row().Key("problem:"+it.key).Style(
		s.Gap(10), s.Padding(13, 14),
		s.Align(func() s.Alignment {
			if isNarrow() {
				return s.Start
			}
			return s.Center
		}),
		s.BorderColor(pal.Line), s.BorderWidth(0, 0, 1, 0),
	).Children(func() {
		ui.Box().Style(s.Width(28), s.Height(28), s.NoShrink(true), s.Radius(8), s.Align(s.Center), s.Justify(s.Center), s.Background(bg)).Children(func() {
			ui.Icon(Icon(icon)).Style(s.Width(16), s.Height(16), s.TextColor(color))
		})
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
			ui.Text(it.title).Style(s.FontSize(13.5), s.FontWeight(500))
			ui.Text(it.explain).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
			ui.Show(isNarrow, func() {
				ui.Box().Style(s.Height(5))
				actions()
			})
		})
		ui.Show(func() bool { return !isNarrow() }, actions)
	})
}
