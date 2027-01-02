package main

import (
	"os"
	"path/filepath"
	"testing"
)

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestWorksSlug(t *testing.T) {
	cases := map[string]string{
		"Landing Page Redesign": "landing-page-redesign",
		"  v2 / Hero.png ":      "v2-hero-png",
		"already-clean":         "already-clean",
		"":                      "",
	}
	for in, want := range cases {
		if got := worksSlug(in); got != want {
			t.Errorf("worksSlug(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestResolveEntry(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "index.html"), "<html></html>")
	entry, media, err := resolveEntry(dir, "")
	if err != nil || entry != "index.html" || media != "html" {
		t.Fatalf("index detection = %q/%q/%v", entry, media, err)
	}

	only := t.TempDir()
	writeFile(t, filepath.Join(only, "hero.png"), "not really a png")
	entry, media, err = resolveEntry(only, "")
	if err != nil || entry != "hero.png" || media != "image" {
		t.Fatalf("image detection = %q/%q/%v", entry, media, err)
	}

	empty := t.TempDir()
	if _, _, err := resolveEntry(empty, ""); err == nil {
		t.Fatal("empty folder must not resolve an entry")
	}
	if _, _, err := resolveEntry(dir, "missing.html"); err == nil {
		t.Fatal("an explicit missing entry must error")
	}
}

func TestHashDirTracksContentAndIgnoresConfig(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "index.html"), "<html>one</html>")
	writeFile(t, filepath.Join(dir, "work.json"), `{"title":"One"}`)
	first, err := hashDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	// A config-only change does not alter the source hash.
	writeFile(t, filepath.Join(dir, "work.json"), `{"title":"Two"}`)
	again, _ := hashDir(dir)
	if first != again {
		t.Fatal("work.json must not affect the source hash")
	}
	// A source change does.
	writeFile(t, filepath.Join(dir, "index.html"), "<html>two</html>")
	changed, _ := hashDir(dir)
	if first == changed {
		t.Fatal("a source change must alter the hash")
	}
	// Noise files are ignored.
	writeFile(t, filepath.Join(dir, ".DS_Store"), "junk")
	writeFile(t, filepath.Join(dir, "node_modules", "x.js"), "junk")
	afterNoise, _ := hashDir(dir)
	if changed != afterNoise {
		t.Fatal("archive noise must not affect the hash")
	}
}

func TestCopyTreeDescendsWrapperAndSkipsJunk(t *testing.T) {
	src := t.TempDir()
	writeFile(t, filepath.Join(src, "export", "__MACOSX", "._x"), "junk")
	writeFile(t, filepath.Join(src, "export", ".DS_Store"), "junk")
	writeFile(t, filepath.Join(src, "export", "index.html"), "<html>ok</html>")
	dst := filepath.Join(t.TempDir(), "work")
	if err := copyTree(src, dst); err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(filepath.Join(dst, "index.html"))
	if err != nil || string(body) != "<html>ok</html>" {
		t.Fatalf("index.html not copied: %q %v", body, err)
	}
	if _, err := os.Stat(filepath.Join(dst, "__MACOSX")); err == nil {
		t.Fatal("__MACOSX must be skipped")
	}
	if _, err := os.Stat(filepath.Join(dst, ".DS_Store")); err == nil {
		t.Fatal(".DS_Store must be skipped")
	}
}

func TestWorksIndexRoundTrip(t *testing.T) {
	root := t.TempDir()
	idx, err := loadWorksIndex(root)
	if err != nil || len(idx.Works) != 0 {
		t.Fatalf("fresh index = %+v %v", idx, err)
	}
	idx.Works["landing"] = worksIndexEntry{WorkID: "abc", Label: "v2", Hash: "deadbeef"}
	if err := saveWorksIndex(root, idx); err != nil {
		t.Fatal(err)
	}
	back, err := loadWorksIndex(root)
	if err != nil || back.Works["landing"].WorkID != "abc" || back.Works["landing"].Hash != "deadbeef" {
		t.Fatalf("round trip = %+v %v", back, err)
	}
}
