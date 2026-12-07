package ops

import (
	"path/filepath"
	"strings"

	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/locales"
)

const laravelCLIWindowsScript = `$ErrorActionPreference = 'Stop'
$f = Join-Path $env:TEMP 'laravel-install.ps1'
Invoke-WebRequest -UseBasicParsing -Uri 'https://laravel.com/install.ps1' -OutFile $f
try {
    & $f
} finally {
    Remove-Item -Force -ErrorAction SilentlyContinue $f
}`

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
	return filepath.Join(dir, "laravel.exe")
}

// laravelCLIInstallSteps builds the step to install the official unified
// Laravel CLI on Windows.
func laravelCLIInstallSteps(_ sysenv.Env) ([]Step, bool) {
	return []Step{{
		Argv: []string{"powershell.exe", "-NoProfile", "-ExecutionPolicy", "Bypass", "-Command", laravelCLIWindowsScript},
		Runs: []string{"powershell", "-c", "irm https://laravel.com/install.ps1 | iex"},
		Note: locales.ProjectCreateLaravelCLIInstallNote(),
	}}, true
}
