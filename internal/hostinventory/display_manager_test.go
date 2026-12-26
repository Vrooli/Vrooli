package hostinventory

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/vrooli/api-core/retention"
)

// TestSingleDisplayManagerVocabulary prevents the scenario compatibility
// layer from growing a second, subtly different display-manager list.
func TestSingleDisplayManagerVocabulary(t *testing.T) {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	root := filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
	const declaration = "DisplayManagerNames = []string{"
	count := 0
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			// Builds can stage a complete copy beside the scenario while this
			// test runs. Only skip a directory marked by the snapshot owner.
			if retention.IsBuildSnapshotTemporaryName(path) {
				if _, err := os.Stat(filepath.Join(path, retention.BuildSnapshotTemporaryMarker)); err == nil {
					return filepath.SkipDir
				}
			}
			// .vrooli holds retained work snapshots of this repository; scanning
			// them reports their copies of this vocabulary as if they were second
			// declarations and walks gigabytes of generated evidence.
			if path != root && (strings.HasPrefix(entry.Name(), ".") || entry.Name() == "node_modules" || entry.Name() == "vendor") {
				return filepath.SkipDir
			}
			return nil
		}
		if filepath.Ext(path) != ".go" || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		count += strings.Count(string(data), declaration)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("found %d display-manager vocabulary declarations; want exactly one", count)
	}
	for _, line := range strings.Split(string(mustReadFile(t, filepath.Join(filepath.Dir(file), "types.go"))), "\n") {
		if strings.Contains(line, declaration) && strings.Contains(line, "xrdp") {
			t.Fatal("xrdp must not be classified as a display manager")
		}
	}
}

func mustReadFile(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
