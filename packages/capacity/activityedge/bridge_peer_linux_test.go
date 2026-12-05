//go:build linux

package activityedge

import (
	"io"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestBridgePeerRequiresExactActivityEdgePIDAndOwnerUID(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "activity-peer-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "peer.sock")
	listener, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	clientDone := make(chan net.Conn, 1)
	go func() { c, _ := net.Dial("unix", path); clientDone <- c }()
	server, err := listener.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	client := <-clientDone
	if client == nil {
		t.Fatal("client connection was not created")
	}
	defer client.Close()
	if err := authorizeUnixPeer(server, os.Getpid(), os.Getuid()); err != nil {
		t.Fatalf("exact edge identity rejected: %v", err)
	}
	if err := authorizeUnixPeer(server, os.Getpid()+1, os.Getuid()); err == nil {
		t.Fatal("different process was accepted as activity edge")
	}
	if err := authorizeUnixPeer(server, os.Getpid(), os.Getuid()+1); err == nil {
		t.Fatal("different owner UID was accepted as activity edge")
	}
}

func TestBridgeForwardsBackendEOFEvenWhileClientCanWrite(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "activity-bridge-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	client, edge := bridgeTestConnectionPair(t, "unix", filepath.Join(dir, "bridge.sock"))
	backend, upstream := bridgeTestConnectionPair(t, "tcp", "127.0.0.1:0")
	done := make(chan struct{})
	go func() {
		defer close(done)
		relayBridge(edge, backend, edge)
	}()
	t.Cleanup(func() {
		_ = client.Close()
		_ = edge.Close()
		_ = backend.Close()
		select {
		case <-done:
		case <-time.After(time.Second):
			t.Error("private relay did not exit")
		}
	})
	if _, err := io.WriteString(upstream, "completed response"); err != nil {
		t.Fatal(err)
	}
	if err := upstream.Close(); err != nil {
		t.Fatal(err)
	}
	if err := client.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if body, err := io.ReadAll(client); err != nil || string(body) != "completed response" {
		t.Fatalf("response before backend EOF = %q, error = %v", body, err)
	}
}

func bridgeTestConnectionPair(t *testing.T, network, addr string) (net.Conn, net.Conn) {
	t.Helper()
	listener, err := net.Listen(network, addr)
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	client, err := net.Dial(network, listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })
	server, err := listener.Accept()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = server.Close() })
	return client, server
}
