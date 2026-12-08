package ops

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Blinks44/hearth/internal/docker"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/projects"
	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/store"
	"github.com/Blinks44/hearth/internal/sysenv"
)

// DefaultWorkspaceWaitTimeout is the default TCP readiness wait timeout when a
// workspace preset configures WaitPorts without an explicit WaitTimeoutSec.
const DefaultWorkspaceWaitTimeout = 30 * time.Second

// WorkspacePhase describes the live lifecycle phase of a project workspace.
type WorkspacePhase int

const (
	WorkspaceIdle WorkspacePhase = iota
	WorkspaceStarting
	WorkspaceRunning
	WorkspaceStopping
	WorkspaceError
)

// WorkspaceStepKind identifies the current orchestration stage.
type WorkspaceStepKind string

const (
	WorkspaceStepDB        WorkspaceStepKind = "db"
	WorkspaceStepCompose   WorkspaceStepKind = "compose"
	WorkspaceStepWaitPorts WorkspaceStepKind = "wait-ports"
	WorkspaceStepScripts   WorkspaceStepKind = "scripts"
	WorkspaceStepDomain    WorkspaceStepKind = "domain"
)

// WorkspaceRunState is published on every stage transition during start or stop.
type WorkspaceRunState struct {
	ProjectPath     string
	Phase           WorkspacePhase
	Step            WorkspaceStepKind
	Completed       int
	Total           int
	Err             string
	StartedDB       bool
	SkippedSharedDB bool
}

// WorkspaceStartRequest supplies everything StartWorkspace needs without I/O on the UI thread.
type WorkspaceStartRequest struct {
	Workspace    store.ProjectWorkspace
	DBServer     *inventory.Database
	DockerTarget docker.Target
	Compose      docker.ComposeProject
	// StartScripts launches the named scripts on the host/UI runtime.
	StartScripts func(names []string) error
	// EnableDomain turns on the project's local HTTPS domain route.
	EnableDomain func() error
	// Journal receives step logs; nil discards them.
	Journal io.Writer
}

// WorkspaceStopRequest supplies everything StopWorkspace needs.
type WorkspaceStopRequest struct {
	Workspace        store.ProjectWorkspace
	DBServer         *inventory.Database
	DBRunningHint    bool // true when StartWorkspace just started the DB before the snapshot refreshed
	DockerTarget     docker.Target
	Compose          docker.ComposeProject
	RunningProjects  []projects.Project
	ActiveWorkspaces []store.ProjectWorkspace
	// StopScripts stops the project's running scripts on the host/UI runtime.
	StopScripts func(names []string) error
	// Journal receives step logs; nil discards them.
	Journal io.Writer
}

// WaitTCPPorts waits until all given loopback TCP ports accept connections, or
// until ctx is canceled or timeout expires.
func WaitTCPPorts(ctx context.Context, ports []int, timeout time.Duration) error {
	clean := normalizeWaitPorts(ports)
	if len(clean) == 0 {
		return nil
	}
	if timeout <= 0 {
		timeout = DefaultWorkspaceWaitTimeout
	}
	waitCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	dialer := net.Dialer{Timeout: 300 * time.Millisecond}
	pending := slices.Clone(clean)
	ticker := time.NewTicker(150 * time.Millisecond)
	defer ticker.Stop()

	check := func() []int {
		var still []int
		for _, port := range pending {
			if tcpPortReady(waitCtx, &dialer, port) {
				continue
			}
			still = append(still, port)
		}
		return still
	}

	pending = check()
	for len(pending) > 0 {
		select {
		case <-waitCtx.Done():
			if ctx.Err() != nil {
				return fmt.Errorf("wait ports canceled: %w", ctx.Err())
			}
			names := make([]string, len(pending))
			for i, p := range pending {
				names[i] = strconv.Itoa(p)
			}
			return fmt.Errorf("ports not ready within %s: %s", timeout.Round(time.Second), strings.Join(names, ", "))
		case <-ticker.C:
			pending = check()
		}
	}
	return nil
}

func tcpPortReady(ctx context.Context, d *net.Dialer, port int) bool {
	ps := strconv.Itoa(port)
	for _, host := range []string{"127.0.0.1", "::1"} {
		conn, err := d.DialContext(ctx, "tcp", net.JoinHostPort(host, ps))
		if err == nil {
			_ = conn.Close()
			return true
		}
	}
	return false
}

func normalizeWaitPorts(ports []int) []int {
	if len(ports) == 0 {
		return nil
	}
	out := make([]int, 0, len(ports))
	for _, p := range ports {
		if p < 1 || p > 65535 {
			continue
		}
		if !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	slices.Sort(out)
	return out
}

// SharedDBInUse reports whether another running project or another active
// workspace relies on the same local database service as dbService/dbSource.
func SharedDBInUse(dbService, dbSource, excludeProject string, runningProjects []projects.Project, activeWorkspaces []store.ProjectWorkspace) bool {
	svc := strings.TrimSpace(dbService)
	if svc == "" {
		return false
	}
	excl := store.ProjectPathKey(excludeProject)
	for _, ws := range activeWorkspaces {
		if store.ProjectPathKey(ws.ProjectPath) == excl {
			continue
		}
		if strings.EqualFold(strings.TrimSpace(ws.DBService), svc) &&
			(dbSource == "" || ws.DBSource == "" || strings.EqualFold(ws.DBSource, dbSource)) {
			return true
		}
	}
	wantKind := dbKindFromService(svc)
	for _, p := range runningProjects {
		if store.ProjectPathKey(p.Dir) == excl {
			continue
		}
		for _, ref := range p.Databases {
			if strings.EqualFold(strings.TrimSpace(ref.Service), svc) {
				return true
			}
			if wantKind != "" && strings.EqualFold(strings.TrimSpace(ref.Kind), wantKind) {
				return true
			}
		}
	}
	return false
}

func dbKindFromService(service string) string {
	s := strings.ToLower(strings.TrimSpace(service))
	switch {
	case strings.Contains(s, "postgres") || strings.HasPrefix(s, "pg"):
		return "postgres"
	case strings.Contains(s, "mysql") || strings.Contains(s, "mariadb"):
		return "mysql"
	case strings.Contains(s, "redis") || strings.Contains(s, "valkey"):
		return "redis"
	case strings.Contains(s, "mongo"):
		return "mongodb"
	default:
		return ""
	}
}

// StartWorkspace starts a project's configured preset in dependency order:
// local DB service -> Docker Compose -> TCP port readiness wait -> scripts -> local domain.
func StartWorkspace(ctx context.Context, r run.Runner, env sysenv.Env, req WorkspaceStartRequest, onProgress func(WorkspaceRunState)) error {
	ws := req.Workspace
	journal := req.Journal
	if journal == nil {
		journal = io.Discard
	}
	waitPorts := normalizeWaitPorts(ws.WaitPorts)
	hasDB := strings.TrimSpace(ws.DBService) != ""
	hasCompose := ws.ComposeEnabled
	hasWait := len(waitPorts) > 0 && (hasDB || hasCompose)
	hasScripts := len(ws.Scripts) > 0 && req.StartScripts != nil
	hasDomain := ws.LocalDomainEnabled && req.EnableDomain != nil

	total := 0
	if hasDB {
		total++
	}
	if hasCompose {
		total++
	}
	if hasWait {
		total++
	}
	if hasScripts {
		total++
	}
	if hasDomain {
		total++
	}

	completed := 0
	startedDB := false
	emit := func(phase WorkspacePhase, step WorkspaceStepKind, errStr string) {
		if onProgress != nil {
			onProgress(WorkspaceRunState{
				ProjectPath: ws.ProjectPath,
				Phase:       phase,
				Step:        step,
				Completed:   completed,
				Total:       total,
				Err:         errStr,
				StartedDB:   startedDB,
			})
		}
	}
	fail := func(step WorkspaceStepKind, err error) error {
		emit(WorkspaceError, step, err.Error())
		return err
	}

	if total == 0 {
		emit(WorkspaceRunning, "", "")
		return nil
	}

	// 1. Local database service.
	if hasDB {
		emit(WorkspaceStarting, WorkspaceStepDB, "")
		if req.DBServer == nil {
			return fail(WorkspaceStepDB, fmt.Errorf("local database service %s was not found", ws.DBService))
		}
		if req.DBServer.Status != "running" {
			plan, ok := ServicePlan(ServiceStart, *req.DBServer, nil)
			if !ok {
				return fail(WorkspaceStepDB, fmt.Errorf("cannot control database service %s", ws.DBService))
			}
			if planRequiresAdmin(plan) {
				return fail(WorkspaceStepDB, fmt.Errorf("starting system service %s requires administrator approval; start it from Databases first", ws.DBService))
			}
			plan.Env = slices.Clone(env)
			st := Execute(ctx, r, plan, journal, func(State) {})
			if st.Phase != Succeeded {
				return fail(WorkspaceStepDB, planExecError(plan.Title, st))
			}
			startedDB = true
		}
		completed++
	}

	// 2. Docker Compose stack.
	if hasCompose {
		emit(WorkspaceStarting, WorkspaceStepCompose, "")
		if req.DockerTarget.Docker == "" {
			return fail(WorkspaceStepCompose, errors.New("docker CLI was not found; start Docker before running this preset"))
		}
		if req.Compose.Files == "" {
			return fail(WorkspaceStepCompose, errors.New("no Docker Compose file found in this project"))
		}
		var opts ComposeUpOptions
		if p := strings.TrimSpace(ws.ComposeProfile); p != "" {
			opts.Profiles = []string{p}
		}
		plan, err := PlanDockerComposeUp(ctx, r, env, req.DockerTarget, req.Compose, opts)
		if err != nil {
			return fail(WorkspaceStepCompose, err)
		}
		plan.Env = slices.Clone(env)
		st := Execute(ctx, r, plan, journal, func(State) {})
		if st.Phase != Succeeded {
			return fail(WorkspaceStepCompose, planExecError(plan.Title, st))
		}
		completed++
	}

	// 3. TCP port readiness wait.
	if hasWait {
		emit(WorkspaceStarting, WorkspaceStepWaitPorts, "")
		timeout := time.Duration(ws.WaitTimeoutSec) * time.Second
		if err := WaitTCPPorts(ctx, waitPorts, timeout); err != nil {
			return fail(WorkspaceStepWaitPorts, err)
		}
		completed++
	}

	// 4. Project scripts under Hearth management.
	if hasScripts {
		emit(WorkspaceStarting, WorkspaceStepScripts, "")
		if err := req.StartScripts(slices.Clone(ws.Scripts)); err != nil {
			return fail(WorkspaceStepScripts, err)
		}
		completed++
	}

	// 5. Local HTTPS domain route.
	if hasDomain {
		emit(WorkspaceStarting, WorkspaceStepDomain, "")
		if err := req.EnableDomain(); err != nil {
			return fail(WorkspaceStepDomain, err)
		}
		completed++
	}

	emit(WorkspaceRunning, "", "")
	return nil
}

// StopWorkspace tears down a project workspace in reverse order:
// scripts -> Docker Compose -> local DB service (only when non-elevated and
// not used by another running project or active workspace).
func StopWorkspace(ctx context.Context, r run.Runner, env sysenv.Env, req WorkspaceStopRequest, onProgress func(WorkspaceRunState)) error {
	ws := req.Workspace
	journal := req.Journal
	if journal == nil {
		journal = io.Discard
	}
	hasScripts := len(ws.Scripts) > 0 && req.StopScripts != nil
	hasCompose := ws.ComposeEnabled && req.Compose.Files != "" && req.DockerTarget.Docker != ""
	dbRunning := req.DBServer != nil && (req.DBServer.Status == "running" || req.DBRunningHint)
	hasDB := strings.TrimSpace(ws.DBService) != "" && dbRunning

	total := 0
	if hasScripts {
		total++
	}
	if hasCompose {
		total++
	}
	if hasDB {
		total++
	}

	completed := 0
	skippedSharedDB := false
	emit := func(phase WorkspacePhase, step WorkspaceStepKind, errStr string) {
		if onProgress != nil {
			onProgress(WorkspaceRunState{
				ProjectPath:     ws.ProjectPath,
				Phase:           phase,
				Step:            step,
				Completed:       completed,
				Total:           total,
				Err:             errStr,
				SkippedSharedDB: skippedSharedDB,
			})
		}
	}
	fail := func(step WorkspaceStepKind, err error) error {
		emit(WorkspaceError, step, err.Error())
		return err
	}

	// 1. Stop project scripts first.
	if hasScripts {
		emit(WorkspaceStopping, WorkspaceStepScripts, "")
		if err := req.StopScripts(slices.Clone(ws.Scripts)); err != nil {
			return fail(WorkspaceStepScripts, err)
		}
		completed++
	}

	// 2. Stop Docker Compose containers (non-destructive stop; keeps volumes).
	if hasCompose {
		emit(WorkspaceStopping, WorkspaceStepCompose, "")
		plan, err := PlanDockerCompose(ctx, r, env, req.DockerTarget, req.Compose, DockerStop)
		if err != nil {
			return fail(WorkspaceStepCompose, err)
		}
		plan.Env = slices.Clone(env)
		st := Execute(ctx, r, plan, journal, func(State) {})
		if st.Phase != Succeeded {
			return fail(WorkspaceStepCompose, planExecError(plan.Title, st))
		}
		completed++
	}

	// 3. Local DB service: never stop if shared with another running project or
	// active workspace, and never trigger a silent elevation prompt.
	if hasDB {
		emit(WorkspaceStopping, WorkspaceStepDB, "")
		if SharedDBInUse(ws.DBService, ws.DBSource, ws.ProjectPath, req.RunningProjects, req.ActiveWorkspaces) {
			skippedSharedDB = true
		} else if plan, ok := ServicePlan(ServiceStop, *req.DBServer, nil); ok && !planRequiresAdmin(plan) {
			plan.Env = slices.Clone(env)
			st := Execute(ctx, r, plan, journal, func(State) {})
			if st.Phase != Succeeded {
				return fail(WorkspaceStepDB, planExecError(plan.Title, st))
			}
		} else {
			skippedSharedDB = true
		}
		completed++
	}

	emit(WorkspaceIdle, "", "")
	return nil
}

func planRequiresAdmin(p Plan) bool {
	for _, s := range p.Steps {
		if s.Admin || s.Askpass {
			return true
		}
	}
	return false
}

func planExecError(title string, st State) error {
	if st.Err != "" {
		return errors.New(st.Err)
	}
	if st.Phase == Stopped {
		return fmt.Errorf("%s canceled", title)
	}
	return fmt.Errorf("%s failed (exit %d)", title, st.ExitCode)
}
