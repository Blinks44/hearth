package forge

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/secretstore"
	"github.com/Blinks44/hearth/internal/store"
	"github.com/Blinks44/hearth/internal/sysenv"
)

// TokenSource resolves a bearer/PAT token for a ForgeHost on demand without
// ever writing CLI tokens to disk or settings.
type TokenSource struct {
	Secrets *secretstore.Manager
	Runner  run.Runner
	Env     sysenv.Env
	GHPath  string
	GLab    string
}

// ResolveToken fetches the token for host according to host.AuthMode.
func (ts TokenSource) ResolveToken(ctx context.Context, host store.ForgeHost) (string, error) {
	switch host.AuthMode {
	case store.ForgeAuthGH:
		return ts.resolveGHToken(ctx, host)
	case store.ForgeAuthGLab:
		return ts.resolveGLabToken(ctx, host)
	case store.ForgeAuthToken, "":
		if ts.Secrets == nil {
			return "", errors.New("secret store unavailable")
		}
		key := host.TokenSecretKey()
		if key == "" {
			return "", errors.New("forge host has no ID")
		}
		var tok string
		var err error
		if host.RememberToken {
			tok, err = ts.Secrets.Get(key)
		} else {
			tok, err = ts.Secrets.GetSession(key)
			if errors.Is(err, secretstore.ErrNotFound) {
				tok, err = ts.Secrets.Get(key)
			}
		}
		if err != nil {
			return "", fmt.Errorf("missing token in keychain for %s", host.DisplayName())
		}
		tok = strings.TrimSpace(tok)
		if tok == "" {
			return "", fmt.Errorf("empty token for %s", host.DisplayName())
		}
		return tok, nil
	default:
		return "", fmt.Errorf("unsupported auth mode %q", host.AuthMode)
	}
}

func (ts TokenSource) resolveGHToken(ctx context.Context, host store.ForgeHost) (string, error) {
	if ts.Runner == nil {
		return "", errors.New("command runner unavailable for gh auth token")
	}
	bin := strings.TrimSpace(ts.GHPath)
	if bin == "" {
		bin = "gh"
	}
	args := []string{bin, "auth", "token"}
	if hostname := store.ForgeHostname(host.BaseURL); hostname != "" {
		args = append(args, "--hostname", hostname)
	}
	tctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	res, err := ts.Runner.Run(tctx, run.Cmd{Args: args, Env: ts.Env})
	if err != nil {
		return "", fmt.Errorf("run gh auth token: %w", err)
	}
	if res.ExitCode != 0 {
		msg := strings.TrimSpace(string(res.Stderr))
		if msg == "" {
			msg = fmt.Sprintf("exit code %d", res.ExitCode)
		}
		return "", fmt.Errorf("gh auth token failed: %s", msg)
	}
	tok := strings.TrimSpace(string(res.Stdout))
	if tok == "" {
		return "", errors.New("gh auth token returned empty output")
	}
	return tok, nil
}

func (ts TokenSource) resolveGLabToken(ctx context.Context, host store.ForgeHost) (string, error) {
	if ts.Runner == nil {
		return "", errors.New("command runner unavailable for glab token")
	}
	bin := strings.TrimSpace(ts.GLab)
	if bin == "" {
		bin = "glab"
	}
	args := []string{bin, "config", "get", "token"}
	if hostname := store.ForgeHostname(host.BaseURL); hostname != "" {
		args = append(args, "--host", hostname)
	}
	tctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	res, err := ts.Runner.Run(tctx, run.Cmd{Args: args, Env: ts.Env})
	if err != nil {
		return "", fmt.Errorf("run glab config get token: %w", err)
	}
	if res.ExitCode != 0 {
		msg := strings.TrimSpace(string(res.Stderr))
		if msg == "" {
			msg = fmt.Sprintf("exit code %d", res.ExitCode)
		}
		return "", fmt.Errorf("glab token lookup failed: %s", msg)
	}
	tok := strings.TrimSpace(string(res.Stdout))
	if tok == "" {
		return "", errors.New("glab returned an empty token")
	}
	return tok, nil
}

// NewClient constructs a GitHub or GitLab Client for host using an explicit
// token (never persisted by this package).
func NewClient(host store.ForgeHost, token string) (Client, error) {
	httpClient, err := NewHTTPClient(host.TLSCAPath, DefaultTimeout)
	if err != nil {
		return nil, err
	}
	baseURL := store.NormalizeForgeBaseURL(host.Kind, host.BaseURL)
	switch host.Kind {
	case KindGitHub:
		return newGitHubClient(baseURL, token, httpClient)
	case KindGitLab:
		return newGitLabClient(baseURL, token, httpClient)
	default:
		return nil, fmt.Errorf("unsupported forge kind %q", host.Kind)
	}
}
