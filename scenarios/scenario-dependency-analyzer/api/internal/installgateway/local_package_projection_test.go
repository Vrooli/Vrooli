package installgateway

import (
	"os"
	"path/filepath"
	"testing"
)

func writePackage(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for name, body := range files {
		file := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// A change anywhere in what a consumer can load has to be seen, or the consumer
// keeps an old copy and nothing says so.
func TestPackageProjectionDigestSeesWhatAConsumerCanLoad(t *testing.T) {
	for _, test := range []struct {
		name    string
		files   map[string]string
		change  string
		changes bool
	}{
		{"a file in a folder under a wildcard export", map[string]string{
			"package.json":        `{"name":"p","exports":{"./*":{"import":"./*.ts"}}}`,
			"portal/v1/one_pb.ts": "1", "portal/v1/two_pb.ts": "2",
		}, "portal/v1/two_pb.ts", true},
		{"a file the entry passes on", map[string]string{
			"package.json":  `{"name":"p","exports":{".":"./dist/index.js"}}`,
			"dist/index.js": `export * from './a.js';`, "dist/a.js": `import { b } from "./deep/b.js";`, "dist/deep/b.js": "1",
		}, "dist/deep/b.js", true},
		{"a declaration behind a declaration", map[string]string{
			"package.json":    `{"name":"p","exports":{".":"./dist/index.d.ts"}}`,
			"dist/index.d.ts": `export * from './a.js';`, "dist/a.d.ts": "1",
		}, "dist/a.d.ts", true},
		{"a file nobody can load", map[string]string{
			"package.json":  `{"name":"p","exports":{".":"./dist/index.js"}}`,
			"dist/index.js": "1", "src/index.ts": "1",
		}, "src/index.ts", false},
		{"what a package has installed for itself", map[string]string{
			"package.json": `{"name":"p","exports":{"./*":"./*.js"}}`,
			"a.js":         "1", "node_modules/other/index.js": "1",
		}, "node_modules/other/index.js", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := writePackage(t, test.files)
			before, err := packageProjectionDigest(root, "p")
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(test.change)), []byte("changed"), 0o644); err != nil {
				t.Fatal(err)
			}
			after, err := packageProjectionDigest(root, "p")
			if err != nil {
				t.Fatal(err)
			}
			if (before != after) != test.changes {
				t.Fatalf("digest changed = %v, want %v", before != after, test.changes)
			}
		})
	}
}

func TestPackageProjectionDigestRefusesAnExportThatNamesNothing(t *testing.T) {
	root := writePackage(t, map[string]string{"package.json": `{"name":"p","exports":{"./*":"./dist/*.js"}}`, "index.js": "1"})
	if _, err := packageProjectionDigest(root, "p"); err == nil {
		t.Fatal("an export target without files was accepted")
	}
}

// The two packages this repository links into almost every screen.
func TestPackageProjectionDigestReadsTheGeneratedTypes(t *testing.T) {
	root, err := filepath.Abs("../../../../../packages/proto/gen/typescript")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := packageProjectionDigest(root, "@vrooli/proto-types"); err != nil {
		t.Fatal(err)
	}
}
