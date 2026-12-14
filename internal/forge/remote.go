package forge

import (
	"net/url"
	"strings"

	"github.com/Blinks44/hearth/internal/store"
)

// ParsedRemote is a credential-free normalized representation of a Git remote URL.
type ParsedRemote struct {
	Host      string // lowercase host (without port unless non-standard HTTP/HTTPS port)
	RepoPath  string // e.g. "owner/repo" or "group/subgroup/repo"
	Canonical string // lowercase "host/repopath" for reliable matching
}

// ParseRemoteURL normalizes SSH, SCP-like, and HTTP(S) Git remote URLs into
// host + repo path without keeping any embedded credentials.
func ParseRemoteURL(raw string) (ParsedRemote, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ParsedRemote{}, false
	}

	var host, repoPath string

	if strings.Contains(s, "://") {
		u, err := url.Parse(s)
		if err != nil || u.Host == "" {
			return ParsedRemote{}, false
		}
		if strings.EqualFold(u.Scheme, "ssh") || strings.EqualFold(u.Scheme, "git") {
			host = strings.ToLower(u.Hostname())
		} else {
			host = strings.ToLower(u.Host)
			// Strip default ports.
			host = strings.TrimSuffix(host, ":443")
			host = strings.TrimSuffix(host, ":80")
		}
		repoPath = strings.TrimPrefix(u.Path, "/")
	} else if _, rest, ok := strings.Cut(s, "@"); ok {
		// SCP-like syntax: git@github.com:owner/repo.git
		h, p, ok2 := strings.Cut(rest, ":")
		if !ok2 || h == "" {
			return ParsedRemote{}, false
		}
		host = strings.ToLower(h)
		repoPath = strings.TrimPrefix(p, "/")
	} else if h, p, ok := strings.Cut(s, "/"); ok && strings.Contains(h, ".") {
		// Display form from projects.GitInfo.Remote: "github.com/owner/repo"
		host = strings.ToLower(h)
		repoPath = strings.TrimPrefix(p, "/")
	} else {
		return ParsedRemote{}, false
	}

	repoPath = strings.TrimSuffix(repoPath, "/")
	repoPath = strings.TrimSuffix(repoPath, ".git")
	repoPath = strings.TrimPrefix(repoPath, "/")
	if host == "" || repoPath == "" || !strings.Contains(repoPath, "/") {
		return ParsedRemote{}, false
	}

	return ParsedRemote{
		Host:      host,
		RepoPath:  repoPath,
		Canonical: host + "/" + strings.ToLower(repoPath),
	}, true
}

// ProjectMatch links a local Git remote to a known forge provider and, when
// configured, to one of the user's connected ForgeHosts.
type ProjectMatch struct {
	Remote    ParsedRemote
	Kind      string // KindGitHub or KindGitLab
	Host      store.ForgeHost
	Connected bool
}

// MatchProjectRemote resolves a project's Git remote against connected
// ForgeHosts first, then falls back to recognizing github.com / gitlab.com (or
// hostnames containing "gitlab" / "github") so Projects can offer connecting.
func MatchProjectRemote(rawRemote string, hosts []store.ForgeHost) (ProjectMatch, bool) {
	pr, ok := ParseRemoteURL(rawRemote)
	if !ok {
		return ProjectMatch{}, false
	}
	for _, h := range hosts {
		hostName := stripDefaultPort(store.ForgeHostname(h.BaseURL))
		if hostName != "" && hostName == pr.Host {
			return ProjectMatch{
				Remote:    pr,
				Kind:      h.Kind,
				Host:      h,
				Connected: true,
			}, true
		}
	}
	switch {
	case pr.Host == "github.com" || strings.HasSuffix(pr.Host, ".github.com") || strings.Contains(pr.Host, "github"):
		return ProjectMatch{
			Remote: pr,
			Kind:   KindGitHub,
			Host: store.ForgeHost{
				Kind:    KindGitHub,
				BaseURL: "https://" + pr.Host,
			},
		}, true
	case pr.Host == "gitlab.com" || strings.HasSuffix(pr.Host, ".gitlab.com") || strings.Contains(pr.Host, "gitlab"):
		return ProjectMatch{
			Remote: pr,
			Kind:   KindGitLab,
			Host: store.ForgeHost{
				Kind:    KindGitLab,
				BaseURL: "https://" + pr.Host,
			},
		}, true
	default:
		return ProjectMatch{}, false
	}
}

// RepoCanonicalKey builds the canonical matching key for a repo on a host.
func RepoCanonicalKey(baseURL, fullName string) string {
	host := stripDefaultPort(store.ForgeHostname(baseURL))
	name := strings.TrimPrefix(strings.TrimSuffix(strings.TrimSpace(fullName), ".git"), "/")
	if host == "" || name == "" {
		return ""
	}
	return host + "/" + strings.ToLower(name)
}

func stripDefaultPort(host string) string {
	host = strings.ToLower(strings.TrimSpace(host))
	host = strings.TrimSuffix(host, ":443")
	host = strings.TrimSuffix(host, ":80")
	return host
}
