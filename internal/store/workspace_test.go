package store

import (
	"reflect"
	"testing"
)

func TestProjectWorkspaceHelpers(t *testing.T) {
	ws := ProjectWorkspace{
		ProjectPath:        "/Users/me/code/portal-app",
		DBService:          "postgresql@16",
		DBSource:           "brew",
		ComposeEnabled:     true,
		ComposeFile:        "compose.yaml",
		ComposeProfile:     "dev",
		WaitPorts:          []int{5432, 6379},
		WaitTimeoutSec:     25,
		Scripts:            []string{"dev", "worker"},
		LocalDomainEnabled: true,
	}
	if ws.Empty() {
		t.Fatal("expected non-empty workspace")
	}
	if got := ws.StepCount(); got != 5 {
		t.Fatalf("StepCount = %d, want 5", got)
	}

	cloned := ws.Clone()
	cloned.WaitPorts[0] = 9999
	cloned.Scripts[0] = "changed"
	if ws.WaitPorts[0] != 5432 || ws.Scripts[0] != "dev" {
		t.Fatal("Clone did not deep-copy slices")
	}

	var list []ProjectWorkspace
	list = UpsertWorkspace(list, ws)
	if len(list) != 1 {
		t.Fatalf("len = %d, want 1", len(list))
	}
	found, ok := FindWorkspace(list, "/Users/me/code/portal-app/")
	if !ok {
		t.Fatal("FindWorkspace failed with trailing slash")
	}
	if !found.Equal(ws) {
		t.Fatalf("found %+v, want %+v", found, ws)
	}

	// Clearing all steps removes the preset.
	list = UpsertWorkspace(list, ProjectWorkspace{ProjectPath: "/Users/me/code/portal-app"})
	if len(list) != 0 {
		t.Fatalf("expected empty list after clearing preset, got %d", len(list))
	}
}

func TestSettingsCloneDeepCopiesWorkspaces(t *testing.T) {
	orig := DefaultSettings()
	orig.ProjectWorkspaces = []ProjectWorkspace{
		{
			ProjectPath:    "/tmp/a",
			ComposeEnabled: true,
			WaitPorts:      []int{5432},
			Scripts:        []string{"dev"},
		},
	}
	cp := orig.Clone()
	cp.ProjectWorkspaces[0].Scripts[0] = "build"
	cp.ProjectWorkspaces[0].WaitPorts[0] = 6379
	if reflect.DeepEqual(orig.ProjectWorkspaces, cp.ProjectWorkspaces) {
		t.Fatal("Settings.Clone shared workspace slices")
	}
	if orig.ProjectWorkspaces[0].Scripts[0] != "dev" || orig.ProjectWorkspaces[0].WaitPorts[0] != 5432 {
		t.Fatal("Settings.Clone mutated original workspace")
	}
}
