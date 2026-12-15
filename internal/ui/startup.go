package ui

import (
	"path/filepath"
	"strconv"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/inventory"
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

func (a *App) startupRemeasureButton() {
	measuring := func() bool {
		a.readGeneral()
		return a.StartupMeasuring
	}
	disabled := func() bool {
		a.readGeneral()
		a.readSnap()
		return a.StartupMeasuring || a.Scanning
	}
	label := func() string {
		if measuring() {
			return locales.Checking()
		}
		return locales.StartupRemeasure()
	}
	ui.Button("").Key("startup-remeasure").Style(style.Height(controlHeight)).Label(label).
		Disabled(disabled).
		OnClick(a.MeasureStartup).Children(func() {
		spinIcon("refresh-cw", 14, style.Palette.Text, measuring)
		ui.Text(label).Style(style.FontSize(12.5), style.SingleLine(true))
	})
}

func startupBar(part, whole time.Duration, color style.Color) {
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
	ui.Row().Style(style.Width(timeColumn), style.Height(5), style.Radius(3), style.Overflow(style.Clip), style.Background(pal.Muted)).Children(func() {
		if w > 0 {
			ui.Box().Style(style.Width(w), style.Height(5), style.Radius(3), style.Background(color), barMotion)
		}
	})
}

// startupLines is the PATH page's tab of the shell's start: the lines of the
// startup files that take the time, slowest first, and the rest.
func (a *App) startupLines(s *inventory.ShellStartup) {
	hasTiming := len(s.Lines) > 0 && s.Lines[0].Took > 0 && s.Took > 0
	ui.Column().Style(style.Radius(12), style.Overflow(style.Clip), style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(pal.Divider)).Children(func() {
		ui.Row().Style(style.Gap(12), style.Padding(9, 16), style.Align(style.Center)).Children(func() {
			ui.Column().Style(style.Width(timeColumn), style.Gap(2)).Children(func() {
				ui.Text(locales.StartupTime()).Style(style.SingleLine(true), style.FontSize(11.5), style.FontWeight(600), style.TextColor(pal.TextFaint))
				if hasTiming {
					ui.Row().Style(style.Width(timeColumn), style.Align(style.Center)).Children(func() {
						ui.Text("0").Style(style.Font(FontMono), style.FontSize(9.5), style.TextColor(pal.TextFaint), style.SingleLine(true))
						ui.Box().Style(style.Grow(1), style.Height(1))
						ui.Text(seconds(s.Took/2)).Style(style.Font(FontMono), style.FontSize(9.5), style.TextColor(pal.TextFaint), style.SingleLine(true))
						ui.Box().Style(style.Grow(1), style.Height(1))
						ui.Text(seconds(s.Took)).Style(style.Font(FontMono), style.FontSize(9.5), style.TextColor(pal.TextFaint), style.SingleLine(true))
					})
				}
			})
			ui.Text(locales.StartupFile()).Style(style.Width(fileColumn), style.FontSize(11.5), style.FontWeight(600), style.TextColor(pal.TextFaint))
			ui.Text(locales.StartupLine()).Style(style.Grow(1), style.FontSize(11.5), style.FontWeight(600), style.TextColor(pal.TextFaint))
		})
		var listed time.Duration
		for i, l := range s.Lines {
			listed += l.Took
			a.startupRow(s, i, l)
		}
		switch {
		case hasTiming && s.Took-listed >= time.Millisecond:
			rest := s.Took - listed
			ui.Row().Style(style.Gap(12), style.Padding(12, 16), style.BorderColor(pal.Line), style.Align(style.Center), style.BorderWidth(1, 0, 0, 0)).Children(func() {
				ui.Column().Style(style.Width(timeColumn), style.Gap(3)).Children(func() {
					ui.Text(seconds(rest)).Style(style.Font(FontMono), style.FontSize(12.5), style.TextColor(pal.TextFaint))
					ui.Text(locales.StartupShare(share(rest, s.Took))).Style(style.FontSize(11), style.TextColor(pal.TextFaint))
					startupBar(rest, s.Took, pal.TextFaint)
				})
				ui.Text("—").Style(style.Width(fileColumn), style.TextColor(pal.TextFaint))
				ui.Text(locales.StartupRest(len(s.Files))).Style(style.Font(FontMono), style.FontSize(11.5), style.TextColor(pal.TextFaint), style.Grow(1))
			})
		case len(s.Lines) == 0:
			cardNote(startupNote(s))
		}
	})
	if len(s.Lines) > 0 && s.Lines[0].Took > 0 {
		toolNote(locales.StartupNote())
	} else if len(s.Lines) > 0 {
		toolNote(locales.StartupProfileNote())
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

func (a *App) startupRow(s *inventory.ShellStartup, i int, l inventory.StartupLine) {
	line := l
	culprit := sysenv.StartupCulprit(line.Text)
	barColor := style.Palette.Success
	switch {
	case line.Took >= slowLine:
		barColor = style.Palette.Warning
	case line.Took >= fastStart/2:
		barColor = Accent
	}
	ui.Row().Key("startup-"+strconv.Itoa(i)).Style(style.Gap(12), style.Padding(12, 16), style.BorderColor(pal.Line), style.Align(style.Center), style.BorderWidth(1, 0, 0, 0)).Children(func() {
		ui.Column().Style(style.Width(timeColumn), style.NoShrink(true), style.Gap(3)).Children(func() {
			if line.Took > 0 {
				ui.Text(seconds(line.Took)).Style(style.Font(FontMono), style.FontSize(12.5))
				ui.Text(locales.StartupShare(share(line.Took, s.Took))).Style(style.FontSize(11), style.TextColor(pal.TextFaint))
				if s.Took > 0 {
					startupBar(line.Took, s.Took, barColor)
				}
			} else {
				ui.Text("—").Style(style.TextColor(pal.TextFaint))
			}
		})
		ui.Box().Style(style.Width(fileColumn), style.NoShrink(true)).Children(func() { fileChip(line.File) })
		ui.Column().Key("startup-desc-"+strconv.Itoa(i)).Style(style.Grow(1), style.MinWidth(0), style.Gap(5)).Children(func() {
			clipped(line.Text).Style(style.Font(FontMono), style.FontSize(11.5))
			ui.Row().Style(style.Gap(5), style.Wrap(true)).Children(func() {
				chip(pal.TextFaint, pal.Muted, pal.MonoText, locales.StartupLineNumber(line.Line))
				if line.Took >= slowLine || line.Took == 0 && culprit != "" {
					chip(style.Palette.Warning, pal.WarningSoft, pal.WarningText, locales.StartupSlowChip())
				}
				if sysenv.SupportsNoRehash(culprit) {
					chip(style.Palette.Warning, pal.WarningSoft, pal.WarningText, locales.StartupSlowRehashBadge())
				}
			})
			if advice := culpritAdvice(culprit); advice != "" {
				ui.Text(advice).Style(style.FontSize(11.5), style.TextColor(style.Palette.TextMuted))
			}
			if culprit == sysenv.CulpritNvm && a.BuildPlan != nil {
				ui.Row().Style(style.Padding(2, 0, 0, 0)).Children(func() {
					ui.Button(locales.MoveToMise()).Key("startup-nvm:" + strconv.Itoa(i)).Style(style.Height(rowControlHeight)).OnClick(func() { a.nvmMove(line) })
				})
			} else if sysenv.SupportsNoRehash(culprit) && a.BuildPlan != nil {
				ui.Row().Style(style.Padding(2, 0, 0, 0)).Children(func() {
					ui.Button(locales.StartupNoRehashBtn()).Key("startup-norehash:" + strconv.Itoa(i)).Style(style.Height(rowControlHeight)).OnClick(func() { a.noRehashFix(line) })
				})
			}
		})
		if a.canOpenFile() || a.Shell != nil {
			file := line.File
			rowMenu(iconButton("ellipsis", locales.MoreActions()), func(m *ui.Menu) {
				if a.canOpenFile() {
					m.Item(locales.OpenInEditor()).Icon(menuIcon("file-text")).OnClick(func() {
						a.openFile(file)
					})
				}
				if a.Shell != nil {
					m.Item(showInFolder()).Icon(menuIcon("folder-open")).OnClick(func() {
						a.Shell.ShowItemInFolder(file)
					})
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
func fileChip(file string) {
	name := filepath.Base(file)
	if len(name) > 1 && name[0] == '.' {
		name = name[1:]
	}
	ui.Text(name).Style(style.Font(FontMono), style.FontSize(11), style.SingleLine(true), style.Padding(2, 7), style.Radius(5), style.BorderWidth(1), style.BorderColor(pal.Divider)).Tooltip(file)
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
func (a *App) startupSide(s *inventory.ShellStartup) {
	value := func(text string) func() {
		return func() {
			ui.Text(text).Style(style.Font(FontMono), style.FontSize(11.5), style.TextColor(pal.TextFaint), style.SingleLine(true))
		}
	}
	listCard(locales.StartupHow(), s.Shell, func() {
		if s.Bare > 0 {
			listRow(locales.StartupWhole(), false, locales.StartupWholeProfile(), value(seconds(s.Took)))
			listRow(locales.StartupBare(), false, locales.StartupBareCaption(), value(seconds(s.Bare)))
		} else {
			listRow(locales.StartupWhole(), false, locales.StartupWholeCaption(s.Shell), value(seconds(s.Took)))
			listRow(locales.StartupByLine(), false, locales.StartupByLineCaption(seconds(sysenv.StartupTraceFrom)), value("zsh, bash"))
		}
		listRow(locales.StartupTarget(), false, locales.StartupTargetCaption(seconds(fastStart)), value(seconds(fastStart)))
	})
	if len(s.Files) == 0 {
		return
	}
	listCard(locales.StartupFiles(), locales.StartupFilesOrder(), func() {
		for _, f := range s.Files {
			file := f.File
			openBtn := func() {
				if a.canOpenFile() {
					iconButton("external-link", locales.OpenInEditor()).OnClick(func() { a.openFile(file) })
				}
			}
			// Windows' profiles have no time: each is listed.
			if s.Bare > 0 {
				listRow(tilde(file, a.Home), false, "", openBtn)
			} else if f.Took >= shownFile {
				took := f.Took
				listRow(tilde(file, a.Home), false, "", func() {
					ui.Row().Style(style.Gap(6), style.Align(style.Center), style.NoShrink(true)).Children(func() {
						ui.Text(seconds(took)).Style(style.Font(FontMono), style.FontSize(11.5), style.TextColor(pal.TextFaint), style.SingleLine(true))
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
