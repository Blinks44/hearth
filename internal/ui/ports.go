package ui

import (
	"cmp"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/detect"
	"github.com/Blinks44/hearth/internal/docker"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/projects"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/locales"
)

// portsPage is "Services & Ports": dev servers, containers, local databases,
// k8s port-forwards, and listening TCP ports.
const portsPage = "/system/ports"

// portRow is a row of the page: a port and the process listening at it,
// on one address or several.
type portRow struct {
	inventory.DatabaseListener
	// Addresses are the unique bind addresses observed for this port and PID.
	Addresses []string
	// Network reports that it listens beyond this computer: on all
	// addresses or one of the network's.
	Network bool
	// Project is the folder of the project it runs in; empty for none.
	Project string
}

// dockerProcesses forward ports to containers: Docker Desktop's, OrbStack's,
// Colima's, Kiri's, Podman's and WSL's.
var dockerProcesses = []string{
	"com.docker.backend", "com.docker.vpnkit", "vpnkit-bridge", "docker-proxy",
	"OrbStack Helper", "OrbStack", "limactl", "gvproxy", "wslrelay", "kiri",
	"vfkit", "krunkit", "colima", "rootlesskit", "slirp4netns", "pasta", "podman",
}

func isDockerProcess(name string) bool {
	return slices.Contains(dockerProcesses, name) || strings.HasPrefix(name, "qemu-system")
}

// nonHTTPPorts mirrors inventory.IsNonHTTPPort for common database, broker,
// SSH, and debugger/HMR/devtools ports that should not offer "Open in browser".
var nonHTTPPorts = map[string]bool{
	"22": true, "1433": true, "2345": true, "3306": true, "4206": true, "5432": true,
	"5672": true, "6379": true, "9003": true, "9092": true, "9229": true,
	"9230": true, "24678": true, "27017": true, "35729": true, "40000": true, "42069": true,
}

// serverProcesses are the programs of the database servers, by kind.
var serverProcesses = map[string]string{"postgres": "PostgreSQL", "mysqld": "MySQL", "mariadbd": "MariaDB", "redis-server": "Redis", "mongod": "MongoDB", "sqlservr": "SQL Server"}

// serverPorts are the ports the servers listen on unless set otherwise.
var serverPorts = map[string]string{"5432": "PostgreSQL", "3306": "MySQL", "6379": "Redis", "27017": "MongoDB", "1433": "SQL Server"}

// classifyPortRow extends inventory.ClassifyDevServer with project context so
// compiled Go/Rust/custom dev binaries executed from inside a known project
// directory (such as ./bin/server or ./tmp/main) are classified as dev servers,
// and generic Vite/Node/Go/Rust/PHP listeners adopt their project's framework
// label (while keeping companion Vite bundlers as "Vite" for Laravel/AdonisJS).
func (a *App) classifyPortRow(r portRow) inventory.DevServerInfo {
	info := inventory.ClassifyDevServer(r.DatabaseListener)
	if info.Role == inventory.RoleDevServer {
		if fw := a.projectFramework(r.Project); fw != "" {
			info.Kind = enrichDevServerKind(info.Kind, fw)
		}
		return info
	}
	if info.Role != inventory.RoleOther {
		return info
	}
	if !r.Own || r.Project == "" || r.Path == "" || !info.HTTPOpenable {
		return info
	}
	if isDockerProcess(r.Process) || serverProcesses[strings.TrimSuffix(r.Process, ".exe")] != "" {
		return info
	}
	if !within(filepath.ToSlash(filepath.Clean(r.Path)), filepath.ToSlash(filepath.Clean(r.Project))) {
		return info
	}
	info.Role = inventory.RoleDevServer
	if fw := a.projectFramework(r.Project); fw != "" {
		info.Kind = fw
	} else {
		info.Kind = a.projectRuntimeKind(r.Project)
	}
	return info
}

func enrichDevServerKind(kind, framework string) string {
	switch kind {
	case "Vite":
		// Vite-hosted meta-frameworks serve the app directly through Vite;
		// Laravel and AdonisJS run Vite as a companion asset bundler so keep
		// kind as "Vite" to let the backend port win primary selection.
		switch framework {
		case "SvelteKit", "TanStack Start", "Nuxt", "Astro", "Remix":
			return framework
		}
	case "Node", "Bun", "Deno":
		switch framework {
		case "Hono", "AdonisJS", "Expo", "Next.js", "Nuxt", "Rsbuild", "SvelteKit", "Astro", "TanStack Start", "Remix":
			return framework
		}
	case "Rust", "Go", "PHP":
		if framework == "Laravel" {
			return "Laravel"
		}
	}
	return kind
}

func (a *App) projectFramework(dir string) string {
	if dir == "" {
		return ""
	}
	for _, p := range a.Projects {
		if p.Dir == dir {
			return p.Framework
		}
	}
	return ""
}

func isBackendWithCompanionBundler(framework string) bool {
	return framework == "Laravel" || framework == "AdonisJS"
}

// isSuppressedCompanionBundler reports whether cls is a companion asset/HMR
// bundler (such as Vite :5173) belonging to a backend framework project whose
// app is served on a separate backend port (Laravel :8000, AdonisJS :3333).
// While the backend is compiling or starting up, Hearth hides the companion
// bundler's HTTP open URL so the user is not sent to Vite's splash/HMR page.
func (a *App) isSuppressedCompanionBundler(projectDir string, cls inventory.DevServerInfo) bool {
	if !inventory.IsCompanionBundlerKind(cls.Kind) || projectDir == "" {
		return false
	}
	fw := a.projectFramework(projectDir)
	if fw == "" {
		fw = a.projectRuntimeKind(projectDir)
	}
	return isBackendWithCompanionBundler(fw)
}

func (a *App) portHTTPOpenable(projectDir, port string, cls inventory.DevServerInfo) bool {
	return cls.HTTPOpenable && !inventory.IsNonHTTPPort(port) && !a.isSuppressedCompanionBundler(projectDir, cls)
}

var (
	projectFileKinds = map[string]string{
		"cargo.toml": "Rust", "go.mod": "Go", "artisan": "Laravel",
		"composer.json": "PHP", "pyproject.toml": "Python", "requirements.txt": "Python", "gemfile": "Ruby",
	}
	projectToolKinds = map[string]string{
		"rust": "Rust", "go": "Go", "php": "PHP", "python": "Python", "ruby": "Ruby",
	}
)

func (a *App) projectRuntimeKind(dir string) string {
	for _, p := range a.Projects {
		if p.Dir != dir {
			continue
		}
		if p.Framework != "" {
			return p.Framework
		}
		for _, f := range p.Files {
			if kind := projectFileKinds[strings.ToLower(filepath.Base(f))]; kind != "" {
				return kind
			}
		}
		for _, req := range p.Requirements {
			if kind := projectToolKinds[strings.ToLower(req.Tool)]; kind != "" {
				return kind
			}
		}
		return ""
	}
	return ""
}

// isManagedForwardListener reports whether l belongs to an active
// Hearth-managed kubectl port-forward already shown in the table.
func (a *App) isManagedForwardListener(l inventory.DatabaseListener) bool {
	proc := strings.ToLower(strings.TrimSuffix(l.Process, ".exe"))
	for _, f := range a.forwards {
		if f.ended {
			continue
		}
		if f.pod.PID > 0 && l.PID == strconv.Itoa(f.pod.PID) {
			return true
		}
		if proc == "kubectl" && strconv.Itoa(f.target.Local) == l.Port {
			return true
		}
	}
	return false
}

// portRows are the listeners of the last scan, one row for each port and
// process, by port.
func (a *App) portRows() []portRow {
	st, _ := a.Snapshot.Tool("databases")
	if st.Databases == nil {
		return nil
	}
	selfPID := strconv.Itoa(os.Getpid())
	var rows []portRow
	for _, l := range st.Databases.Listeners {
		if (l.PID != "" && l.PID == selfPID) || a.isManagedForwardListener(l) {
			continue
		}
		i := slices.IndexFunc(rows, func(r portRow) bool { return r.Port == l.Port && r.PID == l.PID })
		if i < 0 {
			rows = append(rows, portRow{DatabaseListener: l, Project: a.portProject(l.Dirs)})
			i = len(rows) - 1
		}
		if l.Address != "" && !slices.Contains(rows[i].Addresses, l.Address) {
			rows[i].Addresses = append(rows[i].Addresses, l.Address)
		}
		if !loopback(l.Address) {
			rows[i].Network = true
		}
	}
	slices.SortStableFunc(rows, func(x, y portRow) int {
		px, _ := strconv.Atoi(x.Port)
		py, _ := strconv.Atoi(y.Port)
		return cmp.Compare(px, py)
	})
	return rows
}

func portBindAddress(addrs []string) string {
	switch len(addrs) {
	case 0:
		return "—"
	case 1:
		return addrs[0]
	case 2:
		return addrs[0] + ", " + addrs[1]
	default:
		return addrs[0] + " +" + strconv.Itoa(len(addrs)-1)
	}
}

// loopback reports an address only this computer reaches.
func loopback(address string) bool {
	address = strings.Trim(address, "[]")
	address, _, _ = strings.Cut(address, "%") // 127.0.0.53%lo
	return strings.HasPrefix(address, "127.") || address == "::1" || address == "localhost"
}

// portProject is the folder of the project dirs are in, the innermost.
func (a *App) portProject(dirs []string) string {
	found := ""
	for _, p := range a.Projects {
		for _, d := range dirs {
			if within(filepath.ToSlash(d), filepath.ToSlash(p.Dir)) && len(p.Dir) > len(found) {
				found = p.Dir
			}
		}
	}
	return found
}

// portService is the running service of a database server that listens at
// r: a server's process, or one this user cannot see, on its kind's port.
func (a *App) portService(r portRow) (inventory.Database, bool) {
	kind := serverPorts[r.Port]
	if r.Process != "" {
		kind = serverProcesses[strings.TrimSuffix(r.Process, ".exe")]
		if kind == "MariaDB" || kind == "MySQL" {
			kind = cmp.Or(serverPorts[r.Port], kind)
		}
	}
	if kind == "" {
		return inventory.Database{}, false
	}
	var found []inventory.Database
	for _, db := range inventory.DatabaseServers(a.Snapshot) {
		same := db.Kind == kind || kind == "MySQL" && db.Kind == "MariaDB"
		if same && db.Source != "docker" && db.Service != "" && db.Status == "running" {
			found = append(found, db)
		}
	}
	if len(found) != 1 {
		return inventory.Database{}, false
	}
	return found[0], true
}

// portContainer is the running Docker container publishing port; false for none.
func (a *App) portContainer(port string) (inventory.DockerPortContainer, bool) {
	var r portRow
	r.Port = port
	return a.portContainerFor(r)
}

func (a *App) portContainerFor(r portRow) (inventory.DockerPortContainer, bool) {
	if st, ok := a.Snapshot.Tool("docker"); ok && st.Docker != nil {
		for _, ct := range st.Docker.PortContainers {
			if (ct.Status == "" || ct.Status == "running") && containerMatchesPort(ct, r) {
				return ct, true
			}
		}
		if !st.Docker.PortContainersFresh {
			for _, db := range st.Docker.Databases {
				if db.Status == "running" && slices.Contains(db.Ports, r.Port) {
					return inventory.DockerPortContainer{
						ID:     db.ContainerID,
						Name:   db.Name,
						Image:  db.Version,
						Status: db.Status,
						Ports:  db.Ports,
					}, true
				}
			}
		}
	}
	return inventory.DockerPortContainer{}, false
}

func containerMatchesPort(ct inventory.DockerPortContainer, r portRow) bool {
	if r.Process != "" && !isDockerProcess(r.Process) && r.Process != "ssh" {
		return false
	}
	if len(ct.Bindings) == 0 {
		return slices.Contains(ct.Ports, r.Port)
	}
	addrs := r.Addresses
	if len(addrs) == 0 && r.Address != "" {
		addrs = []string{r.Address}
	}
	for _, b := range ct.Bindings {
		if b.HostPort != r.Port {
			continue
		}
		if len(addrs) == 0 {
			return true
		}
		if bindingMatchesAddresses(b.HostIP, addrs) {
			return true
		}
	}
	return false
}

func isWildcardIP(ip string) bool {
	return ip == "" || ip == "0.0.0.0" || ip == "::" || ip == "*"
}

func bindingMatchesAddresses(hostIP string, addrs []string) bool {
	if isWildcardIP(hostIP) {
		return true
	}
	for _, addr := range addrs {
		if addr == hostIP || isWildcardIP(addr) {
			return true
		}
	}
	return false
}

// portAbout says who listens at r, and the plan that stops it, if Hearth
// can.
func (a *App) portAbout(r portRow) (about string, plan ops.Plan, ok bool) {
	if ct, found := a.portContainerFor(r); found {
		return locales.PortsContainer(ct.Name), ops.Plan{}, false
	}
	if isDockerProcess(r.Process) {
		return locales.PortsDocker(), ops.Plan{}, false
	}
	if db, found := a.portService(r); found {
		plan, ok = ops.ServicePlan(ops.ServiceStop, db, a.detect("databases"))
		return locales.PortsService(db.Service), plan, ok
	}
	if r.PID == "" {
		return locales.PortsOther(), ops.Plan{}, false
	}
	if r.Process == "" { // Windows names the PID but not whose it is
		return locales.PortsPID(r.PID) + " · " + locales.PortsOther(), ops.Plan{}, false
	}
	parts := []string{locales.PortsPID(r.PID)}
	switch {
	case r.Process == "ControlCenter" && (r.Port == "5000" || r.Port == "7000"):
		parts = append(parts, locales.PortsAirPlay())
	case r.Path != "" && ops.SystemProgram(r.Path):
		parts = append(parts, locales.PortsSystem())
	case r.Project != "":
		parts = append(parts, filepath.Base(r.Project))
	case !r.Own:
		parts = append(parts, locales.PortsNotYours())
	case len(r.Dirs) > 0:
		parts = append(parts, tilde(r.Dirs[0], a.Home))
	}
	plan, ok = ops.ProcessPlan(r.DatabaseListener, a.detect("databases"))
	return strings.Join(parts, " · "), plan, ok
}

func (a *App) refreshPortsNow() {
	if a.RefreshPorts == nil || a.Snapshot == nil {
		return
	}
	if a.portsRefreshing {
		a.portsRefreshPending = true
		return
	}
	a.portsRefreshing = true
	a.portsRefreshSeq++
	seq := a.portsRefreshSeq
	a.RefreshPorts(func(res detect.PortsSnapshot) {
		if a.portsRefreshSeq != seq {
			return
		}
		a.portsRefreshing = false
		a.applyPortsRefresh(res)
		if a.portsRefreshPending {
			a.portsRefreshPending = false
			a.refreshPortsNow()
		}
	})
}

func (a *App) applyPortsRefresh(res detect.PortsSnapshot) {
	if a.Snapshot == nil {
		return
	}
	a.portsLastRefresh = time.Now()
	a.patchSnapshot(func(next *inventory.Snapshot) {
		next.Tools = slices.Clone(next.Tools)
		updatedDB := false
		for i := range next.Tools {
			switch next.Tools[i].Tool {
			case "databases":
				var db inventory.DatabaseState
				if next.Tools[i].Databases != nil {
					db = *next.Tools[i].Databases
					db.Servers = slices.Clone(db.Servers)
				}
				db.Listeners = slices.Clone(res.Listeners)
				db.Warnings = mergeListenerWarnings(db.Warnings, res.Warnings)
				inventory.ReconcileLiveDatabaseListeners(&db, len(res.Warnings) == 0)
				next.Tools[i].Databases = &db
				updatedDB = true
			case "docker":
				if next.Tools[i].Docker != nil && (res.DockerSelected == "" || res.DockerSelected == next.Tools[i].Docker.Selected) {
					d := *next.Tools[i].Docker
					if res.HasDocker {
						d.PortContainers = slices.Clone(res.Containers)
						if res.HasCompose {
							d.ComposeContainers = slices.Clone(res.ComposeContainers)
						}
					} else {
						d.PortContainers = nil
					}
					d.PortContainersFresh = true
					next.Tools[i].Docker = &d
				}
			}
		}
		if !updatedDB {
			next.Tools = append(next.Tools, inventory.ToolState{
				Tool: "databases",
				Databases: &inventory.DatabaseState{
					Listeners: slices.Clone(res.Listeners),
					Warnings:  slices.Clone(res.Warnings),
				},
			})
		}
	})
}

func mergeListenerWarnings(existing, fresh []string) []string {
	var out []string
	for _, w := range existing {
		if w != "lsof" && w != "ss" && w != "netstat" && !slices.Contains(out, w) {
			out = append(out, w)
		}
	}
	for _, w := range fresh {
		if !slices.Contains(out, w) {
			out = append(out, w)
		}
	}
	return out
}

func (a *App) portsRefreshButton(c *ui.Context) {
	label := locales.PortsRefresh()
	if a.portsRefreshing {
		label = locales.PortsRefreshing()
	}
	headerRefreshButton(c, "ports-refresh", label, a.portsRefreshing, a.RefreshPorts == nil || a.Snapshot == nil, a.refreshPortsNow)
}

func (a *App) portsAutoToggle(c *ui.Context) {
	text := locales.PortsAutoRefresh()
	tip := locales.PortsPauseAuto()
	if a.portsPaused {
		text = locales.PortsAutoPaused()
		tip = locales.PortsResumeAuto()
	}
	headerPollingToggle(c, "ports-pause-toggle", a.portsPaused, text, tip, tip, func() {
		a.portsPaused = !a.portsPaused
	})
}

func (a *App) isPortDocker(r portRow) bool {
	if _, ok := a.portContainerFor(r); ok {
		return true
	}
	return isDockerProcess(r.Process)
}

func (a *App) isPortDatabase(r portRow) bool {
	if _, ok := a.portService(r); ok {
		return true
	}
	return serverProcesses[strings.TrimSuffix(r.Process, ".exe")] != ""
}

func (a *App) activeForwards() []*portForward {
	var out []*portForward
	for _, f := range a.forwards {
		if !f.ended {
			out = append(out, f)
		}
	}
	return out
}

func (a *App) planDockerPortStop(target docker.Target, ct inventory.DockerPortContainer) {
	if a.BuildPlan == nil || a.op.running() || a.portsBusy {
		return
	}
	a.portsBusy = true
	a.portsErr = ""
	item := docker.Container{ID: ct.ID, Name: ct.Name}
	item.State.Status = "running"
	a.BuildPlan(func(env sysenv.Env, _ ops.Terminal) (ops.Plan, error) {
		return ops.PlanDockerContainers(target, env, []docker.Container{item}, ops.DockerStop)
	}, func(p ops.Plan, err error) {
		a.portsBusy = false
		if err != nil {
			a.portsErr = err.Error()
			return
		}
		if a.router.Path() != portsPage || a.op.running() {
			return
		}
		a.RunDirect(p, a.RefreshPortsNow)
	})
}

func (a *App) portsProjectOptions(rows []portRow) (dirs []string, labels []string) {
	add := func(d string) {
		if d != "" && !slices.Contains(dirs, d) {
			dirs = append(dirs, d)
		}
	}
	for _, p := range a.Projects {
		add(p.Dir)
	}
	for _, r := range rows {
		add(r.Project)
		if mr := a.scriptRunForListener(r.DatabaseListener); mr != nil {
			add(mr.dir)
		}
	}
	if len(dirs) == 0 {
		return nil, nil
	}
	names := projectDisplayNames(dirs, a.Home)
	labels = make([]string, 0, len(names)+1)
	labels = append(labels, locales.TabAll())
	labels = append(labels, names...)
	return dirs, labels
}

func (a *App) portsView(c *ui.Context, p page) {
	ui.Column(c).Fill().Children(func() {
		rows := a.portRows()
		forwards := a.activeForwards()
		devCount, dockerCount, dbCount := 0, 0, 0
		var totalCPU float64
		var totalMem int64
		seenPID := make(map[string]struct{}, len(rows))
		for _, r := range rows {
			if r.PID == "" {
				totalCPU += r.CPUPercent
				totalMem += r.MemoryBytes
			} else if _, dup := seenPID[r.PID]; !dup {
				seenPID[r.PID] = struct{}{}
				totalCPU += r.CPUPercent
				totalMem += r.MemoryBytes
			}
			switch {
			case a.isPortDocker(r):
				dockerCount++
			case a.isPortDatabase(r):
				dbCount++
			case a.classifyPortRow(r).Role == inventory.RoleDevServer || a.scriptRunForListener(r.DatabaseListener) != nil:
				devCount++
			}
		}
		totalCount := len(rows) + len(forwards)

		sub := p.subtitle()
		if len(rows) > 0 {
			loadVal := locales.PortsCpuPercent(formatDecimal(totalCPU, 1))
			loadMem := locales.PortsStatLoadRAM("0 " + locales.UnitMb())
			if totalMem > 0 {
				loadMem = locales.PortsStatLoadRAM(formatBytes(totalMem))
			}
			sub += " · " + loadVal + " · " + loadMem
		}

		a.headerWith(c, p.title(), sub, headerExtras{
			before: func() {
				a.portsAutoToggle(c)
			},
			after: func() {
				a.portsRefreshButton(c)
			},
			help: func() {
				helpSection(c, locales.PortsQuickTitle(), "", true, func() {
					helpRow(c, locales.PortsQuickActions(), locales.PortsQuickActionsBody(), true)
					helpRow(c, locales.PortsQuickProtect(), locales.PortsQuickProtectBody(), false)
					helpRow(c, portsQuickTray(), portsQuickTrayBody(), false)
				})
			},
		})

		projDirs, projLabels := a.portsProjectOptions(rows)
		if a.portsProjectFilter != "" && !slices.Contains(projDirs, a.portsProjectFilter) {
			a.portsProjectFilter = ""
		}

		bindOptions := []string{
			locales.TabAll(),
			locales.PortsBindLocal(),
			locales.PortsBindNetwork(),
		}
		bindSelected := bindOptions[0]
		if a.portsBindFilter >= 0 && a.portsBindFilter < len(bindOptions) {
			bindSelected = bindOptions[a.portsBindFilter]
		}

		ui.Scroll(c).Grow(1).Children(func() {
			ui.Column(c).Gap(18).Padding(22, 28, 24, 28).Children(func() {
				if a.portsErr != "" {
					warningRow(c, a.portsErr)
				}

				toolbar := ui.Row(c).Gap(8).AlignItems(ui.Center)
				if narrow(c) {
					toolbar.Wrap()
				}
				toolbar.Children(func() {
					segments(c, "ports-tabs", &a.portsTab, []segment{
						{locales.TabAll(), strconv.Itoa(totalCount)},
						{locales.PortsTabDevServers(), strconv.Itoa(devCount)},
						{"Docker", strconv.Itoa(dockerCount)},
						{locales.PortsTabDatabases(), strconv.Itoa(dbCount)},
						{locales.PortsTabK8s(), strconv.Itoa(len(forwards))},
					})
					ui.Box(c).Grow(1).Height(1)
					if len(projDirs) > 0 {
						projSelected := projLabels[0]
						if idx := slices.Index(projDirs, a.portsProjectFilter); idx >= 0 {
							projSelected = projLabels[idx+1]
						}
						styledSelectPrefixed(c.Key("ports-project-filter"), locales.PortsFilterProjectLabel(), &projSelected, projLabels).
							Height(controlHeight).Width(154).OnChange(func() {
							if idx := slices.Index(projLabels, projSelected); idx > 0 {
								a.portsProjectFilter = projDirs[idx-1]
							} else {
								a.portsProjectFilter = ""
							}
						})
					}
					styledSelectPrefixed(c.Key("ports-bind-filter"), locales.PortsFilterBindLabel(), &bindSelected, bindOptions).
						Height(controlHeight).Width(150).OnChange(func() {
						if idx := slices.Index(bindOptions, bindSelected); idx >= 0 {
							a.portsBindFilter = idx
						} else {
							a.portsBindFilter = 0
						}
					})
					ui.SearchField(c.Key("ports-filter"), &a.portsFilter).Bind(&a.filterField).Placeholder(locales.PortsFilter()).Height(controlHeight).Width(185)
				})

				ui.Column(c).Gap(12).Children(func() {
					if a.Snapshot == nil {
						toolNote(c, locales.CleanupWaiting())
						return
					}
					if st, _ := a.Snapshot.Tool("databases"); st.Databases != nil && len(st.Databases.Warnings) > 0 && totalCount == 0 {
						warningRow(c, locales.DatabaseProbeFailed(strings.Join(st.Databases.Warnings, ", ")))
					}
					a.portsTable(c, rows, forwards)
				})
			})
		})
	})
}

func formatPortCPU(cpu float64, memBytes int64) string {
	if cpu >= 0.05 || (memBytes > 0 && cpu >= 0) {
		return formatDecimal(cpu, 1) + "%"
	}
	return "—"
}

func formatPortMem(memBytes int64) string {
	if memBytes > 0 {
		return formatBytes(memBytes)
	}
	return "—"
}

// portsTable renders the unified Services & Ports table and optional side-by-side
// Process Inspector drawer matching Sketch frame 178.
func (a *App) portsTable(c *ui.Context, rows []portRow, forwards []*portForward) {
	t := c.Theme()
	pal := Colors(t)
	filter := strings.ToLower(strings.TrimSpace(a.portsFilter))
	isNarrow := narrow(c)
	target, hasDockerTarget := a.selectedDockerTarget()

	var visibleRows []portTableItem
	var visibleForwards []*portForward
	maxContext := 0
	hasStop := false

	for _, r := range rows {
		ct, hasContainer := a.portContainerFor(r)
		dbSvc, hasDB := a.portService(r)
		info := a.classifyPortRow(r)
		managedRun := a.scriptRunForListener(r.DatabaseListener)
		isDocker := hasContainer || isDockerProcess(r.Process)
		isDB := !isDocker && (hasDB || serverProcesses[strings.TrimSuffix(r.Process, ".exe")] != "")
		isDev := !isDocker && !isDB && (info.Role == inventory.RoleDevServer || managedRun != nil)

		switch a.portsTab {
		case 1:
			if !isDev {
				continue
			}
		case 2:
			if !isDocker {
				continue
			}
		case 3:
			if !isDB {
				continue
			}
		case 4:
			continue // k8s tab shows port-forwards below
		}

		if a.portsBindFilter == 1 && r.Network {
			continue
		}
		if a.portsBindFilter == 2 && !r.Network {
			continue
		}
		if a.portsProjectFilter != "" {
			projMatch := r.Project == a.portsProjectFilter || (managedRun != nil && managedRun.dir == a.portsProjectFilter)
			if !projMatch {
				continue
			}
		}

		about, plan, stoppable := a.portAbout(r)
		canDocker := hasContainer && a.canOpenDockerContainer()
		canStopDocker := hasContainer && hasDockerTarget && docker.ContainerID(ct.ID) && a.BuildPlan != nil && !a.op.running() && !a.portsBusy
		addrsFull := strings.Join(r.Addresses, ", ")
		searchBlob := strings.ToLower(r.Port + " " + r.Process + " " + info.Kind + " " + about + " " + addrsFull + " " + ct.Name + " " + ct.Image + " " + dbSvc.Kind + " " + dbSvc.Service)
		if managedRun != nil {
			searchBlob += " " + strings.ToLower(managedRun.script.Name+" "+filepath.Base(managedRun.dir))
		}
		if filter != "" && !strings.Contains(searchBlob, filter) {
			continue
		}

		port := r.Port
		httpURL := listenerURLFor(port, r.Addresses)
		httpOpenable := a.portHTTPOpenable(r.Project, port, info)
		canOpenHTTP := !isNarrow && httpOpenable && (r.Own || isDocker || managedRun != nil)
		canOpenProj := !isNarrow && managedRun == nil && r.Project != ""

		var tagText string
		var tagBg, tagFg ui.Color
		title := cmp.Or(r.Process, "—")
		switch {
		case isDocker:
			tagText, tagBg, tagFg = "Docker", pal.InfoSoft, pal.InfoText
			if hasContainer && ct.Name != "" {
				title = strings.TrimPrefix(ct.Name, "/")
			}
		case isDB:
			tagText, tagBg, tagFg = locales.PortsDbTag(), pal.SuccessSoft, pal.SuccessText
			if hasDB && dbSvc.Kind != "" {
				title = dbSvc.Kind
				if dbSvc.Version != "" {
					major, _, _ := strings.Cut(dbSvc.Version, ".")
					if major != "" {
						title += " " + major
					}
				}
			} else if kind := serverProcesses[strings.TrimSuffix(r.Process, ".exe")]; kind != "" {
				title = kind
			}
		case isDev:
			tagText, tagBg, tagFg = cmp.Or(info.Kind, locales.PortsTagDev()), pal.AccentSoft, pal.AccentInk
			if managedRun != nil {
				title = filepath.Base(managedRun.dir)
				if managedRun.script.Name != "" && !strings.EqualFold(managedRun.script.Name, "dev") {
					title += " · " + managedRun.script.Name
				}
			} else if r.Project != "" {
				title = filepath.Base(r.Project)
			}
		}

		bindStr := portBindAddress(r.Addresses)
		sub := about
		if bindStr != "" && bindStr != "—" && !strings.Contains(sub, bindStr) {
			sub = sub + " · " + bindStr
		}

		var restartSc *projects.Script
		if managedRun == nil && isDev && stoppable && r.Project != "" {
			if sc, ok := a.externalRestartScript(r.Project, r.DatabaseListener); ok {
				scCopy := sc
				restartSc = &scCopy
			}
		}

		ctxCount := 0
		if canOpenHTTP {
			ctxCount++
		}
		if canDocker {
			ctxCount++
		}
		if canOpenProj {
			ctxCount++
		}
		if !isNarrow && managedRun != nil {
			ctxCount += 2 // Logs + Restart
		} else if !isNarrow && restartSc != nil {
			ctxCount++ // Restart
		}
		if ctxCount > maxContext {
			maxContext = ctxCount
		}
		if managedRun != nil || canStopDocker || stoppable {
			hasStop = true
		}

		visibleRows = append(visibleRows, portTableItem{
			row:           r,
			ct:            ct,
			hasContainer:  hasContainer,
			managedRun:    managedRun,
			restartScript: restartSc,
			about:         about,
			plan:          plan,
			stoppable:     stoppable,
			directStop:    isDev || hasDB,
			canDocker:     canDocker,
			canStopDocker: canStopDocker,
			canOpenHTTP:   canOpenHTTP,
			httpOpenable:  httpOpenable,
			canOpenProj:   canOpenProj,
			addrsFull:     addrsFull,
			tagText:       tagText,
			tagBg:         tagBg,
			tagFg:         tagFg,
			title:         title,
			sub:           sub,
			httpURL:       httpURL,
		})
	}

	if (a.portsTab == 0 || a.portsTab == 4) && a.portsBindFilter != 2 && a.portsProjectFilter == "" {
		for _, fwd := range forwards {
			portStr := strconv.Itoa(fwd.target.Local)
			title := fwd.target.Name
			if fwd.target.Context != "" {
				title = fwd.target.Context + " · " + fwd.target.Name
			}
			sub := "kubectl port-forward → :" + strconv.Itoa(fwd.target.Remote)
			if filter != "" && !strings.Contains(strings.ToLower(portStr+" k8s "+title+" "+sub), filter) {
				continue
			}
			visibleForwards = append(visibleForwards, fwd)
			if !fwd.stopping {
				fwdCtx := 0
				if !inventory.IsNonHTTPPort(portStr) {
					fwdCtx++
				}
				if !isNarrow {
					fwdCtx++ // Logs
				}
				if fwdCtx > maxContext {
					maxContext = fwdCtx
				}
				if fwd.stop != nil {
					hasStop = true
				}
			}
		}
	}

	var selectedItem *portTableItem
	var selectedFwd *portForward
	if a.portsSelectedKey != "" {
		for i := range visibleRows {
			if portItemKey(visibleRows[i].row) == a.portsSelectedKey {
				selectedItem = &visibleRows[i]
				break
			}
		}
		if selectedItem == nil {
			for _, f := range visibleForwards {
				if forwardItemKey(f) == a.portsSelectedKey {
					selectedFwd = f
					break
				}
			}
		}
	}
	hasInspector := selectedItem != nil || selectedFwd != nil
	showMetricsCols := !isNarrow && !hasInspector
	showTypeCol := !hasInspector

	const slotSize float32 = rowControlHeight
	const slotGap float32 = 2
	slotSlots := 1 + maxContext // ellipsis + contextual icons
	if hasStop {
		slotSlots++
	}
	actionsW := float32(slotSlots)*slotSize + float32(slotSlots-1)*slotGap
	if actionsW < 62 {
		actionsW = 62
	}
	shown := len(visibleRows) + len(visibleForwards)
	typeW, addrW := float32(108), float32(114)
	if isNarrow {
		typeW = 86
	}

	renderTable := func() {
		ui.Column(c).Radius(12).Clip().Background(t.Background).BorderWidth(1).BorderColor(pal.Divider).Children(func() {
			ui.Row(c).Gap(12).Padding(9, 16).Background(t.Background).BorderWidth(0, 0, 1, 0).BorderColor(pal.Line).AlignItems(ui.Center).Children(func() {
				ui.Text(c, locales.PortsColPort()).Width(60).Shrink(0).FontSize(11.5).FontWeight(600).TextColor(pal.TextFaint).SingleLine()
				ui.Text(c, locales.PortsColService()).Grow(1).MinWidth(0).FontSize(11.5).FontWeight(600).TextColor(pal.TextFaint).SingleLine()
				if showTypeCol {
					ui.Text(c, locales.PkgKind()).Width(typeW).Shrink(0).FontSize(11.5).FontWeight(600).TextColor(pal.TextFaint).SingleLine()
				}
				if showMetricsCols {
					ui.Text(c, locales.PortsColAddress()).Width(addrW).Shrink(0).FontSize(11.5).FontWeight(600).TextColor(pal.TextFaint).SingleLine()
					ui.Text(c, locales.ResourcesKpiCpu()).Width(54).Shrink(0).TextAlign(ui.End).FontSize(11.5).FontWeight(600).TextColor(pal.TextFaint).SingleLine()
					ui.Text(c, "RAM").Width(68).Margin(0, 8, 0, 0).Shrink(0).TextAlign(ui.End).FontSize(11.5).FontWeight(600).TextColor(pal.TextFaint).SingleLine()
				}
				ui.Text(c, locales.SearchActions()).Width(actionsW).Shrink(0).TextAlign(ui.End).FontSize(11.5).FontWeight(600).TextColor(pal.TextFaint).SingleLine()
			})

			for _, item := range visibleRows {
				it := item
				r := it.row
				port := r.Port
				portNum, _ := strconv.Atoi(port)
				domURL, domHost, hasDom := a.LocalDomainForPort(portNum, r.Project)
				activeTun := a.TunnelForPort(portNum)
				openURL := it.httpURL
				if hasDom && a.LocalProxyStatus.Running {
					openURL = domURL
				}
				itemKey := portItemKey(r)
				selected := a.portsSelectedKey == itemKey
				hostAddr := "localhost:" + port
				cpuStr := formatPortCPU(r.CPUPercent, r.MemoryBytes)
				memStr := formatPortMem(r.MemoryBytes)
				bindStr := portBindAddress(r.Addresses)
				bindTip := bindStr
				if len(r.Addresses) > 2 && it.addrsFull != "" {
					bindTip = it.addrsFull
				}

				rowEl := ui.Row(c.Key(itemKey)).Gap(12).Padding(8, 16).MinHeight(50).AlignItems(ui.Center).
					BorderWidth(0, 0, 1, 0).BorderColor(pal.Line)
				if selected {
					rowEl.Background(pal.AccentSoft)
				}
				rowEl.Children(func() {
					ui.ButtonBase(c.Key("port-select")).Grow(1).MinWidth(0).Gap(12).AlignItems(ui.Center).Justify(ui.Start).
						Label(":" + port + " " + it.title).OnClick(func() {
						a.portsSelectedKey = itemKey
					}).Children(func() {
						ui.Text(c, ":"+port).Font(FontMono).FontSize(13).Width(60).Shrink(0).SingleLine()

						ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
							clippedTip(c, it.title, "", 13, 500).MinWidth(0)
							sub := it.about
							subTip := it.about
							if !showMetricsCols {
								sub = it.sub
								if len(r.Addresses) > 2 && it.addrsFull != "" {
									subTip = it.about + " · " + it.addrsFull
								} else {
									subTip = it.sub
								}
							}
							if hasDom {
								if sub != "" {
									sub = domHost + " · " + sub
								} else {
									sub = domHost
								}
								subTip = domURL + " · " + subTip
							}
							clipped(c, sub).FontSize(11).TextColor(pal.TextFaint).Tooltip(subTip)
						})

						if showTypeCol {
							ui.Row(c).Width(typeW).Shrink(0).Gap(4).Wrap().AlignItems(ui.Center).Children(func() {
								hasTag := false
								if it.tagText != "" {
									aiTag(c, it.tagText, it.tagBg, it.tagFg).Shrink(0)
									hasTag = true
								}
								if it.managedRun != nil {
									aiTag(c, locales.PortsManagedByHearth(), pal.SuccessSoft, pal.SuccessText).Shrink(0)
									hasTag = true
								}
								if activeTun != nil {
									aiTag(c, locales.TunnelPublicBadge(), pal.WarningSoft, pal.WarningText).Shrink(0)
									hasTag = true
								}
								if !hasTag {
									ui.Text(c, "—").FontSize(11).TextColor(pal.TextFaint).SingleLine()
								}
							})
						}

						if showMetricsCols {
							ui.Column(c).Width(addrW).Shrink(0).Gap(2).Children(func() {
								if r.Network {
									ui.Row(c).AlignItems(ui.Center).Children(func() {
										chip(c, pal.Info, pal.InfoSoft, pal.InfoText, locales.PortsNetworkChip()).Shrink(0)
									})
								}
								clipped(c, bindStr).Font(FontMono).FontSize(11).TextColor(pal.TextFaint).Tooltip(bindTip)
							})
						}
					})

					if showMetricsCols {
						ui.Text(c, cpuStr).Width(54).Shrink(0).TextAlign(ui.End).Font(FontMono).FontSize(11.5).TextColor(pal.TextFaint).SingleLine()
						ui.Text(c, memStr).Width(68).Margin(0, 8, 0, 0).Shrink(0).TextAlign(ui.End).Font(FontMono).FontSize(11.5).TextColor(pal.TextFaint).SingleLine()
					}

					ui.Row(c).Width(actionsW).Shrink(0).Gap(slotGap).AlignItems(ui.Center).Justify(ui.End).Children(func() {
						if it.canOpenHTTP {
							subtleSquareIconButton(c, "port-open", "external-link", locales.PortsOpenBrowser(), slotSize, func() {
								c.OpenURL(openURL)
							})
						}
						if it.canDocker {
							subtleSquareIconButton(c, "port-docker", "container", locales.OpenInDocker(), slotSize, func() {
								a.openDockerContainer(it.ct.ID, it.ct.Name)
							})
						}
						if it.canOpenProj {
							subtleSquareIconButton(c, "port-project", "folder-open", locales.OpenProject(), slotSize, func() {
								a.router.Push(projectPath(r.Project))
							})
						}
						if !isNarrow && it.managedRun != nil {
							runCopy := it.managedRun
							subtleSquareIconButton(c, "port-logs", "scroll-text", locales.PortsOpenLogs(), slotSize, func() {
								a.portsSelectedKey = itemKey
							})
							subtleSquareIconButton(c, "port-restart", "refresh-cw", locales.ProjectScriptsRestart(), slotSize, func() {
								a.restartScript(runCopy)
							})
						} else if !isNarrow && it.restartScript != nil {
							sc := *it.restartScript
							l := r.DatabaseListener
							dir := r.Project
							subtleSquareIconButton(c, "port-restart", "refresh-cw", locales.ProjectScriptsRestart(), slotSize, func() {
								a.RestartProcessFromTray(l, dir, sc, a.RefreshPortsNow)
							})
						}
						if hasStop {
							switch {
							case it.managedRun != nil:
								runCopy := it.managedRun
								dangerIconButton(c, "port-stop-managed", "square", locales.ProjectScriptsStop(), slotSize, func() {
									a.stopScript(runCopy)
								})
							case it.canStopDocker:
								ctCopy := it.ct
								dangerIconButton(c, "port-stop-docker", "square", locales.DatabaseStopContainer(), slotSize, func() {
									a.planDockerPortStop(target, ctCopy)
								})
							case it.stoppable:
								dangerIconButton(c, "port-stop", "square", locales.PortsStop(), slotSize, func() {
									if it.directStop {
										a.RunDirect(it.plan, a.RefreshPortsNow)
									} else {
										a.Propose(it.plan)
									}
								})
							default:
								disabledIconButton(c.Key("port-stop"), "square", locales.PortsStop())
							}
						}
						rowMenu(c, iconButton(c, "ellipsis", locales.MoreActions()), func(menu *ui.Menu) {
							if menu.Item(locales.PortsOpenBrowser()).Icon(menuIcon("external-link")).Chosen() {
								c.OpenURL(openURL)
							}
							if activeTun != nil && a.StopTunnel != nil {
								if dangerItem(menu.Item(locales.TunnelStopBtn()).Icon(menuIcon("square"))).Chosen() {
									a.StopTunnel(activeTun.ID)
								}
							} else if it.canOpenHTTP && portNum > 0 && a.StartTunnel != nil {
								if menu.Item(locales.TunnelShareBtn()).Icon(menuIcon("arrow-up-right")).Chosen() {
									projName := ""
									if r.Project != "" {
										projName = filepath.Base(r.Project)
									}
									a.openTunnelDialog(portNum, r.Project, projName, it.title)
								}
							}
							if it.canDocker && menu.Item(locales.OpenInDocker()).Icon(menuIcon("container")).Chosen() {
								a.openDockerContainer(it.ct.ID, it.ct.Name)
							}
							if r.Project != "" && menu.Item(locales.OpenProject()).Icon(menuIcon("folder-open")).Chosen() {
								a.router.Push(projectPath(r.Project))
							}
							if menu.Item(locales.PortsCopyAddress(port)).Icon(menuIcon("copy")).Chosen() {
								c.WriteClipboard(hostAddr)
								c.Toast(locales.PortsAddressCopied(port))
							}
							if it.managedRun != nil && menu.Item(locales.PortsOpenLogs()).Icon(menuIcon("scroll-text")).Chosen() {
								a.OpenProjectScriptLogs(it.managedRun.dir, it.managedRun.script.Source, it.managedRun.script.Name)
							}
							hasLifecycle := it.managedRun != nil || it.restartScript != nil || it.canStopDocker || it.stoppable
							if hasLifecycle {
								menu.Separator()
								if it.managedRun != nil {
									if menu.Item(locales.ProjectScriptsRestart()).Icon(menuIcon("refresh-cw")).Chosen() {
										a.restartScript(it.managedRun)
									}
									if dangerItem(menu.Item(locales.ProjectScriptsStop()).Icon(menuIcon("square"))).Chosen() {
										a.stopScript(it.managedRun)
									}
								} else if it.restartScript != nil {
									if menu.Item(locales.ProjectScriptsRestart()).Icon(menuIcon("refresh-cw")).Chosen() {
										a.RestartProcessFromTray(r.DatabaseListener, r.Project, *it.restartScript, a.RefreshPortsNow)
									}
								}
								if it.canStopDocker && dangerItem(menu.Item(locales.DatabaseStopContainer()).Icon(menuIcon("square"))).Chosen() {
									a.planDockerPortStop(target, it.ct)
								}
								if it.managedRun == nil && it.stoppable && dangerItem(menu.Item(locales.PortsStop()).Icon(menuIcon("square"))).Chosen() {
									if it.directStop {
										a.RunDirect(it.plan, a.RefreshPortsNow)
									} else {
										a.Propose(it.plan)
									}
								}
							}
						})
					})
				})
			}

			// Active Kubernetes port-forwards (inline in table under All and k8s tabs).
			for _, fwd := range visibleForwards {
				f := fwd
				portStr := strconv.Itoa(f.target.Local)
				fwdKey := forwardItemKey(f)
				selected := a.portsSelectedKey == fwdKey
				title := f.target.Name
				if f.target.Context != "" {
					title = f.target.Context + " · " + f.target.Name
				}
				sub := "kubectl port-forward → :" + strconv.Itoa(f.target.Remote)
				httpURL := listenerURL(portStr)
				rowEl := ui.Row(c.Key("port-fwd:"+portStr)).Gap(12).Padding(8, 16).MinHeight(50).AlignItems(ui.Center).
					BorderWidth(0, 0, 1, 0).BorderColor(pal.Line)
				if selected {
					rowEl.Background(pal.AccentSoft)
				}
				rowEl.Children(func() {
					ui.ButtonBase(c.Key("fwd-select")).Grow(1).MinWidth(0).Gap(12).AlignItems(ui.Center).Justify(ui.Start).
						Label(":" + portStr + " " + title).OnClick(func() {
						a.portsSelectedKey = fwdKey
					}).Children(func() {
						ui.Text(c, ":"+portStr).Font(FontMono).FontSize(13).Width(60).Shrink(0).SingleLine()
						ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
							clippedTip(c, title, "", 13, 500).MinWidth(0)
							clipped(c, sub).Font(FontMono).FontSize(11).TextColor(pal.TextFaint)
						})
						if showTypeCol {
							ui.Row(c).Width(typeW).Shrink(0).AlignItems(ui.Center).Children(func() {
								aiTag(c, "k8s", pal.WarningSoft, pal.WarningText).Shrink(0)
							})
						}
						if showMetricsCols {
							ui.Text(c, "127.0.0.1").Width(addrW).Shrink(0).Font(FontMono).FontSize(11).TextColor(pal.TextFaint).SingleLine()
						}
					})
					if showMetricsCols {
						ui.Text(c, "—").Width(54).Shrink(0).TextAlign(ui.End).Font(FontMono).FontSize(11.5).TextColor(pal.TextFaint).SingleLine()
						ui.Text(c, "—").Width(68).Margin(0, 8, 0, 0).Shrink(0).TextAlign(ui.End).Font(FontMono).FontSize(11.5).TextColor(pal.TextFaint).SingleLine()
					}
					ui.Row(c).Width(actionsW).Shrink(0).Gap(slotGap).AlignItems(ui.Center).Justify(ui.End).Children(func() {
						if f.stopping {
							chip(c, t.Warning, pal.WarningSoft, pal.WarningText, locales.KubeForwardStopping())
						} else {
							if !inventory.IsNonHTTPPort(portStr) {
								subtleSquareIconButton(c, "fwd-open:"+portStr, "external-link", locales.PortsOpenBrowser(), slotSize, func() {
									c.OpenURL(httpURL)
								})
							}
							if !isNarrow {
								subtleSquareIconButton(c, "fwd-logs:"+portStr, "scroll-text", locales.PortsOpenLogs(), slotSize, func() {
									a.portsSelectedKey = fwdKey
								})
							}
							if hasStop {
								if f.stop != nil {
									dangerIconButton(c, "fwd-stop:"+portStr, "square", locales.ProjectScriptsStop(), slotSize, func() {
										f.stopping = true
										f.stop()
									})
								} else {
									disabledIconButton(c.Key("fwd-stop:"+portStr), "square", locales.PortsStop())
								}
							}
							rowMenu(c, iconButton(c.Key("fwd-more:"+portStr), "ellipsis", locales.MoreActions()), func(menu *ui.Menu) {
								if menu.Item(locales.PortsOpenBrowser()).Icon(menuIcon("external-link")).Chosen() {
									c.OpenURL(httpURL)
								}
								if menu.Item(locales.PortsCopyAddress(portStr)).Icon(menuIcon("copy")).Chosen() {
									c.WriteClipboard("localhost:" + portStr)
									c.Toast(locales.PortsAddressCopied(portStr))
								}
								if menu.Item(locales.PortsOpenLogs()).Icon(menuIcon("scroll-text")).Chosen() {
									a.portsSelectedKey = fwdKey
								}
								if f.stop != nil {
									menu.Separator()
									if dangerItem(menu.Item(locales.ProjectScriptsStop()).Icon(menuIcon("square"))).Chosen() {
										f.stopping = true
										f.stop()
									}
								}
							})
						}
					})
				})
			}

			switch {
			case len(rows) == 0 && len(forwards) == 0:
				cardNote(c, locales.PortsNone())
			case shown == 0:
				cardNote(c, locales.NothingMatches())
			}
		})
	}

	if !hasInspector {
		renderTable()
		return
	}
	if isNarrow {
		ui.Column(c).Gap(14).Children(func() {
			renderTable()
			a.portInspectorPanel(c, selectedItem, selectedFwd, target)
		})
		return
	}
	ui.Row(c).Gap(14).AlignItems(ui.Start).Children(func() {
		ui.Box(c).Grow(1).MinWidth(0).Children(renderTable)
		ui.Box(c.Key("ports-inspector-drawer")).Width(410).Shrink(0).Transition(drawerEnter).Children(func() {
			a.portInspectorPanel(c, selectedItem, selectedFwd, target)
		})
	})
}
