package pkgmgr

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"time"

	"golang.org/x/sync/errgroup"
)

var manifestClient = &http.Client{Timeout: 20 * time.Second}

type manifestResult struct {
	version  string
	disabled bool
	notFound bool
	err      error
}

// Keep successful results even when some repositories fail. Return nil on
// cancellation or total failure so Network retains the last cached snapshot.
func fetchManifests(ctx context.Context, count int, fetch func(int) manifestResult) ([]manifestResult, error) {
	results := make([]manifestResult, count)
	var group errgroup.Group
	group.SetLimit(8)
	for i := range results {
		if ctx.Err() != nil {
			break
		}
		group.Go(func() error {
			results[i] = fetch(i)
			return results[i].err
		})
	}
	err := group.Wait()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	for _, r := range results {
		if r.err == nil {
			return results, err
		}
	}
	return nil, err
}

// Missing manifests and private Git repositories keep the local version.
func readManifest(ctx context.Context, client *http.Client, endpoint string, git bool) ([]byte, error) {
	if client == nil {
		client = manifestClient
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Hearth")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusNotFound || (git && (resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden)) {
		return nil, nil
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fetch manifest: %s", resp.Status)
	}
	const limit = 512 << 10
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if len(body) > limit {
		return nil, fmt.Errorf("manifest too large")
	}
	return body, nil
}
