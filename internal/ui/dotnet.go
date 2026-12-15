package ui

import (
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"golang.org/x/mod/semver"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/projects"
	"github.com/Blinks44/hearth/internal/versions"
	"github.com/Blinks44/hearth/locales"
)

func (a *App) dotnet(p page) {
	c := ui.Current()
	tabSig := boundSignal(
		func() int { a.readGeneral(); return a.dotnetTab },
		func(v int) { a.dotnetTab = v; a.Notify() },
	)
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
		a.headerWith(p.title(), p.subtitle(), headerExtras{after: func() {
			ui.Dynamic(func() {
				a.readSnap()
				a.installHeader("dotnet", a.dotnetRecommended())
			})
		}})
		hasDotnet := func() bool {
			a.readSnap()
			_, ok := a.toolState("dotnet")
			return ok
		}
		ui.Show(hasDotnet, func() {
			a.canvasScroll("dotnet-scroll", func() {
				ui.Column().Style(style.Gap(18), style.Padding(22, 28, 24, 28)).Children(func() {
					ui.Dynamic(func() {
						a.readSnap()
						st, ok := a.toolState("dotnet")
						if !ok {
							return
						}
						ins, _, sdks, runtimes := dotnetRows(st)
						rows := listed(ins)
						projs := a.toolProjects("dotnet")
						toolHead("dotnet", ".NET", func() {}, locales.DotnetSubtitle(), func() {
							stateCard(pal.TextFaint, locales.Installed(), locales.DotnetSDKCount(sdks), locales.DotnetRuntimeCount(runtimes))
							v, dot, caption := "—", pal.TextFaint, locales.NotInPath()
							if i := inventory.TerminalCopy(st.Installations); i >= 0 && st.Installations[i].Version != "" {
								v, dot, caption = st.Installations[i].Version, style.Palette.Success, "dotnet · SDK"
							}
							stateCard(dot, locales.InTerminal(), v, caption)
							a.toolProjectCard("dotnet", projs)
						})
						toolTabs("dotnet-tabs", tabSig, len(rows), len(projs))
					})
					ui.DynamicOn(tabSig.Get, func(tab int) {
						switch tab {
						case 0:
							columns(12, func() {
								ui.Dynamic(func() {
									a.readSnap()
									st, ok := a.toolState("dotnet")
									if !ok {
										return
									}
									ins, active, _, _ := dotnetRows(st)
									rows := listed(ins)
									now := c.Now()
									a.versionTable(ins, rows, active, func(in inventory.Installation) (string, bool) {
										dl, ok := a.DotnetVersions.Line(in.Version)
										ended := ok && dl.Ended(now)
										if in.Tool == "dotnet-runtime" {
											return in.Dotnet.Runtimes[0].Name, ended
										}
										if ok {
											return strings.ToUpper(dl.Support), ended
										}
										return "", false
									})
									toolNote(locales.DotnetNote())
									a.dotnetSelection(st)
									for _, in := range st.Installations {
										if in.Dotnet != nil && in.Dotnet.Err != "" {
											warningRow(locales.DotnetProbeFailed(in.Dotnet.Err))
										}
									}
								})
							}, func() {
								a.dotnetAvailable()
								ui.Dynamic(func() {
									a.readSnap()
									st, ok := a.toolState("dotnet")
									if !ok {
										return
									}
									a.managerCard(st, listed(st.Installations), inventory.TerminalCopy(st.Installations), nil)
									a.dotnetEnvironment(st)
									if i := inventory.TerminalCopy(st.Installations); i >= 0 {
										a.managedGlobalsCard("dotnet", locales.DotnetTools(), locales.DotnetNoTools(), st.Installations[i].Packages, "dotnet tool -g")
									}
								})
							})
						case 1:
							a.dotnetAvailable()
						case 2:
							ui.Dynamic(func() {
								a.readSnap()
								st, ok := a.toolState("dotnet")
								if !ok {
									return
								}
								a.toolProjectsTab("dotnet", st, a.toolProjects("dotnet"))
							})
						case 3:
							ui.Dynamic(func() {
								a.readSnap()
								st, ok := a.toolState("dotnet")
								if !ok {
									return
								}
								pathCard("dotnet", st.Installations, inventory.TerminalCopy(st.Installations), a.Home)
								a.dotnetEnvironment(st)
							})
						}
					})
				})
			})
		}, func() {
			ui.Dynamic(func() {
				a.readSnap()
				a.readGeneral()
				a.toolEmpty("dotnet", ".NET")
			})
		})
	})
}

func dotnetRows(st inventory.ToolState) (ins []inventory.Installation, active, sdks, runtimes int) {
	active = -1
	host := inventory.TerminalCopy(st.Installations)
	for i, in := range st.Installations {
		if in.Dotnet == nil {
			continue
		}
		for _, sdk := range in.Dotnet.SDKs {
			row := in
			row.Version, row.Path, row.RealPath = sdk.Version, sdk.Path, sdk.Path
			row.OnPath, row.InGUI = 0, 0
			row.Default = i == host && sdk.Version == in.Version
			if row.Default {
				active = len(ins)
			}
			ins = append(ins, row)
			sdks++
		}
		for _, runtime := range in.Dotnet.Runtimes {
			row := in
			row.Tool, row.Version, row.Path, row.RealPath = "dotnet-runtime", runtime.Version, runtime.Path, runtime.Path
			row.OnPath, row.InGUI = 0, 0
			row.Dotnet = &inventory.Dotnet{Runtimes: []inventory.DotnetEntry{runtime}}
			ins = append(ins, row)
			runtimes++
		}
	}
	return
}

func (a *App) dotnetSelection(st inventory.ToolState) {
	listCard(locales.DotnetSelection(), "global.json", func() {
		count := 0
		for _, p := range a.Projects {
			for _, s := range projects.Resolve(p, a.Snapshot, nil) {
				if s.Tool != "dotnet" {
					continue
				}
				count++
				value := "—"
				caption := ""
				if s.Terminal != nil {
					value = s.Terminal.Version
				}
				for _, ch := range s.Checks {
					caption = ch.File
					if ch.Want != "" {
						caption += " · " + ch.Want
					}
					if ch.SDK != nil && ch.SDK.RollForward != "" {
						caption += " · " + ch.SDK.RollForward
					}
					if !s.Checked {
						caption = locales.NotChecked()
					} else if ch.Err != "" {
						caption = locales.DotnetUnknown(ch.Err)
					}
				}
				listRow(filepath.Base(p.Dir), false, caption, func() { ui.Text(value).Style(style.Font(FontMono), style.FontSize(12)) })
				if s.Checked {
					if _, bad := s.Unmet(); bad {
						ui.Box().Style(style.Padding(0, 12, 10, 12)).Children(func() { warningRow(locales.DotnetMissing(filepath.Base(p.Dir))) })
					}
				}
			}
		}
		if count == 0 {
			cardNote(locales.DotnetNoProjects())
		}
		v := "—"
		if i := inventory.TerminalCopy(st.Installations); i >= 0 && st.Installations[i].Version != "" {
			v = st.Installations[i].Version
		}
		listRow(locales.DotnetDefault(), false, "", func() { ui.Text(v).Style(style.Font(FontMono), style.FontSize(12)) })
	})
}

func (a *App) dotnetEnvironment(st inventory.ToolState) {
	listCard(locales.DotnetEnvironment(), "", func() {
		for _, key := range []string{"DOTNET_ROOT", "DOTNET_ROOT_ARM64", "DOTNET_ROOT_X64", "DOTNET_ROOT_X86"} {
			raw := st.Vars[key]
			if key != "DOTNET_ROOT" && raw == "" {
				continue
			}
			value := tilde(raw, a.Home)
			if value == "" {
				value = locales.DotnetRootDefault()
			}
			k, p := key, raw
			listRow(k, true, value, func() {
				if p != "" {
					a.pathActions("dotnet-"+k, p)
				}
			})
		}
		value := st.Vars["DOTNET_CLI_TELEMETRY_OPTOUT"]
		caption := "DOTNET_CLI_TELEMETRY_OPTOUT=" + value
		if value == "" {
			caption = locales.DotnetTelemetryDefault()
		}
		on := locales.DotnetTelemetryOn()
		if value == "1" || strings.EqualFold(value, "true") {
			on = locales.DotnetTelemetryOff()
		}
		listRow(locales.DotnetTelemetry(), false, caption, func() { ui.Text(on).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted)) })
	})
}

func (a *App) dotnetLines() []versions.DotnetLine {
	if a.DotnetVersions == nil {
		return nil
	}
	return a.DotnetVersions.Lines
}
func (a *App) dotnetAvailable() {
	c := ui.Current()
	aside := reactiveAside(func() string {
		a.readSnap()
		st, _ := a.toolState("dotnet")
		st.Tool = "dotnet"
		return a.availableAside(st, "")
	})
	listCardHeader(locales.AvailableTitle(), aside, func() {
		ui.Dynamic(func() {
			a.readSnap()
			st, _ := a.toolState("dotnet")
			st.Tool = "dotnet"
			if a.DotnetVersions == nil {
				text := locales.VersionsLoading()
				if a.DotnetVersionsErr != "" {
					text = locales.VersionsFailed(a.DotnetVersionsErr)
				}
				cardNote(text)
				return
			}
			ins, active, _, _ := dotnetRows(st)
			now := c.Now()
			for _, l := range a.DotnetVersions.Lines {
				needed := false
				for _, p := range a.Projects {
					for _, r := range p.Requirements {
						if r.Tool == "dotnet" && strings.HasPrefix(r.Want, dotnetLinePrefix(l.Version)+".") {
							needed = true
						}
					}
				}
				ended := l.Ended(now)
				if ended && !needed {
					continue
				}
				caption := strings.ToUpper(l.Support)
				if strings.Contains(l.Version, "-") {
					caption += " · " + locales.DotnetPreview()
				}
				if l.End != "" {
					caption += " · " + l.End
				}
				if ended {
					caption += " · " + locales.ChipSupportEnded()
				}
				note, installed, update := dotnetReleaseNote(l.Version, ins, active)
				if note != "" {
					caption += " · " + note
				}
				listRow("SDK "+l.Version, true, caption, func() {
					if update {
						ui.Text(locales.TagRecommended()).Style(style.FontSize(10.5), style.FontWeight(500), style.TextColor(pal.AccentInk), style.Padding(1, 6), style.Radius(5), style.Background(pal.AccentSoft), style.SingleLine(true))
					}
					if !installed {
						a.installButton(st, l.Version, "SDK "+l.Version)
					}
				})
			}
		})
		a.customVersionRow("dotnet", "9.0.100")
	})
}

func dotnetReleaseNote(v string, ins []inventory.Installation, active int) (note string, installed, update bool) {
	prefix := dotnetLinePrefix(v) + "."
	newest := -1
	for i, in := range ins {
		if in.Tool != "dotnet" || in.Version == "" {
			continue
		}
		if in.Version == v {
			return locales.NoteInstalled(), true, false
		}
		if strings.HasPrefix(in.Version, prefix) && (newest < 0 || semver.Compare("v"+in.Version, "v"+ins[newest].Version) > 0) {
			newest = i
		}
	}
	if newest >= 0 && semver.Compare("v"+ins[newest].Version, "v"+v) < 0 {
		return locales.NoteUpdateFor(ins[newest].Version), false, active >= 0 && ins[active].Version == ins[newest].Version
	}
	return "", false, false
}

func dotnetLinePrefix(v string) string {
	parts := strings.Split(v, ".")
	if len(parts) < 2 {
		return v
	}
	return strings.Join(parts[:2], ".")
}

// dotnetRecommended is the newest SDK of the newest line with long-term
// support still in it.
func (a *App) dotnetRecommended() string {
	for _, l := range a.dotnetLines() {
		if l.Support == "lts" && l.Phase == "active" && !strings.Contains(l.Version, "-") {
			return l.Version
		}
	}
	return ""
}
