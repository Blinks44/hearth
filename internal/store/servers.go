package store

import (
	"slices"
	"strings"
)

const (
	ServerEnvPersonal = "personal"
	ServerEnvWork     = "work"
	ServerEnvProd     = "prod"

	ServerAuthKey      = "key"
	ServerAuthPassword = "password"
)

// ServerProfile persists metadata for a remote Linux VPS or VM accessed over SSH.
// Passwords and SSH key passphrases are NEVER stored here: they live exclusively
// in internal/secretstore (OS keychain or session memory).
type ServerProfile struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	SSHAlias       string `json:"sshAlias,omitempty"`
	Host           string `json:"host"`
	Port           int    `json:"port,omitempty"`
	User           string `json:"user,omitempty"`
	AuthMode       string `json:"authMode,omitempty"` // "key" (default) or "password"
	KeyPath        string `json:"keyPath,omitempty"`
	ProxyJump      string `json:"proxyJump,omitempty"`
	ProxyCommand   string `json:"proxyCommand,omitempty"`
	Env            string `json:"env,omitempty"` // "personal", "work", or "prod"
	ReadOnly       bool   `json:"readOnly,omitempty"`
	Favorite       bool   `json:"favorite,omitempty"`
	Notes          string `json:"notes,omitempty"`
	ProjectDir     string `json:"projectDir,omitempty"`
	RememberSecret bool   `json:"rememberSecret,omitempty"`
}

// Clone returns a copy of s.
func (s ServerProfile) Clone() ServerProfile { return s }

// PasswordSecretKey returns the secretstore key for this server's SSH password.
func (s ServerProfile) PasswordSecretKey() string {
	if s.ID == "" {
		return ""
	}
	return "ssh:" + s.ID + ":password"
}

// PassphraseSecretKey returns the secretstore key for this server's SSH key passphrase.
func (s ServerProfile) PassphraseSecretKey() string {
	if s.ID == "" {
		return ""
	}
	return "ssh:" + s.ID + ":passphrase"
}

// DisplayName returns a human-readable label for the server.
func (s ServerProfile) DisplayName() string {
	if n := strings.TrimSpace(s.Name); n != "" {
		return n
	}
	if a := strings.TrimSpace(s.SSHAlias); a != "" {
		return a
	}
	return strings.TrimSpace(s.Host)
}

// EffectivePort returns the SSH TCP port, defaulting to 22.
func (s ServerProfile) EffectivePort() int {
	if s.Port > 0 && s.Port <= 65535 {
		return s.Port
	}
	return 22
}

// NormalizedEnv returns one of ServerEnvPersonal, ServerEnvWork, or ServerEnvProd.
func (s ServerProfile) NormalizedEnv() string {
	switch strings.ToLower(strings.TrimSpace(s.Env)) {
	case ServerEnvProd:
		return ServerEnvProd
	case ServerEnvWork:
		return ServerEnvWork
	default:
		return ServerEnvPersonal
	}
}

// NormalizedAuthMode returns ServerAuthPassword or ServerAuthKey.
func (s ServerProfile) NormalizedAuthMode() string {
	if strings.EqualFold(strings.TrimSpace(s.AuthMode), ServerAuthPassword) {
		return ServerAuthPassword
	}
	return ServerAuthKey
}

// IsProd reports whether the server is tagged as production.
func (s ServerProfile) IsProd() bool {
	return s.NormalizedEnv() == ServerEnvProd
}

// EffectiveReadOnly reports whether mutating operations are blocked by default.
func (s ServerProfile) EffectiveReadOnly() bool {
	return s.ReadOnly || s.IsProd()
}

// TargetAddress returns user@host (plus :port when non-22) for display.
func (s ServerProfile) TargetAddress() string {
	host := strings.TrimSpace(s.Host)
	if host == "" {
		host = strings.TrimSpace(s.SSHAlias)
	}
	if host == "" {
		return ""
	}
	user := strings.TrimSpace(s.User)
	addr := host
	if user != "" {
		addr = user + "@" + host
	}
	if s.Port > 0 && s.Port != 22 {
		return addr + ":" + itoaSimple(s.Port)
	}
	return addr
}

func itoaSimple(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [12]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}

// UpsertServerProfile inserts or updates p by ID and returns the updated slice.
func UpsertServerProfile(list []ServerProfile, p ServerProfile) []ServerProfile {
	p.ID = strings.TrimSpace(p.ID)
	if p.ID == "" {
		return slices.Clone(list)
	}
	p.Name = strings.TrimSpace(p.Name)
	p.SSHAlias = strings.TrimSpace(p.SSHAlias)
	p.Host = strings.TrimSpace(p.Host)
	p.User = strings.TrimSpace(p.User)
	p.KeyPath = strings.TrimSpace(p.KeyPath)
	p.ProxyJump = strings.TrimSpace(p.ProxyJump)
	p.ProxyCommand = strings.TrimSpace(p.ProxyCommand)
	p.Notes = strings.TrimSpace(p.Notes)
	p.ProjectDir = strings.TrimSpace(p.ProjectDir)
	p.Env = p.NormalizedEnv()
	p.AuthMode = p.NormalizedAuthMode()
	if p.IsProd() {
		p.ReadOnly = true
	}
	out := slices.Clone(list)
	for i := range out {
		if out[i].ID == p.ID {
			out[i] = p
			return out
		}
	}
	return append(out, p)
}

// DeleteServerProfile removes the server with id from list.
func DeleteServerProfile(list []ServerProfile, id string) []ServerProfile {
	out := make([]ServerProfile, 0, len(list))
	for _, s := range list {
		if s.ID != id {
			out = append(out, s)
		}
	}
	return out
}

// FindServerProfile locates a saved server profile by ID.
func FindServerProfile(list []ServerProfile, id string) (ServerProfile, bool) {
	for _, s := range list {
		if s.ID == id {
			return s, true
		}
	}
	return ServerProfile{}, false
}
