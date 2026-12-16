package ui

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"net"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/Blinks44/hearth/internal/dbview"
	"github.com/Blinks44/hearth/internal/sshhost"
	"github.com/Blinks44/hearth/internal/store"
	"github.com/Blinks44/hearth/locales"
)

const (
	serversPage    = "/tools/servers"
	serverLivePage = "/tools/servers/live"
)

type serverCPUPoint struct {
	At    time.Time
	Total float64
	Sys   float64
}

type serversUIState struct {
	// Catalog filters
	filter int // 0=All, 1=Favorites, 2=Prod, 3=Work, 4=Personal, 5=~/.ssh/config
	search string

	// Active live session
	activeID      string
	activeProfile store.ServerProfile
	ephemeralPass string // in-memory only for Quick Connect sessions
	ephemeralKey  string
	connecting    bool
	connected     bool
	connectErr    string
	mismatchErr   *sshhost.HostKeyMismatchError
	liveTab       int // 0=Overview, 1=Services & Ports, 2=Files, 3=Command log
	prodUnlocked  bool
	copyNotice    string
	switchOpen    bool

	// Live metrics & probes
	overview     sshhost.Overview
	cpuHistory   []serverCPUPoint
	cpuHover     int
	pollInFlight bool
	pollPaused   bool
	services     sshhost.ServicesSnapshot
	cmdLog       []sshhost.CommandRecord
	svcFilter    int // 0=All, 1=Active, 2=Failed
	svcBusy      bool
	bridgeBusy   string
	bridgeErr    string

	// Read-only file preview tab
	filePath      string
	fileLoading   bool
	fileErr       string
	filePreview   *sshhost.FilePreview
	fileSavedNote string

	// Drawers (shared Hearth bottom console drawers)
	term       terminalDrawerState
	logDrawer  logDrawerState
	log        logView
	logUnit    string
	logStop    func()
	logRunning bool

	// Dialogs
	dlg   serverDlgState
	quick quickConnectDlgState
	trust trustHostDlgState
}

type serverDlgState struct {
	open           bool
	editingID      string
	advancedOpen   bool
	name           string
	sshAlias       string
	host           string
	port           string
	user           string
	authMode       string // "key" or "password"
	keyPath        string
	passphrase     string
	password       string
	hasSavedSecret bool
	proxyJump      string
	proxyCommand   string
	env            string // "personal", "work", "prod"
	projectDir     string
	notes          string
	remember       bool
	writeSSHConfig bool
	testing        bool
	testOK         string
	testErr        string
	formErr        string
}

type quickConnectDlgState struct {
	open     bool
	target   string // user@host[:port]
	authMode string // "key" or "password"
	keyPath  string
	password string
	formErr  string
}

type trustHostDlgState struct {
	open    bool
	err     *sshhost.UnknownHostKeyError
	onRetry func()
	saveErr string
}

func (a *App) openServerLive(p store.ServerProfile, pass, phrase string, openTerm bool) {
	st := &a.servers
	if p.ID == "" {
		p.ID = "adhoc:" + p.TargetAddress()
	}
	switching := st.activeID != p.ID
	if switching {
		a.stopServerLogStream()
		st.term.closeAll()
		if st.activeID != "" && a.DisconnectServer != nil {
			a.DisconnectServer(st.activeID, false)
		}
		st.overview = sshhost.Overview{}
		st.cpuHistory = nil
		st.cpuHover = -1
		st.pollInFlight = false
		st.switchOpen = false
		st.services = sshhost.ServicesSnapshot{}
		st.cmdLog = nil
		st.filePreview = nil
		st.fileErr = ""
		st.fileSavedNote = ""
		st.prodUnlocked = false
		st.liveTab = 0
		st.bridgeErr = ""
		st.copyNotice = ""
	}
	st.activeID = p.ID
	st.activeProfile = p
	st.ephemeralPass = pass
	st.ephemeralKey = phrase
	st.connectErr = ""
	st.mismatchErr = nil
	st.connecting = true
	st.connected = false
	a.NotifyServers()

	targetPath := serverLivePage + "?id=" + url.QueryEscape(p.ID)
	if a.router.Path() != serverLivePage || a.router.Query("id") != p.ID {
		a.router.Push(targetPath)
	}

	if a.ConnectServer == nil {
		st.connecting = false
		a.NotifyServers()
		return
	}
	reqID := p.ID
	a.ConnectServer(p, pass, phrase, func(ov sshhost.Overview, svcs sshhost.ServicesSnapshot, cmds []sshhost.CommandRecord, err error) {
		if st.activeID != reqID {
			return
		}
		st.connecting = false
		if err != nil {
			if unk, ok := errors.AsType[*sshhost.UnknownHostKeyError](err); ok {
				st.trust = trustHostDlgState{
					open: true,
					err:  unk,
					onRetry: func() {
						a.openServerLive(p, pass, phrase, openTerm)
					},
				}
				a.NotifyServers()
				return
			}
			if mis, ok := errors.AsType[*sshhost.HostKeyMismatchError](err); ok {
				st.mismatchErr = mis
				st.connectErr = err.Error()
				a.NotifyServers()
				return
			}
			st.connectErr = err.Error()
			a.NotifyServers()
			return
		}
		st.connected = true
		st.connectErr = ""
		st.mismatchErr = nil
		st.overview = ov
		st.services = svcs
		st.cmdLog = cmds
		st.cpuHover = -1
		st.cpuHistory = appendCPUHistory(st.cpuHistory, serverCPUPoint{
			At:    ov.Taken,
			Total: ov.CPUPercent,
			Sys:   ov.CPUSysPercent,
		})
		a.NotifyServers()
		if openTerm {
			a.openServerEmbeddedTerminal(p)
		}
	})
}

func (a *App) disconnectActiveServer(force bool) {
	st := &a.servers
	a.stopServerLogStream()
	st.term.closeAll()
	if st.activeID != "" && a.DisconnectServer != nil {
		a.DisconnectServer(st.activeID, force)
	}
	st.connected = false
	st.connecting = false
	st.ephemeralPass = ""
	st.ephemeralKey = ""
	a.NotifyServers()
}

// PollActiveServerNow triggers a non-overlapping overview poll when the live
// server view is open and connected. Called by the host's 3s live poller.
func (a *App) PollActiveServerNow() {
	if a.router == nil || a.router.Path() != serverLivePage {
		return
	}
	st := &a.servers
	if !st.connected || st.connecting || st.pollInFlight || st.pollPaused || st.activeID == "" {
		return
	}
	a.pollActiveServer()
}

func (a *App) pollActiveServer() {
	st := &a.servers
	if !st.connected || st.connecting || st.pollInFlight || st.activeID == "" || a.PollServerOverview == nil {
		return
	}
	st.pollInFlight = true
	id := st.activeID
	a.PollServerOverview(id, func(ov sshhost.Overview, cmds []sshhost.CommandRecord, err error) {
		st.pollInFlight = false
		if st.activeID != id {
			return
		}
		if err != nil {
			st.connectErr = err.Error()
			st.connected = false
			a.NotifyServers()
			return
		}
		st.overview = ov
		st.cpuHistory = appendCPUHistory(st.cpuHistory, serverCPUPoint{
			At:    ov.Taken,
			Total: ov.CPUPercent,
			Sys:   ov.CPUSysPercent,
		})
		if len(cmds) > 0 {
			st.cmdLog = cmds
		}
		a.NotifyServers()
	})
}

func (a *App) refreshActiveServerServices() {
	st := &a.servers
	if !st.connected || st.activeID == "" || a.RefreshServerServices == nil {
		return
	}
	st.svcBusy = true
	a.NotifyServers()
	id := st.activeID
	a.RefreshServerServices(id, func(svcs sshhost.ServicesSnapshot, cmds []sshhost.CommandRecord, err error) {
		if st.activeID != id {
			return
		}
		st.svcBusy = false
		if err == nil {
			st.services = svcs
		}
		if len(cmds) > 0 {
			st.cmdLog = cmds
		}
		a.NotifyServers()
	})
}

func (a *App) openBridgeInDatabase(p store.ServerProfile, b sshhost.DetectedBridge) {
	var eng string
	switch b.Kind {
	case sshhost.BridgePostgres:
		eng = string(dbview.EnginePostgres)
	case sshhost.BridgeMySQL:
		eng = string(dbview.EngineMySQL)
	case sshhost.BridgeRedis:
		eng = string(dbview.EngineRedis)
	default:
		return
	}
	sshHost := p.SSHAlias
	if sshHost == "" {
		sshHost = p.Host
	}
	prof := store.DatabaseProfile{
		Name:       p.DisplayName() + " · " + b.Title,
		Engine:     eng,
		Env:        p.NormalizedEnv(),
		ReadOnly:   p.EffectiveReadOnly(),
		Host:       b.RemoteHost,
		Port:       b.RemotePort,
		SSHEnabled: true,
		SSHHost:    sshHost,
		SSHPort:    p.EffectivePort(),
		SSHUser:    p.User,
		SSHKeyPath: p.KeyPath,
	}
	a.router.Push("/tools/databases")
	a.openConnDialog(prof, false)
}

func (a *App) openBridgeInDocker(p store.ServerProfile, b sshhost.DetectedBridge) {
	st := &a.servers
	if a.StartServerDockerBridge == nil {
		return
	}
	st.bridgeBusy = string(b.Kind)
	st.bridgeErr = ""
	a.NotifyServers()
	a.StartServerDockerBridge(p, b.SocketPath, func(info sshhost.TunnelInfo, err error) {
		st.bridgeBusy = ""
		if err != nil {
			st.bridgeErr = err.Error()
			a.NotifyServers()
			return
		}
		a.NotifyServers()
		a.router.Push(dockerEnginePath("ssh:" + p.DisplayName()))
	})
}

func (a *App) serverProfileFromConfigEntry(e sshhost.ConfigEntry) store.ServerProfile {
	return store.ServerProfile{
		ID:           "cfg:" + e.Alias,
		Name:         e.Alias,
		SSHAlias:     e.Alias,
		Host:         e.EffectiveHost(),
		Port:         e.EffectivePort(),
		User:         e.User,
		AuthMode:     store.ServerAuthKey,
		KeyPath:      e.IdentityFile,
		ProxyJump:    e.ProxyJump,
		ProxyCommand: e.ProxyCommand,
		Env:          store.ServerEnvWork,
	}
}

func (a *App) findServerTunnelForPort(serverID string, remotePort int) (sshhost.TunnelInfo, bool) {
	for _, t := range a.SSHTunnels {
		if t.ServerID == serverID && t.RemotePort == remotePort && t.RemoteSocket == "" {
			return t, true
		}
	}
	return sshhost.TunnelInfo{}, false
}

func (a *App) serverTunnelCount(serverID string) int {
	n := 0
	for _, t := range a.SSHTunnels {
		if t.ServerID == serverID {
			n++
		}
	}
	return n
}

func (a *App) serversCatalogCount() int {
	n := len(a.ServerProfiles)
	for _, cfg := range a.SSHConfigHosts {
		if !a.isSSHConfigSaved(cfg.Alias) {
			n++
		}
	}
	return n
}

func (a *App) isSSHConfigSaved(alias string) bool {
	return slices.ContainsFunc(a.ServerProfiles, func(p store.ServerProfile) bool {
		return strings.EqualFold(p.SSHAlias, alias) || strings.EqualFold(p.Name, alias)
	})
}

func (a *App) toggleServerFavorite(p store.ServerProfile) {
	if a.SaveServerProfile == nil {
		return
	}
	p.Favorite = !p.Favorite
	a.SaveServerProfile(p, "", "", false)
}

func (a *App) copyServerPasswordToClipboard(id string) {
	if a.CopyServerPassword == nil {
		return
	}
	pw, err := a.CopyServerPassword(id)
	if err != nil || pw == "" {
		return
	}
	c := a.sig.winCtx
	if c == nil {
		c = ui.Current()
	}
	if c != nil {
		a.ClearSecretClipboard()
		cb := c.Clipboard()
		cb.SetText(pw)
		clipboard := &secretClipboard{digest: sha256.Sum256([]byte(pw)), clipboard: cb}
		a.secretClipboard = clipboard
		if a.SecretTimer != nil {
			clipboard.stop = a.SecretTimer(secretClipboardTime, func() {
				if a.secretClipboard == clipboard {
					a.ClearSecretClipboard()
				}
			})
		}
		c.Toast(locales.ServersPasswordCopied())
		return
	}
	a.servers.copyNotice = locales.ServersPasswordCopied()
	a.NotifyServers()
}

func formatServerSSHCommand(p store.ServerProfile) string {
	parts := []string{"ssh"}
	if p.SSHAlias != "" {
		return "ssh " + p.SSHAlias
	}
	if p.Port > 0 && p.Port != 22 {
		parts = append(parts, "-p", strconv.Itoa(p.Port))
	}
	if p.ProxyJump != "" {
		parts = append(parts, "-J", p.ProxyJump)
	}
	if p.KeyPath != "" {
		parts = append(parts, "-i", p.KeyPath)
	}
	target := p.Host
	if p.User != "" {
		target = p.User + "@" + target
	}
	parts = append(parts, target)
	return strings.Join(parts, " ")
}

func appendCPUHistory(hist []serverCPUPoint, pt serverCPUPoint) []serverCPUPoint {
	const maxPoints = 30
	if pt.At.IsZero() {
		pt.At = time.Now()
	}
	out := append(hist, pt)
	if len(out) > maxPoints {
		out = out[len(out)-maxPoints:]
	}
	return out
}

func serverEnvVisual(env string, readOnly bool) (label string, bg, fg s.Color) {
	_, bg, fg = envSemanticColors(env)
	switch strings.ToLower(env) {
	case store.ServerEnvProd:
		if readOnly {
			return locales.ServersProdROBadge(), bg, fg
		}
		return locales.ServersEnvProd(), bg, fg
	case store.ServerEnvWork:
		if readOnly {
			return locales.ServersEnvWork() + " · RO", bg, fg
		}
		return locales.ServersEnvWork(), bg, fg
	default:
		if readOnly {
			return locales.ServersEnvPersonal() + " · RO", bg, fg
		}
		return locales.ServersEnvPersonal(), bg, fg
	}
}

func formatServerUptime(sec uint64) string {
	if sec == 0 {
		return "—"
	}
	days := int(sec / 86400)
	hours := int((sec % 86400) / 3600)
	mins := int((sec % 3600) / 60)
	if days > 0 {
		return locales.ServersUptimeDays(days, hours)
	}
	return locales.ServersUptimeHours(hours, mins)
}

func parseQuickConnectTarget(raw string) (user, host string, port int, err error) {
	raw = strings.TrimSpace(raw)
	raw = strings.TrimPrefix(raw, "ssh ")
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", "", 0, fmt.Errorf("target is required")
	}
	if at := strings.LastIndexByte(raw, '@'); at >= 0 {
		user = strings.TrimSpace(raw[:at])
		raw = strings.TrimSpace(raw[at+1:])
	}
	port = 22
	if strings.HasPrefix(raw, "[") {
		h, pStr, splitErr := net.SplitHostPort(raw)
		if splitErr == nil {
			host = h
			if n, convErr := strconv.Atoi(pStr); convErr == nil && n > 0 && n <= 65535 {
				port = n
			}
		} else {
			host = strings.Trim(raw, "[]")
		}
	} else if strings.Count(raw, ":") == 1 {
		h, pStr, splitErr := net.SplitHostPort(raw)
		if splitErr == nil {
			host = h
			if n, convErr := strconv.Atoi(pStr); convErr == nil && n > 0 && n <= 65535 {
				port = n
			}
		} else {
			host = raw
		}
	} else {
		host = raw
	}
	if host == "" {
		return "", "", 0, fmt.Errorf("host is required")
	}
	return user, host, port, nil
}

func formatServerTimestamp(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format("15:04:05")
}

// serverSyncOnRoute leaves the active SSH connection open only while on
// serverLivePage or while pinned SSH tunnels exist for that server.
func (a *App) serverSyncOnRoute(cur string) {
	st := &a.servers
	if cur != serverLivePage && st.activeID != "" {
		a.stopServerLogStream()
		st.term.closeAll()
		if a.DisconnectServer != nil {
			a.DisconnectServer(st.activeID, false)
		}
		if a.serverTunnelCount(st.activeID) == 0 {
			st.connected = false
			st.connecting = false
		}
	}
}
