package ui

import (
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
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
func (a *App) jspm(p page) {
	tabSig := boundSignal(
		func() int { a.readGeneral(); return a.jspmTab },
		func(v int) { a.jspmTab = v; a.Notify() },
	)
	filterSig := boundSignal(
		func() string { a.readGeneral(); return a.jspmFilter },
		func(v string) { a.jspmFilter = v },
	)
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		a.header(p.title(), p.subtitle())
		a.canvasScroll("jspm-scroll", func() {
			ui.Column().Style(s.Gap(18), s.Padding(22, 28, 24, 28)).Children(func() {
				ui.Dynamic(func() {
					a.readSnap()
					toolHead("pnpm", "npm · pnpm · Yarn", func() {}, locales.JsManagersSubtitle(), func() {
						for _, id := range jsManagers {
							st, _ := a.Snapshot.Tool(id)
							active := inventory.TerminalCopy(st.Installations)
							value, caption := "—", locales.NotInPath()
							dot := pal.TextFaint
							if active >= 0 {
								in := st.Installations[active]
								value, caption = versionText(in.Version), sourceName(in.Source)
								dot = s.Palette.Success
							} else if slices.ContainsFunc(st.Installations, func(in inventory.Installation) bool {
								return in.OnPath == 1 && in.Source.Shim && in.Source.Manager == "corepack"
							}) {
								// Corepack's shim with nothing cached picks the version per project.
								value, caption = locales.JsCorepackShim(), locales.JsShimVersionCaption()
								dot = s.Palette.Success
							}
							stateCard(dot, id, value, caption)
						}
					})
				})
				ui.Row().Style(s.Gap(12), s.Align(s.Center), s.Wrap(narrowReader())).Children(func() {
					toolSegments("jspm-tabs", tabSig, []toolSegment{
						{
							label: locales.JsManagers(),
							count: func() string {
								a.readSnap()
								return strconv.Itoa(a.jsCount())
							},
						},
						{label: locales.GlobalPackages()},
						{label: locales.JsRegistriesCachesTab()},
						{
							label: locales.ProjectsTitle(),
							count: func() string {
								a.readSnap()
								return strconv.Itoa(a.jsProjectCount())
							},
						},
						{label: "PATH"},
					})
					ui.Box().Style(s.Grow(1), s.Height(1))
					ui.Show(func() bool { return tabSig.Get() == 0 }, func() {
						ui.SearchField(filterSig).
							Placeholder(locales.JsFilter()).
							Key("jspm-filter").
							Ref(&a.filterField).
							Style(s.Height(controlHeight), s.Width(200))
					})
				})
				ui.DynamicOn(tabSig.Get, func(tab int) {
					var side func()
					switch tab {
					case 0:
						side = func() {
							ui.Dynamic(func() {
								a.readSnap()
								a.jsUpdates()
								a.jsCorepack()
								a.jsRegistries()
								a.jsCaches()
								a.jsGlobals()
							})
						}
					case 2:
						side = func() {
							ui.Dynamic(func() {
								a.readSnap()
								a.jsCaches()
								a.jsCorepack()
							})
						}
					}
					columns(12, func() {
						switch tab {
						case 0:
							a.jsTable(filterSig)
							ui.Dynamic(func() {
								a.readSnap()
								a.jsBunShortcut()
								if a.corepackInstalled() {
									toolNote(locales.JsCorepackNote())
								}
								a.jsProjects()
							})
						case 1:
							ui.Dynamic(func() {
								a.readSnap()
								a.jsGlobals()
							})
						case 2:
							ui.Dynamic(func() {
								a.readSnap()
								a.jsRegistries()
							})
						case 3:
							ui.Dynamic(func() {
								a.readSnap()
								a.jsProjects()
							})
						case 4:
							ui.Dynamic(func() {
								a.readSnap()
								for _, id := range jsManagers {
									st, _ := a.Snapshot.Tool(id)
									pathCard(id, st.Installations, inventory.TerminalCopy(st.Installations), a.Home)
								}
							})
						}
					}, side)
				})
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

func (a *App) jsTable(filterSig *ui.Signal[string]) {
	ui.Column().Style(islandChromeStyle).Children(func() {
		ui.Row().Style(s.Gap(12), s.Padding(9, 16), s.Align(s.Center)).Children(func() {
			ui.Text(locales.JsColumnManager()).Style(s.Width(172), s.NoShrink(true), s.FontSize(11.5), s.FontWeight(600), s.TextColor(pal.TextFaint), s.SingleLine(true))
			ui.Text(locales.ColumnSource()).Style(s.Width(100), s.NoShrink(true), s.FontSize(11.5), s.FontWeight(600), s.TextColor(pal.TextFaint), s.SingleLine(true))
			ui.Text(locales.ColumnPath()).Style(s.Grow(1), s.MinWidth(0), s.FontSize(11.5), s.FontWeight(600), s.TextColor(pal.TextFaint), s.SingleLine(true))
		})
		ui.Dynamic(func() {
			a.readSnap()
			q := strings.ToLower(strings.TrimSpace(filterSig.Get()))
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
			count := 0
			total := 0
			for _, id := range jsManagers {
				st, checked := a.Snapshot.Tool(id)
				if st.Err != "" {
					cardNote(locales.ToolCheckFailed(id, st.Err))
					continue
				}
				if !checked {
					cardNote(id + " · " + locales.NotChecked())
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
					if q != "" && !strings.Contains(strings.ToLower(text+" "+in.Path+" "+in.Source.Manager), q) {
						continue
					}
					count++
					isActive := i == active || (active < 0 && in.OnPath == 1 && in.Source.Shim && in.Source.Manager == "corepack")
					copyKey := id + "\x00" + in.Path
					row := ui.Row().Key("js-row:"+copyKey+":"+strconv.Itoa(i)).Style(s.Gap(12), s.Padding(12, 16), s.BorderColor(pal.Line), s.Align(s.Center), s.BorderWidth(1, 0, 0, 0))
					row.Children(func() {
						entityTile("brand/"+id, 28)
						ui.Column().Style(s.Width(132), s.NoShrink(true), s.Gap(3)).Children(func() {
							ui.Text(text).Style(s.Font(FontMono), s.FontSize(12), s.SingleLine(true))
							if in.Source.Shim {
								ui.Text(locales.JsCorepackShim()).Style(s.FontSize(11), s.TextColor(pal.TextFaint), s.SingleLine(true))
							}
						})
						ui.Row().Style(s.Width(100), s.NoShrink(true)).Children(func() { sourceBadge(in.Source) })
						ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(5)).Children(func() {
							clipped(tilde(in.Path, a.Home)).Style(s.Font(FontMono), s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
							ui.Row().Style(s.Gap(5), s.Wrap(true), s.Align(s.Center)).Children(func() {
								if in.Default {
									chip(pal.TextFaint, pal.Muted, pal.MonoText, locales.ChipDefault())
								}
								switch {
								case isActive || (in.Source.Shim && in.OnPath == 1):
									chip(s.Palette.Success, pal.SuccessSoft, pal.SuccessText, locales.ChipInPath())
								case in.OnPath > 0 && !in.Source.Shim && !inventory.NeededBySystem(in):
									chip(s.Palette.Warning, pal.WarningSoft, pal.WarningText, locales.ChipDuplicate())
								}
								if inventory.NeededBySystem(in) {
									chip(pal.TextFaint, pal.Muted, pal.MonoText, locales.ChipSystem())
								}
								refs := usedBy[copyKey]
								visibleRefs := refs
								if len(visibleRefs) > 2 {
									visibleRefs = visibleRefs[:2]
								}
								for _, ref := range visibleRefs {
									dir := ref.dir
									pb := ui.ButtonBase().Key("js-used:"+dir).Style(
										s.Direction(s.Horizontal), s.Gap(5), s.Padding(2, 8), s.Radius(10), s.Align(s.Center),
										s.Background(pal.AccentSoft),
										s.Hover(s.Background(Accent.Alpha(0.22))),
										colorFade,
									).Label(ref.name).Tooltip(tilde(dir, a.Home)).OnClick(func() {
										a.router.Push(projectPath(dir))
									})
									pb.Children(func() {
										ui.Box().Style(s.Width(6), s.Height(6), s.Radius(3), s.Background(s.Palette.Accent))
										ui.Text(ref.name).Style(s.FontSize(11), s.TextColor(pal.AccentInk), s.SingleLine(true))
									})
								}
								if extra := len(refs) - len(visibleRefs); extra > 0 {
									moreLabel := "+" + strconv.Itoa(extra)
									ck := copyKey
									popOpen := boundSignal(
										func() bool { a.readGeneral(); return a.jspmUsedByOpen == ck },
										func(v bool) {
											if v {
												a.jspmUsedByOpen = ck
											} else if a.jspmUsedByOpen == ck {
												a.jspmUsedByOpen = ""
											}
											a.Notify()
										},
									)
									more := ui.ButtonBase().Key("js-used-more:"+ck).Style(
										s.Direction(s.Horizontal), s.Gap(4), s.Padding(2, 8), s.Radius(10), s.Align(s.Center),
										s.Background(pal.Muted),
										s.TextColor(s.Palette.TextMuted),
										s.Hover(s.Background(pal.AccentSoft), s.TextColor(pal.AccentInk)),
										s.When(popOpen.Get, s.Background(pal.AccentSoft), s.TextColor(pal.AccentInk)),
										colorFade,
									).Label(locales.ProjectsCountLabel(len(refs))).Tooltip(locales.ProjectsCountLabel(len(refs))).OnClick(func() {
										popOpen.Set(!popOpen.Peek())
									})
									more.Children(func() {
										ui.Text(moreLabel).Style(s.Font(FontMono), s.FontSize(11), s.FontWeight(500), s.SingleLine(true))
									})
									styledPopover(more, popOpen, func() {
										ui.Column().Style(s.Gap(2), s.MinWidth(200), s.MaxWidth(320)).Children(func() {
											ui.Text(locales.ProjectsCountLabel(len(refs))).Style(s.FontSize(11), s.FontWeight(600), s.TextColor(pal.TextFaint), s.Padding(4, 8))
											for _, ref := range refs {
												dir := ref.dir
												item := ui.ButtonBase().Key("js-used-item:"+dir).Style(
													s.Width(s.Fill), s.Radius(7), s.Padding(6, 10), s.Align(s.Center), s.Gap(8),
													s.Hover(s.Background(colorMenuHoverBg)),
													colorFade,
												).Label(ref.name).Tooltip(tilde(dir, a.Home)).OnClick(func() {
													popOpen.Set(false)
													a.router.Push(projectPath(dir))
												})
												item.Children(func() {
													ui.Icon(Icon("folder-git-2")).Style(s.Width(13), s.Height(13), s.TextColor(pal.TextFaint), s.NoShrink(true))
													ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
														clipped(ref.name).Style(s.FontSize(12), s.FontWeight(500), s.TextColor(s.Palette.Text))
														clipped(tilde(dir, a.Home)).Style(s.Font(FontMono), s.FontSize(10.5), s.TextColor(pal.TextFaint))
													})
													ui.Icon(Icon("chevron-right")).Style(s.Width(12), s.Height(12), s.TextColor(pal.TextFaint), s.NoShrink(true))
												})
											}
										})
									})
								}
							})
						})
						a.rowActions(in)
					})
				}
			}
			if count == 0 {
				if total > 0 && q != "" {
					cardNote(locales.JsNoMatches())
				} else {
					cardNote(locales.JsNoManagers())
					ui.Row().Style(s.Padding(0, 14, 12, 14)).Children(func() { a.installPrimary("node") })
				}
			}
			for _, id := range []string{"pnpm", "yarn"} {
				if a.canInstallTool(id) {
					listRowWithTile("brand/"+id, locales.ToolNotInstalled(setupTitle(id)), false, "", func() { a.installToolIconButton(id) })
				}
			}
		})
	})
}

func (a *App) jsBunShortcut() {
	st, ok := a.Snapshot.Tool("bun")
	if !ok || len(st.Installations) == 0 {
		return
	}
	label := locales.JsBunShortcut()
	if i := inventory.TerminalCopy(st.Installations); i >= 0 && st.Installations[i].Version != "" {
		label = "Bun " + versionText(st.Installations[i].Version)
	}
	ui.Row().Key("js-bun-shortcut").Style(s.Gap(12), s.Padding(10, 14), s.Radius(12), s.BorderWidth(1), s.BorderColor(pal.Divider), s.Background(s.Palette.Surface), s.Align(s.Center)).Children(func() {
		entityTile("brand/bun", 28)
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			ui.Text(label).Style(s.FontSize(12.5), s.FontWeight(500), s.SingleLine(true))
			ui.Text(locales.JsBunShortcutCaption()).Style(s.FontSize(11), s.TextColor(pal.TextFaint), s.SingleLine(true))
		})
		ui.Button(locales.JsBunOpen()+" →").Key("js-open-bun").Style(s.Height(rowControlHeight), s.NoShrink(true)).OnClick(func() {
			a.router.Push("/tools/bun")
		})
	})
}

func (a *App) jsCorepack() {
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
	listCard("Corepack", aside, func() {
		if !a.corepackInstalled() {
			cardNote(locales.JsCorepackNotInstalled())
			return
		}
		enabled := a.corepackShims()
		text := locales.JsCorepackDisabled()
		if enabled {
			text = locales.JsCorepackEnabled()
		}
		listRow(locales.JsCorepackToggle(), false, text, func() {
			if corepackBin == "" {
				return
			}
			label := locales.JsCorepackEnableTitle()
			if enabled {
				label = locales.JsCorepackDisableTitle()
			}
			toggleAction("corepack-toggle", func() bool {
				a.readSnap()
				return a.corepackShims()
			}, func(next bool) {
				if plan, err := ops.CorepackPlan(next, corepackBin, a.detect("pnpm")); err == nil {
					a.Propose(plan)
				} else {
					a.planErr = err.Error()
					a.NotifyOps()
					a.Notify()
				}
			}).Label(label).Tooltip(label).Disabled(func() bool {
				a.readOps()
				return a.op.running()
			})
		})
		cardNote(locales.JsCorepackReadOnly())
	})
}

func (a *App) jsRegistries() {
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
	listCard(locales.JsRegistries(), locales.JsRegistriesAside(), func() {
		for _, item := range entries {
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
			listRow(title, mono, caption, func() {
				ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
					if e.reg.HasAuth {
						aiTag(locales.JsRegistryAuth(), pal.InfoSoft, pal.InfoText).Style(s.NoShrink(true))
					}
					if e.reg.File != "" && a.canOpenFile() {
						iconButton("external-link", locales.OpenFile(tilde(e.reg.File, a.Home))).
							OnClick(func() { a.openFile(e.reg.File) })
					}
				})
			})
		}
		if len(entries) == 0 {
			cardNote(locales.JsNoRegistries())
		}
	})
}

func (a *App) jsCaches() {
	candsByID := map[string]cleanup.Candidate{}
	for _, cand := range a.candidates() {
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
	listCard(locales.JsCaches(), "", func() {
		if a.Sizes == nil {
			cardNote(locales.MobileCounting())
			return
		}
		for _, r := range rows {
			row := r
			sizeText := "…"
			if row.known {
				sizeText = formatBytes(row.bytes)
			}
			listRow(cacheName(row.id), false, tilde(row.path, a.Home), func() {
				ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
					ui.Text(sizeText).Style(s.Font(FontMono), s.FontSize(12), s.TextColor(pal.MonoText), s.SingleLine(true))
					if row.cand != nil && a.BuildPlan != nil && ops.Cleans(*row.cand, a.Snapshot) {
						cand := *row.cand
						title := a.candidateTitle(cand)
						iconButton("trash-2", locales.MobileCleanEllipsis()).OnClick(func() {
							snap, target := a.Snapshot, a.dockerTarget()
							a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
								return ops.CleanupPlan([]cleanup.Candidate{cand}, []string{title}, snap, env, target, nil)
							}, a.proposeOrSay)
						})
					}
					if row.path != "" {
						a.pathActions("js-cache:"+row.id, row.path)
					}
				})
			})
		}
		if len(rows) == 0 {
			cardNote(locales.JsCachesEmpty())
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

func (a *App) jsGlobals() {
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
	a.managedGlobalsCard("npm", locales.GlobalPackages(), empty, pkgs, "npm -g")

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
			a.managedGlobalsCard(mgr.id, locales.GlobalPackages(), locales.NoGlobalPackages(), mpkgs, mgr.aside)
		}
	}
}

func (a *App) jsProjects() {
	listCard(locales.JsProjectManagers(), "packageManager · lockfile", func() {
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
			projectRow(projectRowSpec{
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
						aiTag(locales.JsMultipleLocks(), pal.WarningSoft, pal.WarningText)
					} else if hasUnmet {
						chip(s.Palette.Warning, pal.WarningSoft, pal.WarningText, locales.ChipNotReady())
					} else {
						chip(s.Palette.Success, pal.SuccessSoft, pal.SuccessText, locales.ChipReady())
					}
				},
			})
			for _, st := range resolved {
				if !slices.Contains(jsManagers, st.Tool) {
					continue
				}
				if ch, ok := st.Unmet(); ok {
					ui.Box().Style(s.Padding(0, 12, 10, 12)).Children(func() {
						warningRow(locales.JsManagerUnmet(st.Tool, ch.Want))
					})
				} else if st.Downloads {
					ui.Box().Style(s.Padding(0, 12, 10, 12)).Children(func() {
						infoBanner(locales.JsCorepackDownloads(st.Tool, st.Terminal.Version), nil)
					})
				}
			}
		}
		if count == 0 {
			cardNote(locales.NoProjects())
		}
	})
}

func (a *App) jsUpdates() {
	listCard(locales.AvailableTitle(), "", func() {
		if a.JSVersions == nil {
			text := locales.VersionsLoading()
			if a.JSVersionsErr != "" {
				text = locales.VersionsFailed(a.JSVersionsErr)
			}
			cardNote(text)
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
			listRow(p.name+" "+p.latest.Version, true, caption, func() {
				// npm comes with Node; pnpm and Yarn not there install from
				// the managers' table.
				if p.name != "npm" && current != "" {
					st.Tool = p.name
					a.installButton(st, p.latest.Version, p.name+" "+p.latest.Version)
				}
			})
		}
	})
}
