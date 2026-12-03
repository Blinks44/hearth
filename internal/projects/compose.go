package projects

import (
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"go.yaml.in/yaml/v3"
)

// ComposeConfig holds read-only structural metadata parsed from a Compose file:
// service names and declared profiles. Environment variables and secrets are
// never parsed or retained.
type ComposeConfig struct {
	File     string
	Services []string
	Profiles []string
}

// ComposeForFile returns the deduplicated, sorted services and profiles for the
// given Compose file name (relative basename). For primary Compose files, any
// standard override file in the same project is merged in as well.
func (p Project) ComposeForFile(file string) (services, profiles []string) {
	base := filepath.Base(file)
	if base == "" || base == "." {
		return nil, nil
	}
	includeOverrides := !IsComposeOverride(base) &&
		(base == "compose.yaml" || base == "compose.yml" || base == "docker-compose.yaml" || base == "docker-compose.yml")
	var overrideFile string
	if includeOverrides {
		for _, candidate := range []string{"compose.override.yaml", "compose.override.yml", "docker-compose.override.yml", "docker-compose.override.yaml"} {
			if slices.Contains(p.Files, candidate) {
				overrideFile = candidate
				break
			}
		}
	}
	seenSvc := map[string]bool{}
	seenProf := map[string]bool{}
	for _, cfg := range p.Compose {
		if cfg.File != base && (overrideFile == "" || cfg.File != overrideFile) {
			continue
		}
		for _, s := range cfg.Services {
			if !seenSvc[s] {
				seenSvc[s] = true
				services = append(services, s)
			}
		}
		for _, pr := range cfg.Profiles {
			if !seenProf[pr] {
				seenProf[pr] = true
				profiles = append(profiles, pr)
			}
		}
	}
	sort.Strings(services)
	sort.Strings(profiles)
	return services, profiles
}

func readCompose(p *Project) {
	if p.Dir == "" {
		return
	}
	seen := map[string]bool{}
	var files []string
	for _, file := range []string{"compose.yaml", "compose.yml", "docker-compose.yaml", "docker-compose.yml"} {
		if slices.Contains(p.Files, file) && !seen[file] {
			seen[file] = true
			files = append(files, file)
		}
	}
	for _, file := range p.Files {
		if IsComposeFile(file) && !seen[file] {
			seen[file] = true
			files = append(files, file)
		}
	}
	for _, file := range files {
		full := filepath.Join(p.Dir, file)
		info, err := os.Stat(full)
		if err != nil || info.IsDir() {
			continue
		}
		data, err := os.ReadFile(full)
		if err != nil {
			continue
		}
		cfg, ok := parseComposeConfig(file, data)
		if ok {
			p.Compose = append(p.Compose, cfg)
		}
	}
}

func parseComposeConfig(file string, data []byte) (ComposeConfig, bool) {
	var raw struct {
		Services map[string]struct {
			Profiles any `yaml:"profiles"`
		} `yaml:"services"`
	}
	if err := yaml.Unmarshal(data, &raw); err != nil {
		return ComposeConfig{}, false
	}
	if len(raw.Services) == 0 {
		return ComposeConfig{}, false
	}
	var services []string
	seenProfiles := map[string]bool{}
	var profiles []string
	for name, svc := range raw.Services {
		trimmed := strings.TrimSpace(name)
		if !validComposeName(trimmed) {
			continue
		}
		services = append(services, trimmed)
		for _, prof := range extractComposeProfiles(svc.Profiles) {
			if validComposeName(prof) && !seenProfiles[prof] {
				seenProfiles[prof] = true
				profiles = append(profiles, prof)
			}
		}
	}
	if len(services) == 0 {
		return ComposeConfig{}, false
	}
	sort.Strings(services)
	sort.Strings(profiles)
	return ComposeConfig{
		File:     file,
		Services: services,
		Profiles: profiles,
	}, true
}

func extractComposeProfiles(raw any) []string {
	switch v := raw.(type) {
	case string:
		if s := strings.TrimSpace(v); s != "" {
			return []string{s}
		}
	case []any:
		out := make([]string, 0, len(v))
		for _, elem := range v {
			if s, ok := elem.(string); ok {
				if trimmed := strings.TrimSpace(s); trimmed != "" {
					out = append(out, trimmed)
				}
			}
		}
		return out
	}
	return nil
}

func validComposeName(s string) bool {
	if s == "" || strings.HasPrefix(s, "-") {
		return false
	}
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '.' || r == '-' {
			continue
		}
		return false
	}
	return true
}
