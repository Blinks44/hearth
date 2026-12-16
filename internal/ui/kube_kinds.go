package ui

import (
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/kube"
	"github.com/Blinks44/hearth/locales"
)

type clusterKind struct {
	label, icon, alias string
}

func clusterKindOptions() [kindCustom + 1]clusterKind {
	return [...]clusterKind{
		kindPods:            {"Pods", "box", "po"},
		kindDeployments:     {"Deployments", "boxes", "deploy"},
		kindOverview:        {locales.KubeOverview(), "layout-dashboard", "overview"},
		kindJobs:            {"Jobs", "package", "job"},
		kindCronJobs:        {"CronJobs", "history", "cj"},
		kindServices:        {"Services", "network", "svc"},
		kindSecrets:         {"Secrets", "key-round", "secret"},
		kindHelm:            {locales.KubeHelmReleases(), "layers", "helm"},
		kindStatefulSets:    {"StatefulSets", "boxes", "sts"},
		kindDaemonSets:      {"DaemonSets", "boxes", "ds"},
		kindReplicaSets:     {"ReplicaSets", "boxes", "rs"},
		kindIngresses:       {"Ingresses", "globe", "ing"},
		kindEndpoints:       {"Endpoints", "network", "ep"},
		kindNetworkPolicies: {"NetworkPolicies", "network", "netpol"},
		kindConfigMaps:      {"ConfigMaps", "file-text", "cm"},
		kindPVCs:            {"PersistentVolumeClaims", "database", "pvc"},
		kindPVs:             {"PersistentVolumes", "database", "pv"},
		kindStorageClasses:  {"StorageClasses", "layers", "sc"},
		kindNodes:           {"Nodes", "cpu", "no"},
		kindNamespaces:      {locales.KubeNamespaces(), "folder-tree", "ns"},
		kindPolicies:        {locales.KubePolicies(), "gauge", "hpa"},
		kindAccess:          {locales.KubeAccessResources(), "key-round", "rbac"},
		kindServiceAccounts: {"ServiceAccounts", "user", "sa"},
		kindEvents:          {locales.KubeEventsKind(), "activity", "ev"},
		kindCustom:          {locales.KubeCustomDefinitions(), "boxes", "crd"},
	}
}

func isBatchKind(kind int) bool { return kind == kindJobs || kind == kindCronJobs }

func clusterKindCounts(cl *kube.Cluster, kind int) (count, trouble int, known bool) {
	if cl == nil {
		return 0, 0, false
	}
	if cl.Access != nil {
		return len(cl.Access.Rules), 0, kind == kindAccess && cl.Access.RulesErr == nil
	}
	if cl.Policies != nil {
		if kind == kindPolicies {
			for _, list := range cl.Policies {
				if list.Err != nil {
					return 0, 0, false
				}
				count += len(list.Items)
			}
		}
		return count, 0, kind == kindPolicies
	}
	if cl.Resources != nil {
		return len(cl.Resources.Items), 0, cl.Resources.Custom == nil && cl.Resources.Kind == otherResourceKind(kind)
	}
	workloadsRead := !cl.Taken.IsZero() && cl.HelmReleases == nil && cl.Secrets == nil && cl.Services == nil &&
		(cl.Batch == nil || cl.Overview != nil)
	switch kind {
	case kindPods:
		for _, p := range cl.Pods {
			if podTrouble(p) {
				trouble++
			}
		}
		return len(cl.Pods), trouble, workloadsRead || cl.Pods != nil
	case kindDeployments:
		for _, d := range cl.Deployments {
			if deploymentTrouble(d) {
				trouble++
			}
		}
		return len(cl.Deployments), trouble, workloadsRead || cl.Deployments != nil
	case kindSecrets:
		return len(cl.Secrets), 0, cl.Secrets != nil
	case kindHelm:
		for _, r := range cl.HelmReleases {
			if r.Status == "failed" || r.Pending() {
				trouble++
			}
		}
		return len(cl.HelmReleases), trouble, cl.HelmReleases != nil
	case kindServices:
		for _, service := range cl.Services {
			if service.PodsKnown && service.Pods == 0 {
				trouble++
			}
		}
		return len(cl.Services), trouble, cl.Services != nil
	case kindJobs:
		if cl.Batch != nil && cl.Batch.JobsErr == nil {
			for _, j := range cl.Batch.Jobs {
				if j.State == kube.JobFailed {
					trouble++
				}
			}
			return len(cl.Batch.Jobs), trouble, true
		}
	case kindCronJobs:
		if cl.Batch != nil && cl.Batch.CronJobsErr == nil {
			for _, j := range cl.Batch.CronJobs {
				if lastCronFailed(j) {
					trouble++
				}
			}
			return len(cl.Batch.CronJobs), trouble, true
		}
	case kindEvents:
		if cl.EventsList != nil {
			for _, ev := range cl.EventsList {
				if strings.EqualFold(ev.Type, "Warning") {
					trouble++
				}
			}
			return len(cl.EventsList), trouble, true
		}
	}
	return 0, 0, false
}

func (a *App) toggleClusterKinds() {
	s := &a.cluster
	s.kindsOpen = !s.kindsOpen
	if s.kindsOpen {
		s.kindQuery, s.kindSelected, s.kindShowAll = "", 0, false
		s.contextOpen, s.namespaceOpen = false, false
		a.loadCustomDefinitions(a.router.Query("context"))
	}
	a.NotifyKube()
}

func clusterKindAllowed(access *kube.ListAccess, kind int) bool {
	if access == nil {
		return true
	}
	switch kind {
	case kindOverview, kindAccess:
		return true
	case kindEvents:
		return access.CanList("", "events")
	case kindPods:
		return access.CanList("", "pods")
	case kindDeployments:
		return access.CanList("apps", "deployments")
	case kindStatefulSets:
		return access.CanList("apps", "statefulsets")
	case kindDaemonSets:
		return access.CanList("apps", "daemonsets")
	case kindReplicaSets:
		return access.CanList("apps", "replicasets")
	case kindJobs:
		return access.CanList("batch", "jobs")
	case kindCronJobs:
		return access.CanList("batch", "cronjobs")
	case kindServices:
		return access.CanList("", "services")
	case kindIngresses:
		return access.CanList("networking.k8s.io", "ingresses")
	case kindEndpoints:
		return access.CanList("", "endpoints")
	case kindNetworkPolicies:
		return access.CanList("networking.k8s.io", "networkpolicies")
	case kindSecrets:
		return access.CanList("", "secrets")
	case kindConfigMaps:
		return access.CanList("", "configmaps")
	case kindHelm:
		return access.CanList("", "secrets") || access.CanList("", "configmaps")
	case kindPVCs:
		return access.CanList("", "persistentvolumeclaims")
	case kindPVs:
		return access.CanList("", "persistentvolumes")
	case kindStorageClasses:
		return access.CanList("storage.k8s.io", "storageclasses")
	case kindNodes:
		return access.CanList("", "nodes")
	case kindNamespaces:
		return access.CanList("", "namespaces")
	case kindServiceAccounts:
		return access.CanList("", "serviceaccounts")
	case kindPolicies:
		return access.CanList("autoscaling", "horizontalpodautoscalers") ||
			access.CanList("policy", "poddisruptionbudgets") ||
			access.CanList("", "resourcequotas") ||
			access.CanList("", "limitranges")
	case kindCustom:
		return access.CanList("apiextensions.k8s.io", "customresourcedefinitions")
	}
	return true
}

func (a *App) clusterKindPicker() {
	s := &a.cluster
	options := clusterKindOptions()
	type entry struct {
		id    int
		kind  clusterKind
		group string
		def   *kube.CustomDefinition
	}
	compute := func() (results []entry, selected int, hidden, hiddenEmpty int, access *kube.ListAccess, query string) {
		query = strings.ToLower(strings.TrimSpace(s.kindQuery))
		if catalog := s.custom.catalog; catalog != nil && catalog.result != nil {
			access = catalog.result.Access
		}
		hasAccessibleCRD := true
		if catalog := s.custom.catalog; catalog != nil && catalog.result != nil && catalog.result.Err == nil && access != nil && len(catalog.result.Items) > 0 {
			hasAccessibleCRD = false
			for i := range catalog.result.Items {
				d := &catalog.result.Items[i]
				if access.CanList(d.Group, d.Names.Plural) {
					hasAccessibleCRD = true
					break
				}
			}
		}
		var exact, partial []entry
		add := func(e entry, aliases ...string) {
			terms := append(aliases, strings.ToLower(e.kind.label), e.kind.alias, strings.ToLower(e.group))
			for _, term := range terms {
				if term == query && query != "" {
					exact = append(exact, e)
					return
				}
			}
			for _, term := range terms {
				if strings.Contains(term, query) {
					partial = append(partial, e)
					return
				}
			}
		}
		for _, i := range []int{kindOverview, kindEvents, kindPods, kindDeployments, kindStatefulSets, kindDaemonSets, kindReplicaSets,
			kindJobs, kindCronJobs, kindServices, kindIngresses, kindEndpoints, kindNetworkPolicies, kindSecrets, kindConfigMaps, kindHelm,
			kindPVCs, kindPVs, kindStorageClasses, kindNodes, kindNamespaces, kindPolicies, kindServiceAccounts, kindAccess, kindCustom} {
			allowed := clusterKindAllowed(access, i) && (i != kindCustom || hasAccessibleCRD)
			if !allowed {
				hidden++
				if !s.kindShowAll {
					continue
				}
			}
			group := ""
			switch i {
			case kindPVCs, kindPVs, kindStorageClasses:
				group = locales.KubeCustomStorage()
			case kindNodes, kindNamespaces, kindPolicies, kindServiceAccounts, kindAccess, kindCustom:
				group = locales.KubeCustomCluster()
			}
			switch i {
			case kindPolicies:
				add(entry{id: i, kind: options[i], group: group}, "horizontalpodautoscalers", "pdb", "poddisruptionbudgets", "resourcequota", "resourcequotas", "quota", "limitrange", "limitranges", "limits")
			case kindAccess:
				add(entry{id: i, kind: options[i], group: group}, "roles", "clusterroles", "rolebindings", "clusterrolebindings", "bindings", "can-i")
			case kindEvents:
				add(entry{id: i, kind: options[i], group: group}, "events", "warnings", "audit")
			default:
				add(entry{id: i, kind: options[i], group: group})
			}
		}
		if catalog := s.custom.catalog; catalog != nil && catalog.result != nil {
			for i := range catalog.result.Items {
				d := &catalog.result.Items[i]
				if access != nil && !access.CanList(d.Group, d.Names.Plural) {
					hidden++
					if !s.kindShowAll {
						continue
					}
				} else if !s.kindShowEmpty && query == "" && catalog.isEmpty(d.Name()) {
					hiddenEmpty++
					continue
				}
				alias := d.Names.Singular
				if len(d.Names.ShortNames) > 0 {
					alias = d.Names.ShortNames[0]
				}
				kind := clusterKind{d.Names.Plural, "boxes", alias}
				add(entry{id: kindCustom, kind: kind, group: d.Group, def: d}, append([]string{d.Name(), d.Names.Singular}, d.Names.ShortNames...)...)
			}
		}
		results = append(exact, partial...)
		selected = min(s.kindSelected, max(len(results)-1, 0))
		return
	}
	choose := func(e entry, query string) {
		if e.id == kindPolicies {
			switch query {
			case "hpa", "horizontalpodautoscalers":
				s.policyTab = 0
			case "pdb", "poddisruptionbudgets":
				s.policyTab = 1
			case "quota", "resourcequota", "resourcequotas":
				s.policyTab = 2
			case "limitrange", "limitranges":
				s.policyTab = 3
			}
		}
		if e.id == kindAccess {
			s.access.tab = accessRulesTab
			s.access.resetSelection()
			switch query {
			case "roles", "clusterroles":
				s.access.tab = accessRolesTab
			case "rolebindings", "clusterrolebindings", "bindings":
				s.access.tab = accessBindingsTab
			}
		}
		a.selectClusterKind(e.id, e.def)
	}
	move := func(by int) {
		results, selected, _, _, _, _ := compute()
		if n := len(results); n > 0 {
			s.kindSelected = (selected + by + n) % n
			s.kindScroll = true
			a.NotifyKube()
		}
	}
	kindQuerySig := boundSignal(func() string {
		a.readKube()
		return s.kindQuery
	}, func(v string) {
		s.kindQuery = v
		s.kindSelected, s.kindScroll = 0, true
		a.NotifyKube()
	})
	ui.Shortcut(0, ui.KeyDown, func() { move(1) })
	ui.Shortcut(0, ui.KeyUp, func() { move(-1) })
	ui.Column().Style(style.Width(365), style.Padding(6), style.Gap(2)).Children(func() {
		ui.SearchField(kindQuerySig).Placeholder(locales.KubeKindSearch()).
			OnSubmit(func() {
				results, selected, _, _, _, query := compute()
				if len(results) > 0 {
					choose(results[selected], query)
				}
			}).
			AutoFocus().
			Key("kind-query").Label(locales.KubeKindSearch()).Style(style.Margin(0, 0, 5, 0))

		ui.Dynamic(func() {
			a.readKube()
			a.readGeneral()
			results, selected, hidden, hiddenEmpty, access, query := compute()
			if catalog := s.custom.catalog; catalog != nil && catalog.result != nil && len(catalog.result.Items) > 0 && (a.ProbeCustomPresence != nil || catalog.presence != nil) {
				a.nonEmptyCRDToggleRow("kind-non-empty", catalog, hiddenEmpty)
			}
			if len(results) == 0 {
				overviewMessage(locales.SearchNoResults(s.kindQuery))
			}
			ui.ScrollView().Key("kind-results").Style(style.MaxHeight(435)).Children(func() {
				group := ""
				for index, entry := range results {
					id, kind := entry.id, entry.kind
					if entry.group != group && entry.group != "" {
						ui.Text(strings.ToUpper(entry.group)).Style(style.FontSize(10.5), style.TextColor(pal.TextFaint), style.Margin(8, 0, 4, 10))
					}
					group = entry.group
					key := kind.label
					if entry.def != nil {
						key = entry.def.Name()
					}
					rowStyle := style.Of(
						style.Height(32), style.Radius(7), style.Padding(0, 10), style.Gap(9), style.Align(style.Center),
						style.Hover(style.Background(colorMenuHoverBg)),
					)
					if index == selected {
						rowStyle = style.Of(rowStyle, style.Background(pal.AccentSoft), style.Hover(style.Background(pal.AccentSoft)))
					}
					row := ui.ButtonBase().Key("pick-kind-" + key).Style(rowStyle).
						Label(kind.label).OnClick(func() { choose(entry, query) })
					if index == selected && s.kindScroll {
						row.ScrollIntoView(ui.ScrollIntoViewOptions{})
						s.kindScroll = false
					}
					row.Children(func() {
						fg := style.Palette.TextMuted
						if id == s.kind && (id != kindCustom || s.custom.name == "" && entry.def == nil || entry.def != nil && entry.def.Name() == s.custom.name) {
							fg = pal.AccentInk
						}
						ui.Icon(Icon(kind.icon)).Style(style.Width(15), style.Height(15), style.TextColor(fg))
						clipped(kind.label).Style(style.FontSize(13), style.FontWeight(500), style.MinWidth(0))
						if id != kindOverview {
							ui.Text(kind.alias).Style(style.Font(FontMono), style.FontSize(10.5), style.TextColor(pal.TextFaint))
						}
						ui.Box().Style(style.Grow(1))
						if entry.def != nil {
							if list := s.custom.list(s.data); id == s.kind && entry.def.Name() == s.custom.name {
								if s.err != nil {
									clipped(a.accessWords(s.err)).Style(style.FontSize(11), style.TextColor(pal.TextFaint))
								} else if list != nil {
									ui.Text(strconv.Itoa(len(list.Items))).Style(style.FontSize(11), style.TextColor(pal.TextFaint))
								}
							}
							return
						}
						count, trouble, known := clusterKindCounts(s.data, id)
						if trouble > 0 {
							aiTag(strconv.Itoa(trouble), pal.DangerSoft, pal.DangerText)
						}
						if known && ((!s.batchData && s.data.Services == nil) || id != kindPods && id != kindDeployments) {
							ui.Text(strconv.Itoa(count)).Style(style.FontSize(11), style.TextColor(pal.TextFaint))
						}
						if id != kindOverview {
							a.pinButton(id)
						}
					})
				}
			})
			if catalog := s.custom.catalog; catalog != nil && (catalog.result == nil || (catalog.result.Err != nil && (access == nil || s.kindShowAll))) {
				a.customCatalogNotice()
			}
			if hidden > 0 {
				ui.Row().Style(style.Align(style.Center), style.Gap(8), style.Padding(6, 10, 4, 10), style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0)).Children(func() {
					ui.Text(locales.KubeKindHiddenNoAccess(hidden)).Style(style.FontSize(11), style.TextColor(pal.TextFaint), style.Grow(1), style.MinWidth(0))
					toggleLabel := locales.KubeKindShowHidden()
					if s.kindShowAll {
						toggleLabel = locales.KubeKindHideNoAccess()
					}
					b := ui.ButtonBase().Key("kind-toggle-hidden").Style(style.Padding(2, 6), style.Radius(5), style.Hover(style.Background(pal.Muted))).Label(toggleLabel).
						OnClick(func() {
							s.kindShowAll = !s.kindShowAll
							s.kindSelected = 0
							a.NotifyKube()
						})
					b.Children(func() {
						ui.Text(toggleLabel).Style(style.FontSize(11), style.FontWeight(500), style.TextColor(style.Palette.TextMuted))
					})
				})
			}
		})
		ui.Row().Style(style.Gap(14), style.Padding(8, 10, 4, 10), style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0)).Children(func() {
			for _, hint := range []string{locales.KubeKindHintMove(), locales.KubeKindHintOpen(), locales.KubeKindHintPin()} {
				ui.Text(hint).Style(style.FontSize(11), style.TextColor(pal.TextFaint), style.SingleLine(true))
			}
		})
	})
}

// pinButton pins the kind above the cluster's tables, or unpins it.
func (a *App) pinButton(kind int) {
	pinned := slices.Contains(a.pinnedKinds(), kind)
	label := locales.KubeKindPin(clusterKindOptions()[kind].label)
	icon, color := "star", pal.TextFaint
	hoverStyle := style.Hover(style.Background(pal.Muted), style.TextColor(style.Palette.TextMuted))
	if pinned {
		label = locales.KubeKindUnpin(clusterKindOptions()[kind].label)
		icon, color = "star-filled", style.Palette.Accent
		hoverStyle = style.Hover(style.Background(pal.Muted))
	}
	b := ui.ButtonBase().Key("pin-kind-"+strconv.Itoa(kind)).
		Style(
			style.Width(22), style.Height(22), style.Radius(5),
			style.Align(style.Center), style.Justify(style.Center),
			style.TextColor(color), hoverStyle,
		).
		Label(label).Tooltip(label).
		OnClick(func() {
			a.togglePin(kind)
			a.NotifyKube()
		})
	b.Children(func() {
		ui.Icon(Icon(icon)).Style(style.Width(14), style.Height(14))
	})
}
