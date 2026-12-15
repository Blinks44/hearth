package ui

import (
	"cmp"
	"context"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/cleanup"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/pkgmgr"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/locales"
)

const (
	packagesPage        = "/system/packages"
	packagesManagerPage = packagesPage + "/manager"
	maxPackageRows      = 300
)

// packagesManagerPath is the drill-down page for the package manager at path.
func packagesManagerPath(path string) string {
	return packagesManagerPage + "?path=" + url.QueryEscape(path)
}

// packagesEntryPath returns the sidebar destination for Package Managers:
// directly into the active/first detected manager when present, otherwise the
// landing page.
func (a *App) packagesEntryPath() string {
	if m, ok := a.activePackageManager(); ok {
		return packagesManagerPath(m.Path)
	}
	return packagesPage
}

// openPackageSearch jumps directly to mgrPath's Packages tab filtered to pkgName.
func (a *App) openPackageSearch(mgrPath, pkgName string) {
	a.cancelPackageSearch()
	a.packageManager = mgrPath
	a.packageTab = 0
	a.packageFilter = pkgName
	a.packageChosen = nil
	a.pkg.activePath = mgrPath
	a.pkg.view = pkgViewPackages
	a.pkg.detailKey = ""
	a.pkg.detailTab = 0
	a.pkg.updatesFilter = ""
	a.pkg.depsFilterQuery = ""
	a.NotifyScan()
	if mgrPath != "" {
		a.router.Push(packagesManagerPath(mgrPath))
		return
	}
	a.router.Push(packagesPage)
}

// packageManagersWithUpdates returns detected package managers with cached
// online update overlays applied.
func (a *App) packageManagersWithUpdates() []inventory.PackageManager {
	st, ok := a.Snapshot.Tool("packages")
	if !ok || len(st.PackageManagers) == 0 {
		return nil
	}
	out := make([]inventory.PackageManager, len(st.PackageManagers))
	for i, m := range st.PackageManagers {
		if checked, has := a.PackageUpdates[m.Path]; has {
			m = checked
		}
		out[i] = m
	}
	return out
}

func (a *App) packageManagerByPath(path string) (inventory.PackageManager, bool) {
	for _, m := range a.packageManagersWithUpdates() {
		if m.Path == path {
			return m, true
		}
	}
	return inventory.PackageManager{}, false
}

func (a *App) activePackageManager() (inventory.PackageManager, bool) {
	managers := a.packageManagersWithUpdates()
	if len(managers) == 0 {
		return inventory.PackageManager{}, false
	}
	for _, m := range managers {
		if m.Path == a.packageManager {
			return m, true
		}
	}
	return managers[0], true
}

func pkgManagerIcon(id string) string {
	switch id {
	case "brew":
		return "brand/homebrew"
	case "apt":
		return "brand/debian"
	case "dnf":
		return "brand/fedora"
	case "pacman":
		return "brand/archlinux"
	case "zypper":
		return "brand/opensuse"
	case "apk":
		return "brand/alpinelinux"
	case "snap":
		return "brand/snapcraft"
	case "flatpak":
		return "brand/flatpak"
	case "nix":
		return "brand/nixos"
	case "port":
		return "brand/macports"
	case "winget":
		return "brand/windows"
	case "choco":
		return "brand/chocolatey"
	case "scoop":
		return "lucide/terminal"
	default:
		return "lucide/package"
	}
}

func pkgAvailableDescription(id string) string {
	switch id {
	case "brew":
		return locales.PkgAvailableDescBrew()
	case "nix":
		return locales.PkgAvailableDescNix()
	case "port":
		return locales.PkgAvailableDescPort()
	case "winget":
		return locales.PkgAvailableDescWinget()
	case "scoop":
		return locales.PkgAvailableDescScoop()
	case "choco":
		return locales.PkgAvailableDescChoco()
	case "flatpak":
		return locales.PkgAvailableDescFlatpak()
	default:
		return ""
	}
}

func packageUpdateCount(m inventory.PackageManager) int {
	n := 0
	for _, pkg := range m.Packages {
		if pkg.Available != "" {
			n++
		}
	}
	return n
}

func packageDiskUsage(m inventory.PackageManager, sizes *inventory.Sizes) (inventory.Usage, bool) {
	if sizes == nil {
		return inventory.Usage{}, false
	}
	var total inventory.Usage
	found := false
	for _, pkg := range m.Packages {
		if u, ok := sizes.Size(pkg); ok {
			total.Bytes += u.Bytes
			total.Partial = total.Partial || u.Partial
			found = true
		}
	}
	return total, found
}

// packages renders the /system/packages landing page: detected managers,
// available managers for this OS, maintenance links, and quick jumps.
func (a *App) packages(p page) {
	landingTab := boundSignal(
		func() int { a.readGeneral(); return a.packageLandingTab },
		func(v int) { a.packageLandingTab = v; a.Notify() },
	)
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
		a.headerWith(p.title(), p.subtitle(), headerExtras{
			after: func() {
				ui.Dynamic(func() {
					a.readSnap()
					a.readGeneral()
					active, hasActive := a.activePackageManager()
					if hasActive {
						a.refreshIndexButton(active)
						target := active
						ui.PrimaryButton(locales.PkgOpenManager(target.Name)).Key("pkg-open-active").Style(style.Height(controlHeight)).OnClick(func() {
							a.packageManager = target.Path
							a.NotifyScan()
							a.router.Push(packagesManagerPath(target.Path))
						})
					}
				})
			},
			help: func() {
				helpSection(locales.PkgHowTitle(), "", true, func() {
					helpRow(locales.PkgHowScan(), locales.PkgHowScanCaption(), true)
					helpRow(locales.PkgHowPlan(), locales.PkgHowPlanCaption(), false)
					helpRow(locales.PkgHowSearch(), locales.PkgHowSearchCaption(), false)
				})
			},
		})
		ui.DynamicOn(func() bool {
			a.readSnap()
			return a.Snapshot == nil
		}, func(empty bool) {
			if empty {
				a.toolEmpty("packages", p.title())
				return
			}
			ui.Row().Style(style.NoShrink(true), style.Padding(20, 28, 10, 28), style.Gap(12), style.Align(style.Center)).Children(func() {
				ui.Watch(func() [2]int {
					a.readSnap()
					a.readGeneral()
					n := 3
					for _, m := range a.packageManagersWithUpdates() {
						if len(packageServices(a.Snapshot, m.ID)) > 0 {
							n = 4
							break
						}
					}
					return [2]int{n, a.packageLandingTab}
				}, func(v, _ [2]int) {
					if v[1] >= v[0] {
						a.packageLandingTab = v[0] - 1
						landingTab.Set(a.packageLandingTab)
					}
				})
				ui.Dynamic(func() {
					a.readSnap()
					a.readGeneral()
					managers := a.packageManagersWithUpdates()
					available := pkgmgr.AvailableManagers()
					var allServices []inventory.Database
					for _, m := range managers {
						allServices = append(allServices, packageServices(a.Snapshot, m.ID)...)
					}
					segs := []segment{
						{locales.PkgTabManagers(), strconv.Itoa(len(managers))},
						{locales.PkgTabAvailable(), strconv.Itoa(len(available))},
					}
					if len(allServices) > 0 {
						segs = append(segs, segment{locales.PkgTabServices(), strconv.Itoa(len(allServices))})
					}
					segs = append(segs, segment{"PATH", ""})
					segments("pkg-landing-tabs", landingTab, segs)
				})
			})
			a.canvasScroll("packages-scroll", func() {
				ui.Column().Style(style.Gap(18), style.Padding(4, 28, 24, 28)).Children(func() {
					ui.Dynamic(func() {
						a.readSnap()
						a.readGeneral()
						managers := a.packageManagersWithUpdates()
						active, hasActive := a.activePackageManager()
						available := pkgmgr.AvailableManagers()
						var allServices []inventory.Database
						for _, m := range managers {
							allServices = append(allServices, packageServices(a.Snapshot, m.ID)...)
						}
						servicesIdx := -1
						pathIdx := 2
						if len(allServices) > 0 {
							servicesIdx = 2
							pathIdx = 3
						}
						tab := min(a.packageLandingTab, pathIdx)
						columns(12, func() {
							switch tab {
							case 0:
								a.packagesDetectedCard(managers)
								if hasActive {
									a.packagesQuickViewsCard(active)
								}
							case 1:
								a.packagesAvailableCard(managers, available)
							case servicesIdx:
								a.packagesServicesCard(allServices)
							case pathIdx:
								a.packagesPathCard(managers)
							}
						}, func() {
							a.packagesLandingAttentionCard(managers)
							a.packagesMaintenanceCard(active, hasActive, len(allServices) > 0)
						})
					})
				})
			})
		})
	})
}

func (a *App) packagesDetectedCard(managers []inventory.PackageManager) {
	listCard(locales.PkgManagersDetected(), strconv.Itoa(len(managers)), func() {
		if len(managers) == 0 {
			cardNote(locales.PkgAvailableNoneFound())
			return
		}
		for _, m := range managers {
			mgr := m
			updates := packageUpdateCount(mgr)
			failed := pkgProbeFailed(mgr)
			var parts []string
			if mgr.Version != "" {
				parts = append(parts, mgr.Version)
			}
			loc := cmp.Or(mgr.Prefix, mgr.Path)
			if loc != "" {
				parts = append(parts, tilde(loc, a.Home))
			}
			if failed && len(mgr.Packages) == 0 {
				parts = append(parts, pkgProbeStatusLabel(mgr))
			} else if mgr.Unlisted {
				parts = append(parts, atLeast(len(mgr.Packages))+" "+locales.PkgCountNote())
			} else {
				parts = append(parts, locales.PkgCountPlural(len(mgr.Packages)))
			}
			pkgManagerNavRow("mgr:"+mgr.Path, pkgManagerIcon(mgr.ID), mgr.Name, strings.Join(parts, " · "), func() {
				if failed {
					chip(style.Palette.Warning, pal.WarningSoft, pal.WarningText, pkgProbeStatusLabel(mgr))
				}
				if updates > 0 {
					chip(style.Palette.Warning, pal.WarningSoft, pal.WarningText, locales.PkgUpdatesChip(updates))
				}
				if !ops.PackageManaged(mgr.ID) {
					aiTag(locales.PkgReadOnlyLabel(), pal.Muted, style.Palette.TextMuted)
				}
			}, func() {
				a.packageManager = mgr.Path
				a.NotifyScan()
				a.router.Push(packagesManagerPath(mgr.Path))
			})
		}
	})
}

// pkgManagerNavRow is a full-width clickable manager row matching the Docker,
// Kubernetes, and Databases overview lists: subtle row hover and trailing
// chevron instead of an explicit Open button.
func pkgManagerNavRow(key any, iconKey, name, caption string, end func(), onClick func()) {
	row := ui.ButtonBase().Key(key).Group().
		Style(
			style.Direction(style.Horizontal), style.Gap(10), style.MinHeight(46),
			style.Padding(8, 12, 8, 14), style.Align(style.Center),
			style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0),
			style.Hover(style.Background(pal.RowHover)),
			colorFade,
		).Label(name).OnClick(onClick)
	row.Children(func() {
		if iconKey != "" {
			entityTile(iconKey, 28)
		}
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(1)).Children(func() {
			tipIfTruncated(ui.Text(name).Style(style.FontSize(13), style.SingleLine(true)), name)
			if caption != "" {
				tipIfTruncated(ui.Text(caption).Style(style.FontSize(11.5), style.TextColor(pal.TextFaint), style.SingleLine(true)), caption)
			}
		})
		if end != nil {
			end()
		}
		ui.Icon(Icon("chevron-right")).Style(
			style.Width(14), style.Height(14), style.NoShrink(true),
			style.TextColor(pal.TextFaint),
			style.GroupHover(style.TextColor(Accent)),
			colorFade,
		)
	})
}

func (a *App) packagesQuickViewsCard(m inventory.PackageManager) {
	listCard(locales.PkgManagersSections(), m.Name, func() {
		ui.Row().Style(style.Gap(8), style.Padding(12, 14), style.Wrap(true)).Children(func() {
			for i, v := range packageViews() {
				view := i
				tile := ui.ButtonBase().Key("pkg-quick-"+strconv.Itoa(view)).
					Style(
						style.Padding(8, 12), style.Radius(9),
						style.BorderWidth(1), style.BorderColor(pal.Line),
						style.Background(style.Palette.Background),
						style.Hover(style.Background(pal.Subtle), style.BorderColor(pal.ControlBorder)),
						style.Gap(7), style.Align(style.Center),
						colorFade,
					).
					Label(v.label).OnClick(func() {
					a.packageManager = m.Path
					a.pkg.view = view
					a.NotifyScan()
					a.router.Push(packagesManagerPath(m.Path))
				})
				tile.Children(func() {
					ui.Icon(Icon(v.icon)).Style(style.Width(15), style.Height(15), style.NoShrink(true), style.TextColor(style.Palette.TextMuted))
					clipped(v.label).Style(style.FontSize(12.5), style.FontWeight(500), style.MinWidth(0))
				})
			}
		})
	})
}

func (a *App) packagesAvailableCard(detected []inventory.PackageManager, available []pkgmgr.AvailableManager) {
	c := ui.Current()
	listCard(locales.PkgAvailableTitle(), locales.PkgAvailableFor(pkgmgr.PlatformLabel()), func() {
		for _, avail := range available {
			item := avail
			var installed *inventory.PackageManager
			for i := range detected {
				if detected[i].ID == item.ID {
					installed = &detected[i]
					break
				}
			}
			if installed != nil {
				mgrPath := installed.Path
				pkgManagerNavRow("avail:"+item.ID, pkgManagerIcon(item.ID), item.Name, pkgAvailableDescription(item.ID), func() {
					if item.Recommended {
						chip(style.Palette.Success, pal.SuccessSoft, pal.SuccessText, locales.ColimaRecommended())
					}
					chip(style.Palette.Success, pal.SuccessSoft, pal.SuccessText, locales.DockerInstalled())
				}, func() {
					a.packageManager = mgrPath
					a.NotifyScan()
					a.router.Push(packagesManagerPath(mgrPath))
				})
				continue
			}
			listRowWithTile(pkgManagerIcon(item.ID), item.Name, false, pkgAvailableDescription(item.ID), func() {
				if item.Recommended {
					chip(style.Palette.Success, pal.SuccessSoft, pal.SuccessText, locales.ColimaRecommended())
				}
				ui.Text(locales.DockerNotInstalled()).Style(style.FontSize(10.5), style.TextColor(pal.TextFaint), style.SingleLine(true))
				if item.Installable && a.BuildPlan != nil {
					iconButton("download", locales.PkgSearchInstall()).OnClick(func() {
						a.installPackageManager(item.ID, detected)
					})
				} else if item.WebsiteURL != "" {
					iconButton("external-link", locales.PkgAvailableSite()).OnClick(func() {
						c.OpenURL(item.WebsiteURL)
					})
				}
			})
		}
		var terms []pkgmgr.AvailableManager
		for _, item := range available {
			if item.TermsURL != "" {
				terms = append(terms, item)
			}
		}
		if len(terms) > 0 {
			ui.Row().Style(style.Gap(10), style.Padding(10, 14), style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0)).Children(func() {
				for _, item := range terms {
					ui.Link(locales.PkgAvailableTerms(item.Name), item.TermsURL).Style(style.FontSize(11))
				}
			})
		}
	})
	toolNote(locales.PkgAvailableNote())
}

func (a *App) installPackageManager(id string, detected []inventory.PackageManager) {
	if a.BuildPlan == nil {
		return
	}
	a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
		p, ok := ops.PackageManagerInstallPlan(id, detected, env)
		if !ok {
			return ops.Plan{}, ops.ErrNoFix
		}
		return p, nil
	}, a.proposeOrSay)
}

func (a *App) packagesServicesCard(services []inventory.Database) {
	listCard(locales.DatabaseServices(), strconv.Itoa(len(services)), func() {
		for _, server := range services {
			status, _ := databaseStatus(server.Status)
			listRow(server.Service, false, status, func() {})
		}
		navListRow("pkg-databases-tab", locales.DatabasesTitle(), locales.PkgMaintenanceDatabasesCaption(), locales.DatabasesTitle(), func() {
			a.router.Push("/tools/databases")
		})
	})
}

func (a *App) packagesPathCard(managers []inventory.PackageManager) {
	listCard(locales.PkgManagersDetected(), "PATH", func() {
		if len(managers) == 0 {
			cardNote(locales.PkgAvailableNoneFound())
			return
		}
		for _, m := range managers {
			mgr := m
			listRowWithTile(pkgManagerIcon(mgr.ID), mgr.Name, false, tilde(mgr.Path, a.Home), func() {
				a.pathActions("pkg-path-"+mgr.ID, mgr.Path)
			})
		}
	})
}

func (a *App) packagesLandingAttentionCard(managers []inventory.PackageManager) {
	listCard(locales.AttentionTitle(), "", func() {
		any := false
		for _, m := range managers {
			mgr := m
			if pkgProbeFailed(mgr) {
				any = true
				a.pkgProbeAttentionRow("attn-probe:"+mgr.Path, "attn-retry:"+mgr.Path, mgr)
			}
			if updates := packageUpdateCount(mgr); updates > 0 {
				any = true
				navListRow("attn-upd:"+mgr.Path, mgr.Name+" · "+locales.PkgAttentionUpdates(updates), locales.PkgAttentionUpdatesCaption(), locales.PkgReviewUpdates(), func() {
					a.packageManager = mgr.Path
					a.pkg.view = pkgViewUpdates
					a.NotifyScan()
					a.router.Push(packagesManagerPath(mgr.Path))
				})
			}
			if orphans := pkgmgr.UnusedDependencies(mgr); len(orphans) > 0 {
				any = true
				if plan, ok := ops.PackageAutoremovePlan(mgr, orphans, a.reread(mgr)); ok {
					listRow(mgr.Name+" · "+locales.PkgAttentionUnused(len(orphans)), false, locales.PkgAttentionUnusedCaption(), func() {
						ui.Button(locales.PkgAutoremoveAction()).Key("attn-auto:" + mgr.Path).Style(style.NoShrink(true)).OnClick(func() { a.Propose(plan) })
					})
				} else {
					navListRow("attn-dep:"+mgr.Path, mgr.Name+" · "+locales.PkgAttentionUnused(len(orphans)), locales.PkgAttentionUnusedCaption(), locales.PkgReviewUpdates(), func() {
						a.packageManager = mgr.Path
						a.pkg.view = pkgViewDependencies
						a.pkg.depsFilter = 1
						a.NotifyScan()
						a.router.Push(packagesManagerPath(mgr.Path))
					})
				}
			}
		}
		if !any {
			cardNote(locales.PkgNoAttention())
		}
	})
}

func (a *App) packagesMaintenanceCard(active inventory.PackageManager, hasActive, hasServices bool) {
	listCard(locales.PkgMaintenance(), "", func() {
		if hasActive {
			if p, ok := ops.PackageRefreshPlan(active, a.reread(active)); ok {
				listRow(locales.PkgMaintenanceRefresh(), false, locales.PkgMaintenanceRefreshCaption(), func() {
					iconButton("refresh-cw", locales.PkgRefresh()).OnClick(func() { a.Propose(p) })
				})
			}
		}
		navListRow("maint-cleanup", locales.PkgMaintenanceCleanup(), locales.PkgMaintenanceCleanupCaption(), locales.PkgOpenCleanup(), func() {
			if idx := slices.Index(cleanupGroups, cleanup.Caches); idx >= 0 {
				a.cleanupTab = idx + 1
			} else {
				a.cleanupTab = 0
			}
			a.cleanupFilter = ""
			a.Notify()
			a.router.Push(cleanupPage)
		})
		if hasServices {
			navListRow("maint-db", locales.PkgMaintenanceDatabases(), locales.PkgMaintenanceDatabasesCaption(), locales.DatabasesTitle(), func() {
				a.router.Push("/tools/databases")
			})
		}
	})
}

// packageServices are the database servers that run as the manager's services.
func packageServices(snap *inventory.Snapshot, manager string) []inventory.Database {
	db, ok := snap.Tool("databases")
	if !ok || db.Databases == nil {
		return nil
	}
	var out []inventory.Database
	for _, server := range db.Databases.Servers {
		if server.Source == manager && server.Service != "" {
			out = append(out, server)
		}
	}
	return out
}

func packageTools(snap *inventory.Snapshot, manager string, pkg inventory.SystemPackage) []string {
	var out []string
	if snap == nil || pkg.Path == "" {
		return out
	}
	for _, tool := range snap.Tools {
		for _, in := range tool.Installations {
			if in.Source.Manager == manager && (in.RealPath == pkg.Path || strings.HasPrefix(in.RealPath, pkg.Path+"/") || strings.HasPrefix(in.RealPath, pkg.Path+`\`)) {
				out = append(out, toolTitle(tool.Tool))
				break
			}
		}
	}
	return out
}

func packageUpdatesNote(manager string, online bool) string {
	switch manager {
	case "snap", "choco", "flatpak":
		if online {
			return locales.PkgUpdatesUnknown()
		}
		return locales.PkgNetworkUpdates()
	case "nix":
		return locales.PkgNixUpdates()
	case "scoop":
		return locales.PkgScoopUpdates()
	default:
		return locales.PkgUpdatesUnknown()
	}
}

// atLeast is a count of an incomplete list, "—" when it holds nothing.
func atLeast(n int) string {
	if n == 0 {
		return "—"
	}
	return locales.PkgAtLeast(n)
}

// packageDependents lists, by package name, the installed packages that depend
// on each (user-installed packages first, then alphabetically).
func packageDependents(m inventory.PackageManager) map[string][]string {
	isDep := make(map[string]bool, len(m.Packages))
	for _, pkg := range m.Packages {
		isDep[pkg.Name] = pkg.Dependency
	}
	out := map[string][]string{}
	for _, pkg := range m.Packages {
		for _, d := range pkg.Dependencies {
			if !slices.Contains(out[d], pkg.Name) {
				out[d] = append(out[d], pkg.Name)
			}
		}
	}
	for name, deps := range out {
		slices.SortFunc(deps, func(a, b string) int {
			if isDep[a] != isDep[b] {
				if !isDep[a] {
					return -1
				}
				return 1
			}
			return strings.Compare(a, b)
		})
		out[name] = deps
	}
	return out
}

// packageReason says who asked for pkg: the user, or other packages, naming
// the main dependents with the full list in tooltip when truncated.
func packageReason(m inventory.PackageManager, pkg inventory.SystemPackage, dependents []string) (string, string) {
	switch {
	case !pkg.Dependency:
		return locales.PkgAskedByYou(), ""
	case len(dependents) > 0:
		full := locales.PkgNeededByNames(strings.Join(dependents, ", "))
		const maxShown = 3
		if len(dependents) <= maxShown {
			return full, full
		}
		shown := strings.Join(dependents[:maxShown], ", ")
		return locales.PkgNeededByMore(shown, len(dependents)-maxShown), full
	case pkg.Orphan || m.ID == "brew": // brew lists every dependency, so none is none
		return locales.PkgNotNeeded(), ""
	}
	return locales.PkgDependency(), ""
}

// The package table's orders.
const (
	sortByName = iota
	sortByDependents
	sortBySize
)

// packageSorts are the orders m's packages can take: by dependents where
// the manager tells them, by size once any is known.
func packageSorts(m inventory.PackageManager, sizes *inventory.Sizes) []int {
	out := []int{sortByName}
	if m.ReasonsKnown {
		out = append(out, sortByDependents)
	}
	if slices.ContainsFunc(m.Packages, func(p inventory.SystemPackage) bool { _, ok := sizes.Size(p); return ok }) {
		out = append(out, sortBySize)
	}
	return out
}

func sortLabel(sort int) string {
	switch sort {
	case sortByDependents:
		return locales.PkgByDependents()
	case sortBySize:
		return locales.PkgBySize()
	}
	return locales.PkgByName()
}

// formatUsage writes a size in decimal units, as the file managers of
// macOS and Linux do: "86 MB", "2.4 GB"; one partly read is "≥ 86 MB".
func formatUsage(u inventory.Usage) string {
	var s string
	switch b := u.Bytes; {
	case b >= 1e9:
		s = locales.SizeGb(float64(b) / 1e9)
	case b >= 1e6:
		s = locales.SizeMb(int(b / 1e6))
	default:
		s = locales.SizeKb(int((b + 999) / 1000))
	}
	if u.Partial {
		return "≥ " + s
	}
	return s
}

// packageKey tells a package from the others of its manager.
func packageKey(pkg inventory.SystemPackage) string {
	return pkg.Name + "\x00" + pkg.Kind + "\x00" + pkg.Reference + "\x00" + pkg.Architecture + "\x00" + pkg.Scope
}

// choosable reports that m updates the packages one chooses: Arch's
// pacman updates the whole system only.
func choosable(m inventory.PackageManager) bool {
	return m.ID != "pacman" && ops.PackageManaged(m.ID)
}

// packagePlan is the plan that does action to pkgs of m, as ops.PackagePlan,
// checked by reading m again as the scan found it.
func (a *App) packagePlan(action ops.PackageAction, m inventory.PackageManager, pkgs []inventory.SystemPackage) (ops.Plan, bool) {
	if action == ops.PackageUpgrade && m.ID == "pacman" {
		pkgs = upgradable(m)
	}
	return ops.PackagePlan(action, m, pkgs, a.reread(m))
}

// reread lists m's packages again as the scan found m, for a plan's
// check; nil when the app cannot.
func (a *App) reread(m inventory.PackageManager) ops.Reread {
	r := a.RereadPackages
	if r == nil {
		return nil
	}
	base := m
	if st, ok := a.Snapshot.Tool("packages"); ok {
		for _, found := range st.PackageManagers {
			if found.Path == m.Path {
				base = found
			}
		}
	}
	return func(ctx context.Context) (inventory.PackageManager, error) { return r(ctx, base) }
}

// upgradable are m's packages with an update.
func upgradable(m inventory.PackageManager) []inventory.SystemPackage {
	var out []inventory.SystemPackage
	for _, pkg := range m.Packages {
		if pkg.Available != "" {
			out = append(out, pkg)
		}
	}
	return out
}

// removable reports that Hearth offers to remove pkg: not a package
// another pulled in, which others may need where the manager does not say.
func removable(pkg inventory.SystemPackage) bool {
	return !pkg.Dependency
}

// packageCan reports that pkg of m has an operation for its menu.
func (a *App) packageCan(m inventory.PackageManager, pkg inventory.SystemPackage) bool {
	if _, ok := a.packagePlan(ops.PackageUpgrade, m, []inventory.SystemPackage{pkg}); ok && pkg.Available != "" {
		return true
	}
	_, ok := a.packagePlan(ops.PackageUninstall, m, []inventory.SystemPackage{pkg})
	return ok && removable(pkg)
}

// packageItems adds pkg's operations to its menu: update it, remove it,
// through m.
func (a *App) packageItems(menu *ui.Menu, m inventory.PackageManager, pkg inventory.SystemPackage) {
	one := []inventory.SystemPackage{pkg}
	hasUpgrade := false
	if upgrade, ok := a.packagePlan(ops.PackageUpgrade, m, one); ok && pkg.Available != "" {
		hasUpgrade = true
		label := locales.PkgUpgradeTo(pkg.Available)
		if m.ID == "pacman" {
			label = locales.PkgUpgradeSystem()
		}
		menu.Item(label).Icon(menuIcon("circle-arrow-up")).OnClick(func() {
			a.Propose(upgrade)
		})
	}
	if remove, ok := a.packagePlan(ops.PackageUninstall, m, one); ok && removable(pkg) {
		if hasUpgrade {
			menu.Separator()
		}
		dangerItem(menu.Item(locales.RemoveEllipsis()).Icon(menuIcon("trash-2"))).OnClick(func() {
			a.Propose(remove)
		})
	}
}

// refreshIndexButton proposes refreshing m's local package index when supported.
func (a *App) refreshIndexButton(m inventory.PackageManager) {
	p, ok := ops.PackageRefreshPlan(m, a.reread(m))
	if !ok {
		return
	}
	headerRefreshButton("package-refresh", locales.PkgRefresh(), a.PackageChecks[m.Path], false, func() { a.Propose(p) })
}
