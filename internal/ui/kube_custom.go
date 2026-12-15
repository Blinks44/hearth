package ui

import (
	"cmp"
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

type customResourceView struct {
	context, name, label string
	catalog              *customCatalog
}

type customCatalog struct {
	scope     string
	result    *kube.CustomDefinitions
	presence  map[string]bool
	probing   bool
	taken     time.Time
	stop      func()
	probeStop func()
}

func (c *customCatalog) stopAll() {
	if c == nil {
		return
	}
	if c.stop != nil {
		c.stop()
	}
	if c.probeStop != nil {
		c.probeStop()
	}
}

func (c *customCatalog) invalidatePresence() {
	if c == nil {
		return
	}
	if c.probeStop != nil {
		c.probeStop()
		c.probeStop = nil
	}
	c.probing = false
	c.presence = nil
}

func (c *customCatalog) isEmpty(name string) bool {
	if c == nil || c.presence == nil {
		return false
	}
	has, known := c.presence[name]
	return known && !has
}

func (v *customResourceView) reset(context string) {
	v.catalog.stopAll()
	*v = customResourceView{context: context}
}

func (v *customResourceView) list(cl *kube.Cluster) *kube.ResourceList {
	if cl != nil && cl.Resources != nil && cl.Resources.Custom != nil && cl.Resources.Custom.Name() == v.name {
		return cl.Resources
	}
	return nil
}

func (a *App) customCatalogScope(name string) string {
	return strings.Join(a.clusterNamespaces(name), ",") + "|" + a.accessNamespace(name)
}

func (a *App) syncCustomDefinitions() {
	s := &a.cluster
	if a.router.Path() != kubeClusterPage {
		if s.custom.context != "" {
			s.custom.reset("")
		}
		return
	}
	if s.kind == kindCustom && s.custom.name == "" && (s.custom.catalog == nil || s.custom.catalog.scope != a.customCatalogScope(s.custom.context)) {
		a.loadCustomDefinitions(s.custom.context)
	}
}

func (a *App) loadCustomDefinitions(name string) {
	if name == "" || a.ListCustomDefinitions == nil {
		return
	}
	in, _ := cliCopy(a.cliState(), "kubectl")
	ns := a.clusterNamespaces(name)
	accessNS := a.accessNamespace(name)
	scope := strings.Join(ns, ",") + "|" + accessNS
	v := &a.cluster.custom
	request := &customCatalog{scope: scope}
	if v.catalog != nil {
		if v.catalog.scope == scope {
			request.result, request.taken, request.presence = v.catalog.result, v.catalog.taken, v.catalog.presence
		}
		v.catalog.stopAll()
	}
	v.catalog = request
	target := kube.Target{Kubectl: in.Path, Context: name, Namespaces: ns, AccessNamespace: accessNS}
	request.stop = a.ListCustomDefinitions(target, func(result *kube.CustomDefinitions) {
		if a.router.Path() == kubeClusterPage && a.router.Query("context") == name && v.catalog == request {
			request.result, request.taken = result, time.Now()
			if !a.cluster.kindShowEmpty && request.presence == nil && !request.probing {
				a.startCustomPresenceProbe(name, request)
			}
			a.NotifyKube()
		}
	})
}

func (a *App) ensureCustomPresence(name string) {
	catalog := a.cluster.custom.catalog
	if catalog == nil || catalog.result == nil || catalog.presence != nil || catalog.probing {
		return
	}
	a.startCustomPresenceProbe(name, catalog)
}

func (a *App) startCustomPresenceProbe(name string, catalog *customCatalog) {
	if name == "" || a.ProbeCustomPresence == nil || catalog == nil || catalog.result == nil || catalog.result.Err != nil {
		return
	}
	access := catalog.result.Access
	defs := make([]kube.CustomDefinition, 0, len(catalog.result.Items))
	for _, d := range catalog.result.Items {
		if access == nil || access.CanList(d.Group, d.Names.Plural) {
			defs = append(defs, d)
		}
	}
	if len(defs) == 0 {
		return
	}
	if catalog.probeStop != nil {
		catalog.probeStop()
	}
	catalog.probing = true
	a.NotifyKube()
	target := kube.Target{Context: name, Namespaces: a.clusterNamespaces(name), AccessNamespace: a.accessNamespace(name)}
	catalog.probeStop = a.ProbeCustomPresence(target, defs, func(presence map[string]bool) {
		if a.router.Path() == kubeClusterPage && a.router.Query("context") == name && a.cluster.custom.catalog == catalog {
			catalog.probing = false
			catalog.presence = presence
			a.NotifyKube()
		}
	})
}

func (a *App) selectClusterKind(id int, def *kube.CustomDefinition) {
	s := &a.cluster
	name, label := "", ""
	if def != nil {
		name, label = def.Name(), def.Names.Plural+" · "+def.Group
	}
	if name != s.custom.name {
		s.other.reset()
		s.err = nil
	}
	if id != s.kind {
		s.tab = 0
	}
	s.custom.name, s.custom.label = name, label
	s.kind, s.logs, s.kindsOpen = id, nil, false
	s.resourceLink = resourceLink{}
	a.NotifyKube()
}

func (a *App) customCatalogNotice() {
	s := &a.cluster
	if s.custom.catalog == nil || s.custom.catalog.result == nil {
		ui.Spinner().Style(style.Width(14), style.Height(14))
	} else if err := s.custom.catalog.result.Err; err != nil {
		label := a.accessWords(err)
		if label == locales.KubeClusterForbidden() {
			label = locales.KubeCustomForbiddenTitle()
		}
		warningRow(label)
	}
}

func (a *App) nonEmptyCRDToggleRow(key string, catalog *customCatalog, hiddenEmpty int) {
	s := &a.cluster
	apply := func(next bool) {
		s.kindShowEmpty = !next
		s.kindSelected = 0
		if next {
			a.ensureCustomPresence(a.router.Query("context"))
		}
		a.NotifyKube()
	}
	nonEmptySig := boundSignal(func() bool {
		a.readKube()
		return !s.kindShowEmpty
	}, apply)
	ui.Row().Style(style.Align(style.Center), style.Gap(8), style.Padding(2, 10, 4, 10)).Children(func() {
		ui.ButtonBase().Key(key+"-label").Style(style.Align(style.Center), style.Gap(8), style.Grow(1), style.MinWidth(0)).
			Label(locales.KubeKindNonEmptyOnly()).OnClick(func() { apply(s.kindShowEmpty) }).Children(func() {
			ui.Text(locales.KubeKindNonEmptyOnly()).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
			if catalog.probing {
				ui.Spinner().Style(style.Width(12), style.Height(12))
			} else if hiddenEmpty > 0 {
				ui.Text(locales.KubeKindHiddenEmpty(hiddenEmpty)).Style(style.FontSize(11), style.TextColor(pal.TextFaint), style.SingleLine(true))
			}
		})
		toggle(key, nonEmptySig).Style(style.Width(32), style.Height(18), style.NoShrink(true)).Label(locales.KubeKindNonEmptyOnly())
	})
}

func (a *App) customDefinitionsView() {
	s := &a.cluster
	ui.Dynamic(func() {
		a.readKube()
		catalog := s.custom.catalog
		if catalog == nil || catalog.result == nil || catalog.result.Err != nil {
			a.customCatalogNotice()
			return
		}
		access := catalog.result.Access
		var defs []kube.CustomDefinition
		hiddenEmpty := 0
		hiddenNoAccess := 0
		for _, d := range catalog.result.Items {
			if access != nil && !access.CanList(d.Group, d.Names.Plural) {
				hiddenNoAccess++
				if !s.kindShowAll {
					continue
				}
			} else if !s.kindShowEmpty && catalog.isEmpty(d.Name()) {
				hiddenEmpty++
				continue
			}
			defs = append(defs, d)
		}
		showToggle := len(catalog.result.Items) > 0 && (a.ProbeCustomPresence != nil || catalog.presence != nil)
		renderHiddenBar := func() {
			if hiddenNoAccess == 0 {
				return
			}
			ui.Row().Style(style.Align(style.Center), style.Gap(8), style.Padding(2, 10, 4, 10)).Children(func() {
				ui.Text(locales.KubeKindHiddenNoAccess(hiddenNoAccess)).Style(style.FontSize(11), style.TextColor(pal.TextFaint), style.Grow(1), style.MinWidth(0))
				toggleLabel := locales.KubeKindShowHidden()
				if s.kindShowAll {
					toggleLabel = locales.KubeKindHideNoAccess()
				}
				b := ui.ButtonBase().Key("crd-table-toggle-hidden").Style(style.Padding(2, 6), style.Radius(5), style.Hover(style.Background(pal.Muted))).Label(toggleLabel).
					OnClick(func() {
						s.kindShowAll = !s.kindShowAll
						a.NotifyKube()
					})
				b.Children(func() {
					ui.Text(toggleLabel).Style(style.FontSize(11), style.FontWeight(500), style.TextColor(style.Palette.TextMuted))
				})
			})
		}
		if len(defs) == 0 {
			if showToggle {
				a.nonEmptyCRDToggleRow("crd-table-non-empty", catalog, hiddenEmpty)
			}
			renderHiddenBar()
			if hiddenEmpty > 0 {
				toolNote(locales.KubeCustomAllEmpty())
			} else {
				toolNote(locales.KubeResourcesEmptyCluster())
			}
			return
		}
		tracks := []style.Track{style.Fr(2), style.Fr(2), style.Fr(1), style.Fr(1)}
		if showToggle {
			a.nonEmptyCRDToggleRow("crd-table-non-empty", catalog, hiddenEmpty)
		}
		renderHiddenBar()
		workloadPanes(func() {
			resourceHead(tracks, locales.KubeClusterName(), locales.KubeCustomGroup(), locales.KubeCustomVersions(), locales.KubeCustomScope())
		}, func() {
			for _, d := range defs {
				var versions []string
				for _, v := range d.Versions {
					if v.Served {
						versions = append(versions, v.Name)
					}
				}
				scope := locales.KubeCustomClusterScoped()
				if d.Namespaced() {
					scope = locales.KubeCustomNamespaced()
				}
				row := resourceGrid(ui.ButtonBase().Key(d.Name()), tracks).Label(d.Names.Plural).
					Style(style.MinHeight(kubeRowMinHeight), style.Padding(6, 16), style.BorderColor(pal.Line), style.BorderWidth(0, 0, 1, 0)).
					OnClick(func() { a.selectClusterKind(kindCustom, &d) })
				row.Style(style.Hover(style.Background(pal.RowHover)))
				row.Children(func() {
					clippedTip(d.Names.Plural, "", 13, 500)
					clipped(d.Group).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
					clipped(strings.Join(versions, ", ")).Style(style.Font(FontMono), style.FontSize(11.5), style.TextColor(style.Palette.TextMuted))
					clipped(scope).Style(style.FontSize(11.5), style.TextColor(style.Palette.TextMuted))
				})
			}
		}, "", nil)
	})
}

func (a *App) customResourcesView(cl *kube.Cluster) {
	s := &a.cluster
	currentCluster := func() *kube.Cluster {
		if s.data != nil && s.custom.list(s.data) != nil {
			return s.data
		}
		return cl
	}
	querySig := boundSignal(func() string {
		a.readKube()
		return s.query
	}, func(v string) {
		s.query = v
		s.other.reset()
		a.NotifyKube()
	})
	kubeToolbar(func() {
		kubeActionButton("layers", locales.KubeCustomDefinitions(), controlHeight).
			Key("custom-definitions").
			OnClick(func() { a.selectClusterKind(kindCustom, nil) })
		ui.Show(func() bool {
			a.readKube()
			cur := currentCluster()
			return cur != nil && cur.Resources != nil && cur.Resources.Custom != nil && len(cur.Resources.Custom.Version().Columns) > 0 && !narrow()
		}, func() {
			ui.Text(locales.KubeCustomColumns()).Style(style.FontSize(11.5), style.TextColor(pal.TextFaint))
		})
	}, func() {
		kubeSearchField("cluster-query", querySig, &s.queryField, locales.KubeCustomSearch())
	})
	ui.Dynamic(func() {
		a.readKube()
		a.readSnap()
		a.readOps()
		cur := currentCluster()
		if cur == nil || cur.Resources == nil || cur.Resources.Custom == nil {
			return
		}
		list := cur.Resources
		columns := list.Custom.Version().Columns
		tracks := []style.Track{style.Fr(2)}
		headers := []sortColumn{sortCol(locales.KubeClusterName(), "name")}
		var indices []int
		for i := range columns {
			indices = append(indices, i)
		}
		slices.SortStableFunc(indices, func(i, j int) int { return cmp.Compare(columns[i].Priority, columns[j].Priority) })
		// In the split view, the full set of columns is available in the overview.
		maxColumns := 5
		if narrow() {
			maxColumns = 3
		}
		if s.other.uid != "" {
			maxColumns = 1
		}
		indices = indices[:min(len(indices), maxColumns)]
		if len(columns) == 0 {
			headers = append(headers, sortColRight(locales.KubeClusterAge(), "age"))
			tracks = append(tracks, style.Fixed(66))
		}
		for _, i := range indices {
			headers = append(headers, sortCol(columns[i].Name, "column-"+strconv.Itoa(i)))
			tracks = append(tracks, style.Fr(1))
		}
		var items []kube.Resource
		query := resourceQuery(s.query)
		for _, item := range list.Items {
			if strings.Contains(strings.ToLower(item.Name), query) || strings.Contains(strings.ToLower(item.Namespace), query) ||
				slices.ContainsFunc(item.Custom.Cells, func(value string) bool { return strings.Contains(strings.ToLower(value), query) }) {
				items = append(items, item)
			}
		}
		slices.SortFunc(items, func(a, b kube.Resource) int {
			if cmp := strings.Compare(a.Name, b.Name); cmp != 0 {
				return cmp
			}
			return strings.Compare(a.Namespace, b.Namespace)
		})
		sort := s.sortOf(kindCustom)
		by := map[string]func(x, y kube.Resource) int{
			"name": func(x, y kube.Resource) int { return cmp.Compare(x.Name, y.Name) },
			"age":  func(x, y kube.Resource) int { return y.Created.Compare(x.Created) },
		}
		for _, i := range indices {
			cell := func(r kube.Resource) string {
				if i < len(r.Custom.Cells) {
					return r.Custom.Cells[i]
				}
				return ""
			}
			by["column-"+strconv.Itoa(i)] = func(x, y kube.Resource) int { return cmp.Compare(cell(x), cell(y)) }
		}
		sortRows(*sort, items, by)
		if len(items) == 0 {
			message := locales.KubeResourcesEmpty()
			if !list.Custom.Namespaced() {
				message = locales.KubeResourcesEmptyCluster()
			}
			if query != "" {
				message = locales.SearchNoResults(s.query)
			}
			toolNote(message)
			return
		}
		selected := s.otherResource()
		uid := s.other.uid
		if selected == nil {
			uid = ""
		}
		workloadPanes(func() { sortHead(tracks, nil, sort, a.NotifyKube, headers...) }, func() {
			for _, item := range items {
				rowStyle := style.Of(
					style.MinHeight(kubeRowMinHeight),
					style.Padding(6, 16),
					style.BorderColor(pal.Line),
					style.BorderWidth(0, 0, 1, 0),
					style.Hover(style.Background(pal.RowHover)),
				)
				if item.UID == uid {
					rowStyle = style.Of(rowStyle, style.Background(pal.ActiveRow), style.Hover(style.Background(pal.ActiveRow)))
				}
				row := resourceGrid(ui.ButtonBase().Key("custom-"+item.UID), tracks).Label(item.Name).
					Style(rowStyle).OnClick(func() {
					s.toggleWorkload(&s.other.uid, item.UID)
					s.other.clearYAML()
					s.other.tab = 0
					a.NotifyKube()
				})
				a.resourceContextMenu(row, a.customResourceRef(item), nil)
				s.revealWorkloadRow(row, item.UID)
				row.Children(func() {
					ns := ""
					if item.Namespace != "" && len(a.clusterNamespaces(s.custom.context)) != 1 {
						ns = item.Namespace
					}
					kubeNameCell(item.Name, ns)
					if len(columns) == 0 {
						ageCell(item.Created, style.Palette.TextMuted)
					}
					for _, i := range indices {
						var value string
						if i < len(item.Custom.Cells) {
							value = item.Custom.Cells[i]
						}
						display := customColumnValue(columns[i], value)
						el := clipped(display).Style(style.FontSize(11.5))
						if value != "" && value != display {
							el.Tooltip(value)
						} else {
							tipIfTruncated(el, value)
						}
					}
				})
			}
		}, uid, func() { a.customResourceDetail(cur, *selected) })
	})
}

func customColumnValue(col kube.CustomColumn, value string) string {
	if value == "" {
		return "—"
	}
	if col.Type == "date" {
		if date, err := time.Parse(time.RFC3339, value); err == nil {
			return age(date)
		}
	}
	return value
}

func (a *App) customResourceDetail(cl *kube.Cluster, item kube.Resource) {
	v := &a.cluster.other
	if v.tab < 0 || v.tab > 3 {
		v.tab = 0
	}
	custom := item.Custom
	def := custom.Definition
	events, read := clusterEvents(cl, item.UID)
	ready := slices.IndexFunc(custom.Conditions, func(condition kube.CustomCondition) bool { return condition.Type == "Ready" })
	tabSig := boundSignal(func() int {
		a.readKube()
		return v.tab
	}, func(val int) {
		v.tab = val
		a.NotifyKube()
	})
	detailFrame(v.tab, false, func() {
		var badge *kubeDetailBadge
		if ready >= 0 && custom.Conditions[ready].Status == "False" {
			badge = &kubeDetailBadge{label: locales.KubeCustomNotReady(), bg: pal.DangerSoft, fg: pal.DangerText}
		}
		meta := []string{def.Names.Kind, def.Group + "/" + custom.Version}
		if item.Namespace != "" {
			meta = append(meta, item.Namespace)
		}
		if created := otherResourceAge(item); created != "" {
			meta = append(meta, locales.KubeCreatedAgo(created))
		}
		ref := a.customResourceRef(item)
		var actions func()
		if ref.UID != "" && ref.Kubectl != "" && a.BuildPlan != nil && !item.Deleting {
			actions = func() { a.resourceActions(ref, -1) }
		}
		kubeDetailHeader(kubeDetailHeaderSpec{
			icon:     "boxes",
			title:    item.Name,
			badge:    badge,
			subtitle: strings.Join(meta, " · "),
			actions:  actions,
			onClose: func() {
				v.reset()
				a.NotifyKube()
			},
			tabs: func() {
				count := ""
				if read && cl.Resources.EventsErr == nil {
					count = strconv.Itoa(len(events))
				}
				segments("resource-tabs", tabSig, []segment{
					{locales.KubeTabOverview(), ""}, {locales.KubeCustomConditions(), strconv.Itoa(len(custom.Conditions))},
					{locales.KubeTabEvents(), count}, {locales.KubeResourceYaml(), ""},
				})
			},
		})
	}, func() {
		switch v.tab {
		case 1:
			if len(custom.Conditions) == 0 {
				toolNote(locales.KubeCustomNoConditions())
			}
			ui.Column().Style(style.Gap(10), style.Padding(8, 16)).Children(func() {
				for _, condition := range custom.Conditions {
					parts := []string{condition.Type + ": " + condition.Status}
					if condition.Reason != "" {
						parts = append(parts, condition.Reason)
					}
					if !condition.LastTransitionTime.IsZero() {
						parts = append(parts, age(condition.LastTransitionTime))
					}
					ui.Text(strings.Join(parts, " · ")).Style(style.FontSize(12), style.FontWeight(600))
					if condition.Message != "" {
						ui.Text(condition.Message).Style(style.FontSize(12)).Selectable()
					}
				}
			})
		case 2:
			if read && cl.Resources.EventsErr != nil {
				warningRow(cl.Resources.EventsErr.Error())
			} else {
				eventList(events, read, 0)
			}
		case 3:
			a.otherResourceYAML(v)
		default:
			if ready >= 0 {
				if condition := custom.Conditions[ready]; condition.Status == "False" && condition.Message != "" {
					message := condition.Message
					if condition.Reason != "" {
						message = condition.Reason + " · " + message
					}
					ui.Column().Style(style.Padding(4, 16, 8, 16)).Children(func() { warningRow(message) })
				}
			}
			if cols := def.Version().Columns; len(cols) > 0 {
				detailSection(locales.KubeFacts())
				rows := make([]detailFactRow, 0, len(cols))
				for i, col := range cols {
					var raw string
					if i < len(custom.Cells) {
						raw = custom.Cells[i]
					}
					display := customColumnValue(col, raw)
					tip := cmp.Or(raw, display)
					rows = append(rows, detailFactRow{label: col.Name, value: display, tooltip: tip})
				}
				detailFactsCard(rows)
			}
		}
	})
}

func (a *App) customResourceRef(item kube.Resource) ops.KubeResource {
	if item.Custom == nil || item.Custom.Definition == nil {
		return ops.KubeResource{Name: item.Name}
	}
	def := item.Custom.Definition
	ref := a.resourceRef(def.Names.Kind, item.Namespace, item.Name, item.UID)
	ref.APIGroup = def.Group
	ref.APIVersion = item.Custom.Version
	ref.Plural = def.Names.Plural
	ref.ClusterScoped = !def.Namespaced()
	return ref
}
