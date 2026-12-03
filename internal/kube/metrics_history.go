package kube

import (
	"math"
	"time"
)

// MaxMetricsSamples caps per-context history length (~4 hours at 5s polling, or longer with sparser ticks).
const MaxMetricsSamples = 2880

// MetricsSample is one timestamped cluster or namespace resource usage snapshot.
type MetricsSample struct {
	At       time.Time
	CPUPct   float64 // 0..100
	MemPct   float64 // 0..100
	CPUCores float64
	MemBytes float64
	FromPods bool // true when derived from namespace pod metrics (node metrics unavailable/403)
}

// MetricsHistory stores per-context time-series samples in memory.
type MetricsHistory struct {
	byContext map[string][]MetricsSample
}

// Record appends a sample for contextName if one can be extracted from cl.
func (h *MetricsHistory) Record(contextName string, cl Cluster) bool {
	if contextName == "" {
		return false
	}
	sample, ok := SampleFromCluster(cl)
	if !ok {
		return false
	}
	if h.byContext == nil {
		h.byContext = make(map[string][]MetricsSample)
	}
	pts := h.byContext[contextName]
	if !sample.FromPods && len(pts) > 0 && pts[len(pts)-1].FromPods {
		pts = pts[:0]
	}
	if n := len(pts); n > 0 && !sample.At.After(pts[n-1].At) {
		// Replace duplicate timestamp rather than pushing backwards.
		pts[n-1] = sample
		h.byContext[contextName] = pts
		return true
	}
	pts = append(pts, sample)
	if len(pts) > MaxMetricsSamples {
		over := len(pts) - MaxMetricsSamples
		copy(pts, pts[over:])
		pts = pts[:MaxMetricsSamples]
	}
	h.byContext[contextName] = pts
	return true
}

// Window returns samples for contextName within the given trailing duration from now.
func (h *MetricsHistory) Window(contextName string, window time.Duration, now time.Time) []MetricsSample {
	if h == nil || contextName == "" {
		return nil
	}
	pts := h.byContext[contextName]
	if len(pts) == 0 {
		return nil
	}
	if window <= 0 {
		return append([]MetricsSample(nil), pts...)
	}
	cutoff := now.Add(-window)
	start := 0
	for start < len(pts) && pts[start].At.Before(cutoff) {
		start++
	}
	if start >= len(pts) {
		return nil
	}
	return append([]MetricsSample(nil), pts[start:]...)
}

// Clear removes stored samples for a context (or all contexts when empty).
func (h *MetricsHistory) Clear(contextName string) {
	if h == nil || h.byContext == nil {
		return
	}
	if contextName == "" {
		clear(h.byContext)
		return
	}
	delete(h.byContext, contextName)
}

// SampleFromCluster computes a MetricsSample from node metrics when present,
// gracefully falling back to pod metrics (e.g. when nodes.metrics.k8s.io returns 403).
func SampleFromCluster(cl Cluster) (MetricsSample, bool) {
	at := cl.Taken
	if at.IsZero() {
		at = time.Now()
	}
	// Primary: node-level metrics vs node allocatable capacity.
	if cl.Overview != nil && len(cl.Overview.Nodes) > 0 {
		var usedCPU, usedMem, capCPU, capMem float64
		var hasUsage bool
		for _, n := range cl.Overview.Nodes {
			capCPU += n.Allocatable.CPU
			capMem += n.Allocatable.Memory
			if n.Usage != nil {
				hasUsage = true
				usedCPU += n.Usage.CPU
				usedMem += n.Usage.Memory
			}
		}
		if hasUsage && (capCPU > 0 || capMem > 0) {
			return MetricsSample{
				At:       at,
				CPUPct:   clampPct(usedCPU, capCPU),
				MemPct:   clampPct(usedMem, capMem),
				CPUCores: usedCPU,
				MemBytes: usedMem,
			}, true
		}
	}
	// Fallback: pod-level metrics vs pod limits (or requests when limits are unbounded).
	var usedCPU, usedMem, refCPU, refMem, reqCPU, reqMem float64
	var hasPodUsage bool
	for _, p := range cl.Pods {
		if p.Usage != nil {
			hasPodUsage = true
			usedCPU += p.Usage.CPU
			usedMem += p.Usage.Memory
		}
		refCPU += p.Limits.CPU
		refMem += p.Limits.Memory
		reqCPU += p.Requests.CPU
		reqMem += p.Requests.Memory
	}
	if !hasPodUsage {
		return MetricsSample{}, false
	}
	if refCPU <= 0 {
		refCPU = reqCPU
	}
	if refMem <= 0 {
		refMem = reqMem
	}
	// If neither limits nor requests are set, normalize smoothly against a 1-core / 1GiB floor.
	if refCPU <= 0 {
		refCPU = max(usedCPU*1.25, 1.0)
	}
	if refMem <= 0 {
		refMem = max(usedMem*1.25, 1<<30)
	}
	return MetricsSample{
		At:       at,
		CPUPct:   clampPct(usedCPU, refCPU),
		MemPct:   clampPct(usedMem, refMem),
		CPUCores: usedCPU,
		MemBytes: usedMem,
		FromPods: true,
	}, true
}

func clampPct(used, total float64) float64 {
	if total <= 0 || used <= 0 || math.IsNaN(used) || math.IsNaN(total) {
		return 0
	}
	pct := (used / total) * 100
	if pct > 100 {
		return 100
	}
	return pct
}
