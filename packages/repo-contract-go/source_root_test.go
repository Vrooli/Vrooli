package repocontract

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestSourceCacheLayoutHelpers(t *testing.T) {
	home := "/home/u"
	if got, want := SourceCacheRoot(home), filepath.Join(home, ".vrooli", "src"); got != want {
		t.Fatalf("SourceCacheRoot = %q, want %q", got, want)
	}
	if got, want := SourceCacheDir(home, "abc123"), filepath.Join(home, ".vrooli", "src", "abc123"); got != want {
		t.Fatalf("SourceCacheDir = %q, want %q", got, want)
	}
	if got, want := SourceRootInCache(home, "abc123"), filepath.Join(home, ".vrooli", "src", "abc123", "Vrooli"); got != want {
		t.Fatalf("SourceRootInCache = %q, want %q", got, want)
	}
	if SourceCacheRoot("") != "" || SourceCacheDir("", "x") != "" || SourceRootInCache("", "x") != "" {
		t.Fatal("empty home must not resolve cache paths")
	}
}

func TestSourceDigestFromRoot(t *testing.T) {
	home := "/home/u"
	if got := SourceDigestFromRoot(home, SourceRootInCache(home, "abc123")); got != "abc123" {
		t.Fatalf("SourceDigestFromRoot = %q, want abc123", got)
	}
	for _, candidate := range []string{
		"",
		"/elsewhere/abc123/Vrooli",
		SourceCacheDir(home, "abc123"),
		SourceRootInCache(home, "abc123") + "/nested",
	} {
		if got := SourceDigestFromRoot(home, candidate); got != "" {
			t.Fatalf("SourceDigestFromRoot(%q) = %q, want empty", candidate, got)
		}
	}
}

func TestContractPath(t *testing.T) {
	if got, want := ContractPath("/repo"), filepath.Join("/repo", ".vrooli", "repo-contract.json"); got != want {
		t.Fatalf("ContractPath = %q, want %q", got, want)
	}
	if got := ContractPath("   "); got != "" {
		t.Fatalf("ContractPath(blank) = %q, want empty", got)
	}
}

func TestInReleaseSourceKnowsReleasesFromCheckouts(t *testing.T) {
	home, chosen, checkout := t.TempDir(), t.TempDir(), t.TempDir()
	write := func(content string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Join(home, ".vrooli"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(home, ".vrooli", ReleaseReceiptFile), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	app := filepath.Join("scenarios", "demo")
	if !InReleaseSource(home, filepath.Join(SourceRootInCache(home, "abc"), app)) {
		t.Error("the release cache is not known as a release")
	}
	if InReleaseSource(home, filepath.Join(chosen, app)) {
		t.Error("a folder without a receipt was called a release")
	}
	receipt, err := json.Marshal(map[string]string{"source_root": chosen})
	if err != nil {
		t.Fatal(err)
	}
	write(string(receipt))
	if !InReleaseSource(home, filepath.Join(chosen, app)) {
		t.Error("a release in a chosen folder is not known")
	}
	for name, path := range map[string]string{"checkout": filepath.Join(checkout, app), "sibling": chosen + "-other", "runtime home": filepath.Join(home, ".vrooli", "data"), "empty": ""} {
		if InReleaseSource(home, path) {
			t.Errorf("%s was called a release", name)
		}
	}
	write("not json")
	if InReleaseSource(home, filepath.Join(chosen, app)) {
		t.Error("a damaged receipt named a release")
	}
}
