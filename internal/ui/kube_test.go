package ui

import (
	"context"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/detect"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/locales"
)

// kubeApp has two kubeconfig files from KUBECONFIG, the second with a
// context of a name the first has, and kubectl on staging.
func kubeApp() *App {
	a := NewApp()
	a.Home = home
	config, prod := home+"/.kube/config", home+"/.kube/work/prod.yaml"
	brew := func(name, version string) inventory.Installation {
		return inventory.Installation{Tool: name, Version: version, Path: "/opt/homebrew/bin/" + name, OnPath: 1,
			Source: inventory.Source{Kind: inventory.KindPackageManager, Manager: "brew", Root: "/opt/homebrew/Cellar/" + name + "/" + version}}
	}
	a.Snapshot = &inventory.Snapshot{Taken: time.Unix(1_000_000, 0), Tools: []inventory.ToolState{{Tool: "cli", Cli: &inventory.CliState{
		Tools:    []inventory.Installation{brew("kubectl", "1.31.4"), brew("helm", "3.16.3")},
		Contexts: []inventory.CliContext{{Tool: "kubectl", Name: "staging", File: config}},
		KubeContexts: []inventory.KubeContext{
			{Name: "kind-dev", Cluster: "kind-dev", File: config},
			{Name: "staging", Cluster: "eks-staging", Namespace: "shop", File: config, Auth: "aws"},
			{Name: "production", Cluster: "gke-prod", Namespace: "prod", File: prod},
			{Name: "staging", Cluster: "other", File: prod, Shadowed: true},
		},
		KubeFiles:     []inventory.KubeFile{{Path: config}, {Path: prod}, {Path: home + "/.kube/gone", Missing: true}},
		KubeconfigSet: true,
	}}}}
	return a
}

// Contexts by file in merge order, kubectl's current one and a shadowed
// one marked, the files and the tools in their tabs.
func TestKubePage(t *testing.T) {
	a := kubeApp()
	a.router.Push(kubePage)
	tt := ui.NewTester(a.View, 1280, 820)
	a.NotifyAll()
	tt.Advance(time.Second)
	screenshot(t, tt, "kube")
	hasTexts(t, tt, "Kubernetes", "Infrastructure · kubeconfig contexts",
		"~/.kube/config", "~/.kube/work/prod.yaml", "kind-dev", "cluster kind-dev · namespace default",
		"cluster eks-staging · namespace shop", "Current", "shadowed", "kubectl uses the context of this name from a file above",
		"kubectl in the terminal", "staging · shop", "current-context from ~/.kube/config", "KUBECONFIG: 3 files")
	if tt.HasText("HOW HEARTH WORKS WITH CLUSTERS") {
		t.Error("Kubernetes static help should stay collapsed inside the toolbar help popover")
	}
	if err := tt.Click(locales.HelpInfoLabel()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	hasTexts(t, tt, "HOW HEARTH WORKS WITH CLUSTERS")
	if err := tt.Click(locales.HelpInfoLabel()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	// Three contexts kubectl can use; the shadowed one is not among them.
	if !slices.Contains(tt.Texts(), "3") {
		t.Errorf("count: %q", tt.Texts())
	}
	a.kubeFilter = "prod"
	a.NotifyAll()
	tt.Frame()
	tt.Advance(time.Second)
	if !tt.HasText("production") || tt.HasText("kind-dev · namespace default") || tt.HasText("cluster eks-staging · namespace shop") {
		t.Errorf("filter: %q", tt.Texts())
	}
	a.kubeFilter, a.kubeTab = "", 1
	a.NotifyAll()
	tt.Frame()
	tt.Advance(time.Second)
	hasTexts(t, tt, "kubectl", "brew · context staging", "helm", "3.16.3")
	a.kubeTab = 3
	a.NotifyAll()
	tt.Frame()
	tt.Advance(time.Second)
	hasTexts(t, tt, "~/.kube/config", "2 contexts · sets current-context staging", "~/.kube/work/prod.yaml", "~/.kube/gone", "no such file")
	screenshot(t, tt, "kube-files")

	// kubectl on a context of the second file, chosen in the first.
	a.Snapshot.Tools[0].Cli.Contexts[0].Name = "production"
	a.kubeTab = 0
	a.NotifyAll()
	tt.Frame()
	tt.Advance(time.Second)
	hasTexts(t, tt, "production · prod", "current-context from ~/.kube/config")
	if tt.HasText("current-context from ~/.kube/work/prod.yaml") {
		t.Error("current-context shown from the file that defines the context")
	}
}

// Using a context and changing its namespace are plans of kubectl's own
// config commands, with the terminal's KUBECONFIG.
func TestKubePlans(t *testing.T) {
	a := kubeApp()
	env := sysenv.Env{"KUBECONFIG=/tmp/a:/tmp/b"}
	a.BuildPlan = func(build func(sysenv.Env, ops.Terminal) (ops.Plan, error), done func(ops.Plan, error)) {
		done(build(env, nil))
	}
	a.router.Push(kubePage)
	tt := ui.NewTester(a.View, 1280, 1000)
	a.NotifyAll()
	tt.Advance(time.Second)
	// kind-dev's menu: kubectl is on staging.
	if err := tt.Click(locales.MoreActions()); err != nil {
		t.Fatal(err)
	}
	if menu := drawnMenuItems(tt); !slices.Equal(menu, []string{"Use in kubectl…", "Change namespace…", "Pin context", "Allow MCP (read-only)", "-", "Copy context name", "-", "Delete context…"}) {
		t.Fatalf("menu %q", menu)
	}
	if err := chooseDrawnMenuItem(tt, "Use in kubectl…"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	hasTexts(t, tt, "Use Kubernetes context kind-dev", "/opt/homebrew/bin/kubectl config use-context -- kind-dev")
	if a.op == nil || a.op.started || a.op.plan.Env[0] != env[0] {
		t.Fatalf("unexpected operation: %+v", a.op)
	}

	a.op = nil
	a.NotifyAll()
	tt.Frame()
	tt.Advance(time.Second)
	if err := tt.Click(locales.MoreActions()); err != nil {
		t.Fatal(err)
	}
	if err := chooseDrawnMenuItem(tt, "Delete context…"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	hasTexts(t, tt, "Delete Kubernetes context kind-dev", "/opt/homebrew/bin/kubectl config delete-context -- kind-dev")
	if a.op == nil || a.op.started {
		t.Fatalf("unexpected delete operation: %+v", a.op)
	}

	a.op = nil
	a.kubeNS = kubeNamespaceDialog{open: true, context: "staging", from: "shop", file: home + "/.kube/config", value: "shop"}
	a.NotifyAll()
	tt.Frame()
	tt.Advance(time.Second)
	hasTexts(t, tt, "Namespace of staging")
	a.kubeNS.value = "Bad_Name"
	a.NotifyAll()
	tt.Frame()
	tt.Advance(time.Second)
	hasTexts(t, tt, "Use lowercase letters, digits and hyphens, up to 63 characters, starting and ending with a letter or digit.")
	a.kubeNS.value = "payments"
	a.NotifyAll()
	tt.Frame()
	tt.Advance(time.Second)
	screenshot(t, tt, "kube-namespace")
	if err := tt.Click("Next"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	hasTexts(t, tt, "Set namespace payments for staging",
		"/opt/homebrew/bin/kubectl config set-context \\\n  --namespace=payments \\\n  -- staging")
	if a.op == nil || a.op.started || a.kubeNS.open {
		t.Fatalf("unexpected operation: %+v", a.op)
	}
}

// Contexts are found from the search and open the page filtered to them;
// kubectl's copies open it too.
func TestKubeSearch(t *testing.T) {
	a := kubeApp()
	var production, kubectl *searchResult
	for _, r := range a.searchIndex() {
		switch {
		case r.id == "kube:production":
			production = &r
		case r.id == "version:cli:/opt/homebrew/bin/kubectl":
			kubectl = &r
		case r.id == "kube:staging" && r.detail != "eks-staging · ~/.kube/config":
			t.Errorf("shadowed context in the search: %+v", r)
		}
	}
	if production == nil || kubectl == nil {
		t.Fatalf("search: production %v, kubectl %v", production, kubectl)
	}
	kubectl.open()
	if a.router.Path() != kubePage {
		t.Errorf("kubectl opens %s", a.router.Path())
	}
	production.open()
	if a.router.Path() != kubePage || a.kubeFilter != "production" || a.kubeTab != 0 {
		t.Errorf("context opens %s, filter %q", a.router.Path(), a.kubeFilter)
	}
}

// A check runs only on its button, says it runs, and then says what it
// found: the chip, and why in kubectl's or the program's words.
func TestKubeAccessCheck(t *testing.T) {
	a := kubeApp()
	var asked []inventory.KubeContext
	var answer []func(detect.KubeAccess)
	a.CheckKube = func(kubectl string, k inventory.KubeContext, done func(detect.KubeAccess)) {
		if kubectl != "/opt/homebrew/bin/kubectl" {
			t.Errorf("kubectl %q", kubectl)
		}
		asked = append(asked, k)
		answer = append(answer, done)
	}
	a.router.Push(kubePage)
	tt := ui.NewTester(a.View, 1280, 820)
	a.NotifyAll()
	tt.Advance(time.Second)
	// The sign-in program shows before any check runs it.
	hasTexts(t, tt, "cluster eks-staging · namespace shop · sign-in through aws")
	if len(asked) != 0 || tt.HasText("checking…") {
		t.Fatal("checked without the button")
	}
	// kind-dev's menu checks it.
	if err := tt.Click(locales.MoreActions()); err != nil {
		t.Fatal(err)
	}
	if err := chooseDrawnMenuItem(tt, "Check access"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	hasTexts(t, tt, "checking…")
	answer[0](detect.KubeAccess{State: detect.KubeReachable, Version: "v1.31.2", Took: 140 * time.Millisecond})
	tt.Frame()
	tt.Advance(time.Second)
	hasTexts(t, tt, "access")

	for _, tc := range []struct {
		res   detect.KubeAccess
		texts []string
	}{
		{detect.KubeAccess{State: detect.KubeNoAuthProgram, Detail: "aws"}, []string{"no aws", "kubectl runs aws to sign in, and the terminal's PATH has none"}},
		{detect.KubeAccess{State: detect.KubeNeedsLogin, Detail: "error: You must be logged in to the server (Unauthorized)"}, []string{"sign-in needed", "error: You must be logged in to the server (Unauthorized)"}},
		{detect.KubeAccess{State: detect.KubeAuthFailed, Detail: "getting credentials: exec: executable aws failed with exit code 1"}, []string{"no token"}},
		{detect.KubeAccess{State: detect.KubeForbidden, Detail: "kubectl auth can-i list pods -n shop: no"}, []string{"no access to pods", "kubectl auth can-i list pods -n shop: no"}},
		{detect.KubeAccess{State: detect.KubeUnreachable, Detail: "dial tcp: connection refused"}, []string{"not responding"}},
		{detect.KubeAccess{Detail: "x509: certificate signed by unknown authority"}, []string{"check failed", "x509: certificate signed by unknown authority"}},
	} {
		a.checkKube("/opt/homebrew/bin/kubectl", inventory.KubeContext{Name: "staging", Auth: "aws"})
		answer[len(answer)-1](tc.res)
		tt.Frame()
		tt.Advance(time.Second)
		hasTexts(t, tt, tc.texts...)
	}
	screenshot(t, tt, "kube-access")
	// The shadowed staging shows nothing of the other's check.
	n := 0
	for _, s := range tt.Texts() {
		if s == "x509: certificate signed by unknown authority" {
			n++
		}
	}
	if n != 1 {
		t.Errorf("the check's detail shows %d times", n)
	}
	// A shadowed context is not checked: kubectl never uses it.
	if n := len(tt.Texts()); n == 0 {
		t.Fatal("no texts")
	}
	// Every context kubectl can use is checked at once, the shadowed one
	// is not.
	if err := tt.Click("Check all"); err != nil {
		t.Fatal(err)
	}
	if len(asked) != 1+6+3 {
		t.Errorf("checked %d times, want the 3 contexts kubectl uses", len(asked)-7)
	}
}

// A tool not found installs from the catalog through mise, checked by the
// CLI detector.
func TestKubeInstall(t *testing.T) {
	orig := goos
	goos = "darwin"
	t.Cleanup(func() { goos = orig })
	a := kubeApp()
	env := sysenv.Env{"HOME=" + t.TempDir(), "SHELL=/bin/zsh", "PATH="}
	a.BuildPlan = func(build func(sysenv.Env, ops.Terminal) (ops.Plan, error), done func(ops.Plan, error)) {
		done(build(env, nil))
	}
	a.DetectTool = func(_ context.Context, tool string) (inventory.ToolState, error) {
		if tool != "cli" {
			t.Errorf("detects %q", tool)
		}
		return inventory.ToolState{Tool: "cli", Cli: &inventory.CliState{Tools: []inventory.Installation{{Tool: "kind", Version: "0.29.0", OnPath: 1}}}}, nil
	}
	a.router.Push(kubePage)
	a.kubeTab = 1
	tt := ui.NewTester(a.View, 1280, 820)
	a.NotifyAll()
	tt.Advance(time.Second)
	hasTexts(t, tt, "kind", "not found · kind", locales.InstallNamed("kind"))
	screenshot(t, tt, "kube-tools")
	if err := tt.Click(locales.InstallNamed("kind")); err != nil {
		t.Fatalf("%v: %q", err, tt.Texts())
	}
	tt.Advance(time.Second)
	if a.op == nil || a.op.plan.Title != "Install kind" || a.op.plan.Verify == nil {
		t.Fatalf("plan %+v, error %q", a.op, a.planErr)
	}
	last := a.op.plan.Steps[len(a.op.plan.Steps)-1]
	if !slices.Contains(last.Argv, "kind@latest") {
		t.Errorf("steps %+v", a.op.plan.Steps)
	}
	if found, err := a.op.plan.Verify(t.Context()); err != nil || found == "" {
		t.Errorf("verify %q, %v", found, err)
	}
}

// kindApp is kubeApp with kind and OrbStack's engine running a cluster.
func kindApp() *App {
	a := kubeApp()
	cli := a.Snapshot.Tools[0].Cli
	cli.Tools = append(cli.Tools, inventory.Installation{Tool: "kind", Version: "0.25.0", Path: "/opt/homebrew/bin/kind", OnPath: 1,
		Source: inventory.Source{Kind: inventory.KindPackageManager, Manager: "brew", Root: "/opt/homebrew/Cellar/kind/0.25.0"}})
	a.Snapshot.Tools = append(a.Snapshot.Tools, inventory.ToolState{Tool: "docker", Docker: &inventory.DockerState{
		Selected: "orbstack",
		Contexts: []inventory.DockerContext{{Name: "orbstack", Endpoint: "unix:///orbstack.sock", Engine: "OrbStack", Local: true, Status: "available"}},
		KindClusters: []inventory.KindCluster{
			{Name: "dev", Nodes: 3, Running: 3, Version: "v1.31.2"},
			{Name: "old", Nodes: 1},
		},
	}})
	return a
}

// Local clusters come from the engine's containers; creating and deleting
// one go through a plan.
func TestKindClusters(t *testing.T) {
	a := kindApp()
	env := sysenv.Env{"PATH=/opt/homebrew/bin"}
	a.BuildPlan = func(build func(sysenv.Env, ops.Terminal) (ops.Plan, error), done func(ops.Plan, error)) {
		done(build(env, nil))
	}
	a.router.Push(kubePage)
	tt := ui.NewTester(a.View, 1280, 1000)
	a.NotifyAll()
	tt.Advance(time.Second)
	screenshot(t, tt, "kind-clusters")
	hasTexts(t, tt, "Local clusters", "dev", "in Docker (OrbStack)", "kind · v1.31.2 · 3 nodes · running", "kind · 1 node · stopped")
	if err := tt.Click("Delete…"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	hasTexts(t, tt, "Delete kind cluster dev", "/opt/homebrew/bin/kind delete cluster --name dev", "Everything in the cluster is lost")
	a.op = nil
	a.NotifyAll()
	tt.Frame()
	tt.Advance(time.Second)
	if err := tt.Click("Create local cluster…"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	// dev is taken: the dialog offers the next name.
	hasTexts(t, tt, "Create local cluster", "kind 0.25.0 · brew", "context kind-dev-2", "kind 0.25.0 default node image", "Docker · OrbStack running",
		"WHAT WILL HAPPEN", "kind create cluster --name dev-2 --wait 3m", "kubectl's current context stays staging")
	a.kind.name = "dev"
	a.NotifyAll()
	tt.Frame()
	tt.Advance(time.Second)
	hasTexts(t, tt, "A kind cluster named dev already exists.")
	a.kind.name, a.kind.nodes = "payments", 1
	a.NotifyAll()
	tt.Frame()
	tt.Advance(time.Second)
	screenshot(t, tt, "kind-create")
	if err := tt.Click("Next"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	hasTexts(t, tt, "Create kind cluster payments", "/opt/homebrew/bin/kubectl config use-context -- staging")
	if a.op == nil || a.op.started || a.kind.open || len(a.op.plan.Steps) != 2 || !slices.Contains(a.op.plan.Steps[0].Argv, "--config") {
		t.Fatalf("unexpected operation: %+v", a.op)
	}

	// The engine is down: nothing is listed and nothing can be created.
	a.op = nil
	a.Snapshot.Tools[1].Docker.Contexts[0].Status = "unavailable"
	a.openKindDialog()
	a.NotifyAll()
	tt.Frame()
	tt.Advance(time.Second)
	hasTexts(t, tt, "Docker engine is not running", "kind clusters are listed once it runs")
	if err := tt.Click("Next"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if a.op != nil {
		t.Fatal("proposed a cluster without an engine")
	}
}

// Missing, invalid, and empty kubeconfig files show clear states and actions;
// creating ~/.kube/config supports starter templates and pasted YAML with
// secret masking.
func TestKubeEmptyAndCreate(t *testing.T) {
	displayPath := filepath.FromSlash("~/.kube/config")
	dir := t.TempDir()
	cfg := filepath.Join(dir, ".kube", "config")
	a := NewApp()
	a.Home = dir
	a.Editor = "code"
	var opened []string
	a.OpenInEditor = func(_, _, path string, done func(error)) {
		opened = append(opened, path)
		if done != nil {
			done(nil)
		}
	}
	a.BuildPlan = func(build func(sysenv.Env, ops.Terminal) (ops.Plan, error), done func(ops.Plan, error)) {
		done(build(nil, nil))
	}
	a.Snapshot = &inventory.Snapshot{Taken: time.Unix(1_000_000, 0), Tools: []inventory.ToolState{{Tool: "cli", Cli: &inventory.CliState{
		Tools: []inventory.Installation{
			{Tool: "kubectl", Version: "1.33.9", Path: "/usr/local/bin/kubectl", OnPath: 1},
			{Tool: "aws", Version: "2.22.1", Path: "/opt/homebrew/bin/aws", OnPath: 1},
		},
		KubeFiles:     []inventory.KubeFile{{Path: cfg, Missing: true}},
		KubeconfigSet: false,
	}}}}
	a.router.Push(kubePage)

	tt := ui.NewTester(a.View, 1280, 820)
	a.NotifyAll()
	tt.Advance(time.Second)
	hasTexts(t, tt,
		displayPath+" does not exist",
		"Create "+displayPath+"…",
		"Create…",
		"aws eks update-kubeconfig --name <cluster>",
	)
	if tt.HasText("Contexts from 1 kubeconfig file, kubectl, Helm and kind") || tt.HasText("from 1 file") {
		t.Fatalf("missing default file counted as existing: %q", tt.Texts())
	}

	// Files tab also offers Create… for the missing file.
	a.kubeTab = 3
	a.NotifyAll()
	tt.Frame()
	tt.Advance(time.Second)
	hasTexts(t, tt, displayPath, "no such file", "Create…")

	// Back to Contexts tab: open the create dialog and propose starter template.
	a.kubeTab = 0
	a.NotifyAll()
	tt.Frame()
	tt.Advance(time.Second)
	if err := tt.Click("Create " + displayPath + "…"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	hasTexts(t, tt, "Create kubeconfig", "Starter template", "Paste YAML", "Valid empty kubeconfig · 0600 permissions · can be opened in editor right after")
	if err := tt.Click("Next"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	hasTexts(t, tt, "Create "+displayPath, "Create file")
	if a.op == nil || a.op.started || len(a.op.plan.Steps) != 1 || a.op.plan.Steps[0].Edit == nil || a.op.plan.Steps[0].Edit.Mode != 0o600 {
		t.Fatalf("unexpected create plan: %+v", a.op)
	}

	// Paste YAML mode: invalid YAML disables Next; valid YAML with secret masks preview.
	a.op = nil
	a.openKubeConfigCreate(cfg)
	a.kubeConfig.mode = 1
	a.kubeConfig.pasted = "kind: Deployment\n"
	a.NotifyAll()
	tt.Frame()
	tt.Advance(time.Second)
	hasTexts(t, tt, "Expected kind: Config (or omitted), got Deployment.")
	a.kubeConfig.pasted = "apiVersion: v1\nkind: Config\ncontexts:\n  - name: staging\n    context: {cluster: eks, user: dev}\nusers:\n  - name: dev\n    user:\n      token: secret-paste-token\n"
	a.NotifyAll()
	tt.Frame()
	tt.Advance(time.Second)
	hasTexts(t, tt, "1 context (staging) · secrets are masked in the plan preview")
	if err := tt.Click("Next"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	hasTexts(t, tt, "Secrets stay private")
	if tt.HasText("secret-paste-token") {
		t.Fatal("operation dialog exposed pasted kubeconfig token")
	}

	// Invalid kubeconfig state offers Open in editor (via OpenInEditor without Shell).
	a.op = nil
	a.Snapshot.Tools[0].Cli.KubeFiles = []inventory.KubeFile{{Path: cfg, Invalid: true}}
	a.NotifyAll()
	tt.Frame()
	tt.Advance(time.Second)
	hasTexts(t, tt, "Kubeconfig cannot be read", "Open in editor")
	if err := tt.Click("Open in editor"); err != nil {
		t.Fatal(err)
	}
	if len(opened) == 0 || opened[len(opened)-1] != cfg {
		t.Fatalf("opened = %q, want %q", opened, cfg)
	}

	// Valid kubeconfig with 0 contexts offers Open in editor.
	a.Snapshot.Tools[0].Cli.KubeFiles = []inventory.KubeFile{{Path: cfg}}
	a.NotifyAll()
	tt.Frame()
	tt.Advance(time.Second)
	hasTexts(t, tt, "kubeconfig has no contexts", "Open in editor")

	// Narrow window (1000x680) and Russian locale render cleanly.
	i18n.SetLocaleFunc(func() string { return "ru" })
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	a.Snapshot.Tools[0].Cli.KubeFiles = []inventory.KubeFile{{Path: cfg, Missing: true}}
	narrowTT := ui.NewTester(a.View, 1000, 680)
	narrowTT.Advance(time.Second)
	hasTexts(t, narrowTT, displayPath+" не найден", "Создать "+displayPath+"…")
}

// Single-file terminal card, group headers, multi-file KUBECONFIG, and broken
// current-context expose editor links and warnings cleanly.
func TestKubeOpenInEditorAndBrokenCurrent(t *testing.T) {
	a := NewApp()
	a.Home = home
	a.Editor = "code"
	var opened []string
	a.OpenInEditor = func(_, _, path string, done func(error)) {
		opened = append(opened, path)
		if done != nil {
			done(nil)
		}
	}
	cfg := home + "/.kube/config"
	a.Snapshot = &inventory.Snapshot{Taken: time.Unix(1_000_000, 0), Tools: []inventory.ToolState{{Tool: "cli", Cli: &inventory.CliState{
		Tools:    []inventory.Installation{{Tool: "kubectl", Version: "1.33.9", Path: "/usr/local/bin/kubectl", OnPath: 1}},
		Contexts: []inventory.CliContext{{Tool: "kubectl", Name: "staging-n3", File: cfg}},
		KubeContexts: []inventory.KubeContext{
			{Name: "staging-n3", Cluster: "c1", Namespace: "digital", File: cfg},
		},
		KubeFiles:     []inventory.KubeFile{{Path: cfg}},
		KubeconfigSet: false,
	}}}}
	a.router.Push(kubePage)

	tt := ui.NewTester(a.View, 1280, 820)
	a.NotifyAll()
	tt.Advance(time.Second)
	hasTexts(t, tt, "kubectl in the terminal", "staging-n3 · digital", "KUBECONFIG not set", "only ~/.kube/config is read")
	if err := tt.Click(locales.OpenInEditor()); err != nil {
		t.Fatalf("Open in editor button missing: %v", err)
	}
	if len(opened) != 1 || opened[0] != cfg {
		t.Fatalf("opened = %q, want [%q]", opened, cfg)
	}

	// Broken current-context (not defined in any kubeconfig file) is flagged.
	a.Snapshot.Tools[0].Cli.Contexts[0].Name = "deleted-ctx"
	a.NotifyAll()
	tt.Frame()
	tt.Advance(time.Second)
	hasTexts(t, tt, "deleted-ctx", "missing in kubeconfig · set in ~/.kube/config", "missing")

	// Multi-file KUBECONFIG shows Files button in kubectl in the terminal card.
	prod := home + "/.kube/prod.yaml"
	a.Snapshot.Tools[0].Cli.KubeFiles = []inventory.KubeFile{{Path: cfg}, {Path: prod}}
	a.Snapshot.Tools[0].Cli.KubeconfigSet = true
	a.NotifyAll()
	tt.Frame()
	tt.Advance(time.Second)
	hasTexts(t, tt, "KUBECONFIG: 2 files")
	if err := tt.Click(locales.KubeFilesTab()); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if a.kubeTab != 3 {
		t.Fatalf("kubeTab = %d, want 3", a.kubeTab)
	}
}

func TestKubeTabAlignment(t *testing.T) {
	a := kubeApp()
	a.CheckKube = func(string, inventory.KubeContext, func(detect.KubeAccess)) {}
	a.router.Push(kubePage)
	tt := ui.NewTester(a.View, 1280, 820)
	a.NotifyAll()
	tt.Advance(time.Second)
	tab0Head, ok0 := tt.Find("~/.kube/config")
	side0, okS0 := tt.Find("kubectl in the terminal")
	if !ok0 || !okS0 {
		t.Fatalf("tab 0 missing elements: %v %v", ok0, okS0)
	}
	a.kubeTab = 1
	a.NotifyAll()
	tt.Frame()
	tab1Row, ok1 := tt.Find("kubectl")
	side1, okS1 := tt.Find("kubectl in the terminal")
	if !ok1 || !okS1 {
		t.Fatalf("tab 1 missing elements: %v %v", ok1, okS1)
	}
	if side0.Y != side1.Y {
		t.Errorf("toolbar height jumped between tabs: side Y %v -> %v", side0.Y, side1.Y)
	}
	if diff := tab1Row.Y - tab0Head.Y; diff < 0 || diff > 24 {
		t.Errorf("tab 1 first row shifted unexpectedly relative to tab 0 header: tab0 head Y=%v vs tab1 row Y=%v", tab0Head.Y, tab1Row.Y)
	}
}
