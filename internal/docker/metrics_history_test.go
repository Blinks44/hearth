package docker

import (
	"testing"
	"time"
)

func TestParseStatHelpers(t *testing.T) {
	t.Parallel()

	if pct, ok := ParseStatPercent("4.25%"); !ok || pct != 4.25 {
		t.Fatalf("ParseStatPercent(4.25%%) = (%v, %v), want (4.25, true)", pct, ok)
	}
	if _, ok := ParseStatPercent("--"); ok {
		t.Fatal("expected false for '--'")
	}

	cases := []struct {
		raw  string
		want int64
	}{
		{"512B", 512},
		{"10KiB", 10 * 1024},
		{"182MiB", 182 * 1024 * 1024},
		{"1.5GiB", int64(1.5 * 1024 * 1024 * 1024)},
		{"200MB", 200_000_000},
	}
	for _, tc := range cases {
		got, ok := ParseStatBytes(tc.raw)
		if !ok || got != tc.want {
			t.Errorf("ParseStatBytes(%q) = (%d, %v), want (%d, true)", tc.raw, got, ok, tc.want)
		}
	}
}

func TestContainerMetricsHistoryWindowAndCap(t *testing.T) {
	t.Parallel()

	var h ContainerMetricsHistory
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

	c := Container{
		ID:            "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		CPU:           "4.2%",
		Memory:        "182MiB",
		CPUPct:        4.2,
		MemUsedBytes:  182 << 20,
		MemLimitBytes: 512 << 20,
		HasStats:      true,
	}
	c.State.Status = "running"

	h.Record([]Container{c}, now.Add(-2*time.Hour))
	h.Record([]Container{c}, now.Add(-10*time.Minute))
	h.Record([]Container{c}, now.Add(-1*time.Minute))

	w15 := h.Window(c.ID, 15*time.Minute, now)
	if len(w15) != 2 {
		t.Fatalf("15m window len = %d, want 2", len(w15))
	}
	w6h := h.Window(c.ID, 6*time.Hour, now)
	if len(w6h) != 3 {
		t.Fatalf("6h window len = %d, want 3", len(w6h))
	}

	// Stale inactive container (>6h old) is pruned when Record runs for newer snapshots.
	staleID := "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	h.RecordSample(staleID, ContainerMetricsSample{At: now.Add(-7 * time.Hour), CPUPct: 1})
	h.Record([]Container{c}, now)
	if _, exists := h.byContainer[staleID]; exists {
		t.Fatalf("expected stale container %s to be pruned", staleID)
	}

	h.Clear(c.ID)
	if got := h.Window(c.ID, 6*time.Hour, now); len(got) != 0 {
		t.Fatalf("expected empty after Clear, got %d", len(got))
	}
}
