package lanlistener

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"log"
	"math/big"
	"net"
	"net/http"
	"testing"
	"time"
)

func testTLS(t *testing.T) (*tls.Config, *x509.CertPool) {
	t.Helper()

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "lanlistener-test"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:     []string{"localhost"},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatalf("create certificate: %v", err)
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatalf("marshal key: %v", err)
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
	cert, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		t.Fatalf("load key pair: %v", err)
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(certPEM) {
		t.Fatal("append test certificate")
	}
	// Deliberately allow TLS 1.2 in the input config: the adapter must keep
	// the port TLS 1.3-only rather than honoring a downgrade.
	return &tls.Config{
		Certificates: []tls.Certificate{cert},
		MinVersion:   tls.VersionTLS12,
		NextProtos:   []string{"http/1.1"},
	}, roots
}

func TestPlainHTTPAndTLS13SharePort(t *testing.T) {
	base, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	serverTLS, roots := testTLS(t)
	ln := New(base, serverTLS)

	srv := &http.Server{
		ErrorLog: log.New(io.Discard, "", 0),
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.TLS == nil {
				fmt.Fprintf(w, "plain %s", r.Proto)
				return
			}
			fmt.Fprintf(w, "tls %04x %s %s", r.TLS.Version, r.TLS.NegotiatedProtocol, r.Proto)
		}),
	}
	serveDone := make(chan error, 1)
	go func() { serveDone <- srv.Serve(ln) }()
	t.Cleanup(func() {
		_ = srv.Close()
		_ = ln.Close()
		select {
		case <-serveDone:
		case <-time.After(2 * time.Second):
			t.Error("http.Server.Serve did not return")
		}
	})

	addr := ln.Addr().String()
	plainTransport := &http.Transport{Proxy: nil, DisableKeepAlives: true}
	defer plainTransport.CloseIdleConnections()
	plainClient := &http.Client{Transport: plainTransport, Timeout: 3 * time.Second}
	resp, err := plainClient.Get("http://" + addr + "/")
	if err != nil {
		t.Fatalf("plain HTTP request: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if got, want := string(body), "plain HTTP/1.1"; got != want {
		t.Fatalf("plain response = %q, want %q", got, want)
	}

	tlsTransport := &http.Transport{
		Proxy:             nil,
		DisableKeepAlives: true,
		TLSClientConfig: &tls.Config{
			RootCAs:    roots,
			ServerName: "localhost",
			NextProtos: []string{"http/1.1"},
		},
	}
	defer tlsTransport.CloseIdleConnections()
	tlsClient := &http.Client{Transport: tlsTransport, Timeout: 3 * time.Second}
	resp, err = tlsClient.Get("https://" + addr + "/")
	if err != nil {
		t.Fatalf("TLS request: %v", err)
	}
	body, _ = io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if got, want := string(body), "tls 0304 http/1.1 HTTP/1.1"; got != want {
		t.Fatalf("TLS response = %q, want %q", got, want)
	}
	if resp.TLS == nil || resp.TLS.Version != tls.VersionTLS13 {
		t.Fatalf("client negotiated TLS state = %#v, want TLS 1.3", resp.TLS)
	}

	oldTransport := &http.Transport{
		Proxy:             nil,
		DisableKeepAlives: true,
		TLSClientConfig: &tls.Config{
			RootCAs:    roots,
			ServerName: "localhost",
			MaxVersion: tls.VersionTLS12,
		},
	}
	defer oldTransport.CloseIdleConnections()
	oldClient := &http.Client{Transport: oldTransport, Timeout: 3 * time.Second}
	if _, err := oldClient.Get("https://" + addr + "/"); err == nil {
		t.Fatal("TLS 1.2 client unexpectedly connected")
	}
}

func TestCloseUnblocksAcceptAndReleasesPendingButNotHandedOff(t *testing.T) {
	base, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	config, _ := testTLS(t)
	observed := &observedListener{Listener: base, accepted: make(chan struct{}, 8)}
	ln := newListener(observed, config, time.Hour, 8)
	defer ln.Close()

	acceptDone := make(chan acceptResult, 1)
	go func() {
		c, err := ln.Accept()
		acceptDone <- acceptResult{conn: c, err: err}
	}()

	handedOff, err := net.DialTimeout("tcp", base.Addr().String(), time.Second)
	if err != nil {
		t.Fatalf("dial handed-off client: %v", err)
	}
	defer handedOff.Close()
	if _, err := handedOff.Write([]byte("Ghello")); err != nil {
		t.Fatalf("write initial bytes: %v", err)
	}

	var accepted net.Conn
	select {
	case result := <-acceptDone:
		if result.err != nil {
			t.Fatalf("Accept: %v", result.err)
		}
		accepted = result.conn
	case <-time.After(2 * time.Second):
		t.Fatal("Accept did not return for handoff")
	}
	defer accepted.Close()
	if _, ok := accepted.(*tls.Conn); ok {
		t.Fatal("plain HTTP connection classified as TLS")
	}

	_ = accepted.SetReadDeadline(time.Now().Add(2 * time.Second))
	got := make([]byte, 6)
	if _, err := io.ReadFull(accepted, got); err != nil {
		t.Fatalf("read replayed bytes: %v", err)
	}
	_ = accepted.SetReadDeadline(time.Time{})
	if string(got) != "Ghello" {
		t.Fatalf("replayed bytes = %q, want %q", got, "Ghello")
	}

	stalled, err := net.DialTimeout("tcp", base.Addr().String(), time.Second)
	if err != nil {
		t.Fatalf("dial stalled client: %v", err)
	}
	defer stalled.Close()
	select {
	case <-observed.accepted:
	case <-time.After(2 * time.Second):
		t.Fatal("dispatcher did not accept stalled client")
	}

	closeDone := make(chan error, 1)
	go func() { closeDone <- ln.Close() }()
	select {
	case err := <-closeDone:
		if err != nil {
			t.Fatalf("Close: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Close blocked")
	}

	if _, err := ln.Accept(); !errors.Is(err, net.ErrClosed) {
		t.Fatalf("Accept after Close error = %v, want net.ErrClosed", err)
	}

	// The pending stalled peer was released by Close.
	_ = stalled.SetReadDeadline(time.Now().Add(time.Second))
	var one [1]byte
	if n, err := stalled.Read(one[:]); err == nil || n > 0 {
		t.Fatalf("stalled peer read after Close = (%d, %v), want closed connection", n, err)
	} else {
		var netErr net.Error
		if errors.As(err, &netErr) && netErr.Timeout() {
			t.Fatalf("stalled peer was not closed by Close: %v", err)
		}
	}

	// The connection already returned by Accept remains owned by its caller.
	if _, err := handedOff.Write([]byte("after")); err != nil {
		t.Fatalf("write handed-off connection after Close: %v", err)
	}
	_ = accepted.SetReadDeadline(time.Now().Add(2 * time.Second))
	after := make([]byte, 5)
	if _, err := io.ReadFull(accepted, after); err != nil {
		t.Fatalf("handed-off connection unusable after Close: %v", err)
	}
	if string(after) != "after" {
		t.Fatalf("handed-off data = %q, want %q", after, "after")
	}
}

func TestStalledPeerTimesOutWithoutBlockingHealthyClient(t *testing.T) {
	base, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	config, _ := testTLS(t)
	const timeout = 250 * time.Millisecond
	ln := newListener(base, config, timeout, 1)
	defer ln.Close()

	acceptCh := make(chan acceptResult, 4)
	go func() {
		for {
			c, err := ln.Accept()
			acceptCh <- acceptResult{conn: c, err: err}
			if err != nil {
				return
			}
		}
	}()

	stalled, err := net.DialTimeout("tcp", base.Addr().String(), time.Second)
	if err != nil {
		t.Fatalf("dial stalled client: %v", err)
	}
	defer stalled.Close()

	healthy, err := net.DialTimeout("tcp", base.Addr().String(), time.Second)
	if err != nil {
		t.Fatalf("dial healthy client: %v", err)
	}
	defer healthy.Close()
	if _, err := healthy.Write([]byte("G")); err != nil {
		t.Fatalf("write healthy first byte: %v", err)
	}

	_ = stalled.SetReadDeadline(time.Now().Add(2 * time.Second))
	started := time.Now()
	var one [1]byte
	if n, err := stalled.Read(one[:]); err == nil || n > 0 {
		t.Fatalf("stalled peer read = (%d, %v), want closed connection", n, err)
	} else {
		var netErr net.Error
		if errors.As(err, &netErr) && netErr.Timeout() {
			t.Fatalf("stalled peer was not bounded by first-byte deadline: %v", err)
		}
	}
	if elapsed := time.Since(started); elapsed > 1500*time.Millisecond {
		t.Fatalf("stalled peer release took %v, timeout %v", elapsed, timeout)
	}

	select {
	case result := <-acceptCh:
		if result.err != nil {
			t.Fatalf("Accept healthy client: %v", result.err)
		}
		defer result.conn.Close()
		if _, ok := result.conn.(*tls.Conn); ok {
			t.Fatal("plain healthy client classified as TLS")
		}
		_ = result.conn.SetReadDeadline(time.Now().Add(2 * time.Second))
		got := make([]byte, 1)
		if _, err := io.ReadFull(result.conn, got); err != nil {
			t.Fatalf("read healthy first byte: %v", err)
		}
		if got[0] != 'G' {
			t.Fatalf("healthy first byte = %q, want %q", got[0], 'G')
		}
	case <-time.After(2 * time.Second):
		t.Fatal("healthy client was not accepted after stalled peer timed out")
	}
}

type observedListener struct {
	net.Listener
	accepted chan struct{}
}

func (l *observedListener) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if err == nil {
		l.accepted <- struct{}{}
	}
	return c, err
}

func TestClosedBeforeFirstByteReleasesSlotAndTracking(t *testing.T) {
	base, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	l := newListener(base, &tls.Config{MinVersion: tls.VersionTLS13}, time.Second, 2)
	defer l.Close()
	for i := 0; i < 4; i++ {
		c, err := net.Dial("tcp", l.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		_ = c.Close()
	}
	// An accepted application request acts as a barrier for the accept loop.
	c, err := net.Dial("tcp", l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if _, err := c.Write([]byte("G")); err != nil {
		t.Fatal(err)
	}
	conn, err := l.Accept()
	if err != nil {
		t.Fatal(err)
	}
	conn.Close()
	deadline := time.Now().Add(2 * time.Second)
	for {
		l.mu.Lock()
		n := len(l.pending)
		l.mu.Unlock()
		if n == 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d closed probes retained", n)
		}
		time.Sleep(5 * time.Millisecond)
	}
}
