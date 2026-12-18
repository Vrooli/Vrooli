package build

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/vrooli/repo-contract-go/repocontracttest"
)

func TestNewHandlerCanonicalizesContractDescendant(t *testing.T) {
	root := newBuildContractFixtureRepo(t)
	nested := filepath.Join(root, "scenarios", "deployment-manager", "api")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatalf("mkdir nested: %v", err)
	}

	t.Setenv("VROOLI_SOURCE_ROOT", nested)
	t.Setenv("VROOLI_ROOT", "")

	handler := NewHandler(nil, nil)
	if handler.vrooli != root {
		t.Fatalf("handler.vrooli = %q, want %q", handler.vrooli, root)
	}
}

func TestResolveScenarioDirUsesContractScenarioPath(t *testing.T) {
	root := newBuildContractFixtureRepo(t)
	got := resolveScenarioDir(root, "alpha")
	want := filepath.Join(root, "scenarios", "alpha")
	if got != want {
		t.Fatalf("resolveScenarioDir() = %q, want %q", got, want)
	}
}

func newBuildContractFixtureRepo(t *testing.T) string {
	t.Helper()

	root := t.TempDir()
	repocontracttest.WriteRepoContract(t, root, "scenarios")
	return root
}
