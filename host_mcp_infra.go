package main

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/Blinks44/hearth/internal/docker"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/kube"
	"github.com/Blinks44/hearth/internal/proposals"
	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/sysenv"
)

const (
	mcpMaxKubeItems       = 50
	mcpMaxKubeEvents      = 40
	mcpMaxKubeYAMLBytes   = 32 * 1024
	mcpMaxDockerItems     = 80
	mcpMaxDockerHealthLog = 5
)

var logDurationRe = regexp.MustCompile(`^[1-9][0-9]*[smhd]$`)

func validLogDuration(s string) bool {
	return logDurationRe.MatchString(s)
}

func filterLogLines(lines []string, substr string) []string {
	needle := strings.ToLower(substr)
	out := make([]string, 0, len(lines))
	for _, ln := range lines {
		if strings.Contains(strings.ToLower(ln), needle) {
			out = append(out, ln)
		}
	}
	return out
}

type mcpInfraSnapshot struct {
	kubeContexts         []inventory.KubeContext
	currentKubeContext   string
	kubectlPath          string
	helmPath             string
	helmVersion          string
	dockerBinary         string
	dockerContexts       []inventory.DockerContext
	currentDockerContext string
	allowedKubeContexts  []string
	allowedDBProfiles    []string
	runningScripts       []string
	runningWorkspaces    []string
	activePortForwards   []string
}

func (s mcpInfraSnapshot) isKubeAllowed(name string) bool {
	return slices.Contains(s.allowedKubeContexts, name)
}

func (h *appHost) readMCPInfraSnapshot(ctx context.Context) (mcpInfraSnapshot, error) {
	if h.win == nil || h.closing.Load() {
		return mcpInfraSnapshot{}, errors.New("hearth desktop window is not available")
	}
	ch := make(chan mcpInfraSnapshot, 1)
	h.win.Update(func() {
		var out mcpInfraSnapshot
		if h.app.Snapshot != nil {
			if st, ok := h.app.Snapshot.Tool("cli"); ok && st.Cli != nil {
				for _, k := range st.Cli.KubeContexts {
					if !k.Shadowed {
						out.kubeContexts = append(out.kubeContexts, k)
					}
				}
				for _, cc := range st.Cli.Contexts {
					if cc.Tool == "kubectl" {
						out.currentKubeContext = cc.Name
						break
					}
				}
				if in, ok := findToolCopy(st.Cli.Tools, "kubectl"); ok {
					out.kubectlPath = in.Path
				}
				if in, ok := findToolCopy(st.Cli.Tools, "helm"); ok {
					out.helmPath = in.Path
					out.helmVersion = in.Version
				}
			}
			if st, ok := h.app.Snapshot.Tool("docker"); ok && st.Docker != nil {
				if idx := inventory.TerminalCopy(st.Installations); idx >= 0 {
					out.dockerBinary = st.Installations[idx].Path
				} else if len(st.Installations) > 0 {
					out.dockerBinary = st.Installations[0].Path
				}
				out.dockerContexts = slices.Clone(st.Docker.Contexts)
				out.currentDockerContext = st.Docker.Selected
			}
		}
		out.allowedKubeContexts = slices.Clone(h.app.HearthMCP.AllowedKubeContexts)
		for _, p := range h.app.DatabaseProfiles {
			if p.AllowMCP {
				out.allowedDBProfiles = append(out.allowedDBProfiles, p.Name)
			}
		}
		out.runningScripts, out.runningWorkspaces, out.activePortForwards = h.app.LiveRuntimeTargets()
		ch <- out
	})
	select {
	case out := <-ch:
		return out, nil
	case <-ctx.Done():
		return mcpInfraSnapshot{}, ctx.Err()
	}
}

func findToolCopy(tools []inventory.Installation, command string) (inventory.Installation, bool) {
	var matching []inventory.Installation
	for _, in := range tools {
		if in.Tool == command {
			matching = append(matching, in)
		}
	}
	if len(matching) == 0 {
		return inventory.Installation{}, false
	}
	if i := inventory.TerminalCopy(matching); i >= 0 {
		return matching[i], true
	}
	return matching[0], true
}

func resolveAllowedKubeContext(infra mcpInfraSnapshot, requested string) (inventory.KubeContext, error) {
	name := strings.TrimSpace(requested)
	if name == "" {
		name = infra.currentKubeContext
	}
	if name == "" {
		return inventory.KubeContext{}, errors.New("no Kubernetes context specified and no current-context is set; call kube_list_contexts first")
	}
	for _, k := range infra.kubeContexts {
		if k.Name == name {
			if !infra.isKubeAllowed(k.Name) {
				return inventory.KubeContext{}, fmt.Errorf("kubernetes context %q does not have Allow MCP enabled in Hearth -> Kubernetes", k.Name)
			}
			return k, nil
		}
	}
	return inventory.KubeContext{}, fmt.Errorf("kubernetes context %q was not found in kubeconfig", name)
}

func resolveMCPDockerTarget(infra mcpInfraSnapshot, requested string) (docker.Target, error) {
	if infra.dockerBinary == "" {
		return docker.Target{}, errors.New("docker CLI was not found in PATH")
	}
	name := strings.TrimSpace(requested)
	if name == "" {
		name = infra.currentDockerContext
	}
	var chosen *inventory.DockerContext
	for i := range infra.dockerContexts {
		c := &infra.dockerContexts[i]
		if name != "" && c.Name == name {
			chosen = c
			break
		}
	}
	if chosen == nil && name == "" {
		for i := range infra.dockerContexts {
			c := &infra.dockerContexts[i]
			if c.Local && c.Status == "available" {
				chosen = c
				break
			}
		}
		if chosen == nil {
			for i := range infra.dockerContexts {
				if infra.dockerContexts[i].Local {
					chosen = &infra.dockerContexts[i]
					break
				}
			}
		}
	}
	if chosen == nil {
		if name != "" {
			return docker.Target{}, fmt.Errorf("docker context %q was not found", name)
		}
		return docker.Target{}, errors.New("no local Docker context was found")
	}
	if !chosen.Local {
		return docker.Target{}, fmt.Errorf("docker context %q is remote; MCP only inspects local Docker engines", chosen.Name)
	}
	return docker.Target{
		Docker:   infra.dockerBinary,
		Context:  chosen.Name,
		Endpoint: chosen.Endpoint,
		Provider: chosen.Engine,
	}, nil
}

func (h *appHost) mcpRuntimeSummary(ctx context.Context) (proposals.LiveRuntimeSummary, error) {
	infra, err := h.readMCPInfraSnapshot(ctx)
	if err != nil {
		return proposals.LiveRuntimeSummary{}, err
	}
	var allowedKube []string
	for _, k := range infra.kubeContexts {
		if infra.isKubeAllowed(k.Name) {
			allowedKube = append(allowedKube, k.Name)
		}
	}
	return proposals.LiveRuntimeSummary{
		RunningScripts:      infra.runningScripts,
		RunningWorkspaces:   infra.runningWorkspaces,
		ActivePortForwards:  infra.activePortForwards,
		AllowedKubeContexts: allowedKube,
		AllowedDBProfiles:   infra.allowedDBProfiles,
	}, nil
}

func (h *appHost) mcpListKubeContexts(ctx context.Context, client string) ([]proposals.KubeContextSummary, error) {
	start := time.Now()
	caps := h.currentMCPCapabilities()
	if !caps.Enabled || !caps.Kubernetes {
		h.publishMCPActivity(proposals.MCPActivityEntry{
			Client: client, Tool: "kube_list_contexts", Status: "denied", Summary: "capability disabled",
		})
		return nil, errors.New("kubernetes MCP capability is disabled in Hearth -> MCP")
	}
	infra, err := h.readMCPInfraSnapshot(ctx)
	if err != nil {
		return nil, err
	}
	out := []proposals.KubeContextSummary{}
	for _, k := range infra.kubeContexts {
		if !infra.isKubeAllowed(k.Name) {
			continue
		}
		out = append(out, proposals.KubeContextSummary{
			Name:      k.Name,
			Cluster:   k.Cluster,
			Namespace: cmp.Or(k.Namespace, "default"),
			Current:   k.Name == infra.currentKubeContext,
		})
	}
	h.publishMCPActivity(proposals.MCPActivityEntry{
		Client:     client,
		Tool:       "kube_list_contexts",
		Status:     "ok",
		Summary:    fmt.Sprintf("%d contexts", len(out)),
		DurationMS: time.Since(start).Milliseconds(),
	})
	return out, nil
}

type kubeKindSpec struct {
	canonical    string
	kubectlKind  string
	resourceKind kube.ResourceKind
	namespaced   bool
}

func resolveKubeInspectKind(raw string) (kubeKindSpec, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "":
		return kubeKindSpec{canonical: "", namespaced: true}, nil
	case "secret", "secrets":
		return kubeKindSpec{}, errors.New("kubernetes Secrets are blocked from MCP access for security")
	case "pod", "pods", "po":
		return kubeKindSpec{canonical: "pod", kubectlKind: "pods", namespaced: true}, nil
	case "deployment", "deployments", "deploy":
		return kubeKindSpec{canonical: "deployment", kubectlKind: "deployments.apps", namespaced: true}, nil
	case "statefulset", "statefulsets", "sts":
		return kubeKindSpec{canonical: "statefulset", kubectlKind: "statefulsets.apps", resourceKind: kube.StatefulSets, namespaced: true}, nil
	case "daemonset", "daemonsets", "ds":
		return kubeKindSpec{canonical: "daemonset", kubectlKind: "daemonsets.apps", resourceKind: kube.DaemonSets, namespaced: true}, nil
	case "job", "jobs":
		return kubeKindSpec{canonical: "job", kubectlKind: "jobs.batch", namespaced: true}, nil
	case "cronjob", "cronjobs", "cj":
		return kubeKindSpec{canonical: "cronjob", kubectlKind: "cronjobs.batch", namespaced: true}, nil
	case "service", "services", "svc":
		return kubeKindSpec{canonical: "service", kubectlKind: "services", namespaced: true}, nil
	case "node", "nodes", "no":
		return kubeKindSpec{canonical: "node", kubectlKind: "nodes", resourceKind: kube.Nodes, namespaced: false}, nil
	case "configmap", "configmaps", "cm":
		return kubeKindSpec{canonical: "configmap", kubectlKind: "configmaps", resourceKind: kube.ConfigMaps, namespaced: true}, nil
	case "ingress", "ingresses", "ing":
		return kubeKindSpec{canonical: "ingress", kubectlKind: "ingresses.networking.k8s.io", resourceKind: kube.Ingresses, namespaced: true}, nil
	case "pvc", "persistentvolumeclaim", "persistentvolumeclaims":
		return kubeKindSpec{canonical: "pvc", kubectlKind: "persistentvolumeclaims", resourceKind: kube.PersistentVolumeClaims, namespaced: true}, nil
	case "helm", "release", "releases":
		return kubeKindSpec{canonical: "helm", namespaced: true}, nil
	case "event", "events", "ev":
		return kubeKindSpec{canonical: "event", namespaced: true}, nil
	default:
		return kubeKindSpec{}, fmt.Errorf("unsupported Kubernetes resource kind %q", raw)
	}
}

func (h *appHost) mcpInspectKube(ctx context.Context, req proposals.KubeInspectRequest) (proposals.KubeInspectResult, error) {
	start := time.Now()
	caps := h.currentMCPCapabilities()
	if !caps.Enabled || !caps.Kubernetes {
		h.publishMCPActivity(proposals.MCPActivityEntry{
			Client: req.Client, Tool: "kube_inspect", Target: req.Context, Status: "denied", Summary: "capability disabled",
		})
		return proposals.KubeInspectResult{}, errors.New("kubernetes MCP capability is disabled in Hearth -> MCP")
	}

	kindSpec, err := resolveKubeInspectKind(req.Kind)
	if err != nil {
		h.publishMCPActivity(proposals.MCPActivityEntry{
			Client: req.Client, Tool: "kube_inspect", Target: cmp.Or(req.Context, req.Kind), Status: "denied", Summary: err.Error(),
		})
		return proposals.KubeInspectResult{}, err
	}
	name := strings.TrimSpace(req.Name)
	if strings.HasPrefix(name, "-") {
		return proposals.KubeInspectResult{}, errors.New("invalid Kubernetes resource name")
	}
	if name != "" && kindSpec.canonical == "" {
		return proposals.KubeInspectResult{}, errors.New("kind is required when name is specified")
	}
	nsArg := strings.TrimSpace(req.Namespace)
	if strings.HasPrefix(nsArg, "-") {
		return proposals.KubeInspectResult{}, errors.New("invalid namespace")
	}

	infra, err := h.readMCPInfraSnapshot(ctx)
	if err != nil {
		return proposals.KubeInspectResult{}, err
	}
	kctx, err := resolveAllowedKubeContext(infra, req.Context)
	if err != nil {
		h.publishMCPActivity(proposals.MCPActivityEntry{
			Client: req.Client, Tool: "kube_inspect", Target: req.Context, Status: "denied", Summary: "Allow MCP is off",
		})
		return proposals.KubeInspectResult{}, err
	}

	if h.kubeAPI == nil {
		h.kubeAPI = kube.NewAPI()
	}
	env := h.scanner.Terminal()

	var namespaces []string
	displayNS := ""
	if kindSpec.namespaced {
		switch strings.ToLower(nsArg) {
		case "*", "all":
			displayNS = "*"
		case "":
			displayNS = cmp.Or(kctx.Namespace, "default")
			namespaces = []string{displayNS}
		default:
			displayNS = nsArg
			namespaces = []string{nsArg}
		}
	}

	onlyProblems := false
	if req.OnlyProblems != nil {
		onlyProblems = *req.OnlyProblems
	} else if kindSpec.canonical == "" && name == "" {
		onlyProblems = true
	}

	target := kube.Target{
		Kubectl:    infra.kubectlPath,
		Context:    kctx.Name,
		Namespaces: namespaces,
		API:        h.kubeAPI,
	}

	res := proposals.KubeInspectResult{
		Context:   kctx.Name,
		Namespace: displayNS,
	}

	now := time.Now()
	switch kindSpec.canonical {
	case "", "pod", "deployment":
		if kindSpec.canonical == "" {
			target.Overview = true
		}
		cluster, err := kube.Read(ctx, run.Exec{}, env, target)
		if err != nil {
			h.publishMCPActivity(proposals.MCPActivityEntry{
				Client: req.Client, Tool: "kube_inspect", Target: kctx.Name, Status: "error", Summary: "cluster read failed", DurationMS: time.Since(start).Milliseconds(),
			})
			return proposals.KubeInspectResult{}, fmt.Errorf("read kubernetes %s: %w", kctx.Name, err)
		}
		if err := populateKubeWorkloads(ctx, env, target, cluster, kindSpec, name, onlyProblems, now, &res); err != nil {
			return proposals.KubeInspectResult{}, err
		}

	case "node":
		target.Resource = kube.Nodes
		cluster, err := kube.Read(ctx, run.Exec{}, env, target)
		if err != nil {
			return proposals.KubeInspectResult{}, fmt.Errorf("read kubernetes nodes: %w", err)
		}
		if cluster.Resources != nil {
			for _, item := range cluster.Resources.Items {
				if name != "" && item.Name != name {
					continue
				}
				if item.Node == nil {
					continue
				}
				nsum := summarizeKubeNode(*item.Node)
				if onlyProblems && !nsum.Problem {
					continue
				}
				res.Nodes = append(res.Nodes, nsum)
				if name != "" {
					h.attachKubeDetail(ctx, env, target, kindSpec, item.Namespace, item.Name, item.UID, &item, &res)
					break
				}
			}
			if name != "" && len(res.Nodes) == 0 {
				return proposals.KubeInspectResult{}, fmt.Errorf("node %q not found in context %q", name, kctx.Name)
			}
		}

	case "statefulset", "daemonset", "configmap", "ingress", "pvc":
		target.Resource = kindSpec.resourceKind
		cluster, err := kube.Read(ctx, run.Exec{}, env, target)
		if err != nil {
			return proposals.KubeInspectResult{}, fmt.Errorf("read kubernetes %s: %w", kindSpec.canonical, err)
		}
		if cluster.Resources != nil {
			for _, item := range cluster.Resources.Items {
				if name != "" && item.Name != name {
					continue
				}
				rsum := summarizeKubeResource(kindSpec.canonical, item, now)
				if onlyProblems && !rsum.Problem {
					continue
				}
				if len(res.Resources) >= mcpMaxKubeItems {
					res.Truncated = true
					break
				}
				res.Resources = append(res.Resources, rsum)
				if name != "" {
					h.attachKubeDetail(ctx, env, target, kindSpec, item.Namespace, item.Name, item.UID, &item, &res)
					break
				}
			}
			if name != "" && len(res.Resources) == 0 {
				return proposals.KubeInspectResult{}, fmt.Errorf("%s %q not found in %s", kindSpec.canonical, name, cmp.Or(displayNS, "cluster"))
			}
		}

	case "job", "cronjob":
		target.Batch = true
		cluster, err := kube.Read(ctx, run.Exec{}, env, target)
		if err != nil {
			return proposals.KubeInspectResult{}, fmt.Errorf("read kubernetes %s: %w", kindSpec.canonical, err)
		}
		if cluster.Batch != nil {
			if kindSpec.canonical == "job" {
				if cluster.Batch.JobsErr != nil {
					return proposals.KubeInspectResult{}, cluster.Batch.JobsErr
				}
				for _, job := range cluster.Batch.Jobs {
					if name != "" && job.Name != name {
						continue
					}
					rsum := summarizeKubeJob(job, now)
					if onlyProblems && !rsum.Problem {
						continue
					}
					if len(res.Resources) >= mcpMaxKubeItems {
						res.Truncated = true
						break
					}
					res.Resources = append(res.Resources, rsum)
					if name != "" {
						h.attachKubeDetail(ctx, env, target, kindSpec, job.Namespace, job.Name, job.UID, nil, &res)
						break
					}
				}
			} else {
				if cluster.Batch.CronJobsErr != nil {
					return proposals.KubeInspectResult{}, cluster.Batch.CronJobsErr
				}
				for _, cj := range cluster.Batch.CronJobs {
					if name != "" && cj.Name != name {
						continue
					}
					rsum := summarizeKubeCronJob(cj, now)
					if onlyProblems && !rsum.Problem {
						continue
					}
					if len(res.Resources) >= mcpMaxKubeItems {
						res.Truncated = true
						break
					}
					res.Resources = append(res.Resources, rsum)
					if name != "" {
						h.attachKubeDetail(ctx, env, target, kindSpec, cj.Namespace, cj.Name, cj.UID, nil, &res)
						break
					}
				}
			}
			if name != "" && len(res.Resources) == 0 {
				return proposals.KubeInspectResult{}, fmt.Errorf("%s %q not found in %s", kindSpec.canonical, name, cmp.Or(displayNS, "cluster"))
			}
		}

	case "service":
		target.Services = true
		cluster, err := kube.Read(ctx, run.Exec{}, env, target)
		if err != nil {
			return proposals.KubeInspectResult{}, fmt.Errorf("read kubernetes services: %w", err)
		}
		for _, svc := range cluster.Services {
			if name != "" && svc.Name != name {
				continue
			}
			rsum := summarizeKubeService(svc, now)
			if onlyProblems && !rsum.Problem {
				continue
			}
			if len(res.Resources) >= mcpMaxKubeItems {
				res.Truncated = true
				break
			}
			res.Resources = append(res.Resources, rsum)
			if name != "" {
				h.attachKubeDetail(ctx, env, target, kindSpec, svc.Namespace, svc.Name, svc.UID, nil, &res)
				break
			}
		}
		if name != "" && len(res.Resources) == 0 {
			return proposals.KubeInspectResult{}, fmt.Errorf("service %q not found in %s", name, cmp.Or(displayNS, "cluster"))
		}

	case "helm":
		if infra.helmPath == "" {
			return proposals.KubeInspectResult{}, errors.New("helm binary was not found in PATH")
		}
		target.Helm = infra.helmPath
		target.HelmVersion = infra.helmVersion
		cluster, err := kube.Read(ctx, run.Exec{}, env, target)
		if err != nil {
			return proposals.KubeInspectResult{}, fmt.Errorf("read helm releases: %w", err)
		}
		for _, rel := range cluster.HelmReleases {
			if name != "" && rel.Name != name {
				continue
			}
			rev, _ := strconv.Atoi(rel.Revision)
			problem := rel.Status == "failed" || rel.Pending()
			if onlyProblems && !problem {
				continue
			}
			if len(res.HelmReleases) >= mcpMaxKubeItems {
				res.Truncated = true
				break
			}
			res.HelmReleases = append(res.HelmReleases, proposals.KubeHelmSummary{
				Name:       rel.Name,
				Namespace:  rel.Namespace,
				Chart:      rel.Chart,
				AppVersion: rel.AppVersion,
				Status:     rel.Status,
				Revision:   rev,
				Updated:    rel.Updated,
				Problem:    problem,
			})
		}

	case "event":
		target.EventsList = true
		cluster, err := kube.Read(ctx, run.Exec{}, env, target)
		if err != nil {
			return proposals.KubeInspectResult{}, fmt.Errorf("read kubernetes events: %w", err)
		}
		for _, ev := range cluster.EventsList {
			if onlyProblems && ev.Type != "Warning" {
				continue
			}
			if len(res.Events) >= mcpMaxKubeEvents {
				res.Truncated = true
				break
			}
			res.Events = append(res.Events, summarizeKubeEvent(ev, now))
		}
	}

	actTarget := kctx.Name
	if displayNS != "" {
		actTarget += "/" + displayNS
	}
	if name != "" {
		actTarget += "/" + name
	}
	h.publishMCPActivity(proposals.MCPActivityEntry{
		Client:     req.Client,
		Tool:       "kube_inspect",
		Target:     actTarget,
		Status:     "ok",
		Summary:    kubeInspectActivitySummary(kindSpec.canonical, res),
		DurationMS: time.Since(start).Milliseconds(),
	})
	return res, nil
}

func populateKubeWorkloads(
	ctx context.Context,
	env sysenv.Env,
	target kube.Target,
	cluster kube.Cluster,
	kindSpec kubeKindSpec,
	name string,
	onlyProblems bool,
	now time.Time,
	res *proposals.KubeInspectResult,
) error {
	counts := &proposals.KubeOverviewCounts{
		TotalPods:        len(cluster.Pods),
		TotalDeployments: len(cluster.Deployments),
	}

	var matchedPod *kube.Pod
	var matchedDep *kube.Deployment

	if kindSpec.canonical == "" || kindSpec.canonical == "pod" {
		for i := range cluster.Pods {
			p := cluster.Pods[i]
			psum := summarizeKubePod(p, now)
			if psum.Problem {
				counts.UnhealthyPods++
			}
			if name != "" {
				if p.Name != name {
					continue
				}
				matchedPod = &cluster.Pods[i]
				res.Pods = append(res.Pods, psum)
				break
			}
			if onlyProblems && !psum.Problem {
				continue
			}
			if len(res.Pods) >= mcpMaxKubeItems {
				res.Truncated = true
				continue
			}
			res.Pods = append(res.Pods, psum)
		}
	}

	if kindSpec.canonical == "" || kindSpec.canonical == "deployment" {
		for i := range cluster.Deployments {
			d := cluster.Deployments[i]
			dsum := summarizeKubeDeployment(d)
			if dsum.Problem {
				counts.UnhealthyDeployments++
			}
			if name != "" {
				if d.Name != name {
					continue
				}
				matchedDep = &cluster.Deployments[i]
				res.Deployments = append(res.Deployments, dsum)
				break
			}
			if onlyProblems && !dsum.Problem {
				continue
			}
			if len(res.Deployments) >= mcpMaxKubeItems {
				res.Truncated = true
				continue
			}
			res.Deployments = append(res.Deployments, dsum)
		}
	}

	if kindSpec.canonical == "" && cluster.Overview != nil {
		for _, n := range cluster.Overview.Nodes {
			nsum := summarizeKubeNode(n)
			if onlyProblems && !nsum.Problem {
				continue
			}
			res.Nodes = append(res.Nodes, nsum)
		}
		counts.WarningEvents = len(cluster.Overview.Warnings)
		for _, ev := range cluster.Overview.Warnings {
			if len(res.Events) >= mcpMaxKubeEvents {
				res.Truncated = true
				break
			}
			res.Events = append(res.Events, summarizeKubeEvent(ev, now))
		}
		res.Summary = counts
	}

	if name != "" {
		switch kindSpec.canonical {
		case "pod":
			if matchedPod == nil {
				return fmt.Errorf("pod %q not found in %s", name, cmp.Or(res.Namespace, "cluster"))
			}
			attachKubeWorkloadDetail(ctx, env, target, kindSpec, matchedPod.Namespace, matchedPod.Name, matchedPod.UID, now, res)
		case "deployment":
			if matchedDep == nil {
				return fmt.Errorf("deployment %q not found in %s", name, cmp.Or(res.Namespace, "cluster"))
			}
			attachKubeWorkloadDetail(ctx, env, target, kindSpec, matchedDep.Namespace, matchedDep.Name, matchedDep.UID, now, res)
		}
	}
	return nil
}

func (h *appHost) attachKubeDetail(
	ctx context.Context,
	env sysenv.Env,
	target kube.Target,
	kindSpec kubeKindSpec,
	ns, name, uid string,
	resource *kube.Resource,
	res *proposals.KubeInspectResult,
) {
	now := time.Now()
	if uid != "" {
		evTarget := target
		evTarget.Events = kube.Ref{Namespace: ns, UID: uid}
		if kindSpec.resourceKind != "" {
			evTarget.Resource = kindSpec.resourceKind
		}
		if evCluster, err := kube.Read(ctx, run.Exec{}, env, evTarget); err == nil {
			for _, ev := range evCluster.Events {
				if len(res.Events) >= mcpMaxKubeEvents {
					res.Truncated = true
					break
				}
				res.Events = append(res.Events, summarizeKubeEvent(ev, now))
			}
		}
	}
	var rawYAML string
	var err error
	if resource != nil && resource.Kind != "" && resource.UID != "" {
		rawYAML, err = kube.ReadResourceYAML(ctx, run.Exec{}, env, target, *resource)
	} else if kindSpec.kubectlKind != "" && target.Kubectl != "" {
		rawYAML, err = readKubectlYAML(ctx, run.Exec{}, env, target, kindSpec.kubectlKind, ns, name)
	}
	if err == nil && rawYAML != "" {
		if sanitized, truncated, serr := sanitizeKubeYAML(rawYAML); serr == nil {
			res.YAML = sanitized
			if truncated {
				res.Truncated = true
			}
		}
	}
}

func attachKubeWorkloadDetail(
	ctx context.Context,
	env sysenv.Env,
	target kube.Target,
	kindSpec kubeKindSpec,
	ns, name, uid string,
	now time.Time,
	res *proposals.KubeInspectResult,
) {
	if uid != "" {
		evTarget := kube.Target{
			Kubectl:    target.Kubectl,
			Context:    target.Context,
			Namespaces: []string{ns},
			Events:     kube.Ref{Namespace: ns, UID: uid},
			API:        target.API,
		}
		if evCluster, err := kube.Read(ctx, run.Exec{}, env, evTarget); err == nil {
			for _, ev := range evCluster.Events {
				if len(res.Events) >= mcpMaxKubeEvents {
					res.Truncated = true
					break
				}
				res.Events = append(res.Events, summarizeKubeEvent(ev, now))
			}
		}
	}
	if kindSpec.kubectlKind != "" && target.Kubectl != "" {
		if rawYAML, err := readKubectlYAML(ctx, run.Exec{}, env, target, kindSpec.kubectlKind, ns, name); err == nil {
			if sanitized, truncated, serr := sanitizeKubeYAML(rawYAML); serr == nil {
				res.YAML = sanitized
				if truncated {
					res.Truncated = true
				}
			}
		}
	}
}

func readKubectlYAML(ctx context.Context, r run.Runner, env sysenv.Env, t kube.Target, kubectlKind, ns, name string) (string, error) {
	// Defense in depth: Secrets are structurally barred here too.
	if strings.Contains(strings.ToLower(kubectlKind), "secret") {
		return "", errors.New("kubernetes Secrets are blocked from MCP access")
	}
	args := []string{t.Kubectl, "--context=" + t.Context, "get", kubectlKind}
	if ns != "" {
		args = append(args, "--namespace="+ns)
	}
	args = append(args, "--output=yaml", "--request-timeout=15s", "--", name)
	out, err := r.Run(ctx, run.Cmd{Args: args, Env: env, Timeout: 15 * time.Second, MaxOutput: 1 << 20})
	if err != nil {
		return "", err
	}
	if out.ExitCode != 0 {
		return "", errors.New(strings.TrimSpace(string(out.Stderr)))
	}
	return string(out.Stdout), nil
}

// sanitizeKubeYAML parses raw Kubernetes YAML with yaml/v3, rejects Secret
// objects, strips metadata.managedFields and last-applied-configuration,
// replaces literal env[*].value entries with [REDACTED], redacts log-like
// secrets, and caps size at mcpMaxKubeYAMLBytes.
func sanitizeKubeYAML(raw string) (string, bool, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(raw), &doc); err != nil {
		return "", false, fmt.Errorf("parse kubernetes yaml: %w", err)
	}
	root := &doc
	if root.Kind == yaml.DocumentNode && len(root.Content) > 0 {
		root = root.Content[0]
	}
	if root.Kind == yaml.MappingNode {
		if strings.EqualFold(yamlMappingScalar(root, "kind"), "Secret") {
			return "", false, errors.New("kubernetes Secrets are blocked from MCP access")
		}
		sanitizeYAMLNode(root)
	}
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(&doc); err != nil {
		return "", false, fmt.Errorf("encode sanitized yaml: %w", err)
	}
	_ = enc.Close()

	lines := strings.Split(strings.TrimRight(buf.String(), "\n"), "\n")
	var out strings.Builder
	truncated := false
	for _, ln := range lines {
		clean := inventory.RedactLogLine(ln)
		if out.Len()+len(clean)+1 > mcpMaxKubeYAMLBytes {
			truncated = true
			break
		}
		if out.Len() > 0 {
			out.WriteByte('\n')
		}
		out.WriteString(clean)
	}
	return out.String(), truncated, nil
}

func yamlMappingScalar(m *yaml.Node, key string) string {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key && m.Content[i+1].Kind == yaml.ScalarNode {
			return m.Content[i+1].Value
		}
	}
	return ""
}

func sanitizeYAMLNode(n *yaml.Node) {
	if n == nil {
		return
	}
	switch n.Kind {
	case yaml.MappingNode:
		cleaned := make([]*yaml.Node, 0, len(n.Content))
		for i := 0; i+1 < len(n.Content); i += 2 {
			k, v := n.Content[i], n.Content[i+1]
			if k.Value == "managedFields" || k.Value == "kubectl.kubernetes.io/last-applied-configuration" {
				continue
			}
			if k.Value == "env" && v.Kind == yaml.SequenceNode {
				redactYAMLEnvList(v)
			} else {
				sanitizeYAMLNode(v)
			}
			cleaned = append(cleaned, k, v)
		}
		n.Content = cleaned
	case yaml.SequenceNode:
		for _, item := range n.Content {
			sanitizeYAMLNode(item)
		}
	}
}

func redactYAMLEnvList(seq *yaml.Node) {
	for _, item := range seq.Content {
		if item.Kind != yaml.MappingNode {
			continue
		}
		for i := 0; i+1 < len(item.Content); i += 2 {
			if item.Content[i].Value == "value" && item.Content[i+1].Kind == yaml.ScalarNode && item.Content[i+1].Value != "" {
				item.Content[i+1].Value = "[REDACTED]"
				item.Content[i+1].Style = 0
			}
		}
	}
}

func summarizeKubePod(p kube.Pod, now time.Time) proposals.KubePodSummary {
	total := len(p.Containers)
	problem := podHasProblem(p)
	owner := ""
	if p.Owner.Kind != "" && p.Owner.Name != "" {
		owner = p.Owner.Kind + "/" + p.Owner.Name
	}
	out := proposals.KubePodSummary{
		Name:        p.Name,
		Namespace:   p.Namespace,
		Phase:       p.Phase,
		Ready:       fmt.Sprintf("%d/%d", p.Ready, total),
		Restarts:    p.Restarts,
		Problem:     problem,
		Reason:      p.Reason,
		Message:     inventory.RedactLogLine(p.Message),
		Unscheduled: inventory.RedactLogLine(p.Unscheduled),
		Owner:       owner,
		Node:        p.Node,
		Age:         compactAge(p.Created, now),
	}
	for _, c := range p.Containers {
		out.Containers = append(out.Containers, summarizeKubeContainer(c))
	}
	for _, c := range p.InitContainers {
		out.InitContainers = append(out.InitContainers, summarizeKubeContainer(c))
	}
	return out
}

func podHasProblem(p kube.Pod) bool {
	if p.Reason != "" || p.Unscheduled != "" {
		return true
	}
	switch p.Phase {
	case "Failed", "Unknown":
		return true
	case "Pending":
		return true
	case "Running":
		if p.Ready < len(p.Containers) {
			return true
		}
	}
	for _, c := range p.Containers {
		if c.State == "waiting" || (c.State == "terminated" && c.Ended != nil && c.Ended.ExitCode != 0) {
			return true
		}
	}
	for _, c := range p.InitContainers {
		if c.State == "waiting" || (c.State == "terminated" && c.Ended != nil && c.Ended.ExitCode != 0) {
			return true
		}
	}
	return false
}

func summarizeKubeContainer(c kube.Container) proposals.KubeContainerSummary {
	out := proposals.KubeContainerSummary{
		Name:     c.Name,
		Image:    c.Image,
		Ready:    c.Ready,
		State:    c.State,
		Reason:   c.Reason,
		Message:  inventory.RedactLogLine(c.Message),
		Restarts: c.Restarts,
	}
	if c.Ended != nil {
		out.LastExitCode = c.Ended.ExitCode
		out.LastReason = c.Ended.Reason
		out.LastMessage = inventory.RedactLogLine(c.Ended.Message)
	} else if c.Last != nil {
		out.LastExitCode = c.Last.ExitCode
		out.LastReason = c.Last.Reason
		out.LastMessage = inventory.RedactLogLine(c.Last.Message)
	}
	for _, ev := range c.Env {
		if ev.Name != "" {
			out.EnvKeys = append(out.EnvKeys, ev.Name)
		}
	}
	slices.Sort(out.EnvKeys)
	out.EnvKeys = slices.Compact(out.EnvKeys)
	return out
}

func summarizeKubeDeployment(d kube.Deployment) proposals.KubeDeploymentSummary {
	problem := d.Stalled != "" || (d.Replicas > 0 && (d.Ready < d.Replicas || d.Available < d.Replicas))
	return proposals.KubeDeploymentSummary{
		Name:      d.Name,
		Namespace: d.Namespace,
		Desired:   d.Replicas,
		Ready:     d.Ready,
		Updated:   d.Updated,
		Available: d.Available,
		Paused:    d.Paused,
		Stalled:   inventory.RedactLogLine(d.Stalled),
		Problem:   problem,
		Images:    d.Images,
	}
}

func summarizeKubeNode(n kube.Node) proposals.KubeNodeSummary {
	var pressure []string
	for _, cond := range n.Conditions {
		if cond.Status == "True" && (cond.Type == "MemoryPressure" || cond.Type == "DiskPressure" || cond.Type == "PIDPressure" || cond.Type == "NetworkUnavailable") {
			pressure = append(pressure, cond.Type)
		}
	}
	problem := !n.Ready || len(pressure) > 0
	return proposals.KubeNodeSummary{
		Name:          n.Name,
		Ready:         n.Ready,
		Unschedulable: n.Cordoned,
		Version:       n.Version,
		Pressure:      pressure,
		Problem:       problem,
	}
}

func summarizeKubeEvent(ev kube.Event, now time.Time) proposals.KubeEventSummary {
	obj := ""
	if ev.Object.Kind != "" && ev.Object.Name != "" {
		obj = ev.Object.Kind + "/" + ev.Object.Name
	}
	return proposals.KubeEventSummary{
		Type:      ev.Type,
		Reason:    ev.Reason,
		Message:   inventory.RedactLogLine(ev.Message),
		Count:     ev.Count,
		Object:    obj,
		Namespace: ev.Namespace,
		LastSeen:  compactAge(ev.Last, now),
	}
}

func summarizeKubeResource(kind string, r kube.Resource, now time.Time) proposals.KubeResourceSummary {
	out := proposals.KubeResourceSummary{
		Kind:      kind,
		Namespace: r.Namespace,
		Name:      r.Name,
		Age:       compactAge(r.Created, now),
	}
	switch kind {
	case "statefulset", "daemonset":
		out.Status = fmt.Sprintf("%d/%d ready", r.Ready, r.Desired)
		out.Problem = r.Desired > 0 && r.Ready < r.Desired
		if len(r.Images) > 0 {
			out.Summary = strings.Join(r.Images, ", ")
		}
	case "configmap":
		out.Summary = fmt.Sprintf("%d keys", len(r.Keys))
	case "ingress":
		var hosts []string
		for _, rt := range r.Routes {
			if rt.Host != "" && !slices.Contains(hosts, rt.Host) {
				hosts = append(hosts, rt.Host)
			}
		}
		out.Summary = strings.Join(hosts, ", ")
	case "pvc":
		out.Status = r.Storage.Phase
		out.Summary = cmp.Or(r.Storage.Capacity, r.Storage.Requested)
		out.Problem = r.Storage.Phase != "" && r.Storage.Phase != "Bound"
	}
	return out
}

func summarizeKubeJob(j kube.Job, now time.Time) proposals.KubeResourceSummary {
	status := "pending"
	switch j.State {
	case kube.JobRunning:
		status = "running"
	case kube.JobSucceeded:
		status = "succeeded"
	case kube.JobFailed:
		status = "failed"
	case kube.JobSuspended:
		status = "suspended"
	}
	summary := fmt.Sprintf("%d/%d", j.Completed, j.Want)
	if j.Reason != "" {
		summary += " · " + j.Reason
	}
	return proposals.KubeResourceSummary{
		Kind:      "job",
		Namespace: j.Namespace,
		Name:      j.Name,
		Status:    status,
		Summary:   inventory.RedactLogLine(summary),
		Age:       compactAge(j.Created, now),
		Problem:   j.State == kube.JobFailed,
	}
}

func summarizeKubeCronJob(cj kube.CronJob, now time.Time) proposals.KubeResourceSummary {
	status := "active"
	if cj.Suspended {
		status = "suspended"
	}
	problem := len(cj.Runs) > 0 && cj.Runs[0].State == kube.JobFailed
	return proposals.KubeResourceSummary{
		Kind:      "cronjob",
		Namespace: cj.Namespace,
		Name:      cj.Name,
		Status:    status,
		Summary:   cj.Schedule,
		Age:       compactAge(cj.Created, now),
		Problem:   problem,
	}
}

func summarizeKubeService(s kube.Service, now time.Time) proposals.KubeResourceSummary {
	var ports []string
	for _, p := range s.Ports {
		ports = append(ports, p.String())
	}
	problem := s.HasSelector && s.PodsKnown && s.Ready == 0
	summary := strings.Join(ports, ", ")
	if s.HasSelector && s.PodsKnown {
		summary = fmt.Sprintf("%d/%d endpoints", s.Ready, s.Pods)
		if len(ports) > 0 {
			summary += " · " + strings.Join(ports, ", ")
		}
	}
	return proposals.KubeResourceSummary{
		Kind:      "service",
		Namespace: s.Namespace,
		Name:      s.Name,
		Status:    s.Type,
		Summary:   summary,
		Age:       compactAge(s.Created, now),
		Problem:   problem,
	}
}

func compactAge(t, now time.Time) string {
	if t.IsZero() {
		return ""
	}
	d := now.Sub(t)
	if d < 0 {
		return "0s"
	}
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	default:
		return fmt.Sprintf("%dd", int(d.Hours()/24))
	}
}

func kubeInspectActivitySummary(kind string, res proposals.KubeInspectResult) string {
	if res.Summary != nil {
		return fmt.Sprintf("%d/%d unhealthy pods", res.Summary.UnhealthyPods, res.Summary.TotalPods)
	}
	switch {
	case len(res.Pods) > 0:
		return fmt.Sprintf("%d pods", len(res.Pods))
	case len(res.Deployments) > 0:
		return fmt.Sprintf("%d deployments", len(res.Deployments))
	case len(res.Nodes) > 0:
		return fmt.Sprintf("%d nodes", len(res.Nodes))
	case len(res.HelmReleases) > 0:
		return fmt.Sprintf("%d releases", len(res.HelmReleases))
	case len(res.Resources) > 0:
		return fmt.Sprintf("%d %s", len(res.Resources), cmp.Or(kind, "items"))
	case len(res.Events) > 0:
		return fmt.Sprintf("%d events", len(res.Events))
	default:
		return "0 items"
	}
}

func (h *appHost) mcpInspectDocker(ctx context.Context, req proposals.DockerInspectRequest) (proposals.DockerInspectResult, error) {
	start := time.Now()
	caps := h.currentMCPCapabilities()
	if !caps.Enabled || !caps.Docker {
		h.publishMCPActivity(proposals.MCPActivityEntry{
			Client: req.Client, Tool: "docker_inspect", Target: cmp.Or(req.Container, req.Project, req.Context), Status: "denied", Summary: "capability disabled",
		})
		return proposals.DockerInspectResult{}, errors.New("docker MCP capability is disabled in Hearth -> MCP")
	}

	infra, err := h.readMCPInfraSnapshot(ctx)
	if err != nil {
		return proposals.DockerInspectResult{}, err
	}
	target, err := resolveMCPDockerTarget(infra, req.Context)
	if err != nil {
		return proposals.DockerInspectResult{}, err
	}
	env := h.scanner.Terminal()
	containers, err := docker.ReadContainers(ctx, run.Exec{}, env, target)
	if err != nil {
		h.publishMCPActivity(proposals.MCPActivityEntry{
			Client: req.Client, Tool: "docker_inspect", Target: target.Context, Status: "error", Summary: "docker read failed", DurationMS: time.Since(start).Milliseconds(),
		})
		return proposals.DockerInspectResult{}, fmt.Errorf("read docker containers: %w", err)
	}

	res := proposals.DockerInspectResult{
		Context: target.Context,
	}

	if selector := strings.TrimSpace(req.Container); selector != "" {
		matched, ok := matchDockerContainer(containers, selector)
		if !ok {
			return proposals.DockerInspectResult{}, fmt.Errorf("docker container %q not found in context %q", selector, target.Context)
		}
		detail, err := docker.ReadContainerDetail(ctx, run.Exec{}, env, target, matched.ID)
		if err != nil {
			return proposals.DockerInspectResult{}, fmt.Errorf("inspect docker container %q: %w", matched.Name, err)
		}
		res.Detail = summarizeDockerDetail(matched, detail)
		h.publishMCPActivity(proposals.MCPActivityEntry{
			Client:     req.Client,
			Tool:       "docker_inspect",
			Target:     matched.Name,
			Status:     "ok",
			Summary:    matched.State.Status,
			DurationMS: time.Since(start).Milliseconds(),
		})
		return res, nil
	}

	projectFilter := strings.TrimSpace(req.Project)
	for _, c := range containers {
		if projectFilter != "" && !strings.EqualFold(c.Compose.Name, projectFilter) {
			continue
		}
		if req.OnlyProblems && !c.Problem() {
			continue
		}
		if len(res.Containers) >= mcpMaxDockerItems {
			break
		}
		res.Containers = append(res.Containers, summarizeDockerContainer(c))
	}

	h.publishMCPActivity(proposals.MCPActivityEntry{
		Client:     req.Client,
		Tool:       "docker_inspect",
		Target:     cmp.Or(projectFilter, target.Context),
		Status:     "ok",
		Summary:    fmt.Sprintf("%d containers", len(res.Containers)),
		DurationMS: time.Since(start).Milliseconds(),
	})
	return res, nil
}

func matchDockerContainer(containers []docker.Container, selector string) (docker.Container, bool) {
	clean := strings.TrimPrefix(selector, "/")
	for _, c := range containers {
		if c.ID == clean || strings.EqualFold(c.Name, clean) {
			return c, true
		}
	}
	if len(clean) >= 6 {
		for _, c := range containers {
			if strings.HasPrefix(c.ID, clean) {
				return c, true
			}
		}
	}
	return docker.Container{}, false
}

func summarizeDockerContainer(c docker.Container) proposals.DockerContainerSummary {
	shortID := c.ID
	if len(shortID) > 12 {
		shortID = shortID[:12]
	}
	health := ""
	if c.State.Health != nil {
		health = c.State.Health.Status
	}
	return proposals.DockerContainerSummary{
		ID:             shortID,
		Name:           c.Name,
		Image:          c.Image,
		Status:         c.State.Status,
		Health:         health,
		Problem:        c.Problem(),
		ExitCode:       c.State.ExitCode,
		OOMKilled:      c.State.OOMKilled,
		Error:          inventory.RedactLogLine(c.State.Error),
		ConflictPort:   c.ConflictPort(),
		Restarts:       c.RestartCount,
		ComposeProject: c.Compose.Name,
		Ports:          c.Ports,
		CPU:            c.CPU,
		Memory:         c.Memory,
	}
}

func summarizeDockerDetail(c docker.Container, d docker.ContainerDetail) *proposals.DockerContainerDetail {
	shortID := c.ID
	if len(shortID) > 12 {
		shortID = shortID[:12]
	}
	var ports []string
	portKeys := slices.Sorted(maps.Keys(d.Ports))
	for _, pk := range portKeys {
		bindings := d.Ports[pk]
		if len(bindings) == 0 {
			ports = append(ports, pk)
			continue
		}
		for _, b := range bindings {
			host := cmp.Or(b.HostIP, "0.0.0.0")
			ports = append(ports, fmt.Sprintf("%s:%s->%s", host, b.HostPort, pk))
		}
	}
	var mounts []string
	for _, m := range d.Mounts {
		mode := "ro"
		if m.RW {
			mode = "rw"
		}
		src := cmp.Or(m.Source, m.Name)
		mounts = append(mounts, fmt.Sprintf("%s:%s (%s, %s)", src, m.Destination, m.Type, mode))
	}
	var networks []string
	for _, netName := range slices.Sorted(maps.Keys(d.Networks)) {
		if ip := d.Networks[netName]; ip != "" {
			networks = append(networks, netName+" ("+ip+")")
		} else {
			networks = append(networks, netName)
		}
	}
	var healthLog []string
	startIdx := 0
	if len(d.Health) > mcpMaxDockerHealthLog {
		startIdx = len(d.Health) - mcpMaxDockerHealthLog
	}
	for _, hc := range d.Health[startIdx:] {
		out := strings.TrimSpace(inventory.RedactLogLine(hc.Output))
		if len(out) > 240 {
			out = out[:240] + "..."
		}
		healthLog = append(healthLog, fmt.Sprintf("exit %d: %s", hc.ExitCode, out))
	}
	// EnvKeys contains only variable names; values are never exposed over MCP.
	return &proposals.DockerContainerDetail{
		ID:            shortID,
		Name:          c.Name,
		Image:         cmp.Or(d.Image, c.Image),
		Platform:      d.Platform,
		RestartPolicy: d.RestartPolicy,
		Status:        c.State.Status,
		ExitCode:      c.State.ExitCode,
		OOMKilled:     c.State.OOMKilled,
		Error:         inventory.RedactLogLine(c.State.Error),
		Ports:         ports,
		Mounts:        mounts,
		Networks:      networks,
		EnvKeys:       slices.Clone(d.EnvKeys),
		HealthLog:     healthLog,
	}
}
