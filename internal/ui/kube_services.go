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

const (
	serviceAll = iota
	serviceNoPods
	serviceForwarded
	serviceExternal
)

func serviceHasNoPods(s kube.Service) bool { return s.PodsKnown && s.Pods == 0 }

func serviceNeedsAttention(s kube.Service) bool {
	return s.PodsKnown && (s.Pods == 0 || s.Ready < s.Pods)
}

func (a *App) serviceForwarded(s kube.Service, context string) bool {
	return slices.ContainsFunc(a.forwards, func(f *portForward) bool {
		t := f.target
		return f.pod.Name != "" && !f.stopping && !f.ended && t.Kind == "service" && t.Context == context && t.Namespace == s.Namespace && t.UID == s.UID
	})
}

func (a *App) servicesView(cl *kube.Cluster) {
	s := &a.cluster
	currentCluster := func() *kube.Cluster {
		if s.data != nil && s.data.Services != nil {
			return s.data
		}
		return cl
	}
	filterSig := boundSignal(
		func() int { a.readKube(); return s.serviceFilter },
		func(v int) { s.serviceFilter = v; a.NotifyKube() },
	)
	querySig := boundSignal(
		func() string { a.readKube(); return s.query },
		func(v string) { s.query = v; a.NotifyKube() },
	)
	compute := func(cur *kube.Cluster) (counts [4]int, shown []kube.Service, selected kube.Service, ids []string, bulkSelected []kubeBulkTarget) {
		if cur == nil {
			return
		}
		context := a.router.Query("context")
		q := strings.ToLower(strings.TrimSpace(s.query))
		for _, service := range cur.Services {
			filters := [...]bool{true, serviceHasNoPods(service), a.serviceForwarded(service, context), service.External}
			for i, match := range filters {
				if match {
					counts[i]++
				}
			}
			if filters[s.serviceFilter] && strings.Contains(strings.ToLower(service.Namespace+"/"+service.Name), q) {
				shown = append(shown, service)
				if service.UID == s.service {
					selected = service
				}
			}
		}
		slices.SortStableFunc(shown, func(a, b kube.Service) int {
			if serviceNeedsAttention(a) != serviceNeedsAttention(b) {
				if serviceNeedsAttention(a) {
					return -1
				}
				return 1
			}
			return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.Namespace, b.Namespace))
		})
		sort := s.sortOf(kindServices)
		sortRows(*sort, shown, map[string]func(x, y kube.Service) int{
			"name": func(x, y kube.Service) int { return cmp.Compare(x.Name, y.Name) },
			"pods": func(x, y kube.Service) int {
				return cmp.Or(cmp.Compare(serviceReadyShare(x), serviceReadyShare(y)), cmp.Compare(x.Pods, y.Pods))
			},
			"type":  func(x, y kube.Service) int { return cmp.Compare(x.Type, y.Type) },
			"ip":    func(x, y kube.Service) int { return cmp.Compare(x.ClusterIP, y.ClusterIP) },
			"ports": func(x, y kube.Service) int { return cmp.Compare(servicePortLabels(x), servicePortLabels(y)) },
			"age":   func(x, y kube.Service) int { return y.Created.Compare(x.Created) },
		})
		for _, service := range shown {
			if service.UID == "" {
				continue
			}
			ids = append(ids, service.UID)
			if s.bulk.selected[service.UID] {
				bulkSelected = append(bulkSelected, kubeBulkTarget{ref: a.resourceRef("Service", service.Namespace, service.Name, service.UID)})
			}
		}
		return
	}
	kubeToolbar(func() {
		ui.DynamicOn(func() [4]int {
			a.readKube()
			counts, _, _, _, _ := compute(currentCluster())
			return counts
		}, func(counts [4]int) {
			segments("service-filter", filterSig, []segment{
				{locales.TabAll(), strconv.Itoa(counts[serviceAll])},
				{locales.KubeServicesNoPods(), strconv.Itoa(counts[serviceNoPods])},
				{locales.KubeServicesForwarded(), strconv.Itoa(counts[serviceForwarded])},
				{locales.KubeServicesExternal(), strconv.Itoa(counts[serviceExternal])},
			})
		})
	}, func() {
		kubeSearchField("cluster-query", querySig, &s.queryField, locales.KubeServicesSearch())
	})
	type paneKey struct {
		state  int // 0=ok, 1=empty, 2=nomatch
		uid    string
		narrow bool
	}
	ui.DynamicOn(func() paneKey {
		a.readKube()
		cur := currentCluster()
		_, shown, selected, _, _ := compute(cur)
		if cur == nil || len(cur.Services) == 0 {
			return paneKey{state: 1}
		}
		if len(shown) == 0 {
			return paneKey{state: 2}
		}
		return paneKey{uid: selected.UID, narrow: narrow()}
	}, func(pk paneKey) {
		switch pk.state {
		case 1:
			toolNote(locales.KubeResourcesEmpty())
			return
		case 2:
			toolNote(locales.NothingMatches())
			return
		}
		actionsW := podRowActionsWidth(false)
		tracks := []style.Track{style.Fixed(18), style.Fr(1.25), style.Fr(0.85), style.Fixed(96), style.Fr(0.9), style.Fr(1.0), style.Fixed(56), style.Fixed(actionsW)}
		if pk.narrow {
			tracks = []style.Track{style.Fixed(18), style.Fr(1.2), style.Fr(0.8), style.Fixed(86), style.Fr(0.85), style.Fr(0.95), style.Fixed(48), style.Fixed(actionsW)}
		}
		headers := []sortColumn{
			sortCol(locales.KubeClusterName(), "name"),
			sortCol(locales.KubeServicesPods(), "pods"),
			sortCol(locales.KubeServicesType(), "type"),
			sortCol(locales.KubeServicesClusterIP(), "ip"),
			sortCol(locales.PortsTitle(), "ports"),
			sortColRight(locales.KubeClusterAge(), "age"),
			{},
		}
		compact := pk.uid != ""
		if compact {
			tracks = []style.Track{style.Fixed(18), style.Fr(1.4), style.Fr(1)}
			headers = []sortColumn{sortCol(locales.KubeClusterName(), "name"), sortCol(locales.KubeServicesPods(), "pods")}
		}
		dataTracks := tracks[1:]
		if !compact {
			dataTracks = tracks[1 : len(tracks)-1]
		}
		var detail func()
		if compact {
			detail = func() {
				cur := currentCluster()
				if cur == nil {
					return
				}
				if idx := slices.IndexFunc(cur.Services, func(svc kube.Service) bool { return svc.UID == pk.uid }); idx >= 0 {
					a.serviceDetail(cur, cur.Services[idx])
				}
			}
		}
		type headKey struct {
			sort       tableSort
			hasKubectl bool
			idsKey     string
		}
		type serviceListModel struct {
			keys  []string
			byKey map[string]kube.Service
		}
		svcKey := func(svc kube.Service) string {
			if svc.UID != "" {
				return svc.UID
			}
			return svc.Namespace + "/" + svc.Name
		}
		listMemo := ui.NewMemo(func() *serviceListModel {
			a.readKube()
			_, shown, _, _, _ := compute(currentCluster())
			keys := make([]string, len(shown))
			byKey := make(map[string]kube.Service, len(shown))
			for i, svc := range shown {
				k := svcKey(svc)
				keys[i] = k
				byKey[k] = svc
			}
			return &serviceListModel{keys: keys, byKey: byKey}
		})
		workloadPanes(func() {
			ui.DynamicOn(func() headKey {
				a.readKube()
				a.readSnap()
				_, _, _, ids, _ := compute(currentCluster())
				_, hasKubectl := cliCopy(a.cliState(), "kubectl")
				return headKey{
					sort:       *s.sortOf(kindServices),
					hasKubectl: hasKubectl,
					idsKey:     strings.Join(ids, "\x00"),
				}
			}, func(k headKey) {
				var ids []string
				if k.idsKey != "" {
					ids = strings.Split(k.idsKey, "\x00")
				}
				sort := s.sortOf(kindServices)
				sortHead(tracks, func() {
					if k.hasKubectl {
						s.bulk.checkbox("services-select-all", locales.KubeBulkSelectAll(), ids)
					}
				}, sort, a.NotifyKube, headers...)
			})
		}, func() {
			ui.For(func() []string {
				return listMemo.Get().keys
			}, func(k string) string { return k }, func(rowKey string) {
				currentSvc := func() (kube.Service, bool) {
					svc, ok := listMemo.Get().byKey[rowKey]
					return svc, ok
				}
				peekSvc := func() (kube.Service, bool) {
					m := listMemo.Peek()
					if m == nil {
						return kube.Service{}, false
					}
					svc, ok := m.byKey[rowKey]
					return svc, ok
				}
				initial, _ := peekSvc()
				line := workloadSelectionRow(pal.Line).Style(style.Dynamic(func() style.Attr {
					svc, ok := currentSvc()
					if !ok {
						return style.Of()
					}
					switch {
					case svc.UID != "" && svc.UID == s.service:
						return style.Background(pal.ActiveRow)
					case serviceNeedsAttention(svc):
						return style.Background(pal.DangerSoft.Alpha(0.35))
					default:
						return style.Of()
					}
				}))
				line.Children(func() {
					var rowIDs []string
					if initial.UID != "" {
						rowIDs = []string{initial.UID}
					}
					ui.Column().Style(style.Width(18), style.NoShrink(true), style.Align(style.Start), style.Justify(style.Center)).Children(func() {
						ui.Show(func() bool {
							a.readSnap()
							_, hasKubectl := cliCopy(a.cliState(), "kubectl")
							return hasKubectl
						}, func() {
							s.bulk.checkbox("service-select", locales.KubeBulkSelect(initial.Name), rowIDs)
						})
					})
					row := resourceGrid(ui.ButtonBase().Key("select-service-"+initial.UID), dataTracks).
						Style(style.Padding(6, 0), style.MinHeight(kubeRowMinHeight), style.Grow(1), style.MinWidth(0)).Label(initial.Namespace + "/" + initial.Name).
						OnClick(func() {
							s.toggleWorkload(&s.service, initial.UID)
							a.NotifyKube()
						})
					ref := ui.Untrack(func() ops.KubeResource {
						return a.resourceRef("Service", initial.Namespace, initial.Name, initial.UID)
					})
					a.resourceContextMenu(row, ref, nil)
					s.revealWorkloadRow(row, initial.UID)
					row.Children(func() {
						ui.Column().Style(style.MinWidth(0), style.Gap(1)).Children(func() {
							clippedTip(initial.Name, "", 13, 500)
							clipped(initial.Namespace).Style(style.FontSize(10.5), style.TextColor(pal.TextFaint))
						})
						type readyKey struct {
							label     string
							attention bool
						}
						ui.DynamicOn(func() readyKey {
							svc, ok := currentSvc()
							if !ok {
								return readyKey{label: "—"}
							}
							return readyKey{label: serviceReadyLabel(svc), attention: serviceNeedsAttention(svc)}
						}, func(k readyKey) {
							color := style.Palette.TextMuted
							if k.attention {
								color = pal.WarningText
							}
							clipped(k.label).Style(style.FontSize(12), style.TextColor(color))
						})
						if !compact {
							ui.DynamicOn(func() string {
								svc, ok := currentSvc()
								if !ok {
									return ""
								}
								return svc.Type
							}, func(svcType string) {
								workloadStatus(svcType, pal.Muted, style.Palette.TextMuted)
							})
							clipped(func() string {
								svc, ok := currentSvc()
								if !ok {
									return "—"
								}
								return cmp.Or(svc.ClusterIP, "—")
							}).Style(style.Font(FontMono), style.FontSize(12), style.TextColor(style.Palette.TextMuted))
							clipped(func() string {
								svc, ok := currentSvc()
								if !ok {
									return "—"
								}
								return cmp.Or(servicePortLabels(svc), "—")
							}).Style(style.Font(FontMono), style.FontSize(12), style.TextColor(style.Palette.TextMuted))
							ui.DynamicOn(func() string {
								svc, ok := currentSvc()
								if !ok || svc.Created.IsZero() {
									return ""
								}
								return age(svc.Created)
							}, func(_ string) {
								if svc, ok := peekSvc(); ok {
									ageCell(svc.Created, style.Palette.TextMuted)
								}
							})
						}
					})
					if !compact {
						type svcActionsKey struct {
							portsKey   string
							hasKubectl bool
						}
						ui.Row().Style(style.Width(actionsW), style.NoShrink(true), style.Align(style.Center), style.Justify(style.End)).Children(func() {
							ui.DynamicOn(func() svcActionsKey {
								a.readSnap()
								_, hasKubectl := cliCopy(a.cliState(), "kubectl")
								svc, ok := currentSvc()
								if !ok {
									return svcActionsKey{hasKubectl: hasKubectl}
								}
								return svcActionsKey{
									portsKey:   servicePortLabels(svc) + "|" + strconv.FormatBool(svc.HasSelector),
									hasKubectl: hasKubectl,
								}
							}, func(_ svcActionsKey) {
								if svc, ok := peekSvc(); ok {
									a.serviceActions(svc)
								}
							})
						})
					}
				})
			})
		}, pk.uid, detail)
	})
	type bulkKey struct {
		idsKey     string
		blocked    bool
		hasKubectl bool
	}
	ui.DynamicOn(func() bulkKey {
		a.readKube()
		a.readOps()
		a.readSnap()
		_, _, _, _, bulkSelected := compute(currentCluster())
		if len(bulkSelected) == 0 {
			return bulkKey{}
		}
		ids := make([]string, len(bulkSelected))
		for i, t := range bulkSelected {
			ids[i] = t.ref.UID
		}
		return bulkKey{
			idsKey:     strings.Join(ids, "\x00"),
			blocked:    s.bulk.busy || a.op.running(),
			hasKubectl: bulkSelected[0].ref.Kubectl != "",
		}
	}, func(k bulkKey) {
		if k.idsKey == "" {
			return
		}
		bulkSelected := ui.Untrack(func() []kubeBulkTarget {
			_, _, _, _, selected := compute(currentCluster())
			return selected
		})
		a.kubeBulkBar(bulkSelected)
	})
}

func (a *App) serviceDetail(cl *kube.Cluster, selected kube.Service) {
	s := &a.cluster
	tabSig := boundSignal(
		func() int { a.readKube(); return s.tab },
		func(v int) { s.tab = v; a.NotifyKube() },
	)
	current := func() (*kube.Cluster, kube.Service) {
		cur := cl
		if s.data != nil && s.data.Services != nil {
			cur = s.data
		}
		svc := selected
		if cur != nil {
			if idx := slices.IndexFunc(cur.Services, func(item kube.Service) bool { return item.UID == selected.UID }); idx >= 0 {
				svc = cur.Services[idx]
			}
		}
		return cur, svc
	}
	ref := a.resourceRef("Service", selected.Namespace, selected.Name, selected.UID)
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
				name       string
				ns         string
				svcType    string
				ageStr     string
				eventsText string
				portsKey   string
				hasKubectl bool
				busy       bool
				opRunning  bool
			}
			ui.DynamicOn(func() headerKey {
				a.readKube()
				a.readOps()
				a.readSnap()
				cur, svc := current()
				events, read := clusterEvents(cur, svc.UID)
				eventsText := ""
				if read && cur.EventsErr == nil {
					eventsText = strconv.Itoa(len(events))
				}
				ageStr := ""
				if !svc.Created.IsZero() {
					ageStr = age(svc.Created)
				}
				_, hasKubectl := cliCopy(a.cliState(), "kubectl")
				f := a.cluster.resources[ref]
				return headerKey{
					name:       svc.Name,
					ns:         svc.Namespace,
					svcType:    svc.Type,
					ageStr:     ageStr,
					eventsText: eventsText,
					portsKey:   servicePortLabels(svc) + "|" + strconv.FormatBool(svc.HasSelector),
					hasKubectl: hasKubectl,
					busy:       f != nil && f.busy,
					opRunning:  a.op.running(),
				}
			}, func(hk headerKey) {
				_, svc := current()
				meta := []string{"Service", hk.ns}
				if hk.ageStr != "" {
					meta = append(meta, locales.KubeCreatedAgo(hk.ageStr))
				}
				var badge *kubeDetailBadge
				if hk.svcType != "" {
					badge = &kubeDetailBadge{label: hk.svcType, bg: pal.Muted, fg: style.Palette.TextMuted}
				}
				ports := serviceForwardPorts(svc)
				hasForward := len(ports) > 0
				hasManage := ref.Kubectl != "" && a.BuildPlan != nil
				var actions func()
				if hasForward || hasManage {
					actions = func() {
						if hasForward {
							a.forwardButton(svc.UID, "service", svc.Namespace, svc.Name, ports, true)
						}
						if hasManage {
							a.resourceActions(ref, 2)
						}
					}
				}
				kubeDetailHeader(kubeDetailHeaderSpec{
					icon:     "network",
					title:    hk.name,
					badge:    badge,
					subtitle: strings.Join(meta, " · "),
					onClose: func() {
						s.toggleWorkload(&s.service, svc.UID)
						a.NotifyKube()
					},
					tabs: func() {
						tabs := []segment{{locales.KubeTabOverview(), ""}, {locales.KubeTabEvents(), hk.eventsText}}
						if fk.hasYAML {
							tabs = append(tabs, segment{locales.KubeResourceYaml(), ""})
						}
						segments("service-tab", tabSig, tabs)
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
					narrow   bool
				}
				ui.DynamicOn(func() eventsKey {
					a.readKube()
					cur, svc := current()
					events, read := clusterEvents(cur, svc.UID)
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
					cur, svc := current()
					events, read := clusterEvents(cur, svc.UID)
					workloadEventList(events, read, cur.EventsErr, 0)
				})
				return
			}
			type overviewKey struct {
				svcType   string
				clusterIP string
				extName   string
				lb        string
				extIPs    string
				ports     string
				podsLabel string
				affinity  string
				traffic   string
				selector  string
				labels    string
				relCount  int
				relErrs   int
			}
			ui.DynamicOn(func() overviewKey {
				a.readKube()
				a.readOps()
				cur, svc := current()
				podsLabel := ""
				if svc.PodsKnown {
					podsLabel = serviceReadyLabel(svc)
				}
				d := relationshipsFor(cur, svc.Namespace, svc.UID)
				return overviewKey{
					svcType:   svc.Type,
					clusterIP: svc.ClusterIP,
					extName:   svc.ExternalName,
					lb:        strings.Join(svc.LoadBalancer, ", "),
					extIPs:    strings.Join(svc.ExternalIPs, ", "),
					ports:     serviceDetailPortLabels(svc),
					podsLabel: podsLabel,
					affinity:  svc.SessionAffinity,
					traffic:   svc.ExternalTrafficPolicy + "|" + svc.InternalTrafficPolicy,
					selector:  formatLabels(svc.Selector),
					labels:    formatLabels(svc.Labels),
					relCount:  len(d.Links),
					relErrs:   len(d.Errors),
				}
			}, func(_ overviewKey) {
				cur, svc := current()
				detailSection(locales.KubeFacts())
				var facts [][2]string
				add := func(label, value string) {
					if value != "" {
						facts = append(facts, [2]string{label, value})
					}
				}
				add(locales.KubeServicesType(), svc.Type)
				add(locales.KubeServicesClusterIP(), svc.ClusterIP)
				if svc.Namespace != "" && svc.Name != "" {
					add("DNS", svc.Name+"."+svc.Namespace+".svc.cluster.local")
				}
				add("ExternalName", svc.ExternalName)
				add("LoadBalancer", strings.Join(svc.LoadBalancer, ", "))
				add(locales.KubeServicesExternalIPs(), strings.Join(svc.ExternalIPs, ", "))
				add(locales.PortsTitle(), serviceDetailPortLabels(svc))
				if svc.PodsKnown {
					add(locales.KubeServicesPods(), serviceReadyLabel(svc))
				}
				add(locales.KubeServicesSessionAffinity(), svc.SessionAffinity)
				var traffic []string
				if svc.ExternalTrafficPolicy != "" {
					traffic = append(traffic, locales.KubeServiceExternal(svc.ExternalTrafficPolicy))
				}
				if svc.InternalTrafficPolicy != "" {
					traffic = append(traffic, locales.KubeServiceInternal(svc.InternalTrafficPolicy))
				}
				add(locales.KubeServicesTrafficPolicy(), strings.Join(traffic, " · "))
				add(locales.KubeResourceSelector(), formatLabels(svc.Selector))
				add(locales.KubeLabels(), formatLabels(svc.Labels))
				factRows(facts)
				d := relationshipsFor(cur, svc.Namespace, svc.UID)
				a.resourceRelationships(d.Links, d.Errors)
			})
		})
	})
}

// serviceReadyShare is the share of the Service's pods ready, -1 when
// unknown and 0 without pods: those sort first.
func serviceReadyShare(service kube.Service) float64 {
	if !service.PodsKnown {
		return -1
	}
	if service.Pods == 0 {
		return 0
	}
	return float64(service.Ready) / float64(service.Pods)
}

func serviceReadyLabel(service kube.Service) string {
	if !service.PodsKnown {
		return "—"
	}
	if service.Pods == 0 {
		return locales.KubeServicesNoPods()
	}
	return locales.KubeServicesReady(strconv.Itoa(service.Ready), strconv.Itoa(service.Pods))
}

func servicePortLabels(service kube.Service) string {
	labels := make([]string, 0, len(service.Ports))
	for _, port := range service.Ports {
		labels = append(labels, port.String())
	}
	return strings.Join(labels, ", ")
}

func serviceDetailPortLabels(service kube.Service) string {
	labels := make([]string, 0, len(service.Ports))
	for _, port := range service.Ports {
		labels = append(labels, port.DetailString())
	}
	return strings.Join(labels, ", ")
}

func serviceForwardPorts(service kube.Service) []forwardPort {
	if !service.HasSelector {
		return nil
	}
	var ports []forwardPort
	for _, port := range service.Ports {
		if port.Protocol == "" || port.Protocol == "TCP" {
			ports = append(ports, forwardPort{port.Port, cmp.Or(parseForwardPort(port.Target), port.Port), port.String()})
		}
	}
	return ports
}

func (a *App) serviceActions(service kube.Service) {
	ui.Row().Style(style.Gap(4), style.Align(style.Center), style.Justify(style.End)).Children(func() {
		if ports := serviceForwardPorts(service); len(ports) > 0 {
			a.forwardButton(service.UID, "service", service.Namespace, service.Name, ports, false)
		}
		ref := ui.Untrack(func() ops.KubeResource {
			return a.resourceRef("Service", service.Namespace, service.Name, service.UID)
		})
		a.resourceMenu(ref)
	})
}
