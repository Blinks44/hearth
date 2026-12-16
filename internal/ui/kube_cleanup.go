package ui

import (
	"cmp"
	"context"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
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
	a.NotifyKube()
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
	a.NotifyKube()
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
	a.NotifyKube()
	target := kube.Target{Kubectl: f.kubectl, Context: f.context, Namespaces: []string{f.namespace}}
	f.stop = a.SearchKubeCleanup(target, f.namespace, q, a.cleanupExtraCRDs(), func(scan kube.CleanupScan, err error) {
		if a.cluster.cleanup != f || f.seq != seq {
			return
		}
		f.loading, f.stop, f.scanned, f.err = false, nil, true, err
		if err != nil {
			a.NotifyKube()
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
		a.NotifyKube()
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
	a.NotifyKube()
	target := kube.Target{Kubectl: f.kubectl, Context: f.context, Namespaces: []string{f.namespace}}
	f.stop = a.LoadKubeRelated(target, *f.related, func(scan kube.CleanupScan, err error) {
		if a.cluster.cleanup != f || f.seq != seq {
			return
		}
		f.loading, f.stop, f.scanned, f.err = false, nil, true, err
		if err != nil {
			a.NotifyKube()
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
		a.NotifyKube()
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
	a.NotifyKube()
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
			a.NotifyKube()
			return
		}
		f.close()
		wasRunning := a.op.running()
		a.Propose(p)
		if !wasRunning {
			a.op.after = func() {
				if a.router.Path() == kubeClusterPage {
					a.cluster.refresh++
					a.NotifyKube()
				}
			}
		}
		a.NotifyKube()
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

func (a *App) kubeCleanupDialog() {
	openSig := boundSignal(func() bool {
		a.readKube()
		f := a.cluster.cleanup
		return f != nil && f.open && f.context == a.router.Query("context")
	}, func(v bool) {
		if f := a.cluster.cleanup; f != nil && !v {
			f.close()
			a.NotifyKube()
		}
	})
	dialogBase(openSig, func(backdrop, panel ui.Element) {
		f := a.cluster.cleanup
		if f == nil {
			return
		}
		styleDialogPanel(backdrop, panel, 640)
		querySig := boundSignal(func() string {
			a.readKube()
			return f.query
		}, func(v string) {
			f.query = v
			a.NotifyKube()
		})
		closeDialog := func() {
			f.close()
			a.NotifyKube()
		}
		selectedCount := func() int {
			count := 0
			for _, item := range f.items {
				if f.selected[item.UID] {
					count++
				}
			}
			return count
		}
		ui.Column().Children(func() {
			ui.DynamicOn(func() bool {
				a.readKube()
				return f.related != nil
			}, func(isRelated bool) {
				title := locales.KubeCleanupTitle()
				subtitle := f.context + " · " + f.namespace
				if isRelated && f.related != nil {
					title = locales.KubeCleanupRelatedTitle()
					subtitle = f.context + " · " + f.namespace + " · " + f.related.Kind + " " + f.related.Name
				}
				dialogHeader(title, subtitle, "kube-cleanup-x", closeDialog)
			})
			ui.Column().Style(s.Padding(14, dialogPadX), s.Gap(10)).Children(func() {
				ui.Show(func() bool {
					a.readKube()
					return f.related == nil
				}, func() {
					ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
						ui.TextInput(querySig).
							Placeholder(locales.KubeCleanupQueryPlaceholder()).
							OnSubmit(func() { a.runKubeCleanupSearch(f) }).
							AutoFocus().
							Key("kube-cleanup-query").
							Style(s.Grow(1), s.MinWidth(0)).
							Label(locales.KubeCleanupQueryLabel()).
							Disabled(func() bool {
								a.readKube()
								return f.loading || f.planning
							})

						ui.PrimaryButton(locales.KubeCleanupSearch()).Key("kube-cleanup-search").Style(s.Height(controlHeight)).
							Disabled(func() bool {
								a.readKube()
								return f.loading || f.planning || strings.TrimSpace(querySig.Get()) == ""
							}).
							OnClick(func() { a.runKubeCleanupSearch(f) })
					})
				})
				ui.Show(func() bool {
					a.readKube()
					return f.related != nil && a.SearchKubeCleanup != nil
				}, func() {
					ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
						ui.Text(locales.KubeCleanupSharedWarning()).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Grow(1), s.MinWidth(0))
						ui.Button(locales.KubeCleanupSwitchFilter()).Key("kube-cleanup-switch-filter").Style(s.Height(26), s.Padding(0, 10), s.NoShrink(true)).
							Disabled(func() bool {
								a.readKube()
								return f.loading || f.planning
							}).OnClick(func() {
							name := f.related.Name
							f.related = nil
							f.query = name
							querySig.Set(name)
							a.runKubeCleanupSearch(f)
						})
					})
				})
				ui.Dynamic(func() {
					a.readKube()
					if f.err != nil {
						warningRow(f.err.Error())
					}
					if len(f.warnings) > 0 {
						warningRow(locales.KubeCleanupSkippedKinds(strings.Join(f.warnings, ", ")))
					}
				})
				ui.DynamicOn(func() [3]int {
					a.readKube()
					var loading, scanned int
					if f.loading {
						loading = 1
					}
					if f.scanned {
						scanned = 1
					}
					return [3]int{f.seq, loading, scanned}
				}, func(_ [3]int) {
					switch {
					case f.loading:
						ui.Row().Style(s.Gap(8), s.Padding(20, 0), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
							ui.Spinner().Style(s.Width(15), s.Height(15))
							ui.Text(locales.KubeCleanupScanning()).Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted))
						})
					case !f.scanned:
						ui.Text(locales.KubeCleanupHint()).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
					case len(f.items) == 0:
						toolNote(locales.KubeCleanupEmpty())
					default:
						ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
							ui.Text(func() string {
								a.readKube()
								return locales.KubeCleanupFound(selectedCount(), len(f.items))
							}).Style(s.FontSize(12), s.FontWeight(500), s.TextColor(s.Palette.TextMuted), s.Grow(1))
							ui.Button(locales.KubeCleanupSelectAll()).Key("kube-cleanup-all").Style(s.Height(24), s.Padding(0, 8)).
								Disabled(func() bool {
									a.readKube()
									return f.planning || selectedCount() == len(f.items)
								}).OnClick(func() {
								for _, item := range f.items {
									f.selected[item.UID] = true
								}
								a.NotifyKube()
							})
							ui.Button(locales.KubeCleanupClearSelection()).Key("kube-cleanup-none").Style(s.Height(24), s.Padding(0, 8)).
								Disabled(func() bool {
									a.readKube()
									return f.planning || selectedCount() == 0
								}).OnClick(func() {
								clear(f.selected)
								a.NotifyKube()
							})
						})
						if f.related == nil {
							ui.Text(locales.KubeCleanupSharedWarning()).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
						}
						ui.ScrollView().Key("kube-cleanup-list").Style(s.Height(320), s.Radius(9), s.BorderWidth(1), s.BorderColor(pal.Line)).Children(func() {
							ui.Column().Children(func() {
								lastGroup := ""
								for i, item := range f.items {
									group := cleanupGroupName(item.Kind)
									if group != lastGroup {
										lastGroup = group
										hdr := ui.Row().Key("cleanup-grp-"+group).Style(s.Padding(10, 12, 4, 12), s.Background(s.Palette.Background))
										if i > 0 {
											hdr.Style(s.BorderWidth(1, 0, 0, 0), s.BorderColor(pal.Line))
										}
										hdr.Children(func() {
											ui.Text(group).Style(s.FontSize(11), s.FontWeight(600), s.TextColor(pal.TextFaint))
										})
									}
									uid := item.UID
									checkedSig := boundSignal(func() bool {
										a.readKube()
										return f.selected[uid]
									}, func(v bool) {
										if v {
											f.selected[uid] = true
										} else {
											delete(f.selected, uid)
										}
										a.NotifyKube()
									})
									row := ui.Row().Key("cleanup-item-"+uid).Style(s.Gap(8), s.Padding(6, 12), s.Align(s.Center))
									if i < len(f.items)-1 {
										row.Style(s.BorderWidth(0, 0, 1, 0), s.BorderColor(pal.Line))
									}
									row.Children(func() {
										ui.Checkbox(checkedSig, "").Key("cleanup-cb").Label(item.Kind + " " + item.Name).
											Disabled(func() bool {
												a.readKube()
												return f.planning
											})
										aiTag(item.Kind, pal.Muted, s.Palette.TextMuted)
										clippedTip(item.Name, "", 12.5, 500).Style(s.Grow(1), s.MinWidth(0))
										if item.Detail != "" {
											ui.Text(item.Detail).Style(s.FontSize(11), s.TextColor(pal.TextFaint), s.NoShrink(true), s.SingleLine(true))
										}
									})
								}
							})
						})
					}
				})
			})
			dialogFooter(func() {
				ui.Show(func() bool {
					a.readKube()
					return f.planning
				}, func() {
					ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
						ui.Spinner().Style(s.Width(14), s.Height(14))
						ui.Text(locales.KubeResourceCheck()).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
					})
					ui.Box().Style(s.Grow(1))
				})
				ui.Button(locales.Cancel()).Style(s.Height(controlHeight)).OnClick(closeDialog)
				disabledFn := func() bool {
					a.readKube()
					a.readOps()
					return f.loading || f.planning || selectedCount() == 0 || a.op.running()
				}
				ui.PrimaryButton(func() string {
					a.readKube()
					return locales.KubeCleanupDeleteButton(strconv.Itoa(selectedCount()))
				}).Key("kube-cleanup-delete").Style(
					s.Height(controlHeight),
					s.When(func() bool { return !disabledFn() },
						s.Background(s.Palette.Danger),
						s.Hover(s.Background(s.Palette.Danger.Alpha(0.88))),
					),
				).Disabled(disabledFn).OnClick(func() { a.planKubeCleanup(f) })
			})
		})
	})
}
