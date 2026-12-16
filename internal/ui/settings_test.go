package ui

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/issues"
	"github.com/Blinks44/hearth/internal/projects"
	"github.com/Blinks44/hearth/locales"
)

func clickSettingsTab(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	info, ok := tt.AccessByRole(ui.RoleRadio, label)
	if !ok {
		info, ok = tt.AccessByRole(ui.RoleTab, label)
	}
	if !ok {
		t.Fatalf("missing settings tab %q; texts=%q", label, tt.Texts())
	}
	tt.ClickAt(ui.Point{X: info.Bounds.X + info.Bounds.W/2, Y: info.Bounds.Y + info.Bounds.H/2})
	tt.Frame()
}

func TestSettingsPage(t *testing.T) {
	a := NewApp()
	a.Home = home
	a.CachePath = home + "/Library/Caches/Hearth/versions"
	a.Projects = []projects.Project{{Dir: home + "/dev/hearth"}}
	saved, cleared, removed := 0, 0, ""
	a.OnSettings = func() { saved++ }
	a.ClearCache = func() { cleared++ }
	a.OnLocale = func(lang string) {
		if lang != "ru" {
			t.Fatal(lang)
		}
	}
	a.RemoveProject = func(dir string) { removed = dir; a.Projects = nil }
	a.router.Push(settings.path)
	tt := ui.NewTester(a.View, 1280, 820)
	a.NotifyAll()
	tt.Advance(time.Second)
	screenshot(t, tt, "settings")
	for _, text := range []string{"Interface language", "Theme", "Version lists and package updates"} {
		if !tt.HasText(text) {
			t.Fatalf("missing %q: %q", text, tt.Texts())
		}
	}
	if err := tt.Click("Allow version lists and package update checks"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.VersionLists || saved != 1 {
		t.Fatalf("network toggle: %v, saves %d", a.VersionLists, saved)
	}

	// Switch to Data & About tab for cache and licenses.
	clickSettingsTab(t, tt, locales.SettingsTabData())
	for _, text := range []string{"Version and update cache", "Development build"} {
		if !tt.HasText(text) {
			t.Fatalf("missing %q on Data & About tab: %q", text, tt.Texts())
		}
	}
	if err := tt.Click("Open"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	screenshot(t, tt, "settings-licenses")
	if !strings.Contains(strings.Join(tt.Texts(), "\n"), "SIL Open Font License") || !tt.HasText("Licenses") {
		t.Fatalf("licenses dialog: %q", tt.Texts())
	}
	if err := tt.Click("Close"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if a.licensesOpen {
		t.Fatal("licenses dialog did not close")
	}
	if err := tt.Click("Clear cache"); err != nil {
		t.Fatal(err)
	}
	if cleared != 1 {
		t.Fatal("cache action not called")
	}

	// Switch to Projects & Cleanup tab for tracked projects.
	clickSettingsTab(t, tt, locales.SettingsTabProjects())
	if !tt.HasText("hearth") {
		t.Fatalf("missing tracked project on Projects & Cleanup tab: %q", tt.Texts())
	}
	if err := tt.Click("Remove from list"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if removed != home+"/dev/hearth" || tt.HasText("hearth") {
		t.Fatal("project removal did not update settings")
	}

	// Switch back to General tab for theme and language.
	clickSettingsTab(t, tt, locales.SettingsTabGeneral())
	if err := tt.Click("Choose theme"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Dark"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if a.ThemeMode != "dark" || saved != 2 {
		t.Fatalf("theme %s, saves %d", a.ThemeMode, saved)
	}
	// mygo applies the saved theme to the whole app; the tester shows it
	// as the system's appearance.
	tt.SetDark(true)
	tt.Frame()
	screenshot(t, tt, "settings-dark")
	tt.SetDark(false)
	a.SettingsNotice = "Cache cleared"
	a.NotifyAll()
	tt.Frame()
	if err := tt.Click("Choose interface language"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Русский"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.Locale != "ru" || a.SettingsNotice != "" {
		t.Fatal(a.Locale, a.SettingsNotice)
	}
	if err := tt.Click("Choose theme"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyHome)
	tt.Key(0, ui.KeyEnter)
	tt.Advance(time.Second)
	if a.ThemeMode != "system" {
		t.Fatal(a.ThemeMode)
	}
}

// The language menu lists every catalog in its own language, and the
// languages an AI translated say so under the setting.
func TestSettingsLanguages(t *testing.T) {
	i18n.SetLocaleFunc(func() string { return "zh-Hans" })
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	a := NewApp()
	a.Locale = "zh-Hans"
	var chosen string
	a.OnLocale = func(lang string) { chosen = lang }
	a.router.Push(settings.path)
	tt := ui.NewTester(a.View, 1280, 820)
	a.NotifyAll()
	tt.Advance(time.Second)
	screenshot(t, tt, "settings-zh")
	for _, text := range []string{"界面语言", "中文（简体）", "由 AI 翻译：可能不准确"} {
		if !tt.HasText(text) {
			t.Fatalf("missing %q: %q", text, tt.Texts())
		}
	}
	if err := tt.Click("选择界面语言"); err != nil {
		t.Fatal(err)
	}
	for _, name := range languageNames {
		if !tt.HasText(name) {
			t.Fatalf("menu lacks %q: %q", name, tt.Texts())
		}
	}
	if err := tt.Click("Deutsch"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.Locale != "de" || chosen != "de" {
		t.Fatal(a.Locale, chosen)
	}
}

func TestSettingsFoldersCustomAppsAndHiddenIssues(t *testing.T) {
	dir := t.TempDir()
	a := NewApp()
	a.Home = dir
	a.CachePath = filepath.Join(dir, "Library", "Caches", "Hearth", "versions")
	a.DataDir = filepath.Join(dir, "Library", "Application Support", "Hearth")
	a.LogsDir = filepath.Join(dir, "Library", "Logs", "Hearth")
	a.SkillBackups = filepath.Join(dir, "Library", "Application Support", "Hearth", "skill-backups")
	a.Terminals = []string{"Terminal", "Ghostty"}
	a.Snapshot = &inventory.Snapshot{
		TerminalPath: []inventory.PathEntry{
			{Dir: "/opt/homebrew/bin"},
			{Dir: filepath.Join(dir, "gone", "bin"), Missing: true},
		},
		GUIPath: []inventory.PathEntry{{Dir: "/usr/bin"}},
	}
	var opened []string
	var missingErr error
	a.OpenFolder = func(path string, done func(error)) {
		opened = append(opened, path)
		done(missingErr)
	}
	var picked string
	a.PickPath = func(_ string, directory bool, done func(string, error)) {
		if directory {
			t.Error("expected file picker for custom app")
		}
		done(picked, nil)
	}
	saves := 0
	a.OnSettings = func() { saves++ }

	a.router.Push(settings.path)
	tt := ui.NewTester(a.View, 1280, 820)
	a.NotifyAll()
	tt.Advance(time.Second)

	// Populate Hidden with one active issue from the snapshot and one stale/inactive key.
	// Inspect the actual active issue key generated by a.issues so the test stays realistic.
	activeIssues, _ := a.visibleIssues(a.issues())
	if len(activeIssues) == 0 {
		t.Fatal("expected at least one issue in test snapshot")
	}
	activeKey := activeIssues[0].key
	activeTitle := activeIssues[0].title
	a.Hidden = []string{activeKey, "stale-issue-key"}
	a.NotifyAll()
	tt.Frame()
	tt.Advance(time.Second)

	// 1. Folders card on Data & About tab: open Data, Logs, Backups; check missing folder error feedback.
	clickSettingsTab(t, tt, locales.SettingsTabData())
	for _, tc := range []struct {
		label string
		want  string
	}{
		{locales.SettingsOpen() + " " + locales.SettingsDataDir(), a.DataDir},
		{locales.SettingsOpen() + " " + locales.SettingsLogsDir(), a.LogsDir},
		{locales.SettingsOpen() + " " + locales.SettingsBackupsDir(), a.SkillBackups},
	} {
		if err := tt.Click(tc.label); err != nil {
			t.Fatalf("click %q: %v", tc.label, err)
		}
		tt.Frame()
		if len(opened) == 0 || opened[len(opened)-1] != tc.want {
			t.Fatalf("opened = %v, want last %q", opened, tc.want)
		}
	}
	missingErr = os.ErrNotExist
	if err := tt.Click(locales.SettingsOpen() + " " + locales.SettingsBackupsDir()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText(locales.SettingsFolderMissing(tilde(a.SkillBackups, a.Home))) {
		t.Fatalf("missing folder error not shown: %q", a.SettingsError)
	}
	a.SettingsError = ""
	missingErr = nil
	a.NotifyAll()
	tt.Advance(11 * time.Second)
	tt.Frame()

	// 2. Custom terminal path on General tab via select + input + Save (expands ~).
	clickSettingsTab(t, tt, locales.SettingsTabGeneral())
	if err := tt.Click(locales.SettingsPickTerminal()); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click(locales.SettingsCustomPath()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	a.terminalCustomInput = "~/bin/myterm"
	a.NotifyAll()
	tt.Frame()
	if err := tt.Click(locales.SettingsSave() + " " + locales.SettingsTerminal()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	wantTerm := filepath.Join(dir, "bin", "myterm")
	if a.Terminal != wantTerm {
		t.Fatalf("Terminal = %q, want %q", a.Terminal, wantTerm)
	}

	// 3. Custom editor path via select + Browse… picker; chosenEditor() returns it.
	if err := tt.Click(locales.SettingsPickEditor()); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click(locales.SettingsCustomPath()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	picked = filepath.Join(a.Home, "CustomEdit.app")
	browseEditor := locales.SettingsBrowse() + " " + locales.SettingsEditor()
	if b, ok := tt.Find(browseEditor); ok && b.Y+b.H > 780 {
		tt.Scroll(ui.Point{X: b.X + b.W/2, Y: 400}, 0, b.Y-400)
		tt.Frame()
	}
	if err := tt.Click(browseEditor); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.Editor != picked {
		t.Fatalf("Editor = %q, want %q", a.Editor, picked)
	}
	ed, ok := a.chosenEditor()
	if !ok || ed.Path != picked {
		t.Fatalf("chosenEditor() = (%+v, %v), want path %q", ed, ok, picked)
	}

	// Verify all Select controls on General tab align on the exact same vertical rail.
	langSel, okL := tt.Find(locales.SettingsChooseLanguage())
	themeSel, okTh := tt.Find(locales.SettingsChooseTheme())
	termSel, okT := tt.Find(locales.SettingsPickTerminal())
	edSel, okE := tt.Find(locales.SettingsPickEditor())
	if !okL || !okTh || !okT || !okE {
		t.Fatalf("missing select controls: lang=%v theme=%v term=%v ed=%v", okL, okTh, okT, okE)
	}
	if langSel.X != themeSel.X || themeSel.X != termSel.X || termSel.X != edSel.X ||
		langSel.W != themeSel.W || themeSel.W != termSel.W || termSel.W != edSel.W {
		t.Fatalf("select alignment drift: lang=(%.1f,%.1f) theme=(%.1f,%.1f) term=(%.1f,%.1f) ed=(%.1f,%.1f)",
			langSel.X, langSel.W, themeSel.X, themeSel.W, termSel.X, termSel.W, edSel.X, edSel.W)
	}
	screenshot(t, tt, "settings-full")
	narrow := ui.NewTester(a.View, 1000, 680)
	narrow.Advance(time.Second)
	screenshot(t, narrow, "settings-narrow")

	// 4. Hidden issues list on Projects & Cleanup tab: restore one selectively, then restore all.
	clickSettingsTab(t, tt, locales.SettingsTabProjects())
	if !tt.HasText(activeTitle) || !tt.HasText("stale-issue-key") || !tt.HasText(locales.SettingsHiddenInactive()) {
		t.Fatalf("hidden issues list incomplete: %q", tt.Texts())
	}
	if err := tt.Click(locales.ProblemsRestore() + " " + activeTitle); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !slices.Equal(a.Hidden, []string{"stale-issue-key"}) {
		t.Fatalf("after selective restore: Hidden = %v", a.Hidden)
	}
	if err := tt.Click(locales.ProblemsRestoreAll()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(a.Hidden) != 0 || !tt.HasText(locales.SettingsNoHiddenIssues()) {
		t.Fatalf("after restore all: Hidden = %v", a.Hidden)
	}
	if saves < 4 {
		t.Fatalf("expected settings saves >= 4, got %d", saves)
	}
}

func TestSettingsTrayAndLogin(t *testing.T) {
	a := NewApp()
	a.TrayEnabled = true
	saves := 0
	a.OnSettings = func() { saves++ }
	var loginCalls []bool
	var loginErr error
	a.OnOpenAtLogin = func(enabled bool) error {
		loginCalls = append(loginCalls, enabled)
		return loginErr
	}
	a.router.Push(settings.path)
	tt := ui.NewTester(a.View, 1280, 820)
	a.NotifyAll()
	tt.Advance(time.Second)
	clickSettingsTab(t, tt, settingsTabTrayLabel())

	clickSwitch := func(name string) {
		t.Helper()
		info, ok := tt.AccessByRole(ui.RoleSwitch, name)
		if !ok {
			t.Fatalf("missing switch %q", name)
		}
		tt.ClickAt(ui.Point{X: info.Bounds.X + info.Bounds.W/2, Y: info.Bounds.Y + info.Bounds.H/2})
		tt.Frame()
	}

	if !tt.HasText(locales.SettingsSystemSection()) {
		t.Fatalf("missing system section: %q", tt.Texts())
	}
	clickSwitch(settingsTrayLabel())
	if a.TrayEnabled || saves != 1 {
		t.Fatalf("tray toggle: enabled=%v saves=%d", a.TrayEnabled, saves)
	}
	clickSwitch(locales.SettingsOpenAtLogin())
	if !a.OpenAtLogin || !slices.Equal(loginCalls, []bool{true}) {
		t.Fatalf("open at login: enabled=%v calls=%v", a.OpenAtLogin, loginCalls)
	}
	// Error from OS must roll back the switch and show SettingsError.
	loginErr = os.ErrPermission
	clickSwitch(locales.SettingsOpenAtLogin())
	if !a.OpenAtLogin || a.SettingsError == "" {
		t.Fatalf("expected rollback on error: enabled=%v err=%q", a.OpenAtLogin, a.SettingsError)
	}
}

func TestSettingsAppUpdate(t *testing.T) {
	a := NewApp()
	a.AppVersion = "1.0.0"
	a.AppUpdateEnabled = true
	a.AppUpdateAutoCheck = true
	var checks int
	var autoCalls []bool
	a.CheckAppUpdate = func() { checks++ }
	a.OnAppUpdateAutoCheck = func(on bool) { autoCalls = append(autoCalls, on) }
	a.router.Push(settings.path)

	tt := ui.NewTester(a.View, 1280, 820)
	a.NotifyAll()
	tt.Advance(time.Second)
	clickSettingsTab(t, tt, locales.SettingsTabData())

	if !tt.HasText("1.0.0") || !tt.HasText(locales.AppUpdateCheckButton()) || !tt.HasText(locales.AppUpdateAutoCheck()) {
		t.Fatalf("missing app update controls: %q", tt.Texts())
	}
	if err := tt.Click(locales.AppUpdateCheckButton()); err != nil {
		t.Fatal(err)
	}
	if checks != 1 {
		t.Fatalf("checks = %d, want 1", checks)
	}

	info, ok := tt.AccessByRole(ui.RoleSwitch, locales.AppUpdateAutoCheck())
	if !ok {
		t.Fatalf("missing auto-check switch")
	}
	tt.ClickAt(ui.Point{X: info.Bounds.X + info.Bounds.W/2, Y: info.Bounds.Y + info.Bounds.H/2})
	tt.Frame()
	if a.AppUpdateAutoCheck || !slices.Equal(autoCalls, []bool{false}) {
		t.Fatalf("auto-check toggle: enabled=%v calls=%v", a.AppUpdateAutoCheck, autoCalls)
	}

	// When a newer version is available, the button switches to Update… and subtitle names the version.
	a.AppUpdateAvailable = "1.1.0"
	a.NotifyAll()
	tt.Frame()
	if !tt.HasText(locales.AppUpdateAvailableShort("1.1.0")) || !tt.HasText(locales.AppUpdateInstallButton()) {
		t.Fatalf("missing available update state: %q", tt.Texts())
	}
	if err := tt.Click(locales.AppUpdateInstallButton()); err != nil {
		t.Fatal(err)
	}
	if checks != 2 {
		t.Fatalf("checks after Update… click = %d, want 2", checks)
	}
}

func TestSettingsCleanupThresholdsClearStaleAndResetBanners(t *testing.T) {
	a := NewApp()
	a.Home = home
	a.Snapshot = calmSnapshot()
	a.Snapshot.MCP = []inventory.MCPServer{
		{Name: "broken", Agent: "claude", Transport: "stdio", Command: "missing-bin", Missing: true},
	}
	a.StartHidden = true
	a.DockerPromoHidden = true
	a.Hidden = []string{
		string(issues.MCPMissing),
		string(issues.SkillCopies),
		"stale-old-key",
	}
	saved := 0
	a.OnSettings = func() { saved++ }
	a.router.Push("/settings")
	tt := ui.NewTester(a.View, 1280, 820)
	a.NotifyAll()
	tt.Advance(time.Second)

	// Reset dismissed banners lives on General tab and restores StartHidden and DockerPromoHidden.
	hasTexts(t, tt, locales.SettingsResetBanners())
	if err := tt.Click(locales.SettingsResetBannersAction()); err != nil {
		t.Fatalf("click Show again: %v", err)
	}
	tt.Frame()
	if a.StartHidden || a.DockerPromoHidden {
		t.Fatalf("banners not reset: StartHidden=%v DockerPromoHidden=%v", a.StartHidden, a.DockerPromoHidden)
	}

	// Switch to Projects & Cleanup tab for cleanup thresholds and hidden issues.
	clickSettingsTab(t, tt, locales.SettingsTabProjects())
	hasTexts(t, tt,
		locales.SettingsCleanup(),
		locales.SettingsHiddenGroupSkillCopies(),
		locales.SettingsHiddenClearStale(2),
	)

	// Verify both Cleanup selects align on the exact same vertical rail.
	staleSel, okS := tt.Find(locales.SettingsCleanupStale())
	minSel, okM := tt.Find(locales.SettingsCleanupMinSize())
	if !okS || !okM {
		t.Fatalf("missing cleanup selects: stale=%v min=%v", okS, okM)
	}
	if staleSel.X != minSel.X || staleSel.W != minSel.W {
		t.Fatalf("cleanup select alignment drift: stale=(%.1f,%.1f) min=(%.1f,%.1f)",
			staleSel.X, staleSel.W, minSel.X, minSel.W)
	}

	// Clear stale removes inactive keys while keeping active group-hidden mcp-missing.
	if err := tt.Click(locales.SettingsHiddenClearStale(2)); err != nil {
		t.Fatalf("click Clear stale: %v", err)
	}
	tt.Frame()
	if !slices.Equal(a.Hidden, []string{string(issues.MCPMissing)}) {
		t.Fatalf("Hidden after Clear stale = %q, want [%s]", a.Hidden, issues.MCPMissing)
	}

	// Cleanup settings: stale days, min size, and excluded $HOME folder add & remove.
	if err := tt.Click(locales.SettingsCleanupDays(180)); err != nil {
		t.Fatalf("open stale select: %v", err)
	}
	if err := tt.Click(locales.SettingsCleanupDays(30)); err != nil {
		t.Fatalf("choose 30 days: %v", err)
	}
	tt.Frame()
	if a.CleanupStaleDays != 30 {
		t.Fatalf("CleanupStaleDays = %d, want 30", a.CleanupStaleDays)
	}

	if err := tt.Click(formatBytes(1_000_000)); err != nil {
		t.Fatalf("open min size select: %v", err)
	}
	if err := tt.Click(formatBytes(50_000_000)); err != nil {
		t.Fatalf("choose 50 MB: %v", err)
	}
	tt.Frame()
	if a.CleanupMinMB != 50 {
		t.Fatalf("CleanupMinMB = %d, want 50", a.CleanupMinMB)
	}

	a.cleanupExcludeInput = "~/archive"
	a.NotifyAll()
	tt.Frame()
	if err := tt.Click(locales.SettingsCleanupExcludeAdd()); err != nil {
		t.Fatalf("click Add exclude: %v", err)
	}
	tt.Frame()
	wantExclude := filepath.Join(home, "archive")
	if !slices.Equal(a.CleanupExclude, []string{wantExclude}) {
		t.Fatalf("CleanupExclude = %q, want [%s]", a.CleanupExclude, wantExclude)
	}
	if err := tt.Click(locales.RemoveFromList() + " " + filepath.FromSlash("~/archive")); err != nil {
		t.Fatalf("remove exclude: %v", err)
	}
	tt.Frame()
	if len(a.CleanupExclude) != 0 || saved < 5 {
		t.Fatalf("CleanupExclude=%q saved=%d", a.CleanupExclude, saved)
	}
}

func TestSettingsTabsLayoutAndQuotasShortcut(t *testing.T) {
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })

	for _, tc := range []struct {
		name   string
		locale string
		width  int
		height int
		dark   bool
	}{
		{"en_standard_light", "en", 1280, 820, false},
		{"ru_standard_dark", "ru", 1280, 820, true},
		{"ru_narrow_light", "ru", 1000, 680, false},
		{"de_narrow_light", "de", 1000, 680, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			loc := tc.locale
			i18n.SetLocaleFunc(func() string { return loc })

			a := NewApp()
			a.Home = home
			a.Locale = loc
			a.AppVersion = "1.2.0"
			a.AppUpdateAvailable = "1.3.0"
			a.CachePath = home + "/Library/Caches/Hearth/versions"
			a.DataDir = home + "/Library/Application Support/Hearth"
			a.LogsDir = home + "/Library/Logs/Hearth"
			a.Projects = []projects.Project{{Dir: home + "/dev/hearth"}}
			a.Snapshot = calmSnapshot()
			a.OpenSettings()

			tt := ui.NewTester(a.View, float32(tc.width), float32(tc.height))
			if tc.dark {
				tt.SetDark(true)
			}
			a.NotifyAll()
			tt.Advance(time.Second)

			tabLabels := []string{
				locales.SettingsTabGeneral(),
				settingsTabTrayLabel(),
				locales.SettingsTabProjects(),
				locales.SettingsTabData(),
			}
			for _, lbl := range tabLabels {
				clickSettingsTab(t, tt, lbl)
				for _, node := range tt.AccessAll() {
					if node.Bounds.W <= 0 || node.Bounds.H <= 0 {
						continue
					}
					if node.Bounds.X+node.Bounds.W > float32(tc.width)+1 {
						t.Errorf("[%s/%s] node %q overflows width %d: x=%.1f w=%.1f",
							tc.name, lbl, node.Name, tc.width, node.Bounds.X, node.Bounds.W)
					}
				}
			}
		})
	}

	// OpenSettingsTab jumps straight to Tray/Menu Bar & Startup tab (used by Quotas sidebar link).
	i18n.SetLocaleFunc(nil)
	a := NewApp()
	a.Snapshot = calmSnapshot()
	a.OpenSettingsTab(settingsTabTray)
	tt := ui.NewTester(a.View, 1280, 820)
	a.NotifyAll()
	tt.Advance(time.Second)
	if a.settingsTab != settingsTabTray || !tt.HasText(settingsTrayPanelTitle()) {
		t.Fatalf("expected Tray/Menu Bar tab active; tab=%d texts=%q", a.settingsTab, tt.Texts())
	}
}

func TestSettingsRightRailAlignmentAndUniformButtons(t *testing.T) {
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	i18n.SetLocaleFunc(func() string { return "ru" })

	a := NewApp()
	a.Locale = "ru"
	a.Home = home
	a.StartHidden = true
	a.Snapshot = calmSnapshot()
	a.Snapshot.MCP = []inventory.MCPServer{
		{Name: "broken", Agent: "claude", Transport: "stdio", Command: "missing-bin", Missing: true},
	}
	a.Hidden = []string{string(issues.MCPMissing)}
	a.Projects = []projects.Project{{Dir: home + "/dev/hearth"}}
	a.FindProjects = func() {}
	a.ChooseFolder = func() {}
	a.PickPath = func(string, bool, func(string, error)) {}
	a.OpenSettings()

	tt := ui.NewTester(a.View, 1280, 1080)
	a.NotifyAll()
	tt.Advance(time.Second)

	// General tab: selects share settingsSelectWidth and action buttons align on
	// the exact same right rail with natural width and uniform controlHeight.
	langSel, okL := tt.AccessByRole(ui.RolePopUpButton, locales.SettingsChooseLanguage())
	themeSel, okT := tt.AccessByRole(ui.RolePopUpButton, locales.SettingsChooseTheme())
	showAgain, okS := tt.AccessByRole(ui.RoleButton, locales.SettingsResetBannersAction())
	if !okL || !okT || !okS {
		t.Fatalf("missing General controls: lang=%v theme=%v showAgain=%v", okL, okT, okS)
	}
	langRight := langSel.Bounds.X + langSel.Bounds.W
	if diff := langSel.Bounds.W - themeSel.Bounds.W; diff < -1 || diff > 1 {
		t.Errorf("Language select width %.1f != Theme select width %.1f", langSel.Bounds.W, themeSel.Bounds.W)
	}
	if showAgain.Bounds.W >= langSel.Bounds.W {
		t.Errorf("General button width %.1f should be naturally compact (< select width %.1f)", showAgain.Bounds.W, langSel.Bounds.W)
	}
	if diff := (showAgain.Bounds.X + showAgain.Bounds.W) - langRight; diff < -1 || diff > 1 {
		t.Errorf("General button right %.1f != select right %.1f (theme right %.1f)",
			showAgain.Bounds.X+showAgain.Bounds.W, langRight, themeSel.Bounds.X+themeSel.Bounds.W)
	}

	// Projects & Cleanup tab: header actions (Add folder, Restore all) align on
	// the exact same 16px right rail as card controls (Cleanup selects, Add, Restore).
	clickSettingsTab(t, tt, locales.SettingsTabProjects())
	addFolder, okAF := tt.AccessByRole(ui.RoleButton, locales.AddFolder())
	staleSel, okSt := tt.AccessByRole(ui.RolePopUpButton, locales.SettingsCleanupStale())
	addExcl, okAE := tt.AccessByRole(ui.RoleButton, locales.SettingsCleanupExcludeAdd())
	restoreAll, okRA := tt.AccessByRole(ui.RoleButton, locales.ProblemsRestoreAll())
	var restoreOne ui.AccessInfo
	okRO := false
	for _, info := range tt.AccessAll() {
		if info.Role == ui.RoleButton && info.Name != locales.ProblemsRestoreAll() && strings.HasPrefix(info.Name, locales.ProblemsRestore()+" ") {
			restoreOne = info
			okRO = true
			break
		}
	}
	if !okAF || !okSt || !okAE || !okRA || !okRO {
		t.Fatalf("missing Projects & Cleanup controls: addFolder=%v stale=%v addExcl=%v restoreAll=%v restoreOne=%v",
			okAF, okSt, okAE, okRA, okRO)
	}
	rail := staleSel.Bounds.X + staleSel.Bounds.W
	for _, item := range []struct {
		name  string
		right float32
	}{
		{"AddFolder", addFolder.Bounds.X + addFolder.Bounds.W},
		{"AddExclude", addExcl.Bounds.X + addExcl.Bounds.W},
		{"RestoreAll", restoreAll.Bounds.X + restoreAll.Bounds.W},
		{"RestoreOne", restoreOne.Bounds.X + restoreOne.Bounds.W},
	} {
		if diff := item.right - rail; diff < -1.5 || diff > 1.5 {
			t.Errorf("%s right edge %.1f drifted from card rail %.1f", item.name, item.right, rail)
		}
	}
	if diff := addExcl.Bounds.H - restoreOne.Bounds.H; diff < -1 || diff > 1 {
		t.Errorf("AddExclude height %.1f != RestoreOne height %.1f", addExcl.Bounds.H, restoreOne.Bounds.H)
	}

	// Data & About tab: hovering a non-truncated navRow (Licenses) must not pop
	// up a redundant tooltip repeating its visible title.
	clickSettingsTab(t, tt, locales.SettingsTabData())
	licRect, okLic := tt.Find(locales.SettingsLicenses())
	if !okLic {
		t.Fatalf("missing %q row in Data & About tab", locales.SettingsLicenses())
	}
	tt.MoveTo(ui.Point{X: licRect.X + licRect.W/2, Y: licRect.Y + licRect.H/2})
	tt.Advance(time.Second)
	for _, tip := range tt.AccessAll() {
		if tip.Role == ui.RoleTooltip {
			t.Errorf("unexpected redundant tooltip %q on Licenses navRow", tip.Name)
		}
	}
}
