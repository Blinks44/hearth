//go:build linux

package pkgmgr

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/Blinks44/hearth/internal/inventory"
)

func nativePackageIconKey(m inventory.PackageManager, pkg inventory.SystemPackage) string {
	switch m.ID {
	case "flatpak":
		if pkg.Kind == "runtime" {
			return ""
		}
		if id := flatpakAppID(pkg); id != "" {
			return "flatpak:" + id
		}
	case "snap":
		if pkg.Name != "" {
			return "snap:" + pkg.Name
		}
	default:
		if pkg.Name != "" && !pkg.Dependency {
			return "desktop:" + m.ID + ":" + pkg.Name
		}
	}
	return ""
}

func readNativePackageIcon(m inventory.PackageManager, pkg inventory.SystemPackage) ([]byte, bool, bool) {
	home, _ := os.UserHomeDir()
	xdgData := os.Getenv("XDG_DATA_HOME")
	if xdgData == "" && home != "" {
		xdgData = filepath.Join(home, ".local", "share")
	}
	return readLinuxPackageIcon(m, pkg, xdgData, "/var/lib/dpkg/info")
}

func readLinuxPackageIcon(m inventory.PackageManager, pkg inventory.SystemPackage, xdgData, dpkgInfoDir string) ([]byte, bool, bool) {
	switch m.ID {
	case "flatpak":
		if pkg.Kind == "runtime" {
			return nil, false, false
		}
		id := flatpakAppID(pkg)
		if id == "" {
			return nil, false, false
		}
		roots := flatpakIconRoots(xdgData)
		if data, isSVG, ok := findFreedesktopIcon(id, roots); ok {
			return data, isSVG, true
		}
		if iconName := flatpakDesktopIcon(id, xdgData); iconName != "" {
			if data, isSVG, ok := resolveLinuxIconNameWithRoots(iconName, roots, xdgData); ok {
				return data, isSVG, true
			}
		}
		return resolveLinuxIconName(id, xdgData)
	case "snap":
		if iconName := snapDesktopIcon(pkg.Name); iconName != "" {
			if data, isSVG, ok := resolveLinuxIconName(iconName, xdgData); ok {
				return data, isSVG, true
			}
		}
		return snapMetaGuiIcon(pkg.Name)
	default:
		if pkg.Dependency || pkg.Name == "" {
			return nil, false, false
		}
		if iconName := findDesktopIcon(m, pkg, xdgData, dpkgInfoDir); iconName != "" {
			return resolveLinuxIconName(iconName, xdgData)
		}
		return nil, false, false
	}
}

func flatpakAppID(pkg inventory.SystemPackage) string {
	if pkg.Name != "" {
		return pkg.Name
	}
	if pkg.Reference == "" {
		return ""
	}
	// Reference has the form "app/<id>/<arch>/<branch>".
	parts := strings.Split(pkg.Reference, "/")
	if len(parts) >= 2 && parts[1] != "" {
		return parts[1]
	}
	return pkg.Reference
}

func flatpakIconRoots(xdgData string) []string {
	var roots []string
	if xdgData != "" {
		roots = append(roots, filepath.Join(xdgData, "flatpak", "exports", "share", "icons"))
	}
	roots = append(roots, "/var/lib/flatpak/exports/share/icons")
	return roots
}

func flatpakDesktopIcon(id, xdgData string) string {
	var dirs []string
	if xdgData != "" {
		dirs = append(dirs, filepath.Join(xdgData, "flatpak", "exports", "share", "applications"))
	}
	dirs = append(dirs, "/var/lib/flatpak/exports/share/applications")
	for _, dir := range dirs {
		if entry := parseDesktopFile(filepath.Join(dir, id+".desktop")); entry.icon != "" {
			return entry.icon
		}
	}
	return ""
}

func snapDesktopIcon(name string) string {
	return snapDesktopIconInDir("/var/lib/snapd/desktop/applications", name)
}

func snapDesktopIconInDir(dir, name string) string {
	for _, cand := range []string{name + "_" + name + ".desktop", name + ".desktop"} {
		if entry := parseDesktopFile(filepath.Join(dir, cand)); entry.icon != "" {
			return entry.icon
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	prefix := name + "_"
	for _, e := range entries {
		if !e.IsDir() && strings.HasPrefix(e.Name(), prefix) && strings.HasSuffix(e.Name(), ".desktop") {
			if entry := parseDesktopFile(filepath.Join(dir, e.Name())); entry.icon != "" && !entry.noDisplay {
				return entry.icon
			}
		}
	}
	return ""
}

func snapMetaGuiIcon(name string) ([]byte, bool, bool) {
	dir := filepath.Join("/snap", name, "current", "meta", "gui")
	for _, file := range []string{"icon.png", "icon.svg"} {
		if data, isSVG, ok := readLinuxIconPath(filepath.Join(dir, file)); ok {
			return data, isSVG, true
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, false, false
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		if data, isSVG, ok := readLinuxIconPath(filepath.Join(dir, e.Name())); ok {
			return data, isSVG, true
		}
	}
	return nil, false, false
}

func desktopAppDirs(pkg inventory.SystemPackage, xdgData string) []string {
	var dirs []string
	if pkg.Path != "" {
		dirs = append(dirs, filepath.Join(pkg.Path, "share", "applications"))
	}
	if xdgData != "" {
		dirs = append(dirs, filepath.Join(xdgData, "applications"))
	}
	dirs = append(dirs, "/usr/share/applications", "/usr/local/share/applications")
	return dirs
}

func findDesktopIcon(m inventory.PackageManager, pkg inventory.SystemPackage, xdgData, dpkgInfoDir string) string {
	dirs := desktopAppDirs(pkg, xdgData)
	for _, dir := range dirs {
		if entry := parseDesktopFile(filepath.Join(dir, pkg.Name+".desktop")); entry.icon != "" {
			return entry.icon
		}
	}
	if m.ID == "apt" && dpkgInfoDir != "" {
		if icon := findDpkgDesktopIcon(dpkgInfoDir, pkg); icon != "" {
			return icon
		}
	}
	if icon := lookupDesktopIndex(xdgData, pkg.Name); icon != "" {
		return icon
	}
	return ""
}

func findDpkgDesktopIcon(dpkgInfoDir string, pkg inventory.SystemPackage) string {
	listPaths := dpkgListPaths(dpkgInfoDir, pkg)
	var fallback string
	for _, listPath := range listPaths {
		f, err := os.Open(listPath)
		if err != nil {
			continue
		}
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			if !strings.HasSuffix(line, ".desktop") {
				continue
			}
			if !strings.HasPrefix(line, "/usr/share/applications/") && !strings.HasPrefix(line, "/usr/local/share/applications/") {
				continue
			}
			entry := parseDesktopFile(line)
			if entry.icon == "" {
				continue
			}
			if !entry.noDisplay && !strings.Contains(strings.ToLower(filepath.Base(line)), "handler") {
				_ = f.Close()
				return entry.icon
			}
			if fallback == "" {
				fallback = entry.icon
			}
		}
		_ = f.Close()
	}
	return fallback
}

func dpkgListPaths(dpkgInfoDir string, pkg inventory.SystemPackage) []string {
	var out []string
	direct := filepath.Join(dpkgInfoDir, pkg.Name+".list")
	if _, err := os.Stat(direct); err == nil {
		out = append(out, direct)
	}
	if pkg.Architecture != "" {
		archPath := filepath.Join(dpkgInfoDir, pkg.Name+":"+pkg.Architecture+".list")
		if _, err := os.Stat(archPath); err == nil {
			out = append(out, archPath)
		}
	}
	if len(out) == 0 {
		matches, _ := filepath.Glob(filepath.Join(dpkgInfoDir, pkg.Name+":*.list"))
		out = append(out, matches...)
	}
	return out
}

type desktopEntry struct {
	icon      string
	execBin   string
	tryExec   string
	noDisplay bool
}

func parseDesktopFile(path string) desktopEntry {
	f, err := os.Open(path)
	if err != nil {
		return desktopEntry{}
	}
	defer func() { _ = f.Close() }()
	var entry desktopEntry
	inEntry := false
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "[") {
			inEntry = line == "[Desktop Entry]"
			continue
		}
		if !inEntry {
			continue
		}
		if val, ok := strings.CutPrefix(line, "Icon="); ok {
			entry.icon = strings.TrimSpace(val)
		} else if val, ok := strings.CutPrefix(line, "Exec="); ok {
			entry.execBin = desktopExecBasename(val)
		} else if val, ok := strings.CutPrefix(line, "TryExec="); ok {
			entry.tryExec = desktopExecBasename(val)
		} else if val, ok := strings.CutPrefix(line, "NoDisplay="); ok {
			entry.noDisplay = strings.EqualFold(strings.TrimSpace(val), "true")
		}
	}
	return entry
}

func desktopExecBasename(raw string) string {
	fields := strings.Fields(strings.TrimSpace(raw))
	for _, f := range fields {
		f = strings.Trim(f, `"'`)
		if f == "" || f == "env" || strings.Contains(f, "=") {
			continue
		}
		return strings.ToLower(filepath.Base(f))
	}
	return ""
}

var (
	desktopIndexMu    sync.Mutex
	desktopIndexCache = map[string]map[string]string{}
)

func lookupDesktopIndex(xdgData, pkgName string) string {
	desktopIndexMu.Lock()
	idx, ok := desktopIndexCache[xdgData]
	if !ok {
		idx = buildDesktopIndex(desktopAppDirs(inventory.SystemPackage{}, xdgData))
		desktopIndexCache[xdgData] = idx
	}
	desktopIndexMu.Unlock()
	return idx[strings.ToLower(pkgName)]
}

func buildDesktopIndex(dirs []string) map[string]string {
	idx := map[string]string{}
	for _, dir := range dirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".desktop") {
				continue
			}
			entry := parseDesktopFile(filepath.Join(dir, e.Name()))
			if entry.icon == "" || entry.noDisplay {
				continue
			}
			base := strings.ToLower(strings.TrimSuffix(e.Name(), ".desktop"))
			if _, exists := idx[base]; !exists {
				idx[base] = entry.icon
			}
			if _, last, ok := strings.CutLast(base, "."); ok && len(last) >= 3 {
				if _, exists := idx[last]; !exists {
					idx[last] = entry.icon
				}
			}
			for _, bin := range []string{entry.tryExec, entry.execBin} {
				if len(bin) >= 2 && bin != "sh" && bin != "bash" && bin != "flatpak" && bin != "snap" && bin != "python" && bin != "python3" {
					if _, exists := idx[bin]; !exists {
						idx[bin] = entry.icon
					}
				}
			}
		}
	}
	return idx
}

func resolveLinuxIconName(iconName, xdgData string) ([]byte, bool, bool) {
	return resolveLinuxIconNameWithRoots(iconName, nil, xdgData)
}

func resolveLinuxIconNameWithRoots(iconName string, extraRoots []string, xdgData string) ([]byte, bool, bool) {
	if filepath.IsAbs(iconName) {
		return readLinuxIconPath(iconName)
	}
	roots := append([]string(nil), extraRoots...)
	if xdgData != "" {
		roots = append(roots, filepath.Join(xdgData, "icons"))
	}
	roots = append(roots, "/usr/share/icons", "/usr/local/share/icons")
	if data, isSVG, ok := findFreedesktopIcon(iconName, roots); ok {
		return data, isSVG, true
	}
	for _, ext := range []string{"", ".png", ".svg"} {
		if data, isSVG, ok := readLinuxIconPath(filepath.Join("/usr/share/pixmaps", iconName+ext)); ok {
			return data, isSVG, true
		}
	}
	return nil, false, false
}

func findFreedesktopIcon(iconName string, roots []string) ([]byte, bool, bool) {
	if iconName == "" {
		return nil, false, false
	}
	themes := []string{"hicolor", "Yaru", "Adwaita", "breeze", "Papirus"}
	sizes := []string{"64x64", "48x48@2x", "128x128", "48x48", "64x64@2x", "256x256", "scalable", "32x32@2x", "32x32"}
	for _, root := range roots {
		for _, theme := range themes {
			themeDir := filepath.Join(root, theme)
			if _, err := os.Stat(themeDir); err != nil {
				continue
			}
			for _, size := range sizes {
				exts := []string{".png", ".svg"}
				if size == "scalable" {
					exts = []string{".svg"}
				}
				for _, ext := range exts {
					p := filepath.Join(themeDir, size, "apps", iconName+ext)
					if data, isSVG, ok := readLinuxIconPath(p); ok {
						return data, isSVG, true
					}
				}
			}
		}
	}
	return nil, false, false
}

func readLinuxIconPath(path string) ([]byte, bool, bool) {
	data, ok := readIconFile(path)
	if !ok {
		return nil, false, false
	}
	ext := strings.ToLower(filepath.Ext(path))
	if ext == ".svg" || looksLikeSVG(data) {
		return data, true, true
	}
	if ext == ".png" || len(data) >= len(pngMagic) && string(data[:len(pngMagic)]) == string(pngMagic) {
		return data, false, true
	}
	return nil, false, false
}
