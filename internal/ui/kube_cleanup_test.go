package ui

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/kube"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/locales"
)

type cleanupFakeRunner func(ctx context.Context, cmd run.Cmd) (run.Result, error)

func (f cleanupFakeRunner) Run(ctx context.Context, cmd run.Cmd) (run.Result, error) {
	return f(ctx, cmd)
}

func TestKubeCleanupFilterAndRelated(t *testing.T) {
	for _, tc := range []struct {
		name   string
		locale string
		w, h   int
	}{
		{name: "en-1280", locale: "en", w: 1280, h: 820},
		{name: "ru-1000", locale: "ru", w: 1000, h: 680},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.locale != "en" {
				i18n.SetLocaleFunc(func() string { return tc.locale })
				t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
			}
			a := kubeApp()
			var watches clusterWatches
			a.WatchCluster = watches.watch
			a.BuildPlan = func(build func(sysenv.Env, ops.Terminal) (ops.Plan, error), done func(ops.Plan, error)) {
				done(build(nil, nil))
			}
			a.Runner = cleanupFakeRunner(func(_ context.Context, cmd run.Cmd) (run.Result, error) {
				if slices.Contains(cmd.Args, "config") {
					return run.Result{Stdout: []byte("cluster")}, nil
				}
				if slices.Contains(cmd.Args, "delete") {
					var opts struct{ DryRun []string }
					_ = json.NewDecoder(cmd.Stdin).Decode(&opts)
					return run.Result{}, nil
				}
				switch {
				case slices.Contains(cmd.Args, "/apis/apps/v1/namespaces/digital/deployments/stories-api"):
					return run.Result{Stdout: []byte(`{"apiVersion":"apps/v1","kind":"Deployment","metadata":{"name":"stories-api","namespace":"digital","uid":"u-dep","resourceVersion":"1"}}`)}, nil
				case slices.Contains(cmd.Args, "/apis/autoscaling.k8s.io/v1/namespaces/digital/verticalpodautoscalers/stories-vpa"):
					return run.Result{Stdout: []byte(`{"apiVersion":"autoscaling.k8s.io/v1","kind":"VerticalPodAutoscaler","metadata":{"name":"stories-vpa","namespace":"digital","uid":"u-vpa","resourceVersion":"2"}}`)}, nil
				case slices.Contains(cmd.Args, "/api/v1/namespaces/digital/secrets/stories-secret"):
					return run.Result{Stdout: []byte(`{"apiVersion":"v1","kind":"Secret","metadata":{"name":"stories-secret","namespace":"digital","uid":"u-sec","resourceVersion":"3"}}`)}, nil
				}
				return run.Result{}, fmt.Errorf("unexpected cmd: %v", cmd.Args)
			})
			a.SearchKubeCleanup = func(_ kube.Target, ns, query string, _ []kube.CustomDefinition, done func(kube.CleanupScan, error)) func() {
				done(kube.CleanupScan{
					Items: []kube.CleanupItem{
						{Kind: "Deployment", Namespace: ns, Name: "stories-api", UID: "u-dep", Selected: true},
						{Kind: "VerticalPodAutoscaler", APIGroup: "autoscaling.k8s.io", APIVersion: "v1", Plural: "verticalpodautoscalers", Namespace: ns, Name: "stories-vpa", UID: "u-vpa", Selected: true},
						{Kind: "Secret", Namespace: ns, Name: "stories-secret", UID: "u-sec", Selected: true},
					},
				}, nil)
				return func() {}
			}
			a.LoadKubeRelated = func(_ kube.Target, root kube.CleanupItem, done func(kube.CleanupScan, error)) func() {
				done(kube.CleanupScan{
					Items: []kube.CleanupItem{
						{Kind: root.Kind, Namespace: root.Namespace, Name: root.Name, UID: root.UID, Selected: true},
						{Kind: "Secret", Namespace: root.Namespace, Name: "stories-secret", UID: "u-sec", Detail: "Env", Selected: true},
					},
				}, nil)
				return func() {}
			}

			a.setNamespaces("kind-dev", []string{"digital"})
			a.openCluster("kind-dev")
			tt := ui.NewTester(a.View, float32(tc.w), float32(tc.h))
			tt.Advance(time.Second)

			// 1. Open filter cleanup dialog from cluster header.
			if err := tt.Click(locales.KubeCleanupOpen()); err != nil {
				t.Fatalf("click cleanup open: %v", err)
			}
			tt.Advance(time.Second)
			hasTexts(t, tt, locales.KubeCleanupTitle())
			tt.Type("stories")
			tt.Key(0, ui.KeyEnter)
			tt.Advance(time.Second)
			hasTexts(t, tt, "stories-api", "stories-vpa", "stories-secret")
			if err := tt.Click(locales.KubeCleanupDeleteButton("3")); err != nil {
				t.Fatalf("click delete selected: %v", err)
			}
			tt.Advance(time.Second)
			if a.op == nil || !a.op.open || len(a.op.plan.Steps) != 3 {
				t.Fatalf("expected 3-step cleanup plan, got op=%+v", a.op)
			}
			// Close the proposed plan dialog so we can test related cleanup.
			a.op = nil
			a.NotifyAll()
			tt.Frame()

			// 2. Open Deployments, select stories-api, click "Delete with related…".
			if err := tt.Click("Deployments"); err != nil {
				t.Fatalf("click Deployments: %v", err)
			}
			tt.Advance(time.Second)
			watches.got[len(watches.got)-1](kube.Cluster{
				Taken: time.Unix(1_000_000, 0),
				Deployments: []kube.Deployment{
					{Namespace: "digital", Name: "stories-api", UID: "u-dep", Replicas: 1, Ready: 1},
				},
			}, nil)
			tt.Frame()
			tt.Advance(time.Second)
			if err := tt.Click("stories-api"); err != nil {
				t.Fatalf("click deployment row: %v", err)
			}
			tt.Advance(time.Second)
			if err := tt.Click(locales.KubeCleanupRelatedMenu()); err != nil {
				t.Fatalf("click delete with related: %v", err)
			}
			tt.Advance(time.Second)
			hasTexts(t, tt, locales.KubeCleanupRelatedTitle(), "stories-secret")
			if err := tt.Click(locales.KubeCleanupDeleteButton("2")); err != nil {
				t.Fatalf("click delete related selected: %v", err)
			}
			tt.Advance(time.Second)
			if a.op == nil || !a.op.open || len(a.op.plan.Steps) != 2 {
				t.Fatalf("expected 2-step related plan, got op=%+v", a.op)
			}
		})
	}
}
