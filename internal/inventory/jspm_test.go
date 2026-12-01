package inventory

import (
	"reflect"
	"strings"
	"testing"
)

func TestParseNpmrcBytes(t *testing.T) {
	raw := `
# User npmrc
registry = https://registry.npmjs.org/
@company:registry=https://npm.pkg.github.com/
@internal:registry="https://user:secret_pass@artifacts.company.internal/npm/"
//npm.pkg.github.com/:_authToken=ghp_super_secret_token_value
//artifacts.company.internal/npm/:_auth=dXNlcjpwYXNz
always-auth=true
`
	got := ParseNpmrcBytes([]byte(raw), "/home/dev/.npmrc", "")
	want := []NpmRegistry{
		{Scope: "", URL: "https://registry.npmjs.org/", File: "/home/dev/.npmrc", HasAuth: false},
		{Scope: "@company", URL: "https://npm.pkg.github.com/", File: "/home/dev/.npmrc", HasAuth: true},
		{Scope: "@internal", URL: "https://artifacts.company.internal/npm/", File: "/home/dev/.npmrc", HasAuth: true},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %+v\nwant %+v", got, want)
	}
	for _, r := range got {
		if strings.Contains(r.URL, "secret") || strings.Contains(r.URL, "ghp_") || strings.Contains(r.URL, "dXNl") {
			t.Fatalf("secret leaked into registry URL: %q", r.URL)
		}
	}
}

func TestParseNpmrcBytesBOMAndCRLF(t *testing.T) {
	raw := "\xEF\xBB\xBFregistry=https://registry.npmjs.org/\r\n@acme:registry=https://npm.pkg.github.com/\r\n//npm.pkg.github.com/:_authToken=ghp_secret\r\n"
	got := ParseNpmrcBytes([]byte(raw), `C:\Users\dev\.npmrc`, "")
	want := []NpmRegistry{
		{Scope: "", URL: "https://registry.npmjs.org/", File: `C:\Users\dev\.npmrc`, HasAuth: false},
		{Scope: "@acme", URL: "https://npm.pkg.github.com/", File: `C:\Users\dev\.npmrc`, HasAuth: true},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %+v\nwant %+v", got, want)
	}
}
