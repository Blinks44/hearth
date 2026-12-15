package ui

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/inventory"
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
	autoScanChoices   = []int{0, 5, 15, 30, 60}
	cmdTimeoutChoices = []int{5, 15, 30}
	pkgTimeoutChoices = []int{30, 60, 120}

	settingsTabPillStyle = style.Of(
		style.Radius(7),
		style.Background(style.Palette.Background),
		style.Shadow(style.BoxShadow{Y: 1, Blur: 2, Color: style.Palette.Text.Alpha(0.1)}),
	)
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

// languageTags are the catalogs of locales/, in the order the language
// menu lists them by languageNames, each in its own language.
var (
	languageTags  = []string{"en", "de", "es", "fr", "ru", "zh-Hans"}
	languageNames = []string{"English", "Deutsch", "Español", "Français", "Русский", "中文（简体）"}
	// machineTranslated are the languages an AI translated without a
	// native speaker's review.
	machineTranslated = map[string]bool{"de": true, "es": true, "fr": true, "zh-Hans": true}
)

func (a *App) settingsPage() {
	readTab := func() int {
		if a.settingsTab < settingsTabGeneral || a.settingsTab > settingsTabData {
			return settingsTabGeneral
		}
		return a.settingsTab
	}
	tabSig := ui.NewSignal(readTab())
	ui.Watch(a.readGeneral, func(_, _ uint64) {
		tabSig.Set(readTab())
	})
	maxW := func() float32 {
		if tabSig.Get() == settingsTabGeneral {
			return settingsGeneralMaxW
		}
		return settingsContentMaxW
	}
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
		a.header(locales.SettingsTitle(), locales.SettingsLocal())
		ui.Column().Style(style.NoShrink(true), style.Padding(20, 28, 10, 28)).Children(func() {
			ui.Column().Style(style.MaxWidth(maxW)).Children(func() {
				a.settingsTabBar(tabSig)
			})
		})
		a.canvasScroll("settings-scroll", func() {
			ui.Column().Style(style.Padding(4, 28, 32, 28), style.Gap(20)).Children(func() {
				ui.Column().Style(style.MaxWidth(maxW), style.Gap(20)).Children(func() {
					ui.DynamicOn(tabSig.Get, func(tab int) {
						switch tab {
						case settingsTabGeneral:
							a.settingsGeneralTab()
						case settingsTabTray:
							a.settingsTrayTab()
						case settingsTabProjects:
							a.settingsProjectsTab()
						case settingsTabDomains:
							a.settingsDomainsTab()
						case settingsTabData:
							a.settingsDataTab()
						}
					})
				})
			})
		})
	})
	a.licensesDialog()
}

func (a *App) settingsTabBar(tabSig *ui.Signal[int]) {
	tabs := []struct {
		label string
		icon  string
		dot   func() bool
	}{
		{label: locales.SettingsTabGeneral(), icon: "sliders-horizontal"},
		{label: settingsTabTrayLabel(), icon: "layers"},
		{label: locales.SettingsTabProjects(), icon: "folder-git-2"},
		{label: locales.SettingsTabDomains(), icon: "globe"},
		{
			label: locales.SettingsTabData(),
			icon:  "hard-drive",
			dot: func() bool {
				a.readGeneral()
				return a.AppUpdateAvailable != ""
			},
		},
	}
	ui.Row().Children(func() {
		seg := ui.SegmentedBase(tabSig)
		seg.Group.Key("settings-tabs").OnChange(func() {
			a.settingsTab = tabSig.Peek()
			a.Notify()
		}).Style(
			style.Gap(2), style.Padding(3), style.Radius(10), style.Background(pal.Muted),
		).Children(func() {
			for i, item := range tabs {
				idx := i
				tab := item
				active := func() bool { return tabSig.Get() == idx }
				seg.Segment().Group().Label(tab.label).Style(
					style.Gap(6), style.Padding(6, 12), style.Radius(7), style.Align(style.Center),
					style.TextColor(style.Palette.TextMuted),
					style.Hover(style.TextColor(style.Palette.Text)),
					style.When(active, settingsTabPillStyle, style.TextColor(style.Palette.Text)),
					colorFade,
				).Children(func() {
					ui.Icon(Icon(tab.icon)).Style(
						style.Width(13.5), style.Height(13.5), style.NoShrink(true),
						style.TextColor(pal.TextFaint),
						style.GroupHover(style.TextColor(style.Palette.TextMuted)),
						style.When(active, style.TextColor(style.Palette.Text)),
					)
					ui.Text(tab.label).Style(style.FontSize(12.5), style.SingleLine(true))
					if tab.dot != nil {
						ui.Show(tab.dot, func() {
							ui.Box().Style(style.Width(6), style.Height(6), style.Radius(3), style.Background(Accent), style.NoShrink(true))
						})
					}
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

func settingsSection(key any, title, count string, end func(), body func(b *settingsCardBuilder)) {
	ui.Column().Key(key).Style(style.Gap(8)).Children(func() {
		ui.Row().Style(style.Padding(0, 16), style.Gap(8), style.MinHeight(24), style.Align(style.Center)).Children(func() {
			ui.Text(title).Style(style.FontSize(12.5), style.FontWeight(600), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
			if count != "" {
				ui.Text(count).Style(style.FontSize(12), style.TextColor(pal.TextFaint), style.SingleLine(true))
			}
			ui.Box().Style(style.Grow(1), style.MinWidth(0), style.Height(1))
			if end != nil {
				end()
			}
		})
		ui.Column().Style(style.Radius(12), style.Overflow(style.Clip), style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(pal.Divider)).Children(func() {
			b := &settingsCardBuilder{}
			body(b)
		})
	})
}

func settingsHeaderLink(key, label string, onClick func()) {
	ui.ButtonBase().Key(key).Style(
		style.Padding(3, 8), style.Radius(6), style.NoShrink(true),
		style.Hover(style.Background(pal.AccentSoft)),
		colorFade,
	).Label(label).OnClick(onClick).Children(func() {
		ui.Text(label).Style(style.FontSize(12), style.FontWeight(500), style.TextColor(pal.AccentInk), style.SingleLine(true))
	})
}

func settingsHeaderAction(key, label string, onClick func()) {
	ui.ButtonBase().Key(key).Style(
		style.Padding(3, 8), style.Radius(6), style.NoShrink(true),
		style.TextColor(style.Palette.TextMuted),
		style.Hover(style.Background(pal.Subtle), style.TextColor(style.Palette.Text)),
		colorFade,
	).Label(label).OnClick(onClick).Children(func() {
		ui.Text(label).Style(style.FontSize(12), style.FontWeight(500), style.SingleLine(true))
	})
}

func (b *settingsCardBuilder) row(key any, title, hint string, end func()) {
	b.rowWithIcon(key, "", title, hint, end)
}

func (b *settingsCardBuilder) rowDynamicHint(key any, title string, hint func() string, end func()) {
	first := b.rows == 0
	b.rows++
	r := ui.Row().Style(style.MinHeight(50), style.Padding(10, 16), style.Gap(12), style.Align(style.Center))
	if key != nil && key != "" {
		r.Key(key)
	}
	if !first {
		r.Style(style.BorderWidth(1, 0, 0, 0), style.BorderColor(pal.Line))
	}
	r.Children(func() {
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
			ui.Text(title).Style(style.FontSize(13))
			ui.Show(func() bool { return hint() != "" }, func() {
				ui.Text(hint).Style(style.FontSize(11.5), style.TextColor(pal.TextFaint))
			})
		})
		if end != nil {
			end()
		}
	})
}

func (b *settingsCardBuilder) rowWithIcon(key any, iconName, title, hint string, end func()) {
	first := b.rows == 0
	b.rows++
	r := ui.Row().Style(style.MinHeight(50), style.Padding(10, 16), style.Gap(12), style.Align(style.Center))
	if key != nil && key != "" {
		r.Key(key)
	}
	if !first {
		r.Style(style.BorderWidth(1, 0, 0, 0), style.BorderColor(pal.Line))
	}
	r.Children(func() {
		if iconName != "" {
			entityTile("lucide/"+iconName, 24)
		}
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
			ui.Text(title).Style(style.FontSize(13))
			if hint != "" {
				ui.Text(hint).Style(style.FontSize(11.5), style.TextColor(pal.TextFaint))
			}
		})
		if end != nil {
			end()
		}
	})
}

func (b *settingsCardBuilder) navRow(key any, name, caption, actionLabel string, onClick func()) {
	first := b.rows == 0
	b.rows++
	label := actionLabel
	if label == "" {
		label = name
	}
	btn := ui.ButtonBase().Key(key).Group().Style(
		style.Direction(style.Horizontal), style.Gap(12), style.MinHeight(50),
		style.Padding(10, 16), style.Align(style.Center),
		style.Hover(style.Background(pal.Subtle)),
		colorFade,
	).Label(label).OnClick(onClick)
	if !first {
		btn.Style(style.BorderWidth(1, 0, 0, 0), style.BorderColor(pal.Line))
	}
	btn.Children(func() {
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
			clipped(name).Style(style.FontSize(13))
			if caption != "" {
				clipped(caption).Style(style.FontSize(11.5), style.TextColor(pal.TextFaint))
			}
		})
		ui.Icon(Icon("chevron-right")).Style(
			style.Width(14), style.Height(14), style.NoShrink(true),
			style.TextColor(pal.TextFaint),
			style.GroupHover(style.TextColor(style.Palette.Text)),
			colorFade,
		)
	})
}

func (a *App) settingsGeneralTab() {
	ui.Column().Key("settings-tab-general").Style(style.Gap(20)).Children(func() {
		columns(18, func() {
			settingsSection("settings-sec-general", locales.SettingsGeneral(), "", nil, func(b *settingsCardBuilder) {
				langHint := func() string {
					a.readGeneral()
					if machineTranslated[a.Locale] {
						return locales.SettingsLanguageMachine()
					}
					return locales.SettingsLanguageHint()
				}
				b.rowDynamicHint("settings-language-row", locales.SettingsLanguage(), langHint, func() {
					settingsSelect(a, func() string {
						for i, tag := range languageTags {
							if tag == a.Locale {
								return languageNames[i]
							}
						}
						return languageNames[0]
					}, languageNames, locales.SettingsChooseLanguage(), func(name string) {
						for i, n := range languageNames {
							if n == name {
								a.Locale = languageTags[i]
								break
							}
						}
						a.SettingsNotice = "" // says it in the language it was shown in
						a.shownSettingsNotice = ""
						if a.OnLocale != nil {
							a.OnLocale(a.Locale)
						}
						a.NotifyAll()
					})
				})
				b.row("settings-theme-row", locales.SettingsTheme(), locales.SettingsThemeHint(), func() {
					values := []string{locales.SettingsSystem(), locales.SettingsLight(), locales.SettingsDark()}
					settingsSelect(a, func() string {
						switch a.ThemeMode {
						case "light":
							return values[1]
						case "dark":
							return values[2]
						default:
							return values[0]
						}
					}, values, locales.SettingsChooseTheme(), func(value string) {
						switch value {
						case values[1]:
							a.ThemeMode = "light"
						case values[2]:
							a.ThemeMode = "dark"
						default:
							a.ThemeMode = "system"
						}
						initSig(&a.themeModeSig, a.ThemeMode).Set(a.ThemeMode)
						a.savePreferences()
						a.Notify()
					})
				})
				b.navRow("settings-tour", locales.TourName(), locales.TourHint(), locales.TourStart(), a.StartWelcome)
				hotkeyHint := func() string {
					a.readGeneral()
					if a.GlobalShortcutError != "" {
						return locales.SettingsHotkeyError(a.GlobalShortcutError)
					}
					return locales.SettingsHotkeySub()
				}
				b.rowDynamicHint("settings-hotkey-row", locales.SettingsHotkeyTitle(), hotkeyHint, func() {
					parseShortcut := func() ui.KeyShortcut {
						a.readGeneral()
						k, _ := ui.ParseKeyShortcut(a.GlobalShortcut)
						return k
					}
					shortcutSig := ui.NewSignal(ui.Untrack(parseShortcut))
					syncing := false
					ui.Watch(parseShortcut, func(k, _ ui.KeyShortcut) {
						if shortcutSig.Peek() != k {
							syncing = true
							shortcutSig.Set(k)
							syncing = false
						}
					})
					applyShortcut := func(k ui.KeyShortcut) {
						acc := k.Accelerator()
						if a.GlobalShortcut == acc {
							return
						}
						a.GlobalShortcut = acc
						a.GlobalShortcutError = ""
						a.savePreferences()
						a.Notify()
					}
					recording := false
					initialized := false
					ui.Watch(shortcutSig.Get, func(k, _ ui.KeyShortcut) {
						if !initialized {
							initialized = true
							return
						}
						if !recording && !syncing {
							applyShortcut(k)
						}
					})
					rec := ui.ShortcutRecorder(shortcutSig).
						Label(locales.SettingsHotkeyTitle()).
						OnRecording(func(on bool) {
							recording = on
							if !on {
								applyShortcut(shortcutSig.Peek())
							}
						})
					rec.Key("settings-hotkey").
						Style(style.Width(settingsSelectWidth), style.Height(controlHeight))
					ui.Watch(func() string {
						a.readGeneral()
						return locales.SettingsHotkeyOff()
					}, func(ph, _ string) {
						rec.Placeholder(ph)
					})
				})
				ui.Show(func() bool {
					a.readGeneral()
					return a.StartHidden || a.DockerPromoHidden
				}, func() {
					ui.Row().Key("settings-reset-banners-row").Style(
						style.MinHeight(50), style.Padding(10, 16), style.Gap(12), style.Align(style.Center),
						style.BorderWidth(1, 0, 0, 0), style.BorderColor(pal.Line),
					).Children(func() {
						ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
							ui.Text(locales.SettingsResetBanners()).Style(style.FontSize(13))
							ui.Text(locales.SettingsResetBannersHint()).Style(style.FontSize(11.5), style.TextColor(pal.TextFaint))
						})
						ui.Button(locales.SettingsResetBannersAction()).Key("settings-reset-banners").
							Style(style.Height(controlHeight), style.NoShrink(true)).OnClick(func() {
							a.StartHidden = false
							a.DockerPromoHidden = false
							a.savePreferences()
							a.notice = locales.SettingsResetBannersDone()
							a.Notify()
						})
					})
				})
			})

			a.scanAndTimeoutsCard()
			a.appsCard()
		}, func() {
			settingsSection("settings-sec-network", locales.SettingsNetwork(), "", nil, func(b *settingsCardBuilder) {
				b.row("settings-lists-row", locales.SettingsLists(), locales.SettingsListsHint(), func() {
					toggleAction("settings-lists", func() bool {
						a.readGeneral()
						return a.VersionLists
					}, func(v bool) {
						a.VersionLists = v
						a.savePreferences()
						a.Notify()
					}).Label(locales.SettingsAllowLists())
				})
			})
			a.generalCacheSummaryCard()
			a.generalHiddenIssuesSummaryCard()
			a.generalProjectsSummaryCard()
		})
	})
}

func (a *App) scanAndTimeoutsCard() {
	settingsSection("settings-sec-scan", locales.SettingsScanSection(), "", nil, func(b *settingsCardBuilder) {
		autoLabel := func(mins int) string {
			if mins == 0 {
				return locales.SettingsAutoScanOff()
			}
			return locales.SettingsAutoScanMinutes(strconv.Itoa(mins))
		}
		autoOptions := func() []string {
			a.readGeneral()
			labels := make([]string, len(autoScanChoices))
			for i, mins := range autoScanChoices {
				labels[i] = autoLabel(mins)
			}
			cur := autoLabel(a.AutoScanMinutes)
			if !slices.Contains(labels, cur) {
				labels = append(labels, cur)
			}
			return labels
		}
		b.row("settings-autoscan-row", locales.SettingsAutoScanTitle(), locales.SettingsAutoScanSub(), func() {
			settingsSelect(a, func() string {
				return autoLabel(a.AutoScanMinutes)
			}, autoOptions, locales.SettingsAutoScanTitle(), func(val string) {
				for _, mins := range autoScanChoices {
					if autoLabel(mins) == val {
						a.AutoScanMinutes = mins
						a.savePreferences()
						a.Notify()
						return
					}
				}
			})
		})

		cmdOptions := func() []string {
			a.readGeneral()
			sec := a.CommandTimeoutSec
			if sec <= 0 {
				sec = 15
			}
			labels := make([]string, len(cmdTimeoutChoices))
			for i, s := range cmdTimeoutChoices {
				labels[i] = locales.SettingsTimeoutSeconds(strconv.Itoa(s))
			}
			cur := locales.SettingsTimeoutSeconds(strconv.Itoa(sec))
			if !slices.Contains(labels, cur) {
				labels = append(labels, cur)
			}
			return labels
		}
		b.row("settings-cmd-timeout-row", locales.SettingsCmdTimeoutTitle(), locales.SettingsCmdTimeoutSub(), func() {
			settingsSelect(a, func() string {
				sec := a.CommandTimeoutSec
				if sec <= 0 {
					sec = 15
				}
				return locales.SettingsTimeoutSeconds(strconv.Itoa(sec))
			}, cmdOptions, locales.SettingsCmdTimeoutTitle(), func(val string) {
				for _, s := range cmdTimeoutChoices {
					if locales.SettingsTimeoutSeconds(strconv.Itoa(s)) == val {
						a.CommandTimeoutSec = s
						a.savePreferences()
						a.Notify()
						return
					}
				}
			})
		})

		pkgOptions := func() []string {
			a.readGeneral()
			sec := a.PackageTimeoutSec
			if sec <= 0 {
				sec = 60
			}
			labels := make([]string, len(pkgTimeoutChoices))
			for i, s := range pkgTimeoutChoices {
				labels[i] = locales.SettingsTimeoutSeconds(strconv.Itoa(s))
			}
			cur := locales.SettingsTimeoutSeconds(strconv.Itoa(sec))
			if !slices.Contains(labels, cur) {
				labels = append(labels, cur)
			}
			return labels
		}
		b.row("settings-pkg-timeout-row", locales.SettingsPkgTimeoutTitle(), locales.SettingsPkgTimeoutSub(), func() {
			settingsSelect(a, func() string {
				sec := a.PackageTimeoutSec
				if sec <= 0 {
					sec = 60
				}
				return locales.SettingsTimeoutSeconds(strconv.Itoa(sec))
			}, pkgOptions, locales.SettingsPkgTimeoutTitle(), func(val string) {
				for _, s := range pkgTimeoutChoices {
					if locales.SettingsTimeoutSeconds(strconv.Itoa(s)) == val {
						a.PackageTimeoutSec = s
						a.savePreferences()
						a.Notify()
						return
					}
				}
			})
		})
	})
}

type settingsStorageKey struct {
	hasUsage     bool
	loading      bool
	cacheBytes   int64
	dataBytes    int64
	logsBytes    int64
	backupsBytes int64
	cachePath    string
	dataDir      string
	logsDir      string
	backupsDir   string
	cacheBusy    bool
	canOpen      bool
}

func (a *App) settingsStorageKey() settingsStorageKey {
	k := settingsStorageKey{
		loading:    a.StorageUsageLoading,
		cachePath:  a.CachePath,
		dataDir:    a.DataDir,
		logsDir:    a.LogsDir,
		backupsDir: a.SkillBackups,
		cacheBusy:  a.CacheBusy,
		canOpen:    a.canOpenFolder(),
	}
	if a.StorageUsage != nil {
		k.hasUsage = true
		k.cacheBytes = a.StorageUsage.CacheBytes
		k.dataBytes = a.StorageUsage.DataBytes
		k.logsBytes = a.StorageUsage.LogsBytes
		k.backupsBytes = a.StorageUsage.BackupsBytes
	}
	return k
}

func (a *App) settingsProjectsKey() string {
	var b strings.Builder
	for _, p := range a.Projects {
		b.WriteString(p.Dir)
		b.WriteByte(':')
		b.WriteString(a.projectIconKey(p))
		b.WriteByte('\n')
	}
	return b.String()
}

func (a *App) generalCacheSummaryCard() {
	ui.DynamicOn(func() settingsStorageKey {
		a.readGeneral()
		return a.settingsStorageKey()
	}, func(_ settingsStorageKey) {
		title := locales.SettingsData()
		aside := ""
		if a.StorageUsage != nil {
			title = locales.SettingsCacheTotal(formatBytes(a.StorageUsage.TotalBytes()))
		} else if a.StorageUsageLoading {
			aside = locales.SettingsCacheSizeCalculating()
		}
		canOpen := a.canOpenFolder()
		settingsSection("settings-sec-gen-cache", title, aside, nil, func(b *settingsCardBuilder) {
			cacheHint := tilde(a.CachePath, a.Home)
			if a.StorageUsage != nil {
				cacheHint = formatBytes(a.StorageUsage.CacheBytes) + " · " + cacheHint
			}
			b.row("settings-gen-cache", locales.SettingsCache(), cacheHint, func() {
				ui.Row().Style(style.Gap(4), style.NoShrink(true), style.Align(style.Center)).Children(func() {
					if a.CachePath != "" && canOpen {
						iconButton("folder-open", locales.SettingsOpen()+" "+locales.SettingsCache()).
							OnClick(func() { a.openSettingsFolder(a.CachePath) })
					}
					iconButton("trash-2", locales.SettingsClear()).
						Disabled(a.ClearCache == nil || a.CacheBusy).OnClick(a.ClearCache)
				})
			})
			if a.DataDir != "" {
				dataHint := tilde(a.DataDir, a.Home)
				if a.StorageUsage != nil {
					dataHint = formatBytes(a.StorageUsage.DataBytes) + " · " + dataHint
				}
				b.row("settings-gen-data-dir", locales.SettingsDataDir(), dataHint, func() {
					iconButton("folder-open", locales.SettingsOpen()+" "+locales.SettingsDataDir()).
						Disabled(!canOpen).OnClick(func() { a.openSettingsFolder(a.DataDir) })
				})
			}
		})
	})
}

func (a *App) generalHiddenIssuesSummaryCard() {
	ui.DynamicOn(func() string {
		a.readGeneral()
		return strings.Join(a.Hidden, "\x00")
	}, func(_ string) {
		count := ""
		if len(a.Hidden) > 0 {
			count = strconv.Itoa(len(a.Hidden))
		}
		var end func()
		if len(a.Hidden) > 0 {
			end = func() {
				settingsHeaderAction("settings-gen-hidden-restore-all", locales.ProblemsRestoreAll(), func() {
					a.problemsShowHidden = false
					a.setHidden(nil)
					a.Notify()
				})
			}
		}
		settingsSection("settings-sec-gen-hidden", locales.SettingsHiddenIssues(), count, end, func(b *settingsCardBuilder) {
			if len(a.Hidden) == 0 {
				b.rowWithIcon("settings-gen-hidden-empty", "eye-off", locales.SettingsNoHiddenIssues(), "", nil)
				return
			}
			limit := min(len(a.Hidden), 3)
			for _, key := range a.Hidden[:limit] {
				k := key
				title := staleIssueTitle(k, a.Home)
				b.rowWithIcon("settings-gen-hidden:"+k, "triangle-alert", title, "", func() {
					ui.Button(locales.ProblemsRestore()).Key("gen-restore:"+k).Style(style.Height(controlHeight), style.NoShrink(true)).OnClick(func() {
						a.unhideIssue(k)
						a.Notify()
					})
				})
			}
			if len(a.Hidden) > limit {
				b.navRow("settings-gen-hidden-more", locales.SettingsProjectsManage(), "", locales.SettingsHiddenIssues(), func() {
					a.settingsTab = settingsTabProjects
					a.Notify()
				})
			}
		})
	})
}

func (a *App) generalProjectsSummaryCard() {
	ui.DynamicOn(func() string {
		a.readSnap()
		a.readGeneral()
		return a.settingsProjectsKey()
	}, func(_ string) {
		count := strconv.Itoa(len(a.Projects))
		settingsSection("settings-sec-gen-projects", locales.SettingsProjects(), count, func() {
			settingsHeaderLink("settings-gen-projects-manage", locales.SettingsProjectsManage(), func() {
				a.settingsTab = settingsTabProjects
				a.Notify()
			})
		}, func(b *settingsCardBuilder) {
			if len(a.Projects) == 0 {
				b.rowWithIcon("settings-gen-projects-summary", "folder-git-2", locales.SettingsProjectHint(), "", nil)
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
			b.rowWithIcon("settings-gen-projects-summary", "folder-git-2", locales.ProjectsCountLabel(len(a.Projects)), hint, nil)
		})
	})
}

func (a *App) settingsTrayTab() {
	ui.Column().Key("settings-tab-tray").Style(style.Gap(20)).Children(func() {
		settingsSection("settings-sec-system", locales.SettingsSystemSection(), "", nil, func(b *settingsCardBuilder) {
			b.row("settings-tray-row", settingsTrayLabel(), settingsTrayHint(), func() {
				toggleAction("settings-tray", func() bool {
					a.readGeneral()
					return a.TrayEnabled
				}, func(v bool) {
					a.TrayEnabled = v
					if !a.TrayEnabled {
						a.ShowInDock = true
					}
					a.savePreferences()
					a.Notify()
				}).Label(settingsTrayLabel())
			})
			a.settingsDockRow(b)
			b.row("settings-open-at-login-row", locales.SettingsOpenAtLogin(), locales.SettingsOpenAtLoginHint(), func() {
				toggleAction("settings-open-at-login", func() bool {
					a.readGeneral()
					return a.OpenAtLogin
				}, func(next bool) {
					if a.OnOpenAtLogin == nil {
						return
					}
					a.SettingsError = ""
					a.shownSettingsError = ""
					a.OpenAtLogin = next
					if err := a.OnOpenAtLogin(next); err != nil {
						a.OpenAtLogin = !next
						a.SettingsError = err.Error()
					}
					a.Notify()
				}).Label(locales.SettingsOpenAtLogin()).Disabled(a.OnOpenAtLogin == nil)
			})
		})

		a.trayPanelSettingsCard()
	})
}

func (a *App) settingsProjectsTab() {
	ui.Column().Key("settings-tab-projects").Style(style.Gap(20)).Children(func() {
		ui.DynamicOn(func() string {
			a.readSnap()
			a.readGeneral()
			return a.settingsProjectsKey()
		}, func(_ string) {
			count := ""
			if len(a.Projects) > 0 {
				count = strconv.Itoa(len(a.Projects))
			}
			settingsSection("settings-sec-projects", locales.SettingsProjects(), count, func() {
				ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
					if a.FindProjects != nil {
						ui.Button(locales.FindProjects()).Key("settings-find-projects").
							Style(style.Height(controlHeight)).OnClick(a.FindProjects)
					}
					ui.Button(locales.AddFolder()).Key("settings-add-folder").
						Style(style.Height(controlHeight)).Disabled(a.ChooseFolder == nil).OnClick(a.ChooseFolder)
				})
			}, func(b *settingsCardBuilder) {
				if len(a.Projects) == 0 {
					b.rowWithIcon("settings-projects-empty", "folder-git-2", locales.SettingsProjectHint(), "", nil)
					return
				}
				for i, p := range a.Projects {
					proj := p
					dir := proj.Dir
					b.rows++
					projectRow(projectRowSpec{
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
							iconButton("trash-2", locales.RemoveFromList()).Disabled(a.RemoveProject == nil).OnClick(func() {
								a.RemoveProject(dir)
								a.NotifyScan()
							})
						},
					})
				}
			})
		})

		a.cleanupSettingsCard()
		a.hiddenIssuesCard()
	})
}

func (a *App) settingsDataTab() {
	ui.Column().Key("settings-tab-data").Style(style.Gap(20)).Children(func() {
		ui.Show(func() bool {
			a.readGeneral()
			return a.hasBlueprintDialogs()
		}, func() {
			settingsSection("settings-sec-blueprint", locales.BlueprintCardTitle(), "", nil, func(b *settingsCardBuilder) {
				b.row("settings-blueprint", "hearth-blueprint.yaml", locales.BlueprintCardCaption(), func() {
					ui.Row().Style(style.Gap(8), style.NoShrink(true), style.Align(style.Center)).Children(func() {
						if a.SaveBlueprint != nil {
							ui.Button(locales.BlueprintCardExport()).Key("settings-bp-export").Style(style.Height(controlHeight)).
								Tooltip(locales.BlueprintExport()).
								Disabled(func() bool { a.readSnap(); return a.Snapshot == nil }).
								OnClick(a.openBlueprintExport)
						}
						if a.OpenBlueprint != nil {
							ui.Button(locales.BlueprintCardImport()).Key("settings-bp-import").Style(style.Height(controlHeight)).
								Tooltip(locales.BlueprintImport()).OnClick(a.openBlueprintImport)
						}
					})
				})
			})
		})

		a.dataCard()

		type aboutKey struct {
			version           string
			updateAvailable   string
			autoUpdateEnabled bool
		}
		ui.DynamicOn(func() aboutKey {
			a.readGeneral()
			return aboutKey{
				version:           a.AppVersion,
				updateAvailable:   a.AppUpdateAvailable,
				autoUpdateEnabled: a.AppUpdateEnabled && a.OnAppUpdateAutoCheck != nil,
			}
		}, func(_ aboutKey) {
			settingsSection("settings-sec-about", locales.SettingsAbout(), "", nil, func(b *settingsCardBuilder) {
				v := a.AppVersion
				if v == "" {
					v = locales.SettingsDevelopment()
				}
				versionHint := locales.SettingsFree()
				if a.AppUpdateAvailable != "" {
					versionHint = locales.AppUpdateAvailableShort(a.AppUpdateAvailable)
				}
				b.row("settings-version", locales.SettingsVersion(), versionHint, func() {
					ui.Row().Style(style.Gap(8), style.NoShrink(true), style.Align(style.Center)).Children(func() {
						ui.Text(v).Style(style.Font(FontMono), style.FontSize(11.5), style.TextColor(style.Palette.TextMuted))
						if a.CheckAppUpdate != nil {
							if a.AppUpdateAvailable != "" {
								ui.PrimaryButton(locales.AppUpdateInstallButton()).Key("check-app-update").Style(style.Height(controlHeight)).OnClick(a.CheckAppUpdate)
							} else {
								iconButton("refresh-cw", locales.AppUpdateCheckButton()).OnClick(a.CheckAppUpdate)
							}
						}
					})
				})
				if a.AppUpdateEnabled && a.OnAppUpdateAutoCheck != nil {
					b.row("settings-app-auto-update", locales.AppUpdateAutoCheck(), locales.AppUpdateAutoCheckHint(), func() {
						toggleAction("app-auto-update", func() bool {
							a.readGeneral()
							return a.AppUpdateAutoCheck
						}, func(on bool) {
							a.AppUpdateAutoCheck = on
							a.OnAppUpdateAutoCheck(on)
							a.Notify()
						}).Label(locales.AppUpdateAutoCheck())
					})
				}
				b.navRow("settings-licenses", locales.SettingsLicenses(), locales.SettingsLicensesHint(), locales.SettingsOpen(), func() {
					a.licensesOpen = true
					a.Notify()
				})
			})
		})
	})
}

func (a *App) trayPanelSettingsCard() {
	settingsSection("settings-tray-panel", settingsTrayPanelTitle(), "", nil, func(b *settingsCardBuilder) {
		b.rows++
		ui.Column().Key("settings-tray-sections").Style(style.Padding(12, 16, 14, 16), style.Gap(10)).Children(func() {
			ui.Column().Style(style.Gap(2)).Children(func() {
				ui.Text(locales.SettingsTraySectionsTitle()).Style(style.FontSize(13))
				ui.Text(locales.SettingsTraySectionsHint()).Style(style.FontSize(11.5), style.TextColor(pal.TextFaint))
			})
			ui.DynamicOn(func() string {
				a.readGeneral()
				a.readTray()
				return strings.Join(a.traySectionOrder(), "\x00")
			}, func(_ string) {
				order := a.traySectionOrder()
				ui.Column().Style(style.Radius(10), style.Background(pal.Subtle), style.BorderWidth(1), style.BorderColor(pal.Line)).Children(func() {
					for i, id := range order {
						secID := id
						idx := i
						label := traySectionDisplayName(secID)
						row := ui.Row().Key("tray-sec-"+secID).Style(style.MinHeight(42), style.Padding(5, 12), style.Gap(8), style.Align(style.Center))
						if i > 0 {
							row.Style(style.BorderWidth(1, 0, 0, 0), style.BorderColor(pal.Line))
						}
						row.Children(func() {
							ui.Text(strconv.Itoa(idx+1)).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint), style.Width(16))
							ui.Text(label).Style(style.FontSize(12.5), style.FontWeight(500), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
							iconButton("chevron-up", locales.QuotasMoveUp()+" "+label).
								Disabled(idx == 0).OnClick(func() { a.moveTraySection(secID, -1); a.Notify() })
							iconButton("chevron-down", locales.QuotasMoveDown()+" "+label).
								Disabled(idx == len(order)-1).OnClick(func() { a.moveTraySection(secID, 1); a.Notify() })
							toggleAction("tray-sec-sw-"+secID, func() bool {
								a.readGeneral()
								a.readTray()
								return !a.isTraySectionHidden(secID)
							}, func(v bool) {
								a.setTraySectionVisible(secID, v)
								a.Notify()
							}).Label(label)
						})
					}
				})
			})
		})

		// Unified AI quota provider visibility & order (same layout as sections above).
		b.rows++
		ui.Column().Key("settings-tray-providers").Style(style.Padding(12, 16, 14, 16), style.Gap(10), style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0)).Children(func() {
			ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
					ui.Text(locales.SettingsTrayProvidersTitle()).Style(style.FontSize(13))
					ui.Text(settingsTrayProvidersHint()).Style(style.FontSize(11.5), style.TextColor(pal.TextFaint))
				})
				ui.Show(func() bool {
					a.readAI()
					a.readGeneral()
					a.readTray()
					return a.Quotas != nil && len(a.visibleOrderedQuotas(*a.Quotas)) > 0
				}, func() {
					ui.Text(func() string {
						a.readAI()
						a.readGeneral()
						a.readTray()
						if a.Quotas == nil {
							return ""
						}
						ordered := a.visibleOrderedQuotas(*a.Quotas)
						shownCount := 0
						for _, p := range ordered {
							if !a.isQuotaTrayHidden(p.Provider) {
								shownCount++
							}
						}
						return locales.QuotasStatInTrayValue(shownCount, len(ordered))
					}).Style(style.Font(FontMono), style.FontSize(11.5), style.TextColor(pal.TextFaint), style.NoShrink(true), style.SingleLine(true))
				})
			})
			ui.DynamicOn(func() string {
				a.readAI()
				a.readGeneral()
				a.readTray()
				if a.Quotas == nil {
					return ""
				}
				ordered := a.visibleOrderedQuotas(*a.Quotas)
				var b strings.Builder
				for _, p := range ordered {
					b.WriteString(string(p.Provider))
					b.WriteByte(':')
					b.WriteString(p.Name)
					b.WriteByte('\n')
				}
				return b.String()
			}, func(key string) {
				if key == "" || a.Quotas == nil {
					ui.Row().Key("settings-tray-providers-empty").Style(style.Padding(10, 12), style.Radius(10), style.Background(pal.Subtle), style.BorderWidth(1), style.BorderColor(pal.Line)).Children(func() {
						ui.Text(locales.SettingsTrayProvidersNone()).Style(style.FontSize(12), style.TextColor(pal.TextFaint))
					})
					return
				}
				ordered := a.visibleOrderedQuotas(*a.Quotas)
				ui.Column().Style(style.Radius(10), style.Background(pal.Subtle), style.BorderWidth(1), style.BorderColor(pal.Line)).Children(func() {
					for i, p := range ordered {
						pid := p.Provider
						name := p.Name
						idx := i
						row := ui.Row().Key("tray-prov-"+string(pid)).Style(style.MinHeight(42), style.Padding(5, 12), style.Gap(8), style.Align(style.Center))
						if i > 0 {
							row.Style(style.BorderWidth(1, 0, 0, 0), style.BorderColor(pal.Line))
						}
						row.Children(func() {
							quotaProviderLogo(pid, 16)
							ui.Text(name).Style(style.FontSize(12.5), style.FontWeight(500), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
							iconButton("chevron-up", locales.QuotasMoveUp()+" "+name).
								Disabled(idx == 0).OnClick(func() { a.moveQuotaProvider(ordered, pid, -1); a.NotifyAI() })
							iconButton("chevron-down", locales.QuotasMoveDown()+" "+name).
								Disabled(idx == len(ordered)-1).OnClick(func() { a.moveQuotaProvider(ordered, pid, 1); a.NotifyAI() })
							toggleAction("tray-sw-"+string(pid), func() bool {
								a.readAI()
								a.readGeneral()
								return !a.isQuotaTrayHidden(pid)
							}, func(v bool) {
								a.setQuotaTrayVisible(pid, v)
								a.NotifyAI()
							}).Label(name)
						})
					}
				})
			})
		})

		b.row("settings-quota-notify-row", locales.SettingsQuotaNotifyTitle(), locales.SettingsQuotaNotifyHint(), func() {
			toggleAction("settings-quota-notify", func() bool {
				a.readGeneral()
				return a.QuotaNotifyLow
			}, func(v bool) {
				a.QuotaNotifyLow = v
				a.savePreferences()
				a.Notify()
			}).Label(locales.SettingsQuotaNotifyTitle())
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

func (a *App) openSettingsFolder(path string) {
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
			a.Notify()
		})
		return
	}
	if a.Shell != nil {
		if err := a.Shell.OpenPath(path); err != nil {
			a.SettingsError = locales.OpenFailed(tilde(path, a.Home), err.Error())
			a.Notify()
		}
	}
}

func (a *App) dataCard() {
	ui.DynamicOn(func() settingsStorageKey {
		a.readGeneral()
		return a.settingsStorageKey()
	}, func(_ settingsStorageKey) {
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
		settingsSection("settings-sec-data", title, aside, nil, func(b *settingsCardBuilder) {
			var cacheBytes, dataBytes, logsBytes, backupsBytes int64
			if a.StorageUsage != nil {
				cacheBytes = a.StorageUsage.CacheBytes
				dataBytes = a.StorageUsage.DataBytes
				logsBytes = a.StorageUsage.LogsBytes
				backupsBytes = a.StorageUsage.BackupsBytes
			}
			b.row("settings-cache", locales.SettingsCache(), withSize(tilde(a.CachePath, a.Home), cacheBytes), func() {
				ui.Row().Style(style.Gap(2), style.NoShrink(true), style.Align(style.Center)).Children(func() {
					if a.CachePath != "" && canOpen {
						iconButton("folder-open", locales.SettingsOpen()+" "+locales.SettingsCache()).
							OnClick(func() { a.openSettingsFolder(a.CachePath) })
					}
					iconButton("trash-2", locales.SettingsClear()).Disabled(a.ClearCache == nil || a.CacheBusy).OnClick(a.ClearCache)
				})
			})
			if a.DataDir != "" {
				b.row("settings-data-dir", locales.SettingsDataDir(), withSize(tilde(a.DataDir, a.Home), dataBytes), func() {
					iconButton("folder-open", locales.SettingsOpen()+" "+locales.SettingsDataDir()).
						Disabled(!canOpen).OnClick(func() { a.openSettingsFolder(a.DataDir) })
				})
			}
			if a.LogsDir != "" {
				b.row("settings-logs-dir", locales.SettingsLogsDir(), withSize(tilde(a.LogsDir, a.Home), logsBytes), func() {
					iconButton("folder-open", locales.SettingsOpen()+" "+locales.SettingsLogsDir()).
						Disabled(!canOpen).OnClick(func() { a.openSettingsFolder(a.LogsDir) })
				})
			}
			if a.SkillBackups != "" {
				b.row("settings-backups-dir", locales.SettingsBackupsDir(), withSize(locales.SettingsBackupsHint(tilde(a.SkillBackups, a.Home)), backupsBytes), func() {
					iconButton("folder-open", locales.SettingsOpen()+" "+locales.SettingsBackupsDir()).
						Disabled(!canOpen).OnClick(func() { a.openSettingsFolder(a.SkillBackups) })
				})
			}
		})
	})
}

var (
	cleanupStaleDayChoices = []int{30, 60, 90, 180}
	cleanupMinMBChoices    = []int{1, 10, 50, 100}
)

func (a *App) cleanupSettingsCard() {
	settingsSection("settings-sec-cleanup", locales.SettingsCleanup(), "", nil, func(b *settingsCardBuilder) {
		staleOptions := func() []string {
			a.readGeneral()
			days := a.CleanupStaleDays
			if days <= 0 {
				days = 180
			}
			labels := make([]string, len(cleanupStaleDayChoices))
			for i, d := range cleanupStaleDayChoices {
				labels[i] = locales.SettingsCleanupDays(d)
			}
			cur := locales.SettingsCleanupDays(days)
			if !slices.Contains(labels, cur) {
				labels = append(labels, cur)
			}
			return labels
		}
		b.rowWithIcon("settings-cleanup-stale-row", "clock-3", locales.SettingsCleanupStale(), locales.SettingsCleanupStaleHint(), func() {
			settingsSelect(a, func() string {
				days := a.CleanupStaleDays
				if days <= 0 {
					days = 180
				}
				return locales.SettingsCleanupDays(days)
			}, staleOptions, locales.SettingsCleanupStale(), func(val string) {
				for _, d := range cleanupStaleDayChoices {
					if locales.SettingsCleanupDays(d) == val {
						a.CleanupStaleDays = d
						a.savePreferences()
						a.Notify()
						return
					}
				}
			})
		})

		minOptions := func() []string {
			a.readGeneral()
			mb := a.CleanupMinMB
			if mb <= 0 {
				mb = 1
			}
			labels := make([]string, len(cleanupMinMBChoices))
			for i, m := range cleanupMinMBChoices {
				labels[i] = formatBytes(int64(m) * 1_000_000)
			}
			cur := formatBytes(int64(mb) * 1_000_000)
			if !slices.Contains(labels, cur) {
				labels = append(labels, cur)
			}
			return labels
		}
		b.rowWithIcon("settings-cleanup-min-row", "hard-drive", locales.SettingsCleanupMinSize(), locales.SettingsCleanupMinSizeHint(), func() {
			settingsSelect(a, func() string {
				mb := a.CleanupMinMB
				if mb <= 0 {
					mb = 1
				}
				return formatBytes(int64(mb) * 1_000_000)
			}, minOptions, locales.SettingsCleanupMinSize(), func(val string) {
				for _, m := range cleanupMinMBChoices {
					if formatBytes(int64(m)*1_000_000) == val {
						a.CleanupMinMB = m
						a.savePreferences()
						a.Notify()
						return
					}
				}
			})
		})
		a.settingsCleanupProtectedRow(b)

		b.rows++
		ui.Column().Key("settings-cleanup-exclude-block").Style(style.Padding(10, 16, 14, 16), style.Gap(8), style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0)).Children(func() {
			ui.Row().Style(style.Gap(12), style.Align(style.Center)).Children(func() {
				entityTile("lucide/folder-tree", 24)
				ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
					ui.Text(locales.SettingsCleanupExclude()).Style(style.FontSize(13))
					ui.Text(locales.SettingsCleanupExcludeHint()).Style(style.FontSize(11.5), style.TextColor(pal.TextFaint))
				})
			})
			excludeSig := ui.NewSignal(a.cleanupExcludeInput)
			ui.Watch(a.readGeneral, func(_, _ uint64) {
				excludeSig.Set(a.cleanupExcludeInput)
			})
			addExclude := func(raw string) {
				trimmed := strings.TrimSpace(raw)
				if trimmed == "" {
					return
				}
				expanded := expandHomePath(trimmed, a.Home)
				a.cleanupExcludeInput = ""
				excludeSig.Set("")
				if slices.Contains(a.CleanupExclude, expanded) {
					return
				}
				a.CleanupExclude = append(slices.Clone(a.CleanupExclude), expanded)
				a.savePreferences()
				a.Notify()
			}
			ui.DynamicOn(func() string {
				a.readGeneral()
				return strings.Join(a.CleanupExclude, "\x00")
			}, func(_ string) {
				if len(a.CleanupExclude) == 0 {
					return
				}
				ui.Column().Style(style.Radius(8), style.Background(pal.Subtle), style.BorderWidth(1), style.BorderColor(pal.Line)).Children(func() {
					for i, dir := range a.CleanupExclude {
						entry := dir
						row := ui.Row().Key("settings-cleanup-exclude:"+entry).Style(style.Padding(5, 10), style.Gap(8), style.Align(style.Center))
						if i > 0 {
							row.Style(style.BorderWidth(1, 0, 0, 0), style.BorderColor(pal.Line))
						}
						row.Children(func() {
							clipped(tilde(entry, a.Home)).Style(style.Grow(1), style.MinWidth(0), style.Font(FontMono), style.FontSize(11.5), style.TextColor(style.Palette.TextMuted))
							iconButton("trash-2", locales.RemoveFromList()+" "+tilde(entry, a.Home)).OnClick(func() {
								a.CleanupExclude = slices.DeleteFunc(slices.Clone(a.CleanupExclude), func(v string) bool { return v == entry })
								a.savePreferences()
								a.Notify()
							})
						})
					}
				})
			})
			ui.Row().Key("settings-cleanup-exclude-input-row").Style(style.Gap(6), style.Align(style.Center)).Children(func() {
				ui.TextInput(excludeSig).
					Placeholder(locales.SettingsCleanupExcludePlaceholder()).
					OnSubmit(func() {
						addExclude(excludeSig.Peek())
					}).
					Key("input").
					Style(style.Grow(1), style.MinWidth(0)).
					Label(locales.SettingsCleanupExclude()).
					OnChange(func() { a.cleanupExcludeInput = excludeSig.Peek() })
				if a.PickPath != nil {
					ui.Button("").Key("browse").Style(
						style.Width(controlHeight), style.Height(controlHeight), style.NoShrink(true), style.Padding(0),
						style.TextColor(style.Palette.TextMuted),
						style.Hover(style.TextColor(style.Palette.Text)),
						colorFade,
					).Label(locales.SettingsCleanupExcludePick()).Tooltip(locales.SettingsCleanupExcludePick()).OnClick(func() {
						a.PickPath(locales.SettingsCleanupExcludePick(), true, func(path string, err error) {
							if err != nil {
								a.SettingsError = err.Error()
								a.Notify()
								return
							}
							if path != "" {
								addExclude(path)
							}
						})
					}).Children(func() {
						ui.Icon(Icon("folder-open")).Style(style.Width(14), style.Height(14))
					})
				}
				ui.Button(locales.SettingsCleanupExcludeAdd()).Key("add").Style(style.Height(controlHeight), style.NoShrink(true)).
					Disabled(func() bool { return strings.TrimSpace(excludeSig.Get()) == "" }).
					OnClick(func() {
						val := excludeSig.Peek()
						if strings.TrimSpace(val) == "" {
							val = a.cleanupExcludeInput
						}
						addExclude(val)
					})
			})
		})
	})
}

func (a *App) hiddenIssuesCard() {
	type hiddenCardKey struct {
		hidden string
		snap   *inventory.Snapshot
	}
	ui.DynamicOn(func() hiddenCardKey {
		a.readGeneral()
		a.readSnap()
		return hiddenCardKey{
			hidden: strings.Join(a.Hidden, "\x00"),
			snap:   a.Snapshot,
		}
	}, func(_ hiddenCardKey) {
		count := ""
		if len(a.Hidden) > 0 {
			count = strconv.Itoa(len(a.Hidden))
		}
		byKey := map[string]attentionItem{}
		if a.Snapshot != nil && len(a.Hidden) > 0 {
			_, hiddenItems := a.visibleIssues(a.issues())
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
				ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
					if a.Snapshot != nil && staleCount > 0 {
						settingsHeaderAction("settings-hidden-clear-stale", locales.SettingsHiddenClearStale(staleCount), func() {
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
							a.Notify()
						})
					}
					settingsHeaderAction("settings-hidden-restore-all", locales.ProblemsRestoreAll(), func() {
						a.problemsShowHidden = false
						a.setHidden(nil)
						a.Notify()
					})
				})
			}
		}
		settingsSection("settings-sec-hidden", locales.SettingsHiddenIssues(), count, end, func(b *settingsCardBuilder) {
			if len(a.Hidden) == 0 {
				b.rowWithIcon("settings-hidden-empty", "eye-off", locales.SettingsNoHiddenIssues(), "", nil)
				return
			}
			for _, key := range a.Hidden {
				title, hint, iconName := staleIssueTitle(key, a.Home), locales.SettingsHiddenInactive(), "eye-off"
				if it, ok := byKey[key]; ok {
					title, hint, iconName = it.title, it.explain, "triangle-alert"
				}
				k := key
				b.rowWithIcon("settings-hidden:"+k, iconName, title, hint, func() {
					ui.Button(locales.ProblemsRestore()).Key("restore:"+k).Label(locales.ProblemsRestore()+" "+title).
						Style(style.Height(controlHeight), style.NoShrink(true)).
						OnClick(func() {
							a.unhideIssue(k)
							a.Notify()
						})
				})
			}
		})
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
func (a *App) licensesDialog() {
	openSig := ui.NewSignal(a.licensesOpen)
	ui.Watch(a.readGeneral, func(_, _ uint64) {
		openSig.Set(a.licensesOpen)
	})
	dialogBase(openSig, func(backdrop, panel ui.Element) {
		ui.OnCleanup(func() { a.licensesOpen = false })
		styleDialogPanel(backdrop, panel, 640)
		ui.Column().Children(func() {
			dialogHeader(locales.SettingsLicenses(), "", "licenses-x", func() {
				a.licensesOpen = false
				openSig.Set(false)
				a.Notify()
			})
			ui.ScrollView().Style(style.Height(420)).Children(func() {
				ui.Text(resources.Notice).Selectable().Style(style.Font(FontMono), style.FontSize(11), style.TextColor(style.Palette.TextMuted), style.Padding(14, dialogPadX))
			})
			dialogFooter(func() {
				ui.Button(locales.SettingsClose()).Style(style.Height(controlHeight)).OnClick(func() {
					a.licensesOpen = false
					openSig.Set(false)
					a.Notify()
				})
			})
		})
	})
}

// appsCard chooses the apps Hearth opens things in: the terminal for a
// container's shell, the editor for files. Each starts as the system's and
// also accepts a custom application or executable path.
func (a *App) appsCard() {
	customLabel := locales.SettingsCustomPath()
	systemLabel := locales.SettingsSystem()
	settingsSection("settings-sec-apps", locales.SettingsApps(), "", nil, func(b *settingsCardBuilder) {
		termIsCustom := func() bool {
			return a.Terminal != "" && !slices.Contains(a.Terminals, a.Terminal)
		}
		termNames := func() []string {
			a.readGeneral()
			a.readSnap()
			out := append([]string{systemLabel}, a.Terminals...)
			return append(out, customLabel)
		}
		termHint := func() string {
			a.readGeneral()
			a.readSnap()
			if termIsCustom() {
				return tilde(a.Terminal, a.Home)
			}
			return locales.SettingsTerminalHint()
		}
		b.rowDynamicHint("settings-terminal-row", locales.SettingsTerminal(), termHint, func() {
			settingsSelect(a, func() string {
				a.readSnap()
				switch {
				case slices.Contains(a.Terminals, a.Terminal):
					return a.Terminal
				case a.terminalCustomOpen || termIsCustom():
					return customLabel
				default:
					return systemLabel
				}
			}, termNames, locales.SettingsPickTerminal(), func(val string) {
				switch val {
				case systemLabel:
					a.Terminal = ""
					a.terminalCustomOpen = false
					a.savePreferences()
				case customLabel:
					a.terminalCustomOpen = true
					if termIsCustom() {
						a.terminalCustomInput = a.Terminal
					} else {
						a.terminalCustomInput = ""
					}
				default:
					a.Terminal = val
					a.terminalCustomOpen = false
					a.savePreferences()
				}
				a.Notify()
			})
		})
		ui.Show(func() bool {
			a.readGeneral()
			a.readSnap()
			return a.terminalCustomOpen || termIsCustom()
		}, func() {
			if !a.terminalCustomOpen && termIsCustom() && a.terminalCustomInput == "" {
				a.terminalCustomInput = a.Terminal
			}
			a.customAppPathRow("settings-terminal-custom", locales.SettingsTerminal(), &a.terminalCustomInput,
				locales.SettingsCustomTerminalPlaceholder(), locales.SettingsPickTerminal(),
				func(saved string) {
					a.Terminal = saved
					a.terminalCustomOpen = saved != ""
					a.savePreferences()
					a.Notify()
				})
		})

		editorNamesAndKnown := func() ([]string, bool) {
			editors := a.editorChoices()
			names := []string{systemLabel}
			known := false
			for _, e := range editors {
				names = append(names, e.Name)
				if e.Name == a.Editor {
					known = true
				}
			}
			looksCustom := isCustomAppPath(a.Editor)
			if a.Editor != "" && !known && a.Snapshot == nil && !looksCustom {
				names = append(names, a.Editor)
				known = true
			}
			names = append(names, customLabel)
			return names, known
		}
		editorIsCustom := func() bool {
			_, known := editorNamesAndKnown()
			return a.Editor != "" && !known
		}
		editorNames := func() []string {
			a.readGeneral()
			a.readSnap()
			names, _ := editorNamesAndKnown()
			return names
		}
		editorHint := func() string {
			a.readGeneral()
			a.readSnap()
			if editorIsCustom() {
				return tilde(a.Editor, a.Home)
			}
			return locales.SettingsEditorHint()
		}
		b.rowDynamicHint("settings-editor-row", locales.SettingsEditor(), editorHint, func() {
			settingsSelect(a, func() string {
				a.readSnap()
				_, known := editorNamesAndKnown()
				switch {
				case known:
					return a.Editor
				case a.editorCustomOpen || (a.Editor != "" && !known):
					return customLabel
				default:
					return systemLabel
				}
			}, editorNames, locales.SettingsPickEditor(), func(val string) {
				switch val {
				case systemLabel:
					a.Editor = ""
					a.editorCustomOpen = false
					a.savePreferences()
				case customLabel:
					a.editorCustomOpen = true
					if editorIsCustom() {
						a.editorCustomInput = a.Editor
					} else {
						a.editorCustomInput = ""
					}
				default:
					a.Editor = val
					a.editorCustomOpen = false
					a.savePreferences()
				}
				a.Notify()
			})
		})
		ui.Show(func() bool {
			a.readGeneral()
			a.readSnap()
			return a.editorCustomOpen || editorIsCustom()
		}, func() {
			if !a.editorCustomOpen && editorIsCustom() && a.editorCustomInput == "" {
				a.editorCustomInput = a.Editor
			}
			a.customAppPathRow("settings-editor-custom", locales.SettingsEditor(), &a.editorCustomInput,
				locales.SettingsCustomEditorPlaceholder(), locales.SettingsPickEditor(),
				func(saved string) {
					a.Editor = saved
					a.editorCustomOpen = saved != ""
					a.savePreferences()
					a.Notify()
				})
		})
	})
}

func (a *App) customAppPathRow(key, targetLabel string, input *string, placeholder, pickTitle string, onSave func(string)) {
	inSig := ui.NewSignal(*input)
	ui.Watch(a.readGeneral, func(_, _ uint64) {
		inSig.Set(*input)
	})
	save := func() {
		raw := inSig.Peek()
		if strings.TrimSpace(raw) == "" {
			raw = *input
		}
		trimmed := expandHomePath(strings.TrimSpace(raw), a.Home)
		if trimmed == "" {
			return
		}
		if !validCustomApp(trimmed) {
			a.shownSettingsError = ""
			a.SettingsError = locales.SettingsCustomAppInvalid()
			a.Notify()
			return
		}
		*input = trimmed
		inSig.Set(trimmed)
		a.SettingsError = ""
		a.shownSettingsError = ""
		onSave(trimmed)
	}
	ui.Row().Key(key).Style(style.Padding(0, 16, 12, 16), style.Gap(8), style.Align(style.Center)).Children(func() {
		ui.TextInput(inSig).
			Placeholder(placeholder).
			OnSubmit(save).
			Key("input").
			Style(style.Grow(1)).
			Label(pickTitle).
			OnChange(func() { *input = inSig.Peek() })
		if a.PickPath != nil {
			ui.Button(locales.SettingsBrowse()).Key("browse").Label(locales.SettingsBrowse() + " " + targetLabel).Style(style.Height(controlHeight)).OnClick(func() {
				a.PickPath(pickTitle, false, func(path string, err error) {
					if err != nil {
						a.SettingsError = err.Error()
						a.Notify()
						return
					}
					if path != "" {
						*input = path
						inSig.Set(path)
						a.SettingsError = ""
						onSave(path)
					}
				})
			})
		}
		ui.Button(locales.SettingsSave()).Key("save").Label(locales.SettingsSave() + " " + targetLabel).
			Style(style.Height(controlHeight)).
			Disabled(func() bool { return strings.TrimSpace(inSig.Get()) == "" }).
			OnClick(save)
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

func settingsSelect[V ui.ListValue[string]](a *App, get func() string, options V, label string, onChange func(string)) ui.Element {
	sig := ui.NewSignal(ui.Untrack(get))
	ui.Watch(func() string {
		a.readGeneral()
		return get()
	}, func(v, _ string) {
		sig.Set(v)
	})
	return styledSelect(sig, options).Label(label).Style(style.Width(settingsSelectWidth)).OnChange(func() {
		onChange(sig.Peek())
	})
}

func settingRow(title, hint string, end func()) {
	ui.Row().Style(style.MinHeight(48), style.Padding(8, 14), style.Gap(8), style.Align(style.Center), style.BorderColor(pal.Divider), style.BorderWidth(1, 0, 0, 0)).Children(func() {
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(1)).Children(func() {
			ui.Text(title).Style(style.FontSize(13))
			if hint != "" {
				ui.Text(hint).Style(style.FontSize(11), style.TextColor(pal.TextFaint))
			}
		})
		if end != nil {
			end()
		}
	})
}
