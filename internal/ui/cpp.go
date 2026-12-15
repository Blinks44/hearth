package ui

import (
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/cleanup"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/locales"
)

// cppPage is C and C++'s page among the languages.
const cppPage = "/tools/cpp"

// cppCards are the commands the side cards show rather than the table.
var cppCards = []string{"make", "pkg-config", "ccache"}

// toolSegment is a tab segment with a static label and an optional reactive count.
type toolSegment struct {
	label string
	count func() string
}

// toolSegments renders a persistent segmented tab control backed by tab with
// reactive count badges.
func toolSegments(key string, tab *ui.Signal[int], segs []toolSegment) ui.Element {
	var track ui.Element
	ui.Row().Children(func() {
		seg := ui.SegmentedBase(tab)
		track = seg.Group
		seg.Group.Key(key).Style(style.Height(controlHeight), style.Gap(2), style.Padding(2), style.Radius(8), style.Background(pal.Muted)).Children(func() {
			for i, segItem := range segs {
				idx := i
				active := func() bool { return tab.Get() == idx }
				seg.Segment().Style(
					toolTabSegmentStyle,
					style.Height(controlHeight-4),
					style.Padding(0, 12),
					style.When(active, toolTabPillStyle, style.TextColor(style.Palette.Text)),
				).Label(segItem.label).Children(func() {
					ui.Text(segItem.label).Style(style.FontSize(12.5), style.FontWeight(500), style.SingleLine(true))
					if segItem.count != nil {
						cnt := segItem.count
						ui.Show(func() bool { return cnt() != "" }, func() {
							ui.Text(cnt).Style(style.FontSize(11.5), style.TextColor(pal.TextFaint), style.SingleLine(true))
						})
					}
				})
			}
		})
	})
	return track
}

func (a *App) cppState() (inventory.ToolState, bool) {
	st, _ := a.Snapshot.Tool("cpp")
	s := st.Cpp
	empty := st.Err != "" || s == nil || len(s.Tools) == 0 && s.Base == nil && len(listed(st.Installations)) == 0
	return st, !empty
}

func cppRows(s *inventory.CppState) []inventory.Installation {
	if s == nil {
		return nil
	}
	return slices.DeleteFunc(slices.Clone(s.Tools), func(in inventory.Installation) bool { return slices.Contains(cppCards, in.Tool) })
}

// cppView is C and C++'s page: the compilers and build systems, how the
// terminal finds cc, the OS's toolset, ccache and the build variables.
func (a *App) cppView(p page) {
	tabSig := boundSignal(
		func() int { a.readGeneral(); return a.cppTab },
		func(v int) { a.cppTab = v; a.Notify() },
	)
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
		a.headerWith(p.title(), p.subtitle(), headerExtras{after: func() {
			ui.Dynamic(func() {
				a.readSnap()
				if _, ok := a.cppState(); ok {
					if plan, can := a.compilerPlan(); can {
						ui.PrimaryButton("").Key("compiler-install").Style(style.Height(controlHeight)).OnClick(func() { a.Propose(plan) }).Children(func() {
							ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
								ui.Icon(Icon("plus")).Style(style.Width(14), style.Height(14))
								ui.Text(plan.Title)
							})
						})
					}
				}
			})
		}})
		hasCpp := func() bool {
			a.readSnap()
			_, ok := a.cppState()
			return ok
		}
		ui.Show(hasCpp, func() {
			a.canvasScroll("cpp-scroll", func() {
				ui.Column().Style(style.Gap(18), style.Padding(22, 28, 24, 28)).Children(func() {
					ui.Dynamic(func() {
						a.readSnap()
						st, ok := a.cppState()
						if !ok {
							return
						}
						a.cppHeader(st, inventory.TerminalCopy(st.Installations))
					})
					toolSegments("cpp-tabs", tabSig, []toolSegment{
						{
							label: locales.Installed(),
							count: func() string {
								a.readSnap()
								st, ok := a.cppState()
								if !ok {
									return ""
								}
								return strconv.Itoa(len(cppRows(st.Cpp)))
							},
						},
						{label: "PATH"},
					})
					ui.DynamicOn(tabSig.Get, func(tab int) {
						if tab == 1 {
							ui.Dynamic(func() {
								a.readSnap()
								st, ok := a.cppState()
								if !ok {
									return
								}
								a.cppPath(st, inventory.TerminalCopy(st.Installations))
							})
							return
						}
						columns(12, func() {
							ui.Dynamic(func() {
								a.readSnap()
								st, ok := a.cppState()
								if !ok {
									return
								}
								s := st.Cpp
								active := inventory.TerminalCopy(st.Installations)
								rows := cppRows(s)
								if len(rows) == 0 {
									toolNote(locales.CppNoTools())
								} else {
									a.cppTable(s, rows)
								}
								if s.Base != nil {
									toolNote(map[string]string{
										"clt": locales.CppNoteClt(), "xcode": locales.CppNoteClt(),
										"build-essential": locales.CppNoteBuildEssential(), "msvc": locales.CppNoteMsvc(),
									}[s.Base.ID])
								}
								a.cppPath(st, active)
							})
						}, func() {
							ui.Dynamic(func() {
								a.readSnap()
								st, ok := a.cppState()
								if !ok {
									return
								}
								active := inventory.TerminalCopy(st.Installations)
								a.cppBaseCard(st.Cpp)
								a.cppCacheCard(st)
								a.cppVarsCard(st, active)
							})
						})
					})
				})
			})
		}, func() {
			ui.Dynamic(func() {
				a.readSnap()
				a.readGeneral()
				var emptyAction func()
				if plan, ok := a.compilerPlan(); ok {
					p := plan
					emptyAction = func() {
						ui.PrimaryButton("").Key("compiler-empty-install").Style(style.Height(controlHeight)).OnClick(func() { a.Propose(p) }).Children(func() {
							ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
								ui.Icon(Icon("plus")).Style(style.Width(14), style.Height(14))
								ui.Text(p.Title)
							})
						})
					}
				}
				a.toolEmptyWith("cpp", "C/C++", emptyAction)
			})
		})
	})
}

// compilerPlan is the plan that installs the OS's C and C++ compiler,
// when the scan found none.
func (a *App) compilerPlan() (ops.Plan, bool) {
	st, ok := a.Snapshot.Tool("cpp")
	if !ok || st.Err != "" || ops.CompilerFound(st) {
		return ops.Plan{}, false
	}
	var managers []inventory.PackageManager
	if pm, ok := a.Snapshot.Tool("packages"); ok {
		managers = pm.PackageManagers
	}
	return ops.CompilerPlan(managers, a.detect("cpp"))
}

// cppHeader is the logo, the toolset and where the other tools come from,
// and the cards: what cc runs, the build system and ccache.
func (a *App) cppHeader(st inventory.ToolState, active int) {
	s := st.Cpp
	var lead []string
	if s.Base != nil {
		lead = append(lead, strings.TrimSpace(s.Base.Name+" "+s.Base.Version))
	}
	all := make([]int, len(s.Tools))
	for i := range all {
		all[i] = i
	}
	for _, n := range sourceNames(s.Tools, all, -1) {
		if n != locales.SourceSystem() {
			lead = append(lead, n)
		}
	}
	toolHead("cpp", "C/C++", func() {}, strings.Join(lead, " · "), func() {
		if active >= 0 {
			in := st.Installations[active]
			caption := sourceName(in.Source)
			if s.Base != nil && in.Source.Kind == inventory.KindSystem {
				caption = strings.TrimSpace(s.Base.Name + " " + s.Base.Version)
			}
			stateCard(style.Palette.Success, locales.CppCompiler(), strings.TrimSpace(s.Compiler+" "+major(in.Version)), caption)
		} else {
			stateCard(pal.TextFaint, locales.CppCompiler(), "—", locales.NotInPath())
		}
		build := "—"
		caption := locales.NotInPath()
		for _, name := range []string{"cmake", "meson", "make"} {
			if in, ok := cppFirst(s, name); ok {
				build, caption = name+" "+minor(in.Version), sourceName(in.Source)
				break
			}
		}
		stateCard(pal.TextFaint, locales.CppBuild(), build, caption)
		if in, ok := cppFirst(s, "ccache"); ok {
			stateCard(pal.TextFaint, locales.CppCache(), "ccache "+minor(in.Version), sourceName(in.Source))
		} else {
			stateCard(pal.TextFaint, locales.CppCache(), "—", locales.NotInPath())
		}
	})
}

// cppTable lists the compilers and build systems: the version and what
// the program is, the source, the path and how it is run. The copy cc
// runs stands out.
func (a *App) cppTable(s *inventory.CppState, rows []inventory.Installation) {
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
		ui.Row().Style(style.Gap(10), style.Padding(9, 12, 9, 16)).Children(func() {
			ui.Text(locales.ColumnVersion()).Style(style.FontSize(11.5), style.FontWeight(600), style.TextColor(pal.TextFaint), style.Width(verW), style.NoShrink(true), style.SingleLine(true))
			ui.Text(locales.KubeClusterStatus()).Style(style.FontSize(11.5), style.FontWeight(600), style.TextColor(pal.TextFaint), style.Width(statusW), style.NoShrink(true), style.SingleLine(true))
			ui.Text(locales.ColumnSource()).Style(style.FontSize(11.5), style.FontWeight(600), style.TextColor(pal.TextFaint), style.Width(srcW), style.NoShrink(true), style.SingleLine(true))
			ui.Text(locales.ColumnFilePath()).Style(style.FontSize(11.5), style.FontWeight(600), style.TextColor(pal.TextFaint), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
			if a.Shell != nil {
				ui.Box().Style(style.Width(76), style.NoShrink(true))
			}
		})
		for _, in := range rows {
			first, _ := cppFirst(s, in.Tool)
			used := first.RealPath == in.RealPath && in.OnPath > 0
			row := ui.Row().Style(style.Gap(10), style.Padding(12, 12, 12, 16), style.Align(style.Center), style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0))
			row.Children(func() {
				ui.Column().Style(style.Width(verW), style.NoShrink(true), style.Gap(2)).Children(func() {
					v := in.Version
					if v == "" {
						v = locales.UnknownVersion()
					}
					ui.Text(v).Style(style.Font(FontMono), style.FontSize(13.5), style.SingleLine(true))
					clipped(cppLabel(s, in)).Style(style.FontSize(11.5), style.TextColor(pal.TextFaint))
				})
				ui.Row().Style(style.Width(statusW), style.NoShrink(true), style.Gap(5), style.Wrap(true), style.Align(style.Center)).Children(func() {
					switch {
					case used && strings.HasPrefix(in.Tool, "gcc-"):
						chip(pal.TextFaint, pal.Muted, pal.MonoText, locales.CppCommand(in.Tool))
					case used:
						chip(style.Palette.Success, pal.SuccessSoft, pal.SuccessText, locales.ChipInPath())
					case in.OnPath > 0:
						chip(pal.TextFaint, pal.Muted, pal.MonoText, locales.TagShadowed())
					default:
						ui.Text("—").Style(style.FontSize(11.5), style.TextColor(pal.TextFaint), style.SingleLine(true))
					}
				})
				ui.Row().Style(style.Width(srcW), style.NoShrink(true)).Children(func() { sourceBadge(in.Source) })
				p := tilde(in.Path, a.Home)
				clippedTip(p, FontMono, 11.5, 0).Style(style.TextColor(style.Palette.TextMuted), style.Grow(1), style.MinWidth(0))
				a.rowActions(in)
			})
		}
	})
}

// cppPath is how the terminal finds cc, and that macOS's gcc is clang.
func (a *App) cppPath(st inventory.ToolState, active int) {
	s := st.Cpp
	pathCard(s.Command, st.Installations, active, a.Home)
	if !s.GCCIsClang {
		return
	}
	if i := slices.IndexFunc(s.Tools, func(in inventory.Installation) bool { return strings.HasPrefix(in.Tool, "gcc-") }); i >= 0 {
		warningRow(locales.CppGccIsClang(major(s.Tools[i].Version), s.Tools[i].Tool))
	} else {
		toolNote(locales.CppGccIsClangOnly())
	}
}

// cppBaseCard is the OS's toolset, with make and pkg-config.
func (a *App) cppBaseCard(s *inventory.CppState) {
	listCard(locales.CppBase(), "", func() {
		if b := s.Base; b != nil {
			basePath := b.Path
			listRow(strings.TrimSpace(b.Name+" "+b.Version), true, tilde(basePath, a.Home), func() {
				if basePath != "" {
					a.pathActions("cpp-base", basePath)
				}
			})
		} else {
			cardNote(locales.CppNoBase())
		}
		for _, name := range []string{"make", "pkg-config"} {
			if in, ok := cppFirst(s, name); ok {
				toolPath := in.Path
				listRow(strings.TrimSpace(name+" "+in.Version), true, sourceName(in.Source)+" · "+tilde(toolPath, a.Home), func() {
					if toolPath != "" {
						a.pathActions("cpp-"+name, toolPath)
					}
				})
			}
		}
	})
}

// cppCacheCard is ccache: its cache's size and whether Cleanup offers it,
// and whether CMake builds go through it.
func (a *App) cppCacheCard(st inventory.ToolState) {
	in, ok := cppFirst(st.Cpp, "ccache")
	aside := ""
	if ok {
		aside = in.Version
	}
	listCard(locales.CppCache()+" · ccache", aside, func() {
		if !ok {
			cardNote(locales.CppNoCcache())
			return
		}
		var cache inventory.Cache
		var usage inventory.Usage
		counted := false
		if a.Sizes != nil {
			if i := slices.IndexFunc(a.Sizes.Caches, func(ch inventory.Cache) bool { return ch.ID == "ccache" }); i >= 0 {
				cache = a.Sizes.Caches[i]
				usage, counted = a.Sizes.Paths[cache.Path]
			}
		}
		if counted {
			caption := tilde(cache.Path, a.Home)
			var ccacheCand *cleanup.Candidate
			for _, cd := range a.candidates() {
				if cd.Kind == cleanup.Cache && cd.ID == "ccache" {
					cc := cd
					ccacheCand = &cc
					break
				}
			}
			if ccacheCand != nil {
				caption += " · " + locales.CppInCleanup()
			}
			cachePath := cache.Path
			listRow(locales.CppCacheSize(formatBytes(usage.Bytes)), false, caption, func() {
				ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
					canClean := ccacheCand != nil && ops.Cleans(*ccacheCand, a.Snapshot) && a.BuildPlan != nil
					if canClean {
						cand := *ccacheCand
						title := a.candidateTitle(cand)
						ui.Button(locales.CppCleanCache()).Key("cpp-clean-ccache").Style(style.Height(rowControlHeight), style.NoShrink(true)).OnClick(func() {
							snap, target := a.Snapshot, a.dockerTarget()
							a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
								return ops.CleanupPlan([]cleanup.Candidate{cand}, []string{title}, snap, env, target, nil)
							}, a.proposeOrSay)
						})
					}
					if canClean && cachePath != "" {
						rowActionDivider()
					}
					if cachePath != "" {
						a.pathActions("cpp-ccache", cachePath)
					}
				})
			})
		} else {
			cardNote(locales.CppNoCache())
		}
		launcher := st.Vars["CMAKE_C_COMPILER_LAUNCHER"]
		on := strings.Contains(launcher, "ccache")
		caption := "CMAKE_C_COMPILER_LAUNCHER=" + launcher
		if launcher == "" {
			caption = "CMAKE_C_COMPILER_LAUNCHER · " + locales.CppNotSet()
		}
		listRow(locales.CppCMake(), false, caption, func() { stateText(on) })
	})
}

// cppVarsCard is the variables that change what builds use, as the
// terminal sets them, and what is used when they are not set.
func (a *App) cppVarsCard(st inventory.ToolState, active int) {
	s := st.Cpp
	names := []string{"CC", "CXX", "CMAKE_GENERATOR"}
	if s.Base != nil && (s.Base.ID == "clt" || s.Base.ID == "xcode") {
		names = append(names, "SDKROOT")
	}
	listCard(locales.CppVars(), locales.CppVarsAside(), func() {
		for _, name := range names {
			if v := st.Vars[name]; v != "" {
				listRow(name, true, v, func() {})
				continue
			}
			caption := locales.CppNotSet()
			switch {
			case name == "CC" && active >= 0 && s.Compiler != "":
				caption += " · " + s.Command + " → " + s.Compiler
			case name == "SDKROOT":
				caption += " · " + locales.CppSdkFrom(s.Base.Name)
			}
			listRow(name, true, caption, func() {
				ui.Text("—").Style(style.TextColor(pal.TextFaint))
			})
		}
	})
}

// cppFirst is the copy of the command name that the terminal runs, else
// the first found.
func cppFirst(s *inventory.CppState, name string) (inventory.Installation, bool) {
	var found []inventory.Installation
	for _, in := range s.Tools {
		if in.Tool == name {
			found = append(found, in)
		}
	}
	if len(found) == 0 {
		return inventory.Installation{}, false
	}
	if i := inventory.TerminalCopy(found); i >= 0 {
		return found[i], true
	}
	return found[0], true
}

// cppLabel names the program a command runs, as Apple clang or GCC.
func cppLabel(s *inventory.CppState, in inventory.Installation) string {
	switch {
	case in.Tool == "clang" && s.AppleClang && in.Source.Kind == inventory.KindSystem:
		return "Apple clang"
	case in.Tool == "clang":
		return "Clang"
	case in.Tool == "gcc" || strings.HasPrefix(in.Tool, "gcc-"):
		return "GCC"
	}
	return map[string]string{"cmake": "CMake", "ninja": "Ninja", "meson": "Meson"}[in.Tool]
}

// major is a version's first number, as 17 of 17.0.0; minor its first
// two, as 3.31 of 3.31.2.
func major(v string) string {
	m, _, _ := strings.Cut(v, ".")
	return m
}

func minor(v string) string {
	parts := strings.SplitN(v, ".", 3)
	return strings.Join(parts[:min(len(parts), 2)], ".")
}
