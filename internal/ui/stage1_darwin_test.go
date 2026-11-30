//go:build darwin

package ui

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/locales"
)

// macOS Cleanup shows the opt-in banner for Desktop, Documents, and Downloads
// until the user explicitly enables IncludeProtectedFolders.
func TestStage1CleanupProtectedFoldersOptInDarwin(t *testing.T) {
	for _, lang := range []string{"en", "ru"} {
		t.Run(lang, func(t *testing.T) {
			withLocale(t, lang)
			a := NewApp()
			a.Home = home
			a.Snapshot = calmSnapshot()
			a.Sizes = &inventory.Sizes{}
			saved := 0
			a.OnSettings = func() { saved++ }
			a.router.Push(cleanupPage)

			tt := ui.NewTester(a.View, 1280, 820)
			tt.Advance(time.Second)
			hasTexts(t, tt, locales.CleanupProtectedTitle(), locales.CleanupProtectedAction())

			if err := tt.Click(locales.CleanupProtectedAction()); err != nil {
				t.Fatalf("%s: click protected folders action: %v", lang, err)
			}
			tt.Frame()
			if !a.IncludeProtectedFolders || saved != 1 {
				t.Errorf("%s: IncludeProtectedFolders=%v saved=%d, want true 1", lang, a.IncludeProtectedFolders, saved)
			}
			if tt.HasText(locales.CleanupProtectedTitle()) {
				t.Errorf("%s: banner should hide after enabling IncludeProtectedFolders", lang)
			}

			// Settings -> Projects & Cleanup also exposes the macOS protected-folders toggle.
			a.settingsTab = 2
			a.router.Push(settings.path)
			tt.Advance(time.Second)
			hasTexts(t, tt, locales.SettingsCleanupProtected())
		})
	}
}
