package components

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// The Go recorder and the JS generator share one table of which release files
// are immutable bytes; generate-release-hashes.test.mjs reads the same file.
func TestIsAuthoredReleaseFileMatchesTheSharedCases(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "library", "release-file-cases.json"))
	if err != nil {
		t.Fatal(err)
	}
	var table struct {
		Cases []struct {
			Name    string `json:"name"`
			Tracked bool   `json:"tracked"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(raw, &table); err != nil {
		t.Fatal(err)
	}
	if len(table.Cases) == 0 {
		t.Fatal("the shared release-file table is empty")
	}
	for _, tc := range table.Cases {
		if got := IsAuthoredReleaseFile(tc.Name); got != tc.Tracked {
			t.Errorf("IsAuthoredReleaseFile(%q) = %v, want %v", tc.Name, got, tc.Tracked)
		}
		nested := "components/Card/versions/1.0.0/" + tc.Name
		if got := IsAuthoredReleaseFile(nested); got != tc.Tracked {
			t.Errorf("IsAuthoredReleaseFile(%q) = %v, want %v", nested, got, tc.Tracked)
		}
	}
}
