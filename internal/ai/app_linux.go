package ai

import (
	"path/filepath"

	"github.com/Blinks44/hearth/internal/sysenv"
)

var applications = "/usr/share"

// cursorApp finds no editor on Linux: Cursor comes as an AppImage the user
// keeps anywhere. Its agent's command is found on PATH.
func cursorApp(sysenv.Env, string) (path, version string) { return "", "" }

// devinApp is where Devin Desktop is installed on Linux, and its version.
func devinApp(sysenv.Env, string) (path, version string) {
	return firstApp([]string{filepath.Join(applications, "devin-desktop")},
		func(app string) string { return filepath.Join(app, "resources", "app", "package.json") })
}
