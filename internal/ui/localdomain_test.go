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
		tt := ui.NewTester(a.View, float32(size[0]), float32(size[1]))
		a.NotifyAll()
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
		tt.ClickAt(ui.Point{X: sw.Bounds.X + sw.Bounds.W/2, Y: sw.Bounds.Y + sw.Bounds.H/2})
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
		a.NotifyAll()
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
	a.NotifyAll()
	tt.Advance(time.Second)

	hasTexts(t, tt, ":3000", "shop.localhost", locales.TunnelPublicBadge())

	// Select port :3000 to verify inspector shows local domain KV and active tunnel strip.
	a.portsSelectedKey = portItemKey(a.portRows()[0])
	a.NotifyAll()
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
	tt := ui.NewTester(func() {
		a.TrayPopoverView(func() TrayPopoverActions { return TrayPopoverActions{} })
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
	a.NotifyAll()
	tt.Frame()

	hasTexts(t, tt, locales.TunnelPublicBadge(), "live-preview.trycloudflare.com")
	if err := tt.Click(locales.TunnelStopBtn()); err != nil {
		t.Fatalf("click tray tunnel stop: %v", err)
	}
	if stopped != tunnel.TunnelID(3000) {
		t.Fatalf("expected stop id %q, got %q", tunnel.TunnelID(3000), stopped)
	}
}

func TestSettingsLocalDomainsCardLocales(t *testing.T) {
	for _, lang := range []string{"en", "ru", "fr", "de"} {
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
			a.settingsTab = settingsTabDomains
			for _, size := range [][2]int{{1280, 820}, {1000, 680}} {
				tt := ui.NewTester(a.View, float32(size[0]), float32(size[1]))
				a.NotifyAll()
				tt.Advance(time.Second)

				hasTexts(t, tt,
					locales.SettingsTabDomains(),
					locales.LocalDomainSettingsTitle(),
					locales.LocalDomainProxyLabel(),
					locales.LocalDomainCALabel(),
					locales.LocalDomainCATrustBtn(),
					locales.LocalDomainPortsLabel(),
					locales.LocalDomainZoneLabel(),
				)
				tab, ok := tt.AccessByRole(ui.RoleRadio, locales.SettingsTabData())
				if !ok {
					tab, ok = tt.AccessByRole(ui.RoleTab, locales.SettingsTabData())
				}
				if ok && tab.Bounds.X+tab.Bounds.W > float32(size[0]) {
					t.Fatalf("lang=%s size=%dx%d settings tab bar overflows right edge: %.1f > %d",
						lang, size[0], size[1], tab.Bounds.X+tab.Bounds.W, size[0])
				}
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
	a.settingsTab = settingsTabDomains
	tt := ui.NewTester(a.View, 1280, 820)
	a.NotifyAll()
	tt.Advance(time.Second)
	hasTexts(t, tt, locales.LocalDomainPortsRestartHint(), locales.LocalDomainPortsResetBtn())
}

func TestProjectDomainRemovePortShortcut(t *testing.T) {
	a, shop := localDomainFixtureApp(t)
	a.LocalDomainRoutes = []store.LocalDomainRoute{{
		ProjectPath: shop,
		Slug:        "shop",
		Enabled:     true,
		TargetKind:  "auto",
	}}
	a.LocalProxyStatus = localproxy.Status{
		Running:         true,
		HTTPPort:        localproxy.DefaultHTTPPort,
		HTTPSPort:       localproxy.DefaultHTTPSPort,
		DisplayStandard: false,
		RouteCount:      1,
	}

	a.router.Push(projectPath(shop))
	tt := ui.NewTester(a.View, 1280, 820)
	a.NotifyAll()
	tt.Advance(time.Second)

	tip := locales.LocalDomainRemovePortHint("18443")
	if _, ok := tt.AccessByRole(ui.RoleButton, tip); !ok {
		t.Fatalf("expected remove-port settings icon button with label %q", tip)
	}
	if err := tt.Click(tip); err != nil {
		t.Fatalf("click remove-port settings shortcut: %v", err)
	}
	tt.Frame()
	if a.router.Path() != settings.path || a.settingsTab != settingsTabDomains {
		t.Fatalf("expected Settings -> Domains, got path=%q tab=%d", a.router.Path(), a.settingsTab)
	}

	// Once standard ports are active, the shortcut icon disappears.
	a.LocalProxyStatus.DisplayStandard = true
	a.router.Push(projectPath(shop))
	a.NotifyAll()
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleButton, tip); ok {
		t.Fatalf("did not expect remove-port shortcut when standard ports are active")
	}
}

func TestTunnelDialogInstallProviderAction(t *testing.T) {
	a, shop := localDomainFixtureApp(t)
	a.Snapshot.Tools = append(a.Snapshot.Tools, inventory.ToolState{
		Tool: "packages",
		PackageManagers: []inventory.PackageManager{{
			ID:   "brew",
			Name: "Homebrew",
			Path: "/opt/homebrew/bin/brew",
		}},
	})
	a.TunnelProviders = []tunnel.ProviderInfo{
		{ID: tunnel.ProviderCloudflared, Installed: false},
		{ID: tunnel.ProviderNgrok, Installed: false},
		{ID: tunnel.ProviderTailscale, Installed: false},
	}
	a.openTunnelDialog(3000, shop, "shop", "node (:3000)")

	tt := ui.NewTester(a.View, 1280, 820)
	a.NotifyAll()
	tt.Advance(time.Second)

	wantLabel := locales.PkgInstallTitle("cloudflared")
	btn, ok := tt.AccessByRole(ui.RoleButton, wantLabel)
	if !ok {
		t.Fatalf("expected download icon button %q for missing tunnel provider when brew is available", wantLabel)
	}
	tt.ClickAt(ui.Point{X: btn.Bounds.X + btn.Bounds.W/2, Y: btn.Bounds.Y + btn.Bounds.H/2})
	tt.Frame()

	if a.tunnelDialogOpen {
		t.Fatalf("expected tunnel share dialog to close when Install opens ops plan")
	}
	if a.op == nil || a.op.plan.Title != wantLabel {
		t.Fatalf("expected ops plan for cloudflared install, got %+v", a.op)
	}
}
