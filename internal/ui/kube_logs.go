package ui

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/kube"
	"github.com/Blinks44/hearth/locales"
)

// logPeriods are the log's periods: the whole run, or its last minutes.
var logPeriods = []time.Duration{0, 5 * time.Minute, 15 * time.Minute, time.Hour, 6 * time.Hour}

// logView is the log of a pod's container, shown in place of the list.
type logView struct {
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
	queryField  ui.Handle
	// match is the current one among the query's.
	match int
	list  ui.ListState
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
	}, func(err error) {
		if s.logs != l || l.run != generation || s.logRunning == "" {
			return
		}
		l.err, l.ended = err, err == nil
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
		l.list = ui.ListState{}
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
	l.list = ui.ListState{}
	l.revision++
}

// step goes to the next match, or the one before, round the ends.
func (l *logView) step(by int) {
	rows := l.matches()
	if len(rows) == 0 {
		return
	}
	l.match = (l.match + by + len(rows)) % len(rows)
	l.list.ScrollTo(rows[l.match], ui.Center)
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
func (a *App) kubeLogsDrawer(c *ui.Context) {
	s := &a.cluster
	l := s.logs
	if l == nil {
		return
	}
	p, ct, ok := a.logPod()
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
	rows := l.matches()
	if l.match >= len(rows) {
		l.match = 0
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

	var controls func()
	var headStrip func()
	var body func()
	if !ok && !owner {
		body = func() {
			ui.Column(c).Grow(1).MinHeight(0).Gap(10).Padding(14, 16).Children(func() {
				ui.Text(c, locales.KubeLogsGone()).FontSize(12.5).TextColor(logTextMuted).Wrap()
			})
		}
	} else {
		controls = func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Wrap().Children(func() {
				var containers []string
				if owner {
					containers = l.ownerContainers()
				} else {
					for _, initCt := range p.InitContainers {
						containers = append(containers, initCt.Name)
					}
					for _, mainCt := range p.Containers {
						containers = append(containers, mainCt.Name)
					}
				}
				dropdownMenu(c, logDarkSelect(c, "logs-container", locales.KubeLogsContainer(), l.container).Disabled(len(containers) == 0), func(m *ui.Menu) {
					for _, name := range containers {
						if m.Item(name).Radio(name == l.container).Chosen() {
							l.container = name
							l.previous = false
						}
					}
				})
				if owner {
					l.darkOwnerLogControls(c)
				}
				if ct.Last != nil {
					run := 0
					if l.previous {
						run = 1
					}
					logDarkSegments(c, "logs-run", &run, []segment{{locales.KubeLogsCurrent(), ""}, {locales.KubeLogsPrevious(ct.Last.ExitCode), ""}})
					l.previous = run == 1
				}
				if !l.previous {
					l.darkPeriodControl(c)
				}
				l.darkSearchControls(c, rows)
			})
			l.darkFilterBar(c)
		}
		headStrip = func() { a.logHead(c, ct) }
		body = func() { a.logPanel(c, l, rows, locales.KubeLogsFailed(), nil) }
	}

	a.renderLogDrawer(c, &s.logDrawer, logDrawerConfig{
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
}

func (a *App) logPanel(c *ui.Context, l *logView, rows []int, failure string, head func()) {
	ui.Column(c).Grow(1).MinHeight(0).Background(logSurfaceBg).Children(func() {
		if head != nil {
			head()
		}
		if err := l.podsErr; err != nil {
			ui.Row(c).Gap(8).Padding(8, 14).AlignItems(ui.Center).Background(logWarnRowBg).
				BorderWidth(0, 0, 1, 0).BorderColor(logBorderColor).Children(func() {
				ui.Icon(c, Icon("triangle-alert")).Size(14, 14).Shrink(0).TextColor(logStatusAmber)
				ui.Text(c, a.accessWords(err)).FontSize(12).TextColor(logStatusAmber).Wrap().Grow(1).MinWidth(0)
			})
		}
		if l.err != nil {
			ui.Column(c).Gap(4).Padding(8, 14).Background(logErrorRowBg).
				BorderWidth(0, 0, 1, 0).BorderColor(logBorderColor).Children(func() {
				ui.Text(c, failure).FontSize(12.5).FontWeight(500).TextColor(logStatusRed)
				ui.Text(c, l.err.Error()).Font(FontMono).FontSize(11.5).TextColor(ui.Hex("#FCA5A5")).Wrap().Selectable()
			})
		}
		switch {
		case l.owner.UID != "" && l.podsRead && len(l.pods) == 0 && l.podsErr == nil && len(l.lines) == 0:
			ui.Text(c, locales.KubeNoOwnedPods()).FontSize(12.5).TextColor(logTextMuted).Padding(14, 16)
		case len(l.lines) == 0 && (l.err != nil || l.podsErr != nil):
		case len(l.lines) == 0 && !l.ended:
			ui.Row(c).Gap(8).AlignItems(ui.Center).Padding(14, 16).Children(func() {
				ui.Spinner(c).Size(14, 14)
				ui.Text(c, locales.KubeLogsReading()).FontSize(12.5).TextColor(logTextMuted)
			})
		case len(l.lines) == 0:
			ui.Text(c, locales.KubeLogsEmpty()).FontSize(12.5).TextColor(logTextMuted).Padding(14, 16)
		default:
			l.logLines(c, rows)
		}
	})
}

// logHead says which run the log is of and how it went, and how many
// lines it has.
func (a *App) logHead(c *ui.Context, ct kube.Container) {
	l := a.cluster.logs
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
	ui.Row(c).Gap(8).Padding(6, 14).AlignItems(ui.Center).Background(logInputBg).
		BorderWidth(0, 0, 1, 0).BorderColor(logBorderColor).Shrink(0).Children(func() {
		logDarkTag(c, tag, logBarBg, logTextMuted)
		ui.Text(c, text).FontSize(11.5).TextColor(logTextMuted).Grow(1).MinWidth(0).Wrap()
		if l.dropped > 0 {
			ui.Text(c, locales.KubeLogsDropped()).FontSize(11).TextColor(logTextFaint).Shrink(0).SingleLine()
		}
		ui.Text(c, countText).Font(FontMono).FontSize(11).TextColor(logTextFaint).Shrink(0).SingleLine()
	})
}

// logLines are the lines, the end followed as they come unless a search
// shows its matches; the rows holding one are marked, the current one
// framed.
func (l *logView) logLines(c *ui.Context, rows []int) {
	vis := l.visibleLines()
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
		ui.Text(c, locales.KubeLogsNoMatches()).FontSize(12.5).TextColor(logTextMuted).Padding(14, 16)
		return
	}
	n := len(vis)
	if end != "" {
		n++ // the end says why the lines end, after the last
	}
	l.list.FollowEnd = strings.TrimSpace(l.query) == "" && !l.hasActiveFilters()
	ui.Column(c).Grow(1).MinHeight(0).Children(func() {
		ui.List(c.Key("log-lines"), &l.list, n, func(i int) {
			if i == len(vis) {
				ui.Text(c, end).FontSize(11.5).TextColor(logTextMuted).Padding(10, 14, 6, 70).Wrap()
				return
			}
			origIdx := vis[i]
			ln := l.lines[origIdx]
			rowBg, lvlFg := ui.Transparent, logTextFaint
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
				msgColor = ui.Hex("#FCA5A5")
			}
			fields, isJSON := kube.ParseJSONFields(ln.Text)
			override, hasOverride := l.expanded[origIdx]
			expanded := isJSON && ((hasOverride && override) || (!hasOverride && l.jsonMode))

			outer := ui.Column(c).Background(rowBg)
			if i == current {
				outer.BorderWidth(1, 0, 1, 0).BorderColor(logStatusRed)
			}
			rowHovered := outer.Hovered()
			outer.Children(func() {
				ui.Row(c).Gap(12).Padding(2.5, 14).AlignItems(ui.Start).Children(func() {
					ui.Row(c).Width(38).Height(17).Shrink(0).AlignItems(ui.Center).Children(func() {
						if _, found := slices.BinarySearch(rows, i); found {
							ui.Box(c).Size(7, 7).Radius(4).Background(logStatusRed)
						} else {
							ui.Text(c, strconv.Itoa(l.dropped+origIdx+1)).Font(FontMono).FontSize(11).TextColor(logTextFaint).SingleLine()
						}
					})
					if l.times {
						at := ""
						if !ln.At.IsZero() {
							at = ln.At.Local().Format("15:04:05.000")
						}
						ui.Text(c, at).Font(FontMono).FontSize(11).TextColor(logTextFaint).Width(86).Shrink(0).SingleLine()
					}
					ui.Text(c, levelWord(ln.Level)).Font(FontMono).FontSize(11).FontWeight(lvlWeight).TextColor(lvlFg).Width(42).Shrink(0).SingleLine()
					if isJSON {
						btn := ui.ButtonBase(c.Key(fmt.Sprintf("json-toggle-%d", origIdx))).Height(17).Padding(0, 5).Radius(4).
							AlignItems(ui.Center).BorderWidth(1).Label(locales.KubeLogsJSON()).Shrink(0).OnClick(func() {
							if l.expanded == nil {
								l.expanded = map[int]bool{}
							}
							l.expanded[origIdx] = !expanded
						})
						if expanded {
							btn.Background(logAccentChipBg).BorderColor(Accent)
						} else {
							btn.Background(logInputBg).BorderColor(logBorderColor)
						}
						btn.Children(func() {
							color := logTextMuted
							if expanded {
								color = logTextFg
							}
							ui.Text(c, "{}").Font(FontMono).FontSize(10).TextColor(color).SingleLine()
						})
					}
					renderLogLineText(c, ln, msgColor, l.found.highlightRe, i == current, l.wrap)
					if rowHovered {
						lineCopy := l.formatLine(ln)
						cp := ui.ButtonBase(c.Key(fmt.Sprintf("log-copy-line-%d", origIdx))).Size(18, 17).Radius(4).Center().
							Label(locales.KubeLogsCopyLine()).Shrink(0).KeepFocus().
							OnClick(func() {
								c.WriteClipboard(lineCopy)
								c.Toast(locales.KubeLogsLineCopied())
							})
						consoleTooltip(c, cp, locales.KubeLogsCopyLine())
						if cp.Hovered() {
							cp.Background(logHoverBg)
						}
						cp.Children(func() {
							ui.Icon(c, Icon("copy")).Size(11, 11).TextColor(logTextMuted)
						})
					}
				})
				if expanded {
					absIdx := l.dropped + origIdx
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
					ui.Column(c).Gap(6).Padding(4, 14, 8, 66).Children(func() {
						pairs := kube.JSONFieldPairs(fields, 8)
						if len(pairs) > 0 {
							ui.Row(c).Gap(6).Wrap().Children(func() {
								for _, pair := range pairs {
									pk, pv := pair[0], pair[1]
									active := l.fieldKey == pk && l.fieldVal == pv
									chipText := pk + "=" + pv
									chip := ui.ButtonBase(c.Key(fmt.Sprintf("json-field-%d-%s", origIdx, pk))).Height(20).Padding(0, 7).Radius(4).
										AlignItems(ui.Center).BorderWidth(1).Label(chipText).OnClick(func() {
										if l.fieldKey == pk && l.fieldVal == pv {
											l.fieldKey, l.fieldVal = "", ""
										} else {
											l.fieldKey, l.fieldVal = pk, pv
										}
										l.match = 0
									})
									if active {
										chip.Background(logAccentChipBg).BorderColor(Accent)
									} else if chip.Hovered() {
										chip.Background(logHoverBg).BorderColor(logBorderColor)
									} else {
										chip.Background(logInputBg).BorderColor(logBorderColor)
									}
									chip.Children(func() {
										col := logTextMuted
										if active {
											col = logTextFg
										}
										ui.Text(c, chipText).Font(FontMono).FontSize(10.5).TextColor(col).SingleLine()
									})
								}
							})
						}
						ui.Box(c).Padding(8, 10).Radius(6).Background(logInputBg).BorderWidth(1).BorderColor(logBorderColor).Children(func() {
							ui.Text(c, pretty).Font(FontMono).FontSize(11).TextColor(logTextFg).Wrap().Selectable().SelectionColor(Accent.Alpha(0.35))
						})
					})
				}
			})
		}).Grow(1).Padding(6, 0)
		if _, last := l.list.Visible(); last >= 0 && !l.list.AtEnd() && len(vis) > 0 {
			floatingJumpBottomBtn(c, "logs-jump-bottom", func() {
				l.list.ScrollToEnd()
			})
		}
	})
}
