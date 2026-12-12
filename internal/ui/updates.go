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
func (a *App) updateGroups(c *ui.Context) []updateGroup {
	now := c.Now()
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
}

func (a *App) unpinUpdate(prefKey string) {
	a.UpdatesPinned = slices.DeleteFunc(slices.Clone(a.UpdatesPinned), func(entry string) bool {
		return entry == prefKey
	})
	a.savePreferences()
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
}

func (a *App) restoreIgnoredUpdate(entry string) {
	a.UpdatesIgnored = slices.DeleteFunc(slices.Clone(a.UpdatesIgnored), func(v string) bool {
		return v == entry
	})
	a.savePreferences()
}

func (a *App) resetAllPinnedIgnored() {
	a.UpdatesPinned = nil
	a.UpdatesIgnored = nil
	a.savePreferences()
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

func (a *App) updatesView(c *ui.Context, p page) {
	ui.Column(c).Fill().Children(func() {
		t := c.Theme()
		pal := Colors(t)
		groups := a.updateGroups(c)
		visibleGroups := a.visibleUpdateGroups(groups)
		var chosen []updateRow
		for _, g := range visibleGroups {
			for _, r := range g.rows {
				if a.updateChosen(r) {
					chosen = append(chosen, r)
				}
			}
		}
		nv, np := updateCounts(groups)
		heldN := len(a.UpdatesPinned) + len(a.UpdatesIgnored)
		checking := a.updatesChecking()
		freshness := ""
		if checking {
			freshness = locales.Checking()
		} else if when := a.updatesChecked(); !when.IsZero() {
			freshness = locales.ProblemsChecked() + " " + ago(c, when)
		}
		a.headerWith(c, p.title(), p.subtitle(), headerExtras{
			before: func() {
				headerFreshness(c, checking, freshness)
			},
			after: func() {
				a.checkUpdatesButton(c)
				a.updateButton(c, chosen)
			},
			help: func() {
				helpSection(c, locales.CleanupAtOnce(), "", true, func() {
					helpRow(c, locales.UpdatesAtOnceRow(), locales.UpdatesAtOnceCaption(), true)
					if hasPackageManager(a.Snapshot, "brew") {
						helpRow(c, locales.UpdatesNeededDepsRow(), locales.UpdatesNeededDepsCaption(), false)
					}
				})
				helpSection(c, locales.CleanupYourChoice(), "", false, func() {
					helpRow(c, locales.UpdatesLinesRow(), locales.UpdatesLineCaption(), true)
					helpRow(c, locales.UpdatesAppsRow(), locales.UpdatesAppsCaption(), false)
					helpRow(c, locales.UpdatesDepsRow(), locales.UpdatesDepsCaption(), false)
				})
				helpSection(c, locales.CleanupNotOffered(), "", false, func() {
					helpRow(c, locales.UpdatesPinnedRow(), locales.UpdatesPinnedCaption(), true)
					helpRow(c, locales.UpdatesSystemRow(), locales.UpdatesSystemCaption(), false)
					helpRow(c, locales.UpdatesManualRow(), locales.UpdatesManualCaption(), false)
				})
			},
		})
		ui.Column(c).Grow(1).MinHeight(0).Gap(14).Padding(20, 28, 24, 28).Children(func() {
			if a.AppUpdateAvailable != "" && a.CheckAppUpdate != nil {
				ui.Row(c.Key("hearth-app-update-banner")).Shrink(0).Gap(12).Padding(12, 16).Radius(12).
					Background(pal.AccentSoft).BorderWidth(1).BorderColor(Accent.Alpha(0.28)).AlignItems(ui.Center).Children(func() {
					ui.Box(c).Size(32, 32).Shrink(0).Radius(8).Background(Accent.Alpha(0.14)).Center().Children(func() {
						ui.Icon(c, Icon("circle-arrow-up")).Size(18, 18).TextColor(Accent)
					})
					ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
						ui.Text(c, locales.AppUpdateBannerTitle(a.AppUpdateAvailable)).FontSize(13.5).FontWeight(600).TextColor(t.Text)
						ui.Text(c, locales.AppUpdateBannerHint()).FontSize(12).TextColor(t.TextMuted)
					})
					ui.PrimaryButton(c.Key("hearth-app-update-btn"), locales.AppUpdateInstallButton()).Height(controlHeight).OnClick(a.CheckAppUpdate)
				})
			}
			toolbar := ui.Row(c).Gap(10).AlignItems(ui.Center).Shrink(0)
			if narrow(c) {
				toolbar.Wrap()
			}
			toolbar.Children(func() {
				segments(c, "updates-tabs", &a.updatesTab, []segment{
					{locales.TabAll(), strconv.Itoa(nv + np)},
					{locales.UpdatesVersions(), strconv.Itoa(nv)},
					{locales.UpdatesPackages(), strconv.Itoa(np)},
					{locales.UpdatesSegmentPinned(), strconv.Itoa(heldN)},
				})
				ui.Box(c).Grow(1).Height(1)
				ui.SearchField(c.Key("updates-filter"), &a.updatesFilter).Bind(&a.filterField).Placeholder(locales.CleanupFilter()).Height(controlHeight).Width(200)
			})
			checking := a.updatesChecking()
			errs := a.updateErrors()
			if a.updatesTab == 3 {
				a.updatesPinnedIgnoredIsland(c)
				return
			}
			if a.Snapshot == nil {
				toolNote(c, locales.UpdatesWaiting())
				return
			}
			if checking {
				ui.Box(c).Shrink(0).Children(func() { toolNote(c, locales.UpdatesChecking()) })
			}
			if !a.VersionLists {
				ui.Box(c).Shrink(0).Children(func() { toolNote(c, locales.UpdatesOffline()) })
			}
			for _, msg := range errs {
				m := msg
				ui.Box(c).Shrink(0).Children(func() { warningRow(c, m) })
			}
			if a.updatesTab == 0 || a.updatesTab == 2 {
				a.updatesLocalIndexNotices(c)
			}
			if nv+np == 0 {
				switch {
				case checking || !a.VersionLists:
				case len(errs) > 0:
					toolNote(c, locales.UpdatesCheckFailed())
				default:
					toolNote(c, locales.UpdatesEmpty())
				}
				if heldN > 0 {
					a.updatesPinnedIgnoredIsland(c)
				}
				return
			}
			scrollIsland(c, "updates-list-scroll", nil, func() {
				shown := 0
				for _, g := range visibleGroups {
					ui.Row(c.Key("group:"+g.title)).Gap(12).Padding(8, 16).AlignItems(ui.Center).Background(c.Theme().Background).BorderWidth(0, 0, 1, 0).BorderColor(pal.Line).Children(func() {
						a.updateGroupCheckbox(c, g.title, g.rows)
						ui.Text(c, strings.ToUpper(g.title)).Grow(1).FontSize(10.5).FontWeight(600).TextColor(pal.TextFaint).SingleLine()
						ui.Text(c, strconv.Itoa(len(g.rows))).Font(FontMono).FontSize(10.5).TextColor(pal.TextFaint)
					})
					for _, r := range g.rows {
						shown++
						a.updateRowView(c, r)
					}
				}
				if shown == 0 {
					cardNote(c, locales.UpdatesNone())
				}
				if a.updatesTab == 0 && heldN > 0 {
					a.updatesPinnedIgnoredSection(c)
				}
			}, nil)
		})
	})
}

// updatesLocalIndexNotices surfaces managers that cannot refresh package lists
// rootlessly in the background (Zypper, APK, and Pacman without checkupdates),
// offering an explicit confirmed index refresh where safe.
func (a *App) updatesLocalIndexNotices(c *ui.Context) {
	t := c.Theme()
	pal := Colors(t)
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
		ui.Row(c.Key("local-index:"+key)).Shrink(0).Gap(10).Padding(8, 12).Radius(9).AlignItems(ui.Center).
			Background(pal.Subtle).BorderWidth(1).BorderColor(pal.Line).Children(func() {
			ui.Icon(c, Icon("info")).Size(14, 14).Shrink(0).TextColor(pal.TextFaint)
			ui.Text(c, text).FontSize(12).TextColor(t.TextMuted).Wrap().Grow(1).MinWidth(0)
			if hasPlan {
				p := plan
				ui.Button(c.Key("refresh"), locales.PkgRefresh()).Height(rowControlHeight).Shrink(0).
					Disabled(a.PackageChecks[mgr.Path] || a.Scanning).OnClick(func() { a.Propose(p) })
			}
		})
	}
}

func (a *App) updatesPinnedIgnoredIsland(c *ui.Context) {
	pal := Colors(c.Theme())
	total := len(a.UpdatesPinned) + len(a.UpdatesIgnored)
	header := func() {
		ui.Row(c).Padding(12, 16).Gap(8).AlignItems(ui.Center).BorderWidth(0, 0, 1, 0).BorderColor(pal.Line).Children(func() {
			ui.Text(c, locales.UpdatesPinnedCardTitle()).FontSize(13.5).FontWeight(600).Grow(1).MinWidth(0).SingleLine()
			if total > 0 {
				ui.Button(c.Key("updates-reset-all"), locales.UpdatesResetAll()).Height(26).OnClick(a.resetAllPinnedIgnored)
			}
		})
	}
	scrollIsland(c, "updates-pinned-scroll", header, func() {
		a.updatesPinnedIgnoredRows(c)
	}, nil)
}

func (a *App) updatesPinnedIgnoredSection(c *ui.Context) {
	t := c.Theme()
	pal := Colors(t)
	total := len(a.UpdatesPinned) + len(a.UpdatesIgnored)
	if total == 0 {
		return
	}
	ui.Row(c).Gap(12).Padding(8, 16).AlignItems(ui.Center).Background(t.Background).BorderWidth(1, 0, 1, 0).BorderColor(pal.Line).Children(func() {
		ui.Text(c, strings.ToUpper(locales.UpdatesPinnedCardTitle())).Grow(1).FontSize(10.5).FontWeight(600).TextColor(pal.TextFaint).SingleLine()
		ui.Button(c.Key("updates-reset-all"), locales.UpdatesResetAll()).Height(rowControlHeight).OnClick(a.resetAllPinnedIgnored)
	})
	a.updatesPinnedIgnoredRows(c)
}

func (a *App) updatesPinnedIgnoredRows(c *ui.Context) {
	t := c.Theme()
	pal := Colors(t)
	filter := strings.ToLower(strings.TrimSpace(a.updatesFilter))
	total := len(a.UpdatesPinned) + len(a.UpdatesIgnored)
	if total == 0 {
		cardNote(c, locales.UpdatesNone())
		return
	}
	shown := 0
	for _, prefKey := range a.UpdatesPinned {
		title, source := updatePrefDisplay(prefKey)
		if filter != "" && !strings.Contains(strings.ToLower(title+" "+source+" "+prefKey), filter) {
			continue
		}
		shown++
		key := prefKey
		ui.Row(c.Key("pinned:"+key)).Gap(10).Padding(8, 16).MinHeight(44).AlignItems(ui.Center).
			BorderWidth(0, 0, 1, 0).BorderColor(pal.Line).Children(func() {
			ui.Icon(c, Icon("pin")).Size(14, 14).TextColor(Accent).Shrink(0)
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				clipped(c, title).FontSize(13).FontWeight(500)
				if source != "" {
					clipped(c, source).FontSize(10.5).TextColor(pal.TextFaint)
				}
			})
			aiTag(c, locales.UpdatesPinnedBadge(), pal.AccentSoft, Accent)
			ui.Button(c.Key("unpin"), locales.UpdatesUnpinVersion()).Height(26).OnClick(func() {
				a.unpinUpdate(key)
			})
		})
	}
	for _, entry := range a.UpdatesIgnored {
		prefKey, ver, _ := strings.Cut(entry, "@")
		title, source := updatePrefDisplay(prefKey)
		if filter != "" && !strings.Contains(strings.ToLower(title+" "+source+" "+ver+" "+entry), filter) {
			continue
		}
		shown++
		raw := entry
		shortVer, _, _ := strings.Cut(ver, ",")
		ui.Row(c.Key("ignored:"+raw)).Gap(10).Padding(8, 16).MinHeight(44).AlignItems(ui.Center).
			BorderWidth(0, 0, 1, 0).BorderColor(pal.Line).Children(func() {
			ui.Icon(c, Icon("eye-off")).Size(14, 14).TextColor(pal.TextFaint).Shrink(0)
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				clipped(c, title).FontSize(13).FontWeight(500)
				if source != "" {
					clipped(c, source).FontSize(10.5).TextColor(pal.TextFaint)
				}
			})
			aiTag(c, locales.UpdatesIgnoredBadge(shortVer), pal.Muted, t.TextMuted)
			ui.Button(c.Key("restore"), locales.UpdatesRestoreRelease()).Height(26).OnClick(func() {
				a.restoreIgnoredUpdate(raw)
			})
		})
	}
	if shown == 0 {
		cardNote(c, locales.UpdatesNone())
	}
}

// updateGroupCheckbox changes only the visible, supported rows of a group.
func (a *App) updateGroupCheckbox(c *ui.Context, title string, rows []updateRow) {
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
	if ui.CheckboxState(c.Key("all"), &state, "").Label(locales.UpdatesSelectGroup(title)).Disabled(len(keys) == 0).Changed() {
		if a.updateChoice == nil {
			a.updateChoice = map[string]bool{}
		}
		for _, key := range keys {
			a.updateChoice[key] = state == ui.CheckOn
		}
	}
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
func (a *App) updateRowView(c *ui.Context, r updateRow) {
	t := c.Theme()
	pal := Colors(t)
	row := ui.Row(c.Key(r.key)).Gap(12).Padding(6, 16).MinHeight(50).AlignItems(ui.Center).BorderWidth(0, 0, 1, 0).BorderColor(pal.Line)
	rowBg := t.Background.Alpha(0)
	if row.Hovered() {
		rowBg = pal.RowHover
	}
	row.Background(row.AnimateColor("bg", rowBg, ui.Animation{Duration: 120 * time.Millisecond}))
	row.Children(func() {
		if r.choosable {
			on := a.updateChosen(r)
			if ui.Checkbox(c.Key("check"), &on, "").Label(r.title).Changed() {
				if a.updateChoice == nil {
					a.updateChoice = map[string]bool{}
				}
				a.updateChoice[r.key] = on
			}
		} else {
			off := false
			cb := ui.Checkbox(c.Key("check-disabled"), &off, "").Label(r.title).Disabled(true)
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
		body := func(chevronColor ui.Color) {
			entityTile(c, iconKey, 28)
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				if r.newLine {
					ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
						clipped(c, r.title).FontSize(13).FontWeight(500)
						aiTag(c, locales.UpdatesNewBranchTag(), pal.Subtle, t.TextMuted).Shrink(0)
					})
				} else {
					clipped(c, r.title).FontSize(13).FontWeight(500)
				}
				if r.caption != "" {
					capEl := ui.Text(c, r.caption).SingleLine().FontSize(11).TextColor(pal.TextFaint)
					if r.captionTip != "" && r.captionTip != r.caption {
						capEl.Tooltip(r.captionTip)
					} else {
						tipIfTruncated(capEl, r.caption)
					}
				}
			})
			verEl := ui.Text(c, versions).Font(FontMono).FontSize(12).Shrink(0).MaxWidth(280).SingleLine()
			if whole != versions {
				verEl.Tooltip(whole)
			} else {
				tipIfTruncated(verEl, whole)
			}
			ui.Box(c).Size(14, 14).Center().Shrink(0).Children(func() {
				if chevronColor.A > 0 {
					ui.Icon(c, Icon("chevron-right")).Size(14, 14).TextColor(chevronColor)
				}
			})
		}
		if open := a.updateRowAction(r); open != nil {
			b := ui.ButtonBase(c.Key("open")).Grow(1).MinWidth(0).Gap(10).AlignItems(ui.Center).Label(locales.UpdatesOpenTool(r.title))
			chev := pal.TextFaint
			if row.Hovered() || b.Hovered() {
				chev = t.TextMuted
			}
			b.Children(func() { body(chev) })
			if b.Clicked() {
				open()
			}
		} else {
			ui.Row(c).Grow(1).MinWidth(0).Gap(10).AlignItems(ui.Center).Children(func() { body(ui.Color{}) })
		}
		prefKey := updatePrefKey(r)
		targetVer := r.to
		ui.Row(c).Gap(2).AlignItems(ui.Center).Shrink(0).Children(func() {
			subtleSquareIconButton(c, "pin", "pin", locales.UpdatesPinVersion(), 26, func() {
				a.pinUpdate(prefKey)
			})
			subtleSquareIconButton(c, "ignore", "eye-off", locales.UpdatesIgnoreRelease(short(targetVer)), 26, func() {
				a.ignoreUpdate(prefKey, targetVer)
			})
		})
	})
}

// checkUpdatesButton revalidates version lists, agent releases, and
// package-manager updates right now, bypassing the daily cache.
func (a *App) checkUpdatesButton(c *ui.Context) {
	headerRefreshButton(c, "updates-check", locales.UpdatesCheckNow(), a.updatesChecking(), a.CheckUpdates == nil || !a.VersionLists || a.Snapshot == nil, func() {
		if a.CheckUpdates != nil {
			a.CheckUpdates()
		}
	})
}

// updateButton is the header's button that updates the chosen rows, each
// through the manager that keeps it, in one plan: the versions first, then
// the packages by manager; nothing when none is chosen.
func (a *App) updateButton(c *ui.Context, chosen []updateRow) {
	if len(chosen) == 0 {
		return
	}
	ui.PrimaryButton(c.Key("updates-run"), locales.UpdatesRunChosen(len(chosen))).Height(controlHeight).OnClick(func() {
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
}

// updateCount is how many versions, packages, and app updates are available;
// "—" before any is known or while checking with none found yet.
func (a *App) updateCount(c *ui.Context) string {
	known := false
	for _, m := range a.managersChecked() {
		known = known || m.UpdatesKnown
	}
	nv, np := updateCounts(a.updateGroups(c))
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

// updatesEnd is the Updates item's end in the sidebar: how many there
// are.
func (a *App) updatesEnd(c *ui.Context) func() {
	nv, np := updateCounts(a.updateGroups(c))
	appUpdate := 0
	if a.AppUpdateAvailable != "" {
		appUpdate = 1
	}
	total := nv + np + appUpdate
	if total == 0 {
		return nil
	}
	return func() {
		ui.Text(c, strconv.Itoa(total)).FontSize(11).TextColor(Colors(c.Theme()).TextFaint).SingleLine()
	}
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
