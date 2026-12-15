package ui

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/kube"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/locales"
)

func otherResourceKind(kind int) kube.ResourceKind {
	switch kind {
	case kindNamespaces:
		return kube.NamespaceKind
	case kindNodes:
		return kube.Nodes
	case kindStatefulSets:
		return kube.StatefulSets
	case kindDaemonSets:
		return kube.DaemonSets
	case kindReplicaSets:
		return kube.ReplicaSets
	case kindIngresses:
		return kube.Ingresses
	case kindEndpoints:
		return kube.Endpoints
	case kindNetworkPolicies:
		return kube.NetworkPolicies
	case kindServiceAccounts:
		return kube.ServiceAccounts
	case kindConfigMaps:
		return kube.ConfigMaps
	case kindPVCs:
		return kube.PersistentVolumeClaims
	case kindPVs:
		return kube.PersistentVolumes
	case kindStorageClasses:
		return kube.StorageClasses
	}
	return ""
}

type otherResourceView struct {
	uid  string
	tab  int
	yaml *resourceYAML
}

type resourceYAML struct {
	kind kube.ResourceKind
	text string
	err  error
	stop func()
	done bool
}

func (v *otherResourceView) clearYAML() {
	if v.yaml != nil && v.yaml.stop != nil {
		v.yaml.stop()
	}
	v.yaml = nil
}

func (v *otherResourceView) reset() {
	v.clearYAML()
	v.uid, v.tab = "", 0
}

func (s *kubeClusterState) otherResource() *kube.Resource {
	if s.other.uid == "" || s.data == nil {
		return nil
	}
	list := s.activeResourceList(s.data)
	if list == nil {
		return nil
	}
	if s.kind == kindCustom {
		if s.custom.list(s.data) == nil {
			return nil
		}
	} else if s.kind != kindPolicies && list.Kind != otherResourceKind(s.kind) {
		return nil
	}
	items := list.Items
	if i := slices.IndexFunc(items, func(r kube.Resource) bool { return r.UID == s.other.uid }); i >= 0 {
		return &items[i]
	}
	return nil
}

func (a *App) syncResourceYAML() {
	v := &a.cluster.other
	yamlTab := 2
	if item := a.cluster.otherResource(); a.cluster.kind == kindNodes || a.cluster.kind == kindNamespaces || a.cluster.kind == kindCustom || item != nil && item.Autoscaler != nil {
		yamlTab = 3
	}
	if v.tab != yamlTab {
		v.clearYAML()
		return
	}
	item := a.cluster.otherResource()
	if v.yaml != nil && (item == nil || v.yaml.kind != item.Kind) {
		v.clearYAML()
	}
	if v.yaml != nil || item == nil || a.ReadResourceYAML == nil || a.router.Path() != kubeClusterPage {
		return
	}
	in, _ := cliCopy(a.cliState(), "kubectl")
	request := &resourceYAML{kind: item.Kind}
	v.yaml = request
	target := kube.Target{Kubectl: in.Path, Context: a.router.Query("context")}
	request.stop = a.ReadResourceYAML(target, *item, func(text string, err error) {
		if v.yaml == request {
			request.text, request.err, request.done = text, err, true
			a.NotifyKube()
		}
	})
}

func (a *App) otherResourcesView(cl *kube.Cluster) {
	s := &a.cluster
	v := &s.other
	ctxName := ui.Untrack(func() string { return a.router.Query("context") })
	currentCluster := func() *kube.Cluster {
		if s.data != nil {
			if list := s.activeResourceList(s.data); list != nil {
				if s.kind == kindPolicies {
					view := *s.data
					view.Resources = list
					return &view
				}
				if list.Kind == otherResourceKind(s.kind) {
					return s.data
				}
			}
		}
		if cl == nil {
			return nil
		}
		if s.kind == kindPolicies {
			if list := s.activeResourceList(cl); list != nil {
				view := *cl
				view.Resources = list
				return &view
			}
		}
		return cl
	}
	visible := func(item kube.Resource, claims *kube.ClaimDetails) bool {
		return matchesOtherResource(item, resourceQuery(s.query), claims) && claimShows(s.claimFilter, item, claims) && nodeShows(s.nodeFilter, item.Node) && namespaceShows(s.namespaceFilter, item)
	}
	policyTabSig := boundSignal(func() int {
		a.readKube()
		return s.policyTab
	}, func(val int) {
		s.policyTab = val
		a.NotifyKube()
	})
	claimFilterSig := boundSignal(func() int {
		a.readKube()
		return s.claimFilter
	}, func(val int) {
		s.claimFilter = val
		a.NotifyKube()
	})
	querySig := boundSignal(func() string {
		a.readKube()
		return s.query
	}, func(val string) {
		s.query = val
		var claims *kube.ClaimDetails
		if cur := currentCluster(); cur != nil && cur.Resources != nil {
			claims = cur.Resources.Claims
		}
		if item := s.otherResource(); item != nil && !visible(*item, claims) {
			v.reset()
		}
		a.NotifyKube()
	})
	kubeToolbar(func() {
		ui.Dynamic(func() {
			a.readKube()
			cur := currentCluster()
			if cur == nil || cur.Resources == nil {
				return
			}
			if s.kind == kindPolicies {
				policyTabs(policyTabSig, cur.Policies)
			}
			if cur.Resources.Kind == kube.PersistentVolumeClaims {
				claimFilters(claimFilterSig, cur.Resources)
			}
			if cur.Resources.Kind == kube.Nodes {
				nodeFilters(s, cur.Resources.Items)
			}
			if s.kind == kindNamespaces {
				a.namespaceFilters(cur.Resources.Items)
			}
		})
	}, func() {
		if s.kind == kindNamespaces && a.BuildPlan != nil {
			ui.Dynamic(func() {
				a.readSnap()
				a.readOps()
				cli, ok := cliCopy(a.cliState(), "kubectl")
				kubeActionButton("plus", locales.KubeNamespaceNew(), controlHeight).
					Key("namespace-new").
					Disabled(!ok || a.op.running()).OnClick(func() {
					s.namespaceCreate = &namespaceCreateForm{context: ctxName, kubectl: cli.Path, open: true}
					a.NotifyKube()
				})
			})
		}
		ui.DynamicOn(func() string {
			a.readKube()
			cur := currentCluster()
			placeholder := locales.KubeDeploymentsSearch()
			if s.kind == kindNamespaces {
				placeholder = locales.KubeNamespaceSearch()
			}
			if cur != nil && cur.Resources != nil {
				switch cur.Resources.Kind {
				case kube.PersistentVolumeClaims:
					placeholder = locales.KubeStorageSearch()
				case kube.Nodes:
					placeholder = locales.KubeNodeSearch()
				case kube.Autoscalers:
					placeholder = locales.KubeAutoscalerSearch()
				}
			}
			return placeholder
		}, func(placeholder string) {
			kubeSearchField("cluster-query", querySig, &s.queryField, placeholder)
		})
	})
	ui.Dynamic(func() {
		a.readKube()
		a.readSnap()
		a.readOps()
		cur := currentCluster()
		if cur == nil || cur.Resources == nil {
			return
		}
		claims := cur.Resources.Claims
		if cur.Resources.Err != nil {
			a.clusterError(ctxName, cur.Resources.Err)
			return
		}
		var shown []kube.Resource
		for _, r := range cur.Resources.Items {
			if visible(r, claims) {
				shown = append(shown, r)
			}
		}
		slices.SortFunc(shown, func(a, b kube.Resource) int {
			if s.kind == kindPolicies {
				if priority := policyPriority(b) - policyPriority(a); priority != 0 {
					return priority
				}
			}
			if a.NamespaceInfo != nil && b.NamespaceInfo != nil {
				if priority := namespacePriority(b) - namespacePriority(a); priority != 0 {
					return priority
				}
			}
			if a.Node != nil && b.Node != nil {
				if priority := nodePriority(b.Node) - nodePriority(a.Node); priority != 0 {
					return priority
				}
			}
			if a.Kind == kube.PersistentVolumeClaims && claimProblem(a) != claimProblem(b) {
				if claimProblem(a) {
					return -1
				}
				return 1
			}
			if order := strings.Compare(a.Name, b.Name); order != 0 {
				return order
			}
			return strings.Compare(a.Namespace, b.Namespace)
		})
		if len(shown) == 0 {
			message := locales.KubeResourcesEmpty()
			if s.kind == kindNamespaces || cur.Resources.Kind == kube.Nodes || cur.Resources.Kind == kube.PersistentVolumes || cur.Resources.Kind == kube.StorageClasses {
				message = locales.KubeResourcesEmptyCluster()
			}
			if resourceQuery(s.query) != "" {
				message = locales.SearchNoResults(s.query)
			} else if len(cur.Resources.Items) > 0 {
				if s.kind == kindNamespaces {
					message = locales.KubeNamespaceFilterEmpty()
				} else if cur.Resources.Kind == kube.Nodes {
					message = locales.KubeNodeFilterEmpty()
				} else {
					message = locales.KubeStorageFilterEmpty()
				}
			}
			toolNote(message)
			return
		}
		sort := s.sortOf(s.kind)
		usage := func(r kube.Resource, memory bool) float64 {
			if r.Node == nil || r.Node.Usage == nil {
				return -1
			}
			if memory {
				return r.Node.Usage.Memory
			}
			return r.Node.Usage.CPU
		}
		sortRows(*sort, shown, map[string]func(x, y kube.Resource) int{
			"name": func(x, y kube.Resource) int {
				return cmp.Or(cmp.Compare(x.Name, y.Name), cmp.Compare(x.Namespace, y.Namespace))
			},
			"status": func(x, y kube.Resource) int {
				lx, _, _ := otherResourceStatus(x, claims)
				ly, _, _ := otherResourceStatus(y, claims)
				return cmp.Compare(lx, ly)
			},
			// The newest first, as the column reads ages.
			"age":    func(x, y kube.Resource) int { return y.Created.Compare(x.Created) },
			"cpu":    func(x, y kube.Resource) int { return cmp.Compare(usage(x, false), usage(y, false)) },
			"memory": func(x, y kube.Resource) int { return cmp.Compare(usage(x, true), usage(y, true)) },
		})
		selected := s.otherResource()
		uid := ""
		if selected != nil && visible(*selected, claims) {
			uid = selected.UID
		}
		tracks := []style.Track{style.Fr(1), style.Fixed(166), style.Fixed(66)}
		headers := []sortColumn{
			sortCol(locales.KubeClusterName(), "name"),
			sortCol(locales.KubeClusterStatus(), "status"),
			sortColRight(locales.KubeClusterAge(), "age"),
		}
		showAge := true
		if uid != "" {
			tracks = []style.Track{style.Fr(1), style.Fixed(124)}
			headers = headers[:2]
			showAge = false
		}
		if s.kind == kindPolicies {
			if uid == "" {
				tracks = []style.Track{style.Fr(1), style.Fixed(148), style.Fixed(66)}
			}
			if cur.Resources.Kind == kube.Autoscalers {
				headers[1].label = locales.KubeReplicas()
			}
		}
		if s.kind == kindNamespaces {
			if uid == "" {
				tracks = []style.Track{style.Fr(1), style.Fixed(140), style.Fixed(66)}
			} else {
				tracks = []style.Track{style.Fr(1), style.Fixed(140)}
			}
		}
		if s.kind == kindServiceAccounts {
			tracks = []style.Track{style.Fr(1), style.Fixed(66)}
			headers = []sortColumn{sortCol(locales.KubeClusterName(), "name"), sortColRight(locales.KubeClusterAge(), "age")}
			showAge = true
		}
		if cur.Resources.Kind == kube.Nodes {
			a.metricsNotice(cur.MetricsErr)
			tracks = []style.Track{style.Fr(1), style.Fixed(116)}
			headers = []sortColumn{sortCol(locales.KubeClusterName(), "name"), sortCol(locales.KubeClusterStatus(), "status")}
			showAge = false
			if uid == "" {
				tracks = append(tracks, style.Fixed(66), style.Fixed(104), style.Fixed(104))
				headers = append(headers,
					sortColRight(locales.KubeClusterAge(), "age"),
					sortColRight(locales.ResourcesKpiCpu(), "cpu"),
					sortColRight(locales.KubeMetricsMemory(), "memory"),
				)
				showAge = true
			}
		}
		workloadPanes(func() {
			sortHead(tracks, nil, sort, a.NotifyKube, headers...)
		}, func() {
			for _, r := range shown {
				rowStyle := style.Of(
					style.MinHeight(kubeRowMinHeight),
					style.Padding(6, 16),
					style.BorderColor(pal.Line),
					style.BorderWidth(0, 0, 1, 0),
					style.Hover(style.Background(pal.RowHover)),
				)
				if r.UID == uid {
					rowStyle = style.Of(rowStyle, style.Background(pal.ActiveRow), style.Hover(style.Background(pal.ActiveRow)))
				}
				row := resourceGrid(ui.ButtonBase().Key("other-resource-"+r.UID), tracks).
					Label(r.Name).Style(rowStyle).
					OnClick(func() {
						s.toggleWorkload(&v.uid, r.UID)
						v.clearYAML()
						v.tab = 0
						s.resourceLink = resourceLink{}
						a.NotifyKube()
					})
				ref := ops.KubeResource{Name: r.Name}
				if kind := resourceRefKind(r.Kind); kind != "" {
					ref = a.resourceRef(kind, r.Namespace, r.Name, r.UID)
				}
				var extra func(*ui.Menu)
				if r.Kind == kube.StatefulSets || r.Kind == kube.DaemonSets {
					extra = func(m *ui.Menu) {
						if a.StreamLogs != nil && a.WatchCluster != nil && ref.Kubectl != "" {
							m.Item(locales.KubeLogsOpen()).Icon(menuIcon("scroll-text")).OnClick(func() {
								a.openOwnerLogs(ref)
							})
						}
						if a.BuildPlan != nil && ref.Kubectl != "" && !r.Deleting {
							m.Item(locales.KubeRestartOpen()).Icon(menuIcon("refresh-cw")).OnClick(func() {
								a.planRestart(a.resourceForm(ref))
							})
						}
					}
				}
				a.resourceContextMenu(row, ref, extra)
				s.revealWorkloadRow(row, r.UID)
				row.Children(func() {
					ui.Column().Style(style.Gap(1), style.MinWidth(0)).Children(func() {
						clippedTip(r.Name, "", 13, 500)
						if r.Namespace != "" && len(a.clusterNamespaces(ctxName)) != 1 {
							clipped(r.Namespace).Style(style.FontSize(10.5), style.TextColor(pal.TextFaint))
						}
					})
					if s.kind != kindServiceAccounts {
						label, bg, fg := otherResourceStatus(r, claims)
						workloadStatus(label, bg, fg)
					}
					if showAge {
						ageCell(r.Created, style.Palette.TextMuted)
					}
					if r.Node != nil && uid == "" {
						podMetricCell(r.Node.Usage, kube.Resources{}, false)
						podMetricCell(r.Node.Usage, kube.Resources{}, true)
					}
				})
			}
		}, uid, func() { a.otherResourceDetail(cur, *selected) })
	})
}

// resourceRefKind is the kind Hearth edits and deletes of the list's kind,
// "" for one it only shows.
func resourceRefKind(kind kube.ResourceKind) string {
	switch kind {
	case kube.Nodes:
		return "Node"
	case kube.NamespaceKind:
		return "Namespace"
	case kube.StatefulSets:
		return "StatefulSet"
	case kube.DaemonSets:
		return "DaemonSet"
	case kube.ReplicaSets:
		return "ReplicaSet"
	case kube.ConfigMaps:
		return "ConfigMap"
	case kube.Ingresses:
		return "Ingress"
	case kube.NetworkPolicies:
		return "NetworkPolicy"
	case kube.PersistentVolumeClaims:
		return "PersistentVolumeClaim"
	case kube.ServiceAccounts:
		return "ServiceAccount"
	case kube.Autoscalers:
		return "HorizontalPodAutoscaler"
	case kube.DisruptionBudgets:
		return "PodDisruptionBudget"
	case kube.ResourceQuotas:
		return "ResourceQuota"
	case kube.LimitRanges:
		return "LimitRange"
	}
	return ""
}

func resourceQuery(query string) string { return strings.ToLower(strings.TrimSpace(query)) }

func otherResourceAge(r kube.Resource) string {
	if r.Created.IsZero() {
		return ""
	}
	return age(r.Created)
}

func matchesOtherResource(r kube.Resource, query string, claims *kube.ClaimDetails) bool {
	match := func(text string) bool { return strings.Contains(strings.ToLower(text), query) }
	if r.NamespaceInfo != nil {
		for key, value := range r.NamespaceInfo.Labels {
			if match(key + "=" + value) {
				return true
			}
		}
	}
	if r.Node != nil {
		for key, value := range r.Node.Labels {
			if match(key + "=" + value) {
				return true
			}
		}
		for _, taint := range r.Node.Taints {
			if match(taint.String()) {
				return true
			}
		}
	}
	if claims != nil && slices.ContainsFunc(claims.Consumers[claimKey(r)], func(p kube.ClaimConsumer) bool { return match(p.Name) }) {
		return true
	}
	return match(r.Namespace+"/"+r.Name) || r.Autoscaler != nil && match(r.Autoscaler.Target.Kind+"/"+r.Autoscaler.Target.Name) || match(r.Storage.Class) || match(r.Storage.Provisioner) || slices.ContainsFunc(r.Keys, match) ||
		slices.ContainsFunc(r.Routes, func(route kube.IngressRoute) bool { return match(route.Host) || match(route.Service) })
}

func otherResourceStatus(item kube.Resource, claims *kube.ClaimDetails) (string, style.Color, style.Color) {
	if item.NamespaceInfo != nil {
		return namespaceStatus(item)
	}
	if item.Deleting {
		return locales.KubeResourceTerminating(), pal.WarningSoft, pal.WarningText
	}
	switch item.Kind {
	case kube.Autoscalers, kube.DisruptionBudgets, kube.ResourceQuotas, kube.LimitRanges:
		return policyStatus(item)
	case kube.Nodes:
		return nodeStatus(item.Node)
	case kube.PersistentVolumeClaims, kube.PersistentVolumes, kube.StorageClasses:
		return storageStatus(item, claims)
	case kube.StatefulSets, kube.DaemonSets, kube.ReplicaSets, kube.Endpoints:
		label := fmt.Sprintf("%d/%d", item.Ready, item.Desired)
		switch {
		case item.Desired == 0:
			return label, pal.Muted, style.Palette.TextMuted
		case item.Ready < item.Desired:
			return label, pal.WarningSoft, pal.WarningText
		}
		return label, pal.SuccessSoft, pal.SuccessText
	case kube.Ingresses:
		if len(item.Addresses) == 0 {
			return locales.KubeResourceNoAddress(), pal.WarningSoft, pal.WarningText
		}
		return item.Addresses[0], pal.SuccessSoft, pal.SuccessText
	case kube.ServiceAccounts:
		return "", pal.Muted, style.Palette.TextMuted
	case kube.NetworkPolicies:
		return strings.Join(item.PolicyTypes, " · "), pal.Muted, style.Palette.TextMuted
	}
	return locales.KubeResourceKeyCount(len(item.Keys)), pal.Muted, style.Palette.TextMuted
}

func (a *App) otherResourceDetail(cl *kube.Cluster, item kube.Resource) {
	s := &a.cluster
	v := &s.other
	label, bg, fg := otherResourceStatus(item, cl.Resources.Claims)
	kind := clusterKindOptions()[s.kind]
	if item.NamespaceInfo != nil {
		kind.label = locales.KubeNamespaceLabel()
	}
	if s.kind == kindPolicies {
		kind.label = policyKindName(item.Kind)
	}
	events, read := clusterEvents(cl, item.UID)
	detailFrame(v.tab, false, func() {
		meta := []string{kind.label}
		if n := item.Node; n != nil {
			meta = append(meta, n.Roles...)
			for _, value := range []string{n.Version, n.OS, n.Runtime} {
				if value != "" {
					meta = append(meta, value)
				}
			}
		}
		for _, value := range []string{item.Namespace, item.Storage.Requested, strings.Join(item.Storage.AccessModes, ", ")} {
			if value != "" {
				meta = append(meta, value)
			}
		}
		if hpa := item.Autoscaler; hpa != nil {
			meta = append(meta, hpa.Target.Kind+" "+hpa.Target.Name)
		}
		if created := otherResourceAge(item); created != "" {
			meta = append(meta, locales.KubeCreatedAgo(created))
		}
		var badge *kubeDetailBadge
		if label != "" {
			badge = &kubeDetailBadge{label: label, bg: bg, fg: fg}
		}
		var extra func()
		if item.Owner.Kind != "" {
			extra = func() { a.ownerChip(item.Namespace, item.Owner) }
		}
		var ref ops.KubeResource
		if refKind := resourceRefKind(item.Kind); refKind != "" {
			ref = a.resourceRef(refKind, item.Namespace, item.Name, item.UID)
		}
		hasNodeActions := item.Node != nil && a.BuildPlan != nil && ref.UID != "" && ref.Kubectl != "" && !item.Deleting
		hasNSActions := item.NamespaceInfo != nil
		hasLogs := (item.Kind == kube.StatefulSets || item.Kind == kube.DaemonSets) && a.StreamLogs != nil && a.WatchCluster != nil && ref.Kubectl != ""
		hasRestart := (item.Kind == kube.StatefulSets || item.Kind == kube.DaemonSets) && a.BuildPlan != nil && ref.Kubectl != "" && !item.Deleting
		hasManage := ref.UID != "" && ref.Kubectl != "" && a.BuildPlan != nil && item.Node == nil && item.NamespaceInfo == nil && !item.Deleting
		var actions func()
		if hasNodeActions || hasNSActions || hasLogs || hasRestart || hasManage {
			actions = func() {
				if hasNodeActions {
					a.nodeActions(item)
				}
				if hasNSActions {
					a.namespaceHeaderActions(item)
				}
				if hasLogs {
					a.ownerLogsButton(ref)
				}
				if hasRestart {
					a.deploymentRestart(ref, false)
				}
				if hasManage {
					a.resourceActions(ref, -1)
				}
			}
		}
		count := ""
		if read && cl.Resources.EventsErr == nil {
			count = strconv.Itoa(len(events))
		}
		tabs := []segment{{locales.KubeTabOverview(), ""}}
		if item.Node != nil {
			pods := ""
			if read && cl.Resources.NodePodsErr == nil {
				pods = strconv.Itoa(len(cl.Resources.NodePods))
			}
			tabs = append(tabs, segment{"Pods", pods})
		}
		if item.NamespaceInfo != nil {
			members := ""
			if read && cl.Resources.NamespaceMembersErr == nil {
				members = strconv.Itoa(len(cl.Resources.NamespaceMembers))
			}
			tabs = append(tabs, segment{locales.KubeNamespaceContents(), members})
		}
		if item.Autoscaler != nil {
			tabs = append(tabs, segment{locales.KubeAutoscalerMetrics(), strconv.Itoa(len(item.Autoscaler.Metrics))})
		}
		tabs = append(tabs, segment{locales.KubeTabEvents(), count}, segment{locales.KubeResourceYaml(), ""})
		if v.tab < 0 || v.tab >= len(tabs) {
			v.tab = 0
		}
		tabSig := boundSignal(func() int {
			a.readKube()
			return v.tab
		}, func(val int) {
			v.tab = val
			a.syncResourceYAML()
			a.NotifyKube()
		})
		kubeDetailHeader(kubeDetailHeaderSpec{
			icon:     kind.icon,
			title:    item.Name,
			badge:    badge,
			subtitle: strings.Join(meta, " · "),
			extra:    extra,
			onClose: func() {
				v.reset()
				a.NotifyKube()
			},
			tabs: func() {
				segments("resource-tabs", tabSig, tabs)
			},
			actions: actions,
		})
	}, func() {
		tab := v.tab
		if item.Node != nil && tab > 0 {
			if tab == 1 {
				nodePodsView(cl.Resources, read)
				return
			}
			tab--
		}
		if item.NamespaceInfo != nil && tab > 0 {
			if tab == 1 {
				namespaceMembersView(cl.Resources, read, false)
				return
			}
			tab--
		}
		if item.Autoscaler != nil && tab > 0 {
			if tab == 1 {
				autoscalerMetricsView(item.Autoscaler.Metrics)
				return
			}
			tab--
		}
		switch tab {
		case 1:
			if read && cl.Resources.EventsErr != nil {
				warningRow(cl.Resources.EventsErr.Error())
			} else {
				eventList(events, read, 0)
			}
		case 2:
			a.otherResourceYAML(v)
		default:
			switch item.Kind {
			case kube.NamespaceKind:
				namespaceOverview(item, cl.Resources, read, &v.tab)
			case kube.Autoscalers, kube.DisruptionBudgets, kube.ResourceQuotas, kube.LimitRanges:
				a.policyOverview(item, cl.Policies)
			case kube.Nodes:
				nodeOverview(item.Node, cl.Resources, read)
			case kube.PersistentVolumeClaims, kube.PersistentVolumes, kube.StorageClasses:
				a.storageOverview(item, cl.Resources.Claims, events)
			default:
				if item.Kind == kube.StatefulSets && !item.Deleting {
					a.workloadScale(a.resourceRef("StatefulSet", item.Namespace, item.Name, item.UID), item.Desired)
				}
				a.resourceOverview(item)
				d := relationshipsFor(cl, item.Namespace, item.UID)
				a.resourceRelationships(d.Links, d.Errors)
			}
		}
	})
}

func formatLabels(labels map[string]string) string {
	if len(labels) == 0 {
		return ""
	}
	pairs := make([]string, 0, len(labels))
	for _, key := range slices.Sorted(maps.Keys(labels)) {
		pairs = append(pairs, key+"="+labels[key])
	}
	return strings.Join(pairs, ", ")
}

func (a *App) resourceOverview(item kube.Resource) {
	c := ui.Current()
	var facts [][2]string
	add := func(label, value string) {
		if value != "" {
			facts = append(facts, [2]string{label, value})
		}
	}
	add(locales.KubeResourceSelector(), formatLabels(item.Selector))
	switch item.Kind {
	case kube.StatefulSets, kube.DaemonSets, kube.ReplicaSets:
		add(locales.KubeReplicas(), fmt.Sprintf("%d/%d", item.Ready, item.Desired))
		if item.Kind != kube.ReplicaSets {
			add(locales.KubeResourceUpdated(), strconv.Itoa(item.Updated))
		}
		add(locales.KubeResourceImages(), strings.Join(item.Images, " · "))
		add(locales.KubeResourceService(), item.Service)
		add(locales.KubeResourceStrategy(), item.Strategy)
		add(locales.KubeResourcePodOrder(), item.PodOrder)
	case kube.Ingresses:
		add(locales.KubeResourceClass(), item.IngressClass)
		add(locales.KubeResourceAddresses(), strings.Join(item.Addresses, ", "))
		add("TLS", strings.Join(item.TLSSecrets, ", "))
	case kube.Endpoints:
		add(locales.KubeResourceAddresses(), strings.Join(item.Addresses, ", "))
		add(locales.KubeResourceNotReady(), strings.Join(item.NotReadyAddresses, ", "))
		var ports []string
		for _, p := range item.Ports {
			ports = append(ports, p.DetailString())
		}
		add(locales.KubeResourcePorts(), strings.Join(ports, ", "))
	case kube.NetworkPolicies:
		add(locales.KubeClusterStatus(), strings.Join(item.PolicyTypes, " · "))
		add(locales.KubeResourceIngressRules(), strconv.Itoa(item.IngressRules))
		add(locales.KubeResourceEgressRules(), strconv.Itoa(item.EgressRules))
	case kube.ServiceAccounts:
		add("UID", item.UID)
	case kube.ConfigMaps:
		add(locales.KubeSecretKeys(), strconv.Itoa(len(item.Keys)))
		if item.Immutable {
			add(locales.KubeResourceImmutable(), "true")
		}
	}
	add(locales.KubeLabels(), formatLabels(item.Labels))
	detailSection(locales.KubeFacts())
	factRows(facts)
	if len(item.Routes) > 0 {
		detailSection(locales.KubeResourceIngressRules())
		for i, route := range item.Routes {
			if route.Host == "" && len(item.Addresses) != 0 {
				route.Host = item.Addresses[0]
			}
			address := route.URL()
			ui.Row().Key("route-"+strconv.Itoa(i)).Style(style.Padding(5, 16), style.Gap(8), style.Align(style.Center)).Children(func() {
				text := route.Host + route.Path
				if route.Service != "" {
					text += " → " + route.Service + ":" + route.Port
				}
				ui.Text(text).Style(style.Font(FontMono), style.FontSize(11.5), style.Grow(1), style.MinWidth(0))
				if address != "" {
					iconButtonTip("external-link", locales.KubeClusterOpen(), address).
						OnClick(func() { c.OpenURL(address) })
				}
			})
		}
	}
	if item.Kind == kube.ConfigMaps {
		ui.Row().Style(style.Padding(8, 16, 4, 16), style.Align(style.Center), style.Gap(8)).Children(func() {
			ui.Text(locales.KubeSecretKeys()).Style(style.FontSize(12.5), style.FontWeight(600), style.Grow(1))
			if !a.cluster.kv.matches("ConfigMap", item.UID) && !item.Immutable && a.BuildPlan != nil {
				kubeActionButton("sliders-horizontal", locales.KubeKvEdit(), podActionHeight).
					Key("cm-kv-edit").
					Disabled(a.op.running()).OnClick(func() { a.startConfigMapKVEdit(item) })
			}
		})
		if a.cluster.kv.matches("ConfigMap", item.UID) {
			a.renderKVEditor(item.Immutable)
		} else if len(item.Keys) > 0 {
			for _, key := range item.Keys {
				ui.Text(key).Style(style.Padding(5, 16), style.Font(FontMono), style.FontSize(11.5), style.TextColor(style.Palette.TextMuted)).Selectable()
			}
		}
	} else if len(item.Keys) > 0 {
		detailSection(locales.KubeSecretKeys())

		for _, key := range item.Keys {
			ui.Text(key).Style(style.Padding(5, 16), style.Font(FontMono), style.FontSize(11.5), style.TextColor(style.Palette.TextMuted)).Selectable()
		}
	}
}

func (a *App) otherResourceYAML(v *otherResourceView) {
	c := ui.Current()
	request := v.yaml
	ui.Column().Style(style.Padding(8, 16), style.Gap(8)).Children(func() {
		switch {
		case request == nil || !request.done:
			ui.Spinner().Style(style.Width(13), style.Height(13))
		case request.err != nil:
			warningRow(request.err.Error())
			ui.Button(locales.KubeClusterRetry()).OnClick(func() {
				v.clearYAML()
				a.syncResourceYAML()
				a.NotifyKube()
			})
		default:
			kubeActionButton("copy", locales.KubeResourceCopyYAML(), podActionHeight).
				Key("yaml-copy").
				Style(style.AlignSelf(style.End)).OnClick(func() { c.WriteClipboard(request.text) })
			ui.Text(request.text).Style(style.Font(FontMono), style.FontSize(11.5)).Selectable()
		}
	})
}
