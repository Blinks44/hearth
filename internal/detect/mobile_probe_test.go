package detect

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/sysenv"
)

func TestProbeMobileDevicesAndFlutterDoctor(t *testing.T) {
	dir := root(t)
	sdk := filepath.Join(dir, "sdk")
	adb := fakeExe(t, filepath.Join(sdk, "platform-tools", "adb"))

	m := inventory.MobileState{
		Xcodes: []inventory.XcodeApp{{Path: "/Applications/Xcode.app", Version: "16.2", Selected: true}},
		Simulators: []inventory.SimDevice{
			{UDID: "SIM-1", Name: "iPhone 16 Pro", Runtime: "iOS 18.2", State: "shutdown"},
		},
		Android: &inventory.AndroidSDK{
			Root: sdk,
			AVDs: []inventory.AndroidAVD{
				{ID: "Pixel_8_API_35", Name: "Pixel 8", API: 35, ABI: "arm64-v8a"},
				{ID: "Pixel_7_API_34", Name: "Pixel 7", API: 34, ABI: "arm64-v8a"},
			},
		},
	}

	// Static devices need zero runner calls.
	static := StaticMobileDevices(m)
	if len(static) != 3 {
		t.Fatalf("static len = %d, want 3: %+v", len(static), static)
	}

	r := &run.Fake{}
	r.Set(run.Result{Stdout: []byte(`{"devices":{"com.apple.CoreSimulator.SimRuntime.iOS-18-2":[{"udid":"SIM-1","name":"iPhone 16 Pro","state":"Booted","isAvailable":true}]}}`)},
		nil, "xcrun", "simctl", "list", "devices", "available", "-j")
	r.Set(run.Result{Stdout: []byte("List of devices attached\nemulator-5554          device product:sdk_gphone64_arm64 model:sdk_gphone64_arm64\nR5CT123456             device usb:1-1 product:dm1q model:SM_S911B\n")},
		nil, adb, "devices", "-l")
	r.Set(run.Result{Stdout: []byte("Pixel_8_API_35\nOK\n")}, nil, adb, "-s", "emulator-5554", "emu", "avd", "name")

	res := ProbeMobileDevices(t.Context(), r, sysenv.Env{"PATH=" + filepath.Dir(adb)}, m)
	if res.Err != "" {
		t.Fatalf("probe err = %q", res.Err)
	}
	byID := map[string]MobileDevice{}
	for _, d := range res.Devices {
		byID[d.ID] = d
	}
	if d := byID["R5CT123456"]; d.Kind != "physical" || d.Name != "SM S911B" || d.State != "booted" {
		t.Fatalf("physical device = %+v", d)
	}
	if d := byID["Pixel_8_API_35"]; d.State != "booted" || d.Serial != "emulator-5554" {
		t.Fatalf("booted avd = %+v", d)
	}
	if d := byID["Pixel_7_API_34"]; d.State != "shutdown" {
		t.Fatalf("stopped avd = %+v", d)
	}

	// Flutter doctor parsing.
	flutterBin := fakeExe(t, filepath.Join(dir, "flutter", "bin", "flutter"))
	r.Set(run.Result{Stdout: []byte("[✓] Flutter (Channel stable, 3.29.0)\n[!] Android toolchain - develop for Android devices\n    ! Some Android licenses not accepted.\n[✓] Xcode - develop for iOS and macOS\n[✗] Chrome - develop for the web\n")},
		nil, flutterBin, "doctor", "--no-color", "--suppress-analytics")
	doc := RunFlutterDoctor(t.Context(), r, nil, flutterBin)
	if doc.Err != "" || doc.Issues != 2 || len(doc.Checks) != 4 {
		t.Fatalf("flutter doctor = %+v", doc)
	}
	if doc.Checks[0].Status != "ok" || doc.Checks[1].Status != "warn" || doc.Checks[3].Status != "fail" {
		t.Fatalf("flutter checks = %+v", doc.Checks)
	}

	// Partial output collected before a timeout/error still preserves parsed checks.
	rPartial := &run.Fake{}
	rPartial.Set(run.Result{Stdout: []byte("[✓] Flutter (Channel stable, 3.29.0)\n[!] Android toolchain - develop for Android devices\n")},
		context.DeadlineExceeded, flutterBin, "doctor", "--no-color", "--suppress-analytics")
	partial := RunFlutterDoctor(t.Context(), rPartial, nil, flutterBin)
	if partial.Err == "" || partial.Issues != 1 || len(partial.Checks) != 2 {
		t.Fatalf("partial flutter doctor = %+v", partial)
	}
}
