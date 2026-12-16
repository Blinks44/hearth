package localproxy

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
)

// Config controls how Server binds loopback listeners.
type Config struct {
	// HTTPPort is the loopback HTTP port to bind. Negative disables HTTP; 0 uses DefaultHTTPPort.
	// Set EphemeralPorts=true in tests to let the OS pick free ports.
	HTTPPort int
	// HTTPSPort is the loopback HTTPS port to bind. 0 uses DefaultHTTPSPort unless EphemeralPorts=true.
	HTTPSPort      int
	EphemeralPorts bool
	// DisplayStandard indicates user-facing URLs should omit the port (e.g. when macOS pf
	// forwards 80/443 to 18080/18443, or when listening directly on 80/443).
	DisplayStandard bool
	// EnableDNS starts the loopback UDP responder for *.test.
	EnableDNS bool
	// DNSPort is the loopback UDP port for *.test. 0 uses DefaultDNSPort unless EphemeralPorts=true.
	DNSPort int
	// TLSConfig provides certificates for HTTPS via GetCertificate. Required to serve HTTPS.
	TLSConfig *tls.Config
}

// Status describes the live runtime state of Server.
type Status struct {
	Running         bool
	HTTPAddr        string
	HTTPSAddr       string
	HTTPPort        int
	HTTPSPort       int
	DisplayStandard bool
	DNSRunning      bool
	DNSAddr         string
	RouteCount      int
	Error           string
}

type activeListener struct {
	ln  net.Listener
	srv *http.Server
}

// Server is Hearth's embedded loopback-only HTTP/HTTPS reverse proxy.
// It runs zero listeners and zero goroutines when no routes are configured.
type Server struct {
	mu        sync.RWMutex
	routes    map[string]Route
	cfg       Config
	status    Status
	listeners []activeListener
	dns       *testDNS
	transport *http.Transport
	serveWG   sync.WaitGroup
	tap       *TrafficBuffer
}

// SetTrafficTap attaches an optional in-memory TrafficBuffer. When tap is nil
// or disabled, serveHTTP incurs zero capture overhead.
func (s *Server) SetTrafficTap(tap *TrafficBuffer) {
	s.mu.Lock()
	s.tap = tap
	s.mu.Unlock()
}

// NewServer constructs an idle Server. Call Reconcile to start/update routes.
func NewServer() *Server {
	return &Server{
		routes: map[string]Route{},
		transport: &http.Transport{
			Proxy: nil,
			DialContext: (&net.Dialer{
				Timeout:   5 * time.Second,
				KeepAlive: 30 * time.Second,
			}).DialContext,
			ForceAttemptHTTP2:     false,
			MaxIdleConns:          64,
			IdleConnTimeout:       60 * time.Second,
			ExpectContinueTimeout: 1 * time.Second,
		},
	}
}

// Status returns a snapshot of the server's runtime state.
func (s *Server) Status() Status {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.status
}

// Reconcile updates the routing table and starts, restarts, or stops listeners as needed.
// Passing an empty route list stops all listeners immediately (zero idle footprint).
func (s *Server) Reconcile(cfg Config, routes []Route) Status {
	norm := make(map[string]Route, len(routes))
	for _, r := range routes {
		r.Slug = Slugify(r.Slug)
		r.Zone = NormalizeZone(r.Zone)
		norm[r.Host()] = r
	}

	if !cfg.EphemeralPorts {
		if cfg.HTTPPort == 0 {
			cfg.HTTPPort = DefaultHTTPPort
		}
		if cfg.HTTPSPort == 0 {
			cfg.HTTPSPort = DefaultHTTPSPort
		}
		if cfg.DNSPort == 0 {
			cfg.DNSPort = DefaultDNSPort
		}
	}

	s.mu.Lock()
	s.routes = norm

	if len(norm) == 0 {
		s.stopLocked()
		s.cfg = cfg
		s.status = Status{
			HTTPPort:        cfg.HTTPPort,
			HTTPSPort:       cfg.HTTPSPort,
			DisplayStandard: cfg.DisplayStandard,
		}
		st := s.status
		s.mu.Unlock()
		return st
	}

	sameListeners := s.status.Running &&
		s.cfg.HTTPPort == cfg.HTTPPort &&
		s.cfg.HTTPSPort == cfg.HTTPSPort &&
		s.cfg.EphemeralPorts == cfg.EphemeralPorts &&
		s.cfg.EnableDNS == cfg.EnableDNS &&
		s.cfg.DNSPort == cfg.DNSPort &&
		(s.cfg.TLSConfig != nil) == (cfg.TLSConfig != nil)

	if sameListeners {
		s.cfg.DisplayStandard = cfg.DisplayStandard
		s.status.DisplayStandard = cfg.DisplayStandard
		s.status.RouteCount = len(norm)
		st := s.status
		s.mu.Unlock()
		return st
	}

	s.stopLocked()
	s.cfg = cfg
	st := s.startLocked(cfg, len(norm))
	s.status = st
	s.mu.Unlock()
	return st
}

// Close shuts down all listeners and waits briefly for active connections to drain.
func (s *Server) Close(ctx context.Context) error {
	s.mu.Lock()
	listeners := s.listeners
	dns := s.dns
	s.listeners = nil
	s.dns = nil
	s.status.Running = false
	s.status.DNSRunning = false
	s.mu.Unlock()

	if dns != nil {
		dns.Close()
	}
	var firstErr error
	for _, al := range listeners {
		if err := al.srv.Shutdown(ctx); err != nil && !errors.Is(err, http.ErrServerClosed) && firstErr == nil {
			firstErr = err
		}
	}
	s.serveWG.Wait()
	s.transport.CloseIdleConnections()
	return firstErr
}

func (s *Server) stopLocked() {
	if s.dns != nil {
		s.dns.Close()
		s.dns = nil
	}
	if len(s.listeners) > 0 {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		for _, al := range s.listeners {
			_ = al.srv.Shutdown(ctx)
		}
		cancel()
		s.listeners = nil
		s.serveWG.Wait()
	}
}

func (s *Server) startLocked(cfg Config, routeCount int) Status {
	st := Status{
		HTTPPort:        cfg.HTTPPort,
		HTTPSPort:       cfg.HTTPSPort,
		DisplayStandard: cfg.DisplayStandard,
		RouteCount:      routeCount,
	}

	handler := http.HandlerFunc(s.serveHTTP)

	var started []activeListener
	cleanup := func() {
		for _, al := range started {
			_ = al.ln.Close()
		}
		if s.dns != nil {
			s.dns.Close()
			s.dns = nil
		}
	}

	// HTTP listener (loopback only).
	if cfg.HTTPPort >= 0 {
		ln4, err := net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", cfg.HTTPPort))
		if err != nil {
			st.Error = fmt.Sprintf("HTTP port %d unavailable: %v", cfg.HTTPPort, err)
			return st
		}
		st.HTTPAddr = ln4.Addr().String()
		if ta, ok := ln4.Addr().(*net.TCPAddr); ok {
			st.HTTPPort = ta.Port
		}
		started = append(started, activeListener{ln: ln4, srv: newHTTPServer(handler, nil)})

		// Best-effort IPv6 loopback listener so ::1 connections do not wait for Happy Eyeballs fallback.
		if !cfg.EphemeralPorts && st.HTTPPort > 0 {
			if ln6, err := net.Listen("tcp6", fmt.Sprintf("[::1]:%d", st.HTTPPort)); err == nil {
				started = append(started, activeListener{ln: ln6, srv: newHTTPServer(handler, nil)})
			}
		}
	}

	// HTTPS listener (loopback only).
	if cfg.TLSConfig != nil && cfg.HTTPSPort >= 0 {
		tlsCfg := cfg.TLSConfig.Clone()
		ln4, err := net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", cfg.HTTPSPort))
		if err != nil {
			cleanup()
			st.Error = fmt.Sprintf("HTTPS port %d unavailable: %v", cfg.HTTPSPort, err)
			return st
		}
		st.HTTPSAddr = ln4.Addr().String()
		if ta, ok := ln4.Addr().(*net.TCPAddr); ok {
			st.HTTPSPort = ta.Port
		}
		started = append(started, activeListener{
			ln:  tls.NewListener(ln4, tlsCfg),
			srv: newHTTPServer(handler, tlsCfg),
		})

		if !cfg.EphemeralPorts && st.HTTPSPort > 0 {
			if ln6, err := net.Listen("tcp6", fmt.Sprintf("[::1]:%d", st.HTTPSPort)); err == nil {
				started = append(started, activeListener{
					ln:  tls.NewListener(ln6, tlsCfg),
					srv: newHTTPServer(handler, tlsCfg),
				})
			}
		}
	}

	// Optional loopback UDP DNS for *.test.
	if cfg.EnableDNS {
		dnsPort := cfg.DNSPort
		if cfg.EphemeralPorts {
			dnsPort = 0
		}
		dns, err := startTestDNS(dnsPort)
		if err != nil {
			cleanup()
			st.Error = fmt.Sprintf("DNS port %d unavailable: %v", cfg.DNSPort, err)
			return st
		}
		s.dns = dns
		st.DNSRunning = true
		st.DNSAddr = dns.Addr()
	}

	s.listeners = started
	for _, al := range started {
		s.serveWG.Add(1)
		go func(al activeListener) {
			defer s.serveWG.Done()
			_ = al.srv.Serve(al.ln)
		}(al)
	}
	st.Running = true
	return st
}

func newHTTPServer(h http.Handler, tlsCfg *tls.Config) *http.Server {
	return &http.Server{
		Handler:           h,
		TLSConfig:         tlsCfg,
		ReadHeaderTimeout: 10 * time.Second,
	}
}

func (s *Server) lookup(rawHost string) (Route, bool) {
	h := stripHostPort(rawHost)
	s.mu.RLock()
	defer s.mu.RUnlock()
	r, ok := s.routes[h]
	return r, ok
}

func (s *Server) activeHosts() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	hosts := make([]string, 0, len(s.routes))
	for h := range s.routes {
		hosts = append(hosts, h)
	}
	slices.Sort(hosts)
	return hosts
}

func (s *Server) serveHTTP(w http.ResponseWriter, r *http.Request) {
	route, ok := s.lookup(r.Host)
	if !ok {
		writeUnknownHostPage(w, stripHostPort(r.Host), s.activeHosts())
		return
	}
	if route.TargetPort <= 0 {
		writeStoppedTargetPage(w, route, nil)
		return
	}

	target := &url.URL{
		Scheme: "http",
		Host:   fmt.Sprintf("127.0.0.1:%d", route.TargetPort),
	}

	s.mu.RLock()
	tap := s.tap
	s.mu.RUnlock()

	capturing := tap != nil && tap.Enabled()
	var (
		start       time.Time
		reqBodyCopy []byte
		reqTrunc    bool
		reqHeaders  http.Header
		respBody    []byte
		respTrunc   bool
		respHeaders http.Header
		statusCode  int
	)
	if capturing {
		start = time.Now()
		reqHeaders = r.Header.Clone()
		maxCap := tap.MaxBodyBytes()
		if r.Body != nil {
			raw, rerr := io.ReadAll(io.LimitReader(r.Body, int64(maxCap)+1))
			if rerr == nil && len(raw) > 0 {
				if len(raw) > maxCap {
					reqBodyCopy = append([]byte(nil), raw[:maxCap]...)
					reqTrunc = true
					r.Body = io.NopCloser(io.MultiReader(bytes.NewReader(raw), r.Body))
				} else {
					reqBodyCopy = raw
					r.Body = io.NopCloser(bytes.NewReader(raw))
				}
			}
		}
	}

	proxy := &httputil.ReverseProxy{
		Transport:     s.transport,
		FlushInterval: -1, // immediate flushing for SSE and streaming dev endpoints
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(target)
			pr.SetXForwarded()
			// Ensure X-Forwarded-Proto reflects the client-facing TLS state accurately.
			if pr.In.TLS != nil {
				pr.Out.Header.Set("X-Forwarded-Proto", "https")
			} else {
				pr.Out.Header.Set("X-Forwarded-Proto", "http")
			}
		},
		ModifyResponse: func(resp *http.Response) error {
			if !capturing {
				return nil
			}
			statusCode = resp.StatusCode
			respHeaders = resp.Header.Clone()
			// Avoid buffering SSE streams; record headers and status immediately.
			if strings.Contains(strings.ToLower(resp.Header.Get("Content-Type")), "text/event-stream") {
				return nil
			}
			maxCap := tap.MaxBodyBytes()
			raw, rerr := io.ReadAll(io.LimitReader(resp.Body, int64(maxCap)+1))
			if rerr == nil {
				if len(raw) > maxCap {
					respBody = append([]byte(nil), raw[:maxCap]...)
					respTrunc = true
					resp.Body = io.NopCloser(io.MultiReader(bytes.NewReader(raw), resp.Body))
				} else {
					respBody = raw
					resp.Body = io.NopCloser(bytes.NewReader(raw))
				}
			}
			return nil
		},
		ErrorHandler: func(rw http.ResponseWriter, req *http.Request, err error) {
			if errors.Is(err, context.Canceled) {
				return
			}
			if capturing {
				statusCode = http.StatusBadGateway
			}
			writeStoppedTargetPage(rw, route, err)
		},
	}
	proxy.ServeHTTP(w, r)

	if capturing {
		scheme := "http"
		if r.TLS != nil {
			scheme = "https"
		}
		tap.Record(TrafficRecord{
			Timestamp:       start,
			Source:          detectTrafficSource(r),
			Method:          r.Method,
			Scheme:          scheme,
			Host:            r.Host,
			Path:            r.URL.Path,
			Query:           r.URL.RawQuery,
			TargetAddr:      target.Host,
			StatusCode:      statusCode,
			DurationMs:      time.Since(start).Milliseconds(),
			RequestHeaders:  reqHeaders,
			ResponseHeaders: respHeaders,
			RequestBody:     reqBodyCopy,
			ResponseBody:    respBody,
			ReqTruncated:    reqTrunc,
			RespTruncated:   respTrunc,
		})
	}
}

func stripHostPort(host string) string {
	host = strings.TrimSpace(host)
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	return strings.ToLower(strings.TrimSuffix(host, "."))
}

func writeStoppedTargetPage(w http.ResponseWriter, route Route, dialErr error) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusBadGateway)

	project := route.ProjectName
	if project == "" {
		project = route.Slug
	}
	detail := "No local server is currently listening for this domain."
	if route.TargetPort > 0 {
		detail = fmt.Sprintf("Nothing responded on 127.0.0.1:%d.", route.TargetPort)
	}
	if dialErr != nil && route.TargetPort > 0 {
		detail = fmt.Sprintf("Could not connect to 127.0.0.1:%d.", route.TargetPort)
	}

	_, _ = fmt.Fprintf(w, `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>%s - Server stopped · Hearth</title>
<style>
body{margin:0;background:#f8f9fb;color:#111827;font-family:-apple-system,BlinkMacSystemFont,"Segoe UI",Roboto,sans-serif;display:flex;align-items:center;justify-content:center;min-height:100vh;padding:24px;box-sizing:border-box}
.card{background:#fff;border:1px solid #e5e7eb;border-radius:12px;max-width:460px;width:100%%;padding:24px 28px;box-shadow:0 1px 3px rgba(0,0,0,.04)}
.badge{display:inline-block;font-size:12px;font-weight:600;color:#b45309;background:#fef3c7;border-radius:999px;padding:3px 10px;margin-bottom:12px}
h1{font-size:18px;margin:0 0 8px;font-weight:600}
p{font-size:14px;line-height:1.5;color:#4b5563;margin:0 0 12px}
code{font-family:ui-monospace,SFMono-Regular,Menlo,monospace;font-size:13px;background:#f3f4f6;padding:2px 6px;border-radius:4px;color:#111827}
.hint{font-size:13px;color:#6b7280;margin-top:16px;padding-top:12px;border-top:1px solid #f3f4f6}
</style>
</head>
<body>
<div class="card">
<div class="badge">502 · Target offline</div>
<h1>%s is not running</h1>
<p>%s</p>
<p>Domain: <code>%s</code></p>
<div class="hint">Start the dev server or Compose service for <strong>%s</strong> in Hearth, then reload this page.</div>
</div>
</body>
</html>`,
		html.EscapeString(route.Host()),
		html.EscapeString(project),
		html.EscapeString(detail),
		html.EscapeString(route.Host()),
		html.EscapeString(project),
	)
}

func writeUnknownHostPage(w http.ResponseWriter, host string, active []string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNotFound)

	var list strings.Builder
	for _, h := range active {
		list.WriteString("<li><code>")
		list.WriteString(html.EscapeString(h))
		list.WriteString("</code></li>")
	}
	listHTML := "<p>No local domains are currently enabled in Hearth.</p>"
	if list.Len() > 0 {
		listHTML = "<p>Active domains:</p><ul>" + list.String() + "</ul>"
	}

	_, _ = fmt.Fprintf(w, `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>%s - Unknown domain · Hearth</title>
<style>
body{margin:0;background:#f8f9fb;color:#111827;font-family:-apple-system,BlinkMacSystemFont,"Segoe UI",Roboto,sans-serif;display:flex;align-items:center;justify-content:center;min-height:100vh;padding:24px;box-sizing:border-box}
.card{background:#fff;border:1px solid #e5e7eb;border-radius:12px;max-width:460px;width:100%%;padding:24px 28px;box-shadow:0 1px 3px rgba(0,0,0,.04)}
.badge{display:inline-block;font-size:12px;font-weight:600;color:#4b5563;background:#f3f4f6;border-radius:999px;padding:3px 10px;margin-bottom:12px}
h1{font-size:18px;margin:0 0 8px;font-weight:600}
p{font-size:14px;line-height:1.5;color:#4b5563;margin:0 0 12px}
ul{margin:6px 0 0;padding-left:20px;color:#374151;font-size:13px}
li{margin:4px 0}
code{font-family:ui-monospace,SFMono-Regular,Menlo,monospace;font-size:13px;background:#f3f4f6;padding:2px 6px;border-radius:4px;color:#111827}
</style>
</head>
<body>
<div class="card">
<div class="badge">404 · Unknown local domain</div>
<h1>No route for <code>%s</code></h1>
%s
</div>
</body>
</html>`,
		html.EscapeString(host),
		html.EscapeString(host),
		listHTML,
	)
}
