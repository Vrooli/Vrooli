package installation

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestCatalogUnavailableErrorIsActionable(t *testing.T) {
	err := (&CatalogMissing{Missing: "catalog/resources", Remediation: "rebuild the bundle"}).Error()
	if !strings.Contains(err, "catalog/resources") || !strings.Contains(err, "rebuild the bundle") {
		t.Fatalf("error = %q", err)
	}
}

func TestConfigureOperatorStateRootsUsesResolvedPath(t *testing.T) {
	root := t.TempDir()
	previous := SettingsPath
	previousRoots := StateRoots
	SettingsPath = func() (string, error) { return filepath.Join(root, "state", "operator-state.json"), nil }
	t.Cleanup(func() { SettingsPath = previous; StateRoots = previousRoots })
	if err := UseStateRoots(); err != nil {
		t.Fatal(err)
	}
}
