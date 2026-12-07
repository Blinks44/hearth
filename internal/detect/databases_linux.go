package detect

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/sysenv"
)

func databaseGlobs(_ sysenv.Env, command string) []string {
	return []string{"/usr/lib/postgresql/*/bin/" + command, "/usr/pgsql-*/bin/" + command, "/usr/sbin/" + command, "/usr/bin/" + command, "/usr/local/bin/" + command,
		"/opt/mssql/bin/" + command, "/opt/mssql-tools18/bin/" + command, "/opt/mssql-tools/bin/" + command}
}

// sqlServerVersion is the version of the mssql-server package, Microsoft's
// only way to install SQL Server on Linux: dpkg's on Ubuntu, rpm's on RHEL.
func sqlServerVersion(ctx context.Context, r run.Runner, env sysenv.Env, _ string) string {
	for _, argv := range [][]string{{"dpkg-query", "-W", "-f=${Version}", "mssql-server"}, {"rpm", "-q", "--queryformat", "%{VERSION}", "mssql-server"}} {
		res, err := r.Run(ctx, run.Cmd{Args: argv, Env: env})
		if err == nil && res.ExitCode == 0 {
			return databaseVersionOf(string(res.Stdout))
		}
	}
	return ""
}

func databaseDataDir(_ sysenv.Env, db inventory.Database) string {
	var candidates []string
	major := versionMajor(db.Version)
	switch db.Kind {
	case "PostgreSQL":
		if major != "" {
			candidates = append(candidates,
				filepath.Join("/var/lib/postgresql", major, "main"),
				filepath.Join("/var/lib/pgsql", major, "data"),
			)
		}
		candidates = append(candidates, "/var/lib/postgresql/data", "/var/lib/pgsql/data")
	case "MySQL", "MariaDB":
		candidates = append(candidates, "/var/lib/mysql")
	case "Redis":
		candidates = append(candidates, "/var/lib/redis")
	case "MongoDB":
		candidates = append(candidates, "/var/lib/mongodb", "/var/lib/mongo")
	case "SQL Server":
		candidates = append(candidates, "/var/opt/mssql/data")
	}
	return firstReadableDir(candidates...)
}

func databaseServices(ctx context.Context, r run.Runner, env sysenv.Env, d *inventory.DatabaseState) {
	data, ok := databaseRunTimeout(ctx, r, env, 0, "systemctl", "list-units", "--all", "--type=service", "--no-legend", "--plain", "--no-pager")
	if !ok {
		d.Warnings = append(d.Warnings, "systemctl")
		return
	}
	// Debian's postgresql.service runs nothing: it only starts the clusters,
	// each a postgresql@<version>-<name>.service of its own.
	clusters := strings.Contains(string(data), "postgresql@")
	var names, statuses []string
	for line := range strings.Lines(string(data)) {
		f := strings.Fields(line)
		if len(f) < 4 {
			continue
		}
		kind := inventory.DatabaseKind(f[0])
		if kind == "" || f[0] == "postgresql.service" && clusters {
			continue
		}
		status := ""
		switch {
		case f[3] == "running":
			status = "running"
		case f[2] == "inactive":
			status = "stopped"
		case f[2] == "failed": // as mongod that exited at start
			status = "error"
		}
		names, statuses = append(names, f[0]), append(statuses, status)
	}
	autostart := databaseEnabled(ctx, r, env, names)
	for i, name := range names {
		databaseService(d, inventory.DatabaseKind(name), name, "system", statuses[i], autostart[i])
	}
}

// databaseEnabled says of each of the units names whether it starts with
// the system, as systemctl is-enabled answers for the unit that starts it:
// "on", "off", or "" for a unit not enabled or disabled, as a static one.
func databaseEnabled(ctx context.Context, r run.Runner, env sysenv.Env, names []string) []string {
	out := make([]string, len(names))
	exe := dockerCommand(env, "systemctl")
	if exe == "" || len(names) == 0 {
		return out
	}
	args := []string{exe, "is-enabled"}
	for _, name := range names {
		args = append(args, inventory.SystemdAutostartUnit(name))
	}
	// is-enabled exits 1 unless every unit is enabled: its lines answer.
	res, err := r.Run(ctx, run.Cmd{Args: args, Env: env})
	if err != nil || res.Truncated {
		return out
	}
	lines := strings.Fields(string(res.Stdout))
	if len(lines) != len(names) {
		return out
	}
	for i, state := range lines {
		switch state {
		case "enabled", "enabled-runtime":
			out[i] = "on"
		case "disabled":
			out[i] = "off"
		}
	}
	return out
}

func databaseListeners(ctx context.Context, r run.Runner, env sysenv.Env, d *inventory.DatabaseState) {
	// -p names the process only for this user's: others' need root.
	data, ok := databaseRunTimeout(ctx, r, env, 0, "ss", "-ltnpH")
	if !ok {
		d.Warnings = append(d.Warnings, "ss")
		return
	}
	bootTime := readProcBootTime(filepath.Join(procDir, "stat"))
	for line := range strings.Lines(string(data)) {
		f := strings.Fields(line)
		if len(f) < 4 {
			continue
		}
		i := strings.LastIndex(f[3], ":")
		if i < 0 {
			continue
		}
		l := inventory.DatabaseListener{Address: f[3][:i], Port: f[3][i+1:]}
		if m := ssUser.FindStringSubmatch(line); m != nil {
			l.Process, l.PID = m[1], m[2]
			proc := filepath.Join(procDir, l.PID)
			l.Path, _ = os.Readlink(filepath.Join(proc, "exe"))
			if cwd, err := os.Readlink(filepath.Join(proc, "cwd")); err == nil && cwd != "/" {
				l.Dirs = []string{cwd}
			}
			if fi, err := os.Stat(proc); err == nil {
				st, ok := fi.Sys().(*syscall.Stat_t)
				l.Own = ok && int(st.Uid) == os.Getuid()
			}
			readProcMeta(proc, bootTime, &l)
		}
		d.Listeners = append(d.Listeners, l)
	}
}

func readProcBootTime(statPath string) int64 {
	raw, err := os.ReadFile(statPath)
	if err != nil {
		return 0
	}
	for line := range strings.Lines(string(raw)) {
		if rest, ok := strings.CutPrefix(line, "btime "); ok {
			if sec, err := strconv.ParseInt(strings.TrimSpace(rest), 10, 64); err == nil && sec > 0 {
				return sec
			}
		}
	}
	return 0
}

func readProcMeta(proc string, bootTime int64, l *inventory.DatabaseListener) {
	if raw, err := os.ReadFile(filepath.Join(proc, "cmdline")); err == nil && len(raw) > 0 {
		parts := strings.Split(strings.TrimRight(string(raw), "\x00"), "\x00")
		l.Args = inventory.RedactArgs(parts)
	}
	if ppid, pgid, startTicks := readProcStatMeta(filepath.Join(proc, "stat")); ppid != "" || pgid != "" || startTicks > 0 {
		l.PPID = ppid
		l.PGID = pgid
		if bootTime > 0 && startTicks > 0 {
			const userHZ = 100
			l.StartedAt = time.Unix(bootTime+startTicks/userHZ, (startTicks%userHZ)*int64(time.Second/userHZ))
		}
		if ppid != "" && ppid != "0" {
			if comm, err := os.ReadFile(filepath.Join(procDir, ppid, "comm")); err == nil {
				l.ParentProcess = strings.TrimSpace(string(comm))
			}
		}
		role := inventory.ClassifyDevServer(*l).Role
		trackRunner := l.Own && role != inventory.RoleDatabase && role != inventory.RoleSystem && role != inventory.RoleIDE
		selfPID := strconv.Itoa(os.Getpid())
		myUID := os.Getuid()
		cur := ppid
		for range 12 {
			if cur == "" || cur == "0" || cur == "1" || cur == l.PID {
				break
			}
			if slices.Contains(l.Ancestors, cur) {
				break
			}
			l.Ancestors = append(l.Ancestors, cur)
			ancDir := filepath.Join(procDir, cur)
			next, ancPGID, _ := readProcStatMeta(filepath.Join(ancDir, "stat"))
			if trackRunner {
				if cur == selfPID {
					trackRunner = false
				} else if fi, err := os.Stat(ancDir); err == nil {
					if st, ok := fi.Sys().(*syscall.Stat_t); ok && int(st.Uid) == myUID {
						ancName := ""
						if raw, err := os.ReadFile(filepath.Join(ancDir, "comm")); err == nil {
							ancName = strings.TrimSpace(string(raw))
						}
						ancPath, _ := os.Readlink(filepath.Join(ancDir, "exe"))
						var ancArgs []string
						if raw, err := os.ReadFile(filepath.Join(ancDir, "cmdline")); err == nil && len(raw) > 0 {
							ancArgs = strings.Split(strings.TrimRight(string(raw), "\x00"), "\x00")
						}
						if inventory.IsDevRunnerProcess(ancName, ancPath, ancArgs) {
							if l.RunnerGroupLeader && l.RunnerPID != "" {
								l.RunnerGroupPID = l.RunnerPID
							}
							l.RunnerPID = cur
							l.RunnerGroupLeader = ancPGID != "" && ancPGID == cur
						} else {
							trackRunner = false
						}
					} else {
						trackRunner = false
					}
				} else {
					trackRunner = false
				}
			}
			if next == "" || next == cur {
				break
			}
			cur = next
		}
	}
	if raw, err := os.ReadFile(filepath.Join(proc, "statm")); err == nil {
		fields := strings.Fields(string(raw))
		if len(fields) > 1 {
			if rssPages, err := strconv.ParseInt(fields[1], 10, 64); err == nil && rssPages > 0 {
				l.MemoryBytes = rssPages * int64(os.Getpagesize())
			}
		}
	}
}

func readProcStatMeta(statPath string) (ppid, pgid string, startTicks int64) {
	raw, err := os.ReadFile(statPath)
	if err != nil {
		return "", "", 0
	}
	idx := strings.LastIndex(string(raw), ")")
	if idx < 0 || idx+2 >= len(raw) {
		return "", "", 0
	}
	fields := strings.Fields(string(raw[idx+2:]))
	if len(fields) > 1 {
		ppid = fields[1]
	}
	if len(fields) > 2 {
		pgid = fields[2]
	}
	// Field 22 (1-indexed) is starttime in clock ticks -> index 19 after ") ".
	if len(fields) > 19 {
		startTicks, _ = strconv.ParseInt(fields[19], 10, 64)
	}
	return ppid, pgid, startTicks
}

// ssUser is the first process of ss' users:(("node",pid=4312,fd=21)).
var ssUser = regexp.MustCompile(`users:\(\("((?:[^"\\]|\\.)*)",pid=([0-9]+),`)

// procDir is where Linux shows the processes; tests set their own.
var procDir = "/proc"
