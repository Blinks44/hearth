package ui

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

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

	ui.Row(c).Gap(10).AlignItems(ui.Center).Wrap().Children(func() {
		segments(c, "events-filter", &st.filter, []segment{
			{locales.TabAll(), strconv.Itoa(counts[eventsFilterAll])},
			{locales.KubeEventsFilterWarning(), strconv.Itoa(counts[eventsFilterWarning])},
			{locales.KubeEventsFilterNormal(), strconv.Itoa(counts[eventsFilterNormal])},
		})
		styledSelect(c.Key("events-kind-select"), &st.kindLabel, kindOptions).Height(controlHeight).Width(150)
		ui.Box(c).Grow(1)
		ui.SearchField(c.Key("events-query"), &st.query).Placeholder(locales.KubeEventsSearch()).Height(controlHeight).Width(290).MinWidth(100)
	})

	if len(events) == 0 {
		toolNote(c, locales.KubeEventsEmpty())
		return
	}
	if len(shown) == 0 {
		toolNote(c, locales.KubeEventsNoMatches())
		return
	}

	tracks := []ui.Track{ui.Fixed(66), ui.Fixed(118), ui.Fixed(140), ui.Fr(1.0), ui.Fr(1.75), ui.Fixed(54)}
	if narrow(c) {
		tracks = []ui.Track{ui.Fixed(58), ui.Fixed(104), ui.Fixed(114), ui.Fr(0.95), ui.Fr(1.35), ui.Fixed(44)}
	}

	ui.Column(c).Grow(1).MinHeight(0).Children(func() {
		// Sticky table header
		ui.Column(c).Radius(12, 12, 0, 0).Clip().Shrink(0).BorderWidth(1, 1, 0, 1).BorderColor(pal.Divider).Children(func() {
			resourceGrid(ui.Box(c), tracks).Background(pal.Subtle).Padding(9, 14).BorderWidth(0, 0, 1, 0).BorderColor(pal.Line).Children(func() {
				cols := []string{
					locales.KubeEventsColTime(),
					locales.KubeEventsColType(),
					locales.KubeEventsColReason(),
					locales.KubeEventsColObject(),
					locales.KubeEventsColMessage(),
					locales.KubeEventsColCount(),
				}
				for i, col := range cols {
					txt := ui.Text(c, col).FontSize(10.5).FontWeight(600).TextColor(pal.TextFaint).SingleLine()
					if i == len(cols)-1 {
						txt.TextAlign(ui.End)
					}
				}
			})
		})
		// Scrollable rows
		ui.Scroll(c.Key("events-list")).Grow(1).MinHeight(0).Children(func() {
			ui.Column(c).Radius(0, 0, 12, 12).Clip().BorderWidth(0, 1, 1, 1).BorderColor(pal.Divider).Children(func() {
				now := c.Now()
				for i, ev := range shown {
					isWarn := strings.EqualFold(ev.Type, "Warning")
					row := resourceGrid(ui.Box(c.Key("ev-"+strconv.Itoa(i))), tracks).Padding(8, 14).MinHeight(38).
						BorderWidth(0, 0, 1, 0).BorderColor(pal.Line)
					if isWarn {
						row.Background(pal.WarningSoft.Alpha(0.35))
					}
					row.Children(func() {
						when := "—"
						if !ev.Last.IsZero() {
							when = span(max(now.Sub(ev.Last), 0))
						}
						ui.Text(c, when).Font(FontMono).FontSize(11.5).TextColor(t.TextMuted).SingleLine()
						if isWarn {
							aiTag(c, locales.KubeEventsFilterWarning(), pal.WarningSoft, pal.WarningText)
						} else {
							aiTag(c, locales.KubeEventsFilterNormal(), pal.Muted, t.TextMuted)
						}
						clippedTip(c, cmp.Or(ev.Reason, "—"), FontMono, 12, 500)
						a.eventObjectCell(c, ev)
						clippedTip(c, ev.Message, "", 12, 0).TextColor(t.Text)
						ui.Text(c, strconv.Itoa(max(ev.Count, 1))).Font(FontMono).FontSize(11.5).TextAlign(ui.End).TextColor(t.TextMuted).SingleLine()
					})
				}
			})
		})
	})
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
			Label(label).Tooltip(label).
			OnClick(func() {
				a.openResourceLink(resourceLink{kind: kindID, namespace: ev.Namespace, name: ev.Object.Name})
			})
		if btn.Hovered() {
			btn.Background(Colors(c.Theme()).AccentSoft)
		}
		btn.Children(func() {
			clipped(c, label).Font(FontMono).FontSize(11.5).FontWeight(500).TextColor(Colors(c.Theme()).AccentInk)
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
