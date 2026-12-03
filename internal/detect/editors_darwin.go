package detect

import (
	"path/filepath"

	"github.com/Blinks44/hearth/internal/sysenv"
)

// toolboxScriptExt is what Toolbox adds to its scripts' names.
const toolboxScriptExt = ""

// codeApps are where an editor of VS Code's is installed: in
// /Applications or the user's own.
func codeApps(_ sysenv.Env, home, id string) []string {
	name := map[string]string{"vscode": "Visual Studio Code.app", "cursor": "Cursor.app", "devin-desktop": "Devin.app", "windsurf": "Windsurf.app"}[id]
	return []string{filepath.Join(applications, name), filepath.Join(home, "Applications", name)}
}

// codeResources are the folders of the app's package.json.
func codeResources(app string) []string {
	return []string{filepath.Join(app, "Contents", "Resources", "app")}
}

// codeCommandSource is the editor's CLI launcher inside its app bundle.
func codeCommandSource(app, command string) string {
	if p := filepath.Join(app, "Contents", "Resources", "app", "bin", command); exists(p) {
		return p
	}
	return ""
}

// jetbrainsInfos are the product-info.json of the JetBrains IDEs: in
// /Applications, in ~/Applications, where Toolbox 2 puts them, and in
// older Toolbox's apps folder.
func jetbrainsInfos(_ sysenv.Env, home string) []string {
	var out []string
	for _, pattern := range []string{
		filepath.Join(applications, "*.app", "Contents", "Resources", "product-info.json"),
		filepath.Join(home, "Applications", "*.app", "Contents", "Resources", "product-info.json"),
		filepath.Join(home, "Library", "Application Support", "JetBrains", "Toolbox", "apps", "*", "ch-*", "*", "*.app", "Contents", "Resources", "product-info.json"),
	} {
		paths, _ := filepath.Glob(pattern)
		out = append(out, paths...)
	}
	return out
}

// jetbrainsApp is the IDE's app of its product-info.json.
func jetbrainsApp(info string) string { return filepath.Dir(filepath.Dir(filepath.Dir(info))) }

// jetbrainsDirs are the IDE's plugins and caches folders, by its
// settings folder's name.
func jetbrainsDirs(_ sysenv.Env, home, data string) (plugins, caches string) {
	return filepath.Join(home, "Library", "Application Support", "JetBrains", data, "plugins"), filepath.Join(home, "Library", "Caches", "JetBrains", data)
}

// toolboxScripts is the folder of Toolbox's command scripts.
func toolboxScripts(_ sysenv.Env, home string) string {
	return filepath.Join(home, "Library", "Application Support", "JetBrains", "Toolbox", "scripts")
}

func codeConfigFile(_ sysenv.Env, home, id string) string {
	if home == "" {
		return ""
	}
	dir := map[string]string{"vscode": "Code", "cursor": "Cursor", "devin-desktop": "Devin", "windsurf": "Windsurf"}[id]
	if dir == "" {
		return ""
	}
	return filepath.Join(home, "Library", "Application Support", dir, "User", "settings.json")
}

func jetbrainsConfigDir(_ sysenv.Env, home, data string) string {
	if home == "" || data == "" {
		return ""
	}
	return filepath.Join(home, "Library", "Application Support", "JetBrains", data)
}

func zedInstall(_ sysenv.Env, home string) (app, version, cmdSource string) {
	for _, p := range []string{filepath.Join(applications, "Zed.app"), filepath.Join(home, "Applications", "Zed.app")} {
		if !isDir(p) {
			continue
		}
		info := plistStrings(filepath.Join(p, "Contents", "Info.plist"))
		app = p
		version = info["CFBundleShortVersionString"]
		if cli := filepath.Join(p, "Contents", "MacOS", "cli"); exists(cli) {
			cmdSource = cli
		}
		return app, version, cmdSource
	}
	return "", "", ""
}

func zedExtensionsDir(_ sysenv.Env, home string) string {
	if home == "" {
		return ""
	}
	return filepath.Join(home, "Library", "Application Support", "Zed", "extensions", "installed")
}

func zedConfigFile(env sysenv.Env, home string) string {
	if home == "" {
		return ""
	}
	cfg := or(env.Get("XDG_CONFIG_HOME"), filepath.Join(home, ".config"))
	return filepath.Join(cfg, "zed", "settings.json")
}

func neovimConfigFile(env sysenv.Env, home string) string {
	if home == "" {
		return ""
	}
	cfg := or(env.Get("XDG_CONFIG_HOME"), filepath.Join(home, ".config"))
	return firstExistingFile(
		filepath.Join(cfg, "nvim", "init.lua"),
		filepath.Join(cfg, "nvim", "init.vim"),
	)
}

func neovimPlugins(env sysenv.Env, home string) (string, []string) {
	if home == "" {
		return "", nil
	}
	data := or(env.Get("XDG_DATA_HOME"), filepath.Join(home, ".local", "share"))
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

func sublimeInstall(_ sysenv.Env, home string) (app, version, cmdSource string) {
	for _, p := range []string{filepath.Join(applications, "Sublime Text.app"), filepath.Join(home, "Applications", "Sublime Text.app")} {
		if !isDir(p) {
			continue
		}
		info := plistStrings(filepath.Join(p, "Contents", "Info.plist"))
		app = p
		version = info["CFBundleShortVersionString"]
		if cli := filepath.Join(p, "Contents", "SharedSupport", "bin", "subl"); exists(cli) {
			cmdSource = cli
		}
		return app, version, cmdSource
	}
	return "", "", ""
}

func sublimePackagesDir(_ sysenv.Env, home string) string {
	if home == "" {
		return ""
	}
	return firstExistingDir(
		filepath.Join(home, "Library", "Application Support", "Sublime Text", "Installed Packages"),
		filepath.Join(home, "Library", "Application Support", "Sublime Text 3", "Installed Packages"),
	)
}

func sublimeConfigFile(_ sysenv.Env, home string) string {
	if home == "" {
		return ""
	}
	return firstExistingFile(
		filepath.Join(home, "Library", "Application Support", "Sublime Text", "Packages", "User", "Preferences.sublime-settings"),
		filepath.Join(home, "Library", "Application Support", "Sublime Text 3", "Packages", "User", "Preferences.sublime-settings"),
	)
}
