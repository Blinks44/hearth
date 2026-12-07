//go:build darwin

package localtls

import (
	"context"
	"testing"

	"github.com/Blinks44/hearth/internal/run"
)

func TestCheckTrustDarwin(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	fake := &run.Fake{}

	// Missing CA returns Exists=false without calling security.
	st := CheckTrust(context.Background(), fake, dir)
	if st.Exists || st.Trusted {
		t.Fatalf("missing CA status = %+v, want Exists=false Trusted=false", st)
	}
	if len(fake.Calls()) != 0 {
		t.Fatalf("missing CA invoked runner: %v", fake.Calls())
	}

	ca, err := LoadOrCreate(dir)
	if err != nil {
		t.Fatalf("LoadOrCreate: %v", err)
	}

	// Untrusted when both verify-cert calls fail.
	fake.Set(run.Result{ExitCode: 1}, nil, "/usr/bin/security", "verify-cert", "-c", ca.CertPath, "-p", "ssl")
	fake.Set(run.Result{ExitCode: 1}, nil, "/usr/bin/security", "verify-cert", "-c", ca.CertPath)
	st = CheckTrust(context.Background(), fake, dir)
	if !st.Exists || st.Trusted {
		t.Fatalf("untrusted status = %+v, want Exists=true Trusted=false", st)
	}

	// Trusted when -p ssl exits 0.
	fake.Set(run.Result{ExitCode: 0}, nil, "/usr/bin/security", "verify-cert", "-c", ca.CertPath, "-p", "ssl")
	st = CheckTrust(context.Background(), fake, dir)
	if !st.Exists || !st.Trusted || st.Fingerprint != ca.SHA1Fingerprint {
		t.Fatalf("trusted status = %+v, want Exists=true Trusted=true Fingerprint=%s", st, ca.SHA1Fingerprint)
	}
}
