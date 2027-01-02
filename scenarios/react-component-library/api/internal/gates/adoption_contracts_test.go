package gates

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEvidenceFreshnessHonorsPinnedVersion(t *testing.T) {
	root := t.TempDir()
	component := filepath.Join(root, "scenarios", "react-component-library", "library", "components", "Button")
	for _, version := range []string{"2.2.14", "2.2.17"} {
		dir := filepath.Join(component, "versions", version)
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "story.json"), []byte("{}"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(component, "component.json"), []byte(`{"libraryId":"react-component-library:Button","catalogId":"controls.button"}`), 0600); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE component_test_reports (root_library_id TEXT, root_version TEXT, source_revision TEXT, created_at TEXT)`); err != nil {
		t.Fatal(err)
	}
	scope := Scope{
		Context: t.Context(), Root: root, DB: db, Assets: []string{"controls.button"}, Version: "2.2.14",
		Revision: func(_, version string) (string, error) { return version, nil },
	}
	pinned, err := validateEvidenceFreshness(scope)
	if err != nil || len(pinned.Findings) != 1 || !strings.Contains(pinned.Findings[0].File, "/2.2.14/") {
		t.Fatalf("pinned freshness = %+v, err = %v", pinned, err)
	}
	scope.Version = ""
	corpus, err := validateEvidenceFreshness(scope)
	if err != nil || len(corpus.Findings) != 2 {
		t.Fatalf("all-version freshness = %+v, err = %v", corpus, err)
	}
}
