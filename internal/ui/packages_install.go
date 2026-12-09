package ui

import (
	"cmp"
	"strconv"
	"strings"
	"time"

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
		return
	}
	s.searchDetailKey = key
	a.cancelPackageInfo()
	s.searchInfoErr = ""
	if isInst || a.InspectPackage == nil {
		return
	}
	cacheKey := m.Path + "\x00" + key
	if _, ok := s.searchInfoCache[cacheKey]; ok {
		return
	}
	seq := s.searchInfoSeq
	s.searchInfoLoad = cacheKey
	s.searchInfoStop = a.InspectPackage(m, res, func(info pkgmgr.PackageInfo, err error) {
		if s.searchInfoSeq != seq {
			return
		}
		s.searchInfoLoad = ""
		s.searchInfoStop = nil
		if err != nil {
			s.searchInfoErr = err.Error()
			return
		}
		if s.searchInfoCache == nil {
			s.searchInfoCache = map[string]pkgmgr.PackageInfo{}
		}
		s.searchInfoCache[cacheKey] = info
		s.searchInfoErr = ""
	})
}

func (a *App) packagesInstallView(c *ui.Context, m inventory.PackageManager) {
	s := &a.pkg
	t := c.Theme()
	pal := Colors(t)

	if !pkgmgr.CanSearch(m.ID) || !ops.PackageManaged(m.ID) {
		toolNote(c, locales.PkgSearchUnsupported(m.Name))
		return
	}

	kindArgFor := func(kind int) string {
		if m.ID != "brew" {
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

	runSearch := func() {
		q := strings.TrimSpace(s.searchQuery)
		if q == "" || a.SearchPackages == nil {
			return
		}
		kindArg := kindArgFor(s.searchKind)
		a.cancelPackageSearch()
		seq := s.searchSeq
		s.searchLoading = true
		s.searchErr = ""
		s.searchLastQuery = q
		s.searchLastKind = kindArg
		s.searchLastPath = m.Path
		s.searchStop = a.SearchPackages(m, q, kindArg, func(results []pkgmgr.SearchResult, err error) {
			if s.searchSeq != seq {
				return
			}
			s.searchLoading = false
			s.searchStop = nil
			if err != nil {
				s.searchErr = err.Error()
				s.searchResults = nil
				return
			}
			s.searchErr = ""
			s.searchResults = results
		})
	}

	toolbar := ui.Row(c).Gap(8).AlignItems(ui.Center).Shrink(0)
	if narrow(c) {
		toolbar.Wrap()
	}
	toolbar.Children(func() {
		ui.TextInput(c.Key("pkg-catalog-query"), &s.searchQuery).
			Bind(&a.filterField).
			Placeholder(locales.PkgSearchPlaceholder(m.Name)).
			Height(controlHeight).Grow(1).MinWidth(180).
			OnSubmit(runSearch)
		if m.ID == "brew" {
			prevKind := s.searchKind
			segments(c, "pkg-catalog-kind", &s.searchKind, []segment{
				{locales.TabAll(), ""},
				{locales.PkgKindFormulae(), ""},
				{locales.PkgKindCasks(), ""},
			})
			if s.searchKind != prevKind && strings.TrimSpace(s.searchQuery) != "" {
				runSearch()
			}
		}
		ui.PrimaryButton(c.Key("pkg-catalog-search"), locales.PkgSearchButton()).
			Height(controlHeight).
			Disabled(s.searchLoading || strings.TrimSpace(s.searchQuery) == "" || a.SearchPackages == nil).
			OnClick(runSearch)
	})

	hasResults := !s.searchLoading && s.searchErr == "" && s.searchLastQuery != "" && s.searchLastPath == m.Path && len(s.searchResults) > 0
	if hasResults {
		ui.Column(c).Grow(1).MinHeight(0).Gap(10).Children(func() {
			a.packagesSearchResultsTable(c, m, s.searchResults)
			ui.Box(c).Shrink(0).Children(func() {
				toolNote(c, locales.PkgSearchFooter())
			})
		})
		return
	}

	ui.Scroll(c).Grow(1).MinHeight(0).Children(func() {
		ui.Column(c).Gap(12).Children(func() {
			switch {
			case s.searchLoading:
				tableSkeleton(c, locales.PkgSearchSearching(m.Name))
			case s.searchErr != "":
				warningRow(c, s.searchErr)
			case s.searchLastQuery == "" || s.searchLastPath != m.Path:
				ui.Row(c).Gap(10).Padding(14, 16).Radius(12).AlignItems(ui.Center).Background(t.Background).BorderWidth(1).BorderColor(pal.Divider).Children(func() {
					ui.Icon(c, Icon("search")).Size(16, 16).Shrink(0).TextColor(t.TextMuted)
					ui.Text(c, locales.PkgSearchIdle()).FontSize(12.5).TextColor(t.TextMuted).Grow(1).MinWidth(0).Wrap()
				})
			default:
				listCard(c, m.Name, "0", func() {
					cardNote(c, locales.PkgSearchEmpty(s.searchLastQuery))
				})
			}
			toolNote(c, locales.PkgSearchFooter())
		})
	})
}

func (a *App) packagesSearchResultsTable(c *ui.Context, m inventory.PackageManager, results []pkgmgr.SearchResult) {
	s := &a.pkg
	pal := Colors(c.Theme())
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

	workloadPanes(c, func() {
		ui.Row(c).Gap(12).Padding(9, 16).AlignItems(ui.Center).Background(c.Theme().Background).
			BorderWidth(0, 0, 1, 0).BorderColor(pal.Line).Children(func() {
			nameHead := ui.Text(c, locales.PkgPackage()).FontSize(11.5).FontWeight(600).TextColor(pal.TextFaint).SingleLine()
			if compact {
				nameHead.Grow(1).MinWidth(0)
			} else {
				nameHead.Width(nameWidth(c)).Shrink(0)
				ui.Text(c, locales.PkgKind()).Width(64).Shrink(0).FontSize(11.5).FontWeight(600).TextColor(pal.TextFaint).SingleLine()
				ui.Text(c, locales.PkgSearchColDesc()).Grow(1).MinWidth(0).FontSize(11.5).FontWeight(600).TextColor(pal.TextFaint).SingleLine()
				ui.Box(c).Width(rowControlHeight).Shrink(0)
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
			line := ui.Row(c.Key("pkg-search-"+strconv.Itoa(i)+"-"+res.Name+"-"+res.Kind)).Gap(12).Padding(0, 16).MinHeight(44).
				AlignItems(ui.Stretch).BorderWidth(0, 0, 1, 0).BorderColor(pal.Line)
			line.Children(func() {
				row := ui.ButtonBase(c.Key("row")).Row().Grow(1).MinWidth(0).Padding(10, 0).Gap(12).
					AlignItems(ui.Center).Justify(ui.Start).Label(res.Name).OnClick(func() {
					a.selectSearchResult(m, res, isInst)
				})
				bg := c.Theme().Background.Alpha(0)
				switch {
				case isDetail:
					bg = pal.ActiveRow
				case line.Hovered() || row.Hovered():
					bg = pal.RowHover
				}
				line.Background(line.AnimateColor("bg", bg, ui.Animation{Duration: 120 * time.Millisecond}))
				row.Children(func() {
					nameRow := ui.Row(c).Gap(10).AlignItems(ui.Center).MinWidth(0)
					if compact {
						nameRow.Grow(1)
					} else {
						nameRow.Width(nameWidth(c)).Shrink(0)
					}
					nameRow.Children(func() {
						tilePkg := installedPkg
						if !isInst {
							tilePkg = inventory.SystemPackage{Name: res.Name, Kind: res.Kind, Origin: res.Origin}
						}
						a.packageTechTile(c, m, tilePkg, 26)
						ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
							clippedTip(c, res.Name, FontMono, 12, 0)
							ver := res.Version
							if res.Origin != "" {
								if ver != "" {
									ver += " · " + res.Origin
								} else {
									ver = res.Origin
								}
							}
							if ver != "" {
								clipped(c, ver).FontSize(10.5).TextColor(pal.TextFaint)
							}
						})
					})
					if compact {
						if isInst {
							ui.Box(c).Size(7, 7).Radius(4).Shrink(0).Background(c.Theme().Success)
						}
						return
					}
					ui.Text(c, res.Kind).Width(64).Shrink(0).Font(FontMono).FontSize(10.5).TextColor(pal.MonoText).SingleLine()
					ui.Column(c).Grow(1).MinWidth(0).Children(func() {
						if res.Description != "" {
							clipped(c, res.Description).FontSize(11.5).TextColor(c.Theme().TextMuted)
						}
					})
					if isInst {
						chip(c, c.Theme().Success, pal.SuccessSoft, pal.SuccessText, locales.PkgSearchInstalled())
					}
				})
				if !compact && !isInst && canInstall {
					ui.Row(c).Width(rowControlHeight).AlignItems(ui.Center).Justify(ui.End).Shrink(0).Children(func() {
						iconButton(c.Key("install"), "download", locales.PkgSearchInstall()).OnClick(func() {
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
		}
		if installedPkg, isInst := findInstalled(res); isInst {
			dependents := packageDependents(m)
			a.packageDetailViewWithClose(c, m, installedPkg, dependents[installedPkg.Name], closeDetail)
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
		a.packageCatalogDetailView(c, m, res, installPlan, canInstall, closeDetail)
	})
}

func (a *App) packageCatalogDetailView(c *ui.Context, m inventory.PackageManager, res pkgmgr.SearchResult, installPlan ops.Plan, canInstall bool, onClose func()) {
	s := &a.pkg
	t := c.Theme()
	pal := Colors(t)
	cacheKey := m.Path + "\x00" + searchResultKey(res)
	info, hasInfo := s.searchInfoCache[cacheKey]
	loading := s.searchInfoLoad == cacheKey

	name := cmp.Or(info.Name, res.Name)
	kind := cmp.Or(info.Kind, res.Kind)
	version := cmp.Or(info.Version, res.Version)
	desc := cmp.Or(info.Description, res.Description)
	origin := cmp.Or(info.Origin, res.Origin)

	detailFrame(c, 0, false, func() {
		ui.Column(c).Gap(10).Padding(14, 16, 12, 16).Children(func() {
			ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
				tilePkg := inventory.SystemPackage{Name: name, Kind: kind, Origin: origin}
				a.packageTechTile(c, m, tilePkg, 30)
				ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
					ui.Row(c).Gap(6).AlignItems(ui.Center).Wrap().Children(func() {
						ui.Text(c, name).Font(FontMono).FontSize(15).FontWeight(600)
						if kind != "" {
							aiTag(c, kind, pal.Muted, pal.MonoText)
						}
						if info.KegOnly {
							aiTag(c, "keg-only", pal.WarningSoft, pal.WarningText)
						}
						if info.Deprecated {
							aiTag(c, locales.PkgDetailDeprecated(), pal.WarningSoft, pal.WarningText)
						}
						if info.Disabled {
							aiTag(c, locales.PkgDetailDisabled(), pal.DangerSoft, pal.DangerText)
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
						ui.Text(c, verLine).Font(FontMono).FontSize(11.5).TextColor(pal.TextFaint)
					}
				})
				iconButton(c.Key("pkg-catalog-detail-close"), "x", locales.PkgDetailClose()).OnClick(onClose)
			})
			hasSite := info.Homepage != ""
			if canInstall || hasSite {
				ui.Row(c).Gap(6).Wrap().AlignItems(ui.Center).Children(func() {
					if canInstall {
						ui.PrimaryButton(c.Key("pkg-catalog-detail-install"), locales.PkgSearchInstall()).Height(controlHeight).OnClick(func() {
							a.Propose(installPlan)
						})
					}
					if hasSite {
						home := info.Homepage
						kubeIconAction(c.Key("pkg-catalog-detail-site"), "external-link", locales.PkgDetailHomepage()).OnClick(func() {
							c.OpenURL(home)
						})
					}
				})
			}
		})
	}, func() {
		if desc != "" {
			detailSection(c, locales.PkgDetailDescription())
			ui.Text(c, desc).FontSize(12.5).Wrap().Selectable().Padding(2, 16, 10, 16)
		}
		if loading {
			ui.Row(c).Padding(6, 16, 10, 16).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Spinner(c).Size(13, 13).TextColor(t.TextMuted)
				ui.Text(c, locales.PkgDetailLoading()).FontSize(12).TextColor(t.TextMuted)
			})
		} else if s.searchInfoErr != "" {
			ui.Column(c).Padding(4, 16, 8, 16).Children(func() {
				warningRow(c, s.searchInfoErr)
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
					iconButton(c.Key("cat-open-home"), "external-link", locales.PkgDetailHomepage()).OnClick(func() { c.OpenURL(home) })
				},
			})
		}
		if len(rows) > 0 {
			detailSection(c, locales.PkgDetailMetadata())
			detailFactsCard(c, rows)
		}
		if hasInfo {
			catalogTagSection(c, locales.PkgDetailDeps(), info.DependsOn, pal.Muted, pal.MonoText)
			catalogTagSection(c, locales.PkgDetailBuildDeps(), info.BuildDeps, pal.Muted, pal.MonoText)
			catalogTagSection(c, locales.PkgDetailConflicts(), info.Conflicts, pal.WarningSoft, pal.WarningText)
			if len(info.Artifacts) > 0 {
				detailSection(c, locales.PkgDetailArtifacts())
				ui.Column(c).Margin(0, 16, 6, 16).Radius(9).Clip().BorderWidth(1).BorderColor(pal.Line).Children(func() {
					for i, art := range info.Artifacts {
						row := ui.Row(c.Key("cat-art-"+strconv.Itoa(i))).Padding(7, 12).Gap(10).AlignItems(ui.Center)
						if i < len(info.Artifacts)-1 {
							row.BorderWidth(0, 0, 1, 0).BorderColor(pal.Line)
						}
						row.Children(func() {
							ui.Icon(c, Icon("file-text")).Size(14, 14).Shrink(0).TextColor(pal.TextFaint)
							ui.Text(c, tilde(art, a.Home)).Font(FontMono).FontSize(11.5).Grow(1).MinWidth(0).Wrap().Selectable()
						})
					}
				})
			}
			if info.Caveats != "" {
				detailSection(c, locales.PkgDetailCaveats())
				ui.Column(c).Margin(0, 16, 12, 16).Padding(10, 12).Radius(9).Background(pal.Subtle).BorderWidth(1).BorderColor(pal.Line).Children(func() {
					ui.Text(c, info.Caveats).Font(FontMono).FontSize(11.5).TextColor(t.Text).Wrap().Selectable()
				})
			}
		}
	})
}

func catalogTagSection(c *ui.Context, title string, items []string, bg, fg ui.Color) {
	if len(items) == 0 {
		return
	}
	detailSection(c, title+" · "+strconv.Itoa(len(items)))
	ui.Row(c).Padding(2, 16, 8, 16).Gap(6).Wrap().Children(func() {
		for _, item := range items {
			ui.Box(c).Padding(3, 8).Radius(6).Background(bg).Children(func() {
				ui.Text(c, item).Font(FontMono).FontSize(11).TextColor(fg).SingleLine()
			})
		}
	})
}
