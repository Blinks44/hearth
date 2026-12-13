package apiclient

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptrace"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/clientcredentials"

	"github.com/Blinks44/hearth/internal/store"
)

// RunOptions controls one request execution.
type RunOptions struct {
	Vars             map[string]string
	SecretValues     []string
	EnvID            string
	EnvName          string
	MaxResponseBytes int64
	ExtraCAPEM       []byte // e.g., Hearth Local CA PEM for *.localhost HTTPS
	UseCookieJar     bool
}

// Runner executes HTTP/HTTPS, SSE, and WebSocket requests safely off the UI thread.
type Runner struct {
	mu      sync.Mutex
	jar     *cookiejar.Jar
	history []HistoryEntry
	maxHist int
}

// NewRunner returns a Runner with a session-scoped cookie jar and bounded in-memory history.
func NewRunner() *Runner {
	jar, _ := cookiejar.New(nil)
	return &Runner{
		jar:     jar,
		maxHist: 100,
	}
}

// History returns a newest-first snapshot of executed requests (secret headers redacted).
func (r *Runner) History() []HistoryEntry {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]HistoryEntry, len(r.history))
	copy(out, r.history)
	return out
}

// ClearHistory wipes the in-memory run history.
func (r *Runner) ClearHistory() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.history = nil
}

// ClearCookies resets the session cookie jar.
func (r *Runner) ClearCookies() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.jar, _ = cookiejar.New(nil)
}

func (r *Runner) recordHistory(entry HistoryEntry) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.history = append([]HistoryEntry{entry}, r.history...)
	if len(r.history) > r.maxHist {
		r.history = r.history[:r.maxHist]
	}
}

// Execute runs an HTTP/HTTPS request with httptrace timings, custom CA/proxy support,
// bounded response reading, and automatic cancellation via ctx.
func (r *Runner) Execute(ctx context.Context, req Request, opts RunOptions) (*Response, error) {
	timeout := DefaultTimeout
	if req.TimeoutSec > 0 {
		timeout = time.Duration(req.TimeoutSec) * time.Second
	}
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}

	httpReq, err := buildHTTPRequest(ctx, req, opts.Vars)
	if err != nil {
		return nil, err
	}

	transport, err := buildTransport(req, opts.Vars, opts.ExtraCAPEM)
	if err != nil {
		return nil, err
	}
	defer transport.CloseIdleConnections()

	client := &http.Client{
		Transport: transport,
	}
	if opts.UseCookieJar {
		r.mu.Lock()
		client.Jar = r.jar
		r.mu.Unlock()
	}
	if req.FollowRedirects != nil && !*req.FollowRedirects {
		client.CheckRedirect = func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		}
	}

	var (
		mu                                             sync.Mutex
		dnsStart, connStart, tlsStart, wroteReq, start time.Time
		dnsDur, tcpDur, tlsDur, ttfbDur                time.Duration
		tlsVersion                                     string
	)
	start = time.Now()
	trace := &httptrace.ClientTrace{
		DNSStart: func(httptrace.DNSStartInfo) {
			mu.Lock()
			dnsStart = time.Now()
			mu.Unlock()
		},
		DNSDone: func(httptrace.DNSDoneInfo) {
			mu.Lock()
			if !dnsStart.IsZero() {
				dnsDur = time.Since(dnsStart)
			}
			mu.Unlock()
		},
		ConnectStart: func(string, string) {
			mu.Lock()
			connStart = time.Now()
			mu.Unlock()
		},
		ConnectDone: func(string, string, error) {
			mu.Lock()
			if !connStart.IsZero() {
				tcpDur = time.Since(connStart)
			}
			mu.Unlock()
		},
		TLSHandshakeStart: func() {
			mu.Lock()
			tlsStart = time.Now()
			mu.Unlock()
		},
		TLSHandshakeDone: func(state tls.ConnectionState, err error) {
			mu.Lock()
			if !tlsStart.IsZero() {
				tlsDur = time.Since(tlsStart)
			}
			if err == nil {
				tlsVersion = tlsVersionName(state.Version)
			}
			mu.Unlock()
		},
		WroteRequest: func(httptrace.WroteRequestInfo) {
			mu.Lock()
			wroteReq = time.Now()
			mu.Unlock()
		},
		GotFirstResponseByte: func() {
			mu.Lock()
			if !wroteReq.IsZero() {
				ttfbDur = time.Since(wroteReq)
			} else {
				ttfbDur = time.Since(start)
			}
			mu.Unlock()
		},
	}

	httpReq = httpReq.WithContext(httptrace.WithClientTrace(httpReq.Context(), trace))

	resp, err := client.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("request failed: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	maxBytes := opts.MaxResponseBytes
	if maxBytes <= 0 {
		maxBytes = DefaultMaxResponseBytes
	}
	limited := io.LimitReader(resp.Body, maxBytes+1)
	body, err := io.ReadAll(limited)
	if err != nil {
		return nil, fmt.Errorf("read response body: %w", err)
	}
	truncated := false
	sizeBytes := int64(len(body))
	if int64(len(body)) > maxBytes {
		truncated = true
		body = body[:maxBytes]
		if resp.ContentLength > sizeBytes {
			sizeBytes = resp.ContentLength
		}
	}

	totalDur := time.Since(start)
	mu.Lock()
	timings := Timings{
		DNS:   dnsDur,
		TCP:   tcpDur,
		TLS:   tlsDur,
		TTFB:  ttfbDur,
		Total: totalDur,
	}
	tlsVer := tlsVersion
	mu.Unlock()

	if tlsVer == "" && resp.TLS != nil {
		tlsVer = tlsVersionName(resp.TLS.Version)
	}

	cookies := make([]CookieInfo, 0, len(resp.Cookies()))
	for _, ck := range resp.Cookies() {
		cookies = append(cookies, CookieInfo{
			Name:     ck.Name,
			Value:    ck.Value,
			Domain:   ck.Domain,
			Path:     ck.Path,
			HTTPOnly: ck.HttpOnly,
			Secure:   ck.Secure,
		})
	}

	finalURL := ""
	if resp.Request != nil && resp.Request.URL != nil {
		finalURL = resp.Request.URL.String()
	}

	out := &Response{
		StatusCode:  resp.StatusCode,
		Status:      resp.Status,
		Proto:       resp.Proto,
		TLSVersion:  tlsVer,
		Headers:     resp.Header.Clone(),
		Cookies:     cookies,
		Body:        body,
		ContentType: resp.Header.Get("Content-Type"),
		SizeBytes:   sizeBytes,
		Truncated:   truncated,
		Timings:     timings,
		FinalURL:    finalURL,
		CompletedAt: time.Now(),
		EnvID:       opts.EnvID,
		EnvName:     opts.EnvName,
	}

	// Sanitize request before storing in history so secret headers/values never persist in memory history.
	safeReq := sanitizeRequestForHistory(req, opts.SecretValues)
	safeResp := *out
	safeResp.Headers = RedactHeaders(out.Headers)
	r.recordHistory(HistoryEntry{
		ID:         fmt.Sprintf("hist-%d", time.Now().UnixNano()),
		Timestamp:  out.CompletedAt,
		Method:     strings.ToUpper(strings.TrimSpace(req.Method)),
		Protocol:   NormalizeProtocol(req.Protocol),
		URL:        MaskSecrets(BuildURLWithParams(req.URL, req.Params), opts.SecretValues),
		EnvID:      opts.EnvID,
		EnvName:    opts.EnvName,
		StatusCode: out.StatusCode,
		Duration:   timings.Total,
		SizeBytes:  sizeBytes,
		Request:    safeReq,
		Response:   &safeResp,
	})

	return out, nil
}

// FetchOAuth2Token exchanges client credentials for a bearer access token using
// golang.org/x/oauth2/clientcredentials.
func FetchOAuth2Token(ctx context.Context, tokenURL, clientID, clientSecret, scope string, extraCAPEM []byte) (*oauth2.Token, error) {
	tokenURL = strings.TrimSpace(tokenURL)
	if tokenURL == "" {
		return nil, errors.New("OAuth2 token URL is empty")
	}
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, DefaultTimeout)
		defer cancel()
	}
	if len(extraCAPEM) > 0 {
		tr, err := buildTransport(Request{}, nil, extraCAPEM)
		if err != nil {
			return nil, err
		}
		defer tr.CloseIdleConnections()
		ctx = context.WithValue(ctx, oauth2.HTTPClient, &http.Client{Transport: tr})
	}
	var scopes []string
	if strings.TrimSpace(scope) != "" {
		scopes = strings.Fields(scope)
	}
	cfg := clientcredentials.Config{
		ClientID:     strings.TrimSpace(clientID),
		ClientSecret: clientSecret,
		TokenURL:     tokenURL,
		Scopes:       scopes,
	}
	tok, err := cfg.Token(ctx)
	if err != nil {
		return nil, fmt.Errorf("fetch OAuth2 token: %w", err)
	}
	return tok, nil
}

func buildHTTPRequest(ctx context.Context, req Request, vars map[string]string) (*http.Request, error) {
	resolve := func(s string) string {
		return ResolveTemplate(s, vars)
	}
	method := strings.ToUpper(strings.TrimSpace(req.Method))
	if method == "" {
		method = http.MethodGet
	}

	rawURL := strings.TrimSpace(resolve(BuildURLWithParams(req.URL, req.Params)))
	if rawURL == "" {
		return nil, errors.New("request URL is empty")
	}
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return nil, fmt.Errorf("invalid URL: %w", err)
	}
	if parsed.Scheme == "" {
		parsed, err = url.Parse("http://" + rawURL)
		if err != nil {
			return nil, fmt.Errorf("invalid URL: %w", err)
		}
	}

	if req.Auth.Type == AuthAPIKey && strings.EqualFold(req.Auth.APIKeyIn, "query") && strings.TrimSpace(req.Auth.APIKeyName) != "" {
		q := parsed.Query()
		q.Set(resolve(req.Auth.APIKeyName), resolve(req.Auth.APIKeyValue))
		parsed.RawQuery = q.Encode()
	}

	bodyPayload := resolvedBody(req, resolve)
	var bodyReader io.Reader
	if bodyPayload != "" {
		bodyReader = bytes.NewBufferString(bodyPayload)
	}

	httpReq, err := http.NewRequestWithContext(ctx, method, parsed.String(), bodyReader)
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}

	hasContentType := false
	hasAuth := false
	for _, h := range req.Headers {
		if !h.Enabled || strings.TrimSpace(h.Key) == "" {
			continue
		}
		k := strings.TrimSpace(resolve(h.Key))
		v := strings.TrimSpace(resolve(h.Value))
		if strings.EqualFold(k, "Content-Type") {
			hasContentType = true
		}
		if strings.EqualFold(k, "Authorization") {
			hasAuth = true
		}
		httpReq.Header.Add(k, v)
	}

	if !hasContentType && bodyPayload != "" {
		switch NormalizeBodyType(req.BodyType) {
		case BodyJSON, BodyGraphQL:
			httpReq.Header.Set("Content-Type", "application/json")
		case BodyForm:
			httpReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		case BodyText:
			httpReq.Header.Set("Content-Type", "text/plain; charset=utf-8")
		}
	}

	if !hasAuth {
		switch req.Auth.Type {
		case AuthBearer:
			if tok := strings.TrimSpace(resolve(req.Auth.Token)); tok != "" {
				httpReq.Header.Set("Authorization", "Bearer "+tok)
			}
		case AuthBasic:
			user := resolve(req.Auth.Username)
			pass := resolve(req.Auth.Password)
			if user != "" || pass != "" {
				httpReq.SetBasicAuth(user, pass)
			}
		case AuthAPIKey:
			if !strings.EqualFold(req.Auth.APIKeyIn, "query") && strings.TrimSpace(req.Auth.APIKeyName) != "" {
				httpReq.Header.Set(resolve(req.Auth.APIKeyName), resolve(req.Auth.APIKeyValue))
			}
		case AuthOAuth2:
			if tok := strings.TrimSpace(resolve(req.Auth.Token)); tok != "" {
				httpReq.Header.Set("Authorization", "Bearer "+tok)
			}
		}
	}

	return httpReq, nil
}

func resolvedBody(req Request, resolve func(string) string) string {
	switch NormalizeBodyType(req.BodyType) {
	case BodyNone:
		return ""
	case BodyGraphQL:
		query := resolve(req.Body)
		if strings.TrimSpace(query) == "" {
			return ""
		}
		payload := map[string]any{"query": query}
		varsRaw := strings.TrimSpace(resolve(req.GraphQLVars))
		if varsRaw != "" {
			var parsed any
			if err := json.Unmarshal([]byte(varsRaw), &parsed); err == nil {
				payload["variables"] = parsed
			}
		}
		b, err := json.Marshal(payload)
		if err != nil {
			return query
		}
		return string(b)
	default:
		return resolve(req.Body)
	}
}

func buildTransport(req Request, vars map[string]string, extraCAPEM []byte) (*http.Transport, error) {
	tlsCfg, err := buildTLSConfig(strings.TrimSpace(ResolveTemplate(req.CustomCAPath, vars)), extraCAPEM)
	if err != nil {
		return nil, err
	}
	proxyFunc := http.ProxyFromEnvironment
	if rawProxy := strings.TrimSpace(ResolveTemplate(req.ProxyURL, vars)); rawProxy != "" {
		pu, err := url.Parse(rawProxy)
		if err != nil {
			return nil, fmt.Errorf("invalid proxy URL: %w", err)
		}
		proxyFunc = http.ProxyURL(pu)
	}
	return &http.Transport{
		Proxy: proxyFunc,
		DialContext: (&net.Dialer{
			Timeout:   15 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		TLSClientConfig:       tlsCfg,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          16,
		IdleConnTimeout:       30 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
	}, nil
}

func buildTLSConfig(customCAPath string, extraCAPEM []byte) (*tls.Config, error) {
	if customCAPath == "" && len(extraCAPEM) == 0 {
		return &tls.Config{MinVersion: tls.VersionTLS12}, nil
	}
	pool, err := x509.SystemCertPool()
	if err != nil || pool == nil {
		pool = x509.NewCertPool()
	}
	if len(extraCAPEM) > 0 {
		pool.AppendCertsFromPEM(extraCAPEM)
	}
	if customCAPath != "" {
		pemBytes, err := os.ReadFile(customCAPath)
		if err != nil {
			return nil, fmt.Errorf("read custom CA %q: %w", customCAPath, err)
		}
		if !pool.AppendCertsFromPEM(pemBytes) {
			return nil, fmt.Errorf("custom CA %q contains no valid PEM certificates", customCAPath)
		}
	}
	return &tls.Config{
		MinVersion: tls.VersionTLS12,
		RootCAs:    pool,
	}, nil
}

func tlsVersionName(v uint16) string {
	switch v {
	case tls.VersionTLS13:
		return "TLS 1.3"
	case tls.VersionTLS12:
		return "TLS 1.2"
	case tls.VersionTLS11:
		return "TLS 1.1"
	case tls.VersionTLS10:
		return "TLS 1.0"
	default:
		return ""
	}
}

func sanitizeRequestForHistory(req Request, secretValues []string) Request {
	out := req
	out.URL = MaskSecrets(req.URL, secretValues)
	out.Body = MaskSecrets(req.Body, secretValues)
	out.Headers = make([]store.APIKeyValue, len(req.Headers))
	for i, h := range req.Headers {
		if IsSensitiveHeader(h.Key) {
			h.Value = RedactedPlaceholder
		} else {
			h.Value = MaskSecrets(h.Value, secretValues)
		}
		out.Headers[i] = h
	}
	if out.Auth.Token != "" {
		out.Auth.Token = RedactedPlaceholder
	}
	if out.Auth.Password != "" {
		out.Auth.Password = RedactedPlaceholder
	}
	if out.Auth.APIKeyValue != "" {
		out.Auth.APIKeyValue = RedactedPlaceholder
	}
	return out
}
