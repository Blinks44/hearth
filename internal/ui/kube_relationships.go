package ui

import (
	"slices"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/kube"
	"github.com/Blinks44/hearth/locales"
)

func linkTo(r kube.Relationship) resourceLink {
	link := resourceLink{namespace: r.Namespace, name: r.Name, uid: r.UID, direction: "→"}
	if r.Inbound {
		link.direction = "←"
	}
	switch r.Kind {
	case "Service":
		link.kind = kindServices
	case "Pod":
		link.kind = kindPods
	case "PersistentVolumeClaim":
		link.kind = kindPVCs
	case "ConfigMap":
		link.kind = kindConfigMaps
	case "Secret":
		link.kind = kindSecrets
	case "ServiceAccount":
		link.kind = kindServiceAccounts
	case "HorizontalPodAutoscaler":
		link.kind = kindPolicies
	case "PodDisruptionBudget":
		link.kind, link.policyTab = kindPolicies, 1
	case "Deployment":
		link.kind = kindDeployments
	case "StatefulSet":
		link.kind = kindStatefulSets
	case "DaemonSet":
		link.kind = kindDaemonSets
	case "ReplicaSet":
		link.kind = kindReplicaSets
	case "Job":
		link.kind = kindJobs
	case "CronJob":
		link.kind = kindCronJobs
	case "Node":
		link.kind = kindNodes
	}
	return link
}

func knownResourceLink(r kube.Relationship) bool {
	return r.Kind == "Pod" || linkTo(r).kind != kindPods
}

// ownerChip names the workload a pod or job belongs to, as a button that opens
// it: its kind, faint, then its name.
func (a *App) ownerChip(namespace string, owner kube.Owner) {
	open := func() {
		s := &a.cluster
		if s.data != nil {
			if d := slices.IndexFunc(s.data.Deployments, func(d kube.Deployment) bool {
				return owner.Kind == "Deployment" && d.Namespace == namespace && d.Name == owner.Name
			}); d >= 0 {
				s.kind, s.deployment, s.tab, s.query, s.deploymentFilter = kindDeployments, s.data.Deployments[d].UID, 0, "", deploymentsAll
				s.revealWorkload = s.deployment
				a.NotifyKube()
				return
			}
			if owner.Kind == "CronJob" && s.data.Batch != nil {
				if i := slices.IndexFunc(s.data.Batch.CronJobs, func(cj kube.CronJob) bool {
					return cj.Namespace == namespace && cj.Name == owner.Name
				}); i >= 0 {
					a.openCronJob(s.data.Batch.CronJobs[i])
					return
				}
			}
		}
		a.openResourceLink(linkTo(kube.Relationship{Kind: owner.Kind, Namespace: namespace, Name: owner.Name}))
	}
	known := knownResourceLink(kube.Relationship{Kind: owner.Kind})
	ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
		ui.Text(locales.KubeOwnerLabel()).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
		b := ui.ButtonBase().Key("pod-owner").Style(style.Height(25), style.Padding(0, 10, 0, 9), style.Radius(13), style.Gap(6), style.Align(style.Center), style.MinWidth(0), style.BorderWidth(1), style.BorderColor(pal.ControlBorder)).Label(locales.KubeOpenOwnerKind(owner.Kind, owner.Name)).Disabled(!known)
		if known {
			b.Tooltip(locales.KubeOpenOwnerKind(owner.Kind, owner.Name)).OnClick(open)
			b.Style(style.Hover(style.Background(pal.Muted)))
		}
		b.Children(func() {
			ui.Icon(Icon(ownerIcon(owner.Kind))).Style(style.Width(13), style.Height(13), style.NoShrink(true), style.TextColor(style.Palette.TextMuted))
			ui.Text(owner.Kind).Style(style.FontSize(11.5), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
			clipped(owner.Name).Style(style.FontSize(12), style.FontWeight(500), style.MinWidth(0))
			if known {
				ui.Icon(Icon("chevron-right")).Style(style.Width(12), style.Height(12), style.NoShrink(true), style.TextColor(pal.TextFaint))
			}
		})
	})
}

// ownerIcon is the icon of a workload's kind, as its chip in the cluster's
// header shows it.
func ownerIcon(kind string) string {
	switch kind {
	case "Job":
		return clusterKindOptions()[kindJobs].icon
	case "CronJob":
		return clusterKindOptions()[kindCronJobs].icon
	}
	return clusterKindOptions()[kindDeployments].icon
}

func (a *App) resourceRelationships(links []kube.Relationship, errs []error) {
	if len(links) == 0 && len(errs) == 0 {
		return
	}
	detailSection(locales.KubeRelationships())
	for _, err := range errs {
		storageReadNote(a.accessWords(err))
	}
	if len(links) == 0 {
		return
	}
	ui.Column().Style(style.Margin(0, 16, 8, 16), style.Radius(8), style.Overflow(style.Clip), style.BorderWidth(1), style.BorderColor(pal.Divider)).Children(func() {
		for _, rel := range links {
			kind := rel.Kind
			switch rel.Kind {
			case "HorizontalPodAutoscaler":
				kind = "HPA"
			case "PodDisruptionBudget":
				kind = "PDB"
			case "PersistentVolumeClaim":
				kind = "PVC"
			}
			button := ""
			if knownResourceLink(rel) {
				button = locales.KubeClusterOpen()
				if rel.Kind == "PersistentVolumeClaim" {
					button = locales.KubeStorageOpenClaim()
				}
			}
			a.resourceLinkRow(
				kind+" "+rel.Name, rel.Detail, button, linkTo(rel))
		}
	})
}

func relationshipsFor(cl *kube.Cluster, namespace, uid string) *kube.Relationships {
	if d := cl.Relationships; d != nil && d.Object == (kube.Ref{Namespace: namespace, UID: uid}) {
		return d
	}
	return &kube.Relationships{}
}
