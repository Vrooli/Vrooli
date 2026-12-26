package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"net"
	"time"
)

// Give each isolated launch a new identity. Only the public leaf crosses the
// supervisor pipe. The private key is never stored or mounted in Chromium.
func serverTLS(expires time.Time) (*tls.Config, string, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, "", err
	}
	cert := &x509.Certificate{
		NotBefore: time.Now().Add(-time.Minute), NotAfter: expires,
		IPAddresses: []net.IP{net.IPv4(127, 0, 0, 1)},
		KeyUsage:    x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	leaf, err := x509.CreateCertificate(rand.Reader, cert, cert, &key.PublicKey, key)
	if err != nil {
		return nil, "", err
	}
	identity := tls.Certificate{Certificate: [][]byte{leaf}, PrivateKey: key}
	public := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: leaf})
	return &tls.Config{Certificates: []tls.Certificate{identity}, MinVersion: tls.VersionTLS13}, string(public), nil
}
