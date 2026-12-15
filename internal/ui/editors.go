package ui

import (
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/cleanup"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/locales"
)

// editorsPage is the page of code editors and IDEs.
const editorsPage = "/tools/editors"

// editorRow is a row of the editors table: the command, the extensions,
// their old versions or the caches. A command row says whether it is on
// the PATH; the others the space their path takes.
type editorRow struct {
	name, about  string
	command      bool
	onPath       bool
	stale        bool
	jetbrainsOld bool
	path         string
	paths        []string
	installed    []string
	addPath      *inventory.Editor
}

// editorsState is what the editors detector found; empty before a scan.
func (a *App) editorsState() inventory.EditorsState {
	if st, _ := a.Snapshot.Tool("editors"); st.Editors != nil {
		return *st.Editors
	}
	return inventory.EditorsState{}
}

// editorSize is the space the last count found at the row's paths.
func (a *App) editorSize(r editorRow) (int64, bool) {
	if r.command {
		return 0, false
	}
	paths := r.paths
	if r.path != "" {
		paths = append(paths, r.path)
	}
	var total int64
	for _, p := range paths {
		size, ok := a.pathSize(p)
		if !ok {
			return 0, false
		}
		total += size
	}
	return total, len(paths) > 0
}

// editorTitle is a group's title: the editor, its version, and Toolbox
// when it installed it.
func editorTitle(e inventory.Editor) string {
	parts := []string{strings.TrimSpace(e.Name + " " + e.Version)}
	if e.Toolbox {
		parts = append(parts, "Toolbox")
	}
	if e.App == "" && e.ID != "nvim" {
		parts = append(parts, locales.EditorsNoApp())
	}
	return strings.Join(parts, " · ")
}

// editorRows are an editor's rows.
func (a *App) editorRows(e inventory.Editor, all []inventory.Editor) []editorRow {
	var rows []editorRow
	cmd := editorRow{
		name:    locales.EditorsCommand(e.Command),
		command: true,
		onPath:  e.CommandPath != "" && !e.CommandStale,
		stale:   e.CommandStale,
		path:    e.CommandPath,
	}
	if (e.CommandPath == "" || e.CommandStale) && e.CommandSource != "" {
		ed := e
		cmd.addPath = &ed
	}
	switch {
	case e.CommandStale && e.CommandPath != "":
		about := locales.EditorsCommandStale() + " · " + tilde(e.CommandPath, a.Home)
		if e.CommandReal != "" && e.CommandReal != e.CommandPath {
			about += " → " + tilde(e.CommandReal, a.Home)
		}
		cmd.about = about
	case e.CommandPath != "" && strings.Contains(e.CommandPath, "Toolbox"):
		cmd.about = locales.EditorsToolboxScript()
	case e.CommandPath != "" && e.App != "" && strings.HasPrefix(e.CommandReal, e.App+string(filepath.Separator)) && e.CommandReal != e.CommandPath:
		target := tilde(e.CommandReal, a.Home)
		if strings.HasSuffix(e.App, ".app") {
			target = filepath.Base(e.App)
		}
		cmd.about = tilde(e.CommandPath, a.Home) + " → " + target
	case e.CommandPath != "":
		cmd.about = tilde(e.CommandPath, a.Home)
	case e.Toolbox:
		cmd.about = locales.EditorsNotOnPath() + " · " + locales.EditorsFromToolbox()
	default:
		cmd.about = locales.EditorsNotOnPath() + " · " + locales.EditorsFromApp(e.Name)
	}
	rows = append(rows, cmd)
	if e.Extensions != "" {
		about := []string{tilde(e.Extensions, a.Home)}
		if e.Config != "" {
			about = []string{locales.EditorsConfig(e.Config)}
		}
		// Extensions shared with VS Code, the one others are made of.
		for _, o := range all {
			if o.ID != "vscode" || e.ID == "vscode" || e.Config != "" || e.ID == "zed" || e.ID == "nvim" || e.ID == "sublime" {
				continue
			}
			shared := 0
			for _, id := range e.Installed {
				if slices.Contains(o.Installed, id) {
					shared++
				}
			}
			if shared > 0 {
				about = append(about, locales.EditorsAlsoIn(shared, o.Name))
			}
		}
		name := locales.EditorsExtensions(len(e.Installed))
		if e.Config != "" || e.ID == "nvim" || e.ID == "sublime" {
			name = locales.EditorsPlugins(len(e.Installed))
		}
		rows = append(rows, editorRow{name: name, about: strings.Join(about, " · "), path: e.Extensions, installed: e.Installed})
	}
	if len(e.Superseded) > 0 {
		var names []string
		for _, p := range e.Superseded {
			names = append(names, filepath.Base(p))
		}
		preview := strings.Join(names, ", ")
		if len(names) > 2 {
			preview = strings.Join(names[:2], ", ") + " (+" + strconv.Itoa(len(names)-2) + ")"
		}
		rows = append(rows, editorRow{
			name:  locales.EditorsOld(),
			about: locales.EditorsOldAbout() + " · " + locales.EditorsFolders(len(e.Superseded)) + " · " + preview,
			paths: e.Superseded,
		})
	}
	if jbOld := a.editorOldJetBrainsPaths(e, all); len(jbOld) > 0 {
		var names []string
		seen := map[string]bool{}
		for _, p := range jbOld {
			base := filepath.Base(p)
			if !seen[base] {
				seen[base] = true
				names = append(names, base)
			}
		}
		preview := strings.Join(names, ", ")
		if len(names) > 2 {
			preview = strings.Join(names[:2], ", ") + " (+" + strconv.Itoa(len(names)-2) + ")"
		}
		rows = append(rows, editorRow{
			name:         locales.EditorsOldVersions(),
			about:        locales.EditorsOldAbout() + " · " + locales.EditorsFolders(len(jbOld)) + " · " + preview,
			paths:        jbOld,
			jetbrainsOld: true,
		})
	}
	if e.Caches != "" {
		rows = append(rows, editorRow{name: locales.EditorsIndexCache(), about: tilde(filepath.Dir(e.Caches), a.Home) + " · " + locales.EditorsRestorable(), path: e.Caches})
	}
	return rows
}

// jetbrainsDataVersion extracts the product prefix and numeric version parts
// from a JetBrains versioned data folder name (e.g. "PhpStorm2026.10" -> "PhpStorm", [2026, 10]).
func jetbrainsDataVersion(name string) (string, []int) {
	prefix := strings.TrimRight(name, "0123456789.")
	suffix := name[len(prefix):]
	if prefix == "" || suffix == "" || !strings.Contains(suffix, ".") || suffix[0] < '0' || suffix[0] > '9' {
		return "", nil
	}
	var parts []int
	for seg := range strings.SplitSeq(suffix, ".") {
		if seg == "" {
			return "", nil
		}
		n, err := strconv.Atoi(seg)
		if err != nil {
			return "", nil
		}
		parts = append(parts, n)
	}
	return prefix, parts
}

// editorOldJetBrainsPaths returns jetbrains-old cache paths belonging to e's
// JetBrains product, attached once to the newest installed entry of that product.
func (a *App) editorOldJetBrainsPaths(e inventory.Editor, all []inventory.Editor) []string {
	if e.Config == "" || a.Sizes == nil {
		return nil
	}
	prefix, _ := jetbrainsDataVersion(e.Config)
	if prefix == "" {
		return nil
	}
	bestIdx := -1
	var bestVer []int
	for i, other := range all {
		otherPrefix, otherVer := jetbrainsDataVersion(other.Config)
		if otherPrefix == "" || !strings.EqualFold(otherPrefix, prefix) {
			continue
		}
		if bestIdx < 0 || slices.Compare(otherVer, bestVer) > 0 {
			bestIdx, bestVer = i, otherVer
		}
	}
	if bestIdx < 0 || all[bestIdx].ID != e.ID || all[bestIdx].Config != e.Config || all[bestIdx].App != e.App {
		return nil
	}
	var out []string
	for _, cache := range a.Sizes.Caches {
		if cache.ID != "jetbrains-old" {
			continue
		}
		for _, p := range cache.AllPaths() {
			if pPrefix, _ := jetbrainsDataVersion(filepath.Base(p)); strings.EqualFold(pPrefix, prefix) {
				out = append(out, p)
			}
		}
	}
	return out
}

func (a *App) editorsView(p page) {
	tabSig := boundSignal(
		func() int { a.readGeneral(); return a.editorsTab },
		func(v int) { a.editorsTab = v; a.Notify() },
	)
	filterSig := boundSignal(
		func() string { a.readGeneral(); return a.editorsFilter },
		func(v string) { a.editorsFilter = v; a.Notify() },
	)
	isNarrow := narrowReader()

	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
		ui.DynamicOn(func() string {
			a.readSnap()
			a.readGeneral()
			eds := a.editorsState().Editors
			var size int64
			counted := true
			for _, e := range eds {
				for _, r := range a.editorRows(e, eds) {
					if r.command {
						continue
					}
					sz, ok := a.editorSize(r)
					size += sz
					counted = counted && ok
				}
			}
			sub := p.subtitle()
			if counted && size > 0 {
				sub += " · " + formatBytes(size)
			}
			return sub
		}, func(sub string) {
			a.headerWith(p.title(), sub, headerExtras{
				help: func() {
					helpSection(locales.EditorsUntouched(), "", true, func() {
						helpRow(locales.EditorsSettings(), locales.EditorsSettingsCaption(), true)
						helpRow(locales.EditorsOwnExtensions(), locales.EditorsOwnExtensionsCaption(), false)
						helpRow(locales.EditorsAccounts(), locales.EditorsAccountsCaption(), false)
					})
				},
			})
		})
		ui.Column().Style(style.NoShrink(true), style.Padding(20, 28, 10, 28)).Children(func() {
			ui.Row().Style(style.Gap(10), style.Align(style.Center), style.Wrap(isNarrow)).Children(func() {
				toolSegments("editors-tabs", tabSig, []toolSegment{
					{
						label: locales.TabAll(),
						count: func() string {
							a.readSnap()
							return strconv.Itoa(len(a.editorsState().Editors))
						},
					},
					{
						label: locales.EditorsExtensionsCard(),
						count: func() string {
							a.readSnap()
							n := 0
							for _, e := range a.editorsState().Editors {
								n += len(e.Installed)
							}
							return strconv.Itoa(n)
						},
					},
					{
						label: locales.EditorsCommands(),
						count: func() string {
							a.readSnap()
							return strconv.Itoa(len(a.editorsState().Editors))
						},
					},
				})
				ui.Box().Style(style.Grow(1), style.Height(1))
				ui.SearchField(filterSig).Placeholder(locales.EditorsFilterPlaceholder()).
					Key("editors-filter").Ref(&a.filterField).Style(style.Height(controlHeight), style.Width(264))
			})
		})
		a.canvasScroll("editors-scroll", func() {
			ui.Column().Style(style.Gap(18), style.Padding(4, 28, 24, 28)).Children(func() {
				ui.Dynamic(func() {
					a.readSnap()
					a.readGeneral()
					a.readOps()
					eds := a.editorsState().Editors
					mainContent := func() {
						switch {
						case a.Snapshot == nil:
							if a.Scanning {
								toolNote(locales.Checking())
							} else {
								toolNote(locales.NotChecked())
							}
						case len(eds) == 0:
							toolNote(locales.EditorsNone())
						default:
							a.editorsTable(eds)
						}
					}
					if a.editorsHasHints(eds) {
						columns(12, mainContent, func() {
							a.editorsHints(eds)
						})
					} else {
						ui.Column().Style(style.Gap(12)).Children(mainContent)
					}
				})
			})
		})
	})
}

// editorsTable is an editor's group each, its rows of the chosen tab,
// filtered by the editor's name, command, or installed extension IDs.
func (a *App) editorsTable(eds []inventory.Editor) {
	c := ui.Current()
	filter := strings.ToLower(strings.TrimSpace(a.editorsFilter))
	cands := a.candidates()
	shown := 0
	type editorGroup struct {
		ed            inventory.Editor
		editorMatch   bool
		extMatches    []string
		rows          []editorRow
		size          int64
		rowCleanCands []*cleanup.Candidate
	}
	var groups []editorGroup
	hasExtraAction := false
	for _, e := range eds {
		ed := e
		editorMatch := filter == "" || strings.Contains(strings.ToLower(ed.Name+" "+ed.Command), filter)
		var extMatches []string
		if filter != "" {
			for _, id := range ed.Installed {
				if strings.Contains(strings.ToLower(id), filter) {
					extMatches = append(extMatches, id)
				}
			}
		}
		if !editorMatch && len(extMatches) == 0 {
			continue
		}
		rows := slices.DeleteFunc(a.editorRows(ed, eds), func(r editorRow) bool {
			return a.editorsTab == 1 && r.command || a.editorsTab == 2 && !r.command
		})
		if len(rows) == 0 {
			continue
		}
		var size int64
		rowCleanCands := make([]*cleanup.Candidate, len(rows))
		for idx, r := range rows {
			s, ok := a.editorSize(r)
			if ok {
				size += s
			}
			if a.BuildPlan != nil {
				if r.addPath != nil {
					hasExtraAction = true
				}
				if r.jetbrainsOld && len(r.paths) > 0 {
					cand := cleanup.Candidate{
						Kind:    cleanup.Cache,
						ID:      "jetbrains-old",
						Paths:   r.paths,
						Usage:   inventory.Usage{Bytes: s},
						Known:   ok,
						Reasons: []cleanup.Reason{cleanup.Superseded},
					}
					if ops.Cleans(cand, a.Snapshot) {
						rowCleanCands[idx] = &cand
						hasExtraAction = true
					}
					continue
				}
				for i := range cands {
					cd := cands[i]
					if len(r.paths) > 0 && cd.Kind == cleanup.OldExtensions && slices.Equal(cd.Paths, r.paths) && ops.Cleans(cd, a.Snapshot) {
						rowCleanCands[idx] = &cands[i]
						hasExtraAction = true
						break
					}
					if r.path != "" && r.path == ed.Caches && cd.Kind == cleanup.Cache && len(cd.Paths) == 1 && cd.Paths[0] == r.path && ops.Cleans(cd, a.Snapshot) {
						rowCleanCands[idx] = &cands[i]
						hasExtraAction = true
						break
					}
				}
			}
		}
		groups = append(groups, editorGroup{
			ed:            ed,
			editorMatch:   editorMatch,
			extMatches:    extMatches,
			rows:          rows,
			size:          size,
			rowCleanCands: rowCleanCands,
		})
	}
	actionSlotW := float32(0)
	if a.Shell != nil {
		actionSlotW += 50
	}
	if hasExtraAction {
		if actionSlotW > 0 {
			actionSlotW += 2
		}
		actionSlotW += 24
	}
	ui.Column().Style(style.Gap(12)).Children(func() {
		for _, g := range groups {
			ed := g.ed
			editorMatch := g.editorMatch
			extMatches := g.extMatches
			rows := g.rows
			size := g.size
			rowCleanCands := g.rowCleanCands
			titledGroupIsland("editor-group:"+ed.ID, func() {
				editorIconTile(ed, 20)
			}, editorTitle(ed), func() {
				if ed.ConfigFile != "" && a.canOpenFile() {
					cfgPath := ed.ConfigFile
					cfgLabel := filepath.Base(cfgPath)
					ui.ButtonBase().Key("open-cfg:"+ed.ID).Style(
						style.Direction(style.Horizontal), style.Gap(4), style.Padding(2, 6),
						style.Radius(5), style.Align(style.Center), style.NoShrink(true),
						style.Hover(style.Background(pal.Muted)), colorFade,
					).Label(locales.OpenFile(cfgLabel)).Tooltip(tilde(cfgPath, a.Home)).OnClick(func() {
						a.openFile(cfgPath)
					}).Children(func() {
						ui.Text(cfgLabel+" ↗").Style(style.Font(FontMono), style.FontSize(11), style.TextColor(Accent), style.SingleLine(true))
					})
				}
				if size > 0 {
					ui.Text(formatBytes(size)).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint), style.NoShrink(true), style.SingleLine(true))
					if actionSlotW > 0 {
						ui.Box().Style(style.Width(actionSlotW+15), style.NoShrink(true))
					}
				}
			}, func() {
				for idx, r := range rows {
					row := r
					right := "…"
					switch sz, ok := a.editorSize(row); {
					case row.command && row.onPath:
						right = locales.EditorsOnPath()
					case row.command && row.stale:
						right = locales.EditorsCommandStale()
					case row.command:
						right = locales.EditorsNo()
					case ok:
						right = formatBytes(sz)
					}
					rowKey := ed.ID + ":" + row.name
					expandKey := ""
					if len(row.installed) > 0 {
						expandKey = "ext:" + ed.ID
					} else if len(row.paths) > 0 {
						expandKey = "old:" + ed.ID
					}
					autoExpand := len(row.installed) > 0 && !editorMatch && len(extMatches) > 0
					expandedInit := autoExpand || (expandKey != "" && a.editorsExpanded[expandKey])
					expandedSig := ui.NewSignal(expandedInit)
					canToggle := expandKey != "" && !autoExpand
					cleanCand := rowCleanCands[idx]

					var rowEl ui.Element
					if canToggle {
						rowEl = ui.ButtonBase().Key(rowKey).Style(
							style.Direction(style.Horizontal), style.Gap(10), style.Padding(6, 16),
							style.MinHeight(44), style.Align(style.Center),
							style.Hover(style.Background(pal.RowHover)), colorFade,
						).Label(func() string {
							toggleLabel := locales.EditorsShowList()
							if expandedSig.Get() {
								toggleLabel = locales.EditorsHideList()
							}
							return row.name + " · " + toggleLabel
						}).OnClick(func() {
							if a.editorsExpanded == nil {
								a.editorsExpanded = map[string]bool{}
							}
							next := !expandedSig.Peek()
							a.editorsExpanded[expandKey] = next
							expandedSig.Set(next)
						})
					} else {
						rowEl = ui.Row().Key(rowKey).Style(style.Gap(10), style.Padding(6, 16), style.MinHeight(44), style.Align(style.Center))
					}
					if idx > 0 {
						rowEl.Style(style.BorderWidth(1, 0, 0, 0), style.BorderColor(pal.Line))
					}
					rowEl.Children(func() {
						ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
							if expandKey != "" {
								ui.Row().Style(style.Gap(5), style.Align(style.Center), style.MinWidth(0)).Children(func() {
									clipped(row.name).Style(style.FontSize(13), style.Shrink(1))
									ui.Box().Style(
										style.Width(13), style.Height(13), style.NoShrink(true),
										style.Align(style.Center), style.Justify(style.Center),
										style.Rotate(func() float32 {
											if expandedSig.Get() {
												return 90
											}
											return 0
										}),
										ui.Animate(&ui.Transition{Pose: true, Animation: ui.Animation{Duration: 160 * time.Millisecond}}),
									).Children(func() {
										ui.Icon(Icon("chevron-right")).Style(style.Width(13), style.Height(13), style.TextColor(pal.TextFaint))
									})
								})
							} else {
								clipped(row.name).Style(style.FontSize(13))
							}
							clipped(row.about).Style(style.FontSize(10.5), style.TextColor(pal.TextFaint))
						})
						if row.command && row.stale {
							if row.addPath != nil && a.BuildPlan != nil {
								targetEd := *row.addPath
								ui.ButtonBase().Key("stale-pill:"+ed.ID).Style(
									style.Direction(style.Horizontal), style.Gap(5), style.Padding(2, 7),
									style.Radius(5), style.Align(style.Center), style.NoShrink(true),
									style.Background(pal.WarningSoft),
									style.Hover(style.Background(style.Palette.Warning.Alpha(0.22))),
									colorFade,
								).Label(locales.EditorsCommandStale()).Tooltip(locales.EditorsUpdateCli()).
									OnClick(func() {
										a.addEditorToPath(targetEd)
									}).Children(func() {
									ui.Text(right).Style(style.FontSize(10.5), style.FontWeight(500), style.TextColor(pal.WarningText), style.SingleLine(true))
								})
							} else {
								aiTag(right, pal.WarningSoft, pal.WarningText).Style(style.NoShrink(true))
							}
						} else {
							ui.Text(right).Style(style.Font(FontMono), style.FontSize(12), style.NoShrink(true), style.SingleLine(true))
						}
						if actionSlotW > 0 {
							ui.Row().Style(style.Gap(2), style.Align(style.Center), style.NoShrink(true)).Children(func() {
								a.pathActions(rowKey, row.path)
								if hasExtraAction {
									switch {
									case row.addPath != nil && a.BuildPlan != nil:
										targetEd := *row.addPath
										iconName, btnLabel := "download", locales.EditorsInstallCli()
										if row.stale {
											iconName, btnLabel = "refresh-cw", locales.EditorsUpdateCli()
										}
										ui.ButtonBase().Key("add-path:"+ed.ID).Style(
											style.Width(24), style.Height(24), style.NoShrink(true),
											style.Radius(6), style.Align(style.Center), style.Justify(style.Center),
											style.Background(pal.AccentSoft),
											style.Hover(style.Background(Accent.Alpha(0.22))),
											colorFade,
										).Label(btnLabel).Tooltip(btnLabel).OnClick(func() {
											a.addEditorToPath(targetEd)
										}).Children(func() {
											ui.Icon(Icon(iconName)).Style(style.Width(14), style.Height(14), style.TextColor(Accent))
										})
									case cleanCand != nil:
										cand := *cleanCand
										title := a.candidateTitle(cand)
										hoverDangerIconButton("trash-2", locales.RemoveEllipsis(), func() {
											snap, target := a.Snapshot, a.dockerTarget()
											a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
												return ops.CleanupPlan([]cleanup.Candidate{cand}, []string{title}, snap, env, target, nil)
											}, a.proposeOrSay)
										})
									default:
										ui.Box().Style(style.Width(24), style.Height(24), style.NoShrink(true))
									}
								}
							})
						}
					})
					if len(row.installed) > 0 {
						ui.Show(expandedSig.Get, func() {
							list := slices.Clone(row.installed)
							filtered := !editorMatch && len(extMatches) > 0
							if filtered {
								list = extMatches
							}
							ui.Column().Key("ext-list:"+ed.ID).Style(style.Gap(8), style.Padding(10, 16, 12, 16), style.Background(style.Palette.Background), style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0)).Children(func() {
								a.containScroll("ext-scroll:"+ed.ID, ui.ScrollView().Key("ext-scroll:"+ed.ID)).Style(style.MaxHeight(220), style.Width(style.Fill)).Children(func() {
									ui.Row().Style(style.Wrap(true), style.Gap(6), style.Width(style.Fill)).Children(func() {
										for _, id := range list {
											ui.Box().Style(style.Padding(3, 8), style.Radius(6), style.Background(pal.Subtle), style.BorderWidth(1), style.BorderColor(pal.Line), style.MaxWidth(260)).Children(func() {
												clipped(id).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.MonoText))
											})
										}
									})
								})
								ui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
									if filtered {
										ui.Text(strconv.Itoa(len(list))+" / "+strconv.Itoa(len(row.installed))).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint))
									}
									ui.Box().Style(style.Grow(1), style.Height(1))
									ui.ButtonBase().Key("copy-ext:"+ed.ID).Style(
										style.Direction(style.Horizontal), style.Gap(5), style.Padding(3, 8),
										style.Radius(6), style.Align(style.Center), style.NoShrink(true),
										style.Hover(style.Background(pal.Muted)), colorFade,
									).Label(locales.EditorsCopyList()).OnClick(func() {
										c.WriteClipboard(strings.Join(list, "\n"))
										c.Toast(locales.EditorsListCopied())
									}).Children(func() {
										ui.Icon(Icon("copy")).Style(style.Width(12), style.Height(12), style.TextColor(style.Palette.TextMuted))
										ui.Text(locales.EditorsCopyList()).Style(style.FontSize(11.5), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
									})
								})
							})
						})
					}
					if len(row.paths) > 0 {
						ui.Show(expandedSig.Get, func() {
							ui.Column().Key("old-list:"+ed.ID).Style(style.Gap(4), style.Padding(8, 16, 10, 16), style.Background(pal.Subtle), style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0)).Children(func() {
								for _, p := range row.paths {
									dir := p
									label := filepath.Base(dir)
									if row.jetbrainsOld {
										label = tilde(dir, a.Home)
									}
									ui.Row().Key("old:"+dir).Style(style.Gap(8), style.Align(style.Center)).Children(func() {
										clipped(label).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.MonoText), style.Grow(1), style.MinWidth(0))
										if row.jetbrainsOld {
											if sz, ok := a.pathSize(dir); ok && sz > 0 {
												ui.Text(formatBytes(sz)).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint), style.NoShrink(true), style.SingleLine(true))
											}
										}
										a.pathActions("old:"+dir, dir)
									})
								}
							})
						})
					}
				}
			})
			shown += len(rows)
		}
		if shown == 0 {
			groupIsland("editors-none", func() {
				cardNote(locales.NothingMatches())
			})
		}
	})
}

// editorsHasHints reports whether the Editors side panel has actionable hints
// (missing or stale CLI commands, removable old extensions, or JetBrains caches/old versions).
func (a *App) editorsHasHints(eds []inventory.Editor) bool {
	for _, e := range eds {
		if e.App != "" && (e.CommandPath == "" || e.CommandStale) {
			return true
		}
	}
	for _, cand := range a.candidates() {
		if cand.Kind == cleanup.OldExtensions || (cand.Kind == cleanup.Cache && (cand.ID == "jetbrains" || cand.ID == "jetbrains-old")) {
			return true
		}
	}
	return false
}

// editorsHints are the editors' commands missing or stale on PATH, their
// extensions' old versions, old JetBrains IDE versions, and the way to Cleanup.
func (a *App) editorsHints(eds []inventory.Editor) {
	var old, oldJB int64
	cleanable := false
	for _, cand := range a.candidates() {
		if cand.Kind == cleanup.OldExtensions {
			old += cand.Frees()
		}
		if cand.Kind == cleanup.Cache && cand.ID == "jetbrains-old" {
			oldJB += cand.Frees()
		}
		if cand.Kind == cleanup.OldExtensions || (cand.Kind == cleanup.Cache && (cand.ID == "jetbrains" || cand.ID == "jetbrains-old")) {
			cleanable = true
		}
	}
	listCard(locales.EditorsHints(), "", func() {
		shown := 0
		for _, e := range eds {
			if e.App != "" && (e.CommandPath == "" || e.CommandStale) {
				ed := e
				title := locales.EditorsNoCommand(ed.Name)
				caption := locales.EditorsNoCommandCaption(ed.Command)
				btnLabel := locales.EditorsInstallCli()
				if ed.CommandStale {
					title = locales.EditorsStaleCommand(ed.Name)
					caption = locales.EditorsStaleCommandCaption(ed.Command)
					btnLabel = locales.EditorsUpdateCli()
				}
				if ed.CommandSource != "" && a.BuildPlan != nil {
					ui.Column().Key("hint:"+ed.ID).Style(style.Gap(8), style.Padding(10, 12, 10, 14), style.BorderColor(pal.Line), style.Align(style.Start), style.BorderWidth(1, 0, 0, 0)).Children(func() {
						ui.Column().Style(style.Gap(2)).Children(func() {
							ui.Text(title).Style(style.FontSize(12.5))
							ui.Text(caption).Style(style.FontSize(11), style.TextColor(pal.TextFaint))
						})
						ui.Button(btnLabel).Key("hint-add-path:" + ed.ID).Style(style.Height(rowControlHeight)).OnClick(func() { a.addEditorToPath(ed) })
					})
				} else {
					listRow(title, false, caption, func() {})
				}
				shown++
			}
		}
		if old > 0 {
			listRow(locales.EditorsOld(), false, locales.EditorsRemovable(formatBytes(old)), func() {})
			shown++
		}
		if oldJB > 0 {
			listRow(locales.EditorsOldVersions(), false, locales.EditorsRemovable(formatBytes(oldJB)), func() {})
			shown++
		}
		if !cleanable {
			if shown == 0 {
				cardNote(locales.EditorsNoHints())
			}
			return
		}
		navListRow("editors-cleanup", locales.MobileOpenCleanup(), locales.MobileOpenCleanupCaption(), locales.MobileOpenCleanup(), func() {
			a.cleanupTab = 0
			a.Notify()
			a.router.Push(cleanupPage)
		})
	})
}

// addEditorToPath proposes the plan that adds e's CLI command to PATH.
func (a *App) addEditorToPath(e inventory.Editor) {
	if a.BuildPlan == nil {
		return
	}
	a.BuildPlan(func(env sysenv.Env, term ops.Terminal) (ops.Plan, error) {
		return ops.EditorPathPlan(e, env, term)
	}, a.proposeOrSay)
}
