package ui

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/kube"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/locales"
)

func TestKubeContextQuickSwitchPinned(t *testing.T) {
	a := kubeApp()
	var watches clusterWatches
	a.WatchCluster = watches.watch
	a.BuildPlan = func(build func(sysenv.Env, ops.Terminal) (ops.Plan, error), done func(ops.Plan, error)) {
		done(ops.Plan{Title: "ok"}, nil)
	}
	a.KubePinnedContexts = []string{"staging"}
	settingsSaved := 0
	a.OnSettings = func() { settingsSaved++ }
	a.openCluster("kind-dev")

	tt := ui.NewTester(a.View, 1280, 820)
	a.NotifyAll()
	tt.Advance(time.Second)

	// Open switcher via Cmd+Shift+K shortcut.
	tt.Key(ui.Cmd|ui.Shift, ui.KeyK)
	tt.Frame()
	if !a.cluster.contextOpen {
		t.Fatal("expected Cmd+Shift+K to open context switcher")
	}
	hasTexts(t, tt, "PINNED", "staging", "production")

	// Unpin staging and verify settings callback fires.
	if err := tt.Click(locales.KubeContextUnpin()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if slices.Contains(a.KubePinnedContexts, "staging") {
		t.Fatalf("expected staging to be unpinned, got %v", a.KubePinnedContexts)
	}
	if settingsSaved != 1 {
		t.Fatalf("OnSettings called %d times, want 1", settingsSaved)
	}

	// Filter contexts.
	a.cluster.contextQuery = "prod"
	a.NotifyAll()
	tt.Frame()
	hasTexts(t, tt, "production")
	if tt.HasText("cluster eks-staging") {
		t.Fatalf("expected staging to be filtered out by query 'prod'")
	}
}

func TestKubeConfigMapAndSecretKVEditor(t *testing.T) {
	a := kubeApp()
	var watches clusterWatches
	a.WatchCluster = watches.watch

	planBuilt := 0
	a.BuildPlan = func(build func(sysenv.Env, ops.Terminal) (ops.Plan, error), done func(ops.Plan, error)) {
		planBuilt++
		done(ops.Plan{Title: "Update keys"}, nil)
	}

	var deliverCM func(map[string]string, error)
	a.ReadConfigMapData = func(_ kube.Target, namespace, name string, done func(map[string]string, error)) func() {
		if namespace != "default" || name != "app-config" {
			t.Fatalf("unexpected ReadConfigMapData target %s/%s", namespace, name)
		}
		deliverCM = done
		return func() {}
	}

	a.openCluster("kind-dev")
	a.selectClusterKind(kindConfigMaps, nil)
	tt := ui.NewTester(a.View, 1280, 820)
	a.NotifyAll()
	tt.Advance(time.Second)

	watches.got[len(watches.got)-1](kube.Cluster{
		Taken: time.Unix(1_000_000, 0),
		Resources: &kube.ResourceList{
			Kind: kube.ConfigMaps,
			Items: []kube.Resource{{
				Kind:      kube.ConfigMaps,
				Namespace: "default",
				Name:      "app-config",
				UID:       "cm-1",
				Keys:      []string{"LOG_LEVEL", "PORT"},
			}},
		},
	}, nil)
	tt.Frame()
	tt.Advance(time.Second)

	if err := tt.Click("app-config"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click(locales.KubeKvEdit()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if deliverCM == nil {
		t.Fatal("expected ReadConfigMapData to be called")
	}
	deliverCM(map[string]string{"LOG_LEVEL": "info", "PORT": "8080"}, nil)
	tt.Frame()
	if len(a.cluster.kv.rows) != 2 {
		t.Fatalf("expected 2 loaded ConfigMap KV rows, got %d", len(a.cluster.kv.rows))
	}
	hasTexts(t, tt, locales.KubeKvAdd(), locales.KubeKvApply())

	// Modify a value and trigger Review changes…
	a.cluster.kv.rows[0].value = "debug"
	a.NotifyAll()
	tt.Frame()
	if err := tt.Click(locales.KubeKvApply()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if planBuilt != 1 {
		t.Fatalf("expected ConfigMap KV apply to call BuildPlan once, got %d", planBuilt)
	}
	a.op = nil

	// Switch to Secrets and test masked KV editing.
	a.selectClusterKind(kindSecrets, nil)
	a.NotifyAll()
	tt.Advance(time.Second)
	watches.got[len(watches.got)-1](kube.Cluster{
		Taken: time.Unix(1_000_000, 0),
		Secrets: []kube.Secret{{
			UID:       "sec-1",
			Name:      "api-secret",
			Namespace: "default",
			Type:      "Opaque",
			Created:   time.Unix(1_000_000, 0),
			Keys:      []kube.SecretKey{{Name: "API_TOKEN", Bytes: 24}},
		}},
	}, nil)
	tt.Frame()
	tt.Advance(time.Second)

	if err := tt.Click("api-secret"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click(locales.KubeKvEdit()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(a.cluster.kv.rows) != 1 || a.cluster.kv.rows[0].key != "API_TOKEN" {
		t.Fatalf("unexpected Secret KV rows: %+v", a.cluster.kv.rows)
	}
	hasTexts(t, tt, locales.KubeKvSecretMasked())
	// Update masked secret key and submit.
	a.cluster.kv.rows[0].value = "new-secret-value"
	a.cluster.kv.rows[0].touched = true
	a.NotifyAll()
	tt.Frame()
	if err := tt.Click(locales.KubeKvApply()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if planBuilt != 2 {
		t.Fatalf("expected Secret KV apply to call BuildPlan, got %d", planBuilt)
	}
}

func TestKubeAccessRoleBoundBy(t *testing.T) {
	a := kubeApp()
	var watches clusterWatches
	a.WatchCluster = watches.watch
	a.openCluster("kind-dev")
	a.selectClusterKind(kindAccess, nil)
	a.setNamespaces("kind-dev", []string{"shop"})

	tt := ui.NewTester(a.View, 1280, 820)
	a.NotifyAll()
	tt.Advance(time.Second)

	role := kube.Resource{
		Kind:      kube.Roles,
		Namespace: "shop",
		Name:      "pod-reader",
		UID:       "role-1",
		RBAC:      &kube.RBACDetails{Rules: []kube.RBACRule{{Resources: []string{"pods"}, Verbs: []string{"get", "list"}}}},
	}
	binding := kube.Resource{
		Kind:      kube.RoleBindings,
		Namespace: "shop",
		Name:      "devs-read-pods",
		UID:       "rb-1",
		RBAC: &kube.RBACDetails{
			RoleRef:  kube.RBACRoleRef{Kind: "Role", Name: "pod-reader"},
			Subjects: []kube.RBACSubject{{Kind: "Group", Name: "developers"}},
		},
	}
	watches.got[len(watches.got)-1](kube.Cluster{
		Taken: time.Unix(1_000_000, 0),
		Access: &kube.AccessReview{
			Namespace: "shop",
			Resources: []kube.ResourceList{
				{Kind: kube.Roles, Items: []kube.Resource{role}},
				{Kind: kube.RoleBindings, Items: []kube.Resource{binding}},
			},
		},
	}, nil)
	tt.Frame()
	tt.Advance(time.Second)

	// Switch to Roles tab and verify reverse "Bound by" link.
	a.cluster.access.tab = accessRolesTab
	a.cluster.access.selected = accessObjectKey(role)
	a.NotifyAll()
	tt.Frame()
	hasTexts(t, tt, "pod-reader", "BOUND BY", "RoleBinding devs-read-pods")

	// Clicking Open on the binding navigates to it on the Bindings tab.
	if err := tt.Click(locales.KubeClusterOpen()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.cluster.access.tab != accessBindingsTab || a.cluster.access.selected != accessObjectKey(binding) {
		t.Fatalf("expected navigation to RoleBinding on Bindings tab, got tab=%d selected=%q", a.cluster.access.tab, a.cluster.access.selected)
	}
}

func TestKubeMultiEngineLocalClusters(t *testing.T) {
	a := kubeApp()
	a.BuildPlan = func(build func(sysenv.Env, ops.Terminal) (ops.Plan, error), done func(ops.Plan, error)) {
		var term ops.Terminal
		p, err := build(sysenv.Env{}, term)
		done(p, err)
	}
	a.router.Push(kubePage)
	cli := a.Snapshot.Tools[0].Cli
	cli.Tools = append(cli.Tools,
		inventory.Installation{Tool: "k3d", Version: "5.8.0", Path: "/opt/homebrew/bin/k3d", OnPath: 1,
			Source: inventory.Source{Kind: inventory.KindPackageManager, Manager: "brew"}},
		inventory.Installation{Tool: "minikube", Version: "1.34.0", Path: "/opt/homebrew/bin/minikube", OnPath: 1,
			Source: inventory.Source{Kind: inventory.KindPackageManager, Manager: "brew"}},
	)
	cli.LocalClusters = []inventory.LocalKubeCluster{
		{Engine: "k3d", Name: "lab", Context: "k3d-lab", Status: "running", Nodes: 3, Running: 3},
		{Engine: "minikube", Name: "mk-dev", Context: "mk-dev", Status: "stopped", Version: "v1.31.2", Nodes: 1, Running: 0},
	}

	tt := ui.NewTester(a.View, 1280, 820)
	tt.Advance(time.Second)

	// Only detected clusters are shown; unconfigured engines like OrbStack/Colima are hidden.
	hasTexts(t, tt, "lab", "k3d · 3 nodes · running", "mk-dev", "minikube · v1.31.2 · stopped")
	if tt.HasText("OrbStack") || tt.HasText("Docker Desktop") {
		t.Fatal("unconfigured local engines should not appear in local clusters card")
	}

	// Clicking Stop on running k3d cluster proposes a plan.
	if err := tt.Click(locales.KubeLocalStop()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.op == nil || a.op.plan.Title != locales.KubeLocalStopTitle("k3d", "lab") {
		t.Fatalf("unexpected stop plan: %+v", a.op)
	}
	a.op = nil

	// Open create dialog and switch engine to minikube.
	a.openKindDialog()
	a.NotifyAll()
	tt.Frame()
	// First installed engine in localCreateEngines is k3d (since kind is not installed in this fixture).
	if a.kind.engine != 1 {
		t.Fatalf("expected default engine index 1 (k3d), got %d", a.kind.engine)
	}
	hasTexts(t, tt, "k3d 5.8.0 · brew", "context k3d-dev")
	if err := tt.Click("minikube"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	hasTexts(t, tt, "minikube 1.34.0 · brew", "minikube start -p dev")
	if err := tt.Click(locales.Next()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.op == nil || a.op.plan.Title != locales.KubeLocalStartTitle("minikube", "dev") {
		t.Fatalf("unexpected create plan: %+v", a.op)
	}
}
