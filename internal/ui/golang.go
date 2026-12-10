package ui

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"golang.org/x/mod/semver"

	"github.com/Blinks44/hearth/internal/detect"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/locales"
)

// goPage is the Go page: the tool's header with where it stands, the
// versions installed, how the terminal finds go, the versions available,
// the version manager and the commands go install put in GOPATH/bin.
func (a *App) goPage(c *ui.Context, p page) {
	ui.Column(c).Fill().Children(func() {
		a.headerWith(c, p.title(), p.subtitle(), headerExtras{after: func() { a.installHeader(c, "go", a.goRecommended()) }})
		st, ok := a.toolState("go")
		if !ok {
			a.toolEmpty(c, "go", "Go")
			return
		}
		ins := st.Installations
		rows := listed(ins)
		active := inventory.TerminalCopy(ins)
		projs := a.toolProjects("go")
		a.canvasScroll(c, "go-scroll", func() {
			ui.Column(c).Gap(18).Padding(22, 28, 24, 28).Children(func() {
				a.goHeader(c, ins, rows, active, projs)
				toolTabs(c, "go-tabs", &a.goTab, len(rows), len(projs))
				switch a.goTab {
				case 0:
					columns(c, 12, func() {
						a.versionTable(c, ins, rows, active, a.goChannel)
						if slices.ContainsFunc(rows, func(i int) bool { return ins[i].Source.Manager == detect.GoToolchain }) {
							toolNote(c, locales.GoToolchainNote(st.Vars["GOTOOLCHAIN"]))
						}
						pathCard(c, "go", ins, active, a.Home)
					}, func() {
						a.goAvailable(c, st, rows, active)
						a.managerCard(c, st, rows, active, nil)
						a.goEnvironment(c, st)
						if active >= 0 {
							a.managedGlobalsCard(c, "go", locales.GoTools(), locales.NoGoTools(), ins[active].Packages, "GOPATH/bin")
						}
					})
				case 1:
					a.goAvailable(c, st, rows, active)
				case 2:
					a.toolProjectsTab(c, "go", st, projs)
				case 3:
					pathCard(c, "go", ins, active, a.Home)
				}
			})
		})
	})
}

// goHeader is Go's logo, name and how its versions are managed, and the
// cards of where it stands: installed, in the terminal, in a project.
func (a *App) goHeader(c *ui.Context, ins []inventory.Installation, rows []int, active int, projs []toolProject) {
	t := c.Theme()
	pal := Colors(t)
	toolHead(c, "go", "Go", func() {}, managedBy(ins, rows, active), func() {
		stateCard(c, pal.TextFaint, locales.Installed(), locales.VersionsCount(len(rows)),
			strings.Join(sourceNames(ins, rows, -1), " · "))
		if active >= 0 {
			in := ins[active]
			via := sourceName(in.Source)
			if first := pathOrder(ins); len(first) > 0 && ins[first[0]].Source.Shim {
				via = ins[first[0]].Source.Manager
			}
			stateCard(c, t.Success, locales.InTerminal(), in.Version, "go → "+via)
		} else {
			stateCard(c, pal.TextFaint, locales.InTerminal(), "—", locales.NotInPath())
		}
		a.toolProjectCard(c, "go", projs)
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
func (a *App) goAvailable(c *ui.Context, st inventory.ToolState, rows []int, active int) {
	ins := st.Installations
	pal := Colors(c.Theme())
	gv := a.GoVersions
	asOf := ""
	if gv != nil && !gv.Fetched.IsZero() {
		asOf = locales.VersionsAsOf(gv.Fetched)
	}
	listCard(c, locales.AvailableTitle(), a.availableAside(st, asOf), func() {
		if gv == nil {
			text := locales.VersionsLoading()
			if a.GoVersionsErr != "" {
				text = locales.VersionsFailed(a.GoVersionsErr)
			}
			cardNote(c, text)
			a.customVersionRow(c, st, "1.24.0")
			return
		}
		for _, v := range gv.Releases {
			caption, update := goReleaseNote(v, ins, rows, active)
			listRow(c, v, true, caption, func() {
				if update {
					ui.Text(c, locales.TagRecommended()).FontSize(10.5).FontWeight(500).TextColor(pal.AccentInk).
						Padding(1, 6).Radius(5).Background(pal.AccentSoft).SingleLine()
				}
				a.installButton(c, st, v, "go"+v)
			})
		}
		a.customVersionRow(c, st, "1.24.0")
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
func (a *App) goEnvironment(c *ui.Context, st inventory.ToolState) {
	listCard(c, locales.GoEnvironment(), "go env", func() {
		for _, name := range []string{"GOPATH", "GOBIN", "GOMODCACHE"} {
			path := st.Vars[name]
			caption := locales.MobileUnset()
			if path != "" {
				caption = tilde(path, a.Home)
			}
			n, p := name, path
			listRow(c, n, true, caption, func() {
				if p != "" {
					a.pathActions(c, "go-"+n, p)
				}
			})
		}
		toolchain := st.Vars["GOTOOLCHAIN"]
		if toolchain == "" {
			toolchain = locales.MobileUnset()
		}
		listRow(c, "GOTOOLCHAIN", true, toolchain, func() {})
	})
}
