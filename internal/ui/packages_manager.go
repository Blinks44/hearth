package ui

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/style"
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
		a.NotifyScan()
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
	a.NotifyScan()
	bin := m.Path
	a.RunBrewDoctor(bin, func(rep pkgmgr.BrewDoctorReport) {
		a.brewDoctorRunning = false
		r := rep
		a.brewDoctor = &r
		a.NotifyScan()
	})
}

func (a *App) resolvePackageManager(path string) (inventory.PackageManager, bool) {
	m, ok := a.packageManagerByPath(path)
	if !ok && path == "" {
		return a.activePackageManager()
	}
	return m, ok
}

func (a *App) packagesManagerView(path string) {
	s := &a.pkg
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
		ui.DynamicOn(func() bool {
			a.readSnap()
			a.readGeneral()
			_, ok := a.resolvePackageManager(path)
			return ok
		}, func(ok bool) {
			if !ok {
				a.headerWith(locales.PackageManagersTitle(), locales.SectionSystem(), headerExtras{
					rootIcon:    "lucide/package",
					rootLabel:   locales.PackageManagersTitle(),
					rootTooltip: locales.PkgBackToAll(),
					rootClick:   func() { a.router.Push(packagesPage) },
				})
				ui.Column().Style(style.Grow(1), style.Padding(22, 28)).Children(func() {
					toolNote(locales.PkgAvailableNoneFound())
				})
				return
			}
			a.packagesManagerHeader(path)
			ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Gap(14), style.Padding(20, 28, 24, 28)).Children(func() {
				ui.Row().Style(style.Gap(6), style.Wrap(true), style.NoShrink(true)).Children(func() {
					ui.Dynamic(func() {
						a.readSnap()
						a.readGeneral()
						m, has := a.resolvePackageManager(path)
						if !has {
							return
						}
						updates := packageUpdateCount(m)
						orphans := pkgmgr.UnusedDependencies(m)
						for i, v := range packageViews() {
							badge := 0
							switch i {
							case pkgViewUpdates:
								badge = updates
							case pkgViewDependencies:
								badge = len(orphans)
							}
							pkgKindChip(s.view == i, v.icon, v.label, badge, func(view int) func() {
								return func() {
									if s.view != view {
										s.view = view
										s.detailKey = ""
										a.packageChosen = nil
										a.NotifyScan()
									}
								}
							}(i))
						}
					})
				})
				ui.Show(func() bool {
					a.readSnap()
					a.readGeneral()
					m, has := a.resolvePackageManager(path)
					return has && m.ID == "brew" && (a.brewDoctorRunning || a.brewDoctor != nil)
				}, func() {
					ui.Dynamic(func() {
						a.readSnap()
						a.readGeneral()
						if m, has := a.resolvePackageManager(path); has {
							a.brewDoctorCard(m)
						}
					})
				})
				ui.DynamicOn(func() int {
					a.readSnap()
					a.readGeneral()
					return s.view
				}, func(view int) {
					switch view {
					case pkgViewOverview:
						a.canvasScroll("pkg-overview-scroll", func() {
							ui.Column().Style(style.Gap(14)).Children(func() {
								ui.Dynamic(func() {
									a.readSnap()
									a.readGeneral()
									if m, has := a.resolvePackageManager(path); has {
										a.packagesOverviewView(m, pkgmgr.UnusedDependencies(m))
									}
								})
							})
						})
					case pkgViewPackages:
						a.packagesListView(path, false)
					case pkgViewUpdates:
						a.packagesListView(path, true)
					case pkgViewDependencies:
						a.packagesDepsView(path)
					case pkgViewInstall:
						a.packagesInstallView(path)
					}
				})
			})
		})
	})
}

func pkgKindChip(chosen bool, icon, label string, trouble int, onClick func()) {
	fg := style.Palette.Text
	bgAttr := style.Of(
		style.Background(style.Palette.Background),
		style.BorderColor(pal.ControlBorder),
		style.Hover(style.Background(pal.Subtle)),
	)
	if chosen {
		fg = style.Palette.Background
		bgAttr = style.Of(
			style.Background(style.Palette.Text),
			style.BorderColor(style.Palette.Text),
		)
	}
	ui.ButtonBase().Key("kind-"+label).
		Style(
			style.Height(28), style.Padding(0, 11), style.Radius(14),
			style.Align(style.Center), style.Gap(6),
			style.BorderWidth(1),
			bgAttr,
			colorFade,
		).
		Label(label).
		OnClick(onClick).
		Children(func() {
			ui.Icon(Icon(icon)).Style(style.Width(14), style.Height(14), style.TextColor(fg))
			ui.Text(label).Style(style.FontSize(12.5), style.FontWeight(500), style.TextColor(fg))
			if trouble > 0 {
				ui.Text(strconv.Itoa(trouble)).Style(style.FontSize(11), style.TextColor(style.Palette.Danger))
			}
		})
}

func (a *App) packagesManagerHeader(path string) {
	bar := ui.Current().TitleBar()
	s := &a.pkg
	managerOpen := boundSignal(
		func() bool { a.readGeneral(); return s.managerOpen },
		func(v bool) { s.managerOpen = v; a.Notify() },
	)
	isNarrow := narrowReader()
	mInit, _ := a.resolvePackageManager(path)
	ui.Row().Style(
		style.Height(56), style.NoShrink(true), style.Align(style.Center), style.Gap(6),
		style.Padding(func() style.Edges {
			right := float32(28)
			if r := bar.Get().Right; r > 0 {
				right = r + 12
			}
			return style.Pad(0, right, 0, 20)
		}),
	).DragWindow().Children(func() {
		a.historyNav()
		breadcrumbRoot("pkg-root", "lucide/package", locales.PackageManagersTitle(), locales.PkgBackToAll(), func() { a.router.Push(packagesPage) })
		pathSlash()
		anchor := pathButton("pkg-mgr-switch", pkgManagerIcon(mInit.ID), mInit.Name, 0)
		anchor.Style(style.MaxWidth(func() style.Length {
			if isNarrow() {
				return style.Px(160)
			}
			return style.Auto
		}))
		anchor.OnClick(func() {
			managerOpen.Set(!managerOpen.Peek())
		})
		styledPopover(anchor, managerOpen, func() {
			ui.Dynamic(func() {
				a.readSnap()
				a.readGeneral()
				curPath := path
				if m, has := a.resolvePackageManager(path); has {
					curPath = m.Path
				}
				a.packagesManagerPopover(curPath, managerOpen)
			})
		})
		ui.Box().Style(style.Grow(1), style.Height(1))
		ui.Dynamic(func() {
			a.readSnap()
			a.readGeneral()
			m, has := a.resolvePackageManager(path)
			if !has {
				return
			}
			if !isNarrow() && !ops.PackageManaged(m.ID) {
				headerStatusPill("pkg-readonly", pal.TextFaint, pal.Muted, style.Palette.TextMuted, locales.PkgReadOnlyLabel(), "", locales.PkgReadOnlyLabel(), false, false)
			} else if !isNarrow() {
				a.packageFreshness(m)
			}
			a.refreshIndexButton(m)
			if m.ID == "brew" && a.RunBrewDoctor != nil {
				lbl := locales.PkgDoctorButton()
				if a.brewDoctorRunning {
					lbl = locales.PkgDoctorRunning()
				}
				btn := ui.Button("").Key("pkg-brew-doctor").Style(style.Height(controlHeight)).Label(lbl).
					Disabled(a.brewDoctorRunning).OnClick(func() { a.triggerBrewDoctor(m) })
				btn.Children(func() {
					ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
						if a.brewDoctorRunning {
							ui.Spinner().Style(style.Width(13), style.Height(13), style.TextColor(style.Palette.TextMuted))
						} else {
							ui.Icon(Icon("activity")).Style(style.Width(13), style.Height(13), style.TextColor(style.Palette.TextMuted))
						}
						ui.Text(lbl).Style(style.FontSize(12.5), style.FontWeight(500), style.SingleLine(true))
					})
				})
			}
		})
	})
}

func (a *App) brewDoctorCard(m inventory.PackageManager) {
	ui.Column().Key("brew-doctor-card").Style(style.NoShrink(true), style.Radius(12), style.Overflow(style.Clip), style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(pal.Divider)).Children(func() {
		ui.Row().Style(style.Padding(10, 14), style.Gap(8), style.Align(style.Center)).Children(func() {
			switch {
			case a.brewDoctorRunning:
				ui.Spinner().Style(style.Width(14), style.Height(14), style.TextColor(pal.Info))
				ui.Text(locales.PkgDoctorRunning()).Style(style.FontSize(13), style.FontWeight(500), style.Grow(1), style.MinWidth(0))
			case a.brewDoctor != nil && a.brewDoctor.OK && len(a.brewDoctor.Issues) == 0 && a.brewDoctor.Err == "":
				ui.Icon(Icon("circle-check")).Style(style.Width(15), style.Height(15), style.TextColor(style.Palette.Success), style.NoShrink(true))
				ui.Text(locales.PkgDoctorOk()).Style(style.FontSize(13), style.FontWeight(500), style.TextColor(pal.SuccessText), style.Grow(1), style.MinWidth(0))
			case a.brewDoctor != nil && a.brewDoctor.Err != "" && len(a.brewDoctor.Issues) == 0:
				ui.Icon(Icon("triangle-alert")).Style(style.Width(15), style.Height(15), style.TextColor(style.Palette.Warning), style.NoShrink(true))
				clipped(a.brewDoctor.Err).Style(style.FontSize(12.5), style.TextColor(pal.WarningText), style.Grow(1), style.MinWidth(0))
			case a.brewDoctor != nil:
				ui.Icon(Icon("triangle-alert")).Style(style.Width(15), style.Height(15), style.TextColor(style.Palette.Warning), style.NoShrink(true))
				ui.Text(locales.PkgDoctorButton()+" · "+locales.PkgDoctorIssuesCount(len(a.brewDoctor.Issues))).
					Style(style.FontSize(13), style.FontWeight(600), style.Grow(1), style.MinWidth(0))
			}
			if a.brewDoctor != nil && !a.brewDoctorRunning {
				if strings.TrimSpace(a.brewDoctor.Raw) != "" {
					rawLbl := locales.PkgDoctorShowRaw()
					if a.brewDoctorShowRaw {
						rawLbl = locales.PkgDoctorHideRaw()
					}
					ui.Button(rawLbl).Key("brew-doctor-raw-toggle").Style(style.Height(rowControlHeight)).OnClick(func() {
						a.brewDoctorShowRaw = !a.brewDoctorShowRaw
						a.NotifyScan()
					})
				}
				iconButton("x", locales.OpClose()).OnClick(func() {
					a.brewDoctor = nil
					a.brewDoctorShowRaw = false
					a.NotifyScan()
				})
			}
		})
		if a.brewDoctor != nil && !a.brewDoctorRunning {
			for i, iss := range a.brewDoctor.Issues {
				issue := iss
				ui.Row().Key("brew-doc-issue-"+strconv.Itoa(i)).Style(style.Padding(9, 14), style.Gap(10), style.Align(style.Center), style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0)).Children(func() {
					ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
						clipped(issue.Title).Style(style.FontSize(12.5), style.FontWeight(500))
						if issue.Detail != "" {
							ui.Text(issue.Detail).Style(style.FontSize(11.5), style.TextColor(style.Palette.TextMuted))
						}
					})
					switch issue.ActionKind {
					case "link":
						if plan, ok := ops.BrewLinkPlan(m, issue.ActionTarget); ok {
							p := plan
							ui.Button(locales.PkgDoctorFixLink()).Key("brew-doc-fix-"+strconv.Itoa(i)).
								Style(style.Height(rowControlHeight), style.NoShrink(true)).OnClick(func() { a.Propose(p) })
						}
					case "cleanup":
						if plan, ok := ops.BrewCleanupPlan(m); ok {
							p := plan
							ui.Button(locales.PkgDoctorFixCleanup()).Key("brew-doc-fix-"+strconv.Itoa(i)).
								Style(style.Height(rowControlHeight), style.NoShrink(true)).OnClick(func() { a.Propose(p) })
						}
					}
				})
			}
			if a.brewDoctorShowRaw && strings.TrimSpace(a.brewDoctor.Raw) != "" {
				ui.Box().Key("brew-doctor-raw").Style(style.Padding(10, 14), style.Background(pal.Subtle), style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0)).Children(func() {
					a.containScroll("brew-doctor-raw", ui.ScrollView().Key("brew-doctor-raw-scroll")).Style(style.MaxHeight(180)).Children(func() {
						ui.Text(strings.TrimSpace(a.brewDoctor.Raw)).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(style.Palette.TextMuted)).Selectable()
					})
				})
			}
		}
	})
}

func (a *App) packageFreshness(m inventory.PackageManager) {
	dot, text := pal.TextFaint, locales.PkgFreshnessLocal()
	switch {
	case a.PackageChecks[m.Path]:
		dot, text = pal.Info, locales.Checking()
	case m.Stale && !m.FetchedAt.IsZero():
		dot, text = style.Palette.Warning, locales.PkgFreshnessStale(m.FetchedAt.Local().Format("15:04"))
	case pkgProbeFailed(m):
		dot, text = style.Palette.Warning, pkgProbeStatusLabel(m)
	case !m.UpdatesFetched.IsZero():
		dot, text = style.Palette.Success, locales.VersionsAsOf(m.UpdatesFetched)
	case m.UpdatesKnown:
		dot, text = style.Palette.Success, locales.PkgCached()
	}
	ui.Row().Style(style.Gap(6), style.Align(style.Center), style.NoShrink(true)).Children(func() {
		ui.Box().Style(style.Width(6), style.Height(6), style.Radius(3), style.Background(dot))
		ui.Text(text).Style(style.FontSize(11.5), style.TextColor(style.Palette.TextMuted), style.SingleLine(true), style.MaxWidth(240))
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

func (a *App) pkgProbeAttentionRow(rowKey, retryKey string, m inventory.PackageManager) {
	title, hint := pkgProbeCopy(m)
	listRow(title, false, hint, func() {
		if a.RetryPackages != nil || a.OnScan != nil {
			ui.Button(locales.PkgRetry()).Key(retryKey).Style(style.NoShrink(true)).
				Disabled(a.PackageChecks[m.Path] || a.Scanning).OnClick(a.triggerRetryPackages)
		}
	})
}

var (
	pkgProbeBannerBg     = style.LightDark(style.Hex("#FBF6EA"), darkPalette.WarningSoft)
	pkgProbeBannerBorder = style.LightDark(style.Hex("#EBD4A2"), style.Palette.Warning.Alpha(0.35))
	pkgProbeBannerTileBg = style.LightDark(style.Hex("#F5E6C4"), style.Palette.Warning.Alpha(0.18))
)

func (a *App) pkgProbeBanner(m inventory.PackageManager) {
	if !pkgProbeFailed(m) {
		return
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

	ui.Column().Key("pkg-probe-banner:"+m.Path).Style(style.Radius(10), style.Background(pkgProbeBannerBg), style.BorderWidth(1), style.BorderColor(pkgProbeBannerBorder), style.Padding(10, 12), style.Gap(8)).Children(func() {
		ui.Row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
			ui.Box().Style(style.Width(28), style.Height(28), style.Radius(8), style.Background(pkgProbeBannerTileBg), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true)).Children(func() {
				ui.Icon(Icon(iconName)).Style(style.Width(15), style.Height(15), style.TextColor(pal.WarningText))
			})
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
				ui.Text(title).Style(style.FontSize(12.5), style.FontWeight(500), style.TextColor(style.Palette.Text))
				ui.Text(hint).Style(style.FontSize(11.5), style.TextColor(style.Palette.TextMuted))
			})
			if raw != "" {
				btn := ui.ButtonBase().Key("pkg-probe-details:"+m.Path).
					Style(style.Padding(4, 6), style.Radius(6), style.NoShrink(true), style.Hover(style.Background(pkgProbeBannerTileBg))).
					Label(locales.PkgProbeDetails()).
					OnClick(func() {
						if a.pkg.probeDetailsOpen == nil {
							a.pkg.probeDetailsOpen = map[string]bool{}
						}
						a.pkg.probeDetailsOpen[m.Path] = !a.pkg.probeDetailsOpen[m.Path]
						a.NotifyScan()
					})
				btn.Children(func() {
					ui.Text(locales.PkgProbeDetails()).Style(style.FontSize(11.5), style.FontWeight(500), style.TextColor(pal.WarningText), style.SingleLine(true))
				})
			}
			if canRetry {
				retry := ui.Button("").Key("pkg-probe-retry:"+m.Path).Style(style.Height(controlHeight), style.NoShrink(true)).
					Label(locales.PkgRetry()).Disabled(busy).OnClick(a.triggerRetryPackages)
				retry.Children(func() {
					ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
						ui.Icon(Icon("refresh-cw")).Style(style.Width(13), style.Height(13), style.TextColor(style.Palette.Text))
						ui.Text(locales.PkgRetry()).Style(style.FontSize(12), style.FontWeight(500), style.SingleLine(true))
					})
				})
			}
		})
		if detailsOpen && raw != "" {
			ui.Box().Style(style.Radius(6), style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(pal.Line), style.Padding(8, 10)).Children(func() {
				ui.Text(raw).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.MonoText))
			})
		}
	})
}

func (a *App) packagesManagerPopover(currentPath string, open *ui.Signal[bool]) {
	managers := a.packageManagersWithUpdates()
	nameCounts := make(map[string]int, len(managers))
	for _, m := range managers {
		nameCounts[m.Name]++
	}
	ui.Column().Style(style.Width(280), style.Gap(2), style.Padding(6)).Children(func() {
		for _, m := range managers {
			mgr := m
			active := mgr.Path == currentPath
			bgAttr := style.Hover(style.Background(colorMenuHoverBg))
			if active {
				bgAttr = style.Background(pal.ActiveRow)
			}
			row := ui.ButtonBase().Key("pkg-switch-"+mgr.Path).
				Style(
					style.Direction(style.Horizontal), style.Padding(6, 8), style.Radius(7),
					style.Align(style.Center), style.Gap(8),
					bgAttr,
					colorFade,
				).
				Label(mgr.Name).
				OnClick(func() {
					a.pkg.managerOpen = false
					open.Set(false)
					a.Notify()
					if !active {
						a.packageManager = mgr.Path
						a.NotifyScan()
						a.router.Replace(packagesManagerPath(mgr.Path))
					}
				})
			row.Children(func() {
				entityTile(pkgManagerIcon(mgr.ID), 24)
				ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(1)).Children(func() {
					ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
						clipped(mgr.Name).Style(style.FontSize(12.5), style.FontWeight(500))
						if updates := packageUpdateCount(mgr); updates > 0 {
							aiTag(locales.PkgUpdatesChip(updates), pal.WarningSoft, pal.WarningText)
						}
					})
					if caption := packagesManagerPopoverCaption(mgr, nameCounts[mgr.Name] > 1, a.Home); caption != "" {
						clipped(caption).Style(style.FontSize(10.5), style.TextColor(pal.TextFaint))
					}
				})
				if active {
					ui.Icon(Icon("check")).Style(style.Width(13), style.Height(13), style.TextColor(style.Palette.Accent), style.NoShrink(true))
				}
			})
		}
		ui.Text(locales.PkgPickNote()).Style(style.FontSize(10.5), style.TextColor(pal.TextFaint), style.Padding(4, 8, 2, 8))
		ui.Box().Style(style.Height(1), style.Background(pal.Line), style.Margin(4, 2))
		allRow := ui.ButtonBase().Key("pkg-all-managers").
			Style(
				style.Direction(style.Horizontal), style.Padding(6, 8), style.Radius(7),
				style.Align(style.Center), style.Gap(6),
				style.Hover(style.Background(colorMenuHoverBg)),
				colorFade,
			).
			Label(locales.PkgAllManagers()).
			OnClick(func() {
				a.pkg.managerOpen = false
				open.Set(false)
				a.Notify()
				a.router.Push(packagesPage)
			})
		allRow.Children(func() {
			ui.Text(locales.PkgAllManagers()).Style(style.FontSize(12.5), style.FontWeight(500), style.TextColor(style.Palette.TextMuted), style.Grow(1), style.SingleLine(true))
			ui.Icon(Icon("chevron-right")).Style(style.Width(13), style.Height(13), style.TextColor(pal.TextFaint), style.NoShrink(true))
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
