package sysenv

import (
	"slices"
	"strings"

	"github.com/Blinks44/hearth/internal/inventory"
)

// MaskedSecret is the placeholder shown for sensitive environment variable values.
const MaskedSecret = "••••••••"

// InspectedEnvVar describes one environment variable for the PATH & Startup
// variables inspector. Secret variables keep their raw values out of Display
// fields so nothing is leaked unintentionally in UI snapshots or logs.
type InspectedEnvVar struct {
	Name            string
	DisplayTerminal string
	DisplayGUI      string
	Secret          bool
	Tool            bool
}

var knownToolVars = map[string]bool{
	"JAVA_HOME": true, "GOPATH": true, "GOROOT": true, "GOTOOLCHAIN": true,
	"NVM_DIR": true, "FNM_DIR": true, "VOLTA_HOME": true, "MISE_DATA_DIR": true, "ASDF_DATA_DIR": true,
	"BUN_INSTALL": true, "PNPM_HOME": true, "COREPACK_HOME": true,
	"PYENV_ROOT": true, "VIRTUAL_ENV": true, "CONDA_PREFIX": true,
	"CARGO_HOME": true, "RUSTUP_HOME": true,
	"GEM_HOME": true, "GEM_PATH": true, "RBENV_ROOT": true,
	"DOTNET_ROOT":   true,
	"OLLAMA_MODELS": true, "CLAUDE_CONFIG_DIR": true, "CODEX_HOME": true,
	"ANDROID_HOME": true, "FLUTTER_ROOT": true,
	"HTTP_PROXY": true, "HTTPS_PROXY": true,
}

var secretNameParts = []string{
	"SECRET", "TOKEN", "PASSWORD", "PASSWD", "API_KEY", "APIKEY",
	"ACCESS_KEY", "PRIVATE_KEY", "CLIENT_SECRET", "AUTH", "CREDENTIAL",
	"COOKIE", "SESSION_ID", "SIGNING", "BEARER", "DATABASE_URL", "DSN",
	"CONNECTION_STRING", "WEBHOOK", "ENCRYPTION", "CERT_KEY", "SSH_KEY",
}

var secretValuePrefixes = []string{
	"sk-", "pk_live_", "sk_live_", "rk_live_",
	"ghp_", "gho_", "ghu_", "ghs_", "ghr_", "github_pat_",
	"glpat-", "xoxb-", "xoxp-", "xoxa-", "xoxr-",
	"akia", "asia", "aiza", "ya29.", "eyj", "npm_", "pypi-",
}

// IsSecretEnvVar reports whether an environment variable looks sensitive based
// on its name or value shape (credentials, tokens, keys, URLs with userinfo).
func IsSecretEnvVar(name, value string) bool {
	upper := strings.ToUpper(strings.TrimSpace(name))
	if upper == "" {
		return false
	}
	// Safe well-known variables that contain "KEY" or "PWD" or "AUTH" in harmless ways.
	switch upper {
	case "PWD", "OLDPWD", "COLORTERM", "TERM", "TERM_PROGRAM", "KEYCHAIN", "SSH_AUTH_SOCK", "GPG_TTY":
		return false
	}
	for _, part := range secretNameParts {
		if strings.Contains(upper, part) {
			return true
		}
	}
	if strings.HasSuffix(upper, "_KEY") || strings.HasSuffix(upper, "_PASS") || strings.HasSuffix(upper, "_PWD") {
		return true
	}

	val := strings.TrimSpace(value)
	if val == "" {
		return false
	}
	if strings.Contains(val, "://") && strings.Contains(val, "@") && sanitizeProxy(val) != val {
		return true
	}
	lowerVal := strings.ToLower(val)
	for _, pfx := range secretValuePrefixes {
		if strings.HasPrefix(lowerVal, pfx) && len(val) >= 12 {
			return true
		}
	}
	return false
}

// MaskEnvValue masks sensitive variable values for safe display. Proxy and
// database URLs keep host visibility while hiding credentials; other secrets
// are replaced completely with MaskedSecret.
func MaskEnvValue(name, value string) string {
	if value == "" {
		return ""
	}
	upper := strings.ToUpper(strings.TrimSpace(name))
	if upper == "HTTP_PROXY" || upper == "HTTPS_PROXY" || strings.HasSuffix(upper, "_URL") || strings.HasSuffix(upper, "_DSN") {
		if masked := sanitizeProxy(value); masked != value {
			return masked
		}
	}
	if IsSecretEnvVar(name, value) {
		return MaskedSecret
	}
	return value
}

// InspectVariables builds a sorted, secret-masked view of all non-PATH
// environment variables present in term and gui environments.
func InspectVariables(term, gui Env) []InspectedEnvVar {
	byName := map[string]struct{ term, gui string }{}
	addEnv := func(env Env, isTerm bool) {
		for _, kv := range env {
			k, v, ok := strings.Cut(kv, "=")
			if !ok || k == "" || strings.EqualFold(k, "PATH") {
				continue
			}
			cur := byName[k]
			if isTerm {
				cur.term = v
			} else {
				cur.gui = v
			}
			byName[k] = cur
		}
	}
	addEnv(term, true)
	addEnv(gui, false)

	out := make([]InspectedEnvVar, 0, len(byName))
	for name, pair := range byName {
		if pair.term == "" && pair.gui == "" {
			continue
		}
		secret := IsSecretEnvVar(name, pair.term) || IsSecretEnvVar(name, pair.gui)
		dispTerm := pair.term
		dispGUI := pair.gui
		if secret {
			dispTerm = MaskEnvValue(name, pair.term)
			dispGUI = MaskEnvValue(name, pair.gui)
		} else if strings.EqualFold(name, "HTTP_PROXY") || strings.EqualFold(name, "HTTPS_PROXY") {
			dispTerm = sanitizeProxy(pair.term)
			dispGUI = sanitizeProxy(pair.gui)
		}
		out = append(out, InspectedEnvVar{
			Name:            name,
			DisplayTerminal: dispTerm,
			DisplayGUI:      dispGUI,
			Secret:          secret,
			Tool:            knownToolVars[strings.ToUpper(name)],
		})
	}
	slices.SortFunc(out, func(a, b InspectedEnvVar) int {
		if a.Name < b.Name {
			return -1
		}
		if a.Name > b.Name {
			return 1
		}
		return 0
	})
	return out
}

// ReadEnvValue returns the current raw terminal and GUI values of one variable
// on demand (for explicit user reveal or copy actions).
func ReadEnvValue(term, gui Env, name string) (termVal, guiVal string) {
	if name == "" {
		return "", ""
	}
	return term.Get(name), gui.Get(name)
}

// InspectVariablesFromSnapshot converts the snapshot's allowlisted tool
// variables into InspectedEnvVar rows as an immediate fallback before the full
// environment scan finishes.
func InspectVariablesFromSnapshot(vars []inventory.EnvironmentVariable) []InspectedEnvVar {
	out := make([]InspectedEnvVar, 0, len(vars))
	for _, v := range vars {
		secret := IsSecretEnvVar(v.Name, v.Terminal) || IsSecretEnvVar(v.Name, v.GUI)
		out = append(out, InspectedEnvVar{
			Name:            v.Name,
			DisplayTerminal: v.Terminal,
			DisplayGUI:      v.GUI,
			Secret:          secret,
			Tool:            true,
		})
	}
	return out
}
