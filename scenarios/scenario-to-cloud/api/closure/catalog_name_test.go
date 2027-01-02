package closure

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// liveRepoContract reads the repository's own contract so a temp repository
// resolves scenario and resource roots the way production does.
func liveRepoContract(t *testing.T) []byte {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if data, err := os.ReadFile(filepath.Join(dir, ".vrooli", "repo-contract.json")); err == nil {
			return data
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("live .vrooli/repo-contract.json not found above the test package")
		}
		dir = parent
	}
}

// repoCheckout copies the basic fixture into a new directory, named like a
// pinned build's temporary checkout.
func repoCheckout(t *testing.T, name string) string {
	t.Helper()
	root := filepath.Join(t.TempDir(), name)
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, ".vrooli"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".vrooli", "repo-contract.json"), liveRepoContract(t), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, top := range []string{"scenarios", "resources"} {
		source := filepath.Join("testdata", "basic", top)
		if err := copyTree(source, filepath.Join(root, top)); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func copyTree(source, target string) error {
	return filepath.Walk(source, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		relative, err := filepath.Rel(source, path)
		if err != nil {
			return err
		}
		destination := filepath.Join(target, relative)
		if info.IsDir() {
			return os.MkdirAll(destination, 0o755)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(destination, data, 0o644)
	})
}

// TestRepoCatalogNameIsIndependentOfTheCheckoutPath is the regression test for
// a release-identity defect: the catalog name is part of the closure digest
// (domain.ClosureSources.Catalog), and a revision-pinned release build reads
// the repository from a temporary checkout whose directory name changes on
// every build. Naming that catalog after the checkout made the closure digest —
// and therefore the release's bound configuration — an identity of the
// builder's scratch path: two pinned builds of one commit never agreed, and a
// pinned release could never reproduce the deployed configuration.
func TestRepoCatalogNameIsIndependentOfTheCheckoutPath(t *testing.T) {
	firstRoot := repoCheckout(t, "s2c-pinned-source-aaaaaa")
	secondRoot := repoCheckout(t, "s2c-pinned-source-bbbbbb")

	derive := func(root string, catalog *FileCatalog) string {
		t.Helper()
		resolved, err := Resolve(context.Background(), Inputs{
			ScenarioID:       "app",
			Environment:      "production",
			Platform:         Platform{OS: "linux", Arch: "amd64"},
			RepoRoot:         root,
			Catalog:          catalog,
			HostRequirements: DeclaredHostRequirements{},
		})
		if err != nil {
			t.Fatalf("resolve %s: %v", root, err)
		}
		return resolved.Digest
	}

	// The defect, stated: naming the catalog after the checkout path makes two
	// checkouts of identical content disagree.
	pathNamedFirst, err := NewRepoCatalog(firstRoot)
	if err != nil {
		t.Fatal(err)
	}
	pathNamedSecond, err := NewRepoCatalog(secondRoot)
	if err != nil {
		t.Fatal(err)
	}
	if pathNamedFirst.Name() == pathNamedSecond.Name() {
		t.Fatal("the fixture must name its checkouts differently for this test to mean anything")
	}
	if derive(firstRoot, pathNamedFirst) == derive(secondRoot, pathNamedSecond) {
		t.Fatal("a path-named catalog must not be able to hide this defect")
	}

	// The fix: the same repository named once, from whichever checkout it was
	// read, derives one closure identity.
	namedFirst, err := NamedRepoCatalog(firstRoot, "repo:Vrooli")
	if err != nil {
		t.Fatal(err)
	}
	namedSecond, err := NamedRepoCatalog(secondRoot, "repo:Vrooli")
	if err != nil {
		t.Fatal(err)
	}
	if namedFirst.Name() != namedSecond.Name() {
		t.Fatalf("catalog names differ: %q vs %q", namedFirst.Name(), namedSecond.Name())
	}
	if first, second := derive(firstRoot, namedFirst), derive(secondRoot, namedSecond); first != second {
		t.Fatalf("the same repository in two checkouts derived different closures: %s vs %s", first, second)
	}
}

// TestRepoCatalogNameFollowsTheConfiguredRepository proves the default naming
// is unchanged for a working tree.
func TestRepoCatalogNameFollowsTheConfiguredRepository(t *testing.T) {
	root := repoCheckout(t, "Vrooli")
	catalog, err := NewRepoCatalog(root)
	if err != nil {
		t.Fatal(err)
	}
	if catalog.Name() != "repo:Vrooli" {
		t.Fatalf("catalog name = %q", catalog.Name())
	}
}
