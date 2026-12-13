// Package tunnel manages temporary public preview tunnels (cloudflared, ngrok,
// tailscale funnel) via internal/run with guaranteed process-group cleanup.
package tunnel

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/sysenv"
)

// Provider identifies a supported public tunnel CLI.
type Provider string

const (
	ProviderCloudflared Provider = "cloudflared"
	ProviderNgrok       Provider = "ngrok"
	ProviderTailscale   Provider = "tailscale"
)

// AllProviders lists supported tunnel providers in UI display order.
var AllProviders = []Provider{
	ProviderCloudflared,
	ProviderNgrok,
	ProviderTailscale,
}

// ProviderInfo describes whether a tunnel CLI is installed on the machine.
type ProviderInfo struct {
	ID        Provider
	Binary    string
	Installed bool
}

// State describes the lifecycle of an active tunnel.
type State string

const (
	StateStarting State = "starting"
	StateRunning  State = "running"
	StateError    State = "error"
)

// Tunnel describes one managed public preview tunnel.
type Tunnel struct {
	ID          string
	Provider    Provider
	LocalPort   int
	ProjectPath string
	ProjectName string
	TargetLabel string
	PublicURL   string
	State       State
	Error       string
	StartedAt   time.Time
}

// StartRequest specifies which local port and provider to expose publicly.
type StartRequest struct {
	Provider    Provider
	Binary      string
	Env         []string
	LocalPort   int
	ProjectPath string
	ProjectName string
	TargetLabel string
}

// DetectProviders checks PATH (read-only) for supported tunnel CLIs.
func DetectProviders(env sysenv.Env) []ProviderInfo {
	out := make([]ProviderInfo, 0, len(AllProviders))
	for _, id := range AllProviders {
		bin := findProviderBinary(id, env)
		out = append(out, ProviderInfo{
			ID:        id,
			Binary:    bin,
			Installed: bin != "",
		})
	}
	return out
}

func findProviderBinary(id Provider, env sysenv.Env) string {
	if hits := sysenv.LookPathAll(string(id), env); len(hits) > 0 {
		return hits[0]
	}
	if id == ProviderTailscale {
		return extraTailscaleBinary()
	}
	return ""
}

// TunnelID returns the canonical manager key for a local port.
func TunnelID(port int) string {
	return fmt.Sprintf("port:%d", port)
}

// LinesFunc matches run.CombinedLines and can be replaced in tests.
type LinesFunc func(ctx context.Context, c run.Cmd, line func(string)) error

type managedTunnel struct {
	info     Tunnel
	cancel   context.CancelFunc
	stopping bool
}

// Manager tracks active public preview tunnels and ensures every spawned
// process group is terminated on Stop or shutdown.
type Manager struct {
	mu          sync.Mutex
	active      map[string]*managedTunnel
	wg          sync.WaitGroup
	onChange    func()
	linesFn     LinesFunc
	ngrokAPIURL string
	httpClient  *http.Client
}

// NewManager creates a Manager. onChange is called outside the lock whenever
// tunnel state changes.
func NewManager(onChange func()) *Manager {
	return &Manager{
		active:      map[string]*managedTunnel{},
		onChange:    onChange,
		linesFn:     run.CombinedLines,
		ngrokAPIURL: "http://127.0.0.1:4040/api/tunnels",
		httpClient:  &http.Client{Timeout: 2 * time.Second},
	}
}

// Start launches a tunnel process for req.LocalPort. If a tunnel is already
// active on the same port, it is cancelled first.
func (m *Manager) Start(req StartRequest) error {
	if req.LocalPort <= 0 || req.LocalPort > 65535 {
		return fmt.Errorf("tunnel: invalid local port %d", req.LocalPort)
	}
	if strings.TrimSpace(req.Binary) == "" {
		return fmt.Errorf("tunnel: missing binary for provider %s", req.Provider)
	}
	argv, err := buildArgs(req.Provider, req.Binary, req.LocalPort)
	if err != nil {
		return err
	}

	id := TunnelID(req.LocalPort)
	ctx, cancel := context.WithCancel(context.Background())

	mt := &managedTunnel{
		info: Tunnel{
			ID:          id,
			Provider:    req.Provider,
			LocalPort:   req.LocalPort,
			ProjectPath: req.ProjectPath,
			ProjectName: req.ProjectName,
			TargetLabel: req.TargetLabel,
			State:       StateStarting,
			StartedAt:   time.Now(),
		},
		cancel: cancel,
	}

	m.mu.Lock()
	if prev, ok := m.active[id]; ok {
		prev.stopping = true
		prev.cancel()
	}
	m.active[id] = mt
	m.mu.Unlock()
	m.notify()

	m.wg.Add(1)
	go m.runTunnel(ctx, mt, argv, req.Env)
	return nil
}

// Stop terminates the tunnel with id (if present) and removes it from active state.
func (m *Manager) Stop(id string) {
	m.mu.Lock()
	mt, ok := m.active[id]
	if ok {
		mt.stopping = true
		delete(m.active, id)
	}
	m.mu.Unlock()
	if ok {
		mt.cancel()
		m.notify()
	}
}

// StopForProject terminates every active tunnel associated with projectPath.
func (m *Manager) StopForProject(projectPath string) {
	if projectPath == "" {
		return
	}
	var cancels []context.CancelFunc
	m.mu.Lock()
	for id, mt := range m.active {
		if mt.info.ProjectPath == projectPath {
			mt.stopping = true
			cancels = append(cancels, mt.cancel)
			delete(m.active, id)
		}
	}
	m.mu.Unlock()
	for _, cancel := range cancels {
		cancel()
	}
	if len(cancels) > 0 {
		m.notify()
	}
}

// StopForPort terminates any active tunnel targeting port.
func (m *Manager) StopForPort(port int) {
	if port <= 0 {
		return
	}
	m.Stop(TunnelID(port))
}

// StopAll terminates all active tunnels and waits for their process groups to exit
// until ctx expires.
func (m *Manager) StopAll(ctx context.Context) {
	var cancels []context.CancelFunc
	m.mu.Lock()
	for id, mt := range m.active {
		mt.stopping = true
		cancels = append(cancels, mt.cancel)
		delete(m.active, id)
	}
	m.mu.Unlock()
	for _, cancel := range cancels {
		cancel()
	}
	if len(cancels) > 0 {
		m.notify()
	}

	done := make(chan struct{})
	go func() {
		m.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-ctx.Done():
	}
}

// Snapshot returns a stable copy of all currently tracked tunnels sorted by port.
func (m *Manager) Snapshot() []Tunnel {
	m.mu.Lock()
	out := make([]Tunnel, 0, len(m.active))
	for _, mt := range m.active {
		out = append(out, mt.info)
	}
	m.mu.Unlock()
	slices.SortFunc(out, func(a, b Tunnel) int {
		if c := cmp.Compare(a.LocalPort, b.LocalPort); c != 0 {
			return c
		}
		return cmp.Compare(a.ID, b.ID)
	})
	return out
}

func (m *Manager) notify() {
	if m.onChange != nil {
		m.onChange()
	}
}

func (m *Manager) runTunnel(ctx context.Context, mt *managedTunnel, argv, env []string) {
	defer m.wg.Done()

	pollCtx, cancelPoll := context.WithCancel(ctx)
	defer cancelPoll()

	setURL := func(publicURL string) {
		if publicURL == "" {
			return
		}
		m.mu.Lock()
		changed := false
		if m.active[mt.info.ID] == mt && mt.info.PublicURL != publicURL {
			mt.info.PublicURL = publicURL
			mt.info.State = StateRunning
			mt.info.Error = ""
			changed = true
		}
		m.mu.Unlock()
		if changed {
			cancelPoll()
			m.notify()
		}
	}

	if mt.info.Provider == ProviderNgrok {
		go m.pollNgrokAPI(pollCtx, setURL)
	}

	var lastLine string
	cmd := run.Cmd{
		Args:      argv,
		Env:       env,
		KillGroup: true,
		Interrupt: true,
		StopGrace: 3 * time.Second,
	}

	err := m.linesFn(ctx, cmd, func(line string) {
		trimmed := strings.TrimSpace(line)
		if trimmed != "" {
			lastLine = trimmed
		}
		if u := parsePublicURL(mt.info.Provider, line); u != "" {
			setURL(u)
		}
	})

	cancelPoll()

	m.mu.Lock()
	if m.active[mt.info.ID] != mt {
		m.mu.Unlock()
		return
	}
	if mt.stopping || errors.Is(err, context.Canceled) {
		delete(m.active, mt.info.ID)
		m.mu.Unlock()
		m.notify()
		return
	}
	mt.info.State = StateError
	switch {
	case err != nil && lastLine != "":
		mt.info.Error = truncateError(lastLine)
	case err != nil:
		mt.info.Error = truncateError(err.Error())
	case lastLine != "":
		mt.info.Error = truncateError(lastLine)
	default:
		mt.info.Error = "tunnel process exited unexpectedly"
	}
	m.mu.Unlock()
	m.notify()
}

func (m *Manager) pollNgrokAPI(ctx context.Context, onURL func(string)) {
	ticker := time.NewTicker(400 * time.Millisecond)
	defer ticker.Stop()
	deadline := time.NewTimer(15 * time.Second)
	defer deadline.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-deadline.C:
			return
		case <-ticker.C:
			if u := m.fetchNgrokURL(ctx); u != "" {
				onURL(u)
				return
			}
		}
	}
}

func (m *Manager) fetchNgrokURL(ctx context.Context) string {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, m.ngrokAPIURL, nil)
	if err != nil {
		return ""
	}
	resp, err := m.httpClient.Do(req)
	if err != nil {
		return ""
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return ""
	}
	var payload struct {
		Tunnels []struct {
			PublicURL string `json:"public_url"`
		} `json:"tunnels"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return ""
	}
	for _, t := range payload.Tunnels {
		if strings.HasPrefix(t.PublicURL, "https://") {
			return t.PublicURL
		}
	}
	if len(payload.Tunnels) > 0 {
		return payload.Tunnels[0].PublicURL
	}
	return ""
}

func buildArgs(provider Provider, binary string, port int) ([]string, error) {
	switch provider {
	case ProviderCloudflared:
		return []string{binary, "tunnel", "--no-autoupdate", "--url", fmt.Sprintf("http://127.0.0.1:%d", port)}, nil
	case ProviderNgrok:
		return []string{binary, "http", fmt.Sprintf("127.0.0.1:%d", port), "--log=stdout", "--log-format=logfmt"}, nil
	case ProviderTailscale:
		return []string{binary, "funnel", strconv.Itoa(port)}, nil
	default:
		return nil, fmt.Errorf("tunnel: unsupported provider %q", provider)
	}
}

var (
	reCloudflared = regexp.MustCompile(`https://[a-zA-Z0-9-]+\.trycloudflare\.com`)
	reNgrokLogfmt = regexp.MustCompile(`url=(https://[^\s"]+)`)
	reNgrokHost   = regexp.MustCompile(`https://[a-zA-Z0-9.-]+\.ngrok[a-z0-9-]*\.[a-z]+`)
	reTailscale   = regexp.MustCompile(`https://[a-zA-Z0-9.-]+\.ts\.net(?:/[^\s]*)?`)
)

func parsePublicURL(provider Provider, line string) string {
	switch provider {
	case ProviderCloudflared:
		return reCloudflared.FindString(line)
	case ProviderNgrok:
		if m := reNgrokLogfmt.FindStringSubmatch(line); len(m) == 2 {
			return m[1]
		}
		return reNgrokHost.FindString(line)
	case ProviderTailscale:
		return strings.TrimRight(reTailscale.FindString(line), ".,);")
	default:
		return ""
	}
}

func truncateError(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > 160 {
		return s[:157] + "..."
	}
	return s
}
