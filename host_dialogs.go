package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/egoist/mygo"

	"github.com/Blinks44/hearth/internal/blueprint"
	"github.com/Blinks44/hearth/internal/catalog"
	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/store"
	"github.com/Blinks44/hearth/locales"
)

func (h *appHost) wireDialogs() {
	a := h.app
	a.SaveSet = func(data []byte, done func(string, error)) { saveSet(h.win, data, done) }
	a.SaveLogs = func(name, text string, done func(string, error)) { saveLogs(h.win, name, text, done) }
	a.OpenSet = func(done func(string, []byte, error)) { openSet(h.win, done) }
	a.SaveBlueprint = func(data []byte, done func(string, error)) { saveBlueprint(h.win, data, done) }
	a.OpenBlueprint = func(done func(string, []byte, error)) { openBlueprint(h.win, done) }
	a.PickManifest = func(dir string, folder bool, done func(string, error)) { pickManifest(h.win, dir, folder, done) }
	a.OpenFolder = func(path string, done func(error)) {
		go func() {
			var err error
			if _, statErr := os.Stat(path); statErr != nil {
				err = statErr
			} else {
				err = mygo.Shell.OpenPath(path)
			}
			h.updateUI(func() { done(err) })
		}()
	}
	a.PickPath = func(title string, directory bool, done func(string, error)) {
		go func() {
			paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: h.win, Title: title, Directory: directory})
			var chosen string
			if len(paths) > 0 {
				chosen = paths[0]
			}
			h.updateUI(func() { done(chosen, err) })
		}()
	}
	a.SaveExportFile = func(defaultName, kind string, exts []string, data []byte, done func(string, error)) {
		go func() {
			dir, _ := mygo.App.Path(mygo.PathDocuments)
			var filters []mygo.FileFilter
			if len(exts) > 0 {
				filters = []mygo.FileFilter{{Name: kind, Extensions: exts}}
			}
			path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
				Parent: h.win, Title: defaultName, DefaultPath: filepath.Join(dir, defaultName),
				Filters: filters, CreateDirectories: true,
			})
			if err == nil && path != "" {
				err = os.WriteFile(path, data, 0o600)
			}
			h.updateUI(func() { done(path, err) })
		}()
	}
	a.SaveBackupPath = func(defaultName string, exts []string, done func(string, error)) {
		go func() {
			dir, _ := mygo.App.Path(mygo.PathDocuments)
			var filters []mygo.FileFilter
			if len(exts) > 0 {
				filters = []mygo.FileFilter{{Name: defaultName, Extensions: exts}}
			}
			path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
				Parent: h.win, Title: defaultName, DefaultPath: filepath.Join(dir, defaultName),
				Filters: filters, CreateDirectories: true,
			})
			h.updateUI(func() { done(path, err) })
		}()
	}
}

// applySettingsToApp copies loaded store.Settings onto the UI App state.
func (h *appHost) applySettingsToApp() {
	a := h.app
	s := h.list.settings
	a.ThemeMode, a.VersionLists, a.Hidden = s.Theme, s.VersionLists, s.Hidden
	a.HiddenCLIs = slices.Clone(s.HiddenCLIs)
	if !s.WelcomeDone {
		a.StartWelcome()
		a.OnWelcomeDone = func() {
			h.list.settings.WelcomeDone = true
			h.list.save()
			a.OnWelcomeDone = nil
		}
	}
	a.StartHidden = s.StartHidden
	a.DockerPromoHidden = s.DockerPromoHidden
	a.CleanupStaleDays = s.CleanupStaleDays
	a.CleanupMinMB = s.CleanupMinMB
	a.CleanupExclude = slices.Clone(s.CleanupExclude)
	a.IncludeProtectedFolders = s.IncludeProtectedFolders
	a.SkillRepos = slices.Clone(s.SkillRepos)
	a.OverviewPinnedTools = slices.Clone(s.OverviewPinnedTools)
	a.UpdatesPinned = slices.Clone(s.UpdatesPinned)
	a.UpdatesIgnored = slices.Clone(s.UpdatesIgnored)
	a.TrayEnabled = !s.TrayDisabled
	a.ShowInDock = !s.DockHidden || !a.TrayEnabled
	a.TraySections = slices.Clone(s.TraySections)
	a.TrayHiddenSections = slices.Clone(s.TrayHiddenSections)
	a.SidebarCollapsed = slices.Clone(s.SidebarCollapsed)
	a.QuotaOrder = slices.Clone(s.QuotaOrder)
	a.QuotaTrayHidden = slices.Clone(s.QuotaTrayHidden)
	a.QuotaHidden = slices.Clone(s.QuotaHidden)
	a.QuotaNotifyLow = s.QuotaNotifyLow == nil || *s.QuotaNotifyLow
	a.UsageBudgetDailyUSD = s.UsageBudgetDailyUSD
	a.UsageBudgetMonthlyUSD = s.UsageBudgetMonthlyUSD
	a.UsageBudgetNotify = s.UsageBudgetNotify == nil || *s.UsageBudgetNotify
	a.KubePinned, a.Terminal, a.Editor = s.KubePinned, s.Terminal, s.Editor
	a.KubePinnedContexts = slices.Clone(s.KubePinnedContexts)
	a.KubeLinks = h.list.kubeLinks()
	a.AutoScanMinutes = s.AutoScanMinutes
	a.CommandTimeoutSec = s.CommandTimeoutSec
	a.PackageTimeoutSec = s.PackageTimeoutSec
	a.GlobalShortcut = s.GlobalShortcut
	a.RecentSearches = slices.Clone(s.RecentSearches)
	a.LocalDomainZone = s.LocalDomainZone
	a.LocalProxyStandard = s.LocalProxyStandard
	a.LocalDomainRoutes = slices.Clone(s.LocalDomainRoutes)
	a.ProjectWorkspaces = cloneWorkspaces(s.ProjectWorkspaces)
	a.DatabaseProfiles = slices.Clone(s.DatabaseProfiles)
	a.DBPinnedTables = cloneStringSliceMap(s.DBPinnedTables)
	a.DBSQLHistory = cloneStringSliceMap(s.DBSQLHistory)
	a.MCPProfiles = cloneMCPProfiles(s.MCPProfiles)
	a.ActiveMCPProfile = s.ActiveMCPProfile
	a.HearthMCP = s.HearthMCP.Clone()
	a.APIEnvironments = cloneAPIEnvironments(s.APIEnvironments)
	a.APICollections = cloneAPICollections(s.APICollections)
	a.APIActiveEnvID = s.APIActiveEnvID
	a.APIProxySettings = s.APIProxySettings.Clone()
	a.ForgeHosts = slices.Clone(s.ForgeHosts)
	a.ServerProfiles = slices.Clone(s.ServerProfiles)
	run.SetTimeouts(time.Duration(a.CommandTimeoutSec)*time.Second, time.Duration(a.PackageTimeoutSec)*time.Second)
}

func cloneMCPProfiles(in []store.MCPProfile) []store.MCPProfile {
	if len(in) == 0 {
		return nil
	}
	out := make([]store.MCPProfile, len(in))
	for i := range in {
		out[i] = in[i].Clone()
	}
	return out
}

func cloneAPIEnvironments(in []store.APIEnvironment) []store.APIEnvironment {
	if len(in) == 0 {
		return nil
	}
	out := make([]store.APIEnvironment, len(in))
	for i := range in {
		out[i] = in[i].Sanitized()
	}
	return out
}

func cloneAPICollections(in []store.APICollection) []store.APICollection {
	if len(in) == 0 {
		return nil
	}
	out := make([]store.APICollection, len(in))
	for i := range in {
		out[i] = in[i].Clone()
	}
	return out
}

func cloneStringSliceMap(in map[string][]string) map[string][]string {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string][]string, len(in))
	for k, v := range in {
		if len(v) == 0 {
			continue
		}
		out[k] = slices.Clone(v)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func cloneWorkspaces(in []store.ProjectWorkspace) []store.ProjectWorkspace {
	if len(in) == 0 {
		return nil
	}
	out := make([]store.ProjectWorkspace, len(in))
	for i := range in {
		out[i] = in[i].Clone()
	}
	return out
}

func (h *appHost) onSettingsChanged() {
	a := h.app
	s := &h.list.settings
	onlineChanged := s.VersionLists != a.VersionLists
	excludeChanged := !slices.Equal(s.CleanupExclude, a.CleanupExclude)
	protectedChanged := s.IncludeProtectedFolders != a.IncludeProtectedFolders
	autoScanChanged := s.AutoScanMinutes != a.AutoScanMinutes
	timeoutsChanged := s.CommandTimeoutSec != a.CommandTimeoutSec || s.PackageTimeoutSec != a.PackageTimeoutSec
	shortcutChanged := s.GlobalShortcut != a.GlobalShortcut
	localDomainZoneChanged := s.LocalDomainZone != a.LocalDomainZone
	localDomainChanged := localDomainZoneChanged || s.LocalProxyStandard != a.LocalProxyStandard || !slices.Equal(s.LocalDomainRoutes, a.LocalDomainRoutes)
	workspacesChanged := !store.WorkspacesEqual(s.ProjectWorkspaces, a.ProjectWorkspaces)
	if !a.TrayEnabled {
		a.ShowInDock = true
	}
	s.Theme, s.VersionLists, s.Hidden = a.ThemeMode, a.VersionLists, a.Hidden
	s.HiddenCLIs = slices.Clone(a.HiddenCLIs)
	s.StartHidden = a.StartHidden
	s.DockerPromoHidden = a.DockerPromoHidden
	s.CleanupStaleDays = a.CleanupStaleDays
	s.CleanupMinMB = a.CleanupMinMB
	s.CleanupExclude = slices.Clone(a.CleanupExclude)
	s.IncludeProtectedFolders = a.IncludeProtectedFolders
	s.SkillRepos = slices.Clone(a.SkillRepos)
	s.OverviewPinnedTools = slices.Clone(a.OverviewPinnedTools)
	s.UpdatesPinned = slices.Clone(a.UpdatesPinned)
	s.UpdatesIgnored = slices.Clone(a.UpdatesIgnored)
	s.TrayDisabled = !a.TrayEnabled
	s.DockHidden = !a.ShowInDock
	s.TraySections = slices.Clone(a.TraySections)
	s.TrayHiddenSections = slices.Clone(a.TrayHiddenSections)
	s.SidebarCollapsed = slices.Clone(a.SidebarCollapsed)
	s.QuotaOrder = slices.Clone(a.QuotaOrder)
	s.QuotaTrayHidden = slices.Clone(a.QuotaTrayHidden)
	s.QuotaHidden = slices.Clone(a.QuotaHidden)
	notifyLow := a.QuotaNotifyLow
	s.QuotaNotifyLow = &notifyLow
	s.UsageBudgetDailyUSD = a.UsageBudgetDailyUSD
	s.UsageBudgetMonthlyUSD = a.UsageBudgetMonthlyUSD
	budgetNotify := a.UsageBudgetNotify
	s.UsageBudgetNotify = &budgetNotify
	s.KubePinned, s.Terminal, s.Editor = a.KubePinned, a.Terminal, a.Editor
	s.KubePinnedContexts = slices.Clone(a.KubePinnedContexts)
	s.AutoScanMinutes = a.AutoScanMinutes
	s.CommandTimeoutSec = a.CommandTimeoutSec
	s.PackageTimeoutSec = a.PackageTimeoutSec
	s.GlobalShortcut = a.GlobalShortcut
	s.RecentSearches = slices.Clone(a.RecentSearches)
	s.LocalDomainZone = a.LocalDomainZone
	s.LocalProxyStandard = a.LocalProxyStandard
	s.LocalDomainRoutes = slices.Clone(a.LocalDomainRoutes)
	s.ProjectWorkspaces = cloneWorkspaces(a.ProjectWorkspaces)
	s.DatabaseProfiles = slices.Clone(a.DatabaseProfiles)
	s.DBPinnedTables = cloneStringSliceMap(a.DBPinnedTables)
	s.DBSQLHistory = cloneStringSliceMap(a.DBSQLHistory)
	s.MCPProfiles = cloneMCPProfiles(a.MCPProfiles)
	s.ActiveMCPProfile = a.ActiveMCPProfile
	s.HearthMCP = a.HearthMCP.Clone()
	s.APIEnvironments = cloneAPIEnvironments(a.APIEnvironments)
	s.APICollections = cloneAPICollections(a.APICollections)
	s.APIActiveEnvID = a.APIActiveEnvID
	s.APIProxySettings = a.APIProxySettings.Clone()
	s.ForgeHosts = slices.Clone(a.ForgeHosts)
	s.ServerProfiles = slices.Clone(a.ServerProfiles)

	h.syncUIHints()
	mygo.Theme.SetSource(mygo.ThemeSource(a.ThemeMode))
	if h.tray != nil {
		h.tray.sync(a.TrayEnabled)
	}
	prevPolicy := mygo.App.ActivationPolicy()
	syncDockIcon(a.TrayEnabled, a.ShowInDock, h.win.IsVisible())
	if mygo.App.ActivationPolicy() != prevPolicy && h.win.IsVisible() {
		h.win.Show()
		h.win.Focus()
	}
	if timeoutsChanged {
		run.SetTimeouts(time.Duration(a.CommandTimeoutSec)*time.Second, time.Duration(a.PackageTimeoutSec)*time.Second)
	}
	if autoScanChanged {
		h.syncAutoScan(a.AutoScanMinutes)
	}
	if shortcutChanged {
		h.applyGlobalShortcut(a.GlobalShortcut)
	}
	h.list.save()
	h.checkUsageBudgetNotifications()
	if onlineChanged {
		h.fetchVersions(false)
		h.fetchPackages(false)
	}
	if (excludeChanged || protectedChanged) && a.Snapshot != nil {
		h.countSizes(a.Snapshot)
	}
	if localDomainChanged {
		if localDomainZoneChanged || s.LocalDomainZone == "test" {
			h.refreshLocalDomainStatus()
		}
		h.reconcileLocalProxy()
	}
	if workspacesChanged && h.tray != nil {
		h.tray.invalidatePopover()
	}
}

// setFilter is the filter of a set's file in the open and save dialogs.
func setFilter() []mygo.FileFilter {
	return []mygo.FileFilter{{Name: locales.SetFileKind(), Extensions: []string{"json"}}}
}

// saveSet asks where to save a set and writes data there, giving done the
// file through win.Update; "" when the user canceled.
func saveSet(win *mygo.Window, data []byte, done func(path string, err error)) {
	go func() {
		// In Documents: without a folder macOS offers the disk's root,
		// where the user cannot write.
		dir, _ := mygo.App.Path(mygo.PathDocuments)
		path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
			Parent: win, Title: locales.SetSaveTitle(), DefaultPath: filepath.Join(dir, catalog.SetName), Filters: setFilter(), CreateDirectories: true,
		})
		if err == nil && path != "" {
			err = os.WriteFile(path, data, 0o644)
		}
		win.Update(func() { done(path, err) })
	}()
}

func saveLogs(win *mygo.Window, name, text string, done func(string, error)) {
	go func() {
		dir, _ := mygo.App.Path(mygo.PathDocuments)
		path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
			Parent: win, Title: locales.KubeLogsSave(), DefaultPath: filepath.Join(dir, name),
			Filters:           []mygo.FileFilter{{Name: locales.KubeLogsFileKind(), Extensions: []string{"log"}}},
			CreateDirectories: true,
		})
		if err == nil && path != "" {
			if writeErr := store.WriteFile(filepath.Dir(path), filepath.Base(path), []byte(text)); writeErr != nil {
				err = fmt.Errorf("write log: %w", writeErr)
			}
		}
		win.Update(func() { done(path, err) })
	}()
}

// openSet asks for a set's file and reads it, giving done the file and
// what it holds through win.Update; "" when the user canceled.
func openSet(win *mygo.Window, done func(path string, data []byte, err error)) {
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: win, Title: locales.SetOpenTitle(), Filters: setFilter()})
		if err != nil {
			log.Print(err)
		}
		if len(paths) == 0 {
			win.Update(func() { done("", nil, err) })
			return
		}
		data, err := os.ReadFile(paths[0])
		win.Update(func() { done(paths[0], data, err) })
	}()
}

func pickManifest(win *mygo.Window, dir string, folder bool, done func(string, error)) {
	go func() {
		opts := mygo.OpenDialogOptions{Parent: win, DefaultPath: dir, Directory: folder, Title: locales.KubeApplyChooseFolder()}
		if !folder {
			opts.Title = locales.KubeApplyChooseFile()
			opts.Filters = []mygo.FileFilter{{Name: locales.KubeApplySource(), Extensions: []string{"yaml", "yml", "json"}}}
		}
		paths, err := mygo.Dialog.Open(opts)
		var path string
		if len(paths) > 0 {
			path = paths[0]
		}
		win.Update(func() { done(path, err) })
	}()
}

func blueprintSaveFilter() []mygo.FileFilter {
	return []mygo.FileFilter{{Name: locales.BlueprintFileKind(), Extensions: []string{"yaml", "yml"}}}
}

func blueprintOpenFilter() []mygo.FileFilter {
	return []mygo.FileFilter{{Name: locales.BlueprintFileKind(), Extensions: []string{"yaml", "yml", "json"}}}
}

// saveBlueprint asks where to save hearth-blueprint.yaml and writes data there,
// reporting the chosen path through win.Update; "" when canceled.
func saveBlueprint(win *mygo.Window, data []byte, done func(path string, err error)) {
	go func() {
		dir, _ := mygo.App.Path(mygo.PathDocuments)
		path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
			Parent:            win,
			Title:             locales.BlueprintSaveTitle(),
			DefaultPath:       filepath.Join(dir, blueprint.FileName),
			Filters:           blueprintSaveFilter(),
			CreateDirectories: true,
		})
		if err == nil && path != "" {
			err = os.WriteFile(path, data, 0o644)
		}
		win.Update(func() { done(path, err) })
	}()
}

// openBlueprint asks for a blueprint YAML or legacy hearth-set.json file,
// reads it off the UI thread, and reports the bytes through win.Update.
func openBlueprint(win *mygo.Window, done func(path string, data []byte, err error)) {
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:  win,
			Title:   locales.BlueprintOpenTitle(),
			Filters: blueprintOpenFilter(),
		})
		if err != nil {
			log.Print(err)
		}
		if len(paths) == 0 {
			win.Update(func() { done("", nil, err) })
			return
		}
		data, err := os.ReadFile(paths[0])
		win.Update(func() { done(paths[0], data, err) })
	}()
}
