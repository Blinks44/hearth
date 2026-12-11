//go:build darwin

package sysenv

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sync"
	"time"

	"github.com/ebitengine/purego"
)

const kCFStringEncodingUTF8 uint32 = 0x08000100

type darwinSpotlightAPI struct {
	copyExclusionList     func() uintptr
	setExclusion          func(path uintptr, excluded uint8) int32
	cfGetTypeID           func(cf uintptr) uintptr
	cfArrayGetTypeID      func() uintptr
	cfArrayGetCount       func(arr uintptr) int64
	cfArrayGetValueAtIdx  func(arr uintptr, idx int64) uintptr
	cfStringGetTypeID     func() uintptr
	cfStringGetLength     func(str uintptr) int64
	cfStringGetMaxSize    func(length int64, encoding uint32) int64
	cfStringGetCString    func(str uintptr, buf *byte, bufSize int64, encoding uint32) uint8
	cfStringCreateCString func(alloc uintptr, cStr *byte, encoding uint32) uintptr
	cfRelease             func(cf uintptr)
}

var (
	spotlightAPIOnce sync.Once
	spotlightAPIVal  *darwinSpotlightAPI
)

func loadSpotlightAPI() *darwinSpotlightAPI {
	spotlightAPIOnce.Do(func() {
		cs, err := purego.Dlopen("/System/Library/Frameworks/CoreServices.framework/CoreServices", purego.RTLD_NOW|purego.RTLD_LOCAL)
		if err != nil {
			return
		}
		cf, err := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_NOW|purego.RTLD_LOCAL)
		if err != nil {
			return
		}
		var api darwinSpotlightAPI
		if !registerSpotlightSym(&api.copyExclusionList, cs, "_MDCopyExclusionList") ||
			!registerSpotlightSym(&api.setExclusion, cs, "_MDSetExclusion") ||
			!registerSpotlightSym(&api.cfGetTypeID, cf, "CFGetTypeID") ||
			!registerSpotlightSym(&api.cfArrayGetTypeID, cf, "CFArrayGetTypeID") ||
			!registerSpotlightSym(&api.cfArrayGetCount, cf, "CFArrayGetCount") ||
			!registerSpotlightSym(&api.cfArrayGetValueAtIdx, cf, "CFArrayGetValueAtIndex") ||
			!registerSpotlightSym(&api.cfStringGetTypeID, cf, "CFStringGetTypeID") ||
			!registerSpotlightSym(&api.cfStringGetLength, cf, "CFStringGetLength") ||
			!registerSpotlightSym(&api.cfStringGetMaxSize, cf, "CFStringGetMaximumSizeForEncoding") ||
			!registerSpotlightSym(&api.cfStringGetCString, cf, "CFStringGetCString") ||
			!registerSpotlightSym(&api.cfStringCreateCString, cf, "CFStringCreateWithCString") ||
			!registerSpotlightSym(&api.cfRelease, cf, "CFRelease") {
			return
		}
		spotlightAPIVal = &api
	})
	return spotlightAPIVal
}

func registerSpotlightSym(fptr any, lib uintptr, name string) bool {
	sym, err := purego.Dlsym(lib, name)
	if err != nil {
		return false
	}
	purego.RegisterFunc(fptr, sym)
	return true
}

// SpotlightAvailable reports whether macOS Spotlight Search Privacy exclusions
// can be queried and updated directly through CoreServices.
func SpotlightAvailable() bool {
	return loadSpotlightAPI() != nil
}

// SpotlightExclusions returns the absolute paths currently excluded from
// macOS Spotlight Search Privacy.
func SpotlightExclusions() ([]string, error) {
	api := loadSpotlightAPI()
	if api == nil {
		return nil, ErrSpotlightUnavailable
	}
	var list uintptr
	for attempt := 1; attempt <= 3; attempt++ {
		if list = api.copyExclusionList(); list != 0 {
			break
		}
		if attempt < 3 {
			time.Sleep(time.Duration(attempt) * 100 * time.Millisecond)
		}
	}
	if list == 0 {
		return nil, fmt.Errorf("spotlight exclusions: _MDCopyExclusionList returned NULL")
	}
	defer api.cfRelease(list)

	if api.cfGetTypeID(list) != api.cfArrayGetTypeID() {
		return nil, fmt.Errorf("spotlight exclusions: unexpected CFTypeRef")
	}
	strTypeID := api.cfStringGetTypeID()
	n := api.cfArrayGetCount(list)
	out := make([]string, 0, n)
	for i := range n {
		item := api.cfArrayGetValueAtIdx(list, i)
		if item == 0 || api.cfGetTypeID(item) != strTypeID {
			continue
		}
		if s, ok := api.cfStringToGo(item); ok && s != "" {
			out = append(out, filepath.Clean(s))
		}
	}
	return out, nil
}

// SetSpotlightExclusion adds (excluded=true) or removes (excluded=false) dir
// in macOS Spotlight Search Privacy, resolving symlinks and reading the list
// back to verify the change succeeded without dropping unrelated entries.
func SetSpotlightExclusion(dir string, excluded bool) error {
	api := loadSpotlightAPI()
	if api == nil {
		return ErrSpotlightUnavailable
	}
	resolved, err := resolveSpotlightDir(dir, excluded)
	if err != nil {
		return err
	}
	before, err := SpotlightExclusions()
	if err != nil {
		return err
	}
	presentBefore := containsSpotlightExact(before, resolved)
	if excluded == presentBefore {
		return nil
	}

	cstr := append([]byte(resolved), 0)
	cfPath := api.cfStringCreateCString(0, &cstr[0], kCFStringEncodingUTF8)
	runtime.KeepAlive(cstr)
	if cfPath == 0 {
		return fmt.Errorf("spotlight exclude %s: failed to allocate CFString", resolved)
	}
	defer api.cfRelease(cfPath)

	var flag uint8
	if excluded {
		flag = 1
	}
	if status := api.setExclusion(cfPath, flag); status != 0 {
		return fmt.Errorf("spotlight exclude %s: _MDSetExclusion returned %d", resolved, status)
	}

	// Read back and verify the requested change took effect and no unrelated
	// entries disappeared.
	var after []string
	var ok bool
	for attempt := 1; attempt <= 3; attempt++ {
		after, err = SpotlightExclusions()
		if err == nil && containsSpotlightExact(after, resolved) == excluded {
			ok = true
			break
		}
		if attempt < 3 {
			time.Sleep(time.Duration(attempt) * 100 * time.Millisecond)
		}
	}
	if err != nil {
		return fmt.Errorf("spotlight verify %s: %w", resolved, err)
	}
	if !ok {
		return fmt.Errorf("spotlight verify %s: exclusion state did not update", resolved)
	}
	for _, prev := range before {
		if sameSpotlightPath(prev, resolved) {
			continue
		}
		if !containsSpotlightExact(after, prev) {
			return fmt.Errorf("spotlight verify %s: unrelated exclusion %q was dropped", resolved, prev)
		}
	}
	return nil
}

func resolveSpotlightDir(dir string, checkForbidden bool) (string, error) {
	clean := cleanSpotlightPath(dir)
	if clean == "" || !filepath.IsAbs(clean) {
		return "", fmt.Errorf("spotlight path must be an absolute directory: %q", dir)
	}
	linfo, err := os.Lstat(clean)
	if err != nil {
		return "", fmt.Errorf("spotlight path %s: %w", clean, err)
	}
	if linfo.Mode()&os.ModeSymlink != 0 {
		return "", fmt.Errorf("spotlight path %s: final component must not be a symlink", clean)
	}
	if !linfo.IsDir() {
		return "", fmt.Errorf("spotlight path %s: not a directory", clean)
	}
	resolved, err := filepath.EvalSymlinks(clean)
	if err != nil {
		return "", fmt.Errorf("spotlight resolve %s: %w", clean, err)
	}
	resolved = filepath.Clean(resolved)
	if checkForbidden {
		home, _ := os.UserHomeDir()
		if IsForbiddenSpotlightRoot(resolved, home) {
			return "", fmt.Errorf("spotlight path %s: refusing to exclude system or top-level user folder", resolved)
		}
	}
	return resolved, nil
}

func containsSpotlightExact(list []string, path string) bool {
	return slices.ContainsFunc(list, func(entry string) bool {
		return sameSpotlightPath(entry, path)
	})
}

func (api *darwinSpotlightAPI) cfStringToGo(cfStr uintptr) (string, bool) {
	length := api.cfStringGetLength(cfStr)
	if length <= 0 {
		return "", true
	}
	maxSize := api.cfStringGetMaxSize(length, kCFStringEncodingUTF8) + 1
	if maxSize <= 1 {
		return "", false
	}
	buf := make([]byte, maxSize)
	ok := api.cfStringGetCString(cfStr, &buf[0], maxSize, kCFStringEncodingUTF8)
	runtime.KeepAlive(buf)
	if ok == 0 {
		return "", false
	}
	if i := bytes.IndexByte(buf, 0); i >= 0 {
		buf = buf[:i]
	}
	return string(buf), true
}
