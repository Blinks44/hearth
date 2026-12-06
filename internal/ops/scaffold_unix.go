//go:build !windows

package ops

import (
	"path/filepath"
	"strings"

	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/locales"
)

// laravelCLIScript downloads Laravel's official unified CLI installer to a
// temporary file and executes it rather than piping curl into sh, so a partial
// download never runs half a script.
const laravelCLIScript = `set -e
f=$(mktemp)
trap 'rm -f "$f"' EXIT
if command -v curl >/dev/null 2>&1; then curl -fsSL -o "$f" https://laravel.com/install.sh
else wget -qO "$f" https://laravel.com/install.sh; fi
sh "$f"`

func laravelBinDir(home string) string {
	if strings.TrimSpace(home) == "" {
		return ""
	}
	return filepath.Join(home, ".laravel", "bin")
}

func laravelBinPath(home string) string {
	dir := laravelBinDir(home)
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, "laravel")
}

// laravelCLIInstallSteps builds the step to install the official unified
// Laravel CLI into ~/.laravel/bin. The upstream installer itself configures
// shell startup files (~/.config/laravel-cli/env.sh), and the subsequent
// scaffold step invokes the explicit binary path directly, so Hearth must not
// schedule overlapping rc-file edits that would trip the preview hash check.
func laravelCLIInstallSteps(_ sysenv.Env) ([]Step, bool) {
	return []Step{{
		Argv: []string{"/bin/sh", "-c", laravelCLIScript},
		Runs: []string{"curl", "-fsSL", "https://laravel.com/install.sh", "|", "sh"},
		Note: locales.ProjectCreateLaravelCLIInstallNote(),
	}}, true
}
