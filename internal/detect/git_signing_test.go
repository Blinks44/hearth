package detect

import (
	"testing"

	"github.com/Blinks44/hearth/internal/inventory"
)

func TestGitConfigWhitelistIncludesSigningKeysOnly(t *testing.T) {
	out := "" +
		"user.name=Dev User\n" +
		"user.email=dev@example.com\n" +
		"gpg.format=ssh\n" +
		"commit.gpgsign=true\n" +
		"user.signingkey=/Users/dev/.ssh/id_ed25519.pub\n" +
		"gpg.ssh.allowedsignersfile=/Users/dev/.ssh/allowed_signers\n" +
		"http.extraheader=AUTHORIZATION: bearer secret-token\n" +
		"url.https://token@github.com/.insteadof=https://github.com/\n"

	got := gitConfig(out)
	want := []inventory.Setting{
		{Name: "user.name", Value: "Dev User"},
		{Name: "user.email", Value: "dev@example.com"},
		{Name: "gpg.format", Value: "ssh"},
		{Name: "commit.gpgsign", Value: "true"},
		{Name: "user.signingkey", Value: "/Users/dev/.ssh/id_ed25519.pub"},
		{Name: "gpg.ssh.allowedsignersfile", Value: "/Users/dev/.ssh/allowed_signers"},
	}
	if len(got) != len(want) {
		t.Fatalf("len(gitConfig) = %d, want %d: %#v", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("got[%d] = %#v, want %#v", i, got[i], want[i])
		}
	}
}
