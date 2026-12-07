package ops

import (
	"slices"
	"strings"
	"testing"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/tunnel"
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

func TestTunnelProviderInstallPlan(t *testing.T) {
	t.Parallel()
	brew := inventory.PackageManager{ID: "brew", Name: "Homebrew", Path: "/opt/homebrew/bin/brew"}
	winget := inventory.PackageManager{ID: "winget", Name: "winget", Path: "winget.exe"}
	apt := inventory.PackageManager{ID: "apt", Name: "APT", Path: "/usr/bin/apt-get"}

	cases := []struct {
		provider tunnel.Provider
		pm       inventory.PackageManager
		wantOK   bool
		wantPkg  string
	}{
		{tunnel.ProviderCloudflared, brew, true, "cloudflared"},
		{tunnel.ProviderNgrok, brew, true, "ngrok"},
		{tunnel.ProviderTailscale, brew, true, "tailscale-app"},
		{tunnel.ProviderCloudflared, winget, true, "Cloudflare.cloudflared"},
		{tunnel.ProviderNgrok, winget, true, "Ngrok.Ngrok"},
		{tunnel.ProviderTailscale, winget, true, "Tailscale.Tailscale"},
		{tunnel.ProviderCloudflared, apt, false, ""},
	}
	for _, tc := range cases {
		plan, ok := TunnelProviderInstallPlan(tc.provider, tc.pm, nil)
		if ok != tc.wantOK {
			t.Fatalf("provider=%s pm=%s ok=%v want %v", tc.provider, tc.pm.ID, ok, tc.wantOK)
		}
		if !ok {
			if TunnelProviderDownloadURL(tc.provider) == "" {
				t.Fatalf("expected download URL fallback for %s", tc.provider)
			}
			continue
		}
		if len(plan.Steps) == 0 || !slices.Contains(plan.Steps[0].Argv, tc.wantPkg) {
			t.Fatalf("provider=%s pm=%s steps=%+v want pkg %q", tc.provider, tc.pm.ID, plan.Steps, tc.wantPkg)
		}
	}
}
