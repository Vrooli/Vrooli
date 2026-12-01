package components

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// The preview bundler, the revision fold and the lock generator share one rule
// for which release a draft's <Asset>/<major> import means; the JS lock
// generator's test reads the same table.
func TestActiveReleaseOnMajorMatchesTheSharedCases(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "library", "dependency-resolution-cases.json"))
	if err != nil {
		t.Fatal(err)
	}
	var table struct {
		Cases []struct {
			Name        string   `json:"name"`
			Directories []string `json:"directories"`
			Deprecated  []string `json:"deprecated"`
			Evicted     []string `json:"evicted"`
			Major       int      `json:"major"`
			Want        *string  `json:"want"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(raw, &table); err != nil {
		t.Fatal(err)
	}
	if len(table.Cases) == 0 {
		t.Fatal("the shared dependency-resolution table is empty")
	}
	for _, tc := range table.Cases {
		got, ok := ActiveReleaseOnMajor(tc.Directories, tc.Deprecated, tc.Evicted, tc.Major)
		switch {
		case tc.Want == nil && ok:
			t.Errorf("%s: got %q, want none", tc.Name, got)
		case tc.Want != nil && (!ok || got != *tc.Want):
			t.Errorf("%s: got %q (%v), want %q", tc.Name, got, ok, *tc.Want)
		}
	}
}

func TestResolveImportedReleaseFreezesReleasesAndDerivesDrafts(t *testing.T) {
	asset := t.TempDir()
	for _, version := range []string{"1.0.8", "1.0.12", "1.0.13-draft.1"} {
		if err := os.MkdirAll(filepath.Join(asset, "versions", version), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if got := ResolveImportedRelease("2.0.0", asset, 1, "1.0.8"); got != "1.0.8" {
		t.Errorf("a released importer is frozen on its lock's pin, got %q", got)
	}
	if got := ResolveImportedRelease("2.0.1-draft.1", asset, 1, "1.0.8"); got != "1.0.12" {
		t.Errorf("a draft follows the active release, not its stale lock, got %q", got)
	}
	if got := ResolveImportedRelease("2.0.1-draft.1", asset, 3, "3.0.0"); got != "3.0.0" {
		t.Errorf("with no active release on the major a draft keeps its lock's pin, got %q", got)
	}
}
