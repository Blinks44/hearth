package pkgmgr

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"

	"github.com/Blinks44/hearth/internal/inventory"
)

func brewTapQueryTarget(prefix string, p inventory.SystemPackage) (kind, name, rawURL string, ok bool) {
	if prefix == "" {
		return "", "", "", false
	}
	tap := strings.TrimSpace(p.Tap)
	name = strings.TrimSpace(p.Name)
	if name == "" {
		return "", "", "", false
	}
	switch p.Kind {
	case "cask":
		kind = "cask"
	case "formula", "":
		kind = "formula"
	default:
		return "", "", "", false
	}
	short := name
	if parts := strings.Split(name, "/"); len(parts) == 3 {
		if tap == "" {
			tap = parts[0] + "/" + parts[1]
		}
		short = parts[2]
	} else if strings.Contains(name, "/") {
		return "", "", "", false
	}
	if tap == "" || tap == "homebrew/core" || tap == "homebrew/cask" {
		return "", "", "", false
	}
	tapDir := brewTapDir(prefix, tap)
	if tapDir == "" {
		return "", "", "", false
	}
	relPath := brewTapManifestRelPath(tapDir, kind, short)
	if relPath == "" {
		return "", "", "", false
	}
	rawURL = gitRepoRawURL(tapDir, relPath)
	if rawURL == "" {
		return "", "", "", false
	}
	return kind, name, rawURL, true
}

func brewTapDir(prefix, tap string) string {
	owner, repo, ok := strings.Cut(tap, "/")
	if !ok || owner == "" || repo == "" || strings.Contains(repo, "/") ||
		owner == "." || owner == ".." || repo == "." || repo == ".." {
		return ""
	}
	dirName := repo
	if !strings.HasPrefix(strings.ToLower(dirName), "homebrew-") {
		dirName = "homebrew-" + dirName
	}
	candidate := filepath.Join(prefix, "Library", "Taps", owner, dirName)
	if info, err := os.Stat(candidate); err == nil && info.IsDir() {
		return candidate
	}
	if dirName != repo {
		alt := filepath.Join(prefix, "Library", "Taps", owner, repo)
		if info, err := os.Stat(alt); err == nil && info.IsDir() {
			return alt
		}
	}
	return ""
}

func brewTapManifestRelPath(tapDir, kind, short string) string {
	if short == "" || strings.ContainsAny(short, `/\:`) || short == "." || short == ".." {
		return ""
	}
	first := strings.ToLower(short[:1])
	var candidates []string
	if kind == "cask" {
		candidates = []string{
			path.Join("Casks", short+".rb"),
			path.Join("Casks", first, short+".rb"),
		}
	} else {
		candidates = []string{
			path.Join("Formula", short+".rb"),
			path.Join("Formula", first, short+".rb"),
			path.Join("HomebrewFormula", short+".rb"),
			short + ".rb",
		}
	}
	for _, rel := range candidates {
		if info, err := os.Stat(filepath.Join(tapDir, filepath.FromSlash(rel))); err == nil && !info.IsDir() {
			return rel
		}
	}
	return ""
}

func fetchBrewTapPackage(ctx context.Context, client *http.Client, kind, name, endpoint string) brewAPIResult {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return brewAPIResult{err: fmt.Errorf("brew tap %s/%s: %w", kind, name, err)}
	}
	req.Header.Set("User-Agent", "Hearth")
	resp, err := client.Do(req)
	if err != nil {
		return brewAPIResult{err: fmt.Errorf("brew tap %s/%s: %w", kind, name, err)}
	}
	defer func() { _ = resp.Body.Close() }()
	// Private or moved taps fall back quietly to the local brew outdated result.
	if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return brewAPIResult{notFound: true}
	}
	if resp.StatusCode != http.StatusOK {
		return brewAPIResult{err: fmt.Errorf("brew tap %s/%s: %s", kind, name, resp.Status)}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, brewAPIMaxBody+1))
	if err != nil {
		return brewAPIResult{err: fmt.Errorf("brew tap %s/%s: %w", kind, name, err)}
	}
	if len(body) > brewAPIMaxBody {
		return brewAPIResult{err: fmt.Errorf("brew tap %s/%s: manifest too large", kind, name)}
	}
	return parseBrewTapRuby(kind, runtime.GOOS, runtime.GOARCH, body)
}

var (
	brewRubyVersionRe  = regexp.MustCompile(`^version\s+(?:"([^"]+)"|'([^']+)')`)
	brewRubyRevisionRe = regexp.MustCompile(`^revision\s+(\d+)\b`)
	brewRubyURLRe      = regexp.MustCompile(`^url\s+(?:"([^"]+)"|'([^']+)')`)
	brewURLVersionRe   = regexp.MustCompile(`(?i)(?:/tags/|/download/|[-_/])v?(\d+\.\d+(?:\.\d+)*)(?:[/_-]|(?:\.tar\.(?:gz|xz|bz2|zst)|\.tgz|\.zip|\.dmg|\.pkg)$)`)
)

type rubyBlockKind int

const (
	rubyBlockActive rubyBlockKind = iota
	rubyBlockSkip
)

// parseBrewTapRuby extracts the active version, revision, and disabled flag
// from a third-party Homebrew Formula or Cask Ruby file without executing Ruby.
func parseBrewTapRuby(kind, goos, goarch string, data []byte) brewAPIResult {
	var (
		version  string
		rawURL   string
		revision int
		disabled bool
		stack    []rubyBlockKind
		skipping int
	)

	push := func(k rubyBlockKind) {
		stack = append(stack, k)
		if k == rubyBlockSkip {
			skipping++
		}
	}
	pop := func() {
		if len(stack) == 0 {
			return
		}
		top := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if top == rubyBlockSkip {
			skipping--
		}
	}

	for raw := range strings.SplitSeq(string(data), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if line == "end" || strings.HasPrefix(line, "end ") || strings.HasPrefix(line, "end#") {
			pop()
			continue
		}
		if line == "else" || strings.HasPrefix(line, "elsif ") {
			continue
		}
		if opens, blk := classifyRubyBlock(line, goos, goarch); opens {
			push(blk)
			continue
		}
		if skipping > 0 {
			continue
		}
		if strings.HasPrefix(line, "disable!") || strings.HasPrefix(line, "disabled!") {
			disabled = true
			continue
		}
		if m := brewRubyVersionRe.FindStringSubmatch(line); len(m) == 3 {
			v := strings.TrimSpace(m[1] + m[2])
			if v != "" && !strings.Contains(v, "#{") && !strings.EqualFold(v, "latest") {
				version = v
			}
			continue
		}
		if kind == "formula" {
			if m := brewRubyRevisionRe.FindStringSubmatch(line); len(m) == 2 {
				if n, err := strconv.Atoi(m[1]); err == nil && n >= 0 {
					revision = n
				}
				continue
			}
			if rawURL == "" {
				if m := brewRubyURLRe.FindStringSubmatch(line); len(m) == 3 {
					u := strings.TrimSpace(m[1] + m[2])
					if u != "" && !strings.Contains(u, "#{") {
						rawURL = u
					}
				}
			}
		}
	}

	if version == "" && kind == "formula" && rawURL != "" {
		version = versionFromBrewURL(rawURL)
	}
	if kind == "formula" && version != "" && revision > 0 {
		version = fmt.Sprintf("%s_%d", version, revision)
	}
	if version == "" && !disabled {
		return brewAPIResult{notFound: true}
	}
	return brewAPIResult{version: version, disabled: disabled}
}

func classifyRubyBlock(line, goos, goarch string) (bool, rubyBlockKind) {
	// Strip inline trailing comment outside quotes conservatively when checking "do".
	trimmed := line
	if idx := strings.Index(trimmed, " #"); idx >= 0 {
		trimmed = strings.TrimSpace(trimmed[:idx])
	}
	opensDo := strings.HasSuffix(trimmed, " do") || strings.Contains(trimmed, " do |")
	opensControl := strings.HasPrefix(trimmed, "class ") ||
		strings.HasPrefix(trimmed, "def ") ||
		strings.HasPrefix(trimmed, "if ") ||
		strings.HasPrefix(trimmed, "unless ") ||
		strings.HasPrefix(trimmed, "case ")
	if !opensDo && !opensControl {
		return false, rubyBlockActive
	}
	switch {
	case strings.HasPrefix(trimmed, "on_arm do"):
		if goarch == "arm64" {
			return true, rubyBlockActive
		}
		return true, rubyBlockSkip
	case strings.HasPrefix(trimmed, "on_intel do"):
		if goarch == "amd64" {
			return true, rubyBlockActive
		}
		return true, rubyBlockSkip
	case strings.HasPrefix(trimmed, "on_macos do"):
		if goos == "darwin" {
			return true, rubyBlockActive
		}
		return true, rubyBlockSkip
	case strings.HasPrefix(trimmed, "on_linux do"):
		if goos == "linux" {
			return true, rubyBlockActive
		}
		return true, rubyBlockSkip
	}
	for _, skip := range []string{
		"head do", "livecheck do", "test do", "caveats do", "bottle do",
		"service do", "resource ", "postflight do", "preflight do",
		"uninstall_postflight do", "uninstall_preflight do",
		"def install", "def caveats", "def post_install",
	} {
		if strings.HasPrefix(trimmed, skip) {
			return true, rubyBlockSkip
		}
	}
	return true, rubyBlockActive
}

func versionFromBrewURL(rawURL string) string {
	matches := brewURLVersionRe.FindAllStringSubmatch(rawURL, -1)
	if len(matches) == 0 {
		return ""
	}
	// Prefer the last version match (typically the archive filename or release tag).
	return matches[len(matches)-1][1]
}
