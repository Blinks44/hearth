package ui

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/sysmon"
)

type processVisual struct {
	logoSlug  string // embedded resources/icons/logo/<slug>.svg when non-empty
	lucide    string // fallback Lucide icon name
	tint      processIconTint
	groupKey  string // normalized app/process group identifier
	groupName string // display title when grouped
}

type processIconTint int

const (
	procTintMuted processIconTint = iota
	procTintFaint
	procTintAccent
	procTintInfo
	procTintSuccess
	procTintWarning
)

type procBrandRule struct {
	match string
	slug  string
	group string
}

// Ordered from more specific patterns to shorter names so helpers and IDEs
// resolve cleanly to their owning app icons from resources/icons/logo/.
var processBrandRules = []procBrandRule{
	// Browsers
	{match: "google chrome", slug: "googlechrome", group: "Google Chrome"},
	{match: "chromium", slug: "googlechrome", group: "Chromium"},
	{match: "chrome", slug: "googlechrome", group: "Google Chrome"},
	{match: "firefox", slug: "firefox", group: "Firefox"},
	{match: "brave", slug: "brave", group: "Brave"},
	{match: "microsoft edge", slug: "microsoftedge", group: "Microsoft Edge"},
	{match: "msedge", slug: "microsoftedge", group: "Microsoft Edge"},
	{match: "arc", slug: "arc", group: "Arc"},

	// Editors & IDEs
	{match: "visual studio code", slug: "visualstudiocode", group: "VS Code"},
	{match: "code helper", slug: "visualstudiocode", group: "VS Code"},
	{match: "antigravity", slug: "antigravity", group: "Antigravity"},
	{match: "cursor", slug: "cursor", group: "Cursor"},
	{match: "windsurf", slug: "windsurf", group: "Windsurf"},
	{match: "webstorm", slug: "webstorm", group: "WebStorm"},
	{match: "phpstorm", slug: "phpstorm", group: "PhpStorm"},
	{match: "goland", slug: "goland", group: "GoLand"},
	{match: "pycharm", slug: "pycharm", group: "PyCharm"},
	{match: "intellij", slug: "intellijidea", group: "IntelliJ IDEA"},
	{match: "clion", slug: "clion", group: "CLion"},
	{match: "rider", slug: "rider", group: "Rider"},
	{match: "datagrip", slug: "datagrip", group: "DataGrip"},
	{match: "dataspell", slug: "dataspell", group: "DataSpell"},
	{match: "rubymine", slug: "rubymine", group: "RubyMine"},
	{match: "android studio", slug: "androidstudio", group: "Android Studio"},
	{match: "fleet", slug: "jetbrainsfleet", group: "Fleet"},
	{match: "xcode", slug: "xcode", group: "Xcode"},
	{match: "sublime", slug: "sublimetext", group: "Sublime Text"},
	{match: "zed", slug: "zed", group: "Zed"},
	{match: "neovim", slug: "neovim", group: "Neovim"},
	{match: "nvim", slug: "neovim", group: "Neovim"},
	{match: "emacs", slug: "emacs", group: "Emacs"},
	{match: "helix", slug: "helix", group: "Helix"},

	// Communication & desktop apps
	{match: "telegram", slug: "telegram", group: "Telegram"},
	{match: "slack", slug: "slack", group: "Slack"},
	{match: "discord", slug: "discord", group: "Discord"},
	{match: "zoom", slug: "zoom", group: "Zoom"},
	{match: "mattermost", slug: "mattermost", group: "Mattermost"},
	{match: "notion", slug: "notion", group: "Notion"},
	{match: "obsidian", slug: "obsidian", group: "Obsidian"},
	{match: "figma", slug: "figma", group: "Figma"},
	{match: "sketch", slug: "sketch", group: "Sketch"},
	{match: "linear", slug: "linear", group: "Linear"},
	{match: "raycast", slug: "raycast", group: "Raycast"},
	{match: "spotify", slug: "spotify", group: "Spotify"},
	{match: "1password", slug: "1password", group: "1Password"},
	{match: "bitwarden", slug: "bitwarden", group: "Bitwarden"},
	{match: "postman", slug: "postman", group: "Postman"},
	{match: "insomnia", slug: "insomnia", group: "Insomnia"},
	{match: "bruno", slug: "bruno", group: "Bruno"},
	{match: "dbeaver", slug: "dbeaver", group: "DBeaver"},

	// Terminals & shells
	{match: "ghostty", slug: "ghostty", group: "Ghostty"},
	{match: "iterm", slug: "iterm2", group: "iTerm2"},
	{match: "wezterm", slug: "wezterm", group: "WezTerm"},
	{match: "warp", slug: "warp", group: "Warp"},
	{match: "tmux", slug: "tmux", group: "tmux"},

	// Containers, Kubernetes, AI & networking
	{match: "colima", slug: "colima", group: "Colima"},
	{match: "limactl", slug: "colima", group: "Colima"},
	{match: "rancher", slug: "rancher", group: "Rancher Desktop"},
	{match: "podman", slug: "podman", group: "Podman"},
	{match: "docker", slug: "docker", group: "Docker"},
	{match: "kubectl", slug: "kubernetes", group: "Kubernetes"},
	{match: "kube-", slug: "kubernetes", group: "Kubernetes"},
	{match: "kubelet", slug: "kubernetes", group: "Kubernetes"},
	{match: "k3s", slug: "k3s", group: "k3s"},
	{match: "ollama", slug: "ollama", group: "Ollama"},
	{match: "claude", slug: "claude", group: "Claude"},
	{match: "tailscale", slug: "tailscale", group: "Tailscale"},
	{match: "wireguard", slug: "wireguard", group: "WireGuard"},
	{match: "ngrok", slug: "ngrok", group: "ngrok"},
	{match: "cloudflared", slug: "cloudflare", group: "Cloudflare"},

	// Databases & web servers
	{match: "postgres", slug: "postgresql", group: "PostgreSQL"},
	{match: "redis", slug: "redis", group: "Redis"},
	{match: "mariadb", slug: "mariadb", group: "MariaDB"},
	{match: "mysql", slug: "mysql", group: "MySQL"},
	{match: "mongod", slug: "mongodb", group: "MongoDB"},
	{match: "clickhouse", slug: "clickhouse", group: "ClickHouse"},
	{match: "elasticsearch", slug: "elasticsearch", group: "Elasticsearch"},
	{match: "memcached", slug: "memcached", group: "Memcached"},
	{match: "rabbitmq", slug: "rabbitmq", group: "RabbitMQ"},
	{match: "meilisearch", slug: "meilisearch", group: "Meilisearch"},
	{match: "minio", slug: "minio", group: "MinIO"},
	{match: "nginx", slug: "nginx", group: "nginx"},
	{match: "caddy", slug: "caddy", group: "Caddy"},
	{match: "traefik", slug: "traefikproxy", group: "Traefik"},
	{match: "haproxy", slug: "haproxy", group: "HAProxy"},
	{match: "prometheus", slug: "prometheus", group: "Prometheus"},
	{match: "grafana", slug: "grafana", group: "Grafana"},
	{match: "supabase", slug: "supabase", group: "Supabase"},
}

// Exact executable basenames for short runtime/CLI names so substrings never
// falsely match unrelated OS daemons (e.g. "go" in "google", "air" in "airportd").
var exactBinaryBrands = map[string]procBrandRule{
	"code":          {slug: "visualstudiocode", group: "VS Code"},
	"idea":          {slug: "intellijidea", group: "IntelliJ IDEA"},
	"vim":           {slug: "vim", group: "Vim"},
	"zsh":           {slug: "zsh", group: "zsh"},
	"bash":          {slug: "bash", group: "bash"},
	"nu":            {slug: "nushell", group: "Nushell"},
	"node":          {slug: "nodedotjs", group: "Node.js"},
	"bun":           {slug: "bun", group: "Bun"},
	"deno":          {slug: "deno", group: "Deno"},
	"npm":           {slug: "npm", group: "npm"},
	"pnpm":          {slug: "pnpm", group: "pnpm"},
	"yarn":          {slug: "yarn", group: "Yarn"},
	"go":            {slug: "go", group: "Go"},
	"gopls":         {slug: "go", group: "Go"},
	"dlv":           {slug: "go", group: "Go"},
	"python":        {slug: "python", group: "Python"},
	"python3":       {slug: "python", group: "Python"},
	"pyright":       {slug: "python", group: "Python"},
	"ruff":          {slug: "python", group: "Python"},
	"uvicorn":       {slug: "python", group: "Python"},
	"gunicorn":      {slug: "python", group: "Python"},
	"uv":            {slug: "uv", group: "uv"},
	"php":           {slug: "php", group: "PHP"},
	"php-fpm":       {slug: "php", group: "PHP"},
	"composer":      {slug: "composer", group: "Composer"},
	"ruby":          {slug: "ruby", group: "Ruby"},
	"cargo":         {slug: "rust", group: "Rust"},
	"rustc":         {slug: "rust", group: "Rust"},
	"rust-analyzer": {slug: "rust", group: "Rust"},
	"java":          {slug: "openjdk", group: "Java"},
	"javac":         {slug: "openjdk", group: "Java"},
	"gradle":        {slug: "gradle", group: "Gradle"},
	"mvn":           {slug: "apachemaven", group: "Maven"},
	"dotnet":        {slug: "dotnet", group: ".NET"},
	"beam.smp":      {slug: "elixir", group: "Elixir"},
	"zig":           {slug: "zig", group: "Zig"},
	"git":           {slug: "git", group: "Git"},
	"ffmpeg":        {slug: "ffmpeg", group: "FFmpeg"},
	"brew":          {slug: "homebrew", group: "Homebrew"},
	"mise":          {slug: "mise", group: "mise"},
	"helm":          {slug: "helm", group: "Helm"},
	"terraform":     {slug: "terraform", group: "Terraform"},
	"tofu":          {slug: "opentofu", group: "OpenTofu"},
	"ansible":       {slug: "ansible", group: "Ansible"},
	"httpd":         {slug: "apache", group: "Apache"},
	"psql":          {slug: "postgresql", group: "PostgreSQL"},
	"sqlite3":       {slug: "sqlite", group: "SQLite"},
	"duckdb":        {slug: "duckdb", group: "DuckDB"},
	"curl":          {slug: "curl", group: "curl"},
}

func resolveProcessVisual(proc sysmon.ProcessInfo) processVisual {
	baseName := strings.TrimSuffix(strings.ToLower(proc.Name), ".exe")
	pathSlash := strings.ReplaceAll(proc.Path, "\\", "/")
	pathLower := strings.ToLower(pathSlash)
	appBundle := extractMacAppBundle(pathSlash)
	appLower := strings.ToLower(appBundle)

	// 1. Check macOS .app bundle name first (groups all Helpers under their parent app).
	if appLower != "" {
		if slug, grp, ok := matchProcessBrand(appLower, ""); ok {
			return processVisual{
				logoSlug:  slug,
				groupKey:  "app:" + strings.ToLower(grp),
				groupName: grp,
			}
		}
	}

	// 2. Check exact executable name (handles node, go, gopls, python3.13, php, etc.).
	if rule, ok := matchExactBinary(baseName); ok {
		// Upgrade generic node/bun/deno icon when a well-known framework is in the badge/args.
		slug := rule.slug
		if slug == "nodedotjs" || slug == "bun" || slug == "deno" {
			if fw := matchFrameworkLogo(proc); fw != "" {
				slug = fw
			}
		}
		grp := rule.group
		if appBundle != "" {
			grp = appBundle
		}
		return processVisual{
			logoSlug:  slug,
			groupKey:  "bin:" + strings.ToLower(grp),
			groupName: grp,
		}
	}

	// 3. Check Go test binaries (e.g. "ui.test" or badge "Go").
	if strings.EqualFold(proc.Badge, "go") || strings.HasSuffix(baseName, ".test") {
		return processVisual{
			logoSlug:  "go",
			groupKey:  "bin:" + baseName,
			groupName: proc.Name,
		}
	}

	// 4. Match broader brand keywords against process name and executable path.
	if slug, grp, ok := matchProcessBrand(baseName, pathLower); ok {
		return processVisual{
			logoSlug:  slug,
			groupKey:  "app:" + strings.ToLower(grp),
			groupName: grp,
		}
	}

	// 5. Fallback Lucide icon based on known system/desktop apps, dev category, or OS status.
	grpName := proc.Name
	if appBundle != "" {
		grpName = appBundle
	}
	grpKey := "proc:" + strings.ToLower(grpName)

	if baseName == "hearth" || appLower == "hearth" {
		return processVisual{lucide: "flame", tint: procTintAccent, groupKey: "app:hearth", groupName: "Hearth"}
	}

	switch proc.Category {
	case sysmon.CatModels:
		return processVisual{lucide: "sparkles", tint: procTintWarning, groupKey: grpKey, groupName: grpName}
	case sysmon.CatEditorLSP:
		return processVisual{lucide: "code-xml", tint: procTintInfo, groupKey: grpKey, groupName: grpName}
	case sysmon.CatDocker:
		return processVisual{lucide: "container", tint: procTintAccent, groupKey: grpKey, groupName: grpName}
	case sysmon.CatDatabase:
		return processVisual{lucide: "database", tint: procTintSuccess, groupKey: grpKey, groupName: grpName}
	case sysmon.CatDevServer:
		return processVisual{lucide: "globe", tint: procTintSuccess, groupKey: grpKey, groupName: grpName}
	}

	switch baseName {
	case "powershell", "pwsh", "cmd", "conhost", "windowsterminal", "wt", "sh", "dash", "fish", "csh", "tcsh", "login":
		return processVisual{lucide: "terminal", tint: procTintMuted, groupKey: grpKey, groupName: grpName}
	case "finder", "explorer", "nautilus", "dolphin", "thunar", "nemo":
		return processVisual{lucide: "folder-open", tint: procTintMuted, groupKey: grpKey, groupName: grpName}
	}
	if isDesktopShellProcess(baseName) {
		return processVisual{lucide: "layout-dashboard", tint: procTintFaint, groupKey: grpKey, groupName: grpName}
	}

	if isSystemProcess(proc) {
		return processVisual{lucide: "settings", tint: procTintFaint, groupKey: grpKey, groupName: grpName}
	}
	if strings.Contains(pathLower, "/local/bin/") || strings.Contains(pathLower, "/homebrew/bin/") {
		return processVisual{lucide: "terminal", tint: procTintMuted, groupKey: grpKey, groupName: grpName}
	}
	return processVisual{lucide: "box", tint: procTintMuted, groupKey: grpKey, groupName: grpName}
}

func isDesktopShellProcess(baseLower string) bool {
	switch baseLower {
	case "gnome-shell", "mutter", "kwin", "kwin_wayland", "plasmashell", "sway", "hyprland", "xfwm4",
		"startmenuexperiencehost", "searchhost", "sihost", "dwm", "shellhost", "dock":
		return true
	}
	return strings.HasPrefix(baseLower, "gnome-") || strings.HasPrefix(baseLower, "xdg-desktop")
}

func extractMacAppBundle(pathSlash string) string {
	idx := strings.Index(pathSlash, ".app/")
	if idx <= 0 {
		return ""
	}
	prefix := pathSlash[:idx]
	if slash := strings.LastIndexByte(prefix, '/'); slash >= 0 {
		prefix = prefix[slash+1:]
	}
	return strings.TrimSpace(prefix)
}

func hasVersionBoundary(base, prefix string) bool {
	if !strings.HasPrefix(base, prefix) || len(base) == len(prefix) {
		return false
	}
	next := base[len(prefix)]
	return next == '-' || (next >= '0' && next <= '9')
}

func matchExactBinary(base string) (procBrandRule, bool) {
	if r, ok := exactBinaryBrands[base]; ok {
		return r, true
	}
	// Strip trailing version suffixes like python3.13, php8.4, node22, php-fpm.
	for _, prefix := range []string{"python", "php", "node"} {
		if hasVersionBoundary(base, prefix) {
			return exactBinaryBrands[prefix], true
		}
	}
	return procBrandRule{}, false
}

func matchProcessBrand(nameLower, pathLower string) (slug, group string, ok bool) {
	for _, r := range processBrandRules {
		if r.match == "arc" {
			// Avoid matching "search", "archive", etc.
			if nameLower != "arc" && !strings.HasPrefix(nameLower, "arc ") && !strings.Contains(pathLower, "/arc.app/") {
				continue
			}
		} else if !strings.Contains(nameLower, r.match) && (pathLower == "" || !strings.Contains(pathLower, r.match)) {
			continue
		}
		return r.slug, r.group, true
	}
	return "", "", false
}

func matchFrameworkLogo(proc sysmon.ProcessInfo) string {
	badge := strings.ToLower(proc.Badge)
	switch badge {
	case "vite":
		return "vite"
	case "next.js", "nextjs":
		return "nextdotjs"
	case "astro":
		return "astro"
	case "nuxt":
		return "nuxt"
	case "svelte", "sveltekit":
		return "svelte"
	case "expo":
		return "expo"
	case "rsbuild":
		return "rsbuild"
	}
	return ""
}

func isSystemProcess(proc sysmon.ProcessInfo) bool {
	if !proc.Own || proc.Path == "" {
		return true
	}
	if ops.SystemProgram(proc.Path) {
		return true
	}
	lower := strings.ToLower(proc.Name)
	return strings.HasPrefix(lower, "com.apple.") || lower == "windowserver" || lower == "kernel_task"
}

func renderProcessIcon(vis processVisual) {
	iconCol := s.Palette.TextMuted
	switch vis.tint {
	case procTintFaint:
		iconCol = pal.TextFaint
	case procTintAccent:
		iconCol = pal.AccentInk
	case procTintInfo:
		iconCol = pal.InfoText
	case procTintSuccess:
		iconCol = pal.SuccessText
	case procTintWarning:
		iconCol = pal.WarningText
	}

	ui.Box().Style(s.Width(26), s.Height(26), s.Radius(7), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true), s.Background(pal.Subtle), s.BorderWidth(1), s.BorderColor(pal.Line)).Children(func() {
		if vis.logoSlug != "" {
			iconOrLogo("brand/"+vis.logoSlug, 15, iconCol)
			return
		}
		name := vis.lucide
		if name == "" {
			name = "box"
		}
		ui.Icon(Icon(name)).Style(s.Width(13), s.Height(13), s.TextColor(iconCol))
	})
}
