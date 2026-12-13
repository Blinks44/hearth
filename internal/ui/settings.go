package ui

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/aiquota"
	"github.com/Blinks44/hearth/internal/issues"
	"github.com/Blinks44/hearth/locales"
	"github.com/Blinks44/hearth/resources"
)

const (
	settingsTabGeneral  = 0
	settingsTabTray     = 1
	settingsTabProjects = 2
	settingsTabDomains  = 3
	settingsTabData     = 4

	settingsContentMaxW = 760
	settingsGeneralMaxW = 1040
	settingsSelectWidth = 188
)

var (
	autoScanChoices       = []int{0, 5, 15, 30, 60}
	cmdTimeoutChoices     = []int{5, 15, 30}
	pkgTimeoutChoices     = []int{30, 60, 120}
	globalShortcutChoices = []string{"", "Alt+CmdOrCtrl+H", "Alt+CmdOrCtrl+Shift+H", "CmdOrCtrl+Shift+H"}
)

func (a *App) syncStorageUsage() {
	if a.router.Path() != settings.path {
		a.storageUsageRequested = false
		return
	}
	if a.storageUsageRequested || a.StorageUsageLoading || a.RefreshStorageUsage == nil {
		return
	}
	a.storageUsageRequested = true
	a.RefreshStorageUsage()
}

func hotkeyDisplayLabel(acc string) string {
	switch acc {
	case "":
		return locales.SettingsHotkeyOff()
	case "Alt+CmdOrCtrl+H":
		return ui.ShortcutText(ui.Alt|ui.Cmd, ui.KeyH)
	case "Alt+CmdOrCtrl+Shift+H":
		return ui.ShortcutText(ui.Alt|ui.Cmd|ui.Shift, ui.KeyH)
	case "CmdOrCtrl+Shift+H":
		return ui.ShortcutText(ui.Cmd|ui.Shift, ui.KeyH)
	default:
		return strings.ReplaceAll(acc, "CmdOrCtrl", "Ctrl")
	}
}

// languageTags are the catalogs of locales/, in the order the language
// menu lists them by languageNames, each in its own language.
var (
	languageTags  = []string{"en", "de", "es", "fr", "ru", "zh-Hans"}
	languageNames = []string{"English", "Deutsch", "Español", "Français", "Русский", "中文（简体）"}
	// machineTranslated are the languages an AI translated without a
	// native speaker's review.
	machineTranslated = map[string]bool{"de": true, "es": true, "fr": true, "zh-Hans": true}
)

func (a *App) settingsPage(c *ui.Context) {
	if a.settingsTab < settingsTabGeneral || a.settingsTab > settingsTabData {
		a.settingsTab = settingsTabGeneral
	}
	maxW := float32(settingsContentMaxW)
	if a.settingsTab == settingsTabGeneral {
		maxW = settingsGeneralMaxW
	}
	ui.Column(c).Fill().Children(func() {
		a.header(c, locales.SettingsTitle(), locales.SettingsLocal())
		ui.Column(c).Shrink(0).Padding(20, 28, 10, 28).Children(func() {
			ui.Column(c).MaxWidth(maxW).Children(func() {
				a.settingsTabBar(c)
			})
		})
		a.canvasScroll(c, "settings-scroll", func() {
			ui.Column(c).Padding(4, 28, 32, 28).Gap(20).Children(func() {
				ui.Column(c).MaxWidth(maxW).Gap(20).Children(func() {
					switch a.settingsTab {
					case settingsTabGeneral:
						a.settingsGeneralTab(c)
					case settingsTabTray:
						a.settingsTrayTab(c)
					case settingsTabProjects:
						a.settingsProjectsTab(c)
					case settingsTabDomains:
						a.settingsDomainsTab(c)
					case settingsTabData:
						a.settingsDataTab(c)
					}
				})
			})
		})
	})
	a.licensesDialog(c)
}

func (a *App) settingsTabBar(c *ui.Context) {
	t := c.Theme()
	pal := Colors(t)
	tabs := []struct {
		label string
		icon  string
		dot   bool
	}{
		{label: locales.SettingsTabGeneral(), icon: "sliders-horizontal"},
		{label: settingsTabTrayLabel(), icon: "layers"},
		{label: locales.SettingsTabProjects(), icon: "folder-git-2"},
		{label: locales.SettingsTabDomains(), icon: "globe"},
		{label: locales.SettingsTabData(), icon: "hard-drive", dot: a.AppUpdateAvailable != ""},
	}
	ui.Row(c).Children(func() {
		seg := ui.SegmentedBase(c.Key("settings-tabs"), &a.settingsTab, len(tabs))
		seg.Track.Gap(2).Padding(3).Radius(10).Background(pal.Muted).Children(func() {
			var activeEl ui.Element
			hasActive := false
			for i, tab := range tabs {
				s := seg.Segment(i).Gap(6).Padding(6, 12).Radius(7).AlignItems(ui.Center).Label(tab.label)
				textColor := t.TextMuted
				iconColor := pal.TextFaint
				if i == a.settingsTab {
					activeEl = s
					hasActive = true
					if !canSlideIndicator(seg.Track, s) {
						s.Background(t.Background).Shadow(0, 1, 2, 0, t.Text.Alpha(0.1))
					}
					textColor = t.Text
					iconColor = t.Text
				} else if s.Hovered() {
					textColor = t.Text
					iconColor = t.TextMuted
				}
				s.Children(func() {
					ui.Icon(c, Icon(tab.icon)).Size(13.5, 13.5).TextColor(iconColor).Shrink(0)
					ui.Text(c, tab.label).FontSize(12.5).TextColor(textColor).SingleLine()
					if tab.dot {
						ui.Box(c).Size(6, 6).Radius(3).Background(Accent).Shrink(0)
					}
				})
			}
			if hasActive {
				slidingIndicator(c, "settings-tabs", seg.Track, activeEl, 0, func(pill ui.Element) {
					pill.Radius(7).Background(t.Background).Shadow(0, 1, 2, 0, t.Text.Alpha(0.1))
				})
			}
		})
	})
}

// settingsCardBuilder renders cleanly separated rows inside a rounded Settings
// section card, automatically omitting the top divider on the first row and
// keeping consistent 16px horizontal padding so controls align on one rail.
type settingsCardBuilder struct {
	rows int
}

func settingsSection(c *ui.Context, key any, title, count string, end func(), body func(b *settingsCardBuilder)) {
	t := c.Theme()
	pal := Colors(t)
	ui.Column(c.Key(key)).Gap(8).Children(func() {
		ui.Row(c).Padding(0, 16).Gap(8).MinHeight(24).AlignItems(ui.Center).Children(func() {
			ui.Text(c, title).FontSize(12.5).FontWeight(600).TextColor(t.TextMuted).SingleLine()
			if count != "" {
				ui.Text(c, count).FontSize(12).TextColor(pal.TextFaint).SingleLine()
			}
			ui.Box(c).Grow(1).MinWidth(0).Height(1)
			if end != nil {
				end()
			}
		})
		ui.Column(c).Radius(12).Clip().Background(t.Background).BorderWidth(1).BorderColor(pal.Divider).Children(func() {
			b := &settingsCardBuilder{}
			body(b)
		})
	})
}

func settingsHeaderLink(c *ui.Context, key, label string, onClick func()) {
	pal := Colors(c.Theme())
	btn := ui.ButtonBase(c.Key(key)).Padding(3, 8).Radius(6).Shrink(0).Label(label).OnClick(onClick)
	if btn.Hovered() {
		btn.Background(pal.AccentSoft)
	}
	btn.Children(func() {
		ui.Text(c, label).FontSize(12).FontWeight(500).TextColor(pal.AccentInk).SingleLine()
	})
}

func settingsHeaderAction(c *ui.Context, key, label string, onClick func()) {
	t := c.Theme()
	pal := Colors(t)
	btn := ui.ButtonBase(c.Key(key)).Padding(3, 8).Radius(6).Shrink(0).Label(label).OnClick(onClick)
	fg := t.TextMuted
	if btn.Hovered() {
		btn.Background(pal.Subtle)
		fg = t.Text
	}
	btn.Children(func() {
		ui.Text(c, label).FontSize(12).FontWeight(500).TextColor(fg).SingleLine()
	})
}

func (b *settingsCardBuilder) row(c *ui.Context, key any, title, hint string, end func()) {
	b.rowWithIcon(c, key, "", title, hint, end)
}

func (b *settingsCardBuilder) rowWithIcon(c *ui.Context, key any, iconName, title, hint string, end func()) {
	rowCtx := c
	if key != nil {
		rowCtx = c.Key(key)
	}
	first := b.rows == 0
	b.rows++
	r := ui.Row(rowCtx).MinHeight(50).Padding(10, 16).Gap(12).AlignItems(ui.Center)
	if !first {
		r.BorderWidth(1, 0, 0, 0).BorderColor(Colors(c.Theme()).Line)
	}
	r.Children(func() {
		if iconName != "" {
			entityTile(c, "lucide/"+iconName, 24)
		}
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			ui.Text(c, title).FontSize(13)
			if hint != "" {
				ui.Text(c, hint).FontSize(11.5).TextColor(Colors(c.Theme()).TextFaint)
			}
		})
		if end != nil {
			end()
		}
	})
}

func (b *settingsCardBuilder) navRow(c *ui.Context, key any, name, caption, actionLabel string, onClick func()) {
	t := c.Theme()
	pal := Colors(t)
	first := b.rows == 0
	b.rows++
	label := actionLabel
	if label == "" {
		label = name
	}
	btn := ui.ButtonBase(c.Key(key)).Row().Gap(12).MinHeight(50).Padding(10, 16).AlignItems(ui.Center).
		Label(label).Transition(colorFade).OnClick(onClick)
	if !first {
		btn.BorderWidth(1, 0, 0, 0).BorderColor(pal.Line)
	}
	chevColor := pal.TextFaint
	if btn.Hovered() {
		btn.Background(pal.Subtle)
		chevColor = t.Text
	}
	btn.Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			clipped(c, name).FontSize(13)
			if caption != "" {
				clipped(c, caption).FontSize(11.5).TextColor(pal.TextFaint)
			}
		})
		ui.Icon(c, Icon("chevron-right")).Size(14, 14).Shrink(0).TextColor(chevColor)
	})
}

func (a *App) settingsGeneralTab(c *ui.Context) {
	ui.Column(c.Key("settings-tab-general")).Gap(20).Children(func() {
		columns(c, 18, func() {
			settingsSection(c, "settings-sec-general", locales.SettingsGeneral(), "", nil, func(b *settingsCardBuilder) {
				hint := locales.SettingsLanguageHint()
				if machineTranslated[a.Locale] {
					hint = locales.SettingsLanguageMachine()
				}
				b.row(c, "settings-language-row", locales.SettingsLanguage(), hint, func() {
					lang := languageNames[0]
					for i, tag := range languageTags {
						if tag == a.Locale {
							lang = languageNames[i]
						}
					}
					styledSelect(c.Key("settings-language"), &lang, languageNames).Label(locales.SettingsChooseLanguage()).Width(settingsSelectWidth).OnChange(func() {
						for i, name := range languageNames {
							if name == lang {
								a.Locale = languageTags[i]
							}
						}
						a.SettingsNotice = "" // says it in the language it was shown in
						a.shownSettingsNotice = ""
						if a.OnLocale != nil {
							a.OnLocale(a.Locale)
						}
					})
				})
				b.row(c, "settings-theme-row", locales.SettingsTheme(), locales.SettingsThemeHint(), func() {
					values := []string{locales.SettingsSystem(), locales.SettingsLight(), locales.SettingsDark()}
					value := values[0]
					if a.ThemeMode == "light" {
						value = values[1]
					}
					if a.ThemeMode == "dark" {
						value = values[2]
					}
					styledSelect(c.Key("settings-theme"), &value, values).Label(locales.SettingsChooseTheme()).Width(settingsSelectWidth).OnChange(func() {
						a.ThemeMode = "system"
						if value == values[1] {
							a.ThemeMode = "light"
						}
						if value == values[2] {
							a.ThemeMode = "dark"
						}
						a.savePreferences()
					})
				})
				b.navRow(c, "settings-tour", locales.TourName(), locales.TourHint(), locales.TourStart(), a.StartWelcome)
				hotkeyHint := locales.SettingsHotkeySub()
				if a.GlobalShortcutError != "" {
					hotkeyHint = locales.SettingsHotkeyError(a.GlobalShortcutError)
				}
				b.row(c, "settings-hotkey-row", locales.SettingsHotkeyTitle(), hotkeyHint, func() {
					labels := make([]string, len(globalShortcutChoices))
					value := hotkeyDisplayLabel(a.GlobalShortcut)
					for i, acc := range globalShortcutChoices {
						labels[i] = hotkeyDisplayLabel(acc)
						if acc == a.GlobalShortcut {
							value = labels[i]
						}
					}
					if !slices.Contains(labels, value) {
						labels = append(labels, value)
					}
					styledSelect(c.Key("settings-hotkey"), &value, labels).Label(locales.SettingsHotkeyTitle()).Width(settingsSelectWidth).OnChange(func() {
						if idx := slices.Index(labels, value); idx >= 0 && idx < len(globalShortcutChoices) {
							a.GlobalShortcut = globalShortcutChoices[idx]
							a.GlobalShortcutError = ""
							a.savePreferences()
						}
					})
				})
				if a.StartHidden || a.DockerPromoHidden {
					b.row(c, "settings-reset-banners-row", locales.SettingsResetBanners(), locales.SettingsResetBannersHint(), func() {
						ui.Button(c.Key("settings-reset-banners"), locales.SettingsResetBannersAction()).
							Height(controlHeight).Shrink(0).OnClick(func() {
							a.StartHidden = false
							a.DockerPromoHidden = false
							a.savePreferences()
							a.notice = locales.SettingsResetBannersDone()
						})
					})
				}
			})

			a.scanAndTimeoutsCard(c)
			a.appsCard(c)
		}, func() {
			settingsSection(c, "settings-sec-network", locales.SettingsNetwork(), "", nil, func(b *settingsCardBuilder) {
				b.row(c, "settings-lists-row", locales.SettingsLists(), locales.SettingsListsHint(), func() {
					toggle(c, "settings-lists", &a.VersionLists).Label(locales.SettingsAllowLists()).OnChange(a.savePreferences)
				})
			})
			a.generalCacheSummaryCard(c)
			a.generalHiddenIssuesSummaryCard(c)
			a.generalProjectsSummaryCard(c)
		})
	})
}

func (a *App) scanAndTimeoutsCard(c *ui.Context) {
	settingsSection(c, "settings-sec-scan", locales.SettingsScanSection(), "", nil, func(b *settingsCardBuilder) {
		autoLabels := make([]string, len(autoScanChoices))
		autoValue := locales.SettingsAutoScanOff()
		if a.AutoScanMinutes > 0 {
			autoValue = locales.SettingsAutoScanMinutes(strconv.Itoa(a.AutoScanMinutes))
		}
		for i, mins := range autoScanChoices {
			if mins == 0 {
				autoLabels[i] = locales.SettingsAutoScanOff()
			} else {
				autoLabels[i] = locales.SettingsAutoScanMinutes(strconv.Itoa(mins))
			}
			if mins == a.AutoScanMinutes {
				autoValue = autoLabels[i]
			}
		}
		if !slices.Contains(autoLabels, autoValue) {
			autoLabels = append(autoLabels, autoValue)
		}
		b.row(c, "settings-autoscan-row", locales.SettingsAutoScanTitle(), locales.SettingsAutoScanSub(), func() {
			styledSelect(c.Key("settings-autoscan"), &autoValue, autoLabels).Label(locales.SettingsAutoScanTitle()).Width(settingsSelectWidth).OnChange(func() {
				if idx := slices.Index(autoLabels, autoValue); idx >= 0 && idx < len(autoScanChoices) {
					a.AutoScanMinutes = autoScanChoices[idx]
					a.savePreferences()
				}
			})
		})

		cmdSec := a.CommandTimeoutSec
		if cmdSec <= 0 {
			cmdSec = 15
		}
		cmdLabels := make([]string, len(cmdTimeoutChoices))
		cmdValue := locales.SettingsTimeoutSeconds(strconv.Itoa(cmdSec))
		for i, s := range cmdTimeoutChoices {
			cmdLabels[i] = locales.SettingsTimeoutSeconds(strconv.Itoa(s))
			if s == cmdSec {
				cmdValue = cmdLabels[i]
			}
		}
		if !slices.Contains(cmdLabels, cmdValue) {
			cmdLabels = append(cmdLabels, cmdValue)
		}
		b.row(c, "settings-cmd-timeout-row", locales.SettingsCmdTimeoutTitle(), locales.SettingsCmdTimeoutSub(), func() {
			styledSelect(c.Key("settings-cmd-timeout"), &cmdValue, cmdLabels).Label(locales.SettingsCmdTimeoutTitle()).Width(settingsSelectWidth).OnChange(func() {
				if idx := slices.Index(cmdLabels, cmdValue); idx >= 0 && idx < len(cmdTimeoutChoices) {
					a.CommandTimeoutSec = cmdTimeoutChoices[idx]
					a.savePreferences()
				}
			})
		})

		pkgSec := a.PackageTimeoutSec
		if pkgSec <= 0 {
			pkgSec = 60
		}
		pkgLabels := make([]string, len(pkgTimeoutChoices))
		pkgValue := locales.SettingsTimeoutSeconds(strconv.Itoa(pkgSec))
		for i, s := range pkgTimeoutChoices {
			pkgLabels[i] = locales.SettingsTimeoutSeconds(strconv.Itoa(s))
			if s == pkgSec {
				pkgValue = pkgLabels[i]
			}
		}
		if !slices.Contains(pkgLabels, pkgValue) {
			pkgLabels = append(pkgLabels, pkgValue)
		}
		b.row(c, "settings-pkg-timeout-row", locales.SettingsPkgTimeoutTitle(), locales.SettingsPkgTimeoutSub(), func() {
			styledSelect(c.Key("settings-pkg-timeout"), &pkgValue, pkgLabels).Label(locales.SettingsPkgTimeoutTitle()).Width(settingsSelectWidth).OnChange(func() {
				if idx := slices.Index(pkgLabels, pkgValue); idx >= 0 && idx < len(pkgTimeoutChoices) {
					a.PackageTimeoutSec = pkgTimeoutChoices[idx]
					a.savePreferences()
				}
			})
		})
	})
}

func (a *App) generalCacheSummaryCard(c *ui.Context) {
	title := locales.SettingsData()
	aside := ""
	if a.StorageUsage != nil {
		title = locales.SettingsCacheTotal(formatBytes(a.StorageUsage.TotalBytes()))
	} else if a.StorageUsageLoading {
		aside = locales.SettingsCacheSizeCalculating()
	}
	canOpen := a.canOpenFolder()
	settingsSection(c, "settings-sec-gen-cache", title, aside, nil, func(b *settingsCardBuilder) {
		cacheHint := tilde(a.CachePath, a.Home)
		if a.StorageUsage != nil {
			cacheHint = formatBytes(a.StorageUsage.CacheBytes) + " · " + cacheHint
		}
		b.row(c, "settings-gen-cache", locales.SettingsCache(), cacheHint, func() {
			ui.Row(c).Gap(4).Shrink(0).AlignItems(ui.Center).Children(func() {
				if a.CachePath != "" && canOpen {
					iconButton(c.Key("gen-open-cache"), "folder-open", locales.SettingsOpen()+" "+locales.SettingsCache()).
						OnClick(func() { a.openSettingsFolder(c, a.CachePath) })
				}
				iconButton(c.Key("gen-clear-cache"), "trash-2", locales.SettingsClear()).
					Disabled(a.ClearCache == nil || a.CacheBusy).OnClick(a.ClearCache)
			})
		})
		if a.DataDir != "" {
			dataHint := tilde(a.DataDir, a.Home)
			if a.StorageUsage != nil {
				dataHint = formatBytes(a.StorageUsage.DataBytes) + " · " + dataHint
			}
			b.row(c, "settings-gen-data-dir", locales.SettingsDataDir(), dataHint, func() {
				iconButton(c.Key("gen-open-data"), "folder-open", locales.SettingsOpen()+" "+locales.SettingsDataDir()).
					Disabled(!canOpen).OnClick(func() { a.openSettingsFolder(c, a.DataDir) })
			})
		}
	})
}

func (a *App) generalHiddenIssuesSummaryCard(c *ui.Context) {
	count := ""
	if len(a.Hidden) > 0 {
		count = strconv.Itoa(len(a.Hidden))
	}
	var end func()
	if len(a.Hidden) > 0 {
		end = func() {
			settingsHeaderAction(c, "settings-gen-hidden-restore-all", locales.ProblemsRestoreAll(), func() {
				a.problemsShowHidden = false
				a.setHidden(nil)
			})
		}
	}
	settingsSection(c, "settings-sec-gen-hidden", locales.SettingsHiddenIssues(), count, end, func(b *settingsCardBuilder) {
		if len(a.Hidden) == 0 {
			b.rowWithIcon(c, "settings-gen-hidden-empty", "eye-off", locales.SettingsNoHiddenIssues(), "", nil)
			return
		}
		limit := min(len(a.Hidden), 3)
		for _, key := range a.Hidden[:limit] {
			k := key
			title := staleIssueTitle(k, a.Home)
			b.rowWithIcon(c, "settings-gen-hidden:"+k, "triangle-alert", title, "", func() {
				ui.Button(c.Key("gen-restore:"+k), locales.ProblemsRestore()).Height(controlHeight).Shrink(0).OnClick(func() {
					a.unhideIssue(k)
				})
			})
		}
		if len(a.Hidden) > limit {
			b.navRow(c, "settings-gen-hidden-more", locales.SettingsProjectsManage(), "", locales.SettingsHiddenIssues(), func() {
				a.settingsTab = settingsTabProjects
			})
		}
	})
}

func (a *App) generalProjectsSummaryCard(c *ui.Context) {
	count := strconv.Itoa(len(a.Projects))
	settingsSection(c, "settings-sec-gen-projects", locales.SettingsProjects(), count, func() {
		settingsHeaderLink(c, "settings-gen-projects-manage", locales.SettingsProjectsManage(), func() {
			a.settingsTab = settingsTabProjects
		})
	}, func(b *settingsCardBuilder) {
		if len(a.Projects) == 0 {
			b.rowWithIcon(c, "settings-gen-projects-summary", "folder-git-2", locales.SettingsProjectHint(), "", nil)
			return
		}
		var names []string
		for _, p := range a.Projects[:min(len(a.Projects), 4)] {
			names = append(names, filepath.Base(p.Dir))
		}
		hint := strings.Join(names, ", ")
		if len(a.Projects) > 4 {
			hint += "…"
		}
		b.rowWithIcon(c, "settings-gen-projects-summary", "folder-git-2", locales.ProjectsCountLabel(len(a.Projects)), hint, nil)
	})
}

func (a *App) settingsTrayTab(c *ui.Context) {
	ui.Column(c.Key("settings-tab-tray")).Gap(20).Children(func() {
		settingsSection(c, "settings-sec-system", locales.SettingsSystemSection(), "", nil, func(b *settingsCardBuilder) {
			b.row(c, "settings-tray-row", settingsTrayLabel(), settingsTrayHint(), func() {
				toggle(c, "settings-tray", &a.TrayEnabled).Label(settingsTrayLabel()).OnChange(func() {
					if !a.TrayEnabled {
						a.ShowInDock = true
					}
					a.savePreferences()
				})
			})
			a.settingsDockRow(c, b)
			b.row(c, "settings-open-at-login-row", locales.SettingsOpenAtLogin(), locales.SettingsOpenAtLoginHint(), func() {
				toggle(c, "settings-open-at-login", &a.OpenAtLogin).Label(locales.SettingsOpenAtLogin()).
					Disabled(a.OnOpenAtLogin == nil).OnChange(func() {
					a.SettingsError = ""
					a.shownSettingsError = ""
					if err := a.OnOpenAtLogin(a.OpenAtLogin); err != nil {
						a.OpenAtLogin = !a.OpenAtLogin
						a.SettingsError = err.Error()
					}
				})
			})
		})

		a.trayPanelSettingsCard(c)
	})
}

func (a *App) settingsProjectsTab(c *ui.Context) {
	ui.Column(c.Key("settings-tab-projects")).Gap(20).Children(func() {
		count := ""
		if len(a.Projects) > 0 {
			count = strconv.Itoa(len(a.Projects))
		}
		settingsSection(c, "settings-sec-projects", locales.SettingsProjects(), count, func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				if a.FindProjects != nil {
					ui.Button(c.Key("settings-find-projects"), locales.FindProjects()).
						Height(controlHeight).OnClick(a.FindProjects)
				}
				ui.Button(c.Key("settings-add-folder"), locales.AddFolder()).
					Height(controlHeight).Disabled(a.ChooseFolder == nil).OnClick(a.ChooseFolder)
			})
		}, func(b *settingsCardBuilder) {
			if len(a.Projects) == 0 {
				b.rowWithIcon(c, "settings-projects-empty", "folder-git-2", locales.SettingsProjectHint(), "", nil)
				return
			}
			for i, p := range a.Projects {
				proj := p
				dir := proj.Dir
				b.rows++
				projectRow(c, projectRowSpec{
					key:            dir,
					iconKey:        a.projectIconKey(proj),
					name:           filepath.Base(dir),
					subtitle:       tilde(dir, a.Home),
					actionLabel:    locales.Details(),
					showChevron:    true,
					interactiveEnd: true,
					first:          i == 0,
					onClick:        func() { a.router.Push(projectPath(dir)) },
					end: func() {
						iconButton(c.Key("remove:"+dir), "trash-2", locales.RemoveFromList()).Disabled(a.RemoveProject == nil).OnClick(func() { a.RemoveProject(dir) })
					},
				})
			}
		})

		a.cleanupSettingsCard(c)
		a.hiddenIssuesCard(c)
	})
}

func (a *App) settingsDataTab(c *ui.Context) {
	ui.Column(c.Key("settings-tab-data")).Gap(20).Children(func() {
		if a.hasBlueprintDialogs() {
			settingsSection(c, "settings-sec-blueprint", locales.BlueprintCardTitle(), "", nil, func(b *settingsCardBuilder) {
				b.row(c, "settings-blueprint", "hearth-blueprint.yaml", locales.BlueprintCardCaption(), func() {
					ui.Row(c).Gap(8).Shrink(0).AlignItems(ui.Center).Children(func() {
						if a.SaveBlueprint != nil {
							ui.Button(c.Key("settings-bp-export"), locales.BlueprintCardExport()).Height(controlHeight).
								Tooltip(locales.BlueprintExport()).Disabled(a.Snapshot == nil).OnClick(a.openBlueprintExport)
						}
						if a.OpenBlueprint != nil {
							ui.Button(c.Key("settings-bp-import"), locales.BlueprintCardImport()).Height(controlHeight).
								Tooltip(locales.BlueprintImport()).OnClick(a.openBlueprintImport)
						}
					})
				})
			})
		}

		a.dataCard(c)

		settingsSection(c, "settings-sec-about", locales.SettingsAbout(), "", nil, func(b *settingsCardBuilder) {
			v := a.AppVersion
			if v == "" {
				v = locales.SettingsDevelopment()
			}
			versionHint := locales.SettingsFree()
			if a.AppUpdateAvailable != "" {
				versionHint = locales.AppUpdateAvailableShort(a.AppUpdateAvailable)
			}
			b.row(c, "settings-version", locales.SettingsVersion(), versionHint, func() {
				ui.Row(c).Gap(8).Shrink(0).AlignItems(ui.Center).Children(func() {
					ui.Text(c, v).Font(FontMono).FontSize(11.5).TextColor(c.Theme().TextMuted)
					if a.CheckAppUpdate != nil {
						if a.AppUpdateAvailable != "" {
							ui.PrimaryButton(c.Key("check-app-update"), locales.AppUpdateInstallButton()).Height(controlHeight).OnClick(a.CheckAppUpdate)
						} else {
							iconButton(c.Key("check-app-update"), "refresh-cw", locales.AppUpdateCheckButton()).OnClick(a.CheckAppUpdate)
						}
					}
				})
			})
			if a.AppUpdateEnabled && a.OnAppUpdateAutoCheck != nil {
				b.row(c, "settings-app-auto-update", locales.AppUpdateAutoCheck(), locales.AppUpdateAutoCheckHint(), func() {
					toggle(c, "app-auto-update", &a.AppUpdateAutoCheck).Label(locales.AppUpdateAutoCheck()).OnChange(func() {
						a.OnAppUpdateAutoCheck(a.AppUpdateAutoCheck)
					})
				})
			}
			b.navRow(c, "settings-licenses", locales.SettingsLicenses(), locales.SettingsLicensesHint(), locales.SettingsOpen(), func() {
				a.licensesOpen = true
			})
		})
	})
}

func (a *App) trayPanelSettingsCard(c *ui.Context) {
	pal := Colors(c.Theme())
	settingsSection(c, "settings-tray-panel", settingsTrayPanelTitle(), "", nil, func(b *settingsCardBuilder) {
		b.rows++
		ui.Column(c.Key("settings-tray-sections")).Padding(12, 16, 14, 16).Gap(10).Children(func() {
			ui.Column(c).Gap(2).Children(func() {
				ui.Text(c, locales.SettingsTraySectionsTitle()).FontSize(13)
				ui.Text(c, locales.SettingsTraySectionsHint()).FontSize(11.5).TextColor(pal.TextFaint)
			})
			order := a.traySectionOrder()
			ui.Column(c).Radius(10).Background(pal.Subtle).BorderWidth(1).BorderColor(pal.Line).Children(func() {
				for i, id := range order {
					secID := id
					idx := i
					vis := !a.isTraySectionHidden(secID)
					label := traySectionDisplayName(secID)
					row := ui.Row(c.Key("tray-sec-"+secID)).MinHeight(42).Padding(5, 12).Gap(8).AlignItems(ui.Center)
					if i > 0 {
						row.BorderWidth(1, 0, 0, 0).BorderColor(pal.Line)
					}
					row.Children(func() {
						ui.Text(c, strconv.Itoa(idx+1)).Font(FontMono).FontSize(11).TextColor(pal.TextFaint).Width(16)
						ui.Text(c, label).FontSize(12.5).FontWeight(500).Grow(1).MinWidth(0).SingleLine()
						iconButton(c.Key("up-"+secID), "chevron-up", locales.QuotasMoveUp()+" "+label).
							Disabled(idx == 0).OnClick(func() { a.moveTraySection(secID, -1) })
						iconButton(c.Key("down-"+secID), "chevron-down", locales.QuotasMoveDown()+" "+label).
							Disabled(idx == len(order)-1).OnClick(func() { a.moveTraySection(secID, 1) })
						toggle(c, "tray-sec-sw-"+secID, &vis).Label(label).OnChange(func() {
							a.setTraySectionVisible(secID, vis)
						})
					})
				}
			})
		})

		// Unified AI quota provider visibility & order (same layout as sections above).
		b.rows++
		ui.Column(c.Key("settings-tray-providers")).Padding(12, 16, 14, 16).Gap(10).
			BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).Children(func() {
			var ordered []aiquota.ProviderQuota
			var orderedCount, shownCount int
			if a.Quotas != nil {
				ordered = a.visibleOrderedQuotas(*a.Quotas)
				orderedCount = len(ordered)
				for _, p := range ordered {
					if !a.isQuotaTrayHidden(p.Provider) {
						shownCount++
					}
				}
			}
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
					ui.Text(c, locales.SettingsTrayProvidersTitle()).FontSize(13)
					ui.Text(c, settingsTrayProvidersHint()).FontSize(11.5).TextColor(pal.TextFaint)
				})
				if orderedCount > 0 {
					ui.Text(c, locales.QuotasStatInTrayValue(shownCount, orderedCount)).
						Font(FontMono).FontSize(11.5).TextColor(pal.TextFaint).Shrink(0).SingleLine()
				}
			})
			if a.Quotas == nil || orderedCount == 0 {
				ui.Row(c.Key("settings-tray-providers-empty")).Padding(10, 12).Radius(10).
					Background(pal.Subtle).BorderWidth(1).BorderColor(pal.Line).Children(func() {
					ui.Text(c, locales.SettingsTrayProvidersNone()).FontSize(12).TextColor(pal.TextFaint)
				})
			} else {
				ui.Column(c).Radius(10).Background(pal.Subtle).BorderWidth(1).BorderColor(pal.Line).Children(func() {
					for i, p := range ordered {
						pid := p.Provider
						vis := !a.isQuotaTrayHidden(pid)
						idx := i
						row := ui.Row(c.Key("tray-prov-"+string(pid))).MinHeight(42).Padding(5, 12).Gap(8).AlignItems(ui.Center)
						if i > 0 {
							row.BorderWidth(1, 0, 0, 0).BorderColor(pal.Line)
						}
						row.Children(func() {
							quotaProviderLogo(c, pid, 16)
							ui.Text(c, p.Name).FontSize(12.5).FontWeight(500).Grow(1).MinWidth(0).SingleLine()
							iconButton(c.Key("up-"+string(pid)), "chevron-up", locales.QuotasMoveUp()+" "+p.Name).
								Disabled(idx == 0).OnClick(func() { a.moveQuotaProvider(ordered, pid, -1) })
							iconButton(c.Key("down-"+string(pid)), "chevron-down", locales.QuotasMoveDown()+" "+p.Name).
								Disabled(idx == len(ordered)-1).OnClick(func() { a.moveQuotaProvider(ordered, pid, 1) })
							toggle(c, "tray-sw-"+string(pid), &vis).Label(p.Name).OnChange(func() {
								a.setQuotaTrayVisible(pid, vis)
							})
						})
					}
				})
			}
		})

		b.row(c, "settings-quota-notify-row", locales.SettingsQuotaNotifyTitle(), locales.SettingsQuotaNotifyHint(), func() {
			toggle(c, "settings-quota-notify", &a.QuotaNotifyLow).Label(locales.SettingsQuotaNotifyTitle()).OnChange(a.savePreferences)
		})
	})
}

func traySectionDisplayName(id string) string {
	switch id {
	case traySectionAgents:
		return locales.SettingsTraySectionAgents()
	case traySectionResources:
		return locales.SettingsTraySectionResources()
	case traySectionServices:
		return locales.SettingsTraySectionServices()
	case traySectionQuotas:
		return locales.SettingsTraySectionQuotas()
	case traySectionContexts:
		return locales.SettingsTraySectionContexts()
	default:
		return id
	}
}

func (a *App) canOpenFolder() bool {
	return a.OpenFolder != nil || a.Shell != nil
}

func (a *App) openSettingsFolder(c *ui.Context, path string) {
	if path == "" {
		return
	}
	a.SettingsError = ""
	a.shownSettingsError = ""
	if a.OpenFolder != nil {
		a.OpenFolder(path, func(err error) {
			switch {
			case err == nil:
			case errors.Is(err, os.ErrNotExist):
				a.SettingsError = locales.SettingsFolderMissing(tilde(path, a.Home))
			default:
				a.SettingsError = locales.OpenFailed(tilde(path, a.Home), err.Error())
			}
		})
		return
	}
	if a.Shell != nil {
		if err := a.Shell.OpenPath(path); err != nil {
			a.SettingsError = locales.OpenFailed(tilde(path, a.Home), err.Error())
		}
	}
}

func (a *App) dataCard(c *ui.Context) {
	canOpen := a.canOpenFolder()
	title := locales.SettingsData()
	aside := ""
	if a.StorageUsage != nil {
		title = locales.SettingsCacheTotal(formatBytes(a.StorageUsage.TotalBytes()))
	} else if a.StorageUsageLoading {
		aside = locales.SettingsCacheSizeCalculating()
	}
	withSize := func(base string, bytes int64) string {
		if a.StorageUsage == nil {
			return base
		}
		if base == "" {
			return formatBytes(bytes)
		}
		return formatBytes(bytes) + " · " + base
	}
	settingsSection(c, "settings-sec-data", title, aside, nil, func(b *settingsCardBuilder) {
		var cacheBytes, dataBytes, logsBytes, backupsBytes int64
		if a.StorageUsage != nil {
			cacheBytes = a.StorageUsage.CacheBytes
			dataBytes = a.StorageUsage.DataBytes
			logsBytes = a.StorageUsage.LogsBytes
			backupsBytes = a.StorageUsage.BackupsBytes
		}
		b.row(c, "settings-cache", locales.SettingsCache(), withSize(tilde(a.CachePath, a.Home), cacheBytes), func() {
			ui.Row(c).Gap(2).Shrink(0).AlignItems(ui.Center).Children(func() {
				if a.CachePath != "" && canOpen {
					iconButton(c.Key("open-cache"), "folder-open", locales.SettingsOpen()+" "+locales.SettingsCache()).
						OnClick(func() { a.openSettingsFolder(c, a.CachePath) })
				}
				iconButton(c.Key("clear-cache"), "trash-2", locales.SettingsClear()).Disabled(a.ClearCache == nil || a.CacheBusy).OnClick(a.ClearCache)
			})
		})
		if a.DataDir != "" {
			b.row(c, "settings-data-dir", locales.SettingsDataDir(), withSize(tilde(a.DataDir, a.Home), dataBytes), func() {
				iconButton(c.Key("open-data"), "folder-open", locales.SettingsOpen()+" "+locales.SettingsDataDir()).
					Disabled(!canOpen).OnClick(func() { a.openSettingsFolder(c, a.DataDir) })
			})
		}
		if a.LogsDir != "" {
			b.row(c, "settings-logs-dir", locales.SettingsLogsDir(), withSize(tilde(a.LogsDir, a.Home), logsBytes), func() {
				iconButton(c.Key("open-logs"), "folder-open", locales.SettingsOpen()+" "+locales.SettingsLogsDir()).
					Disabled(!canOpen).OnClick(func() { a.openSettingsFolder(c, a.LogsDir) })
			})
		}
		if a.SkillBackups != "" {
			b.row(c, "settings-backups-dir", locales.SettingsBackupsDir(), withSize(locales.SettingsBackupsHint(tilde(a.SkillBackups, a.Home)), backupsBytes), func() {
				iconButton(c.Key("open-backups"), "folder-open", locales.SettingsOpen()+" "+locales.SettingsBackupsDir()).
					Disabled(!canOpen).OnClick(func() { a.openSettingsFolder(c, a.SkillBackups) })
			})
		}
	})
}

var (
	cleanupStaleDayChoices = []int{30, 60, 90, 180}
	cleanupMinMBChoices    = []int{1, 10, 50, 100}
)

func (a *App) cleanupSettingsCard(c *ui.Context) {
	pal := Colors(c.Theme())
	settingsSection(c, "settings-sec-cleanup", locales.SettingsCleanup(), "", nil, func(b *settingsCardBuilder) {
		staleDays := a.CleanupStaleDays
		if staleDays <= 0 {
			staleDays = 180
		}
		staleLabels := make([]string, len(cleanupStaleDayChoices))
		staleValue := locales.SettingsCleanupDays(staleDays)
		for i, d := range cleanupStaleDayChoices {
			staleLabels[i] = locales.SettingsCleanupDays(d)
			if d == staleDays {
				staleValue = staleLabels[i]
			}
		}
		if !slices.Contains(staleLabels, staleValue) {
			staleLabels = append(staleLabels, staleValue)
		}
		b.rowWithIcon(c, "settings-cleanup-stale-row", "clock-3", locales.SettingsCleanupStale(), locales.SettingsCleanupStaleHint(), func() {
			styledSelect(c.Key("settings-cleanup-stale"), &staleValue, staleLabels).Label(locales.SettingsCleanupStale()).Width(settingsSelectWidth).OnChange(func() {
				if idx := slices.Index(staleLabels, staleValue); idx >= 0 && idx < len(cleanupStaleDayChoices) {
					a.CleanupStaleDays = cleanupStaleDayChoices[idx]
					a.savePreferences()
				}
			})
		})

		minMB := a.CleanupMinMB
		if minMB <= 0 {
			minMB = 1
		}
		minLabels := make([]string, len(cleanupMinMBChoices))
		minValue := formatBytes(int64(minMB) * 1_000_000)
		for i, mb := range cleanupMinMBChoices {
			minLabels[i] = formatBytes(int64(mb) * 1_000_000)
			if mb == minMB {
				minValue = minLabels[i]
			}
		}
		if !slices.Contains(minLabels, minValue) {
			minLabels = append(minLabels, minValue)
		}
		b.rowWithIcon(c, "settings-cleanup-min-row", "hard-drive", locales.SettingsCleanupMinSize(), locales.SettingsCleanupMinSizeHint(), func() {
			styledSelect(c.Key("settings-cleanup-min"), &minValue, minLabels).Label(locales.SettingsCleanupMinSize()).Width(settingsSelectWidth).OnChange(func() {
				if idx := slices.Index(minLabels, minValue); idx >= 0 && idx < len(cleanupMinMBChoices) {
					a.CleanupMinMB = cleanupMinMBChoices[idx]
					a.savePreferences()
				}
			})
		})
		a.settingsCleanupProtectedRow(c, b)

		b.rows++
		ui.Column(c.Key("settings-cleanup-exclude-block")).Padding(10, 16, 14, 16).Gap(8).
			BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).Children(func() {
			ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
				entityTile(c, "lucide/folder-tree", 24)
				ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
					ui.Text(c, locales.SettingsCleanupExclude()).FontSize(13)
					ui.Text(c, locales.SettingsCleanupExcludeHint()).FontSize(11.5).TextColor(pal.TextFaint)
				})
			})
			addExclude := func(raw string) {
				trimmed := strings.TrimSpace(raw)
				if trimmed == "" {
					return
				}
				expanded := expandHomePath(trimmed, a.Home)
				if slices.Contains(a.CleanupExclude, expanded) {
					a.cleanupExcludeInput = ""
					return
				}
				a.CleanupExclude = append(slices.Clone(a.CleanupExclude), expanded)
				a.cleanupExcludeInput = ""
				a.savePreferences()
			}
			if len(a.CleanupExclude) > 0 {
				ui.Column(c).Radius(8).Background(pal.Subtle).BorderWidth(1).BorderColor(pal.Line).Children(func() {
					for i, dir := range a.CleanupExclude {
						entry := dir
						row := ui.Row(c.Key("settings-cleanup-exclude:"+entry)).Padding(5, 10).Gap(8).AlignItems(ui.Center)
						if i > 0 {
							row.BorderWidth(1, 0, 0, 0).BorderColor(pal.Line)
						}
						row.Children(func() {
							clipped(c, tilde(entry, a.Home)).Grow(1).MinWidth(0).Font(FontMono).FontSize(11.5).TextColor(c.Theme().TextMuted)
							iconButton(c.Key("remove"), "trash-2", locales.RemoveFromList()+" "+tilde(entry, a.Home)).OnClick(func() {
								a.CleanupExclude = slices.DeleteFunc(slices.Clone(a.CleanupExclude), func(v string) bool { return v == entry })
								a.savePreferences()
							})
						})
					}
				})
			}
			ui.Row(c.Key("settings-cleanup-exclude-input-row")).Gap(6).AlignItems(ui.Center).Children(func() {
				in := ui.TextInput(c.Key("input"), &a.cleanupExcludeInput).Grow(1).MinWidth(0).
					Placeholder(locales.SettingsCleanupExcludePlaceholder()).Label(locales.SettingsCleanupExclude())
				if in.Submitted() {
					addExclude(a.cleanupExcludeInput)
				}
				if a.PickPath != nil {
					t := c.Theme()
					browseBtn := ui.Button(c.Key("browse"), "").Size(controlHeight, controlHeight).Shrink(0).Padding(0).
						Label(locales.SettingsCleanupExcludePick()).Tooltip(locales.SettingsCleanupExcludePick()).OnClick(func() {
						a.PickPath(locales.SettingsCleanupExcludePick(), true, func(path string, err error) {
							if err != nil {
								a.SettingsError = err.Error()
								return
							}
							if path != "" {
								addExclude(path)
							}
						})
					})
					iconCol := t.TextMuted
					if browseBtn.Hovered() {
						iconCol = t.Text
					}
					browseBtn.Children(func() {
						ui.Icon(c, Icon("folder-open")).Size(14, 14).TextColor(iconCol)
					})
				}
				ui.Button(c.Key("add"), locales.SettingsCleanupExcludeAdd()).Height(controlHeight).Shrink(0).
					Disabled(strings.TrimSpace(a.cleanupExcludeInput) == "").OnClick(func() {
					addExclude(a.cleanupExcludeInput)
				})
			})
		})
	})
}

func (a *App) hiddenIssuesCard(c *ui.Context) {
	count := ""
	if len(a.Hidden) > 0 {
		count = strconv.Itoa(len(a.Hidden))
	}
	byKey := map[string]attentionItem{}
	if a.Snapshot != nil && len(a.Hidden) > 0 {
		_, hiddenItems := a.visibleIssues(a.issues(c))
		for _, it := range hiddenItems {
			byKey[it.key] = it
			if it.hiddenKey != "" {
				byKey[it.hiddenKey] = it
			}
		}
	}
	staleCount := 0
	if a.Snapshot != nil {
		for _, key := range a.Hidden {
			if _, ok := byKey[key]; !ok {
				staleCount++
			}
		}
	}
	var end func()
	if len(a.Hidden) > 0 {
		end = func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				if a.Snapshot != nil && staleCount > 0 {
					settingsHeaderAction(c, "settings-hidden-clear-stale", locales.SettingsHiddenClearStale(staleCount), func() {
						var kept []string
						for _, key := range a.Hidden {
							if _, ok := byKey[key]; ok {
								kept = append(kept, key)
							}
						}
						if len(kept) == 0 {
							a.problemsShowHidden = false
						}
						a.setHidden(kept)
					})
				}
				settingsHeaderAction(c, "settings-hidden-restore-all", locales.ProblemsRestoreAll(), func() {
					a.problemsShowHidden = false
					a.setHidden(nil)
				})
			})
		}
	}
	settingsSection(c, "settings-sec-hidden", locales.SettingsHiddenIssues(), count, end, func(b *settingsCardBuilder) {
		if len(a.Hidden) == 0 {
			b.rowWithIcon(c, "settings-hidden-empty", "eye-off", locales.SettingsNoHiddenIssues(), "", nil)
			return
		}
		for _, key := range a.Hidden {
			title, hint, iconName := staleIssueTitle(key, a.Home), locales.SettingsHiddenInactive(), "eye-off"
			if it, ok := byKey[key]; ok {
				title, hint, iconName = it.title, it.explain, "triangle-alert"
			}
			k := key
			b.rowWithIcon(c, "settings-hidden:"+k, iconName, title, hint, func() {
				ui.Button(c.Key("restore:"+k), locales.ProblemsRestore()).Label(locales.ProblemsRestore() + " " + title).
					Height(controlHeight).Shrink(0).
					OnClick(func() { a.unhideIssue(k) })
			})
		}
	})
}

// staleIssueTitle turns a structured issueKey ("kind:tool:project:...") or
// grouped kind key into a readable fallback label when the issue is no longer
// active; plain keys are returned as-is.
func staleIssueTitle(key, home string) string {
	switch issues.Kind(key) {
	case issues.SkillCopies:
		return locales.SettingsHiddenGroupSkillCopies()
	case issues.SkillDiffers:
		return locales.SettingsHiddenGroupSkillDiffers()
	case issues.MCPMissing:
		return locales.SettingsHiddenGroupMcpMissing()
	}
	raw := strings.Split(key, ":")
	if len(raw) < 3 {
		return key
	}
	parts := make([]string, 0, len(raw))
	for i := 0; i < len(raw); i++ {
		if i+1 < len(raw) && len(raw[i]) == 1 && ((raw[i][0] >= 'A' && raw[i][0] <= 'Z') || (raw[i][0] >= 'a' && raw[i][0] <= 'z')) && (strings.HasPrefix(raw[i+1], `\`) || strings.HasPrefix(raw[i+1], "/")) {
			parts = append(parts, raw[i]+":"+raw[i+1])
			i++
			continue
		}
		parts = append(parts, raw[i])
	}
	if len(parts) < 3 {
		return key
	}
	kind := issues.Kind(parts[0])
	switch kind {
	case issues.InstructionDiffers,
		issues.DockerUnavailable, issues.DockerDenied, issues.DockerSignIn,
		issues.DatabasePortConflict,
		issues.Duplicate, issues.GUIDiffers,
		issues.ProjectMissing, issues.ProjectTerminal,
		issues.Unsupported, issues.PathCurrentDir, issues.PathMissing, issues.PathDuplicate,
		issues.SkillCopies, issues.SkillDiffers, issues.MCPMissing, issues.PlainSecret, issues.SettingsSecret, issues.AgentUnasked,
		issues.StubOnPath, issues.ExtraVersion, issues.SlowStartup, issues.SpotlightIndexed:
	default:
		return key
	}
	var label []string
	if tool := parts[1]; tool != "" {
		label = append(label, toolName(tool))
	}
	if proj := parts[2]; proj != "" {
		label = append(label, filepath.Base(proj))
	}
	for _, extra := range parts[3:] {
		if extra == "" {
			continue
		}
		if filepath.IsAbs(extra) {
			extra = tilde(extra, home)
		}
		label = append(label, extra)
	}
	if len(label) == 0 {
		return key
	}
	return strings.Join(label, " · ")
}

// licensesDialog shows Hearth's license and those of the fonts, icons and
// Go modules it ships.
func (a *App) licensesDialog(c *ui.Context) {
	t := c.Theme()
	dialogBase(c, &a.licensesOpen, func(backdrop, panel ui.Element) {
		styleDialogPanel(backdrop, panel, t, 640)
		ui.Column(c).Children(func() {
			dialogHeader(c, locales.SettingsLicenses(), "", "licenses-x", func() { a.licensesOpen = false })
			ui.Scroll(c).Height(420).Children(func() {
				ui.Text(c, resources.Notice).Font(FontMono).FontSize(11).TextColor(t.TextMuted).Padding(14, dialogPadX).Selectable()
			})
			dialogFooter(c, func() {
				ui.Button(c, locales.SettingsClose()).Height(controlHeight).OnClick(func() { a.licensesOpen = false })
			})
		})
	})
}

// appsCard chooses the apps Hearth opens things in: the terminal for a
// container's shell, the editor for files. Each starts as the system's and
// also accepts a custom application or executable path.
func (a *App) appsCard(c *ui.Context) {
	editors := a.editorChoices()
	customLabel := locales.SettingsCustomPath()
	settingsSection(c, "settings-sec-apps", locales.SettingsApps(), "", nil, func(b *settingsCardBuilder) {
		termNames := append([]string{locales.SettingsSystem()}, a.Terminals...)
		termNames = append(termNames, customLabel)
		termIsCustom := a.Terminal != "" && !slices.Contains(a.Terminals, a.Terminal)
		termShowCustom := a.terminalCustomOpen || termIsCustom
		termValue := termNames[0]
		switch {
		case slices.Contains(a.Terminals, a.Terminal):
			termValue = a.Terminal
		case termShowCustom:
			termValue = customLabel
		}
		termHint := locales.SettingsTerminalHint()
		if termIsCustom {
			termHint = tilde(a.Terminal, a.Home)
		}
		b.row(c, "settings-terminal-row", locales.SettingsTerminal(), termHint, func() {
			styledSelect(c.Key("settings-terminal"), &termValue, termNames).Label(locales.SettingsPickTerminal()).Width(settingsSelectWidth).OnChange(func() {
				switch termValue {
				case termNames[0]:
					a.Terminal = ""
					a.terminalCustomOpen = false
					a.savePreferences()
				case customLabel:
					a.terminalCustomOpen = true
					if termIsCustom {
						a.terminalCustomInput = a.Terminal
					} else {
						a.terminalCustomInput = ""
					}
				default:
					a.Terminal = termValue
					a.terminalCustomOpen = false
					a.savePreferences()
				}
			})
		})
		if termShowCustom {
			if !a.terminalCustomOpen && termIsCustom && a.terminalCustomInput == "" {
				a.terminalCustomInput = a.Terminal
			}
			a.customAppPathRow(c, "settings-terminal-custom", locales.SettingsTerminal(), &a.terminalCustomInput,
				locales.SettingsCustomTerminalPlaceholder(), locales.SettingsPickTerminal(),
				func(saved string) {
					a.Terminal = saved
					a.terminalCustomOpen = saved != ""
					a.savePreferences()
				})
		}

		editorNames := []string{locales.SettingsSystem()}
		editorKnown := false
		for _, e := range editors {
			editorNames = append(editorNames, e.Name)
			if e.Name == a.Editor {
				editorKnown = true
			}
		}
		editorLooksCustom := isCustomAppPath(a.Editor)
		if a.Editor != "" && !editorKnown && a.Snapshot == nil && !editorLooksCustom {
			editorNames = append(editorNames, a.Editor)
			editorKnown = true
		}
		editorNames = append(editorNames, customLabel)
		editorIsCustom := a.Editor != "" && !editorKnown
		editorShowCustom := a.editorCustomOpen || editorIsCustom
		editorValue := editorNames[0]
		switch {
		case editorKnown:
			editorValue = a.Editor
		case editorShowCustom:
			editorValue = customLabel
		}
		editorHint := locales.SettingsEditorHint()
		if editorIsCustom {
			editorHint = tilde(a.Editor, a.Home)
		}
		b.row(c, "settings-editor-row", locales.SettingsEditor(), editorHint, func() {
			styledSelect(c.Key("settings-editor"), &editorValue, editorNames).Label(locales.SettingsPickEditor()).Width(settingsSelectWidth).OnChange(func() {
				switch editorValue {
				case editorNames[0]:
					a.Editor = ""
					a.editorCustomOpen = false
					a.savePreferences()
				case customLabel:
					a.editorCustomOpen = true
					if editorIsCustom {
						a.editorCustomInput = a.Editor
					} else {
						a.editorCustomInput = ""
					}
				default:
					a.Editor = editorValue
					a.editorCustomOpen = false
					a.savePreferences()
				}
			})
		})
		if editorShowCustom {
			if !a.editorCustomOpen && editorIsCustom && a.editorCustomInput == "" {
				a.editorCustomInput = a.Editor
			}
			a.customAppPathRow(c, "settings-editor-custom", locales.SettingsEditor(), &a.editorCustomInput,
				locales.SettingsCustomEditorPlaceholder(), locales.SettingsPickEditor(),
				func(saved string) {
					a.Editor = saved
					a.editorCustomOpen = saved != ""
					a.savePreferences()
				})
		}
	})
}

func (a *App) customAppPathRow(c *ui.Context, key, targetLabel string, input *string, placeholder, pickTitle string, onSave func(string)) {
	save := func() {
		trimmed := expandHomePath(strings.TrimSpace(*input), a.Home)
		if trimmed == "" {
			return
		}
		if !validCustomApp(trimmed) {
			a.shownSettingsError = ""
			a.SettingsError = locales.SettingsCustomAppInvalid()
			return
		}
		*input = trimmed
		a.SettingsError = ""
		a.shownSettingsError = ""
		onSave(trimmed)
	}
	ui.Row(c.Key(key)).Padding(0, 16, 12, 16).Gap(8).AlignItems(ui.Center).Children(func() {
		in := ui.TextInput(c.Key("input"), input).Grow(1).Placeholder(placeholder).Label(pickTitle)
		if in.Submitted() {
			save()
		}
		if a.PickPath != nil {
			ui.Button(c.Key("browse"), locales.SettingsBrowse()).Label(locales.SettingsBrowse() + " " + targetLabel).Height(controlHeight).OnClick(func() {
				a.PickPath(pickTitle, false, func(path string, err error) {
					if err != nil {
						a.SettingsError = err.Error()
						return
					}
					if path != "" {
						*input = path
						a.SettingsError = ""
						onSave(path)
					}
				})
			})
		}
		ui.Button(c.Key("save"), locales.SettingsSave()).Label(locales.SettingsSave() + " " + targetLabel).Height(controlHeight).Disabled(strings.TrimSpace(*input) == "").OnClick(save)
	})
}

func expandHomePath(p, home string) string {
	if home == "" {
		return p
	}
	if p == "~" {
		return home
	}
	if strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		return filepath.Join(home, p[2:])
	}
	return p
}

func (a *App) savePreferences() {
	if a.OnSettings != nil {
		a.OnSettings()
	}
}

func settingRow(c *ui.Context, title, hint string, end func()) {
	ui.Row(c).MinHeight(48).Padding(8, 14).Gap(8).AlignItems(ui.Center).BorderWidth(1, 0, 0, 0).BorderColor(Colors(c.Theme()).Divider).Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
			ui.Text(c, title).FontSize(13)
			if hint != "" {
				ui.Text(c, hint).FontSize(11).TextColor(Colors(c.Theme()).TextFaint)
			}
		})
		if end != nil {
			end()
		}
	})
}
