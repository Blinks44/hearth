package store

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestServerProfileUpsertAndNoSecretsInJSON(t *testing.T) {
	var list []ServerProfile
	list = UpsertServerProfile(list, ServerProfile{
		ID:             "srv-prod",
		Name:           "prod-eu-1",
		Host:           "195.201.48.12",
		User:           "ubuntu",
		AuthMode:       ServerAuthPassword,
		Env:            ServerEnvProd,
		RememberSecret: true,
	})
	if len(list) != 1 {
		t.Fatalf("expected 1 profile, got %d", len(list))
	}
	// Prod must default to ReadOnly=true.
	if !list[0].ReadOnly || !list[0].EffectiveReadOnly() {
		t.Fatalf("expected Prod profile to enforce ReadOnly")
	}
	if list[0].PasswordSecretKey() != "ssh:srv-prod:password" {
		t.Fatalf("unexpected password secret key: %q", list[0].PasswordSecretKey())
	}
	if list[0].PassphraseSecretKey() != "ssh:srv-prod:passphrase" {
		t.Fatalf("unexpected passphrase secret key: %q", list[0].PassphraseSecretKey())
	}

	raw, err := json.Marshal(Settings{ServerProfiles: list})
	if err != nil {
		t.Fatalf("marshal settings: %v", err)
	}
	if strings.Contains(strings.ToLower(string(raw)), "password") || strings.Contains(strings.ToLower(string(raw)), "passphrase") {
		// AuthMode value "password" is expected, check no secret field key exists.
		if strings.Contains(string(raw), `"password":`) || strings.Contains(string(raw), `"passphrase":`) {
			t.Fatalf("unexpected secret field in serialized settings: %s", string(raw))
		}
	}

	list = DeleteServerProfile(list, "srv-prod")
	if len(list) != 0 {
		t.Fatalf("expected profile deleted")
	}
}
