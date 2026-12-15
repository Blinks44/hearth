package ui

import (
	"path/filepath"
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"golang.org/x/mod/semver"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/locales"
)

// bun is the Bun page: the tool's header with where it stands, the copies
// installed, how the terminal finds bun, the newest version, how the
// script installed it and the global packages.
func (a *App) bun(p page) {
	tabSig := boundSignal(
		func() int { a.readGeneral(); return a.bunTab },
		func(v int) { a.bunTab = v; a.Notify() },
	)
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
		a.headerWith(p.title(), p.subtitle(), headerExtras{after: func() {
			ui.Dynamic(func() {
				a.readSnap()
				a.installHeader("bun", a.bunRecommended())
			})
		}})
		hasBun := func() bool {
			a.readSnap()
			_, ok := a.toolState("bun")
			return ok
		}
		ui.Show(hasBun, func() {
			a.canvasScroll("bun-scroll", func() {
				ui.Column().Style(style.Gap(18), style.Padding(22, 28, 24, 28)).Children(func() {
					ui.Dynamic(func() {
						a.readSnap()
						st, ok := a.toolState("bun")
						if !ok {
							return
						}
						ins := st.Installations
						rows := listed(ins)
						active := inventory.TerminalCopy(ins)
						projs := a.toolProjects("bun")
						a.bunHeader(ins, rows, active, projs)
						toolTabs("bun-tabs", tabSig, len(rows), len(projs))
					})
					ui.DynamicOn(tabSig.Get, func(tab int) {
						switch tab {
						case 0:
							columns(12, func() {
								ui.Dynamic(func() {
									a.readSnap()
									st, ok := a.toolState("bun")
									if !ok {
										return
									}
									ins := st.Installations
									rows := listed(ins)
									active := inventory.TerminalCopy(ins)
									a.versionTable(ins, rows, active, func(in inventory.Installation) (string, bool) { return bunChannel(in.Version) })
									if note := bunNote(ins, rows); note != "" {
										toolNote(note)
									}
									pathCard("bun", ins, active, a.Home)
								})
							}, func() {
								a.bunAvailable()
								ui.Dynamic(func() {
									a.readSnap()
									st, ok := a.toolState("bun")
									if !ok {
										return
									}
									ins := st.Installations
									rows := listed(ins)
									active := inventory.TerminalCopy(ins)
									a.managerCard(st, rows, active, nil)
									if active >= 0 {
										a.bunInstall(ins[active])
										a.managedGlobalsCard("bun", locales.GlobalPackages(), locales.NoGlobalPackages(), ins[active].Packages, "bun add -g")
									}
								})
							})
						case 1:
							a.bunAvailable()
						case 2:
							ui.Dynamic(func() {
								a.readSnap()
								st, ok := a.toolState("bun")
								if !ok {
									return
								}
								a.toolProjectsTab("bun", st, a.toolProjects("bun"))
							})
						case 3:
							ui.Dynamic(func() {
								a.readSnap()
								st, ok := a.toolState("bun")
								if !ok {
									return
								}
								pathCard("bun", st.Installations, inventory.TerminalCopy(st.Installations), a.Home)
							})
						}
					})
				})
			})
		}, func() {
			ui.Dynamic(func() {
				a.readSnap()
				a.readGeneral()
				a.toolEmpty("bun", "Bun")
			})
		})
	})
}

// bunHeader is Bun's logo, name and how it was installed, and the cards
// of where it stands: installed, in the terminal, in a project.
func (a *App) bunHeader(ins []inventory.Installation, rows []int, active int, projs []toolProject) {
	subtitle := managedBy(ins, rows, active)
	if active >= 0 && ins[active].Source.Manager == inventory.ScriptInstall {
		subtitle = locales.BunScriptInstalled(tilde(ins[active].Source.Root, a.Home))
		if rest := sourceNames(ins, rows, active)[1:]; len(rest) > 0 {
			subtitle += " · " + locales.AlsoFrom(strings.Join(rest, ", "))
		}
	}
	toolHead("bun", "Bun", func() {}, subtitle, func() {
		stateCard(pal.TextFaint, locales.Installed(), locales.CopiesCount(len(rows)),
			strings.Join(sourceNames(ins, rows, -1), " · "))
		if active >= 0 {
			in := ins[active]
			where := sourceName(in.Source)
			if in.Source.Manager == inventory.ScriptInstall {
				where = tilde(in.Source.Root, a.Home)
			}
			stateCard(style.Palette.Success, locales.InTerminal(), versionText(in.Version), whichCommand+" bun → "+where)
		} else {
			stateCard(pal.TextFaint, locales.InTerminal(), "—", locales.NotInPath())
		}
		a.toolProjectCard("bun", projs)
	})
}

// bunChannel tells a Bun version's channel: canary builds name it, the
// rest are stable. Bun's support does not end by line.
func bunChannel(version string) (string, bool) {
	switch {
	case version == "":
		return "", false
	case strings.Contains(version, "canary"):
		return "canary", false
	}
	return locales.ChannelStable(), false
}

// bunNote explains how the copies at rows are updated and removed: the
// script's by bun upgrade, npm's with the Node version it lies in.
func bunNote(ins []inventory.Installation, rows []int) string {
	var notes []string
	if slices.ContainsFunc(rows, func(i int) bool { return ins[i].Source.Manager == inventory.ScriptInstall }) {
		notes = append(notes, locales.BunUpgradeNote())
	}
	if slices.ContainsFunc(rows, func(i int) bool { return ins[i].Source.Manager == "npm" }) {
		notes = append(notes, locales.BunNpmNote())
	}
	return strings.Join(notes, " ")
}

// bunAvailable shows Bun's newest stable version, as the npm registry
// says, and how it stands to the copy in use; and the canary channel.
func (a *App) bunAvailable() {
	aside := reactiveAside(func() string {
		a.readSnap()
		st, _ := a.toolState("bun")
		st.Tool = "bun"
		asOf := ""
		if a.BunLatest != nil && !a.BunLatest.Fetched.IsZero() {
			asOf = locales.VersionsAsOf(a.BunLatest.Fetched)
		}
		return a.availableAside(st, asOf)
	})
	listCardHeader(locales.AvailableTitle(), aside, func() {
		ui.Dynamic(func() {
			a.readSnap()
			st, _ := a.toolState("bun")
			st.Tool = "bun"
			latest := a.BunLatest
			if latest == nil {
				text := locales.VersionsLoading()
				if a.BunLatestErr != "" {
					text = locales.VersionsFailed(a.BunLatestErr)
				}
				cardNote(text)
				return
			}
			ins := st.Installations
			rows := listed(ins)
			active := inventory.TerminalCopy(ins)
			caption := locales.ChannelStable()
			update := false
			switch {
			case slices.ContainsFunc(rows, func(i int) bool { return ins[i].Version == latest.Version }):
				caption += " · " + locales.NoteInstalled()
			case active >= 0 && ins[active].Version != "" &&
				semver.Compare("v"+ins[active].Version, "v"+latest.Version) < 0:
				caption += " · " + locales.NoteUpdateFor(versionText(ins[active].Version))
				update = true
			}
			listRow(versionText(latest.Version), true, caption, func() {
				if update {
					ui.Text(locales.TagRecommended()).Style(style.FontSize(10.5), style.FontWeight(500), style.TextColor(pal.AccentInk), style.Padding(1, 6), style.Radius(5), style.Background(pal.AccentSoft), style.SingleLine(true))
				}
				a.installButton(st, latest.Version, versionText(latest.Version))
			})
			listRow("canary", true, locales.BunCanary(), func() {})
		})
		a.customVersionRow("bun", "1.2.0")
	})
}

// bunInstall shows where Bun's install script put the copy in use and how
// the terminal finds it; nothing for a copy from elsewhere.
func (a *App) bunInstall(in inventory.Installation) {
	if in.Source.Manager != inventory.ScriptInstall {
		return
	}
	value := func(key, s, rawPath, openPath string) func() {
		return func() {
			ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
				ui.Text(s).Style(style.Font(FontMono), style.FontSize(11.5), style.TextColor(pal.TextFaint), style.SingleLine(true))
				if openPath != "" && a.canOpenFile() {
					iconButton("external-link", locales.OpenFile(filepath.Base(openPath))).
						OnClick(func() { a.openFile(openPath) })
				}
				if rawPath != "" {
					a.pathActions(key, rawPath)
				}
			})
		}
	}
	listCard(locales.InstallScriptTitle(), "bun.sh/install", func() {
		listRow(locales.InstallFolder(), false, "BUN_INSTALL", value("bun-root", tilde(in.Source.Root, a.Home), in.Source.Root, ""))
		caption := ""
		if in.PathFile != "" {
			caption = locales.PathLineIn(tilde(in.PathFile, a.Home))
		}
		binDir := filepath.Dir(in.Path)
		listRow(locales.AddedToPath(), false, caption, value("bun-path", tilde(binDir, a.Home), binDir, in.PathFile))
	})
}

// bunRecommended is Bun's newest stable version.
func (a *App) bunRecommended() string {
	if a.BunLatest == nil {
		return ""
	}
	return a.BunLatest.Version
}
