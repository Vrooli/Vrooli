package archtest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestCI6QEMUPathUsesComputeManager keeps the S2C QEMU CLI -> QEMU consumer ->
// generated Compute Manager client path. The companion CD5 architecture gate
// rejects local provider interfaces, acquisition calls outside those owners, and
// direct QEMU process execution.
func TestCI6QEMUPathUsesComputeManager(t *testing.T) {
	root, sources := loadSources(t)
	assertNoScenarioOwnedComputeProvider(t, root, sources)
	scenario := scenarioRoot(t)

	assertFileContains(t, filepath.Join(scenario, "cli", "qemu", "client.go"),
		"qemuv1connect.NewQEMUServiceClient", "c.service.Acquire")
	assertFileContains(t, filepath.Join(scenario, "cli", "domains", "qemu", "register.go"),
		"qemucmd.Run(deps.QEMUClient, args)")
	assertFileContains(t, filepath.Join(root, "qemusvc", "service.go"),
		"qemuv1connect.NewQEMUServiceHandler", "s.manager.RequestQEMU")
	assertFileContains(t, filepath.Join(root, "computemanager", "client.go"),
		"instancev1connect.NewInstanceServiceClient", "service.RequestInstance")
}

func readRequiredArchitectureFile(t *testing.T, path string) string {
	t.Helper()
	contents, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read required CI6 architecture input %s: %v", path, err)
	}
	return string(contents)
}

func assertFileContains(t *testing.T, path string, required ...string) {
	t.Helper()
	contents := readRequiredArchitectureFile(t, path)
	for _, marker := range required {
		if !strings.Contains(contents, marker) {
			t.Errorf("%s is missing generated Compute Manager path marker %q", path, marker)
		}
	}
}
