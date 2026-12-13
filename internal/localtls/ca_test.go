package localtls

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"os"
	"runtime"
	"sync"
	"testing"
	"time"
)

func TestLoadOrCreateAndVerifyChain(t *testing.T) {
	dir := t.TempDir()
	ca, err := LoadOrCreate(dir)
	if err != nil {
		t.Fatalf("LoadOrCreate: %v", err)
	}
	if !ca.Cert.IsCA {
		t.Fatalf("expected Root CA certificate with IsCA=true")
	}
	if ca.Cert.Subject.CommonName != CommonName {
		t.Fatalf("CommonName = %q, want %q", ca.Cert.Subject.CommonName, CommonName)
	}
	if len(ca.SHA1Fingerprint) != 40 {
		t.Fatalf("SHA1Fingerprint length = %d, want 40", len(ca.SHA1Fingerprint))
	}
	if runtime.GOOS != "windows" {
		fi, err := os.Stat(ca.KeyPath)
		if err != nil {
			t.Fatalf("stat ca.key: %v", err)
		}
		if got := fi.Mode().Perm(); got != 0o600 {
			t.Fatalf("ca.key perm = %o, want 0600", got)
		}
	}

	// Reloading returns the same CA (same serial & fingerprint).
	reloaded, err := LoadOrCreate(dir)
	if err != nil {
		t.Fatalf("second LoadOrCreate: %v", err)
	}
	if reloaded.SHA1Fingerprint != ca.SHA1Fingerprint {
		t.Fatalf("fingerprint changed on reload: %q != %q", reloaded.SHA1Fingerprint, ca.SHA1Fingerprint)
	}

	// Mint leaf certificate and verify chain against the Root CA.
	roots := x509.NewCertPool()
	roots.AddCert(ca.Cert)
	for _, host := range []string{"portal-app.localhost", "api.portal-app.localhost", "myapp.test", "localhost"} {
		leaf, err := ca.CertificateForHost(host)
		if err != nil {
			t.Fatalf("CertificateForHost(%q): %v", host, err)
		}
		if leaf.Leaf == nil {
			t.Fatalf("CertificateForHost(%q) returned nil Leaf", host)
		}
		chains, err := leaf.Leaf.Verify(x509.VerifyOptions{
			DNSName:   host,
			Roots:     roots,
			KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		})
		if err != nil {
			t.Fatalf("Verify(%q): %v", host, err)
		}
		if len(chains) == 0 {
			t.Fatalf("Verify(%q): expected at least one chain", host)
		}
	}
}

func TestAllowedHost(t *testing.T) {
	tests := []struct {
		host string
		want bool
	}{
		{"localhost", true},
		{"portal-app.localhost", true},
		{"api.v2.portal-app.localhost", true},
		{"PORTAL.LOCALHOST:18443", true},
		{"portal-app.test", true},
		{"sub.portal.test.", true},
		{"", false},
		{"example.com", false},
		{"localhost.evil.com", false},
		{"*.localhost", false},
		{"-bad.localhost", false},
		{"bad-.test", false},
		{"a..b.localhost", false},
		{"bad host.localhost", false},
	}
	for _, tc := range tests {
		if got := AllowedHost(tc.host); got != tc.want {
			t.Errorf("AllowedHost(%q) = %v, want %v", tc.host, got, tc.want)
		}
	}
}

func TestDisallowedHostRejected(t *testing.T) {
	ca, err := LoadOrCreate(t.TempDir())
	if err != nil {
		t.Fatalf("LoadOrCreate: %v", err)
	}
	if _, err := ca.CertificateForHost("example.com"); !errors.Is(err, ErrDisallowedHost) {
		t.Fatalf("expected ErrDisallowedHost, got %v", err)
	}
}

func TestSNICacheConcurrentAndRenewal(t *testing.T) {
	ca, err := LoadOrCreate(t.TempDir())
	if err != nil {
		t.Fatalf("LoadOrCreate: %v", err)
	}
	now := time.Now().UTC()
	ca.now = func() time.Time { return now }

	const workers = 16
	hosts := []string{"app1.localhost", "app2.localhost", "app3.test", "localhost"}
	var wg sync.WaitGroup
	certs := make([]*tls.Certificate, workers)
	for i := range workers {
		wg.Go(func() {
			c, err := ca.CertificateForHost(hosts[i%len(hosts)])
			if err != nil {
				t.Errorf("CertificateForHost: %v", err)
				return
			}
			certs[i] = c
		})
	}
	wg.Wait()

	// Same host should return cached pointer.
	c1, err := ca.CertificateForHost("app1.localhost")
	if err != nil {
		t.Fatalf("CertificateForHost: %v", err)
	}
	c2, err := ca.CertificateForHost("app1.localhost")
	if err != nil {
		t.Fatalf("CertificateForHost: %v", err)
	}
	if c1 != c2 {
		t.Fatalf("expected cached certificate pointer to be reused")
	}

	// Advancing clock within renewal threshold mints a new certificate.
	now = now.Add(leafValidity - 12*time.Hour)
	c3, err := ca.CertificateForHost("app1.localhost")
	if err != nil {
		t.Fatalf("CertificateForHost after renewal: %v", err)
	}
	if c3 == c1 {
		t.Fatalf("expected renewed certificate near expiry")
	}
}

func TestLoadReadOnlyMissing(t *testing.T) {
	if _, err := Load(t.TempDir()); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Load on empty dir = %v, want os.ErrNotExist", err)
	}
}
