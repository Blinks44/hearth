package sshhost

import (
	"context"
	"fmt"
	"io"
	"net"
	"slices"
	"strconv"
	"sync"
	"time"
)

type activeTunnel struct {
	info     TunnelInfo
	listener net.Listener
	cancel   context.CancelFunc
	onStop   func()
}

// TunnelManager tracks all active SSH local port-forwards (TCP and remote Unix
// socket bridges) and guarantees cleanup on Stop or CloseAll.
type TunnelManager struct {
	mu      sync.Mutex
	nextID  int
	tunnels map[string]*activeTunnel
	onEvent func()
}

// NewTunnelManager creates an empty TunnelManager.
func NewTunnelManager(onChange func()) *TunnelManager {
	return &TunnelManager{
		tunnels: map[string]*activeTunnel{},
		onEvent: onChange,
	}
}

// StartForward binds 127.0.0.1:localPort (or an ephemeral port when localPort==0)
// and forwards incoming connections through client to remoteHost:remotePort.
func (m *TunnelManager) StartForward(
	serverID, serverName, serverEnv string,
	client *Client,
	localPort int,
	remoteHost string,
	remotePort int,
	serviceHint string,
) (TunnelInfo, error) {
	if client == nil {
		return TunnelInfo{}, fmt.Errorf("SSH connection is not active")
	}
	if remoteHost == "" {
		remoteHost = "127.0.0.1"
	}
	if remotePort <= 0 || remotePort > 65535 {
		return TunnelInfo{}, fmt.Errorf("invalid remote port %d", remotePort)
	}
	ln, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(localPort)))
	if err != nil {
		return TunnelInfo{}, fmt.Errorf("listen on 127.0.0.1:%d: %w", localPort, err)
	}
	actualPort := ln.Addr().(*net.TCPAddr).Port
	remoteAddr := net.JoinHostPort(remoteHost, strconv.Itoa(remotePort))

	return m.registerTunnel(ln, TunnelInfo{
		ServerID:    serverID,
		ServerName:  serverName,
		ServerEnv:   serverEnv,
		LocalPort:   actualPort,
		RemoteHost:  remoteHost,
		RemotePort:  remotePort,
		ServiceHint: serviceHint,
		StartedAt:   time.Now(),
	}, func(ctx context.Context) (net.Conn, error) {
		return client.DialTCP(ctx, "tcp", remoteAddr)
	})
}

// StartUnixSocketForward binds 127.0.0.1:localPort (or an ephemeral port when 0)
// and forwards TCP traffic over the SSH connection to a remote Unix socket such
// as /var/run/docker.sock.
func (m *TunnelManager) StartUnixSocketForward(
	serverID, serverName, serverEnv string,
	client *Client,
	localPort int,
	remoteSocket string,
	serviceHint string,
) (TunnelInfo, error) {
	if client == nil {
		return TunnelInfo{}, fmt.Errorf("SSH connection is not active")
	}
	if remoteSocket == "" {
		return TunnelInfo{}, fmt.Errorf("remote socket path is required")
	}
	ln, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(localPort)))
	if err != nil {
		return TunnelInfo{}, fmt.Errorf("listen on 127.0.0.1:%d: %w", localPort, err)
	}
	actualPort := ln.Addr().(*net.TCPAddr).Port
	return m.registerTunnel(ln, TunnelInfo{
		ServerID:     serverID,
		ServerName:   serverName,
		ServerEnv:    serverEnv,
		LocalPort:    actualPort,
		RemoteSocket: remoteSocket,
		ServiceHint:  serviceHint,
		StartedAt:    time.Now(),
	}, func(ctx context.Context) (net.Conn, error) {
		return client.DialUnix(ctx, remoteSocket)
	})
}

func (m *TunnelManager) registerTunnel(
	ln net.Listener,
	info TunnelInfo,
	dialRemote func(context.Context) (net.Conn, error),
) (TunnelInfo, error) {
	ctx, cancel := context.WithCancel(context.Background())

	m.mu.Lock()
	m.nextID++
	info.ID = fmt.Sprintf("ssh-tun-%d", m.nextID)
	t := &activeTunnel{
		info:     info,
		listener: ln,
		cancel:   cancel,
	}
	m.tunnels[info.ID] = t
	cb := m.onEvent
	m.mu.Unlock()

	go m.acceptLoop(ctx, info.ID, ln, dialRemote)
	if cb != nil {
		cb()
	}
	return info, nil
}

func (m *TunnelManager) acceptLoop(ctx context.Context, id string, ln net.Listener, dialRemote func(context.Context) (net.Conn, error)) {
	defer func() {
		_ = ln.Close()
		m.mu.Lock()
		_, existed := m.tunnels[id]
		delete(m.tunnels, id)
		cb := m.onEvent
		m.mu.Unlock()
		if existed && cb != nil {
			cb()
		}
	}()
	for {
		localConn, err := ln.Accept()
		if err != nil {
			return
		}
		go func(lc net.Conn) {
			defer func() { _ = lc.Close() }()
			dialCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
			remoteConn, derr := dialRemote(dialCtx)
			cancel()
			if derr != nil {
				return
			}
			defer func() { _ = remoteConn.Close() }()
			proxyBidirectional(ctx, lc, remoteConn)
		}(localConn)
	}
}

func proxyBidirectional(ctx context.Context, a, b io.ReadWriter) {
	done := make(chan struct{}, 2)
	go func() {
		_, _ = io.Copy(a, b)
		done <- struct{}{}
	}()
	go func() {
		_, _ = io.Copy(b, a)
		done <- struct{}{}
	}()
	select {
	case <-ctx.Done():
	case <-done:
	}
}

// List returns all currently active SSH tunnels sorted by start time.
func (m *TunnelManager) List() []TunnelInfo {
	m.mu.Lock()
	out := make([]TunnelInfo, 0, len(m.tunnels))
	for _, t := range m.tunnels {
		out = append(out, t.info)
	}
	m.mu.Unlock()
	slices.SortFunc(out, func(a, b TunnelInfo) int {
		if a.StartedAt.Before(b.StartedAt) {
			return -1
		}
		if a.StartedAt.After(b.StartedAt) {
			return 1
		}
		return 0
	})
	return out
}

// HasActiveForServer reports whether serverID has any pinned active tunnels.
func (m *TunnelManager) HasActiveForServer(serverID string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, t := range m.tunnels {
		if t.info.ServerID == serverID {
			return true
		}
	}
	return false
}

// Stop closes the tunnel with id.
func (m *TunnelManager) Stop(id string) {
	m.mu.Lock()
	t, ok := m.tunnels[id]
	if ok {
		delete(m.tunnels, id)
	}
	cb := m.onEvent
	m.mu.Unlock()
	if ok {
		t.cancel()
		_ = t.listener.Close()
		if t.onStop != nil {
			t.onStop()
		}
		if cb != nil {
			cb()
		}
	}
}

// StopServer closes all active tunnels belonging to serverID.
func (m *TunnelManager) StopServer(serverID string) {
	m.mu.Lock()
	var list []*activeTunnel
	for id, t := range m.tunnels {
		if t.info.ServerID == serverID {
			list = append(list, t)
			delete(m.tunnels, id)
		}
	}
	cb := m.onEvent
	m.mu.Unlock()
	for _, t := range list {
		t.cancel()
		_ = t.listener.Close()
	}
	if len(list) > 0 && cb != nil {
		cb()
	}
}

// CloseAll terminates every active tunnel (called on Hearth shutdown).
func (m *TunnelManager) CloseAll() {
	m.mu.Lock()
	list := make([]*activeTunnel, 0, len(m.tunnels))
	for id, t := range m.tunnels {
		list = append(list, t)
		delete(m.tunnels, id)
	}
	m.mu.Unlock()
	for _, t := range list {
		t.cancel()
		_ = t.listener.Close()
	}
}
