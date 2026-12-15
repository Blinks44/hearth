package ops

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// SSHConfigEntry describes one Host stanza to add or update inside Hearth's
// managed `# >>> hearth >>>` block in ~/.ssh/config.
type SSHConfigEntry struct {
	Alias        string
	HostName     string
	Port         int
	User         string
	IdentityFile string
	ProxyJump    string
	ProxyCommand string
}

// PlanSSHConfigUpsert builds a reviewed ops.Plan that adds or updates entry
// inside the `# >>> hearth >>>` / `# <<< hearth <<<` managed block of
// configPath (typically ~/.ssh/config) without touching user lines outside it.
func PlanSSHConfigUpsert(configPath string, entry SSHConfigEntry) (Plan, error) {
	entry.Alias = strings.TrimSpace(entry.Alias)
	if entry.Alias == "" || strings.ContainsAny(entry.Alias, " \t\r\n*?") {
		return Plan{}, fmt.Errorf("invalid SSH Host alias %q", entry.Alias)
	}
	if strings.TrimSpace(configPath) == "" {
		return Plan{}, fmt.Errorf("SSH config path is required")
	}

	raw, err := os.ReadFile(configPath)
	isNew := false
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return Plan{}, fmt.Errorf("read %s: %w", configPath, err)
		}
		isNew = true
	}
	before := string(raw)
	after := upsertSSHConfigBlock(before, entry)

	plan := Plan{
		Title:   fmt.Sprintf("Update SSH config for %s", entry.Alias),
		Why:     fmt.Sprintf("Add or update Host %s inside Hearth's managed block in %s.", entry.Alias, configPath),
		Changes: []string{fmt.Sprintf("ssh %s will use the saved host settings in any terminal.", entry.Alias)},
		Steps: []Step{
			{
				Edit: &FileEdit{
					Path:   configPath,
					Before: before,
					After:  after,
					New:    isNew,
					Mode:   0o600,
				},
			},
		},
		Notes: []Note{
			{
				Title: "Managed block",
				Text:  fmt.Sprintf("Only lines inside %s ... %s in %s are modified; a backup is restored on failure.", BlockStart, BlockEnd, filepath.Base(configPath)),
				Tag:   "backup",
			},
		},
	}
	return plan, nil
}

func upsertSSHConfigBlock(text string, entry SSHConfigEntry) string {
	lines := splitLines(text)
	var existingBody []string
	if start, end := blockLines(lines); start >= 0 {
		existingBody = lines[start+1 : end]
	}

	// Preserve other Host blocks inside Hearth's managed block, replacing only entry.Alias.
	var kept []string
	skip := false
	for _, line := range existingBody {
		trimmed := strings.TrimSpace(line)
		fields := strings.Fields(trimmed)
		if len(fields) >= 2 && strings.EqualFold(fields[0], "Host") {
			skip = fields[1] == entry.Alias
		}
		if !skip {
			kept = append(kept, line)
		}
	}
	for len(kept) > 0 && strings.TrimSpace(kept[len(kept)-1]) == "" {
		kept = kept[:len(kept)-1]
	}
	if len(kept) > 0 {
		kept = append(kept, "")
	}
	kept = append(kept, formatSSHHostStanza(entry)...)
	return Block(text, strings.Join(kept, "\n"))
}

func formatSSHHostStanza(e SSHConfigEntry) []string {
	stanza := []string{"Host " + e.Alias}
	if h := strings.TrimSpace(e.HostName); h != "" {
		stanza = append(stanza, "  HostName "+h)
	}
	if u := strings.TrimSpace(e.User); u != "" {
		stanza = append(stanza, "  User "+u)
	}
	if e.Port > 0 && e.Port != 22 {
		stanza = append(stanza, "  Port "+strconv.Itoa(e.Port))
	}
	if k := strings.TrimSpace(e.IdentityFile); k != "" {
		stanza = append(stanza, "  IdentityFile "+k)
	}
	if pj := strings.TrimSpace(e.ProxyJump); pj != "" {
		stanza = append(stanza, "  ProxyJump "+pj)
	}
	if pc := strings.TrimSpace(e.ProxyCommand); pc != "" {
		stanza = append(stanza, "  ProxyCommand "+pc)
	}
	return stanza
}

// PlanServerSystemd builds a reviewed ops.Plan for a remote systemd mutation
// (restart, start, stop) displaying the exact host, environment, and command.
func PlanServerSystemd(
	serverName, targetAddr, envTag, unit, action string,
	isProd bool,
	execFn func(ctx context.Context, logf func(string, ...any)) error,
) (Plan, error) {
	unit = strings.TrimSpace(unit)
	if unit == "" {
		return Plan{}, fmt.Errorf("systemd unit name is required")
	}
	switch action {
	case "restart", "start", "stop":
	default:
		return Plan{}, fmt.Errorf("unsupported systemd action %q", action)
	}
	plan := Plan{
		Title:   fmt.Sprintf("systemctl %s %s on %s", action, unit, serverName),
		Why:     fmt.Sprintf("Run systemctl %s %s over SSH on %s (%s).", action, unit, serverName, targetAddr),
		Changes: []string{fmt.Sprintf("Service %s will be %sed on %s.", unit, action, serverName)},
		Steps: []Step{
			{
				Runs:   []string{"ssh", targetAddr, "systemctl", action, unit},
				Note:   fmt.Sprintf("Remote host: %s (%s)", serverName, envTag),
				Action: execFn,
			},
		},
	}
	if isProd {
		plan.Notes = append(plan.Notes, Note{
			Title: "Production server",
			Text:  fmt.Sprintf("Production server (%s): this action directly affects %s on %s.", serverName, unit, targetAddr),
			Tag:   "Prod",
		})
	}
	return plan, nil
}
