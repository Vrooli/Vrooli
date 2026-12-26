package library

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseURI(t *testing.T) {
	cases := []struct {
		uri      string
		scheme   string
		scenario string
		class    string
		subpath  string
		path     string
	}{
		{"file:///tmp/a.mp4", "file", "", "", "", "/tmp/a.mp4"},
		{"storage://video-studio/data/media/ab/hash.mp4", "storage", "video-studio", "data", "media/ab/hash.mp4", ""},
		{"asset://asset-123", "asset", "", "", "", "asset-123"},
		{"remote://youtube/abc", "remote", "", "", "", "youtube/abc"},
	}
	for _, tc := range cases {
		got, err := ParseURI(tc.uri)
		if err != nil {
			t.Fatalf("ParseURI(%q): %v", tc.uri, err)
		}
		if got.Scheme != tc.scheme || got.Scenario != tc.scenario || got.Class != tc.class || got.Subpath != tc.subpath || got.Path != tc.path {
			t.Fatalf("ParseURI(%q) = %+v", tc.uri, got)
		}
	}
	for _, bad := range []string{"", "/tmp/no-scheme.mp4", "storage://only-scenario", "storage://scenario/class", "https://example.com/x.mp4", "file://host/path"} {
		if _, err := ParseURI(bad); err == nil {
			t.Fatalf("ParseURI(%q) expected error", bad)
		}
	}
}

func TestStoreCopyDedupesAndResolves(t *testing.T) {
	root := t.TempDir()
	srcDir := t.TempDir()
	src := filepath.Join(srcDir, "clip.mp4")
	if err := os.WriteFile(src, []byte("hello video bytes"), 0o644); err != nil {
		t.Fatal(err)
	}
	r, err := NewResolver(SelfScenario)
	if err != nil {
		t.Fatal(err)
	}
	r = r.WithRootOverride(root)
	first, err := r.StoreCopy(src, "media")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(first.URI, "storage://video-studio/data/media/") {
		t.Fatalf("unexpected URI: %s", first.URI)
	}
	if first.SizeBytes != int64(len("hello video bytes")) {
		t.Fatalf("size = %d", first.SizeBytes)
	}
	if _, err := os.Stat(first.Path); err != nil {
		t.Fatalf("stored file missing: %v", err)
	}
	second, err := r.StoreCopy(src, "media")
	if err != nil {
		t.Fatal(err)
	}
	if second.URI != first.URI || second.Path != first.Path {
		t.Fatalf("dedupe mismatch: %+v vs %+v", first, second)
	}
	resolved, err := r.ResolveURI(first.URI)
	if err != nil {
		t.Fatal(err)
	}
	if resolved != first.Path {
		t.Fatalf("ResolveURI = %q, want %q", resolved, first.Path)
	}
}

func TestResolveNonLocal(t *testing.T) {
	r, err := NewResolver(SelfScenario)
	if err != nil {
		t.Fatal(err)
	}
	for _, uri := range []string{"asset://abc", "remote://x/y"} {
		if _, err := r.ResolveURI(uri); !IsNonLocal(err) {
			t.Fatalf("ResolveURI(%q) err = %v, want ErrNonLocal", uri, err)
		}
	}
}

func IsNonLocal(err error) bool {
	return err != nil && strings.Contains(err.Error(), ErrNonLocal.Error())
}
