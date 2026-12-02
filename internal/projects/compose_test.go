package projects

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestReadComposeProfilesAndServices(t *testing.T) {
	dir := t.TempDir()
	composeYAML := `
services:
  web:
    image: nginx:1.27
    environment:
      API_SECRET: super-secret-value
  api:
    image: golang:1.24
  mailpit:
    image: axllent/mailpit
    profiles:
      - debug
      - tools
  prometheus:
    image: prom/prometheus
    profiles: ["monitoring", "debug"]
  bad-flag:
    image: alpine
    profiles:
      - "--privileged"
      - "has space"
`
	overrideYAML := `
services:
  debugger:
    image: alpine
    profiles:
      - local-debug
`
	if err := os.WriteFile(filepath.Join(dir, "compose.yaml"), []byte(composeYAML), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "compose.override.yaml"), []byte(overrideYAML), 0o600); err != nil {
		t.Fatal(err)
	}

	p := Read(dir)
	services, profiles := p.ComposeForFile("compose.yaml")
	wantServices := []string{"api", "bad-flag", "debugger", "mailpit", "prometheus", "web"}
	if !slices.Equal(services, wantServices) {
		t.Fatalf("services = %v, want %v", services, wantServices)
	}
	wantProfiles := []string{"debug", "local-debug", "monitoring", "tools"}
	if !slices.Equal(profiles, wantProfiles) {
		t.Fatalf("profiles = %v, want %v", profiles, wantProfiles)
	}
}

func TestReadComposeInvalidYAMLNonFatal(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "compose.yaml"), []byte("services: [unclosed"), 0o600); err != nil {
		t.Fatal(err)
	}
	p := Read(dir)
	services, profiles := p.ComposeForFile("compose.yaml")
	if len(services) != 0 || len(profiles) != 0 {
		t.Fatalf("got services=%v profiles=%v, want empty", services, profiles)
	}
}
