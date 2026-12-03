//go:build darwin

package pkgmgr

import (
	"bytes"
	"encoding/binary"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/Blinks44/hearth/internal/inventory"
)

func TestReadPackageIconDarwin(t *testing.T) {
	t.Run("bundle with Info.plist and icns", func(t *testing.T) {
		app := filepath.Join(t.TempDir(), "Demo.app")
		resDir := filepath.Join(app, "Contents", "Resources")
		if err := os.MkdirAll(resDir, 0o755); err != nil {
			t.Fatal(err)
		}
		plistXML := `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict><key>CFBundleIconFile</key><string>AppIcon</string></dict></plist>`
		if err := os.WriteFile(filepath.Join(app, "Contents", "Info.plist"), []byte(plistXML), 0o644); err != nil {
			t.Fatal(err)
		}
		pngBytes := makeTestPNG(t, 64, 64, color.NRGBA{R: 42, G: 150, B: 90, A: 255})
		var icns bytes.Buffer
		icns.WriteString("icns")
		_ = binary.Write(&icns, binary.BigEndian, uint32(16+len(pngBytes)))
		icns.WriteString("ic12")
		_ = binary.Write(&icns, binary.BigEndian, uint32(8+len(pngBytes)))
		icns.Write(pngBytes)
		if err := os.WriteFile(filepath.Join(resDir, "AppIcon.icns"), icns.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}

		pkg := inventory.SystemPackage{Name: "demo", Kind: "cask", Artifacts: []string{app}}
		if key := PackageIconKey(inventory.PackageManager{ID: "brew"}, pkg); key != app {
			t.Fatalf("PackageIconKey = %q, want %q", key, app)
		}
		got, isSVG, ok := ReadPackageIcon(inventory.PackageManager{ID: "brew"}, pkg)
		if !ok || isSVG {
			t.Fatalf("ReadPackageIcon ok=%v isSVG=%v, want ok=true isSVG=false", ok, isSVG)
		}
		if !bytes.Equal(got, pngBytes) {
			t.Fatalf("extracted PNG mismatch: len=%d want=%d", len(got), len(pngBytes))
		}
	})

	t.Run("system app via NSWorkspace fallback", func(t *testing.T) {
		const sysApp = "/System/Applications/Calculator.app"
		if _, err := os.Stat(sysApp); err != nil {
			t.Skip("Calculator.app not present")
		}
		got, ok := darwinWorkspaceIconPNG(sysApp)
		if !ok {
			t.Fatal("darwinWorkspaceIconPNG returned ok=false")
		}
		img, err := png.Decode(bytes.NewReader(got))
		if err != nil {
			t.Fatalf("decode workspace png: %v", err)
		}
		if img.Bounds().Dx() <= 0 || img.Bounds().Dy() <= 0 {
			t.Fatalf("invalid icon dimensions: %v", img.Bounds())
		}
	})
}
