package ui

import (
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/containerlog"
	"github.com/Blinks44/hearth/internal/kube"
	"github.com/Blinks44/hearth/internal/sshhost"
	"github.com/Blinks44/hearth/internal/store"
	"github.com/Blinks44/hearth/internal/termbuf"
	"github.com/Blinks44/hearth/locales"
)

func (a *App) openServerEmbeddedTerminal(p store.ServerProfile) {
	if a.StartServerTerminal == nil || p.ID == "" {
		return
	}
	spec := sshhost.ExecSpec{
		ServerID: p.ID,
		Title:    p.DisplayName(),
		Target:   p.TargetAddress(),
		Shell:    "ssh",
	}
	key := "ssh:" + p.ID
	a.servers.term.openTab("servers", key, p.DisplayName(), "ssh", func(tab *terminalTab) {
		specCopy := spec
		tab.sshSpec = &specCopy
	}, a.startServerTerminalSession)
	if a.servers.logUnit != "" {
		a.servers.logDrawer.collapsed = true
	}
	a.NotifyDrawers()
}

func (a *App) startServerTerminalSession(tab *terminalTab) {
	if a.StartServerTerminal == nil || tab == nil || tab.sshSpec == nil {
		return
	}
	a.beginTerminalTabSession(tab, func(cols, rows uint16, onData func([]byte), onExit func(error)) (termbuf.ExecHandle, error) {
		spec := *tab.sshSpec
		spec.Cols = cols
		spec.Rows = rows
		return a.StartServerTerminal(spec, onData, onExit)
	})
}

func (a *App) serverOpenExternal() func(*terminalTab) {
	if a.OpenServerExternalTerm == nil {
		return nil
	}
	return func(tab *terminalTab) {
		if tab == nil || tab.sshSpec == nil {
			return
		}
		p := a.servers.activeProfile
		if found, ok := store.FindServerProfile(a.ServerProfiles, tab.sshSpec.ServerID); ok {
			p = found
		}
		a.OpenServerExternalTerm(p, func(err error) {
			if err != nil {
				a.servers.connectErr = err.Error()
				a.NotifyServers()
			}
		})
	}
}

func (a *App) serverTerminalDrawer() {
	a.renderTerminalDrawer(&a.servers.term, terminalDrawerConfig{
		drawerKey:    "server-terminal-drawer",
		start:        a.startServerTerminalSession,
		openExternal: a.serverOpenExternal(),
		onExpand: func() {
			if a.servers.logUnit != "" {
				a.servers.logDrawer.collapsed = true
			}
			a.NotifyDrawers()
		},
	})
}

func (a *App) openServerJournalLogs(serverID, unit string) {
	st := &a.servers
	a.stopServerLogStream()
	st.logUnit = unit
	st.logRunning = true
	st.log.app = a
	st.log.clear()
	st.logDrawer.collapsed = false
	if len(st.term.tabs) > 0 {
		st.term.collapsed = true
	}
	a.NotifyDrawers()
	a.NotifyServers()

	if a.StreamServerJournal == nil {
		st.logRunning = false
		return
	}
	var prevLevel containerlog.Level
	st.logStop = a.StreamServerJournal(serverID, unit, func(line string) {
		if st.logUnit != unit {
			return
		}
		ln := containerlog.ParseLine(strings.TrimSuffix(line, "\r"), prevLevel)
		prevLevel = ln.Level
		st.log.addLines([]kube.LogLine{ln})
		a.NotifyDrawers()
	}, func(err error) {
		if st.logUnit != unit {
			return
		}
		st.logRunning = false
		if err != nil && !strings.Contains(err.Error(), "context canceled") {
			ln := containerlog.ParseLine("ERROR: "+err.Error(), containerlog.LevelError)
			st.log.addLines([]kube.LogLine{ln})
		}
		a.NotifyDrawers()
		a.NotifyServers()
	})
}

func (a *App) stopServerLogStream() {
	st := &a.servers
	if st.logStop != nil {
		stop := st.logStop
		st.logStop = nil
		stop()
	}
	st.logRunning = false
	st.logUnit = ""
}

func (a *App) serverLogDrawer() {
	st := &a.servers
	ui.Show(func() bool {
		a.readServers()
		return st.logUnit != ""
	}, func() {
		dot := logStatusGray
		if st.logRunning {
			dot = logStatusGreen
		}
		a.renderLogDrawer(&st.logDrawer, logDrawerConfig{
			drawerKey:  "server-journal-drawer",
			title:      "journalctl · " + st.logUnit,
			subtitle:   st.activeProfile.DisplayName(),
			statusDot:  dot,
			closeLabel: locales.OpClose(),
			log:        &st.log,
			exportName: st.logUnit,
			controls: func() {
				ui.Row().Style(style.Gap(6), style.Align(style.Center), style.Wrap(true)).Children(func() {
					st.log.darkSearchControls(nil)
				})
				st.log.darkFilterBar()
			},
			body: func() {
				a.logPanel(&st.log, nil, locales.DockerLogsFailed(), nil)
			},
			onClose: func() {
				a.stopServerLogStream()
				a.NotifyDrawers()
				a.NotifyServers()
			},
			onExpand: func() {
				if len(st.term.tabs) > 0 {
					st.term.collapsed = true
				}
				a.NotifyDrawers()
			},
		})
	})
}
