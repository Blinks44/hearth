//go:build linux

package secretstore

import (
	"fmt"
	"os"
)

// osKeychainPresent checks whether a desktop D-Bus session bus is reachable
// without calling Secret Service Get/Set, which would wake up a locked GNOME
// Keyring prompt on the UI thread or for passwordless local connections.
func osKeychainPresent() bool {
	if os.Getenv("DBUS_SESSION_BUS_ADDRESS") != "" {
		return true
	}
	if dir := os.Getenv("XDG_RUNTIME_DIR"); dir != "" {
		if _, err := os.Stat(dir + "/bus"); err == nil {
			return true
		}
	}
	_, err := os.Stat(fmt.Sprintf("/run/user/%d/bus", os.Getuid()))
	return err == nil
}
