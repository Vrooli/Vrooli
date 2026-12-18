package generatedtreeownership

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/vrooli/vrooli/internal/hostreqkit"
	"github.com/vrooli/vrooli/internal/hostreqspec"
)

func newFixture(t *testing.T, owned []string) (h hostreqkit.Handler, commands *[][]string) {
	t.Helper()
	previousRoot, previousOwned, previousIDs, previousRun := repoRoot, rootOwned, invokingIDs, runPrivileged
	t.Cleanup(func() {
		repoRoot, rootOwned, invokingIDs, runPrivileged = previousRoot, previousOwned, previousIDs, previousRun
	})
	repoRoot = func() string { return t.TempDir() }
	rootOwned = func(string) ([]string, error) { return owned, nil }
	invokingIDs = func() (int, int) { return 1000, 1001 }
	recorded := &[][]string{}
	runPrivileged = func(_ string, name string, args []string, _ hostreqkit.EnsureOptions) error {
		*recorded = append(*recorded, append([]string{name}, args...))
		return nil
	}
	return NewHandler(hostreqkit.SafeguardManifest{Name: "generated_tree_ownership"}), recorded
}

func inspect(h hostreqkit.Handler) hostreqkit.ItemStatus {
	return h.Inspect(hostreqkit.Host{OS: "linux"}, hostreqspec.ResolvedRequirement{Name: "generated_tree_ownership", Kind: hostreqspec.KindSafeguard})
}

func TestRootOwnedTreesAreHandedBackRecursivelyWithoutFollowingLinks(t *testing.T) {
	trees := []string{"/repo/packages/proto/gen.previous", "/repo/packages/proto/.proto-compatibility-123"}
	h, commands := newFixture(t, trees)
	status := inspect(h)
	if status.Applied {
		t.Fatalf("a root-owned tree must leave the safeguard unapplied: %+v", status)
	}
	applied, err := h.Apply(hostreqkit.Host{OS: "linux"}, status, hostreqkit.EnsureOptions{})
	if err != nil || !applied.Applied || applied.ExecutionState != hostreqkit.ExecutionApplied {
		t.Fatalf("Apply() = %+v, %v", applied, err)
	}
	want := fmt.Sprint([][]string{append([]string{"chown", "-hR", "1000:1001"}, trees...)})
	if got := fmt.Sprint(*commands); got != want {
		t.Fatalf("commands = %s, want %s", got, want)
	}
}

// An unprivileged test cannot create a root-owned file, so this pins the
// absent and operator-owned cases. Root test runs own every fixture file.
func TestRootOwnedTreesIgnoresAbsentAndOperatorOwnedTrees(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "packages/proto/gen/go"), 0o755); err != nil {
		t.Fatal(err)
	}
	if os.Geteuid() == 0 {
		t.Skip("a root test run owns every fixture file")
	}
	trees, err := rootOwnedTrees(root)
	if err != nil || len(trees) != 0 {
		t.Fatalf("rootOwnedTrees = %v, %v", trees, err)
	}
}
