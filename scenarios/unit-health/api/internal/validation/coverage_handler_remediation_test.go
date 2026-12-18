package validation

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLowCoverageHandlerFindingNamesReachableBehaviorContracts(t *testing.T) {
	root := t.TempDir()
	profile := "mode: set\n" +
		"workflow-health/cli/domains/validate/handlers.go:1.1,3.2 2 1\n" +
		"workflow-health/cli/domains/validate/handlers.go:4.1,5.2 90 0\n" +
		"workflow-health/cli/domains/validate/handlers.go:6.1,7.2 1 0\n" +
		"workflow-health/cli/domains/validate/register.go:1.1,11.1 10 0\n"
	if err := os.WriteFile(filepath.Join(root, "coverage.out"), []byte(profile), 0o600); err != nil {
		t.Fatal(err)
	}
	workspace := Workspace{ID: "cli", Language: "go", RootPath: root, CoverageCommand: "go test -cover"}
	_, findings := analyzeCoverage("workflow-health", root, []Workspace{workspace}, map[string]bool{"cli": true}, fixedNowStr)

	byFile := map[string]Finding{}
	for _, finding := range findings {
		if finding.Code == codeLowCoverage {
			byFile[filepath.Base(finding.FilePath)] = finding
		}
	}
	handler := byFile["handlers.go"]
	if handler.ID == "" || !strings.Contains(handler.Evidence, "2/93 units covered") || !strings.Contains(handler.Message, "2.2%") {
		t.Fatalf("handler finding lost its measured evidence: %+v", handler)
	}
	for _, want := range []string{"request mapping", "empty optional lists/selectors", "without invented defaults", "dependency errors", "nil/empty response", "no candidates or results", "preserve and assert server-provided messages", "specified error and no-effect behavior", "docs/testing/UNIT-TEST-AUTHORING.md"} {
		if !strings.Contains(handler.Remediation, want) {
			t.Errorf("handler remediation %q does not name %q", handler.Remediation, want)
		}
	}
	register := byFile["register.go"]
	if register.ID == "" || register.Remediation != "Add tests exercising the uncovered branches of this file." {
		t.Fatalf("non-handler remediation changed unexpectedly: %+v", register)
	}
}
