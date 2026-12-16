package ui

import (
	"context"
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

func nodePriority(n *kube.Node) int {
	switch {
	case !n.Ready:
		return 3
	case n.Pressured():
		return 2
	case n.Cordoned:
		return 1
	}
	return 0
}

func nodeShows(filter int, n *kube.Node) bool {
	if n == nil {
		return true
	}
	switch filter {
	case 1:
		return !n.Ready
	case 2:
		return n.Cordoned
	case 3:
		return n.Pressured()
	}
	return true
}

func nodeFilters(s *kubeClusterState, items []kube.Resource) {
	labels := []string{locales.TabAll(), locales.KubePodsTrouble(), locales.KubeNodeCordoned(), locales.KubeNodePressure()}
	tabs := make([]segment, 0, len(labels))
	for i, label := range labels {
		count := 0
		for _, item := range items {
			if nodeShows(i, item.Node) {
				count++
			}
		}
		tabs = append(tabs, segment{label, strconv.Itoa(count)})
	}
	sig := ui.NewSignal(s.nodeFilter)
	ui.Watch(sig.Get, func(v, _ int) {
		if s.nodeFilter != v {
			s.nodeFilter = v
			s.fireNotify()
		}
	})
	segments("nodes-filter", sig, tabs)
}

func nodeStatus(n *kube.Node) (string, style.Color, style.Color) {
	switch nodePriority(n) {
	case 3:
		return locales.KubeNodeNotReady(), pal.DangerSoft, pal.DangerText
	case 2:
		return locales.KubeNodePressure(), pal.WarningSoft, pal.WarningText
	case 1:
		return locales.KubeNodeCordoned(), pal.WarningSoft, pal.WarningText
	}
	return locales.KubeNodeReady(), pal.SuccessSoft, pal.SuccessText
}

func nodeOverview(n *kube.Node, list *kube.ResourceList, read bool) {
	if index := slices.IndexFunc(n.Conditions, func(cond kube.NodeCondition) bool { return cond.Type == "Ready" && cond.Status != "True" }); index >= 0 {
		if message := n.Conditions[index].Message; message != "" {
			ui.Column().Style(style.Padding(8, 16)).Children(func() { warningRow(message) })
		}
	}
	detailSection(locales.KubeFacts())
	facts := [][2]string{
		{locales.KubeResourceAddresses(), strings.Join(n.Addresses, ", ")},
		{locales.KubeNodeKubelet(), n.Version},
	}
	if n.Cordoned {
		facts = append(facts, [2]string{locales.KubeClusterStatus(), locales.KubeNodeCordoned()})
	}
	if read && list.NodePodsErr == nil {
		count := strconv.Itoa(len(list.NodePods))
		if n.PodCapacity > 0 {
			count += " / " + strconv.Itoa(n.PodCapacity)
		}
		facts = append(facts, [2]string{"Pods", count})
		if n.Allocatable.CPU > 0 {
			facts = append(facts, [2]string{locales.KubeOverviewCPU(), locales.KubeOverviewCores(n.Requested.CPU, n.Allocatable.CPU)})
		}
		if n.Allocatable.Memory > 0 {
			facts = append(facts, [2]string{locales.KubeOverviewMemory(), locales.KubeOverviewGiB(n.Requested.Memory/(1<<30), n.Allocatable.Memory/(1<<30))})
		}
	}
	if n.Usage != nil {
		facts = append(facts, [2]string{locales.KubeMetricsUsage(), metricsCPU(n.Usage.CPU) + " · " + metricsMemory(n.Usage.Memory)})
	}
	factRows(facts)
	if list.NodePodsErr != nil {
		ui.Column().Style(style.Padding(4, 16)).Children(func() { warningRow(list.NodePodsErr.Error()) })
	}
	detailSection(locales.KubeNodeConditions())
	for _, cond := range n.Conditions {
		value := strings.Join(slices.DeleteFunc([]string{cond.Status, cond.Reason, cond.Message}, func(part string) bool { return part == "" }), " · ")
		nodeFact(cond.Type, value)
	}
	for i, taint := range n.Taints {
		ui.Text(taint.String()).Key("taint-"+strconv.Itoa(i)).Style(style.Font(FontMono), style.FontSize(12), style.Padding(7, 16), style.BorderColor(pal.Line), style.BorderWidth(0, 0, 1, 0)).Selectable()
	}
}

func nodeFact(label, detail string) {
	resourceGrid(ui.Row(), []style.Track{style.Fixed(110), style.Fr(1)}).
		Style(style.Padding(7, 16), style.BorderColor(pal.Line), style.BorderWidth(0, 0, 1, 0)).Children(func() {
		ui.Text(label).Style(style.Font(FontMono), style.FontSize(12))
		ui.Text(detail).Style(style.FontSize(11.5), style.TextColor(style.Palette.TextMuted), style.MinWidth(0)).Selectable()
	})
}

func nodePodsView(list *kube.ResourceList, read bool) {
	switch {
	case !read:
		toolNote(locales.KubeNodeReadingPods())
	case list.NodePodsErr != nil:
		warningRow(list.NodePodsErr.Error())
	case len(list.NodePods) == 0:
		toolNote(locales.KubeNodeNoPods())
	default:
		tracks := []style.Track{style.Fr(1), style.Fixed(76)}
		resourceHead(tracks, locales.KubeClusterName(), locales.KubeClusterStatus())
		for _, pod := range list.NodePods {
			resourceGrid(ui.Row().Key(pod.Namespace+"/"+pod.Name), tracks).
				Style(style.Padding(5, 16), style.BorderColor(pal.Line), style.BorderWidth(0, 0, 1, 0)).Children(func() {
				ui.Column().Style(style.MinWidth(0)).Children(func() {
					clipped(pod.Name).Style(style.Font(FontMono), style.FontSize(12))
					clipped(pod.Namespace).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
				})
				clipped(podPhaseLabel(pod.Phase)).Style(style.FontSize(11.5))
			})
		}
	}
}

func (a *App) nodeActions(item kube.Resource) {
	ref := a.resourceRef("Node", "", item.Name, item.UID)
	if a.BuildPlan == nil || ref.UID == "" || ref.Kubectl == "" || item.Deleting {
		return
	}
	f := a.cluster.resources[ref]
	busy := (f != nil && f.busy) || a.op.running()
	label, icon := locales.KubeNodeCordon(), "pause"
	if item.Node.Cordoned {
		label, icon = locales.KubeNodeUncordon(), "play"
	}
	kubeIconAction(icon, label).Disabled(busy).OnClick(func() {
		a.planNodeAction(ref, func(ctx context.Context, r run.Runner, env sysenv.Env, ref ops.KubeResource) (ops.Plan, error) {
			return ops.PlanKubeCordon(ctx, r, env, ref, !item.Node.Cordoned)
		})
	})
	kubeIconAction("arrow-up-right", locales.KubeNodeDrain()).Disabled(busy).
		OnClick(func() { a.planNodeAction(ref, ops.PlanKubeDrain) })
}

func (a *App) planNodeAction(ref ops.KubeResource, plan func(context.Context, run.Runner, sysenv.Env, ops.KubeResource) (ops.Plan, error)) {
	f := a.resourceForm(ref)
	if f.busy || a.op.running() {
		return
	}
	f.busy = true
	a.NotifyKube()
	a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
		return plan(context.Background(), run.Exec{}, env, ref)
	}, func(p ops.Plan, err error) {
		f.busy = false
		s := &a.cluster
		a.NotifyKube()
		if !a.resourceFormCurrent(f) || s.kind != kindNodes || s.other.uid != ref.UID {
			return
		}
		if err != nil {
			s.refresh++
			a.NotifyKube()
		}
		a.proposeThen(func() {
			if a.resourceFormCurrent(f) {
				s.refresh++
				a.NotifyKube()
			}
		})(p, err)
	})
}
