//go:build darwin

package ops

import (
	"context"
	"strings"
	"testing"

	"github.com/Blinks44/hearth/internal/localtls"
	"github.com/Blinks44/hearth/internal/run"
)

func TestPatchDarwinPFConf(t *testing.T) {
	t.Parallel()
	base := strings.Join([]string{
		`scrub-anchor "com.apple/*"`,
		`nat-anchor "com.apple/*"`,
		`rdr-anchor "com.apple/*"`,
		`dummynet-anchor "com.apple/*"`,
		`anchor "com.apple/*"`,
		`load anchor "com.apple" from "/etc/pf.anchors/com.apple"`,
	}, "\n") + "\n"

	enabled := patchDarwinPFConf(base, true)
	rdrIdx := strings.Index(enabled, darwinPFMarkerRdr)
	anchorIdx := strings.Index(enabled, "\nanchor \"com.apple/*\"")
	loadIdx := strings.Index(enabled, darwinPFMarkerLoad)
	if rdrIdx < 0 || loadIdx < 0 {
		t.Fatalf("missing hearth pf markers:\n%s", enabled)
	}
	if rdrIdx > anchorIdx {
		t.Fatalf("rdr-anchor must appear before filter anchor:\n%s", enabled)
	}
	if loadIdx < anchorIdx {
		t.Fatalf("load anchor must appear at the end:\n%s", enabled)
	}

	// Idempotent re-enable.
	if again := patchDarwinPFConf(enabled, true); again != enabled {
		t.Fatalf("patchDarwinPFConf not idempotent:\ngot:\n%s\nwant:\n%s", again, enabled)
	}

	// Clean removal restores exact base.
	if removed := patchDarwinPFConf(enabled, false); removed != base {
		t.Fatalf("removed mismatch:\ngot:\n%s\nwant:\n%s", removed, base)
	}
}

func TestTrustCAPlanDarwinIsReadOnlyUntilBefore(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	fake := &run.Fake{}

	plan := TrustCAPlan(fake, dir)
	if len(plan.Steps) != 1 || plan.Steps[0].Admin {
		t.Fatalf("unexpected steps (must run security directly in Aqua session): %+v", plan.Steps)
	}
	if len(plan.Steps[0].Argv) < 4 || plan.Steps[0].Argv[0] != "/usr/bin/security" || plan.Steps[0].Argv[1] != "add-trusted-cert" {
		t.Fatalf("unexpected argv: %+v", plan.Steps[0].Argv)
	}
	// CA must NOT be created during plan construction.
	if _, err := localtls.Load(dir); err == nil {
		t.Fatalf("CA was created during TrustCAPlan construction instead of Before")
	}
	// Calling Before creates the CA.
	if err := plan.Before(context.Background()); err != nil {
		t.Fatalf("Before: %v", err)
	}
	if _, err := localtls.Load(dir); err != nil {
		t.Fatalf("CA missing after Before: %v", err)
	}
}

func TestFormatDarwinPFLaunchDaemon(t *testing.T) {
	t.Parallel()
	plist := formatDarwinPFLaunchDaemon()
	for _, want := range []string{
		"<string>" + darwinPFLaunchDaemonLabel + "</string>",
		"<string>/sbin/pfctl</string>",
		"<string>-E</string>",
		"<string>-f</string>",
		"<string>" + darwinPFConfPath + "</string>",
		"<key>RunAtLoad</key>",
		"<true/>",
	} {
		if !strings.Contains(plist, want) {
			t.Fatalf("launch daemon plist missing %q:\n%s", want, plist)
		}
	}
}

func TestStandardPortsPlanDarwinUsesLaunchDaemon(t *testing.T) {
	t.Parallel()
	setup := SetupStandardPortsPlan(&run.Fake{}, "", 18080, 18443)
	if len(setup.Steps) != 1 || !setup.Steps[0].Admin {
		t.Fatalf("expected single admin step, got %+v", setup.Steps)
	}
	argv := strings.Join(setup.Steps[0].Argv, " ")
	if !strings.Contains(argv, darwinPFLaunchDaemonPath) || !strings.Contains(argv, darwinPFAnchorPath) {
		t.Fatalf("setup step missing pf anchor or launch daemon path: %s", argv)
	}
	remove := RemoveStandardPortsPlan(&run.Fake{}, "")
	if len(remove.Steps) != 1 || !remove.Steps[0].Admin {
		t.Fatalf("expected single admin step for remove, got %+v", remove.Steps)
	}
	rmArgv := strings.Join(remove.Steps[0].Argv, " ")
	if !strings.Contains(rmArgv, darwinPFLaunchDaemonPath) || !strings.Contains(rmArgv, "bootout") {
		t.Fatalf("remove step missing launch daemon cleanup: %s", rmArgv)
	}
}
