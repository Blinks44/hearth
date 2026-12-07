package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/localproxy"
	"github.com/Blinks44/hearth/internal/localtls"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/projects"
	"github.com/Blinks44/hearth/internal/store"
	"github.com/Blinks44/hearth/internal/tunnel"
	"github.com/Blinks44/hearth/locales"
)

func localDomainFixtureApp(t *testing.T) (*App, string) {
	t.Helper()
	a := NewApp()
	a.Home = home
	a.CertsDir = t.TempDir()
	shop := home + "/dev/shop"
	a.Projects = []projects.Project{{
		Dir: shop,
		Scripts: []projects.Script{{
			Source:  "package.json",
			Name:    "dev",
			Command: "vite",
			Argv:    []string{"npm", "run", "dev"},
		}},
	}}
	a.Snapshot = &inventory.Snapshot{Tools: []inventory.ToolState{{
		Tool: "databases",
		Databases: &inventory.DatabaseState{
			Listeners: []inventory.DatabaseListener{
				{
					Address: "127.0.0.1",
					Port:    "3000",
					Process: "node",
					PID:     "4312",
					Path:    "/opt/homebrew/bin/node",
					Dirs:    []string{shop},
					Own:     true,
				},
			},
		},
	}}}
	a.TunnelProviders = []tunnel.ProviderInfo{
		{ID: tunnel.ProviderCloudflared, Binary: "/opt/homebrew/bin/cloudflared", Installed: true},
		{ID: tunnel.ProviderNgrok, Installed: false},
		{ID: tunnel.ProviderTailscale, Installed: false},
	}
	a.LocalDomainSystem = ops.LocalDomainSystemStatus{
		StandardPortsNeedElevation: true,
		StandardPortsReady:         false,
		TestZoneReady:              false,
	}
	return a, shop
}

func TestProjectLocalDomainCardAndTunnelFlow(t *testing.T) {
	a, shop := localDomainFixtureApp(t)
	saved := 0
	reconciled := 0
	var started tunnel.StartRequest
	var stoppedID string
	a.OnSettings = func() { saved++ }
	a.ReconcileLocalProxy = func() { reconciled++ }
	a.StartTunnel = func(req tunnel.StartRequest) error {
		started = req
		a.ActiveTunnels = []tunnel.Tunnel{{
			ID:          tunnel.TunnelID(req.LocalPort),
			Provider:    req.Provider,
			LocalPort:   req.LocalPort,
			ProjectPath: req.ProjectPath,
			ProjectName: req.ProjectName,
			TargetLabel: req.TargetLabel,
			PublicURL:   "https://bright-fox.trycloudflare.com",
			State:       tunnel.StateRunning,
		}}
		return nil
	}
	a.StopTunnel = func(id string) {
		stoppedID = id
		a.ActiveTunnels = nil
	}

	a.router.Push(projectPath(shop))
	for _, size := range [][2]int{{1280, 820}, {1000, 680}} {
		tt := ui.NewTester(a.View, size[0], size[1])
		tt.Advance(time.Second)

		// Initially disabled: shows title and hint, no active URL yet.
		hasTexts(t, tt, locales.LocalDomainTitle(), locales.LocalDomainEnableHint())

		// Enable local domain via toggle switch.
		sw, ok := tt.AccessByRole(ui.RoleSwitch, locales.LocalDomainTitle())
		if !ok {
			sw, ok = tt.AccessByRole(ui.RoleCheckBox, locales.LocalDomainTitle())
		}
		if !ok {
			t.Fatalf("size %dx%d missing local domain toggle switch", size[0], size[1])
		}
		tt.ClickAt(sw.Bounds.X+sw.Bounds.W/2, sw.Bounds.Y+sw.Bounds.H/2)
		tt.Frame()

		if len(a.LocalDomainRoutes) != 1 || !a.LocalDomainRoutes[0].Enabled || a.LocalDomainRoutes[0].Slug != "shop" {
			t.Fatalf("route not enabled: %+v", a.LocalDomainRoutes)
		}
		if saved == 0 || reconciled == 0 {
			t.Fatalf("expected save and reconcile, got saved=%d reconciled=%d", saved, reconciled)
		}

		a.LocalProxyStatus = localproxy.Status{
			Running:    true,
			HTTPPort:   localproxy.DefaultHTTPPort,
			HTTPSPort:  localproxy.DefaultHTTPSPort,
			HTTPSAddr:  "127.0.0.1:18443",
			RouteCount: 1,
		}
		a.LocalCATrust = localtls.TrustStatus{Exists: true, Trusted: false}
		tt.Frame()

		// Untrusted CA pill + Trust CA button + resolved URL + Share button.
		hasTexts(t, tt,
			locales.LocalDomainTLSUntrusted(),
			locales.LocalDomainCATrustBtn(),
			"https://shop.localhost:18443",
			locales.TunnelShareBtn(),
		)

		// Click Share -> opens confirmation dialog with exact 127.0.0.1:3000 warning.
		if err := tt.Click(locales.TunnelShareBtn()); err != nil {
			t.Fatalf("size %dx%d click share: %v", size[0], size[1], err)
		}
		tt.Advance(time.Second)
		hasTexts(t, tt,
			locales.TunnelDialogTitle(),
			locales.TunnelDialogWarning("3000"),
			"cloudflared",
			locales.TunnelDialogOpenBtn(),
		)

		// Confirm starts tunnel and displays active Public strip.
		if err := tt.Click(locales.TunnelDialogOpenBtn()); err != nil {
			t.Fatalf("size %dx%d confirm tunnel: %v", size[0], size[1], err)
		}
		tt.Frame()
		if started.LocalPort != 3000 || started.Provider != tunnel.ProviderCloudflared {
			t.Fatalf("unexpected tunnel request: %+v", started)
		}
		hasTexts(t, tt,
			locales.TunnelPublicBadge(),
			"https://bright-fox.trycloudflare.com",
			locales.TunnelStopBtn(),
		)

		// Stop tunnel clears strip.
		if err := tt.Click(locales.TunnelStopBtn()); err != nil {
			t.Fatalf("size %dx%d stop tunnel: %v", size[0], size[1], err)
		}
		tt.Frame()
		if stoppedID != tunnel.TunnelID(3000) {
			t.Fatalf("unexpected stopped id %q", stoppedID)
		}

		// Reset route for the next window size pass.
		a.LocalDomainRoutes = nil
	}
}

func TestPortsAndInspectorLocalDomainAndTunnel(t *testing.T) {
	a, shop := localDomainFixtureApp(t)
	a.LocalDomainRoutes = []store.LocalDomainRoute{{
		ProjectPath: shop,
		Slug:        "shop",
		Enabled:     true,
		TargetKind:  "auto",
	}}
	a.LocalProxyStatus = localproxy.Status{
		Running:    true,
		HTTPPort:   localproxy.DefaultHTTPPort,
		HTTPSPort:  localproxy.DefaultHTTPSPort,
		RouteCount: 1,
	}
	a.ActiveTunnels = []tunnel.Tunnel{{
		ID:          tunnel.TunnelID(3000),
		Provider:    tunnel.ProviderCloudflared,
		LocalPort:   3000,
		ProjectPath: shop,
		ProjectName: "shop",
		PublicURL:   "https://demo-app.trycloudflare.com",
		State:       tunnel.StateRunning,
	}}
	a.StartTunnel = func(tunnel.StartRequest) error { return nil }
	a.StopTunnel = func(string) {}

	a.router.Push(portsPage)
	tt := ui.NewTester(a.View, 1280, 820)
	tt.Advance(time.Second)

	hasTexts(t, tt, ":3000", "shop.localhost", locales.TunnelPublicBadge())

	// Select port :3000 to verify inspector shows local domain KV and active tunnel strip.
	a.portsSelectedKey = portItemKey(a.portRows()[0])
	tt.Frame()
	hasTexts(t, tt,
		locales.PortsInspectorDomain(),
		"https://shop.localhost:18443",
		"https://demo-app.trycloudflare.com",
	)
}

func TestTrayPopoverCleanWithoutTunnelsAndStripWithTunnel(t *testing.T) {
	a, shop := localDomainFixtureApp(t)
	a.LocalDomainRoutes = []store.LocalDomainRoute{{
		ProjectPath: shop,
		Slug:        "shop",
		Enabled:     true,
		TargetKind:  "auto",
	}}
	a.LocalProxyStatus = localproxy.Status{
		Running:    true,
		HTTPPort:   localproxy.DefaultHTTPPort,
		HTTPSPort:  localproxy.DefaultHTTPSPort,
		RouteCount: 1,
	}

	// 1. Zero active tunnels: NO Public tunnel strip, only subtle domain in service subtitle.
	tt := ui.NewTester(func(c *ui.Context) {
		a.TrayPopoverView(c, TrayPopoverActions{})
	}, trayPopoverWidth, 620)
	tt.Advance(time.Second)

	joined := strings.Join(tt.Texts(), "\n")
	if !strings.Contains(joined, "shop.localhost") {
		t.Fatalf("expected subtle local domain in tray subtitle, got: %s", joined)
	}
	if strings.Contains(joined, locales.TunnelPublicBadge()) {
		t.Fatalf("tray should stay clean with no Public strip when no tunnels run, got: %s", joined)
	}

	// 2. Active tunnel: compact amber Public strip renders with URL and Stop action.
	stopped := ""
	a.StopTunnel = func(id string) { stopped = id }
	a.ActiveTunnels = []tunnel.Tunnel{{
		ID:          tunnel.TunnelID(3000),
		Provider:    tunnel.ProviderCloudflared,
		LocalPort:   3000,
		ProjectPath: shop,
		ProjectName: "shop",
		PublicURL:   "https://live-preview.trycloudflare.com",
		State:       tunnel.StateRunning,
	}}
	tt.Frame()

	hasTexts(t, tt, locales.TunnelPublicBadge(), "live-preview.trycloudflare.com")
	if err := tt.Click(locales.TunnelStopBtn()); err != nil {
		t.Fatalf("click tray tunnel stop: %v", err)
	}
	if stopped != tunnel.TunnelID(3000) {
		t.Fatalf("expected stop id %q, got %q", tunnel.TunnelID(3000), stopped)
	}
}

func TestSettingsLocalDomainsCardENAndRU(t *testing.T) {
	for _, lang := range []string{"en", "ru"} {
		t.Run(lang, func(t *testing.T) {
			i18n.SetLocaleFunc(func() string { return lang })
			t.Cleanup(func() { i18n.SetLocaleFunc(nil) })

			a, shop := localDomainFixtureApp(t)
			a.LocalDomainRoutes = []store.LocalDomainRoute{{
				ProjectPath: shop,
				Slug:        "shop",
				Enabled:     true,
				TargetKind:  "auto",
			}}
			a.LocalProxyStatus = localproxy.Status{
				Running:    true,
				HTTPPort:   localproxy.DefaultHTTPPort,
				HTTPSPort:  localproxy.DefaultHTTPSPort,
				RouteCount: 1,
			}
			a.LocalCATrust = localtls.TrustStatus{Exists: true, Trusted: false}

			a.router.Push(settings.path)
			for _, size := range [][2]int{{1280, 820}, {1000, 680}} {
				tt := ui.NewTester(a.View, size[0], size[1])
				tt.Advance(time.Second)

				hasTexts(t, tt,
					locales.LocalDomainSettingsTitle(),
					locales.LocalDomainProxyLabel(),
					locales.LocalDomainCALabel(),
					locales.LocalDomainCATrustBtn(),
					locales.LocalDomainPortsLabel(),
					locales.LocalDomainZoneLabel(),
				)
			}
		})
	}
}

func TestSettingsLocalDomainsRestartHint(t *testing.T) {
	a, shop := localDomainFixtureApp(t)
	route := store.LocalDomainRoute{
		ProjectPath: shop,
		Slug:        "shop",
		Enabled:     true,
		TargetKind:  "auto",
	}
	a.LocalDomainRoutes = []store.LocalDomainRoute{route}
	a.LocalProxyStandard = true
	a.LocalDomainSystem = ops.LocalDomainSystemStatus{
		StandardPortsReady:         true,
		StandardPortsNeedElevation: true,
		StandardPortsNeedRestart:   true,
	}

	if got := a.LocalDomainURLForRoute(route); got != "https://shop.localhost:18443" {
		t.Fatalf("expected :18443 while restart pending, got %q", got)
	}

	a.router.Push(settings.path)
	tt := ui.NewTester(a.View, 1280, 820)
	tt.Advance(time.Second)
	hasTexts(t, tt, locales.LocalDomainPortsRestartHint(), locales.LocalDomainPortsResetBtn())
}
