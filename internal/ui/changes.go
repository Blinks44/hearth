package ui

import (
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/cleanup"
	"github.com/Blinks44/hearth/internal/history"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/locales"
)

// changesPage is "What changed": the history of the checks. It is under
// the overview, which the sidebar keeps chosen.
var changesPage = page{"/overview/changes", "lucide/history", locales.ChangesTitle, locales.ChangesSubtitle}

// shownChanges are an entry's changes as the page lists them: the
// terminal's new version goes with its copy's update when they tell the
// same.
func shownChanges(e history.Entry) []history.Change {
	return slices.DeleteFunc(slices.Clone(e.Changes), func(ch history.Change) bool {
		return ch.Area == history.Terminal && slices.ContainsFunc(e.Changes, func(o history.Change) bool {
			return o.Area == history.Copy && o.Kind == history.Updated && o.Name == ch.Name && o.From == ch.From && o.To == ch.To
		})
	})
}

func (a *App) changesView(p page) {
	tabSig := boundSignal(func() int {
		a.readGeneral()
		return a.changesTab
	}, func(v int) {
		a.changesTab = v
		a.Notify()
	})
	filterSig := boundSignal(func() string {
		a.readGeneral()
		return a.changesFilter
	}, func(v string) {
		a.changesFilter = v
		a.Notify()
	})
	isNarrow := narrowReader()
	kinds := []history.Kind{history.Added, history.Updated, history.Removed}

	renderRows := func() {
		a.readSnap()
		a.readGeneral()
		if len(a.History) == 0 {
			toolNote(locales.ChangesEmpty())
			return
		}
		filter := strings.ToLower(a.changesFilter)
		shown := 0
		for i, e := range a.History {
			var rows []history.Change
			for _, ch := range shownChanges(e) {
				title, caption := a.changeText(ch)
				if (a.changesTab == 0 || kinds[a.changesTab-1] == ch.Kind) && strings.Contains(strings.ToLower(title+" "+caption), filter) {
					rows = append(rows, ch)
				}
			}
			if len(rows) == 0 {
				continue
			}
			idx, entry, entryRows := i, e, rows
			titledGroupIsland("entry"+strconv.Itoa(idx), nil, checkDate(entry.Taken), func() {
				ui.Text(locales.ChangesCount(len(entryRows))).Style(s.Font(FontMono), s.FontSize(11), s.TextColor(pal.TextFaint), s.SingleLine(true))
			}, func() {
				for j, ch := range entryRows {
					shown++
					a.changeRow("change:"+strconv.Itoa(idx)+":"+strconv.Itoa(j), ch)
				}
			})
		}
		if shown == 0 {
			groupIsland("changes-none", func() {
				cardNote(locales.ChangesNone())
			})
		}
	}

	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		a.headerWith(p.title(), p.subtitle(), headerExtras{
			rootIcon:    "lucide/layout-dashboard",
			rootLabel:   locales.OverviewTitle(),
			rootTooltip: locales.BackToOverview(),
			rootClick:   func() { a.Go("/") },
			help: func() {
				helpSection(locales.ChangesKept(), "", true, func() {
					helpRow(locales.ChangesKeptWhat(), locales.ChangesKeptWhatCaption(), true)
					helpRow(locales.ChangesKeptNoFiles(), locales.ChangesKeptNoFilesCaption(), false)
					helpRow(locales.ChangesKeptLast(history.Limit), locales.ChangesKeptLastCaption(), false)
				})
			},
		})
		ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Gap(14), s.Padding(20, 28, 24, 28)).Children(func() {
			ui.Row().Style(s.Gap(10), s.Align(s.Center), s.NoShrink(true), s.Wrap(isNarrow)).Children(func() {
				ui.Dynamic(func() {
					a.readSnap()
					a.readGeneral()
					count := map[history.Kind]int{}
					for _, e := range a.History {
						for _, ch := range shownChanges(e) {
							count[ch.Kind]++
						}
					}
					total := count[history.Added] + count[history.Updated] + count[history.Removed]
					segments("changes-tabs", tabSig, []segment{
						{locales.TabAll(), strconv.Itoa(total)},
						{locales.ChangesAdded(), strconv.Itoa(count[history.Added])},
						{locales.ChangesUpdated(), strconv.Itoa(count[history.Updated])},
						{locales.ChangesRemoved(), strconv.Itoa(count[history.Removed])},
					})
				})
				ui.Box().Style(s.Grow(1), s.Height(1))
				ui.SearchField(filterSig).Placeholder(locales.CleanupFilter()).Key("changes-filter").Ref(&a.filterField).Style(s.Height(controlHeight), s.Width(200))
			})
			ui.Show(isNarrow, func() {
				a.canvasScroll("changes-narrow-scroll", func() {
					ui.Column().Style(s.Gap(12)).Children(func() {
						ui.Dynamic(func() {
							renderRows()
							a.triesCard()
						})
					})
				})
			}, func() {
				ui.Row().Style(s.Grow(1), s.MinHeight(0), s.Gap(18), s.Align(s.Stretch)).Children(func() {
					a.canvasScroll("changes-list-scroll", func() {
						ui.Column().Style(s.Gap(12)).Children(func() {
							ui.Dynamic(renderRows)
						})
					})
					ui.ScrollView().Key("changes-side-scroll").Style(s.Width(320), s.NoShrink(true), s.MinHeight(0)).Children(func() {
						ui.Column().Style(s.Gap(12)).Children(func() {
							ui.Dynamic(func() {
								a.readSnap()
								a.readGeneral()
								a.triesCard()
							})
						})
					})
				})
			})
		})
	})
}

// changeRow is a change in the table: a dot of its kind, what changed, and
// the space or a mark. Clicking opens the page the change belongs to.
func (a *App) changeRow(key string, ch history.Change) {
	dot, mark := s.Palette.Success, "+"
	switch ch.Kind {
	case history.Updated:
		dot, mark = pal.Info, "↑"
	case history.Removed:
		dot, mark = s.Palette.Danger, "−"
	}
	if ch.Area == history.Copy {
		var counted *inventory.Usage
		if a.Sizes != nil {
			if u, ok := a.Sizes.Paths[ch.Root]; ok {
				counted = &u
			}
		}
		switch {
		case ch.Kind == history.Added && counted != nil:
			mark = "+ " + formatBytes(counted.Bytes)
		case ch.Kind == history.Removed && ch.Bytes > 0:
			mark = "− " + formatBytes(ch.Bytes)
		}
	}
	title, caption := a.changeText(ch)
	open := a.changeAction(ch)
	content := func(interactive bool) {
		ui.Box().Style(s.Width(8), s.Height(8), s.Radius(4), s.NoShrink(true), s.Background(dot))
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			clipped(title).Style(s.FontSize(13))
			clipped(caption).Style(s.FontSize(10.5), s.TextColor(pal.TextFaint))
		})
		ui.Text(mark).Style(s.Font(FontMono), s.FontSize(12), s.NoShrink(true), s.SingleLine(true))
		if interactive {
			ui.Icon(Icon("chevron-right")).Style(
				s.Width(13), s.Height(13), s.NoShrink(true),
				s.TextColor(pal.TextFaint),
				s.GroupHover(s.TextColor(Accent)),
				colorFade,
			)
		}
	}
	if open == nil {
		ui.Row().Key(key).Style(s.Gap(12), s.Padding(6, 16), s.MinHeight(44), s.Align(s.Center), s.BorderColor(pal.Line), s.BorderWidth(0, 0, 1, 0)).Children(func() {
			content(false)
		})
		return
	}
	ui.ButtonBase().Key(key).Group().Style(
		s.Gap(12), s.Padding(6, 16), s.MinHeight(44), s.Align(s.Center),
		s.BorderColor(pal.Line), s.BorderWidth(0, 0, 1, 0),
		s.Hover(s.Background(pal.RowHover)),
		colorFade,
	).Label(title).OnClick(open).Children(func() { content(true) })
}

// changeAction returns the navigation handler for a history change row, or nil
// when there is no matching destination page.
func (a *App) changeAction(ch history.Change) func() {
	switch ch.Area {
	case history.Copy, history.Terminal:
		if _, path := a.toolCardTarget(ch.Name); path != "" {
			return func() { a.Go(path) }
		}
	case history.Packages:
		return func() {
			filter := ""
			if len(ch.Names) == 1 {
				filter = ch.Names[0]
			}
			for _, m := range a.packageManagers() {
				if m.ID == ch.Name || m.Name == ch.Manager {
					a.openPackageSearch(m.Path, filter)
					return
				}
			}
			a.packageTab = 0
			a.packageFilter = filter
			a.Notify()
			a.Go(packagesPage)
		}
	case history.PathEntry:
		return func() {
			a.pathTab = 0
			a.pathFilter = ch.Path
			a.Notify()
			a.Go(pathPage)
		}
	case history.Agent:
		if ch.Name != "" {
			return func() { a.Go(agentPath(ch.Name)) }
		}
		return func() { a.Go("/ai/agents") }
	case history.Skill:
		return func() {
			a.skillAgent, a.skillQuery, a.skillScope = "", "", 0
			if i := slices.IndexFunc(a.allSkills(), func(sk inventory.Skill) bool { return sk.Name == ch.Name && len(sk.Paths) > 0 }); i >= 0 {
				sk := a.allSkills()[i]
				a.skillChosen = skillKey(sk)
				a.loadSkill(sk)
			} else {
				a.skillQuery = ch.Name
			}
			a.NotifyAI()
			a.Go(skillsPage)
		}
	case history.MCP:
		return func() {
			a.mcpAgent, a.mcpQuery, a.mcpScope = "", "", 0
			items := a.mcpItems()
			if i := slices.IndexFunc(items, func(m mcpItem) bool { return m.name == ch.Name }); i >= 0 {
				a.mcpChosen = items[i].key()
			} else {
				a.mcpQuery = ch.Name
			}
			a.NotifyAI()
			a.Go(mcpPage)
		}
	}
	return nil
}

// changeText says what changed and where, in plain words.
func (a *App) changeText(ch history.Change) (title, caption string) {
	switch ch.Area {
	case history.Copy:
		source := ch.Manager
		if source == "" {
			source = locales.SourceInstaller()
		}
		folder := tilde(ch.Root, a.Home)
		if ch.Root == "" {
			folder = tilde(filepath.Dir(ch.Path), a.Home)
		}
		switch ch.Kind {
		case history.Added:
			return strings.TrimSpace(toolName(ch.Name)+" "+ch.To) + " · " + source, locales.ChangeCopyAdded(folder)
		case history.Updated:
			return toolName(ch.Name) + " " + ch.From + " → " + ch.To + " · " + source, locales.ChangeCopyUpdated(folder)
		}
		return strings.TrimSpace(toolName(ch.Name)+" "+ch.From) + " · " + source, locales.ChangeCopyRemoved()
	case history.Terminal:
		return toolName(ch.Name) + " " + ch.From + " → " + ch.To, locales.ChangeTerminal()
	case history.Packages:
		names := ch.Names
		if len(names) > 4 {
			names = append(slices.Clone(names[:4]), "…")
		}
		manager := ch.Manager
		if manager == "" {
			manager = ch.Name
		}
		list := strings.Join(names, ", ")
		switch ch.Kind {
		case history.Added:
			return locales.ChangePackagesAdded(manager, len(ch.Names)), list
		case history.Updated:
			return locales.ChangePackagesUpdated(manager, len(ch.Names)), list
		}
		return locales.ChangePackagesRemoved(manager, len(ch.Names)), list
	case history.PathEntry:
		if ch.Kind == history.Added {
			caption := tilde(ch.Path, a.Home)
			if ch.Name != "" {
				caption = locales.ChangePathFrom(caption, tilde(ch.Name, a.Home))
			}
			return locales.ChangePathAdded(), caption
		}
		return locales.ChangePathRemoved(), tilde(ch.Path, a.Home)
	case history.Agent:
		switch ch.Kind {
		case history.Added:
			return strings.TrimSpace(agentTitle(ch.Name) + " " + ch.To), locales.ChangeAgentAdded()
		case history.Updated:
			return agentTitle(ch.Name) + " " + ch.From + " → " + ch.To, locales.ChangeAgentUpdated()
		}
		return agentTitle(ch.Name), locales.ChangeAgentRemoved()
	case history.Skill:
		title := locales.ChangeSkillTitle(ch.Name)
		switch ch.Kind {
		case history.Added:
			return title, locales.ChangeSkillAdded(tilde(ch.Path, a.Home))
		case history.Updated:
			return title, locales.ChangeSkillUpdated()
		}
		return title, locales.ChangeSkillRemoved(tilde(ch.Path, a.Home))
	case history.MCP:
		title := "MCP " + ch.Name + " · " + agentTitle(ch.Agent)
		if ch.Kind == history.Added {
			return title, locales.ChangeMcpAdded(tilde(ch.Path, a.Home))
		}
		return title, locales.ChangeMcpRemoved(tilde(ch.Path, a.Home))
	}
	return ch.Name, ""
}

// triesCard lists the cleanup's candidates that came in the history: a
// version installed to try, and left. Clicking a row filters the history
// to the matching added change.
func (a *App) triesCard() {
	type tryMatch struct {
		when   time.Time
		change history.Change
	}
	added := map[string]tryMatch{}
	for _, e := range slices.Backward(a.History) {
		for _, ch := range e.Changes {
			if ch.Area == history.Copy && ch.Kind == history.Added && ch.Root != "" {
				added[ch.Root] = tryMatch{when: e.Taken, change: ch}
			}
		}
	}
	listCard(locales.ChangesTries(), "", func() {
		n := 0
		for _, cand := range a.candidates() {
			if cand.Kind != cleanup.ExtraCopy && cand.Kind != cleanup.Leftover {
				continue
			}
			var match tryMatch
			for _, p := range cand.Paths {
				if m, ok := added[p]; ok && m.when.After(match.when) {
					match = m
				}
			}
			if match.when.IsZero() {
				continue
			}
			n++
			title := a.candidateTitle(cand)
			if cand.Known {
				title += " · " + formatBytes(cand.Frees())
			}
			caption := locales.ChangesTryCaption(match.when)
			filterQuery, _ := a.changeText(match.change)
			ui.ButtonBase().Key("try:"+strings.Join(cand.Paths, "|")).Group().Style(
				s.Gap(8), s.Padding(9, 12, 9, 14), s.Align(s.Center),
				s.BorderColor(pal.Line), s.BorderWidth(1, 0, 0, 0),
				s.Hover(s.Background(pal.RowHover)),
				colorFade,
			).Label(title).OnClick(func() {
				a.changesTab = 0
				a.changesFilter = filterQuery
				a.Notify()
				a.Go(changesPage.path)
			}).Children(func() {
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
					clipped(title).Style(s.FontSize(13))
					clipped(caption).Style(s.FontSize(11.5), s.TextColor(pal.TextFaint))
				})
				ui.Icon(Icon("chevron-right")).Style(
					s.Width(13), s.Height(13), s.NoShrink(true),
					s.TextColor(pal.TextFaint),
					s.GroupHover(s.TextColor(Accent)),
					colorFade,
				)
			})
		}
		if n == 0 {
			cardNote(locales.ChangesNoTries())
			return
		}
		open := ui.ButtonBase().Key("open-cleanup").Style(
			s.Direction(s.Vertical), s.Align(s.Start), s.Gap(1),
			s.Padding(9, 12, 9, 14), s.BorderColor(pal.Line), s.BorderWidth(1, 0, 0, 0),
			s.Hover(s.Background(pal.RowHover)),
			colorFade,
		).Label(locales.ChangesOpenCleanup()).OnClick(func() { a.Go(cleanupPage) })
		open.Children(func() {
			ui.Text(locales.ChangesOpenCleanup()).Style(s.FontSize(13), s.TextColor(Accent), s.SingleLine(true))
			ui.Text(locales.ChangesOpenCleanupCaption()).Style(s.FontSize(11.5), s.TextColor(pal.TextFaint), s.SingleLine(true))
		})
	})
}

// checkDate names when a check was: "Today, 10:42", "Yesterday, 18:20",
// or the date and time.
func checkDate(t time.Time) string {
	c := ui.Current()
	return formatCheckDate(c.Now(), t)
}

func formatCheckDate(now, t time.Time) string {
	loc := now.Location()
	local := t.In(loc)
	day := func(ts time.Time) time.Time { y, m, d := ts.Date(); return time.Date(y, m, d, 0, 0, 0, 0, loc) }
	today := day(now)
	switch thatDay := day(local); {
	case thatDay.Equal(today):
		return locales.ChangesToday(local)
	case thatDay.Equal(today.AddDate(0, 0, -1)):
		return locales.ChangesYesterday(local)
	}
	return locales.ChangesOn(local)
}

// changesSince is what the last check changed, for the overview's link;
// 0 without a history.
func (a *App) changesSince() int {
	if len(a.History) == 0 {
		return 0
	}
	return len(shownChanges(a.History[0]))
}
