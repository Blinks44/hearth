package issues

import (
	"path/filepath"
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
	home := filepath.Clean(sp.Home)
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
		dir := filepath.Clean(raw)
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
		nested := false
		for _, prev := range top {
			if isSpotlightSubdir(c, prev) {
				nested = true
				break
			}
		}
		if !nested {
			top = append(top, c)
		}
	}

	// Cluster uncovered directories by their highest safe ancestor (never
	// climbing into forbidden roots like $HOME or ~/Desktop).
	type cluster struct {
		root string
		dirs []string
	}
	byRoot := map[string]*cluster{}
	var order []string
	for _, dir := range top {
		root := highestSafeSpotlightRoot(dir, home)
		rk := spotlightKey(root)
		cl := byRoot[rk]
		if cl == nil {
			cl = &cluster{root: root}
			byRoot[rk] = cl
			order = append(order, rk)
		}
		cl.dirs = append(cl.dirs, dir)
	}
	slices.Sort(order)

	var out []Issue
	for _, rk := range order {
		cl := byRoot[rk]
		target := spotlightLCA(cl.dirs)
		if target == "" || sysenv.IsForbiddenSpotlightRoot(target, home) || sysenv.SpotlightPathExcluded(target, sp.Exclusions) {
			continue
		}
		dirs := []string{target}
		if parent := filepath.Dir(target); parent != target &&
			!sysenv.IsForbiddenSpotlightRoot(parent, home) &&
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
	return strings.ToLower(filepath.Clean(p))
}

func isSpotlightSubdir(child, parent string) bool {
	c := spotlightKey(child)
	p := spotlightKey(parent)
	if c == p {
		return true
	}
	if p == "/" {
		return strings.HasPrefix(c, "/")
	}
	return strings.HasPrefix(c, p+string(filepath.Separator))
}

func isIgnoredSpotlightCandidate(dir, home string) bool {
	if !filepath.IsAbs(dir) || sysenv.IsForbiddenSpotlightRoot(dir, home) {
		return true
	}
	// macOS Spotlight already ignores hidden dot-directories by default.
	for seg := range strings.SplitSeq(filepath.ToSlash(dir), "/") {
		if strings.HasPrefix(seg, ".") {
			return true
		}
	}
	for _, prefix := range []string{"/tmp", "/private/tmp", "/var", "/private/var", "/system", "/library", "/applications"} {
		if isSpotlightSubdir(dir, prefix) {
			return true
		}
	}
	if home != "" && isSpotlightSubdir(dir, filepath.Join(home, "Library")) {
		return true
	}
	return false
}

// highestSafeSpotlightRoot walks up from dir until the next parent would be
// a forbidden root (such as $HOME, ~/Desktop, or /Volumes/<name>).
func highestSafeSpotlightRoot(dir, home string) string {
	cur := filepath.Clean(dir)
	for {
		parent := filepath.Dir(cur)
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
	if len(dirs) == 1 {
		return filepath.Clean(dirs[0])
	}
	cur := filepath.Clean(dirs[0])
	for _, other := range dirs[1:] {
		for !isSpotlightSubdir(other, cur) {
			parent := filepath.Dir(cur)
			if parent == cur {
				return ""
			}
			cur = parent
		}
	}
	return cur
}
