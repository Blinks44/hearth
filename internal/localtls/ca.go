// Package localtls manages Hearth's local development Root CA and issues
// short-lived in-memory TLS leaf certificates on demand by SNI for local
// development hostnames (*.localhost, *.test).
package localtls

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha1" //nolint:gosec // SHA-1 thumbprint matches OS certificate stores (Keychain / certutil).
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	// CommonName identifies Hearth's local Root CA in OS trust stores.
	CommonName = "Hearth Local Dev CA"
	// Organization is the X.509 Organization field on Hearth's local Root CA.
	Organization = "Hearth Local"

	caValidity         = 10 * 365 * 24 * time.Hour
	leafValidity       = 90 * 24 * time.Hour
	leafRenewThreshold = 24 * time.Hour
	maxCachedLeaves    = 256
)

// ErrDisallowedHost reports an attempt to mint a certificate for a non-local hostname.
var ErrDisallowedHost = errors.New("localtls: hostname is not a local development domain")

// CertsDir returns the directory inside Hearth's user data folder where CA files live.
func CertsDir(dataDir string) string {
	return filepath.Join(dataDir, "certs")
}

// CAPaths returns the certificate and private key paths inside certsDir.
func CAPaths(certsDir string) (certPath, keyPath string) {
	return filepath.Join(certsDir, "ca.crt"), filepath.Join(certsDir, "ca.key")
}

type cachedLeaf struct {
	cert      *tls.Certificate
	notAfter  time.Time
	createdAt time.Time
}

// CA holds Hearth's local ECDSA P-256 Root CA and a thread-safe in-memory cache
// of minted leaf certificates keyed by normalized SNI hostname.
type CA struct {
	Cert            *x509.Certificate
	Key             *ecdsa.PrivateKey
	CertPEM         []byte
	CertPath        string
	KeyPath         string
	SHA1Fingerprint string

	mu     sync.RWMutex
	leaves map[string]cachedLeaf
	now    func() time.Time
}

// Load reads an existing local Root CA from certsDir without creating or modifying files.
func Load(certsDir string) (*CA, error) {
	certPath, keyPath := CAPaths(certsDir)
	certPEM, err := os.ReadFile(certPath)
	if err != nil {
		return nil, fmt.Errorf("read CA certificate: %w", err)
	}
	keyPEM, err := os.ReadFile(keyPath)
	if err != nil {
		return nil, fmt.Errorf("read CA private key: %w", err)
	}
	ca, err := parseCA(certPEM, keyPEM, certPath, keyPath)
	if err != nil {
		return nil, err
	}
	if time.Now().After(ca.Cert.NotAfter) {
		return nil, errors.New("localtls: CA certificate has expired")
	}
	return ca, nil
}

// LoadOrCreate loads the existing Root CA from certsDir, or generates and saves
// a fresh ECDSA P-256 Root CA (ca.key 0600, ca.crt 0644) if none exists or it has expired.
func LoadOrCreate(certsDir string) (*CA, error) {
	if ca, err := Load(certsDir); err == nil {
		_ = chmodPath(ca.KeyPath, 0o600)
		return ca, nil
	}
	return generateAndSave(certsDir)
}

func generateAndSave(certsDir string) (*CA, error) {
	if err := os.MkdirAll(certsDir, 0o700); err != nil {
		return nil, fmt.Errorf("create certs directory: %w", err)
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("generate CA key: %w", err)
	}
	serial, err := randomSerial()
	if err != nil {
		return nil, fmt.Errorf("generate CA serial: %w", err)
	}
	pubDER, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		return nil, fmt.Errorf("marshal CA public key: %w", err)
	}
	ski := sha256.Sum256(pubDER)

	now := time.Now().UTC()
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject: pkix.Name{
			CommonName:   CommonName,
			Organization: []string{Organization},
		},
		NotBefore:             now.Add(-5 * time.Minute),
		NotAfter:              now.Add(caValidity),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
		MaxPathLenZero:        true,
		SubjectKeyId:          ski[:20],
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return nil, fmt.Errorf("create CA certificate: %w", err)
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return nil, fmt.Errorf("marshal CA private key: %w", err)
	}
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})

	certPath, keyPath := CAPaths(certsDir)
	if err := writeAtomic(keyPath, keyPEM, 0o600); err != nil {
		return nil, fmt.Errorf("write CA key: %w", err)
	}
	if err := writeAtomic(certPath, certPEM, 0o644); err != nil {
		return nil, fmt.Errorf("write CA certificate: %w", err)
	}
	return parseCA(certPEM, keyPEM, certPath, keyPath)
}

func parseCA(certPEM, keyPEM []byte, certPath, keyPath string) (*CA, error) {
	cb, _ := pem.Decode(certPEM)
	if cb == nil || cb.Type != "CERTIFICATE" {
		return nil, errors.New("localtls: invalid CA certificate PEM")
	}
	cert, err := x509.ParseCertificate(cb.Bytes)
	if err != nil {
		return nil, fmt.Errorf("parse CA certificate: %w", err)
	}
	kb, _ := pem.Decode(keyPEM)
	if kb == nil {
		return nil, errors.New("localtls: invalid CA key PEM")
	}
	var key *ecdsa.PrivateKey
	switch kb.Type {
	case "EC PRIVATE KEY":
		key, err = x509.ParseECPrivateKey(kb.Bytes)
	case "PRIVATE KEY":
		parsed, perr := x509.ParsePKCS8PrivateKey(kb.Bytes)
		if perr != nil {
			err = perr
		} else if ec, ok := parsed.(*ecdsa.PrivateKey); ok {
			key = ec
		} else {
			err = errors.New("localtls: CA key is not ECDSA")
		}
	default:
		err = fmt.Errorf("localtls: unsupported CA key type %q", kb.Type)
	}
	if err != nil {
		return nil, fmt.Errorf("parse CA private key: %w", err)
	}
	if !key.PublicKey.Equal(cert.PublicKey) {
		return nil, errors.New("localtls: CA certificate and private key do not match")
	}
	fp := sha1.Sum(cert.Raw) //nolint:gosec // SHA-1 thumbprint for OS trust store lookup.
	return &CA{
		Cert:            cert,
		Key:             key,
		CertPEM:         certPEM,
		CertPath:        certPath,
		KeyPath:         keyPath,
		SHA1Fingerprint: strings.ToUpper(hex.EncodeToString(fp[:])),
		leaves:          make(map[string]cachedLeaf),
		now:             time.Now,
	}, nil
}

// NormalizeHost strips port/trailing dot and lowercases a hostname.
func NormalizeHost(raw string) string {
	h := strings.TrimSpace(raw)
	if host, _, err := net.SplitHostPort(h); err == nil {
		h = host
	}
	h = strings.TrimSuffix(strings.ToLower(h), ".")
	return h
}

// AllowedHost reports whether host is a safe local development hostname
// eligible for an auto-minted leaf certificate: localhost, *.localhost, or *.test.
func AllowedHost(raw string) bool {
	h := NormalizeHost(raw)
	if h == "" || strings.ContainsAny(h, " /\\:@*?") {
		return false
	}
	if h == "localhost" {
		return true
	}
	var prefix string
	switch {
	case strings.HasSuffix(h, ".localhost"):
		prefix = strings.TrimSuffix(h, ".localhost")
	case strings.HasSuffix(h, ".test"):
		prefix = strings.TrimSuffix(h, ".test")
	default:
		return false
	}
	if prefix == "" || strings.HasPrefix(prefix, ".") || strings.HasSuffix(prefix, ".") || strings.Contains(prefix, "..") {
		return false
	}
	for label := range strings.SplitSeq(prefix, ".") {
		if !validDNSLabel(label) {
			return false
		}
	}
	return true
}

func validDNSLabel(s string) bool {
	if len(s) == 0 || len(s) > 63 {
		return false
	}
	if s[0] == '-' || s[len(s)-1] == '-' {
		return false
	}
	for i := range len(s) {
		c := s[i]
		isLower := c >= 'a' && c <= 'z'
		isDigit := c >= '0' && c <= '9'
		if !isLower && !isDigit && c != '-' {
			return false
		}
	}
	return true
}

// CertificateForHost returns a cached or newly signed ECDSA P-256 leaf certificate
// for host, valid for 90 days with DNS SAN matching host.
func (ca *CA) CertificateForHost(rawHost string) (*tls.Certificate, error) {
	return ca.CertificateForAllowedHost(rawHost, AllowedHost)
}

// CertificateForAllowedHost returns a cached or newly signed leaf certificate
// for host when allow(host) returns true. Used by Hearth's opt-in local
// HTTP(S) forward proxy to decrypt only explicitly allowlisted hosts.
func (ca *CA) CertificateForAllowedHost(rawHost string, allow func(string) bool) (*tls.Certificate, error) {
	host := NormalizeHost(rawHost)
	if host == "" {
		host = "localhost"
	}
	if allow == nil || !allow(host) || !validCertHost(host) {
		return nil, fmt.Errorf("%w: %q", ErrDisallowedHost, host)
	}

	now := ca.now().UTC()
	ca.mu.RLock()
	if entry, ok := ca.leaves[host]; ok && entry.notAfter.Sub(now) > leafRenewThreshold {
		ca.mu.RUnlock()
		return entry.cert, nil
	}
	ca.mu.RUnlock()

	ca.mu.Lock()
	defer ca.mu.Unlock()
	if entry, ok := ca.leaves[host]; ok && entry.notAfter.Sub(now) > leafRenewThreshold {
		return entry.cert, nil
	}
	leaf, notAfter, err := ca.mintLeaf(host, now)
	if err != nil {
		return nil, err
	}
	if len(ca.leaves) >= maxCachedLeaves {
		ca.evictOldestLocked()
	}
	ca.leaves[host] = cachedLeaf{cert: leaf, notAfter: notAfter, createdAt: now}
	return leaf, nil
}

func validCertHost(h string) bool {
	if h == "" || len(h) > 253 || strings.ContainsAny(h, " /\\:@*?") {
		return false
	}
	if ip := net.ParseIP(h); ip != nil {
		return true
	}
	for label := range strings.SplitSeq(h, ".") {
		if !validDNSLabel(label) {
			return false
		}
	}
	return true
}

// MatchHostPattern reports whether host matches a user allowlist pattern such as
// "*.localhost", "api.stripe.com", or "*.acme.dev".
func MatchHostPattern(pattern, rawHost string) bool {
	p := strings.ToLower(strings.TrimSpace(pattern))
	h := NormalizeHost(rawHost)
	if p == "" || h == "" {
		return false
	}
	if p == "*" {
		return true
	}
	if strings.HasPrefix(p, "*.") {
		suffix := p[1:] // ".example.com"
		return strings.HasSuffix(h, suffix) && len(h) > len(suffix)
	}
	return h == p
}

func (ca *CA) evictOldestLocked() {
	var oldestKey string
	var oldestTime time.Time
	for k, v := range ca.leaves {
		if oldestKey == "" || v.createdAt.Before(oldestTime) {
			oldestKey = k
			oldestTime = v.createdAt
		}
	}
	if oldestKey != "" {
		delete(ca.leaves, oldestKey)
	}
}

func (ca *CA) mintLeaf(host string, now time.Time) (*tls.Certificate, time.Time, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, time.Time{}, fmt.Errorf("generate leaf key: %w", err)
	}
	serial, err := randomSerial()
	if err != nil {
		return nil, time.Time{}, fmt.Errorf("generate leaf serial: %w", err)
	}
	notAfter := now.Add(leafValidity)
	if notAfter.After(ca.Cert.NotAfter) {
		notAfter = ca.Cert.NotAfter
	}
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject: pkix.Name{
			CommonName:   host,
			Organization: []string{Organization},
		},
		DNSNames:    []string{host},
		NotBefore:   now.Add(-5 * time.Minute),
		NotAfter:    notAfter,
		KeyUsage:    x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	if ip := net.ParseIP(host); ip != nil {
		tmpl.DNSNames = nil
		tmpl.IPAddresses = []net.IP{ip}
	} else if host == "localhost" {
		tmpl.IPAddresses = []net.IP{net.IPv4(127, 0, 0, 1), net.IPv6loopback}
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, ca.Cert, &key.PublicKey, ca.Key)
	if err != nil {
		return nil, time.Time{}, fmt.Errorf("sign leaf certificate: %w", err)
	}
	parsedLeaf, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, time.Time{}, fmt.Errorf("parse leaf certificate: %w", err)
	}
	tlsCert := &tls.Certificate{
		Certificate: [][]byte{der, ca.Cert.Raw},
		PrivateKey:  key,
		Leaf:        parsedLeaf,
	}
	return tlsCert, notAfter, nil
}

// TLSConfig returns a tls.Config serving dynamically minted certificates by SNI.
func (ca *CA) TLSConfig() *tls.Config {
	return &tls.Config{
		MinVersion: tls.VersionTLS12,
		GetCertificate: func(chi *tls.ClientHelloInfo) (*tls.Certificate, error) {
			name := chi.ServerName
			if name == "" {
				name = "localhost"
			}
			return ca.CertificateForHost(name)
		},
	}
}

func randomSerial() (*big.Int, error) {
	limit := new(big.Int).Lsh(big.NewInt(1), 128)
	n, err := rand.Int(rand.Reader, limit)
	if err != nil {
		return nil, err
	}
	if n.Sign() == 0 {
		n.SetInt64(1)
	}
	return n, nil
}

func writeAtomic(path string, data []byte, mode os.FileMode) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".hearth-ca-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	ok := false
	defer func() {
		if !ok {
			_ = os.Remove(tmpPath)
		}
	}()
	if err := chmodFile(tmp, mode); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return err
	}
	_ = chmodPath(path, mode)
	ok = true
	return nil
}
