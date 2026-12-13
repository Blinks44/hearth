// Package apiclient implements Hearth's native HTTP/HTTPS, WebSocket, and SSE
// API client: .http file parsing/formatting, curl/OpenAPI/Postman importers,
// Keychain-backed environments, request execution with httptrace timings,
// JSON extraction, response diffing, and Prod mutation guards.
package apiclient

import (
	"net/http"
	"strings"
	"time"

	"github.com/Blinks44/hearth/internal/store"
)

// Supported request protocols.
const (
	ProtocolHTTP = "http"
	ProtocolWS   = "ws"
	ProtocolSSE  = "sse"
)

// Supported request body modes.
const (
	BodyNone    = "none"
	BodyJSON    = "json"
	BodyGraphQL = "graphql"
	BodyText    = "text"
	BodyForm    = "form"
)

// Supported authentication modes.
const (
	AuthNone   = "none"
	AuthBearer = "bearer"
	AuthBasic  = "basic"
	AuthAPIKey = "apikey"
	AuthOAuth2 = "oauth2"
)

// RedactedPlaceholder replaces secret header values and secret variables when
// displaying traffic or exporting curl without explicit opt-in.
const RedactedPlaceholder = "••••••••"

// DefaultTimeout is applied when a request does not set TimeoutSec.
const DefaultTimeout = 30 * time.Second

// DefaultMaxResponseBytes caps in-memory response bodies (4 MiB) so multi-MB
// binary payloads do not stall UI rendering; callers can save raw output to disk.
const DefaultMaxResponseBytes = 4 * 1024 * 1024

// Request is a canonical API request (from a .http file, collection, import, or tab).
type Request struct {
	ID              string              `json:"id"`
	Name            string              `json:"name"`
	Protocol        string              `json:"protocol"` // "http", "ws", "sse"
	Method          string              `json:"method"`
	URL             string              `json:"url"`
	Params          []store.APIKeyValue `json:"params,omitempty"`
	Headers         []store.APIKeyValue `json:"headers,omitempty"`
	Auth            store.APIAuth       `json:"auth,omitzero"`
	BodyType        string              `json:"bodyType,omitempty"`
	Body            string              `json:"body,omitempty"`
	GraphQLVars     string              `json:"graphqlVars,omitempty"`
	TimeoutSec      int                 `json:"timeoutSec,omitempty"`
	CustomCAPath    string              `json:"customCAPath,omitempty"`
	ProxyURL        string              `json:"proxyURL,omitempty"`
	FollowRedirects *bool               `json:"followRedirects,omitempty"`
	// LeadingComments preserves comments above this request in a .http file.
	LeadingComments []string `json:"-"`
}

// FromSaved converts a persisted store.APISavedRequest into a Request.
func FromSaved(s store.APISavedRequest) Request {
	proto := NormalizeProtocol(s.Protocol)
	method := strings.ToUpper(strings.TrimSpace(s.Method))
	if method == "" {
		method = http.MethodGet
	}
	var follow *bool
	if s.FollowRedirects != nil {
		v := *s.FollowRedirects
		follow = &v
	}
	return Request{
		ID:              s.ID,
		Name:            s.Name,
		Protocol:        proto,
		Method:          method,
		URL:             s.URL,
		Params:          append([]store.APIKeyValue(nil), s.Params...),
		Headers:         append([]store.APIKeyValue(nil), s.Headers...),
		Auth:            s.Auth,
		BodyType:        NormalizeBodyType(s.BodyType),
		Body:            s.Body,
		GraphQLVars:     s.GraphQLVars,
		TimeoutSec:      s.TimeoutSec,
		CustomCAPath:    s.CustomCAPath,
		ProxyURL:        s.ProxyURL,
		FollowRedirects: follow,
	}
}

// ToSaved converts r into a persisted store.APISavedRequest.
func (r Request) ToSaved() store.APISavedRequest {
	var follow *bool
	if r.FollowRedirects != nil {
		v := *r.FollowRedirects
		follow = &v
	}
	return store.APISavedRequest{
		ID:              r.ID,
		Name:            r.Name,
		Protocol:        NormalizeProtocol(r.Protocol),
		Method:          strings.ToUpper(strings.TrimSpace(r.Method)),
		URL:             r.URL,
		Params:          append([]store.APIKeyValue(nil), r.Params...),
		Headers:         append([]store.APIKeyValue(nil), r.Headers...),
		Auth:            r.Auth,
		BodyType:        NormalizeBodyType(r.BodyType),
		Body:            r.Body,
		GraphQLVars:     r.GraphQLVars,
		TimeoutSec:      r.TimeoutSec,
		CustomCAPath:    r.CustomCAPath,
		ProxyURL:        r.ProxyURL,
		FollowRedirects: follow,
	}
}

// NormalizeProtocol returns one of ProtocolHTTP, ProtocolWS, ProtocolSSE.
func NormalizeProtocol(p string) string {
	switch strings.ToLower(strings.TrimSpace(p)) {
	case ProtocolWS, "websocket":
		return ProtocolWS
	case ProtocolSSE:
		return ProtocolSSE
	default:
		return ProtocolHTTP
	}
}

// NormalizeBodyType returns a valid BodyType constant.
func NormalizeBodyType(b string) string {
	switch strings.ToLower(strings.TrimSpace(b)) {
	case BodyJSON:
		return BodyJSON
	case BodyGraphQL:
		return BodyGraphQL
	case BodyText:
		return BodyText
	case BodyForm:
		return BodyForm
	default:
		return BodyNone
	}
}

// Timings breaks down one HTTP exchange using net/http/httptrace.
type Timings struct {
	DNS   time.Duration `json:"dns"`
	TCP   time.Duration `json:"tcp"`
	TLS   time.Duration `json:"tls"`
	TTFB  time.Duration `json:"ttfb"`
	Total time.Duration `json:"total"`
}

// CookieInfo describes one response cookie for UI display.
type CookieInfo struct {
	Name     string `json:"name"`
	Value    string `json:"value"`
	Domain   string `json:"domain,omitempty"`
	Path     string `json:"path,omitempty"`
	HTTPOnly bool   `json:"httpOnly,omitempty"`
	Secure   bool   `json:"secure,omitempty"`
}

// Response is the completed result of an HTTP/HTTPS execution.
type Response struct {
	StatusCode  int          `json:"statusCode"`
	Status      string       `json:"status"`
	Proto       string       `json:"proto,omitempty"`
	TLSVersion  string       `json:"tlsVersion,omitempty"`
	Headers     http.Header  `json:"headers,omitempty"`
	Cookies     []CookieInfo `json:"cookies,omitempty"`
	Body        []byte       `json:"body,omitempty"`
	ContentType string       `json:"contentType,omitempty"`
	SizeBytes   int64        `json:"sizeBytes"`
	Truncated   bool         `json:"truncated,omitempty"`
	Timings     Timings      `json:"timings"`
	FinalURL    string       `json:"finalURL,omitempty"`
	CompletedAt time.Time    `json:"completedAt"`
	EnvID       string       `json:"envID,omitempty"`
	EnvName     string       `json:"envName,omitempty"`
}

// StreamMessage is one event/frame received or sent on a WebSocket or SSE stream.
type StreamMessage struct {
	Timestamp time.Time `json:"timestamp"`
	Direction string    `json:"direction"` // "in", "out", "system"
	Event     string    `json:"event,omitempty"`
	ID        string    `json:"id,omitempty"`
	Data      string    `json:"data"`
	Binary    bool      `json:"binary,omitempty"`
}

// HistoryEntry records a past run in memory without secret header values.
type HistoryEntry struct {
	ID         string    `json:"id"`
	Timestamp  time.Time `json:"timestamp"`
	Method     string    `json:"method"`
	Protocol   string    `json:"protocol"`
	URL        string    `json:"url"` // template/sanitized URL
	EnvID      string    `json:"envID,omitempty"`
	EnvName    string    `json:"envName,omitempty"`
	StatusCode int       `json:"statusCode"`
	Duration   time.Duration
	SizeBytes  int64
	Request    Request
	Response   *Response
}

// IsSensitiveHeader reports whether name holds credentials, session cookies,
// webhook signatures, or API keys that must be masked by default.
func IsSensitiveHeader(name string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	switch lower {
	case "authorization",
		"proxy-authorization",
		"cookie",
		"set-cookie",
		"x-api-key",
		"api-key",
		"x-auth-token",
		"x-access-token",
		"x-csrf-token",
		"x-xsrf-token",
		"stripe-signature",
		"x-hub-signature",
		"x-hub-signature-256",
		"x-gitlab-token",
		"x-slack-signature",
		"x-webhook-secret":
		return true
	}
	return strings.Contains(lower, "token") ||
		strings.Contains(lower, "secret") ||
		strings.Contains(lower, "password") ||
		strings.Contains(lower, "signature") ||
		strings.Contains(lower, "api-key") ||
		strings.Contains(lower, "apikey")
}

// RedactHeaders returns a shallow-cloned copy of h with sensitive header values
// replaced by RedactedPlaceholder.
func RedactHeaders(h http.Header) http.Header {
	if h == nil {
		return nil
	}
	out := make(http.Header, len(h))
	for k, vals := range h {
		if IsSensitiveHeader(k) {
			masked := make([]string, len(vals))
			for i := range masked {
				masked[i] = RedactedPlaceholder
			}
			out[k] = masked
			continue
		}
		cp := make([]string, len(vals))
		copy(cp, vals)
		out[k] = cp
	}
	return out
}
