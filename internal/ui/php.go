package ui

import (
	"cmp"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/locales"
)

// php is the PHP page: the tool's header with where it stands, the
// copies installed, how the terminal finds php, the versions
// available, the version manager, CLI configuration and global Composer
// packages.
func (a *App) php(p page) {
	c := ui.Current()
	tabSig := boundSignal(
		func() int { a.readGeneral(); return a.phpTab },
		func(v int) { a.phpTab = v; a.Notify() },
	)
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		a.headerWith(p.title(), p.subtitle(), headerExtras{after: func() {
			ui.Dynamic(func() {
				a.readSnap()
				st, ok := a.toolState("php")
				if !ok {
					return
				}
				newest := a.PHPVersions.Newest(c.Now())
				if plan, can := a.phpInstall("", newest); can {
					installVersionButton("php", newest, plan.Title, false, func() { a.Propose(plan) })
				} else if newest != "" && !hasVersion(st.Installations, "", newest) {
					if plan, can := a.phpUpgrade(newest, newest); can {
						updateVersionButton("php", newest, plan.Title, func() { a.Propose(plan) })
					}
				}
			})
		}})
		hasPHP := func() bool {
			a.readSnap()
			_, ok := a.toolState("php")
			return ok
		}
		ui.Show(hasPHP, func() {
			a.canvasScroll("php-scroll", func() {
				ui.Column().Style(s.Gap(18), s.Padding(22, 28, 24, 28)).Children(func() {
					ui.Dynamic(func() {
						a.readSnap()
						st, ok := a.toolState("php")
						if !ok {
							return
						}
						ins := st.Installations
						rows := listed(ins)
						active := inventory.TerminalCopy(ins)
						projs := a.toolProjects("php")
						a.phpHeader(ins, rows, active, projs)
						toolTabs("php-tabs", tabSig, len(rows), len(projs))
					})
					ui.DynamicOn(tabSig.Get, func(tab int) {
						switch tab {
						case 0:
							columns(12, func() {
								ui.Dynamic(func() {
									a.readSnap()
									st, ok := a.toolState("php")
									if !ok {
										return
									}
									ins := st.Installations
									rows := listed(ins)
									active := inventory.TerminalCopy(ins)
									a.versionTable(ins, rows, active, a.phpChannel())
									// Homebrew's and Herd's PHPs change outside Hearth.
									if slices.ContainsFunc(ins, func(in inventory.Installation) bool {
										return in.Source.Manager == "brew" || in.Source.Manager == "Herd"
									}) {
										toolNote(locales.PhpManagementNote())
									}
									pathCard("php", ins, active, a.Home)
								})
							}, func() {
								ui.Dynamic(func() {
									a.readSnap()
									st, ok := a.toolState("php")
									if !ok {
										return
									}
									ins := st.Installations
									rows := listed(ins)
									active := inventory.TerminalCopy(ins)
									a.phpAvailable(ins, rows, active)
									a.managerCard(st, rows, active, nil)
									if active >= 0 {
										a.phpConfig(ins[active])
									}
									a.composerCard()
								})
							})
						case 1:
							ui.Dynamic(func() {
								a.readSnap()
								st, ok := a.toolState("php")
								if !ok {
									return
								}
								ins := st.Installations
								a.phpAvailable(ins, listed(ins), inventory.TerminalCopy(ins))
							})
						case 2:
							ui.Dynamic(func() {
								a.readSnap()
								st, ok := a.toolState("php")
								if !ok {
									return
								}
								a.toolProjectsTab("php", st, a.toolProjects("php"))
							})
						case 3:
							ui.Dynamic(func() {
								a.readSnap()
								st, ok := a.toolState("php")
								if !ok {
									return
								}
								pathCard("php", st.Installations, inventory.TerminalCopy(st.Installations), a.Home)
							})
						}
					})
				})
			})
		}, func() {
			ui.Dynamic(func() {
				a.readSnap()
				a.readGeneral()
				a.toolEmpty("php", "PHP")
			})
		})
	})
}

// phpHeader is PHP's logo, name and how its versions are managed,
// and the cards of where it stands: installed, in the terminal, in a
// project.
func (a *App) phpHeader(ins []inventory.Installation, rows []int, active int, projs []toolProject) {
	toolHead("php", "PHP", func() {}, managedBy(ins, rows, active), func() {
		stateCard(pal.TextFaint, locales.Installed(), locales.CopiesCount(len(rows)),
			strings.Join(sourceNames(ins, rows, -1), " · "))
		if active >= 0 {
			in := ins[active]
			stateCard(s.Palette.Success, locales.InTerminal(), copyVersion(in), "php → "+sourceName(in.Source))
		} else {
			stateCard(pal.TextFaint, locales.InTerminal(), "—", locales.NotInPath())
		}
		a.toolProjectCard("php", projs)
	})
}

// phpChannel marks versions whose security support has ended.
func (a *App) phpChannel() func(inventory.Installation) (string, bool) {
	c := ui.Current()
	return func(in inventory.Installation) (string, bool) {
		if a.PHPVersions != nil {
			if l, ok := a.PHPVersions.Line(in.Version); ok && l.Ended(c.Now()) {
				return "", true
			}
		}
		return "", false
	}
}

// phpAvailable lists the newest release of each line released and still
// supported, newest first, with how each stands to the copies installed.
func (a *App) phpAvailable(ins []inventory.Installation, rows []int, active int) {
	c := ui.Current()
	asOf := ""
	if a.PHPVersions != nil && !a.PHPVersions.Fetched.IsZero() {
		asOf = locales.VersionsAsOf(a.PHPVersions.Fetched)
	}
	if m, ok := a.phpManager(); ok && phpPackage(m.ID, "8.4.0", "8.4.0") != "" {
		asOf = locales.Through(m.ID)
	}
	listCard(locales.AvailableTitle(), asOf, func() {
		if a.PHPVersions == nil {
			text := locales.VersionsLoading()
			if a.PHPVersionsErr != "" {
				text = locales.VersionsFailed(a.PHPVersionsErr)
			}
			cardNote(text)
			return
		}
		now := c.Now()
		newest := a.PHPVersions.Newest(now)
		for _, l := range a.PHPVersions.Lines {
			if l.Latest == "" || l.Ended(now) || !l.Release.IsZero() && now.Before(l.Release) {
				continue
			}
			caption, update := goReleaseNote(l.Latest, ins, rows, active)
			listRow(l.Latest, true, caption, func() {
				if update {
					ui.Text(locales.TagRecommended()).Style(s.FontSize(10.5), s.FontWeight(500), s.TextColor(pal.AccentInk), s.Padding(1, 6), s.Radius(5), s.Background(pal.AccentSoft), s.SingleLine(true))
				}
				if plan, ok := a.phpInstall(l.Latest, newest); ok {
					iconButton("download", locales.InstallNamed(l.Latest)).OnClick(func() { a.Propose(plan) })
				} else if !hasVersion(ins, "", l.Latest) {
					if plan, ok := a.phpUpgrade(l.Latest, newest); ok {
						iconButton("refresh-cw", locales.PkgUpgradeTo(l.Latest)).OnClick(func() { a.Propose(plan) })
					}
				}
			})
		}
	})
}

func (a *App) phpConfig(in inventory.Installation) {
	c := ui.Current()
	listCard(locales.PhpConfiguration(copyVersion(in)), "php --ini", func() {
		cfg := in.PHP
		if cfg == nil || cfg.Err != "" {
			cardNote(locales.PhpConfigurationFailed())
			return
		}
		if len(cfg.Files) == 0 {
			cardNote(locales.PhpNoIni())
		}
		for _, path := range cfg.Files {
			file := path
			listRow(filepath.Base(file), false, tilde(file, a.Home), func() {
				if a.canOpenFile() {
					iconButton("external-link", locales.PhpOpenIni()).OnClick(func() {
						a.openFile(file)
					})
				}
			})
		}
		listRow(locales.PhpExtensions(strconv.Itoa(len(cfg.Extensions))), false, strings.Join(cfg.Extensions, ", "), func() {
			iconButton("copy", locales.PhpCopyExtensions()).OnClick(func() { c.WriteClipboard(strings.Join(cfg.Extensions, "\n")); c.Toast(locales.PhpExtensionsCopied()) })
		})
	})
}

func (a *App) composerCard() {
	st, ok := a.toolState("composer")
	active := inventory.TerminalCopy(st.Installations)
	if !ok || active < 0 {
		listCard("Composer", "", func() {
			listRow(locales.ToolNotInstalled("Composer"), false, "", func() { a.installToolIconButton("composer") })
		})
		return
	}
	in := st.Installations[active]
	a.managedGlobalsCard("composer", "Composer · "+in.Version, locales.PhpNoComposerPackages(), in.Packages, "composer global")
}

// phpManagers are the package managers PHP installs with, the first
// found: mise and asdf build it from source, which takes libraries a
// computer seldom has.
var phpManagers = []string{"brew", "winget", "apt", "dnf", "pacman", "zypper"}

// phpManager is the package manager PHP installs with, as the scan found
// it, with the updates checked since: the one of the PHP in use, when it
// is one of phpManagers, else the first found.
func (a *App) phpManager() (inventory.PackageManager, bool) {
	st, ok := a.Snapshot.Tool("packages")
	if !ok {
		return inventory.PackageManager{}, false
	}
	ids := phpManagers
	if php, ok := a.toolState("php"); ok {
		if i := inventory.TerminalCopy(php.Installations); i >= 0 && slices.Contains(phpManagers, php.Installations[i].Source.Manager) {
			ids = append([]string{php.Installations[i].Source.Manager}, phpManagers...)
		}
	}
	for _, id := range ids {
		for _, m := range st.PackageManagers {
			if m.ID == id {
				if checked, ok := a.PackageUpdates[m.Path]; ok {
					m = checked
				}
				return m, true
			}
		}
	}
	return inventory.PackageManager{}, false
}

// phpPackage is the package of manager that installs the PHP line of
// release, newest being the newest release: Homebrew's php for the newest
// line, php@8.3 for the others, WinGet's PHP.PHP.8.3. Linux's managers
// have the system's one PHP, its command line alone, installed when
// release is "", as the header does. "" when manager has none.
func phpPackage(manager, release, newest string) string {
	return ops.PHPPackage(manager, release, newest)
}

// phpLine is the line of a PHP version, as 8.4 of 8.4.3; "" when it has
// none.
func phpLine(v string) string {
	parts := strings.SplitN(v, ".", 3)
	if len(parts) < 2 {
		return ""
	}
	return parts[0] + "." + parts[1]
}

// phpInstall is the plan that installs the PHP line of release, or the
// newest line or the system's PHP when it is "", with the system's package
// manager; ok is false without one, or when a copy of the line or the
// package is installed already, from any source.
func (a *App) phpInstall(release, newest string) (ops.Plan, bool) {
	m, ok := a.phpManager()
	if !ok {
		return ops.Plan{}, false
	}
	if php, ok := a.toolState("php"); ok && slices.ContainsFunc(php.Installations, func(in inventory.Installation) bool {
		return !in.Stub && !in.Source.Shim && in.Version != "" && phpLine(in.Version) == phpLine(cmp.Or(release, newest))
	}) {
		return ops.Plan{}, false
	}
	name := phpPackage(m.ID, release, newest)
	if name == "" || slices.ContainsFunc(m.Packages, func(p inventory.SystemPackage) bool { return strings.EqualFold(p.Name, name) }) {
		return ops.Plan{}, false
	}
	p, ok := a.packagePlan(ops.PackageInstall, m, []inventory.SystemPackage{{Name: name}})
	// A package of a line is named by the release, as PHP 8.4.3.
	if v := cmp.Or(release, newest); ok && phpPackage(m.ID, "8.4.0", "8.4.0") != "" && v != "" {
		p.Title = locales.VersionInstallTitle("PHP", v)
	}
	return p, ok
}

// phpUpgrade is the plan that upgrades an already-installed PHP package of
// release's line through the system's package manager.
func (a *App) phpUpgrade(release, newest string) (ops.Plan, bool) {
	m, ok := a.phpManager()
	if !ok {
		return ops.Plan{}, false
	}
	name := phpPackage(m.ID, release, newest)
	if name == "" {
		return ops.Plan{}, false
	}
	idx := slices.IndexFunc(m.Packages, func(p inventory.SystemPackage) bool { return strings.EqualFold(p.Name, name) })
	if idx < 0 && m.ID == "brew" && name != "php" {
		idx = slices.IndexFunc(m.Packages, func(p inventory.SystemPackage) bool {
			return strings.EqualFold(p.Name, "php") && phpLine(p.Version) == phpLine(release)
		})
	}
	if idx < 0 {
		return ops.Plan{}, false
	}
	pkg := m.Packages[idx]
	p, ok := a.packagePlan(ops.PackageUpgrade, m, []inventory.SystemPackage{pkg})
	if ok && release != "" {
		p.Title = locales.PkgUpgradeTo("PHP " + release)
	}
	return p, ok
}
