package ops

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Blinks44/hearth/internal/inventory"
)

func TestNoRehashPlan(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	rc := filepath.Join(dir, ".zshrc")
	before := "export PATH=\"$HOME/bin:$PATH\"\neval \"$(pyenv init -)\"\n"
	if err := os.WriteFile(rc, []byte(before), 0o600); err != nil {
		t.Fatal(err)
	}

	plan, err := NoRehashPlan(inventory.StartupLine{File: rc, Line: 2, Text: `eval "$(pyenv init -)"`})
	if err != nil {
		t.Fatalf("NoRehashPlan: %v", err)
	}
	if len(plan.Steps) != 1 || plan.Steps[0].Edit == nil {
		t.Fatalf("expected 1 file edit step, got %+v", plan.Steps)
	}
	after := plan.Steps[0].Edit.After
	if !strings.Contains(after, `# hearth:`) || !strings.Contains(after, `eval "$(pyenv init -)"`) {
		t.Fatalf("expected original line to be commented out:\n%s", after)
	}
	if !strings.Contains(after, BlockStart) || !strings.Contains(after, `eval "$(pyenv init - --no-rehash)"`) {
		t.Fatalf("expected --no-rehash line inside Hearth block:\n%s", after)
	}
}
