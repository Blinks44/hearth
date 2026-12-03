package ops

func gitDefaultCredentialHelper() string { return "osxkeychain" }

// SSHUsesKeychain reports whether this OS stores SSH key passphrases in a
// native keychain integrated with ssh-add and ~/.ssh/config.
func SSHUsesKeychain() bool { return true }

// sshConfigAgentBlock returns the managed ~/.ssh/config lines that keep SSH
// keys loaded in ssh-agent and macOS Keychain across restarts.
func sshConfigAgentBlock() string {
	return "Host *\n  AddKeysToAgent yes\n  UseKeychain yes"
}

// SSHAddArgv returns the ssh-add command for adding keyPath on macOS.
func SSHAddArgv(keyPath string) []string {
	return []string{"ssh-add", "--apple-use-keychain", keyPath}
}
