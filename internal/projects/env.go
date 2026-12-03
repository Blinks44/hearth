package projects

import (
	"bufio"
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/joho/godotenv"
)

// EnvStatus compares the key names in a project's .env file against its
// template (.env.example, .env.dist, or .env.sample).
//
// Invariant: Hearth ONLY reads and retains variable key names. Values are
// discarded immediately during parsing and never stored or displayed.
type EnvStatus struct {
	HasEnv       bool
	EnvFile      string   // ".env" when present
	ExampleFile  string   // ".env.example", ".env.dist", or ".env.sample" when present
	PresentCount int      // number of distinct keys present in .env
	ExampleCount int      // number of distinct keys declared in ExampleFile
	MissingKeys  []string // keys in ExampleFile missing from .env (sorted)
	ExtraKeys    []string // keys in .env not listed in ExampleFile (sorted)
}

var envExampleCandidates = []string{".env.example", ".env.dist", ".env.sample"}

func readEnvStatus(dir string) *EnvStatus {
	var envKeys map[string]bool
	envFile := ""
	if data, err := os.ReadFile(filepath.Join(dir, ".env")); err == nil {
		envFile = ".env"
		envKeys = parseEnvKeys(data)
		clear(data)
	}
	var exampleKeys map[string]bool
	exampleFile := ""
	for _, cand := range envExampleCandidates {
		if data, err := os.ReadFile(filepath.Join(dir, cand)); err == nil {
			exampleFile = cand
			exampleKeys = parseEnvKeys(data)
			clear(data)
			break
		}
	}
	if envFile == "" && exampleFile == "" {
		return nil
	}
	st := &EnvStatus{
		HasEnv:       envFile != "",
		EnvFile:      envFile,
		ExampleFile:  exampleFile,
		PresentCount: len(envKeys),
		ExampleCount: len(exampleKeys),
	}
	for k := range exampleKeys {
		if !envKeys[k] {
			st.MissingKeys = append(st.MissingKeys, k)
		}
	}
	for k := range envKeys {
		if exampleFile != "" && !exampleKeys[k] {
			st.ExtraKeys = append(st.ExtraKeys, k)
		}
	}
	slices.Sort(st.MissingKeys)
	slices.Sort(st.ExtraKeys)
	return st
}

// parseEnvKeys extracts only variable names from dotenv-formatted bytes.
// Parsed values are cleared immediately and never stored or returned.
func parseEnvKeys(data []byte) map[string]bool {
	keys := make(map[string]bool)
	trimmed := bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf})
	if parsed, err := godotenv.UnmarshalBytes(trimmed); err == nil {
		for k := range parsed {
			if isValidEnvKey(k) {
				keys[k] = true
			}
		}
		clear(parsed)
		return keys
	}
	// Fallback line scan if the file contains a syntax error on one line, so
	// other valid variable names are still reported.
	sc := bufio.NewScanner(bytes.NewReader(trimmed))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if rest, ok := strings.CutPrefix(line, "export "); ok {
			line = strings.TrimSpace(rest)
		}
		key, _, hasEq := strings.Cut(line, "=")
		if !hasEq {
			continue
		}
		key = strings.TrimSpace(key)
		if isValidEnvKey(key) {
			keys[key] = true
		}
	}
	return keys
}

func isValidEnvKey(s string) bool {
	if s == "" {
		return false
	}
	for i := range len(s) {
		c := s[i]
		if (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || c == '_' || (i > 0 && c >= '0' && c <= '9') {
			continue
		}
		return false
	}
	return true
}
