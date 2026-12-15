package ui

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestMenuIconsExist(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("read internal/ui dir: %v", err)
	}
	re := regexp.MustCompile(`menuIcon\("([^"]+)"\)`)
	seen := map[string]bool{}
	for _, e := range entries {
		if e.IsDir() || filepath.Ext(e.Name()) != ".go" {
			continue
		}
		data, err := os.ReadFile(e.Name())
		if err != nil {
			t.Fatalf("read %s: %v", e.Name(), err)
		}
		for _, m := range re.FindAllSubmatch(data, -1) {
			name := string(m[1])
			if seen[name] {
				continue
			}
			seen[name] = true
			if ic := menuIcon(name); ic == nil {
				t.Errorf("%s references unknown Lucide icon %q in menuIcon()", e.Name(), name)
			}
		}
	}
	// Also verify dynamic icon names used by helper switches.
	for _, name := range []string{"play", "square", "pause", "refresh-cw", "download", "trash-2", "star", "star-filled", "chevron-down", "chevron-up"} {
		if ic := menuIcon(name); ic == nil {
			t.Errorf("dynamic menu icon %q failed to load", name)
		}
	}
	if len(seen) == 0 {
		t.Fatal("expected at least one menuIcon(...) call in internal/ui")
	}
}

func TestStyledSelectChoosesOption(t *testing.T) {
	selected := ui.NewSignal("Alpha")
	changes := 0
	options := []string{"Alpha", "Beta", "Gamma"}

	tt := ui.NewTester(func() {
		c := ui.Current()
		c.SetMenuPresentation(ui.PopoverMenus)
		styledSelect(selected, options).Label("Demo").OnChange(func() {
			changes++
		})
	}, 600, 400)

	if err := tt.Click("Demo"); err != nil {
		t.Fatalf("open Demo select: %v", err)
	}
	if err := tt.Click("Gamma"); err != nil {
		t.Fatalf("click Gamma option: %v", err)
	}
	if got := selected.Get(); got != "Gamma" {
		t.Fatalf("selected = %q, want Gamma", got)
	}
	if changes != 1 {
		t.Fatalf("changes = %d, want 1", changes)
	}
}

func TestRowMenuAndContextMenuChooseItems(t *testing.T) {
	var picked []string
	build := func(m *ui.Menu) {
		m.Item("Copy").Icon(menuIcon("copy")).OnClick(func() {
			picked = append(picked, "copy")
		})
		m.Separator()
		dangerItem(m.Item("Delete").Icon(menuIcon("trash-2"))).OnClick(func() {
			picked = append(picked, "delete")
		})
	}

	tt := ui.NewTester(func() {
		c := ui.Current()
		c.SetMenuPresentation(ui.PopoverMenus)
		ui.Row().Style(s.Gap(8)).Children(func() {
			target := ui.ButtonBase().Key("ctx-target").Label("Target Row").Style(s.Padding(6, 10))
			target.Children(func() { ui.Text("Target Row") })
			contextMenu(target, build)
			rowMenu(iconButton("ellipsis", "More"), build)
		})
	}, 600, 400)

	if err := tt.Click("More"); err != nil {
		t.Fatalf("click More: %v", err)
	}
	if got := drawnMenuItems(tt); !slices.Equal(got, []string{"Copy", "-", "Delete"}) {
		t.Fatalf("rowMenu items = %v, want [Copy - Delete]", got)
	}
	if err := chooseDrawnMenuItem(tt, "Delete"); err != nil {
		t.Fatalf("choose Delete from rowMenu: %v", err)
	}

	if err := tt.RightClick("Target Row"); err != nil {
		t.Fatalf("right-click Target Row: %v", err)
	}
	if err := chooseDrawnMenuItem(tt, "Copy"); err != nil {
		t.Fatalf("choose Copy from contextMenu: %v", err)
	}

	if !slices.Equal(picked, []string{"delete", "copy"}) {
		t.Fatalf("picked = %v, want [delete copy]", picked)
	}
}

func TestMenusPreserveTransparentRootAndDangerHover(t *testing.T) {
	build := func(m *ui.Menu) {
		m.Item("Copy").Icon(menuIcon("copy"))
		m.Separator()
		dangerItem(m.Item("Delete").Icon(menuIcon("trash-2")))
	}

	for _, dark := range []bool{false, true} {
		mode := "light"
		baseTheme := ui.LightTheme()
		if dark {
			mode = "dark"
			baseTheme = ui.DarkTheme()
		}
		t.Run(mode, func(t *testing.T) {
			tt := ui.NewTesterWith(func() {
				c := ui.Current()
				c.SetTheme(Theme(c.Theme()))
				c.SetMenuPresentation(ui.PopoverMenus)
				vibrant := c.Vibrancy()
				c.Root().Style(s.When(vibrant.Get, s.Background(s.Transparent)))
				ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Stretch)).Children(func() {
					ui.Column().Style(s.Width(200), s.NoShrink(true))
					ui.Column().Style(s.Grow(1), s.Padding(16), s.Background(s.Palette.Background)).Children(func() {
						target := ui.ButtonBase().Key("ctx").Label("Row").Style(s.Padding(6, 10))
						target.Children(func() { ui.Text("Row") })
						contextMenu(target, build)
						rowMenu(iconButton("ellipsis", "More"), build)
					})
				})
			}, 600, 400, ui.TesterOptions{Dark: dark})
			tt.SetVibrancy(true)

			// Closed state: sidebar pixels must stay transparent (alpha 0) for vibrancy.
			px := tt.Image().RGBAAt(40, 200)
			if px.A != 0 {
				t.Fatalf("sidebar backdrop alpha with closed menus = %d (rgba=%v), want 0", px.A, px)
			}

			// Open rowMenu and move highlight onto "Copy" via keyboard.
			if err := tt.Click("More"); err != nil {
				t.Fatalf("open More menu: %v", err)
			}
			tt.Key(0, ui.KeyDown)
			tt.Advance(170 * time.Millisecond)

			px = tt.Image().RGBAAt(40, 200)
			if px.A != 0 {
				t.Fatalf("sidebar backdrop alpha with open rowMenu = %d (rgba=%v), want 0", px.A, px)
			}

			themed := Theme(baseTheme)
			pal := Colors(themed)
			wantNeutral := themed.Resolve(colorMenuHoverBg)
			copyBox, ok := tt.Find("Copy")
			if !ok {
				t.Fatal("Copy menu item not found while open")
			}
			img := tt.Image()
			hiPx := img.RGBAAt(int(copyBox.X)+2, int(copyBox.Y)+int(copyBox.H/2))
			if hiPx.R != wantNeutral.R || hiPx.G != wantNeutral.G || hiPx.B != wantNeutral.B {
				t.Fatalf("highlighted Copy pixel = %v, want neutral %v", hiPx, wantNeutral)
			}

			// Before highlighting Delete, its Danger() label/icon must render red.
			delBox, ok := tt.Find("Delete")
			if !ok {
				t.Fatal("Delete menu item not found while open")
			}
			foundRed := false
			for y := int(delBox.Y); y < int(delBox.Y+delBox.H); y++ {
				for x := int(delBox.X); x < int(delBox.X+delBox.W); x++ {
					p := img.RGBAAt(x, y)
					if int(p.R)-int(p.G) > 60 && int(p.R)-int(p.B) > 60 {
						foundRed = true
						break
					}
				}
				if foundRed {
					break
				}
			}
			if !foundRed {
				t.Fatalf("Delete row has no red text/icon pixels (box=%v)", delBox)
			}

			// Move highlight down to destructive "Delete" item: background must use
			// Hearth's neutral menu hover highlight.
			tt.Key(0, ui.KeyDown)
			tt.Advance(50 * time.Millisecond)

			img = tt.Image()
			delBg := img.RGBAAt(int(delBox.X)+2, int(delBox.Y)+int(delBox.H/2))
			_ = pal
			if delBg.R != wantNeutral.R || delBg.G != wantNeutral.G || delBg.B != wantNeutral.B {
				t.Fatalf("highlighted Delete background pixel = %v, want neutral highlight %v", delBg, wantNeutral)
			}
		})
	}
}

func TestDangerMenuItemsUseHelper(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("read internal/ui dir: %v", err)
	}
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || filepath.Ext(name) != ".go" || name == "menu.go" || name == "menu_test.go" {
			continue
		}
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		if regexp.MustCompile(`\.Danger\(\)`).Match(data) {
			t.Errorf("%s calls .Danger() directly; wrap with dangerItem(...) so hover uses DangerSoft", name)
		}
	}
}

func TestNoRawUISelectOutsideMenuHelpers(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("read internal/ui dir: %v", err)
	}
	re := regexp.MustCompile(`\bui\.Select\(`)
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || filepath.Ext(name) != ".go" || name == "menu.go" || filepath.Base(name) == "menu_test.go" {
			continue
		}
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		if re.Match(data) {
			t.Errorf("%s calls ui.Select(...) directly; use styledSelect(...) for unified popover chrome and hover", name)
		}
	}
}

func TestMenuHoverBgTokens(t *testing.T) {
	light := Theme(ui.LightTheme())
	if got, want := light.Resolve(colorMenuHoverBg), Colors(light).Subtle; got != want {
		t.Fatalf("light menuHoverBg = %v, want Subtle %v", got, want)
	}
	dark := Theme(ui.DarkTheme())
	if got, want := dark.Resolve(colorMenuHoverBg), Colors(dark).Muted; got != want {
		t.Fatalf("dark menuHoverBg = %v, want Muted %v", got, want)
	}
}

func TestMenuAndSelectItemHeights(t *testing.T) {
	if err := RegisterFonts(); err != nil {
		t.Fatal(err)
	}
	selected := ui.NewSignal("Alpha")
	tt := ui.NewTester(func() {
		c := ui.Current()
		c.SetTheme(Theme(c.Theme()))
		c.SetMenuPresentation(ui.PopoverMenus)
		ui.Row().Style(s.Gap(8), s.Padding(16)).Children(func() {
			styledSelect(selected, []string{"Alpha", "Beta"}).Label("DemoSelect")
			trigger := ui.PrimaryButton("Add").Key("add").Style(s.Height(controlHeight))
			rowMenu(trigger, func(m *ui.Menu) {
				m.Item("Add folder").Icon(menuIcon("folder-open"))
				m.Item("New project").Icon(menuIcon("sparkles"))
			})
		})
	}, 600, 400)

	triggerInfo, ok := tt.AccessNamed("DemoSelect")
	if !ok {
		t.Fatal("DemoSelect trigger not found")
	}
	if triggerInfo.Bounds.H != controlHeight {
		t.Errorf("select trigger height = %v, want %v", triggerInfo.Bounds.H, controlHeight)
	}
	if err := tt.Click("DemoSelect"); err != nil {
		t.Fatalf("open DemoSelect: %v", err)
	}
	tt.Advance(170 * time.Millisecond)
	optInfo, ok := tt.AccessNamed("Beta")
	if !ok {
		t.Fatal("select option Beta not found")
	}
	if optInfo.Bounds.H != controlHeight {
		t.Errorf("select option height = %v, want %v", optInfo.Bounds.H, controlHeight)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Advance(120 * time.Millisecond)

	if err := tt.Click("Add"); err != nil {
		t.Fatalf("open Add menu: %v", err)
	}
	tt.Advance(170 * time.Millisecond)
	itemInfo, ok := tt.AccessNamed("New project")
	if !ok {
		t.Fatal("menu item New project not found")
	}
	if itemInfo.Bounds.H != controlHeight {
		t.Errorf("menu item height = %v, want %v", itemInfo.Bounds.H, controlHeight)
	}
}

func TestStyledSelectWithEngineIcons(t *testing.T) {
	engine := ui.NewSignal("postgres")
	tt := ui.NewTester(func() {
		c := ui.Current()
		c.SetTheme(Theme(c.Theme()))
		c.SetMenuPresentation(ui.PopoverMenus)
		ui.Row().Style(s.Padding(16)).Children(func() {
			styledSelectWith("", engine, []string{"postgres", "mysql", "mariadb", "sqlite", "redis"}, dbEngineOptionMeta).Style(s.Width(220))
		})
	}, 400, 320)

	if err := tt.Click("PostgreSQL"); err != nil {
		t.Fatalf("open engine select: %v", err)
	}
	tt.Advance(170 * time.Millisecond)
	for _, label := range []string{"PostgreSQL", "MySQL", "MariaDB", "SQLite", "Redis"} {
		if !slices.Contains(tt.Texts(), label) {
			t.Errorf("expected engine option %q in popup texts %q", label, tt.Texts())
		}
	}
	if err := tt.Click("MariaDB"); err != nil {
		t.Fatalf("choose MariaDB option: %v", err)
	}
	if got := engine.Get(); got != "mariadb" {
		t.Fatalf("engine = %q, want mariadb", got)
	}
}
