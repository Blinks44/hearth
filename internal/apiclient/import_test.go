package apiclient

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseCurlAndExportMasking(t *testing.T) {
	cmd := `curl -X POST \
  'https://api.acme.dev/v1/orders?status=paid' \
  -H 'Authorization: Bearer my-real-secret-token' \
  -H 'Content-Type: application/json' \
  --data-raw '{"amount": 14900}'`

	req, err := ParseCurl(cmd)
	if err != nil {
		t.Fatalf("ParseCurl failed: %v", err)
	}
	if req.Method != http.MethodPost || req.URL != "https://api.acme.dev/v1/orders" {
		t.Fatalf("unexpected method/url: %s %s", req.Method, req.URL)
	}
	if len(req.Params) != 1 || req.Params[0].Key != "status" || req.Params[0].Value != "paid" {
		t.Fatalf("unexpected params: %+v", req.Params)
	}
	if req.BodyType != BodyJSON || !strings.Contains(req.Body, "14900") {
		t.Fatalf("unexpected body: %q (%s)", req.Body, req.BodyType)
	}

	// Default ToCurl MUST mask Authorization and secret values.
	masked := ToCurl(req, nil, []string{"my-real-secret-token"}, false)
	if strings.Contains(masked, "my-real-secret-token") {
		t.Fatalf("ToCurl leaked secret by default: %s", masked)
	}
	if !strings.Contains(masked, RedactedPlaceholder) {
		t.Fatalf("expected redacted placeholder in masked curl: %s", masked)
	}

	// Explicit opt-in includes secrets.
	unmasked := ToCurl(req, nil, []string{"my-real-secret-token"}, true)
	if !strings.Contains(unmasked, "my-real-secret-token") {
		t.Fatalf("expected secret when includeSecrets=true: %s", unmasked)
	}
}

func TestImportOpenAPI(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "openapi.yaml"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	col, err := ImportOpenAPI(raw)
	if err != nil {
		t.Fatalf("ImportOpenAPI failed: %v", err)
	}
	if col.Name != "Shop API" {
		t.Fatalf("unexpected collection name: %q", col.Name)
	}
	if len(col.Requests) != 3 {
		t.Fatalf("expected 3 requests, got %d", len(col.Requests))
	}
	// Check $ref schema expansion on POST /orders.
	var postReqFound bool
	for _, r := range col.Requests {
		if r.Method == http.MethodPost && strings.Contains(r.URL, "/orders") {
			postReqFound = true
			if !strings.Contains(r.Body, `"amount": 14900`) || !strings.Contains(r.Body, `"email"`) {
				t.Fatalf("unexpected generated sample body: %s", r.Body)
			}
		}
		if r.Method == http.MethodDelete && !strings.Contains(r.URL, "{{id}}") {
			t.Fatalf("expected {id} converted to {{id}}, got %q", r.URL)
		}
	}
	if !postReqFound {
		t.Fatalf("POST /orders request not found in imported OpenAPI collection")
	}
}

func TestImportPostman(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "postman.json"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	col, err := ImportPostman(raw)
	if err != nil {
		t.Fatalf("ImportPostman failed: %v", err)
	}
	if col.Name != "Billing Postman" {
		t.Fatalf("unexpected collection name: %q", col.Name)
	}
	if len(col.Requests) != 2 {
		t.Fatalf("expected 2 requests, got %d", len(col.Requests))
	}
	if col.Requests[0].Name != "Orders / Get Orders" || col.Requests[0].Auth.Type != AuthBearer {
		t.Fatalf("unexpected first postman request: %+v", col.Requests[0])
	}
	if col.Requests[1].BodyType != BodyGraphQL {
		t.Fatalf("expected GraphQL body type, got %q", col.Requests[1].BodyType)
	}
}
