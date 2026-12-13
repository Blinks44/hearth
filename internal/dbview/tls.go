package dbview

import (
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// BuildTLSConfig builds a *tls.Config according to mode and optional custom CA PEM file.
// Returns nil when mode is TLSOff.
func BuildTLSConfig(mode TLSMode, caPath, serverName string) (*tls.Config, error) {
	switch mode {
	case "", TLSOff:
		return nil, nil
	case TLSPreferred, TLSRequired:
		// Encrypted transport without strict CA verification (matches pgx sslmode=require / mysql skip-verify).
		return &tls.Config{
			MinVersion:         tls.VersionTLS12,
			ServerName:         serverName,
			InsecureSkipVerify: true, //nolint:gosec // user selected TLS without CA pinning; verify-ca enables strict verification
		}, nil
	case TLSVerifyCA:
		pool, err := x509.SystemCertPool()
		if err != nil || pool == nil {
			pool = x509.NewCertPool()
		}
		if path := strings.TrimSpace(caPath); path != "" {
			if strings.HasPrefix(path, "~/") {
				if home, herr := os.UserHomeDir(); herr == nil {
					path = filepath.Join(home, path[2:])
				}
			}
			pemData, rerr := os.ReadFile(path)
			if rerr != nil {
				return nil, fmt.Errorf("read TLS CA file %q: %w", path, rerr)
			}
			if !pool.AppendCertsFromPEM(pemData) {
				return nil, fmt.Errorf("TLS CA file %q contains no valid PEM certificates", path)
			}
		}
		return &tls.Config{
			MinVersion: tls.VersionTLS12,
			ServerName: serverName,
			RootCAs:    pool,
		}, nil
	default:
		return nil, fmt.Errorf("unknown TLS mode %q", mode)
	}
}
