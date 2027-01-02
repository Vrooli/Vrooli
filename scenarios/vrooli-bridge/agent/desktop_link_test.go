package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/vrooli/platform-go/nodestate"
	"vrooli-bridge/agent/internal/cpverify"
)

// One authenticated HTTP/2 stream must carry concurrent event and report
// traffic without running a second node or opening an inbound port.
func TestDesktopLink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix socket")
	}
	root, err := os.MkdirTemp("", "link-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(root)
	pub, key, _ := ed25519.GenerateKey(rand.Reader)
	verifier, _ := cpverify.NewVerifier(pub)
	tr := &desktopTransport{}
	ctx := t.Context()
	if err = tr.listen(ctx, root, "paired", verifier, log.New(io.Discard, "", 0)); err != nil {
		t.Fatal(err)
	}
	connect := func(node string) net.Conn {
		t.Helper()
		c, err := net.DialTimeout("unix", filepath.Join(root, linkSocket), time.Second)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.Close() })
		c.SetDeadline(time.Now().Add(3 * time.Second))
		var nonce [32]byte
		if _, err = io.ReadFull(c, nonce[:]); err != nil {
			t.Fatal(err)
		}
		if _, err = c.Write(ed25519.Sign(key, nodestate.DesktopLinkProof(node, nonce))); err != nil {
			t.Fatal(err)
		}
		return c
	}
	wrong := connect("another")
	if _, err = wrong.Read(make([]byte, 1)); err != io.EOF {
		t.Fatalf("other enrollment was not closed: %v", err)
	}
	c := connect("paired")
	var p http.Protocols
	p.SetUnencryptedHTTP2(true)
	srv := &http.Server{Protocols: &p, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.ProtoMajor != 2 {
			t.Error("expected HTTP/2")
		}
		if r.URL.Path == "/events" {
			w.(http.Flusher).Flush()
			<-r.Context().Done()
			return
		}
		w.WriteHeader(204)
	})}
	notify := make(chan struct{})
	go func() { srv.Serve(&testListener{c, notify}) }()
	defer srv.Close()
	defer close(notify)
	for deadline := time.Now().Add(2 * time.Second); tr.conn.Load() == nil; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("link was not accepted")
		}
	}
	client := &http.Client{Transport: tr, Timeout: 2 * time.Second}
	held, err := client.Get("http://bridge/events")
	if err != nil {
		t.Fatal(err)
	}
	defer held.Body.Close()
	res, err := client.Get("http://bridge/receipt")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 204 {
		t.Fatalf("unexpected status %d", res.StatusCode)
	}
	c.Close()
	for deadline := time.Now().Add(time.Second); tr.conn.Load() != nil; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("transport stayed attached")
		}
	}
}

type testListener struct {
	net.Conn
	done chan struct{}
}

func (l *testListener) Accept() (net.Conn, error) {
	if c := l.Conn; c != nil {
		l.Conn = nil
		return c, nil
	}
	<-l.done
	return nil, net.ErrClosed
}
func (l *testListener) Close() error   { return nil }
func (l *testListener) Addr() net.Addr { return &net.UnixAddr{Name: "bridge", Net: "unix"} }
