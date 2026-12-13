package ui

import (
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/blueprint"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/skillcatalog"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/locales"
)

const (
	bpFilterAll = iota
	bpFilterMissing
	bpFilterVersion
	bpFilterMatch
	bpFilterUnsupported
)

type blueprintImportRow struct {
	selected bool
	manager  string
}

type blueprintState struct {
	exportOpen bool
	exportOpts blueprint.ExportOptions

	// Pure derived preview cache; recomputed whenever Snapshot or exportOpts change.
	exportCacheSnap *inventory.Snapshot
	exportCacheOpts blueprint.ExportOptions
	exportAllBP     blueprint.Blueprint
	exportAllStats  blueprint.ExportStats
	exportBP        blueprint.Blueprint
	exportStats     blueprint.ExportStats
	exportYAML      []byte

	importOpen     bool
	importFile     string
	importBP       blueprint.Blueprint
	importDiff     blueprint.DiffResult
	importRows     []blueprintImportRow
	importFilter   int
	importBuilding bool

	doneOpen    bool
	doneSummary ops.BlueprintPlanSummary
}

func (a *App) hasBlueprintDialogs() bool {
	return a.SaveBlueprint != nil || a.OpenBlueprint != nil
}

func (a *App) openBlueprintExport() {
	if a.Snapshot == nil {
		return
	}
	a.blueprint.exportOpts = blueprint.AllOptions()
	a.blueprint.exportOpen = true
}

func (a *App) openBlueprintImport() {
	if a.OpenBlueprint == nil {
		return
	}
	a.OpenBlueprint(func(path string, data []byte, err error) {
		if path == "" {
			return
		}
		if err != nil {
			a.planErr = locales.OpenFailed(tilde(path, a.Home), err.Error())
			return
		}
		a.loadBlueprintImport(path, data)
	})
}

func (a *App) loadBlueprintImport(path string, data []byte) {
	bp, err := blueprint.Parse(data)
	switch {
	case errors.Is(err, blueprint.ErrNewerVersion):
		a.planErr = locales.BlueprintNewer()
		return
	case err != nil:
		a.planErr = locales.BlueprintInvalid(filepath.Base(path))
		return
	}
	diff := blueprint.Diff(bp, a.Snapshot, blueprint.DiffInput{
		GOOS:     goos,
		Managers: a.packageManagers(),
	})
	defSel := diff.DefaultSelection()
	defMgrs := diff.DefaultManagers()
	rows := make([]blueprintImportRow, len(diff.Items))
	for i, it := range diff.Items {
		rows[i] = blueprintImportRow{
			selected: defSel[it.Key],
			manager:  defMgrs[it.Key],
		}
	}
	st := &a.blueprint
	st.importFile = filepath.Base(path)
	st.importBP = bp
	st.importDiff = diff
	st.importRows = rows
	st.importFilter = bpFilterAll
	st.importBuilding = false
	st.importOpen = true
}

func (a *App) ensureBlueprintExportCache() {
	st := &a.blueprint
	if st.exportCacheSnap == a.Snapshot && st.exportCacheOpts == st.exportOpts {
		return
	}
	if st.exportCacheSnap != a.Snapshot {
		st.exportAllBP, st.exportAllStats = blueprint.Export(a.Snapshot, blueprint.AllOptions())
	}
	st.exportBP, st.exportStats = blueprint.Export(a.Snapshot, st.exportOpts)
	if st.exportBP.IsEmpty() {
		st.exportYAML = nil
	} else {
		raw, err := blueprint.Marshal(st.exportBP)
		if err == nil {
			st.exportYAML = raw
		} else {
			st.exportYAML = nil
		}
	}
	st.exportCacheSnap = a.Snapshot
	st.exportCacheOpts = st.exportOpts
}

func (a *App) blueprintDialogs(c *ui.Context) {
	a.blueprintExportDialog(c)
	a.blueprintImportDialog(c)
	a.blueprintDoneDialog(c)
}

func (a *App) blueprintExportDialog(c *ui.Context) {
	st := &a.blueprint
	if !st.exportOpen {
		return
	}
	a.ensureBlueprintExportCache()

	t := c.Theme()
	pal := Colors(t)
	isNarrow := narrow(c)
	panelW := float32(800)
	leftW := float32(344)
	bodyH := float32(496)
	if isNarrow {
		panelW = 740
		leftW = 312
		bodyH = 424
	}

	dialogBase(c.Key("blueprint-export-dialog"), &st.exportOpen, func(backdrop, panel ui.Element) {
		styleDialogPanel(backdrop, panel, t, panelW)

		dialogHeader(c, locales.BlueprintExportTitle(), locales.BlueprintExportSub(), "bp-export-close", func() {
			st.exportOpen = false
		})

		ui.Row(c).FillWidth().Height(bodyH).AlignItems(ui.Stretch).Children(func() {
			// Left column: section checklist + privacy check.
			ui.Column(c).Width(leftW).Shrink(0).Padding(12, 16).Gap(8).
				BorderWidth(0, 1, 0, 0).BorderColor(pal.Line).Children(func() {
				allOn := st.exportOpts.Runtimes && st.exportOpts.CLI && st.exportOpts.Docker &&
					st.exportOpts.Editors && st.exportOpts.Skills && st.exportOpts.MCP && st.exportOpts.Instructions
				ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
					ui.Text(c, locales.BlueprintSectionsHdr()).FontSize(10.5).FontWeight(600).TextColor(pal.TextFaint)
					toggleLabel := locales.BlueprintSelectAll()
					if allOn {
						toggleLabel = locales.BlueprintDeselectAll()
					}
					link := ui.ButtonBase(c.Key("bp-toggle-all")).Padding(2, 4).Radius(4).Label(toggleLabel).OnClick(func() {
						if allOn {
							st.exportOpts = blueprint.ExportOptions{}
						} else {
							st.exportOpts = blueprint.AllOptions()
						}
					})
					link.Children(func() {
						ui.Text(c, toggleLabel).FontSize(11.5).FontWeight(500).TextColor(Accent)
					})
				})

				a.containScroll("bp-export-sections", ui.Scroll(c.Key("bp-export-sections"))).Grow(1).MinHeight(0).FillWidth().Children(func() {
					ui.Column(c).FillWidth().Gap(2).Children(func() {
						allBP := st.exportAllBP
						allStats := st.exportAllStats
						blueprintExportSectionRow(c, "runtimes", &st.exportOpts.Runtimes, locales.BlueprintSecRuntimes(), allStats.Runtimes, previewRuntimes(allBP.Runtimes))
						blueprintExportSectionRow(c, "cli", &st.exportOpts.CLI, locales.BlueprintSecCLI(), allStats.CLI, previewStrings(allBP.CLI))
						dockerPreview := ""
						if allBP.Docker != nil {
							dockerPreview = allBP.Docker.Engine
						}
						blueprintExportSectionRow(c, "docker", &st.exportOpts.Docker, locales.BlueprintSecDocker(), allStats.Docker, dockerPreview)
						blueprintExportSectionRow(c, "editors", &st.exportOpts.Editors, locales.BlueprintSecEditors(), allStats.Editors, previewEditors(allBP.Editors))
						var skills []blueprint.SkillSpec
						var mcps []blueprint.MCPSpec
						var instrPreview string
						if allBP.AI != nil {
							skills = allBP.AI.Skills
							mcps = allBP.AI.MCP
							if allBP.AI.Instructions != nil && allBP.AI.Instructions.SharedAgentsMD {
								instrPreview = "~/.agents/AGENTS.md"
							}
						}
						blueprintExportSectionRow(c, "skills", &st.exportOpts.Skills, locales.BlueprintSecSkills(), allStats.Skills, previewSkills(skills))
						blueprintExportSectionRow(c, "mcp", &st.exportOpts.MCP, locales.BlueprintSecMCP(), allStats.MCP, previewMCPs(mcps))
						blueprintExportSectionRow(c, "instructions", &st.exportOpts.Instructions, locales.BlueprintSecInstructions(), allStats.Instructions, instrPreview)
					})
				})

				// Privacy check badge.
				ui.Row(c).FillWidth().Padding(8, 10).Gap(8).Radius(8).
					Background(pal.SuccessSoft).Border(1, pal.SuccessText.Alpha(0.22)).AlignItems(ui.Start).Children(func() {
					ui.Box(c).Padding(2, 0, 0, 0).Shrink(0).Children(func() {
						ui.Icon(c, Icon("shield")).Size(14, 14).TextColor(pal.SuccessText)
					})
					ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
						ui.Text(c, locales.BlueprintPrivacyTitle()).FontSize(12).FontWeight(600).TextColor(pal.SuccessText)
						ui.Text(c, locales.BlueprintPrivacyText()).FontSize(11).TextColor(pal.SuccessText).Wrap()
						if st.exportStats.SanitizedSecrets > 0 || st.exportStats.SanitizedPaths > 0 {
							var sanitizedMsg string
							switch {
							case st.exportStats.SanitizedSecrets > 0 && st.exportStats.SanitizedPaths > 0:
								sanitizedMsg = locales.BlueprintPrivacySanitized(st.exportStats.SanitizedSecrets, st.exportStats.SanitizedPaths)
							case st.exportStats.SanitizedSecrets > 0:
								sanitizedMsg = locales.BlueprintPrivacySanitizedSecrets(st.exportStats.SanitizedSecrets)
							default:
								sanitizedMsg = locales.BlueprintPrivacySanitizedPaths(st.exportStats.SanitizedPaths)
							}
							ui.Text(c, sanitizedMsg).
								FontSize(11).FontWeight(500).TextColor(pal.SuccessText).Wrap()
						}
					})
				})
			})

			// Right column: live YAML preview.
			ui.Column(c).Grow(1).MinWidth(0).Padding(12, 16).Gap(8).Children(func() {
				ui.Text(c, locales.BlueprintPreviewHdr()).FontSize(10.5).FontWeight(600).TextColor(pal.TextFaint)
				a.containScroll("bp-export-yaml", ui.Scroll(c.Key("bp-export-yaml"))).
					Grow(1).MinHeight(0).FillWidth().Radius(8).
					Background(pal.Subtle).BorderWidth(1).BorderColor(pal.Line).Children(func() {
					ui.Box(c).FillWidth().Padding(12, 14).Children(func() {
						if len(st.exportYAML) == 0 {
							ui.Text(c, locales.BlueprintPreviewEmpty()).FontSize(12).TextColor(t.TextMuted).Wrap()
						} else {
							ui.Text(c, string(st.exportYAML)).Font(FontMono).FontSize(11.5).TextColor(pal.MonoText).Wrap()
						}
					})
				})
			})
		})

		dialogFooter(c, func() {
			sizeStr := formatBytes(int64(len(st.exportYAML)))
			if len(st.exportYAML) == 0 {
				sizeStr = "0 B"
			}
			ui.Box(c).Grow(1).MinWidth(0).Children(func() {
				clipped(c, locales.BlueprintExportSummary(st.exportBP.SelectedSections(), st.exportStats.TotalItems(), sizeStr)).
					FontSize(11.5).TextColor(t.TextMuted)
			})
			ui.Button(c.Key("bp-export-copy"), locales.BlueprintCopyYaml()).Height(controlHeight).
				Disabled(len(st.exportYAML) == 0).OnClick(func() {
				c.WriteClipboard(string(st.exportYAML))
				a.notice = locales.BlueprintCopied()
			})
			ui.Button(c.Key("bp-export-cancel"), locales.SetupCancel()).Height(controlHeight).OnClick(func() {
				st.exportOpen = false
			})
			ui.PrimaryButton(c.Key("bp-export-save"), locales.BlueprintSaveBtn()).Height(controlHeight).
				Disabled(len(st.exportYAML) == 0 || a.SaveBlueprint == nil).OnClick(func() {
				raw := slices.Clone(st.exportYAML)
				a.SaveBlueprint(raw, func(path string, err error) {
					switch {
					case err != nil:
						a.planErr = locales.BlueprintSaveFailed(err.Error())
					case path != "":
						st.exportOpen = false
						a.notice = locales.BlueprintSaved(tilde(path, a.Home))
					}
				})
			})
		})
	})
}

func blueprintExportSectionRow(c *ui.Context, key string, checked *bool, title string, count int, preview string) {
	t := c.Theme()
	pal := Colors(t)
	empty := count == 0
	rowBg := ui.Color{}
	if *checked && !empty {
		rowBg = pal.RowHover
	}
	ui.Row(c.Key("bp-sec:"+key)).FillWidth().Padding(4, 8).Gap(8).Radius(6).
		Background(rowBg).AlignItems(ui.Start).Children(func() {
		ui.Box(c).Padding(1, 0, 0, 0).Shrink(0).Children(func() {
			ui.Checkbox(c.Key("bp-sec-chk:"+key), checked, "").Label(title).Disabled(empty)
		})
		ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
			ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
				titleCol := t.Text
				if empty {
					titleCol = pal.TextFaint
				}
				ui.Text(c, title).FontSize(12.5).FontWeight(500).TextColor(titleCol).SingleLine().Grow(1).MinWidth(0)
				ui.Box(c).Padding(1, 6).Radius(99).Background(pal.Muted).Shrink(0).Children(func() {
					ui.Text(c, strconv.Itoa(count)).Font(FontMono).FontSize(10.5).TextColor(t.TextMuted).SingleLine()
				})
			})
			sub := preview
			if empty || sub == "" {
				sub = locales.BlueprintSecEmpty()
			}
			clipped(c, sub).FontSize(11).TextColor(pal.TextFaint)
		})
	})
}

func (a *App) blueprintImportDialog(c *ui.Context) {
	st := &a.blueprint
	if !st.importOpen {
		return
	}
	t := c.Theme()
	pal := Colors(t)
	isNarrow := narrow(c)
	panelW := float32(800)
	listH := float32(360)
	if isNarrow {
		panelW = 740
		listH = 310
	}

	counts := st.importDiff.Counts
	selectedCount := 0
	var envWarnVars []string
	for i, it := range st.importDiff.Items {
		if i >= len(st.importRows) || !st.importRows[i].selected {
			continue
		}
		if it.Status == blueprint.StatusMatch || it.Status == blueprint.StatusUnsupported {
			continue
		}
		selectedCount++
		if it.Section == blueprint.SectionMCP {
			for _, v := range it.RequiredEnv {
				if !slices.Contains(envWarnVars, v) {
					envWarnVars = append(envWarnVars, v)
				}
			}
		}
	}
	slices.Sort(envWarnVars)

	dialogBase(c.Key("blueprint-import-dialog"), &st.importOpen, func(backdrop, panel ui.Element) {
		styleDialogPanel(backdrop, panel, t, panelW)

		dialogHeader(c, locales.BlueprintImportTitle(), locales.BlueprintImportSub(st.importFile), "bp-import-close", func() {
			st.importOpen = false
		})

		// Filter summary strip.
		ui.Row(c).FillWidth().Padding(10, dialogPadX).Gap(6).AlignItems(ui.Center).
			BorderWidth(0, 0, 1, 0).BorderColor(pal.Line).Children(func() {
			ui.Row(c).Grow(1).MinWidth(0).Gap(6).Wrap().AlignItems(ui.Center).Children(func() {
				blueprintFilterChip(c, "all", locales.BlueprintFilterAll(counts.Total), ui.Color{}, st.importFilter == bpFilterAll, func() {
					st.importFilter = bpFilterAll
				})
				if counts.Missing > 0 || st.importFilter == bpFilterMissing {
					blueprintFilterChip(c, "missing", locales.BlueprintFilterMissing(counts.Missing), Accent, st.importFilter == bpFilterMissing, func() {
						st.importFilter = bpFilterMissing
					})
				}
				if counts.VersionDiff > 0 || st.importFilter == bpFilterVersion {
					blueprintFilterChip(c, "version", locales.BlueprintFilterVersion(counts.VersionDiff), pal.WarningText, st.importFilter == bpFilterVersion, func() {
						st.importFilter = bpFilterVersion
					})
				}
				if counts.Match > 0 || st.importFilter == bpFilterMatch {
					blueprintFilterChip(c, "match", locales.BlueprintFilterMatch(counts.Match), pal.SuccessText, st.importFilter == bpFilterMatch, func() {
						st.importFilter = bpFilterMatch
					})
				}
				if counts.Unsupported > 0 || st.importFilter == bpFilterUnsupported {
					blueprintFilterChip(c, "unsupported", locales.BlueprintFilterUnsupported(counts.Unsupported), pal.TextFaint, st.importFilter == bpFilterUnsupported, func() {
						st.importFilter = bpFilterUnsupported
					})
				}
			})
			if counts.Missing+counts.VersionDiff > 0 {
				ui.Button(c.Key("bp-select-missing"), locales.BlueprintSelectMissing()).Height(26).Shrink(0).OnClick(func() {
					for i, it := range st.importDiff.Items {
						if i < len(st.importRows) {
							st.importRows[i].selected = it.Status == blueprint.StatusMissing || it.Status == blueprint.StatusVersionDiff
						}
					}
				})
			}
		})

		if counts.Total > 0 && counts.Missing == 0 && counts.VersionDiff == 0 {
			ui.Row(c).FillWidth().Padding(10, dialogPadX, 0, dialogPadX).Children(func() {
				ui.Row(c).FillWidth().Padding(9, 12).Gap(8).Radius(8).
					Background(pal.SuccessSoft).Border(1, pal.SuccessText.Alpha(0.22)).AlignItems(ui.Center).Children(func() {
					ui.Icon(c, Icon("circle-check")).Size(14, 14).TextColor(pal.SuccessText).Shrink(0)
					ui.Text(c, locales.BlueprintAllReady()).FontSize(12).TextColor(pal.SuccessText).Wrap()
				})
			})
		}

		// Grouped diff list.
		a.containScroll("bp-import-list", ui.Scroll(c.Key("bp-import-list"))).Height(listH).FillWidth().Children(func() {
			ui.Column(c).FillWidth().Padding(12, dialogPadX).Gap(14).Children(func() {
				groups := []struct {
					key      string
					title    string
					sections []blueprint.Section
				}{
					{"runtimes", locales.BlueprintGroupRuntimes(), []blueprint.Section{blueprint.SectionRuntimes}},
					{"infra", locales.BlueprintGroupInfra(), []blueprint.Section{blueprint.SectionCLI, blueprint.SectionDocker, blueprint.SectionEditors}},
					{"ai", locales.BlueprintGroupAI(), []blueprint.Section{blueprint.SectionSkills, blueprint.SectionMCP, blueprint.SectionInstructions}},
				}
				for _, g := range groups {
					var indices []int
					for i, it := range st.importDiff.Items {
						if slices.Contains(g.sections, it.Section) && blueprintMatchesFilter(it.Status, st.importFilter) {
							indices = append(indices, i)
						}
					}
					if len(indices) == 0 {
						continue
					}
					ui.Column(c.Key("bp-grp:" + g.key)).FillWidth().Gap(6).Children(func() {
						ui.Text(c, g.title).FontSize(10.5).FontWeight(600).TextColor(pal.TextFaint)
						ui.Column(c).FillWidth().Radius(8).Clip().Background(t.Surface).BorderWidth(1).BorderColor(pal.Line).Children(func() {
							for pos, idx := range indices {
								a.blueprintImportItemRow(c, idx, pos > 0)
							}
						})
					})
				}
			})
		})

		// Required env warning banner for selected MCP servers.
		if len(envWarnVars) > 0 {
			ui.Box(c).FillWidth().Padding(10, dialogPadX, 12, dialogPadX).
				BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).Children(func() {
				ui.Row(c).FillWidth().Padding(10, 12).Gap(8).Radius(8).
					Background(pal.WarningSoft).Border(1, pal.WarningText.Alpha(0.24)).AlignItems(ui.Start).Children(func() {
					ui.Box(c).Padding(2, 0, 0, 0).Shrink(0).Children(func() {
						ui.Icon(c, Icon("triangle-alert")).Size(14, 14).TextColor(pal.WarningText)
					})
					ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
						ui.Text(c, locales.BlueprintEnvWarnTitle()).FontSize(12).FontWeight(600).TextColor(pal.WarningText)
						ui.Text(c, locales.BlueprintEnvWarnText(strings.Join(envWarnVars, ", "))).FontSize(11.5).TextColor(pal.WarningText).Wrap()
					})
				})
			})
		}

		dialogFooter(c, func() {
			ui.Box(c).Grow(1).MinWidth(0).Children(func() {
				clipped(c, locales.BlueprintImportFoot(selectedCount)).FontSize(11.5).TextColor(t.TextMuted)
			})
			ui.Button(c.Key("bp-import-cancel"), locales.SetupCancel()).Height(controlHeight).OnClick(func() {
				st.importOpen = false
			})
			reviewLabel := locales.BlueprintReviewPlan(selectedCount)
			if st.importBuilding {
				reviewLabel = locales.SetupBuilding()
			}
			ui.PrimaryButton(c.Key("bp-import-review"), reviewLabel).Height(controlHeight).
				Disabled(selectedCount == 0 || st.importBuilding || a.BuildPlan == nil).
				OnClick(a.blueprintReviewPlan)
		})
	})
}

func (a *App) blueprintImportItemRow(c *ui.Context, idx int, divider bool) {
	st := &a.blueprint
	if idx < 0 || idx >= len(st.importDiff.Items) || idx >= len(st.importRows) {
		return
	}
	it := st.importDiff.Items[idx]
	row := &st.importRows[idx]
	t := c.Theme()
	pal := Colors(t)

	actionable := it.Status == blueprint.StatusMissing || it.Status == blueprint.StatusVersionDiff
	r := ui.Row(c.Key("bp-row:"+it.Key)).FillWidth().Padding(8, 12).Gap(10).AlignItems(ui.Center)
	if divider {
		r.BorderWidth(1, 0, 0, 0).BorderColor(pal.Line)
	}
	r.Children(func() {
		ui.Checkbox(c.Key("bp-chk:"+it.Key), &row.selected, "").Label(it.Title).Disabled(!actionable)

		title := blueprintItemTitle(it)
		subtitle := blueprintItemDetail(it)
		ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
			titleColor := t.Text
			if !actionable {
				titleColor = t.TextMuted
			}
			ui.Text(c, title).FontSize(13).FontWeight(500).TextColor(titleColor).SingleLine()
			if subtitle != "" {
				clipped(c, subtitle).Font(FontMono).FontSize(11).TextColor(pal.TextFaint)
			}
		})

		ui.Row(c).Gap(8).AlignItems(ui.Center).Shrink(0).Children(func() {
			if actionable {
				if len(it.AvailableManagers) > 1 {
					styledSelectWith(c.Key("bp-mgr:"+it.Key), "", &row.manager, it.AvailableManagers, func(m string) (string, string) {
						return "", locales.BlueprintViaManager(m)
					})
				} else if row.manager != "" {
					ui.Text(c, locales.BlueprintViaManager(row.manager)).FontSize(11.5).TextColor(pal.TextFaint).SingleLine()
				}
			}
			blueprintStatusChip(c, it.Status)
		})
	})
}

func (a *App) blueprintReviewPlan() {
	st := &a.blueprint
	if a.BuildPlan == nil || st.importBuilding {
		return
	}
	selected := map[string]bool{}
	managers := map[string]string{}
	for i, it := range st.importDiff.Items {
		if i >= len(st.importRows) {
			continue
		}
		if st.importRows[i].selected {
			selected[it.Key] = true
		}
		if st.importRows[i].manager != "" {
			managers[it.Key] = st.importRows[i].manager
		}
	}
	if len(selected) == 0 {
		a.planErr = locales.BlueprintNothingSelected()
		return
	}

	var editors []inventory.Editor
	var agents []inventory.Agent
	if a.Snapshot != nil {
		if edState, ok := a.Snapshot.Tool("editors"); ok && edState.Editors != nil {
			editors = slices.Clone(edState.Editors.Editors)
		}
		agents = slices.Clone(a.Snapshot.Agents)
	}
	var cachedSkills []skillcatalog.Skill
	seenSkill := map[string]bool{}
	for _, entry := range a.skillCatalogCache {
		for _, sk := range entry.skills {
			if !seenSkill[sk.Name] {
				seenSkill[sk.Name] = true
				cachedSkills = append(cachedSkills, sk)
			}
		}
	}

	in := ops.BlueprintApplyInput{
		Diff:           st.importDiff,
		Selected:       selected,
		ManagerChoices: managers,
		Setup:          a.setupHere(),
		Editors:        editors,
		Agents:         agents,
		CatalogSkills:  cachedSkills,
		AgentName:      agentTitle,
	}

	var summary ops.BlueprintPlanSummary
	st.importBuilding = true
	a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
		in.Env = env
		p, sum, err := ops.BlueprintPlan(in)
		summary = sum
		return p, err
	}, func(p ops.Plan, err error) {
		st.importBuilding = false
		if err != nil {
			a.planErr = err.Error()
			return
		}
		st.importOpen = false
		a.Propose(p)
		if a.op != nil && !a.op.started {
			a.op.after = func() {
				if a.op != nil {
					a.op.open = false
				}
				a.blueprint.doneSummary = summary
				a.blueprint.doneOpen = true
			}
		}
	})
}

func (a *App) blueprintDoneDialog(c *ui.Context) {
	st := &a.blueprint
	if !st.doneOpen {
		return
	}
	t := c.Theme()
	pal := Colors(t)
	panelW := float32(560)
	if narrow(c) {
		panelW = 520
	}
	sum := st.doneSummary
	hasRemaining := len(sum.RequiredEnv) > 0 || len(sum.ManualNotes) > 0

	dialogBase(c.Key("blueprint-done-dialog"), &st.doneOpen, func(backdrop, panel ui.Element) {
		styleDialogPanel(backdrop, panel, t, panelW)

		dialogHeader(c, locales.BlueprintDoneTitle(), locales.BlueprintDoneSub(), "bp-done-close", func() {
			st.doneOpen = false
		})

		a.containScroll("bp-done-body", ui.Scroll(c.Key("bp-done-body"))).MaxHeight(380).FillWidth().Children(func() {
			ui.Column(c).FillWidth().Padding(16, dialogPadX).Gap(14).Children(func() {
				if len(sum.PlannedItems) > 0 {
					ui.Column(c).FillWidth().Gap(6).Children(func() {
						ui.Text(c, locales.BlueprintDoneApplied()).FontSize(10.5).FontWeight(600).TextColor(pal.TextFaint)
						ui.Column(c).FillWidth().Radius(8).Background(pal.SuccessSoft).
							Border(1, pal.SuccessText.Alpha(0.22)).Padding(10, 12).Gap(5).Children(func() {
							for i, item := range sum.PlannedItems {
								ui.Row(c.Key(fmt.Sprintf("bp-done-item-%d", i))).Gap(8).AlignItems(ui.Center).Children(func() {
									ui.Icon(c, Icon("check")).Size(13, 13).TextColor(pal.SuccessText).Shrink(0)
									ui.Text(c, item).FontSize(12.5).TextColor(pal.SuccessText).Wrap()
								})
							}
						})
					})
				}

				if hasRemaining {
					ui.Column(c).FillWidth().Gap(6).Children(func() {
						ui.Text(c, locales.BlueprintDoneRemaining()).FontSize(10.5).FontWeight(600).TextColor(pal.TextFaint)
						ui.Column(c).FillWidth().Radius(8).Background(pal.WarningSoft).
							Border(1, pal.WarningText.Alpha(0.24)).Padding(10, 12).Gap(6).Children(func() {
							for i, hint := range sum.RequiredEnv {
								ui.Row(c.Key(fmt.Sprintf("bp-done-env-%d", i))).Gap(8).AlignItems(ui.Start).Children(func() {
									ui.Box(c).Padding(2, 0, 0, 0).Shrink(0).Children(func() {
										ui.Icon(c, Icon("triangle-alert")).Size(13, 13).TextColor(pal.WarningText)
									})
									ui.Text(c, hint.Server+": "+strings.Join(hint.Vars, ", ")).
										Font(FontMono).FontSize(11.5).TextColor(pal.WarningText).Wrap()
								})
							}
							for i, note := range sum.ManualNotes {
								ui.Row(c.Key(fmt.Sprintf("bp-done-note-%d", i))).Gap(8).AlignItems(ui.Start).Children(func() {
									ui.Box(c).Padding(2, 0, 0, 0).Shrink(0).Children(func() {
										ui.Icon(c, Icon("info")).Size(13, 13).TextColor(pal.WarningText)
									})
									ui.Text(c, note).FontSize(12).TextColor(pal.WarningText).Wrap()
								})
							}
						})
					})
				}
			})
		})

		dialogFooter(c, func() {
			if len(sum.RequiredEnv) > 0 {
				ui.Button(c.Key("bp-done-mcp"), locales.BlueprintDoneOpenMCP()).Height(controlHeight).OnClick(func() {
					st.doneOpen = false
					a.router.Push(mcpPage)
				})
			}
			if len(sum.ManualSkills) > 0 {
				ui.Button(c.Key("bp-done-skills"), locales.BlueprintDoneOpenSkills()).Height(controlHeight).OnClick(func() {
					st.doneOpen = false
					a.openSkillCatalogRepo(0, nil, "", false)
					a.router.Push(skillsPage)
				})
			}
			ui.PrimaryButton(c.Key("bp-done-ok"), locales.BlueprintDoneClose()).Height(controlHeight).OnClick(func() {
				st.doneOpen = false
			})
		})
	})
}

func blueprintFilterChip(c *ui.Context, key, label string, dot ui.Color, active bool, onClick func()) {
	t := c.Theme()
	pal := Colors(t)
	bg := pal.Subtle
	fg := t.TextMuted
	border := pal.Line
	if active {
		bg = pal.AccentSoft
		fg = pal.AccentInk
		border = Accent.Alpha(0.35)
	}
	b := ui.ButtonBase(c.Key("bp-flt:"+key)).Height(26).Padding(0, 10).Radius(99).Gap(5).
		Background(bg).Border(1, border).AlignItems(ui.Center).Label(label).OnClick(onClick)
	b.Children(func() {
		if dot.A > 0 {
			ui.Box(c).Size(6, 6).Radius(99).Background(dot).Shrink(0)
		}
		ui.Text(c, label).FontSize(11.5).FontWeight(500).TextColor(fg).SingleLine()
	})
}

func blueprintStatusChip(c *ui.Context, status blueprint.DiffStatus) {
	t := c.Theme()
	pal := Colors(t)
	switch status {
	case blueprint.StatusMissing:
		chip(c, Accent, pal.AccentSoft, pal.AccentInk, locales.BlueprintStatusMissing())
	case blueprint.StatusVersionDiff:
		chip(c, pal.WarningText, pal.WarningSoft, pal.WarningText, locales.BlueprintStatusVersion())
	case blueprint.StatusMatch:
		chip(c, pal.SuccessText, pal.SuccessSoft, pal.SuccessText, locales.BlueprintStatusMatch())
	default:
		chip(c, pal.TextFaint, pal.Muted, t.TextMuted, locales.BlueprintStatusUnsupported())
	}
}

func blueprintMatchesFilter(status blueprint.DiffStatus, filter int) bool {
	switch filter {
	case bpFilterMissing:
		return status == blueprint.StatusMissing
	case bpFilterVersion:
		return status == blueprint.StatusVersionDiff
	case bpFilterMatch:
		return status == blueprint.StatusMatch
	case bpFilterUnsupported:
		return status == blueprint.StatusUnsupported
	default:
		return true
	}
}

func blueprintItemTitle(it blueprint.DiffItem) string {
	if it.Section == blueprint.SectionEditors && len(it.MissingExtensions) > 0 {
		return locales.BlueprintExtensionsCount(it.Title, len(it.MissingExtensions))
	}
	if it.Section == blueprint.SectionRuntimes && it.WantVersion != "" {
		return it.Title + " " + it.WantVersion
	}
	return it.Title
}

func blueprintItemDetail(it blueprint.DiffItem) string {
	if it.Status == blueprint.StatusUnsupported {
		return blueprintReasonText(it.Reason)
	}
	if it.Section == blueprint.SectionRuntimes && it.Status == blueprint.StatusVersionDiff && it.CurrentVersion != "" && it.WantVersion != "" {
		return it.CurrentVersion + " -> " + it.WantVersion
	}
	if it.Section == blueprint.SectionMCP && len(it.RequiredEnv) > 0 {
		base := it.Detail
		envNote := "required_env: " + strings.Join(it.RequiredEnv, ", ")
		if base == "" {
			return envNote
		}
		return base + " · " + envNote
	}
	return it.Detail
}

func blueprintReasonText(reason string) string {
	switch reason {
	case "unsupported_os":
		return locales.BlueprintReasonUnsupportedOS()
	case "editor_not_installed", "editor_missing":
		return locales.BlueprintReasonEditorMissing()
	case "editor_cli_missing":
		return locales.BlueprintReasonEditorCLI()
	case "no_agents":
		return locales.BlueprintReasonNoAgents()
	default:
		return locales.BlueprintReasonUnknown()
	}
}

func previewRuntimes(rts []blueprint.RuntimeSpec) string {
	var parts []string
	for _, r := range rts {
		label := setupTitle(r.ID)
		if r.Version != "" {
			label += " " + r.Version
		}
		parts = append(parts, label)
	}
	return previewJoin(parts, 4)
}

func previewStrings(items []string) string {
	return previewJoin(items, 5)
}

func previewEditors(eds map[string][]string) string {
	var parts []string
	for _, id := range slices.Sorted(maps.Keys(eds)) {
		parts = append(parts, fmt.Sprintf("%s (%d)", id, len(eds[id])))
	}
	return previewJoin(parts, 3)
}

func previewSkills(skills []blueprint.SkillSpec) string {
	parts := make([]string, 0, len(skills))
	for _, sk := range skills {
		parts = append(parts, sk.Name)
	}
	return previewJoin(parts, 4)
}

func previewMCPs(mcps []blueprint.MCPSpec) string {
	parts := make([]string, 0, len(mcps))
	for _, m := range mcps {
		parts = append(parts, m.Name)
	}
	return previewJoin(parts, 4)
}

func previewJoin(parts []string, limit int) string {
	if len(parts) == 0 {
		return ""
	}
	if len(parts) <= limit {
		return strings.Join(parts, ", ")
	}
	return strings.Join(parts[:limit], ", ") + fmt.Sprintf(" +%d", len(parts)-limit)
}
