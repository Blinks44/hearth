package ui

import (
	"math"
	"runtime"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/locales"
)

func TestRegisterFonts(t *testing.T) {
	if err := RegisterFonts(); err != nil {
		t.Fatal(err)
	}
	registered := map[string]bool{}
	for _, f := range ui.FontFamilies() {
		if f.Registered {
			registered[f.Name] = true
		}
	}
	for _, family := range []string{FontSans, FontMono} {
		if !registered[family] {
			t.Errorf("font family %q is not registered", family)
		}
	}
}

func TestTheme(t *testing.T) {
	for _, base := range []*ui.Theme{ui.LightTheme(), ui.DarkTheme()} {
		got := Theme(base)
		if got.Accent != s.Hex("#E5582B") {
			t.Errorf("dark=%v: accent = %v, want #E5582B", base.Dark, got.Accent)
		}
		if got.Dark != base.Dark {
			t.Errorf("dark=%v: theme lost the base's appearance", base.Dark)
		}
		if got.FontSize != baseControlFontSize {
			t.Errorf("dark=%v: fontSize = %v, want %v", base.Dark, got.FontSize, baseControlFontSize)
		}
		if got.Radius != 8 {
			t.Errorf("dark=%v: radius = %v, want 8", base.Dark, got.Radius)
		}
		if got.Font != FontSans {
			t.Errorf("dark=%v: font = %q, want %q", base.Dark, got.Font, FontSans)
		}
		if got.Background == got.Text {
			t.Errorf("dark=%v: background and text are the same color", base.Dark)
		}
	}
	scaled := ui.LightTheme()
	scaled.FontSize *= 1.2
	if got := Theme(scaled); got.FontSize < baseControlFontSize*1.19 || got.FontSize > baseControlFontSize*1.21 {
		t.Errorf("scaled fontSize = %v, want ~%v", got.FontSize, baseControlFontSize*1.2)
	}
	if light, dark := Theme(ui.LightTheme()), Theme(ui.DarkTheme()); light.Background == dark.Background {
		t.Error("light and dark themes share a background")
	}
}

func TestButtonTextVerticalCentering(t *testing.T) {
	if err := RegisterFonts(); err != nil {
		t.Fatal(err)
	}
	for _, scale := range []float32{1, 2} {
		for _, yOff := range []float32{20, 20.49} {
			tt := ui.NewTester(func() {
				c := ui.Current()
				c.SetTheme(Theme(c.Theme()))
				ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Palette.Background)).Children(func() {
					ui.Box().Style(s.Height(yOff))
					ui.Row().Style(s.Padding(0, 20)).Children(func() {
						ui.Button("Отмена").Key("cancel").Style(s.Height(controlHeight))
					})
				})
			}, 240, 100)
			tt.SetScale(scale)
			tt.Frame()

			btn, ok := tt.AccessByRole(ui.RoleButton, "Отмена")
			if !ok {
				t.Fatalf("scale=%v y=%v: button not found", scale, yOff)
			}
			if math.Abs(float64(btn.Bounds.H-controlHeight)) > 0.01 {
				t.Fatalf("scale=%v y=%v: button height = %v, want %v", scale, yOff, btn.Bounds.H, controlHeight)
			}

			img := tt.Image()
			x0 := int(math.Round(float64(btn.Bounds.X * scale)))
			y0 := int(math.Round(float64(btn.Bounds.Y * scale)))
			x1 := int(math.Round(float64((btn.Bounds.X + btn.Bounds.W) * scale)))
			y1 := int(math.Round(float64((btn.Bounds.Y + btn.Bounds.H) * scale)))
			inset := int(math.Round(float64(scale))) + 1

			minY, maxY := y1, y0-1
			for y := y0 + inset; y < y1-inset; y++ {
				for x := x0 + inset; x < x1-inset; x++ {
					p := img.RGBAAt(x, y)
					if p.R < 200 && p.G < 200 && p.B < 200 {
						if y < minY {
							minY = y
						}
						if y > maxY {
							maxY = y
						}
					}
				}
			}
			if minY > maxY {
				t.Fatalf("scale=%v y=%v: no rendered label ink found inside button bounds %+v", scale, yOff, btn.Bounds)
			}
			topGap := minY - y0
			botGap := (y1 - 1) - maxY
			diff := topGap - botGap
			if diff < 0 {
				diff = -diff
			}
			maxDiff := int(scale)
			if runtime.GOOS == "darwin" {
				maxDiff = 1
			}
			if diff > maxDiff {
				t.Errorf("scale=%v y=%v: label vertically off-center: topGap=%dpx botGap=%dpx (diff=%dpx, max=%dpx)",
					scale, yOff, topGap, botGap, diff, maxDiff)
			}
		}
	}
}

func TestStandardButtonHeights(t *testing.T) {
	t.Run("overview copy-report header button", func(t *testing.T) {
		a := NewApp()
		a.Home = home
		a.Snapshot = &inventory.Snapshot{}
		tt := ui.NewTester(a.View, 1280, 820)
		btn, ok := tt.AccessByRole(ui.RoleButton, locales.CopyReport())
		if !ok {
			t.Fatalf("missing %q button on overview", locales.CopyReport())
		}
		if btn.Bounds.H != controlHeight {
			t.Errorf("overview %q height = %v, want %v", locales.CopyReport(), btn.Bounds.H, controlHeight)
		}
	})

	t.Run("global instructions PrimaryButton and sibling Button match controlHeight", func(t *testing.T) {
		a := NewApp()
		a.Home = home
		a.BuildPlan = func(func(sysenv.Env, ops.Terminal) (ops.Plan, error), func(ops.Plan, error)) {}
		a.Snapshot = &inventory.Snapshot{
			Agents: []inventory.Agent{{
				ID:  "codex",
				Dir: home + "/.codex",
				Instructions: &inventory.GlobalInstructions{
					State:  "shared",
					Shared: inventory.InstructionFile{Path: home + "/.agents/AGENTS.md", Exists: true},
					Native: inventory.InstructionFile{Path: home + "/.codex/AGENTS.md", Exists: true},
				},
			}},
		}
		a.router.Push(agentPath("codex"))
		tt := ui.NewTester(a.View, 1280, 820)
		connect, okC := tt.AccessByRole(ui.RoleButton, locales.GlobalInstructionsConnect())
		compare, okM := tt.AccessByRole(ui.RoleButton, locales.GlobalInstructionsCompare())
		if !okC || !okM {
			t.Fatalf("missing global instructions buttons: connect=%v compare=%v", okC, okM)
		}
		if connect.Bounds.H != controlHeight || compare.Bounds.H != controlHeight {
			t.Errorf("global instructions heights: connect=%v compare=%v, want %v",
				connect.Bounds.H, compare.Bounds.H, controlHeight)
		}
	})
}
