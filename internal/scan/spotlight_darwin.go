//go:build darwin

package scan

import (
	"os"
	"path/filepath"
	"slices"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/projects"
	"github.com/Blinks44/hearth/internal/sysenv"
)

func detectSpotlight(home string) *inventory.SpotlightState {
	if home == "" {
		return nil
	}
	exclusions, err := sysenv.SpotlightExclusions()
	if err != nil {
		return nil
	}
	_, found := projects.Suggest(home)
	suggested := make([]string, 0, len(found))
	for _, s := range found {
		if s.Project.Dir != "" {
			suggested = append(suggested, filepath.Clean(s.Project.Dir))
		}
	}
	return &inventory.SpotlightState{
		Home:          filepath.Clean(home),
		Exclusions:    exclusions,
		SuggestedDirs: suggested,
	}
}

func markMissingSessionDirs(sp *inventory.SpotlightState, sessions []inventory.AgentSession) {
	if sp == nil || len(sessions) == 0 {
		return
	}
	seen := map[string]bool{}
	for _, sess := range sessions {
		dir := filepath.Clean(sess.Dir)
		if dir == "" || dir == "." || !filepath.IsAbs(dir) || seen[dir] {
			continue
		}
		seen[dir] = true
		if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
			sp.MissingDirs = append(sp.MissingDirs, dir)
		}
	}
	slices.Sort(sp.MissingDirs)
}
