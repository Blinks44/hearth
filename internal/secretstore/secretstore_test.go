package secretstore

import (
	"errors"
	"testing"
)

type fakePersistentStore struct {
	available bool
	setErr    error
	data      map[string]string
}

func (f *fakePersistentStore) Get(key string) (string, error) {
	v, ok := f.data[key]
	if !ok {
		return "", ErrNotFound
	}
	return v, nil
}

func (f *fakePersistentStore) Set(key, secret string) error {
	if f.setErr != nil {
		return f.setErr
	}
	if f.data == nil {
		f.data = map[string]string{}
	}
	f.data[key] = secret
	return nil
}

func (f *fakePersistentStore) Delete(key string) error {
	delete(f.data, key)
	return nil
}

func (f *fakePersistentStore) Available() bool  { return f.available }
func (f *fakePersistentStore) Persistent() bool { return f.available }

func TestMemoryStoreLifecycle(t *testing.T) {
	m := NewMemoryStore()
	if _, err := m.Get("missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
	if err := m.Set("db:1", "s3cr3t"); err != nil {
		t.Fatalf("Set failed: %v", err)
	}
	got, err := m.Get("db:1")
	if err != nil || got != "s3cr3t" {
		t.Fatalf("Get = (%q, %v), want (s3cr3t, nil)", got, err)
	}
	if err := m.Delete("db:1"); err != nil {
		t.Fatalf("Delete failed: %v", err)
	}
	if _, err := m.Get("db:1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound after delete, got %v", err)
	}
	_ = m.Set("a", "1")
	m.Clear()
	if _, err := m.Get("a"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound after Clear, got %v", err)
	}
}

func TestManagerPersistentAndSessionFallback(t *testing.T) {
	osFake := &fakePersistentStore{available: true}
	mgr := NewManager(osFake)

	if !mgr.PersistentAvailable() {
		t.Fatal("expected PersistentAvailable() == true")
	}

	persisted, err := mgr.Set("conn-1", "pw1", true)
	if err != nil || !persisted {
		t.Fatalf("Set(remember=true) = (%v, %v), want (true, nil)", persisted, err)
	}
	if got, err := mgr.Get("conn-1"); err != nil || got != "pw1" {
		t.Fatalf("Get = (%q, %v), want (pw1, nil)", got, err)
	}

	// Switching to session-only deletes from OS keychain and stores in memory.
	persisted, err = mgr.Set("conn-1", "pw-session", false)
	if err != nil || persisted {
		t.Fatalf("Set(remember=false) = (%v, %v), want (false, nil)", persisted, err)
	}
	if _, err := osFake.Get("conn-1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected OS keychain entry deleted when remember=false, got %v", err)
	}
	if got, err := mgr.Get("conn-1"); err != nil || got != "pw-session" {
		t.Fatalf("Get session = (%q, %v), want (pw-session, nil)", got, err)
	}

	mgr.ClearSession()
	if _, err := mgr.Get("conn-1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound after ClearSession, got %v", err)
	}
}

func TestManagerUnavailableOSKeychainFallsBackToMemory(t *testing.T) {
	osFake := &fakePersistentStore{available: false}
	mgr := NewManager(osFake)

	if mgr.PersistentAvailable() {
		t.Fatal("expected PersistentAvailable() == false")
	}
	persisted, err := mgr.Set("conn-2", "pw2", true)
	if err != nil || persisted {
		t.Fatalf("Set with unavailable OS store = (%v, %v), want (false, nil)", persisted, err)
	}
	if got, err := mgr.Get("conn-2"); err != nil || got != "pw2" {
		t.Fatalf("Get fallback = (%q, %v), want (pw2, nil)", got, err)
	}
}

func TestManagerOSWriteErrorFallsBackToMemory(t *testing.T) {
	osFake := &fakePersistentStore{available: true, setErr: errors.New("locked")}
	mgr := NewManager(osFake)

	persisted, err := mgr.Set("conn-3", "pw3", true)
	if err == nil || persisted {
		t.Fatalf("expected error and persisted=false, got (%v, %v)", persisted, err)
	}
	if got, err := mgr.Get("conn-3"); err != nil || got != "pw3" {
		t.Fatalf("expected session fallback value pw3, got (%q, %v)", got, err)
	}
}

func TestManagerGetSessionSkipsOSKeychain(t *testing.T) {
	osFake := &fakePersistentStore{
		available: true,
		data:      map[string]string{"conn-os": "from-os"},
	}
	mgr := NewManager(osFake)

	// GetSession must not read from the OS store (e.g. avoids waking GNOME Keyring).
	if _, err := mgr.GetSession("conn-os"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetSession on OS-only secret = %v, want ErrNotFound", err)
	}
	// Session secrets are still returned.
	if _, err := mgr.Set("conn-mem", "from-mem", false); err != nil {
		t.Fatalf("Set session secret failed: %v", err)
	}
	if got, err := mgr.GetSession("conn-mem"); err != nil || got != "from-mem" {
		t.Fatalf("GetSession = (%q, %v), want (from-mem, nil)", got, err)
	}
}
