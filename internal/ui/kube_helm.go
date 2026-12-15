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

func (a *App) helmView(releases []kube.HelmRelease, version string) {
	s := &a.cluster
	currentReleases := func() []kube.HelmRelease {
		if s.data != nil && s.data.HelmReleases != nil {
			return s.data.HelmReleases
		}
		return releases
	}
	compute := func(cur []kube.HelmRelease) (counts [3]int, shown []kube.HelmRelease) {
		query := strings.ToLower(strings.TrimSpace(s.query))
		for _, r := range cur {
			filters := [...]bool{true, r.Status == "failed", r.Pending()}
			for i, match := range filters {
				if match {
					counts[i]++
				}
			}
			if filters[s.helmFilter] && strings.Contains(strings.ToLower(r.Namespace+"/"+r.Name+" "+r.Chart), query) {
				shown = append(shown, r)
			}
		}
		return
	}
	filterSig := boundSignal(func() int {
		a.readKube()
		return s.helmFilter
	}, func(v int) {
		s.helmFilter = v
		a.NotifyKube()
	})
	querySig := boundSignal(func() string {
		a.readKube()
		return s.query
	}, func(v string) {
		s.query = v
		a.NotifyKube()
	})
	kubeToolbar(func() {
		ui.DynamicOn(func() [3]int {
			a.readKube()
			counts, _ := compute(currentReleases())
			return counts
		}, func(counts [3]int) {
			segments("helm-filter", filterSig, []segment{
				{locales.TabAll(), strconv.Itoa(counts[0])},
				{locales.KubeHelmFailed(), strconv.Itoa(counts[1])},
				{locales.KubeHelmPending(), strconv.Itoa(counts[2])},
			})
		})
	}, func() {
		kubeSearchField("cluster-query", querySig, &s.queryField, locales.KubeHelmSearch())
	})
	ui.Dynamic(func() {
		a.readKube()
		a.readSnap()
		a.readOps()
		cur := currentReleases()
		_, shown := compute(cur)
		if len(shown) == 0 && s.helmDetail == nil {
			empty := locales.KubeHelmNoMatches()
			if len(cur) == 0 {
				empty = locales.KubeHelmEmpty()
			}
			toolNote(empty)
			return
		}
		slices.SortStableFunc(shown, func(a, b kube.HelmRelease) int {
			if order := cmp.Compare(helmStatusOrder(a), helmStatusOrder(b)); order != 0 {
				return order
			}
			return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.Namespace, b.Namespace))
		})
		sort := s.sortOf(kindHelm)
		sortRows(*sort, shown, map[string]func(x, y kube.HelmRelease) int{
			"name":     func(x, y kube.HelmRelease) int { return cmp.Compare(x.Name, y.Name) },
			"chart":    func(x, y kube.HelmRelease) int { return cmp.Compare(x.Chart, y.Chart) },
			"app":      func(x, y kube.HelmRelease) int { return cmp.Compare(x.AppVersion, y.AppVersion) },
			"revision": func(x, y kube.HelmRelease) int { return cmp.Compare(helmRevision(x), helmRevision(y)) },
			"status":   func(x, y kube.HelmRelease) int { return cmp.Compare(helmStatusOrder(x), helmStatusOrder(y)) },
		})
		detail := s.helmDetail
		selected := ""
		tracks := []style.Track{style.Fr(1.1), style.Fixed(156), style.Fr(1.15), style.Fr(0.65), style.Fixed(72)}
		headers := []sortColumn{
			sortCol(locales.KubeHelmRelease(), "name"), sortCol(locales.KubeClusterStatus(), "status"),
			sortCol(locales.KubeHelmChart(), "chart"), sortCol(locales.KubeHelmAppVersion(), "app"),
			sortColRight(locales.KubeHelmRevision(), "revision"),
		}
		if detail != nil {
			selected = helmKey(detail.release)
			tracks = []style.Track{style.Fr(1), style.Fixed(148)}
			headers = []sortColumn{sortCol(locales.KubeHelmRelease(), "name"), sortCol(locales.KubeClusterStatus(), "status")}
		}
		workloadPanes(func() {
			sortHead(tracks, nil, sort, a.NotifyKube, headers...)
		}, func() {
			for _, r := range shown {
				a.helmRow(tracks, r, selected)
			}
			if len(shown) == 0 {
				toolNote(locales.KubeHelmNoMatches())
			}
			ui.Text(locales.KubeHelmSource(strings.TrimSpace("Helm "+version))).Style(style.FontSize(11.5), style.TextColor(style.Palette.
				TextMuted), style.Padding(8, 16))
		}, selected, func() { a.helmDetailsView(detail) })
	})
}

func helmStatusOrder(r kube.HelmRelease) int {
	switch {
	case r.Status == "failed":
		return 0
	case r.Pending():
		return 1
	default:
		return 2
	}
}

func helmRevision(r kube.HelmRelease) int {
	n, _ := strconv.Atoi(r.Revision)
	return n
}

func helmKey(r kube.HelmRelease) string { return r.Namespace + "/" + r.Name }

func (a *App) helmRow(tracks []style.Track, r kube.HelmRelease, selected string) {
	key := helmKey(r)
	var issue *rowIssue
	if desc := strings.TrimSpace(r.Description); desc != "" {
		sev := issueDanger
		if r.Pending() {
			sev = issueWarning
		}
		issue = &rowIssue{
			key:      "kube-helm:" + key,
			label:    locales.Details() + " · " + r.Name,
			severity: sev,
			title:    r.Status,
			body:     desc,
		}
	}
	ui.Column().Key(key).Style(style.BorderColor(pal.Line), style.BorderWidth(0, 0, 1, 0)).Children(func() {
		rowStyle := style.Of(
			style.MinHeight(kubeRowMinHeight),
			style.Padding(6, 16),
			style.Hover(style.Background(pal.RowHover)),
		)
		if key == selected {
			rowStyle = style.Of(rowStyle, style.Background(pal.ActiveRow), style.Hover(style.Background(pal.ActiveRow)))
		} else if r.Status == "failed" {
			rowStyle = style.Of(rowStyle, style.Background(pal.DangerSoft.Alpha(0.35)))
		}
		row := resourceGrid(ui.ButtonBase().Key("select-helm"), tracks).Label(key).Style(rowStyle).
			OnClick(func() {
				a.cluster.revealWorkload = key
				a.cluster.clearHelmDetails()
				if key != selected {
					a.selectHelm(r)
				}
				a.NotifyKube()
			})
		a.resourceContextMenu(row, ops.KubeResource{Name: r.Name}, nil)
		a.cluster.revealWorkloadRow(row, key)
		row.Children(func() {
			kubeNameCell(r.Name, r.Namespace)
			ui.Row().Style(style.MinWidth(0), style.Gap(6), style.Align(style.Center)).Children(func() {
				helmStatus(r.Status)
				a.rowIssueBadge(issue)
			})
			if selected == "" {
				clippedTip(cmp.Or(r.Chart, "—"), FontMono, 12, 0).Style(style.TextColor(style.Palette.TextMuted))
				clippedTip(cmp.Or(r.AppVersion, "—"), FontMono, 12, 0).Style(style.TextColor(style.Palette.TextMuted))
				clippedTip(cmp.Or(r.Revision, "—"), FontMono, 12, 0).Style(style.TextAlign(style.End), style.TextColor(style.Palette.TextMuted))
			}
		})
	})
}

func helmStatusTag(status string) (label string, bg, fg style.Color) {
	bg, fg = pal.Muted, style.Palette.TextMuted
	switch {
	case status == "failed":
		bg, fg = pal.DangerSoft, pal.DangerText
	case strings.HasPrefix(status, "pending-"):
		bg, fg = pal.WarningSoft, pal.WarningText
	case status == "deployed":
		bg, fg = pal.SuccessSoft, pal.SuccessText
	}
	return cmp.Or(status, "—"), bg, fg
}

func helmStatus(status string) {
	label, bg, fg := helmStatusTag(status)
	tipIfTruncated(aiTag(label, bg, fg).Style(style.Shrink(1), style.MinWidth(0), style.MaxWidth(style.Percent(100))), label)
}
