package harnessfileownership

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
	home := t.TempDir()
	previousHome, previousList, previousIDs, previousRun := homeDir, rootOwnedList, invokingIDs, runPrivileged
	t.Cleanup(func() {
		homeDir, rootOwnedList, invokingIDs, runPrivileged = previousHome, previousList, previousIDs, previousRun
	})
	homeDir = func() (string, error) { return home, nil }
	rootOwnedList = func(string) ([]string, error) { return owned, nil }
	invokingIDs = func() (int, int) { return 1000, 1001 }
	recorded := &[][]string{}
	runPrivileged = func(_ string, name string, args []string, _ hostreqkit.EnsureOptions) error {
		*recorded = append(*recorded, append([]string{name}, args...))
		return nil
	}
	return NewHandler(hostreqkit.SafeguardManifest{Name: "harness_file_ownership"}), recorded
}

func TestRootOwnedFilesAreHandedBackInOneNoFollowCommand(t *testing.T) {
	paths := []string{filepath.Join(os.TempDir(), "agy"), filepath.Join(os.TempDir(), "claude")}
	h, commands := newFixture(t, paths)
	status := h.Inspect(hostreqkit.Host{OS: "linux"}, hostreqspec.ResolvedRequirement{Name: "harness_file_ownership", Kind: hostreqspec.KindSafeguard})
	if status.Applied {
		t.Fatalf("a root-owned file must leave the safeguard unapplied: %+v", status)
	}
	applied, err := h.Apply(hostreqkit.Host{OS: "linux"}, status, hostreqkit.EnsureOptions{})
	if err != nil || !applied.Applied || applied.ExecutionState != hostreqkit.ExecutionApplied {
		t.Fatalf("Apply() = %+v, %v", applied, err)
	}
	want := fmt.Sprint([][]string{append([]string{"chown", "-h", "1000:1001"}, paths...)})
	if got := fmt.Sprint(*commands); got != want {
		t.Fatalf("commands = %s, want %s", got, want)
	}
}
