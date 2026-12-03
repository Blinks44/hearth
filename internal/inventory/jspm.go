package inventory

import (
	"bytes"
	"net/url"
	"strings"
)

// NpmRegistry is one registry or @scope:registry entry parsed from an .npmrc
// file. Token and password values are never stored; HasAuth records only
// whether a matching auth entry (_authToken, _auth, _password) was present.
type NpmRegistry struct {
	// Scope is "@company" for scoped registries, or "" for the default registry.
	Scope string `json:",omitempty"`
	// URL is the sanitized registry URL without any embedded userinfo.
	URL string
	// File is the .npmrc file path where this entry was declared.
	File string `json:",omitempty"`
	// Project is the project directory name when declared in a project .npmrc;
	// empty for the user's global ~/.npmrc.
	Project string `json:",omitempty"`
	// HasAuth reports that a matching auth entry exists in the same .npmrc.
	HasAuth bool `json:",omitempty"`
}

// ParseNpmrcBytes extracts default and scoped registry entries from .npmrc bytes.
// It never retains authentication tokens, passwords, or embedded URL credentials.
func ParseNpmrcBytes(data []byte, file, project string) []NpmRegistry {
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	type entry struct {
		scope string
		raw   string
		norm  string
	}
	var entries []entry
	byScope := map[string]int{}
	authPrefixes := map[string]bool{}
	hasGlobalAuth := false

	for line := range strings.Lines(string(data)) {
		s := strings.TrimSpace(line)
		if s == "" || strings.HasPrefix(s, "#") || strings.HasPrefix(s, ";") {
			continue
		}
		key, val, ok := strings.Cut(s, "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		val = strings.TrimSpace(strings.Trim(strings.TrimSpace(val), `"'`))
		if key == "" {
			continue
		}
		// Auth keys: never read or store val beyond non-empty check.
		if prefix, ok := npmrcAuthPrefix(key); ok {
			if val != "" {
				if prefix == "" {
					hasGlobalAuth = true
				} else {
					authPrefixes[prefix] = true
				}
			}
			continue
		}
		if val == "" {
			continue
		}
		var scope string
		switch {
		case strings.EqualFold(key, "registry"):
			scope = ""
		case strings.HasPrefix(key, "@") && strings.HasSuffix(strings.ToLower(key), ":registry"):
			scope = key[:len(key)-len(":registry")]
		default:
			continue
		}
		sanitized := sanitizeRegistryURL(val)
		if sanitized == "" {
			continue
		}
		norm := normalizeRegistryKey(sanitized)
		if idx, exists := byScope[scope]; exists {
			entries[idx] = entry{scope: scope, raw: sanitized, norm: norm}
		} else {
			byScope[scope] = len(entries)
			entries = append(entries, entry{scope: scope, raw: sanitized, norm: norm})
		}
	}

	if len(entries) == 0 {
		return nil
	}
	out := make([]NpmRegistry, 0, len(entries))
	for _, e := range entries {
		hasAuth := hasGlobalAuth
		if !hasAuth && e.norm != "" {
			for prefix := range authPrefixes {
				if prefix == e.norm || strings.HasPrefix(e.norm, prefix) || strings.HasPrefix(prefix, e.norm) {
					hasAuth = true
					break
				}
			}
		}
		out = append(out, NpmRegistry{
			Scope:   e.scope,
			URL:     e.raw,
			File:    file,
			Project: project,
			HasAuth: hasAuth,
		})
	}
	return out
}

func npmrcAuthPrefix(key string) (string, bool) {
	lower := strings.ToLower(key)
	switch lower {
	case "_authtoken", "_auth", "_password":
		return "", true
	}
	for _, suffix := range []string{":_authtoken", ":_auth", ":_password"} {
		if strings.HasSuffix(lower, suffix) {
			prefix := key[:len(key)-len(suffix)]
			return normalizeRegistryKey(prefix), true
		}
	}
	return "", false
}

func sanitizeRegistryURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return ""
	}
	if u.Host == "" {
		return ""
	}
	u.User = nil
	u.RawQuery = ""
	u.Fragment = ""
	return u.String()
}

func normalizeRegistryKey(s string) string {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "https:")
	s = strings.TrimPrefix(s, "http:")
	s = strings.TrimPrefix(s, "//")
	s = strings.ToLower(s)
	if s == "" {
		return ""
	}
	if !strings.HasSuffix(s, "/") {
		s += "/"
	}
	return "//" + s
}
