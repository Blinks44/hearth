package docker

import (
	"fmt"
	"math"
	"strings"

	"github.com/dustin/go-humanize"
)

// ParseSize reads a size as Docker writes it in system df or stats:
// "0B", "769.4MB", "11.66GB", "512 MiB".
func ParseSize(s string) (int64, error) {
	trimmed := strings.TrimSpace(s)
	if strings.HasPrefix(trimmed, "-") {
		return 0, fmt.Errorf("size %q: out of range", s)
	}
	n, err := humanize.ParseBytes(trimmed)
	if err != nil {
		return 0, fmt.Errorf("size %q: %w", s, err)
	}
	if n > math.MaxInt64 {
		return 0, fmt.Errorf("size %q: out of range", s)
	}
	return int64(n), nil
}
