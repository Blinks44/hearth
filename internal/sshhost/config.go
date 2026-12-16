package sshhost

import (
	"bufio"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/kevinburke/ssh_config"
)

// DefaultConfigPath returns ~/.ssh/config for the current user.
func DefaultConfigPath() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	return filepath.Join(home, ".ssh", "config")
}

// DefaultKnownHostsPath returns ~/.ssh/known_hosts for the current user.
func DefaultKnownHostsPath() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	return filepath.Join(home, ".ssh", "known_hosts")
}

// ListConfigEntries reads ~/.ssh/config (or configPath when non-empty),
// recursively following Include directives without cycles, and returns all
// concrete (non-wildcard) Host entries in appearance order.
func ListConfigEntries(configPath string) []ConfigEntry {
	if configPath == "" {
		configPath = DefaultConfigPath()
	}
	if configPath == "" {
		return nil
	}
	home, _ := os.UserHomeDir()
	files := collectConfigFiles(configPath, home, map[string]bool{}, 0)
	if len(files) == 0 {
		return nil
	}
	parsed := make([]parsedFile, 0, len(files))
	for _, fp := range files {
		f, err := os.Open(fp)
		if err != nil {
			continue
		}
		cfg, err := ssh_config.Decode(f)
		_ = f.Close()
		if err != nil || cfg == nil {
			continue
		}
		parsed = append(parsed, parsedFile{path: fp, cfg: cfg})
	}
	seen := map[string]bool{}
	var out []ConfigEntry
	for _, pf := range parsed {
		for _, host := range pf.cfg.Hosts {
			for _, pat := range host.Patterns {
				alias := strings.TrimSpace(pat.String())
				if alias == "" || strings.ContainsAny(alias, "*?!") || seen[alias] {
					continue
				}
				seen[alias] = true
				entry := ConfigEntry{
					Alias:      alias,
					SourceFile: pf.path,
				}
				entry.HostName = firstConfigValue(parsed, alias, "HostName")
				if pStr := firstConfigValue(parsed, alias, "Port"); pStr != "" {
					if n, err := strconv.Atoi(pStr); err == nil && n > 0 && n <= 65535 {
						entry.Port = n
					}
				}
				entry.User = firstConfigValue(parsed, alias, "User")
				if idf := firstConfigValue(parsed, alias, "IdentityFile"); idf != "" {
					entry.IdentityFile = expandHome(idf, home)
				}
				entry.ProxyJump = firstConfigValue(parsed, alias, "ProxyJump")
				entry.ProxyCommand = firstConfigValue(parsed, alias, "ProxyCommand")
				out = append(out, entry)
			}
		}
	}
	return out
}

// LookupConfig resolves a single alias against ~/.ssh/config (including Include
// files) and returns the merged ConfigEntry if any directives matched.
func LookupConfig(configPath, alias string) (ConfigEntry, bool) {
	alias = strings.TrimSpace(alias)
	if alias == "" {
		return ConfigEntry{}, false
	}
	if configPath == "" {
		configPath = DefaultConfigPath()
	}
	if configPath == "" {
		return ConfigEntry{}, false
	}
	home, _ := os.UserHomeDir()
	files := collectConfigFiles(configPath, home, map[string]bool{}, 0)
	if len(files) == 0 {
		return ConfigEntry{}, false
	}
	parsed := make([]parsedFile, 0, len(files))
	for _, fp := range files {
		f, err := os.Open(fp)
		if err != nil {
			continue
		}
		cfg, err := ssh_config.Decode(f)
		_ = f.Close()
		if err != nil || cfg == nil {
			continue
		}
		parsed = append(parsed, parsedFile{path: fp, cfg: cfg})
	}
	entry := ConfigEntry{Alias: alias}
	entry.HostName = firstConfigValue(parsed, alias, "HostName")
	if pStr := firstConfigValue(parsed, alias, "Port"); pStr != "" {
		if n, err := strconv.Atoi(pStr); err == nil && n > 0 && n <= 65535 {
			entry.Port = n
		}
	}
	entry.User = firstConfigValue(parsed, alias, "User")
	if idf := firstConfigValue(parsed, alias, "IdentityFile"); idf != "" {
		entry.IdentityFile = expandHome(idf, home)
	}
	entry.ProxyJump = firstConfigValue(parsed, alias, "ProxyJump")
	entry.ProxyCommand = firstConfigValue(parsed, alias, "ProxyCommand")
	found := entry.HostName != "" || entry.Port > 0 || entry.User != "" || entry.IdentityFile != "" || entry.ProxyJump != "" || entry.ProxyCommand != ""
	return entry, found
}

type parsedFile struct {
	path string
	cfg  *ssh_config.Config
}

func firstConfigValue(files []parsedFile, alias, key string) string {
	for _, pf := range files {
		if v, err := pf.cfg.Get(alias, key); err == nil {
			v = strings.TrimSpace(v)
			if v != "" && !strings.EqualFold(v, "none") {
				return v
			}
		}
	}
	return ""
}

func collectConfigFiles(path, home string, visited map[string]bool, depth int) []string {
	if depth > 6 {
		return nil
	}
	abs, err := filepath.Abs(expandHome(path, home))
	if err != nil || visited[abs] {
		return nil
	}
	info, err := os.Stat(abs)
	if err != nil || info.IsDir() {
		return nil
	}
	visited[abs] = true
	out := []string{abs}

	f, err := os.Open(abs)
	if err != nil {
		return out
	}
	defer func() { _ = f.Close() }()

	baseDir := filepath.Dir(abs)
	sshDir := filepath.Join(home, ".ssh")
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 || !strings.EqualFold(fields[0], "Include") {
			continue
		}
		for _, pattern := range fields[1:] {
			pattern = strings.Trim(pattern, `"'`)
			if pattern == "" {
				continue
			}
			pattern = expandHome(pattern, home)
			if !filepath.IsAbs(pattern) {
				// OpenSSH resolves relative Include patterns relative to ~/.ssh (or config dir).
				candidate := filepath.Join(baseDir, pattern)
				matches, _ := filepath.Glob(candidate)
				if len(matches) == 0 && sshDir != baseDir {
					matches, _ = filepath.Glob(filepath.Join(sshDir, pattern))
				}
				slices.Sort(matches)
				for _, m := range matches {
					out = append(out, collectConfigFiles(m, home, visited, depth+1)...)
				}
				continue
			}
			matches, _ := filepath.Glob(pattern)
			slices.Sort(matches)
			for _, m := range matches {
				out = append(out, collectConfigFiles(m, home, visited, depth+1)...)
			}
		}
	}
	return out
}

func expandHome(p, home string) string {
	p = strings.TrimSpace(p)
	if p == "~" && home != "" {
		return home
	}
	if (strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`)) && home != "" {
		return filepath.Join(home, p[2:])
	}
	return p
}

// ResolveConnectOptions fills empty fields in opts from ~/.ssh/config using
// SSHAlias or Host, without mutating secrets.
func ResolveConnectOptions(opts ConnectOptions) ConnectOptions {
	out := opts
	home, _ := os.UserHomeDir()
	lookup := strings.TrimSpace(out.SSHAlias)
	if lookup == "" {
		lookup = strings.TrimSpace(out.Host)
	}
	if lookup != "" {
		if entry, ok := LookupConfig(out.ConfigPath, lookup); ok {
			if out.Host == "" || out.Host == out.SSHAlias {
				if entry.HostName != "" {
					out.Host = entry.HostName
				}
			}
			if out.Port <= 0 && entry.Port > 0 {
				out.Port = entry.Port
			}
			if out.User == "" && entry.User != "" {
				out.User = entry.User
			}
			if out.KeyPath == "" && entry.IdentityFile != "" {
				out.KeyPath = entry.IdentityFile
			}
			if out.ProxyJump == "" && entry.ProxyJump != "" {
				out.ProxyJump = entry.ProxyJump
			}
			if out.ProxyCommand == "" && entry.ProxyCommand != "" {
				out.ProxyCommand = entry.ProxyCommand
			}
		}
	}
	if out.Host == "" {
		out.Host = out.SSHAlias
	}
	if out.Port <= 0 {
		out.Port = 22
	}
	if out.KeyPath != "" {
		out.KeyPath = expandHome(out.KeyPath, home)
	}
	if out.User == "" {
		if u := os.Getenv("USER"); u != "" {
			out.User = u
		} else if u := os.Getenv("USERNAME"); u != "" {
			out.User = u
		}
	}
	if out.Timeout <= 0 {
		out.Timeout = 12 * time.Second
	}
	return out
}
