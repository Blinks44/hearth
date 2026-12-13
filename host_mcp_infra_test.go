package main

import (
	"strings"
	"testing"
	"time"

	"github.com/Blinks44/hearth/internal/docker"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/kube"
)

func TestSanitizeKubeYAML(t *testing.T) {
	t.Run("blocks Secret objects", func(t *testing.T) {
		raw := "apiVersion: v1\nkind: Secret\nmetadata:\n  name: db-creds\ndata:\n  password: c2VjcmV0\n"
		if _, _, err := sanitizeKubeYAML(raw); err == nil {
			t.Fatal("expected error for Secret YAML, got nil")
		}
	})

	t.Run("strips env values, managedFields, last-applied-configuration, and keeps names/valueFrom", func(t *testing.T) {
		raw := `apiVersion: apps/v1
kind: Deployment
metadata:
  name: api
  namespace: prod
  annotations:
    kubectl.kubernetes.io/last-applied-configuration: '{"secret":"SUPER_SECRET_LAST_APPLIED"}'
    owner: backend
  managedFields:
    - manager: kubectl
      operation: Update
spec:
  template:
    spec:
      initContainers:
        - name: migrate
          env:
            - name: MIGRATE_TOKEN
              value: ghp_secret1234567890
      containers:
        - name: api
          image: ghcr.io/acme/api:1.2
          env:
            - name: DATABASE_URL
              value: postgres://admin:supersecret@db:5432/app
            - name: API_KEY
              valueFrom:
                secretKeyRef:
                  name: api-secret
                  key: token
`
		got, truncated, err := sanitizeKubeYAML(raw)
		if err != nil {
			t.Fatalf("sanitizeKubeYAML: %v", err)
		}
		if truncated {
			t.Fatal("unexpected truncation on small manifest")
		}
		for _, forbidden := range []string{
			"SUPER_SECRET_LAST_APPLIED",
			"last-applied-configuration",
			"managedFields",
			"ghp_secret1234567890",
			"supersecret",
		} {
			if strings.Contains(got, forbidden) {
				t.Errorf("sanitized YAML leaked %q:\n%s", forbidden, got)
			}
		}
		for _, want := range []string{
			"owner: backend",
			"name: DATABASE_URL",
			"value: '[REDACTED]'",
			"secretKeyRef:",
			"name: api-secret",
		} {
			// yaml/v3 may quote or leave [REDACTED] plain; accept either.
			if want == "value: '[REDACTED]'" {
				if !strings.Contains(got, "[REDACTED]") {
					t.Errorf("expected [REDACTED] placeholder in YAML:\n%s", got)
				}
				continue
			}
			if !strings.Contains(got, want) {
				t.Errorf("expected %q in sanitized YAML:\n%s", want, got)
			}
		}
	})

	t.Run("truncates manifests over 32 KiB", func(t *testing.T) {
		var b strings.Builder
		b.WriteString("apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: big\ndata:\n")
		line := strings.Repeat("a", 200)
		for range 250 {
			b.WriteString("  k")
			b.WriteString(line[:10])
			b.WriteString(": ")
			b.WriteString(line)
			b.WriteByte('\n')
		}
		got, truncated, err := sanitizeKubeYAML(b.String())
		if err != nil {
			t.Fatalf("sanitizeKubeYAML: %v", err)
		}
		if !truncated {
			t.Fatal("expected large manifest to be truncated")
		}
		if len(got) > mcpMaxKubeYAMLBytes {
			t.Fatalf("sanitized YAML len=%d exceeds cap %d", len(got), mcpMaxKubeYAMLBytes)
		}
	})
}

func TestResolveKubeInspectKind(t *testing.T) {
	for _, blocked := range []string{"secret", "Secret", "SECRETS", " secrets "} {
		if _, err := resolveKubeInspectKind(blocked); err == nil {
			t.Errorf("expected kind %q to be blocked", blocked)
		}
	}
	cases := map[string]string{
		"":            "",
		"pod":         "pod",
		"pods":        "pod",
		"deploy":      "deployment",
		"deployments": "deployment",
		"sts":         "statefulset",
		"ds":          "daemonset",
		"job":         "job",
		"cj":          "cronjob",
		"svc":         "service",
		"node":        "node",
		"cm":          "configmap",
		"ing":         "ingress",
		"pvc":         "pvc",
		"helm":        "helm",
		"events":      "event",
	}
	for in, want := range cases {
		spec, err := resolveKubeInspectKind(in)
		if err != nil {
			t.Errorf("resolveKubeInspectKind(%q): unexpected error: %v", in, err)
			continue
		}
		if spec.canonical != want {
			t.Errorf("resolveKubeInspectKind(%q) = %q, want %q", in, spec.canonical, want)
		}
	}
}

func TestResolveAllowedKubeContext(t *testing.T) {
	infra := mcpInfraSnapshot{
		kubeContexts: []inventory.KubeContext{
			{Name: "corp-prod", Cluster: "eks-prod", Namespace: "payments"},
			{Name: "kind-dev", Cluster: "kind-dev", Namespace: "default"},
		},
		currentKubeContext:  "corp-prod",
		allowedKubeContexts: []string{"kind-dev"},
	}

	if _, err := resolveAllowedKubeContext(infra, ""); err == nil {
		t.Fatal("expected current context without Allow MCP to be rejected")
	}
	if _, err := resolveAllowedKubeContext(infra, "corp-prod"); err == nil {
		t.Fatal("expected corp-prod without Allow MCP to be rejected")
	}
	got, err := resolveAllowedKubeContext(infra, "kind-dev")
	if err != nil {
		t.Fatalf("expected kind-dev to be allowed: %v", err)
	}
	if got.Name != "kind-dev" {
		t.Fatalf("got %q, want kind-dev", got.Name)
	}
}

func TestResolveMCPDockerTarget(t *testing.T) {
	infra := mcpInfraSnapshot{
		dockerBinary: "/usr/local/bin/docker",
		dockerContexts: []inventory.DockerContext{
			{Name: "remote-ssh", Endpoint: "ssh://", Local: false},
			{Name: "colima", Endpoint: "unix:///tmp/colima.sock", Engine: "Colima", Local: true, Status: "available"},
		},
		currentDockerContext: "colima",
	}

	if _, err := resolveMCPDockerTarget(infra, "remote-ssh"); err == nil {
		t.Fatal("expected remote Docker context to be rejected")
	}
	got, err := resolveMCPDockerTarget(infra, "")
	if err != nil {
		t.Fatalf("resolveMCPDockerTarget: %v", err)
	}
	if got.Context != "colima" || got.Endpoint != "unix:///tmp/colima.sock" {
		t.Fatalf("unexpected target: %+v", got)
	}
}

func TestValidLogDurationAndFilter(t *testing.T) {
	for _, ok := range []string{"30s", "5m", "1h", "2d"} {
		if !validLogDuration(ok) {
			t.Errorf("expected %q to be valid", ok)
		}
	}
	for _, bad := range []string{"", "0m", "-5m", "5m;rm -rf /", "abc", "--all"} {
		if validLogDuration(bad) {
			t.Errorf("expected %q to be invalid", bad)
		}
	}

	filtered := filterLogLines([]string{"INFO ready", "ERROR panic: nil ptr", "warn retry"}, "error")
	if len(filtered) != 1 || filtered[0] != "ERROR panic: nil ptr" {
		t.Fatalf("unexpected filtered lines: %v", filtered)
	}
}

func TestSummarizeKubePodAndDockerDetailNoSecretValues(t *testing.T) {
	now := time.Now()
	pod := kube.Pod{
		Name:      "api-0",
		Namespace: "prod",
		Phase:     "Running",
		Ready:     0,
		Restarts:  4,
		Created:   now.Add(-15 * time.Minute),
		Containers: []kube.Container{{
			Name:     "api",
			Image:    "api:1",
			State:    "waiting",
			Reason:   "CrashLoopBackOff",
			Restarts: 4,
			Last:     &kube.Run{ExitCode: 137, Reason: "OOMKilled"},
			Env: []kube.EnvVar{
				{Name: "DB_PASSWORD", Value: "top-secret-password"},
				{Name: "LOG_LEVEL", Value: "info"},
			},
		}},
	}
	ps := summarizeKubePod(pod, now)
	if !ps.Problem {
		t.Fatal("expected crashing pod to be marked as problem")
	}
	if len(ps.Containers) != 1 || ps.Containers[0].LastExitCode != 137 || ps.Containers[0].LastReason != "OOMKilled" {
		t.Fatalf("unexpected container summary: %+v", ps.Containers)
	}
	if len(ps.Containers[0].EnvKeys) != 2 {
		t.Fatalf("expected 2 env keys, got %v", ps.Containers[0].EnvKeys)
	}

	c := docker.Container{ID: "abcdef1234567890", Name: "web", Image: "nginx"}
	c.State.Status = "running"
	c.State.Error = "failed with Bearer supersecrettoken12345"
	detail := docker.ContainerDetail{
		EnvKeys: []string{"API_KEY", "PORT"},
		Health: []docker.HealthCheck{{
			ExitCode: 1,
			Output:   "curl failed: Authorization: Bearer anothersecrettoken999",
		}},
	}
	ds := summarizeDockerDetail(c, detail)
	if strings.Contains(ds.Error, "supersecrettoken12345") {
		t.Fatalf("container error leaked token: %q", ds.Error)
	}
	if len(ds.HealthLog) != 1 || strings.Contains(ds.HealthLog[0], "anothersecrettoken999") {
		t.Fatalf("health log leaked token: %v", ds.HealthLog)
	}
}
