//go:build linux

package pkgmgr

import (
	"bytes"
	"image/color"
	"os"
	"path/filepath"
	"testing"

	"github.com/Blinks44/hearth/internal/inventory"
)

func TestLinuxFlatpakIconKeyAndRead(t *testing.T) {
	xdg := t.TempDir()
	svgPath := filepath.Join(xdg, "flatpak", "exports", "share", "icons", "hicolor", "scalable", "apps", "org.gnome.Calculator.svg")
	if err := os.MkdirAll(filepath.Dir(svgPath), 0o755); err != nil {
		t.Fatal(err)
	}
	svgData := []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16"><rect width="16" height="16"/></svg>`)
	if err := os.WriteFile(svgPath, svgData, 0o644); err != nil {
		t.Fatal(err)
	}

	m := inventory.PackageManager{ID: "flatpak"}
	app := inventory.SystemPackage{
		Name:      "org.gnome.Calculator",
		Kind:      "app",
		Reference: "app/org.gnome.Calculator/aarch64/stable",
	}
	runtime := inventory.SystemPackage{
		Name:      "org.gnome.Platform",
		Kind:      "runtime",
		Reference: "runtime/org.gnome.Platform/aarch64/46",
	}

	if got := PackageIconKey(m, app); got != "flatpak:org.gnome.Calculator" {
		t.Fatalf("PackageIconKey(flatpak app) = %q, want flatpak:org.gnome.Calculator", got)
	}
	if got := PackageIconKey(m, runtime); got != "" {
		t.Fatalf("PackageIconKey(flatpak runtime) = %q, want empty", got)
	}

	data, isSVG, ok := readLinuxPackageIcon(m, app, xdg, "")
	if !ok || !isSVG || !bytes.Equal(data, svgData) {
		t.Fatalf("readLinuxPackageIcon(flatpak) = (len=%d, isSVG=%v, ok=%v), want SVG match", len(data), isSVG, ok)
	}
}

func TestLinuxDpkgAndDesktopIndexLookup(t *testing.T) {
	root := t.TempDir()
	xdg := filepath.Join(root, "xdg")
	appDir := filepath.Join(xdg, "applications")
	iconDir := filepath.Join(xdg, "icons", "Yaru", "48x48@2x", "apps")
	if err := os.MkdirAll(appDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(iconDir, 0o755); err != nil {
		t.Fatal(err)
	}
	pngData := makeTestPNG(t, 48, 48, color.NRGBA{R: 0, G: 122, B: 204, A: 255})
	if err := os.WriteFile(filepath.Join(iconDir, "vscode.png"), pngData, 0o644); err != nil {
		t.Fatal(err)
	}
	desktop := "[Desktop Entry]\nName=Visual Studio Code\nExec=/usr/share/code/code %F\nIcon=vscode\n"
	if err := os.WriteFile(filepath.Join(appDir, "com.microsoft.VSCode.desktop"), []byte(desktop), 0o644); err != nil {
		t.Fatal(err)
	}

	m := inventory.PackageManager{ID: "apt"}
	pkg := inventory.SystemPackage{Name: "code", Kind: "package"}
	data, isSVG, ok := readLinuxPackageIcon(m, pkg, xdg, filepath.Join(root, "dpkg"))
	if !ok || isSVG || !bytes.Equal(data, pngData) {
		t.Fatalf("readLinuxPackageIcon(apt code) = (len=%d, isSVG=%v, ok=%v), want PNG match", len(data), isSVG, ok)
	}
}

func TestLinuxSnapDesktopIcon(t *testing.T) {
	dir := t.TempDir()
	pngPath := filepath.Join(dir, "idea.png")
	pngData := makeTestPNG(t, 32, 32, color.NRGBA{R: 255, G: 100, B: 0, A: 255})
	if err := os.WriteFile(pngPath, pngData, 0o644); err != nil {
		t.Fatal(err)
	}
	desktop := "[Desktop Entry]\nName=IntelliJ IDEA\nIcon=" + pngPath + "\n"
	if err := os.WriteFile(filepath.Join(dir, "intellij-idea-community_intellij-idea-community.desktop"), []byte(desktop), 0o644); err != nil {
		t.Fatal(err)
	}

	icon := snapDesktopIconInDir(dir, "intellij-idea-community")
	if icon != pngPath {
		t.Fatalf("snapDesktopIconInDir = %q, want %q", icon, pngPath)
	}
	data, isSVG, ok := readLinuxIconPath(icon)
	if !ok || isSVG || !bytes.Equal(data, pngData) {
		t.Fatalf("readLinuxIconPath = (len=%d, isSVG=%v, ok=%v), want PNG match", len(data), isSVG, ok)
	}
}
