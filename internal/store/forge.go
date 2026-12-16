package store

import (
	"slices"
	"strings"
)

const (
	ForgeKindGitHub = "github"
	ForgeKindGitLab = "gitlab"

	ForgeAuthGH    = "gh"
	ForgeAuthGLab  = "glab"
	ForgeAuthToken = "token"
)

// ForgeHost persists metadata for a connected GitHub or GitLab host.
// Personal access tokens are NEVER stored here: they live exclusively in
// internal/secretstore (OS keychain or session memory) or are resolved on
// demand via gh / glab CLI.
type ForgeHost struct {
	ID            string   `json:"id"`
	Kind          string   `json:"kind"` // "github" or "gitlab"
	Name          string   `json:"name,omitempty"`
	BaseURL       string   `json:"baseURL"` // e.g. "https://github.com", "https://gitlab.company.ru"
	Username      string   `json:"username,omitempty"`
	AuthMode      string   `json:"authMode"` // "gh", "glab", or "token"
	RememberToken bool     `json:"rememberToken,omitempty"`
	TLSCAPath     string   `json:"tlsCAPath,omitempty"`
	PinnedRepos   []string `json:"pinnedRepos,omitempty"`
}

// Clone returns a deep copy of h.
func (h ForgeHost) Clone() ForgeHost {
	out := h
	out.PinnedRepos = slices.Clone(h.PinnedRepos)
	return out
}

// TokenSecretKey returns the secretstore key for this host's personal access token.
func (h ForgeHost) TokenSecretKey() string {
	if h.ID == "" {
		return ""
	}
	return "forge:" + h.ID + ":token"
}

// DisplayName returns a human-readable host label.
func (h ForgeHost) DisplayName() string {
	if n := strings.TrimSpace(h.Name); n != "" {
		return n
	}
	if host := ForgeHostname(h.BaseURL); host != "" {
		return host
	}
	if h.Kind == ForgeKindGitLab {
		return "GitLab"
	}
	return "GitHub"
}

// ForgeHostname extracts the lowercase hostname (with optional port) from baseURL.
func ForgeHostname(baseURL string) string {
	s := strings.TrimSpace(baseURL)
	s = strings.TrimPrefix(s, "https://")
	s = strings.TrimPrefix(s, "http://")
	if i := strings.IndexByte(s, '/'); i >= 0 {
		s = s[:i]
	}
	return strings.ToLower(strings.TrimSuffix(s, "/"))
}

// NormalizeForgeBaseURL ensures baseURL has a scheme and no trailing slash.
func NormalizeForgeBaseURL(kind, raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		if kind == ForgeKindGitLab {
			return "https://gitlab.com"
		}
		return "https://github.com"
	}
	if !strings.HasPrefix(s, "http://") && !strings.HasPrefix(s, "https://") {
		s = "https://" + s
	}
	return strings.TrimRight(s, "/")
}

// UpsertForgeHost inserts or updates h by ID and returns the updated slice.
func UpsertForgeHost(list []ForgeHost, h ForgeHost) []ForgeHost {
	h.ID = strings.TrimSpace(h.ID)
	if h.ID == "" {
		return slices.Clone(list)
	}
	h.BaseURL = NormalizeForgeBaseURL(h.Kind, h.BaseURL)
	out := slices.Clone(list)
	for i := range out {
		if out[i].ID == h.ID {
			out[i] = h
			return out
		}
	}
	return append(out, h)
}

// DeleteForgeHost removes the host with id from list.
func DeleteForgeHost(list []ForgeHost, id string) []ForgeHost {
	out := make([]ForgeHost, 0, len(list))
	for _, h := range list {
		if h.ID != id {
			out = append(out, h)
		}
	}
	return out
}

// FindForgeHost locates a saved host by ID.
func FindForgeHost(list []ForgeHost, id string) (ForgeHost, bool) {
	for _, h := range list {
		if h.ID == id {
			return h, true
		}
	}
	return ForgeHost{}, false
}
