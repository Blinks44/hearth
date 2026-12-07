package ops

import (
	"strings"
	"testing"
)

func TestFormatHostsBlockAndHasAll(t *testing.T) {
	t.Parallel()
	base := "127.0.0.1 localhost\n::1 localhost\n"

	updated := FormatHostsBlock(base, []string{"api.test", "portal-app.test", "evil.com", "api.test"})
	if !strings.Contains(updated, BlockStart) || !strings.Contains(updated, BlockEnd) {
		t.Fatalf("missing hearth block:\n%s", updated)
	}
	if !strings.Contains(updated, "127.0.0.1 api.test") || !strings.Contains(updated, "127.0.0.1 portal-app.test") {
		t.Fatalf("missing .test hosts:\n%s", updated)
	}
	if strings.Contains(updated, "evil.com") {
		t.Fatalf("non-.test host should have been ignored:\n%s", updated)
	}
	if !HostsBlockHasAll(updated, []string{"api.test", "portal-app.test"}) {
		t.Fatalf("HostsBlockHasAll returned false for present hosts")
	}
	if HostsBlockHasAll(updated, []string{"api.test", "other.test"}) {
		t.Fatalf("HostsBlockHasAll returned true for missing host")
	}

	removed := FormatHostsBlock(updated, nil)
	if strings.Contains(removed, BlockStart) || strings.Contains(removed, "api.test") {
		t.Fatalf("block not cleanly removed:\n%s", removed)
	}
	if !strings.Contains(removed, "127.0.0.1 localhost") {
		t.Fatalf("user lines lost:\n%s", removed)
	}
}
