package projects

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestReadEnvStatusKeyOnly(t *testing.T) {
	dir := t.TempDir()
	secret := "super_secret_token_987654321"
	envContent := "# comment\nexport APP_ENV=local\nAPI_KEY=" + secret + "\nEXTRA_LOCAL=1\n"
	exampleContent := "APP_ENV=example\nAPI_KEY=\nSENTRY_DSN=https://example\nAPP_CACHE_TTL=300\n"
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte(envContent), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".env.example"), []byte(exampleContent), 0o600); err != nil {
		t.Fatal(err)
	}

	st := readEnvStatus(dir)
	if st == nil {
		t.Fatal("expected non-nil EnvStatus")
	}
	if !st.HasEnv || st.EnvFile != ".env" || st.ExampleFile != ".env.example" {
		t.Fatalf("unexpected files: %+v", st)
	}
	if st.PresentCount != 3 || st.ExampleCount != 4 {
		t.Fatalf("unexpected counts: %+v", st)
	}
	wantMissing := []string{"APP_CACHE_TTL", "SENTRY_DSN"}
	if !reflect.DeepEqual(st.MissingKeys, wantMissing) {
		t.Fatalf("MissingKeys = %v, want %v", st.MissingKeys, wantMissing)
	}
	wantExtra := []string{"EXTRA_LOCAL"}
	if !reflect.DeepEqual(st.ExtraKeys, wantExtra) {
		t.Fatalf("ExtraKeys = %v, want %v", st.ExtraKeys, wantExtra)
	}
	wantEmpty := []string{"API_KEY"}
	if !reflect.DeepEqual(st.EmptyKeys, wantEmpty) {
		t.Fatalf("EmptyKeys = %v, want %v", st.EmptyKeys, wantEmpty)
	}
	// Secret invariant: secret value must never appear anywhere in EnvStatus.
	for _, k := range append(append(st.MissingKeys, st.ExtraKeys...), st.EmptyKeys...) {
		if strings.Contains(k, secret) {
			t.Fatalf("secret leaked into key list: %q", k)
		}
	}
}

func TestReadEnvStatusMissingEnvFile(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".env.dist"), []byte("DB_HOST=127.0.0.1\nDB_PORT=5432\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	st := readEnvStatus(dir)
	if st == nil {
		t.Fatal("expected non-nil EnvStatus")
	}
	if st.HasEnv || st.ExampleFile != ".env.dist" || st.PresentCount != 0 || len(st.MissingKeys) != 2 {
		t.Fatalf("unexpected status: %+v", st)
	}
}

func TestReadEnvStatusMultilineAndComments(t *testing.T) {
	dir := t.TempDir()
	envContent := "\ufeffPRIVATE_KEY=\"-----BEGIN KEY-----\nNOT_A_KEY=should_ignore\n-----END KEY-----\"\nAPP_HOST=localhost # inline comment\n"
	exampleContent := "PRIVATE_KEY=\nAPP_HOST=\n"
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte(envContent), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".env.example"), []byte(exampleContent), 0o600); err != nil {
		t.Fatal(err)
	}
	st := readEnvStatus(dir)
	if st == nil {
		t.Fatal("expected non-nil EnvStatus")
	}
	if st.PresentCount != 2 || len(st.MissingKeys) != 0 || len(st.ExtraKeys) != 0 {
		t.Fatalf("unexpected multiline status: %+v", st)
	}
}
