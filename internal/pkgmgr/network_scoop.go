package pkgmgr

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/sysenv"
)

type scoopTarget struct {
	pkgIdx int
	name   string
	rawURL string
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
	results, err := fetchManifests(ctx, len(targets), func(i int) manifestResult {
		t := targets[i]
		return fetchScoopManifest(ctx, client, t.name, t.rawURL)
	})
	if results == nil {
		return nil, err
	}
	for i, target := range targets {
		res := results[i]
		if res.err != nil || res.notFound || res.version == "" {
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
	return out, err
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

func fetchScoopManifest(ctx context.Context, client *http.Client, name, endpoint string) manifestResult {
	body, err := readManifest(ctx, client, endpoint, true)
	if err != nil {
		return manifestResult{err: fmt.Errorf("scoop %s: %w", name, err)}
	}
	if body == nil {
		return manifestResult{notFound: true}
	}
	var manifest struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(body, &manifest); err != nil {
		return manifestResult{err: fmt.Errorf("scoop %s: %w", name, err)}
	}
	return manifestResult{version: strings.TrimSpace(manifest.Version)}
}
