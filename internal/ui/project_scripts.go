package ui

import (
	"cmp"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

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

	spec := ops.ScriptSpec{
		Dir:    dir,
		Source: sc.Source,
		Name:   sc.Name,
		Argv:   slices.Clone(sc.Argv),
	}
	run.stop = a.RunScript(spec, func(pid int) {
		run.pid = pid
	}, func(lines []containerlog.LogLine) {
		run.logs.addLines(lines)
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
func dangerIconButton(c *ui.Context, key, icon, label string, size float32, onClick func()) {
	t := c.Theme()
	pal := Colors(t)
	b := ui.ButtonBase(c.Key(key)).Size(size, size).Radius(6).Center().Shrink(0).
		Label(label).Tooltip(label).OnClick(onClick)
	if b.Hovered() {
		b.Background(pal.DangerSoft)
	}
	iconSize := float32(12)
	if icon != "square" {
		iconSize = 14
	}
	b.Children(func() {
		ui.Icon(c, Icon(icon)).Size(iconSize, iconSize).TextColor(t.Danger)
	})
}

// subtleSquareIconButton renders a borderless ghost row icon button matching
// iconButton so every table row uses one quiet visual style.
func subtleSquareIconButton(c *ui.Context, key, icon, label string, size float32, onClick func()) {
	t := c.Theme()
	pal := Colors(t)
	b := ui.ButtonBase(c.Key(key)).Size(size, size).Radius(6).Center().Shrink(0).
		Label(label).Tooltip(label).OnClick(onClick)
	iconColor := t.TextMuted
	if b.Hovered() {
		b.Background(pal.Muted)
		iconColor = t.Text
	}
	b.Children(func() {
		ui.Icon(c, Icon(icon)).Size(14, 14).TextColor(iconColor)
	})
}

// projectRunningCard renders a compact live view of everything currently
// running in this project on the Services tab.
func (a *App) projectRunningCard(c *ui.Context, p projects.Project) {
	t := c.Theme()
	pal := Colors(t)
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
	if narrow(c) {
		portW = 76
		typeW = 82
	}

	runningRow := func(key string, name string, monoName bool, sub string, portText string, sourceFn func(), actionsFn func()) {
		ui.Row(c.Key(key)).Gap(12).Padding(9, 14).MinHeight(50).AlignItems(ui.Center).
			BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				el := clipped(c, name).FontSize(13).FontWeight(500)
				if monoName {
					el.Font(FontMono)
				}
				if sub != "" {
					clipped(c, sub).Font(FontMono).FontSize(11).TextColor(pal.TextFaint)
				}
			})
			portEl := clipped(c, cmp.Or(portText, "—")).Width(portW).Shrink(0).Font(FontMono).FontSize(11.5).TextColor(pal.MonoText)
			if portText != "" {
				tipIfTruncated(portEl, portText)
			} else {
				portEl.TextColor(pal.TextFaint)
			}
			ui.Row(c).Width(typeW).Shrink(0).Gap(4).AlignItems(ui.Center).Children(sourceFn)
			ui.Row(c).Width(actionsW).Shrink(0).Gap(slotGap).AlignItems(ui.Center).Justify(ui.End).Children(actionsFn)
		})
	}

	ui.Column(c.Key("project-running-section")).Gap(8).Children(func() {
		ui.Row(c).Gap(8).Padding(0, 2).AlignItems(ui.Center).Children(func() {
			ui.Text(c, locales.ProjectRunningTitle()).FontSize(13.5).FontWeight(600).SingleLine()
			ui.Text(c, strconv.Itoa(total)).Font(FontMono).FontSize(11).TextColor(pal.TextFaint)
			ui.Box(c).Grow(1).MinWidth(0).Height(1)
			a.portsRefreshButton(c)
		})
		ui.Column(c.Key("project-running-card")).Radius(12).Clip().Background(t.Background).BorderWidth(1).BorderColor(pal.Divider).Children(func() {
			ui.Row(c).Gap(12).Padding(9, 14).Background(t.Background).AlignItems(ui.Center).Children(func() {
				ui.Text(c, locales.KubeClusterName()).Grow(1).MinWidth(0).FontSize(11.5).FontWeight(600).TextColor(pal.TextFaint).SingleLine()
				ui.Text(c, locales.PortsColPort()).Width(portW).Shrink(0).FontSize(11.5).FontWeight(600).TextColor(pal.TextFaint).SingleLine()
				ui.Text(c, locales.ColumnSource()).Width(typeW).Shrink(0).FontSize(11.5).FontWeight(600).TextColor(pal.TextFaint).SingleLine()
				ui.Text(c, locales.SearchActions()).Width(actionsW).Shrink(0).TextAlign(ui.End).FontSize(11.5).FontWeight(600).TextColor(pal.TextFaint).SingleLine()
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
						chip(c, t.Warning, pal.WarningSoft, pal.WarningText, locales.ProjectScriptsStopping())
					case sum.kind != "":
						aiTag(c, sum.kind, pal.AccentSoft, pal.AccentInk)
					default:
						chip(c, t.Success, pal.SuccessSoft, pal.SuccessText, locales.ProjectScriptsRunning())
					}
				}, func() {
					if sum.firstHTTPPort != "" {
						u := listenerURLFor(sum.firstHTTPPort, sum.firstHTTPAddrs)
						subtleSquareIconButton(c, "run-open:"+r.key, "external-link", locales.PortsOpenBrowser(), slotSize, func() {
							c.OpenURL(u)
						})
					}
					subtleSquareIconButton(c, "run-logs:"+r.key, "scroll-text", locales.ProjectScriptsLogs(), slotSize, func() {
						a.openProjectScriptLogs(r.key)
					})
					subtleSquareIconButton(c, "run-restart:"+r.key, "refresh-cw", locales.ProjectScriptsRestart(), slotSize, func() {
						a.restartScript(r)
					})
					if hasStop {
						if r.stopping {
							disabledIconButton(c.Key("run-stop:"+r.key), "square", locales.ProjectScriptsStopping())
						} else {
							dangerIconButton(c, "run-stop:"+r.key, "square", locales.ProjectScriptsStop(), slotSize, func() {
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
						aiTag(c, info.Kind, pal.AccentSoft, pal.AccentInk)
					} else {
						ui.Text(c, "—").FontSize(11.5).TextColor(pal.TextFaint)
					}
				}, func() {
					if a.portHTTPOpenable(p.Dir, r.Port, info) {
						u := listenerURLFor(r.Port, r.Addresses)
						subtleSquareIconButton(c, "proj-ext-open:"+r.Port+":"+r.PID, "external-link", locales.PortsOpenBrowser(), slotSize, func() {
							c.OpenURL(u)
						})
					}
					if restartSc != nil {
						sc := *restartSc
						subtleSquareIconButton(c, "proj-ext-restart:"+r.Port+":"+r.PID, "refresh-cw", locales.ProjectScriptsRestart(), slotSize, func() {
							a.RestartProcessFromTray(r.DatabaseListener, p.Dir, sc, a.RefreshPortsNow)
						})
					}
					if hasStop {
						if stoppable {
							dangerIconButton(c, "proj-ext-stop:"+r.Port+":"+r.PID, "square", locales.PortsStop(), slotSize, func() {
								a.Propose(plan)
							})
						} else {
							disabledIconButton(c.Key("proj-ext-stop:"+r.Port+":"+r.PID), "square", locales.PortsStop())
						}
					}
				})
			}

			for i, ct := range composeCts {
				container := ct
				firstHTTP := ctHTTP[i]
				runningRow("ct-row:"+container.ID, container.Name, false, container.Image, strings.Join(ctPorts[i], ", "), func() {
					aiTag(c, "Docker", pal.InfoSoft, pal.InfoText)
				}, func() {
					if firstHTTP != "" {
						u := listenerURL(firstHTTP)
						subtleSquareIconButton(c, "proj-ct-open:"+container.ID, "external-link", locales.PortsOpenBrowser(), slotSize, func() {
							c.OpenURL(u)
						})
					}
					if canDockerOpen {
						subtleSquareIconButton(c, "proj-ct-docker:"+container.ID, "container", locales.OpenInDocker(), slotSize, func() {
							a.openDockerContainer(container.ID, container.Name)
						})
					}
					if hasStop {
						disabledIconButton(c.Key("proj-ct-stop:"+container.ID), "square", locales.PortsStop())
					}
				})
			}

			for _, fwd := range linkedForwards {
				f := fwd
				portStr := strconv.Itoa(f.target.Local)
				sub := f.target.Name + ":" + strconv.Itoa(f.target.Remote) + " · " + f.target.Context
				runningRow("fwd-row:"+portStr, "localhost:"+portStr, true, sub, ":"+portStr, func() {
					aiTag(c, "k8s", pal.WarningSoft, pal.WarningText)
				}, func() {
					if !inventory.IsNonHTTPPort(portStr) {
						u := listenerURL(portStr)
						subtleSquareIconButton(c, "proj-fwd-open:"+portStr, "external-link", locales.PortsOpenBrowser(), slotSize, func() {
							c.OpenURL(u)
						})
					}
					if hasStop {
						if f.stop != nil {
							dangerIconButton(c, "proj-fwd-stop:"+portStr, "square", locales.PortsStop(), slotSize, func() {
								f.stopping = true
								f.stop()
							})
						} else {
							disabledIconButton(c.Key("proj-fwd-stop:"+portStr), "square", locales.PortsStop())
						}
					}
				})
			}
		})
	})
}

// projectScriptsCard renders scripts parsed from package.json, Makefile,
// justfile, Taskfile.yml, mise.toml, pyproject.toml, go.mod, and Cargo.toml
// with search and compact Run / Logs controls.
func (a *App) projectScriptsCard(c *ui.Context, p projects.Project) {
	if len(p.Scripts) == 0 {
		return
	}
	if a.scriptFilterDir != p.Dir {
		a.scriptFilter = ""
		a.scriptSourceFilter = ""
		a.scriptFilterDir = p.Dir
	}
	t := c.Theme()
	pal := Colors(t)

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

	q := strings.ToLower(strings.TrimSpace(a.scriptFilter))
	var filtered []projects.Script
	for _, sc := range p.Scripts {
		if a.scriptSourceFilter != "" && sc.Source != a.scriptSourceFilter {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(sc.Name+" "+sc.Description+" "+sc.Command+" "+sc.Source), q) {
			continue
		}
		filtered = append(filtered, sc)
	}

	expanded := a.scriptsExpanded[p.Dir] || q != "" || a.scriptSourceFilter != ""
	visible := filtered
	hiddenCount := 0
	if !expanded && len(visible) > defaultVisibleScripts {
		hiddenCount = len(visible) - defaultVisibleScripts
		visible = visible[:defaultVisibleScripts]
	}

	ui.Column(c.Key("project-scripts-section")).Gap(6).Children(func() {
		ui.Row(c).Gap(8).Padding(0, 4).AlignItems(ui.Center).Children(func() {
			ui.Text(c, locales.ProjectScriptsTitle()).FontSize(13.5).FontWeight(600).TextColor(t.Text).SingleLine()
			ui.Text(c, strconv.Itoa(len(p.Scripts))).Font(FontMono).FontSize(11).TextColor(pal.TextFaint)
			ui.Text(c, locales.ProjectScriptsSubtitle()).FontSize(11.5).TextColor(pal.TextFaint).Grow(1).MinWidth(0).SingleLine()
			if len(p.Scripts) > 6 {
				ui.SearchField(c.Key("scripts-filter"), &a.scriptFilter).Placeholder(locales.ProjectScriptsSearch()).Height(28).Width(180)
			}
		})
		ui.Column(c.Key("project-scripts-card")).Radius(12).Clip().Background(t.Background).BorderWidth(1).BorderColor(pal.Divider).Children(func() {
			ui.Column(c).Margin(-1, 0, 0, 0).Children(func() {
				if len(sources) > 1 {
					ui.Row(c).Gap(6).Padding(0, 14, 10, 14).Wrap().AlignItems(ui.Center).Children(func() {
						pill := func(key, label string, count int, active bool, onClick func()) {
							b := ui.ButtonBase(c.Key(key)).Row().Gap(4).Padding(3, 8).Radius(6).AlignItems(ui.Center).
								BorderWidth(1).Label(label).OnClick(onClick)
							if active {
								b.Background(pal.AccentSoft).BorderColor(Accent.Alpha(0.35))
							} else {
								b.Background(pal.Subtle).BorderColor(pal.Line)
								if b.Hovered() {
									b.Background(pal.Muted)
								}
							}
							fg := t.TextMuted
							if active {
								fg = pal.AccentInk
							}
							b.Children(func() {
								ui.Text(c, label).Font(FontMono).FontSize(11).FontWeight(500).TextColor(fg).SingleLine()
								ui.Text(c, strconv.Itoa(count)).Font(FontMono).FontSize(10.5).TextColor(pal.TextFaint).SingleLine()
							})
						}
						pill("script-src:all", locales.TabAll(), len(p.Scripts), a.scriptSourceFilter == "", func() {
							a.scriptSourceFilter = ""
						})
						for _, src := range sources {
							s := src
							pill("script-src:"+s, s, sourceCounts[s], a.scriptSourceFilter == s, func() {
								a.scriptSourceFilter = s
							})
						}
					})
				}
				if len(visible) == 0 {
					cardNote(c, locales.NothingMatches())
					return
				}
				for _, sc := range visible {
					script := sc
					key := scriptRunKey(p.Dir, script.Source, script.Name)
					run := a.scriptRunFor(p.Dir, script)
					ui.Row(c.Key("script-row:"+key)).Gap(10).Padding(8, 14).MinHeight(50).AlignItems(ui.Center).
						BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).Children(func() {
						entityTile(c, scriptSourceIconKey(p, script), 28)
						ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
							ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
								clipped(c, script.Name).MinWidth(0).Font(FontMono).FontSize(13).FontWeight(600)
								aiTag(c, script.Source, pal.Subtle, pal.TextFaint).Shrink(0)
								if script.Interactive {
									aiTag(c, locales.ProjectScriptInteractiveHint(), pal.InfoSoft, pal.InfoText).Shrink(0)
								}
								if run != nil {
									switch {
									case run.running && run.stopping:
										chip(c, t.Warning, pal.WarningSoft, pal.WarningText, locales.ProjectScriptsStopping())
									case run.running:
										chip(c, t.Success, pal.SuccessSoft, pal.SuccessText, locales.ProjectScriptsRunning())
									case run.err != nil:
										chip(c, t.Danger, pal.DangerSoft, pal.DangerText, scriptRunHistoryText(c, run, locales.ProjectScriptsFailed()))
									default:
										chip(c, t.Success, pal.Muted, t.TextMuted, scriptRunHistoryText(c, run, locales.ProjectScriptsExited()))
									}
								}
							})
							switch {
							case script.Description != "":
								el := clipped(c, script.Description).FontSize(11.5).TextColor(t.TextMuted)
								if script.Command != "" {
									el.Tooltip(script.Description + "\n" + script.Command)
								}
							case script.Command != "":
								clipped(c, script.Command).Font(FontMono).FontSize(11).TextColor(pal.TextFaint)
							}
						})
						ui.Row(c).Gap(2).AlignItems(ui.Center).Justify(ui.End).Shrink(0).Children(func() {
							if a.RunScriptInTerminal != nil {
								if len(script.Argv) > 0 {
									argv := slices.Clone(script.Argv)
									dir := p.Dir
									iconButton(c.Key("sc-term:"+key), "terminal", locales.ProjectScriptOpenTerminal()).OnClick(func() {
										a.RunScriptInTerminal(dir, argv, func(err error) {
											if err != nil {
												a.planErr = err.Error()
											}
										})
									})
								} else {
									disabledIconButton(c.Key("sc-term:"+key), "terminal", locales.ProjectScriptOpenTerminal())
								}
							}
							hasLogs := run != nil && (run.running || len(run.logs.lines) > 0 || run.err != nil)
							if hasLogs {
								activeLogs := a.scriptLogsKey == key && !a.projectLogDrawer.collapsed
								if activeLogs {
									b := ui.ButtonBase(c.Key("sc-logs:"+key)).Size(rowControlHeight, rowControlHeight).Shrink(0).Radius(6).Center().
										Background(pal.AccentSoft).Label(locales.ProjectScriptsLogs()).Tooltip(locales.ProjectScriptsCloseLogs()).
										OnClick(func() { a.scriptLogsKey = "" })
									b.Children(func() {
										ui.Icon(c, Icon("scroll-text")).Size(14, 14).TextColor(pal.AccentInk)
									})
								} else {
									iconButton(c.Key("sc-logs:"+key), "scroll-text", locales.ProjectScriptsLogs()).OnClick(func() {
										a.openProjectScriptLogs(key)
									})
								}
							} else {
								disabledIconButton(c.Key("sc-logs:"+key), "scroll-text", locales.ProjectScriptsLogs())
							}
							if run != nil && run.running {
								if run.stopping {
									disabledIconButton(c.Key("sc-stop:"+key), "square", locales.ProjectScriptsStopping())
								} else {
									hoverDangerIconButton(c.Key("sc-stop:"+key), "square", locales.ProjectScriptsStop(), func() {
										a.stopScript(run)
									})
								}
							} else if a.RunScript != nil {
								iconButton(c.Key("sc-run:"+key), "play", locales.ProjectScriptsRun()).OnClick(func() {
									a.startScript(p.Dir, script)
								})
							}
						})
					})
				}
				if q == "" && a.scriptSourceFilter == "" && (hiddenCount > 0 || expanded && len(p.Scripts) > defaultVisibleScripts) {
					ui.Row(c).Padding(8, 14).BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).Children(func() {
						label := locales.ProjectScriptsShowMore(hiddenCount)
						if expanded {
							label = locales.ProjectScriptsShowLess()
						}
						ui.Button(c.Key("scripts-toggle:"+p.Dir), label).Height(28).OnClick(func() {
							if a.scriptsExpanded == nil {
								a.scriptsExpanded = map[string]bool{}
							}
							a.scriptsExpanded[p.Dir] = !expanded
						})
					})
				}
			})
		})
	})
}

func scriptRunHistoryText(c *ui.Context, r *scriptRun, status string) string {
	var parts []string
	parts = append(parts, status)
	if !r.finishedAt.IsZero() {
		parts = append(parts, ago(c, r.finishedAt))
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
func (a *App) projectLogsDrawer(c *ui.Context, p projects.Project) {
	onExpand := func() {
		if len(a.projectTerm.tabs) > 0 {
			a.projectTerm.collapsed = true
		}
	}
	if run := a.activeProjectScriptLogs(p.Dir); run != nil {
		l := &run.logs
		l.endedNote = locales.ProjectScriptsExited()
		rows := l.matches()
		if l.match >= len(rows) {
			l.match = 0
		}
		sum := a.summarizeScriptListeners(a.scriptListeners(run, a.portRows()))
		dot := logTextMuted
		switch {
		case run.running:
			dot = logStatusGreen
		case run.err != nil:
			dot = logStatusRed
		}
		countText := locales.KubeLogsLines(len(l.lines))
		if l.hasActiveFilters() {
			countText = locales.KubeLogsFilteredCount(len(l.visibleLines()), len(l.lines))
		}
		a.renderLogDrawer(c, &a.projectLogDrawer, logDrawerConfig{
			drawerKey:  "project-script-logs:" + run.key,
			title:      run.script.Name,
			subtitle:   run.script.Command,
			statusDot:  dot,
			closeLabel: locales.ProjectScriptsCloseLogs(),
			log:        l,
			exportName: run.script.Name,
			statusChip: func() {
				switch {
				case run.running && run.stopping:
					logDarkChip(c, ui.Hex("#FBBF24"), ui.Hex("#FBBF24").Alpha(0.16), ui.Hex("#FBBF24"), locales.ProjectScriptsStopping())
				case run.running:
					logDarkChip(c, logStatusGreen, ui.Hex("#4ADE80").Alpha(0.16), logStatusGreen, locales.ProjectScriptsRunning())
				case run.err != nil:
					logDarkChip(c, logStatusRed, logErrorChipBg, logStatusRed, locales.ProjectScriptsFailed())
				default:
					logDarkChip(c, logTextFaint, logInputBg, logTextMuted, locales.ProjectScriptsExited())
				}
				if sum.firstPort != "" {
					logDarkTag(c, ":"+sum.firstPort, logAccentChipBg, logTextFg)
				}
			},
			extraActions: func() {
				if run.running && sum.firstHTTPPort != "" {
					u := listenerURLFor(sum.firstHTTPPort, sum.firstHTTPAddrs)
					termIconBtn(c, "logs-open-url:"+run.key, "external-link", locales.PortsOpenBrowser(), logTextMuted, func() {
						c.OpenURL(u)
					})
				}
				if run.running {
					termIconBtn(c, "logs-restart:"+run.key, "refresh-cw", locales.ProjectScriptsRestart(), logTextMuted, func() {
						a.restartScript(run)
					})
					termIconBtn(c, "logs-stop:"+run.key, "square", locales.ProjectScriptsStop(), logStatusRed, func() {
						a.stopScript(run)
					})
				} else if a.RunScript != nil {
					termToolButton(c, "logs-rerun:"+run.key, "play", locales.ProjectScriptsRun(), logTextFg, logBorderColor, func() {
						a.startScript(run.dir, run.script)
						a.openProjectScriptLogs(run.key)
					})
				}
			},
			controls: func() {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Wrap().Children(func() {
					logDarkTag(c, run.script.Source, logInputBg, logTextMuted)
					l.darkSearchControls(c, rows)
				})
				l.darkFilterBar(c)
			},
			headStrip: func() {
				ui.Row(c).Gap(8).Padding(5, 14).AlignItems(ui.Center).Background(logInputBg).
					BorderWidth(0, 0, 1, 0).BorderColor(logBorderColor).Shrink(0).Children(func() {
					ui.Text(c, locales.ProjectScriptsLogsTitle(run.script.Name)).FontSize(11).TextColor(logTextMuted).SingleLine()
					ui.Box(c).Grow(1).MinWidth(0).Height(1)
					if l.dropped > 0 {
						ui.Text(c, locales.KubeLogsDropped()).FontSize(11).TextColor(logTextFaint).Shrink(0).SingleLine()
					}
					ui.Text(c, countText).Font(FontMono).FontSize(11).TextColor(logTextFaint).Shrink(0).SingleLine()
				})
			},
			body: func() {
				a.logPanel(c, l, rows, locales.ProjectScriptsFailed(), nil)
			},
			onExpand: onExpand,
			onClose:  func() { a.scriptLogsKey = "" },
		})
		return
	}

	if a.projectLogs != nil && a.projectLogsDir == p.Dir {
		a.syncProjectLogs()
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
		countText := locales.KubeLogsLines(len(l.lines))
		if l.hasActiveFilters() {
			countText = locales.KubeLogsFilteredCount(len(l.visibleLines()), len(l.lines))
		}
		a.renderLogDrawer(c, &a.projectLogDrawer, logDrawerConfig{
			drawerKey:  "project-docker-logs",
			title:      l.name,
			statusDot:  dot,
			closeLabel: locales.OpClose(),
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
			onExpand: onExpand,
			onClose:  a.closeProjectLogs,
		})
	}
}
