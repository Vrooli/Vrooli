package testutil

import (
	"os"
	"path/filepath"
	"testing"

	repocontract "github.com/vrooli/repo-contract-go"
)

// UseInvariantCandidateFixture keeps test queries outside the scanned corpus.
func UseInvariantCandidateFixture(t *testing.T) {
	t.Helper()
	repo, err := repocontract.FindRepoRootFromCWD()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(repo, ".vrooli", "repo-contract.json"))
	if err != nil {
		t.Fatal(err)
	}
	contract, err := repocontract.LoadDefault(repo)
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	for _, directory := range contract.RootMarkers().RequiredDirs {
		if err := os.MkdirAll(filepath.Join(root, directory), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	files := map[string]string{
		".vrooli/repo-contract.json":                string(raw),
		"scenarios/code-facts/.vrooli/service.json": "{}",
		"scenarios/code-facts/api/main.go": `package main
func configure(cacheMaxBytes int) {
	if cacheMaxBytes < 0 {
		panic("cache max bytes must never be negative")
	}
}
`,
	}
	for _, path := range contract.RootMarkers().RequiredFiles {
		if _, ok := files[path]; !ok {
			files[path] = ""
		}
	}
	for path, body := range files {
		path = filepath.Join(root, path)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("VROOLI_SOURCE_ROOT", root)
}
