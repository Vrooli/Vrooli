package resources

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A folder left by a setup that was cut off before Vrooli set data up beside its
// place is not started, and nothing in it is touched.
func TestPostgresDataThatNeverFinishedIsNotStarted(t *testing.T) {
	for name, test := range map[string]struct {
		version string
		files   []string
		refused string
	}{
		"bad version":                  {"", []string{"global/pg_control", "base/4/x"}, "PG_VERSION"},
		"template is a file":           {"16", []string{"global/pg_control", "base/4"}, "base/4"},
		"killed before the catalogues": {"16", nil, "global/pg_control"},
		"killed before template0":      {"16", []string{"global/pg_control", "base/1/x"}, "base/4"},
		"finished":                     {"16", []string{"global/pg_control", "base/4/x"}, ""},
		"finished, older layout":       {"14", []string{"global/pg_control"}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			controller, manifest, dataRoot := postgresOnAPrivateComputer(t)
			data := filepath.Join(dataRoot, "instances", "main", "data")
			for _, file := range append([]string{"PG_VERSION"}, test.files...) {
				path := filepath.Join(data, filepath.FromSlash(file))
				if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(test.version+"\n"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			err := runManagedServiceBootstrap(t.Context(), controller, manifest, t.TempDir(), []string{"RESOURCE_DATA_DIR=" + dataRoot})
			switch {
			case test.refused == "" && err != nil:
				t.Fatalf("finished data was refused: %v", err)
			case test.refused != "" && (err == nil || !strings.Contains(err.Error(), test.refused) || !strings.Contains(err.Error(), "nothing was changed")):
				t.Fatalf("err = %v", err)
			}
			if _, err := os.Stat(filepath.Join(data, "PG_VERSION")); err != nil {
				t.Fatal("the data was moved")
			}
		})
	}
}
