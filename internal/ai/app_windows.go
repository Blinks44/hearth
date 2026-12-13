package ai

import (
	"path/filepath"

	"github.com/Blinks44/hearth/internal/sysenv"
)

var applications = `C:\Program Files`

// cursorApp is where Cursor's editor is, as its installer for the user
// puts it, and its version.
func cursorApp(env sysenv.Env, _ string) (path, version string) {
	return firstApp([]string{join(env.Get("LOCALAPPDATA"), "Programs", "cursor", "Cursor.exe")},
		func(app string) string { return filepath.Join(filepath.Dir(app), "resources", "app", "package.json") })
}

// devinApp is where Devin Desktop is installed on Windows, and its version.
func devinApp(env sysenv.Env, _ string) (path, version string) {
	pf := env.Get("ProgramFiles")
	if pf == "" {
		pf = applications
	}
	return firstApp([]string{
		join(env.Get("LOCALAPPDATA"), "Programs", "Devin", "Devin.exe"),
		filepath.Join(pf, "Devin", "Devin.exe"),
	}, func(app string) string { return filepath.Join(filepath.Dir(app), "resources", "app", "package.json") })
}
