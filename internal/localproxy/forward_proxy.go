package localproxy

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Blinks44/hearth/internal/localtls"
)

// DefaultForwardProxyPort is the default loopback port for the opt-in HTTP(S) forward proxy.
const DefaultForwardProxyPort = 8888

// ForwardProxyConfig configures the opt-in loopback forward proxy.
type ForwardProxyConfig struct {
	Port      int // 0 uses DefaultForwardProxyPort (unless EphemeralPort is true)
	Ephemeral bool
	Allowlist []string       // host patterns to TLS-decrypt (e.g. "*.localhost", "api.stripe.com")
	CA        *localtls.CA   // optional Hearth Local Root CA for MITM on allowlisted hosts
	Tap       *TrafficBuffer // destination ring buffer
	// UpstreamTLSConfig overrides TLS verification for upstream HTTPS requests (tests only).
	UpstreamTLSConfig *tls.Config
}

// ForwardProxyStatus summarizes the live state of ForwardProxy.
type ForwardProxyStatus struct {
	Running   bool
	Addr      string
	Port      int
	Allowlist []string
	HasCA     bool
	Error     string
}

// ForwardProxy is an opt-in loopback-only HTTP/HTTPS forward proxy for
// debugging local backend, browser, and mobile simulator traffic.
// It runs zero listeners and zero goroutines until Start is explicitly called.
type ForwardProxy struct {
	mu      sync.RWMutex
	cfg     ForwardProxyConfig
	status  ForwardProxyStatus
	ln      net.Listener
	srv     *http.Server
	tr      *http.Transport
	serveWG sync.WaitGroup
}

// NewForwardProxy creates an idle ForwardProxy (zero listeners).
func NewForwardProxy() *ForwardProxy {
	return &ForwardProxy{}
}

// Status returns a snapshot of the proxy's runtime state.
func (p *ForwardProxy) Status() ForwardProxyStatus {
	p.mu.RLock()
	defer p.mu.RUnlock()
	st := p.status
	st.Allowlist = slices.Clone(p.status.Allowlist)
	return st
}

// Start binds 127.0.0.1:<port> and starts accepting proxy connections.
func (p *ForwardProxy) Start(cfg ForwardProxyConfig) ForwardProxyStatus {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.ln != nil {
		p.stopLocked()
	}

	port := cfg.Port
	if !cfg.Ephemeral && port <= 0 {
		port = DefaultForwardProxyPort
	}
	allowlist := normalizeAllowlist(cfg.Allowlist)
	if len(allowlist) == 0 {
		allowlist = []string{"*.localhost", "localhost"}
	}
	cfg.Allowlist = allowlist

	ln, err := net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		p.status = ForwardProxyStatus{
			Port:      port,
			Allowlist: allowlist,
			HasCA:     cfg.CA != nil,
			Error:     fmt.Sprintf("proxy port %d unavailable: %v", port, err),
		}
		return p.status
	}
	actualPort := port
	if ta, ok := ln.Addr().(*net.TCPAddr); ok {
		actualPort = ta.Port
	}

	tr := &http.Transport{
		Proxy: nil,
		DialContext: (&net.Dialer{
			Timeout:   15 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		TLSClientConfig:     cfg.UpstreamTLSConfig,
		ForceAttemptHTTP2:   false,
		MaxIdleConns:        32,
		IdleConnTimeout:     30 * time.Second,
		TLSHandshakeTimeout: 10 * time.Second,
	}

	p.cfg = cfg
	p.tr = tr
	p.ln = ln
	p.srv = &http.Server{
		Handler:           http.HandlerFunc(p.serve),
		ReadHeaderTimeout: 15 * time.Second,
	}
	p.status = ForwardProxyStatus{
		Running:   true,
		Addr:      ln.Addr().String(),
		Port:      actualPort,
		Allowlist: allowlist,
		HasCA:     cfg.CA != nil,
	}

	p.serveWG.Add(1)
	go func(srv *http.Server, l net.Listener) {
		defer p.serveWG.Done()
		_ = srv.Serve(l)
	}(p.srv, ln)

	return p.status
}

// Stop shuts down the forward proxy listener and returns to zero idle footprint.
func (p *ForwardProxy) Stop() ForwardProxyStatus {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.stopLocked()
	return p.status
}

func (p *ForwardProxy) stopLocked() {
	if p.srv != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_ = p.srv.Shutdown(ctx)
		cancel()
		p.srv = nil
	}
	if p.ln != nil {
		_ = p.ln.Close()
		p.ln = nil
	}
	p.serveWG.Wait()
	if p.tr != nil {
		p.tr.CloseIdleConnections()
		p.tr = nil
	}
	p.status.Running = false
	p.status.Addr = ""
	p.status.Error = ""
}

// EnvSnippet returns copyable environment variables to route local tools through this proxy.
func (p *ForwardProxy) EnvSnippet(caCertPath string) string {
	st := p.Status()
	addr := st.Addr
	if addr == "" {
		port := st.Port
		if port <= 0 {
			port = DefaultForwardProxyPort
		}
		addr = fmt.Sprintf("127.0.0.1:%d", port)
	}
	proxyURL := "http://" + addr
	lines := []string{
		"HTTP_PROXY=" + proxyURL,
		"HTTPS_PROXY=" + proxyURL,
	}
	if strings.TrimSpace(caCertPath) != "" {
		lines = append(lines, "NODE_EXTRA_CA_CERTS="+caCertPath, "SSL_CERT_FILE="+caCertPath)
	}
	return strings.Join(lines, " ")
}

func (p *ForwardProxy) isAllowlisted(host string) bool {
	p.mu.RLock()
	list := p.cfg.Allowlist
	p.mu.RUnlock()
	for _, pat := range list {
		if localtls.MatchHostPattern(pat, host) {
			return true
		}
	}
	return false
}

func (p *ForwardProxy) serve(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodConnect {
		p.handleConnect(w, r)
		return
	}
	p.handleHTTP(w, r, "http")
}

func (p *ForwardProxy) handleHTTP(w http.ResponseWriter, r *http.Request, scheme string) {
	start := time.Now()
	p.mu.RLock()
	tr := p.tr
	tap := p.cfg.Tap
	p.mu.RUnlock()
	if tr == nil {
		http.Error(w, "proxy stopped", http.StatusServiceUnavailable)
		return
	}

	outURL := *r.URL
	if outURL.Scheme == "" {
		outURL.Scheme = scheme
	}
	if outURL.Host == "" {
		outURL.Host = r.Host
	}

	var reqBodyCopy []byte
	var reqTrunc bool
	var bodyReader io.Reader = r.Body
	if r.Body != nil {
		maxCap := DefaultTrafficMaxBody
		if tap != nil {
			maxCap = tap.MaxBodyBytes()
		}
		raw, err := io.ReadAll(io.LimitReader(r.Body, int64(maxCap)+1))
		if err == nil && len(raw) > 0 {
			if len(raw) > maxCap {
				reqBodyCopy = append([]byte(nil), raw[:maxCap]...)
				reqTrunc = true
				bodyReader = io.MultiReader(bytes.NewReader(raw), r.Body)
			} else {
				reqBodyCopy = raw
				bodyReader = bytes.NewReader(raw)
			}
		}
	}

	outReq, err := http.NewRequestWithContext(r.Context(), r.Method, outURL.String(), bodyReader)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	copyHeaders(outReq.Header, r.Header)
	outReq.Header.Del("Proxy-Connection")
	outReq.Header.Del("Proxy-Authorization")

	resp, err := tr.RoundTrip(outReq)
	if err != nil {
		if tap != nil {
			tap.Record(TrafficRecord{
				Timestamp:      start,
				Source:         TrafficSourceForward,
				Method:         r.Method,
				Scheme:         outURL.Scheme,
				Host:           outURL.Host,
				Path:           outURL.Path,
				Query:          outURL.RawQuery,
				StatusCode:     http.StatusBadGateway,
				DurationMs:     time.Since(start).Milliseconds(),
				RequestHeaders: r.Header.Clone(),
				RequestBody:    reqBodyCopy,
				ReqTruncated:   reqTrunc,
				Error:          err.Error(),
			})
		}
		http.Error(w, "upstream error: "+err.Error(), http.StatusBadGateway)
		return
	}
	defer func() { _ = resp.Body.Close() }()

	copyHeaders(w.Header(), resp.Header)
	w.WriteHeader(resp.StatusCode)

	maxCap := DefaultTrafficMaxBody
	if tap != nil {
		maxCap = tap.MaxBodyBytes()
	}
	var respBuf bytes.Buffer
	var respTrunc bool
	buf := make([]byte, 16*1024)
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			_, _ = w.Write(buf[:n])
			if fl, ok := w.(http.Flusher); ok {
				fl.Flush()
			}
			if tap != nil && tap.Enabled() {
				rem := maxCap - respBuf.Len()
				if rem > 0 {
					take := min(n, rem)
					_, _ = respBuf.Write(buf[:take])
					if n > rem {
						respTrunc = true
					}
				} else {
					respTrunc = true
				}
			}
		}
		if rerr != nil {
			break
		}
	}

	if tap != nil && tap.Enabled() {
		tap.Record(TrafficRecord{
			Timestamp:       start,
			Source:          TrafficSourceForward,
			Method:          r.Method,
			Scheme:          outURL.Scheme,
			Host:            outURL.Host,
			Path:            outURL.Path,
			Query:           outURL.RawQuery,
			StatusCode:      resp.StatusCode,
			DurationMs:      time.Since(start).Milliseconds(),
			RequestHeaders:  r.Header.Clone(),
			ResponseHeaders: resp.Header.Clone(),
			RequestBody:     reqBodyCopy,
			ResponseBody:    respBuf.Bytes(),
			ReqTruncated:    reqTrunc,
			RespTruncated:   respTrunc,
		})
	}
}

func (p *ForwardProxy) handleConnect(w http.ResponseWriter, r *http.Request) {
	hijacker, ok := w.(http.Hijacker)
	if !ok {
		http.Error(w, "hijacking unsupported", http.StatusInternalServerError)
		return
	}

	targetAddr := r.Host
	if !strings.Contains(targetAddr, ":") {
		targetAddr += ":443"
	}
	host := localtls.NormalizeHost(targetAddr)

	p.mu.RLock()
	ca := p.cfg.CA
	p.mu.RUnlock()

	if ca != nil && p.isAllowlisted(host) {
		p.handleMITMConnect(hijacker, targetAddr, host, ca)
		return
	}

	// Pass-through TCP tunnel for non-allowlisted hosts (never decrypted).
	upstream, err := net.DialTimeout("tcp", targetAddr, 10*time.Second)
	if err != nil {
		http.Error(w, "dial upstream failed: "+err.Error(), http.StatusBadGateway)
		return
	}
	clientConn, _, err := hijacker.Hijack()
	if err != nil {
		_ = upstream.Close()
		return
	}
	_, _ = clientConn.Write([]byte("HTTP/1.1 200 Connection Established\r\n\r\n"))

	go func() {
		defer func() {
			_ = clientConn.Close()
			_ = upstream.Close()
		}()
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			_, _ = io.Copy(upstream, clientConn)
		}()
		go func() {
			defer wg.Done()
			_, _ = io.Copy(clientConn, upstream)
		}()
		wg.Wait()
	}()
}

func (p *ForwardProxy) handleMITMConnect(hijacker http.Hijacker, targetAddr, host string, ca *localtls.CA) {
	leaf, err := ca.CertificateForAllowedHost(host, p.isAllowlisted)
	if err != nil {
		return
	}
	clientConn, _, err := hijacker.Hijack()
	if err != nil {
		return
	}
	if _, err := clientConn.Write([]byte("HTTP/1.1 200 Connection Established\r\n\r\n")); err != nil {
		_ = clientConn.Close()
		return
	}

	tlsConn := tls.Server(clientConn, &tls.Config{
		MinVersion:   tls.VersionTLS12,
		Certificates: []tls.Certificate{*leaf},
	})
	if err := tlsConn.Handshake(); err != nil {
		_ = tlsConn.Close()
		return
	}

	go func() {
		defer func() { _ = tlsConn.Close() }()
		br := bufio.NewReader(tlsConn)
		for {
			_ = tlsConn.SetReadDeadline(time.Now().Add(60 * time.Second))
			req, err := http.ReadRequest(br)
			if err != nil {
				if !errors.Is(err, io.EOF) {
					return
				}
				return
			}
			if req.Host == "" {
				req.Host = targetAddr
			}
			req.URL.Scheme = "https"
			req.URL.Host = req.Host
			rw := &mitmResponseWriter{conn: tlsConn, header: http.Header{}}
			p.handleHTTP(rw, req, "https")
			rw.finish()
			if req.Close {
				return
			}
		}
	}()
}

type mitmResponseWriter struct {
	conn        net.Conn
	header      http.Header
	statusCode  int
	wroteHeader bool
	body        bytes.Buffer
}

func (m *mitmResponseWriter) Header() http.Header { return m.header }

func (m *mitmResponseWriter) WriteHeader(code int) {
	if m.wroteHeader {
		return
	}
	m.statusCode = code
	m.wroteHeader = true
}

func (m *mitmResponseWriter) Write(p []byte) (int, error) {
	if !m.wroteHeader {
		m.WriteHeader(http.StatusOK)
	}
	return m.body.Write(p)
}

func (m *mitmResponseWriter) finish() {
	if !m.wroteHeader {
		m.statusCode = http.StatusOK
	}
	bodyBytes := m.body.Bytes()
	m.header.Del("Transfer-Encoding")
	m.header.Set("Content-Length", fmt.Sprintf("%d", len(bodyBytes)))
	var head bytes.Buffer
	statusText := http.StatusText(m.statusCode)
	fmt.Fprintf(&head, "HTTP/1.1 %d %s\r\n", m.statusCode, statusText)
	_ = m.header.Write(&head)
	head.WriteString("\r\n")
	_, _ = m.conn.Write(head.Bytes())
	if len(bodyBytes) > 0 {
		_, _ = m.conn.Write(bodyBytes)
	}
}

func copyHeaders(dst, src http.Header) {
	for k, vals := range src {
		for _, v := range vals {
			dst.Add(k, v)
		}
	}
}

func normalizeAllowlist(list []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, raw := range list {
		item := strings.ToLower(strings.TrimSpace(raw))
		if item == "" || seen[item] {
			continue
		}
		seen[item] = true
		out = append(out, item)
	}
	return out
}
