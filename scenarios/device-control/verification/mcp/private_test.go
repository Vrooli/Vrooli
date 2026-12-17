package main

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestPrivateClientStorage(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "private evidence")
	if err := makePrivateDir(dir); err != nil {
		t.Fatal(err)
	}
	if makePrivateDir(dir) == nil {
		t.Fatal("reused occupied CI directory")
	}
	file := filepath.Join(dir, "session.json")
	if err := writePrivate(file, []byte("test")); err != nil {
		t.Fatal(err)
	}
	if err := writePrivate(file, []byte("replacement")); !errors.Is(err, os.ErrExist) {
		t.Fatalf("overwrote session: %v", err)
	}
	b, err := readBounded(file, 4, true)
	if err != nil || string(b) != "test" {
		t.Fatal("owner cannot recover private session", err)
	}
	if runtime.GOOS != "windows" {
		if err := os.Chmod(file, 0o640); err != nil {
			t.Fatal(err)
		}
	} else {
		// A new regular file inherits the calling account's ACL. Inheritance
		// alone is insufficient for a buyer proof.
		file = filepath.Join(t.TempDir(), "inherited.json")
		if err := os.WriteFile(file, []byte("test"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := readBounded(file, 4, true); err == nil {
		t.Fatal("accepted an unprotected proof")
	}
}
