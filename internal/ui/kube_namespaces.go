package ui

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/kube"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/locales"
)

const namespaceQuotaWarning = 0.9

func namespacePriority(item kube.Resource) int {
	switch {
	case item.Deleting:
		return 3
	case item.NamespaceInfo.Quota >= namespaceQuotaWarning:
		return 2
	case item.NamespaceInfo.Pods != nil && *item.NamespaceInfo.Pods == 0:
		return 1
	}
	return 0
}

func namespaceShows(filter int, item kube.Resource) bool {
	if item.NamespaceInfo == nil {
		return true
	}
	priority := namespacePriority(item)
	switch filter {
	case 1:
		return priority >= 2
	case 2:
		return item.Deleting
	case 3:
		return priority == 1
	}
	return true
}

func (a *App) namespaceFilters(items []kube.Resource) {
	var tabs []segment
	for i, label := range []string{locales.TabAll(), locales.KubePodsTrouble(), locales.KubeNamespaceRemoving(), locales.KubeNamespaceWithoutPods()} {
		count := 0
		for _, item := range items {
			if namespaceShows(i, item) {
				count++
			}
		}
		tabs = append(tabs, segment{label, strconv.Itoa(count)})
	}
	filterSig := boundSignal(
		func() int { a.readKube(); return a.cluster.namespaceFilter },
		func(v int) { a.cluster.namespaceFilter = v; a.NotifyKube() },
	)
	segments("namespace-status-filter", filterSig, tabs)
}

func namespaceStatus(item kube.Resource) (string, style.Color, style.Color) {
	ns := item.NamespaceInfo
	switch namespacePriority(item) {
	case 3:
		label := locales.KubeResourceTerminating()
		if !ns.DeletingAt.IsZero() {
			label += " · " + age(ns.DeletingAt)
		}
		return label, pal.DangerSoft, pal.DangerText
	case 2:
		return locales.KubeNamespaceQuota(int(ns.Quota * 100)), pal.WarningSoft, pal.WarningText
	case 1:
		return locales.KubeNamespaceWithoutPods(), pal.WarningSoft, pal.WarningText
	}
	if ns.Pods != nil {
		return locales.KubeNamespacePodCount(*ns.Pods), pal.SuccessSoft, pal.SuccessText
	}
	return ns.Phase, pal.Muted, style.Palette.TextMuted
}

func (a *App) namespaceHeaderActions(item kube.Resource) {
	c := ui.Current()
	ref := a.resourceRef("Namespace", "", item.Name, item.UID)
	f := a.cluster.resources[ref]
	command := run.TerminalCommand([]string{cmp.Or(ref.Kubectl, "kubectl"), "--context=" + ref.Context, "get", "namespace", item.Name})
	kubeIconAction("copy", locales.KubeShellCopy()).
		OnClick(func() { c.WriteClipboard(command) })
	if a.BuildPlan != nil && ref.Kubectl != "" && ref.UID != "" && !item.Deleting {
		kubeDangerIconAction("trash-2", locales.KubeResourceDelete()).
			Disabled(f != nil && f.busy || a.op.running()).
			OnClick(func() { a.planResourceChange(a.resourceForm(ref), true) })
	}
}

func namespaceOverview(item kube.Resource, list *kube.ResourceList, read bool, tab *int) {
	ns := item.NamespaceInfo
	if item.Deleting {
		ui.Row().Style(style.Gap(8), style.Wrap(true), style.Align(style.Center), style.Padding(10), style.Margin(8, 16), style.Radius(9), style.Background(pal.DangerSoft)).Children(func() {
			ui.Icon(Icon("triangle-alert")).Style(style.Width(16), style.Height(16), style.NoShrink(true), style.TextColor(style.Palette.Danger))
			ui.Text(locales.KubeNamespaceTerminatingHelp()).Style(style.Grow(1), style.MinWidth(140), style.FontSize(12), style.TextColor(pal.DangerText))
			ui.Button(locales.KubeNamespaceContents()).Key("namespace-show-members").Style(style.Height(podActionHeight)).
				OnClick(func() { *tab = 1 })
		})
	}
	detailSection(locales.KubeFacts())
	facts := [][2]string{{locales.KubeClusterStatus(), ns.Phase}}
	if ns.Pods != nil {
		facts = append(facts, [2]string{"Pods", strconv.Itoa(*ns.Pods)})
	}
	var labels []string
	for _, key := range slices.Sorted(maps.Keys(ns.Labels)) {
		labels = append(labels, key+"="+ns.Labels[key])
	}
	if len(labels) != 0 {
		facts = append(facts, [2]string{locales.KubeLabels(), strings.Join(labels, ", ")})
	}
	if len(ns.Finalizers) != 0 {
		facts = append(facts, [2]string{"Finalizers", strings.Join(ns.Finalizers, ", ")})
	}
	factRows(facts)
	if !item.Deleting {
		return
	}
	detailSection(locales.KubeNamespaceDeletionBlockers())
	for _, cond := range ns.Conditions {
		if cond.Status == "True" {
			detail := cond.Message
			if cond.Reason != "" {
				detail = strings.TrimSuffix(cond.Reason+" · "+detail, " · ")
			}
			ui.Column().Key(cond.Type).Style(style.Gap(3), style.Padding(7, 16), style.BorderColor(pal.Line), style.BorderWidth(0, 0, 1, 0)).Children(func() {
				ui.Text(cond.Type).Style(style.Font(FontMono), style.FontSize(12)).Selectable()
				ui.Text(detail).Style(style.FontSize(11.5), style.TextColor(style.Palette.TextMuted)).Selectable()
			})
		}
	}
	namespaceMembersView(list, read, true)
}

func namespaceMembersView(list *kube.ResourceList, read, blockersOnly bool) {
	switch {
	case !read:
		toolNote(locales.KubeNamespaceReadingContents())
	case list.NamespaceMembersErr != nil:
		warningRow(locales.KubeNamespaceInventoryFailed() + " " + list.NamespaceMembersErr.Error())
	case len(list.NamespaceMembers) == 0 && !blockersOnly:
		toolNote(locales.KubeNamespaceEmpty())
	default:
		for _, member := range list.NamespaceMembers {
			if !blockersOnly || member.Finalizers != "" {
				nodeFact(member.Kind, strings.TrimSuffix(member.Name+" · "+member.Finalizers, " · "))
			}
		}
	}
}

type namespaceCreateForm struct {
	context, kubectl, name string
	err                    error
	open, busy             bool
}

func (a *App) namespaceCreate() {
	openSig := boundSignal(
		func() bool {
			a.readKube()
			f := a.cluster.namespaceCreate
			return f != nil && f.open && a.cluster.kind == kindNamespaces && f.context == a.router.Query("context")
		},
		func(v bool) {
			if f := a.cluster.namespaceCreate; f != nil {
				f.open = v
				a.NotifyKube()
			}
		},
	)
	dialogBase(openSig, func(backdrop, panel ui.Element) {
		f := a.cluster.namespaceCreate
		if f == nil {
			return
		}
		nameSig := boundSignal(
			func() string { a.readKube(); return f.name },
			func(v string) { f.name = v; a.NotifyKube() },
		)
		styleDialogPanel(backdrop, panel, 420)
		ui.Column().Children(func() {
			dialogHeader(locales.KubeNamespaceNew(), f.context, "new-namespace-x", func() {
				f.open = false
				a.NotifyKube()
			})
			ui.Column().Style(style.Padding(16, dialogPadX), style.Gap(10)).Children(func() {
				ui.TextInput(nameSig).
					Placeholder(locales.KubeNamespaceLabel()).
					OnSubmit(func() { a.planNamespaceCreate(f) }).
					Key("new-namespace-name").
					Label(locales.KubeNamespaceLabel()).
					Disabled(func() bool { a.readKube(); return f.busy }).
					AutoFocus()
				ui.Show(func() bool {
					a.readKube()
					return f.name != "" && !ops.KubeNamespaceValid(f.name)
				}, func() {
					ui.Text(locales.KubeNamespaceInvalid()).Style(style.FontSize(12), style.TextColor(pal.WarningText))
				})
				ui.Show(func() bool { a.readKube(); return f.err != nil }, func() {
					ui.Text(func() string {
						a.readKube()
						if f.err == nil {
							return ""
						}
						return f.err.Error()
					}).Style(style.FontSize(12), style.TextColor(pal.DangerText))
				})
			})
			dialogFooter(func() {
				ui.Show(func() bool { a.readKube(); return f.busy }, func() {
					ui.Spinner().Style(style.Width(14), style.Height(14))
				})
				ui.Button(locales.Cancel()).Style(style.Height(controlHeight)).OnClick(func() {
					f.open = false
					a.NotifyKube()
				})
				ui.PrimaryButton(locales.KubeResourceCheck()).Key("new-namespace-review").Style(style.Height(controlHeight)).
					Disabled(func() bool { a.readKube(); return f.busy || !ops.KubeNamespaceValid(f.name) }).
					OnClick(func() { a.planNamespaceCreate(f) })
			})
		})
	})
}

func (a *App) planNamespaceCreate(f *namespaceCreateForm) {
	if f.busy || !f.open || !ops.KubeNamespaceValid(f.name) || a.op.running() {
		return
	}
	f.busy, f.err = true, nil
	a.NotifyKube()
	cli, contextName, name := f.kubectl, f.context, f.name
	a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
		return ops.PlanKubeNamespaceCreate(context.Background(), run.Exec{}, env, cli, contextName, name)
	}, func(p ops.Plan, err error) {
		f.busy, f.err = false, err
		s := &a.cluster
		a.NotifyKube()
		if err != nil || s.namespaceCreate != f || !f.open || s.kind != kindNamespaces ||
			a.router.Path() != kubeClusterPage || a.router.Query("context") != contextName {
			return
		}
		f.open = false
		a.NotifyKube()
		a.proposeThen(func() {
			if a.router.Query("context") == contextName {
				s.refresh++
				a.NotifyKube()
			}
		})(p, nil)
	})
}
