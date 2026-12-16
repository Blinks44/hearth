package localproxy

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	// DefaultTrafficCapacity is the max number of HTTP exchanges kept in memory.
	DefaultTrafficCapacity = 200
	// DefaultTrafficMaxBody caps captured request/response bodies per entry.
	DefaultTrafficMaxBody = 64 * 1024
	// RedactedValue masks sensitive headers until explicitly revealed in UI.
	RedactedValue = "••••••••"
)

// TrafficSource identifies where an inspected HTTP exchange came from.
const (
	TrafficSourceLocalProxy = "localproxy"
	TrafficSourceTunnel     = "tunnel"
	TrafficSourceForward    = "proxy"
)

// TrafficRecord captures one observed HTTP/HTTPS exchange strictly in memory.
type TrafficRecord struct {
	ID              string      `json:"id"`
	Timestamp       time.Time   `json:"timestamp"`
	Source          string      `json:"source"` // "localproxy", "tunnel", "proxy"
	Method          string      `json:"method"`
	Scheme          string      `json:"scheme"`
	Host            string      `json:"host"`
	Path            string      `json:"path"`
	Query           string      `json:"query,omitempty"`
	TargetAddr      string      `json:"targetAddr,omitempty"`
	StatusCode      int         `json:"statusCode"`
	DurationMs      int64       `json:"durationMs"`
	RequestHeaders  http.Header `json:"requestHeaders,omitempty"`
	ResponseHeaders http.Header `json:"responseHeaders,omitempty"`
	RequestBody     []byte      `json:"requestBody,omitempty"`
	ResponseBody    []byte      `json:"responseBody,omitempty"`
	ReqTruncated    bool        `json:"reqTruncated,omitempty"`
	RespTruncated   bool        `json:"respTruncated,omitempty"`
	Error           string      `json:"error,omitempty"`
}

// URL returns the reconstructed full URL for replay or opening in API Client.
func (r TrafficRecord) URL() string {
	scheme := r.Scheme
	if scheme == "" {
		scheme = "http"
	}
	u := scheme + "://" + r.Host + r.Path
	if r.Query != "" {
		u += "?" + r.Query
	}
	return u
}

// Redacted returns a safe copy with Authorization, Cookie, Set-Cookie, API key,
// and webhook signature header values replaced by RedactedValue.
func (r TrafficRecord) Redacted() TrafficRecord {
	out := r
	out.RequestHeaders = redactTrafficHeaders(r.RequestHeaders)
	out.ResponseHeaders = redactTrafficHeaders(r.ResponseHeaders)
	out.RequestBody = slices.Clone(r.RequestBody)
	out.ResponseBody = slices.Clone(r.ResponseBody)
	return out
}

// IsSensitiveHeader reports whether name holds credentials, cookies, or webhook signatures.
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

func redactTrafficHeaders(h http.Header) http.Header {
	if h == nil {
		return nil
	}
	out := make(http.Header, len(h))
	for k, vals := range h {
		if IsSensitiveHeader(k) {
			masked := make([]string, len(vals))
			for i := range masked {
				masked[i] = RedactedValue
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

// TrafficBuffer is an in-memory, bounded ring buffer of observed HTTP traffic.
// Recording is disabled by default (zero overhead when the inspector is closed).
type TrafficBuffer struct {
	enabled atomic.Bool
	seq     atomic.Uint64

	mu       sync.RWMutex
	capacity int
	maxBody  int
	records  []TrafficRecord
	onChange func()
}

// NewTrafficBuffer creates a disabled TrafficBuffer with the given capacity and per-body byte limit.
func NewTrafficBuffer(capacity, maxBody int) *TrafficBuffer {
	if capacity <= 0 {
		capacity = DefaultTrafficCapacity
	}
	if maxBody <= 0 {
		maxBody = DefaultTrafficMaxBody
	}
	return &TrafficBuffer{
		capacity: capacity,
		maxBody:  maxBody,
	}
}

// Enabled reports whether traffic capture is currently active.
func (b *TrafficBuffer) Enabled() bool {
	return b != nil && b.enabled.Load()
}

// SetEnabled toggles traffic capture on or off.
func (b *TrafficBuffer) SetEnabled(on bool) {
	if b == nil {
		return
	}
	b.enabled.Store(on)
}

// SetOnChange registers a callback invoked asynchronously after records are added or cleared.
func (b *TrafficBuffer) SetOnChange(fn func()) {
	if b == nil {
		return
	}
	b.mu.Lock()
	b.onChange = fn
	b.mu.Unlock()
}

// MaxBodyBytes returns the configured per-message body capture limit.
func (b *TrafficBuffer) MaxBodyBytes() int {
	if b == nil {
		return DefaultTrafficMaxBody
	}
	return b.maxBody
}

// Capacity returns the maximum number of records retained in memory.
func (b *TrafficBuffer) Capacity() int {
	if b == nil {
		return DefaultTrafficCapacity
	}
	return b.capacity
}

// Record appends rec when the buffer is enabled.
func (b *TrafficBuffer) Record(rec TrafficRecord) {
	if b == nil || !b.enabled.Load() {
		return
	}
	if rec.ID == "" {
		rec.ID = fmt.Sprintf("tr-%d", b.seq.Add(1))
	}
	if rec.Timestamp.IsZero() {
		rec.Timestamp = time.Now()
	}
	if len(rec.RequestBody) > b.maxBody {
		rec.RequestBody = append([]byte(nil), rec.RequestBody[:b.maxBody]...)
		rec.ReqTruncated = true
	}
	if len(rec.ResponseBody) > b.maxBody {
		rec.ResponseBody = append([]byte(nil), rec.ResponseBody[:b.maxBody]...)
		rec.RespTruncated = true
	}

	b.mu.Lock()
	b.records = append([]TrafficRecord{rec}, b.records...)
	if len(b.records) > b.capacity {
		b.records = b.records[:b.capacity]
	}
	cb := b.onChange
	b.mu.Unlock()

	if cb != nil {
		cb()
	}
}

// Snapshot returns captured records newest-first. When redacted is true,
// sensitive headers are masked before returning.
func (b *TrafficBuffer) Snapshot(redacted bool) []TrafficRecord {
	if b == nil {
		return nil
	}
	b.mu.RLock()
	defer b.mu.RUnlock()
	out := make([]TrafficRecord, len(b.records))
	for i, r := range b.records {
		if redacted {
			out[i] = r.Redacted()
		} else {
			cp := r
			cp.RequestHeaders = r.RequestHeaders.Clone()
			cp.ResponseHeaders = r.ResponseHeaders.Clone()
			cp.RequestBody = slices.Clone(r.RequestBody)
			cp.ResponseBody = slices.Clone(r.ResponseBody)
			out[i] = cp
		}
	}
	return out
}

// Count returns the current number of buffered records.
func (b *TrafficBuffer) Count() int {
	if b == nil {
		return 0
	}
	b.mu.RLock()
	defer b.mu.RUnlock()
	return len(b.records)
}

// Clear drops all buffered records from memory.
func (b *TrafficBuffer) Clear() {
	if b == nil {
		return
	}
	b.mu.Lock()
	b.records = nil
	cb := b.onChange
	b.mu.Unlock()
	if cb != nil {
		cb()
	}
}

func detectTrafficSource(r *http.Request) string {
	host := strings.ToLower(stripHostPort(r.Host))
	if r.Header.Get("Cf-Ray") != "" ||
		r.Header.Get("Ngrok-Trace-Id") != "" ||
		strings.Contains(host, "trycloudflare.com") ||
		strings.Contains(host, "ngrok") ||
		strings.HasSuffix(host, ".ts.net") {
		return TrafficSourceTunnel
	}
	return TrafficSourceLocalProxy
}
