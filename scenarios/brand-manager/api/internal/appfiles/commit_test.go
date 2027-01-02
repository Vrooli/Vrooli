package appfiles

import (
	"errors"
	"os"
	"testing"
)

func TestFailedInstallRestoresEarlierReplacementsAndDeletions(t *testing.T) {
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	names := []string{"page", "obsolete", "manifest"}
	for _, name := range names {
		if err := root.WriteFile(name, []byte(name), 0644); err != nil {
			t.Fatal(err)
		}
	}
	err = Commit(root, names, map[string][]byte{"page": []byte("new"), "manifest": []byte("new")}, func() error {
		// An external change after staging forces the final rename to fail.
		return root.Remove("manifest")
	})
	if !errors.Is(err, os.ErrNotExist) || errors.Is(err, ErrRollback) {
		t.Fatalf("want install error with complete recovery, got %v", err)
	}
	checkRestore(t, root, names[:2])
}
func checkRestore(t *testing.T, root *os.Root, names []string) {
	t.Helper()
	for _, name := range names {
		data, err := root.ReadFile(name)
		if err != nil || string(data) != name {
			t.Fatalf("restore %s: %q %v", name, data, err)
		}
	}
	entries, err := os.ReadDir(root.Name())
	if err != nil || len(entries) != 2 {
		t.Fatalf("staging leftovers: %v %v", entries, err)
	}
}
