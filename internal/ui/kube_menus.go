package ui

import (
	"slices"
	"strconv"

	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/kube"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/locales"
)

// The rows of the cluster's tables open, on a right-click, the actions
// their details have, so that a pod's log or a deletion is one click
// away from the list. Each item does what its button in the details does.

func podLogContainer(p kube.Pod, crashed string) string {
	if crashed != "" || len(p.Containers) == 0 {
		return crashed
	}
	return p.Containers[0].Name
}

// podMenu is shared by right-click and the visible menu button.
func (a *App) podMenu(cl *kube.Cluster, p kube.Pod, log func(), crashed string) func(*ui.Menu) {
	s := &a.cluster
	_, hasKubectl := cliCopy(a.cliState(), "kubectl")
	return func(m *ui.Menu) {
		if owner := podOwnerDeployment(cl, p); owner != nil {
			m.Item(locales.KubeOpenOwner(owner.Name)).Icon(menuIcon("arrow-up-right")).OnClick(func() {
				s.kind, s.deployment, s.tab = kindDeployments, owner.UID, 0
				a.NotifyKube()
			})
		}
		m.Item(locales.KubeCopyName()).Icon(menuIcon("copy")).OnClick(func() {
			copyName(p.Name)
		})
		if hasKubectl && log != nil {
			m.Item(locales.KubeLogsOpen()).Icon(menuIcon("scroll-text")).OnClick(log)
		}
		if a.StartKubeExec != nil && len(p.Containers) > 0 {
			m.Item(locales.KubeTermOpen()).Icon(menuIcon("square-terminal")).OnClick(func() {
				a.openPodTerminal(p, podLogContainer(p, crashed))
			})
		}
		if hasKubectl && a.OpenKubeShell != nil && len(p.Containers) > 0 {
			m.Item(locales.KubeShellAction() + "…").Icon(menuIcon("terminal")).OnClick(func() {
				container := podLogContainer(p, crashed)
				s.pod, s.tab, s.revealWorkload = p.UID, 0, p.UID
				s.shell = &shellForm{uid: p.UID, container: container, open: true}
				a.NotifyKube()
			})
		}
		if hasKubectl && a.RunForward != nil && a.CheckForwardPort != nil && p.Phase == "Running" {
			m.Item(locales.KubeForwardOpen()).Icon(menuIcon("ethernet-port")).OnClick(func() {
				s.pod, s.tab, s.revealWorkload = p.UID, 0, p.UID
				var ports []forwardPort
				for _, port := range p.TCPPorts {
					ports = append(ports, forwardPort{port, port, strconv.Itoa(port) + "/TCP"})
				}
				a.openForward(p.UID, "pod", p.Namespace, p.Name, ports)
			})
		}
		a.resourceMenuItems(m, a.resourceRef("Pod", p.Namespace, p.Name, p.UID))
	}
}

func (a *App) podGroupRef(cl *kube.Cluster, g podGroup) ops.KubeResource {
	if d := slices.IndexFunc(cl.Deployments, func(d kube.Deployment) bool {
		return g.owner.Kind == "Deployment" && d.Namespace == g.namespace && d.Name == g.owner.Name
	}); d >= 0 {
		return a.resourceRef("Deployment", g.namespace, g.owner.Name, cl.Deployments[d].UID)
	}
	return ops.KubeResource{}
}

// ownerMenu is shared by right-click and the group's menu button.
func (a *App) ownerMenu(g podGroup, ref ops.KubeResource, log func()) func(*ui.Menu) {
	s := &a.cluster
	return func(m *ui.Menu) {
		if ref.UID != "" {
			m.Item(locales.KubeOpenOwner(g.owner.Name)).Icon(menuIcon("arrow-up-right")).OnClick(func() {
				s.kind, s.deployment, s.tab = kindDeployments, ref.UID, 0
				a.NotifyKube()
			})
		}
		label, ic := locales.KubeOpenGroup(), "chevron-down"
		if a.groupOpen(g) {
			label, ic = locales.KubeCloseGroup(), "chevron-up"
		}
		m.Item(label).Icon(menuIcon(ic)).OnClick(func() {
			a.toggleGroup(g)
		})
		m.Item(locales.KubeCopyName()).Icon(menuIcon("copy")).OnClick(func() {
			copyName(g.owner.Name)
		})
		if ref.UID != "" && ref.Kubectl != "" && log != nil {
			m.Item(locales.KubeOwnerLogsAll()).Icon(menuIcon("scroll-text")).OnClick(log)
		}
		if ref.UID != "" {
			a.resourceMenuItems(m, ref)
		}
	}
}

// resourceContextMenu gives a row the actions every resource has.
func (a *App) resourceContextMenu(row ui.Element, ref ops.KubeResource, extra func(*ui.Menu)) {
	contextMenu(row, func(m *ui.Menu) {
		if extra != nil {
			extra(m)
		}
		m.Item(locales.KubeCopyName()).Icon(menuIcon("copy")).OnClick(func() {
			copyName(ref.Name)
		})
		a.resourceMenuItems(m, ref)
	})
}

// resourceMenuItems are Edit YAML and Delete, the actions every resource
// with a UID has, after a separator. Secrets expose Delete only (keys are
// edited through the masked key-value editor, never raw YAML).
func (a *App) resourceMenuItems(m *ui.Menu, ref ops.KubeResource) {
	if a.BuildPlan == nil || ref.UID == "" || ref.Kubectl == "" {
		return
	}
	if ref.Kind != "Secret" {
		m.Separator()
		m.Item(locales.KubeResourceEdit()).Icon(menuIcon("code-xml")).OnClick(func() {
			a.openResourceEditor(ref, -1)
		})
	}
	m.Separator()
	if a.LoadKubeRelated != nil && isRelatedCleanupKind(ref.Kind) {
		dangerItem(m.Item(locales.KubeCleanupRelatedMenu()).Icon(menuIcon("brush-cleaning"))).OnClick(func() {
			a.openKubeRelatedCleanup(kube.CleanupItem{Kind: ref.Kind, Namespace: ref.Namespace, Name: ref.Name, UID: ref.UID})
		})
	}
	dangerItem(m.Item(locales.KubeResourceDelete()).Icon(menuIcon("trash-2"))).OnClick(func() {
		a.planResourceChange(a.resourceForm(ref), true)
	})
}

func isRelatedCleanupKind(kind string) bool {
	switch kind {
	case "Deployment", "StatefulSet", "DaemonSet", "CronJob":
		return true
	}
	return false
}

// podOwnerDeployment is the Deployment the pod belongs to, nil for none
// read.
func podOwnerDeployment(cl *kube.Cluster, p kube.Pod) *kube.Deployment {
	if p.Owner.Kind != "Deployment" {
		return nil
	}
	for i, d := range cl.Deployments {
		if d.Namespace == p.Namespace && d.Name == p.Owner.Name {
			return &cl.Deployments[i]
		}
	}
	return nil
}

// copyName copies a resource's name, as its menu's Copy Name does.
func copyName(name string) {
	c := ui.Current()
	c.WriteClipboard(name)
	c.Toast(locales.KubeNameCopied(name))
}
