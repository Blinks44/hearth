package ops

import (
	"os"
	"os/exec"
)

func gitDefaultCredentialHelper() string {
	for _, p := range []string{
		"/usr/lib/git-core/git-credential-libsecret",
		"/usr/libexec/git-core/git-credential-libsecret",
		"/usr/share/doc/git/contrib/credential/libsecret/git-credential-libsecret",
	} {
		if info, err := os.Stat(p); err == nil && !info.IsDir() {
			return "libsecret"
		}
	}
	if _, err := exec.LookPath("git-credential-libsecret"); err == nil {
		return "libsecret"
	}
	return "cache"
}

// SSHUsesKeychain reports whether this OS uses macOS Keychain for SSH keys.
func SSHUsesKeychain() bool { return false }

func sshConfigAgentBlock() string { return "" }

// SSHAddArgv returns the ssh-add command for adding keyPath on Linux.
func SSHAddArgv(keyPath string) []string {
	return []string{"ssh-add", keyPath}
}
