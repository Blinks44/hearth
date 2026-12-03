package ops

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/locales"
)

const localClusterActionTimeout = 10 * time.Minute

// LocalClusterContextName returns the default kubeconfig context name created
// by a local Kubernetes engine for a cluster/profile name.
func LocalClusterContextName(engine, name string) string {
	switch engine {
	case "kind":
		return "kind-" + name
	case "k3d":
		return "k3d-" + name
	case "minikube":
		return name
	case "colima":
		if name == "" || name == "default" {
			return "colima"
		}
		return "colima-" + name
	case "orbstack":
		return "orbstack"
	case "docker-desktop":
		return "docker-desktop"
	default:
		return name
	}
}

func localEngineLabel(engine string) string {
	switch engine {
	case "kind":
		return "kind"
	case "k3d":
		return "k3d"
	case "minikube":
		return "minikube"
	case "colima":
		return "Colima"
	case "orbstack":
		return "OrbStack"
	case "docker-desktop":
		return "Docker Desktop"
	default:
		return engine
	}
}

// LocalClusterCreatePlan builds a confirmed plan to create a local Kubernetes
// cluster via k3d, minikube, or Colima. kind clusters continue using
// KindCreatePlan (which supports multi-node worker configuration).
func LocalClusterCreatePlan(engine, cliPath, kubectlPath, name, from string, env sysenv.Env, r run.Runner) (Plan, error) {
	if cliPath == "" || !KindNameValid(name) {
		return Plan{}, errors.New(locales.KindNameInvalid())
	}
	var createArgv []string
	var undoArgv []string
	switch engine {
	case "k3d":
		createArgv = []string{cliPath, "cluster", "create", name, "--wait"}
		undoArgv = []string{cliPath, "cluster", "delete", name}
	case "minikube":
		createArgv = []string{cliPath, "start", "-p", name}
		undoArgv = []string{cliPath, "delete", "-p", name}
	case "colima":
		if name == "default" {
			createArgv = []string{cliPath, "start", "--kubernetes"}
		} else {
			createArgv = []string{cliPath, "start", "--profile", name, "--kubernetes"}
		}
	default:
		return Plan{}, fmt.Errorf("unsupported local cluster engine %q", engine)
	}

	label := localEngineLabel(engine)
	ctxName := LocalClusterContextName(engine, name)
	step := Step{Argv: createArgv, Timeout: kindTimeout}
	if len(undoArgv) > 0 {
		step.UndoAlways = true
		step.Undo = &Step{Argv: undoArgv, Timeout: 5 * time.Minute}
	}

	p := Plan{
		Title:   locales.KubeLocalStartTitle(label, name),
		Why:     locales.KubeLocalPlanWhy(label),
		Action:  locales.KubeLocalCreateAction(),
		Env:     append([]string{}, env...),
		Steps:   []Step{step},
		Changes: []string{locales.KindContextAdded(ctxName)},
	}
	restore := kubectlPath != "" && from != "" && from != ctxName
	if restore {
		p.Steps = append(p.Steps, Step{
			Argv:    []string{kubectlPath, "config", "use-context", "--", from},
			Timeout: time.Minute,
			Note:    locales.KindContextBack(from),
		})
		p.Changes = append(p.Changes, locales.KindContextKept(from))
	} else {
		p.Changes = append(p.Changes, locales.KindContextNow(ctxName))
	}
	p.Verify = func(ctx context.Context) (string, error) {
		if restore && r != nil {
			res, err := r.Run(ctx, run.Cmd{Args: []string{kubectlPath, "config", "current-context"}, Env: env, Timeout: time.Minute})
			if err != nil {
				return "", fmt.Errorf("check kubectl context: %w", err)
			}
			if strings.TrimSpace(string(res.Stdout)) != from {
				return "", errors.New(locales.KubeContextMismatch(from))
			}
		}
		return locales.KubeLocalVerified(label, name), nil
	}
	return p, nil
}

// LocalClusterActionPlan builds a confirmed plan to start, stop, or delete an
// existing local Kubernetes cluster managed by k3d, minikube, Colima, or OrbStack.
func LocalClusterActionPlan(engine, cliPath, action, name string, env sysenv.Env, _ run.Runner) (Plan, error) {
	if cliPath == "" || name == "" || strings.ContainsAny(name, "\x00\r\n") {
		return Plan{}, errors.New(locales.KindNameInvalid())
	}
	var argv []string
	var title, button string
	var notes []Note
	label := localEngineLabel(engine)

	switch action {
	case "start":
		title = locales.KubeLocalStartTitle(label, name)
		button = locales.KubeLocalStart()
		switch engine {
		case "k3d":
			argv = []string{cliPath, "cluster", "start", name}
		case "minikube":
			argv = []string{cliPath, "start", "-p", name}
		case "colima":
			if name == "default" {
				argv = []string{cliPath, "start", "--kubernetes"}
			} else {
				argv = []string{cliPath, "start", "--profile", name, "--kubernetes"}
			}
		case "orbstack":
			argv = []string{cliPath, "start", "k8s"}
		default:
			return Plan{}, fmt.Errorf("unsupported local cluster engine %q", engine)
		}
	case "stop":
		title = locales.KubeLocalStopTitle(label, name)
		button = locales.KubeLocalStop()
		switch engine {
		case "k3d":
			argv = []string{cliPath, "cluster", "stop", name}
		case "minikube":
			argv = []string{cliPath, "stop", "-p", name}
		case "colima":
			if name == "default" {
				argv = []string{cliPath, "stop"}
			} else {
				argv = []string{cliPath, "stop", "--profile", name}
			}
		case "orbstack":
			argv = []string{cliPath, "stop", "k8s"}
		default:
			return Plan{}, fmt.Errorf("unsupported local cluster engine %q", engine)
		}
	case "delete":
		title = locales.KubeLocalDeleteTitle(label, name)
		button = locales.KubeLocalDelete()
		notes = append(notes, Note{Title: locales.KindDataLost(), Text: locales.KindDataLostText(name)})
		switch engine {
		case "k3d":
			argv = []string{cliPath, "cluster", "delete", name}
		case "minikube":
			argv = []string{cliPath, "delete", "-p", name}
		case "colima":
			if name == "default" {
				argv = []string{cliPath, "delete", "--force"}
			} else {
				argv = []string{cliPath, "delete", "--profile", name, "--force"}
			}
		default:
			return Plan{}, fmt.Errorf("delete is not supported for engine %q", engine)
		}
	default:
		return Plan{}, fmt.Errorf("unsupported local cluster action %q", action)
	}

	p := Plan{
		Title:   title,
		Why:     locales.KubeLocalPlanWhy(label),
		Action:  button,
		Env:     append([]string{}, env...),
		Steps:   []Step{{Argv: argv, Timeout: localClusterActionTimeout}},
		Notes:   notes,
		Changes: []string{title},
		Verify: func(context.Context) (string, error) {
			return locales.KubeLocalVerified(label, name), nil
		},
	}
	return p, nil
}
