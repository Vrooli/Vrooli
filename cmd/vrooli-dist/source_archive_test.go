package main

import (
	"archive/tar"
	"compress/gzip"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReleaseSourcePrefixesOnlyMemberNames(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "app"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module example.org/trial\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	other := t.TempDir()
	if err := os.WriteFile(filepath.Join(other, "private"), []byte("outside tree"), 0o600); err != nil {
		t.Fatal(err)
	}
	links := map[string]string{"app/alias": "../go.mod", "app/missing": "generated", "external": other}
	for name, target := range links {
		if err := os.Symlink(target, filepath.Join(root, name)); err != nil {
			t.Fatal(err)
		}
	}
	out := filepath.Join(t.TempDir(), "source.tar.gz")
	selection := "app/alias\x00app/missing\x00external\x00deleted\x00go.mod\x00"
	if err := writeReleaseSource(root, out, strings.NewReader(selection)); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(out)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	for _, name := range []string{"app/alias", "app/missing", "external", "go.mod"} {
		h, err := tr.Next()
		if err != nil || h.Name != "Vrooli/"+name {
			t.Fatalf("member %s: %v %v", name, h, err)
		}
		if target, ok := links[name]; ok {
			if h.Typeflag != tar.TypeSymlink || h.Linkname != target || h.Size != 0 {
				t.Fatalf("rewritten or dereferenced link: %+v", h)
			}
		} else if data, err := io.ReadAll(tr); err != nil || string(data) != "module example.org/trial\n" {
			t.Fatalf("go.mod = %q, %v", data, err)
		}
	}
	if h, err := tr.Next(); err != io.EOF {
		t.Fatalf("unexpected archive member %+v, %v", h, err)
	}
	// A previously tracked directory can now be a link outside the checkout.
	// Even an explicitly listed child must never be read through it.
	bad := filepath.Join(t.TempDir(), "bad.tar.gz")
	if err := writeReleaseSource(root, bad, strings.NewReader(selection+"external/private\x00")); err == nil {
		t.Fatal("archived a path through an external link")
	}
	if _, err := os.Lstat(bad); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("failed archive left behind: %v", err)
	}
}
