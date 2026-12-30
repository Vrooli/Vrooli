package cpkeys

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"net/http"
	"sync"
	"time"

	"github.com/vrooli/api-core/nodereach/lantls"
)

// PrivateHTTPS issues a short-lived, in-memory server identity. The durable
// controller signing key never becomes the TLS session key. No system trust
// store, public certificate, or second listener is required.
func (k *Keypair) PrivateHTTPS() (*tls.Config, http.Handler, error) {
	now := time.Now()
	ca := &x509.Certificate{
		Subject: pkix.Name{CommonName: "Vrooli Bridge controller"},
		IsCA:    true, BasicConstraintsValid: true, MaxPathLenZero: true,
		NotBefore: now.Add(-5 * time.Minute), NotAfter: now.AddDate(5, 0, 0),
		KeyUsage: x509.KeyUsageCertSign,
	}
	der, err := x509.CreateCertificate(rand.Reader, ca, ca, k.pub, k.priv)
	if err != nil {
		return nil, nil, err
	}
	issuer, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, nil, err
	}
	var mu sync.Mutex
	var current *tls.Certificate
	issue := func(_ *tls.ClientHelloInfo) (*tls.Certificate, error) {
		mu.Lock()
		defer mu.Unlock()
		now := time.Now()
		if current != nil && now.Add(24*time.Hour).Before(current.Leaf.NotAfter) {
			return current, nil
		}
		pub, priv, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			return nil, err
		}
		cn := lantls.ServerName
		leaf := &x509.Certificate{
			Subject: pkix.Name{CommonName: cn}, DNSNames: []string{cn},
			BasicConstraintsValid: true, NotBefore: now.Add(-5 * time.Minute), NotAfter: now.Add(7 * 24 * time.Hour),
			KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		}
		wire, err := x509.CreateCertificate(rand.Reader, leaf, issuer, pub, k.priv)
		if err != nil {
			return nil, err
		}
		current = &tls.Certificate{Certificate: [][]byte{wire}, PrivateKey: priv, Leaf: leaf}
		return current, nil
	}
	if _, err := issue(nil); err != nil {
		return nil, nil, err
	}
	serve := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/pkix-cert")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		_, _ = w.Write(der)
	})
	return &tls.Config{MinVersion: tls.VersionTLS13, GetCertificate: issue}, serve, nil
}
