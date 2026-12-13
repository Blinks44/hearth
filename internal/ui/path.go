package ui

import (
	"crypto/sha256"
	"errors"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/issues"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/locales"
)

func (a *App) paths(c *ui.Context, p page) {
	ui.Column(c).Fill().Children(func() {
		a.headerWith(c, p.title(), p.subtitle(), headerExtras{
			after: func() {
				if a.Snapshot != nil && a.BuildPlan != nil {
					ui.PrimaryButton(c.Key("path-add"), locales.PathAdd()).Height(controlHeight).OnClick(func() {
						a.pathAddInput, a.pathAddErr, a.pathAddOpen = "", "", true
					})
				}
			},
			help: func() {
				helpSection(c, p.title(), "", true, func() {
					helpRow(c, "", locales.EnvPathReadOnly(), true)
				})
			},
		})
		a.pathAddDialog(c)
		if a.Snapshot == nil {
			toolNote(c, locales.EnvPathEmpty())
			return
		}
		term, gui := a.Snapshot.TerminalPath, a.Snapshot.GUIPath
		problems := pathProblemCount(term, gui)
		st := a.Snapshot.Startup
		topControls := func() {
			if problems > 0 {
				a.pathBanner(c, term)
			}
			toolbar := ui.Row(c).Gap(12).AlignItems(ui.Center)
			if narrow(c) {
				toolbar.Wrap()
			}
			toolbar.Children(func() {
				varCount := len(a.allEnvVars())
				tabs := []segment{{locales.EnvPathTerminal(), strconv.Itoa(len(term))}, {locales.EnvPathApps(), strconv.Itoa(len(gui))}, {locales.EnvPathVariables(), strconv.Itoa(varCount)}, {locales.EnvPathDifferences(), ""}}
				if st != nil {
					tabs = append(tabs, segment{locales.StartupLabel(), seconds(st.Took)})
				} else if a.pathTab == startupTab {
					a.pathTab = 0
				}
				segments(c, "path-tabs", &a.pathTab, tabs)
				ui.Box(c).Grow(1).Height(1)
				if a.pathTab != startupTab {
					ph := locales.EnvPathFilter()
					if a.pathTab == 2 {
						ph = locales.PathVarsSearchPlaceholder()
					}
					ui.SearchField(c.Key("path-filter"), &a.pathFilter).Bind(&a.filterField).Placeholder(ph).Height(controlHeight).Width(220)
				} else if a.MeasureStartup != nil {
					a.startupRemeasureButton(c)
				}
			})
		}
		sideCards := func() {
			if a.pathTab == 0 || a.pathTab == 1 {
				a.pathDifferences(c, term, gui)
			}
			if a.pathTab == 2 {
				a.pathSecretMaskCard(c)
			} else {
				a.pathVariables(c)
			}
			listCard(c, envPathOriginsTitle(), "", func() {
				cardNote(c, locales.EnvPathOriginNote())
				seen := map[string]bool{}
				for _, entry := range term {
					for _, src := range entry.Sources {
						if seen[src.File] {
							continue
						}
						seen[src.File] = true
						file := src.File
						listRow(c, tilde(file, a.Home), false, "", func() {
							if src.Line > 0 && a.canOpenFile() {
								iconButton(c.Key("path-origin:"+file), "external-link", locales.OpenInEditor()).OnClick(func() { a.openFile(c, file) })
							}
						})
					}
				}
			})
		}
		if narrow(c) {
			ui.Column(c).Grow(1).MinHeight(0).Padding(20, 28, 0, 28).Gap(14).Children(func() {
				ui.Column(c).Shrink(0).Gap(12).Children(topControls)
				a.canvasScroll(c, "path-narrow-scroll", func() {
					ui.Column(c).Gap(14).Padding(0, 0, 24, 0).Children(func() {
						if a.pathTab == startupTab {
							a.startupLines(c, st)
							a.startupSide(c, st)
							return
						}
						switch a.pathTab {
						case 0:
							a.pathTable(c, term, gui)
						case 1:
							a.pathTable(c, gui, term)
						case 2:
							a.pathVariablesFull(c)
						case 3:
							a.pathDifferences(c, term, gui)
						}
						sideCards()
					})
				})
			})
			return
		}
		if a.pathTab == startupTab || a.pathTab == 3 {
			ui.Column(c).Grow(1).MinHeight(0).Padding(20, 28, 0, 28).Gap(14).Children(func() {
				ui.Column(c).Shrink(0).Gap(12).Children(topControls)
				a.canvasScroll(c, "path-tab-scroll", func() {
					ui.Column(c).Gap(14).Padding(0, 0, 24, 0).Children(func() {
						if a.pathTab == startupTab {
							columns(c, 14, func() { a.startupLines(c, st) }, func() { a.startupSide(c, st) })
						} else {
							columns(c, 14, func() { a.pathDifferences(c, term, gui) }, sideCards)
						}
					})
				})
			})
			return
		}
		ui.Column(c).Grow(1).MinHeight(0).Padding(20, 28, 24, 28).Gap(14).Children(func() {
			ui.Column(c).Shrink(0).Gap(12).Children(topControls)
			ui.Row(c).Grow(1).MinHeight(0).Gap(18).AlignItems(ui.Stretch).Children(func() {
				switch a.pathTab {
				case 0:
					a.pathTableIsland(c, term, gui)
				case 1:
					a.pathTableIsland(c, gui, term)
				case 2:
					a.pathVariablesIsland(c)
				}
				ui.Scroll(c.Key("path-side-scroll")).Width(320).Shrink(0).MinHeight(0).Children(func() {
					ui.Column(c).Gap(14).Children(sideCards)
				})
			})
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

func (a *App) pathTableIsland(c *ui.Context, entries, other []inventory.PathEntry) {
	pal := Colors(c.Theme())
	scrollIsland(c, "path-table-scroll", func() {
		ui.Row(c).Gap(12).Padding(9, 16).BorderWidth(0, 0, 1, 0).BorderColor(pal.Line).Children(func() {
			ui.Text(c, locales.EnvPathOrder()).Width(60).SingleLine().FontSize(11.5).FontWeight(600).TextColor(pal.TextFaint)
			ui.Text(c, locales.EnvPathSource()).Width(120).FontSize(11.5).FontWeight(600).TextColor(pal.TextFaint)
			ui.Text(c, locales.EnvPathDirectory()).Grow(1).FontSize(11.5).FontWeight(600).TextColor(pal.TextFaint)
		})
	}, func() {
		a.pathTableRows(c, entries, other, false)
	}, nil)
}

func (a *App) pathTable(c *ui.Context, entries, other []inventory.PathEntry) {
	pal := Colors(c.Theme())
	ui.Column(c).Radius(12).Clip().Background(c.Theme().Background).BorderWidth(1).BorderColor(pal.Divider).Children(func() {
		ui.Row(c).Gap(12).Padding(9, 16).Children(func() {
			ui.Text(c, locales.EnvPathOrder()).Width(60).SingleLine().FontSize(11.5).FontWeight(600).TextColor(pal.TextFaint)
			ui.Text(c, locales.EnvPathSource()).Width(120).FontSize(11.5).FontWeight(600).TextColor(pal.TextFaint)
			ui.Text(c, locales.EnvPathDirectory()).Grow(1).FontSize(11.5).FontWeight(600).TextColor(pal.TextFaint)
		})
		a.pathTableRows(c, entries, other, true)
	})
}

func (a *App) pathTableRows(c *ui.Context, entries, other []inventory.PathEntry, firstBorder bool) {
	pal := Colors(c.Theme())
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
		row := ui.Row(c.Key("path-"+strconv.Itoa(i))).Gap(12).Padding(12, 16).AlignItems(ui.Center)
		if firstBorder || shown > 0 {
			row.BorderWidth(1, 0, 0, 0).BorderColor(pal.Line)
		}
		shown++
		row.Children(func() {
			ui.Text(c, "#"+strconv.Itoa(i+1)).Width(60).Font(FontMono).FontSize(11.5)
			ui.Column(c).Width(120).Gap(3).Children(func() {
				if len(entry.Sources) == 0 {
					ui.Text(c, locales.EnvPathUnknown()).FontSize(10.5).TextColor(pal.TextFaint)
				}
				for _, src := range entry.Sources {
					full := tilde(src.File, a.Home)
					label := full
					if src.Line > 0 {
						label = filepath.Base(src.File) + ":" + strconv.Itoa(src.Line)
						full = full + ":" + strconv.Itoa(src.Line)
					}
					ui.Text(c, label).Font(FontMono).FontSize(10.5).SingleLine().Tooltip(full)
				}
			})
			ui.Column(c).Grow(1).MinWidth(0).Gap(5).Children(func() {
				dir := tilde(entry.Dir, a.Home)
				if dir == "" {
					dir = "."
				}
				clipped(c, dir).Font(FontMono).FontSize(11.5)
				ui.Row(c).Gap(5).Wrap().Children(func() {
					for j := range i {
						if sysenv.SamePath(entries[j].Dir, entry.Dir) {
							if ops.SystemRepeat(entry) {
								chip(c, pal.TextFaint, pal.Muted, pal.MonoText, locales.EnvPathDuplicate()+strconv.Itoa(j+1))
							} else {
								chip(c, c.Theme().Warning, pal.WarningSoft, pal.WarningText, locales.EnvPathDuplicate()+strconv.Itoa(j+1))
							}
							break
						}
					}
					switch {
					case entry.Missing && issues.OSDir(entry.Dir):
						chip(c, pal.TextFaint, pal.Muted, pal.MonoText, locales.EnvPathMissing())
					case entry.Missing:
						chip(c, c.Theme().Warning, pal.WarningSoft, pal.WarningText, locales.EnvPathMissing())
					}
					if sysenv.RelativePath(entry.Dir) {
						chip(c, c.Theme().Warning, pal.WarningSoft, pal.WarningText, locales.EnvPathRelative())
					}
					if !hasPath(other, entry.Dir) {
						label := locales.EnvPathTerminalOnly()
						if a.pathTab == 1 {
							label = locales.EnvPathAppsOnly()
						}
						chip(c, pal.TextFaint, pal.Muted, pal.MonoText, label)
					}
				})
			})
			fixable := a.pathTab == 0 && a.fixable(entries, i)
			removable := a.pathTab == 0 && a.BuildPlan != nil && !fixable && ops.PathRemovable(entry, a.Home)
			firstable := a.pathTab == 0 && a.BuildPlan != nil && ops.PathFirstable(entries, i, a.Home)
			if fixable {
				ui.Button(c.Key("path-fix:"+strconv.Itoa(i)), locales.PathRemove()).Height(rowControlHeight).Shrink(0).Label(locales.PathRemoveNamed(tilde(entry.Dir, a.Home))).OnClick(func() { a.fixPath([]string{entry.Dir}) })
				rowActionDivider(c)
			} else if removable && entry.Missing {
				dir := entry.Dir
				ui.Button(c.Key("path-remove:"+strconv.Itoa(i)), locales.PathRemove()).Height(rowControlHeight).Shrink(0).Label(locales.PathRemoveNamed(tilde(dir, a.Home))).OnClick(func() { a.removePath(dir) })
				rowActionDivider(c)
			}
			sourceFile := pathSourceFile(entry)
			ui.Row(c).Gap(2).AlignItems(ui.Center).Shrink(0).Children(func() {
				if hasOpenSrc {
					if sourceFile != "" {
						sf := sourceFile
						iconButton(c.Key("path-open-src:"+strconv.Itoa(i)), "external-link", locales.PathOpenSource()).OnClick(func() { a.openFile(c, sf) })
					} else {
						disabledIconButton(c.Key("path-open-src:"+strconv.Itoa(i)), "external-link", locales.PathOpenSource())
					}
				}
				iconButton(c, "copy", locales.CopyPath()).OnClick(func() { c.WriteClipboard(entry.Dir); c.Toast(locales.PathCopied()) })
				if hasMenu {
					if firstable || (removable && !entry.Missing) {
						dir := entry.Dir
						rowMenu(c, iconButton(c, "ellipsis", locales.MoreActions()), func(m *ui.Menu) {
							if firstable && m.Item(locales.PathFirst()).Icon(menuIcon("circle-arrow-up")).Chosen() {
								a.putFirst(dir)
							}
							if removable && !entry.Missing {
								if firstable {
									m.Separator()
								}
								if dangerItem(m.Item(locales.PathRemove()).Icon(menuIcon("trash-2"))).Chosen() {
									a.removePath(dir)
								}
							}
						})
					} else {
						disabledIconButton(c, "ellipsis", locales.MoreActions())
					}
				}
			})
		})
	}
	if shown == 0 {
		cardNote(c, locales.EnvPathNoMatches())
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

func (a *App) revealEnvVar(c *ui.Context, name string, copyOnly bool) {
	if a.ReadEnvVar == nil {
		return
	}
	if !copyOnly && a.envRevealedKey == name {
		a.hideEnvReveal()
		return
	}
	services := c.Services()
	a.ReadEnvVar(name, func(termVal, guiVal string) {
		if copyOnly {
			val := termVal
			if val == "" {
				val = guiVal
			}
			a.ClearSecretClipboard()
			services.WriteClipboard(val)
			if a.SecretTimer != nil {
				raw := []byte(val)
				clipboard := &secretClipboard{digest: sha256.Sum256(raw), services: services}
				clear(raw)
				a.secretClipboard = clipboard
				clipboard.stop = a.SecretTimer(secretClipboardTime, func() {
					if a.secretClipboard == clipboard {
						a.ClearSecretClipboard()
					}
				})
			}
			a.notice = locales.KubeSecretCopied()
			return
		}
		a.hideEnvReveal()
		a.envRevealedKey = name
		a.envRevealedTerm = termVal
		a.envRevealedGUI = guiVal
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

func (a *App) pathVariablesIsland(c *ui.Context) {
	header, body := a.pathVariablesParts(c, false)
	scrollIslandSized(c, ui.Column(c.Key("path-vars-card")).Grow(1).MinWidth(0), "path-vars-scroll", header, body, nil)
}

func (a *App) pathVariablesFull(c *ui.Context) {
	t := c.Theme()
	pal := Colors(t)
	header, body := a.pathVariablesParts(c, true)
	ui.Column(c.Key("path-vars-card")).Radius(12).Clip().Background(t.Background).
		BorderWidth(1).BorderColor(pal.Divider).Children(func() {
		header()
		body()
	})
}

func (a *App) pathVariablesParts(c *ui.Context, firstBorder bool) (func(), func()) {
	t := c.Theme()
	pal := Colors(t)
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
		row := ui.Row(c).Padding(10, 14).Gap(8).AlignItems(ui.Center).Wrap()
		if !firstBorder {
			row.BorderWidth(0, 0, 1, 0).BorderColor(pal.Line)
		}
		row.Children(func() {
			segments(c, "path-vars-tabs", &a.envVarsTab, []segment{
				{locales.PathVarsFilterAll(), strconv.Itoa(len(vars))},
				{locales.PathVarsFilterSecrets(), strconv.Itoa(secretCount)},
				{locales.PathVarsFilterTools(), strconv.Itoa(toolCount)},
			})
			ui.Box(c).Grow(1).MinWidth(0).Height(1)
			ui.Row(c).Padding(3, 8).Radius(6).Gap(5).AlignItems(ui.Center).Background(pal.SuccessSoft).Shrink(0).Children(func() {
				ui.Icon(c, Icon("shield")).Size(12, 12).TextColor(pal.SuccessText).Shrink(0)
				ui.Text(c, locales.PathVarsSecretsMasked()).FontSize(11).FontWeight(500).TextColor(pal.SuccessText).SingleLine()
			})
		})
	}
	body := func() {
		if a.envVarsLoading && len(vars) == 0 {
			cardNote(c, locales.Checking())
			return
		}
		if len(vars) == 0 {
			cardNote(c, locales.EnvPathNoVariables())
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

			row := ui.Row(c.Key("env-var:"+item.Name)).Padding(10, 14).Gap(10).AlignItems(ui.Center)
			if firstBorder || shown > 0 {
				row.BorderWidth(1, 0, 0, 0).BorderColor(pal.Line)
			}
			shown++
			row.Children(func() {
				ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
					ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
						clipped(c, item.Name).Font(FontMono).FontSize(12).FontWeight(600)
						if item.Secret {
							aiTag(c, locales.PathVarsFilterSecrets(), pal.WarningSoft, pal.WarningText).Shrink(0)
						} else if item.Tool {
							aiTag(c, locales.PathVarsFilterTools(), pal.InfoSoft, pal.InfoText).Shrink(0)
						}
					})
					valColor := t.TextMuted
					if item.Secret && !revealed {
						valColor = pal.TextFaint
					}
					clipped(c, locales.EnvPathTerminal()+": "+termShown).Font(FontMono).FontSize(11).TextColor(valColor)
					if differs {
						clipped(c, locales.EnvPathApps()+": "+guiShown).Font(FontMono).FontSize(11).TextColor(pal.TextFaint)
					}
				})
				ui.Row(c).Gap(4).AlignItems(ui.Center).Shrink(0).Children(func() {
					if item.Secret && a.ReadEnvVar != nil {
						icon := "eye"
						tip := locales.PathVarsReveal()
						if revealed {
							icon = "eye-off"
							tip = locales.PathVarsHide()
						}
						iconButton(c.Key("env-reveal:"+item.Name), icon, tip+" "+item.Name).OnClick(func() {
							a.revealEnvVar(c, item.Name, false)
						})
					}
					canCopy := !item.Secret || a.ReadEnvVar != nil
					if canCopy {
						iconButton(c.Key("env-copy:"+item.Name), "copy", locales.KubeLogsCopy()+" "+item.Name).OnClick(func() {
							if item.Secret {
								a.revealEnvVar(c, item.Name, true)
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
			cardNote(c, locales.EnvPathNoMatches())
		}
	}
	return header, body
}

func (a *App) pathSecretMaskCard(c *ui.Context) {
	t := c.Theme()
	pal := Colors(t)
	ui.Column(c.Key("path-secret-mask-card")).Padding(14, 16).Gap(8).Radius(12).Background(t.Background).
		BorderWidth(1).BorderColor(pal.Divider).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Box(c).Size(24, 24).Radius(6).Center().Background(pal.SuccessSoft).Shrink(0).Children(func() {
				ui.Icon(c, Icon("shield")).Size(13, 13).TextColor(pal.SuccessText)
			})
			ui.Text(c, locales.PathVarsMaskCardTitle()).FontSize(13).FontWeight(600).SingleLine()
		})
		ui.Text(c, locales.PathVarsMaskCardBody()).FontSize(12).TextColor(t.TextMuted)
	})
}

func (a *App) pathVariables(c *ui.Context) {
	listCard(c, locales.EnvPathToolVariables(), "", func() {
		if len(a.Snapshot.Variables) == 0 {
			cardNote(c, locales.EnvPathNoVariables())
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
			listRow(c, v.Name, true, "", func() {})
			t, g := tilde(v.Terminal, a.Home), tilde(v.GUI, a.Home)
			if t == "" {
				t = locales.EnvPathUnset()
			}
			if g == "" {
				g = locales.EnvPathUnset()
			}
			cardNote(c, locales.EnvPathTerminal()+": "+t)
			if v.Terminal != v.GUI {
				cardNote(c, locales.EnvPathApps()+": "+g)
			}
		}
		if shown == 0 {
			cardNote(c, locales.EnvPathNoMatches())
		}
	})
}

func (a *App) pathDifferences(c *ui.Context, term, gui []inventory.PathEntry) {
	listCard(c, locales.EnvPathDifferences(), "", func() {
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
				listRow(c, side.label, false, strings.Join(dirs, " · "), func() {})
			}
		}
		switch {
		case totalDiffs == 0:
			cardNote(c, locales.EnvPathNoDifference())
		case shown == 0:
			cardNote(c, locales.EnvPathNoMatches())
		}
		if ops.AppsPathSettable && a.BuildPlan != nil {
			a.appsPath(c, totalDiffs > 0)
		}
	})
}

// appsPath offers to give apps the terminal's PATH when they get another,
// and to stop when Hearth's launch agent gives it to them.
func (a *App) appsPath(c *ui.Context, differs bool) {
	agent := a.Snapshot.AppsAgent != ""
	if !differs && !agent {
		return
	}
	pal := Colors(c.Theme())
	ui.Column(c).Gap(8).Padding(10, 14).BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).Children(func() {
		if agent {
			ui.Text(c, locales.AppsPathGiven()).FontSize(11.5).TextColor(pal.TextFaint).Wrap()
		}
		ui.Row(c).Gap(8).Wrap().AlignItems(ui.Center).Children(func() {
			if differs {
				ui.Button(c.Key("apps-path"), locales.AppsPathSet()).Height(controlHeight).OnClick(func() {
					a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) { return ops.AppsPathPlan(env) }, a.proposeOrSay)
				})
			}
			if agent {
				ui.Button(c.Key("apps-path-stop"), locales.AppsPathStop()).Height(controlHeight).OnClick(func() { a.Propose(ops.AppsPathStopPlan(a.Home)) })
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
func (a *App) pathBanner(c *ui.Context, term []inventory.PathEntry) {
	if a.pathFixSnap != a.Snapshot {
		a.pathFixErr, a.pathFixAllNone = "", false
		a.pathFixSnap = a.Snapshot
	}
	pal := Colors(c.Theme())
	fixable := false
	for i := range term {
		fixable = fixable || a.fixable(term, i)
	}
	ui.Column(c).Gap(6).Padding(10, 10, 10, 12).Radius(9).Background(pal.WarningSoft).Children(func() {
		ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, Icon("triangle-alert")).Size(16, 16).Shrink(0).TextColor(c.Theme().Warning)
			ui.Text(c, locales.EnvPathWarnings()).FontSize(12).TextColor(pal.WarningText).Grow(1).MinWidth(0)
			if fixable && !a.pathFixAllNone {
				// Dark, as in the design: the page's one accent stays for
				// the header.
				ui.Button(c.Key("path-fix"), locales.PathFix()).Height(controlHeight).Background(c.Theme().Text).TextColor(c.Theme().Background).
					BorderColor(c.Theme().Text).OnClick(func() { a.fixPath(nil) })
			}
		})
		if a.pathFixErr != "" {
			ui.Text(c, a.pathFixErr).FontSize(11.5).TextColor(pal.WarningText).Padding(0, 0, 0, 26)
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
	a.PlanPath(a.Snapshot.TerminalPath, dirs, func(p ops.Plan, err error) {
		switch {
		case errors.Is(err, ops.ErrNoFix):
			a.pathFixErr = locales.PathNoFix()
			if dirs == nil {
				a.pathFixAllNone = true
			}
		case err != nil:
			a.pathFixErr = err.Error()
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
func (a *App) pathAddDialog(c *ui.Context) {
	t := c.Theme()
	dialogBase(c.Key("path-add-dialog"), &a.pathAddOpen, func(backdrop, panel ui.Element) {
		styleDialogPanel(backdrop, panel, t, 480)
		submit := func() {
			raw := strings.TrimSpace(a.pathAddInput)
			if raw == "" || a.BuildPlan == nil || a.Snapshot == nil {
				return
			}
			term := a.Snapshot.TerminalPath
			a.pathAddErr = ""
			a.BuildPlan(func(env sysenv.Env, terminal ops.Terminal) (ops.Plan, error) {
				return ops.PathAddPlan(term, raw, env, terminal)
			}, func(p ops.Plan, err error) {
				if err != nil {
					a.pathAddErr = err.Error()
					return
				}
				a.pathAddOpen = false
				a.Propose(p)
			})
		}
		ui.Column(c).Children(func() {
			dialogHeader(c, locales.PathAddTitle(), locales.PathAddLead(), "path-add-x", func() { a.pathAddOpen = false })
			ui.Column(c).Gap(8).Padding(16, dialogPadX).Children(func() {
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					prev := a.pathAddInput
					in := ui.TextInput(c.Key("path-add-input"), &a.pathAddInput).Grow(1).Placeholder(locales.PathAddPlaceholder()).Label(locales.PathAddTitle()).AutoFocus()
					if a.pathAddInput != prev {
						a.pathAddErr = ""
					}
					if in.Submitted() {
						submit()
					}
					if a.PickPath != nil {
						ui.Button(c.Key("path-add-browse"), locales.PathAddBrowse()).Height(controlHeight).OnClick(func() {
							a.PickPath(locales.PathAddBrowse(), true, func(path string, err error) {
								if err != nil {
									a.pathAddErr = err.Error()
									return
								}
								if path != "" {
									a.pathAddInput = path
									a.pathAddErr = ""
								}
							})
						})
					}
				})
				if a.pathAddErr != "" {
					ui.Text(c, a.pathAddErr).FontSize(12).TextColor(t.Danger)
				}
			})
			dialogFooter(c, func() {
				ui.Button(c.Key("path-add-cancel"), locales.Cancel()).Height(controlHeight).OnClick(func() { a.pathAddOpen = false })
				ui.PrimaryButton(c.Key("path-add-next"), locales.Next()).Height(controlHeight).Disabled(strings.TrimSpace(a.pathAddInput) == "").OnClick(submit)
			})
		})
	})
}
