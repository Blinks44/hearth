//go:build !windows

package ops

import "strings"

const (
	sdkmanagerExe = "sdkmanager"
	emulatorExe   = "emulator"
	adbExe        = "adb"
)

func sdkmanagerUninstallStep(sdkmgr, sdkRoot, pkg string) Step {
	argv := []string{sdkmgr}
	if sdkRoot != "" {
		argv = append(argv, "--sdk_root="+sdkRoot)
	}
	argv = append(argv, "--uninstall", pkg)
	return Step{Argv: argv, Timeout: cleanupTimeout}
}

func sdkmanagerLicensesStep(sdkmgr, sdkRoot string) Step {
	argv := []string{sdkmgr}
	if sdkRoot != "" {
		argv = append(argv, "--sdk_root="+sdkRoot)
	}
	argv = append(argv, "--licenses")
	return Step{
		Argv:    argv,
		Stdin:   strings.Repeat("y\n", 40),
		Timeout: cleanupTimeout,
	}
}
