package apiclient

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Blinks44/hearth/internal/secretstore"
	"github.com/Blinks44/hearth/internal/store"
)

func TestParseAndFormatHTTPFile(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "sample.http"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	parsed := ParseHTTPFile(string(raw))

	if len(parsed.Variables) != 1 || parsed.Variables[0].Name != "apiVersion" || parsed.Variables[0].Value != "v2" {
		t.Fatalf("unexpected file vars: %+v", parsed.Variables)
	}
	if len(parsed.Requests) != 4 {
		t.Fatalf("expected 4 requests, got %d", len(parsed.Requests))
	}

	r0 := parsed.Requests[0]
	if r0.Name != "List paid orders" || r0.Method != http.MethodGet || r0.Protocol != ProtocolHTTP {
		t.Fatalf("unexpected first request: %+v", r0)
	}
	if r0.URL != "{{baseUrl}}/api/{{apiVersion}}/orders" {
		t.Fatalf("unexpected URL: %q", r0.URL)
	}
	if len(r0.Params) != 2 || r0.Params[0].Key != "status" || r0.Params[1].Value != "20" {
		t.Fatalf("unexpected params: %+v", r0.Params)
	}

	r1 := parsed.Requests[1]
	if r1.Method != http.MethodPost || r1.BodyType != BodyJSON || !strings.Contains(r1.Body, `"plan": "pro_annual"`) {
		t.Fatalf("unexpected second request: %+v", r1)
	}

	r2 := parsed.Requests[2]
	if r2.Protocol != ProtocolSSE {
		t.Fatalf("expected SSE protocol for Accept: text/event-stream, got %q", r2.Protocol)
	}

	r3 := parsed.Requests[3]
	if r3.Protocol != ProtocolWS {
		t.Fatalf("expected WS protocol, got %q", r3.Protocol)
	}

	// Round-trip format and re-parse; ensure placeholders remain intact and secrets are never embedded.
	formatted := FormatHTTPFile(parsed)
	if !strings.Contains(formatted, "@apiVersion = v2") || !strings.Contains(formatted, "{{token}}") {
		t.Fatalf("formatted .http lost variables/placeholders:\n%s", formatted)
	}
	reparsed := ParseHTTPFile(formatted)
	if len(reparsed.Requests) != len(parsed.Requests) {
		t.Fatalf("round-trip request count mismatch: got %d want %d", len(reparsed.Requests), len(parsed.Requests))
	}
}

func TestEnvironmentResolutionAndNoSecretLeakInSettings(t *testing.T) {
	secrets := secretstore.NewManager(nil)
	env := store.APIEnvironment{
		ID:        "prod",
		Name:      "Prod",
		Kind:      store.APIEnvProd,
		AutoLocal: false,
		Variables: []store.APIEnvVar{
			{Name: "baseUrl", Value: "https://api.acme.dev"},
			{Name: "token", Value: "SHOULD_NOT_PERSIST", Secret: true, Remember: false},
		},
	}

	// Sanitized must strip secret values before settings persistence.
	sanitized := env.Sanitized()
	if sanitized.Variables[1].Value != "" {
		t.Fatalf("Sanitized leaked secret value: %q", sanitized.Variables[1].Value)
	}
	if !sanitized.ConfirmMutations() {
		t.Fatalf("Prod environment must confirm mutations by default")
	}

	// Store secret in secretstore and verify resolution + secretValues capture.
	if _, err := secrets.Set(store.APISecretKey("prod", "token"), "super-secret-jwt-999", false); err != nil {
		t.Fatalf("secret set: %v", err)
	}
	vars, secretVals := ResolveEnvironment(sanitized, secrets, map[string]string{"apiVersion": "v2"}, nil, nil)
	if vars["token"] != "super-secret-jwt-999" {
		t.Fatalf("expected resolved secret token, got %q", vars["token"])
	}
	if len(secretVals) != 1 || secretVals[0] != "super-secret-jwt-999" {
		t.Fatalf("unexpected secretValues: %+v", secretVals)
	}

	// Verify Prod guard rules.
	if !RequiresProdConfirm(sanitized, "POST", false) {
		t.Fatalf("POST in Prod must require confirmation")
	}
	if RequiresProdConfirm(sanitized, "GET", false) {
		t.Fatalf("GET in Prod must not require confirmation")
	}
	if RequiresProdConfirm(sanitized, "DELETE", true) {
		t.Fatalf("unlocked session must bypass Prod confirmation")
	}
}

func TestLocalAutoVars(t *testing.T) {
	auto := BuildLocalAutoVars("https://moduix.localhost/", []int{3000}, []int{9090})
	if auto["baseUrl"] != "https://moduix.localhost" {
		t.Fatalf("unexpected baseUrl: %q", auto["baseUrl"])
	}
	if auto["port"] != "3000" || auto["kubePort"] != "9090" {
		t.Fatalf("unexpected ports: %+v", auto)
	}
}
