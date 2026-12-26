package verification

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"time"
)

const DedicatedIdleTimeout = 5 * time.Second

// DedicatedClient binds checkout to the identity supplied by the trusted
// worker supervisor. Never fetch a certificate from the listening port.
func DedicatedClient(origin string, certificatePEM []byte) (*http.Client, error) {
	host, ok := strings.CutPrefix(origin, "https://")
	addr, err := netip.ParseAddrPort(host)
	if !ok || err != nil || addr.String() != host || addr.Addr() != netip.MustParseAddr("127.0.0.1") || addr.Port() == 0 {
		return nil, errors.New("use the dedicated IPv4 loopback HTTPS origin")
	}
	block, rest := pem.Decode(certificatePEM)
	if block == nil || block.Type != "CERTIFICATE" || len(block.Headers) != 0 || !bytes.Equal(pem.EncodeToMemory(block), certificatePEM) || len(rest) != 0 {
		return nil, errors.New("expected one public worker certificate")
	}
	leaf, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return nil, err
	}
	roots := x509.NewCertPool()
	roots.AddCert(leaf)
	if _, err := leaf.Verify(x509.VerifyOptions{Roots: roots, DNSName: addr.Addr().String()}); err != nil {
		return nil, err
	}
	cfg := &tls.Config{
		MinVersion: tls.VersionTLS13, RootCAs: roots,
		VerifyConnection: func(state tls.ConnectionState) error {
			if len(state.PeerCertificates) != 1 || !leaf.Equal(state.PeerCertificates[0]) {
				return errors.New("dedicated worker identity changed")
			}
			return nil
		},
	}
	dialer := tls.Dialer{NetDialer: &net.Dialer{Timeout: connectTimeout}, Config: cfg}
	transport := &http.Transport{
		MaxResponseHeaderBytes: MaxHeaderBytes, MaxConnsPerHost: maxConnections,
		IdleConnTimeout: DedicatedIdleTimeout,
		DialContext:     func(context.Context, string, string) (net.Conn, error) { return nil, ErrPrivate },
		DialTLSContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			if network != "tcp" || address != host {
				return nil, ErrPrivate
			}
			return dialer.DialContext(ctx, "tcp4", host)
		},
	}
	return &http.Client{Timeout: MaxExecution + 10*time.Second, Transport: transport, CheckRedirect: RefuseRedirect}, nil
}
