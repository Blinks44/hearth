package detect

import (
	"path/filepath"

	"github.com/Blinks44/hearth/internal/sysenv"
)

// toolboxScriptExt is what Toolbox adds to its scripts' names.
const toolboxScriptExt = ""

// codeApps are where an editor of VS Code's is installed: its package's
// folder, or its snap.
func codeApps(_ sysenv.Env, _, id string) []string {
	switch id {
	case "cursor":
		return []string{"/usr/share/cursor", "/opt/Cursor"}
	case "devin-desktop", "windsurf":
		return []string{"/usr/share/" + id}
	}
	return []string{"/usr/share/code", "/snap/code/current/usr/share/code", "/opt/visual-studio-code"}
}

// codeResources are the folders of the app's package.json.
func codeResources(app string) []string { return []string{filepath.Join(app, "resources", "app")} }

// codeCommandSource is the editor's CLI launcher inside its install folder.
func codeCommandSource(app, command string) string {
	if p := filepath.Join(app, "bin", command); exists(p) {
		return p
	}
	return ""
}

// jetbrainsInfos are the product-info.json of the JetBrains IDEs: where
// Toolbox puts them, now and before its version 2, unpacked in /opt, and
// their snaps.
func jetbrainsInfos(env sysenv.Env, home string) []string {
	toolbox := filepath.Join(xdgData(env, home), "JetBrains", "Toolbox", "apps")
	var out []string
	for _, pattern := range []string{
		filepath.Join(toolbox, "*", "product-info.json"),
		filepath.Join(toolbox, "*", "ch-*", "*", "product-info.json"),
		"/opt/*/product-info.json",
		"/snap/*/current/product-info.json",
	} {
		paths, _ := filepath.Glob(pattern)
		out = append(out, paths...)
	}
	return out
}

// jetbrainsApp is the IDE's folder of its product-info.json.
func jetbrainsApp(info string) string { return filepath.Dir(info) }

// jetbrainsDirs are the IDE's plugins and caches folders, by its
// settings folder's name: plugins are right in its data folder.
func jetbrainsDirs(env sysenv.Env, home, data string) (plugins, caches string) {
	return filepath.Join(xdgData(env, home), "JetBrains", data), filepath.Join(or(env.Get("XDG_CACHE_HOME"), filepath.Join(home, ".cache")), "JetBrains", data)
}

// toolboxScripts is the folder of Toolbox's command scripts.
func toolboxScripts(env sysenv.Env, home string) string {
	return filepath.Join(xdgData(env, home), "JetBrains", "Toolbox", "scripts")
}

func xdgData(env sysenv.Env, home string) string {
	return or(env.Get("XDG_DATA_HOME"), filepath.Join(home, ".local", "share"))
}

func xdgConfig(env sysenv.Env, home string) string {
	return or(env.Get("XDG_CONFIG_HOME"), filepath.Join(home, ".config"))
}

func codeConfigFile(env sysenv.Env, home, id string) string {
	if home == "" {
		return ""
	}
	dir := map[string]string{"vscode": "Code", "cursor": "Cursor", "devin-desktop": "Devin", "windsurf": "Windsurf"}[id]
	if dir == "" {
		return ""
	}
	return filepath.Join(xdgConfig(env, home), dir, "User", "settings.json")
}

func jetbrainsConfigDir(env sysenv.Env, home, data string) string {
	if home == "" || data == "" {
		return ""
	}
	return filepath.Join(xdgConfig(env, home), "JetBrains", data)
}

func zedInstall(_ sysenv.Env, home string) (app, version, cmdSource string) {
	candidates := []string{"/opt/zed.app", "/usr/lib/zed", "/usr/share/zed"}
	if home != "" {
		candidates = append([]string{filepath.Join(home, ".local", "zed.app")}, candidates...)
	}
	for _, p := range candidates {
		if !isDir(p) {
			continue
		}
		app = p
		if cli := filepath.Join(p, "bin", "zed"); exists(cli) {
			cmdSource = cli
		}
		return app, "", cmdSource
	}
	return "", "", ""
}

func zedExtensionsDir(env sysenv.Env, home string) string {
	if home == "" {
		return ""
	}
	return filepath.Join(xdgData(env, home), "zed", "extensions", "installed")
}

func zedConfigFile(env sysenv.Env, home string) string {
	if home == "" {
		return ""
	}
	return filepath.Join(xdgConfig(env, home), "zed", "settings.json")
}

func neovimConfigFile(env sysenv.Env, home string) string {
	if home == "" {
		return ""
	}
	cfg := xdgConfig(env, home)
	return firstExistingFile(
		filepath.Join(cfg, "nvim", "init.lua"),
		filepath.Join(cfg, "nvim", "init.vim"),
	)
}

func neovimPlugins(env sysenv.Env, home string) (string, []string) {
	if home == "" {
		return "", nil
	}
	data := xdgData(env, home)
	dir := firstExistingDir(
		filepath.Join(data, "nvim", "lazy"),
		filepath.Join(data, "nvim", "site", "pack", "packer", "start"),
		filepath.Join(data, "nvim", "plugged"),
	)
	if dir == "" {
		return "", nil
	}
	return dir, dirNames(dir)
}

func sublimeInstall(_ sysenv.Env, _ string) (app, version, cmdSource string) {
	for _, p := range []string{"/opt/sublime_text", "/usr/share/sublime_text"} {
		if !isDir(p) {
			continue
		}
		app = p
		for _, cli := range []string{filepath.Join(p, "subl"), "/usr/bin/subl"} {
			if exists(cli) {
				cmdSource = cli
				break
			}
		}
		return app, "", cmdSource
	}
	return "", "", ""
}

func sublimePackagesDir(env sysenv.Env, home string) string {
	if home == "" {
		return ""
	}
	cfg := xdgConfig(env, home)
	return firstExistingDir(
		filepath.Join(cfg, "sublime-text", "Installed Packages"),
		filepath.Join(cfg, "sublime-text-3", "Installed Packages"),
	)
}

func sublimeConfigFile(env sysenv.Env, home string) string {
	if home == "" {
		return ""
	}
	cfg := xdgConfig(env, home)
	return firstExistingFile(
		filepath.Join(cfg, "sublime-text", "Packages", "User", "Preferences.sublime-settings"),
		filepath.Join(cfg, "sublime-text-3", "Packages", "User", "Preferences.sublime-settings"),
	)
}
