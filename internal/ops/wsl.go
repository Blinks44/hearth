package ops

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"gopkg.in/ini.v1"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/locales"
)

func init() {
	// Keep standard key=value formatting without padded spaces when writing .wslconfig.
	ini.PrettyFormat = false
}

// WSLAction is a routine lifecycle action on a WSL2 distribution or the WSL2 VM.
type WSLAction int

const (
	WSLActionTerminate WSLAction = iota
	WSLActionShutdown
	WSLActionSetDefault
)

// WSLDiskTarget describes one ext4.vhdx virtual disk to compact during Cleanup.
type WSLDiskTarget struct {
	Name     string
	VHDXPath string
	Sparse   bool
}

// wslDistroName validates WSL distribution names before passing them as arguments.
var wslDistroName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

// FormatWSLConfig updates existing .wslconfig bytes with cfg while preserving
// unrelated user sections, keys, casing, UTF-8 BOM, and CRLF line endings via gopkg.in/ini.v1.
func FormatWSLConfig(existing []byte, cfg inventory.WSLConfig) (string, error) {
	hasBOM := bytes.HasPrefix(existing, []byte{0xEF, 0xBB, 0xBF})
	clean := bytes.TrimPrefix(existing, []byte{0xEF, 0xBB, 0xBF})
	useCRLF := bytes.Contains(clean, []byte("\r\n"))

	var f *ini.File
	var err error
	loadOpts := ini.LoadOptions{
		IgnoreInlineComment: true,
		AllowBooleanKeys:    false,
	}
	if len(bytes.TrimSpace(clean)) == 0 {
		f = ini.Empty(loadOpts)
	} else {
		f, err = ini.LoadSources(loadOpts, clean)
		if err != nil {
			return "", fmt.Errorf("parse .wslconfig: %w", err)
		}
	}

	findSection := func(name string) *ini.Section {
		for _, s := range f.Sections() {
			if strings.EqualFold(s.Name(), name) {
				return s
			}
		}
		return nil
	}
	setOrDelete := func(section, key, val string) {
		val = strings.TrimSpace(val)
		sec := findSection(section)
		if val == "" {
			if sec != nil {
				for _, k := range sec.Keys() {
					if strings.EqualFold(k.Name(), key) {
						sec.DeleteKey(k.Name())
					}
				}
			}
			return
		}
		if sec == nil {
			sec, _ = f.NewSection(section)
		}
		for _, k := range sec.Keys() {
			if strings.EqualFold(k.Name(), key) {
				k.SetValue(val)
				return
			}
		}
		sec.Key(key).SetValue(val)
	}

	setOrDelete("wsl2", "memory", cfg.Memory)
	if cfg.Processors > 0 {
		setOrDelete("wsl2", "processors", strconv.Itoa(cfg.Processors))
	} else {
		setOrDelete("wsl2", "processors", "")
	}
	setOrDelete("wsl2", "swap", cfg.Swap)
	setOrDelete("wsl2", "networkingMode", cfg.NetworkingMode)
	if cfg.DNSTunneling != nil {
		setOrDelete("wsl2", "dnsTunneling", strconv.FormatBool(*cfg.DNSTunneling))
	} else {
		setOrDelete("wsl2", "dnsTunneling", "")
	}
	setOrDelete("experimental", "autoMemoryReclaim", cfg.AutoMemoryReclaim)

	for _, secName := range []string{"wsl2", "experimental"} {
		if sec := findSection(secName); sec != nil && len(sec.Keys()) == 0 {
			f.DeleteSection(sec.Name())
		}
	}

	var buf bytes.Buffer
	if _, err := f.WriteTo(&buf); err != nil {
		return "", fmt.Errorf("format .wslconfig: %w", err)
	}
	out := strings.ReplaceAll(buf.String(), "\r\n", "\n")
	out = strings.TrimLeft(out, "\n")
	if out != "" && !strings.HasSuffix(out, "\n") {
		out += "\n"
	}
	if useCRLF {
		out = strings.ReplaceAll(out, "\n", "\r\n")
	}
	if hasBOM && out != "" {
		out = "\xEF\xBB\xBF" + out
	}
	return out, nil
}

// UpdateWSLConfigPlan builds a reviewed FileEdit plan for %USERPROFILE%\.wslconfig.
// When restart is true, it appends `wsl --shutdown` so the new VM limits apply immediately.
func UpdateWSLConfigPlan(wslExe, path string, existing []byte, exists bool, cfg inventory.WSLConfig, restart bool, verify func(context.Context) (string, error)) (Plan, bool, error) {
	if strings.TrimSpace(path) == "" {
		return Plan{}, false, errors.New("missing .wslconfig path")
	}
	after, err := FormatWSLConfig(existing, cfg)
	if err != nil {
		return Plan{}, false, err
	}
	norm := func(s string) string {
		s = strings.TrimPrefix(s, "\xEF\xBB\xBF")
		s = strings.ReplaceAll(s, "\r\n", "\n")
		return strings.TrimRight(s, "\n")
	}
	changed := (exists && norm(string(existing)) != norm(after)) || (!exists && strings.TrimSpace(after) != "")
	if !changed && exists {
		after = string(existing)
	}
	edit := FileEdit{
		Path:   path,
		Before: string(existing),
		After:  after,
		New:    !exists,
	}
	steps := []Step{{Edit: &edit}}
	var notes []Note
	changes := []string{locales.WslConfigPlanChange()}
	if restart {
		exe := cmp.Or(wslExe, "wsl.exe")
		steps = append(steps, Step{
			Argv:    []string{exe, "--shutdown"},
			Env:     []string{"WSL_UTF8=1"},
			Timeout: 2 * time.Minute,
		})
		changes = append(changes, locales.WslShutdownChange())
	} else {
		notes = append(notes, Note{
			Title: locales.WslConfigRestartNote(),
			Text:  locales.WslConfigRestartNoteText(),
			Tag:   "wsl --shutdown",
		})
	}
	return Plan{
		Title:      locales.WslConfigPlanTitle(),
		Why:        locales.WslConfigPlanWhy(),
		Action:     locales.WslConfigSaveAction(),
		Steps:      steps,
		Notes:      notes,
		Changes:    changes,
		Verify:     verify,
		ExplainErr: ExplainWSLError,
	}, changed, nil
}

// InstallWSLPlan returns the plan to install WSL2 without launching a default distribution.
func InstallWSLPlan(wslExe string, webDownload bool, verify func(context.Context) (string, error)) Plan {
	var build func(useWeb bool) Plan
	build = func(useWeb bool) Plan {
		exe := cmp.Or(wslExe, "wsl.exe")
		args := []string{exe, "--install", "--no-distribution"}
		if useWeb {
			args = append(args, "--web-download")
		}
		return Plan{
			Title:  locales.WslInstallTitle(),
			Why:    locales.WslInstallWhy(),
			Action: locales.WslInstallAction(),
			Steps: []Step{{
				Argv:    args,
				Env:     []string{"WSL_UTF8=1"},
				Admin:   true,
				Timeout: 20 * time.Minute,
			}},
			Notes: []Note{
				AdminNote(),
				{
					Title: locales.WslInstallRebootNote(),
					Text:  locales.WslInstallRebootNoteText(),
				},
			},
			Changes: []string{locales.WslInstallChange()},
			Toggle: &PlanToggle{
				Label:   locales.WslWebDownloadLabel(),
				Caption: locales.WslWebDownloadHint(),
				Active:  useWeb,
				Build:   build,
			},
			Verify:     verify,
			ExplainErr: ExplainWSLError,
		}
	}
	return build(webDownload)
}

// InstallWSLDistroPlan returns the plan to install a Linux distribution with --no-launch.
func InstallWSLDistroPlan(wslExe, distro string, webDownload bool, verify func(context.Context) (string, error)) (Plan, error) {
	distro = strings.TrimSpace(distro)
	if !wslDistroName.MatchString(distro) {
		return Plan{}, fmt.Errorf("invalid WSL distribution name %q", distro)
	}
	var build func(useWeb bool) Plan
	build = func(useWeb bool) Plan {
		exe := cmp.Or(wslExe, "wsl.exe")
		args := []string{exe, "--install", "-d", distro, "--no-launch"}
		if useWeb {
			args = append(args, "--web-download")
		}
		return Plan{
			Title:  locales.WslInstallDistroTitle(distro),
			Why:    locales.WslInstallDistroWhy(distro),
			Action: locales.WslInstallDistroAction(distro),
			Steps: []Step{{
				Argv:    args,
				Env:     []string{"WSL_UTF8=1"},
				Timeout: 20 * time.Minute,
			}},
			Notes: []Note{{
				Title: locales.WslInstallDistroNote(),
				Text:  locales.WslInstallDistroNoteText(distro),
			}},
			Changes: []string{locales.WslInstallDistroChange(distro)},
			Toggle: &PlanToggle{
				Label:   locales.WslWebDownloadLabel(),
				Caption: locales.WslWebDownloadHint(),
				Active:  useWeb,
				Build:   build,
			},
			Verify:     verify,
			ExplainErr: ExplainWSLError,
		}
	}
	return build(webDownload), nil
}

// UpdateWSLPlan returns the plan to update WSL2 runtime and Linux kernel.
func UpdateWSLPlan(wslExe string, webDownload bool, verify func(context.Context) (string, error)) Plan {
	var build func(useWeb bool) Plan
	build = func(useWeb bool) Plan {
		exe := cmp.Or(wslExe, "wsl.exe")
		args := []string{exe, "--update"}
		if useWeb {
			args = append(args, "--web-download")
		}
		return Plan{
			Title:  locales.WslUpdateTitle(),
			Why:    locales.WslUpdateWhy(),
			Action: locales.WslUpdateAction(),
			Steps: []Step{{
				Argv:    args,
				Env:     []string{"WSL_UTF8=1"},
				Admin:   true,
				Timeout: 15 * time.Minute,
			}},
			Notes:   []Note{AdminNote()},
			Changes: []string{locales.WslUpdateChange()},
			Toggle: &PlanToggle{
				Label:   locales.WslWebDownloadLabel(),
				Caption: locales.WslWebDownloadHint(),
				Active:  useWeb,
				Build:   build,
			},
			Verify:     verify,
			ExplainErr: ExplainWSLError,
		}
	}
	return build(webDownload)
}

// WSLDistroPlan returns a plan for terminating a distro, shutting down WSL2,
// or setting the default WSL2 distribution.
func WSLDistroPlan(wslExe, distro string, action WSLAction, verify func(context.Context) (string, error)) (Plan, error) {
	exe := cmp.Or(wslExe, "wsl.exe")
	switch action {
	case WSLActionShutdown:
		return Plan{
			Title:  locales.WslShutdownTitle(),
			Why:    locales.WslShutdownWhy(),
			Action: locales.WslShutdownAction(),
			Steps: []Step{{
				Argv:    []string{exe, "--shutdown"},
				Env:     []string{"WSL_UTF8=1"},
				Timeout: 2 * time.Minute,
			}},
			Changes:    []string{locales.WslShutdownChange()},
			Verify:     verify,
			ExplainErr: ExplainWSLError,
		}, nil
	case WSLActionTerminate:
		distro = strings.TrimSpace(distro)
		if !wslDistroName.MatchString(distro) {
			return Plan{}, fmt.Errorf("invalid WSL distribution name %q", distro)
		}
		return Plan{
			Title:  locales.WslTerminateTitle(distro),
			Why:    locales.WslTerminateWhy(distro),
			Action: locales.WslTerminateAction(),
			Steps: []Step{{
				Argv:    []string{exe, "--terminate", distro},
				Env:     []string{"WSL_UTF8=1"},
				Timeout: 2 * time.Minute,
			}},
			Changes:    []string{locales.WslTerminateChange(distro)},
			Verify:     verify,
			ExplainErr: ExplainWSLError,
		}, nil
	case WSLActionSetDefault:
		distro = strings.TrimSpace(distro)
		if !wslDistroName.MatchString(distro) {
			return Plan{}, fmt.Errorf("invalid WSL distribution name %q", distro)
		}
		return Plan{
			Title:  locales.WslSetDefaultTitle(distro),
			Why:    locales.WslSetDefaultWhy(distro),
			Action: locales.WslSetDefaultAction(),
			Steps: []Step{{
				Argv:    []string{exe, "--set-default", distro},
				Env:     []string{"WSL_UTF8=1"},
				Timeout: 30 * time.Second,
			}},
			Changes:    []string{locales.WslSetDefaultChange(distro)},
			Verify:     verify,
			ExplainErr: ExplainWSLError,
		}, nil
	default:
		return Plan{}, fmt.Errorf("unknown WSL action %d", action)
	}
}

// CompactWSLDiskSteps builds the cleanup steps for compacting one or more WSL2 ext4.vhdx disks.
// It shuts down WSL once, enables sparse mode on non-sparse distros, and compacts each .vhdx
// using Optimize-VHD (Hyper-V module) with a diskpart compact vdisk fallback via UAC.
func CompactWSLDiskSteps(wslExe string, targets []WSLDiskTarget) ([]Step, error) {
	if len(targets) == 0 {
		return nil, nil
	}
	exe := cmp.Or(wslExe, "wsl.exe")
	steps := []Step{{
		Argv:    []string{exe, "--shutdown"},
		Env:     []string{"WSL_UTF8=1"},
		Timeout: 2 * time.Minute,
	}}
	for _, t := range targets {
		if !wslDistroName.MatchString(t.Name) {
			return nil, fmt.Errorf("invalid WSL distribution name %q", t.Name)
		}
		if t.VHDXPath == "" || strings.ContainsAny(t.VHDXPath, "\"\r\n") {
			return nil, fmt.Errorf("invalid VHDX path for %s", t.Name)
		}
		if !t.Sparse {
			steps = append(steps, Step{
				Argv:    []string{exe, "--manage", t.Name, "--set-sparse", "true"},
				Env:     []string{"WSL_UTF8=1"},
				Timeout: 2 * time.Minute,
			})
		}
		escaped := strings.ReplaceAll(t.VHDXPath, "'", "''")
		psCmd := fmt.Sprintf(
			"$ErrorActionPreference='Stop'; $p='%s'; "+
				"if (Get-Command Optimize-VHD -ErrorAction SilentlyContinue) { Optimize-VHD -Path $p -Mode Full } "+
				"else { $s = Join-Path $env:TEMP ('hearth-compact-' + $PID + '.txt'); "+
				"Set-Content -Path $s -Encoding ASCII -Value @(\"select vdisk file=`\"$p`\"\", 'attach vdisk readonly', 'compact vdisk', 'detach vdisk'); "+
				"try { & diskpart.exe /s $s; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE } } finally { Remove-Item -LiteralPath $s -Force -ErrorAction SilentlyContinue } }",
			escaped,
		)
		step := runAs("powershell.exe", []string{"-NoProfile", "-NonInteractive", "-Command", psCmd})
		step.Runs = []string{"Optimize-VHD", "-Path", t.VHDXPath, "-Mode", "Full"}
		step.Note = locales.CleanupWSLCompactStep(t.Name)
		step.Timeout = cleanupTimeout
		steps = append(steps, step)
	}
	return steps, nil
}

// wslDockerInstallScript configures systemd and Docker Engine on loopback 127.0.0.1:2375
// inside an Ubuntu/Debian WSL2 distribution. Passed via Stdin to `sh -s`.
const wslDockerInstallScript = `set -eu
if [ ! -f /etc/wsl.conf ] || ! grep -Eq '^[[:space:]]*systemd[[:space:]]*=[[:space:]]*true' /etc/wsl.conf; then
  if [ -f /etc/wsl.conf ] && grep -Eq '^[[:space:]]*\[boot\]' /etc/wsl.conf; then
    awk '/^[[:space:]]*\[boot\]/{print; print "systemd=true"; next} {print}' /etc/wsl.conf > /etc/wsl.conf.hearth
    mv /etc/wsl.conf.hearth /etc/wsl.conf
  else
    printf '\n[boot]\nsystemd=true\n' >> /etc/wsl.conf
  fi
fi
export DEBIAN_FRONTEND=noninteractive
apt-get update -y
apt-get install -y docker.io docker-compose-v2 || apt-get install -y docker.io
mkdir -p /etc/systemd/system/docker.service.d
cat <<'EOF' > /etc/systemd/system/docker.service.d/override.conf
[Service]
ExecStart=
ExecStart=/usr/bin/dockerd -H fd:// -H tcp://127.0.0.1:2375
EOF
if id -nu 1000 >/dev/null 2>&1; then
  usermod -aG docker "$(id -nu 1000)" || true
fi
`

// DockerEngineInWSLPlan builds a reviewed multi-step plan to install native Docker Engine
// inside a WSL2 Ubuntu/Debian distribution and wire a Windows docker CLI context (wsl-<distro>).
func DockerEngineInWSLPlan(wslExe, dockerCLI, wingetPath, distro string, contextExists bool, verify func(context.Context) (string, error)) (Plan, error) {
	distro = strings.TrimSpace(distro)
	if !wslDistroName.MatchString(distro) {
		return Plan{}, fmt.Errorf("invalid WSL distribution name %q", distro)
	}
	exe := cmp.Or(wslExe, "wsl.exe")
	ctxName := "wsl-" + distro
	steps := []Step{
		{
			Argv:    []string{exe, "-d", distro, "-u", "root", "--", "sh", "-s"},
			Runs:    []string{exe, "-d", distro, "-u", "root", "--", "apt-get", "install", "-y", "docker.io", "docker-compose-v2"},
			Stdin:   wslDockerInstallScript,
			Env:     []string{"WSL_UTF8=1"},
			Note:    "/etc/wsl.conf (systemd=true) + dockerd -H tcp://127.0.0.1:2375",
			Timeout: 15 * time.Minute,
		},
		{
			Argv:    []string{exe, "--terminate", distro},
			Env:     []string{"WSL_UTF8=1"},
			Timeout: 2 * time.Minute,
		},
		{
			Argv:    []string{exe, "-d", distro, "-u", "root", "--", "systemctl", "daemon-reload"},
			Env:     []string{"WSL_UTF8=1"},
			Timeout: 2 * time.Minute,
		},
		{
			Argv:    []string{exe, "-d", distro, "-u", "root", "--", "systemctl", "enable", "--now", "docker"},
			Env:     []string{"WSL_UTF8=1"},
			Timeout: 2 * time.Minute,
		},
	}

	notes := []Note{{
		Title: locales.WslDockerNoteLoopback(),
		Text:  locales.WslDockerNoteLoopbackText(),
		Tag:   "127.0.0.1:2375",
	}}

	cli := dockerCLI
	if cli == "" && wingetPath != "" {
		steps = append(steps, Step{
			Argv: []string{
				wingetPath, "install", "--id", "Docker.DockerCLI", "-e",
				"--accept-source-agreements", "--accept-package-agreements",
			},
			Timeout: 10 * time.Minute,
		})
		cli = "docker"
	}
	if cli != "" {
		sub := "create"
		if contextExists {
			sub = "update"
		}
		steps = append(steps,
			Step{
				Argv:    []string{cli, "context", sub, ctxName, "--docker", "host=tcp://127.0.0.1:2375"},
				Timeout: 30 * time.Second,
			},
			Step{
				Argv:    []string{cli, "context", "use", ctxName},
				Timeout: 30 * time.Second,
			},
		)
	}

	return Plan{
		Title:           locales.WslDockerPlanTitle(distro),
		Why:             locales.WslDockerPlanWhy(distro),
		Action:          locales.WslDockerPlanAction(),
		Steps:           steps,
		Notes:           notes,
		Changes:         []string{locales.WslDockerPlanChange(distro)},
		Verify:          verify,
		RestartTerminal: dockerCLI == "",
		ExplainErr:      ExplainWSLError,
	}, nil
}

// ExplainWSLError translates common WSL2 exit codes and error strings into
// concise, actionable user messages.
func ExplainWSLError(exitCode int, output string) string {
	if exitCode == 1223 {
		return locales.AdminDenied()
	}
	low := strings.ToLower(output)
	switch {
	case exitCode == 3010 || exitCode == 3011 ||
		(strings.Contains(low, "reboot") && strings.Contains(low, "required")) ||
		(strings.Contains(low, "restart") && strings.Contains(low, "complete")):
		return locales.WslErrReboot()
	case strings.Contains(low, "0x80370102") ||
		strings.Contains(low, "hcs_e_hyperv_not_installed") ||
		(strings.Contains(low, "virtualization") && strings.Contains(low, "bios")):
		return locales.WslErrVirt()
	case strings.Contains(low, "0x800701bc") ||
		strings.Contains(low, "requires an update to its kernel"):
		return locales.WslErrKernel()
	case strings.Contains(low, "0x80072ee7") ||
		strings.Contains(low, "0x80072efd") ||
		strings.Contains(low, "0x80072f8f") ||
		strings.Contains(low, "0x80240438") ||
		strings.Contains(low, "microsoft store") ||
		strings.Contains(low, "--web-download"):
		return locales.WslErrStore()
	}
	return ""
}
