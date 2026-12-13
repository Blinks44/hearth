package localtls

import (
	"context"
	"errors"
	"os"

	"github.com/Blinks44/hearth/internal/run"
)

// TrustStatus describes the current on-disk and OS trust state of Hearth's local Root CA.
type TrustStatus struct {
	Exists      bool
	Trusted     bool
	CertPath    string
	Fingerprint string
	// Note carries an optional non-fatal OS hint (for example Linux Firefox NSS).
	Note string
}

// CheckTrust inspects certsDir and the OS certificate store strictly read-only.
func CheckTrust(ctx context.Context, runner run.Runner, certsDir string) TrustStatus {
	certPath, _ := CAPaths(certsDir)
	ca, err := Load(certsDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return TrustStatus{CertPath: certPath}
		}
		return TrustStatus{CertPath: certPath}
	}
	st := TrustStatus{
		Exists:      true,
		CertPath:    ca.CertPath,
		Fingerprint: ca.SHA1Fingerprint,
	}
	st.Trusted, st.Note = checkOSTrust(ctx, runner, ca)
	return st
}
