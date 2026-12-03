package kube

import (
	"testing"
	"time"
)

func TestMetricsHistoryRecordAndWindow(t *testing.T) {
	var h MetricsHistory
	base := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)

	cl := Cluster{
		Taken: base,
		Overview: &Overview{
			Nodes: []Node{
				{
					Name:        "node-1",
					Allocatable: Resources{CPU: 4, Memory: 8 * (1 << 30)},
					Usage:       &Resources{CPU: 1, Memory: 4 * (1 << 30)},
				},
			},
		},
	}
	if !h.Record("prod", cl) {
		t.Fatal("expected node metrics sample to be recorded")
	}

	// Second sample 10m later.
	cl2 := cl
	cl2.Taken = base.Add(10 * time.Minute)
	cl2.Overview = &Overview{
		Nodes: []Node{
			{
				Name:        "node-1",
				Allocatable: Resources{CPU: 4, Memory: 8 * (1 << 30)},
				Usage:       &Resources{CPU: 2, Memory: 6 * (1 << 30)},
			},
		},
	}
	h.Record("prod", cl2)

	pts15m := h.Window("prod", 15*time.Minute, base.Add(12*time.Minute))
	if len(pts15m) != 2 {
		t.Fatalf("15m window len = %d, want 2", len(pts15m))
	}
	if pts15m[0].CPUPct != 25 || pts15m[0].MemPct != 50 {
		t.Fatalf("sample[0] = %+v", pts15m[0])
	}
	if pts15m[1].CPUPct != 50 || pts15m[1].MemPct != 75 || pts15m[1].FromPods {
		t.Fatalf("sample[1] = %+v", pts15m[1])
	}

	pts5m := h.Window("prod", 5*time.Minute, base.Add(12*time.Minute))
	if len(pts5m) != 1 || pts5m[0].CPUPct != 50 {
		t.Fatalf("5m window = %+v", pts5m)
	}
}

func TestMetricsSamplePodFallbackAndUnavailable(t *testing.T) {
	// No metrics at all -> returns false.
	if _, ok := SampleFromCluster(Cluster{Pods: []Pod{{Name: "a"}}}); ok {
		t.Fatal("expected no sample when metrics are unavailable")
	}

	// Node metrics unavailable (e.g. 403), pod metrics present -> fallback with FromPods=true.
	cl := Cluster{
		Taken: time.Now(),
		Pods: []Pod{
			{
				Name:   "api-1",
				Limits: Resources{CPU: 2, Memory: 2 * (1 << 30)},
				Usage:  &Resources{CPU: 0.5, Memory: 1 * (1 << 30)},
			},
		},
	}
	s, ok := SampleFromCluster(cl)
	if !ok || !s.FromPods {
		t.Fatalf("expected pod fallback sample, got ok=%v sample=%+v", ok, s)
	}
	if s.CPUPct != 25 || s.MemPct != 50 {
		t.Fatalf("unexpected pod fallback pcts: %+v", s)
	}
}

func TestMetricsHistoryClearsPodFallbackWhenNodeMetricsArrive(t *testing.T) {
	var h MetricsHistory
	base := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)

	// Initial sample arrives before node overview is ready -> pod fallback (100% of pod limits).
	h.Record("kind", Cluster{
		Taken: base,
		Pods: []Pod{{
			Name:   "api-1",
			Limits: Resources{CPU: 1, Memory: 1 << 30},
			Usage:  &Resources{CPU: 1, Memory: 1 << 30},
		}},
	})
	if pts := h.Window("kind", 15*time.Minute, base.Add(time.Minute)); len(pts) != 1 || !pts[0].FromPods {
		t.Fatalf("expected 1 pod-fallback sample, got %+v", pts)
	}

	// Subsequent sample includes node metrics -> prior fallback points must be dropped.
	h.Record("kind", Cluster{
		Taken: base.Add(30 * time.Second),
		Overview: &Overview{
			Nodes: []Node{{
				Name:        "node-1",
				Allocatable: Resources{CPU: 10, Memory: 16 * (1 << 30)},
				Usage:       &Resources{CPU: 1, Memory: 2 * (1 << 30)},
			}},
		},
	})
	pts := h.Window("kind", 15*time.Minute, base.Add(time.Minute))
	if len(pts) != 1 || pts[0].FromPods || pts[0].CPUPct != 10 {
		t.Fatalf("expected only node-metrics sample after switch, got %+v", pts)
	}
}
