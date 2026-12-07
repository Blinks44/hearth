package ops

import (
	"context"
	"slices"
	"strings"

	"github.com/Blinks44/hearth/internal/localtls"
	"github.com/Blinks44/hearth/internal/run"
)

// LocalDomainSystemStatus describes read-only OS-level prerequisites for
// standard 80/443 ports and optional .test resolution.
type LocalDomainSystemStatus struct {
	StandardPortsReady         bool
	StandardPortsNeedElevation bool
	StandardPortsNeedRestart   bool
	TestZoneReady              bool
	TestZoneUsesHosts          bool
}

// CheckLocalDomainSystem inspects OS configuration strictly read-only.
func CheckLocalDomainSystem(ctx context.Context, runner run.Runner, exePath string, testHosts []string) LocalDomainSystemStatus {
	return checkLocalDomainSystem(ctx, runner, exePath, testHosts)
}

// FormatHostsBlock updates existing hosts file content with Hearth's managed
// # >>> hearth >>> block containing 127.0.0.1 and ::1 entries for valid *.test hosts.
// Passing an empty hosts slice removes Hearth's block.
func FormatHostsBlock(existing string, hosts []string) string {
	clean := normalizeTestHosts(hosts)
	if len(clean) == 0 {
		return Block(existing, "")
	}
	var lines []string
	for _, h := range clean {
		lines = append(lines, "127.0.0.1 "+h)
		lines = append(lines, "::1 "+h)
	}
	return Block(existing, strings.Join(lines, "\n"))
}

// HostsBlockHasAll reports whether existing contains Hearth's managed block
// covering every host in hosts.
func HostsBlockHasAll(existing string, hosts []string) bool {
	all := splitLines(existing)
	start, end := blockLines(all)
	if start < 0 {
		return false
	}
	clean := normalizeTestHosts(hosts)
	if len(clean) == 0 {
		return true
	}
	body := strings.Join(all[start+1:end], "\n")
	for _, h := range clean {
		if !strings.Contains(body, "127.0.0.1 "+h) {
			return false
		}
	}
	return true
}

func normalizeTestHosts(hosts []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, h := range hosts {
		h = strings.ToLower(strings.TrimSpace(h))
		if !strings.HasSuffix(h, ".test") || !localtls.AllowedHost(h) {
			continue
		}
		if seen[h] {
			continue
		}
		seen[h] = true
		out = append(out, h)
	}
	slices.Sort(out)
	return out
}
