package main

import (
	"crypto/sha256"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"audio-tools/cmd/rank-models/shortlist"
)

func TestLocalEvidenceDetectsChangedBytesAndOutOfScopeFiles(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "results.json")
	data := []byte(`{"edits":8}`)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	fileURL := func(path string) string {
		path = filepath.ToSlash(path)
		if runtime.GOOS == "windows" {
			path = "/" + path
		}
		return (&url.URL{Scheme: "file", Path: path}).String()
	}
	rows := []shortlist.ShortlistEvidence{
		{ModelID: "local", ResultsURL: fileURL(path), ResultsRevision: fmt.Sprintf("sha256:%x", sha256.Sum256(data))},
		{ModelID: "public", ResultsURL: "https://example.com/results", ResultsRevision: "publisher revision"},
	}
	if count, err := verifyLocalEvidence(root, rows); err != nil || count != 1 {
		t.Fatalf("verified %d rows: %v", count, err)
	}
	if err := os.WriteFile(path, []byte(`{"edits":0}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := verifyLocalEvidence(root, rows); err == nil || !strings.Contains(err.Error(), "differs from results_revision") {
		t.Fatalf("accepted modified benchmark evidence: %v", err)
	}
	rows[0].ResultsURL = fileURL(filepath.Join(t.TempDir(), "other.json"))
	if _, err := verifyLocalEvidence(root, rows); err == nil || !strings.Contains(err.Error(), "outside the evidence root") {
		t.Fatalf("accepted an out-of-scope path: %v", err)
	}
}
