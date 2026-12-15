package ui

import (
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"golang.org/x/mod/semver"

	"github.com/Blinks44/hearth/internal/detect"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/locales"
)

// goPage is the Go page: the tool's header with where it stands, the
// versions installed, how the terminal finds go, the versions available,
// the version manager and the commands go install put in GOPATH/bin.
func (a *App) goPage(p page) {
	tabSig := boundSignal(
		func() int { a.readGeneral(); return a.goTab },
		func(v int) { a.goTab = v; a.Notify() },
	)
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		a.headerWith(p.title(), p.subtitle(), headerExtras{after: func() {
			ui.Dynamic(func() {
				a.readSnap()
				a.installHeader("go", a.goRecommended())
			})
		}})
		hasGo := func() bool {
			a.readSnap()
			_, ok := a.toolState("go")
			return ok
		}
		ui.Show(hasGo, func() {
			a.canvasScroll("go-scroll", func() {
				ui.Column().Style(s.Gap(18), s.Padding(22, 28, 24, 28)).Children(func() {
					ui.Dynamic(func() {
						a.readSnap()
						st, ok := a.toolState("go")
						if !ok {
							return
						}
						ins := st.Installations
						rows := listed(ins)
						active := inventory.TerminalCopy(ins)
						projs := a.toolProjects("go")
						a.goHeader(ins, rows, active, projs)
						toolTabs("go-tabs", tabSig, len(rows), len(projs))
					})
					ui.DynamicOn(tabSig.Get, func(tab int) {
						switch tab {
						case 0:
							columns(12, func() {
								ui.Dynamic(func() {
									a.readSnap()
									st, ok := a.toolState("go")
									if !ok {
										return
									}
									ins := st.Installations
									rows := listed(ins)
									active := inventory.TerminalCopy(ins)
									a.versionTable(ins, rows, active, a.goChannel)
									if slices.ContainsFunc(rows, func(i int) bool { return ins[i].Source.Manager == detect.GoToolchain }) {
										toolNote(locales.GoToolchainNote(st.Vars["GOTOOLCHAIN"]))
									}
									pathCard("go", ins, active, a.Home)
								})
							}, func() {
								a.goAvailable()
								ui.Dynamic(func() {
									a.readSnap()
									st, ok := a.toolState("go")
									if !ok {
										return
									}
									ins := st.Installations
									rows := listed(ins)
									active := inventory.TerminalCopy(ins)
									a.managerCard(st, rows, active, nil)
									a.goEnvironment(st)
									if active >= 0 {
										a.managedGlobalsCard("go", locales.GoTools(), locales.NoGoTools(), ins[active].Packages, "GOPATH/bin")
									}
								})
							})
						case 1:
							a.goAvailable()
						case 2:
							ui.Dynamic(func() {
								a.readSnap()
								st, ok := a.toolState("go")
								if !ok {
									return
								}
								a.toolProjectsTab("go", st, a.toolProjects("go"))
							})
						case 3:
							ui.Dynamic(func() {
								a.readSnap()
								st, ok := a.toolState("go")
								if !ok {
									return
								}
								pathCard("go", st.Installations, inventory.TerminalCopy(st.Installations), a.Home)
							})
						}
					})
				})
			})
		}, func() {
			ui.Dynamic(func() {
				a.readSnap()
				a.readGeneral()
				a.toolEmpty("go", "Go")
			})
		})
	})
}

// goHeader is Go's logo, name and how its versions are managed, and the
// cards of where it stands: installed, in the terminal, in a project.
func (a *App) goHeader(ins []inventory.Installation, rows []int, active int, projs []toolProject) {
	toolHead("go", "Go", func() {}, managedBy(ins, rows, active), func() {
		stateCard(pal.TextFaint, locales.Installed(), locales.VersionsCount(len(rows)),
			strings.Join(sourceNames(ins, rows, -1), " · "))
		if active >= 0 {
			in := ins[active]
			via := sourceName(in.Source)
			if first := pathOrder(ins); len(first) > 0 && ins[first[0]].Source.Shim {
				via = ins[first[0]].Source.Manager
			}
			stateCard(s.Palette.Success, locales.InTerminal(), in.Version, "go → "+via)
		} else {
			stateCard(pal.TextFaint, locales.InTerminal(), "—", locales.NotInPath())
		}
		a.toolProjectCard("go", projs)
	})
}

// goChannel tells how a Go copy came and whether its minor line has ended
// support according to go.dev.
func (a *App) goChannel(in inventory.Installation) (string, bool) {
	ended := a.GoVersions.Ended(in.Version)
	if in.Source.Manager == detect.GoToolchain {
		return locales.GoDownloaded(), ended
	}
	return "", ended
}

// goAvailable lists the newest release of each supported Go line, as
// go.dev says, with how each stands to the versions installed.
func (a *App) goAvailable() {
	aside := reactiveAside(func() string {
		a.readSnap()
		st, _ := a.toolState("go")
		st.Tool = "go"
		asOf := ""
		if a.GoVersions != nil && !a.GoVersions.Fetched.IsZero() {
			asOf = locales.VersionsAsOf(a.GoVersions.Fetched)
		}
		return a.availableAside(st, asOf)
	})
	listCardHeader(locales.AvailableTitle(), aside, func() {
		ui.Dynamic(func() {
			a.readSnap()
			st, _ := a.toolState("go")
			st.Tool = "go"
			gv := a.GoVersions
			if gv == nil {
				text := locales.VersionsLoading()
				if a.GoVersionsErr != "" {
					text = locales.VersionsFailed(a.GoVersionsErr)
				}
				cardNote(text)
				return
			}
			ins := st.Installations
			rows := listed(ins)
			active := inventory.TerminalCopy(ins)
			for _, v := range gv.Releases {
				caption, update := goReleaseNote(v, ins, rows, active)
				listRow(v, true, caption, func() {
					if update {
						ui.Text(locales.TagRecommended()).Style(s.FontSize(10.5), s.FontWeight(500), s.TextColor(pal.AccentInk), s.Padding(1, 6), s.Radius(5), s.Background(pal.AccentSoft), s.SingleLine(true))
					}
					a.installButton(st, v, "go"+v)
				})
			}
		})
		a.customVersionRow("go", "1.24.0")
	})
}

// goReleaseNote says how Go release v stands to the copies at rows: one
// installed, an update for the newest copy of its line (recommended when
// that is the one in use), or a newer line than any copy.
func goReleaseNote(v string, ins []inventory.Installation, rows []int, active int) (string, bool) {
	line := semver.MajorMinor("v" + v)
	newest := -1
	for _, i := range rows {
		in := ins[i]
		switch {
		case in.Version == v:
			return locales.NoteInstalled(), false
		case semver.MajorMinor("v"+in.Version) == line && (newest < 0 || semver.Compare("v"+in.Version, "v"+ins[newest].Version) > 0):
			newest = i
		}
	}
	switch {
	case newest < 0 && olderRelease(v, ins, rows):
		return "", false
	case newest < 0:
		return locales.NoteNewLine(), false
	case semver.Compare("v"+ins[newest].Version, "v"+v) < 0:
		return locales.NoteUpdateFor(copyVersion(ins[newest])), active >= 0 && ins[active].Version == ins[newest].Version
	}
	return "", false
}

// olderRelease reports that a copy at rows is newer than release v: v is
// then no new line to go to.
func olderRelease(v string, ins []inventory.Installation, rows []int) bool {
	return slices.ContainsFunc(rows, func(i int) bool { return semver.Compare("v"+ins[i].Version, "v"+v) > 0 })
}

// goRecommended is the newest Go release, as go.dev says.
func (a *App) goRecommended() string {
	if a.GoVersions == nil || len(a.GoVersions.Releases) == 0 {
		return ""
	}
	return a.GoVersions.Releases[0]
}

// goEnvironment shows GOPATH, GOBIN, GOMODCACHE and GOTOOLCHAIN as go env reports them.
func (a *App) goEnvironment(st inventory.ToolState) {
	listCard(locales.GoEnvironment(), "go env", func() {
		for _, name := range []string{"GOPATH", "GOBIN", "GOMODCACHE"} {
			path := st.Vars[name]
			caption := locales.MobileUnset()
			if path != "" {
				caption = tilde(path, a.Home)
			}
			n, p := name, path
			listRow(n, true, caption, func() {
				if p != "" {
					a.pathActions("go-"+n, p)
				}
			})
		}
		toolchain := st.Vars["GOTOOLCHAIN"]
		if toolchain == "" {
			toolchain = locales.MobileUnset()
		}
		listRow("GOTOOLCHAIN", true, toolchain, func() {})
	})
}
