package desktopcomponent_test

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	component "github.com/vrooli/vrooli/packages/desktop-component"
	"github.com/vrooli/vrooli/packages/desktop-component/releasetest"
)

func appTree(t *testing.T) string {
	t.Helper()
	tree := filepath.Join(t.TempDir(), "tree")
	for name, content := range map[string]string{
		".vrooli/service.json": `{"service":{"name":"alpha"},"components":{"api":{}}}`,
		"api/alpha-api":        "a program",
	} {
		path := filepath.Join(tree, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return tree
}

func appFacts() component.Entry {
	return component.Entry{Version: "1.0.0", Publisher: "Vrooli", ReleasedAt: "2026-12-01T00:00:00Z", OS: "linux", Arch: "amd64", License: "MIT"}
}

func packed(t *testing.T) (component.Entry, string) {
	t.Helper()
	archive := filepath.Join(t.TempDir(), "app.tar.gz")
	entry, err := component.PackApp(appTree(t), archive, appFacts())
	if err != nil {
		t.Fatal(err)
	}
	entry.ArtifactURL = "https://example.com/app"
	return entry, archive
}

func TestAnAppPackageComesBackAsItWas(t *testing.T) {
	entry, archive := packed(t)
	key := releasetest.NewKey(t)
	signed := key.Entry(t, entry)
	if err := signed.Verify(string(key.PublicPEM)); err != nil {
		t.Fatal(err)
	}
	if err := signed.Verify(string(releasetest.NewKey(t).PublicPEM)); err == nil {
		t.Fatal("another key was accepted")
	}
	dest := filepath.Join(t.TempDir(), "out")
	if err := entry.Unpack(context.Background(), archive, dest); err != nil {
		t.Fatal(err)
	}
	program := filepath.Join(dest, "api", "alpha-api")
	got, err := os.ReadFile(program)
	if err != nil || string(got) != "a program" {
		t.Fatalf("unpacked program = %q, %v", got, err)
	}
	// Windows file modes do not expose POSIX execute permissions.
	if runtime.GOOS != "windows" {
		info, err := os.Stat(program)
		if err != nil || info.Mode()&0o111 == 0 {
			t.Fatalf("the program cannot be run: %v, %v", info, err)
		}
	}
	if entry.Release() != "1.0.0-"+entry.SHA256[:12] {
		t.Fatalf("release = %q", entry.Release())
	}
}

func TestSignedPackageNamesItsEmptyDirectories(t *testing.T) {
	tree := appTree(t)
	names := []string{"a.b", "a/placeholder", "api/subfolder", "files/空"}
	for _, name := range names {
		if err := os.MkdirAll(filepath.Join(tree, name), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	archive := filepath.Join(t.TempDir(), "app.tar.gz")
	e, err := component.PackApp(tree, archive, appFacts())
	if err != nil || !slices.Equal(e.EmptyDirectories, names) {
		t.Fatalf("empty directories %v, %v", e.EmptyDirectories, err)
	}
	e.ArtifactURL = "https://example.invalid/app"
	key := releasetest.NewKey(t)
	signed := key.Entry(t, e)
	if err := signed.Verify(string(key.PublicPEM)); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(t.TempDir(), "test")
	if err := e.Unpack(t.Context(), archive, dest); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(dest, "a.b"), filepath.Join(dest, "a.c")); err != nil {
		t.Fatal(err)
	}
	if err := e.VerifyAppTree(dest); err == nil {
		t.Fatal("swapping an empty folder left the same file bytes but must change the tree")
	}
	signed.Entry.EmptyDirectories = []string{"a.c", "a/placeholder", "api/subfolder", "files/空"}
	if err := signed.Verify(string(key.PublicPEM)); err == nil {
		t.Fatal("the empty folder inventory was not signed")
	}
	for _, broken := range [][]string{{"../outside"}, {"a", "a"}, {"b", "a"}} {
		e.EmptyDirectories = broken
		if err := e.ValidateStagedApp(); err == nil {
			t.Fatalf("accepted directory list %v", broken)
		}
	}
}

func TestTheSameTreeGivesTheSamePackage(t *testing.T) {
	one, _ := packed(t)
	two, _ := packed(t)
	if one.SHA256 != two.SHA256 {
		t.Fatalf("%s and %s", one.SHA256, two.SHA256)
	}
}

func TestAnAppEntryNeedsItsFacts(t *testing.T) {
	for name, spoil := range map[string]func(*component.Entry){
		"no publisher":           func(e *component.Entry) { e.Publisher = "" },
		"no release time":        func(e *component.Entry) { e.ReleasedAt = "" },
		"local release time":     func(e *component.Entry) { e.ReleasedAt = "2026-12-01T00:00:00+02:00" },
		"id leaves the folder":   func(e *component.Entry) { e.ID, e.Owner = "../alpha", "../alpha" },
		"version is a path":      func(e *component.Entry) { e.Version = "../../1" },
		"another app's manifest": func(e *component.Entry) { e.ID, e.Owner = "beta", "beta" },
		"claims to keep nothing": func(e *component.Entry) { e.StateClass = component.StateStateless },
		"unknown kind":           func(e *component.Entry) { e.Kind = "plugin" },
		"larger than allowed":    func(e *component.Entry) { e.Size = component.MaxPackageBytes + 1 },
	} {
		t.Run(name, func(t *testing.T) {
			entry, _ := packed(t)
			spoil(&entry)
			if _, err := entry.CanonicalBytes(); err == nil {
				t.Fatal("accepted")
			}
		})
	}
}

// repack writes an archive with one more record and gives the entry its new
// facts, as somebody who can sign could.
func repack(t *testing.T, entry component.Entry, header tar.Header, content string) (component.Entry, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "bad.tar.gz")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	gz := gzip.NewWriter(file)
	archive := tar.NewWriter(gz)
	if header.Size == 0 {
		header.Size = int64(len(content))
	}
	if err := archive.WriteHeader(&header); err != nil {
		t.Fatal(err)
	}
	if _, err := archive.Write([]byte(content)); err != nil {
		t.Fatal(err)
	}
	_ = archive.Close() // An oversize claim is not followed by its bytes.
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(data)
	entry.SHA256, entry.Size = hex.EncodeToString(sum[:]), int64(len(data))
	return entry, path
}

func TestADangerousArchiveIsRefusedEvenWhenItIsSigned(t *testing.T) {
	entry, _ := packed(t)
	for name, header := range map[string]tar.Header{
		"leaves the folder": {Name: "../escaped", Mode: 0o644, Typeflag: tar.TypeReg},
		"absolute path":     {Name: "/escaped", Mode: 0o644, Typeflag: tar.TypeReg},
		"link":              {Name: "link", Linkname: "/etc/passwd", Typeflag: tar.TypeSymlink},
		"link inside":       {Name: "link", Linkname: "api", Typeflag: tar.TypeSymlink},
		"hard link":         {Name: "link", Linkname: "api/alpha-api", Typeflag: tar.TypeLink},
		"device":            {Name: "device", Typeflag: tar.TypeChar},
		"file too large":    {Name: "large", Mode: 0o644, Typeflag: tar.TypeReg, Size: 600 << 20},
	} {
		t.Run(name, func(t *testing.T) {
			bad, archive := repack(t, entry, header, "")
			parent := t.TempDir()
			dest := filepath.Join(parent, "out")
			if err := bad.Unpack(context.Background(), archive, dest); err == nil {
				t.Fatal("accepted")
			}
			// The look comes first: nothing at all was written.
			if left, err := os.ReadDir(parent); err != nil || len(left) != 0 {
				t.Fatalf("written before it was refused: %v, %v", left, err)
			}
		})
	}
}

func TestATreeThatDisagreesWithItsEntryIsRefused(t *testing.T) {
	entry, archive := packed(t)
	for name, spoil := range map[string]func(*component.Entry){
		"other tree": func(e *component.Entry) { e.TreeSHA256 = strings.Repeat("a", 64) },
		"other manifest": func(e *component.Entry) {
			e.Manifest = json.RawMessage(`{"service":{"name":"alpha"},"components":{"other":{}}}`)
		},
		"other release": func(e *component.Entry) { e.ReleasedAt = "2026-12-02T00:00:00Z" },
		"other size":    func(e *component.Entry) { e.Size++ },
	} {
		t.Run(name, func(t *testing.T) {
			bad := entry
			spoil(&bad)
			if err := bad.Unpack(context.Background(), archive, filepath.Join(t.TempDir(), "out")); err == nil {
				t.Fatal("accepted")
			}
		})
	}
}

func TestAPackageHoldsNoLinks(t *testing.T) {
	tree := appTree(t)
	if err := os.Symlink("alpha-api", filepath.Join(tree, "api", "link")); err != nil {
		t.Skip("this computer cannot make links")
	}
	if _, err := component.PackApp(tree, filepath.Join(t.TempDir(), "app.tar.gz"), appFacts()); err == nil {
		t.Fatal("a tree with a link was packed")
	}
}
