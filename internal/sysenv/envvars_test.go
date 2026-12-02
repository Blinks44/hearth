package sysenv

import "testing"

func TestIsSecretAndMaskEnvVar(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		key, val   string
		wantSecret bool
		wantMasked string
	}{
		{"openai key", "OPENAI_API_KEY", "sk-proj-1234567890abcdef", true, MaskedSecret},
		{"github token", "GITHUB_TOKEN", "ghp_1234567890abcdef", true, MaskedSecret},
		{"db url", "DATABASE_URL", "postgres://admin:superpass@localhost:5432/app", true, "postgres://•••@localhost:5432/app"},
		{"proxy with pass", "HTTP_PROXY", "http://user:pass@proxy.local:8080", true, "http://•••@proxy.local:8080"},
		{"token prefix in generic var", "MY_CUSTOM_VAL", "ghp_1234567890abcdef", true, MaskedSecret},
		{"safe PWD", "PWD", "/Users/dev/hearth", false, "/Users/dev/hearth"},
		{"safe SSH_AUTH_SOCK", "SSH_AUTH_SOCK", "/tmp/ssh-agent.sock", false, "/tmp/ssh-agent.sock"},
		{"safe GOPATH", "GOPATH", "/Users/dev/go", false, "/Users/dev/go"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := IsSecretEnvVar(tc.key, tc.val); got != tc.wantSecret {
				t.Fatalf("IsSecretEnvVar(%q) = %v, want %v", tc.key, got, tc.wantSecret)
			}
			if got := MaskEnvValue(tc.key, tc.val); got != tc.wantMasked {
				t.Fatalf("MaskEnvValue(%q) = %q, want %q", tc.key, got, tc.wantMasked)
			}
		})
	}
}

func TestInspectVariablesAndAddNoRehashFlag(t *testing.T) {
	t.Parallel()
	term := Env{"PATH=/usr/bin", "GOPATH=/Users/dev/go", "OPENAI_API_KEY=sk-1234567890abcd"}
	gui := Env{"GOPATH=/Users/dev/go"}
	vars := InspectVariables(term, gui)
	if len(vars) != 2 {
		t.Fatalf("got %d vars, want 2 (PATH excluded): %+v", len(vars), vars)
	}
	if vars[0].Name != "GOPATH" || !vars[0].Tool || vars[0].Secret {
		t.Fatalf("unexpected GOPATH row: %+v", vars[0])
	}
	if vars[1].Name != "OPENAI_API_KEY" || !vars[1].Secret || vars[1].DisplayTerminal != MaskedSecret {
		t.Fatalf("unexpected OPENAI_API_KEY row: %+v", vars[1])
	}

	got, ok := AddNoRehashFlag(`eval "$(pyenv init -)"`)
	if !ok || got != `eval "$(pyenv init - --no-rehash)"` {
		t.Fatalf("AddNoRehashFlag = (%q, %v)", got, ok)
	}
	if StartupCulprit(got) != "" {
		t.Fatalf("expected StartupCulprit to ignore --no-rehash line, got %q", StartupCulprit(got))
	}
}
