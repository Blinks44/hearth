//go:build windows

package ops

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Blinks44/hearth/internal/localtls"
	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/locales"
)

func windowsHostsPath() string {
	root := os.Getenv("SystemRoot")
	if root == "" {
		root = `C:\Windows`
	}
	return filepath.Join(root, "System32", "drivers", "etc", "hosts")
}

func checkLocalDomainSystem(_ context.Context, _ run.Runner, _ string, testHosts []string) LocalDomainSystemStatus {
	st := LocalDomainSystemStatus{
		// Windows allows binding 127.0.0.1:80 and 127.0.0.1:443 without elevation when free.
		StandardPortsReady:         true,
		StandardPortsNeedElevation: false,
		TestZoneUsesHosts:          true,
	}
	if data, err := os.ReadFile(windowsHostsPath()); err == nil {
		st.TestZoneReady = HostsBlockHasAll(string(data), testHosts)
	}
	return st
}

// TrustCAPlan installs Hearth's local Root CA into the CurrentUser Root store
// via certutil without requiring UAC elevation.
func TrustCAPlan(runner run.Runner, certsDir string) Plan {
	certPath, _ := localtls.CAPaths(certsDir)
	return Plan{
		Title:  locales.LocalDomainTrustCATitle(),
		Why:    locales.LocalDomainTrustCAWhy(),
		Action: locales.LocalDomainTrustCAAction(),
		Before: func(context.Context) error {
			_, err := localtls.LoadOrCreate(certsDir)
			return err
		},
		Steps: []Step{{
			Argv:    []string{"certutil.exe", "-addstore", "-user", "Root", certPath},
			Timeout: 60 * time.Second,
		}},
		Changes: []string{locales.LocalDomainTrustCAChange()},
		Verify: func(ctx context.Context) (string, error) {
			st := localtls.CheckTrust(ctx, runner, certsDir)
			if !st.Trusted {
				return "", errors.New("local CA is not yet reported as trusted in the user Root store")
			}
			return locales.LocalDomainTrustCAVerified(), nil
		},
	}
}

// UntrustCAPlan removes Hearth's local Root CA from the CurrentUser Root store.
func UntrustCAPlan(runner run.Runner, certsDir string) Plan {
	sha1 := ""
	if ca, err := localtls.Load(certsDir); err == nil {
		sha1 = ca.SHA1Fingerprint
	}
	return Plan{
		Title:  locales.LocalDomainUntrustCATitle(),
		Why:    locales.LocalDomainUntrustCAWhy(),
		Action: locales.LocalDomainUntrustCAAction(),
		Before: func(context.Context) error {
			if sha1 == "" {
				return errors.New("local CA certificate was not found")
			}
			return nil
		},
		Steps: []Step{{
			Argv:    []string{"certutil.exe", "-delstore", "-user", "Root", sha1},
			Timeout: 30 * time.Second,
		}},
		Changes: []string{locales.LocalDomainUntrustCAChange()},
		Verify: func(ctx context.Context) (string, error) {
			st := localtls.CheckTrust(ctx, runner, certsDir)
			if st.Trusted {
				return "", errors.New("local CA is still present in the user Root store")
			}
			return locales.LocalDomainUntrustCAVerified(), nil
		},
	}
}

// SetupStandardPortsPlan is a no-op on Windows because binding 127.0.0.1:80/443
// needs no OS configuration.
func SetupStandardPortsPlan(_ run.Runner, _ string, _, _ int) Plan {
	return Plan{
		Title:   locales.LocalDomainPortsTitle(),
		Why:     locales.LocalDomainPortsWhy(),
		Action:  locales.LocalDomainPortsAction(),
		Changes: []string{locales.LocalDomainPortsChange()},
	}
}

// RemoveStandardPortsPlan is a no-op on Windows.
func RemoveStandardPortsPlan(_ run.Runner, _ string) Plan {
	return Plan{
		Title:   locales.LocalDomainPortsResetTitle(),
		Why:     locales.LocalDomainPortsResetWhy(),
		Action:  locales.LocalDomainPortsResetAction(),
		Changes: []string{locales.LocalDomainPortsResetChange()},
	}
}

// SetupTestZonePlan updates Hearth's managed block in the Windows hosts file via UAC.
func SetupTestZonePlan(_ run.Runner, _ int, hosts []string) Plan {
	hostsPath := windowsHostsPath()
	stamp := strconv.FormatInt(time.Now().UnixNano(), 10)
	staged := filepath.Join(os.TempDir(), "hearth-hosts-"+stamp+".txt")
	clean := normalizeTestHosts(hosts)

	psCmd := fmt.Sprintf(
		"$dst='%s'; $bak=$dst+'.hearth.bak'; if (!(Test-Path $bak)) { Copy-Item -LiteralPath $dst -Destination $bak }; Copy-Item -LiteralPath '%s' -Destination $dst -Force",
		escapePS(hostsPath),
		escapePS(staged),
	)
	step := runAs("powershell.exe", []string{"-NoProfile", "-NonInteractive", "-Command", psCmd})
	step.Runs = []string{"Copy-Item", staged, hostsPath}
	step.Timeout = 60 * time.Second

	return Plan{
		Title:  locales.LocalDomainTestSetupTitle(),
		Why:    locales.LocalDomainTestSetupWhy(),
		Action: locales.LocalDomainTestSetupAction(),
		Before: func(context.Context) error {
			existing, err := os.ReadFile(hostsPath)
			if err != nil {
				return fmt.Errorf("read %s: %w", hostsPath, err)
			}
			updated := FormatHostsBlock(string(existing), clean)
			return os.WriteFile(staged, []byte(updated), 0o600)
		},
		Cleanup: func() {
			_ = os.Remove(staged)
		},
		Steps:   []Step{step},
		Notes:   []Note{AdminNote()},
		Changes: []string{locales.LocalDomainTestSetupChange()},
		Verify: func(ctx context.Context) (string, error) {
			if len(clean) == 0 {
				return locales.LocalDomainTestSetupVerified(), nil
			}
			st := checkLocalDomainSystem(ctx, nil, "", clean)
			if !st.TestZoneReady {
				return "", errors.New("windows hosts file does not contain the expected Hearth block")
			}
			return locales.LocalDomainTestSetupVerified(), nil
		},
	}
}

// RemoveTestZonePlan removes Hearth's managed block from the Windows hosts file via UAC.
func RemoveTestZonePlan(_ run.Runner) Plan {
	hostsPath := windowsHostsPath()
	stamp := strconv.FormatInt(time.Now().UnixNano(), 10)
	staged := filepath.Join(os.TempDir(), "hearth-hosts-rm-"+stamp+".txt")

	psCmd := fmt.Sprintf(
		"Copy-Item -LiteralPath '%s' -Destination '%s' -Force",
		escapePS(staged),
		escapePS(hostsPath),
	)
	step := runAs("powershell.exe", []string{"-NoProfile", "-NonInteractive", "-Command", psCmd})
	step.Runs = []string{"Copy-Item", staged, hostsPath}
	step.Timeout = 60 * time.Second

	return Plan{
		Title:  locales.LocalDomainTestResetTitle(),
		Why:    locales.LocalDomainTestResetWhy(),
		Action: locales.LocalDomainTestResetAction(),
		Before: func(context.Context) error {
			existing, err := os.ReadFile(hostsPath)
			if err != nil {
				return fmt.Errorf("read %s: %w", hostsPath, err)
			}
			updated := FormatHostsBlock(string(existing), nil)
			return os.WriteFile(staged, []byte(updated), 0o600)
		},
		Cleanup: func() {
			_ = os.Remove(staged)
		},
		Steps:   []Step{step},
		Notes:   []Note{AdminNote()},
		Changes: []string{locales.LocalDomainTestResetChange()},
		Verify: func(context.Context) (string, error) {
			data, err := os.ReadFile(hostsPath)
			if err == nil && HostsBlockHasAll(string(data), nil) {
				return "", errors.New("hearth block still present in hosts file")
			}
			return locales.LocalDomainTestResetVerified(), nil
		},
	}
}

func escapePS(s string) string {
	return strings.ReplaceAll(s, "'", "''")
}
