package docker

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/dustin/go-humanize"
)

// ParseSize reads a size as Docker writes it in system df or stats:
// "0B", "769.4MB", "11.66GB", "512 MiB", or scientific notation like "2.094e+08B".
func ParseSize(s string) (int64, error) {
	trimmed := strings.TrimSpace(s)
	if strings.HasPrefix(trimmed, "-") {
		return 0, fmt.Errorf("size %q: out of range", s)
	}
	if n, err := humanize.ParseBytes(trimmed); err == nil {
		if n > math.MaxInt64 {
			return 0, fmt.Errorf("size %q: out of range", s)
		}
		return int64(n), nil
	}
	return parseScientificSize(trimmed, s)
}

// ParseClampedSize reads a Docker size string and clamps negative values
// (which docker system df can emit as e.g. "-2.094e+08B" when shared layer
// accounting drifts) to zero instead of failing.
func ParseClampedSize(s string) (int64, error) {
	trimmed := strings.TrimSpace(s)
	if rest, neg := strings.CutPrefix(trimmed, "-"); neg {
		if _, err := ParseSize(rest); err != nil {
			return 0, fmt.Errorf("size %q: %w", s, err)
		}
		return 0, nil
	}
	return ParseSize(s)
}

// parseScientificSize handles positive sizes in scientific notation that
// docker/go-units formats with "%.4g" (for example "2.094e+08B").
func parseScientificSize(trimmed, orig string) (int64, error) {
	i := 0
	for i < len(trimmed) {
		ch := trimmed[i]
		if (ch >= '0' && ch <= '9') || ch == '.' || ch == '+' || ch == '-' || ch == 'e' || ch == 'E' {
			i++
			continue
		}
		break
	}
	if i == 0 {
		return 0, fmt.Errorf("size %q: invalid size", orig)
	}
	val, err := strconv.ParseFloat(trimmed[:i], 64)
	if err != nil || math.IsNaN(val) || math.IsInf(val, 0) || val < 0 {
		return 0, fmt.Errorf("size %q: out of range", orig)
	}
	unit := strings.TrimSpace(trimmed[i:])
	mult := uint64(1)
	if unit != "" {
		m, err := humanize.ParseBytes("1" + unit)
		if err != nil {
			return 0, fmt.Errorf("size %q: %w", orig, err)
		}
		mult = m
	}
	bytes := val * float64(mult)
	if bytes >= float64(math.MaxInt64) {
		return 0, fmt.Errorf("size %q: out of range", orig)
	}
	return int64(math.Round(bytes)), nil
}
