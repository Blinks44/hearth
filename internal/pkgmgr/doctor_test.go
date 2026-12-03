package pkgmgr

import "testing"

func TestParseBrewDoctor(t *testing.T) {
	t.Parallel()

	t.Run("ready to brew", func(t *testing.T) {
		t.Parallel()
		rep := ParseBrewDoctor("Your system is ready to brew.\n", 0)
		if !rep.OK {
			t.Fatalf("expected OK=true, got %+v", rep)
		}
		if len(rep.Issues) != 0 {
			t.Fatalf("expected 0 issues, got %d", len(rep.Issues))
		}
	})

	t.Run("unlinked and cleanup warnings", func(t *testing.T) {
		t.Parallel()
		raw := `Please note that these warnings are just used to help the Homebrew maintainers
with debugging if you file an issue.

Warning: You have unlinked kegs in your Cellar.
Leaving kegs unlinked can lead to build-trouble and cause formulae that depend on
those kegs to fail to run properly once built. Run ` + "`brew link`" + ` on these:
  python@3.12

Warning: Outdated downloads found in cache.
Run ` + "`brew cleanup`" + ` to free disk space.
`
		rep := ParseBrewDoctor(raw, 1)
		if rep.OK {
			t.Fatal("expected OK=false")
		}
		if len(rep.Issues) != 2 {
			t.Fatalf("got %d issues, want 2: %+v", len(rep.Issues), rep.Issues)
		}
		if rep.Issues[0].Kind != "unlinked" || rep.Issues[0].ActionKind != "link" || rep.Issues[0].ActionTarget != "python@3.12" {
			t.Fatalf("unexpected issue[0]: %+v", rep.Issues[0])
		}
		if rep.Issues[1].Kind != "cleanup" || rep.Issues[1].ActionKind != "cleanup" {
			t.Fatalf("unexpected issue[1]: %+v", rep.Issues[1])
		}
	})
}
