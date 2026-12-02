//go:build !darwin

package ui

import (
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/locales"
)

func settingsTrayLabel() string         { return locales.SettingsTrayLabelOther() }
func settingsTrayHint() string          { return locales.SettingsTrayHintOther() }
func settingsTabTrayLabel() string      { return locales.SettingsTabTray() }
func settingsTrayPanelTitle() string    { return locales.SettingsTrayPanelTitle() }
func settingsTrayProvidersHint() string { return locales.SettingsTrayProvidersHint() }
func portsQuickTray() string            { return locales.PortsQuickTray() }
func portsQuickTrayBody() string        { return locales.PortsQuickTrayBody() }
func quotasBadgeInTray() string         { return locales.QuotasBadgeInTray() }
func quotasFilterInTray() string        { return locales.QuotasFilterInTray() }
func quotasStatInTray() string          { return locales.QuotasStatInTray() }
func quotasToggleTrayTooltip() string   { return locales.QuotasToggleTrayTooltip() }
func quotasTraySettingsLabel() string   { return locales.QuotasTraySettingsOther() }

func (a *App) settingsDockRow(*ui.Context, *settingsCardBuilder) {}

func (a *App) settingsCleanupProtectedRow(*ui.Context, *settingsCardBuilder) {}
