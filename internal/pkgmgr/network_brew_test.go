package pkgmgr

import (
	"context"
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

func TestNetworkBrewAPI(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		switch r.URL.Path {
		case "/formula/node@24.json":
			_, _ = w.Write([]byte(`{"name":"node@24","versions":{"stable":"24.24.0"},"revision":0,"disabled":false}`))
		case "/formula/revbump.json":
			_, _ = w.Write([]byte(`{"name":"revbump","versions":{"stable":"1.2.0"},"revision":2,"disabled":false}`))
		case "/formula/multikeg.json":
			_, _ = w.Write([]byte(`{"name":"multikeg","versions":{"stable":"5.3.0"},"revision":0,"disabled":false}`))
		case "/formula/uptodate-keg.json":
			_, _ = w.Write([]byte(`{"name":"uptodate-keg","versions":{"stable":"2.0.0"},"revision":0,"disabled":false}`))
		case "/formula/disabled-pkg.json":
			_, _ = w.Write([]byte(`{"name":"disabled-pkg","versions":{"stable":"9.0.0"},"revision":0,"disabled":true}`))
		case "/cask/codex.json":
			_, _ = w.Write([]byte(`{"token":"codex","version":"0.177.3","disabled":false}`))
		case "/cask/cap.json":
			_, _ = w.Write([]byte(`{"token":"cap","version":"0.6.3,01M767RX4","disabled":false}`))
		case "/cask/figma.json":
			_, _ = w.Write([]byte(`{"token":"figma","version":"126.12.8","disabled":false}`))
		case "/cask/buildbump.json":
			_, _ = w.Write([]byte(`{"token":"buildbump","version":"1.0.0,101","disabled":false}`))
		case "/cask/warp.json":
			_, _ = w.Write([]byte(`{"token":"warp","version":"0.2026.12.09.08.19.stable_01","disabled":false}`))
		case "/cask/rolling.json":
			_, _ = w.Write([]byte(`{"token":"rolling","version":"latest","disabled":false}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	orig := brewAPIBaseURL
	t.Cleanup(func() { brewAPIBaseURL = orig })
	brewAPIBaseURL = srv.URL

	now := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	c := &versions.Cache{Dir: t.TempDir(), Client: srv.Client(), Now: func() time.Time { return now }}
	f := &run.Fake{}
	env := sysenv.Env{"HOME=" + t.TempDir()}

	m := inventory.PackageManager{
		ID:           "brew",
		Name:         "Homebrew",
		Path:         "/opt/homebrew/bin/brew",
		UpdatesKnown: true,
		Packages: []inventory.SystemPackage{
			{Name: "node@24", Kind: "formula", Tap: "homebrew/core", Version: "24.23.0_1"},
			{Name: "revbump", Kind: "formula", Tap: "homebrew/core", Version: "1.2.0_1"},
			{Name: "pinned-pkg", Kind: "formula", Tap: "homebrew/core", Version: "1.0.0", Available: "2.0.0", Pinned: true},
			{Name: "multikeg", Kind: "formula", Tap: "homebrew/core", Version: "5.1.0"},
			{Name: "multikeg", Kind: "formula", Tap: "homebrew/core", Version: "5.2.0", Available: "5.2.1"},
			{Name: "uptodate-keg", Kind: "formula", Tap: "homebrew/core", Version: "1.9.0"},
			{Name: "uptodate-keg", Kind: "formula", Tap: "homebrew/core", Version: "2.0.0"},
			{Name: "disabled-pkg", Kind: "formula", Tap: "homebrew/core", Version: "1.0.0", Available: "2.0.0"},
			{Name: "codex", Kind: "cask", Tap: "homebrew/cask", Version: "0.174.0"},
			{Name: "cap", Kind: "cask", Tap: "homebrew/cask", Version: "0.6.3"},
			{Name: "figma", Kind: "cask", Tap: "homebrew/cask", Version: "126.13.5"},
			{Name: "buildbump", Kind: "cask", Tap: "homebrew/cask", Version: "1.0.0,100"},
			{Name: "warp", Kind: "cask", Tap: "homebrew/cask", Version: "0.2026.10.14.08.27.stable_01"},
			{Name: "rolling", Kind: "cask", Tap: "homebrew/cask", Version: "latest"},
			{Name: "custom/tap/tool", Kind: "formula", Tap: "custom/tap", Version: "1.0.0", Available: "1.1.0"},
			{Name: "hearth", Kind: "cask", Tap: "blinks44/tap", Version: "1.4.0", Available: "1.5.0"},
		},
	}

	got := Network(t.Context(), c, f, env, m)
	if len(f.Calls()) != 0 {
		t.Fatalf("expected read-only HTTP check with zero brew subprocess calls, got %v", f.Calls())
	}
	if !got.UpdatesKnown || got.UpdateError != "" || !got.UpdatesFetched.Equal(now) {
		t.Fatalf("unexpected manager status: %+v", got)
	}
	wantAvail := []string{
		"24.24.0",                      // node@24
		"1.2.0_2",                      // revbump
		"",                             // pinned-pkg
		"",                             // multikeg 5.1.0
		"5.3.0",                        // multikeg 5.2.0 (preserved linked target)
		"",                             // uptodate-keg 1.9.0
		"",                             // uptodate-keg 2.0.0 (already up to date)
		"",                             // disabled-pkg
		"0.177.3",                      // codex
		"",                             // cap (self-updated to 0.6.3)
		"",                             // figma (self-updated newer than API)
		"1.0.0,101",                    // buildbump
		"0.2026.12.09.08.19.stable_01", // warp
		"",                             // rolling (latest)
		"1.1.0",                        // custom/tap/tool (third-party tap preserved)
		"1.5.0",                        // hearth (third-party tap cask preserved)
	}
	for i, want := range wantAvail {
		if got.Packages[i].Available != want {
			t.Errorf("%d (%s %s): available = %q, want %q", i, got.Packages[i].Name, got.Packages[i].Version, got.Packages[i].Available, want)
		}
	}
	// Original local snapshot must remain unmutated.
	if m.Packages[8].Available != "" {
		t.Fatalf("mutated input snapshot: %+v", m.Packages[8])
	}

	firstHits := hits.Load()
	if firstHits == 0 {
		t.Fatal("expected HTTP API requests")
	}

	// Second call within MaxAge uses cache with zero HTTP calls.
	cached := Network(t.Context(), c, f, env, m)
	if hits.Load() != firstHits || !cached.UpdatesKnown || cached.Packages[8].Available != "0.177.3" {
		t.Fatalf("expected cache hit: hits=%d->%d, got=%+v", firstHits, hits.Load(), cached)
	}

	// WithForce revalidates immediately (as clicking Check Updates does).
	now = now.Add(5 * time.Minute)
	forced := Network(versions.WithForce(t.Context()), c, f, env, m)
	if hits.Load() <= firstHits || !forced.UpdatesFetched.Equal(now) {
		t.Fatalf("expected forced revalidation: hits=%d->%d, fetched=%v", firstHits, hits.Load(), forced.UpdatesFetched)
	}
}

func TestNetworkBrewPartialFailure(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/cask/codex.json":
			_, _ = w.Write([]byte(`{"token":"codex","version":"0.177.3","disabled":false}`))
		case "/formula/go.json":
			http.Error(w, "upstream error", http.StatusBadGateway)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	orig := brewAPIBaseURL
	t.Cleanup(func() { brewAPIBaseURL = orig })
	brewAPIBaseURL = srv.URL

	c := &versions.Cache{Dir: t.TempDir(), Client: srv.Client()}
	m := inventory.PackageManager{
		ID:           "brew",
		Path:         "/opt/homebrew/bin/brew",
		UpdatesKnown: true,
		Packages: []inventory.SystemPackage{
			{Name: "codex", Kind: "cask", Tap: "homebrew/cask", Version: "0.174.0"},
			{Name: "go", Kind: "formula", Tap: "homebrew/core", Version: "1.27.4", Available: "1.27.5"},
		},
	}

	got := Network(t.Context(), c, &run.Fake{}, nil, m)
	if got.UpdateError == "" {
		t.Fatalf("expected partial warning, got %+v", got)
	}
	if got.Packages[0].Available != "0.177.3" {
		t.Errorf("codex available = %q, want 0.177.3", got.Packages[0].Available)
	}
	// Failing package keeps its local brew outdated result rather than dropping it.
	if got.Packages[1].Available != "1.27.5" {
		t.Errorf("go available = %q, want preserved 1.27.5", got.Packages[1].Available)
	}
}

func TestNetworkBrewTotalFailurePreservesLocal(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "down", http.StatusServiceUnavailable)
	}))
	defer srv.Close()

	orig := brewAPIBaseURL
	t.Cleanup(func() { brewAPIBaseURL = orig })
	brewAPIBaseURL = srv.URL

	c := &versions.Cache{Dir: t.TempDir(), Client: srv.Client()}
	m := inventory.PackageManager{
		ID:           "brew",
		Path:         "/opt/homebrew/bin/brew",
		UpdatesKnown: true,
		Packages: []inventory.SystemPackage{
			{Name: "phpstorm", Kind: "cask", Tap: "homebrew/cask", Version: "2026.3.0.1", Available: "2026.3.1"},
		},
	}

	got := Network(t.Context(), c, &run.Fake{}, nil, m)
	if got.UpdateError == "" {
		t.Fatalf("expected UpdateError on total failure, got %+v", got)
	}
	if got.Packages[0].Available != "2026.3.1" || !got.UpdatesKnown {
		t.Fatalf("expected local brew state preserved, got %+v", got)
	}
}

func TestBrewParsePinned(t *testing.T) {
	t.Parallel()
	f := &run.Fake{}
	f.Stdout("/opt/homebrew\n", "brew", "--prefix")
	f.Stdout(`{
		"formulae": [
			{"name":"postgresql@16","full_name":"postgresql@16","tap":"homebrew/core","pinned":true,"installed":[{"version":"16.4","installed_on_request":true}]},
			{"name":"git","full_name":"git","tap":"homebrew/core","pinned":false,"installed":[{"version":"2.49.0","installed_on_request":true}]}
		],
		"casks": []
	}`, "brew", "info", "--json=v2", "--installed")
	f.Stdout(`{"formulae":[],"casks":[]}`, "brew", "outdated", "--json=v2")
	f.Stdout("", "brew", "tap")

	probe := func(_ time.Duration, args ...string) ([]byte, error) {
		res, err := f.Run(context.Background(), run.Cmd{Args: append([]string{"brew"}, args...)})
		return res.Stdout, err
	}
	m := inventory.PackageManager{}
	brew(&m, probe)
	if len(m.Packages) != 2 {
		t.Fatalf("got %d packages, want 2", len(m.Packages))
	}
	if !m.Packages[0].Pinned || m.Packages[1].Pinned {
		t.Fatalf("pinned flags = [%v, %v], want [true, false]", m.Packages[0].Pinned, m.Packages[1].Pinned)
	}
}

func TestNetworkBrewThirdPartyTaps(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/blinks44/homebrew-tap/main/Casks/monny.rb":
			_, _ = w.Write([]byte("cask \"monny\" do\n  version \"1.9.0\"\nend\n"))
		case "/oven-sh/homebrew-tap/main/Formula/bun.rb":
			_, _ = w.Write([]byte("class Bun < Formula\n  version \"1.3.1\"\n  revision 1\n  head do\n    version \"9.9.9\"\n  end\nend\n"))
		case "/org/homebrew-tools/main/Formula/urlonly.rb":
			_, _ = w.Write([]byte("class Urlonly < Formula\n  url \"https://github.com/org/urlonly/archive/refs/tags/v2.4.0.tar.gz\"\nend\n"))
		case "/private/homebrew-tap/main/Formula/secret.rb":
			http.Error(w, "unauthorized", http.StatusNotFound)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	origGH := githubRawBaseURL
	t.Cleanup(func() { githubRawBaseURL = origGH })
	githubRawBaseURL = srv.URL

	prefix := t.TempDir()
	setupTap := func(owner, repo, remote, relFile string) {
		tapDir := filepath.Join(prefix, "Library", "Taps", owner, repo)
		writeScoopFile(t, filepath.Join(tapDir, ".git", "config"), "[remote \"origin\"]\n\turl = "+remote+"\n")
		writeScoopFile(t, filepath.Join(tapDir, ".git", "refs", "remotes", "origin", "HEAD"), "ref: refs/remotes/origin/main\n")
		writeScoopFile(t, filepath.Join(tapDir, filepath.FromSlash(relFile)), "# placeholder\n")
	}
	setupTap("blinks44", "homebrew-tap", "https://github.com/blinks44/homebrew-tap.git", "Casks/monny.rb")
	setupTap("oven-sh", "homebrew-tap", "git@github.com:oven-sh/homebrew-tap.git", "Formula/bun.rb")
	setupTap("org", "homebrew-tools", "https://github.com/org/homebrew-tools", "Formula/urlonly.rb")
	setupTap("private", "homebrew-tap", "https://github.com/private/homebrew-tap.git", "Formula/secret.rb")

	c := &versions.Cache{Dir: t.TempDir(), Client: srv.Client()}
	f := &run.Fake{}
	m := inventory.PackageManager{
		ID:           "brew",
		Name:         "Homebrew",
		Path:         "/opt/homebrew/bin/brew",
		Prefix:       prefix,
		UpdatesKnown: true,
		Packages: []inventory.SystemPackage{
			{Name: "monny", Kind: "cask", Tap: "blinks44/tap", Version: "1.8.6"},
			{Name: "oven-sh/tap/bun", Kind: "formula", Tap: "oven-sh/tap", Version: "1.3.0"},
			{Name: "org/tools/urlonly", Kind: "formula", Tap: "org/tools", Version: "2.3.0"},
			{Name: "private/tap/secret", Kind: "formula", Tap: "private/tap", Version: "1.0.0", Available: "1.0.1"},
		},
	}

	got := Network(t.Context(), c, f, nil, m)
	if len(f.Calls()) != 0 || !got.UpdatesKnown || got.UpdateError != "" {
		t.Fatalf("unexpected brew tap check result: calls=%v, m=%+v", f.Calls(), got)
	}
	want := []string{"1.9.0", "1.3.1_1", "2.4.0", "1.0.1"}
	for i, w := range want {
		if got.Packages[i].Available != w {
			t.Errorf("%d (%s): available = %q, want %q", i, got.Packages[i].Name, got.Packages[i].Available, w)
		}
	}
}

func TestParseBrewTapRuby(t *testing.T) {
	t.Parallel()
	archCask := `
cask "example" do
  on_arm do
    version "2.1.0"
  end
  on_intel do
    version "2.0.5"
  end
  livecheck do
    url "https://example.com/v9.9.9.dmg"
  end
end
`
	if res := parseBrewTapRuby("cask", "darwin", "arm64", []byte(archCask)); res.version != "2.1.0" || res.disabled || res.notFound {
		t.Errorf("arm64 cask = %+v, want 2.1.0", res)
	}
	if res := parseBrewTapRuby("cask", "darwin", "amd64", []byte(archCask)); res.version != "2.0.5" || res.disabled || res.notFound {
		t.Errorf("amd64 cask = %+v, want 2.0.5", res)
	}
	disabledFormula := `
class Old < Formula
  version "1.0.0"
  disable! date: "2026-01-01", because: :unmaintained
end
`
	if res := parseBrewTapRuby("formula", "darwin", "arm64", []byte(disabledFormula)); !res.disabled {
		t.Errorf("disabled formula = %+v, want disabled=true", res)
	}
}
