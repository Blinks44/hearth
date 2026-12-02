//go:build darwin

package ui

import (
	"github.com/egoist/mygo/ui"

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

func (a *App) settingsDockRow(c *ui.Context, b *settingsCardBuilder) {
	hint := locales.SettingsDockHint()
	if !a.TrayEnabled {
		hint = locales.SettingsDockRequiresTray()
	}
	b.row(c, "settings-dock-row", locales.SettingsDockLabel(), hint, func() {
		toggle(c, "settings-dock", &a.ShowInDock).Label(locales.SettingsDockLabel()).
			Disabled(!a.TrayEnabled).OnChange(a.savePreferences)
	})
}

func (a *App) settingsCleanupProtectedRow(c *ui.Context, b *settingsCardBuilder) {
	b.rowWithIcon(c, "settings-cleanup-protected-row", "folder-open", locales.SettingsCleanupProtected(), locales.SettingsCleanupProtectedHint(), func() {
		toggle(c, "settings-cleanup-protected", &a.IncludeProtectedFolders).Label(locales.SettingsCleanupProtected()).
			OnChange(a.savePreferences)
	})
}
