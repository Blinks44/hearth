package ui

import (
	"cmp"
	"strconv"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/pkgmgr"
	"github.com/Blinks44/hearth/locales"
)

func searchResultKey(res pkgmgr.SearchResult) string {
	return strings.ToLower(res.Name) + "\x00" + res.Kind
}

func (a *App) selectSearchResult(m inventory.PackageManager, res pkgmgr.SearchResult, isInst bool) {
	s := &a.pkg
	key := searchResultKey(res)
	if s.searchDetailKey == key {
		s.searchDetailKey = ""
		a.cancelPackageInfo()
		s.searchInfoErr = ""
		a.Notify()
		return
	}
	s.searchDetailKey = key
	a.cancelPackageInfo()
	s.searchInfoErr = ""
	if isInst || a.InspectPackage == nil {
		a.Notify()
		return
	}
	cacheKey := m.Path + "\x00" + key
	if _, ok := s.searchInfoCache[cacheKey]; ok {
		a.Notify()
		return
	}
	seq := s.searchInfoSeq
	s.searchInfoLoad = cacheKey
	a.Notify()
	s.searchInfoStop = a.InspectPackage(m, res, func(info pkgmgr.PackageInfo, err error) {
		if s.searchInfoSeq != seq {
			return
		}
		s.searchInfoLoad = ""
		s.searchInfoStop = nil
		if err != nil {
			s.searchInfoErr = err.Error()
			a.Notify()
			return
		}
		if s.searchInfoCache == nil {
			s.searchInfoCache = map[string]pkgmgr.PackageInfo{}
		}
		s.searchInfoCache[cacheKey] = info
		s.searchInfoErr = ""
		a.Notify()
	})
}

func (a *App) packagesInstallView(path string) {
	s := &a.pkg
	mInit, ok := a.resolvePackageManager(path)
	if !ok {
		return
	}
	if !pkgmgr.CanSearch(mInit.ID) || !ops.PackageManaged(mInit.ID) {
		toolNote(locales.PkgSearchUnsupported(mInit.Name))
		return
	}

	kindArgFor := func(mgrID string, kind int) string {
		if mgrID != "brew" {
			return ""
		}
		switch kind {
		case 1:
			return "formula"
		case 2:
			return "cask"
		default:
			return ""
		}
	}

	querySig := boundSignal(
		func() string { a.readGeneral(); return s.searchQuery },
		func(v string) { s.searchQuery = v; a.Notify() },
	)
	kindSig := boundSignal(
		func() int { a.readGeneral(); return s.searchKind },
		func(v int) { s.searchKind = v; a.Notify() },
	)

	runSearch := func() {
		m, has := a.resolvePackageManager(path)
		if !has {
			return
		}
		q := strings.TrimSpace(s.searchQuery)
		if q == "" || a.SearchPackages == nil {
			return
		}
		kindArg := kindArgFor(m.ID, s.searchKind)
		a.cancelPackageSearch()
		seq := s.searchSeq
		s.searchLoading = true
		s.searchErr = ""
		s.searchLastQuery = q
		s.searchLastKind = kindArg
		s.searchLastPath = m.Path
		a.Notify()
		s.searchStop = a.SearchPackages(m, q, kindArg, func(results []pkgmgr.SearchResult, err error) {
			if s.searchSeq != seq {
				return
			}
			s.searchLoading = false
			s.searchStop = nil
			if err != nil {
				s.searchErr = err.Error()
				s.searchResults = nil
				a.Notify()
				return
			}
			s.searchErr = ""
			s.searchResults = results
			a.Notify()
		})
	}

	if mInit.ID == "brew" {
		mounted := false
		ui.Watch(kindSig.Get, func(_, _ int) {
			if !mounted {
				mounted = true
				return
			}
			if strings.TrimSpace(s.searchQuery) != "" {
				runSearch()
			}
		})
	}

	toolbar := ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Wrap(narrowReader()), style.NoShrink(true))
	toolbar.Children(func() {
		ui.TextInput(querySig).
			Placeholder(locales.PkgSearchPlaceholder(mInit.Name)).
			OnSubmit(runSearch).Key("pkg-catalog-query").
			Ref(&a.filterField).
			Style(style.Height(controlHeight), style.Grow(1), style.MinWidth(180))

		if mInit.ID == "brew" {
			segments("pkg-catalog-kind", kindSig, []segment{
				{locales.TabAll(), ""},
				{locales.PkgKindFormulae(), ""},
				{locales.PkgKindCasks(), ""},
			})
		}
		ui.PrimaryButton(locales.PkgSearchButton()).Key("pkg-catalog-search").
			Style(style.Height(controlHeight)).
			Disabled(func() bool {
				a.readGeneral()
				return s.searchLoading || strings.TrimSpace(querySig.Get()) == "" || a.SearchPackages == nil
			}).
			OnClick(runSearch)
	})

	ui.Dynamic(func() {
		a.readSnap()
		a.readGeneral()
		m, has := a.resolvePackageManager(path)
		if !has {
			return
		}
		hasResults := !s.searchLoading && s.searchErr == "" && s.searchLastQuery != "" && s.searchLastPath == m.Path && len(s.searchResults) > 0
		if hasResults {
			ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Gap(10)).Children(func() {
				a.packagesSearchResultsTable(m, s.searchResults)
				ui.Box().Style(style.NoShrink(true)).Children(func() {
					toolNote(locales.PkgSearchFooter())
				})
			})
			return
		}

		ui.ScrollView().Style(style.Grow(1), style.MinHeight(0)).Children(func() {
			ui.Column().Style(style.Gap(12)).Children(func() {
				switch {
				case s.searchLoading:
					tableSkeleton(locales.PkgSearchSearching(m.Name))
				case s.searchErr != "":
					warningRow(s.searchErr)
				case s.searchLastQuery == "" || s.searchLastPath != m.Path:
					ui.Row().Style(style.Gap(10), style.Padding(14, 16), style.Radius(12), style.Align(style.Center), style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(pal.Divider)).Children(func() {
						ui.Icon(Icon("search")).Style(style.Width(16), style.Height(16), style.NoShrink(true), style.TextColor(style.Palette.TextMuted))
						ui.Text(locales.PkgSearchIdle()).Style(style.FontSize(12.5), style.TextColor(style.Palette.TextMuted), style.Grow(1), style.MinWidth(0))
					})
				default:
					listCard(m.Name, "0", func() {
						cardNote(locales.PkgSearchEmpty(s.searchLastQuery))
					})
				}
				toolNote(locales.PkgSearchFooter())
			})
		})
	})
}

func (a *App) packagesSearchResultsTable(m inventory.PackageManager, results []pkgmgr.SearchResult) {
	s := &a.pkg
	installed := make(map[string]inventory.SystemPackage, len(m.Packages)*2)
	for _, p := range m.Packages {
		installed[strings.ToLower(p.Name)+"\x00"+p.Kind] = p
		installed[strings.ToLower(p.Name)+"\x00"] = p
		if p.Reference != "" {
			installed[strings.ToLower(p.Reference)+"\x00"+p.Kind] = p
			installed[strings.ToLower(p.Reference)+"\x00"] = p
		}
	}
	findInstalled := func(res pkgmgr.SearchResult) (inventory.SystemPackage, bool) {
		if res.Kind != "" {
			if p, ok := installed[strings.ToLower(res.Name)+"\x00"+res.Kind]; ok {
				return p, true
			}
		}
		if res.Kind == "" || m.ID != "brew" {
			if p, ok := installed[strings.ToLower(res.Name)+"\x00"]; ok {
				return p, true
			}
		}
		return inventory.SystemPackage{}, false
	}

	selectedIdx := -1
	if s.searchDetailKey != "" {
		for i, res := range results {
			if searchResultKey(res) == s.searchDetailKey {
				selectedIdx = i
				break
			}
		}
		if selectedIdx < 0 {
			s.searchDetailKey = ""
			a.cancelPackageInfo()
			s.searchInfoErr = ""
		}
	}
	compact := selectedIdx >= 0

	workloadPanes(func() {
		ui.Row().Style(style.Gap(12), style.Padding(9, 16), style.Align(style.Center), style.Background(style.Palette.Background), style.BorderColor(pal.Line), style.BorderWidth(0, 0, 1, 0)).Children(func() {
			nameHeadAttr := style.Of(style.Width(nameWidth), style.NoShrink(true))
			if compact {
				nameHeadAttr = style.Of(style.Grow(1), style.MinWidth(0))
			}
			ui.Text(locales.PkgPackage()).Style(style.FontSize(11.5), style.FontWeight(600), style.TextColor(pal.TextFaint), style.SingleLine(true), nameHeadAttr)
			if !compact {
				ui.Text(locales.PkgKind()).Style(style.Width(64), style.NoShrink(true), style.FontSize(11.5), style.FontWeight(600), style.TextColor(pal.TextFaint), style.SingleLine(true))
				ui.Text(locales.PkgSearchColDesc()).Style(style.Grow(1), style.MinWidth(0), style.FontSize(11.5), style.FontWeight(600), style.TextColor(pal.TextFaint), style.SingleLine(true))
				ui.Box().Style(style.Width(rowControlHeight), style.NoShrink(true))
			}
		})
	}, func() {
		for i, item := range results {
			res := item
			resKey := searchResultKey(res)
			isDetail := s.searchDetailKey == resKey
			installedPkg, isInst := findInstalled(res)
			var installPlan ops.Plan
			canInstall := false
			if !isInst {
				pkg := inventory.SystemPackage{
					Name:      res.Name,
					Version:   res.Version,
					Kind:      res.Kind,
					Reference: res.Name,
					Origin:    res.Origin,
				}
				installPlan, canInstall = a.packagePlan(ops.PackageInstall, m, []inventory.SystemPackage{pkg})
			}
			lineBg := style.Hover(style.Background(pal.RowHover))
			if isDetail {
				lineBg = style.Background(pal.ActiveRow)
			}
			line := ui.Row().Key("pkg-search-"+strconv.Itoa(i)+"-"+res.Name+"-"+res.Kind).Style(
				style.Gap(12), style.Padding(0, 16), style.MinHeight(44), style.Align(style.Stretch),
				style.BorderColor(pal.Line), style.BorderWidth(0, 0, 1, 0),
				lineBg, colorFade,
			)
			line.Children(func() {
				row := ui.ButtonBase().Key("row").Style(style.Direction(style.Horizontal), style.Grow(1), style.MinWidth(0), style.Padding(10, 0), style.Gap(12), style.Align(style.Center), style.Justify(style.Start)).Label(res.Name).OnClick(func() {
					a.selectSearchResult(m, res, isInst)
				})
				row.Children(func() {
					nameRowAttr := style.Of(style.Width(nameWidth), style.NoShrink(true))
					if compact {
						nameRowAttr = style.Grow(1)
					}
					nameRow := ui.Row().Style(style.Gap(10), style.Align(style.Center), style.MinWidth(0), nameRowAttr)
					nameRow.Children(func() {
						tilePkg := installedPkg
						if !isInst {
							tilePkg = inventory.SystemPackage{Name: res.Name, Kind: res.Kind, Origin: res.Origin}
						}
						a.packageTechTile(m, tilePkg, 26)
						ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
							clippedTip(res.Name, FontMono, 12, 0)
							ver := res.Version
							if res.Origin != "" {
								if ver != "" {
									ver += " · " + res.Origin
								} else {
									ver = res.Origin
								}
							}
							if ver != "" {
								clipped(ver).Style(style.FontSize(10.5), style.TextColor(pal.TextFaint))
							}
						})
					})
					if compact {
						if isInst {
							ui.Box().Style(style.Width(7), style.Height(7), style.Radius(4), style.NoShrink(true), style.Background(style.Palette.Success))
						}
						return
					}
					ui.Text(res.Kind).Style(style.Width(64), style.NoShrink(true), style.Font(FontMono), style.FontSize(10.5), style.TextColor(pal.MonoText), style.SingleLine(true))
					ui.Column().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
						if res.Description != "" {
							clipped(res.Description).Style(style.FontSize(11.5), style.TextColor(style.Palette.TextMuted))
						}
					})
					if isInst {
						chip(style.Palette.Success, pal.SuccessSoft, pal.SuccessText, locales.PkgSearchInstalled())
					}
				})
				if !compact && !isInst && canInstall {
					ui.Row().Style(style.Width(rowControlHeight), style.Align(style.Center), style.Justify(style.End), style.NoShrink(true)).Children(func() {
						iconButton("download", locales.PkgSearchInstall()).OnClick(func() {
							a.Propose(installPlan)
						})
					})
				}
			})
		}
	}, s.searchDetailKey, func() {
		if selectedIdx < 0 {
			return
		}
		res := results[selectedIdx]
		closeDetail := func() {
			s.searchDetailKey = ""
			a.cancelPackageInfo()
			s.searchInfoErr = ""
			a.Notify()
		}
		if installedPkg, isInst := findInstalled(res); isInst {
			dependents := packageDependents(m)
			a.packageDetailViewWithClose(m, installedPkg, dependents[installedPkg.Name], closeDetail)
			return
		}
		pkg := inventory.SystemPackage{
			Name:      res.Name,
			Version:   res.Version,
			Kind:      res.Kind,
			Reference: res.Name,
			Origin:    res.Origin,
		}
		installPlan, canInstall := a.packagePlan(ops.PackageInstall, m, []inventory.SystemPackage{pkg})
		a.packageCatalogDetailView(m, res, installPlan, canInstall, closeDetail)
	})
}

func (a *App) packageCatalogDetailView(m inventory.PackageManager, res pkgmgr.SearchResult, installPlan ops.Plan, canInstall bool, onClose func()) {
	c := ui.Current()
	s := &a.pkg
	cacheKey := m.Path + "\x00" + searchResultKey(res)
	info, hasInfo := s.searchInfoCache[cacheKey]
	loading := s.searchInfoLoad == cacheKey

	name := cmp.Or(info.Name, res.Name)
	kind := cmp.Or(info.Kind, res.Kind)
	version := cmp.Or(info.Version, res.Version)
	desc := cmp.Or(info.Description, res.Description)
	origin := cmp.Or(info.Origin, res.Origin)

	detailFrame(0, false, func() {
		ui.Column().Style(style.Gap(10), style.Padding(14, 16, 12, 16)).Children(func() {
			ui.Row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
				tilePkg := inventory.SystemPackage{Name: name, Kind: kind, Origin: origin}
				a.packageTechTile(m, tilePkg, 30)
				ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(4)).Children(func() {
					ui.Row().Style(style.Gap(6), style.Align(style.Center), style.Wrap(true)).Children(func() {
						ui.Text(name).Style(style.Font(FontMono), style.FontSize(15), style.FontWeight(600))
						if kind != "" {
							aiTag(kind, pal.Muted, pal.MonoText)
						}
						if info.KegOnly {
							aiTag("keg-only", pal.WarningSoft, pal.WarningText)
						}
						if info.Deprecated {
							aiTag(locales.PkgDetailDeprecated(), pal.WarningSoft, pal.WarningText)
						}
						if info.Disabled {
							aiTag(locales.PkgDetailDisabled(), pal.DangerSoft, pal.DangerText)
						}
					})
					verLine := version
					if origin != "" {
						if verLine != "" {
							verLine += " · " + origin
						} else {
							verLine = origin
						}
					}
					if verLine != "" {
						ui.Text(verLine).Style(style.Font(FontMono), style.FontSize(11.5), style.TextColor(pal.TextFaint))
					}
				})
				iconButton("x", locales.PkgDetailClose()).OnClick(onClose)
			})
			hasSite := info.Homepage != ""
			if canInstall || hasSite {
				ui.Row().Style(style.Gap(6), style.Wrap(true), style.Align(style.Center)).Children(func() {
					if canInstall {
						ui.PrimaryButton(locales.PkgSearchInstall()).Key("pkg-catalog-detail-install").Style(style.Height(controlHeight)).OnClick(func() {
							a.Propose(installPlan)
						})
					}
					if hasSite {
						home := info.Homepage
						kubeIconAction("external-link", locales.PkgDetailHomepage()).OnClick(func() {
							c.OpenURL(home)
						})
					}
				})
			}
		})
	}, func() {
		if desc != "" {
			detailSection(locales.PkgDetailDescription())
			ui.Text(desc).Style(style.FontSize(12.5), style.Padding(2, 16, 10, 16)).Selectable()
		}
		if loading {
			ui.Row().Style(style.Padding(6, 16, 10, 16), style.Gap(8), style.Align(style.Center)).Children(func() {
				ui.Spinner().Style(style.Width(13), style.Height(13), style.TextColor(style.Palette.TextMuted))
				ui.Text(locales.PkgDetailLoading()).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
			})
		} else if s.searchInfoErr != "" {
			ui.Column().Style(style.Padding(4, 16, 8, 16)).Children(func() {
				warningRow(s.searchInfoErr)
			})
		}

		var rows []detailFactRow
		if origin != "" {
			label := locales.PkgDetailSource()
			if m.ID == "brew" {
				label = locales.PkgDetailTap()
			}
			rows = append(rows, detailFactRow{key: "cat-origin", label: label, value: origin, tooltip: origin})
		}
		if info.License != "" {
			rows = append(rows, detailFactRow{key: "cat-license", label: locales.PkgDetailLicense(), value: info.License})
		}
		if info.Size != "" {
			rows = append(rows, detailFactRow{key: "cat-size", label: locales.PkgSize(), value: info.Size})
		}
		if info.KegOnly {
			rows = append(rows, detailFactRow{key: "cat-keg", label: locales.PkgDetailKegOnlyLabel(), value: locales.PkgDetailKegOnly(), plain: true})
		}
		if info.Homepage != "" {
			home := info.Homepage
			rows = append(rows, detailFactRow{
				key:     "cat-homepage",
				label:   locales.PkgDetailHomepage(),
				value:   home,
				tooltip: home,
				end: func() {
					iconButton("external-link", locales.PkgDetailHomepage()).OnClick(func() { c.OpenURL(home) })
				},
			})
		}
		if len(rows) > 0 {
			detailSection(locales.PkgDetailMetadata())
			detailFactsCard(rows)
		}
		if hasInfo {
			catalogTagSection(locales.PkgDetailDeps(), info.DependsOn, pal.Muted, pal.MonoText)
			catalogTagSection(locales.PkgDetailBuildDeps(), info.BuildDeps, pal.Muted, pal.MonoText)
			catalogTagSection(locales.PkgDetailConflicts(), info.Conflicts, pal.WarningSoft, pal.WarningText)
			if len(info.Artifacts) > 0 {
				detailSection(locales.PkgDetailArtifacts())
				ui.Column().Style(style.Margin(0, 16, 6, 16), style.Radius(9), style.Overflow(style.Clip), style.BorderWidth(1), style.BorderColor(pal.Line)).Children(func() {
					for i, art := range info.Artifacts {
						row := ui.Row().Key("cat-art-"+strconv.Itoa(i)).Style(style.Padding(7, 12), style.Gap(10), style.Align(style.Center))
						if i < len(info.Artifacts)-1 {
							row.Style(style.BorderWidth(0, 0, 1, 0), style.BorderColor(pal.Line))
						}
						row.Children(func() {
							ui.Icon(Icon("file-text")).Style(style.Width(14), style.Height(14), style.NoShrink(true), style.TextColor(pal.TextFaint))
							ui.Text(tilde(art, a.Home)).Style(style.Font(FontMono), style.FontSize(11.5), style.Grow(1), style.MinWidth(0)).Selectable()
						})
					}
				})
			}
			if info.Caveats != "" {
				detailSection(locales.PkgDetailCaveats())
				ui.Column().Style(style.Margin(0, 16, 12, 16), style.Padding(10, 12), style.Radius(9), style.Background(pal.Subtle), style.BorderWidth(1), style.BorderColor(pal.Line)).Children(func() {
					ui.Text(info.Caveats).Style(style.Font(FontMono), style.FontSize(11.5), style.TextColor(style.Palette.Text)).Selectable()
				})
			}
		}
	})
}

func catalogTagSection(title string, items []string, bg, fg style.Color) {
	if len(items) == 0 {
		return
	}
	detailSection(title + " · " + strconv.Itoa(len(items)))
	ui.Row().Style(style.Padding(2, 16, 8, 16), style.Gap(6), style.Wrap(true)).Children(func() {
		for _, item := range items {
			ui.Box().Style(style.Padding(3, 8), style.Radius(6), style.Background(bg)).Children(func() {
				ui.Text(item).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(fg), style.SingleLine(true))
			})
		}
	})
}
