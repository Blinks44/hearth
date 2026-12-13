package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"strings"

	"github.com/Blinks44/hearth/internal/secretstore"
)

// envExecBinding maps a keychain secret key to a child environment variable.
type envExecBinding struct {
	EnvVar string
	Key    string
}

// runEnv handles `hearth env exec --secret KEY [--secret ENV=KEY] -- <cmd> [args...]`.
// It resolves secret values from the OS keychain into the child process's
// environment without writing them to disk or printing them.
func runEnv(args []string, store secretstore.Store, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] != "exec" {
		_, _ = fmt.Fprintln(stderr, "usage: hearth env exec --secret KEY_NAME [--secret ENV_VAR=KEY_NAME] -- <cmd> [args...]")
		return 2
	}
	bindings, cmdArgs, err := parseEnvExecArgs(args[1:])
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "hearth env exec: %v\n", err)
		return 2
	}
	if store == nil {
		store = secretstore.NewOSStore(secretstore.DefaultService)
	}
	if !store.Available() {
		_, _ = fmt.Fprintln(stderr, "hearth env exec: OS keychain is unavailable")
		return 1
	}

	resolved := make(map[string]string, len(bindings))
	for _, b := range bindings {
		val, err := lookupEnvSecret(store, b.Key)
		if err != nil {
			if errors.Is(err, secretstore.ErrNotFound) {
				_, _ = fmt.Fprintf(stderr, "hearth env exec: secret %q not found in keychain\n", b.Key)
			} else {
				_, _ = fmt.Fprintf(stderr, "hearth env exec: read secret %q: %v\n", b.Key, err)
			}
			return 1
		}
		resolved[b.EnvVar] = val
	}

	cmd := exec.Command(cmdArgs[0], cmdArgs[1:]...)
	cmd.Stdin = stdin
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	cmd.Env = mergeProcessEnv(os.Environ(), resolved)

	if err := cmd.Start(); err != nil {
		_, _ = fmt.Fprintf(stderr, "hearth env exec: start %s: %v\n", cmdArgs[0], err)
		return 127
	}

	sigCh := make(chan os.Signal, 2)
	signal.Notify(sigCh, envExecSignals()...)
	done := make(chan struct{})
	go func() {
		for {
			select {
			case sig := <-sigCh:
				if cmd.Process != nil {
					_ = cmd.Process.Signal(sig)
				}
			case <-done:
				return
			}
		}
	}()

	err = cmd.Wait()
	signal.Stop(sigCh)
	close(done)
	if err != nil {
		if exitErr, ok := errors.AsType[*exec.ExitError](err); ok {
			return exitErr.ExitCode()
		}
		_, _ = fmt.Fprintf(stderr, "hearth env exec: %v\n", err)
		return 1
	}
	return 0
}

func parseEnvExecArgs(args []string) ([]envExecBinding, []string, error) {
	var bindings []envExecBinding
	seenEnv := map[string]bool{}
	i := 0
	for i < len(args) {
		arg := args[i]
		if arg == "--" {
			i++
			break
		}
		var spec string
		switch {
		case arg == "--secret":
			if i+1 >= len(args) {
				return nil, nil, errors.New("flag --secret requires a value")
			}
			spec = args[i+1]
			i += 2
		case strings.HasPrefix(arg, "--secret="):
			spec = strings.TrimPrefix(arg, "--secret=")
			i++
		case strings.HasPrefix(arg, "-"):
			return nil, nil, fmt.Errorf("unknown flag %q", arg)
		default:
			return nil, nil, fmt.Errorf("unexpected argument %q before --", arg)
		}
		b, err := parseSecretBinding(spec)
		if err != nil {
			return nil, nil, err
		}
		if !seenEnv[b.EnvVar] {
			seenEnv[b.EnvVar] = true
			bindings = append(bindings, b)
		}
	}
	if len(bindings) == 0 {
		return nil, nil, errors.New("at least one --secret is required")
	}
	if i >= len(args) || strings.TrimSpace(args[i]) == "" {
		return nil, nil, errors.New("missing command after --")
	}
	return bindings, args[i:], nil
}

func parseSecretBinding(spec string) (envExecBinding, error) {
	spec = strings.TrimSpace(spec)
	if spec == "" {
		return envExecBinding{}, errors.New("empty --secret name")
	}
	envVar, key, hasEq := strings.Cut(spec, "=")
	if !hasEq {
		key = envVar
	}
	if !isValidEnvVarName(envVar) {
		return envExecBinding{}, fmt.Errorf("invalid environment variable name %q", envVar)
	}
	if key == "" || strings.ContainsAny(key, "\x00\r\n") {
		return envExecBinding{}, fmt.Errorf("invalid secret key %q", key)
	}
	return envExecBinding{EnvVar: envVar, Key: key}, nil
}

func isValidEnvVarName(name string) bool {
	if name == "" {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		isLetter := (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || c == '_'
		isDigit := c >= '0' && c <= '9'
		if i == 0 && !isLetter {
			return false
		}
		if !isLetter && !isDigit {
			return false
		}
	}
	return true
}

func lookupEnvSecret(store secretstore.Store, key string) (string, error) {
	if strings.HasPrefix(key, "env:") {
		return store.Get(key)
	}
	if v, err := store.Get("env:" + key); err == nil {
		return v, nil
	} else if !errors.Is(err, secretstore.ErrNotFound) {
		return "", err
	}
	return store.Get(key)
}

func mergeProcessEnv(base []string, overrides map[string]string) []string {
	out := make([]string, 0, len(base)+len(overrides))
	for _, entry := range base {
		k, _, ok := strings.Cut(entry, "=")
		if ok && envKeyMatchesOverride(k, overrides) {
			continue
		}
		out = append(out, entry)
	}
	for k, v := range overrides {
		out = append(out, k+"="+v)
	}
	return out
}

func envKeyMatchesOverride(key string, overrides map[string]string) bool {
	if _, ok := overrides[key]; ok {
		return true
	}
	if envKeysCaseInsensitive() {
		for k := range overrides {
			if strings.EqualFold(k, key) {
				return true
			}
		}
	}
	return false
}
