package ui

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// TestReactiveBudgetsMajorScreens mounts Hearth's primary screens and asserts
// zero untracked signal reads, zero owned signal writes in component bodies or
// memos/effects, and zero static effects.
func TestReactiveBudgetsMajorScreens(t *testing.T) {
	routes := []struct {
		name string
		path string
	}{
		{"overview", overview.path},
		{"projects", projectsPage.path},
		{"issues", problemsPage},
		{"updates", updatesPage},
		{"docker", "/tools/docker"},
		{"kube", kubePage},
		{"servers", serversPage},
		{"databases", "/tools/databases"},
		{"ports", portsPage},
		{"api", apiPage},
		{"agents", "/ai/agents"},
		{"skills", skillsPage},
		{"mcp", mcpPage},
		{"resources", resourcesPage},
		{"cleanup", cleanupPage},
		{"path", pathPage},
		{"packages", "/system/packages"},
		{"settings", settings.path},
		{"git", gitPage},
		{"editors", editorsPage},
		{"cli", cliPage},
		{"mobile", mobilePage},
		{"models", modelsPage},
		{"instructions", instructionsPage},
		{"quotas", quotasPage},
		{"usage", usagePage},
		{"node", "/tools/node"},
		{"python", "/tools/python"},
		{"go", "/tools/go"},
		{"rust", "/tools/rust"},
	}

	for _, tc := range routes {
		t.Run(tc.name, func(t *testing.T) {
			a := NewApp()
			a.Home = home
			a.Snapshot = found("node", "python", "go", "rust", "docker", "kubectl", "git")
			a.router.Push(tc.path)
			tt := ui.NewTester(a.View, 1280, 820)
			a.NotifyAll()
			tt.Advance(time.Second)
			tt.Resize(1000, 680)
			tt.Advance(time.Second)

			if got := tt.Untracked(); len(got) > 0 {
				t.Errorf("%s: untracked signal reads (%d): %v", tc.name, len(got), got)
			}
			if got := tt.OwnedWrites(); len(got) > 0 {
				t.Errorf("%s: owned signal writes (%d): %v", tc.name, len(got), got)
			}
			if got := tt.StaticEffects(); len(got) > 0 {
				t.Errorf("%s: static effects (%d): %v", tc.name, len(got), got)
			}
		})
	}
}
