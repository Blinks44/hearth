package ui

import (
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"golang.org/x/mod/semver"

	"github.com/Blinks44/hearth/internal/cleanup"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/projects"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/internal/versions"
	"github.com/Blinks44/hearth/locales"
)

var (
	jsManagers = []string{"npm", "pnpm", "yarn"}
	jsCacheIDs = []string{"npm", "pnpm", "yarn", "yarn-berry", "corepack"}
)

// jsTool reports that the tool id is shown on the package managers page.
func jsTool(id string) bool { return id == "corepack" || slices.Contains(jsManagers, id) }

// jspm shows JavaScript package managers, their local Corepack cache,
// .npmrc registries, caches, and the managers requested by project manifests.
func (a *App) jspm(c *ui.Context, p page) {
	ui.Column(c).Fill().Children(func() {
		a.header(c, p.title(), p.subtitle())
		a.canvasScroll(c, "jspm-scroll", func() {
			ui.Column(c).Gap(18).Padding(22, 28, 24, 28).Children(func() {
				toolHead(c, "pnpm", "npm · pnpm · Yarn", func() {}, locales.JsManagersSubtitle(), func() {
					for _, id := range jsManagers {
						st, _ := a.Snapshot.Tool(id)
						active := inventory.TerminalCopy(st.Installations)
						value, caption := "—", locales.NotInPath()
						dot := Colors(c.Theme()).TextFaint
						if active >= 0 {
							in := st.Installations[active]
							value, caption = versionText(in.Version), sourceName(in.Source)
							dot = c.Theme().Success
						} else if slices.ContainsFunc(st.Installations, func(in inventory.Installation) bool {
							return in.OnPath == 1 && in.Source.Shim && in.Source.Manager == "corepack"
						}) {
							// Corepack's shim with nothing cached picks the version per project.
							value, caption = locales.JsCorepackShim(), locales.JsShimVersionCaption()
							dot = c.Theme().Success
						}
						stateCard(c, dot, id, value, caption)
					}
				})
				toolbar := ui.Row(c).Gap(12).AlignItems(ui.Center)
				if narrow(c) {
					toolbar.Wrap()
				}
				toolbar.Children(func() {
					segments(c, "jspm-tabs", &a.jspmTab, []segment{
						{locales.JsManagers(), strconv.Itoa(a.jsCount())},
						{locales.GlobalPackages(), ""},
						{locales.JsRegistriesCachesTab(), ""},
						{locales.ProjectsTitle(), strconv.Itoa(a.jsProjectCount())},
						{"PATH", ""},
					})
					ui.Box(c).Grow(1).Height(1)
					if a.jspmTab == 0 {
						ui.SearchField(c.Key("jspm-filter"), &a.jspmFilter).Bind(&a.filterField).Placeholder(locales.JsFilter()).Height(controlHeight).Width(200)
					}
				})
				var side func()
				switch a.jspmTab {
				case 0:
					side = func() {
						a.jsUpdates(c)
						a.jsCorepack(c)
						a.jsRegistries(c)
						a.jsCaches(c)
						a.jsGlobals(c)
					}
				case 2:
					side = func() {
						a.jsCaches(c)
						a.jsCorepack(c)
					}
				}
				columns(c, 12, func() {
					switch a.jspmTab {
					case 0:
						a.jsTable(c)
						a.jsBunShortcut(c)
						if a.corepackInstalled() {
							toolNote(c, locales.JsCorepackNote())
						}
						a.jsProjects(c)
					case 1:
						a.jsGlobals(c)
					case 2:
						a.jsRegistries(c)
					case 3:
						a.jsProjects(c)
					case 4:
						for _, id := range jsManagers {
							st, _ := a.Snapshot.Tool(id)
							pathCard(c, id, st.Installations, inventory.TerminalCopy(st.Installations), a.Home)
						}
					}
				}, side)
			})
		})
	})
}

func (a *App) jsCount() int {
	n := 0
	for _, id := range jsManagers {
		st, _ := a.Snapshot.Tool(id)
		// As the table: Corepack's shims are rows, other shims are not.
		for _, in := range st.Installations {
			if !in.Source.Shim || in.Source.Manager == "corepack" {
				n++
			}
		}
	}
	return n
}

func (a *App) jsProjectCount() int {
	n := 0
	for _, p := range a.Projects {
		if labels, _ := jsProjectLabels(p); len(labels) > 0 {
			n++
		}
	}
	return n
}

func jsProjectLabels(p projects.Project) ([]string, int) {
	var labels []string
	locks := 0
	for _, r := range p.Requirements {
		if !slices.Contains(jsManagers, r.Tool) {
			continue
		}
		if r.Key == "packageManager" {
			labels = append(labels, r.Tool+"@"+r.Want)
		}
		if r.File == "package-lock.json" || r.File == "pnpm-lock.yaml" || r.File == "yarn.lock" {
			labels = append(labels, r.File)
			locks++
		}
	}
	return labels, locks
}

type jsProjectRef struct {
	name, dir string
}

func (a *App) jsTable(c *ui.Context) {
	t := c.Theme()
	pal := Colors(t)
	// The projects each copy runs in, as the terminal there picks it.
	usedBy := map[string][]jsProjectRef{}
	for _, p := range a.Projects {
		for _, st := range projects.Resolve(p, a.Snapshot, a.nodeLines()) {
			if st.Terminal != nil && slices.Contains(jsManagers, st.Tool) {
				key := st.Tool + "\x00" + st.Terminal.Path
				if !slices.ContainsFunc(usedBy[key], func(r jsProjectRef) bool { return r.dir == p.Dir }) {
					usedBy[key] = append(usedBy[key], jsProjectRef{name: filepath.Base(p.Dir), dir: p.Dir})
				}
			}
		}
	}
	listCard(c, locales.JsManagers(), "", func() {
		ui.Row(c).Gap(12).Padding(8, 16).Background(t.Background).BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).AlignItems(ui.Center).Children(func() {
			ui.Text(c, locales.JsColumnManager()).Width(172).Shrink(0).FontSize(11).FontWeight(600).TextColor(pal.TextFaint).SingleLine()
			ui.Text(c, locales.ColumnSource()).Width(100).Shrink(0).FontSize(11).FontWeight(600).TextColor(pal.TextFaint).SingleLine()
			ui.Text(c, locales.ColumnPath()).Grow(1).MinWidth(0).FontSize(11).FontWeight(600).TextColor(pal.TextFaint).SingleLine()
		})
		count := 0
		total := 0
		for _, id := range jsManagers {
			st, checked := a.Snapshot.Tool(id)
			if st.Err != "" {
				cardNote(c, locales.ToolCheckFailed(id, st.Err))
				continue
			}
			if !checked {
				cardNote(c, id+" · "+locales.NotChecked())
				continue
			}
			active := inventory.TerminalCopy(st.Installations)
			for i, in := range st.Installations {
				if in.Source.Shim && in.Source.Manager != "corepack" {
					continue
				}
				total++
				text := id + " " + versionText(in.Version)
				if in.Source.Shim {
					text = id
				}
				if q := strings.ToLower(strings.TrimSpace(a.jspmFilter)); q != "" && !strings.Contains(strings.ToLower(text+" "+in.Path+" "+in.Source.Manager), q) {
					continue
				}
				count++
				isActive := i == active || (active < 0 && in.OnPath == 1 && in.Source.Shim && in.Source.Manager == "corepack")
				copyKey := id + "\x00" + in.Path
				row := ui.Row(c.Key("js-row:"+copyKey+":"+strconv.Itoa(i))).Gap(12).Padding(12, 16).BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).AlignItems(ui.Center)
				if isActive {
					row.Background(pal.ActiveRow)
				}
				row.Children(func() {
					entityTile(c, "brand/"+id, 28)
					ui.Column(c).Width(132).Shrink(0).Gap(3).Children(func() {
						ui.Text(c, text).Font(FontMono).FontSize(12).SingleLine()
						if in.Source.Shim {
							ui.Text(c, locales.JsCorepackShim()).FontSize(11).TextColor(pal.TextFaint).SingleLine()
						}
					})
					ui.Row(c).Width(100).Shrink(0).Children(func() { sourceBadge(c, in.Source) })
					ui.Column(c).Grow(1).MinWidth(0).Gap(5).Children(func() {
						clipped(c, tilde(in.Path, a.Home)).Font(FontMono).FontSize(11.5).TextColor(t.TextMuted)
						ui.Row(c).Gap(5).Wrap().AlignItems(ui.Center).Children(func() {
							if in.Default {
								chip(c, pal.TextFaint, pal.Muted, pal.MonoText, locales.ChipDefault())
							}
							switch {
							case isActive || (in.Source.Shim && in.OnPath == 1):
								chip(c, t.Success, pal.SuccessSoft, pal.SuccessText, locales.ChipInPath())
							case in.OnPath > 0 && !in.Source.Shim && !inventory.NeededBySystem(in):
								chip(c, t.Warning, pal.WarningSoft, pal.WarningText, locales.ChipDuplicate())
							}
							if inventory.NeededBySystem(in) {
								chip(c, pal.TextFaint, pal.Muted, pal.MonoText, locales.ChipSystem())
							}
							refs := usedBy[copyKey]
							visibleRefs := refs
							if len(visibleRefs) > 2 {
								visibleRefs = visibleRefs[:2]
							}
							for _, ref := range visibleRefs {
								dir := ref.dir
								pb := ui.ButtonBase(c.Key("js-used:"+dir)).Row().Gap(5).Padding(2, 8).Radius(10).AlignItems(ui.Center).
									Background(pal.AccentSoft).Label(ref.name).Tooltip(tilde(dir, a.Home)).OnClick(func() {
									a.router.Push(projectPath(dir))
								})
								if pb.Hovered() {
									pb.Background(Accent.Alpha(0.22))
								}
								pb.Children(func() {
									ui.Box(c).Size(6, 6).Radius(3).Background(t.Accent)
									ui.Text(c, ref.name).FontSize(11).TextColor(pal.AccentInk).SingleLine()
								})
							}
							if extra := len(refs) - len(visibleRefs); extra > 0 {
								moreLabel := "+" + strconv.Itoa(extra)
								open := a.jspmUsedByOpen == copyKey
								more := ui.ButtonBase(c.Key("js-used-more:"+copyKey)).Row().Gap(4).Padding(2, 8).Radius(10).AlignItems(ui.Center).
									Label(locales.ProjectsCountLabel(len(refs))).Tooltip(locales.ProjectsCountLabel(len(refs))).OnClick(func() {
									if a.jspmUsedByOpen == copyKey {
										a.jspmUsedByOpen = ""
									} else {
										a.jspmUsedByOpen = copyKey
									}
								})
								bg, ink := pal.Muted, t.TextMuted
								if open || more.Hovered() {
									bg, ink = pal.AccentSoft, pal.AccentInk
								}
								more.Background(bg).Children(func() {
									ui.Text(c, moreLabel).Font(FontMono).FontSize(11).FontWeight(500).TextColor(ink).SingleLine()
								})
								if open {
									popOpen := true
									styledPopover(c.Key("js-used-popover:"+copyKey), more, &popOpen, func() {
										ui.Column(c).Gap(2).MinWidth(200).MaxWidth(320).Children(func() {
											ui.Text(c, locales.ProjectsCountLabel(len(refs))).FontSize(11).FontWeight(600).TextColor(pal.TextFaint).Padding(4, 8)
											for _, ref := range refs {
												dir := ref.dir
												item := ui.ButtonBase(c.Key("js-used-item:"+dir)).FillWidth().Radius(6).Padding(6, 8).AlignItems(ui.Center).Gap(8).
													Label(ref.name).Tooltip(tilde(dir, a.Home)).OnClick(func() {
													a.jspmUsedByOpen = ""
													a.router.Push(projectPath(dir))
												})
												if item.Hovered() {
													item.Background(pal.Muted)
												}
												item.Children(func() {
													ui.Icon(c, Icon("folder-git-2")).Size(13, 13).TextColor(pal.TextFaint).Shrink(0)
													ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
														clipped(c, ref.name).FontSize(12).FontWeight(500).TextColor(t.Text)
														clipped(c, tilde(dir, a.Home)).Font(FontMono).FontSize(10.5).TextColor(pal.TextFaint)
													})
													ui.Icon(c, Icon("chevron-right")).Size(12, 12).TextColor(pal.TextFaint).Shrink(0)
												})
											}
										})
									})
									if !popOpen {
										a.jspmUsedByOpen = ""
									}
								}
							}
						})
					})
					a.rowActions(c, in)
				})
			}
		}
		if count == 0 {
			if total > 0 && strings.TrimSpace(a.jspmFilter) != "" {
				cardNote(c, locales.JsNoMatches())
			} else {
				cardNote(c, locales.JsNoManagers())
				ui.Row(c).Padding(0, 14, 12, 14).Children(func() { a.installPrimary(c, "node") })
			}
		}
		for _, id := range []string{"pnpm", "yarn"} {
			if a.canInstallTool(id) {
				listRowWithTile(c.Key("missing:"+id), "brand/"+id, locales.ToolNotInstalled(setupTitle(id)), false, "", func() { a.installToolIconButton(c, id) })
			}
		}
	})
}

func (a *App) jsBunShortcut(c *ui.Context) {
	st, ok := a.Snapshot.Tool("bun")
	if !ok || len(st.Installations) == 0 {
		return
	}
	pal := Colors(c.Theme())
	label := locales.JsBunShortcut()
	if i := inventory.TerminalCopy(st.Installations); i >= 0 && st.Installations[i].Version != "" {
		label = "Bun " + versionText(st.Installations[i].Version)
	}
	ui.Row(c.Key("js-bun-shortcut")).Gap(12).Padding(10, 14).Radius(12).BorderWidth(1).BorderColor(pal.Divider).Background(c.Theme().Surface).AlignItems(ui.Center).Children(func() {
		entityTile(c, "brand/bun", 28)
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			ui.Text(c, label).FontSize(12.5).FontWeight(500).SingleLine()
			ui.Text(c, locales.JsBunShortcutCaption()).FontSize(11).TextColor(pal.TextFaint).SingleLine()
		})
		ui.Button(c.Key("js-open-bun"), locales.JsBunOpen()+" →").Height(rowControlHeight).Shrink(0).OnClick(func() {
			a.router.Push("/tools/bun")
		})
	})
}

func (a *App) jsCorepack(c *ui.Context) {
	st, _ := a.Snapshot.Tool("corepack")
	aside := "—"
	corepackBin := ""
	if i := inventory.TerminalCopy(st.Installations); i >= 0 {
		aside = versionText(st.Installations[i].Version)
		corepackBin = st.Installations[i].Path
	} else if len(st.Installations) > 0 {
		aside = versionText(st.Installations[0].Version)
		corepackBin = st.Installations[0].Path
	}
	listCard(c, "Corepack", aside, func() {
		if !a.corepackInstalled() {
			cardNote(c, locales.JsCorepackNotInstalled())
			return
		}
		enabled := a.corepackShims()
		text := locales.JsCorepackDisabled()
		if enabled {
			text = locales.JsCorepackEnabled()
		}
		listRow(c, locales.JsCorepackToggle(), false, text, func() {
			if corepackBin == "" {
				return
			}
			on := enabled
			label := locales.JsCorepackEnableTitle()
			if enabled {
				label = locales.JsCorepackDisableTitle()
			}
			toggle(c, "corepack-toggle", &on).Label(label).Tooltip(label).Disabled(a.op.running()).OnChange(func() {
				if plan, err := ops.CorepackPlan(on, corepackBin, a.detect("pnpm")); err == nil {
					a.Propose(plan)
				} else {
					a.planErr = err.Error()
				}
			})
		})
		cardNote(c, locales.JsCorepackReadOnly())
	})
}

func (a *App) jsRegistries(c *ui.Context) {
	pal := Colors(c.Theme())
	type entry struct {
		source string
		reg    inventory.NpmRegistry
	}
	var entries []entry
	if npmSt, ok := a.Snapshot.Tool("npm"); ok {
		for _, r := range npmSt.NpmRegistries {
			entries = append(entries, entry{source: locales.JsRegistryGlobal(), reg: r})
		}
	}
	for _, p := range a.Projects {
		for _, r := range p.NpmRegistries {
			entries = append(entries, entry{source: filepath.Base(p.Dir), reg: r})
		}
	}
	listCard(c, locales.JsRegistries(), locales.JsRegistriesAside(), func() {
		for i, item := range entries {
			e := item
			title := e.reg.Scope
			mono := true
			if title == "" {
				title = locales.JsRegistryDefault()
				mono = false
			}
			caption := e.reg.URL
			if e.source != "" {
				caption = e.source + " · " + caption
			}
			listRow(c.Key("npmrc:"+strconv.Itoa(i)+":"+e.source+":"+e.reg.Scope), title, mono, caption, func() {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					if e.reg.HasAuth {
						aiTag(c, locales.JsRegistryAuth(), pal.InfoSoft, pal.InfoText).Shrink(0)
					}
					if e.reg.File != "" && a.canOpenFile() {
						iconButton(c.Key("open-npmrc:"+strconv.Itoa(i)), "external-link", locales.OpenFile(tilde(e.reg.File, a.Home))).
							OnClick(func() { a.openFile(c, e.reg.File) })
					}
				})
			})
		}
		if len(entries) == 0 {
			cardNote(c, locales.JsNoRegistries())
		}
	})
}

func (a *App) jsCaches(c *ui.Context) {
	pal := Colors(c.Theme())
	candsByID := map[string]cleanup.Candidate{}
	for _, cand := range a.candidates(c) {
		if cand.Kind == cleanup.Cache && slices.Contains(jsCacheIDs, cand.ID) {
			candsByID[cand.ID] = cand
		}
	}
	type cacheRow struct {
		id    string
		path  string
		bytes int64
		known bool
		cand  *cleanup.Candidate
	}
	var rows []cacheRow
	if a.Sizes != nil {
		for _, id := range jsCacheIDs {
			for _, cs := range a.Sizes.Caches {
				if cs.ID == id {
					var total int64
					known := false
					for _, p := range cs.AllPaths() {
						if u, ok := a.Sizes.Paths[p]; ok {
							total += u.Bytes
							known = true
						}
					}
					row := cacheRow{id: id, path: cs.Path, bytes: total, known: known}
					if cand, ok := candsByID[id]; ok {
						cd := cand
						row.cand = &cd
					}
					rows = append(rows, row)
					break
				}
			}
		}
	}
	listCard(c, locales.JsCaches(), "", func() {
		if a.Sizes == nil {
			cardNote(c, locales.MobileCounting())
			return
		}
		for _, r := range rows {
			row := r
			sizeText := "…"
			if row.known {
				sizeText = formatBytes(row.bytes)
			}
			listRow(c.Key("js-cache:"+row.id), cacheName(row.id), false, tilde(row.path, a.Home), func() {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					ui.Text(c, sizeText).Font(FontMono).FontSize(12).TextColor(pal.MonoText).SingleLine()
					if row.cand != nil && a.BuildPlan != nil && ops.Cleans(*row.cand, a.Snapshot) {
						cand := *row.cand
						title := a.candidateTitle(cand)
						iconButton(c.Key("clean-js-cache:"+row.id), "trash-2", locales.MobileCleanEllipsis()).OnClick(func() {
							snap, target := a.Snapshot, a.dockerTarget()
							a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
								return ops.CleanupPlan([]cleanup.Candidate{cand}, []string{title}, snap, env, target, nil)
							}, a.proposeOrSay)
						})
					}
					if row.path != "" {
						a.pathActions(c, "js-cache:"+row.id, row.path)
					}
				})
			})
		}
		if len(rows) == 0 {
			cardNote(c, locales.JsCachesEmpty())
		}
	})
}

// corepackShims reports Corepack's shims on the terminal's PATH.
func (a *App) corepackShims() bool {
	for _, id := range jsManagers {
		ts, _ := a.Snapshot.Tool(id)
		for _, in := range ts.Installations {
			if in.Source.Manager == "corepack" && in.Source.Shim && in.OnPath > 0 {
				return true
			}
		}
	}
	return false
}

// corepackInstalled reports Corepack itself or its shims: since Node 25 it
// comes separately, with npm install -g corepack.
func (a *App) corepackInstalled() bool {
	st, _ := a.Snapshot.Tool("corepack")
	return len(st.Installations) > 0 || a.corepackShims()
}

func (a *App) jsGlobals(c *ui.Context) {
	st, _ := a.Snapshot.Tool("npm")
	var pkgs []inventory.Package
	empty := locales.JsNpmMissing()
	if i := inventory.TerminalCopy(st.Installations); i >= 0 {
		node, _ := a.Snapshot.Tool("node")
		version := ""
		if n := inventory.TerminalCopy(node.Installations); n >= 0 {
			version = node.Installations[n].Version
		}
		pkgs, empty = userPackages(st.Installations[i].Packages, version), locales.NoGlobalPackages()
	}
	a.managedGlobalsCard(c, "npm", locales.GlobalPackages(), empty, pkgs, "npm -g")

	for _, mgr := range []struct{ id, aside string }{{"pnpm", "pnpm -g"}, {"yarn", "yarn global"}} {
		mst, _ := a.Snapshot.Tool(mgr.id)
		var mpkgs []inventory.Package
		if i := inventory.TerminalCopy(mst.Installations); i >= 0 {
			mpkgs = mst.Installations[i].Packages
		} else {
			for _, in := range mst.Installations {
				if len(in.Packages) > 0 {
					mpkgs = in.Packages
					break
				}
			}
		}
		if len(mst.Installations) > 0 || len(mpkgs) > 0 {
			a.managedGlobalsCard(c, mgr.id, locales.GlobalPackages(), locales.NoGlobalPackages(), mpkgs, mgr.aside)
		}
	}
}

func (a *App) jsProjects(c *ui.Context) {
	t := c.Theme()
	pal := Colors(t)
	listCard(c, locales.JsProjectManagers(), "packageManager · lockfile", func() {
		count := 0
		for _, p := range a.Projects {
			labels, locks := jsProjectLabels(p)
			if len(labels) == 0 {
				continue
			}
			count++
			dir := p.Dir
			text := strings.Join(labels, " · ")
			resolved := projects.Resolve(p, a.Snapshot, a.nodeLines())
			hasUnmet := false
			for _, st := range resolved {
				if slices.Contains(jsManagers, st.Tool) {
					if _, ok := st.Unmet(); ok {
						hasUnmet = true
					}
				}
			}
			projectRow(c, projectRowSpec{
				key:         "js-proj:" + dir,
				iconKey:     jsProjectIconKey(p),
				name:        filepath.Base(dir),
				subtitle:    text,
				actionLabel: locales.Details(),
				showChevron: true,
				onClick: func() {
					a.router.Push(projectPath(dir))
				},
				end: func() {
					if locks > 1 {
						aiTag(c, locales.JsMultipleLocks(), pal.WarningSoft, pal.WarningText)
					} else if hasUnmet {
						chip(c, t.Warning, pal.WarningSoft, pal.WarningText, locales.ChipNotReady())
					} else {
						chip(c, t.Success, pal.SuccessSoft, pal.SuccessText, locales.ChipReady())
					}
				},
			})
			for _, st := range resolved {
				if !slices.Contains(jsManagers, st.Tool) {
					continue
				}
				if ch, ok := st.Unmet(); ok {
					ui.Box(c).Padding(0, 12, 10, 12).Children(func() {
						warningRow(c, locales.JsManagerUnmet(st.Tool, ch.Want))
					})
				} else if st.Downloads {
					ui.Box(c).Padding(0, 12, 10, 12).Children(func() {
						infoBanner(c, locales.JsCorepackDownloads(st.Tool, st.Terminal.Version), nil)
					})
				}
			}
		}
		if count == 0 {
			cardNote(c, locales.NoProjects())
		}
	})
}

func (a *App) jsUpdates(c *ui.Context) {
	listCard(c, locales.AvailableTitle(), "", func() {
		if a.JSVersions == nil {
			text := locales.VersionsLoading()
			if a.JSVersionsErr != "" {
				text = locales.VersionsFailed(a.JSVersionsErr)
			}
			cardNote(c, text)
			return
		}
		for _, p := range []struct {
			name   string
			latest versions.Latest
		}{{"npm", a.JSVersions.Npm}, {"pnpm", a.JSVersions.Pnpm}, {"yarn", a.JSVersions.Yarn}} {
			st, _ := a.Snapshot.Tool(p.name)
			current := ""
			if i := inventory.TerminalCopy(st.Installations); i >= 0 {
				current = st.Installations[i].Version
			}
			caption := locales.ChannelStable()
			if current == p.latest.Version {
				caption = locales.NoteInstalled()
			} else if current != "" && semver.Compare("v"+current, "v"+p.latest.Version) < 0 {
				caption = locales.NoteUpdateFor(versionText(current))
			}
			listRow(c, p.name+" "+p.latest.Version, true, caption, func() {
				// npm comes with Node; pnpm and Yarn not there install from
				// the managers' table.
				if p.name != "npm" && current != "" {
					st.Tool = p.name
					a.installButton(c, st, p.latest.Version, p.name+" "+p.latest.Version)
				}
			})
		}
	})
}
