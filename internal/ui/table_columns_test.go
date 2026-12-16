package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/docker"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/kube"
	"github.com/Blinks44/hearth/internal/projects"
	"github.com/Blinks44/hearth/locales"
)

func findHeaderOnRow(tt *ui.Tester, text string, minX, rowY float32) (ui.Rect, bool) {
	for _, info := range tt.AccessAll() {
		if info.Name != text || info.Bounds.W == 0 || info.Bounds.X < minX {
			continue
		}
		if rowY >= 0 {
			dy := info.Bounds.Y - rowY
			if dy < -8 || dy > 8 {
				continue
			}
		}
		return info.Bounds, true
	}
	return ui.Rect{}, false
}

func assertColumnOrder(t *testing.T, tt *ui.Tester, screen string, cols []string) {
	t.Helper()
	var prev float32 = 200 // skip sidebar labels
	var rowY float32 = -1
	for _, col := range cols {
		r, ok := findHeaderOnRow(tt, col, prev, rowY)
		if !ok {
			t.Fatalf("%s: missing column header %q to the right of X=%v on row Y=%v (texts=%q)", screen, col, prev, rowY, tt.Texts())
		}
		if rowY < 0 {
			rowY = r.Y
		}
		prev = r.X + 1
	}
}

func sortCols(cols ...string) []string {
	out := make([]string, len(cols))
	for i, c := range cols {
		out[i] = locales.KubeSortBy(c)
	}
	return out
}

func TestCanonicalTableColumnOrder(t *testing.T) {
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })

	a := NewApp()
	a.Home = home
	a.Shell = &fakeShell{}
	a.Projects = []projects.Project{{
		Dir: home + "/dev/shop",
		Requirements: []projects.Requirement{
			{Tool: "node", Want: "22", File: ".nvmrc"},
		},
	}}
	a.Snapshot = &inventory.Snapshot{Tools: []inventory.ToolState{
		{
			Tool: "go",
			Installations: []inventory.Installation{{
				Tool:     "go",
				Version:  "1.27.3",
				Path:     "/opt/homebrew/bin/go",
				RealPath: "/opt/homebrew/Cellar/go/1.27.3/bin/go",
				Source:   inventory.Source{Kind: inventory.KindPackageManager, Manager: "brew"},
				OnPath:   1,
			}},
		},
		{
			Tool: "cpp",
			Cpp: &inventory.CppState{
				Command:  "cc",
				Compiler: "clang",
				Tools: []inventory.Installation{{
					Tool:     "clang",
					Version:  "21.0.0",
					Path:     "/usr/bin/clang",
					RealPath: "/usr/bin/clang",
					Source:   inventory.Source{Kind: inventory.KindSystem},
					OnPath:   1,
				}},
			},
			Installations: []inventory.Installation{{
				Tool:     "cc",
				Version:  "21.0.0",
				Path:     "/usr/bin/cc",
				RealPath: "/usr/bin/clang",
				Source:   inventory.Source{Kind: inventory.KindSystem},
				OnPath:   1,
			}},
		},
		{
			Tool: "packages",
			PackageManagers: []inventory.PackageManager{{
				ID: "brew", Name: "Homebrew", Path: "/opt/homebrew/bin/brew",
				UpdatesKnown: true, ReasonsKnown: true,
				Packages: []inventory.SystemPackage{
					{Name: "ripgrep", Version: "14.1.0", Available: "14.1.1", Kind: "formula", Size: 6 << 20},
				},
			}},
		},
	}}

	for _, loc := range []string{"en", "ru"} {
		i18n.SetLocaleFunc(func() string { return loc })
		cases := []struct {
			name  string
			route string
			tab   int
			cols  []string
		}{
			{
				name:  loc + "/projects",
				route: projectsPage.path,
				cols:  []string{locales.ColumnProject(), locales.ProjectsColumnGit(), locales.ColumnProjectTools(), locales.ColumnState()},
			},
			{
				name:  loc + "/project-requirements",
				route: projectPath(home + "/dev/shop"),
				tab:   1,
				cols:  []string{locales.ColumnTool(), locales.KubeClusterStatus(), locales.ColumnNeeded(), locales.ColumnInstalled(), locales.ColumnRunsHere()},
			},
			{
				name:  loc + "/go-versions",
				route: "/tools/go",
				cols:  []string{locales.ColumnVersion(), locales.KubeClusterStatus(), locales.ColumnSource(), locales.ColumnFilePath()},
			},
			{
				name:  loc + "/cpp-versions",
				route: "/tools/cpp",
				cols:  []string{locales.ColumnVersion(), locales.KubeClusterStatus(), locales.ColumnSource(), locales.ColumnFilePath()},
			},
			{
				name:  loc + "/packages-with-updates",
				route: packagesManagerPath("/opt/homebrew/bin/brew"),
				cols:  []string{locales.PkgPackage(), locales.KubeClusterStatus(), locales.PkgKind(), locales.PkgUsage(), locales.PkgSize()},
			},
		}

		for _, tc := range cases {
			for _, dims := range [][2]int{{1280, 820}, {1000, 680}} {
				a.router.Push(tc.route)
				if tc.tab != 0 {
					a.projectTabDir = home + "/dev/shop"
					a.projectTab = tc.tab
				}
				tt := ui.NewTester(a.View, float32(dims[0]), float32(dims[1]))
				tt.Advance(time.Second)
				assertColumnOrder(t, tt, tc.name, tc.cols)
			}
		}
	}
}

func TestCanonicalKubeAndDockerTableColumnOrder(t *testing.T) {
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })

	now := time.Unix(1_000_000, 0)
	basePods := shopCluster()
	svcCluster := kube.Cluster{
		Taken: now,
		Services: []kube.Service{{
			Namespace: "shop", Name: "checkout", UID: "svc-1", Type: "ClusterIP",
			ClusterIP: "10.96.0.10", HasSelector: true, PodsKnown: true, Pods: 2, Ready: 2,
			Ports:   []kube.ServicePort{{Port: 80, Protocol: "TCP", Target: "8080"}},
			Created: now.Add(-2 * time.Hour),
		}},
	}
	secretCluster := kube.Cluster{
		Taken: now,
		Secrets: []kube.Secret{{
			Namespace: "shop", Name: "db-creds", UID: "sec-1", Type: "Opaque",
			Created: now.Add(-4 * time.Hour), Keys: []kube.SecretKey{{Name: "url", Bytes: 12}},
		}},
	}
	batchCluster := kube.Cluster{
		Taken: now,
		Batch: &kube.Batch{
			Jobs: []kube.Job{{
				Namespace: "shop", Name: "migrate", UID: "job-1", State: kube.JobSucceeded,
				Want: 1, Completed: 1, Created: now.Add(-1 * time.Hour),
			}},
			CronJobs: []kube.CronJob{{
				Namespace: "shop", Name: "cleanup", UID: "cj-1", Schedule: "0 2 * * *",
				Created: now.Add(-12 * time.Hour),
			}},
		},
	}
	helmCluster := kube.Cluster{
		Taken: now,
		HelmReleases: []kube.HelmRelease{{
			Name: "redis", Namespace: "shop", Chart: "redis-18.0.0", AppVersion: "7.2",
			Revision: "3", Status: "deployed",
		}},
	}
	nodeCluster := kube.Cluster{
		Taken: now,
		Resources: &kube.ResourceList{
			Kind: kube.Nodes,
			Items: []kube.Resource{{
				Kind: kube.Nodes, Name: "kind-worker", UID: "node-1", Created: now.Add(-5 * 24 * time.Hour),
				Node: &kube.Node{Name: "kind-worker", Ready: true, Usage: &kube.Resources{CPU: 0.5, Memory: 512 << 20}},
			}},
		},
	}
	nsCluster := kube.Cluster{
		Taken: now,
		Resources: &kube.ResourceList{
			Kind: kube.NamespaceKind,
			Items: []kube.Resource{{
				Kind: kube.NamespaceKind, Name: "shop", UID: "ns-1", Created: now.Add(-3 * 24 * time.Hour),
				NamespaceInfo: &kube.NamespaceInfo{Phase: "Active"},
			}},
		},
	}
	policyCluster := kube.Cluster{
		Taken: now,
		Policies: []kube.ResourceList{{
			Kind: kube.NetworkPolicies,
			Items: []kube.Resource{{
				Kind: kube.NetworkPolicies, Namespace: "shop", Name: "deny-all", UID: "np-1",
				Created: now.Add(-6 * time.Hour), PolicyTypes: []string{"Ingress"},
			}},
		}},
	}

	for _, loc := range []string{"en", "ru"} {
		i18n.SetLocaleFunc(func() string { return loc })

		kubeCases := []struct {
			name string
			kind int
			data kube.Cluster
			cols []string
		}{
			{
				name: loc + "/kube-pods",
				kind: kindPods,
				data: basePods,
				cols: sortCols(
					locales.KubeClusterName(), locales.KubeClusterStatus(),
					locales.KubeClusterReady(), locales.KubeClusterRestarts(),
					locales.KubeClusterAge(), locales.ResourcesKpiCpu(), locales.KubeMetricsMemory(),
				),
			},
			{
				name: loc + "/kube-deployments",
				kind: kindDeployments,
				data: basePods,
				cols: sortCols(
					locales.KubeClusterName(), locales.KubeClusterStatus(),
					locales.KubeClusterReady(), locales.KubeClusterUpdated(),
					locales.KubeImage(), locales.KubeClusterAge(),
				),
			},
			{
				name: loc + "/kube-jobs",
				kind: kindJobs,
				data: batchCluster,
				cols: sortCols(
					locales.KubeClusterName(), locales.KubeClusterStatus(),
					locales.KubeJobCompleted(), locales.KubeClusterAge(),
				),
			},
			{
				name: loc + "/kube-cronjobs",
				kind: kindCronJobs,
				data: batchCluster,
				cols: sortCols(
					locales.KubeClusterName(), locales.KubeClusterStatus(),
					locales.KubeCronSchedule(), locales.KubeCronRuns(),
				),
			},
			{
				name: loc + "/kube-services",
				kind: kindServices,
				data: svcCluster,
				cols: sortCols(
					locales.KubeClusterName(), locales.KubeServicesPods(),
					locales.KubeServicesType(), locales.KubeServicesClusterIP(),
					locales.PortsTitle(), locales.KubeClusterAge(),
				),
			},
			{
				name: loc + "/kube-secrets",
				kind: kindSecrets,
				data: secretCluster,
				cols: sortCols(
					locales.KubeClusterName(), locales.KubeSecretTypeKeys(), locales.KubeClusterAge(),
				),
			},
			{
				name: loc + "/kube-nodes",
				kind: kindNodes,
				data: nodeCluster,
				cols: sortCols(
					locales.KubeClusterName(), locales.KubeClusterStatus(),
					locales.KubeClusterAge(), locales.ResourcesKpiCpu(), locales.KubeMetricsMemory(),
				),
			},
			{
				name: loc + "/kube-namespaces",
				kind: kindNamespaces,
				data: nsCluster,
				cols: sortCols(
					locales.KubeClusterName(), locales.KubeClusterStatus(), locales.KubeClusterAge(),
				),
			},
			{
				name: loc + "/kube-policies",
				kind: kindPolicies,
				data: policyCluster,
				cols: sortCols(
					locales.KubeClusterName(), locales.KubeClusterStatus(), locales.KubeClusterAge(),
				),
			},
			{
				name: loc + "/kube-helm",
				kind: kindHelm,
				data: helmCluster,
				cols: sortCols(
					locales.KubeHelmRelease(), locales.KubeClusterStatus(),
					locales.KubeHelmChart(), locales.KubeHelmAppVersion(), locales.KubeHelmRevision(),
				),
			},
		}

		for _, tc := range kubeCases {
			for _, dims := range [][2]int{{1280, 820}, {1000, 680}} {
				a := kubeApp()
				w := &clusterWatches{}
				a.WatchCluster = w.watch
				a.ListNamespaces = func(kube.Target, func([]string, error)) func() { return func() {} }
				a.openCluster("kind-dev")
				a.cluster.kind = tc.kind
				tt := ui.NewTester(a.View, float32(dims[0]), float32(dims[1]))
				tt.Advance(time.Second)
				w.got[len(w.got)-1](tc.data, nil)
				tt.Frame()
				tt.Advance(time.Second)
				assertColumnOrder(t, tt, tc.name, tc.cols)
			}
		}

		// Docker Containers & Images canonical order.
		for _, dims := range [][2]int{{1280, 820}, {1000, 680}} {
			a := NewApp()
			a.Snapshot = colimaSnapshot()
			a.WatchDocker = (&engineWatches{}).watch
			var recvContainers func([]docker.Container, error, error)
			a.WatchDockerContainers = func(_ docker.Target, got func([]docker.Container, error, error)) func() {
				recvContainers = got
				return func() {}
			}
			var recvImages func([]docker.Image, error)
			a.WatchDockerImages = func(_ docker.Target, got func([]docker.Image, error)) func() {
				recvImages = got
				return func() {}
			}
			a.engine.view = dockerContainers
			a.router.Push(dockerEnginePath("colima"))
			tt := ui.NewTester(a.View, float32(dims[0]), float32(dims[1]))
			tt.Advance(time.Second)
			a.engine.data = new(colimaEngine())
			ct := docker.Container{ID: strings.Repeat("a", 64), Name: "shop-web", Image: "nginx", CPU: "1.2%"}
			ct.State.Status = "running"
			ct.State.StartedAt = now.Add(-10 * time.Minute)
			recvContainers([]docker.Container{ct}, nil, nil)
			tt.Frame()
			tt.Advance(time.Second)
			assertColumnOrder(t, tt, loc+"/docker-containers", sortCols(
				locales.KubeClusterName(), locales.KubeClusterStatus(), locales.PortsTitle(),
				locales.DockerUptime(), "CPU", locales.KubeMetricsMemory(),
			))

			a.engine.view = dockerImages
			a.NotifyAll()
			tt.Frame()
			tt.Advance(time.Second)
			recvImages([]docker.Image{{
				ID: "sha256:1234567890abcdef", RepoTags: []string{"nginx:latest"},
				Size: 42 << 20, Created: now.Add(-24 * time.Hour),
			}}, nil)
			tt.Frame()
			tt.Advance(time.Second)
			assertColumnOrder(t, tt, loc+"/docker-images", sortCols(
				locales.KubeClusterName(), locales.KubeClusterStatus(), locales.DockerImageUsers(),
				locales.DockerImageSize(), locales.DockerContainerCreated(),
			))
		}
	}
}
