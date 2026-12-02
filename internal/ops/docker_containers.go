package ops

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Blinks44/hearth/internal/docker"
	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/locales"
)

type DockerAction string

const (
	DockerStart          DockerAction = "start"
	DockerStop           DockerAction = "stop"
	DockerPause          DockerAction = "pause"
	DockerUnpause        DockerAction = "unpause"
	DockerRestart        DockerAction = "restart"
	DockerRemove         DockerAction = "rm"
	DockerUp             DockerAction = "up"
	DockerUpBuild        DockerAction = "up-build"
	DockerRebuildNoCache DockerAction = "rebuild-no-cache"
	DockerRecreate       DockerAction = "recreate"
	DockerDown           DockerAction = "down"
	DockerDownVolumes    DockerAction = "down-volumes"
	DockerPull           DockerAction = "pull"
)

func (action DockerAction) Label() string {
	switch action {
	case DockerStart:
		return locales.DockerContainerStart()
	case DockerStop:
		return locales.DockerContainerStop()
	case DockerPause:
		return locales.DockerContainerPause()
	case DockerUnpause:
		return locales.DockerContainerUnpause()
	case DockerRestart:
		return locales.DockerContainerRestart()
	case DockerRemove:
		return locales.DockerContainerRemove()
	case DockerUp:
		return locales.DockerComposeUp()
	case DockerUpBuild:
		return locales.DockerComposeUpBuild()
	case DockerRebuildNoCache:
		return locales.DockerComposeRebuildNoCache()
	case DockerRecreate:
		return locales.DockerComposeRecreate()
	case DockerDown:
		return locales.DockerComposeDown()
	case DockerDownVolumes:
		return locales.DockerComposeDownVolumes()
	case DockerPull:
		return locales.DockerComposePull()
	default:
		return ""
	}
}

func (action DockerAction) Applies(c docker.Container) bool {
	switch action {
	case DockerStart:
		return c.State.Status == "created" || c.State.Status == "exited"
	case DockerStop, DockerRestart:
		return c.Active() && c.State.Status != "paused"
	case DockerPause:
		return c.State.Status == "running"
	case DockerUnpause:
		return c.State.Status == "paused"
	case DockerRemove:
		return c.State.Status != "removing" && c.State.Status != "paused"
	default:
		return false
	}
}

type dockerContainerChange struct {
	action DockerAction
	target docker.Target
	item   docker.Container
}

func PlanDockerContainers(target docker.Target, env sysenv.Env, items []docker.Container, action DockerAction) (Plan, error) {
	if target.Docker == "" || target.Endpoint == "" || len(items) == 0 {
		return Plan{}, errors.New(locales.DockerContainerChanged())
	}
	label := action.Label()
	p := Plan{
		Title: locales.DockerContainerPlan(label, len(items), target.Context),
		Why:   locales.DockerContainerScope(), Action: label, Env: slices.Clone(env), DockerAction: action,
	}
	if action == DockerRemove {
		p.Notes = append(p.Notes, Note{Title: locales.DockerContainerRemoveNote(), Text: locales.DockerVolumesStay()})
	}
	seen := make(map[string]bool, len(items))
	for _, item := range items {
		if !action.Applies(item) || !docker.ContainerID(item.ID) || seen[item.ID] {
			return Plan{}, errors.New(locales.DockerContainerChanged())
		}
		seen[item.ID] = true
		change := &dockerContainerChange{action: action, target: target, item: item}
		p.Steps = append(p.Steps, Step{
			Argv: change.command(env, action).Args, Note: item.Name, dockerContainer: change,
		})
	}
	return p, nil
}

func (m *dockerContainerChange) command(env sysenv.Env, action DockerAction) run.Cmd {
	cmd := m.target.Command(env, "container", string(action), "--", m.item.ID)
	cmd.Timeout = time.Minute
	return cmd
}

func (m *dockerContainerChange) apply(ctx context.Context, r run.Runner, env sysenv.Env) error {
	ids := []string{m.item.ID}
	got, err := docker.InspectContainers(ctx, r, env, m.target, ids)
	if err != nil {
		return err
	}
	if len(got) != 1 || got[0].ID != m.item.ID || got[0].Name != m.item.Name || !m.action.Applies(got[0]) ||
		m.action == DockerRemove && got[0].Active() != m.item.Active() {
		return errors.New(locales.DockerContainerChanged())
	}
	if m.action == DockerRemove && got[0].Active() {
		if err := runDockerAction(ctx, r, m.command(env, DockerStop)); err != nil {
			return err
		}
	}
	if err := runDockerAction(ctx, r, m.command(env, m.action)); err != nil {
		return err
	}
	next, err := docker.InspectContainers(ctx, r, env, m.target, ids)
	if err != nil {
		return err
	}
	if m.action == DockerRemove && len(next) == 0 {
		return nil
	}
	if len(next) == 1 && next[0].ID == m.item.ID {
		switch m.action {
		case DockerStop:
			if !next[0].Active() {
				return nil
			}
		case DockerPause:
			if next[0].State.Status == "paused" {
				return nil
			}
		case DockerUnpause:
			if next[0].State.Status == "running" {
				return nil
			}
		case DockerStart, DockerRestart:
			if next[0].State.Status == "running" && (m.action == DockerStart || next[0].State.StartedAt.After(got[0].State.StartedAt)) {
				return nil
			}
		}
	}
	return errors.New(locales.DockerContainerCheck())
}

func runDockerAction(ctx context.Context, r run.Runner, cmd run.Cmd) error {
	res, err := r.Run(ctx, cmd)
	if err != nil {
		return fmt.Errorf("docker: %w", err)
	}
	if res.ExitCode != 0 {
		return fmt.Errorf("docker: %s (exit %d)", strings.TrimSpace(string(res.Stderr)), res.ExitCode)
	}
	return nil
}

func (e *execution) executeDockerContainers(ctx context.Context, r run.Runner, p Plan) State {
	e.state.StepDetails = make([]string, len(p.Steps))
	failed := false
	for i, step := range p.Steps {
		if ctx.Err() != nil {
			e.end(i, Skipped, Stopped, -1, "")
			e.emit()
			return e.snapshot()
		}
		e.state.Current, e.state.Steps[i] = i, Busy
		e.printf("$ %s\n", Command(step.Shown()))
		e.emit()
		err := step.dockerContainer.apply(ctx, r, p.Env)
		e.state.Steps[i] = Done
		if err != nil {
			failed = true
			e.state.Steps[i], e.state.StepDetails[i] = StepFailed, err.Error()
			if ctx.Err() != nil {
				e.state.Steps[i] = StepStopped
			}
			e.printf("%s: %s\n", step.Note, err)
		}
		e.emit()
	}
	switch {
	case ctx.Err() != nil:
		e.state.Phase = Stopped
	case failed:
		e.state.Phase, e.state.Err = NotVerified, locales.DockerContainerPartial()
	default:
		e.state.Phase = Succeeded
	}
	e.emit()
	return e.snapshot()
}

// ComposeUpOptions configures flags, profiles and services for docker compose up.
type ComposeUpOptions struct {
	Build         bool
	ForceRecreate bool
	RemoveOrphans bool
	PullAlways    bool
	Profiles      []string
	Services      []string
}

// Empty reports whether no optional flags, profiles or service filters are set.
func (o ComposeUpOptions) Empty() bool {
	return !o.Build && !o.ForceRecreate && !o.RemoveOrphans && !o.PullAlways &&
		len(o.Profiles) == 0 && len(o.Services) == 0
}

// ValidComposeName validates a Docker Compose profile or service identifier.
func ValidComposeName(name string) bool {
	if name == "" || strings.HasPrefix(name, "-") {
		return false
	}
	for _, r := range name {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '.' || r == '-' {
			continue
		}
		return false
	}
	return true
}

func cleanComposeNames(names []string) ([]string, bool) {
	if len(names) == 0 {
		return nil, true
	}
	out := make([]string, 0, len(names))
	for _, raw := range names {
		name := strings.TrimSpace(raw)
		if !ValidComposeName(name) {
			return nil, false
		}
		if !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out, true
}

// PreviewCommand returns a readable summary of the docker compose up command
// corresponding to o (for tooltips and option popover previews).
func (o ComposeUpOptions) PreviewCommand() string {
	args := []string{"docker", "compose"}
	if profiles, ok := cleanComposeNames(o.Profiles); ok {
		for _, p := range profiles {
			args = append(args, "--profile", p)
		}
	}
	args = append(args, "up", "-d")
	if o.Build {
		args = append(args, "--build")
	}
	if o.ForceRecreate {
		args = append(args, "--force-recreate")
	}
	if o.RemoveOrphans {
		args = append(args, "--remove-orphans")
	}
	if o.PullAlways {
		args = append(args, "--pull", "always")
	}
	if services, ok := cleanComposeNames(o.Services); ok && len(services) > 0 {
		args = append(args, services...)
	}
	return strings.Join(args, " ")
}

// PlanDockerCompose pins the engine, files and project directory. A known
// Compose name comes from the engine; when bringing up a Hearth project,
// Compose resolves the name from its file and environment.
func PlanDockerCompose(ctx context.Context, r run.Runner, env sysenv.Env, target docker.Target,
	project docker.ComposeProject, action DockerAction) (Plan, error) {
	return PlanDockerComposeService(ctx, r, env, target, project, "", action)
}

// PlanDockerComposeUp plans a docker compose up -d command with explicit flags,
// profiles and optional service filter.
func PlanDockerComposeUp(ctx context.Context, r run.Runner, env sysenv.Env, target docker.Target,
	project docker.ComposeProject, opts ComposeUpOptions) (Plan, error) {
	profiles, ok := cleanComposeNames(opts.Profiles)
	if !ok {
		return Plan{}, errors.New(locales.DockerComposeMissing())
	}
	services, ok := cleanComposeNames(opts.Services)
	if !ok {
		return Plan{}, errors.New(locales.DockerComposeMissing())
	}
	opts.Profiles, opts.Services = profiles, services
	action := DockerUp
	if opts.Build && !opts.ForceRecreate && !opts.RemoveOrphans && !opts.PullAlways && len(opts.Profiles) == 0 && len(opts.Services) == 0 {
		action = DockerUpBuild
	}
	return planDockerCompose(ctx, r, env, target, project, "", action, &opts)
}

// PlanDockerComposeService plans a Compose action for the whole stack (when
// service is "") or a single Compose service.
func PlanDockerComposeService(ctx context.Context, r run.Runner, env sysenv.Env, target docker.Target,
	project docker.ComposeProject, service string, action DockerAction) (Plan, error) {
	return planDockerCompose(ctx, r, env, target, project, service, action, nil)
}

func planDockerCompose(ctx context.Context, r run.Runner, env sysenv.Env, target docker.Target,
	project docker.ComposeProject, service string, action DockerAction, upOpts *ComposeUpOptions) (Plan, error) {
	if service != "" && (!ValidComposeName(service) ||
		action == DockerDown || action == DockerDownVolumes || action == DockerRemove) {
		return Plan{}, errors.New(locales.DockerComposeMissing())
	}
	allowUnnamed := action == DockerUp || action == DockerUpBuild || action == DockerRebuildNoCache ||
		action == DockerRecreate || action == DockerStop || action == DockerDown ||
		action == DockerDownVolumes || action == DockerPull || action == DockerRestart
	if target.Docker == "" || target.Endpoint == "" || !filepath.IsAbs(project.Dir) || project.Files == "" ||
		(project.Name == "" && !allowUnnamed) || action.Label() == "" {
		return Plan{}, errors.New(locales.DockerComposeMissing())
	}
	base := []string{"compose", "--project-directory", project.Dir}
	if project.Name != "" {
		base = append(base, "-p", project.Name)
	}
	files := strings.Split(project.Files, ",")
	if project.Name == "" {
		files = []string{project.Files}
		for _, name := range []string{"compose.override.yaml", "compose.override.yml", "docker-compose.override.yml", "docker-compose.override.yaml"} {
			path := filepath.Join(project.Dir, name)
			if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
				files = append(files, path)
				break
			}
		}
	}
	for _, file := range files {
		if !filepath.IsAbs(file) {
			return Plan{}, errors.New(locales.DockerComposeMissing())
		}
		base = append(base, "-f", file)
	}
	if upOpts != nil {
		for _, prof := range upOpts.Profiles {
			base = append(base, "--profile", prof)
		}
	}
	configCmd := target.Command(env, append(slices.Clone(base), "config", "--format", "json")...)
	configCmd.Dir = project.Dir
	readConfig := func(ctx context.Context) (string, [sha256.Size]byte, error) {
		result, err := r.Run(ctx, configCmd)
		defer clear(result.Stdout)
		if err != nil {
			return "", [sha256.Size]byte{}, fmt.Errorf("compose config: %w", err)
		}
		var config struct{ Name string }
		if result.ExitCode != 0 || result.Truncated || json.Unmarshal(result.Stdout, &config) != nil || config.Name == "" {
			return "", [sha256.Size]byte{}, errors.New(locales.DockerComposeConfig())
		}
		// Only the fingerprint survives planning. docker compose config can
		// include secrets from the environment and service env files.
		return config.Name, sha256.Sum256(result.Stdout), nil
	}
	name, configHash, err := readConfig(ctx)
	if err != nil {
		return Plan{}, err
	}
	if project.Name == "" {
		project.Name, project.Files = name, strings.Join(files, ",")
		base = append(base, "-p", name)
	} else if project.Name != name {
		return Plan{}, errors.New(locales.DockerComposeChanged())
	}

	readProject := func(ctx context.Context) ([]docker.Container, error) {
		for _, file := range files {
			info, err := os.Stat(file)
			if err != nil {
				return nil, fmt.Errorf("compose file: %w", err)
			}
			if !info.Mode().IsRegular() {
				return nil, errors.New(locales.DockerComposeMissing())
			}
		}
		items, err := docker.ReadContainers(ctx, r, env, target)
		if err != nil {
			return nil, err
		}
		var scoped []docker.Container
		for _, c := range items {
			if c.Compose.Name != project.Name {
				continue
			}
			if c.Compose != project {
				return nil, errors.New(locales.DockerComposeChanged())
			}
			scoped = append(scoped, c)
		}
		return scoped, nil
	}
	items, err := readProject(ctx)
	if err != nil {
		return Plan{}, err
	}
	check := func(ctx context.Context) error {
		_, currentHash, err := readConfig(ctx)
		if err != nil {
			return err
		}
		if currentHash != configHash {
			return errors.New(locales.DockerComposeConfigChanged())
		}
		next, err := readProject(ctx)
		if err != nil {
			return err
		}
		if !slices.EqualFunc(items, next, func(a, b docker.Container) bool { return a.ID == b.ID && a.Name == b.Name }) {
			return errors.New(locales.DockerContainerChanged())
		}
		return nil
	}

	label := action.Label()
	why := locales.DockerContainerScope()
	notes := []Note{{Title: target.Context, Text: project.Dir}}
	var steps []Step
	var cmdEnv sysenv.Env
	addStep := func(extra ...string) {
		args := append(slices.Clone(base), extra...)
		if service != "" {
			args = append(args, service)
		}
		cmd := target.Command(env, args...)
		cmdEnv = cmd.Env
		steps = append(steps, Step{Argv: cmd.Args, Dir: project.Dir, Timeout: 10 * time.Minute})
	}
	if upOpts != nil {
		extra := []string{"up", "-d"}
		if upOpts.Build {
			extra = append(extra, "--build")
		}
		if upOpts.ForceRecreate {
			extra = append(extra, "--force-recreate")
		}
		if upOpts.RemoveOrphans {
			extra = append(extra, "--remove-orphans")
		}
		if upOpts.PullAlways {
			extra = append(extra, "--pull", "always")
		}
		if len(upOpts.Services) > 0 {
			extra = append(extra, upOpts.Services...)
		}
		if upOpts.Build {
			why = locales.DockerComposeUpBuildWhy()
		}
		addStep(extra...)
	} else {
		switch action {
		case DockerPull:
			why = locales.DockerComposePullWhy()
			addStep("pull")
		case DockerUp:
			addStep("up", "-d")
		case DockerUpBuild:
			why = locales.DockerComposeUpBuildWhy()
			addStep("up", "-d", "--build")
		case DockerRebuildNoCache:
			why = locales.DockerComposeRebuildNoCacheWhy()
			addStep("build", "--no-cache")
			addStep("up", "-d", "--force-recreate")
		case DockerRecreate:
			why = locales.DockerComposeRecreateWhy()
			addStep("up", "-d", "--force-recreate")
		case DockerDownVolumes:
			why = locales.DockerComposeDownVolumesWhy()
			notes = append(notes, Note{Title: locales.DockerComposeDownVolumesWarn()})
			if len(items) > 0 {
				names := make([]string, 0, len(items))
				for _, item := range items {
					names = append(names, item.Name)
				}
				notes = append(notes, Note{Title: locales.DockerComposeDownRemoved(), Text: strings.Join(names, ", ")})
			}
			args := append(slices.Clone(base), "down", "-v")
			cmd := target.Command(env, args...)
			cmdEnv = cmd.Env
			steps = append(steps, Step{Argv: cmd.Args, Dir: project.Dir, Timeout: 5 * time.Minute})
		case DockerDown, DockerRemove:
			why = locales.DockerComposeDownWhy()
			names := make([]string, 0, len(items))
			for _, item := range items {
				names = append(names, item.Name)
			}
			notes = append(notes, Note{Title: locales.DockerVolumesStay()},
				Note{Title: locales.DockerComposeDownRemoved(), Text: strings.Join(names, ", ")})
			action = DockerDown
			addStep("down")
		default:
			addStep(string(action))
		}
	}
	targetTitle := project.Name
	if service != "" {
		targetTitle = project.Name + " / " + service
	} else if upOpts != nil && len(upOpts.Services) > 0 {
		targetTitle = project.Name + " / " + strings.Join(upOpts.Services, ", ")
	}
	return Plan{
		Title: label + " " + targetTitle, Why: why, Action: label, Notes: notes, Before: check, DockerAction: action,
		Env: cmdEnv, Steps: steps,
	}, nil
}
