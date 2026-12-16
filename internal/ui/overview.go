package ui

import (
	"cmp"
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/aiquota"
	"github.com/Blinks44/hearth/internal/detect"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/issues"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/projects"
	"github.com/Blinks44/hearth/internal/report"
	"github.com/Blinks44/hearth/internal/sysmon"
	"github.com/Blinks44/hearth/locales"
)

// Hard caps keep Overview scannable even with 30+ projects, 15+ tools, or 5+ AI agents.
const (
	shownOverviewProjects = 4
	shownOverviewTools    = 8
	shownOverviewQuotas   = 3
)

var (
	overviewHeroGradient = ui.LinearGradient{
		Angle: 135,
		Stops: []ui.GradientStop{
			{Color: pal.HeroFrom, At: 0},
			{Color: pal.HeroMid, At: 0.55},
			{Color: pal.HeroTo, At: 1},
		},
	}

	overviewHeroWideStyle = style.Of(
		style.Direction(style.Horizontal),
		style.Gap(18),
		style.Padding(14, 18),
		style.Align(style.Center),
	)
	overviewHeroNarrowStyle = style.Of(
		style.Direction(style.Vertical),
		style.Gap(12),
		style.Padding(14, 16),
		style.Align(style.Stretch),
	)

	overviewStatWideStyle   = style.Of(style.MinWidth(134), style.Padding(6, 12))
	overviewStatNarrowStyle = style.Of(style.Grow(1), style.MinWidth(0), style.Padding(6, 10))
)

// overviewPage is how the environment stands: a compact status strip, a
// merged live bar, projects & pinned tools on the left, and live AI quotas /
// agents and system resources on the right.
func (a *App) overviewPage(p page) {
	c := ui.Current()
	isNarrow := narrowReader()
	showStart := func() bool {
		a.readGeneral()
		a.readSnap()
		return !a.StartHidden && (a.firstScan() || a.bareComputer() || len(a.Projects) == 0)
	}
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
		a.headerWith(p.title(), p.subtitle(), headerExtras{after: func() {
			ui.Button("").Key("copy-report").Style(style.Height(controlHeight)).Label(locales.CopyReport()).Tooltip(locales.CopyReportHint()).OnClick(func() {
				visibleRaw := a.visibleRawIssues(a.issues())
				c.WriteClipboard(a.report(visibleRaw))
				c.Toast(locales.ReportCopied())
			}).Children(func() {
				ui.Icon(Icon("copy")).Style(style.Width(13), style.Height(13), style.TextColor(style.Palette.TextMuted))
				ui.Text(locales.CopyReport()).Style(style.SingleLine(true))
			})
		}})
		a.canvasScroll("overview-scroll", func() {
			ui.Column().Style(style.Gap(14), style.Padding(18, 28, 24, 28)).Children(func() {
				a.hero()
				ui.Show(showStart, a.startActions)
				ui.Show(isNarrow, func() {
					ui.Column().Style(style.Gap(14)).Children(func() {
						a.liveSummary()
						a.overviewProjects()
						a.toolCards()
						a.overviewAIColumn()
						a.overviewResourcesCard()
					})
				}, func() {
					ui.Row().Style(style.Gap(16), style.Align(style.Start)).Children(func() {
						ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(14)).Children(func() {
							a.liveSummary()
							a.overviewProjects()
							a.toolCards()
						})
						ui.Column().Style(style.Width(352), style.NoShrink(true), style.Gap(14)).Children(func() {
							a.overviewAIColumn()
							a.overviewResourcesCard()
						})
					})
				})
			})
		})
	})
}

// startActions introduces the existing pages until the user dismisses it
// or completes basic setup (dev tools installed + at least one project added).
func (a *App) startActions() {
	isNarrow := narrowReader()
	ui.Dynamic(func() {
		a.readSnap()
		a.readGeneral()
		cols := 4
		if isNarrow() {
			cols = 2
		}
		ui.Column().Key("start-actions").Style(style.Gap(10)).Children(func() {
			ui.Row().Style(style.Align(style.Center)).Children(func() {
				ui.Text(locales.StartTitle()).Style(style.FontSize(14), style.FontWeight(600), style.Grow(1))
				ui.ButtonBase().Key("start-dismiss").Label(locales.StartDismiss()).OnClick(func() {
					a.StartHidden = true
					a.savePreferences()
					a.Notify()
				}).Children(func() {
					ui.Text(locales.StartDismiss()).Style(style.FontSize(12), style.TextColor(pal.TextFaint))
				})
			})
			ui.Box().Style(style.Columns(style.Repeat(cols, style.Fr(1))), style.Gap(10)).Children(func() {
				install := func() {
					a.startCard("start-install", locales.StartInstall(), locales.StartInstallHint(), true, func() {
						a.setup.wizard = a.bareComputer()
						a.router.Push(setupPage)
					})
				}
				if a.bareComputer() {
					install()
				}
				title, hint := locales.StartProject(), locales.StartProjectHint()
				if len(a.Projects) == 0 {
					title, hint = locales.AddProjectTitle(), locales.StartAddProjectHint()
				}
				a.startCard("start-project", title, hint, len(a.Projects) > 0 || a.ChooseFolder != nil, func() {
					if len(a.Projects) == 0 {
						a.ChooseFolder()
					} else {
						a.router.Push(projectsPage.path)
					}
				})
				hint = locales.StartIssuesHint()
				if a.firstScan() {
					hint = locales.StartCheckingHint()
				}
				a.startCard("start-issues", locales.StartIssues(), hint, !a.firstScan(), func() { a.router.Push(problemsPage) })
				if !a.bareComputer() {
					install()
				}
				a.startCard("start-ai", locales.StartAI(), locales.StartAIHint(), true, func() { a.router.Push("/ai/agents") })
			})
		})
	})
}

func (a *App) startCard(key, title, hint string, enabled bool, open func()) {
	e := ui.ButtonBase().Key(key).Group().Style(
		style.Direction(style.Vertical), style.Justify(style.Start), style.Align(style.Stretch),
		style.TextAlign(style.Start), style.Gap(6), style.Padding(12, 14),
		style.MinHeight(86), style.MinWidth(0), style.Radius(12),
		style.Background(style.Palette.Background),
		style.BorderWidth(1), style.BorderColor(pal.Divider),
		colorFade,
	).Label(title).Disabled(!enabled).OnClick(open)
	if enabled {
		e.Style(style.Hover(style.Background(pal.RowHover)))
	}
	e.Children(func() {
		ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
			ui.Text(title).Style(style.FontSize(13), style.FontWeight(600), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
			chev := ui.Icon(Icon("chevron-right")).Style(
				style.Width(14), style.Height(14), style.NoShrink(true),
				style.TextColor(pal.TextFaint), colorFade,
			)
			if enabled {
				chev.Style(style.GroupHover(style.TextColor(Accent)))
			}
		})
		ui.Text(hint).Style(style.FontSize(11.5), style.TextColor(style.Palette.TextMuted))
	})
}

// liveTile is one compact status cell in the Overview's unified "Right now" bar.
type liveTile struct {
	key, title, value, caption string
	dot, captionColor          style.Color
	open                       func()
}

// liveSummaryRows splits cells cleanly on narrow windows and keeps up to 4 on a single row.
func liveSummaryRows(tiles []liveTile, isNarrow bool) [][]liveTile {
	n := len(tiles)
	if n == 0 {
		return nil
	}
	if !isNarrow && n <= 4 {
		return [][]liveTile{tiles}
	}
	if n <= 2 {
		return [][]liveTile{tiles}
	}
	if n == 4 {
		return [][]liveTile{tiles[:2], tiles[2:]}
	}
	per := 3
	if isNarrow {
		per = 2
	}
	var rows [][]liveTile
	for i := 0; i < n; i += per {
		rows = append(rows, tiles[i:min(i+per, n)])
	}
	return rows
}

// liveSummary renders the unified "Right now" bar as a single rounded card with
// thin vertical dividers between cells (Docker, Kubernetes, Databases & ports, MCP).
func (a *App) liveSummary() {
	isNarrow := narrowReader()
	ui.Dynamic(func() {
		a.readSnap()
		a.readGeneral()
		a.readDocker()
		a.readKube()
		a.readAI()
		a.readOps()
		if a.firstScan() || a.bareComputer() {
			return
		}
		found := a.visibleRawIssues(a.issues())
		tiles := a.liveSummaryTiles(found)
		if len(tiles) == 0 {
			return
		}
		rows := liveSummaryRows(tiles, isNarrow())
		ui.Column().Key("live-summary").Style(
			style.Radius(12), style.Overflow(style.Clip),
			style.Background(style.Palette.Background),
			style.BorderWidth(1), style.BorderColor(pal.Divider),
		).Children(func() {
			for rIdx, row := range rows {
				rowBox := ui.Row().Key("live-row:" + strconv.Itoa(rIdx)).Style(style.Align(style.Stretch))
				if rIdx > 0 {
					rowBox.Style(style.BorderWidth(1, 0, 0, 0), style.BorderColor(pal.Line))
				}
				rowBox.Children(func() {
					for i, tile := range row {
						if i > 0 {
							ui.Box().Style(style.Width(1), style.Background(pal.Line), style.NoShrink(true))
						}
						liveSummaryCell(tile)
					}
				})
			}
		})
	})
}

func (a *App) liveSummaryTiles(found []issues.Issue) []liveTile {
	var out []liveTile

	// 1. Docker engine status and running containers.
	if st, ok := a.Snapshot.Tool("docker"); ok && st.Docker != nil && (len(listed(st.Installations)) > 0 || len(st.Docker.Contexts) > 0) {
		d := st.Docker
		var sel *inventory.DockerContext
		for i := range d.Contexts {
			if d.Contexts[i].Name == d.Selected {
				sel = &d.Contexts[i]
				break
			}
		}
		label := d.Selected
		if sel != nil && sel.Engine != "" {
			label = sel.Engine
		}
		if label == "" {
			label = "Docker"
		}
		running, total := d.Running, d.Containers
		if sel != nil && a.engine.data != nil && a.engine.target == sel.Endpoint {
			running, total = a.engine.data.Running, a.engine.data.Containers
		}
		tile := liveTile{
			key: "live-docker", title: "Docker", dot: pal.TextFaint, captionColor: pal.TextFaint,
			open: func() { a.router.Push(a.entryPath(dockerPage)) },
		}
		switch {
		case sel != nil && sel.Local && sel.Status == "available":
			tile.dot = style.Palette.Success
			tile.value = locales.LiveDockerRunning(running)
			tile.caption = label
			if total > 0 {
				tile.caption = label + " · " + locales.LiveDockerTotal(total)
			}
		case sel != nil && sel.Local && sel.Denied:
			tile.dot = style.Palette.Warning
			tile.value = locales.DockerDeniedTitle()
			tile.caption = label
		case sel != nil && sel.Local && sel.Status == "unavailable":
			tile.dot = style.Palette.Warning
			tile.value = locales.LiveDockerStopped()
			tile.caption = label
		default:
			tile.value = label
			tile.caption = locales.DockerRemote()
		}
		out = append(out, tile)
	}

	// 2. Active Kubernetes context.
	cli := a.cliState()
	_, hasKubectl := cliCopy(cli, "kubectl")
	if len(cli.KubeContexts) > 0 || hasKubectl {
		current := kubeCurrent(cli)
		active := kubeContextCount(cli)
		tile := liveTile{
			key: "live-kube", title: "Kubernetes", dot: pal.TextFaint, captionColor: pal.TextFaint,
			open: func() { a.router.Push(a.entryPath(kubePage)) },
		}
		if current != nil {
			tile.dot = pal.Info
			if ch, ok := a.kubeChecks[current.Name]; ok && !ch.running {
				if ch.res.State == detect.KubeReachable {
					tile.dot = style.Palette.Success
				} else {
					tile.dot = style.Palette.Warning
				}
			}
			tile.value = current.Name
			tile.caption = namespaceOf(*current) + " · " + locales.LiveKubeContexts(active)
		} else {
			tile.value = locales.LiveKubeNoContext()
			tile.caption = "kubectl"
		}
		out = append(out, tile)
	}

	// 3. Databases & listening ports merged into a single calm cell when both exist.
	servers := inventory.DatabaseServers(a.Snapshot)
	ports := a.portRows()
	hasConflict := slices.ContainsFunc(found, func(is issues.Issue) bool { return is.Kind == issues.DatabasePortConflict })
	switch {
	case len(servers) > 0 && len(ports) > 0:
		runningDB := 0
		var kinds []string
		for _, db := range servers {
			if db.Status == "running" {
				runningDB++
				if !slices.Contains(kinds, db.Kind) && len(kinds) < 2 {
					kinds = append(kinds, db.Kind)
				}
			}
		}
		dot := pal.Info
		if hasConflict {
			dot = style.Palette.Warning
		} else if runningDB > 0 {
			dot = style.Palette.Success
		}
		caption := strings.Join(kinds, ", ")
		if caption == "" {
			caption = locales.LiveServersCount(len(servers))
		}
		out = append(out, liveTile{
			key:          "live-db-ports",
			title:        locales.OverviewRightNowDbsPorts(),
			value:        locales.OverviewRightNowDbsPortsVal(runningDB, len(ports)),
			caption:      caption,
			dot:          dot,
			captionColor: pal.TextFaint,
			open:         func() { a.router.Push("/tools/databases") },
		})
	case len(servers) > 0:
		runningDB := 0
		var kinds []string
		for _, db := range servers {
			if db.Status == "running" {
				runningDB++
				if !slices.Contains(kinds, db.Kind) && len(kinds) < 2 {
					kinds = append(kinds, db.Kind)
				}
			}
		}
		dot := pal.TextFaint
		if hasConflict {
			dot = style.Palette.Warning
		} else if runningDB > 0 {
			dot = style.Palette.Success
		}
		caption := strings.Join(kinds, ", ")
		if caption == "" {
			caption = locales.LiveServersCount(len(servers))
		}
		out = append(out, liveTile{
			key: "live-db", title: locales.DatabasesTitle(), value: locales.LiveDockerRunning(runningDB),
			caption: caption, dot: dot, captionColor: pal.TextFaint,
			open: func() { a.router.Push("/tools/databases") },
		})
	case len(ports) > 0:
		inProjects := 0
		for _, r := range ports {
			if r.Project != "" {
				inProjects++
			}
		}
		caption := locales.PortsListeningCaption()
		if inProjects > 0 {
			caption = locales.LivePortsInProjects(inProjects)
		}
		dot := pal.Info
		if hasConflict {
			dot = style.Palette.Warning
		}
		out = append(out, liveTile{
			key: "live-ports", title: locales.PortsTitle(), value: locales.LivePortsListening(len(ports)),
			caption: caption, dot: dot, captionColor: pal.TextFaint,
			open: func() { a.router.Push(portsPage) },
		})
	}

	// 4. MCP servers summary.
	if mcps := a.configuredMCPItems(); len(mcps) > 0 {
		agents := map[string]bool{}
		mcpIssues := 0
		for _, m := range mcps {
			for _, ag := range m.agents() {
				agents[ag] = true
			}
			if m.conflict() {
				mcpIssues++
			}
		}
		for _, is := range found {
			if is.Kind == issues.MCPMissing || is.Kind == issues.PlainSecret {
				mcpIssues++
			}
		}
		tile := liveTile{
			key: "live-mcp", title: "MCP", value: locales.LiveServersCount(len(mcps)),
			caption: locales.LiveMcpAgents(len(agents)), dot: style.Palette.Success, captionColor: pal.TextFaint,
			open: func() { a.router.Push(mcpPage) },
		}
		if mcpIssues > 0 {
			tile.dot = style.Palette.Warning
			tile.caption += " · " + locales.ChipIssues(mcpIssues)
			tile.captionColor = pal.WarningText
		}
		out = append(out, tile)
	}
	return out
}

func liveSummaryCell(tile liveTile) {
	e := ui.ButtonBase().Key(tile.key).Group().Style(
		style.Direction(style.Vertical), style.Grow(1), style.Basis(0), style.MinWidth(0),
		style.Justify(style.Start), style.Align(style.Stretch), style.TextAlign(style.Start),
		style.Gap(3), style.Padding(10, 12), style.MinHeight(64),
		style.Hover(style.Background(pal.RowHover)),
		colorFade,
	).Label(tile.title).OnClick(tile.open)
	e.Children(func() {
		ui.Row().Style(style.Gap(5), style.Align(style.Center)).Children(func() {
			ui.Box().Style(style.Width(6), style.Height(6), style.Radius(3), style.NoShrink(true), style.Background(tile.dot))
			ui.Text(tile.title).Style(style.FontSize(11), style.FontWeight(500), style.TextColor(style.Palette.TextMuted), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
			ui.Icon(Icon("chevron-right")).Style(
				style.Width(11), style.Height(11), style.NoShrink(true),
				style.TextColor(pal.TextFaint),
				style.GroupHover(style.TextColor(Accent)),
				colorFade,
			)
		})
		clipped(tile.value).Style(style.FontSize(13.5), style.FontWeight(600)).ContentTransition(numericTransition)
		clipped(tile.caption).Style(style.FontSize(10.5), style.TextColor(tile.captionColor))
	})
}

// report is the environment as text to paste elsewhere, without secrets
// and personal paths.
func (a *App) report(found []issues.Issue) string {
	return report.Write(a.Snapshot, a.Projects, found, report.Info{Version: a.AppVersion, OS: a.OS, Home: a.Home})
}

// issueLists are the loaded release lists used to judge version support.
func (a *App) issueLists() issues.Lists {
	return issues.Lists{
		Node:   a.NodeVersions,
		Go:     a.GoVersions,
		Python: a.PythonVersions,
		PHP:    a.PHPVersions,
		Ruby:   a.RubyVersions,
		Java:   a.JavaVersions,
		Rust:   a.RustVersions,
		Dotnet: a.DotnetVersions,
	}
}

// issues are what needs attention in the last scan, warnings first; nil
// before the first scan.
func (a *App) issues() []issues.Issue {
	now := a.now()
	lists := a.issueLists()
	key := issuesMemoKey{
		snapshot:     sigSnapshot(a.Snapshot),
		projectsHash: hashProjects(a.Projects),
		projectsLen:  len(a.Projects),
		lists:        lists,
		minute:       now.Unix() / 60,
	}
	if a.issuesCache.valid && a.issuesCache.key == key {
		return a.issuesCache.items
	}
	found := issues.FindWithLists(a.Snapshot, a.Projects, lists, now)
	slices.SortStableFunc(found, func(x, y issues.Issue) int { return cmp.Compare(y.Severity, x.Severity) })
	a.issuesCache = issuesMemo{valid: true, key: key, items: found}
	return found
}

// firstScan reports that no scan has finished yet.
func (a *App) firstScan() bool { return a.Snapshot == nil }

// hero renders a compact 1-row top status strip without nested white boxes:
// status chip + title + summary on the left, 3 clickable counters separated
// by thin vertical dividers on the right.
func (a *App) hero() {
	isNarrow := narrowReader()
	readAttention := func() []attentionItem {
		a.readSnap()
		a.readGeneral()
		a.readAI()
		a.readOps()
		visible, _ := a.visibleIssues(a.issues())
		return needAttention(visible)
	}

	ui.Box().Style(
		style.Radius(12),
		ui.GradientFill(overviewHeroGradient),
		style.BorderWidth(1),
		style.BorderColor(pal.HeroBorder),
		style.Dynamic(func() style.Attr {
			if isNarrow() {
				return overviewHeroNarrowStyle
			}
			return overviewHeroWideStyle
		}),
	).Children(func() {
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(5)).Children(func() {
			ui.Dynamic(func() {
				found := readAttention()
				tools := a.foundTools()
				foundText := locales.HeroFound(len(tools))
				if n := len(a.foundAgents()); n > 0 {
					foundText = locales.HeroFoundAll(len(tools), n)
				}
				title, text := locales.HeroAllGood(), foundText+" "+locales.HeroNoIssues()
				bare := a.bareComputer()
				ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Wrap(true)).Children(func() {
					switch n := len(found); {
					case bare:
						heroChip(pal.Info, pal.Info.Alpha(0.12), pal.Info, locales.ChipBare())
					case a.firstScan():
						heroChip(pal.Info, pal.Info.Alpha(0.12), pal.Info, locales.ChipChecking())
						title, text = locales.HeroFirstScan(), locales.HeroFirstScanText()
					case n == 0:
						heroChip(style.Palette.Success, pal.SuccessSoft, pal.SuccessText, locales.ChipReadyToWork())
					default:
						title = locales.HeroAlmost()
						if n >= 3 {
							title = locales.HeroAttention()
						}
						text = foundText
					}
					if bare {
						title, text = locales.HeroBare(), locales.HeroBareText()
					}
					ui.Text(title).Style(style.FontSize(17), style.FontWeight(600), style.SingleLine(true))
				})
				ui.Text(text).Style(style.FontSize(12.5), style.TextColor(style.Palette.TextMuted))
				if bare {
					ui.PrimaryButton(locales.HeroBareAction()).Key("hero-setup").Style(style.Height(controlHeight), style.AlignSelf(style.Start), style.Margin(4, 0, 0, 0)).OnClick(func() {
						a.setup.wizard = true
						a.router.Push(setupPage)
					})
				}
				if n := a.changesSince(); n > 0 {
					lbl := locales.ChangesLink(n)
					ui.ButtonBase().Key("changes-link").Group().Style(
						style.Direction(style.Horizontal), style.AlignSelf(style.Start),
						style.Gap(4), style.Align(style.Center),
						style.TextColor(Accent),
						style.Hover(style.TextColor(pal.AccentInk)),
						colorFade,
					).Label(lbl).OnClick(func() { a.router.Push(changesPage.path) }).Children(func() {
						ui.Text(lbl).Style(style.FontSize(12), style.FontWeight(500), style.SingleLine(true))
						ui.Icon(Icon("chevron-right")).Style(style.Width(12), style.Height(12))
					})
				}
			})
		})
		ui.Row().Style(style.Gap(0), style.NoShrink(true), style.Align(style.Stretch)).Children(func() {
			ui.Show(func() bool { return !isNarrow() }, func() {
				ui.Box().Style(style.Width(1), style.Background(pal.HeroBorder), style.Margin(2, 6, 2, 0), style.NoShrink(true))
			})

			heroStat("stat-issues", isNarrow,
				func() style.Color {
					found := readAttention()
					if a.firstScan() {
						return pal.TextFaint
					}
					if len(found) > 0 {
						return style.Palette.Warning
					}
					return style.Palette.Success
				},
				func() string {
					found := readAttention()
					if a.firstScan() {
						return "—"
					}
					return strconv.Itoa(len(found))
				},
				func() string { a.readGeneral(); return locales.HeroProblems() },
				func() string { a.readGeneral(); return locales.HeroProblemsCaption() },
				func() { a.router.Push(problemsPage) },
			)
			ui.Box().Style(style.Width(1), style.Background(pal.HeroBorder), style.Margin(6, 2), style.NoShrink(true))

			heroStat("stat-updates", isNarrow,
				func() style.Color {
					a.readSnap()
					a.readGeneral()
					a.readAI()
					v := a.updateCount()
					if v == "0" {
						return style.Palette.Success
					}
					if v != "—" {
						return pal.Info
					}
					return pal.TextFaint
				},
				func() string {
					a.readSnap()
					a.readGeneral()
					a.readAI()
					return a.updateCount()
				},
				func() string { a.readGeneral(); return locales.HeroUpdates() },
				func() string { a.readGeneral(); return locales.HeroUpdatesCaption() },
				func() { a.router.Push(updatesPage) },
			)
			ui.Box().Style(style.Width(1), style.Background(pal.HeroBorder), style.Margin(6, 2), style.NoShrink(true))

			heroStat("stat-free", isNarrow,
				func() style.Color {
					a.readSnap()
					a.readGeneral()
					if a.Sizes == nil {
						return pal.TextFaint
					}
					if freeable(a.candidates()) == 0 {
						return style.Palette.Success
					}
					return Accent
				},
				func() string {
					a.readSnap()
					a.readGeneral()
					if a.Sizes == nil {
						return "—"
					}
					return cleanupAmount(a.candidates())
				},
				func() string { a.readGeneral(); return locales.StatFree() },
				func() string {
					a.readSnap()
					a.readGeneral()
					if a.Sizes == nil {
						return locales.CleanupCounting()
					}
					return locales.StatFreeCaption()
				},
				func() { a.router.Push(cleanupPage) },
			)
		})
	})
}

// heroChip is the hero's status: a dot and a text on a soft background.
func heroChip(dot, bg, text style.Color, label string) {
	ui.Row().Style(style.AlignSelf(style.Start), style.Gap(5), style.Padding(2, 8, 2, 7), style.Radius(10), style.Align(style.Center), style.Background(bg)).Children(func() {
		ui.Box().Style(style.Width(6), style.Height(6), style.Radius(3), style.Background(dot))
		ui.Text(label).Style(style.FontSize(11), style.FontWeight(500), style.TextColor(text), style.SingleLine(true))
	})
}

// heroStat is one borderless counter cell inside the hero status strip with
// smooth numericTransition digit rolling as counts update.
func heroStat(key string, isNarrow func() bool, dot func() style.Color, value, label, caption func() string, open func()) {
	e := ui.ButtonBase().Key(key).Group().Style(
		style.Direction(style.Vertical), style.Align(style.Stretch),
		style.Gap(2), style.Radius(8),
		style.Hover(style.Background(pal.StatBg)),
		style.Dynamic(func() style.Attr {
			if isNarrow() {
				return overviewStatNarrowStyle
			}
			return overviewStatWideStyle
		}),
		colorFade,
	).Label(label).OnClick(open)
	e.Children(func() {
		ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
			ui.Text(value).Style(
				style.FontSize(func() float32 {
					if len([]rune(value())) > 8 {
						return 16
					}
					return 19
				}),
				style.FontWeight(600), style.Grow(1), style.MinWidth(0), style.SingleLine(true),
			).ContentTransition(numericTransition)
			ui.Icon(Icon("chevron-right")).Style(
				style.Width(12), style.Height(12), style.NoShrink(true),
				style.TextColor(pal.TextFaint),
				style.GroupHover(style.TextColor(Accent)),
				colorFade,
			)
		})
		ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
			ui.Box().Style(style.Width(6), style.Height(6), style.Radius(3), style.Background(dot), colorFade)
			ui.Text(label).Style(style.FontSize(11.5), style.FontWeight(500), style.SingleLine(true))
		})
		ui.Text(caption).Style(style.FontSize(10.5), style.TextColor(pal.TextFaint), style.SingleLine(true))
	})
}

// foundTools are the tools the last scan found a copy of, in its order.
func (a *App) foundTools() []inventory.ToolState {
	if a.Snapshot == nil {
		return nil
	}
	var out []inventory.ToolState
	for _, ts := range a.Snapshot.Tools {
		if len(listed(ts.Installations)) > 0 {
			out = append(out, ts)
		}
	}
	return out
}

// bareComputer reports that the last scan found only what the system
// brings and no AI agent: a new computer, which the wizard sets up.
func (a *App) bareComputer() bool {
	if a.Snapshot == nil || len(a.foundAgents()) > 0 {
		return false
	}
	for _, ts := range a.foundTools() {
		for _, i := range listed(ts.Installations) {
			if ts.Installations[i].Source.Kind != inventory.KindSystem {
				return false
			}
		}
	}
	return true
}

func (a *App) isOverviewToolPinned(id string) bool {
	return slices.Contains(a.OverviewPinnedTools, id)
}

func (a *App) toggleOverviewToolPin(id string) {
	if a.isOverviewToolPinned(id) {
		a.OverviewPinnedTools = slices.DeleteFunc(slices.Clone(a.OverviewPinnedTools), func(s string) bool { return s == id })
	} else {
		a.OverviewPinnedTools = append(slices.Clone(a.OverviewPinnedTools), id)
	}
	a.savePreferences()
	a.Notify()
}

// toolCards renders tools inside a single compact card with a 2-column grid,
// capped at 8 by default (pinned first, then with issues, then alphabetical).
func (a *App) toolCards() {
	ui.DynamicOn(func() string {
		a.readSnap()
		a.readGeneral()
		a.readOps()
		var b strings.Builder
		b.WriteString(locales.SectionTools())
		if a.firstScan() {
			b.WriteString("|scan")
			return b.String()
		}
		if a.overviewToolsAll {
			b.WriteString("|all")
		}
		b.WriteString("|pins:")
		for _, id := range a.OverviewPinnedTools {
			b.WriteString(id)
			b.WriteByte(',')
		}
		found := a.visibleRawIssues(a.issues())
		for _, ts := range a.foundTools() {
			b.WriteByte('|')
			b.WriteString(ts.Tool)
			b.WriteByte(':')
			b.WriteString(strconv.Itoa(len(ts.Installations)))
			if active := inventory.TerminalCopy(ts.Installations); active >= 0 {
				b.WriteByte('@')
				b.WriteString(ts.Installations[active].Version)
			}
			for _, is := range found {
				if c := toolChip(is, ts.Tool); c != "" {
					b.WriteByte('!')
					b.WriteString(c)
				}
			}
		}
		return b.String()
	}, func(_ string) {
		found := a.visibleRawIssues(a.issues())
		tools := a.foundTools()
		hasIssue := func(ts inventory.ToolState) bool {
			return slices.ContainsFunc(found, func(is issues.Issue) bool { return toolChip(is, ts.Tool) != "" })
		}
		pinIndex := func(id string) int {
			if idx := slices.Index(a.OverviewPinnedTools, id); idx >= 0 {
				return idx
			}
			return -1
		}
		pinnedCount := 0
		for _, ts := range tools {
			if pinIndex(ts.Tool) >= 0 {
				pinnedCount++
			}
		}
		slices.SortStableFunc(tools, func(x, y inventory.ToolState) int {
			px, py := pinIndex(x.Tool), pinIndex(y.Tool)
			switch {
			case px >= 0 && py < 0:
				return -1
			case py >= 0 && px < 0:
				return 1
			case px >= 0 && py >= 0:
				return cmp.Compare(px, py)
			}
			switch hx, hy := hasIssue(x), hasIssue(y); {
			case hx && !hy:
				return -1
			case hy && !hx:
				return 1
			}
			return a.byTitle(toolName(x.Tool), toolName(y.Tool))
		})

		count := ""
		if !a.firstScan() {
			count = strconv.Itoa(len(tools))
		}
		var end func()
		if !a.firstScan() && len(tools) > 0 {
			end = func() {
				ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
					if pinnedCount > 0 {
						chip(Accent, pal.AccentSoft, pal.AccentInk, locales.OverviewPinnedCount(pinnedCount))
					}
					if len(tools) > shownOverviewTools {
						label := locales.OverviewAllTools(len(tools))
						if a.overviewToolsAll {
							label = locales.ProjectScriptsShowLess()
						}
						pageLinkAction("overview-tools-toggle", label, func() {
							a.overviewToolsAll = !a.overviewToolsAll
							a.Notify()
						})
					}
				})
			}
		}

		card(locales.SectionTools(), count, end, func() {
			if a.firstScan() {
				ui.Box().Style(style.Columns(style.Repeat(2, style.Fr(1))), style.Gap(0), style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0)).Children(func() {
					for i := range 4 {
						skeletonCard("skel-" + strconv.Itoa(i))
					}
				})
				return
			}
			if len(tools) == 0 {
				ui.Row().Style(style.Padding(14), style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0)).Children(func() {
					ui.Text(locales.ToolsNoneYet()).Style(style.FontSize(12.5), style.TextColor(style.Palette.TextMuted))
				})
				return
			}
			shown := tools
			if !a.overviewToolsAll && len(shown) > shownOverviewTools {
				shown = shown[:shownOverviewTools]
			}
			cols := 2
			ui.Box().Style(style.Columns(style.Repeat(cols, style.Fr(1))), style.Gap(0), style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0)).Children(func() {
				for i, ts := range shown {
					a.toolCardCell(ts, found, i, cols)
				}
			})
		})
	})
}

// toolCardCell renders one compact tool cell inside the Overview Tools card.
func (a *App) toolCardCell(ts inventory.ToolState, found []issues.Issue, idx, cols int) {
	rows := listed(ts.Installations)
	active := inventory.TerminalCopy(ts.Installations)
	shown := ts.Installations[rows[0]]
	if active >= 0 {
		shown = ts.Installations[active]
	}
	name, path := a.toolCardTarget(ts.Tool)
	pinned := a.isOverviewToolPinned(ts.Tool)

	topBorder := float32(0)
	if idx >= cols {
		topBorder = 1
	}
	leftBorder := float32(0)
	if idx%cols != 0 {
		leftBorder = 1
	}

	cell := ui.Row().Key("tool:"+ts.Tool).Style(
		style.Height(style.Fill), style.Align(style.Start), style.Gap(8), style.Padding(10, 12),
		style.BorderColor(pal.Line), style.BorderWidth(topBorder, 0, 0, leftBorder),
		colorFade,
	)
	switch {
	case pinned && path != "":
		cell.Style(style.Background(pal.AccentSoft.Alpha(0.32)), style.Hover(style.Background(pal.AccentSoft.Alpha(0.5))))
	case pinned:
		cell.Style(style.Background(pal.AccentSoft.Alpha(0.32)))
	case path != "":
		cell.Style(style.Hover(style.Background(pal.RowHover)))
	}
	cell.Children(func() {
		body := func() {
			ui.Row().Style(style.Gap(11), style.Align(style.Start)).Children(func() {
				toolLogo(ts.Tool, 36)
				ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
					ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
						ui.Text(name).Style(style.FontSize(13), style.FontWeight(500), style.SingleLine(true))
						clipped(versionText(shown.Version)).Style(style.Font(FontMono), style.FontSize(12.5), style.FontWeight(600))
					})
					clipped(sourceName(shown.Source)+" · "+locales.VersionsCount(len(rows))).
						Style(style.FontSize(11), style.TextColor(pal.TextFaint))
					ui.Row().Style(style.Gap(5), style.Wrap(true), style.Padding(4, 0, 0, 0)).Children(func() {
						if active >= 0 {
							chip(style.Palette.Success, pal.SuccessSoft, pal.SuccessText, locales.ChipInPath())
						}
						if n := a.projectsNeeding(ts.Tool); n > 0 {
							chip(Accent, pal.AccentSoft, pal.AccentInk, locales.ChipProjects(n))
						}
						for _, is := range found {
							switch label := toolChip(is, ts.Tool); {
							case label == "":
							case is.Severity == issues.Info:
								chip(pal.TextFaint, pal.Muted, pal.MonoText, label)
							default:
								chip(style.Palette.Warning, pal.WarningSoft, pal.WarningText, label)
							}
						}
					})
				})
			})
		}

		if path == "" {
			ui.Column().Style(style.Grow(1), style.MinWidth(0)).Children(body)
		} else {
			ui.ButtonBase().Key("tool-open:"+ts.Tool).Style(style.Direction(style.Vertical), style.Grow(1), style.MinWidth(0), style.Justify(style.Start), style.Align(style.Stretch)).
				Label(name).OnClick(func() { a.router.Push(path) }).Children(body)
		}

		pinTip := locales.OverviewPinTool()
		pinColor := pal.TextFaint
		pinBg := style.Transparent
		if pinned {
			pinTip = locales.OverviewUnpinTool()
			pinColor = Accent
			pinBg = pal.AccentSoft
		}
		pb := ui.ButtonBase().Key("tool-pin:"+ts.Tool).Group().Style(
			style.Width(24), style.Height(24), style.NoShrink(true),
			style.Radius(6), style.Align(style.Center), style.Justify(style.Center),
			style.Background(pinBg),
			style.Hover(style.Background(pal.Muted)),
			colorFade,
		).Label(pinTip).Tooltip(pinTip).OnClick(func() { a.toggleOverviewToolPin(ts.Tool) })
		pb.Children(func() {
			ic := ui.Icon(Icon("pin")).Style(style.Width(12), style.Height(12), style.TextColor(pinColor))
			if !pinned {
				ic.Style(style.GroupHover(style.TextColor(style.Palette.Text)))
			}
		})
	})
}

// toolCardTarget maps any tool shown in the overview grid to its title
// and destination page path.
func (a *App) toolCardTarget(id string) (name, path string) {
	name = toolTitle(id)
	for _, l := range languages {
		if l.id == id {
			return l.title(), l.path
		}
	}
	switch {
	case jsTool(id):
		return name, "/tools/jspm"
	case id == "git":
		return name, gitPage
	case id == "docker":
		return name, a.entryPath(dockerPage)
	case id == "cpp":
		return name, cppPage
	case id == "kube" || slices.Contains(kubeCommands, id):
		return name, a.entryPath(kubePage)
	case id == "cli":
		return name, cliPage
	case id == "databases":
		return name, "/tools/databases"
	case id == "editors":
		return name, editorsPage
	case id == "mobile":
		return name, mobilePage
	case id == "models":
		return name, modelsPage
	}
	return name, ""
}

// toolChip is the short label of an issue on the card of tool, "" when
// the issue is not the tool's.
func toolChip(is issues.Issue, tool string) string {
	if is.Tool != tool {
		return ""
	}
	switch is.Kind {
	case issues.Duplicate:
		return locales.ChipCopies(len(is.Copies))
	case issues.GUIDiffers:
		if len(is.Copies) < 2 {
			return locales.ChipGuiMissing()
		}
		return locales.ChipGuiDiffers()
	case issues.Unsupported:
		return locales.ChipSupportEnded()
	case issues.ProjectMissing:
		return locales.ProblemMissing(is.Check.Want)
	}
	return ""
}

// projectsNeeding counts the projects that need tool.
func (a *App) projectsNeeding(tool string) int {
	n := 0
	for _, p := range a.Projects {
		if slices.ContainsFunc(p.Requirements, func(r projects.Requirement) bool { return r.Tool == tool }) {
			n++
		}
	}
	return n
}

// toolLogo is a tool's logo, in its colors, on a tile of size. Large header
// tiles sit directly on Canvas and use a crisp white surface; compact row tiles
// sit inside white cards and use a subtle inset surface.
func toolLogo(tool string, size float32) {
	bg, border := pal.Subtle, pal.Line
	if size >= 40 {
		bg, border = style.Palette.Background, pal.Divider
	}
	ui.Box().Style(
		style.Width(size), style.Height(size), style.NoShrink(true),
		style.Radius(size/4), style.Align(style.Center), style.Justify(style.Center),
		style.Background(bg), style.BorderWidth(1), style.BorderColor(border),
	).Children(func() {
		iconOrLogo(toolIcon(tool), size*0.57, style.Palette.TextMuted)
	})
}

// skeletonCard stands for a tool cell not checked yet.
func skeletonCard(key string) {
	bar := func(w, h float32) {
		ui.Box().Style(style.Width(w), style.Height(h), style.Radius(h/2), style.Background(pal.Muted))
	}
	ui.Column().Key(key).Style(skeletonExit, style.Gap(8), style.Padding(12), style.Height(78)).Children(func() {
		ui.Row().Style(style.Gap(11), style.Align(style.Start)).Children(func() {
			ui.Box().Style(style.Width(36), style.Height(36), style.Radius(9), style.Background(pal.Muted))
			ui.Column().Style(style.Gap(5)).Children(func() {
				bar(90, 8)
				bar(60, 6)
			})
		})
		bar(64, 10)
	})
}

// card is an overview card: a section title + count + trailing action above
// a 12px-radius white island containing rows.
func card(title, count string, end, rows func()) {
	ui.Column().Style(style.Gap(6)).Children(func() {
		ui.Row().Style(style.Gap(8), style.Padding(0, 4), style.Align(style.Center)).Children(func() {
			ui.Text(title).Style(style.FontSize(13.5), style.FontWeight(600), style.TextColor(style.Palette.Text), style.SingleLine(true))
			if count != "" {
				ui.Text(count).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint), style.SingleLine(true))
			}
			ui.Box().Style(style.Grow(1))
			if end != nil {
				end()
			}
		})
		ui.Column().Style(style.Radius(12), style.Overflow(style.Clip), style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(pal.Divider)).Children(func() {
			ui.Column().Style(style.Margin(-1, 0, 0, 0)).Children(rows)
		})
	})
}

// overviewProjects renders the capped (top-4) Projects card sorted by:
// 1. Running (Compose containers or active scripts/ports)
// 2. Problems (missing tools, .env keys, read errors)
// 3. Most recently modified
func (a *App) overviewProjects() {
	ui.Dynamic(func() {
		a.readSnap()
		a.readGeneral()
		a.readDocker()
		a.readOps()
		count := ""
		var end func()
		if len(a.Projects) > 0 {
			count = strconv.Itoa(len(a.Projects))
			end = func() {
				ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
					if a.ChooseFolder != nil {
						b := ui.ButtonBase().Key("overview-add").Group().Style(
							style.Width(22), style.Height(22), style.Align(style.Center), style.Justify(style.Center),
							style.Radius(6), style.Background(style.Palette.Background),
							style.BorderWidth(1), style.BorderColor(pal.Divider),
							style.Hover(style.Background(pal.Subtle)),
							colorFade,
						).Label(locales.AddFolder()).Tooltip(locales.AddFolder()).OnClick(a.ChooseFolder)
						b.Children(func() {
							ui.Icon(Icon("plus")).Style(
								style.Width(12), style.Height(12),
								style.TextColor(style.Palette.TextMuted),
								style.GroupHover(style.TextColor(style.Palette.Text)),
							)
						})
					}
					a.pageLink("all-projects", locales.OverviewAllProjects(len(a.Projects)), projectsPage.path)
				})
			}
		}
		card(projectsPage.title(), count, end, func() {
			if len(a.Projects) == 0 {
				ui.Column().Style(style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0)).Children(func() {
					a.noProjects(locales.NoProjectsYet())
				})
				return
			}
			lines := a.nodeLines()
			type projectItem struct {
				project     projects.Project
				statuses    []projects.Status
				problem     string
				running     bool
				runningText string
			}
			items := make([]projectItem, 0, len(a.Projects))
			for _, p := range a.Projects {
				statuses := projects.Resolve(p, a.Snapshot, lines)
				problem := projectProblem(statuses)
				if problem == "" && len(p.Errs) > 0 {
					problem = locales.ChipReadFailed()
				} else if problem == "" && projectHasEnvIssues(p) {
					problem = ".env"
				}
				running, runLabel := a.projectLiveBadge(p)
				items = append(items, projectItem{
					project: p, statuses: statuses, problem: problem, running: running, runningText: runLabel,
				})
			}
			slices.SortStableFunc(items, func(x, y projectItem) int {
				switch {
				case x.running && !y.running:
					return -1
				case y.running && !x.running:
					return 1
				case x.problem != "" && y.problem == "":
					return -1
				case y.problem != "" && x.problem == "":
					return 1
				case x.project.Changed.After(y.project.Changed):
					return -1
				case y.project.Changed.After(x.project.Changed):
					return 1
				}
				return 0
			})
			shown := items[:min(len(items), shownOverviewProjects)]
			for _, it := range shown {
				a.overviewProjectRow(it.project, it.statuses, it.problem, it.running, it.runningText)
			}
			if more := len(items) - len(shown); more > 0 {
				label := locales.OverviewMoreProjects(more)
				row := ui.ButtonBase().Key("projects-more").Style(
					style.Gap(6), style.Padding(9, 14), style.Align(style.Center),
					style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0),
					style.Hover(style.Background(pal.RowHover)),
					colorFade,
				).Label(label).OnClick(func() { a.router.Push(projectsPage.path) })
				row.Children(func() {
					ui.Text(label).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.Grow(1), style.SingleLine(true))
					ui.Icon(Icon("chevron-right")).Style(style.Width(13), style.Height(13), style.TextColor(pal.TextFaint))
				})
			}
		})
	})
}

func (a *App) projectLiveBadge(p projects.Project) (running bool, label string) {
	allCts := a.projectAllComposeContainers(p)
	if len(allCts) > 0 {
		up := 0
		for _, ct := range allCts {
			if ct.Status == "" || ct.Status == "running" {
				up++
			}
		}
		if up > 0 {
			return true, fmt.Sprintf("%d/%d", up, len(allCts))
		}
	}
	if n := a.projectRunningCounts(p); n > 0 {
		var entries []devServerEntry
		for _, r := range a.portRows() {
			if r.Project == p.Dir && r.Port != "" {
				entries = append(entries, devServerEntry{row: r, cls: a.classifyPortRow(r)})
			}
		}
		if len(entries) > 0 {
			primary, cls, _, _, _, _, _ := summarizeDevServerEntries(entries)
			if primary.Port != "" && !a.isSuppressedCompanionBundler(p.Dir, cls) {
				return true, ":" + primary.Port
			}
		}
		return true, locales.ProjectRunningBadge()
	}
	if ws, ok := a.ProjectWorkspace(p.Dir); ok && !ws.Empty() && a.workspaceActive(p) {
		done, total := a.workspaceProgress(p, ws)
		return true, locales.WorkspaceBadgeActive(done, total)
	}
	return false, ""
}

// overviewProjectRow is one compact row in the overview's Projects card.
func (a *App) overviewProjectRow(p projects.Project, statuses []projects.Status, problem string, running bool, runningText string) {
	e := ui.ButtonBase().Key("overview-project:"+p.Dir).Style(
		style.Gap(10), style.Padding(9, 14), style.Align(style.Center),
		style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0),
		style.Hover(style.Background(pal.RowHover)),
		colorFade,
	).Label(filepath.Base(p.Dir)).Tooltip(tilde(p.Dir, a.Home)).OnClick(func() {
		a.router.Push(projectPath(p.Dir))
	})
	e.Children(func() {
		folderTile(26)
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(1)).Children(func() {
			ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
				ui.Text(filepath.Base(p.Dir)).Style(style.FontSize(13), style.FontWeight(500), style.SingleLine(true))
				if p.Git != nil && p.Git.Branch != "" {
					branchText := p.Git.Branch
					if p.Git.Behind > 0 {
						branchText += " ↓" + strconv.Itoa(p.Git.Behind)
					}
					if p.Git.Dirty {
						branchText += " · " + locales.ProjectGitDirty(p.Git.Modified)
					}
					clipped(branchText).Style(style.Font(FontMono), style.FontSize(10.5), style.TextColor(pal.TextFaint))
				}
			})
			switch {
			case problem != "":
				clipped(problem).Style(style.FontSize(11.5), style.TextColor(pal.WarningText))
			case len(statuses) == 0:
				ui.Text(locales.ChipNoVersions()).Style(style.FontSize(11.5), style.TextColor(pal.TextFaint), style.SingleLine(true))
			case !anyChecked(statuses):
				ui.Text(locales.ChipNotChecked()).Style(style.FontSize(11.5), style.TextColor(pal.TextFaint), style.SingleLine(true))
			default:
				clipped(projectToolsSummary(statuses)).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint))
			}
		})
		switch {
		case running:
			chip(style.Palette.Success, pal.SuccessSoft, pal.SuccessText, runningText)
		case problem != "":
			ui.Icon(Icon("triangle-alert")).Style(style.Width(15), style.Height(15), style.NoShrink(true), style.TextColor(style.Palette.Warning))
		case anyChecked(statuses):
			chip(pal.TextFaint, pal.Muted, style.Palette.TextMuted, locales.OverviewProjectReady())
		}
	})
}

// OverviewResourcesSignature returns a comparable key of the exact metrics
// displayed by overviewResourcesCard so background Overview polls can skip
// window redraws when none of the visible values changed.
func OverviewResourcesSignature(snap *sysmon.Snapshot) string {
	if snap == nil {
		return ""
	}
	cpuPct := max(0.0, min(100.0, snap.CPU.Total))
	cpuTier := 0
	if cpuPct >= 90 {
		cpuTier = 2
	} else if cpuPct >= 75 {
		cpuTier = 1
	}
	memPct := max(0.0, min(100.0, snap.Memory.UsedPercent))
	diskPart := ""
	if snap.Disk.Total > 0 {
		diskPct := max(0.0, min(100.0, snap.Disk.UsedPercent))
		diskPart = fmt.Sprintf("|%s|%s|%d|%d",
			formatResourcesDisk(snap.Disk.Free),
			formatResourcesDisk(snap.Disk.Total),
			int(math.Round(diskPct)),
			resourcesDiskPressure(diskPct),
		)
	}
	return fmt.Sprintf("%.0f|%d|%s|%s|%d|%d%s",
		math.Round(cpuPct),
		cpuTier,
		formatResourcesMem(snap.Memory.Used),
		formatResourcesMem(snap.Memory.Total),
		int(math.Round(memPct)),
		snap.Memory.Pressure,
		diskPart,
	)
}

func overviewPressureColor(p sysmon.MemoryPressure) style.Color {
	switch p {
	case sysmon.PressureWarning:
		return style.Palette.Warning
	case sysmon.PressureCritical:
		return style.Palette.Danger
	default:
		return style.Palette.Success
	}
}

// overviewResourcesCard shows live CPU, RAM, and Disk usage bars in the Overview
// side column with a direct link to /system/resources.
func (a *App) overviewResourcesCard() {
	ui.Effect(func() {
		a.readResources()
		if a.Resources == nil && !a.ResourcesRefreshing && a.RefreshResources != nil {
			a.RefreshResources(false)
		}
	})
	ui.Dynamic(func() {
		a.readResources()
		a.readGeneral()
		snap := a.Resources
		if snap == nil {
			return
		}
		end := func() {
			pageLinkAction("overview-resources-open", locales.ResourcesTitle(), func() {
				a.router.Push(resourcesPage)
			})
		}
		card(locales.OverviewSystemResources(), "", end, func() {
			ui.Column().Style(style.Gap(10), style.Padding(12, 14), style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0)).Children(func() {
				// CPU
				cpuPct := max(0.0, min(100.0, snap.CPU.Total))
				cpuColor := Accent
				if cpuPct >= 90 {
					cpuColor = style.Palette.Danger
				} else if cpuPct >= 75 {
					cpuColor = style.Palette.Warning
				}
				overviewMetricBar("CPU", fmt.Sprintf("%.0f%%", math.Round(cpuPct)), cpuPct/100, cpuColor)

				// RAM
				memPct := max(0.0, min(100.0, snap.Memory.UsedPercent))
				memVal := fmt.Sprintf("%s / %s", formatResourcesMem(snap.Memory.Used), formatResourcesMem(snap.Memory.Total))
				memColor := overviewPressureColor(snap.Memory.Pressure)
				overviewMetricBar(locales.ResourcesKpiMemory(), memVal, memPct/100, memColor)

				// Disk
				if snap.Disk.Total > 0 {
					diskPct := max(0.0, min(100.0, snap.Disk.UsedPercent))
					diskVal := formatResourcesDisk(snap.Disk.Free) + " " + locales.ResourcesFreeOf(formatResourcesDisk(snap.Disk.Total))
					diskColor := overviewPressureColor(resourcesDiskPressure(diskPct))
					overviewMetricBar(locales.ResourcesKpiDisk(), diskVal, diskPct/100, diskColor)
				}
			})
		})
	})
}

func overviewMetricBar(label, value string, ratio float64, color style.Color) {
	ui.Column().Style(style.Gap(4)).Children(func() {
		ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
			ui.Text(label).Style(style.FontSize(11.5), style.TextColor(style.Palette.TextMuted), style.Grow(1), style.SingleLine(true))
			ui.Text(value).Style(style.Font(FontMono), style.FontSize(11.5), style.FontWeight(500), style.NoShrink(true), style.SingleLine(true)).ContentTransition(numericTransition)
		})
		ui.Box().Style(style.Width(style.Fill), style.Height(5), style.Radius(3), style.Background(pal.Muted), style.Overflow(style.Clip)).Children(func() {
			pct := float32(max(0.0, min(100.0, ratio*100)))
			if pct > 0 {
				ui.Box().Style(style.Width(style.Percent(pct)), style.Height(5), style.Radius(3), style.Background(color), barMotion)
			}
		})
	})
}

// overviewAIColumn shows AI Quotas & daily spend (capped at 3 vertical agents)
// when quota providers are connected, and keeps the AI Agents card when installed.
func (a *App) overviewAIColumn() {
	ui.Dynamic(func() {
		a.readAI()
		a.readSnap()
		a.readGeneral()
		var connected []aiquota.ProviderQuota
		if a.Quotas != nil {
			connected = a.Quotas.Ordered(a.QuotaOrder)
		}
		if len(connected) > 0 {
			a.overviewQuotasCard(connected)
		}
		a.overviewAgents()
	})
}

func (a *App) overviewQuotasCard(connected []aiquota.ProviderQuota) {
	now := windowNow()

	todaySpend := ""
	todayTokens := ""
	if a.Snapshot != nil && len(a.Snapshot.Sessions) > 0 {
		sum := a.usageSummary(now, 30)
		if sum.today.tokens > 0 {
			todaySpend = locales.OverviewQuotasToday(usageCost(sum.today))
			todayTokens = usageTokens(sum.today.tokens)
		}
	}

	end := func() {
		a.pageLink("overview-quotas-open", locales.OverviewDetails(), quotasPage)
	}
	card(locales.OverviewAiQuotasTitle(), "", end, func() {
		shown := connected[:min(len(connected), shownOverviewQuotas)]
		for _, pq := range shown {
			a.overviewQuotaRow(pq, now)
		}
		if more := len(connected) - len(shown); more > 0 {
			label := locales.OverviewMoreQuotas(more)
			row := ui.ButtonBase().Key("quotas-more").Style(
				style.Direction(style.Horizontal), style.Width(style.Fill),
				style.Gap(6), style.Padding(9, 14), style.Align(style.Center),
				style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0),
				style.Hover(style.Background(pal.RowHover)),
				colorFade,
			).Label(label).OnClick(func() { a.router.Push(quotasPage) })
			row.Children(func() {
				ui.Text(label).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
				ui.Icon(Icon("chevron-right")).Style(style.Width(13), style.Height(13), style.TextColor(pal.TextFaint), style.NoShrink(true))
			})
		}
		if todaySpend != "" {
			spendRow := ui.ButtonBase().Key("overview-quotas-spend").Style(
				style.Direction(style.Horizontal), style.Width(style.Fill),
				style.Gap(8), style.Padding(9, 14), style.Align(style.Center),
				style.Background(style.Palette.Background),
				style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0),
				style.Hover(style.Background(pal.RowHover)),
				colorFade,
			).Label(todaySpend).OnClick(func() { a.router.Push(usagePage) })
			spendRow.Children(func() {
				ui.Text(todaySpend).Style(style.Font(FontMono), style.FontSize(11.5), style.FontWeight(500), style.TextColor(style.Palette.Text), style.SingleLine(true), style.NoShrink(true))
				ui.Box().Style(style.Grow(1), style.MinWidth(0), style.Height(1))
				if todayTokens != "" {
					clipped(todayTokens).Style(style.FontSize(11), style.TextColor(pal.TextFaint))
				}
				ui.Icon(Icon("chevron-right")).Style(style.Width(12), style.Height(12), style.TextColor(pal.TextFaint), style.NoShrink(true))
			})
		}
	})
}

func overviewQuotaColors(w aiquota.QuotaWindow, now time.Time) (bar, text style.Color) {
	pace := w.PaceStatus(now)
	switch {
	case w.IsRunningLow(now) || w.IsExhausted(now):
		return style.Palette.Danger, pal.DangerText
	case w.IsWarning(now) || pace == aiquota.PaceFast:
		return style.Palette.Warning, pal.WarningText
	default:
		return style.Palette.Success, style.Palette.Text
	}
}

func (a *App) overviewQuotaRow(pq aiquota.ProviderQuota, now time.Time) {
	windows := aiquota.NormalizeWindows(pq.Windows)
	if len(windows) == 0 {
		return
	}
	w := windows[0]
	left := w.EffectiveLeft(now)
	barColor, pctColor := overviewQuotaColors(w, now)
	expectedLeft, hasTick := w.TimeLeft(now)

	valText := fmt.Sprintf("%.0f%%", math.Round(left))
	if w.DollarsUsed != nil && w.DollarsLimit != nil && *w.DollarsLimit > 0 {
		valText = fmt.Sprintf("$%.2f / $%.0f", *w.DollarsUsed, *w.DollarsLimit)
	}

	subParts := []string{quotaWindowLabel(w)}
	switch {
	case w.HasReset(now):
		subParts = append(subParts, locales.QuotasResetDone())
	case !w.ResetsAt.IsZero():
		subParts = append(subParts, locales.QuotasResetIn(formatQuotaResetShort(w.ResetsAt.Sub(now))))
	}
	if paceText, _ := quotaPaceBadge(nil, pal, w.PaceStatus(now)); paceText != "" {
		subParts = append(subParts, paceText)
	}

	row := ui.ButtonBase().Key("overview-quota-"+string(pq.Provider)).Style(
		style.Direction(style.Vertical), style.Align(style.Stretch), style.Width(style.Fill),
		style.Gap(5), style.Padding(10, 14),
		style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0),
		style.Hover(style.Background(pal.RowHover)),
		colorFade,
	).Label(pq.Name).OnClick(func() { a.router.Push(quotasPage) })
	row.Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center)).Children(func() {
			quotaProviderTile(pq.Provider, 20)
			ui.Text(pq.Name).Style(style.FontSize(12.5), style.FontWeight(500), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
			ui.Text(valText).Style(style.Font(FontMono), style.FontSize(12), style.FontWeight(600), style.TextColor(pctColor), style.NoShrink(true), style.SingleLine(true)).ContentTransition(numericTransition)
		})
		quotaProgressBar(left, expectedLeft, hasTick, barColor, 5)
		clipped(strings.Join(subParts, " · ")).Style(style.FontSize(11), style.TextColor(pal.TextFaint))
	})
}

// projectToolsSummary formats a project's required tools as a compact
// middot-separated line (e.g. "node 22 · pnpm") for the side-column card.
func projectToolsSummary(statuses []projects.Status) string {
	parts := make([]string, 0, len(statuses))
	for _, st := range statuses {
		text := st.Tool
		if w := statusWant(st); w != "" {
			text += " " + w
		}
		if !slices.Contains(parts, text) {
			parts = append(parts, text)
		}
	}
	return strings.Join(parts, " · ")
}

// noProjects asks to add the first project; text says what it gives.
func (a *App) noProjects(text string) {
	ui.Column().Style(style.Gap(6), style.Padding(16, 18, 20, 18), style.Align(style.Center)).Children(func() {
		ui.Box().Style(style.Width(36), style.Height(36), style.Radius(9), style.Align(style.Center), style.Justify(style.Center), style.Background(pal.Subtle), style.BorderWidth(1), style.BorderColor(pal.Line), style.Margin(0, 0, 4, 0)).Children(func() {
			ui.Icon(Icon("folder-open")).Style(style.Width(17), style.Height(17), style.TextColor(style.Palette.TextMuted))
		})
		ui.Text(locales.NoProjectsHeading()).Style(style.FontSize(13.5), style.FontWeight(500), style.SingleLine(true))
		ui.Text(text).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.TextAlign(style.Center), style.MaxWidth(300))
		ui.Row().Style(style.Gap(8), style.Wrap(true), style.Justify(style.Center), style.Margin(8, 0, 0, 0)).Children(func() {
			if a.ChooseFolder != nil {
				ui.Button(locales.AddFolder()).Key("overview-add-folder").Style(style.Height(controlHeight)).OnClick(a.ChooseFolder)
			}
			if a.FindProjects != nil {
				ui.Button(locales.FindProjects()).Key("overview-find-projects").Style(style.Height(controlHeight)).OnClick(a.FindProjects)
			}
		})
	})
}

// pageLink is a card header's link to the page at path: its label and a
// chevron.
func (a *App) pageLink(key, label, path string) {
	pageLinkAction(key, label, func() { a.router.Push(path) })
}

// pageLinkAction is a subtle card-header text link with a trailing chevron.
func pageLinkAction(key, label string, onClick func()) {
	ui.ButtonBase().Key(key).Style(
		style.Gap(4), style.Align(style.Center),
		style.TextColor(style.Palette.TextMuted),
		style.Hover(style.TextColor(style.Palette.Text)),
		colorFade,
	).Label(label).OnClick(onClick).Children(func() {
		ui.Text(label).Style(style.FontSize(12.5), style.SingleLine(true))
		ui.Icon(Icon("chevron-right")).Style(style.Width(13), style.Height(13))
	})
}

// shortIssueExplain keeps multi-sentence issue explanations to their first
// complete sentence in compact cards so line clamping does not produce "....".
func shortIssueExplain(s string) string {
	s = strings.TrimSpace(s)
	if len([]rune(s)) <= 80 {
		return s
	}
	if first, rest, ok := strings.Cut(s, ". "); ok && rest != "" && len([]rune(first)) >= 20 {
		return first + "."
	}
	return s
}

// attentionItem is a line of the issues card: an issue, or several of one
// kind that only add up, as skills copied to several folders.
type attentionItem struct {
	title, explain, page, key string
	kind                      issues.Kind
	severity                  issues.Severity
	area                      int                         // the Issues page's tab it shows under: areaTools, …
	fix                       func()                      // proposes the plan that fixes it; nil for none
	fixLabel                  string                      // optional action button label; empty uses IssueFix
	fixPlan                   func(func(ops.Plan, error)) // builds the fix plan for bulk fix; nil for none
	hiddenKey                 string                      // matching entry in App.Hidden when hidden
}

// issueKey uniquely identifies is among the scan's issues for hiding
// and UI widget keys across all issue kinds.
func issueKey(is issues.Issue) string {
	key := string(is.Kind) + ":" + is.Tool + ":" + is.Project
	if is.Check.File != "" || is.Check.Want != "" {
		key += ":" + is.Check.File + ":" + is.Check.Want
	}
	if len(is.Skills) > 0 {
		key += ":" + is.Skills[0].Name
	}
	if len(is.MCP) > 0 {
		key += ":" + is.MCP[0].Agent + ":" + is.MCP[0].Name
		if is.Kind != issues.PlainSecret && is.MCP[0].Command != "" {
			key += ":" + is.MCP[0].Command
		}
	}
	if is.Agent != nil {
		key += ":" + is.Agent.ID
	}
	if is.Rule != nil {
		key += ":" + is.Rule.Agent + ":" + is.Rule.File + ":" + is.Rule.Rule
	}
	if is.Startup != nil {
		key += ":" + is.Startup.Shell
	}
	if len(is.Dirs) > 0 {
		if is.Kind == issues.SpotlightIndexed {
			key += ":" + is.Dirs[0]
		} else {
			key += ":" + strings.Join(is.Dirs, ",")
		}
	}
	return key
}

// grouped are the kinds whose issues the card shows as one when there are
// several: each is the same advice about another skill or server.
var grouped = []issues.Kind{issues.SkillCopies, issues.SkillDiffers, issues.MCPMissing}

// hiddenMatchKey returns the entry in a.Hidden that hides an issue of kind and
// key, matching both exact issue keys and grouped kind keys (e.g. "mcp-missing").
func (a *App) hiddenMatchKey(kind issues.Kind, key string) string {
	if slices.Contains(a.Hidden, key) {
		return key
	}
	if slices.Contains(grouped, kind) && slices.Contains(a.Hidden, string(kind)) {
		return string(kind)
	}
	return ""
}

// visibleRawIssues returns the raw issues not hidden by a.Hidden (including
// group-level hidden keys like "mcp-missing" and "skill-copies").
func (a *App) visibleRawIssues(found []issues.Issue) []issues.Issue {
	if len(a.Hidden) == 0 || len(found) == 0 {
		return found
	}
	out := make([]issues.Issue, 0, len(found))
	for _, is := range found {
		if a.hiddenMatchKey(is.Kind, issueKey(is)) == "" {
			out = append(out, is)
		}
	}
	return out
}

// visibleIssues splits the attention items into visible and hidden ones,
// matching keys the user chose to hide (both individual and group keys).
func (a *App) visibleIssues(found []issues.Issue) (visible, hidden []attentionItem) {
	for _, it := range a.attentionItems(found) {
		if match := a.hiddenMatchKey(it.kind, it.key); match != "" {
			it.hiddenKey = match
			hidden = append(hidden, it)
		} else {
			visible = append(visible, it)
		}
	}
	return visible, hidden
}

// isActionableIssue reports whether an item counts as needing attention
// across Overview, Sidebar, and Problems: warnings, plus info items Hearth
// can fix directly (excluding optional preference trade-offs like Spotlight).
func isActionableIssue(it attentionItem) bool {
	return it.severity != issues.Info || (it.fix != nil && it.kind != issues.SpotlightIndexed)
}

// needAttention are the items that need attention: warnings, and what is
// only worth knowing when Hearth can fix it. The rest waits on the Issues
// page, so that a computer nothing is wrong with, as macOS with its Java
// stub, counts none.
func needAttention(items []attentionItem) []attentionItem {
	return slices.DeleteFunc(slices.Clone(items), func(it attentionItem) bool { return !isActionableIssue(it) })
}

// attentionItems are the card's lines for found, in its order, a group
// where its first issue was.
func (a *App) attentionItems(found []issues.Issue) []attentionItem {
	byKind := map[issues.Kind][]issues.Issue{}
	for _, is := range found {
		if slices.Contains(grouped, is.Kind) {
			byKind[is.Kind] = append(byKind[is.Kind], is)
		}
	}
	var out []attentionItem
	done := map[issues.Kind]bool{}
	for _, is := range found {
		group := byKind[is.Kind]
		if len(group) < 2 {
			title, explain := issueText(is, a.Home)
			fix := a.issueFix(is, found)
			var fixPlan func(func(ops.Plan, error))
			if fix != nil && is.Kind != issues.SpotlightIndexed {
				issue := is
				fixPlan = func(done func(ops.Plan, error)) {
					if fn := a.issueFixPlan(issue, found, done); fn != nil {
						fn()
					}
				}
			}
			fixLabel := ""
			if is.Kind == issues.SpotlightIndexed {
				fixLabel = locales.IssueSpotlightAction()
			}
			out = append(out, attentionItem{
				title: title, explain: explain, page: issuePage(is), key: issueKey(is),
				kind: is.Kind, severity: is.Severity, area: issueArea(is), fix: fix, fixLabel: fixLabel, fixPlan: fixPlan,
			})
			continue
		}
		if done[is.Kind] {
			continue
		}
		done[is.Kind] = true
		var names []string
		severity := issues.Info
		for _, g := range group {
			severity = max(severity, g.Severity)
			for _, sk := range g.Skills[:min(len(g.Skills), 1)] {
				names = append(names, sk.Name)
			}
			if len(g.MCP) > 0 {
				names = append(names, filepath.Base(g.MCP[0].Command))
			}
		}
		var title string
		switch is.Kind {
		case issues.SkillCopies:
			title = locales.GroupSkillCopies(len(group))
		case issues.SkillDiffers:
			title = locales.GroupSkillDiffers(len(group))
		case issues.MCPMissing:
			title = locales.GroupMCPMissing(len(group))
		}
		fix := a.issueFix(is, found)
		var fixPlan func(func(ops.Plan, error))
		if fix != nil {
			issue := is
			fixPlan = func(done func(ops.Plan, error)) {
				if fn := a.issueFixPlan(issue, found, done); fn != nil {
					fn()
				}
			}
		}
		out = append(out, attentionItem{
			title: title, explain: strings.Join(names, ", "), page: issuePage(is), key: string(is.Kind),
			kind: is.Kind, severity: severity, area: issueArea(is), fix: fix, fixPlan: fixPlan,
		})
	}
	return out
}
