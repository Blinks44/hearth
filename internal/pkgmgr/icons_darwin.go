//go:build darwin

package pkgmgr

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/ebitengine/purego"
	"howett.net/plist"

	"github.com/Blinks44/hearth/internal/inventory"
)

func nativePackageIconKey(_ inventory.PackageManager, pkg inventory.SystemPackage) string {
	if app := appBundlePath(pkg); app != "" {
		return app
	}
	// Some Homebrew casks install via .pkg installers rather than an "app"
	// artifact (for example amneziavpn -> /Applications/AmneziaVPN.app).
	// Return a pure cache key here and resolve the .app bundle off the UI thread.
	if pkg.Kind == "cask" && pkg.Name != "" && !strings.HasPrefix(strings.ToLower(pkg.Name), "font-") {
		return "cask:" + pkg.Name
	}
	return ""
}

func readNativePackageIcon(_ inventory.PackageManager, pkg inventory.SystemPackage) ([]byte, bool, bool) {
	app := appBundlePath(pkg)
	if app == "" && pkg.Kind == "cask" {
		app = findMacAppByToken(pkg.Name)
	}
	if app == "" {
		return nil, false, false
	}
	if data, ok := readMacAppICNS(app); ok {
		return data, false, true
	}
	if data, ok := darwinWorkspaceIconPNG(app); ok {
		return data, false, true
	}
	return nil, false, false
}

func normalizeAppToken(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	b.Grow(len(s))
	for i := range len(s) {
		ch := s[i]
		if (ch >= 'a' && ch <= 'z') || (ch >= '0' && ch <= '9') {
			b.WriteByte(ch)
		}
	}
	return b.String()
}

var (
	macAppIndexMu    sync.Mutex
	macAppIndex      map[string]string
	macAppIndexBuilt time.Time
)

const macAppIndexTTL = 30 * time.Second

func macAppByNormalizedToken(want string) string {
	macAppIndexMu.Lock()
	if macAppIndex != nil && time.Since(macAppIndexBuilt) < macAppIndexTTL {
		path := macAppIndex[want]
		macAppIndexMu.Unlock()
		return path
	}
	macAppIndexMu.Unlock()

	dirs := []string{"/Applications"}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		dirs = append(dirs, filepath.Join(home, "Applications"))
	}
	idx := make(map[string]string)
	for _, dir := range dirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			name := e.Name()
			if !strings.HasSuffix(strings.ToLower(name), ".app") {
				continue
			}
			stem := normalizeAppToken(name[:len(name)-4])
			if stem == "" {
				continue
			}
			if _, exists := idx[stem]; !exists {
				idx[stem] = filepath.Join(dir, name)
			}
		}
	}

	macAppIndexMu.Lock()
	macAppIndex = idx
	macAppIndexBuilt = time.Now()
	macAppIndexMu.Unlock()
	return idx[want]
}

func findMacAppByToken(token string) string {
	if _, after, ok := strings.CutLast(token, "/"); ok && after != "" {
		token = after
	}
	want := normalizeAppToken(token)
	if want == "" {
		return ""
	}
	return macAppByNormalizedToken(want)
}

func readMacAppICNS(appPath string) ([]byte, bool) {
	raw, err := os.ReadFile(filepath.Join(appPath, "Contents", "Info.plist"))
	if err != nil {
		return nil, false
	}
	var info struct {
		IconFile string `plist:"CFBundleIconFile"`
		IconName string `plist:"CFBundleIconName"`
	}
	if _, err := plist.Unmarshal(raw, &info); err != nil {
		return nil, false
	}
	resDir := filepath.Join(appPath, "Contents", "Resources")
	candidates := make([]string, 0, 2)
	for _, name := range []string{info.IconFile, info.IconName} {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		if !strings.HasSuffix(strings.ToLower(name), ".icns") {
			name += ".icns"
		}
		candidates = append(candidates, filepath.Join(resDir, name))
	}
	for _, p := range candidates {
		data, ok := readIconFile(p)
		if !ok {
			continue
		}
		if pngBytes, ok := extractICNSPNG(data); ok {
			return pngBytes, true
		}
	}
	return nil, false
}

type darwinIconAPI struct {
	poolPush func() uintptr
	poolPop  func(uintptr)

	msgPtr0        func(uintptr, uintptr) uintptr
	msgPtr1        func(uintptr, uintptr, uintptr) uintptr
	msgStr         func(uintptr, uintptr, string) uintptr
	msgCGImageRect func(uintptr, uintptr, *[4]float64, uintptr, uintptr) uintptr
	msgIntPtr      func(uintptr, uintptr, uint64, uintptr) uintptr
	msgUint0       func(uintptr, uintptr) uint64
	msgGetBytes    func(uintptr, uintptr, *byte, uint64)
	msgVoid0       func(uintptr, uintptr)

	nsStringCls    uintptr
	nsWorkspaceCls uintptr
	nsBitmapCls    uintptr
	nsDictCls      uintptr

	selStringWithUTF8  uintptr
	selSharedWorkspace uintptr
	selIconForFile     uintptr
	selCGImageForRect  uintptr
	selAlloc           uintptr
	selInitWithCGImage uintptr
	selRelease         uintptr
	selDictionary      uintptr
	selRepUsingType    uintptr
	selGetBytesLength  uintptr
	selLength          uintptr
}

var (
	darwinIconAPIOnce sync.Once
	darwinIconAPIVal  *darwinIconAPI
)

func loadDarwinIconAPI() *darwinIconAPI {
	darwinIconAPIOnce.Do(func() {
		// Loading AppKit ensures NSWorkspace and NSBitmapImageRep are registered
		// even in headless test processes.
		if _, err := purego.Dlopen("/System/Library/Frameworks/AppKit.framework/AppKit", purego.RTLD_NOW|purego.RTLD_LOCAL); err != nil {
			return
		}
		objc, err := purego.Dlopen("/usr/lib/libobjc.A.dylib", purego.RTLD_NOW|purego.RTLD_LOCAL)
		if err != nil {
			return
		}
		var (
			api             darwinIconAPI
			objcGetClass    func(string) uintptr
			selRegisterName func(string) uintptr
		)
		reg := func(fptr any, name string) bool {
			sym, err := purego.Dlsym(objc, name)
			if err != nil {
				return false
			}
			purego.RegisterFunc(fptr, sym)
			return true
		}
		if !reg(&objcGetClass, "objc_getClass") ||
			!reg(&selRegisterName, "sel_registerName") ||
			!reg(&api.poolPush, "objc_autoreleasePoolPush") ||
			!reg(&api.poolPop, "objc_autoreleasePoolPop") ||
			!reg(&api.msgPtr0, "objc_msgSend") ||
			!reg(&api.msgPtr1, "objc_msgSend") ||
			!reg(&api.msgStr, "objc_msgSend") ||
			!reg(&api.msgCGImageRect, "objc_msgSend") ||
			!reg(&api.msgIntPtr, "objc_msgSend") ||
			!reg(&api.msgUint0, "objc_msgSend") ||
			!reg(&api.msgGetBytes, "objc_msgSend") ||
			!reg(&api.msgVoid0, "objc_msgSend") {
			return
		}
		api.nsStringCls = objcGetClass("NSString")
		api.nsWorkspaceCls = objcGetClass("NSWorkspace")
		api.nsBitmapCls = objcGetClass("NSBitmapImageRep")
		api.nsDictCls = objcGetClass("NSDictionary")
		api.selStringWithUTF8 = selRegisterName("stringWithUTF8String:")
		api.selSharedWorkspace = selRegisterName("sharedWorkspace")
		api.selIconForFile = selRegisterName("iconForFile:")
		api.selCGImageForRect = selRegisterName("CGImageForProposedRect:context:hints:")
		api.selAlloc = selRegisterName("alloc")
		api.selInitWithCGImage = selRegisterName("initWithCGImage:")
		api.selRelease = selRegisterName("release")
		api.selDictionary = selRegisterName("dictionary")
		api.selRepUsingType = selRegisterName("representationUsingType:properties:")
		api.selGetBytesLength = selRegisterName("getBytes:length:")
		api.selLength = selRegisterName("length")
		if api.nsStringCls == 0 || api.nsWorkspaceCls == 0 || api.nsBitmapCls == 0 || api.nsDictCls == 0 {
			return
		}
		darwinIconAPIVal = &api
	})
	return darwinIconAPIVal
}

// darwinWorkspaceIconPNG asks NSWorkspace for a 64x64 rendered icon of path
// (handling JPEG2000 .icns, Assets.car catalogs, and legacy icon formats) and
// encodes it as PNG. Every objc_msgSend call uses only pointer/integer args.
func darwinWorkspaceIconPNG(path string) ([]byte, bool) {
	if _, err := os.Stat(path); err != nil {
		return nil, false
	}
	api := loadDarwinIconAPI()
	if api == nil {
		return nil, false
	}
	// objc_autoreleasePoolPush/Pop are thread-local and must stay on one OS thread.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	pool := api.poolPush()
	defer api.poolPop(pool)

	ws := api.msgPtr0(api.nsWorkspaceCls, api.selSharedWorkspace)
	if ws == 0 {
		return nil, false
	}
	nsPath := api.msgStr(api.nsStringCls, api.selStringWithUTF8, path)
	if nsPath == 0 {
		return nil, false
	}
	nsImg := api.msgPtr1(ws, api.selIconForFile, nsPath)
	if nsImg == 0 {
		return nil, false
	}
	rect := [4]float64{0, 0, 64, 64}
	cgImg := api.msgCGImageRect(nsImg, api.selCGImageForRect, &rect, 0, 0)
	if cgImg == 0 {
		return nil, false
	}
	allocRep := api.msgPtr0(api.nsBitmapCls, api.selAlloc)
	if allocRep == 0 {
		return nil, false
	}
	bitmapRep := api.msgPtr1(allocRep, api.selInitWithCGImage, cgImg)
	if bitmapRep == 0 {
		return nil, false
	}
	defer api.msgVoid0(bitmapRep, api.selRelease)

	emptyDict := api.msgPtr0(api.nsDictCls, api.selDictionary)
	const nsBitmapImageFileTypePNG = 4
	pngData := api.msgIntPtr(bitmapRep, api.selRepUsingType, nsBitmapImageFileTypePNG, emptyDict)
	if pngData == 0 {
		return nil, false
	}
	n := api.msgUint0(pngData, api.selLength)
	if n == 0 || n > maxIconFileBytes {
		return nil, false
	}
	out := make([]byte, n)
	api.msgGetBytes(pngData, api.selGetBytesLength, &out[0], n)
	return out, true
}

func appBundlePath(pkg inventory.SystemPackage) string {
	for _, art := range pkg.Artifacts {
		if strings.HasSuffix(strings.ToLower(art), ".app") {
			return art
		}
	}
	if strings.HasSuffix(strings.ToLower(pkg.Path), ".app") {
		return pkg.Path
	}
	return ""
}
