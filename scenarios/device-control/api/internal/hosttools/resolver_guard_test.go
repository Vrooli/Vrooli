package hosttools

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// A packaged desktop build ships its own adb/ffmpeg/ffprobe and relies on this
// package to prefer them over PATH. A shell-out to the bare tool name silently
// bypasses the resolver, so the bundled binary is ignored and a packaged build
// dead-ends on an SDK install. This guard fails if such a call is reintroduced.
//
// The match deliberately stops at the first ")" so it never spans two calls;
// the rare call whose context argument contains a ")" is out of scope.
func TestNoAdapterShellsOutToABareHostTool(t *testing.T) {
	bare := regexp.MustCompile(`exec\.Command(?:Context)?\([^)]*"(?:adb|ffmpeg|ffprobe)"`)
	root := moduleRoot(t)
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			switch entry.Name() {
			case ".git", "node_modules", "dist", "testdata":
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, match := range bare.FindAllIndex(data, -1) {
			// A resolved call such as hosttools.Binary("ffmpeg") is correct.
			if strings.Contains(string(data[match[0]:match[1]]), "hosttools.") {
				continue
			}
			rel, _ := filepath.Rel(root, path)
			t.Errorf("%s:%d shells out to a bare host tool; resolve it through hosttools.Binary", rel, lineOf(data, match[0]))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func lineOf(data []byte, offset int) int {
	return 1 + strings.Count(string(data[:offset]), "\n")
}

func moduleRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("no go.mod found above the test directory")
		}
		dir = parent
	}
}
