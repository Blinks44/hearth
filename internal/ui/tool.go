package ui

import (
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/locales"
)

var (
	stateCardNarrowStyle = s.Of(s.Grow(1), s.Basis(0))
	stateCardWideStyle   = s.MaxWidth(240)

	detailColumnNarrowStyle = s.Of(s.Grow(1), s.Basis(0), s.MinWidth(0))
	detailColumnWideStyle   = s.Of(s.Width(sideColDetail), s.NoShrink(true))

	navListRowStyle = s.Of(
		s.Direction(s.Horizontal),
		s.Gap(10), s.MinHeight(46), s.Padding(8, 12, 8, 14),
		s.Align(s.Center), s.Justify(s.Start),
		s.BorderColor(pal.Line), s.BorderWidth(1, 0, 0, 0),
		s.Hover(s.Background(pal.RowHover)),
		colorFade,
	)

	navListChevronStyle = s.Of(
		s.Width(14), s.Height(14), s.NoShrink(true),
		s.TextColor(pal.TextFaint),
		s.GroupHover(s.TextColor(s.Palette.Text)),
		colorFade,
	)

	stepperBtnStyle = s.Of(
		s.Width(28), s.Height(podActionHeight),
		s.Align(s.Center), s.Justify(s.Center),
		s.TextColor(s.Palette.Text),
		s.Hover(s.Background(pal.Muted)),
		s.Disabled(s.Background(s.Transparent), s.TextColor(pal.TextFaint)),
		colorFade,
	)

	iconBtnBaseStyle = s.Of(
		s.Width(24), s.Height(24), s.NoShrink(true),
		s.Radius(6), s.Align(s.Center), s.Justify(s.Center),
	)

	iconBtnStyle = s.Of(
		iconBtnBaseStyle,
		s.TextColor(s.Palette.TextMuted),
		s.Hover(s.Background(pal.Muted), s.TextColor(s.Palette.Text)),
		colorFade,
	)

	hoverDangerIconBtnStyle = s.Of(
		iconBtnBaseStyle,
		s.TextColor(s.Palette.TextMuted),
		s.Hover(s.Background(pal.DangerSoft), s.TextColor(s.Palette.Danger)),
		colorFade,
	)
)

// toolState returns what the last scan found of the tool by its ID, and
// whether it found a copy to show.
func (a *App) toolState(id string) (inventory.ToolState, bool) {
	var st inventory.ToolState
	found := false
	if a.Snapshot != nil {
		st, found = a.Snapshot.Tool(id)
	}
	return st, found && st.Err == "" && len(st.Installations) > 0
}

// toolEmpty is a tool page's body when there is no copy to show: the scan
// is under way, failed, or found none.
func (a *App) toolEmpty(id, name string) {
	a.toolEmptyWith(id, name, nil)
}

// toolEmptyWith is toolEmpty with an optional extra action button rendered
// below the empty-state message.
func (a *App) toolEmptyWith(id, name string, action func()) {
	text := locales.NotChecked()
	if a.Scanning {
		text = locales.Checking()
	}
	if a.Snapshot != nil {
		switch st, ok := a.Snapshot.Tool(id); {
		case ok && st.Err != "":
			text = locales.ToolCheckFailed(name, st.Err)
		case ok:
			text = locales.ToolNotInstalled(name)
		}
	}
	ui.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(8), s.Padding(0, 28)).Children(func() {
		ui.Icon(mustIcon(toolIcon(id))).Style(s.Width(28), s.Height(28), s.TextColor(pal.TextFaint))
		ui.Text(text).Style(s.TextColor(s.Palette.TextMuted), s.TextAlign(s.Center))
		install, named := emptyInstalls[id]
		if !named {
			install = id
		}
		a.installPrimary(install)
		if action != nil {
			action()
		}
	})
}

// emptyInstalls are the catalog's tools a page offers to install when
// its scan found nothing, by the page's tool; the tool itself when not
// named.
var emptyInstalls = map[string]string{"packages": "homebrew", "cpp": "", "databases": "postgresql"}

// toolHead is the top of a tool's page: its logo, its name with what
// badge adds beside it, and subtitle under them; on the right, the cards
// of where the tool stands.
func toolHead(id, name string, badge func(), subtitle string, cards func()) {
	headRow(func() {
		toolLogo(id, 48)
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Text(name).Style(s.FontSize(22), s.FontWeight(600), s.SingleLine(true))
				if badge != nil {
					badge()
				}
			})
			ui.Text(subtitle).Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
		})
	}, cards)
}

// headRow is the top of a page: lead, its tile and title, with the cards
// of where things stand beside it, or under it across the width in a
// narrow window.
func headRow(lead, cards func()) {
	ui.Show(narrowReader(), func() {
		ui.Column().Style(s.Gap(14)).Children(func() {
			ui.Row().Style(s.Gap(14), s.Align(s.Center)).Children(lead)
			ui.Row().Style(s.Gap(8)).Children(cards)
		})
	}, func() {
		ui.Row().Style(s.Gap(14), s.Align(s.Center)).Children(func() {
			lead()
			ui.Row().Style(s.Gap(8), s.NoShrink(true)).Children(cards)
		})
	})
}

// toolNote is a line of explanation under a table, after an info icon.
func toolNote(text string) {
	ui.Row().Style(s.Gap(8), s.Padding(0, 4), s.Align(s.Start)).Children(func() {
		ui.Icon(Icon("info")).Style(s.Width(14), s.Height(14), s.NoShrink(true), s.TextColor(pal.TextFaint))
		ui.Text(text).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Grow(1), s.MinWidth(0))
	})
}

// globalsCard lists packages installed globally under title, aside saying
// by what, or says empty without any.
func globalsCard(title, empty string, pkgs []inventory.Package, aside string) {
	listCard(title, aside, func() {
		for _, p := range pkgs {
			caption := p.Module
			if len(p.Commands) > 0 {
				caption = locales.PackageCommands(strings.Join(p.Commands, ", "))
			}
			listRow(p.Name, false, caption, func() {
				ui.Text(p.Version).Style(s.Font(FontMono), s.FontSize(11.5), s.TextColor(pal.TextFaint), s.SingleLine(true))
			})
		}
		if len(pkgs) == 0 {
			cardNote(empty)
		}
	})
}

// managedGlobalsCard is globalsCard with an overflow menu for updating or
// removing packages owned by a supported global package manager.
func (a *App) managedGlobalsCard(tool, title, empty string, pkgs []inventory.Package, aside string) {
	det := a.detect(tool)
	type row struct {
		pkg        inventory.Package
		updatePlan ops.Plan
		canUpdate  bool
		removePlan ops.Plan
		canRemove  bool
	}
	rows := make([]row, len(pkgs))
	anyActions := false
	for i, p := range pkgs {
		up, canUp := ops.GlobalPackagePlan(ops.GlobalPkgUpdate, p, det)
		rm, canRm := ops.GlobalPackagePlan(ops.GlobalPkgUninstall, p, det)
		rows[i] = row{pkg: p, updatePlan: up, canUpdate: canUp, removePlan: rm, canRemove: canRm}
		if canUp || canRm {
			anyActions = true
		}
	}
	listCard(title, aside, func() {
		for i, r := range rows {
			pkg := r.pkg
			caption := pkg.Module
			if len(pkg.Commands) > 0 {
				caption = locales.PackageCommands(strings.Join(pkg.Commands, ", "))
			}
			listRow(pkg.Name, false, caption, func() {
				ui.Text(pkg.Version).Style(s.Font(FontMono), s.FontSize(11.5), s.TextColor(pal.TextFaint), s.SingleLine(true))
				switch {
				case r.canUpdate || r.canRemove:
					rowMenu(iconButton("ellipsis", locales.MoreActions()).Key("global-pkg:"+pkg.Name+":"+strconv.Itoa(i)), func(m *ui.Menu) {
						if r.canUpdate {
							m.Item(locales.GlobalPkgUpdateAction()).Icon(menuIcon("circle-arrow-up")).OnClick(func() {
								a.Propose(r.updatePlan)
							})
						}
						if r.canRemove {
							if r.canUpdate {
								m.Separator()
							}
							dangerItem(m.Item(locales.RemoveEllipsis()).Icon(menuIcon("trash-2"))).OnClick(func() {
								a.Propose(r.removePlan)
							})
						}
					})
				case anyActions:
					disabledIconButton("ellipsis", locales.MoreActions()).Key("global-pkg-disabled:" + pkg.Name + ":" + strconv.Itoa(i))
				}
			})
		}
		if len(pkgs) == 0 {
			cardNote(empty)
		}
	})
}

// controlHeight is the standard height for adjacent buttons, search fields,
// selects, and segmented tracks in toolbars, headers, and dialog footers.
const controlHeight = 28

// rowControlHeight is the height for compact action buttons inside table/list
// rows so they align cleanly with adjacent 24x24 iconButtons.
const rowControlHeight = 24

// iconActionGap is the spacing between adjacent bordered 28x28 icon action
// buttons (kubeIconAction / kubeDangerIconAction) in detail panes and inspectors.
const iconActionGap = 4

// actionButtonGap is the spacing between text buttons or mixed button groups
// in page headers, toolbars, and modal footers.
const actionButtonGap = 8

// kpiStrip renders a single unified summary bar across the top of a page,
// separating equal-width metric cells with 1px hairline dividers.
func kpiStrip(cards func()) {
	ui.Row().Style(
		s.Gap(1), s.Radius(12), s.Overflow(s.Clip),
		s.Background(pal.Line), s.BorderWidth(1), s.BorderColor(pal.Divider),
		s.Wrap(narrowReader()),
	).Children(cards)
}

// stateCard is one of the toolHead's compact cards: a dot and a label, a value
// and a caption.
func stateCard(dot s.Color, label, value, caption string) {
	isNarrow := narrowReader()
	ui.Column().Key("state-card:"+label).Style(
		s.MinWidth(128), s.Gap(3), s.Padding(10, 14),
		s.Radius(12), s.Background(s.Palette.Background),
		s.BorderWidth(1), s.BorderColor(pal.Divider),
		stateCardMotion,
		s.Dynamic(func() s.Attr {
			if isNarrow() {
				return stateCardNarrowStyle
			}
			return stateCardWideStyle
		}),
	).Children(func() {
		ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
			ui.Box().Style(s.Width(7), s.Height(7), s.Radius(3.5), s.Background(dot))
			ui.Text(label).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
		})
		clipped(value).Style(s.Font(FontMono), s.FontSize(14)).ContentTransition(numericTransition)
		clipped(caption).Style(s.FontSize(10.5), s.TextColor(pal.TextFaint))
	})
}

// kpiCard is a compact 2-line metric cell inside kpiStrip, placing the caption
// inline on the value baseline to avoid tall mostly-empty boxes.
func kpiCard(dot s.Color, label, value, caption string) {
	ui.Column().Key("state-card:"+label).Style(
		s.MinWidth(148), s.Grow(1), s.Basis(0), s.Gap(3), s.Padding(8, 14),
		s.Background(s.Palette.Background),
		stateCardMotion,
	).Children(func() {
		kpiCardContent(dot, label, value, caption)
	})
}

func kpiCardContent(dot s.Color, label, value, caption string) {
	ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
		ui.Box().Style(s.Width(6.5), s.Height(6.5), s.Radius(3.25), s.Background(dot), s.NoShrink(true))
		clipped(label).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
	})
	ui.Row().Style(s.Gap(7), s.Align(s.Baseline), s.MinWidth(0)).Children(func() {
		clippedTip(value, "", 14.5, 600).Style(s.NoShrink(true)).ContentTransition(numericTransition)
		if caption != "" {
			clippedTip(caption, "", 11, 0).Style(s.TextColor(pal.TextFaint), s.Grow(1), s.MinWidth(0))
		}
	})
}

// narrowWidth is the window's width under which a page's side column goes
// under the main one, which keeps names and paths in the tables whole.
const narrowWidth = 1180

// narrow reports a window too narrow for a side column.
func narrow() bool {
	w := windowSize().Width
	return w > 0 && w < narrowWidth
}

// narrowPeek reports whether the window is currently narrow without
// subscribing to resize notifications.
func narrowPeek() bool {
	w := windowSizePeek().Width
	return w > 0 && w < narrowWidth
}

// narrowReader binds to the current window's Size reader once at mount so
// reactive predicates do not need to look up ui.Current on every resize.
func narrowReader() func() bool {
	size := ui.Current().Size()
	return func() bool {
		w := size.Get().Width
		return w > 0 && w < narrowWidth
	}
}

// columns lays out a page's main column and its side column of cards:
// side by side, or one under the other in a narrow window. side may be nil.
func columns(gap float32, main, side func()) {
	ui.Show(narrowReader(), func() {
		ui.Column().Style(s.Gap(18), s.Align(s.Stretch)).Children(func() {
			ui.Column().Style(s.MinWidth(0), s.Gap(gap)).Children(main)
			if side != nil {
				ui.Column().Style(s.Gap(14)).Children(side)
			}
		})
	}, func() {
		ui.Row().Style(s.Gap(18), s.Align(s.Start)).Children(func() {
			ui.Column().Style(s.MinWidth(0), s.Gap(gap), s.Grow(1)).Children(main)
			if side != nil {
				ui.Column().Style(s.Gap(14), s.Width(sideColStandard), s.NoShrink(true)).Children(side)
			}
		})
	})
}

func readStr[V ui.StringValue](v V) string {
	switch x := any(v).(type) {
	case string:
		return x
	case func() string:
		if x == nil {
			return ""
		}
		return x()
	case *ui.Signal[string]:
		if x == nil {
			return ""
		}
		return x.Get()
	case *ui.Memo[string]:
		if x == nil {
			return ""
		}
		return x.Get()
	case *ui.Async[string]:
		if x == nil {
			return ""
		}
		return x.Get()
	default:
		return reflect.ValueOf(v).String()
	}
}

// clipped is str on one line, cut with "…" where it does not fit.
func clipped[V ui.StringValue](str V) ui.Element {
	return ui.Text(str).Style(s.SingleLine(true))
}

// tipIfTruncated attaches tip as a tooltip only when e's single-line text
// was cut with "…" on the previous frame.
func tipIfTruncated[V ui.StringValue](e ui.Element, tip V) ui.Element {
	if str, ok := any(tip).(string); ok && str == "" {
		return e
	}
	cut := e.Truncated()
	e.Tooltip(func() string {
		if cut.Get() {
			return readStr(tip)
		}
		return ""
	})
	return e
}

// clippedTip is clipped(str) with a tooltip that shows str only when the
// text was cut with "…" on the previous frame.
func clippedTip[V ui.StringValue](str V, font string, size float32, weight s.Weight) ui.Element {
	e := ui.Text(str).Style(s.SingleLine(true))
	if font != "" {
		e.Style(s.Font(font))
	}
	if size > 0 {
		e.Style(s.FontSize(size))
	}
	if weight != 0 {
		e.Style(s.FontWeight(weight))
	}
	return tipIfTruncated(e, str)
}

// nameWidth is the width of a table's column of names, as packages' and
// containers': a share of the table, for its names are as long as people
// make them.
func nameWidth() float32 {
	w := windowSize().Width
	table := w - 245 - 56 // the sidebar and the page's padding
	if !(w > 0 && w < narrowWidth) {
		table -= 342 + 18 // the side column
	}
	return min(max(table*0.3, 130), 240)
}

// detailColumn is the column of the item chosen in a list beside it, as
// on the Skills and MCP pages; in a narrow window the two share the width.
func detailColumn() ui.Element {
	isNarrow := narrowReader()
	return ui.Column().Style(s.Dynamic(func() s.Attr {
		if isNarrow() {
			return detailColumnNarrowStyle
		}
		return detailColumnWideStyle
	}))
}

// toolTabs switches a tool page, tab, between the installed versions,
// the ones available, the projects and PATH.
func toolTabs(key string, tab *ui.Signal[int], installed, projectsCount int) {
	segments(key, tab, []segment{
		{locales.Installed(), strconv.Itoa(installed)},
		{locales.Available(), ""},
		{locales.ProjectsTitle(), positiveCount(projectsCount)},
		{"PATH", ""},
	})
}

// versionTable lists the installed versions, rows indexing ins: the
// version and its channel, the source, the path and chips of its use.
// channel tells a copy's release channel, or how it came, and whether its
// support has ended. The row of the copy the terminal runs, active, stands
// out.
func (a *App) versionTable(ins []inventory.Installation, rows []int, active int, channel func(in inventory.Installation) (string, bool)) {
	home := a.Home
	isNarrow := narrowReader()
	verW := func() float32 {
		if isNarrow() {
			return 104
		}
		return 116
	}
	statusW := func() float32 {
		if isNarrow() {
			return 108
		}
		return 122
	}
	srcW := func() float32 {
		if isNarrow() {
			return 80
		}
		return 88
	}
	ui.Column().Style(islandChromeStyle).Children(func() {
		ui.Row().Style(s.Gap(10), s.Padding(9, 12, 9, 16)).Children(func() {
			for _, h := range []struct {
				title string
				width func() float32
			}{
				{locales.ColumnVersion(), verW},
				{locales.KubeClusterStatus(), statusW},
				{locales.ColumnSource(), srcW},
				{locales.ColumnFilePath(), nil},
			} {
				e := ui.Text(h.title).Style(s.FontSize(11.5), s.FontWeight(600), s.TextColor(pal.TextFaint), s.SingleLine(true))
				if h.width != nil {
					e.Style(s.Width(h.width), s.NoShrink(true))
				} else {
					e.Style(s.Grow(1), s.MinWidth(0))
				}
			}
			if a.Shell != nil {
				ui.Box().Style(s.Width(76), s.NoShrink(true))
			}
		})
		for _, i := range rows {
			in := ins[i]
			ch, ended := channel(in)
			row := ui.Row().Style(s.Gap(10), s.Padding(12, 12, 12, 16), s.Align(s.Center), s.BorderColor(pal.Line), s.BorderWidth(1, 0, 0, 0))
			row.Children(func() {
				ui.Column().Style(s.Width(verW), s.NoShrink(true), s.Gap(2)).Children(func() {
					ui.Text(copyVersion(in)).Style(s.Font(FontMono), s.FontSize(13.5), s.SingleLine(true))
					if ch != "" {
						clipped(ch).Style(s.FontSize(11.5), s.TextColor(pal.TextFaint))
					}
				})
				ui.Row().Style(s.Width(statusW), s.NoShrink(true), s.Gap(5), s.Wrap(true), s.Align(s.Center)).Children(func() {
					hasChip := false
					if in.Java != nil && in.Java.Home == a.javaHome() {
						chip(s.Palette.Warning, pal.WarningSoft, pal.WarningText, locales.JavaHomeChip())
						hasChip = true
					}
					if in.Default {
						chip(pal.TextFaint, pal.Muted, pal.MonoText, locales.ChipDefault())
						hasChip = true
					}
					switch {
					case i == active:
						chip(s.Palette.Success, pal.SuccessSoft, pal.SuccessText, locales.ChipInPath())
						hasChip = true
					case in.OnPath > 0 && !inventory.NeededBySystem(in):
						chip(s.Palette.Warning, pal.WarningSoft, pal.WarningText, locales.ChipDuplicate())
						hasChip = true
					}
					if ended {
						chip(s.Palette.Warning, pal.WarningSoft, pal.WarningText, locales.ChipSupportEnded())
						hasChip = true
					}
					if inventory.NeededBySystem(in) {
						chip(pal.TextFaint, pal.Muted, pal.MonoText, locales.ChipSystem())
						hasChip = true
					}
					if !hasChip {
						ui.Text("—").Style(s.FontSize(11.5), s.TextColor(pal.TextFaint), s.SingleLine(true))
					}
				})
				ui.Row().Style(s.Width(srcW), s.NoShrink(true)).Children(func() { sourceBadge(in.Source) })
				p := displayPath(in, home)
				clippedTip(p, FontMono, 11.5, 0).Style(s.TextColor(s.Palette.TextMuted), s.Grow(1), s.MinWidth(0))
				a.rowActions(in)
			})
		}
	})
}

// managerCard shows every version manager found for the tool and how each
// is set up, with the active copy's manager first, or says there is none
// and Hearth will use mise; extra adds rows for the copy in use on the
// first card.
func (a *App) managerCard(st inventory.ToolState, rows []int, active int, extra func(inventory.Installation)) {
	ins := st.Installations
	if len(st.Managers) == 0 {
		listCard(locales.VersionManager(), "", func() {
			if names := sourceNames(ins, rows, active); len(names) > 0 {
				note := locales.NoVersionManager(toolTitle(st.Tool), strings.Join(names, ", "))
				// PHP and the like do not install through mise.
				if _, ok := ops.VersionPlan(ops.VersionInstall, ops.VersionTarget{Tool: st.Tool, Manager: "mise", Version: "0"}, nil); !ok {
					note = locales.NoVersionManagerOwn(toolTitle(st.Tool), strings.Join(names, ", "))
				}
				cardNote(note)
			} else {
				cardNote(locales.NoVersionManagerNone(toolTitle(st.Tool)))
			}
			if active >= 0 && extra != nil {
				extra(ins[active])
			}
		})
		return
	}
	ordered := make([]inventory.Manager, 0, len(st.Managers))
	if active >= 0 {
		for _, m := range st.Managers {
			if m.Name == ins[active].Source.Manager {
				ordered = append(ordered, m)
			}
		}
	}
	for _, m := range st.Managers {
		if active >= 0 && m.Name == ins[active].Source.Manager {
			continue
		}
		ordered = append(ordered, m)
	}
	for idx, m := range ordered {
		listCard(locales.VersionManager()+" · "+m.Name, m.Version, func() {
			def := "—"
			for _, in := range ins {
				if in.Default && in.Source.Manager == m.Name {
					def = copyVersion(in)
				}
			}
			// rbenv and pyenv with no version picked run the system's.
			if def == "—" && inventory.FallsToSystem(m.Name) {
				def = "system"
			}
			// A manager that keeps no default, as uv, has no row of it.
			if def != "—" || len(m.Settings) == 0 {
				listRow(locales.DefaultVersion(), false, "", func() {
					ui.Text(def).Style(s.Font(FontMono), s.FontSize(12), s.TextColor(pal.MonoText), s.SingleLine(true))
				})
			}
			if title, caption := hookup(m); title != "" {
				listRow(title, false, caption, func() { stateText(true) })
			}
			// Hooked in for the apps alone, mise still does not switch
			// versions in the terminal.
			if m.Name == "mise" && !m.Activated && !m.Shims && a.BuildPlan != nil {
				listRowWrapped(locales.MiseHook(), locales.MiseNotHooked(), func() {
					ui.Button(locales.MiseSetUp()).Key("mise-setup:" + st.Tool).Style(s.NoShrink(true)).OnClick(a.setUpMise)
				})
			}
			if m.ConfigPath != "" {
				cfgPath := m.ConfigPath
				listRow(locales.ManagerGlobalConfig(), false, tilde(cfgPath, a.Home), func() {
					ui.Row().Style(s.Gap(2), s.Align(s.Center)).Children(func() {
						if a.canOpenFile() {
							iconButton("external-link", locales.OpenFile(filepath.Base(cfgPath))).
								Key("open-mgr-cfg:" + m.Name).
								OnClick(func() { a.openFile(cfgPath) })
						}
						a.pathActions("mgr-cfg:"+m.Name, cfgPath)
					})
				})
			}
			for _, setting := range managerSettings(m) {
				listRow(setting.title, false, setting.caption, func() { stateText(setting.on) })
			}
			// A manager that does not switch at all, as uv, says so by
			// its settings.
			if m.SwitchOnCD || len(m.Settings) == 0 {
				caption := locales.SwitchOff()
				if m.Name == "mise" {
					caption = locales.MiseSwitchUnknown()
				}
				if m.SwitchOnCD {
					if len(m.Files) > 0 {
						caption = locales.ReadsFiles(strings.Join(m.Files, ", "))
					} else {
						caption = ""
					}
				}
				listRow(locales.SwitchOnCd(), false, caption, func() { stateText(m.SwitchOnCD) })
			}
			if idx == 0 && active >= 0 && extra != nil {
				extra(ins[active])
			}
		})
	}
}

// setUpMise offers the plan that installs mise and hooks it in, once it
// is made.
func (a *App) setUpMise() {
	a.BuildPlan(ops.MisePlan, a.proposeOrSay)
}

// proposeOrSay offers p, or says why there is none.
func (a *App) proposeOrSay(p ops.Plan, err error) {
	if err != nil {
		a.planErr = err.Error()
		a.NotifyOps()
		a.Notify()
		return
	}
	a.Propose(p)
}

// hookup says how a manager like mise is hooked in and who sees it: its
// shims, which apps see when they are on their PATH too, or its
// activation in the shell, which only the terminal sees. "" when neither
// is known.
func hookup(m inventory.Manager) (title, caption string) {
	switch {
	// mise activate may put the shims on the terminal's PATH too; the
	// activation is what switches there.
	case m.Activated && m.ShimsInGUI:
		return locales.HookActivate(m.Name), locales.MiseMixedHook()
	case m.Activated:
		return locales.HookActivate(m.Name), locales.SeenInTerminal()
	case m.Shims && m.ShimsInGUI:
		return locales.HookShims(), locales.SeenEverywhere()
	case m.Shims:
		return locales.HookShims(), locales.SeenInTerminal()
	case m.ShimsInGUI:
		return locales.HookShims(), locales.SeenInApps()
	}
	return "", ""
}

// listCard is a card of rows under a title, with a note on the right of
// the title when aside is not empty.
func listCard(title, aside string, rows func()) {
	var headerAside func()
	if aside != "" {
		headerAside = func() {
			ui.Text(aside).Style(s.Font(FontMono), s.FontSize(11), s.TextColor(pal.TextFaint), s.SingleLine(true))
		}
	}
	listCardHeader(title, headerAside, rows)
}

// listCardHeader renders a section title + optional aside directly on Canvas
// above a 12px-radius white island containing rows.
func listCardHeader(title string, aside func(), rows func()) {
	ui.Column().Style(s.Gap(6)).Children(func() {
		ui.Row().Style(groupHeaderRowStyle).Children(func() {
			ui.Text(title).Style(groupHeaderTitleStyle)
			if aside != nil {
				aside()
			}
		})
		ui.Column().Style(islandChromeStyle).Children(func() {
			ui.Column().Style(s.Margin(-1, 0, 0, 0)).Children(rows)
		})
	})
}

// entityTile renders a bordered square tile containing a colored brand logo
// ("brand/<slug>") or a Lucide icon ("lucide/<name>"). Large hero tiles sit
// directly on Canvas and use a crisp white surface; compact row tiles sit
// inside white cards and use a subtle inset surface.
func entityTile(iconKey string, size float32) {
	bg, border := pal.Subtle, pal.Line
	if size >= 40 {
		bg, border = s.Palette.Background, pal.Divider
	}
	ui.Box().Style(
		s.Width(size), s.Height(size), s.NoShrink(true),
		s.Radius(size/4), s.Align(s.Center), s.Justify(s.Center),
		s.Background(bg), s.BorderWidth(1), s.BorderColor(border),
	).Children(func() {
		iconOrLogo(iconKey, size*0.57, s.Palette.TextMuted)
	})
}

// detailFactRow is one key-value row in an inspector's details card.
type detailFactRow struct {
	key     string
	label   string
	value   string
	plain   bool // prose value instead of monospace
	tooltip string
	chip    bool
	chipBg  s.Color
	chipFg  s.Color
	end     func()
}

// detailFactsCard draws a bordered key-value card with standard inspector side
// margins: muted label on the left, prominent selectable value in the middle,
// and optional icon actions on the right.
func detailFactsCard(rows []detailFactRow) {
	if len(rows) == 0 {
		return
	}
	ui.Column().Style(
		s.Radius(9), s.Overflow(s.Clip),
		s.BorderWidth(1), s.BorderColor(pal.Line),
		s.Margin(0, 16, 6, 16),
	).Children(func() {
		for i, r := range rows {
			k := r.key
			if k == "" {
				k = "fact-" + strconv.Itoa(i)
			}
			row := ui.Row().Key(k).Style(s.Padding(7, 12), s.Gap(10), s.Align(s.Center))
			if i < len(rows)-1 {
				row.Style(s.BorderWidth(0, 0, 1, 0), s.BorderColor(pal.Line))
			}
			row.Children(func() {
				ui.Text(r.label).Style(s.Width(116), s.NoShrink(true), s.FontSize(12), s.TextColor(s.Palette.TextMuted))
				if r.chip {
					ui.Row().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
						aiTag(r.value, r.chipBg, r.chipFg)
					})
				} else {
					val := ui.Text(r.value).Selectable().Style(s.Grow(1), s.MinWidth(0))
					if r.plain {
						val.Style(s.FontSize(12))
					} else {
						val.Style(s.Font(FontMono), s.FontSize(11.5))
					}
					if r.tooltip != "" {
						val.Tooltip(r.tooltip)
					}
				}
				if r.end != nil {
					r.end()
				}
			})
		}
	})
}

// listRow is a row of a list card: a name, mono for a version, with a
// caption under it, and what end builds on the right.
func listRow(name string, mono bool, caption string, end func()) {
	drawListRow("", name, mono, caption, false, end)
}

// listRowWithTile is listRow with a 28x28 icon/logo tile on the left.
func listRowWithTile(iconKey, name string, mono bool, caption string, end func()) {
	drawListRow(iconKey, name, mono, caption, false, end)
}

func listRowWrapped(name, caption string, end func()) {
	drawListRow("", name, false, caption, true, end)
}

func drawListRow(iconKey, name string, mono bool, caption string, wrap bool, end func()) {
	ui.Row().Style(
		s.Gap(10), s.MinHeight(46), s.Padding(8, 12, 8, 14),
		s.Align(s.Center), s.BorderColor(pal.Line), s.BorderWidth(1, 0, 0, 0),
	).Children(func() {
		if iconKey != "" {
			entityTile(iconKey, 28)
		}
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
			n := ui.Text(name).Style(s.FontSize(13))
			if mono {
				n.Style(s.Font(FontMono))
			}
			if !wrap {
				tipIfTruncated(n.Style(s.SingleLine(true)), name)
			}
			if caption != "" {
				e := ui.Text(caption).Style(s.FontSize(11.5), s.TextColor(pal.TextFaint))
				if !wrap {
					tipIfTruncated(e.Style(s.SingleLine(true)), caption)
				}
			}
		})
		if end != nil {
			end()
		}
	})
}

// navListRow is a full-width clickable card row that navigates elsewhere, with
// subtle row hover feedback and a trailing chevron instead of a wide button.
// actionLabel sets the accessible name when non-empty.
func navListRow(key any, name, caption, actionLabel string, onClick func()) {
	label := actionLabel
	if label == "" {
		label = name
	}
	b := ui.ButtonBase().Group().Label(label).OnClick(onClick).Style(navListRowStyle)
	if key != nil && key != "" {
		b.Key(key)
	}
	b.Children(func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
			tipIfTruncated(ui.Text(name).Style(s.FontSize(13), s.SingleLine(true)), name)
			if caption != "" {
				tipIfTruncated(ui.Text(caption).Style(s.FontSize(11.5), s.TextColor(pal.TextFaint), s.SingleLine(true)), caption)
			}
		})
		ui.Icon(Icon("chevron-right")).Style(navListChevronStyle)
	})
}

// toggle is a switch, green when on as the designs have it: the theme's
// accent, Hearth's orange, is for buttons.
func toggle(key any, on *ui.Signal[bool]) ui.Element {
	sw := ui.Switch(on, "").Style(s.Radius(10), s.Checked(s.Background(s.Palette.Success)))
	if key != nil && key != "" {
		sw.Key(key)
	}
	return sw
}

// codeEditorBox renders a bordered rounded native editor.View synced with sig,
// with syntax highlighting for langFile (for example "AGENTS.md",
// "kubeconfig.yaml", or "value.json"), soft wrap, and Hearth's FontMono chrome.
func codeEditorBox(key, label, langFile, placeholder string, sig *ui.Signal[string], height float32, readOnly bool, onChange func()) ui.Element {
	buf := editor.NewBuffer(sig.Peek())
	if langFile != "" {
		if lang := editor.LanguageFor(langFile); lang != nil {
			buf.SetLanguage(lang)
		}
	}
	st := &editor.State{
		Buffer:          buf,
		Font:            editor.Font{Family: FontMono, Size: 12},
		LineHeight:      1.5,
		GutterDigits:    2,
		SoftWrap:        true,
		NoFolding:       true,
		NoScrollPastEnd: true,
		ReadOnly:        readOnly,
		Placeholder:     placeholder,
		Label:           label,
	}
	ui.Watch(st.Version, func(_, _ uint64) {
		cur := buf.String()
		if sig.Peek() != cur {
			sig.Set(cur)
			if onChange != nil {
				onChange()
			}
		}
	})
	ui.Watch(sig.Get, func(next, _ string) {
		if buf.String() != next {
			buf.Reset(next)
			st.Refresh()
		}
	})
	var view ui.Element
	ui.Box().Style(
		s.Width(s.Fill), s.Height(height), s.Radius(8), s.Overflow(s.Clip),
		s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(pal.ControlBorder),
	).Children(func() {
		view = editor.View(st).Key(key).Style(s.Width(s.Fill), s.Height(s.Fill))
	})
	return view
}

// toggleStatic renders a toggle with a fixed snapshot state (typically inside
// a Dynamic/DynamicOn that rebuilds when the state changes) and calls onToggle
// on user click, reverting until the real state flips. Unlike toggleAction, it
// creates no ui.Watch.
func toggleStatic(key any, on bool, onToggle func(bool)) ui.Element {
	sig := ui.NewSignal(on)
	return toggle(key, sig).OnChange(func() {
		next := sig.Peek()
		if onToggle != nil {
			onToggle(next)
		}
		sig.Set(on)
	})
}

// toggleAction renders a toggle whose state follows get via ui.Watch and calls
// onToggle on user change, reverting until the real state flips.
func toggleAction(key any, get func() bool, onToggle func(bool)) ui.Element {
	sig := ui.NewSignal(ui.Untrack(get))
	ui.Watch(get, func(v, _ bool) {
		sig.Set(v)
	})
	return toggle(key, sig).OnChange(func() {
		next := sig.Peek()
		if onToggle != nil {
			onToggle(next)
		}
		sig.Set(ui.Untrack(get))
	})
}

// stepper is a bordered numeric control [- | value | +] with centered minus
// and plus icon buttons, shared between Colima resource limits and Kubernetes
// replica scaling.
func stepper(value string, valueMinWidth float32, lessKey, moreKey, lessLabel, moreLabel string, lessOff, moreOff bool, onLess, onMore func()) {
	ui.Row().Style(
		s.Height(podActionHeight), s.Radius(6), s.Overflow(s.Clip),
		s.BorderWidth(1), s.BorderColor(pal.ControlBorder), s.Align(s.Center),
	).Children(func() {
		step := func(key, icon, label string, off bool, click func()) {
			b := ui.ButtonBase().Style(stepperBtnStyle).Label(label).Tooltip(label).
				Disabled(off).OnClick(click)
			if key != "" {
				b.Key(key)
			}
			b.Children(func() {
				ui.Icon(Icon(icon)).Style(s.Width(13), s.Height(13))
			})
		}
		step(lessKey, "minus", lessLabel, lessOff, onLess)
		ui.Row().Style(
			s.Height(podActionHeight), s.MinWidth(valueMinWidth), s.Padding(0, 8),
			s.Align(s.Center), s.Justify(s.Center),
			s.BorderColor(pal.ControlBorder), s.BorderWidth(0, 1, 0, 1),
		).Children(func() {
			ui.Text(value).Style(s.Font(FontMono), s.FontSize(12.5), s.SingleLine(true))
		})
		step(moreKey, "plus", moreLabel, moreOff, onMore)
	})
}

// cardNote is a list card's text in place of rows.
func cardNote(text string) {
	ui.Text(text).Style(
		s.FontSize(12), s.TextColor(s.Palette.TextMuted),
		s.Padding(12, 14),
		s.BorderColor(pal.Line), s.BorderWidth(1, 0, 0, 0),
	)
}

// stateText says whether a setting is on.
func stateText(on bool) {
	if on {
		ui.Text(locales.StateOn()).Style(s.FontSize(12), s.FontWeight(500), s.TextColor(pal.SuccessText), s.SingleLine(true))
		return
	}
	ui.Text(locales.StateOff()).Style(s.FontSize(12), s.TextColor(pal.TextFaint), s.SingleLine(true))
}

// pathCard shows how the terminal finds command: the copies in its PATH
// in order, as which -a lists them, the first used and the rest shadowed;
// and warnings when apps started outside the terminal run another one,
// and when another copy lies unused behind the first.
func pathCard(command string, ins []inventory.Installation, active int, home string) {
	ui.Column().Style(s.Gap(6)).Children(func() {
		ui.Row().Style(s.Gap(8), s.Padding(0, 4), s.Align(s.Center)).Children(func() {
			ui.Icon(Icon("terminal")).Style(s.Width(15), s.Height(15), s.TextColor(s.Palette.TextMuted))
			ui.Text(locales.HowTerminalFinds(command)).Style(s.FontSize(13.5), s.FontWeight(600), s.TextColor(s.Palette.Text), s.SingleLine(true))
		})
		ui.Column().Style(s.Gap(10), s.Padding(14), s.Radius(12), s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(pal.Divider)).Children(func() {
			entries := pathOrder(ins)
			ui.Column().Style(s.Gap(2), s.Padding(10, 6, 6, 6), s.Radius(9), s.Background(pal.RowHover), s.BorderWidth(1), s.BorderColor(pal.Line), s.Font(FontMono)).Children(func() {
				ui.Row().Style(s.Gap(6), s.Padding(0, 0, 4, 10)).Children(func() {
					ui.Text("$").Style(s.FontSize(12), s.TextColor(pal.TextFaint))
					ui.Text(whichAllCommand + " " + command).Style(s.FontSize(12))
				})
				if len(entries) == 0 {
					ui.Text(locales.PathEmpty(command)).Style(s.Font(FontSans), s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Padding(7, 10))
				}
				for n, i := range entries {
					in := ins[i]
					shown := in
					if in.Source.Shim && n == 0 && active >= 0 {
						shown = ins[active]
					}
					entry := ui.Row().Style(s.Gap(10), s.Padding(7, 10), s.Radius(6), s.Align(s.Center))
					color, tag, tagBg, tagText := s.Palette.TextMuted, locales.TagShadowed(), pal.Muted, s.Palette.TextMuted
					if n == 0 || i == active {
						entry.Style(s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(pal.Line))
						color, tag, tagBg, tagText = s.Palette.Text, locales.TagUsed(), pal.SuccessSoft, pal.SuccessText
					}
					if in.Stub {
						tag, tagBg, tagText = locales.TagStub(), pal.WarningSoft, pal.WarningText
					}
					entry.Children(func() {
						ui.Text(strconv.Itoa(n+1)).Style(s.FontSize(11.5), s.TextColor(pal.TextFaint))
						clipped(tilde(in.Path, home)).Style(s.FontSize(12), s.TextColor(color), s.Grow(1), s.MinWidth(0))
						if shown.Version != "" {
							ui.Text(copyVersion(shown)).Style(s.FontSize(11.5), s.TextColor(pal.TextFaint), s.SingleLine(true))
						}
						ui.Text(tag).Style(s.Font(FontSans), s.FontSize(10.5), s.FontWeight(500), s.TextColor(tagText), s.Padding(1, 6), s.Radius(5), s.Background(tagBg), s.SingleLine(true))
					})
				}
			})
			// That apps do not find the command is only worth knowing, as on
			// the overview.
			if active >= 0 && inventory.GUICopy(ins) < 0 {
				toolNote(locales.GuiNotFound(command))
			}
			for _, warning := range []string{guiWarning(ins, active), shadowWarning(ins, entries, active, home), stubWarning(ins, entries, home)} {
				if warning == "" {
					continue
				}
				warningRow(warning)
			}
		})
	})
}

// warningRow is a warning inside a card.
func warningRow(text string) {
	warningWith(text, nil)
}

// warningWith is warningRow with what action adds after the text, as a
// button; nil adds nothing.
func warningWith(text string, action func()) {
	ui.Row().Style(s.Gap(10), s.Padding(10, 10, 10, 12), s.Radius(9), s.Align(s.Center), s.Background(pal.WarningSoft), s.NoShrink(true)).Children(func() {
		ui.Icon(Icon("triangle-alert")).Style(s.Width(16), s.Height(16), s.NoShrink(true), s.TextColor(s.Palette.Warning))
		ui.Text(text).Style(s.FontSize(12), s.TextColor(pal.WarningText), s.Grow(1), s.MinWidth(0))
		if action != nil {
			action()
		}
	})
}

// infoBanner is a compact informational alert row with an info icon and an
// optional trailing action.
func infoBanner(text string, action func()) {
	ui.Row().Style(s.Gap(10), s.Padding(8, 12), s.Radius(9), s.Align(s.Center), s.Background(pal.InfoSoft), s.NoShrink(true)).Children(func() {
		ui.Icon(Icon("info")).Style(s.Width(15), s.Height(15), s.NoShrink(true), s.TextColor(pal.InfoText))
		ui.Text(text).Style(s.FontSize(12), s.TextColor(pal.InfoText), s.Grow(1), s.MinWidth(0))
		if action != nil {
			action()
		}
	})
}

// warningBanner is a two-line warning banner with a semibold title, concise
// metadata underneath, and an optional trailing action.
func warningBanner(title, meta string, action func()) {
	ui.Row().Style(s.Gap(12), s.Padding(11, 14), s.Radius(10), s.Align(s.Center), s.Background(pal.WarningSoft)).Children(func() {
		ui.Icon(Icon("triangle-alert")).Style(s.Width(16), s.Height(16), s.NoShrink(true), s.TextColor(s.Palette.Warning))
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			ui.Text(title).Style(s.FontSize(12.5), s.FontWeight(600), s.TextColor(pal.WarningText))
			if meta != "" {
				ui.Text(meta).Style(s.FontSize(11.5), s.TextColor(pal.WarningText.Alpha(0.78)))
			}
		})
		if action != nil {
			action()
		}
	})
}

// pathOrder returns the installations in the terminal's PATH, by index,
// in its order.
func pathOrder(ins []inventory.Installation) []int {
	var order []int
	for i, in := range ins {
		if in.OnPath > 0 {
			order = append(order, i)
		}
	}
	sort.Slice(order, func(a, b int) bool { return ins[order[a]].OnPath < ins[order[b]].OnPath })
	return order
}

// guiWarning tells, when apps started outside the terminal run another
// version of command than the terminal, which one; "" when they agree or
// find none.
func guiWarning(ins []inventory.Installation, active int) string {
	if active < 0 {
		return ""
	}
	gui := inventory.GUICopy(ins)
	switch {
	case gui < 0:
	case ins[gui].Version != ins[active].Version:
		return locales.GuiRunsOther(sourceName(ins[gui].Source), copyVersion(ins[gui]), copyVersion(ins[active]))
	}
	return ""
}

// shadowWarning tells of a copy in the terminal's PATH, entries in its
// order, that lies unused behind the first; "" for none. A shim first
// stands for its manager's copies, or delegates to active in system mode,
// neither of which is unused.
func shadowWarning(ins []inventory.Installation, entries []int, active int, home string) string {
	if len(entries) < 2 {
		return ""
	}
	first := ins[entries[0]]
	for _, i := range entries[1:] {
		in := ins[i]
		if i == active || in.Source.Shim || in.Stub || inventory.NeededBySystem(in) || first.Source.Shim && in.Source.Manager == first.Source.Manager {
			continue
		}
		return locales.CopyShadowed(sourceName(in.Source), copyVersion(in), tilde(filepath.Dir(first.Path), home))
	}
	return ""
}

// rowActions are a version's actions: copy its path, show it in the file
// manager, and a menu with those, and npm's settings for Node.
func (a *App) rowActions(in inventory.Installation) {
	if a.Shell == nil {
		return
	}
	c := ui.Current()
	path := copyPath(in)
	copyIt := func() {
		c.WriteClipboard(path)
		c.Toast(locales.PathCopied())
	}
	reveal := func() { a.Shell.ShowItemInFolder(in.RealPath) }
	ui.Row().Key("actions:"+in.RealPath).Style(s.Gap(2), s.NoShrink(true)).Children(func() {
		iconButton("copy", locales.CopyPath()).OnClick(copyIt)
		iconButton("folder-open", showInFolder()).OnClick(reveal)
		rowMenu(iconButton("ellipsis", locales.MoreActions()), func(m *ui.Menu) {
			m.Item(locales.CopyPath()).Icon(menuIcon("copy")).OnClick(copyIt)
			m.Item(showInFolder()).Icon(menuIcon("folder-open")).OnClick(reveal)
			if in.Tool == "node" && a.Home != "" {
				m.Item(locales.OpenNpmrc()).Icon(menuIcon("file-text")).OnClick(func() {
					a.openFile(filepath.Join(a.Home, ".npmrc"))
				})
			}
			if pm, pkg, ok := a.copyPackage(in); ok && a.packageCan(pm, pkg) {
				m.Separator()
				a.packageItems(m, pm, pkg)
			} else {
				a.versionMenu(m, in)
			}
			a.moveMenu(m, in)
		})
	})
}

// pathActions are a path's copy and reveal icon buttons, or an empty
// spacer of the same width when path is empty so table columns stay aligned.
// When Shell is nil, nothing is drawn.
func (a *App) pathActions(key, path string) {
	a.pathActionsOn(key, path, nil)
}

func (a *App) pathActionsOn(key, path string, onAct func()) {
	if a.Shell == nil {
		return
	}
	if path == "" {
		ui.Box().Style(s.Width(50), s.Height(24), s.NoShrink(true))
		return
	}
	c := ui.Current()
	ui.Row().Key("path-actions:"+key).Style(s.Gap(2), s.NoShrink(true)).Children(func() {
		iconButton("copy", locales.CopyPath()).OnClick(func() {
			if onAct != nil {
				onAct()
			}
			c.WriteClipboard(path)
			c.Toast(locales.PathCopied())
		})
		iconButton("folder-open", showInFolder()).OnClick(func() {
			if onAct != nil {
				onAct()
			}
			a.Shell.ShowItemInFolder(path)
		})
	})
}

// iconButton is a small button showing a Lucide icon, named by label.
func iconButton(icon, label string) ui.Element {
	return iconButtonTip(icon, label, label)
}

// iconButtonTip is iconButton with a distinct tooltip string.
func iconButtonTip(icon, label, tip string) ui.Element {
	return ui.ButtonBase().Label(label).Tooltip(tip).Style(iconBtnStyle).Children(func() {
		ui.Icon(Icon(icon)).Style(s.Width(14), s.Height(14))
	})
}

// hoverDangerIconButton is a 24x24 row icon button that stays quiet at rest
// and turns danger-colored on hover so long tables avoid a wall of red.
func hoverDangerIconButton(icon, label string, onClick func()) ui.Element {
	return ui.ButtonBase().Label(label).Tooltip(label).OnClick(onClick).Style(hoverDangerIconBtnStyle).Children(func() {
		ui.Icon(Icon(icon)).Style(s.Width(14), s.Height(14))
	})
}

// disabledIconButton renders a 24x24 muted, non-interactive row icon button
// so persistent action columns stay aligned without blank spacer gaps.
func disabledIconButton(icon, label string) ui.Element {
	return ui.ButtonBase().Style(iconBtnBaseStyle).
		Label(label).Tooltip(label).Disabled(true).DimDisabled(false).
		Children(func() {
			ui.Icon(Icon(icon)).Style(s.Width(14), s.Height(14), s.TextColor(pal.TextFaint), s.Opacity(0.45))
		})
}

// iconSpacer reserves one 24x24 slot for non-action alignment (e.g. a group
// header total aligned above rows that end in a trailing folder icon).
func iconSpacer() {
	ui.Box().Style(s.Width(24), s.Height(24), s.NoShrink(true))
}

// rowActionDivider draws a subtle vertical rule between a row's text action
// pill and its trailing icon button cluster.
func rowActionDivider() {
	ui.Box().Style(s.Width(1), s.Height(16), s.NoShrink(true), s.Margin(0, 2, 0, 2), s.Background(pal.Divider))
}

// copyPath is the path a version's copy action copies: what the table
// shows, in full.
func copyPath(in inventory.Installation) string {
	return displayPath(in, "")
}

// sourceBadge names what installed a copy: its manager in a badge, or a
// dash when nothing is known.
func sourceBadge(src inventory.Source) {
	if src.Kind == inventory.KindUnknown {
		ui.Text("—").Style(s.TextColor(pal.TextFaint))
		return
	}
	ui.Text(sourceName(src)).Style(
		s.Font(FontMono), s.FontSize(11), s.TextColor(pal.MonoText), s.SingleLine(true),
		s.Padding(2, 7), s.Radius(5),
		s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(pal.ControlBorder),
	)
}

// darkActionButton renders Hearth's high-contrast secondary action button
// ("Fix...", "Resolve...") using adaptive dark/light action tokens.
func darkActionButton(label string, height float32) ui.Element {
	if height <= 0 {
		height = controlHeight
	}
	r := float32(8)
	if height <= rowControlHeight {
		r = 6
	}
	return ui.Button("").Label(label).Style(
		s.Height(height),
		s.Padding(0, 10),
		s.Radius(r),
		s.NoShrink(true),
		s.Background(colorDarkActionBg),
		s.BorderColor(colorDarkActionBg),
		s.Hover(s.Background(colorDarkActionHov), s.BorderColor(colorDarkActionHov)),
		colorFade,
	).Children(func() {
		ui.Text(label).Style(s.FontSize(12), s.TextColor(colorDarkActionText), s.SingleLine(true))
	})
}

// envSemanticColors maps canonical environment names across Databases, Servers,
// and API workspaces to one consistent semantic color trio:
//   - prod              -> Danger (red)
//   - staging           -> Warning (amber)
//   - work              -> Info (blue)
//   - local / personal  -> Success (green)
func envSemanticColors(env string) (dot, bg, fg s.Color) {
	switch strings.ToLower(strings.TrimSpace(env)) {
	case "prod", "production":
		return s.Palette.Danger, pal.DangerSoft, pal.DangerText
	case "staging", "stage":
		return s.Palette.Warning, pal.WarningSoft, pal.WarningText
	case "work":
		return pal.Info, pal.InfoSoft, pal.InfoText
	default:
		return s.Palette.Success, pal.SuccessSoft, pal.SuccessText
	}
}

// chip is a status: a dot and a text on a soft background.
func chip(dot, bg, text s.Color, label string) ui.Element {
	return ui.Row().Style(s.Gap(5), s.Padding(2, 6), s.Radius(6), s.Align(s.Center), s.Background(bg)).Children(func() {
		ui.Box().Style(s.Width(5), s.Height(5), s.Radius(2.5), s.Background(dot))
		ui.Text(label).Style(s.FontSize(11), s.TextColor(text), s.SingleLine(true))
	})
}

// listed returns the installations the table lists, by index: all but
// the managers' shims, which stand for another copy.
func listed(ins []inventory.Installation) []int {
	var rows []int
	for i, in := range ins {
		if !in.Source.Shim && !in.Stub {
			rows = append(rows, i)
		}
	}
	return rows
}

// sourceNames lists where the copies at rows came from, each once, the
// active one's first.
func sourceNames(ins []inventory.Installation, rows []int, active int) []string {
	var names []string
	seen := map[string]bool{}
	add := func(src inventory.Source) {
		if n := sourceName(src); !seen[n] {
			seen[n] = true
			names = append(names, n)
		}
	}
	if active >= 0 {
		add(ins[active].Source)
	}
	for _, i := range rows {
		add(ins[i].Source)
	}
	return names
}

// sourceName is what put a copy there, in a word: the manager, or the
// kind of place for a copy no manager keeps.
func sourceName(src inventory.Source) string {
	switch {
	case src.Manager == inventory.ScriptInstall:
		return locales.SourceScript()
	case src.Manager != "":
		return src.Manager
	case src.Kind == inventory.KindInstaller:
		return locales.SourceInstaller()
	case src.Kind == inventory.KindSystem:
		return locales.SourceSystem()
	}
	return locales.SourceOther()
}

// displayPath is where a copy lies, home shortened to ~: a version
// manager's directory of the version, or the path found.
func displayPath(in inventory.Installation, home string) string {
	p := in.Path
	if in.Source.Kind == inventory.KindVersionManager && in.Source.Root != "" && in.Tool != "dotnet" && in.Tool != "dotnet-runtime" {
		p = in.Source.Root
	}
	return tilde(p, home)
}

// tilde shortens home at the start of p to ~.
func tilde(p, home string) string {
	if home == "" {
		return p
	}
	if p == home || strings.HasPrefix(p, home+"/") || strings.HasPrefix(p, home+`\`) {
		return "~" + p[len(home):]
	}
	hp, pp := filepath.ToSlash(home), filepath.ToSlash(p)
	if pp == hp || strings.HasPrefix(pp, hp+"/") {
		return "~" + p[len(home):]
	}
	return p
}

// versionText shows a version as Node does, v22.12.0.
func versionText(v string) string {
	if v == "" {
		return locales.UnknownVersion()
	}
	return "v" + v
}

// copyVersion shows a copy's version as its tool does: go1.23.4 for Go,
// 3.13.1 for Python, stable 1.84.0 for a Rust toolchain, v22.12.0 for
// the rest.
func copyVersion(in inventory.Installation) string {
	switch {
	case in.Version == "":
		return versionText(in.Version)
	case in.Tool == "dotnet":
		return "SDK " + in.Version
	case in.Tool == "dotnet-runtime":
		return "Runtime " + in.Version
	case in.Tool == "go":
		return "go" + in.Version
	case in.Tool == "docker" || in.Tool == "python" || in.Tool == "php" || in.Tool == "java" || in.Tool == "ruby" || in.Tool == "cpp":
		return in.Version
	case in.Tool == "rust":
		switch ch := rustChannel(in); ch {
		case "nightly":
			return ch
		case "stable", "beta":
			return ch + " " + in.Version
		}
		return in.Version
	}
	return versionText(in.Version)
}

// stubWarning tells of a stub in the terminal's PATH, entries in its
// order, that does not run the tool: what it does instead; "" for none.
func stubWarning(ins []inventory.Installation, entries []int, home string) string {
	for _, i := range entries {
		if in := ins[i]; in.Stub {
			if in.Tool == "java" {
				return locales.JavaStubWarning()
			}
			if strings.Contains(strings.ToLower(in.Path), `\windowsapps\`) {
				if in.OnPath == 1 {
					return locales.StubStoreFirstWarning(tilde(in.Path, home))
				}
				return locales.StubStoreWarning(tilde(in.Path, home))
			}
			return locales.StubCltWarning(in.Path, filepath.Base(in.Path))
		}
	}
	return ""
}
