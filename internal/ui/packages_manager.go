package ui

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/pkgmgr"
	"github.com/Blinks44/hearth/locales"
)

// The views inside a package manager, in their kind-chips order.
const (
	pkgViewOverview = iota
	pkgViewPackages
	pkgViewUpdates
	pkgViewDependencies
	pkgViewInstall
)

type packageView struct{ label, icon string }

func packageViews() []packageView {
	return []packageView{
		{locales.PkgViewOverview(), "layout-dashboard"},
		{locales.PkgViewPackages(), "package"},
		{locales.PkgViewUpdates(), "circle-arrow-up"},
		{locales.PkgViewDependencies(), "git-branch"},
		{locales.PkgViewInstall(), "download"},
	}
}

type packageManagerState struct {
	view            int
	managerOpen     bool
	detailKey       string
	detailTab       int
	depsFilter      int // 0 = all dependencies, 1 = unused
	updatesFilter   string
	depsFilterQuery string
	activePath      string

	// Stage 2 explicit catalog search state.
	searchQuery     string
	searchKind      int // 0 = all, 1 = formula, 2 = cask (Homebrew)
	searchLastQuery string
	searchLastKind  string
	searchLastPath  string
	searchLoading   bool
	searchErr       string
	searchResults   []pkgmgr.SearchResult
	searchSeq       int
	searchStop      func()

	// On-demand detail inspection state for the Install tab.
	searchDetailKey string
	searchInfoCache map[string]pkgmgr.PackageInfo
	searchInfoLoad  string
	searchInfoErr   string
	searchInfoSeq   int
	searchInfoStop  func()

	iconPending      map[string]bool
	iconStop         func()
	tableCache       pkgTableMemo
	probeDetailsOpen map[string]bool
}

func (a *App) cancelPackageInfo() {
	if a.pkg.searchInfoStop != nil {
		a.pkg.searchInfoStop()
		a.pkg.searchInfoStop = nil
	}
	a.pkg.searchInfoLoad = ""
	a.pkg.searchInfoSeq++
}

func (a *App) cancelPackageSearch() {
	if a.pkg.searchStop != nil {
		a.pkg.searchStop()
		a.pkg.searchStop = nil
	}
	a.pkg.searchLoading = false
	a.pkg.searchSeq++
	a.cancelPackageInfo()
	a.pkg.searchDetailKey = ""
	a.pkg.searchInfoErr = ""
}

func (a *App) cancelPackageIcons() {
	if a.pkg.iconStop != nil {
		a.pkg.iconStop()
		a.pkg.iconStop = nil
	}
	clear(a.pkg.iconPending)
}

// syncPackages cancels any in-flight catalog search when leaving the manager
// view or switching to a different manager, and triggers guarded background
// loading of native app icons for the active manager.
func (a *App) syncPackages() {
	if a.WindowHidden {
		a.cancelPackageIcons()
		return
	}
	if a.router.Path() != packagesManagerPage {
		if a.pkg.searchStop != nil {
			a.cancelPackageSearch()
		} else if a.pkg.searchInfoStop != nil {
			a.cancelPackageInfo()
		}
		a.cancelPackageIcons()
		a.pkg.managerOpen = false
		return
	}
	cur := a.router.Query("path")
	if cur != a.pkg.activePath {
		a.cancelPackageSearch()
		a.cancelPackageIcons()
		a.pkg.activePath = cur
		a.pkg.detailKey = ""
		a.pkg.detailTab = 0
		a.pkg.updatesFilter = ""
		a.pkg.depsFilterQuery = ""
		a.pkg.searchQuery = ""
		a.pkg.searchKind = 0
		a.pkg.searchErr = ""
		a.pkg.searchResults = nil
		a.pkg.searchLastQuery = ""
		a.pkg.searchLastKind = ""
		a.pkg.searchLastPath = ""
		a.pkg.searchDetailKey = ""
		a.pkg.searchInfoErr = ""
		a.pkg.searchInfoCache = nil
		a.packageFilter = ""
		a.packageTapFilter = ""
		a.packageChosen = nil
		if cur != "" {
			a.packageManager = cur
		}
	}
	if a.LoadPackageIcons == nil {
		return
	}
	m, ok := a.packageManagerByPath(cur)
	if !ok && cur == "" {
		m, ok = a.activePackageManager()
	}
	if !ok {
		return
	}
	var reqs []PackageIconRequest
	for _, pkg := range m.Packages {
		key := pkgmgr.PackageIconKey(m, pkg)
		if key == "" {
			continue
		}
		if _, cached := a.pkgIcons[key]; cached {
			continue
		}
		if a.pkg.iconPending[key] {
			continue
		}
		if a.pkg.iconPending == nil {
			a.pkg.iconPending = map[string]bool{}
		}
		a.pkg.iconPending[key] = true
		reqs = append(reqs, PackageIconRequest{Key: key, Manager: m, Pkg: pkg})
	}
	if len(reqs) == 0 {
		return
	}
	prevStop := a.pkg.iconStop
	stop := a.LoadPackageIcons(reqs, func(batch map[string]ui.ImageSource) {
		if a.pkgIcons == nil {
			a.pkgIcons = map[string]ui.ImageSource{}
		}
		for k, src := range batch {
			a.pkgIcons[k] = src
			delete(a.pkg.iconPending, k)
		}
	})
	if stop != nil {
		if prevStop != nil {
			a.pkg.iconStop = func() {
				prevStop()
				stop()
			}
		} else {
			a.pkg.iconStop = stop
		}
	}
}

func (a *App) triggerBrewDoctor(m inventory.PackageManager) {
	if m.ID != "brew" || a.RunBrewDoctor == nil || a.brewDoctorRunning {
		return
	}
	a.brewDoctorRunning = true
	a.brewDoctorShowRaw = false
	bin := m.Path
	a.RunBrewDoctor(bin, func(rep pkgmgr.BrewDoctorReport) {
		a.brewDoctorRunning = false
		r := rep
		a.brewDoctor = &r
	})
}

func (a *App) packagesManagerView(c *ui.Context, path string) {
	s := &a.pkg
	ui.Column(c).Fill().Children(func() {
		m, ok := a.packageManagerByPath(path)
		if !ok {
			if fallback, has := a.activePackageManager(); has && path == "" {
				m, ok = fallback, true
			}
		}
		if !ok {
			a.headerWith(c, locales.PackageManagersTitle(), locales.SectionSystem(), headerExtras{
				rootIcon:    "lucide/package",
				rootLabel:   locales.PackageManagersTitle(),
				rootTooltip: locales.PkgBackToAll(),
				rootClick:   func() { a.router.Push(packagesPage) },
			})
			ui.Column(c).Grow(1).Padding(22, 28).Children(func() {
				toolNote(c, locales.PkgAvailableNoneFound())
			})
			return
		}
		a.packagesManagerHeader(c, m)
		updates := packageUpdateCount(m)
		orphans := pkgmgr.UnusedDependencies(m)
		ui.Column(c).Grow(1).MinHeight(0).Gap(14).Padding(20, 28, 24, 28).Children(func() {
			ui.Row(c).Gap(6).Wrap().Shrink(0).Children(func() {
				for i, v := range packageViews() {
					badge := 0
					switch i {
					case pkgViewUpdates:
						badge = updates
					case pkgViewDependencies:
						badge = len(orphans)
					}
					kindChip(c, &s.view, i, v.icon, v.label, badge, func() {
						s.detailKey = ""
						a.packageChosen = nil
					})
				}
			})
			if m.ID == "brew" && (a.brewDoctorRunning || a.brewDoctor != nil) {
				a.brewDoctorCard(c, m)
			}
			switch s.view {
			case pkgViewOverview:
				a.canvasScroll(c, "pkg-overview-scroll", func() {
					ui.Column(c).Gap(14).Children(func() {
						a.packagesOverviewView(c, m, orphans)
					})
				})
			case pkgViewPackages:
				a.packagesListView(c, m, false)
			case pkgViewUpdates:
				a.packagesListView(c, m, true)
			case pkgViewDependencies:
				a.packagesDepsView(c, m, orphans)
			case pkgViewInstall:
				a.packagesInstallView(c, m)
			}
		})
	})
}

func (a *App) packagesManagerHeader(c *ui.Context, m inventory.PackageManager) {
	s := &a.pkg
	t := c.Theme()
	pal := Colors(t)
	right := float32(28)
	if bar := c.TitleBar(); bar.Right > 0 {
		right = bar.Right + 12
	}
	isNarrow := narrow(c)
	crumbWidth := float32(0)
	if isNarrow {
		crumbWidth = 160
	}
	ui.Row(c).Height(56).Shrink(0).AlignItems(ui.Center).Gap(6).Padding(0, right, 0, 20).
		DragWindow().Children(func() {
		a.historyNav(c)
		breadcrumbRoot(c, "pkg-root", "lucide/package", locales.PackageManagersTitle(), locales.PkgBackToAll(), func() { a.router.Push(packagesPage) })
		pathSlash(c)
		anchor := pathButton(c, "pkg-mgr-switch", pkgManagerIcon(m.ID), m.Name, crumbWidth)
		if anchor.Clicked() {
			s.managerOpen = !s.managerOpen
		}
		styledPopover(c, anchor, &s.managerOpen, func() { a.packagesManagerPopover(c, m.Path) })
		ui.Box(c).Grow(1).Height(1)
		if !isNarrow && !ops.PackageManaged(m.ID) {
			headerStatusPill(c, "pkg-readonly", pal.TextFaint, pal.Muted, t.TextMuted, locales.PkgReadOnlyLabel(), "", locales.PkgReadOnlyLabel(), false, false)
		} else if !isNarrow {
			a.packageFreshness(c, m)
		}
		a.refreshIndexButton(c, m)
		if m.ID == "brew" && a.RunBrewDoctor != nil {
			lbl := locales.PkgDoctorButton()
			if a.brewDoctorRunning {
				lbl = locales.PkgDoctorRunning()
			}
			btn := ui.Button(c.Key("pkg-brew-doctor"), "").Height(controlHeight).Label(lbl).
				Disabled(a.brewDoctorRunning).OnClick(func() { a.triggerBrewDoctor(m) })
			btn.Children(func() {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					if a.brewDoctorRunning {
						ui.Spinner(c).Size(13, 13).TextColor(t.TextMuted)
					} else {
						ui.Icon(c, Icon("activity")).Size(13, 13).TextColor(t.TextMuted)
					}
					ui.Text(c, lbl).FontSize(12.5).FontWeight(500).SingleLine()
				})
			})
		}
	})
}

func (a *App) brewDoctorCard(c *ui.Context, m inventory.PackageManager) {
	t := c.Theme()
	pal := Colors(t)
	ui.Column(c.Key("brew-doctor-card")).Shrink(0).Radius(12).Clip().Background(t.Background).
		BorderWidth(1).BorderColor(pal.Divider).Children(func() {
		ui.Row(c).Padding(10, 14).Gap(8).AlignItems(ui.Center).Children(func() {
			switch {
			case a.brewDoctorRunning:
				ui.Spinner(c).Size(14, 14).TextColor(pal.Info)
				ui.Text(c, locales.PkgDoctorRunning()).FontSize(13).FontWeight(500).Grow(1).MinWidth(0)
			case a.brewDoctor != nil && a.brewDoctor.OK && len(a.brewDoctor.Issues) == 0 && a.brewDoctor.Err == "":
				ui.Icon(c, Icon("circle-check")).Size(15, 15).TextColor(t.Success).Shrink(0)
				ui.Text(c, locales.PkgDoctorOk()).FontSize(13).FontWeight(500).TextColor(pal.SuccessText).Grow(1).MinWidth(0)
			case a.brewDoctor != nil && a.brewDoctor.Err != "" && len(a.brewDoctor.Issues) == 0:
				ui.Icon(c, Icon("triangle-alert")).Size(15, 15).TextColor(t.Warning).Shrink(0)
				clipped(c, a.brewDoctor.Err).FontSize(12.5).TextColor(pal.WarningText).Grow(1).MinWidth(0)
			case a.brewDoctor != nil:
				ui.Icon(c, Icon("triangle-alert")).Size(15, 15).TextColor(t.Warning).Shrink(0)
				ui.Text(c, locales.PkgDoctorButton()+" · "+locales.PkgDoctorIssuesCount(len(a.brewDoctor.Issues))).
					FontSize(13).FontWeight(600).Grow(1).MinWidth(0)
			}
			if a.brewDoctor != nil && !a.brewDoctorRunning {
				if strings.TrimSpace(a.brewDoctor.Raw) != "" {
					rawLbl := locales.PkgDoctorShowRaw()
					if a.brewDoctorShowRaw {
						rawLbl = locales.PkgDoctorHideRaw()
					}
					ui.Button(c.Key("brew-doctor-raw-toggle"), rawLbl).Height(rowControlHeight).OnClick(func() {
						a.brewDoctorShowRaw = !a.brewDoctorShowRaw
					})
				}
				iconButton(c.Key("brew-doctor-close"), "x", locales.OpClose()).OnClick(func() {
					a.brewDoctor = nil
					a.brewDoctorShowRaw = false
				})
			}
		})
		if a.brewDoctor != nil && !a.brewDoctorRunning {
			for i, iss := range a.brewDoctor.Issues {
				issue := iss
				ui.Row(c.Key("brew-doc-issue-"+strconv.Itoa(i))).Padding(9, 14).Gap(10).AlignItems(ui.Center).
					BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).Children(func() {
					ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
						clipped(c, issue.Title).FontSize(12.5).FontWeight(500)
						if issue.Detail != "" {
							ui.Text(c, issue.Detail).FontSize(11.5).TextColor(t.TextMuted)
						}
					})
					switch issue.ActionKind {
					case "link":
						if plan, ok := ops.BrewLinkPlan(m, issue.ActionTarget); ok {
							p := plan
							ui.Button(c.Key("brew-doc-fix-"+strconv.Itoa(i)), locales.PkgDoctorFixLink()).
								Height(rowControlHeight).Shrink(0).OnClick(func() { a.Propose(p) })
						}
					case "cleanup":
						if plan, ok := ops.BrewCleanupPlan(m); ok {
							p := plan
							ui.Button(c.Key("brew-doc-fix-"+strconv.Itoa(i)), locales.PkgDoctorFixCleanup()).
								Height(rowControlHeight).Shrink(0).OnClick(func() { a.Propose(p) })
						}
					}
				})
			}
			if a.brewDoctorShowRaw && strings.TrimSpace(a.brewDoctor.Raw) != "" {
				ui.Box(c.Key("brew-doctor-raw")).Padding(10, 14).Background(pal.Subtle).
					BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).Children(func() {
					a.containScroll("brew-doctor-raw", ui.Scroll(c.Key("brew-doctor-raw-scroll"))).MaxHeight(180).Children(func() {
						ui.Text(c, strings.TrimSpace(a.brewDoctor.Raw)).Font(FontMono).FontSize(11).TextColor(t.TextMuted).Wrap().Selectable()
					})
				})
			}
		}
	})
}

func (a *App) packageFreshness(c *ui.Context, m inventory.PackageManager) {
	t := c.Theme()
	dot, text := Colors(t).TextFaint, locales.PkgFreshnessLocal()
	switch {
	case a.PackageChecks[m.Path]:
		dot, text = Colors(t).Info, locales.Checking()
	case m.Stale && !m.FetchedAt.IsZero():
		dot, text = t.Warning, locales.PkgFreshnessStale(m.FetchedAt.Local().Format("15:04"))
	case pkgProbeFailed(m):
		dot, text = t.Warning, pkgProbeStatusLabel(m)
	case !m.UpdatesFetched.IsZero():
		dot, text = t.Success, locales.VersionsAsOf(m.UpdatesFetched)
	case m.UpdatesKnown:
		dot, text = t.Success, locales.PkgCached()
	}
	ui.Row(c).Gap(6).AlignItems(ui.Center).Shrink(0).Children(func() {
		ui.Box(c).Size(6, 6).Radius(3).Background(dot)
		ui.Text(c, text).FontSize(11.5).TextColor(t.TextMuted).SingleLine().MaxWidth(240)
	})
}

func pkgProbeFailed(m inventory.PackageManager) bool {
	return m.Stale || m.UpdateError != "" || len(m.Warnings) > 0
}

func pkgTimedOut(m inventory.PackageManager) bool {
	isTimeout := func(s string) bool {
		low := strings.ToLower(s)
		return strings.Contains(low, "deadline exceeded") || strings.Contains(low, "timed out") || strings.Contains(low, "timeout")
	}
	return isTimeout(m.UpdateError) || slices.ContainsFunc(m.Warnings, isTimeout)
}

func pkgProbeStatusLabel(m inventory.PackageManager) string {
	if pkgTimedOut(m) {
		return locales.PkgFreshnessTimeout()
	}
	return locales.PkgFreshnessError()
}

func pkgProbeCopy(m inventory.PackageManager) (title, hint string) {
	timedOut := pkgTimedOut(m)
	title = locales.PkgProbeErrorTitle(m.Name)
	hint = locales.PkgProbeErrorHint()
	if timedOut {
		title = locales.PkgTimeoutTitle(m.Name)
		hint = locales.PkgTimeoutEmptyHint()
	}
	if m.Stale && len(m.Packages) > 0 && !m.FetchedAt.IsZero() {
		ts := m.FetchedAt.Local().Format("15:04")
		if timedOut {
			hint = locales.PkgTimeoutStaleHint(ts, len(m.Packages))
		} else {
			hint = locales.PkgProbeErrorStaleHint(ts, len(m.Packages))
		}
	}
	return title, hint
}

func pkgProbeRawDetails(m inventory.PackageManager) string {
	var parts []string
	if m.UpdateError != "" {
		parts = append(parts, m.UpdateError)
	}
	for _, w := range m.Warnings {
		if w != "" {
			parts = append(parts, w)
		}
	}
	return strings.Join(parts, "\n")
}

func (a *App) triggerRetryPackages() {
	if a.RetryPackages != nil {
		a.RetryPackages()
		return
	}
	if a.OnScan != nil {
		a.Scan()
	}
}

func (a *App) pkgProbeAttentionRow(c *ui.Context, rowKey, retryKey string, m inventory.PackageManager) {
	title, hint := pkgProbeCopy(m)
	listRow(c.Key(rowKey), title, false, hint, func() {
		if a.RetryPackages != nil || a.OnScan != nil {
			ui.Button(c.Key(retryKey), locales.PkgRetry()).Shrink(0).
				Disabled(a.PackageChecks[m.Path] || a.Scanning).OnClick(a.triggerRetryPackages)
		}
	})
}

func (a *App) pkgProbeBanner(c *ui.Context, m inventory.PackageManager) {
	if !pkgProbeFailed(m) {
		return
	}
	t := c.Theme()
	pal := Colors(t)
	bg := ui.Hex("#FBF6EA")
	border := ui.Hex("#EBD4A2")
	tileBg := ui.Hex("#F5E6C4")
	if t.Dark {
		bg = pal.WarningSoft
		border = t.Warning.Alpha(0.35)
		tileBg = t.Warning.Alpha(0.18)
	}
	iconName := "triangle-alert"
	if pkgTimedOut(m) {
		iconName = "clock-3"
	}
	title, hint := pkgProbeCopy(m)
	raw := pkgProbeRawDetails(m)
	detailsOpen := a.pkg.probeDetailsOpen[m.Path]
	busy := a.PackageChecks[m.Path] || a.Scanning
	canRetry := a.RetryPackages != nil || a.OnScan != nil

	ui.Column(c.Key("pkg-probe-banner:"+m.Path)).Radius(10).Background(bg).BorderWidth(1).BorderColor(border).
		Padding(10, 12).Gap(8).Children(func() {
		ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Box(c).Size(28, 28).Radius(8).Background(tileBg).Center().Shrink(0).Children(func() {
				ui.Icon(c, Icon(iconName)).Size(15, 15).TextColor(pal.WarningText)
			})
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Text(c, title).FontSize(12.5).FontWeight(500).TextColor(t.Text)
				ui.Text(c, hint).FontSize(11.5).TextColor(t.TextMuted)
			})
			if raw != "" {
				btn := ui.ButtonBase(c.Key("pkg-probe-details:"+m.Path)).Padding(4, 6).Radius(6).Shrink(0).Label(locales.PkgProbeDetails()).OnClick(func() {
					if a.pkg.probeDetailsOpen == nil {
						a.pkg.probeDetailsOpen = map[string]bool{}
					}
					a.pkg.probeDetailsOpen[m.Path] = !a.pkg.probeDetailsOpen[m.Path]
				})
				if btn.Hovered() {
					btn.Background(tileBg)
				}
				btn.Children(func() {
					ui.Text(c, locales.PkgProbeDetails()).FontSize(11.5).FontWeight(500).TextColor(pal.WarningText).SingleLine()
				})
			}
			if canRetry {
				retry := ui.Button(c.Key("pkg-probe-retry:"+m.Path), "").Height(controlHeight).Shrink(0).
					Label(locales.PkgRetry()).Disabled(busy).OnClick(a.triggerRetryPackages)
				retry.Children(func() {
					ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
						ui.Icon(c, Icon("refresh-cw")).Size(13, 13).TextColor(t.Text)
						ui.Text(c, locales.PkgRetry()).FontSize(12).FontWeight(500).SingleLine()
					})
				})
			}
		})
		if detailsOpen && raw != "" {
			ui.Box(c).Radius(6).Background(t.Background).BorderWidth(1).BorderColor(pal.Line).Padding(8, 10).Children(func() {
				ui.Text(c, raw).Font(FontMono).FontSize(11).TextColor(pal.MonoText)
			})
		}
	})
}

func (a *App) packagesManagerPopover(c *ui.Context, currentPath string) {
	t := c.Theme()
	pal := Colors(t)
	managers := a.packageManagersWithUpdates()
	nameCounts := make(map[string]int, len(managers))
	for _, m := range managers {
		nameCounts[m.Name]++
	}
	ui.Column(c).Width(280).Gap(2).Padding(6).Children(func() {
		for _, m := range managers {
			mgr := m
			active := mgr.Path == currentPath
			row := ui.ButtonBase(c.Key("pkg-switch-"+mgr.Path)).Row().Padding(6, 8).Radius(7).AlignItems(ui.Center).Gap(8).Label(mgr.Name)
			if active {
				row.Background(pal.ActiveRow)
			} else if row.Hovered() {
				row.Background(menuHoverBg(t))
			}
			row.OnClick(func() {
				a.pkg.managerOpen = false
				if !active {
					a.packageManager = mgr.Path
					a.router.Replace(packagesManagerPath(mgr.Path))
				}
			}).Children(func() {
				entityTile(c, pkgManagerIcon(mgr.ID), 24)
				ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
					ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
						clipped(c, mgr.Name).FontSize(12.5).FontWeight(500)
						if updates := packageUpdateCount(mgr); updates > 0 {
							aiTag(c, locales.PkgUpdatesChip(updates), pal.WarningSoft, pal.WarningText)
						}
					})
					if caption := packagesManagerPopoverCaption(mgr, nameCounts[mgr.Name] > 1, a.Home); caption != "" {
						clipped(c, caption).FontSize(10.5).TextColor(pal.TextFaint)
					}
				})
				if active {
					ui.Icon(c, Icon("check")).Size(13, 13).TextColor(t.Accent).Shrink(0)
				}
			})
		}
		ui.Text(c, locales.PkgPickNote()).FontSize(10.5).TextColor(pal.TextFaint).Wrap().Padding(4, 8, 2, 8)
		ui.Box(c).Height(1).Background(pal.Line).Margin(4, 2)
		allRow := ui.ButtonBase(c.Key("pkg-all-managers")).Row().Padding(6, 8).Radius(7).
			AlignItems(ui.Center).Gap(6).Label(locales.PkgAllManagers())
		if allRow.Hovered() {
			allRow.Background(menuHoverBg(t))
		}
		allRow.OnClick(func() {
			a.pkg.managerOpen = false
			a.router.Push(packagesPage)
		}).Children(func() {
			ui.Text(c, locales.PkgAllManagers()).FontSize(12.5).FontWeight(500).TextColor(t.TextMuted).Grow(1).SingleLine()
			ui.Icon(c, Icon("chevron-right")).Size(13, 13).TextColor(pal.TextFaint).Shrink(0)
		})
	})
}

// packagesManagerPopoverCaption is the short secondary line in the package
// manager header switcher: its install prefix/path when multiple installations
// share the same name, otherwise its version (falling back to the path).
func packagesManagerPopoverCaption(mgr inventory.PackageManager, duplicateName bool, home string) string {
	loc := tilde(cmp.Or(mgr.Prefix, mgr.Path), home)
	if duplicateName && loc != "" {
		return loc
	}
	if mgr.Version != "" {
		return mgr.Version
	}
	return loc
}
