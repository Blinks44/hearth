//go:build linux

package ops

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Blinks44/hearth/internal/localtls"
	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/locales"
)

const linuxHostsPath = "/etc/hosts"

func checkLocalDomainSystem(ctx context.Context, runner run.Runner, exePath string, testHosts []string) LocalDomainSystemStatus {
	st := LocalDomainSystemStatus{
		StandardPortsNeedElevation: true,
		TestZoneUsesHosts:          true,
	}
	if runner == nil {
		runner = run.Exec{}
	}
	if resolved := resolveRealExe(exePath); resolved != "" {
		if getcap := findLinuxBin("getcap", "/usr/sbin/getcap", "/sbin/getcap", "/usr/bin/getcap"); getcap != "" {
			if res, err := runner.Run(ctx, run.Cmd{Args: []string{getcap, resolved}, Timeout: 3 * time.Second}); err == nil && res.ExitCode == 0 {
				if strings.Contains(string(res.Stdout), "cap_net_bind_service") {
					st.StandardPortsReady = true
					st.StandardPortsNeedRestart = !processHasCapNetBind()
				}
			}
		}
	}
	if data, err := os.ReadFile(linuxHostsPath); err == nil {
		st.TestZoneReady = HostsBlockHasAll(string(data), testHosts)
	}
	return st
}

// processHasCapNetBind reports whether the current Linux process already holds
// CAP_NET_BIND_SERVICE (bit 10) in its effective capability set.
// File capabilities applied via setcap take effect on the next execve (restart).
func processHasCapNetBind() bool {
	data, err := os.ReadFile("/proc/self/status")
	if err != nil {
		return false
	}
	return parseCapEffHasNetBind(string(data))
}

func parseCapEffHasNetBind(status string) bool {
	const capNetBindBit = uint64(1) << 10 // CAP_NET_BIND_SERVICE
	for line := range strings.SplitSeq(status, "\n") {
		raw, ok := strings.CutPrefix(line, "CapEff:")
		if !ok {
			continue
		}
		v, err := strconv.ParseUint(strings.TrimSpace(raw), 16, 64)
		return err == nil && v&capNetBindBit != 0
	}
	return false
}

// TrustCAPlan installs Hearth's local Root CA into the Linux system trust store
// (and into ~/.pki/nssdb if certutil is available for Chromium/Chrome).
func TrustCAPlan(runner run.Runner, certsDir string) Plan {
	certPath, _ := localtls.CAPaths(certsDir)
	anchorPath, updateBin, updateArgs := detectLinuxCATrustTool()

	var steps []Step
	if updateBin != "" {
		script := `set -e
/bin/mkdir -p "$(/usr/bin/dirname "$2")"
/usr/bin/install -m 0644 "$1" "$2"
shift 2
"$@"`
		argv := append([]string{"/bin/sh", "-c", script, "_", certPath, anchorPath, updateBin}, updateArgs...)
		runs := append([]string{"install", "-m", "0644", certPath, anchorPath, "&&", updateBin}, updateArgs...)
		steps = append(steps, Step{
			Argv:    argv,
			Runs:    runs,
			Admin:   true,
			Timeout: 60 * time.Second,
		})
	}
	if nssStep, ok := linuxNSSInstallStep(certPath); ok {
		steps = append(steps, nssStep)
	}

	notes := []Note{AdminNote()}
	if hasLinuxFirefox() {
		notes = append(notes, Note{Title: "Firefox", Text: locales.LocalDomainNoteFirefoxNSS()})
	}

	return Plan{
		Title:  locales.LocalDomainTrustCATitle(),
		Why:    locales.LocalDomainTrustCAWhy(),
		Action: locales.LocalDomainTrustCAAction(),
		Before: func(context.Context) error {
			if updateBin == "" {
				return errors.New("no supported Linux CA trust tool found (update-ca-certificates or update-ca-trust)")
			}
			_, err := localtls.LoadOrCreate(certsDir)
			return err
		},
		Steps:   steps,
		Notes:   notes,
		Changes: []string{locales.LocalDomainTrustCAChange()},
		Verify: func(ctx context.Context) (string, error) {
			st := localtls.CheckTrust(ctx, runner, certsDir)
			if !st.Trusted {
				return "", errors.New("local CA anchor was not found after install")
			}
			return locales.LocalDomainTrustCAVerified(), nil
		},
	}
}

// UntrustCAPlan removes Hearth's local Root CA from Linux system trust anchors
// and optional ~/.pki/nssdb.
func UntrustCAPlan(runner run.Runner, certsDir string) Plan {
	_, updateBin, updateArgs := detectLinuxCATrustTool()
	var steps []Step
	if updateBin != "" {
		script := `set -e
for p in /usr/local/share/ca-certificates/hearth-local-ca.crt /etc/pki/ca-trust/source/anchors/hearth-local-ca.crt /etc/ca-certificates/trust-source/anchors/hearth-local-ca.crt; do
  /bin/rm -f "$p"
done
"$@"`
		argv := append([]string{"/bin/sh", "-c", script, "_", updateBin}, updateArgs...)
		runs := append([]string{"rm", "-f", "hearth-local-ca.crt", "&&", updateBin}, updateArgs...)
		steps = append(steps, Step{
			Argv:    argv,
			Runs:    runs,
			Admin:   true,
			Timeout: 60 * time.Second,
		})
	}
	if nssStep, ok := linuxNSSRemoveStep(); ok {
		steps = append(steps, nssStep)
	}
	return Plan{
		Title:   locales.LocalDomainUntrustCATitle(),
		Why:     locales.LocalDomainUntrustCAWhy(),
		Action:  locales.LocalDomainUntrustCAAction(),
		Steps:   steps,
		Notes:   []Note{AdminNote()},
		Changes: []string{locales.LocalDomainUntrustCAChange()},
		Verify: func(ctx context.Context) (string, error) {
			st := localtls.CheckTrust(ctx, runner, certsDir)
			if st.Trusted {
				return "", errors.New("local CA anchor still exists")
			}
			return locales.LocalDomainUntrustCAVerified(), nil
		},
	}
}

// SetupStandardPortsPlan grants cap_net_bind_service=+ep to the Hearth executable
// so it can bind 127.0.0.1:80 and 127.0.0.1:443 without running as root.
func SetupStandardPortsPlan(runner run.Runner, exePath string, _, _ int) Plan {
	resolved := resolveRealExe(exePath)
	setcap := findLinuxBin("setcap", "/usr/sbin/setcap", "/sbin/setcap", "/usr/bin/setcap")
	return Plan{
		Title:  locales.LocalDomainPortsTitle(),
		Why:    locales.LocalDomainPortsWhy(),
		Action: locales.LocalDomainPortsAction(),
		Before: func(context.Context) error {
			if setcap == "" {
				return errors.New("setcap was not found (install libcap2-bin / libcap)")
			}
			if resolved == "" {
				return errors.New("could not resolve Hearth executable path")
			}
			return nil
		},
		Steps: []Step{{
			Argv:    []string{setcap, "cap_net_bind_service=+ep", resolved},
			Admin:   true,
			Timeout: 30 * time.Second,
		}},
		Notes: []Note{AdminNote()},
		Changes: func() []string {
			if processHasCapNetBind() {
				return []string{locales.LocalDomainPortsChange()}
			}
			return []string{locales.LocalDomainPortsRestartHint()}
		}(),
		Verify: func(ctx context.Context) (string, error) {
			st := checkLocalDomainSystem(ctx, runner, resolved, nil)
			if !st.StandardPortsReady {
				return "", errors.New("cap_net_bind_service was not applied")
			}
			return locales.LocalDomainPortsVerified(), nil
		},
	}
}

// RemoveStandardPortsPlan removes capabilities from the Hearth executable.
func RemoveStandardPortsPlan(runner run.Runner, exePath string) Plan {
	resolved := resolveRealExe(exePath)
	setcap := findLinuxBin("setcap", "/usr/sbin/setcap", "/sbin/setcap", "/usr/bin/setcap")
	return Plan{
		Title:  locales.LocalDomainPortsResetTitle(),
		Why:    locales.LocalDomainPortsResetWhy(),
		Action: locales.LocalDomainPortsResetAction(),
		Before: func(context.Context) error {
			if setcap == "" {
				return errors.New("setcap was not found")
			}
			return nil
		},
		Steps: []Step{{
			Argv:    []string{setcap, "-r", resolved},
			Admin:   true,
			Timeout: 30 * time.Second,
		}},
		Notes:   []Note{AdminNote()},
		Changes: []string{locales.LocalDomainPortsResetChange()},
		Verify: func(ctx context.Context) (string, error) {
			st := checkLocalDomainSystem(ctx, runner, resolved, nil)
			if st.StandardPortsReady {
				return "", errors.New("cap_net_bind_service is still set")
			}
			return locales.LocalDomainPortsResetVerified(), nil
		},
	}
}

// SetupTestZonePlan updates Hearth's # >>> hearth >>> block in /etc/hosts with
// 127.0.0.1 and ::1 entries for active *.test domains.
func SetupTestZonePlan(_ run.Runner, _ int, hosts []string) Plan {
	stamp := strconv.FormatInt(time.Now().UnixNano(), 10)
	staged := filepath.Join(os.TempDir(), "hearth-hosts-"+stamp)
	clean := normalizeTestHosts(hosts)
	script := `set -e
if [ ! -f "$2.hearth.bak" ]; then /bin/cp -p "$2" "$2.hearth.bak"; fi
/usr/bin/install -m 0644 "$1" "$2"`

	return Plan{
		Title:  locales.LocalDomainTestSetupTitle(),
		Why:    locales.LocalDomainTestSetupWhy(),
		Action: locales.LocalDomainTestSetupAction(),
		Before: func(context.Context) error {
			existing, err := os.ReadFile(linuxHostsPath)
			if err != nil {
				return fmt.Errorf("read %s: %w", linuxHostsPath, err)
			}
			updated := FormatHostsBlock(string(existing), clean)
			return os.WriteFile(staged, []byte(updated), 0o600)
		},
		Cleanup: func() {
			_ = os.Remove(staged)
		},
		Steps: []Step{{
			Argv:    []string{"/bin/sh", "-c", script, "_", staged, linuxHostsPath},
			Runs:    []string{"install", "-m", "0644", linuxHostsPath},
			Admin:   true,
			Timeout: 30 * time.Second,
		}},
		Notes:   []Note{AdminNote()},
		Changes: []string{locales.LocalDomainTestSetupChange()},
		Verify: func(ctx context.Context) (string, error) {
			if len(clean) == 0 {
				return locales.LocalDomainTestSetupVerified(), nil
			}
			st := checkLocalDomainSystem(ctx, nil, "", clean)
			if !st.TestZoneReady {
				return "", errors.New("/etc/hosts does not contain the expected Hearth block")
			}
			return locales.LocalDomainTestSetupVerified(), nil
		},
	}
}

// RemoveTestZonePlan removes Hearth's managed block from /etc/hosts.
func RemoveTestZonePlan(_ run.Runner) Plan {
	stamp := strconv.FormatInt(time.Now().UnixNano(), 10)
	staged := filepath.Join(os.TempDir(), "hearth-hosts-rm-"+stamp)
	script := `set -e
/usr/bin/install -m 0644 "$1" "$2"`

	return Plan{
		Title:  locales.LocalDomainTestResetTitle(),
		Why:    locales.LocalDomainTestResetWhy(),
		Action: locales.LocalDomainTestResetAction(),
		Before: func(context.Context) error {
			existing, err := os.ReadFile(linuxHostsPath)
			if err != nil {
				return fmt.Errorf("read %s: %w", linuxHostsPath, err)
			}
			updated := FormatHostsBlock(string(existing), nil)
			return os.WriteFile(staged, []byte(updated), 0o600)
		},
		Cleanup: func() {
			_ = os.Remove(staged)
		},
		Steps: []Step{{
			Argv:    []string{"/bin/sh", "-c", script, "_", staged, linuxHostsPath},
			Runs:    []string{"install", "-m", "0644", linuxHostsPath},
			Admin:   true,
			Timeout: 30 * time.Second,
		}},
		Notes:   []Note{AdminNote()},
		Changes: []string{locales.LocalDomainTestResetChange()},
		Verify: func(context.Context) (string, error) {
			data, err := os.ReadFile(linuxHostsPath)
			if err == nil && HostsBlockHasAll(string(data), nil) {
				return "", errors.New("hearth block still present in /etc/hosts")
			}
			return locales.LocalDomainTestResetVerified(), nil
		},
	}
}

func detectLinuxCATrustTool() (anchorPath, updateBin string, updateArgs []string) {
	if p := findLinuxBin("update-ca-certificates", "/usr/sbin/update-ca-certificates", "/sbin/update-ca-certificates", "/usr/bin/update-ca-certificates"); p != "" {
		return "/usr/local/share/ca-certificates/hearth-local-ca.crt", p, nil
	}
	if p := findLinuxBin("update-ca-trust", "/usr/bin/update-ca-trust", "/usr/sbin/update-ca-trust"); p != "" {
		if _, err := os.Stat("/etc/pki/ca-trust/source/anchors"); err == nil {
			return "/etc/pki/ca-trust/source/anchors/hearth-local-ca.crt", p, []string{"extract"}
		}
		return "/etc/ca-certificates/trust-source/anchors/hearth-local-ca.crt", p, []string{"extract"}
	}
	return "", "", nil
}

func linuxNSSInstallStep(certPath string) (Step, bool) {
	certutil := findLinuxBin("certutil", "/usr/bin/certutil")
	if certutil == "" {
		return Step{}, false
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return Step{}, false
	}
	nssdb := filepath.Join(home, ".pki", "nssdb")
	if _, err := os.Stat(nssdb); err != nil {
		return Step{}, false
	}
	return Step{
		Argv:    []string{certutil, "-d", "sql:" + nssdb, "-A", "-t", "C,,", "-n", "Hearth Local Dev CA", "-i", certPath},
		Timeout: 15 * time.Second,
	}, true
}

func linuxNSSRemoveStep() (Step, bool) {
	certutil := findLinuxBin("certutil", "/usr/bin/certutil")
	if certutil == "" {
		return Step{}, false
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return Step{}, false
	}
	nssdb := filepath.Join(home, ".pki", "nssdb")
	if _, err := os.Stat(nssdb); err != nil {
		return Step{}, false
	}
	return Step{
		Argv:    []string{certutil, "-d", "sql:" + nssdb, "-D", "-n", "Hearth Local Dev CA"},
		Timeout: 15 * time.Second,
	}, true
}

func hasLinuxFirefox() bool {
	home, err := os.UserHomeDir()
	if err != nil {
		return false
	}
	_, err = os.Stat(filepath.Join(home, ".mozilla", "firefox"))
	return err == nil
}

func findLinuxBin(name string, fallbacks ...string) string {
	for _, p := range fallbacks {
		if info, err := os.Stat(p); err == nil && !info.IsDir() {
			return p
		}
	}
	if p, err := exec.LookPath(name); err == nil {
		return p
	}
	return ""
}

func resolveRealExe(exePath string) string {
	if exePath == "" {
		if self, err := os.Executable(); err == nil {
			exePath = self
		}
	}
	if exePath == "" {
		return ""
	}
	if resolved, err := filepath.EvalSymlinks(exePath); err == nil {
		return resolved
	}
	return exePath
}
