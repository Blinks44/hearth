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

	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/aiquota"
	"github.com/Blinks44/hearth/internal/detect"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/issues"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/projects"
	"github.com/Blinks44/hearth/internal/report"
	"github.com/Blinks44/hearth/locales"
)

// Hard caps keep Overview scannable even with 30+ projects, 15+ tools, or 5+ AI agents.
const (
	shownIssues           = 3
	shownOverviewProjects = 4
	shownOverviewTools    = 8
	shownOverviewQuotas   = 3
)

// overviewPage is how the environment stands: a compact status strip, a
// merged live bar, projects & pinned tools on the left, and attention,
// system resources, and AI quotas on the right.
func (a *App) overviewPage(c *ui.Context, p page) {
	found := a.issues(c)
	visibleRaw := a.visibleRawIssues(found)
	visible, _ := a.visibleIssues(found)
	items := needAttention(visible)
	showStart := !a.StartHidden && (a.firstScan() || a.bareComputer() || len(a.Projects) == 0)

	ui.Column(c).Fill().Children(func() {
		a.headerWith(c, p.title(), p.subtitle(), headerExtras{after: func() {
			ui.Button(c.Key("copy-report"), "").Label(locales.CopyReport()).Tooltip(locales.CopyReportHint()).OnClick(func() {
				c.WriteClipboard(a.report(visibleRaw))
				c.Toast(locales.ReportCopied())
			}).Children(func() {
				ui.Icon(c, Icon("copy")).Size(13, 13).TextColor(c.Theme().TextMuted)
				ui.Text(c, locales.CopyReport()).SingleLine()
			})
		}})
		ui.Scroll(c).Grow(1).Children(func() {
			ui.Column(c).Gap(14).Padding(18, 28, 24, 28).Children(func() {
				a.hero(c, items)
				if showStart {
					a.startActions(c)
				}
				if narrow(c) {
					if !a.firstScan() && !a.bareComputer() {
						a.liveSummary(c, visibleRaw)
					}
					a.attention(c, items)
					a.overviewProjects(c)
					a.toolCards(c, visibleRaw)
					a.overviewResourcesCard(c)
					a.overviewAIColumn(c)
					return
				}
				ui.Row(c).Gap(16).AlignItems(ui.Start).Children(func() {
					ui.Column(c).Grow(1).MinWidth(0).Gap(14).Children(func() {
						if !a.firstScan() && !a.bareComputer() {
							a.liveSummary(c, visibleRaw)
						}
						a.overviewProjects(c)
						a.toolCards(c, visibleRaw)
					})
					ui.Column(c).Width(352).Shrink(0).Gap(14).Children(func() {
						a.attention(c, items)
						a.overviewResourcesCard(c)
						a.overviewAIColumn(c)
					})
				})
			})
		})
	})
}

// startActions introduces the existing pages until the user dismisses it
// or completes basic setup (dev tools installed + at least one project added).
func (a *App) startActions(c *ui.Context) {
	pal := Colors(c.Theme())
	ui.Column(c.Key("start-actions")).Gap(10).Children(func() {
		ui.Row(c).AlignItems(ui.Center).Children(func() {
			ui.Text(c, locales.StartTitle()).FontSize(14).FontWeight(600).Grow(1)
			ui.ButtonBase(c.Key("start-dismiss")).Label(locales.StartDismiss()).OnClick(func() {
				a.StartHidden = true
				a.savePreferences()
			}).Children(func() {
				ui.Text(c, locales.StartDismiss()).FontSize(12).TextColor(pal.TextFaint)
			})
		})
		columns := 4
		if narrow(c) {
			columns = 2
		}
		ui.Grid(c).Columns(columns).Gap(10).Children(func() {
			install := func() {
				a.startCard(c, "start-install", locales.StartInstall(), locales.StartInstallHint(), true, func() {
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
			a.startCard(c, "start-project", title, hint, len(a.Projects) > 0 || a.ChooseFolder != nil, func() {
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
			a.startCard(c, "start-issues", locales.StartIssues(), hint, !a.firstScan(), func() { a.router.Push(problemsPage) })
			if !a.bareComputer() {
				install()
			}
			a.startCard(c, "start-ai", locales.StartAI(), locales.StartAIHint(), true, func() { a.router.Push("/ai/agents") })
		})
	})
}

func (a *App) startCard(c *ui.Context, key, title, hint string, enabled bool, open func()) {
	t := c.Theme()
	pal := Colors(t)
	e := ui.ButtonBase(c.Key(key)).Column().Justify(ui.Start).AlignItems(ui.Stretch).TextAlign(ui.Start).
		Gap(6).Padding(12, 14).MinHeight(86).MinWidth(0).
		Label(title).Disabled(!enabled).OnClick(open).Radius(12).Background(t.Background).
		BorderWidth(1).BorderColor(pal.Divider).Transition(colorFade)
	chevron := pal.TextFaint
	if e.Hovered() && enabled {
		e.Background(pal.Subtle)
		chevron = Accent
	}
	e.Children(func() {
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Text(c, title).FontSize(13).FontWeight(600).Grow(1).MinWidth(0).SingleLine()
			ui.Icon(c, Icon("chevron-right")).Size(14, 14).Shrink(0).TextColor(chevron)
		})
		ui.Text(c, hint).FontSize(11.5).TextColor(t.TextMuted)
	})
}

// liveTile is one compact status cell in the Overview's unified "Right now" bar.
type liveTile struct {
	key, title, value, caption string
	dot, captionColor          ui.Color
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
func (a *App) liveSummary(c *ui.Context, found []issues.Issue) {
	tiles := a.liveSummaryTiles(c, found)
	if len(tiles) == 0 {
		return
	}
	t := c.Theme()
	pal := Colors(t)
	rows := liveSummaryRows(tiles, narrow(c))
	ui.Column(c.Key("live-summary")).Radius(12).Clip().Background(t.Background).
		BorderWidth(1).BorderColor(pal.Divider).Children(func() {
		for rIdx, row := range rows {
			rowBox := ui.Row(c.Key("live-row:" + strconv.Itoa(rIdx))).AlignItems(ui.Stretch)
			if rIdx > 0 {
				rowBox.BorderWidth(1, 0, 0, 0).BorderColor(pal.Line)
			}
			rowBox.Children(func() {
				for i, tile := range row {
					if i > 0 {
						ui.Box(c).Width(1).Background(pal.Line).Shrink(0)
					}
					liveSummaryCell(c, tile)
				}
			})
		}
	})
}

func (a *App) liveSummaryTiles(c *ui.Context, found []issues.Issue) []liveTile {
	t := c.Theme()
	pal := Colors(t)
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
			tile.dot = t.Success
			tile.value = locales.LiveDockerRunning(running)
			tile.caption = label
			if total > 0 {
				tile.caption = label + " · " + locales.LiveDockerTotal(total)
			}
		case sel != nil && sel.Local && sel.Denied:
			tile.dot = t.Warning
			tile.value = locales.DockerDeniedTitle()
			tile.caption = label
		case sel != nil && sel.Local && sel.Status == "unavailable":
			tile.dot = t.Warning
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
					tile.dot = t.Success
				} else {
					tile.dot = t.Warning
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
			dot = t.Warning
		} else if runningDB > 0 {
			dot = t.Success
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
			dot = t.Warning
		} else if runningDB > 0 {
			dot = t.Success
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
			dot = t.Warning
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
			caption: locales.LiveMcpAgents(len(agents)), dot: t.Success, captionColor: pal.TextFaint,
			open: func() { a.router.Push(mcpPage) },
		}
		if mcpIssues > 0 {
			tile.dot = t.Warning
			tile.caption += " · " + locales.ChipIssues(mcpIssues)
			tile.captionColor = pal.WarningText
		}
		out = append(out, tile)
	}
	return out
}

func liveSummaryCell(c *ui.Context, tile liveTile) {
	t := c.Theme()
	pal := Colors(t)
	e := ui.ButtonBase(c.Key(tile.key)).Column().Grow(1).Basis(0).MinWidth(0).
		Justify(ui.Start).AlignItems(ui.Stretch).TextAlign(ui.Start).
		Gap(3).Padding(10, 12).MinHeight(64).
		Label(tile.title).OnClick(tile.open).Transition(colorFade)
	chevron := pal.TextFaint
	if e.Hovered() {
		e.Background(pal.Subtle)
		chevron = Accent
	}
	e.Children(func() {
		ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
			ui.Box(c).Size(6, 6).Radius(3).Shrink(0).Background(tile.dot)
			ui.Text(c, tile.title).FontSize(11).FontWeight(500).TextColor(t.TextMuted).Grow(1).MinWidth(0).SingleLine()
			ui.Icon(c, Icon("chevron-right")).Size(11, 11).Shrink(0).TextColor(chevron)
		})
		clipped(c, tile.value).FontSize(13.5).FontWeight(600)
		clipped(c, tile.caption).FontSize(10.5).TextColor(tile.captionColor)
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
func (a *App) issues(c *ui.Context) []issues.Issue {
	found := issues.FindWithLists(a.Snapshot, a.Projects, a.issueLists(), c.Now())
	slices.SortStableFunc(found, func(x, y issues.Issue) int { return cmp.Compare(y.Severity, x.Severity) })
	return found
}

// firstScan reports that no scan has finished yet.
func (a *App) firstScan() bool { return a.Snapshot == nil }

// hero renders a compact 1-row top status strip without nested white boxes:
// status chip + title + summary on the left, 3 clickable counters separated
// by thin vertical dividers on the right.
func (a *App) hero(c *ui.Context, found []attentionItem) {
	t := c.Theme()
	pal := Colors(t)
	tools := a.foundTools()
	var box ui.Element
	if narrow(c) {
		box = ui.Column(c).Gap(12).Padding(14, 16).AlignItems(ui.Stretch)
	} else {
		box = ui.Row(c).Gap(18).Padding(14, 18).AlignItems(ui.Center)
	}
	box.Radius(12).
		LinearGradient(ui.LinearGradient{Angle: 135, Stops: []ui.GradientStop{
			{Color: pal.HeroFrom, At: 0}, {Color: pal.HeroMid, At: 0.55}, {Color: pal.HeroTo, At: 1},
		}}).BorderWidth(1).BorderColor(pal.HeroBorder).Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(5).Children(func() {
			foundText := locales.HeroFound(len(tools))
			if n := len(a.foundAgents()); n > 0 {
				foundText = locales.HeroFoundAll(len(tools), n)
			}
			title, text := locales.HeroAllGood(), foundText+" "+locales.HeroNoIssues()
			bare := a.bareComputer()
			ui.Row(c).Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
				switch n := len(found); {
				case bare:
					heroChip(c, pal.Info, pal.Info.Alpha(0.12), pal.Info, locales.ChipBare())
				case a.firstScan():
					heroChip(c, pal.Info, pal.Info.Alpha(0.12), pal.Info, locales.ChipChecking())
					title, text = locales.HeroFirstScan(), locales.HeroFirstScanText()
				case n == 0:
					heroChip(c, t.Success, pal.SuccessSoft, pal.SuccessText, locales.ChipReadyToWork())
				default:
					heroChip(c, t.Warning, pal.WarningSoft, pal.WarningText, locales.ChipIssues(n))
					title = locales.HeroAlmost()
					if n >= 3 {
						title = locales.HeroAttention()
					}
					text = foundText + " " + locales.HeroSomeIssues(n)
				}
				if bare {
					title, text = locales.HeroBare(), locales.HeroBareText()
				}
				ui.Text(c, title).FontSize(17).FontWeight(600).SingleLine()
			})
			ui.Text(c, text).FontSize(12.5).TextColor(t.TextMuted)
			if bare {
				ui.PrimaryButton(c.Key("hero-setup"), locales.HeroBareAction()).AlignSelf(ui.Start).Margin(4, 0, 0, 0).OnClick(func() {
					a.setup.wizard = true
					a.router.Push(setupPage)
				})
			}
			if n := a.changesSince(); n > 0 {
				link := ui.ButtonBase(c.Key("changes-link")).Row().AlignSelf(ui.Start).Gap(4).AlignItems(ui.Center).
					Label(locales.ChangesLink(n)).OnClick(func() { a.router.Push(changesPage.path) })
				color := Accent
				if link.Hovered() {
					color = pal.AccentInk
				}
				link.Children(func() {
					ui.Text(c, locales.ChangesLink(n)).FontSize(12).FontWeight(500).TextColor(color).SingleLine()
					ui.Icon(c, Icon("chevron-right")).Size(12, 12).TextColor(color)
				})
			}
		})
		ui.Row(c).Gap(0).Shrink(0).AlignItems(ui.Stretch).Children(func() {
			if !narrow(c) {
				ui.Box(c).Width(1).Background(pal.HeroBorder).Margin(2, 6, 2, 0).Shrink(0)
			}
			problems, dot := "—", pal.TextFaint
			if !a.firstScan() {
				problems = strconv.Itoa(len(found))
				if len(found) > 0 {
					dot = t.Warning
				} else {
					dot = t.Success
				}
			}
			stat(c, "stat-issues", dot, problems, locales.HeroProblems(), locales.HeroProblemsCaption(), func() { a.router.Push(problemsPage) })
			ui.Box(c).Width(1).Background(pal.HeroBorder).Margin(6, 2).Shrink(0)

			updatesVal := a.updateCount(c)
			updatesDot := pal.TextFaint
			if updatesVal == "0" {
				updatesDot = t.Success
			} else if updatesVal != "—" {
				updatesDot = pal.Info
			}
			stat(c, "stat-updates", updatesDot, updatesVal, locales.HeroUpdates(), locales.HeroUpdatesCaption(), func() { a.router.Push(updatesPage) })
			ui.Box(c).Width(1).Background(pal.HeroBorder).Margin(6, 2).Shrink(0)

			free, caption, freeDot := "—", locales.CleanupCounting(), pal.TextFaint
			if a.Sizes != nil {
				cands := a.candidates(c)
				free, caption = cleanupAmount(cands), locales.StatFreeCaption()
				if freeable(cands) == 0 {
					freeDot = t.Success
				} else {
					freeDot = Accent
				}
			}
			stat(c, "stat-free", freeDot, free, locales.StatFree(), caption, func() { a.router.Push(cleanupPage) })
		})
	})
}

// heroChip is the hero's status: a dot and a text on a soft background.
func heroChip(c *ui.Context, dot, bg, text ui.Color, label string) {
	ui.Row(c).AlignSelf(ui.Start).Gap(5).Padding(2, 8, 2, 7).Radius(10).AlignItems(ui.Center).Background(bg).Children(func() {
		ui.Box(c).Size(6, 6).Radius(3).Background(dot)
		ui.Text(c, label).FontSize(11).FontWeight(500).TextColor(text).SingleLine()
	})
}

// stat is one borderless counter cell inside the hero status strip.
func stat(c *ui.Context, key string, dot ui.Color, value, label, caption string, open func()) {
	t := c.Theme()
	pal := Colors(t)
	e := ui.ButtonBase(c.Key(key)).Column().AlignItems(ui.Stretch).MinWidth(134).Gap(2).Padding(6, 12).Radius(8).
		Label(label).OnClick(open).Transition(colorFade)
	if narrow(c) {
		e.Grow(1).MinWidth(0).Padding(6, 10)
	}
	chevron := pal.TextFaint
	if e.Hovered() {
		e.Background(pal.StatBg)
		chevron = Accent
	}
	e.Children(func() {
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			fontSize := float32(19)
			if len([]rune(value)) > 8 {
				fontSize = 16
			}
			ui.Text(c, value).FontSize(fontSize).FontWeight(600).Grow(1).MinWidth(0).SingleLine()
			ui.Icon(c, Icon("chevron-right")).Size(12, 12).Shrink(0).TextColor(chevron)
		})
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Box(c).Size(6, 6).Radius(3).Background(dot)
			ui.Text(c, label).FontSize(11.5).FontWeight(500).SingleLine()
		})
		ui.Text(c, caption).FontSize(10.5).TextColor(pal.TextFaint).SingleLine()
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
}

// toolCards renders tools inside a single compact card with a 2-column grid,
// capped at 8 by default (pinned first, then with issues, then alphabetical).
func (a *App) toolCards(c *ui.Context, found []issues.Issue) {
	t := c.Theme()
	pal := Colors(t)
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
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				if pinnedCount > 0 {
					chip(c, Accent, pal.AccentSoft, pal.AccentInk, locales.OverviewPinnedCount(pinnedCount))
				}
				if len(tools) > shownOverviewTools {
					label := locales.OverviewAllTools(len(tools))
					if a.overviewToolsAll {
						label = locales.ProjectScriptsShowLess()
					}
					pageLinkAction(c, "overview-tools-toggle", label, func() {
						a.overviewToolsAll = !a.overviewToolsAll
					})
				}
			})
		}
	}

	card(c, locales.SectionTools(), count, end, func() {
		if a.firstScan() {
			ui.Grid(c).Columns(2).Gap(0).BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).Children(func() {
				for i := range 4 {
					skeletonCard(c.Key(i))
				}
			})
			return
		}
		if len(tools) == 0 {
			ui.Row(c).Padding(14).BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).Children(func() {
				ui.Text(c, locales.ToolsNoneYet()).FontSize(12.5).TextColor(t.TextMuted)
			})
			return
		}
		shown := tools
		if !a.overviewToolsAll && len(shown) > shownOverviewTools {
			shown = shown[:shownOverviewTools]
		}
		cols := 2
		ui.Grid(c).Columns(cols).Gap(0).BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).Children(func() {
			for i, ts := range shown {
				a.toolCardCell(c, ts, found, i, cols)
			}
		})
	})
}

// toolCardCell renders one compact tool cell inside the Overview Tools card.
func (a *App) toolCardCell(c *ui.Context, ts inventory.ToolState, found []issues.Issue, idx, cols int) {
	t := c.Theme()
	pal := Colors(t)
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

	cell := ui.Row(c.Key("tool:"+ts.Tool)).AlignItems(ui.Start).Gap(8).Padding(10, 12).
		BorderWidth(topBorder, 0, 0, leftBorder).BorderColor(pal.Line)
	if pinned {
		cell.Background(pal.AccentSoft.Alpha(0.32))
	}
	cell.Children(func() {
		body := func() {
			ui.Row(c).Gap(9).AlignItems(ui.Center).Children(func() {
				toolLogo(c, ts.Tool, 26)
				ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
					ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
						ui.Text(c, name).FontSize(13).FontWeight(500).SingleLine()
						clipped(c, versionText(shown.Version)).Font(FontMono).FontSize(12.5).FontWeight(600)
					})
					clipped(c, sourceName(shown.Source)+" · "+locales.VersionsCount(len(rows))).
						FontSize(11).TextColor(pal.TextFaint)
				})
			})
			ui.Row(c).Gap(5).Wrap().Padding(5, 0, 0, 35).Children(func() {
				if active >= 0 {
					chip(c, t.Success, pal.SuccessSoft, pal.SuccessText, locales.ChipInPath())
				}
				if n := a.projectsNeeding(ts.Tool); n > 0 {
					chip(c, Accent, pal.AccentSoft, pal.AccentInk, locales.ChipProjects(n))
				}
				for _, is := range found {
					switch label := toolChip(is, ts.Tool); {
					case label == "":
					case is.Severity == issues.Info:
						chip(c, pal.TextFaint, pal.Muted, pal.MonoText, label)
					default:
						chip(c, t.Warning, pal.WarningSoft, pal.WarningText, label)
					}
				}
			})
		}

		if path == "" {
			ui.Column(c).Grow(1).MinWidth(0).Children(body)
		} else {
			e := ui.ButtonBase(c.Key("tool-open:"+ts.Tool)).Column().Grow(1).MinWidth(0).
				Justify(ui.Start).AlignItems(ui.Stretch).Radius(8).Padding(2, 4).
				Label(name).OnClick(func() { a.router.Push(path) }).Transition(colorFade)
			if e.Hovered() {
				e.Background(pal.Subtle)
			}
			e.Children(body)
		}

		pinTip := locales.OverviewPinTool()
		pinColor := pal.TextFaint
		pinBg := ui.Transparent
		if pinned {
			pinTip = locales.OverviewUnpinTool()
			pinColor = Accent
			pinBg = pal.AccentSoft
		}
		pb := ui.ButtonBase(c.Key("tool-pin:"+ts.Tool)).Size(24, 24).Shrink(0).Radius(6).Center().
			Background(pinBg).Label(pinTip).Tooltip(pinTip).
			OnClick(func() { a.toggleOverviewToolPin(ts.Tool) })
		if pb.Hovered() {
			pb.Background(pal.Muted)
			if !pinned {
				pinColor = t.Text
			}
		}
		pb.Children(func() {
			ui.Icon(c, Icon("pin")).Size(12, 12).TextColor(pinColor)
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

// toolLogo is a tool's logo, in its colors, on a tile of size.
func toolLogo(c *ui.Context, tool string, size float32) {
	pal := Colors(c.Theme())
	ui.Box(c).Size(size, size).Shrink(0).Radius(size / 4).Center().Background(pal.Subtle).
		BorderWidth(1).BorderColor(pal.Line).Children(func() {
		iconOrLogo(c, toolIcon(tool), size*0.57, c.Theme().TextMuted)
	})
}

// skeletonCard stands for a tool cell not checked yet.
func skeletonCard(c *ui.Context) {
	pal := Colors(c.Theme())
	bar := func(w, h float32) {
		ui.Box(c).Width(w).Height(h).Radius(h / 2).Background(pal.Muted)
	}
	ui.Column(c).Transition(skeletonExit).Gap(8).Padding(12).Height(78).Children(func() {
		ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Box(c).Size(26, 26).Radius(7).Background(pal.Muted)
			ui.Column(c).Gap(5).Children(func() {
				bar(90, 8)
				bar(60, 6)
			})
		})
		bar(64, 10)
	})
}

// card is an overview card: a title and a count, what end builds on the
// right of them, and rows under them.
func card(c *ui.Context, title, count string, end, rows func()) {
	t := c.Theme()
	pal := Colors(t)
	ui.Column(c).Radius(12).Clip().Background(t.Background).BorderWidth(1).BorderColor(pal.Divider).Children(func() {
		ui.Row(c).Gap(8).Padding(11, 14, 9, 14).AlignItems(ui.Center).Children(func() {
			ui.Text(c, title).FontSize(13.5).FontWeight(600).SingleLine()
			if count != "" {
				ui.Text(c, count).FontSize(12).TextColor(pal.TextFaint).SingleLine()
			}
			ui.Box(c).Grow(1)
			if end != nil {
				end()
			}
		})
		rows()
	})
}

// overviewProjects renders the capped (top-4) Projects card sorted by:
// 1. Running (Compose containers or active scripts/ports)
// 2. Problems (missing tools, .env keys, read errors)
// 3. Most recently modified
func (a *App) overviewProjects(c *ui.Context) {
	t := c.Theme()
	pal := Colors(t)
	count := ""
	var end func()
	if len(a.Projects) > 0 {
		count = strconv.Itoa(len(a.Projects))
		end = func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				if a.ChooseFolder != nil {
					b := ui.ButtonBase(c.Key("overview-add")).Size(22, 22).Center().Radius(6).
						Background(t.Background).BorderWidth(1).BorderColor(pal.Divider).
						Label(locales.AddFolder()).Tooltip(locales.AddFolder()).
						OnClick(a.ChooseFolder).Transition(colorFade)
					iconColor := t.TextMuted
					if b.Hovered() {
						b.Background(pal.Subtle)
						iconColor = t.Text
					}
					b.Children(func() {
						ui.Icon(c, Icon("plus")).Size(12, 12).TextColor(iconColor)
					})
				}
				a.pageLink(c, "all-projects", locales.OverviewAllProjects(len(a.Projects)), projectsPage.path)
			})
		}
	}
	card(c, projectsPage.title(), count, end, func() {
		if len(a.Projects) == 0 {
			ui.Column(c).BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).Children(func() {
				a.noProjects(c, locales.NoProjectsYet())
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
			a.overviewProjectRow(c, it.project, it.statuses, it.problem, it.running, it.runningText)
		}
		if more := len(items) - len(shown); more > 0 {
			label := locales.OverviewMoreProjects(more)
			row := ui.ButtonBase(c.Key("projects-more")).Gap(6).Padding(9, 14).AlignItems(ui.Center).
				BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).
				Label(label).OnClick(func() { a.router.Push(projectsPage.path) })
			if row.Hovered() {
				row.Background(pal.Subtle)
			}
			row.Children(func() {
				ui.Text(c, label).FontSize(12).TextColor(t.TextMuted).Grow(1).SingleLine()
				ui.Icon(c, Icon("chevron-right")).Size(13, 13).TextColor(pal.TextFaint)
			})
		}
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
		for _, r := range a.portRows() {
			if r.Project == p.Dir && r.Port != "" {
				return true, ":" + r.Port
			}
		}
		return true, locales.ProjectRunningBadge()
	}
	return false, ""
}

// overviewProjectRow is one compact row in the overview's Projects card.
func (a *App) overviewProjectRow(c *ui.Context, p projects.Project, statuses []projects.Status, problem string, running bool, runningText string) {
	t := c.Theme()
	pal := Colors(t)
	e := ui.ButtonBase(c.Key("overview-project:"+p.Dir)).Gap(10).Padding(9, 14).AlignItems(ui.Center).
		BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).Label(filepath.Base(p.Dir)).
		Tooltip(tilde(p.Dir, a.Home)).Transition(colorFade)
	if e.Hovered() {
		e.Background(pal.Subtle)
	}
	e.Children(func() {
		folderTile(c, 26)
		ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Text(c, filepath.Base(p.Dir)).FontSize(13).FontWeight(500).SingleLine()
				if p.Git != nil && p.Git.Branch != "" {
					branchText := p.Git.Branch
					if p.Git.Behind > 0 {
						branchText += " ↓" + strconv.Itoa(p.Git.Behind)
					}
					if p.Git.Dirty {
						branchText += " · " + locales.ProjectGitDirty(p.Git.Modified)
					}
					clipped(c, branchText).Font(FontMono).FontSize(10.5).TextColor(pal.TextFaint)
				}
			})
			switch {
			case problem != "":
				clipped(c, problem).FontSize(11.5).TextColor(pal.WarningText)
			case len(statuses) == 0:
				ui.Text(c, locales.ChipNoVersions()).FontSize(11.5).TextColor(pal.TextFaint).SingleLine()
			case !anyChecked(statuses):
				ui.Text(c, locales.ChipNotChecked()).FontSize(11.5).TextColor(pal.TextFaint).SingleLine()
			default:
				clipped(c, projectToolsSummary(statuses)).Font(FontMono).FontSize(11).TextColor(pal.TextFaint)
			}
		})
		switch {
		case running:
			chip(c, t.Success, pal.SuccessSoft, pal.SuccessText, runningText)
		case problem != "":
			ui.Icon(c, Icon("triangle-alert")).Size(15, 15).Shrink(0).TextColor(t.Warning)
		case anyChecked(statuses):
			chip(c, pal.TextFaint, pal.Muted, t.TextMuted, locales.OverviewProjectReady())
		}
	})
	if e.Clicked() {
		a.router.Push(projectPath(p.Dir))
	}
}

// overviewResourcesCard shows live CPU, RAM, and Disk usage bars in the Overview
// side column with a direct link to /system/resources.
func (a *App) overviewResourcesCard(c *ui.Context) {
	if a.Resources == nil {
		if !a.ResourcesRefreshing && a.RefreshResources != nil {
			a.RefreshResources(false)
		}
		return
	}
	snap := a.Resources
	t := c.Theme()
	pal := Colors(t)

	end := func() {
		pageLinkAction(c, "overview-resources-open", locales.ResourcesTitle(), func() {
			a.router.Push(resourcesPage)
		})
	}
	card(c, locales.OverviewSystemResources(), "", end, func() {
		ui.Column(c).Gap(10).Padding(12, 14).BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).Children(func() {
			// CPU
			cpuPct := max(0.0, min(100.0, snap.CPU.Total))
			cpuColor := Accent
			if cpuPct >= 90 {
				cpuColor = t.Danger
			} else if cpuPct >= 75 {
				cpuColor = t.Warning
			}
			overviewMetricBar(c, "CPU", fmt.Sprintf("%.0f%%", math.Round(cpuPct)), cpuPct/100, cpuColor)

			// RAM
			memPct := max(0.0, min(100.0, snap.Memory.UsedPercent))
			memVal := fmt.Sprintf("%s / %s", formatResourcesMem(snap.Memory.Used), formatResourcesMem(snap.Memory.Total))
			memColor := resourcesPressureColor(t, snap.Memory.Pressure)
			overviewMetricBar(c, locales.ResourcesKpiMemory(), memVal, memPct/100, memColor)

			// Disk
			if snap.Disk.Total > 0 {
				diskPct := max(0.0, min(100.0, snap.Disk.UsedPercent))
				diskVal := formatResourcesDisk(snap.Disk.Free) + " " + locales.ResourcesFreeOf(formatResourcesDisk(snap.Disk.Total))
				diskColor := resourcesPressureColor(t, resourcesDiskPressure(diskPct))
				overviewMetricBar(c, locales.ResourcesKpiDisk(), diskVal, diskPct/100, diskColor)
			}
		})
	})
}

func overviewMetricBar(c *ui.Context, label, value string, ratio float64, color ui.Color) {
	t := c.Theme()
	pal := Colors(t)
	ui.Column(c).Gap(4).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, label).FontSize(11.5).TextColor(t.TextMuted).Grow(1).SingleLine()
			ui.Text(c, value).Font(FontMono).FontSize(11.5).FontWeight(500).Shrink(0).SingleLine()
		})
		ui.Box(c).FillWidth().Height(5).Radius(3).Background(pal.Muted).Clip().Children(func() {
			pct := float32(max(0.0, min(100.0, ratio*100)))
			if pct > 0 {
				ui.Box(c).WidthPercent(pct).Height(5).Radius(3).Background(color)
			}
		})
	})
}

// overviewAIColumn shows AI Quotas & daily spend (capped at 3 vertical agents)
// when quota providers are connected, and keeps the AI Agents card when installed.
func (a *App) overviewAIColumn(c *ui.Context) {
	var connected []aiquota.ProviderQuota
	if a.Quotas != nil {
		connected = a.Quotas.Ordered(a.QuotaOrder)
	}
	if len(connected) > 0 {
		a.overviewQuotasCard(c, connected)
	}
	a.overviewAgents(c)
}

func (a *App) overviewQuotasCard(c *ui.Context, connected []aiquota.ProviderQuota) {
	t := c.Theme()
	pal := Colors(t)
	now := c.Now()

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
		a.pageLink(c, "overview-quotas-open", locales.OverviewDetails(), quotasPage)
	}
	card(c, locales.OverviewAiQuotasTitle(), "", end, func() {
		shown := connected[:min(len(connected), shownOverviewQuotas)]
		for _, pq := range shown {
			a.overviewQuotaRow(c, pq, now)
		}
		if more := len(connected) - len(shown); more > 0 {
			label := locales.OverviewMoreQuotas(more)
			row := ui.ButtonBase(c.Key("quotas-more")).Row().FillWidth().Gap(6).Padding(9, 14).AlignItems(ui.Center).
				BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).
				Label(label).OnClick(func() { a.router.Push(quotasPage) })
			if row.Hovered() {
				row.Background(pal.Subtle)
			}
			row.Children(func() {
				ui.Text(c, label).FontSize(12).TextColor(t.TextMuted).Grow(1).MinWidth(0).SingleLine()
				ui.Icon(c, Icon("chevron-right")).Size(13, 13).TextColor(pal.TextFaint).Shrink(0)
			})
		}
		if todaySpend != "" {
			spendRow := ui.ButtonBase(c.Key("overview-quotas-spend")).Row().FillWidth().Gap(8).Padding(8, 14).AlignItems(ui.Center).
				Background(pal.Subtle).BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).
				Label(todaySpend).OnClick(func() { a.router.Push(usagePage) })
			if spendRow.Hovered() {
				spendRow.Background(pal.Muted)
			}
			spendRow.Children(func() {
				ui.Text(c, todaySpend).Font(FontMono).FontSize(11.5).FontWeight(500).TextColor(t.Text).SingleLine().Shrink(0)
				ui.Box(c).Grow(1).MinWidth(0).Height(1)
				if todayTokens != "" {
					clipped(c, todayTokens).FontSize(11).TextColor(pal.TextFaint)
				}
				ui.Icon(c, Icon("chevron-right")).Size(12, 12).TextColor(pal.TextFaint).Shrink(0)
			})
		}
	})
}

func (a *App) overviewQuotaRow(c *ui.Context, pq aiquota.ProviderQuota, now time.Time) {
	t := c.Theme()
	pal := Colors(t)
	windows := aiquota.NormalizeWindows(pq.Windows)
	if len(windows) == 0 {
		return
	}
	w := windows[0]
	left := w.EffectiveLeft(now)
	barColor, pctColor := quotaBarColors(t, pal, w, now)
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
	if paceText, _ := quotaPaceBadge(t, pal, w.PaceStatus(now)); paceText != "" {
		subParts = append(subParts, paceText)
	}

	row := ui.ButtonBase(c.Key("overview-quota-"+string(pq.Provider))).Column().AlignItems(ui.Stretch).FillWidth().Gap(5).Padding(10, 14).
		BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).Label(pq.Name).
		OnClick(func() { a.router.Push(quotasPage) }).Transition(colorFade)
	if row.Hovered() {
		row.Background(pal.Subtle)
	}
	row.Children(func() {
		ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
			quotaProviderTile(c, pq.Provider, 20)
			ui.Text(c, pq.Name).FontSize(12.5).FontWeight(500).Grow(1).MinWidth(0).SingleLine()
			ui.Text(c, valText).Font(FontMono).FontSize(12).FontWeight(600).TextColor(pctColor).Shrink(0).SingleLine()
		})
		quotaProgressBar(c, left, expectedLeft, hasTick, barColor, 5)
		clipped(c, strings.Join(subParts, " · ")).FontSize(11).TextColor(pal.TextFaint)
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
func (a *App) noProjects(c *ui.Context, text string) {
	t := c.Theme()
	pal := Colors(t)
	ui.Column(c).Gap(6).Padding(16, 18, 20, 18).AlignItems(ui.Center).Children(func() {
		ui.Box(c).Size(36, 36).Radius(9).Center().Background(pal.Subtle).BorderWidth(1).BorderColor(pal.Line).
			Margin(0, 0, 4, 0).Children(func() {
			ui.Icon(c, Icon("folder-open")).Size(17, 17).TextColor(t.TextMuted)
		})
		ui.Text(c, locales.NoProjectsHeading()).FontSize(13.5).FontWeight(500).SingleLine()
		ui.Text(c, text).FontSize(12).TextColor(t.TextMuted).TextAlign(ui.Center).MaxWidth(300)
		ui.Row(c).Gap(8).Wrap().Justify(ui.Center).Margin(8, 0, 0, 0).Children(func() {
			if a.ChooseFolder != nil {
				ui.Button(c.Key("overview-add-folder"), locales.AddFolder()).OnClick(a.ChooseFolder)
			}
			if a.FindProjects != nil {
				ui.Button(c.Key("overview-find-projects"), locales.FindProjects()).OnClick(a.FindProjects)
			}
		})
	})
}

// attention lists the first issues, with a link to all of them.
func (a *App) attention(c *ui.Context, found []attentionItem) {
	count := ""
	if !a.firstScan() {
		count = strconv.Itoa(len(found))
	}
	var all func()
	if len(found) > 0 {
		all = func() { a.pageLink(c, "all-issues", locales.AllIssues(), problemsPage) }
	}
	card(c, locales.AttentionTitle(), count, all, func() {
		switch {
		case a.firstScan():
			attentionNote(c, "refresh-cw", false, locales.IssuesAfterScan(), locales.IssuesAfterScanText())
			return
		case len(found) == 0:
			attentionNote(c, "circle-check", true, locales.NoIssues(), locales.NoIssuesText())
			return
		}
		for _, it := range found[:min(len(found), shownIssues)] {
			a.issueRow(c, it)
		}
		if more := len(found) - shownIssues; more > 0 {
			pal := Colors(c.Theme())
			label := locales.AttentionMore(more)
			row := ui.ButtonBase(c.Key("attention-more")).Gap(6).Padding(10, 14).AlignItems(ui.Center).
				BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).
				Label(label).OnClick(func() { a.router.Push(problemsPage) })
			if row.Hovered() {
				row.Background(pal.Subtle)
			}
			row.Children(func() {
				ui.Text(c, label).FontSize(12.5).TextColor(c.Theme().TextMuted).Grow(1).SingleLine()
				ui.Icon(c, Icon("chevron-right")).Size(13, 13).TextColor(pal.TextFaint)
			})
		}
	})
}

// pageLink is a card header's link to the page at path: its label and a
// chevron.
func (a *App) pageLink(c *ui.Context, key, label, path string) {
	pageLinkAction(c, key, label, func() { a.router.Push(path) })
}

// pageLinkAction is a subtle card-header text link with a trailing chevron.
func pageLinkAction(c *ui.Context, key, label string, onClick func()) {
	t := c.Theme()
	b := ui.ButtonBase(c.Key(key)).Gap(4).AlignItems(ui.Center).Label(label).OnClick(onClick)
	color := t.TextMuted
	if b.Hovered() {
		color = t.Text
	}
	b.Children(func() {
		ui.Text(c, label).FontSize(12.5).TextColor(color).SingleLine()
		ui.Icon(c, Icon("chevron-right")).Size(13, 13).TextColor(color)
	})
}

// attentionNote stands in the issues card for the issues: before the
// first scan, or when there are none.
func attentionNote(c *ui.Context, icon string, ok bool, title, text string) {
	t := c.Theme()
	pal := Colors(t)
	bg, color := pal.Subtle, t.TextMuted
	if ok {
		bg, color = pal.SuccessSoft, t.Success
	}
	ui.Row(c).Gap(10).Padding(13, 14).AlignItems(ui.Start).BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).Children(func() {
		ui.Box(c).Size(28, 28).Shrink(0).Radius(8).Center().Background(bg).Children(func() {
			ui.Icon(c, Icon(icon)).Size(16, 16).TextColor(color)
		})
		ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
			ui.Text(c, title).FontSize(13.5).FontWeight(500)
			ui.Text(c, text).FontSize(11.5).TextColor(t.TextMuted)
		})
	})
}

// issueRow is an issue: its level, what it is and why it matters, a
// button to its fix when an operation makes one, and compact icon buttons
// to hide or open the page it lives on.
func (a *App) issueRow(c *ui.Context, it attentionItem) {
	t := c.Theme()
	pal := Colors(t)
	icon, bg, color := "triangle-alert", pal.WarningSoft, t.Warning
	if it.severity == issues.Info {
		icon, bg, color = "info", pal.Muted, t.TextMuted
	}
	ui.Row(c).Gap(10).Padding(13, 14).AlignItems(ui.Start).BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).Children(func() {
		ui.Box(c).Size(28, 28).Shrink(0).Radius(8).Center().Background(bg).Children(func() {
			ui.Icon(c, Icon(icon)).Size(16, 16).TextColor(color)
		})
		ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
			ui.Text(c, it.title).FontSize(13.5).FontWeight(500)
			// The page tells the rest; the card stays short.
			ui.Text(c, shortIssueExplain(it.explain)).FontSize(11.5).TextColor(t.TextMuted).MaxLines(2).Ellipsis("…").Tooltip(it.explain)
			if it.fix != nil {
				ui.Row(c).Gap(6).Padding(5, 0, 0, 0).Wrap().Children(func() {
					b := ui.Button(c.Key("fix:"+it.key), "").Height(24).Padding(0, 10).
						Background(t.Background).BorderColor(pal.Divider).
						Label(locales.IssueFix()).OnClick(it.fix)
					if b.Hovered() {
						b.Background(pal.Subtle)
					}
					b.Children(func() {
						ui.Text(c, locales.IssueFix()).FontSize(12).FontWeight(500).TextColor(t.Text).SingleLine()
					})
				})
			}
		})
		ui.Row(c).Gap(2).AlignItems(ui.Center).Shrink(0).Children(func() {
			iconButton(c.Key("hide:"+it.key), "eye-off", locales.ProblemHide()).Tooltip(locales.ProblemHideHint()).
				OnClick(func() { a.hideIssue(it.key) })
			iconButton(c.Key("details:"+it.key), "arrow-up-right", locales.Details()).
				OnClick(func() { a.router.Push(it.page) })
		})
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
		key += ":" + strings.Join(is.Dirs, ",")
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
// can fix directly.
func isActionableIssue(it attentionItem) bool {
	return it.severity != issues.Info || it.fix != nil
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
			if fix != nil {
				issue := is
				fixPlan = func(done func(ops.Plan, error)) {
					if fn := a.issueFixPlan(issue, found, done); fn != nil {
						fn()
					}
				}
			}
			out = append(out, attentionItem{
				title: title, explain: explain, page: issuePage(is), key: issueKey(is),
				kind: is.Kind, severity: is.Severity, area: issueArea(is), fix: fix, fixPlan: fixPlan,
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
