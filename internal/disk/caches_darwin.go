package disk

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/Blinks44/hearth/internal/sysenv"
)

// defaults are where the tools keep their caches on macOS when no
// variable moves them.
func defaults(env sysenv.Env, home string) map[string]string {
	caches := filepath.Join(home, "Library", "Caches")
	xdgCache := or(env.Get("XDG_CACHE_HOME"), filepath.Join(home, ".cache"))
	return map[string]string{
		"npm":           filepath.Join(home, ".npm", "_cacache"),
		"npm-npx":       filepath.Join(home, ".npm", "_npx"),
		"pnpm":          filepath.Join(home, "Library", "pnpm", "store"),
		"yarn":          filepath.Join(caches, "Yarn"),
		"corepack":      filepath.Join(xdgCache, "node", "corepack"),
		"node-gyp":      filepath.Join(caches, "node-gyp"),
		"typescript":    filepath.Join(caches, "typescript"),
		"deno":          filepath.Join(caches, "deno"),
		"cypress":       filepath.Join(caches, "Cypress"),
		"puppeteer":     filepath.Join(xdgCache, "puppeteer"),
		"electron":      filepath.Join(caches, "electron"),
		"uv":            filepath.Join(xdgCache, "uv"),
		"pip":           filepath.Join(caches, "pip"),
		"poetry":        filepath.Join(caches, "pypoetry"),
		"pre-commit":    filepath.Join(xdgCache, "pre-commit"),
		"brew":          filepath.Join(caches, "Homebrew"),
		"mise":          filepath.Join(caches, "mise"),
		"go-build":      filepath.Join(caches, "go-build"),
		"golangci-lint": filepath.Join(caches, "golangci-lint"),
		"coursier":      filepath.Join(caches, "Coursier"),
		"composer":      filepath.Join(caches, "composer"),
		"ccache":        filepath.Join(caches, "ccache"),
		"sccache":       filepath.Join(caches, "Mozilla.sccache"),
		// Xcode's build products and indexes, made again by the next build.
		"xcode":            filepath.Join(home, "Library", "Developer", "Xcode", "DerivedData"),
		"xcode-simulators": filepath.Join(home, "Library", "Developer", "CoreSimulator", "Caches"),
		"xcode-archives":   filepath.Join(home, "Library", "Developer", "Xcode", "Archives"),
		"swiftpm":          filepath.Join(caches, "org.swift.swiftpm"),
		"cocoapods":        filepath.Join(caches, "CocoaPods"),
		"pub":              filepath.Join(home, ".pub-cache"),
		"playwright":       filepath.Join(caches, "ms-playwright"),
		"helm":             filepath.Join(caches, "helm"),
		"lima":             filepath.Join(caches, "lima"),
		"jetbrains-logs":   filepath.Join(home, "Library", "Logs", "JetBrains"),
	}
}

// pnpmExtraCachePaths returns pnpm's recreatable metadata and package-manager
// store caches on macOS (kept separate from the main pnpm store).
func pnpmExtraCachePaths(_ sysenv.Env, home string) []string {
	return []string{
		filepath.Join(home, "Library", "Caches", "pnpm"),
		filepath.Join(home, "Library", "pnpm", "package-manager-store"),
	}
}

// xcodeDeviceSupportPaths returns Xcode DeviceSupport symbol directories on macOS.
func xcodeDeviceSupportPaths(home string) []string {
	base := filepath.Join(home, "Library", "Developer", "Xcode")
	return []string{
		filepath.Join(base, "iOS DeviceSupport"),
		filepath.Join(base, "watchOS DeviceSupport"),
		filepath.Join(base, "tvOS DeviceSupport"),
		filepath.Join(base, "visionOS DeviceSupport"),
	}
}

// extraPlaywrightPaths are additional default locations where Playwright
// browsers may live on macOS when PLAYWRIGHT_BROWSERS_PATH is unset.
func extraPlaywrightPaths(home string) []string {
	return []string{filepath.Join(home, ".cache", "ms-playwright")}
}

// electronAppData returns an Electron app's user-data directory on macOS.
func electronAppData(_ sysenv.Env, home, app string) string {
	return filepath.Join(home, "Library", "Application Support", app)
}

// cursorAppData returns the Cursor Electron application data directory on macOS.
func cursorAppData(env sysenv.Env, home string) string {
	return electronAppData(env, home, "Cursor")
}

// claudeExtraCachePaths returns platform-specific Claude Code temp and desktop
// cache directories on macOS.
func claudeExtraCachePaths(env sysenv.Env, home string, hasClaudeDir bool) []string {
	var out []string
	if hasClaudeDir {
		out = append(out, filepath.Join(claudeTmpRoot, fmt.Sprintf("claude-%d", os.Getuid())))
	}
	out = append(out, filepath.Join(home, "Library", "Logs", "Claude"))
	return append(out, electronCachePaths(electronAppData(env, home, "Claude"))...)
}

// claudeTmpRoot is overridden in tests to avoid reading the host's /private/tmp.
var claudeTmpRoot = "/private/tmp"

// codexExtraLogPaths returns platform-specific Codex desktop log directories.
func codexExtraLogPaths(_ sysenv.Env, home string) []string {
	return []string{filepath.Join(home, "Library", "Logs", "com.openai.codex")}
}

// zedCachePaths returns Zed's recreatable cache and log folders on macOS.
func zedCachePaths(_ sysenv.Env, home string) []string {
	return []string{
		filepath.Join(home, "Library", "Caches", "dev.zed.Zed"),
		filepath.Join(home, "Library", "Logs", "Zed"),
	}
}

// jetbrainsParentDirs returns JetBrains product data/cache parent folders on
// macOS (Logs is handled separately by jetbrains-logs).
func jetbrainsParentDirs(_ sysenv.Env, home string) []string {
	return []string{
		filepath.Join(home, "Library", "Application Support", "JetBrains"),
		filepath.Join(home, "Library", "Caches", "JetBrains"),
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
