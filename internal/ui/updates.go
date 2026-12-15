package ui

import (
	"cmp"
	"context"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/internal/updates"
	"github.com/Blinks44/hearth/internal/versions"
	"github.com/Blinks44/hearth/locales"
)

// updatesPage is the Updates page's path.
const updatesPage = "/updates"

// updateRow is a row of the Updates page: a newer version of a tool, or a
// package a manager can update.
type updateRow struct {
	key, title, caption, captionTip, from, to string
	// version is the tool's update; nil for a package.
	version *updates.Update
	m       inventory.PackageManager
	pkg     inventory.SystemPackage
	// choosable reports that Hearth updates it; offered that it is
	// checked until the user says otherwise.
	choosable, offered bool
	newLine            bool
}

// updateGroup is a titled group of the Updates table.
type updateGroup struct {
	title    string
	versions bool
	rows     []updateRow
}

// installedVersionForTool returns the active installed version of tool (from
// the snapshot's tool state or mise tools) to give context on NewLine updates.
func (a *App) installedVersionForTool(tool string) string {
	if a.Snapshot == nil || tool == "" {
		return ""
	}
	if st, ok := a.Snapshot.Tool(tool); ok {
		if i := inventory.TerminalCopy(st.Installations); i >= 0 && st.Installations[i].Version != "" {
			return st.Installations[i].Version
		}
		for _, idx := range listed(st.Installations) {
			if st.Installations[idx].Version != "" {
				return st.Installations[idx].Version
			}
		}
	}
	for _, mt := range a.miseTools() {
		if mt.Name != tool {
			continue
		}
		for _, in := range mt.Installations {
			if in.OnPath > 0 && in.Version != "" {
				return in.Version
			}
		}
		for _, in := range mt.Installations {
			if in.Default && in.Version != "" {
				return in.Version
			}
		}
		if len(mt.Installations) > 0 {
			return mt.Installations[0].Version
		}
	}
	return ""
}

// updateLists are the version lists the updates of tools come from, as
// they last came.
func (a *App) updateLists() updates.Lists {
	return updates.Lists{
		Node: a.NodeVersions, JS: a.JSVersions, Go: a.GoVersions, Python: a.PythonVersions, PHP: a.PHPVersions, Ruby: a.RubyVersions,
		Java: a.JavaVersions, Rust: a.RustVersions, Dotnet: a.DotnetVersions, Bun: a.BunLatest, Agents: a.AgentVersions, Mise: a.MiseOutdated,
	}
}

// managersChecked are the package managers of the last scan, with what
// the check of their updates found over it.
func (a *App) managersChecked() []inventory.PackageManager {
	st, ok := a.Snapshot.Tool("packages")
	if !ok {
		return nil
	}
	out := make([]inventory.PackageManager, len(st.PackageManagers))
	for i, m := range st.PackageManagers {
		if checked, ok := a.PackageUpdates[m.Path]; ok {
			m = checked
		}
		out[i] = m
	}
	return out
}

func hasPackageManager(s *inventory.Snapshot, id string) bool {
	if s == nil {
		return false
	}
	st, ok := s.Tool("packages")
	if !ok {
		return false
	}
	return slices.ContainsFunc(st.PackageManagers, func(m inventory.PackageManager) bool {
		return m.ID == id
	})
}

// updateGroups are what can be updated: the versions of tools, fixes then
// new lines, then the packages by manager, Homebrew's formulas apart from
// its apps.
func (a *App) updateGroups() []updateGroup {
	now := a.now()
	lists := a.updateLists()
	key := updatesMemoKey{
		snapshot:       sigSnapshot(a.Snapshot),
		projectsHash:   hashProjects(a.Projects),
		projectsLen:    len(a.Projects),
		lists:          lists,
		pkgUpdatesHash: hashPackageUpdates(a.PackageUpdates),
		pinnedHash:     hashStrings(a.UpdatesPinned),
		ignoredHash:    hashStrings(a.UpdatesIgnored),
		miseChecking:   a.MiseChecking,
		appUpdate:      a.AppUpdateEnabled,
		hasBuildPlan:   a.BuildPlan != nil,
		hasRunner:      a.Runner != nil,
		locale:         i18n.Locale(),
		minute:         now.Unix() / 60,
	}
	if a.updatesCache.valid && a.updatesCache.key == key {
		return a.updatesCache.groups
	}
	patches := updateGroup{title: locales.UpdatesGroupPatches(), versions: true}
	lines := updateGroup{title: locales.UpdatesGroupLines(), versions: true}
	managers := a.managersChecked()
	for _, u := range updates.Find(a.Snapshot, a.Projects, lists, now) {
		prefix, title := "version", toolName(u.Tool)
		if u.Agent {
			prefix, title = "agent", agentTitle(u.Tool)
		}
		r := updateRow{key: prefix + "\x00" + u.Tool + "\x00" + u.Copy.Path + "\x00" + u.Version, version: &u, to: u.Version}
		_, ok := a.updatePlan(u)
		r.choosable = ok
		if u.Kind == updates.Patch {
			// Its package's row updates it, to the version its manager has.
			if updates.Held(u.Copy, managers) {
				continue
			}
			if ok && u.Copy.Source.Manager == "mise" && u.Copy.Default {
				if t, found := a.miseOutdated(filepath.Base(filepath.Dir(u.Copy.Source.Root))); found && t.InRange != "" {
					r.to = strings.TrimPrefix(t.InRange, "v")
				}
			}
			r.title, r.from, r.offered = title, u.Copy.Version, r.choosable
			r.caption = sourceName(u.Copy.Source) + " · " + locales.UpdatesPatchCaption()
			switch {
			case r.choosable:
			case u.Copy.Source.Manager == "mise" && a.MiseOutdated == nil && a.MiseChecking:
				r.caption = sourceName(u.Copy.Source) + " · " + locales.UpdatesMiseChecking()
			case u.Copy.Source.Manager == "mise" && a.MiseOutdated == nil:
				r.caption = sourceName(u.Copy.Source) + " · " + locales.UpdatesMiseUnavailable()
			case u.Copy.Source.Manager == "mise":
				// mise outdated sees no release in the config's range.
				r.caption = sourceName(u.Copy.Source) + " · " + locales.UpdatesMiseHeld()
			default:
				r.caption = sourceName(u.Copy.Source) + " · " + locales.UpdatesElsewhere()
			}
			patches.rows = append(patches.rows, r)
			continue
		}
		r.newLine = true
		r.title = title
		if u.LTS != "" {
			r.title += " LTS"
		}
		switch {
		case !r.choosable:
			r.caption = locales.UpdatesElsewhere()
		case a.newMise(u):
			r.caption = locales.UpdatesLineMise()
		default:
			r.caption = locales.UpdatesLineCaption()
		}
		if installed := a.installedVersionForTool(u.Tool); installed != "" {
			r.caption = locales.UpdatesLineInstalled(installed) + " · " + r.caption
		}
		lines.rows = append(lines.rows, r)
	}
	groups := []updateGroup{patches, lines}
	for _, m := range managers {
		formulas := updateGroup{title: m.Name}
		deps := updateGroup{title: locales.UpdatesGroupDeps(m.Name)}
		apps := updateGroup{title: locales.UpdatesGroupApps(m.Name)}
		if m.ID == "brew" {
			formulas.title = locales.UpdatesGroupFormulas(m.Name)
		}
		var dependents map[string][]string
		if m.ReasonsKnown {
			dependents = packageDependents(m)
		}
		for _, pkg := range m.Packages {
			if pkg.Available == "" {
				continue
			}
			if a.AppUpdateEnabled && m.ID == "brew" && pkg.Kind == "cask" && isHearthCask(pkg) {
				continue
			}
			r := updateRow{key: m.Path + "\x00" + packageKey(pkg), title: pkg.Name, from: flatpakBuild(m.ID, pkg.Version), to: flatpakBuild(m.ID, pkg.Available), m: m, pkg: pkg}
			r.choosable = ops.PackageManaged(m.ID)
			isDep := m.ReasonsKnown && pkg.Dependency && pkg.Kind != "cask"
			needed := len(dependents[pkg.Name]) > 0 && !pkg.Orphan
			// Offer user-installed packages and active Homebrew dependencies
			// (Homebrew preserves installed_on_request on upgrade and checks
			// dependent linkage). Leave unused dependencies, casks, and
			// managers that do not safely preserve auto-install origin to the user.
			r.offered = r.choosable && pkg.Kind != "cask" && m.ReasonsKnown && (!pkg.Dependency || (m.ID == "brew" && needed))
			switch {
			case !r.choosable:
				r.caption = locales.UpdatesNotThrough(m.Name)
			case pkg.Kind == "cask":
				r.caption = locales.UpdatesCaskCaption()
			case m.ID == "pacman":
				r.caption = locales.PkgUpgradeSystem()
			case isDep:
				reason, tip := packageReason(m, pkg, dependents[pkg.Name])
				if reason == locales.PkgDependency() {
					reason = locales.UpdatesDependency()
				}
				r.caption, r.captionTip = reason, tip
			case m.ReasonsKnown:
				r.caption = locales.UpdatesAsked()
			}
			switch {
			case pkg.Kind == "cask":
				apps.rows = append(apps.rows, r)
			case isDep:
				deps.rows = append(deps.rows, r)
			default:
				formulas.rows = append(formulas.rows, r)
			}
		}
		groups = append(groups, formulas, deps, apps)
	}
	out := groups[:0]
	for _, g := range groups {
		var active []updateRow
		for _, r := range g.rows {
			if !a.isUpdateHeld(r) {
				active = append(active, r)
			}
		}
		if len(active) > 0 {
			g.rows = active
			out = append(out, g)
		}
	}
	a.updatesCache = updatesMemo{valid: true, key: key, groups: out}
	return out
}

func updatePrefKey(r updateRow) string {
	if r.version != nil {
		if r.version.Agent {
			return "agent:" + r.version.Tool
		}
		return "tool:" + r.version.Tool
	}
	if r.m.ID != "" {
		return r.m.ID + ":" + r.pkg.Name
	}
	return "pkg:" + r.pkg.Name
}

func updateIgnoreEntry(prefKey, target string) string {
	return prefKey + "@" + strings.TrimSpace(target)
}

func updatePrefDisplay(prefKey string) (title, source string) {
	kind, name, ok := strings.Cut(prefKey, ":")
	if !ok {
		return prefKey, ""
	}
	switch kind {
	case "agent":
		return agentTitle(name), locales.AgentsTitle()
	case "tool":
		return toolName(name), locales.UpdatesVersions()
	case "brew":
		return name, "Homebrew"
	case "winget":
		return name, "WinGet"
	case "apt", "dnf", "apk":
		return name, strings.ToUpper(kind)
	default:
		return name, kind
	}
}

func (a *App) isUpdatePinned(prefKey string) bool {
	return prefKey != "" && slices.Contains(a.UpdatesPinned, prefKey)
}

func (a *App) isUpdateIgnored(prefKey, target string) bool {
	if prefKey == "" || strings.TrimSpace(target) == "" {
		return false
	}
	return slices.Contains(a.UpdatesIgnored, updateIgnoreEntry(prefKey, target))
}

func (a *App) isUpdateHeld(r updateRow) bool {
	k := updatePrefKey(r)
	return a.isUpdatePinned(k) || a.isUpdateIgnored(k, r.to)
}

func (a *App) pinUpdate(prefKey string) {
	if prefKey == "" {
		return
	}
	if !slices.Contains(a.UpdatesPinned, prefKey) {
		a.UpdatesPinned = append(a.UpdatesPinned, prefKey)
	}
	prefix := prefKey + "@"
	a.UpdatesIgnored = slices.DeleteFunc(slices.Clone(a.UpdatesIgnored), func(entry string) bool {
		return strings.HasPrefix(entry, prefix)
	})
	a.savePreferences()
	a.Notify()
}

func (a *App) unpinUpdate(prefKey string) {
	a.UpdatesPinned = slices.DeleteFunc(slices.Clone(a.UpdatesPinned), func(entry string) bool {
		return entry == prefKey
	})
	a.savePreferences()
	a.Notify()
}

func (a *App) ignoreUpdate(prefKey, target string) {
	entry := updateIgnoreEntry(prefKey, target)
	if prefKey == "" || strings.TrimSpace(target) == "" {
		return
	}
	if !slices.Contains(a.UpdatesIgnored, entry) {
		a.UpdatesIgnored = append(a.UpdatesIgnored, entry)
	}
	a.savePreferences()
	a.Notify()
}

func (a *App) restoreIgnoredUpdate(entry string) {
	a.UpdatesIgnored = slices.DeleteFunc(slices.Clone(a.UpdatesIgnored), func(v string) bool {
		return v == entry
	})
	a.savePreferences()
	a.Notify()
}

func (a *App) resetAllPinnedIgnored() {
	a.UpdatesPinned = nil
	a.UpdatesIgnored = nil
	a.savePreferences()
	a.Notify()
}

func isHearthCask(pkg inventory.SystemPackage) bool {
	if strings.EqualFold(pkg.Tap, "blinks44/tap") && strings.EqualFold(pkg.Name, "hearth") {
		return true
	}
	return slices.ContainsFunc(pkg.Artifacts, func(p string) bool {
		return strings.EqualFold(filepath.Base(p), "Hearth.app")
	})
}

// updateChosen reports that r is checked: as the user set it, or as
// Hearth offers it.
func (a *App) updateChosen(r updateRow) bool {
	if !r.choosable {
		return false
	}
	if v, ok := a.updateChoice[r.key]; ok {
		return v
	}
	return r.offered
}

// updateCounts are how many versions and packages the groups hold.
func updateCounts(groups []updateGroup) (versions, packages int) {
	for _, g := range groups {
		if g.versions {
			versions += len(g.rows)
		} else {
			packages += len(g.rows)
		}
	}
	return versions, packages
}

func (a *App) visibleUpdateGroups(groups []updateGroup) []updateGroup {
	if a.updatesTab == 3 {
		return nil
	}
	filter := strings.ToLower(strings.TrimSpace(a.updatesFilter))
	var out []updateGroup
	for _, g := range groups {
		if a.updatesTab == 1 && !g.versions || a.updatesTab == 2 && g.versions {
			continue
		}
		var rows []updateRow
		for _, r := range g.rows {
			if updateRowMatches(g, r, filter) {
				rows = append(rows, r)
			}
		}
		if len(rows) > 0 {
			out = append(out, updateGroup{title: g.title, versions: g.versions, rows: rows})
		}
	}
	return out
}

func updateRowMatches(g updateGroup, r updateRow, filter string) bool {
	if filter == "" {
		return true
	}
	parts := []string{r.title, r.caption, r.captionTip, r.from, r.to, g.title, r.m.ID, r.m.Name}
	if r.version != nil {
		parts = append(parts, r.version.Tool, r.version.Copy.Source.Manager)
	}
	return strings.Contains(strings.ToLower(strings.Join(parts, " ")), filter)
}

type updatesTabCounts struct {
	nv, np, heldN int
}

type updatesBodyMode int

const (
	updatesModePinned updatesBodyMode = iota
	updatesModeWaiting
	updatesModeContent
)

func (a *App) updatesView(p page) {
	tabSig := boundSignal(func() int {
		a.readGeneral()
		return a.updatesTab
	}, func(v int) {
		a.updatesTab = v
		a.Notify()
	})
	filterSig := boundSignal(func() string {
		a.readGeneral()
		return a.updatesFilter
	}, func(v string) {
		a.updatesFilter = v
		a.Notify()
	})
	isNarrow := narrowReader()

	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
		a.headerWith(p.title(), p.subtitle(), headerExtras{
			before: func() {
				headerFreshness(
					func() bool {
						a.readSnap()
						a.readGeneral()
						return a.updatesChecking()
					},
					func() string {
						a.readSnap()
						a.readGeneral()
						if a.updatesChecking() {
							return locales.Checking()
						}
						if when := a.updatesChecked(); !when.IsZero() {
							return locales.ProblemsChecked() + " " + ago(when)
						}
						return ""
					},
				)
			},
			after: func() {
				a.checkUpdatesButton()
				a.updateButton()
			},
			help: func() {
				helpSection(locales.CleanupAtOnce(), "", true, func() {
					helpRow(locales.UpdatesAtOnceRow(), locales.UpdatesAtOnceCaption(), true)
					ui.Show(func() bool {
						a.readSnap()
						return hasPackageManager(a.Snapshot, "brew")
					}, func() {
						helpRow(locales.UpdatesNeededDepsRow(), locales.UpdatesNeededDepsCaption(), false)
					})
				})
				helpSection(locales.CleanupYourChoice(), "", false, func() {
					helpRow(locales.UpdatesLinesRow(), locales.UpdatesLineCaption(), true)
					helpRow(locales.UpdatesAppsRow(), locales.UpdatesAppsCaption(), false)
					helpRow(locales.UpdatesDepsRow(), locales.UpdatesDepsCaption(), false)
				})
				helpSection(locales.CleanupNotOffered(), "", false, func() {
					helpRow(locales.UpdatesPinnedRow(), locales.UpdatesPinnedCaption(), true)
					helpRow(locales.UpdatesSystemRow(), locales.UpdatesSystemCaption(), false)
					helpRow(locales.UpdatesManualRow(), locales.UpdatesManualCaption(), false)
				})
			},
		})
		ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Gap(14), style.Padding(20, 28, 24, 28)).Children(func() {
			ui.DynamicOn(func() string {
				a.readGeneral()
				if a.CheckAppUpdate == nil {
					return ""
				}
				return a.AppUpdateAvailable
			}, func(ver string) {
				if ver == "" {
					return
				}
				ui.Row().Key("hearth-app-update-banner").Style(style.NoShrink(true), style.Gap(12), style.Padding(12, 16), style.Radius(12), style.Background(pal.AccentSoft), style.BorderWidth(1), style.BorderColor(Accent.Alpha(0.28)), style.Align(style.Center)).Children(func() {
					ui.Box().Style(style.Width(32), style.Height(32), style.NoShrink(true), style.Radius(8), style.Background(Accent.Alpha(0.14)), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
						ui.Icon(Icon("circle-arrow-up")).Style(style.Width(18), style.Height(18), style.TextColor(Accent))
					})
					ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
						ui.Text(locales.AppUpdateBannerTitle(ver)).Style(style.FontSize(13.5), style.FontWeight(600), style.TextColor(style.Palette.Text))
						ui.Text(locales.AppUpdateBannerHint()).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
					})
					ui.PrimaryButton(locales.AppUpdateInstallButton()).Key("hearth-app-update-btn").Style(style.Height(controlHeight)).OnClick(a.CheckAppUpdate)
				})
			})
			ui.Row().Style(style.Gap(10), style.Align(style.Center), style.NoShrink(true), style.Wrap(isNarrow)).Children(func() {
				ui.DynamicOn(func() updatesTabCounts {
					a.readSnap()
					a.readGeneral()
					nv, np := updateCounts(a.updateGroups())
					return updatesTabCounts{
						nv:    nv,
						np:    np,
						heldN: len(a.UpdatesPinned) + len(a.UpdatesIgnored),
					}
				}, func(tc updatesTabCounts) {
					segments("updates-tabs", tabSig, []segment{
						{locales.TabAll(), strconv.Itoa(tc.nv + tc.np)},
						{locales.UpdatesVersions(), strconv.Itoa(tc.nv)},
						{locales.UpdatesPackages(), strconv.Itoa(tc.np)},
						{locales.UpdatesSegmentPinned(), strconv.Itoa(tc.heldN)},
					})
				})
				ui.Box().Style(style.Grow(1), style.Height(1))
				ui.SearchField(filterSig).Placeholder(locales.CleanupFilter()).Key("updates-filter").Ref(&a.filterField).Style(style.Height(controlHeight), style.Width(200))
			})
			ui.DynamicOn(func() updatesBodyMode {
				a.readSnap()
				a.readGeneral()
				if a.updatesTab == 3 {
					return updatesModePinned
				}
				if a.Snapshot == nil {
					return updatesModeWaiting
				}
				return updatesModeContent
			}, func(mode updatesBodyMode) {
				switch mode {
				case updatesModePinned:
					a.updatesPinnedIgnoredIsland()
					return
				case updatesModeWaiting:
					toolNote(locales.UpdatesWaiting())
					return
				}
				ui.Show(func() bool {
					a.readSnap()
					a.readGeneral()
					return a.updatesChecking()
				}, func() {
					ui.Box().Style(style.NoShrink(true)).Children(func() { toolNote(locales.UpdatesChecking()) })
				})
				ui.Show(func() bool {
					a.readGeneral()
					return !a.VersionLists
				}, func() {
					ui.Box().Style(style.NoShrink(true)).Children(func() { toolNote(locales.UpdatesOffline()) })
				})
				ui.Dynamic(func() {
					a.readSnap()
					a.readGeneral()
					for _, msg := range a.updateErrors() {
						m := msg
						ui.Box().Style(style.NoShrink(true)).Children(func() { warningRow(m) })
					}
				})
				ui.Show(func() bool {
					a.readGeneral()
					return a.updatesTab == 0 || a.updatesTab == 2
				}, func() {
					a.updatesLocalIndexNotices()
				})
				ui.DynamicOn(func() bool {
					a.readSnap()
					a.readGeneral()
					nv, np := updateCounts(a.updateGroups())
					return nv+np == 0
				}, func(empty bool) {
					if empty {
						ui.Dynamic(func() {
							a.readSnap()
							a.readGeneral()
							checking := a.updatesChecking()
							errs := a.updateErrors()
							switch {
							case checking || !a.VersionLists:
							case len(errs) > 0:
								toolNote(locales.UpdatesCheckFailed())
							default:
								toolNote(locales.UpdatesEmpty())
							}
						})
						ui.Show(func() bool {
							a.readGeneral()
							return len(a.UpdatesPinned)+len(a.UpdatesIgnored) > 0
						}, func() {
							a.updatesPinnedIgnoredIsland()
						})
						return
					}
					a.canvasScroll("updates-list-scroll", func() {
						ui.Column().Style(style.Gap(12)).Children(func() {
							ui.For(func() []string {
								a.readSnap()
								a.readGeneral()
								visible := a.visibleUpdateGroups(a.updateGroups())
								out := make([]string, len(visible))
								for i, g := range visible {
									out[i] = g.title
								}
								return out
							}, func(title string) string { return title }, func(title string) {
								getGroupRows := func() []updateRow {
									a.readSnap()
									a.readGeneral()
									for _, g := range a.visibleUpdateGroups(a.updateGroups()) {
										if g.title == title {
											return g.rows
										}
									}
									return nil
								}
								titledCheckGroupIsland("group:"+title, func() {
									a.updateGroupCheckbox(title, getGroupRows)
								}, title, func() {
									ui.Text(func() string {
										return strconv.Itoa(len(getGroupRows()))
									}).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint), style.SingleLine(true)).ContentTransition(numericTransition)
								}, func() {
									ui.For(getGroupRows, func(r updateRow) string { return r.key }, func(r updateRow) {
										a.updateRowView(r)
									})
								})
							})
							ui.Show(func() bool {
								a.readSnap()
								a.readGeneral()
								return len(a.visibleUpdateGroups(a.updateGroups())) == 0
							}, func() {
								groupIsland("updates-none", func() {
									cardNote(locales.UpdatesNone())
								})
							})
							ui.Show(func() bool {
								a.readGeneral()
								return a.updatesTab == 0 && len(a.UpdatesPinned)+len(a.UpdatesIgnored) > 0
							}, func() {
								a.updatesPinnedIgnoredSection()
							})
						})
					})
				})
			})
		})
	})
}

// updatesLocalIndexNotices surfaces managers that cannot refresh package lists
// rootlessly in the background (Zypper, APK, and Pacman without checkupdates),
// offering an explicit confirmed index refresh where safe.
func (a *App) updatesLocalIndexNotices() {
	ui.Dynamic(func() {
		a.readSnap()
		a.readGeneral()
		for _, m := range a.managersChecked() {
			mgr := m
			var text string
			var plan ops.Plan
			var hasPlan bool
			switch mgr.ID {
			case "zypper", "apk":
				text = locales.UpdatesLocalIndexNotice(cmp.Or(mgr.Name, strings.ToUpper(mgr.ID)))
				plan, hasPlan = ops.PackageRefreshPlan(mgr, a.reread(mgr))
			case "pacman":
				if !mgr.UpdatesFetched.IsZero() {
					continue
				}
				text = locales.UpdatesPacmanCheckupdatesNotice()
			default:
				continue
			}
			key := mgr.Path
			if key == "" {
				key = mgr.ID
			}
			ui.Row().Key("local-index:"+key).Style(style.NoShrink(true), style.Gap(10), style.Padding(8, 12), style.Radius(9), style.Align(style.Center), style.Background(pal.Subtle), style.BorderWidth(1), style.BorderColor(pal.Line)).Children(func() {
				ui.Icon(Icon("info")).Style(style.Width(14), style.Height(14), style.NoShrink(true), style.TextColor(pal.TextFaint))
				ui.Text(text).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.Grow(1), style.MinWidth(0))
				if hasPlan {
					p := plan
					mgrPath := mgr.Path
					ui.Button(locales.PkgRefresh()).Key("refresh").Style(style.Height(rowControlHeight), style.NoShrink(true)).
						Disabled(func() bool {
							a.readSnap()
							a.readGeneral()
							return a.PackageChecks[mgrPath] || a.Scanning
						}).OnClick(func() { a.Propose(p) })
				}
			})
		}
	})
}

func (a *App) updatesPinnedIgnoredIsland() {
	ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Gap(6)).Children(func() {
		groupSectionHeader(nil, locales.UpdatesPinnedCardTitle(), func() {
			ui.Show(func() bool {
				a.readGeneral()
				return len(a.UpdatesPinned)+len(a.UpdatesIgnored) > 0
			}, func() {
				ui.Button(locales.UpdatesResetAll()).Key("updates-reset-all").Style(style.Height(rowControlHeight)).OnClick(a.resetAllPinnedIgnored)
			})
		})
		scrollIsland("updates-pinned-scroll", nil, func() {
			a.updatesPinnedIgnoredRows()
		}, nil)
	})
}

func (a *App) updatesPinnedIgnoredSection() {
	titledGroupIsland("updates-pinned-section", nil, locales.UpdatesPinnedCardTitle(), func() {
		ui.Button(locales.UpdatesResetAll()).Key("updates-reset-all").Style(style.Height(rowControlHeight)).OnClick(a.resetAllPinnedIgnored)
	}, func() {
		a.updatesPinnedIgnoredRows()
	})
}

func (a *App) updatesPinnedIgnoredRows() {
	ui.For(func() []string {
		a.readGeneral()
		filter := strings.ToLower(strings.TrimSpace(a.updatesFilter))
		var out []string
		for _, prefKey := range a.UpdatesPinned {
			title, source := updatePrefDisplay(prefKey)
			if filter != "" && !strings.Contains(strings.ToLower(title+" "+source+" "+prefKey), filter) {
				continue
			}
			out = append(out, prefKey)
		}
		return out
	}, func(prefKey string) string { return prefKey }, func(prefKey string) {
		title, source := updatePrefDisplay(prefKey)
		ui.Row().Key("pinned:"+prefKey).Style(rowMotion, style.Gap(10), style.Padding(8, 16), style.MinHeight(44), style.Align(style.Center), style.BorderColor(pal.Line), style.BorderWidth(0, 0, 1, 0)).Children(func() {
			ui.Icon(Icon("pin")).Style(style.Width(14), style.Height(14), style.TextColor(Accent), style.NoShrink(true))
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
				clipped(title).Style(style.FontSize(13), style.FontWeight(500))
				if source != "" {
					clipped(source).Style(style.FontSize(10.5), style.TextColor(pal.TextFaint))
				}
			})
			aiTag(locales.UpdatesPinnedBadge(), pal.AccentSoft, Accent)
			ui.Button(locales.UpdatesUnpinVersion()).Key("unpin").Style(style.Height(26)).OnClick(func() {
				a.unpinUpdate(prefKey)
			})
		})
	})
	ui.For(func() []string {
		a.readGeneral()
		filter := strings.ToLower(strings.TrimSpace(a.updatesFilter))
		var out []string
		for _, entry := range a.UpdatesIgnored {
			prefKey, ver, _ := strings.Cut(entry, "@")
			title, source := updatePrefDisplay(prefKey)
			if filter != "" && !strings.Contains(strings.ToLower(title+" "+source+" "+ver+" "+entry), filter) {
				continue
			}
			out = append(out, entry)
		}
		return out
	}, func(entry string) string { return entry }, func(entry string) {
		prefKey, ver, _ := strings.Cut(entry, "@")
		title, source := updatePrefDisplay(prefKey)
		shortVer, _, _ := strings.Cut(ver, ",")
		ui.Row().Key("ignored:"+entry).Style(rowMotion, style.Gap(10), style.Padding(8, 16), style.MinHeight(44), style.Align(style.Center), style.BorderColor(pal.Line), style.BorderWidth(0, 0, 1, 0)).Children(func() {
			ui.Icon(Icon("eye-off")).Style(style.Width(14), style.Height(14), style.TextColor(pal.TextFaint), style.NoShrink(true))
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
				clipped(title).Style(style.FontSize(13), style.FontWeight(500))
				if source != "" {
					clipped(source).Style(style.FontSize(10.5), style.TextColor(pal.TextFaint))
				}
			})
			aiTag(locales.UpdatesIgnoredBadge(shortVer), pal.Muted, style.Palette.TextMuted)
			ui.Button(locales.UpdatesRestoreRelease()).Key("restore").Style(style.Height(26)).OnClick(func() {
				a.restoreIgnoredUpdate(entry)
			})
		})
	})
	ui.Show(func() bool {
		a.readGeneral()
		if len(a.UpdatesPinned)+len(a.UpdatesIgnored) == 0 {
			return true
		}
		filter := strings.ToLower(strings.TrimSpace(a.updatesFilter))
		if filter == "" {
			return false
		}
		for _, prefKey := range a.UpdatesPinned {
			title, source := updatePrefDisplay(prefKey)
			if strings.Contains(strings.ToLower(title+" "+source+" "+prefKey), filter) {
				return false
			}
		}
		for _, entry := range a.UpdatesIgnored {
			prefKey, ver, _ := strings.Cut(entry, "@")
			title, source := updatePrefDisplay(prefKey)
			if strings.Contains(strings.ToLower(title+" "+source+" "+ver+" "+entry), filter) {
				return false
			}
		}
		return true
	}, func() {
		cardNote(locales.UpdatesNone())
	})
}

// updateGroupCheckbox changes only the visible, supported rows of a group.
func (a *App) updateGroupCheckbox(title string, getRows func() []updateRow) {
	compute := func() (ui.CheckState, []string) {
		rows := getRows()
		var keys []string
		selected := 0
		for _, r := range rows {
			if r.choosable {
				keys = append(keys, r.key)
				if a.updateChosen(r) {
					selected++
				}
			}
		}
		state := ui.CheckOff
		if selected > 0 && selected == len(keys) {
			state = ui.CheckOn
		} else if selected > 0 {
			state = ui.CheckMixed
		}
		return state, keys
	}
	state := ui.NewSignal(ui.Untrack(func() ui.CheckState {
		st, _ := compute()
		return st
	}))
	ui.Watch(func() ui.CheckState {
		a.readSnap()
		a.readGeneral()
		st, _ := compute()
		return st
	}, func(st, _ ui.CheckState) {
		if state.Peek() != st {
			state.Set(st)
		}
	})
	ui.CheckboxState(state, "").Key("all").Label(locales.UpdatesSelectGroup(title)).
		Disabled(func() bool {
			a.readSnap()
			a.readGeneral()
			_, keys := compute()
			return len(keys) == 0
		}).
		OnChange(func() {
			_, keys := compute()
			if a.updateChoice == nil {
				a.updateChoice = map[string]bool{}
			}
			want := state.Peek() == ui.CheckOn
			for _, key := range keys {
				a.updateChoice[key] = want
			}
			a.Notify()
		})
}

// updatesChecked is when updates were last checked, the oldest of the
// package managers' checks, or of the loaded version lists when no package
// manager has a recorded check time; zero when none was.
func (a *App) updatesChecked() time.Time {
	var oldest time.Time
	add := func(t time.Time) {
		if !t.IsZero() && (oldest.IsZero() || t.Before(oldest)) {
			oldest = t
		}
	}
	for _, m := range a.managersChecked() {
		add(m.UpdatesFetched)
	}
	if !oldest.IsZero() {
		return oldest
	}
	if a.NodeVersions != nil {
		add(a.NodeVersions.Fetched)
	}
	if a.JSVersions != nil {
		add(a.JSVersions.Npm.Fetched)
		add(a.JSVersions.Pnpm.Fetched)
		add(a.JSVersions.Yarn.Fetched)
	}
	if a.BunLatest != nil {
		add(a.BunLatest.Fetched)
	}
	if a.GoVersions != nil {
		add(a.GoVersions.Fetched)
	}
	if a.PythonVersions != nil {
		add(a.PythonVersions.Fetched)
	}
	if a.PHPVersions != nil {
		add(a.PHPVersions.Fetched)
	}
	if a.RustVersions != nil {
		add(a.RustVersions.Fetched)
	}
	if a.DotnetVersions != nil {
		add(a.DotnetVersions.Fetched)
	}
	if a.RubyVersions != nil {
		add(a.RubyVersions.Fetched)
	}
	if a.JavaVersions != nil {
		add(a.JavaVersions.Fetched)
	}
	if a.AgentVersions != nil {
		add(a.AgentVersions.Fetched)
	}
	if a.MiseOutdated != nil {
		add(a.MiseOutdated.Fetched)
	}
	return oldest
}

// updatesChecking reports whether any package manager, version list, agent,
// or mise outdated check is currently running.
func (a *App) updatesChecking() bool {
	if a.MiseChecking || a.AgentChecking {
		return true
	}
	for _, busy := range a.PackageChecks {
		if busy {
			return true
		}
	}
	for _, busy := range a.VersionChecks {
		if busy {
			return true
		}
	}
	return false
}

// updateErrors lists update-check failures for installed tools, agents, mise,
// and package managers. Offline notices are omitted when VersionLists
// is turned off, because the page already shows a dedicated offline note.
func (a *App) updateErrors() []string {
	if a.Snapshot == nil {
		return nil
	}
	offline := locales.VersionsOffline()
	var out []string
	add := func(source, msg string) {
		if msg == "" || (!a.VersionLists && msg == offline) {
			return
		}
		out = append(out, source+": "+msg)
	}
	versionErrs := []struct {
		tool, title, err string
	}{
		{"node", "Node.js", a.NodeVersionsErr},
		{"bun", "Bun", a.BunLatestErr},
		{"go", "Go", a.GoVersionsErr},
		{"python", "Python", a.PythonVersionsErr},
		{"php", "PHP", a.PHPVersionsErr},
		{"rust", "Rust", a.RustVersionsErr},
		{"dotnet", ".NET", a.DotnetVersionsErr},
		{"ruby", "Ruby", a.RubyVersionsErr},
		{"java", "Java", a.JavaVersionsErr},
	}
	for _, v := range versionErrs {
		if st, ok := a.Snapshot.Tool(v.tool); ok && len(listed(st.Installations)) > 0 {
			add(v.title, v.err)
		}
	}
	if a.JSVersionsErr != "" {
		for _, tool := range []string{"npm", "pnpm", "yarn"} {
			if st, ok := a.Snapshot.Tool(tool); ok && len(listed(st.Installations)) > 0 {
				add("npm / pnpm / Yarn", a.JSVersionsErr)
				break
			}
		}
	}
	if a.AgentVersionsErr != "" {
		for _, ag := range a.Snapshot.Agents {
			if len(listed(ag.Installations)) > 0 {
				add(locales.AgentsTitle(), a.AgentVersionsErr)
				break
			}
		}
	}
	if a.MiseOutdatedErr != "" {
		add("mise", a.MiseOutdatedErr)
	}
	for _, m := range a.managersChecked() {
		if m.UpdateError != "" {
			add(m.Name, m.UpdateError)
		}
	}
	return out
}

// updateRowAction returns the navigation callback when clicking an update row,
// or nil if the row has no dedicated destination.
func (a *App) updateRowAction(r updateRow) func() {
	if r.version != nil {
		u := *r.version
		if u.Agent {
			return func() { a.router.Push(agentPath(u.Tool)) }
		}
		switch u.Tool {
		case "npm", "pnpm", "yarn":
			return func() { a.router.Push("/tools/jspm") }
		case "kubectl", "helm", "kind":
			return func() { a.router.Push(kubePage) }
		case "node", "bun", "python", "php", "rust", "go", "java", "ruby", "dotnet":
			return func() { a.router.Push("/tools/" + u.Tool) }
		default:
			return func() {
				a.cliTab = 0
				a.cliFilter = u.Tool
				a.Notify()
				a.router.Push(cliPage)
			}
		}
	}
	if r.m.Path != "" {
		mgrPath, pkgName := r.m.Path, r.pkg.Name
		return func() {
			a.openPackageSearch(mgrPath, pkgName)
		}
	}
	return nil
}

// updateRowView is an update in the table: its check box when Hearth
// updates it, what it is and how it goes, and from what version to what.
func (a *App) updateRowView(r updateRow) {
	row := ui.Row().Key(r.key).Group().Style(
		rowMotion, colorFade,
		style.Gap(12), style.Padding(6, 16), style.MinHeight(50), style.Align(style.Center),
		style.Background(style.Palette.Background.Alpha(0)),
		style.Hover(style.Background(pal.RowHover)),
		style.BorderColor(pal.Line), style.BorderWidth(0, 0, 1, 0),
	)
	row.Children(func() {
		if r.choosable {
			onSig := ui.NewSignal(a.updateChosen(r))
			ui.Watch(func() bool {
				a.readSnap()
				a.readGeneral()
				return a.updateChosen(r)
			}, func(v, _ bool) {
				if onSig.Peek() != v {
					onSig.Set(v)
				}
			})
			ui.Checkbox(onSig, "").Key("check").Label(r.title).OnChange(func() {
				if a.updateChoice == nil {
					a.updateChoice = map[string]bool{}
				}
				a.updateChoice[r.key] = onSig.Peek()
				a.Notify()
			})
		} else {
			offSig := ui.NewSignal(false)
			cb := ui.Checkbox(offSig, "").Key("check-disabled").Label(r.title).Disabled(true)
			if tip := cmp.Or(r.captionTip, r.caption); tip != "" {
				cb.Tooltip(tip)
			}
		}
		// A cask's version adds its download's hash, as 3.29.9,306d153d…:
		// the tooltip has it whole.
		short := func(v string) string { v, _, _ = strings.Cut(v, ","); return v }
		versions, whole := short(r.to), r.to
		if r.from != "" {
			versions, whole = short(r.from)+" → "+versions, r.from+" → "+r.to
		}
		iconKey := updateRowIconKey(r)
		body := func(hasChevron bool) {
			entityTile(iconKey, 28)
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
				if r.newLine {
					ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
						clipped(r.title).Style(style.FontSize(13), style.FontWeight(500))
						aiTag(locales.UpdatesNewBranchTag(), pal.Subtle, style.Palette.TextMuted).Style(style.NoShrink(true))
					})
				} else {
					clipped(r.title).Style(style.FontSize(13), style.FontWeight(500))
				}
				if r.caption != "" {
					capEl := ui.Text(r.caption).Style(style.SingleLine(true), style.FontSize(11), style.TextColor(pal.TextFaint))
					if r.captionTip != "" && r.captionTip != r.caption {
						capEl.Tooltip(r.captionTip)
					} else {
						tipIfTruncated(capEl, r.caption)
					}
				}
			})
			verEl := ui.Text(versions).Style(style.Font(FontMono), style.FontSize(12), style.NoShrink(true), style.MaxWidth(280), style.SingleLine(true))
			if whole != versions {
				verEl.Tooltip(whole)
			} else {
				tipIfTruncated(verEl, whole)
			}
			ui.Box().Style(style.Width(14), style.Height(14), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true)).Children(func() {
				if hasChevron {
					ui.Icon(Icon("chevron-right")).Style(
						style.Width(14), style.Height(14),
						style.TextColor(pal.TextFaint),
						style.GroupHover(style.TextColor(style.Palette.TextMuted)),
					)
				}
			})
		}
		if open := a.updateRowAction(r); open != nil {
			b := ui.ButtonBase().Key("open").Style(style.Grow(1), style.MinWidth(0), style.Gap(10), style.Align(style.Center)).Label(locales.UpdatesOpenTool(r.title))
			b.Children(func() { body(true) })
			b.OnClick(func() {
				open()
			})
		} else {
			ui.Row().Style(style.Grow(1), style.MinWidth(0), style.Gap(10), style.Align(style.Center)).Children(func() { body(false) })
		}
		prefKey := updatePrefKey(r)
		targetVer := r.to
		ui.Row().Style(style.Gap(2), style.Align(style.Center), style.NoShrink(true)).Children(func() {
			subtleSquareIconButton("pin", "pin", locales.UpdatesPinVersion(), 26, func() {
				a.pinUpdate(prefKey)
			})
			subtleSquareIconButton("ignore", "eye-off", locales.UpdatesIgnoreRelease(short(targetVer)), 26, func() {
				a.ignoreUpdate(prefKey, targetVer)
			})
		})
	})
}

// checkUpdatesButton revalidates version lists, agent releases, and
// package-manager updates right now, bypassing the daily cache.
func (a *App) checkUpdatesButton() {
	headerRefreshButton("updates-check", locales.UpdatesCheckNow(),
		func() bool {
			a.readSnap()
			a.readGeneral()
			return a.updatesChecking()
		},
		func() bool {
			a.readSnap()
			a.readGeneral()
			return a.CheckUpdates == nil || !a.VersionLists || a.Snapshot == nil
		},
		func() {
			if a.CheckUpdates != nil {
				a.CheckUpdates()
			}
		},
	)
}

// updateButton is the header's button that updates the chosen rows, each
// through the manager that keeps it, in one plan: the versions first, then
// the packages by manager; nothing when none is chosen.
func (a *App) updateButton() {
	chosenRows := func() []updateRow {
		visibleGroups := a.visibleUpdateGroups(a.updateGroups())
		var chosen []updateRow
		for _, g := range visibleGroups {
			for _, r := range g.rows {
				if a.updateChosen(r) {
					chosen = append(chosen, r)
				}
			}
		}
		return chosen
	}
	hasChosen := ui.NewMemo(func() bool {
		a.readSnap()
		a.readGeneral()
		return len(chosenRows()) > 0
	})
	ui.Show(hasChosen.Get, func() {
		ui.PrimaryButton(func() string {
			a.readSnap()
			a.readGeneral()
			return locales.UpdatesRunChosen(len(chosenRows()))
		}).Key("updates-run").Style(style.Height(controlHeight)).ContentTransition(numericTransition).OnClick(func() {
			chosen := chosenRows()
			if len(chosen) == 0 {
				return
			}
			var plans []ops.Plan
			var managers []inventory.PackageManager
			byManager := map[string][]inventory.SystemPackage{}
			mise := false
			for _, r := range chosen {
				if r.version != nil {
					mise = mise || a.newMise(*r.version)
					if p, ok := a.updatePlan(*r.version); ok {
						plans = append(plans, p)
					}
					continue
				}
				if _, seen := byManager[r.m.Path]; !seen {
					managers = append(managers, r.m)
				}
				byManager[r.m.Path] = append(byManager[r.m.Path], r.pkg)
			}
			for _, m := range managers {
				if p, ok := a.packagePlan(ops.PackageUpgrade, m, byManager[m.Path]); ok {
					plans = append(plans, p)
				}
			}
			// The choice stays: what was updated leaves the table with the
			// next scan, and a plan cancelled keeps what was checked.
			p, ok := ops.UpdatePlan(plans)
			switch {
			case !ok:
			case mise:
				a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
					s, err := ops.SetUpMise(env)
					return ops.WithMise(p, s), err
				}, a.proposeOrSay)
			default:
				a.Propose(p)
			}
		})
	})
}

// updateCount is how many versions, packages, and app updates are available;
// "—" before any is known or while checking with none found yet.
func (a *App) updateCount() string {
	known := false
	for _, m := range a.managersChecked() {
		known = known || m.UpdatesKnown
	}
	nv, np := updateCounts(a.updateGroups())
	appUpdate := 0
	if a.AppUpdateAvailable != "" {
		appUpdate = 1
	}
	total := nv + np + appUpdate
	if (!known || a.updatesChecking()) && total == 0 {
		return "—"
	}
	return strconv.Itoa(total)
}

// updatePlan is the plan that installs u: a fix through the manager of the
// copy it replaces, a new line beside the copies through the one new
// versions install through, or mise when there is none (newMise says it
// is set up first); false when Hearth cannot.
func (a *App) updatePlan(u updates.Update) (ops.Plan, bool) {
	if u.Agent {
		return ops.AgentNpmUpdatePlan(u.Tool, agentTitle(u.Tool), u.Copy, a.findAgent(u.Tool))
	}
	if u.Mise != "" {
		detect := a.detectMiseTool(u.Tool)
		if u.Kind == updates.NewLine {
			return ops.VersionPlan(ops.VersionInstall, ops.VersionTarget{Tool: u.Mise, Title: u.Tool, Manager: "mise", Version: u.Version}, detect)
		}
		from := ops.VersionTarget{Tool: u.Tool, Title: u.Tool, Manager: "mise", Version: u.Copy.Version, Root: u.Copy.Source.Root}
		return ops.VersionUpdatePlan(ops.VersionUpdate{From: from, To: ops.VersionTarget{Version: u.Version}, Mise: u.Mise}, detect)
	}
	if u.Kind == updates.NewLine {
		if u.Tool == "npm" {
			return ops.Plan{}, false
		}
		st, _ := a.toolState(u.Tool)
		manager := a.installManager(st)
		version, label := u.Version, versionLabel(u.Tool, u.Version)
		if u.Tool == "java" {
			// Its managers install the newest Temurin of a line.
			version, _, _ = strings.Cut(version, ".")
			label = "Temurin " + version
		}
		if manager == "" {
			if a.BuildPlan == nil {
				return ops.Plan{}, false
			}
			manager = "mise"
		}
		return a.versionPlan(ops.VersionInstall, u.Tool, manager, version, label, "")
	}
	in := u.Copy
	if in.Source.Kind != inventory.KindVersionManager || in.Source.Shim {
		return ops.Plan{}, false
	}
	manager := in.Source.Manager
	if manager == "mise" && in.Default {
		// mise use -g would pin the config's range, as "22" or "latest",
		// to the release: mise upgrade moves the default within it, when
		// mise sees the release in it.
		name := filepath.Base(filepath.Dir(in.Source.Root))
		t, ok := a.miseOutdated(name)
		if !ok || !sameMiseVersion(t.Current, in.Version, in.Source.Version) || !miseInRangeMatch(u.Tool, in.Version, t.InRange, u.Version) {
			return ops.Plan{}, false
		}
		targetVer := strings.TrimPrefix(t.InRange, "v")
		u.Mise, u.Tool = name, toolTitle(u.Tool)
		from := ops.VersionTarget{Tool: name, Title: u.Tool, Manager: "mise", Version: in.Version, Label: versionLabel(name, in.Version), Root: in.Source.Root}
		return ops.VersionUpdatePlan(ops.VersionUpdate{From: from, To: ops.VersionTarget{Version: targetVer, Label: versionLabel(name, targetVer)}, Mise: name}, a.detect(name))
	}
	vu := ops.VersionUpdate{
		From:    a.versionTarget(u.Tool, manager, cmp.Or(in.Source.Version, in.Version), versionLabel(u.Tool, in.Version), in.Source.Root),
		To:      a.versionTarget(u.Tool, manager, u.Version, versionLabel(u.Tool, u.Version), ""),
		Default: in.Default,
		Globals: globals(in),
	}
	if in.Rust != nil {
		vu.Toolchain = in.Rust.Name
	}
	return ops.VersionUpdatePlan(vu, a.detect(u.Tool))
}

func sameMiseVersion(miseCur, copyVer, sourceVer string) bool {
	cur := strings.TrimPrefix(miseCur, "v")
	if cur == "" {
		return false
	}
	return cur == strings.TrimPrefix(copyVer, "v") || (sourceVer != "" && cur == strings.TrimPrefix(sourceVer, "v"))
}

func miseInRangeMatch(tool, current, inRange, want string) bool {
	inRange = strings.TrimPrefix(inRange, "v")
	want = strings.TrimPrefix(want, "v")
	current = strings.TrimPrefix(current, "v")
	if inRange == "" || inRange == current {
		return false
	}
	if inRange == want {
		return true
	}
	return miseVersionLine(tool, current) != "" && miseVersionLine(tool, current) == miseVersionLine(tool, inRange)
}

func miseVersionLine(tool, ver string) string {
	ver = strings.TrimPrefix(ver, "v")
	parts := strings.Split(ver, ".")
	switch tool {
	case "go", "python", "php", "ruby", "dotnet":
		if len(parts) >= 2 {
			return parts[0] + "." + parts[1]
		}
	default:
		if len(parts) >= 1 && parts[0] != "" {
			return parts[0]
		}
	}
	return ""
}

// newMise reports that u's plan needs mise set up first: a new line of a
// tool no version manager keeps yet.
func (a *App) newMise(u updates.Update) bool {
	if u.Agent || u.Kind != updates.NewLine || u.Mise != "" || u.Tool == "npm" || u.Tool == "yarn" {
		return false
	}
	st, _ := a.toolState(u.Tool)
	return a.installManager(st) == ""
}

// miseOutdated is what mise outdated said of its tool name; false when it
// said nothing.
func (a *App) miseOutdated(name string) (versions.MiseTool, bool) {
	if a.MiseOutdated == nil {
		return versions.MiseTool{}, false
	}
	t, ok := a.MiseOutdated.Tools[name]
	return t, ok
}

// detectMiseTool finds mise's tool of the folder name again, for a plan's
// check: its versions as the tool's copies.
func (a *App) detectMiseTool(name string) ops.Detect {
	d := a.detect("mise")
	if d == nil {
		return nil
	}
	return func(ctx context.Context) (inventory.ToolState, error) {
		st, err := d(ctx)
		if err != nil {
			return inventory.ToolState{}, err
		}
		out := inventory.ToolState{Tool: name}
		for _, mt := range st.MiseTools {
			if mt.Name == name {
				out.Installations = mt.Installations
			}
		}
		return out, nil
	}
}

// globals reports packages installed globally into a copy, which go with
// it: Node's besides the npm and Corepack it comes with; any Python or
// Ruby, whose pip and gem Hearth does not tell from those they come with.
func globals(in inventory.Installation) bool {
	switch in.Tool {
	case "node":
		return slices.ContainsFunc(in.Packages, func(p inventory.Package) bool { return p.Name != "npm" && p.Name != "corepack" })
	case "python", "ruby":
		return true
	}
	return false
}

// flatpakBuild names a Flatpak commit, which stands for a version a
// package or its update has none of, as "build 40a4a730925d".
func flatpakBuild(manager, v string) string {
	if manager == "flatpak" && commitID.MatchString(v) {
		return locales.UpdatesBuild(v)
	}
	return v
}

// commitID is the short commit Flatpak shows, 12 hex digits.
var commitID = regexp.MustCompile(`^[0-9a-f]{12}$`)
