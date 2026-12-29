package sqliteutil

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"
)

func TestInspectRefusesIncompleteSnapshotsAndNeverSeedsFiles(t *testing.T) {
	path := filepath.Join(t.TempDir(), "empty.db")
	read := func(*sql.Tx) (bool, error) { return true, nil }
	if seen, err := Inspect(t.Context(), path, read); err != nil || seen {
		t.Fatalf("missing store: %t %v", seen, err)
	}
	if names, err := os.ReadDir(filepath.Dir(path)); err != nil || len(names) > 0 {
		t.Fatal("created files")
	}
	for _, tc := range []struct {
		name  string
		files []string
	}{
		{"orphan WAL", []string{"-wal"}},
		{"missing WAL index", []string{"", "-wal"}},
		{"hot journal", []string{"", "-journal"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "test.db")
			for _, suffix := range tc.files {
				if err := os.WriteFile(p+suffix, nil, 0600); err != nil {
					t.Fatal(err)
				}
			}
			if seen, err := Inspect(t.Context(), p, read); seen || err == nil {
				t.Fatalf("incomplete snapshot: %v %v", seen, err)
			}
			if names, err := os.ReadDir(filepath.Dir(p)); err != nil || len(names) != len(tc.files) {
				t.Fatal("created files")
			}
		})
	}
}

func TestInspectRejectsConcurrentReplacement(t *testing.T) {
	path := filepath.Join(t.TempDir(), "store.db")
	if err := os.WriteFile(path, nil, 0600); err != nil {
		t.Fatal(err)
	}
	saw, err := Inspect(t.Context(), path, func(tx *sql.Tx) (bool, error) {
		if _, err := tx.Exec("CREATE TABLE forbidden(name TEXT)"); err == nil {
			t.Fatal("write succeeded")
		}
		if err := os.Rename(path, path+".old"); err != nil {
			t.Skipf("platform protects open database: %s", err)
		}
		if err := os.WriteFile(path, nil, 0600); err != nil {
			t.Fatal(err)
		}
		return true, nil
	})
	if err == nil || saw {
		t.Fatal("stale result accepted")
	}
}
