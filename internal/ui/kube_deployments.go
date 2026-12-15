package ui

import (
	"cmp"

	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/kube"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/locales"
)

// The Deployment list's tabs.
const (
	deploymentsAll = iota
	deploymentsTrouble
	deploymentsRolling
	deploymentsStopped
)

// rolling reports a Deployment whose pods are not all of its current
// revision yet.
func rolling(d kube.Deployment) bool {
	return !d.Paused && d.Replicas > 0 && (d.Updated < d.Replicas || d.Pods > d.Replicas)
}

func deploymentShows(tab int, d kube.Deployment) bool {
	switch tab {
	case deploymentsTrouble:
		return deploymentTrouble(d)
	case deploymentsRolling:
		return rolling(d)
	case deploymentsStopped:
		return d.Replicas == 0
	}
	return true
}

// deploymentTag is a Deployment's status as its tag says it, and the
// tag's colors.
func deploymentTag(d kube.Deployment) (label string, bg, fg style.Color) {
	switch {
	case d.Replicas == 0:
		return locales.KubeClusterScaledDown(), pal.Muted, style.Palette.TextMuted
	case d.Paused:
		return locales.KubePaused(), pal.WarningSoft, pal.WarningText
	case rolling(d) && d.Stalled == "":
		return locales.KubeRollingOut(d.Updated, d.Replicas), pal.WarningSoft, pal.WarningText
	case deploymentTrouble(d):
		return locales.KubeGroupReady(d.Ready, d.Replicas), pal.DangerSoft, pal.DangerText
	}
	return locales.KubeGroupReady(d.Ready, d.Replicas), pal.SuccessSoft, pal.SuccessText
}

// deploymentsView is the Deployments tab: the list, and the chosen one's
// details beside it.
func (a *App) deploymentsView(cl *kube.Cluster) {
	s := &a.cluster
	currentCluster := func() *kube.Cluster {
		if s.data != nil {
			return s.data
		}
		return cl
	}
	filterSig := boundSignal(
		func() int { a.readKube(); return s.deploymentFilter },
		func(v int) { s.deploymentFilter = v; a.NotifyKube() },
	)
	querySig := boundSignal(
		func() string { a.readKube(); return s.query },
		func(v string) { s.query = v; a.NotifyKube() },
	)
	compute := func(cur *kube.Cluster) (counts [4]int, shown []kube.Deployment, ids []string, selected []kubeBulkTarget) {
		if cur == nil {
			return
		}
		query := strings.ToLower(strings.TrimSpace(s.query))
		for _, d := range cur.Deployments {
			if s.bulk.selected[d.UID] {
				selected = append(selected, kubeBulkTarget{a.resourceRef("Deployment", d.Namespace, d.Name, d.UID), !d.Paused})
			}
			for tab := range counts {
				if deploymentShows(tab, d) {
					counts[tab]++
				}
			}
			if deploymentShows(s.deploymentFilter, d) && strings.Contains(strings.ToLower(d.Namespace+"/"+d.Name), query) {
				shown = append(shown, d)
				if d.UID != "" {
					ids = append(ids, d.UID)
				}
			}
		}
		slices.SortStableFunc(shown, func(x, y kube.Deployment) int {
			if tx, ty := deploymentTrouble(x), deploymentTrouble(y); tx != ty {
				if tx {
					return -1
				}
				return 1
			}
			return strings.Compare(x.Namespace+"/"+x.Name, y.Namespace+"/"+y.Name)
		})
		sort := s.sortOf(kindDeployments)
		sortRows(*sort, shown, map[string]func(x, y kube.Deployment) int{
			"name":   func(x, y kube.Deployment) int { return cmp.Compare(x.Name, y.Name) },
			"status": func(x, y kube.Deployment) int { return cmp.Compare(deploymentReadyShare(x), deploymentReadyShare(y)) },
			"ready":  func(x, y kube.Deployment) int { return cmp.Compare(x.Ready, y.Ready) },
			"updated": func(x, y kube.Deployment) int {
				return cmp.Compare(x.Updated, y.Updated)
			},
			"image": func(x, y kube.Deployment) int { return cmp.Compare(imageTag(x.Images), imageTag(y.Images)) },
			"age":   func(x, y kube.Deployment) int { return y.Created.Compare(x.Created) },
		})
		return
	}
	kubeToolbar(func() {
		ui.DynamicOn(func() [4]int {
			a.readKube()
			counts, _, _, _ := compute(currentCluster())
			return counts
		}, func(counts [4]int) {
			segments("deployment-filter", filterSig, []segment{
				{locales.TabAll(), strconv.Itoa(counts[deploymentsAll])},
				{locales.KubePodsTrouble(), strconv.Itoa(counts[deploymentsTrouble])},
				{locales.KubeDeploymentsRolling(), strconv.Itoa(counts[deploymentsRolling])},
				{locales.KubeDeploymentsStopped(), strconv.Itoa(counts[deploymentsStopped])},
			})
		})
	}, func() {
		kubeSearchField("cluster-query", querySig, &s.queryField, locales.KubeDeploymentsSearch())
	})
	ui.Show(func() bool {
		a.readKube()
		cur := currentCluster()
		if cur == nil || s.deployment == "" {
			return false
		}
		return slices.IndexFunc(cur.Deployments, func(d kube.Deployment) bool { return d.UID == s.deployment }) < 0
	}, func() {
		toolNote(locales.KubeDeploymentGone())
	})
	selectedUID := func() string {
		a.readKube()
		cur := currentCluster()
		if cur == nil {
			return ""
		}
		if idx := slices.IndexFunc(cur.Deployments, func(d kube.Deployment) bool { return d.UID == s.deployment }); idx >= 0 {
			return cur.Deployments[idx].UID
		}
		return ""
	}
	deploymentTracks := func(compact, isNarrow bool) []style.Track {
		columns := compactWorkloadTracks
		if !compact {
			if isNarrow {
				columns = []style.Track{style.Fr(1), style.Fixed(98), style.Fixed(48), style.Fixed(68), style.Fixed(142), style.Fixed(50)}
			} else {
				columns = []style.Track{style.Fr(1), style.Fixed(152), style.Fixed(56), style.Fixed(76), style.Fixed(194), style.Fixed(60)}
			}
		}
		return append([]style.Track{style.Fixed(18)}, columns...)
	}
	ui.DynamicOn(func() bool {
		a.readKube()
		cur := currentCluster()
		return cur == nil || len(cur.Deployments) == 0
	}, func(empty bool) {
		if empty {
			toolNote(locales.KubeClusterNoDeployments())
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
		type deploymentsListModel struct {
			keys  []string
			byKey map[string]kube.Deployment
		}
		depKey := func(d kube.Deployment) string {
			if d.UID != "" {
				return d.UID
			}
			return d.Namespace + "/" + d.Name
		}
		listMemo := ui.NewMemo(func() *deploymentsListModel {
			a.readKube()
			_, shown, _, _ := compute(currentCluster())
			keys := make([]string, len(shown))
			byKey := make(map[string]kube.Deployment, len(shown))
			for i, d := range shown {
				k := depKey(d)
				keys[i] = k
				byKey[k] = d
			}
			return &deploymentsListModel{keys: keys, byKey: byKey}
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
					sort:       *s.sortOf(kindDeployments),
					hasKubectl: hasKubectl,
					idsKey:     strings.Join(ids, "\x00"),
				}
			}, func(k headKey) {
				var ids []string
				if k.idsKey != "" {
					ids = strings.Split(k.idsKey, "\x00")
				}
				tracks := deploymentTracks(k.compact, k.narrow)
				sort := s.sortOf(kindDeployments)
				headers := []sortColumn{sortCol(locales.KubeClusterName(), "name"), {}}
				if !k.compact {
					headers = []sortColumn{
						sortCol(locales.KubeClusterName(), "name"), sortCol(locales.KubeClusterStatus(), "status"),
						sortCol(locales.KubeClusterReady(), "ready"), sortCol(locales.KubeClusterUpdated(), "updated"),
						sortCol(locales.KubeImage(), "image"), sortColRight(locales.KubeClusterAge(), "age"),
					}
				}
				sortHead(append(tracks, style.Fixed(podRowActionsWidth(k.compact))), func() {
					if k.hasKubectl {
						s.bulk.checkbox("deployments-select-all", locales.KubeBulkSelectAll(), ids)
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
				tracks := deploymentTracks(lk.compact, lk.narrow)
				ui.For(func() []string {
					return listMemo.Get().keys
				}, func(k string) string { return k }, func(rowKey string) {
					a.deploymentRow(rowKey, func() (kube.Deployment, bool) {
						d, ok := listMemo.Get().byKey[rowKey]
						return d, ok
					}, func() (kube.Deployment, bool) {
						m := listMemo.Peek()
						if m == nil {
							return kube.Deployment{}, false
						}
						d, ok := m.byKey[rowKey]
						return d, ok
					}, lk.compact, tracks)
				})
			})
		}, nil, selectedUID, func(uid string) {
			cur := currentCluster()
			if cur == nil {
				return
			}
			if idx := slices.IndexFunc(cur.Deployments, func(d kube.Deployment) bool { return d.UID == uid }); idx >= 0 {
				a.deploymentDetail(cur, cur.Deployments[idx])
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

func (a *App) deploymentRow(rowKey string, currentDep, peekDep func() (kube.Deployment, bool), compact bool, tracks []style.Track) {
	s := &a.cluster
	initial, _ := peekDep()
	line := workloadSelectionRow(pal.Line).Key("deployment-row-" + rowKey).Style(style.Dynamic(func() style.Attr {
		a.readKube()
		if initial.UID != "" && s.deployment == initial.UID {
			return style.Background(pal.ActiveRow)
		}
		return style.Of()
	}))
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
				s.bulk.checkbox("deployment-select", locales.KubeBulkSelect(initial.Name), ids)
			})
		})
		row := resourceGrid(ui.ButtonBase().Key("deployment-"+initial.UID), tracks[1:]).
			Style(style.Padding(6, 0), style.MinHeight(kubeRowMinHeight), style.Grow(1), style.MinWidth(0)).Label(initial.Name).
			OnClick(func() {
				s.toggleWorkload(&s.deployment, initial.UID)
				a.NotifyKube()
			})
		menu := func(m *ui.Menu) {
			curRef := ui.Untrack(func() ops.KubeResource {
				return a.resourceRef("Deployment", initial.Namespace, initial.Name, initial.UID)
			})
			m.Item(locales.KubeCopyName()).Icon(menuIcon("copy")).OnClick(func() {
				copyName(curRef.Name)
			})
			if curRef.Kubectl != "" && a.StreamLogs != nil && a.WatchCluster != nil {
				m.Item(locales.KubeOwnerLogsAll()).Icon(menuIcon("scroll-text")).OnClick(func() { a.openOwnerLogs(curRef) })
			}
			a.resourceMenuItems(m, curRef)
		}
		contextMenu(row, menu)
		s.revealWorkloadRow(row, initial.UID)
		type statusKey struct {
			label string
			bg    style.Color
			fg    style.Color
		}
		row.Children(func() {
			ui.Column().Style(style.MinWidth(0), style.Gap(1)).Children(func() {
				clippedTip(initial.Name, "", 13, 500)
				if !compact {
					ui.Text(initial.Namespace).Style(style.FontSize(10.5), style.TextColor(pal.TextFaint), style.SingleLine(true))
				}
			})
			if compact {
				ui.DynamicOn(func() statusKey {
					d, ok := currentDep()
					if !ok {
						return statusKey{}
					}
					label, bg, fg := deploymentTag(d)
					return statusKey{label: label, bg: bg, fg: fg}
				}, func(k statusKey) {
					a.compactStatus(k.label, k.bg, k.fg, nil)
				})
				return
			}
			ui.DynamicOn(func() statusKey {
				d, ok := currentDep()
				if !ok {
					return statusKey{}
				}
				label, bg, fg := deploymentTag(d)
				return statusKey{label: label, bg: bg, fg: fg}
			}, func(k statusKey) {
				workloadStatus(k.label, k.bg, k.fg)
			})
			ui.Text(func() string {
				d, ok := currentDep()
				if !ok {
					return "0/0"
				}
				return strconv.Itoa(d.Ready) + "/" + strconv.Itoa(d.Replicas)
			}).Style(style.Font(FontMono), style.FontSize(12), style.SingleLine(true))
			ui.Text(func() string {
				d, ok := currentDep()
				if !ok {
					return "0"
				}
				return strconv.Itoa(d.Updated)
			}).Style(style.Font(FontMono), style.FontSize(12), style.SingleLine(true))
			ui.DynamicOn(func() string {
				d, ok := currentDep()
				if !ok {
					return ""
				}
				return strings.Join(d.Images, "\n")
			}, func(joined string) {
				var images []string
				if joined != "" {
					images = strings.Split(joined, "\n")
				}
				clipped(imageTag(images)).Style(style.Font(FontMono), style.FontSize(11.5), style.TextColor(style.Palette.TextMuted)).Tooltip(joined)
			})
			ui.DynamicOn(func() string {
				d, ok := currentDep()
				if !ok || d.Created.IsZero() {
					return ""
				}
				return age(d.Created)
			}, func(_ string) {
				if d, ok := peekDep(); ok {
					ageCell(d.Created, style.Palette.TextMuted)
				}
			})
		})
		ui.DynamicOn(func() bool {
			a.readSnap()
			_, hasKubectl := cliCopy(a.cliState(), "kubectl")
			return hasKubectl
		}, func(hasKubectl bool) {
			var curLogs func()
			if hasKubectl && a.StreamLogs != nil && a.WatchCluster != nil {
				curRef := ui.Untrack(func() ops.KubeResource {
					return a.resourceRef("Deployment", initial.Namespace, initial.Name, initial.UID)
				})
				if curRef.Kubectl != "" {
					curLogs = func() { a.openOwnerLogs(curRef) }
				}
			}
			podRowActions(initial.Name, locales.KubeOwnerLogsAll(), compact, curLogs, menu)
		})
	})
}

// deploymentDetail is the chosen Deployment: what keeps it from being
// ready, its replicas and revisions, its pods and events.
func (a *App) deploymentDetail(cl *kube.Cluster, d kube.Deployment) {
	c := ui.Current()
	s := &a.cluster
	tabSig := boundSignal(
		func() int { a.readKube(); return s.tab },
		func(v int) { s.tab = v; a.NotifyKube() },
	)
	current := func() (*kube.Cluster, kube.Deployment) {
		cur := cl
		if s.data != nil {
			cur = s.data
		}
		dep := d
		if cur != nil {
			if idx := slices.IndexFunc(cur.Deployments, func(item kube.Deployment) bool { return item.UID == d.UID }); idx >= 0 {
				dep = cur.Deployments[idx]
			}
		}
		return cur, dep
	}
	ref := a.resourceRef("Deployment", d.Namespace, d.Name, d.UID)
	type frameKey struct {
		tab     int
		hasYAML bool
	}
	ui.DynamicOn(func() frameKey {
		a.readKube()
		f := s.resources[ref]
		hasYAML := f != nil && (f.editor != nil || s.tab == 3)
		tab := clampDetailTab(&s.tab, 3, hasYAML)
		return frameKey{tab: tab, hasYAML: hasYAML}
	}, func(fk frameKey) {
		detailFrame(fk.tab, fk.tab == 3, func() {
			type headerKey struct {
				name       string
				label      string
				bg, fg     style.Color
				subtitle   string
				paused     bool
				podsCount  int
				eventsText string
				busy       bool
				opRunning  bool
			}
			ui.DynamicOn(func() headerKey {
				a.readKube()
				a.readOps()
				cur, dep := current()
				events, read := clusterEvents(cur, dep.UID)
				podsCount := 0
				for _, p := range cur.Pods {
					if p.Namespace == dep.Namespace && p.Owner == (kube.Owner{Kind: "Deployment", Name: dep.Name}) {
						podsCount++
					}
				}
				label, bg, fg := deploymentTag(dep)
				meta := []string{"Deployment", dep.Namespace}
				meta = append(meta, dep.Images...)
				if dep.Revision > 0 {
					meta = append(meta, locales.KubeRevision(dep.Revision))
				}
				meta = append(meta, locales.KubeCreatedAgo(age(dep.Created)))
				eventsText := ""
				if read && cur.EventsErr == nil {
					eventsText = strconv.Itoa(len(events))
				}
				f := a.cluster.resources[ref]
				return headerKey{
					name:       dep.Name,
					label:      label,
					bg:         bg,
					fg:         fg,
					subtitle:   strings.Join(meta, " · "),
					paused:     dep.Paused,
					podsCount:  podsCount,
					eventsText: eventsText,
					busy:       f != nil && f.busy,
					opRunning:  a.op.running(),
				}
			}, func(hk headerKey) {
				_, dep := current()
				hasActions := ref.Kubectl != "" && (a.BuildPlan != nil || a.StreamLogs != nil && a.WatchCluster != nil)
				var actions func()
				if hasActions {
					actions = func() {
						a.ownerLogsButton(ref)
						if a.BuildPlan != nil {
							a.deploymentRestart(ref, hk.paused)
						}
						a.resourceActions(ref, 3)
					}
				}
				kubeDetailHeader(kubeDetailHeaderSpec{
					icon:     "boxes",
					title:    hk.name,
					badge:    &kubeDetailBadge{label: hk.label, bg: hk.bg, fg: hk.fg},
					subtitle: hk.subtitle,
					onClose: func() {
						s.toggleWorkload(&s.deployment, dep.UID)
						a.NotifyKube()
					},
					tabs: func() {
						tabs := []segment{{locales.KubeTabOverview(), ""}, {"Pods", strconv.Itoa(hk.podsCount)}, {locales.KubeTabEvents(), hk.eventsText}}
						if fk.hasYAML {
							tabs = append(tabs, segment{locales.KubeResourceYaml(), ""})
						}
						segments("deployment-tab", tabSig, tabs)
					},
					actions: actions,
				})
			})
		}, func() {
			if fk.tab == 3 {
				if s.resources[ref] != nil {
					a.resourceEditor(s.resources[ref])
				}
				return
			}
			ownedPods := func(cur *kube.Cluster, dep kube.Deployment) []kube.Pod {
				var pods []kube.Pod
				for _, p := range cur.Pods {
					if p.Namespace == dep.Namespace && p.Owner == (kube.Owner{Kind: "Deployment", Name: dep.Name}) {
						pods = append(pods, p)
					}
				}
				slices.SortFunc(pods, troubleFirst)
				return pods
			}
			if fk.tab == 1 {
				type ownedPodsModel struct {
					keys  []string
					byKey map[string]kube.Pod
				}
				podsMemo := ui.NewMemo(func() *ownedPodsModel {
					a.readKube()
					cur, dep := current()
					pods := ownedPods(cur, dep)
					keys := make([]string, len(pods))
					byKey := make(map[string]kube.Pod, len(pods))
					for i, p := range pods {
						k := p.UID
						if k == "" {
							k = p.Namespace + "/" + p.Name
						}
						keys[i] = k
						byKey[k] = p
					}
					return &ownedPodsModel{keys: keys, byKey: byKey}
				})
				ui.For(func() []string {
					return podsMemo.Get().keys
				}, func(k string) string { return k }, func(k string) {
					ui.DynamicOn(func() string {
						p, ok := podsMemo.Get().byKey[k]
						if !ok {
							return ""
						}
						label, _, _ := podTag(p)
						return p.Name + "|" + strconv.Itoa(p.Ready) + "/" + strconv.Itoa(len(p.Containers)) + "|" + label
					}, func(_ string) {
						if m := podsMemo.Peek(); m != nil {
							if p, ok := m.byKey[k]; ok {
								a.ownedPodRow(p)
							}
						}
					})
				})
				ui.Show(func() bool {
					return len(podsMemo.Get().keys) == 0
				}, func() {
					ui.Text(locales.KubeNoOwnedPods()).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.Padding(4, 16))
				})
				return
			}
			if fk.tab == 2 {
				type eventsKey struct {
					read     bool
					errStr   string
					count    int
					lastNano int64
					totalCnt int
					narrow   bool
				}
				ui.DynamicOn(func() eventsKey {
					a.readKube()
					cur, dep := current()
					events, read := clusterEvents(cur, dep.UID)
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
					return eventsKey{read: read, errStr: errStr, count: len(events), lastNano: lastNano, totalCnt: totalCnt, narrow: narrow()}
				}, func(_ eventsKey) {
					cur, dep := current()
					events, read := clusterEvents(cur, dep.UID)
					workloadEventList(events, read, cur.EventsErr, 0)
				})
				return
			}
			type overviewKey struct {
				stalled    string
				paused     bool
				replicas   int
				ready      int
				updated    int
				available  int
				pods       int
				strategy   string
				revision   int
				revSig     string
				troubleSig string
				relCount   int
				relErrs    int
				busy       bool
				opRunning  bool
			}
			ui.DynamicOn(func() overviewKey {
				a.readKube()
				a.readOps()
				cur, dep := current()
				pods := ownedPods(cur, dep)
				trouble := slices.DeleteFunc(slices.Clone(pods), func(p kube.Pod) bool { return !podTrouble(p) })
				var tb strings.Builder
				for i, p := range trouble[:min(len(trouble), 3)] {
					if i > 0 {
						tb.WriteByte('\x00')
					}
					story, _ := storyOf(p, nil, c.Now())
					tb.WriteString(p.UID)
					tb.WriteByte('|')
					tb.WriteString(story.line())
				}
				var rb strings.Builder
				for i, rev := range dep.Revisions {
					if i > 0 {
						rb.WriteByte('\x00')
					}
					rb.WriteString(rev.Name)
					rb.WriteByte('|')
					rb.WriteString(strconv.Itoa(rev.Number))
					rb.WriteByte('|')
					rb.WriteString(strconv.Itoa(rev.Pods))
					rb.WriteByte('|')
					rb.WriteString(age(rev.Created))
				}
				relations := relationshipsFor(cur, dep.Namespace, dep.UID)
				f := a.cluster.resources[ref]
				return overviewKey{
					stalled:    dep.Stalled,
					paused:     dep.Paused,
					replicas:   dep.Replicas,
					ready:      dep.Ready,
					updated:    dep.Updated,
					available:  dep.Available,
					pods:       dep.Pods,
					strategy:   dep.Strategy,
					revision:   dep.Revision,
					revSig:     rb.String(),
					troubleSig: strconv.Itoa(len(trouble)) + "/" + strconv.Itoa(len(pods)) + "|" + tb.String(),
					relCount:   len(relations.Links),
					relErrs:    len(relations.Errors),
					busy:       f != nil && f.busy,
					opRunning:  a.op.running(),
				}
			}, func(_ overviewKey) {
				cur, dep := current()
				pods := ownedPods(cur, dep)
				if dep.Stalled != "" {
					storyCard(podStory{title: locales.KubeStalled(), detail: dep.Stalled, known: true}, nil)
				}
				trouble := slices.DeleteFunc(slices.Clone(pods), func(p kube.Pod) bool { return !podTrouble(p) })
				if len(trouble) > 0 {
					ui.Column().Style(style.Gap(4), style.Margin(0, 16, 6, 16), style.Padding(10, 14), style.Radius(10), style.Background(pal.DangerSoft)).Children(func() {
						ui.Text(locales.KubePodsNotReady(len(trouble), len(pods))).Style(style.FontSize(13), style.FontWeight(500), style.TextColor(pal.DangerText))
						for _, p := range trouble[:min(len(trouble), 3)] {
							story, _ := storyOf(p, nil, c.Now())
							link := ui.ButtonBase().Key("trouble-" + p.UID).Style(style.AlignSelf(style.Start)).Label(p.Name).OnClick(func() { a.openPod(p) })
							link.Children(func() {
								ui.Text(p.Name+": "+story.line()).Style(style.FontSize(12), style.TextColor(style.Palette.Text))
							})
						}
					})
				}
				a.deploymentScale(ref, dep)
				a.deploymentPause(ref, dep.Paused)
				a.deploymentRevisions(ref, dep)
				detailSection(locales.KubeReplicas())
				facts := [][2]string{
					{locales.KubeWanted(), strconv.Itoa(dep.Replicas)},
					{locales.KubeReadyCount(), strconv.Itoa(dep.Ready)},
					{locales.KubeUpdatedCount(), strconv.Itoa(dep.Updated)},
					{locales.KubeAvailableCount(), strconv.Itoa(dep.Available)},
				}
				if dep.Pods != dep.Replicas {
					facts = append(facts, [2]string{locales.KubeAllPods(), strconv.Itoa(dep.Pods)})
				}
				facts = append(facts, [2]string{locales.KubeStrategy(), dep.Strategy})
				factRows(facts)
				relations := relationshipsFor(cur, dep.Namespace, dep.UID)
				a.resourceRelationships(relations.Links, relations.Errors)
			})
		})
	})
}

// ownedPodRow is a Deployment's pod in its details, opening the pod's.
func (a *App) ownedPodRow(p kube.Pod) {
	label, bg, fg := podTag(p)
	row := ui.ButtonBase().Key("owned-"+p.UID).Style(style.Gap(10), style.Padding(7, 16), style.Align(style.Center)).Label(p.Name).OnClick(func() { a.openPod(p) })
	row.Style(style.Hover(style.Background(pal.RowHover)))
	row.Children(func() {
		clipped(p.Name).Style(style.Font(FontMono), style.FontSize(12.5), style.Grow(1), style.MinWidth(0))
		ui.Textf("%d/%d", p.Ready, len(p.Containers)).Style(style.Font(FontMono), style.FontSize(12), style.NoShrink(true))
		aiTag(label, bg, fg).Style(style.NoShrink(true))
	})
}

// openPod shows the pod's details on the Pods tab, its group open and its
// row in view.
func (a *App) openPod(p kube.Pod) {
	s := &a.cluster
	s.kind, s.query, s.podFilter, s.resourceLink = kindPods, "", podsAll, resourceLink{}
	s.pod, s.tab, s.revealWorkload = p.UID, 0, p.UID
	if p.Owner.Kind != "" {
		if s.toggled == nil {
			s.toggled = map[string]bool{}
		}
		s.toggled[podGroup{namespace: p.Namespace, owner: p.Owner}.key()] = true
	}
	a.NotifyKube()
}

func deploymentReadyShare(d kube.Deployment) float64 {
	if d.Replicas == 0 {
		return 1
	}
	return float64(d.Ready) / float64(d.Replicas)
}

// imageTag is the Deployment's image as its column shows it: the last
// part of the first image's path, with its tag, and how many more.
func imageTag(images []string) string {
	if len(images) == 0 {
		return "—"
	}
	tag := images[0]
	if i := strings.LastIndex(tag, "/"); i >= 0 {
		tag = tag[i+1:]
	}
	if len(images) > 1 {
		tag += " +" + strconv.Itoa(len(images)-1)
	}
	return tag
}
