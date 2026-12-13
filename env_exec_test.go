package main

import (
	"bytes"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/Blinks44/hearth/internal/secretstore"
)

func TestParseEnvExecArgs(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		args      []string
		wantBinds []envExecBinding
		wantCmd   []string
		wantErr   bool
	}{
		{
			name:      "single secret",
			args:      []string{"--secret", "GITHUB_TOKEN", "--", "npx", "-y", "server"},
			wantBinds: []envExecBinding{{EnvVar: "GITHUB_TOKEN", Key: "GITHUB_TOKEN"}},
			wantCmd:   []string{"npx", "-y", "server"},
		},
		{
			name:      "multiple and mapped secrets",
			args:      []string{"--secret=API_KEY", "--secret", "TOKEN=linear_pat", "--", "node", "index.js"},
			wantBinds: []envExecBinding{{EnvVar: "API_KEY", Key: "API_KEY"}, {EnvVar: "TOKEN", Key: "linear_pat"}},
			wantCmd:   []string{"node", "index.js"},
		},
		{
			name:    "missing secrets",
			args:    []string{"--", "echo", "hi"},
			wantErr: true,
		},
		{
			name:    "missing command",
			args:    []string{"--secret", "API_KEY", "--"},
			wantErr: true,
		},
		{
			name:    "invalid env var",
			args:    []string{"--secret", "123BAD", "--", "echo"},
			wantErr: true,
		},
		{
			name:    "unknown flag",
			args:    []string{"--foo", "bar", "--", "echo"},
			wantErr: true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			binds, cmd, err := parseEnvExecArgs(tc.args)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error, got binds=%v cmd=%v", binds, cmd)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if fmt.Sprint(binds) != fmt.Sprint(tc.wantBinds) {
				t.Fatalf("binds = %v, want %v", binds, tc.wantBinds)
			}
			if fmt.Sprint(cmd) != fmt.Sprint(tc.wantCmd) {
				t.Fatalf("cmd = %v, want %v", cmd, tc.wantCmd)
			}
		})
	}
}

func TestEnvExecHelperProcess(t *testing.T) {
	if os.Getenv("HEARTH_ENV_EXEC_HELPER") != "1" {
		return
	}
	_, _ = fmt.Fprintf(os.Stdout, "TOKEN=%s|OTHER=%s\n", os.Getenv("GITHUB_TOKEN"), os.Getenv("MAPPED_KEY"))
	if os.Getenv("HEARTH_ENV_EXEC_FAIL") == "1" {
		os.Exit(7)
	}
	os.Exit(0)
}

func TestRunEnvExec(t *testing.T) {
	mem := secretstore.NewMemoryStore()
	const secretVal = "ghp_super_secret_token_42"
	const mappedVal = "lin_mapped_99"
	if err := mem.Set("env:GITHUB_TOKEN", secretVal); err != nil {
		t.Fatal(err)
	}
	if err := mem.Set("custom_key", mappedVal); err != nil {
		t.Fatal(err)
	}

	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HEARTH_ENV_EXEC_HELPER", "1")

	var stdout, stderr bytes.Buffer
	code := runEnv(
		[]string{"exec", "--secret", "GITHUB_TOKEN", "--secret", "MAPPED_KEY=custom_key", "--", exe, "-test.run=^TestEnvExecHelperProcess$"},
		mem,
		strings.NewReader(""),
		&stdout,
		&stderr,
	)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0 (stderr: %s)", code, stderr.String())
	}
	if got := strings.TrimSpace(stdout.String()); got != "TOKEN="+secretVal+"|OTHER="+mappedVal {
		t.Fatalf("stdout = %q", got)
	}
	if stderr.Len() != 0 {
		t.Fatalf("unexpected stderr: %q", stderr.String())
	}

	// Missing secret fails without leaking any other secret value.
	stdout.Reset()
	stderr.Reset()
	code = runEnv([]string{"exec", "--secret", "NO_SUCH_KEY", "--", exe, "-test.run=^TestEnvExecHelperProcess$"}, mem, nil, &stdout, &stderr)
	if code != 1 {
		t.Fatalf("missing secret exit code = %d, want 1", code)
	}
	if strings.Contains(stderr.String(), secretVal) {
		t.Fatalf("stderr leaked unrelated secret")
	}

	// Non-zero child exit code is forwarded.
	t.Setenv("HEARTH_ENV_EXEC_FAIL", "1")
	stdout.Reset()
	stderr.Reset()
	code = runEnv([]string{"exec", "--secret", "GITHUB_TOKEN", "--", exe, "-test.run=^TestEnvExecHelperProcess$"}, mem, nil, &stdout, &stderr)
	if code != 7 {
		t.Fatalf("child exit code = %d, want 7", code)
	}
}
