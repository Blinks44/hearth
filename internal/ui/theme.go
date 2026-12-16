// Package ui builds Hearth's interface on top of MyGo's widgets.
package ui

import (
	"compress/gzip"
	"fmt"
	"io"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/resources"
)

// Font families registered by RegisterFonts.
const (
	FontSans = "Inter"
	FontMono = "JetBrains Mono"
)

// Accent is Hearth's brand color, the same in both themes.
var Accent = s.Hex("#E5582B")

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
	Canvas             s.Color // the main content tray behind islands
	Sidebar            s.Color // the sidebar without vibrancy
	SidebarTint        s.Color // warm translucent veil layered over OS vibrancy inside the sidebar island
	SidebarGlassBorder s.Color // subtle border for the vibrant sidebar island
	SidebarGlassHover  s.Color // translucent contrast hover fill on top of OS vibrancy
	SidebarSheen       s.Color // subtle 1px inner top highlight on the vibrant sidebar island
	SidebarHover       s.Color // a sidebar item under the pointer
	SidebarChosen      s.Color // the sidebar item of the page shown
	Divider            s.Color // lines between areas and island outlines
	TextFaint          s.Color // captions, counters, placeholders
	Info               s.Color // a check under way
	Shadow             s.Color // floating layers: popovers, menus, dialogs

	AccentSoft    s.Color // behind accent tags
	AccentInk     s.Color // accent text on AccentSoft
	Subtle        s.Color // secondary wells, group rows, footers
	RowHover      s.Color // table/list row hover on white/surface islands
	Muted         s.Color // segmented tracks, neutral chips
	Line          s.Color // inner hairlines between rows
	ControlBorder s.Color // fields and source badges
	ActiveRow     s.Color // the table row of the copy in use
	MonoText      s.Color // paths, versions, commands
	SuccessSoft   s.Color // behind a success chip
	SuccessText   s.Color
	WarningSoft   s.Color // behind a warning chip
	WarningText   s.Color
	InfoSoft      s.Color // behind a step under way
	InfoText      s.Color
	DangerSoft    s.Color // behind a failed step
	DangerText    s.Color

	// The overview's hero: its gradient from the top left, its border and
	// the background of its counts.
	HeroFrom, HeroMid, HeroTo s.Color
	HeroBorder                s.Color
	StatBg                    s.Color
}

var (
	darkPalette = Palette{
		Canvas:             s.Hex("#141210"),
		Sidebar:            s.Hex("#12100E"),
		SidebarTint:        s.Hex("#1E1B18").Alpha(0.48),
		SidebarGlassBorder: s.RGBA(255, 248, 240, 0.10),
		SidebarGlassHover:  s.RGBA(255, 248, 240, 0.09),
		SidebarSheen:       s.RGBA(255, 248, 240, 0.08),
		SidebarHover:       s.Hex("#1F1C19"),
		SidebarChosen:      s.Hex("#292622"),
		Divider:            s.Hex("#322E29"),
		TextFaint:          s.Hex("#918B81"),
		Info:               s.Hex("#5B8EF0"),
		Shadow:             s.RGBA(0, 0, 0, 0.30),
		AccentSoft:         s.Hex("#3A241B"),
		AccentInk:          s.Hex("#FF8A62"),
		Subtle:             s.Hex("#25221E"),
		RowHover:           s.Hex("#26231F"),
		Muted:              s.Hex("#282521"),
		Line:               s.Hex("#2B2824"),
		ControlBorder:      s.Hex("#3E3A34"),
		ActiveRow:          s.Hex("#2D221C"),
		MonoText:           s.Hex("#D4CFC7"),
		SuccessSoft:        s.Hex("#1A2E21"),
		SuccessText:        s.Hex("#5FD08E"),
		WarningSoft:        s.Hex("#33291A"),
		WarningText:        s.Hex("#E3AE4A"),
		InfoSoft:           s.Hex("#1C2639"),
		InfoText:           s.Hex("#8DB4F5"),
		DangerSoft:         s.Hex("#3B1F1C"),
		DangerText:         s.Hex("#FF8A80"),
		HeroFrom:           s.Hex("#2F241D"),
		HeroMid:            s.Hex("#27211C"),
		HeroTo:             s.Hex("#221F1B"),
		HeroBorder:         s.Hex("#3D2E25"),
		StatBg:             s.Hex("#2C2926").Alpha(0.8),
	}
	lightPalette = Palette{
		Canvas:             s.Hex("#F3F1EC"),
		Sidebar:            s.Hex("#EAE7E0"),
		SidebarTint:        s.Hex("#FFFDF9").Alpha(0.45),
		SidebarGlassBorder: s.RGBA(29, 27, 24, 0.10),
		SidebarGlassHover:  s.RGBA(29, 27, 24, 0.08),
		SidebarSheen:       s.RGBA(255, 255, 255, 0.65),
		SidebarHover:       s.Hex("#E1DDD5"),
		SidebarChosen:      s.Hex("#FFFFFF"),
		Divider:            s.Hex("#E1DDD6"),
		TextFaint:          s.Hex("#757068"),
		Info:               s.Hex("#3A73DA"),
		Shadow:             s.RGBA(0x2A, 0x1E, 0x10, 0.08),
		AccentSoft:         s.Hex("#FDEEE7"),
		AccentInk:          s.Hex("#B9441F"),
		Subtle:             s.Hex("#F4F2ED"),
		RowHover:           s.Hex("#FAF8F5"),
		Muted:              s.Hex("#E5E1D9"),
		Line:               s.Hex("#EAE6DF"),
		ControlBorder:      s.Hex("#DCD8D0"),
		ActiveRow:          s.Hex("#FFF8F3"),
		MonoText:           s.Hex("#47433D"),
		SuccessSoft:        s.Hex("#E7F5EC"),
		SuccessText:        s.Hex("#23794A"),
		WarningSoft:        s.Hex("#FBF2DE"),
		WarningText:        s.Hex("#9A6300"),
		InfoSoft:           s.Hex("#E8EFFC"),
		InfoText:           s.Hex("#244A8F"),
		DangerSoft:         s.Hex("#FBEAE8"),
		DangerText:         s.Hex("#8C2A22"),
		HeroFrom:           s.Hex("#FFF1E6"),
		HeroMid:            s.Hex("#FFF9F4"),
		HeroTo:             s.Hex("#FAF8F5"),
		HeroBorder:         s.Hex("#F0E2D6"),
		StatBg:             s.Hex("#FFFFFF").Alpha(0.8),
	}
)

type themeColors struct {
	background     s.Color
	surface        s.Color
	surfaceHover   s.Color
	surfacePressed s.Color
	border         s.Color
	text           s.Color
	textMuted      s.Color
	danger         s.Color
	warning        s.Color
	success        s.Color
	accentHover    s.Color
	accentPressed  s.Color
}

var (
	darkThemeColors = themeColors{
		background:     s.Hex("#1F1D1A"),
		surface:        s.Hex("#2B2824"),
		surfaceHover:   s.Hex("#34312C"),
		surfacePressed: s.Hex("#47433D"),
		border:         s.Hex("#45413B"),
		text:           s.Hex("#F2EFEA"),
		textMuted:      s.Hex("#B4AEA5"),
		danger:         s.Hex("#EF5B4F"),
		warning:        s.Hex("#E0A23A"),
		success:        s.Hex("#3DBA72"),
		accentHover:    Accent.Mix(s.Hex("#FFFFFF"), 0.12),
		accentPressed:  Accent.Mix(s.Hex("#000000"), 0.12),
	}
	lightThemeColors = themeColors{
		background:     s.Hex("#FFFFFF"),
		surface:        s.Hex("#FFFFFF"),
		surfaceHover:   s.Hex("#F4F2ED"),
		surfacePressed: s.Hex("#EAE7E0"),
		border:         s.Hex("#D9D5CE"),
		text:           s.Hex("#1D1B18"),
		textMuted:      s.Hex("#59554E"),
		danger:         s.Hex("#D2453A"),
		warning:        s.Hex("#C98208"),
		success:        s.Hex("#2E9A5C"),
		accentHover:    Accent.Mix(s.Hex("#000000"), 0.08),
		accentPressed:  Accent.Mix(s.Hex("#000000"), 0.16),
	}
	themeAccentText = s.Hex("#FFFFFF")
	themeSelection  = Accent.Alpha(0.25)
	themeFocus      = Accent.Alpha(0.55)
)

// Colors returns the concrete palette that goes with t, light or dark.
// Prefer the adaptive pal package variable in styles so colors follow theme
// changes automatically without bindings.
func Colors(t *ui.Theme) Palette {
	if t != nil && t.Dark {
		return darkPalette
	}
	return lightPalette
}

// pal is Hearth's adaptive design-token palette backed by style.LightDark.
// Every field resolves to the active light or dark color at paint time with
// zero bindings and zero view rebuilds on theme switches.
var pal = Palette{
	Canvas:             s.LightDark(lightPalette.Canvas, darkPalette.Canvas),
	Sidebar:            s.LightDark(lightPalette.Sidebar, darkPalette.Sidebar),
	SidebarTint:        s.LightDark(lightPalette.SidebarTint, darkPalette.SidebarTint),
	SidebarGlassBorder: s.LightDark(lightPalette.SidebarGlassBorder, darkPalette.SidebarGlassBorder),
	SidebarGlassHover:  s.LightDark(lightPalette.SidebarGlassHover, darkPalette.SidebarGlassHover),
	SidebarSheen:       s.LightDark(lightPalette.SidebarSheen, darkPalette.SidebarSheen),
	SidebarHover:       s.LightDark(lightPalette.SidebarHover, darkPalette.SidebarHover),
	SidebarChosen:      s.LightDark(lightPalette.SidebarChosen, darkPalette.SidebarChosen),
	Divider:            s.LightDark(lightPalette.Divider, darkPalette.Divider),
	TextFaint:          s.LightDark(lightPalette.TextFaint, darkPalette.TextFaint),
	Info:               s.LightDark(lightPalette.Info, darkPalette.Info),
	Shadow:             s.LightDark(lightPalette.Shadow, darkPalette.Shadow),
	AccentSoft:         s.LightDark(lightPalette.AccentSoft, darkPalette.AccentSoft),
	AccentInk:          s.LightDark(lightPalette.AccentInk, darkPalette.AccentInk),
	Subtle:             s.LightDark(lightPalette.Subtle, darkPalette.Subtle),
	RowHover:           s.LightDark(lightPalette.RowHover, darkPalette.RowHover),
	Muted:              s.LightDark(lightPalette.Muted, darkPalette.Muted),
	Line:               s.LightDark(lightPalette.Line, darkPalette.Line),
	ControlBorder:      s.LightDark(lightPalette.ControlBorder, darkPalette.ControlBorder),
	ActiveRow:          s.LightDark(lightPalette.ActiveRow, darkPalette.ActiveRow),
	MonoText:           s.LightDark(lightPalette.MonoText, darkPalette.MonoText),
	SuccessSoft:        s.LightDark(lightPalette.SuccessSoft, darkPalette.SuccessSoft),
	SuccessText:        s.LightDark(lightPalette.SuccessText, darkPalette.SuccessText),
	WarningSoft:        s.LightDark(lightPalette.WarningSoft, darkPalette.WarningSoft),
	WarningText:        s.LightDark(lightPalette.WarningText, darkPalette.WarningText),
	InfoSoft:           s.LightDark(lightPalette.InfoSoft, darkPalette.InfoSoft),
	InfoText:           s.LightDark(lightPalette.InfoText, darkPalette.InfoText),
	DangerSoft:         s.LightDark(lightPalette.DangerSoft, darkPalette.DangerSoft),
	DangerText:         s.LightDark(lightPalette.DangerText, darkPalette.DangerText),
	HeroFrom:           s.LightDark(lightPalette.HeroFrom, darkPalette.HeroFrom),
	HeroMid:            s.LightDark(lightPalette.HeroMid, darkPalette.HeroMid),
	HeroTo:             s.LightDark(lightPalette.HeroTo, darkPalette.HeroTo),
	HeroBorder:         s.LightDark(lightPalette.HeroBorder, darkPalette.HeroBorder),
	StatBg:             s.LightDark(lightPalette.StatBg, darkPalette.StatBg),
}

// Adaptive semantic colors shared across floating chrome, shadows, and actions.
var (
	colorMenuHoverBg       = s.LightDark(lightPalette.Subtle, darkPalette.Muted)
	colorMenuBg            = s.LightDark(lightThemeColors.background, darkPalette.Sidebar)
	colorMenuBorder        = s.LightDark(lightPalette.Divider, darkPalette.ControlBorder)
	colorMenuShadowFar     = s.LightDark(s.RGBA(0x1D, 0x1B, 0x18, 0.14), s.RGBA(0, 0, 0, 0.48))
	colorMenuShadowNear    = s.LightDark(s.RGBA(0x1D, 0x1B, 0x18, 0.05), s.RGBA(0, 0, 0, 0.25))
	colorDialogBackdrop    = s.LightDark(s.RGBA(0, 0, 0, 0.25), s.RGBA(0, 0, 0, 0.48))
	colorDialogShadFar     = s.LightDark(s.RGBA(0x1D, 0x1B, 0x18, 0.18), s.RGBA(0, 0, 0, 0.52))
	colorDialogShadNear    = s.LightDark(s.RGBA(0x1D, 0x1B, 0x18, 0.06), s.RGBA(0, 0, 0, 0.28))
	colorDarkActionBg      = s.LightDark(s.Hex("#1D1B18"), s.Hex("#EDE9E3"))
	colorDarkActionHov     = s.LightDark(s.Hex("#2F2C27"), s.Hex("#DFDAD2"))
	colorDarkActionText    = s.LightDark(s.Hex("#FFFFFF"), s.Hex("#1C1A18"))
	colorSegmentTrack      = s.LightDark(s.Hex("#E5E1D9"), s.Hex("#1C1A17"))
	colorSegmentPill       = s.LightDark(s.Hex("#FFFFFF"), s.Hex("#302C28"))
	colorSegmentPillBorder = s.LightDark(s.RGBA(29, 27, 24, 0.08), s.RGBA(255, 248, 240, 0.10))
	colorSegmentPillShadow = s.LightDark(s.RGBA(29, 27, 24, 0.08), s.RGBA(0, 0, 0, 0.32))
	colorBrandGlow         = s.Hex("#C2410C").Alpha(0.24)
)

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
		t.Scrollbar = s.RGBA(242, 239, 234, 0.16)
		t.ScrollbarStyle = ui.ScrollbarStyle{
			ThumbWidth: 5,
			TrackWidth: 11,
			Thumb:      s.RGBA(242, 239, 234, 0.16),
			Hover:      s.RGBA(242, 239, 234, 0.28),
			Active:     s.RGBA(242, 239, 234, 0.42),
		}
	} else {
		t.Scrollbar = s.RGBA(29, 27, 24, 0.16)
		t.ScrollbarStyle = ui.ScrollbarStyle{
			ThumbWidth: 5,
			TrackWidth: 11,
			Thumb:      s.RGBA(29, 27, 24, 0.16),
			Hover:      s.RGBA(29, 27, 24, 0.28),
			Active:     s.RGBA(29, 27, 24, 0.40),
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
