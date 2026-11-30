package ai

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/sysenv"
)

// Cursor's editor in the user's Applications is found with its version.
func TestCursorApp(t *testing.T) {
	applications = t.TempDir()
	t.Cleanup(func() { applications = "/Applications" })
	home := fixtureHome(t)
	cursor := byID(Detect(t.Context(), &run.Fake{}, sysenv.Env{"HOME=" + home}, nil))["cursor"]
	if want := filepath.Join(home, "Applications", "Cursor.app"); cursor.App != want || cursor.AppVersion != "1.7.2" || !cursor.Found() {
		t.Errorf("app %q %q, want %q 1.7.2", cursor.App, cursor.AppVersion, want)
	}
}

func TestDevinApp(t *testing.T) {
	apps := t.TempDir()
	applications = apps
	t.Cleanup(func() { applications = "/Applications" })

	appDir := filepath.Join(apps, "Devin.app", "Contents", "Resources", "app")
	if err := os.MkdirAll(appDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(appDir, "package.json"), []byte(`{"version":"1.107.0"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(appDir, "product.json"), []byte(`{"windsurfVersion":"3.11.238"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	home := t.TempDir()
	devin := byID(Detect(t.Context(), &run.Fake{}, sysenv.Env{"HOME=" + home}, nil))["devin"]
	want := filepath.Join(apps, "Devin.app")
	if devin.App != want || devin.AppVersion != "3.11.238" || !devin.Found() {
		t.Errorf("devin = (App=%q, Version=%q, Found=%v), want (%q, 3.11.238, true)", devin.App, devin.AppVersion, devin.Found(), want)
	}
}
