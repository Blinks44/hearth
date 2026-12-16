package ui

import (
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/pkgmgr"
)

// PackageIconRequest identifies a package whose local native icon should be
// read and decoded off the UI thread.
type PackageIconRequest struct {
	Key     string
	Manager inventory.PackageManager
	Pkg     inventory.SystemPackage
}

// packageBrand maps a system package name (such as "postgresql@17", "node@24",
// "oven-sh/tap/bun", "Git.Git", "claude-code", or "docker-compose") to a
// bundled brand slug in resources/icons/brand/ & logo/, or "" when no specific
// brand matches.
func packageBrand(name string) string {
	ref := strings.ToLower(strings.TrimSpace(name))
	if ref == "" {
		return ""
	}
	// Strip tap prefix (e.g. "homebrew/cask/docker" -> "docker").
	if _, after, ok := strings.CutLast(ref, "/"); ok && after != "" {
		ref = after
	}
	// Strip version suffix (e.g. "postgresql@17" -> "postgresql", "python@3.13" -> "python").
	if before, _, ok := strings.Cut(ref, "@"); ok && before != "" {
		ref = before
	}
	if slug := matchPackageBrand(ref); slug != "" {
		return slug
	}
	// For dotted identifiers like WinGet ("Git.Git", "OpenJS.NodeJS") or
	// Flatpak ("org.mozilla.firefox"), inspect segments from most specific to least.
	if strings.Contains(ref, ".") {
		parts := strings.Split(ref, ".")
		for _, part := range slices.Backward(parts) {
			if slug := matchPackageBrand(part); slug != "" {
				return slug
			}
		}
	}
	return ""
}

func matchPackageBrand(name string) string {
	if name == "" {
		return ""
	}
	tokens := strings.FieldsFunc(name, func(r rune) bool {
		return r == '-' || r == '_' || r == '.'
	})
	has := func(words ...string) bool {
		for _, w := range words {
			if name == w || slices.Contains(tokens, w) {
				return true
			}
		}
		return false
	}
	hasPrefix := func(prefixes ...string) bool {
		for _, p := range prefixes {
			if strings.HasPrefix(name, p) {
				return true
			}
		}
		return false
	}
	switch {
	case has("git", "git-lfs") || hasPrefix("git-"):
		return "git"
	case has("gh", "github", "github-cli"):
		return "github"
	case has("copilot", "github-copilot"):
		return "githubcopilot"
	case has("claude", "claude-code") || hasPrefix("claude"):
		return "claude"
	case has("codex", "openai"):
		return "openai"
	case has("cursor"):
		return "cursor"
	case has("gemini", "gemini-cli"):
		return "googlegemini"
	case has("antigravity") || hasPrefix("antigravity"):
		return "antigravity"
	case has("opencode"):
		return "opencode"
	case has("kimi") || hasPrefix("kimi"):
		return "kimi"
	case has("grok") || hasPrefix("grok"):
		return "grok"
	case has("colima"):
		return "colima"
	case has("helm"):
		return "helm"
	case has("terraform") || hasPrefix("terraform"):
		return "terraform"
	case has("opentofu", "tofu"):
		return "opentofu"
	case has("awscli", "aws-cli", "aws"):
		return "aws"
	case has("azure-cli", "azurecli", "az"):
		return "azure"
	case has("google-cloud-sdk", "gcloud", "google-cloud-cli"):
		return "googlecloud"
	case has("mise"):
		return "mise"
	case has("uv"):
		return "uv"
	case has("pipx"):
		return "pipx"
	case has("npm"):
		return "npm"
	case has("pnpm"):
		return "pnpm"
	case has("yarn"):
		return "yarn"
	case has("composer"):
		return "composer"
	case has("elixir"):
		return "elixir"
	case has("zig"):
		return "zig"
	case has("bat"):
		return "bat"
	case has("just"):
		return "just"
	case has("maven", "mvn"):
		return "apachemaven"
	case has("gradle"):
		return "gradle"
	case has("gcc", "clang", "llvm", "cmake", "ninja"):
		return "cplusplus"
	case has("rubygems"):
		return "rubygems"
	case has("homebrew", "brew"):
		return "homebrew"
	case has("macports"):
		return "macports"
	case has("chocolatey", "choco"):
		return "chocolatey"
	case has("flatpak"):
		return "flatpak"
	case has("snapd", "snapcraft"):
		return "snapcraft"
	case has("nix", "nixos"):
		return "nixos"
	case has("python3", "python311", "python312", "python313", "python314") || hasPrefix("python3"):
		return "python"
	case has("nodejs", "node-lts"):
		return "nodedotjs"
	case has("rustup", "cargo"):
		return "rust"
	case has("go-lang", "go1"):
		return "go"
	default:
		return matchDockerBrand(name)
	}
}

func isGUIPackage(m inventory.PackageManager, pkg inventory.SystemPackage) bool {
	if strings.HasPrefix(strings.ToLower(pkg.Name), "font-") {
		return false
	}
	switch pkg.Kind {
	case "runtime":
		return false
	case "cask", "app", "flatpak", "snap":
		return true
	}
	if m.ID == "flatpak" {
		return true
	}
	for _, art := range pkg.Artifacts {
		if strings.HasSuffix(strings.ToLower(art), ".app") {
			return true
		}
	}
	return false
}

// packageTechTile draws a rounded tile for a system package matching
// dockerTechTile's visual rhythm:
//  1. Local native app icon (loaded asynchronously off the UI thread) when present.
//  2. Bundled brand logo from resources/icons/logo/ when the package name matches.
//  3. Universal Lucide fallback distinguished by package role (GUI app, package, dependency).
func (a *App) packageTechTile(m inventory.PackageManager, pkg inventory.SystemPackage, size float32) {
	radius := size * 0.25
	renderFallback := func() {
		iconSize := size * 0.62
		ui.Box().Style(s.Width(size), s.Height(size), s.NoShrink(true), s.Radius(radius), s.Align(s.Center), s.Justify(s.Center), s.Background(pal.Subtle), s.BorderWidth(1), s.BorderColor(pal.Line)).Children(func() {
			if slug := packageBrand(pkg.Name); slug != "" {
				iconOrLogo("brand/"+slug, iconSize, pal.TextFaint)
				return
			}
			fallback := "package"
			color := pal.TextFaint
			switch {
			case isGUIPackage(m, pkg):
				fallback = "box"
			case pkg.Dependency:
				fallback = "puzzle"
				color = pal.TextFaint.Alpha(0.75)
			}
			ui.Icon(Icon(fallback)).Style(s.Width(iconSize), s.Height(iconSize), s.TextColor(color))
		})
	}
	if key := pkgmgr.PackageIconKey(m, pkg); key != "" {
		ui.DynamicOn(func() ui.ImageSource {
			a.readPkgIcons()
			return a.pkgIcons[key]
		}, func(src ui.ImageSource) {
			if src == nil {
				renderFallback()
				return
			}
			if svg, isSVG := src.(*ui.SVG); isSVG {
				iconSize := size * 0.68
				ui.Box().Style(s.Width(size), s.Height(size), s.NoShrink(true), s.Radius(radius), s.Align(s.Center), s.Justify(s.Center), s.Background(pal.Subtle), s.BorderWidth(1), s.BorderColor(pal.Line)).Children(func() {
					ui.Image(svg).Style(s.Width(iconSize), s.Height(iconSize))
				})
				return
			}
			// Native app bitmaps (such as macOS .app icons) already carry their
			// own silhouette, so render them cleanly at full tile size.
			ui.Box().Style(s.Width(size), s.Height(size), s.NoShrink(true), s.Radius(radius), s.Overflow(s.Clip), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				if bmp, isBmp := src.(*ui.Bitmap); isBmp {
					ui.Image(bmp).Style(s.Width(size), s.Height(size))
				} else {
					ui.Image(func() ui.ImageSource { return src }).Style(s.Width(size), s.Height(size))
				}
			})
		})
		return
	}
	renderFallback()
}
