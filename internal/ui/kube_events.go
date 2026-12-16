package ui

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/kube"
	"github.com/Blinks44/hearth/locales"
)

const (
	eventsFilterAll = iota
	eventsFilterWarning
	eventsFilterNormal
)

type eventsViewState struct {
	filter    int
	kindLabel string
	query     string
}

func (a *App) eventsView(events []kube.Event) {
	c := ui.Current()
	st := &a.cluster.events
	currentEvents := func() []kube.Event {
		if a.cluster.data != nil && a.cluster.data.EventsList != nil {
			return a.cluster.data.EventsList
		}
		return events
	}
	filterSig := boundSignal(
		func() int { a.readKube(); return st.filter },
		func(v int) { st.filter = v; a.NotifyKube() },
	)
	kindSig := boundSignal(
		func() string { a.readKube(); return st.kindLabel },
		func(v string) { st.kindLabel = v; a.NotifyKube() },
	)
	querySig := boundSignal(
		func() string { a.readKube(); return st.query },
		func(v string) { st.query = v; a.NotifyKube() },
	)
	compute := func(evs []kube.Event) (kindOptions []string, counts [3]int, shown []kube.Event) {
		allKindsLabel := locales.KubeEventsAllKinds()
		kindSet := make(map[string]bool)
		for _, ev := range evs {
			if ev.Object.Kind != "" {
				kindSet[ev.Object.Kind] = true
			}
		}
		kindList := make([]string, 0, len(kindSet)+1)
		for k := range kindSet {
			kindList = append(kindList, k)
		}
		slices.Sort(kindList)
		kindOptions = append([]string{allKindsLabel}, kindList...)
		if st.kindLabel == "" || !slices.Contains(kindOptions, st.kindLabel) {
			st.kindLabel = allKindsLabel
		}
		query := strings.ToLower(strings.TrimSpace(st.query))
		for _, ev := range evs {
			if st.kindLabel != allKindsLabel && ev.Object.Kind != st.kindLabel {
				continue
			}
			isWarn := strings.EqualFold(ev.Type, "Warning")
			counts[eventsFilterAll]++
			if isWarn {
				counts[eventsFilterWarning]++
			} else {
				counts[eventsFilterNormal]++
			}
			if st.filter == eventsFilterWarning && !isWarn {
				continue
			}
			if st.filter == eventsFilterNormal && isWarn {
				continue
			}
			if query != "" {
				hay := strings.ToLower(ev.Reason + " " + ev.Object.Kind + "/" + ev.Object.Name + " " + ev.Namespace + " " + ev.Message)
				if !strings.Contains(hay, query) {
					continue
				}
			}
			shown = append(shown, ev)
		}
		sort := a.cluster.sortOf(kindEvents)
		sortRows(*sort, shown, map[string]func(x, y kube.Event) int{
			"time":   func(x, y kube.Event) int { return y.Last.Compare(x.Last) },
			"type":   func(x, y kube.Event) int { return cmp.Compare(x.Type, y.Type) },
			"reason": func(x, y kube.Event) int { return cmp.Compare(x.Reason, y.Reason) },
			"object": func(x, y kube.Event) int {
				return cmp.Compare(x.Object.Kind+"/"+x.Object.Name, y.Object.Kind+"/"+y.Object.Name)
			},
			"count": func(x, y kube.Event) int { return cmp.Compare(max(x.Count, 1), max(y.Count, 1)) },
		})
		return
	}

	kubeToolbar(func() {
		ui.DynamicOn(func() [3]int {
			a.readKube()
			_, counts, _ := compute(currentEvents())
			return counts
		}, func(counts [3]int) {
			segments("events-filter", filterSig, []segment{
				{locales.TabAll(), strconv.Itoa(counts[eventsFilterAll])},
				{locales.KubeEventsFilterWarning(), strconv.Itoa(counts[eventsFilterWarning])},
				{locales.KubeEventsFilterNormal(), strconv.Itoa(counts[eventsFilterNormal])},
			})
		})
		ui.DynamicOn(func() string {
			a.readKube()
			opts, _, _ := compute(currentEvents())
			return strings.Join(opts, "\x00")
		}, func(joined string) {
			opts := strings.Split(joined, "\x00")
			styledSelect(kindSig, opts).Style(s.Height(controlHeight), s.Width(150))
		})
	}, func() {
		kubeSearchField("events-query", querySig, &a.cluster.queryField, locales.KubeEventsSearch())
	})

	type paneKey struct {
		state  int // 0=ok, 1=empty, 2=nomatch
		narrow bool
	}
	ui.DynamicOn(func() paneKey {
		a.readKube()
		evs := currentEvents()
		_, _, shown := compute(evs)
		if len(evs) == 0 {
			return paneKey{state: 1}
		}
		if len(shown) == 0 {
			return paneKey{state: 2}
		}
		return paneKey{narrow: narrow()}
	}, func(pk paneKey) {
		switch pk.state {
		case 1:
			toolNote(locales.KubeEventsEmpty())
			return
		case 2:
			toolNote(locales.KubeEventsNoMatches())
			return
		}
		tracks := []s.Track{s.Fixed(66), s.Fixed(118), s.Fixed(140), s.Fr(1.0), s.Fr(1.75), s.Fixed(54)}
		if pk.narrow {
			tracks = []s.Track{s.Fixed(58), s.Fixed(104), s.Fixed(114), s.Fr(0.95), s.Fr(1.35), s.Fixed(44)}
		}
		headers := []sortColumn{
			sortCol(locales.KubeEventsColTime(), "time"),
			sortCol(locales.KubeEventsColType(), "type"),
			sortCol(locales.KubeEventsColReason(), "reason"),
			sortCol(locales.KubeEventsColObject(), "object"),
			{label: locales.KubeEventsColMessage()},
			sortColRight(locales.KubeEventsColCount(), "count"),
		}
		type keyedEvent struct {
			key string
			ev  kube.Event
		}
		type eventsListModel struct {
			items []keyedEvent
			byKey map[string]kube.Event
		}
		listMemo := ui.NewMemo(func() *eventsListModel {
			a.readKube()
			_, _, shown := compute(currentEvents())
			items := make([]keyedEvent, 0, len(shown))
			byKey := make(map[string]kube.Event, len(shown))
			seenKey := make(map[string]int, len(shown))
			for _, ev := range shown {
				baseKey := fmt.Sprintf("ev-%s-%s-%s-%s-%d", ev.Namespace, ev.Object.Kind, ev.Object.Name, ev.Reason, ev.Last.UnixNano())
				occ := seenKey[baseKey]
				seenKey[baseKey] = occ + 1
				rowKey := baseKey
				if occ > 0 {
					rowKey += "-" + strconv.Itoa(occ)
				}
				items = append(items, keyedEvent{key: rowKey, ev: ev})
				byKey[rowKey] = ev
			}
			return &eventsListModel{items: items, byKey: byKey}
		})

		workloadPanes(func() {
			ui.DynamicOn(func() tableSort {
				a.readKube()
				return *a.cluster.sortOf(kindEvents)
			}, func(_ tableSort) {
				sort := a.cluster.sortOf(kindEvents)
				sortHead(tracks, nil, sort, a.NotifyKube, headers...)
			})
		}, func() {
			ui.For(func() []string {
				m := listMemo.Get()
				keys := make([]string, len(m.items))
				for i, item := range m.items {
					keys[i] = item.key
				}
				return keys
			}, func(k string) string { return k }, func(rowKey string) {
				currentEv := func() (kube.Event, bool) {
					m := listMemo.Get()
					ev, ok := m.byKey[rowKey]
					return ev, ok
				}
				peekEv := func() (kube.Event, bool) {
					m := listMemo.Peek()
					if m == nil {
						return kube.Event{}, false
					}
					ev, ok := m.byKey[rowKey]
					return ev, ok
				}
				initial, _ := peekEv()
				row := resourceGrid(ui.Box().Key(rowKey), tracks).Style(
					s.Padding(6, 16), s.MinHeight(kubeRowMinHeight), s.BorderColor(pal.Line), s.BorderWidth(0, 0, 1, 0),
					s.Dynamic(func() s.Attr {
						ev, ok := currentEv()
						if ok && strings.EqualFold(ev.Type, "Warning") {
							return s.Background(pal.WarningSoft.Alpha(0.35))
						}
						return s.Of()
					}),
				)
				row.Children(func() {
					timeEl := ui.Text(func() string {
						ev, ok := currentEv()
						if !ok || ev.Last.IsZero() {
							return "—"
						}
						return span(max(c.Now().Sub(ev.Last), 0))
					}).Style(s.Font(FontMono), s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
					if !initial.Last.IsZero() {
						timeEl.Tooltip(initial.Last.Local().Format(time.DateTime))
					}
					ui.DynamicOn(func() bool {
						ev, ok := currentEv()
						return ok && strings.EqualFold(ev.Type, "Warning")
					}, func(isWarn bool) {
						if isWarn {
							workloadStatus(locales.KubeEventsFilterWarning(), pal.WarningSoft, pal.WarningText)
						} else {
							workloadStatus(locales.KubeEventsFilterNormal(), pal.Muted, s.Palette.TextMuted)
						}
					})
					clippedTip(cmp.Or(initial.Reason, "—"), FontMono, 12, 500)
					a.eventObjectCell(initial)
					ui.DynamicOn(func() string {
						ev, ok := currentEv()
						if !ok {
							return ""
						}
						return ev.Message
					}, func(msg string) {
						clippedTip(msg, "", 12, 0).Style(s.TextColor(s.Palette.Text))
					})
					ui.Text(func() string {
						ev, ok := currentEv()
						if !ok {
							return "1"
						}
						return strconv.Itoa(max(ev.Count, 1))
					}).Style(s.Font(FontMono), s.FontSize(11.5), s.TextAlign(s.End), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
				})
			})
		}, "", nil)
	})
}

func (a *App) eventObjectCell(ev kube.Event) {
	label := strings.Trim(ev.Object.Kind+"/"+ev.Object.Name, "/")
	if label == "" {
		ui.Text("—").Style(s.Font(FontMono), s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
		return
	}
	kindID, jumpable := eventResourceKindID(ev.Object.Kind)
	if !jumpable {
		clippedTip(label, FontMono, 11.5, 0).Style(s.TextColor(s.Palette.TextMuted))
		return
	}
	ui.Row().Style(s.Align(s.Center), s.MinWidth(0)).Children(func() {
		btn := ui.ButtonBase().Key("ev-obj-"+ev.Namespace+"-"+label).Style(s.Radius(5), s.Padding(2, 5), s.MinWidth(0), s.Shrink(1), s.Hover(s.Background(pal.AccentSoft))).
			Label(label).
			OnClick(func() {
				a.openResourceLink(resourceLink{kind: kindID, namespace: ev.Namespace, name: ev.Object.Name})
			})
		btn.Children(func() {
			tipIfTruncated(clipped(label).Style(s.Font(FontMono), s.FontSize(11.5), s.FontWeight(500), s.TextColor(pal.AccentInk)), label)
		})
	})
}

func eventResourceKindID(kind string) (int, bool) {
	switch kind {
	case "Pod":
		return kindPods, true
	case "Deployment":
		return kindDeployments, true
	case "StatefulSet":
		return kindStatefulSets, true
	case "DaemonSet":
		return kindDaemonSets, true
	case "ReplicaSet":
		return kindReplicaSets, true
	case "Job":
		return kindJobs, true
	case "CronJob":
		return kindCronJobs, true
	case "Service":
		return kindServices, true
	case "Ingress":
		return kindIngresses, true
	case "ConfigMap":
		return kindConfigMaps, true
	case "Secret":
		return kindSecrets, true
	case "PersistentVolumeClaim":
		return kindPVCs, true
	case "Node":
		return kindNodes, true
	case "Namespace":
		return kindNamespaces, true
	case "ServiceAccount":
		return kindServiceAccounts, true
	default:
		return 0, false
	}
}
