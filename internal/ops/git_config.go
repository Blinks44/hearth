package ops

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/locales"
)

type gitConfigKV struct {
	Section string
	Key     string
	Value   string
}

// GitDefaultCredentialHelper returns the platform default Git credential helper.
func GitDefaultCredentialHelper() string {
	return gitDefaultCredentialHelper()
}

// GitProfilePlan returns a reviewed plan that updates global user.name and
// user.email in configFile with a full file diff and backup.
func GitProfilePlan(configFile, name, email string, detect Detect) (Plan, error) {
	if strings.TrimSpace(configFile) == "" {
		return Plan{}, errors.New("global git config path is unavailable")
	}
	name = strings.TrimSpace(name)
	email = strings.TrimSpace(email)
	if name == "" || email == "" {
		return Plan{}, errors.New(locales.GitProfileValidationEmpty())
	}
	if hasControlChars(name) || hasControlChars(email) {
		return Plan{}, errors.New("profile values must not contain control characters")
	}
	edit, err := gitConfigFileEdit(configFile, []gitConfigKV{
		{Section: "user", Key: "name", Value: name},
		{Section: "user", Key: "email", Value: email},
	})
	if err != nil {
		return Plan{}, err
	}
	p := Plan{
		Title:   locales.GitProfilePlanTitle(),
		Why:     locales.GitProfilePlanWhy(),
		Changes: []string{locales.GitProfilePlanChange(name, email)},
		Steps:   []Step{{Edit: edit}},
	}
	if detect != nil {
		p.Verify = func(ctx context.Context) (string, error) {
			st, err := detect(ctx)
			if err != nil {
				return "", err
			}
			if st.Git == nil || gitSettingValue(st.Git, "user.name") != name || gitSettingValue(st.Git, "user.email") != email {
				return "", errors.New("global git profile did not update")
			}
			return locales.GitProfilePlanChange(name, email), nil
		}
	}
	return p, nil
}

// GitSetupCredentialHelperPlan returns a reviewed plan configuring the
// platform default credential.helper in global ~/.gitconfig when none is set.
func GitSetupCredentialHelperPlan(configFile string, detect Detect) (Plan, bool, error) {
	helper := gitDefaultCredentialHelper()
	if helper == "" {
		return Plan{}, false, nil
	}
	if strings.TrimSpace(configFile) == "" {
		return Plan{}, false, errors.New("global git config path is unavailable")
	}
	edit, err := gitConfigFileEdit(configFile, []gitConfigKV{
		{Section: "credential", Key: "helper", Value: helper},
	})
	if err != nil {
		return Plan{}, false, err
	}
	p := Plan{
		Title:   locales.GitCredSetupTitle(helper),
		Why:     locales.GitCredSetupWhy(helper),
		Changes: []string{locales.GitCredSetupChange(helper)},
		Steps:   []Step{{Edit: edit}},
	}
	if detect != nil {
		p.Verify = func(ctx context.Context) (string, error) {
			st, err := detect(ctx)
			if err != nil {
				return "", err
			}
			if st.Git == nil || !slices.Contains(st.Git.Helpers, helper) {
				return "", fmt.Errorf("git credential.helper %s is not active", helper)
			}
			return locales.GitCredSetupChange(helper), nil
		}
	}
	return p, true, nil
}

// GitSSHSigningPlan returns a reviewed plan that configures Git to sign
// commits using the given SSH public key (.pub) via gpg.format = ssh.
func GitSSHSigningPlan(configFile, pubKeyPath string, detect Detect) (Plan, error) {
	if strings.TrimSpace(configFile) == "" {
		return Plan{}, errors.New("global git config path is unavailable")
	}
	pubKeyPath = strings.TrimSpace(pubKeyPath)
	if pubKeyPath == "" || hasControlChars(pubKeyPath) || !strings.HasSuffix(pubKeyPath, ".pub") {
		return Plan{}, errors.New("signing key must be a .pub public key path")
	}
	edit, err := gitConfigFileEdit(configFile, sshSigningConfigUpdates(pubKeyPath))
	if err != nil {
		return Plan{}, err
	}
	p := Plan{
		Title:   locales.GitSigningPlanTitle(),
		Why:     locales.GitSigningPlanWhy(),
		Changes: []string{locales.GitSigningPlanChange(pubKeyPath)},
		Steps:   []Step{{Edit: edit}},
		Notes: []Note{{
			Title: locales.GitSigningPlanNoteTitle(),
			Text:  locales.GitSigningPlanNoteBody(),
		}},
	}
	if detect != nil {
		p.Verify = func(ctx context.Context) (string, error) {
			st, err := detect(ctx)
			if err != nil {
				return "", err
			}
			if st.Git == nil ||
				!strings.EqualFold(gitSettingValue(st.Git, "gpg.format"), "ssh") ||
				!strings.EqualFold(gitSettingValue(st.Git, "commit.gpgsign"), "true") ||
				gitSettingValue(st.Git, "user.signingkey") == "" {
				return "", errors.New("git SSH commit signing is not active")
			}
			return locales.GitSigningPlanChange(pubKeyPath), nil
		}
	}
	return p, nil
}

func sshSigningConfigUpdates(pubKeyPath string) []gitConfigKV {
	return []gitConfigKV{
		{Section: "gpg", Key: "format", Value: "ssh"},
		{Section: "user", Key: "signingkey", Value: pubKeyPath},
		{Section: "commit", Key: "gpgSign", Value: "true"},
	}
}

func gitConfigFileEdit(configFile string, updates []gitConfigKV) (*FileEdit, error) {
	before, missing, err := readOptionalText(configFile)
	if err != nil {
		return nil, err
	}
	after := setGitConfigValues(before, updates)
	return &FileEdit{
		Path:   configFile,
		Before: before,
		After:  after,
		New:    missing,
	}, nil
}

func readOptionalText(path string) (text string, missing bool, err error) {
	data, err := os.ReadFile(realFile(path))
	if errors.Is(err, os.ErrNotExist) {
		return "", true, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("read %s: %w", path, err)
	}
	return string(data), false, nil
}

func gitSettingValue(g *inventory.GitState, name string) string {
	if g == nil {
		return ""
	}
	for _, s := range g.Config {
		if strings.EqualFold(s.Name, name) {
			return s.Value
		}
	}
	return ""
}

// setGitConfigValues updates or appends INI key/value pairs inside simple
// [section] blocks while preserving unrelated sections, comments, and layout.
func setGitConfigValues(before string, updates []gitConfigKV) string {
	eol := "\n"
	if strings.Contains(before, "\r\n") {
		eol = "\r\n"
	}
	norm := strings.ReplaceAll(before, "\r\n", "\n")
	lines := splitLines(norm)
	for _, kv := range updates {
		lines = applyGitConfigKV(lines, kv)
	}
	if len(lines) == 0 {
		return ""
	}
	return strings.Join(lines, eol) + eol
}

func applyGitConfigKV(lines []string, kv gitConfigKV) []string {
	wantSec := strings.ToLower(kv.Section)
	wantKey := strings.ToLower(kv.Key)
	formattedVal := formatGitConfigValue(kv.Value)

	secStart := -1
	secEnd := len(lines)
	indent := "\t"

	for i, line := range lines {
		sec, isHeader := parseSimpleGitSection(line)
		if isHeader {
			if secStart >= 0 {
				secEnd = i
				break
			}
			if sec == wantSec {
				secStart = i
			}
			continue
		}
		if secStart < 0 {
			continue
		}
		key, lineIndent, ok := parseGitConfigKey(line)
		if !ok {
			continue
		}
		if lineIndent != "" {
			indent = lineIndent
		}
		if key == wantKey {
			out := slices.Clone(lines)
			out[i] = lineIndent + kv.Key + " = " + formattedVal
			return out
		}
	}

	if secStart >= 0 {
		insertAt := secEnd
		for insertAt > secStart+1 && strings.TrimSpace(lines[insertAt-1]) == "" {
			insertAt--
		}
		out := make([]string, 0, len(lines)+1)
		out = append(out, lines[:insertAt]...)
		out = append(out, indent+kv.Key+" = "+formattedVal)
		out = append(out, lines[insertAt:]...)
		return out
	}

	out := slices.Clone(lines)
	if len(out) > 0 && strings.TrimSpace(out[len(out)-1]) != "" {
		out = append(out, "")
	}
	out = append(out, "["+kv.Section+"]", "\t"+kv.Key+" = "+formattedVal)
	return out
}

func parseSimpleGitSection(line string) (string, bool) {
	trimmed := strings.TrimSpace(line)
	if !strings.HasPrefix(trimmed, "[") {
		return "", false
	}
	closeIdx := strings.IndexByte(trimmed, ']')
	if closeIdx < 2 {
		return "", false
	}
	rest := strings.TrimSpace(trimmed[closeIdx+1:])
	if rest != "" && !strings.HasPrefix(rest, "#") && !strings.HasPrefix(rest, ";") {
		return "", false
	}
	header := strings.TrimSpace(trimmed[1:closeIdx])
	// Ignore [section "subsection"] headers when targeting top-level sections.
	if strings.ContainsAny(header, " \t\"") {
		return "", true
	}
	return strings.ToLower(header), true
}

func parseGitConfigKey(line string) (key, indent string, ok bool) {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" || strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, ";") || strings.HasPrefix(trimmed, "[") {
		return "", "", false
	}
	left, _, ok := strings.Cut(line, "=")
	if !ok {
		return "", "", false
	}
	trimmedLeft := strings.TrimLeft(left, " \t")
	indent = left[:len(left)-len(trimmedLeft)]
	name := strings.TrimSpace(trimmedLeft)
	if name == "" {
		return "", "", false
	}
	return strings.ToLower(name), indent, true
}

func formatGitConfigValue(v string) string {
	needsQuotes := strings.HasPrefix(v, " ") || strings.HasSuffix(v, " ") ||
		strings.HasPrefix(v, "\t") || strings.HasSuffix(v, "\t") ||
		strings.ContainsAny(v, `"#;\`)
	if !needsQuotes {
		return v
	}
	repl := strings.NewReplacer(`\`, `\\`, `"`, `\"`)
	return `"` + repl.Replace(v) + `"`
}

func sshDirPath(home string) string {
	return filepath.Join(home, ".ssh")
}
