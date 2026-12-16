package forge

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/Blinks44/hearth/internal/store"
)

const (
	// DefaultTimeout bounds individual API requests.
	DefaultTimeout = 25 * time.Second
	// MaxJobLogBytes caps in-memory/streamed CI job logs to protect the UI.
	MaxJobLogBytes = 4 << 20 // 4 MiB
	// MaxAssetBytes caps inline PR/MR screenshot downloads.
	MaxAssetBytes = 5 << 20 // 5 MiB
)

// NewHTTPClient creates an *http.Client honoring system proxy settings and an
// optional custom PEM CA bundle (for corporate self-hosted GitLab / GHE).
func NewHTTPClient(caPath string, timeout time.Duration) (*http.Client, error) {
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = http.ProxyFromEnvironment

	if path := strings.TrimSpace(caPath); path != "" {
		pemData, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("read TLS CA file %q: %w", path, err)
		}
		pool, err := x509.SystemCertPool()
		if err != nil || pool == nil {
			pool = x509.NewCertPool()
		}
		if !pool.AppendCertsFromPEM(pemData) {
			return nil, fmt.Errorf("parse TLS CA file %q: no valid PEM certificates found", path)
		}
		if transport.TLSClientConfig == nil {
			transport.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12}
		}
		transport.TLSClientConfig.RootCAs = pool
	}

	return &http.Client{
		Transport: transport,
		Timeout:   timeout,
	}, nil
}

// SanitizeError ensures raw secret tokens never appear in error messages shown
// in UI banners or logs.
func SanitizeError(err error, secrets ...string) error {
	if err == nil {
		return nil
	}
	msg := err.Error()
	changed := false
	for _, s := range secrets {
		if len(s) >= 6 && strings.Contains(msg, s) {
			msg = strings.ReplaceAll(msg, s, "[REDACTED]")
			changed = true
		}
	}
	if !changed {
		return err
	}
	return errors.New(msg)
}

// IsProductionJobName heuristically marks deploy/prod/release manual jobs so
// the UI shows an explicit safety warning before confirmation.
func IsProductionJobName(name, stage string) bool {
	combined := strings.ToLower(name + " " + stage)
	for _, kw := range []string{"prod", "production", "deploy", "release", "publish"} {
		if strings.Contains(combined, kw) {
			return true
		}
	}
	return false
}

var gitlabSectionRe = regexp.MustCompile(`\x1b\[0Ksection_(?:start|end):[0-9]+:[^\r\n\x1b]+(?:\r\x1b\[0K)?|section_(?:start|end):[0-9]+:[A-Za-z0-9_.\-\[\]=]+`)

// StripGitLabLogMarkers removes GitLab Runner collapsible section markers
// (`section_start:12345:step_script`, `section_end:...`) that otherwise pollute
// plain ANSI job traces.
func StripGitLabLogMarkers(line string) string {
	if !strings.Contains(line, "section_start:") && !strings.Contains(line, "section_end:") {
		return line
	}
	cleaned := gitlabSectionRe.ReplaceAllString(line, "")
	return strings.TrimLeft(cleaned, "\r")
}

// ResolveAssetURL resolves relative Markdown image paths (such as GitLab's
// `/uploads/<hash>/<file>.png`) against the forge host and repository.
func ResolveAssetURL(host store.ForgeHost, repo, rawURL string) string {
	u := strings.TrimSpace(rawURL)
	if u == "" {
		return ""
	}
	if strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://") {
		return u
	}
	base := strings.TrimRight(store.NormalizeForgeBaseURL(host.Kind, host.BaseURL), "/")
	if base == "" {
		return ""
	}
	repoClean := strings.Trim(repo, "/")
	if strings.HasPrefix(u, "/uploads/") && repoClean != "" {
		return base + "/" + repoClean + u
	}
	if strings.HasPrefix(u, "/") {
		return base + u
	}
	if repoClean != "" {
		return base + "/" + repoClean + "/" + u
	}
	return base + "/" + u
}

// FetchAsset downloads an image/asset referenced in a PR/MR description.
// Authorization headers are attached ONLY when the resolved URL targets the
// exact same host as host.BaseURL, so tokens can never leak to third-party hosts.
func FetchAsset(ctx context.Context, host store.ForgeHost, token, repo, rawURL string) ([]byte, error) {
	resolved := ResolveAssetURL(host, repo, rawURL)
	if resolved == "" {
		return nil, errors.New("empty asset URL")
	}
	target, err := url.Parse(resolved)
	if err != nil || (target.Scheme != "http" && target.Scheme != "https") {
		return nil, errors.New("unsupported asset URL")
	}
	hc, err := NewHTTPClient(host.TLSCAPath, 15*time.Second)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, resolved, nil)
	if err != nil {
		return nil, err
	}
	baseParsed, _ := url.Parse(store.NormalizeForgeBaseURL(host.Kind, host.BaseURL))
	if token != "" && baseParsed != nil && strings.EqualFold(target.Host, baseParsed.Host) {
		if host.Kind == store.ForgeKindGitLab {
			req.Header.Set("PRIVATE-TOKEN", token)
			req.Header.Set("Authorization", "Bearer "+token)
		} else {
			req.Header.Set("Authorization", "Bearer "+token)
		}
	}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, SanitizeError(err, token)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("asset HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, MaxAssetBytes+1))
	if err != nil {
		return nil, SanitizeError(err, token)
	}
	if len(data) > MaxAssetBytes {
		return nil, errors.New("asset exceeds 5 MiB limit")
	}
	return data, nil
}
