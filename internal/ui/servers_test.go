package ui

import (
	"testing"
	"time"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/sshhost"
	"github.com/Blinks44/hearth/internal/store"
	"github.com/Blinks44/hearth/locales"
)

func serversTestApp() *App {
	a := NewApp()
	a.Home = home
	a.Snapshot = &inventory.Snapshot{
		Taken: time.Unix(1_000_000, 0),
	}
	a.ServerProfiles = []store.ServerProfile{
		{
			ID:             "srv-prod",
			Name:           "prod-eu-1",
			Host:           "195.201.48.12",
			Port:           22,
			User:           "ubuntu",
			AuthMode:       store.ServerAuthKey,
			ProxyJump:      "bastion-corp",
			Env:            store.ServerEnvProd,
			ReadOnly:       true,
			Favorite:       true,
			RememberSecret: true,
		},
		{
			ID:             "srv-work",
			Name:           "staging-api",
			Host:           "10.24.8.15",
			Port:           22,
			User:           "deploy",
			AuthMode:       store.ServerAuthPassword,
			Env:            store.ServerEnvWork,
			RememberSecret: true,
		},
		{
			ID:       "srv-pers",
			Name:     "hetzner-blog",
			Host:     "65.109.14.88",
			Port:     2222,
			User:     "root",
			AuthMode: store.ServerAuthKey,
			Env:      store.ServerEnvPersonal,
		},
	}
	a.SSHConfigHosts = []sshhost.ConfigEntry{
		{Alias: "home-nas", HostName: "192.168.1.40", Port: 22, User: "sergey"},
	}
	a.SSHTunnels = []sshhost.TunnelInfo{
		{
			ID:          "ssh-tun-1",
			ServerID:    "srv-prod",
			ServerName:  "prod-eu-1",
			ServerEnv:   store.ServerEnvProd,
			LocalPort:   15432,
			RemoteHost:  "127.0.0.1",
			RemotePort:  5432,
			ServiceHint: "postgres",
			StartedAt:   time.Unix(1_000_000, 0),
		},
	}
	a.KeychainAvailable = func() bool { return true }
	a.HasServerSecret = func(id string) bool { return id == "srv-work" }
	a.ConnectServer = func(p store.ServerProfile, _, _ string, done func(sshhost.Overview, sshhost.ServicesSnapshot, []sshhost.CommandRecord, error)) {
		done(
			sshhost.Overview{
				Taken:           time.Unix(1_000_000, 0),
				Hostname:        p.Name,
				OSName:          "Ubuntu 24.04.1 LTS",
				Kernel:          "6.8.0-45-generic",
				Arch:            "x86_64",
				CPUs:            4,
				CPUPercent:      28,
				IOWaitPercent:   1.4,
				Load1:           0.84,
				Load5:           0.79,
				Load15:          0.62,
				UptimeSeconds:   42*86400 + 11*3600,
				MemTotalBytes:   8 * 1024 * 1024 * 1024,
				MemUsedBytes:    5400 * 1024 * 1024,
				MemAvailBytes:   2600 * 1024 * 1024,
				MemCachedBytes:  1600 * 1024 * 1024,
				SwapTotalBytes:  2 * 1024 * 1024 * 1024,
				SwapUsedBytes:   128 * 1024 * 1024,
				RemoteAddr:      p.Host + ":22",
				HostFingerprint: "SHA256:9xK4mTestKeyQ2",
				ProxyInfo:       "ProxyJump: bastion-corp",
				Disks: []sshhost.DiskUsage{
					{Mount: "/", TotalBytes: 80 * 1024 * 1024 * 1024, UsedBytes: 70 * 1024 * 1024 * 1024, UsedPct: 88},
					{Mount: "/var/lib/docker", TotalBytes: 40 * 1024 * 1024 * 1024, UsedBytes: 24 * 1024 * 1024 * 1024, UsedPct: 60},
				},
			},
			sshhost.ServicesSnapshot{
				Taken:            time.Unix(1_000_000, 0),
				SystemdAvailable: true,
				Units: []sshhost.SystemdUnit{
					{Name: "payments-worker.service", ActiveState: "failed", SubState: "failed", Description: "Payments webhook worker"},
					{Name: "nginx.service", ActiveState: "active", SubState: "running", Description: "A high performance web server"},
				},
				Ports: []sshhost.ListenPort{
					{BindAddr: "127.0.0.1", Port: 5432, Process: "postgres", Public: false},
					{BindAddr: "127.0.0.1", Port: 6379, Process: "redis-server", Public: false},
					{BindAddr: "0.0.0.0", Port: 443, Process: "nginx", Public: true},
				},
				Bridges: []sshhost.DetectedBridge{
					{Kind: sshhost.BridgePostgres, Title: "PostgreSQL", Subtitle: "127.0.0.1:5432", RemoteHost: "127.0.0.1", RemotePort: 5432, Available: true},
					{Kind: sshhost.BridgeDocker, Title: "Docker Engine", Subtitle: "/var/run/docker.sock", SocketPath: "/var/run/docker.sock", Available: true},
				},
			},
			[]sshhost.CommandRecord{
				{At: time.Unix(1_000_000, 0), Command: "uname -srm", Duration: 18 * time.Millisecond, ExitCode: 0, ReadOnly: true},
			},
			nil,
		)
	}
	a.ReadServerFile = func(_, path string, done func(sshhost.FilePreview, []sshhost.CommandRecord, error)) {
		done(sshhost.FilePreview{
			Path:      path,
			Content:   "DB_PASS=••••••••\n",
			SizeBytes: 24,
			MaskedEnv: true,
		}, nil, nil)
	}
	a.RunServerSystemdAction = func(_ store.ServerProfile, _, _ string, _ func()) {}
	a.StartServerForward = func(p store.ServerProfile, _ int, rh string, rp int, hint string, done func(sshhost.TunnelInfo, error)) {
		done(sshhost.TunnelInfo{ID: "ssh-tun-2", ServerID: p.ID, ServerName: p.DisplayName(), LocalPort: 16379, RemoteHost: rh, RemotePort: rp, ServiceHint: hint}, nil)
	}
	a.StopServerTunnel = func(_ string) {}
	return a
}

func TestServersCatalogAndLiveProdReadOnly(t *testing.T) {
	a := serversTestApp()
	a.router.Push(serversPage)
	tt := ui.NewTester(a.View, 1280, 820)
	tt.Advance(250 * time.Millisecond)

	hasTexts(t, tt, "prod-eu-1", "staging-api", "hetzner-blog", "home-nas", "localhost:15432 → prod-eu-1:5432")

	// Open Prod server live view.
	a.openServerLive(a.ServerProfiles[0], "", "", false)
	tt.Advance(250 * time.Millisecond)

	hasTexts(t, tt, "Ubuntu 24.04.1 LTS · 6.8.0-45-generic", "PostgreSQL", "Docker Engine", locales.ServersOpenInDB())

	// Switch to Services & Ports tab: Prod is RO by default so systemd restart button must be hidden.
	a.servers.liveTab = 1
	a.NotifyServers()
	tt.Advance(250 * time.Millisecond)

	hasTexts(t, tt, "payments-worker.service", "nginx.service", ":5432", ":6379")
	if err := tt.Click("systemctl restart nginx.service"); err == nil {
		t.Fatal("Prod RO must hide systemd restart action by default")
	}

	// Temporarily unlock Prod mutations -> restart button appears.
	a.servers.prodUnlocked = true
	a.NotifyServers()
	tt.Advance(250 * time.Millisecond)

	if err := tt.Click("systemctl restart nginx.service"); err != nil {
		t.Fatalf("expected systemd restart button after Prod session unlock: %v", err)
	}

	// Switch to Files & Configs tab and read .env preview.
	a.servers.liveTab = 2
	a.servers.filePath = "/srv/app/.env"
	a.NotifyServers()
	tt.Advance(250 * time.Millisecond)
	if err := tt.Click(locales.ServersFileReadBtn()); err != nil {
		t.Fatalf("click read file: %v", err)
	}
	tt.Advance(250 * time.Millisecond)
	hasTexts(t, tt, locales.ServersFileMaskedBadge(), "DB_PASS=••••••••")
}

func TestServersTrustHostKeyDialog(t *testing.T) {
	a := serversTestApp()
	trusted := false
	a.TrustServerHostKey = func(_, _ string) error {
		trusted = true
		return nil
	}
	a.ConnectServer = func(p store.ServerProfile, _, _ string, done func(sshhost.Overview, sshhost.ServicesSnapshot, []sshhost.CommandRecord, error)) {
		if !trusted {
			done(sshhost.Overview{}, sshhost.ServicesSnapshot{}, nil, &sshhost.UnknownHostKeyError{
				Hostname:      p.Host,
				KeyType:       "ssh-ed25519",
				Fingerprint:   "SHA256:NewHostFP123",
				AuthorizedKey: p.Host + " ssh-ed25519 AAAAC3...",
			})
			return
		}
		done(sshhost.Overview{Hostname: p.Name}, sshhost.ServicesSnapshot{}, nil, nil)
	}

	tt := ui.NewTester(a.View, 1280, 820)
	a.openServerLive(a.ServerProfiles[2], "", "", false)
	tt.Advance(250 * time.Millisecond)

	hasTexts(t, tt, "SHA256:NewHostFP123", locales.ServersTrustApprove())
	if err := tt.Click(locales.ServersTrustApprove()); err != nil {
		t.Fatalf("click trust approve: %v", err)
	}
	tt.Advance(250 * time.Millisecond)
	if !trusted || !a.servers.connected {
		t.Fatalf("expected trust and reconnect to succeed (trusted=%v connected=%v)", trusted, a.servers.connected)
	}
}

func TestServersPortsTrayAndLocalesGeometry(t *testing.T) {
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })

	for _, loc := range []string{"en", "de", "es", "fr", "ru", "zh-Hans"} {
		l := loc
		i18n.SetLocaleFunc(func() string { return l })
		for _, sz := range [][2]float32{{1280, 820}, {1000, 680}} {
			a := serversTestApp()
			a.Locale = l
			a.router.Push(serversPage)
			tt := ui.NewTester(a.View, sz[0], sz[1])
			tt.Advance(200 * time.Millisecond)
			hasTexts(t, tt, locales.ServersTitle(), "prod-eu-1")

			a.openServerLive(a.ServerProfiles[0], "", "", false)
			tt.Advance(200 * time.Millisecond)
			hasTexts(t, tt, locales.ServersTabOverview(), locales.ServersTabFiles())
		}
	}

	// Verify active SSH tunnel appears on Services & Ports page.
	i18n.SetLocaleFunc(func() string { return "en" })
	a := serversTestApp()
	a.router.Push(portsPage)
	tt := ui.NewTester(a.View, 1280, 820)
	tt.Advance(250 * time.Millisecond)
	hasTexts(t, tt, ":15432", "prod-eu-1", "SSH")
}

func TestServersLivePollHintWakesOnConnect(t *testing.T) {
	a := serversTestApp()
	var finishConnect func(sshhost.Overview, sshhost.ServicesSnapshot, []sshhost.CommandRecord, error)
	a.ConnectServer = func(_ store.ServerProfile, _, _ string, done func(sshhost.Overview, sshhost.ServicesSnapshot, []sshhost.CommandRecord, error)) {
		finishConnect = done
	}

	var needsLive bool
	tt := ui.NewTester(func() {
		a.View()
		ui.Effect(func() {
			a.WatchHints()
			needsLive = a.NeedsLivePoll()
		})
	}, 1280, 820)

	a.openServerLive(a.ServerProfiles[0], "", "", false)
	tt.Advance(50 * time.Millisecond)
	if needsLive {
		t.Fatalf("expected NeedsLivePoll=false while SSH is still connecting")
	}
	if finishConnect == nil {
		t.Fatalf("expected ConnectServer to be invoked")
	}

	finishConnect(sshhost.Overview{Hostname: "prod-eu-1"}, sshhost.ServicesSnapshot{}, nil, nil)
	tt.Advance(50 * time.Millisecond)
	if !needsLive {
		t.Fatalf("expected WatchHints effect to re-run and report NeedsLivePoll=true once connected")
	}
}
