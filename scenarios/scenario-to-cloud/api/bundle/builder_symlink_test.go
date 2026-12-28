package bundle

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCollectIncludedPathsSkipsExternalSymlinks(t *testing.T) {
	root := t.TempDir()
	docs := filepath.Join(root, "docs")
	if err := os.MkdirAll(docs, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(docs, "local.md"), []byte("local"), 0o644); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "outside.md")
	if err := os.WriteFile(outside, []byte("outside"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(docs, "external.md")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("local.md", filepath.Join(docs, "internal.md")); err != nil {
		t.Fatal(err)
	}
	collector := newIncludedPathCollector(root, MiniBundleSpec{IncludeRoots: []string{"docs"}})
	if err := collector.visitRoot("docs"); err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, p := range collector.paths {
		got[p] = true
	}
	if got["docs/external.md"] {
		t.Fatal("bundle included an external absolute symlink")
	}
	if !got["docs/local.md"] || !got["docs/internal.md"] {
		t.Fatalf("bundle lost repository content: %v", collector.paths)
	}
}
