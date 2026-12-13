package dbview

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/kevinburke/ssh_config"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

// SSHConfig holds resolved single-hop SSH tunnel settings.
type SSHConfig struct {
	Host       string // alias from ~/.ssh/config or literal hostname
	Port       int
	User       string
	KeyPath    string
	Passphrase string
}

// SSHTunnel wraps a single-hop *ssh.Client to dial a remote database endpoint.
type SSHTunnel struct {
	client    *ssh.Client
	agentConn net.Conn
}

// OpenSSHTunnel establishes a single-hop SSH connection using ~/.ssh/config,
// ssh-agent (when available), identity files, and strict ~/.ssh/known_hosts
// verification (never InsecureIgnoreHostKey).
func OpenSSHTunnel(ctx context.Context, cfg SSHConfig) (*SSHTunnel, error) {
	resolved, err := resolveSSHConfig(cfg)
	if err != nil {
		return nil, err
	}
	if resolved.Host == "" {
		return nil, fmt.Errorf("SSH host is required")
	}
	if resolved.Port <= 0 {
		resolved.Port = 22
	}
	if resolved.User == "" {
		if u := os.Getenv("USER"); u != "" {
			resolved.User = u
		} else if u := os.Getenv("USERNAME"); u != "" {
			resolved.User = u
		}
	}

	hostKeyCB, err := loadKnownHostsCallback()
	if err != nil {
		return nil, err
	}

	var authMethods []ssh.AuthMethod
	var agentConn net.Conn
	if am, conn := sshAgentAuth(); am != nil {
		authMethods = append(authMethods, am)
		agentConn = conn
	}

	keyPaths := candidateSSHKeys(resolved.KeyPath)
	var signers []ssh.Signer
	var keyErr error
	for _, kp := range keyPaths {
		signer, serr := loadSSHSigner(kp, cfg.Passphrase)
		if serr == nil && signer != nil {
			signers = append(signers, signer)
		} else if resolved.KeyPath != "" && serr != nil {
			keyErr = serr
		}
	}
	if len(signers) > 0 {
		authMethods = append(authMethods, ssh.PublicKeys(signers...))
	}
	if len(authMethods) == 0 {
		if agentConn != nil {
			_ = agentConn.Close()
		}
		if keyErr != nil {
			return nil, fmt.Errorf("load SSH key: %w", keyErr)
		}
		return nil, fmt.Errorf("no SSH authentication method available (start ssh-agent or specify an SSH key)")
	}

	sshCfg := &ssh.ClientConfig{
		User:            resolved.User,
		Auth:            authMethods,
		HostKeyCallback: hostKeyCB,
		Timeout:         10 * time.Second,
	}

	addr := net.JoinHostPort(resolved.Host, strconv.Itoa(resolved.Port))
	dialer := net.Dialer{Timeout: 10 * time.Second}
	rawConn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		if agentConn != nil {
			_ = agentConn.Close()
		}
		return nil, fmt.Errorf("dial SSH host %s: %w", addr, err)
	}

	c, chans, reqs, err := ssh.NewClientConn(rawConn, addr, sshCfg)
	if err != nil {
		_ = rawConn.Close()
		if agentConn != nil {
			_ = agentConn.Close()
		}
		return nil, fmt.Errorf("SSH handshake with %s: %w", addr, err)
	}

	return &SSHTunnel{
		client:    ssh.NewClient(c, chans, reqs),
		agentConn: agentConn,
	}, nil
}

// DialContext opens a TCP stream to addr from the remote SSH bastion host.
func (t *SSHTunnel) DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	if t == nil || t.client == nil {
		return nil, fmt.Errorf("SSH tunnel is closed")
	}
	return t.client.DialContext(ctx, network, addr)
}

// Close closes the SSH tunnel and any associated ssh-agent connection.
func (t *SSHTunnel) Close() error {
	if t == nil {
		return nil
	}
	var errs []error
	if t.client != nil {
		errs = append(errs, t.client.Close())
	}
	if t.agentConn != nil {
		errs = append(errs, t.agentConn.Close())
	}
	return errors.Join(errs...)
}

// ListSSHConfigHosts returns non-wildcard Host aliases from ~/.ssh/config for
// quick autocomplete in the New Connection dialog.
func ListSSHConfigHosts() []string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return nil
	}
	f, err := os.Open(filepath.Join(home, ".ssh", "config"))
	if err != nil {
		return nil
	}
	defer func() { _ = f.Close() }()
	cfg, err := ssh_config.Decode(f)
	if err != nil || cfg == nil {
		return nil
	}
	var out []string
	for _, host := range cfg.Hosts {
		for _, pat := range host.Patterns {
			name := strings.TrimSpace(pat.String())
			if name == "" || strings.ContainsAny(name, "*?!") {
				continue
			}
			if !slices.Contains(out, name) {
				out = append(out, name)
			}
		}
	}
	return out
}

func resolveSSHConfig(cfg SSHConfig) (SSHConfig, error) {
	out := cfg
	alias := strings.TrimSpace(cfg.Host)
	if alias == "" {
		return out, nil
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return out, nil
	}
	f, err := os.Open(filepath.Join(home, ".ssh", "config"))
	if err != nil {
		return out, nil
	}
	defer func() { _ = f.Close() }()
	parsed, err := ssh_config.Decode(f)
	if err != nil || parsed == nil {
		return out, nil
	}
	if hn, _ := parsed.Get(alias, "HostName"); hn != "" {
		out.Host = hn
	}
	if out.User == "" {
		if u, _ := parsed.Get(alias, "User"); u != "" {
			out.User = u
		}
	}
	if out.Port == 0 {
		if p, _ := parsed.Get(alias, "Port"); p != "" {
			if num, convErr := strconv.Atoi(p); convErr == nil && num > 0 {
				out.Port = num
			}
		}
	}
	if out.KeyPath == "" {
		if idf, _ := parsed.Get(alias, "IdentityFile"); idf != "" {
			out.KeyPath = expandHomePath(idf, home)
		}
	} else {
		out.KeyPath = expandHomePath(out.KeyPath, home)
	}
	return out, nil
}

func expandHomePath(p, home string) string {
	p = strings.TrimSpace(p)
	if strings.HasPrefix(p, "~/") && home != "" {
		return filepath.Join(home, p[2:])
	}
	return p
}

func candidateSSHKeys(explicit string) []string {
	home, _ := os.UserHomeDir()
	if explicit != "" {
		return []string{expandHomePath(explicit, home)}
	}
	if home == "" {
		return nil
	}
	return []string{
		filepath.Join(home, ".ssh", "id_ed25519"),
		filepath.Join(home, ".ssh", "id_ecdsa"),
		filepath.Join(home, ".ssh", "id_rsa"),
	}
}

func loadSSHSigner(path, passphrase string) (ssh.Signer, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	signer, err := ssh.ParsePrivateKey(data)
	if err == nil {
		return signer, nil
	}
	var passErr *ssh.PassphraseMissingError
	if errors.As(err, &passErr) && passphrase != "" {
		return ssh.ParsePrivateKeyWithPassphrase(data, []byte(passphrase))
	}
	return nil, err
}

func loadKnownHostsCallback() (ssh.HostKeyCallback, error) {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return nil, fmt.Errorf("cannot locate ~/.ssh/known_hosts")
	}
	khPath := filepath.Join(home, ".ssh", "known_hosts")
	if _, err := os.Stat(khPath); err != nil {
		return nil, fmt.Errorf("SSH host key verification requires %s (connect once via ssh to trust the host)", khPath)
	}
	cb, err := knownhosts.New(khPath)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", khPath, err)
	}
	return cb, nil
}
