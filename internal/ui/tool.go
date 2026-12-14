package ui

import (
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/locales"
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
func (a *App) toolEmpty(c *ui.Context, id, name string) {
	a.toolEmptyWith(c, id, name, nil)
}

// toolEmptyWith is toolEmpty with an optional extra action button rendered
// below the empty-state message.
func (a *App) toolEmptyWith(c *ui.Context, id, name string, action func()) {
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
	ui.Column(c).Grow(1).Center().Gap(8).Padding(0, 28).Children(func() {
		ui.Icon(c, mustIcon(toolIcon(id))).Size(28, 28).TextColor(Colors(c.Theme()).TextFaint)
		ui.Text(c, text).TextColor(c.Theme().TextMuted).TextAlign(ui.Center)
		install, named := emptyInstalls[id]
		if !named {
			install = id
		}
		a.installPrimary(c, install)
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
func toolHead(c *ui.Context, id, name string, badge func(), subtitle string, cards func()) {
	headRow(c, func() {
		toolLogo(c, id, 48)
		ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, name).FontSize(22).FontWeight(600).SingleLine()
				badge()
			})
			ui.Text(c, subtitle).FontSize(12.5).TextColor(c.Theme().TextMuted).SingleLine()
		})
	}, cards)
}

// headRow is the top of a page: lead, its tile and title, with the cards
// of where things stand beside it, or under it across the width in a
// narrow window.
func headRow(c *ui.Context, lead, cards func()) {
	if narrow(c) {
		ui.Column(c).Gap(14).Children(func() {
			ui.Row(c).Gap(14).AlignItems(ui.Center).Children(lead)
			ui.Row(c).Gap(8).Children(cards)
		})
		return
	}
	ui.Row(c).Gap(14).AlignItems(ui.Center).Children(func() {
		lead()
		ui.Row(c).Gap(8).Shrink(0).Children(cards)
	})
}

// toolNote is a line of explanation under a table, after an info icon.
func toolNote(c *ui.Context, text string) {
	t := c.Theme()
	ui.Row(c).Gap(8).Padding(0, 4).AlignItems(ui.Start).Children(func() {
		ui.Icon(c, Icon("info")).Size(14, 14).Shrink(0).TextColor(Colors(t).TextFaint)
		ui.Text(c, text).FontSize(12).TextColor(t.TextMuted).Grow(1).MinWidth(0)
	})
}

// globalsCard lists packages installed globally under title, aside saying
// by what, or says empty without any.
func globalsCard(c *ui.Context, title, empty string, pkgs []inventory.Package, aside string) {
	pal := Colors(c.Theme())
	listCard(c, title, aside, func() {
		for _, p := range pkgs {
			caption := p.Module
			if len(p.Commands) > 0 {
				caption = locales.PackageCommands(strings.Join(p.Commands, ", "))
			}
			listRow(c, p.Name, false, caption, func() {
				ui.Text(c, p.Version).Font(FontMono).FontSize(11.5).TextColor(pal.TextFaint).SingleLine()
			})
		}
		if len(pkgs) == 0 {
			cardNote(c, empty)
		}
	})
}

// managedGlobalsCard is globalsCard with an overflow menu for updating or
// removing packages owned by a supported global package manager.
func (a *App) managedGlobalsCard(c *ui.Context, tool, title, empty string, pkgs []inventory.Package, aside string) {
	pal := Colors(c.Theme())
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
	listCard(c, title, aside, func() {
		for i, r := range rows {
			pkg := r.pkg
			caption := pkg.Module
			if len(pkg.Commands) > 0 {
				caption = locales.PackageCommands(strings.Join(pkg.Commands, ", "))
			}
			listRow(c, pkg.Name, false, caption, func() {
				ui.Text(c, pkg.Version).Font(FontMono).FontSize(11.5).TextColor(pal.TextFaint).SingleLine()
				switch {
				case r.canUpdate || r.canRemove:
					rowMenu(c, iconButton(c.Key("pkg-menu:"+strconv.Itoa(i)+":"+pkg.Manager+":"+pkg.Name), "ellipsis", locales.MoreActions()), func(m *ui.Menu) {
						if r.canUpdate && m.Item(locales.GlobalPkgUpdateAction()).Icon(menuIcon("circle-arrow-up")).Chosen() {
							a.Propose(r.updatePlan)
						}
						if r.canRemove {
							if r.canUpdate {
								m.Separator()
							}
							if dangerItem(m.Item(locales.RemoveEllipsis()).Icon(menuIcon("trash-2"))).Chosen() {
								a.Propose(r.removePlan)
							}
						}
					})
				case anyActions:
					disabledIconButton(c.Key("pkg-menu:"+strconv.Itoa(i)+":"+pkg.Manager+":"+pkg.Name), "ellipsis", locales.MoreActions())
				}
			})
		}
		if len(pkgs) == 0 {
			cardNote(c, empty)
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
func kpiStrip(c *ui.Context, cards func()) {
	pal := Colors(c.Theme())
	r := ui.Row(c).Gap(1).Radius(12).Clip().
		Background(pal.Line).BorderWidth(1).BorderColor(pal.Divider)
	if narrow(c) {
		r.Wrap()
	}
	r.Children(cards)
}

// stateCard is one of the toolHead's compact cards: a dot and a label, a value
// and a caption.
func stateCard(c *ui.Context, dot ui.Color, label, value, caption string) {
	t := c.Theme()
	pal := Colors(t)
	e := ui.Column(c.Key("state-card:"+label)).Transition(stateCardMotion).MinWidth(128).Gap(3).Padding(10, 14)
	if narrow(c) {
		e.Grow(1).Basis(0)
	} else {
		e.MaxWidth(240)
	}
	e.Radius(12).Background(t.Background).
		BorderWidth(1).BorderColor(pal.Divider).Children(func() {
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Box(c).Size(7, 7).Radius(3.5).Background(dot)
			ui.Text(c, label).FontSize(11.5).TextColor(t.TextMuted).SingleLine()
		})
		clipped(c, value).Font(FontMono).FontSize(14).ContentTransition(ui.ContentTransition{Numeric: true})
		clipped(c, caption).FontSize(10.5).TextColor(pal.TextFaint)
	})
}

// kpiCard is a compact 2-line metric cell inside kpiStrip, placing the caption
// inline on the value baseline to avoid tall mostly-empty boxes.
func kpiCard(c *ui.Context, dot ui.Color, label, value, caption string) {
	ui.Column(c.Key("state-card:"+label)).Transition(stateCardMotion).
		MinWidth(148).Grow(1).Basis(0).Gap(3).Padding(8, 14).Background(c.Theme().Background).Children(func() {
		kpiCardContent(c, dot, label, value, caption)
	})
}

func kpiCardContent(c *ui.Context, dot ui.Color, label, value, caption string) {
	t := c.Theme()
	pal := Colors(t)
	ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
		ui.Box(c).Size(6.5, 6.5).Radius(3.25).Background(dot).Shrink(0)
		clipped(c, label).FontSize(11).TextColor(t.TextMuted)
	})
	ui.Row(c).Gap(7).AlignItems(ui.Baseline).MinWidth(0).Children(func() {
		clippedTip(c, value, "", 14.5, 600).Shrink(0).ContentTransition(ui.ContentTransition{Numeric: true})
		if caption != "" {
			clippedTip(c, caption, "", 11, 0).TextColor(pal.TextFaint).Grow(1).MinWidth(0)
		}
	})
}

// narrowWidth is the window's width under which a page's side column goes
// under the main one, which keeps names and paths in the tables whole.
const narrowWidth = 1180

// narrow reports a window too narrow for a side column.
func narrow(c *ui.Context) bool {
	w, _ := c.Size()
	return w > 0 && w < narrowWidth
}

// columns lays out a page's main column and its side column of cards:
// side by side, or one under the other in a narrow window. side may be nil.
func columns(c *ui.Context, gap float32, main, side func()) {
	wide := !narrow(c)
	var outer ui.Element
	if wide {
		outer = ui.Row(c).Gap(18).AlignItems(ui.Start)
	} else {
		outer = ui.Column(c).Gap(18).AlignItems(ui.Stretch)
	}
	outer.Children(func() {
		m := ui.Column(c).MinWidth(0).Gap(gap)
		if wide {
			m.Grow(1)
		}
		m.Children(main)
		if side == nil {
			return
		}
		s := ui.Column(c).Gap(14)
		if wide {
			s.Width(342).Shrink(0)
		}
		s.Children(side)
	})
}

// clipped is s on one line, cut with "…" where it does not fit.
func clipped(c *ui.Context, s string) ui.Element {
	return ui.Text(c, s).SingleLine()
}

// tipIfTruncated attaches tip as a tooltip only when e's single-line text
// was cut with "…" on the previous frame.
func tipIfTruncated(e ui.Element, tip string) ui.Element {
	if tip != "" && e.Truncated() {
		e.Tooltip(tip)
	}
	return e
}

// clippedTip is clipped(c, s) with a tooltip that shows s only when the
// text was cut with "…" on the previous frame.
func clippedTip(c *ui.Context, s, font string, size float32, weight int) ui.Element {
	e := ui.Text(c, s).SingleLine()
	if font != "" {
		e.Font(font)
	}
	if size > 0 {
		e.FontSize(size)
	}
	if weight != 0 {
		e.FontWeight(weight)
	}
	return tipIfTruncated(e, s)
}

// nameWidth is the width of a table's column of names, as packages' and
// containers': a share of the table, for its names are as long as people
// make them.
func nameWidth(c *ui.Context) float32 {
	w, _ := c.Size()
	table := w - 245 - 56 // the sidebar and the page's padding
	if !narrow(c) {
		table -= 342 + 18 // the side column
	}
	return min(max(table*0.3, 130), 240)
}

// detailColumn is the column of the item chosen in a list beside it, as
// on the Skills and MCP pages; in a narrow window the two share the width.
func detailColumn(c *ui.Context) ui.Element {
	if narrow(c) {
		return ui.Column(c).Grow(1).Basis(0).MinWidth(0)
	}
	return ui.Column(c).Width(422).Shrink(0)
}

// toolTabs switches a tool page, *tab, between the installed versions,
// the ones available, the projects and PATH.
func toolTabs(c *ui.Context, key string, tab *int, installed, projectsCount int) {
	t := c.Theme()
	pal := Colors(t)
	labels := []string{locales.Installed(), locales.Available(), locales.ProjectsTitle(), "PATH"}
	ui.Row(c).Children(func() {
		seg := ui.SegmentedBase(c.Key(key), tab, len(labels))
		seg.Track.Gap(2).Padding(2).Radius(8).Background(pal.Muted).Children(func() {
			var activeEl ui.Element
			hasActive := false
			for i, label := range labels {
				s := seg.Segment(i).Gap(5).Padding(5, 12).Radius(6).AlignItems(ui.Center).Label(label)
				color := t.TextMuted
				if i == *tab {
					activeEl = s
					hasActive = true
					if !canSlideIndicator(seg.Track, s) {
						s.Background(t.Background).Shadow(0, 1, 2, 0, t.Text.Alpha(0.1))
					}
					color = t.Text
				}
				s.Children(func() {
					ui.Text(c, label).FontSize(12.5).TextColor(color).SingleLine()
					if i == 0 {
						ui.Text(c, strconv.Itoa(installed)).FontSize(11.5).TextColor(pal.TextFaint)
					} else if i == 2 && projectsCount > 0 {
						ui.Text(c, strconv.Itoa(projectsCount)).FontSize(11.5).TextColor(pal.TextFaint)
					}
				})
			}
			if hasActive {
				slidingIndicator(c, key, seg.Track, activeEl, 0, func(pill ui.Element) {
					pill.Radius(6).Background(t.Background).Shadow(0, 1, 2, 0, t.Text.Alpha(0.1))
				})
			}
		})
	})
}

// versionTable lists the installed versions, rows indexing ins: the
// version and its channel, the source, the path and chips of its use.
// channel tells a copy's release channel, or how it came, and whether its
// support has ended. The row of the copy the terminal runs, active, stands
// out.
func (a *App) versionTable(c *ui.Context, ins []inventory.Installation, rows []int, active int, channel func(in inventory.Installation) (string, bool)) {
	home := a.Home
	t := c.Theme()
	pal := Colors(t)
	verW, statusW, srcW := float32(116), float32(122), float32(88)
	if narrow(c) {
		verW, statusW, srcW = 104, 108, 80
	}
	ui.Column(c).Radius(12).Clip().Background(t.Background).BorderWidth(1).BorderColor(pal.Divider).Children(func() {
		ui.Row(c).Gap(10).Padding(9, 12, 9, 16).Children(func() {
			for _, h := range []struct {
				title string
				width float32
			}{
				{locales.ColumnVersion(), verW},
				{locales.KubeClusterStatus(), statusW},
				{locales.ColumnSource(), srcW},
				{locales.ColumnFilePath(), 0},
			} {
				e := ui.Text(c, h.title).FontSize(11.5).FontWeight(600).TextColor(pal.TextFaint).SingleLine()
				if h.width > 0 {
					e.Width(h.width).Shrink(0)
				} else {
					e.Grow(1).MinWidth(0)
				}
			}
			if a.Shell != nil {
				ui.Box(c).Width(76).Shrink(0)
			}
		})
		for _, i := range rows {
			in := ins[i]
			ch, ended := channel(in)
			row := ui.Row(c).Gap(10).Padding(12, 12, 12, 16).AlignItems(ui.Center).
				BorderWidth(1, 0, 0, 0).BorderColor(pal.Line)
			row.Children(func() {
				ui.Column(c).Width(verW).Shrink(0).Gap(2).Children(func() {
					ui.Text(c, copyVersion(in)).Font(FontMono).FontSize(13.5).SingleLine()
					if ch != "" {
						clipped(c, ch).FontSize(11.5).TextColor(pal.TextFaint)
					}
				})
				ui.Row(c).Width(statusW).Shrink(0).Gap(5).Wrap().AlignItems(ui.Center).Children(func() {
					hasChip := false
					if in.Java != nil && in.Java.Home == a.javaHome() {
						chip(c, t.Warning, pal.WarningSoft, pal.WarningText, locales.JavaHomeChip())
						hasChip = true
					}
					if in.Default {
						chip(c, pal.TextFaint, pal.Muted, pal.MonoText, locales.ChipDefault())
						hasChip = true
					}
					switch {
					case i == active:
						chip(c, t.Success, pal.SuccessSoft, pal.SuccessText, locales.ChipInPath())
						hasChip = true
					case in.OnPath > 0 && !inventory.NeededBySystem(in):
						chip(c, t.Warning, pal.WarningSoft, pal.WarningText, locales.ChipDuplicate())
						hasChip = true
					}
					if ended {
						chip(c, t.Warning, pal.WarningSoft, pal.WarningText, locales.ChipSupportEnded())
						hasChip = true
					}
					if inventory.NeededBySystem(in) {
						chip(c, pal.TextFaint, pal.Muted, pal.MonoText, locales.ChipSystem())
						hasChip = true
					}
					if !hasChip {
						ui.Text(c, "—").FontSize(11.5).TextColor(pal.TextFaint).SingleLine()
					}
				})
				ui.Row(c).Width(srcW).Shrink(0).Children(func() { sourceBadge(c, in.Source) })
				p := displayPath(in, home)
				clippedTip(c, p, FontMono, 11.5, 0).TextColor(t.TextMuted).Grow(1).MinWidth(0)
				a.rowActions(c, in)
			})
		}
	})
}

// managerCard shows every version manager found for the tool and how each
// is set up, with the active copy's manager first, or says there is none
// and Hearth will use mise; extra adds rows for the copy in use on the
// first card.
func (a *App) managerCard(c *ui.Context, st inventory.ToolState, rows []int, active int, extra func(*ui.Context, inventory.Installation)) {
	ins := st.Installations
	if len(st.Managers) == 0 {
		listCard(c, locales.VersionManager(), "", func() {
			if names := sourceNames(ins, rows, active); len(names) > 0 {
				note := locales.NoVersionManager(toolTitle(st.Tool), strings.Join(names, ", "))
				// PHP and the like do not install through mise.
				if _, ok := ops.VersionPlan(ops.VersionInstall, ops.VersionTarget{Tool: st.Tool, Manager: "mise", Version: "0"}, nil); !ok {
					note = locales.NoVersionManagerOwn(toolTitle(st.Tool), strings.Join(names, ", "))
				}
				cardNote(c, note)
			} else {
				cardNote(c, locales.NoVersionManagerNone(toolTitle(st.Tool)))
			}
			if active >= 0 && extra != nil {
				extra(c, ins[active])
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
		listCard(c, locales.VersionManager()+" · "+m.Name, m.Version, func() {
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
				listRow(c, locales.DefaultVersion(), false, "", func() {
					ui.Text(c, def).Font(FontMono).FontSize(12).TextColor(Colors(c.Theme()).MonoText).SingleLine()
				})
			}
			if title, caption := hookup(m); title != "" {
				listRow(c, title, false, caption, func() { stateText(c, true) })
			}
			// Hooked in for the apps alone, mise still does not switch
			// versions in the terminal.
			if m.Name == "mise" && !m.Activated && !m.Shims && a.BuildPlan != nil {
				listRowWrapped(c, locales.MiseHook(), locales.MiseNotHooked(), func() {
					ui.Button(c.Key("mise-setup:"+st.Tool), locales.MiseSetUp()).Shrink(0).OnClick(a.setUpMise)
				})
			}
			if m.ConfigPath != "" {
				cfgPath := m.ConfigPath
				listRow(c, locales.ManagerGlobalConfig(), false, tilde(cfgPath, a.Home), func() {
					ui.Row(c).Gap(2).AlignItems(ui.Center).Children(func() {
						if a.canOpenFile() {
							iconButton(c.Key("mgr-open:"+m.Name), "external-link", locales.OpenFile(filepath.Base(cfgPath))).
								OnClick(func() { a.openFile(c, cfgPath) })
						}
						a.pathActions(c, "mgr-cfg:"+m.Name, cfgPath)
					})
				})
			}
			for _, setting := range managerSettings(m) {
				listRow(c, setting.title, false, setting.caption, func() { stateText(c, setting.on) })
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
				listRow(c, locales.SwitchOnCd(), false, caption, func() { stateText(c, m.SwitchOnCD) })
			}
			if idx == 0 && active >= 0 && extra != nil {
				extra(c, ins[active])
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
func listCard(c *ui.Context, title, aside string, rows func()) {
	var headerAside func()
	if aside != "" {
		headerAside = func() {
			ui.Text(c, aside).Font(FontMono).FontSize(11).TextColor(Colors(c.Theme()).TextFaint).SingleLine()
		}
	}
	listCardHeader(c, title, headerAside, rows)
}

// listCardHeader renders a section title + optional aside directly on Canvas
// above a 12px-radius white island containing rows.
func listCardHeader(c *ui.Context, title string, aside func(), rows func()) {
	t := c.Theme()
	pal := Colors(t)
	ui.Column(c).Gap(6).Children(func() {
		ui.Row(c).Gap(8).Padding(0, 4).AlignItems(ui.Center).Children(func() {
			ui.Text(c, title).FontSize(13.5).FontWeight(600).TextColor(t.Text).Grow(1).MinWidth(0).SingleLine()
			if aside != nil {
				aside()
			}
		})
		ui.Column(c).Radius(12).Clip().Background(t.Background).BorderWidth(1).BorderColor(pal.Divider).Children(func() {
			ui.Column(c).Margin(-1, 0, 0, 0).Children(rows)
		})
	})
}

// entityTile renders a bordered square tile containing a colored brand logo
// ("brand/<slug>") or a Lucide icon ("lucide/<name>"). Large hero tiles sit
// directly on Canvas and use a crisp white surface; compact row tiles sit
// inside white cards and use a subtle inset surface.
func entityTile(c *ui.Context, iconKey string, size float32) {
	t := c.Theme()
	pal := Colors(t)
	bg, border := pal.Subtle, pal.Line
	if size >= 40 {
		bg, border = t.Background, pal.Divider
	}
	ui.Box(c).Size(size, size).Shrink(0).Radius(size / 4).Center().Background(bg).
		BorderWidth(1).BorderColor(border).Children(func() {
		iconOrLogo(c, iconKey, size*0.57, t.TextMuted)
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
	chipBg  ui.Color
	chipFg  ui.Color
	end     func()
}

// detailFactsCard draws a bordered key-value card with standard inspector side
// margins: muted label on the left, prominent selectable value in the middle,
// and optional icon actions on the right.
func detailFactsCard(c *ui.Context, rows []detailFactRow) {
	if len(rows) == 0 {
		return
	}
	t := c.Theme()
	pal := Colors(t)
	box := ui.Column(c).Radius(9).Clip().BorderWidth(1).BorderColor(pal.Line).Margin(0, 16, 6, 16)
	box.Children(func() {
		for i, r := range rows {
			k := r.key
			if k == "" {
				k = "fact-" + strconv.Itoa(i)
			}
			row := ui.Row(c.Key(k)).Padding(7, 12).Gap(10).AlignItems(ui.Center)
			if i < len(rows)-1 {
				row.BorderWidth(0, 0, 1, 0).BorderColor(pal.Line)
			}
			row.Children(func() {
				ui.Text(c, r.label).Width(116).Shrink(0).FontSize(12).TextColor(t.TextMuted).Wrap()
				if r.chip {
					ui.Row(c).Grow(1).MinWidth(0).Children(func() {
						aiTag(c, r.value, r.chipBg, r.chipFg)
					})
				} else {
					val := ui.Text(c, r.value).Grow(1).MinWidth(0).Wrap().Selectable()
					if r.plain {
						val.FontSize(12)
					} else {
						val.Font(FontMono).FontSize(11.5)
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
func listRow(c *ui.Context, name string, mono bool, caption string, end func()) {
	drawListRow(c, "", name, mono, caption, false, end)
}

// listRowWithTile is listRow with a 28x28 icon/logo tile on the left.
func listRowWithTile(c *ui.Context, iconKey, name string, mono bool, caption string, end func()) {
	drawListRow(c, iconKey, name, mono, caption, false, end)
}

func listRowWrapped(c *ui.Context, name, caption string, end func()) {
	drawListRow(c, "", name, false, caption, true, end)
}

func drawListRow(c *ui.Context, iconKey, name string, mono bool, caption string, wrap bool, end func()) {
	pal := Colors(c.Theme())
	ui.Row(c).Gap(10).MinHeight(46).Padding(8, 12, 8, 14).AlignItems(ui.Center).
		BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).Children(func() {
		if iconKey != "" {
			entityTile(c, iconKey, 28)
		}
		ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
			n := ui.Text(c, name).FontSize(13)
			if mono {
				n.Font(FontMono)
			}
			if wrap {
				n.Wrap()
			} else {
				tipIfTruncated(n.SingleLine(), name)
			}
			if caption != "" {
				e := ui.Text(c, caption).FontSize(11.5).TextColor(pal.TextFaint)
				if wrap {
					e.Wrap()
				} else {
					tipIfTruncated(e.SingleLine(), caption)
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
func navListRow(c *ui.Context, key any, name, caption, actionLabel string, onClick func()) {
	t := c.Theme()
	pal := Colors(t)
	label := actionLabel
	if label == "" {
		label = name
	}
	b := ui.ButtonBase(c.Key(key)).Row().Gap(10).MinHeight(46).Padding(8, 12, 8, 14).AlignItems(ui.Center).
		BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).Label(label).Transition(colorFade).OnClick(onClick)
	chevColor := pal.TextFaint
	if b.Hovered() {
		b.Background(pal.RowHover)
		chevColor = t.Text
	}
	b.Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
			tipIfTruncated(ui.Text(c, name).FontSize(13).SingleLine(), name)
			if caption != "" {
				tipIfTruncated(ui.Text(c, caption).FontSize(11.5).TextColor(pal.TextFaint).SingleLine(), caption)
			}
		})
		ui.Icon(c, Icon("chevron-right")).Size(14, 14).Shrink(0).TextColor(chevColor)
	})
}

// toggle is a switch, green when on as the designs have it: the theme's
// accent, Hearth's orange, is for buttons.
func toggle(c *ui.Context, key any, on *bool) ui.Element {
	sw := ui.Switch(c.Key(key), on)
	if *on {
		sw.Background(c.Theme().Success)
	}
	return sw
}

// stepper is a bordered numeric control [- | value | +] with centered minus
// and plus icon buttons, shared between Colima resource limits and Kubernetes
// replica scaling.
func stepper(c *ui.Context, value string, valueMinWidth float32, lessKey, moreKey, lessLabel, moreLabel string, lessOff, moreOff bool, onLess, onMore func()) {
	t := c.Theme()
	pal := Colors(t)
	ui.Row(c).Height(podActionHeight).Radius(6).Clip().BorderWidth(1).BorderColor(pal.ControlBorder).AlignItems(ui.Center).
		Children(func() {
			step := func(key, icon, label string, off bool, click func()) {
				b := ui.ButtonBase(c.Key(key)).Size(28, podActionHeight).Center().Label(label).Tooltip(label).
					Disabled(off).OnClick(click)
				color := t.Text
				switch {
				case off:
					color = pal.TextFaint
				case b.Hovered():
					b.Background(pal.Muted)
				}
				b.Children(func() { ui.Icon(c, Icon(icon)).Size(13, 13).TextColor(color) })
			}
			step(lessKey, "minus", lessLabel, lessOff, onLess)
			ui.Row(c).Height(podActionHeight).MinWidth(valueMinWidth).Padding(0, 8).AlignItems(ui.Center).Justify(ui.Center).
				BorderWidth(0, 1, 0, 1).BorderColor(pal.ControlBorder).Children(func() {
				ui.Text(c, value).Font(FontMono).FontSize(12.5).SingleLine()
			})
			step(moreKey, "plus", moreLabel, moreOff, onMore)
		})
}

// cardNote is a list card's text in place of rows.
func cardNote(c *ui.Context, text string) {
	ui.Text(c, text).FontSize(12).TextColor(c.Theme().TextMuted).Padding(10, 14, 14, 14).
		BorderWidth(1, 0, 0, 0).BorderColor(Colors(c.Theme()).Line)
}

// stateText says whether a setting is on.
func stateText(c *ui.Context, on bool) {
	pal := Colors(c.Theme())
	if on {
		ui.Text(c, locales.StateOn()).FontSize(12).FontWeight(500).TextColor(pal.SuccessText).SingleLine()
		return
	}
	ui.Text(c, locales.StateOff()).FontSize(12).TextColor(pal.TextFaint).SingleLine()
}

// pathCard shows how the terminal finds command: the copies in its PATH
// in order, as which -a lists them, the first used and the rest shadowed;
// and warnings when apps started outside the terminal run another one,
// and when another copy lies unused behind the first.
func pathCard(c *ui.Context, command string, ins []inventory.Installation, active int, home string) {
	t := c.Theme()
	pal := Colors(t)
	ui.Column(c).Gap(6).Children(func() {
		ui.Row(c).Gap(8).Padding(0, 4).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, Icon("terminal")).Size(15, 15).TextColor(t.TextMuted)
			ui.Text(c, locales.HowTerminalFinds(command)).FontSize(13.5).FontWeight(600).TextColor(t.Text).SingleLine()
		})
		ui.Column(c).Gap(10).Padding(14).Radius(12).Background(t.Background).
			BorderWidth(1).BorderColor(pal.Divider).Children(func() {
			entries := pathOrder(ins)
			ui.Column(c).Gap(2).Padding(10, 6, 6, 6).Radius(9).Background(pal.RowHover).
				BorderWidth(1).BorderColor(pal.Line).Font(FontMono).Children(func() {
				ui.Row(c).Gap(6).Padding(0, 0, 4, 10).Children(func() {
					ui.Text(c, "$").FontSize(12).TextColor(pal.TextFaint)
					ui.Text(c, whichAllCommand+" "+command).FontSize(12)
				})
				if len(entries) == 0 {
					ui.Text(c, locales.PathEmpty(command)).Font(FontSans).FontSize(12).TextColor(t.TextMuted).Padding(7, 10)
				}
				for n, i := range entries {
					in := ins[i]
					shown := in
					if in.Source.Shim && n == 0 && active >= 0 {
						shown = ins[active]
					}
					entry := ui.Row(c).Gap(10).Padding(7, 10).Radius(6).AlignItems(ui.Center)
					color, tag, tagBg, tagText := t.TextMuted, locales.TagShadowed(), pal.Muted, t.TextMuted
					if n == 0 || i == active {
						entry.Background(t.Background).BorderWidth(1).BorderColor(pal.Line)
						color, tag, tagBg, tagText = t.Text, locales.TagUsed(), pal.SuccessSoft, pal.SuccessText
					}
					if in.Stub {
						tag, tagBg, tagText = locales.TagStub(), pal.WarningSoft, pal.WarningText
					}
					entry.Children(func() {
						ui.Text(c, strconv.Itoa(n+1)).FontSize(11.5).TextColor(pal.TextFaint)
						clipped(c, tilde(in.Path, home)).FontSize(12).TextColor(color).Grow(1).MinWidth(0)
						if shown.Version != "" {
							ui.Text(c, copyVersion(shown)).FontSize(11.5).TextColor(pal.TextFaint).SingleLine()
						}
						ui.Text(c, tag).Font(FontSans).FontSize(10.5).FontWeight(500).TextColor(tagText).
							Padding(1, 6).Radius(5).Background(tagBg).SingleLine()
					})
				}
			})
			// That apps do not find the command is only worth knowing, as on
			// the overview.
			if active >= 0 && inventory.GUICopy(ins) < 0 {
				toolNote(c, locales.GuiNotFound(command))
			}
			for _, warning := range []string{guiWarning(ins, active), shadowWarning(ins, entries, active, home), stubWarning(ins, entries, home)} {
				if warning == "" {
					continue
				}
				warningRow(c, warning)
			}
		})
	})
}

// warningRow is a warning inside a card.
func warningRow(c *ui.Context, text string) {
	warningWith(c, text, nil)
}

// warningWith is warningRow with what action adds after the text, as a
// button; nil adds nothing.
func warningWith(c *ui.Context, text string, action func()) {
	pal := Colors(c.Theme())
	ui.Row(c).Gap(10).Padding(10, 10, 10, 12).Radius(9).AlignItems(ui.Center).Background(pal.WarningSoft).Shrink(0).Children(func() {
		ui.Icon(c, Icon("triangle-alert")).Size(16, 16).Shrink(0).TextColor(c.Theme().Warning)
		ui.Text(c, text).FontSize(12).TextColor(pal.WarningText).Wrap().Grow(1).MinWidth(0)
		if action != nil {
			action()
		}
	})
}

// infoBanner is a compact informational alert row with an info icon and an
// optional trailing action.
func infoBanner(c *ui.Context, text string, action func()) {
	pal := Colors(c.Theme())
	ui.Row(c).Gap(10).Padding(8, 12).Radius(9).AlignItems(ui.Center).Background(pal.InfoSoft).Shrink(0).Children(func() {
		ui.Icon(c, Icon("info")).Size(15, 15).Shrink(0).TextColor(pal.InfoText)
		ui.Text(c, text).FontSize(12).TextColor(pal.InfoText).Wrap().Grow(1).MinWidth(0)
		if action != nil {
			action()
		}
	})
}

// warningBanner is a two-line warning banner with a semibold title, concise
// metadata underneath, and an optional trailing action.
func warningBanner(c *ui.Context, title, meta string, action func()) {
	t := c.Theme()
	pal := Colors(t)
	ui.Row(c).Gap(12).Padding(11, 14).Radius(10).AlignItems(ui.Center).Background(pal.WarningSoft).Children(func() {
		ui.Icon(c, Icon("triangle-alert")).Size(16, 16).Shrink(0).TextColor(t.Warning)
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			ui.Text(c, title).FontSize(12.5).FontWeight(600).TextColor(pal.WarningText)
			if meta != "" {
				ui.Text(c, meta).FontSize(11.5).TextColor(pal.WarningText.Alpha(0.78))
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
func (a *App) rowActions(c *ui.Context, in inventory.Installation) {
	if a.Shell == nil {
		return
	}
	path := copyPath(in)
	copyIt := func() {
		c.WriteClipboard(path)
		c.Toast(locales.PathCopied())
	}
	reveal := func() { a.Shell.ShowItemInFolder(in.RealPath) }
	ui.Row(c.Key("actions:" + in.RealPath)).Gap(2).Shrink(0).Children(func() {
		iconButton(c, "copy", locales.CopyPath()).OnClick(copyIt)
		iconButton(c, "folder-open", showInFolder()).OnClick(reveal)
		rowMenu(c, iconButton(c, "ellipsis", locales.MoreActions()), func(m *ui.Menu) {
			if m.Item(locales.CopyPath()).Icon(menuIcon("copy")).Chosen() {
				copyIt()
			}
			if m.Item(showInFolder()).Icon(menuIcon("folder-open")).Chosen() {
				reveal()
			}
			if in.Tool == "node" && a.Home != "" && m.Item(locales.OpenNpmrc()).Icon(menuIcon("file-text")).Chosen() {
				a.openFile(c, filepath.Join(a.Home, ".npmrc"))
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
func (a *App) pathActions(c *ui.Context, key, path string) {
	a.pathActionsOn(c, key, path, nil)
}

func (a *App) pathActionsOn(c *ui.Context, key, path string, onAct func()) {
	if a.Shell == nil {
		return
	}
	if path == "" {
		ui.Box(c).Size(50, 24).Shrink(0)
		return
	}
	ui.Row(c.Key("path-actions:" + key)).Gap(2).Shrink(0).Children(func() {
		iconButton(c, "copy", locales.CopyPath()).OnClick(func() {
			if onAct != nil {
				onAct()
			}
			c.WriteClipboard(path)
			c.Toast(locales.PathCopied())
		})
		iconButton(c, "folder-open", showInFolder()).OnClick(func() {
			if onAct != nil {
				onAct()
			}
			a.Shell.ShowItemInFolder(path)
		})
	})
}

// iconButton is a small button showing a Lucide icon, named by label.
func iconButton(c *ui.Context, icon, label string) ui.Element {
	return iconButtonTip(c, icon, label, label)
}

// iconButtonTip is iconButton with a distinct tooltip string.
func iconButtonTip(c *ui.Context, icon, label, tip string) ui.Element {
	t := c.Theme()
	b := ui.ButtonBase(c.Key(label)).Size(24, 24).Shrink(0).Radius(6).Center().Label(label).Tooltip(tip)
	if b.Hovered() {
		b.Background(Colors(t).Muted)
	}
	return b.Children(func() {
		ui.Icon(c, Icon(icon)).Size(14, 14).TextColor(t.TextMuted)
	})
}

// hoverDangerIconButton is a 24x24 row icon button that stays quiet at rest
// and turns danger-colored on hover so long tables avoid a wall of red.
func hoverDangerIconButton(c *ui.Context, icon, label string, onClick func()) ui.Element {
	t := c.Theme()
	pal := Colors(t)
	b := ui.ButtonBase(c.Key(label)).Size(24, 24).Shrink(0).Radius(6).Center().Label(label).Tooltip(label).OnClick(onClick)
	color := t.TextMuted
	if b.Hovered() {
		b.Background(pal.DangerSoft)
		color = t.Danger
	}
	return b.Children(func() {
		ui.Icon(c, Icon(icon)).Size(14, 14).TextColor(color)
	})
}

// disabledIconButton renders a 24x24 muted, non-interactive row icon button
// so persistent action columns stay aligned without blank spacer gaps.
func disabledIconButton(c *ui.Context, icon, label string) ui.Element {
	return ui.ButtonBase(c.Key(label)).Size(24, 24).Shrink(0).Radius(6).Center().
		Label(label).Tooltip(label).Disabled(true).DimDisabled(false).
		Children(func() {
			ui.Icon(c, Icon(icon)).Size(14, 14).TextColor(Colors(c.Theme()).TextFaint).Opacity(0.45)
		})
}

// iconSpacer reserves one 24x24 slot for non-action alignment (e.g. a group
// header total aligned above rows that end in a trailing folder icon).
func iconSpacer(c *ui.Context) {
	ui.Box(c).Size(24, 24).Shrink(0)
}

// rowActionDivider draws a subtle vertical rule between a row's text action
// pill and its trailing icon button cluster.
func rowActionDivider(c *ui.Context) {
	ui.Box(c).Size(1, 16).Shrink(0).Margin(0, 2, 0, 2).Background(Colors(c.Theme()).Divider)
}

// copyPath is the path a version's copy action copies: what the table
// shows, in full.
func copyPath(in inventory.Installation) string {
	return displayPath(in, "")
}

// sourceBadge names what installed a copy: its manager in a badge, or a
// dash when nothing is known.
func sourceBadge(c *ui.Context, s inventory.Source) {
	pal := Colors(c.Theme())
	if s.Kind == inventory.KindUnknown {
		ui.Text(c, "—").TextColor(pal.TextFaint)
		return
	}
	ui.Text(c, sourceName(s)).Font(FontMono).FontSize(11).TextColor(pal.MonoText).SingleLine().
		Padding(2, 7).Radius(5).Background(c.Theme().Background).BorderWidth(1).BorderColor(pal.ControlBorder)
}

// chip is a status: a dot and a text on a soft background.
func chip(c *ui.Context, dot, bg, text ui.Color, label string) ui.Element {
	return ui.Row(c).Gap(5).Padding(2, 6).Radius(6).AlignItems(ui.Center).Background(bg).Children(func() {
		ui.Box(c).Size(5, 5).Radius(2.5).Background(dot)
		ui.Text(c, label).FontSize(11).TextColor(text).SingleLine()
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
	add := func(s inventory.Source) {
		if n := sourceName(s); !seen[n] {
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
func sourceName(s inventory.Source) string {
	switch {
	case s.Manager == inventory.ScriptInstall:
		return locales.SourceScript()
	case s.Manager != "":
		return s.Manager
	case s.Kind == inventory.KindInstaller:
		return locales.SourceInstaller()
	case s.Kind == inventory.KindSystem:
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
