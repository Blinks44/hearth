package versions

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

// LaravelCLILatestURL is the GitHub Releases endpoint for Laravel's standalone
// unified CLI (laravel/cli-releases). Tests override laravelCLILatestURL.
const LaravelCLILatestURL = "https://api.github.com/repos/laravel/cli-releases/releases/latest"

var laravelCLILatestURL = LaravelCLILatestURL

// FetchLaravelCLI gets the newest stable release of the unified Laravel CLI
// through c.
func FetchLaravelCLI(ctx context.Context, c *Cache) (Latest, error) {
	data, fetched, err := c.Get(ctx, "laravel-cli-latest.json", laravelCLILatestURL)
	if err != nil {
		return Latest{}, err
	}
	v, err := ParseGitHubLatest(data)
	if err != nil {
		return Latest{}, err
	}
	return Latest{Version: v, Fetched: fetched}, nil
}

// ParseGitHubLatest reads a release version from GitHub's /releases/latest JSON
// payload, stripping any leading "v".
func ParseGitHubLatest(data []byte) (string, error) {
	var p struct {
		TagName string `json:"tag_name"`
	}
	if err := json.Unmarshal(data, &p); err != nil {
		return "", fmt.Errorf("read github release: %w", err)
	}
	v := strings.TrimPrefix(strings.TrimSpace(p.TagName), "v")
	if v == "" {
		return "", fmt.Errorf("read github release: no tag_name")
	}
	return v, nil
}
