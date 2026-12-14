package detect

import (
	"path/filepath"

	"github.com/Blinks44/hearth/internal/sysenv"
)

const (
	gitExe  = "git.exe"
	ghExe   = "gh.exe"
	glabExe = "glab.exe"
)

// gitStub reports a stand-in git; Windows has none.
func gitStub(string) bool { return false }

// ghConfigDir is where GitHub CLI keeps its settings: %AppData%\GitHub CLI.
func ghConfigDir(env sysenv.Env, _ string) string {
	if dir := env.Get("GH_CONFIG_DIR"); dir != "" {
		return dir
	}
	return filepath.Join(env.Get("APPDATA"), "GitHub CLI")
}

// glabConfigDirs returns candidate directories where GitLab CLI keeps config.yml on Windows.
func glabConfigDirs(env sysenv.Env, home string) []string {
	if dir := env.Get("GLAB_CONFIG_DIR"); dir != "" {
		return []string{dir}
	}
	var dirs []string
	if appData := env.Get("APPDATA"); appData != "" {
		dirs = append(dirs, filepath.Join(appData, "glab-cli"))
	}
	dirs = append(dirs, filepath.Join(home, ".config", "glab-cli"))
	return dirs
}
