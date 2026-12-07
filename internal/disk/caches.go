package disk

import (
	"cmp"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/mod/semver"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/sources"
	"github.com/Blinks44/hearth/internal/sysenv"
)

// cacheVars are the variables that move a cache from where its tool keeps
// it by default, by cache ID; the first one set wins.
var cacheVars = map[string][]string{
	"npm":           {"npm_config_cache", "NPM_CONFIG_CACHE"},
	"yarn":          {"YARN_CACHE_FOLDER"},
	"corepack":      {"COREPACK_HOME"},
	"bun":           {"BUN_INSTALL_CACHE_DIR"},
	"deno":          {"DENO_DIR"},
	"cypress":       {"CYPRESS_CACHE_FOLDER"},
	"puppeteer":     {"PUPPETEER_CACHE_DIR"},
	"electron":      {"ELECTRON_CACHE"},
	"uv":            {"UV_CACHE_DIR"},
	"pip":           {"PIP_CACHE_DIR"},
	"poetry":        {"POETRY_CACHE_DIR"},
	"pre-commit":    {"PRE_COMMIT_HOME"},
	"brew":          {"HOMEBREW_CACHE"},
	"scoop":         {"SCOOP_CACHE"},
	"mise":          {"MISE_CACHE_DIR"},
	"go-build":      {"GOCACHE"},
	"golangci-lint": {"GOLANGCI_LINT_CACHE"},
	"coursier":      {"COURSIER_CACHE"},
	"nuget":         {"NUGET_PACKAGES"},
	"composer":      {"COMPOSER_CACHE_DIR"},
	"ccache":        {"CCACHE_DIR"},
	"sccache":       {"SCCACHE_DIR"},
	"pub":           {"PUB_CACHE"},
	"helm":          {"HELM_CACHE_HOME"},
	"torch":         {"TORCH_HOME"},
}

// cacheOrder is the order caches come in.
var cacheOrder = []string{
	"npm", "npm-npx", "pnpm", "pnpm-cache", "yarn", "yarn-berry", "corepack", "bun",
	"node-gyp", "typescript", "deno", "cypress", "puppeteer", "electron",
	"uv", "pip", "poetry", "pre-commit",
	"brew", "scoop", "mise",
	"go-mod", "go-build", "golangci-lint",
	"cargo", "rustup",
	"gradle", "maven", "coursier", "nuget",
	"composer", "bundler", "ccache", "sccache",
	"xcode", "xcode-simulators", "xcode-device-support", "xcode-archives", "swiftpm", "cocoapods", "android-cache", "pub",
	"playwright", "helm", "lima", "docker-buildx",
	"huggingface", "torch",
	"claude-cache", "codex-cache", "codex-runtimes", "codex-worktrees",
	"gemini-cache", "antigravity-cache", "antigravity-recordings",
	"copilot-cache", "opencode-cache",
	"cursor-cache", "cursor-worktrees",
	"windsurf-cache", "devin-cache", "vscode-cache", "zed-cache",
	"jetbrains-logs", "jetbrains-old",
}

// electronCacheSubdirs are recreatable Electron cache and log folders inside
// an Electron app's user-data directory. Never includes User/, globalStorage/,
// workspaceStorage/, IndexedDB, Local Storage, Session Storage, Cookies,
// extensions/, rules, or skills.
var electronCacheSubdirs = []string{
	"Cache",
	"CachedData",
	"CachedExtensions",
	"CachedExtensionVSIXs",
	"Code Cache",
	"GPUCache",
	"DawnGraphiteCache",
	"DawnWebGPUCache",
	"Crashpad",
	"logs",
}

// claudeTempDirs are safe recreatable temporary folders inside ~/.claude.
// Never includes settings.json, CLAUDE.md, skills, projects, or auth files.
var claudeTempDirs = []string{
	"cache",
	"file-history",
	"debug",
	"paste-cache",
	"shell-snapshots",
	"session-env",
	"telemetry",
	"statsig",
	"backups",
}

// codexTempDirs are safe recreatable temporary folders inside ~/.codex.
// Never includes config.toml, auth.json, sessions, skills, or AGENTS.md.
var codexTempDirs = []string{
	"cache",
	filepath.Join("plugins", "cache"),
	"log",
	"tmp",
	"shell_snapshots",
}

// copilotTempDirs are safe recreatable temporary folders inside ~/.copilot.
var copilotTempDirs = []string{"logs", "pkg"}

// Caches returns the tools' caches that are on disk, by the terminal's
// environment and the snapshot's Go settings, editors, and agent installations.
func Caches(env sysenv.Env, snap *inventory.Snapshot) []inventory.Cache {
	home := sources.ManagerDirs(env).Home
	if home == "" {
		return nil
	}
	xdgCache := or(env.Get("XDG_CACHE_HOME"), filepath.Join(home, ".cache"))
	paths := defaults(env, home)
	paths["yarn-berry"] = filepath.Join(home, ".yarn", "berry", "cache")
	bun := env.Get("BUN_INSTALL")
	if bun == "" {
		bun = filepath.Join(home, ".bun")
	}
	paths["bun"] = filepath.Join(bun, "install", "cache")
	paths["gradle"] = filepath.Join(or(env.Get("GRADLE_USER_HOME"), filepath.Join(home, ".gradle")), "caches")
	paths["maven"] = filepath.Join(home, ".m2", "repository")
	paths["nuget"] = filepath.Join(home, ".nuget", "packages")
	paths["bundler"] = filepath.Join(home, ".bundle", "cache")
	paths["docker-buildx"] = filepath.Join(or(env.Get("DOCKER_CONFIG"), filepath.Join(home, ".docker")), "buildx", "cache")
	paths["codex-runtimes"] = filepath.Join(xdgCache, "codex-runtimes")
	paths["torch"] = filepath.Join(xdgCache, "torch")
	if hfHub := env.Get("HF_HUB_CACHE"); hfHub != "" {
		paths["huggingface"] = hfHub
	} else if hfHome := env.Get("HF_HOME"); hfHome != "" {
		paths["huggingface"] = filepath.Join(hfHome, "hub")
	} else {
		paths["huggingface"] = filepath.Join(xdgCache, "huggingface", "hub")
	}
	// ccache keeps using its old ~/.ccache while it is there.
	if legacy := filepath.Join(home, ".ccache"); isDir(legacy) {
		paths["ccache"] = legacy
	}
	if goTool, ok := snap.Tool("go"); ok && goTool.Vars["GOMODCACHE"] != "" {
		paths["go-mod"] = goTool.Vars["GOMODCACHE"]
	}
	for id, names := range cacheVars {
		for _, name := range names {
			if v := env.Get(name); v != "" {
				paths[id] = v
				break
			}
		}
	}

	multi := map[string][]string{}
	multi["pnpm-cache"] = pnpmExtraCachePaths(env, home)
	cargoHome := or(env.Get("CARGO_HOME"), filepath.Join(home, ".cargo"))
	multi["cargo"] = []string{
		filepath.Join(cargoHome, "registry"),
		filepath.Join(cargoHome, "git"),
	}
	rustupHome := or(env.Get("RUSTUP_HOME"), filepath.Join(home, ".rustup"))
	multi["rustup"] = []string{
		filepath.Join(rustupHome, "downloads"),
		filepath.Join(rustupHome, "tmp"),
	}
	androidHome := or(env.Get("ANDROID_USER_HOME"), filepath.Join(home, ".android"))
	multi["android-cache"] = []string{
		filepath.Join(androidHome, "cache"),
		filepath.Join(androidHome, "build-cache"),
	}
	multi["xcode-device-support"] = xcodeDeviceSupportPaths(home)
	if pw := env.Get("PLAYWRIGHT_BROWSERS_PATH"); pw != "" && pw != "0" {
		multi["playwright"] = []string{pw}
	} else {
		pwPaths := make([]string, 0, 1+len(extraPlaywrightPaths(home)))
		if paths["playwright"] != "" {
			pwPaths = append(pwPaths, paths["playwright"])
		}
		pwPaths = append(pwPaths, extraPlaywrightPaths(home)...)
		multi["playwright"] = pwPaths
	}

	// Safe temporary AI agent caches (never configs, auth, skills, rules,
	// memory, or session databases).
	claudeDir := or(env.Get("CLAUDE_CONFIG_DIR"), filepath.Join(home, ".claude"))
	var claudePaths []string
	for _, sub := range claudeTempDirs {
		claudePaths = append(claudePaths, filepath.Join(claudeDir, sub))
	}
	claudePaths = append(claudePaths, oldClaudeVersions(env, home, snap)...)
	claudePaths = append(claudePaths, claudeExtraCachePaths(env, home, isDir(claudeDir))...)
	multi["claude-cache"] = claudePaths

	codexDir := or(env.Get("CODEX_HOME"), filepath.Join(home, ".codex"))
	var codexPaths []string
	for _, sub := range codexTempDirs {
		codexPaths = append(codexPaths, filepath.Join(codexDir, sub))
	}
	codexPaths = append(codexPaths, oldCodexDaemonReleases(codexDir)...)
	codexPaths = append(codexPaths, codexExtraLogPaths(env, home)...)
	multi["codex-cache"] = codexPaths
	multi["codex-worktrees"] = []string{filepath.Join(codexDir, "worktrees")}

	multi["gemini-cache"] = geminiCachePaths(home)
	multi["antigravity-cache"] = antigravityCachePaths(env, home)
	multi["antigravity-recordings"] = antigravityRecordingPaths(home)

	copilotDir := or(env.Get("COPILOT_HOME"), filepath.Join(home, ".copilot"))
	var copilotPaths []string
	for _, sub := range copilotTempDirs {
		copilotPaths = append(copilotPaths, filepath.Join(copilotDir, sub))
	}
	multi["copilot-cache"] = copilotPaths

	multi["opencode-cache"] = opencodeCachePaths(env, home)
	multi["cursor-cache"] = cursorCachePaths(env, home)
	multi["cursor-worktrees"] = []string{filepath.Join(home, ".cursor", "worktrees")}
	multi["windsurf-cache"] = windsurfCachePaths(env, home)
	multi["devin-cache"] = electronCachePaths(electronAppData(env, home, "Devin"))
	multi["vscode-cache"] = electronCachePaths(electronAppData(env, home, "Code"))
	multi["zed-cache"] = zedCachePaths(env, home)
	multi["jetbrains-old"] = jetbrainsOldVersionDirs(env, home, snap)

	var out []inventory.Cache
	seen := map[string]bool{}
	for _, id := range cacheOrder {
		candidates := multi[id]
		if len(candidates) == 0 && paths[id] != "" {
			candidates = []string{paths[id]}
		}
		allowFiles := id == "claude-cache"
		strictNoSymlink := isStrictNoSymlinkCache(id)
		var kept []string
		for _, p := range candidates {
			if p == "" || seen[p] || !filepath.IsAbs(p) {
				continue
			}
			if strictNoSymlink && isSymlink(p) {
				continue
			}
			if allowFiles {
				if !isEntry(p) {
					continue
				}
			} else if !isDir(p) {
				continue
			}
			seen[p] = true
			kept = append(kept, p)
		}
		if len(kept) == 0 {
			continue
		}
		c := inventory.Cache{ID: id, Path: kept[0], OptIn: isOptInCache(id)}
		if len(kept) > 1 {
			c.Paths = kept
		}
		out = append(out, c)
	}
	// A JetBrains IDE's caches and indexes, made again when it opens a
	// project, one folder each.
	if ed, ok := snap.Tool("editors"); ok && ed.Editors != nil {
		for _, e := range ed.Editors.Editors {
			if e.Caches != "" && !seen[e.Caches] && isDir(e.Caches) {
				seen[e.Caches] = true
				out = append(out, inventory.Cache{ID: "jetbrains", Path: e.Caches})
			}
		}
	}
	return out
}

func isOptInCache(id string) bool {
	switch id {
	case "npm-npx", "xcode-device-support", "xcode-archives",
		"huggingface", "torch",
		"codex-runtimes", "codex-worktrees",
		"antigravity-recordings", "cursor-worktrees",
		"jetbrains-old":
		return true
	}
	return false
}

func isStrictNoSymlinkCache(id string) bool {
	switch id {
	case "claude-cache", "codex-cache", "codex-runtimes", "codex-worktrees",
		"gemini-cache", "antigravity-cache", "antigravity-recordings",
		"copilot-cache", "opencode-cache",
		"cursor-cache", "cursor-worktrees",
		"windsurf-cache", "devin-cache", "vscode-cache", "zed-cache",
		"jetbrains-logs", "jetbrains-old",
		"npm-npx", "pnpm-cache", "xcode-simulators", "xcode-device-support", "xcode-archives":
		return true
	}
	return false
}

func electronCachePaths(appData string) []string {
	if appData == "" || isSymlink(appData) {
		return nil
	}
	out := make([]string, 0, len(electronCacheSubdirs))
	for _, sub := range electronCacheSubdirs {
		out = append(out, filepath.Join(appData, sub))
	}
	return out
}

func geminiCachePaths(home string) []string {
	geminiDir := filepath.Join(home, ".gemini")
	out := []string{filepath.Join(geminiDir, "cache")}
	tmpDir := filepath.Join(geminiDir, "tmp")
	if isSymlink(tmpDir) || !isDir(tmpDir) {
		return out
	}
	entries, err := os.ReadDir(tmpDir)
	if err != nil {
		return out
	}
	for _, entry := range entries {
		if entry.Type()&os.ModeSymlink != 0 || !entry.IsDir() {
			continue
		}
		sub := filepath.Join(tmpDir, entry.Name())
		for _, name := range []string{"logs", "checkpoints", "shell-snapshots"} {
			out = append(out, filepath.Join(sub, name))
		}
	}
	return out
}

var antigravitySubdirs = []string{"antigravity", "antigravity-cli", "antigravity-acp", "antigravity-ide"}

func antigravityCachePaths(env sysenv.Env, home string) []string {
	geminiDir := filepath.Join(home, ".gemini")
	var out []string
	for _, root := range antigravitySubdirs {
		base := filepath.Join(geminiDir, root)
		if isSymlink(base) {
			continue
		}
		for _, sub := range []string{"cache", "log", "crashes"} {
			out = append(out, filepath.Join(base, sub))
		}
	}
	out = append(out, filepath.Join(geminiDir, "antigravity-backup"))
	out = append(out, electronCachePaths(electronAppData(env, home, "Antigravity"))...)
	return out
}

func antigravityRecordingPaths(home string) []string {
	geminiDir := filepath.Join(home, ".gemini")
	out := make([]string, 0, len(antigravitySubdirs))
	for _, root := range antigravitySubdirs {
		base := filepath.Join(geminiDir, root)
		if isSymlink(base) {
			continue
		}
		out = append(out, filepath.Join(base, "browser_recordings"))
	}
	return out
}

func cursorCachePaths(env sysenv.Env, home string) []string {
	out := []string{filepath.Join(home, ".cursor", "logs")}
	return append(out, electronCachePaths(cursorAppData(env, home))...)
}

func windsurfCachePaths(env sysenv.Env, home string) []string {
	out := []string{filepath.Join(home, ".codeium", "windsurf", "cache")}
	return append(out, electronCachePaths(electronAppData(env, home, "Windsurf"))...)
}

// oldCodexDaemonReleases returns superseded daemon release directories inside
// ~/.codex/packages/app-server-daemon/releases/*, always protecting the target
// of the current symlink and the newest entry so releases/ is never emptied.
func oldCodexDaemonReleases(codexDir string) []string {
	daemonDir := filepath.Join(codexDir, "packages", "app-server-daemon")
	releasesDir := filepath.Join(daemonDir, "releases")
	if isSymlink(daemonDir) || isSymlink(releasesDir) || !isDir(releasesDir) {
		return nil
	}
	active := map[string]bool{}
	currentLink := filepath.Join(daemonDir, "current")
	if real, err := filepath.EvalSymlinks(currentLink); err == nil && real != "" {
		active[filepath.Clean(real)] = true
	}
	activeInfo, _ := os.Stat(currentLink)
	entries, err := os.ReadDir(releasesDir)
	if err != nil {
		return nil
	}
	type relEntry struct {
		name    string
		path    string
		modTime int64
		active  bool
	}
	var list []relEntry
	for _, e := range entries {
		if e.Type()&os.ModeSymlink != 0 || !e.IsDir() {
			continue
		}
		p := filepath.Join(releasesDir, e.Name())
		clean := filepath.Clean(p)
		isAct := active[clean]
		if !isAct {
			if real, err := filepath.EvalSymlinks(p); err == nil && active[filepath.Clean(real)] {
				isAct = true
			}
		}
		var mt int64
		if info, err := e.Info(); err == nil {
			mt = info.ModTime().UnixNano()
			if !isAct && activeInfo != nil && os.SameFile(activeInfo, info) {
				isAct = true
			}
		}
		list = append(list, relEntry{name: e.Name(), path: p, modTime: mt, active: isAct})
	}
	if len(list) <= 1 {
		return nil
	}
	best := 0
	for i := 1; i < len(list); i++ {
		if compareReleaseVersion(list[i].name, list[i].modTime, list[best].name, list[best].modTime) > 0 {
			best = i
		}
	}
	list[best].active = true
	var out []string
	for _, item := range list {
		if !item.active {
			out = append(out, item.path)
		}
	}
	slices.Sort(out)
	return out
}

func compareReleaseVersion(aName string, aMod int64, bName string, bMod int64) int {
	av := "v" + strings.TrimPrefix(strings.Split(aName, "-")[0], "v")
	bv := "v" + strings.TrimPrefix(strings.Split(bName, "-")[0], "v")
	if semver.IsValid(av) && semver.IsValid(bv) {
		if c := semver.Compare(av, bv); c != 0 {
			return c
		}
	}
	return cmp.Or(cmp.Compare(aMod, bMod), cmp.Compare(aName, bName))
}

// jetbrainsProductPrefixes lists JetBrains IDE data-directory prefixes (longest
// first so PyCharmCE matches before PyCharm). Excludes AndroidStudio, which is
// managed on the Mobile page.
var jetbrainsProductPrefixes = []string{
	"IntelliJIdea", "Writerside", "PyCharmCE", "DataSpell", "RustRover",
	"PhpStorm", "WebStorm", "RubyMine", "DataGrip", "PyCharm",
	"GoLand", "IdeaIC", "CLion", "Rider", "Aqua",
}

type jbVersion struct {
	year, minor, patch int
}

func (v jbVersion) compare(o jbVersion) int {
	return cmp.Or(cmp.Compare(v.year, o.year), cmp.Compare(v.minor, o.minor), cmp.Compare(v.patch, o.patch))
}

func parseJetBrainsDataDir(name string) (string, jbVersion, bool) {
	for _, prefix := range jetbrainsProductPrefixes {
		rest, ok := strings.CutPrefix(name, prefix)
		if !ok || rest == "" {
			continue
		}
		parts := strings.Split(rest, ".")
		if len(parts) < 2 || len(parts) > 3 {
			return "", jbVersion{}, false
		}
		year, err1 := strconv.Atoi(parts[0])
		minor, err2 := strconv.Atoi(parts[1])
		if err1 != nil || err2 != nil || year < 2015 || year > 2099 || minor < 0 || minor > 99 {
			return "", jbVersion{}, false
		}
		patch := 0
		if len(parts) == 3 {
			p, err3 := strconv.Atoi(parts[2])
			if err3 != nil || p < 0 || p > 99 {
				return "", jbVersion{}, false
			}
			patch = p
		}
		return prefix, jbVersion{year: year, minor: minor, patch: patch}, true
	}
	return "", jbVersion{}, false
}

// jetbrainsOldVersionDirs returns superseded JetBrains IDE data and cache
// folders (e.g. PhpStorm2026.2 when PhpStorm2026.3 is installed). Only folders
// strictly older than an installed IDE of the same product are returned;
// shared directories (Toolbox, Daemon, consentOptions) and uninstalled IDEs
// are never touched.
func jetbrainsOldVersionDirs(env sysenv.Env, home string, snap *inventory.Snapshot) []string {
	if snap == nil {
		return nil
	}
	ed, ok := snap.Tool("editors")
	if !ok || ed.Editors == nil {
		return nil
	}
	activeNames := map[string]bool{}
	maxVer := map[string]jbVersion{}
	for _, e := range ed.Editors.Editors {
		if e.Config == "" {
			continue
		}
		activeNames[strings.ToLower(e.Config)] = true
		if prefix, ver, ok := parseJetBrainsDataDir(e.Config); ok {
			if cur, exists := maxVer[prefix]; !exists || ver.compare(cur) > 0 {
				maxVer[prefix] = ver
			}
		}
	}
	if len(maxVer) == 0 {
		return nil
	}
	var out []string
	for _, parent := range jetbrainsParentDirs(env, home) {
		if parent == "" || isSymlink(parent) || !isDir(parent) {
			continue
		}
		entries, err := os.ReadDir(parent)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if entry.Type()&os.ModeSymlink != 0 || !entry.IsDir() {
				continue
			}
			name := entry.Name()
			if activeNames[strings.ToLower(name)] {
				continue
			}
			prefix, ver, ok := parseJetBrainsDataDir(name)
			if !ok {
				continue
			}
			newest, installed := maxVer[prefix]
			if !installed || ver.compare(newest) >= 0 {
				continue
			}
			out = append(out, filepath.Join(parent, name))
		}
	}
	slices.Sort(out)
	return out
}

// oldClaudeVersions returns old native installer versions in
// ~/.local/share/claude/versions/*, always protecting any active version
// referenced by Claude installations or ~/.local/bin/claude, and falling back
// to protecting the newest entry so versions/ is never emptied.
func oldClaudeVersions(env sysenv.Env, home string, snap *inventory.Snapshot) []string {
	active := map[string]bool{}
	markActive := func(p string) {
		if p == "" {
			return
		}
		active[filepath.Clean(p)] = true
		if real, err := filepath.EvalSymlinks(p); err == nil && real != "" {
			active[filepath.Clean(real)] = true
		}
	}
	if snap != nil {
		for _, ag := range snap.Agents {
			if ag.ID != "claude" {
				continue
			}
			for _, in := range ag.Installations {
				markActive(in.Path)
				markActive(in.RealPath)
			}
		}
	}
	for _, name := range []string{"claude", "claude.exe"} {
		markActive(filepath.Join(home, ".local", "bin", name))
	}

	var out []string
	for _, dir := range claudeVersionsDirs(env, home) {
		if dir == "" || isSymlink(dir) || !isDir(dir) {
			continue
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		type verEntry struct {
			name    string
			path    string
			modTime int64
			active  bool
		}
		var list []verEntry
		for _, e := range entries {
			if e.Type()&os.ModeSymlink != 0 {
				continue
			}
			p := filepath.Join(dir, e.Name())
			clean := filepath.Clean(p)
			isAct := active[clean]
			if !isAct {
				if real, err := filepath.EvalSymlinks(p); err == nil && active[filepath.Clean(real)] {
					isAct = true
				}
			}
			if !isAct {
				for act := range active {
					if withinDir(act, clean) {
						isAct = true
						break
					}
				}
			}
			var mt int64
			if info, err := e.Info(); err == nil {
				mt = info.ModTime().UnixNano()
			}
			list = append(list, verEntry{name: e.Name(), path: p, modTime: mt, active: isAct})
		}
		if len(list) <= 1 {
			continue
		}
		// Always protect the newest version by semver (or mtime if unparseable),
		// in addition to any active binary path, so staged updates are never deleted.
		best := 0
		for i := 1; i < len(list); i++ {
			if compareClaudeVersion(list[i].name, list[i].modTime, list[best].name, list[best].modTime) > 0 {
				best = i
			}
		}
		list[best].active = true
		for _, item := range list {
			if !item.active {
				out = append(out, item.path)
			}
		}
	}
	slices.Sort(out)
	return out
}

func compareClaudeVersion(aName string, aMod int64, bName string, bMod int64) int {
	av := "v" + strings.TrimPrefix(aName, "v")
	bv := "v" + strings.TrimPrefix(bName, "v")
	if semver.IsValid(av) && semver.IsValid(bv) {
		if c := semver.Compare(av, bv); c != 0 {
			return c
		}
	}
	return cmp.Or(cmp.Compare(aMod, bMod), cmp.Compare(aName, bName))
}

func or(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func isEntry(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func isSymlink(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.Mode()&os.ModeSymlink != 0
}
