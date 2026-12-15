package ui

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/locales"
)

func TestDialogAppearance(t *testing.T) {
	for _, tc := range []struct {
		name   string
		reduce bool
	}{
		{name: "normal"},
		{name: "reduced motion", reduce: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := searchApp()
			tt := ui.NewTesterWith(a.View, 1280, 820, ui.TesterOptions{
				Preferences: ui.Preferences{ReduceMotion: tc.reduce},
			})
			pixel := func() uint8 { return tt.Image().RGBAAt(1260, 800).R }
			clear := pixel()
			for range 2 {
				tt.Key(ui.Cmd, ui.KeyK)
				tt.Type("node")
				if a.search.query != "node" {
					t.Fatal("search did not receive input while appearing")
				}
				tt.Advance(30 * time.Millisecond)
				mid := pixel()
				screenshot(t, tt, "dialog-mid")
				tt.Advance(150 * time.Millisecond)
				shown := pixel()
				screenshot(t, tt, "dialog-shown")
				if clear <= mid || mid <= shown {
					t.Fatalf("expected gradual dimming: %d → %d → %d", clear, mid, shown)
				}
				tt.Key(ui.Cmd, ui.KeyK)
				tt.Advance(30 * time.Millisecond)
				mid = pixel()
				tt.Advance(100 * time.Millisecond)
				if shown >= mid || mid >= pixel() || pixel() != clear {
					t.Fatalf("expected gradual dismissal: %d → %d → %d", shown, mid, pixel())
				}
			}
		})
	}
}

func TestUnifiedDialogChromeAndCloseButtons(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("read internal/ui dir: %v", err)
	}
	dialogCall := regexp.MustCompile(`\bdialogBase\(`)
	styleCall := regexp.MustCompile(`\bstyle(DB)?Dialog(Panel)?\(`)
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || filepath.Ext(name) != ".go" || strings.HasSuffix(name, "_test.go") || name == "dialog.go" {
			continue
		}
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		nDialogs := len(dialogCall.FindAll(data, -1))
		nStyled := len(styleCall.FindAll(data, -1))
		if nDialogs > 0 && nStyled < nDialogs {
			t.Errorf("%s has %d dialogBase(...) calls but only %d styleDialogPanel/styleDBDialog calls", name, nDialogs, nStyled)
		}
	}

	// Verify unified header close button works on dialogs such as Licenses and Add to PATH.
	a := NewApp()
	a.Home = home
	a.router.Push("/settings")
	a.licensesOpen = true
	tt := ui.NewTester(a.View, 1280, 820)
	a.NotifyAll()
	tt.Frame()
	if err := tt.Click(locales.OpClose()); err != nil {
		t.Fatalf("click unified close button on licenses modal: %v", err)
	}
	tt.Frame()
	if a.licensesOpen {
		t.Fatal("expected licenses modal to close when clicking unified header close button")
	}

	a.router.Push(pathPage)
	a.pathAddOpen = true
	a.NotifyAll()
	tt.Frame()
	if err := tt.Click(locales.OpClose()); err != nil {
		t.Fatalf("click unified close button on PATH add modal: %v", err)
	}
	tt.Frame()
	if a.pathAddOpen {
		t.Fatal("expected PATH add modal to close when clicking unified header close button")
	}
}
