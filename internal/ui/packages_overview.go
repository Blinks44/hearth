package ui

import (
	"cmp"
	"slices"
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/cleanup"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/locales"
)

func (a *App) packagesOverviewView(m inventory.PackageManager, orphans []inventory.SystemPackage) {
	partial := m.Unlisted && !m.UpdatesFetched.IsZero()
	failed := pkgProbeFailed(m)
	installedCount := strconv.Itoa(len(m.Packages))
	if failed && len(m.Packages) == 0 {
		installedCount = "—"
	} else if m.Unlisted {
		installedCount = atLeast(len(m.Packages))
	}
	updates := packageUpdateCount(m)
	updateCount := "—"
	if m.UpdatesKnown {
		updateCount = strconv.Itoa(updates)
	} else if partial {
		updateCount = atLeast(updates)
	}
	updateCaption := locales.PkgCached()
	if a.PackageChecks[m.Path] {
		updateCaption = locales.Checking()
	} else if failed && !m.UpdatesKnown {
		updateCaption = pkgProbeStatusLabel(m)
	} else if !m.UpdatesFetched.IsZero() {
		updateCaption = locales.VersionsAsOf(m.UpdatesFetched)
	}
	disk, hasDisk := packageDiskUsage(m, a.Sizes)
	diskVal, diskCaption := "—", locales.PkgDiskNoSize()
	if hasDisk {
		diskVal, diskCaption = formatUsage(disk), locales.PkgDiskPackagesCaption()
	}
	asked := 0
	for _, pkg := range m.Packages {
		if !pkg.Dependency {
			asked++
		}
	}
	pkgCaption := locales.PkgCountNote()
	if failed && len(m.Packages) == 0 {
		pkgCaption = pkgProbeStatusLabel(m)
	} else if m.ReasonsKnown {
		pkgCaption = locales.PkgAsked() + ": " + strconv.Itoa(asked) + " · " + locales.PkgDependencies() + ": " + strconv.Itoa(len(m.Packages)-asked)
	} else if partial {
		pkgCaption = locales.PkgPartialNote()
	}
	unusedVal := "—"
	unusedCaption := locales.PkgUnusedDepsNone()
	if m.ReasonsKnown || len(orphans) > 0 {
		unusedVal = strconv.Itoa(len(orphans))
		if len(orphans) > 0 {
			unusedCaption = locales.PkgUnusedDepsCount(len(orphans))
		}
	}
	ui.Row().Style(s.Gap(12), s.Align(s.Stretch)).Children(func() {
		overviewStat(locales.PkgViewPackages(), installedCount, func() {
			dockerOverviewCaption(pkgCaption, pal.TextFaint)
		})
		overviewStat(locales.PkgViewUpdates(), updateCount, func() {
			color := pal.TextFaint
			if updates > 0 || (failed && !m.UpdatesKnown) {
				color = pal.WarningText
			}
			dockerOverviewCaption(updateCaption, color)
		})
		overviewStat(locales.PkgUnusedDeps(), unusedVal, func() {
			dockerOverviewCaption(unusedCaption, pal.TextFaint)
		})
		overviewStat(locales.PkgDiskCard(), diskVal, func() {
			dockerOverviewCaption(diskCaption, pal.TextFaint)
		})
	})
	if failed {
		a.pkgProbeBanner(m)
	}
	if m.Unlisted && !partial {
		infoBanner(locales.PkgWingetLocal(), nil)
	} else if !m.UpdatesKnown && !partial && !failed {
		infoBanner(packageUpdatesNote(m.ID, a.VersionLists), nil)
	}
	columns(14, func() {
		a.packagesOverviewAttention(m, updates, orphans)
		a.packagesOverviewDisk(m, disk, hasDisk)
	}, func() {
		a.packagesStatusCard(m, updates)
		if len(m.Settings) > 0 {
			listCard(locales.PkgSettings(), m.Name, func() {
				for _, setting := range m.Settings {
					cardNote(setting)
				}
			})
		}
		if m.ID == "brew" {
			listCard("Taps", "brew tap", func() {
				for _, tap := range m.Taps {
					tapName := tap
					navListRow("tap:"+tapName, tapName, "", locales.PkgTapFilterPrefix(tapName), func() {
						a.packageTapFilter = tapName
						a.packageTab = 0
						a.pkg.view = pkgViewPackages
						a.pkg.detailKey = ""
						a.NotifyScan()
					})
				}
				if len(m.Taps) == 0 {
					cardNote(locales.PkgNoTaps())
				}
			})
		}
		if services := packageServices(a.Snapshot, m.ID); len(services) > 0 {
			listCard(locales.DatabaseServices(), strconv.Itoa(len(services)), func() {
				for _, server := range services {
					status, _ := databaseStatus(server.Status)
					listRow(server.Service, false, status, func() {})
				}
				navListRow("pkg-ov-databases", locales.DatabasesTitle(), locales.PkgMaintenanceDatabasesCaption(), locales.DatabasesTitle(), func() {
					a.router.Push("/tools/databases")
				})
			})
		}
	})
}

func (a *App) packagesOverviewAttention(m inventory.PackageManager, updates int, orphans []inventory.SystemPackage) {
	listCard(locales.AttentionTitle(), "", func() {
		any := false
		if pkgProbeFailed(m) {
			any = true
			a.pkgProbeAttentionRow("ov-attn-probe", "ov-attn-retry", m)
		}
		if updates > 0 {
			any = true
			if p, ok := a.packagePlan(ops.PackageUpgrade, m, upgradable(m)); m.ID == "pacman" && ok {
				listRow(locales.PkgAttentionUpdates(updates), false, locales.PkgAttentionUpdatesCaption(), func() {
					ui.Button(locales.PkgUpgradeSystem()).Key("ov-pacman-upgrade").Style(s.NoShrink(true)).OnClick(func() { a.Propose(p) })
				})
			} else {
				navListRow("ov-attn-updates", locales.PkgAttentionUpdates(updates), locales.PkgAttentionUpdatesCaption(), locales.PkgReviewUpdates(), func() {
					a.pkg.view = pkgViewUpdates
					a.pkg.detailKey = ""
					a.NotifyScan()
				})
			}
			if updates > 1 && choosable(m) {
				ui.Box().Style(s.Padding(10, 14), s.BorderColor(pal.Line), s.BorderWidth(1, 0, 0, 0)).Children(func() {
					toolNote(locales.PkgUpgradeAllWarning(updates))
				})
			}
		}
		if len(orphans) > 0 {
			any = true
			if plan, ok := ops.PackageAutoremovePlan(m, orphans, a.reread(m)); ok {
				listRow(locales.PkgAttentionUnused(len(orphans)), false, locales.PkgAttentionUnusedCaption(), func() {
					ui.Button(locales.PkgAutoremoveAction()).Key("ov-autoremove").Style(s.NoShrink(true)).OnClick(func() { a.Propose(plan) })
				})
			} else {
				navListRow("ov-attn-unused", locales.PkgAttentionUnused(len(orphans)), locales.PkgAttentionUnusedCaption(), locales.PkgReviewUpdates(), func() {
					a.pkg.view = pkgViewDependencies
					a.pkg.depsFilter = 1
					a.pkg.detailKey = ""
					a.NotifyScan()
				})
			}
		}
		if !any {
			cardNote(locales.PkgNoAttention())
		}
	})
}

func (a *App) packagesOverviewDisk(m inventory.PackageManager, total inventory.Usage, hasDisk bool) {
	aside := ""
	if hasDisk {
		aside = formatUsage(total)
	}
	listCard(locales.PkgDiskCard(), aside, func() {
		if !hasDisk || total.Bytes <= 0 {
			cardNote(locales.PkgDiskNoSize())
		} else {
			type sizedPkg struct {
				pkg   inventory.SystemPackage
				usage inventory.Usage
			}
			var sized []sizedPkg
			for _, pkg := range m.Packages {
				if u, ok := a.Sizes.Size(pkg); ok && u.Bytes > 0 {
					sized = append(sized, sizedPkg{pkg: pkg, usage: u})
				}
			}
			slices.SortFunc(sized, func(x, y sizedPkg) int {
				return cmp.Compare(y.usage.Bytes, x.usage.Bytes)
			})
			limit := min(len(sized), 5)
			for _, item := range sized[:limit] {
				pkg := item.pkg
				ui.Column().Key("ov-disk-"+packageKey(pkg)).Style(s.Gap(5), s.Padding(8, 14), s.BorderColor(pal.Line), s.BorderWidth(1, 0, 0, 0)).Children(func() {
					ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
						clipped(pkg.Name).Style(s.Font(FontMono), s.FontSize(12), s.Grow(1), s.MinWidth(0))
						ui.Text(formatUsage(item.usage)).Style(s.Font(FontMono), s.FontSize(11.5), s.TextColor(pal.TextFaint), s.SingleLine(true))
					})
					requestBar(float64(item.usage.Bytes)/float64(total.Bytes), pal.InfoText)
				})
			}
		}
		navListRow("pkg-ov-cleanup", locales.PkgOpenCleanup(), locales.PkgMaintenanceCleanupCaption(), locales.PkgOpenCleanup(), func() {
			if idx := slices.Index(cleanupGroups, cleanup.Caches); idx >= 0 {
				a.cleanupTab = idx + 1
			} else {
				a.cleanupTab = 0
			}
			a.cleanupFilter = ""
			a.Notify()
			a.router.Push(cleanupPage)
		})
	})
}

func (a *App) packagesStatusCard(m inventory.PackageManager, _ int) {
	statusAside := ""
	if !ops.PackageManaged(m.ID) {
		statusAside = locales.PkgReadOnlyLabel()
	}
	listCard(locales.PkgStatus(), statusAside, func() {
		ver := cmp.Or(m.Version, locales.UnknownVersion())
		listRow(m.Name+" · "+ver, false, tilde(m.Path, a.Home), func() {
			a.pathActions("pkg-mgr-path", m.Path)
		})
		if m.Prefix != "" && m.Prefix != m.Path {
			listRow(locales.PkgDetailPath(), false, tilde(m.Prefix, a.Home), func() {
				a.pathActions("pkg-mgr-prefix", m.Prefix)
			})
		}
		if !ops.PackageManaged(m.ID) {
			cardNote(locales.PkgReadOnly())
		}
		cardNote(locales.PkgCachedNote())
		if !m.UpdatesFetched.IsZero() {
			cardNote(locales.VersionsAsOf(m.UpdatesFetched))
		}
	})
}
