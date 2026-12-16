package ui

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/pkgmgr"
	"github.com/Blinks44/hearth/locales"
)

// packagesListView renders the Packages (updatesOnly=false) or Updates
// (updatesOnly=true) view inside a package manager, with split-view details
// and a floating dark bulk-action bar.
func (a *App) packagesListView(path string, updatesOnly bool) {
	tabSig := boundSignal(
		func() int { a.readSnap(); a.readGeneral(); return a.packageTab },
		func(v int) { a.packageTab = v; a.Notify() },
	)
	filterSig := boundSignal(
		func() string {
			a.readSnap()
			a.readGeneral()
			if updatesOnly {
				return a.pkg.updatesFilter
			}
			return a.packageFilter
		},
		func(v string) {
			if updatesOnly {
				a.pkg.updatesFilter = v
			} else {
				a.packageFilter = v
			}
			a.Notify()
		},
	)
	filterKey := "package-filter"
	if updatesOnly {
		filterKey = "package-updates-filter"
	}

	if !updatesOnly {
		ui.Watch(func() [2]int {
			a.readSnap()
			a.readGeneral()
			m, has := a.resolvePackageManager(path)
			if !has {
				return [2]int{0, 0}
			}
			n := 1
			if m.ReasonsKnown {
				n++
			}
			if m.ID == "brew" {
				for _, pkg := range m.Packages {
					if pkg.Kind == "formula" || pkg.Kind == "cask" {
						n += 2
						break
					}
				}
			}
			return [2]int{n, a.packageTab}
		}, func(v, _ [2]int) {
			if v[0] > 0 && (v[1] < 0 || v[1] >= v[0]) {
				a.packageTab = 0
				tabSig.Set(0)
			}
		})
	}

	toolbar := ui.Row().Style(s.Gap(10), s.Align(s.Center), s.Wrap(true), s.NoShrink(true))
	toolbar.Children(func() {
		type pkgToolbarKey struct {
			has          bool
			mgrID        string
			total        int
			unlisted     bool
			reasonsKnown bool
			asked        int
			formulae     int
			casks        int
			updates      int
			tapCount     int
			tapFilter    string
			sortCount    int
			sort         int
		}
		ui.DynamicOn(func() pkgToolbarKey {
			a.readSnap()
			a.readGeneral()
			m, has := a.resolvePackageManager(path)
			if !has {
				return pkgToolbarKey{}
			}
			asked, formulae, casks := 0, 0, 0
			if !updatesOnly {
				for _, pkg := range m.Packages {
					if !pkg.Dependency {
						asked++
					}
					switch pkg.Kind {
					case "formula":
						formulae++
					case "cask":
						casks++
					}
				}
			}
			tapCount := 0
			if !updatesOnly && m.ID == "brew" {
				tapCount = len(collectBrewTaps(m))
			}
			return pkgToolbarKey{
				has:          true,
				mgrID:        m.ID,
				total:        len(m.Packages),
				unlisted:     m.Unlisted,
				reasonsKnown: m.ReasonsKnown,
				asked:        asked,
				formulae:     formulae,
				casks:        casks,
				updates:      packageUpdateCount(m),
				tapCount:     tapCount,
				tapFilter:    a.packageTapFilter,
				sortCount:    len(packageSorts(m, a.Sizes)),
				sort:         a.packageSort,
			}
		}, func(tk pkgToolbarKey) {
			if !tk.has {
				return
			}
			m, has := a.resolvePackageManager(path)
			if !has {
				return
			}
			updates := tk.updates
			if !updatesOnly {
				segs := []segment{{locales.TabAll(), strconv.Itoa(tk.total)}}
				if tk.unlisted {
					segs[0].count = atLeast(tk.total)
				}
				if tk.reasonsKnown {
					segs = append(segs, segment{locales.PkgAsked(), strconv.Itoa(tk.asked)})
				}
				if tk.mgrID == "brew" && (tk.formulae > 0 || tk.casks > 0) {
					segs = append(segs,
						segment{locales.PkgKindFormulae(), strconv.Itoa(tk.formulae)},
						segment{locales.PkgKindCasks(), strconv.Itoa(tk.casks)},
					)
				}
				if len(segs) > 1 {
					ui.Box().Style(s.NoShrink(true)).Children(func() {
						segments("pkg-sub-tabs", tabSig, segs)
					})
				}
			}
			if !updatesOnly && m.ID == "brew" {
				taps := collectBrewTaps(m)
				if a.packageTapFilter != "" && !slices.Contains(taps, a.packageTapFilter) {
					a.packageTapFilter = ""
				}
				if len(taps) > 0 {
					allLabel := locales.PkgTapFilterAll(strconv.Itoa(len(taps)))
					options := make([]string, 0, len(taps)+1)
					options = append(options, allLabel)
					for _, tap := range taps {
						options = append(options, locales.PkgTapFilterPrefix(tap))
					}
					val := allLabel
					if a.packageTapFilter != "" {
						val = locales.PkgTapFilterPrefix(a.packageTapFilter)
					}
					tapSig := ui.NewSignal(val)
					styledSelect(tapSig, options).Label(allLabel).Style(s.Height(controlHeight), s.Width(176), s.NoShrink(true)).OnChange(func() {
						if idx := slices.Index(options, tapSig.Peek()); idx > 0 && idx-1 < len(taps) {
							a.packageTapFilter = taps[idx-1]
						} else {
							a.packageTapFilter = ""
						}
						a.Notify()
					})
				}
			}
			ui.Box().Style(s.Grow(1), s.MinWidth(0), s.Height(1))
			if m.ID == "pacman" && updates > 0 {
				if p, ok := a.packagePlan(ops.PackageUpgrade, m, upgradable(m)); ok {
					ui.PrimaryButton(locales.PkgUpgradeSystem()).Key("pkg-pacman-upgrade").Style(s.Height(controlHeight), s.NoShrink(true)).OnClick(func() { a.Propose(p) })
				}
			}
			if sorts := packageSorts(m, a.Sizes); len(sorts) > 1 {
				labels := make([]string, len(sorts))
				for i, sort := range sorts {
					labels[i] = sortLabel(sort)
				}
				sortSig := ui.NewSignal(labels[max(slices.Index(sorts, a.packageSort), 0)])
				styledSelect(sortSig, labels).Label(locales.PkgSort()).Style(s.Height(controlHeight), s.Width(170), s.NoShrink(true)).OnChange(func() {
					if idx := slices.Index(labels, sortSig.Peek()); idx >= 0 {
						a.packageSort = sorts[idx]
						a.Notify()
					}
				})
			}
		})
		ui.SearchField(filterSig).Placeholder(locales.PkgFilter()).Key(filterKey).Ref(&a.filterField).Style(s.Height(controlHeight), s.Width(200), s.NoShrink(true))
	})

	ui.Dynamic(func() {
		a.readSnap()
		a.readGeneral()
		a.readOps()
		m, has := a.resolvePackageManager(path)
		if !has {
			return
		}
		partial := m.Unlisted && !m.UpdatesFetched.IsZero()
		updates := packageUpdateCount(m)

		type subFilter struct {
			match func(inventory.SystemPackage) bool
		}
		var subs []subFilter
		if !updatesOnly {
			formulae, casks := 0, 0
			for _, pkg := range m.Packages {
				switch pkg.Kind {
				case "formula":
					formulae++
				case "cask":
					casks++
				}
			}
			subs = append(subs, subFilter{match: func(inventory.SystemPackage) bool { return true }})
			if m.ReasonsKnown {
				subs = append(subs, subFilter{match: func(p inventory.SystemPackage) bool { return !p.Dependency }})
			}
			if m.ID == "brew" && (formulae > 0 || casks > 0) {
				subs = append(subs,
					subFilter{match: func(p inventory.SystemPackage) bool { return p.Kind == "formula" }},
					subFilter{match: func(p inventory.SystemPackage) bool { return p.Kind == "cask" }},
				)
			}
			if a.packageTab < 0 || a.packageTab >= len(subs) {
				a.packageTab = 0
			}
		}

		failed := pkgProbeFailed(m)
		if failed {
			a.pkgProbeBanner(m)
		}
		if m.Unlisted && !partial {
			infoBanner(locales.PkgWingetLocal(), nil)
		} else if !m.UpdatesKnown && !partial && !failed {
			infoBanner(packageUpdatesNote(m.ID, a.VersionLists), nil)
		}
		if updatesOnly && updates > 1 && choosable(m) {
			toolNote(locales.PkgUpgradeAllWarning(updates))
		}

		var baseMatch func(inventory.SystemPackage) bool
		if updatesOnly {
			baseMatch = func(p inventory.SystemPackage) bool { return p.Available != "" }
		} else if len(subs) > 0 {
			baseMatch = subs[a.packageTab].match
		} else {
			baseMatch = func(inventory.SystemPackage) bool { return true }
		}
		tapFilter := ""
		if !updatesOnly && m.ID == "brew" {
			tapFilter = a.packageTapFilter
		}
		matchFn := func(p inventory.SystemPackage) bool {
			if tapFilter != "" && p.Tap != tapFilter {
				return false
			}
			return baseMatch(p)
		}
		activeFilter := a.packageFilter
		if updatesOnly {
			activeFilter = a.pkg.updatesFilter
		}
		emptyMsg := locales.PkgNone()
		if updatesOnly && updates == 0 && m.UpdatesKnown && strings.TrimSpace(activeFilter) == "" {
			emptyMsg = locales.PkgUpdatesUpToDate()
		}
		if failed && len(m.Packages) == 0 {
			return
		}
		a.packagesTablePane(m, matchFn, updatesOnly, emptyMsg, "list", activeFilter)
	})
}

func collectBrewTaps(m inventory.PackageManager) []string {
	seen := make(map[string]bool, len(m.Taps))
	out := make([]string, 0, len(m.Taps))
	add := func(t string) {
		t = strings.TrimSpace(t)
		if t == "" || seen[t] {
			return
		}
		seen[t] = true
		out = append(out, t)
	}
	for _, t := range m.Taps {
		add(t)
	}
	for _, pkg := range m.Packages {
		add(pkg.Tap)
	}
	slices.Sort(out)
	return out
}

// packagesDepsView renders the Dependencies view (All dependencies / Unused)
// with safe Autoremove support.
func (a *App) packagesDepsView(path string) {
	depsTabSig := boundSignal(
		func() int { a.readSnap(); a.readGeneral(); return a.pkg.depsFilter },
		func(v int) { a.pkg.depsFilter = v; a.Notify() },
	)
	ui.Watch(func() int {
		a.readSnap()
		a.readGeneral()
		return a.pkg.depsFilter
	}, func(v, _ int) {
		if v < 0 || v > 1 {
			a.pkg.depsFilter = 0
			depsTabSig.Set(0)
		}
	})
	depsQuerySig := boundSignal(
		func() string { a.readSnap(); a.readGeneral(); return a.pkg.depsFilterQuery },
		func(v string) { a.pkg.depsFilterQuery = v; a.Notify() },
	)

	toolbar := ui.Row().Style(s.Gap(10), s.Align(s.Center), s.Wrap(narrowReader()), s.NoShrink(true))
	toolbar.Children(func() {
		ui.Dynamic(func() {
			a.readSnap()
			a.readGeneral()
			m, has := a.resolvePackageManager(path)
			if !has {
				return
			}
			orphans := pkgmgr.UnusedDependencies(m)
			depCount := 0
			for _, p := range m.Packages {
				if p.Dependency {
					depCount++
				}
			}
			segments("pkg-deps-tabs", depsTabSig, []segment{
				{locales.PkgDepsFilterAll(), strconv.Itoa(depCount)},
				{locales.PkgDepsFilterUnused(), strconv.Itoa(len(orphans))},
			})
			ui.Box().Style(s.Grow(1), s.Height(1))
			if plan, ok := ops.PackageAutoremovePlan(m, orphans, a.reread(m)); ok {
				ui.PrimaryButton(locales.PkgAutoremoveAction()).Key("pkg-deps-autoremove").Style(s.Height(controlHeight)).OnClick(func() {
					a.Propose(plan)
				})
			}
			if sorts := packageSorts(m, a.Sizes); len(sorts) > 1 {
				labels := make([]string, len(sorts))
				for i, sort := range sorts {
					labels[i] = sortLabel(sort)
				}
				sortSig := ui.NewSignal(labels[max(slices.Index(sorts, a.packageSort), 0)])
				styledSelect(sortSig, labels).Label(locales.PkgSort()).Style(s.Height(controlHeight), s.Width(170)).OnChange(func() {
					if idx := slices.Index(labels, sortSig.Peek()); idx >= 0 {
						a.packageSort = sorts[idx]
						a.Notify()
					}
				})
			}
		})
		ui.SearchField(depsQuerySig).Placeholder(locales.PkgFilter()).Key("package-deps-filter").Ref(&a.filterField).Style(s.Height(controlHeight), s.Width(200))
	})

	ui.Dynamic(func() {
		a.readSnap()
		a.readGeneral()
		a.readOps()
		m, has := a.resolvePackageManager(path)
		if !has {
			return
		}
		orphans := pkgmgr.UnusedDependencies(m)
		orphanSet := make(map[string]bool, len(orphans))
		for _, p := range orphans {
			orphanSet[packageKey(p)] = true
		}
		if len(orphans) > 0 {
			warningRow(locales.PkgDepsUnusedBanner(len(orphans)))
		}
		matchFn := func(p inventory.SystemPackage) bool {
			if a.pkg.depsFilter == 1 {
				return orphanSet[packageKey(p)]
			}
			return p.Dependency
		}
		emptyMsg := locales.PkgDepsNone()
		if a.pkg.depsFilter == 1 {
			emptyMsg = locales.PkgDepsNoUnused()
		}
		a.packagesTablePane(m, matchFn, false, emptyMsg, "deps", a.pkg.depsFilterQuery)
	})
}

// packagesTablePane draws the shared filterable/sortable table inside
// workloadPanes, plus the detail inspector and floating bulk action bar.
func (a *App) packagesTablePane(m inventory.PackageManager, match func(inventory.SystemPackage) bool, updatesOnly bool, emptyMsg, scopeKey, filterQuery string) {
	c := ui.Current()
	filter := strings.ToLower(strings.TrimSpace(filterQuery))
	managed := ops.PackageManaged(m.ID)

	canSelect := func(pkg inventory.SystemPackage) bool {
		if !managed {
			return false
		}
		if updatesOnly {
			return choosable(m) && pkg.Available != ""
		}
		return removable(pkg) || (choosable(m) && pkg.Available != "")
	}

	cacheKey := pkgTableMemoKey{
		snapshot:       sigSnapshot(a.Snapshot),
		sizes:          a.Sizes,
		pkgUpdatesHash: hashPackageUpdates(a.PackageUpdates),
		mgrPath:        m.Path,
		mgrID:          m.ID,
		pkgCount:       len(m.Packages),
		updatesFetched: m.UpdatesFetched.UnixNano(),
		reasonsKnown:   m.ReasonsKnown,
		updatesKnown:   m.UpdatesKnown,
		scopeKey:       scopeKey,
		updatesOnly:    updatesOnly,
		view:           a.pkg.view,
		packageTab:     a.packageTab,
		tapFilter:      a.packageTapFilter,
		depsFilter:     a.pkg.depsFilter,
		packageSort:    a.packageSort,
		filter:         filter,
		hasShell:       a.Shell != nil,
		hasBuildPlan:   a.BuildPlan != nil,
	}
	if !a.pkg.tableCache.valid || a.pkg.tableCache.key != cacheKey {
		dependents := packageDependents(m)

		// Build sorted index order.
		order := make([]int, len(m.Packages))
		for i := range order {
			order[i] = i
		}
		switch sorts := packageSorts(m, a.Sizes); {
		case a.packageSort == sortByDependents && slices.Contains(sorts, sortByDependents):
			slices.SortStableFunc(order, func(x, y int) int {
				return cmp.Compare(len(dependents[m.Packages[y].Name]), len(dependents[m.Packages[x].Name]))
			})
		case a.packageSort == sortBySize && slices.Contains(sorts, sortBySize):
			slices.SortStableFunc(order, func(x, y int) int {
				sx, _ := a.Sizes.Size(m.Packages[x])
				sy, _ := a.Sizes.Size(m.Packages[y])
				return cmp.Compare(sy.Bytes, sx.Bytes)
			})
		}

		var matched []int
		var selectableKeys []string
		for _, idx := range order {
			pkg := m.Packages[idx]
			if !match(pkg) {
				continue
			}
			if filter != "" && !strings.Contains(strings.ToLower(pkg.Name+" "+pkg.Description), filter) {
				continue
			}
			matched = append(matched, idx)
			if canSelect(pkg) {
				selectableKeys = append(selectableKeys, m.Path+"\x00"+packageKey(pkg))
			}
		}

		hasPath := slices.ContainsFunc(m.Packages, func(pkg inventory.SystemPackage) bool { return pkg.Path != "" })
		hasSize := slices.ContainsFunc(m.Packages, func(pkg inventory.SystemPackage) bool {
			_, ok := a.Sizes.Size(pkg)
			return ok
		})
		hasUpgrade := slices.ContainsFunc(m.Packages, func(pkg inventory.SystemPackage) bool {
			return pkg.Available != "" && ops.CanPackageAction(ops.PackageUpgrade, m, pkg)
		})
		hasRemove := slices.ContainsFunc(m.Packages, func(pkg inventory.SystemPackage) bool {
			return removable(pkg) && ops.CanPackageAction(ops.PackageUninstall, m, pkg)
		})
		hasStatus := updatesOnly || slices.ContainsFunc(m.Packages, func(pkg inventory.SystemPackage) bool { return pkg.Available != "" })

		a.pkg.tableCache = pkgTableMemo{
			valid:          true,
			key:            cacheKey,
			dependents:     dependents,
			matched:        matched,
			selectableKeys: selectableKeys,
			hasPath:        hasPath,
			hasSize:        hasSize,
			hasUpgrade:     hasUpgrade,
			hasRemove:      hasRemove,
			hasStatus:      hasStatus,
		}
	}

	tc := &a.pkg.tableCache
	dependents := tc.dependents
	matched := tc.matched
	selectableKeys := tc.selectableKeys
	hasPath := tc.hasPath
	hasSize := tc.hasSize
	hasUpgrade := tc.hasUpgrade
	hasRemove := tc.hasRemove
	hasStatus := tc.hasStatus

	var detailPkg *inventory.SystemPackage
	if a.pkg.detailKey != "" {
		for i := range m.Packages {
			if packageKey(m.Packages[i]) == a.pkg.detailKey {
				p := m.Packages[i]
				detailPkg = &p
				break
			}
		}
		if detailPkg == nil {
			a.pkg.detailKey = ""
		}
	}
	compact := detailPkg != nil

	limitKey := m.Path + "\x00" + scopeKey + "\x00" + strconv.Itoa(a.pkg.view) + "\x00" + strconv.Itoa(a.packageTab) + "\x00" + a.packageTapFilter + "\x00" + strconv.Itoa(a.pkg.depsFilter) + "\x00" + strconv.Itoa(a.packageSort) + "\x00" + filter
	if a.packageLimitKey != limitKey || a.packageLimit < maxPackageRows {
		a.packageLimitKey = limitKey
		a.packageLimit = maxPackageRows
	}
	actionSlots := 0
	if hasUpgrade {
		actionSlots++
	}
	if hasPath {
		actionSlots++ // copy
		if a.Shell != nil {
			actionSlots++ // folder
		}
	}
	if hasRemove {
		actionSlots++
	}
	var actionsW float32
	if actionSlots > 0 {
		actionsW = float32(actionSlots)*rowControlHeight + float32(actionSlots-1)*2
	}
	statusW := float32(126)
	if narrow() {
		statusW = 108
	}

	// Collect selected packages across m for the floating bulk bar.
	var selectedAll, selectedUpgradable, selectedRemovable []inventory.SystemPackage
	if managed && len(a.packageChosen) > 0 {
		for _, pkg := range m.Packages {
			if !a.packageChosen[m.Path+"\x00"+packageKey(pkg)] {
				continue
			}
			selectedAll = append(selectedAll, pkg)
			if choosable(m) && pkg.Available != "" {
				selectedUpgradable = append(selectedUpgradable, pkg)
			}
			if removable(pkg) {
				selectedRemovable = append(selectedRemovable, pkg)
			}
		}
	}

	ui.Column().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
		workloadPanes(func() {
			ui.Row().Style(s.Gap(12), s.Padding(9, 16), s.Align(s.Center), s.Background(s.Palette.Background), s.BorderColor(pal.Line), s.BorderWidth(0, 0, 1, 0)).Children(func() {
				if len(selectableKeys) > 0 {
					selectedCount := 0
					for _, key := range selectableKeys {
						if a.packageChosen[key] {
							selectedCount++
						}
					}
					state := ui.CheckOff
					switch {
					case selectedCount == len(selectableKeys):
						state = ui.CheckOn
					case selectedCount > 0:
						state = ui.CheckMixed
					}
					selectAllSig := ui.NewSignal(state)
					ui.Column().Style(s.Width(18), s.NoShrink(true), s.Align(s.Start), s.Justify(s.Center)).Children(func() {
						ui.CheckboxState(selectAllSig, "").Key("select-all-" + scopeKey).Label(locales.PkgSelectAll()).OnChange(func() {
							if a.packageChosen == nil {
								a.packageChosen = map[string]bool{}
							}
							selectAll := selectAllSig.Peek() == ui.CheckOn
							for _, key := range selectableKeys {
								if selectAll {
									a.packageChosen[key] = true
								} else {
									delete(a.packageChosen, key)
								}
							}
							a.Notify()
						})
					})
				}
				nameHeadAttr := s.Of(s.Width(nameWidth), s.NoShrink(true))
				if compact {
					nameHeadAttr = s.Of(s.Grow(1), s.MinWidth(0))
				}
				ui.Text(locales.PkgPackage()).Style(s.FontSize(11.5), s.FontWeight(600), s.TextColor(pal.TextFaint), s.SingleLine(true), nameHeadAttr)
				if !compact {
					if hasStatus {
						ui.Text(locales.KubeClusterStatus()).Style(s.Width(statusW), s.NoShrink(true), s.FontSize(11.5), s.FontWeight(600), s.TextColor(pal.TextFaint), s.SingleLine(true))
					}
					ui.Text(locales.PkgKind()).Style(s.Width(64), s.NoShrink(true), s.FontSize(11.5), s.FontWeight(600), s.TextColor(pal.TextFaint), s.SingleLine(true))
					usage := locales.PkgPathUsage()
					if m.ReasonsKnown {
						usage = locales.PkgUsage()
					}
					ui.Text(usage).Style(s.Grow(1), s.MinWidth(0), s.FontSize(11.5), s.FontWeight(600), s.TextColor(pal.TextFaint), s.SingleLine(true))
					if hasSize {
						ui.Text(locales.PkgSize()).Style(s.Width(78), s.NoShrink(true), s.TextAlign(s.End), s.FontSize(11.5), s.FontWeight(600), s.TextColor(pal.TextFaint), s.SingleLine(true))
					}
					if actionsW > 0 {
						ui.Box().Style(s.Width(actionsW), s.NoShrink(true))
					}
				}
			})
		}, func() {
			shown := 0
			for _, idx := range matched {
				if shown == a.packageLimit {
					break
				}
				shown++
				pkg := m.Packages[idx]
				pKey := packageKey(pkg)
				fullKey := m.Path + "\x00" + pKey
				isDetail := a.pkg.detailKey == pKey
				lineBg := s.Hover(s.Background(pal.RowHover))
				if isDetail {
					lineBg = s.Background(pal.ActiveRow)
				}
				line := ui.Row().Key(scopeKey+"-"+strconv.Itoa(idx)).Style(
					s.Gap(12), s.Padding(0, 16), s.MinHeight(44), s.Align(s.Stretch),
					s.BorderColor(pal.Line), s.BorderWidth(0, 0, 1, 0),
					lineBg, colorFade,
				)
				line.Children(func() {
					if len(selectableKeys) > 0 {
						ui.Column().Style(s.Width(18), s.NoShrink(true), s.Align(s.Start), s.Justify(s.Center)).Children(func() {
							if canSelect(pkg) {
								onSig := ui.NewSignal(a.packageChosen[fullKey])
								ui.Checkbox(onSig, "").Key("check").Label(locales.KubeBulkSelect(pkg.Name)).OnChange(func() {
									if a.packageChosen == nil {
										a.packageChosen = map[string]bool{}
									}
									if onSig.Peek() {
										a.packageChosen[fullKey] = true
									} else {
										delete(a.packageChosen, fullKey)
									}
									a.Notify()
								})
							}
						})
					}
					row := ui.ButtonBase().Key("open-detail").Style(s.Direction(s.Horizontal), s.Grow(1), s.MinWidth(0), s.Padding(10, 0), s.Gap(12), s.Align(s.Center), s.Justify(s.Start)).Label(pkg.Name).OnClick(func() {
						if a.pkg.detailKey == pKey {
							a.pkg.detailKey = ""
						} else {
							a.pkg.detailKey = pKey
							a.pkg.detailTab = 0
						}
						a.Notify()
					})
					if a.packageCan(m, pkg) {
						contextMenu(row, func(menu *ui.Menu) { a.packageItems(menu, m, pkg) })
					}
					row.Children(func() {
						nameRowAttr := s.Of(s.Width(nameWidth), s.NoShrink(true))
						if compact {
							nameRowAttr = s.Grow(1)
						}
						nameRow := ui.Row().Style(s.Gap(10), s.Align(s.Center), s.MinWidth(0), nameRowAttr)
						nameRow.Children(func() {
							a.packageTechTile(m, pkg, 26)
							ui.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(0)).Children(func() {
								clippedTip(pkg.Name, FontMono, 12, 0)
								verLine := pkg.Version
								if compact && pkg.Available != "" {
									verLine += " → " + pkg.Available
								}
								clipped(verLine).Style(s.FontSize(10.5), s.TextColor(pal.TextFaint))
							})
						})
						if compact {
							if pkg.Available != "" {
								ui.Box().Style(s.Width(7), s.Height(7), s.Radius(4), s.NoShrink(true), s.Background(s.Palette.Accent))
							}
							return
						}
						if hasStatus {
							ui.Row().Style(s.Width(statusW), s.NoShrink(true), s.Align(s.Center)).Children(func() {
								if pkg.Available != "" {
									chip(s.Palette.Accent, pal.Muted, pal.MonoText, locales.PkgAvailable()+" "+pkg.Available)
								} else {
									ui.Text("—").Style(s.FontSize(11), s.TextColor(pal.TextFaint), s.SingleLine(true))
								}
							})
						}
						ui.Text(pkg.Kind).Style(s.Width(64), s.NoShrink(true), s.Font(FontMono), s.FontSize(10.5), s.TextColor(pal.MonoText), s.SingleLine(true))
						ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(4)).Children(func() {
							if pkg.Reference != "" {
								clipped(pkg.Scope+" · "+pkg.Reference).Style(s.Font(FontMono), s.FontSize(10.5), s.TextColor(pal.MonoText))
							}
							if m.ReasonsKnown {
								reason, tip := packageReason(m, pkg, dependents[pkg.Name])
								u := ui.Text(reason).Style(s.FontSize(10.5), s.TextColor(pal.TextFaint))
								if tip != "" {
									u.Tooltip(tip)
								}
							}
							if pkg.Path != "" && !m.ReasonsKnown {
								clipped(tilde(pkg.Path, a.Home)).Style(s.Font(FontMono), s.FontSize(10.5), s.TextColor(pal.MonoText))
							}
							for _, tool := range packageTools(a.Snapshot, m.ID, pkg) {
								ui.Text(tool).Style(s.FontSize(10.5), s.TextColor(pal.TextFaint))
							}
						})
						if hasSize {
							sizeText := "—"
							if size, ok := a.Sizes.Size(pkg); ok {
								sizeText = formatUsage(size)
							}
							ui.Text(sizeText).Style(s.Width(78), s.NoShrink(true), s.TextAlign(s.End), s.Font(FontMono), s.FontSize(10.5), s.TextColor(pal.TextFaint), s.SingleLine(true))
						}
					})
					if !compact && actionsW > 0 {
						pkgCopy := pkg
						ui.Row().Style(s.Width(actionsW), s.NoShrink(true), s.Gap(2), s.Align(s.Center), s.Justify(s.End)).Children(func() {
							if hasUpgrade {
								if pkgCopy.Available != "" && ops.CanPackageAction(ops.PackageUpgrade, m, pkgCopy) {
									label := locales.PkgUpgradeTo(pkgCopy.Available)
									if m.ID == "pacman" {
										label = locales.PkgUpgradeSystem()
									}
									iconButton("circle-arrow-up", label).OnClick(func() {
										if upgrade, ok := a.packagePlan(ops.PackageUpgrade, m, []inventory.SystemPackage{pkgCopy}); ok {
											a.Propose(upgrade)
										}
									})
								}
							}
							if hasPath {
								if pkgCopy.Path != "" {
									iconButton("copy", locales.CopyPath()).OnClick(func() { c.WriteClipboard(pkgCopy.Path); c.Toast(locales.PathCopied()) })
									if a.Shell != nil {
										iconButton("folder-open", showInFolder()).OnClick(func() { a.Shell.ShowItemInFolder(pkgCopy.Path) })
									}
								} else {
									disabledIconButton("copy", locales.CopyPath())
									if a.Shell != nil {
										disabledIconButton("folder-open", showInFolder())
									}
								}
							}
							if hasRemove {
								if removable(pkgCopy) && ops.CanPackageAction(ops.PackageUninstall, m, pkgCopy) {
									hoverDangerIconButton("trash-2", locales.RemoveEllipsis(), func() {
										if remove, ok := a.packagePlan(ops.PackageUninstall, m, []inventory.SystemPackage{pkgCopy}); ok {
											a.Propose(remove)
										}
									})
								} else {
									disabledIconButton("trash-2", locales.RemoveEllipsis())
								}
							}
						})
					}
				})
			}
			if shown == 0 {
				cardNote(emptyMsg)
			} else if shown < len(matched) {
				more := min(maxPackageRows, len(matched)-shown)
				footerText := locales.PkgShownMore(shown, len(matched))
				if m.Stale && !m.FetchedAt.IsZero() {
					footerText += " · " + locales.PkgTableCachedNote(m.FetchedAt.Local().Format("15:04"))
				}
				ui.Row().Key("packages-more-row").Style(s.Gap(12), s.Padding(10, 16), s.Align(s.Center), s.BorderColor(pal.Line), s.BorderWidth(1, 0, 0, 0)).Children(func() {
					ui.Text(footerText).Style(s.FontSize(11.5), s.TextColor(pal.TextFaint), s.Grow(1), s.MinWidth(0))
					ui.Button(locales.PkgShowMore(more)).Key("packages-more").Style(s.Height(controlHeight)).OnClick(func() {
						a.packageLimit += maxPackageRows
						a.Notify()
					})
				})
			} else if m.Stale && !m.FetchedAt.IsZero() {
				ui.Row().Key("packages-cached-row").Style(s.Gap(12), s.Padding(10, 16), s.Align(s.Center), s.BorderColor(pal.Line), s.BorderWidth(1, 0, 0, 0)).Children(func() {
					ui.Text(locales.PkgShownCached(shown, len(matched), m.FetchedAt.Local().Format("15:04"))).Style(s.FontSize(11.5), s.TextColor(pal.TextFaint), s.Grow(1), s.MinWidth(0))
				})
			}
			// Bottom padding when bulk bar is visible so the last row stays reachable.
			if len(selectedAll) > 0 {
				ui.Box().Style(s.Height(56))
			}
		}, a.pkg.detailKey, func() {
			if detailPkg != nil {
				a.packageDetailView(m, *detailPkg, dependents[detailPkg.Name])
			}
		})

		if len(selectedAll) > 0 {
			blocked := a.op.running()
			caption := locales.PkgBulkSelected(len(selectedAll))
			a.floatingBulkBar("pkg-bulk-bar", caption, func() { a.packageChosen = nil; a.Notify() }, func(fg, dangerFg, dangerBg s.Color) {
				if len(selectedUpgradable) > 0 && choosable(m) {
					upgs := selectedUpgradable
					bulkAction("circle-arrow-up", locales.PkgBulkUpgrade(len(upgs)), fg, s.Transparent, blocked, func() {
						if p, ok := a.packagePlan(ops.PackageUpgrade, m, upgs); ok {
							a.proposeThen(func() { a.packageChosen = nil; a.Notify() })(p, nil)
						}
					}).Key("pkg-bulk-upgrade")
				}
				if len(selectedRemovable) > 0 && managed {
					rems := selectedRemovable
					bulkAction("trash-2", locales.PkgBulkRemove(len(rems)), dangerFg, dangerBg, blocked, func() {
						if p, ok := a.packagePlan(ops.PackageUninstall, m, rems); ok {
							a.proposeThen(func() { a.packageChosen = nil; a.Notify() })(p, nil)
						}
					}).Key("pkg-bulk-remove")
				}
			})
		}
	})
}
