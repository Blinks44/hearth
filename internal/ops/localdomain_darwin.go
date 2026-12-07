//go:build darwin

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

	"github.com/Blinks44/hearth/internal/localproxy"
	"github.com/Blinks44/hearth/internal/localtls"
	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/locales"
)

const (
	darwinPFAnchorPath        = "/etc/pf.anchors/dev.hearth"
	darwinPFConfPath          = "/etc/pf.conf"
	darwinPFLaunchDaemonLabel = "dev.hearth.pf"
	darwinPFLaunchDaemonPath  = "/Library/LaunchDaemons/dev.hearth.pf.plist"
	darwinResolverDir         = "/etc/resolver"
	darwinResolverTestPath    = "/etc/resolver/test"
	darwinPFMarkerRdr         = `rdr-anchor "dev.hearth" # hearth`
	darwinPFMarkerLoad        = `load anchor "dev.hearth" from "/etc/pf.anchors/dev.hearth" # hearth`
)

func checkLocalDomainSystem(_ context.Context, _ run.Runner, _ string, _ []string) LocalDomainSystemStatus {
	st := LocalDomainSystemStatus{
		StandardPortsNeedElevation: true,
		TestZoneUsesHosts:          false,
	}
	if _, err := os.Stat(darwinPFAnchorPath); err == nil {
		if _, err := os.Stat(darwinPFLaunchDaemonPath); err == nil {
			if data, err := os.ReadFile(darwinPFConfPath); err == nil {
				text := string(data)
				if strings.Contains(text, `rdr-anchor "dev.hearth"`) && strings.Contains(text, `load anchor "dev.hearth"`) {
					st.StandardPortsReady = true
				}
			}
		}
	}
	if data, err := os.ReadFile(darwinResolverTestPath); err == nil {
		if strings.Contains(string(data), "nameserver 127.0.0.1") {
			st.TestZoneReady = true
		}
	}
	return st
}

func darwinLoginKeychain() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	p := filepath.Join(home, "Library", "Keychains", "login.keychain-db")
	if _, err := os.Stat(p); err == nil {
		return p
	}
	return ""
}

// TrustCAPlan builds a confirmed plan that generates Hearth's local Root CA (if
// needed) and adds it to the user's macOS login keychain as a trusted root.
// Runs /usr/bin/security directly (not via osascript) so macOS SecurityAgent
// can present its native GUI trust prompt inside the user's Aqua session.
func TrustCAPlan(runner run.Runner, certsDir string) Plan {
	certPath, _ := localtls.CAPaths(certsDir)
	argv := []string{"/usr/bin/security", "add-trusted-cert", "-r", "trustRoot"}
	if kc := darwinLoginKeychain(); kc != "" {
		argv = append(argv, "-k", kc)
	}
	argv = append(argv, certPath)
	return Plan{
		Title:  locales.LocalDomainTrustCATitle(),
		Why:    locales.LocalDomainTrustCAWhy(),
		Action: locales.LocalDomainTrustCAAction(),
		Before: func(context.Context) error {
			_, err := localtls.LoadOrCreate(certsDir)
			return err
		},
		Steps: []Step{{
			Argv:    argv,
			Admin:   false,
			Timeout: 2 * time.Minute,
		}},
		Notes:   []Note{AdminNote()},
		Changes: []string{locales.LocalDomainTrustCAChange()},
		Verify: func(ctx context.Context) (string, error) {
			st := localtls.CheckTrust(ctx, runner, certsDir)
			if !st.Trusted {
				return "", errors.New("local CA is not yet reported as trusted by macOS")
			}
			return locales.LocalDomainTrustCAVerified(), nil
		},
	}
}

// UntrustCAPlan builds a confirmed plan that removes Hearth's local Root CA from
// the user's macOS login keychain.
func UntrustCAPlan(runner run.Runner, certsDir string) Plan {
	certPath, _ := localtls.CAPaths(certsDir)
	sha1 := ""
	if ca, err := localtls.Load(certsDir); err == nil {
		sha1 = ca.SHA1Fingerprint
	}
	kc := darwinLoginKeychain()
	script := `set -e
/usr/bin/security remove-trusted-cert "$1"
if [ -n "$2" ]; then
  if [ -n "$3" ]; then
    /usr/bin/security delete-certificate -Z "$2" "$3" >/dev/null 2>&1 || true
  else
    /usr/bin/security delete-certificate -Z "$2" >/dev/null 2>&1 || true
  fi
fi`
	runs := []string{"/usr/bin/security", "remove-trusted-cert", certPath}
	if sha1 != "" {
		runs = append(runs, "&&", "/usr/bin/security", "delete-certificate", "-Z", sha1)
		if kc != "" {
			runs = append(runs, kc)
		}
	}
	return Plan{
		Title:  locales.LocalDomainUntrustCATitle(),
		Why:    locales.LocalDomainUntrustCAWhy(),
		Action: locales.LocalDomainUntrustCAAction(),
		Steps: []Step{{
			Argv:    []string{"/bin/sh", "-c", script, "_", certPath, sha1, kc},
			Runs:    runs,
			Admin:   false,
			Timeout: 2 * time.Minute,
		}},
		Notes:   []Note{AdminNote()},
		Changes: []string{locales.LocalDomainUntrustCAChange()},
		Verify: func(ctx context.Context) (string, error) {
			st := localtls.CheckTrust(ctx, runner, certsDir)
			if st.Trusted {
				return "", errors.New("local CA is still trusted in macOS keychain")
			}
			return locales.LocalDomainUntrustCAVerified(), nil
		},
	}
}

// SetupStandardPortsPlan installs a macOS pf anchor and boot LaunchDaemon
// forwarding loopback 80/443 to Hearth's unprivileged HTTP/HTTPS ports so
// Hearth never runs as root and forwarding survives macOS reboots.
func SetupStandardPortsPlan(_ run.Runner, _ string, httpPort, httpsPort int) Plan {
	if httpPort <= 0 {
		httpPort = localproxy.DefaultHTTPPort
	}
	if httpsPort <= 0 {
		httpsPort = localproxy.DefaultHTTPSPort
	}
	stamp := strconv.FormatInt(time.Now().UnixNano(), 10)
	stagedAnchor := filepath.Join(os.TempDir(), "hearth-pf-anchor-"+stamp)
	stagedConf := filepath.Join(os.TempDir(), "hearth-pf-conf-"+stamp)
	stagedPlist := filepath.Join(os.TempDir(), "hearth-pf-plist-"+stamp)
	anchorContent := formatDarwinPFAnchor(httpPort, httpsPort)
	plistContent := formatDarwinPFLaunchDaemon()

	script := `set -e
/usr/bin/install -m 0644 -o root -g wheel "$1" "$4"
if [ ! -f "$5.hearth.bak" ]; then /bin/cp -p "$5" "$5.hearth.bak"; fi
/sbin/pfctl -nf "$2"
/usr/bin/install -m 0644 -o root -g wheel "$2" "$5"
/usr/bin/install -m 0644 -o root -g wheel "$3" "$6"
/bin/launchctl bootout system/` + darwinPFLaunchDaemonLabel + ` >/dev/null 2>&1 || true
/bin/launchctl bootstrap system "$6" >/dev/null 2>&1 || true
/sbin/pfctl -f "$5"
/sbin/pfctl -E >/dev/null 2>&1 || true`

	return Plan{
		Title:  locales.LocalDomainPortsTitle(),
		Why:    locales.LocalDomainPortsWhy(),
		Action: locales.LocalDomainPortsAction(),
		Before: func(context.Context) error {
			existing, err := os.ReadFile(darwinPFConfPath)
			if err != nil {
				return fmt.Errorf("read %s: %w", darwinPFConfPath, err)
			}
			if err := os.WriteFile(stagedAnchor, []byte(anchorContent), 0o600); err != nil {
				return err
			}
			patched := patchDarwinPFConf(string(existing), true)
			if err := os.WriteFile(stagedConf, []byte(patched), 0o600); err != nil {
				return err
			}
			if err := os.WriteFile(stagedPlist, []byte(plistContent), 0o600); err != nil {
				return err
			}
			return nil
		},
		Cleanup: func() {
			_ = os.Remove(stagedAnchor)
			_ = os.Remove(stagedConf)
			_ = os.Remove(stagedPlist)
		},
		Steps: []Step{{
			Argv:    []string{"/bin/sh", "-c", script, "_", stagedAnchor, stagedConf, stagedPlist, darwinPFAnchorPath, darwinPFConfPath, darwinPFLaunchDaemonPath},
			Runs:    []string{"install", darwinPFAnchorPath, darwinPFLaunchDaemonPath, "&&", "/sbin/pfctl", "-Ef", darwinPFConfPath},
			Admin:   true,
			Timeout: 30 * time.Second,
		}},
		Notes:   []Note{AdminNote()},
		Changes: []string{locales.LocalDomainPortsChange()},
		Verify: func(ctx context.Context) (string, error) {
			st := checkLocalDomainSystem(ctx, nil, "", nil)
			if !st.StandardPortsReady {
				return "", errors.New("macOS pf anchor or launch daemon was not found after setup")
			}
			return locales.LocalDomainPortsVerified(), nil
		},
	}
}

// RemoveStandardPortsPlan removes Hearth's macOS pf anchor and boot
// LaunchDaemon and reloads /etc/pf.conf.
func RemoveStandardPortsPlan(_ run.Runner, _ string) Plan {
	stamp := strconv.FormatInt(time.Now().UnixNano(), 10)
	stagedConf := filepath.Join(os.TempDir(), "hearth-pf-conf-rm-"+stamp)

	script := `set -e
/bin/launchctl bootout system/` + darwinPFLaunchDaemonLabel + ` >/dev/null 2>&1 || true
/bin/rm -f "$2" "$4"
/sbin/pfctl -a dev.hearth -F all >/dev/null 2>&1 || true
/sbin/pfctl -nf "$1"
/usr/bin/install -m 0644 -o root -g wheel "$1" "$3"
/sbin/pfctl -f "$3"`

	return Plan{
		Title:  locales.LocalDomainPortsResetTitle(),
		Why:    locales.LocalDomainPortsResetWhy(),
		Action: locales.LocalDomainPortsResetAction(),
		Before: func(context.Context) error {
			existing, err := os.ReadFile(darwinPFConfPath)
			if err != nil {
				return fmt.Errorf("read %s: %w", darwinPFConfPath, err)
			}
			patched := patchDarwinPFConf(string(existing), false)
			return os.WriteFile(stagedConf, []byte(patched), 0o600)
		},
		Cleanup: func() {
			_ = os.Remove(stagedConf)
		},
		Steps: []Step{{
			Argv:    []string{"/bin/sh", "-c", script, "_", stagedConf, darwinPFAnchorPath, darwinPFConfPath, darwinPFLaunchDaemonPath},
			Runs:    []string{"/bin/rm", "-f", darwinPFAnchorPath, darwinPFLaunchDaemonPath, "&&", "/sbin/pfctl", "-f", darwinPFConfPath},
			Admin:   true,
			Timeout: 30 * time.Second,
		}},
		Notes:   []Note{AdminNote()},
		Changes: []string{locales.LocalDomainPortsResetChange()},
		Verify: func(ctx context.Context) (string, error) {
			st := checkLocalDomainSystem(ctx, nil, "", nil)
			if st.StandardPortsReady {
				return "", errors.New("macOS pf anchor is still configured")
			}
			return locales.LocalDomainPortsResetVerified(), nil
		},
	}
}

// SetupTestZonePlan creates /etc/resolver/test pointing *.test queries to Hearth's loopback DNS responder.
func SetupTestZonePlan(_ run.Runner, dnsPort int, _ []string) Plan {
	if dnsPort <= 0 {
		dnsPort = localproxy.DefaultDNSPort
	}
	stamp := strconv.FormatInt(time.Now().UnixNano(), 10)
	staged := filepath.Join(os.TempDir(), "hearth-resolver-test-"+stamp)
	content := fmt.Sprintf("# Managed by Hearth\nnameserver 127.0.0.1\nport %d\n", dnsPort)

	script := `set -e
/bin/mkdir -p "$2"
/usr/bin/install -m 0644 "$1" "$3"`

	return Plan{
		Title:  locales.LocalDomainTestSetupTitle(),
		Why:    locales.LocalDomainTestSetupWhy(),
		Action: locales.LocalDomainTestSetupAction(),
		Before: func(context.Context) error {
			return os.WriteFile(staged, []byte(content), 0o600)
		},
		Cleanup: func() {
			_ = os.Remove(staged)
		},
		Steps: []Step{{
			Argv:    []string{"/bin/sh", "-c", script, "_", staged, darwinResolverDir, darwinResolverTestPath},
			Runs:    []string{"install", "-m", "0644", darwinResolverTestPath},
			Admin:   true,
			Timeout: 30 * time.Second,
		}},
		Notes:   []Note{AdminNote()},
		Changes: []string{locales.LocalDomainTestSetupChange()},
		Verify: func(ctx context.Context) (string, error) {
			st := checkLocalDomainSystem(ctx, nil, "", nil)
			if !st.TestZoneReady {
				return "", errors.New("/etc/resolver/test was not found after setup")
			}
			return locales.LocalDomainTestSetupVerified(), nil
		},
	}
}

// RemoveTestZonePlan removes /etc/resolver/test.
func RemoveTestZonePlan(_ run.Runner) Plan {
	return Plan{
		Title:  locales.LocalDomainTestResetTitle(),
		Why:    locales.LocalDomainTestResetWhy(),
		Action: locales.LocalDomainTestResetAction(),
		Steps: []Step{{
			Argv:    []string{"/bin/rm", "-f", darwinResolverTestPath},
			Admin:   true,
			Timeout: 30 * time.Second,
		}},
		Notes:   []Note{AdminNote()},
		Changes: []string{locales.LocalDomainTestResetChange()},
		Verify: func(ctx context.Context) (string, error) {
			st := checkLocalDomainSystem(ctx, nil, "", nil)
			if st.TestZoneReady {
				return "", errors.New("/etc/resolver/test still exists")
			}
			return locales.LocalDomainTestResetVerified(), nil
		},
	}
}

func formatDarwinPFAnchor(httpPort, httpsPort int) string {
	return fmt.Sprintf(`# Managed by Hearth - loopback 80/443 forwarding
rdr pass on lo0 inet proto tcp from any to 127.0.0.1 port 80 -> 127.0.0.1 port %d
rdr pass on lo0 inet proto tcp from any to 127.0.0.1 port 443 -> 127.0.0.1 port %d
rdr pass on lo0 inet6 proto tcp from any to ::1 port 80 -> ::1 port %d
rdr pass on lo0 inet6 proto tcp from any to ::1 port 443 -> ::1 port %d
`, httpPort, httpsPort, httpPort, httpsPort)
}

func formatDarwinPFLaunchDaemon() string {
	return `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>` + darwinPFLaunchDaemonLabel + `</string>
	<key>ProgramArguments</key>
	<array>
		<string>/sbin/pfctl</string>
		<string>-E</string>
		<string>-f</string>
		<string>` + darwinPFConfPath + `</string>
	</array>
	<key>RunAtLoad</key>
	<true/>
</dict>
</plist>
`
}

// patchDarwinPFConf adds or removes Hearth's pf anchor directives while preserving
// pf.conf section ordering (rdr-anchor before filter anchor rules, load anchor at the end).
func patchDarwinPFConf(existing string, enable bool) string {
	rawLines := splitLines(existing)
	var lines []string
	for _, l := range rawLines {
		t := strings.TrimSpace(l)
		if t == darwinPFMarkerRdr || t == darwinPFMarkerLoad ||
			strings.HasPrefix(t, `rdr-anchor "dev.hearth"`) ||
			strings.HasPrefix(t, `load anchor "dev.hearth"`) {
			continue
		}
		lines = append(lines, l)
	}
	if !enable {
		return joinLines(lines)
	}

	// Insert rdr-anchor immediately after the last existing rdr-anchor line,
	// or before the first anchor/load anchor line if none exists.
	insertAt := -1
	for i, l := range lines {
		if strings.HasPrefix(strings.TrimSpace(l), "rdr-anchor ") {
			insertAt = i + 1
		}
	}
	if insertAt < 0 {
		for i, l := range lines {
			t := strings.TrimSpace(l)
			if strings.HasPrefix(t, "anchor ") || strings.HasPrefix(t, "load anchor ") {
				insertAt = i
				break
			}
		}
	}
	if insertAt < 0 {
		lines = append(lines, darwinPFMarkerRdr)
	} else {
		out := make([]string, 0, len(lines)+1)
		out = append(out, lines[:insertAt]...)
		out = append(out, darwinPFMarkerRdr)
		out = append(out, lines[insertAt:]...)
		lines = out
	}

	lines = append(lines, darwinPFMarkerLoad)
	return joinLines(lines)
}
