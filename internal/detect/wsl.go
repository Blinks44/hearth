package detect

import (
	"bytes"
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"golang.org/x/text/encoding/unicode"
	"gopkg.in/ini.v1"

	"github.com/Blinks44/hearth/internal/inventory"
)

var wslVersionRe = regexp.MustCompile(`\b(\d+\.\d+\.\d+(?:\.\d+)?(?:-[A-Za-z0-9.]+)?)\b`)

// DecodeWSLOutput converts raw wsl.exe output (UTF-8 or UTF-16LE, with or
// without BOM) to a clean UTF-8 string with LF line endings.
func DecodeWSLOutput(raw []byte) string {
	if len(raw) == 0 {
		return ""
	}
	var decoded []byte
	switch {
	case len(raw) >= 2 && raw[0] == 0xFF && raw[1] == 0xFE:
		if out, err := unicode.UTF16(unicode.LittleEndian, unicode.UseBOM).NewDecoder().Bytes(raw); err == nil {
			decoded = out
		}
	case len(raw) >= 2 && raw[0] == 0xFE && raw[1] == 0xFF:
		if out, err := unicode.UTF16(unicode.BigEndian, unicode.UseBOM).NewDecoder().Bytes(raw); err == nil {
			decoded = out
		}
	case bytes.IndexByte(raw, 0) >= 0:
		// wsl.exe emits UTF-16LE without BOM on Windows when WSL_UTF8 is unset.
		trimmed := raw
		if len(trimmed)%2 == 1 {
			trimmed = trimmed[:len(trimmed)-1]
		}
		if out, err := unicode.UTF16(unicode.LittleEndian, unicode.IgnoreBOM).NewDecoder().Bytes(trimmed); err == nil {
			decoded = out
		}
	}
	if decoded == nil {
		decoded = bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF})
	}
	s := strings.ReplaceAll(string(decoded), "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	return strings.TrimPrefix(s, "\uFEFF")
}

// ParseWSLListVerbose parses the output of `wsl.exe --list --verbose` across
// Windows display languages (English, Russian, German, French, Spanish, Chinese, etc.).
func ParseWSLListVerbose(raw []byte) []inventory.WSLDistro {
	text := DecodeWSLOutput(raw)
	lines := strings.Split(text, "\n")
	var out []inventory.WSLDistro
	headerSkipped := false
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		isDefault := false
		if strings.HasPrefix(trimmed, "*") {
			isDefault = true
			trimmed = strings.TrimSpace(strings.TrimPrefix(trimmed, "*"))
		}
		fields := strings.Fields(trimmed)
		if len(fields) < 3 {
			if !headerSkipped {
				headerSkipped = true
			}
			continue
		}
		verToken := fields[len(fields)-1]
		ver, err := strconv.Atoi(verToken)
		if err != nil || (ver != 1 && ver != 2) {
			// Skip the localized column header line (e.g. "NAME STATE VERSION").
			headerSkipped = true
			continue
		}
		headerSkipped = true
		state := normalizeWSLState(fields[len(fields)-2])
		name := strings.Join(fields[:len(fields)-2], " ")
		if name == "" {
			continue
		}
		out = append(out, inventory.WSLDistro{
			Name:    name,
			State:   state,
			Version: ver,
			Default: isDefault,
			System:  IsSystemWSLDistro(name),
		})
	}
	return out
}

func normalizeWSLState(token string) string {
	switch strings.ToLower(strings.TrimSpace(token)) {
	case "running", "выполняется", "работает", "wird", "en", "en cours", "ejecución", "正在运行":
		return "Running"
	case "stopped", "остановлен", "остановлено", "angehalten", "arrêté", "detenido", "已停止":
		return "Stopped"
	case "installing", "установка", "wird installiert", "installation", "instalando", "正在安装":
		return "Installing"
	case "converting", "преобразование", "konvertierung":
		return "Converting"
	default:
		return strings.TrimSpace(token)
	}
}

// IsSystemWSLDistro reports whether name is a managed backend distribution
// owned by Docker Desktop, Rancher Desktop, or Podman Desktop.
func IsSystemWSLDistro(name string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	switch lower {
	case "docker-desktop", "docker-desktop-data", "rancher-desktop", "rancher-desktop-data", "podman-machine-default":
		return true
	}
	return strings.HasPrefix(lower, "podman-machine-")
}

// WSLStatusInfo captures parsed metadata from `wsl.exe --status` and `--version`.
type WSLStatusInfo struct {
	DefaultDistro  string
	DefaultVersion int
	Version        string
	KernelVersion  string
	NeedsUpdate    bool
	NeedsReboot    bool
	NotInstalled   bool
}

// ParseWSLVersion parses `wsl.exe --version` output across Windows locales.
func ParseWSLVersion(raw []byte) (wslVer, kernelVer string) {
	text := DecodeWSLOutput(raw)
	var ordered []string
	for line := range strings.SplitSeq(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		key, val, ok := splitColon(line)
		if !ok {
			continue
		}
		m := wslVersionRe.FindStringSubmatch(val)
		if len(m) < 2 {
			continue
		}
		ver := m[1]
		ordered = append(ordered, ver)
		lk := strings.ToLower(key)
		switch {
		case wslVer == "" && strings.Contains(lk, "wsl") && !strings.Contains(lk, "wslg"):
			wslVer = ver
		case kernelVer == "" && (strings.Contains(lk, "kernel") || strings.Contains(lk, "ядр") ||
			strings.Contains(lk, "noyau") || strings.Contains(lk, "núcleo") || strings.Contains(lk, "内核")):
			kernelVer = ver
		}
	}
	if wslVer == "" && len(ordered) >= 1 {
		wslVer = ordered[0]
	}
	if kernelVer == "" && len(ordered) >= 2 {
		kernelVer = ordered[1]
	}
	return wslVer, kernelVer
}

// ParseWSLStatus parses `wsl.exe --status` output across Windows locales.
func ParseWSLStatus(raw []byte) WSLStatusInfo {
	text := DecodeWSLOutput(raw)
	lower := strings.ToLower(text)
	var info WSLStatusInfo

	if containsAny(lower,
		"0x800701bc",
		"requires an update to its kernel",
		"kernel component",
		"wsl --update",
		"требуется обновление компонента ядра",
	) {
		info.NeedsUpdate = true
	}
	if containsAny(lower,
		"reboot",
		"restart your machine",
		"restart your computer",
		"перезагруз",
		"neustart",
		"redémarr",
		"reinici",
	) {
		info.NeedsReboot = true
	}
	if containsAny(lower,
		"windows subsystem for linux is not installed",
		"wsl is not installed",
		"has not been enabled",
		"optional component is not enabled",
		"подсистема windows для linux не установлен",
		"не включен дополнительный компонент",
		"aka.ms/wslinstall",
	) {
		info.NotInstalled = true
	}

	for line := range strings.SplitSeq(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		key, val, ok := splitColon(line)
		if !ok {
			continue
		}
		lk := strings.ToLower(key)
		switch {
		case info.DefaultVersion == 0 && (val == "1" || val == "2"):
			if v, err := strconv.Atoi(val); err == nil {
				info.DefaultVersion = v
			}
		case info.KernelVersion == "" && (strings.Contains(lk, "kernel") || strings.Contains(lk, "ядр") ||
			strings.Contains(lk, "noyau") || strings.Contains(lk, "núcleo") || strings.Contains(lk, "内核")):
			if m := wslVersionRe.FindStringSubmatch(val); len(m) >= 2 {
				info.KernelVersion = m[1]
			}
		case info.Version == "" && strings.Contains(lk, "wsl") && !strings.Contains(lk, "wslg"):
			if m := wslVersionRe.FindStringSubmatch(val); len(m) >= 2 {
				info.Version = m[1]
			}
		case info.DefaultDistro == "" && (strings.Contains(lk, "distribution") || strings.Contains(lk, "дистрибутив") ||
			strings.Contains(lk, "verteilung") || strings.Contains(lk, "distribución") || strings.Contains(lk, "分发")):
			info.DefaultDistro = val
		}
	}
	return info
}

func splitColon(line string) (key, val string, ok bool) {
	if k, v, found := strings.Cut(line, ":"); found {
		return strings.TrimSpace(k), strings.TrimSpace(v), true
	}
	if k, v, found := strings.Cut(line, "："); found {
		return strings.TrimSpace(k), strings.TrimSpace(v), true
	}
	return "", "", false
}

func containsAny(s string, needles ...string) bool {
	for _, n := range needles {
		if strings.Contains(s, n) {
			return true
		}
	}
	return false
}

// ClassifyWSLStatus determines the high-level WSL2 readiness state from probe
// outputs without waking any stopped distribution.
func ClassifyWSLStatus(foundExe bool, distros []inventory.WSLDistro, info WSLStatusInfo, listExitCode, statusExitCode int) inventory.WSLStatus {
	if !foundExe {
		return inventory.WSLNotInstalled
	}
	if info.NeedsReboot {
		return inventory.WSLNeedsReboot
	}
	if info.NeedsUpdate {
		return inventory.WSLNeedsUpdate
	}
	if len(distros) > 0 {
		return inventory.WSLReady
	}
	if info.NotInstalled {
		return inventory.WSLNotInstalled
	}
	// When wsl.exe exists (inbox stub on Windows 10/11) but both --status and
	// --list fail without reporting a version, WSL is not enabled yet.
	if statusExitCode != 0 && listExitCode != 0 && info.Version == "" && info.KernelVersion == "" && info.DefaultVersion == 0 {
		return inventory.WSLNotInstalled
	}
	return inventory.WSLNoDistros
}

// ParseWSLConfig parses %USERPROFILE%\.wslconfig using gopkg.in/ini.v1.
func ParseWSLConfig(data []byte) inventory.WSLConfig {
	var cfg inventory.WSLConfig
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	if len(bytes.TrimSpace(data)) == 0 {
		return cfg
	}
	f, err := ini.LoadSources(ini.LoadOptions{
		Insensitive:         true,
		IgnoreInlineComment: true,
		AllowBooleanKeys:    true,
	}, data)
	if err != nil {
		return cfg
	}
	if sec, err := f.GetSection("wsl2"); err == nil {
		if k, err := sec.GetKey("memory"); err == nil {
			cfg.Memory = strings.TrimSpace(k.String())
		}
		if k, err := sec.GetKey("processors"); err == nil {
			if n, err := k.Int(); err == nil && n > 0 {
				cfg.Processors = n
			}
		}
		if k, err := sec.GetKey("swap"); err == nil {
			cfg.Swap = strings.TrimSpace(k.String())
		}
		if k, err := sec.GetKey("networkingmode"); err == nil {
			cfg.NetworkingMode = strings.ToLower(strings.TrimSpace(k.String()))
		}
		if k, err := sec.GetKey("dnstunneling"); err == nil {
			if b, err := k.Bool(); err == nil {
				cfg.DNSTunneling = &b
			}
		}
		if k, err := sec.GetKey("automemoryreclaim"); err == nil {
			cfg.AutoMemoryReclaim = strings.ToLower(strings.TrimSpace(k.String()))
		}
	}
	if sec, err := f.GetSection("experimental"); err == nil {
		if k, err := sec.GetKey("automemoryreclaim"); err == nil {
			if v := strings.ToLower(strings.TrimSpace(k.String())); v != "" {
				cfg.AutoMemoryReclaim = v
			}
		}
		if cfg.NetworkingMode == "" {
			if k, err := sec.GetKey("networkingmode"); err == nil {
				cfg.NetworkingMode = strings.ToLower(strings.TrimSpace(k.String()))
			}
		}
	}
	return cfg
}

// isLocalLoopbackDockerEndpoint reports whether endpoint is a safe local
// loopback TCP endpoint such as tcp://127.0.0.1:2375 (used by Docker Engine in WSL2).
func isLocalLoopbackDockerEndpoint(endpoint string) bool {
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme != "tcp" || u.User != nil || u.RawQuery != "" || (u.Path != "" && u.Path != "/") {
		return false
	}
	host, port, err := net.SplitHostPort(u.Host)
	if err != nil || port == "" {
		return false
	}
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
