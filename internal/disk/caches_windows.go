package disk

import (
	"path/filepath"

	"github.com/Blinks44/hearth/internal/sysenv"
)

// defaults are where the tools keep their caches on Windows when no
// variable moves them: under %LOCALAPPDATA% and %USERPROFILE%.
func defaults(env sysenv.Env, home string) map[string]string {
	out := map[string]string{
		"puppeteer":  filepath.Join(home, ".cache", "puppeteer"),
		"pre-commit": filepath.Join(home, ".cache", "pre-commit"),
		"scoop":      filepath.Join(or(env.Get("SCOOP"), filepath.Join(home, "scoop")), "cache"),
	}
	local := env.Get("LOCALAPPDATA")
	if local == "" {
		return out
	}
	out["npm"] = filepath.Join(local, "npm-cache", "_cacache")
	out["npm-npx"] = filepath.Join(local, "npm-cache", "_npx")
	out["pnpm"] = filepath.Join(local, "pnpm", "store")
	out["yarn"] = filepath.Join(local, "Yarn", "Cache")
	out["corepack"] = filepath.Join(local, "node", "corepack")
	out["node-gyp"] = filepath.Join(local, "node-gyp", "Cache")
	out["typescript"] = filepath.Join(local, "Microsoft", "TypeScript")
	out["deno"] = filepath.Join(local, "deno")
	out["cypress"] = filepath.Join(local, "Cypress", "Cache")
	out["electron"] = filepath.Join(local, "electron", "Cache")
	out["uv"] = filepath.Join(local, "uv", "cache")
	out["pip"] = filepath.Join(local, "pip", "Cache")
	out["poetry"] = filepath.Join(local, "pypoetry", "Cache")
	out["mise"] = filepath.Join(local, "mise", "cache")
	out["go-build"] = filepath.Join(local, "go-build")
	out["golangci-lint"] = filepath.Join(local, "golangci-lint")
	out["coursier"] = filepath.Join(local, "Coursier", "Cache")
	out["composer"] = filepath.Join(local, "Composer")
	out["ccache"] = filepath.Join(local, "ccache")
	out["sccache"] = filepath.Join(local, "Mozilla", "sccache", "cache")
	out["pub"] = filepath.Join(local, "Pub", "Cache")
	out["playwright"] = filepath.Join(local, "ms-playwright")
	out["helm"] = filepath.Join(local, "Temp", "helm")
	return out
}

func pnpmExtraCachePaths(env sysenv.Env, _ string) []string {
	local := env.Get("LOCALAPPDATA")
	if local == "" {
		return nil
	}
	return []string{
		filepath.Join(local, "pnpm-cache"),
		filepath.Join(local, "pnpm", "package-manager-store"),
	}
}

func xcodeDeviceSupportPaths(_ string) []string { return nil }

func extraPlaywrightPaths(home string) []string {
	return []string{filepath.Join(home, ".cache", "ms-playwright")}
}

// electronAppData returns an Electron app's user-data directory on Windows.
func electronAppData(env sysenv.Env, home, app string) string {
	if appData := env.Get("APPDATA"); appData != "" {
		return filepath.Join(appData, app)
	}
	return filepath.Join(home, "AppData", "Roaming", app)
}

// cursorAppData returns the Cursor Electron application data directory on Windows.
func cursorAppData(env sysenv.Env, home string) string {
	return electronAppData(env, home, "Cursor")
}

func claudeExtraCachePaths(env sysenv.Env, home string, _ bool) []string {
	return electronCachePaths(electronAppData(env, home, "Claude"))
}

func codexExtraLogPaths(env sysenv.Env, _ string) []string {
	local := env.Get("LOCALAPPDATA")
	if local == "" {
		return nil
	}
	return []string{filepath.Join(local, "Codex", "logs")}
}

func zedCachePaths(env sysenv.Env, _ string) []string {
	local := env.Get("LOCALAPPDATA")
	if local == "" {
		return nil
	}
	return []string{filepath.Join(local, "Zed", "logs")}
}

func jetbrainsParentDirs(env sysenv.Env, home string) []string {
	var out []string
	roaming := env.Get("APPDATA")
	if roaming == "" {
		roaming = filepath.Join(home, "AppData", "Roaming")
	}
	out = append(out, filepath.Join(roaming, "JetBrains"))
	if local := env.Get("LOCALAPPDATA"); local != "" {
		out = append(out, filepath.Join(local, "JetBrains"))
	}
	return out
}

// opencodeCachePaths returns OpenCode's recreatable snapshot, log, and cache folders.
func opencodeCachePaths(env sysenv.Env, home string) []string {
	data := or(env.Get("XDG_DATA_HOME"), filepath.Join(home, ".local", "share"))
	cache := or(env.Get("XDG_CACHE_HOME"), filepath.Join(home, ".cache"))
	out := []string{
		filepath.Join(data, "opencode", "snapshot"),
		filepath.Join(data, "opencode", "log"),
		filepath.Join(cache, "opencode"),
		filepath.Join(cache, "tmp", "opencode"),
	}
	if local := env.Get("LOCALAPPDATA"); local != "" {
		out = append(out,
			filepath.Join(local, "opencode", "snapshot"),
			filepath.Join(local, "opencode", "log"),
			filepath.Join(local, "opencode", "cache"),
		)
	}
	return out
}

// claudeVersionsDirs returns directories where Claude Code's native installer
// keeps downloaded binary versions.
func claudeVersionsDirs(env sysenv.Env, home string) []string {
	data := or(env.Get("XDG_DATA_HOME"), filepath.Join(home, ".local", "share"))
	out := []string{filepath.Join(data, "claude", "versions")}
	if local := env.Get("LOCALAPPDATA"); local != "" {
		out = append(out, filepath.Join(local, "claude", "versions"))
	}
	return out
}
