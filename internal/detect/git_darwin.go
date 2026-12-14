package detect

import (
	"path/filepath"

	"github.com/Blinks44/hearth/internal/sysenv"
)

const (
	gitExe  = "git"
	ghExe   = "gh"
	glabExe = "glab"
)

// gitStub reports macOS's /usr/bin/git when the Command Line Tools are not
// installed: it then offers to install them instead of running.
func gitStub(path string) bool {
	if path != "/usr/bin/git" {
		return false
	}
	_, ok := developerDir()
	return !ok
}

// ghConfigDir is where GitHub CLI keeps its settings.
func ghConfigDir(env sysenv.Env, home string) string {
	if dir := env.Get("GH_CONFIG_DIR"); dir != "" {
		return dir
	}
	return filepath.Join(or(env.Get("XDG_CONFIG_HOME"), filepath.Join(home, ".config")), "gh")
}

// glabConfigDirs returns candidate directories where GitLab CLI keeps config.yml.
// On macOS glab defaults to ~/Library/Application Support/glab-cli unless
// GLAB_CONFIG_DIR or XDG_CONFIG_HOME is set.
func glabConfigDirs(env sysenv.Env, home string) []string {
	if dir := env.Get("GLAB_CONFIG_DIR"); dir != "" {
		return []string{dir}
	}
	var dirs []string
	if xdg := env.Get("XDG_CONFIG_HOME"); xdg != "" {
		dirs = append(dirs, filepath.Join(xdg, "glab-cli"))
	}
	dirs = append(dirs,
		filepath.Join(home, "Library", "Application Support", "glab-cli"),
		filepath.Join(home, ".config", "glab-cli"),
	)
	return dirs
}
