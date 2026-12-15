package ui

import (
	"cmp"

	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/kube"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/locales"
)

// The pod list's tabs.
const (
	podsAll = iota
	podsTrouble
	podsRestarted
	podsDone
)

// podShows reports whether the pod list's tab shows p.
func podShows(tab int, p kube.Pod) bool {
	switch tab {
	case podsTrouble:
		return podTrouble(p)
	case podsRestarted:
		return p.Restarts > 0
	case podsDone:
		return p.Phase == "Succeeded" || p.Phase == "Failed"
	}
	return true
}

// matches reports whether a pod matches every word of the query: node:x
// its node, key=value a label, any other word part of its name, its
// owner's or its namespace.
func matches(query string, p kube.Pod) bool {
	for word := range strings.FieldsSeq(strings.ToLower(query)) {
		if node, ok := strings.CutPrefix(word, "node:"); ok {
			if !strings.Contains(strings.ToLower(p.Node), node) {
				return false
			}
			continue
		}
		if k, v, ok := strings.Cut(word, "="); ok {
			found := false
			for key, value := range p.Labels {
				found = found || strings.ToLower(key) == k && strings.ToLower(value) == v
			}
			if !found {
				return false
			}
			continue
		}
		if !strings.Contains(strings.ToLower(p.Namespace+"/"+p.Name+" "+p.Owner.Name), word) {
			return false
		}
	}
	return true
}

// podGroup is the pods of one owner, those in trouble first.
type podGroup struct {
	owner     kube.Owner
	namespace string
	pods      []kube.Pod
	trouble   int
}

func (g podGroup) key() string { return g.namespace + "/" + g.owner.Kind + "/" + g.owner.Name }

// podGroups groups the pods by owner, groups in trouble first, then by
// name; a pod nothing owns is a group of its own. A sorted column orders
// the groups by their pods' totals, and the pods within them.
func podGroups(pods []kube.Pod, sort tableSort) []podGroup {
	var groups []podGroup
	index := map[string]int{}
	for _, p := range pods {
		g := podGroup{owner: p.Owner, namespace: p.Namespace}
		if g.owner == (kube.Owner{}) {
			g.owner = kube.Owner{Name: p.Name}
		}
		i, ok := index[g.key()]
		if !ok {
			i = len(groups)
			index[g.key()] = i
			groups = append(groups, g)
		}
		groups[i].pods = append(groups[i].pods, p)
		if podTrouble(p) {
			groups[i].trouble++
		}
	}
	for i := range groups {
		slices.SortFunc(groups[i].pods, troubleFirst)
		sortRows(sort, groups[i].pods, podColumns)
	}
	slices.SortStableFunc(groups, func(x, y podGroup) int {
		if (x.trouble > 0) != (y.trouble > 0) {
			if x.trouble > 0 {
				return -1
			}
			return 1
		}
		return cmp.Compare(x.owner.Name+"/"+x.namespace, y.owner.Name+"/"+y.namespace)
	})
	sortRows(sort, groups, map[string]func(x, y podGroup) int{
		"name":     func(x, y podGroup) int { return cmp.Compare(x.owner.Name, y.owner.Name) },
		"status":   func(x, y podGroup) int { return cmp.Compare(y.trouble, x.trouble) },
		"ready":    func(x, y podGroup) int { return cmp.Compare(x.readyShare(), y.readyShare()) },
		"restarts": func(x, y podGroup) int { return cmp.Compare(x.total(podRestarts), y.total(podRestarts)) },
		"age":      func(x, y podGroup) int { return y.newestCreated().Compare(x.newestCreated()) },
		"cpu":      func(x, y podGroup) int { return cmp.Compare(x.total(podCPU), y.total(podCPU)) },
		"memory":   func(x, y podGroup) int { return cmp.Compare(x.total(podMemory), y.total(podMemory)) },
	})
	return groups
}

// podColumns order pods by the columns of their table.
var podColumns = map[string]func(x, y kube.Pod) int{
	"name": func(x, y kube.Pod) int { return cmp.Compare(x.Name, y.Name) },
	"status": func(x, y kube.Pod) int {
		tx, ty := podTrouble(x), podTrouble(y)
		if tx != ty {
			if tx {
				return -1
			}
			return 1
		}
		return cmp.Compare(x.Reason+x.Phase, y.Reason+y.Phase)
	},
	"ready":    func(x, y kube.Pod) int { return cmp.Compare(podReadyShare(x), podReadyShare(y)) },
	"restarts": func(x, y kube.Pod) int { return cmp.Compare(podRestarts(x), podRestarts(y)) },
	"age":      func(x, y kube.Pod) int { return y.Created.Compare(x.Created) },
	"cpu":      func(x, y kube.Pod) int { return cmp.Compare(podCPU(x), podCPU(y)) },
	"memory":   func(x, y kube.Pod) int { return cmp.Compare(podMemory(x), podMemory(y)) },
}

func podRestarts(p kube.Pod) float64 { return float64(p.Restarts) }

// podCPU and podMemory are a pod's use, -1 without a sample: those sort
// below any that has one.
func podCPU(p kube.Pod) float64 {
	if p.Usage == nil {
		return -1
	}
	return p.Usage.CPU
}

func podMemory(p kube.Pod) float64 {
	if p.Usage == nil {
		return -1
	}
	return p.Usage.Memory
}

func podReadyShare(p kube.Pod) float64 {
	if len(p.Containers) == 0 {
		return 1
	}
	return float64(p.Ready) / float64(len(p.Containers))
}

func (g podGroup) total(value func(kube.Pod) float64) float64 {
	var sum float64
	for _, p := range g.pods {
		sum += max(value(p), 0)
	}
	return sum
}

func (g podGroup) readyShare() float64 {
	if len(g.pods) == 0 {
		return 1
	}
	return float64(len(g.pods)-g.trouble) / float64(len(g.pods))
}

func (g podGroup) newestCreated() time.Time {
	var newest time.Time
	for _, p := range g.pods {
		if p.Created.After(newest) {
			newest = p.Created
		}
	}
	return newest
}

func (g podGroup) oldestCreated() time.Time {
	var oldest time.Time
	for _, p := range g.pods {
		if p.Created.IsZero() {
			continue
		}
		if oldest.IsZero() || p.Created.Before(oldest) {
			oldest = p.Created
		}
	}
	return oldest
}

func troubleFirst(x, y kube.Pod) int {
	if tx, ty := podTrouble(x), podTrouble(y); tx != ty {
		if tx {
			return -1
		}
		return 1
	}
	return strings.Compare(x.Name, y.Name)
}

// groupsForced reports whether every group shows open: while the list
// is searched or shows restarted or completed pods, which closed groups
// would hide.
func (a *App) groupsForced() bool {
	s := &a.cluster
	return s.query != "" || s.podFilter == podsRestarted || s.podFilter == podsDone
}

// groupOpen reports whether the group's pods show: groups show closed,
// those in trouble with their count in red, until opened.
func (a *App) groupOpen(g podGroup) bool {
	return a.groupsForced() || a.cluster.toggled[g.key()]
}

func (a *App) toggleGroup(g podGroup) {
	s := &a.cluster
	if s.toggled == nil {
		s.toggled = map[string]bool{}
	}
	s.toggled[g.key()] = !s.toggled[g.key()]
	a.NotifyKube()
}

// podPhaseLabel returns the localized display label for a base pod phase,
// falling back to the raw phase string for unknown values.
func podPhaseLabel(phase string) string {
	switch phase {
	case "Running":
		return locales.KubePodRunning()
	case "Pending":
		return locales.KubePodPending()
	case "Succeeded":
		return locales.KubePodSucceeded()
	case "Failed":
		return locales.KubePodFailed()
	default:
		return phase
	}
}

// podTag is a pod's status as its tag says it, and the tag's colors.
func podTag(p kube.Pod) (label string, bg, fg style.Color) {
	label = podPhaseLabel(p.Phase)
	if p.Reason != "" {
		label = p.Reason
	}
	switch {
	case p.Phase == "Pending" && (p.Reason == "" || p.Reason == "Unschedulable"):
		return label, pal.WarningSoft, pal.WarningText
	case podTrouble(p):
		return label, pal.DangerSoft, pal.DangerText
	case p.Phase == "Succeeded":
		return label, pal.Muted, style.Palette.TextMuted
	}
	return label, pal.SuccessSoft, pal.SuccessText
}

// podsView is the Pods tab: the list by owner, and the chosen pod's
// details beside it.
func (a *App) podsView(cl *kube.Cluster) {
	s := &a.cluster
	currentCluster := func() *kube.Cluster {
		if s.data != nil {
			return s.data
		}
		return cl
	}
	filterSig := boundSignal(
		func() int { a.readKube(); return s.podFilter },
		func(v int) { s.podFilter = v; a.NotifyKube() },
	)
	querySig := boundSignal(
		func() string { a.readKube(); return s.query },
		func(v string) { s.query = v; a.NotifyKube() },
	)
	compute := func(cur *kube.Cluster) (counts [4]int, shown []kube.Pod, ids []string, selected []kubeBulkTarget) {
		if cur == nil {
			return
		}
		for _, p := range cur.Pods {
			if s.bulk.selected[p.UID] {
				restartable := p.Phase != "Succeeded" && p.Phase != "Failed"
				switch p.Owner.Kind {
				case "Deployment", "ReplicaSet", "StatefulSet", "DaemonSet", "ReplicationController":
				default:
					restartable = false
				}
				selected = append(selected, kubeBulkTarget{a.resourceRef("Pod", p.Namespace, p.Name, p.UID), restartable})
			}
			for tab := range counts {
				if podShows(tab, p) {
					counts[tab]++
				}
			}
			if podShows(s.podFilter, p) && matches(s.query, p) {
				shown = append(shown, p)
				if p.UID != "" {
					ids = append(ids, p.UID)
				}
			}
		}
		return
	}
	kubeToolbar(func() {
		ui.DynamicOn(func() [4]int {
			a.readKube()
			counts, _, _, _ := compute(currentCluster())
			return counts
		}, func(counts [4]int) {
			segments("pod-filter", filterSig, []segment{
				{locales.TabAll(), strconv.Itoa(counts[podsAll])},
				{locales.KubePodsTrouble(), strconv.Itoa(counts[podsTrouble])},
				{locales.KubePodsRestarted(), strconv.Itoa(counts[podsRestarted])},
				{locales.KubePodsDone(), strconv.Itoa(counts[podsDone])},
			})
		})
	}, func() {
		kubeSearchField("cluster-query", querySig, &s.queryField, locales.KubePodsSearch())
	})
	ui.Show(func() bool {
		a.readKube()
		cur := currentCluster()
		if cur == nil || s.pod == "" {
			return false
		}
		return slices.IndexFunc(cur.Pods, func(p kube.Pod) bool { return p.UID == s.pod }) < 0
	}, func() {
		toolNote(locales.KubePodGone())
	})
	type metricsNoticeKey struct {
		hasPods   bool
		errMsg    string
		dismissed string
	}
	ui.DynamicOn(func() metricsNoticeKey {
		a.readKube()
		cur := currentCluster()
		if cur == nil || len(cur.Pods) == 0 {
			return metricsNoticeKey{}
		}
		var errMsg string
		if cur.MetricsErr != nil {
			errMsg = cur.MetricsErr.Error()
		}
		return metricsNoticeKey{
			hasPods:   true,
			errMsg:    errMsg,
			dismissed: a.cluster.metricsNoticeDismissed,
		}
	}, func(k metricsNoticeKey) {
		if k.hasPods {
			if cur := currentCluster(); cur != nil {
				a.metricsNotice(cur.MetricsErr)
			}
		}
	})
	selectedUID := func() string {
		a.readKube()
		cur := currentCluster()
		if cur == nil {
			return ""
		}
		if idx := slices.IndexFunc(cur.Pods, func(p kube.Pod) bool { return p.UID == s.pod }); idx >= 0 {
			return cur.Pods[idx].UID
		}
		return ""
	}
	podTracks := func(compact, isNarrow bool) []style.Track {
		columns := compactWorkloadTracks
		if !compact {
			// Reserve the actions inside the shared workload grid. The
			// name and status keep their alignment with Deployments.
			if isNarrow {
				columns = []style.Track{style.Fr(1), style.Fixed(98), style.Fixed(42), style.Fixed(78), style.Fixed(48), style.Fixed(60), style.Fixed(70)}
			} else {
				columns = []style.Track{style.Fr(1), style.Fixed(146), style.Fixed(48), style.Fixed(86), style.Fixed(54), style.Fixed(90), style.Fixed(104)}
			}
		}
		return append([]style.Track{style.Fixed(18)}, columns...)
	}
	ui.DynamicOn(func() bool {
		a.readKube()
		cur := currentCluster()
		return cur == nil || len(cur.Pods) == 0
	}, func(empty bool) {
		if empty {
			toolNote(locales.KubeClusterNoPods())
			return
		}
		type headKey struct {
			compact    bool
			narrow     bool
			sort       tableSort
			hasKubectl bool
			idsKey     string
		}
		type listLayoutKey struct {
			compact bool
			narrow  bool
		}
		type podGroupsModel struct {
			cluster    *kube.Cluster
			groups     []podGroup
			groupKeys  []string
			groupByKey map[string]podGroup
			podByKey   map[string]kube.Pod
			shownCount int
		}
		podKey := func(p kube.Pod) string {
			if p.UID != "" {
				return p.UID
			}
			return p.Namespace + "/" + p.Name
		}
		groupsMemo := ui.NewMemo(func() *podGroupsModel {
			a.readKube()
			cur := currentCluster()
			_, shown, _, _ := compute(cur)
			sort := s.sortOf(kindPods)
			groups := podGroups(shown, *sort)
			groupKeys := make([]string, len(groups))
			groupByKey := make(map[string]podGroup, len(groups))
			podByKey := make(map[string]kube.Pod, len(shown))
			for i, g := range groups {
				gk := g.key()
				groupKeys[i] = gk
				groupByKey[gk] = g
				for _, p := range g.pods {
					podByKey[podKey(p)] = p
				}
			}
			return &podGroupsModel{
				cluster:    cur,
				groups:     groups,
				groupKeys:  groupKeys,
				groupByKey: groupByKey,
				podByKey:   podByKey,
				shownCount: len(shown),
			}
		})
		workloadPanesReactive(func() {
			ui.DynamicOn(func() headKey {
				a.readKube()
				a.readSnap()
				_, _, ids, _ := compute(currentCluster())
				_, hasKubectl := cliCopy(a.cliState(), "kubectl")
				return headKey{
					compact:    selectedUID() != "",
					narrow:     narrow(),
					sort:       *s.sortOf(kindPods),
					hasKubectl: hasKubectl,
					idsKey:     strings.Join(ids, "\x00"),
				}
			}, func(k headKey) {
				var ids []string
				if k.idsKey != "" {
					ids = strings.Split(k.idsKey, "\x00")
				}
				tracks := podTracks(k.compact, k.narrow)
				sort := s.sortOf(kindPods)
				headers := []sortColumn{sortCol(locales.KubeClusterName(), "name"), {}}
				if !k.compact {
					headers = []sortColumn{
						sortCol(locales.KubeClusterName(), "name"), sortCol(locales.KubeClusterStatus(), "status"),
						sortCol(locales.KubeClusterReady(), "ready"), sortCol(locales.KubeClusterRestarts(), "restarts"),
						sortColRight(locales.KubeClusterAge(), "age"),
						sortColRight(locales.ResourcesKpiCpu(), "cpu"), sortColRight(locales.KubeMetricsMemory(), "memory"),
					}
				}
				sortHead(append(tracks, style.Fixed(podRowActionsWidth(k.compact))), func() {
					if k.hasKubectl {
						s.bulk.checkbox("pods-select-all", locales.KubeBulkSelectAll(), ids)
					}
				}, sort, a.NotifyKube, headers...)
			})
		}, func() {
			ui.DynamicOn(func() listLayoutKey {
				return listLayoutKey{
					compact: selectedUID() != "",
					narrow:  narrow(),
				}
			}, func(lk listLayoutKey) {
				tracks := podTracks(lk.compact, lk.narrow)
				ui.For(func() []string {
					return groupsMemo.Get().groupKeys
				}, func(k string) string { return k }, func(groupKey string) {
					a.podGroupRows(
						groupKey,
						func() (*kube.Cluster, podGroup, bool) {
							m := groupsMemo.Get()
							g, ok := m.groupByKey[groupKey]
							return m.cluster, g, ok
						},
						func() (*kube.Cluster, podGroup, bool) {
							m := groupsMemo.Peek()
							if m == nil {
								return nil, podGroup{}, false
							}
							g, ok := m.groupByKey[groupKey]
							return m.cluster, g, ok
						},
						func(pk string) (*kube.Cluster, kube.Pod, bool) {
							m := groupsMemo.Get()
							p, ok := m.podByKey[pk]
							return m.cluster, p, ok
						},
						func(pk string) (*kube.Cluster, kube.Pod, bool) {
							m := groupsMemo.Peek()
							if m == nil {
								return nil, kube.Pod{}, false
							}
							p, ok := m.podByKey[pk]
							return m.cluster, p, ok
						},
						podKey,
						lk.compact,
						tracks,
					)
				})
			})
		}, func() {
			a.podFooterReactive(func() ([]podGroup, int) {
				m := groupsMemo.Get()
				return m.groups, m.shownCount
			}, func() ([]podGroup, int) {
				m := groupsMemo.Peek()
				if m == nil {
					return nil, 0
				}
				return m.groups, m.shownCount
			})
		}, selectedUID, func(uid string) {
			cur := currentCluster()
			if cur == nil {
				return
			}
			if idx := slices.IndexFunc(cur.Pods, func(p kube.Pod) bool { return p.UID == uid }); idx >= 0 {
				a.podDetail(cur, cur.Pods[idx])
			}
		})
	})
	type bulkKey struct {
		idsKey      string
		blocked     bool
		restartable bool
		hasKubectl  bool
	}
	ui.DynamicOn(func() bulkKey {
		a.readKube()
		a.readOps()
		a.readSnap()
		_, _, _, selected := compute(currentCluster())
		if len(selected) == 0 {
			return bulkKey{}
		}
		ids := make([]string, len(selected))
		restartable := true
		for i, t := range selected {
			ids[i] = t.ref.UID
			restartable = restartable && t.restart
		}
		return bulkKey{
			idsKey:      strings.Join(ids, "\x00"),
			blocked:     s.bulk.busy || a.op.running(),
			restartable: restartable,
			hasKubectl:  selected[0].ref.Kubectl != "",
		}
	}, func(k bulkKey) {
		if k.idsKey == "" {
			return
		}
		selected := ui.Untrack(func() []kubeBulkTarget {
			_, _, _, sel := compute(currentCluster())
			return sel
		})
		a.kubeBulkBar(selected)
	})
}

// podGroupRows are a group's header, and its pods while it is open; a
// lone pod nothing owns has no header. The header sits on the table's
// subtle tone and its pods hang under it from a guide line, so the two
// do not read as one.
func (a *App) podGroupRows(
	groupKey string,
	currentGroup, peekGroup func() (*kube.Cluster, podGroup, bool),
	currentPod, peekPod func(string) (*kube.Cluster, kube.Pod, bool),
	podKey func(kube.Pod) string,
	compact bool,
	tracks []style.Track,
) {
	_, initial, ok := peekGroup()
	if !ok {
		return
	}
	if initial.owner.Kind == "" {
		if len(initial.pods) > 0 {
			pk := podKey(initial.pods[0])
			a.podRow(pk, func() (*kube.Cluster, kube.Pod, bool) { return currentPod(pk) }, func() (*kube.Cluster, kube.Pod, bool) { return peekPod(pk) }, false, compact, tracks)
		}
		return
	}
	key := "group-" + groupKey
	isOpen := func() bool {
		a.readKube()
		return a.groupsForced() || a.cluster.toggled[groupKey]
	}
	line := workloadSelectionRow(pal.Line).Style(
		colorFade,
		style.Dynamic(func() style.Attr {
			if isOpen() {
				return style.Background(style.Palette.Background)
			}
			return style.Of()
		}),
	)
	line.Children(func() {
		type groupCheckKey struct {
			hasKubectl bool
			idsKey     string
		}
		ui.Column().Style(style.Width(18), style.NoShrink(true), style.Align(style.Start), style.Justify(style.Center)).Children(func() {
			ui.DynamicOn(func() groupCheckKey {
				a.readSnap()
				_, g, ok := currentGroup()
				_, hasKubectl := cliCopy(a.cliState(), "kubectl")
				if !ok || !hasKubectl {
					return groupCheckKey{hasKubectl: hasKubectl}
				}
				var ids []string
				for _, p := range g.pods {
					if p.UID != "" {
						ids = append(ids, p.UID)
					}
				}
				return groupCheckKey{hasKubectl: true, idsKey: strings.Join(ids, "\x00")}
			}, func(k groupCheckKey) {
				if !k.hasKubectl {
					return
				}
				var ids []string
				if k.idsKey != "" {
					ids = strings.Split(k.idsKey, "\x00")
				}
				a.cluster.bulk.checkbox("group-select", locales.KubeBulkSelect(initial.owner.Name), ids)
			})
		})
		head := resourceGrid(ui.ButtonBase().Key(key), tracks[1:]).Style(style.Grow(1), style.MinWidth(0), style.Padding(9, 0)).
			Label(initial.owner.Kind + " " + initial.owner.Name).OnClick(func() {
			if _, g, ok := peekGroup(); ok {
				a.toggleGroup(g)
			}
		})
		menu := func(m *ui.Menu) {
			cl, g, ok := peekGroup()
			if !ok {
				return
			}
			ref := ui.Untrack(func() ops.KubeResource { return a.podGroupRef(cl, g) })
			var logs func()
			if ref.UID != "" && ref.Kubectl != "" && a.StreamLogs != nil && a.WatchCluster != nil {
				logs = func() { a.openOwnerLogs(ref) }
			}
			a.ownerMenu(g, ref, logs)(m)
		}
		contextMenu(head, menu)
		head.Children(func() {
			ui.Row().Style(style.Gap(8), style.Align(style.Center), style.MinWidth(0)).Children(func() {
				ui.Box().Style(
					style.Width(14),
					style.Height(14),
					style.NoShrink(true),
					style.Align(style.Center),
					style.Justify(style.Center),
					style.Dynamic(func() style.Attr {
						if isOpen() {
							return style.Rotate(90)
						}
						return style.Rotate(0)
					}),
				).Children(func() {
					ui.Icon(Icon("chevron-right")).Style(style.Width(14), style.Height(14), style.TextColor(pal.TextFaint))
				})
				ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
					clippedTip(initial.owner.Name, "", 13, 600)
					clipped(func() string {
						_, g, ok := currentGroup()
						if !ok {
							return ""
						}
						if !compact {
							return g.owner.Kind + " · " + g.namespace + " · " + locales.KubePodCount(len(g.pods))
						}
						return g.owner.Kind + " · " + locales.KubePodCount(len(g.pods))
					}).Style(style.FontSize(11), style.TextColor(pal.TextFaint))
				})
			})
			type groupStatusKey struct {
				count        int
				trouble      int
				allSucceeded bool
			}
			statusKeyFn := func() groupStatusKey {
				_, g, ok := currentGroup()
				if !ok {
					return groupStatusKey{}
				}
				allSucc := g.owner.Kind == "Job" && !slices.ContainsFunc(g.pods, func(p kube.Pod) bool { return p.Phase != "Succeeded" })
				return groupStatusKey{count: len(g.pods), trouble: g.trouble, allSucceeded: allSucc}
			}
			statusTag := func(k groupStatusKey) (string, style.Color, style.Color) {
				switch {
				case k.trouble > 0:
					return locales.KubeGroupNotReady(k.trouble, k.count), pal.DangerSoft, pal.DangerText
				case k.allSucceeded:
					return locales.KubeGroupDone(), pal.Muted, style.Palette.TextMuted
				default:
					return locales.KubeGroupReady(k.count, k.count), pal.SuccessSoft, pal.SuccessText
				}
			}
			if compact {
				ui.DynamicOn(statusKeyFn, func(k groupStatusKey) {
					statusLabel, statusBg, statusFg := statusTag(k)
					a.compactStatus(statusLabel, statusBg, statusFg, nil)
				})
				return
			}
			ui.DynamicOn(statusKeyFn, func(k groupStatusKey) {
				statusLabel, statusBg, statusFg := statusTag(k)
				workloadStatus(statusLabel, statusBg, statusFg)
			})
			type readyKey struct {
				ready int
				total int
			}
			ui.DynamicOn(func() readyKey {
				_, g, ok := currentGroup()
				if !ok {
					return readyKey{}
				}
				ready := 0
				for _, p := range g.pods {
					if !podTrouble(p) {
						ready++
					}
				}
				return readyKey{ready: ready, total: len(g.pods)}
			}, func(k readyKey) {
				ui.Textf("%d/%d", k.ready, k.total).Style(style.Font(FontMono), style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.SingleLine(true)).
					Tooltip(locales.KubeGroupReady(k.ready, k.total))
			})
			ui.Text(func() string {
				_, g, ok := currentGroup()
				if !ok {
					return "0"
				}
				return strconv.Itoa(int(g.total(podRestarts)))
			}).Style(
				style.Font(FontMono), style.FontSize(12), style.SingleLine(true),
				style.Dynamic(func() style.Attr {
					_, g, ok := currentGroup()
					if ok && g.trouble > 0 && g.total(podRestarts) > 0 {
						return style.TextColor(style.Palette.Danger)
					}
					return style.TextColor(style.Palette.TextMuted)
				}),
			)
			type groupAgeKey struct {
				label string
				tip   string
			}
			ui.DynamicOn(func() groupAgeKey {
				_, g, ok := currentGroup()
				if !ok {
					return groupAgeKey{label: "—"}
				}
				newest, oldest := g.newestCreated(), g.oldestCreated()
				if newest.IsZero() {
					return groupAgeKey{label: "—"}
				}
				tip := newest.Local().Format(time.DateTime)
				if len(g.pods) > 1 && !oldest.IsZero() && age(newest) != age(oldest) {
					tip = age(newest) + " – " + age(oldest)
				}
				return groupAgeKey{label: age(newest), tip: tip}
			}, func(k groupAgeKey) {
				if k.label == "—" {
					metricCell("—", pal.TextFaint, "")
					return
				}
				metricCell(k.label, style.Palette.TextMuted, k.tip)
			})
			type groupMetricKey struct {
				sampled bool
				cpu     float64
				mem     float64
				limCPU  float64
				limMem  float64
			}
			computeGroupMetrics := func(g podGroup) (usage *kube.Resources, limits kube.Resources, key groupMetricKey) {
				sampled := true
				for _, p := range g.pods {
					limits.CPU += p.Limits.CPU
					limits.Memory += p.Limits.Memory
					if p.Usage == nil {
						sampled = false
						continue
					}
					if usage == nil {
						usage = &kube.Resources{}
					}
					usage.CPU += p.Usage.CPU
					usage.Memory += p.Usage.Memory
				}
				if !sampled {
					usage = nil
				}
				for _, p := range g.pods {
					if p.Limits.CPU == 0 {
						limits.CPU = 0
					}
					if p.Limits.Memory == 0 {
						limits.Memory = 0
					}
				}
				key = groupMetricKey{sampled: usage != nil, limCPU: limits.CPU, limMem: limits.Memory}
				if usage != nil {
					key.cpu, key.mem = usage.CPU, usage.Memory
				}
				return
			}
			ui.DynamicOn(func() groupMetricKey {
				_, g, ok := currentGroup()
				if !ok {
					return groupMetricKey{}
				}
				_, _, k := computeGroupMetrics(g)
				return k
			}, func(_ groupMetricKey) {
				if _, g, ok := peekGroup(); ok {
					usage, limits, _ := computeGroupMetrics(g)
					podMetricCell(usage, limits, false)
				}
			})
			ui.DynamicOn(func() groupMetricKey {
				_, g, ok := currentGroup()
				if !ok {
					return groupMetricKey{}
				}
				_, _, k := computeGroupMetrics(g)
				return k
			}, func(_ groupMetricKey) {
				if _, g, ok := peekGroup(); ok {
					usage, limits, _ := computeGroupMetrics(g)
					podMetricCell(usage, limits, true)
				}
			})
		})
		ui.DynamicOn(func() bool {
			a.readSnap()
			cl, g, ok := currentGroup()
			if !ok {
				return false
			}
			ref := ui.Untrack(func() ops.KubeResource { return a.podGroupRef(cl, g) })
			return ref.UID != "" && ref.Kubectl != "" && a.StreamLogs != nil && a.WatchCluster != nil
		}, func(hasLogs bool) {
			var logs func()
			if hasLogs {
				logs = func() {
					if cl, g, ok := peekGroup(); ok {
						ref := ui.Untrack(func() ops.KubeResource { return a.podGroupRef(cl, g) })
						if ref.UID != "" && ref.Kubectl != "" {
							a.openOwnerLogs(ref)
						}
					}
				}
			}
			podRowActions(initial.owner.Name, locales.KubeOwnerLogsAll(), compact, logs, menu)
		})
	})
	ui.Show(isOpen, func() {
		// The pods unfold under their header as one block.
		ui.Column().Key(key + "-pods").Children(func() {
			ui.For(func() []string {
				_, g, ok := currentGroup()
				if !ok {
					return nil
				}
				keys := make([]string, len(g.pods))
				for i, p := range g.pods {
					keys[i] = podKey(p)
				}
				return keys
			}, func(k string) string { return k }, func(pk string) {
				a.podRow(pk, func() (*kube.Cluster, kube.Pod, bool) { return currentPod(pk) }, func() (*kube.Cluster, kube.Pod, bool) { return peekPod(pk) }, true, compact, tracks)
			})
		})
	})
}

// podRow is a pod in the list: in full, its columns and what is going on
// with it; compact beside its details, its name and status. A pod of a
// group hangs from the group's guide line.
func (a *App) podRow(
	_ string,
	currentPod, peekPod func() (*kube.Cluster, kube.Pod, bool),
	owned, compact bool,
	tracks []style.Track,
) {
	c := ui.Current()
	s := &a.cluster
	_, initial, ok := peekPod()
	if !ok {
		return
	}
	line := workloadSelectionRow(pal.Line).Style(
		style.MinHeight(kubeRowMinHeight), colorFade,
		style.Dynamic(func() style.Attr {
			_, p, ok := currentPod()
			if !ok {
				return style.Of()
			}
			story, trouble := storyOf(p, nil, c.Now())
			switch {
			case s.pod == p.UID:
				return style.Background(pal.ActiveRow)
			case trouble && story.waiting:
				return style.Of(style.Background(pal.WarningSoft.Alpha(0.35)), style.Hover(style.Background(pal.WarningSoft.Alpha(0.65))))
			case trouble:
				return style.Of(style.Background(pal.DangerSoft.Alpha(0.35)), style.Hover(style.Background(pal.DangerSoft.Alpha(0.65))))
			default:
				return style.Of()
			}
		}),
	)
	line.Children(func() {
		var ids []string
		if initial.UID != "" {
			ids = []string{initial.UID}
		}
		ui.Column().Style(style.Width(18), style.NoShrink(true), style.Align(style.Start), style.Justify(style.Center)).Children(func() {
			ui.Show(func() bool {
				a.readSnap()
				_, hasKubectl := cliCopy(a.cliState(), "kubectl")
				return hasKubectl
			}, func() {
				s.bulk.checkbox("pod-select", locales.KubeBulkSelect(initial.Name), ids)
			})
		})
		if owned {
			// The guide line from the group's chevron down its pods.
			ui.Box().Style(style.Width(2), style.NoShrink(true), style.Margin(0, 4, 0, 6), style.Background(pal.ControlBorder))
		}
		rowPadY := float32(6)
		if !owned {
			rowPadY = 9
		}
		row := ui.ButtonBase().Key("pod-"+initial.UID).Style(style.Direction(style.Vertical), style.Grow(1), style.MinWidth(0), style.Padding(rowPadY, 0), style.Align(style.Stretch), style.Justify(style.Center)).Label(initial.Name).OnClick(func() {
			s.toggleWorkload(&s.pod, initial.UID)
			a.NotifyKube()
		})
		menu := func(m *ui.Menu) {
			cl, p, ok := peekPod()
			if !ok {
				return
			}
			story, _ := storyOf(p, nil, c.Now())
			_, hasKubectl := cliCopy(a.cliState(), "kubectl")
			var logs func()
			if hasKubectl {
				if container := podLogContainer(p, story.crashed); a.StreamLogs != nil && container != "" {
					logs = func() { a.openLogs(p, container, false) }
				}
			}
			ui.Untrack(func() bool {
				a.podMenu(cl, p, logs, story.crashed)(m)
				return true
			})
		}
		contextMenu(row, menu)
		s.revealWorkloadRow(row, initial.UID)
		type podStatusKey struct {
			label   string
			bg, fg  style.Color
			trouble bool
			waiting bool
			title   string
			body    string
		}
		statusKeyFn := func() podStatusKey {
			_, p, ok := currentPod()
			if !ok {
				return podStatusKey{}
			}
			label, bg, fg := podTag(p)
			story, trouble := storyOf(p, nil, c.Now())
			k := podStatusKey{label: label, bg: bg, fg: fg, trouble: trouble, waiting: story.waiting}
			if trouble {
				k.title, k.body = podIssueText(label, story)
			}
			return k
		}
		buildIssue := func(k podStatusKey) *rowIssue {
			if !k.trouble {
				return nil
			}
			sev := issueDanger
			if k.waiting {
				sev = issueWarning
			}
			return &rowIssue{
				key:      "kube-pod:" + initial.UID,
				label:    locales.Details() + " · " + initial.Name,
				severity: sev,
				title:    k.title,
				body:     k.body,
			}
		}
		row.Children(func() {
			resourceGrid(ui.Box(), tracks[1:]).Children(func() {
				if owned {
					ui.Column().Style(style.MinWidth(0), style.Gap(1)).Children(func() {
						name := clippedTip(initial.Name, FontMono, 12.5, 0)
						if compact {
							name.TruncateStart()
						}
					})
				} else {
					ui.Row().Style(style.Gap(8), style.Align(style.Center), style.MinWidth(0)).Children(func() {
						// Reserve the 14px disclosure chevron slot so top-level pod names align with group headers.
						ui.Box().Style(style.Width(14), style.Height(14), style.NoShrink(true))
						ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
							name := clippedTip(initial.Name, "", 13, 600)
							if compact {
								name.TruncateStart()
							}
							meta := "Pod"
							if initial.Namespace != "" {
								meta = "Pod · " + initial.Namespace
							}
							clipped(meta).Style(style.FontSize(11), style.TextColor(pal.TextFaint))
						})
					})
				}
				if compact {
					ui.DynamicOn(statusKeyFn, func(k podStatusKey) {
						a.compactStatus(k.label, k.bg, k.fg, buildIssue(k))
					})
					return
				}
				ui.DynamicOn(statusKeyFn, func(k podStatusKey) {
					a.workloadStatusIssue(k.label, k.bg, k.fg, buildIssue(k))
				})
				readyTxt := ui.Text(func() string {
					_, p, ok := currentPod()
					if !ok {
						return "0/0"
					}
					return strconv.Itoa(p.Ready) + "/" + strconv.Itoa(len(p.Containers))
				}).Style(style.Font(FontMono), style.FontSize(12), style.SingleLine(true))
				if !owned {
					readyTxt.Style(style.TextColor(style.Palette.TextMuted))
				}
				ui.Text(func() string {
					_, p, ok := currentPod()
					if !ok {
						return "0"
					}
					return strconv.Itoa(p.Restarts)
				}).Style(
					style.Font(FontMono), style.FontSize(12), style.SingleLine(true),
					style.Dynamic(func() style.Attr {
						_, p, ok := currentPod()
						if ok && p.Restarts > 0 && podTrouble(p) {
							return style.TextColor(style.Palette.Danger)
						}
						if !owned {
							return style.TextColor(style.Palette.TextMuted)
						}
						return style.Of()
					}),
				)
				ui.DynamicOn(func() string {
					_, p, ok := currentPod()
					if !ok || p.Created.IsZero() {
						return ""
					}
					return age(p.Created)
				}, func(_ string) {
					if _, p, ok := peekPod(); ok {
						ageCell(p.Created, style.Palette.TextMuted)
					}
				})
				type metricKey struct {
					hasUsage bool
					cpu      float64
					mem      float64
					limCPU   float64
					limMem   float64
				}
				podMetricKeyFn := func() metricKey {
					_, p, ok := currentPod()
					if !ok {
						return metricKey{}
					}
					k := metricKey{hasUsage: p.Usage != nil, limCPU: p.Limits.CPU, limMem: p.Limits.Memory}
					if p.Usage != nil {
						k.cpu, k.mem = p.Usage.CPU, p.Usage.Memory
					}
					return k
				}
				ui.DynamicOn(podMetricKeyFn, func(_ metricKey) {
					if _, p, ok := peekPod(); ok {
						podMetricCell(p.Usage, p.Limits, false)
					}
				})
				ui.DynamicOn(podMetricKeyFn, func(_ metricKey) {
					if _, p, ok := peekPod(); ok {
						podMetricCell(p.Usage, p.Limits, true)
					}
				})
			})
		})
		type podActKey struct {
			hasKubectl   bool
			logContainer string
		}
		ui.DynamicOn(func() podActKey {
			a.readSnap()
			_, p, ok := currentPod()
			_, hasKubectl := cliCopy(a.cliState(), "kubectl")
			if !ok || !hasKubectl || a.StreamLogs == nil {
				return podActKey{hasKubectl: hasKubectl}
			}
			story, _ := storyOf(p, nil, c.Now())
			return podActKey{hasKubectl: true, logContainer: podLogContainer(p, story.crashed)}
		}, func(k podActKey) {
			var logs func()
			if k.hasKubectl && k.logContainer != "" {
				container := k.logContainer
				logs = func() {
					if _, p, ok := peekPod(); ok {
						a.openLogs(p, container, false)
					}
				}
			}
			podRowActions(initial.Name, locales.KubeLogsOpen(), compact, logs, menu)
		})
	})
}

func podIssueText(status string, story podStory) (title, body string) {
	lines := make([]string, 0, len(story.facts)+len(story.guesses)+1)
	lines = append(lines, story.facts...)
	lines = append(lines, story.guesses...)
	if len(lines) == 0 && story.detail != "" {
		lines = append(lines, story.detail)
	}
	if len(lines) > 0 {
		return story.title, strings.Join(lines, "\n")
	}
	return status, story.title
}

func podRowActionsWidth(compact bool) float32 {
	if compact {
		return 24
	}
	return 52
}

func podRowActions(name, logLabel string, compact bool, log func(), menu func(*ui.Menu)) {
	ui.Row().Style(style.Width(podRowActionsWidth(compact)), style.NoShrink(true), style.AlignSelf(style.Center), style.Gap(4)).Children(func() {
		if !compact {
			if log != nil {
				iconButton("scroll-text", logLabel+" · "+name).OnClick(log)
			} else {
				ui.Box().Style(style.Width(24), style.NoShrink(true))
			}
		}
		rowMenu(iconButton("ellipsis", locales.MoreActions()+" · "+name), menu)
	})
}

func (a *App) podFooterReactive(currentGroups, peekGroups func() ([]podGroup, int)) {
	s := &a.cluster
	ownedOf := func(groups []podGroup) []podGroup {
		return slices.DeleteFunc(slices.Clone(groups), func(g podGroup) bool { return g.owner.Kind == "" })
	}
	ui.Row().Style(style.Gap(10), style.Padding(8, 14), style.Align(style.Center), style.Background(style.Palette.Background)).Children(func() {
		ui.Text(func() string {
			groups, pods := currentGroups()
			return locales.KubePodsFooter(len(ownedOf(groups)), pods)
		}).Style(style.FontSize(11.5), style.TextColor(style.Palette.TextMuted), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
		ui.Show(func() bool { a.readKube(); return !narrow() && s.pod == "" }, func() {
			ui.Text(locales.KubeRowMenuHint()).Style(style.FontSize(11.5), style.TextColor(pal.TextFaint), style.SingleLine(true))
		})
		ui.Show(func() bool {
			a.readKube()
			groups, _ := currentGroups()
			return len(ownedOf(groups)) > 0 && !a.groupsForced()
		}, func() {
			ui.Button(func() string {
				a.readKube()
				groups, _ := currentGroups()
				owned := ownedOf(groups)
				allOpen := !slices.ContainsFunc(owned, func(g podGroup) bool { return !a.groupOpen(g) })
				if allOpen {
					return locales.KubeCloseAll()
				}
				return locales.KubeOpenAll()
			}).Key("groups-toggle").Style(style.Height(24), style.NoShrink(true)).OnClick(func() {
				groups, _ := peekGroups()
				owned := ownedOf(groups)
				allOpen := !slices.ContainsFunc(owned, func(g podGroup) bool { return !a.groupOpen(g) })
				s.toggled = map[string]bool{}
				if !allOpen {
					for _, g := range owned {
						s.toggled[g.key()] = true
					}
				}
				a.NotifyKube()
			})
		})
	})
}

// clusterEvents are the events of the object whose details show, when
// they were read for it.
func clusterEvents(cl *kube.Cluster, uid string) ([]kube.Event, bool) {
	if uid == "" || cl.EventsOf.UID != uid {
		return nil, false
	}
	return cl.Events, true
}

// podDetail is the chosen pod: what is going on, its containers, facts
// and events.
func (a *App) podDetail(cl *kube.Cluster, p kube.Pod) {
	c := ui.Current()
	s := &a.cluster
	tabSig := boundSignal(
		func() int { a.readKube(); return s.tab },
		func(v int) { s.tab = v; a.NotifyKube() },
	)
	current := func() (*kube.Cluster, kube.Pod) {
		cur := cl
		if s.data != nil {
			cur = s.data
		}
		pod := p
		if cur != nil {
			if idx := slices.IndexFunc(cur.Pods, func(item kube.Pod) bool { return item.UID == p.UID }); idx >= 0 {
				pod = cur.Pods[idx]
			}
		}
		return cur, pod
	}
	ref := a.resourceRef("Pod", p.Namespace, p.Name, p.UID)
	type frameKey struct {
		tab     int
		hasYAML bool
	}
	ui.DynamicOn(func() frameKey {
		a.readKube()
		f := s.resources[ref]
		hasYAML := f != nil && (f.editor != nil || s.tab == 2)
		tab := clampDetailTab(&s.tab, 2, hasYAML)
		return frameKey{tab: tab, hasYAML: hasYAML}
	}, func(fk frameKey) {
		detailFrame(fk.tab, fk.tab == 2, func() {
			type headerKey struct {
				name         string
				label        string
				bg, fg       style.Color
				trouble      bool
				subtitle     string
				ownerKind    string
				ownerName    string
				phase        string
				crashed      string
				containerCnt int
				initCnt      int
				portsKey     string
				eventsText   string
				hasKubectl   bool
				busy         bool
				opRunning    bool
			}
			ui.DynamicOn(func() headerKey {
				a.readKube()
				a.readOps()
				a.readSnap()
				cur, pod := current()
				events, read := clusterEvents(cur, pod.UID)
				story, trouble := storyOf(pod, events, c.Now())
				label, bg, fg := podTag(pod)
				meta := []string{"Pod", pod.Namespace}
				if pod.Node != "" {
					meta = append(meta, locales.KubeOnNode(pod.Node))
				}
				meta = append(meta, locales.KubeCreatedAgo(age(pod.Created)))
				eventsText := ""
				if read && cur.EventsErr == nil {
					eventsText = strconv.Itoa(len(events))
				}
				var pb strings.Builder
				for i, port := range pod.TCPPorts {
					if i > 0 {
						pb.WriteByte(',')
					}
					pb.WriteString(strconv.Itoa(port))
				}
				_, hasKubectl := cliCopy(a.cliState(), "kubectl")
				f := a.cluster.resources[ref]
				return headerKey{
					name:         pod.Name,
					label:        label,
					bg:           bg,
					fg:           fg,
					trouble:      trouble,
					subtitle:     strings.Join(meta, " · "),
					ownerKind:    pod.Owner.Kind,
					ownerName:    pod.Owner.Name,
					phase:        pod.Phase,
					crashed:      story.crashed,
					containerCnt: len(pod.Containers),
					initCnt:      len(pod.InitContainers),
					portsKey:     pb.String(),
					eventsText:   eventsText,
					hasKubectl:   hasKubectl,
					busy:         f != nil && f.busy,
					opRunning:    a.op.running(),
				}
			}, func(hk headerKey) {
				_, pod := current()
				icon, iconColor := "box", style.Palette.TextMuted
				if hk.trouble {
					icon, iconColor = "circle-x", hk.fg
				}
				var extra func()
				if hk.ownerKind != "" {
					extra = func() { a.ownerChip(pod.Namespace, pod.Owner) }
				}
				hasContainers := hk.containerCnt > 0 || hk.initCnt > 0
				hasActions := (ref.Kubectl != "" && ((a.StreamLogs != nil && hasContainers) || (a.OpenKubeShell != nil && hk.containerCnt > 0) || a.RunForward != nil && hk.phase == "Running" || a.BuildPlan != nil)) || (a.StartKubeExec != nil && hk.containerCnt > 0)
				var actions func()
				if hasActions {
					actions = func() {
						if a.StreamLogs != nil && hasContainers {
							container := ""
							switch {
							case hk.crashed != "":
								container = hk.crashed
							case len(pod.Containers) > 0:
								container = pod.Containers[0].Name
							default:
								container = pod.InitContainers[0].Name
							}
							kubeIconAction("scroll-text", locales.KubeLogsOpen()).
								OnClick(func() { a.openLogs(pod, container, false) })
						}
						if a.RunForward != nil && hk.phase == "Running" {
							var ports []forwardPort
							for _, port := range pod.TCPPorts {
								ports = append(ports, forwardPort{port, port, strconv.Itoa(port) + "/TCP"})
							}
							a.forwardButton(pod.UID, "pod", pod.Namespace, pod.Name, ports, true)
						}
						if a.StartKubeExec != nil && len(pod.Containers) > 0 {
							chosen := pod.Containers[0].Name
							if hk.crashed != "" && slices.ContainsFunc(pod.Containers, func(ct kube.Container) bool { return ct.Name == hk.crashed }) {
								chosen = hk.crashed
							}
							kubeIconAction("square-terminal", locales.KubeTermOpen()).
								OnClick(func() { a.openPodTerminal(pod, chosen) })
						}
						a.shellButton(pod, hk.crashed)
						a.resourceActions(ref, 2)
					}
				}
				kubeDetailHeader(kubeDetailHeaderSpec{
					icon:      icon,
					iconColor: iconColor,
					title:     hk.name,
					badge:     &kubeDetailBadge{label: hk.label, bg: hk.bg, fg: hk.fg},
					subtitle:  hk.subtitle,
					extra:     extra,
					onClose: func() {
						s.toggleWorkload(&s.pod, pod.UID)
						a.NotifyKube()
					},
					tabs: func() {
						tabs := []segment{{locales.KubeTabOverview(), ""}, {locales.KubeTabEvents(), hk.eventsText}}
						if fk.hasYAML {
							tabs = append(tabs, segment{locales.KubeResourceYaml(), ""})
						}
						segments("pod-tab", tabSig, tabs)
					},
					actions: actions,
				})
			})
		}, func() {
			if fk.tab == 2 {
				if s.resources[ref] != nil {
					a.resourceEditor(s.resources[ref])
				}
				return
			}
			if fk.tab == 1 {
				type eventsKey struct {
					read     bool
					errStr   string
					count    int
					lastNano int64
					totalCnt int
				}
				ui.DynamicOn(func() eventsKey {
					a.readKube()
					cur, pod := current()
					events, read := clusterEvents(cur, pod.UID)
					var errStr string
					if cur.EventsErr != nil {
						errStr = cur.EventsErr.Error()
					}
					var lastNano int64
					var totalCnt int
					for _, e := range events {
						if n := e.Last.UnixNano(); n > lastNano {
							lastNano = n
						}
						totalCnt += max(e.Count, 1)
					}
					return eventsKey{read: read, errStr: errStr, count: len(events), lastNano: lastNano, totalCnt: totalCnt}
				}, func(_ eventsKey) {
					cur, pod := current()
					events, read := clusterEvents(cur, pod.UID)
					workloadEventList(events, read, cur.EventsErr, 0)
				})
				return
			}
			type overviewKey struct {
				phase       string
				reason      string
				ip          string
				qos         string
				account     string
				node        string
				hasUsage    bool
				cpu, mem    float64
				reqC, reqM  float64
				limC, limM  float64
				ctSig       string
				envSig      string
				lastLine    string
				lastLineOf  kube.Tail
				eventsRead  bool
				eventsErr   string
				eventsCnt   int
				eventsLast  int64
				eventsTotal int
				refCount    int
				labelCount  int
				volCount    int
			}
			ui.DynamicOn(func() overviewKey {
				a.readKube()
				a.readOps()
				cur, pod := current()
				events, read := clusterEvents(cur, pod.UID)
				var cb strings.Builder
				appendCt := func(list []kube.Container) {
					for _, ct := range list {
						cb.WriteString(ct.Name)
						cb.WriteByte('|')
						cb.WriteString(ct.State)
						cb.WriteByte('|')
						cb.WriteString(ct.Reason)
						cb.WriteByte('|')
						cb.WriteString(strconv.FormatBool(ct.Ready))
						cb.WriteByte('|')
						cb.WriteString(strconv.Itoa(ct.Restarts))
						if ct.Usage != nil {
							cb.WriteByte('|')
							cb.WriteString(strconv.FormatFloat(ct.Usage.CPU, 'g', 4, 64))
							cb.WriteByte('/')
							cb.WriteString(strconv.FormatFloat(ct.Usage.Memory, 'g', 4, 64))
						}
						cb.WriteByte(';')
					}
				}
				appendCt(pod.Containers)
				cb.WriteByte('#')
				appendCt(pod.InitContainers)
				var eb strings.Builder
				prefix := pod.UID + "/"
				for k, shown := range s.envShown {
					if shown && strings.HasPrefix(k, prefix) {
						eb.WriteString(k)
						eb.WriteByte(';')
					}
				}
				var eventsErr string
				if cur.EventsErr != nil {
					eventsErr = cur.EventsErr.Error()
				}
				var eventsLast int64
				var eventsTotal int
				for _, e := range events {
					if n := e.Last.UnixNano(); n > eventsLast {
						eventsLast = n
					}
					eventsTotal += max(e.Count, 1)
				}
				k := overviewKey{
					phase:       pod.Phase,
					reason:      pod.Reason,
					ip:          pod.IP,
					qos:         pod.QoS,
					account:     pod.Account,
					node:        pod.Node,
					hasUsage:    pod.Usage != nil,
					reqC:        pod.Requests.CPU,
					reqM:        pod.Requests.Memory,
					limC:        pod.Limits.CPU,
					limM:        pod.Limits.Memory,
					ctSig:       cb.String(),
					envSig:      eb.String(),
					lastLine:    cur.LastLine,
					lastLineOf:  cur.LastLineOf,
					eventsRead:  read,
					eventsErr:   eventsErr,
					eventsCnt:   len(events),
					eventsLast:  eventsLast,
					eventsTotal: eventsTotal,
					refCount:    len(pod.References),
					labelCount:  len(pod.Labels),
					volCount:    len(pod.Volumes),
				}
				if pod.Usage != nil {
					k.cpu, k.mem = pod.Usage.CPU, pod.Usage.Memory
				}
				return k
			}, func(_ overviewKey) {
				cur, pod := current()
				events, read := clusterEvents(cur, pod.UID)
				story, trouble := storyOf(pod, events, c.Now())
				if trouble {
					var actions func()
					if story.crashed != "" {
						tail := kube.Tail{Namespace: pod.Namespace, Pod: pod.Name, Container: story.crashed, Previous: !story.ended}
						if cur.LastLineOf == tail && cur.LastLine != "" {
							story.facts = append(story.facts, locales.KubeWhyLastLine(cur.LastLine))
						}
						if a.StreamLogs != nil && ref.Kubectl != "" {
							label := locales.KubeLogsOpenPrevious()
							if story.ended {
								label = locales.KubeLogsOpenEnded()
							}
							actions = func() {
								ui.Button(label).Key("story-logs").Style(style.Background(style.Palette.Text), style.TextColor(style.Palette.Background), style.BorderColor(style.Palette.Text)).
									OnClick(func() { a.openLogs(pod, story.crashed, !story.ended) })
							}
						}
					}
					storyCard(story, actions)
				}
				detailSection(locales.KubeMetricsUsage())
				workloadMetrics(pod.Usage, pod.Requests, pod.Limits)
				detailSection(locales.KubeContainers(len(pod.Containers)))
				for _, ct := range pod.Containers {
					containerRow(ct)
					containerMetrics(ct)
				}
				if len(pod.InitContainers) > 0 {
					detailSection(locales.KubeMetricsInitContainers())
					for _, ct := range pod.InitContainers {
						containerRow(ct)
						containerMetrics(ct)
					}
				}
				a.podEnv(pod)
				detailSection(locales.KubeFacts())
				facts := [][2]string{{locales.KubePodIP(), pod.IP}, {"QoS", pod.QoS}, {locales.KubePodServiceAccount(), pod.Account}, {locales.KubeNode(), pod.Node}}
				if len(pod.Labels) > 0 {
					keys := slices.Sorted(maps.Keys(pod.Labels))
					labels := keys[0] + "=" + pod.Labels[keys[0]]
					if len(keys) > 1 {
						labels += " +" + strconv.Itoa(len(keys)-1)
					}
					facts = append(facts, [2]string{locales.KubeLabels(), labels})
				}
				if len(pod.Volumes) > 0 {
					facts = append(facts, [2]string{locales.KubeVolumes(), strings.Join(pod.Volumes, " · ")})
				}
				factRows(facts)
				a.resourceRelationships(pod.References, nil)
				ui.Row().Style(style.Padding(14, 16, 0, 16), style.Align(style.Center), style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0)).Children(func() {
					ui.Text(strings.ToUpper(locales.KubeRecentEvents())).Style(style.FontSize(11), style.FontWeight(500), style.TextColor(pal.TextFaint), style.Grow(1))
					if read && len(events) > 3 {
						more := ui.ButtonBase().Key("all-events").Label(locales.KubeAllEvents()).OnClick(func() {
							s.tab = 1
							a.NotifyKube()
						})
						more.Children(func() {
							ui.Text(locales.KubeAllEvents()+" ›").Style(style.FontSize(12), style.TextColor(pal.AccentInk))
						})
					}
				})
				ui.Box().Style(style.Height(6))
				workloadEventList(events, read, cur.EventsErr, 3)
			})
		})
	})
}

type kubeDetailBadge struct {
	label   string
	bg, fg  style.Color
	tooltip string
}

type kubeDetailHeaderSpec struct {
	icon      string
	iconColor style.Color
	title     string
	badge     *kubeDetailBadge
	subtitle  string
	extra     func()
	onClose   func()
	tabs      func()
	actions   func()
}

// kubeDetailHeader renders the shared Kubernetes detail header: resource icon,
// clipped title with status badge beside it, close button, metadata subtitle,
// and an optional bottom row with tabs on the left and compact icon actions on
// the right.
func kubeDetailHeader(spec kubeDetailHeaderSpec) {
	hasBottom := spec.tabs != nil || spec.actions != nil
	padBottom := float32(16)
	if hasBottom {
		padBottom = 12
	}
	ui.Column().Style(style.Gap(6), style.Padding(16, 16, padBottom, 16)).Children(func() {
		ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
			iconColor := spec.iconColor
			if iconColor == (style.Color{}) {
				iconColor = style.Palette.TextMuted
			}
			ui.Icon(Icon(spec.icon)).Style(style.Width(18), style.Height(18), style.NoShrink(true), style.TextColor(iconColor))
			clippedTip(spec.title, "", 16, 500).Style(style.Shrink(1), style.MinWidth(0))
			if spec.badge != nil && spec.badge.label != "" {
				tag := aiTag(spec.badge.label, spec.badge.bg, spec.badge.fg).Style(style.NoShrink(true), style.MaxWidth(156))
				if tip := cmp.Or(spec.badge.tooltip, spec.badge.label); tip != "" {
					tag.Tooltip(tip)
				}
			}
			ui.Box().Style(style.Grow(1))
			if spec.onClose != nil {
				iconButton("x", locales.KubeCloseDetails()).OnClick(spec.onClose)
			}
		})
		if spec.subtitle != "" {
			ui.Text(spec.subtitle).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
		}
		if spec.extra != nil {
			ui.Box().Style(style.Height(2))
			spec.extra()
		}
	})
	if hasBottom {
		ui.Row().Style(style.Gap(6), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Wrap(true), style.MinHeight(podActionHeight), style.Padding(0, 16, 12, 16)).Children(func() {
			if spec.tabs != nil {
				spec.tabs()
			}
			if spec.actions != nil {
				ui.Row().Style(style.Gap(iconActionGap), style.Align(style.Center), style.NoShrink(true)).Children(spec.actions)
			}
		})
	}
}

// detailFrame keeps actions and tabs in reach while the tab's contents scroll
// inside a single clipped 12px island (matching the Databases inspector drawer).
func detailFrame(tab int, editorTab bool, header, body func()) {
	ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Radius(12), style.Overflow(style.Clip), style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(pal.Divider)).Children(func() {
		ui.Column().Style(style.NoShrink(true)).Children(header)
		if editorTab {
			ui.Column().Style(style.Grow(1), style.MinHeight(0)).Children(body)
			return
		}
		ui.ScrollView().Key("detail-tab-"+strconv.Itoa(tab)).Style(style.Grow(1), style.MinHeight(0)).Children(func() {
			ui.Column().Style(style.Padding(0, 0, 12, 0)).Children(body)
		})
	})
}

// storyCard says what is going on with a pod: Kubernetes' facts, what
// Hearth infers from them apart, and Kubernetes' own words; then the
// actions, when there are any.
func storyCard(s podStory, actions func()) {
	bg, fg, icon := pal.DangerSoft, pal.DangerText, "circle-alert"
	if s.waiting {
		bg, fg, icon = pal.WarningSoft, pal.WarningText, "triangle-alert"
	}
	ui.Column().Style(style.Gap(6), style.Margin(0, 16, 6, 16), style.Padding(12, 14), style.Radius(10), style.Background(bg)).Children(func() {
		ui.Row().Style(style.Gap(8), style.Align(style.Start)).Children(func() {
			ui.Icon(Icon(icon)).Style(style.Width(15), style.Height(15), style.NoShrink(true), style.TextColor(fg), style.Margin(1, 0, 0, 0))
			ui.Text(s.title).Style(style.FontSize(13.5), style.FontWeight(500), style.TextColor(fg), style.Grow(1), style.MinWidth(0))
		})
		for _, f := range s.facts {
			ui.Text("• "+f).Style(style.FontSize(12.5), style.TextColor(style.Palette.Text), style.Padding(0, 0, 0, 23))
		}
		for _, g := range s.guesses {
			ui.Text("• "+g).Style(style.FontSize(12.5), style.TextColor(style.Palette.Text), style.Padding(0, 0, 0, 23))
		}
		if len(s.guesses) > 0 {
			ui.Text(locales.KubeWhyGuessNote()).Style(style.FontSize(11.5), style.TextColor(style.Palette.TextMuted), style.Padding(0, 0, 0, 23))
		}
		if !s.known {
			ui.Text(locales.KubeWhyUnknownNote()).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.Padding(0, 0, 0, 23))
		}
		if s.detail != "" {
			ui.Text(s.detail).Style(style.Font(FontMono), style.FontSize(11), style.Padding(7, 10), style.Margin(2, 0, 0, 23), style.Radius(7), style.Background(style.Palette.
				Background.Alpha(0.6))).Selectable()
		}
		if actions != nil {
			ui.Row().Style(style.Gap(8), style.Padding(4, 0, 0, 23)).Children(actions)
		}
	})
}

// containerRow is a container: whether it is ready, its image, restarts
// and state.
func containerRow(ct kube.Container) {
	ui.DynamicOn(narrowReader(), func(isNarrow bool) {
		restartsWidth, stateWidth := float32(136), float32(164)
		if isNarrow {
			restartsWidth, stateWidth = 88, 112
		}
		tracks := []style.Track{style.Fixed(7), style.Fr(1), style.Fixed(restartsWidth), style.Fixed(stateWidth)}
		resourceGrid(ui.Box(), tracks).Style(style.Padding(7, 16)).Children(func() {
			dot := style.Palette.Success
			if !ct.Ready && ct.Reason != "Completed" {
				dot = style.Palette.Danger
			}
			ui.Box().Style(style.Width(7), style.Height(7), style.Radius(4), style.NoShrink(true), style.Background(dot))
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(1)).Children(func() {
				clipped(ct.Name).Style(style.FontSize(13), style.FontWeight(500))
				clippedTip(ct.Image, FontMono, 11, 0).Style(style.TextColor(pal.TextFaint))
			})
			restarts := locales.KubeRestartCount(ct.Restarts)
			if ct.Last != nil {
				restarts += " · " + locales.KubeExitCode(ct.Last.ExitCode)
			}
			color := style.Palette.TextMuted
			if ct.Restarts > 0 && !ct.Ready {
				color = pal.DangerText
			}
			clipped(restarts).Style(style.FontSize(12), style.TextColor(color))
			state := ct.Reason
			if state == "" {
				state = containerStateLabel(ct.State)
			}
			switch {
			case state == "":
			case ct.Ready || ct.Reason == "Completed":
				workloadStatus(state, pal.SuccessSoft, pal.SuccessText)
			case ct.State == "running":
				workloadStatus(state, pal.WarningSoft, pal.WarningText)
			default:
				workloadStatus(state, pal.DangerSoft, pal.DangerText)
			}
		})
	})
}

func containerStateLabel(state string) string {
	switch state {
	case "running":
		return locales.KubePodRunning()
	case "waiting":
		return locales.KubeContainerWaiting()
	case "terminated":
		return locales.KubeContainerTerminated()
	default:
		return state
	}
}

// factRows are a resource's facts, a name and a value each, skipping
// those without a value.
func factRows(facts [][2]string) {
	rows := make([]detailFactRow, 0, len(facts))
	for _, f := range facts {
		if f[1] == "" {
			continue
		}
		rows = append(rows, detailFactRow{label: f[0], value: f[1], tooltip: f[1]})
	}
	detailFactsCard(rows)
}

func workloadEventList(events []kube.Event, read bool, err error, limit int) {
	if read && err != nil {
		ui.Column().Style(style.Padding(4, 16)).Children(func() { warningRow(err.Error()) })
		return
	}
	eventList(events, read, limit)
}

// eventList lists an object's events, newest first, at most limit of
// them unless limit is 0; read is false while they are being read.
func eventList(events []kube.Event, read bool, limit int) {
	switch {
	case !read:
		ui.Row().Style(style.Gap(8), style.Padding(4, 16), style.Align(style.Center)).Children(func() {
			ui.Spinner().Style(style.Width(12), style.Height(12))
			ui.Text(locales.KubeReadingEvents()).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
		})
		return
	case len(events) == 0:
		ui.Text(locales.KubeNoEvents()).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.Padding(4, 16))
		return
	}
	if limit > 0 && len(events) > limit {
		events = events[:limit]
	}
	ui.DynamicOn(narrowReader(), func(isNarrow bool) {
		reasonWidth, timeWidth := float32(112), float32(104)
		if isNarrow {
			reasonWidth, timeWidth = 88, 92
		}
		tracks := []style.Track{style.Fixed(reasonWidth), style.Fr(1), style.Fixed(timeWidth)}
		for i, e := range events {
			row := resourceGrid(ui.Box(), tracks).Style(style.Padding(6, 16), style.Align(style.Start))
			if i < len(events)-1 {
				row.Style(style.BorderWidth(0, 0, 1, 0), style.BorderColor(pal.Line))
			}
			row.Children(func() {
				if e.Type == "Warning" {
					workloadStatus(e.Reason, pal.WarningSoft, pal.WarningText)
				} else {
					workloadStatus(e.Reason, pal.Muted, style.Palette.TextMuted)
				}
				ui.Text(e.Message).Style(style.FontSize(12.5), style.MinWidth(0)).Selectable()
				when := age(e.Last)
				if e.Count > 1 {
					when = locales.KubeEventRepeated(e.Count, when)
				}
				ui.Text(when).Style(style.SingleLine(true), style.FontSize(11.5), style.TextColor(pal.TextFaint), style.TextAlign(style.End)).Tooltip(e.Last.Local().Format(time.DateTime))
			})
		}
	})
}
