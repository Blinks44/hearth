package ui

import (
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/locales"
)

// setupPlanView is step 2: the order the tools install in, with their
// commands, the files that change and what is worth knowing.
func (a *App) setupPlanView() {
	c := ui.Current()
	s := &a.setup
	edits := setupEdits(s.plan, s.parts)
	columns(12, func() {
		listCard(locales.SetupOrder(), locales.SetupSteps(len(s.parts)), func() {
			for i, part := range s.parts {
				a.setupPartRow(i, part)
			}
		})
		// The diff asked for shows under the order, where its lines fit.
		ui.DynamicOn(func() string {
			a.readGeneral()
			return a.setup.diff
		}, func(diffPath string) {
			if diffPath == "" {
				return
			}
			for _, e := range edits {
				if e.edit.Path == diffPath {
					ui.Column().Style(style.Radius(12), style.Overflow(style.Clip), style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(pal.Divider)).Children(func() {
						a.editDiff(e.edit, e.setting)
					})
				}
			}
		})
		toolNote(locales.SetupStopNote())
	}, func() {
		if len(edits) > 0 {
			listCard(locales.SetupFiles(), "", func() {
				for _, e := range edits {
					a.setupFileRow(e)
				}
			})
		}
		if len(s.plan.Notes) > 0 {
			listCard(locales.OpWorthKnowing(), "", func() {
				for _, n := range s.plan.Notes {
					note := n
					noteRow(note.Title, note.Text, func() {
						if note.URL != "" {
							ui.Button(locales.OpOpenLink() + " ↗").Key("note:" + note.URL).OnClick(func() { c.OpenURL(note.URL) })
						}
					})
				}
			})
		}
	})
}

// noteRow is a row of "Worth knowing": a title and the text under it,
// whole, which says more than a caption.
func noteRow(title, text string, end func()) {
	ui.Row().Style(style.Gap(8), style.Padding(9, 12, 9, 14), style.Align(style.Center), style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0)).Children(func() {
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(1)).Children(func() {
			ui.Text(title).Style(style.FontSize(13))
			if text != "" {
				ui.Text(text).Style(style.FontSize(11.5), style.TextColor(pal.TextFaint))
			}
		})
		end()
	})
}

// setupPartRow is a tool in the order of the plan: its number and name,
// what runs, and tags for the password and a file changed; while it
// installs, how its steps went.
func (a *App) setupPartRow(i int, part ops.SetupPart) {
	steps := a.setup.plan.Steps[part.From:part.To]
	admin := slices.ContainsFunc(steps, func(s ops.Step) bool { return s.Admin })
	file := slices.ContainsFunc(steps, func(s ops.Step) bool { _, setting, ok := stepEdit(s); return ok && !setting })
	setting := slices.ContainsFunc(steps, func(s ops.Step) bool { _, setting, _ := stepEdit(s); return setting })
	installing := a.setup.step == 2
	status := func() ops.StepStatus {
		if !installing {
			return ops.Waiting
		}
		a.readOps()
		return partStatus(a.setup.op.state, part)
	}
	row := ui.Row().Key("part:"+part.Tool).Style(
		colorFade,
		style.Gap(10), style.Padding(9, 14), style.MinHeight(48), style.Align(style.Center),
		style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0),
	)
	if installing {
		row.Style(style.Background(func() style.Color {
			if status() == ops.Busy {
				return pal.AccentSoft
			}
			return style.Transparent
		}))
	}
	row.Children(func() {
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(1)).Children(func() {
			ui.Text(strconv.Itoa(i+1)+"  "+setupTitle(part.Tool)).Style(
				style.FontSize(13),
				style.TextColor(func() style.Color {
					if installing {
						st := status()
						if st == ops.Waiting || st == ops.Skipped {
							return style.Palette.TextMuted
						}
					}
					return style.Palette.Text
				}),
				style.SingleLine(true),
			)
			clipped(a.partCaption(part, steps)).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint))
		})
		if installing {
			ui.DynamicOn(status, func(st ops.StepStatus) {
				label, bg, fg := stepTag(st)
				aiTag(label, bg, fg).Style(colorFade)
			})
			return
		}
		if admin {
			aiTag(locales.SetupTagPassword(), pal.WarningSoft, pal.WarningText)
		}
		if file {
			aiTag(locales.SetupTagFile(), pal.Muted, style.Palette.TextMuted)
		}
		if setting {
			aiTag(locales.SetupTagPath(), pal.Muted, style.Palette.TextMuted)
		}
	})
}

// partCaption says what a tool's steps run: the first command, or what
// a script does, and the files it adds a line to.
func (a *App) partCaption(part ops.SetupPart, steps []ops.Step) string {
	switch {
	case part.With == "homebrew":
		return locales.SetupWithHomebrew()
	case part.With != "":
		return locales.SetupWithPart(setupTitle(part.With))
	}
	var what string
	var files []string
	for _, s := range steps {
		if e, _, ok := stepEdit(s); ok {
			files = append(files, tilde(e.Path, a.Home))
			continue
		}
		if what != "" {
			continue
		}
		argv := s.Shown()
		if s.Note != "" && (argv[0] == "/bin/sh" || s.Admin) {
			what = s.Note
			continue
		}
		args := make([]string, len(argv))
		args[0] = strings.TrimSuffix(filepath.Base(argv[0]), ".exe")
		for i := 1; i < len(argv); i++ {
			args[i] = shortenHomeInArg(argv[i], a.Home)
		}
		what = strings.Join(args, " ")
	}
	switch {
	case len(files) == 0:
		return what
	case what == "":
		return locales.SetupLineIn(strings.Join(files, ", "))
	}
	return what + " · " + locales.SetupLineIn(strings.Join(files, ", "))
}

// setupEdit is a file the plan changes: from what it is to what all the
// steps that change it leave, and the tools whose steps those are.
type setupEdit struct {
	edit    ops.FileEdit
	setting bool
	tools   []string
}

// setupEdits are the files the plan changes, in the order it first
// changes them.
func setupEdits(p ops.Plan, parts []ops.SetupPart) []setupEdit {
	var out []setupEdit
	for _, part := range parts {
		for _, step := range p.Steps[part.From:part.To] {
			e, setting, ok := stepEdit(step)
			if !ok {
				continue
			}
			i := slices.IndexFunc(out, func(se setupEdit) bool { return se.edit.Path == e.Path })
			if i < 0 {
				out = append(out, setupEdit{edit: e, setting: setting})
				i = len(out) - 1
			}
			out[i].edit.After = e.After
			if !slices.Contains(out[i].tools, part.Tool) {
				out[i].tools = append(out[i].tools, part.Tool)
			}
		}
	}
	return out
}

// setupFileRow is a file the plan changes, with a button that shows its
// diff under the order.
func (a *App) setupFileRow(e setupEdit) {
	names := make([]string, len(e.tools))
	for i, id := range e.tools {
		names[i] = setupTitle(id)
	}
	path := e.edit.Path
	label := func() string {
		a.readGeneral()
		if a.setup.diff == path {
			return locales.SetupHideDiff()
		}
		return locales.SetupShowDiff()
	}
	listRow(tilde(path, a.Home), false, locales.SetupFileCaption(strings.Join(names, ", ")), func() {
		ui.ButtonBase().Key("diff:" + path).Label(label).OnClick(func() {
			if a.setup.diff == path {
				a.setup.diff = ""
			} else {
				a.setup.diff = path
			}
			a.Notify()
		}).Children(func() {
			ui.Text(label).Style(style.FontSize(11.5), style.TextColor(Accent), style.SingleLine(true))
		})
	})
}
