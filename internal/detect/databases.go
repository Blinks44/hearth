package detect

import (
	"cmp"
	"context"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Blinks44/hearth/internal/docker"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/sysenv"
)

// Databases finds local server binaries, clients, services and TCP listeners.
// It never starts servers, queries databases or reads connection credentials.
func Databases(ctx context.Context, r run.Runner, term, gui sysenv.Env) (inventory.ToolState, error) {
	return detectDatabases(ctx, r, term, gui, databaseGlobs)
}

func detectDatabases(ctx context.Context, r run.Runner, term, gui sysenv.Env, globs func(sysenv.Env, string) []string) (inventory.ToolState, error) {
	d := &inventory.DatabaseState{}

	// Listener discovery does not depend on server/client binaries or service
	// status, so overlap it with the rest of database detection.
	var listenerState inventory.DatabaseState
	var topWG sync.WaitGroup
	topWG.Go(func() {
		databaseListeners(ctx, r, term, &listenerState)
	})

	for _, spec := range []struct{ command, kind string }{
		{"postgres", "PostgreSQL"}, {"cockroach", "PostgreSQL"},
		{"mysqld", "MySQL"}, {"mariadbd", "MariaDB"},
		{"redis-server", "Redis"}, {"valkey-server", "Redis"}, {"dragonfly", "Redis"},
		{"mongod", "MongoDB"}, {"sqlservr", "SQL Server"},
		{"clickhouse-server", "ClickHouse"}, {"clickhouse", "ClickHouse"},
	} {
		f := newFinder(spec.command, term)
		f.lookPath(spec.command, term, gui)
		for _, pattern := range globs(term, spec.command) {
			paths, _ := filepath.Glob(pattern)
			for _, path := range paths {
				f.add(path)
			}
		}
		for _, in := range f.ins {
			// MariaDB links mysqld to mariadbd: one server, found twice.
			if in.Source.Shim || slices.ContainsFunc(d.Servers, func(db inventory.Database) bool { return db.Path == in.RealPath }) {
				continue
			}
			kind := spec.kind
			var v string
			if kind == "SQL Server" {
				// sqlservr has no --version: running it starts the server.
				v = sqlServerVersion(ctx, r, term, in.RealPath)
			} else {
				v = versionOf(ctx, r, term, in.Path)
			}
			if strings.Contains(v, "MariaDB") {
				kind = "MariaDB"
			}
			// MariaDB's Windows installer puts a copy of mariadbd.exe
			// beside it as mysqld.exe, not a link.
			if slices.ContainsFunc(d.Servers, func(db inventory.Database) bool {
				return db.Kind == kind && filepath.Dir(db.Path) == filepath.Dir(in.RealPath)
			}) {
				continue
			}
			source := in.Source.Manager
			if source == "" && in.Source.Kind == inventory.KindInstaller {
				source = "installer" // as EDB's PostgreSQL in Program Files
			}
			if source == "" && in.Source.Kind == inventory.KindSystem {
				source = "system"
			}
			path := in.RealPath
			if filepath.Base(path) == "redis-check-rdb" { // Debian links redis-server to this same binary
				path = in.Path
			}
			d.Servers = append(d.Servers, inventory.Database{Kind: kind, Name: kind, Version: databaseVersionOf(v), Path: path, Source: source})
		}
	}

	type clientTask struct {
		idx     int
		timeout time.Duration
	}
	var clientTasks []clientTask
	for _, command := range []string{"psql", "mysql", "mariadb", "redis-cli", "mongosh", "sqlcmd", "sqlite3", "clickhouse-client"} {
		f := newFinder(command, term)
		f.lookPath(command, term, gui)
		for _, pattern := range globs(term, command) {
			paths, _ := filepath.Glob(pattern)
			for _, path := range paths {
				f.add(path)
			}
		}
		for _, in := range f.ins {
			// MariaDB links mysql to mariadb as well.
			if in.Source.Shim || slices.ContainsFunc(d.Clients, func(c inventory.Installation) bool { return c.RealPath == in.RealPath }) {
				continue
			}
			var timeout time.Duration
			if command == "mongosh" {
				timeout = 20 * time.Second // a Node program: its first start takes some 10 s
			}
			clientTasks = append(clientTasks, clientTask{idx: len(d.Clients), timeout: timeout})
			d.Clients = append(d.Clients, in)
		}
	}
	if len(clientTasks) > 0 {
		var wg sync.WaitGroup
		sem := make(chan struct{}, 4)
		for _, task := range clientTasks {
			wg.Go(func() {
				sem <- struct{}{}
				defer func() { <-sem }()
				in := &d.Clients[task.idx]
				// mysql --version exits without reading a database or connecting.
				if out, ok := cachedCommandStdout(ctx, r, term, in.Path, in.RealPath, []string{"--version"}, task.timeout, true); ok {
					in.Version = databaseVersionOf(out)
				}
			})
		}
		wg.Wait()
	}

	databaseServices(ctx, r, term, d)
	fillDatabaseDataDirs(ctx, term, d.Servers)
	topWG.Wait()
	d.Listeners = listenerState.Listeners
	d.Warnings = append(d.Warnings, listenerState.Warnings...)
	inventory.ReconcileDatabaseListeners(d)
	detectLocalDevServices(term, gui, d)
	return inventory.ToolState{Tool: "databases", Databases: d}, ctx.Err()
}

func fillDatabaseDataDirs(ctx context.Context, env sysenv.Env, servers []inventory.Database) {
	if len(servers) == 0 {
		return
	}
	var wg sync.WaitGroup
	sem := make(chan struct{}, 4)
	for i := range servers {
		if servers[i].Source == "docker" || servers[i].DataDir != "" {
			continue
		}
		dir := databaseDataDir(env, servers[i])
		if dir == "" {
			continue
		}
		servers[i].DataDir = dir
		idx := i
		wg.Go(func() {
			sem <- struct{}{}
			defer func() { <-sem }()
			servers[idx].DataSize = dirSizeBounded(ctx, dir, 10000, 350*time.Millisecond)
		})
	}
	wg.Wait()
}

// dirSizeBounded sums readable file sizes under root without following symlinks,
// stopping early if maxEntries or timeout is reached so scans stay fast.
func dirSizeBounded(ctx context.Context, root string, maxEntries int, timeout time.Duration) int64 {
	deadline := time.Now().Add(timeout)
	var total int64
	entries := 0
	_ = filepath.WalkDir(root, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if ctx.Err() != nil || time.Now().After(deadline) {
			return fs.SkipAll
		}
		entries++
		if maxEntries > 0 && entries > maxEntries {
			return fs.SkipAll
		}
		if d.IsDir() || d.Type()&fs.ModeSymlink != 0 {
			return nil
		}
		if info, err := d.Info(); err == nil {
			total += info.Size()
		}
		return nil
	})
	return total
}

func firstReadableDir(candidates ...string) string {
	for _, dir := range candidates {
		if dir == "" {
			continue
		}
		info, err := os.Stat(dir)
		if err != nil || !info.IsDir() {
			continue
		}
		f, err := os.Open(dir)
		if err != nil {
			continue
		}
		_ = f.Close()
		return dir
	}
	return ""
}

func versionMajor(v string) string {
	major, _, _ := strings.Cut(v, ".")
	return major
}

var databaseVersion = regexp.MustCompile(`[0-9]+\.[0-9]+(?:\.[0-9]+)?`)

// databaseVersionOf finds the version in --version output. mysqld and
// mariadbd print their path first, as /Cellar/mysql@8.4/8.4.3/bin/mysqld
// Ver 8.4.3, so the version after "Ver" wins.
func databaseVersionOf(out string) string {
	if _, after, ok := strings.Cut(out, " Ver "); ok {
		out = after
	}
	return databaseVersion.FindString(out)
}

func databaseRunTimeout(ctx context.Context, r run.Runner, env sysenv.Env, timeout time.Duration, command string, args ...string) ([]byte, bool) {
	exe := dockerCommand(env, command)
	if exe == "" {
		return nil, false
	}
	res, err := r.Run(ctx, run.Cmd{Args: append([]string{exe}, args...), Env: env, Timeout: timeout})
	return res.Stdout, err == nil && res.ExitCode == 0 && !res.Truncated
}

func databaseBrewServices(ctx context.Context, r run.Runner, env sysenv.Env, d *inventory.DatabaseState) {
	if dockerCommand(env, "brew") == "" {
		return
	}
	data, ok := databaseRunTimeout(ctx, r, append(slices.Clone(env), "HOMEBREW_NO_AUTO_UPDATE=1", "HOMEBREW_NO_ANALYTICS=1"), 20*time.Second, "brew", "services", "list", "--json")
	var rows []struct{ Name, Status, File string }
	if !ok || json.Unmarshal(data, &rows) != nil {
		d.Warnings = append(d.Warnings, "brew services")
		return
	}
	for _, row := range rows {
		kind := inventory.DatabaseKind(row.Name)
		if kind == "" {
			continue
		}
		status := ""
		switch row.Status {
		case "started":
			status = "running"
		case "none", "stopped":
			status = "stopped"
		case "error":
			status = "error"
		}
		// A service started at login is a launchd agent of the user's,
		// or a daemon of the system's for one started as root; one run
		// for now only has the formula's own file.
		autostart := "off"
		if strings.Contains(row.File, "/LaunchAgents/") || strings.Contains(row.File, "/LaunchDaemons/") {
			autostart = "on"
		}
		databaseService(d, kind, row.Name, "brew", status, autostart)
	}
}

func databaseService(d *inventory.DatabaseState, kind, name, source, status, autostart string) {
	candidate := -1
	for i, s := range d.Servers {
		if s.Service != "" || s.Kind != kind || (s.Source != source && source != "system") || (source == "brew" && !strings.Contains(filepath.ToSlash(s.Path), "/"+name+"/")) {
			continue
		}
		if candidate >= 0 {
			candidate = -1
			break
		}
		candidate = i
	}
	if candidate >= 0 {
		d.Servers[candidate].Service = name
		d.Servers[candidate].Status = status
		d.Servers[candidate].Autostart = autostart
		return
	}
	d.Servers = append(d.Servers, inventory.Database{Kind: kind, Name: name, Service: name, Source: source, Status: status, Autostart: autostart})
}

// kindNode counts a node container into its kind cluster.
func kindNode(d *inventory.DockerState, cluster, role, image string, running bool) {
	i := slices.IndexFunc(d.KindClusters, func(k inventory.KindCluster) bool { return k.Name == cluster })
	if i < 0 {
		d.KindClusters = append(d.KindClusters, inventory.KindCluster{Name: cluster})
		i = len(d.KindClusters) - 1
	}
	k := &d.KindClusters[i]
	k.Nodes++
	if running {
		k.Running++
	}
	// kindest/node:v1.31.2@sha256:…
	if _, tag, ok := strings.Cut(image, ":"); ok && role == "control-plane" {
		tag, _, _ = strings.Cut(tag, "@")
		if strings.HasPrefix(tag, "v") {
			k.Version = tag
		}
	}
}

// dockerDatabases asks only for selected non-secret container fields: it
// finds the database containers, port-publishing containers, and kind's node containers.
func dockerDatabases(ctx context.Context, r run.Runner, env sysenv.Env, exe, endpoint string, d *inventory.DockerState) {
	var rows []docker.ContainerSummary
	if list, err, handled := docker.ListContainerSummariesSocket(ctx, r, endpoint, true); handled {
		if err != nil {
			d.DatabaseErr = true
			return
		}
		rows = list
	} else {
		format := `{"ID":{{json .ID}},"Name":{{json .Names}},"Image":{{json .Image}},"State":{{json .State}},"Status":{{json .Status}},"Ports":{{json .Ports}},"Project":{{json (.Label "com.docker.compose.project.working_dir")}},"ConfigFiles":{{json (.Label "com.docker.compose.project.config_files")}},"Service":{{json (.Label "com.docker.compose.service")}},"ComposeName":{{json (.Label "com.docker.compose.project")}},"Kind":{{json (.Label "io.x-k8s.kind.cluster")}},"Role":{{json (.Label "io.x-k8s.kind.role")}}}`
		res, err := r.Run(ctx, run.Cmd{Args: []string{exe, "--host", endpoint, "ps", "--all", "--no-trunc", "--format", format}, Timeout: 3 * time.Second, Env: append(slices.Clone(env), "DOCKER_CONTEXT=")})
		if err != nil || res.ExitCode != 0 || res.Truncated {
			d.DatabaseErr = true
			return
		}
		for line := range strings.Lines(string(res.Stdout)) {
			var row docker.ContainerSummary
			if json.Unmarshal([]byte(line), &row) != nil {
				d.DatabaseErr = true
				continue
			}
			rows = append(rows, row)
		}
	}
	for _, row := range rows {
		ports, bindings := publishedTCPBindings(row.Ports)
		portContainer := inventory.DockerPortContainer{
			ID:             row.ID,
			Name:           row.Name,
			Image:          row.Image,
			Status:         row.State,
			StatusText:     row.Status,
			ComposeDir:     row.Project,
			ComposeFiles:   row.ConfigFiles,
			ComposeService: row.Service,
			ComposeProject: row.ComposeName,
			Ports:          ports,
			Bindings:       bindings,
		}
		if row.State == "running" && len(ports) > 0 {
			d.PortContainers = append(d.PortContainers, portContainer)
		}
		if row.Project != "" {
			d.ComposeContainers = append(d.ComposeContainers, portContainer)
		}
		if row.Kind != "" {
			kindNode(d, row.Kind, row.Role, row.Image, row.State == "running")
			continue
		}
		kind := inventory.DatabaseKind(row.Image)
		if kind == "" {
			if svc, ok := dockerDevServiceFromRow(row.ID, row.Name, row.Image, row.State, ports); ok {
				d.DevServices = append(d.DevServices, svc)
			}
			continue
		}
		status := "unknown" // paused, restarting, dead
		switch row.State {
		case "running":
			status = "running"
		case "created", "exited":
			status = "stopped"
		}
		db := inventory.Database{
			Kind:        kind,
			Name:        row.Name,
			Version:     row.Image,
			Source:      "docker",
			Status:      status,
			Project:     row.Project,
			Service:     row.Service,
			ContainerID: row.ID,
			Ports:       preferDatabaseDefaultPort(kind, ports),
		}
		if len(db.Ports) == 0 && databaseContainerID.MatchString(row.ID) {
			inspected, ok := databaseContainerPorts(ctx, r, env, exe, endpoint, row.ID)
			if !ok {
				d.DatabaseErr = true
			} else {
				db.Ports = preferDatabaseDefaultPort(kind, inspected)
			}
		}
		d.Databases = append(d.Databases, db)
	}
}

// PortsSnapshot is the result of a targeted Ports refresh without a full scan.
type PortsSnapshot struct {
	Listeners         []inventory.DatabaseListener
	Warnings          []string
	Containers        []inventory.DockerPortContainer
	ComposeContainers []inventory.DockerPortContainer
	HasDocker         bool
	HasCompose        bool
	DockerSelected    string
}

// RefreshPorts reads active TCP listeners and, when a local Docker engine is
// active in snap, running containers publishing host TCP ports as well as
// Compose-labeled containers (running and stopped) so project views stay fresh.
func RefreshPorts(ctx context.Context, r run.Runner, env sysenv.Env, snap *inventory.Snapshot) PortsSnapshot {
	d := &inventory.DatabaseState{}
	databaseListeners(ctx, r, env, d)
	out := PortsSnapshot{
		Listeners: d.Listeners,
		Warnings:  d.Warnings,
	}
	if snap == nil {
		return out
	}
	st, ok := snap.Tool("docker")
	if !ok || st.Docker == nil {
		return out
	}
	active := inventory.TerminalCopy(st.Installations)
	if active < 0 || st.Installations[active].Source.Shim {
		return out
	}
	var endpoint string
	for _, c := range st.Docker.Contexts {
		if c.Name == st.Docker.Selected && c.Local {
			endpoint = c.Endpoint
			break
		}
	}
	if endpoint == "" {
		return out
	}
	var rows []docker.ContainerSummary
	if list, err, handled := docker.ListContainerSummariesSocket(ctx, r, endpoint, true); handled {
		if err != nil {
			return out
		}
		rows = list
	} else {
		format := `{"ID":{{json .ID}},"Name":{{json .Names}},"Image":{{json .Image}},"State":{{json .State}},"Status":{{json .Status}},"Ports":{{json .Ports}},"Project":{{json (.Label "com.docker.compose.project.working_dir")}},"ConfigFiles":{{json (.Label "com.docker.compose.project.config_files")}},"Service":{{json (.Label "com.docker.compose.service")}},"ComposeName":{{json (.Label "com.docker.compose.project")}}}`
		res, err := r.Run(ctx, run.Cmd{
			Args:    []string{st.Installations[active].Path, "--host", endpoint, "ps", "--all", "--no-trunc", "--format", format},
			Timeout: 3 * time.Second,
			Env:     append(slices.Clone(env), "DOCKER_CONTEXT="),
		})
		if err != nil || res.ExitCode != 0 || res.Truncated {
			return out
		}
		for line := range strings.Lines(string(res.Stdout)) {
			var row docker.ContainerSummary
			if json.Unmarshal([]byte(line), &row) != nil {
				continue
			}
			rows = append(rows, row)
		}
	}
	out.HasDocker = true
	out.HasCompose = true
	out.DockerSelected = st.Docker.Selected
	for _, row := range rows {
		ports, bindings := publishedTCPBindings(row.Ports)
		ct := inventory.DockerPortContainer{
			ID:             row.ID,
			Name:           row.Name,
			Image:          row.Image,
			Status:         row.State,
			StatusText:     row.Status,
			ComposeDir:     row.Project,
			ComposeFiles:   row.ConfigFiles,
			ComposeService: row.Service,
			ComposeProject: row.ComposeName,
			Ports:          ports,
			Bindings:       bindings,
		}
		if row.State == "running" && len(ports) > 0 {
			out.Containers = append(out.Containers, ct)
		}
		if row.Project != "" {
			out.ComposeContainers = append(out.ComposeContainers, ct)
		}
	}
	return out
}

func publishedTCPBindings(raw string) ([]string, []inventory.DockerPortBinding) {
	var ports []string
	var bindings []inventory.DockerPortBinding
	for _, m := range databasePublished.FindAllStringSubmatch(raw, -1) {
		hostIP := strings.Trim(m[1], "[]")
		start, err := strconv.Atoi(m[2])
		if err != nil {
			continue
		}
		end := start
		if m[3] != "" {
			if parsed, err := strconv.Atoi(m[3]); err == nil && parsed >= start && parsed-start < 64 {
				end = parsed
			}
		}
		for p := start; p <= end; p++ {
			port := strconv.Itoa(p)
			if !slices.Contains(ports, port) {
				ports = append(ports, port)
			}
			b := inventory.DockerPortBinding{HostIP: hostIP, HostPort: port}
			if !slices.Contains(bindings, b) {
				bindings = append(bindings, b)
			}
		}
	}
	return ports, bindings
}

var databasePublished = regexp.MustCompile(`((?:\[[0-9a-fA-F:]+\]|[0-9.]+|::)?):([0-9]+)(?:-([0-9]+))?->[0-9]+(?:-[0-9]+)?/tcp`)

var databaseContainerID = regexp.MustCompile(`^[0-9a-f]{12,64}$`)

func databaseContainerPorts(ctx context.Context, r run.Runner, env sysenv.Env, exe, endpoint, id string) ([]string, bool) {
	var out []string
	if ports, ok, handled := docker.ContainerPortBindingsSocket(ctx, r, endpoint, id); handled {
		if !ok {
			return nil, false
		}
		out = ports
	} else {
		res, err := r.Run(ctx, run.Cmd{Args: []string{exe, "--host", endpoint, "inspect", "--format", "{{json .HostConfig.PortBindings}}", id}, Timeout: 3 * time.Second, Env: append(slices.Clone(env), "DOCKER_CONTEXT=")})
		var bindings map[string][]struct{ HostPort string }
		if err != nil || res.ExitCode != 0 || res.Truncated || json.Unmarshal(res.Stdout, &bindings) != nil {
			return nil, false
		}
		for target, rows := range bindings {
			if !strings.HasSuffix(target, "/tcp") {
				continue
			}
			for _, row := range rows {
				if row.HostPort != "" && row.HostPort != "0" && !slices.Contains(out, row.HostPort) {
					out = append(out, row.HostPort)
				}
			}
		}
	}
	slices.SortFunc(out, func(a, b string) int {
		na, erra := strconv.Atoi(a)
		nb, errb := strconv.Atoi(b)
		if erra == nil && errb == nil {
			return cmp.Compare(na, nb)
		}
		return cmp.Compare(a, b)
	})
	return out, true
}

func preferDatabaseDefaultPort(kind string, ports []string) []string {
	if len(ports) <= 1 {
		return ports
	}
	var def string
	switch kind {
	case "PostgreSQL":
		def = "5432"
	case "MySQL", "MariaDB":
		def = "3306"
	case "Redis":
		def = "6379"
	case "MongoDB":
		def = "27017"
	case "SQL Server":
		def = "1433"
	case "ClickHouse":
		def = "8123"
	case "Elasticsearch", "OpenSearch":
		def = "9200"
	}
	idx := slices.Index(ports, def)
	if idx <= 0 {
		return ports
	}
	out := slices.Clone(ports)
	copy(out[1:idx+1], out[0:idx])
	out[0] = def
	return out
}
