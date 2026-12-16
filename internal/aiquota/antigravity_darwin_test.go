package aiquota

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/Blinks44/hearth/internal/run"
)

func TestAntigravityKeychainAccounts(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		want  []string
		token string
	}{
		{"prefer unified", []string{"antigravity-unified"}, "unified"},
		{"legacy only", []string{"antigravity-unified", "antigravity"}, "legacy"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var accounts []string
			runner := fakeRunner{fn: func(_ context.Context, cmd run.Cmd) (run.Result, error) {
				if len(cmd.Args) != 7 || cmd.Args[3] != "gemini" || cmd.Args[4] != "-a" {
					t.Fatal("unexpected Keychain lookup")
				}
				account := cmd.Args[5]
				accounts = append(accounts, account)
				if account == "antigravity-unified" {
					if tc.token == "legacy" {
						return run.Result{ExitCode: 44}, nil
					}
					payload := []byte(`{"token":{"access_token":"unified","expiry":"2099-01-01T00:00:00Z"}}`)
					return run.Result{Stdout: []byte("go-keyring-base64:" + base64.StdEncoding.EncodeToString(payload))}, nil
				}
				return run.Result{Stdout: []byte(`{"access_token":"legacy"}`)}, nil
			}}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != "Bearer "+tc.token {
					t.Error("wrong quota token")
				}
				_, _ = w.Write([]byte(`{"buckets":[{"bucketId":"gemini-5h","remainingFraction":0.5}]}`))
			}))
			defer srv.Close()
			got := fetchAntigravity(t.Context(), FetchEnv{
				Home: t.TempDir(), Runner: runner, HTTP: srv.Client(),
				Installed: map[ProviderID]bool{ProviderAntigravity: true},
				Endpoints: map[ProviderID]string{ProviderAntigravity: srv.URL},
			})
			if !slices.Equal(accounts, tc.want) || !got.Connected() {
				t.Fatalf("accounts = %v, status = %s, want %v and connected", accounts, got.Status, tc.want)
			}
		})
	}
}
