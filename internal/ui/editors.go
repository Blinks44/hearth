package ui

import (
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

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

func (a *App) editorsView(c *ui.Context, p page) {
	ui.Column(c).Fill().Children(func() {
		eds := a.editorsState().Editors
		extensions := 0
		var size int64
		counted := true
		for _, e := range eds {
			extensions += len(e.Installed)
			for _, r := range a.editorRows(e, eds) {
				if r.command {
					continue
				}
				s, ok := a.editorSize(r)
				size += s
				counted = counted && ok
			}
		}
		sub := p.subtitle()
		if counted && size > 0 {
			sub += " · " + formatBytes(size)
		}
		a.headerWith(c, p.title(), sub, headerExtras{
			help: func() {
				helpSection(c, locales.EditorsUntouched(), "", true, func() {
					helpRow(c, locales.EditorsSettings(), locales.EditorsSettingsCaption(), true)
					helpRow(c, locales.EditorsOwnExtensions(), locales.EditorsOwnExtensionsCaption(), false)
					helpRow(c, locales.EditorsAccounts(), locales.EditorsAccountsCaption(), false)
				})
			},
		})
		ui.Column(c).Shrink(0).Padding(20, 28, 10, 28).Children(func() {
			toolbar := ui.Row(c).Gap(10).AlignItems(ui.Center)
			if narrow(c) {
				toolbar.Wrap()
			}
			toolbar.Children(func() {
				segments(c, "editors-tabs", &a.editorsTab, []segment{
					{locales.TabAll(), strconv.Itoa(len(eds))},
					{locales.EditorsExtensionsCard(), strconv.Itoa(extensions)},
					{locales.EditorsCommands(), strconv.Itoa(len(eds))},
				})
				ui.Box(c).Grow(1).Height(1)
				ui.SearchField(c.Key("editors-filter"), &a.editorsFilter).Bind(&a.filterField).Placeholder(locales.EditorsFilterPlaceholder()).Height(controlHeight).Width(264)
			})
		})
		a.canvasScroll(c, "editors-scroll", func() {
			ui.Column(c).Gap(18).Padding(4, 28, 24, 28).Children(func() {
				mainContent := func() {
					switch {
					case a.Snapshot == nil:
						if a.Scanning {
							toolNote(c, locales.Checking())
						} else {
							toolNote(c, locales.NotChecked())
						}
					case len(eds) == 0:
						toolNote(c, locales.EditorsNone())
					default:
						a.editorsTable(c, eds)
					}
				}
				if a.editorsHasHints(c, eds) {
					columns(c, 12, mainContent, func() {
						a.editorsHints(c, eds)
					})
				} else {
					ui.Column(c).Gap(12).Children(mainContent)
				}
			})
		})
	})
}

// editorsTable is an editor's group each, its rows of the chosen tab,
// filtered by the editor's name, command, or installed extension IDs.
func (a *App) editorsTable(c *ui.Context, eds []inventory.Editor) {
	pal := Colors(c.Theme())
	filter := strings.ToLower(strings.TrimSpace(a.editorsFilter))
	cands := a.candidates(c)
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
	ui.Column(c).Gap(12).Children(func() {
		for _, g := range groups {
			ed := g.ed
			editorMatch := g.editorMatch
			extMatches := g.extMatches
			rows := g.rows
			size := g.size
			rowCleanCands := g.rowCleanCands
			titledGroupIsland(c, "editor-group:"+ed.ID, func() {
				editorIconTile(c, ed, 20)
			}, editorTitle(ed), func() {
				if ed.ConfigFile != "" && a.canOpenFile() {
					cfgPath := ed.ConfigFile
					cfgLabel := filepath.Base(cfgPath)
					b := ui.ButtonBase(c.Key("open-cfg:"+ed.ID)).Row().Gap(4).Padding(2, 6).Radius(5).AlignItems(ui.Center).Shrink(0).
						Label(locales.OpenFile(cfgLabel)).Tooltip(tilde(cfgPath, a.Home)).OnClick(func() {
						a.openFile(c, cfgPath)
					})
					if b.Hovered() {
						b.Background(pal.Muted)
					}
					b.Children(func() {
						ui.Text(c, cfgLabel+" ↗").Font(FontMono).FontSize(11).TextColor(Accent).SingleLine()
					})
				}
				if size > 0 {
					ui.Text(c, formatBytes(size)).Font(FontMono).FontSize(11).TextColor(pal.TextFaint).Shrink(0).SingleLine()
					if actionSlotW > 0 {
						ui.Box(c).Width(actionSlotW + 15).Shrink(0)
					}
				}
			}, func() {
				for idx, r := range rows {
					right := "…"
					switch s, ok := a.editorSize(r); {
					case r.command && r.onPath:
						right = locales.EditorsOnPath()
					case r.command && r.stale:
						right = locales.EditorsCommandStale()
					case r.command:
						right = locales.EditorsNo()
					case ok:
						right = formatBytes(s)
					}
					rowKey := ed.ID + ":" + r.name
					expandKey := ""
					if len(r.installed) > 0 {
						expandKey = "ext:" + ed.ID
					} else if len(r.paths) > 0 {
						expandKey = "old:" + ed.ID
					}
					autoExpand := len(r.installed) > 0 && !editorMatch && len(extMatches) > 0
					expanded := autoExpand || (expandKey != "" && a.editorsExpanded[expandKey])
					canToggle := expandKey != "" && !autoExpand
					cleanCand := rowCleanCands[idx]

					var rowEl ui.Element
					if canToggle {
						toggleLabel := locales.EditorsShowList()
						if expanded {
							toggleLabel = locales.EditorsHideList()
						}
						rowEl = ui.ButtonBase(c.Key(rowKey)).Row().Gap(10).Padding(6, 16).MinHeight(44).
							AlignItems(ui.Center).Label(r.name + " · " + toggleLabel).Transition(colorFade)
						if rowEl.Hovered() {
							rowEl.Background(pal.RowHover)
						}
					} else {
						rowEl = ui.Row(c.Key(rowKey)).Gap(10).Padding(6, 16).MinHeight(44).
							AlignItems(ui.Center)
					}
					if idx > 0 {
						rowEl.BorderWidth(1, 0, 0, 0).BorderColor(pal.Line)
					}
					childClicked := false
					markChild := func() { childClicked = true }
					rowEl.Children(func() {
						ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
							if expandKey != "" {
								turn := float32(0)
								if expanded {
									turn = 90
								}
								ui.Row(c).Gap(5).AlignItems(ui.Center).MinWidth(0).Children(func() {
									clipped(c, r.name).FontSize(13).Shrink(1)
									box := ui.Box(c).Size(13, 13).Shrink(0).Center()
									box.Rotate(box.AnimateTo("turn", turn, ui.Animation{Duration: 160 * time.Millisecond})).Children(func() {
										ui.Icon(c, Icon("chevron-right")).Size(13, 13).TextColor(pal.TextFaint)
									})
								})
							} else {
								clipped(c, r.name).FontSize(13)
							}
							clipped(c, r.about).FontSize(10.5).TextColor(pal.TextFaint)
						})
						if r.command && r.stale {
							if r.addPath != nil && a.BuildPlan != nil {
								targetEd := *r.addPath
								pill := ui.ButtonBase(c.Key("stale-pill:"+ed.ID)).Row().Gap(5).Padding(2, 7).Radius(5).
									AlignItems(ui.Center).Shrink(0).Background(pal.WarningSoft).
									Label(locales.EditorsCommandStale()).Tooltip(locales.EditorsUpdateCli()).
									OnClick(func() {
										markChild()
										a.addEditorToPath(targetEd)
									})
								if pill.Hovered() {
									pill.Background(c.Theme().Warning.Alpha(0.22))
								}
								pill.Children(func() {
									ui.Text(c, right).FontSize(10.5).FontWeight(500).TextColor(pal.WarningText).SingleLine()
								})
							} else {
								aiTag(c, right, pal.WarningSoft, pal.WarningText).Shrink(0)
							}
						} else {
							ui.Text(c, right).Font(FontMono).FontSize(12).Shrink(0).SingleLine()
						}
						if actionSlotW > 0 {
							ui.Row(c).Gap(2).AlignItems(ui.Center).Shrink(0).Children(func() {
								a.pathActionsOn(c, rowKey, r.path, markChild)
								if hasExtraAction {
									switch {
									case r.addPath != nil && a.BuildPlan != nil:
										targetEd := *r.addPath
										iconName, btnLabel := "download", locales.EditorsInstallCli()
										if r.stale {
											iconName, btnLabel = "refresh-cw", locales.EditorsUpdateCli()
										}
										b := ui.ButtonBase(c.Key("add-path:"+ed.ID)).Size(24, 24).Shrink(0).Radius(6).Center().
											Background(pal.AccentSoft).Label(btnLabel).Tooltip(btnLabel).OnClick(func() {
											markChild()
											a.addEditorToPath(targetEd)
										})
										if b.Hovered() {
											b.Background(Accent.Alpha(0.22))
										}
										b.Children(func() {
											ui.Icon(c, Icon(iconName)).Size(14, 14).TextColor(Accent)
										})
									case cleanCand != nil:
										cand := *cleanCand
										title := a.candidateTitle(cand)
										hoverDangerIconButton(c.Key("clean:"+rowKey), "trash-2", locales.RemoveEllipsis(), func() {
											markChild()
											snap, target := a.Snapshot, a.dockerTarget()
											a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
												return ops.CleanupPlan([]cleanup.Candidate{cand}, []string{title}, snap, env, target, nil)
											}, a.proposeOrSay)
										})
									default:
										ui.Box(c).Size(24, 24).Shrink(0)
									}
								}
							})
						}
					})
					if canToggle && rowEl.Clicked() && !childClicked {
						if a.editorsExpanded == nil {
							a.editorsExpanded = map[string]bool{}
						}
						a.editorsExpanded[expandKey] = !a.editorsExpanded[expandKey]
					}
					if expanded && len(r.installed) > 0 {
						t := c.Theme()
						list := slices.Clone(r.installed)
						filtered := !editorMatch && len(extMatches) > 0
						if filtered {
							list = extMatches
						}
						ui.Column(c.Key("ext-list:"+ed.ID)).Gap(8).Padding(10, 16, 12, 16).Background(t.Background).BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).Children(func() {
							a.containScroll("ext-scroll:"+ed.ID, ui.Scroll(c.Key("ext-scroll:"+ed.ID))).MaxHeight(220).FillWidth().Children(func() {
								ui.Row(c).Wrap().Gap(6).FillWidth().Children(func() {
									for _, id := range list {
										ui.Box(c).Padding(3, 8).Radius(6).Background(pal.Subtle).
											BorderWidth(1).BorderColor(pal.Line).MaxWidth(260).Children(func() {
											clipped(c, id).Font(FontMono).FontSize(11).TextColor(pal.MonoText)
										})
									}
								})
							})
							ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
								if filtered {
									ui.Text(c, strconv.Itoa(len(list))+" / "+strconv.Itoa(len(r.installed))).Font(FontMono).FontSize(11).TextColor(pal.TextFaint)
								}
								ui.Box(c).Grow(1).Height(1)
								copyBtn := ui.ButtonBase(c.Key("copy-ext:"+ed.ID)).Row().Gap(5).Padding(3, 8).Radius(6).
									AlignItems(ui.Center).Shrink(0).Label(locales.EditorsCopyList()).Transition(colorFade).OnClick(func() {
									c.WriteClipboard(strings.Join(list, "\n"))
									c.Toast(locales.EditorsListCopied())
								})
								if copyBtn.Hovered() {
									copyBtn.Background(pal.Muted)
								}
								copyBtn.Children(func() {
									ui.Icon(c, Icon("copy")).Size(12, 12).TextColor(t.TextMuted)
									ui.Text(c, locales.EditorsCopyList()).FontSize(11.5).TextColor(t.TextMuted).SingleLine()
								})
							})
						})
					}
					if expanded && len(r.paths) > 0 {
						ui.Column(c.Key("old-list:"+ed.ID)).Gap(4).Padding(8, 16, 10, 16).Background(pal.Subtle).BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).Children(func() {
							for _, p := range r.paths {
								dir := p
								label := filepath.Base(dir)
								if r.jetbrainsOld {
									label = tilde(dir, a.Home)
								}
								ui.Row(c.Key("old:" + dir)).Gap(8).AlignItems(ui.Center).Children(func() {
									clipped(c, label).Font(FontMono).FontSize(11).TextColor(pal.MonoText).Grow(1).MinWidth(0)
									if r.jetbrainsOld {
										if sz, ok := a.pathSize(dir); ok && sz > 0 {
											ui.Text(c, formatBytes(sz)).Font(FontMono).FontSize(11).TextColor(pal.TextFaint).Shrink(0).SingleLine()
										}
									}
									a.pathActions(c, "old:"+dir, dir)
								})
							}
						})
					}
				}
			})
			shown += len(rows)
		}
		if shown == 0 {
			groupIsland(c, "editors-none", func() {
				cardNote(c, locales.NothingMatches())
			})
		}
	})
}

// editorsHasHints reports whether the Editors side panel has actionable hints
// (missing or stale CLI commands, removable old extensions, or JetBrains caches/old versions).
func (a *App) editorsHasHints(c *ui.Context, eds []inventory.Editor) bool {
	for _, e := range eds {
		if e.App != "" && (e.CommandPath == "" || e.CommandStale) {
			return true
		}
	}
	for _, cand := range a.candidates(c) {
		if cand.Kind == cleanup.OldExtensions || (cand.Kind == cleanup.Cache && (cand.ID == "jetbrains" || cand.ID == "jetbrains-old")) {
			return true
		}
	}
	return false
}

// editorsHints are the editors' commands missing or stale on PATH, their
// extensions' old versions, old JetBrains IDE versions, and the way to Cleanup.
func (a *App) editorsHints(c *ui.Context, eds []inventory.Editor) {
	t := c.Theme()
	pal := Colors(t)
	var old, oldJB int64
	cleanable := false
	for _, cand := range a.candidates(c) {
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
	listCard(c, locales.EditorsHints(), "", func() {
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
					ui.Column(c.Key("hint:"+ed.ID)).Gap(8).Padding(10, 12, 10, 14).BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).AlignItems(ui.Start).Children(func() {
						ui.Column(c).Gap(2).Children(func() {
							ui.Text(c, title).FontSize(12.5)
							ui.Text(c, caption).FontSize(11).TextColor(pal.TextFaint)
						})
						ui.Button(c.Key("hint-add-path:"+ed.ID), btnLabel).Height(rowControlHeight).OnClick(func() { a.addEditorToPath(ed) })
					})
				} else {
					listRow(c, title, false, caption, func() {})
				}
				shown++
			}
		}
		if old > 0 {
			listRow(c, locales.EditorsOld(), false, locales.EditorsRemovable(formatBytes(old)), func() {})
			shown++
		}
		if oldJB > 0 {
			listRow(c, locales.EditorsOldVersions(), false, locales.EditorsRemovable(formatBytes(oldJB)), func() {})
			shown++
		}
		if !cleanable {
			if shown == 0 {
				cardNote(c, locales.EditorsNoHints())
			}
			return
		}
		navListRow(c, "editors-cleanup", locales.MobileOpenCleanup(), locales.MobileOpenCleanupCaption(), locales.MobileOpenCleanup(), func() {
			a.cleanupTab = 0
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
