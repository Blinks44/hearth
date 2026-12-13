//go:build linux

package localtls

import (
	"bytes"
	"context"
	"os"
	"path/filepath"

	"github.com/Blinks44/hearth/internal/run"
)

// LinuxSystemAnchorPaths lists standard system CA anchor install locations across Linux distros.
var LinuxSystemAnchorPaths = []string{
	"/usr/local/share/ca-certificates/hearth-local-ca.crt",
	"/etc/pki/ca-trust/source/anchors/hearth-local-ca.crt",
	"/etc/ca-certificates/trust-source/anchors/hearth-local-ca.crt",
}

func checkOSTrust(_ context.Context, _ run.Runner, ca *CA) (bool, string) {
	want := bytes.TrimSpace(ca.CertPEM)
	trusted := false
	for _, p := range LinuxSystemAnchorPaths {
		data, err := os.ReadFile(p)
		if err == nil && bytes.Equal(bytes.TrimSpace(data), want) {
			trusted = true
			break
		}
	}
	note := ""
	if trusted {
		if home, err := os.UserHomeDir(); err == nil {
			if _, err := os.Stat(filepath.Join(home, ".mozilla", "firefox")); err == nil {
				note = "firefox-nss"
			}
		}
	}
	return trusted, note
}
