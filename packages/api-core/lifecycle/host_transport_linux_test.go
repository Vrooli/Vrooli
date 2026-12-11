//go:build linux

package lifecycle

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestHostLifecycleDialRejectsDifferentPeerAndSymlink(t *testing.T) {
	path := shortUnixSocketPath(t)
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Net: "unix", Name: path})
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	if err := os.Chmod(path, 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if conn, err := dialHostLifecycle(ctx, path, uint32(os.Geteuid()), os.Getpid()); err != nil {
		t.Fatalf("native peer was rejected: %v", err)
	} else {
		_ = conn.Close()
	}
	if conn, err := dialHostLifecycle(ctx, path, uint32(os.Geteuid()), os.Getpid()+1); err == nil {
		_ = conn.Close()
		t.Fatal("accepted the wrong owner PID")
	}
	alias := filepath.Join(filepath.Dir(path), "alias.sock")
	if err := os.Symlink(path, alias); err != nil {
		t.Fatal(err)
	}
	if conn, err := dialHostLifecycle(ctx, alias, uint32(os.Geteuid()), os.Getpid()); err == nil {
		_ = conn.Close()
		t.Fatal("accepted a socket alias")
	}
}

func TestHostLifecycleListenerRejectsUnprivilegedPeer(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("requires an unprivileged fixture process")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	path := shortUnixSocketPath(t)
	listener, err := listenHostLifecycle(ctx, path, uint32(os.Geteuid()))
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	admitted := make(chan bool, 1)
	go func() {
		conn, err := listener.Accept()
		if conn != nil {
			_ = conn.Close()
		}
		admitted <- err == nil
	}()
	conn, err := (&net.Dialer{}).DialContext(ctx, "unix", path)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	deadline, _ := ctx.Deadline()
	_ = conn.SetReadDeadline(deadline)
	if _, err := conn.Read(make([]byte, 1)); err == nil || ctx.Err() != nil {
		t.Fatalf("unprivileged peer was not promptly dropped: %v", err)
	}
	_ = listener.Close()
	if <-admitted {
		t.Fatal("unprivileged peer was admitted")
	}
}

func shortUnixSocketPath(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "api-core-")
	if err != nil {
		t.Fatalf("create short Unix socket fixture dir: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return filepath.Join(dir, "host.sock")
}
