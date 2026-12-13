package issues

import (
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/projects"
	"github.com/Blinks44/hearth/internal/sysenv"
)

// spotlightIssues reports macOS developer code folders that are still indexed
// by Spotlight Search Privacy, grouped to safe parent directories without ever
// suggesting system roots or top-level user folders (such as $HOME or ~/Desktop).
func spotlightIssues(s *inventory.Snapshot, ps []projects.Project) []Issue {
	if s == nil || s.Spotlight == nil {
		return nil
	}
	sp := s.Spotlight
	home := path.Clean(sp.Home)
	if home == "." {
		home = ""
	}

	missing := map[string]bool{}
	for _, d := range sp.MissingDirs {
		missing[spotlightKey(d)] = true
	}

	tracked := map[string]string{}
	var candidates []string
	seen := map[string]bool{}
	add := func(raw string, isTracked bool) {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			return
		}
		dir := path.Clean(raw)
		key := spotlightKey(dir)
		if isTracked {
			tracked[key] = dir
		}
		if seen[key] || missing[key] {
			return
		}
		if isIgnoredSpotlightCandidate(dir, home) {
			return
		}
		if sysenv.SpotlightPathExcluded(dir, sp.Exclusions) {
			return
		}
		seen[key] = true
		candidates = append(candidates, dir)
	}

	for _, p := range ps {
		add(p.Dir, true)
	}
	for _, sess := range s.Sessions {
		add(sess.Dir, false)
	}
	for _, dir := range sp.SuggestedDirs {
		add(dir, false)
	}
	if len(candidates) == 0 {
		return nil
	}

	// Drop candidates already nested inside another candidate.
	slices.SortFunc(candidates, func(a, b string) int {
		if len(a) != len(b) {
			return len(a) - len(b)
		}
		return strings.Compare(strings.ToLower(a), strings.ToLower(b))
	})
	var top []string
	for _, c := range candidates {
		if !sysenv.SpotlightPathExcluded(c, top) {
			top = append(top, c)
		}
	}

	// Cluster uncovered directories by their highest safe ancestor (never
	// climbing into forbidden roots like $HOME or ~/Desktop).
	byRoot := map[string][]string{}
	for _, dir := range top {
		key := spotlightKey(highestSafeSpotlightRoot(dir, home))
		byRoot[key] = append(byRoot[key], dir)
	}

	var out []Issue
	for _, key := range slices.Sorted(maps.Keys(byRoot)) {
		target := spotlightLCA(byRoot[key])
		if target == "" || sysenv.IsForbiddenSpotlightRoot(target, home) || sysenv.SpotlightPathExcluded(target, sp.Exclusions) {
			continue
		}
		dirs := []string{target}
		if parent := path.Dir(target); parent != target &&
			!isIgnoredSpotlightCandidate(parent, home) &&
			!sysenv.SpotlightPathExcluded(parent, sp.Exclusions) {
			dirs = append(dirs, parent)
		}
		projectDir := ""
		if orig, ok := tracked[spotlightKey(target)]; ok {
			projectDir = orig
		}
		out = append(out, Issue{
			Kind:     SpotlightIndexed,
			Severity: Info,
			Project:  projectDir,
			Dirs:     dirs,
		})
	}
	return out
}

func spotlightKey(p string) string {
	return strings.ToLower(path.Clean(p))
}

func isIgnoredSpotlightCandidate(dir, home string) bool {
	if !path.IsAbs(dir) || sysenv.IsForbiddenSpotlightRoot(dir, home) {
		return true
	}
	// macOS Spotlight already ignores hidden dot-directories by default.
	for seg := range strings.SplitSeq(dir, "/") {
		if strings.HasPrefix(seg, ".") {
			return true
		}
	}
	ignored := []string{"/tmp", "/private/tmp", "/var", "/private/var", "/system", "/library", "/applications"}
	if home != "" {
		ignored = append(ignored, path.Join(home, "Library"))
	}
	return sysenv.SpotlightPathExcluded(dir, ignored)
}

// highestSafeSpotlightRoot walks up from dir until the next parent would be
// a forbidden root (such as $HOME, ~/Desktop, or /Volumes/<name>).
func highestSafeSpotlightRoot(dir, home string) string {
	cur := path.Clean(dir)
	for {
		parent := path.Dir(cur)
		if parent == cur || sysenv.IsForbiddenSpotlightRoot(parent, home) {
			return cur
		}
		cur = parent
	}
}

// spotlightLCA returns the lowest common ancestor directory of dirs using
// case-insensitive comparison while preserving the original casing of dirs[0].
func spotlightLCA(dirs []string) string {
	if len(dirs) == 0 {
		return ""
	}
	cur := path.Clean(dirs[0])
	for _, other := range dirs[1:] {
		for !sysenv.SpotlightPathExcluded(other, []string{cur}) {
			parent := path.Dir(cur)
			if parent == cur {
				return ""
			}
			cur = parent
		}
	}
	return cur
}
