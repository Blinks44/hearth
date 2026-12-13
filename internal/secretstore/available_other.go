//go:build !linux

package secretstore

// osKeychainPresent reports that macOS Keychain and Windows Credential Manager
// are always available for desktop sessions without a blocking probe.
func osKeychainPresent() bool {
	return true
}
