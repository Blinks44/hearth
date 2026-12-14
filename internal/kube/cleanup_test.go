package kube

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/Blinks44/hearth/internal/run"
)

type cleanupRunner func(ctx context.Context, cmd run.Cmd) (run.Result, error)

func (f cleanupRunner) Run(ctx context.Context, cmd run.Cmd) (run.Result, error) { return f(ctx, cmd) }

func TestSearchCleanup(t *testing.T) {
	t.Parallel()
	r := cleanupRunner(func(_ context.Context, cmd run.Cmd) (run.Result, error) {
		if len(cmd.Args) < 5 {
			t.Fatalf("short args: %v", cmd.Args)
		}
		res := cmd.Args[4]
		switch res {
		case "deployments.v1.apps":
			return run.Result{Stdout: []byte("stories-api\tu-dep\t\t\tapp=stories,\nother-api\tu-oth\t\t\tapp=other,\n")}, nil
		case "services":
			return run.Result{Stdout: []byte("stories-api\tu-svc\t\t\tapp=stories,\n")}, nil
		case "secrets":
			return run.Result{Stdout: []byte(
				"stories-api-secret\tu-sec\t\tOpaque\tapp=stories,\n" +
					"sh.helm.release.v1.stories.v1\tu-helm\t\thelm.sh/release.v1\tapp=stories,\n" +
					"stories-deleting\tu-del\t2026-12-14T00:00:00Z\tOpaque\tapp=stories,\n",
			)}, nil
		case "verticalpodautoscalers.v1.autoscaling.k8s.io":
			return run.Result{ExitCode: 1, Stderr: []byte(`error: the server doesn't have a resource type "verticalpodautoscalers"`)}, nil
		case "networkpolicies.v1.networking.k8s.io":
			return run.Result{ExitCode: 1, Stderr: []byte(`Error from server (Forbidden): networkpolicies is forbidden`)}, nil
		default:
			return run.Result{}, nil
		}
	})

	target := Target{Kubectl: "kubectl", Context: "staging-n3"}
	scan, err := SearchCleanup(t.Context(), r, nil, target, "digital", "stories", nil)
	if err != nil {
		t.Fatalf("SearchCleanup: %v", err)
	}
	var got []string
	for _, item := range scan.Items {
		got = append(got, item.Kind+"/"+item.Name)
	}
	want := []string{"Deployment/stories-api", "Service/stories-api", "Secret/stories-api-secret"}
	if !slices.Equal(got, want) {
		t.Fatalf("items = %v, want %v", got, want)
	}
	if !slices.Equal(scan.Warnings, []string{"NetworkPolicy"}) {
		t.Fatalf("warnings = %v, want [NetworkPolicy]", scan.Warnings)
	}

	// Label selector search.
	labelScan, err := SearchCleanup(t.Context(), r, nil, target, "digital", "app=stories", nil)
	if err != nil {
		t.Fatalf("SearchCleanup label: %v", err)
	}
	if len(labelScan.Items) != 3 {
		t.Fatalf("label items = %+v, want 3", labelScan.Items)
	}
}

func TestRelatedCleanup(t *testing.T) {
	t.Parallel()
	r := cleanupRunner(func(_ context.Context, cmd run.Cmd) (run.Result, error) {
		args := strings.Join(cmd.Args, " ")
		switch {
		case strings.Contains(args, "get deployments.apps stories-api"):
			return run.Result{Stdout: []byte(`{
				"metadata":{"name":"stories-api","namespace":"digital","uid":"u-dep"},
				"spec":{"template":{
					"metadata":{"labels":{"app":"stories-api"}},
					"spec":{
						"serviceAccountName":"default",
						"containers":[{"name":"api","envFrom":[{"secretRef":{"name":"stories-secret"}},{"configMapRef":{"name":"stories-cfg"}}]}]
					}
				}}
			}`)}, nil
		case strings.Contains(args, "get horizontalpodautoscalers.v2.autoscaling"):
			return run.Result{Stdout: []byte(`{"items":[{"metadata":{"name":"stories-api","namespace":"digital","uid":"u-hpa"},"spec":{"scaleTargetRef":{"apiVersion":"apps/v1","kind":"Deployment","name":"stories-api"},"maxReplicas":5}}]}`)}, nil
		case strings.Contains(args, "get verticalpodautoscalers.v1.autoscaling.k8s.io"):
			return run.Result{Stdout: []byte(`{"items":[{"metadata":{"name":"stories-vpa","namespace":"digital","uid":"u-vpa"},"spec":{"targetRef":{"apiVersion":"apps/v1","kind":"Deployment","name":"stories-api"}}}]}`)}, nil
		case strings.Contains(args, "get services"):
			return run.Result{Stdout: []byte(`{"items":[{"metadata":{"name":"stories-svc","namespace":"digital","uid":"u-svc"},"spec":{"selector":{"app":"stories-api"}}},{"metadata":{"name":"other-svc","namespace":"digital","uid":"u-osvc"},"spec":{"selector":{"app":"other"}}}]}`)}, nil
		case strings.Contains(args, "get ingresses.networking.k8s.io"):
			return run.Result{Stdout: []byte(`{"items":[{"metadata":{"name":"stories-ing","namespace":"digital","uid":"u-ing"},"spec":{"tls":[{"secretName":"stories-tls"}],"rules":[{"host":"stories.example","http":{"paths":[{"path":"/","backend":{"service":{"name":"stories-svc","port":{"number":80}}}}]}}]}}]}`)}, nil
		case strings.Contains(args, "get poddisruptionbudgets.v1.policy"):
			return run.Result{Stdout: []byte(`{"items":[{"metadata":{"name":"stories-pdb","namespace":"digital","uid":"u-pdb"},"spec":{"selector":{"matchLabels":{"app":"stories-api"}}}}]}`)}, nil
		case strings.Contains(args, "get configmaps"):
			return run.Result{Stdout: []byte("stories-cfg\tu-cm\t\t\t\n")}, nil
		case strings.Contains(args, "get secrets"):
			return run.Result{Stdout: []byte("stories-secret\tu-sec\t\tOpaque\t\nstories-tls\tu-tls\t\tkubernetes.io/tls\t\n")}, nil
		default:
			return run.Result{Stdout: []byte(`{"items":[]}`)}, nil
		}
	})

	root := CleanupItem{Kind: "Deployment", Namespace: "digital", Name: "stories-api", UID: "u-dep"}
	scan, err := RelatedCleanup(t.Context(), r, nil, Target{Kubectl: "kubectl", Context: "prod-n3"}, root)
	if err != nil {
		t.Fatalf("RelatedCleanup: %v", err)
	}
	var got []string
	for _, item := range scan.Items {
		got = append(got, item.Kind+"/"+item.Name)
	}
	want := []string{
		"Deployment/stories-api",
		"HorizontalPodAutoscaler/stories-api",
		"PodDisruptionBudget/stories-pdb",
		"VerticalPodAutoscaler/stories-vpa",
		"Ingress/stories-ing",
		"Service/stories-svc",
		"ConfigMap/stories-cfg",
		"Secret/stories-secret",
		"Secret/stories-tls",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("related items = %v, want %v", got, want)
	}
}
