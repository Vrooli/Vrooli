package desktop

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"strconv"
	"time"
)

const LaunchEnv = "VROOLI_PRIVATE_WORKSPACE_LINKS"
const BaseURL = "http://workspace-provider.local"

var errUnavailable = errors.New("private desktop channel unavailable")

// Link names one directed API channel. Two peers can serve each other and can
// maintain independent handlers for workspace targets and browser receipts.
type Link struct {
	Provider, Caller, Channel string
}

const (
	Browser   = "browser"
	Workspace = "workspace"
)

func (l Link) Key() string { return l.Channel + "/" + l.Provider + "/" + l.Caller }

type desktopRecord struct {
	Link
	Port                    uint16
	Server                  bool
	Seed, Certificate, Peer []byte
}

// Pair returns private launch records for one supervisor lifetime.
// Give only server to provider and only client to caller. Never log either.
// The port is a rendezvous hint. A competing bind can deny service but
// cannot impersonate either endpoint.
func (l Link) Pair() (server, client string, err error) {
	provider, caller := l.Provider, l.Caller
	if provider == "" || caller == "" || provider == caller || (l.Channel != Browser && l.Channel != Workspace) {
		return "", "", errUnavailable
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return "", "", err
	}
	defer listener.Close()
	port := uint16(listener.Addr().(*net.TCPAddr).Port)
	s, err := desktopIdentity(provider, x509.ExtKeyUsageServerAuth)
	if err != nil {
		return "", "", err
	}
	c, err := desktopIdentity(caller, x509.ExtKeyUsageClientAuth)
	if err != nil {
		return "", "", err
	}
	s.Link, s.Port, s.Server, s.Peer = l, port, true, c.Certificate
	c.Link, c.Port, c.Peer = l, port, s.Certificate
	a, err := json.Marshal(s)
	if err != nil {
		return "", "", err
	}
	b, err := json.Marshal(c)
	return string(a), string(b), err
}

// Each side trusts exactly the opposite self-signed leaf. Neither side
// receives a CA signing key or relies on the machine trust store.
func desktopIdentity(name string, usage x509.ExtKeyUsage) (desktopRecord, error) {
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return desktopRecord{}, err
	}
	now := time.Now()
	leaf := &x509.Certificate{
		Subject:   pkix.Name{CommonName: name},
		NotBefore: now.Add(-time.Minute), NotAfter: now.AddDate(1, 0, 0),
		KeyUsage:    x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{usage},
		DNSNames:    []string{"workspace-provider.local"},
	}
	der, err := x509.CreateCertificate(rand.Reader, leaf, leaf, pub, key)
	return desktopRecord{Seed: key.Seed(), Certificate: der}, err
}

func (l Link) config(record string, server bool) (string, *tls.Config, error) {
	var r desktopRecord
	if json.Unmarshal([]byte(record), &r) != nil || r.Link != l || r.Server != server || r.Port == 0 || len(r.Seed) != ed25519.SeedSize {
		return "", nil, errUnavailable
	}
	peer, err := x509.ParseCertificate(r.Peer)
	if err != nil {
		return "", nil, errUnavailable
	}
	roots := x509.NewCertPool()
	roots.AddCert(peer)
	config := &tls.Config{MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{{Certificate: [][]byte{r.Certificate}, PrivateKey: ed25519.NewKeyFromSeed(r.Seed)}}}
	if server {
		config.ClientAuth = tls.RequireAndVerifyClientCert
		config.ClientCAs = roots
	} else {
		config.RootCAs = roots
		config.ServerName = "workspace-provider.local"
	}
	return "127.0.0.1:" + strconv.Itoa(int(r.Port)), config, nil
}

func (l Link) Serve(ctx context.Context, record string, handler http.Handler) (func(), error) {
	addr, config, err := l.config(record, true)
	if err != nil {
		return nil, err
	}
	listener, err := tls.Listen("tcp4", addr, config)
	if err != nil {
		return nil, err
	}
	server := &http.Server{
		ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 90 * time.Second, MaxHeaderBytes: 32 << 10,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Host != "workspace-provider.local" {
				http.Error(w, "Private workspace caller required", http.StatusForbidden)
				return
			}
			handler.ServeHTTP(w, r)
		}),
	}
	shutdown := func() { _ = listener.Close(); _ = server.Close() }
	stop := context.AfterFunc(ctx, shutdown)
	go func() { _ = server.Serve(listener) }()
	return func() { stop(); shutdown() }, nil
}

func (l Link) Dial(ctx context.Context, record string) (net.Conn, error) {
	addr, config, err := l.config(record, false)
	if err != nil {
		return nil, err
	}
	return (&tls.Dialer{Config: config}).DialContext(ctx, "tcp4", addr)
}
