package ui

import (
	"testing"
	"time"

	"github.com/Blinks44/hearth/internal/kube"
)

func TestKubeOverviewMetricsCharts(t *testing.T) {
	a, tt, w := openShop(t)
	if err := tt.Click("Cluster overview"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	// Without metrics samples, the charts section stays cleanly hidden.
	if tt.HasText("Resource usage history") {
		t.Fatal("metrics charts rendered without any metrics samples")
	}

	// Deliver node metrics -> charts appear with time range selector.
	cl := shopCluster()
	cl.Taken = time.Now()
	cl.Overview = &kube.Overview{
		Nodes: []kube.Node{
			{
				Name:        "node-1",
				Ready:       true,
				Allocatable: kube.Resources{CPU: 4, Memory: 16 << 30},
				Usage:       &kube.Resources{CPU: 1.2, Memory: 4 << 30},
			},
		},
	}
	w.got[len(w.got)-1](cl, nil)
	tt.Frame()
	hasTexts(t, tt, "Resource usage history", "CPU usage", "Memory usage", "15m", "1h", "6h", "24h")
	if tt.HasText("Showing pod metrics for selected namespaces") {
		t.Error("node metrics should not display pod-fallback tag")
	}

	// Switch to pod-metrics RBAC fallback on a fresh context history.
	a.cluster.metricsHistory.Clear("kind-dev")
	clPodOnly := shopCluster()
	clPodOnly.Taken = time.Now().Add(5 * time.Second)
	clPodOnly.Overview = &kube.Overview{}
	clPodOnly.Pods = []kube.Pod{
		{
			Name:      "web-1",
			Namespace: "default",
			Phase:     "Running",
			Limits:    kube.Resources{CPU: 1, Memory: 1 << 30},
			Usage:     &kube.Resources{CPU: 0.35, Memory: 512 << 20},
		},
	}
	w.got[len(w.got)-1](clPodOnly, nil)
	tt.Frame()
	hasTexts(t, tt, "Resource usage history", "Showing pod metrics for selected namespaces (node metrics unavailable).", "CPU usage", "Memory usage")
}

func TestKubeEventsView(t *testing.T) {
	a, tt, w := openShop(t)
	a.cluster.kind = kindEvents
	a.NotifyKube()
	tt.Frame()
	tt.Advance(time.Second)

	running := w.running()
	if len(running) != 1 || !running[0].EventsList {
		t.Fatalf("watches = %+v, want EventsList=true", running)
	}

	now := time.Now()
	cl := shopCluster()
	cl.EventsList = []kube.Event{
		{
			Type: "Warning", Reason: "BackOff", Message: "Back-off restarting failed container api",
			Namespace: "default", Object: kube.Owner{Kind: "Pod", Name: "checkout-api-7d9f8c5b-x2k4p"},
			Count: 12, Last: now.Add(-2 * time.Minute),
		},
		{
			Type: "Normal", Reason: "Pulled", Message: "Successfully pulled image nginx:1.27",
			Namespace: "default", Object: kube.Owner{Kind: "Deployment", Name: "frontend"},
			Count: 1, Last: now.Add(-5 * time.Minute),
		},
	}
	w.got[len(w.got)-1](cl, nil)
	tt.Frame()

	hasTexts(t, tt, "BackOff", "Pulled", "Back-off restarting failed container api")

	// Filter by Warning only.
	if err := tt.Click("Warning"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	hasTexts(t, tt, "BackOff")
	if tt.HasText("Successfully pulled image") {
		t.Error("Normal event still visible when Warning filter is active")
	}

	// Clicking object link jumps to the pod.
	if err := tt.Click("Pod/checkout-api-7d9f8c5b-x2k4p"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.cluster.kind != kindPods {
		t.Fatalf("kind = %d, want %d after clicking Pod event object", a.cluster.kind, kindPods)
	}
}

func TestKubeSmartLogs(t *testing.T) {
	a, tt, _ := openShop(t)
	var s logStreams
	a.StreamLogs = s.stream
	if err := tt.Click("checkout-api-7d9f8c5b-x2k4p"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Logs"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)

	at := time.Date(2026, 11, 19, 12, 41, 7, 0, time.Local)
	s.got[0]([]kube.LogLine{
		{At: at, Text: `{"level":"info","service":"checkout","msg":"server started","port":8080}`, Level: kube.LevelInfo},
		{At: at.Add(time.Second), Text: `{"level":"warn","service":"payments","msg":"slow upstream"}`, Level: kube.LevelWarn},
		{At: at.Add(2 * time.Second), Text: `{"level":"error","service":"checkout","msg":"db timeout"}`, Level: kube.LevelError},
		{At: at.Add(3 * time.Second), Text: "plain debug heartbeat", Level: kube.LevelDebug},
	})
	s.done[0](nil)
	tt.Frame()

	hasTexts(t, tt, "4 lines", "plain debug heartbeat")

	// Level filter chip: click ERROR -> only 1 line shown.
	if err := tt.Click("ERROR"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	hasTexts(t, tt, "1 of 4 lines", "db timeout", "Clear filters")
	if tt.HasText("plain debug heartbeat") {
		t.Error("DEBUG line still shown with ERROR level filter active")
	}

	// Clear filters restores all 4 lines.
	if err := tt.Click("Clear filters"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	hasTexts(t, tt, "4 lines", "plain debug heartbeat")

	// Regex mode: valid pattern matches, invalid pattern shows warning cleanly.
	a.cluster.logs.regexMode = true
	a.cluster.logs.query = "timeout|upstream"
	a.NotifyDrawers()
	tt.Frame()
	hasTexts(t, tt, "1 of 2")

	a.cluster.logs.query = "[unclosed"
	a.NotifyDrawers()
	tt.Frame()
	hasTexts(t, tt, "Invalid regular expression")
	a.cluster.logs.query = ""
	a.cluster.logs.regexMode = false
	a.NotifyDrawers()
	tt.Frame()

	// Expand drawer and enable JSON mode to inspect structured log lines and clickable key=value filter chips.
	if err := tt.Click("Expand logs"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("{ } JSON"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	hasTexts(t, tt, "service=checkout", "service=payments")

	if err := tt.Click("service=checkout"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	hasTexts(t, tt, "2 of 4 lines", "Filter service=checkout")
	if tt.HasText("slow upstream") {
		t.Error("payments log still shown after filtering service=checkout")
	}
}
