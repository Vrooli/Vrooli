// Package lantls binds private Bridge HTTPS to the controller identity the
// operator already approved. Only this client trusts the resulting issuer.
package lantls

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"
)

// IssuerPath serves only the public certificate. A response is untrusted
// until its self-signature and public key match the verified invitation.
const IssuerPath = "/.well-known/vrooli-bridge/issuer.der"

// ServerName is scoped to the private pool below. The controller identity
// follows the computer across address changes on a trusted private network.
const ServerName = "controller.bridge.vrooli.invalid"

func issuerPool(der []byte, key ed25519.PublicKey) (*x509.CertPool, error) {
	c, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, fmt.Errorf("read Bridge issuer: %w", err)
	}
	pub, ok := c.PublicKey.(ed25519.PublicKey)
	if !ok || !bytes.Equal(pub, key) || !bytes.Equal(c.RawIssuer, c.RawSubject) || !c.IsCA || !c.MaxPathLenZero || c.KeyUsage != x509.KeyUsageCertSign || c.CheckSignatureFrom(c) != nil {
		return nil, errors.New("Bridge issuer does not match the pinned controller")
	}
	roots := x509.NewCertPool()
	roots.AddCert(c)
	return roots, nil
}

// Transport supplies a controller-only HTTPS transport. The only plain
// request asks for public issuer bytes at a literal private address. It has
// no session, authorization, proxy, redirects, or node identity. The caller
// must obtain the pin independently. Application requests never fall back.
func Transport(ctx context.Context, endpoint, pin string) (http.RoundTripper, error) {
	u, err := url.Parse(strings.TrimRight(endpoint, "/"))
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() == "" || u.Path != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return nil, errors.New("private Bridge TLS requires a direct https://address:port")
	}
	addr, err := netip.ParseAddr(u.Hostname())
	if err != nil || addr.Zone() != "" || !(addr.IsPrivate() || addr.IsLoopback()) {
		return nil, errors.New("private Bridge TLS requires a private or loopback IP address")
	}
	key, err := base64.StdEncoding.DecodeString(strings.TrimSpace(pin))
	if err != nil || len(key) != ed25519.PublicKeySize {
		return nil, errors.New("private Bridge TLS requires the controller's verified public key")
	}
	ctx, stop := context.WithTimeout(ctx, 5*time.Second)
	defer stop()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+u.Host+IssuerPath, nil)
	if err != nil {
		return nil, err
	}
	bootstrap := &http.Transport{DisableKeepAlives: true, DisableCompression: true, MaxResponseHeaderBytes: 8192}
	res, err := bootstrap.RoundTrip(req)
	if err != nil {
		return nil, fmt.Errorf("retrieve Bridge issuer: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("Bridge issuer unavailable (HTTP %d)", res.StatusCode)
	}
	const maxDER = 4096
	der, err := io.ReadAll(io.LimitReader(res.Body, maxDER+1))
	if err != nil || len(der) > maxDER {
		return nil, errors.New("invalid Bridge issuer response")
	}
	pool, err := issuerPool(der, key)
	if err != nil {
		return nil, err
	}
	return &boundTransport{host: u.Host, Transport: &http.Transport{
		TLSClientConfig:     &tls.Config{MinVersion: tls.VersionTLS13, ServerName: ServerName, RootCAs: pool},
		TLSHandshakeTimeout: 8 * time.Second, IdleConnTimeout: 90 * time.Second, MaxIdleConnsPerHost: 8,
	}}, nil
}

type boundTransport struct {
	*http.Transport
	host string
}

func (t *boundTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Scheme != "https" || r.URL.Host != t.host || r.URL.User != nil || (r.Host != "" && r.Host != t.host) {
		return nil, errors.New("refusing to send a pinned Bridge request outside its HTTPS origin")
	}
	return t.Transport.RoundTrip(r)
}
