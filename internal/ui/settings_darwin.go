//go:build darwin

package ui

import (
	"github.com/Blinks44/hearth/locales"
)

func settingsTrayLabel() string         { return locales.SettingsTrayLabelMac() }
func settingsTrayHint() string          { return locales.SettingsTrayHintMac() }
func settingsTabTrayLabel() string      { return locales.SettingsTabMenuBar() }
func settingsTrayPanelTitle() string    { return locales.SettingsMenuBarPanelTitle() }
func settingsTrayProvidersHint() string { return locales.SettingsMenuBarProvidersHint() }
func portsQuickTray() string            { return locales.PortsQuickMenuBar() }
func portsQuickTrayBody() string        { return locales.PortsQuickMenuBarBody() }
func quotasBadgeInTray() string         { return locales.QuotasBadgeInMenuBar() }
func quotasFilterInTray() string        { return locales.QuotasFilterInMenuBar() }
func quotasStatInTray() string          { return locales.QuotasStatInMenuBar() }
func quotasToggleTrayTooltip() string   { return locales.QuotasToggleMenuBarTooltip() }
func quotasTraySettingsLabel() string   { return locales.QuotasTraySettingsMac() }

func (a *App) settingsDockRow(b *settingsCardBuilder) {
	showDockSig := boundSignal(func() bool {
		a.readGeneral()
		return a.ShowInDock
	}, func(v bool) {
		a.ShowInDock = v
		a.savePreferences()
	})
	hint := func() string {
		a.readGeneral()
		if !a.TrayEnabled {
			return locales.SettingsDockRequiresTray()
		}
		return locales.SettingsDockHint()
	}
	b.rowDynamicHint("settings-dock-row", locales.SettingsDockLabel(), hint, func() {
		toggle("settings-dock", showDockSig).Label(locales.SettingsDockLabel()).
			Disabled(func() bool { a.readGeneral(); return !a.TrayEnabled })
	})
}

func (a *App) settingsCleanupProtectedRow(b *settingsCardBuilder) {
	protectedSig := boundSignal(func() bool {
		a.readGeneral()
		return a.IncludeProtectedFolders
	}, func(v bool) {
		a.IncludeProtectedFolders = v
		a.savePreferences()
	})
	b.rowWithIcon("settings-cleanup-protected-row", "folder-open", locales.SettingsCleanupProtected(), locales.SettingsCleanupProtectedHint(), func() {
		toggle("settings-cleanup-protected", protectedSig).Label(locales.SettingsCleanupProtected())
	})
}
