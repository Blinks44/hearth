package kube

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/Blinks44/hearth/internal/detect"
	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/sysenv"
)

// CleanupItem is a deletable namespaced Kubernetes resource returned by a
// filter scan or related-resource lookup. It never carries Secret values.
type CleanupItem struct {
	Kind       string
	APIGroup   string
	APIVersion string
	Plural     string
	Namespace  string
	Name       string
	UID        string
	Detail     string
	Selected   bool
}

// CleanupScan is the read-only result of scanning a namespace for deletable
// resources matching a filter or related to a workload.
type CleanupScan struct {
	Items    []CleanupItem
	Warnings []string
}

type cleanupKindSpec struct {
	kind       string
	apiGroup   string
	apiVersion string
	plural     string
	optional   bool // silently skip when cluster lacks this CRD
}

var cleanupStandardKinds = []cleanupKindSpec{
	{kind: "Deployment", apiGroup: "apps", apiVersion: "v1", plural: "deployments"},
	{kind: "StatefulSet", apiGroup: "apps", apiVersion: "v1", plural: "statefulsets"},
	{kind: "DaemonSet", apiGroup: "apps", apiVersion: "v1", plural: "daemonsets"},
	{kind: "CronJob", apiGroup: "batch", apiVersion: "v1", plural: "cronjobs"},
	{kind: "Job", apiGroup: "batch", apiVersion: "v1", plural: "jobs"},
	{kind: "HorizontalPodAutoscaler", apiGroup: "autoscaling", apiVersion: "v2", plural: "horizontalpodautoscalers"},
	{kind: "VerticalPodAutoscaler", apiGroup: "autoscaling.k8s.io", apiVersion: "v1", plural: "verticalpodautoscalers", optional: true},
	{kind: "PodDisruptionBudget", apiGroup: "policy", apiVersion: "v1", plural: "poddisruptionbudgets"},
	{kind: "ResourceQuota", apiGroup: "", apiVersion: "v1", plural: "resourcequotas"},
	{kind: "LimitRange", apiGroup: "", apiVersion: "v1", plural: "limitranges"},
	{kind: "Ingress", apiGroup: "networking.k8s.io", apiVersion: "v1", plural: "ingresses"},
	{kind: "Service", apiGroup: "", apiVersion: "v1", plural: "services"},
	{kind: "NetworkPolicy", apiGroup: "networking.k8s.io", apiVersion: "v1", plural: "networkpolicies"},
	{kind: "PersistentVolumeClaim", apiGroup: "", apiVersion: "v1", plural: "persistentvolumeclaims"},
	{kind: "ConfigMap", apiGroup: "", apiVersion: "v1", plural: "configmaps"},
	{kind: "Secret", apiGroup: "", apiVersion: "v1", plural: "secrets"},
}

func (s cleanupKindSpec) resourceArg() string {
	if s.apiGroup == "" {
		return s.plural
	}
	return s.plural + "." + s.apiVersion + "." + s.apiGroup
}

func cleanupPriority(kind string) int {
	switch kind {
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
		return 3
	}
}

func sortCleanupItems(items []CleanupItem) {
	slices.SortStableFunc(items, func(a, b CleanupItem) int {
		return cmp.Or(
			cmp.Compare(cleanupPriority(a.Kind), cleanupPriority(b.Kind)),
			cmp.Compare(a.Kind, b.Kind),
			cmp.Compare(a.Namespace, b.Namespace),
			cmp.Compare(a.Name, b.Name),
		)
	})
}

// metadataTemplate reads only object metadata and secret type, never Secret data.
const cleanupMetadataTemplate = `go-template={{range .items}}{{printf "%s\t%s\t%s\t%s\t" .metadata.name .metadata.uid (or .metadata.deletionTimestamp "") (or .type "")}}{{range $k,$v := .metadata.labels}}{{printf "%s=%s," $k $v}}{{end}}{{"\n"}}{{end}}`

type cleanupMetaRow struct {
	name       string
	uid        string
	deleting   bool
	secretType string
	labels     map[string]string
}

func isMissingResourceType(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "the server doesn't have a resource type") ||
		strings.Contains(msg, "no matches for kind") ||
		strings.Contains(msg, "the server could not find the requested resource")
}

func listCleanupMeta(ctx context.Context, r run.Runner, env sysenv.Env, t Target, namespace string, spec cleanupKindSpec) ([]cleanupMetaRow, error) {
	if t.Kubectl == "" {
		return nil, &Error{Access: detect.KubeAccess{Detail: "kubectl is required"}}
	}
	args := []string{
		t.Kubectl, "--context=" + t.Context, "--request-timeout=15s",
		"get", spec.resourceArg(), "--namespace=" + namespace, "--ignore-not-found",
		"-o", cleanupMetadataTemplate,
	}
	out, err := r.Run(ctx, run.Cmd{Args: args, Env: env, Timeout: timeout, MaxOutput: 4 << 20})
	if err != nil {
		return nil, fmt.Errorf("kubectl get %s: %w", spec.kind, err)
	}
	if out.ExitCode != 0 {
		detail := strings.TrimSpace(string(out.Stderr))
		if spec.kind == "Secret" && !strings.Contains(strings.ToLower(detail), "forbidden") {
			return nil, fmt.Errorf("kubectl get Secret: failed")
		}
		return nil, &Error{command: "kubectl get " + spec.kind, Access: detect.KubeFailure(detail)}
	}
	var rows []cleanupMetaRow
	for line := range strings.SplitSeq(strings.TrimRight(string(out.Stdout), "\n"), "\n") {
		if line == "" {
			continue
		}
		parts := strings.Split(line, "\t")
		if len(parts) < 5 || parts[0] == "" || parts[1] == "" {
			continue
		}
		deleting := parts[2] != "" && parts[2] != "<no value>"
		secType := parts[3]
		if secType == "<no value>" {
			secType = ""
		}
		labels := make(map[string]string)
		for pair := range strings.SplitSeq(parts[4], ",") {
			if k, v, ok := strings.Cut(pair, "="); ok && k != "" {
				labels[k] = v
			}
		}
		rows = append(rows, cleanupMetaRow{
			name:       parts[0],
			uid:        parts[1],
			deleting:   deleting,
			secretType: secType,
			labels:     labels,
		})
	}
	return rows, nil
}

func parseCleanupQuery(raw string) (labelKey, labelVal string, isLabel bool, sub string) {
	q := strings.TrimSpace(raw)
	if q == "" {
		return "", "", false, ""
	}
	if !strings.ContainsAny(q, " \t") {
		if k, v, ok := strings.Cut(q, "="); ok && k != "" {
			return k, v, true, ""
		}
	}
	return "", "", false, strings.ToLower(q)
}

func matchesCleanupQuery(row cleanupMetaRow, labelKey, labelVal string, isLabel bool, sub string) bool {
	if isLabel {
		v, ok := row.labels[labelKey]
		if !ok {
			return false
		}
		return labelVal == "" || v == labelVal
	}
	return strings.Contains(strings.ToLower(row.name), sub)
}

func skipCleanupSecret(secretType string) bool {
	return secretType == "helm.sh/release.v1" || secretType == "kubernetes.io/service-account-token"
}

// SearchCleanup scans a single namespace for deletable resources matching query
// (substring on name, or label selector key=value). A failing kind records a
// warning without aborting the rest of the scan.
func SearchCleanup(ctx context.Context, r run.Runner, env sysenv.Env, t Target, namespace, query string, extraCRDs []CustomDefinition) (CleanupScan, error) {
	labelKey, labelVal, isLabel, sub := parseCleanupQuery(query)
	if !isLabel && sub == "" {
		return CleanupScan{}, errors.New("enter a resource name or label filter")
	}
	if namespace == "" {
		return CleanupScan{}, errors.New("select a single namespace first")
	}
	if t.Kubectl == "" {
		return CleanupScan{}, &Error{Access: detect.KubeAccess{Detail: "kubectl is required"}}
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	specs := slices.Clone(cleanupStandardKinds)
	seen := make(map[string]bool, len(specs))
	for _, sp := range specs {
		seen[sp.plural+"."+sp.apiGroup] = true
	}
	for _, def := range extraCRDs {
		if !def.valid() || !def.Namespaced() {
			continue
		}
		key := def.Names.Plural + "." + def.Group
		if seen[key] {
			continue
		}
		seen[key] = true
		specs = append(specs, cleanupKindSpec{
			kind:       def.Names.Kind,
			apiGroup:   def.Group,
			apiVersion: def.Version().Name,
			plural:     def.Names.Plural,
			optional:   true,
		})
	}

	var (
		mu       sync.Mutex
		scan     CleanupScan
		wg       sync.WaitGroup
		sem      = make(chan struct{}, 6)
		seenUIDs = make(map[string]bool)
	)
	for _, spec := range specs {
		wg.Go(func() {
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				return
			}
			rows, err := listCleanupMeta(ctx, r, env, t, namespace, spec)
			if err != nil {
				if spec.optional && isMissingResourceType(err) {
					return
				}
				mu.Lock()
				scan.Warnings = append(scan.Warnings, spec.kind)
				mu.Unlock()
				return
			}
			var matched []CleanupItem
			for _, row := range rows {
				if row.deleting {
					continue
				}
				if spec.kind == "Secret" && skipCleanupSecret(row.secretType) {
					continue
				}
				if !matchesCleanupQuery(row, labelKey, labelVal, isLabel, sub) {
					continue
				}
				item := CleanupItem{
					Kind:      spec.kind,
					Namespace: namespace,
					Name:      row.name,
					UID:       row.uid,
					Selected:  true,
				}
				if spec.optional {
					item.APIGroup = spec.apiGroup
					item.APIVersion = spec.apiVersion
					item.Plural = spec.plural
				}
				matched = append(matched, item)
			}
			if len(matched) == 0 {
				return
			}
			mu.Lock()
			for _, item := range matched {
				if !seenUIDs[item.UID] {
					seenUIDs[item.UID] = true
					scan.Items = append(scan.Items, item)
				}
			}
			mu.Unlock()
		})
	}
	wg.Wait()
	sortCleanupItems(scan.Items)
	slices.Sort(scan.Warnings)
	return scan, nil
}

// RelatedCleanup finds deletable resources related to a workload (Deployment,
// StatefulSet, DaemonSet, or CronJob) in the same namespace: HPA, VPA, owned
// Jobs, matching Services, Ingresses targeting those Services, matching PDBs,
// and referenced ConfigMaps, Secrets, and PVCs. Secret values are never read.
func RelatedCleanup(ctx context.Context, r run.Runner, env sysenv.Env, t Target, root CleanupItem) (CleanupScan, error) {
	if root.Namespace == "" || root.Name == "" || root.UID == "" {
		return CleanupScan{}, errors.New("select a workload first")
	}
	if t.Kubectl == "" {
		return CleanupScan{}, &Error{Access: detect.KubeAccess{Detail: "kubectl is required"}}
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	var workloadResource string
	switch root.Kind {
	case "Deployment":
		workloadResource = "deployments.apps"
	case "StatefulSet":
		workloadResource = "statefulsets.apps"
	case "DaemonSet":
		workloadResource = "daemonsets.apps"
	case "CronJob":
		workloadResource = "cronjobs.batch"
	default:
		return CleanupScan{}, fmt.Errorf("related cleanup is not supported for %s", root.Kind)
	}

	var rawWorkload struct {
		Metadata struct {
			UID string `json:"uid"`
		} `json:"metadata"`
		Spec struct {
			Template struct {
				Metadata struct {
					Labels map[string]string `json:"labels"`
				} `json:"metadata"`
				Spec podSpec `json:"spec"`
			} `json:"template"`
			JobTemplate struct {
				Spec struct {
					Template struct {
						Metadata struct {
							Labels map[string]string `json:"labels"`
						} `json:"metadata"`
						Spec podSpec `json:"spec"`
					} `json:"template"`
				} `json:"spec"`
			} `json:"jobTemplate"`
		} `json:"spec"`
	}
	if err := get(ctx, r, env, t, []string{workloadResource, root.Name, "--namespace=" + root.Namespace}, &rawWorkload); err != nil {
		return CleanupScan{}, err
	}

	podLabels := rawWorkload.Spec.Template.Metadata.Labels
	spec := rawWorkload.Spec.Template.Spec
	if root.Kind == "CronJob" {
		podLabels = rawWorkload.Spec.JobTemplate.Spec.Template.Metadata.Labels
		spec = rawWorkload.Spec.JobTemplate.Spec.Template.Spec
	}

	refs := podSpecReferences(root.Namespace, root.Name, spec)
	wantCMs := make(map[string]string)
	wantSecrets := make(map[string]string)
	wantPVCs := make(map[string]string)
	for _, ref := range refs {
		switch ref.Kind {
		case "ConfigMap":
			if _, exists := wantCMs[ref.Name]; !exists {
				wantCMs[ref.Name] = ref.Detail
			}
		case "Secret":
			if _, exists := wantSecrets[ref.Name]; !exists {
				wantSecrets[ref.Name] = ref.Detail
			}
		case "PersistentVolumeClaim":
			if _, exists := wantPVCs[ref.Name]; !exists {
				wantPVCs[ref.Name] = ref.Detail
			}
		}
	}

	root.Selected = true
	var (
		mu       sync.Mutex
		scan     = CleanupScan{Items: []CleanupItem{root}}
		seenUIDs = map[string]bool{root.UID: true}
		wg       sync.WaitGroup
	)
	addItem := func(item CleanupItem) {
		if item.UID == "" {
			return
		}
		mu.Lock()
		if !seenUIDs[item.UID] {
			seenUIDs[item.UID] = true
			scan.Items = append(scan.Items, item)
		}
		mu.Unlock()
	}
	addWarning := func(kind string) {
		mu.Lock()
		scan.Warnings = append(scan.Warnings, kind)
		mu.Unlock()
	}

	// 1. HPA targeting this workload.
	if root.Kind == "Deployment" || root.Kind == "StatefulSet" {
		wg.Go(func() {
			tNS := t
			tNS.Namespaces = []string{root.Namespace}
			hpas, err := readPolicyResources(ctx, r, env, tNS, Autoscalers)
			if err != nil {
				addWarning("HorizontalPodAutoscaler")
				return
			}
			for _, item := range hpas {
				if item.Deleting || item.Autoscaler == nil {
					continue
				}
				if item.Autoscaler.Target.Targets(root.Kind, root.Name) {
					addItem(CleanupItem{
						Kind: "HorizontalPodAutoscaler", Namespace: item.Namespace,
						Name: item.Name, UID: item.UID, Detail: "HPA target", Selected: true,
					})
				}
			}
		})
	}

	// 2. VPA targeting this workload (optional CRD).
	if root.Kind != "CronJob" {
		wg.Go(func() {
			var list struct {
				Items []struct {
					meta
					Spec struct {
						TargetRef ScaleTarget `json:"targetRef"`
					} `json:"spec"`
				} `json:"items"`
			}
			err := get(ctx, r, env, t, []string{"verticalpodautoscalers.v1.autoscaling.k8s.io", "--namespace=" + root.Namespace}, &list)
			if err != nil {
				if !isMissingResourceType(err) {
					addWarning("VerticalPodAutoscaler")
				}
				return
			}
			for _, vpa := range list.Items {
				if !vpa.Metadata.DeletionTimestamp.IsZero() {
					continue
				}
				if vpa.Spec.TargetRef.Kind == root.Kind && vpa.Spec.TargetRef.Name == root.Name {
					addItem(CleanupItem{
						Kind: "VerticalPodAutoscaler", APIGroup: "autoscaling.k8s.io",
						APIVersion: "v1", Plural: "verticalpodautoscalers",
						Namespace: root.Namespace, Name: vpa.Metadata.Name, UID: vpa.Metadata.UID,
						Detail: "VPA target", Selected: true,
					})
				}
			}
		})
	}

	// 3. Jobs owned by this CronJob.
	if root.Kind == "CronJob" {
		wg.Go(func() {
			var list struct {
				Items []meta `json:"items"`
			}
			if err := get(ctx, r, env, t, []string{"jobs.batch", "--namespace=" + root.Namespace}, &list); err != nil {
				addWarning("Job")
				return
			}
			for _, job := range list.Items {
				if !job.Metadata.DeletionTimestamp.IsZero() {
					continue
				}
				if job.controllerUID() == root.UID {
					addItem(CleanupItem{
						Kind: "Job", Namespace: root.Namespace, Name: job.Metadata.Name,
						UID: job.Metadata.UID, Detail: "CronJob run", Selected: true,
					})
				}
			}
		})
	}

	// 4. Services selecting this workload's pods, plus Ingresses routing to them.
	var ingressTLSSecrets []string
	if len(podLabels) > 0 {
		wg.Go(func() {
			var svcList struct {
				Items []struct {
					meta
					Spec struct {
						Selector map[string]string `json:"selector"`
					} `json:"spec"`
				} `json:"items"`
			}
			if err := get(ctx, r, env, t, []string{"services", "--namespace=" + root.Namespace}, &svcList); err != nil {
				addWarning("Service")
				return
			}
			svcSet := make(map[string]bool)
			for _, svc := range svcList.Items {
				if !svc.Metadata.DeletionTimestamp.IsZero() || len(svc.Spec.Selector) == 0 {
					continue
				}
				if selectorMatches(svc.Spec.Selector, podLabels) {
					svcSet[svc.Metadata.Name] = true
					addItem(CleanupItem{
						Kind: "Service", Namespace: root.Namespace, Name: svc.Metadata.Name,
						UID: svc.Metadata.UID, Detail: "selector", Selected: true,
					})
				}
			}
			if len(svcSet) == 0 {
				return
			}
			tNS := t
			tNS.Namespaces = []string{root.Namespace}
			ingresses, err := ReadResources(ctx, r, env, tNS, Ingresses)
			if err != nil {
				addWarning("Ingress")
				return
			}
			for _, ing := range ingresses {
				if ing.Deleting {
					continue
				}
				if slices.ContainsFunc(ing.Routes, func(rt IngressRoute) bool { return svcSet[rt.Service] }) {
					addItem(CleanupItem{
						Kind: "Ingress", Namespace: ing.Namespace, Name: ing.Name,
						UID: ing.UID, Detail: "route", Selected: true,
					})
					mu.Lock()
					ingressTLSSecrets = append(ingressTLSSecrets, ing.TLSSecrets...)
					mu.Unlock()
				}
			}
		})

		// 5. PodDisruptionBudgets matching this workload's pod labels.
		wg.Go(func() {
			tNS := t
			tNS.Namespaces = []string{root.Namespace}
			budgets, err := readPolicyResources(ctx, r, env, tNS, DisruptionBudgets)
			if err != nil {
				addWarning("PodDisruptionBudget")
				return
			}
			for _, pdb := range budgets {
				if pdb.Deleting || pdb.Budget == nil || !pdb.Budget.Selector.matches(podLabels) {
					continue
				}
				addItem(CleanupItem{
					Kind: "PodDisruptionBudget", Namespace: pdb.Namespace, Name: pdb.Name,
					UID: pdb.UID, Detail: "selector", Selected: true,
				})
			}
		})
	}

	wg.Wait()

	for _, sec := range ingressTLSSecrets {
		if _, exists := wantSecrets[sec]; !exists {
			wantSecrets[sec] = "TLS"
		}
	}

	// 6. Resolve UIDs for referenced ConfigMaps, Secrets (metadata only!), and PVCs.
	var wgRefs sync.WaitGroup
	resolveMeta := func(spec cleanupKindSpec, wanted map[string]string) {
		if len(wanted) == 0 {
			return
		}
		wgRefs.Go(func() {
			rows, err := listCleanupMeta(ctx, r, env, t, root.Namespace, spec)
			if err != nil {
				addWarning(spec.kind)
				return
			}
			for _, row := range rows {
				if row.deleting {
					continue
				}
				if spec.kind == "Secret" && skipCleanupSecret(row.secretType) {
					continue
				}
				if detail, ok := wanted[row.name]; ok {
					addItem(CleanupItem{
						Kind: spec.kind, Namespace: root.Namespace, Name: row.name,
						UID: row.uid, Detail: detail, Selected: true,
					})
				}
			}
		})
	}
	resolveMeta(cleanupKindSpec{kind: "ConfigMap", apiVersion: "v1", plural: "configmaps"}, wantCMs)
	resolveMeta(cleanupKindSpec{kind: "Secret", apiVersion: "v1", plural: "secrets"}, wantSecrets)
	resolveMeta(cleanupKindSpec{kind: "PersistentVolumeClaim", apiVersion: "v1", plural: "persistentvolumeclaims"}, wantPVCs)
	wgRefs.Wait()

	sortCleanupItems(scan.Items)
	slices.Sort(scan.Warnings)
	return scan, nil
}
