//go:build windows

package pkgmgr

import (
	"bytes"
	"errors"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"unicode"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"github.com/Blinks44/hearth/internal/inventory"
)

func nativePackageIconKey(m inventory.PackageManager, pkg inventory.SystemPackage) string {
	if p, idx := splitWindowsIconLocation(pkg.IconPath); p != "" && isUsableWindowsIconPath(p) {
		return "win:" + p + "," + strconv.Itoa(idx)
	}
	switch m.ID {
	case "winget":
		if pkg.Name != "" {
			return "win-winget:" + pkg.Name
		}
	case "choco":
		if pkg.Name != "" {
			return "win-choco:" + pkg.Name
		}
	case "scoop":
		if pkg.Path != "" {
			return "win-scoop:" + pkg.Path
		}
	}
	if pkg.Path != "" && (pkg.Kind == "app" || pkg.Kind == "portable") {
		return "win-dir:" + pkg.Path
	}
	return ""
}

func readNativePackageIcon(m inventory.PackageManager, pkg inventory.SystemPackage) ([]byte, bool, bool) {
	if p, idx := splitWindowsIconLocation(pkg.IconPath); p != "" && isUsableWindowsIconPath(p) {
		if data, isSVG, ok := readWindowsIconLocation(p, idx); ok {
			return data, isSVG, true
		}
		if data, isSVG, ok := findIconInDir(filepath.Dir(p)); ok {
			return data, isSVG, true
		}
	}
	if m.ID == "scoop" && pkg.Path != "" {
		if data, isSVG, ok := readScoopPackageIcon(pkg.Path); ok {
			return data, isSVG, true
		}
	}
	if m.ID == "winget" || m.ID == "choco" {
		if entry, ok := matchWindowsUninstallEntry(windowsUninstallEntries(), pkg); ok {
			if p, idx := splitWindowsIconLocation(entry.displayIcon); p != "" && isUsableWindowsIconPath(p) {
				if data, isSVG, ok := readWindowsIconLocation(p, idx); ok {
					return data, isSVG, true
				}
			}
			if loc := strings.Trim(strings.TrimSpace(entry.installLocation), `"`); loc != "" {
				if data, isSVG, ok := findIconInDir(loc); ok {
					return data, isSVG, true
				}
				if data, ok := findAppExeIconInDir(loc, pkg.Name); ok {
					return data, false, true
				}
			}
		}
	}
	if pkg.Path != "" && (pkg.Kind == "app" || pkg.Kind == "portable") {
		if data, isSVG, ok := findIconInDir(pkg.Path); ok {
			return data, isSVG, true
		}
	}
	return nil, false, false
}

// splitWindowsIconLocation parses a Windows DisplayIcon registry value such as
// `"C:\Path\App.exe",1`, `C:\Path\App.exe,-101`, or `C:\Path\icon.ico` into a
// filesystem path and resource index.
func splitWindowsIconLocation(raw string) (string, int) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", 0
	}
	var pathPart, rest string
	if strings.HasPrefix(s, `"`) {
		if end := strings.Index(s[1:], `"`); end >= 0 {
			pathPart = s[1 : end+1]
			rest = strings.TrimSpace(s[end+2:])
			if after, ok := strings.CutPrefix(rest, ","); ok {
				if idx, err := strconv.Atoi(strings.TrimSpace(after)); err == nil {
					return strings.TrimSpace(pathPart), idx
				}
			}
			return strings.TrimSpace(pathPart), 0
		}
	}
	if comma := strings.LastIndexByte(s, ','); comma > 0 {
		if idx, err := strconv.Atoi(strings.TrimSpace(s[comma+1:])); err == nil {
			return strings.TrimSpace(s[:comma]), idx
		}
	}
	return strings.Trim(s, `"`), 0
}

func isUsableWindowsIconPath(path string) bool {
	lower := strings.ToLower(path)
	if strings.Contains(lower, `\package cache\`) {
		return false
	}
	base := strings.ToLower(filepath.Base(path))
	if strings.HasPrefix(base, "unins") || strings.HasPrefix(base, "uninstall") {
		return false
	}
	return true
}

func readWindowsIconLocation(path string, index int) ([]byte, bool, bool) {
	ext := strings.ToLower(filepath.Ext(path))
	switch ext {
	case ".ico":
		data, ok := readIconFile(path)
		if !ok {
			return nil, false, false
		}
		pngBytes, ok := extractICOPNG(data)
		return pngBytes, false, ok
	case ".png":
		data, ok := readIconFile(path)
		return data, false, ok
	case ".svg":
		data, ok := readIconFile(path)
		if !ok || !looksLikeSVG(data) {
			return nil, false, false
		}
		return data, true, true
	case ".exe", ".dll":
		data, ok := extractExecutableIconPNG(path, index)
		return data, false, ok
	default:
		return nil, false, false
	}
}

func findIconInDir(dir string) ([]byte, bool, bool) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, false, false
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		ext := strings.ToLower(filepath.Ext(e.Name()))
		if ext != ".ico" && ext != ".png" && ext != ".svg" {
			continue
		}
		if data, isSVG, ok := readWindowsIconLocation(filepath.Join(dir, e.Name()), 0); ok {
			return data, isSVG, true
		}
	}
	return nil, false, false
}

func findAppExeIconInDir(dir, pkgName string) ([]byte, bool) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, false
	}
	want := normWinToken(pkgLastSegment(pkgName))
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		lower := strings.ToLower(e.Name())
		if !strings.HasSuffix(lower, ".exe") || !isUsableWindowsIconPath(lower) {
			continue
		}
		base := normWinToken(strings.TrimSuffix(lower, ".exe"))
		if want != "" && (base == want || strings.HasPrefix(base, want)) {
			if data, ok := extractExecutableIconPNG(filepath.Join(dir, e.Name()), 0); ok {
				return data, true
			}
		}
	}
	return nil, false
}

func readScoopPackageIcon(currentDir string) ([]byte, bool, bool) {
	for _, target := range scoopShortcutTargets(currentDir) {
		p := filepath.Join(currentDir, filepath.FromSlash(target))
		if data, isSVG, ok := readWindowsIconLocation(p, 0); ok {
			return data, isSVG, true
		}
	}
	return findIconInDir(currentDir)
}

func scoopShortcutTargets(dir string) []string {
	var manifest struct {
		Shortcuts [][]string `json:"shortcuts"`
	}
	if err := scoopJSON(dir, "manifest.json", &manifest); err != nil {
		return nil
	}
	var out []string
	for _, sc := range manifest.Shortcuts {
		if len(sc) > 0 && sc[0] != "" {
			out = append(out, sc[0])
		}
	}
	return out
}

type winUninstallEntry struct {
	wingetID        string
	displayName     string
	displayIcon     string
	installLocation string
	normName        string
	tokens          []string
}

var (
	winUninstallOnce sync.Once
	winUninstallList []winUninstallEntry
)

func windowsUninstallEntries() []winUninstallEntry {
	winUninstallOnce.Do(func() {
		winUninstallList = readWindowsUninstallEntries()
	})
	return winUninstallList
}

func readWindowsUninstallEntries() []winUninstallEntry {
	var out []winUninstallEntry
	seen := map[string]bool{}
	for _, hive := range []registry.Key{registry.CURRENT_USER, registry.LOCAL_MACHINE} {
		for _, view := range []uint32{registry.WOW64_64KEY, registry.WOW64_32KEY} {
			root, err := registry.OpenKey(hive, `Software\Microsoft\Windows\CurrentVersion\Uninstall`, registry.ENUMERATE_SUB_KEYS|view)
			if errors.Is(err, registry.ErrNotExist) || err != nil {
				continue
			}
			names, err := root.ReadSubKeyNames(-1)
			if err == nil {
				for _, name := range names {
					key, e := registry.OpenKey(root, name, registry.QUERY_VALUE|view)
					if e != nil {
						continue
					}
					displayName, _, _ := key.GetStringValue("DisplayName")
					wingetID, _, _ := key.GetStringValue("WinGetPackageIdentifier")
					displayIcon, _, _ := key.GetStringValue("DisplayIcon")
					installLoc, _, _ := key.GetStringValue("InstallLocation")
					_ = key.Close()
					if displayIcon == "" && installLoc == "" {
						continue
					}
					sig := strings.ToLower(wingetID + "\x00" + displayName + "\x00" + displayIcon)
					if seen[sig] {
						continue
					}
					seen[sig] = true
					toks := winNameTokens(displayName)
					out = append(out, winUninstallEntry{
						wingetID:        wingetID,
						displayName:     displayName,
						displayIcon:     displayIcon,
						installLocation: installLoc,
						normName:        strings.Join(toks, ""),
						tokens:          toks,
					})
				}
			}
			_ = root.Close()
		}
	}
	return out
}

func matchWindowsUninstallEntry(entries []winUninstallEntry, pkg inventory.SystemPackage) (winUninstallEntry, bool) {
	if pkg.Name == "" {
		return winUninstallEntry{}, false
	}
	for _, e := range entries {
		if e.wingetID != "" && strings.EqualFold(e.wingetID, pkg.Name) {
			return e, true
		}
	}
	candidates := winPackageNameCandidates(pkg.Name)
	for _, cand := range candidates {
		for _, e := range entries {
			if e.normName != "" && e.normName == cand {
				return e, true
			}
		}
	}
	pkgTokens := winNameTokens(strings.ReplaceAll(pkg.Name, ".", " "))
	if len(pkgTokens) >= 2 {
		for _, e := range entries {
			if winTokenSubset(pkgTokens, e.tokens) {
				return e, true
			}
		}
	}
	return winUninstallEntry{}, false
}

func winPackageNameCandidates(name string) []string {
	var out []string
	add := func(s string) {
		norm := normWinToken(s)
		if len(norm) < 2 {
			return
		}
		for _, existing := range out {
			if existing == norm {
				return
			}
		}
		out = append(out, norm)
	}
	add(strings.Join(winNameTokens(strings.ReplaceAll(name, ".", " ")), ""))
	if _, after, ok := strings.Cut(name, "."); ok && after != "" {
		add(strings.Join(winNameTokens(strings.ReplaceAll(after, ".", " ")), ""))
	}
	last := pkgLastSegment(name)
	add(last)
	if trimmed, ok := strings.CutSuffix(strings.ToLower(last), "desktop"); ok && len(trimmed) >= 3 {
		add(trimmed)
	}
	return out
}

func pkgLastSegment(name string) string {
	if _, after, ok := strings.CutLast(name, "."); ok && after != "" {
		return after
	}
	return name
}

func normWinToken(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func winNameTokens(s string) []string {
	// Drop parenthesized tags like "(User)", "(64-bit)", "(arm64)".
	var cleaned strings.Builder
	depth := 0
	for _, r := range s {
		switch r {
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		default:
			if depth == 0 {
				cleaned.WriteRune(r)
			}
		}
	}
	raw := strings.FieldsFunc(cleaned.String(), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '.'
	})
	var out []string
	for _, tok := range raw {
		lower := strings.ToLower(strings.Trim(tok, "."))
		if lower == "" || lower == "version" {
			continue
		}
		if isVersionLikeToken(lower) {
			continue
		}
		// Split camelCase / dotted parts if any remain.
		for part := range strings.SplitSeq(lower, ".") {
			if part != "" && !isVersionLikeToken(part) {
				out = append(out, part)
			}
		}
	}
	return out
}

func isVersionLikeToken(s string) bool {
	if s == "" {
		return false
	}
	if strings.HasPrefix(s, "v") && len(s) > 1 && s[1] >= '0' && s[1] <= '9' {
		s = s[1:]
	}
	hasDigit := false
	for _, r := range s {
		if r >= '0' && r <= '9' {
			hasDigit = true
			continue
		}
		if r == '.' || r == '+' || r == '-' {
			continue
		}
		return false
	}
	return hasDigit
}

func winTokenSubset(a, b []string) bool {
	if len(a) == 0 || len(b) == 0 {
		return false
	}
	// Match when every token of the shorter non-trivial name appears in the other,
	// requiring at least 2 shared tokens so single generic words like "microsoft"
	// cannot falsely collide.
	setB := map[string]bool{}
	for _, t := range b {
		setB[t] = true
	}
	shared := 0
	for _, t := range a {
		if setB[t] {
			shared++
		}
	}
	return shared >= 2 && (shared == len(a) || shared == len(b))
}

// Win32 icon extraction (pure Go via x/sys/windows, no cgo).
var (
	winUser32DLL            = windows.NewLazySystemDLL("user32.dll")
	winShell32DLL           = windows.NewLazySystemDLL("shell32.dll")
	winGdi32DLL             = windows.NewLazySystemDLL("gdi32.dll")
	procPrivateExtractIcons = winUser32DLL.NewProc("PrivateExtractIconsW")
	procExtractIconEx       = winShell32DLL.NewProc("ExtractIconExW")
	procGetIconInfo         = winUser32DLL.NewProc("GetIconInfo")
	procDestroyIcon         = winUser32DLL.NewProc("DestroyIcon")
	procGetDC               = winUser32DLL.NewProc("GetDC")
	procReleaseDC           = winUser32DLL.NewProc("ReleaseDC")
	procGetObjectW          = winGdi32DLL.NewProc("GetObjectW")
	procGetDIBits           = winGdi32DLL.NewProc("GetDIBits")
	procDeleteObject        = winGdi32DLL.NewProc("DeleteObject")
)

type winIconInfo struct {
	FIcon    int32
	XHotspot uint32
	YHotspot uint32
	HbmMask  uintptr
	HbmColor uintptr
}

type winBitmap struct {
	BmType       int32
	BmWidth      int32
	BmHeight     int32
	BmWidthBytes int32
	BmPlanes     uint16
	BmBitsPixel  uint16
	BmBits       uintptr
}

type winBitmapInfoHeader struct {
	BiSize          uint32
	BiWidth         int32
	BiHeight        int32
	BiPlanes        uint16
	BiBitCount      uint16
	BiCompression   uint32
	BiSizeImage     uint32
	BiXPelsPerMeter int32
	BiYPelsPerMeter int32
	BiClrUsed       uint32
	BiClrImportant  uint32
}

func extractExecutableIconPNG(path string, index int) ([]byte, bool) {
	pathPtr, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, false
	}
	var hIcon uintptr
	for _, size := range []uintptr{64, 48, 32} {
		var iconID uint32
		r1, _, _ := procPrivateExtractIcons.Call(
			uintptr(unsafe.Pointer(pathPtr)),
			uintptr(index),
			size,
			size,
			uintptr(unsafe.Pointer(&hIcon)),
			uintptr(unsafe.Pointer(&iconID)),
			1,
			0,
		)
		if r1 != 0 && r1 != ^uintptr(0) && hIcon != 0 {
			break
		}
		hIcon = 0
	}
	if hIcon == 0 {
		r1, _, _ := procExtractIconEx.Call(
			uintptr(unsafe.Pointer(pathPtr)),
			uintptr(index),
			uintptr(unsafe.Pointer(&hIcon)),
			0,
			1,
		)
		if r1 == 0 || r1 == ^uintptr(0) || hIcon == 0 {
			return nil, false
		}
	}
	defer func() { _, _, _ = procDestroyIcon.Call(hIcon) }()

	return hIconToPNG(hIcon)
}

func hIconToPNG(hIcon uintptr) ([]byte, bool) {
	var info winIconInfo
	r1, _, _ := procGetIconInfo.Call(hIcon, uintptr(unsafe.Pointer(&info)))
	if r1 == 0 {
		return nil, false
	}
	if info.HbmColor != 0 {
		defer func() { _, _, _ = procDeleteObject.Call(info.HbmColor) }()
	}
	if info.HbmMask != 0 {
		defer func() { _, _, _ = procDeleteObject.Call(info.HbmMask) }()
	}
	if info.HbmColor == 0 {
		return nil, false
	}

	var bm winBitmap
	r1, _, _ = procGetObjectW.Call(info.HbmColor, unsafe.Sizeof(bm), uintptr(unsafe.Pointer(&bm)))
	if r1 == 0 || bm.BmWidth <= 0 || bm.BmHeight <= 0 || bm.BmWidth > 512 || bm.BmHeight > 512 {
		return nil, false
	}
	w, h := int(bm.BmWidth), int(bm.BmHeight)

	hdc, _, _ := procGetDC.Call(0)
	if hdc == 0 {
		return nil, false
	}
	defer func() { _, _, _ = procReleaseDC.Call(0, hdc) }()

	pixels := make([]byte, w*h*4)
	bmi := winBitmapInfoHeader{
		BiSize:        uint32(unsafe.Sizeof(winBitmapInfoHeader{})),
		BiWidth:       int32(w),
		BiHeight:      -int32(h), // top-down
		BiPlanes:      1,
		BiBitCount:    32,
		BiCompression: 0, // BI_RGB
	}
	r1, _, _ = procGetDIBits.Call(
		hdc,
		info.HbmColor,
		0,
		uintptr(h),
		uintptr(unsafe.Pointer(&pixels[0])),
		uintptr(unsafe.Pointer(&bmi)),
		0, // DIB_RGB_COLORS
	)
	if r1 == 0 {
		return nil, false
	}

	hasAlpha := false
	for i := 3; i < len(pixels); i += 4 {
		if pixels[i] != 0 {
			hasAlpha = true
			break
		}
	}
	if !hasAlpha && info.HbmMask != 0 {
		maskPixels := make([]byte, w*h*4)
		maskBMI := bmi
		r1, _, _ = procGetDIBits.Call(
			hdc,
			info.HbmMask,
			0,
			uintptr(h),
			uintptr(unsafe.Pointer(&maskPixels[0])),
			uintptr(unsafe.Pointer(&maskBMI)),
			0,
		)
		if r1 != 0 {
			for i := 0; i < len(pixels); i += 4 {
				// AND mask pixel is 0x000000 where opaque, 0xFFFFFF where transparent.
				if maskPixels[i] == 0 && maskPixels[i+1] == 0 && maskPixels[i+2] == 0 {
					pixels[i+3] = 255
				}
			}
		} else {
			for i := 3; i < len(pixels); i += 4 {
				pixels[i] = 255
			}
		}
	}

	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		row := y * w * 4
		dstRow := y * img.Stride
		for x := range w {
			s := row + x*4
			d := dstRow + x*4
			img.Pix[d+0] = pixels[s+2] // R
			img.Pix[d+1] = pixels[s+1] // G
			img.Pix[d+2] = pixels[s+0] // B
			img.Pix[d+3] = pixels[s+3] // A
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, false
	}
	return buf.Bytes(), true
}
