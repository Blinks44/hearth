package ui

import (
	"github.com/Blinks44/hearth/internal/kube"
	"github.com/Blinks44/hearth/internal/termbuf"
	"github.com/Blinks44/hearth/locales"
)

func (a *App) syncTerminals() {
	curCtx := a.router.Query("context")
	if a.router.Path() != kubeClusterPage || (a.cluster.term.scope != "" && a.cluster.term.scope != curCtx) {
		if len(a.cluster.term.tabs) > 0 {
			a.cluster.term.closeAll()
		}
		a.cluster.term.scope = ""
		a.cluster.term.focused = false
	}
	if a.router.Path() != dockerEnginePage || (a.engine.term.scope != "" && a.engine.term.scope != curCtx) {
		if len(a.engine.term.tabs) > 0 {
			a.engine.term.closeAll()
		}
		a.engine.term.scope = ""
		a.engine.term.focused = false
	}
	curDir := a.router.Query("dir")
	if a.router.Path() != projectPage || (a.projectTerm.scope != "" && a.projectTerm.scope != curDir) {
		if len(a.projectTerm.tabs) > 0 {
			a.projectTerm.closeAll()
		}
		a.projectTerm.scope = ""
		a.projectTerm.focused = false
	}
	if a.projectLogs != nil && (a.router.Path() != projectPage || a.projectLogsDir != curDir) {
		a.closeProjectLogs()
	}
}

func (a *App) anyTerminalFocused() bool {
	return a.cluster.term.focused || a.engine.term.focused || a.projectTerm.focused
}

func (a *App) openPodTerminal(p kube.Pod, container string) {
	if a.StartKubeExec == nil {
		return
	}
	if container == "" && len(p.Containers) > 0 {
		container = p.Containers[0].Name
	}
	spec := kube.ExecSpec{
		Context:   a.router.Query("context"),
		Namespace: p.Namespace,
		Pod:       p.Name,
		Container: container,
		Shell:     "sh",
	}
	title := p.Name
	if container != "" && len(p.Containers) > 1 {
		title = p.Name + " · " + container
	}
	key := spec.Context + "\x00" + spec.Namespace + "\x00" + spec.Pod + "\x00" + spec.Container
	a.cluster.term.openTab(spec.Context, key, title, spec.Shell, func(tab *terminalTab) {
		specCopy := spec
		tab.kubeSpec = &specCopy
	}, a.startKubeTerminalSession)
	if a.cluster.logs != nil {
		a.cluster.logDrawer.collapsed = true
	}
	a.NotifyDrawers()
}

func (a *App) startKubeTerminalSession(tab *terminalTab) {
	if a.StartKubeExec == nil || tab == nil || tab.kubeSpec == nil {
		return
	}
	a.beginTerminalTabSession(tab, func(cols, rows uint16, onData func([]byte), onExit func(error)) (termbuf.ExecHandle, error) {
		spec := *tab.kubeSpec
		spec.Shell = tab.shell
		spec.Cols = cols
		spec.Rows = rows
		return a.StartKubeExec(spec, onData, onExit)
	})
}

// clusterTerminalDrawer renders the resizable warm-charcoal interactive terminal
// drawer docked at the bottom of the cluster view.
func (a *App) clusterTerminalDrawer() {
	canOpenExternal := func() bool {
		if a.OpenKubeShell == nil {
			return false
		}
		_, ok := cliCopy(a.cliState(), "kubectl")
		return ok
	}
	openExternal := func(tab *terminalTab) {
		if a.OpenKubeShell == nil || tab.kubeSpec == nil {
			return
		}
		in, ok := cliCopy(a.cliState(), "kubectl")
		if !ok {
			return
		}
		a.OpenKubeShell(kube.Shell{
			Kubectl:   in.Path,
			Context:   tab.kubeSpec.Context,
			Namespace: tab.kubeSpec.Namespace,
			Pod:       tab.kubeSpec.Pod,
			Container: tab.kubeSpec.Container,
			Shell:     tab.shell,
		}, func(err error) {
			if err != nil {
				a.planErr = locales.KubeShellLaunchFailed(err.Error())
				a.NotifyOps()
			}
		})
	}
	a.renderTerminalDrawer(&a.cluster.term, terminalDrawerConfig{
		drawerKey:       "kube-terminal-drawer",
		start:           a.startKubeTerminalSession,
		formatErr:       a.accessWords,
		openExternal:    openExternal,
		canOpenExternal: canOpenExternal,
		onExpand: func() {
			if a.cluster.logs != nil {
				a.cluster.logDrawer.collapsed = true
			}
			a.NotifyDrawers()
		},
	})
}
