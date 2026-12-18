package repocontract

import (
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
