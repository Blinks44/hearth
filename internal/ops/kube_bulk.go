package ops

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/locales"
)

func kubeBulkDeletable(ref KubeResource) bool {
	return ref.path() != "" && ref.Kind != "Node" && ref.Kind != "Namespace"
}

// kubeDeletePriority orders mixed-kind deletions so controllers stop creating
// new objects before autoscalers, network routes, and config/secrets are removed.
func kubeDeletePriority(ref KubeResource) int {
	switch ref.Kind {
	case "Deployment", "StatefulSet", "DaemonSet":
		return 0
	case "CronJob":
		return 1
	case "Job", "ReplicaSet", "Pod":
		return 2
	case "HorizontalPodAutoscaler", "VerticalPodAutoscaler", "PodDisruptionBudget", "ResourceQuota", "LimitRange":
		return 3
	case "Ingress", "Service", "NetworkPolicy":
		return 4
	case "PersistentVolumeClaim", "ServiceAccount", "ConfigMap", "Secret":
		return 5
	default:
		// Custom resources (e.g. VPA or operator CRs) are removed alongside autoscalers/policies.
		return 3
	}
}

// PlanKubeBulk previews each exact target using one pinned context.
// Restart is limited to homogeneous Pods or Deployments; delete accepts any
// deletable resources (except Nodes and Namespaces) and orders mixed kinds safely.
func PlanKubeBulk(ctx context.Context, r run.Runner, env sysenv.Env, refs []KubeResource, restart bool) (Plan, error) {
	if len(refs) == 0 {
		return Plan{}, errors.New(locales.KubeResourceTarget())
	}
	first := refs[0]
	seen := make(map[string]bool, len(refs))
	allSameKind := true
	for _, ref := range refs {
		if ref.Context != first.Context || ref.Kubectl != first.Kubectl || seen[ref.UID] {
			return Plan{}, errors.New(locales.KubeResourceTarget())
		}
		if ref.Kind != first.Kind {
			allSameKind = false
		}
		if restart {
			if ref.path() == "" || ref.Kind != first.Kind || (ref.Kind != "Pod" && ref.Kind != "Deployment") {
				return Plan{}, errors.New(locales.KubeResourceTarget())
			}
		} else if !kubeBulkDeletable(ref) {
			return Plan{}, errors.New(locales.KubeResourceTarget())
		}
		seen[ref.UID] = true
	}
	ordered := slices.Clone(refs)
	if !restart && !allSameKind {
		slices.SortStableFunc(ordered, func(a, b KubeResource) int {
			return cmp.Or(
				cmp.Compare(kubeDeletePriority(a), kubeDeletePriority(b)),
				cmp.Compare(a.Kind, b.Kind),
				cmp.Compare(a.Namespace, b.Namespace),
				cmp.Compare(a.Name, b.Name),
			)
		})
	}
	k, hash, closeConfig, err := (resourceClient{cli: first.Kubectl, context: first.Context, env: env, runner: r}).pin(ctx, [32]byte{})
	if err != nil {
		return Plan{}, err
	}
	defer closeConfig()
	p := Plan{
		KubeBulk: true, Env: slices.Clone(env), Title: locales.KubeBulkDelete(),
		Why: locales.KubeBulkDeleteWhy(), Action: locales.KubeResourceDeleteAction(),
		Notes: []Note{{Title: locales.KubeResourceCascade(), Text: locales.KubeResourceDeleteData()}},
	}
	if allSameKind && first.Kind == "Pod" {
		p.Notes = append(p.Notes, Note{Title: locales.KubeBulkOwnedPods()})
	}
	if restart {
		p.Title, p.Why, p.Action = locales.KubeBulkRestart(), locales.KubeBulkRestartWhy(), locales.KubeRestartAction()
		p.Notes = nil
		if first.Kind == "Pod" {
			p.Title, p.Why, p.Action = locales.KubeBulkRecreate(), locales.KubeBulkRecreateWhy(), locales.KubeBulkRecreate()
		}
	}
	for _, ref := range ordered {
		change, err := k.planBulkTarget(ctx, ref, hash, restart)
		if err != nil {
			return Plan{}, fmt.Errorf("%s: %w", ref.label(), err)
		}
		p.Steps = append(p.Steps, Step{Kube: change, Argv: append([]string{ref.Kubectl, "--context=" + ref.Context}, change.command()...)})
	}
	return p, nil
}

func (k resourceClient) planBulkTarget(ctx context.Context, ref KubeResource, hash [32]byte, restart bool) (*KubeChange, error) {
	if restart && ref.Kind == "Deployment" {
		change, _, err := k.planRestart(ctx, ref, hash)
		return change, err
	}
	obj, err := k.read(ctx, ref)
	if err != nil {
		return nil, err
	}
	if !obj.matches(ref) || obj.metadata()["deletionTimestamp"] != nil {
		return nil, errors.New(locales.KubeResourceChanged())
	}
	if restart {
		status, _ := obj["status"].(map[string]any)
		if status["phase"] == "Succeeded" || status["phase"] == "Failed" {
			return nil, errors.New(locales.KubeBulkUnmanaged())
		}
		switch resourceController(obj)["kind"] {
		case "ReplicaSet", "StatefulSet", "DaemonSet", "ReplicationController":
		default:
			return nil, errors.New(locales.KubeBulkUnmanaged())
		}
	}
	change, err := k.planDelete(ctx, KubeDraft{Ref: ref, Version: obj.version(), config: hash})
	if err != nil {
		return nil, err
	}
	change.batchDelete = true
	return change, nil
}

func (m *KubeChange) UID() string { return m.draft.Ref.UID }

func (m *KubeChange) Context() string { return m.draft.Ref.Context }

func (m *KubeChange) DeletesResource() bool {
	if m.helm != nil {
		return m.helm.to.Revision == 0
	}
	return !m.createNamespace && m.want == nil && m.scale == nil &&
		len(m.patch) == 0 && !m.restart && m.rollback == nil &&
		m.drain == nil && m.jobName == "" && m.Manifests == nil
}

// executeKubeBulk runs targets independently and records each outcome.
func (e *execution) executeKubeBulk(ctx context.Context, r run.Runner, p Plan) State {
	first := p.Steps[0].Kube.draft
	ref := first.Ref
	k, _, closeConfig, err := (resourceClient{cli: ref.Kubectl, context: ref.Context, env: p.Env, runner: r}).pin(ctx, first.config)
	if err != nil {
		e.mu.Lock()
		e.state.StepDetails = make([]string, len(p.Steps))
		e.end(0, Skipped, NotVerified, -1, err.Error())
		e.mu.Unlock()
		e.emit()
		return e.snapshot()
	}
	defer closeConfig()
	return e.executeBulkSteps(ctx, p.Steps, locales.KubeBulkPartial(), func(step Step) (string, error) {
		e.printf("Kubernetes: %s (UID %s)\n", step.Kube.Resource(), step.Kube.UID())
		found, err := step.Kube.applyPinned(ctx, k, func() {
			e.mu.Lock()
			e.state.Phase = Verifying
			e.mu.Unlock()
			e.emit()
		})
		if err != nil {
			e.printf("%s: %s\n", step.Kube.Resource(), err.Error())
			return "", err
		}
		e.printf("%s: %s\n", step.Kube.Resource(), found)
		return found, nil
	})
}
