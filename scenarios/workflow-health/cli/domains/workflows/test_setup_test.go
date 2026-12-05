package workflows

import (
	"strings"
	"testing"

	"github.com/vrooli/cli-core/cliapp"
	workflowsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/workflow-health/v1/workflows"
)

func TestTestSetupCLIReportShowsProvenanceAndUnknownHealth(t *testing.T) {
	response := &workflowsv1.SearchTestSetupResponse{Scenario: "sample", Scope: "one scenario BAS", Results: []*workflowsv1.TestSetupCandidate{{Id: "sample:bas/cases/a.json", Title: "Setup case", Summary: "fixture evidence", Path: "bas/cases/a.json", Phase: "UNKNOWN", TestHealth: "UNKNOWN", RuntimeObserved: "NOT_OBSERVED", MockFakeStatus: "UNKNOWN", Evidence: []*workflowsv1.TestSetupEvidence{{Path: "bas/registry.json", Sha256: "abc", Role: "registry_declaration"}}}}, Inventory: []*workflowsv1.TestSetupEvidence{{Path: "bas/fixtures/restore.json", Sha256: "def", Role: "fixture_inventory", Relationship: "bounded source inventory"}}, InventoryStatus: []*workflowsv1.TestSetupInventoryStatus{{Category: "fixture", Status: "OBSERVED", Count: 1}}}
	lines := (&handlers{}).testSetupReport(cliapp.RunContext{}, response)
	text := strings.Join(append(lines.Summary, lines.Results...), "\n")
	for _, want := range []string{"test health remains unknown", "UNKNOWN", "NOT_OBSERVED", "bas/registry.json", "sha256:abc", "bas/fixtures/restore.json", "sha256:def", "fixture: OBSERVED"} {
		if !strings.Contains(text, want) {
			t.Fatalf("report missing %q: %s", want, text)
		}
	}
}
