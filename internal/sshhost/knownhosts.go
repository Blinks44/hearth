package sshhost

import (
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

// StrictHostKeyCallback verifies host keys strictly against knownHostsPath
// (defaulting to ~/.ssh/known_hosts). It never silently accepts unknown keys:
// unknown hosts return *UnknownHostKeyError (with SHA-256 fingerprint for user
// confirmation) and changed keys return *HostKeyMismatchError.
func StrictHostKeyCallback(knownHostsPath string, onVerified func(fingerprint string)) ssh.HostKeyCallback {
	if knownHostsPath == "" {
		knownHostsPath = DefaultKnownHostsPath()
	}
	return func(hostname string, remote net.Addr, key ssh.PublicKey) error {
		fp := ssh.FingerprintSHA256(key)
		normHost := knownhosts.Normalize(hostname)
		line := knownhosts.Line([]string{normHost}, key)

		if knownHostsPath == "" {
			return &UnknownHostKeyError{
				Hostname:      normHost,
				RemoteAddr:    remote,
				KeyType:       key.Type(),
				Fingerprint:   fp,
				PublicKey:     key,
				AuthorizedKey: line,
			}
		}
		if _, err := os.Stat(knownHostsPath); errors.Is(err, os.ErrNotExist) {
			return &UnknownHostKeyError{
				Hostname:      normHost,
				RemoteAddr:    remote,
				KeyType:       key.Type(),
				Fingerprint:   fp,
				PublicKey:     key,
				KnownHosts:    knownHostsPath,
				AuthorizedKey: line,
			}
		}
		cb, err := knownhosts.New(knownHostsPath)
		if err != nil {
			return fmt.Errorf("read known_hosts %s: %w", knownHostsPath, err)
		}
		err = cb(hostname, remote, key)
		if err == nil {
			if onVerified != nil {
				onVerified(fp)
			}
			return nil
		}
		if keyErr, ok := errors.AsType[*knownhosts.KeyError](err); ok {
			if len(keyErr.Want) == 0 {
				return &UnknownHostKeyError{
					Hostname:      normHost,
					RemoteAddr:    remote,
					KeyType:       key.Type(),
					Fingerprint:   fp,
					PublicKey:     key,
					KnownHosts:    knownHostsPath,
					AuthorizedKey: line,
				}
			}
			return &HostKeyMismatchError{
				Hostname:    normHost,
				KeyType:     key.Type(),
				Fingerprint: fp,
				KnownHosts:  knownHostsPath,
			}
		}
		return err
	}
}

// TrustHostKey appends an explicitly user-confirmed host key line to
// knownHostsPath (creating ~/.ssh with 0700 and the file with 0600 if needed).
func TrustHostKey(knownHostsPath, authorizedLine string) error {
	if knownHostsPath == "" {
		knownHostsPath = DefaultKnownHostsPath()
	}
	if knownHostsPath == "" {
		return fmt.Errorf("cannot resolve ~/.ssh/known_hosts path")
	}
	authorizedLine = strings.TrimSpace(authorizedLine)
	if authorizedLine == "" {
		return fmt.Errorf("empty host key line")
	}
	dir := filepath.Dir(knownHostsPath)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create %s: %w", dir, err)
	}
	existing, err := os.ReadFile(knownHostsPath)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("read %s: %w", knownHostsPath, err)
	}
	for l := range strings.SplitSeq(string(existing), "\n") {
		if strings.TrimSpace(l) == authorizedLine {
			return nil
		}
	}
	f, err := os.OpenFile(knownHostsPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return fmt.Errorf("open %s: %w", knownHostsPath, err)
	}
	defer func() { _ = f.Close() }()
	prefix := ""
	if len(existing) > 0 && existing[len(existing)-1] != '\n' {
		prefix = "\n"
	}
	if _, err := f.WriteString(prefix + authorizedLine + "\n"); err != nil {
		return fmt.Errorf("write %s: %w", knownHostsPath, err)
	}
	return nil
}
