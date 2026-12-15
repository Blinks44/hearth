package ui

import (
	"crypto/sha256"
	"errors"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/issues"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/locales"
)

func (a *App) paths(p page) {
	isNarrow := narrowReader()
	tabSig := boundSignal(func() int {
		a.readGeneral()
		a.readSnap()
		if a.Snapshot != nil && a.Snapshot.Startup == nil && a.pathTab == startupTab {
			a.pathTab = 0
		}
		return a.pathTab
	}, func(v int) {
		a.pathTab = v
		a.syncEnvVars()
		a.Notify()
	})
	filterSig := boundSignal(func() string {
		a.readGeneral()
		return a.pathFilter
	}, func(v string) {
		a.pathFilter = v
		a.Notify()
	})
	envVarsTabSig := boundSignal(func() int {
		a.readGeneral()
		return a.envVarsTab
	}, func(v int) {
		a.envVarsTab = v
		a.Notify()
	})

	ui.Effect(func() {
		a.readSnap()
		a.readGeneral()
		a.syncEnvVars()
	})

	hasSnap := ui.NewMemo(func() bool {
		a.readSnap()
		return a.Snapshot != nil
	})
	hasStartup := ui.NewMemo(func() bool {
		a.readSnap()
		return a.Snapshot != nil && a.Snapshot.Startup != nil
	})

	topControls := func() {
		ui.Dynamic(func() {
			a.readSnap()
			a.readGeneral()
			if a.Snapshot == nil {
				return
			}
			term, gui := a.Snapshot.TerminalPath, a.Snapshot.GUIPath
			if pathProblemCount(term, gui) > 0 {
				a.pathBanner(term)
			}
		})
		ui.Row().Style(s.Gap(12), s.Align(s.Center), s.Wrap(isNarrow)).Children(func() {
			ui.DynamicOn(hasStartup.Get, func(withStartup bool) {
				tabs := []toolSegment{
					{label: locales.EnvPathTerminal(), count: func() string {
						a.readSnap()
						if a.Snapshot == nil {
							return "0"
						}
						return strconv.Itoa(len(a.Snapshot.TerminalPath))
					}},
					{label: locales.EnvPathApps(), count: func() string {
						a.readSnap()
						if a.Snapshot == nil {
							return "0"
						}
						return strconv.Itoa(len(a.Snapshot.GUIPath))
					}},
					{label: locales.EnvPathVariables(), count: func() string {
						a.readSnap()
						a.readGeneral()
						return strconv.Itoa(len(a.allEnvVars()))
					}},
					{label: locales.EnvPathDifferences()},
				}
				if withStartup {
					tabs = append(tabs, toolSegment{label: locales.StartupLabel(), count: func() string {
						a.readSnap()
						if a.Snapshot == nil || a.Snapshot.Startup == nil {
							return ""
						}
						return seconds(a.Snapshot.Startup.Took)
					}})
				}
				toolSegments("path-tabs", tabSig, tabs)
			})
			ui.Box().Style(s.Grow(1), s.Height(1))
			ui.Show(func() bool { return tabSig.Get() != startupTab }, func() {
				ui.SearchField(filterSig).
					Placeholder(func() string {
						if tabSig.Get() == 2 {
							return locales.PathVarsSearchPlaceholder()
						}
						return locales.EnvPathFilter()
					}).
					Key("path-filter").
					Ref(&a.filterField).
					Style(s.Height(controlHeight), s.Width(220))
			}, func() {
				if a.MeasureStartup != nil {
					ui.Dynamic(func() {
						a.readGeneral()
						a.readSnap()
						a.startupRemeasureButton()
					})
				}
			})
		})
	}

	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		a.headerWith(p.title(), p.subtitle(), headerExtras{
			after: func() {
				ui.Show(func() bool {
					return hasSnap.Get() && a.BuildPlan != nil
				}, func() {
					ui.PrimaryButton(locales.PathAdd()).Key("path-add").Style(s.Height(controlHeight)).OnClick(func() {
						a.pathAddInput, a.pathAddErr, a.pathAddOpen = "", "", true
						a.Notify()
					})
				})
			},
			help: func() {
				helpSection(p.title(), "", true, func() {
					helpRow("", locales.EnvPathReadOnly(), true)
				})
			},
		})
		a.pathAddDialog()

		ui.Show(hasSnap.Get, func() {
			ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Padding(20, 28, 0, 28), s.Gap(14)).Children(func() {
				ui.Column().Style(s.NoShrink(true), s.Gap(12)).Children(topControls)
				ui.Dynamic(func() {
					a.readSnap()
					a.readGeneral()
					if a.Snapshot == nil {
						return
					}
					term, gui := a.Snapshot.TerminalPath, a.Snapshot.GUIPath
					st := a.Snapshot.Startup
					tab := a.pathTab
					if st == nil && tab == startupTab {
						tab = 0
					}
					sideCards := func() {
						if tab == 0 || tab == 1 {
							a.pathDifferences(term, gui)
						}
						if tab == 2 {
							a.pathSecretMaskCard()
						} else {
							a.pathVariables()
						}
						listCard(envPathOriginsTitle(), "", func() {
							cardNote(locales.EnvPathOriginNote())
							seen := map[string]bool{}
							for _, entry := range term {
								for _, src := range entry.Sources {
									if seen[src.File] {
										continue
									}
									seen[src.File] = true
									file := src.File
									listRow(tilde(file, a.Home), false, "", func() {
										if src.Line > 0 && a.canOpenFile() {
											iconButton("external-link", locales.OpenInEditor()).OnClick(func() { a.openFile(file) })
										}
									})
								}
							}
						})
					}

					if isNarrow() {
						a.canvasScroll("path-narrow-scroll", func() {
							ui.Column().Style(s.Gap(14), s.Padding(0, 0, 24, 0)).Children(func() {
								if tab == startupTab {
									a.startupLines(st)
									a.startupSide(st)
									return
								}
								switch tab {
								case 0:
									a.pathTable(term, gui)
								case 1:
									a.pathTable(gui, term)
								case 2:
									a.pathVariablesFull(envVarsTabSig)
								case 3:
									a.pathDifferences(term, gui)
								}
								sideCards()
							})
						})
						return
					}
					if tab == startupTab || tab == 3 {
						a.canvasScroll("path-tab-scroll", func() {
							ui.Column().Style(s.Gap(14), s.Padding(0, 0, 24, 0)).Children(func() {
								if tab == startupTab {
									columns(14, func() { a.startupLines(st) }, func() { a.startupSide(st) })
								} else {
									columns(14, func() { a.pathDifferences(term, gui) }, sideCards)
								}
							})
						})
						return
					}
					ui.Row().Style(s.Grow(1), s.MinHeight(0), s.Gap(18), s.Padding(0, 0, 24, 0), s.Align(s.Stretch)).Children(func() {
						switch tab {
						case 0:
							a.pathTableIsland(term, gui)
						case 1:
							a.pathTableIsland(gui, term)
						case 2:
							a.pathVariablesIsland(envVarsTabSig)
						}
						ui.ScrollView().Key("path-side-scroll").Style(s.Width(320), s.NoShrink(true), s.MinHeight(0)).Children(func() {
							ui.Column().Style(s.Gap(14)).Children(sideCards)
						})
					})
				})
			})
		}, func() {
			toolNote(locales.EnvPathEmpty())
		})
	})
}

// startupTab is the index of the PATH page's tab of the shell's start.
const startupTab = 4

func hasPath(entries []inventory.PathEntry, dir string) bool {
	for _, entry := range entries {
		if sysenv.SamePath(entry.Dir, dir) {
			return true
		}
	}
	return false
}

func (a *App) pathTableIsland(entries, other []inventory.PathEntry) {
	scrollIsland("path-table-scroll", func() {
		ui.Row().Style(s.Gap(12), s.Padding(9, 16), s.BorderColor(pal.Line), s.BorderWidth(0, 0, 1, 0)).Children(func() {
			ui.Text(locales.EnvPathOrder()).Style(s.Width(60), s.SingleLine(true), s.FontSize(11.5), s.FontWeight(600), s.TextColor(pal.TextFaint))
			ui.Text(locales.EnvPathSource()).Style(s.Width(120), s.FontSize(11.5), s.FontWeight(600), s.TextColor(pal.TextFaint))
			ui.Text(locales.EnvPathDirectory()).Style(s.Grow(1), s.FontSize(11.5), s.FontWeight(600), s.TextColor(pal.TextFaint))
		})
	}, func() {
		a.pathTableRows(entries, other, false)
	}, nil)
}

func (a *App) pathTable(entries, other []inventory.PathEntry) {
	ui.Column().Style(s.Radius(12), s.Overflow(s.Clip), s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(pal.Divider)).Children(func() {
		ui.Row().Style(s.Gap(12), s.Padding(9, 16)).Children(func() {
			ui.Text(locales.EnvPathOrder()).Style(s.Width(60), s.SingleLine(true), s.FontSize(11.5), s.FontWeight(600), s.TextColor(pal.TextFaint))
			ui.Text(locales.EnvPathSource()).Style(s.Width(120), s.FontSize(11.5), s.FontWeight(600), s.TextColor(pal.TextFaint))
			ui.Text(locales.EnvPathDirectory()).Style(s.Grow(1), s.FontSize(11.5), s.FontWeight(600), s.TextColor(pal.TextFaint))
		})
		a.pathTableRows(entries, other, true)
	})
}

func (a *App) pathTableRows(entries, other []inventory.PathEntry, firstBorder bool) {
	c := ui.Current()
	hasOpenSrc := a.canOpenFile() && slices.ContainsFunc(entries, func(e inventory.PathEntry) bool { return pathSourceFile(e) != "" })
	hasMenu := false
	if a.pathTab == 0 && a.BuildPlan != nil {
		for i, entry := range entries {
			fixable := a.fixable(entries, i)
			removable := !fixable && ops.PathRemovable(entry, a.Home)
			firstable := ops.PathFirstable(entries, i, a.Home)
			if firstable || (removable && !entry.Missing) {
				hasMenu = true
				break
			}
		}
	}
	shown := 0
	for i, entry := range entries {
		if !strings.Contains(strings.ToLower(entry.Dir), strings.ToLower(a.pathFilter)) {
			continue
		}
		row := ui.Row().Key("path-"+strconv.Itoa(i)).Style(s.Gap(12), s.Padding(12, 16), s.Align(s.Center))
		if firstBorder || shown > 0 {
			row.Style(s.BorderWidth(1, 0, 0, 0), s.BorderColor(pal.Line))
		}
		shown++
		row.Children(func() {
			ui.Text("#"+strconv.Itoa(i+1)).Style(s.Width(60), s.Font(FontMono), s.FontSize(11.5))
			ui.Column().Style(s.Width(120), s.Gap(3)).Children(func() {
				if len(entry.Sources) == 0 {
					ui.Text(locales.EnvPathUnknown()).Style(s.FontSize(10.5), s.TextColor(pal.TextFaint))
				}
				for _, src := range entry.Sources {
					full := tilde(src.File, a.Home)
					label := full
					if src.Line > 0 {
						label = filepath.Base(src.File) + ":" + strconv.Itoa(src.Line)
						full = full + ":" + strconv.Itoa(src.Line)
					}
					ui.Text(label).Style(s.Font(FontMono), s.FontSize(10.5), s.SingleLine(true)).Tooltip(full)
				}
			})
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(5)).Children(func() {
				dir := tilde(entry.Dir, a.Home)
				if dir == "" {
					dir = "."
				}
				clipped(dir).Style(s.Font(FontMono), s.FontSize(11.5))
				ui.Row().Style(s.Gap(5), s.Wrap(true)).Children(func() {
					for j := range i {
						if sysenv.SamePath(entries[j].Dir, entry.Dir) {
							if ops.SystemRepeat(entry) {
								chip(pal.TextFaint, pal.Muted, pal.MonoText, locales.EnvPathDuplicate()+strconv.Itoa(j+1))
							} else {
								chip(s.Palette.Warning, pal.WarningSoft, pal.WarningText, locales.EnvPathDuplicate()+strconv.Itoa(j+1))
							}
							break
						}
					}
					switch {
					case entry.Missing && issues.OSDir(entry.Dir):
						chip(pal.TextFaint, pal.Muted, pal.MonoText, locales.EnvPathMissing())
					case entry.Missing:
						chip(s.Palette.Warning, pal.WarningSoft, pal.WarningText, locales.EnvPathMissing())
					}
					if sysenv.RelativePath(entry.Dir) {
						chip(s.Palette.Warning, pal.WarningSoft, pal.WarningText, locales.EnvPathRelative())
					}
					if !hasPath(other, entry.Dir) {
						label := locales.EnvPathTerminalOnly()
						if a.pathTab == 1 {
							label = locales.EnvPathAppsOnly()
						}
						chip(pal.TextFaint, pal.Muted, pal.MonoText, label)
					}
				})
			})
			fixable := a.pathTab == 0 && a.fixable(entries, i)
			removable := a.pathTab == 0 && a.BuildPlan != nil && !fixable && ops.PathRemovable(entry, a.Home)
			firstable := a.pathTab == 0 && a.BuildPlan != nil && ops.PathFirstable(entries, i, a.Home)
			if fixable {
				dir := entry.Dir
				ui.Button(locales.PathRemove()).Key("path-fix:"+strconv.Itoa(i)).Style(s.Height(rowControlHeight), s.NoShrink(true)).Label(locales.PathRemoveNamed(tilde(dir, a.Home))).OnClick(func() { a.fixPath([]string{dir}) })
				rowActionDivider()
			} else if removable && entry.Missing {
				dir := entry.Dir
				ui.Button(locales.PathRemove()).Key("path-remove:"+strconv.Itoa(i)).Style(s.Height(rowControlHeight), s.NoShrink(true)).Label(locales.PathRemoveNamed(tilde(dir, a.Home))).OnClick(func() { a.removePath(dir) })
				rowActionDivider()
			}
			sourceFile := pathSourceFile(entry)
			ui.Row().Style(s.Gap(2), s.Align(s.Center), s.NoShrink(true)).Children(func() {
				if hasOpenSrc {
					if sourceFile != "" {
						sf := sourceFile
						iconButton("external-link", locales.PathOpenSource()).OnClick(func() { a.openFile(sf) })
					} else {
						disabledIconButton("external-link", locales.PathOpenSource())
					}
				}
				entryDir := entry.Dir
				iconButton("copy", locales.CopyPath()).OnClick(func() { c.WriteClipboard(entryDir); c.Toast(locales.PathCopied()) })
				if hasMenu {
					if firstable || (removable && !entry.Missing) {
						dir := entry.Dir
						rowMenu(iconButton("ellipsis", locales.MoreActions()), func(m *ui.Menu) {
							if firstable {
								m.Item(locales.PathFirst()).Icon(menuIcon("circle-arrow-up")).OnClick(func() {
									a.putFirst(dir)
								})
							}
							if removable && !entry.Missing {
								if firstable {
									m.Separator()
								}
								dangerItem(m.Item(locales.PathRemove()).Icon(menuIcon("trash-2"))).OnClick(func() {
									a.removePath(dir)
								})
							}
						})
					} else {
						disabledIconButton("ellipsis", locales.MoreActions())
					}
				}
			})
		})
	}
	if shown == 0 {
		cardNote(locales.EnvPathNoMatches())
	}
}

func pathSourceFile(entry inventory.PathEntry) string {
	for _, src := range entry.Sources {
		if src.Line > 0 && src.File != "" {
			return src.File
		}
	}
	return ""
}

func (a *App) removePath(dir string) {
	if a.BuildPlan == nil || a.Snapshot == nil {
		return
	}
	entries := a.Snapshot.TerminalPath
	a.BuildPlan(func(env sysenv.Env, term ops.Terminal) (ops.Plan, error) {
		return ops.PathRemovePlan(entries, dir, env, term)
	}, a.proposeOrSay)
}

func (a *App) hideEnvReveal() {
	if a.envRevealStop != nil {
		a.envRevealStop()
		a.envRevealStop = nil
	}
	a.envRevealedKey = ""
	a.envRevealedTerm = ""
	a.envRevealedGUI = ""
	a.Notify()
}

func (a *App) syncEnvVars() {
	if a.Snapshot != a.envVarsSnap {
		a.envVarsSnap = a.Snapshot
		a.envVarsLoaded = false
		a.envVarsLoading = false
		a.envVars = nil
		a.hideEnvReveal()
	}
	onVarsTab := a.router.Path() == pathPage && a.pathTab == 2
	if !onVarsTab {
		if a.envRevealedKey != "" {
			a.hideEnvReveal()
		}
		return
	}
	if a.envVarsLoaded || a.envVarsLoading || a.LoadEnvVars == nil {
		return
	}
	a.envVarsLoading = true
	a.LoadEnvVars(func(vars []sysenv.InspectedEnvVar) {
		a.envVars = vars
		a.envVarsLoaded = true
		a.envVarsLoading = false
		a.Notify()
	})
}

func (a *App) allEnvVars() []sysenv.InspectedEnvVar {
	if a.envVarsLoaded && len(a.envVars) > 0 {
		return a.envVars
	}
	if a.Snapshot == nil {
		return nil
	}
	return sysenv.InspectVariablesFromSnapshot(a.Snapshot.Variables)
}

func (a *App) revealEnvVar(name string, copyOnly bool) {
	c := ui.Current()
	if a.ReadEnvVar == nil {
		return
	}
	if !copyOnly && a.envRevealedKey == name {
		a.hideEnvReveal()
		return
	}
	a.ReadEnvVar(name, func(termVal, guiVal string) {
		if copyOnly {
			val := termVal
			if val == "" {
				val = guiVal
			}
			a.ClearSecretClipboard()
			c.WriteClipboard(val)
			if a.SecretTimer != nil {
				raw := []byte(val)
				clipboard := &secretClipboard{digest: sha256.Sum256(raw), clipboard: c.Clipboard()}
				clear(raw)
				a.secretClipboard = clipboard
				clipboard.stop = a.SecretTimer(secretClipboardTime, func() {
					if a.secretClipboard == clipboard {
						a.ClearSecretClipboard()
					}
				})
			}
			a.notice = locales.KubeSecretCopied()
			a.Notify()
			return
		}
		a.hideEnvReveal()
		a.envRevealedKey = name
		a.envRevealedTerm = termVal
		a.envRevealedGUI = guiVal
		a.Notify()
		if a.SecretTimer != nil {
			key := name
			a.envRevealStop = a.SecretTimer(secretRevealTime, func() {
				if a.envRevealedKey == key {
					a.hideEnvReveal()
				}
			})
		}
	})
}

func (a *App) pathVariablesIsland(envVarsTabSig *ui.Signal[int]) {
	header, body := a.pathVariablesParts(false, envVarsTabSig)
	scrollIslandSized(ui.Column().Key("path-vars-card").Style(s.Grow(1), s.MinWidth(0)), "path-vars-scroll", header, body, nil)
}

func (a *App) pathVariablesFull(envVarsTabSig *ui.Signal[int]) {
	header, body := a.pathVariablesParts(true, envVarsTabSig)
	ui.Column().Key("path-vars-card").Style(s.Radius(12), s.Overflow(s.Clip), s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(pal.Divider)).Children(func() {
		header()
		body()
	})
}

func (a *App) pathVariablesParts(firstBorder bool, envVarsTabSig *ui.Signal[int]) (func(), func()) {
	c := ui.Current()
	vars := a.allEnvVars()

	var secretCount, toolCount int
	for _, v := range vars {
		if v.Secret {
			secretCount++
		}
		if v.Tool {
			toolCount++
		}
	}
	if a.envVarsTab < 0 || a.envVarsTab > 2 {
		a.envVarsTab = 0
	}

	header := func() {
		row := ui.Row().Style(s.Padding(10, 14), s.Gap(8), s.Align(s.Center), s.Wrap(true))
		if !firstBorder {
			row.Style(s.BorderWidth(0, 0, 1, 0), s.BorderColor(pal.Line))
		}
		row.Children(func() {
			segments("path-vars-tabs", envVarsTabSig, []segment{
				{locales.PathVarsFilterAll(), strconv.Itoa(len(vars))},
				{locales.PathVarsFilterSecrets(), strconv.Itoa(secretCount)},
				{locales.PathVarsFilterTools(), strconv.Itoa(toolCount)},
			})
			ui.Box().Style(s.Grow(1), s.MinWidth(0), s.Height(1))
			ui.Row().Style(s.Padding(3, 8), s.Radius(6), s.Gap(5), s.Align(s.Center), s.Background(pal.SuccessSoft), s.NoShrink(true)).Children(func() {
				ui.Icon(Icon("shield")).Style(s.Width(12), s.Height(12), s.TextColor(pal.SuccessText), s.NoShrink(true))
				ui.Text(locales.PathVarsSecretsMasked()).Style(s.FontSize(11), s.FontWeight(500), s.TextColor(pal.SuccessText), s.SingleLine(true))
			})
		})
	}
	body := func() {
		if a.envVarsLoading && len(vars) == 0 {
			cardNote(locales.Checking())
			return
		}
		if len(vars) == 0 {
			cardNote(locales.EnvPathNoVariables())
			return
		}

		q := strings.ToLower(strings.TrimSpace(a.pathFilter))
		shown := 0
		for _, v := range vars {
			switch a.envVarsTab {
			case 1:
				if !v.Secret {
					continue
				}
			case 2:
				if !v.Tool {
					continue
				}
			}
			if q != "" {
				nameMatch := strings.Contains(strings.ToLower(v.Name), q)
				valMatch := !v.Secret && (strings.Contains(strings.ToLower(v.DisplayTerminal), q) || strings.Contains(strings.ToLower(v.DisplayGUI), q))
				if !nameMatch && !valMatch {
					continue
				}
			}
			item := v
			revealed := item.Secret && a.envRevealedKey == item.Name
			termShown := item.DisplayTerminal
			guiShown := item.DisplayGUI
			if revealed {
				termShown = a.envRevealedTerm
				guiShown = a.envRevealedGUI
			} else if !item.Secret {
				termShown = tilde(termShown, a.Home)
				guiShown = tilde(guiShown, a.Home)
			}
			differs := termShown != guiShown
			if termShown == "" {
				termShown = locales.EnvPathUnset()
			}
			if guiShown == "" {
				guiShown = locales.EnvPathUnset()
			}

			row := ui.Row().Key("env-var:"+item.Name).Style(s.Padding(10, 14), s.Gap(10), s.Align(s.Center))
			if firstBorder || shown > 0 {
				row.Style(s.BorderWidth(1, 0, 0, 0), s.BorderColor(pal.Line))
			}
			shown++
			row.Children(func() {
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
					ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
						clipped(item.Name).Style(s.Font(FontMono), s.FontSize(12), s.FontWeight(600))
						if item.Secret {
							aiTag(locales.PathVarsFilterSecrets(), pal.WarningSoft, pal.WarningText).Style(s.NoShrink(true))
						} else if item.Tool {
							aiTag(locales.PathVarsFilterTools(), pal.InfoSoft, pal.InfoText).Style(s.NoShrink(true))
						}
					})
					valColor := s.Palette.TextMuted
					if item.Secret && !revealed {
						valColor = pal.TextFaint
					}
					clipped(locales.EnvPathTerminal()+": "+termShown).Style(s.Font(FontMono), s.FontSize(11), s.TextColor(valColor))
					if differs {
						clipped(locales.EnvPathApps()+": "+guiShown).Style(s.Font(FontMono), s.FontSize(11), s.TextColor(pal.TextFaint))
					}
				})
				ui.Row().Style(s.Gap(4), s.Align(s.Center), s.NoShrink(true)).Children(func() {
					if item.Secret && a.ReadEnvVar != nil {
						icon := "eye"
						tip := locales.PathVarsReveal()
						if revealed {
							icon = "eye-off"
							tip = locales.PathVarsHide()
						}
						iconButton(icon, tip+" "+item.Name).OnClick(func() {
							a.revealEnvVar(item.Name, false)
						})
					}
					canCopy := !item.Secret || a.ReadEnvVar != nil
					if canCopy {
						iconButton("copy", locales.KubeLogsCopy()+" "+item.Name).OnClick(func() {
							if item.Secret {
								a.revealEnvVar(item.Name, true)
								return
							}
							val := item.DisplayTerminal
							if val == "" {
								val = item.DisplayGUI
							}
							c.WriteClipboard(val)
							c.Toast(locales.KubeSecretCopied())
						})
					}
				})
			})
		}
		if shown == 0 {
			cardNote(locales.EnvPathNoMatches())
		}
	}
	return header, body
}

func (a *App) pathSecretMaskCard() {
	ui.Column().Key("path-secret-mask-card").Style(s.Padding(14, 16), s.Gap(8), s.Radius(12), s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(pal.Divider)).Children(func() {
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Box().Style(s.Width(24), s.Height(24), s.Radius(6), s.Align(s.Center), s.Justify(s.Center), s.Background(pal.SuccessSoft), s.NoShrink(true)).Children(func() {
				ui.Icon(Icon("shield")).Style(s.Width(13), s.Height(13), s.TextColor(pal.SuccessText))
			})
			ui.Text(locales.PathVarsMaskCardTitle()).Style(s.FontSize(13), s.FontWeight(600), s.SingleLine(true))
		})
		ui.Text(locales.PathVarsMaskCardBody()).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
	})
}

func (a *App) pathVariables() {
	listCard(locales.EnvPathToolVariables(), "", func() {
		if len(a.Snapshot.Variables) == 0 {
			cardNote(locales.EnvPathNoVariables())
			return
		}
		q := strings.ToLower(strings.TrimSpace(a.pathFilter))
		shown := 0
		for _, v := range a.Snapshot.Variables {
			if q != "" && !strings.Contains(strings.ToLower(v.Name), q) &&
				!strings.Contains(strings.ToLower(v.Terminal), q) &&
				!strings.Contains(strings.ToLower(v.GUI), q) {
				continue
			}
			shown++
			listRow(v.Name, true, "", func() {})
			t, g := tilde(v.Terminal, a.Home), tilde(v.GUI, a.Home)
			if t == "" {
				t = locales.EnvPathUnset()
			}
			if g == "" {
				g = locales.EnvPathUnset()
			}
			cardNote(locales.EnvPathTerminal() + ": " + t)
			if v.Terminal != v.GUI {
				cardNote(locales.EnvPathApps() + ": " + g)
			}
		}
		if shown == 0 {
			cardNote(locales.EnvPathNoMatches())
		}
	})
}

func (a *App) pathDifferences(term, gui []inventory.PathEntry) {
	listCard(locales.EnvPathDifferences(), "", func() {
		q := strings.ToLower(strings.TrimSpace(a.pathFilter))
		totalDiffs := 0
		shown := 0
		for _, side := range []struct {
			entries, other []inventory.PathEntry
			label          string
		}{{term, gui, locales.EnvPathTerminalOnly()}, {gui, term, locales.EnvPathAppsOnly()}} {
			var dirs []string
			for i, e := range side.entries {
				if hasPath(side.other, e.Dir) || hasPath(side.entries[:i], e.Dir) {
					continue
				}
				totalDiffs++
				shownDir := tilde(e.Dir, a.Home)
				if q != "" && !strings.Contains(strings.ToLower(e.Dir), q) && !strings.Contains(strings.ToLower(shownDir), q) {
					continue
				}
				dirs = append(dirs, shownDir)
			}
			if len(dirs) > 0 {
				shown += len(dirs)
				listRow(side.label, false, strings.Join(dirs, " · "), func() {})
			}
		}
		switch {
		case totalDiffs == 0:
			cardNote(locales.EnvPathNoDifference())
		case shown == 0:
			cardNote(locales.EnvPathNoMatches())
		}
		if ops.AppsPathSettable && a.BuildPlan != nil {
			a.appsPath(totalDiffs > 0)
		}
	})
}

// appsPath offers to give apps the terminal's PATH when they get another,
// and to stop when Hearth's launch agent gives it to them.
func (a *App) appsPath(differs bool) {
	agent := a.Snapshot.AppsAgent != ""
	if !differs && !agent {
		return
	}
	ui.Column().Style(s.Gap(8), s.Padding(10, 14), s.BorderColor(pal.Line), s.BorderWidth(1, 0, 0, 0)).Children(func() {
		if agent {
			ui.Text(locales.AppsPathGiven()).Style(s.FontSize(11.5), s.TextColor(pal.TextFaint))
		}
		ui.Row().Style(s.Gap(8), s.Wrap(true), s.Align(s.Center)).Children(func() {
			if differs {
				ui.Button(locales.AppsPathSet()).Key("apps-path").Style(s.Height(controlHeight)).OnClick(func() {
					a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) { return ops.AppsPathPlan(env) }, a.proposeOrSay)
				})
			}
			if agent {
				ui.Button(locales.AppsPathStop()).Key("apps-path-stop").Style(s.Height(controlHeight)).OnClick(func() { a.Propose(ops.AppsPathStopPlan(a.Home)) })
			}
		})
	})
}

// pathProblemCount counts the directories with a problem in the terminal's
// or the apps' PATH, each once, though both environments usually share it.
func pathProblemCount(term, gui []inventory.PathEntry) int {
	var dirs []inventory.PathEntry
	for _, entries := range [][]inventory.PathEntry{term, gui} {
		for i, e := range entries {
			if (e.Missing && !issues.OSDir(e.Dir) || sysenv.RelativePath(e.Dir) || hasPath(entries[:i], e.Dir) && !ops.SystemRepeat(e)) && !hasPath(dirs, e.Dir) {
				dirs = append(dirs, e)
			}
		}
	}
	return len(dirs)
}

// pathBanner says the PATH has problems, with a button that fixes those
// Hearth can in the terminal's, and why it could not when it could not.
func (a *App) pathBanner(term []inventory.PathEntry) {
	if a.pathFixSnap != a.Snapshot {
		a.pathFixErr, a.pathFixAllNone = "", false
		a.pathFixSnap = a.Snapshot
	}
	fixable := false
	for i := range term {
		fixable = fixable || a.fixable(term, i)
	}
	ui.Column().Style(s.Gap(6), s.Padding(10, 10, 10, 12), s.Radius(9), s.Background(pal.WarningSoft)).Children(func() {
		ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
			ui.Icon(Icon("triangle-alert")).Style(s.Width(16), s.Height(16), s.NoShrink(true), s.TextColor(s.Palette.Warning))
			ui.Text(locales.EnvPathWarnings()).Style(s.FontSize(12), s.TextColor(pal.WarningText), s.Grow(1), s.MinWidth(0))
			if fixable && !a.pathFixAllNone {
				// Dark, as in the design: the page's one accent stays for
				// the header.
				ui.Button(locales.PathFix()).Key("path-fix").Style(s.Height(controlHeight), s.Background(s.Palette.Text), s.TextColor(s.Palette.Background), s.BorderColor(s.Palette.
					Text)).OnClick(func() { a.fixPath(nil) })
			}
		})
		if a.pathFixErr != "" {
			ui.Text(a.pathFixErr).Style(s.FontSize(11.5), s.TextColor(pal.WarningText), s.Padding(0, 0, 0, 26))
		}
	})
}

// fixable reports that the i-th entry of the terminal's PATH is a problem
// Hearth may fix where it is declared: the repeat, not the first, or a
// directory that is not there.
func (a *App) fixable(term []inventory.PathEntry, i int) bool {
	if a.PlanPath == nil {
		return false
	}
	for _, p := range ops.PathProblems(term) {
		if sysenv.SamePath(p.Dir, term[i].Dir) {
			if !ops.PathEntryFixable(term[i], a.Home, p.Repeat) {
				return false
			}
			return !p.Repeat || slices.ContainsFunc(term[:i], func(e inventory.PathEntry) bool { return sysenv.SamePath(e.Dir, p.Dir) })
		}
	}
	return false
}

// fixPath offers the plan that fixes dirs of the terminal's PATH, all its
// problems when dirs is nil, once it is made.
func (a *App) fixPath(dirs []string) {
	a.pathFixErr = ""
	a.pathFixSnap = a.Snapshot
	if dirs == nil {
		a.pathFixAllNone = false
	}
	a.Notify()
	a.PlanPath(a.Snapshot.TerminalPath, dirs, func(p ops.Plan, err error) {
		switch {
		case errors.Is(err, ops.ErrNoFix):
			a.pathFixErr = locales.PathNoFix()
			if dirs == nil {
				a.pathFixAllNone = true
			}
			a.Notify()
		case err != nil:
			a.pathFixErr = err.Error()
			a.Notify()
		default:
			a.Propose(p)
		}
	})
}

// putFirst offers the plan that puts dir first in the terminal's PATH,
// once it is made.
func (a *App) putFirst(dir string) {
	term := a.Snapshot.TerminalPath
	a.BuildPlan(func(env sysenv.Env, terminal ops.Terminal) (ops.Plan, error) {
		p, err := ops.PathFirstPlan(term, dir, env, terminal)
		if errors.Is(err, ops.ErrNoFix) {
			err = errors.New(locales.PathNoFix())
		}
		return p, err
	}, a.proposeOrSay)
}

// pathAddDialog asks for a directory to add to the terminal's PATH and
// proposes ops.PathAddPlan after validating it in the background.
func (a *App) pathAddDialog() {
	openSig := boundSignal(func() bool {
		a.readGeneral()
		return a.pathAddOpen
	}, func(v bool) {
		a.pathAddOpen = v
		a.Notify()
	})
	inputSig := boundSignal(func() string {
		a.readGeneral()
		return a.pathAddInput
	}, func(v string) {
		if a.pathAddInput != v {
			a.pathAddErr = ""
		}
		a.pathAddInput = v
		a.Notify()
	})
	errText := func() string {
		a.readGeneral()
		return a.pathAddErr
	}

	dialogBase(openSig, func(backdrop, panel ui.Element) {
		styleDialogPanel(backdrop, panel, 480)
		submit := func() {
			raw := strings.TrimSpace(inputSig.Peek())
			if raw == "" || a.BuildPlan == nil || a.Snapshot == nil {
				return
			}
			term := a.Snapshot.TerminalPath
			a.pathAddErr = ""
			a.Notify()
			a.BuildPlan(func(env sysenv.Env, terminal ops.Terminal) (ops.Plan, error) {
				return ops.PathAddPlan(term, raw, env, terminal)
			}, func(p ops.Plan, err error) {
				if err != nil {
					a.pathAddErr = err.Error()
					a.Notify()
					return
				}
				a.pathAddOpen = false
				a.Notify()
				a.Propose(p)
			})
		}
		ui.Column().Children(func() {
			dialogHeader(locales.PathAddTitle(), locales.PathAddLead(), "path-add-x", func() { openSig.Set(false) })
			ui.Column().Style(s.Gap(8), s.Padding(16, dialogPadX)).Children(func() {
				ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.TextInput(inputSig).
						Placeholder(locales.PathAddPlaceholder()).
						OnSubmit(submit).
						AutoFocus().
						Key("path-add-input").
						Label(locales.PathAddTitle()).
						Style(s.Grow(1))
					if a.PickPath != nil {
						ui.Button(locales.PathAddBrowse()).Key("path-add-browse").Style(s.Height(controlHeight)).OnClick(func() {
							a.PickPath(locales.PathAddBrowse(), true, func(path string, err error) {
								if err != nil {
									a.pathAddErr = err.Error()
									a.Notify()
									return
								}
								if path != "" {
									a.pathAddInput = path
									a.pathAddErr = ""
									a.Notify()
								}
							})
						})
					}
				})
				ui.Show(func() bool { return errText() != "" }, func() {
					ui.Text(errText).Style(s.FontSize(12), s.TextColor(s.Palette.Danger))
				})
			})
			dialogFooter(func() {
				ui.Button(locales.Cancel()).Key("path-add-cancel").Style(s.Height(controlHeight)).OnClick(func() { openSig.Set(false) })
				ui.PrimaryButton(locales.Next()).Key("path-add-next").Style(s.Height(controlHeight)).Disabled(func() bool {
					return strings.TrimSpace(inputSig.Get()) == ""
				}).OnClick(submit)
			})
		})
	})
}
