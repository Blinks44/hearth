package ui

import (
	"cmp"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/projects"
)

// cliIconKey maps a CLI command or mise tool name to a bundled brand logo key
// ("brand/<slug>") or falls back to the typed terminal icon.
func cliIconKey(cmd string) string {
	key := strings.ToLower(strings.TrimSpace(cmd))
	if key == "" {
		return "lucide/terminal"
	}
	if i := strings.IndexByte(key, '@'); i > 0 {
		key = key[:i]
	}
	switch key {
	case "aws", "awscli", "aws-cli":
		return "brand/aws"
	case "gcloud", "google-cloud-sdk":
		return "brand/googlecloud"
	case "az", "azure-cli", "azurecli":
		return "brand/azure"
	case "terraform":
		return "brand/terraform"
	case "tofu", "opentofu":
		return "brand/opentofu"
	case "vercel":
		return "brand/vercel"
	case "fly", "flyctl":
		return "brand/flydotio"
	case "wrangler", "cloudflared", "cloudflare":
		return "brand/cloudflare"
	case "pulumi":
		return "brand/pulumi"
	case "vault":
		return "brand/vault"
	case "ansible", "ansible-playbook":
		return "brand/ansible"
	case "gh", "github-cli":
		return "brand/github"
	case "glab", "gitlab", "gitlab-runner":
		return "brand/gitlab"
	case "ollama":
		return "brand/ollama"
	case "starship":
		return "brand/starship"
	case "cmake":
		return "brand/cmake"
	case "ffmpeg", "ffprobe":
		return "brand/ffmpeg"
	case "curl":
		return "brand/curl"
	case "tmux":
		return "brand/tmux"
	case "zsh", "oh-my-zsh":
		return "brand/zsh"
	case "bash":
		return "brand/bash"
	case "nu", "nushell":
		return "brand/nushell"
	case "heroku":
		return "brand/heroku"
	case "netlify", "netlify-cli":
		return "brand/netlify"
	case "railway":
		return "brand/railway"
	case "doctl", "digitalocean":
		return "brand/digitalocean"
	case "ngrok":
		return "brand/ngrok"
	case "tailscale":
		return "brand/tailscale"
	case "wireguard", "wireguard-tools":
		return "brand/wireguard"
	case "nvm":
		return "brand/nvm"
	case "bat":
		return "brand/bat"
	case "just":
		return "brand/just"
	case "kubectl", "kubernetes-cli", "kind", "kubectx", "kubens", "k9s":
		return "brand/kubernetes"
	case "helm":
		return "brand/helm"
	case "k3s", "k3d":
		return "brand/k3s"
	case "git":
		return "brand/git"
	case "docker", "docker-compose", "docker-buildx", "docker-desktop":
		return "brand/docker"
	case "podman", "podman-desktop":
		return "brand/podman"
	case "colima":
		return "brand/colima"
	case "rancher", "rancher-desktop":
		return "brand/rancher"
	case "mise":
		return "brand/mise"
	case "uv":
		return "brand/uv"
	case "pipx":
		return "brand/pipx"
	case "composer":
		return "brand/composer"
	case "gradle":
		return "brand/gradle"
	case "maven", "mvn":
		return "brand/apachemaven"
	case "node", "nodejs", "corepack":
		return "brand/nodedotjs"
	case "npm":
		return "brand/npm"
	case "pnpm":
		return "brand/pnpm"
	case "yarn":
		return "brand/yarn"
	case "bun":
		return "brand/bun"
	case "deno":
		return "brand/deno"
	case "go", "golang":
		return "brand/go"
	case "python", "python3":
		return "brand/python"
	case "php":
		return "brand/php"
	case "rust", "rustup", "cargo":
		return "brand/rust"
	case "ruby":
		return "brand/ruby"
	case "java", "openjdk":
		return "brand/openjdk"
	case "dotnet":
		return "brand/dotnet"
	case "zig":
		return "brand/zig"
	case "elixir":
		return "brand/elixir"
	case "cursor":
		return "brand/cursor"
	case "code", "vscode", "visual-studio-code", "code-insiders":
		return "brand/visualstudiocode"
	case "zed":
		return "brand/zed"
	case "nvim", "neovim":
		return "brand/neovim"
	case "subl", "sublime", "sublime-text":
		return "brand/sublimetext"
	case "windsurf":
		return "brand/windsurf"
	case "vim":
		return "brand/vim"
	case "emacs":
		return "brand/emacs"
	case "hx", "helix":
		return "brand/helix"
	case "xcode", "xcodes":
		return "brand/xcode"
	case "intellij-idea", "intellij-idea-ce", "idea":
		return "brand/intellijidea"
	case "phpstorm":
		return "brand/phpstorm"
	case "webstorm":
		return "brand/webstorm"
	case "goland":
		return "brand/goland"
	case "pycharm", "pycharm-ce":
		return "brand/pycharm"
	case "rider":
		return "brand/rider"
	case "clion":
		return "brand/clion"
	case "datagrip":
		return "brand/datagrip"
	case "rubymine":
		return "brand/rubymine"
	case "android-studio":
		return "brand/androidstudio"
	case "dataspell":
		return "brand/dataspell"
	case "fleet", "jetbrains-fleet":
		return "brand/jetbrainsfleet"
	case "1password", "1password-cli", "op":
		return "brand/1password"
	case "obsidian":
		return "brand/obsidian"
	case "raycast":
		return "brand/raycast"
	case "warp":
		return "brand/warp"
	case "iterm2":
		return "brand/iterm2"
	case "ghostty":
		return "brand/ghostty"
	case "wezterm":
		return "brand/wezterm"
	case "postman":
		return "brand/postman"
	case "insomnia":
		return "brand/insomnia"
	case "bruno":
		return "brand/bruno"
	case "dbeaver", "dbeaver-community":
		return "brand/dbeaver"
	case "figma":
		return "brand/figma"
	case "sketch":
		return "brand/sketch"
	case "linear", "linear-linear":
		return "brand/linear"
	case "notion":
		return "brand/notion"
	case "firefox", "firefox-developer-edition":
		return "brand/firefox"
	case "google-chrome", "chrome", "chromium":
		return "brand/googlechrome"
	case "brave", "brave-browser":
		return "brand/brave"
	case "arc":
		return "brand/arc"
	case "microsoft-edge", "edge":
		return "brand/microsoftedge"
	case "slack":
		return "brand/slack"
	case "telegram", "telegram-desktop":
		return "brand/telegram"
	case "discord":
		return "brand/discord"
	case "zoom":
		return "brand/zoom"
	case "spotify":
		return "brand/spotify"
	case "bitwarden", "bitwarden-cli":
		return "brand/bitwarden"
	case "claude", "claude-code":
		return "brand/claude"
	case "codex":
		return "brand/openai"
	case "gemini", "gemini-cli":
		return "brand/googlegemini"
	case "opencode":
		return "brand/opencode"
	case "brew", "homebrew":
		return "brand/homebrew"
	}
	if slug := matchDockerBrand(key); slug != "" {
		return "brand/" + slug
	}
	return "lucide/terminal"
}

// updateRowIconKey picks a brand logo or typed Lucide tile for an update row:
// known runtimes/agents/CLIs/packages get their brand logo, desktop casks get
// an app tile, and other formulas/packages get a package tile.
func updateRowIconKey(r updateRow) string {
	if r.version != nil {
		if r.version.Agent {
			return agentIcon(r.version.Tool)
		}
		if icon := toolIcon(r.version.Tool); strings.HasPrefix(icon, "brand/") {
			return icon
		}
		if icon := cliIconKey(r.version.Tool); strings.HasPrefix(icon, "brand/") {
			return icon
		}
		return "lucide/package"
	}
	for _, raw := range []string{r.pkg.Name, r.pkg.Reference} {
		if icon := packageNameBrandIcon(raw); icon != "" {
			return icon
		}
	}
	if r.pkg.Kind == "cask" {
		return "lucide/layout-dashboard"
	}
	return "lucide/package"
}

// packageNameBrandIcon resolves a system package name or winget/cask ID
// (e.g. "code", "postgresql@16", "Microsoft.VisualStudioCode", "Git.Git") to a
// bundled "brand/<slug>" key, or "" when no brand matches.
func packageNameBrandIcon(raw string) string {
	name := strings.ToLower(strings.TrimSpace(raw))
	if name == "" {
		return ""
	}
	if icon := cliIconKey(name); strings.HasPrefix(icon, "brand/") {
		return icon
	}
	if base, _, ok := strings.Cut(name, "@"); ok && base != "" {
		if icon := cliIconKey(base); strings.HasPrefix(icon, "brand/") {
			return icon
		}
	}
	// Match dotted/spaced package IDs and display names (WinGet, APT, Snap).
	norm := strings.NewReplacer(".", " ", "-", " ", "_", " ").Replace(name)
	switch {
	case strings.Contains(norm, "visual studio code") || strings.Contains(norm, "visualstudiocode"):
		return "brand/visualstudiocode"
	case strings.Contains(norm, "intellij"):
		return "brand/intellijidea"
	case strings.Contains(norm, "phpstorm"):
		return "brand/phpstorm"
	case strings.Contains(norm, "webstorm"):
		return "brand/webstorm"
	case strings.Contains(norm, "goland"):
		return "brand/goland"
	case strings.Contains(norm, "pycharm"):
		return "brand/pycharm"
	case strings.Contains(norm, "datagrip"):
		return "brand/datagrip"
	case strings.Contains(norm, "rubymine"):
		return "brand/rubymine"
	case strings.Contains(norm, "android studio") || strings.Contains(norm, "androidstudio"):
		return "brand/androidstudio"
	case strings.Contains(norm, "sublime text") || strings.Contains(norm, "sublimetext"):
		return "brand/sublimetext"
	case strings.Contains(norm, "google chrome") || strings.Contains(norm, "googlechrome"):
		return "brand/googlechrome"
	case strings.Contains(norm, "microsoft edge") || strings.Contains(norm, "microsoftedge"):
		return "brand/microsoftedge"
	case strings.Contains(norm, "temurin") || strings.Contains(norm, "adoptium"):
		return "brand/openjdk"
	}
	// Check individual dot-separated segments (e.g. "Git.Git", "Docker.DockerDesktop", "Mozilla.Firefox").
	if strings.Contains(name, ".") {
		parts := strings.Split(name, ".")
		for _, part := range slices.Backward(parts) {
			if icon := cliIconKey(part); strings.HasPrefix(icon, "brand/") {
				return icon
			}
		}
	}
	if slug := packageBrand(name); slug != "" {
		return "brand/" + slug
	}
	return ""
}

// databaseKindIconKey resolves a database kind or compose service name to its
// brand logo, falling back to the generic database icon.
func databaseKindIconKey(kind, service string) string {
	for _, candidate := range []string{kind, service} {
		if slug := matchDockerBrand(strings.ToLower(strings.TrimSpace(candidate))); slug != "" {
			return "brand/" + slug
		}
	}
	return "lucide/database"
}

// scriptSourceIconKey resolves a project script's source file or command into
// a recognizable brand or tool tile.
func scriptSourceIconKey(p projects.Project, sc projects.Script) string {
	src := strings.ToLower(strings.TrimSpace(sc.Source))
	switch {
	case src == "package.json" || strings.HasSuffix(src, "/package.json"):
		if len(sc.Argv) > 0 {
			switch strings.ToLower(filepath.Base(sc.Argv[0])) {
			case "pnpm":
				return "brand/pnpm"
			case "yarn":
				return "brand/yarn"
			case "bun":
				return "brand/bun"
			case "npm":
				return "brand/npm"
			}
		}
		return jsProjectIconKey(p)
	case src == "composer.json" || strings.HasSuffix(src, "/composer.json"):
		return "brand/composer"
	case src == "laravel":
		return "brand/laravel"
	case src == "justfile" || strings.HasSuffix(src, "/justfile"):
		return "brand/just"
	case strings.Contains(src, "mise.toml"):
		return "brand/mise"
	case src == "cargo.toml" || strings.HasSuffix(src, "/cargo.toml"):
		return "brand/rust"
	case src == "go.mod" || strings.HasSuffix(src, "/go.mod"):
		return "brand/go"
	case src == "pyproject.toml" || strings.HasSuffix(src, "/pyproject.toml"):
		return "brand/python"
	default:
		return "lucide/terminal"
	}
}

// jsProjectIconKey picks the primary JS package manager logo for a project
// from its requirements (pnpm, yarn, bun, npm), defaulting to npm.
func jsProjectIconKey(p projects.Project) string {
	for _, want := range []string{"pnpm", "yarn", "bun", "npm"} {
		for _, r := range p.Requirements {
			if r.Tool == want && r.Key == "packageManager" {
				return "brand/" + want
			}
		}
	}
	for _, want := range []string{"pnpm", "yarn", "bun", "npm"} {
		for _, r := range p.Requirements {
			if r.Tool == want {
				return "brand/" + want
			}
		}
	}
	for _, f := range p.Files {
		switch strings.ToLower(filepath.Base(f)) {
		case "pnpm-lock.yaml":
			return "brand/pnpm"
		case "yarn.lock":
			return "brand/yarn"
		case "bun.lockb", "bun.lock":
			return "brand/bun"
		}
	}
	return "brand/npm"
}

// editorBrandIcon maps an inventory.Editor ID to its bundled full-color brand
// logo key, or "" when no dedicated brand logo is bundled.
func editorBrandIcon(id string) string {
	switch id {
	case "vscode":
		return "brand/visualstudiocode"
	case "cursor":
		return "brand/cursor"
	case "windsurf":
		return "brand/windsurf"
	case "zed":
		return "brand/zed"
	case "nvim":
		return "brand/neovim"
	case "sublime", "subl":
		return "brand/sublimetext"
	case "IU", "IC":
		return "brand/intellijidea"
	case "PS":
		return "brand/phpstorm"
	case "WS":
		return "brand/webstorm"
	case "GO":
		return "brand/goland"
	case "PY", "PC":
		return "brand/pycharm"
	case "RD":
		return "brand/rider"
	case "CL":
		return "brand/clion"
	case "DG":
		return "brand/datagrip"
	case "RM":
		return "brand/rubymine"
	case "AI":
		return "brand/androidstudio"
	case "DS":
		return "brand/dataspell"
	case "FL":
		return "brand/jetbrainsfleet"
	default:
		return ""
	}
}

var (
	projectRowTopBorder = s.Of(s.BorderWidth(1, 0, 0, 0), s.BorderColor(pal.Line))
	projectRowBaseStyle = s.Of(s.Gap(10), s.MinHeight(50), s.Padding(9, 14), s.Align(s.Center))
	projectRowHoverAttr = s.Of(s.Hover(s.Background(pal.RowHover)), colorFade)
	projectRowChevron   = s.Of(
		s.Width(14), s.Height(14), s.NoShrink(true),
		s.TextColor(pal.TextFaint),
		s.GroupHover(s.TextColor(s.Palette.Text)),
		colorFade,
	)
)

// editorIconTile renders a compact editor badge tile for Editors group headers:
// bundled color brand logos where available, a crisp 2-letter JetBrains
// product-code tile for unmapped JetBrains IDEs, and code-xml for others.
func editorIconTile(ed inventory.Editor, size float32) {
	if key := editorBrandIcon(ed.ID); key != "" {
		entityTile(key, size)
		return
	}
	if len(ed.ID) == 2 && ed.ID == strings.ToUpper(ed.ID) && ed.ID[0] >= 'A' && ed.ID[0] <= 'Z' && ed.ID[1] >= 'A' && ed.ID[1] <= 'Z' {
		ui.Box().Style(
			s.Width(size), s.Height(size), s.NoShrink(true), s.Radius(size/4),
			s.Align(s.Center), s.Justify(s.Center),
			s.Background(pal.Subtle), s.BorderWidth(1), s.BorderColor(pal.Line),
		).Children(func() {
			ui.Text(ed.ID).Style(s.Font(FontMono), s.FontSize(size*0.44), s.FontWeight(700), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
		})
		return
	}
	entityTile("lucide/code-xml", size)
}

// dockerTechTileForService extends dockerTechTile with a fallback match on the
// Compose service name for locally built images (e.g. "planeta-dev-php").
func dockerTechTileForService(image, service string, size float32, statusDot *s.Color) {
	iconSize := size * 0.62
	radius := size * 0.25
	slug := dockerImageBrand(image)
	if slug == "" && service != "" {
		slug = matchDockerBrand(strings.ToLower(strings.TrimSpace(service)))
	}
	ui.Box().Style(
		s.Width(size), s.Height(size), s.NoShrink(true), s.Radius(radius),
		s.Align(s.Center), s.Justify(s.Center),
		s.Background(pal.Subtle), s.BorderWidth(1), s.BorderColor(pal.Line),
	).Children(func() {
		if slug != "" {
			iconOrLogo("brand/"+slug, iconSize, pal.TextFaint)
		} else {
			ui.Icon(Icon("container")).Style(s.Width(iconSize), s.Height(iconSize), s.TextColor(pal.TextFaint))
		}
		if statusDot != nil && statusDot.IsSet() {
			ui.Box().Style(
				s.Position(s.Absolute), s.Right(-2), s.Bottom(-2),
				s.Width(8), s.Height(8), s.Radius(4),
				s.Background(*statusDot), s.BorderWidth(1.5), s.BorderColor(s.Palette.Background),
			)
		}
	})
}

// shortDockerImage strips long registry hosts and "library/" prefixes from an
// image reference for compact display while keeping repository and tag intact.
func shortDockerImage(image string) string {
	ref := strings.TrimSpace(image)
	if ref == "" || strings.HasPrefix(ref, "sha256:") {
		return ref
	}
	if i := strings.IndexByte(ref, '@'); i >= 0 {
		ref = ref[:i]
	}
	parts := strings.Split(ref, "/")
	if len(parts) > 1 && (strings.ContainsAny(parts[0], ".:") || parts[0] == "localhost") {
		parts = parts[1:]
	}
	if len(parts) == 2 && parts[0] == "library" {
		return parts[1]
	}
	if len(parts) > 2 {
		return parts[len(parts)-1]
	}
	return strings.Join(parts, "/")
}

// dockerExitCode extracts the integer exit code from Docker's StatusText
// (for example, "Exited (137) 2 hours ago" -> 137, true).
func dockerExitCode(statusText string) (int, bool) {
	rest, ok := strings.CutPrefix(strings.TrimSpace(statusText), "Exited (")
	if !ok {
		return 0, false
	}
	codeStr, _, ok := strings.Cut(rest, ")")
	if !ok {
		return 0, false
	}
	code, err := strconv.Atoi(codeStr)
	if err != nil {
		return 0, false
	}
	return code, true
}

// projectRowSpec configures the shared project list row rendered across
// Docker, Kubernetes, JS package managers, and Settings.
type projectRowSpec struct {
	key            any
	iconKey        string // defaults to "lucide/folder-git-2"
	name           string
	subtitle       string
	subtitlePlain  bool // render subtitle in UI sans instead of FontMono
	inlineTags     func()
	end            func()
	onClick        func()
	actionLabel    string
	showChevron    bool
	interactiveEnd bool // true when end contains its own clickable controls
	first          bool // omit top border (for settingsCardBuilder first row)
}

// projectIconKey resolves a project's primary stack icon using the current
// snapshot so every cross-page project list displays the same icon as Projects.
func (a *App) projectIconKey(p projects.Project) string {
	var statuses []projects.Status
	if a.Snapshot != nil {
		statuses = projects.Resolve(p, a.Snapshot, a.nodeLines())
	}
	return projectStackIcon(p, statuses)
}

// projectRow renders a consistent project list row: 28x28 stack/entity tile on
// the left, semibold project name with optional inline tags, a second-line mono
// path or domain subtitle, a right slot for metadata/actions, and an optional
// trailing navigation chevron.
func projectRow(spec projectRowSpec) {
	iconKey := cmp.Or(spec.iconKey, "lucide/folder-git-2")
	label := cmp.Or(spec.actionLabel, spec.name)

	drawLead := func() {
		entityTile(iconKey, 28)
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			if spec.inlineTags != nil {
				ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
					tipIfTruncated(clipped(spec.name).Style(s.FontSize(13), s.FontWeight(600)), spec.name)
					spec.inlineTags()
				})
			} else {
				tipIfTruncated(clipped(spec.name).Style(s.FontSize(13), s.FontWeight(600)), spec.name)
			}
			if spec.subtitle != "" {
				sub := clipped(spec.subtitle).Style(s.FontSize(11), s.TextColor(pal.TextFaint))
				if !spec.subtitlePlain {
					sub.Style(s.Font(FontMono))
				}
				tipIfTruncated(sub, spec.subtitle)
			}
		})
	}

	if spec.onClick != nil && !spec.interactiveEnd {
		b := ui.ButtonBase().Key(spec.key).Group().
			Style(s.Direction(s.Horizontal), projectRowBaseStyle, projectRowHoverAttr).
			Label(label).OnClick(spec.onClick)
		if !spec.first {
			b.Style(projectRowTopBorder)
		}
		b.Children(func() {
			drawLead()
			if spec.end != nil {
				ui.Row().Style(s.Gap(6), s.Align(s.Center), s.NoShrink(true)).Children(spec.end)
			}
			if spec.showChevron {
				ui.Icon(Icon("chevron-right")).Style(projectRowChevron)
			}
		})
		return
	}

	row := ui.Row().Key(spec.key).Style(projectRowBaseStyle)
	if !spec.first {
		row.Style(projectRowTopBorder)
	}
	if spec.onClick != nil {
		row.Group().Style(projectRowHoverAttr)
	}
	row.Children(func() {
		if spec.onClick != nil {
			ui.ButtonBase().Key("open").
				Style(s.Direction(s.Horizontal), s.Grow(1), s.MinWidth(0), s.Gap(10), s.Align(s.Center)).
				Label(label).OnClick(spec.onClick).
				Children(func() {
					drawLead()
					if spec.showChevron {
						ui.Icon(Icon("chevron-right")).Style(projectRowChevron)
					}
				})
		} else {
			drawLead()
		}
		if spec.end != nil {
			ui.Row().Style(s.Gap(6), s.Align(s.Center), s.NoShrink(true)).Children(spec.end)
		}
	})
}

// projectDockerContainersSummary returns the primary compose file name and
// running/total container counts for a project.
func (a *App) projectDockerContainersSummary(p projects.Project) (composeFile string, running, total int) {
	stacks := composeProjects(p)
	if len(stacks) > 0 {
		composeFile = filepath.Base(stacks[0].Files)
	}
	cts := a.projectAllComposeContainers(p)
	total = len(cts)
	for _, ct := range cts {
		if ct.Status == "" || ct.Status == "running" {
			running++
		}
	}
	return composeFile, running, total
}

// databaseProjectStatus looks up a live database server matching a project's
// declared database ref (by project directory + kind or service name).
func databaseProjectStatus(servers []inventory.Database, dir string, ref projects.DatabaseReference) (status string, port string, found bool) {
	wantKind := strings.ToLower(strings.TrimSpace(ref.Kind))
	wantService := strings.ToLower(strings.TrimSpace(ref.Service))
	for _, db := range servers {
		if db.Project != dir && filepath.Clean(db.Project) != filepath.Clean(dir) {
			continue
		}
		dbKind := strings.ToLower(strings.TrimSpace(db.Kind))
		dbName := strings.ToLower(strings.TrimSpace(db.Name))
		dbService := strings.ToLower(strings.TrimSpace(db.Service))
		if (wantKind != "" && (dbKind == wantKind || strings.Contains(dbName, wantKind))) ||
			(wantService != "" && (dbService == wantService || strings.Contains(dbName, wantService))) {
			p := ""
			if len(db.Ports) > 0 {
				p = db.Ports[0]
			}
			return db.Status, p, true
		}
	}
	if len(ref.Ports) > 0 {
		for _, db := range servers {
			for _, p := range ref.Ports {
				if slices.Contains(db.Ports, p) {
					return db.Status, p, true
				}
			}
		}
	}
	return "", "", false
}
