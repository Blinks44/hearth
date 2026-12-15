package inventory

import (
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// ListenerRole categorizes an observed TCP listening process.
type ListenerRole int

const (
	RoleOther ListenerRole = iota
	RoleDevServer
	RoleDatabase
	RoleKubeForward
	RoleIDE
	RoleSystem
)

// DevServerInfo is the static classification of a listening process.
type DevServerInfo struct {
	// Kind is the recognized framework or runtime label (e.g. "Next.js", "Vite", "Go").
	Kind string
	// Role is the high-level category of the process.
	Role ListenerRole
	// HTTPOpenable reports whether opening http(s)://localhost:<port> makes sense.
	HTTPOpenable bool
}

var (
	secretKeyPattern   = regexp.MustCompile(`(?i)(?:^|[_-])(token|secret|password|passwd|pwd|api[_-]?key|access[_-]?key|private[_-]?key|auth|bearer|credential|cookie|session[_-]?key|dsn|connection[_-]?string)$`)
	urlUserPassPattern = regexp.MustCompile(`([a-zA-Z][a-zA-Z0-9+.-]*://)([^/\s@:]*):([^/\s@]+)@`)
	urlTokenPattern    = regexp.MustCompile(`([a-zA-Z][a-zA-Z0-9+.-]*://)([^/\s@:]+)@`)
	authHeaderPattern  = regexp.MustCompile(`(?i)\b(bearer|basic)\s+\S+`)
)

func isPortToken(s string) bool {
	if len(s) == 0 || len(s) > 5 {
		return false
	}
	n := 0
	for i := range len(s) {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
		n = n*10 + int(s[i]-'0')
	}
	return n >= 1 && n <= 65535
}

// RedactArgs returns a copy of command-line arguments with likely secret values
// replaced by "[redacted]". Flag names and non-secret paths are preserved so
// Hearth can classify dev servers without retaining credentials.
func RedactArgs(args []string) []string {
	if len(args) == 0 {
		return nil
	}
	out := make([]string, 0, len(args))
	redactNext := false
	for i, arg := range args {
		if i > 32 {
			break
		}
		if redactNext {
			out = append(out, "[redacted]")
			redactNext = false
			continue
		}
		// URLs with embedded user:pass@host, :pass@host, or token@host.
		if strings.Contains(arg, "://") && strings.Contains(arg, "@") {
			if urlUserPassPattern.MatchString(arg) {
				arg = urlUserPassPattern.ReplaceAllString(arg, `${1}${2}:[redacted]@`)
			} else {
				arg = urlTokenPattern.ReplaceAllString(arg, `${1}[redacted]@`)
			}
		}
		// --flag=value or KEY=value.
		if key, _, hasEq := strings.Cut(arg, "="); hasEq {
			cleanKey := strings.TrimLeft(key, "-")
			if secretKeyPattern.MatchString(cleanKey) {
				out = append(out, key+"=[redacted]")
				continue
			}
		}
		// Standalone secret flag whose value is the next argument.
		// Preserve numeric ports after -p (e.g. "next dev -p 3000").
		if strings.HasPrefix(arg, "-") {
			cleanFlag := strings.TrimLeft(arg, "-")
			if secretKeyPattern.MatchString(cleanFlag) {
				out = append(out, arg)
				redactNext = true
				continue
			}
			if cleanFlag == "p" {
				out = append(out, arg)
				if i+1 < len(args) && !isPortToken(args[i+1]) {
					redactNext = true
				}
				continue
			}
			// Attached mysql-style -pSECRET when not a numeric port.
			if strings.HasPrefix(arg, "-p") && len(arg) > 2 && !isPortToken(arg[2:]) {
				out = append(out, "-p[redacted]")
				continue
			}
		}
		// Inline or header-embedded "Bearer <token>" or "Basic <token>".
		if authHeaderPattern.MatchString(arg) {
			arg = authHeaderPattern.ReplaceAllString(arg, `${1} [redacted]`)
		}
		out = append(out, arg)
	}
	return out
}

var (
	logKVSecretPattern = regexp.MustCompile(`(?i)\b([a-z0-9_.-]*(?:token|secret|password|passwd|pwd|api[_-]?key|access[_-]?key|private[_-]?key|credential|cookie|session[_-]?key|dsn|connection[_-]?string))\s*([:=])\s*(?:"[^"]*"|'[^']*'|[^\s,;]+)`)
	logTokenPrefixPat  = regexp.MustCompile(`\b(?:sk-[A-Za-z0-9_-]{16,}|gh[pousr]_[A-Za-z0-9]{20,}|AKIA[0-9A-Z]{16}|xox[baprs]-[A-Za-z0-9-]{16,}|eyJ[A-Za-z0-9_-]{10,}\.eyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,})\b`)
)

// RedactLogLine masks secret values, credentials in URLs, auth headers, and
// common API token prefixes in a single line of process/script output.
func RedactLogLine(line string) string {
	if line == "" {
		return ""
	}
	if strings.Contains(line, "://") && strings.Contains(line, "@") {
		if urlUserPassPattern.MatchString(line) {
			line = urlUserPassPattern.ReplaceAllString(line, `${1}${2}:[redacted]@`)
		}
		if urlTokenPattern.MatchString(line) {
			line = urlTokenPattern.ReplaceAllString(line, `${1}[redacted]@`)
		}
	}
	if authHeaderPattern.MatchString(line) {
		line = authHeaderPattern.ReplaceAllString(line, `${1} [redacted]`)
	}
	if logKVSecretPattern.MatchString(line) {
		line = logKVSecretPattern.ReplaceAllString(line, `${1}${2}[redacted]`)
	}
	if logTokenPrefixPat.MatchString(line) {
		line = logTokenPrefixPat.ReplaceAllString(line, `[redacted]`)
	}
	return line
}

// nonHTTPPorts are common database, broker, mail, SSH, debugger/inspector, and
// internal HMR/LiveReload ports that should not open in a browser.
var nonHTTPPorts = map[string]bool{
	"22": true, "25": true, "53": true, "110": true, "143": true,
	"465": true, "587": true, "993": true, "995": true,
	"1433": true, "1521": true, "2181": true, "2345": true, "2375": true, "2376": true,
	"3306": true, "33060": true, "4206": true, "4222": true, "5432": true, "5433": true,
	"5672": true, "6379": true, "6380": true, "6432": true, "9003": true, "9042": true,
	"9092": true, "9229": true, "9230": true, "11211": true,
	"24678": true, "27017": true, "27018": true, "28017": true, "35729": true, "40000": true, "42069": true,
}

// IsNonHTTPPort reports whether port is a well-known non-browser port
// (database, broker, mail, SSH, debugger inspector, or HMR WebSocket).
func IsNonHTTPPort(port string) bool {
	return nonHTTPPorts[port]
}

// IsEphemeralPort reports whether port falls in the IANA dynamic/ephemeral
// range (49152-65535), typically allocated by the OS for internal IPC/HMR sockets.
func IsEphemeralPort(port string) bool {
	if len(port) < 5 || len(port) > 5 {
		return false
	}
	n := 0
	for i := range len(port) {
		if port[i] < '0' || port[i] > '9' {
			return false
		}
		n = n*10 + int(port[i]-'0')
	}
	return n >= 49152 && n <= 65535
}

// IsCompanionBundlerKind reports whether kind is a frontend asset/HMR bundler
// (such as Vite or Webpack) that often runs alongside a primary backend app
// server (Laravel, Go, Rust, Rails, etc.) in the same project or script.
func IsCompanionBundlerKind(kind string) bool {
	switch kind {
	case "Vite", "Webpack", "Parcel", "Turbopack", "Rsbuild":
		return true
	default:
		return false
	}
}

func portMentionedInArgs(args []string, port string) bool {
	if port == "" || len(args) == 0 {
		return false
	}
	for _, arg := range args {
		if arg == port || strings.HasSuffix(arg, ":"+port) || strings.HasSuffix(arg, "="+port) {
			return true
		}
	}
	return false
}

func isHTTPOpenable(l DatabaseListener) bool {
	if l.Port == "" || nonHTTPPorts[l.Port] {
		return false
	}
	if IsEphemeralPort(l.Port) && !portMentionedInArgs(l.Args, l.Port) {
		return false
	}
	return true
}

var dbProcessNames = map[string]string{
	"postgres":          "PostgreSQL",
	"cockroach":         "PostgreSQL",
	"mysqld":            "MySQL",
	"mariadbd":          "MariaDB",
	"redis-server":      "Redis",
	"valkey-server":     "Redis",
	"dragonfly":         "Redis",
	"mongod":            "MongoDB",
	"sqlservr":          "SQL Server",
	"clickhouse-server": "ClickHouse",
	"clickhouse":        "ClickHouse",
	"elasticsearch":     "Elasticsearch",
	"opensearch":        "OpenSearch",
	"memcached":         "Memcached",
}

// DatabaseListenerKind returns the database kind for a listening process, or ""
// when l is not a known local database process.
func DatabaseListenerKind(l DatabaseListener) string {
	proc := strings.ToLower(strings.TrimSuffix(l.Process, ".exe"))
	if kind, ok := dbProcessNames[proc]; ok {
		return kind
	}
	if l.Path != "" {
		base := strings.ToLower(strings.TrimSuffix(filepath.Base(l.Path), ".exe"))
		if kind, ok := dbProcessNames[base]; ok {
			return kind
		}
	}
	return ""
}

// ReconcileDatabaseListeners correlates active local TCP listeners with
// discovered local database servers so that servers listening on a port report
// Status "running" and their active Ports even when a service manager probe
// (such as brew services) timed out or the database was started manually.
func ReconcileDatabaseListeners(d *DatabaseState) {
	reconcileDatabaseListeners(d, false)
}

// ReconcileLiveDatabaseListeners updates local database server status from a
// fresh listener snapshot. When listenersComplete is true (the listener probe
// succeeded without warnings), any non-Docker server that previously reported
// TCP ports and no longer matches any active listener is transitioned to
// "stopped" with its Ports cleared. Servers without observed TCP ports (for
// example Unix-socket-only or root-owned services hidden from user-level lsof)
// are left untouched.
func ReconcileLiveDatabaseListeners(d *DatabaseState, listenersComplete bool) {
	reconcileDatabaseListeners(d, listenersComplete)
}

func reconcileDatabaseListeners(d *DatabaseState, demoteStopped bool) {
	if d == nil || len(d.Servers) == 0 {
		return
	}
	if len(d.Listeners) == 0 && !demoteStopped {
		return
	}
	kindCounts := map[string]int{}
	for _, s := range d.Servers {
		if s.Source == "docker" {
			continue
		}
		kindCounts[s.Kind]++
	}
	matchedByPath := make([]bool, len(d.Listeners))
	matchedServer := make([]bool, len(d.Servers))
	matchedPorts := make([][]string, len(d.Servers))
	addPort := func(idx int, port string) {
		matchedServer[idx] = true
		if !slices.Contains(matchedPorts[idx], port) {
			matchedPorts[idx] = append(matchedPorts[idx], port)
		}
	}
	for i := range d.Servers {
		s := &d.Servers[i]
		if s.Source == "docker" || s.Path == "" {
			continue
		}
		clean := filepath.Clean(s.Path)
		for li, l := range d.Listeners {
			if l.Port == "" || l.Path == "" {
				continue
			}
			if filepath.Clean(l.Path) == clean {
				matchedByPath[li] = true
				addPort(i, l.Port)
			}
		}
	}
	for i := range d.Servers {
		s := &d.Servers[i]
		if s.Source == "docker" {
			continue
		}
		if kindCounts[s.Kind] != 1 {
			continue
		}
		for li, l := range d.Listeners {
			if matchedByPath[li] || l.Port == "" {
				continue
			}
			kind := DatabaseListenerKind(l)
			if kind == "" {
				continue
			}
			same := kind == s.Kind ||
				(s.Kind == "MySQL" && kind == "MariaDB" && kindCounts["MariaDB"] == 0) ||
				(s.Kind == "MariaDB" && kind == "MySQL" && kindCounts["MySQL"] == 0)
			if same {
				addPort(i, l.Port)
			}
		}
	}
	for i := range d.Servers {
		s := &d.Servers[i]
		if s.Source == "docker" {
			continue
		}
		if matchedServer[i] {
			s.Status = "running"
			if demoteStopped {
				s.Ports = matchedPorts[i]
			} else {
				ports := slices.Clone(s.Ports)
				for _, p := range matchedPorts[i] {
					if !slices.Contains(ports, p) {
						ports = append(ports, p)
					}
				}
				s.Ports = ports
			}
			continue
		}
		if demoteStopped && s.Status == "running" && len(s.Ports) > 0 {
			s.Status = "stopped"
			s.Ports = nil
		}
	}
}

// ClassifyDevServer inspects a listener's process name, executable path, and
// redacted arguments to identify dev servers, databases, IDE helpers, and
// whether the port is suitable to open in a browser.
func ClassifyDevServer(l DatabaseListener) DevServerInfo {
	proc := strings.ToLower(strings.TrimSuffix(l.Process, ".exe"))
	parent := strings.ToLower(strings.TrimSuffix(l.ParentProcess, ".exe"))
	pathLower := strings.ToLower(strings.ReplaceAll(l.Path, `\`, "/"))
	joined := strings.ToLower(strings.ReplaceAll(strings.Join(l.Args, " "), `\`, "/"))
	openable := isHTTPOpenable(l)

	// Database servers.
	if kind := DatabaseListenerKind(l); kind != "" {
		return DevServerInfo{Kind: kind, Role: RoleDatabase, HTTPOpenable: false}
	}

	// kubectl port-forward.
	if proc == "kubectl" && strings.Contains(joined, "port-forward") {
		return DevServerInfo{Kind: "kubectl", Role: RoleKubeForward, HTTPOpenable: openable}
	}

	// macOS AirPlay / system daemons.
	if proc == "controlcenter" && (l.Port == "5000" || l.Port == "7000") {
		return DevServerInfo{Kind: "AirPlay", Role: RoleSystem, HTTPOpenable: false}
	}
	if strings.HasPrefix(pathLower, "/system/") || strings.HasPrefix(pathLower, "/usr/libexec/") ||
		strings.HasPrefix(pathLower, "/usr/sbin/") || strings.HasPrefix(pathLower, "/sbin/") ||
		proc == "rapportd" || proc == "sharingd" || proc == "mdnsresponder" || proc == "cupsd" {
		return DevServerInfo{Role: RoleSystem, HTTPOpenable: false}
	}

	// IDE / editor / LSP background helpers (not user dev servers).
	if isIDEHelper(proc, pathLower, joined) {
		return DevServerInfo{Role: RoleIDE, HTTPOpenable: false}
	}

	// Specific web/dev frameworks from command line args.
	if kind := matchDevFramework(proc, pathLower, joined); kind != "" {
		return DevServerInfo{Kind: kind, Role: RoleDevServer, HTTPOpenable: openable}
	}

	// Generic runtimes running inside a user directory (likely a dev server).
	// Fall back to the executable basename when a runtime or native addon
	// renames the Linux thread comm (for example "node-MainThread").
	if kind := matchDevRuntime(proc); kind != "" {
		return DevServerInfo{Kind: kind, Role: RoleDevServer, HTTPOpenable: openable}
	}
	if pathLower != "" {
		pathBase := strings.TrimSuffix(filepath.Base(pathLower), ".exe")
		if pathBase != proc {
			if kind := matchDevRuntime(pathBase); kind != "" {
				return DevServerInfo{Kind: kind, Role: RoleDevServer, HTTPOpenable: openable}
			}
		}
	}

	// Compiled Rust dev binaries (cargo run / cargo-watch / trunk / dioxus / leptos).
	if isRustDevBinary(pathLower, parent) {
		return DevServerInfo{Kind: "Rust", Role: RoleDevServer, HTTPOpenable: openable}
	}

	// Compiled Go dev binaries (`go run` temp cache, air, templ, wails, etc.).
	if isGoDevBinary(pathLower, parent) {
		return DevServerInfo{Kind: "Go", Role: RoleDevServer, HTTPOpenable: openable}
	}

	return DevServerInfo{
		Role:         RoleOther,
		HTTPOpenable: openable,
	}
}

func isRustDevBinary(pathLower, parent string) bool {
	if (strings.Contains(pathLower, "/target/debug/") && !strings.Contains(pathLower, "/target/debug/deps/")) ||
		(strings.Contains(pathLower, "/target/release/") && !strings.Contains(pathLower, "/target/release/deps/")) ||
		(strings.HasPrefix(pathLower, "target/debug/") && !strings.HasPrefix(pathLower, "target/debug/deps/")) ||
		(strings.HasPrefix(pathLower, "target/release/") && !strings.HasPrefix(pathLower, "target/release/deps/")) {
		return true
	}
	switch parent {
	case "cargo", "cargo-watch", "cargo-leptos", "bacon", "trunk", "dx":
		return true
	}
	return false
}

func isGoDevBinary(pathLower, parent string) bool {
	if strings.Contains(pathLower, "/go-build") || strings.Contains(pathLower, "/tmp/air") ||
		strings.Contains(pathLower, "/storage/framework/air/") || strings.HasPrefix(pathLower, "storage/framework/air/") {
		return true
	}
	switch parent {
	case "go", "air", "templ", "wails", "compiledaemon", "reflex":
		return true
	}
	return false
}

// IsDevRunnerProcess reports whether an ancestor process is a dev task runner,
// watcher, or non-interactive script wrapper that should be stopped along with
// a child dev server so IDEs and terminals observe the run exiting cleanly.
// Interactive shells, terminals, IDEs, system daemons, and unknown programs
// always return false.
func IsDevRunnerProcess(name, path string, args []string) bool {
	pathLower := strings.ToLower(strings.ReplaceAll(path, `\`, "/"))
	joined := strings.ToLower(strings.ReplaceAll(strings.Join(args, " "), `\`, "/"))
	proc := strings.ToLower(strings.TrimSuffix(name, ".exe"))
	if proc == "" && path != "" {
		proc = strings.ToLower(strings.TrimSuffix(filepath.Base(pathLower), ".exe"))
	}
	if proc == "" && len(args) > 0 {
		proc = strings.ToLower(strings.TrimSuffix(filepath.Base(filepath.ToSlash(args[0])), ".exe"))
	}
	if proc == "" || strings.HasPrefix(proc, "-") {
		return false
	}

	// Never touch app bundles, system services, or IDE helpers (even when they run bundled node/sh).
	if strings.Contains(pathLower, ".app/contents/") || strings.Contains(joined, ".app/contents/") || isIDEHelper(proc, pathLower, joined) {
		return false
	}
	for _, sysPrefix := range []string{"/system/", "/usr/libexec/", "/usr/sbin/", "/sbin/", "/lib/systemd/", "/usr/lib/systemd/"} {
		if strings.HasPrefix(pathLower, sysPrefix) {
			return false
		}
	}

	// Non-interactive shell command wrappers (`sh -c ...`, `cmd /c ...`).
	switch proc {
	case "sh", "bash", "dash", "zsh", "fish":
		return shellHasCommandFlag(args, "-c")
	case "cmd":
		return shellHasCommandFlag(args, "/c")
	case "powershell", "pwsh":
		return shellHasCommandFlag(args, "-command") || shellHasCommandFlag(args, "-c")
	}

	// Known dev task runners, package managers, watchers, and framework CLIs.
	switch proc {
	case "pnpm", "npm", "npx", "yarn", "yarnpkg", "bun", "bunx", "deno",
		"turbo", "nx", "lerna", "rush", "concurrently", "npm-run-all", "run-p", "run-s",
		"foreman", "overmind", "honcho", "mprocs",
		"just", "make", "gmake", "task", "mise", "rtx", "asdf", "volta", "corepack", "fnm",
		"composer", "laravel", "bundle", "bundler", "poetry", "uv", "pdm", "pipenv", "hatch", "rye",
		"dotnet", "mvn", "gradle", "gradlew", "sbt", "mix",
		"nodemon", "tsx", "ts-node", "ts-node-dev", "jiti",
		"air", "templ", "compiledaemon", "reflex", "watchexec", "entr",
		"cargo", "cargo-watch", "cargo-leptos", "bacon", "trunk", "dx", "tauri", "wails",
		"vite", "vp", "rsbuild", "rspress", "next", "nuxt", "astro", "svelte-kit", "remix",
		"storybook", "webpack", "esbuild", "parcel", "ng", "expo",
		"uvicorn", "gunicorn", "flask", "django", "rails", "puma", "symfony", "frankenphp", "go":
		return true
	}

	// Script runtimes only count as runners when executing a script/command (not an interactive REPL).
	switch proc {
	case "node", "nodejs", "php", "python", "python3", "ruby":
		return len(args) > 1
	}
	if strings.HasPrefix(proc, "python3.") {
		return len(args) > 1
	}
	return false
}

func shellHasCommandFlag(args []string, flag string) bool {
	if len(args) < 3 {
		return false
	}
	for i := 1; i < len(args)-1; i++ {
		if strings.EqualFold(args[i], flag) {
			return true
		}
		// Combined short POSIX flags like `-lc` or `-ec`.
		if flag == "-c" && strings.HasPrefix(args[i], "-") && !strings.HasPrefix(args[i], "--") && strings.ContainsRune(args[i], 'c') {
			return true
		}
	}
	return false
}

func isIDEHelper(proc, pathLower, joined string) bool {
	if strings.Contains(pathLower, ".app/contents/") {
		for _, ide := range []string{
			"visual studio code", "cursor.app", "windsurf.app", "zed.app",
			"jetbrains", "goland", "phpstorm", "webstorm", "intellij", "pycharm", "clion", "rider",
			"antigravity", "raycast", "spotify", "slack", "discord", "chrome", "firefox", "safari",
			"figma", "linear", "1password", "dropbox", "docker desktop", "orbstack",
		} {
			if strings.Contains(pathLower, ide) {
				return true
			}
		}
	}
	for _, dir := range []string{
		"/application support/raycast", "/application support/com.raycast",
		"/application support/code", "/application support/cursor", "/application support/windsurf",
		"/application support/jetbrains", "/application support/claude", "/application support/antigravity",
		"/raycast/",
	} {
		if strings.Contains(pathLower, dir) {
			return true
		}
	}
	for _, marker := range []string{
		"language-server", "language_server", "lsp-server", "gopls", "rust-analyzer",
		"typescript-language-server", "tsserver", "pyright", "pylsp", "clangd", "eslint_d",
		"code helper", "electron helper", "jetbrains", "extensionhost", "mcp-server",
		"raycast",
	} {
		if strings.Contains(proc, marker) || strings.Contains(joined, marker) {
			return true
		}
	}
	return false
}

func matchDevFramework(proc, pathLower, joined string) string {
	type rule struct {
		kind    string
		needles []string
	}
	rules := []rule{
		{"Next.js", []string{"next-server", "/.bin/next", " next dev", " next start", "next/dist/bin/next"}},
		{"Nuxt", []string{"/.bin/nuxt", "/.bin/nuxi", "nuxt/bin/", "nuxi/bin/", " nuxt dev", " nuxi dev", "nuxt/dist"}},
		{"Astro", []string{"/.bin/astro", "astro/bin/", " astro dev", " astro preview"}},
		{"SvelteKit", []string{"svelte-kit", "@sveltejs/kit"}},
		{"Remix", []string{"/.bin/remix", " remix vite:dev", " remix dev"}},
		{"AdonisJS", []string{" ace serve", "/ace serve", "@adonisjs/", "@poppinss/", "adonisjs", "/.bin/adonis", "hot-hook"}},
		{"Storybook", []string{"storybook", "start-storybook"}},
		{"Rsbuild", []string{"/.bin/rsbuild", "rsbuild/bin/", "@rsbuild/core", "/bin/rsbuild.js", "/bin/rsbuild", " rsbuild "}},
		{"Rspress", []string{"/.bin/rspress", "rspress/bin/", "@rspress/core", "/bin/rspress.js", " rspress "}},
		{"VitePress", []string{"/.bin/vitepress", "vitepress/bin/", " vitepress "}},
		{"Docusaurus", []string{"/.bin/docusaurus", "@docusaurus/core"}},
		{"Vite", []string{"/.bin/vite", "vite/bin/vite", " vite ", "vite-plus/bin/vp", "/.bin/vp", " vp dev", " vp "}},
		{"Webpack", []string{"webpack-dev-server", "webpack serve", "/.bin/webpack"}},
		{"Turbopack", []string{"turbopack"}},
		{"Parcel", []string{"/.bin/parcel", " parcel "}},
		{"Angular", []string{"/.bin/ng", "@angular/cli", " ng serve"}},
		{"Expo", []string{"/.bin/expo", "/expo/bin/cli", " expo start", "@expo/cli"}},
		{"Uvicorn", []string{"uvicorn"}},
		{"Gunicorn", []string{"gunicorn"}},
		{"Django", []string{"manage.py runserver", "django"}},
		{"Flask", []string{"flask run", "/flask"}},
		{"Rails", []string{"rails server", "rails s ", "puma", "bin/rails"}},
		{"Spring", []string{"spring-boot", "org.springframework"}},
		{"Air", []string{"/bin/air", " air "}},
		{"Hugo", []string{"hugo server"}},
		{"Jekyll", []string{"jekyll serve"}},
		{"Laravel", []string{"artisan serve", "artisan dev", "vendor/laravel/framework", "artisan octane", "artisan reverb", "@laravel/multiplex"}},
		{"Symfony", []string{"symfony server"}},
		{"Phoenix", []string{"phx.server"}},
	}
	haystack := " " + joined + " "
	for _, r := range rules {
		if proc == strings.ToLower(r.kind) {
			return r.kind
		}
		for _, n := range r.needles {
			if strings.Contains(haystack, n) || strings.Contains(pathLower, n) {
				return r.kind
			}
		}
	}
	return ""
}

func matchDevRuntime(proc string) string {
	switch proc {
	case "node", "nodejs":
		return "Node"
	case "bun":
		return "Bun"
	case "deno":
		return "Deno"
	case "python", "python3":
		return "Python"
	case "ruby":
		return "Ruby"
	case "php", "frankenphp":
		return "PHP"
	case "go", "templ", "wails":
		return "Go"
	case "cargo", "trunk", "dx", "cargo-leptos":
		return "Rust"
	case "dotnet":
		return ".NET"
	case "beam.smp", "elixir":
		return "Elixir"
	case "java":
		return "Java"
	}
	if strings.HasPrefix(proc, "python3.") {
		return "Python"
	}
	return ""
}
