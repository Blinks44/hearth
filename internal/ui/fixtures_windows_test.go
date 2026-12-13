package ui

import (
	"testing"

	"github.com/Blinks44/hearth/internal/run"
)

const gitFixtureName = "git.exe"

// Scoop and Hearth can use directory junctions without symlink privileges.
func brokenSkillLink(t *testing.T, link, target string) {
	t.Helper()
	res, err := (run.Exec{}).Run(t.Context(), run.Cmd{Args: []string{"cmd.exe", "/d", "/c", "mklink", "/J", link, target}})
	if err != nil || res.ExitCode != 0 {
		t.Fatalf("create junction: %v, exit %d: %s", err, res.ExitCode, res.Stderr)
	}
}
