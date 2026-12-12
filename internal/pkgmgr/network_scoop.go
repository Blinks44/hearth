package pkgmgr

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/sysenv"
)

const scoopManifestMaxBody = 512 << 10

type scoopTarget struct {
	pkgIdx int
	name   string
	rawURL string
}

type scoopFetchResult struct {
	version  string
	notFound bool
	err      error
}

// queryScoopNetwork checks Windows Scoop bucket manifests remotely over HTTPS
// (from Git or Scoop's known buckets) without modifying local Scoop buckets or
// running scoop update. Packages in private/unrecognized buckets preserve their
// local Available status.
func queryScoopNetwork(ctx context.Context, client *http.Client, env sysenv.Env, m inventory.PackageManager) ([]inventory.SystemPackage, error) {
	out := slices.Clone(m.Packages)
	userRoot := scoopUserRoot(env, m.Prefix)
	if userRoot == "" {
		return out, nil
	}
	var targets []scoopTarget
	var known map[string]string
	if data, err := os.ReadFile(filepath.Join(userRoot, "apps", "scoop", "current", "buckets.json")); err == nil {
		if json.Unmarshal(data, &known) != nil {
			known = nil
		}
	}
	for i, p := range out {
		if p.Path == "" {
			continue
		}
		var install struct {
			Bucket string
			Hold   bool
		}
		if err := scoopJSON(p.Path, "install.json", &install); err != nil {
			continue
		}
		if install.Hold {
			out[i].Available = ""
			continue
		}
		if install.Bucket == "" || strings.ContainsAny(install.Bucket, `/\:`) || install.Bucket == "." || install.Bucket == ".." {
			continue
		}
		bucketDir := filepath.Join(userRoot, "buckets", install.Bucket)
		relPath := scoopManifestRelPath(bucketDir, p.Name)
		if relPath == "" {
			continue
		}
		rawURL := gitRepoRawURL(bucketDir, relPath)
		// Scoop also installs buckets from ZIP archives. Never replace a
		// custom Git origin with a known bucket of the same name.
		if rawURL == "" && known[install.Bucket] != "" {
			if _, err := os.Lstat(filepath.Join(bucketDir, ".git")); os.IsNotExist(err) {
				rawURL = buildGitRawURL(known[install.Bucket], "HEAD", relPath)
			}
		}
		if rawURL == "" {
			continue
		}
		targets = append(targets, scoopTarget{pkgIdx: i, name: p.Name, rawURL: rawURL})
	}
	if len(targets) == 0 {
		return out, nil
	}
	if client == nil {
		client = defaultBrewHTTPClient
	}

	results := make([]scoopFetchResult, len(targets))
	jobs := make(chan int)
	workers := min(brewAPIConcurrency, len(targets))
	var wg sync.WaitGroup
	for range workers {
		wg.Go(func() {
			for idx := range jobs {
				if ctx.Err() != nil {
					results[idx] = scoopFetchResult{err: ctx.Err()}
					continue
				}
				results[idx] = fetchScoopManifest(ctx, client, targets[idx].name, targets[idx].rawURL)
			}
		})
	}
	func() {
		defer close(jobs)
		for i := range targets {
			select {
			case <-ctx.Done():
				return
			case jobs <- i:
			}
		}
	}()
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	var succeeded, failed int
	var firstErr error
	for i, target := range targets {
		res := results[i]
		if res.err != nil {
			failed++
			if firstErr == nil {
				firstErr = res.err
			}
			continue
		}
		succeeded++
		if res.notFound || res.version == "" {
			continue
		}
		p := &out[target.pkgIdx]
		if strings.HasPrefix(strings.ToLower(p.Version), "nightly") || strings.EqualFold(res.version, "nightly") {
			continue
		}
		if res.version == p.Version {
			p.Available = ""
			continue
		}
		if c, ok := compareScoopVersions(res.version, p.Version); ok {
			if c > 0 {
				p.Available = res.version
			} else {
				p.Available = ""
			}
		}
	}
	if failed > 0 && succeeded == 0 {
		return nil, firstErr
	}
	return out, firstErr
}

func scoopUserRoot(env sysenv.Env, fallback string) string {
	if user := env.Get("SCOOP"); user != "" {
		return user
	}
	if profile := env.Get("USERPROFILE"); profile != "" {
		return filepath.Join(profile, "scoop")
	}
	return fallback
}

func scoopManifestRelPath(bucketDir, name string) string {
	if name == "" || strings.ContainsAny(name, `/\:`) || name == "." || name == ".." {
		return ""
	}
	if _, err := os.Stat(filepath.Join(bucketDir, "bucket", name+".json")); err == nil {
		return "bucket/" + name + ".json"
	}
	if _, err := os.Stat(filepath.Join(bucketDir, name+".json")); err == nil {
		return name + ".json"
	}
	return "bucket/" + name + ".json"
}

func fetchScoopManifest(ctx context.Context, client *http.Client, name, endpoint string) scoopFetchResult {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return scoopFetchResult{err: fmt.Errorf("scoop %s: %w", name, err)}
	}
	req.Header.Set("User-Agent", "Hearth")
	resp, err := client.Do(req)
	if err != nil {
		return scoopFetchResult{err: fmt.Errorf("scoop %s: %w", name, err)}
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return scoopFetchResult{notFound: true}
	}
	if resp.StatusCode != http.StatusOK {
		return scoopFetchResult{err: fmt.Errorf("scoop %s: %s", name, resp.Status)}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, scoopManifestMaxBody+1))
	if err != nil {
		return scoopFetchResult{err: fmt.Errorf("scoop %s: %w", name, err)}
	}
	if len(body) > scoopManifestMaxBody {
		return scoopFetchResult{err: fmt.Errorf("scoop %s: manifest too large", name)}
	}
	var manifest struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(body, &manifest); err != nil {
		return scoopFetchResult{err: fmt.Errorf("scoop %s: %w", name, err)}
	}
	return scoopFetchResult{version: strings.TrimSpace(manifest.Version)}
}
