package ui

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/kube"
	"github.com/Blinks44/hearth/locales"
)

// logPeriods are the log's periods: the whole run, or its last minutes.
var logPeriods = []time.Duration{0, 5 * time.Minute, 15 * time.Minute, time.Hour, 6 * time.Hour}

// logListRow is a comparable snapshot of a single row in logView's virtualized ui.List.
type logListRow struct {
	key      int
	visIdx   int
	origIdx  int
	endText  string
	match    bool
	current  bool
	times    bool
	wrap     bool
	expanded bool
	fieldKey string
	fieldVal string
	query    string
	regex    bool
}

// logView is the log of a pod's container, shown in place of the list.
type logView struct {
	app            *App
	pod, container string
	owner          kube.LogOwner
	pods           []kube.Pod
	podsRead       bool
	podsErr        error
	scope          int
	sources        map[string]*logSource
	saving         bool
	combined       bool
	previous       bool
	// since is the period's, in logPeriods.
	since       int
	times, wrap bool
	regexMode   bool
	regexErr    string
	jsonMode    bool
	levelMask   uint8 // 0 = all levels; bit (1<<level) enables that level
	fieldKey    string
	fieldVal    string
	expanded    map[int]bool
	jsonPretty  map[int]string
	query       string
	queryField  ui.Element
	// match is the current one among the query's.
	match int
	list  *ui.ListElement[logListRow, int]
	// lines are those read, the last kube.MaxLogLines; dropped how many
	// went before them.
	lines   []kube.LogLine
	dropped int
	err     error
	// ended is true once the stream ended without an error.
	ended     bool
	endedNote string
	run       uint64
	// found caches the rows matching the query and filters for the current revision.
	found struct {
		query       string
		regexMode   bool
		levelMask   uint8
		fieldKey    string
		fieldVal    string
		revision    uint64
		visible     []int
		rows        []int // indices into visible
		regexErr    string
		highlightRe *regexp.Regexp
		counts      [5]int
		countsRev   uint64
		countsValid bool
	}
	revision uint64
}

// openLogs shows the log of the pod's container, its previous run's or
// its current one's.
func (a *App) openLogs(p kube.Pod, container string, previous bool) {
	a.cluster.logs = &logView{pod: p.UID, container: container, previous: previous, times: true}
	a.cluster.logDrawer.collapsed = false
	if len(a.cluster.term.tabs) > 0 {
		a.cluster.term.collapsed = true
	}
	a.NotifyKube()
	a.NotifyDrawers()
}

// closeLogs goes back to the pod's details.
func (a *App) closeLogs() {
	if l := a.cluster.logs; l != nil && l.owner.UID == "" {
		a.cluster.kind, a.cluster.pod = kindPods, l.pod
		if p, _, ok := a.logPod(); ok {
			a.openPod(p)
		}
	}
	a.cluster.logs = nil
	a.NotifyKube()
	a.NotifyDrawers()
}

// logPod is the pod and container of the log shown.
func (a *App) logPod() (kube.Pod, kube.Container, bool) {
	s := &a.cluster
	if s.logs == nil || s.logs.owner.UID != "" || s.data == nil {
		return kube.Pod{}, kube.Container{}, false
	}
	for _, p := range s.data.Pods {
		if p.UID != s.logs.pod {
			continue
		}
		for _, ct := range p.Containers {
			if ct.Name == s.logs.container {
				return p, ct, true
			}
		}
		for _, ct := range p.InitContainers {
			if ct.Name == s.logs.container {
				return p, ct, true
			}
		}
	}
	return kube.Pod{}, kube.Container{}, false
}

// syncLogs keeps kubectl logs reading the log shown while the cluster
// page shows it, and stops it as the page or the log closes, as
// syncCluster does the watch. A container that starts again is read
// again: its new run, or the run that just ended.
func (a *App) syncLogs() {
	s := &a.cluster
	if a.WindowHidden {
		a.setLogRun("")
		return
	}
	if l := s.logs; l != nil && l.owner.UID != "" && a.router.Path() == kubeClusterPage && a.StreamLogs != nil {
		if in, found := cliCopy(a.cliState(), "kubectl"); found {
			a.syncOwnerLogs(l, in.Path)
			return
		}
	}
	var spec kube.Logs
	running := ""
	if p, ct, ok := a.logPod(); ok && a.router.Path() == kubeClusterPage && a.StreamLogs != nil {
		if in, found := cliCopy(a.cliState(), "kubectl"); found {
			spec = kube.Logs{Kubectl: in.Path, Context: a.router.Query("context"), Namespace: p.Namespace, Pod: p.Name,
				Container: ct.Name, Previous: s.logs.previous, Terminated: ct.State == "terminated", Since: logPeriods[s.logs.since]}
			running = fmt.Sprintf("%p%q", s.logs, []string{spec.Kubectl, spec.Context, spec.Namespace, spec.Pod, spec.Container,
				strconv.FormatBool(spec.Previous), strconv.FormatBool(spec.Terminated), spec.Since.String(), strconv.Itoa(ct.Restarts)})
		}
	}
	if !a.setLogRun(running) || running == "" {
		return
	}
	l := s.logs
	generation := l.run
	s.logStop = a.StreamLogs(spec, func(lines []kube.LogLine) {
		if s.logs != l || l.run != generation || s.logRunning == "" {
			return
		}
		l.addLines(lines)
		a.NotifyDrawers()
	}, func(err error) {
		if s.logs != l || l.run != generation || s.logRunning == "" {
			return
		}
		l.err, l.ended = err, err == nil
		a.NotifyDrawers()
	})
}

func (a *App) setLogRun(key string) bool {
	s := &a.cluster
	if s.logRunning == key {
		return false
	}
	a.stopLogs()
	s.logRunning = key
	if key != "" {
		l := s.logs
		l.lines, l.dropped, l.err, l.ended, l.match = nil, 0, nil, false, 0
		l.run++
		l.revision++
	}
	return true
}

func (l *logView) addLines(lines []kube.LogLine) {
	l.lines = append(l.lines, lines...)
	if l.owner.UID != "" || l.combined {
		slices.SortStableFunc(l.lines, func(a, b kube.LogLine) int { return a.At.Compare(b.At) })
	}
	if over := len(l.lines) - kube.MaxLogLines; over > 0 {
		copy(l.lines, l.lines[over:])
		clear(l.lines[kube.MaxLogLines:])
		l.lines = l.lines[:kube.MaxLogLines]
		l.dropped += over
		clear(l.expanded)
	}
	l.revision++
}

// stopLogs ends the log's read.
func (a *App) stopLogs() {
	if a.cluster.logStop != nil {
		a.cluster.logStop()
	}
	a.cluster.logStop, a.cluster.logRunning = nil, ""
}

func (l *logView) computeFilter() ([]int, []int) {
	q := strings.TrimSpace(l.query)
	f := &l.found
	if f.query == q && f.regexMode == l.regexMode && f.levelMask == l.levelMask &&
		f.fieldKey == l.fieldKey && f.fieldVal == l.fieldVal && f.revision == l.revision {
		return f.visible, f.rows
	}
	f.query, f.regexMode, f.levelMask, f.fieldKey, f.fieldVal, f.revision =
		q, l.regexMode, l.levelMask, l.fieldKey, l.fieldVal, l.revision
	f.visible, f.rows, f.regexErr, f.highlightRe = nil, nil, "", nil

	var re *regexp.Regexp
	if q != "" {
		compiled, err := compileHighlightRegexp(q, l.regexMode)
		if err != nil {
			f.regexErr = err.Error()
		} else {
			re = compiled
			f.highlightRe = compiled
		}
	}
	qLower := strings.ToLower(q)

	f.visible = make([]int, 0, len(l.lines))
	for i, ln := range l.lines {
		if l.levelMask != 0 && (l.levelMask&(1<<uint(ln.Level))) == 0 {
			continue
		}
		if l.fieldKey != "" && !kube.MatchesJSONField(ln.Text, l.fieldKey, l.fieldVal) {
			continue
		}
		visIdx := len(f.visible)
		f.visible = append(f.visible, i)
		if q != "" {
			matched := false
			if l.regexMode {
				if re != nil {
					matched = re.MatchString(ln.Text) || re.MatchString(ln.Pod)
				}
			} else {
				matched = strings.Contains(strings.ToLower(ln.Text), qLower) || strings.Contains(strings.ToLower(ln.Pod), qLower)
			}
			if matched {
				f.rows = append(f.rows, visIdx)
			}
		}
	}
	l.regexErr = f.regexErr
	return f.visible, f.rows
}

// matches are the visible row indices holding the query, any case (or regex).
func (l *logView) matches() []int {
	_, rows := l.computeFilter()
	return rows
}

func (l *logView) visibleLines() []int {
	vis, _ := l.computeFilter()
	return vis
}

func (l *logView) hasActiveFilters() bool {
	return l.levelMask != 0 || l.fieldKey != ""
}

// clear empties the visible log buffer without stopping the active stream.
func (l *logView) clear() {
	l.lines = nil
	l.dropped = 0
	l.match = 0
	clear(l.expanded)
	l.revision++
}

// step goes to the next match, or the one before, round the ends.
func (l *logView) step(by int) {
	rows := l.matches()
	if len(rows) == 0 {
		return
	}
	l.match = (l.match + by + len(rows)) % len(rows)
	if l.list != nil {
		l.list.ScrollTo(rows[l.match], style.Center)
	}
}

func (l *logView) formatLine(ln kube.LogLine) string {
	var b strings.Builder
	if l.times && !ln.At.IsZero() {
		b.WriteString(ln.At.Local().Format("15:04:05.000") + " ")
	}
	if word := levelWord(ln.Level); word != "" {
		b.WriteString(word + " ")
	}
	if ln.Pod != "" {
		b.WriteString("[" + ln.Pod + "] ")
	}
	b.WriteString(ln.Text)
	return b.String()
}

// text is the lines as the log shows them, for the clipboard and export.
func (l *logView) text() string {
	var b strings.Builder
	if l.hasActiveFilters() {
		for _, idx := range l.visibleLines() {
			b.WriteString(l.formatLine(l.lines[idx]))
			b.WriteByte('\n')
		}
		return b.String()
	}
	for _, ln := range l.lines {
		b.WriteString(l.formatLine(ln))
		b.WriteByte('\n')
	}
	return b.String()
}

func (l *logView) levelCounts() [5]int {
	if l.found.countsValid && l.found.countsRev == l.revision {
		return l.found.counts
	}
	var counts [5]int
	for _, ln := range l.lines {
		if int(ln.Level) >= 0 && int(ln.Level) < len(counts) {
			counts[ln.Level]++
		}
	}
	l.found.counts = counts
	l.found.countsRev = l.revision
	l.found.countsValid = true
	return counts
}

func (l *logView) toggleLevel(lvl kube.Level) {
	l.levelMask ^= 1 << uint(lvl)
	l.match = 0
}

func (l *logView) clearFilters() {
	l.levelMask = 0
	l.fieldKey = ""
	l.fieldVal = ""
	l.match = 0
}

func levelWord(l kube.Level) string {
	words := [...]string{"", "DEBUG", "INFO", "WARN", "ERROR"}
	if int(l) < 0 || int(l) >= len(words) {
		return ""
	}
	return words[l]
}

// kubeLogsDrawer renders the active Kubernetes pod or workload log inside the
// unified bottom resizable dark console drawer.
func (a *App) kubeLogsDrawer() {
	s := &a.cluster
	ui.DynamicOn(func() *logView {
		a.readKube()
		return s.logs
	}, func(l *logView) {
		if l == nil {
			return
		}
		p, _, ok := a.logPod()
		owner := l.owner.UID != ""
		title := l.owner.Name
		closeLabel := locales.KubeLogsBackToOwner()
		if !owner {
			closeLabel = locales.KubeLogsBack()
			if ok {
				title = p.Name
			} else {
				title = l.pod
			}
		}
		dot := logStatusGreen
		switch {
		case l.err != nil || l.podsErr != nil:
			dot = logStatusRed
		case len(l.lines) == 0 && !l.ended:
			dot = logStatusAmber
		case l.ended:
			dot = logTextMuted
		}

		runSig := boundSignal(
			func() int {
				a.readDrawers()
				a.readKube()
				if l.previous {
					return 1
				}
				return 0
			},
			func(v int) {
				l.previous = v == 1
				a.NotifyKube()
				a.NotifyDrawers()
			},
		)

		var controls func()
		var headStrip func()
		var body func()
		if !ok && !owner {
			body = func() {
				ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Gap(10), style.Padding(14, 16)).Children(func() {
					ui.Text(locales.KubeLogsGone()).Style(style.FontSize(12.5), style.TextColor(logTextMuted))
				})
			}
		} else {
			controls = func() {
				ui.Row().Style(style.Gap(6), style.Align(style.Center), style.Wrap(true)).Children(func() {
					ui.Dynamic(func() {
						a.readKube()
						a.readDrawers()
						curP, curCt, _ := a.logPod()
						var containers []string
						if owner {
							containers = l.ownerContainers()
						} else {
							for _, initCt := range curP.InitContainers {
								containers = append(containers, initCt.Name)
							}
							for _, mainCt := range curP.Containers {
								containers = append(containers, mainCt.Name)
							}
						}
						dropdownMenu(logDarkSelect("logs-container", locales.KubeLogsContainer(), l.container).Disabled(len(containers) == 0), func(m *ui.Menu) {
							for _, name := range containers {
								m.Item(name).Radio(name == l.container).OnClick(func() {
									l.container = name
									l.previous = false
									a.NotifyKube()
									a.NotifyDrawers()
								})
							}
						})
						if owner {
							l.darkOwnerLogControls()
						}
						if curCt.Last != nil {
							logDarkSegments("logs-run", runSig, []segment{{locales.KubeLogsCurrent(), ""}, {locales.KubeLogsPrevious(curCt.Last.ExitCode), ""}})
						}
						if !l.previous {
							l.darkPeriodControl()
						}
					})
					l.darkSearchControls(nil)
				})
				l.darkFilterBar()
			}
			headStrip = func() {
				ui.Dynamic(func() {
					a.readKube()
					a.readDrawers()
					_, curCt, _ := a.logPod()
					a.logHead(curCt)
				})
			}
			body = func() { a.logPanel(l, nil, locales.KubeLogsFailed(), nil) }
		}

		a.renderLogDrawer(&s.logDrawer, logDrawerConfig{
			drawerKey:  "kube-logs-drawer",
			title:      title,
			subtitle:   l.container,
			statusDot:  dot,
			controls:   controls,
			headStrip:  headStrip,
			body:       body,
			closeLabel: closeLabel,
			log:        l,
			exportName: title,
			onExpand: func() {
				if len(s.term.tabs) > 0 {
					s.term.collapsed = true
				}
			},
			onClose: a.closeLogs,
		})
	})
}

func (a *App) logPanel(l *logView, _ []int, failure string, head func()) {
	if l != nil {
		l.app = a
	}
	readDrawers := a.readDrawers
	ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Background(logSurfaceBg)).Children(func() {
		if head != nil {
			head()
		}
		ui.Show(func() bool { readDrawers(); return l.podsErr != nil }, func() {
			ui.Dynamic(func() {
				readDrawers()
				if err := l.podsErr; err != nil {
					ui.Row().Style(style.Gap(8), style.Padding(8, 14), style.Align(style.Center), style.Background(logWarnRowBg), style.BorderColor(logBorderColor), style.BorderWidth(0, 0, 1, 0)).Children(func() {
						ui.Icon(Icon("triangle-alert")).Style(style.Width(14), style.Height(14), style.NoShrink(true), style.TextColor(logStatusAmber))
						ui.Text(a.accessWords(err)).Style(style.FontSize(12), style.TextColor(logStatusAmber), style.Grow(1), style.MinWidth(0))
					})
				}
			})
		})
		ui.Show(func() bool { readDrawers(); return l.err != nil }, func() {
			ui.Dynamic(func() {
				readDrawers()
				if l.err != nil {
					ui.Column().Style(style.Gap(4), style.Padding(8, 14), style.Background(logErrorRowBg), style.BorderColor(logBorderColor), style.BorderWidth(0, 0, 1, 0)).Children(func() {
						ui.Text(failure).Style(style.FontSize(12.5), style.FontWeight(500), style.TextColor(logStatusRed))
						ui.Text(l.err.Error()).Style(style.Font(FontMono), style.FontSize(11.5), style.TextColor(style.Hex("#FCA5A5"))).Selectable()
					})
				}
			})
		})
		ui.DynamicOn(func() int {
			readDrawers()
			switch {
			case l.owner.UID != "" && l.podsRead && len(l.pods) == 0 && l.podsErr == nil && len(l.lines) == 0:
				return 1
			case len(l.lines) == 0 && (l.err != nil || l.podsErr != nil):
				return 2
			case len(l.lines) == 0 && !l.ended:
				return 3
			case len(l.lines) == 0:
				return 4
			default:
				return 5
			}
		}, func(state int) {
			switch state {
			case 1:
				ui.Text(locales.KubeNoOwnedPods()).Style(style.FontSize(12.5), style.TextColor(logTextMuted), style.Padding(14, 16))
			case 2:
			case 3:
				ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Padding(14, 16)).Children(func() {
					ui.Spinner().Style(style.Width(14), style.Height(14))
					ui.Text(locales.KubeLogsReading()).Style(style.FontSize(12.5), style.TextColor(logTextMuted))
				})
			case 4:
				ui.Text(locales.KubeLogsEmpty()).Style(style.FontSize(12.5), style.TextColor(logTextMuted), style.Padding(14, 16))
			default:
				l.logLines(nil)
			}
		})
	})
}

// logHead says which run the log is of and how it went, and how many
// lines it has.
func (a *App) logHead(ct kube.Container) {
	l := a.cluster.logs
	if l == nil {
		return
	}
	tag, text := locales.KubeLogsTagCurrent(), ""
	at := func(tm time.Time) string { return tm.Local().Format("15:04:05") }
	switch {
	case l.owner.UID != "":
		tag = locales.KubeLogsAllPods()
		if l.scope != allLogPods {
			tag = locales.KubeLogsOnePod()
		}
		text = l.owner.Name
		if l.container != "" {
			text += " · " + l.container
		}
	case l.previous && ct.Last != nil:
		tag = locales.KubeLogsTagPrevious()
		last := ct.Last
		text = locales.KubeLogsPreviousRun(ct.Name, span(last.Finished.Sub(last.Started)), at(last.Started), at(last.Finished), last.ExitCode, ct.Restarts+1)
	case ct.State == "running":
		text = locales.KubeLogsRunning(ct.Name, at(ct.Started))
	case ct.State == "terminated" && ct.Ended != nil:
		text = locales.KubeLogsEnded(ct.Name, ct.Ended.ExitCode)
	default:
		text = locales.KubeLogsWaiting(ct.Name, ct.Reason)
	}
	countText := locales.KubeLogsLines(len(l.lines))
	if l.hasActiveFilters() {
		countText = locales.KubeLogsFilteredCount(len(l.visibleLines()), len(l.lines))
	}
	ui.Row().Style(style.Gap(8), style.Padding(6, 14), style.Align(style.Center), style.Background(logInputBg), style.BorderColor(logBorderColor), style.NoShrink(true), style.BorderWidth(0, 0, 1, 0)).Children(func() {
		logDarkTag(tag, logBarBg, logTextMuted)
		ui.Text(text).Style(style.FontSize(11.5), style.TextColor(logTextMuted), style.Grow(1), style.MinWidth(0))
		if l.dropped > 0 {
			ui.Text(locales.KubeLogsDropped()).Style(style.FontSize(11), style.TextColor(logTextFaint), style.NoShrink(true), style.SingleLine(true))
		}
		ui.Text(countText).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(logTextFaint), style.NoShrink(true), style.SingleLine(true))
	})
}

// logLines are the lines, the end followed as they come unless a search
// shows its matches; the rows holding one are marked, the current one
// framed.
func (l *logView) logLines(_ []int) {
	c := ui.Current()
	readDrawers, notifyDrawers := l.drawerSignals()

	itemsFn := func() []logListRow {
		readDrawers()
		vis, rows := l.computeFilter()
		if l.match >= len(rows) {
			l.match = 0
		}
		current := -1
		if len(rows) > 0 {
			current = rows[l.match]
		}
		end := ""
		switch {
		case l.previous && l.ended:
			end = locales.KubeLogsPreviousEnd()
		case l.owner.UID != "" && l.ended && l.err == nil:
			end = locales.KubeLogsOwnerEnded()
		case l.ended && l.err == nil && l.endedNote != "":
			end = l.endedNote
		case l.ended && l.err == nil:
			end = locales.KubeLogsStreamEnded()
		}
		if len(vis) == 0 && l.hasActiveFilters() {
			return nil
		}
		out := make([]logListRow, 0, len(vis)+1)
		for i, origIdx := range vis {
			ln := l.lines[origIdx]
			_, isJSON := kube.ParseJSONFields(ln.Text)
			override, hasOverride := l.expanded[origIdx]
			expanded := isJSON && ((hasOverride && override) || (!hasOverride && l.jsonMode))
			_, isMatch := slices.BinarySearch(rows, i)
			out = append(out, logListRow{
				key:      l.dropped + origIdx,
				visIdx:   i,
				origIdx:  origIdx,
				match:    isMatch,
				current:  i == current,
				times:    l.times,
				wrap:     l.wrap,
				expanded: expanded,
				fieldKey: l.fieldKey,
				fieldVal: l.fieldVal,
				query:    l.query,
				regex:    l.regexMode,
			})
		}
		if end != "" {
			out = append(out, logListRow{
				key:     -1,
				visIdx:  -1,
				origIdx: -1,
				endText: end,
			})
		}
		return out
	}

	ui.Column().Style(style.Grow(1), style.MinHeight(0)).Children(func() {
		ui.Show(func() bool {
			readDrawers()
			return len(l.visibleLines()) == 0 && l.hasActiveFilters()
		}, func() {
			ui.Text(locales.KubeLogsNoMatches()).Style(style.FontSize(12.5), style.TextColor(logTextMuted), style.Padding(14, 16))
		}, func() {
			list := ui.List(itemsFn, func(it logListRow) int { return it.key }, func(it logListRow, _ ui.ListRow) {
				if it.origIdx < 0 {
					ui.Text(it.endText).Style(style.FontSize(11.5), style.TextColor(logTextMuted), style.Padding(10, 14, 6, 70))
					return
				}
				if it.origIdx >= len(l.lines) {
					return
				}
				origIdx := it.origIdx
				ln := l.lines[origIdx]
				rowBg, lvlFg := style.Transparent, logTextFaint
				lvlWeight := 500
				msgColor := logTextFg
				switch ln.Level {
				case kube.LevelDebug:
					lvlFg = logStatusGray
				case kube.LevelInfo:
					lvlFg = logStatusBlue
				case kube.LevelWarn:
					rowBg, lvlFg, lvlWeight = logWarnRowBg, logStatusAmber, 600
				case kube.LevelError:
					rowBg, lvlFg, lvlWeight = logErrorRowBg, logStatusRed, 600
					msgColor = style.Hex("#FCA5A5")
				}
				fields, isJSON := kube.ParseJSONFields(ln.Text)
				expanded := it.expanded

				hovered := ui.NewSignal(false)
				outer := ui.Column().Style(style.Background(rowBg)).OnHover(hovered.Set)
				if it.current {
					outer.Style(style.BorderWidth(1, 0, 1, 0), style.BorderColor(logStatusRed))
				}
				outer.Children(func() {
					ui.Row().Style(style.Gap(12), style.Padding(2.5, 14), style.Align(style.Start)).Children(func() {
						ui.Row().Style(style.Width(38), style.Height(17), style.NoShrink(true), style.Align(style.Center)).Children(func() {
							if it.match {
								ui.Box().Style(style.Width(7), style.Height(7), style.Radius(4), style.Background(logStatusRed))
							} else {
								ui.Text(strconv.Itoa(it.key+1)).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(logTextFaint), style.SingleLine(true))
							}
						})
						if it.times {
							at := ""
							if !ln.At.IsZero() {
								at = ln.At.Local().Format("15:04:05.000")
							}
							ui.Text(at).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(logTextFaint), style.Width(86), style.NoShrink(true), style.SingleLine(true))
						}
						ui.Text(levelWord(ln.Level)).Style(style.Font(FontMono), style.FontSize(11), style.FontWeight(style.Weight(lvlWeight)), style.TextColor(lvlFg), style.Width(42), style.NoShrink(true), style.SingleLine(true))
						if isJSON {
							btn := ui.ButtonBase().Key(fmt.Sprintf("json-toggle-%d", origIdx)).Style(
								style.Height(17),
								style.Padding(0, 5),
								style.Radius(4),
								style.Align(style.Center),
								style.BorderWidth(1),
								style.NoShrink(true),
							).Label(locales.KubeLogsJSON()).OnClick(func() {
								if l.expanded == nil {
									l.expanded = map[int]bool{}
								}
								l.expanded[origIdx] = !expanded
								l.revision++
								notifyDrawers()
							})
							if expanded {
								btn.Style(style.Background(logAccentChipBg), style.BorderColor(Accent))
							} else {
								btn.Style(style.Background(logInputBg), style.BorderColor(logBorderColor))
							}
							btn.Children(func() {
								color := logTextMuted
								if expanded {
									color = logTextFg
								}
								ui.Text("{}").Style(style.Font(FontMono), style.FontSize(10), style.TextColor(color), style.SingleLine(true))
							})
						}
						renderLogLineText(ln, msgColor, l.found.highlightRe, it.current, it.wrap)
						ui.Show(hovered.Get, func() {
							lineCopy := l.formatLine(ln)
							cp := ui.ButtonBase().Key(fmt.Sprintf("log-copy-line-%d", origIdx)).Style(
								style.Width(18),
								style.Height(17),
								style.Radius(4),
								style.Align(style.Center),
								style.Justify(style.Center),
								style.NoShrink(true),
								style.Hover(style.Background(logHoverBg)),
							).Label(locales.KubeLogsCopyLine()).KeepFocus().OnClick(func() {
								c.WriteClipboard(lineCopy)
								c.Toast(locales.KubeLogsLineCopied())
							})
							consoleTooltip(cp, locales.KubeLogsCopyLine())
							cp.Children(func() {
								ui.Icon(Icon("copy")).Style(style.Width(11), style.Height(11), style.TextColor(logTextMuted))
							})
						})
					})
					if expanded {
						absIdx := it.key
						pretty, ok := l.jsonPretty[absIdx]
						if !ok {
							pretty = kube.PrettyJSON(fields)
							if pretty == "" {
								pretty = strings.TrimSpace(ln.Text)
							}
							if len(l.jsonPretty) >= 64 {
								clear(l.jsonPretty)
							}
							if l.jsonPretty == nil {
								l.jsonPretty = map[int]string{}
							}
							l.jsonPretty[absIdx] = pretty
						}
						ui.Column().Style(style.Gap(6), style.Padding(4, 14, 8, 66)).Children(func() {
							pairs := kube.JSONFieldPairs(fields, 8)
							if len(pairs) > 0 {
								ui.Row().Style(style.Gap(6), style.Wrap(true)).Children(func() {
									for _, pair := range pairs {
										pk, pv := pair[0], pair[1]
										active := it.fieldKey == pk && it.fieldVal == pv
										chipText := pk + "=" + pv
										chip := ui.ButtonBase().Key(fmt.Sprintf("json-field-%d-%s", origIdx, pk)).Style(
											style.Height(20),
											style.Padding(0, 7),
											style.Radius(4),
											style.Align(style.Center),
											style.BorderWidth(1),
										).Label(chipText).OnClick(func() {
											if l.fieldKey == pk && l.fieldVal == pv {
												l.fieldKey, l.fieldVal = "", ""
											} else {
												l.fieldKey, l.fieldVal = pk, pv
											}
											l.match = 0
											notifyDrawers()
										})
										if active {
											chip.Style(style.Background(logAccentChipBg), style.BorderColor(Accent))
										} else {
											chip.Style(
												style.Background(logInputBg),
												style.BorderColor(logBorderColor),
												style.Hover(style.Background(logHoverBg)),
											)
										}
										chip.Children(func() {
											col := logTextMuted
											if active {
												col = logTextFg
											}
											ui.Text(chipText).Style(style.Font(FontMono), style.FontSize(10.5), style.TextColor(col), style.SingleLine(true))
										})
									}
								})
							}
							ui.Box().Style(style.Padding(8, 10), style.Radius(6), style.Background(logInputBg), style.BorderWidth(1), style.BorderColor(logBorderColor)).Children(func() {
								ui.Text(pretty).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(logTextFg), style.SelectionColor(Accent.Alpha(0.35))).Selectable()
							})
						})
					}
				})
			}).FollowEnd()
			list.Key("log-lines").Style(style.Grow(1), style.Padding(6, 0))
			l.list = list
			ui.Show(func() bool {
				readDrawers()
				return !list.AtEnd() && len(l.visibleLines()) > 0
			}, func() {
				floatingJumpBottomBtn("logs-jump-bottom", func() {
					list.ScrollToEnd()
				})
			})
		})
	})
}
