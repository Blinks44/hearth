// Package secretstore provides a minimal, cross-platform secret store backed
// by the OS keychain (via github.com/zalando/go-keyring, pure Go) with an
// explicit in-memory fallback for session-only credentials and headless Linux
// sessions where Secret Service is unavailable.
package secretstore

import (
	"errors"
	"fmt"
	"sync"

	"github.com/zalando/go-keyring"
)

// DefaultService is the OS keychain service prefix owned by Hearth.
const DefaultService = "dev.hearth"

// ErrNotFound reports that no secret is stored under the requested key.
var ErrNotFound = errors.New("secret not found")

// Store reads and writes opaque secrets keyed by a logical account identifier.
type Store interface {
	Get(key string) (string, error)
	Set(key, secret string) error
	Delete(key string) error
	// Available reports whether the backing store can currently accept secrets.
	Available() bool
	// Persistent reports whether stored secrets survive process exit.
	Persistent() bool
}

// MemoryStore keeps secrets only in process memory and wipes them on Clear.
type MemoryStore struct {
	mu      sync.RWMutex
	secrets map[string]string
}

// NewMemoryStore creates an empty in-memory secret store.
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{secrets: map[string]string{}}
}

func (m *MemoryStore) Get(key string) (string, error) {
	if key == "" {
		return "", ErrNotFound
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	v, ok := m.secrets[key]
	if !ok {
		return "", ErrNotFound
	}
	return v, nil
}

func (m *MemoryStore) Set(key, secret string) error {
	if key == "" {
		return fmt.Errorf("secretstore: empty key")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.secrets == nil {
		m.secrets = map[string]string{}
	}
	m.secrets[key] = secret
	return nil
}

func (m *MemoryStore) Delete(key string) error {
	if key == "" {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.secrets, key)
	return nil
}

func (m *MemoryStore) Available() bool  { return true }
func (m *MemoryStore) Persistent() bool { return false }

// Clear removes every secret held in memory.
func (m *MemoryStore) Clear() {
	m.mu.Lock()
	defer m.mu.Unlock()
	clear(m.secrets)
}

// OSStore stores secrets in the native OS keychain via go-keyring.
type OSStore struct {
	service string

	probeOnce sync.Once
	available bool
}

// NewOSStore returns a Store backed by the operating system keychain under
// service (defaults to DefaultService when empty).
func NewOSStore(service string) *OSStore {
	if service == "" {
		service = DefaultService
	}
	return &OSStore{service: service}
}

func (s *OSStore) probe() bool {
	s.probeOnce.Do(func() {
		s.available = osKeychainPresent()
	})
	return s.available
}

func (s *OSStore) Available() bool  { return s.probe() }
func (s *OSStore) Persistent() bool { return s.probe() }

func (s *OSStore) Get(key string) (string, error) {
	if key == "" {
		return "", ErrNotFound
	}
	v, err := keyring.Get(s.service, key)
	if errors.Is(err, keyring.ErrNotFound) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("secretstore get %q: %w", key, err)
	}
	return v, nil
}

func (s *OSStore) Set(key, secret string) error {
	if key == "" {
		return fmt.Errorf("secretstore: empty key")
	}
	if err := keyring.Set(s.service, key, secret); err != nil {
		return fmt.Errorf("secretstore set %q: %w", key, err)
	}
	return nil
}

func (s *OSStore) Delete(key string) error {
	if key == "" {
		return nil
	}
	err := keyring.Delete(s.service, key)
	if err == nil || errors.Is(err, keyring.ErrNotFound) {
		return nil
	}
	return fmt.Errorf("secretstore delete %q: %w", key, err)
}

// Manager coordinates an optional persistent OS keychain with a session-only
// in-memory store. Session secrets take precedence on lookup and are never
// written to disk.
type Manager struct {
	os  Store
	mem *MemoryStore
}

// NewManager creates a Manager using osStore (which may be nil or unavailable)
// and an in-memory session fallback.
func NewManager(osStore Store) *Manager {
	return &Manager{
		os:  osStore,
		mem: NewMemoryStore(),
	}
}

// DefaultManager creates a Manager backed by the OS keychain under DefaultService.
func DefaultManager() *Manager {
	return NewManager(NewOSStore(DefaultService))
}

// PersistentAvailable reports whether the underlying OS keychain can store secrets.
func (m *Manager) PersistentAvailable() bool {
	return m != nil && m.os != nil && m.os.Available() && m.os.Persistent()
}

// PersistentStore returns the underlying OS keychain Store when available, or nil.
func (m *Manager) PersistentStore() Store {
	if !m.PersistentAvailable() {
		return nil
	}
	return m.os
}

// GetSession looks up key in in-memory session storage only, without touching
// the OS keychain.
func (m *Manager) GetSession(key string) (string, error) {
	if m == nil || m.mem == nil || key == "" {
		return "", ErrNotFound
	}
	return m.mem.Get(key)
}

// Get looks up key in session memory first, then in the OS keychain.
func (m *Manager) Get(key string) (string, error) {
	if m == nil || key == "" {
		return "", ErrNotFound
	}
	if v, err := m.mem.Get(key); err == nil {
		return v, nil
	}
	if m.os != nil && m.os.Available() {
		return m.os.Get(key)
	}
	return "", ErrNotFound
}

// Set stores secret in the OS keychain when remember is true and the keychain
// is available; otherwise it stores secret in session memory only.
// The returned persistent flag reports whether the secret was persisted.
func (m *Manager) Set(key, secret string, remember bool) (persistent bool, err error) {
	if m == nil || key == "" {
		return false, fmt.Errorf("secretstore: empty key")
	}
	if remember && m.PersistentAvailable() {
		if err := m.os.Set(key, secret); err != nil {
			// Fall back to session memory so the user can still connect.
			_ = m.mem.Set(key, secret)
			return false, err
		}
		_ = m.mem.Delete(key)
		return true, nil
	}
	if m.os != nil && m.os.Available() {
		_ = m.os.Delete(key)
	}
	return false, m.mem.Set(key, secret)
}

// Delete removes key from both session memory and the OS keychain.
func (m *Manager) Delete(key string) error {
	if m == nil || key == "" {
		return nil
	}
	_ = m.mem.Delete(key)
	if m.os != nil && m.os.Available() {
		return m.os.Delete(key)
	}
	return nil
}

// ClearSession wipes all in-memory session-only secrets.
func (m *Manager) ClearSession() {
	if m != nil && m.mem != nil {
		m.mem.Clear()
	}
}
