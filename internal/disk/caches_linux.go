package disk

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/Blinks44/hearth/internal/sysenv"
)

// defaults are where the tools keep their caches on Linux when no
// variable moves them: under XDG's directories.
func defaults(env sysenv.Env, home string) map[string]string {
	caches := or(env.Get("XDG_CACHE_HOME"), filepath.Join(home, ".cache"))
	data := or(env.Get("XDG_DATA_HOME"), filepath.Join(home, ".local", "share"))
	return map[string]string{
		"npm":           filepath.Join(home, ".npm", "_cacache"),
		"npm-npx":       filepath.Join(home, ".npm", "_npx"),
		"pnpm":          filepath.Join(data, "pnpm", "store"),
		"yarn":          filepath.Join(caches, "yarn"),
		"corepack":      filepath.Join(caches, "node", "corepack"),
		"node-gyp":      filepath.Join(caches, "node-gyp"),
		"typescript":    filepath.Join(caches, "typescript"),
		"deno":          filepath.Join(caches, "deno"),
		"cypress":       filepath.Join(caches, "Cypress"),
		"puppeteer":     filepath.Join(caches, "puppeteer"),
		"electron":      filepath.Join(caches, "electron"),
		"uv":            filepath.Join(caches, "uv"),
		"pip":           filepath.Join(caches, "pip"),
		"poetry":        filepath.Join(caches, "pypoetry"),
		"pre-commit":    filepath.Join(caches, "pre-commit"),
		"brew":          filepath.Join(caches, "Homebrew"),
		"mise":          filepath.Join(caches, "mise"),
		"go-build":      filepath.Join(caches, "go-build"),
		"golangci-lint": filepath.Join(caches, "golangci-lint"),
		"coursier":      filepath.Join(caches, "coursier"),
		"composer":      filepath.Join(caches, "composer"),
		"ccache":        filepath.Join(caches, "ccache"),
		"sccache":       filepath.Join(caches, "sccache"),
		"swiftpm":       filepath.Join(caches, "org.swift.swiftpm"),
		"pub":           filepath.Join(home, ".pub-cache"),
		"playwright":    filepath.Join(caches, "ms-playwright"),
		"helm":          filepath.Join(caches, "helm"),
		"lima":          filepath.Join(caches, "lima"),
	}
}

func pnpmExtraCachePaths(env sysenv.Env, home string) []string {
	caches := or(env.Get("XDG_CACHE_HOME"), filepath.Join(home, ".cache"))
	data := or(env.Get("XDG_DATA_HOME"), filepath.Join(home, ".local", "share"))
	return []string{
		filepath.Join(caches, "pnpm"),
		filepath.Join(data, "pnpm", "package-manager-store"),
	}
}

func xcodeDeviceSupportPaths(_ string) []string { return nil }

func extraPlaywrightPaths(_ string) []string { return nil }

// electronAppData returns an Electron app's user-data directory on Linux.
func electronAppData(env sysenv.Env, home, app string) string {
	config := or(env.Get("XDG_CONFIG_HOME"), filepath.Join(home, ".config"))
	return filepath.Join(config, app)
}

// cursorAppData returns the Cursor Electron application data directory on Linux.
func cursorAppData(env sysenv.Env, home string) string {
	return electronAppData(env, home, "Cursor")
}

// claudeExtraCachePaths returns platform-specific Claude Code temp and desktop
// cache directories on Linux.
func claudeExtraCachePaths(env sysenv.Env, home string, hasClaudeDir bool) []string {
	var out []string
	if hasClaudeDir {
		out = append(out, filepath.Join(claudeTmpRoot, fmt.Sprintf("claude-%d", os.Getuid())))
	}
	return append(out, electronCachePaths(electronAppData(env, home, "Claude"))...)
}

// claudeTmpRoot is overridden in tests to avoid reading the host's /tmp.
var claudeTmpRoot = "/tmp"

func codexExtraLogPaths(env sysenv.Env, home string) []string {
	state := or(env.Get("XDG_STATE_HOME"), filepath.Join(home, ".local", "state"))
	return []string{filepath.Join(state, "codex", "logs")}
}

func zedCachePaths(env sysenv.Env, home string) []string {
	caches := or(env.Get("XDG_CACHE_HOME"), filepath.Join(home, ".cache"))
	return []string{filepath.Join(caches, "zed")}
}

func jetbrainsParentDirs(env sysenv.Env, home string) []string {
	data := or(env.Get("XDG_DATA_HOME"), filepath.Join(home, ".local", "share"))
	caches := or(env.Get("XDG_CACHE_HOME"), filepath.Join(home, ".cache"))
	return []string{
		filepath.Join(data, "JetBrains"),
		filepath.Join(caches, "JetBrains"),
	}
}

// opencodeCachePaths returns OpenCode's recreatable snapshot, log, and cache folders.
func opencodeCachePaths(env sysenv.Env, home string) []string {
	data := or(env.Get("XDG_DATA_HOME"), filepath.Join(home, ".local", "share"))
	cache := or(env.Get("XDG_CACHE_HOME"), filepath.Join(home, ".cache"))
	return []string{
		filepath.Join(data, "opencode", "snapshot"),
		filepath.Join(data, "opencode", "log"),
		filepath.Join(cache, "opencode"),
		filepath.Join(cache, "tmp", "opencode"),
	}
}

// claudeVersionsDirs returns directories where Claude Code's native installer
// keeps downloaded binary versions.
func claudeVersionsDirs(env sysenv.Env, home string) []string {
	data := or(env.Get("XDG_DATA_HOME"), filepath.Join(home, ".local", "share"))
	return []string{filepath.Join(data, "claude", "versions")}
}
