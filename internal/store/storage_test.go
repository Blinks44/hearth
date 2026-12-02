package store

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestDeduplicateProjectsAndDirSize(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	realProj := filepath.Join(dir, "real-app")
	if err := os.MkdirAll(realProj, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(realProj, "data.bin"), make([]byte, 2048), 0o600); err != nil {
		t.Fatal(err)
	}
	linkProj := filepath.Join(dir, "link-app")
	if err := os.Symlink(realProj, linkProj); err != nil {
		t.Skip("symlinks unavailable:", err)
	}

	got, removed := DeduplicateProjects([]Project{
		{Path: realProj + string(filepath.Separator)},
		{Path: linkProj, Kube: &KubeLink{Context: "dev", Namespace: "app"}},
		{Path: ""},
	})
	if removed != 2 || len(got) != 1 {
		t.Fatalf("got %d projects (removed %d), want 1 (removed 2): %+v", len(got), removed, got)
	}
	if got[0].Kube == nil || got[0].Kube.Context != "dev" {
		t.Fatalf("expected KubeLink preserved from duplicate entry, got %+v", got[0].Kube)
	}

	if sz := DirSize(context.Background(), realProj); sz != 2048 {
		t.Fatalf("DirSize = %d, want 2048", sz)
	}
}
