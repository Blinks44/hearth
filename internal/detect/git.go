package detect

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/rsa"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/kevinburke/ssh_config"
	"go.yaml.in/yaml/v3"
	"golang.org/x/crypto/ssh"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/sources"
	"github.com/Blinks44/hearth/internal/sysenv"
)

// SSHCheckTimeout bounds an on-demand `ssh -T` connectivity check.
const SSHCheckTimeout = 10 * time.Second

// SSHHostCheck is the result of an on-demand `ssh -T` probe for one host alias.
type SSHHostCheck struct {
	Alias   string
	OK      bool
	User    string
	Message string
	Err     string
}

// gitSettings are the global settings the Git page shows. Others may hold
// tokens, as url.<base>.insteadOf or http.extraHeader, and are not read.
var gitSettings = []string{
	"user.name",
	"user.email",
	"init.defaultbranch",
	"core.editor",
	"core.autocrlf",
	"pull.rebase",
	"commit.gpgsign",
	"gpg.format",
	"user.signingkey",
	"gpg.ssh.allowedsignersfile",
}

var (
	gitVersion     = regexp.MustCompile(`\d+\.\d+(\.\d+)?`)
	githubAuthRe   = regexp.MustCompile(`(?i)\bHi\s+(?:there,\s+)?([^\s!]+)!.*successfully authenticated`)
	gitlabAuthRe   = regexp.MustCompile(`(?i)Welcome to GitLab,\s*@?([^\s!]+)!`)
	bitbucketAuthR = regexp.MustCompile(`(?i)logged in as\s+([^\s.]+)`)
)

// Git finds Git's copies, the user's global settings and credential
// helpers, GitHub CLI and the hosts it is signed in to, ~/.ssh/config hosts,
// and the SSH keys by their public halves.
func Git(ctx context.Context, r run.Runner, term, gui sysenv.Env) (inventory.ToolState, error) {
	f := newFinder("git", term)
	f.lookPath(gitExe, term, gui)
	st := inventory.ToolState{Tool: "git", Installations: f.ins}
	for i := range st.Installations {
		in := &st.Installations[i]
		if gitStub(in.Path) {
			in.Stub = true
			continue
		}
		// git version 2.39.5 (Apple Git-154); git version 2.47.1.windows.1
		in.Version = gitVersion.FindString(versionOf(ctx, r, term, in.Path))
	}
	home := sources.ManagerDirs(term).Home
	g := &inventory.GitState{}
	st.Git = g
	if home != "" {
		g.ConfigFile = filepath.Join(home, ".gitconfig")
		if xdg := filepath.Join(or(term.Get("XDG_CONFIG_HOME"), filepath.Join(home, ".config")), "git", "config"); !exists(g.ConfigFile) && exists(xdg) {
			g.ConfigFile = xdg
		}
		g.ConfigMissing = !exists(g.ConfigFile)
		g.SSHConfigFile = filepath.Join(home, ".ssh", "config")
		g.SSHConfigMissing = !exists(g.SSHConfigFile)
	}
	if active := inventory.TerminalCopy(st.Installations); active >= 0 {
		git := st.Installations[active].Path
		// The global settings as git reads them, includes and all.
		res, err := r.Run(ctx, run.Cmd{Args: []string{git, "config", "--global", "--list"}, Env: term})
		switch {
		case err != nil:
			g.Err = err.Error()
		case res.ExitCode == 0:
			g.Config = gitConfig(string(res.Stdout))
		}
		// The helpers of every level: macOS's Git sets osxkeychain in its
		// own config, Git for Windows the Credential Manager in the
		// system's. Exit 1 means none.
		if res, err := r.Run(ctx, run.Cmd{Args: []string{git, "config", "--get-all", "credential.helper"}, Env: term}); err == nil && res.ExitCode == 0 {
			g.Helpers = gitHelpers(string(res.Stdout))
		}
	}
	g.GitHub = gitHub(ctx, r, term, gui, home)
	g.GitLab = gitLab(ctx, r, term, gui, home)
	var keyHosts map[string][]string
	if g.SSHConfigFile != "" && !g.SSHConfigMissing {
		g.Hosts, keyHosts = parseSSHConfig(g.SSHConfigFile, home)
	}
	g.Keys = sshKeys(ctx, r, term, home, keyHosts)
	return st, ctx.Err()
}

// CheckSSHHost runs an explicit, non-interactive `ssh -T` check for alias.
// It never weakens host-key verification and never prompts for passphrases.
func CheckSSHHost(ctx context.Context, r run.Runner, alias string, env sysenv.Env) SSHHostCheck {
	alias = strings.TrimSpace(alias)
	if alias == "" || strings.HasPrefix(alias, "-") || strings.ContainsFunc(alias, func(r rune) bool {
		return r <= 0x20 || r == 0x7f
	}) {
		return SSHHostCheck{Alias: alias, Err: "invalid SSH host alias"}
	}
	if r == nil {
		return SSHHostCheck{Alias: alias, Err: "runner unavailable"}
	}
	res, err := r.Run(ctx, run.Cmd{
		Args:    []string{"ssh", "-T", "-o", "BatchMode=yes", "-o", "ConnectTimeout=5", "--", alias},
		Env:     env,
		Timeout: SSHCheckTimeout,
	})
	if err != nil {
		return SSHHostCheck{Alias: alias, Err: err.Error()}
	}
	return parseSSHCheckOutput(alias, res.ExitCode, string(res.Stdout), string(res.Stderr))
}

func parseSSHCheckOutput(alias string, exitCode int, stdout, stderr string) SSHHostCheck {
	combined := strings.TrimSpace(strings.Join([]string{strings.TrimSpace(stdout), strings.TrimSpace(stderr)}, "\n"))
	out := SSHHostCheck{Alias: alias}
	if m := githubAuthRe.FindStringSubmatch(combined); len(m) == 2 {
		out.OK = true
		out.User = m[1]
		return out
	}
	if m := gitlabAuthRe.FindStringSubmatch(combined); len(m) == 2 {
		out.OK = true
		out.User = m[1]
		return out
	}
	if m := bitbucketAuthR.FindStringSubmatch(combined); len(m) == 2 {
		out.OK = true
		out.User = m[1]
		return out
	}
	lower := strings.ToLower(combined)
	if strings.Contains(lower, "successfully authenticated") || strings.Contains(lower, "authenticated via ssh key") {
		out.OK = true
		return out
	}
	if exitCode == 0 {
		out.OK = true
		out.Message = firstNonEmptyLine(combined)
		return out
	}
	if msg := firstSSHDiagnosticLine(combined); msg != "" {
		out.Err = msg
	} else {
		out.Err = "SSH connection failed"
	}
	return out
}

func firstNonEmptyLine(s string) string {
	for line := range strings.Lines(s) {
		if t := strings.TrimSpace(line); t != "" {
			return t
		}
	}
	return ""
}

func firstSSHDiagnosticLine(s string) string {
	fallback := ""
	for line := range strings.Lines(s) {
		t := strings.TrimSpace(line)
		if t == "" {
			continue
		}
		if fallback == "" {
			fallback = t
		}
		if strings.HasPrefix(t, "Warning:") {
			continue
		}
		return t
	}
	return fallback
}

// gitConfig picks the shown settings out of git config --list's lines of
// name=value; a later file's value wins, as git reads them.
func gitConfig(out string) []inventory.Setting {
	var settings []inventory.Setting
	for line := range strings.Lines(out) {
		name, value, _ := strings.Cut(strings.TrimRight(line, "\r\n"), "=")
		name = strings.ToLower(name)
		if !slices.Contains(gitSettings, name) {
			continue
		}
		if i := slices.IndexFunc(settings, func(s inventory.Setting) bool { return s.Name == name }); i >= 0 {
			settings[i].Value = value
		} else {
			settings = append(settings, inventory.Setting{Name: name, Value: value})
		}
	}
	return settings
}

// gitHelpers are the credential helpers' names, one per line of git
// config --get-all: a helper may be a command with arguments, and an empty
// one resets the list before it.
func gitHelpers(out string) []string {
	var helpers []string
	for line := range strings.Lines(out) {
		f := strings.Fields(line)
		if len(f) == 0 {
			helpers = nil
			continue
		}
		name := strings.TrimSuffix(strings.TrimPrefix(filepath.Base(strings.Trim(f[0], `"'`)), "git-credential-"), ".exe")
		if !slices.Contains(helpers, name) {
			helpers = append(helpers, name)
		}
	}
	return helpers
}

// gitHub finds gh in the terminal and the hosts in its hosts.yml, with
// their accounts; the tokens there are never kept.
func gitHub(ctx context.Context, r run.Runner, term, gui sysenv.Env, home string) *inventory.GitHubCLI {
	f := newFinder("gh", term)
	f.lookPath(ghExe, term, gui)
	active := inventory.TerminalCopy(f.ins)
	if active < 0 {
		return nil
	}
	gh := &inventory.GitHubCLI{Path: f.ins[active].Path}
	// gh version 2.63.2 (2024-12-05)
	gh.Version = gitVersion.FindString(versionOf(ctx, r, term, gh.Path))
	var hosts map[string]struct {
		User string `yaml:"user"`
	}
	if data, err := os.ReadFile(filepath.Join(ghConfigDir(term, home), "hosts.yml")); err == nil && yaml.Unmarshal(data, &hosts) == nil {
		for host, h := range hosts {
			gh.Hosts = append(gh.Hosts, inventory.GitHubHost{Host: host, User: h.User})
		}
		slices.SortFunc(gh.Hosts, func(a, b inventory.GitHubHost) int { return strings.Compare(a.Host, b.Host) })
	}
	return gh
}

// gitLab finds glab in the terminal and the hosts in its config.yml, with
// their accounts; the tokens there are never kept.
func gitLab(ctx context.Context, r run.Runner, term, gui sysenv.Env, home string) *inventory.GitLabCLI {
	f := newFinder("glab", term)
	f.lookPath(glabExe, term, gui)
	active := inventory.TerminalCopy(f.ins)
	if active < 0 {
		return nil
	}
	gl := &inventory.GitLabCLI{Path: f.ins[active].Path}
	// glab version 1.53.0 (2025-01-15)
	gl.Version = gitVersion.FindString(versionOf(ctx, r, term, gl.Path))
	var cfg struct {
		Hosts map[string]struct {
			User               string `yaml:"user"`
			Token              string `yaml:"token"`
			OAuth2RefreshToken string `yaml:"oauth2_refresh_token"`
		} `yaml:"hosts"`
	}
	for _, dir := range glabConfigDirs(term, home) {
		data, err := os.ReadFile(filepath.Join(dir, "config.yml"))
		if err != nil || yaml.Unmarshal(data, &cfg) != nil {
			continue
		}
		for host, h := range cfg.Hosts {
			host = strings.TrimSpace(host)
			if host == "" {
				continue
			}
			// Skip unauthenticated placeholder entries (glab writes default gitlab.com with empty user/token).
			if strings.TrimSpace(h.User) == "" && strings.TrimSpace(h.Token) == "" && strings.TrimSpace(h.OAuth2RefreshToken) == "" {
				continue
			}
			gl.Hosts = append(gl.Hosts, inventory.GitLabHost{Host: host, User: strings.TrimSpace(h.User)})
		}
		slices.SortFunc(gl.Hosts, func(a, b inventory.GitLabHost) int { return strings.Compare(a.Host, b.Host) })
		break
	}
	return gl
}

// sshKeys are the key pairs in ~/.ssh by their .pub files, the hosts
// ~/.ssh/config gives each to, and whether ssh-agent holds it.
func sshKeys(ctx context.Context, r run.Runner, env sysenv.Env, home string, hosts map[string][]string) []inventory.SSHKey {
	if home == "" {
		return nil
	}
	dir := filepath.Join(home, ".ssh")
	pubs, _ := filepath.Glob(filepath.Join(dir, "*.pub"))
	if len(pubs) == 0 {
		return nil
	}
	agent := map[string]bool{}
	if env.Get("SSH_AUTH_SOCK") != "" {
		// ssh-add -l lists fingerprints only: 256 SHA256:... comment (ED25519)
		if res, err := r.Run(ctx, run.Cmd{Args: []string{"ssh-add", "-l"}, Env: env}); err == nil && res.ExitCode == 0 {
			for line := range strings.Lines(string(res.Stdout)) {
				if f := strings.Fields(line); len(f) >= 2 {
					agent[f[1]] = true
				}
			}
		}
	}
	var out []inventory.SSHKey
	for _, pubPath := range pubs {
		raw := strings.TrimSpace(readFile(pubPath))
		if raw == "" {
			continue
		}
		key, _, _, _, err := ssh.ParseAuthorizedKey([]byte(raw))
		if err != nil {
			continue
		}
		name := strings.TrimSuffix(filepath.Base(pubPath), ".pub")
		k := inventory.SSHKey{Name: name, Hosts: hosts[filepath.Join(dir, name)], PublicKey: raw}
		k.Type, k.Bits = sshKeyType(key)
		k.InAgent = agent[ssh.FingerprintSHA256(key)]
		out = append(out, k)
	}
	return out
}

// sshKeyType names a key's type as ssh-keygen -l does, along with bit length
// for RSA and ECDSA keys.
func sshKeyType(key ssh.PublicKey) (string, int) {
	if cert, ok := key.(*ssh.Certificate); ok && cert.Key != nil {
		key = cert.Key
	}
	kind := key.Type()
	var bits int
	if cpk, ok := key.(ssh.CryptoPublicKey); ok {
		switch pub := cpk.CryptoPublicKey().(type) {
		case *rsa.PublicKey:
			bits = pub.N.BitLen()
		case *ecdsa.PublicKey:
			bits = pub.Curve.Params().BitSize
		}
	}
	switch kind {
	case ssh.KeyAlgoED25519:
		return "ED25519", 0
	case ssh.KeyAlgoRSA:
		return "RSA", bits
	case ssh.KeyAlgoSKED25519:
		return "ED25519-SK", 0
	}
	if strings.HasPrefix(kind, "ecdsa-") || strings.HasPrefix(kind, "sk-ecdsa-") {
		return "ECDSA", bits
	}
	return strings.ToUpper(strings.TrimPrefix(kind, "ssh-")), bits
}

// parseSSHConfig parses ~/.ssh/config (and recursively resolves Include globs
// relative to home/.ssh up to depth 5) using kevinburke/ssh_config.
// It returns concrete Host entries in declaration order and a map from
// cleaned IdentityFile paths to the explicit non-wildcard Host aliases
// referencing them.
func parseSSHConfig(configPath, home string) ([]inventory.SSHHost, map[string][]string) {
	keyHosts := map[string][]string{}
	cfgs := decodeSSHConfigs(configPath, home, 0, map[string]bool{})
	if len(cfgs) == 0 {
		return nil, keyHosts
	}
	var aliases []string
	seenAlias := map[string]bool{}
	for _, cfg := range cfgs {
		for _, host := range cfg.Hosts {
			var concrete []string
			for _, pat := range host.Patterns {
				alias := strings.TrimSpace(pat.String())
				if alias == "" || strings.HasPrefix(alias, "!") || strings.ContainsAny(alias, "*?") {
					continue
				}
				concrete = append(concrete, alias)
				if !seenAlias[alias] {
					seenAlias[alias] = true
					aliases = append(aliases, alias)
				}
			}
			if len(concrete) == 0 {
				continue
			}
			for _, node := range host.Nodes {
				kv, ok := node.(*ssh_config.KV)
				if !ok || !strings.EqualFold(kv.Key, "IdentityFile") {
					continue
				}
				p := expandSSHPath(kv.Value, home)
				if p == "" {
					continue
				}
				for _, alias := range concrete {
					if !slices.Contains(keyHosts[p], alias) {
						keyHosts[p] = append(keyHosts[p], alias)
					}
				}
			}
		}
	}
	hosts := make([]inventory.SSHHost, 0, len(aliases))
	for _, alias := range aliases {
		h := inventory.SSHHost{Alias: alias}
		for _, cfg := range cfgs {
			if h.HostName == "" {
				if v, _ := cfg.Get(alias, "HostName"); v != "" {
					h.HostName = strings.Trim(v, `"`)
				}
			}
			if h.User == "" {
				if v, _ := cfg.Get(alias, "User"); v != "" {
					h.User = strings.Trim(v, `"`)
				}
			}
			if h.Port == "" {
				if v, _ := cfg.Get(alias, "Port"); v != "" {
					h.Port = strings.Trim(v, `"`)
				}
			}
			if !h.IdentitiesOnly {
				if v, _ := cfg.Get(alias, "IdentitiesOnly"); strings.EqualFold(strings.Trim(v, `"`), "yes") {
					h.IdentitiesOnly = true
				}
			}
			if h.IdentityFile == "" {
				if ids, _ := cfg.GetAll(alias, "IdentityFile"); len(ids) > 0 {
					for _, raw := range ids {
						if p := expandSSHPath(raw, home); p != "" {
							h.IdentityFile = p
							break
						}
					}
				}
			}
		}
		hosts = append(hosts, h)
	}
	return hosts, keyHosts
}

func decodeSSHConfigs(path, home string, depth int, visited map[string]bool) []*ssh_config.Config {
	if depth > 5 {
		return nil
	}
	clean := filepath.Clean(path)
	if visited[clean] {
		return nil
	}
	visited[clean] = true
	data, err := os.ReadFile(clean)
	if err != nil {
		return nil
	}
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	data = bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n"))
	cfg, err := ssh_config.DecodeBytes(data)
	if err != nil || cfg == nil {
		return nil
	}
	out := []*ssh_config.Config{cfg}
	// Resolve Include directives relative to home/.ssh so tests and custom HOME
	// directories work reliably alongside the library's own Include handling.
	for _, host := range cfg.Hosts {
		for _, node := range host.Nodes {
			inc, ok := node.(*ssh_config.Include)
			if !ok {
				continue
			}
			line := strings.TrimSpace(inc.String())
			fields := strings.Fields(line)
			if len(fields) < 2 || !strings.EqualFold(fields[0], "include") {
				continue
			}
			for _, pat := range fields[1:] {
				pat = strings.Trim(pat, `"`)
				if strings.HasPrefix(pat, "#") {
					break
				}
				glob := resolveSSHIncludePattern(pat, home)
				if glob == "" {
					continue
				}
				matches, err := filepath.Glob(glob)
				if err != nil {
					continue
				}
				slices.Sort(matches)
				for _, m := range matches {
					out = append(out, decodeSSHConfigs(m, home, depth+1, visited)...)
				}
			}
		}
	}
	return out
}

func resolveSSHIncludePattern(pat, home string) string {
	if pat == "" {
		return ""
	}
	if filepath.IsAbs(pat) {
		return pat
	}
	if rest, ok := strings.CutPrefix(pat, "~/"); ok {
		if home == "" {
			return ""
		}
		return filepath.Join(home, rest)
	}
	if home == "" {
		return ""
	}
	return filepath.Join(home, ".ssh", pat)
}

func expandSSHPath(raw, home string) string {
	path := strings.TrimSpace(strings.Trim(raw, `"`))
	if path == "" {
		return ""
	}
	if rest, ok := strings.CutPrefix(path, "~/"); ok && home != "" {
		path = filepath.Join(home, rest)
	}
	return filepath.Clean(path)
}

func or(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
