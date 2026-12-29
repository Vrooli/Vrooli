package storage

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestTreeDigestBindsNamesContentsAndEmptyDirectories(t *testing.T) {
	root := t.TempDir()
	id := func() [32]byte {
		t.Helper()
		got, err := TreeDigest(t.Context(), root)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	write := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("first", "A")
	write("last", "B")
	before := id()
	write("first", "B")
	write("last", "A")
	if id() == before {
		t.Fatal("swapping equal-length files kept the same identity")
	}
	empty := filepath.Join(root, "空")
	if err := os.Mkdir(empty, 0o700); err != nil {
		t.Fatal(err)
	}
	directory := id()
	if err := os.Remove(empty); err != nil {
		t.Fatal(err)
	}
	if id() == directory {
		t.Fatal("loss of an empty folder was invisible")
	}
	write("空", "")
	if id() == directory {
		t.Fatal("a zero-byte file matched an empty folder")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := TreeDigest(ctx, root); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled inventory returned %v", err)
	}
}

func TestTreeDigestNeverReadsThroughALink(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(t.TempDir(), "left alone")
	if err := os.Symlink(target, filepath.Join(root, "link")); err != nil {
		t.Skip("links unavailable")
	}
	missing, err := TreeDigest(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte("other app"), 0o600); err != nil {
		t.Fatal(err)
	}
	if now, err := TreeDigest(t.Context(), root); err != nil || now != missing {
		t.Fatalf("link changed when its target did, %v", err)
	}
}
