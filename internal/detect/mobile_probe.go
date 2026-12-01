package detect

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/sysenv"
)

// MobileDevice is a connected physical device, iOS Simulator, or Android AVD
// with live running state when probed on demand.
type MobileDevice struct {
	ID       string // UDID (iOS sim), AVD ID (Android AVD), or ADB serial (physical)
	Serial   string // live ADB serial when booted/connected (e.g. "emulator-5554")
	Name     string
	Platform string // "iOS" or "Android"
	Kind     string // "physical", "ios-sim", "android-avd"
	Runtime  string // e.g. "iOS 18.2" or "API 35 · arm64-v8a"
	State    string // "booted", "shutdown", "offline", "unauthorized"
}

// MobileDevicesResult holds the merged static and live mobile devices.
type MobileDevicesResult struct {
	Devices []MobileDevice
	Err     string
}

// FlutterDoctorCheck is one parsed section line from `flutter doctor`.
type FlutterDoctorCheck struct {
	Status  string // "ok", "warn", "fail"
	Summary string
}

// FlutterDoctorResult holds the parsed summary and raw output of `flutter doctor`.
type FlutterDoctorResult struct {
	Checks []FlutterDoctorCheck
	Issues int
	Output string
	Err    string
}

// StaticMobileDevices converts passively discovered simulators and AVDs into
// MobileDevice entries without spawning any subprocesses.
func StaticMobileDevices(m inventory.MobileState) []MobileDevice {
	var out []MobileDevice
	for _, s := range m.Simulators {
		state := s.State
		if state == "" {
			state = "shutdown"
		}
		out = append(out, MobileDevice{
			ID:       s.UDID,
			Name:     s.Name,
			Platform: "iOS",
			Kind:     "ios-sim",
			Runtime:  s.Runtime,
			State:    state,
		})
	}
	if m.Android != nil {
		for _, avd := range m.Android.AVDs {
			out = append(out, MobileDevice{
				ID:       avd.ID,
				Name:     avd.Name,
				Platform: "Android",
				Kind:     "android-avd",
				Runtime:  formatAVDRuntime(avd),
				State:    "shutdown",
			})
		}
	}
	sortMobileDevices(out)
	return out
}

// ProbeMobileDevices queries live device status on demand via `adb devices -l`
// (when adb is present) and `xcrun simctl list devices available -j` (on macOS
// when Xcode is installed), merging them with passively discovered AVDs.
func ProbeMobileDevices(ctx context.Context, r run.Runner, env sysenv.Env, m inventory.MobileState) MobileDevicesResult {
	var out []MobileDevice
	var errs []string

	iosSims, iosErr := probeIOSSimulators(ctx, r, env, m)
	if iosErr != "" {
		errs = append(errs, iosErr)
	}
	if len(iosSims) > 0 {
		out = append(out, iosSims...)
	} else {
		for _, s := range m.Simulators {
			state := s.State
			if state == "" {
				state = "shutdown"
			}
			out = append(out, MobileDevice{
				ID:       s.UDID,
				Name:     s.Name,
				Platform: "iOS",
				Kind:     "ios-sim",
				Runtime:  s.Runtime,
				State:    state,
			})
		}
	}

	androidDevices, androidErr := probeAndroidDevices(ctx, r, env, m.Android)
	if androidErr != "" {
		errs = append(errs, androidErr)
	}
	out = append(out, androidDevices...)

	sortMobileDevices(out)
	return MobileDevicesResult{
		Devices: out,
		Err:     strings.Join(errs, "; "),
	}
}

func probeAndroidDevices(ctx context.Context, r run.Runner, env sysenv.Env, sdk *inventory.AndroidSDK) ([]MobileDevice, string) {
	var avds []MobileDevice
	avdIndex := map[string]int{}
	if sdk != nil {
		for _, avd := range sdk.AVDs {
			avdIndex[avd.ID] = len(avds)
			avds = append(avds, MobileDevice{
				ID:       avd.ID,
				Name:     avd.Name,
				Platform: "Android",
				Kind:     "android-avd",
				Runtime:  formatAVDRuntime(avd),
				State:    "shutdown",
			})
		}
	}
	if r == nil {
		return avds, ""
	}
	adb := findADB(sdk, env)
	if adb == "" {
		return avds, ""
	}
	res, err := r.Run(ctx, run.Cmd{Args: []string{adb, "devices", "-l"}, Env: env, Timeout: 4 * time.Second})
	if err != nil {
		return avds, err.Error()
	}
	if res.ExitCode != 0 {
		msg := strings.TrimSpace(string(res.Stderr))
		if msg == "" {
			msg = "adb exited with code " + strconv.Itoa(res.ExitCode)
		}
		return avds, msg
	}
	var physical []MobileDevice
	for line := range strings.SplitSeq(string(res.Stdout), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "List of devices") || strings.HasPrefix(line, "*") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		serial, rawState := fields[0], fields[1]
		if strings.HasPrefix(serial, "emulator-") {
			if rawState != "device" {
				continue
			}
			avdID := probeEmulatorAVDName(ctx, r, env, adb, serial)
			if idx, ok := avdIndex[avdID]; ok {
				avds[idx].State = "booted"
				avds[idx].Serial = serial
			} else {
				name := avdID
				if name == "" {
					name = serial
				}
				avds = append(avds, MobileDevice{
					ID:       name,
					Serial:   serial,
					Name:     strings.ReplaceAll(name, "_", " "),
					Platform: "Android",
					Kind:     "android-avd",
					Runtime:  serial,
					State:    "booted",
				})
			}
			continue
		}
		state := "booted"
		switch rawState {
		case "offline":
			state = "offline"
		case "unauthorized":
			state = "unauthorized"
		}
		model := serial
		for _, f := range fields[2:] {
			if v, ok := strings.CutPrefix(f, "model:"); ok && v != "" {
				model = strings.ReplaceAll(v, "_", " ")
				break
			}
		}
		physical = append(physical, MobileDevice{
			ID:       serial,
			Serial:   serial,
			Name:     model,
			Platform: "Android",
			Kind:     "physical",
			Runtime:  serial,
			State:    state,
		})
	}
	return append(physical, avds...), ""
}

func probeEmulatorAVDName(ctx context.Context, r run.Runner, env sysenv.Env, adb, serial string) string {
	res, err := r.Run(ctx, run.Cmd{Args: []string{adb, "-s", serial, "emu", "avd", "name"}, Env: env, Timeout: 2 * time.Second})
	if err != nil || res.ExitCode != 0 {
		return ""
	}
	for line := range strings.SplitSeq(string(res.Stdout), "\n") {
		line = strings.TrimSpace(line)
		if line != "" && line != "OK" {
			return line
		}
	}
	return ""
}

func findADB(sdk *inventory.AndroidSDK, env sysenv.Env) string {
	if sdk != nil && sdk.Root != "" {
		for _, name := range []string{"adb", "adb.exe"} {
			p := filepath.Join(sdk.Root, "platform-tools", name)
			if info, err := os.Stat(p); err == nil && !info.IsDir() {
				return p
			}
		}
	}
	if paths := sysenv.LookPathAll("adb", env); len(paths) > 0 {
		return paths[0]
	}
	return ""
}

func formatAVDRuntime(avd inventory.AndroidAVD) string {
	var parts []string
	if avd.API > 0 {
		parts = append(parts, "API "+strconv.Itoa(avd.API))
	}
	if avd.ABI != "" {
		parts = append(parts, avd.ABI)
	}
	return strings.Join(parts, " · ")
}

func sortMobileDevices(list []MobileDevice) {
	kindOrder := func(k string) int {
		switch k {
		case "physical":
			return 0
		case "ios-sim":
			return 1
		default:
			return 2
		}
	}
	slices.SortStableFunc(list, func(a, b MobileDevice) int {
		aBoot := a.State == "booted"
		bBoot := b.State == "booted"
		if aBoot != bBoot {
			if aBoot {
				return -1
			}
			return 1
		}
		if ka, kb := kindOrder(a.Kind), kindOrder(b.Kind); ka != kb {
			return ka - kb
		}
		if a.Runtime != b.Runtime {
			return strings.Compare(b.Runtime, a.Runtime)
		}
		return strings.Compare(a.Name, b.Name)
	})
}

// RunFlutterDoctor executes `flutter doctor --no-color --suppress-analytics`
// on demand and parses its status lines into a compact summary alongside the
// raw output, preserving any checks already printed if the command fails or times out.
func RunFlutterDoctor(ctx context.Context, r run.Runner, env sysenv.Env, flutterBin string) FlutterDoctorResult {
	if r == nil || flutterBin == "" {
		return FlutterDoctorResult{Err: "flutter is not installed"}
	}
	res, err := r.Run(ctx, run.Cmd{
		Args:      []string{flutterBin, "doctor", "--no-color", "--suppress-analytics"},
		Env:       env,
		Timeout:   60 * time.Second,
		MaxOutput: 256 * 1024,
	})
	raw := strings.TrimSpace(string(res.Stdout))
	if se := strings.TrimSpace(string(res.Stderr)); se != "" {
		if raw != "" {
			raw += "\n" + se
		} else {
			raw = se
		}
	}
	out := FlutterDoctorResult{Output: raw}
	for line := range strings.SplitSeq(raw, "\n") {
		trimmed := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(trimmed, "[✓] "), strings.HasPrefix(trimmed, "[√] "):
			summary := strings.TrimSpace(trimmed[len("[✓] "):])
			if strings.HasPrefix(trimmed, "[√] ") {
				summary = strings.TrimSpace(trimmed[len("[√] "):])
			}
			out.Checks = append(out.Checks, FlutterDoctorCheck{Status: "ok", Summary: summary})
		case strings.HasPrefix(trimmed, "[!] "):
			out.Checks = append(out.Checks, FlutterDoctorCheck{Status: "warn", Summary: strings.TrimSpace(trimmed[len("[!] "):])})
			out.Issues++
		case strings.HasPrefix(trimmed, "[✗] "), strings.HasPrefix(trimmed, "[×] "), strings.HasPrefix(trimmed, "[X] "):
			_, after, _ := strings.Cut(trimmed, "] ")
			summary := strings.TrimSpace(after)
			out.Checks = append(out.Checks, FlutterDoctorCheck{Status: "fail", Summary: summary})
			out.Issues++
		}
	}
	if err != nil {
		out.Err = err.Error()
		return out
	}
	if res.ExitCode != 0 && len(out.Checks) == 0 && out.Err == "" {
		out.Err = "flutter doctor exited with code " + strconv.Itoa(res.ExitCode)
	}
	return out
}
