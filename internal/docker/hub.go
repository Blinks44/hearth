package docker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	dockerHubBaseURL    = "https://hub.docker.com"
	maxHubResponseBytes = 2 << 20
)

// HubSearchResult is a repository returned by Docker Hub v2 search.
type HubSearchResult struct {
	Name        string
	Description string
	Official    bool
	Stars       int
	Pulls       int64
}

// HubTag is one tag available for a Docker Hub repository.
type HubTag struct {
	Name        string
	LastUpdated time.Time
}

// PopularImage is a curated official image shown before the user types a query.
type PopularImage struct {
	Title string
	Ref   string
}

// PopularOfficialImages returns a short list of commonly used official images
// for one-click pull in the image download dialog.
func PopularOfficialImages() []PopularImage {
	return []PopularImage{
		{Title: "PostgreSQL", Ref: "postgres:17-alpine"},
		{Title: "Redis", Ref: "redis:7-alpine"},
		{Title: "Nginx", Ref: "nginx:1.27-alpine"},
		{Title: "MariaDB", Ref: "mariadb:11"},
		{Title: "Alpine Linux", Ref: "alpine:3.21"},
		{Title: "Node.js", Ref: "node:22-alpine"},
	}
}

// IsRegistryRef reports whether raw specifies an explicit registry host
// (such as ghcr.io/org/app, registry.corp.example/team/redis:7, or localhost:5000/api).
func IsRegistryRef(raw string) bool {
	s := strings.TrimSpace(raw)
	if s == "" || strings.Contains(s, "://") {
		return false
	}
	first, rest, hasSlash := strings.Cut(s, "/")
	if !hasSlash || first == "" || rest == "" {
		return false
	}
	return first == "localhost" || strings.ContainsAny(first, ".:")
}

// SearchHub queries the public Docker Hub v2 search API without credentials.
func SearchHub(ctx context.Context, client *http.Client, query string, limit int) ([]HubSearchResult, error) {
	return searchHubAt(ctx, client, dockerHubBaseURL, query, limit)
}

func searchHubAt(ctx context.Context, client *http.Client, baseURL, query string, limit int) ([]HubSearchResult, error) {
	q := strings.TrimSpace(query)
	if q == "" {
		return nil, nil
	}
	if limit <= 0 {
		limit = 20
	}
	if limit > 50 {
		limit = 50
	}
	endpoint := strings.TrimRight(baseURL, "/") + "/v2/search/repositories/?query=" + url.QueryEscape(q) + "&page_size=" + strconv.Itoa(limit)
	data, err := hubGet(ctx, client, endpoint)
	if err != nil {
		return nil, err
	}
	var payload struct {
		Results []struct {
			RepoName         string `json:"repo_name"`
			Name             string `json:"name"`
			ShortDescription string `json:"short_description"`
			IsOfficial       bool   `json:"is_official"`
			StarCount        int    `json:"star_count"`
			PullCount        int64  `json:"pull_count"`
		} `json:"results"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, fmt.Errorf("read docker hub search response: %w", err)
	}
	out := make([]HubSearchResult, 0, len(payload.Results))
	for _, r := range payload.Results {
		name := strings.TrimSpace(r.RepoName)
		if name == "" {
			name = strings.TrimSpace(r.Name)
		}
		if name == "" {
			continue
		}
		out = append(out, HubSearchResult{
			Name:        name,
			Description: strings.TrimSpace(r.ShortDescription),
			Official:    r.IsOfficial,
			Stars:       r.StarCount,
			Pulls:       r.PullCount,
		})
	}
	return out, nil
}

// ListHubTags fetches recent tags for a Docker Hub repository ("postgres" or "owner/repo").
func ListHubTags(ctx context.Context, client *http.Client, repo string, limit int) ([]HubTag, error) {
	return listHubTagsAt(ctx, client, dockerHubBaseURL, repo, limit)
}

func listHubTagsAt(ctx context.Context, client *http.Client, baseURL, repo string, limit int) ([]HubTag, error) {
	ns, name, ok := splitHubRepo(repo)
	if !ok {
		return nil, errors.New("invalid docker hub repository name")
	}
	if limit <= 0 {
		limit = 15
	}
	if limit > 50 {
		limit = 50
	}
	endpoint := fmt.Sprintf("%s/v2/repositories/%s/%s/tags/?page_size=%d&ordering=last_updated",
		strings.TrimRight(baseURL, "/"), url.PathEscape(ns), url.PathEscape(name), limit)
	data, err := hubGet(ctx, client, endpoint)
	if err != nil {
		return nil, err
	}
	var payload struct {
		Results []struct {
			Name        string `json:"name"`
			LastUpdated string `json:"last_updated"`
		} `json:"results"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, fmt.Errorf("read docker hub tags response: %w", err)
	}
	out := make([]HubTag, 0, len(payload.Results))
	seen := make(map[string]bool, len(payload.Results))
	for _, r := range payload.Results {
		tag := strings.TrimSpace(r.Name)
		if tag == "" || seen[tag] {
			continue
		}
		seen[tag] = true
		var ts time.Time
		if r.LastUpdated != "" {
			ts, _ = time.Parse(time.RFC3339Nano, r.LastUpdated)
		}
		out = append(out, HubTag{Name: tag, LastUpdated: ts})
	}
	return out, nil
}

func splitHubRepo(raw string) (namespace, name string, ok bool) {
	s := strings.TrimSpace(raw)
	if s == "" || IsRegistryRef(s) || strings.ContainsAny(s, ":@ \t\r\n") {
		return "", "", false
	}
	parts := strings.Split(s, "/")
	switch len(parts) {
	case 1:
		if !validHubSegment(parts[0]) {
			return "", "", false
		}
		return "library", parts[0], true
	case 2:
		if !validHubSegment(parts[0]) || !validHubSegment(parts[1]) {
			return "", "", false
		}
		return parts[0], parts[1], true
	default:
		return "", "", false
	}
}

func validHubSegment(s string) bool {
	if s == "" || s == "." || s == ".." || strings.HasPrefix(s, "-") {
		return false
	}
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '.' || r == '-' {
			continue
		}
		return false
	}
	return true
}

func hubGet(ctx context.Context, client *http.Client, endpoint string) ([]byte, error) {
	if client == nil {
		client = &http.Client{Timeout: 12 * time.Second}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("build docker hub request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "Hearth")
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("docker hub request: %w", err)
	}
	defer resp.Body.Close() //nolint:errcheck // response body close
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("docker hub returned HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxHubResponseBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read docker hub body: %w", err)
	}
	if len(data) > maxHubResponseBytes {
		return nil, errors.New("docker hub response too large")
	}
	return data, nil
}
