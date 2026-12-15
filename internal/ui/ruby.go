package ui

import (
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/locales"
)

// ruby is the Ruby page: the tool's header with where it stands, the
// copies installed, how the terminal finds ruby, the versions
// available, the version manager and gems.
func (a *App) ruby(p page) {
	c := ui.Current()
	tabSig := boundSignal(
		func() int { a.readGeneral(); return a.rubyTab },
		func(v int) { a.rubyTab = v; a.Notify() },
	)
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		a.headerWith(p.title(), p.subtitle(), headerExtras{after: func() {
			ui.Dynamic(func() {
				a.readSnap()
				a.installHeader("ruby", a.RubyVersions.Newest(c.Now()))
			})
		}})
		hasRuby := func() bool {
			a.readSnap()
			_, ok := a.toolState("ruby")
			return ok
		}
		ui.Show(hasRuby, func() {
			a.canvasScroll("ruby-scroll", func() {
				ui.Column().Style(s.Gap(18), s.Padding(22, 28, 24, 28)).Children(func() {
					ui.Dynamic(func() {
						a.readSnap()
						st, ok := a.toolState("ruby")
						if !ok {
							return
						}
						ins := st.Installations
						rows := listed(ins)
						active := inventory.TerminalCopy(ins)
						projs := a.toolProjects("ruby")
						a.rubyHeader(ins, rows, active, projs)
						toolTabs("ruby-tabs", tabSig, len(rows), len(projs))
					})
					ui.DynamicOn(tabSig.Get, func(tab int) {
						switch tab {
						case 0:
							columns(12, func() {
								ui.Dynamic(func() {
									a.readSnap()
									st, ok := a.toolState("ruby")
									if !ok {
										return
									}
									ins := st.Installations
									rows := listed(ins)
									active := inventory.TerminalCopy(ins)
									a.versionTable(ins, rows, active, a.rubyChannel())
									if slices.ContainsFunc(rows, func(i int) bool { return inventory.NeededBySystem(ins[i]) }) {
										toolNote(locales.RubySystemNote())
									}
									pathCard("ruby", ins, active, a.Home)
								})
							}, func() {
								a.rubyAvailable()
								ui.Dynamic(func() {
									a.readSnap()
									st, ok := a.toolState("ruby")
									if !ok {
										return
									}
									ins := st.Installations
									rows := listed(ins)
									active := inventory.TerminalCopy(ins)
									a.managerCard(st, rows, active, nil)
									a.rubyBundler(st, ins, active)
									if active >= 0 {
										a.managedGlobalsCard("ruby", locales.RubyGems(copyVersion(ins[active])), locales.RubyNoGems(), ins[active].Packages, "gem install")
									}
								})
							})
						case 1:
							a.rubyAvailable()
						case 2:
							ui.Dynamic(func() {
								a.readSnap()
								st, ok := a.toolState("ruby")
								if !ok {
									return
								}
								a.toolProjectsTab("ruby", st, a.toolProjects("ruby"))
							})
						case 3:
							ui.Dynamic(func() {
								a.readSnap()
								st, ok := a.toolState("ruby")
								if !ok {
									return
								}
								pathCard("ruby", st.Installations, inventory.TerminalCopy(st.Installations), a.Home)
							})
						}
					})
				})
			})
		}, func() {
			ui.Dynamic(func() {
				a.readSnap()
				a.readGeneral()
				a.toolEmpty("ruby", "Ruby")
			})
		})
	})
}

// rubyHeader is Ruby's logo, name and how its versions are managed,
// and the cards of where it stands: installed, in the terminal, in a
// project.
func (a *App) rubyHeader(ins []inventory.Installation, rows []int, active int, projs []toolProject) {
	toolHead("ruby", "Ruby", func() {}, managedBy(ins, rows, active), func() {
		stateCard(pal.TextFaint, locales.Installed(), locales.CopiesCount(len(rows)),
			strings.Join(sourceNames(ins, rows, -1), " · "))
		if active >= 0 {
			in := ins[active]
			stateCard(s.Palette.Success, locales.InTerminal(), copyVersion(in), "ruby → "+sourceName(in.Source))
		} else {
			stateCard(pal.TextFaint, locales.InTerminal(), "—", locales.NotInPath())
		}
		a.toolProjectCard("ruby", projs)
	})
}

// rubyChannel marks versions whose security support has ended.
func (a *App) rubyChannel() func(inventory.Installation) (string, bool) {
	c := ui.Current()
	return func(in inventory.Installation) (string, bool) {
		if a.RubyVersions != nil {
			if l, ok := a.RubyVersions.Line(in.Version); ok && l.Ended(c.Now()) {
				return "", true
			}
		}
		return "", false
	}
}

// rubyAvailable lists the newest release of each line released and still
// supported, newest first, with how each stands to the copies installed.
func (a *App) rubyAvailable() {
	c := ui.Current()
	aside := reactiveAside(func() string {
		a.readSnap()
		st, _ := a.toolState("ruby")
		st.Tool = "ruby"
		asOf := ""
		if a.RubyVersions != nil && !a.RubyVersions.Fetched.IsZero() {
			asOf = locales.VersionsAsOf(a.RubyVersions.Fetched)
		}
		return a.availableAside(st, asOf)
	})
	listCardHeader(locales.AvailableTitle(), aside, func() {
		ui.Dynamic(func() {
			a.readSnap()
			st, _ := a.toolState("ruby")
			st.Tool = "ruby"
			if a.RubyVersions == nil {
				text := locales.VersionsLoading()
				if a.RubyVersionsErr != "" {
					text = locales.VersionsFailed(a.RubyVersionsErr)
				}
				cardNote(text)
				return
			}
			ins := st.Installations
			rows := listed(ins)
			active := inventory.TerminalCopy(ins)
			now := c.Now()
			for _, l := range a.RubyVersions.Lines {
				if l.Latest == "" || l.Ended(now) || !l.Release.IsZero() && now.Before(l.Release) {
					continue
				}
				caption, update := goReleaseNote(l.Latest, ins, rows, active)
				listRow(l.Latest, true, caption, func() {
					if update {
						ui.Text(locales.TagRecommended()).Style(s.FontSize(10.5), s.FontWeight(500), s.TextColor(pal.AccentInk), s.Padding(1, 6), s.Radius(5), s.Background(pal.AccentSoft), s.SingleLine(true))
					}
					a.installButton(st, l.Latest, l.Latest)
				})
			}
		})
		a.customVersionRow("ruby", "3.4.1")
	})
}

// rubyBundler shows whether Bundler is on PATH and offers to install it
// when absent.
func (a *App) rubyBundler(st inventory.ToolState, ins []inventory.Installation, active int) {
	ver := ""
	if active >= 0 {
		for _, pkg := range ins[active].Packages {
			if pkg.Name == "bundler" {
				ver = pkg.Version
				break
			}
		}
	}
	listCard("Bundler", ver, func() {
		if path := st.Vars["bundle"]; path != "" {
			listRow("bundle", true, tilde(path, a.Home), func() {
				a.pathActions("ruby-bundle", path)
			})
			return
		}
		if a.canInstallTool("bundler") {
			listRow("Bundler", false, locales.NotInPath(), func() { a.installToolIconButton("bundler") })
			return
		}
		cardNote(locales.RubyNoBundler())
	})
}
