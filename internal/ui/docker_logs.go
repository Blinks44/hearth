package ui

import (
	"fmt"

	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/containerlog"
	"github.com/Blinks44/hearth/internal/docker"
	"github.com/Blinks44/hearth/locales"
)

type dockerLogState struct {
	logView
	name    string
	targets []docker.LogTarget
	key     string
	stop    func()
}

func (a *App) openDockerLogs(name string, targets []docker.LogTarget, combined bool) {
	s := &a.engine.containers
	s.closeLogs()
	s.detail.secret.reset()
	if s.detail.stop != nil {
		s.detail.stop()
		s.detail.stop, s.detail.request, s.detail.key = nil, nil, ""
	}
	s.logs = &dockerLogState{name: name, targets: targets}
	s.logs.times, s.logs.combined = true, combined
	a.engine.logDrawer.collapsed = false
	if len(a.engine.term.tabs) > 0 {
		a.engine.term.collapsed = true
	}
}

func (s *dockerContainersState) closeLogs() {
	if l := s.logs; l != nil && l.stop != nil {
		l.stop()
	}
	s.logs = nil
}

func (a *App) syncDockerLogs() {
	s := &a.engine.containers
	l := s.logs
	if l == nil {
		return
	}
	if a.WindowHidden {
		if l.stop != nil {
			l.stop()
			l.stop = nil
		}
		l.key = ""
		return
	}
	if a.StreamDockerLogs == nil || s.watching == "" {
		return
	}
	key := fmt.Sprintf("%s/%d", s.watching, l.since)
	if l.key == key {
		return
	}
	if l.stop != nil {
		l.stop()
	}
	l.key = key
	l.lines, l.dropped, l.err, l.ended, l.match = nil, 0, nil, false, 0
	l.list = ui.ListState{}
	l.run++
	l.revision++
	generation := l.run
	spec := docker.Logs{Target: s.target, Containers: l.targets, Since: logPeriods[l.since]}
	l.stop = a.StreamDockerLogs(spec, func(lines []containerlog.LogLine) {
		if s.logs == l && l.run == generation {
			l.addLines(lines)
		}
	}, func(err error) {
		if s.logs == l && l.run == generation {
			l.err, l.ended = err, err == nil
		}
	})
}

func (a *App) dockerLogsDrawer(c *ui.Context) {
	s := &a.engine
	l := s.containers.logs
	if l == nil {
		return
	}
	rows := l.matches()
	if l.match >= len(rows) {
		l.match = 0
	}
	dot := logStatusGreen
	switch {
	case l.err != nil:
		dot = logStatusRed
	case len(l.lines) == 0 && !l.ended:
		dot = logStatusAmber
	case l.ended:
		dot = logTextMuted
	}
	countText := locales.KubeLogsLines(len(l.lines))
	if l.hasActiveFilters() {
		countText = locales.KubeLogsFilteredCount(len(l.visibleLines()), len(l.lines))
	}
	a.renderLogDrawer(c, &s.logDrawer, logDrawerConfig{
		drawerKey:  "docker-logs-drawer",
		title:      l.name,
		statusDot:  dot,
		closeLabel: locales.DockerBackToContainers(),
		log:        &l.logView,
		exportName: l.name,
		controls: func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Wrap().Children(func() {
				l.darkPeriodControl(c)
				l.darkSearchControls(c, rows)
			})
			l.darkFilterBar(c)
		},
		headStrip: func() {
			ui.Row(c).Gap(8).Padding(5, 14).AlignItems(ui.Center).Background(logInputBg).
				BorderWidth(0, 0, 1, 0).BorderColor(logBorderColor).Shrink(0).Children(func() {
				ui.Text(c, l.name).Font(FontMono).FontSize(11).TextColor(logTextMuted).Grow(1).MinWidth(0).SingleLine()
				if l.dropped > 0 {
					ui.Text(c, locales.KubeLogsDropped()).FontSize(11).TextColor(logTextFaint).Shrink(0).SingleLine()
				}
				ui.Text(c, countText).Font(FontMono).FontSize(11).TextColor(logTextFaint).Shrink(0).SingleLine()
			})
		},
		body: func() {
			a.logPanel(c, &l.logView, rows, locales.DockerLogsFailed(), nil)
		},
		onExpand: func() {
			if len(s.term.tabs) > 0 {
				s.term.collapsed = true
			}
		},
		onClose: s.containers.closeLogs,
	})
}
