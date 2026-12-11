package ai

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// backendsDocPath locates docs/reference/backends.md from the package directory
// (api/internal/ai → ../../../docs/reference/backends.md). go test runs each
// package in its own directory; runtime.Caller is not used because -trimpath
// (which test-genie passes) rewrites it to a module-relative path.
func backendsDocPath(t *testing.T) string {
	t.Helper()
	return packageRelative(t, "..", "..", "..", "docs", "reference", "backends.md")
}

// packageRelative joins parts onto the absolute package directory.
func packageRelative(tb testing.TB, parts ...string) string {
	tb.Helper()
	dir, err := filepath.Abs(".")
	if err != nil {
		tb.Fatalf("resolve package directory: %v", err)
	}
	return filepath.Clean(filepath.Join(append([]string{dir}, parts...)...))
}

func extractGeneratedSection(t *testing.T, doc string) string {
	t.Helper()
	begin := markerIndex(doc, HostToolMatrixBeginPrefix, HostToolMatrixLegacyBegin)
	end := markerIndex(doc, HostToolMatrixEndMarker, HostToolMatrixLegacyEnd)
	if begin < 0 || end < 0 || end < begin {
		t.Fatalf("backends.md is missing the generated host-tool-matrix markers")
	}
	lineEnd := strings.Index(doc[begin:], "\n")
	if lineEnd < 0 {
		t.Fatalf("backends.md generated marker has no body")
	}
	return strings.TrimSpace(doc[begin+lineEnd+1 : end])
}

// TestBackendsDocHostToolMatrixUpToDate fails the build when backends.md drifts
// from providerSpecs(). Regenerate with `make backends-doc` (UPDATE_BACKENDS_DOC=1).
func TestBackendsDocHostToolMatrixUpToDate(t *testing.T) {
	path := backendsDocPath(t)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read backends.md: %v", err)
	}
	doc := string(data)
	want := strings.TrimSpace(RenderHostToolMatrix())
	sourceHash, err := backendsDocSourceDigest()
	if err != nil {
		t.Fatalf("hash provider sources: %v", err)
	}
	blockHash := sha256.Sum256([]byte(want))
	marker := fmt.Sprintf("%s source=api/internal/ai source_sha256=%s block_sha256=%x -->", HostToolMatrixBeginPrefix, sourceHash, blockHash)

	if os.Getenv("UPDATE_BACKENDS_DOC") == "1" {
		begin := markerIndex(doc, HostToolMatrixBeginPrefix, HostToolMatrixLegacyBegin)
		end := markerIndex(doc, HostToolMatrixEndMarker, HostToolMatrixLegacyEnd)
		if begin < 0 || end < 0 || end < begin {
			t.Fatalf("backends.md is missing the generated host-tool-matrix markers")
		}
		endMarker := HostToolMatrixEndMarker
		if strings.HasPrefix(doc[end:], HostToolMatrixLegacyEnd) {
			endMarker = HostToolMatrixLegacyEnd
		}
		updated := doc[:begin] + marker + "\n" + want + "\n" + endMarker + doc[end+len(endMarker):]
		if err := os.WriteFile(path, []byte(updated), 0o644); err != nil {
			t.Fatalf("write backends.md: %v", err)
		}
		t.Log("regenerated host-tool matrix in backends.md")
		return
	}

	got := extractGeneratedSection(t, doc)
	if got != want || !strings.Contains(doc, marker) {
		t.Fatalf("backends.md host-tool matrix is stale; run `make backends-doc`.\n--- got ---\n%s\n--- want ---\n%s", got, want)
	}
}

func markerIndex(doc, current, legacy string) int {
	if index := strings.Index(doc, current); index >= 0 {
		return index
	}
	return strings.Index(doc, legacy)
}

func backendsDocSourceDigest() (string, error) {
	entries, err := os.ReadDir(".")
	if err != nil {
		return "", err
	}
	var names []string
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		if !entry.Type().IsRegular() {
			return "", fmt.Errorf("source entry %q is not a regular file", entry.Name())
		}
		names = append(names, entry.Name())
	}
	sort.Strings(names)
	if len(names) == 0 || len(names) > 128 {
		return "", fmt.Errorf("provider source set has %d files; generated-block bound is 1–128", len(names))
	}
	digest := sha256.New()
	for _, name := range names {
		data, err := os.ReadFile(name)
		if err != nil {
			return "", err
		}
		if len(data) > 1<<20 {
			return "", fmt.Errorf("provider source %q exceeds the 1 MiB generated-block bound", name)
		}
		_, _ = digest.Write([]byte(name))
		_, _ = digest.Write([]byte{0})
		_, _ = digest.Write(data)
		_, _ = digest.Write([]byte{0})
	}
	return fmt.Sprintf("%x", digest.Sum(nil)), nil
}
