package ui

import (
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/locales"
)

func (a *App) packageDetailView(m inventory.PackageManager, pkg inventory.SystemPackage, dependents []string) {
	a.packageDetailViewWithClose(m, pkg, dependents, func() {
		a.pkg.detailKey = ""
		a.Notify()
	})
}

func (a *App) packageDetailViewWithClose(m inventory.PackageManager, pkg inventory.SystemPackage, dependents []string, onClose func()) {
	c := ui.Current()
	if a.pkg.detailTab < 0 || a.pkg.detailTab > 2 {
		a.pkg.detailTab = 0
	}
	detailTabSig := boundSignal(
		func() int { a.readGeneral(); return a.pkg.detailTab },
		func(v int) { a.pkg.detailTab = v; a.Notify() },
	)
	detailFrame(a.pkg.detailTab, false, func() {
		ui.Column().Style(s.Gap(10), s.Padding(14, 16, 12, 16)).Children(func() {
			ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
				a.packageTechTile(m, pkg, 30)
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(4)).Children(func() {
					ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Wrap(true)).Children(func() {
						ui.Text(pkg.Name).Style(s.Font(FontMono), s.FontSize(15), s.FontWeight(600))
						if pkg.Kind != "" {
							aiTag(pkg.Kind, pal.Muted, pal.MonoText)
						}
						if pkg.KegOnly {
							aiTag("keg-only", pal.WarningSoft, pal.WarningText)
						}
					})
					verLine := pkg.Version
					if pkg.Available != "" {
						verLine += " → " + pkg.Available
					}
					if verLine != "" {
						ui.Text(verLine).Style(s.Font(FontMono), s.FontSize(11.5), s.TextColor(pal.TextFaint))
					}
				})
				iconButton("x", locales.PkgDetailClose()).OnClick(onClose)
			})
			one := []inventory.SystemPackage{pkg}
			upgrade, canUpgrade := a.packagePlan(ops.PackageUpgrade, m, one)
			canUpgrade = canUpgrade && pkg.Available != ""
			remove, canRemove := a.packagePlan(ops.PackageUninstall, m, one)
			canRemove = canRemove && removable(pkg)
			hasCopy := pkg.Path != ""
			hasFolder := pkg.Path != "" && a.Shell != nil
			hasSite := pkg.Homepage != ""
			if canUpgrade || hasCopy || hasFolder || hasSite || canRemove {
				ui.Row().Style(s.Gap(6), s.Wrap(true), s.Align(s.Center)).Children(func() {
					if canUpgrade {
						label := locales.PkgDetailUpgrade(pkg.Available)
						if m.ID == "pacman" {
							label = locales.PkgUpgradeSystem()
						}
						ui.PrimaryButton(label).Key("pkg-detail-upgrade").Style(s.Height(controlHeight)).OnClick(func() { a.Propose(upgrade) })
					}
					if hasCopy {
						kubeIconAction("copy", locales.CopyPath()).OnClick(func() {
							c.WriteClipboard(pkg.Path)
							c.Toast(locales.PathCopied())
						})
					}
					if hasFolder {
						kubeIconAction("folder-open", locales.PkgDetailOpenFolder()).OnClick(func() {
							a.Shell.ShowItemInFolder(pkg.Path)
						})
					}
					if hasSite {
						kubeIconAction("external-link", locales.PkgDetailHomepage()).OnClick(func() {
							c.OpenURL(pkg.Homepage)
						})
					}
					if canRemove {
						if canUpgrade || hasCopy || hasFolder || hasSite {
							ui.Box().Style(s.Grow(1))
						}
						kubeDangerIconAction("trash-2", locales.RemoveEllipsis()).OnClick(func() {
							a.Propose(remove)
						})
					}
				})
			}
			segments("pkg-detail-tabs", detailTabSig, []segment{
				{locales.PkgDetailOverview(), ""},
				{locales.PkgDetailDeps(), strconv.Itoa(len(pkg.Dependencies))},
				{locales.PkgDetailUsedBy(), strconv.Itoa(len(dependents))},
			})
		})
	}, func() {
		switch a.pkg.detailTab {
		case 0:
			a.packageDetailOverview(m, pkg, dependents)
		case 1:
			a.packageDetailRelationList(m, pkg.Dependencies, locales.PkgDetailNoDeps())
		case 2:
			a.packageDetailRelationList(m, dependents, locales.PkgDetailNoDependents())
		}
	})
}

func (a *App) packageDetailOverview(m inventory.PackageManager, pkg inventory.SystemPackage, dependents []string) {
	c := ui.Current()
	if pkg.Description != "" {
		detailSection(locales.PkgDetailDescription())
		ui.Text(pkg.Description).Style(s.FontSize(12.5), s.Padding(2, 16, 10, 16)).Selectable()
	}
	if pkg.Dependency {
		ui.Column().Style(s.Padding(4, 16, 8, 16)).Children(func() {
			toolNote(locales.PkgDetailNotRemovable())
		})
	}
	var rows []detailFactRow
	if size, hasSize := a.Sizes.Size(pkg); hasSize {
		rows = append(rows, detailFactRow{key: "meta-size", label: locales.PkgDiskCard(), value: formatUsage(size)})
	}
	if m.ReasonsKnown {
		reason, _ := packageReason(m, pkg, dependents)
		rows = append(rows, detailFactRow{key: "meta-reason", label: locales.PkgStatus(), value: reason, plain: true})
	}
	if pkg.Tap != "" {
		tap := pkg.Tap
		rows = append(rows, detailFactRow{key: "meta-tap", label: locales.PkgDetailTap(), value: tap, tooltip: tap})
	}
	if pkg.License != "" {
		rows = append(rows, detailFactRow{key: "meta-license", label: locales.PkgDetailLicense(), value: pkg.License})
	}
	if pkg.KegOnly {
		rows = append(rows, detailFactRow{key: "meta-keg", label: locales.PkgDetailKegOnlyLabel(), value: locales.PkgDetailKegOnly(), plain: true})
	}
	if pkg.Reference != "" {
		ref := strings.TrimSpace(pkg.Scope + " " + pkg.Reference)
		rows = append(rows, detailFactRow{key: "meta-ref", label: locales.PkgDetailRefLabel(), value: ref, tooltip: ref})
	}
	if pkg.Path != "" {
		p := pkg.Path
		rows = append(rows, detailFactRow{
			key:     "meta-path",
			label:   locales.PkgDetailPath(),
			value:   tilde(p, a.Home),
			tooltip: p,
			end:     func() { a.pathActions("pkg-detail-path", p) },
		})
	}
	if pkg.Homepage != "" {
		home := pkg.Homepage
		rows = append(rows, detailFactRow{
			key:     "meta-homepage",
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
	if len(pkg.Artifacts) > 0 {
		detailSection(locales.PkgDetailArtifacts())
		ui.Column().Style(s.Margin(0, 16, 6, 16), s.Radius(9), s.Overflow(s.Clip), s.BorderWidth(1), s.BorderColor(pal.Line)).Children(func() {
			for i, art := range pkg.Artifacts {
				artPath := art
				row := ui.Row().Key("art-"+strconv.Itoa(i)).Style(s.Padding(7, 12), s.Gap(10), s.Align(s.Center))
				if i < len(pkg.Artifacts)-1 {
					row.Style(s.BorderWidth(0, 0, 1, 0), s.BorderColor(pal.Line))
				}
				row.Children(func() {
					ui.Icon(Icon("file-text")).Style(s.Width(14), s.Height(14), s.NoShrink(true), s.TextColor(pal.TextFaint))
					ui.Text(tilde(artPath, a.Home)).Style(s.Font(FontMono), s.FontSize(11.5), s.Grow(1), s.MinWidth(0)).Selectable().Tooltip(artPath)
					a.pathActions("pkg-art-"+strconv.Itoa(i), artPath)
				})
			}
		})
	}
	if tools := packageTools(a.Snapshot, m.ID, pkg); len(tools) > 0 {
		detailSection(locales.PkgDetailRelatedTools())
		ui.Column().Style(s.Margin(0, 16, 6, 16), s.Radius(9), s.Overflow(s.Clip), s.BorderWidth(1), s.BorderColor(pal.Line)).Children(func() {
			for i, tool := range tools {
				row := ui.Row().Key("tool-"+strconv.Itoa(i)).Style(s.Padding(7, 12), s.Gap(10), s.Align(s.Center))
				if i < len(tools)-1 {
					row.Style(s.BorderWidth(0, 0, 1, 0), s.BorderColor(pal.Line))
				}
				row.Children(func() {
					ui.Icon(Icon("terminal")).Style(s.Width(14), s.Height(14), s.NoShrink(true), s.TextColor(pal.TextFaint))
					ui.Text(tool).Style(s.FontSize(12), s.Grow(1), s.MinWidth(0))
				})
			}
		})
	}
}

func (a *App) packageDetailRelationList(m inventory.PackageManager, names []string, empty string) {
	if len(names) == 0 {
		cardNote(empty)
		return
	}
	byName := make(map[string]inventory.SystemPackage, len(m.Packages))
	for _, p := range m.Packages {
		if _, exists := byName[p.Name]; !exists {
			byName[p.Name] = p
		}
	}
	ui.Column().Style(s.Padding(8, 12), s.Gap(2)).Children(func() {
		for _, name := range names {
			target, found := byName[name]
			if found {
				targetKey := packageKey(target)
				row := ui.ButtonBase().Key("rel-"+name).Style(s.Padding(8, 10), s.Radius(8), s.Align(s.Center), s.Gap(10), s.Hover(s.Background(pal.RowHover)), colorFade).Label(name).OnClick(func() {
					if a.pkg.view == pkgViewInstall {
						a.pkg.view = pkgViewPackages
						a.packageTab = 0
						a.packageFilter = ""
					}
					a.pkg.detailKey = targetKey
					a.pkg.detailTab = 0
					a.NotifyScan()
				})
				row.Children(func() {
					a.packageTechTile(m, target, 22)
					ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
						clipped(target.Name).Style(s.Font(FontMono), s.FontSize(12.5))
						if target.Version != "" {
							clipped(target.Version).Style(s.FontSize(10.5), s.TextColor(pal.TextFaint))
						}
					})
					if target.Kind != "" {
						aiTag(target.Kind, pal.Muted, pal.MonoText)
					}
					ui.Icon(Icon("chevron-right")).Style(s.Width(13), s.Height(13), s.TextColor(pal.TextFaint))
				})
			} else {
				ui.Row().Key("rel-ext-"+name).Style(s.Padding(8, 10), s.Align(s.Center)).Children(func() {
					clipped(name).Style(s.Font(FontMono), s.FontSize(12.5), s.TextColor(s.Palette.TextMuted))
				})
			}
		}
	})
}
