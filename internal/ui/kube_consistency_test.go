package ui

import (
	"fmt"
	"math"
	"testing"
	"time"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/kube"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/locales"
)

func TestKubeClusterConsistency(t *testing.T) {
	now := time.Unix(1_000_000, 0)
	podsCount := 3

	type kindCheck struct {
		name       string
		kind       int
		pinned     bool
		cluster    kube.Cluster
		expandPods bool
		clickRow   string
		detailSnap string
	}
	checks := []kindCheck{
		{
			name: "pods", kind: kindPods, pinned: true, expandPods: true, clickRow: "api-server-0", detailSnap: "consistency-pod",
			cluster: kube.Cluster{
				Taken: now,
				Pods: []kube.Pod{{
					UID: "pod-1", Namespace: "default", Name: "api-server-0", Phase: "Running",
					Ready: 1, Containers: []kube.Container{{Name: "api", Ready: true, State: "running"}},
					Created: now.Add(-2 * time.Hour),
				}},
			},
		},
		{
			name: "deployments", kind: kindDeployments, pinned: true, clickRow: "api-server", detailSnap: "consistency-dep",
			cluster: kube.Cluster{
				Taken: now,
				Deployments: []kube.Deployment{{
					UID: "dep-1", Namespace: "default", Name: "api-server",
					Replicas: 2, Ready: 2, Updated: 2, Available: 2, Pods: 2,
					Images: []string{"ghcr.io/example/api:1.2.0"}, Strategy: "RollingUpdate",
					Created: now.Add(-4 * time.Hour),
				}},
			},
		},
		{
			name: "services", kind: kindServices, pinned: true, clickRow: "default/api-svc", detailSnap: "consistency-svc",
			cluster: kube.Cluster{
				Taken: now,
				Services: []kube.Service{{
					UID: "svc-1", Namespace: "default", Name: "api-svc", Type: "ClusterIP",
					ClusterIP: "10.96.0.10", HasSelector: true, PodsKnown: true, Pods: 2, Ready: 2,
					Ports:   []kube.ServicePort{{Port: 80, Target: "8080", Protocol: "TCP"}},
					Created: now.Add(-3 * time.Hour),
				}},
			},
		},
		{
			name: "jobs", kind: kindJobs, pinned: true, clickRow: "migrate-db",
			cluster: kube.Cluster{
				Taken: now,
				Batch: &kube.Batch{
					Jobs: []kube.Job{{
						UID: "job-1", Namespace: "default", Name: "migrate-db",
						State: kube.JobSucceeded, Want: 1, Completed: 1,
						Created: now.Add(-30 * time.Minute),
					}},
				},
			},
		},
		{
			name: "helm", kind: kindHelm, clickRow: "default/checkout-api", detailSnap: "consistency-helm",
			cluster: kube.Cluster{
				Taken: now,
				HelmReleases: []kube.HelmRelease{{
					Name: "checkout-api", Namespace: "default", Revision: "26",
					Chart: "checkout-api-1.0.0", AppVersion: "rev-d45b70e8", Status: "deployed",
				}},
			},
		},
		{
			name: "secrets", kind: kindSecrets, pinned: true, clickRow: "api-credentials", detailSnap: "consistency-secret",
			cluster: kube.Cluster{
				Taken: now,
				Secrets: []kube.Secret{{
					UID: "sec-1", Namespace: "default", Name: "api-credentials",
					Type: "Opaque", Keys: []kube.SecretKey{{Name: "token", Bytes: 24}},
					Created: now.Add(-12 * time.Hour),
				}},
			},
		},
		{
			name: "nodes", kind: kindNodes, clickRow: "worker-1", detailSnap: "consistency-node",
			cluster: kube.Cluster{
				Taken: now,
				Resources: &kube.ResourceList{Kind: kube.Nodes, Items: []kube.Resource{{
					Kind: kube.Nodes, Name: "worker-1", UID: "node-1", Created: now.Add(-48 * time.Hour),
					Node: &kube.Node{Ready: true, Roles: []string{"worker"}, Version: "v1.31.0"},
				}}},
			},
		},
		{
			name: "namespaces", kind: kindNamespaces, clickRow: "shop", detailSnap: "consistency-ns",
			cluster: kube.Cluster{
				Taken: now,
				Resources: &kube.ResourceList{Kind: kube.NamespaceKind, Items: []kube.Resource{{
					Kind: kube.NamespaceKind, Name: "shop", UID: "ns-1", Created: now.Add(-72 * time.Hour),
					NamespaceInfo: &kube.NamespaceInfo{Phase: "Active", Pods: &podsCount},
				}}},
			},
		},
		{
			name: "events", kind: kindEvents, detailSnap: "consistency-events",
			cluster: kube.Cluster{
				Taken: now,
				EventsList: []kube.Event{{
					Namespace: "default", Type: "Warning", Reason: "BackOff",
					Object:  kube.Owner{Kind: "Pod", Name: "api-server-0"},
					Message: "Back-off restarting failed container", Count: 3,
					Last: now.Add(-2 * time.Minute),
				}},
			},
		},
	}

	type viewport struct {
		lang string
		w, h int
	}
	viewports := []viewport{
		{lang: "en", w: 1280, h: 820},
		{lang: "ru", w: 1280, h: 820},
		{lang: "ru", w: 1000, h: 680},
	}

	for _, vp := range viewports {
		t.Run(fmt.Sprintf("%s-%dx%d", vp.lang, vp.w, vp.h), func(t *testing.T) {
			i18n.SetLocaleFunc(func() string { return vp.lang })
			t.Cleanup(func() { i18n.SetLocaleFunc(nil) })

			a := kubeApp()
			var watches clusterWatches
			a.WatchCluster = watches.watch
			a.BuildPlan = func(_ func(sysenv.Env, ops.Terminal) (ops.Plan, error), done func(ops.Plan, error)) {
				done(ops.Plan{Title: "Plan", Action: "Apply"}, nil)
			}
			a.StreamLogs = func(kube.Logs, func([]kube.LogLine), func(error)) func() { return func() {} }
			a.ReadHelmHistory = func(_ kube.HelmTarget, done func([]kube.HelmRevision, error)) func() {
				done([]kube.HelmRevision{
					{Revision: 26, Chart: "checkout-api-1.0.0", AppVersion: "rev-d45b70e8", Status: "deployed", Updated: now.Format(time.RFC3339), Description: "Upgrade complete"},
					{Revision: 25, Chart: "checkout-api-1.0.0", AppVersion: "rev-a12b34c", Status: "superseded", Updated: now.Add(-time.Hour).Format(time.RFC3339), Description: "Upgrade complete"},
				}, nil)
				return func() {}
			}
			a.openCluster("kind-dev")

			tt := ui.NewTester(a.View, float32(vp.w), float32(vp.h))
			a.NotifyAll()
			tt.Advance(time.Second)

			feed := func(cl kube.Cluster) {
				watches.got[len(watches.got)-1](cl, nil)
				tt.Frame()
				tt.Advance(time.Second)
			}

			var pinnedToolbarY, detailOffsetY float32
			for _, tc := range checks {
				a.selectClusterKind(tc.kind, nil)
				a.NotifyAll()
				tt.Frame()
				if tc.expandPods {
					expandGroups(a, tc.cluster)
				}
				feed(tc.cluster)

				// Toolbar stays vertically aligned across all pinned kinds.
				allTab, ok := tt.Find(locales.TabAll())
				if !ok {
					t.Fatalf("%s: missing All filter segment; texts=%v", tc.name, tt.Texts())
				}
				if tc.pinned {
					if pinnedToolbarY == 0 {
						pinnedToolbarY = allTab.Y
					} else if math.Abs(float64(allTab.Y-pinnedToolbarY)) > 2 {
						t.Fatalf("%s: pinned toolbar jumped vertically: got Y=%.1f, want %.1f", tc.name, allTab.Y, pinnedToolbarY)
					}
				}

				if tc.clickRow == "" {
					if tc.detailSnap != "" && vp.w == 1280 {
						screenshot(t, tt, fmt.Sprintf("%s-%s", tc.detailSnap, vp.lang))
					}
					continue
				}

				if err := tt.Click(tc.clickRow); err != nil {
					t.Fatalf("%s: click %q: %v", tc.name, tc.clickRow, err)
				}
				tt.Advance(time.Second)
				closeBtn, ok := tt.Find(locales.KubeCloseDetails())
				if !ok {
					t.Fatalf("%s: detail header missing close button", tc.name)
				}
				// Distance from the toolbar to the detail close button stays
				// constant across all resource kinds and viewport widths.
				offset := closeBtn.Y - allTab.Y
				if detailOffsetY == 0 {
					detailOffsetY = offset
				} else if math.Abs(float64(offset-detailOffsetY)) > 2 {
					t.Fatalf("%s: toolbar-to-detail offset jumped: got %.1f, want %.1f (toolbar Y=%.1f, close Y=%.1f)",
						tc.name, offset, detailOffsetY, allTab.Y, closeBtn.Y)
				}
				if tc.detailSnap != "" && vp.w == 1280 {
					screenshot(t, tt, fmt.Sprintf("%s-%s", tc.detailSnap, vp.lang))
				}
				if err := tt.Click(locales.KubeCloseDetails()); err != nil {
					t.Fatalf("%s: close detail: %v", tc.name, err)
				}
				tt.Frame()
			}
		})
	}
}
