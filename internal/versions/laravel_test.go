package versions

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestFetchLaravelCLI(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"tag_name":"v0.5.2","draft":false,"prerelease":false}`))
	}))
	defer srv.Close()

	prev := laravelCLILatestURL
	laravelCLILatestURL = srv.URL
	t.Cleanup(func() { laravelCLILatestURL = prev })

	c := &Cache{Dir: t.TempDir(), Client: srv.Client()}
	got, err := FetchLaravelCLI(t.Context(), c)
	if err != nil {
		t.Fatalf("FetchLaravelCLI error: %v", err)
	}
	if got.Version != "0.5.2" {
		t.Fatalf("FetchLaravelCLI Version = %q, want 0.5.2", got.Version)
	}
}

func TestParseGitHubLatestErrors(t *testing.T) {
	for _, raw := range []string{`{}`, `{"tag_name":"   "}`, `not-json`} {
		if _, err := ParseGitHubLatest([]byte(raw)); err == nil {
			t.Errorf("ParseGitHubLatest(%q) succeeded, want error", raw)
		}
	}
}
