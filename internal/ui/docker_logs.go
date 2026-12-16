package ui

import (
	"fmt"

	"github.com/egoist/mygo/style"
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
	a.NotifyDocker()
	a.NotifyDrawers()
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
	l.run++
	l.revision++
	generation := l.run
	spec := docker.Logs{Target: s.target, Containers: l.targets, Since: logPeriods[l.since]}
	l.stop = a.StreamDockerLogs(spec, func(lines []containerlog.LogLine) {
		if s.logs == l && l.run == generation {
			l.addLines(lines)
			a.NotifyDrawers()
		}
	}, func(err error) {
		if s.logs == l && l.run == generation {
			l.err, l.ended = err, err == nil
			a.NotifyDrawers()
		}
	})
}

func (a *App) dockerLogsDrawer() {
	s := &a.engine
	ui.DynamicOn(func() *dockerLogState {
		a.readDocker()
		a.readDrawers()
		return s.containers.logs
	}, func(l *dockerLogState) {
		if l == nil {
			return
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
		a.renderLogDrawer(&s.logDrawer, logDrawerConfig{
			drawerKey:  "docker-logs-drawer",
			title:      l.name,
			statusDot:  dot,
			closeLabel: locales.DockerBackToContainers(),
			log:        &l.logView,
			exportName: l.name,
			controls: func() {
				ui.Row().Style(style.Gap(6), style.Align(style.Center), style.Wrap(true)).Children(func() {
					l.darkPeriodControl()
					l.darkSearchControls(nil)
				})
				l.darkFilterBar()
			},
			headStrip: func() {
				ui.Row().Style(style.Gap(8), style.Padding(5, 14), style.Align(style.Center), style.Background(logInputBg), style.BorderColor(logBorderColor), style.NoShrink(true), style.BorderWidth(0, 0, 1, 0)).Children(func() {
					ui.Text(l.name).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(logTextMuted), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
					ui.Dynamic(func() {
						a.readDrawers()
						a.readDocker()
						if l.dropped > 0 {
							ui.Text(locales.KubeLogsDropped()).Style(style.FontSize(11), style.TextColor(logTextFaint), style.NoShrink(true), style.SingleLine(true))
						}
						countText := locales.KubeLogsLines(len(l.lines))
						if l.hasActiveFilters() {
							countText = locales.KubeLogsFilteredCount(len(l.visibleLines()), len(l.lines))
						}
						ui.Text(countText).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(logTextFaint), style.NoShrink(true), style.SingleLine(true))
					})
				})
			},
			body: func() {
				a.logPanel(&l.logView, nil, locales.DockerLogsFailed(), nil)
			},
			onExpand: func() {
				if len(s.term.tabs) > 0 {
					s.term.collapsed = true
				}
				a.NotifyDrawers()
			},
			onClose: func() {
				s.containers.closeLogs()
				a.NotifyDocker()
				a.NotifyDrawers()
			},
		})
	})
}
