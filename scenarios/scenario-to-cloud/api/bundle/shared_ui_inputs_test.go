package bundle

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	repocontract "github.com/vrooli/repo-contract-go"
)

func TestMiniBundleIncludesSharedUIBuildInputsWithoutTheWorkbench(t *testing.T) {
	root := t.TempDir()
	const base = "scenarios/react-component-library/"
	const evaluator = base + "api/handlers/preview/assets/story-evaluator"
	files := []string{base + "library/story-mounting.ts", evaluator + ".js", evaluator + ".d.ts", base + "ui/src/theme/tailwind.theme.json"}
	for _, name := range append(slices.Clone(files), base+"api/main.go", base+"ui/src/App.tsx") {
		abs := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(abs), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(abs, []byte("source"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	roots, err := miniBundleRoots(root, nil, repocontract.ResolvedProfile{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	paths, err := collectIncludedPaths(root, MiniBundleSpec{IncludeRoots: roots})
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range files {
		if !slices.Contains(paths, path) {
			t.Errorf("missing pinned shared UI source %s in %q", path, paths)
		}
	}
	if slices.Contains(paths, base+"api/main.go") || slices.Contains(paths, base+"ui/src/App.tsx") {
		t.Fatal("unexpected workbench sources")
	}
}
