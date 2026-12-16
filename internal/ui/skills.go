package ui

import (
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"github.com/Blinks44/hearth/internal/ai"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/issues"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/skillcatalog"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/locales"
)

// skillFileRead caches the background read of one file inside a skill folder.
type skillFileRead struct {
	loading bool
	isText  bool
	text    string
	err     string
}

// skillFolder is what was read of the folder of the skill shown in the
// details: its files and SKILL.md.
type skillFolder struct {
	dir         string
	loaded      bool
	entries     []inventory.Entry
	text        string
	err         string
	filesLoaded bool
	files       []inventory.Entry
	filesErr    string
}

// skillGroup is a scope's skills in the list: the user's or a project's.
type skillGroup struct {
	project string
	skills  []inventory.Skill
}

// skillKey tells a skill apart across scopes: its project ("" for user) plus
// its folder, which stays when a link comes or goes; for a broken link, the link.
func skillKey(sk inventory.Skill) string {
	path := sk.Dir
	if sk.Broken && len(sk.Paths) > 0 {
		path = sk.Paths[0].Path
	}
	return sk.Project + "\x00" + path
}

// projectDisplayNames returns readable unique labels for project directories,
// using the folder basename when unique and disambiguating collisions with
// parent path segments (for example "work/api" vs "personal/api").
func projectDisplayNames(dirs []string, home string) []string {
	out := make([]string, len(dirs))
	counts := map[string]int{}
	for i, dir := range dirs {
		out[i] = filepath.Base(dir)
		counts[out[i]]++
	}
	for i, dir := range dirs {
		if counts[out[i]] <= 1 {
			continue
		}
		parent := filepath.Base(filepath.Dir(dir))
		if parent != "" && parent != "." && parent != string(filepath.Separator) {
			out[i] = parent + "/" + out[i]
		} else {
			out[i] = tilde(dir, home)
		}
	}
	// If two projects share even parent/base, fall back to tilde paths for them.
	counts2 := map[string]int{}
	for _, name := range out {
		counts2[name]++
	}
	for i, dir := range dirs {
		if counts2[out[i]] > 1 {
			out[i] = tilde(dir, home)
		}
	}
	return out
}

// activeSkillProject returns a.skillProject when it is still a tracked project
// and the current scope includes projects, else "".
func (a *App) activeSkillProject() string {
	if a.skillScope == 1 || a.skillProject == "" {
		return ""
	}
	for _, p := range a.Projects {
		if p.Dir == a.skillProject {
			return a.skillProject
		}
	}
	return ""
}

// skillsPage lists the skills of the user and of the projects, filtered by
// agent, scope, project, and text, with the chosen one's details beside them.
func (a *App) skillsPage(p page) {
	ui.DynamicOn(func() bool {
		a.readAI()
		a.readGeneral()
		return a.skillCatalogOpen
	}, func(catalogOpen bool) {
		if catalogOpen {
			a.skillCatalogView(p)
			return
		}
		a.skillsInstalledView(p)
	})
}

func (a *App) skillsInstalledView(p page) {
	agentSig := boundSignal(
		func() string { a.readAI(); return a.skillAgent },
		func(v string) { a.skillAgent = v; a.NotifyAI() },
	)
	scopeSig := boundSignal(
		func() int { a.readAI(); return a.skillScope },
		func(v int) { a.skillScope = v; a.NotifyAI() },
	)
	querySig := ui.NewSignal(a.skillQuery)
	ui.Watch(func() string { a.readAI(); return a.skillQuery }, func(v, _ string) {
		querySig.Set(v)
	})
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
		a.headerWith(p.title(), p.subtitle(), headerExtras{after: func() {
			if a.LoadCatalog != nil {
				a.skillImportHeaderButton()
			}
			if a.BuildPlan != nil {
				ui.Button("").Key("skill-create").Style(style.Height(controlHeight)).Label(locales.SkillCreateButton()).OnClick(func() {
					a.openSkillCreate(a.activeSkillProject())
				}).Children(func() {
					ui.Icon(Icon("plus")).Style(style.Width(13), style.Height(13), style.TextColor(style.Palette.TextMuted))
					ui.Text(locales.SkillCreateButton()).Style(style.SingleLine(true))
				})
			}
			ui.PrimaryButton(locales.SkillCatalogTitle()).Key("skill-catalog").Style(style.Height(controlHeight)).OnClick(func() { a.openSkillCatalog(0) })
		}})
		ui.DynamicOn(func() bool {
			a.readSnap()
			a.readAI()
			return len(a.allSkills()) == 0
		}, func(empty bool) {
			if empty {
				ui.Column().Style(style.Grow(1), style.Padding(22, 28, 24, 28), style.Gap(16)).Children(func() {
					a.aiEmpty("puzzle", locales.NoSkills())
				})
				return
			}
			filters := func() {
				ui.Row().Style(style.Gap(10), style.Align(style.Center), style.Wrap(narrowReader())).Children(func() {
					ui.Dynamic(func() {
						a.readSnap()
						a.readAI()
						all := a.allSkills()
						activeProject := a.activeSkillProject()
						a.agentFilter("skill-agent", agentSig, func(id string) int {
							n := 0
							for _, sk := range all {
								if !inScope(a.skillScope, sk.Project) {
									continue
								}
								if activeProject != "" && sk.Project != activeProject {
									continue
								}
								if id == "" || slices.Contains(skillAgents(sk), id) {
									n++
								}
							}
							return n
						})
						if len(a.Projects) > 0 && a.skillScope != 1 {
							dirs := make([]string, len(a.Projects))
							for i, pr := range a.Projects {
								dirs[i] = pr.Dir
							}
							names := projectDisplayNames(dirs, a.Home)
							options := append([]string{locales.SkillsAllProjects()}, names...)
							selected := options[0]
							if idx := slices.Index(dirs, activeProject); idx >= 0 {
								selected = options[idx+1]
							}
							projSig := ui.NewSignal(selected)
							styledSelect(projSig, options).Style(style.Height(controlHeight), style.Width(170)).OnChange(func() {
								if idx := slices.Index(options, projSig.Peek()); idx > 0 {
									a.skillProject = dirs[idx-1]
								} else {
									a.skillProject = ""
								}
								a.NotifyAI()
							})
						}
					})
					scopeSegments("skill-scope", scopeSig)
				})
			}
			computeState := func() (all []inventory.Skill, copies map[string]int, differs map[string]bool, withCopies int, groups []skillGroup, shown []inventory.Skill, chosen int) {
				all = a.allSkills()
				copies, differs = skillCopies(all)
				for _, n := range copies {
					if n > 1 {
						withCopies++
					}
				}
				groups = a.skillGroups()
				for _, g := range groups {
					shown = append(shown, g.skills...)
				}
				chosen = slices.IndexFunc(shown, func(sk inventory.Skill) bool { return skillKey(sk) == a.skillChosen })
				if chosen < 0 && len(shown) > 0 {
					chosen = 0
				}
				return
			}
			ui.DynamicOn(narrowReader(), func(isNarrow bool) {
				if isNarrow {
					ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Padding(20, 28, 0, 28), style.Gap(14)).Children(func() {
						ui.Column().Style(style.NoShrink(true)).Children(filters)
						a.canvasScroll("skills-narrow-scroll", func() {
							ui.Column().Style(style.Gap(16), style.Padding(0, 0, 24, 0)).Children(func() {
								ui.Column().Style(style.Gap(12)).Children(func() {
									a.skillSearchHeader(querySig)
									ui.Dynamic(func() {
										a.readSnap()
										a.readAI()
										a.readOps()
										all, copies, differs, withCopies, groups, shown, chosen := computeState()
										a.skillListRows(groups, copies, differs, shown, chosen)
										if withCopies > 0 {
											a.copiesHint(withCopies)
										}
										if chosen >= 0 {
											a.skillDetail(shown[chosen], all)
										}
									})
								})
							})
						})
					})
					return
				}
				// Working islands: filters stay fixed above; left list island (pinned
				// search header + optional copies footer) and right detail island stay
				// anchored with rounded corners while only their inner bodies scroll.
				ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Gap(14), style.Padding(20, 28, 24, 28)).Children(func() {
					ui.Column().Style(style.NoShrink(true)).Children(filters)
					ui.Row().Style(style.Grow(1), style.MinHeight(0), style.Gap(18), style.Align(style.Stretch)).Children(func() {
						ui.Column().Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.MinHeight(0), style.Gap(12)).Children(func() {
							ui.Box().Style(style.NoShrink(true)).Children(func() { a.skillSearchHeader(querySig) })
							a.canvasScroll("skills-list-scroll", func() {
								ui.Dynamic(func() {
									a.readSnap()
									a.readAI()
									a.readOps()
									_, copies, differs, _, groups, shown, chosen := computeState()
									a.skillListRows(groups, copies, differs, shown, chosen)
								})
							})
							ui.Dynamic(func() {
								a.readSnap()
								a.readAI()
								a.readOps()
								_, _, _, withCopies, _, _, _ := computeState()
								if withCopies > 0 {
									ui.Box().Style(style.NoShrink(true)).Children(func() {
										groupIsland("skills-copies-footer", func() {
											a.copiesHintFooter(withCopies)
										})
									})
								}
							})
						})
						ui.Show(func() bool {
							a.readSnap()
							a.readAI()
							a.readOps()
							_, _, _, _, _, _, chosen := computeState()
							return chosen >= 0
						}, func() {
							scrollIslandSized(ui.Column().Style(style.Width(422), style.NoShrink(true)), "skills-detail-scroll", nil, func() {
								ui.Dynamic(func() {
									a.readSnap()
									a.readAI()
									a.readOps()
									all, _, _, _, _, shown, chosen := computeState()
									if chosen >= 0 {
										a.skillDetailBody(shown[chosen], all)
									}
								})
							}, nil)
						})
					})
				})
			})
		})
	})
}

// skillCopies counts the folders of each skill name in each scope, broken
// links and skills synced from claude.ai aside, as issues counts them, and
// reports which groups have differing file sums.
func skillCopies(skills []inventory.Skill) (map[string]int, map[string]bool) {
	n := map[string]int{}
	sums := map[string]string{}
	differs := map[string]bool{}
	for _, sk := range skills {
		if !sk.Broken && !sk.Synced {
			key := sk.Project + "\x00" + sk.Name
			n[key]++
			if prev, ok := sums[key]; !ok {
				sums[key] = sk.Sum
			} else if prev != sk.Sum {
				differs[key] = true
			}
		}
	}
	return n, differs
}

// skillGroups are the skills shown: global/user skills first, then each
// project's skills in their order.
func (a *App) skillGroups() []skillGroup {
	activeProject := a.activeSkillProject()
	q := strings.ToLower(strings.TrimSpace(a.skillQuery))
	keep := func(sk inventory.Skill) bool {
		return inScope(a.skillScope, sk.Project) &&
			(activeProject == "" || sk.Project == activeProject) &&
			(a.skillAgent == "" || slices.Contains(skillAgents(sk), a.skillAgent)) &&
			(q == "" || strings.Contains(strings.ToLower(sk.Name+" "+sk.Description), q))
	}
	var groups []skillGroup
	add := func(project string, skills []inventory.Skill) {
		g := skillGroup{project: project}
		for _, sk := range skills {
			if keep(sk) {
				g.skills = append(g.skills, sk)
			}
		}
		if len(g.skills) > 0 {
			slices.SortStableFunc(g.skills, func(x, y inventory.Skill) int { return a.byTitle(x.Name, y.Name) })
			groups = append(groups, g)
		}
	}
	if a.Snapshot != nil {
		add("", a.Snapshot.Skills)
	}
	for _, p := range a.Projects {
		add(p.Dir, p.Skills)
	}
	return groups
}

// skillGroupExpanded reports whether the skill group for dir ("" for User) is
// expanded. User defaults to open; project groups default to collapsed unless
// explicitly opened, filtered to that project, searching, or the sole group.
func (a *App) skillGroupExpanded(dir string, groups []skillGroup) bool {
	if strings.TrimSpace(a.skillQuery) != "" {
		return true
	}
	if dir != "" && a.activeSkillProject() == dir {
		return true
	}
	if open, ok := a.skillGroupOpen[dir]; ok {
		return open
	}
	if dir == "" {
		return true
	}
	return len(groups) == 1
}

func (a *App) setSkillGroupOpen(dir string, open bool) {
	if a.skillGroupOpen == nil {
		a.skillGroupOpen = map[string]bool{}
	}
	a.skillGroupOpen[dir] = open
}

func (a *App) skillSearchHeader(query *ui.Signal[string]) {
	ui.SearchField(query).
		OnChange(func() { a.skillQuery = query.Peek(); a.NotifyAI() }).
		Placeholder(locales.SearchByName()).Key("skill-search").Ref(&a.filterField).
		Style(style.Height(controlHeight), style.Width(style.Fill))
}

func (a *App) skillListRows(groups []skillGroup, copies map[string]int, differs map[string]bool, shown []inventory.Skill, chosen int) {
	projectDirs := make([]string, 0, len(a.Projects))
	for _, p := range a.Projects {
		projectDirs = append(projectDirs, p.Dir)
	}
	projectLabels := projectDisplayNames(projectDirs, a.Home)
	labelForProject := func(dir string) string {
		if idx := slices.Index(projectDirs, dir); idx >= 0 {
			return locales.ScopeProjectOf(projectLabels[idx])
		}
		return scopeName(dir)
	}
	ui.Column().Style(style.Gap(12)).Children(func() {
		if len(groups) == 0 {
			groupIsland("skills-none", func() {
				cardNote(locales.NothingMatches())
			})
			return
		}
		for _, g := range groups {
			grp := g
			dir := grp.project
			// Local signal keeps the group mounted across toggle clicks so
			// disclosureMotion and disclosureChevron animate smoothly.
			expSig := ui.NewSignal(a.skillGroupExpanded(dir, groups))
			toggle := func() {
				next := !expSig.Peek()
				a.setSkillGroupOpen(dir, next)
				expSig.Set(next)
			}
			roots := a.roots(grp)
			groupKey := "skill-group:" + dir
			if dir == "" {
				groupKey = "skill-group:user"
			}
			ui.Column().Key(groupKey).Style(style.Gap(6)).Children(func() {
				if dir == "" {
					grpHead := ui.Column().Key("skill-group-head:user").Group().Style(style.Gap(2), style.Padding(4, 6), style.Radius(8), style.Hover(style.Background(pal.Muted.Alpha(0.55))), colorFade)
					grpHead.Children(func() {
						toggleBtn := ui.ButtonBase().Key("skill-group-toggle:user").Style(style.Direction(style.Horizontal), style.Width(style.Fill), style.Gap(6), style.Justify(style.Start), style.Align(style.Center)).
							Label(scopeName("")).OnClick(toggle)
						toggleBtn.Children(func() {
							disclosureChevron(expSig.Get, 13)
							ui.Text(scopeName("")).Style(style.FontSize(13.5), style.FontWeight(600), style.TextColor(style.Palette.Text), style.NoShrink(true), style.SingleLine(true))
							ui.Text(strconv.Itoa(len(grp.skills))).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint), style.NoShrink(true), style.SingleLine(true))
							ui.Box().Style(style.Grow(1), style.MinWidth(8), style.Height(1))
							if roots != "" {
								clipped(roots).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint), style.Shrink(1), style.MinWidth(0))
							}
						})
						ui.Show(expSig.Get, func() {
							ui.Text(locales.SkillsScopeExplain()).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
						})
					})
				} else {
					row := ui.Row().Key("skill-group-head:"+dir).Group().Style(style.Gap(8), style.Padding(4, 6), style.Radius(8), style.Align(style.Center), style.Hover(style.Background(pal.Muted.Alpha(0.55))), colorFade)
					row.Children(func() {
						toggleBtn := ui.ButtonBase().Key("skill-group-toggle:"+dir).Style(style.Direction(style.Horizontal), style.Grow(1), style.MinWidth(0), style.Gap(6), style.Justify(style.Start), style.Align(style.Center)).
							Label(labelForProject(dir)).OnClick(toggle)
						toggleBtn.Children(func() {
							disclosureChevron(expSig.Get, 13)
							ui.Text(labelForProject(dir)).Style(style.FontSize(13.5), style.FontWeight(600), style.TextColor(style.Palette.Text), style.NoShrink(true), style.SingleLine(true))
							ui.Text(strconv.Itoa(len(grp.skills))).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint), style.NoShrink(true), style.SingleLine(true))
							ui.Box().Style(style.Grow(1), style.MinWidth(8), style.Height(1))
							if roots != "" {
								clipped(roots).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint), style.Shrink(1), style.MinWidth(0))
							}
						})
						iconButton("folder-git-2", locales.OpenProject()).OnClick(func() {
							a.router.Push(projectPath(dir))
						})
					})
				}
				ui.Show(expSig.Get, func() {
					ui.Column().Style(disclosureMotion).Children(func() {
						groupIsland("", func() {
							ui.Column().Style(style.Margin(-1, 0, 0, 0)).Children(func() {
								for _, sk := range grp.skills {
									key := skillKey(sk)
									bgAttr := style.Hover(style.Background(pal.RowHover))
									if chosen >= 0 && skillKey(shown[chosen]) == key {
										bgAttr = style.Background(pal.ActiveRow)
									}
									e := ui.ButtonBase().Key("skill:"+key).Style(
										style.Gap(10), style.Padding(9, 16, 9, 14), style.Align(style.Center),
										style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0),
										bgAttr, colorFade,
									).Label(sk.Name).OnClick(func() {
										a.skillChosen = key
										a.NotifyAI()
									})
									e.Children(func() {
										ui.Box().Style(style.Width(27), style.Height(27), style.NoShrink(true), style.Radius(7), style.Align(style.Center), style.Justify(style.Center), style.Background(pal.Subtle), style.BorderWidth(1), style.BorderColor(pal.Line)).Children(func() {
											ui.Icon(Icon("book-open")).Style(style.Width(15), style.Height(15), style.TextColor(style.Palette.TextMuted))
										})
										ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
											ui.Text(sk.Name).Style(style.FontSize(13.5), style.SingleLine(true))
											if sk.Description != "" {
												ui.Text(sk.Description).Style(style.FontSize(11.5), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
											}
										})
										copyKey := sk.Project + "\x00" + sk.Name
										switch n := copies[copyKey]; {
										case sk.Broken:
											aiTag(locales.TagBroken(), pal.WarningSoft, pal.WarningText)
										case sk.Synced:
											aiTag(locales.TagSynced(), pal.Info.Alpha(0.12), pal.Info)
										case differs[copyKey]:
											aiTag(locales.TagDiffers(), pal.WarningSoft, pal.WarningText)
										case n > 1:
											aiTag(locales.ChipCopies(n), pal.WarningSoft, pal.WarningText)
										}
										agentAvatars(a.shownAgents(skillAgents(sk)))
									})
								}
							})
						})
					})
				})
			})
		}
	})
}

// shownAgents are those of ids on the computer: the avatars of agents not
// installed would only be noise.
func (a *App) shownAgents(ids []string) []string {
	found := a.foundIDs()
	var out []string
	for _, id := range ids {
		if slices.Contains(found, id) {
			out = append(out, id)
		}
	}
	return out
}

// roots are the skills directories of a group's skills, as "~/.claude/skills
// · ~/.agents/skills", relative to the project for a project's. Claude synced
// skills collapse their per-organization UUID subfolder to ".../skills/synced".
func (a *App) roots(g skillGroup) string {
	var out []string
	for _, sk := range g.skills {
		for _, p := range sk.Paths {
			dir := filepath.Dir(p.Path)
			if sk.Synced {
				parent := filepath.Dir(dir)
				if filepath.Base(parent) == "synced" {
					dir = parent
				}
			}
			root := tilde(dir, a.Home)
			if g.project != "" {
				if rel, err := filepath.Rel(g.project, dir); err == nil {
					root = filepath.ToSlash(rel)
				}
			}
			if !slices.Contains(out, root) {
				out = append(out, root)
			}
		}
	}
	return strings.Join(out, " · ")
}

// copiesHint tells how many skills have copies, and what to do about them.
func (a *App) copiesHint(n int) {
	ui.Row().Style(style.Gap(10), style.Padding(12, 14), style.Radius(12), style.Align(style.Center), style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(pal.Divider)).Children(func() {
		a.copiesHintContent(n)
	})
}

func (a *App) copiesHintFooter(n int) {
	ui.Row().Style(style.Gap(10), style.Padding(10, 14), style.Align(style.Center)).Children(func() {
		a.copiesHintContent(n)
	})
}

func (a *App) copiesHintContent(n int) {
	ui.Icon(Icon("sparkles")).Style(style.Width(16), style.Height(16), style.NoShrink(true), style.TextColor(Accent))
	ui.Text(locales.SkillsCopiesHint(n)).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.Grow(1), style.MinWidth(0))
	if groups := a.skillCopyGroups(); len(groups) > 0 && a.BuildPlan != nil && a.SkillBackups != "" {
		backups := a.SkillBackups
		ui.Button(locales.SkillMerge()).Key("skill-merge").Style(style.NoShrink(true)).OnClick(func() {
			a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
				return ops.SkillMergePlan(groups, backups, env, time.Now())
			}, a.proposeThen(a.refreshAIAfter))
		})
	}
}

// skillCopyGroups are the skills whose copies hold the same files, each
// with its copies: the ones a merge keeps one folder of.
func (a *App) skillCopyGroups() [][]inventory.Skill {
	var out [][]inventory.Skill
	for _, is := range a.issues() {
		if is.Kind == issues.SkillCopies {
			out = append(out, is.Skills)
		}
	}
	return out
}

// skillAgentControl is how the agent id gets sk, which via is the path it
// finds it by, nil for none: a switch to connect or disconnect it via ops.Plan
// (native folders stay non-toggleable).
func (a *App) skillAgentControl(sk inventory.Skill, id string, via *inventory.SkillPath) {
	// Aider reads no skills at all; Claude writes a synced skill over.
	if a.BuildPlan == nil || sk.Broken || sk.Synced || id == "aider" {
		return
	}
	if via == nil {
		label := locales.SkillConnectTo(agentTitle(id))
		toggleStatic("connect:"+id, false, func(bool) {
			a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
				return ops.SkillLinkPlan(sk, id, env, agentTitle)
			}, a.proposeThen(a.refreshAIAfter))
		}).Label(label).Tooltip(label).Disabled(a.op.running())
		return
	}
	// The skill's own folder is not a link to take away.
	if !via.Link {
		return
	}
	path := via.Path
	label := locales.SkillConnectedTo(agentTitle(id))
	toggleStatic("connected:"+id, true, func(bool) {
		a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
			return ops.SkillUnlinkPlan(sk, path, env, agentTitle)
		}, a.proposeThen(a.refreshAIAfter))
	}).Label(label).Tooltip(label).Disabled(a.op.running())
}

// skillDetail is the chosen skill: what it is, where it is, the agents it
// is available to, its files and SKILL.md, and compact header actions on it.
func (a *App) skillDetail(sk inventory.Skill, all []inventory.Skill) {
	listFrame(func() {
		a.skillDetailBody(sk, all)
	})
}

func (a *App) skillDetailBody(sk inventory.Skill, all []inventory.Skill) {
	a.loadSkill(sk)
	peers := skillCopyPeers(all, sk)
	canMoveGlobal := sk.Project != "" && !sk.Broken && !sk.Synced && a.BuildPlan != nil
	canRemoveBroken := sk.Broken && a.BuildPlan != nil
	canRemove := !sk.Broken && !sk.Synced && a.BuildPlan != nil
	canOpen := a.canOpenFile() && !sk.Broken
	canReveal := a.Shell != nil && !sk.Broken
	hasActions := canOpen || canReveal || canMoveGlobal || canRemove || canRemoveBroken

	ui.Column().Children(func() {
		ui.Column().Style(style.Gap(6), style.Padding(16, 16, 14, 16)).Children(func() {
			ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				ui.Text(sk.Name).Style(style.FontSize(17), style.FontWeight(500), style.Shrink(1), style.MinWidth(0), style.SingleLine(true))
				aiTag(scopeName(sk.Project), pal.AccentSoft, pal.AccentInk)
				if sk.Synced {
					aiTag(locales.TagSynced(), pal.Info.Alpha(0.12), pal.Info)
				}
				if hasActions {
					ui.Box().Style(style.Grow(1), style.MinWidth(0), style.Height(1))
					selectedRel := a.activeSkillFile(sk)
					openPath := filepath.Join(sk.Dir, filepath.FromSlash(selectedRel))
					openLabel := locales.OpenInEditor()
					if selectedRel != "" && selectedRel != "SKILL.md" {
						openLabel = locales.SkillFileOpenSelected(filepath.Base(selectedRel))
					}
					ui.Row().Key("skill-header-actions").Style(style.Gap(2), style.Align(style.Center), style.NoShrink(true)).Children(func() {
						if canOpen {
							iconButton("external-link", openLabel).OnClick(func() {
								a.openFile(openPath)
							})
						}
						if canReveal {
							iconButton("folder-open", showInFolder()).OnClick(func() {
								a.Shell.ShowItemInFolder(sk.Dir)
							})
						}
						if canMoveGlobal {
							iconButton("globe", locales.SkillMoveGlobalButton()).OnClick(func() {
								a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
									return ops.SkillMoveToGlobalPlan(sk, env)
								}, a.proposeThen(a.refreshAIAfter))
							})
						}
						if canRemove {
							hoverDangerIconButton("trash-2", locales.SkillRemoveButton(), func() {
								a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
									return ops.SkillRemovePlan(sk, env, agentTitle)
								}, a.proposeThen(a.refreshAIAfter))
							})
						}
						if canRemoveBroken {
							hoverDangerIconButton("trash-2", locales.SkillRemoveBrokenButton(), func() {
								a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
									return ops.SkillRemoveBrokenPlan(sk, env)
								}, a.proposeThen(a.refreshAIAfter))
							})
						}
					})
				}
			})
			if sk.Description != "" {
				ui.Text(sk.Description).Style(style.FontSize(12.5), style.TextColor(style.Palette.TextMuted))
			}
			pathChip(tilde(sk.Dir, a.Home), sk.Dir)
			if sk.Err != "" {
				warningRow(sk.Err)
			}
			if sk.Synced {
				ui.Text(locales.SkillSyncedNote()).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
			}
			if skillCopiesDiffer(peers) {
				warningWith(locales.SkillDiffersBanner(), func() {
					if a.DiffSkills != nil {
						ui.Button(locales.SkillCompareCopies()).Key("skill-compare").Style(style.Height(controlHeight), style.NoShrink(true)).OnClick(func() {
							a.openSkillDiff(sk, peers)
						})
					}
				})
			}
		})
		var unconnected []string
		foundIDs := a.foundIDs()
		for _, id := range foundIDs {
			if id == "aider" {
				continue
			}
			connected := false
			for _, p := range sk.Paths {
				if slices.Contains(p.Agents, id) {
					connected = true
					break
				}
			}
			if !connected {
				unconnected = append(unconnected, id)
			}
		}
		if a.BuildPlan != nil && !sk.Broken && !sk.Synced && len(unconnected) > 1 {
			targets := slices.Clone(unconnected)
			ui.Row().Style(style.Padding(10, 16, 4, 16), style.Gap(8), style.Align(style.Center), style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0)).Children(func() {
				ui.Text(strings.ToUpper(locales.AvailableToAgents())).Style(style.FontSize(11), style.FontWeight(500), style.TextColor(pal.TextFaint), style.Grow(1), style.SingleLine(true))
				ui.Button(locales.SkillConnectAll()).Key("skill-connect-all").Style(style.Height(controlHeight), style.NoShrink(true)).OnClick(func() {
					a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
						return ops.SkillLinkAllPlan(sk, targets, env, agentTitle)
					}, a.proposeThen(a.refreshAIAfter))
				})
			})
		} else {
			detailSection(locales.AvailableToAgents())
		}
		for _, id := range foundIDs {
			var via *inventory.SkillPath
			for i, p := range sk.Paths {
				if slices.Contains(p.Agents, id) {
					via = &sk.Paths[i]
					break
				}
			}
			ui.Row().Style(style.Gap(10), style.Padding(5, 16), style.Align(style.Center)).Children(func() {
				agentTile(id, 24)
				ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(1)).Children(func() {
					ui.Text(agentTitle(id)).Style(style.FontSize(13), style.SingleLine(true))
					caption := locales.NotConnected()
					if via != nil {
						caption = tilde(via.Path, a.Home)
					}
					ui.Text(caption).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint), style.SingleLine(true))
				})
				if via != nil {
					if via.Link {
						aiTag(locales.TagSymlink(), pal.Info.Alpha(0.12), pal.Info)
					} else {
						ui.Box().Style(style.NoShrink(true), style.Padding(2, 7), style.Radius(5), style.Background(pal.SuccessSoft)).Tooltip(locales.SkillNativeHint()).Children(func() {
							ui.Text(locales.TagNative()).Style(style.FontSize(10.5), style.FontWeight(500), style.TextColor(pal.SuccessText), style.SingleLine(true))
						})
					}
				}
				a.skillAgentControl(sk, id, via)
			})
		}
		detailSection(locales.FilesSection())
		a.skillFiles(sk)
	})
}

// skillImportHeaderButton renders a compact "Import…" button in the Skills
// header that opens a popover with the GitHub/GitLab repository URL input.
func (a *App) skillImportHeaderButton() {
	importOpen := boundSignal(
		func() bool { a.readAI(); return a.skillImportOpen },
		func(v bool) { a.skillImportOpen = v; a.NotifyAI() },
	)
	importURL := ui.NewSignal(a.skillImportURL)
	submit := func() {
		raw := strings.TrimSpace(a.skillImportURL)
		if raw == "" {
			a.skillImportErr = locales.SkillImportBadURL()
			a.NotifyAI()
			return
		}
		repo, err := skillcatalog.ParseRepoURL(raw)
		if err != nil {
			a.skillImportErr = locales.SkillImportBadURL()
			a.NotifyAI()
			return
		}
		a.skillImportErr = ""
		a.skillImportOpen = false
		importOpen.Set(false)
		a.openSkillCatalogRepo(customTabIndex(), &repo, "", false)
		if a.skillCatalog != nil {
			a.skillCatalog.customURL = raw
			if proj := a.activeSkillProject(); proj != "" {
				a.skillCatalog.project = proj
			}
		}
		a.NotifyAI()
	}
	btn := ui.Button("").Key("skill-import-trigger").Style(
		style.Height(controlHeight),
		style.Dynamic(func() style.Attr {
			if importOpen.Get() {
				return style.Of(style.Background(style.Palette.SurfacePressed), style.Shadow(style.BoxShadow{}))
			}
			return style.Of()
		}),
	).Label(locales.SkillImportShort()).Tooltip(locales.SkillImportButton()).OnClick(func() {
		importOpen.Set(!importOpen.Peek())
	})
	btn.Children(func() {
		ui.Icon(Icon("download")).Style(style.Width(13), style.Height(13), style.TextColor(style.Palette.TextMuted))
		ui.Text(locales.SkillImportShort()).Style(style.SingleLine(true))
	})
	styledPopover(btn, importOpen, func() {
		ui.Column().Style(style.Width(348), style.Gap(8), style.Padding(8, 10)).Children(func() {
			ui.Text(locales.SkillImportButton()).Style(style.FontSize(12.5), style.FontWeight(600), style.SingleLine(true))
			ui.TextInput(importURL).
				OnChange(func() {
					a.skillImportURL = importURL.Peek()
					if a.skillImportErr != "" {
						a.skillImportErr = ""
						a.NotifyAI()
					}
				}).
				Placeholder(locales.SkillImportPlaceholder()).
				OnSubmit(submit).
				Key("skill-import-url").
				Label(locales.SkillImportButton()).
				Style(style.Height(controlHeight), style.Width(style.Fill))
			ui.Show(func() bool {
				a.readAI()
				return a.skillImportErr != ""
			}, func() {
				ui.Text(func() string {
					a.readAI()
					return a.skillImportErr
				}).Style(style.FontSize(11.5), style.TextColor(pal.WarningText))
			})
			ui.Row().Style(style.Justify(style.End)).Children(func() {
				ui.PrimaryButton(locales.SkillImportButton()).Key("skill-import-submit").
					Style(style.Height(controlHeight), style.NoShrink(true)).OnClick(submit)
			})
		})
	}, ui.Placement{Side: ui.SideBottom, Align: style.End})
}

// activeSkillFile returns the relative file path currently selected in sk's folder.
func (a *App) activeSkillFile(sk inventory.Skill) string {
	if a.LoadSkillFiles == nil {
		return "SKILL.md"
	}
	if a.skillFolder.dir == sk.Dir && len(a.skillFolder.files) > 0 {
		for _, f := range a.skillFolder.files {
			if f.Name == a.skillFileChosen {
				return f.Name
			}
		}
		return a.skillFolder.files[0].Name
	}
	return "SKILL.md"
}

// loadSkill reads the folder of sk in the background, once, when it is not
// the one read last.
func (a *App) loadSkill(sk inventory.Skill) {
	if sk.Broken || a.skillFolder.dir == sk.Dir {
		return
	}
	if a.LoadSkill == nil && a.LoadSkillFiles == nil {
		return
	}
	dir := sk.Dir
	a.skillFolder = skillFolder{dir: dir}
	a.skillFileChosen = "SKILL.md"
	if a.LoadSkill != nil {
		a.LoadSkill(dir, func(entries []inventory.Entry, text string, err error) {
			if a.skillFolder.dir != dir {
				return
			}
			a.skillFolder.loaded = true
			a.skillFolder.entries = entries
			a.skillFolder.text = text
			if err != nil {
				a.skillFolder.err = err.Error()
			}
			a.NotifyAI()
		})
	}
	if a.LoadSkillFiles != nil {
		a.LoadSkillFiles(dir, func(files []inventory.Entry, err error) {
			if a.skillFolder.dir != dir {
				return
			}
			a.skillFolder.filesLoaded = true
			a.skillFolder.files = files
			if err != nil {
				a.skillFolder.filesErr = err.Error()
			}
			a.NotifyAI()
		})
	}
}

func (a *App) ensureSkillFileLoaded(dir, rel string) *skillFileRead {
	if a.ReadSkillFile == nil || dir == "" || rel == "" {
		return nil
	}
	if a.skillFileCache == nil {
		a.skillFileCache = map[string]*skillFileRead{}
	}
	key := dir + "\x00" + rel
	if cached, ok := a.skillFileCache[key]; ok {
		return cached
	}
	entry := &skillFileRead{loading: true}
	a.skillFileCache[key] = entry
	a.ReadSkillFile(dir, rel, func(text string, isText bool, err error) {
		if a.skillFileCache[key] != entry {
			return
		}
		entry.loading = false
		entry.isText = isText
		entry.text = text
		if err != nil {
			entry.err = err.Error()
		}
		a.NotifyAI()
	})
	return entry
}

// skillFiles are the files in the skill's folder and a preview of the chosen
// file (SKILL.md by default): frontmatter + Markdown for .md, monospace text
// for other text files, or a binary notice for binary assets.
func (a *App) skillFiles(sk inventory.Skill) {
	note := func(text string, color style.Color) {
		ui.Text(text).Style(style.FontSize(12), style.TextColor(color), style.Padding(4, 16, 10, 16))
	}
	f := a.skillFolder
	if sk.Broken {
		note(locales.BrokenLink(tilde(sk.Dir, a.Home)), pal.WarningText)
		return
	}
	if a.LoadSkillFiles != nil {
		if !f.filesLoaded || f.dir != sk.Dir {
			note(locales.Loading(), pal.TextFaint)
			return
		}
		selected := a.activeSkillFile(sk)
		for _, e := range f.files {
			rel := e.Name
			isSel := rel == selected
			bgAttr := style.Hover(style.Background(pal.RowHover))
			if isSel {
				bgAttr = style.Background(pal.ActiveRow)
			}
			row := ui.ButtonBase().Key("skill-file:"+rel).Style(
				style.Direction(style.Horizontal), style.Width(style.Fill),
				style.Gap(8), style.Padding(5, 16), style.Align(style.Center),
				bgAttr, colorFade,
			).Label(rel).OnClick(func() {
				a.skillFileChosen = rel
				a.NotifyAI()
			})
			row.Children(func() {
				icon := "file-text"
				if strings.HasSuffix(strings.ToLower(rel), ".sh") || strings.HasSuffix(strings.ToLower(rel), ".py") || strings.HasSuffix(strings.ToLower(rel), ".js") || strings.HasSuffix(strings.ToLower(rel), ".ts") {
					icon = "terminal"
				}
				ui.Icon(Icon(icon)).Style(style.Width(14), style.Height(14), style.NoShrink(true), style.TextColor(style.Palette.TextMuted))
				clipped(rel).Style(style.Font(FontMono), style.FontSize(12), style.Grow(1), style.MinWidth(0))
				ui.Text(locales.SizeKb(int((e.Size+1023)/1024))).Style(style.FontSize(11.5), style.TextColor(pal.TextFaint), style.NoShrink(true), style.SingleLine(true))
			})
		}
		if f.filesErr != "" {
			note(f.filesErr, pal.WarningText)
		}
		if selected == "" || len(f.files) == 0 {
			return
		}
		var previewText string
		var isText bool
		var statusText string
		statusColor := pal.TextFaint
		if selected == "SKILL.md" && f.loaded && f.dir == sk.Dir && f.text != "" {
			previewText, isText = f.text, true
		} else if rd := a.ensureSkillFileLoaded(sk.Dir, selected); rd != nil {
			switch {
			case rd.loading:
				statusText = locales.Loading()
			case rd.err != "":
				statusText, statusColor = rd.err, pal.WarningText
			case !rd.isText:
				statusText = locales.SkillFileBinary()
			default:
				previewText, isText = rd.text, true
			}
		} else if selected == "SKILL.md" && f.text != "" {
			previewText, isText = f.text, true
		}
		if statusText != "" {
			a.renderSkillPreviewNote(selected, statusText, statusColor)
			return
		}
		if !isText || strings.TrimSpace(previewText) == "" {
			a.renderSkillPreviewNote(selected, "", pal.TextFaint)
			return
		}
		a.renderSkillPreview(selected, previewText)
		return
	}

	switch {
	case a.LoadSkill == nil:
		return
	case !f.loaded || f.dir != sk.Dir:
		note(locales.Loading(), pal.TextFaint)
		return
	}
	for _, e := range f.entries {
		ui.Row().Style(style.Gap(8), style.Padding(4, 16), style.Align(style.Center)).Children(func() {
			icon, name, aside := "file-text", e.Name, locales.SizeKb(int((e.Size+1023)/1024))
			if e.Dir {
				icon, name, aside = "folder-open", e.Name+"/", locales.FilesCount(e.Files)
			}
			ui.Icon(Icon(icon)).Style(style.Width(14), style.Height(14), style.TextColor(style.Palette.TextMuted))
			ui.Text(name).Style(style.Font(FontMono), style.FontSize(12), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
			ui.Text(aside).Style(style.FontSize(11.5), style.TextColor(pal.TextFaint), style.SingleLine(true))
		})
	}
	if f.err != "" {
		note(f.err, pal.WarningText)
	}
	if f.text == "" {
		return
	}
	a.renderSkillPreview("SKILL.md", f.text)
}

const skillPreviewHeight = 280

func (a *App) renderSkillPreviewNote(rel, text string, color style.Color) {
	ui.Column().Style(style.Padding(6, 16, 14, 16)).Children(func() {
		ui.Box().Key("skill-preview-box:"+rel).Style(style.Height(skillPreviewHeight), style.Radius(8), style.Background(pal.Subtle), style.BorderWidth(1), style.BorderColor(pal.Line), style.Padding(10, 12)).Children(func() {
			if text != "" {
				ui.Text(text).Style(style.FontSize(12), style.TextColor(color))
			}
		})
	})
}

func (a *App) renderSkillPreview(rel, text string) {
	isMD := strings.HasSuffix(strings.ToLower(rel), ".md")
	if strings.TrimSpace(text) == "" {
		return
	}
	ui.Column().Style(style.Padding(6, 16, 14, 16)).Children(func() {
		a.containScroll("skill-preview:"+rel, ui.ScrollView().Key("skill-preview:"+rel)).Style(style.Height(skillPreviewHeight), style.Radius(8), style.Background(pal.Subtle), style.BorderWidth(1), style.BorderColor(pal.Line)).Children(func() {
			ui.Column().Style(style.Gap(8), style.Padding(10, 12)).Children(func() {
				if isMD {
					markdown.View(text, &a.markdown)
				} else {
					ui.Text(text).Style(style.Font(FontMono), style.FontSize(11.5), style.TextColor(pal.MonoText)).Selectable()
				}
			})
		})
	})
}

// pathChip is a path in mono with a button copying full.
func pathChip(shown, full string) {
	c := ui.Current()
	ui.Row().Style(style.AlignSelf(style.Start), style.Gap(6), style.Padding(3, 4, 3, 8), style.Radius(6), style.Align(style.Center), style.MaxWidth(390), style.BorderWidth(1), style.BorderColor(pal.ControlBorder)).Children(func() {
		ui.Icon(Icon("folder-open")).Style(style.Width(13), style.Height(13), style.NoShrink(true), style.TextColor(style.Palette.TextMuted))
		ui.Text(shown).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.MonoText), style.Shrink(1), style.MinWidth(0), style.SingleLine(true))
		iconButton("copy", locales.CopyPath()).OnClick(func() {
			c.WriteClipboard(full)
			c.Toast(locales.PathCopied())
		})
	})
}

func skillCopyPeers(all []inventory.Skill, sk inventory.Skill) []inventory.Skill {
	if sk.Broken || sk.Synced {
		return nil
	}
	var out []inventory.Skill
	for _, s := range all {
		if !s.Broken && !s.Synced && s.Project == sk.Project && s.Name == sk.Name {
			out = append(out, s)
		}
	}
	return out
}

func skillCopiesDiffer(peers []inventory.Skill) bool {
	if len(peers) < 2 {
		return false
	}
	for _, p := range peers[1:] {
		if p.Sum != peers[0].Sum {
			return true
		}
	}
	return false
}

type skillDiffState struct {
	open      bool
	name      string
	base      inventory.Skill
	peers     []inventory.Skill
	baseDir   string
	otherDirs []string
	other     string
	otherLbl  string
	loading   bool
	diffs     []ai.SkillFileDiff
	err       string
}

func (a *App) openSkillDiff(sk inventory.Skill, peers []inventory.Skill) {
	var others []string
	for _, p := range peers {
		if p.Dir != sk.Dir && !slices.Contains(others, p.Dir) {
			others = append(others, p.Dir)
		}
	}
	if len(others) == 0 {
		return
	}
	d := &skillDiffState{
		open:      true,
		name:      sk.Name,
		base:      sk,
		peers:     slices.Clone(peers),
		baseDir:   sk.Dir,
		otherDirs: others,
		other:     others[0],
		otherLbl:  tilde(others[0], a.Home),
	}
	a.skillDiff = d
	a.NotifyAI()
	a.loadSkillDiff(d)
}

func (a *App) loadSkillDiff(d *skillDiffState) {
	if a.DiffSkills == nil {
		return
	}
	d.loading = true
	d.err = ""
	d.diffs = nil
	a.NotifyAI()
	baseDir, otherDir := d.baseDir, d.other
	a.DiffSkills(baseDir, otherDir, func(diffs []ai.SkillFileDiff, err error) {
		if a.skillDiff != d || d.baseDir != baseDir || d.other != otherDir {
			return
		}
		d.loading = false
		d.diffs = diffs
		if err != nil {
			d.err = err.Error()
		}
		a.NotifyAI()
	})
}

func (a *App) skillDiffDialog() {
	openSig := boundSignal(
		func() bool {
			a.readAI()
			return a.skillDiff != nil && a.skillDiff.open
		},
		func(v bool) {
			if !v && a.skillDiff != nil {
				a.skillDiff.open = false
				a.NotifyAI()
			}
		},
	)
	dialogBase(openSig, func(backdrop, panel ui.Element) {
		d := a.skillDiff
		if d == nil {
			return
		}
		closeDlg := func() { openSig.Set(false) }
		styleDialogPanel(backdrop, panel, 680)
		panel.Style(style.MaxHeight(620))
		ui.Column().Children(func() {
			dialogHeader(locales.SkillDiffTitle(d.name), "", "skill-diff-x", closeDlg)
			ui.Column().Style(style.Padding(16, dialogPadX), style.Gap(12)).Children(func() {
				ui.Column().Style(style.Gap(6)).Children(func() {
					ui.Text(tilde(d.baseDir, a.Home)).Style(style.Font(FontMono), style.FontSize(11.5), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
					if len(d.otherDirs) > 1 {
						labels := make([]string, len(d.otherDirs))
						for i, dir := range d.otherDirs {
							labels[i] = tilde(dir, a.Home)
						}
						otherLblSig := ui.NewSignal(d.otherLbl)
						styledSelect(otherLblSig, labels).Style(style.Width(style.Fill)).OnChange(func() {
							v := otherLblSig.Peek()
							d.otherLbl = v
							if i := slices.Index(labels, v); i >= 0 && d.otherDirs[i] != d.other {
								d.other = d.otherDirs[i]
								a.loadSkillDiff(d)
							}
						})
					} else {
						ui.Text(tilde(d.other, a.Home)).Style(style.Font(FontMono), style.FontSize(11.5), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
					}
				})
				ui.ScrollView().Key("skill-diff-scroll").Style(style.MaxHeight(380)).Children(func() {
					ui.Column().Style(style.Gap(12)).Children(func() {
						ui.Dynamic(func() {
							a.readAI()
							switch {
							case d.loading:
								ui.Text(locales.Loading()).Style(style.FontSize(12.5), style.TextColor(style.Palette.TextMuted))
							case d.err != "":
								ui.Text(d.err).Style(style.FontSize(12.5), style.TextColor(pal.WarningText))
							case len(d.diffs) == 0:
								ui.Text(locales.SkillDiffIdentical()).Style(style.FontSize(12.5), style.TextColor(style.Palette.TextMuted))
							default:
								for _, f := range d.diffs {
									ui.Column().Style(style.Gap(6)).Children(func() {
										ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
											ui.Text(f.Path).Style(style.Font(FontMono), style.FontSize(12), style.FontWeight(600), style.Shrink(1), style.MinWidth(0), style.SingleLine(true))
											switch f.Status {
											case "added":
												aiTag(locales.SkillDiffAdded(), pal.SuccessSoft, pal.SuccessText)
											case "removed":
												aiTag(locales.SkillDiffRemoved(), pal.DangerSoft, pal.DangerText)
											default:
												aiTag(locales.SkillDiffModified(), pal.WarningSoft, pal.WarningText)
											}
										})
										switch {
										case f.Binary:
											ui.Text(locales.SkillDiffBinary()).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
										case f.TooLarge:
											ui.Text(locales.SkillDiffTooLarge()).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
										default:
											diff := (ops.FileEdit{Before: f.Before, After: f.After}).PreviewDiff()
											compareDiffCard("", diff)
										}
									})
								}
							}
						})
					})
				})
			})
			dialogFooter(func() {
				if a.BuildPlan != nil && a.SkillBackups != "" && len(d.peers) > 1 {
					keep, peers, backups := d.base, slices.Clone(d.peers), a.SkillBackups
					ui.PrimaryButton(locales.SkillKeepAndMerge()).Key("skill-diff-merge").Style(style.Height(controlHeight)).OnClick(func() {
						closeDlg()
						a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
							return ops.SkillMergeKeepPlan(keep, peers, backups, env, time.Now())
						}, a.proposeThen(a.refreshAIAfter))
					})
				}
				ui.Button(locales.SettingsClose()).Style(style.Height(controlHeight)).OnClick(closeDlg)
			})
		})
	})
}

type skillCreateState struct {
	open        bool
	name        string
	description string
	project     string
	err         string
}

func (a *App) openSkillCreate(project string) {
	a.skillCreate = &skillCreateState{
		open:    true,
		project: project,
	}
	a.NotifyAI()
}

func (a *App) skillCreateDialog() {
	openSig := boundSignal(
		func() bool {
			a.readAI()
			return a.skillCreate != nil && a.skillCreate.open
		},
		func(v bool) {
			if !v && a.skillCreate != nil {
				a.skillCreate.open = false
				a.skillCreate = nil
				a.NotifyAI()
			}
		},
	)
	dialogBase(openSig, func(backdrop, panel ui.Element) {
		st := a.skillCreate
		if st == nil {
			return
		}
		nameSig := ui.NewSignal(st.name)
		descSig := ui.NewSignal(st.description)
		errSig := ui.NewSignal(st.err)
		ui.Watch(func() [2]string { a.readAI(); return [2]string{st.name, st.description} }, func(v, _ [2]string) {
			nameSig.Set(v[0])
			descSig.Set(v[1])
		})
		closeDlg := func() { openSig.Set(false) }
		submit := func() {
			name := strings.TrimSpace(nameSig.Peek())
			if name == "" {
				st.err = locales.SkillCreateInvalidName()
				errSig.Set(st.err)
				return
			}
			st.err = ""
			errSig.Set("")
			desc, project := descSig.Peek(), st.project
			ids := a.foundIDs()
			closeDlg()
			if a.BuildPlan != nil {
				a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
					return ops.SkillCreatePlan(name, desc, project, ids, env, agentTitle)
				}, a.proposeThen(a.refreshAIAfter))
			}
		}
		styleDialogPanel(backdrop, panel, 480)
		ui.Column().Children(func() {
			dialogHeader(locales.SkillCreateTitle(), locales.SkillCreateNote(), "skill-create-x", closeDlg)
			ui.Column().Style(style.Padding(16, dialogPadX), style.Gap(12)).Children(func() {
				ui.Column().Style(style.Gap(4)).Children(func() {
					ui.Text(locales.SkillCreateName()).Style(style.FontSize(12), style.FontWeight(500))
					ui.TextInput(nameSig).
						OnChange(func() { st.name = nameSig.Peek() }).
						Placeholder(locales.SkillCreateNamePlaceholder()).
						OnSubmit(submit).Key("skill-create-name").
						Style(style.Height(controlHeight), style.Width(style.Fill))
				})
				ui.Column().Style(style.Gap(4)).Children(func() {
					ui.Text(locales.SkillCreateDesc()).Style(style.FontSize(12), style.FontWeight(500))
					ui.TextInput(descSig).
						OnChange(func() { st.description = descSig.Peek() }).
						Placeholder(locales.SkillCreateDescPlaceholder()).
						OnSubmit(submit).Key("skill-create-desc").
						Style(style.Height(controlHeight), style.Width(style.Fill))
				})
				if len(a.Projects) > 0 {
					dirs := make([]string, len(a.Projects))
					for i, pr := range a.Projects {
						dirs[i] = pr.Dir
					}
					names := projectDisplayNames(dirs, a.Home)
					scopes := append([]string{""}, dirs...)
					labels := append([]string{locales.SkillCatalogScopeUser()}, names...)
					selected := labels[0]
					if idx := slices.Index(scopes, st.project); idx >= 0 {
						selected = labels[idx]
					}
					selSig := ui.NewSignal(selected)
					ui.Column().Style(style.Gap(4)).Children(func() {
						ui.Text(locales.SkillCatalogScope()).Style(style.FontSize(12), style.FontWeight(500))
						styledSelect(selSig, labels).Style(style.Height(controlHeight), style.Width(style.Fill)).OnChange(func() {
							if idx := slices.Index(labels, selSig.Peek()); idx >= 0 {
								st.project = scopes[idx]
							}
						})
					})
				}
				ui.Show(func() bool { return errSig.Get() != "" }, func() {
					ui.Text(errSig).Style(style.FontSize(12), style.TextColor(pal.WarningText))
				})
			})
			dialogFooter(func() {
				ui.Button(locales.Cancel()).Style(style.Height(controlHeight)).OnClick(closeDlg)
				ui.PrimaryButton(locales.SkillCatalogPlan()).Key("skill-create-submit").Style(style.Height(controlHeight)).
					Disabled(func() bool { return strings.TrimSpace(nameSig.Get()) == "" }).OnClick(submit)
			})
		})
	})
}
