package pkgmgr

import (
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/Blinks44/hearth/internal/gitrepo"
)

// Raw file base URLs for supported Git hosts; tests override them.
var (
	githubRawBaseURL   = "https://raw.githubusercontent.com"
	gitlabRawBaseURL   = "https://gitlab.com"
	codebergRawBaseURL = "https://codeberg.org"
)

// gitRepoRawURL builds a direct HTTPS raw-file URL for relPath inside a local
// git checkout (such as a Homebrew third-party tap or a Scoop bucket) without
// mutating the repository or running subprocesses. Returns "" when the remote
// is missing or not a recognized public Git host.
func gitRepoRawURL(repoDir, relPath string) string {
	relPath = path.Clean(strings.TrimPrefix(filepath.ToSlash(strings.TrimSpace(relPath)), "/"))
	if relPath == "" || relPath == "." || strings.HasPrefix(relPath, "../") || relPath == ".." {
		return ""
	}
	gitDir, commonDir, ok := gitrepo.Dirs(repoDir, 0)
	if !ok {
		return ""
	}
	remoteURL := gitrepo.OriginURL(commonDir)
	if remoteURL == "" {
		return ""
	}
	branch := readGitDefaultBranch(gitDir, commonDir)
	return buildGitRawURL(remoteURL, branch, relPath)
}

func readGitDefaultBranch(gitDir, commonDir string) string {
	if data, err := os.ReadFile(filepath.Join(commonDir, "refs", "remotes", "origin", "HEAD")); err == nil {
		if ref, ok := strings.CutPrefix(strings.TrimSpace(string(data)), "ref:"); ok {
			ref = strings.TrimSpace(ref)
			if branch, ok := strings.CutPrefix(ref, "refs/remotes/origin/"); ok && branch != "" {
				return branch
			}
		}
	}
	if data, err := os.ReadFile(filepath.Join(gitDir, "HEAD")); err == nil {
		if ref, ok := strings.CutPrefix(strings.TrimSpace(string(data)), "ref:"); ok {
			ref = strings.TrimSpace(ref)
			if branch, ok := strings.CutPrefix(ref, "refs/heads/"); ok && branch != "" {
				return branch
			}
		}
	}
	return "HEAD"
}

func buildGitRawURL(remoteURL, branch, relPath string) string {
	host, repoPath := parseGitRemote(remoteURL)
	if host == "" || repoPath == "" {
		return ""
	}
	if branch == "" {
		branch = "HEAD"
	}
	escapedBranch := escapeURLPath(branch)
	escapedRel := escapeURLPath(relPath)
	escapedRepo := escapeURLPath(repoPath)
	switch host {
	case "github.com":
		return strings.TrimRight(githubRawBaseURL, "/") + "/" + escapedRepo + "/" + escapedBranch + "/" + escapedRel
	case "gitlab.com":
		return strings.TrimRight(gitlabRawBaseURL, "/") + "/" + escapedRepo + "/-/raw/" + escapedBranch + "/" + escapedRel
	case "codeberg.org":
		return strings.TrimRight(codebergRawBaseURL, "/") + "/" + escapedRepo + "/raw/branch/" + escapedBranch + "/" + escapedRel
	default:
		return ""
	}
}

func parseGitRemote(raw string) (host, repoPath string) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", ""
	}
	// SCP-style SSH remote: git@github.com:owner/repo.git
	if !strings.Contains(raw, "://") {
		atIdx := strings.IndexByte(raw, '@')
		colonIdx := strings.IndexByte(raw, ':')
		if atIdx >= 0 && colonIdx > atIdx+1 {
			host = strings.ToLower(strings.TrimSpace(raw[atIdx+1 : colonIdx]))
			repoPath = cleanGitRepoPath(raw[colonIdx+1:])
			return host, repoPath
		}
		return "", ""
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", ""
	}
	switch strings.ToLower(u.Scheme) {
	case "https", "http", "ssh", "git":
	default:
		return "", ""
	}
	host = strings.ToLower(u.Hostname())
	repoPath = cleanGitRepoPath(u.Path)
	return host, repoPath
}

func cleanGitRepoPath(p string) string {
	p = strings.Trim(strings.TrimSpace(p), "/")
	p = strings.TrimSuffix(p, ".git")
	if p == "" || strings.Contains(p, "..") {
		return ""
	}
	parts := strings.Split(p, "/")
	if len(parts) < 2 {
		return ""
	}
	for _, part := range parts {
		if part == "" || part == "." || part == ".." {
			return ""
		}
	}
	return strings.Join(parts, "/")
}

func escapeURLPath(p string) string {
	parts := strings.Split(p, "/")
	for i, part := range parts {
		parts[i] = url.PathEscape(part)
	}
	return strings.Join(parts, "/")
}
