package ui

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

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

func (a *App) eventsView(c *ui.Context, events []kube.Event) {
	t := c.Theme()
	pal := Colors(t)
	st := &a.cluster.events

	// Gather distinct object kinds for the dropdown filter.
	allKindsLabel := locales.KubeEventsAllKinds()
	kindSet := make(map[string]bool)
	for _, ev := range events {
		if ev.Object.Kind != "" {
			kindSet[ev.Object.Kind] = true
		}
	}
	kindList := make([]string, 0, len(kindSet)+1)
	for k := range kindSet {
		kindList = append(kindList, k)
	}
	slices.Sort(kindList)
	kindOptions := append([]string{allKindsLabel}, kindList...)
	if st.kindLabel == "" || !slices.Contains(kindOptions, st.kindLabel) {
		st.kindLabel = allKindsLabel
	}

	var counts [3]int
	var shown []kube.Event
	query := strings.ToLower(strings.TrimSpace(st.query))
	for _, ev := range events {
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

	kubeToolbar(c, func() {
		segments(c, "events-filter", &st.filter, []segment{
			{locales.TabAll(), strconv.Itoa(counts[eventsFilterAll])},
			{locales.KubeEventsFilterWarning(), strconv.Itoa(counts[eventsFilterWarning])},
			{locales.KubeEventsFilterNormal(), strconv.Itoa(counts[eventsFilterNormal])},
		})
		styledSelect(c.Key("events-kind-select"), &st.kindLabel, kindOptions).Height(controlHeight).Width(150)
	}, func() {
		kubeSearchField(c, "events-query", &st.query, &a.cluster.queryField, locales.KubeEventsSearch())
	})

	if len(events) == 0 {
		toolNote(c, locales.KubeEventsEmpty())
		return
	}
	if len(shown) == 0 {
		toolNote(c, locales.KubeEventsNoMatches())
		return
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

	tracks := []ui.Track{ui.Fixed(66), ui.Fixed(118), ui.Fixed(140), ui.Fr(1.0), ui.Fr(1.75), ui.Fixed(54)}
	if narrow(c) {
		tracks = []ui.Track{ui.Fixed(58), ui.Fixed(104), ui.Fixed(114), ui.Fr(0.95), ui.Fr(1.35), ui.Fixed(44)}
	}
	headers := []sortColumn{
		sortCol(locales.KubeEventsColTime(), "time"),
		sortCol(locales.KubeEventsColType(), "type"),
		sortCol(locales.KubeEventsColReason(), "reason"),
		sortCol(locales.KubeEventsColObject(), "object"),
		{label: locales.KubeEventsColMessage()},
		sortColRight(locales.KubeEventsColCount(), "count"),
	}

	workloadPanes(c.Key("events-panes"), func() {
		sortHead(c, tracks, nil, sort, headers...)
	}, func() {
		now := c.Now()
		seenKey := make(map[string]int, len(shown))
		for _, ev := range shown {
			baseKey := fmt.Sprintf("ev-%s-%s-%s-%s-%d", ev.Namespace, ev.Object.Kind, ev.Object.Name, ev.Reason, ev.Last.UnixNano())
			occ := seenKey[baseKey]
			seenKey[baseKey] = occ + 1
			rowKey := baseKey
			if occ > 0 {
				rowKey += "-" + strconv.Itoa(occ)
			}
			isWarn := strings.EqualFold(ev.Type, "Warning")
			row := resourceGrid(ui.Box(c.Key(rowKey)), tracks).Padding(6, 16).MinHeight(kubeRowMinHeight).
				BorderWidth(0, 0, 1, 0).BorderColor(pal.Line)
			if isWarn {
				row.Background(pal.WarningSoft.Alpha(0.35))
			}
			row.Children(func() {
				when := "—"
				tip := ""
				if !ev.Last.IsZero() {
					when = span(max(now.Sub(ev.Last), 0))
					tip = ev.Last.Local().Format(time.DateTime)
				}
				timeEl := ui.Text(c, when).Font(FontMono).FontSize(11.5).TextColor(t.TextMuted).SingleLine()
				if tip != "" {
					timeEl.Tooltip(tip)
				}
				if isWarn {
					workloadStatus(c, locales.KubeEventsFilterWarning(), pal.WarningSoft, pal.WarningText)
				} else {
					workloadStatus(c, locales.KubeEventsFilterNormal(), pal.Muted, t.TextMuted)
				}
				clippedTip(c, cmp.Or(ev.Reason, "—"), FontMono, 12, 500)
				a.eventObjectCell(c, ev)
				clippedTip(c, ev.Message, "", 12, 0).TextColor(t.Text)
				ui.Text(c, strconv.Itoa(max(ev.Count, 1))).Font(FontMono).FontSize(11.5).TextAlign(ui.End).TextColor(t.TextMuted).SingleLine()
			})
		}
	}, "", nil)
}

func (a *App) eventObjectCell(c *ui.Context, ev kube.Event) {
	label := strings.Trim(ev.Object.Kind+"/"+ev.Object.Name, "/")
	if label == "" {
		ui.Text(c, "—").Font(FontMono).FontSize(11.5).TextColor(c.Theme().TextMuted)
		return
	}
	kindID, jumpable := eventResourceKindID(ev.Object.Kind)
	if !jumpable {
		clippedTip(c, label, FontMono, 11.5, 0).TextColor(c.Theme().TextMuted)
		return
	}
	ui.Row(c).AlignItems(ui.Center).MinWidth(0).Children(func() {
		btn := ui.ButtonBase(c.Key("ev-obj-"+ev.Namespace+"-"+label)).Radius(5).Padding(2, 5).MinWidth(0).Shrink(1).
			Label(label).
			OnClick(func() {
				a.openResourceLink(resourceLink{kind: kindID, namespace: ev.Namespace, name: ev.Object.Name})
			})
		if btn.Hovered() {
			btn.Background(Colors(c.Theme()).AccentSoft)
		}
		btn.Children(func() {
			tipIfTruncated(clipped(c, label).Font(FontMono).FontSize(11.5).FontWeight(500).TextColor(Colors(c.Theme()).AccentInk), label)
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
