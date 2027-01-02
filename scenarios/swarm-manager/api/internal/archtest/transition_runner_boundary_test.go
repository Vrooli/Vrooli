package archtest

import (
	"path/filepath"
	"testing"
)

// [REQ:SWM-P0-014] workflow transitions use the shared declared dispatcher.
func TestWorkflowTransportIsOwnedByTransitionRunner(t *testing.T) {
	apiRoot := filepath.Join(swarmScenarioRoot(t), "api")
	violations, err := workflowTransportReferences(apiRoot)
	if err != nil {
		t.Fatal(err)
	}
	if len(violations) > 0 {
		t.Fatalf("workflow transport escaped transitionrunner: %v", violations)
	}
}
