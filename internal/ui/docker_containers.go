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

	"github.com/egoist/mygo/style"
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
		a.NotifyDocker()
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

func (a *App) dockerContainersView() {
	s := &a.engine.containers
	s.bulk.onChange = a.NotifyDocker
	filterSig := boundSignal(func() int {
		a.readDocker()
		return s.filter
	}, func(v int) {
		s.filter = v
		a.NotifyDocker()
	})
	querySig := boundSignal(func() string {
		a.readDocker()
		return s.query
	}, func(v string) {
		s.query = v
		a.NotifyDocker()
	})
	loadedMemo := ui.NewMemo(func() bool {
		a.readDocker()
		return s.loaded
	})
	detailIDMemo := ui.NewMemo(func() string {
		a.readDocker()
		item, ok := s.selectedContainer()
		if !ok {
			return ""
		}
		return item.ID
	})

	computeFiltered := func() (groups []dockerGroup, ids []string, running int) {
		groups = a.dockerGroups(s.items, s.filter, strings.ToLower(strings.TrimSpace(s.query)))
		for i := range groups {
			sortDockerContainers(s.sort, groups[i].items)
		}
		for _, g := range groups {
			ids = append(ids, dockerContainerIDs(g.items)...)
			for _, item := range g.items {
				if item.Active() {
					running++
				}
			}
		}
		return
	}

	ui.DynamicOn(loadedMemo.Get, func(loaded bool) {
		if !loaded {
			ui.DynamicOn(func() string {
				a.readDocker()
				if s.err != nil {
					return s.err.Error()
				}
				return ""
			}, func(errMsg string) {
				if errMsg != "" {
					warningRow(errMsg)
				} else if a.WatchDockerContainers != nil {
					tableSkeleton(locales.DockerContainersReading())
				}
			})
			return
		}

		ui.DynamicOn(func() string {
			a.readDocker()
			if s.err != nil {
				return s.err.Error()
			}
			return ""
		}, func(errMsg string) {
			if errMsg != "" {
				warningRow(locales.KubeClusterStale(errMsg))
			}
		})
		ui.Show(func() bool {
			a.readDocker()
			return s.statsErr != nil
		}, func() {
			infoBanner(locales.DockerStatsUnavailable(), nil)
		})

		ui.Row().Style(style.Gap(10), style.Align(style.Center), style.NoShrink(true)).Children(func() {
			ui.DynamicOn(func() [4]int {
				a.readDocker()
				var counts [4]int
				for _, item := range s.items {
					for tab := range counts {
						if showDockerContainer(item, tab, "") {
							counts[tab]++
						}
					}
				}
				return counts
			}, func(counts [4]int) {
				segments("docker-filter", filterSig, []segment{
					{locales.TabAll(), strconv.Itoa(counts[dockerAll])},
					{locales.KubePodsTrouble(), strconv.Itoa(counts[dockerProblems])},
					{locales.DockerContainersRunning(), strconv.Itoa(counts[dockerRunning])},
					{locales.DockerContainersStopped(), strconv.Itoa(counts[dockerStopped])},
				})
			})
			ui.Box().Style(style.Grow(1))
			ui.SearchField(querySig).Placeholder(locales.DockerContainerSearch()).Key("docker-search").Label(locales.DockerContainerSearch()).Style(style.Height(controlHeight), style.Width(270), style.MinWidth(110), style.Shrink(1))
		})

		tracksAndCols := func(compact, isNarrow bool) ([]style.Track, []sortColumn) {
			if compact {
				return []style.Track{style.Fixed(18), style.Fr(1), style.Fixed(22), style.Fixed(50)}, []sortColumn{
					sortCol(locales.KubeClusterName(), "name"),
					{},
					{},
				}
			}
			return dockerContainerTracks(isNarrow), []sortColumn{
				sortCol(locales.KubeClusterName(), "name"),
				sortCol(locales.KubeClusterStatus(), "status"),
				sortCol(locales.PortsTitle(), "ports"),
				sortColRight(locales.DockerUptime(), "uptime"),
				sortColRight("CPU", "cpu"),
				sortColRight(locales.KubeMetricsMemory(), "memory"),
				{},
			}
		}

		type headKey struct {
			compact bool
			narrow  bool
			sort    tableSort
			idsKey  string
		}
		type listLayoutKey struct {
			compact bool
			narrow  bool
		}
		type bulkKey struct {
			count  int
			canAct bool
			mask   uint16
		}

		workloadPanesReactive(func() {
			ui.DynamicOn(func() headKey {
				a.readDocker()
				a.readSnap()
				_, ids, _ := computeFiltered()
				return headKey{
					compact: detailIDMemo.Get() != "",
					narrow:  narrow(),
					sort:    s.sort,
					idsKey:  strings.Join(ids, "\x00"),
				}
			}, func(k headKey) {
				var ids []string
				if k.idsKey != "" {
					ids = strings.Split(k.idsKey, "\x00")
				}
				tracks, columns := tracksAndCols(k.compact, k.narrow)
				sortHead(tracks, func() {
					s.bulk.checkbox("docker-select-all", locales.KubeBulkSelectAll(), ids)
				}, &s.sort, a.NotifyDocker, columns...)
			})
		}, func() {
			ui.DynamicOn(func() listLayoutKey {
				return listLayoutKey{
					compact: detailIDMemo.Get() != "",
					narrow:  narrow(),
				}
			}, func(lk listLayoutKey) {
				tracks, _ := tracksAndCols(lk.compact, lk.narrow)
				ui.For(func() []string {
					a.readDocker()
					a.readSnap()
					groups, _, _ := computeFiltered()
					keys := make([]string, len(groups))
					for i, g := range groups {
						keys[i] = g.key
					}
					return keys
				}, func(k string) string { return k }, func(groupKey string) {
					a.dockerGroupRows(groupKey, tracks, lk.compact)
				})
			})
			ui.Show(func() bool {
				a.readDocker()
				a.readSnap()
				groups, _, _ := computeFiltered()
				return len(groups) == 0
			}, func() {
				ui.Text(locales.DockerContainersEmpty()).Style(style.FontSize(13), style.TextColor(style.Palette.TextMuted), style.Padding(12, 16))
			})
			ui.Show(func() bool {
				a.readDocker()
				s.bulk.signal().Get()
				return len(s.bulk.selected) > 0
			}, func() {
				ui.Box().Style(style.Height(56), style.NoShrink(true))
			})
		}, func() {
			ui.Row().Style(style.Gap(8), style.Padding(8, 14), style.Align(style.Center), style.Background(style.Palette.Background), style.NoShrink(true)).Children(func() {
				ui.Text(func() string {
					a.readDocker()
					a.readSnap()
					_, ids, running := computeFiltered()
					return locales.DockerContainersCount(len(ids), running)
				}).Style(style.FontSize(11.5), style.TextColor(style.Palette.TextMuted), style.Grow(1), style.MinWidth(0))
				ui.Show(func() bool {
					a.readDocker()
					a.readSnap()
					_, ids, _ := computeFiltered()
					return len(ids) > 0
				}, func() {
					ui.Button(func() string {
						a.readDocker()
						a.readSnap()
						groups, _, _ := computeFiltered()
						if slices.ContainsFunc(groups, func(g dockerGroup) bool { return len(g.items) > 0 && !s.groupOpen(g) }) {
							return locales.DockerExpandAll()
						}
						return locales.DockerCollapseAll()
					}).Key("expand-all").Style(style.Height(24), style.NoShrink(true)).OnClick(func() {
						groups, _, _ := computeFiltered()
						expand := slices.ContainsFunc(groups, func(g dockerGroup) bool { return len(g.items) > 0 && !s.groupOpen(g) })
						for _, g := range groups {
							s.setGroup(g.key, expand)
						}
						a.NotifyDocker()
					})
				})
			})
		}, detailIDMemo.Get, func(uid string) {
			a.dockerDetails(uid)
		})

		ui.DynamicOn(func() bulkKey {
			a.readDocker()
			a.readOps()
			s.bulk.signal().Get()
			var selected []docker.Container
			for _, item := range s.items {
				if s.bulk.selected[item.ID] {
					selected = append(selected, item)
				}
			}
			if len(selected) == 0 {
				return bulkKey{}
			}
			var mask uint16
			for i, act := range dockerContainerActions {
				if slices.ContainsFunc(selected, act.Applies) {
					mask |= 1 << i
				}
				if !slices.ContainsFunc(selected, func(item docker.Container) bool { return !act.Applies(item) }) {
					mask |= 1 << (i + 6)
				}
			}
			return bulkKey{
				count:  len(selected),
				canAct: a.canActOnDockerContainers(),
				mask:   mask,
			}
		}, func(k bulkKey) {
			if k.count == 0 {
				return
			}
			a.dockerBulkBar(s)
		})
	})
}

func dockerContainerTracks(isNarrow bool) []style.Track {
	if isNarrow {
		return []style.Track{style.Fixed(18), style.Fr(1), style.Fixed(108), style.Fixed(64), style.Fixed(56), style.Fixed(44), style.Fixed(56), style.Fixed(130)}
	}
	return []style.Track{style.Fixed(18), style.Fr(1), style.Fixed(144), style.Fixed(100), style.Fixed(78), style.Fixed(54), style.Fixed(66), style.Fixed(158)}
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

func (a *App) dockerGroupRows(groupKey string, tracks []style.Track, compact bool) {
	s := &a.engine.containers
	peekGroup := func() (dockerGroup, bool) {
		groups := a.dockerGroups(s.items, s.filter, strings.ToLower(strings.TrimSpace(s.query)))
		for i := range groups {
			if groups[i].key == groupKey {
				sortDockerContainers(s.sort, groups[i].items)
				return groups[i], true
			}
		}
		return dockerGroup{}, false
	}
	currentGroup := func() (dockerGroup, bool) {
		a.readDocker()
		a.readSnap()
		return peekGroup()
	}

	type groupCheckboxKey struct {
		idsKey string
		name   string
	}
	type groupRowKey struct {
		hasItems bool
		name     string
		kind     string
		dir      string
		hasFiles bool
	}
	type groupStatusKey struct {
		allCount int
		problems int
		running  int
	}
	type groupActionsKey struct {
		hasFiles   bool
		hasName    bool
		hasDir     bool
		hasItems   bool
		hasAll     bool
		hasRunning bool
		canAct     bool
		isNarrow   bool
	}

	menu := func(m *ui.Menu) {
		if g, ok := peekGroup(); ok {
			a.dockerGroupMenu(m, g)
		}
	}

	ui.Column().Key("docker-group:" + groupKey).Children(func() {
		line := workloadSelectionRow(pal.Line).Key("docker-group-row:"+groupKey).Style(
			style.Background(style.Palette.Background),
			style.When(func() bool {
				g, ok := currentGroup()
				return ok && len(g.items) > 0
			}, style.Hover(style.Background(pal.RowHover))),
			colorFade,
		)
		line.Children(func() {
			ui.Column().Style(style.Width(18), style.NoShrink(true), style.Justify(style.Center)).Children(func() {
				ui.DynamicOn(func() groupCheckboxKey {
					g, ok := currentGroup()
					if !ok || len(g.items) == 0 {
						return groupCheckboxKey{}
					}
					return groupCheckboxKey{
						idsKey: strings.Join(dockerContainerIDs(g.items), "\x00"),
						name:   g.name,
					}
				}, func(k groupCheckboxKey) {
					if k.idsKey == "" {
						return
					}
					s.bulk.checkbox("docker-select-group", locales.KubeBulkSelect(k.name), strings.Split(k.idsKey, "\x00"))
				})
			})
			ui.DynamicOn(func() groupRowKey {
				g, ok := currentGroup()
				if !ok {
					return groupRowKey{}
				}
				return groupRowKey{
					hasItems: len(g.items) > 0,
					name:     g.name,
					kind:     g.kind,
					dir:      g.dir,
					hasFiles: g.compose.Files != "",
				}
			}, func(k groupRowKey) {
				minH := float32(40)
				if !compact && k.dir != "" {
					minH = 48
				}
				pathClicked := false
				toggle := func() {
					if pathClicked {
						pathClicked = false
						return
					}
					if g, ok := peekGroup(); ok {
						s.setGroup(g.key, !s.groupOpen(g))
						a.NotifyDocker()
					}
				}
				var row ui.Element
				switch {
				case !k.hasItems && compact:
					row = resourceGrid(ui.Box().Key("toggle"), tracks[1:3]).Style(style.Grow(1), style.MinWidth(0), style.MinHeight(minH), style.Padding(6, 0))
				case !k.hasItems:
					row = ui.Row().Key("toggle").Style(style.Grow(1), style.MinWidth(0), style.MinHeight(minH), style.Padding(4, 0), style.Gap(8), style.Align(style.Center), style.Justify(style.Start))
				case compact:
					row = resourceGrid(ui.ButtonBase().Key("toggle"), tracks[1:3]).Style(style.Grow(1), style.MinWidth(0), style.MinHeight(minH), style.Padding(6, 0)).
						Label(k.name).OnClick(toggle)
				default:
					row = ui.ButtonBase().Key("toggle").Style(style.Grow(1), style.MinWidth(0), style.MinHeight(minH), style.Padding(4, 0), style.Gap(8), style.Align(style.Center), style.Justify(style.Start)).
						Label(k.name).OnClick(toggle)
				}
				contextMenu(row, menu)
				statusBadge := func() {
					ui.DynamicOn(func() groupStatusKey {
						g, ok := currentGroup()
						if !ok {
							return groupStatusKey{}
						}
						return groupStatusKey{
							allCount: len(g.all),
							problems: g.problems,
							running:  g.running,
						}
					}, func(sk groupStatusKey) {
						statusLabel, statusBg, statusFg, statusTip := locales.DockerContainersStopped(), pal.Muted, style.Palette.TextMuted, ""
						switch {
						case sk.allCount == 0:
							statusLabel, statusTip = locales.DockerComposeNotStarted(), locales.DockerComposeNotStartedTip()
						case sk.problems > 0:
							statusLabel, statusBg, statusFg = locales.DockerGroupProblems(sk.problems), pal.DangerSoft, pal.DangerText
						case sk.running > 0:
							statusLabel, statusBg, statusFg = locales.DockerGroupRunning(sk.running), pal.SuccessSoft, pal.SuccessText
						}
						if compact {
							a.compactStatus(statusLabel, statusBg, statusFg, nil)
							return
						}
						statusTag := aiTag(statusLabel, statusBg, statusFg).Style(style.NoShrink(true))
						if statusTip != "" {
							statusTag.Tooltip(statusTip)
						}
					})
				}
				row.Children(func() {
					chevron := func() {
						if !k.hasItems {
							ui.Box().Style(style.Width(14), style.Height(14), style.NoShrink(true))
							return
						}
						ui.Box().Style(
							style.Width(14), style.Height(14), style.NoShrink(true),
							style.Align(style.Center), style.Justify(style.Center),
							style.Rotate(func() float32 {
								if g, ok := currentGroup(); ok && s.groupOpen(g) && len(g.items) > 0 {
									return 90
								}
								return 0
							}),
							ui.Animate(&ui.Transition{Pose: true, Animation: ui.Animation{Duration: 160 * time.Millisecond}}),
						).Children(func() {
							ui.Icon(Icon("chevron-right")).Style(style.Width(14), style.Height(14), style.TextColor(pal.TextFaint))
						})
					}
					if compact {
						ui.Row().Style(style.Gap(8), style.Align(style.Center), style.MinWidth(0)).Children(func() {
							chevron()
							ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(1)).Children(func() {
								clipped(k.name).Style(style.FontSize(13), style.FontWeight(600))
								if k.kind != "" {
									clipped(k.kind).Style(style.FontSize(11), style.TextColor(pal.TextFaint))
								}
							})
						})
						statusBadge()
						return
					}
					chevron()
					ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
						ui.Row().Style(style.Gap(6), style.Align(style.Center), style.MinWidth(0)).Children(func() {
							if k.kind == "Compose" || k.hasFiles {
								ui.Icon(Icon("layers")).Style(style.Width(14), style.Height(14), style.NoShrink(true), style.TextColor(style.Palette.TextMuted)).Tooltip("Compose")
							} else if k.kind != "" {
								aiTag(k.kind, style.Palette.Background, style.Palette.TextMuted).Style(style.NoShrink(true), style.BorderWidth(1), style.BorderColor(pal.Line))
							}
							clipped(k.name).Style(style.FontSize(13), style.FontWeight(600), style.MinWidth(0))
							statusBadge()
						})
						if k.dir != "" {
							dir := k.dir
							link := ui.ButtonBase().Key("project-link").Style(
								style.AlignSelf(style.Start), style.MaxWidth(420), style.MinWidth(0),
								style.Padding(1, 4), style.Align(style.Center), style.Radius(4),
								style.TextColor(pal.TextFaint),
								style.Hover(style.Background(pal.Muted), style.TextColor(style.Palette.Text)),
							).Label(locales.OpenProject()).Tooltip(dir).
								OnClick(func() {
									pathClicked = true
									a.router.Push(projectPath(dir))
								})
							link.Children(func() {
								ui.Text(tilde(dir, a.Home)).Style(style.SingleLine(true), style.Font(FontMono), style.FontSize(11), style.MinWidth(0))
							})
						}
					})
				})
			})
			ui.Row().Style(style.Align(style.Center), style.Gap(2)).Children(func() {
				ui.DynamicOn(func() groupActionsKey {
					a.readOps()
					g, ok := currentGroup()
					if !ok {
						return groupActionsKey{}
					}
					return groupActionsKey{
						hasFiles:   g.compose.Files != "",
						hasName:    g.compose.Name != "",
						hasDir:     g.dir != "",
						hasItems:   len(g.items) > 0,
						hasAll:     len(g.all) > 0,
						hasRunning: g.running > 0,
						canAct:     a.canActOnDockerContainers(),
						isNarrow:   narrow(),
					}
				}, func(ak groupActionsKey) {
					if !ak.hasFiles {
						return
					}
					upAction := ops.DockerUp
					if ak.hasName && !ak.hasDir {
						upAction = ops.DockerStart
					}
					planCompose := func(action ops.DockerAction) {
						if g, ok := peekGroup(); ok {
							a.planDockerCompose(g.compose, action)
						}
					}
					if compact {
						if ak.hasRunning {
							if ak.canAct {
								iconButton("square", ops.DockerStop.Label()+"…").
									OnClick(func() { planCompose(ops.DockerStop) })
							} else {
								disabledIconButton("square", ops.DockerStop.Label()+"…")
							}
						} else if ak.canAct {
							iconButton("play", upAction.Label()+"…").
								OnClick(func() { planCompose(upAction) })
						} else {
							disabledIconButton("play", upAction.Label()+"…")
						}
					} else {
						// Canonical order aligned with container rows: Pull (wide), Logs, Power (▶/■), More, Remove (far right).
						if !ak.isNarrow {
							if ak.canAct {
								iconButton("download", ops.DockerPull.Label()+"…").
									OnClick(func() { planCompose(ops.DockerPull) })
							} else {
								disabledIconButton("download", ops.DockerPull.Label()+"…")
							}
						}
						if a.StreamDockerLogs != nil {
							if ak.hasName && ak.hasItems {
								iconButton("scroll-text", locales.DockerComposeLogs()).
									OnClick(func() {
										if g, ok := peekGroup(); ok {
											a.openDockerComposeLogs(g)
										}
									})
							} else {
								disabledIconButton("scroll-text", locales.DockerComposeLogs())
							}
						}
						if ak.hasRunning {
							if ak.canAct && ak.hasName {
								iconButton("square", ops.DockerStop.Label()+"…").
									OnClick(func() { planCompose(ops.DockerStop) })
							} else {
								disabledIconButton("square", ops.DockerStop.Label()+"…")
							}
						} else if ak.canAct {
							iconButton("play", upAction.Label()+"…").
								OnClick(func() { planCompose(upAction) })
						} else {
							disabledIconButton("play", upAction.Label()+"…")
						}
					}
					if ak.hasName || ak.hasDir {
						rowMenu(iconButton("ellipsis", locales.MoreActions()), menu)
					} else {
						disabledIconButton("ellipsis", locales.MoreActions())
					}
					if !compact {
						if ak.canAct && ak.hasName && ak.hasAll {
							hoverDangerIconButton("trash-2", ops.DockerDown.Label()+"…", func() {
								planCompose(ops.DockerDown)
							})
						} else {
							disabledIconButton("trash-2", ops.DockerDown.Label()+"…")
						}
					}
				})
			})
		})
		ui.Show(func() bool {
			g, ok := currentGroup()
			return ok && s.groupOpen(g) && len(g.items) > 0
		}, func() {
			ui.Column().Key("group-items").Children(func() {
				ui.For(func() []string {
					g, ok := currentGroup()
					if !ok {
						return nil
					}
					return dockerContainerIDs(g.items)
				}, func(id string) string { return id }, func(id string) {
					a.dockerContainerRow(id, tracks, compact)
				})
			})
		})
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
	a.NotifyDocker()
	a.OpenDockerShell(target, item.ID, func(err error) {
		if s.detail.shellRequest != request {
			return
		}
		s.detail.shellRequest = nil
		a.NotifyDocker()
		if err != nil && a.isWatchingDockerContainer(target) {
			a.planErr = err.Error()
			a.NotifyOps()
		}
	})
}

func (a *App) dockerContainerRow(id string, tracks []style.Track, compact bool) {
	c := ui.Current()
	s := &a.engine.containers
	peekItem := func() (docker.Container, bool) {
		if i := slices.IndexFunc(s.items, func(ct docker.Container) bool { return ct.ID == id }); i >= 0 {
			return s.items[i], true
		}
		return docker.Container{}, false
	}
	currentItem := func() (docker.Container, bool) {
		a.readDocker()
		return peekItem()
	}

	type tileKey struct {
		image   string
		dotKind int
	}
	type nameImageKey struct {
		name  string
		image string
	}
	type statusKey struct {
		status       string
		restartCount int
		exitCode     int
		oom          bool
		errText      string
		health       string
		conflictPort int
	}
	makeStatusKey := func(item docker.Container) statusKey {
		health := ""
		if item.State.Health != nil {
			health = item.State.Health.Status
		}
		return statusKey{
			status:       item.State.Status,
			restartCount: item.RestartCount,
			exitCode:     item.State.ExitCode,
			oom:          item.State.OOMKilled,
			errText:      item.State.Error,
			health:       health,
			conflictPort: item.ConflictPort(),
		}
	}
	type portKey struct {
		ports        string
		conflictPort int
	}
	type quickPowerKey struct {
		status string
		active bool
		canAct bool
	}
	type actionsKey struct {
		status         string
		active         bool
		canOpenBrowser bool
		openURL        string
		termActive     bool
		shellBusy      bool
		hasErr         bool
		canAct         bool
		isNarrow       bool
	}

	menu := func(m *ui.Menu) {
		item, ok := peekItem()
		if !ok {
			return
		}
		openURL, openPort := docker.FirstPublishedURL(item.Ports)
		canOpenBrowser := item.State.Status == "running" && openURL != "" && !inventory.IsNonHTTPPort(openPort)
		m.Item(locales.Details()).Icon(menuIcon("info")).OnClick(func() {
			s.selectContainer(item.ID)
			a.NotifyDocker()
		})
		if canOpenBrowser {
			m.Item(locales.PortsOpenBrowser()).Icon(menuIcon("external-link")).OnClick(func() {
				c.OpenURL(openURL)
			})
		}
		m.Item(locales.KubeCopyName()).Icon(menuIcon("copy")).OnClick(func() {
			copyName(item.Name)
		})
		if a.StreamDockerLogs != nil {
			m.Item(locales.KubeLogsOpen()).Icon(menuIcon("scroll-text")).OnClick(func() {
				s.selectContainer(item.ID)
				a.openDockerLogs(item.Name, []docker.LogTarget{{ID: item.ID}}, false)
			})
		}
		if a.StartDockerExec != nil && item.State.Status == "running" {
			m.Item(locales.KubeTermOpen()).Icon(menuIcon("square-terminal")).OnClick(func() {
				a.openDockerTerminal(item)
			})
		}
		if a.OpenDockerShell != nil && item.State.Status == "running" {
			m.Item(locales.KubeShellAction()).Icon(menuIcon("terminal")).OnClick(func() {
				a.openDockerShell(item)
			})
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
					act := action
					m.Item(act.Label() + "…").Icon(dockerActionMenuIcon(act)).OnClick(func() {
						a.planDockerContainers([]docker.Container{item}, act)
					})
				}
			}
			if len(destructive) > 0 {
				m.Separator()
				for _, action := range destructive {
					act := action
					dangerItem(m.Item(act.Label() + "…").Icon(menuIcon("trash-2"))).OnClick(func() {
						a.planDockerContainers([]docker.Container{item}, act)
					})
				}
			}
		}
	}

	row := ui.Column().Key(id).Style(
		style.BorderColor(pal.Line), style.BorderWidth(0, 0, 1, 0),
		style.Dynamic(func() style.Attr {
			item, ok := currentItem()
			if !ok {
				return style.Hover(style.Background(pal.RowHover))
			}
			switch {
			case item.ID == s.detail.id:
				return style.Background(pal.AccentSoft)
			case item.Problem():
				_, bg, _ := dockerContainerStatus(item)
				return style.Of(style.Background(bg.Alpha(0.35)), style.Hover(style.Background(bg.Alpha(0.65))))
			default:
				return style.Hover(style.Background(pal.RowHover))
			}
		}),
		colorFade,
	)
	contextMenu(row, menu)

	buildStatusIssue := func(item docker.Container) (string, style.Color, style.Color, *rowIssue) {
		status, bg, fg := dockerContainerStatus(item)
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
		return status, bg, fg, issue
	}

	initialItem, _ := peekItem()
	row.Children(func() {
		resourceGrid(ui.Box(), tracks).Style(style.Padding(6, 16), style.MinHeight(44)).Children(func() {
			s.bulk.checkbox("docker-select-container", locales.KubeBulkSelect(initialItem.Name), []string{id})
			padLeft := float32(10)
			if compact {
				padLeft = 4
			}
			ui.ButtonBase().Key("docker-open-container").Style(style.Padding(0, 0, 0, padLeft), style.MinWidth(0), style.MinHeight(32), style.Gap(10), style.Align(style.Center), style.Justify(style.Start)).Label(initialItem.Name).
				OnClick(func() {
					s.selectContainer(id)
					a.NotifyDocker()
				}).Children(func() {
				ui.DynamicOn(func() tileKey {
					item, ok := currentItem()
					if !ok {
						return tileKey{}
					}
					return tileKey{image: item.Image, dotKind: dockerContainerDotKind(item)}
				}, func(k tileKey) {
					dot := dockerContainerDotColor(k.dotKind)
					dockerTechTile(k.image, 28, &dot)
				})
				ui.DynamicOn(func() nameImageKey {
					item, ok := currentItem()
					if !ok {
						return nameImageKey{}
					}
					return nameImageKey{name: item.Name, image: item.Image}
				}, func(k nameImageKey) {
					ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(1)).Children(func() {
						clippedTip(k.name, FontMono, 12.5, 0)
						if !compact && k.image != "" {
							clippedTip(k.image, "", 10.5, 0).Style(style.TextColor(pal.TextFaint))
						}
					})
				})
			})
			if compact {
				ui.DynamicOn(func() statusKey {
					item, ok := currentItem()
					if !ok {
						return statusKey{}
					}
					return makeStatusKey(item)
				}, func(_ statusKey) {
					if item, ok := peekItem(); ok {
						status, bg, fg, issue := buildStatusIssue(item)
						a.compactStatus(status, bg, fg, issue)
					}
				})
				ui.Row().Style(style.Gap(2), style.Align(style.Center), style.Justify(style.End)).Children(func() {
					ui.DynamicOn(func() quickPowerKey {
						a.readOps()
						item, ok := currentItem()
						if !ok {
							return quickPowerKey{}
						}
						return quickPowerKey{
							status: item.State.Status,
							active: item.Active(),
							canAct: a.canActOnDockerContainers(),
						}
					}, func(_ quickPowerKey) {
						if item, ok := peekItem(); ok {
							a.dockerContainerQuickPower(item)
						}
					})
					rowMenu(iconButton("ellipsis", locales.MoreActions()), menu)
				})
				return
			}
			ui.DynamicOn(func() statusKey {
				item, ok := currentItem()
				if !ok {
					return statusKey{}
				}
				return makeStatusKey(item)
			}, func(_ statusKey) {
				if item, ok := peekItem(); ok {
					status, bg, fg, issue := buildStatusIssue(item)
					a.workloadStatusIssue(status, bg, fg, issue)
				}
			})
			ui.DynamicOn(func() portKey {
				item, ok := currentItem()
				if !ok {
					return portKey{}
				}
				return portKey{ports: item.Ports, conflictPort: item.ConflictPort()}
			}, func(k portKey) {
				port := dockerPortLabel(k.ports)
				if k.conflictPort > 0 {
					port = strconv.Itoa(k.conflictPort)
				}
				portEl := ui.Text(cmp.Or(port, "—")).Style(style.SingleLine(true), style.Font(FontMono), style.FontSize(11.5), style.MinWidth(0))
				if portTip := cmp.Or(k.ports, port); portTip != "" {
					portEl.Tooltip(portTip)
				}
			})
			clipped(func() string {
				item, ok := currentItem()
				if !ok || !item.Active() || item.State.StartedAt.IsZero() {
					return "—"
				}
				return age(item.State.StartedAt)
			}).Style(style.Font(FontMono), style.FontSize(11.5), style.TextAlign(style.End), style.MinWidth(0))
			ui.Text(func() string {
				item, ok := currentItem()
				if !ok {
					return "—"
				}
				return cmp.Or(item.CPU, "—")
			}).ContentTransition(numericTransition).Style(style.SingleLine(true), style.Font(FontMono), style.FontSize(11.5), style.TextAlign(style.End), style.MinWidth(0))
			ui.Text(func() string {
				item, ok := currentItem()
				if !ok {
					return "—"
				}
				return cmp.Or(item.Memory, "—")
			}).ContentTransition(numericTransition).Style(style.SingleLine(true), style.Font(FontMono), style.FontSize(11.5), style.TextAlign(style.End), style.MinWidth(0))
			// Contextual actions (Browser) sit on the left; persistent columns stay aligned
			// with Compose group rows: Terminal, Logs, Power, More, Remove (far right).
			ui.Row().Style(style.Gap(2), style.Align(style.Center), style.Justify(style.End)).Children(func() {
				ui.DynamicOn(func() actionsKey {
					a.readOps()
					a.readDrawers()
					item, ok := currentItem()
					if !ok {
						return actionsKey{}
					}
					openURL, openPort := docker.FirstPublishedURL(item.Ports)
					canOpenBrowser := item.State.Status == "running" && openURL != "" && !inventory.IsNonHTTPPort(openPort)
					return actionsKey{
						status:         item.State.Status,
						active:         item.Active(),
						canOpenBrowser: canOpenBrowser,
						openURL:        openURL,
						termActive:     a.engine.term.hasOpenKey(a.dockerTerminalKey(s.target, item.ID)),
						shellBusy:      s.detail.shellRequest != nil,
						hasErr:         s.err != nil,
						canAct:         a.canActOnDockerContainers(),
						isNarrow:       narrow(),
					}
				}, func(ak actionsKey) {
					item, ok := peekItem()
					if !ok {
						return
					}
					if ak.canOpenBrowser {
						url := ak.openURL
						iconButton("external-link", locales.PortsOpenBrowser()).
							OnClick(func() { c.OpenURL(url) })
					}
					if !ak.isNarrow && (a.StartDockerExec != nil || a.OpenDockerShell != nil) {
						switch {
						case ak.status == "running" && a.StartDockerExec != nil:
							if ak.hasErr {
								disabledIconButton("square-terminal", locales.KubeTermOpen())
							} else {
								btnStyle := style.Of(
									style.Width(24), style.Height(24), style.Radius(6),
									style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true),
									style.TextColor(style.Palette.TextMuted),
									style.When(ak.termActive, style.Background(style.Hex("#1D1B18")), style.TextColor(style.Hex("#F3EFEA"))),
									style.When(!ak.termActive, style.Hover(style.Background(pal.Muted), style.TextColor(style.Palette.Text))),
									colorFade,
								)
								ui.ButtonBase().Key("container-terminal").Style(btnStyle).Label(locales.KubeTermOpen()).Tooltip(locales.KubeTermOpen()).
									OnClick(func() {
										if cur, ok := peekItem(); ok {
											a.openDockerTerminal(cur)
										}
									}).Children(func() {
									ui.Icon(Icon("square-terminal")).Style(style.Width(14), style.Height(14))
								})
							}
						case ak.status == "running" && a.OpenDockerShell != nil:
							if ak.shellBusy || ak.hasErr {
								disabledIconButton("terminal", locales.KubeShellAction())
							} else {
								iconButton("terminal", locales.KubeShellAction()).
									OnClick(func() {
										if cur, ok := peekItem(); ok {
											a.openDockerShell(cur)
										}
									})
							}
						case a.StartDockerExec != nil:
							disabledIconButton("square-terminal", locales.KubeTermOpen())
						default:
							disabledIconButton("terminal", locales.KubeShellAction())
						}
					}
					if a.StreamDockerLogs != nil {
						iconButton("scroll-text", locales.KubeLogsOpen()).OnClick(func() {
							if cur, ok := peekItem(); ok {
								s.selectContainer(cur.ID)
								a.openDockerLogs(cur.Name, []docker.LogTarget{{ID: cur.ID}}, false)
							}
						})
					}
					a.dockerContainerQuickPower(item)
					rowMenu(iconButton("ellipsis", locales.MoreActions()), menu)
					if ops.DockerRemove.Applies(item) && ak.canAct {
						hoverDangerIconButton("trash-2", ops.DockerRemove.Label()+"…", func() {
							if cur, ok := peekItem(); ok {
								a.planDockerContainers([]docker.Container{cur}, ops.DockerRemove)
							}
						})
					} else {
						disabledIconButton("trash-2", ops.DockerRemove.Label()+"…")
					}
				})
			})
		})
	})
}

func (a *App) dockerContainerQuickPower(item docker.Container) {
	action, icon := ops.DockerStart, "play"
	switch {
	case item.State.Status == "paused":
		action, icon = ops.DockerUnpause, "play"
	case item.Active():
		action, icon = ops.DockerStop, "square"
	}
	if !action.Applies(item) || !a.canActOnDockerContainers() {
		disabledIconButton(icon, action.Label()+"…")
		return
	}
	iconButton(icon, action.Label()+"…").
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

func dockerContainerStatus(item docker.Container) (string, style.Color, style.Color) {
	switch item.State.Status {
	case "restarting":
		return locales.DockerContainerRestarting(item.RestartCount), pal.WarningSoft, pal.WarningText
	case "running":
		if !item.Problem() {
			return locales.DockerContainerRunning(), pal.SuccessSoft, pal.SuccessText
		}
	case "paused":
		return locales.DockerContainerPaused(), pal.WarningSoft, pal.WarningText
	case "exited":
		if item.ExitedError() {
			return locales.DockerContainerExit(item.State.ExitCode), pal.DangerSoft, pal.DangerText
		}
	case "created":
		if !item.Problem() {
			return locales.DockerContainerCreated(), pal.Muted, style.Palette.TextMuted
		}
	}
	if item.Problem() {
		return locales.DockerContainerIssue(), pal.DangerSoft, pal.DangerText
	}
	return locales.DockerContainerStopped(), pal.Muted, style.Palette.TextMuted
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

func (a *App) dockerBulkBar(s *dockerContainersState) {
	var selected []docker.Container
	for _, item := range s.items {
		if s.bulk.selected[item.ID] {
			selected = append(selected, item)
		}
	}
	if len(selected) == 0 {
		return
	}
	a.floatingBulkBar("docker-bulk-bar", locales.DockerSelected(len(selected)), func() {
		s.bulk.clear()
		a.NotifyDocker()
	}, func(fg, dangerFg, dangerBg style.Color) {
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
			afg, abg := fg, style.Transparent
			if action == ops.DockerRemove {
				afg, abg = dangerFg, dangerBg
			}
			bulkAction(spec.icon, action.Label()+"…", afg, abg, disabled, func() {
				a.planDockerContainers(selected, action)
			}).Key("docker-bulk-" + action.Label())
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
		m.Item(locales.OpenProject()).Icon(menuIcon("folder-open")).OnClick(func() {
			a.router.Push(projectPath(g.dir))
		})
	}
	canAct := a.canActOnDockerContainers() && g.compose.Files != ""
	canPull := canAct && (g.compose.Name != "" || g.dir != "")
	if canPull {
		hasTop = true
		m.Item(ops.DockerPull.Label() + "…").Icon(dockerActionMenuIcon(ops.DockerPull)).OnClick(func() {
			a.planDockerCompose(g.compose, ops.DockerPull)
		})
	}
	if a.StreamDockerLogs != nil && g.compose.Name != "" && len(g.items) > 0 {
		hasTop = true
		m.Item(locales.DockerComposeLogs()).Icon(menuIcon("scroll-text")).OnClick(func() {
			a.openDockerComposeLogs(g)
		})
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
			act := action
			m.Item(act.Label() + "…").Icon(dockerActionMenuIcon(act)).OnClick(func() {
				a.planDockerCompose(g.compose, act)
			})
		}
	}
	if len(destructive) > 0 {
		if hasTop || len(lifecycle) > 0 {
			m.Separator()
		}
		for _, action := range destructive {
			act := action
			dangerItem(m.Item(act.Label() + "…").Icon(dockerActionMenuIcon(act))).OnClick(func() {
				a.planDockerCompose(g.compose, act)
			})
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
	a.NotifyDocker()
	revision := s.revision
	a.BuildPlan(build, func(p ops.Plan, err error) {
		if s.revision != revision {
			return
		}
		s.planning = false
		a.NotifyDocker()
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

func (a *App) projectDockerCard(p projects.Project) {
	stacks := composeProjects(p)
	if len(stacks) == 0 {
		return
	}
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

	ui.Column().Key("project-docker-section").Style(style.Gap(6)).Children(func() {
		ui.Row().Style(style.Gap(8), style.Padding(0, 4), style.Align(style.Center)).Children(func() {
			ui.Icon(Icon("container")).Style(style.Width(15), style.Height(15), style.NoShrink(true), style.TextColor(pal.InfoText))
			ui.Text(locales.DockerComposeTitle()).Style(style.FontSize(13.5), style.FontWeight(600), style.TextColor(style.Palette.Text), style.SingleLine(true), style.NoShrink(true))
			if len(stacks) > 1 {
				ui.Text(strconv.Itoa(len(stacks))).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint), style.NoShrink(true))
			}
			if engineLabel != "" {
				clipped(engineLabel).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint), style.Shrink(1))
			}
			ui.Box().Style(style.Grow(1), style.MinWidth(0), style.Height(1))
			pageLinkAction("project-compose-open-docker", locales.OpenInDocker(), func() {
				a.router.Push(openDockerTarget)
			})
		})
		ui.Column().Key("project-docker-card").Style(style.Radius(12), style.Overflow(style.Clip), style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(pal.Divider)).Children(func() {
			ui.Column().Style(style.Margin(-1, 0, 0, 0)).Children(func() {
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

					ui.Column().Key("project-compose-row:"+fileName).Style(style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0)).Children(func() {
						// Stack header bar
						ui.Row().Style(style.Gap(10), style.Padding(9, 14), style.MinHeight(46), style.Align(style.Center), style.Background(style.Palette.Background)).Children(func() {
							ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
								ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
									clipped(fileName).Style(style.Font(FontMono), style.FontSize(13), style.FontWeight(600))
									if answers && len(stackCts) > 0 {
										countLabel := fmt.Sprintf("%d/%d", runningCount, len(stackCts))
										if runningCount > 0 {
											chip(style.Palette.Success, pal.SuccessSoft, pal.SuccessText, countLabel)
										} else {
											chip(pal.TextFaint, pal.Muted, style.Palette.TextMuted, countLabel)
										}
									}
								})
								if len(subParts) > 0 {
									clipped(strings.Join(subParts, " · ")).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint))
								}
							})

							stackRunning := answers && runningCount > 0
							if a.composeUp.openDir != p.Dir {
								a.composeUp.openDir = p.Dir
								a.composeUp.openKey = ""
							}
							_, stackProfiles := p.ComposeForFile(fileName)
							ui.Row().Style(style.Gap(6), style.Align(style.Center), style.NoShrink(true)).Children(func() {
								if canPlan {
									if stackRunning {
										ui.Button("").Key("project-compose-stop:"+fileName).Style(style.Height(28), style.Padding(0, 10)).
											Label(ops.DockerStop.Label() + "…").OnClick(func() {
											a.planDockerCompose(proj, ops.DockerStop)
										}).Children(func() {
											ui.Icon(Icon("square")).Style(style.Width(11), style.Height(11), style.TextColor(style.Palette.TextMuted))
											ui.Text(ops.DockerStop.Label()).Style(style.FontSize(12), style.SingleLine(true))
										})
									}
									a.composeUpSplitButton(p.Dir, fileName, proj, stackRunning, stackProfiles)
								}
								moreBtn := ui.Button("").Key("project-compose-more:"+fileName).Style(style.Width(28), style.Height(28), style.Padding(0)).
									Label(locales.MoreActions()).Tooltip(locales.MoreActions())
								moreBtn.Children(func() {
									ui.Icon(Icon("ellipsis")).Style(style.Width(14), style.Height(14), style.TextColor(style.Palette.TextMuted))
								})
								rowMenu(moreBtn, func(m *ui.Menu) {
									hasTop := false
									if canPlan {
										hasTop = true
										m.Item(ops.DockerPull.Label() + "…").Icon(menuIcon("download")).OnClick(func() {
											a.planDockerCompose(proj, ops.DockerPull)
										})
										m.Item(ops.DockerRebuildNoCache.Label() + "…").Icon(menuIcon("refresh-cw")).OnClick(func() {
											a.planDockerCompose(proj, ops.DockerRebuildNoCache)
										})
										m.Item(ops.DockerRecreate.Label() + "…").Icon(menuIcon("layers")).OnClick(func() {
											a.planDockerCompose(proj, ops.DockerRecreate)
										})
									}
									if len(logTargets) > 0 && a.StreamDockerLogs != nil {
										hasTop = true
										m.Item(locales.ProjectScriptsLogs()).Icon(menuIcon("scroll-text")).OnClick(func() {
											a.openProjectLogs(p.Dir, fileName, logTargets, true)
										})
									}
									if a.canOpenFile() {
										if hasTop {
											m.Separator()
										}
										hasTop = true
										filePath := stack.Files
										m.Item(locales.OpenInEditor() + " (" + fileName + ")").Icon(menuIcon("external-link")).OnClick(func() {
											a.openFile(filePath)
										})
									}
									if canPlan && answers {
										if hasTop {
											m.Separator()
										}
										dangerItem(m.Item(ops.DockerDown.Label() + "…").Icon(menuIcon("trash-2"))).OnClick(func() {
											a.planDockerCompose(proj, ops.DockerDown)
										})
										dangerItem(m.Item(ops.DockerDownVolumes.Label() + "…").Icon(menuIcon("trash-2"))).OnClick(func() {
											a.planDockerCompose(proj, ops.DockerDownVolumes)
										})
									}
								})
							})
						})

						// Container rows table inside the stack
						if answers && len(stackCts) > 0 {
							cols := a.projectComposeTableCols(canPlan)
							ui.Row().Key("project-compose-head:"+fileName).Style(style.Gap(12), style.Padding(6, 14), style.Background(style.Palette.Background), style.BorderColor(pal.Line), style.Align(style.Center), style.BorderWidth(1, 0, 0, 0)).Children(func() {
								ui.Text(locales.KubeClusterName()).Style(style.Grow(1), style.MinWidth(0), style.FontSize(11), style.TextColor(pal.TextFaint), style.SingleLine(true))
								ui.Text(locales.KubeClusterStatus()).Style(style.Width(cols.statusW), style.NoShrink(true), style.FontSize(11), style.TextColor(pal.TextFaint), style.SingleLine(true))
								ui.Text(locales.PortsColPort()).Style(style.Width(cols.portsW), style.NoShrink(true), style.FontSize(11), style.TextColor(pal.TextFaint), style.SingleLine(true))
								ui.Text(locales.SearchActions()).Style(style.Width(cols.actionsW), style.NoShrink(true), style.TextAlign(style.End), style.FontSize(11), style.TextColor(pal.TextFaint), style.SingleLine(true))
							})
							for j, container := range stackCts {
								ct := container
								a.projectComposeContainerRow(p, proj, ct, j, canPlan, cols)
							}
						}
					})
				}
			})
		})
	})
}

func (a *App) composeUpSplitButton(projectDir, fileName string, proj docker.ComposeProject, stackRunning bool, profiles []string) {
	stackKey := projectDir + "\x00" + fileName
	popOpen := boundSignal(func() bool {
		a.readDocker()
		return a.composeUp.openKey == stackKey
	}, func(v bool) {
		if v {
			a.composeUp.openDir = projectDir
			a.composeUp.openKey = stackKey
		} else if a.composeUp.openKey == stackKey {
			a.composeUp.openKey = ""
		}
		a.NotifyDocker()
	})

	toggleOpen := func() {
		popOpen.Set(!popOpen.Peek())
	}

	var split ui.SplitButtonParts
	if !stackRunning {
		white := style.Palette.AccentText
		split = ui.PrimarySplitButton("")
		split.Group.Key("project-compose-split:"+fileName).Style(style.Height(controlHeight), style.Radius(8))
		split.Button.Key("project-compose-up:"+fileName).
			Style(style.Padding(0, 10), style.Gap(6)).
			Label(ops.DockerUp.Label() + "…").Tooltip("docker compose up -d").
			OnClick(func() {
				popOpen.Set(false)
				a.planDockerCompose(proj, ops.DockerUp)
			}).
			Children(func() {
				ui.Icon(Icon("play")).Style(style.Width(11), style.Height(11), style.TextColor(white))
				ui.Text(ops.DockerUp.Label()).Style(style.FontSize(baseControlFontSize), style.FontWeight(500), style.TextColor(white), style.SingleLine(true))
			})
		split.Arrow.Key("project-compose-up-opts:"+fileName).
			Style(style.Width(26), style.Padding(0, 0), style.When(popOpen.Get, style.Background(style.Palette.AccentHover))).
			Label(locales.DockerComposeUpOptions()).Tooltip(locales.DockerComposeUpOptions()).
			OnClick(toggleOpen)
	} else {
		split = ui.SplitButton("")
		split.Group.Key("project-compose-split:"+fileName).Style(style.Height(controlHeight), style.Radius(8), style.BorderColor(pal.ControlBorder), style.Background(style.Palette.Background))
		split.Button.Key("project-compose-build:"+fileName).
			Style(style.Padding(0, 10), style.Gap(6), style.Hover(style.Background(pal.Subtle))).
			Label(ops.DockerUpBuild.Label() + "…").Tooltip("docker compose up -d --build").
			OnClick(func() {
				popOpen.Set(false)
				a.planDockerCompose(proj, ops.DockerUpBuild)
			}).
			Children(func() {
				ui.Icon(Icon("refresh-cw")).Style(style.Width(12), style.Height(12), style.TextColor(style.Palette.TextMuted))
				ui.Text(ops.DockerUpBuild.Label()).Style(style.FontSize(12), style.TextColor(style.Palette.Text), style.SingleLine(true))
			})
		split.Arrow.Key("project-compose-up-opts:"+fileName).
			Style(style.Width(26), style.Padding(0, 0), style.When(popOpen.Get, style.Background(pal.Subtle)), style.Hover(style.Background(pal.Subtle))).
			Label(locales.DockerComposeUpOptions()).Tooltip(locales.DockerComposeUpOptions()).
			OnClick(toggleOpen)
	}

	styledPopover(split.Group, popOpen, func() {
		a.composeUpOptionsPopover(stackKey, proj, profiles, popOpen)
	})
}

func (a *App) composeUpOptionsPopover(stackKey string, proj docker.ComposeProject, profiles []string, popOpen *ui.Signal[bool]) {
	draft := a.composeUp.draftFor(stackKey)
	buildSig := boundSignal(func() bool { a.readDocker(); return draft.build }, func(v bool) { draft.build = v; a.NotifyDocker() })
	recreateSig := boundSignal(func() bool { a.readDocker(); return draft.forceRecreate }, func(v bool) { draft.forceRecreate = v; a.NotifyDocker() })
	orphansSig := boundSignal(func() bool { a.readDocker(); return draft.removeOrphans }, func(v bool) { draft.removeOrphans = v; a.NotifyDocker() })
	pullSig := boundSignal(func() bool { a.readDocker(); return draft.pullAlways }, func(v bool) { draft.pullAlways = v; a.NotifyDocker() })

	ui.Column().Key("compose-up-options").Style(style.Width(356), style.Padding(12), style.Gap(10)).Children(func() {
		ui.Text(locales.DockerComposeUpFlags()).Style(style.FontSize(11), style.FontWeight(600), style.TextColor(pal.TextFaint), style.SingleLine(true))
		ui.Column().Style(style.Gap(6)).Children(func() {
			composeUpFlagRow("opt-build", buildSig, locales.DockerComposeUpFlagBuild(), "--build")
			composeUpFlagRow("opt-recreate", recreateSig, locales.DockerComposeUpFlagForceRecreate(), "--force-recreate")
			composeUpFlagRow("opt-orphans", orphansSig, locales.DockerComposeUpFlagRemoveOrphans(), "--remove-orphans")
			composeUpFlagRow("opt-pull", pullSig, locales.DockerComposeUpFlagPullAlways(), "--pull always")
		})

		if len(profiles) > 0 {
			ui.Column().Style(style.Gap(8), style.Padding(8, 0, 0, 0), style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0)).Children(func() {
				ui.Text(locales.DockerComposeUpProfiles()).Style(style.FontSize(11), style.FontWeight(600), style.TextColor(pal.TextFaint), style.SingleLine(true))
				ui.Row().Style(style.Gap(6), style.Wrap(true)).Children(func() {
					for _, prof := range profiles {
						name := prof
						isActive := func() bool {
							a.readDocker()
							return draft.profiles[name]
						}
						chipBtn := ui.ButtonBase().Key("opt-profile:"+name).Style(
							style.Height(24), style.Padding(0, 9), style.Radius(6), style.Align(style.Center),
							style.BorderWidth(1), style.BorderColor(pal.ControlBorder), style.Background(pal.Subtle),
							style.Hover(style.Background(pal.Muted), style.BorderColor(pal.ControlBorder)),
							style.When(isActive, style.Background(pal.AccentSoft), style.BorderColor(Accent.Alpha(0.45))),
							colorFade,
						).Label(name).OnClick(func() {
							if draft.profiles[name] {
								delete(draft.profiles, name)
							} else {
								draft.profiles[name] = true
							}
							a.NotifyDocker()
						})
						chipBtn.Children(func() {
							ui.Text(name).Style(
								style.Font(FontMono), style.FontSize(11.5), style.FontWeight(500), style.SingleLine(true),
								style.TextColor(style.Palette.TextMuted),
								style.When(isActive, style.TextColor(pal.AccentInk)),
							)
						})
					}
				})
			})
		}

		ui.Box().Key("opt-preview").Style(style.Width(style.Fill), style.Radius(6), style.Padding(8, 10), style.Background(pal.Subtle), style.BorderWidth(1), style.BorderColor(pal.Line)).Children(func() {
			ui.Text(func() string {
				a.readDocker()
				return draft.options(profiles).PreviewCommand()
			}).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.MonoText))
		})

		ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
			ui.Button(locales.DockerComposeUpReset()).Key("opt-reset").Style(style.Height(28)).
				Disabled(func() bool {
					a.readDocker()
					return draft.options(profiles).Empty()
				}).OnClick(func() {
				draft.reset()
				a.NotifyDocker()
			})
			ui.Box().Style(style.Grow(1))
			ui.PrimaryButton(locales.DockerImageReview()).Key("opt-review").Style(style.Height(28)).OnClick(func() {
				opts := draft.options(profiles)
				popOpen.Set(false)
				a.planDockerComposeUp(proj, opts)
			})
		})
	})
}

func composeUpFlagRow(key string, checked *ui.Signal[bool], label, flag string) {
	ui.Row().Key(key+"-row").Style(style.Gap(8), style.Align(style.Center), style.MinHeight(24)).Children(func() {
		ui.Checkbox(checked, label).Key(key).Style(style.Grow(1), style.MinWidth(0))
		ui.Text(flag).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint), style.SingleLine(true), style.NoShrink(true))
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

func (a *App) projectComposeTableCols(canPlan bool) projectComposeCols {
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
	if narrow() {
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

func (a *App) projectComposeContainerRow(p projects.Project, proj docker.ComposeProject, ct inventory.DockerPortContainer, idx int, canPlan bool, cols projectComposeCols) {
	c := ui.Current()

	displayName := cmp.Or(ct.ComposeService, ct.Name, ct.Image)
	rowKey := fmt.Sprintf("compose-ct-%d-%s", idx, displayName)
	running := ct.Status == "" || ct.Status == "running"

	dotColor, chipBg, chipFg := pal.TextFaint, pal.Muted, style.Palette.TextMuted
	statusLabel := ct.Status
	switch {
	case running:
		dotColor, chipBg, chipFg = style.Palette.Success, pal.SuccessSoft, pal.SuccessText
		statusLabel = locales.DockerContainerRunning()
	case isCompletedExitZero(ct):
		dotColor, chipBg, chipFg = pal.TextFaint, pal.Muted, style.Palette.TextMuted
		statusLabel = locales.DockerContainerCompleted()
	case ct.Status == "restarting":
		dotColor, chipBg, chipFg = style.Palette.Warning, pal.WarningSoft, pal.WarningText
		statusLabel = locales.DockerContainerRestartingLabel()
	case ct.Status == "paused":
		dotColor, chipBg, chipFg = style.Palette.Warning, pal.WarningSoft, pal.WarningText
		statusLabel = locales.DockerContainerPaused()
	case ct.Status == "exited" || ct.Status == "dead":
		dotColor, chipBg, chipFg = style.Palette.Danger, pal.DangerSoft, pal.DangerText
		statusLabel = locales.DockerContainerStopped()
		if code, ok := dockerExitCode(ct.StatusText); ok && code != 0 {
			statusLabel = fmt.Sprintf("%s (%d)", statusLabel, code)
		}
	case ct.Status == "created":
		dotColor, chipBg, chipFg = pal.TextFaint, pal.Muted, style.Palette.TextMuted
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
			m.Item(locales.ProjectScriptsLogs()).Icon(menuIcon("scroll-text")).OnClick(func() {
				openLogs()
			})
		}
		if running && ct.ID != "" && a.StartDockerExec != nil {
			hasTop = true
			m.Item(locales.KubeShellAction()).Icon(menuIcon("terminal")).OnClick(func() {
				a.projectOpenDockerTerminal(p.Dir, ct.ID, displayName)
			})
		}
		if canPlan && ct.ID != "" {
			if hasTop {
				m.Separator()
			}
			hasTop = true
			if running {
				m.Item(ops.DockerRestart.Label() + "…").Icon(menuIcon("refresh-cw")).OnClick(func() {
					a.planDockerPortContainer(ct, ops.DockerRestart)
				})
				m.Item(ops.DockerStop.Label() + "…").Icon(menuIcon("square")).OnClick(func() {
					a.planDockerPortContainer(ct, ops.DockerStop)
				})
			} else {
				m.Item(ops.DockerStart.Label() + "…").Icon(menuIcon("play")).OnClick(func() {
					a.planDockerPortContainer(ct, ops.DockerStart)
				})
			}
		}
		if canPlan && ct.ComposeService != "" {
			if hasTop {
				m.Separator()
			}
			hasTop = true
			svc := ct.ComposeService
			m.Item(ops.DockerUpBuild.Label() + "…").Icon(menuIcon("refresh-cw")).OnClick(func() {
				a.planDockerComposeService(proj, svc, ops.DockerUpBuild)
			})
			m.Item(ops.DockerRebuildNoCache.Label() + "…").Icon(menuIcon("refresh-cw")).OnClick(func() {
				a.planDockerComposeService(proj, svc, ops.DockerRebuildNoCache)
			})
			m.Item(ops.DockerRecreate.Label() + "…").Icon(menuIcon("layers")).OnClick(func() {
				a.planDockerComposeService(proj, svc, ops.DockerRecreate)
			})
		}
		if ct.ID != "" && a.canOpenDockerContainer() {
			if hasTop {
				m.Separator()
			}
			hasTop = true
			m.Item(locales.OpenInDocker()).Icon(menuIcon("arrow-up-right")).OnClick(func() {
				a.openDockerContainer(ct.ID, ct.Name)
			})
		}
		if canPlan && ct.ID != "" {
			if hasTop {
				m.Separator()
			}
			dangerItem(m.Item(locales.DockerContainerRemove() + "…").Icon(menuIcon("trash-2"))).OnClick(func() {
				a.planDockerPortContainer(ct, ops.DockerRemove)
			})
		}
	}

	canOpenLogs := ct.ID != "" && cols.hasLogs
	row := ui.Row().Key(rowKey).Style(
		style.Gap(12), style.Padding(8, 14), style.MinHeight(50), style.Align(style.Center),
		style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0),
		style.Background(style.Palette.Background),
		style.Hover(style.Background(pal.RowHover)),
		colorFade,
	)
	if ct.ID != "" || ct.ComposeService != "" {
		contextMenu(row, menu)
	}
	row.Children(func() {
		renderIdentityAndStatus := func() {
			// Column 1: Technology tile + Service name + compact image ref
			ui.Row().Style(style.Grow(1), style.MinWidth(0), style.Gap(10), style.Align(style.Center)).Children(func() {
				dockerTechTileForService(ct.Image, ct.ComposeService, 28, nil)
				shortImg := shortDockerImage(ct.Image)
				ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
					nameEl := clipped(displayName).Style(style.Font(FontMono), style.FontSize(12.5), style.FontWeight(600))
					if ct.Name != "" && ct.Name != displayName {
						nameEl.Tooltip(ct.Name)
					} else {
						tipIfTruncated(nameEl, displayName)
					}
					if shortImg != "" {
						imgEl := clipped(shortImg).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint))
						if ct.Image != "" && ct.Image != shortImg {
							imgEl.Tooltip(ct.Image)
						} else {
							tipIfTruncated(imgEl, shortImg)
						}
					}
				})
			})

			// Column 2: Fixed-width Status pill
			ui.Row().Style(style.Width(cols.statusW), style.NoShrink(true), style.Align(style.Center)).Children(func() {
				statusEl := chip(dotColor, chipBg, chipFg, statusLabel)
				if ct.StatusText != "" {
					statusEl.Tooltip(ct.StatusText)
				}
			})
		}
		if canOpenLogs {
			ui.ButtonBase().Key(rowKey+":open").Style(style.Direction(style.Horizontal), style.Grow(1), style.MinWidth(0), style.Gap(12), style.Align(style.Center)).
				Label(displayName).OnClick(openLogs).Children(renderIdentityAndStatus)
		} else {
			ui.Row().Style(style.Grow(1), style.MinWidth(0), style.Gap(12), style.Align(style.Center)).Children(renderIdentityAndStatus)
		}

		// Column 3: Fixed-width Ports column (HTTP ports are clickable)
		ui.Row().Style(style.Width(cols.portsW), style.NoShrink(true), style.Gap(4), style.Align(style.Center)).Children(func() {
			if len(ct.Ports) == 0 {
				ui.Text("—").Style(style.Font(FontMono), style.FontSize(11.5), style.TextColor(pal.TextFaint), style.SingleLine(true))
				return
			}
			for _, port := range ct.Ports[:min(len(ct.Ports), 2)] {
				pt := port
				if !inventory.IsNonHTTPPort(pt) && running {
					u := listenerURL(pt)
					pb := ui.ButtonBase().Key(rowKey+":port:"+pt).Style(
						style.Height(22), style.Padding(0, 7), style.Radius(5), style.Align(style.Center),
						style.Background(pal.Subtle), style.BorderWidth(1), style.BorderColor(pal.Line),
						style.Hover(style.Background(pal.Muted), style.BorderColor(pal.ControlBorder)),
						colorFade,
					).Label(":" + pt).Tooltip(locales.PortsOpenBrowser() + " (" + u + ")").
						OnClick(func() {
							c.OpenURL(u)
						})
					pb.Children(func() {
						ui.Text(":"+pt).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.InfoText), style.SingleLine(true))
					})
				} else {
					ui.Text(":"+pt).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(style.Palette.TextMuted), style.Padding(2, 6), style.Radius(5), style.Background(pal.Subtle), style.BorderWidth(1), style.BorderColor(pal.Line), style.SingleLine(true))
				}
			}
			if len(ct.Ports) > 2 {
				ui.Textf("+%d", len(ct.Ports)-2).Style(style.Font(FontMono), style.FontSize(10.5), style.TextColor(pal.TextFaint), style.SingleLine(true)).Tooltip(strings.Join(ct.Ports, ", "))
			}
		})

		// Column 4: Fixed-slot Row Actions (Terminal, Logs, Restart, Power, More)
		ui.Row().Style(style.Width(cols.actionsW), style.NoShrink(true), style.Gap(2), style.Align(style.Center), style.Justify(style.End)).Children(func() {
			if cols.hasExec {
				if running && ct.ID != "" {
					iconButton("terminal", locales.KubeShellAction()).OnClick(func() {
						a.projectOpenDockerTerminal(p.Dir, ct.ID, displayName)
					})
				} else {
					disabledIconButton("terminal", locales.KubeShellAction())
				}
			}
			if cols.hasLogs {
				if ct.ID != "" {
					iconButton("scroll-text", locales.ProjectScriptsLogs()).OnClick(openLogs)
				} else {
					disabledIconButton("scroll-text", locales.ProjectScriptsLogs())
				}
			}
			if cols.hasPlan {
				if running && ct.ID != "" {
					iconButton("refresh-cw", ops.DockerRestart.Label()+"…").OnClick(func() {
						a.planDockerPortContainer(ct, ops.DockerRestart)
					})
					iconButton("square", ops.DockerStop.Label()+"…").OnClick(func() {
						a.planDockerPortContainer(ct, ops.DockerStop)
					})
				} else if ct.ID != "" {
					disabledIconButton("refresh-cw", ops.DockerRestart.Label()+"…")
					iconButton("play", ops.DockerStart.Label()+"…").OnClick(func() {
						a.planDockerPortContainer(ct, ops.DockerStart)
					})
				} else {
					disabledIconButton("refresh-cw", ops.DockerRestart.Label()+"…")
					disabledIconButton("play", ops.DockerStart.Label()+"…")
				}
			}
			if ct.ID != "" || ct.ComposeService != "" {
				moreBtn := iconButton("ellipsis", locales.MoreActions())
				rowMenu(moreBtn, menu)
			} else {
				disabledIconButton("ellipsis", locales.MoreActions())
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
