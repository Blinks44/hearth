package ui

import (
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"golang.org/x/mod/semver"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/locales"
)

// python is the Python page: the tool's header with where it stands, the
// copies installed, how the terminal finds python, the versions
// available, the version manager and the tools uv and pipx installed.
func (a *App) python(p page) {
	c := ui.Current()
	tabSig := boundSignal(
		func() int { a.readGeneral(); return a.pythonTab },
		func(v int) { a.pythonTab = v; a.Notify() },
	)
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		a.headerWith(p.title(), p.subtitle(), headerExtras{after: func() {
			ui.Dynamic(func() {
				a.readSnap()
				a.installHeader("python", a.PythonVersions.Newest(c.Now()))
			})
		}})
		hasPython := func() bool {
			a.readSnap()
			_, ok := a.toolState("python")
			return ok
		}
		ui.Show(hasPython, func() {
			a.canvasScroll("python-scroll", func() {
				ui.Column().Style(s.Gap(18), s.Padding(22, 28, 24, 28)).Children(func() {
					ui.Dynamic(func() {
						a.readSnap()
						st, ok := a.toolState("python")
						if !ok {
							return
						}
						ins := st.Installations
						rows := listed(ins)
						active := inventory.TerminalCopy(ins)
						projs := a.toolProjects("python")
						a.pythonHeader(ins, rows, active, projs)
						toolTabs("python-tabs", tabSig, len(rows), len(projs))
					})
					ui.DynamicOn(tabSig.Get, func(tab int) {
						switch tab {
						case 0:
							columns(12, func() {
								ui.Dynamic(func() {
									a.readSnap()
									st, ok := a.toolState("python")
									if !ok {
										return
									}
									ins := st.Installations
									rows := listed(ins)
									active := inventory.TerminalCopy(ins)
									a.versionTable(ins, rows, active, a.pythonChannel())
									if slices.ContainsFunc(rows, func(i int) bool { return ins[i].Source.Kind == inventory.KindSystem }) {
										toolNote(locales.PythonSystemNote())
									}
									pathCard(pythonCommand, ins, active, a.Home)
								})
							}, func() {
								a.pythonAvailable()
								ui.Dynamic(func() {
									a.readSnap()
									st, ok := a.toolState("python")
									if !ok {
										return
									}
									ins := st.Installations
									rows := listed(ins)
									active := inventory.TerminalCopy(ins)
									a.managerCard(st, rows, active, nil)
									if active >= 0 {
										a.managedGlobalsCard("python", locales.PythonTools(), locales.NoPythonTools(), ins[active].Packages, "uv tool · pipx")
									}
								})
							})
						case 1:
							a.pythonAvailable()
						case 2:
							ui.Dynamic(func() {
								a.readSnap()
								st, ok := a.toolState("python")
								if !ok {
									return
								}
								a.toolProjectsTab("python", st, a.toolProjects("python"))
							})
						case 3:
							ui.Dynamic(func() {
								a.readSnap()
								st, ok := a.toolState("python")
								if !ok {
									return
								}
								pathCard(pythonCommand, st.Installations, inventory.TerminalCopy(st.Installations), a.Home)
							})
						}
					})
				})
			})
		}, func() {
			ui.Dynamic(func() {
				a.readSnap()
				a.readGeneral()
				a.toolEmpty("python", "Python")
			})
		})
	})
}

// pythonHeader is Python's logo, name and how its versions are managed,
// and the cards of where it stands: installed, in the terminal, in a
// project.
func (a *App) pythonHeader(ins []inventory.Installation, rows []int, active int, projs []toolProject) {
	toolHead("python", "Python", func() {}, managedBy(ins, rows, active), func() {
		stateCard(pal.TextFaint, locales.Installed(), locales.CopiesCount(len(rows)),
			strings.Join(sourceNames(ins, rows, -1), " · "))
		if active >= 0 {
			in := ins[active]
			stateCard(s.Palette.Success, locales.InTerminal(), copyVersion(in), pythonCommand+" → "+sourceName(in.Source))
		} else {
			stateCard(pal.TextFaint, locales.InTerminal(), "—", locales.NotInPath())
		}
		a.toolProjectCard("python", projs)
	})
}

// pythonChannel tells until when a copy's line gets security fixes, and
// whether they have ended, by the release lines known.
func (a *App) pythonChannel() func(inventory.Installation) (string, bool) {
	c := ui.Current()
	return func(in inventory.Installation) (string, bool) {
		if a.PythonVersions == nil {
			return "", false
		}
		l, ok := a.PythonVersions.Line(in.Version)
		switch {
		case !ok:
			return "", false
		case l.Ended(c.Now()):
			return "", true
		case l.End.IsZero():
			return "", false
		}
		return locales.SupportUntilYear(strconv.Itoa(l.End.Year())), false
	}
}

// pythonAvailable lists the newest release of each line still supported,
// newest first, with how each stands to the copies installed.
func (a *App) pythonAvailable() {
	c := ui.Current()
	aside := reactiveAside(func() string {
		a.readSnap()
		st, _ := a.toolState("python")
		st.Tool = "python"
		asOf := ""
		if a.PythonVersions != nil && !a.PythonVersions.Fetched.IsZero() {
			asOf = locales.VersionsAsOf(a.PythonVersions.Fetched)
		}
		return a.availableAside(st, asOf)
	})
	listCardHeader(locales.AvailableTitle(), aside, func() {
		ui.Dynamic(func() {
			a.readSnap()
			st, _ := a.toolState("python")
			st.Tool = "python"
			pv := a.PythonVersions
			if pv == nil {
				text := locales.VersionsLoading()
				if a.PythonVersionsErr != "" {
					text = locales.VersionsFailed(a.PythonVersionsErr)
				}
				cardNote(text)
				return
			}
			ins := st.Installations
			rows := listed(ins)
			active := inventory.TerminalCopy(ins)
			now := c.Now()
			for _, l := range pv.Lines {
				if l.Latest == "" || l.Ended(now) || !l.Release.IsZero() && now.Before(l.Release) {
					continue
				}
				caption, update := pythonReleaseNote(l.Latest, l.Cycle, ins, rows, active)
				listRow(l.Latest, true, caption, func() {
					if update {
						ui.Text(locales.TagRecommended()).Style(s.FontSize(10.5), s.FontWeight(500), s.TextColor(pal.AccentInk), s.Padding(1, 6), s.Radius(5), s.Background(pal.AccentSoft), s.SingleLine(true))
					}
					a.installButton(st, l.Latest, l.Latest)
				})
			}
		})
		a.customVersionRow("python", "3.13.1")
	})
}

// pythonReleaseNote says how release v of line cycle stands to the copies
// at rows: one installed, an update for the newest copy of its line
// (recommended when that is the one in use), or a newer line than any copy.
func pythonReleaseNote(v, cycle string, ins []inventory.Installation, rows []int, active int) (string, bool) {
	newest := -1
	for _, i := range rows {
		in := ins[i]
		switch {
		case in.Version == v:
			return locales.NoteInstalled(), false
		case strings.HasPrefix(in.Version, cycle+".") && (newest < 0 || semver.Compare("v"+in.Version, "v"+ins[newest].Version) > 0):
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

// setting is a manager's setting as its card shows it.
type setting struct {
	title, caption string
	on             bool
}

// managerSettings are the settings of m that change which version runs,
// as known: uv's of downloading Pythons and preferring its own.
func managerSettings(m inventory.Manager) []setting {
	var out []setting
	if v, ok := m.Settings["python-downloads"]; ok {
		out = append(out, setting{locales.UvDownloads(), locales.UvDownloadsCaption(), v == "automatic"})
	}
	if v, ok := m.Settings["python-preference"]; ok {
		out = append(out, setting{locales.UvPrefer(), locales.UvPreferCaption(), v == "managed" || v == "only-managed"})
	}
	return out
}
