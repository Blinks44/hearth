package ui

import (
	"cmp"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/containerlog"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/projects"
	"github.com/Blinks44/hearth/internal/store"
	"github.com/Blinks44/hearth/locales"
)

const (
	defaultVisibleScripts   = 8
	overviewQuickRunScripts = 4
)

type scriptRun struct {
	key            string
	dir            string
	script         projects.Script
	pid            int
	running        bool
	stopping       bool
	restartPending *projects.Script
	err            error
	startedAt      time.Time
	finishedAt     time.Time
	duration       time.Duration
	stop           func()
	logs           logView
}

func scriptRunKey(dir, source, name string) string {
	return dir + "\x00" + source + "\x00" + name
}

func (a *App) scriptRunFor(dir string, sc projects.Script) *scriptRun {
	return a.scriptRunByKey(scriptRunKey(dir, sc.Source, sc.Name))
}

func (a *App) scriptRunByKey(key string) *scriptRun {
	for _, r := range a.scriptRuns {
		if r.key == key {
			return r
		}
	}
	return nil
}

// ScriptLogTail returns up to limit recent log lines from a Hearth-managed
// project script matching optional project and service filters.
func (a *App) ScriptLogTail(project, service string, limit int) (target string, lines []string, ok bool) {
	project = strings.TrimSpace(project)
	service = strings.TrimSpace(service)
	if limit <= 0 {
		limit = 80
	}
	var matched *scriptRun
	// Prefer currently running scripts, then fall back to the most recent finished run.
	for pass := range 2 {
		wantRunning := pass == 0
		for _, r := range slices.Backward(a.scriptRuns) {
			if r.running != wantRunning {
				continue
			}
			if project != "" && !strings.EqualFold(r.dir, project) && !strings.EqualFold(filepath.Base(r.dir), project) {
				continue
			}
			if service != "" && !strings.EqualFold(r.script.Name, service) && !strings.EqualFold(r.script.Source, service) {
				continue
			}
			matched = r
			break
		}
		if matched != nil {
			break
		}
	}
	if matched == nil {
		return "", nil, false
	}
	target = filepath.Base(matched.dir)
	if matched.script.Name != "" {
		target += ":" + matched.script.Name
	}
	src := matched.logs.lines
	start := max(0, len(src)-limit)
	out := make([]string, 0, len(src)-start)
	for _, ln := range src[start:] {
		out = append(out, ln.Text)
	}
	return target, out, true
}

// LiveRuntimeTargets returns Hearth-managed running scripts, active project
// workspaces, and open Kubernetes port-forwards for hearth://summary.
func (a *App) LiveRuntimeTargets() (scripts, workspaces, forwards []string) {
	for _, r := range a.scriptRuns {
		if !r.running {
			continue
		}
		name := filepath.Base(r.dir)
		if r.script.Name != "" {
			name += ":" + r.script.Name
		}
		scripts = append(scripts, name)
	}
	for _, p := range a.Projects {
		if _, ok := a.ProjectWorkspace(p.Dir); ok && a.workspaceActive(p) {
			workspaces = append(workspaces, filepath.Base(p.Dir))
		}
	}
	for _, f := range a.forwards {
		if f.ended || f.stopping {
			continue
		}
		dst := f.target.Name
		if f.target.Namespace != "" {
			dst = f.target.Namespace + "/" + dst
		}
		if f.target.Context != "" {
			dst = f.target.Context + ":" + dst
		}
		forwards = append(forwards, fmt.Sprintf("127.0.0.1:%d -> %s:%d", f.target.Local, dst, f.target.Remote))
	}
	return scripts, workspaces, forwards
}

// listenerBelongsToPID reports whether a listening process matches a managed
// script process directly, as a direct child, via Unix process group ID
// (e.g. pnpm -> turbo -> rspress/vite), or via Windows ancestor PID chain.
func listenerBelongsToPID(l inventory.DatabaseListener, pid string) bool {
	if pid == "" {
		return false
	}
	return l.PID == pid ||
		(l.PPID != "" && l.PPID == pid) ||
		(l.PGID != "" && l.PGID == pid) ||
		slices.Contains(l.Ancestors, pid)
}

// scriptRunForListener matches a listening process to a Hearth-managed project
// script by PID, parent PID, process group ID, or ancestor chain, with a safe
// project-directory fallback for task runners (like Turborepo) that spawn dev
// servers from a detached daemon outside the script's process tree.
func (a *App) scriptRunForListener(l inventory.DatabaseListener) *scriptRun {
	if l.PID != "" || l.PPID != "" || l.PGID != "" || len(l.Ancestors) > 0 {
		for _, r := range a.scriptRuns {
			if !r.running || r.pid <= 0 {
				continue
			}
			if listenerBelongsToPID(l, strconv.Itoa(r.pid)) {
				return r
			}
		}
	}
	if !l.Own || len(l.Dirs) == 0 || isDockerProcess(l.Process) {
		return nil
	}
	if inventory.ClassifyDevServer(l).Role != inventory.RoleDevServer {
		return nil
	}
	var candidate *scriptRun
	for _, r := range a.scriptRuns {
		if !r.running || r.dir == "" {
			continue
		}
		if !listenerWithinDir(l.Dirs, r.dir) {
			continue
		}
		if !l.StartedAt.IsZero() && !r.startedAt.IsZero() && l.StartedAt.Before(r.startedAt.Add(-5*time.Second)) {
			continue
		}
		if candidate != nil {
			// Ambiguous: multiple running scripts cover this project directory.
			return nil
		}
		candidate = r
	}
	return candidate
}

func pathWithinDir(path, root string) bool {
	if path == "" || root == "" {
		return false
	}
	return within(filepath.ToSlash(store.PathKey(path)), filepath.ToSlash(store.PathKey(root)))
}

func listenerWithinDir(dirs []string, root string) bool {
	for _, d := range dirs {
		if pathWithinDir(d, root) {
			return true
		}
	}
	return false
}

// scriptListeners returns all active port rows belonging to a running managed script.
func (a *App) scriptListeners(r *scriptRun, rows []portRow) []portRow {
	if r == nil || !r.running {
		return nil
	}
	var out []portRow
	for _, row := range rows {
		if a.scriptRunForListener(row.DatabaseListener) == r {
			out = append(out, row)
		}
	}
	return out
}

type scriptListenerSummary struct {
	firstPort           string
	firstHTTPPort       string
	firstHTTPAddrs      []string
	kind                string
	cpu                 float64
	memBytes            int64
	ports               []string
	suppressedCompanion bool
}

func (a *App) summarizeScriptListeners(matched []portRow) scriptListenerSummary {
	if len(matched) == 0 {
		return scriptListenerSummary{}
	}
	entries := make([]devServerEntry, len(matched))
	for i, m := range matched {
		entries[i] = devServerEntry{row: m, cls: a.classifyPortRow(m)}
	}
	primary, cls, extraPorts, project, cpu, mem, _ := summarizeDevServerEntries(entries)
	var ports []string
	if primary.Port != "" {
		ports = append(ports, ":"+primary.Port)
	}
	ports = append(ports, extraPorts...)
	suppressed := a.isSuppressedCompanionBundler(project, cls)
	s := scriptListenerSummary{
		firstPort:           primary.Port,
		kind:                cls.Kind,
		cpu:                 cpu,
		memBytes:            mem,
		ports:               ports,
		suppressedCompanion: suppressed,
	}
	if s.kind == "" {
		for _, e := range entries {
			if e.cls.Kind != "" {
				s.kind = e.cls.Kind
				break
			}
		}
	}
	if a.portHTTPOpenable(project, primary.Port, cls) {
		s.firstHTTPPort = primary.Port
		s.firstHTTPAddrs = primary.Addresses
	}
	return s
}

func (a *App) startScript(dir string, sc projects.Script) {
	if a.RunScript == nil || len(sc.Argv) == 0 {
		return
	}
	key := scriptRunKey(dir, sc.Source, sc.Name)
	if existing := a.scriptRunByKey(key); existing != nil && existing.running {
		return
	}
	run := &scriptRun{
		key:       key,
		dir:       dir,
		script:    sc,
		running:   true,
		startedAt: time.Now(),
	}
	run.logs.times = true
	a.scriptRuns = slices.DeleteFunc(a.scriptRuns, func(other *scriptRun) bool { return other.key == key })
	a.scriptRuns = append(a.scriptRuns, run)
	a.Notify()
	a.NotifyDrawers()

	spec := ops.ScriptSpec{
		Dir:    dir,
		Source: sc.Source,
		Name:   sc.Name,
		Argv:   slices.Clone(sc.Argv),
	}
	run.stop = a.RunScript(spec, func(pid int) {
		run.pid = pid
		a.Notify()
	}, func(lines []containerlog.LogLine) {
		run.logs.addLines(lines)
		a.NotifyDrawers()
	}, func(err error) {
		run.running = false
		run.stop = nil
		run.finishedAt = time.Now()
		if !run.startedAt.IsZero() {
			run.duration = run.finishedAt.Sub(run.startedAt)
		}
		run.logs.ended = true
		if !run.stopping && err != nil {
			run.err = err
			run.logs.err = err
		}
		run.stopping = false
		next := run.restartPending
		run.restartPending = nil
		if next != nil {
			wasViewingLogs := a.scriptLogsKey == run.key
			a.startScript(run.dir, *next)
			if wasViewingLogs {
				a.scriptLogsKey = scriptRunKey(run.dir, next.Source, next.Name)
			}
			a.Notify()
			a.NotifyDrawers()
			return
		}
		if a.StopTunnelsForProject != nil {
			stillRunning := false
			for _, other := range a.scriptRuns {
				if other.dir == run.dir && other.running {
					stillRunning = true
					break
				}
			}
			if !stillRunning {
				a.StopTunnelsForProject(run.dir)
			}
		}
		if a.ReconcileLocalProxy != nil {
			a.ReconcileLocalProxy()
		}
		a.refreshPortsNow()
		a.Notify()
		a.NotifyDrawers()
	})
}

func (a *App) stopScript(r *scriptRun) {
	if r == nil {
		return
	}
	r.restartPending = nil
	if !r.running || r.stopping || r.stop == nil {
		return
	}
	r.stopping = true
	a.Notify()
	a.NotifyDrawers()
	r.stop()
}

func (a *App) restartScript(r *scriptRun) {
	if r == nil {
		return
	}
	sc := r.script
	if r.running && r.stop != nil {
		a.stopScript(r)
		r.restartPending = &sc
		return
	}
	wasViewingLogs := a.scriptLogsKey == r.key
	dir := r.dir
	a.startScript(dir, sc)
	if wasViewingLogs {
		a.scriptLogsKey = scriptRunKey(dir, sc.Source, sc.Name)
		a.NotifyDrawers()
	}
}

// StopAllScripts terminates all running Hearth-managed project scripts.
func (a *App) StopAllScripts() {
	for _, r := range a.scriptRuns {
		r.restartPending = nil
		if r.running && r.stop != nil {
			r.stopping = true
			r.stop()
		}
	}
	a.Notify()
	a.NotifyDrawers()
}

// externalRestartScript returns the project's runnable non-interactive dev
// script to relaunch under Hearth after stopping an external dev server.
func (a *App) externalRestartScript(projectDir string, l inventory.DatabaseListener) (projects.Script, bool) {
	if projectDir == "" || a.RunScript == nil {
		return projects.Script{}, false
	}
	var proj *projects.Project
	for i := range a.Projects {
		if a.Projects[i].Dir == projectDir {
			proj = &a.Projects[i]
			break
		}
	}
	if proj == nil {
		return projects.Script{}, false
	}
	var candidates []projects.Script
	for _, sc := range proj.Scripts {
		if sc.Dev && !sc.Interactive && len(sc.Argv) > 0 {
			candidates = append(candidates, sc)
		}
	}
	if len(candidates) == 0 {
		return projects.Script{}, false
	}
	// If the running command explicitly mentions a secondary dev script name
	// (such as "preview" or "storybook"), prefer that over the primary dev script.
	if len(l.Args) > 0 {
		for _, sc := range candidates {
			lower := strings.ToLower(sc.Name)
			switch lower {
			case "dev", "start", "run", "serve", "server":
				continue
			}
			for _, arg := range l.Args {
				if strings.EqualFold(strings.TrimSpace(arg), sc.Name) {
					return sc, true
				}
			}
		}
	}
	return candidates[0], true
}

func formatCPUAndMem(cpu float64, memBytes int64) string {
	var parts []string
	if cpu >= 0.05 || (memBytes > 0 && cpu >= 0) {
		parts = append(parts, formatDecimal(cpu, 1)+"% CPU")
	}
	if memBytes > 0 {
		parts = append(parts, formatBytes(memBytes))
	}
	return strings.Join(parts, " · ")
}

func listenerURL(port string) string {
	return listenerURLFor(port, nil)
}

// listenerURLFor builds a browser URL for a listener on port, respecting its
// observed bind addresses. Wildcard (*, 0.0.0.0, ::), dual-stack loopback, and
// IPv6-only loopback use localhost; IPv4-only loopback (common for Laravel,
// Go, and Rust dev servers) uses 127.0.0.1 to avoid IPv6 localhost resolution
// failures; explicit non-loopback binds use that IP.
func listenerURLFor(port string, addrs []string) string {
	scheme := "http://"
	if port == "443" || port == "8443" {
		scheme = "https://"
	}
	host := "localhost"
	if len(addrs) > 0 {
		hasWildcard := false
		hasV4Loop := false
		hasV6Loop := false
		specific := ""
		for _, raw := range addrs {
			addr := strings.TrimSpace(strings.Trim(raw, "[]"))
			addr, _, _ = strings.Cut(addr, "%")
			switch strings.ToLower(addr) {
			case "", "*", "0.0.0.0", "::", "localhost":
				hasWildcard = true
			case "127.0.0.1":
				hasV4Loop = true
			case "::1":
				hasV6Loop = true
			default:
				if specific == "" {
					specific = addr
				}
			}
		}
		switch {
		case hasWildcard || (hasV4Loop && hasV6Loop) || hasV6Loop:
			host = "localhost"
		case hasV4Loop:
			host = "127.0.0.1"
		case specific != "":
			if strings.Contains(specific, ":") {
				host = "[" + specific + "]"
			} else {
				host = specific
			}
		}
	}
	return scheme + host + ":" + port
}

func (a *App) projectRunningCounts(p projects.Project) int {
	n := 0
	for _, r := range a.scriptRuns {
		if r.dir == p.Dir && r.running {
			n++
		}
	}
	for _, row := range a.portRows() {
		if row.Project == p.Dir && a.scriptRunForListener(row.DatabaseListener) == nil && !a.isManagedForwardListener(row.DatabaseListener) {
			n++
		}
	}
	if link, ok := a.KubeLinks[p.Dir]; ok {
		for _, f := range a.forwards {
			if !f.ended && f.target.Context == link.Context {
				n++
			}
		}
	}
	return n
}

func (a *App) projectComposeContainers(p projects.Project) []inventory.DockerPortContainer {
	all := a.projectAllComposeContainers(p)
	var out []inventory.DockerPortContainer
	for _, ct := range all {
		if ct.Status == "" || ct.Status == "running" {
			out = append(out, ct)
		}
	}
	return out
}

func (a *App) projectAllComposeContainers(p projects.Project) []inventory.DockerPortContainer {
	if a.Snapshot == nil || p.Dir == "" {
		return nil
	}
	st, ok := a.Snapshot.Tool("docker")
	if !ok || st.Docker == nil {
		return nil
	}
	wantDir := filepath.ToSlash(filepath.Clean(p.Dir))
	source := st.Docker.ComposeContainers
	if len(source) == 0 {
		source = st.Docker.PortContainers
	}
	var out []inventory.DockerPortContainer
	for _, ct := range source {
		if ct.ComposeDir == "" {
			continue
		}
		if within(filepath.ToSlash(filepath.Clean(ct.ComposeDir)), wantDir) {
			out = append(out, ct)
		}
	}
	return out
}

// dangerIconButton renders a borderless ghost row icon button for stop/delete
// actions: muted danger icon at rest, soft danger background on hover.
func dangerIconButton(key, icon, label string, size float32, onClick func()) {
	b := ui.ButtonBase().Key(key).Style(
		style.Width(size), style.Height(size), style.Radius(6),
		style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true),
		style.Hover(style.Background(pal.DangerSoft)),
		colorFade,
	).Label(label).Tooltip(label).OnClick(onClick)
	iconSize := float32(12)
	if icon != "square" {
		iconSize = 14
	}
	b.Children(func() {
		ui.Icon(Icon(icon)).Style(style.Width(iconSize), style.Height(iconSize), style.TextColor(style.Palette.Danger))
	})
}

// subtleSquareIconButton renders a borderless ghost row icon button matching
// iconButton so every table row uses one quiet visual style.
func subtleSquareIconButton(key, icon, label string, size float32, onClick func()) {
	b := ui.ButtonBase().Key(key).Style(
		style.Width(size), style.Height(size), style.Radius(6),
		style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true),
		style.TextColor(style.Palette.TextMuted),
		style.Hover(style.Background(pal.Muted), style.TextColor(style.Palette.Text)),
		colorFade,
	).Label(label).Tooltip(label).OnClick(onClick)
	b.Children(func() {
		ui.Icon(Icon(icon)).Style(style.Width(14), style.Height(14))
	})
}

func (a *App) projectRunningCardKey(p projects.Project, compact bool) string {
	allPorts := a.portRows()
	var b strings.Builder
	if compact {
		b.WriteByte('c')
	}
	if a.canOpenDockerContainer() {
		b.WriteByte('d')
	}
	hasAny := false
	for _, r := range a.scriptRuns {
		if r.dir == p.Dir && r.running {
			hasAny = true
			sum := a.summarizeScriptListeners(a.scriptListeners(r, allPorts))
			b.WriteString("|m:")
			b.WriteString(r.key)
			if r.stopping {
				b.WriteString(":s")
			}
			b.WriteByte(':')
			b.WriteString(strings.Join(sum.ports, ","))
			b.WriteByte(':')
			b.WriteString(sum.firstHTTPPort)
		}
	}
	for _, row := range allPorts {
		if row.Project != p.Dir {
			continue
		}
		if a.scriptRunForListener(row.DatabaseListener) != nil || a.isManagedForwardListener(row.DatabaseListener) {
			continue
		}
		hasAny = true
		b.WriteString("|e:")
		b.WriteString(row.Port)
		b.WriteByte(':')
		b.WriteString(row.PID)
		b.WriteByte(':')
		b.WriteString(row.Process)
	}
	if len(composeProjects(p)) == 0 {
		for _, ct := range a.projectComposeContainers(p) {
			hasAny = true
			b.WriteString("|c:")
			b.WriteString(ct.ID)
			b.WriteByte(':')
			b.WriteString(ct.Name)
			b.WriteByte(':')
			b.WriteString(strings.Join(ct.Ports, ","))
		}
	}
	if link, ok := a.KubeLinks[p.Dir]; ok {
		for _, f := range a.forwards {
			if !f.ended && f.target.Context == link.Context {
				hasAny = true
				b.WriteString("|f:")
				b.WriteString(f.target.Namespace)
				b.WriteByte('/')
				b.WriteString(f.target.Name)
				b.WriteByte(':')
				b.WriteString(strconv.Itoa(f.target.Local))
				if f.stop != nil {
					b.WriteString(":s")
				}
			}
		}
	}
	if !hasAny {
		return ""
	}
	return b.String()
}

// projectRunningCard renders a compact live view of everything currently
// running in this project on the Services tab.
func (a *App) projectRunningCard(p projects.Project) {
	c := ui.Current()
	isNarrow := narrowReader()
	ui.DynamicOn(func() string {
		a.readGeneral()
		a.readSnap()
		a.readDocker()
		a.readKube()
		return a.projectRunningCardKey(p, isNarrow())
	}, func(cardKey string) {
		if cardKey == "" {
			return
		}
		compact := isNarrow()

		allPorts := a.portRows()

		var managed []*scriptRun
		for _, r := range a.scriptRuns {
			if r.dir == p.Dir && r.running {
				managed = append(managed, r)
			}
		}

		var external []portRow
		for _, row := range allPorts {
			if row.Project != p.Dir {
				continue
			}
			if a.scriptRunForListener(row.DatabaseListener) != nil || a.isManagedForwardListener(row.DatabaseListener) {
				continue
			}
			external = append(external, row)
		}

		var composeCts []inventory.DockerPortContainer
		if len(composeProjects(p)) == 0 {
			composeCts = a.projectComposeContainers(p)
		}

		var linkedForwards []*portForward
		if link, ok := a.KubeLinks[p.Dir]; ok {
			for _, f := range a.forwards {
				if !f.ended && f.target.Context == link.Context {
					linkedForwards = append(linkedForwards, f)
				}
			}
		}

		total := len(managed) + len(external) + len(composeCts) + len(linkedForwards)
		if total == 0 {
			return
		}

		// Precompute max contextual icon count and whether any row can be stopped
		// so the Actions column fits tightly and Stop stays pinned on the right.
		var (
			maxContextual int
			hasStop       = len(managed) > 0
			canDockerOpen = a.canOpenDockerContainer()
		)
		managedSums := make([]scriptListenerSummary, len(managed))
		for i, r := range managed {
			managedSums[i] = a.summarizeScriptListeners(a.scriptListeners(r, allPorts))
			n := 2 // Logs + Restart
			if managedSums[i].firstHTTPPort != "" {
				n++
			}
			if n > maxContextual {
				maxContextual = n
			}
		}
		extInfo := make([]inventory.DevServerInfo, len(external))
		extPlan := make([]ops.Plan, len(external))
		extStop := make([]bool, len(external))
		extRestart := make([]*projects.Script, len(external))
		for i, r := range external {
			extInfo[i] = a.classifyPortRow(r)
			_, extPlan[i], extStop[i] = a.portAbout(r)
			n := 0
			if a.portHTTPOpenable(p.Dir, r.Port, extInfo[i]) {
				n++
			}
			if extStop[i] && extInfo[i].Role == inventory.RoleDevServer {
				if sc, ok := a.externalRestartScript(p.Dir, r.DatabaseListener); ok {
					scCopy := sc
					extRestart[i] = &scCopy
					n++
				}
			}
			if n > maxContextual {
				maxContextual = n
			}
			if extStop[i] {
				hasStop = true
			}
		}
		ctPorts := make([][]string, len(composeCts))
		ctHTTP := make([]string, len(composeCts))
		for i, ct := range composeCts {
			for _, port := range ct.Ports {
				ctPorts[i] = append(ctPorts[i], ":"+port)
				if ctHTTP[i] == "" && !inventory.IsNonHTTPPort(port) {
					ctHTTP[i] = port
				}
			}
			n := 0
			if ctHTTP[i] != "" {
				n++
			}
			if canDockerOpen {
				n++
			}
			if n > maxContextual {
				maxContextual = n
			}
		}
		for _, f := range linkedForwards {
			portStr := strconv.Itoa(f.target.Local)
			if !inventory.IsNonHTTPPort(portStr) && maxContextual < 1 {
				maxContextual = 1
			}
			if f.stop != nil {
				hasStop = true
			}
		}

		const slotSize = float32(rowControlHeight)
		const slotGap = float32(2)
		slots := maxContextual
		if hasStop {
			slots++
		}
		actionsW := float32(60)
		if slots > 0 {
			if w := float32(slots)*slotSize + float32(slots-1)*slotGap; w > actionsW {
				actionsW = w
			}
		}
		portW := float32(92)
		typeW := float32(96)
		if compact {
			portW = 76
			typeW = 82
		}

		runningRow := func(key string, name string, monoName bool, sub string, portText string, sourceFn func(), actionsFn func()) {
			ui.Row().Key(key).Style(style.Gap(12), style.Padding(9, 14), style.MinHeight(50), style.Align(style.Center), style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0)).Children(func() {
				ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
					el := clipped(name).Style(style.FontSize(13), style.FontWeight(500))
					if monoName {
						el.Style(style.Font(FontMono))
					}
					if sub != "" {
						clipped(sub).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint))
					}
				})
				portEl := clipped(cmp.Or(portText, "—")).Style(style.Width(portW), style.NoShrink(true), style.Font(FontMono), style.FontSize(11.5), style.TextColor(pal.MonoText))
				if portText != "" {
					tipIfTruncated(portEl, portText)
				} else {
					portEl.Style(style.TextColor(pal.TextFaint))
				}
				ui.Row().Style(style.Width(typeW), style.NoShrink(true), style.Gap(4), style.Align(style.Center)).Children(sourceFn)
				ui.Row().Style(style.Width(actionsW), style.NoShrink(true), style.Gap(slotGap), style.Align(style.Center), style.Justify(style.End)).Children(actionsFn)
			})
		}

		ui.Column().Key("project-running-section").Style(style.Gap(8)).Children(func() {
			ui.Row().Style(style.Gap(8), style.Padding(0, 2), style.Align(style.Center)).Children(func() {
				ui.Text(locales.ProjectRunningTitle()).Style(style.FontSize(13.5), style.FontWeight(600), style.SingleLine(true))
				ui.Text(strconv.Itoa(total)).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint))
				ui.Box().Style(style.Grow(1), style.MinWidth(0), style.Height(1))
				a.portsRefreshButton()
			})
			ui.Column().Key("project-running-card").Style(style.Radius(12), style.Overflow(style.Clip), style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(pal.Divider)).Children(func() {
				ui.Row().Style(style.Gap(12), style.Padding(9, 14), style.Background(style.Palette.Background), style.Align(style.Center)).Children(func() {
					ui.Text(locales.KubeClusterName()).Style(style.Grow(1), style.MinWidth(0), style.FontSize(11.5), style.FontWeight(600), style.TextColor(pal.TextFaint), style.SingleLine(true))
					ui.Text(locales.PortsColPort()).Style(style.Width(portW), style.NoShrink(true), style.FontSize(11.5), style.FontWeight(600), style.TextColor(pal.TextFaint), style.SingleLine(true))
					ui.Text(locales.ColumnSource()).Style(style.Width(typeW), style.NoShrink(true), style.FontSize(11.5), style.FontWeight(600), style.TextColor(pal.TextFaint), style.SingleLine(true))
					ui.Text(locales.SearchActions()).Style(style.Width(actionsW), style.NoShrink(true), style.TextAlign(style.End), style.FontSize(11.5), style.FontWeight(600), style.TextColor(pal.TextFaint), style.SingleLine(true))
				})

				for i, run := range managed {
					r := run
					sum := managedSums[i]
					var subParts []string
					subParts = append(subParts, r.script.Source)
					if r.pid > 0 {
						subParts = append(subParts, locales.PortsPID(strconv.Itoa(r.pid)))
					}
					if m := formatCPUAndMem(sum.cpu, sum.memBytes); m != "" {
						subParts = append(subParts, m)
					}
					runningRow("run-row:"+r.key, r.script.Name, true, strings.Join(subParts, " · "), strings.Join(sum.ports, ", "), func() {
						switch {
						case r.stopping:
							chip(style.Palette.Warning, pal.WarningSoft, pal.WarningText, locales.ProjectScriptsStopping())
						case sum.kind != "":
							aiTag(sum.kind, pal.AccentSoft, pal.AccentInk)
						default:
							chip(style.Palette.Success, pal.SuccessSoft, pal.SuccessText, locales.ProjectScriptsRunning())
						}
					}, func() {
						if sum.firstHTTPPort != "" {
							u := listenerURLFor(sum.firstHTTPPort, sum.firstHTTPAddrs)
							subtleSquareIconButton("run-open:"+r.key, "external-link", locales.PortsOpenBrowser(), slotSize, func() {
								c.OpenURL(u)
							})
						}
						subtleSquareIconButton("run-logs:"+r.key, "scroll-text", locales.ProjectScriptsLogs(), slotSize, func() {
							a.openProjectScriptLogs(r.key)
						})
						subtleSquareIconButton("run-restart:"+r.key, "refresh-cw", locales.ProjectScriptsRestart(), slotSize, func() {
							a.restartScript(r)
						})
						if hasStop {
							if r.stopping {
								disabledIconButton("square", locales.ProjectScriptsStopping())
							} else {
								dangerIconButton("run-stop:"+r.key, "square", locales.ProjectScriptsStop(), slotSize, func() {
									a.stopScript(r)
								})
							}
						}
					})
				}

				for i, row := range external {
					r := row
					info := extInfo[i]
					plan := extPlan[i]
					stoppable := extStop[i]
					restartSc := extRestart[i]
					title := cmp.Or(r.Process, ":"+r.Port)
					var subParts []string
					if r.PID != "" {
						subParts = append(subParts, locales.PortsPID(r.PID))
					}
					if m := formatCPUAndMem(r.CPUPercent, r.MemoryBytes); m != "" {
						subParts = append(subParts, m)
					}
					runningRow("ext-row:"+r.Port+":"+r.PID, title, false, strings.Join(subParts, " · "), ":"+r.Port, func() {
						if info.Kind != "" {
							aiTag(info.Kind, pal.AccentSoft, pal.AccentInk)
						} else {
							ui.Text("—").Style(style.FontSize(11.5), style.TextColor(pal.TextFaint))
						}
					}, func() {
						if a.portHTTPOpenable(p.Dir, r.Port, info) {
							u := listenerURLFor(r.Port, r.Addresses)
							subtleSquareIconButton("proj-ext-open:"+r.Port+":"+r.PID, "external-link", locales.PortsOpenBrowser(), slotSize, func() {
								c.OpenURL(u)
							})
						}
						if restartSc != nil {
							sc := *restartSc
							subtleSquareIconButton("proj-ext-restart:"+r.Port+":"+r.PID, "refresh-cw", locales.ProjectScriptsRestart(), slotSize, func() {
								a.RestartProcessFromTray(r.DatabaseListener, p.Dir, sc, a.RefreshPortsNow)
							})
						}
						if hasStop {
							if stoppable {
								dangerIconButton("proj-ext-stop:"+r.Port+":"+r.PID, "square", locales.PortsStop(), slotSize, func() {
									a.Propose(plan)
								})
							} else {
								disabledIconButton("square", locales.PortsStop())
							}
						}
					})
				}

				for i, ct := range composeCts {
					container := ct
					firstHTTP := ctHTTP[i]
					runningRow("ct-row:"+container.ID, container.Name, false, container.Image, strings.Join(ctPorts[i], ", "), func() {
						aiTag("Docker", pal.InfoSoft, pal.InfoText)
					}, func() {
						if firstHTTP != "" {
							u := listenerURL(firstHTTP)
							subtleSquareIconButton("proj-ct-open:"+container.ID, "external-link", locales.PortsOpenBrowser(), slotSize, func() {
								c.OpenURL(u)
							})
						}
						if canDockerOpen {
							subtleSquareIconButton("proj-ct-docker:"+container.ID, "container", locales.OpenInDocker(), slotSize, func() {
								a.openDockerContainer(container.ID, container.Name)
							})
						}
						if hasStop {
							disabledIconButton("square", locales.PortsStop())
						}
					})
				}

				for _, fwd := range linkedForwards {
					f := fwd
					portStr := strconv.Itoa(f.target.Local)
					sub := f.target.Name + ":" + strconv.Itoa(f.target.Remote) + " · " + f.target.Context
					runningRow("fwd-row:"+portStr, "localhost:"+portStr, true, sub, ":"+portStr, func() {
						aiTag("k8s", pal.WarningSoft, pal.WarningText)
					}, func() {
						if !inventory.IsNonHTTPPort(portStr) {
							u := listenerURL(portStr)
							subtleSquareIconButton("proj-fwd-open:"+portStr, "external-link", locales.PortsOpenBrowser(), slotSize, func() {
								c.OpenURL(u)
							})
						}
						if hasStop {
							if f.stop != nil {
								dangerIconButton("proj-fwd-stop:"+portStr, "square", locales.PortsStop(), slotSize, func() {
									f.stopping = true
									f.stop()
									a.Notify()
									a.NotifyKube()
								})
							} else {
								disabledIconButton("square", locales.PortsStop())
							}
						}
					})
				}
			})
		})
	})
}

// projectScriptsCard renders scripts parsed from package.json, Makefile,
// justfile, Taskfile.yml, mise.toml, pyproject.toml, go.mod, and Cargo.toml
// with search and compact Run / Logs controls.
func (a *App) projectScriptsCard(p projects.Project) {
	if len(p.Scripts) == 0 {
		return
	}
	if a.scriptFilterDir != p.Dir {
		a.scriptFilter = ""
		a.scriptSourceFilter = ""
		a.scriptFilterDir = p.Dir
	}

	var sources []string
	sourceCounts := map[string]int{}
	for _, sc := range p.Scripts {
		if sourceCounts[sc.Source] == 0 {
			sources = append(sources, sc.Source)
		}
		sourceCounts[sc.Source]++
	}
	if a.scriptSourceFilter != "" && sourceCounts[a.scriptSourceFilter] == 0 {
		a.scriptSourceFilter = ""
	}

	filterSig := boundSignal(func() string {
		a.readGeneral()
		return a.scriptFilter
	}, func(v string) {
		a.scriptFilter = v
		a.Notify()
	})

	ui.Column().Key("project-scripts-section").Style(style.Gap(6)).Children(func() {
		ui.Row().Style(style.Gap(8), style.Padding(0, 4), style.Align(style.Center)).Children(func() {
			ui.Text(locales.ProjectScriptsTitle()).Style(style.FontSize(13.5), style.FontWeight(600), style.TextColor(style.Palette.Text), style.SingleLine(true))
			ui.Text(strconv.Itoa(len(p.Scripts))).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint))
			ui.Text(locales.ProjectScriptsSubtitle()).Style(style.FontSize(11.5), style.TextColor(pal.TextFaint), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
			if len(p.Scripts) > 6 {
				ui.SearchField(filterSig).
					Placeholder(locales.ProjectScriptsSearch()).
					Key("scripts-filter").
					Style(style.Height(28), style.Width(180))
			}
		})
		ui.Column().Key("project-scripts-card").Style(style.Radius(12), style.Overflow(style.Clip), style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(pal.Divider)).Children(func() {
			ui.Column().Style(style.Margin(-1, 0, 0, 0)).Children(func() {
				if len(sources) > 1 {
					ui.Row().Style(style.Gap(6), style.Padding(10, 14), style.Wrap(true), style.Align(style.Center)).Children(func() {
						pill := func(key, label string, count int, targetSrc string) {
							active := func() bool {
								a.readGeneral()
								return a.scriptSourceFilter == targetSrc
							}
							b := ui.ButtonBase().Key(key).Style(
								style.Direction(style.Horizontal), style.Gap(4), style.Padding(3, 8), style.Radius(6),
								style.Align(style.Center), style.BorderWidth(1),
								style.Background(func() style.Color {
									if active() {
										return pal.AccentSoft
									}
									return pal.Subtle
								}),
								style.BorderColor(func() style.Color {
									if active() {
										return Accent.Alpha(0.35)
									}
									return pal.Line
								}),
								style.Hover(style.Background(pal.Muted)),
								colorFade,
							).Label(label).OnClick(func() {
								a.scriptSourceFilter = targetSrc
								a.Notify()
							})
							b.Children(func() {
								ui.Text(label).Style(
									style.Font(FontMono), style.FontSize(11), style.FontWeight(500), style.SingleLine(true),
									style.TextColor(func() style.Color {
										if active() {
											return pal.AccentInk
										}
										return style.Palette.TextMuted
									}),
								)
								ui.Text(strconv.Itoa(count)).Style(style.Font(FontMono), style.FontSize(10.5), style.TextColor(pal.TextFaint), style.SingleLine(true))
							})
						}
						pill("script-src:all", locales.TabAll(), len(p.Scripts), "")
						for _, src := range sources {
							pill("script-src:"+src, src, sourceCounts[src], src)
						}
					})
				}

				computeScripts := func() ([]projects.Script, int, bool, string, string) {
					a.readGeneral()
					q := strings.ToLower(strings.TrimSpace(filterSig.Get()))
					srcFilter := a.scriptSourceFilter

					var filtered []projects.Script
					for _, sc := range p.Scripts {
						if srcFilter != "" && sc.Source != srcFilter {
							continue
						}
						if q != "" && !strings.Contains(strings.ToLower(sc.Name+" "+sc.Description+" "+sc.Command+" "+sc.Source), q) {
							continue
						}
						filtered = append(filtered, sc)
					}

					expanded := a.scriptsExpanded[p.Dir] || q != "" || srcFilter != ""
					visible := filtered
					hiddenCount := 0
					if !expanded && len(visible) > defaultVisibleScripts {
						hiddenCount = len(visible) - defaultVisibleScripts
						visible = visible[:defaultVisibleScripts]
					}
					return visible, hiddenCount, expanded, q, srcFilter
				}

				ui.Show(func() bool {
					visible, _, _, _, _ := computeScripts()
					return len(visible) == 0
				}, func() {
					cardNote(locales.NothingMatches())
				})

				type scriptChipKey struct {
					state uint8 // 0=none, 1=stopping, 2=running, 3=failed, 4=exited
					label string
				}
				type scriptActionKey struct {
					hasLogs    bool
					activeLogs bool
					running    bool
					stopping   bool
					canRun     bool
				}

				ui.For(func() []projects.Script {
					visible, _, _, _, _ := computeScripts()
					return visible
				}, func(sc projects.Script) string {
					return scriptRunKey(p.Dir, sc.Source, sc.Name)
				}, func(script projects.Script) {
					key := scriptRunKey(p.Dir, script.Source, script.Name)
					ui.Row().Key("script-row:"+key).Style(style.Gap(10), style.Padding(8, 14), style.MinHeight(50), style.Align(style.Center), style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0)).Children(func() {
						entityTile(scriptSourceIconKey(p, script), 28)
						ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
							ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
								clipped(script.Name).Style(style.MinWidth(0), style.Font(FontMono), style.FontSize(13), style.FontWeight(600))
								aiTag(script.Source, pal.Subtle, pal.TextFaint).Style(style.NoShrink(true))
								if script.Interactive {
									aiTag(locales.ProjectScriptInteractiveHint(), pal.InfoSoft, pal.InfoText).Style(style.NoShrink(true))
								}
								ui.DynamicOn(func() scriptChipKey {
									a.readGeneral()
									a.readDrawers()
									run := a.scriptRunFor(p.Dir, script)
									if run == nil {
										return scriptChipKey{}
									}
									switch {
									case run.running && run.stopping:
										return scriptChipKey{state: 1, label: locales.ProjectScriptsStopping()}
									case run.running:
										return scriptChipKey{state: 2, label: locales.ProjectScriptsRunning()}
									case run.err != nil:
										return scriptChipKey{state: 3, label: scriptRunHistoryText(run, locales.ProjectScriptsFailed())}
									default:
										return scriptChipKey{state: 4, label: scriptRunHistoryText(run, locales.ProjectScriptsExited())}
									}
								}, func(ck scriptChipKey) {
									switch ck.state {
									case 1:
										chip(style.Palette.Warning, pal.WarningSoft, pal.WarningText, ck.label)
									case 2:
										chip(style.Palette.Success, pal.SuccessSoft, pal.SuccessText, ck.label)
									case 3:
										chip(style.Palette.Danger, pal.DangerSoft, pal.DangerText, ck.label)
									case 4:
										chip(style.Palette.Success, pal.Muted, style.Palette.TextMuted, ck.label)
									}
								})
							})
							switch {
							case script.Description != "":
								el := clipped(script.Description).Style(style.FontSize(11.5), style.TextColor(style.Palette.TextMuted))
								if script.Command != "" {
									el.Tooltip(script.Description + "\n" + script.Command)
								}
							case script.Command != "":
								clipped(script.Command).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(pal.TextFaint))
							}
						})
						ui.Row().Style(style.Gap(2), style.Align(style.Center), style.Justify(style.End), style.NoShrink(true)).Children(func() {
							if a.RunScriptInTerminal != nil {
								if len(script.Argv) > 0 {
									argv := slices.Clone(script.Argv)
									dir := p.Dir
									iconButton("terminal", locales.ProjectScriptOpenTerminal()).OnClick(func() {
										a.RunScriptInTerminal(dir, argv, func(err error) {
											if err != nil {
												a.planErr = err.Error()
												a.Notify()
											}
										})
									})
								} else {
									disabledIconButton("terminal", locales.ProjectScriptOpenTerminal())
								}
							}
							ui.DynamicOn(func() scriptActionKey {
								a.readGeneral()
								a.readDrawers()
								run := a.scriptRunFor(p.Dir, script)
								hasLogs := run != nil && (run.running || len(run.logs.lines) > 0 || run.err != nil)
								return scriptActionKey{
									hasLogs:    hasLogs,
									activeLogs: hasLogs && a.scriptLogsKey == key && !a.projectLogDrawer.collapsed,
									running:    run != nil && run.running,
									stopping:   run != nil && run.running && run.stopping,
									canRun:     a.RunScript != nil,
								}
							}, func(ak scriptActionKey) {
								if ak.hasLogs {
									if ak.activeLogs {
										b := ui.ButtonBase().Key("sc-logs:"+key).Style(style.Width(rowControlHeight), style.Height(rowControlHeight), style.NoShrink(true), style.Radius(6), style.Align(style.Center), style.Justify(style.Center), style.Background(pal.AccentSoft)).Label(locales.ProjectScriptsLogs()).Tooltip(locales.ProjectScriptsCloseLogs()).
											OnClick(func() {
												a.scriptLogsKey = ""
												a.NotifyDrawers()
												a.Notify()
											})
										b.Children(func() {
											ui.Icon(Icon("scroll-text")).Style(style.Width(14), style.Height(14), style.TextColor(pal.AccentInk))
										})
									} else {
										iconButton("scroll-text", locales.ProjectScriptsLogs()).OnClick(func() {
											a.openProjectScriptLogs(key)
										})
									}
								} else {
									disabledIconButton("scroll-text", locales.ProjectScriptsLogs())
								}
								if ak.running {
									if ak.stopping {
										disabledIconButton("square", locales.ProjectScriptsStopping())
									} else {
										hoverDangerIconButton("square", locales.ProjectScriptsStop(), func() {
											if run := a.scriptRunFor(p.Dir, script); run != nil {
												a.stopScript(run)
											}
										})
									}
								} else if ak.canRun {
									iconButton("play", locales.ProjectScriptsRun()).OnClick(func() {
										a.startScript(p.Dir, script)
									})
								}
							})
						})
					})
				})

				type scriptsMoreKey struct {
					show        bool
					expanded    bool
					hiddenCount int
				}
				ui.DynamicOn(func() scriptsMoreKey {
					_, hiddenCount, expanded, q, srcFilter := computeScripts()
					show := q == "" && srcFilter == "" && (hiddenCount > 0 || expanded && len(p.Scripts) > defaultVisibleScripts)
					return scriptsMoreKey{show: show, expanded: expanded, hiddenCount: hiddenCount}
				}, func(mk scriptsMoreKey) {
					if !mk.show {
						return
					}
					ui.Row().Style(style.Padding(8, 14), style.BorderColor(pal.Line), style.BorderWidth(1, 0, 0, 0)).Children(func() {
						label := locales.ProjectScriptsShowMore(mk.hiddenCount)
						if mk.expanded {
							label = locales.ProjectScriptsShowLess()
						}
						ui.Button(label).Key("scripts-toggle:" + p.Dir).Style(style.Height(28)).OnClick(func() {
							if a.scriptsExpanded == nil {
								a.scriptsExpanded = map[string]bool{}
							}
							a.scriptsExpanded[p.Dir] = !mk.expanded
							a.Notify()
						})
					})
				})
			})
		})
	})
}

func scriptRunHistoryText(r *scriptRun, status string) string {
	var parts []string
	parts = append(parts, status)
	if !r.finishedAt.IsZero() {
		parts = append(parts, ago(r.finishedAt))
	}
	if r.duration > 0 {
		if r.duration < time.Second {
			parts = append(parts, fmt.Sprintf("%dms", r.duration.Milliseconds()))
		} else {
			parts = append(parts, fmt.Sprintf("%.1fs", r.duration.Seconds()))
		}
	}
	return strings.Join(parts, " · ")
}

func (a *App) openProjectScriptLogs(key string) {
	a.closeProjectLogs()
	a.scriptLogsKey = key
	a.projectLogDrawer.collapsed = false
	if len(a.projectTerm.tabs) > 0 {
		a.projectTerm.collapsed = true
	}
	a.NotifyDrawers()
	a.Notify()
}

// activeProjectScriptLogs returns the open scriptRun when it belongs to dir.
func (a *App) activeProjectScriptLogs(dir string) *scriptRun {
	if a.scriptLogsKey == "" {
		return nil
	}
	run := a.scriptRunByKey(a.scriptLogsKey)
	if run == nil || run.dir != dir {
		return nil
	}
	return run
}

// projectLogsDrawer renders either the active project script log or the active
// project Docker Compose log inside the unified bottom dark console drawer.
func (a *App) projectLogsDrawer(p projects.Project) {
	c := ui.Current()
	onExpand := func() {
		if len(a.projectTerm.tabs) > 0 {
			a.projectTerm.collapsed = true
		}
		a.NotifyDrawers()
	}

	type drawerIdentity struct {
		scriptKey  string
		dockerName string
	}
	ui.DynamicOn(func() drawerIdentity {
		a.readDrawers()
		a.readGeneral()
		if run := a.activeProjectScriptLogs(p.Dir); run != nil {
			return drawerIdentity{scriptKey: run.key}
		}
		if a.projectLogs != nil && a.projectLogsDir == p.Dir {
			return drawerIdentity{dockerName: a.projectLogs.name}
		}
		return drawerIdentity{}
	}, func(id drawerIdentity) {
		if id.scriptKey != "" {
			run := a.activeProjectScriptLogs(p.Dir)
			if run == nil {
				return
			}
			l := &run.logs
			l.endedNote = locales.ProjectScriptsExited()
			rows := l.matches()
			if l.match >= len(rows) {
				l.match = 0
			}
			dot := logTextMuted
			switch {
			case run.running:
				dot = logStatusGreen
			case run.err != nil:
				dot = logStatusRed
			}
			a.renderLogDrawer(&a.projectLogDrawer, logDrawerConfig{
				drawerKey:  "project-script-logs:" + run.key,
				title:      run.script.Name,
				subtitle:   run.script.Command,
				statusDot:  dot,
				closeLabel: locales.ProjectScriptsCloseLogs(),
				log:        l,
				exportName: run.script.Name,
				statusChip: func() {
					type logStatusKey struct {
						state uint8 // 0=stopping, 1=running, 2=failed, 3=exited
						port  string
					}
					ui.DynamicOn(func() logStatusKey {
						a.readDrawers()
						a.readGeneral()
						sum := a.summarizeScriptListeners(a.scriptListeners(run, a.portRows()))
						var st uint8 = 3
						switch {
						case run.running && run.stopping:
							st = 0
						case run.running:
							st = 1
						case run.err != nil:
							st = 2
						}
						return logStatusKey{state: st, port: sum.firstPort}
					}, func(k logStatusKey) {
						switch k.state {
						case 0:
							logDarkChip(style.Hex("#FBBF24"), style.Hex("#FBBF24").Alpha(0.16), style.Hex("#FBBF24"), locales.ProjectScriptsStopping())
						case 1:
							logDarkChip(logStatusGreen, style.Hex("#4ADE80").Alpha(0.16), logStatusGreen, locales.ProjectScriptsRunning())
						case 2:
							logDarkChip(logStatusRed, logErrorChipBg, logStatusRed, locales.ProjectScriptsFailed())
						default:
							logDarkChip(logTextFaint, logInputBg, logTextMuted, locales.ProjectScriptsExited())
						}
						if k.port != "" {
							logDarkTag(":"+k.port, logAccentChipBg, logTextFg)
						}
					})
				},
				extraActions: func() {
					type logActionKey struct {
						running bool
						httpURL string
						canRun  bool
					}
					ui.DynamicOn(func() logActionKey {
						a.readDrawers()
						a.readGeneral()
						httpURL := ""
						if run.running {
							sum := a.summarizeScriptListeners(a.scriptListeners(run, a.portRows()))
							if sum.firstHTTPPort != "" {
								httpURL = listenerURLFor(sum.firstHTTPPort, sum.firstHTTPAddrs)
							}
						}
						return logActionKey{
							running: run.running,
							httpURL: httpURL,
							canRun:  a.RunScript != nil,
						}
					}, func(k logActionKey) {
						if k.running && k.httpURL != "" {
							termIconBtn("logs-open-url:"+run.key, "external-link", locales.PortsOpenBrowser(), logTextMuted, func() {
								c.OpenURL(k.httpURL)
							})
						}
						if k.running {
							termIconBtn("logs-restart:"+run.key, "refresh-cw", locales.ProjectScriptsRestart(), logTextMuted, func() {
								a.restartScript(run)
							})
							termIconBtn("logs-stop:"+run.key, "square", locales.ProjectScriptsStop(), logStatusRed, func() {
								a.stopScript(run)
							})
						} else if k.canRun {
							termToolButton("logs-rerun:"+run.key, "play", locales.ProjectScriptsRun(), logTextFg, logBorderColor, func() {
								a.startScript(run.dir, run.script)
								a.openProjectScriptLogs(run.key)
							})
						}
					})
				},
				controls: func() {
					ui.Row().Style(style.Gap(6), style.Align(style.Center), style.Wrap(true)).Children(func() {
						logDarkTag(run.script.Source, logInputBg, logTextMuted)
						l.darkSearchControls(rows)
					})
					l.darkFilterBar()
				},
				headStrip: func() {
					ui.Row().Style(style.Gap(8), style.Padding(5, 14), style.Align(style.Center), style.Background(logInputBg), style.BorderColor(logBorderColor), style.NoShrink(true), style.BorderWidth(0, 0, 1, 0)).Children(func() {
						ui.Text(locales.ProjectScriptsLogsTitle(run.script.Name)).Style(style.FontSize(11), style.TextColor(logTextMuted), style.SingleLine(true))
						ui.Box().Style(style.Grow(1), style.MinWidth(0), style.Height(1))
						ui.Show(func() bool {
							a.readDrawers()
							return l.dropped > 0
						}, func() {
							ui.Text(locales.KubeLogsDropped()).Style(style.FontSize(11), style.TextColor(logTextFaint), style.NoShrink(true), style.SingleLine(true))
						})
						ui.Text(func() string {
							a.readDrawers()
							if l.hasActiveFilters() {
								return locales.KubeLogsFilteredCount(len(l.visibleLines()), len(l.lines))
							}
							return locales.KubeLogsLines(len(l.lines))
						}).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(logTextFaint), style.NoShrink(true), style.SingleLine(true))
					})
				},
				body: func() {
					ui.DynamicOn(func() logPanelRenderKey {
						a.readDrawers()
						return logPanelKeyOf(l)
					}, func(_ logPanelRenderKey) {
						curRows := l.matches()
						if l.match >= len(curRows) {
							l.match = 0
						}
						a.logPanel(l, curRows, locales.ProjectScriptsFailed(), nil)
					})
				},
				onExpand: onExpand,
				onClose: func() {
					a.scriptLogsKey = ""
					a.NotifyDrawers()
					a.Notify()
				},
			})
			return
		}

		if id.dockerName != "" && a.projectLogs != nil && a.projectLogsDir == p.Dir {
			ui.Effect(func() {
				a.readDrawers()
				a.readDocker()
				ui.Untrack(func() struct{} {
					a.syncProjectLogs()
					return struct{}{}
				})
			})
			l := a.projectLogs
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
			a.renderLogDrawer(&a.projectLogDrawer, logDrawerConfig{
				drawerKey:  "project-docker-logs",
				title:      l.name,
				statusDot:  dot,
				closeLabel: locales.OpClose(),
				log:        &l.logView,
				exportName: l.name,
				controls: func() {
					ui.Row().Style(style.Gap(6), style.Align(style.Center), style.Wrap(true)).Children(func() {
						l.darkPeriodControl()
						l.darkSearchControls(rows)
					})
					l.darkFilterBar()
				},
				headStrip: func() {
					ui.Row().Style(style.Gap(8), style.Padding(5, 14), style.Align(style.Center), style.Background(logInputBg), style.BorderColor(logBorderColor), style.NoShrink(true), style.BorderWidth(0, 0, 1, 0)).Children(func() {
						ui.Text(l.name).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(logTextMuted), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
						ui.Show(func() bool {
							a.readDrawers()
							return l.dropped > 0
						}, func() {
							ui.Text(locales.KubeLogsDropped()).Style(style.FontSize(11), style.TextColor(logTextFaint), style.NoShrink(true), style.SingleLine(true))
						})
						ui.Text(func() string {
							a.readDrawers()
							if l.hasActiveFilters() {
								return locales.KubeLogsFilteredCount(len(l.visibleLines()), len(l.lines))
							}
							return locales.KubeLogsLines(len(l.lines))
						}).Style(style.Font(FontMono), style.FontSize(11), style.TextColor(logTextFaint), style.NoShrink(true), style.SingleLine(true))
					})
				},
				body: func() {
					ui.DynamicOn(func() logPanelRenderKey {
						a.readDrawers()
						return logPanelKeyOf(&l.logView)
					}, func(_ logPanelRenderKey) {
						curRows := l.matches()
						if l.match >= len(curRows) {
							l.match = 0
						}
						a.logPanel(&l.logView, curRows, locales.DockerLogsFailed(), nil)
					})
				},
				onExpand: onExpand,
				onClose:  a.closeProjectLogs,
			})
		}
	})
}

type logPanelRenderKey struct {
	revision  uint64
	lines     int
	dropped   int
	ended     bool
	endedNote string
	errMsg    string
	query     string
	regexMode bool
	levelMask uint8
	fieldKey  string
	fieldVal  string
	match     int
	times     bool
	wrap      bool
	jsonMode  bool
}

func logPanelKeyOf(l *logView) logPanelRenderKey {
	errMsg := ""
	if l.err != nil {
		errMsg = l.err.Error()
	}
	return logPanelRenderKey{
		revision:  l.revision,
		lines:     len(l.lines),
		dropped:   l.dropped,
		ended:     l.ended,
		endedNote: l.endedNote,
		errMsg:    errMsg,
		query:     l.query,
		regexMode: l.regexMode,
		levelMask: l.levelMask,
		fieldKey:  l.fieldKey,
		fieldVal:  l.fieldVal,
		match:     l.match,
		times:     l.times,
		wrap:      l.wrap,
		jsonMode:  l.jsonMode,
	}
}
