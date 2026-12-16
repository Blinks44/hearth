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
	"github.com/Blinks44/hearth/locales"
)

func (s *kubeClusterState) activeResourceList(cl *kube.Cluster) *kube.ResourceList {
	if s.kind == kindPolicies {
		if s.policyTab < len(cl.Policies) {
			return &cl.Policies[s.policyTab]
		}
		return nil
	}
	return cl.Resources
}

func policyKindName(kind kube.ResourceKind) string {
	switch kind {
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

func policyTabs(tab *ui.Signal[int], lists []kube.ResourceList) {
	tabs := []segment{{"HPA", ""}, {"PDB", ""}, {locales.KubePolicyQuotas(), ""}, {"LimitRange", ""}}
	for i, list := range lists {
		if list.Err == nil {
			tabs[i].count = strconv.Itoa(len(list.Items))
		}
	}
	segments("policy-tabs", tab, tabs)
}

func autoscalerCondition(h *kube.Autoscaler, kind string) kube.CustomCondition {
	for _, condition := range h.Conditions {
		if condition.Type == kind {
			return condition
		}
	}
	return kube.CustomCondition{}
}

func autoscalerProblem(h *kube.Autoscaler) (string, kube.CustomCondition) {
	if c := autoscalerCondition(h, "AbleToScale"); c.Status == "False" {
		return locales.KubeAutoscalerInactive(), c
	}
	if c := autoscalerCondition(h, "ScalingActive"); c.Status == "False" {
		if c.Reason == "ScalingDisabled" {
			return locales.KubeAutoscalerInactive(), c
		}
		if len(h.Metrics) > 0 && !slices.ContainsFunc(h.Metrics, func(m kube.AutoscalerMetric) bool { return m.Current != "" }) {
			return locales.KubeAutoscalerNoMetrics(), c
		}
		return locales.KubeAutoscalerInactive(), c
	}
	if c := autoscalerCondition(h, "ScalingLimited"); c.Status == "True" && c.Reason == "TooManyReplicas" {
		return locales.KubeAutoscalerAtMax(), c
	}
	return "", kube.CustomCondition{}
}

func policyPriority(item kube.Resource) int {
	if item.Deleting {
		return 2
	}
	if h := item.Autoscaler; h != nil {
		if label, _ := autoscalerProblem(h); label != "" {
			return 2
		}
		if h.Current != nil && h.Desired != nil && *h.Current != *h.Desired {
			return 1
		}
	}
	if b := item.Budget; b != nil && b.CurrentStatus && b.DisruptionsAllowed == 0 {
		return 1
	}
	return 0
}

func policyStatus(item kube.Resource) (string, style.Color, style.Color) {
	switch {
	case item.Autoscaler != nil:
		h := item.Autoscaler
		if label, _ := autoscalerProblem(h); label != "" {
			return label, pal.DangerSoft, pal.DangerText
		}
		if h.Current != nil {
			if h.Desired != nil && *h.Current != *h.Desired {
				return locales.KubeAutoscalerScaling(*h.Current, *h.Desired), pal.WarningSoft, pal.WarningText
			}
			return locales.KubeAutoscalerReplicas(*h.Current, h.Min, h.Max), pal.SuccessSoft, pal.SuccessText
		}
	case item.Budget != nil:
		if b := item.Budget; b.CurrentStatus {
			label := locales.KubePolicyAllowed(b.DisruptionsAllowed)
			if b.DisruptionsAllowed == 0 {
				return label, pal.WarningSoft, pal.WarningText
			}
			return label, pal.SuccessSoft, pal.SuccessText
		}
	case item.Quota != nil:
		if n := len(item.Quota.Hard); n > 0 {
			return locales.KubePolicyCount(n), pal.Muted, style.Palette.TextMuted
		}
	default:
		return locales.KubePolicyCount(len(item.Limits)), pal.Muted, style.Palette.TextMuted
	}
	return locales.KubePolicyPending(), pal.Muted, style.Palette.TextMuted
}

func (a *App) policyOverview(item kube.Resource, lists []kube.ResourceList) {
	switch {
	case item.Autoscaler != nil:
		a.autoscalerOverview(item, lists)
	case item.Budget != nil:
		b := item.Budget
		var facts [][2]string
		if b.MinAvailable != nil {
			facts = append(facts, [2]string{"minAvailable", strings.Trim(string(b.MinAvailable), `"`)})
		}
		if b.MaxUnavailable != nil {
			facts = append(facts, [2]string{"maxUnavailable", strings.Trim(string(b.MaxUnavailable), `"`)})
		}
		if b.CurrentStatus {
			facts = append(facts, [][2]string{
				{locales.KubePolicyHealthy(), fmt.Sprintf("%d / %d", b.CurrentHealthy, b.DesiredHealthy)},
				{locales.KubePolicyExpected(), strconv.Itoa(b.ExpectedPods)},
				{locales.KubePolicyDisruptions(), strconv.Itoa(b.DisruptionsAllowed)},
			}...)
		} else {
			storageReadNote(locales.KubePolicyPending())
		}
		factRows(facts)
		if b.CurrentStatus {
			policyConditions(b.Conditions)
		}
	case item.Quota != nil:
		if len(item.Quota.Hard) == 0 {
			storageReadNote(locales.KubePolicyPending())
			return
		}
		detailSection(locales.KubePolicyUsedOfLimit())
		var facts [][2]string
		for _, key := range slices.Sorted(maps.Keys(item.Quota.Hard)) {
			facts = append(facts, [2]string{key, quotaUsage(item.Quota, key)})
		}
		factRows(facts)
	default:
		for _, limit := range item.Limits {
			detailSection(limit.Type)
			var facts [][2]string
			for _, group := range []struct {
				name   string
				values map[string]string
			}{
				{"min", limit.Min}, {"max", limit.Max},
				{"default", limit.Default}, {"defaultRequest", limit.DefaultRequest},
				{"maxLimitRequestRatio", limit.MaxLimitRequestRatio},
			} {
				for _, key := range slices.Sorted(maps.Keys(group.values)) {
					facts = append(facts, [2]string{group.name + " · " + key, group.values[key]})
				}
			}
			factRows(facts)
		}
	}
}

func (a *App) autoscalerOverview(item kube.Resource, lists []kube.ResourceList) {
	h := item.Autoscaler
	if label, condition := autoscalerProblem(h); label != "" {
		ui.Column().Style(style.Gap(4), style.Margin(0, 16, 6, 16), style.Padding(10, 12), style.Radius(9), style.Background(pal.DangerSoft)).Children(func() {
			ui.Text(label).Style(style.FontSize(12.5), style.FontWeight(600), style.TextColor(pal.DangerText))
			for _, line := range []string{condition.Message, condition.Type + " · " + condition.Reason} {
				if line != "" {
					ui.Text(line).Style(style.FontSize(11.5), style.TextColor(pal.DangerText)).Selectable()
				}
			}
		})
	}
	detailSection(locales.KubeTabOverview())
	facts := [][2]string{
		{locales.KubeAutoscalerCurrent(), replicaValue(h.Current)},
		{locales.KubeWanted(), replicaValue(h.Desired)},
		{locales.KubeAutoscalerRange(), fmt.Sprintf("%d–%d", h.Min, h.Max)},
	}
	if h.DownscaleWindow != nil {
		facts = append(facts, [2]string{locales.KubeAutoscalerDownscale(), locales.KubeAgeSeconds(*h.DownscaleWindow)})
	}
	if !h.LastScale.IsZero() {
		facts = append(facts, [2]string{locales.KubeAutoscalerLastScale(), locales.KubeCreatedAgo(age(h.LastScale))})
	}
	for _, metric := range h.Metrics {
		facts = append(facts, [2]string{metric.Name, metricSummary(metric)})
	}
	factRows(facts)
	detailSection(locales.KubePolicyRelated(item.Namespace))
	if h.Target.TargetsDeployment(h.Target.Name) {
		a.resourceLinkRow(h.Target.Kind+" "+h.Target.Name, "", locales.KubeClusterOpen(),
			resourceLink{kind: kindDeployments, namespace: item.Namespace, name: h.Target.Name})
	} else {
		storageReadNote(h.Target.Kind + " " + h.Target.Name)
	}
	for i, list := range lists {
		if list.Kind == kube.Autoscalers {
			continue
		}
		if list.Err != nil {
			storageReadNote(policyKindName(list.Kind) + " · " + a.accessWords(list.Err))
			continue
		}
		for _, related := range list.Items {
			if related.Namespace != item.Namespace {
				continue
			}
			label := policyLinkSummary(related)
			a.resourceLinkRow(policyKindName(related.Kind)+" "+related.Name, label, locales.KubeClusterOpen(),
				resourceLink{kind: kindPolicies, policyTab: i, namespace: related.Namespace, name: related.Name, uid: related.UID})
		}
	}
	policyConditions(h.Conditions)
}

func quotaUsage(quota *kube.ResourceQuota, key string) string {
	return cmp.Or(quota.Used[key], "—") + " / " + quota.Hard[key]
}

func policyLinkSummary(item kube.Resource) string {
	var values []string
	switch {
	case item.Quota != nil:
		for _, key := range slices.Sorted(maps.Keys(item.Quota.Hard)) {
			values = append(values, key+" "+quotaUsage(item.Quota, key))
		}
	case item.Kind == kube.LimitRanges:
		for _, limit := range item.Limits {
			for _, key := range slices.Sorted(maps.Keys(limit.Default)) {
				values = append(values, key+" "+limit.Default[key])
			}
		}
	}
	if len(values) > 0 {
		return strings.Join(values, " · ")
	}
	label, _, _ := policyStatus(item)
	return label
}

func replicaValue(value *int) string {
	if value != nil {
		return strconv.Itoa(*value)
	}
	return "—"
}

func metricSummary(metric kube.AutoscalerMetric) string {
	return cmp.Or(metric.Current, "—") + " / " + cmp.Or(metric.Target, "—")
}

func autoscalerMetricsView(metrics []kube.AutoscalerMetric) {
	if len(metrics) == 0 {
		storageReadNote(locales.KubeAutoscalerNoMetrics())
		return
	}
	detailSection(locales.KubeAutoscalerCurrentOfTarget())
	var facts [][2]string
	for _, metric := range metrics {
		facts = append(facts, [2]string{metric.Name + " · " + metric.Source, metricSummary(metric)})
	}
	factRows(facts)
}

func policyConditions(conditions []kube.CustomCondition) {
	if len(conditions) == 0 {
		return
	}
	detailSection(locales.KubeCustomConditions())
	for _, condition := range conditions {
		detailSection(condition.Type + " · " + condition.Status)
		storageReadNote(strings.TrimSpace(condition.Reason + " " + condition.Message))
	}
}
