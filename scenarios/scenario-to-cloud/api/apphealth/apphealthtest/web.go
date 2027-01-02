// Package apphealthtest is a small internet for tests: names, the computers
// they point at, and a web server on each that sends names on to apps.
package apphealthtest

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"errors"
	"io"
	"log"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"scenario-to-cloud/apphealth"
)

// Web is that internet. Its zero value is not usable; call New.
type Web struct {
	t         testing.TB
	mu        sync.Mutex
	dns       map[string]string
	computers map[string]string
	ca        *x509.Certificate
	key       *ecdsa.PrivateKey
	roots     *x509.CertPool
}

// Sites says what a computer's web server does for each name. Like Caddy, it
// answers an empty 200 for a name it does not know. The name "*" catches all.
type Sites map[string]http.Handler

func New(t testing.TB) *Web {
	t.Helper()
	w := &Web{t: t, dns: map[string]string{}, computers: map[string]string{}, roots: x509.NewCertPool()}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	w.key = key
	w.ca = &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "test"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	der, err := x509.CreateCertificate(rand.Reader, w.ca, w.ca, key.Public(), key)
	if err != nil {
		t.Fatal(err)
	}
	if w.ca, err = x509.ParseCertificate(der); err != nil {
		t.Fatal(err)
	}
	w.roots.AddCert(w.ca)
	return w
}

// Computer starts a computer at address.
func (w *Web) Computer(address string, sites Sites) {
	w.t.Helper()
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		handler := sites[r.Host]
		if handler == nil {
			handler = sites["*"]
		}
		if handler != nil {
			handler.ServeHTTP(rw, r)
		}
	}))
	server.Config.ErrorLog = log.New(io.Discard, "", 0)
	server.TLS = &tls.Config{GetCertificate: func(hello *tls.ClientHelloInfo) (*tls.Certificate, error) {
		leaf := &x509.Certificate{SerialNumber: big.NewInt(time.Now().UnixNano()), DNSNames: []string{hello.ServerName}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
		der, err := x509.CreateCertificate(rand.Reader, leaf, w.ca, w.key.Public(), w.key)
		return &tls.Certificate{Certificate: [][]byte{der}, PrivateKey: w.key}, err
	}}
	server.StartTLS()
	w.t.Cleanup(server.Close)
	w.mu.Lock()
	defer w.mu.Unlock()
	w.computers[address] = server.Listener.Addr().String()
}

// Point sets the DNS record of a name. The name "*" catches all.
func (w *Web) Point(name, address string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.dns[name] = address
}

func (w *Web) find(host string) (string, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if net.ParseIP(host) == nil {
		address, found := w.dns[host]
		if !found {
			address, found = w.dns["*"]
		}
		if !found {
			return "", &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}
		}
		host = address
	}
	if real, runs := w.computers[host]; runs {
		return real, nil
	}
	return "", errors.New("connection refused")
}

// Asker asks in this internet, without patience.
func (w *Web) Asker() apphealth.Asker {
	return apphealth.Asker{Timeout: 5 * time.Second, Roots: w.roots, Dial: func(ctx context.Context, network, target string) (net.Conn, error) {
		host, _, err := net.SplitHostPort(target)
		if err != nil {
			return nil, err
		}
		real, err := w.find(host)
		if err != nil {
			return nil, err
		}
		return (&net.Dialer{}).DialContext(ctx, network, real)
	}}
}

// App answers like a scenario's health endpoint. An empty field is left out.
func App(service, build, start string) http.Handler {
	return http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) {
		body := map[string]any{"status": "healthy", "readiness": true}
		for key, value := range map[string]string{"service": service, "build_identity": build, "start_operation_id": start} {
			if value != "" {
				body[key] = value
			}
		}
		rw.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(rw).Encode(body)
	})
}

// Says answers with a fixed status and body.
func Says(status int, body string) http.Handler {
	return http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) {
		rw.WriteHeader(status)
		_, _ = io.WriteString(rw, body)
	})
}

// LeadsTo sends every visitor to the same page of another name.
func LeadsTo(name string) http.Handler {
	return http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		http.Redirect(rw, r, "https://"+name+r.URL.Path, http.StatusMovedPermanently)
	})
}

// Website is the internet of one computer: every name points at address, a www
// name leads to the name without it, and site answers the rest.
func Website(t testing.TB, address string, site http.Handler) *apphealth.Asker {
	t.Helper()
	w := New(t)
	w.Computer(address, Sites{"*": http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if name, alias := strings.CutPrefix(r.Host, "www."); alias {
			LeadsTo(name).ServeHTTP(rw, r)
			return
		}
		site.ServeHTTP(rw, r)
	})})
	w.Point("*", address)
	asker := w.Asker()
	return &asker
}
