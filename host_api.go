package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"

	"github.com/Blinks44/hearth/internal/apiclient"
	"github.com/Blinks44/hearth/internal/localproxy"
	"github.com/Blinks44/hearth/internal/localtls"
	"github.com/Blinks44/hearth/internal/ops"
	"github.com/Blinks44/hearth/internal/proposals"
	"github.com/Blinks44/hearth/internal/store"
	"github.com/Blinks44/hearth/locales"
)

type apiHostManager struct {
	runner       *apiclient.Runner
	trafficTap   *localproxy.TrafficBuffer
	forwardProxy *localproxy.ForwardProxy

	mu      sync.Mutex
	cancels map[string]context.CancelFunc
	wsConns map[string]*apiclient.WSClient
}

func newAPIHostManager() *apiHostManager {
	return &apiHostManager{
		runner:       apiclient.NewRunner(),
		trafficTap:   localproxy.NewTrafficBuffer(localproxy.DefaultTrafficCapacity, localproxy.DefaultTrafficMaxBody),
		forwardProxy: localproxy.NewForwardProxy(),
		cancels:      map[string]context.CancelFunc{},
		wsConns:      map[string]*apiclient.WSClient{},
	}
}

func (m *apiHostManager) setCancel(tabID string, cancel context.CancelFunc) {
	m.mu.Lock()
	prev := m.cancels[tabID]
	m.cancels[tabID] = cancel
	m.mu.Unlock()
	if prev != nil {
		prev()
	}
}

func (m *apiHostManager) cancelTab(tabID string) {
	m.mu.Lock()
	prev := m.cancels[tabID]
	delete(m.cancels, tabID)
	m.mu.Unlock()
	if prev != nil {
		prev()
	}
}

func (m *apiHostManager) setWS(tabID string, c *apiclient.WSClient) {
	m.mu.Lock()
	prev := m.wsConns[tabID]
	m.wsConns[tabID] = c
	m.mu.Unlock()
	if prev != nil {
		_ = prev.Close()
	}
}

func (m *apiHostManager) getWS(tabID string) *apiclient.WSClient {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.wsConns[tabID]
}

func (m *apiHostManager) closeWS(tabID string) {
	m.mu.Lock()
	prev := m.wsConns[tabID]
	delete(m.wsConns, tabID)
	m.mu.Unlock()
	if prev != nil {
		_ = prev.Close()
	}
}

func (m *apiHostManager) closeAll() {
	m.mu.Lock()
	cancels := m.cancels
	wsConns := m.wsConns
	m.cancels = map[string]context.CancelFunc{}
	m.wsConns = map[string]*apiclient.WSClient{}
	m.mu.Unlock()

	for _, c := range cancels {
		c()
	}
	for _, w := range wsConns {
		_ = w.Close()
	}
	m.trafficTap.SetEnabled(false)
	m.forwardProxy.Stop()
}

func (h *appHost) wireAPIClient() {
	a := h.app
	if h.apiMgr == nil {
		h.apiMgr = newAPIHostManager()
	}
	mgr := h.apiMgr

	// Attach optional traffic tap to localproxy (disabled by default -> zero overhead).
	if h.localProxy != nil {
		h.localProxy.SetTrafficTap(mgr.trafficTap)
	}
	mgr.trafficTap.SetOnChange(func() {
		if h.closing.Load() || h.win == nil {
			return
		}
		snap := mgr.trafficTap.Snapshot(false)
		h.win.Update(func() {
			a.APITrafficRecords = snap
		})
	})

	loadExtraCA := func() []byte {
		if ca, err := localtls.Load(h.certsDir); err == nil && ca != nil {
			return ca.CertPEM
		}
		return nil
	}

	a.RunAPIRequest = func(tabID string, req apiclient.Request, opts apiclient.RunOptions, done func(*apiclient.Response, []apiclient.HistoryEntry, error)) {
		ctx, cancel := context.WithCancel(context.Background())
		mgr.setCancel(tabID, cancel)
		go func() {
			defer mgr.cancelTab(tabID)
			opts.ExtraCAPEM = loadExtraCA()
			resp, err := mgr.runner.Execute(ctx, req, opts)
			hist := mgr.runner.History()
			if h.closing.Load() || h.win == nil {
				return
			}
			h.win.Update(func() {
				done(resp, hist, err)
			})
		}()
	}

	a.CancelAPIRequest = func(tabID string) {
		mgr.cancelTab(tabID)
	}

	a.ConnectAPIWebSocket = func(tabID string, req apiclient.Request, opts apiclient.RunOptions, onMsg func(apiclient.StreamMessage), onClose func(error)) {
		ctx, cancel := context.WithCancel(context.Background())
		mgr.setCancel(tabID, cancel)
		go func() {
			opts.ExtraCAPEM = loadExtraCA()
			client, err := apiclient.ConnectWebSocket(ctx, req, opts, func(m apiclient.StreamMessage) {
				if h.closing.Load() || h.win == nil {
					return
				}
				h.win.Update(func() { onMsg(m) })
			}, func(closeErr error) {
				mgr.closeWS(tabID)
				if h.closing.Load() || h.win == nil {
					return
				}
				h.win.Update(func() { onClose(closeErr) })
			})
			if err != nil {
				if h.closing.Load() || h.win == nil {
					return
				}
				h.win.Update(func() { onClose(err) })
				return
			}
			mgr.setWS(tabID, client)
		}()
	}

	a.SendAPIWebSocket = func(tabID, payload string) error {
		c := mgr.getWS(tabID)
		if c == nil {
			return errors.New("WebSocket not connected")
		}
		return c.Send(payload)
	}

	a.CloseAPIWebSocket = func(tabID string) {
		mgr.cancelTab(tabID)
		mgr.closeWS(tabID)
	}

	a.StartAPISSE = func(tabID string, req apiclient.Request, opts apiclient.RunOptions, onMsg func(apiclient.StreamMessage), onDone func(error)) {
		ctx, cancel := context.WithCancel(context.Background())
		mgr.setCancel(tabID, cancel)
		go func() {
			defer mgr.cancelTab(tabID)
			opts.ExtraCAPEM = loadExtraCA()
			err := apiclient.StreamSSE(ctx, req, opts, func(m apiclient.StreamMessage) {
				if h.closing.Load() || h.win == nil {
					return
				}
				h.win.Update(func() { onMsg(m) })
			})
			if h.closing.Load() || h.win == nil {
				return
			}
			h.win.Update(func() { onDone(err) })
		}()
	}

	a.FetchAPIOAuth2Token = func(tokenURL, clientID, clientSecret, scope string, done func(string, error)) {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), apiclient.DefaultTimeout)
			defer cancel()
			tok, err := apiclient.FetchOAuth2Token(ctx, tokenURL, clientID, clientSecret, scope, loadExtraCA())
			if h.closing.Load() || h.win == nil {
				return
			}
			h.win.Update(func() {
				if err != nil {
					done("", err)
					return
				}
				done(tok.AccessToken, nil)
			})
		}()
	}

	a.ReadAPIFile = func(path string) ([]byte, error) {
		return os.ReadFile(path)
	}

	a.SaveAPIHTTPFile = func(title, path, after string, onDone func()) {
		plan, err := ops.SaveHTTPFilePlan(title, path, after)
		if err != nil {
			return
		}
		if onDone != nil {
			plan.Verify = func(context.Context) (string, error) {
				if h.win != nil && !h.closing.Load() {
					h.win.Update(onDone)
				}
				return "", nil
			}
		}
		a.Propose(plan)
	}

	a.SaveAPIResponseToFile = func(data []byte, suggestedName string) {
		go func() {
			dir, _ := mygo.App.Path(mygo.PathDocuments)
			name := strings.TrimSpace(suggestedName)
			if name == "" {
				name = "response.json"
			}
			name = strings.ReplaceAll(name, "/", "_")
			name = strings.ReplaceAll(name, " ", "_")
			if filepath.Ext(name) == "" {
				name += ".json"
			}
			path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
				Parent:            h.win,
				Title:             locales.ApiRespSaveFile(),
				DefaultPath:       filepath.Join(dir, name),
				CreateDirectories: true,
			})
			if err == nil && path != "" {
				_ = os.WriteFile(path, data, 0o644)
			}
		}()
	}

	a.PickAPIImportFile = func(done func(string, error)) {
		go func() {
			paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
				Parent: h.win,
				Title:  locales.ApiImportDialogTitle(),
				Filters: []mygo.FileFilter{{
					Name:       "API Specs",
					Extensions: []string{"yaml", "yml", "json", "http", "rest"},
				}},
			})
			if err != nil || len(paths) == 0 {
				h.win.Update(func() { done("", err) })
				return
			}
			raw, rerr := os.ReadFile(paths[0])
			h.win.Update(func() { done(string(raw), rerr) })
		}()
	}

	a.GetAPISecret = func(envID, varName string, remember bool) (string, bool) {
		if h.secrets == nil {
			return "", false
		}
		key := store.APISecretKey(envID, varName)
		if key == "" {
			return "", false
		}
		var val string
		var err error
		if remember {
			val, err = h.secrets.Get(key)
		} else {
			val, err = h.secrets.GetSession(key)
		}
		return val, err == nil
	}

	a.SetAPISecret = func(envID, varName, value string, remember bool) error {
		if h.secrets == nil {
			return errors.New("secret store unavailable")
		}
		key := store.APISecretKey(envID, varName)
		_, err := h.secrets.Set(key, value, remember)
		return err
	}

	a.DeleteAPISecret = func(envID, varName string) error {
		if h.secrets == nil {
			return nil
		}
		return h.secrets.Delete(store.APISecretKey(envID, varName))
	}

	a.SetAPITrafficRecording = func(on bool) {
		mgr.trafficTap.SetEnabled(on)
	}

	a.ClearAPITraffic = func() {
		mgr.trafficTap.Clear()
	}

	a.ToggleAPIForwardProxy = func(enable bool, port int, allowlist []string) {
		go func() {
			var st localproxy.ForwardProxyStatus
			if !enable {
				st = mgr.forwardProxy.Stop()
			} else {
				mgr.trafficTap.SetEnabled(true)
				ca, _ := localtls.LoadOrCreate(h.certsDir)
				st = mgr.forwardProxy.Start(localproxy.ForwardProxyConfig{
					Port:      port,
					Allowlist: allowlist,
					CA:        ca,
					Tap:       mgr.trafficTap,
				})
			}
			if h.closing.Load() || h.win == nil {
				return
			}
			h.win.Update(func() {
				a.APIForwardProxyStatus = st
			})
		}()
	}

	a.APIForwardProxyEnvSnippet = func() string {
		certPath, _ := localtls.CAPaths(h.certsDir)
		if _, err := os.Stat(certPath); err != nil {
			certPath = ""
		}
		return mgr.forwardProxy.EnvSnippet(certPath)
	}

	a.ReplayAPITraffic = func(rec localproxy.TrafficRecord) {
		go func() {
			targetURL := rec.URL()
			if rec.TargetAddr != "" {
				targetURL = "http://" + rec.TargetAddr + rec.Path
				if rec.Query != "" {
					targetURL += "?" + rec.Query
				}
			}
			headers := make([]store.APIKeyValue, 0, len(rec.RequestHeaders))
			for k, vals := range rec.RequestHeaders {
				if strings.EqualFold(k, "Content-Length") || strings.EqualFold(k, "Host") {
					continue
				}
				headers = append(headers, store.APIKeyValue{Key: k, Value: strings.Join(vals, ", "), Enabled: true})
			}
			req := apiclient.Request{
				Method:   rec.Method,
				URL:      targetURL,
				Headers:  headers,
				BodyType: apiclient.BodyText,
				Body:     string(rec.RequestBody),
			}
			ctx, cancel := context.WithTimeout(context.Background(), apiclient.DefaultTimeout)
			defer cancel()
			resp, err := mgr.runner.Execute(ctx, req, apiclient.RunOptions{ExtraCAPEM: loadExtraCA()})
			// Record replayed exchange in the inspector buffer if enabled.
			if mgr.trafficTap.Enabled() {
				outRec := localproxy.TrafficRecord{
					Timestamp:      time.Now(),
					Source:         localproxy.TrafficSourceLocalProxy,
					Method:         rec.Method,
					Scheme:         "http",
					Host:           cmp.Or(rec.TargetAddr, rec.Host),
					Path:           rec.Path,
					Query:          rec.Query,
					RequestHeaders: rec.RequestHeaders.Clone(),
					RequestBody:    rec.RequestBody,
				}
				if err != nil {
					outRec.Error = err.Error()
				} else if resp != nil {
					outRec.StatusCode = resp.StatusCode
					outRec.DurationMs = resp.Timings.Total.Milliseconds()
					outRec.ResponseHeaders = resp.Headers.Clone()
					outRec.ResponseBody = resp.Body
				}
				mgr.trafficTap.Record(outRec)
			}
		}()
	}
}

func (h *appHost) mcpGetRecentHTTPTraffic(_ context.Context, req proposals.HTTPTrafficRequest) (proposals.HTTPTrafficResult, error) {
	caps := h.currentMCPCapabilities()
	if !caps.Enabled || !caps.RuntimeLogs {
		h.publishMCPActivity(proposals.MCPActivityEntry{
			Client:  req.Client,
			Tool:    "get_recent_http_traffic",
			Target:  cmp.Or(req.Host, "inspector"),
			Status:  "denied",
			Summary: "runtime logs capability disabled",
		})
		return proposals.HTTPTrafficResult{}, errors.New("runtime logs MCP capability is disabled in Hearth -> MCP")
	}
	if h.apiMgr == nil || h.apiMgr.trafficTap == nil {
		return proposals.HTTPTrafficResult{Recording: false, Entries: []proposals.HTTPTrafficEntry{}}, nil
	}
	limit := req.Limit
	if limit <= 0 {
		limit = 20
	}
	if limit > 50 {
		limit = 50
	}
	// Always snapshot with redacted=true so Authorization, Cookie, Set-Cookie, and API keys never leave Hearth.
	all := h.apiMgr.trafficTap.Snapshot(true)
	hostFlt := strings.ToLower(strings.TrimSpace(req.Host))
	methodFlt := strings.ToUpper(strings.TrimSpace(req.Method))
	srcFlt := strings.ToLower(strings.TrimSpace(req.Source))

	entries := make([]proposals.HTTPTrafficEntry, 0, min(limit, len(all)))
	for _, r := range all {
		if len(entries) >= limit {
			break
		}
		if hostFlt != "" && !strings.Contains(strings.ToLower(r.Host), hostFlt) {
			continue
		}
		if methodFlt != "" && !strings.EqualFold(r.Method, methodFlt) {
			continue
		}
		if srcFlt != "" && !strings.EqualFold(r.Source, srcFlt) {
			continue
		}
		if req.StatusMin > 0 && r.StatusCode < req.StatusMin {
			continue
		}
		entries = append(entries, proposals.HTTPTrafficEntry{
			ID:              r.ID,
			Timestamp:       r.Timestamp.Format(time.RFC3339),
			Source:          r.Source,
			Method:          r.Method,
			URL:             r.URL(),
			StatusCode:      r.StatusCode,
			DurationMs:      r.DurationMs,
			RequestHeaders:  map[string][]string(r.RequestHeaders),
			ResponseHeaders: map[string][]string(r.ResponseHeaders),
			RequestBody:     string(r.RequestBody),
			ResponseBody:    string(r.ResponseBody),
			Error:           r.Error,
		})
	}
	h.publishMCPActivity(proposals.MCPActivityEntry{
		Client:  req.Client,
		Tool:    "get_recent_http_traffic",
		Target:  cmp.Or(req.Host, "inspector"),
		Status:  "ok",
		Summary: fmt.Sprintf("%d entries", len(entries)),
	})
	return proposals.HTTPTrafficResult{
		Recording: h.apiMgr.trafficTap.Enabled(),
		Entries:   entries,
	}, nil
}
