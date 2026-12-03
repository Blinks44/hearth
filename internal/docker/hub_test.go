package docker

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestIsRegistryRef(t *testing.T) {
	cases := []struct {
		ref  string
		want bool
	}{
		{"postgres", false},
		{"postgres:17-alpine", false},
		{"bitnami/postgresql:17", false},
		{"ghcr.io/org/app:1.0", true},
		{"docker-hub.2gis.ru/digital/redis:bitnami-8.2.0", true},
		{"localhost:5000/my-api:dev", true},
		{"localhost/my-api", true},
		{"127.0.0.1:5000/img", true},
		{"https://ghcr.io/org/app", false},
		{"", false},
	}
	for _, tc := range cases {
		if got := IsRegistryRef(tc.ref); got != tc.want {
			t.Errorf("IsRegistryRef(%q) = %v, want %v", tc.ref, got, tc.want)
		}
	}
}

func TestSearchHubAndListTags(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v2/search/repositories/":
			if r.URL.Query().Get("query") != "postgres" {
				t.Errorf("unexpected query %q", r.URL.Query().Get("query"))
			}
			_, _ = w.Write([]byte(`{
				"results": [
					{"repo_name":"postgres","short_description":"PostgreSQL DB","is_official":true,"star_count":13400,"pull_count":1000000},
					{"repo_name":"postgis/postgis","short_description":"PostGIS","is_official":false,"star_count":1900,"pull_count":50000}
				]
			}`))
		case "/v2/repositories/library/postgres/tags/":
			_, _ = w.Write([]byte(`{
				"results": [
					{"name":"17-alpine","last_updated":"2026-12-01T10:00:00Z"},
					{"name":"latest","last_updated":"2026-12-01T09:00:00Z"},
					{"name":"17-alpine","last_updated":"2026-12-01T08:00:00Z"}
				]
			}`))
		case "/v2/repositories/postgis/postgis/tags/":
			_, _ = w.Write([]byte(`{"results":[{"name":"17-3.5"}]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	results, err := searchHubAt(t.Context(), srv.Client(), srv.URL, "postgres", 10)
	if err != nil {
		t.Fatalf("searchHubAt: %v", err)
	}
	if len(results) != 2 || results[0].Name != "postgres" || !results[0].Official || results[0].Stars != 13400 {
		t.Fatalf("unexpected results: %+v", results)
	}

	tags, err := listHubTagsAt(t.Context(), srv.Client(), srv.URL, "postgres", 10)
	if err != nil {
		t.Fatalf("listHubTagsAt(postgres): %v", err)
	}
	if len(tags) != 2 || tags[0].Name != "17-alpine" || tags[1].Name != "latest" {
		t.Fatalf("unexpected tags: %+v", tags)
	}

	orgTags, err := listHubTagsAt(t.Context(), srv.Client(), srv.URL, "postgis/postgis", 10)
	if err != nil || len(orgTags) != 1 || orgTags[0].Name != "17-3.5" {
		t.Fatalf("unexpected org tags: %+v, err=%v", orgTags, err)
	}

	if _, err := listHubTagsAt(t.Context(), srv.Client(), srv.URL, "../etc/passwd", 10); err == nil {
		t.Fatal("expected invalid repo name to fail")
	}

	// Context cancellation degrades cleanly.
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := searchHubAt(cancelled, srv.Client(), srv.URL, "postgres", 10); err == nil {
		t.Fatal("expected cancelled context error")
	}
}
