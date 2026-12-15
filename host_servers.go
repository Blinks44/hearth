package main

import (
	"context"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"

	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/secretstore"
	"github.com/Blinks44/hearth/internal/sshhost"
	"github.com/Blinks44/hearth/internal/store"
	"github.com/Blinks44/hearth/internal/termbuf"
	"github.com/Blinks44/hearth/locales"
)

type serverSessionEntry struct {
	profile store.ServerProfile
	client  *sshhost.Client
	prevCPU *sshhost.CPUStat
}

type serversHostManager struct {
	mu       sync.Mutex
	sessions map[string]*serverSessionEntry
	cancels  map[string]context.CancelFunc
	tunnels  *sshhost.TunnelManager
}

func newServersHostManager(onTunnelChange func()) *serversHostManager {
	return &serversHostManager{
		sessions: map[string]*serverSessionEntry{},
		cancels:  map[string]context.CancelFunc{},
		tunnels:  sshhost.NewTunnelManager(onTunnelChange),
	}
}

func (m *serversHostManager) getSession(id string) (*serverSessionEntry, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[id]
	return s, ok
}

func (m *serversHostManager) putSession(id string, entry *serverSessionEntry) {
	m.mu.Lock()
	old := m.sessions[id]
	m.sessions[id] = entry
	m.mu.Unlock()
	if old != nil && old.client != nil && old.client != entry.client {
		_ = old.client.Close()
	}
}

func (m *serversHostManager) closeSession(id string, force bool) {
	if !force && m.tunnels.HasActiveForServer(id) {
		return
	}
	if force {
		m.tunnels.StopServer(id)
	}
	m.mu.Lock()
	old := m.sessions[id]
	delete(m.sessions, id)
	cancel := m.cancels[id]
	delete(m.cancels, id)
	m.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if old != nil && old.client != nil {
		_ = old.client.Close()
	}
}

func (m *serversHostManager) setCancel(key string, cancel context.CancelFunc) {
	m.mu.Lock()
	prev := m.cancels[key]
	m.cancels[key] = cancel
	m.mu.Unlock()
	if prev != nil {
		prev()
	}
}

func (m *serversHostManager) closeAll() {
	m.tunnels.CloseAll()
	m.mu.Lock()
	sessions := m.sessions
	cancels := m.cancels
	m.sessions = map[string]*serverSessionEntry{}
	m.cancels = map[string]context.CancelFunc{}
	m.mu.Unlock()
	for _, c := range cancels {
		c()
	}
	for _, s := range sessions {
		if s.client != nil {
			_ = s.client.Close()
		}
	}
}

func (h *appHost) wireServers() {
	a := h.app
	syncTunnels := func() {
		if h.serversMgr == nil {
			return
		}
		list := h.serversMgr.tunnels.List()
		h.win.Update(func() {
			a.SSHTunnels = list
			a.NotifyServers()
			if h.tray != nil {
				h.tray.refresh()
			}
		})
	}
	if h.serversMgr == nil {
		h.serversMgr = newServersHostManager(syncTunnels)
	}
	mgr := h.serversMgr

	resolveSecret := func(p store.ServerProfile, explicitPass, explicitPassphrase string) (pass, phrase string) {
		pass = explicitPass
		phrase = explicitPassphrase
		if h.secrets == nil || p.ID == "" {
			return pass, phrase
		}
		if pass == "" {
			if v, err := h.secrets.Get(p.PasswordSecretKey()); err == nil {
				pass = v
			}
		}
		if phrase == "" {
			if v, err := h.secrets.Get(p.PassphraseSecretKey()); err == nil {
				phrase = v
			}
		}
		return pass, phrase
	}

	buildOpts := func(p store.ServerProfile, pass, phrase string) sshhost.ConnectOptions {
		return sshhost.ConnectOptions{
			ID:           p.ID,
			Name:         p.DisplayName(),
			SSHAlias:     p.SSHAlias,
			Host:         p.Host,
			Port:         p.Port,
			User:         p.User,
			AuthMode:     p.NormalizedAuthMode(),
			KeyPath:      p.KeyPath,
			Passphrase:   phrase,
			Password:     pass,
			ProxyJump:    p.ProxyJump,
			ProxyCommand: p.ProxyCommand,
		}
	}

	a.RefreshSSHConfig = func() {
		go func() {
			entries := sshhost.ListConfigEntries("")
			h.win.Update(func() {
				a.SSHConfigHosts = entries
				a.NotifyServers()
			})
		}()
	}

	// Read local ~/.ssh/config once at startup (strictly local, zero network).
	a.RefreshSSHConfig()

	a.SaveServerProfile = func(p store.ServerProfile, password, passphrase string, clearSecrets bool) {
		if p.ID == "" {
			p.ID = fmt.Sprintf("srv-%d", time.Now().UnixNano())
		}
		a.ServerProfiles = store.UpsertServerProfile(a.ServerProfiles, p)
		if h.secrets != nil {
			if clearSecrets {
				_ = h.secrets.Delete(p.PasswordSecretKey())
				_ = h.secrets.Delete(p.PassphraseSecretKey())
			}
			if password != "" {
				_, _ = h.secrets.Set(p.PasswordSecretKey(), password, p.RememberSecret)
			}
			if passphrase != "" {
				_, _ = h.secrets.Set(p.PassphraseSecretKey(), passphrase, p.RememberSecret)
			}
		}
		h.onSettingsChanged()
		a.NotifyServers()
	}

	a.DeleteServerProfile = func(id string) {
		if p, ok := store.FindServerProfile(a.ServerProfiles, id); ok && h.secrets != nil {
			_ = h.secrets.Delete(p.PasswordSecretKey())
			_ = h.secrets.Delete(p.PassphraseSecretKey())
		}
		a.ServerProfiles = store.DeleteServerProfile(a.ServerProfiles, id)
		go mgr.closeSession(id, true)
		h.onSettingsChanged()
		a.NotifyServers()
	}

	a.HasServerSecret = func(id string) bool {
		if h.secrets == nil || id == "" {
			return false
		}
		p := store.ServerProfile{ID: id}
		if v, err := h.secrets.Get(p.PasswordSecretKey()); err == nil && v != "" {
			return true
		}
		if v, err := h.secrets.Get(p.PassphraseSecretKey()); err == nil && v != "" {
			return true
		}
		return false
	}

	a.CopyServerPassword = func(id string) (string, error) {
		if h.secrets == nil || id == "" {
			return "", secretstore.ErrNotFound
		}
		p := store.ServerProfile{ID: id}
		v, err := h.secrets.Get(p.PasswordSecretKey())
		if err != nil || v == "" {
			return "", secretstore.ErrNotFound
		}
		return v, nil
	}

	a.TrustServerHostKey = func(knownHostsPath, authorizedLine string) error {
		return sshhost.TrustHostKey(knownHostsPath, authorizedLine)
	}

	a.TestServerConnection = func(p store.ServerProfile, password, passphrase string, done func(string, error)) {
		pass, phrase := resolveSecret(p, password, passphrase)
		opts := buildOpts(p, pass, phrase)
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			cl, err := sshhost.Dial(ctx, opts)
			fp := ""
			if cl != nil {
				fp = cl.Fingerprint()
				_ = cl.Close()
			}
			h.win.Update(func() { done(fp, err) })
		}()
	}

	a.ConnectServer = func(p store.ServerProfile, password, passphrase string, done func(sshhost.Overview, sshhost.ServicesSnapshot, []sshhost.CommandRecord, error)) {
		pass, phrase := resolveSecret(p, password, passphrase)
		opts := buildOpts(p, pass, phrase)
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		mgr.setCancel("connect:"+p.ID, cancel)
		go func() {
			defer cancel()
			var cl *sshhost.Client
			if existing, ok := mgr.getSession(p.ID); ok && existing.client != nil {
				cl = existing.client
			} else {
				dialed, err := sshhost.Dial(ctx, opts)
				if err != nil {
					h.win.Update(func() { done(sshhost.Overview{}, sshhost.ServicesSnapshot{}, nil, err) })
					return
				}
				cl = dialed
				mgr.putSession(p.ID, &serverSessionEntry{profile: p, client: cl})
			}
			ov, ovErr := sshhost.ProbeOverview(ctx, cl, nil)
			if ovErr != nil {
				mgr.closeSession(p.ID, false)
				h.win.Update(func() { done(sshhost.Overview{}, sshhost.ServicesSnapshot{}, cl.CommandLog(), ovErr) })
				return
			}
			if s, ok := mgr.getSession(p.ID); ok {
				cpuCopy := ov.CPUStat
				s.prevCPU = &cpuCopy
			}
			svcs, _ := sshhost.ProbeServices(ctx, cl)
			cmds := cl.CommandLog()
			h.win.Update(func() { done(ov, svcs, cmds, nil) })
		}()
	}

	a.DisconnectServer = func(serverID string, force bool) {
		go mgr.closeSession(serverID, force)
	}

	a.PollServerOverview = func(serverID string, done func(sshhost.Overview, []sshhost.CommandRecord, error)) {
		go func() {
			s, ok := mgr.getSession(serverID)
			if !ok || s.client == nil {
				h.win.Update(func() { done(sshhost.Overview{}, nil, fmt.Errorf("not connected")) })
				return
			}
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			ov, err := sshhost.ProbeOverview(ctx, s.client, s.prevCPU)
			if err == nil {
				cpuCopy := ov.CPUStat
				s.prevCPU = &cpuCopy
			}
			cmds := s.client.CommandLog()
			h.win.Update(func() { done(ov, cmds, err) })
		}()
	}

	a.RefreshServerServices = func(serverID string, done func(sshhost.ServicesSnapshot, []sshhost.CommandRecord, error)) {
		go func() {
			s, ok := mgr.getSession(serverID)
			if !ok || s.client == nil {
				h.win.Update(func() { done(sshhost.ServicesSnapshot{}, nil, fmt.Errorf("not connected")) })
				return
			}
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			svcs, err := sshhost.ProbeServices(ctx, s.client)
			cmds := s.client.CommandLog()
			h.win.Update(func() { done(svcs, cmds, err) })
		}()
	}

	a.StartServerTerminal = func(spec sshhost.ExecSpec, onData func([]byte), onExit func(error)) (termbuf.ExecHandle, error) {
		s, ok := mgr.getSession(spec.ServerID)
		if !ok || s.client == nil {
			return nil, fmt.Errorf("server is not connected")
		}
		return s.client.StartShell(spec.Cols, spec.Rows, func(chunk []byte) {
			h.win.Update(func() { onData(chunk) })
		}, func(err error) {
			h.win.Update(func() { onExit(err) })
		})
	}

	a.OpenServerExternalTerm = func(p store.ServerProfile, done func(error)) {
		env, terminal, hint := h.scanner.Terminal(), a.Terminal, locales.KubeShellCloseHint()
		argv := externalSSHArgv(p)
		go func() {
			err := run.OpenTerminal(context.Background(), run.Exec{}, terminal, argv, env, env.Get("PATH"), "", hint)
			h.win.Update(func() {
				if done != nil {
					done(err)
				}
			})
		}()
	}

	a.StreamServerJournal = func(serverID, unit string, onLine func(string), onDone func(error)) func() {
		ctx, cancel := context.WithCancel(context.Background())
		go func() {
			defer cancel()
			s, ok := mgr.getSession(serverID)
			if !ok || s.client == nil {
				h.win.Update(func() {
					if onDone != nil {
						onDone(fmt.Errorf("server is not connected"))
					}
				})
				return
			}
			err := sshhost.StreamJournald(ctx, s.client, unit, 100, func(line string) {
				h.win.Update(func() { onLine(line) })
			})
			h.win.Update(func() {
				if onDone != nil {
					onDone(err)
				}
			})
		}()
		return cancel
	}

	a.StartServerForward = func(p store.ServerProfile, localPort int, remoteHost string, remotePort int, hint string, done func(sshhost.TunnelInfo, error)) {
		go func() {
			s, ok := mgr.getSession(p.ID)
			if !ok || s.client == nil {
				h.win.Update(func() { done(sshhost.TunnelInfo{}, fmt.Errorf("server is not connected")) })
				return
			}
			info, err := mgr.tunnels.StartForward(p.ID, p.DisplayName(), p.NormalizedEnv(), s.client, localPort, remoteHost, remotePort, hint)
			h.win.Update(func() { done(info, err) })
		}()
	}

	a.StartServerDockerBridge = func(p store.ServerProfile, socketPath string, done func(sshhost.TunnelInfo, error)) {
		if socketPath == "" {
			socketPath = "/var/run/docker.sock"
		}
		go func() {
			s, ok := mgr.getSession(p.ID)
			if !ok || s.client == nil {
				h.win.Update(func() { done(sshhost.TunnelInfo{}, fmt.Errorf("server is not connected")) })
				return
			}
			info, err := mgr.tunnels.StartUnixSocketForward(p.ID, p.DisplayName(), p.NormalizedEnv(), s.client, 0, socketPath, "docker")
			h.win.Update(func() { done(info, err) })
		}()
	}

	a.StopServerTunnel = func(tunnelID string) {
		go mgr.tunnels.Stop(tunnelID)
	}

	a.ReadServerFile = func(serverID, remotePath string, done func(sshhost.FilePreview, []sshhost.CommandRecord, error)) {
		go func() {
			s, ok := mgr.getSession(serverID)
			if !ok || s.client == nil {
				h.win.Update(func() { done(sshhost.FilePreview{}, nil, fmt.Errorf("server is not connected")) })
				return
			}
			ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
			defer cancel()
			preview, err := s.client.ReadFile(ctx, remotePath, 128*1024)
			cmds := s.client.CommandLog()
			h.win.Update(func() { done(preview, cmds, err) })
		}()
	}

	a.DownloadServerFile = func(serverID, remotePath string, done func(string, int64, []sshhost.CommandRecord, error)) {
		base := filepath.Base(strings.TrimSpace(remotePath))
		if base == "" || base == "." || base == "/" {
			base = "download.txt"
		}
		go func() {
			defaultPath := base
			if a.Home != "" {
				defaultPath = filepath.Join(a.Home, base)
			}
			localPath, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
				Parent:            h.win,
				Title:             locales.ServersFileDownloadBtn(),
				DefaultPath:       defaultPath,
				CreateDirectories: true,
			})
			if err != nil || strings.TrimSpace(localPath) == "" {
				return
			}
			s, ok := mgr.getSession(serverID)
			if !ok || s.client == nil {
				h.win.Update(func() { done("", 0, nil, fmt.Errorf("server is not connected")) })
				return
			}
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
			defer cancel()
			n, dlErr := s.client.DownloadFile(ctx, remotePath, localPath, 32*1024*1024)
			cmds := s.client.CommandLog()
			h.win.Update(func() { done(localPath, n, cmds, dlErr) })
		}()
	}

	a.UploadServerFile = func(serverID, remotePath string, done func(string, int64, []sshhost.CommandRecord, error)) {
		go func() {
			paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
				Parent: h.win,
				Title:  locales.ServersFileUploadBtn(),
			})
			if err != nil || len(paths) == 0 || strings.TrimSpace(paths[0]) == "" {
				h.win.Update(func() { done("", 0, nil, nil) })
				return
			}
			localPath := paths[0]
			dest := strings.TrimSpace(remotePath)
			switch {
			case dest == "":
				dest = filepath.Base(localPath)
			case strings.HasSuffix(dest, "/"):
				dest += filepath.Base(localPath)
			}
			s, ok := mgr.getSession(serverID)
			if !ok || s.client == nil {
				h.win.Update(func() { done("", 0, nil, fmt.Errorf("server is not connected")) })
				return
			}
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
			defer cancel()
			n, ulErr := s.client.UploadFile(ctx, localPath, dest, 32*1024*1024)
			cmds := s.client.CommandLog()
			h.win.Update(func() { done(dest, n, cmds, ulErr) })
		}()
	}

	a.RunServerSystemdAction = func(p store.ServerProfile, unit, action string, after func()) {
		cmd, err := sshhost.SystemdActionCommand(unit, action)
		if err != nil {
			a.NotifyServers()
			return
		}
		plan, err := ops.PlanServerSystemd(
			p.DisplayName(),
			p.TargetAddress(),
			p.NormalizedEnv(),
			unit,
			action,
			p.IsProd(),
			func(ctx context.Context, logf func(string, ...any)) error {
				s, ok := mgr.getSession(p.ID)
				if !ok || s.client == nil {
					return fmt.Errorf("server %s is not connected", p.DisplayName())
				}
				logf("$ %s", cmd)
				res, execErr := s.client.Exec(ctx, cmd, 64*1024, false)
				if out := strings.TrimSpace(string(res.Stdout)); out != "" {
					logf("%s", out)
				}
				if errOut := strings.TrimSpace(string(res.Stderr)); errOut != "" {
					logf("%s", errOut)
				}
				return execErr
			},
		)
		if err != nil {
			return
		}
		if after != nil {
			plan.Cleanup = func() {
				h.win.Update(after)
			}
		}
		a.Propose(plan)
	}
}

func externalSSHArgv(p store.ServerProfile) []string {
	argv := []string{"ssh"}
	if p.SSHAlias != "" {
		return append(argv, p.SSHAlias)
	}
	if p.Port > 0 && p.Port != 22 {
		argv = append(argv, "-p", strconv.Itoa(p.Port))
	}
	if p.KeyPath != "" {
		argv = append(argv, "-i", p.KeyPath)
	}
	if p.ProxyJump != "" {
		argv = append(argv, "-J", p.ProxyJump)
	}
	target := strings.TrimSpace(p.Host)
	if u := strings.TrimSpace(p.User); u != "" {
		target = u + "@" + target
	}
	return append(argv, target)
}
