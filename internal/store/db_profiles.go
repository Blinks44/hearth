package store

import (
	"slices"
	"strings"
)

// DatabaseProfile persists metadata for a saved database connection.
// Passwords and SSH passphrases are NEVER stored here: they live exclusively
// in internal/secretstore (OS keychain or session memory).
type DatabaseProfile struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Engine  string `json:"engine"` // "postgres", "mysql", "mariadb", "sqlite", "redis"
	Host    string `json:"host,omitempty"`
	Port    int    `json:"port,omitempty"`
	User    string `json:"user,omitempty"`
	DBName  string `json:"dbName,omitempty"`
	File    string `json:"file,omitempty"`    // SQLite file path
	RedisDB int    `json:"redisDB,omitempty"` // Redis logical DB index (0-15)

	// Environment badge and safety controls.
	// Env is "local", "staging", or "prod".
	Env             string `json:"env,omitempty"`
	ReadOnly        bool   `json:"readOnly,omitempty"`
	QueryTimeoutSec int    `json:"queryTimeoutSec,omitempty"` // 0 uses default (10s)

	// RememberPassword records whether the user chose to keep the password in
	// the OS keychain instead of session-only memory.
	RememberPassword bool `json:"rememberPassword,omitempty"`

	// TLS configuration.
	// TLSMode is "off", "preferred", "required", or "verify-ca".
	TLSMode   string `json:"tlsMode,omitempty"`
	TLSCAPath string `json:"tlsCAPath,omitempty"`

	// Optional single-hop SSH tunnel (no multi-hop ProxyJump chains).
	SSHEnabled bool   `json:"sshEnabled,omitempty"`
	SSHHost    string `json:"sshHost,omitempty"` // host alias from ~/.ssh/config or hostname
	SSHPort    int    `json:"sshPort,omitempty"`
	SSHUser    string `json:"sshUser,omitempty"`
	SSHKeyPath string `json:"sshKeyPath,omitempty"` // empty prefers ssh-agent / ~/.ssh/config IdentityFile

	// Optional origin metadata when imported from a K8s forward or Docker container.
	KubeContext string `json:"kubeContext,omitempty"`

	// AllowMCP opts this profile into read-only access via Hearth's built-in
	// MCP server (db_list_profiles, db_schema, db_query). Defaults to false.
	AllowMCP bool `json:"allowMCP,omitempty"`
}

// PasswordSecretKey returns the secretstore key for this profile's DB password.
func (p DatabaseProfile) PasswordSecretKey() string {
	if p.ID == "" {
		return ""
	}
	return "db:" + p.ID + ":password"
}

// SSHPassphraseSecretKey returns the secretstore key for this profile's SSH key passphrase.
func (p DatabaseProfile) SSHPassphraseSecretKey() string {
	if p.ID == "" {
		return ""
	}
	return "db:" + p.ID + ":ssh_passphrase"
}

// UpsertDatabaseProfile inserts or updates p by ID and returns the updated slice.
func UpsertDatabaseProfile(list []DatabaseProfile, p DatabaseProfile) []DatabaseProfile {
	p.ID = strings.TrimSpace(p.ID)
	if p.ID == "" {
		return slices.Clone(list)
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

// DeleteDatabaseProfile removes the profile with id from list.
func DeleteDatabaseProfile(list []DatabaseProfile, id string) []DatabaseProfile {
	out := make([]DatabaseProfile, 0, len(list))
	for _, p := range list {
		if p.ID != id {
			out = append(out, p)
		}
	}
	return out
}

// FindDatabaseProfile locates a saved profile by ID.
func FindDatabaseProfile(list []DatabaseProfile, id string) (DatabaseProfile, bool) {
	for _, p := range list {
		if p.ID == id {
			return p, true
		}
	}
	return DatabaseProfile{}, false
}
