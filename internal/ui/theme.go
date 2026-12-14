// Package ui builds Hearth's interface on top of MyGo's widgets.
package ui

import (
	"compress/gzip"
	"fmt"
	"io"

	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/resources"
)

// Font families registered by RegisterFonts.
const (
	FontSans = "Inter"
	FontMono = "JetBrains Mono"
)

// Accent is Hearth's brand color, the same in both themes.
var Accent = ui.Hex("#E5582B")

// RegisterFonts adds the embedded Inter and JetBrains Mono. Call it once,
// before the first window opens.
func RegisterFonts() error {
	for file, family := range map[string]string{
		"fonts/Inter.ttf.gz":         FontSans,
		"fonts/JetBrainsMono.ttf.gz": FontMono,
	} {
		data, err := readGzipFont(file)
		if err != nil {
			return fmt.Errorf("read font %s: %w", file, err)
		}
		if err := ui.RegisterFont(data, family); err != nil {
			return fmt.Errorf("register font %s: %w", family, err)
		}
	}
	return nil
}

func readGzipFont(name string) ([]byte, error) {
	f, err := resources.Fonts.Open(name)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return nil, err
	}
	defer func() { _ = gz.Close() }()
	return io.ReadAll(gz)
}

// Palette holds the design tokens that ui.Theme has no field for.
type Palette struct {
	Canvas             ui.Color // the main content tray behind islands
	Sidebar            ui.Color // the sidebar without vibrancy
	SidebarTint        ui.Color // warm translucent veil layered over OS vibrancy inside the sidebar island
	SidebarGlassBorder ui.Color // subtle border for the vibrant sidebar island
	SidebarGlassHover  ui.Color // translucent contrast hover fill on top of OS vibrancy
	SidebarSheen       ui.Color // subtle 1px inner top highlight on the vibrant sidebar island
	SidebarHover       ui.Color // a sidebar item under the pointer
	SidebarChosen      ui.Color // the sidebar item of the page shown
	Divider            ui.Color // lines between areas and island outlines
	TextFaint          ui.Color // captions, counters, placeholders
	Info               ui.Color // a check under way
	Shadow             ui.Color // floating layers: popovers, menus, dialogs

	AccentSoft    ui.Color // behind accent tags
	AccentInk     ui.Color // accent text on AccentSoft
	Subtle        ui.Color // secondary wells, group rows, footers
	RowHover      ui.Color // table/list row hover on white/surface islands
	Muted         ui.Color // segmented tracks, neutral chips
	Line          ui.Color // inner hairlines between rows
	ControlBorder ui.Color // fields and source badges
	ActiveRow     ui.Color // the table row of the copy in use
	MonoText      ui.Color // paths, versions, commands
	SuccessSoft   ui.Color // behind a success chip
	SuccessText   ui.Color
	WarningSoft   ui.Color // behind a warning chip
	WarningText   ui.Color
	InfoSoft      ui.Color // behind a step under way
	InfoText      ui.Color
	DangerSoft    ui.Color // behind a failed step
	DangerText    ui.Color

	// The overview's hero: its gradient from the top left, its border and
	// the background of its counts.
	HeroFrom, HeroMid, HeroTo ui.Color
	HeroBorder                ui.Color
	StatBg                    ui.Color
}

var (
	darkPalette = Palette{
		Canvas:             ui.Hex("#141210"),
		Sidebar:            ui.Hex("#1E1C19"),
		SidebarTint:        ui.Hex("#1E1B18").Alpha(0.48),
		SidebarGlassBorder: ui.RGBA(255, 248, 240, 0.10),
		SidebarGlassHover:  ui.RGBA(255, 248, 240, 0.09),
		SidebarSheen:       ui.RGBA(255, 248, 240, 0.08),
		SidebarHover:       ui.Hex("#282522"),
		SidebarChosen:      ui.Hex("#33302B"),
		Divider:            ui.Hex("#34312C"),
		TextFaint:          ui.Hex("#7D776E"),
		Info:               ui.Hex("#5B8EF0"),
		Shadow:             ui.RGBA(0, 0, 0, 0.28),
		AccentSoft:         ui.Hex("#3A241B"),
		AccentInk:          ui.Hex("#FF8A62"),
		Subtle:             ui.Hex("#26231F"),
		RowHover:           ui.Hex("#23201D"),
		Muted:              ui.Hex("#2C2925"),
		Line:               ui.Hex("#2D2A26"),
		ControlBorder:      ui.Hex("#3D3934"),
		ActiveRow:          ui.Hex("#2D221C"),
		MonoText:           ui.Hex("#CFCAC2"),
		SuccessSoft:        ui.Hex("#1A2E21"),
		SuccessText:        ui.Hex("#5FD08E"),
		WarningSoft:        ui.Hex("#33291A"),
		WarningText:        ui.Hex("#E3AE4A"),
		InfoSoft:           ui.Hex("#1C2639"),
		InfoText:           ui.Hex("#8DB4F5"),
		DangerSoft:         ui.Hex("#3B1F1C"),
		DangerText:         ui.Hex("#FF8A80"),
		HeroFrom:           ui.Hex("#2F241D"),
		HeroMid:            ui.Hex("#27211C"),
		HeroTo:             ui.Hex("#221F1B"),
		HeroBorder:         ui.Hex("#3D2E25"),
		StatBg:             ui.Hex("#2C2926").Alpha(0.8),
	}
	lightPalette = Palette{
		Canvas:             ui.Hex("#F5F3EF"),
		Sidebar:            ui.Hex("#FFFFFF"),
		SidebarTint:        ui.Hex("#FFFDF9").Alpha(0.45),
		SidebarGlassBorder: ui.RGBA(29, 27, 24, 0.10),
		SidebarGlassHover:  ui.RGBA(29, 27, 24, 0.08),
		SidebarSheen:       ui.RGBA(255, 255, 255, 0.65),
		SidebarHover:       ui.Hex("#F5F3EF"),
		SidebarChosen:      ui.Hex("#FFFFFF"),
		Divider:            ui.Hex("#E5E2DC"),
		TextFaint:          ui.Hex("#9D988F"),
		Info:               ui.Hex("#3A73DA"),
		Shadow:             ui.RGBA(0x2A, 0x1E, 0x10, 0.08),
		AccentSoft:         ui.Hex("#FDEEE7"),
		AccentInk:          ui.Hex("#B9441F"),
		Subtle:             ui.Hex("#F4F2ED"),
		RowHover:           ui.Hex("#FAF8F5"),
		Muted:              ui.Hex("#EAE7E0"),
		Line:               ui.Hex("#E8E4DD"),
		ControlBorder:      ui.Hex("#DFDBD4"),
		ActiveRow:          ui.Hex("#FFF8F3"),
		MonoText:           ui.Hex("#4A4640"),
		SuccessSoft:        ui.Hex("#E7F5EC"),
		SuccessText:        ui.Hex("#23794A"),
		WarningSoft:        ui.Hex("#FBF2DE"),
		WarningText:        ui.Hex("#9A6300"),
		InfoSoft:           ui.Hex("#E8EFFC"),
		InfoText:           ui.Hex("#244A8F"),
		DangerSoft:         ui.Hex("#FBEAE8"),
		DangerText:         ui.Hex("#8C2A22"),
		HeroFrom:           ui.Hex("#FFF1E6"),
		HeroMid:            ui.Hex("#FFF9F4"),
		HeroTo:             ui.Hex("#FAF8F5"),
		HeroBorder:         ui.Hex("#F0E2D6"),
		StatBg:             ui.Hex("#FFFFFF").Alpha(0.8),
	}
)

type themeColors struct {
	background     ui.Color
	surface        ui.Color
	surfaceHover   ui.Color
	surfacePressed ui.Color
	border         ui.Color
	text           ui.Color
	textMuted      ui.Color
	danger         ui.Color
	warning        ui.Color
	success        ui.Color
	accentHover    ui.Color
	accentPressed  ui.Color
}

var (
	darkThemeColors = themeColors{
		background:     ui.Hex("#1E1C19"),
		surface:        ui.Hex("#2B2824"),
		surfaceHover:   ui.Hex("#34312C"),
		surfacePressed: ui.Hex("#47433D"),
		border:         ui.Hex("#45413B"),
		text:           ui.Hex("#F2EFEA"),
		textMuted:      ui.Hex("#A8A299"),
		danger:         ui.Hex("#EF5B4F"),
		warning:        ui.Hex("#E0A23A"),
		success:        ui.Hex("#3DBA72"),
		accentHover:    Accent.Mix(ui.Hex("#FFFFFF"), 0.12),
		accentPressed:  Accent.Mix(ui.Hex("#000000"), 0.12),
	}
	lightThemeColors = themeColors{
		background:     ui.Hex("#FFFFFF"),
		surface:        ui.Hex("#FFFFFF"),
		surfaceHover:   ui.Hex("#F4F2ED"),
		surfacePressed: ui.Hex("#EAE7E0"),
		border:         ui.Hex("#D9D5CE"),
		text:           ui.Hex("#1D1B18"),
		textMuted:      ui.Hex("#69655E"),
		danger:         ui.Hex("#D2453A"),
		warning:        ui.Hex("#C98208"),
		success:        ui.Hex("#2E9A5C"),
		accentHover:    Accent.Mix(ui.Hex("#000000"), 0.08),
		accentPressed:  Accent.Mix(ui.Hex("#000000"), 0.16),
	}
	themeAccentText = ui.Hex("#FFFFFF")
	themeSelection  = Accent.Alpha(0.25)
	themeFocus      = Accent.Alpha(0.55)
)

// Colors returns the palette that goes with t, light or dark.
func Colors(t *ui.Theme) Palette {
	if t.Dark {
		return darkPalette
	}
	return lightPalette
}

// baseControlFontSize is the unified default text size for buttons, inputs,
// selects, and segments across macOS, Windows, and Linux.
const baseControlFontSize float32 = 12

// Theme returns Hearth's theme on top of base, the window's default theme,
// normalizing button/control typography to 12 DIPs across OSes while
// preserving any system accessibility TextScale factor.
func Theme(base *ui.Theme) *ui.Theme {
	t := *base
	c := lightThemeColors
	if t.Dark {
		c = darkThemeColors
	}
	t.Background = c.background
	t.Surface = c.surface
	t.SurfaceHover = c.surfaceHover
	t.SurfacePressed = c.surfacePressed
	t.Border = c.border
	t.Text = c.text
	t.TextMuted = c.textMuted
	t.Danger = c.danger
	t.Warning = c.warning
	t.Success = c.success
	t.AccentHover = c.accentHover
	t.AccentPressed = c.accentPressed
	t.Accent = Accent
	t.AccentText = themeAccentText
	t.Selection = themeSelection
	t.Focus = themeFocus
	t.Radius = 8
	t.Font = FontSans
	if t.Dark {
		t.Scrollbar = ui.RGBA(242, 239, 234, 0.16)
		t.ScrollbarStyle = ui.ScrollbarStyle{
			ThumbWidth: 5,
			TrackWidth: 11,
			Thumb:      ui.RGBA(242, 239, 234, 0.16),
			Hover:      ui.RGBA(242, 239, 234, 0.28),
			Active:     ui.RGBA(242, 239, 234, 0.42),
		}
	} else {
		t.Scrollbar = ui.RGBA(29, 27, 24, 0.16)
		t.ScrollbarStyle = ui.ScrollbarStyle{
			ThumbWidth: 5,
			TrackWidth: 11,
			Thumb:      ui.RGBA(29, 27, 24, 0.16),
			Hover:      ui.RGBA(29, 27, 24, 0.28),
			Active:     ui.RGBA(29, 27, 24, 0.40),
		}
	}
	osDefault := ui.LightTheme().FontSize
	if osDefault <= 0 {
		osDefault = 13
	}
	scale := float32(1)
	if base.FontSize > 0 {
		scale = base.FontSize / osDefault
	}
	t.FontSize = baseControlFontSize * scale
	return &t
}
