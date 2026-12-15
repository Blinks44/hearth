package ui

import (
	"bytes"
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/locales"
)

func TestWelcome(t *testing.T) {
	for _, tc := range []struct {
		lang         string
		w, h         int
		dark, reduce bool
	}{
		{"en", 1280, 820, false, false},
		{"ru", 1280, 820, true, false},
		{"ru", 1000, 680, true, true},
		{"ru", 920, 680, false, false},
		{"de", 1000, 680, false, true},
		{"es", 1000, 680, false, true},
		{"fr", 1000, 680, false, true},
		{"zh-Hans", 1000, 680, false, true},
	} {
		t.Run(fmt.Sprintf("%s-%d", tc.lang, tc.w), func(t *testing.T) {
			i18n.SetLocaleFunc(func() string { return tc.lang })
			t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
			a := NewApp()
			a.Snapshot = calmSnapshot()
			a.StartWelcome()
			done := 0
			a.OnWelcomeDone = func() { done++ }
			tt := ui.NewTesterWith(a.View, float32(tc.w), float32(tc.h), ui.TesterOptions{Dark: tc.dark, Preferences: ui.Preferences{ReduceMotion: tc.reduce}})
			for step := 1; step <= tourEnd; step++ {
				tt.Advance(1500 * time.Millisecond)
				_, title, body := a.tourCopy(step)
				hasTexts(t, tt, title, body)
				screenshot(t, tt, fmt.Sprintf("tour-%s-%d-%d", tc.lang, tc.w, step))
				label := locales.Next()
				switch step {
				case 1:
					label = locales.TourStart()
				case tourEnd:
					label = locales.TrayOpenHearth()
				}
				r, ok := tt.Find(label)
				if !ok || r.Y+r.H > float32(tc.h) || r.X+r.W > float32(tc.w) {
					t.Fatalf("step %d: button %q outside window: %+v", step, label, r)
				}
				if err := tt.Click(label); err != nil {
					t.Fatal(err)
				}
			}
			if done != 1 || a.welcomeStep != 0 {
				t.Fatal("tour did not finish once")
			}
		})
	}
}

func TestWelcomeDuringScanAndQuickSetup(t *testing.T) {
	a := NewApp()
	a.Scanning = true
	a.TrayEnabled = true
	a.ThemeMode = "system"
	saved := 0
	a.OnSettings = func() { saved++ }
	a.StartWelcome()
	tt := ui.NewTester(a.View, 1280, 820)
	tt.Key(0, ui.KeyRight)
	if a.welcomeStep != 2 {
		t.Fatal("right key did not advance to step 2")
	}
	tt.Key(0, ui.KeyLeft)
	if a.welcomeStep != 1 {
		t.Fatal("left key did not return to step 1")
	}
	if err := tt.Click(locales.OnboardingSkip()); err != nil {
		t.Fatal(err)
	}
	if a.welcomeStep != tourEnd {
		t.Fatalf("skip jumped to step %d, want %d", a.welcomeStep, tourEnd)
	}
	tt.Advance(time.Second)
	hasTexts(t, tt, locales.TourWaitingText())

	// Live Quick Setup: switch theme to dark right inside the onboarding step.
	if err := tt.Click(locales.SettingsDark()); err != nil {
		t.Fatal(err)
	}
	if a.ThemeMode != "dark" {
		t.Fatalf("theme mode = %q, want dark", a.ThemeMode)
	}

	// Toggle Hearth MCP live.
	prevMCP := a.HearthMCP.IsEnabled()
	mcpLbl := locales.McpEnabledLabel()
	if !prevMCP {
		mcpLbl = locales.McpDisabledLabel()
	}
	if err := tt.Click(mcpLbl); err != nil {
		t.Fatal(err)
	}
	if a.HearthMCP.IsEnabled() == prevMCP {
		t.Fatal("Hearth MCP toggle did not flip state")
	}

	// Enter opens Hearth even while discovery is still running.
	tt.Key(0, ui.KeyEnter)
	if a.welcomeStep != 0 || !a.Scanning {
		t.Fatal("scan must not block opening Hearth")
	}

	// Replay from Settings -> General -> Hearth tour.
	a.OpenSettings()
	tt.Advance(time.Second)
	if err := tt.Click(locales.TourStart()); err != nil {
		t.Fatal(err)
	}
	if a.welcomeStep != 1 {
		t.Fatal("replay did not open step 1")
	}
	if err := tt.Click(locales.OnboardingSkip()); err != nil {
		t.Fatal(err)
	}
	a.Snapshot = calmSnapshot()
	a.Scanning = false
	a.NotifyAll()
	tt.Frame()
	tt.Advance(time.Second)
	hasTexts(t, tt, locales.TourResults(), locales.TourFoundTools(1))
	if tt.HasText(locales.TourWaitingText()) {
		t.Fatal("scan results still show the loading message")
	}

	// Clicking a discovered section card finishes onboarding and navigates there.
	if err := tt.Click(locales.DatabasesTitle()); err != nil {
		t.Fatal(err)
	}
	if a.welcomeStep != 0 || a.router.Path() != databasesPage {
		t.Fatalf("clicked databases card: step=%d path=%q", a.welcomeStep, a.router.Path())
	}

	// Esc closes onboarding immediately.
	a.StartWelcome()
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	if a.welcomeStep != 0 {
		t.Fatal("escape did not close onboarding")
	}
}

func TestWelcomeOrbitStaysPutOnPointerEntry(t *testing.T) {
	a := NewApp()
	a.StartWelcome()
	tt := ui.NewTester(a.View, 1280, 820)
	tt.SetReduceMotion(true)
	tt.Advance(2 * time.Second)
	tt.MoveTo(ui.Point{X: 150, Y: 350})
	before := bytes.Clone(tt.Image().Pix)
	for _, x := range []float32{200, 150} {
		tt.MoveTo(ui.Point{X: x, Y: 350})
		if !bytes.Equal(before, tt.Image().Pix) {
			t.Fatalf("pointer at x=%v shifted the illustration", x)
		}
	}
}
