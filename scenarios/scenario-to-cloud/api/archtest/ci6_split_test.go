package archtest

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// TestCI6InvoiceRunnerUsesComputeManagerQEMUPath keeps the CI6 runner tied to
// the existing generated S2C QEMU CLI -> QEMU consumer -> generated Compute
// Manager client path. The companion CD5 architecture gate rejects local
// provider interfaces, acquisition calls outside those owners, and direct
// QEMU process execution.
func TestCI6InvoiceRunnerUsesComputeManagerQEMUPath(t *testing.T) {
	root, sources := loadSources(t)
	assertNoScenarioOwnedComputeProvider(t, root, sources)
	scenario := scenarioRoot(t)

	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	runnerPath := filepath.Join(home, ".vrooli", "research", "topics", "crypto-infrastructure", "work", "CI6", "invoice-to-qemu.py")
	runner := readRequiredArchitectureFile(t, runnerPath)
	commandShape := regexp.MustCompile(`(?s)command\s*=\s*\[\s*"go"\s*,\s*"run"\s*,\s*"\."\s*,\s*"qemu"\s*,\s*"acquire"\s*,`)
	if !commandShape.MatchString(runner) {
		t.Fatalf("%s must invoke the maintained `scenario-to-cloud qemu acquire` CLI, got no generated CLI command shape", runnerPath)
	}
	for _, required := range []string{"cwd=CLI_DIR", "validate_acquisition_response(result.stdout, scope)",
		`"manager_instance_id"`, `"provider"`, `"payment_idempotency_key"`,
		`"acquire_idempotency_key"`, `atomic_json(state_path, state)`} {
		if !strings.Contains(runner, required) {
			t.Errorf("%s is missing the CLI working directory or Compute Manager instance response check %q", runnerPath, required)
		}
	}
	for _, forbidden := range []string{"qemu-system-", "qemu-img", "LocalQEMUProvider"} {
		if strings.Contains(runner, forbidden) {
			t.Errorf("%s contains a scenario-owned local QEMU implementation marker %q", runnerPath, forbidden)
		}
	}

	assertFileContains(t, filepath.Join(scenario, "cli", "qemu", "client.go"),
		"qemuv1connect.NewQEMUServiceClient", "c.service.Acquire")
	assertFileContains(t, filepath.Join(scenario, "cli", "domains", "qemu", "register.go"),
		"qemucmd.Run(deps.QEMUClient, args)")
	assertFileContains(t, filepath.Join(root, "qemusvc", "service.go"),
		"qemuv1connect.NewQEMUServiceHandler", "s.manager.RequestQEMU")
	assertFileContains(t, filepath.Join(root, "computemanager", "client.go"),
		"instancev1connect.NewInstanceServiceClient", "service.RequestInstance", `QEMUProvider  = "local-qemu"`)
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
