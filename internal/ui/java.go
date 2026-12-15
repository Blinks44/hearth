package ui

import (
	"cmp"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/locales"
)

// javaPage is the Java page: the JDKs installed and their vendors, how
// the terminal finds java, JAVA_HOME, the Temurin lines available, the
// version manager and the build tools on PATH.
func (a *App) javaPage(p page) {
	c := ui.Current()
	tabSig := boundSignal(
		func() int { a.readGeneral(); return a.javaTab },
		func(v int) { a.javaTab = v; a.Notify() },
	)
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		a.headerWith(p.title(), p.subtitle(), headerExtras{after: func() {
			ui.Dynamic(func() {
				a.readSnap()
				a.installHeader("java", a.javaLine(c.Now()))
			})
		}})
		hasJava := func() bool {
			a.readSnap()
			_, ok := a.toolState("java")
			return ok
		}
		ui.Show(hasJava, func() {
			a.canvasScroll("java-scroll", func() {
				ui.Column().Style(s.Gap(18), s.Padding(22, 28, 24, 28)).Children(func() {
					ui.Dynamic(func() {
						a.readSnap()
						st, ok := a.toolState("java")
						if !ok {
							return
						}
						ins := st.Installations
						rows, active := listed(ins), inventory.TerminalCopy(ins)
						projs := a.toolProjects("java")
						a.javaHeader(ins, rows, active, projs)
						toolTabs("java-tabs", tabSig, len(rows), len(projs))
					})
					ui.DynamicOn(tabSig.Get, func(tab int) {
						switch tab {
						case 0:
							columns(12, func() {
								ui.Dynamic(func() {
									a.readSnap()
									st, ok := a.toolState("java")
									if !ok {
										return
									}
									ins := st.Installations
									rows, active := listed(ins), inventory.TerminalCopy(ins)
									a.versionTable(ins, rows, active, a.javaChannel())
									toolNote(locales.JavaHomeNote())
									a.javaPath(st, active)
								})
							}, func() {
								a.javaAvailable()
								ui.Dynamic(func() {
									a.readSnap()
									st, ok := a.toolState("java")
									if !ok {
										return
									}
									ins := st.Installations
									rows, active := listed(ins), inventory.TerminalCopy(ins)
									a.managerCard(st, rows, active, nil)
									listCard(locales.JavaBuilders(), "", func() {
										shown := 0
										for _, b := range []struct{ id, cmd string }{{"gradle", "gradle"}, {"maven", "mvn"}} {
											if path := st.Vars[b.cmd]; path != "" {
												listRow(b.cmd, false, tilde(path, a.Home), func() {
													a.pathActions("java-"+b.cmd, path)
												})
												shown++
											} else if a.canInstallTool(b.id) {
												listRow(setupTitle(b.id), false, "", func() { a.installToolIconButton(b.id) })
												shown++
											}
										}
										if shown == 0 {
											cardNote(locales.JavaNoBuilders())
										}
									})
								})
							})
						case 1:
							a.javaAvailable()
						case 2:
							ui.Dynamic(func() {
								a.readSnap()
								st, ok := a.toolState("java")
								if !ok {
									return
								}
								a.toolProjectsTab("java", st, a.toolProjects("java"))
							})
						case 3:
							ui.Dynamic(func() {
								a.readSnap()
								st, ok := a.toolState("java")
								if !ok {
									return
								}
								a.javaPath(st, inventory.TerminalCopy(st.Installations))
							})
						}
					})
				})
			})
		}, func() {
			ui.Dynamic(func() {
				a.readSnap()
				a.readGeneral()
				a.toolEmpty("java", "Java")
			})
		})
	})
}

// javaHome is the JDK JAVA_HOME names in the terminal, symlinks resolved
// when it exists; "" when unset.
func (a *App) javaHome() string {
	if a.Snapshot != nil {
		if st, ok := a.Snapshot.Tool("java"); ok {
			if v := st.Vars["JAVA_HOME_REAL"]; v != "" {
				return v
			}
			return st.Vars["JAVA_HOME"]
		}
	}
	return ""
}

// javaHeader is Java's logo, name and how its versions are managed, and
// the cards of where it stands: installed, in the terminal, in a project.
func (a *App) javaHeader(ins []inventory.Installation, rows []int, active int, projs []toolProject) {
	toolHead("java", "Java", func() {}, managedBy(ins, rows, active), func() {
		stateCard(pal.TextFaint, locales.Installed(), locales.JavaCount(len(rows)), strings.Join(sourceNames(ins, rows, -1), " · "))
		v, via, dot := "—", locales.NotInPath(), pal.TextFaint
		if active >= 0 {
			v, via, dot = copyVersion(ins[active]), "java → "+sourceName(ins[active].Source), s.Palette.Success
		}
		stateCard(dot, locales.InTerminal(), v, via)
		a.toolProjectCard("java", projs)
	})
}

// javaChannel returns a JDK's vendor and whether its Temurin line has
// reached end of life, for the version table.
func (a *App) javaChannel() func(inventory.Installation) (string, bool) {
	c := ui.Current()
	now := c.Now()
	return func(in inventory.Installation) (string, bool) {
		vendor := ""
		if in.Java != nil {
			vendor = in.Java.Vendor
		}
		ended := false
		if a.JavaVersions != nil && in.Version != "" {
			l, ok := a.JavaVersions.Line(in.Version)
			if !ok && strings.HasPrefix(in.Version, "1.") {
				l, ok = a.JavaVersions.Line(strings.TrimPrefix(in.Version, "1."))
			}
			ended = ok && l.Ended(now)
		}
		return vendor, ended
	}
}

// javaPath is how the terminal finds java, then JAVA_HOME and whether it
// names a different JDK.
func (a *App) javaPath(st inventory.ToolState, active int) {
	pathCard("java", st.Installations, active, a.Home)
	listCard("JAVA_HOME", "", func() {
		home := st.Vars["JAVA_HOME"]
		activeHome := ""
		if active >= 0 && st.Installations[active].Java != nil {
			activeHome = st.Installations[active].Java.Home
		}
		if home == "" {
			if activeHome != "" && a.BuildPlan != nil {
				listRow(locales.JavaHomeUnset(), false, tilde(activeHome, a.Home), func() {
					ui.Button(locales.EnvVarSetButton()).Key("java-home-set").Style(s.NoShrink(true)).OnClick(func() {
						a.setEnvVar("JAVA_HOME", activeHome)
					})
				})
				return
			}
			cardNote(locales.JavaHomeUnset())
			return
		}
		mismatch := activeHome != "" && activeHome != a.javaHome()
		listRow(tilde(home, a.Home), true, "", func() {
			ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				if mismatch && a.BuildPlan != nil {
					ui.Button(locales.EnvVarFixButton()).Key("java-home-fix").Style(s.NoShrink(true)).OnClick(func() {
						a.setEnvVar("JAVA_HOME", activeHome)
					})
				}
				a.pathActions("java-home", home)
			})
		})
		if mismatch {
			ui.Column().Style(s.Padding(0, 10, 10, 10)).Children(func() { warningRow(locales.JavaHomeMismatch()) })
		}
	})
}

func (a *App) setEnvVar(name, value string) {
	if a.BuildPlan == nil {
		return
	}
	a.BuildPlan(func(env sysenv.Env, term ops.Terminal) (ops.Plan, error) {
		return ops.SetEnvVarPlan(name, value, env, term)
	}, a.proposeOrSay)
}

func (a *App) activeJavaHome() string {
	if a.Snapshot == nil {
		return ""
	}
	st, ok := a.Snapshot.Tool("java")
	if !ok {
		return ""
	}
	if i := inventory.TerminalCopy(st.Installations); i >= 0 && st.Installations[i].Java != nil && st.Installations[i].Java.Home != "" {
		return st.Installations[i].Java.Home
	}
	for _, in := range st.Installations {
		if in.Java != nil && in.Java.Home != "" {
			return in.Java.Home
		}
	}
	return ""
}

// javaAvailable lists Temurin's supported lines; other vendors have
// their own support policies.
func (a *App) javaAvailable() {
	c := ui.Current()
	aside := reactiveAside(func() string {
		a.readSnap()
		st, _ := a.toolState("java")
		st.Tool = "java"
		return a.availableAside(st, "Temurin")
	})
	listCardHeader(locales.AvailableTitle(), aside, func() {
		ui.Dynamic(func() {
			a.readSnap()
			st, _ := a.toolState("java")
			st.Tool = "java"
			if a.JavaVersions == nil {
				text := locales.VersionsLoading()
				if a.JavaVersionsErr != "" {
					text = locales.VersionsFailed(a.JavaVersionsErr)
				}
				cardNote(text)
				return
			}
			ins := st.Installations
			rows, active := listed(ins), inventory.TerminalCopy(ins)
			now := c.Now()
			for _, l := range a.JavaVersions.Lines {
				if l.Latest == "" || l.Ended(now) || !l.Release.IsZero() && now.Before(l.Release) {
					continue
				}
				caption := locales.JavaReleaseLine(l.Cycle)
				note, update, installed := javaReleaseNote(l.Latest, l.Cycle, ins, rows, active)
				if note != "" {
					caption += " · " + note
				}
				listRow("Temurin "+l.Latest, true, caption, func() {
					if update {
						ui.Text(locales.TagRecommended()).Style(s.FontSize(10.5), s.FontWeight(500), s.TextColor(pal.AccentInk), s.Padding(1, 6), s.Radius(5), s.Background(pal.AccentSoft), s.SingleLine(true))
					}
					if !installed {
						a.javaInstallButton(st, l.Cycle, "Temurin "+l.Latest)
					}
				})
			}
		})
		a.customVersionRow("java", "21")
	})
}

func (a *App) javaInstallButton(st inventory.ToolState, cycle, label string) {
	manager := a.installManager(st)
	if manager == "" && a.BuildPlan == nil {
		return
	}
	if _, ok := a.versionPlan(ops.VersionInstall, st.Tool, cmp.Or(manager, "mise"), cycle, "", ""); !ok {
		return
	}
	iconButton("download", locales.InstallNamed(label)).
		OnClick(func() { a.installVersion(st.Tool, cycle) })
}

func javaReleaseNote(latest, cycle string, ins []inventory.Installation, rows []int, active int) (note string, update, installed bool) {
	newest := -1
	for _, i := range rows {
		v := ins[i].Version
		if v == "" {
			continue
		}
		major := javaMajor(v)
		if compareJavaVersion(v, latest) == 0 {
			return locales.NoteInstalled(), false, true
		}
		if major == cycle {
			if newest < 0 || compareJavaVersion(v, ins[newest].Version) > 0 {
				newest = i
			}
		}
	}
	if newest >= 0 && compareJavaVersion(ins[newest].Version, latest) < 0 {
		return locales.NoteUpdateFor(copyVersion(ins[newest])), active >= 0 && ins[active].Version == ins[newest].Version, false
	}
	return "", false, false
}

func javaMajor(v string) string {
	parts := javaVersionParts(v)
	if len(parts) == 0 {
		return ""
	}
	return strconv.Itoa(parts[0])
}

func compareJavaVersion(a, b string) int {
	pa, pb := javaVersionParts(a), javaVersionParts(b)
	n := max(len(pa), len(pb))
	for i := range n {
		va, vb := 0, 0
		if i < len(pa) {
			va = pa[i]
		}
		if i < len(pb) {
			vb = pb[i]
		}
		if va < vb {
			return -1
		}
		if va > vb {
			return 1
		}
	}
	return 0
}

// javaVersionParts parses Java version strings such as "21.0.13",
// "21.0.13.1+2", "1.8.0_442", and "8u442-b06" into comparable numeric parts
// (stripping build metadata after "+" or "-b").
func javaVersionParts(v string) []int {
	v, _, _ = strings.Cut(v, "+")
	if base, _, ok := strings.Cut(v, "-b"); ok {
		v = base
	}
	v, _ = strings.CutPrefix(v, "1.")
	if major, update, ok := strings.Cut(v, "u"); ok && !strings.Contains(major, ".") {
		v = major + ".0." + update
	}
	v = strings.ReplaceAll(v, "_", ".")
	var parts []int
	for seg := range strings.SplitSeq(v, ".") {
		digits := seg
		if i := strings.IndexFunc(digits, func(r rune) bool { return r < '0' || r > '9' }); i >= 0 {
			digits = digits[:i]
		}
		if digits == "" {
			continue
		}
		n, err := strconv.Atoi(digits)
		if err != nil {
			continue
		}
		parts = append(parts, n)
	}
	return parts
}

// javaLine is the newest Temurin line out and still supported, which
// Java installs by.
func (a *App) javaLine(now time.Time) string {
	if v := a.JavaVersions.Newest(now); v != "" {
		if l, ok := a.JavaVersions.Line(v); ok {
			return l.Cycle
		}
	}
	return ""
}
