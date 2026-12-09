package ops

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/Blinks44/hearth/internal/ai"
	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/secretstore"
	"github.com/Blinks44/hearth/internal/sysenv"
	"github.com/Blinks44/hearth/locales"
)

// SecretKeychainMovable reports whether Hearth can move s's plaintext env
// secrets into the OS keychain and wrap its stdio command with `hearth env exec`.
func SecretKeychainMovable(s inventory.MCPServer) bool {
	if s.Transport != "stdio" || len(s.PlainEnv) == 0 || !MCPRemovable(s) {
		return false
	}
	return s.Command != ""
}

// MCPSecretKeychainPlan builds a reviewed plan that stores s's plaintext env
// values in the OS keychain (under `env:<VAR>`), removes them from the agent
// config file, and wraps the server command with `<hearthExe> env exec`.
// If any step or verification fails, stored keychain entries are rolled back.
func MCPSecretKeychainPlan(
	s inventory.MCPServer,
	hearthExe string,
	store secretstore.Store,
	env sysenv.Env,
	names func(string) string,
) (Plan, error) {
	if !SecretKeychainMovable(s) {
		return Plan{}, errors.New(locales.SecretKeychainNotMovable(names(s.Agent)))
	}
	if store == nil || !store.Available() {
		return Plan{}, errors.New(locales.SecretKeychainUnavailable())
	}
	if !filepath.IsAbs(hearthExe) {
		return Plan{}, errors.New("hearth executable must have an absolute path")
	}

	def, err := ai.ReadMCPDef(s)
	if err != nil {
		return Plan{}, err
	}
	var vars []secretVar
	for _, n := range s.PlainEnv {
		v := def.Env[n]
		if v == "" {
			continue
		}
		vars = append(vars, secretVar{Name: n, Value: v})
	}
	if len(vars) == 0 {
		return Plan{}, errors.New(locales.SecretKeychainNotMovable(names(s.Agent)))
	}

	hide := make([]string, 0, len(vars))
	var secretNames []string
	for _, v := range vars {
		hide = append(hide, v.Value)
		secretNames = append(secretNames, v.Name)
	}

	newCmd, newArgs := wrapCommandWithEnvExec(hearthExe, secretNames, def.Command, def.Args)

	var steps []Step
	for _, v := range vars {
		key := "env:" + v.Name
		val := v.Value
		hadPrev := false
		prevVal := ""
		if existing, err := store.Get(key); err == nil {
			hadPrev = true
			prevVal = existing
		}
		note := locales.SecretKeychainStep(v.Name)
		steps = append(steps, Step{
			Note: note,
			Action: func(_ context.Context, logf func(string, ...any)) error {
				if err := store.Set(key, val); err != nil {
					return fmt.Errorf("store %s in keychain: %w", v.Name, err)
				}
				logf("stored %s in OS keychain", key)
				return nil
			},
			Undo: &Step{
				Note: note,
				Action: func(_ context.Context, logf func(string, ...any)) error {
					if hadPrev {
						if err := store.Set(key, prevVal); err != nil {
							return err
						}
						logf("restored previous %s in OS keychain", key)
						return nil
					}
					if err := store.Delete(key); err != nil {
						return err
					}
					logf("removed %s from OS keychain", key)
					return nil
				},
			},
		})
	}

	editSteps, err := mcpKeychainConfigSteps(s, def, secretNames, newCmd, newArgs, hide)
	if err != nil {
		return Plan{}, err
	}
	steps = append(steps, editSteps...)

	title := names(s.Agent)
	p := Plan{
		Title: locales.SecretKeychainTitle(s.Name),
		Why:   locales.SecretKeychainWhy(tildeIn(s.File, env), title),
		Steps: steps,
	}
	for _, v := range vars {
		p.Changes = append(p.Changes, locales.SecretKeychainChange(v.Name))
	}
	p.Verify = func(context.Context) (string, error) {
		for _, v := range vars {
			got, err := store.Get("env:" + v.Name)
			if err != nil || got != v.Value {
				return "", errors.New(locales.SecretKeychainMissing(v.Name))
			}
		}
		found, ok := findServer(readServers(env, s.Project), s.Agent, s.Name, s.Project)
		if !ok {
			return "", errors.New(locales.McpCheckMissing(s.Name, title))
		}
		if len(found.PlainEnv) > 0 {
			return "", errors.New(locales.SecretStill(tildeIn(s.File, env)))
		}
		for _, v := range vars {
			if !slices.Contains(found.KeychainSecrets, v.Name) {
				return "", errors.New(locales.SecretKeychainMissing(v.Name))
			}
		}
		return locales.SecretKeychainMoved(varNames(vars)), nil
	}
	return p, nil
}

func wrapCommandWithEnvExec(hearthExe string, newSecrets []string, cmd string, args []string) (string, []string) {
	// If already wrapped with `hearth env exec`, append any missing --secret
	// bindings before `--` instead of double-wrapping.
	if len(args) >= 3 && args[0] == "env" && args[1] == "exec" {
		if dashIdx := slices.Index(args[2:], "--"); dashIdx >= 0 {
			dash := 2 + dashIdx
			existing := map[string]bool{}
			for i := 2; i < dash; i++ {
				switch {
				case args[i] == "--secret" && i+1 < dash:
					envVar, _, _ := strings.Cut(args[i+1], "=")
					existing[envVar] = true
					i++
				case strings.HasPrefix(args[i], "--secret="):
					envVar, _, _ := strings.Cut(strings.TrimPrefix(args[i], "--secret="), "=")
					existing[envVar] = true
				}
			}
			prefix := slices.Clone(args[:dash])
			for _, name := range newSecrets {
				if !existing[name] {
					prefix = append(prefix, "--secret", name)
				}
			}
			outArgs := append(prefix, args[dash:]...)
			outCmd := cmd
			if outCmd == "" || outCmd == "hearth" {
				outCmd = hearthExe
			}
			return outCmd, outArgs
		}
	}
	outArgs := make([]string, 0, 3+2*len(newSecrets)+len(args))
	outArgs = append(outArgs, "env", "exec")
	for _, name := range newSecrets {
		outArgs = append(outArgs, "--secret", name)
	}
	outArgs = append(outArgs, "--", cmd)
	outArgs = append(outArgs, args...)
	return hearthExe, outArgs
}

func mcpKeychainConfigSteps(
	s inventory.MCPServer,
	def ai.MCPDef,
	plainNames []string,
	newCmd string,
	newArgs []string,
	hide []string,
) ([]Step, error) {
	format := formatOf(s.Agent, s.File)
	switch format {
	case mcpTOML:
		text, _, err := readText(s.File)
		if err != nil {
			return nil, err
		}
		after, err := codexKeychainEdit(text, s.Name, plainNames, newCmd, newArgs)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", s.File, err)
		}
		return []Step{{Edit: &FileEdit{Path: s.File, Before: text, After: after, Hide: hide, DropCopy: true}}}, nil

	case mcpClaude:
		original, err := claudeServer(s)
		if err != nil {
			return nil, err
		}
		updated, err := jsonKeychainEdit(original, nil, "env", false, plainNames, len(def.Env), newCmd, newArgs)
		if err != nil {
			return nil, err
		}
		compact, err := compactJSON(updated)
		if err != nil {
			return nil, err
		}
		before, err := compactJSON(original)
		if err != nil {
			return nil, err
		}
		masked := FileEdit{Hide: hide}.Masked
		remove := []string{"claude", "mcp", "remove", "--scope", "user", s.Name}
		restore := []string{"claude", "mcp", "add-json", "--scope", "user", s.Name, before}
		return []Step{
			{Argv: remove, Undo: &Step{Argv: restore, Runs: append(slices.Clone(restore[:6]), masked(before)), Note: s.File}},
			{Argv: []string{"claude", "mcp", "add-json", "--scope", "user", s.Name, compact}, Undo: &Step{Argv: remove}},
		}, nil

	default:
		text, _, err := readText(s.File)
		if err != nil {
			return nil, err
		}
		root, envKey, cmdArray := "mcpServers", "env", false
		if format == mcpOpenCode {
			root, envKey, cmdArray = "mcp", "environment", true
		}
		after, err := jsonKeychainEdit(text, []string{root, s.Name}, envKey, cmdArray, plainNames, len(def.Env), newCmd, newArgs)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", s.File, err)
		}
		return []Step{{Edit: &FileEdit{Path: s.File, Before: text, After: after, Hide: hideMCPFile(s.Agent, text, hide), DropCopy: true}}}, nil
	}
}

func jsonKeychainEdit(
	text string,
	path []string,
	envKey string,
	cmdArray bool,
	plainNames []string,
	totalEnv int,
	newCmd string,
	newArgs []string,
) (string, error) {
	var err error
	for _, n := range plainNames {
		if text, err = JSONDelete(text, append(slices.Clone(path), envKey, n)); err != nil {
			return "", err
		}
	}
	if len(plainNames) >= totalEnv && totalEnv > 0 {
		if text, err = JSONDelete(text, append(slices.Clone(path), envKey)); err != nil {
			return "", err
		}
	}
	if cmdArray {
		raw, err := json.Marshal(append([]string{newCmd}, newArgs...))
		if err != nil {
			return "", err
		}
		return JSONSet(text, append(slices.Clone(path), "command"), raw)
	}
	cmdRaw, err := json.Marshal(newCmd)
	if err != nil {
		return "", err
	}
	if text, err = JSONSet(text, append(slices.Clone(path), "command"), cmdRaw); err != nil {
		return "", err
	}
	argsRaw, err := json.Marshal(newArgs)
	if err != nil {
		return "", err
	}
	return JSONSet(text, append(slices.Clone(path), "args"), argsRaw)
}

func codexKeychainEdit(text, serverName string, plainNames []string, newCmd string, newArgs []string) (string, error) {
	var cfg struct {
		MCPServers map[string]map[string]any `toml:"mcp_servers"`
	}
	if _, err := toml.Decode(text, &cfg); err != nil {
		return "", err
	}
	server, ok := cfg.MCPServers[serverName]
	if !ok {
		return "", fmt.Errorf("no server %s", serverName)
	}
	if e, ok := server["env"].(map[string]any); ok {
		for _, n := range plainNames {
			delete(e, n)
		}
		if len(e) == 0 {
			delete(server, "env")
		}
	}
	server["command"] = newCmd
	server["args"] = newArgs

	var b strings.Builder
	enc := toml.NewEncoder(&b)
	enc.Indent = ""
	if err := enc.Encode(map[string]any{"mcp_servers": map[string]any{serverName: server}}); err != nil {
		return "", err
	}
	lines := splitLines(strings.TrimPrefix(b.String(), "[mcp_servers]\n"))
	for i := len(lines) - 1; i > 0; i-- {
		if tomlTable(lines[i]) != "" && lines[i-1] != "" {
			lines = slices.Insert(lines, i, "")
		}
	}
	after, ok := replaceTOMLTable(text, serverTable(serverName), strings.TrimRight(joinLines(lines), "\n"))
	if !ok {
		return "", fmt.Errorf("no table [%s]", serverTable(serverName))
	}
	return after, nil
}
