package main

import (
	"net"
	"os"
	"path/filepath"
	"testing"
)

func TestCheckLifecycleControlSocket(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "control.sock")

	if err := checkLifecycleControlSocket(path); err == nil {
		t.Fatal("missing control socket passed health check")
	}
	if err := os.WriteFile(path, []byte("not a socket"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := checkLifecycleControlSocket(path); err == nil {
		t.Fatal("regular file passed control socket health check")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}

	listener, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	if err := os.Chmod(path, 0600); err != nil {
		t.Fatal(err)
	}
	if err := checkLifecycleControlSocket(path); err != nil {
		t.Fatalf("valid private control socket failed health check: %v", err)
	}
	if err := os.Chmod(path, 0666); err != nil {
		t.Fatal(err)
	}
	if err := checkLifecycleControlSocket(path); err == nil {
		t.Fatal("socket with group/other permissions passed health check")
	}

	if err := os.Chmod(dir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := checkLifecycleControlSocket(path); err == nil {
		t.Fatal("socket in a non-private directory passed health check")
	}
}
