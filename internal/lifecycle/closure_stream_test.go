package lifecycle

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// The streamed watch must match the buffered digest, including inputs larger
// than a buffer and a same-length rewrite with its original mtime restored.
func TestClosureFingerprintStreamsAllBytes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tool")
	data := bytes.Repeat([]byte("abc"), 100000)
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	original, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	check := func(want []byte) {
		t.Helper()
		got, err := newClosureFingerprinter(defaultHostProbeDeps()).digest(path)
		if err != nil || got != fmt.Sprintf("%x", sha256.Sum256(want)) {
			t.Fatalf("streamed digest %q, %v", got, err)
		}
	}
	check(data)
	data[len(data)-1]++
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, original.ModTime(), original.ModTime()); err != nil {
		t.Fatal(err)
	}
	check(data)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if _, err := newClosureFingerprinter(defaultHostProbeDeps()).digest(path); !os.IsNotExist(err) {
		t.Fatalf("missing input: %v", err)
	}
	// A host override must still supply data even if no native file exists.
	deps := defaultHostProbeDeps()
	deps.readFile = func(string) ([]byte, error) { return data, nil }
	got, err := newClosureFingerprinter(deps).digest(path)
	if err != nil || got != fmt.Sprintf("%x", sha256.Sum256(data)) {
		t.Fatalf("injected digest %q, %v", got, err)
	}
}
