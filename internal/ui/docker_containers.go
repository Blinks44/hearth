package ui

import (
	"cmp"
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/docker"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/projects"
	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/locales"
)

type dockerContainersState struct {
	target         docker.Target
	watching       string
	revision       int
	stop           func()
	items          []docker.Container
	err, statsErr  error
	loaded         bool
	filter         int
	query          string
	sort           tableSort
	open           map[string]bool
	bulk           resourceSelection
	planning       bool
	detail         dockerDetailState
	pending        *dockerContainerRequest
	logs           *dockerLogState
	metricsHistory docker.ContainerMetricsHistory
}

type dockerContainerRequest struct {
	target docker.Target
	item   docker.LogTarget
	logs   bool
}

func (s *dockerContainersState) stopWatch() {
	if s.stop != nil {
		s.stop()
	}
	s.stop, s.watching = nil, ""
	s.revision++
	s.planning = false
}

func (a *App) syncDockerContainers(t docker.Target, key string) {
	s := &a.engine.containers
	if a.engine.view != dockerContainers || a.WatchDockerContainers == nil {
		key = ""
	}
	if key == "" || s.pending != nil && s.pending.target != t {
		s.pending = nil
	}
	if key == s.watching {
		if req := s.pending; req != nil {
			if req.logs {
				s.pending = nil
				a.openDockerLogs(req.item.Name, []docker.LogTarget{{ID: req.item.ID}}, false)
			} else if s.loaded {
				s.applyPendingContainer()
			}
		}
		return
	}
	s.stopWatch()
	if t != (docker.Target{}) && t != s.target {
		s.closeLogs()
		s.closeDetail()
		s.items, s.err, s.statsErr, s.loaded = nil, nil, nil, false
		s.metricsHistory.Clear("")
		s.bulk.clear()
	} else if key == "" && !a.WindowHidden {
		s.closeLogs()
		s.closeDetail()
		s.bulk.clear()
	}
	if key == "" {
		return
	}
	s.target, s.watching = t, key
	if req := s.pending; req != nil && req.logs {
		s.pending = nil
		a.openDockerLogs(req.item.Name, []docker.LogTarget{{ID: req.item.ID}}, false)
	}
	revision := s.revision
	s.stop = a.WatchDockerContainers(t, func(items []docker.Container, err, statsErr error) {
		if s.revision != revision {
			return
		}
		s.err, s.statsErr = err, statsErr
		if err == nil {
			s.items, s.loaded = items, true
			s.metricsHistory.Record(items, time.Now())
			problems := 0
			for _, item := range items {
				if item.Problem() {
					problems++
				}
			}
			a.engine.problemCount = problems
			s.applyPendingContainer()
			for id := range s.bulk.selected {
				if !slices.ContainsFunc(items, func(c docker.Container) bool { return c.ID == id }) {
					delete(s.bulk.selected, id)
				}
			}
		}
	})
}

func (s *dockerContainersState) applyPendingContainer() {
	req := s.pending
	if req == nil {
		return
	}
	s.pending = nil
	i := slices.IndexFunc(s.items, func(c docker.Container) bool {
		return req.item.ID != "" && (c.ID == req.item.ID || strings.HasPrefix(c.ID, req.item.ID))
	})
	if i < 0 && req.item.Name != "" {
		i = slices.IndexFunc(s.items, func(c docker.Container) bool { return c.Name == req.item.Name })
	}
	if i >= 0 {
		s.filter, s.query = dockerAll, strings.ToLower(s.items[i].Name)
		s.selectContainer(s.items[i].ID)
	}
}

const (
	dockerAll = iota
	dockerProblems
	dockerRunning
	dockerStopped
)

func showDockerContainer(item docker.Container, filter int, query string) bool {
	switch {
	case filter == dockerProblems && !item.Problem():
		return false
	case filter == dockerRunning && !item.Active():
		return false
	case filter == dockerStopped && item.Active():
		return false
	}
	return query == "" || strings.Contains(strings.ToLower(item.Name+" "+item.Image+" "+item.Ports+" "+item.Compose.Name+" "+item.Compose.Dir+" "+item.Kind), query) ||
		item.ConflictPort() > 0 && strings.Contains(strconv.Itoa(item.ConflictPort()), query)
}

type dockerGroup struct {
	key, name, kind, dir string
	compose              docker.ComposeProject
	all, items           []docker.Container
	running, problems    int
}

func dockerComposeMatchesProject(composeDir, projectDir string) bool {
	if composeDir == "" || projectDir == "" {
		return false
	}
	return within(filepath.ToSlash(filepath.Clean(composeDir)), filepath.ToSlash(filepath.Clean(projectDir)))
}

func (a *App) dockerGroups(items []docker.Container, filter int, query string) []dockerGroup {
	groups := make(map[string]*dockerGroup)
	for _, item := range items {
		g := dockerGroup{key: "standalone", name: locales.DockerNoProject()}
		switch {
		case item.Kind != "":
			g = dockerGroup{key: "kind:" + item.Kind, name: item.Kind, kind: "kind"}
		case item.Compose.Name != "":
			g = dockerGroup{key: "compose:" + item.Compose.Name + "\n" + item.Compose.Dir,
				name: item.Compose.Name, kind: "Compose", compose: item.Compose}
			for _, p := range a.Projects {
				if dockerComposeMatchesProject(item.Compose.Dir, p.Dir) {
					g.dir = p.Dir
					break
				}
			}
		}
		if groups[g.key] == nil {
			groups[g.key] = &g
		}
		group := groups[g.key]
		group.all = append(group.all, item)
		if item.Problem() {
			group.problems++
		}
		if item.Active() {
			group.running++
		}
		if showDockerContainer(item, filter, query) {
			group.items = append(group.items, item)
		}
	}
	var result []dockerGroup
	for _, g := range groups {
		if len(g.items) > 0 {
			result = append(result, *g)
		}
	}
	if filter == dockerAll {
		for _, p := range a.Projects {
			project, ok := composeProject(p)
			if !ok || query != "" && !strings.Contains(strings.ToLower(p.Dir), query) {
				continue
			}
			if !slices.ContainsFunc(items, func(item docker.Container) bool {
				return dockerComposeMatchesProject(item.Compose.Dir, p.Dir)
			}) {
				result = append(result, dockerGroup{key: "project:" + p.Dir, name: filepath.Base(p.Dir),
					kind: "Compose", dir: p.Dir, compose: project})
			}
		}
	}
	slices.SortFunc(result, func(a, b dockerGroup) int {
		order := func(g dockerGroup) int {
			switch {
			case g.problems > 0:
				return 0
			case g.kind == "Compose":
				return 1
			case g.kind == "kind":
				return 3
			default:
				return 2
			}
		}
		if n := cmp.Compare(order(a), order(b)); n != 0 {
			return n
		}
		return cmp.Compare(a.key, b.key)
	})
	return result
}

func composeProjects(p projects.Project) []docker.ComposeProject {
	var primary, variants, overrides []string
	for _, f := range p.Files {
		if !projects.IsComposeFile(f) {
			continue
		}
		switch {
		case projects.IsComposeOverride(f):
			overrides = append(overrides, f)
		case f == "compose.yaml" || f == "compose.yml" || f == "docker-compose.yaml" || f == "docker-compose.yml":
			primary = append(primary, f)
		default:
			variants = append(variants, f)
		}
	}
	files := append(primary, variants...)
	if len(files) == 0 {
		files = overrides
	}
	out := make([]docker.ComposeProject, 0, len(files))
	for _, f := range files {
		out = append(out, docker.ComposeProject{Dir: p.Dir, Files: filepath.Join(p.Dir, f)})
	}
	return out
}

func composeProject(p projects.Project) (docker.ComposeProject, bool) {
	list := composeProjects(p)
	if len(list) == 0 {
		return docker.ComposeProject{}, false
	}
	return list[0], true
}

func (s *dockerContainersState) groupOpen(g dockerGroup) bool {
	if open, ok := s.open[g.key]; ok {
		return open
	}
	return g.problems > 0 || (len(g.items) > 0 && g.kind != "kind") || g.kind == "" || s.query != "" || s.filter != dockerAll
}

func (s *dockerContainersState) setGroup(key string, open bool) {
	if s.open == nil {
		s.open = make(map[string]bool)
	}
	s.open[key] = open
}

func (a *App) dockerContainersView(c *ui.Context) {
	s := &a.engine.containers
	if !s.loaded {
		if s.err != nil {
			warningRow(c, s.err.Error())
		} else if a.WatchDockerContainers != nil {
			tableSkeleton(c, locales.DockerContainersReading())
		}
		return
	}
	if s.err != nil {
		warningRow(c, locales.KubeClusterStale(s.err.Error()))
	}
	if s.statsErr != nil {
		infoBanner(c, locales.DockerStatsUnavailable(), nil)
	}
	var counts [4]int
	for _, item := range s.items {
		for tab := range counts {
			if showDockerContainer(item, tab, "") {
				counts[tab]++
			}
		}
	}
	ui.Row(c).Gap(10).AlignItems(ui.Center).Shrink(0).Children(func() {
		segments(c, "docker-filter", &s.filter, []segment{
			{locales.TabAll(), strconv.Itoa(counts[dockerAll])},
			{locales.KubePodsTrouble(), strconv.Itoa(counts[dockerProblems])},
			{locales.DockerContainersRunning(), strconv.Itoa(counts[dockerRunning])},
			{locales.DockerContainersStopped(), strconv.Itoa(counts[dockerStopped])},
		})
		ui.Box(c).Grow(1)
		ui.SearchField(c.Key("docker-search"), &s.query).Label(locales.DockerContainerSearch()).Placeholder(locales.DockerContainerSearch()).Height(controlHeight).Width(270).MinWidth(110).Shrink(1)
	})
	groups := a.dockerGroups(s.items, s.filter, strings.ToLower(strings.TrimSpace(s.query)))
	for i := range groups {
		sortDockerContainers(s.sort, groups[i].items)
	}
	var ids []string
	running := 0
	for _, g := range groups {
		ids = append(ids, dockerContainerIDs(g.items)...)
		for _, item := range g.items {
			if item.Active() {
				running++
			}
		}
	}
	item, compact := s.selectedContainer()
	var detail func()
	tracks := dockerContainerTracks(c)
	columns := []sortColumn{
		sortCol(locales.KubeClusterName(), "name"),
		sortCol(locales.KubeClusterStatus(), "status"),
		sortCol(locales.PortsTitle(), "ports"),
		sortColRight(locales.DockerUptime(), "uptime"),
		sortColRight("CPU", "cpu"),
		sortColRight(locales.KubeMetricsMemory(), "memory"),
		{},
	}
	if compact {
		tracks = []ui.Track{ui.Fixed(18), ui.Fr(1), ui.Fixed(22), ui.Fixed(50)}
		columns = []sortColumn{
			sortCol(locales.KubeClusterName(), "name"),
			{},
			{},
		}
		detail = func() { a.dockerDetails(c, item) }
	}
	hasBulk := len(s.bulk.selected) > 0
	workloadPanesWithFooter(c.Key("docker-container-panes"), func() {
		sortHead(c, tracks, func() {
			s.bulk.checkbox(c, "docker-select-all", locales.KubeBulkSelectAll(), ids)
		}, &s.sort, columns...)
	}, func() {
		for _, g := range groups {
			a.dockerGroupRows(c.Key(g.key), g, tracks, compact)
		}
		if len(groups) == 0 {
			ui.Text(c, locales.DockerContainersEmpty()).FontSize(13).TextColor(c.Theme().TextMuted).Padding(12, 16)
		}
		if hasBulk {
			ui.Box(c).Height(56).Shrink(0)
		}
	}, func() {
		ui.Row(c).Gap(8).Padding(8, 14).AlignItems(ui.Center).Background(c.Theme().Background).Shrink(0).Children(func() {
			ui.Text(c, locales.DockerContainersCount(len(ids), running)).FontSize(11.5).TextColor(c.Theme().TextMuted).Wrap().Grow(1).MinWidth(0)
			expand := slices.ContainsFunc(groups, func(g dockerGroup) bool { return len(g.items) > 0 && !s.groupOpen(g) })
			label := locales.DockerCollapseAll()
			if expand {
				label = locales.DockerExpandAll()
			}
			if len(ids) > 0 {
				ui.Button(c.Key("expand-all"), label).Height(24).Shrink(0).OnClick(func() {
					for _, g := range groups {
						s.setGroup(g.key, expand)
					}
				})
			}
		})
	}, item.ID, detail)
	a.dockerBulkBar(c, s)
}

func dockerContainerTracks(c *ui.Context) []ui.Track {
	if narrow(c) {
		return []ui.Track{ui.Fixed(18), ui.Fr(1), ui.Fixed(108), ui.Fixed(64), ui.Fixed(56), ui.Fixed(44), ui.Fixed(56), ui.Fixed(130)}
	}
	return []ui.Track{ui.Fixed(18), ui.Fr(1), ui.Fixed(144), ui.Fixed(100), ui.Fixed(78), ui.Fixed(54), ui.Fixed(66), ui.Fixed(158)}
}

func sortDockerContainers(s tableSort, items []docker.Container) {
	statusRank := func(c docker.Container) int {
		switch {
		case c.Problem():
			return 0
		case c.State.Status == "restarting":
			return 1
		case c.State.Status == "running":
			return 2
		case c.State.Status == "paused":
			return 3
		case c.State.Status == "created":
			return 4
		default:
			return 5
		}
	}
	sortRows(s, items, map[string]func(x, y docker.Container) int{
		"name": func(x, y docker.Container) int {
			return cmp.Compare(strings.ToLower(x.Name), strings.ToLower(y.Name))
		},
		"status": func(x, y docker.Container) int {
			if n := cmp.Compare(statusRank(x), statusRank(y)); n != 0 {
				return n
			}
			return cmp.Compare(strings.ToLower(x.Name), strings.ToLower(y.Name))
		},
		"ports": func(x, y docker.Container) int {
			px, py := dockerPortLabel(x.Ports), dockerPortLabel(y.Ports)
			if (px == "") != (py == "") {
				if px == "" {
					return 1
				}
				return -1
			}
			return cmp.Compare(px, py)
		},
		"uptime": func(x, y docker.Container) int {
			ax, ay := x.Active() && !x.State.StartedAt.IsZero(), y.Active() && !y.State.StartedAt.IsZero()
			if ax != ay {
				if ax {
					return -1
				}
				return 1
			}
			if !ax {
				return 0
			}
			return x.State.StartedAt.Compare(y.State.StartedAt)
		},
		"cpu": func(x, y docker.Container) int {
			return cmp.Compare(parseDockerPercent(x.CPU), parseDockerPercent(y.CPU))
		},
		"memory": func(x, y docker.Container) int {
			return cmp.Compare(parseDockerSize(x.Memory), parseDockerSize(y.Memory))
		},
	})
}

func parseDockerPercent(raw string) float64 {
	s := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(raw), "%"))
	if s == "" {
		return -1
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return -1
	}
	return v
}

func parseDockerSize(raw string) float64 {
	n, ok := docker.ParseStatBytes(raw)
	if !ok {
		return -1
	}
	return float64(n)
}

func dockerContainerIDs(items []docker.Container) []string {
	ids := make([]string, 0, len(items))
	for _, item := range items {
		ids = append(ids, item.ID)
	}
	return ids
}

func (a *App) dockerGroupRows(c *ui.Context, g dockerGroup, tracks []ui.Track, compact bool) {
	t := c.Theme()
	pal := Colors(t)
	s := &a.engine.containers
	open := s.groupOpen(g)
	menu := func(m *ui.Menu) { a.dockerGroupMenu(m, g) }
	ui.Column(c).Children(func() {
		line := workloadSelectionRow(c.Key("group-row"), pal.Line)
		hasItems := len(g.items) > 0
		line.Children(func() {
			ui.Column(c).Width(18).Shrink(0).Justify(ui.Center).Children(func() {
				if hasItems {
					s.bulk.checkbox(c, "docker-select-group", locales.KubeBulkSelect(g.name), dockerContainerIDs(g.items))
				}
			})
			minH := float32(40)
			if !compact && g.dir != "" {
				minH = 48
			}
			var row ui.Element
			switch {
			case !hasItems && compact:
				row = resourceGrid(ui.Box(c.Key("toggle")), tracks[1:3]).Grow(1).MinWidth(0).MinHeight(minH).Padding(6, 0)
			case !hasItems:
				row = ui.Row(c.Key("toggle")).Grow(1).MinWidth(0).MinHeight(minH).Padding(4, 0).Gap(8).AlignItems(ui.Center).Justify(ui.Start)
			case compact:
				row = resourceGrid(ui.ButtonBase(c.Key("toggle")), tracks[1:3]).Grow(1).MinWidth(0).MinHeight(minH).Padding(6, 0).
					Label(g.name)
			default:
				row = ui.ButtonBase(c.Key("toggle")).Grow(1).MinWidth(0).MinHeight(minH).Padding(4, 0).Gap(8).AlignItems(ui.Center).Justify(ui.Start).
					Label(g.name)
			}
			contextMenu(c, row, menu)
			bg := t.Background
			if row.Hovered() && hasItems {
				bg = pal.RowHover
			}
			line.Background(line.AnimateColor("bg", bg, ui.Animation{Duration: 120 * time.Millisecond}))
			statusLabel, statusBg, statusFg, statusTip := locales.DockerContainersStopped(), pal.Muted, t.TextMuted, ""
			switch {
			case len(g.all) == 0:
				statusLabel, statusTip = locales.DockerComposeNotStarted(), locales.DockerComposeNotStartedTip()
			case g.problems > 0:
				statusLabel, statusBg, statusFg = locales.DockerGroupProblems(g.problems), pal.DangerSoft, pal.DangerText
			case g.running > 0:
				statusLabel, statusBg, statusFg = locales.DockerGroupRunning(g.running), pal.SuccessSoft, pal.SuccessText
			}
			pathClicked := false
			row.Children(func() {
				turn := float32(0)
				if open && hasItems {
					turn = 90
				}
				chevron := func() {
					if !hasItems {
						ui.Box(c).Size(14, 14).Shrink(0)
						return
					}
					box := ui.Box(c).Size(14, 14).Shrink(0).Center()
					box.Rotate(box.AnimateTo("turn", turn, ui.Animation{Duration: 160 * time.Millisecond})).Children(func() {
						ui.Icon(c, Icon("chevron-right")).Size(14, 14).TextColor(pal.TextFaint)
					})
				}
				if compact {
					ui.Row(c).Gap(8).AlignItems(ui.Center).MinWidth(0).Children(func() {
						chevron()
						ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
							clipped(c, g.name).FontSize(13).FontWeight(600)
							if g.kind != "" {
								clipped(c, g.kind).FontSize(11).TextColor(pal.TextFaint)
							}
						})
					})
					a.compactStatus(c, statusLabel, statusBg, statusFg, nil)
					return
				}
				chevron()
				ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
					ui.Row(c).Gap(6).AlignItems(ui.Center).MinWidth(0).Children(func() {
						if g.kind == "Compose" || g.compose.Files != "" {
							ui.Icon(c, Icon("layers")).Size(14, 14).Shrink(0).TextColor(t.TextMuted).Tooltip("Compose")
						} else if g.kind != "" {
							aiTag(c, g.kind, t.Background, t.TextMuted).Shrink(0).BorderWidth(1).BorderColor(pal.Line)
						}
						clipped(c, g.name).FontSize(13).FontWeight(600).MinWidth(0)
						statusTag := aiTag(c, statusLabel, statusBg, statusFg).Shrink(0)
						if statusTip != "" {
							statusTag.Tooltip(statusTip)
						}
					})
					if g.dir != "" {
						link := ui.ButtonBase(c.Key("project-link")).AlignSelf(ui.Start).MaxWidth(420).MinWidth(0).Padding(1, 4).
							AlignItems(ui.Center).Radius(4).Label(locales.OpenProject()).Tooltip(g.dir).
							OnClick(func() {
								pathClicked = true
								a.router.Push(projectPath(g.dir))
							})
						col := pal.TextFaint
						if link.Hovered() {
							link.Background(pal.Muted)
							col = t.Text
						}
						link.Children(func() {
							ui.Text(c, tilde(g.dir, a.Home)).SingleLine().Font(FontMono).FontSize(11).TextColor(col).MinWidth(0)
						})
					}
				})
			})
			if hasItems && row.Clicked() && !pathClicked {
				s.setGroup(g.key, !open)
			}
			ui.Row(c).AlignItems(ui.Center).Gap(2).Children(func() {
				if g.compose.Files != "" {
					upAction := ops.DockerUp
					if g.compose.Name != "" && g.dir == "" {
						upAction = ops.DockerStart
					}
					canAct := a.canActOnDockerContainers()
					if compact {
						if g.running > 0 {
							if canAct {
								iconButton(c.Key("compose-power"), "square", ops.DockerStop.Label()+"…").
									OnClick(func() { a.planDockerCompose(g.compose, ops.DockerStop) })
							} else {
								disabledIconButton(c.Key("compose-power"), "square", ops.DockerStop.Label()+"…")
							}
						} else if canAct {
							iconButton(c.Key("compose-power"), "play", upAction.Label()+"…").
								OnClick(func() { a.planDockerCompose(g.compose, upAction) })
						} else {
							disabledIconButton(c.Key("compose-power"), "play", upAction.Label()+"…")
						}
					} else {
						// Canonical order aligned with container rows: Pull (wide), Logs, Power (▶/■), More, Remove (far right).
						if !narrow(c) {
							if canAct {
								iconButton(c.Key("compose-pull"), "download", ops.DockerPull.Label()+"…").
									OnClick(func() { a.planDockerCompose(g.compose, ops.DockerPull) })
							} else {
								disabledIconButton(c.Key("compose-pull"), "download", ops.DockerPull.Label()+"…")
							}
						}
						if a.StreamDockerLogs != nil {
							if g.compose.Name != "" && len(g.items) > 0 {
								iconButton(c.Key("compose-logs"), "scroll-text", locales.DockerComposeLogs()).
									OnClick(func() { a.openDockerComposeLogs(g) })
							} else {
								disabledIconButton(c.Key("compose-logs"), "scroll-text", locales.DockerComposeLogs())
							}
						}
						if g.running > 0 {
							if canAct && g.compose.Name != "" {
								iconButton(c.Key("compose-power"), "square", ops.DockerStop.Label()+"…").
									OnClick(func() { a.planDockerCompose(g.compose, ops.DockerStop) })
							} else {
								disabledIconButton(c.Key("compose-power"), "square", ops.DockerStop.Label()+"…")
							}
						} else if canAct {
							iconButton(c.Key("compose-power"), "play", upAction.Label()+"…").
								OnClick(func() { a.planDockerCompose(g.compose, upAction) })
						} else {
							disabledIconButton(c.Key("compose-power"), "play", upAction.Label()+"…")
						}
					}
					if g.compose.Name != "" || g.dir != "" {
						rowMenu(c, iconButton(c.Key("group-menu"), "ellipsis", locales.MoreActions()), menu)
					} else {
						disabledIconButton(c.Key("group-menu"), "ellipsis", locales.MoreActions())
					}
					if !compact {
						if canAct && g.compose.Name != "" && len(g.all) > 0 {
							hoverDangerIconButton(c.Key("compose-down"), "trash-2", ops.DockerDown.Label()+"…", func() {
								a.planDockerCompose(g.compose, ops.DockerDown)
							})
						} else {
							disabledIconButton(c.Key("compose-down"), "trash-2", ops.DockerDown.Label()+"…")
						}
					}
				}
			})
		})
		if open && len(g.items) > 0 {
			ui.Column(c.Key("group-items")).Transition(rowMotion).Children(func() {
				for _, item := range g.items {
					a.dockerContainerRow(c.Key(item.ID), item, tracks, compact)
				}
			})
		}
	})
}

func (a *App) openDockerComposeLogs(g dockerGroup) {
	var targets []docker.LogTarget
	for _, item := range a.engine.containers.items {
		if item.Kind == "" && item.Compose.Name == g.compose.Name && item.Compose.Dir == g.compose.Dir {
			targets = append(targets, docker.LogTarget{ID: item.ID, Name: item.Name})
		}
	}
	a.openDockerLogs(g.name, targets, true)
}

func (a *App) openDockerShell(item docker.Container) {
	s := &a.engine.containers
	if a.OpenDockerShell == nil || item.State.Status != "running" || s.detail.shellRequest != nil || s.err != nil {
		return
	}
	request, target := new(byte), s.target
	s.detail.shellRequest = request
	a.OpenDockerShell(target, item.ID, func(err error) {
		if s.detail.shellRequest != request {
			return
		}
		s.detail.shellRequest = nil
		if err != nil && a.isWatchingDockerContainer(target) {
			a.planErr = err.Error()
		}
	})
}

func (a *App) dockerContainerRow(c *ui.Context, item docker.Container, tracks []ui.Track, compact bool) {
	t := c.Theme()
	pal := Colors(t)
	s := &a.engine.containers
	status, bg, fg := dockerContainerStatus(c, item)
	openURL, openPort := docker.FirstPublishedURL(item.Ports)
	canOpenBrowser := item.State.Status == "running" && openURL != "" && !inventory.IsNonHTTPPort(openPort)
	menu := func(m *ui.Menu) {
		if m.Item(locales.Details()).Icon(menuIcon("info")).Chosen() {
			s.selectContainer(item.ID)
		}
		if canOpenBrowser && m.Item(locales.PortsOpenBrowser()).Icon(menuIcon("external-link")).Chosen() {
			c.OpenURL(openURL)
		}
		if m.Item(locales.KubeCopyName()).Icon(menuIcon("copy")).Chosen() {
			copyName(c, item.Name)
		}
		if a.StreamDockerLogs != nil && m.Item(locales.KubeLogsOpen()).Icon(menuIcon("scroll-text")).Chosen() {
			s.selectContainer(item.ID)
			a.openDockerLogs(item.Name, []docker.LogTarget{{ID: item.ID}}, false)
		}
		if a.StartDockerExec != nil && item.State.Status == "running" && m.Item(locales.KubeTermOpen()).Icon(menuIcon("square-terminal")).Chosen() {
			a.openDockerTerminal(item)
		}
		if a.OpenDockerShell != nil && item.State.Status == "running" && m.Item(locales.KubeShellAction()).Icon(menuIcon("terminal")).Chosen() {
			a.openDockerShell(item)
		}
		if a.canActOnDockerContainers() {
			var lifecycle, destructive []ops.DockerAction
			for _, action := range dockerContainerActions {
				if !action.Applies(item) {
					continue
				}
				if action == ops.DockerRemove {
					destructive = append(destructive, action)
				} else {
					lifecycle = append(lifecycle, action)
				}
			}
			if len(lifecycle) > 0 {
				m.Separator()
				for _, action := range lifecycle {
					if m.Item(action.Label() + "…").Icon(dockerActionMenuIcon(action)).Chosen() {
						a.planDockerContainers([]docker.Container{item}, action)
					}
				}
			}
			if len(destructive) > 0 {
				m.Separator()
				for _, action := range destructive {
					if dangerItem(m.Item(action.Label() + "…").Icon(menuIcon("trash-2"))).Chosen() {
						a.planDockerContainers([]docker.Container{item}, action)
					}
				}
			}
		}
	}
	row := ui.Column(c).BorderWidth(0, 0, 1, 0).BorderColor(pal.Line)
	contextMenu(c, row, menu)
	rowBg := t.Background.Alpha(0)
	switch {
	case item.ID == s.detail.id:
		rowBg = pal.AccentSoft
	case item.Problem() && row.Hovered():
		rowBg = bg.Alpha(0.65)
	case item.Problem():
		rowBg = bg.Alpha(0.35)
	case row.Hovered():
		rowBg = pal.RowHover
	}
	row.Background(row.AnimateColor("bg", rowBg, ui.Animation{Duration: 120 * time.Millisecond}))
	dot := pal.TextFaint.Alpha(0.45)
	switch {
	case item.Problem() && item.State.Status != "restarting":
		dot = t.Danger
	case item.State.Status == "restarting" || item.State.Status == "paused":
		dot = t.Warning
	case item.State.Status == "running":
		dot = t.Success
	}
	var issue *rowIssue
	if why := dockerContainerProblem(item); why != "" {
		sev := issueDanger
		if item.State.Status == "restarting" {
			sev = issueWarning
		}
		issue = &rowIssue{
			key:      "docker-container:" + item.ID,
			label:    locales.Details() + " · " + item.Name,
			severity: sev,
			title:    status,
			body:     why,
		}
		if port := item.ConflictPort(); port > 0 {
			issue.actionLabel = locales.DockerOpenPorts()
			issue.onAction = func() {
				a.portsFilter = strconv.Itoa(port)
				a.router.Push(portsPage)
			}
		}
	}
	row.Children(func() {
		resourceGrid(ui.Box(c), tracks).Padding(6, 16).MinHeight(44).Children(func() {
			s.bulk.checkbox(c, "docker-select-container", locales.KubeBulkSelect(item.Name), []string{item.ID})
			padLeft := float32(10)
			if compact {
				padLeft = 4
			}
			ui.ButtonBase(c.Key("docker-open-container")).Padding(0, 0, 0, padLeft).MinWidth(0).MinHeight(32).Gap(10).
				AlignItems(ui.Center).Justify(ui.Start).Label(item.Name).
				OnClick(func() { s.selectContainer(item.ID) }).Children(func() {
				dockerTechTile(c, item.Image, 28, &dot)
				ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
					clippedTip(c, item.Name, FontMono, 12.5, 0)
					if !compact && item.Image != "" {
						clippedTip(c, item.Image, "", 10.5, 0).TextColor(pal.TextFaint)
					}
				})
			})
			if compact {
				a.compactStatus(c, status, bg, fg, issue)
				ui.Row(c).Gap(2).AlignItems(ui.Center).Justify(ui.End).Children(func() {
					a.dockerContainerQuickPower(c, item)
					rowMenu(c, iconButton(c.Key("container-menu"), "ellipsis", locales.MoreActions()), menu)
				})
				return
			}
			a.workloadStatusIssue(c, status, bg, fg, issue)
			port := dockerPortLabel(item.Ports)
			if item.ConflictPort() > 0 {
				port = strconv.Itoa(item.ConflictPort())
			}
			uptime := ""
			if item.Active() && !item.State.StartedAt.IsZero() {
				uptime = age(c, item.State.StartedAt)
			}
			portText := cmp.Or(port, "—")
			portEl := ui.Text(c, portText).SingleLine().Font(FontMono).FontSize(11.5).MinWidth(0)
			if portTip := cmp.Or(item.Ports, port); portTip != "" {
				portEl.Tooltip(portTip)
			}
			for _, value := range []string{uptime, item.CPU, item.Memory} {
				clipped(c, cmp.Or(value, "—")).Font(FontMono).FontSize(11.5).TextAlign(ui.End).MinWidth(0)
			}
			// Contextual actions (Browser) sit on the left; persistent columns stay aligned
			// with Compose group rows: Terminal, Logs, Power, More, Remove (far right).
			ui.Row(c).Gap(2).AlignItems(ui.Center).Justify(ui.End).Children(func() {
				if canOpenBrowser {
					iconButton(c.Key("container-browser"), "external-link", locales.PortsOpenBrowser()).
						OnClick(func() { c.OpenURL(openURL) })
				}
				if !narrow(c) && (a.StartDockerExec != nil || a.OpenDockerShell != nil) {
					switch {
					case item.State.Status == "running" && a.StartDockerExec != nil:
						active := a.engine.term.hasOpenKey(a.dockerTerminalKey(s.target, item.ID))
						if s.err != nil {
							disabledIconButton(c.Key("container-terminal"), "square-terminal", locales.KubeTermOpen())
						} else {
							btn := ui.ButtonBase(c.Key("container-terminal")).Size(24, 24).Radius(6).Center().
								Label(locales.KubeTermOpen()).Tooltip(locales.KubeTermOpen()).
								OnClick(func() { a.openDockerTerminal(item) }).Shrink(0)
							iconColor := t.TextMuted
							if active {
								btn.Background(ui.Hex("#1D1B18"))
								iconColor = ui.Hex("#F3EFEA")
							} else if btn.Hovered() {
								btn.Background(pal.Muted)
								iconColor = t.Text
							}
							btn.Children(func() {
								ui.Icon(c, Icon("square-terminal")).Size(14, 14).TextColor(iconColor)
							})
						}
					case item.State.Status == "running" && a.OpenDockerShell != nil:
						if s.detail.shellRequest != nil || s.err != nil {
							disabledIconButton(c.Key("container-shell"), "terminal", locales.KubeShellAction())
						} else {
							iconButton(c.Key("container-shell"), "terminal", locales.KubeShellAction()).
								OnClick(func() { a.openDockerShell(item) })
						}
					case a.StartDockerExec != nil:
						disabledIconButton(c.Key("container-terminal"), "square-terminal", locales.KubeTermOpen())
					default:
						disabledIconButton(c.Key("container-shell"), "terminal", locales.KubeShellAction())
					}
				}
				if a.StreamDockerLogs != nil {
					iconButton(c.Key("container-logs"), "scroll-text", locales.KubeLogsOpen()).OnClick(func() {
						s.selectContainer(item.ID)
						a.openDockerLogs(item.Name, []docker.LogTarget{{ID: item.ID}}, false)
					})
				}
				a.dockerContainerQuickPower(c, item)
				rowMenu(c, iconButton(c.Key("container-menu"), "ellipsis", locales.MoreActions()), menu)
				if ops.DockerRemove.Applies(item) && a.canActOnDockerContainers() {
					hoverDangerIconButton(c.Key("container-remove"), "trash-2", ops.DockerRemove.Label()+"…", func() {
						a.planDockerContainers([]docker.Container{item}, ops.DockerRemove)
					})
				} else {
					disabledIconButton(c.Key("container-remove"), "trash-2", ops.DockerRemove.Label()+"…")
				}
			})
		})
	})
}

func (a *App) dockerContainerQuickPower(c *ui.Context, item docker.Container) {
	action, icon := ops.DockerStart, "play"
	switch {
	case item.State.Status == "paused":
		action, icon = ops.DockerUnpause, "play"
	case item.Active():
		action, icon = ops.DockerStop, "square"
	}
	if !action.Applies(item) || !a.canActOnDockerContainers() {
		disabledIconButton(c.Key("container-power"), icon, action.Label()+"…")
		return
	}
	iconButton(c.Key("container-power"), icon, action.Label()+"…").
		OnClick(func() { a.planDockerContainers([]docker.Container{item}, action) })
}

// dockerPortLabel fits published mappings in the table. Docker may list
// the same mapping once for IPv4 and once for IPv6.
func dockerPortLabel(raw string) string {
	var mappings []string
	for item := range strings.SplitSeq(raw, ",") {
		host, container, ok := strings.Cut(strings.TrimSpace(item), "->")
		if !ok {
			continue
		}
		if i := strings.LastIndexByte(host, ':'); i >= 0 {
			host = host[i+1:]
		}
		mapping := host + " → " + strings.TrimSuffix(container, "/tcp")
		if !slices.Contains(mappings, mapping) {
			mappings = append(mappings, mapping)
		}
	}
	if len(mappings) == 0 {
		return raw
	}
	return strings.Join(mappings, ", ")
}

func dockerContainerStatus(c *ui.Context, item docker.Container) (string, ui.Color, ui.Color) {
	t := c.Theme()
	p := Colors(t)
	switch item.State.Status {
	case "restarting":
		return locales.DockerContainerRestarting(item.RestartCount), p.WarningSoft, p.WarningText
	case "running":
		if !item.Problem() {
			return locales.DockerContainerRunning(), p.SuccessSoft, p.SuccessText
		}
	case "paused":
		return locales.DockerContainerPaused(), p.WarningSoft, p.WarningText
	case "exited":
		if item.ExitedError() {
			return locales.DockerContainerExit(item.State.ExitCode), p.DangerSoft, p.DangerText
		}
	case "created":
		if !item.Problem() {
			return locales.DockerContainerCreated(), p.Muted, t.TextMuted
		}
	}
	if item.Problem() {
		return locales.DockerContainerIssue(), p.DangerSoft, p.DangerText
	}
	return locales.DockerContainerStopped(), p.Muted, t.TextMuted
}

func dockerContainerProblem(item docker.Container) string {
	var reasons []string
	switch {
	case item.ConflictPort() > 0:
		reasons = append(reasons, locales.DockerPortConflict(strconv.Itoa(item.ConflictPort())))
	case item.State.Error != "":
		reasons = append(reasons, item.State.Error)
	}
	switch {
	case item.State.OOMKilled:
		reasons = append(reasons, locales.DockerContainerOOM())
	case (item.State.Status == "exited" || item.State.Status == "restarting") && item.ExitedError():
		switch item.State.ExitCode {
		case 137:
			reasons = append(reasons, locales.DockerContainerExit137())
		case 127:
			reasons = append(reasons, locales.DockerContainerExit127())
		case 126:
			reasons = append(reasons, locales.DockerContainerExit126())
		case 1:
			reasons = append(reasons, locales.DockerContainerExit1())
		default:
			reasons = append(reasons, locales.DockerContainerExit(item.State.ExitCode))
		}
	}
	if item.State.Status == "restarting" {
		reasons = append(reasons, locales.DockerRestartLoop(item.RestartCount))
	}
	if item.State.Status == "running" && item.State.Health != nil && item.State.Health.Status == "unhealthy" {
		reasons = append(reasons, locales.DockerContainerUnhealthy())
	}
	return strings.Join(reasons, " · ")
}

var dockerContainerActions = []ops.DockerAction{ops.DockerStart, ops.DockerStop, ops.DockerPause, ops.DockerUnpause, ops.DockerRestart, ops.DockerRemove}

var dockerComposeActions = []ops.DockerAction{ops.DockerStart, ops.DockerStop, ops.DockerRestart, ops.DockerRemove}

func (a *App) canPlanDocker() bool { return a.BuildPlan != nil && !a.op.running() }

func (a *App) canActOnDockerContainers() bool {
	s := &a.engine.containers
	return a.canPlanDocker() && !s.planning && s.err == nil && a.engine.err == nil
}

func (a *App) dockerBulkBar(c *ui.Context, s *dockerContainersState) {
	var selected []docker.Container
	for _, item := range s.items {
		if s.bulk.selected[item.ID] {
			selected = append(selected, item)
		}
	}
	if len(selected) == 0 {
		return
	}
	a.floatingBulkBar(c, "docker-bulk-bar", locales.DockerSelected(len(selected)), s.bulk.clear, func(fg, dangerFg, dangerBg ui.Color) {
		type bulkSpec struct {
			action ops.DockerAction
			icon   string
		}
		specs := []bulkSpec{
			{ops.DockerStart, "play"},
			{ops.DockerStop, "square"},
		}
		if slices.ContainsFunc(selected, ops.DockerPause.Applies) {
			specs = append(specs, bulkSpec{ops.DockerPause, "pause"})
		}
		if slices.ContainsFunc(selected, ops.DockerUnpause.Applies) {
			specs = append(specs, bulkSpec{ops.DockerUnpause, "play"})
		}
		specs = append(specs, bulkSpec{ops.DockerRestart, "refresh-cw"}, bulkSpec{ops.DockerRemove, "trash-2"})
		for _, spec := range specs {
			action := spec.action
			disabled := !a.canActOnDockerContainers() || slices.ContainsFunc(selected, func(item docker.Container) bool { return !action.Applies(item) })
			afg, abg := fg, ui.Transparent
			if action == ops.DockerRemove {
				afg, abg = dangerFg, dangerBg
			}
			bulkAction(c.Key(string(action)), spec.icon, action.Label()+"…", afg, abg, disabled, func() {
				a.planDockerContainers(selected, action)
			})
		}
	})
}

func (a *App) planDockerContainers(items []docker.Container, action ops.DockerAction) {
	if !a.canActOnDockerContainers() {
		return
	}
	target, issue := a.engineTarget(a.router.Query("context"))
	if issue != "" {
		return
	}
	direct := action != ops.DockerRemove
	a.buildDockerPlan(direct, func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
		return ops.PlanDockerContainers(target, env, items, action)
	})
}

func dockerActionMenuIcon(action ops.DockerAction) ui.MenuIcon {
	switch action {
	case ops.DockerStart, ops.DockerUp, ops.DockerUnpause:
		return menuIcon("play")
	case ops.DockerStop:
		return menuIcon("square")
	case ops.DockerPause:
		return menuIcon("pause")
	case ops.DockerRestart:
		return menuIcon("refresh-cw")
	case ops.DockerPull:
		return menuIcon("download")
	case ops.DockerDown, ops.DockerRemove:
		return menuIcon("trash-2")
	default:
		return nil
	}
}

func (a *App) dockerGroupMenu(m *ui.Menu, g dockerGroup) {
	hasTop := false
	if g.dir != "" {
		hasTop = true
		if m.Item(locales.OpenProject()).Icon(menuIcon("folder-open")).Chosen() {
			a.router.Push(projectPath(g.dir))
		}
	}
	canAct := a.canActOnDockerContainers() && g.compose.Files != ""
	canPull := canAct && (g.compose.Name != "" || g.dir != "")
	if canPull {
		hasTop = true
		if m.Item(ops.DockerPull.Label() + "…").Icon(dockerActionMenuIcon(ops.DockerPull)).Chosen() {
			a.planDockerCompose(g.compose, ops.DockerPull)
		}
	}
	if a.StreamDockerLogs != nil && g.compose.Name != "" && len(g.items) > 0 {
		hasTop = true
		if m.Item(locales.DockerComposeLogs()).Icon(menuIcon("scroll-text")).Chosen() {
			a.openDockerComposeLogs(g)
		}
	}
	if !canAct {
		return
	}
	var lifecycle []ops.DockerAction
	var destructive []ops.DockerAction
	if g.compose.Name != "" {
		for _, action := range dockerComposeActions {
			if g.dir != "" && action == ops.DockerRemove {
				continue
			}
			if !slices.ContainsFunc(g.all, action.Applies) {
				continue
			}
			if action == ops.DockerRemove {
				destructive = append(destructive, action)
			} else {
				lifecycle = append(lifecycle, action)
			}
		}
		if g.dir != "" {
			lifecycle = append(lifecycle, ops.DockerUp)
			destructive = append(destructive, ops.DockerDown)
		}
	} else if g.dir != "" {
		lifecycle = append(lifecycle, ops.DockerUp)
	}
	if len(lifecycle) > 0 {
		if hasTop {
			m.Separator()
		}
		for _, action := range lifecycle {
			if m.Item(action.Label() + "…").Icon(dockerActionMenuIcon(action)).Chosen() {
				a.planDockerCompose(g.compose, action)
			}
		}
	}
	if len(destructive) > 0 {
		if hasTop || len(lifecycle) > 0 {
			m.Separator()
		}
		for _, action := range destructive {
			if dangerItem(m.Item(action.Label() + "…").Icon(dockerActionMenuIcon(action))).Chosen() {
				a.planDockerCompose(g.compose, action)
			}
		}
	}
}

func (a *App) planDockerCompose(project docker.ComposeProject, action ops.DockerAction) {
	if !a.canPlanDocker() || a.engine.containers.planning {
		return
	}
	name := a.router.Query("context")
	if a.router.Path() != dockerEnginePage {
		st, _ := a.toolState("docker")
		if st.Docker == nil || !a.dockerAnswers() {
			return
		}
		name = st.Docker.Selected
	}
	target, issue := a.engineTarget(name)
	if issue != "" {
		return
	}
	runner := cmp.Or[run.Runner](a.Runner, run.Exec{})
	a.buildDockerPlan(false, func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
		return ops.PlanDockerCompose(context.Background(), runner, env, target, project, action)
	})
}

type composeUpUIState struct {
	openDir string
	openKey string
	drafts  map[string]*composeUpDraft
}

type composeUpDraft struct {
	build         bool
	forceRecreate bool
	removeOrphans bool
	pullAlways    bool
	profiles      map[string]bool
}

func (s *composeUpUIState) draftFor(key string) *composeUpDraft {
	if s.drafts == nil {
		s.drafts = map[string]*composeUpDraft{}
	}
	d := s.drafts[key]
	if d == nil {
		d = &composeUpDraft{profiles: map[string]bool{}}
		s.drafts[key] = d
	}
	if d.profiles == nil {
		d.profiles = map[string]bool{}
	}
	return d
}

func (d *composeUpDraft) options(availableProfiles []string) ops.ComposeUpOptions {
	var selected []string
	for _, prof := range availableProfiles {
		if d.profiles[prof] {
			selected = append(selected, prof)
		}
	}
	return ops.ComposeUpOptions{
		Build:         d.build,
		ForceRecreate: d.forceRecreate,
		RemoveOrphans: d.removeOrphans,
		PullAlways:    d.pullAlways,
		Profiles:      selected,
	}
}

func (d *composeUpDraft) reset() {
	d.build = false
	d.forceRecreate = false
	d.removeOrphans = false
	d.pullAlways = false
	clear(d.profiles)
}

func (a *App) planDockerComposeUp(project docker.ComposeProject, opts ops.ComposeUpOptions) {
	if !a.canPlanDocker() || a.engine.containers.planning {
		return
	}
	name := a.router.Query("context")
	if a.router.Path() != dockerEnginePage {
		st, _ := a.toolState("docker")
		if st.Docker == nil || !a.dockerAnswers() {
			return
		}
		name = st.Docker.Selected
	}
	target, issue := a.engineTarget(name)
	if issue != "" {
		return
	}
	runner := cmp.Or[run.Runner](a.Runner, run.Exec{})
	a.buildDockerPlan(false, func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
		return ops.PlanDockerComposeUp(context.Background(), runner, env, target, project, opts)
	})
}

func (a *App) buildDockerPlan(direct bool, build func(sysenv.Env, ops.Terminal) (ops.Plan, error)) {
	s := &a.engine.containers
	path, name, dir := a.router.Path(), a.router.Query("context"), a.router.Query("dir")
	s.planning = true
	revision := s.revision
	a.BuildPlan(build, func(p ops.Plan, err error) {
		if s.revision != revision {
			return
		}
		s.planning = false
		if a.router.Path() == path && a.router.Query("context") == name && a.router.Query("dir") == dir && a.canPlanDocker() {
			if direct {
				a.runDirectOrSay(p, err)
			} else {
				a.proposeOrSay(p, err)
			}
		}
	})
}

func (a *App) planDockerComposeService(project docker.ComposeProject, service string, action ops.DockerAction) {
	if !a.canPlanDocker() || a.engine.containers.planning {
		return
	}
	target, ok := a.selectedDockerTarget()
	if !ok {
		return
	}
	runner := cmp.Or[run.Runner](a.Runner, run.Exec{})
	a.buildDockerPlan(false, func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
		return ops.PlanDockerComposeService(context.Background(), runner, env, target, project, service, action)
	})
}

func (a *App) planDockerPortContainer(ct inventory.DockerPortContainer, action ops.DockerAction) {
	if !a.canPlanDocker() || a.engine.containers.planning || ct.ID == "" {
		return
	}
	target, ok := a.selectedDockerTarget()
	if !ok {
		return
	}
	item := docker.Container{
		ID:    ct.ID,
		Name:  ct.Name,
		Image: ct.Image,
	}
	item.State.Status = ct.Status
	a.buildDockerPlan(false, func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
		return ops.PlanDockerContainers(target, env, []docker.Container{item}, action)
	})
}

func isCompletedExitZero(ct inventory.DockerPortContainer) bool {
	return ct.Status == "exited" && strings.HasPrefix(ct.StatusText, "Exited (0)")
}

func (a *App) projectDockerCard(c *ui.Context, p projects.Project) {
	stacks := composeProjects(p)
	if len(stacks) == 0 {
		return
	}
	t := c.Theme()
	pal := Colors(t)
	answers := a.dockerAnswers()
	canPlan := a.canPlanDocker() && answers
	composeCts := a.projectAllComposeContainers(p)
	var overrides []string
	for _, f := range p.Files {
		if projects.IsComposeOverride(f) {
			overrides = append(overrides, f)
		}
	}
	var engineLabel string
	if st, ok := a.toolState("docker"); ok && st.Docker != nil && st.Docker.Selected != "" {
		engineLabel = st.Docker.Selected
	}
	openDockerTarget := "/tools/docker"
	if answers && engineLabel != "" && a.dockerOpenable(engineLabel) {
		openDockerTarget = dockerEnginePath(engineLabel)
	}

	ui.Column(c.Key("project-docker-section")).Gap(6).Children(func() {
		ui.Row(c).Gap(8).Padding(0, 4).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, Icon("container")).Size(15, 15).Shrink(0).TextColor(pal.InfoText)
			ui.Text(c, locales.DockerComposeTitle()).FontSize(13.5).FontWeight(600).TextColor(t.Text).SingleLine().Shrink(0)
			if len(stacks) > 1 {
				ui.Text(c, strconv.Itoa(len(stacks))).Font(FontMono).FontSize(11).TextColor(pal.TextFaint).Shrink(0)
			}
			if engineLabel != "" {
				clipped(c, engineLabel).Font(FontMono).FontSize(11).TextColor(pal.TextFaint).Shrink(1)
			}
			ui.Box(c).Grow(1).MinWidth(0).Height(1)
			pageLinkAction(c, "project-compose-open-docker", locales.OpenInDocker(), func() {
				a.router.Push(openDockerTarget)
			})
		})
		ui.Column(c.Key("project-docker-card")).Radius(12).Clip().Background(t.Background).
			BorderWidth(1).BorderColor(pal.Divider).Children(func() {
			ui.Column(c).Margin(-1, 0, 0, 0).Children(func() {

				for i, stack := range stacks {
					fileName := filepath.Base(stack.Files)
					stackCts := composeStackContainers(composeCts, stack.Files, len(stacks) == 1 || i == 0)
					proj := resolvedComposeProject(stack, stackCts)
					runningCount := 0
					logTargets := make([]docker.LogTarget, 0, len(stackCts))
					for _, ct := range stackCts {
						if ct.Status == "" || ct.Status == "running" {
							runningCount++
						}
						if ct.ID != "" {
							logTargets = append(logTargets, docker.LogTarget{ID: ct.ID, Name: cmp.Or(ct.ComposeService, ct.Name)})
						}
					}
					var subParts []string
					if proj.Name != "" {
						subParts = append(subParts, proj.Name)
					}
					if i == 0 && len(overrides) > 0 && !projects.IsComposeOverride(fileName) {
						subParts = append(subParts, "+ "+strings.Join(overrides, ", "))
					}
					if !answers {
						subParts = append(subParts, locales.ProblemEngineDown("Docker"))
					}

					ui.Column(c.Key("project-compose-row:"+fileName)).BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).Children(func() {
						// Stack header bar
						ui.Row(c).Gap(10).Padding(9, 14).MinHeight(46).AlignItems(ui.Center).Background(t.Background).Children(func() {
							ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
								ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
									clipped(c, fileName).Font(FontMono).FontSize(13).FontWeight(600)
									if answers && len(stackCts) > 0 {
										countLabel := fmt.Sprintf("%d/%d", runningCount, len(stackCts))
										if runningCount > 0 {
											chip(c, t.Success, pal.SuccessSoft, pal.SuccessText, countLabel)
										} else {
											chip(c, pal.TextFaint, pal.Muted, t.TextMuted, countLabel)
										}
									}
								})
								if len(subParts) > 0 {
									clipped(c, strings.Join(subParts, " · ")).Font(FontMono).FontSize(11).TextColor(pal.TextFaint)
								}
							})

							stackRunning := answers && runningCount > 0
							if a.composeUp.openDir != p.Dir {
								a.composeUp.openDir = p.Dir
								a.composeUp.openKey = ""
							}
							_, stackProfiles := p.ComposeForFile(fileName)
							ui.Row(c).Gap(6).AlignItems(ui.Center).Shrink(0).Children(func() {
								if canPlan {
									if stackRunning {
										ui.Button(c.Key("project-compose-stop:"+fileName), "").Height(28).Padding(0, 10).
											Label(ops.DockerStop.Label() + "…").OnClick(func() {
											a.planDockerCompose(proj, ops.DockerStop)
										}).Children(func() {
											ui.Icon(c, Icon("square")).Size(11, 11).TextColor(t.TextMuted)
											ui.Text(c, ops.DockerStop.Label()).FontSize(12).SingleLine()
										})
									}
									a.composeUpSplitButton(c, p.Dir, fileName, proj, stackRunning, stackProfiles)
								}
								moreBtn := ui.Button(c.Key("project-compose-more:"+fileName), "").Size(28, 28).Padding(0).
									Label(locales.MoreActions()).Tooltip(locales.MoreActions())
								moreBtn.Children(func() {
									ui.Icon(c, Icon("ellipsis")).Size(14, 14).TextColor(t.TextMuted)
								})
								rowMenu(c, moreBtn, func(m *ui.Menu) {
									hasTop := false
									if canPlan {
										hasTop = true
										if m.Item(ops.DockerPull.Label() + "…").Icon(menuIcon("download")).Chosen() {
											a.planDockerCompose(proj, ops.DockerPull)
										}
										if m.Item(ops.DockerRebuildNoCache.Label() + "…").Icon(menuIcon("refresh-cw")).Chosen() {
											a.planDockerCompose(proj, ops.DockerRebuildNoCache)
										}
										if m.Item(ops.DockerRecreate.Label() + "…").Icon(menuIcon("layers")).Chosen() {
											a.planDockerCompose(proj, ops.DockerRecreate)
										}
									}
									if len(logTargets) > 0 && a.StreamDockerLogs != nil {
										hasTop = true
										if m.Item(locales.ProjectScriptsLogs()).Icon(menuIcon("scroll-text")).Chosen() {
											a.openProjectLogs(p.Dir, fileName, logTargets, true)
										}
									}
									if a.canOpenFile() {
										if hasTop {
											m.Separator()
										}
										hasTop = true
										filePath := stack.Files
										if m.Item(locales.OpenInEditor() + " (" + fileName + ")").Icon(menuIcon("external-link")).Chosen() {
											a.openFile(c, filePath)
										}
									}
									if canPlan && answers {
										if hasTop {
											m.Separator()
										}
										if dangerItem(m.Item(ops.DockerDown.Label() + "…").Icon(menuIcon("trash-2"))).Chosen() {
											a.planDockerCompose(proj, ops.DockerDown)
										}
										if dangerItem(m.Item(ops.DockerDownVolumes.Label() + "…").Icon(menuIcon("trash-2"))).Chosen() {
											a.planDockerCompose(proj, ops.DockerDownVolumes)
										}
									}
								})
							})
						})

						// Container rows table inside the stack
						if answers && len(stackCts) > 0 {
							cols := a.projectComposeTableCols(c, canPlan)
							ui.Row(c.Key("project-compose-head:"+fileName)).Gap(12).Padding(6, 14).Background(t.Background).
								BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).AlignItems(ui.Center).Children(func() {
								ui.Text(c, locales.KubeClusterName()).Grow(1).MinWidth(0).FontSize(11).TextColor(pal.TextFaint).SingleLine()
								ui.Text(c, locales.KubeClusterStatus()).Width(cols.statusW).Shrink(0).FontSize(11).TextColor(pal.TextFaint).SingleLine()
								ui.Text(c, locales.PortsColPort()).Width(cols.portsW).Shrink(0).FontSize(11).TextColor(pal.TextFaint).SingleLine()
								ui.Text(c, locales.SearchActions()).Width(cols.actionsW).Shrink(0).TextAlign(ui.End).FontSize(11).TextColor(pal.TextFaint).SingleLine()
							})
							for j, container := range stackCts {
								ct := container
								a.projectComposeContainerRow(c, p, proj, ct, j, canPlan, cols)
							}
						}
					})
				}
			})
		})
	})
}

func (a *App) composeUpSplitButton(c *ui.Context, projectDir, fileName string, proj docker.ComposeProject, stackRunning bool, profiles []string) {
	t := c.Theme()
	pal := Colors(t)
	stackKey := projectDir + "\x00" + fileName
	open := a.composeUp.openKey == stackKey

	toggleOpen := func() {
		if a.composeUp.openKey == stackKey {
			a.composeUp.openKey = ""
		} else {
			a.composeUp.openDir = projectDir
			a.composeUp.openKey = stackKey
		}
	}

	split := ui.Row(c.Key("project-compose-split:" + fileName)).Height(controlHeight).Radius(8).Clip().AlignItems(ui.Center).Shrink(0)
	if !stackRunning {
		white := t.AccentText
		hoverBg := t.AccentHover
		split.Children(func() {
			mainBtn := ui.ButtonBase(c.Key("project-compose-up:"+fileName)).Height(controlHeight).Padding(0, 10).Gap(6).
				AlignItems(ui.Center).Label(ops.DockerUp.Label() + "…").Tooltip("docker compose up -d").
				OnClick(func() {
					a.composeUp.openKey = ""
					a.planDockerCompose(proj, ops.DockerUp)
				})
			bg := Accent
			if mainBtn.Hovered() {
				bg = hoverBg
			}
			mainBtn.Background(bg).Children(func() {
				ui.Icon(c, Icon("play")).Size(11, 11).TextColor(white)
				ui.Text(c, ops.DockerUp.Label()).FontSize(baseControlFontSize).FontWeight(500).TextColor(white).SingleLine()
			})

			ui.Box(c).Width(1).Height(28).Background(ui.RGBA(255, 255, 255, 0.28))

			caretBtn := ui.ButtonBase(c.Key("project-compose-up-opts:"+fileName)).Size(26, 28).Center().
				Label(locales.DockerComposeUpOptions()).Tooltip(locales.DockerComposeUpOptions()).
				OnClick(toggleOpen)
			caretBg := Accent
			if open || caretBtn.Hovered() {
				caretBg = hoverBg
			}
			caretBtn.Background(caretBg).Children(func() {
				ui.Icon(c, Icon("chevron-down")).Size(12, 12).TextColor(white)
			})
		})
	} else {
		split.Border(1, pal.ControlBorder).Background(t.Background).Children(func() {
			mainBtn := ui.ButtonBase(c.Key("project-compose-build:"+fileName)).Height(26).Padding(0, 10).Gap(6).
				AlignItems(ui.Center).Label(ops.DockerUpBuild.Label() + "…").Tooltip("docker compose up -d --build").
				OnClick(func() {
					a.composeUp.openKey = ""
					a.planDockerCompose(proj, ops.DockerUpBuild)
				})
			if mainBtn.Hovered() {
				mainBtn.Background(pal.Subtle)
			}
			mainBtn.Children(func() {
				ui.Icon(c, Icon("refresh-cw")).Size(12, 12).TextColor(t.TextMuted)
				ui.Text(c, ops.DockerUpBuild.Label()).FontSize(12).TextColor(t.Text).SingleLine()
			})

			ui.Box(c).Width(1).Height(26).Background(pal.ControlBorder)

			caretBtn := ui.ButtonBase(c.Key("project-compose-up-opts:"+fileName)).Size(26, 26).Center().
				Label(locales.DockerComposeUpOptions()).Tooltip(locales.DockerComposeUpOptions()).
				OnClick(toggleOpen)
			if open || caretBtn.Hovered() {
				caretBtn.Background(pal.Subtle)
			}
			caretBtn.Children(func() {
				ui.Icon(c, Icon("chevron-down")).Size(12, 12).TextColor(t.TextMuted)
			})
		})
	}

	if open {
		popOpen := true
		styledPopover(c.Key("project-compose-opts-pop:"+fileName), split, &popOpen, func() {
			a.composeUpOptionsPopover(c, stackKey, proj, profiles)
		})
		if !popOpen {
			a.composeUp.openKey = ""
		}
	}
}

func (a *App) composeUpOptionsPopover(c *ui.Context, stackKey string, proj docker.ComposeProject, profiles []string) {
	t := c.Theme()
	pal := Colors(t)
	draft := a.composeUp.draftFor(stackKey)
	opts := draft.options(profiles)

	ui.Column(c.Key("compose-up-options")).Width(356).Padding(12).Gap(10).Children(func() {
		ui.Text(c, locales.DockerComposeUpFlags()).FontSize(11).FontWeight(600).TextColor(pal.TextFaint).SingleLine()
		ui.Column(c).Gap(6).Children(func() {
			composeUpFlagRow(c, "opt-build", &draft.build, locales.DockerComposeUpFlagBuild(), "--build")
			composeUpFlagRow(c, "opt-recreate", &draft.forceRecreate, locales.DockerComposeUpFlagForceRecreate(), "--force-recreate")
			composeUpFlagRow(c, "opt-orphans", &draft.removeOrphans, locales.DockerComposeUpFlagRemoveOrphans(), "--remove-orphans")
			composeUpFlagRow(c, "opt-pull", &draft.pullAlways, locales.DockerComposeUpFlagPullAlways(), "--pull always")
		})

		if len(profiles) > 0 {
			ui.Column(c).Gap(8).Padding(8, 0, 0, 0).BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).Children(func() {
				ui.Text(c, locales.DockerComposeUpProfiles()).FontSize(11).FontWeight(600).TextColor(pal.TextFaint).SingleLine()
				ui.Row(c).Gap(6).Wrap().Children(func() {
					for _, prof := range profiles {
						name := prof
						active := draft.profiles[name]
						chipBtn := ui.ButtonBase(c.Key("opt-profile:"+name)).Height(24).Padding(0, 9).Radius(6).
							AlignItems(ui.Center).Label(name).OnClick(func() {
							if draft.profiles[name] {
								delete(draft.profiles, name)
							} else {
								draft.profiles[name] = true
							}
						})
						if active {
							chipBtn.Background(pal.AccentSoft).Border(1, Accent.Alpha(0.45))
						} else if chipBtn.Hovered() {
							chipBtn.Background(pal.Muted).Border(1, pal.ControlBorder)
						} else {
							chipBtn.Background(pal.Subtle).Border(1, pal.ControlBorder)
						}
						chipBtn.Children(func() {
							ink := t.TextMuted
							if active {
								ink = pal.AccentInk
							}
							ui.Text(c, name).Font(FontMono).FontSize(11.5).FontWeight(500).TextColor(ink).SingleLine()
						})
					}
				})
			})
		}

		ui.Box(c.Key("opt-preview")).FillWidth().Radius(6).Padding(8, 10).Background(pal.Subtle).Border(1, pal.Line).Children(func() {
			ui.Text(c, opts.PreviewCommand()).Font(FontMono).FontSize(11).TextColor(pal.MonoText).Wrap()
		})

		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Button(c.Key("opt-reset"), locales.DockerComposeUpReset()).Height(28).
				Disabled(opts.Empty()).OnClick(draft.reset)
			ui.Box(c).Grow(1)
			ui.PrimaryButton(c.Key("opt-review"), locales.DockerImageReview()).Height(28).OnClick(func() {
				a.composeUp.openKey = ""
				a.planDockerComposeUp(proj, opts)
			})
		})
	})
}

func composeUpFlagRow(c *ui.Context, key string, checked *bool, label, flag string) {
	pal := Colors(c.Theme())
	ui.Row(c.Key(key + "-row")).Gap(8).AlignItems(ui.Center).MinHeight(24).Children(func() {
		ui.Checkbox(c.Key(key), checked, label).Grow(1).MinWidth(0)
		ui.Text(c, flag).Font(FontMono).FontSize(11).TextColor(pal.TextFaint).SingleLine().Shrink(0)
	})
}

type projectComposeCols struct {
	statusW  float32
	portsW   float32
	actionsW float32
	hasLogs  bool
	hasExec  bool
	hasPlan  bool
}

func (a *App) projectComposeTableCols(c *ui.Context, canPlan bool) projectComposeCols {
	hasLogs := a.StreamDockerLogs != nil || a.canOpenDockerContainer()
	hasExec := a.StartDockerExec != nil
	slots := 1 // ellipsis menu slot is always present
	if hasExec {
		slots++
	}
	if hasLogs {
		slots++
	}
	if canPlan {
		slots += 2 // restart + start/stop
	}
	const slotSize = float32(rowControlHeight)
	const slotGap = float32(2)
	actionsW := float32(slots)*slotSize + float32(max(0, slots-1))*slotGap
	if actionsW < 64 {
		actionsW = 64
	}
	statusW := float32(132)
	portsW := float32(132)
	if narrow(c) {
		statusW = 114
		portsW = 98
	}
	return projectComposeCols{
		statusW:  statusW,
		portsW:   portsW,
		actionsW: actionsW,
		hasLogs:  hasLogs,
		hasExec:  hasExec,
		hasPlan:  canPlan,
	}
}

// resolvedComposeProject enriches a file-derived ComposeProject with live
// container labels (project name and config files) so stacks started by an IDE
// or with a custom COMPOSE_PROJECT_NAME / override files stop and rebuild cleanly.
func resolvedComposeProject(proj docker.ComposeProject, stackCts []inventory.DockerPortContainer) docker.ComposeProject {
	var liveName, liveDir, liveFiles string
	for _, ct := range stackCts {
		if ct.ComposeProject == "" {
			continue
		}
		if liveName == "" {
			liveName = ct.ComposeProject
			liveDir = ct.ComposeDir
			liveFiles = ct.ComposeFiles
			continue
		}
		if ct.ComposeProject != liveName {
			return proj
		}
	}
	if liveName == "" {
		return proj
	}
	proj.Name = liveName
	if liveDir != "" && filepath.IsAbs(liveDir) {
		proj.Dir = liveDir
	}
	if liveFiles != "" {
		allAbs := true
		for f := range strings.SplitSeq(liveFiles, ",") {
			if !filepath.IsAbs(strings.TrimSpace(f)) {
				allAbs = false
				break
			}
		}
		if allAbs {
			proj.Files = liveFiles
		}
	}
	return proj
}

func (a *App) projectComposeContainerRow(c *ui.Context, p projects.Project, proj docker.ComposeProject, ct inventory.DockerPortContainer, idx int, canPlan bool, cols projectComposeCols) {
	t := c.Theme()
	pal := Colors(t)

	displayName := cmp.Or(ct.ComposeService, ct.Name, ct.Image)
	rowKey := fmt.Sprintf("compose-ct-%d-%s", idx, displayName)
	running := ct.Status == "" || ct.Status == "running"

	dotColor, chipBg, chipFg := pal.TextFaint, pal.Muted, t.TextMuted
	statusLabel := ct.Status
	switch {
	case running:
		dotColor, chipBg, chipFg = t.Success, pal.SuccessSoft, pal.SuccessText
		statusLabel = locales.DockerContainerRunning()
	case isCompletedExitZero(ct):
		dotColor, chipBg, chipFg = pal.TextFaint, pal.Muted, t.TextMuted
		statusLabel = locales.DockerContainerCompleted()
	case ct.Status == "restarting":
		dotColor, chipBg, chipFg = t.Warning, pal.WarningSoft, pal.WarningText
		statusLabel = locales.DockerContainerRestartingLabel()
	case ct.Status == "paused":
		dotColor, chipBg, chipFg = t.Warning, pal.WarningSoft, pal.WarningText
		statusLabel = locales.DockerContainerPaused()
	case ct.Status == "exited" || ct.Status == "dead":
		dotColor, chipBg, chipFg = t.Danger, pal.DangerSoft, pal.DangerText
		statusLabel = locales.DockerContainerStopped()
		if code, ok := dockerExitCode(ct.StatusText); ok && code != 0 {
			statusLabel = fmt.Sprintf("%s (%d)", statusLabel, code)
		}
	case ct.Status == "created":
		dotColor, chipBg, chipFg = pal.TextFaint, pal.Muted, t.TextMuted
		statusLabel = locales.DockerContainerCreated()
	}

	openLogs := func() {
		if ct.ID == "" {
			return
		}
		if a.StreamDockerLogs != nil {
			a.openProjectLogs(p.Dir, displayName, []docker.LogTarget{{ID: ct.ID, Name: displayName}}, false)
		} else if a.canOpenDockerContainer() {
			a.openDockerContainer(ct.ID, ct.Name)
		}
	}

	menu := func(m *ui.Menu) {
		hasTop := false
		if ct.ID != "" && cols.hasLogs {
			hasTop = true
			if m.Item(locales.ProjectScriptsLogs()).Icon(menuIcon("scroll-text")).Chosen() {
				openLogs()
			}
		}
		if running && ct.ID != "" && a.StartDockerExec != nil {
			hasTop = true
			if m.Item(locales.KubeShellAction()).Icon(menuIcon("terminal")).Chosen() {
				a.projectOpenDockerTerminal(p.Dir, ct.ID, displayName)
			}
		}
		if canPlan && ct.ID != "" {
			if hasTop {
				m.Separator()
			}
			hasTop = true
			if running {
				if m.Item(ops.DockerRestart.Label() + "…").Icon(menuIcon("refresh-cw")).Chosen() {
					a.planDockerPortContainer(ct, ops.DockerRestart)
				}
				if m.Item(ops.DockerStop.Label() + "…").Icon(menuIcon("square")).Chosen() {
					a.planDockerPortContainer(ct, ops.DockerStop)
				}
			} else {
				if m.Item(ops.DockerStart.Label() + "…").Icon(menuIcon("play")).Chosen() {
					a.planDockerPortContainer(ct, ops.DockerStart)
				}
			}
		}
		if canPlan && ct.ComposeService != "" {
			if hasTop {
				m.Separator()
			}
			hasTop = true
			svc := ct.ComposeService
			if m.Item(ops.DockerUpBuild.Label() + "…").Icon(menuIcon("refresh-cw")).Chosen() {
				a.planDockerComposeService(proj, svc, ops.DockerUpBuild)
			}
			if m.Item(ops.DockerRebuildNoCache.Label() + "…").Icon(menuIcon("refresh-cw")).Chosen() {
				a.planDockerComposeService(proj, svc, ops.DockerRebuildNoCache)
			}
			if m.Item(ops.DockerRecreate.Label() + "…").Icon(menuIcon("layers")).Chosen() {
				a.planDockerComposeService(proj, svc, ops.DockerRecreate)
			}
		}
		if ct.ID != "" && a.canOpenDockerContainer() {
			if hasTop {
				m.Separator()
			}
			hasTop = true
			if m.Item(locales.OpenInDocker()).Icon(menuIcon("arrow-up-right")).Chosen() {
				a.openDockerContainer(ct.ID, ct.Name)
			}
		}
		if canPlan && ct.ID != "" {
			if hasTop {
				m.Separator()
			}
			if dangerItem(m.Item(locales.DockerContainerRemove() + "…").Icon(menuIcon("trash-2"))).Chosen() {
				a.planDockerPortContainer(ct, ops.DockerRemove)
			}
		}
	}

	canOpenLogs := ct.ID != "" && cols.hasLogs
	row := ui.Row(c.Key(rowKey)).Gap(12).Padding(8, 14).MinHeight(50).AlignItems(ui.Center).
		BorderWidth(1, 0, 0, 0).BorderColor(pal.Line)
	if ct.ID != "" || ct.ComposeService != "" {
		contextMenu(c, row, menu)
	}
	rowBg := t.Background
	if row.Hovered() {
		rowBg = pal.RowHover
	}
	row.Background(row.AnimateColor("bg", rowBg, ui.Animation{Duration: 120 * time.Millisecond}))
	row.Children(func() {
		renderIdentityAndStatus := func() {
			// Column 1: Technology tile + Service name + compact image ref
			ui.Row(c).Grow(1).MinWidth(0).Gap(10).AlignItems(ui.Center).Children(func() {
				dockerTechTileForService(c, ct.Image, ct.ComposeService, 28, nil)
				shortImg := shortDockerImage(ct.Image)
				ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
					nameEl := clipped(c, displayName).Font(FontMono).FontSize(12.5).FontWeight(600)
					if ct.Name != "" && ct.Name != displayName {
						nameEl.Tooltip(ct.Name)
					} else {
						tipIfTruncated(nameEl, displayName)
					}
					if shortImg != "" {
						imgEl := clipped(c, shortImg).Font(FontMono).FontSize(11).TextColor(pal.TextFaint)
						if ct.Image != "" && ct.Image != shortImg {
							imgEl.Tooltip(ct.Image)
						} else {
							tipIfTruncated(imgEl, shortImg)
						}
					}
				})
			})

			// Column 2: Fixed-width Status pill
			ui.Row(c).Width(cols.statusW).Shrink(0).AlignItems(ui.Center).Children(func() {
				statusEl := chip(c, dotColor, chipBg, chipFg, statusLabel)
				if ct.StatusText != "" {
					statusEl.Tooltip(ct.StatusText)
				}
			})
		}
		if canOpenLogs {
			ui.ButtonBase(c.Key(rowKey + ":open")).Row().Grow(1).MinWidth(0).Gap(12).AlignItems(ui.Center).
				Label(displayName).OnClick(openLogs).Children(renderIdentityAndStatus)
		} else {
			ui.Row(c).Grow(1).MinWidth(0).Gap(12).AlignItems(ui.Center).Children(renderIdentityAndStatus)
		}

		// Column 3: Fixed-width Ports column (HTTP ports are clickable)
		ui.Row(c).Width(cols.portsW).Shrink(0).Gap(4).AlignItems(ui.Center).Children(func() {
			if len(ct.Ports) == 0 {
				ui.Text(c, "—").Font(FontMono).FontSize(11.5).TextColor(pal.TextFaint).SingleLine()
				return
			}
			for _, port := range ct.Ports[:min(len(ct.Ports), 2)] {
				pt := port
				if !inventory.IsNonHTTPPort(pt) && running {
					u := listenerURL(pt)
					pb := ui.ButtonBase(c.Key(rowKey+":port:"+pt)).Height(22).Padding(0, 7).Radius(5).
						AlignItems(ui.Center).Background(pal.Subtle).BorderWidth(1).BorderColor(pal.Line).
						Label(":" + pt).Tooltip(locales.PortsOpenBrowser() + " (" + u + ")").
						OnClick(func() {
							c.OpenURL(u)
						})
					if pb.Hovered() {
						pb.Background(pal.Muted).BorderColor(pal.ControlBorder)
					}
					pb.Children(func() {
						ui.Text(c, ":"+pt).Font(FontMono).FontSize(11).TextColor(pal.InfoText).SingleLine()
					})
				} else {
					ui.Text(c, ":"+pt).Font(FontMono).FontSize(11).TextColor(t.TextMuted).
						Padding(2, 6).Radius(5).Background(pal.Subtle).BorderWidth(1).BorderColor(pal.Line).SingleLine()
				}
			}
			if len(ct.Ports) > 2 {
				ui.Text(c, fmt.Sprintf("+%d", len(ct.Ports)-2)).Font(FontMono).FontSize(10.5).TextColor(pal.TextFaint).
					SingleLine().Tooltip(strings.Join(ct.Ports, ", "))
			}
		})

		// Column 4: Fixed-slot Row Actions (Terminal, Logs, Restart, Power, More)
		ui.Row(c).Width(cols.actionsW).Shrink(0).Gap(2).AlignItems(ui.Center).Justify(ui.End).Children(func() {
			if cols.hasExec {
				if running && ct.ID != "" {
					iconButton(c.Key(rowKey+":exec"), "terminal", locales.KubeShellAction()).OnClick(func() {
						a.projectOpenDockerTerminal(p.Dir, ct.ID, displayName)
					})
				} else {
					disabledIconButton(c.Key(rowKey+":exec"), "terminal", locales.KubeShellAction())
				}
			}
			if cols.hasLogs {
				if ct.ID != "" {
					iconButton(c.Key(rowKey+":logs"), "scroll-text", locales.ProjectScriptsLogs()).OnClick(openLogs)
				} else {
					disabledIconButton(c.Key(rowKey+":logs"), "scroll-text", locales.ProjectScriptsLogs())
				}
			}
			if cols.hasPlan {
				if running && ct.ID != "" {
					iconButton(c.Key(rowKey+":restart"), "refresh-cw", ops.DockerRestart.Label()+"…").OnClick(func() {
						a.planDockerPortContainer(ct, ops.DockerRestart)
					})
					iconButton(c.Key(rowKey+":power"), "square", ops.DockerStop.Label()+"…").OnClick(func() {
						a.planDockerPortContainer(ct, ops.DockerStop)
					})
				} else if ct.ID != "" {
					disabledIconButton(c.Key(rowKey+":restart"), "refresh-cw", ops.DockerRestart.Label()+"…")
					iconButton(c.Key(rowKey+":power"), "play", ops.DockerStart.Label()+"…").OnClick(func() {
						a.planDockerPortContainer(ct, ops.DockerStart)
					})
				} else {
					disabledIconButton(c.Key(rowKey+":restart"), "refresh-cw", ops.DockerRestart.Label()+"…")
					disabledIconButton(c.Key(rowKey+":power"), "play", ops.DockerStart.Label()+"…")
				}
			}
			if ct.ID != "" || ct.ComposeService != "" {
				moreBtn := iconButton(c.Key(rowKey+":more"), "ellipsis", locales.MoreActions())
				rowMenu(c, moreBtn, menu)
			} else {
				disabledIconButton(c.Key(rowKey+":more"), "ellipsis", locales.MoreActions())
			}
		})
	})
}

func composeStackContainers(cts []inventory.DockerPortContainer, stackFile string, isDefault bool) []inventory.DockerPortContainer {
	if len(cts) == 0 {
		return nil
	}
	wantPath := filepath.ToSlash(filepath.Clean(stackFile))
	wantBase := filepath.Base(wantPath)
	var out []inventory.DockerPortContainer
	for _, ct := range cts {
		if ct.ComposeFiles == "" {
			if isDefault {
				out = append(out, ct)
			}
			continue
		}
		for part := range strings.SplitSeq(ct.ComposeFiles, ",") {
			trimmed := strings.TrimSpace(part)
			if trimmed == "" {
				continue
			}
			p := filepath.ToSlash(filepath.Clean(trimmed))
			if p == wantPath || filepath.Base(p) == wantBase {
				out = append(out, ct)
				break
			}
		}
	}
	return out
}
