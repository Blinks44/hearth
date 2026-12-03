package ops

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/locales"
)

// RemoveAndroidImagePlan returns the plan that removes an unused Android
// emulator system image through sdkmanager when available, or as its folder.
// It refuses when any AVD still references the image.
func RemoveAndroidImagePlan(sdkRoot string, img inventory.AndroidPart, env sysenv.Env, detect Detect) (Plan, error) {
	if len(img.AVDs) > 0 {
		return Plan{}, errors.New(locales.MobileRemoveImageInUse())
	}
	if img.Path == "" || !filepath.IsAbs(img.Path) {
		return Plan{}, ErrNoFix
	}
	p := Plan{
		Title:   locales.MobileRemoveImageTitle(img.API),
		Why:     locales.MobileRemoveImageWhy(),
		Changes: []string{"− " + cmp.Or(img.Name, img.Path)},
	}
	if sdkmgr := findSDKManager(sdkRoot, env); sdkmgr != "" && img.Name != "" {
		pkg := "system-images;" + strings.ReplaceAll(filepath.ToSlash(img.Name), "/", ";")
		p.Steps = []Step{sdkmanagerUninstallStep(sdkmgr, sdkRoot, pkg)}
	} else {
		p.Steps = []Step{{Remove: img.Path, Timeout: cleanupTimeout}}
		p.Notes = []Note{{Title: locales.CleanupRemoveNote(), Text: locales.CleanupRemoveNoteText()}}
	}
	if detect != nil {
		p.Verify = func(ctx context.Context) (string, error) {
			st, err := detect(ctx)
			if err != nil {
				return "", err
			}
			if st.Mobile != nil && st.Mobile.Android != nil {
				for _, cur := range st.Mobile.Android.Images {
					if cur.Path == img.Path {
						return "", errors.New(locales.MobileRemoveImageCheckFail(img.API))
					}
				}
			}
			return locales.MobileRemoveImageCheckOk(img.API), nil
		}
	}
	return p, nil
}

// AcceptAndroidLicensesPlan returns a confirmed plan that runs
// `sdkmanager --licenses` and accepts pending Android SDK license prompts.
func AcceptAndroidLicensesPlan(sdkRoot string, env sysenv.Env, detect Detect) (Plan, error) {
	if sdkRoot == "" || !filepath.IsAbs(sdkRoot) {
		return Plan{}, ErrNoFix
	}
	sdkmgr := findSDKManager(sdkRoot, env)
	if sdkmgr == "" {
		return Plan{}, ErrNoFix
	}
	p := Plan{
		Title:   locales.MobileAndroidLicensesTitle(),
		Why:     locales.MobileAndroidLicensesWhy(),
		Action:  locales.MobileAndroidLicensesAction(),
		Steps:   []Step{sdkmanagerLicensesStep(sdkmgr, sdkRoot)},
		Notes:   []Note{{Title: locales.MobileAndroidLicensesNote(), Text: locales.MobileAndroidLicensesNoteText()}},
		Changes: []string{locales.MobileAndroidLicensesChange(filepath.Join(sdkRoot, "licenses"))},
	}
	if detect != nil {
		p.Verify = func(ctx context.Context) (string, error) {
			st, err := detect(ctx)
			if err != nil {
				return "", err
			}
			if st.Mobile != nil && st.Mobile.Android != nil && st.Mobile.Android.LicensesAccepted {
				return locales.MobileAndroidLicensesCheckOk(), nil
			}
			return "", errors.New(locales.MobileAndroidLicensesCheckFail())
		}
	}
	return p, nil
}

// StartAVD launches an Android Virtual Device detached so the emulator window
// stays open independently of Hearth.
func StartAVD(env sysenv.Env, sdkRoot, avdID string) error {
	if avdID == "" || strings.HasPrefix(avdID, "-") || hasControlChars(avdID) {
		return fmt.Errorf("invalid AVD name: %q", avdID)
	}
	emu := findAndroidEmulator(sdkRoot, env)
	if emu == "" {
		return errors.New("android emulator binary not found")
	}
	return run.StartDetached([]string{emu, "-avd", avdID}, env)
}

// StopAVD stops a running Android emulator via `adb -s <serial> emu kill`.
func StopAVD(ctx context.Context, r run.Runner, env sysenv.Env, sdkRoot, serial string) error {
	if r == nil {
		return errors.New("no command runner")
	}
	if !strings.HasPrefix(serial, "emulator-") || hasControlChars(serial) {
		return fmt.Errorf("invalid emulator serial: %q", serial)
	}
	adb := findADBTool(sdkRoot, env)
	if adb == "" {
		return errors.New("adb not found")
	}
	res, err := r.Run(ctx, run.Cmd{Args: []string{adb, "-s", serial, "emu", "kill"}, Env: env, Timeout: 10 * time.Second})
	if err != nil {
		return fmt.Errorf("stop AVD %s: %w", serial, err)
	}
	if res.ExitCode != 0 {
		msg := strings.TrimSpace(string(res.Stderr))
		if msg == "" {
			msg = strings.TrimSpace(string(res.Stdout))
		}
		if msg == "" {
			msg = fmt.Sprintf("adb exited with code %d", res.ExitCode)
		}
		return fmt.Errorf("stop AVD %s: %s", serial, msg)
	}
	return nil
}

// findSDKManager finds Android's sdkmanager inside sdkRoot or on PATH.
func findSDKManager(sdkRoot string, env sysenv.Env) string {
	if sdkRoot != "" {
		candidates := []string{filepath.Join(sdkRoot, "cmdline-tools", "latest", "bin", sdkmanagerExe)}
		globbed, _ := filepath.Glob(filepath.Join(sdkRoot, "cmdline-tools", "*", "bin", sdkmanagerExe))
		candidates = append(candidates, globbed...)
		for _, p := range candidates {
			if info, err := os.Stat(p); err == nil && !info.IsDir() {
				return p
			}
		}
	}
	if paths := sysenv.LookPathAll("sdkmanager", env); len(paths) > 0 {
		return paths[0]
	}
	return ""
}

func findAndroidEmulator(sdkRoot string, env sysenv.Env) string {
	if sdkRoot != "" {
		p := filepath.Join(sdkRoot, "emulator", emulatorExe)
		if info, err := os.Stat(p); err == nil && !info.IsDir() {
			return p
		}
	}
	if paths := sysenv.LookPathAll("emulator", env); len(paths) > 0 {
		return paths[0]
	}
	return ""
}

func findADBTool(sdkRoot string, env sysenv.Env) string {
	if sdkRoot != "" {
		p := filepath.Join(sdkRoot, "platform-tools", adbExe)
		if info, err := os.Stat(p); err == nil && !info.IsDir() {
			return p
		}
	}
	if paths := sysenv.LookPathAll("adb", env); len(paths) > 0 {
		return paths[0]
	}
	return ""
}
