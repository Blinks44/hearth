package ui

import (
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"golang.org/x/mod/semver"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/versions"
	"github.com/Blinks44/hearth/locales"
)

// node is the Node.js page: the tool's header with where it stands, and
// the installed versions.
func (a *App) node(p page) {
	c := ui.Current()
	tabSig := boundSignal(
		func() int { a.readGeneral(); return a.nodeTab },
		func(v int) { a.nodeTab = v; a.Notify() },
	)
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		a.headerWith(p.title(), p.subtitle(), headerExtras{after: func() {
			ui.Dynamic(func() {
				a.readSnap()
				recommended := ""
				if a.NodeVersions != nil {
					if r, found := a.NodeVersions.Recommended(); found {
						recommended = r.Version
					}
				}
				a.installHeader("node", recommended)
			})
		}})
		hasNode := func() bool {
			a.readSnap()
			_, ok := a.toolState("node")
			return ok
		}
		ui.Show(hasNode, func() {
			a.canvasScroll("node-scroll", func() {
				ui.Column().Style(s.Gap(18), s.Padding(22, 28, 24, 28)).Children(func() {
					ui.Dynamic(func() {
						a.readSnap()
						st, ok := a.toolState("node")
						if !ok {
							return
						}
						st.Tool = "node"
						rows := listed(st.Installations)
						active := inventory.TerminalCopy(st.Installations)
						projs := a.toolProjects("node")
						a.nodeHeader(st.Installations, rows, active, projs)
						toolTabs("node-tabs", tabSig, len(rows), len(projs))
					})
					ui.DynamicOn(tabSig.Get, func(tab int) {
						switch tab {
						case 0:
							columns(12, func() {
								ui.Dynamic(func() {
									a.readSnap()
									st, ok := a.toolState("node")
									if !ok {
										return
									}
									st.Tool = "node"
									rows := listed(st.Installations)
									active := inventory.TerminalCopy(st.Installations)
									ch := func(in inventory.Installation) (string, bool) { return channel(a.NodeVersions, in.Version, c.Now()) }
									a.versionTable(st.Installations, rows, active, ch)
									pathCard("node", st.Installations, active, a.Home)
								})
							}, func() {
								a.availableCard()
								ui.Dynamic(func() {
									a.readSnap()
									st, ok := a.toolState("node")
									if !ok {
										return
									}
									st.Tool = "node"
									rows := listed(st.Installations)
									active := inventory.TerminalCopy(st.Installations)
									a.managerCard(st, rows, active, corepackRow)
									if active >= 0 {
										a.nodeGlobals(st.Installations[active])
									}
								})
							})
						case 1:
							a.availableCard()
						case 2:
							ui.Dynamic(func() {
								a.readSnap()
								st, ok := a.toolState("node")
								if !ok {
									return
								}
								st.Tool = "node"
								a.toolProjectsTab("node", st, a.toolProjects("node"))
							})
						case 3:
							ui.Dynamic(func() {
								a.readSnap()
								st, ok := a.toolState("node")
								if !ok {
									return
								}
								pathCard("node", st.Installations, inventory.TerminalCopy(st.Installations), a.Home)
							})
						}
					})
				})
			})
		}, func() {
			ui.Dynamic(func() {
				a.readSnap()
				a.readGeneral()
				a.toolEmpty("node", "Node.js")
			})
		})
	})
}

// nodeHeader is the logo, the name and how the versions are managed, and
// on the right the cards of where Node stands: installed, in the
// terminal, in a project.
func (a *App) nodeHeader(ins []inventory.Installation, rows []int, active int, projs []toolProject) {
	c := ui.Current()
	badge := func() {
		if active >= 0 && isLTS(a.NodeVersions, ins[active].Version, c.Now()) {
			ui.Text("LTS").Style(s.FontSize(10.5), s.FontWeight(600), s.TextColor(pal.SuccessText), s.Padding(2, 6), s.Radius(5), s.Background(pal.SuccessSoft))
		}
	}
	toolHead("node", "Node.js", badge, managedBy(ins, rows, active), func() {
		stateCard(pal.TextFaint, locales.Installed(), locales.VersionsCount(len(rows)),
			strings.Join(sourceNames(ins, rows, -1), " · "))
		if active >= 0 {
			in := ins[active]
			stateCard(s.Palette.Success, locales.InTerminal(), versionText(in.Version), whichCommand+" node → "+sourceName(in.Source))
		} else {
			stateCard(pal.TextFaint, locales.InTerminal(), "—", locales.NotInPath())
		}
		a.toolProjectCard("node", projs)
	})
}

// availableCard lists the newest version of each supported line, as the
// last version list says, with how each stands to what is installed.
func (a *App) availableCard() {
	c := ui.Current()
	aside := reactiveAside(func() string {
		a.readSnap()
		st, _ := a.toolState("node")
		st.Tool = "node"
		asOf := ""
		if a.NodeVersions != nil && !a.NodeVersions.Fetched.IsZero() {
			asOf = locales.VersionsAsOf(a.NodeVersions.Fetched)
		}
		return a.availableAside(st, asOf)
	})
	listCardHeader(locales.AvailableTitle(), aside, func() {
		ui.Dynamic(func() {
			a.readSnap()
			st, _ := a.toolState("node")
			st.Tool = "node"
			nv := a.NodeVersions
			if nv == nil {
				text := locales.VersionsLoading()
				if a.NodeVersionsErr != "" {
					text = locales.VersionsFailed(a.NodeVersionsErr)
				}
				cardNote(text)
				return
			}
			ins := st.Installations
			rows := listed(ins)
			now := c.Now()
			recommended, _ := nv.Recommended()
			var installed []string
			for _, i := range rows {
				installed = append(installed, ins[i].Version)
			}
			for _, r := range nv.Latest(now) {
				caption, _ := channel(nv, r.Version, now)
				if note := releaseNote(r, nv.Lines[versions.Major(r.Version)], installed, now); note != "" {
					caption += " · " + note
				}
				listRow("v"+r.Version, true, caption, func() {
					if r.Version == recommended.Version {
						ui.Text(locales.TagRecommended()).Style(s.FontSize(10.5), s.FontWeight(500), s.TextColor(pal.AccentInk), s.Padding(1, 6), s.Radius(5), s.Background(pal.AccentSoft), s.SingleLine(true))
					}
					a.installButton(st, r.Version, "v"+r.Version)
				})
			}
		})
		a.customVersionRow("node", "22.14.0")
	})
}

// corepackRow says whether Corepack is on for the Node version in use.
func corepackRow(in inventory.Installation) {
	listRow("Corepack", false, locales.CorepackCaption(), func() {
		if !hasPackage(in, "corepack") && !in.Corepack {
			ui.Text(locales.CorepackMissing()).Style(s.FontSize(12), s.TextColor(pal.TextFaint), s.SingleLine(true))
			return
		}
		stateText(in.Corepack)
	})
}

// nodeGlobals lists the packages installed globally with the Node
// version in use, but those that come with it.
func (a *App) nodeGlobals(in inventory.Installation) {
	a.managedGlobalsCard("node", locales.GlobalPackages(), locales.NoGlobalPackages(), userPackages(in.Packages, in.Version), "npm -g · "+versionText(in.Version))
}

// userPackages are the global packages but those that come with Node
// version node: npm, and Corepack before Node 25, after which it is one
// the user installed with npm install -g.
func userPackages(all []inventory.Package, node string) []inventory.Package {
	major, _ := strconv.Atoi(strings.SplitN(strings.TrimPrefix(node, "v"), ".", 2)[0])
	bundledCorepack := major == 0 || major < 25
	var pkgs []inventory.Package
	for _, p := range all {
		if p.Name != "npm" && (p.Name != "corepack" || !bundledCorepack) {
			pkgs = append(pkgs, p)
		}
	}
	return pkgs
}

func hasPackage(in inventory.Installation, name string) bool {
	for _, p := range in.Packages {
		if p.Name == name {
			return true
		}
	}
	return false
}

func isLTS(nv *versions.Node, version string, now time.Time) bool {
	ch, _ := channel(nv, version, now)
	return strings.HasPrefix(ch, "LTS")
}

// releaseNote says how release r stands to the installed versions: the
// one installed, an update for an older one of its line, or, for a line
// in maintenance, until when it is supported.
func releaseNote(r versions.Release, line versions.Line, installed []string, now time.Time) string {
	newest := ""
	for _, v := range installed {
		switch {
		case v == r.Version:
			return locales.NoteInstalled()
		case versions.Major(v) == versions.Major(r.Version) && (newest == "" || semver.Compare("v"+v, "v"+newest) > 0):
			newest = v
		}
	}
	switch {
	case newest != "":
		return locales.NoteUpdateFor("v" + newest)
	case !line.Maintenance.IsZero() && !now.Before(line.Maintenance) && !line.End.IsZero():
		return locales.NoteSupportUntil(line.End)
	}
	return ""
}

// channel tells a Node version's release line at now, as "LTS · Jod" or
// "Current", and whether its support has ended, by the release schedule
// in nv. Without the schedule, even majors are taken for LTS and odd ones
// for Current, though an even one is Current for its first months.
func channel(nv *versions.Node, version string, now time.Time) (string, bool) {
	major := versions.Major(version)
	if nv != nil {
		if l, ok := nv.Lines[major]; ok {
			ended := l.Ended(now)
			switch {
			case !l.LTS.IsZero() && !now.Before(l.LTS) && l.Codename != "":
				return "LTS · " + l.Codename, ended
			case !l.LTS.IsZero() && !now.Before(l.LTS):
				return "LTS", ended
			}
			return "Current", ended
		}
	}
	switch {
	case major < 0:
		return "", false
	case major%2 == 0:
		return "LTS", false
	}
	return "Current", false
}

// managedBy says how the versions are managed: by the version manager in
// use, if any, and where the other copies came from.
func managedBy(ins []inventory.Installation, rows []int, active int) string {
	vm := ""
	if active >= 0 && ins[active].Source.Kind == inventory.KindVersionManager {
		vm = ins[active].Source.Manager
	}
	for _, i := range rows {
		if vm == "" && ins[i].Source.Kind == inventory.KindVersionManager {
			vm = ins[i].Source.Manager
		}
	}
	names := sourceNames(ins, rows, active)
	if len(names) == 0 {
		return ""
	}
	if vm == "" {
		return locales.InstalledFrom(strings.Join(names, ", "))
	}
	var rest []string
	for _, n := range names {
		if n != vm {
			rest = append(rest, n)
		}
	}
	if len(rest) == 0 {
		return locales.ManagedBy(vm)
	}
	return locales.ManagedBy(vm) + " · " + locales.AlsoFrom(strings.Join(rest, ", "))
}
