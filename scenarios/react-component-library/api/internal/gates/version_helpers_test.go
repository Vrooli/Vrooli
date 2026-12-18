package gates

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// authoredVersionCases is the table the jsdom story spec also reads
// (library/story-scope.spec.ts), so the spec's scope and the gates' scope are
// one rule with one set of cases.
type authoredVersionCases struct {
	Cases []struct {
		Name      string `json:"name"`
		Path      string `json:"path"`
		Manifest  any    `json:"manifest"`
		Authored  bool   `json:"authored"`
		TSApplies *bool  `json:"tsApplies"`
	} `json:"cases"`
}

func TestIsAuthoredVersionMatchesTheSharedCases(t *testing.T) {
	var table authoredVersionCases
	readJSON(t, filepath.Join(testRepoRoot(t), "scenarios", "react-component-library", "library", "authored-version-cases.json"), &table)
	if len(table.Cases) == 0 {
		t.Fatal("no shared cases")
	}
	for _, c := range table.Cases {
		t.Run(c.Name, func(t *testing.T) {
			root := t.TempDir()
			versionDir := filepath.Dir(filepath.Join(root, filepath.FromSlash(c.Path)))
			if err := os.MkdirAll(versionDir, 0o755); err != nil {
				t.Fatal(err)
			}
			manifest := filepath.Join(filepath.Dir(filepath.Dir(versionDir)), "component.json")
			switch value := c.Manifest.(type) {
			case nil:
				// No manifest on disk.
			case string:
				// "unreadable": present, but not JSON.
				if err := os.WriteFile(manifest, []byte("{not json"), 0o644); err != nil {
					t.Fatal(err)
				}
			default:
				data, err := json.Marshal(value)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(manifest, data, 0o644); err != nil {
					t.Fatal(err)
				}
			}
			if got := isAuthoredVersion(filepath.Join(root, filepath.FromSlash(c.Path))); got != c.Authored {
				t.Fatalf("isAuthoredVersion(%s) = %v, want %v", c.Path, got, c.Authored)
			}
		})
	}
}
