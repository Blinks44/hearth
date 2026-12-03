package ops

func gitDefaultCredentialHelper() string { return "manager" }

// SSHUsesKeychain reports whether this OS uses macOS Keychain for SSH keys.
func SSHUsesKeychain() bool { return false }

func sshConfigAgentBlock() string { return "" }

// SSHAddArgv returns the ssh-add command for adding keyPath on Windows.
func SSHAddArgv(keyPath string) []string {
	return []string{"ssh-add", keyPath}
}
