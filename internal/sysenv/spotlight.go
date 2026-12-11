package sysenv

import (
	"errors"
	"path/filepath"
	"strings"
)

// ErrSpotlightUnavailable is returned when Spotlight Search Privacy exclusions
// cannot be queried or updated on this OS or macOS version.
var ErrSpotlightUnavailable = errors.New("spotlight exclusions unavailable")

// SpotlightSettingsURL opens the macOS System Settings Spotlight pane.
const SpotlightSettingsURL = "x-apple.systempreferences:com.apple.Spotlight-Settings.extension"

// IsForbiddenSpotlightRoot reports whether dir is a system root or top-level
// user folder (such as /, $HOME, ~/Desktop, ~/Documents, ~/Downloads,
// ~/Library, or /Applications) that Hearth must never suggest or add to
// Spotlight Search Privacy.
func IsForbiddenSpotlightRoot(dir, home string) bool {
	clean := cleanSpotlightPath(dir)
	if clean == "" {
		return true
	}
	lower := strings.ToLower(clean)
	switch lower {
	case "/", "/users", "/applications", "/system", "/library", "/volumes", "/tmp", "/private", "/private/tmp", "/var", "/private/var":
		return true
	}
	if strings.EqualFold(filepath.Dir(clean), "/volumes") {
		return true
	}
	if homeClean := cleanSpotlightPath(home); homeClean != "" {
		if sameSpotlightPath(clean, homeClean) {
			return true
		}
		for _, sub := range []string{
			"Desktop", "Documents", "Downloads", "Library",
			"Applications", "Pictures", "Movies", "Music", "Public",
		} {
			if sameSpotlightPath(clean, filepath.Join(homeClean, sub)) {
				return true
			}
		}
	}
	return false
}

// SpotlightPathExcluded reports whether dir is equal to or nested inside any
// path already listed in Spotlight Search Privacy exclusions.
func SpotlightPathExcluded(dir string, exclusions []string) bool {
	clean := cleanSpotlightPath(dir)
	if clean == "" {
		return false
	}
	for _, ex := range exclusions {
		exClean := cleanSpotlightPath(ex)
		if exClean == "" {
			continue
		}
		if sameSpotlightPath(clean, exClean) || isNestedSpotlightPath(clean, exClean) {
			return true
		}
	}
	return false
}

func cleanSpotlightPath(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	return filepath.Clean(p)
}

func sameSpotlightPath(a, b string) bool {
	return strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
}

func isNestedSpotlightPath(child, parent string) bool {
	c := strings.ToLower(filepath.Clean(child))
	p := strings.ToLower(filepath.Clean(parent))
	if p == "/" {
		return strings.HasPrefix(c, "/")
	}
	return strings.HasPrefix(c, p+string(filepath.Separator))
}
