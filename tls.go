package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"io/fs"
	"math/big"
	"strings"
	"time"
)

// The server's TLS certificate is self-signed and created on first start.
// Devices don't check it against any authority: they pin this exact
// certificate (set once over USB with the firmware's configure.py), which is
// stronger than ordinary web PKI and works with a bare LAN IP address.
// Browsers will warn about it, since they don't know it.

const (
	tlsDir      = "tls"
	tlsCertFn   = "tls/cert.pem"
	tlsKeyFn    = "tls/key.pem"
	tlsValidFor = 30 * 365 * 24 * time.Hour // pinned, so it never needs renewing
)

// TLSInfo is what the dashboard shows so a device can be pointed at this
// server: the certificate and its fingerprint to compare against.
type TLSInfo struct {
	Port        string `json:"port"`
	Fingerprint string `json:"fingerprint"` // SHA-256 of the certificate, colon-separated hex
	CertPEM     string `json:"certificate"`
}

// Fingerprint formats a SHA-256 of the certificate the way browsers and
// openssl show it: AB:CD:...
func Fingerprint(der []byte) string {
	sum := sha256.Sum256(der)
	parts := make([]string, len(sum))
	for i, b := range sum {
		parts[i] = fmt.Sprintf("%02X", b)
	}
	return strings.Join(parts, ":")
}

// LoadOrCreateTLS returns the server's certificate from the data folder,
// creating it on first use.
func (s *Store) LoadOrCreateTLS() (tls.Certificate, []byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	certPEM, err1 := s.root.ReadFile(tlsCertFn)
	keyPEM, err2 := s.root.ReadFile(tlsKeyFn)
	switch {
	case err1 == nil && err2 == nil:
		cert, err := tls.X509KeyPair(certPEM, keyPEM)
		return cert, certPEM, err
	case !errors.Is(err1, fs.ErrNotExist) && err1 != nil:
		return tls.Certificate{}, nil, err1
	case !errors.Is(err2, fs.ErrNotExist) && err2 != nil:
		return tls.Certificate{}, nil, err2
	}

	// ECDSA P-256: small, and quick for the ESP32 to verify.
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, nil, err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return tls.Certificate{}, nil, err
	}
	now := time.Now()
	tmpl := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: "ByteBoard server"},
		NotBefore:             now.Add(-24 * time.Hour), // tolerate a device clock that's a little behind
		NotAfter:              now.Add(tlsValidFor),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		IsCA:                  true, // self-signed: it is its own trust anchor
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return tls.Certificate{}, nil, err
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return tls.Certificate{}, nil, err
	}
	certPEM = pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM = pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})

	if err := s.root.MkdirAll(tlsDir, 0o700); err != nil {
		return tls.Certificate{}, nil, err
	}
	// Key first, readable only by the server; then the certificate, whose
	// presence marks the pair as complete.
	if err := s.root.WriteFile(tlsKeyFn, keyPEM, 0o600); err != nil {
		return tls.Certificate{}, nil, err
	}
	if err := s.root.WriteFile(tlsCertFn, certPEM, 0o644); err != nil {
		return tls.Certificate{}, nil, err
	}
	cert, err := tls.X509KeyPair(certPEM, keyPEM)
	return cert, certPEM, err
}

// tlsInfo builds TLSInfo from a loaded certificate.
func tlsInfo(port string, cert tls.Certificate, certPEM []byte) TLSInfo {
	return TLSInfo{Port: port, Fingerprint: Fingerprint(cert.Certificate[0]), CertPEM: string(certPEM)}
}
