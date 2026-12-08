//go:build integration

package secretstore

import (
	"errors"
	"testing"
)

func TestOSStoreRoundTrip(t *testing.T) {
	store := NewOSStore(DefaultService + ".test")
	if !store.Available() {
		t.Skip("OS keychain is unavailable in this environment")
	}
	const key = "hearth-integration-test-key"
	t.Cleanup(func() { _ = store.Delete(key) })

	if err := store.Set(key, "test-secret-value"); err != nil {
		t.Fatalf("Set failed: %v", err)
	}
	got, err := store.Get(key)
	if err != nil {
		t.Fatalf("Get failed: %v", err)
	}
	if got != "test-secret-value" {
		t.Fatalf("Get = %q, want %q", got, "test-secret-value")
	}
	if err := store.Delete(key); err != nil {
		t.Fatalf("Delete failed: %v", err)
	}
	if _, err := store.Get(key); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound after delete, got %v", err)
	}
}
