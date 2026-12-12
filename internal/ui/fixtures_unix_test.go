//go:build !windows

package ui

import (
	"os"
	"testing"
)

const gitFixtureName = "git"

func brokenSkillLink(t *testing.T, link, target string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
}
