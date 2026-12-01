package docker

import (
	"math"
	"strconv"
	"strings"
	"time"
)

// MaxContainerMetricsSamples caps per-container history length (~6 hours at 5s polling).
const MaxContainerMetricsSamples = 4320

// ContainerMetricsSample is one timestamped CPU and memory reading for a container.
type ContainerMetricsSample struct {
	At            time.Time
	CPUPct        float64
	MemUsedBytes  int64
	MemLimitBytes int64
}

// ContainerMetricsHistory keeps in-memory CPU and RAM time-series per container ID.
type ContainerMetricsHistory struct {
	byContainer map[string][]ContainerMetricsSample
}

// Record appends samples from containers at timestamp at.
func (h *ContainerMetricsHistory) Record(containers []Container, at time.Time) {
	if h == nil {
		return
	}
	if at.IsZero() {
		at = time.Now()
	}
	if h.byContainer == nil {
		h.byContainer = make(map[string][]ContainerMetricsSample)
	}
	active := make(map[string]bool, len(containers))
	for _, c := range containers {
		if c.ID == "" || !c.Active() {
			continue
		}
		active[c.ID] = true
		sample, ok := sampleFromContainer(c, at)
		if !ok {
			continue
		}
		h.appendSample(c.ID, sample)
	}
	staleCutoff := at.Add(-6 * time.Hour)
	for id, pts := range h.byContainer {
		if active[id] {
			continue
		}
		if len(pts) == 0 || pts[len(pts)-1].At.Before(staleCutoff) {
			delete(h.byContainer, id)
		}
	}
}

// RecordSample appends a single timestamped sample directly for containerID.
func (h *ContainerMetricsHistory) RecordSample(containerID string, sample ContainerMetricsSample) {
	if h == nil || containerID == "" {
		return
	}
	if h.byContainer == nil {
		h.byContainer = make(map[string][]ContainerMetricsSample)
	}
	h.appendSample(containerID, sample)
}

func (h *ContainerMetricsHistory) appendSample(containerID string, sample ContainerMetricsSample) {
	pts := h.byContainer[containerID]
	if n := len(pts); n > 0 && !sample.At.After(pts[n-1].At) {
		pts[n-1] = sample
		h.byContainer[containerID] = pts
		return
	}
	pts = append(pts, sample)
	if len(pts) > MaxContainerMetricsSamples {
		over := len(pts) - MaxContainerMetricsSamples
		copy(pts, pts[over:])
		pts = pts[:MaxContainerMetricsSamples]
	}
	h.byContainer[containerID] = pts
}

// Window returns samples for containerID within the trailing duration from now.
func (h *ContainerMetricsHistory) Window(containerID string, window time.Duration, now time.Time) []ContainerMetricsSample {
	if h == nil || containerID == "" {
		return nil
	}
	pts := h.byContainer[containerID]
	if len(pts) == 0 {
		return nil
	}
	if window <= 0 {
		return append([]ContainerMetricsSample(nil), pts...)
	}
	cutoff := now.Add(-window)
	start := 0
	for start < len(pts) && pts[start].At.Before(cutoff) {
		start++
	}
	if start >= len(pts) {
		return nil
	}
	return append([]ContainerMetricsSample(nil), pts[start:]...)
}

// Clear removes stored history for all containers (or a single container when ID is non-empty).
func (h *ContainerMetricsHistory) Clear(containerID string) {
	if h == nil || h.byContainer == nil {
		return
	}
	if containerID == "" {
		clear(h.byContainer)
		return
	}
	delete(h.byContainer, containerID)
}

func sampleFromContainer(c Container, at time.Time) (ContainerMetricsSample, bool) {
	if c.HasStats {
		return ContainerMetricsSample{
			At:            at,
			CPUPct:        max(0, c.CPUPct),
			MemUsedBytes:  max(0, c.MemUsedBytes),
			MemLimitBytes: max(0, c.MemLimitBytes),
		}, true
	}
	cpuPct, hasCPU := ParseStatPercent(c.CPU)
	memUsed, hasMem := ParseStatBytes(c.Memory)
	if !hasCPU && !hasMem {
		return ContainerMetricsSample{}, false
	}
	return ContainerMetricsSample{
		At:           at,
		CPUPct:       max(0, cpuPct),
		MemUsedBytes: max(0, memUsed),
	}, true
}

// ParseStatPercent parses a Docker CPU percentage string such as "4.20%".
func ParseStatPercent(raw string) (float64, bool) {
	s := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(raw), "%"))
	if s == "" || s == "--" {
		return 0, false
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
		return 0, false
	}
	return v, true
}

// ParseStatBytes parses a Docker memory string such as "182MiB" or "1.2GB".
func ParseStatBytes(raw string) (int64, bool) {
	s := strings.TrimSpace(raw)
	if s == "" || s == "--" {
		return 0, false
	}
	i := 0
	for i < len(s) && ((s[i] >= '0' && s[i] <= '9') || s[i] == '.') {
		i++
	}
	if i == 0 {
		return 0, false
	}
	v, err := strconv.ParseFloat(s[:i], 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
		return 0, false
	}
	unit := strings.ToLower(strings.TrimSpace(s[i:]))
	var mult float64
	switch unit {
	case "", "b":
		mult = 1
	case "kb", "k":
		mult = 1e3
	case "kib":
		mult = 1024
	case "mb", "m":
		mult = 1e6
	case "mib":
		mult = 1024 * 1024
	case "gb", "g":
		mult = 1e9
	case "gib":
		mult = 1024 * 1024 * 1024
	case "tb", "t":
		mult = 1e12
	case "tib":
		mult = 1024 * 1024 * 1024 * 1024
	default:
		return 0, false
	}
	return int64(math.Round(v * mult)), true
}
