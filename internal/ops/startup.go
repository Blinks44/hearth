package ops

import (
	"errors"
	"fmt"
	"os"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/locales"
)

// NoRehashPlan returns a plan that comments out a slow pyenv/rbenv init line
// in the user's shell startup file and adds the --no-rehash variant inside
// Hearth's managed block, with backup and diff preview.
func NoRehashPlan(line inventory.StartupLine) (Plan, error) {
	if line.File == "" || line.Line < 1 {
		return Plan{}, errors.New(locales.StartupLineChanged())
	}
	data, err := os.ReadFile(line.File)
	if err != nil {
		return Plan{}, fmt.Errorf("read %s: %w", line.File, err)
	}
	before := string(data)
	lines := splitLines(before)
	if line.Line > len(lines) {
		return Plan{}, errors.New(locales.StartupLineChanged())
	}
	src := lines[line.Line-1]
	culprit := sysenv.StartupCulprit(src)
	if !sysenv.SupportsNoRehash(culprit) {
		return Plan{}, errors.New(locales.StartupLineChanged())
	}
	rewritten, ok := sysenv.AddNoRehashFlag(src)
	if !ok {
		return Plan{}, errors.New(locales.StartupLineChanged())
	}
	tool := string(culprit)
	after := CommentOut(before, []int{line.Line}, tool+" --no-rehash")
	after = AddToBlock(after, rewritten)
	return Plan{
		Title:  locales.StartupNoRehashTitle(tool),
		Why:    locales.StartupNoRehashWhy(tool),
		Action: locales.StartupNoRehashAction(),
		Steps: []Step{{
			Edit: &FileEdit{
				Path:   line.File,
				Before: before,
				After:  after,
			},
		}},
		Changes: []string{locales.StartupNoRehashChange(tool)},
	}, nil
}
