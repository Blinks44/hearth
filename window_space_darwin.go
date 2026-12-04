//go:build darwin

package main

import (
	"sync"

	"github.com/ebitengine/purego"
	"github.com/egoist/mygo"
)

const supportsWindowMoveToActiveSpace = true

type darwinWindowSpaceAPI struct {
	msgGet         func(id, sel uintptr) uintptr
	msgSet         func(id, sel, val uintptr)
	selGetBehavior uintptr
	selSetBehavior uintptr
}

var (
	darwinWindowSpaceOnce sync.Once
	darwinWindowSpaceVal  *darwinWindowSpaceAPI
)

func loadDarwinWindowSpaceAPI() *darwinWindowSpaceAPI {
	darwinWindowSpaceOnce.Do(func() {
		objc, err := purego.Dlopen("/usr/lib/libobjc.A.dylib", purego.RTLD_NOW|purego.RTLD_LOCAL)
		if err != nil {
			return
		}
		var (
			api             darwinWindowSpaceAPI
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
		if !reg(&selRegisterName, "sel_registerName") ||
			!reg(&api.msgGet, "objc_msgSend") ||
			!reg(&api.msgSet, "objc_msgSend") {
			return
		}
		api.selGetBehavior = selRegisterName("collectionBehavior")
		api.selSetBehavior = selRegisterName("setCollectionBehavior:")
		if api.selGetBehavior == 0 || api.selSetBehavior == 0 {
			return
		}
		darwinWindowSpaceVal = &api
	})
	return darwinWindowSpaceVal
}

// setWindowMoveToActiveSpace toggles NSWindowCollectionBehaviorMoveToActiveSpace
// on the window's NSWindow so reopening a hidden window places it on the active
// macOS Space instead of switching back to the Space where it was hidden.
func setWindowMoveToActiveSpace(win *mygo.Window, move bool) {
	if win == nil {
		return
	}
	api := loadDarwinWindowSpaceAPI()
	if api == nil {
		return
	}
	mygo.RunOnMain(func() {
		nsWin := win.NativeHandle()
		if nsWin == 0 {
			return
		}
		cur := api.msgGet(nsWin, api.selGetBehavior)
		if next, changed := applyMoveToActiveSpace(cur, move); changed {
			api.msgSet(nsWin, api.selSetBehavior, next)
		}
	})
}
