package contractscan

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/vrooli/api-core/retention"
)

func TestBoundarySourceScope(t *testing.T) {
	for _, path := range []string{
		"scenarios/device-control/resources/managed-browser",
		"scenarios/web-console/vrooli-build-3840138284",
		"resources/.build-driver-337",
		"path/to/project/platforms/electron/renderer/assets",
		"services/site/.venv", "src/clients/generated",
	} {
		if !skipBoundaryDir(filepath.FromSlash(path)) {
			t.Errorf("staged output %q entered source scan", path)
		}
	}
	for _, path := range []string{
		"scenarios/device-control/playwright-driver", "resources/managed-browser-tools",
		"scenarios/device-control/extension", "src/managed-browser", "src/.build-driver-tools",
		"scenarios/test/vrooli-build-notes", "scenarios/test/vrooli-build-12345678901",
		"scenarios/web-console/ui/src/vrooli-build-2",
		"resources", "scenarios/portal/platforms/electron/renderer/assets-ui",
	} {
		if skipBoundaryDir(filepath.FromSlash(path)) {
			t.Errorf("excluded source directory %q", path)
		}
	}
}

func TestBoundaryComponentSnapshot(t *testing.T) {
	path := filepath.Join(t.TempDir(), "native", "vrooli-build-42")
	if err := os.MkdirAll(path, 0700); err != nil {
		t.Fatal(err)
	}
	if skipBoundaryDir(path) {
		t.Fatal("skipped authored component without a marker")
	}
	if err := os.WriteFile(filepath.Join(path, retention.BuildSnapshotTemporaryMarker), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if !skipBoundaryDir(path) {
		t.Fatal("included immutable compiler input")
	}
}
