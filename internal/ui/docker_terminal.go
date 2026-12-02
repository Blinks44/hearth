package ui

import (
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/docker"
	"github.com/Blinks44/hearth/internal/termbuf"
)

func (a *App) dockerTerminalKey(target docker.Target, containerID string) string {
	return target.Endpoint + "\x00" + containerID
}

func (a *App) openDockerTerminal(item docker.Container) {
	if a.StartDockerExec == nil || item.State.Status != "running" {
		return
	}
	target := a.engine.containers.target
	if target.Endpoint == "" {
		return
	}
	spec := docker.ExecSpec{
		Target:    target,
		Container: item.ID,
		Name:      item.Name,
		Shell:     "sh",
	}
	key := a.dockerTerminalKey(target, item.ID)
	a.engine.term.openTab(a.router.Query("context"), key, item.Name, spec.Shell, func(tab *terminalTab) {
		specCopy := spec
		tab.dockerSpec = &specCopy
	}, a.startDockerTerminalSession)
	if a.engine.containers.logs != nil {
		a.engine.logDrawer.collapsed = true
	}
}

func (a *App) startDockerTerminalSession(tab *terminalTab) {
	if a.StartDockerExec == nil || tab == nil || tab.dockerSpec == nil {
		return
	}
	a.beginTerminalTabSession(tab, func(cols, rows uint16, onData func([]byte), onExit func(error)) (termbuf.ExecHandle, error) {
		spec := *tab.dockerSpec
		spec.Shell = tab.shell
		spec.Cols = cols
		spec.Rows = rows
		return a.StartDockerExec(spec, onData, onExit)
	})
}

func (a *App) dockerTerminalDrawer(c *ui.Context) {
	var openExternal func(*terminalTab)
	if a.OpenDockerShell != nil {
		openExternal = func(tab *terminalTab) {
			if tab.dockerSpec == nil {
				return
			}
			a.OpenDockerShell(tab.dockerSpec.Target, tab.dockerSpec.Container, func(err error) {
				if err != nil {
					a.planErr = err.Error()
				}
			})
		}
	}
	a.renderTerminalDrawer(c, &a.engine.term, terminalDrawerConfig{
		drawerKey:    "docker-terminal-drawer",
		start:        a.startDockerTerminalSession,
		openExternal: openExternal,
		onExpand: func() {
			if a.engine.containers.logs != nil {
				a.engine.logDrawer.collapsed = true
			}
		},
	})
}

func (a *App) projectTerminalDrawer(c *ui.Context) {
	if len(a.projectTerm.tabs) == 0 {
		return
	}
	var openExternal func(*terminalTab)
	if a.OpenDockerShell != nil {
		openExternal = func(tab *terminalTab) {
			if tab.dockerSpec == nil {
				return
			}
			a.OpenDockerShell(tab.dockerSpec.Target, tab.dockerSpec.Container, func(err error) {
				if err != nil {
					a.planErr = err.Error()
				}
			})
		}
	}
	a.renderTerminalDrawer(c, &a.projectTerm, terminalDrawerConfig{
		drawerKey:    "project-terminal-drawer",
		start:        a.startDockerTerminalSession,
		openExternal: openExternal,
		onExpand: func() {
			if a.projectLogs != nil || a.scriptLogsKey != "" {
				a.projectLogDrawer.collapsed = true
			}
		},
	})
}
