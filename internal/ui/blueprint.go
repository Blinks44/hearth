package ui

import (
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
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
	a.Notify()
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
			a.Notify()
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
		a.Notify()
		return
	case err != nil:
		a.planErr = locales.BlueprintInvalid(filepath.Base(path))
		a.Notify()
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
	a.Notify()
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

func (a *App) blueprintDialogs() {
	a.blueprintExportDialog()
	a.blueprintImportDialog()
	a.blueprintDoneDialog()
}

func (a *App) blueprintExportDialog() {
	c := ui.Current()
	openSig := boundSignal(func() bool {
		a.readGeneral()
		return a.blueprint.exportOpen
	}, func(v bool) {
		a.blueprint.exportOpen = v
		a.Notify()
	})

	dialogBase(openSig, func(backdrop, panel ui.Element) {
		st := &a.blueprint
		closeDlg := func() {
			st.exportOpen = false
			a.Notify()
		}

		a.ensureBlueprintExportCache()
		ui.Effect(func() {
			a.readGeneral()
			a.readSnap()
			a.ensureBlueprintExportCache()
		})

		bindOpt := func(ptr *bool) *ui.Signal[bool] {
			return boundSignal(func() bool {
				a.readGeneral()
				return *ptr
			}, func(v bool) {
				*ptr = v
				a.ensureBlueprintExportCache()
				a.Notify()
			})
		}

		runtimesSig := bindOpt(&st.exportOpts.Runtimes)
		cliSig := bindOpt(&st.exportOpts.CLI)
		dockerSig := bindOpt(&st.exportOpts.Docker)
		editorsSig := bindOpt(&st.exportOpts.Editors)
		skillsSig := bindOpt(&st.exportOpts.Skills)
		mcpSig := bindOpt(&st.exportOpts.MCP)
		instructionsSig := bindOpt(&st.exportOpts.Instructions)

		isNarrow := narrowReader()
		panelW := float32(800)
		if isNarrow() {
			panelW = 740
		}
		leftW := func() float32 {
			if isNarrow() {
				return 312
			}
			return 344
		}
		bodyH := func() float32 {
			if isNarrow() {
				return 424
			}
			return 496
		}

		allOn := func() bool {
			a.readGeneral()
			return st.exportOpts.Runtimes && st.exportOpts.CLI && st.exportOpts.Docker &&
				st.exportOpts.Editors && st.exportOpts.Skills && st.exportOpts.MCP && st.exportOpts.Instructions
		}

		styleDialogPanel(backdrop, panel, panelW)

		dialogHeader(locales.BlueprintExportTitle(), locales.BlueprintExportSub(), "bp-export-close", closeDlg)

		ui.Row().Style(s.Width(s.Fill), s.Height(bodyH), s.Align(s.Stretch)).Children(func() {
			// Left column: section checklist + privacy check.
			ui.Column().Style(s.Width(leftW), s.NoShrink(true), s.Padding(12, 16), s.Gap(8), s.BorderColor(pal.Line), s.BorderWidth(0, 1, 0, 0)).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
					ui.Text(locales.BlueprintSectionsHdr()).Style(s.FontSize(10.5), s.FontWeight(600), s.TextColor(pal.TextFaint))
					toggleLabel := func() string {
						if allOn() {
							return locales.BlueprintDeselectAll()
						}
						return locales.BlueprintSelectAll()
					}
					link := ui.ButtonBase().Key("bp-toggle-all").Style(s.Padding(2, 4), s.Radius(4)).Label(toggleLabel).OnClick(func() {
						if allOn() {
							st.exportOpts = blueprint.ExportOptions{}
						} else {
							st.exportOpts = blueprint.AllOptions()
						}
						a.ensureBlueprintExportCache()
						a.Notify()
					})
					link.Children(func() {
						ui.Text(toggleLabel).Style(s.FontSize(11.5), s.FontWeight(500), s.TextColor(Accent))
					})
				})

				a.containScroll("bp-export-sections", ui.ScrollView().Key("bp-export-sections")).Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
					ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
						allBP := st.exportAllBP
						allStats := st.exportAllStats
						blueprintExportSectionRow("runtimes", runtimesSig, locales.BlueprintSecRuntimes(), allStats.Runtimes, previewRuntimes(allBP.Runtimes))
						blueprintExportSectionRow("cli", cliSig, locales.BlueprintSecCLI(), allStats.CLI, previewStrings(allBP.CLI))
						dockerPreview := ""
						if allBP.Docker != nil {
							dockerPreview = allBP.Docker.Engine
						}
						blueprintExportSectionRow("docker", dockerSig, locales.BlueprintSecDocker(), allStats.Docker, dockerPreview)
						blueprintExportSectionRow("editors", editorsSig, locales.BlueprintSecEditors(), allStats.Editors, previewEditors(allBP.Editors))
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
						blueprintExportSectionRow("skills", skillsSig, locales.BlueprintSecSkills(), allStats.Skills, previewSkills(skills))
						blueprintExportSectionRow("mcp", mcpSig, locales.BlueprintSecMCP(), allStats.MCP, previewMCPs(mcps))
						blueprintExportSectionRow("instructions", instructionsSig, locales.BlueprintSecInstructions(), allStats.Instructions, instrPreview)
					})
				})

				// Privacy check badge.
				ui.Row().Style(s.Width(s.Fill), s.Padding(8, 10), s.Gap(8), s.Radius(8), s.Background(pal.SuccessSoft), s.BorderWidth(1), s.BorderColor(pal.SuccessText.Alpha(0.22)), s.Align(s.Start)).Children(func() {
					ui.Box().Style(s.Padding(2, 0, 0, 0), s.NoShrink(true)).Children(func() {
						ui.Icon(Icon("shield")).Style(s.Width(14), s.Height(14), s.TextColor(pal.SuccessText))
					})
					ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
						ui.Text(locales.BlueprintPrivacyTitle()).Style(s.FontSize(12), s.FontWeight(600), s.TextColor(pal.SuccessText))
						ui.Text(locales.BlueprintPrivacyText()).Style(s.FontSize(11), s.TextColor(pal.SuccessText))
						ui.Show(func() bool {
							a.readGeneral()
							a.readSnap()
							return st.exportStats.SanitizedSecrets > 0 || st.exportStats.SanitizedPaths > 0
						}, func() {
							ui.Text(func() string {
								a.readGeneral()
								a.readSnap()
								switch {
								case st.exportStats.SanitizedSecrets > 0 && st.exportStats.SanitizedPaths > 0:
									return locales.BlueprintPrivacySanitized(st.exportStats.SanitizedSecrets, st.exportStats.SanitizedPaths)
								case st.exportStats.SanitizedSecrets > 0:
									return locales.BlueprintPrivacySanitizedSecrets(st.exportStats.SanitizedSecrets)
								default:
									return locales.BlueprintPrivacySanitizedPaths(st.exportStats.SanitizedPaths)
								}
							}).Style(s.FontSize(11), s.FontWeight(500), s.TextColor(pal.SuccessText))
						})
					})
				})
			})

			// Right column: live YAML preview.
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Padding(12, 16), s.Gap(8)).Children(func() {
				ui.Text(locales.BlueprintPreviewHdr()).Style(s.FontSize(10.5), s.FontWeight(600), s.TextColor(pal.TextFaint))
				a.containScroll("bp-export-yaml", ui.ScrollView().Key("bp-export-yaml")).
					Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill), s.Radius(8), s.Background(pal.Subtle), s.BorderWidth(1), s.BorderColor(pal.Line)).Children(func() {
					ui.Box().Style(s.Width(s.Fill), s.Padding(12, 14)).Children(func() {
						ui.Show(func() bool {
							a.readGeneral()
							a.readSnap()
							a.ensureBlueprintExportCache()
							return len(st.exportYAML) == 0
						}, func() {
							ui.Text(locales.BlueprintPreviewEmpty()).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
						}, func() {
							ui.Text(func() string {
								a.readGeneral()
								a.readSnap()
								a.ensureBlueprintExportCache()
								return string(st.exportYAML)
							}).Style(s.Font(FontMono), s.FontSize(11.5), s.TextColor(pal.MonoText))
						})
					})
				})
			})
		})

		dialogFooter(func() {
			ui.Box().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
				clipped(func() string {
					a.readGeneral()
					a.readSnap()
					a.ensureBlueprintExportCache()
					sizeStr := formatBytes(int64(len(st.exportYAML)))
					if len(st.exportYAML) == 0 {
						sizeStr = "0 B"
					}
					return locales.BlueprintExportSummary(st.exportBP.SelectedSections(), st.exportStats.TotalItems(), sizeStr)
				}).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
			})
			ui.Button(locales.BlueprintCopyYaml()).Key("bp-export-copy").Style(s.Height(controlHeight)).
				Disabled(func() bool {
					a.readGeneral()
					a.readSnap()
					a.ensureBlueprintExportCache()
					return len(st.exportYAML) == 0
				}).OnClick(func() {
				c.WriteClipboard(string(st.exportYAML))
				a.notice = locales.BlueprintCopied()
				a.Notify()
			})
			ui.Button(locales.SetupCancel()).Key("bp-export-cancel").Style(s.Height(controlHeight)).OnClick(closeDlg)
			ui.PrimaryButton(locales.BlueprintSaveBtn()).Key("bp-export-save").Style(s.Height(controlHeight)).
				Disabled(func() bool {
					a.readGeneral()
					a.readSnap()
					a.ensureBlueprintExportCache()
					return len(st.exportYAML) == 0 || a.SaveBlueprint == nil
				}).OnClick(func() {
				raw := slices.Clone(st.exportYAML)
				a.SaveBlueprint(raw, func(path string, err error) {
					switch {
					case err != nil:
						a.planErr = locales.BlueprintSaveFailed(err.Error())
						a.Notify()
					case path != "":
						st.exportOpen = false
						a.notice = locales.BlueprintSaved(tilde(path, a.Home))
						a.Notify()
					}
				})
			})
		})
	})
}

func blueprintExportSectionRow(key string, checked *ui.Signal[bool], title string, count int, preview string) {
	empty := count == 0
	ui.Row().Key("bp-sec:"+key).Style(
		s.Width(s.Fill), s.Padding(4, 8), s.Gap(8), s.Radius(6), s.Align(s.Start),
		s.Background(func() s.Color {
			if checked.Get() && !empty {
				return pal.RowHover
			}
			return s.Transparent
		}),
		colorFade,
	).Children(func() {
		ui.Box().Style(s.Padding(1, 0, 0, 0), s.NoShrink(true)).Children(func() {
			ui.Checkbox(checked, "").Key("bp-sec-chk:" + key).Label(title).Disabled(empty)
		})
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center)).Children(func() {
				titleCol := s.Palette.Text
				if empty {
					titleCol = pal.TextFaint
				}
				ui.Text(title).Style(s.FontSize(12.5), s.FontWeight(500), s.TextColor(titleCol), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
				ui.Box().Style(s.Padding(1, 6), s.Radius(99), s.Background(pal.Muted), s.NoShrink(true)).Children(func() {
					ui.Text(strconv.Itoa(count)).Style(s.Font(FontMono), s.FontSize(10.5), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
				})
			})
			sub := preview
			if empty || sub == "" {
				sub = locales.BlueprintSecEmpty()
			}
			clipped(sub).Style(s.FontSize(11), s.TextColor(pal.TextFaint))
		})
	})
}

func (a *App) blueprintImportDialog() {
	openSig := boundSignal(func() bool {
		a.readGeneral()
		return a.blueprint.importOpen
	}, func(v bool) {
		a.blueprint.importOpen = v
		a.Notify()
	})

	dialogBase(openSig, func(backdrop, panel ui.Element) {
		st := &a.blueprint
		closeDlg := func() {
			st.importOpen = false
			a.Notify()
		}

		isNarrow := narrowReader()
		panelW := float32(800)
		if isNarrow() {
			panelW = 740
		}
		listH := func() float32 {
			if isNarrow() {
				return 310
			}
			return 360
		}

		selectionStats := func() (int, []string) {
			a.readGeneral()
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
			return selectedCount, envWarnVars
		}

		counts := st.importDiff.Counts

		styleDialogPanel(backdrop, panel, panelW)

		dialogHeader(locales.BlueprintImportTitle(), locales.BlueprintImportSub(st.importFile), "bp-import-close", closeDlg)

		// Filter summary strip.
		ui.Row().Style(s.Width(s.Fill), s.Padding(10, dialogPadX), s.Gap(6), s.Align(s.Center), s.BorderColor(pal.Line), s.BorderWidth(0, 0, 1, 0)).Children(func() {
			ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Gap(6), s.Wrap(true), s.Align(s.Center)).Children(func() {
				blueprintFilterChip("all", locales.BlueprintFilterAll(counts.Total), s.Color{}, func() bool {
					a.readGeneral()
					return st.importFilter == bpFilterAll
				}, func() {
					st.importFilter = bpFilterAll
					a.Notify()
				})
				ui.Show(func() bool {
					a.readGeneral()
					return counts.Missing > 0 || st.importFilter == bpFilterMissing
				}, func() {
					blueprintFilterChip("missing", locales.BlueprintFilterMissing(counts.Missing), Accent, func() bool {
						a.readGeneral()
						return st.importFilter == bpFilterMissing
					}, func() {
						st.importFilter = bpFilterMissing
						a.Notify()
					})
				})
				ui.Show(func() bool {
					a.readGeneral()
					return counts.VersionDiff > 0 || st.importFilter == bpFilterVersion
				}, func() {
					blueprintFilterChip("version", locales.BlueprintFilterVersion(counts.VersionDiff), pal.WarningText, func() bool {
						a.readGeneral()
						return st.importFilter == bpFilterVersion
					}, func() {
						st.importFilter = bpFilterVersion
						a.Notify()
					})
				})
				ui.Show(func() bool {
					a.readGeneral()
					return counts.Match > 0 || st.importFilter == bpFilterMatch
				}, func() {
					blueprintFilterChip("match", locales.BlueprintFilterMatch(counts.Match), pal.SuccessText, func() bool {
						a.readGeneral()
						return st.importFilter == bpFilterMatch
					}, func() {
						st.importFilter = bpFilterMatch
						a.Notify()
					})
				})
				ui.Show(func() bool {
					a.readGeneral()
					return counts.Unsupported > 0 || st.importFilter == bpFilterUnsupported
				}, func() {
					blueprintFilterChip("unsupported", locales.BlueprintFilterUnsupported(counts.Unsupported), pal.TextFaint, func() bool {
						a.readGeneral()
						return st.importFilter == bpFilterUnsupported
					}, func() {
						st.importFilter = bpFilterUnsupported
						a.Notify()
					})
				})
			})
			if counts.Missing+counts.VersionDiff > 0 {
				ui.Button(locales.BlueprintSelectMissing()).Key("bp-select-missing").Style(s.Height(26), s.NoShrink(true)).OnClick(func() {
					for i, it := range st.importDiff.Items {
						if i < len(st.importRows) {
							st.importRows[i].selected = it.Status == blueprint.StatusMissing || it.Status == blueprint.StatusVersionDiff
						}
					}
					a.Notify()
				})
			}
		})

		if counts.Total > 0 && counts.Missing == 0 && counts.VersionDiff == 0 {
			ui.Row().Style(s.Width(s.Fill), s.Padding(10, dialogPadX, 0, dialogPadX)).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Padding(9, 12), s.Gap(8), s.Radius(8), s.Background(pal.SuccessSoft), s.BorderWidth(1), s.BorderColor(pal.SuccessText.Alpha(0.22)), s.Align(s.Center)).Children(func() {
					ui.Icon(Icon("circle-check")).Style(s.Width(14), s.Height(14), s.TextColor(pal.SuccessText), s.NoShrink(true))
					ui.Text(locales.BlueprintAllReady()).Style(s.FontSize(12), s.TextColor(pal.SuccessText))
				})
			})
		}

		// Grouped diff list: remounts only when the active filter tab changes, so
		// row checkboxes and manager selects stay mounted while interacting.
		a.containScroll("bp-import-list", ui.ScrollView().Key("bp-import-list")).Style(s.Height(listH), s.Width(s.Fill)).Children(func() {
			ui.DynamicOn(func() int {
				a.readGeneral()
				return st.importFilter
			}, func(filter int) {
				ui.Column().Style(s.Width(s.Fill), s.Padding(12, dialogPadX), s.Gap(14)).Children(func() {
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
							if slices.Contains(g.sections, it.Section) && blueprintMatchesFilter(it.Status, filter) {
								indices = append(indices, i)
							}
						}
						if len(indices) == 0 {
							continue
						}
						ui.Column().Key("bp-grp:"+g.key).Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
							ui.Text(g.title).Style(s.FontSize(10.5), s.FontWeight(600), s.TextColor(pal.TextFaint))
							ui.Column().Style(s.Width(s.Fill), s.Radius(8), s.Overflow(s.Clip), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(pal.Line)).Children(func() {
								for pos, idx := range indices {
									a.blueprintImportItemRow(idx, pos > 0)
								}
							})
						})
					}
				})
			})
		})

		// Required env warning banner for selected MCP servers.
		ui.Dynamic(func() {
			_, envWarnVars := selectionStats()
			if len(envWarnVars) == 0 {
				return
			}
			ui.Box().Style(s.Width(s.Fill), s.Padding(10, dialogPadX, 12, dialogPadX), s.BorderColor(pal.Line), s.BorderWidth(1, 0, 0, 0)).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Padding(10, 12), s.Gap(8), s.Radius(8), s.Background(pal.WarningSoft), s.BorderWidth(1), s.BorderColor(pal.WarningText.Alpha(0.24)), s.Align(s.Start)).Children(func() {
					ui.Box().Style(s.Padding(2, 0, 0, 0), s.NoShrink(true)).Children(func() {
						ui.Icon(Icon("triangle-alert")).Style(s.Width(14), s.Height(14), s.TextColor(pal.WarningText))
					})
					ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
						ui.Text(locales.BlueprintEnvWarnTitle()).Style(s.FontSize(12), s.FontWeight(600), s.TextColor(pal.WarningText))
						ui.Text(locales.BlueprintEnvWarnText(strings.Join(envWarnVars, ", "))).Style(s.FontSize(11.5), s.TextColor(pal.WarningText))
					})
				})
			})
		})

		dialogFooter(func() {
			ui.Box().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
				clipped(func() string {
					selectedCount, _ := selectionStats()
					return locales.BlueprintImportFoot(selectedCount)
				}).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
			})
			ui.Button(locales.SetupCancel()).Key("bp-import-cancel").Style(s.Height(controlHeight)).OnClick(closeDlg)
			ui.PrimaryButton(func() string {
				selectedCount, _ := selectionStats()
				if st.importBuilding {
					return locales.SetupBuilding()
				}
				return locales.BlueprintReviewPlan(selectedCount)
			}).Key("bp-import-review").Style(s.Height(controlHeight)).
				Disabled(func() bool {
					selectedCount, _ := selectionStats()
					return selectedCount == 0 || st.importBuilding || a.BuildPlan == nil
				}).
				OnClick(a.blueprintReviewPlan)
		})
	})
}

func (a *App) blueprintImportItemRow(idx int, divider bool) {
	st := &a.blueprint
	if idx < 0 || idx >= len(st.importDiff.Items) || idx >= len(st.importRows) {
		return
	}
	it := st.importDiff.Items[idx]

	selSig := boundSignal(func() bool {
		a.readGeneral()
		if idx >= len(st.importRows) {
			return false
		}
		return st.importRows[idx].selected
	}, func(v bool) {
		if idx < len(st.importRows) {
			st.importRows[idx].selected = v
			a.Notify()
		}
	})
	mgrSig := boundSignal(func() string {
		a.readGeneral()
		if idx >= len(st.importRows) {
			return ""
		}
		return st.importRows[idx].manager
	}, func(v string) {
		if idx < len(st.importRows) {
			st.importRows[idx].manager = v
			a.Notify()
		}
	})

	actionable := it.Status == blueprint.StatusMissing || it.Status == blueprint.StatusVersionDiff
	r := ui.Row().Key("bp-row:"+it.Key).Style(s.Width(s.Fill), s.Padding(8, 12), s.Gap(10), s.Align(s.Center))
	if divider {
		r.Style(s.BorderWidth(1, 0, 0, 0), s.BorderColor(pal.Line))
	}
	r.Children(func() {
		ui.Checkbox(selSig, "").Key("bp-chk:" + it.Key).Label(it.Title).Disabled(!actionable)

		title := blueprintItemTitle(it)
		subtitle := blueprintItemDetail(it)
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
			titleColor := s.Palette.Text
			if !actionable {
				titleColor = s.Palette.TextMuted
			}
			ui.Text(title).Style(s.FontSize(13), s.FontWeight(500), s.TextColor(titleColor), s.SingleLine(true))
			if subtitle != "" {
				clipped(subtitle).Style(s.Font(FontMono), s.FontSize(11), s.TextColor(pal.TextFaint))
			}
		})

		ui.Row().Style(s.Gap(8), s.Align(s.Center), s.NoShrink(true)).Children(func() {
			if actionable {
				if len(it.AvailableManagers) > 1 {
					styledSelectWith("", mgrSig, it.AvailableManagers, func(m string) (string, string) {
						return "", locales.BlueprintViaManager(m)
					})
				} else if st.importRows[idx].manager != "" {
					ui.Text(locales.BlueprintViaManager(st.importRows[idx].manager)).Style(s.FontSize(11.5), s.TextColor(pal.TextFaint), s.SingleLine(true))
				}
			}
			blueprintStatusChip(it.Status)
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
		a.Notify()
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
	a.Notify()
	a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
		in.Env = env
		p, sum, err := ops.BlueprintPlan(in)
		summary = sum
		return p, err
	}, func(p ops.Plan, err error) {
		st.importBuilding = false
		if err != nil {
			a.planErr = err.Error()
			a.Notify()
			return
		}
		st.importOpen = false
		a.Notify()
		a.Propose(p)
		if a.op != nil && !a.op.started {
			a.op.after = func() {
				if a.op != nil {
					a.op.open = false
				}
				a.blueprint.doneSummary = summary
				a.blueprint.doneOpen = true
				a.NotifyOps()
				a.Notify()
			}
		}
	})
}

func (a *App) blueprintDoneDialog() {
	openSig := boundSignal(func() bool {
		a.readGeneral()
		return a.blueprint.doneOpen
	}, func(v bool) {
		a.blueprint.doneOpen = v
		a.Notify()
	})

	dialogBase(openSig, func(backdrop, panel ui.Element) {
		st := &a.blueprint
		closeDlg := func() {
			st.doneOpen = false
			a.Notify()
		}

		panelW := float32(560)
		if narrowPeek() {
			panelW = 520
		}
		sum := st.doneSummary
		hasRemaining := len(sum.RequiredEnv) > 0 || len(sum.ManualNotes) > 0

		styleDialogPanel(backdrop, panel, panelW)

		dialogHeader(locales.BlueprintDoneTitle(), locales.BlueprintDoneSub(), "bp-done-close", closeDlg)

		a.containScroll("bp-done-body", ui.ScrollView().Key("bp-done-body")).Style(s.MaxHeight(380), s.Width(s.Fill)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Padding(16, dialogPadX), s.Gap(14)).Children(func() {
				if len(sum.PlannedItems) > 0 {
					ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
						ui.Text(locales.BlueprintDoneApplied()).Style(s.FontSize(10.5), s.FontWeight(600), s.TextColor(pal.TextFaint))
						ui.Column().Style(s.Width(s.Fill), s.Radius(8), s.Background(pal.SuccessSoft), s.BorderWidth(1), s.BorderColor(pal.SuccessText.Alpha(0.22)), s.Padding(10, 12), s.Gap(5)).Children(func() {
							for i, item := range sum.PlannedItems {
								ui.Row().Key(fmt.Sprintf("bp-done-item-%d", i)).Style(s.Gap(8), s.Align(s.Center)).Children(func() {
									ui.Icon(Icon("check")).Style(s.Width(13), s.Height(13), s.TextColor(pal.SuccessText), s.NoShrink(true))
									ui.Text(item).Style(s.FontSize(12.5), s.TextColor(pal.SuccessText))
								})
							}
						})
					})
				}

				if hasRemaining {
					ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
						ui.Text(locales.BlueprintDoneRemaining()).Style(s.FontSize(10.5), s.FontWeight(600), s.TextColor(pal.TextFaint))
						ui.Column().Style(s.Width(s.Fill), s.Radius(8), s.Background(pal.WarningSoft), s.BorderWidth(1), s.BorderColor(pal.WarningText.Alpha(0.24)), s.Padding(10, 12), s.Gap(6)).Children(func() {
							for i, hint := range sum.RequiredEnv {
								ui.Row().Key(fmt.Sprintf("bp-done-env-%d", i)).Style(s.Gap(8), s.Align(s.Start)).Children(func() {
									ui.Box().Style(s.Padding(2, 0, 0, 0), s.NoShrink(true)).Children(func() {
										ui.Icon(Icon("triangle-alert")).Style(s.Width(13), s.Height(13), s.TextColor(pal.WarningText))
									})
									ui.Text(hint.Server+": "+strings.Join(hint.Vars, ", ")).
										Style(s.Font(FontMono), s.FontSize(11.5), s.TextColor(pal.WarningText))
								})
							}
							for i, note := range sum.ManualNotes {
								ui.Row().Key(fmt.Sprintf("bp-done-note-%d", i)).Style(s.Gap(8), s.Align(s.Start)).Children(func() {
									ui.Box().Style(s.Padding(2, 0, 0, 0), s.NoShrink(true)).Children(func() {
										ui.Icon(Icon("info")).Style(s.Width(13), s.Height(13), s.TextColor(pal.WarningText))
									})
									ui.Text(note).Style(s.FontSize(12), s.TextColor(pal.WarningText))
								})
							}
						})
					})
				}
			})
		})

		dialogFooter(func() {
			if len(sum.RequiredEnv) > 0 {
				ui.Button(locales.BlueprintDoneOpenMCP()).Key("bp-done-mcp").Style(s.Height(controlHeight)).OnClick(func() {
					closeDlg()
					a.Go(mcpPage)
				})
			}
			if len(sum.ManualSkills) > 0 {
				ui.Button(locales.BlueprintDoneOpenSkills()).Key("bp-done-skills").Style(s.Height(controlHeight)).OnClick(func() {
					closeDlg()
					a.openSkillCatalogRepo(0, nil, "", false)
					a.Go(skillsPage)
				})
			}
			ui.PrimaryButton(locales.BlueprintDoneClose()).Key("bp-done-ok").Style(s.Height(controlHeight)).OnClick(closeDlg)
		})
	})
}

func blueprintFilterChip(key, label string, dot s.Color, active func() bool, onClick func()) {
	b := ui.ButtonBase().Key("bp-flt:"+key).Style(
		s.Height(26), s.Padding(0, 10), s.Radius(99), s.Gap(5), s.BorderWidth(1), s.Align(s.Center),
		s.Background(func() s.Color {
			if active() {
				return pal.AccentSoft
			}
			return pal.Subtle
		}),
		s.BorderColor(func() s.Color {
			if active() {
				return Accent.Alpha(0.35)
			}
			return pal.Line
		}),
		colorFade,
	).Label(label).OnClick(onClick)
	b.Children(func() {
		if dot.IsSet() {
			ui.Box().Style(s.Width(6), s.Height(6), s.Radius(99), s.Background(dot), s.NoShrink(true))
		}
		ui.Text(label).Style(
			s.FontSize(11.5), s.FontWeight(500), s.SingleLine(true),
			s.TextColor(func() s.Color {
				if active() {
					return pal.AccentInk
				}
				return s.Palette.TextMuted
			}),
		)
	})
}

func blueprintStatusChip(status blueprint.DiffStatus) {
	switch status {
	case blueprint.StatusMissing:
		chip(Accent, pal.AccentSoft, pal.AccentInk, locales.BlueprintStatusMissing())
	case blueprint.StatusVersionDiff:
		chip(pal.WarningText, pal.WarningSoft, pal.WarningText, locales.BlueprintStatusVersion())
	case blueprint.StatusMatch:
		chip(pal.SuccessText, pal.SuccessSoft, pal.SuccessText, locales.BlueprintStatusMatch())
	default:
		chip(pal.TextFaint, pal.Muted, s.Palette.TextMuted, locales.BlueprintStatusUnsupported())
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
