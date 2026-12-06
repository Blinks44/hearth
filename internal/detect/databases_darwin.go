package detect

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/sysenv"
)

func databaseGlobs(env sysenv.Env, command string) []string {
	var out []string
	for _, prefix := range []string{env.Get("HOMEBREW_PREFIX"), "/opt/homebrew", "/usr/local"} {
		if prefix != "" {
			out = append(out, filepath.Join(prefix, "Cellar", "*", "*", "bin", command))
		}
	}
	if command == "postgres" || command == "psql" {
		out = append(out, "/Applications/Postgres.app/Contents/Versions/*/bin/"+command)
	}
	return out
}

// sqlServerVersion is empty: SQL Server runs on macOS only in containers.
func sqlServerVersion(context.Context, run.Runner, sysenv.Env, string) string { return "" }

func databaseServices(ctx context.Context, r run.Runner, env sysenv.Env, d *inventory.DatabaseState) {
	databaseBrewServices(ctx, r, env, d)
}

func databaseDataDir(env sysenv.Env, db inventory.Database) string {
	var candidates []string
	var prefixes []string
	for _, p := range []string{"/opt/homebrew", "/usr/local"} {
		if strings.HasPrefix(db.Path, p+"/") {
			prefixes = append(prefixes, p)
		}
	}
	if p := env.Get("HOMEBREW_PREFIX"); p != "" && !slices.Contains(prefixes, p) {
		prefixes = append(prefixes, p)
	}
	for _, p := range []string{"/opt/homebrew", "/usr/local"} {
		if !slices.Contains(prefixes, p) {
			prefixes = append(prefixes, p)
		}
	}
	if db.Kind == "PostgreSQL" && strings.Contains(db.Path, "Postgres.app") {
		if home := env.Get("HOME"); home != "" {
			if major := versionMajor(db.Version); major != "" {
				candidates = append(candidates, filepath.Join(home, "Library", "Application Support", "Postgres", "var-"+major))
			}
		}
	}
	if db.Source == "brew" || len(prefixes) > 0 {
		for _, prefix := range prefixes {
			switch db.Kind {
			case "PostgreSQL":
				if db.Service != "" {
					candidates = append(candidates, filepath.Join(prefix, "var", db.Service))
				}
				if major := versionMajor(db.Version); major != "" {
					candidates = append(candidates, filepath.Join(prefix, "var", "postgresql@"+major))
				}
				candidates = append(candidates, filepath.Join(prefix, "var", "postgres"))
			case "MySQL", "MariaDB":
				candidates = append(candidates, filepath.Join(prefix, "var", "mysql"))
			case "Redis":
				candidates = append(candidates, filepath.Join(prefix, "var", "db", "redis"))
			case "MongoDB":
				candidates = append(candidates, filepath.Join(prefix, "var", "mongodb"))
			}
		}
	}
	return firstReadableDir(candidates...)
}

func databaseListeners(ctx context.Context, r run.Runner, env sysenv.Env, d *inventory.DatabaseState) {
	exe := dockerCommand(env, "lsof")
	if exe == "" {
		d.Warnings = append(d.Warnings, "lsof")
		return
	}
	// +c0 keeps the whole command name, which lsof cuts at 9 characters.
	res, err := r.Run(ctx, run.Cmd{Args: []string{exe, "+c0", "-nP", "-iTCP", "-sTCP:LISTEN", "-Fpcun"}, Env: env})
	// lsof exits 1 when it finds no listener at all.
	if err != nil || res.Truncated || res.ExitCode != 0 && (res.ExitCode != 1 || len(res.Stdout) > 0) {
		d.Warnings = append(d.Warnings, "lsof")
		return
	}
	myUID := strconv.Itoa(os.Getuid())
	selfPID := strconv.Itoa(os.Getpid())
	d.Listeners = databaseLsof(string(res.Stdout), myUID)
	var pids []string
	for _, l := range d.Listeners {
		if l.PID != "" && !slices.Contains(pids, l.PID) {
			pids = append(pids, l.PID)
		}
	}
	if len(pids) == 0 {
		return
	}
	psExe := dockerCommand(env, "ps")
	if psExe == "" {
		psExe = "/bin/ps"
	}
	pidList := strings.Join(pids, ",")
	var (
		filesRes, psMetaRes, psAncRes run.Result
		filesErr, psMetaErr, psAncErr error
	)
	var wg sync.WaitGroup
	// The program and the working folder; lsof exits 1 for a process
	// gone since, and lists the others.
	wg.Go(func() {
		filesRes, filesErr = r.Run(ctx, run.Cmd{Args: []string{exe, "-a", "-p", pidList, "-d", "cwd,txt", "-Fpfn"}, Env: env})
	})
	wg.Go(func() {
		psMetaRes, psMetaErr = r.Run(ctx, run.Cmd{
			Args: []string{psExe, "-ww", "-o", "pid=,ppid=,pgid=,pcpu=,rss=,etime=,args=", "-p", pidList},
			Env:  env,
		})
	})
	wg.Go(func() {
		psAncRes, psAncErr = r.Run(ctx, run.Cmd{
			Args: []string{psExe, "-ww", "-eo", "pid=,ppid=,pgid=,uid=,args="},
			Env:  env,
		})
	})
	wg.Wait()

	if filesErr == nil && !filesRes.Truncated {
		files := listenerFiles(string(filesRes.Stdout))
		for i, l := range d.Listeners {
			if f, ok := files[l.PID]; ok {
				d.Listeners[i].Path = f.path
				if f.cwd != "" && f.cwd != "/" {
					d.Listeners[i].Dirs = []string{f.cwd}
				}
			}
		}
	}
	if psMetaErr == nil && !psMetaRes.Truncated && len(psMetaRes.Stdout) > 0 {
		meta := parseDarwinPS(string(psMetaRes.Stdout))
		now := time.Now()
		for i, l := range d.Listeners {
			m, ok := meta[l.PID]
			if !ok {
				continue
			}
			d.Listeners[i].PPID = m.ppid
			d.Listeners[i].PGID = m.pgid
			d.Listeners[i].CPUPercent = m.cpu
			d.Listeners[i].MemoryBytes = m.mem
			if m.uptime > 0 {
				d.Listeners[i].StartedAt = now.Add(-m.uptime)
			}
			if len(m.args) > 0 {
				d.Listeners[i].Args = inventory.RedactArgs(m.args)
			}
		}
	}
	if psAncErr == nil && !psAncRes.Truncated && len(psAncRes.Stdout) > 0 {
		procs := parseDarwinProcTable(string(psAncRes.Stdout))
		parents := make(map[string]string, len(procs))
		for pid, p := range procs {
			parents[pid] = p.ppid
		}
		for i := range d.Listeners {
			l := &d.Listeners[i]
			if l.PID == "" {
				continue
			}
			l.Ancestors = walkAncestorPIDs(l.PID, parents, 12)
			if l.PPID != "" {
				if p, ok := procs[l.PPID]; ok && p.name != "" {
					l.ParentProcess = p.name
				}
			}
			if l.Own {
				role := inventory.ClassifyDevServer(*l).Role
				if role != inventory.RoleDatabase && role != inventory.RoleSystem && role != inventory.RoleIDE {
					l.RunnerPID, l.RunnerGroupLeader, l.RunnerGroupPID = findDarwinRunnerRoot(l.PID, myUID, selfPID, procs)
				}
			}
		}
	}
}

type psMeta struct {
	ppid   string
	pgid   string
	cpu    float64
	mem    int64
	uptime time.Duration
	args   []string
}

type psProcEntry struct {
	ppid string
	pgid string
	uid  string
	name string
	path string
	args []string
}

func parseDarwinProcTable(data string) map[string]psProcEntry {
	out := map[string]psProcEntry{}
	for line := range strings.Lines(data) {
		f := splitNFields(strings.TrimSpace(line), 5)
		if len(f) < 4 {
			continue
		}
		entry := psProcEntry{
			ppid: f[1],
			pgid: f[2],
			uid:  f[3],
		}
		if len(f) >= 5 && f[4] != "" {
			raw := f[4]
			entry.args = strings.Fields(raw)
			if len(entry.args) > 0 {
				entry.path = entry.args[0]
				entry.name = filepath.Base(entry.args[0])
			}
			// Preserve full .app path even when the bundle name contains spaces.
			if idx := strings.Index(strings.ToLower(raw), ".app/contents/"); idx >= 0 {
				entry.path = raw
				if macIdx := strings.Index(strings.ToLower(raw[idx:]), "/macos/"); macIdx >= 0 {
					after := raw[idx+macIdx+len("/macos/"):]
					if sp := strings.IndexAny(after, " \t"); sp > 0 {
						after = after[:sp]
					}
					if after != "" {
						entry.name = filepath.Base(after)
					}
				}
			}
		}
		out[f[0]] = entry
	}
	return out
}

func findDarwinRunnerRoot(pid, myUID, selfPID string, procs map[string]psProcEntry) (runnerPID string, groupLeader bool, runnerGroupPID string) {
	seen := map[string]bool{pid: true}
	cur := pid
	for range 12 {
		p, ok := procs[cur]
		if !ok {
			break
		}
		ppid := p.ppid
		if ppid == "" || ppid == "0" || ppid == "1" || ppid == selfPID || seen[ppid] {
			break
		}
		seen[ppid] = true
		anc, ok := procs[ppid]
		if !ok || (myUID != "" && anc.uid != myUID) {
			break
		}
		if !inventory.IsDevRunnerProcess(anc.name, anc.path, anc.args) {
			break
		}
		if groupLeader && runnerPID != "" {
			runnerGroupPID = runnerPID
		}
		runnerPID = ppid
		groupLeader = anc.pgid != "" && anc.pgid == ppid
		cur = ppid
	}
	return runnerPID, groupLeader, runnerGroupPID
}

func walkAncestorPIDs(pid string, parents map[string]string, limit int) []string {
	var out []string
	cur := pid
	for range limit {
		ppid := parents[cur]
		if ppid == "" || ppid == "0" || ppid == "1" || ppid == cur || slices.Contains(out, ppid) {
			break
		}
		out = append(out, ppid)
		cur = ppid
	}
	return out
}

func parseDarwinPS(data string) map[string]psMeta {
	out := map[string]psMeta{}
	for line := range strings.Lines(data) {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		// 6 fixed whitespace-delimited columns: pid, ppid, pgid, pcpu, rss (KiB), etime, then args.
		fields := splitNFields(line, 7)
		if len(fields) < 6 {
			continue
		}
		pid := fields[0]
		cpu, _ := strconv.ParseFloat(strings.ReplaceAll(fields[3], ",", "."), 64)
		rssKB, _ := strconv.ParseInt(fields[4], 10, 64)
		var args []string
		if len(fields) >= 7 {
			args = strings.Fields(fields[6])
		}
		out[pid] = psMeta{
			ppid:   fields[1],
			pgid:   fields[2],
			cpu:    cpu,
			mem:    rssKB * 1024,
			uptime: parseElapsedTime(fields[5]),
			args:   args,
		}
	}
	return out
}

func splitNFields(s string, n int) []string {
	var out []string
	for len(out) < n-1 {
		s = strings.TrimLeft(s, " \t")
		if s == "" {
			return out
		}
		i := strings.IndexAny(s, " \t")
		if i < 0 {
			return append(out, s)
		}
		out = append(out, s[:i])
		s = s[i:]
	}
	s = strings.TrimLeft(s, " \t")
	if s != "" {
		out = append(out, s)
	}
	return out
}

// parseElapsedTime parses ps etime format: [[dd-]hh:]mm:ss.
func parseElapsedTime(s string) time.Duration {
	var days int
	if d, rest, ok := strings.Cut(s, "-"); ok {
		days, _ = strconv.Atoi(d)
		s = rest
	}
	parts := strings.Split(s, ":")
	var h, m, sec int
	switch len(parts) {
	case 2:
		m, _ = strconv.Atoi(parts[0])
		sec, _ = strconv.Atoi(parts[1])
	case 3:
		h, _ = strconv.Atoi(parts[0])
		m, _ = strconv.Atoi(parts[1])
		sec, _ = strconv.Atoi(parts[2])
	default:
		return 0
	}
	return time.Duration(days)*24*time.Hour + time.Duration(h)*time.Hour + time.Duration(m)*time.Minute + time.Duration(sec)*time.Second
}

// databaseLsof reads lsof's listeners; uid is this user's.
func databaseLsof(data, uid string) []inventory.DatabaseListener {
	var out []inventory.DatabaseListener
	var pid, process string
	own := false
	for line := range strings.Lines(data) {
		line = strings.TrimSpace(line)
		if len(line) < 2 {
			continue
		}
		switch line[0] {
		case 'p':
			pid, process, own = line[1:], "", false
		case 'c':
			process = line[1:]
		case 'u':
			own = line[1:] == uid
		case 'n':
			if i := strings.LastIndex(line, ":"); i > 0 {
				out = append(out, inventory.DatabaseListener{Address: line[1:i], Port: line[i+1:], Process: process, PID: pid, Own: own})
			}
		}
	}
	return out
}

// listenerFiles reads lsof's working folder and program of each process:
// its first txt file is the program, those after it libraries.
func listenerFiles(data string) map[string]struct{ path, cwd string } {
	out := map[string]struct{ path, cwd string }{}
	var pid, fd string
	for line := range strings.Lines(data) {
		line = strings.TrimSpace(line)
		if len(line) < 2 {
			continue
		}
		switch line[0] {
		case 'p':
			pid, fd = line[1:], ""
		case 'f':
			fd = line[1:]
		case 'n':
			f := out[pid]
			switch {
			case fd == "cwd":
				f.cwd = line[1:]
			case fd == "txt" && f.path == "":
				f.path = line[1:]
			}
			out[pid] = f
		}
	}
	return out
}
