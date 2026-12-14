package ui

import (
	"cmp"
	"context"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/kube"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/locales"
)

type kubeCleanupForm struct {
	open, loading, planning, scanned bool
	context, namespace, kubectl      string
	query                            string
	related                          *kube.CleanupItem
	items                            []kube.CleanupItem
	selected                         map[string]bool
	warnings                         []string
	err                              error
	stop                             func()
	seq                              int
}

func (f *kubeCleanupForm) cancel() {
	if f == nil {
		return
	}
	if f.stop != nil {
		f.stop()
		f.stop = nil
	}
	f.loading = false
}

func (f *kubeCleanupForm) close() {
	if f == nil {
		return
	}
	f.cancel()
	f.open = false
}

func (a *App) cleanupExtraCRDs() []kube.CustomDefinition {
	catalog := a.cluster.custom.catalog
	if catalog == nil || catalog.result == nil {
		return nil
	}
	var out []kube.CustomDefinition
	for _, def := range catalog.result.Items {
		if !def.Namespaced() {
			continue
		}
		if catalog.isEmpty(def.Name()) {
			continue
		}
		out = append(out, def)
	}
	return out
}

func (a *App) openKubeCleanup(contextName, namespace string) {
	cli, ok := cliCopy(a.cliState(), "kubectl")
	if !ok || contextName == "" || namespace == "" || a.SearchKubeCleanup == nil || a.BuildPlan == nil {
		return
	}
	a.cluster.cleanup.cancel()
	f := &kubeCleanupForm{
		open:      true,
		context:   contextName,
		namespace: namespace,
		kubectl:   cli.Path,
		query:     strings.TrimSpace(a.cluster.query),
		selected:  make(map[string]bool),
	}
	a.cluster.cleanup = f
	if f.query != "" {
		a.runKubeCleanupSearch(f)
	}
}

func (a *App) openKubeRelatedCleanup(root kube.CleanupItem) {
	cli, ok := cliCopy(a.cliState(), "kubectl")
	contextName := a.router.Query("context")
	if !ok || contextName == "" || root.Namespace == "" || root.UID == "" || a.LoadKubeRelated == nil || a.BuildPlan == nil {
		return
	}
	a.cluster.cleanup.cancel()
	rootCopy := root
	f := &kubeCleanupForm{
		open:      true,
		context:   contextName,
		namespace: root.Namespace,
		kubectl:   cli.Path,
		related:   &rootCopy,
		selected:  make(map[string]bool),
	}
	a.cluster.cleanup = f
	a.runKubeRelatedScan(f)
}

func (a *App) runKubeCleanupSearch(f *kubeCleanupForm) {
	if f == nil || a.SearchKubeCleanup == nil {
		return
	}
	q := strings.TrimSpace(f.query)
	if q == "" {
		return
	}
	f.cancel()
	f.seq++
	seq := f.seq
	f.loading, f.scanned, f.err = true, false, nil
	f.items, f.warnings, f.selected = nil, nil, make(map[string]bool)
	target := kube.Target{Kubectl: f.kubectl, Context: f.context, Namespaces: []string{f.namespace}}
	f.stop = a.SearchKubeCleanup(target, f.namespace, q, a.cleanupExtraCRDs(), func(scan kube.CleanupScan, err error) {
		if a.cluster.cleanup != f || f.seq != seq {
			return
		}
		f.loading, f.stop, f.scanned, f.err = false, nil, true, err
		if err != nil {
			return
		}
		f.items = scan.Items
		f.warnings = scan.Warnings
		f.selected = make(map[string]bool, len(scan.Items))
		for _, item := range scan.Items {
			if item.Selected {
				f.selected[item.UID] = true
			}
		}
	})
}

func (a *App) runKubeRelatedScan(f *kubeCleanupForm) {
	if f == nil || f.related == nil || a.LoadKubeRelated == nil {
		return
	}
	f.cancel()
	f.seq++
	seq := f.seq
	f.loading, f.scanned, f.err = true, false, nil
	f.items, f.warnings, f.selected = nil, nil, make(map[string]bool)
	target := kube.Target{Kubectl: f.kubectl, Context: f.context, Namespaces: []string{f.namespace}}
	f.stop = a.LoadKubeRelated(target, *f.related, func(scan kube.CleanupScan, err error) {
		if a.cluster.cleanup != f || f.seq != seq {
			return
		}
		f.loading, f.stop, f.scanned, f.err = false, nil, true, err
		if err != nil {
			return
		}
		f.items = scan.Items
		f.warnings = scan.Warnings
		f.selected = make(map[string]bool, len(scan.Items))
		for _, item := range scan.Items {
			if item.Selected {
				f.selected[item.UID] = true
			}
		}
	})
}

func (a *App) planKubeCleanup(f *kubeCleanupForm) {
	if f == nil || f.planning || f.loading || a.BuildPlan == nil || a.op.running() {
		return
	}
	var refs []ops.KubeResource
	for _, item := range f.items {
		if !f.selected[item.UID] {
			continue
		}
		refs = append(refs, ops.KubeResource{
			Kubectl:    f.kubectl,
			Context:    f.context,
			Kind:       item.Kind,
			Namespace:  item.Namespace,
			Name:       item.Name,
			UID:        item.UID,
			APIGroup:   item.APIGroup,
			APIVersion: item.APIVersion,
			Plural:     item.Plural,
		})
	}
	if len(refs) == 0 {
		return
	}
	f.planning, f.err = true, nil
	runner := cmp.Or[run.Runner](a.Runner, run.Exec{})
	a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
		return ops.PlanKubeBulk(context.Background(), runner, env, refs, false)
	}, func(p ops.Plan, err error) {
		if a.cluster.cleanup != f {
			return
		}
		f.planning = false
		if err != nil {
			f.err = err
			return
		}
		f.close()
		wasRunning := a.op.running()
		a.Propose(p)
		if !wasRunning {
			a.op.after = func() {
				if a.router.Path() == kubeClusterPage {
					a.cluster.refresh++
				}
			}
		}
	})
}

func cleanupGroupName(kind string) string {
	switch kind {
	case "Deployment", "StatefulSet", "DaemonSet", "CronJob", "Job", "ReplicaSet", "Pod":
		return locales.KubeCleanupGroupWorkloads()
	case "HorizontalPodAutoscaler", "VerticalPodAutoscaler", "PodDisruptionBudget", "ResourceQuota", "LimitRange":
		return locales.KubeCleanupGroupPolicies()
	case "Ingress", "Service", "NetworkPolicy":
		return locales.KubeCleanupGroupNetwork()
	case "PersistentVolumeClaim", "ServiceAccount", "ConfigMap", "Secret":
		return locales.KubeCleanupGroupConfig()
	default:
		return locales.KubeCleanupGroupCustom()
	}
}

func (a *App) kubeCleanupDialog(c *ui.Context) {
	f := a.cluster.cleanup
	if f == nil || !f.open || f.context != a.router.Query("context") {
		return
	}
	dialogBase(c.Key("kube-cleanup"), &f.open, func(backdrop, panel ui.Element) {
		t, pal := c.Theme(), Colors(c.Theme())
		styleDialogPanel(backdrop, panel, t, 640)
		title := locales.KubeCleanupTitle()
		subtitle := f.context + " · " + f.namespace
		if f.related != nil {
			title = locales.KubeCleanupRelatedTitle()
			subtitle = f.context + " · " + f.namespace + " · " + f.related.Kind + " " + f.related.Name
		}
		selectedCount := 0
		for _, item := range f.items {
			if f.selected[item.UID] {
				selectedCount++
			}
		}
		ui.Column(c).Children(func() {
			dialogHeader(c, title, subtitle, "kube-cleanup-x", func() { f.close() })
			ui.Column(c).Padding(14, dialogPadX).Gap(10).Children(func() {
				if f.related == nil {
					ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
						ui.TextInput(c.Key("kube-cleanup-query"), &f.query).Grow(1).MinWidth(0).
							Label(locales.KubeCleanupQueryLabel()).Placeholder(locales.KubeCleanupQueryPlaceholder()).
							Disabled(f.loading || f.planning).AutoFocus().
							OnSubmit(func() { a.runKubeCleanupSearch(f) })
						ui.PrimaryButton(c.Key("kube-cleanup-search"), locales.KubeCleanupSearch()).Height(controlHeight).
							Disabled(f.loading || f.planning || strings.TrimSpace(f.query) == "").
							OnClick(func() { a.runKubeCleanupSearch(f) })
					})
				} else if a.SearchKubeCleanup != nil {
					ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
						ui.Text(c, locales.KubeCleanupSharedWarning()).FontSize(12).TextColor(t.TextMuted).Grow(1).MinWidth(0).Wrap()
						ui.Button(c.Key("kube-cleanup-switch-filter"), locales.KubeCleanupSwitchFilter()).Height(26).Padding(0, 10).Shrink(0).
							Disabled(f.loading || f.planning).OnClick(func() {
							name := f.related.Name
							f.related = nil
							f.query = name
							a.runKubeCleanupSearch(f)
						})
					})
				}
				if f.err != nil {
					warningRow(c, f.err.Error())
				}
				if len(f.warnings) > 0 {
					warningRow(c, locales.KubeCleanupSkippedKinds(strings.Join(f.warnings, ", ")))
				}
				switch {
				case f.loading:
					ui.Row(c).Gap(8).Padding(20, 0).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
						ui.Spinner(c).Size(15, 15)
						ui.Text(c, locales.KubeCleanupScanning()).FontSize(12.5).TextColor(t.TextMuted)
					})
				case !f.scanned:
					ui.Text(c, locales.KubeCleanupHint()).FontSize(12).TextColor(t.TextMuted).Wrap()
				case len(f.items) == 0:
					toolNote(c, locales.KubeCleanupEmpty())
				default:
					ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
						ui.Text(c, locales.KubeCleanupFound(selectedCount, len(f.items))).FontSize(12).FontWeight(500).TextColor(t.TextMuted).Grow(1)
						ui.Button(c.Key("kube-cleanup-all"), locales.KubeCleanupSelectAll()).Height(24).Padding(0, 8).
							Disabled(f.planning || selectedCount == len(f.items)).OnClick(func() {
							for _, item := range f.items {
								f.selected[item.UID] = true
							}
						})
						ui.Button(c.Key("kube-cleanup-none"), locales.KubeCleanupClearSelection()).Height(24).Padding(0, 8).
							Disabled(f.planning || selectedCount == 0).OnClick(func() {
							clear(f.selected)
						})
					})
					if f.related == nil {
						ui.Text(c, locales.KubeCleanupSharedWarning()).FontSize(11.5).TextColor(t.TextMuted).Wrap()
					}
					ui.Scroll(c.Key("kube-cleanup-list")).Height(320).Radius(9).BorderWidth(1).BorderColor(pal.Line).Children(func() {
						ui.Column(c).Children(func() {
							lastGroup := ""
							for i, item := range f.items {
								group := cleanupGroupName(item.Kind)
								if group != lastGroup {
									lastGroup = group
									hdr := ui.Row(c.Key("cleanup-grp-"+group)).Padding(10, 12, 4, 12).Background(t.Background)
									if i > 0 {
										hdr.BorderWidth(1, 0, 0, 0).BorderColor(pal.Line)
									}
									hdr.Children(func() {
										ui.Text(c, group).FontSize(11).FontWeight(600).TextColor(pal.TextFaint)
									})
								}
								checked := f.selected[item.UID]
								uid := item.UID
								row := ui.Row(c.Key("cleanup-item-"+uid)).Gap(8).Padding(6, 12).AlignItems(ui.Center)
								if i < len(f.items)-1 {
									row.BorderWidth(0, 0, 1, 0).BorderColor(pal.Line)
								}
								row.Children(func() {
									ui.Checkbox(c.Key("cleanup-cb"), &checked, "").Label(item.Kind + " " + item.Name).
										Disabled(f.planning).OnClick(func() {
										if checked {
											f.selected[uid] = true
										} else {
											delete(f.selected, uid)
										}
									})
									aiTag(c, item.Kind, pal.Muted, t.TextMuted)
									clippedTip(c, item.Name, "", 12.5, 500).Grow(1).MinWidth(0)
									if item.Detail != "" {
										ui.Text(c, item.Detail).FontSize(11).TextColor(pal.TextFaint).Shrink(0).SingleLine()
									}
								})
							}
						})
					})
				}
			})
			dialogFooter(c, func() {
				if f.planning {
					ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
						ui.Spinner(c).Size(14, 14)
						ui.Text(c, locales.KubeResourceCheck()).FontSize(12).TextColor(t.TextMuted).SingleLine()
					})
					ui.Box(c).Grow(1)
				}
				ui.Button(c, locales.Cancel()).Height(controlHeight).OnClick(func() { f.close() })
				deleteLabel := locales.KubeCleanupDeleteButton(strconv.Itoa(selectedCount))
				disabled := f.loading || f.planning || selectedCount == 0 || a.op.running()
				btn := ui.PrimaryButton(c.Key("kube-cleanup-delete"), deleteLabel).Height(controlHeight).
					Disabled(disabled).
					OnClick(func() { a.planKubeCleanup(f) })
				if !disabled {
					bg := t.Danger
					if btn.Hovered() {
						bg = bg.Alpha(0.88)
					}
					btn.Background(bg)
				}
			})
		})
	})
	if !f.open {
		f.cancel()
	}
}
