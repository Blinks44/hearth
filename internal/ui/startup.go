package ui

import (
	"path/filepath"
	"strconv"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/issues"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/locales"
)

// The times the startup tab judges a shell start and its lines by: a
// start up to fastStart goes unnoticed, one from sysenv.StartupTraceFrom
// is traced line by line, one from issues.SlowStartupFrom is a warning,
// and a line from slowLine takes most of what a start may.
const (
	fastStart = 300 * time.Millisecond
	slowLine  = 300 * time.Millisecond
	// shownFile is the least time a traced startup file takes to be
	// listed: a system's has a score of them.
	shownFile = 10 * time.Millisecond
)

// fileColumn is the width of the startup tab's column of files, which
// holds bash_profile; timeColumn holds the duration, share and waterfall bar.
const (
	fileColumn = 104
	timeColumn = 132
)

// seconds is d as the page shows it, as 1.42 s.
func seconds(d time.Duration) string {
	return locales.DurationSeconds(d.Seconds())
}

// startupCard is the header's card of the shell's start.
func startupCard(c *ui.Context, s *inventory.ShellStartup) {
	if s.Took >= issues.SlowStartupFrom {
		kpiCard(c, c.Theme().Warning, locales.StartupLabel(), seconds(s.Took), locales.StartupSlow(s.Shell))
		return
	}
	kpiCard(c, c.Theme().Success, locales.StartupLabel(), seconds(s.Took), s.Shell)
}

func (a *App) startupRemeasureButton(c *ui.Context) {
	t := c.Theme()
	label := locales.StartupRemeasure()
	if a.StartupMeasuring {
		label = locales.Checking()
	}
	ui.Button(c.Key("startup-remeasure"), "").Height(controlHeight).Label(label).
		Disabled(a.StartupMeasuring || a.Scanning).
		OnClick(a.MeasureStartup).Children(func() {
		spinIcon(c, "refresh-cw", 14, t.Text, a.StartupMeasuring)
		ui.Text(c, label).FontSize(12.5).SingleLine()
	})
}

func startupBar(c *ui.Context, part, whole time.Duration, color ui.Color) {
	pal := Colors(c.Theme())
	var w float32
	if whole > 0 && part > 0 {
		w = float32(part) / float32(whole) * timeColumn
		if w < 3 {
			w = 3
		}
		if w > timeColumn {
			w = timeColumn
		}
	}
	ui.Row(c).Width(timeColumn).Height(5).Radius(3).Clip().Background(pal.Muted).Children(func() {
		if w > 0 {
			ui.Box(c).Width(w).Height(5).Radius(3).Background(color)
		}
	})
}

// startupLines is the PATH page's tab of the shell's start: the lines of the
// startup files that take the time, slowest first, and the rest.
func (a *App) startupLines(c *ui.Context, s *inventory.ShellStartup) {
	pal := Colors(c.Theme())
	hasTiming := len(s.Lines) > 0 && s.Lines[0].Took > 0 && s.Took > 0
	ui.Column(c).Radius(12).Clip().BorderWidth(1).BorderColor(pal.Divider).Children(func() {
		ui.Row(c).Gap(12).Padding(8, 16).Background(pal.Subtle).AlignItems(ui.Center).Children(func() {
			ui.Column(c).Width(timeColumn).Gap(2).Children(func() {
				ui.Text(c, locales.StartupTime()).SingleLine().FontSize(11.5)
				if hasTiming {
					ui.Row(c).Width(timeColumn).AlignItems(ui.Center).Children(func() {
						ui.Text(c, "0").Font(FontMono).FontSize(9.5).TextColor(pal.TextFaint).SingleLine()
						ui.Box(c).Grow(1).Height(1)
						ui.Text(c, seconds(s.Took/2)).Font(FontMono).FontSize(9.5).TextColor(pal.TextFaint).SingleLine()
						ui.Box(c).Grow(1).Height(1)
						ui.Text(c, seconds(s.Took)).Font(FontMono).FontSize(9.5).TextColor(pal.TextFaint).SingleLine()
					})
				}
			})
			ui.Text(c, locales.StartupFile()).Width(fileColumn).FontSize(11.5)
			ui.Text(c, locales.StartupLine()).Grow(1).FontSize(11.5)
		})
		var listed time.Duration
		for i, l := range s.Lines {
			listed += l.Took
			a.startupRow(c, s, i, l)
		}
		switch {
		case hasTiming && s.Took-listed >= time.Millisecond:
			rest := s.Took - listed
			ui.Row(c).Gap(12).Padding(12, 16).BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).AlignItems(ui.Center).Children(func() {
				ui.Column(c).Width(timeColumn).Gap(3).Children(func() {
					ui.Text(c, seconds(rest)).Font(FontMono).FontSize(12.5).TextColor(pal.TextFaint)
					ui.Text(c, locales.StartupShare(share(rest, s.Took))).FontSize(11).TextColor(pal.TextFaint)
					startupBar(c, rest, s.Took, pal.TextFaint)
				})
				ui.Text(c, "—").Width(fileColumn).TextColor(pal.TextFaint)
				ui.Text(c, locales.StartupRest(len(s.Files))).Font(FontMono).FontSize(11.5).TextColor(pal.TextFaint).Grow(1)
			})
		case len(s.Lines) == 0:
			cardNote(c, startupNote(s))
		}
	})
	if len(s.Lines) > 0 && s.Lines[0].Took > 0 {
		toolNote(c, locales.StartupNote())
	} else if len(s.Lines) > 0 {
		toolNote(c, locales.StartupProfileNote())
	}
}

// startupNote says why the tab has no lines.
func startupNote(s *inventory.ShellStartup) string {
	switch {
	case s.Took < sysenv.StartupTraceFrom:
		return locales.StartupFast()
	case s.Shell == "powershell" || s.Shell == "pwsh":
		return locales.StartupProfileNoLines()
	case s.Shell == "zsh" || s.Shell == "bash":
		return locales.StartupNoTrace(s.Shell)
	}
	return locales.StartupNoTraceShell(s.Shell)
}

func (a *App) startupRow(c *ui.Context, s *inventory.ShellStartup, i int, l inventory.StartupLine) {
	t := c.Theme()
	pal := Colors(t)
	culprit := sysenv.StartupCulprit(l.Text)
	barColor := t.Success
	switch {
	case l.Took >= slowLine:
		barColor = t.Warning
	case l.Took >= fastStart/2:
		barColor = Accent
	}
	ui.Row(c.Key("startup-"+strconv.Itoa(i))).Gap(12).Padding(12, 16).BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).AlignItems(ui.Center).Children(func() {
		ui.Column(c).Width(timeColumn).Shrink(0).Gap(3).Children(func() {
			if l.Took > 0 {
				ui.Text(c, seconds(l.Took)).Font(FontMono).FontSize(12.5)
				ui.Text(c, locales.StartupShare(share(l.Took, s.Took))).FontSize(11).TextColor(pal.TextFaint)
				if s.Took > 0 {
					startupBar(c, l.Took, s.Took, barColor)
				}
			} else {
				ui.Text(c, "—").TextColor(pal.TextFaint)
			}
		})
		ui.Box(c).Width(fileColumn).Shrink(0).Children(func() { fileChip(c, l.File) })
		ui.Column(c.Key("startup-desc-" + strconv.Itoa(i))).Grow(1).MinWidth(0).Gap(5).Children(func() {
			clipped(c, l.Text).Font(FontMono).FontSize(11.5)
			ui.Row(c).Gap(5).Wrap().Children(func() {
				chip(c, pal.TextFaint, pal.Muted, pal.MonoText, locales.StartupLineNumber(l.Line))
				if l.Took >= slowLine || l.Took == 0 && culprit != "" {
					chip(c, t.Warning, pal.WarningSoft, pal.WarningText, locales.StartupSlowChip())
				}
				if sysenv.SupportsNoRehash(culprit) {
					chip(c, t.Warning, pal.WarningSoft, pal.WarningText, locales.StartupSlowRehashBadge())
				}
			})
			if advice := culpritAdvice(culprit); advice != "" {
				ui.Text(c, advice).FontSize(11.5).TextColor(t.TextMuted)
			}
			if culprit == sysenv.CulpritNvm && a.BuildPlan != nil {
				ui.Row(c).Padding(2, 0, 0, 0).Children(func() {
					ui.Button(c.Key("startup-nvm:"+strconv.Itoa(i)), locales.MoveToMise()).Height(rowControlHeight).OnClick(func() { a.nvmMove(l) })
				})
			} else if sysenv.SupportsNoRehash(culprit) && a.BuildPlan != nil {
				line := l
				ui.Row(c).Padding(2, 0, 0, 0).Children(func() {
					ui.Button(c.Key("startup-norehash:"+strconv.Itoa(i)), locales.StartupNoRehashBtn()).Height(rowControlHeight).OnClick(func() { a.noRehashFix(line) })
				})
			}
		})
		if a.canOpenFile() || a.Shell != nil {
			rowMenu(c, iconButton(c, "ellipsis", locales.MoreActions()), func(m *ui.Menu) {
				if a.canOpenFile() && m.Item(locales.OpenInEditor()).Icon(menuIcon("file-text")).Chosen() {
					a.openFile(c, l.File)
				}
				if a.Shell != nil && m.Item(showInFolder()).Icon(menuIcon("folder-open")).Chosen() {
					a.Shell.ShowItemInFolder(l.File)
				}
			})
		}
	})
}

func (a *App) noRehashFix(line inventory.StartupLine) {
	if a.BuildPlan == nil {
		return
	}
	a.BuildPlan(func(_ sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
		return ops.NoRehashPlan(line)
	}, a.proposeOrSay)
}

// fileChip is a startup file's name in a frame, as zshrc, with its
// path in the tooltip.
func fileChip(c *ui.Context, file string) {
	pal := Colors(c.Theme())
	name := filepath.Base(file)
	if len(name) > 1 && name[0] == '.' {
		name = name[1:]
	}
	ui.Text(c, name).Font(FontMono).FontSize(11).SingleLine().Tooltip(file).Padding(2, 7).Radius(5).BorderWidth(1).BorderColor(pal.Divider)
}

// share is part of whole in percent.
func share(part, whole time.Duration) int {
	if whole <= 0 {
		return 0
	}
	return int(float64(part)/float64(whole)*100 + 0.5)
}

// culpritAdvice says what makes a known culprit fast, "" for none.
func culpritAdvice(k sysenv.Culprit) string {
	switch k {
	case sysenv.CulpritNvm:
		return locales.CulpritNvm()
	case sysenv.CulpritConda:
		return locales.CulpritConda()
	case sysenv.CulpritPyenv:
		return locales.CulpritPyenv()
	case sysenv.CulpritRbenv:
		return locales.CulpritRbenv()
	case sysenv.CulpritRvm:
		return locales.CulpritRvm()
	case sysenv.CulpritSdkman:
		return locales.CulpritSdkman()
	case sysenv.CulpritCompinit:
		return locales.CulpritCompinit()
	case sysenv.CulpritOhMyZsh:
		return locales.CulpritOhMyZsh()
	case sysenv.CulpritOhMyPosh:
		return locales.CulpritOhMyPosh()
	case sysenv.CulpritPoshGit:
		return locales.CulpritPoshGit()
	case sysenv.CulpritBrew:
		return locales.CulpritBrew()
	}
	return ""
}

// startupSide is the startup tab's column: how Hearth measures, and the
// startup files with their time.
func (a *App) startupSide(c *ui.Context, s *inventory.ShellStartup) {
	pal := Colors(c.Theme())
	value := func(text string) func() {
		return func() { ui.Text(c, text).Font(FontMono).FontSize(11.5).TextColor(pal.TextFaint).SingleLine() }
	}
	listCard(c, locales.StartupHow(), s.Shell, func() {
		if s.Bare > 0 {
			listRow(c, locales.StartupWhole(), false, locales.StartupWholeProfile(), value(seconds(s.Took)))
			listRow(c, locales.StartupBare(), false, locales.StartupBareCaption(), value(seconds(s.Bare)))
		} else {
			listRow(c, locales.StartupWhole(), false, locales.StartupWholeCaption(s.Shell), value(seconds(s.Took)))
			listRow(c, locales.StartupByLine(), false, locales.StartupByLineCaption(seconds(sysenv.StartupTraceFrom)), value("zsh, bash"))
		}
		listRow(c, locales.StartupTarget(), false, locales.StartupTargetCaption(seconds(fastStart)), value(seconds(fastStart)))
	})
	if len(s.Files) == 0 {
		return
	}
	listCard(c, locales.StartupFiles(), locales.StartupFilesOrder(), func() {
		for _, f := range s.Files {
			file := f.File
			openBtn := func() {
				if a.canOpenFile() {
					iconButton(c.Key("startup-file:"+file), "external-link", locales.OpenInEditor()).OnClick(func() { a.openFile(c, file) })
				}
			}
			// Windows' profiles have no time: each is listed.
			if s.Bare > 0 {
				listRow(c, tilde(file, a.Home), false, "", openBtn)
			} else if f.Took >= shownFile {
				took := f.Took
				listRow(c, tilde(file, a.Home), false, "", func() {
					ui.Row(c).Gap(6).AlignItems(ui.Center).Shrink(0).Children(func() {
						ui.Text(c, seconds(took)).Font(FontMono).FontSize(11.5).TextColor(pal.TextFaint).SingleLine()
						openBtn()
					})
				})
			}
		}
	})
}

// nvmMove offers the plan that stops line from loading nvm, Node's
// default moved to mise.
func (a *App) nvmMove(l inventory.StartupLine) {
	a.nvmMovePlan(l, a.proposeOrSay)
}

func (a *App) nvmMovePlan(l inventory.StartupLine, done func(ops.Plan, error)) {
	node, _ := a.toolState("node")
	detect := a.detect("node")
	a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
		return ops.NvmMovePlan(l, node, toolTitle("node"), env, detect)
	}, done)
}
