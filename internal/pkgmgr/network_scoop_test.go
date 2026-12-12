package pkgmgr

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/internal/versions"
)

func TestNetworkScoopRemoteManifests(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		switch r.URL.Path {
		case "/ScoopInstaller/Main/master/bucket/nodejs.json", "/ScoopInstaller/Extras/HEAD/bucket/ziptool.json":
			_, _ = w.Write([]byte(`{"version":"24.24.0"}`))
		case "/ScoopInstaller/Main/master/bucket/git.json":
			_, _ = w.Write([]byte(`{"version":"2.48.0"}`))
		case "/org/legacy-bucket/main/legacytool.json":
			_, _ = w.Write([]byte(`{"version":"3.1.0"}`))
		case "/org/private-bucket/main/bucket/secret.json":
			http.Error(w, "not found", http.StatusNotFound)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	origGH := githubRawBaseURL
	t.Cleanup(func() { githubRawBaseURL = origGH })
	githubRawBaseURL = srv.URL

	root := t.TempDir()
	setupApp := func(name, ver, installJSON string) string {
		dir := filepath.Join(root, "apps", name, "current")
		writeScoopFile(t, filepath.Join(dir, "manifest.json"), `{"version":"`+ver+`"}`)
		writeScoopFile(t, filepath.Join(dir, "install.json"), installJSON)
		return dir
	}
	setupBucket := func(name, remote, branch, relManifest string) {
		dir := filepath.Join(root, "buckets", name)
		writeScoopFile(t, filepath.Join(dir, ".git", "config"), "[remote \"origin\"]\n\turl = "+remote+"\n")
		writeScoopFile(t, filepath.Join(dir, ".git", "refs", "remotes", "origin", "HEAD"), "ref: refs/remotes/origin/"+branch+"\n")
		writeScoopFile(t, filepath.Join(dir, filepath.FromSlash(relManifest)), `{"version":"0.0.1"}`)
	}

	nodePath := setupApp("nodejs", "24.23.0", `{"bucket":"main"}`)
	gitPath := setupApp("git", "2.48.0", `{"bucket":"main"}`)
	heldPath := setupApp("heldtool", "1.0.0", `{"bucket":"main","hold":true}`)
	legacyPath := setupApp("legacytool", "3.0.0", `{"bucket":"legacy"}`)
	secretPath := setupApp("secret", "1.0.0", `{"bucket":"private"}`)

	setupBucket("main", "https://github.com/ScoopInstaller/Main.git", "master", "bucket/nodejs.json")
	writeScoopFile(t, filepath.Join(root, "buckets", "main", "bucket", "git.json"), `{"version":"2.48.0"}`)
	setupBucket("legacy", "git@github.com:org/legacy-bucket.git", "main", "legacytool.json")
	setupBucket("private", "https://github.com/org/private-bucket.git", "main", "bucket/secret.json")

	zipPath := setupApp("ziptool", "1.0-1", `{"bucket":"extras"}`)
	customPath := setupApp("custom", "1.0", `{"bucket":"custom"}`)
	writeScoopFile(t, filepath.Join(root, "apps", "scoop", "current", "buckets.json"), `{"extras":"https://github.com/ScoopInstaller/Extras","custom":"https://github.com/org/custom"}`)
	writeScoopFile(t, filepath.Join(root, "buckets", "extras", "bucket", "ziptool.json"), `{"version":"1.0"}`)
	setupBucket("custom", "https://example.org/org/custom", "main", "bucket/custom.json")

	now := time.Date(2026, 12, 12, 14, 0, 0, 0, time.UTC)
	c := &versions.Cache{Dir: t.TempDir(), Client: srv.Client(), Now: func() time.Time { return now }}
	f := &run.Fake{}
	env := sysenv.Env{"SCOOP=" + root}
	m := inventory.PackageManager{
		ID:           "scoop",
		Name:         "Scoop",
		Prefix:       root,
		Path:         filepath.Join(root, "shims", "scoop.ps1"),
		UpdatesKnown: true,
		Packages: []inventory.SystemPackage{
			{Name: "nodejs", Version: "24.23.0", Path: nodePath, Kind: "app"},
			{Name: "git", Version: "2.48.0", Available: "2.49.0", Path: gitPath, Kind: "app"},
			{Name: "heldtool", Version: "1.0.0", Available: "2.0.0", Path: heldPath, Kind: "app"},
			{Name: "legacytool", Version: "3.0.0", Path: legacyPath, Kind: "app"},
			{Name: "ziptool", Version: "1.0-1", Path: zipPath, Kind: "app"},
			{Name: "custom", Version: "1.0", Path: customPath, Kind: "app"},
			{Name: "secret", Version: "1.0.0", Available: "1.1.0", Path: secretPath, Kind: "app"},
		},
	}

	got := Network(t.Context(), c, f, env, m)
	if len(f.Calls()) != 0 || !got.UpdatesKnown || got.UpdateError != "" || !got.UpdatesFetched.Equal(now) {
		t.Fatalf("unexpected scoop network result: calls=%v, m=%+v", f.Calls(), got)
	}
	want := []string{"24.24.0", "", "", "3.1.0", "24.24.0", "", "1.1.0"}
	for i, w := range want {
		if got.Packages[i].Available != w {
			t.Errorf("%d (%s): available = %q, want %q", i, got.Packages[i].Name, got.Packages[i].Available, w)
		}
	}

	firstHits := hits.Load()
	if firstHits != 5 {
		t.Fatalf("got %d requests, want 5", firstHits)
	}
	cached := Network(t.Context(), c, f, env, m)
	if hits.Load() != firstHits || cached.Packages[0].Available != "24.24.0" {
		t.Fatalf("expected cache hit: hits %d->%d", firstHits, hits.Load())
	}
	now = now.Add(5 * time.Minute)
	forced := Network(versions.WithForce(t.Context()), c, f, env, m)
	if hits.Load() <= firstHits || !forced.UpdatesFetched.Equal(now) {
		t.Fatalf("expected forced revalidation: hits %d->%d", firstHits, hits.Load())
	}
}

func TestScoopHoldInvalidatesCachedUpdate(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"version":"2.0"}`))
	}))
	defer srv.Close()
	orig := githubRawBaseURL
	t.Cleanup(func() { githubRawBaseURL = orig })
	githubRawBaseURL = srv.URL

	root := t.TempDir()
	env := sysenv.Env{"SCOOP=" + root}
	app := filepath.Join(root, "apps", "tool", "current")
	bucket := filepath.Join(root, "buckets", "main")
	writeScoopFile(t, filepath.Join(app, "manifest.json"), `{"version":"1.0"}`)
	writeScoopFile(t, filepath.Join(bucket, "bucket", "tool.json"), `{"version":"1.0"}`)
	writeScoopFile(t, filepath.Join(bucket, ".git", "config"), "[remote \"origin\"]\nurl = https://github.com/ScoopInstaller/Main.git\n")
	cache := &versions.Cache{Dir: t.TempDir(), Client: srv.Client()}
	check := func(metadata, want string) {
		t.Helper()
		writeScoopFile(t, filepath.Join(app, "install.json"), metadata)
		got := Network(t.Context(), cache, &run.Fake{}, env, scoopManagers(env)[0])
		if got.UpdateError != "" || got.Packages[0].Available != want {
			t.Fatalf("metadata %s: got %+v, want available %q", metadata, got, want)
		}
	}
	check(`{"bucket":"main"}`, "2.0")
	check(`{"bucket":"main","hold":true}`, "")
	check(`{"bucket":"other"}`, "")
}
